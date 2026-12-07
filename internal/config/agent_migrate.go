package config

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
)

const (
	// AgentDirName is the canonical, vendor-neutral workspace agent directory.
	AgentDirName = ".agent"
	// LegacyAgentsDirName is the previous plural agent directory, automatically migrated to .agent/.
	LegacyAgentsDirName = ".agents"
	// AgentIgnoreFileName is the canonical workspace agent ignore file.
	AgentIgnoreFileName = ".agentignore"
	// LegacyAgentsIgnoreFileName is the previous plural ignore file, automatically migrated to .agentignore.
	LegacyAgentsIgnoreFileName = ".agentsignore"
)

// AgentMigrationOptions controls how legacy agent folders (.agents/, .agentsignore, and optional .claude/)
// are migrated into the canonical vendor-neutral .agent/ layout.
type AgentMigrationOptions struct {
	DryRun            bool `json:"dryRun"`
	IncludeClaude     bool `json:"includeClaude"`
	RemoveEmptyLegacy bool `json:"removeEmptyLegacy"`
	RewriteRefs       bool `json:"rewriteRefs"`
}

// DefaultAgentMigrationOptions returns safe automatic migration settings:
// migrates .agents/ -> .agent/ and .agentsignore -> .agentignore, cleans empty legacy dirs,
// and non-destructively imports .claude/ / CLAUDE.md when present (never deleting .claude/).
func DefaultAgentMigrationOptions() AgentMigrationOptions {
	return AgentMigrationOptions{
		DryRun:            false,
		IncludeClaude:     true,
		RemoveEmptyLegacy: true,
		RewriteRefs:       true,
	}
}

// AgentMigrationResult summarizes every file moved, merged, imported, or preserved during migration.
type AgentMigrationResult struct {
	WorkspacePath  string   `json:"workspacePath"`
	TargetDir      string   `json:"targetDir"`
	DryRun         bool     `json:"dryRun"`
	Changed        bool     `json:"changed"`
	Migrated       []string `json:"migrated"`
	Merged         []string `json:"merged"`
	ClaudeImported []string `json:"claudeImported"`
	Skipped        []string `json:"skipped"`
	RemovedLegacy  []string `json:"removedLegacy"`
	Summary        string   `json:"summary"`
}

// EnsureAgentDirMigrated runs a fast, idempotent, non-destructive automatic migration of
// legacy .agents/ and .agentsignore into .agent/, plus a one-time non-destructive import
// of .claude/ / CLAUDE.md ONLY when .agent/ does not yet exist. Once .agent/ exists,
// .claude/ is never automatically re-imported so user-deleted imported rules/agents are
// never resurrected (explicit calls to MigrateAgentDir with IncludeClaude=true remain supported).
func EnsureAgentDirMigrated(workspacePath string) AgentMigrationResult {
	clean := strings.TrimSpace(workspacePath)
	if clean == "" {
		return AgentMigrationResult{
			TargetDir:      AgentDirName,
			Migrated:       []string{},
			Merged:         []string{},
			ClaudeImported: []string{},
			Skipped:        []string{},
			RemovedLegacy:  []string{},
		}
	}
	// Ultra-fast stat check so already-migrated workspaces cost almost zero overhead.
	hasLegacyDir := pathExists(filepath.Join(clean, LegacyAgentsDirName))
	hasLegacyIgnore := pathExists(filepath.Join(clean, LegacyAgentsIgnoreFileName))
	hasAgentDir := isExistingDir(filepath.Join(clean, AgentDirName))
	hasClaudeDir := pathExists(filepath.Join(clean, ".claude"))
	hasClaudeMD := pathExists(filepath.Join(clean, "CLAUDE.md"))
	shouldImportClaude := !hasAgentDir && (hasClaudeDir || hasClaudeMD)

	if !hasLegacyDir && !hasLegacyIgnore && !shouldImportClaude {
		return AgentMigrationResult{
			WorkspacePath:  clean,
			TargetDir:      AgentDirName,
			Migrated:       []string{},
			Merged:         []string{},
			ClaudeImported: []string{},
			Skipped:        []string{},
			RemovedLegacy:  []string{},
			Summary:        "Keine Legacy-Agent-Dateien zur Migration gefunden.",
		}
	}
	opts := DefaultAgentMigrationOptions()
	opts.IncludeClaude = shouldImportClaude
	res, err := MigrateAgentDir(clean, opts)
	if err != nil {
		return AgentMigrationResult{
			WorkspacePath:  clean,
			TargetDir:      AgentDirName,
			Migrated:       []string{},
			Merged:         []string{},
			ClaudeImported: []string{},
			Skipped:        []string{},
			RemovedLegacy:  []string{},
			Summary:        fmt.Sprintf("Migration übersprungen: %v", err),
		}
	}
	return res
}

