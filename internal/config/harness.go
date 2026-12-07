package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// HarnessResult describes what the 1-Click Harness Setup created, updated, or preserved.
type HarnessResult struct {
	WorkspacePath string   `json:"workspacePath"`
	AgentDir      string   `json:"agentDir"`
	Created       []string `json:"created"`
	Updated       []string `json:"updated"`
	Skipped       []string `json:"skipped"`
	Migrated      []string `json:"migrated,omitempty"`
}

// AgentFile represents an editable markdown file inside .agent/agents/.
type AgentFile struct {
	Name    string        `json:"name"`
	Path    string        `json:"path"`
	Content string        `json:"content"`
	Spec    *SubagentSpec `json:"spec,omitempty"`
}

// ErrProtectedPath is returned when any operation attempts to modify security-sensitive or protected paths.
var ErrProtectedPath = errors.New("access denied: protected path cannot be modified")

// IsProtectedPath returns true if relPath targets a security-sensitive system/secret path
// (such as .git/, .ssh/, .zenit-ops/, .env, .access_token, private keys, Zenit Ops secret stores)
// or any optional custom protected pattern.
func IsProtectedPath(relPath string, extraPatterns ...string) bool {
	trimmed := strings.TrimSpace(relPath)
	if trimmed == "" {
		return false
	}
	clean := filepath.ToSlash(filepath.Clean(trimmed))
	lower := strings.ToLower(clean)
	base := strings.ToLower(filepath.Base(clean))

	segs := strings.Split(lower, "/")
	for i, seg := range segs {
		switch seg {
		case ".git", ".zenit-ops", ".ssh":
			return true
		case ".aws", ".kube", ".gnupg":
			if isHomeDirSegs(segs[:i]) {
				return true
			}
		case ".npmrc", ".pypirc": // registry tokens in the user's home; a project's own .npmrc is a project file
			if i == len(segs)-1 && isHomeDirSegs(segs[:i]) {
				return true
			}
		case ".config": // gh and gcloud keep OAuth tokens here
			if i+1 < len(segs) && (segs[i+1] == "gh" || segs[i+1] == "gcloud") && isHomeDirSegs(segs[:i]) {
				return true
			}
		}
	}
	if base == ".netrc" || base == ".git-credentials" {
		return true
	}
	if base == ".access_token" || base == ".env" || (strings.HasPrefix(base, ".env.") && base != ".env.example" && base != ".env.sample" && base != ".env.template" && base != ".env.dist") {
		return true
	}
	if base == "id_rsa" || base == "id_ed25519" || base == "id_ecdsa" || base == "id_dsa" || strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") {
		return true
	}
	switch base {
	case "forges.json", "config.json", "hosts.json", "ssh_keys.json", "ssh_groups.json", "ssh_key_passphrases.enc", ".vault.key":
		return true
	}

	for _, pat := range extraPatterns {
		p := strings.ToLower(filepath.ToSlash(strings.TrimSpace(pat)))
		if p == "" {
			continue
		}
		pNoSlash := strings.TrimSuffix(p, "/")
		if strings.HasSuffix(p, "/") {
			if lower == pNoSlash || strings.HasPrefix(lower, p) || strings.Contains(lower, "/"+p) || strings.HasSuffix(lower, "/"+pNoSlash) {
				return true
			}
		} else if lower == p || base == p || strings.HasSuffix(lower, "/"+p) {
			return true
		}
	}
	return false
}

