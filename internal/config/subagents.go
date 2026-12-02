package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	AccessReadOnly       = "read-only"
	AccessWorkspaceWrite = "workspace-write"
	AccessWorktreeWrite  = "worktree-write"

	TierOrchestrator = "orchestrator"
	TierPlanner      = "planner"
	TierBuilder      = "builder"
	TierFast         = "fast"
	TierReviewer     = "reviewer"
	TierVerifier     = "verifier"
)

// SubagentSpec describes the structured runtime capabilities parsed from YAML frontmatter
// in .agent/agents/*.md alongside the markdown instructions body.
type SubagentSpec struct {
	ID              string   `json:"id" yaml:"id"`
	Name            string   `json:"name,omitempty" yaml:"name"`
	Title           string   `json:"title,omitempty" yaml:"title"`
	Description     string   `json:"description,omitempty" yaml:"description"`
	Path            string   `json:"path,omitempty" yaml:"-"`
	Tier            string   `json:"tier,omitempty" yaml:"tier"`
	Access          string   `json:"access,omitempty" yaml:"access"`
	Provider        string   `json:"provider,omitempty" yaml:"provider"`
	Model           string   `json:"model,omitempty" yaml:"model"`
	Effort          string   `json:"effort,omitempty" yaml:"effort"`
	Rules           []string `json:"rules,omitempty" yaml:"rules"`
	AllowedMCPTools []string `json:"allowedMcpTools,omitempty" yaml:"allowed_mcp_tools"`
	MaxTokens       int64    `json:"maxTokens,omitempty" yaml:"max_tokens"`
	TimeoutSec      int      `json:"timeoutSec,omitempty" yaml:"timeout_sec"`
	EscalateOnRetry bool     `json:"escalateOnRetry,omitempty" yaml:"escalate_on_retry"`
	HasFrontmatter  bool     `json:"hasFrontmatter,omitempty" yaml:"-"`
	Body            string   `json:"-" yaml:"-"`
}

// ParseSubagentMarkdown extracts optional YAML frontmatter and normalized defaults
// from a .agent/agents/*.md persona file. Files without frontmatter remain 100% compatible.
func ParseSubagentMarkdown(fileName, relPath, raw string) SubagentSpec {
	base := strings.TrimSuffix(filepath.Base(strings.TrimSpace(fileName)), ".md")
	base = strings.TrimSuffix(base, ".MD")
	id := normalizeSubagentID(base)

	spec := SubagentSpec{
		ID:              id,
		Name:            filepath.Base(strings.TrimSpace(fileName)),
		Path:            relPath,
		Rules:           []string{},
		AllowedMCPTools: []string{},
		Body:            strings.TrimSpace(raw),
	}

	fmRaw, body, hasFM := splitYAMLFrontmatter(raw)
	if hasFM {
		spec.HasFrontmatter = true
		spec.Body = strings.TrimSpace(body)
		var parsed SubagentSpec
		if err := yaml.Unmarshal([]byte(fmRaw), &parsed); err == nil {
			if strings.TrimSpace(parsed.ID) != "" {
				spec.ID = normalizeSubagentID(parsed.ID)
			}
			spec.Title = strings.TrimSpace(parsed.Title)
			spec.Description = strings.TrimSpace(parsed.Description)
			spec.Tier = normalizeTier(parsed.Tier)
			spec.Access = normalizeAccess(parsed.Access)
			spec.Provider = strings.ToLower(strings.TrimSpace(parsed.Provider))
			spec.Model = strings.TrimSpace(parsed.Model)
			spec.Effort = strings.ToLower(strings.TrimSpace(parsed.Effort))
			spec.Rules = cleanStringList(parsed.Rules)
			spec.AllowedMCPTools = cleanStringList(parsed.AllowedMCPTools)
			if parsed.MaxTokens > 0 {
				spec.MaxTokens = parsed.MaxTokens
			}
			if parsed.TimeoutSec > 0 {
				spec.TimeoutSec = parsed.TimeoutSec
			}
			spec.EscalateOnRetry = parsed.EscalateOnRetry
		}
	}

	if spec.Title == "" {
		spec.Title = extractMarkdownHeading(spec.Body, spec.ID)
	}
	if spec.Tier == "" {
		spec.Tier = inferSubagentTier(spec.ID)
	}
	if spec.Access == "" {
		spec.Access = inferSubagentAccess(spec.ID, spec.Tier)
	}
	if spec.Rules == nil {
		spec.Rules = []string{}
	}
	if spec.AllowedMCPTools == nil {
		spec.AllowedMCPTools = []string{}
	}
	return spec
}

