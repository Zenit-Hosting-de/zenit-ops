package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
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

// AgentDir returns <workspacePath>/.agent.
func AgentDir(workspacePath string) string {
	clean := strings.TrimSpace(workspacePath)
	if clean == "" {
		return ""
	}
	return filepath.Join(clean, AgentDirName)
}

func resolveSafeMigrationRoot(workspacePath string) (string, bool) {
	clean := strings.TrimSpace(workspacePath)
	if clean == "" || strings.ContainsRune(clean, 0) {
		return "", false
	}
	abs, err := filepath.Abs(clean)
	if err != nil {
		return "", false
	}
	abs = filepath.Clean(abs)
	if IsProtectedPath(abs) {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil || IsProtectedPath(resolved) {
		return "", false
	}
	return filepath.Clean(resolved), true
}

func emptyMigrationResult(wsPath, summary string) AgentMigrationResult {
	return AgentMigrationResult{
		WorkspacePath:  wsPath,
		TargetDir:      AgentDirName,
		Migrated:       []string{},
		Merged:         []string{},
		ClaudeImported: []string{},
		Skipped:        []string{},
		RemovedLegacy:  []string{},
		Summary:        summary,
	}
}

func probeMigrationMarkers(rootDir string) (hasLegacyDir, hasLegacyIgnore, hasAgentDir, hasClaudeDir, hasClaudeMD, ok bool) {
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return false, false, false, false, false, false
	}
	defer root.Close()
	exists := func(rel string) bool {
		_, statErr := root.Stat(rel)
		return statErr == nil
	}
	if info, statErr := root.Stat(AgentDirName); statErr == nil && info.IsDir() {
		hasAgentDir = true
	}
	return exists(LegacyAgentsDirName),
		exists(LegacyAgentsIgnoreFileName),
		hasAgentDir,
		exists(".claude"),
		exists("CLAUDE.md"),
		true
}

// EnsureAgentDirMigrated runs a fast, idempotent, non-destructive automatic migration of
// legacy .agents/ and .agentsignore into .agent/, plus a one-time non-destructive import
// of .claude/ / CLAUDE.md ONLY when .agent/ does not yet exist. Once .agent/ exists,
// .claude/ is never automatically re-imported so user-deleted imported rules/agents are
// never resurrected (explicit calls to MigrateAgentDir with IncludeClaude=true remain supported).
func EnsureAgentDirMigrated(workspacePath string) AgentMigrationResult {
	clean := strings.TrimSpace(workspacePath)
	if clean == "" {
		return emptyMigrationResult("", "")
	}
	resolved, ok := resolveSafeMigrationRoot(clean)
	if !ok {
		return emptyMigrationResult(clean, "Keine Legacy-Agent-Dateien zur Migration gefunden.")
	}
	// Ultra-fast root-confined stat check so already-migrated workspaces cost almost zero overhead.
	hasLegacyDir, hasLegacyIgnore, hasAgentDir, hasClaudeDir, hasClaudeMD, probed := probeMigrationMarkers(resolved)
	if !probed {
		return emptyMigrationResult(clean, "Keine Legacy-Agent-Dateien zur Migration gefunden.")
	}
	shouldImportClaude := !hasAgentDir && (hasClaudeDir || hasClaudeMD)

	if !hasLegacyDir && !hasLegacyIgnore && !shouldImportClaude {
		return emptyMigrationResult(clean, "Keine Legacy-Agent-Dateien zur Migration gefunden.")
	}
	opts := DefaultAgentMigrationOptions()
	opts.IncludeClaude = shouldImportClaude
	res, err := MigrateAgentDir(resolved, opts)
	if err != nil {
		return emptyMigrationResult(clean, fmt.Sprintf("Migration übersprungen: %v", err))
	}
	return res
}

// ensureLegacyAgentsDirMigrated migrates ONLY legacy .agents/ and .agentsignore layouts into .agent/.
// Read-only and single-file CRUD helpers (ListSubagents, ListRuleFiles, ReadMemory, DeleteRuleFile, etc.)
// use this so they never trigger .claude/ imports or resurrect deleted files on read.
func ensureLegacyAgentsDirMigrated(workspacePath string) AgentMigrationResult {
	clean := strings.TrimSpace(workspacePath)
	if clean == "" {
		return emptyMigrationResult("", "")
	}
	resolved, ok := resolveSafeMigrationRoot(clean)
	if !ok {
		return emptyMigrationResult(clean, "Keine Legacy-Agent-Dateien zur Migration gefunden.")
	}
	hasLegacyDir, hasLegacyIgnore, _, _, _, probed := probeMigrationMarkers(resolved)
	if !probed || (!hasLegacyDir && !hasLegacyIgnore) {
		return emptyMigrationResult(clean, "Keine Legacy-Agent-Dateien zur Migration gefunden.")
	}
	opts := DefaultAgentMigrationOptions()
	opts.IncludeClaude = false
	res, err := MigrateAgentDir(resolved, opts)
	if err != nil {
		return emptyMigrationResult(clean, fmt.Sprintf("Migration übersprungen: %v", err))
	}
	return res
}