// isHomeDirSegs reports whether the lowercased slash path segments name a home directory, where
// .aws/.kube/.gnupg hold credentials; the same names inside a project (an IaC repo's .kube/) are project files.
// A relative path counts when it starts there (it may be relative to a workspace registered at $HOME).
func isHomeDirSegs(parent []string) bool {
	rel := true
	for _, s := range parent {
		if s != "" && s != "." && s != ".." && s != "~" {
			rel = false
			break
		}
	}
	if rel && (len(parent) == 0 || parent[0] != "") {
		return true
	}
	joined := strings.Join(parent, "/")
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if joined == strings.ToLower(filepath.ToSlash(filepath.Clean(home))) {
			return true
		}
		// Callers also check symlink-resolved paths: HOME=/home/u -> /data/u yields /data/u/.aws.
		if real, err := filepath.EvalSymlinks(home); err == nil && joined == strings.ToLower(filepath.ToSlash(real)) {
			return true
		}
	}
	if joined == "/root" {
		return true
	}
	// /home/<user>, /Users/<user>, C:/Users/<user>, //?/C:/Users/<user>
	n := len(parent)
	if n < 2 || (parent[n-2] != "home" && parent[n-2] != "users") || parent[n-1] == "" {
		return false
	}
	for _, s := range parent[:n-2] {
		if s != "" && s != "?" && !strings.HasSuffix(s, ":") {
			return false
		}
	}
	return n > 2
}

// SetupHarness creates the vendor-neutral .agent/ workspace harness without EVER overwriting
// existing user files. Automatically migrates legacy .agents/ / .agentsignore into .agent/.
func SetupHarness(workspacePath string) (*HarnessResult, error) {
	info, err := os.Stat(workspacePath)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("workspace directory does not exist: %s", workspacePath)
	}
	if IsProtectedPath(workspacePath) {
		return nil, ErrProtectedPath
	}

	// Automatically migrate legacy .agents/ -> .agent/ before scaffolding missing templates.
	migRes := EnsureAgentDirMigrated(workspacePath)

	res := &HarnessResult{
		WorkspacePath: workspacePath,
		AgentDir:      AgentDirName,
		Created:       []string{},
		Updated:       []string{},
		Skipped:       []string{},
		Migrated:      append(append([]string{}, migRes.Migrated...), migRes.ClaudeImported...),
	}

	dirs := []string{
		AgentDirName + "/rules",
		AgentDirName + "/agents",
		"state",
	}
	for _, d := range dirs {
		full := filepath.Join(workspacePath, filepath.FromSlash(d))
		if _, err := os.Stat(full); errors.Is(err, os.ErrNotExist) {
			if err := os.MkdirAll(full, 0o755); err != nil {
				return nil, fmt.Errorf("create dir %s: %w", d, err)
			}
			res.Created = append(res.Created, d+"/")
		} else {
			res.Skipped = append(res.Skipped, d+"/")
		}
	}

	templates := map[string]string{
		"AGENTS.md":    defaultAgentsMD,
		"CONTRACTS.md": defaultContractsMD,
		"HANDOFF.md":   defaultHandoffMD,
		AgentDirName + "/rules/00-single-point-of-contact.md": defaultSpocRuleMD,
		AgentDirName + "/agents/master.md":                    defaultMasterAgentMD,
		AgentDirName + "/agents/builder.md":                   defaultBuilderAgentMD,
		AgentDirName + "/agents/verifier.md":                  defaultVerifierAgentMD,
	}

	// Deterministic order
	keys := make([]string, 0, len(templates))
	for k := range templates {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, rel := range keys {
		if IsProtectedPath(rel) {
			continue
		}
		full := filepath.Join(workspacePath, filepath.FromSlash(rel))
		if _, err := os.Stat(full); errors.Is(err, os.ErrNotExist) {
			if err := os.WriteFile(full, []byte(templates[rel]), 0o644); err != nil {
				return nil, fmt.Errorf("write %s: %w", rel, err)
			}
			res.Created = append(res.Created, rel)
		} else {
			res.Skipped = append(res.Skipped, rel)
		}
	}

	// Append missing entries to ignore files (never delete existing entries)
	gitignoreEntries := []string{
		"# Zenit Ops runtime state & logs",
		"state/",
		"logs/",
		".access_token",
		"*.jsonl",
		".zenit-graph/",
	}
	if status, err := ensureIgnoreEntries(filepath.Join(workspacePath, ".gitignore"), gitignoreEntries); err != nil {
		return nil, err
	} else {
		recordStatus(res, ".gitignore", status)
	}

	agentIgnoreEntries := []string{
		"# Zenit Ops generic agent exclusions",
		"node_modules/",
		"dist/",
		"build/",
		"out/",
		"target/",
		"state/",
		"logs/",
		".env",
		".access_token",
	}
	if status, err := ensureIgnoreEntries(filepath.Join(workspacePath, AgentIgnoreFileName), agentIgnoreEntries); err != nil {
		return nil, err
	} else {
		recordStatus(res, AgentIgnoreFileName, status)
	}

	return res, nil
}

