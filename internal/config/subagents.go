package config

import (
	"errors"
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

var (
	// ErrSubagentNotFound is returned when deleting or locating a missing subagent definition.
	ErrSubagentNotFound = errors.New("subagent not found")
	// ErrSubagentExists is returned when InstallSubagentTemplate is called with overwrite=false on an existing subagent.
	ErrSubagentExists = errors.New("subagent already exists")
	// ErrSubagentTemplateNotFound is returned when a requested built-in specialist template ID does not exist.
	ErrSubagentTemplateNotFound = errors.New("subagent template not found")
	// ErrInvalidSubagent is returned when a SubagentSpec fails validation (e.g. missing/unsafe ID).
	ErrInvalidSubagent = errors.New("invalid subagent specification")
)

// SubagentSpec describes the structured runtime capabilities parsed from YAML frontmatter
// in .agent/agents/*.md alongside the markdown instructions body.
type SubagentSpec struct {
	ID              string   `json:"id" yaml:"id"`
	Name            string   `json:"name,omitempty" yaml:"name,omitempty"`
	Title           string   `json:"title,omitempty" yaml:"title,omitempty"`
	Description     string   `json:"description,omitempty" yaml:"description,omitempty"`
	Category        string   `json:"category,omitempty" yaml:"category,omitempty"`
	Icon            string   `json:"icon,omitempty" yaml:"icon,omitempty"`
	Tags            []string `json:"tags,omitempty" yaml:"tags,omitempty"`
	DefaultPrompt   string   `json:"defaultPrompt,omitempty" yaml:"default_prompt,omitempty"`
	Path            string   `json:"path,omitempty" yaml:"-"`
	Tier            string   `json:"tier,omitempty" yaml:"tier,omitempty"`
	Access          string   `json:"access,omitempty" yaml:"access,omitempty"`
	Worktree        bool     `json:"worktree,omitempty" yaml:"worktree,omitempty"`
	Provider        string   `json:"provider,omitempty" yaml:"provider,omitempty"`
	Model           string   `json:"model,omitempty" yaml:"model,omitempty"`
	Effort          string   `json:"effort,omitempty" yaml:"effort,omitempty"`
	Rules           []string `json:"rules,omitempty" yaml:"rules,omitempty"`
	AllowedMCPTools []string `json:"allowedMcpTools,omitempty" yaml:"allowed_mcp_tools,omitempty"`
	MaxTokens       int64    `json:"maxTokens,omitempty" yaml:"max_tokens,omitempty"`
	TimeoutSec      int      `json:"timeoutSec,omitempty" yaml:"timeout_sec,omitempty"`
	EscalateOnRetry bool     `json:"escalateOnRetry,omitempty" yaml:"escalate_on_retry,omitempty"`
	Builtin         bool     `json:"builtin,omitempty" yaml:"-"`
	HasFrontmatter  bool     `json:"hasFrontmatter,omitempty" yaml:"-"`
	Body            string   `json:"body,omitempty" yaml:"-"`
}

// subagentFrontmatter mirrors YAML frontmatter fields with an optional *bool for Worktree
// so explicit `worktree: false` is distinguished from omitted `worktree:`.
type subagentFrontmatter struct {
	ID              string   `yaml:"id,omitempty"`
	Title           string   `yaml:"title,omitempty"`
	Description     string   `yaml:"description,omitempty"`
	Category        string   `yaml:"category,omitempty"`
	Icon            string   `yaml:"icon,omitempty"`
	Tags            []string `yaml:"tags,omitempty"`
	DefaultPrompt   string   `yaml:"default_prompt,omitempty"`
	Tier            string   `yaml:"tier,omitempty"`
	Access          string   `yaml:"access,omitempty"`
	Worktree        *bool    `yaml:"worktree,omitempty"`
	Provider        string   `yaml:"provider,omitempty"`
	Model           string   `yaml:"model,omitempty"`
	Effort          string   `yaml:"effort,omitempty"`
	Rules           []string `yaml:"rules,omitempty"`
	AllowedMCPTools []string `yaml:"allowed_mcp_tools,omitempty"`
	MaxTokens       int64    `yaml:"max_tokens,omitempty"`
	TimeoutSec      int      `yaml:"timeout_sec,omitempty"`
	EscalateOnRetry bool     `yaml:"escalate_on_retry,omitempty"`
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
		Tags:            []string{},
		Rules:           []string{},
		AllowedMCPTools: []string{},
		Body:            strings.TrimSpace(raw),
	}

	var explicitWorktree *bool
	fmRaw, body, hasFM := splitYAMLFrontmatter(raw)
	if hasFM {
		spec.HasFrontmatter = true
		spec.Body = strings.TrimSpace(body)
		var parsed subagentFrontmatter
		if err := yaml.Unmarshal([]byte(fmRaw), &parsed); err == nil {
			if strings.TrimSpace(parsed.ID) != "" {
				spec.ID = normalizeSubagentID(parsed.ID)
			}
			spec.Title = strings.TrimSpace(parsed.Title)
			spec.Description = strings.TrimSpace(parsed.Description)
			spec.Category = normalizeSubagentCategory(parsed.Category)
			spec.Icon = strings.TrimSpace(parsed.Icon)
			spec.Tags = cleanStringList(parsed.Tags)
			spec.DefaultPrompt = strings.TrimSpace(parsed.DefaultPrompt)
			spec.Tier = normalizeTier(parsed.Tier)
			spec.Access = normalizeAccess(parsed.Access)
			explicitWorktree = parsed.Worktree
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
	if explicitWorktree != nil {
		spec.Worktree = *explicitWorktree
	} else {
		spec.Worktree = spec.Access == AccessWorktreeWrite
	}
	if spec.Category == "" {
		spec.Category = inferSubagentCategory(spec.ID, spec.Tier)
	}
	if spec.Icon == "" {
		spec.Icon = inferSubagentIcon(spec.Category)
	}
	spec.Builtin = IsBuiltinSubagentID(spec.ID)
	if spec.Tags == nil {
		spec.Tags = []string{}
	}
	if spec.Rules == nil {
		spec.Rules = []string{}
	}
	if spec.AllowedMCPTools == nil {
		spec.AllowedMCPTools = []string{}
	}
	return spec
}

// RenderSubagentMarkdown renders a SubagentSpec into a clean .agent/agents/<id>.md file
// with YAML frontmatter and markdown instructions body.
func RenderSubagentMarkdown(spec SubagentSpec) string {
	id := normalizeSubagentID(spec.ID)
	if id == "" {
		base := strings.TrimSuffix(filepath.Base(strings.TrimSpace(spec.Name)), ".md")
		base = strings.TrimSuffix(base, ".MD")
		id = normalizeSubagentID(base)
	}
	tier := normalizeTier(spec.Tier)
	if tier == "" && id != "" {
		tier = inferSubagentTier(id)
	}
	access := normalizeAccess(spec.Access)
	if access == "" && id != "" {
		if spec.Worktree {
			access = AccessWorktreeWrite
		} else {
			access = inferSubagentAccess(id, tier)
		}
	}
	category := normalizeSubagentCategory(spec.Category)
	if category == "" && id != "" {
		category = inferSubagentCategory(id, tier)
	}
	icon := strings.TrimSpace(spec.Icon)
	if icon == "" && category != "" {
		icon = inferSubagentIcon(category)
	}

	worktreeVal := spec.Worktree
	var worktreePtr *bool
	if worktreeVal || access == AccessWorktreeWrite {
		worktreePtr = &worktreeVal
	}

	fm := subagentFrontmatter{
		ID:              id,
		Title:           strings.TrimSpace(spec.Title),
		Description:     strings.TrimSpace(spec.Description),
		Category:        category,
		Icon:            icon,
		Tags:            cleanStringList(spec.Tags),
		DefaultPrompt:   strings.TrimSpace(spec.DefaultPrompt),
		Tier:            tier,
		Access:          access,
		Worktree:        worktreePtr,
		Provider:        strings.ToLower(strings.TrimSpace(spec.Provider)),
		Model:           strings.TrimSpace(spec.Model),
		Effort:          strings.ToLower(strings.TrimSpace(spec.Effort)),
		Rules:           cleanStringList(spec.Rules),
		AllowedMCPTools: cleanStringList(spec.AllowedMCPTools),
		MaxTokens:       spec.MaxTokens,
		TimeoutSec:      spec.TimeoutSec,
		EscalateOnRetry: spec.EscalateOnRetry,
	}
	if len(fm.Tags) == 0 {
		fm.Tags = nil
	}
	if len(fm.Rules) == 0 {
		fm.Rules = nil
	}
	if len(fm.AllowedMCPTools) == 0 {
		fm.AllowedMCPTools = nil
	}

	fmBytes, err := yaml.Marshal(&fm)
	var sb strings.Builder
	sb.WriteString("---\n")
	if err == nil {
		sb.Write(fmBytes)
		if len(fmBytes) > 0 && fmBytes[len(fmBytes)-1] != '\n' {
			sb.WriteByte('\n')
		}
	}
	sb.WriteString("---\n")

	body := strings.TrimSpace(spec.Body)
	if body == "" {
		heading := strings.TrimSpace(spec.Title)
		if heading == "" {
			heading = id
		}
		if heading != "" {
			body = "# " + heading
			if desc := strings.TrimSpace(spec.Description); desc != "" {
				body += "\n\n" + desc
			}
		}
	}
	if body != "" {
		sb.WriteString(body)
		sb.WriteByte('\n')
	}
	return sb.String()
}

// SaveSubagentSpec validates a SubagentSpec, renders its YAML frontmatter + markdown body,
// writes <workspacePath>/.agent/agents/<id>.md atomically (0644), and returns the parsed spec.
func SaveSubagentSpec(workspacePath string, spec SubagentSpec) (SubagentSpec, error) {
	ws := strings.TrimSpace(workspacePath)
	if ws == "" {
		return SubagentSpec{}, fmt.Errorf("%w: workspace path is required", ErrInvalidSubagent)
	}
	if IsProtectedPath(ws) {
		return SubagentSpec{}, ErrProtectedPath
	}

	rawRef := strings.TrimSpace(spec.ID)
	if rawRef == "" {
		rawRef = strings.TrimSpace(spec.Name)
	}
	if rawRef == "" {
		rawRef = strings.TrimSpace(spec.Title)
	}
	if strings.Contains(rawRef, "..") || strings.ContainsAny(rawRef, `/\`) {
		return SubagentSpec{}, fmt.Errorf("%w: unsafe subagent id %q", ErrInvalidSubagent, rawRef)
	}
	if IsProtectedPath(rawRef) {
		return SubagentSpec{}, ErrProtectedPath
	}
	rawRef = strings.TrimSuffix(rawRef, ".md")
	rawRef = strings.TrimSuffix(rawRef, ".MD")
	id := normalizeSubagentID(rawRef)
	if id == "" {
		return SubagentSpec{}, fmt.Errorf("%w: subagent id is required", ErrInvalidSubagent)
	}
	fileName := id + ".md"
	if IsProtectedPath(id) || IsProtectedPath(fileName) {
		return SubagentSpec{}, ErrProtectedPath
	}

	spec.ID = id
	spec.Name = fileName

	ensureLegacyAgentsDirMigrated(ws)
	dir := filepath.Join(ws, AgentDirName, "agents")
	targetPath := filepath.Join(dir, fileName)
	if IsProtectedPath(targetPath) {
		return SubagentSpec{}, ErrProtectedPath
	}

	rendered := RenderSubagentMarkdown(spec)
	if err := writeFileAtomic(targetPath, []byte(rendered), 0o644); err != nil {
		return SubagentSpec{}, fmt.Errorf("write subagent %s: %w", fileName, err)
	}

	rel := filepath.ToSlash(filepath.Join(AgentDirName, "agents", fileName))
	return ParseSubagentMarkdown(fileName, rel, rendered), nil
}

// DeleteSubagentSpec safely deletes a subagent markdown file from <workspacePath>/.agent/agents/.
func DeleteSubagentSpec(workspacePath, ref string) error {
	ws := strings.TrimSpace(workspacePath)
	cleanRef := strings.TrimSpace(ref)
	if ws == "" || cleanRef == "" {
		return fmt.Errorf("%w: workspace path and subagent reference are required", ErrInvalidSubagent)
	}
	if IsProtectedPath(ws) || IsProtectedPath(cleanRef) {
		return ErrProtectedPath
	}
	if strings.Contains(cleanRef, "..") || strings.ContainsAny(cleanRef, `/\`) {
		return fmt.Errorf("%w: unsafe subagent reference %q", ErrInvalidSubagent, cleanRef)
	}

	ensureLegacyAgentsDirMigrated(ws)
	dir := filepath.Join(ws, AgentDirName, "agents")

	// Try direct filename / normalized ID match first, then scan parsed specs by ID.
	base := cleanRef
	if !strings.HasSuffix(strings.ToLower(base), ".md") {
		base += ".md"
	}
	candidates := []string{base}
	if normID := normalizeSubagentID(strings.TrimSuffix(strings.TrimSuffix(cleanRef, ".md"), ".MD")); normID != "" {
		normFile := normID + ".md"
		if !strings.EqualFold(normFile, base) {
			candidates = append(candidates, normFile)
		}
	}

	for _, c := range candidates {
		if IsProtectedPath(c) {
			return ErrProtectedPath
		}
		full := filepath.Join(dir, c)
		if filepath.Dir(full) != dir {
			return ErrProtectedPath
		}
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			if err := os.Remove(full); err != nil {
				return err
			}
			return nil
		}
	}

	// Fallback: match by frontmatter ID if filename differs from ID.
	agents, err := ListSubagents(ws)
	if err == nil {
		wantID := normalizeSubagentID(strings.TrimSuffix(strings.TrimSuffix(cleanRef, ".md"), ".MD"))
		for _, a := range agents {
			if a.Spec != nil && strings.EqualFold(a.Spec.ID, wantID) {
				full := filepath.Join(dir, filepath.Base(a.Name))
				if filepath.Dir(full) != dir || IsProtectedPath(full) {
					return ErrProtectedPath
				}
				return os.Remove(full)
			}
		}
	}

	return fmt.Errorf("%w: %s", ErrSubagentNotFound, cleanRef)
}

// InstallSubagentTemplate installs a specialist persona from the built-in catalog into
// <workspacePath>/.agent/agents/<id>.md. When overwrite is false and the subagent already exists,
// it returns the existing parsed SubagentSpec alongside ErrSubagentExists without overwriting it.
func InstallSubagentTemplate(workspacePath, templateID string, overwrite bool) (SubagentSpec, error) {
	ws := strings.TrimSpace(workspacePath)
	if ws == "" {
		return SubagentSpec{}, fmt.Errorf("%w: workspace path is required", ErrInvalidSubagent)
	}
	if IsProtectedPath(ws) {
		return SubagentSpec{}, ErrProtectedPath
	}

	tpl, ok := LookupBuiltinSubagentTemplate(templateID)
	if !ok {
		return SubagentSpec{}, fmt.Errorf("%w: %s", ErrSubagentTemplateNotFound, templateID)
	}

	ensureLegacyAgentsDirMigrated(ws)
	targetPath := filepath.Join(ws, AgentDirName, "agents", tpl.ID+".md")
	if !overwrite && pathExists(targetPath) {
		if existing, found := LoadSubagent(ws, tpl.ID); found {
			return existing, fmt.Errorf("%w: %s", ErrSubagentExists, tpl.ID)
		}
		return SubagentSpec{}, fmt.Errorf("%w: %s", ErrSubagentExists, tpl.ID)
	}

	return SaveSubagentSpec(ws, tpl.Spec)
}

// InstallSubagentBundle installs multiple selected templates from the built-in catalog at once.
// Special selectors "all"/"*" install the full catalog and "recommended" installs all recommended personas.
// When overwrite is false, already-installed templates are preserved without error and only newly installed
// specs are returned.
func InstallSubagentBundle(workspacePath string, templateIDs []string, overwrite bool) ([]SubagentSpec, error) {
	ws := strings.TrimSpace(workspacePath)
	if ws == "" {
		return nil, fmt.Errorf("%w: workspace path is required", ErrInvalidSubagent)
	}
	if IsProtectedPath(ws) {
		return nil, ErrProtectedPath
	}
	if len(templateIDs) == 0 {
		return []SubagentSpec{}, nil
	}

	// Expand selectors & validate all requested template IDs upfront before writing anything.
	resolvedIDs := make([]string, 0, len(templateIDs))
	seen := make(map[string]bool, len(templateIDs))
	addID := func(id string) {
		if !seen[id] {
			seen[id] = true
			resolvedIDs = append(resolvedIDs, id)
		}
	}

	for _, rawID := range templateIDs {
		sel := strings.ToLower(strings.TrimSpace(rawID))
		if sel == "" {
			continue
		}
		switch sel {
		case "*", "all":
			for _, tpl := range BuiltinSubagentCatalog() {
				addID(tpl.ID)
			}
		case "recommended":
			for _, tpl := range BuiltinSubagentCatalog() {
				if tpl.Recommended {
					addID(tpl.ID)
				}
			}
		default:
			tpl, ok := LookupBuiltinSubagentTemplate(sel)
			if !ok {
				return nil, fmt.Errorf("%w: %s", ErrSubagentTemplateNotFound, rawID)
			}
			addID(tpl.ID)
		}
	}

	installed := make([]SubagentSpec, 0, len(resolvedIDs))
	for _, id := range resolvedIDs {
		spec, err := InstallSubagentTemplate(ws, id, overwrite)
		if err != nil {
			if !overwrite && errors.Is(err, ErrSubagentExists) {
				continue
			}
			return installed, err
		}
		installed = append(installed, spec)
	}
	return installed, nil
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

// ResolveDefaultSubagentForRole maps a layer or task role (e.g. "backend", "frontend", "security",
// "quality", "performance", "ui", "api", "testing", "devops", "refactor", "qa-browser")
// to a matching persona in .agent/agents/ if one exists in the workspace.
func ResolveDefaultSubagentForRole(workspacePath, role string) (SubagentSpec, bool) {
	r := strings.ToLower(strings.TrimSpace(role))
	var candidates []string
	switch r {
	case "master", "orchestrator":
		candidates = []string{"master", "architect"}
	case "architect", "planner", "architecture":
		candidates = []string{"architect", "master"}
	case "security", "audit", "appsec", "sec":
		candidates = []string{"security-auditor", "verifier"}
	case "quality", "code-quality", "lint", "maintainability":
		candidates = []string{"code-quality", "code-reviewer", "verifier"}
	case "performance", "perf", "profiling", "scalability":
		candidates = []string{"performance-analyst", "code-quality", "verifier"}
	case "ui", "ux", "a11y", "accessibility", "design", "design-system":
		candidates = []string{"ui-ux-reviewer", "frontend-engineer", "builder"}
	case "api", "contracts", "contract", "openapi":
		candidates = []string{"api-architect", "backend-engineer", "builder"}
	case "test", "testing", "tests", "unit-test":
		candidates = []string{"test-engineer", "qa-browser-tester", "verifier", "builder"}
	case "devops", "sre", "infra", "k8s", "docker", "ci":
		candidates = []string{"devops-sre", "backend-engineer", "builder"}
	case "refactor", "refactoring", "modularize":
		candidates = []string{"refactoring-specialist", "code-quality", "builder"}
	case "backend", "service", "daemon", "worker":
		candidates = []string{"backend-engineer", "builder"}
	case "frontend", "ui-lib":
		candidates = []string{"angular-engineer", "frontend-engineer", "builder"}
	case "qa-browser", "qa", "e2e":
		candidates = []string{"qa-browser-tester", "verifier"}
	case "reviewer", "code-reviewer":
		candidates = []string{"code-reviewer", "code-quality", "verifier"}
	case "verifier":
		candidates = []string{"verifier", "security-auditor", "code-reviewer"}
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
	} else if spec.Access == AccessWorktreeWrite || spec.Worktree {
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

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".subagent-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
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

func normalizeSubagentCategory(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case CategorySecurity, "sec", "appsec", "audit":
		return CategorySecurity
	case CategoryQuality, "code-quality", "review", "refactor", "refactoring":
		return CategoryQuality
	case CategoryPerformance, "perf", "scalability":
		return CategoryPerformance
	case CategoryUI, "ux", "ui-ux", "a11y", "design":
		return CategoryUI
	case CategoryAPI, "contracts":
		return CategoryAPI
	case CategoryTesting, "test", "qa", "e2e":
		return CategoryTesting
	case CategoryDevOps, "sre", "infra", "k8s", "docker":
		return CategoryDevOps
	case CategoryArchitecture, "arch", "planning":
		return CategoryArchitecture
	case CategoryEngineering, "backend", "frontend", "builder", "dev":
		return CategoryEngineering
	default:
		return ""
	}
}

func inferSubagentCategory(id, tier string) string {
	lower := strings.ToLower(id)
	switch {
	case strings.Contains(lower, "sec") || strings.Contains(lower, "audit"):
		return CategorySecurity
	case strings.Contains(lower, "perf"):
		return CategoryPerformance
	case strings.Contains(lower, "ui") || strings.Contains(lower, "ux") || strings.Contains(lower, "a11y"):
		return CategoryUI
	case strings.Contains(lower, "api") || strings.Contains(lower, "contract"):
		return CategoryAPI
	case strings.Contains(lower, "test") || strings.Contains(lower, "qa") || strings.Contains(lower, "verif"):
		return CategoryTesting
	case strings.Contains(lower, "devops") || strings.Contains(lower, "sre") || strings.Contains(lower, "infra") || strings.Contains(lower, "k8s"):
		return CategoryDevOps
	case strings.Contains(lower, "quality") || strings.Contains(lower, "review") || strings.Contains(lower, "refactor"):
		return CategoryQuality
	case strings.Contains(lower, "arch") || strings.Contains(lower, "master") || strings.Contains(lower, "planner") || tier == TierOrchestrator || tier == TierPlanner:
		return CategoryArchitecture
	default:
		return CategoryEngineering
	}
}

func inferSubagentIcon(category string) string {
	switch category {
	case CategorySecurity:
		return "shield"
	case CategoryQuality:
		return "verified"
	case CategoryPerformance:
		return "speed"
	case CategoryUI:
		return "palette"
	case CategoryAPI:
		return "api"
	case CategoryTesting:
		return "bug_report"
	case CategoryDevOps:
		return "cloud_done"
	case CategoryArchitecture:
		return "architecture"
	default:
		return "code"
	}
}

func inferSubagentTier(id string) string {
	lower := strings.ToLower(id)
	switch {
	case strings.Contains(lower, "master") || strings.Contains(lower, "orchestrator"):
		return TierOrchestrator
	case strings.Contains(lower, "architect") || strings.Contains(lower, "planner") || strings.Contains(lower, "backend"):
		return TierPlanner
	case strings.Contains(lower, "review") || strings.Contains(lower, "quality") || strings.Contains(lower, "perf") || strings.Contains(lower, "ux"):
		return TierReviewer
	case strings.Contains(lower, "verif") || strings.Contains(lower, "qa") || strings.Contains(lower, "security") || strings.Contains(lower, "audit"):
		return TierVerifier
	default:
		return TierBuilder
	}
}

func inferSubagentAccess(id, tier string) string {
	lower := strings.ToLower(id)
	if tier == TierReviewer || tier == TierVerifier ||
		strings.Contains(lower, "review") || strings.Contains(lower, "verif") || strings.Contains(lower, "qa") ||
		strings.Contains(lower, "security") || strings.Contains(lower, "audit") || strings.Contains(lower, "perf") {
		return AccessReadOnly
	}
	return AccessWorktreeWrite
}
