package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseSubagentMarkdown_WithAndWithoutFrontmatter(t *testing.T) {
	rawWithFM := `---
id: code-reviewer
tier: reviewer
access: read-only
provider: claude-code
model: claude-sonnet-4-6
effort: high
rules:
  - go-engineering.md
allowed_mcp_tools:
  - zenit_graph_diff_impact
  - zenit_memory_search
max_tokens: 90000
timeout_sec: 300
escalate_on_retry: true
---
# Staff Reviewer

Prüfe Sicherheit und Verträge.
`
	spec := ParseSubagentMarkdown("code-reviewer.md", ".agent/agents/code-reviewer.md", rawWithFM)
	if !spec.HasFrontmatter {
		t.Fatal("expected HasFrontmatter=true")
	}
	if spec.ID != "code-reviewer" || spec.Tier != TierReviewer || spec.Access != AccessReadOnly {
		t.Fatalf("unexpected spec identity/tier/access: %+v", spec)
	}
	if spec.Provider != "claude-code" || spec.Model != "claude-sonnet-4-6" || spec.Effort != "high" {
		t.Fatalf("unexpected provider/model/effort: %+v", spec)
	}
	if spec.TimeoutSec != 300 || spec.MaxTokens != 90000 || !spec.EscalateOnRetry {
		t.Fatalf("unexpected limits: %+v", spec)
	}
	if len(spec.Rules) != 1 || spec.Rules[0] != "go-engineering.md" {
		t.Fatalf("unexpected rules: %v", spec.Rules)
	}
	if len(spec.AllowedMCPTools) != 2 || spec.AllowedMCPTools[0] != "zenit_graph_diff_impact" {
		t.Fatalf("unexpected allowed_mcp_tools: %v", spec.AllowedMCPTools)
	}
	if strings.Contains(spec.Body, "tier: reviewer") || !strings.Contains(spec.Body, "# Staff Reviewer") {
		t.Fatalf("unexpected body: %q", spec.Body)
	}

	// Plain markdown without frontmatter should infer sensible defaults
	plain := ParseSubagentMarkdown("qa-tester.md", ".agent/agents/qa-tester.md", "# QA Tester\nTest UI flows.\n")
	if plain.HasFrontmatter {
		t.Fatal("expected HasFrontmatter=false")
	}
	if plain.Tier != TierVerifier || plain.Access != AccessReadOnly {
		t.Fatalf("expected inferred verifier/read-only for qa-tester, got tier=%q access=%q", plain.Tier, plain.Access)
	}
	if plain.Title != "QA Tester" {
		t.Fatalf("expected title 'QA Tester', got %q", plain.Title)
	}
}

func TestLoadSubagentAndRenderPromptWithFilteredRules(t *testing.T) {
	wsDir := t.TempDir()
	if _, err := SetupHarness(wsDir); err != nil {
		t.Fatalf("SetupHarness: %v", err)
	}

	rulesDir := filepath.Join(wsDir, ".agent", "rules")
	_ = os.WriteFile(filepath.Join(rulesDir, "go-engineering.md"), []byte("# Go Rule\nUse go test -race.\n"), 0o644)
	_ = os.WriteFile(filepath.Join(rulesDir, "angular-frontend.md"), []byte("# Angular Rule\nUse Signals.\n"), 0o644)
	_ = os.WriteFile(filepath.Join(rulesDir, "10-zenit-ops-policies.md"), []byte("# Auto Policy\nShould not duplicate.\n"), 0o644)

	agentMD := `---
id: backend-engineer
tier: planner
access: worktree-write
rules:
  - go-engineering.md
allowed_mcp_tools:
  - zenit_graph_query
---
# Backend Engineer

Build clean Go APIs.
`
	if err := SaveSubagent(wsDir, "backend-engineer", agentMD); err != nil {
		t.Fatalf("SaveSubagent: %v", err)
	}

	spec, ok := LoadSubagent(wsDir, "backend-engineer")
	if !ok {
		t.Fatal("expected LoadSubagent to find backend-engineer")
	}
	block := RenderSubagentPromptBlock(wsDir, spec, 4000)

	if !strings.Contains(block, "[Subagent-Persona: backend-engineer · Tier: planner · Access: worktree-write]") {
		t.Fatalf("missing persona header in block:\n%s", block)
	}
	if !strings.Contains(block, "Use go test -race.") {
		t.Fatalf("expected go-engineering.md rule to be injected:\n%s", block)
	}
	if !strings.Contains(block, "Single-Point-of-Contact") {
		t.Fatalf("expected 00-single-point-of-contact.md rule to always be included:\n%s", block)
	}
	if strings.Contains(block, "Use Signals.") {
		t.Fatalf("expected angular-frontend.md to be filtered out for backend-engineer:\n%s", block)
	}
	if strings.Contains(block, "Should not duplicate.") {
		t.Fatalf("expected 10-zenit-ops-policies.md to be skipped:\n%s", block)
	}

	resolved, ok := ResolveDefaultSubagentForRole(wsDir, "backend")
	if !ok || resolved.ID != "backend-engineer" {
		t.Fatalf("expected ResolveDefaultSubagentForRole(backend)=backend-engineer, got ok=%v spec=%+v", ok, resolved)
	}
}

