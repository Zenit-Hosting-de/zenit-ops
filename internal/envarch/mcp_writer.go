package envarch

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	codexMCPBeginMarker = "# BEGIN ZENIT-OPS MCP"
	codexMCPEndMarker   = "# END ZENIT-OPS MCP"
	mcpBackupSuffix     = ".zenit-bak"
)

// AvailableClientTargets returns all supported AI coding client MCP configuration
// targets for the given workspace and user home directory, populating Exists via os.Stat.
// If userHome is empty, os.UserHomeDir() is used.
func AvailableClientTargets(workspacePath, userHome string) []MCPClientTarget {
	wsPath := strings.TrimSpace(workspacePath)
	home := mcpResolveUserHome(userHome)

	joinWorkspace := func(elems ...string) string {
		if wsPath == "" {
			return filepath.Join(elems...)
		}
		parts := append([]string{wsPath}, elems...)
		return filepath.Join(parts...)
	}

	joinHome := func(elems ...string) string {
		if home == "" {
			return filepath.Join(elems...)
		}
		parts := append([]string{home}, elems...)
		return filepath.Join(parts...)
	}

	targets := []MCPClientTarget{
		{
			ID:          "agents",
			Label:       "Zenit Ops (.agent)",
			Scope:       "workspace",
			ConfigPath:  joinWorkspace(".agent", "mcp.json"),
			Format:      "json",
			SafeDefault: true,
			Description: "Kanonisches Zenit-Ops Workspace-MCP-Manifest (.agent/mcp.json)",
		},
		{
			ID:          "cursor",
			Label:       "Cursor",
			Scope:       "workspace",
			ConfigPath:  joinWorkspace(".cursor", "mcp.json"),
			Format:      "json",
			SafeDefault: true,
			Description: "Cursor Workspace-MCP-Konfiguration (.cursor/mcp.json, mcpServers)",
		},
		{
			ID:          "vscode",
			Label:       "VS Code Copilot",
			Scope:       "workspace",
			ConfigPath:  joinWorkspace(".vscode", "mcp.json"),
			Format:      "json",
			SafeDefault: false,
			Description: "VS Code Copilot Workspace-MCP-Konfiguration (.vscode/mcp.json, servers mit type: stdio)",
		},
		{
			ID:          "project_mcp",
			Label:       "Projekt-Root (.mcp.json)",
			Scope:       "workspace",
			ConfigPath:  joinWorkspace(".mcp.json"),
			Format:      "json",
			SafeDefault: false,
			Description: "Standard-Projekt-Root .mcp.json (mcpServers)",
		},
		{
			ID:          "antigravity",
			Label:       "Google Antigravity",
			Scope:       "user",
			ConfigPath:  joinHome(".gemini", "antigravity", "mcp_config.json"),
			Format:      "json",
			SafeDefault: false,
			Description: "Google Antigravity CLI/IDE MCP-Konfiguration (~/.gemini/antigravity/mcp_config.json)",
		},
		{
			ID:          "gemini_cli",
			Label:       "Gemini CLI",
			Scope:       "user",
			ConfigPath:  joinHome(".gemini", "settings.json"),
			Format:      "json",
			SafeDefault: false,
			Description: "Gemini CLI Einstellungen (~/.gemini/settings.json, erhält alle bestehenden Top-Level-Keys)",
		},
		{
			ID:          "codex",
			Label:       "OpenAI Codex CLI",
			Scope:       "user",
			ConfigPath:  joinHome(".codex", "config.toml"),
			Format:      "toml",
			SafeDefault: false,
			Description: "OpenAI Codex CLI TOML-Konfiguration (~/.codex/config.toml, verwaltet zwischen Zenit-Ops Markern)",
		},
	}

	for i := range targets {
		if targets[i].Scope == "workspace" && wsPath == "" {
			continue
		}
		if targets[i].Scope == "user" && home == "" {
			continue
		}
		targets[i].Exists = mcpFileExists(targets[i].ConfigPath)
	}

	return targets
}

