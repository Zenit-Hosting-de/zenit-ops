package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// RuleItem is a single toggleable instruction enforced for agents in a workspace.
type RuleItem struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Category    string `json:"category"` // security, code-quality, architecture, git, testing, custom
	Severity    string `json:"severity"` // must, should
	Enabled     bool   `json:"enabled"`
	Instruction string `json:"instruction"`
}

// PolicyConfig defines configurable guardrails and rules per workspace.
// EnforceSPOC is a hard invariant and is always forced true.
type PolicyConfig struct {
	ProtectClaudeFiles     bool       `json:"protectClaudeFiles"`
	EnforceSPOC            bool       `json:"enforceSpoc"`
	ResponseLanguage       string     `json:"responseLanguage"` // de, en
	CommitStyle            string     `json:"commitStyle"`      // conventional, freeform
	RequireTestsBeforeDone bool       `json:"requireTestsBeforeDone"`
	RequireHandoffUpdate   bool       `json:"requireHandoffUpdate"`
	AllowDirectPush        bool       `json:"allowDirectPush"`
	ProtectedPaths         []string   `json:"protectedPaths"`
	BlockedCommands        []string   `json:"blockedCommands"`
	CustomRules            []RuleItem `json:"customRules"`
}

// RuleFile represents a markdown rule file inside .agent/rules/.
type RuleFile struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Content   string `json:"content"`
	Protected bool   `json:"protected"`
}

// DefaultPolicy returns safe, sensible workspace guardrails.
func DefaultPolicy() PolicyConfig {
	return PolicyConfig{
		ProtectClaudeFiles:     false,
		EnforceSPOC:            true,
		ResponseLanguage:       "de",
		CommitStyle:            "conventional",
		RequireTestsBeforeDone: true,
		RequireHandoffUpdate:   true,
		AllowDirectPush:        false,
		ProtectedPaths:         []string{".env", ".env.*", ".access_token"},
		BlockedCommands:        []string{"rm -rf /", "git push --force", "git reset --hard origin"},
		CustomRules:            []RuleItem{},
	}
}

// NormalizePolicy enforces hard security invariants and fills missing defaults.
func NormalizePolicy(p PolicyConfig) PolicyConfig {
	// Hard non-negotiable invariant
	p.EnforceSPOC = true

	if p.ResponseLanguage != "en" {
		p.ResponseLanguage = "de"
	}
	if p.CommitStyle != "freeform" {
		p.CommitStyle = "conventional"
	}

	// Ensure .env and .access_token always remain protected
	p.ProtectedPaths = ensureUniqueStrings(p.ProtectedPaths, ".env", ".access_token")
	p.BlockedCommands = cleanStringList(p.BlockedCommands)

	if p.CustomRules == nil {
		p.CustomRules = []RuleItem{}
	}
	for i := range p.CustomRules {
		p.CustomRules[i].ID = strings.TrimSpace(p.CustomRules[i].ID)
		p.CustomRules[i].Title = strings.TrimSpace(p.CustomRules[i].Title)
		p.CustomRules[i].Instruction = strings.TrimSpace(p.CustomRules[i].Instruction)
		if p.CustomRules[i].Category == "" {
			p.CustomRules[i].Category = "custom"
		}
		if p.CustomRules[i].Severity != "should" {
			p.CustomRules[i].Severity = "must"
		}
		if p.CustomRules[i].ID == "" {
			p.CustomRules[i].ID = fmt.Sprintf("rule-%d", i+1)
		}
	}
	return p
}

