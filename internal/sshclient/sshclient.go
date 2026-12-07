package sshclient

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Host defines a persisted SSH target. Plaintext passwords are NEVER stored.
type Host struct {
	ID                 string    `json:"id"`
	Name               string    `json:"name"`
	Host               string    `json:"host"`
	Port               int       `json:"port"`
	User               string    `json:"user"`
	KeyID              string    `json:"keyId,omitempty"`
	KeyPath            string    `json:"keyPath"`
	GroupIDs           []string  `json:"groupIds,omitempty"`
	Description        string    `json:"description,omitempty"`
	HostKey            string    `json:"hostKey,omitempty"`
	HostKeyFingerprint string    `json:"hostKeyFingerprint,omitempty"`
	CreatedAt          time.Time `json:"createdAt"`
}

// Store manages persisted SSH hosts, SSH keys (Key Vault), and SSH groups inside ~/.zenit-ops/
// and provides both WebSocket PTY terminal sessions and policy-enforced agent command execution.
type Store struct {
	mu                  sync.RWMutex
	filePath            string
	keysDir             string
	keysFile            string
	groupsFile          string
	passphraseVaultFile string
	vaultKeyFile        string
	knownHostsPath      string // optional override (defaults to ~/.ssh/known_hosts)
	hosts               []Host
	keys                []SSHKey
	groups              []SSHGroup
	unlockedSigners     map[string]ssh.Signer // in-memory signers (populated on unlock or auto-unlock from encrypted vault)
	savedPassphrases    map[string]string     // keyID -> AES-256-GCM encrypted base64 passphrase
	vaultKey            []byte                // 32-byte AES-256 key loaded from keys/.vault.key (0600)
}