func TestReadWriteDocPrefersAgentDirAndSyncsRoot(t *testing.T) {
	wsDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wsDir, ".agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	agentContracts := filepath.Join(wsDir, ".agent", "CONTRACTS.md")
	rootContracts := filepath.Join(wsDir, "CONTRACTS.md")
	if err := os.WriteFile(agentContracts, []byte("# Agent Contracts"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rootContracts, []byte("# Root Contracts"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := ReadDoc(wsDir, "CONTRACTS.md")
	if err != nil {
		t.Fatalf("ReadDoc: %v", err)
	}
	if got != "# Agent Contracts" {
		t.Fatalf("expected ReadDoc to prefer .agent/CONTRACTS.md, got %q", got)
	}

	if err := WriteDoc(wsDir, "CONTRACTS.md", "# Updated Contracts"); err != nil {
		t.Fatalf("WriteDoc: %v", err)
	}
	aRaw, _ := os.ReadFile(agentContracts)
	rRaw, _ := os.ReadFile(rootContracts)
	if string(aRaw) != "# Updated Contracts" || string(rRaw) != "# Updated Contracts" {
		t.Fatalf("expected both .agent and root synced, got agent=%q root=%q", string(aRaw), string(rRaw))
	}
}

func TestSubagentSpecCRUDAndJSONRoundtrip(t *testing.T) {
	wsDir := t.TempDir()

	// Reject invalid/unsafe IDs and protected workspace paths
	if _, err := SaveSubagentSpec(wsDir, SubagentSpec{ID: "../escape"}); !errors.Is(err, ErrInvalidSubagent) {
		t.Fatalf("expected ErrInvalidSubagent for traversal ID, got %v", err)
	}
	if _, err := SaveSubagentSpec(filepath.Join(wsDir, ".git"), SubagentSpec{ID: "valid-agent"}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("expected ErrProtectedPath for .git workspace, got %v", err)
	}
	if _, err := SaveSubagentSpec(wsDir, SubagentSpec{ID: ".env"}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("expected ErrProtectedPath for .env ID, got %v", err)
	}

	input := SubagentSpec{
		ID:              "custom-sec-reviewer",
		Title:           "Custom Security Reviewer",
		Description:     "Prüft Auth-Flows und Secrets.",
		Category:        CategorySecurity,
		Icon:            "shield",
		Tags:            []string{"security", "auth", "security"},
		DefaultPrompt:   "Prüfe alle Auth-Endpoints auf OWASP Top 10.",
		Tier:            TierVerifier,
		Access:          AccessReadOnly,
		Worktree:        false,
		Provider:        "antigravity",
		Model:           "gemini-4-neon",
		Effort:          "high",
		Rules:           []string{"00-single-point-of-contact.md", "security.md"},
		AllowedMCPTools: []string{"zenit_api_routes", "zenit_graph_callchain"},
		MaxTokens:       110000,
		TimeoutSec:      450,
		EscalateOnRetry: true,
		Body:            "# Custom Security Reviewer\n\nPrüfe strikt Read-Only.",
	}

	saved, err := SaveSubagentSpec(wsDir, input)
	if err != nil {
		t.Fatalf("SaveSubagentSpec: %v", err)
	}
	if saved.ID != "custom-sec-reviewer" || saved.Category != CategorySecurity || saved.Icon != "shield" {
		t.Fatalf("unexpected saved identity/category/icon: %+v", saved)
	}
	if saved.DefaultPrompt != input.DefaultPrompt || saved.Worktree || saved.Builtin {
		t.Fatalf("unexpected saved prompt/worktree/builtin: %+v", saved)
	}
	if len(saved.Tags) != 2 || saved.Tags[0] != "security" || saved.Tags[1] != "auth" {
		t.Fatalf("expected deduplicated tags, got %v", saved.Tags)
	}
	if !strings.Contains(saved.Body, "Prüfe strikt Read-Only.") {
		t.Fatalf("unexpected saved body: %q", saved.Body)
	}

	// Verify 0644 permissions and no temp files left behind
	targetPath := filepath.Join(wsDir, ".agent", "agents", "custom-sec-reviewer.md")
	info, err := os.Stat(targetPath)
	if err != nil {
		t.Fatalf("stat saved subagent: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o644 {
		t.Fatalf("expected mode 0644, got %04o", perm)
	}

	// Verify Body and extended fields are exposed in JSON for UI configurator
	rawJSON, err := json.Marshal(saved)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(rawJSON, &decoded); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	for _, key := range []string{"id", "title", "description", "category", "icon", "tags", "defaultPrompt", "body", "tier", "access", "model", "effort", "allowedMcpTools"} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("expected JSON key %q in %s", key, string(rawJSON))
		}
	}

	// Reload from disk via LoadSubagent and verify full round-trip
	loaded, ok := LoadSubagent(wsDir, "custom-sec-reviewer")
	if !ok {
		t.Fatal("expected LoadSubagent to load saved custom-sec-reviewer")
	}
	if loaded.DefaultPrompt != input.DefaultPrompt || loaded.Category != CategorySecurity || loaded.Icon != "shield" || loaded.Body != saved.Body {
		t.Fatalf("roundtrip mismatch: loaded=%+v saved=%+v", loaded, saved)
	}

	// DeleteSubagentSpec rejects traversal and removes valid file cleanly
	if err := DeleteSubagentSpec(wsDir, "../escape"); !errors.Is(err, ErrInvalidSubagent) {
		t.Fatalf("expected ErrInvalidSubagent deleting traversal ref, got %v", err)
	}
	if err := DeleteSubagentSpec(wsDir, "custom-sec-reviewer"); err != nil {
		t.Fatalf("DeleteSubagentSpec: %v", err)
	}
	if _, ok := LoadSubagent(wsDir, "custom-sec-reviewer"); ok {
		t.Fatal("expected deleted subagent to no longer load")
	}
	if err := DeleteSubagentSpec(wsDir, "custom-sec-reviewer"); !errors.Is(err, ErrSubagentNotFound) {
		t.Fatalf("expected ErrSubagentNotFound on second delete, got %v", err)
	}
}

func TestBuiltinSubagentCatalogInstallAndRoleResolution(t *testing.T) {
	catalog := BuiltinSubagentCatalog()
	if len(catalog) != 12 {
		t.Fatalf("expected 12 built-in specialist templates, got %d", len(catalog))
	}

	wantIDs := []string{
		"security-auditor",
		"code-quality",
		"performance-analyst",
		"ui-ux-reviewer",
		"api-architect",
		"test-engineer",
		"devops-sre",
		"refactoring-specialist",
		"backend-engineer",
		"frontend-engineer",
		"qa-browser-tester",
		"architect",
	}
	seen := make(map[string]SubagentTemplate, len(catalog))
	for _, tpl := range catalog {
		if tpl.ID == "" || tpl.Title == "" || tpl.Description == "" || tpl.Category == "" || tpl.Icon == "" {
			t.Fatalf("incomplete catalog template metadata: %+v", tpl)
		}
		if tpl.Spec.ID != tpl.ID || !tpl.Spec.Builtin || tpl.Spec.DefaultPrompt == "" || tpl.Spec.Body == "" {
			t.Fatalf("incomplete catalog template spec for %s: %+v", tpl.ID, tpl.Spec)
		}
		if tpl.Spec.Model == "" || tpl.Spec.Effort != "high" || tpl.Spec.TimeoutSec <= 0 || tpl.Spec.MaxTokens <= 0 {
			t.Fatalf("expected smart model/effort/limits on %s: %+v", tpl.ID, tpl.Spec)
		}
		if len(tpl.Spec.AllowedMCPTools) == 0 {
			t.Fatalf("expected curated AllowedMCPTools on %s", tpl.ID)
		}
		seen[tpl.ID] = tpl
	}
	for _, id := range wantIDs {
		if _, ok := seen[id]; !ok {
			t.Fatalf("missing expected catalog template %q", id)
		}
	}

	wsDir := t.TempDir()

	// Install single template
	secSpec, err := InstallSubagentTemplate(wsDir, "security-auditor", false)
	if err != nil {
		t.Fatalf("InstallSubagentTemplate(security-auditor): %v", err)
	}
	if secSpec.ID != "security-auditor" || secSpec.Access != AccessReadOnly || secSpec.Tier != TierVerifier || secSpec.Model != "gemini-4-neon" || !secSpec.Builtin {
		t.Fatalf("unexpected installed security-auditor spec: %+v", secSpec)
	}

	// Customize installed file, then verify overwrite=false preserves customization
	customSpec := secSpec
	customSpec.Description = "Customized security description"
	if _, err := SaveSubagentSpec(wsDir, customSpec); err != nil {
		t.Fatalf("SaveSubagentSpec customize: %v", err)
	}
	existing, err := InstallSubagentTemplate(wsDir, "security-auditor", false)
	if !errors.Is(err, ErrSubagentExists) {
		t.Fatalf("expected ErrSubagentExists with overwrite=false, got %v", err)
	}
	if existing.Description != "Customized security description" {
		t.Fatalf("expected customization preserved, got %q", existing.Description)
	}

	// Overwrite=true restores catalog defaults
	restored, err := InstallSubagentTemplate(wsDir, "security-auditor", true)
	if err != nil {
		t.Fatalf("InstallSubagentTemplate overwrite=true: %v", err)
	}
	if restored.Description == "Customized security description" {
		t.Fatalf("expected overwrite=true to restore catalog defaults")
	}

	// Unknown template fails cleanly
	if _, err := InstallSubagentTemplate(wsDir, "does-not-exist", false); !errors.Is(err, ErrSubagentTemplateNotFound) {
		t.Fatalf("expected ErrSubagentTemplateNotFound, got %v", err)
	}
	if _, err := InstallSubagentBundle(wsDir, []string{"code-quality", "bogus-id"}, false); !errors.Is(err, ErrSubagentTemplateNotFound) {
		t.Fatalf("expected bundle to fail fast on unknown template, got %v", err)
	}
	if _, ok := LoadSubagent(wsDir, "code-quality"); ok {
		t.Fatal("failed bundle validation must not write partial templates")
	}

	// Install full catalog bundle with overwrite=false (skips already-installed security-auditor, installs remaining 11)
	bundleInstalled, err := InstallSubagentBundle(wsDir, []string{"all"}, false)
	if err != nil {
		t.Fatalf("InstallSubagentBundle(all): %v", err)
	}
	if len(bundleInstalled) != 11 {
		t.Fatalf("expected 11 newly installed templates (1 already existed), got %d", len(bundleInstalled))
	}

	// Verify expanded ResolveDefaultSubagentForRole mappings across all specialist roles
	roleCases := map[string]string{
		"security":    "security-auditor",
		"audit":       "security-auditor",
		"quality":     "code-quality",
		"performance": "performance-analyst",
		"perf":        "performance-analyst",
		"ui":          "ui-ux-reviewer",
		"ux":          "ui-ux-reviewer",
		"a11y":        "ui-ux-reviewer",
		"api":         "api-architect",
		"contracts":   "api-architect",
		"test":        "test-engineer",
		"testing":     "test-engineer",
		"devops":      "devops-sre",
		"sre":         "devops-sre",
		"refactor":    "refactoring-specialist",
		"architect":   "architect",
		"backend":     "backend-engineer",
		"frontend":    "frontend-engineer",
		"qa":          "qa-browser-tester",
	}
	for role, wantID := range roleCases {
		got, ok := ResolveDefaultSubagentForRole(wsDir, role)
		if !ok || got.ID != wantID {
			t.Errorf("ResolveDefaultSubagentForRole(%q) = (%q, %v), want (%q, true)", role, got.ID, ok, wantID)
		}
	}
}