// BuiltinRulePresets returns curated, ready-to-add rules for common stacks and safety practices.
func BuiltinRulePresets() []RuleItem {
	return []RuleItem{
		{
			ID:          "preset-design-system-tokens",
			Title:       "Design-System (nur CSS-Tokens)",
			Category:    "architecture",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Nutze im Frontend ausschließlich die definierten Design-System-Komponenten und CSS-Tokens (var(--...)) statt fester Hex-Literale oder `!important`.",
		},
		{
			ID:          "preset-go-race",
			Title:       "Go Qualitäts-Gate (go test -race)",
			Category:    "testing",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Führe nach Go-Änderungen immer `go test -race ./...` aus und behebe jede Data Race oder Compiler-Warnung vor dem Abschluss.",
		},
		{
			ID:          "preset-security-secrets",
			Title:       "Security First (keine Secrets / Klartext-Passwörter)",
			Category:    "security",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Speichere niemals Klartext-Passwörter, API-Keys oder Tokens im Code oder in Konfigurationsdateien. Validiere alle externen Eingaben und Pfade gegen Path-Traversal.",
		},
		{
			ID:          "preset-small-diffs",
			Title:       "Minimal-invasive Änderungen & klare Diffs",
			Category:    "code-quality",
			Severity:    "should",
			Enabled:     true,
			Instruction: "Halte Änderungen fokussiert auf das aktuelle Ticket. Keine unaufgeforderten Massen-Formatierungen oder Refaktorierungen außerhalb des Aufgabenbereichs.",
		},
		{
			ID:          "preset-no-main-commit",
			Title:       "Feature-Branch-Pflicht (main schützen)",
			Category:    "git",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Nimm Änderungen bevorzugt auf einem Feature-Branch vor und vermeide direkte destruktive Git-Operationen auf main/master.",
		},
		{
			ID:          "preset-contracts-first",
			Title:       "Contracts-First (API-Änderungen dokumentieren)",
			Category:    "architecture",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Aktualisiere bei jeder API- oder Datenmodell-Änderung zuerst CONTRACTS.md, bevor Folge-Ebenen angepasst werden.",
		},
	}
}

// CheckCommandAllowed validates whether a shell command violates policy.BlockedCommands.
func CheckCommandAllowed(p PolicyConfig, command string) error {
	lowerCmd := strings.ToLower(strings.TrimSpace(command))
	if lowerCmd == "" {
		return nil
	}
	for _, blocked := range p.BlockedCommands {
		b := strings.ToLower(strings.TrimSpace(blocked))
		if b != "" && strings.Contains(lowerCmd, b) {
			return fmt.Errorf("Befehl durch Workspace-Policy blockiert (verbotenes Muster %q)", blocked)
		}
	}
	return nil
}

// RenderPolicyPromptBlock generates a concise, structured rules block injected into every agent session.
func RenderPolicyPromptBlock(p PolicyConfig) string {
	p = NormalizePolicy(p)
	var sb strings.Builder
	sb.WriteString("[Zenit Ops Workspace-Regeln & Policies]\n")
	sb.WriteString("- HARD INVARIANT (Single-Point-of-Contact): Subagents kommunizieren NIEMALS direkt mit dem Nutzer — alle Rückfragen laufen über den Master-Orchestrator.\n")
	sb.WriteString("- HARD INVARIANT (Geheimnis- & Pfad-Schutz): Geschützte Dateien (.env, .access_token, .git/, private Keys sowie konfigurierte ProtectedPaths) dürfen NIEMALS verändert oder im Klartext ausgegeben werden.\n")

	if p.ResponseLanguage == "en" {
		sb.WriteString("- Sprache: Antworte und dokumentiere präzise auf Englisch.\n")
	} else {
		sb.WriteString("- Sprache: Antworte und dokumentiere präzise auf Deutsch.\n")
	}
	if p.CommitStyle == "conventional" {
		sb.WriteString("- Git-Commits: Nutze Conventional Commits (z. B. feat(...):, fix(...):).\n")
	}
	if p.RequireTestsBeforeDone {
		sb.WriteString("- Tests: Führe vor Abschluss relevante Build- & Unit-Tests aus und melde das Ergebnis.\n")
	}
	if p.RequireHandoffUpdate {
		sb.WriteString("- Handoff: Aktualisiere HANDOFF.md am Ende der Arbeitsrunde.\n")
	}
	if !p.AllowDirectPush {
		sb.WriteString("- Git Push: Führe KEIN eigenständiges `git push` aus, sofern nicht explizit angefordert.\n")
	}
	if len(p.ProtectedPaths) > 0 {
		fmt.Fprintf(&sb, "- Geschützte Pfade (read-only): %s\n", strings.Join(p.ProtectedPaths, ", "))
	}
	if len(p.BlockedCommands) > 0 {
		fmt.Fprintf(&sb, "- Verbotene Befehle: %s\n", strings.Join(p.BlockedCommands, ", "))
	}
	for _, r := range p.CustomRules {
		if !r.Enabled || r.Instruction == "" {
			continue
		}
		tag := "MUSS"
		if r.Severity == "should" {
			tag = "SOLL"
		}
		fmt.Fprintf(&sb, "- [%s · %s] %s: %s\n", tag, r.Category, r.Title, r.Instruction)
	}
	return sb.String()
}