// NewStore opens or creates SSH hosts, keys, and groups stores inside dataDir.
func NewStore(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	keysDir := filepath.Join(dataDir, "keys")
	s := &Store{
		filePath:            filepath.Join(dataDir, "hosts.json"),
		keysDir:             keysDir,
		keysFile:            filepath.Join(dataDir, "ssh_keys.json"),
		groupsFile:          filepath.Join(dataDir, "ssh_groups.json"),
		passphraseVaultFile: filepath.Join(dataDir, passphraseVaultFileName),
		vaultKeyFile:        filepath.Join(keysDir, vaultKeyFileName),
		hosts:               []Host{},
		keys:                []SSHKey{},
		groups:              []SSHGroup{},
		unlockedSigners:     make(map[string]ssh.Signer),
		savedPassphrases:    make(map[string]string),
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
	if err := s.loadPassphrases(); err != nil {
		return nil, err
	}
	s.autoUnlockSavedPassphrases()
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
			if v := strings.TrimSpace(patch.KeyID); v != "" {
				s.hosts[i].KeyID = v
			}
			if v := strings.TrimSpace(patch.KeyPath); v != "" {
				s.hosts[i].KeyPath = v
			}
			if v := strings.TrimSpace(patch.Description); v != "" {
				s.hosts[i].Description = v
			}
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

// ResetHostKey clears the pinned TOFU host key and fingerprint for hostID so the next
// connection can re-pin a legitimately rotated host key (e.g. after a server rebuild).
func (s *Store) ResetHostKey(hostID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.hosts {
		if s.hosts[i].ID == hostID {
			s.hosts[i].HostKey = ""
			s.hosts[i].HostKeyFingerprint = ""
			return s.saveLocked()
		}
	}
	return errors.New("ssh host not found")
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
	Type     string `json:"type"` // input, output, status, error, resize, exit
	Data     string `json:"data,omitempty"`
	Cols     int    `json:"cols,omitempty"`
	Rows     int    `json:"rows,omitempty"`
	ExitCode *int   `json:"exitCode,omitempty"`
}

var sshKeepaliveInterval = 25 * time.Second

const (
	sshHandshakeTimeout     = 30 * time.Second
	maxTerminalMessageBytes = 1 << 20
	defaultPTYCols          = 120
	defaultPTYRows          = 30
	minPTYCols              = 10
	maxPTYCols              = 500
	minPTYRows              = 5
	maxPTYRows              = 200
)

func parseTerminalSize(r *http.Request) (cols, rows int) {
	cols, rows = defaultPTYCols, defaultPTYRows
	if r == nil || r.URL == nil {
		return cols, rows
	}
	q := r.URL.Query()
	if rawCols := strings.TrimSpace(q.Get("cols")); rawCols != "" {
		if v, err := strconv.Atoi(rawCols); err == nil && v > 0 {
			cols = clampInt(v, minPTYCols, maxPTYCols)
		}
	}
	if rawRows := strings.TrimSpace(q.Get("rows")); rawRows != "" {
		if v, err := strconv.Atoi(rawRows); err == nil && v > 0 {
			rows = clampInt(v, minPTYRows, maxPTYRows)
		}
	}
	return cols, rows
}

func clampInt(v, minVal, maxVal int) int {
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

// splitValidUTF8Prefix splits data into a valid prefix safe to convert to string and
// up to 3 trailing bytes of an incomplete multi-byte UTF-8 sequence to carry over to the next read.
func splitValidUTF8Prefix(data []byte) (valid []byte, pending []byte) {
	n := len(data)
	if n == 0 {
		return nil, nil
	}
	// Fast path: trailing ASCII byte is always a complete 1-byte UTF-8 rune.
	if data[n-1] < utf8.RuneSelf {
		return data, nil
	}
	// Walk back at most utf8.UTFMax-1 (3) bytes to locate the start of the last rune.
	limit := n - (utf8.UTFMax - 1)
	if limit < 0 {
		limit = 0
	}
	for i := n - 1; i >= limit; i-- {
		if utf8.RuneStart(data[i]) {
			if !utf8.FullRune(data[i:]) {
				return data[:i], data[i:]
			}
			return data, nil
		}
	}
	return data, nil
}

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     checkWSOrigin,
}

// checkWSOrigin defends the SSH PTY WebSocket against Cross-Site WebSocket Hijacking (CSWSH).
func checkWSOrigin(r *http.Request) bool {
	if r == nil {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return !strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site")
	}
	u, err := url.Parse(origin)
	if err != nil || u == nil {
		return false
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return false
	}
	reqHost := strings.TrimSpace(r.Host)
	if reqHost == "" {
		return false
	}
	if strings.EqualFold(u.Host, reqHost) {
		return true
	}
	// Allow equivalent loopback hosts on the exact same port (e.g. localhost:3333 <-> 127.0.0.1:3333).
	origHost, origPort := splitHostAndDefaultPort(u.Host, scheme)
	targetHost, targetPort := splitHostAndDefaultPort(reqHost, scheme)
	if origPort != "" && origPort == targetPort && isWSLoopbackHost(origHost) && isWSLoopbackHost(targetHost) {
		return true
	}
	return false
}

func splitHostAndDefaultPort(hostport, scheme string) (host, port string) {
	if h, p, err := net.SplitHostPort(hostport); err == nil {
		return strings.ToLower(strings.Trim(h, "[]")), strings.TrimSpace(p)
	}
	defaultPort := "80"
	if strings.EqualFold(scheme, "https") {
		defaultPort = "443"
	}
	return strings.ToLower(strings.Trim(hostport, "[]")), defaultPort
}

func isWSLoopbackHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "127.0.0.1", "localhost", "::1":
		return true
	default:
		return false
	}
}

