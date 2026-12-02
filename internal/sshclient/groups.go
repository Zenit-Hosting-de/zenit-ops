package sshclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// AccessMode controls whether agents assigned to an SSH group may only inspect or also modify hosts.
const (
	AccessReadOnly  = "read-only"
	AccessReadWrite = "read-write"
)

// SSHGroup bundles multiple SSH hosts under a logical label with a default key and command policy
// so individual agents (e.g. daemon, backend, infra) can be granted scoped SSH access.
type SSHGroup struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Description     string    `json:"description,omitempty"`
	DefaultKeyID    string    `json:"defaultKeyId,omitempty"`
	HostIDs         []string  `json:"hostIds"`
	AccessMode      string    `json:"accessMode"` // "read-only" (default) or "read-write"
	AllowedCommands []string  `json:"allowedCommands,omitempty"`
	BlockedCommands []string  `json:"blockedCommands,omitempty"`
	CreatedAt       time.Time `json:"createdAt"`
}

// ExecResult reports the output of executing a non-interactive SSH command on one host.
type ExecResult struct {
	HostID    string `json:"hostId"`
	HostName  string `json:"hostName"`
	Address   string `json:"address"`
	Command   string `json:"command"`
	OK        bool   `json:"ok"`
	Output    string `json:"output"`
	LatencyMs int64  `json:"latencyMs"`
	Error     string `json:"error,omitempty"`
}

var defaultBlockedSSHPatterns = []string{
	"rm -rf /",
	"rm -rf /*",
	"mkfs",
	"dd if=",
	":(){:|:&};:",
	"> /dev/sda",
}

var readOnlyDeniedTokens = []string{
	"rm ",
	"mv ",
	"cp ",
	"chmod ",
	"chown ",
	"apt ",
	"apt-get ",
	"yum ",
	"dnf ",
	"systemctl start",
	"systemctl stop",
	"systemctl restart",
	"systemctl enable",
	"systemctl disable",
	"reboot",
	"shutdown",
	"poweroff",
	"kill ",
	"pkill ",
	"tee ",
	"sed -i",
	" > ",
	" >> ",
	"useradd",
	"userdel",
	"passwd",
}

func (s *Store) loadGroups() error {
	raw, err := os.ReadFile(s.groupsFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s.saveGroupsLocked()
		}
		return err
	}
	var loaded []SSHGroup
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	if loaded == nil {
		loaded = []SSHGroup{}
	}
	s.groups = loaded
	return nil
}

func (s *Store) saveGroupsLocked() error {
	raw, err := json.MarshalIndent(s.groups, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.groupsFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.groupsFile)
}

// ListGroups returns all persisted SSH groups.
func (s *Store) ListGroups() []SSHGroup {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]SSHGroup, len(s.groups))
	for i, g := range s.groups {
		g.HostIDs = append([]string(nil), g.HostIDs...)
		g.AllowedCommands = append([]string(nil), g.AllowedCommands...)
		g.BlockedCommands = append([]string(nil), g.BlockedCommands...)
		out[i] = g
	}
	return out
}

// GetGroup retrieves an SSH group by ID.
func (s *Store) GetGroup(id string) (SSHGroup, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, g := range s.groups {
		if g.ID == id {
			g.HostIDs = append([]string(nil), g.HostIDs...)
			g.AllowedCommands = append([]string(nil), g.AllowedCommands...)
			g.BlockedCommands = append([]string(nil), g.BlockedCommands...)
			return g, true
		}
	}
	return SSHGroup{}, false
}