// ensureLegacyAgentsDirMigrated migrates ONLY legacy .agents/ and .agentsignore layouts into .agent/.
// Read-only and single-file CRUD helpers (ListSubagents, ListRuleFiles, ReadMemory, DeleteRuleFile, etc.)
// use this so they never trigger .claude/ imports or resurrect deleted files on read.
func ensureLegacyAgentsDirMigrated(workspacePath string) AgentMigrationResult {
	clean := strings.TrimSpace(workspacePath)
	if clean == "" {
		return AgentMigrationResult{
			TargetDir:      AgentDirName,
			Migrated:       []string{},
			Merged:         []string{},
			ClaudeImported: []string{},
			Skipped:        []string{},
			RemovedLegacy:  []string{},
		}
	}
	hasLegacyDir := pathExists(filepath.Join(clean, LegacyAgentsDirName))
	hasLegacyIgnore := pathExists(filepath.Join(clean, LegacyAgentsIgnoreFileName))
	if !hasLegacyDir && !hasLegacyIgnore {
		return AgentMigrationResult{
			WorkspacePath:  clean,
			TargetDir:      AgentDirName,
			Migrated:       []string{},
			Merged:         []string{},
			ClaudeImported: []string{},
			Skipped:        []string{},
			RemovedLegacy:  []string{},
			Summary:        "Keine Legacy-Agent-Dateien zur Migration gefunden.",
		}
	}
	opts := DefaultAgentMigrationOptions()
	opts.IncludeClaude = false
	res, err := MigrateAgentDir(clean, opts)
	if err != nil {
		return AgentMigrationResult{
			WorkspacePath:  clean,
			TargetDir:      AgentDirName,
			Migrated:       []string{},
			Merged:         []string{},
			ClaudeImported: []string{},
			Skipped:        []string{},
			RemovedLegacy:  []string{},
			Summary:        fmt.Sprintf("Migration übersprungen: %v", err),
		}
	}
	return res
}

// MigrateAgentDir migrates legacy .agents/ -> .agent/, .agentsignore -> .agentignore, and
// (when opts.IncludeClaude is true) non-destructively imports .claude/ & CLAUDE.md into .agent/.
// Existing target files in .agent/ are NEVER overwritten.
func MigrateAgentDir(workspacePath string, opts AgentMigrationOptions) (AgentMigrationResult, error) {
	clean := filepath.Clean(strings.TrimSpace(workspacePath))
	if clean == "" || clean == "." {
		var err error
		clean, err = filepath.Abs(clean)
		if err != nil {
			return AgentMigrationResult{}, err
		}
	}
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		return AgentMigrationResult{}, fmt.Errorf("workspace directory does not exist: %s", clean)
	}
	if IsProtectedPath(clean) {
		return AgentMigrationResult{}, ErrProtectedPath
	}

	res := AgentMigrationResult{
		WorkspacePath:  clean,
		TargetDir:      AgentDirName,
		DryRun:         opts.DryRun,
		Migrated:       []string{},
		Merged:         []string{},
		ClaudeImported: []string{},
		Skipped:        []string{},
		RemovedLegacy:  []string{},
	}

	for _, name := range []string{AgentDirName, LegacyAgentsDirName} {
		if fi, err := os.Lstat(filepath.Join(clean, name)); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return res, fmt.Errorf("%s is a symlink: %w", name, ErrProtectedPath)
		}
	}

	targetDir := filepath.Join(clean, AgentDirName)

	// 1. Migrate legacy .agents/ directory -> .agent/
	legacyDir := filepath.Join(clean, LegacyAgentsDirName)
	if legInfo, err := os.Stat(legacyDir); err == nil && legInfo.IsDir() {
		if err := migrateLegacyTree(clean, legacyDir, targetDir, opts, &res); err != nil {
			return res, err
		}
	}

	// 2. Migrate legacy .agentsignore -> .agentignore
	legacyIgnore := filepath.Join(clean, LegacyAgentsIgnoreFileName)
	targetIgnore := filepath.Join(clean, AgentIgnoreFileName)
	if legIgnInfo, err := os.Stat(legacyIgnore); err == nil && !legIgnInfo.IsDir() {
		if err := migrateIgnoreFile(clean, legacyIgnore, targetIgnore, opts, &res); err != nil {
			return res, err
		}
	}

	// 3. Non-destructively import .claude/ & CLAUDE.md -> .agent/ (read-only on .claude/)
	if opts.IncludeClaude {
		if err := importClaudeIntoAgentDir(clean, targetDir, opts, &res); err != nil {
			return res, err
		}
	}

	sort.Strings(res.Migrated)
	sort.Strings(res.Merged)
	sort.Strings(res.ClaudeImported)
	sort.Strings(res.Skipped)
	sort.Strings(res.RemovedLegacy)

	res.Changed = len(res.Migrated) > 0 || len(res.Merged) > 0 || len(res.ClaudeImported) > 0 || len(res.RemovedLegacy) > 0
	res.Summary = buildMigrationSummary(res)
	return res, nil
}