// HandleTerminalWS establishes a WebSocket bridge to an interactive SSH PTY session
// using key-based authentication (never plaintext passwords), with SSH_AUTH_SOCK fallback,
// UTF-8 chunk buffering, keepalives, initial PTY sizing, and clean exit propagation.
func (s *Store) HandleTerminalWS(w http.ResponseWriter, r *http.Request, hostID string) {
	host, ok := s.Get(hostID)
	if !ok {
		http.Error(w, "SSH host not found", http.StatusNotFound)
		return
	}

	cols, rows := parseTerminalSize(r)

	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(maxTerminalMessageBytes)

	var writeMu sync.Mutex
	var wsClosed atomic.Bool
	sendMsg := func(msg TerminalMessage) {
		writeMu.Lock()
		defer writeMu.Unlock()
		if wsClosed.Load() {
			return
		}
		_ = conn.WriteJSON(msg)
	}
	sendClose := func(reason string) {
		writeMu.Lock()
		defer writeMu.Unlock()
		if wsClosed.Swap(true) {
			return
		}
		_ = conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, reason),
			time.Now().Add(2*time.Second),
		)
	}

	_, keyLabel := s.ResolveHostKeyPath(host)
	sendMsg(TerminalMessage{
		Type: "status",
		Data: fmt.Sprintf("Verbinde mit %s@%s:%d (Key: %s)...", host.User, host.Host, host.Port, keyLabel),
	})

	addr := net.JoinHostPort(host.Host, fmt.Sprintf("%d", host.Port))
	client, err := s.dialHost(r.Context(), host)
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
	if err := session.RequestPty("xterm-256color", rows, cols, modes); err != nil {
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

	sessionCtx, cancelSession := context.WithCancel(r.Context())
	defer cancelSession()

	var pumpWG sync.WaitGroup
	pumpOut := func(rd io.Reader) {
		defer pumpWG.Done()
		buf := make([]byte, 4096+utf8.UTFMax)
		pendingLen := 0
		for {
			n, readErr := rd.Read(buf[pendingLen:])
			total := pendingLen + n
			if total > 0 {
				valid, rem := splitValidUTF8Prefix(buf[:total])
				if len(valid) > 0 {
					sendMsg(TerminalMessage{Type: "output", Data: string(valid)})
				}
				pendingLen = copy(buf, rem)
			}
			if readErr != nil {
				if pendingLen > 0 {
					sendMsg(TerminalMessage{Type: "output", Data: string(buf[:pendingLen])})
				}
				return
			}
		}
	}
	pumpWG.Add(2)
	go pumpOut(stdout)
	go pumpOut(stderr)

	// Periodic SSH keepalive to detect dead connections and keep NAT/firewall mappings alive.
	keepaliveDone := make(chan struct{})
	go func() {
		defer close(keepaliveDone)
		interval := sshKeepaliveInterval
		if interval <= 0 {
			return
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-sessionCtx.Done():
				return
			case <-ticker.C:
				// The read loop cannot notice a gone browser while it is blocked writing stdin; a failing ping can.
				if pingErr := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); pingErr != nil {
					_ = session.Close()
					_ = client.Close()
					_ = conn.Close()
					return
				}
				_, _, kaErr := client.SendRequest("keepalive@openssh.com", true, nil)
				if kaErr != nil {
					_ = session.Close()
					_ = client.Close()
					return
				}
			}
		}
	}()

	// Wait for remote shell exit, flush remaining output, notify client, and close WS cleanly.
	waiterDone := make(chan struct{})
	go func() {
		defer close(waiterDone)
		waitErr := session.Wait()
		pumpWG.Wait()
		cancelSession()

		if !wsClosed.Load() {
			exitCode := 0
			msgText := "SSH-Sitzung beendet (Exit-Code 0)"
			if waitErr != nil {
				var exitErr *ssh.ExitError
				if errors.As(waitErr, &exitErr) {
					exitCode = exitErr.ExitStatus()
					msgText = fmt.Sprintf("SSH-Sitzung beendet (Exit-Code %d)", exitCode)
				} else {
					exitCode = 1
					msgText = fmt.Sprintf("SSH-Sitzung getrennt: %v", waitErr)
				}
			}
			sendMsg(TerminalMessage{
				Type:     "exit",
				Data:     msgText,
				ExitCode: &exitCode,
			})
			sendClose("session exited")
			_ = conn.Close()
		}
	}()

	for {
		var msg TerminalMessage
		if err := conn.ReadJSON(&msg); err != nil {
			break
		}
		switch msg.Type {
		case "input":
			if _, err := io.WriteString(stdin, msg.Data); err != nil {
				goto cleanup
			}
		case "resize":
			if msg.Cols > 0 && msg.Rows > 0 {
				_ = session.WindowChange(
					clampInt(msg.Rows, minPTYRows, maxPTYRows),
					clampInt(msg.Cols, minPTYCols, maxPTYCols),
				)
			}
		}
	}