// PlanMCPConfigs computes a non-destructive multi-client MCP configuration plan and full
// formatted previews without writing any files to disk.
// If targetClientIDs is empty, it defaults to ["agents"].
func PlanMCPConfigs(workspacePath, userHome string, targetClientIDs []string, mcps []MCPServerSpec) ([]PlannedFile, error) {
	wsPath := strings.TrimSpace(workspacePath)
	home := mcpResolveUserHome(userHome)

	requestedIDs := mcpNormalizeClientIDs(targetClientIDs)
	normalizedMCPs, err := mcpNormalizeSpecs(mcps)
	if err != nil {
		return nil, err
	}

	targets := AvailableClientTargets(wsPath, home)
	targetByID := make(map[string]MCPClientTarget, len(targets))
	for _, t := range targets {
		targetByID[t.ID] = t
	}

	planned := make([]PlannedFile, 0, len(requestedIDs))
	for _, clientID := range requestedIDs {
		if mcpIsProtectedClientID(clientID) {
			return nil, fmt.Errorf("%w: client target %q", config.ErrProtectedPath, clientID)
		}
		target, ok := targetByID[clientID]
		if !ok {
			return nil, fmt.Errorf("unknown MCP client target: %q", clientID)
		}
		if target.Scope == "workspace" && wsPath == "" {
			return nil, fmt.Errorf("workspace path is required for client target %q", clientID)
		}
		if target.Scope == "user" && home == "" {
			return nil, fmt.Errorf("user home directory could not be resolved for client target %q", clientID)
		}
		if mcpIsProtectedPath(target.ConfigPath) {
			return nil, fmt.Errorf("%w: %s", config.ErrProtectedPath, target.ConfigPath)
		}
		// User-scope targets stay symlink-friendly (dotfile managers); repo content must not redirect reads or writes.
		if target.Scope == "workspace" && escapesRoot(wsPath, target.ConfigPath) {
			return nil, fmt.Errorf("%w: %s resolves outside the workspace", config.ErrProtectedPath, target.ConfigPath)
		}

		existingRaw, exists, err := mcpReadExistingFile(target.ConfigPath)
		if err != nil {
			return nil, fmt.Errorf("read existing %s config %s: %w", target.ID, target.ConfigPath, err)
		}

		var preview string
		switch target.Format {
		case "json":
			preview, err = mcpMergeJSONConfig(existingRaw, target.ID, normalizedMCPs)
		case "toml":
			preview, err = mcpMergeCodexTOML(string(existingRaw), normalizedMCPs)
		default:
			return nil, fmt.Errorf("unsupported config format %q for client %q", target.Format, target.ID)
		}
		if err != nil {
			// Only this client is skipped; the others are still planned and written.
			msg := fmt.Sprintf("%s nicht aktualisiert: %v", target.ConfigPath, err)
			planned = append(planned, PlannedFile{Path: target.ConfigPath, Action: "skip", Category: "mcp", Summary: msg, Error: msg})
			continue
		}

		action := "create"
		if exists {
			action = "merge"
		}

		planned = append(planned, PlannedFile{
			Path:     target.ConfigPath,
			Action:   action,
			Category: "mcp",
			Summary:  mcpBuildGermanSummary(target, action, len(normalizedMCPs)),
			Preview:  preview,
		})
	}

	return planned, nil
}

