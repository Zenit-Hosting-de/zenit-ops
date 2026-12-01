package sshclient

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
)

// Host defines a persisted SSH target. Plaintext passwords are NEVER stored.
type Host struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Host        string    `json:"host"`
	Port        int       `json:"port"`
	User        string    `json:"user"`
	KeyID       string    `json:"keyId,omitempty"`
	KeyPath     string    `json:"keyPath"`
	GroupIDs    []string  `json:"groupIds,omitempty"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Store manages persisted SSH hosts, SSH keys (Key Vault), and SSH groups inside ~/.zenit-ops/
// and provides both WebSocket PTY terminal sessions and policy-enforced agent command execution.
type Store struct {
	mu         sync.RWMutex
	filePath   string
	keysDir    string
	keysFile   string
	groupsFile string
	hosts      []Host
	keys       []SSHKey
	groups     []SSHGroup
}

// NewStore opens or creates SSH hosts, keys, and groups stores inside dataDir.
func NewStore(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{
		filePath:   filepath.Join(dataDir, "hosts.json"),
		keysDir:    filepath.Join(dataDir, "keys"),
		keysFile:   filepath.Join(dataDir, "ssh_keys.json"),
		groupsFile: filepath.Join(dataDir, "ssh_groups.json"),
		hosts:      []Host{},
		keys:       []SSHKey{},
		groups:     []SSHGroup{},
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	if err := s.loadKeys(); err != nil {
		return nil, err
	}
	if err := s.loadGroups(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) load() error {
	raw, err := os.ReadFile(s.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s.saveLocked()
		}
		return err
	}
	var loaded []Host
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	if loaded == nil {
		loaded = []Host{}
	}
	s.hosts = loaded
	return nil
}

func (s *Store) saveLocked() error {
	raw, err := json.MarshalIndent(s.hosts, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.filePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.filePath)
}

// List returns all saved SSH hosts.
func (s *Store) List() []Host {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Host, len(s.hosts))
	for i, h := range s.hosts {
		h.GroupIDs = append([]string(nil), h.GroupIDs...)
		out[i] = h
	}
	return out
}

// Get retrieves a host by ID.
func (s *Store) Get(id string) (Host, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, h := range s.hosts {
		if h.ID == id {
			h.GroupIDs = append([]string(nil), h.GroupIDs...)
			return h, true
		}
	}
	return Host{}, false
}

// Add creates and persists a new SSH host entry (key-based auth only) and joins any specified groups.
func (s *Store) Add(h Host) (Host, error) {
	h.Name = strings.TrimSpace(h.Name)
	h.Host = strings.TrimSpace(h.Host)
	h.User = strings.TrimSpace(h.User)
	h.KeyID = strings.TrimSpace(h.KeyID)
	h.KeyPath = strings.TrimSpace(h.KeyPath)
	h.Description = strings.TrimSpace(h.Description)
	h.GroupIDs = uniqueClean(h.GroupIDs)
	if h.Name == "" || h.Host == "" || h.User == "" {
		return Host{}, errors.New("name, host, and user are required")
	}
	if h.Port <= 0 || h.Port > 65535 {
		h.Port = 22
	}
	if h.KeyID == "" && h.KeyPath == "" {
		h.KeyPath = "~/.ssh/id_ed25519"
	}
	h.ID = newHostID()
	h.CreatedAt = time.Now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.hosts = append(s.hosts, h)
	if len(h.GroupIDs) > 0 {
		for gi := range s.groups {
			for _, gid := range h.GroupIDs {
				if s.groups[gi].ID == gid {
					s.groups[gi].HostIDs = uniqueClean(append(s.groups[gi].HostIDs, h.ID))
				}
			}
		}
		s.syncHostGroupsLocked()
		_ = s.saveGroupsLocked()
	}
	if err := s.saveLocked(); err != nil {
		return Host{}, err
	}
	return h, nil
}

// UpdateHost updates an existing SSH host's connection settings, KeyID, and group memberships.
func (s *Store) UpdateHost(id string, patch Host) (Host, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.hosts {
		if s.hosts[i].ID == id {
			if v := strings.TrimSpace(patch.Name); v != "" {
				s.hosts[i].Name = v
			}
			if v := strings.TrimSpace(patch.Host); v != "" {
				s.hosts[i].Host = v
			}
			if patch.Port > 0 && patch.Port <= 65535 {
				s.hosts[i].Port = patch.Port
			}
			if v := strings.TrimSpace(patch.User); v != "" {
				s.hosts[i].User = v
			}
			s.hosts[i].KeyID = strings.TrimSpace(patch.KeyID)
			if v := strings.TrimSpace(patch.KeyPath); v != "" {
				s.hosts[i].KeyPath = v
			}
			s.hosts[i].Description = strings.TrimSpace(patch.Description)
			if patch.GroupIDs != nil {
				want := make(map[string]bool)
				for _, gid := range uniqueClean(patch.GroupIDs) {
					want[gid] = true
				}
				for gi := range s.groups {
					filtered := make([]string, 0, len(s.groups[gi].HostIDs))
					for _, hid := range s.groups[gi].HostIDs {
						if hid != id {
							filtered = append(filtered, hid)
						}
					}
					if want[s.groups[gi].ID] {
						filtered = append(filtered, id)
					}
					s.groups[gi].HostIDs = filtered
				}
				s.syncHostGroupsLocked()
				_ = s.saveGroupsLocked()
			}
			if err := s.saveLocked(); err != nil {
				return Host{}, err
			}
			out := s.hosts[i]
			out.GroupIDs = append([]string(nil), out.GroupIDs...)
			return out, nil
		}
	}
	return Host{}, errors.New("ssh host not found")
}

// Delete removes a host by ID and removes it from all SSH groups.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, h := range s.hosts {
		if h.ID == id {
			s.hosts = append(s.hosts[:i], s.hosts[i+1:]...)
			for gi := range s.groups {
				filtered := make([]string, 0, len(s.groups[gi].HostIDs))
				for _, hid := range s.groups[gi].HostIDs {
					if hid != id {
						filtered = append(filtered, hid)
					}
				}
				s.groups[gi].HostIDs = filtered
			}
			_ = s.saveGroupsLocked()
			return s.saveLocked()
		}
	}
	return errors.New("ssh host not found")
}

// TerminalMessage is the JSON wire protocol for GET /api/ssh/{hostId}/ws.
type TerminalMessage struct {
	Type string `json:"type"` // input, output, status, error, resize
	Data string `json:"data,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// HandleTerminalWS establishes a WebSocket bridge to an interactive SSH PTY session