cleanup:
	wsClosed.Store(true)
	cancelSession()
	_ = stdin.Close()
	_ = session.Close()
	_ = client.Close()
	_ = conn.Close()
	<-keepaliveDone
	<-waiterDone
}

func (s *Store) dialHost(ctx context.Context, host Host) (*ssh.Client, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	keyPath, _ := s.ResolveHostKeyPath(host)
	var authMethods []ssh.AuthMethod
	cleanupAuth := func() {}
	if unlocked := s.getUnlockedSigner(host.KeyID, keyPath); unlocked != nil {
		authMethods = []ssh.AuthMethod{ssh.PublicKeys(unlocked)}
	} else {
		var err error
		authMethods, cleanupAuth, err = loadSSHAuthMethods(keyPath)
		if err != nil {
			return nil, fmt.Errorf("SSH-Key konnte nicht geladen werden (%s): %w", keyPath, err)
		}
	}
	defer cleanupAuth()

	sshCfg := &ssh.ClientConfig{
		User:              host.User,
		Auth:              authMethods,
		HostKeyCallback:   s.hostKeyCallback(host),
		HostKeyAlgorithms: preferredHostKeyAlgorithms(host, s.resolveKnownHostsPath()),
		Timeout:           10 * time.Second,
	}

	addr := net.JoinHostPort(host.Host, fmt.Sprintf("%d", host.Port))
	dialer := net.Dialer{Timeout: 10 * time.Second}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("TCP-Verbindung fehlgeschlagen: %w", err)
	}

	// NewClientConn has no timeout of its own: a server that accepts but stays silent would block forever.
	deadline := time.Now().Add(sshHandshakeTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = rawConn.SetDeadline(deadline)
	c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, sshCfg)
	if err != nil {
		_ = rawConn.Close()
		return nil, fmt.Errorf("SSH-Handshake/Auth fehlgeschlagen: %w", err)
	}
	_ = rawConn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

// loadSSHAuthMethods loads key-based SSH auth methods, falling back to SSH_AUTH_SOCK (ssh-agent)
// so passphrase-protected keys unlocked in ssh-agent work seamlessly without storing passphrases.
func loadSSHAuthMethods(rawPath string) ([]ssh.AuthMethod, func(), error) {
	noop := func() {}
	methods := make([]ssh.AuthMethod, 0, 2)

	signer, keyErr := loadPrivateKey(rawPath)
	if keyErr == nil {
		methods = append(methods, ssh.PublicKeys(signer))
	}

	agentSigners, cleanupAgent := loadAgentSigners(rawPath)
	if len(agentSigners) > 0 {
		methods = append(methods, ssh.PublicKeys(agentSigners...))
	} else {
		cleanupAgent()
		cleanupAgent = noop
	}

	if len(methods) > 0 {
		return methods, cleanupAgent, nil
	}

	var passErr *ssh.PassphraseMissingError
	if errors.As(keyErr, &passErr) {
		return nil, noop, fmt.Errorf("Passphrase-geschützter SSH-Key erfordert einen entsperrten Key im ssh-agent (SSH_AUTH_SOCK): %w", keyErr)
	}
	return nil, noop, keyErr
}

func loadAgentSigners(rawPath string) ([]ssh.Signer, func()) {
	noop := func() {}
	sock := strings.TrimSpace(os.Getenv("SSH_AUTH_SOCK"))
	if sock == "" {
		return nil, noop
	}
	conn, err := net.DialTimeout("unix", sock, 2*time.Second)
	if err != nil {
		return nil, noop
	}
	ag := agent.NewClient(conn)
	signers, err := ag.Signers()
	if err != nil || len(signers) == 0 {
		_ = conn.Close()
		return nil, noop
	}

	// If a companion .pub file exists for rawPath, prioritize the matching agent key first.
	expanded := expandKeyPath(rawPath)
	if pubRaw, pubErr := os.ReadFile(expanded + ".pub"); pubErr == nil {
		if wantPub, _, _, _, parseErr := ssh.ParseAuthorizedKey(pubRaw); parseErr == nil {
			wantBytes := wantPub.Marshal()
			ordered := make([]ssh.Signer, 0, len(signers))
			rest := make([]ssh.Signer, 0, len(signers))
			for _, sg := range signers {
				if bytes.Equal(sg.PublicKey().Marshal(), wantBytes) {
					ordered = append(ordered, sg)
				} else {
					rest = append(rest, sg)
				}
			}
			signers = append(ordered, rest...)
		}
	}

	return signers, func() { _ = conn.Close() }
}

