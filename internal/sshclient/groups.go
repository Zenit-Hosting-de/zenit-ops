package sshclient

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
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

var readOnlyDeniedCommands = map[string]bool{
	"rm":           true,
	"mv":           true,
	"cp":           true,
	"chmod":        true,
	"chown":        true,
	"chgrp":        true,
	"apt":          true,
	"apt-get":      true,
	"yum":          true,
	"dnf":          true,
	"pacman":       true,
	"apk":          true,
	"zypper":       true,
	"reboot":       true,
	"shutdown":     true,
	"poweroff":     true,
	"halt":         true,
	"init":         true,
	"kill":         true,
	"killall":      true,
	"pkill":        true,
	"tee":          true,
	"useradd":      true,
	"userdel":      true,
	"usermod":      true,
	"groupadd":     true,
	"groupdel":     true,
	"passwd":       true,
	"chpasswd":     true,
	"sudo":         true,
	"su":           true,
	"doas":         true,
	"touch":        true,
	"mkdir":        true,
	"rmdir":        true,
	"unlink":       true,
	"truncate":     true,
	"dd":           true,
	"mkfs":         true,
	"ln":           true,
	"shred":        true,
	"install":      true,
	"mount":        true,
	"umount":       true,
	"iptables":     true,
	"ufw":          true,
	"firewall-cmd": true,
	"sh":           true,
	"bash":         true,
	"dash":         true,
	"zsh":          true,
	"ksh":          true,
	"python":       true,
	"python3":      true,
	"perl":         true,
	"ruby":         true,
	"node":         true,
	"curl":         true,
	"wget":         true,
	"rsync":        true,
	"scp":          true,
	"sftp":         true,
	"nc":           true,
}

var readOnlyDeniedSubcommands = map[string]map[string]bool{
	"systemctl": {
		"start":             true,
		"stop":              true,
		"restart":           true,
		"reload":            true,
		"reload-or-restart": true,
		"try-restart":       true,
		"enable":            true,
		"disable":           true,
		"mask":              true,
		"unmask":            true,
		"daemon-reload":     true,
		"edit":              true,
		"set-property":      true,
		"kill":              true,
		"reboot":            true,
		"poweroff":          true,
		"halt":              true,
	},
	"docker": {
		"rm":      true,
		"rmi":     true,
		"stop":    true,
		"kill":    true,
		"restart": true,
		"pause":   true,
		"unpause": true,
		"create":  true,
		"run":     true,
		"exec":    true,
		"start":   true,
		"prune":   true,
		"build":   true,
		"push":    true,
		"pull":    true,
		"update":  true,
		"rename":  true,
		"cp":      true,
		"commit":  true,
	},
	"kubectl": {
		"delete":   true,
		"apply":    true,
		"create":   true,
		"replace":  true,
		"patch":    true,
		"edit":     true,
		"scale":    true,
		"rollout":  true,
		"drain":    true,
		"cordon":   true,
		"uncordon": true,
		"taint":    true,
		"label":    true,
		"annotate": true,
		"exec":     true,
		"cp":       true,
		"run":      true,
		"set":      true,
	},
	"git": {
		"push":        true,
		"commit":      true,
		"reset":       true,
		"checkout":    true,
		"switch":      true,
		"clean":       true,
		"merge":       true,
		"rebase":      true,
		"cherry-pick": true,
		"revert":      true,
		"stash":       true,
		"rm":          true,
		"mv":          true,
		"add":         true,
		"pull":        true,
	},
}

var readOnlyDeniedDockerComposeSubcommands = map[string]bool{
	"up":      true,
	"down":    true,
	"stop":    true,
	"rm":      true,
	"restart": true,
	"start":   true,
	"kill":    true,
	"build":   true,
	"pull":    true,
	"push":    true,
	"exec":    true,
	"run":     true,
}