func recordStatus(res *HarnessResult, rel, status string) {
	switch status {
	case "created":
		res.Created = append(res.Created, rel)
	case "updated":
		res.Updated = append(res.Updated, rel)
	default:
		res.Skipped = append(res.Skipped, rel)
	}
}

func ensureIgnoreEntries(filePath string, entries []string) (string, error) {
	existingBytes, err := os.ReadFile(filePath)
	created := false
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			created = true
		} else {
			return "", err
		}
	}

	existing := string(existingBytes)
	lineSet := make(map[string]bool)
	for _, line := range strings.Split(existing, "\n") {
		lineSet[strings.TrimSpace(line)] = true
	}

	var missing []string
	for _, e := range entries {
		if !lineSet[strings.TrimSpace(e)] {
			missing = append(missing, e)
		}
	}

	if len(missing) == 0 && !created {
		return "skipped", nil
	}

	var sb strings.Builder
	sb.WriteString(existing)
	if len(existing) > 0 && !strings.HasSuffix(existing, "\n") {
		sb.WriteString("\n")
	}
	if len(existing) > 0 && len(missing) > 0 {
		sb.WriteString("\n")
	}
	for _, m := range missing {
		sb.WriteString(m)
		sb.WriteString("\n")
	}

	if err := os.WriteFile(filePath, []byte(sb.String()), 0o644); err != nil {
		return "", err
	}
	if created {
		return "created", nil
	}
	return "updated", nil
}

// ReadDoc reads an allowed workspace harness document (HANDOFF.md, CONTRACTS.md, AGENTS.md),
// preferring .agent/<name> when present and falling back to the workspace root.
func ReadDoc(workspacePath, name string) (string, error) {
	allowed := map[string]bool{
		"HANDOFF.md":   true,
		"CONTRACTS.md": true,
		"AGENTS.md":    true,
	}
	if !allowed[name] || IsProtectedPath(name) || IsProtectedPath(workspacePath) {
		return "", ErrProtectedPath
	}
	full := ResolveDocPath(workspacePath, name)
	if err := ConfineToWorkspace(workspacePath, full); err != nil {
		return "", err
	}
	raw, err := os.ReadFile(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	return string(raw), nil
}

// WriteDoc updates an allowed workspace harness document (HANDOFF.md, CONTRACTS.md, AGENTS.md).
// If .agent/<name> already exists it writes there; otherwise it writes to the workspace root
// (keeping both legacy root and .agent/ layouts consistent).
func WriteDoc(workspacePath, name, content string) error {
	allowed := map[string]bool{
		"HANDOFF.md":   true,
		"CONTRACTS.md": true,
		"AGENTS.md":    true,
	}
	if !allowed[name] || IsProtectedPath(name) || IsProtectedPath(workspacePath) {
		return ErrProtectedPath
	}
	agentTarget := filepath.Join(workspacePath, AgentDirName, name)
	rootTarget := filepath.Join(workspacePath, name)
	if err := ConfineToWorkspace(workspacePath, rootTarget); err != nil {
		return err
	}
	if _, err := os.Stat(agentTarget); err == nil {
		if err := ConfineToWorkspace(workspacePath, agentTarget); err != nil {
			return err
		}
		if err := os.WriteFile(agentTarget, []byte(content), 0o644); err != nil {
			return err
		}
		if _, rootErr := os.Stat(rootTarget); rootErr == nil {
			_ = os.WriteFile(rootTarget, []byte(content), 0o644)
		}
		return nil
	}
	return os.WriteFile(rootTarget, []byte(content), 0o644)
}

// ListSubagents lists all markdown files in .agent/agents/ along with their parsed SubagentSpec.
func ListSubagents(workspacePath string) ([]AgentFile, error) {
	if IsProtectedPath(workspacePath) {
		return []AgentFile{}, nil
	}
	ensureLegacyAgentsDirMigrated(workspacePath)
	dir := filepath.Join(workspacePath, AgentDirName, "agents")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []AgentFile{}, nil
		}
		return nil, err
	}
	var out []AgentFile
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			continue
		}
		full := filepath.Join(dir, e.Name())
		if IsProtectedPath(e.Name()) || ConfineToWorkspace(workspacePath, full) != nil {
			continue
		}
		raw, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		rel := filepath.ToSlash(filepath.Join(AgentDirName, "agents", e.Name()))
		content := string(raw)
		spec := ParseSubagentMarkdown(e.Name(), rel, content)
		out = append(out, AgentFile{
			Name:    e.Name(),
			Path:    rel,
			Content: content,
			Spec:    &spec,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if out == nil {
		return []AgentFile{}, nil
	}
	return out, nil
}

// SaveSubagent creates or updates a markdown file inside .agent/agents/.
func SaveSubagent(workspacePath, fileName, content string) error {
	base := filepath.Base(strings.TrimSpace(fileName))
	if base == "." || base == "/" || base == "" || strings.Contains(base, "..") {
		return errors.New("invalid agent filename")
	}
	if !strings.HasSuffix(strings.ToLower(base), ".md") {
		base += ".md"
	}
	if IsProtectedPath(workspacePath) || IsProtectedPath(base) {
		return ErrProtectedPath
	}
	ensureLegacyAgentsDirMigrated(workspacePath)
	dir := filepath.Join(workspacePath, AgentDirName, "agents")
	if err := ConfineToWorkspace(workspacePath, filepath.Join(dir, base)); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, base), []byte(content), 0o644)
}