// SyncPolicyRuleFile writes the active structured policy into .agent/rules/10-zenit-ops-policies.md
// whenever .agent/rules exists. Automatically migrates legacy .agents/ directories if present.
func SyncPolicyRuleFile(workspacePath string, p PolicyConfig) error {
	if IsProtectedPath(workspacePath) {
		return ErrProtectedPath
	}
	ensureLegacyAgentsDirMigrated(workspacePath)
	rulesDir := filepath.Join(workspacePath, AgentDirName, "rules")
	if _, err := os.Stat(rulesDir); err != nil {
		// Only auto-sync if harness rules directory exists
		return nil
	}
	target := filepath.Join(rulesDir, "10-zenit-ops-policies.md")
	if err := ConfineToWorkspace(workspacePath, target); err != nil {
		return err
	}
	var sb strings.Builder
	sb.WriteString("# Regel 10 — Zenit Ops Konfigurierte Policies\n\n")
	sb.WriteString("_Automatisch verwaltet über Zenit Ops → Regeln & Policies._\n\n")
	sb.WriteString(RenderPolicyPromptBlock(p))
	return WriteFileAtomic(resolveConfinedLink(target), []byte(sb.String()), 0o644)
}

// ListRuleFiles returns all markdown rule files in .agent/rules/.
func ListRuleFiles(workspacePath string) ([]RuleFile, error) {
	if IsProtectedPath(workspacePath) {
		return []RuleFile{}, nil
	}
	ensureLegacyAgentsDirMigrated(workspacePath)
	dir := filepath.Join(workspacePath, AgentDirName, "rules")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []RuleFile{}, nil
		}
		return nil, err
	}
	var out []RuleFile
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			continue
		}
		if IsProtectedPath(e.Name()) || ConfineToWorkspace(workspacePath, filepath.Join(dir, e.Name())) != nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		out = append(out, RuleFile{
			Name:      e.Name(),
			Path:      filepath.ToSlash(filepath.Join(AgentDirName, "rules", e.Name())),
			Content:   string(raw),
			Protected: e.Name() == "00-single-point-of-contact.md",
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if out == nil {
		return []RuleFile{}, nil
	}
	return out, nil
}

// SaveRuleFile creates or updates a markdown rule file inside .agent/rules/.
func SaveRuleFile(workspacePath, fileName, content string) error {
	base := filepath.Base(strings.TrimSpace(fileName))
	if base == "" || base == "." || base == "/" || strings.Contains(base, "..") {
		return errors.New("ungültiger Dateiname für Regel")
	}
	if !strings.HasSuffix(strings.ToLower(base), ".md") {
		base += ".md"
	}
	if IsProtectedPath(workspacePath) || IsProtectedPath(base) {
		return ErrProtectedPath
	}
	ensureLegacyAgentsDirMigrated(workspacePath)
	dir := filepath.Join(workspacePath, AgentDirName, "rules")
	target := filepath.Join(dir, base)
	if err := ConfineToWorkspace(workspacePath, target); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return WriteFileAtomic(resolveConfinedLink(target), []byte(content), 0o644)
}

// resolveConfinedLink returns the symlink target of an already confined path, so an atomic
// rename updates the linked file instead of replacing an in-workspace symlink.
func resolveConfinedLink(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}

// DeleteRuleFile removes a custom rule file from .agent/rules/, protecting core rule 00.
func DeleteRuleFile(workspacePath, fileName string) error {
	base := filepath.Base(strings.TrimSpace(fileName))
	if base == "00-single-point-of-contact.md" || IsProtectedPath(workspacePath) || IsProtectedPath(base) {
		return errors.New("diese Kern-Regeldatei ist geschützt und kann nicht gelöscht werden")
	}
	ensureLegacyAgentsDirMigrated(workspacePath)
	full := filepath.Join(workspacePath, AgentDirName, "rules", base)
	if err := ConfineToWorkspace(workspacePath, filepath.Dir(full)); err != nil {
		return err
	}
	err := os.Remove(full)
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("Regeldatei nicht gefunden")
	}
	return err
}

func cleanStringList(in []string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, len(in))
	for _, s := range in {
		v := strings.TrimSpace(s)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func ensureUniqueStrings(in []string, required ...string) []string {
	merged := append([]string{}, required...)
	merged = append(merged, in...)
	return cleanStringList(merged)
}