// LoadSubagent locates and parses a subagent definition from <workspacePath>/.agent/agents/
// by ID, filename (with or without .md), or relative path.
func LoadSubagent(workspacePath, ref string) (SubagentSpec, bool) {
	ref = strings.TrimSpace(ref)
	if workspacePath == "" || ref == "" || IsProtectedPath(workspacePath) || IsProtectedPath(ref) {
		return SubagentSpec{}, false
	}

	agents, err := ListSubagents(workspacePath)
	if err != nil || len(agents) == 0 {
		return SubagentSpec{}, false
	}

	wantID := normalizeSubagentID(strings.TrimSuffix(filepath.Base(ref), ".md"))
	wantName := strings.ToLower(filepath.Base(ref))
	if !strings.HasSuffix(wantName, ".md") {
		wantName += ".md"
	}

	for _, a := range agents {
		if a.Spec != nil && strings.EqualFold(a.Spec.ID, wantID) {
			return *a.Spec, true
		}
		if strings.EqualFold(a.Name, wantName) {
			if a.Spec != nil {
				return *a.Spec, true
			}
			return ParseSubagentMarkdown(a.Name, a.Path, a.Content), true
		}
	}
	return SubagentSpec{}, false
}

// ResolveDefaultSubagentForRole maps a layer role (e.g. "backend", "frontend", "qa-browser")
// to a matching persona in .agent/agents/ if one exists in the workspace.
func ResolveDefaultSubagentForRole(workspacePath, role string) (SubagentSpec, bool) {
	r := strings.ToLower(strings.TrimSpace(role))
	var candidates []string
	switch r {
	case "master", "orchestrator", "architect", "planner":
		candidates = []string{"master", "architect"}
	case "backend", "api", "service", "daemon", "worker", "infra":
		candidates = []string{"backend-engineer", "builder"}
	case "frontend", "ui-lib":
		candidates = []string{"angular-engineer", "frontend-engineer", "builder"}
	case "qa-browser", "qa", "e2e":
		candidates = []string{"qa-browser-tester", "verifier"}
	case "reviewer", "code-reviewer":
		candidates = []string{"code-reviewer", "verifier"}
	case "verifier":
		candidates = []string{"verifier", "code-reviewer"}
	default:
		if r != "" {
			candidates = []string{r, "builder"}
		}
	}
	for _, c := range candidates {
		if spec, ok := LoadSubagent(workspacePath, c); ok {
			return spec, true
		}
	}
	return SubagentSpec{}, false
}

// RenderSubagentPromptBlock renders the active subagent persona, access constraints,
// allowed MCP tool hints, and filtered .agent/rules/*.md files into a bounded prompt block.
func RenderSubagentPromptBlock(workspacePath string, spec SubagentSpec, maxRuleChars int) string {
	if maxRuleChars <= 0 {
		maxRuleChars = 4000
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "[Subagent-Persona: %s", spec.ID)
	if spec.Tier != "" {
		fmt.Fprintf(&sb, " · Tier: %s", spec.Tier)
	}
	if spec.Access != "" {
		fmt.Fprintf(&sb, " · Access: %s", spec.Access)
	}
	sb.WriteString("]\n")

	if spec.Access == AccessReadOnly {
		sb.WriteString("STRICT READ-ONLY MODE: Verändere, erstelle oder lösche KEINE Dateien im Repository. Liefere ausschließlich strukturierte Analyse-, Test- oder Review-Ergebnisse an den Organisator.\n")
	} else if spec.Access == AccessWorktreeWrite {
		sb.WriteString("ISOLATED WORKTREE MODE: Arbeite ausschließlich im zugewiesenen isolierten Arbeitsverzeichnis und committe/pushe nicht direkt auf main/master.\n")
	}
	if len(spec.AllowedMCPTools) > 0 {
		fmt.Fprintf(&sb, "Empfohlene/erlaubte MCP-Tools: %s\n", strings.Join(spec.AllowedMCPTools, ", "))
	}
	if strings.TrimSpace(spec.Body) != "" {
		sb.WriteString("\n")
		sb.WriteString(strings.TrimSpace(spec.Body))
		sb.WriteString("\n")
	}

	// Inject matching .agent/rules/*.md files (either explicitly listed in spec.Rules or always-on 00-* rules).
	if workspacePath != "" && !IsProtectedPath(workspacePath) {
		ruleFiles, err := ListRuleFiles(workspacePath)
		if err == nil && len(ruleFiles) > 0 {
			ruleAllow := make(map[string]bool, len(spec.Rules))
			for _, r := range spec.Rules {
				n := strings.ToLower(strings.TrimSpace(filepath.Base(r)))
				if n == "" {
					continue
				}
				ruleAllow[n] = true
				if !strings.HasSuffix(n, ".md") {
					ruleAllow[n+".md"] = true
				}
			}

			var rulesBuf strings.Builder
			for _, rf := range ruleFiles {
				lowerName := strings.ToLower(rf.Name)
				// Skip auto-synced 10-zenit-ops-policies.md because RenderPolicyPromptBlock is already injected.
				if lowerName == "10-zenit-ops-policies.md" {
					continue
				}
				if len(ruleAllow) > 0 {
					if !ruleAllow[lowerName] && !strings.HasPrefix(lowerName, "00-") {
						continue
					}
				}
				content := strings.TrimSpace(rf.Content)
				if content == "" {
					continue
				}
				entry := fmt.Sprintf("\n### Regel: %s\n%s\n", rf.Name, content)
				if rulesBuf.Len()+len(entry) > maxRuleChars {
					remaining := maxRuleChars - rulesBuf.Len()
					if remaining > 120 {
						rulesBuf.WriteString(entry[:remaining])
						rulesBuf.WriteString("\n... [Regel gekürzt]\n")
					}
					break
				}
				rulesBuf.WriteString(entry)
			}
			if rulesBuf.Len() > 0 {
				sb.WriteString("\n[Aktive Subagent-Regeln (.agent/rules/)]\n")
				sb.WriteString(strings.TrimSpace(rulesBuf.String()))
				sb.WriteString("\n")
			}
		}
	}

	return strings.TrimSpace(sb.String())
}