// UpsertGroup creates or updates an SSH group and synchronizes Host.GroupIDs memberships.
func (s *Store) UpsertGroup(g SSHGroup) (SSHGroup, error) {
	g.ID = strings.TrimSpace(g.ID)
	g.Name = strings.TrimSpace(g.Name)
	g.Description = strings.TrimSpace(g.Description)
	g.DefaultKeyID = strings.TrimSpace(g.DefaultKeyID)
	if g.Name == "" {
		return SSHGroup{}, errors.New("group name is required")
	}
	if g.AccessMode != AccessReadWrite {
		g.AccessMode = AccessReadOnly
	}
	g.HostIDs = uniqueClean(g.HostIDs)
	g.AllowedCommands = uniqueClean(g.AllowedCommands)
	g.BlockedCommands = uniqueClean(g.BlockedCommands)

	s.mu.Lock()
	defer s.mu.Unlock()

	if g.ID == "" {
		g.ID = newGroupID()
		g.CreatedAt = time.Now().UTC()
		s.groups = append(s.groups, g)
	} else {
		updated := false
		for i := range s.groups {
			if s.groups[i].ID == g.ID {
				g.CreatedAt = s.groups[i].CreatedAt
				s.groups[i] = g
				updated = true
				break
			}
		}
		if !updated {
			g.CreatedAt = time.Now().UTC()
			s.groups = append(s.groups, g)
		}
	}

	s.syncHostGroupsLocked()
	if err := s.saveGroupsLocked(); err != nil {
		return SSHGroup{}, err
	}
	_ = s.saveLocked()
	return g, nil
}

// DeleteGroup removes an SSH group and cleans up Host.GroupIDs references.
func (s *Store) DeleteGroup(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, g := range s.groups {
		if g.ID == id {
			s.groups = append(s.groups[:i], s.groups[i+1:]...)
			s.syncHostGroupsLocked()
			_ = s.saveLocked()
			return s.saveGroupsLocked()
		}
	}
	return errors.New("ssh group not found")
}

func (s *Store) syncHostGroupsLocked() {
	byHost := make(map[string][]string)
	for _, g := range s.groups {
		for _, hid := range g.HostIDs {
			byHost[hid] = append(byHost[hid], g.ID)
		}
	}
	for i := range s.hosts {
		if list, ok := byHost[s.hosts[i].ID]; ok {
			s.hosts[i].GroupIDs = list
		} else {
			s.hosts[i].GroupIDs = []string{}
		}
	}
}

// ResolveHostKeyPath finds the effective private key file path for a host:
// 1) Host.KeyID in Key Vault -> 2) First group's DefaultKeyID -> 3) Host.KeyPath -> 4) ~/.ssh/id_ed25519.
func (s *Store) ResolveHostKeyPath(h Host) (string, string) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if h.KeyID != "" {
		for _, k := range s.keys {
			if k.ID == h.KeyID {
				return k.PrivateKeyPath, k.Name
			}
		}
	}
	for _, gid := range h.GroupIDs {
		for _, g := range s.groups {
			if g.ID == gid && g.DefaultKeyID != "" {
				for _, k := range s.keys {
					if k.ID == g.DefaultKeyID {
						return k.PrivateKeyPath, k.Name + " (Gruppe " + g.Name + ")"
					}
				}
			}
		}
	}
	if strings.TrimSpace(h.KeyPath) != "" {
		return expandKeyPath(h.KeyPath), h.KeyPath
	}
	return expandKeyPath("~/.ssh/id_ed25519"), "~/.ssh/id_ed25519"
}

const restrictedShellMetaChars = ";|&$`><\n\r()"

// CheckGroupCommandAllowed validates a command against the SSH group's read-only/read-write policy,
// allowed command prefixes, shell metacharacter restrictions, and blocked command patterns.
func CheckGroupCommandAllowed(g SSHGroup, command string) error {
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return errors.New("command is required")
	}
	lower := strings.ToLower(cmd)

	for _, blk := range defaultBlockedSSHPatterns {
		if strings.Contains(lower, strings.ToLower(blk)) {
			return fmt.Errorf("SSH-Befehl durch globale Sicherheitsregel blockiert (%q)", blk)
		}
	}
	for _, blk := range g.BlockedCommands {
		if b := strings.ToLower(strings.TrimSpace(blk)); b != "" && strings.Contains(lower, b) {
			return fmt.Errorf("SSH-Befehl durch Gruppen-Regel (%s) blockiert (%q)", g.Name, blk)
		}
	}

	// Strictly reject shell metacharacters in read-only OR allowlist mode to block command chaining/substitution/redirection.
	if g.AccessMode != AccessReadWrite || len(g.AllowedCommands) > 0 {
		if idx := strings.IndexAny(cmd, restrictedShellMetaChars); idx != -1 {
			return fmt.Errorf("SSH-Gruppe %q lehnt Shell-Metazeichen (%q) im eingeschränkten Modus ab", g.Name, string(cmd[idx]))
		}
	}

	if g.AccessMode != AccessReadWrite {
		for _, tok := range readOnlyDeniedTokens {
			if strings.Contains(lower, tok) {
				return fmt.Errorf("SSH-Gruppe %q ist read-only — schreibender Befehl (%q) nicht erlaubt", g.Name, strings.TrimSpace(tok))
			}
		}
	}

	if len(g.AllowedCommands) > 0 {
		matched := false
		for _, prefix := range g.AllowedCommands {
			p := strings.TrimSpace(prefix)
			if p != "" && strings.HasPrefix(cmd, p) {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("SSH-Gruppe %q erlaubt nur Befehle mit Präfix: %s", g.Name, strings.Join(g.AllowedCommands, ", "))
		}
	}

	return nil
}