// WriteMCPConfigs plans and optionally applies MCP configuration files across the
// selected AI coding clients. When dryRun is true, no directories or files are touched.
// Existing user-scope files receive a one-time <path>.zenit-bak backup before merging,
// and all writes are performed atomically via temporary file + os.Rename.
func WriteMCPConfigs(workspacePath, userHome string, targetClientIDs []string, mcps []MCPServerSpec, dryRun bool) ([]PlannedFile, []string, error) {
	wsPath := strings.TrimSpace(workspacePath)
	requestedIDs := mcpNormalizeClientIDs(targetClientIDs)

	if !dryRun && wsPath != "" && !mcpIsProtectedPath(wsPath) {
		protectedTarget := false
		for _, id := range requestedIDs {
			if mcpIsProtectedClientID(id) {
				protectedTarget = true
				break
			}
		}
		if !protectedTarget {
			config.EnsureAgentDirMigrated(wsPath)
		}
	}

	planned, err := PlanMCPConfigs(workspacePath, userHome, targetClientIDs, mcps)
	if err != nil {
		return nil, nil, err
	}
	if dryRun {
		return planned, nil, nil
	}

	home := mcpResolveUserHome(userHome)

	targets := AvailableClientTargets(wsPath, home)
	targetByID := make(map[string]MCPClientTarget, len(targets))
	for _, t := range targets {
		targetByID[t.ID] = t
	}

	writtenClientIDs := make([]string, 0, len(planned))
	for i, pf := range planned {
		clientID := requestedIDs[i]
		target := targetByID[clientID]
		if pf.Action == "skip" {
			continue
		}

		if mcpIsProtectedPath(pf.Path) {
			return planned, writtenClientIDs, fmt.Errorf("%w: %s", config.ErrProtectedPath, pf.Path)
		}

		dirPerm := fs.FileMode(0o755)
		filePerm := fs.FileMode(0o644)
		if target.Scope == "user" {
			dirPerm = 0o700
			filePerm = 0o600
		}

		if err := os.MkdirAll(filepath.Dir(pf.Path), dirPerm); err != nil {
			return planned, writtenClientIDs, fmt.Errorf("create parent directory for %s: %w", pf.Path, err)
		}

		if info, statErr := os.Stat(pf.Path); statErr == nil {
			if info.IsDir() {
				return planned, writtenClientIDs, fmt.Errorf("target path is a directory: %s", pf.Path)
			}
			if perm := info.Mode().Perm(); perm != 0 {
				filePerm = perm
			}
			if target.Scope == "user" {
				if err := mcpEnsureOneTimeBackup(pf.Path); err != nil {
					return planned, writtenClientIDs, err
				}
			}
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return planned, writtenClientIDs, fmt.Errorf("stat target %s: %w", pf.Path, statErr)
		}

		writePath := pf.Path
		if target.Scope == "user" {
			// Write through a dotfile-manager symlink instead of replacing it with a regular file.
			if real, err := filepath.EvalSymlinks(writePath); err == nil {
				writePath = real
			}
		}
		if err := config.WriteFileAtomic(writePath, []byte(pf.Preview), filePerm); err != nil {
			return planned, writtenClientIDs, fmt.Errorf("write %s MCP config (%s): %w", target.ID, pf.Path, err)
		}

		writtenClientIDs = append(writtenClientIDs, target.ID)
	}

	return planned, writtenClientIDs, nil
}

func mcpResolveUserHome(userHome string) string {
	trimmed := strings.TrimSpace(userHome)
	if trimmed != "" {
		return trimmed
	}
	resolved, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(resolved)
}

func mcpNormalizeClientIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, raw := range ids {
		id := strings.ToLower(strings.TrimSpace(raw))
		if id == "agent" {
			id = "agents"
		}
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) == 0 {
		return []string{"agents"}
	}
	return out
}

func mcpNormalizeSpecs(mcps []MCPServerSpec) ([]MCPServerSpec, error) {
	deduped := make([]MCPServerSpec, 0, len(mcps))
	indexByID := make(map[string]int, len(mcps))

	for _, raw := range mcps {
		spec := raw
		spec.ID = strings.TrimSpace(spec.ID)
		if spec.ID == "" {
			return nil, errors.New("mcp server spec id is required")
		}
		spec.Transport = strings.ToLower(strings.TrimSpace(spec.Transport))
		spec.Command = strings.TrimSpace(spec.Command)
		spec.URL = strings.TrimSpace(spec.URL)

		if idx, exists := indexByID[spec.ID]; exists {
			deduped[idx] = spec
		} else {
			indexByID[spec.ID] = len(deduped)
			deduped = append(deduped, spec)
		}
	}

	return deduped, nil
}