func loadPrivateKey(rawPath string) (ssh.Signer, error) {
	p := expandKeyPath(rawPath)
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

func (s *Store) resolveKnownHostsPath() string {
	s.mu.RLock()
	override := strings.TrimSpace(s.knownHostsPath)
	s.mu.RUnlock()
	if override != "" {
		return override
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".ssh", "known_hosts")
}

// hostKeyCallback enforces pinned host keys in hosts.json (TOFU) and ~/.ssh/known_hosts verification.
// If a host already has a pinned key or a mismatching known_hosts entry, connection is rejected (MITM protection).
// On first connection to an unknown host, the presented host key is pinned to hosts.json for all future sessions.
func (s *Store) hostKeyCallback(host Host) ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		return s.verifyOrPinHostKey(host.ID, hostname, remote, key)
	}
}

func (s *Store) verifyOrPinHostKey(hostID, hostname string, remote net.Addr, key ssh.PublicKey) error {
	if key == nil {
		return errors.New("SSH server presented nil host key")
	}
	presentedFP := ssh.FingerprintSHA256(key)
	presentedPub := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))

	// 1. Check pinned host key / fingerprint stored in hosts.json
	if cur, ok := s.Get(hostID); ok {
		if err := verifyPinnedKey(hostname, cur, key, presentedFP); err != nil {
			return err
		}
		if strings.TrimSpace(cur.HostKey) != "" || strings.TrimSpace(cur.HostKeyFingerprint) != "" {
			return nil
		}
	}

	// 2. Verify against ~/.ssh/known_hosts if present
	if khPath := s.resolveKnownHostsPath(); khPath != "" {
		if info, statErr := os.Stat(khPath); statErr == nil && !info.IsDir() {
			cb, khErr := knownhosts.New(khPath)
			if khErr != nil {
				return fmt.Errorf("known_hosts (%s) konnte nicht gelesen werden: %w", khPath, khErr)
			}
			verifyErr := cb(hostname, remote, key)
			if verifyErr == nil {
				// Matched known_hosts: also pin on host entry for defense-in-depth
				s.pinHostKey(hostID, presentedPub, presentedFP)
				return nil
			}
			// Only a host absent from known_hosts may fall through to TOFU; revoked keys etc. are rejected.
			var keyErr *knownhosts.KeyError
			if !errors.As(verifyErr, &keyErr) || len(keyErr.Want) > 0 {
				return fmt.Errorf("SSH-Host-Key-Konflikt in known_hosts für %s (erhalten %s) — möglicher MITM-Angriff: %w", hostname, presentedFP, verifyErr)
			}
		}
	}

	// 3. TOFU pinning: persist presented host key on first connection so future mismatches fail hard
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.hosts {
		if s.hosts[i].ID == hostID {
			// Re-check under write lock to prevent concurrent TOFU race
			if err := verifyPinnedKey(hostname, s.hosts[i], key, presentedFP); err != nil {
				return err
			}
			if strings.TrimSpace(s.hosts[i].HostKey) == "" && strings.TrimSpace(s.hosts[i].HostKeyFingerprint) == "" {
				s.hosts[i].HostKey = presentedPub
				s.hosts[i].HostKeyFingerprint = presentedFP
				if saveErr := s.saveLocked(); saveErr != nil {
					return fmt.Errorf("SSH-Host-Key konnte nicht gepinnt werden: %w", saveErr)
				}
			}
			return nil
		}
	}
	return fmt.Errorf("unbekannter SSH-Host %q kann nicht gepinnt werden", hostID)
}