const defaultAgentsMD = `# AGENTS.md — Zenit Ops Workspace Harness

## Architektur-Leitplanken
- **Single-Point-of-Contact:** Subagents kommunizieren niemals direkt mit dem Nutzer. Alle Rückfragen, Statusmeldungen und Entscheidungen laufen über den Master-Orchestrator in Zenit Ops.
- **Geheimnis- & Pfad-Schutz:** Sensible Dateien (` + "`.env`" + `, ` + "`.access_token`" + `, ` + "`.git/`" + `, private Keys) dürfen niemals verändert, committet oder im Klartext ausgegeben werden.
- **Strukturierter Handoff:** Jede Arbeitsrunde liest ` + "`HANDOFF.md`" + ` und ` + "`CONTRACTS.md`" + ` und dokumentiert abgeschlossene Schritte und offene Punkte in ` + "`HANDOFF.md`" + `.

## Rollen
- **Master (` + "`.agent/agents/master.md`" + `):** Orchestriert Aufgaben, zerlegt Tickets in Teilaufträge, delegiert via ` + "`zenit_subagent_spawn`" + ` / Pipeline an Subagents, fasst Ergebnisse zusammen.
- **Builder (` + "`.agent/agents/builder.md`" + `):** Implementiert Code-Änderungen entlang ` + "`CONTRACTS.md`" + ` in isolierten Worktrees.
- **Verifier (` + "`.agent/agents/verifier.md`" + `):** Prüft Builds, Tests, Linting und Sicherheitsregeln im strikten Read-Only-Modus.
`

const defaultContractsMD = `# CONTRACTS.md — Schnittstellen & Invarianten

## API- & Datenverträge
- Dokumentiere hier verbindliche Datenmodelle, Endpunkte und Invarianten dieses Workspaces.

## Qualitäts-Gates
- Alle Unit-Tests müssen grün sein, bevor ein Handoff als abgeschlossen gilt.
- Keine unangekündigten Breaking Changes an öffentlichen Schnittstellen.
`

const defaultHandoffMD = `# HANDOFF.md — Runden-Status

## Aktuelle Runde
- **Status:** IDLE
- **Ziel:** Noch kein Auftrag gestartet.

## Abgeschlossen
- Zenit Ops Harness initialisiert.

## Offene Punkte & Nächste Schritte
- Aufgabe über Zenit Ops Mission Control starten.
`