var readOnlyDeniedServiceActions = map[string]bool{
	"start":        true,
	"stop":         true,
	"restart":      true,
	"reload":       true,
	"force-reload": true,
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
	return fsutil.WriteFileAtomicWithDir(s.groupsFile, raw, 0o700, 0o600)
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
	if strings.ContainsRune(cmd, 0) {
		return errors.New("SSH-Befehl enthält ungültige NUL-Bytes")
	}
	lower := strings.ToLower(cmd)
	normLower := normalizePOSIXEscapes(lower)

	for _, blk := range defaultBlockedSSHPatterns {
		b := strings.ToLower(blk)
		if strings.Contains(lower, b) || strings.Contains(normLower, b) {
			return fmt.Errorf("SSH-Befehl durch globale Sicherheitsregel blockiert (%q)", blk)
		}
	}
	for _, blk := range g.BlockedCommands {
		if b := strings.ToLower(strings.TrimSpace(blk)); b != "" && (strings.Contains(lower, b) || strings.Contains(normLower, b)) {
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
		if denied, ok := checkReadOnlyViolation(cmd); ok {
			return fmt.Errorf("SSH-Gruppe %q ist read-only — schreibender Befehl (%q) nicht erlaubt", g.Name, denied)
		}
	}

	if len(g.AllowedCommands) > 0 {
		matched := false
		for _, prefix := range g.AllowedCommands {
			p := strings.TrimSpace(prefix)
			if p != "" && hasCommandWordBoundaryPrefix(cmd, p) {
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

// hasCommandWordBoundaryPrefix checks that cmd equals prefix or starts with prefix followed by whitespace,
// preventing prefix bypasses such as allowlisting "ps" matching "psql" or "ls" matching "lsof".
func hasCommandWordBoundaryPrefix(cmd, prefix string) bool {
	if !strings.HasPrefix(cmd, prefix) {
		return false
	}
	if len(cmd) == len(prefix) {
		return true
	}
	next := cmd[len(prefix)]
	return next == ' ' || next == '\t'
}

// checkReadOnlyViolation inspects tokenized command boundaries (unwrapping env/nohup/nice/timeout)
// so mutating commands and subcommands are blocked without false positives on filenames or service names
// such as `cat /etc/passwd` or `systemctl status reboot-guard`.
func checkReadOnlyViolation(command string) (string, bool) {
	fields := splitAndNormalizePOSIXTokens(strings.ToLower(strings.TrimSpace(command)))
	if len(fields) == 0 {
		return "", false
	}

	// Skip leading environment variable assignments (e.g. LANG=C) and command wrappers.
	idx := 0
	for idx < len(fields) {
		tok := fields[idx]
		if isEnvAssignmentToken(tok) {
			idx++
			continue
		}
		base := commandBasename(tok)
		switch base {
		case "env":
			idx++
			for idx < len(fields) && (strings.HasPrefix(fields[idx], "-") || isEnvAssignmentToken(fields[idx])) {
				envTok := fields[idx]
				if envTok == "--" {
					idx++
					break
				}
				if envTok == "--split-string" || strings.HasPrefix(envTok, "--split-string=") {
					return "env -S", true
				}
				if strings.HasPrefix(envTok, "-") && !strings.HasPrefix(envTok, "--") {
					for j := 1; j < len(envTok); j++ {
						switch envTok[j] {
						case 's':
							return "env -S", true
						case 'u', 'c':
							// -u/-C consume the remainder of the short-flag token (or next arg if standalone).
							j = len(envTok)
						}
					}
				}
				if envTok == "-u" || envTok == "--unset" || envTok == "-c" || envTok == "--chdir" {
					idx += 2
					continue
				}
				idx++
			}
			continue
		case "nohup", "time", "command", "builtin":
			idx++
			for idx < len(fields) && strings.HasPrefix(fields[idx], "-") {
				idx++
			}
			continue
		case "nice":
			idx++
			for idx < len(fields) && strings.HasPrefix(fields[idx], "-") {
				if fields[idx] == "-n" || fields[idx] == "--adjustment" {
					idx += 2
					continue
				}
				idx++
			}
			continue
		case "timeout":
			idx++
			for idx < len(fields) && strings.HasPrefix(fields[idx], "-") {
				if fields[idx] == "-s" || fields[idx] == "--signal" || fields[idx] == "-k" || fields[idx] == "--kill-after" {
					idx += 2
					continue
				}
				idx++
			}
			// Skip timeout duration positional argument.
			if idx < len(fields) {
				idx++
			}
			continue
		}
		break
	}
	if idx >= len(fields) {
		return "", false
	}

	cmd := commandBasename(fields[idx])
	args := fields[idx+1:]

	if readOnlyDeniedCommands[cmd] {
		return cmd, true
	}

	switch cmd {
	case "systemctl":
		if sub := firstSubcommand(args, map[string]bool{
			"-h": true, "--host": true, "-m": true, "--machine": true, "-p": true, "--property": true, "-t": true, "--type": true,
		}); sub != "" && readOnlyDeniedSubcommands["systemctl"][sub] {
			return "systemctl " + sub, true
		}
	case "service":
		// `service <name> <action>`
		pos := positionalArgs(args, nil)
		if len(pos) >= 2 && readOnlyDeniedServiceActions[pos[1]] {
			return "service " + pos[1], true
		}
	case "docker":
		pos := positionalArgs(args, map[string]bool{
			"-h": true, "--host": true, "-c": true, "--context": true, "--config": true, "-l": true, "--log-level": true,
		})
		if len(pos) > 0 {
			if readOnlyDeniedSubcommands["docker"][pos[0]] {
				return "docker " + pos[0], true
			}
			if pos[0] == "compose" && len(pos) > 1 && readOnlyDeniedDockerComposeSubcommands[pos[1]] {
				return "docker compose " + pos[1], true
			}
		}
	case "docker-compose":
		if sub := firstSubcommand(args, map[string]bool{
			"-f": true, "--file": true, "-p": true, "--project-name": true, "--profile": true, "--env-file": true,
		}); sub != "" && readOnlyDeniedDockerComposeSubcommands[sub] {
			return "docker-compose " + sub, true
		}
	case "kubectl":
		if sub := firstSubcommand(args, map[string]bool{
			"-n": true, "--namespace": true, "--context": true, "--kubeconfig": true,
			"--cluster": true, "--user": true, "-s": true, "--server": true,
			"-l": true, "--selector": true, "-o": true, "--output": true,
		}); sub != "" && readOnlyDeniedSubcommands["kubectl"][sub] {
			return "kubectl " + sub, true
		}
	case "git":
		if sub := firstSubcommand(args, map[string]bool{
			"-c": true, "--git-dir": true, "--work-tree": true, "--namespace": true,
		}); sub != "" && readOnlyDeniedSubcommands["git"][sub] {
			return "git " + sub, true
		}
	case "sed":
		if denied, ok := checkSedReadOnlyViolation(args); ok {
			return denied, true
		}
	case "find":
		for _, a := range args {
			switch a {
			case "-delete", "-exec", "-execdir", "-ok", "-okdir":
				return "find " + a, true
			}
		}
	case "crontab":
		for _, a := range args {
			if a == "-e" || a == "-r" || a == "-i" {
				return "crontab " + a, true
			}
		}
	}

	return "", false
}

func checkSedReadOnlyViolation(args []string) (string, bool) {
	sawScript := false
	inFlags := true
	for i := 0; i < len(args); i++ {
		a := args[i]
		if inFlags && a == "--" {
			inFlags = false
			continue
		}
		if inFlags && strings.HasPrefix(a, "-") && a != "-" {
			if a == "-i" || strings.HasPrefix(a, "-i") || a == "--in-place" || strings.HasPrefix(a, "--in-place=") {
				return "sed -i", true
			}
			if a == "--expression" {
				sawScript = true
				if i+1 < len(args) {
					i++
					if denied, ok := sedScriptHasExecOrWrite(stripPOSIXQuotes(args[i])); ok {
						return denied, true
					}
				}
				continue
			}
			if strings.HasPrefix(a, "--expression=") {
				sawScript = true
				if denied, ok := sedScriptHasExecOrWrite(stripPOSIXQuotes(strings.TrimPrefix(a, "--expression="))); ok {
					return denied, true
				}
				continue
			}
			if a == "--file" || a == "--line-length" {
				if a == "--file" {
					sawScript = true
				}
				i++
				continue
			}
			if strings.HasPrefix(a, "--file=") {
				sawScript = true
				continue
			}
			if strings.HasPrefix(a, "--") {
				continue
			}
			for j := 1; j < len(a); j++ {
				switch a[j] {
				case 'i':
					return "sed -i", true
				case 'e':
					sawScript = true
					if j+1 < len(a) {
						if denied, ok := sedScriptHasExecOrWrite(stripPOSIXQuotes(a[j+1:])); ok {
							return denied, true
						}
					} else if i+1 < len(args) {
						i++
						if denied, ok := sedScriptHasExecOrWrite(stripPOSIXQuotes(args[i])); ok {
							return denied, true
						}
					}
					j = len(a)
				case 'f', 'l':
					if a[j] == 'f' {
						sawScript = true
					}
					if j+1 >= len(a) {
						i++
					}
					j = len(a)
				}
			}
			continue
		}
		if !sawScript {
			sawScript = true
			if denied, ok := sedScriptHasExecOrWrite(stripPOSIXQuotes(a)); ok {
				return denied, true
			}
		}
	}
	return "", false
}

func sedScriptHasExecOrWrite(script string) (string, bool) {
	s := script
	i := 0
	for i < len(s) {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == ';' || s[i] == '}') {
			i++
		}
		if i >= len(s) {
			break
		}
		if s[i] == '#' {
			for i < len(s) && s[i] != '\n' {
				i++
			}
			continue
		}
		i = skipSedAddress(s, i)
		i = skipSedSpaces(s, i)
		if i < len(s) && s[i] == ',' {
			i++
			i = skipSedSpaces(s, i)
			i = skipSedAddress(s, i)
			i = skipSedSpaces(s, i)
		}
		for i < len(s) && s[i] == '!' {
			i++
			i = skipSedSpaces(s, i)
		}
		if i >= len(s) {
			break
		}
		cmd := s[i]
		i++
		if cmd == '{' || cmd == ';' || cmd == '}' || cmd == '\n' || cmd == '\r' {
			continue
		}
		switch cmd {
		case 'e':
			return "sed e", true
		case 'w':
			return "sed w", true
		case 's', 'y':
			if i >= len(s) {
				break
			}
			delim := s[i]
			i++
			i = skipUntilUnescaped(s, i, delim)
			i = skipUntilUnescaped(s, i, delim)
			if cmd == 's' {
				for i < len(s) && s[i] != ';' && s[i] != '\n' && s[i] != '}' {
					switch s[i] {
					case 'e':
						return "sed s///e", true
					case 'w':
						return "sed s///w", true
					}
					i++
				}
			}
		case 'a', 'i', 'c':
			for i < len(s) && s[i] != '\n' {
				if s[i] == '\\' && i+1 < len(s) {
					i += 2
					continue
				}
				i++
			}
		default:
			for i < len(s) && s[i] != ';' && s[i] != '\n' && s[i] != '}' {
				i++
			}
		}
	}
	return "", false
}

func skipSedSpaces(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

func skipSedAddress(s string, i int) int {
	if i >= len(s) {
		return i
	}
	switch s[i] {
	case '$':
		return i + 1
	case '/':
		return skipUntilUnescaped(s, i+1, '/')
	case '\\':
		if i+1 < len(s) {
			delim := s[i+1]
			return skipUntilUnescaped(s, i+2, delim)
		}
		return i + 1
	case '+', '~':
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		return i
	}
	if s[i] >= '0' && s[i] <= '9' {
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i < len(s) && s[i] == '~' {
			i++
			for i < len(s) && s[i] >= '0' && s[i] <= '9' {
				i++
			}
		}
	}
	return i
}

func skipUntilUnescaped(s string, i int, delim byte) int {
	for i < len(s) {
		if s[i] == '\\' && i+1 < len(s) {
			i += 2
			continue
		}
		if s[i] == delim {
			return i + 1
		}
		i++
	}
	return i
}

func stripPOSIXQuotes(tok string) string {
	if !strings.ContainsAny(tok, `"'`) {
		return tok
	}
	var b strings.Builder
	b.Grow(len(tok))
	inSingle := false
	inDouble := false
	for i := 0; i < len(tok); i++ {
		ch := tok[i]
		if inSingle {
			if ch == '\'' {
				inSingle = false
				continue
			}
			b.WriteByte(ch)
			continue
		}
		if inDouble {
			if ch == '"' {
				inDouble = false
				continue
			}
			b.WriteByte(ch)
			continue
		}
		if ch == '\'' {
			inSingle = true
			continue
		}
		if ch == '"' {
			inDouble = true
			continue
		}
		b.WriteByte(ch)
	}
	return b.String()
}

func isEnvAssignmentToken(tok string) bool {
	eq := strings.IndexByte(tok, '=')
	if eq <= 0 {
		return false
	}
	name := tok[:eq]
	for i, r := range name {
		if i == 0 && !((r >= 'a' && r <= 'z') || r == '_') {
			return false
		}
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_') {
			return false
		}
	}
	return true
}

// splitAndNormalizePOSIXTokens splits a lowercased command on unquoted, unescaped ASCII whitespace
// and normalizes POSIX backslash escapes within each token while preserving Windows drive paths
// (e.g. `c:\windows\system32\rm`), single-quoted literals, non-special double-quoted escapes
// (e.g. `\n` in `echo "hello\nworld"`), and escaped backslash pairs (`\\` -> `\`).
func splitAndNormalizePOSIXTokens(lower string) []string {
	var out []string
	inSingle := false
	inDouble := false
	start := -1

	flush := func(end int) {
		if start == -1 {
			return
		}
		tok := lower[start:end]
		start = -1
		unquoted := strings.Trim(tok, `"'`)
		if !isWindowsDrivePath(unquoted) {
			tok = normalizePOSIXEscapes(tok)
		}
		out = append(out, tok)
	}

	for i := 0; i < len(lower); i++ {
		ch := lower[i]
		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			continue
		}
		if inDouble {
			if ch == '\\' && i+1 < len(lower) {
				i++
				continue
			}
			if ch == '"' {
				inDouble = false
			}
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\v' || ch == '\f' {
			flush(i)
			continue
		}
		if start == -1 {
			start = i
		}
		switch ch {
		case '\'':
			inSingle = true
		case '"':
			inDouble = true
		case '\\':
			if i+1 < len(lower) {
				i++
			}
		}
	}
	flush(len(lower))
	return out
}

// normalizePOSIXEscapes strips unquoted POSIX backslash escapes (and double-quoted escapes for
// $, `, ", \, and line continuations) while preserving literal backslashes inside single quotes,
// non-special double-quoted escapes such as `\n`, and escaped backslash pairs (`\\` -> `\`).
func normalizePOSIXEscapes(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	inSingle := false
	inDouble := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			b.WriteByte(ch)
			continue
		}
		if inDouble {
			if ch == '"' {
				inDouble = false
				b.WriteByte(ch)
				continue
			}
			if ch == '\\' && i+1 < len(s) {
				next := s[i+1]
				if next == '\n' {
					i++
					continue
				}
				if next == '$' || next == '`' || next == '"' || next == '\\' {
					b.WriteByte(next)
					i++
					continue
				}
			}
			b.WriteByte(ch)
			continue
		}
		switch ch {
		case '\'':
			inSingle = true
			b.WriteByte(ch)
		case '"':
			inDouble = true
			b.WriteByte(ch)
		case '\\':
			if i+1 < len(s) {
				next := s[i+1]
				if next == '\n' {
					i++
					continue
				}
				b.WriteByte(next)
				i++
				continue
			}
			b.WriteByte(ch)
		default:
			b.WriteByte(ch)
		}
	}
	return b.String()
}

func isWindowsDrivePath(tok string) bool {
	return len(tok) >= 3 &&
		((tok[0] >= 'a' && tok[0] <= 'z') || (tok[0] >= 'A' && tok[0] <= 'Z')) &&
		tok[1] == ':' &&
		tok[2] == '\\'
}

func commandBasename(tok string) string {
	cleaned := strings.Trim(tok, `"'`)
	if cleaned == "" {
		return ""
	}
	return path.Base(strings.ReplaceAll(cleaned, `\`, "/"))
}

func firstSubcommand(args []string, flagsWithValue map[string]bool) string {
	pos := positionalArgs(args, flagsWithValue)
	if len(pos) == 0 {
		return ""
	}
	return pos[0]
}

func positionalArgs(args []string, flagsWithValue map[string]bool) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			out = append(out, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			if flagsWithValue != nil && flagsWithValue[a] && !strings.Contains(a, "=") {
				i++ // skip value arg for this flag
			}
			continue
		}
		out = append(out, a)
	}
	return out
}

// TestHost verifies key loading and executes `uname -a` over SSH on hostID.
func (s *Store) TestHost(ctx context.Context, hostID string) ExecResult {
	return s.ExecOnHost(ctx, hostID, "uname -a")
}

// ExecOnHost runs a non-interactive SSH command on a single host using key-based authentication
// (with SSH_AUTH_SOCK agent fallback), capping stdout to 2 MiB and stderr to 128 KiB.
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
	if strings.ContainsRune(command, 0) {
		res.Error = "SSH-Befehl enthält ungültige NUL-Bytes"
		return res
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		res.Error = "Zeitüberschreitung oder abgebrochen"
		return res
	}

	client, err := s.dialHost(ctx, host)
	if err != nil {
		res.LatencyMs = time.Since(start).Milliseconds()
		res.Error = err.Error()
		return res
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		res.LatencyMs = time.Since(start).Milliseconds()
		res.Error = fmt.Sprintf("SSH-Session fehlgeschlagen: %v", err)
		return res
	}
	defer session.Close()

	stdoutBuf := &limitedBuffer{limit: maxRemoteStdoutBytes}
	stderrBuf := &limitedBuffer{limit: maxRemoteStderrBytes}
	session.Stdout = stdoutBuf
	session.Stderr = stderrBuf

	if err := session.Start(command); err != nil {
		res.LatencyMs = time.Since(start).Milliseconds()
		res.Output = joinCommandOutput(stdoutBuf.String(), stderrBuf.String())
		res.Error = err.Error()
		return res
	}

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- session.Wait()
	}()

	select {
	case <-ctx.Done():
		_ = session.Signal(ssh.SIGKILL)
		_ = session.Close()
		_ = client.Close()
		<-doneCh
		res.LatencyMs = time.Since(start).Milliseconds()
		res.Error = "Zeitüberschreitung oder abgebrochen"
		return res
	case runErr := <-doneCh:
		res.LatencyMs = time.Since(start).Milliseconds()
		res.Output = joinCommandOutput(stdoutBuf.String(), stderrBuf.String())
		if runErr != nil {
			res.OK = false
			res.Error = runErr.Error()
			return res
		}
		res.OK = true
		return res
	}
}

func joinCommandOutput(stdout, stderr string) string {
	combined := strings.TrimSpace(stdout)
	stderrTrimmed := strings.TrimSpace(stderr)
	if stderrTrimmed != "" {
		if combined != "" {
			combined += "\n"
		}
		combined += stderrTrimmed
	}
	return combined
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
// explicitly granted to an agent, directing execution strictly through Zenit Ops's policy-enforced
// /ssh-exec API / MCP interface without ever exposing private key paths or raw ssh bypass commands.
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
			sb.WriteString("## Freigegebene SSH-Gruppen & Server-Zugriff (Policy-geprüft via Zenit Ops)\n")
			sb.WriteString("Du hast ausschließlich Zugriff auf folgende freigegebene SSH-Gruppen. Führe Remote-Befehle AUSSCHLIESSLICH über die Policy-geprüfte Zenit-Ops `/ssh-exec` API bzw. die Zenit-Ops MCP-Tools aus — führe niemals direkt lokale `ssh`-Befehle aus und speichere niemals Passwörter oder Schlüssel.\n")
			if workspaceID != "" && layerID != "" {
				fmt.Fprintf(&sb, "- Zenit-Ops Audit-Endpunkt: `POST /api/workspaces/%s/layers/%s/ssh-exec` (`{\"groupId\":\"...\",\"hostId\":\"(optional)\",\"command\":\"...\"}`)\n", workspaceID, layerID)
			} else {
				sb.WriteString("- Zenit-Ops Audit-Endpunkt: `POST /api/ssh/groups/{groupId}/exec` oder das Zenit-Ops MCP-Tool für SSH-Ausführung (`/ssh-exec`)\n")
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
			_, keyLabel := s.ResolveHostKeyPath(h)
			fmt.Fprintf(&sb, "- Host `%s` (`%s`): `%s@%s:%d` | Key: `%s` | Ausführung: ausschließlich über Zenit-Ops `/ssh-exec` API/MCP (`groupId`: `%s`, `hostId`: `%s`)\n",
				h.Name, h.ID, h.User, h.Host, h.Port, keyLabel, g.ID, h.ID)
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