// TestHost verifies key loading and executes `uname -a` over SSH on hostID.
func (s *Store) TestHost(ctx context.Context, hostID string) ExecResult {
	return s.ExecOnHost(ctx, hostID, "uname -a")
}

// ExecOnHost runs a non-interactive SSH command on a single host using key-based authentication.
func (s *Store) ExecOnHost(ctx context.Context, hostID, command string) ExecResult {
	start := time.Now()
	host, ok := s.Get(hostID)
	if !ok {
		return ExecResult{HostID: hostID, Command: command, OK: false, Error: "SSH-Host nicht gefunden"}
	}
	addr := net.JoinHostPort(host.Host, fmt.Sprintf("%d", host.Port))
	res := ExecResult{
		HostID:   host.ID,
		HostName: host.Name,
		Address:  fmt.Sprintf("%s@%s", host.User, addr),
		Command:  command,
	}

	keyPath, _ := s.ResolveHostKeyPath(host)
	signer, err := loadPrivateKey(keyPath)
	if err != nil {
		res.LatencyMs = time.Since(start).Milliseconds()
		res.Error = fmt.Sprintf("SSH-Key konnte nicht geladen werden (%s): %v", keyPath, err)
		return res
	}

	sshCfg := &ssh.ClientConfig{
		User:            host.User,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: s.hostKeyCallback(host),
		Timeout:         10 * time.Second,
	}

	dialer := net.Dialer{Timeout: 10 * time.Second}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		res.LatencyMs = time.Since(start).Milliseconds()
		res.Error = fmt.Sprintf("TCP-Verbindung fehlgeschlagen: %v", err)
		return res
	}

	c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, sshCfg)
	if err != nil {
		_ = rawConn.Close()
		res.LatencyMs = time.Since(start).Milliseconds()
		res.Error = fmt.Sprintf("SSH-Handshake/Auth fehlgeschlagen: %v", err)
		return res
	}
	client := ssh.NewClient(c, chans, reqs)
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		res.LatencyMs = time.Since(start).Milliseconds()
		res.Error = fmt.Sprintf("SSH-Session fehlgeschlagen: %v", err)
		return res
	}
	defer session.Close()

	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- session.Run(command)
	}()

	select {
	case <-ctx.Done():
		_ = session.Signal(ssh.SIGKILL)
		res.LatencyMs = time.Since(start).Milliseconds()
		res.Error = "Zeitüberschreitung oder abgebrochen"
		return res
	case runErr := <-doneCh:
		res.LatencyMs = time.Since(start).Milliseconds()
		combined := strings.TrimSpace(stdout.String())
		if stderr.Len() > 0 {
			if combined != "" {
				combined += "\n"
			}
			combined += strings.TrimSpace(stderr.String())
		}
		res.Output = combined
		if runErr != nil {
			res.OK = false
			res.Error = runErr.Error()
			return res
		}
		res.OK = true
		return res
	}
}