// ResolveDocPath resolves a harness document (AGENTS.md, CONTRACTS.md, HANDOFF.md)
// preferring .agent/<name> if present and falling back to root <name>.
func ResolveDocPath(workspacePath, name string) string {
	agentCandidate := filepath.Join(workspacePath, AgentDirName, name)
	if _, err := os.Stat(agentCandidate); err == nil {
		return agentCandidate
	}
	return filepath.Join(workspacePath, name)
}

func splitYAMLFrontmatter(raw string) (frontmatter, body string, ok bool) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	trimmed := strings.TrimPrefix(normalized, "\ufeff")
	if !strings.HasPrefix(trimmed, "---\n") {
		return "", raw, false
	}
	rest := trimmed[4:]
	idx := strings.Index(rest, "\n---\n")
	endLen := 5
	if idx < 0 {
		if strings.HasSuffix(rest, "\n---") {
			idx = len(rest) - 4
			endLen = 4
		} else {
			return "", raw, false
		}
	}
	return rest[:idx], rest[idx+endLen:], true
}

func extractMarkdownHeading(body, fallback string) string {
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "#") {
			h := strings.TrimSpace(strings.TrimLeft(t, "#"))
			if h != "" {
				return h
			}
		}
	}
	return fallback
}

func normalizeSubagentID(s string) string {
	lower := strings.ToLower(strings.TrimSpace(s))
	var sb strings.Builder
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		} else if r == ' ' || r == '.' {
			sb.WriteByte('-')
		}
	}
	return strings.Trim(sb.String(), "-_")
}

func normalizeTier(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case TierOrchestrator, TierPlanner, TierBuilder, TierFast, TierReviewer, TierVerifier:
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return ""
	}
}

func normalizeAccess(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case AccessReadOnly, "readonly", "ro":
		return AccessReadOnly
	case AccessWorktreeWrite, "worktree":
		return AccessWorktreeWrite
	case AccessWorkspaceWrite, "write", "rw":
		return AccessWorkspaceWrite
	default:
		return ""
	}
}

func inferSubagentTier(id string) string {
	lower := strings.ToLower(id)
	switch {
	case strings.Contains(lower, "master") || strings.Contains(lower, "orchestrator"):
		return TierOrchestrator
	case strings.Contains(lower, "architect") || strings.Contains(lower, "planner") || strings.Contains(lower, "backend"):
		return TierPlanner
	case strings.Contains(lower, "review"):
		return TierReviewer
	case strings.Contains(lower, "verif") || strings.Contains(lower, "qa"):
		return TierVerifier
	default:
		return TierBuilder
	}
}

func inferSubagentAccess(id, tier string) string {
	lower := strings.ToLower(id)
	if tier == TierReviewer || tier == TierVerifier ||
		strings.Contains(lower, "review") || strings.Contains(lower, "verif") || strings.Contains(lower, "qa") {
		return AccessReadOnly
	}
	return AccessWorktreeWrite
}