func migrateLegacyTree(root, legacyDir, targetDir string, opts AgentMigrationOptions, res *AgentMigrationResult) error {
	var files []string
	var dirs []string
	err := filepath.WalkDir(legacyDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if p == legacyDir {
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		if d.Type().IsRegular() {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return err
	}

	sort.Strings(files)
	for _, src := range files {
		rel, err := filepath.Rel(legacyDir, src)
		if err != nil {
			continue
		}
		relSlash := filepath.ToSlash(rel)
		dst := filepath.Join(targetDir, rel)
		dstLabel := filepath.ToSlash(filepath.Join(AgentDirName, relSlash))

		raw, err := readAgentSource(root, src, false)
		if err != nil {
			continue
		}
		outBytes := raw
		if opts.RewriteRefs && isRewriteableAgentFile(relSlash) {
			outBytes = rewriteLegacyAgentRefs(raw)
		}

		if lexists(dst) {
			existingBytes, readErr := readAgentSource(root, dst, false)
			// Target already exists: never overwrite different user content!
			if readErr == nil && bytes.Equal(bytes.TrimSpace(existingBytes), bytes.TrimSpace(outBytes)) ||
				bytes.Equal(bytes.TrimSpace(existingBytes), bytes.TrimSpace(raw)) {
				// Identical content already safely in .agent/ -> clean up legacy duplicate.
				if opts.RemoveEmptyLegacy && !opts.DryRun {
					if rmErr := os.Remove(src); rmErr == nil {
						res.RemovedLegacy = append(res.RemovedLegacy, filepath.ToSlash(filepath.Join(LegacyAgentsDirName, relSlash)))
					}
				} else if opts.RemoveEmptyLegacy {
					res.RemovedLegacy = append(res.RemovedLegacy, filepath.ToSlash(filepath.Join(LegacyAgentsDirName, relSlash)))
				}
			} else {
				res.Skipped = append(res.Skipped, dstLabel+" (existiert bereits mit abweichendem Inhalt)")
			}
			continue
		}

		if !opts.DryRun {
			if err := writeAgentTarget(root, dst, outBytes); err != nil {
				return fmt.Errorf("write migrated file %s: %w", dstLabel, err)
			}
			if opts.RemoveEmptyLegacy {
				if rmErr := os.Remove(src); rmErr == nil {
					res.RemovedLegacy = append(res.RemovedLegacy, filepath.ToSlash(filepath.Join(LegacyAgentsDirName, relSlash)))
				}
			}
		} else if opts.RemoveEmptyLegacy {
			res.RemovedLegacy = append(res.RemovedLegacy, filepath.ToSlash(filepath.Join(LegacyAgentsDirName, relSlash)))
		}
		res.Migrated = append(res.Migrated, dstLabel)
	}

	// Clean up empty directories bottom-up inside .agents/
	if opts.RemoveEmptyLegacy && !opts.DryRun {
		sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
		for _, d := range dirs {
			_ = os.Remove(d) // only succeeds if empty
		}
		if err := os.Remove(legacyDir); err == nil {
			res.RemovedLegacy = append(res.RemovedLegacy, LegacyAgentsDirName+"/")
		}
	}
	return nil
}

func migrateIgnoreFile(root, legacyPath, targetPath string, opts AgentMigrationOptions, res *AgentMigrationResult) error {
	raw, err := readAgentSource(root, legacyPath, false)
	if err != nil {
		return nil
	}
	if fi, err := os.Lstat(targetPath); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		res.Skipped = append(res.Skipped, AgentIgnoreFileName+" (Symlink)")
		return nil
	}
	var entries []string
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		// Drop obsolete vendor-specific .claude/ / CLAUDE.md defaults during migration
		lower := strings.ToLower(trimmed)
		if lower == ".claude/" || lower == ".claude" || lower == "claude.md" {
			continue
		}
		entries = append(entries, trimmed)
	}

	targetExists := pathExists(targetPath)
	if !opts.DryRun {
		if len(entries) > 0 {
			if _, err := ensureIgnoreEntries(targetPath, entries); err != nil {
				return err
			}
		} else if !targetExists {
			if err := os.WriteFile(targetPath, []byte("# Zenit Ops agent exclusions\nnode_modules/\ndist/\nbuild/\nstate/\nlogs/\n"), 0o644); err != nil {
				return err
			}
		}
		if opts.RemoveEmptyLegacy {
			if rmErr := os.Remove(legacyPath); rmErr == nil {
				res.RemovedLegacy = append(res.RemovedLegacy, LegacyAgentsIgnoreFileName)
			}
		}
	} else if opts.RemoveEmptyLegacy {
		res.RemovedLegacy = append(res.RemovedLegacy, LegacyAgentsIgnoreFileName)
	}

	if targetExists {
		res.Merged = append(res.Merged, AgentIgnoreFileName)
	} else {
		res.Migrated = append(res.Migrated, AgentIgnoreFileName)
	}
	return nil
}