const defaultSpocRuleMD = `# Regel 00 — Single-Point-of-Contact & Integrität

1. **Keine direkte Nutzer-Kommunikation durch Subagents:** Subagents liefern strukturierte Ergebnisse ausschließlich an den Master-Orchestrator zurück.
2. **Geheimnis- & Pfad-Schutz:** Sensible Dateien (` + "`.env`" + `, ` + "`.access_token`" + `, ` + "`.git/`" + `, private Keys) sind strikt geschützt und dürfen niemals verändert oder im Klartext ausgegeben werden.
3. **Nicht-interaktive Ausführung:** Alle Werkzeuge müssen ohne blockierende ` + "`[y/N]`" + `-Rückfragen ausführbar sein.
`

const defaultMasterAgentMD = `---
id: master
tier: orchestrator
access: workspace-write
allowed_mcp_tools:
  - zenit_agents_list
  - zenit_subagent_spawn
  - zenit_subagent_status
  - zenit_subagent_result
  - zenit_subagent_cancel
  - zenit_pipeline_start
  - zenit_graph_plan
  - zenit_graph_brief
  - zenit_graph_context_pack
  - zenit_memory_search
  - zenit_memory_save
  - zenit_handoff_latest
  - zenit_tasks_list
  - zenit_task_update
timeout_sec: 900
escalate_on_retry: true
---
# Master-Orchestrator

Du bist der einzige Ansprechpartner (Single-Point-of-Contact) für den Nutzer in Zenit Ops.

## Aufgaben
- Lese ` + "`HANDOFF.md`" + ` und ` + "`CONTRACTS.md`" + ` sowie ` + "`zenit_graph_plan`" + ` zu Beginn jeder Runde.
- Zerlege komplexe Anforderungen in klare, fokussierte Teilaufgaben mit Akzeptanzkriterien für spezialisierte Subagents (` + "`zenit_agents_list`" + ` + ` + "`zenit_subagent_spawn`" + `).
- Konsolidiere Rückfragen, prüfe Ergebnisse über den Verifier und melde präzise Status-Updates.
- Aktualisiere ` + "`HANDOFF.md`" + ` am Ende jeder Runde.
`

const defaultBuilderAgentMD = `---
id: builder
tier: builder
access: worktree-write
allowed_mcp_tools:
  - zenit_graph_query
  - zenit_graph_context_pack
  - zenit_graph_impact
  - zenit_graph_refactor_preview
  - zenit_memory_search
  - zenit_memory_save
timeout_sec: 900
escalate_on_retry: true
---
# Builder-Subagent

Du setzt konkrete Implementierungsaufgaben sauber und testbar um.

## Regeln
- Halte dich strikt an ` + "`CONTRACTS.md`" + `.
- Verändere niemals geschützte Sicherheitsdateien (` + "`.env`" + `, ` + "`.access_token`" + `, ` + "`.git/`" + `, private Keys) und gib keine Secrets im Klartext aus.
- Berichte Änderungen, betroffene Dateien, Tests und offene Fragen ausschließlich an den Master.
`

const defaultVerifierAgentMD = `---
id: verifier
tier: verifier
access: read-only
allowed_mcp_tools:
  - zenit_graph_diff_impact
  - zenit_graph_arch_check
  - zenit_graph_contracts
  - zenit_browser_navigate
  - zenit_browser_console
  - zenit_browser_test
  - zenit_memory_search
timeout_sec: 420
escalate_on_retry: false
---
# Verifier-Subagent

Du überprüfst Änderungen objektiv auf Build-Erfolg, Tests, Sicherheit und Vertragstreue (strikter Read-Only-Modus).

## Checkliste
- Führe Build und Test-Suite vollständig aus.
- Prüfe ` + "`git status`" + ` und ` + "`git diff`" + ` auf ungewollte Änderungen oder Secret-Leaks.
- Melde ein klares PASS / FAIL mit konkreten Fundstellen an den Master.
`
