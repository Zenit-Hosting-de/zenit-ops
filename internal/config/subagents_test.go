package config

import (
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