// importClaudeIntoAgentDir non-destructively imports instructions, agents, rules, and MCP servers
// from legacy .claude/ or CLAUDE.md into the vendor-neutral .agent/ folder.
// It NEVER modifies or deletes .claude/ or CLAUDE.md.
func importClaudeIntoAgentDir(root, targetDir string, opts AgentMigrationOptions, res *AgentMigrationResult) error {
	// 1. CLAUDE.md -> .agent/rules/05-imported-instructions.md
	claudeMDPath := filepath.Join(root, "CLAUDE.md")
	if raw, err := readAgentSource(root, claudeMDPath, true); err == nil && len(bytes.TrimSpace(raw)) > 0 {
		dst := filepath.Join(targetDir, "rules", "05-imported-instructions.md")
		dstLabel := AgentDirName + "/rules/05-imported-instructions.md"
		if !lexists(dst) {
			content := "# Importierte Projekt-Anweisungen (aus CLAUDE.md)\n\n" + strings.TrimSpace(string(raw)) + "\n"
			if !opts.DryRun {
				if err := writeAgentTarget(root, dst, []byte(content)); err != nil {
					return err
				}
			}
			res.ClaudeImported = append(res.ClaudeImported, dstLabel)
		}
	}

	claudeDir := filepath.Join(root, ".claude")
	if info, err := os.Stat(claudeDir); err != nil || !info.IsDir() {
		return nil
	}

	// 2. .claude/agents/*.md -> .agent/agents/*.md
	importMarkdownSubdir(root, filepath.Join(claudeDir, "agents"), filepath.Join(targetDir, "agents"), "", opts, res)

	// 3. .claude/rules/*.md & .claude/commands/*.md -> .agent/rules/imported-*.md
	importMarkdownSubdir(root, filepath.Join(claudeDir, "rules"), filepath.Join(targetDir, "rules"), "imported-", opts, res)
	importMarkdownSubdir(root, filepath.Join(claudeDir, "commands"), filepath.Join(targetDir, "rules"), "imported-cmd-", opts, res)

	// 4. .claude/settings.json mcpServers -> merge into .agent/mcp.json (only missing keys)
	settingsPath := filepath.Join(claudeDir, "settings.json")
	if raw, err := readAgentSource(root, settingsPath, true); err == nil {
		var parsed map[string]any
		if json.Unmarshal(raw, &parsed) == nil {
			if rawServers, ok := parsed["mcpServers"].(map[string]any); ok && len(rawServers) > 0 {
				mergeMCPServersIntoAgent(root, filepath.Join(targetDir, "mcp.json"), rawServers, opts, res)
			}
		}
	}

	return nil
}