func mcpIsProtectedClientID(clientID string) bool {
	if config.IsProtectedPath(clientID) {
		return true
	}
	switch clientID {
	case "claude", "claude_code", "claude-code", "claude_desktop", "claude-desktop":
		return true
	default:
		return false
	}
}

func mcpIsProtectedPath(p string) bool {
	return config.IsProtectedPath(p)
}

func mcpFileExists(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func mcpReadExistingFile(p string) ([]byte, bool, error) {
	raw, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return raw, true, nil
}

func mcpIsHTTPTransport(spec MCPServerSpec) bool {
	switch spec.Transport {
	case "http", "https", "sse", "streamable-http", "streamable_http":
		return true
	case "stdio":
		return false
	default:
		return spec.Command == "" && spec.URL != ""
	}
}

func mcpMergeJSONConfig(existingRaw []byte, clientID string, mcps []MCPServerSpec) (string, error) {
	root := make(map[string]any)
	if len(bytes.TrimSpace(existingRaw)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(existingRaw))
		dec.UseNumber()
		if err := dec.Decode(&root); err != nil {
			return "", fmt.Errorf("vorhandene Datei ist kein gültiges JSON (%w). Bitte die Datei reparieren und erneut ausführen", err)
		}
		// Rewriting would silently drop trailing comments or a second object.
		if _, err := dec.Token(); !errors.Is(err, io.EOF) {
			return "", errors.New("nach dem ersten JSON-Objekt folgt weiterer Inhalt (z. B. Kommentare oder ein zweites Objekt), der beim Umschreiben verloren ginge. Bitte den nachfolgenden Inhalt bzw. die Kommentare entfernen und erneut ausführen")
		}
		if root == nil {
			root = make(map[string]any)
		}
	}

	serversKey := "mcpServers"
	if clientID == "vscode" {
		serversKey = "servers"
	}

	var serversMap map[string]any
	if existingServers, ok := root[serversKey]; ok && existingServers != nil {
		casted, ok := existingServers.(map[string]any)
		if !ok {
			return "", fmt.Errorf("existing %q field is not a JSON object", serversKey)
		}
		serversMap = casted
	} else {
		serversMap = make(map[string]any)
	}

	for _, spec := range mcps {
		var existingEntry map[string]any
		if rawEntry, ok := serversMap[spec.ID]; ok {
			if casted, ok := rawEntry.(map[string]any); ok {
				existingEntry = casted
			}
		}
		serversMap[spec.ID] = mcpBuildJSONServerEntry(clientID, spec, existingEntry)
	}

	root[serversKey] = serversMap

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(root); err != nil {
		return "", fmt.Errorf("marshal JSON config: %w", err)
	}
	return buf.String(), nil
}

func mcpBuildJSONServerEntry(clientID string, spec MCPServerSpec, existing map[string]any) map[string]any {
	entry := make(map[string]any)
	for k, v := range existing {
		entry[k] = v
	}

	if mcpIsHTTPTransport(spec) {
		delete(entry, "command")
		delete(entry, "args")
		transportType := "http"
		if spec.Transport == "sse" {
			transportType = "sse"
		}
		entry["type"] = transportType
		entry["url"] = spec.URL
	} else {
		delete(entry, "url")
		if clientID == "vscode" {
			entry["type"] = "stdio"
		}
		entry["command"] = spec.Command
		args := make([]string, len(spec.Args))
		copy(args, spec.Args)
		entry["args"] = args
	}

	mergedEnv := mcpMergeEnvMap(existing, spec.Env)
	if len(mergedEnv) > 0 {
		entry["env"] = mergedEnv
	}

	return entry
}