// MigrateAgentDir migrates legacy .agents/ -> .agent/, .agentsignore -> .agentignore, and
// (when opts.IncludeClaude is true) non-destructively imports .claude/ & CLAUDE.md into .agent/.
// Existing target files in .agent/ are NEVER overwritten.
func MigrateAgentDir(workspacePath string, opts AgentMigrationOptions) (AgentMigrationResult, error) {
	trimmed := strings.TrimSpace(workspacePath)
	if strings.ContainsRune(trimmed, 0) {
		return AgentMigrationResult{}, fmt.Errorf("workspace path contains NUL byte")
	}
	clean := filepath.Clean(trimmed)
	if clean == "" || clean == "." {
		var err error
		clean, err = filepath.Abs(clean)
		if err != nil {
			return AgentMigrationResult{}, err
		}
	}
	if IsProtectedPath(clean) {
		return AgentMigrationResult{}, ErrProtectedPath
	}
	resolved, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return AgentMigrationResult{}, fmt.Errorf("workspace directory does not exist: %s", clean)
	}
	resolved = filepath.Clean(resolved)
	if IsProtectedPath(resolved) {
		return AgentMigrationResult{}, ErrProtectedPath
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return AgentMigrationResult{}, fmt.Errorf("workspace directory does not exist: %s", clean)
	}

	res := AgentMigrationResult{
		WorkspacePath:  resolved,
		TargetDir:      AgentDirName,
		DryRun:         opts.DryRun,
		Migrated:       []string{},
		Merged:         []string{},
		ClaudeImported: []string{},
		Skipped:        []string{},
		RemovedLegacy:  []string{},
	}

	targetDir := filepath.Join(resolved, AgentDirName)

	// 1. Migrate legacy .agents/ directory -> .agent/ (skip symlinked legacy dirs)
	legacyDir := filepath.Join(resolved, LegacyAgentsDirName)
	if legInfo, err := os.Lstat(legacyDir); err == nil && legInfo.Mode()&os.ModeSymlink == 0 && legInfo.IsDir() {
		if err := migrateLegacyTree(resolved, legacyDir, targetDir, opts, &res); err != nil {
			return res, err
		}
	}

	// 2. Migrate legacy .agentsignore -> .agentignore (skip symlinked files)
	legacyIgnore := filepath.Join(resolved, LegacyAgentsIgnoreFileName)
	targetIgnore := filepath.Join(resolved, AgentIgnoreFileName)
	if legIgnInfo, err := os.Lstat(legacyIgnore); err == nil && legIgnInfo.Mode()&os.ModeSymlink == 0 && !legIgnInfo.IsDir() {
		if err := migrateIgnoreFile(legacyIgnore, targetIgnore, opts, &res); err != nil {
			return res, err
		}
	}

	// 3. Non-destructively import .claude/ & CLAUDE.md -> .agent/ (read-only on .claude/)
	if opts.IncludeClaude {
		if err := importClaudeIntoAgentDir(resolved, targetDir, opts, &res); err != nil {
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
		if d.Type()&os.ModeSymlink != 0 {
			if rel, relErr := filepath.Rel(legacyDir, p); relErr == nil {
				res.Skipped = append(res.Skipped, filepath.ToSlash(filepath.Join(LegacyAgentsDirName, filepath.ToSlash(rel)))+" (Symlink übersprungen)")
			}
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		files = append(files, p)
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
		dst, err := fsutil.SafeJoinUnder(targetDir, rel)
		if err != nil {
			res.Skipped = append(res.Skipped, filepath.ToSlash(filepath.Join(LegacyAgentsDirName, relSlash))+" (ungültiger Zielpfad)")
			continue
		}
		dstLabel := filepath.ToSlash(filepath.Join(AgentDirName, relSlash))
		if err := validateSafeAgentTarget(root, dst); err != nil {
			res.Skipped = append(res.Skipped, dstLabel+" (Ziel-Symlink übersprungen)")
			continue
		}

		raw, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		outBytes := raw
		if opts.RewriteRefs && isRewriteableAgentFile(relSlash) {
			outBytes = rewriteLegacyAgentRefs(raw)
		}

		if existingBytes, statErr := os.ReadFile(dst); statErr == nil {
			// Target already exists: never overwrite different user content!
			if bytes.Equal(bytes.TrimSpace(existingBytes), bytes.TrimSpace(outBytes)) ||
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
			if err := fsutil.WriteFileAtomicWithDir(dst, outBytes, 0o755, 0o644); err != nil {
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

func isRegularFileNoSymlink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink == 0 && !info.IsDir()
}

func isDirNoSymlink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink == 0 && info.IsDir()
}

func migrateIgnoreFile(legacyPath, targetPath string, opts AgentMigrationOptions, res *AgentMigrationResult) error {
	if !isRegularFileNoSymlink(legacyPath) {
		return nil
	}
	if info, lErr := os.Lstat(targetPath); lErr == nil && info.Mode()&os.ModeSymlink != 0 {
		res.Skipped = append(res.Skipped, AgentIgnoreFileName+" (Ziel-Symlink übersprungen)")
		return nil
	}
	raw, err := os.ReadFile(legacyPath)
	if err != nil {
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
			if err := fsutil.WriteFileAtomicWithDir(targetPath, []byte("# Zenit Ops agent exclusions\nnode_modules/\ndist/\nbuild/\nstate/\nlogs/\n"), 0o755, 0o644); err != nil {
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
	// 1. CLAUDE.md -> .agent/rules/05-imported-instructions.md (skip symlinks)
	claudeMDPath := filepath.Join(root, "CLAUDE.md")
	if isRegularFileNoSymlink(claudeMDPath) {
		if raw, err := os.ReadFile(claudeMDPath); err == nil && len(bytes.TrimSpace(raw)) > 0 {
			dst := filepath.Join(targetDir, "rules", "05-imported-instructions.md")
			dstLabel := AgentDirName + "/rules/05-imported-instructions.md"
			if err := validateSafeAgentTarget(root, dst); err != nil {
				res.Skipped = append(res.Skipped, dstLabel+" (Ziel-Symlink übersprungen)")
			} else if !pathExists(dst) {
				content := "# Importierte Projekt-Anweisungen (aus CLAUDE.md)\n\n" + strings.TrimSpace(string(raw)) + "\n"
				if !opts.DryRun {
					if err := fsutil.WriteFileAtomicWithDir(dst, []byte(content), 0o755, 0o644); err != nil {
						return err
					}
				}
				res.ClaudeImported = append(res.ClaudeImported, dstLabel)
			}
		}
	}

	claudeDir := filepath.Join(root, ".claude")
	if !isDirNoSymlink(claudeDir) {
		return nil
	}

	// 2. .claude/agents/*.md -> .agent/agents/*.md
	importMarkdownSubdirInRoot(root, filepath.Join(claudeDir, "agents"), filepath.Join(targetDir, "agents"), "", opts, res)

	// 3. .claude/rules/*.md & .claude/commands/*.md -> .agent/rules/imported-*.md
	importMarkdownSubdirInRoot(root, filepath.Join(claudeDir, "rules"), filepath.Join(targetDir, "rules"), "imported-", opts, res)
	importMarkdownSubdirInRoot(root, filepath.Join(claudeDir, "commands"), filepath.Join(targetDir, "rules"), "imported-cmd-", opts, res)

	// 4. .claude/settings.json mcpServers -> merge into .agent/mcp.json (only missing keys; skip symlinks)
	settingsPath := filepath.Join(claudeDir, "settings.json")
	if isRegularFileNoSymlink(settingsPath) {
		if raw, err := os.ReadFile(settingsPath); err == nil {
			var parsed map[string]any
			if json.Unmarshal(raw, &parsed) == nil {
				if rawServers, ok := parsed["mcpServers"].(map[string]any); ok && len(rawServers) > 0 {
					mergeMCPServersIntoAgentInRoot(root, filepath.Join(targetDir, "mcp.json"), rawServers, opts, res)
				}
			}
		}
	}

	return nil
}

func importMarkdownSubdir(srcDir, dstDir, prefix string, opts AgentMigrationOptions, res *AgentMigrationResult) {
	importMarkdownSubdirInRoot(inferWorkspaceRootFromAgentPath(dstDir), srcDir, dstDir, prefix, opts, res)
}

func importMarkdownSubdirInRoot(wsRoot, srcDir, dstDir, prefix string, opts AgentMigrationOptions, res *AgentMigrationResult) {
	if !isDirNoSymlink(srcDir) {
		return
	}
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || e.Type()&os.ModeSymlink != 0 || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			continue
		}
		name := prefix + e.Name()
		dst, err := fsutil.SafeJoinUnder(dstDir, name)
		if err != nil {
			continue
		}
		relLabel := filepath.ToSlash(filepath.Join(AgentDirName, filepath.Base(dstDir), name))
		if err := validateSafeAgentTarget(wsRoot, dst); err != nil {
			res.Skipped = append(res.Skipped, relLabel+" (Ziel-Symlink übersprungen)")
			continue
		}
		if pathExists(dst) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(srcDir, e.Name()))
		if err != nil || len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		if !opts.DryRun {
			if err := fsutil.WriteFileAtomicWithDir(dst, raw, 0o755, 0o644); err != nil {
				continue
			}
		}
		res.ClaudeImported = append(res.ClaudeImported, relLabel)
	}
}

func mergeMCPServersIntoAgent(targetMCPPath string, imported map[string]any, opts AgentMigrationOptions, res *AgentMigrationResult) {
	mergeMCPServersIntoAgentInRoot(inferWorkspaceRootFromAgentPath(targetMCPPath), targetMCPPath, imported, opts, res)
}

func mergeMCPServersIntoAgentInRoot(wsRoot, targetMCPPath string, imported map[string]any, opts AgentMigrationOptions, res *AgentMigrationResult) {
	if err := validateSafeAgentTarget(wsRoot, targetMCPPath); err != nil {
		res.Skipped = append(res.Skipped, AgentDirName+"/mcp.json (Ziel-Symlink übersprungen)")
		return
	}
	doc := map[string]any{
		"mcpServers": map[string]any{},
	}
	if raw, err := os.ReadFile(targetMCPPath); err == nil {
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
		if err := fsutil.WriteFileAtomicWithDir(targetMCPPath, out, 0o755, 0o644); err != nil {
			return
		}
	}
	res.ClaudeImported = append(res.ClaudeImported, fmt.Sprintf("%s/mcp.json (+%d MCP-Server)", AgentDirName, added))
}

func inferWorkspaceRootFromAgentPath(p string) string {
	cur := filepath.Clean(p)
	for {
		if filepath.Base(cur) == AgentDirName {
			return filepath.Dir(cur)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Dir(filepath.Clean(p))
		}
		cur = parent
	}
}

func validateSafeAgentTarget(wsRoot, targetPath string) error {
	if strings.TrimSpace(wsRoot) == "" || strings.TrimSpace(targetPath) == "" {
		return errors.New("invalid target path")
	}
	if strings.ContainsRune(wsRoot, 0) || strings.ContainsRune(targetPath, 0) {
		return errors.New("path contains NUL byte")
	}
	absRoot, err := filepath.Abs(wsRoot)
	if err != nil {
		return err
	}
	absRoot = filepath.Clean(absRoot)
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return err
	}
	resolvedRoot = filepath.Clean(resolvedRoot)
	if IsProtectedPath(resolvedRoot) {
		return ErrProtectedPath
	}

	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return err
	}
	absTarget = filepath.Clean(absTarget)
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		rel, err = filepath.Rel(resolvedRoot, absTarget)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return errors.New("target path escapes workspace root")
		}
	}

	parentRel := filepath.Dir(rel)
	cur := resolvedRoot
	if parentRel != "." && parentRel != "" {
		for _, part := range strings.Split(parentRel, string(filepath.Separator)) {
			if part == "" || part == "." {
				continue
			}
			cur = filepath.Join(cur, part)
			info, lErr := os.Lstat(cur)
			if lErr != nil {
				if errors.Is(lErr, os.ErrNotExist) {
					break
				}
				return lErr
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("parent directory is a symlink: %s", part)
			}
			if !info.IsDir() {
				return fmt.Errorf("parent path is not a directory: %s", part)
			}
			resolvedCur, eErr := filepath.EvalSymlinks(cur)
			if eErr != nil {
				return eErr
			}
			resolvedCur = filepath.Clean(resolvedCur)
			checkRel, rErr := filepath.Rel(resolvedRoot, resolvedCur)
			if rErr != nil || checkRel == "." || checkRel == ".." || strings.HasPrefix(checkRel, ".."+string(filepath.Separator)) || IsProtectedPath(resolvedCur) {
				return fmt.Errorf("parent directory escapes workspace root: %s", part)
			}
		}
	}

	fullTarget := filepath.Join(resolvedRoot, rel)
	if dstInfo, lErr := os.Lstat(fullTarget); lErr == nil && dstInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("target is a symlink")
	}
	return nil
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

func pathExists(p string) bool {
	if strings.TrimSpace(p) == "" || strings.ContainsRune(p, 0) {
		return false
	}
	_, err := os.Stat(filepath.Clean(p))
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