// ExecOnGroup runs a command in parallel across all hosts (or one specific host) of an SSH group,
// enforcing the group's read-only / allowlist / blocklist rules before touching any server.
func (s *Store) ExecOnGroup(ctx context.Context, groupID, hostID, command string) ([]ExecResult, error) {
	group, ok := s.GetGroup(groupID)
	if !ok {
		return nil, errors.New("ssh group not found")
	}
	if err := CheckGroupCommandAllowed(group, command); err != nil {
		return nil, err
	}

	targets := group.HostIDs
	if strings.TrimSpace(hostID) != "" {
		found := false
		for _, id := range group.HostIDs {
			if id == hostID {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("host %q is not a member of ssh group %q", hostID, group.Name)
		}
		targets = []string{hostID}
	}
	if len(targets) == 0 {
		return []ExecResult{}, nil
	}

	results := make([]ExecResult, len(targets))
	var wg sync.WaitGroup
	for i, hid := range targets {
		wg.Add(1)
		go func(idx int, id string) {
			defer wg.Done()
			results[idx] = s.ExecOnHost(ctx, id, command)
		}(i, hid)
	}
	wg.Wait()
	return results, nil
}

// RenderAgentSSHContext renders a concise, safe prompt block listing ONLY the SSH groups & hosts
// explicitly granted to an agent (never exposing private key contents).
func (s *Store) RenderAgentSSHContext(groupIDs []string, workspaceID, layerID string) string {
	if len(groupIDs) == 0 {
		return ""
	}
	var sb strings.Builder
	matchedAny := false

	for _, gid := range groupIDs {
		g, ok := s.GetGroup(gid)
		if !ok {
			continue
		}
		if !matchedAny {
			sb.WriteString("## Freigegebene SSH-Gruppen & Server-Zugriff (Key-only)\n")
			sb.WriteString("Du hast ausschließlich Zugriff auf folgende freigegebene SSH-Gruppen. Beachte strikt den Zugriffsmodus (`read-only` vs. `read-write`) und speichere niemals Passwörter.\n")
			if workspaceID != "" && layerID != "" {
				fmt.Fprintf(&sb, "- Zenit-Ops Audit-Endpunkt: `POST /api/workspaces/%s/layers/%s/ssh-exec` (`{\"groupId\":\"...\",\"hostId\":\"(optional)\",\"command\":\"...\"}`)\n", workspaceID, layerID)
			}
			matchedAny = true
		}

		fmt.Fprintf(&sb, "\n### SSH-Gruppe: %s (`%s`) — Modus: `%s`\n", g.Name, g.ID, g.AccessMode)
		if g.Description != "" {
			fmt.Fprintf(&sb, "- Beschreibung: %s\n", g.Description)
		}
		if len(g.AllowedCommands) > 0 {
			fmt.Fprintf(&sb, "- Erlaubte Befehl-Präfixe: `%s`\n", strings.Join(g.AllowedCommands, "`, `"))
		}
		if len(g.BlockedCommands) > 0 {
			fmt.Fprintf(&sb, "- Verbotene Befehle: `%s`\n", strings.Join(g.BlockedCommands, "`, `"))
		}
		if len(g.HostIDs) == 0 {
			sb.WriteString("- (Noch keine Hosts in dieser Gruppe)\n")
			continue
		}
		for _, hid := range g.HostIDs {
			h, exists := s.Get(hid)
			if !exists {
				continue
			}
			keyPath, keyLabel := s.ResolveHostKeyPath(h)
			fmt.Fprintf(&sb, "- Host `%s` (`%s`): `%s@%s:%d` | Key: `%s` | Direktbefehl: `ssh -i %q -o BatchMode=yes -o StrictHostKeyChecking=accept-new -p %d %s@%s \"<cmd>\"`\n",
				h.Name, h.ID, h.User, h.Host, h.Port, keyLabel, keyPath, h.Port, h.User, h.Host)
		}
	}

	if !matchedAny {
		return ""
	}
	sb.WriteString("\n")
	return sb.String()
}

func uniqueClean(items []string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" && !seen[trimmed] {
			seen[trimmed] = true
			out = append(out, trimmed)
		}
	}
	return out
}

func newGroupID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "sshgrp-" + hex.EncodeToString(b[:])
}