func (s *Store) pinHostKey(hostID, pubLine, fp string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.hosts {
		if s.hosts[i].ID == hostID {
			if strings.TrimSpace(s.hosts[i].HostKey) == "" {
				s.hosts[i].HostKey = pubLine
			}
			if strings.TrimSpace(s.hosts[i].HostKeyFingerprint) == "" {
				s.hosts[i].HostKeyFingerprint = fp
			}
			_ = s.saveLocked()
			return
		}
	}
}

// preferredHostKeyAlgorithms returns an ordered list of SSH host key algorithms.
// If the host already has a pinned key in hosts.json (or, when unpinned, entries in known_hosts),
// those algorithms are placed first so the handshake negotiates a key type that can be verified
// instead of triggering a false mismatch.
func preferredHostKeyAlgorithms(h Host, knownHostsPath string) []string {
	defaults := []string{
		ssh.KeyAlgoED25519,
		ssh.KeyAlgoECDSA256,
		ssh.KeyAlgoECDSA384,
		ssh.KeyAlgoECDSA521,
		ssh.KeyAlgoRSASHA512,
		ssh.KeyAlgoRSASHA256,
		ssh.KeyAlgoRSA,
	}
	var types []string
	if pinned := strings.TrimSpace(h.HostKey); pinned != "" {
		parsed, _, _, _, err := ssh.ParseAuthorizedKey([]byte(pinned))
		if err != nil || parsed == nil {
			return defaults
		}
		types = []string{parsed.Type()}
	} else if strings.TrimSpace(h.HostKeyFingerprint) == "" {
		types = knownHostKeyTypes(knownHostsPath, net.JoinHostPort(h.Host, strconv.Itoa(h.Port)))
	}
	if len(types) == 0 {
		return defaults
	}
	want := []string{}
	for _, t := range types {
		switch t {
		case ssh.KeyAlgoRSA:
			want = append(want, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA)
		default:
			want = append(want, t)
		}
	}
	seen := make(map[string]bool, len(defaults)+len(want))
	out := make([]string, 0, len(defaults)+len(want))
	for _, alg := range append(want, defaults...) {
		if !seen[alg] {
			seen[alg] = true
			out = append(out, alg)
		}
	}
	return out
}

// knownHostKeyTypes lists the key types known_hosts holds for address ("host:port").
func knownHostKeyTypes(knownHostsPath, address string) []string {
	if knownHostsPath == "" {
		return nil
	}
	cb, err := knownhosts.New(knownHostsPath)
	if err != nil {
		return nil
	}
	// A probe key that matches no entry makes the callback report every known key for the host.
	probe, err := ssh.NewPublicKey(ed25519.PublicKey(make([]byte, ed25519.PublicKeySize)))
	if err != nil {
		return nil
	}
	var keyErr *knownhosts.KeyError
	if !errors.As(cb(address, &net.TCPAddr{}, probe), &keyErr) {
		return nil
	}
	types := make([]string, 0, len(keyErr.Want))
	for _, k := range keyErr.Want {
		types = append(types, k.Key.Type())
	}
	return types
}

func verifyPinnedKey(hostname string, h Host, key ssh.PublicKey, presentedFP string) error {
	pinnedKey := strings.TrimSpace(h.HostKey)
	pinnedFP := strings.TrimSpace(h.HostKeyFingerprint)
	if pinnedKey == "" && pinnedFP == "" {
		return nil
	}
	if pinnedKey != "" {
		parsed, _, _, _, err := ssh.ParseAuthorizedKey([]byte(pinnedKey))
		if err != nil {
			return fmt.Errorf("gespeicherter Host-Key für %s ist ungültig: %w", hostname, err)
		}
		if !bytes.Equal(parsed.Marshal(), key.Marshal()) {
			return fmt.Errorf("SSH-Host-Key-Mismatch für %s (erwartet %s, erhalten %s) — möglicher MITM-Angriff", hostname, ssh.FingerprintSHA256(parsed), presentedFP)
		}
	}
	if pinnedFP != "" && pinnedFP != presentedFP {
		return fmt.Errorf("SSH-Host-Key-Fingerprint-Mismatch für %s (erwartet %s, erhalten %s) — möglicher MITM-Angriff", hostname, pinnedFP, presentedFP)
	}
	return nil
}