func mcpMergeEnvMap(existing map[string]any, incoming map[string]string) map[string]string {
	merged := make(map[string]string)
	if existing != nil {
		if rawEnv, ok := existing["env"]; ok {
			if envObj, ok := rawEnv.(map[string]any); ok {
				for k, v := range envObj {
					if s, ok := v.(string); ok {
						merged[k] = s
					}
				}
			}
		}
	}

	for k, v := range incoming {
		existingVal, hasExisting := merged[k]
		if hasExisting && existingVal != "" && !mcpIsEnvPlaceholder(existingVal) && (v == "" || mcpIsEnvPlaceholder(v)) {
			continue
		}
		merged[k] = v
	}

	return merged
}

func mcpIsEnvPlaceholder(v string) bool {
	trimmed := strings.TrimSpace(v)
	return strings.HasPrefix(trimmed, "${") && strings.HasSuffix(trimmed, "}")
}

func mcpMergeCodexTOML(existing string, mcps []MCPServerSpec) (string, error) {
	normalized := strings.ReplaceAll(existing, "\r\n", "\n")

	if strings.TrimSpace(normalized) == "" {
		block := mcpRenderCodexManagedBlock(mcps, nil)
		return block + "\n", nil
	}

	trimmed := strings.TrimSuffix(normalized, "\n")
	lines := strings.Split(trimmed, "\n")

	beginIdx := -1
	endIdx := -1
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if t == codexMCPBeginMarker {
			if beginIdx == -1 {
				beginIdx = i
			}
		} else if t == codexMCPEndMarker {
			if beginIdx != -1 && endIdx == -1 {
				endIdx = i
				break
			}
			if beginIdx == -1 {
				return "", errors.New("malformed Zenit Ops MCP marker block in config.toml: found end marker without begin marker")
			}
		}
	}

	if beginIdx != -1 && endIdx == -1 {
		return "", errors.New("malformed Zenit Ops MCP marker block in config.toml: missing end marker")
	}

	// Collect all [mcp_servers.<id>] definitions outside Zenit Ops markers so we never
	// emit duplicate TOML table headers that would make config.toml invalid.
	var outsideLines []string
	if beginIdx != -1 && endIdx != -1 {
		outsideLines = make([]string, 0, len(lines)-(endIdx-beginIdx+1))
		outsideLines = append(outsideLines, lines[:beginIdx]...)
		outsideLines = append(outsideLines, lines[endIdx+1:]...)
	} else {
		outsideLines = lines
	}
	externalServers, inlineTable := mcpExtractCodexServerIDs(outsideLines)
	if inlineTable {
		return "", errors.New("mcp_servers ist als Inline-Tabelle (mcp_servers = { … }) definiert; dort können keine Server ergänzt werden, ohne die Datei zu beschädigen. Bitte die Inline-Tabelle in einzelne [mcp_servers.<name>]-Abschnitte umwandeln und erneut ausführen")
	}
	block := mcpRenderCodexManagedBlock(mcps, externalServers)

	if beginIdx != -1 && endIdx != -1 {
		blockLines := strings.Split(block, "\n")
		out := make([]string, 0, len(lines)-(endIdx-beginIdx+1)+len(blockLines))
		out = append(out, lines[:beginIdx]...)
		out = append(out, blockLines...)
		out = append(out, lines[endIdx+1:]...)
		return strings.Join(out, "\n") + "\n", nil
	}

	// No existing Zenit Ops block: append cleanly while preserving all existing user TOML lines.
	base := strings.TrimRight(normalized, "\n")
	return base + "\n\n" + block + "\n", nil
}

