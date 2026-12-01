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
	WorkspacePath   string   `json:"workspacePath"`
	Created         []string `json:"created"`
	Updated         []string `json:"updated"`
	Skipped         []string `json:"skipped"`
	ClaudeProtected bool     `json:"claudeProtected"`
}

// AgentFile represents an editable markdown file inside .agents/agents/.
type AgentFile struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Content string `json:"content"`
}

// ErrProtectedPath is returned when any operation attempts to touch Claude files.
var ErrProtectedPath = errors.New("access denied: Claude configuration files (.claude/, CLAUDE.md) are strictly protected")

// IsProtectedClaudePath returns true if relPath targets .claude/ or CLAUDE.md.
func IsProtectedClaudePath(relPath string) bool {
	clean := filepath.ToSlash(filepath.Clean(strings.TrimSpace(relPath)))
	lower := strings.ToLower(clean)
	if lower == "claude.md" || strings.HasSuffix(lower, "/claude.md") {
		return true
	}
	if lower == ".claude" || strings.HasPrefix(lower, ".claude/") || strings.Contains(lower, "/.claude/") {
		return true
	}
	return false
}

// SetupHarness creates the Zenit Ops workspace harness without EVER overwriting
// existing user files or touching .claude/ or CLAUDE.md.
func SetupHarness(workspacePath string) (*HarnessResult, error) {
	info, err := os.Stat(workspacePath)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("workspace directory does not exist: %s", workspacePath)
	}

	res := &HarnessResult{
		WorkspacePath:   workspacePath,
		Created:         []string{},
		Updated:         []string{},
		Skipped:         []string{},
		ClaudeProtected: true,
	}

	dirs := []string{
		".agents/rules",
		".agents/agents",
		"state",
	}
	for _, d := range dirs {
		full := filepath.Join(workspacePath, d)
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
		"AGENTS.md": defaultAgentsMD,
		"CONTRACTS.md": defaultContractsMD,
		"HANDOFF.md": defaultHandoffMD,
		".agents/rules/00-single-point-of-contact.md": defaultSpocRuleMD,
		".agents/agents/master.md":   defaultMasterAgentMD,
		".agents/agents/builder.md":  defaultBuilderAgentMD,
		".agents/agents/verifier.md": defaultVerifierAgentMD,
	}

	// Deterministic order
	keys := make([]string, 0, len(templates))
	for k := range templates {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, rel := range keys {
		if IsProtectedClaudePath(rel) {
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
	}
	if status, err := ensureIgnoreEntries(filepath.Join(workspacePath, ".gitignore"), gitignoreEntries); err != nil {
		return nil, err
	} else {
		recordStatus(res, ".gitignore", status)
	}

	agentIgnoreEntries := []string{
		"# Zenit Ops agent exclusions (Claude files strictly isolated)",
		"node_modules/",
		"dist/",
		"build/",
		"out/",
		"target/",
		".claude/",
		"CLAUDE.md",
		"state/",
		"logs/",
	}
	for _, ignoreFile := range []string{".geminiignore", ".agentignore"} {
		if status, err := ensureIgnoreEntries(filepath.Join(workspacePath, ignoreFile), agentIgnoreEntries); err != nil {
			return nil, err
		} else {
			recordStatus(res, ignoreFile, status)
		}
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

// ReadDoc reads an allowed workspace harness document (HANDOFF.md, CONTRACTS.md, AGENTS.md).
func ReadDoc(workspacePath, name string) (string, error) {
	allowed := map[string]bool{
		"HANDOFF.md":   true,
		"CONTRACTS.md": true,
		"AGENTS.md":    true,
	}
	if !allowed[name] || IsProtectedClaudePath(name) {
		return "", ErrProtectedPath
	}
	full := filepath.Join(workspacePath, name)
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
func WriteDoc(workspacePath, name, content string) error {
	allowed := map[string]bool{
		"HANDOFF.md":   true,
		"CONTRACTS.md": true,
		"AGENTS.md":    true,
	}
	if !allowed[name] || IsProtectedClaudePath(name) {
		return ErrProtectedPath
	}
	full := filepath.Join(workspacePath, name)
	return os.WriteFile(full, []byte(content), 0o644)
}

// ListSubagents lists all markdown files in .agents/agents/.
func ListSubagents(workspacePath string) ([]AgentFile, error) {
	dir := filepath.Join(workspacePath, ".agents", "agents")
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
		if IsProtectedClaudePath(e.Name()) {
			continue
		}
		full := filepath.Join(dir, e.Name())
		raw, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		out = append(out, AgentFile{
			Name:    e.Name(),
			Path:    filepath.ToSlash(filepath.Join(".agents", "agents", e.Name())),
			Content: string(raw),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if out == nil {
		return []AgentFile{}, nil
	}
	return out, nil
}

// SaveSubagent creates or updates a markdown file inside .agents/agents/.
func SaveSubagent(workspacePath, fileName, content string) error {
	base := filepath.Base(strings.TrimSpace(fileName))
	if base == "." || base == "/" || base == "" || strings.Contains(base, "..") {
		return errors.New("invalid agent filename")
	}
	if !strings.HasSuffix(strings.ToLower(base), ".md") {
		base += ".md"
	}
	if IsProtectedClaudePath(base) {
		return ErrProtectedPath
	}
	dir := filepath.Join(workspacePath, ".agents", "agents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, base), []byte(content), 0o644)
}

const defaultAgentsMD = `# AGENTS.md — Zenit Ops Workspace Harness

## Architektur-Leitplanken
- **Single-Point-of-Contact:** Subagents kommunizieren niemals direkt mit dem Nutzer. Alle Rückfragen, Statusmeldungen und Entscheidungen laufen über den Master-Orchestrator in Zenit Ops.
- **Claude-Schutz:** Bestehende ` + "`.claude/`" + `-Verzeichnisse, ` + "`CLAUDE.md`" + ` und zugehörige Skripte dürfen niemals überschrieben oder gelöscht werden.
- **Strukturierter Handoff:** Jede Arbeitsrunde liest ` + "`HANDOFF.md`" + ` und ` + "`CONTRACTS.md`" + ` und dokumentiert abgeschlossene Schritte und offene Punkte in ` + "`HANDOFF.md`" + `.

## Rollen
- **Master (` + "`.agents/agents/master.md`" + `):** Orchestriert Aufgaben, delegiert an Subagents, fasst Ergebnisse zusammen.
- **Builder (` + "`.agents/agents/builder.md`" + `):** Implementiert Code-Änderungen entlang ` + "`CONTRACTS.md`" + `.
- **Verifier (` + "`.agents/agents/verifier.md`" + `):** Prüft Builds, Tests, Linting und Sicherheitsregeln.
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
2. **Kein destruktiver Eingriff in Claude-Artefakte:** ` + "`.claude/`" + ` und ` + "`CLAUDE.md`" + ` sind read-only geschützt.
3. **Nicht-interaktive Ausführung:** Alle Werkzeuge müssen ohne blockierende ` + "`[y/N]`" + `-Rückfragen ausführbar sein.
`

const defaultMasterAgentMD = `# Master-Orchestrator

Du bist der einzige Ansprechpartner (Single-Point-of-Contact) für den Nutzer in Zenit Ops.

## Aufgaben
- Lese ` + "`HANDOFF.md`" + ` und ` + "`CONTRACTS.md`" + ` zu Beginn jeder Runde.
- Zerlege komplexe Anforderungen in klare Teilaufgaben für Subagents.
- Konsolidiere Rückfragen und melde präzise Status-Updates.
- Aktualisiere ` + "`HANDOFF.md`" + ` am Ende jeder Runde.
`

const defaultBuilderAgentMD = `# Builder-Subagent

Du setzt konkrete Implementierungsaufgaben sauber und testbar um.

## Regeln
- Halte dich strikt an ` + "`CONTRACTS.md`" + `.
- Verändere niemals ` + "`.claude/`" + ` oder ` + "`CLAUDE.md`" + `.
- Berichte Änderungen, betroffene Dateien und offene Fragen ausschließlich an den Master.
`

const defaultVerifierAgentMD = `# Verifier-Subagent

Du überprüfst Änderungen objektiv auf Build-Erfolg, Tests, Sicherheit und Vertragstreue.

## Checkliste
- Führe Build und Test-Suite vollständig aus.
- Prüfe ` + "`git status`" + ` und ` + "`git diff`" + ` auf ungewollte Änderungen.
- Melde ein klares PASS / FAIL mit konkreten Fundstellen an den Master.
`