// using key-based authentication (never plaintext passwords).
func (s *Store) HandleTerminalWS(w http.ResponseWriter, r *http.Request, hostID string) {
	host, ok := s.Get(hostID)
	if !ok {
		http.Error(w, "SSH host not found", http.StatusNotFound)
		return
	}

	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	var writeMu sync.Mutex
	sendMsg := func(msg TerminalMessage) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.WriteJSON(msg)
	}

	effectiveKeyPath, keyLabel := s.ResolveHostKeyPath(host)
	sendMsg(TerminalMessage{
		Type: "status",
		Data: fmt.Sprintf("Verbinde mit %s@%s:%d (Key: %s)...", host.User, host.Host, host.Port, keyLabel),
	})

	signer, err := loadPrivateKey(effectiveKeyPath)
	if err != nil {
		sendMsg(TerminalMessage{
			Type: "error",
			Data: fmt.Sprintf("SSH-Key konnte nicht geladen werden (%s): %v", effectiveKeyPath, err),
		})
		return
	}

	sshCfg := &ssh.ClientConfig{
		User: host.User,
		Auth: []ssh.AuthMethod{
			ssh.PublicKeys(signer),
		},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // MVP foundation; known_hosts verification planned
		Timeout:         10 * time.Second,
	}

	addr := net.JoinHostPort(host.Host, fmt.Sprintf("%d", host.Port))
	client, err := ssh.Dial("tcp", addr, sshCfg)
	if err != nil {
		sendMsg(TerminalMessage{
			Type: "error",
			Data: fmt.Sprintf("SSH-Verbindung zu %s fehlgeschlagen: %v", addr, err),
		})
		return
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		sendMsg(TerminalMessage{Type: "error", Data: "SSH-Session fehlgeschlagen: " + err.Error()})
		return
	}
	defer session.Close()

	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := session.RequestPty("xterm-256color", 30, 120, modes); err != nil {
		sendMsg(TerminalMessage{Type: "error", Data: "PTY-Anforderung fehlgeschlagen: " + err.Error()})
		return
	}

	stdin, err := session.StdinPipe()
	if err != nil {
		sendMsg(TerminalMessage{Type: "error", Data: err.Error()})
		return
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		sendMsg(TerminalMessage{Type: "error", Data: err.Error()})
		return
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		sendMsg(TerminalMessage{Type: "error", Data: err.Error()})
		return
	}

	if err := session.Shell(); err != nil {
		sendMsg(TerminalMessage{Type: "error", Data: "Remote-Shell konnte nicht gestartet werden: " + err.Error()})
		return
	}

	sendMsg(TerminalMessage{
		Type: "status",
		Data: fmt.Sprintf("Verbunden mit %s (%s@%s)", host.Name, host.User, addr),
	})

	pumpOut := func(rd io.Reader) {
		buf := make([]byte, 4096)
		for {
			n, err := rd.Read(buf)
			if n > 0 {
				sendMsg(TerminalMessage{Type: "output", Data: string(buf[:n])})
			}
			if err != nil {
				return
			}
		}
	}
	go pumpOut(stdout)
	go pumpOut(stderr)

	for {
		var msg TerminalMessage
		if err := conn.ReadJSON(&msg); err != nil {
			break
		}
		switch msg.Type {
		case "input":
			if _, err := io.WriteString(stdin, msg.Data); err != nil {
				return
			}
		case "resize":
			if msg.Cols > 0 && msg.Rows > 0 {
				_ = session.WindowChange(msg.Rows, msg.Cols)
			}
		}
	}
}

func loadPrivateKey(rawPath string) (ssh.Signer, error) {
	p := strings.TrimSpace(rawPath)
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~/"))
		}
	}
	keyBytes, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	return ssh.ParsePrivateKey(keyBytes)
}

func newHostID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "ssh-" + hex.EncodeToString(b[:])
}