// mcpExtractCodexServerIDs scans TOML lines outside the Zenit Ops managed markers and
// returns the set of server IDs already defined under [mcp_servers.<id>] (or directly
// inside an [mcp_servers] table, or via root-level dotted keys). inlineTable reports a root
// `mcp_servers = { ... }` inline table, which no [mcp_servers.<id>] header may extend.
func mcpExtractCodexServerIDs(lines []string) (found map[string]bool, inlineTable bool) {
	found = make(map[string]bool)
	inMCPServersTable := false
	atRoot := true

	for _, rawLine := range lines {
		line := strings.TrimSpace(mcpStripTOMLComment(rawLine))
		if line == "" {
			continue
		}

		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inMCPServersTable = false
			atRoot = false
			// Ignore array-of-tables [[...]] when checking standard table headers,
			// though still strip double brackets just in case.
			inner := line[1 : len(line)-1]
			if strings.HasPrefix(inner, "[") && strings.HasSuffix(inner, "]") {
				inner = inner[1 : len(inner)-1]
			}
			segs := mcpParseTOMLKeyPath(inner)
			if len(segs) == 1 && segs[0] == "mcp_servers" {
				inMCPServersTable = true
			} else if len(segs) >= 2 && segs[0] == "mcp_servers" && segs[1] != "" {
				found[segs[1]] = true
			}
			continue
		}

		if eqIdx := mcpIndexUnquoted(line, '='); eqIdx > 0 {
			segs := mcpParseTOMLKeyPath(line[:eqIdx])
			switch {
			case inMCPServersTable && len(segs) >= 1 && segs[0] != "":
				found[segs[0]] = true
			case atRoot && len(segs) >= 2 && segs[0] == "mcp_servers" && segs[1] != "":
				found[segs[1]] = true
			case atRoot && len(segs) == 1 && segs[0] == "mcp_servers":
				inlineTable = true
			}
		}
	}

	return found, inlineTable
}

// mcpStripTOMLComment removes any trailing # comment outside of quoted TOML strings.
func mcpStripTOMLComment(line string) string {
	inDouble := false
	inSingle := false
	escaped := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if inDouble {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			if c == '\'' {
				inSingle = false
			}
			continue
		}
		switch c {
		case '"':
			inDouble = true
		case '\'':
			inSingle = true
		case '#':
			return line[:i]
		}
	}
	return line
}

func mcpIndexUnquoted(s string, target byte) int {
	inDouble := false
	inSingle := false
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inDouble {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			if c == '\'' {
				inSingle = false
			}
			continue
		}
		if c == '"' {
			inDouble = true
		} else if c == '\'' {
			inSingle = true
		} else if c == target {
			return i
		}
	}
	return -1
}

// mcpParseTOMLKeyPath splits a dotted TOML key path (supporting bare, basic-quoted, and literal-quoted keys).
func mcpParseTOMLKeyPath(raw string) []string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	var segs []string
	i := 0
	for i < len(s) {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}
		var seg string
		switch s[i] {
		case '"':
			i++
			var b strings.Builder
			for i < len(s) && s[i] != '"' {
				if s[i] == '\\' && i+1 < len(s) {
					i++
					switch s[i] {
					case 'n':
						b.WriteByte('\n')
					case 't':
						b.WriteByte('\t')
					case 'r':
						b.WriteByte('\r')
					case '\\', '"':
						b.WriteByte(s[i])
					default:
						b.WriteByte(s[i])
					}
				} else {
					b.WriteByte(s[i])
				}
				i++
			}
			if i < len(s) && s[i] == '"' {
				i++
			}
			seg = b.String()
		case '\'':
			i++
			start := i
			for i < len(s) && s[i] != '\'' {
				i++
			}
			seg = s[start:i]
			if i < len(s) && s[i] == '\'' {
				i++
			}
		default:
			start := i
			for i < len(s) && s[i] != '.' && s[i] != ' ' && s[i] != '\t' {
				i++
			}
			seg = s[start:i]
		}
		segs = append(segs, seg)
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i < len(s) && s[i] == '.' {
			i++
		} else {
			break
		}
	}
	return segs
}