func importMarkdownSubdir(root, srcDir, dstDir, prefix string, opts AgentMigrationOptions, res *AgentMigrationResult) {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			continue
		}
		name := prefix + e.Name()
		dst := filepath.Join(dstDir, name)
		relLabel := filepath.ToSlash(filepath.Join(AgentDirName, filepath.Base(dstDir), name))
		if lexists(dst) {
			continue
		}
		raw, err := readAgentSource(root, filepath.Join(srcDir, e.Name()), true)
		if err != nil || len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		if !opts.DryRun {
			if err := writeAgentTarget(root, dst, raw); err != nil {
				continue
			}
		}
		res.ClaudeImported = append(res.ClaudeImported, relLabel)
	}
}

func mergeMCPServersIntoAgent(root, targetMCPPath string, imported map[string]any, opts AgentMigrationOptions, res *AgentMigrationResult) {
	doc := map[string]any{
		"mcpServers": map[string]any{},
	}
	if raw, err := readAgentSource(root, targetMCPPath, false); err == nil {
		var existing map[string]any
		if json.Unmarshal(raw, &existing) == nil && existing != nil {
			doc = existing
		}
	}
	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok || servers == nil {
		servers = map[string]any{}
		doc["mcpServers"] = servers
	}

	added := 0
	for name, cfg := range imported {
		if _, exists := servers[name]; !exists {
			servers[name] = cfg
			added++
		}
	}
	if added == 0 {
		return
	}
	if !opts.DryRun {
		out, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return
		}
		out = append(out, '\n')
		if err := writeAgentTarget(root, targetMCPPath, out); err != nil {
			return
		}
	}
	res.ClaudeImported = append(res.ClaudeImported, fmt.Sprintf("%s/mcp.json (+%d MCP-Server)", AgentDirName, added))
}

func isRewriteableAgentFile(relSlash string) bool {
	lower := strings.ToLower(relSlash)
	return strings.HasSuffix(lower, ".md") || strings.HasSuffix(lower, ".json")
}

func rewriteLegacyAgentRefs(raw []byte) []byte {
	s := string(raw)
	s = strings.ReplaceAll(s, ".agents/", ".agent/")
	s = strings.ReplaceAll(s, ".agentsignore", ".agentignore")
	return []byte(s)
}

const maxAgentMigrateFileBytes = 1 << 20

// readAgentSource reads a regular file of at most 1 MiB. With follow=false a symlink is refused;
// with follow=true it is read only when its target stays inside root.
func readAgentSource(root, p string, follow bool) ([]byte, error) {
	stat := os.Lstat
	if follow {
		if err := ConfineToWorkspace(root, p); err != nil {
			return nil, err
		}
		stat = os.Stat
	}
	fi, err := stat(p)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxAgentMigrateFileBytes {
		return nil, errors.New("not a regular file of at most 1 MiB")
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxAgentMigrateFileBytes))
}

// writeAgentTarget writes dst only when it stays inside root and is not itself a symlink.
func writeAgentTarget(root, dst string, data []byte) error {
	if err := ConfineToWorkspace(root, dst); err != nil {
		return err
	}
	if fi, err := os.Lstat(dst); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return ErrProtectedPath
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}

func lexists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func buildMigrationSummary(res AgentMigrationResult) string {
	prefix := "Agent-Migration (.agent/)"
	if res.DryRun {
		prefix = "Agent-Migration Dry-Run (.agent/)"
	}
	if !res.Changed && len(res.Skipped) == 0 {
		return prefix + ": Bereits aktuell — keine Legacy-Dateien gefunden."
	}
	return fmt.Sprintf(
		"%s: %d migriert, %d zusammengeführt, %d aus .claude/ importiert, %d übersprungen, %d Legacy-Pfade bereinigt.",
		prefix, len(res.Migrated), len(res.Merged), len(res.ClaudeImported), len(res.Skipped), len(res.RemovedLegacy),
	)
}

// MigrateAllWorkspaces runs automatic non-destructive .agents/ -> .agent/ migration across
// all registered workspaces and layers in the Store (best-effort on startup).
func (s *Store) MigrateAllWorkspaces() int {
	if s == nil {
		return 0
	}
	snap := s.Snapshot()
	seen := make(map[string]bool)
	migratedCount := 0
	checkPath := func(p string) {
		clean := filepath.Clean(strings.TrimSpace(p))
		if clean == "" || clean == "." || seen[clean] {
			return
		}
		seen[clean] = true
		res := EnsureAgentDirMigrated(clean)
		if res.Changed {
			migratedCount++
		}
	}
	for _, ws := range snap.Workspaces {
		checkPath(ws.Path)
		for _, l := range ws.Layers {
			checkPath(l.Path)
		}
	}
	return migratedCount
}