func mcpRenderCodexManagedBlock(mcps []MCPServerSpec, externalServers map[string]bool) string {
	sortedSpecs := make([]MCPServerSpec, len(mcps))
	copy(sortedSpecs, mcps)
	sort.Slice(sortedSpecs, func(i, j int) bool {
		return sortedSpecs[i].ID < sortedSpecs[j].ID
	})

	var b strings.Builder
	b.WriteString(codexMCPBeginMarker)
	b.WriteString("\n")
	b.WriteString("# Managed by Zenit Ops — changes between these markers are updated automatically.\n")

	for _, spec := range sortedSpecs {
		if externalServers[spec.ID] {
			fmt.Fprintf(&b, "# Preserved existing user-defined MCP server %q outside Zenit Ops markers.\n", spec.ID)
			continue
		}

		b.WriteString("\n")
		tableKey := mcpFormatTOMLKey(spec.ID)
		fmt.Fprintf(&b, "[mcp_servers.%s]\n", tableKey)

		if mcpIsHTTPTransport(spec) {
			fmt.Fprintf(&b, "url = %s\n", mcpQuoteTOMLString(spec.URL))
		} else {
			fmt.Fprintf(&b, "command = %s\n", mcpQuoteTOMLString(spec.Command))
			quotedArgs := make([]string, len(spec.Args))
			for i, arg := range spec.Args {
				quotedArgs[i] = mcpQuoteTOMLString(arg)
			}
			fmt.Fprintf(&b, "args = [%s]\n", strings.Join(quotedArgs, ", "))
		}

		if len(spec.Env) > 0 {
			envKeys := make([]string, 0, len(spec.Env))
			for k := range spec.Env {
				envKeys = append(envKeys, k)
			}
			sort.Strings(envKeys)

			b.WriteString("\n")
			fmt.Fprintf(&b, "[mcp_servers.%s.env]\n", tableKey)
			for _, k := range envKeys {
				fmt.Fprintf(&b, "%s = %s\n", mcpFormatTOMLKey(k), mcpQuoteTOMLString(spec.Env[k]))
			}
		}
	}

	b.WriteString(codexMCPEndMarker)
	return b.String()
}

func mcpFormatTOMLKey(k string) string {
	if k == "" {
		return `""`
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		isBare := (c >= 'A' && c <= 'Z') ||
			(c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') ||
			c == '_' || c == '-'
		if !isBare {
			return mcpQuoteTOMLString(k)
		}
	}
	return k
}

func mcpQuoteTOMLString(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func mcpBuildGermanSummary(target MCPClientTarget, action string, serverCount int) string {
	if action == "merge" {
		if serverCount == 1 {
			return fmt.Sprintf("Fügt 1 MCP-Server nicht-destruktiv in bestehende %s Konfiguration ein (bestehende Einträge bleiben erhalten)", target.Label)
		}
		return fmt.Sprintf("Fügt %d MCP-Server nicht-destruktiv in bestehende %s Konfiguration ein (bestehende Einträge bleiben erhalten)", serverCount, target.Label)
	}
	if serverCount == 1 {
		return fmt.Sprintf("Erstellt %s MCP-Konfiguration mit 1 MCP-Server", target.Label)
	}
	return fmt.Sprintf("Erstellt %s MCP-Konfiguration mit %d MCP-Servern", target.Label, serverCount)
}

func mcpEnsureOneTimeBackup(path string) error {
	backupPath := path + mcpBackupSuffix
	if mcpIsProtectedPath(backupPath) {
		return fmt.Errorf("%w: %s", config.ErrProtectedPath, backupPath)
	}
	if _, err := os.Stat(backupPath); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat backup %s: %w", backupPath, err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read existing file for backup %s: %w", path, err)
	}
	if err := config.WriteFileAtomic(backupPath, raw, 0o600); err != nil {
		return fmt.Errorf("write backup %s: %w", backupPath, err)
	}
	return nil
}
