package pipeline

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestResolveExecutionModelWithSpec_AntigravityHonorsTier(t *testing.T) {
	// Without explicit model, Antigravity should honor spec.Tier instead of short-circuiting to role default.
	verifierSpec := &config.SubagentSpec{
		ID:             "code-reviewer",
		Tier:           config.TierVerifier,
		HasFrontmatter: true,
	}
	model, effort, _ := ResolveExecutionModelWithSpec(config.LayerConfig{Role: "backend"}, verifierSpec, "antigravity", 0)
	if model != ModelAntigravityNeon || effort != "medium" {
		t.Fatalf("expected (%q, %q) for Antigravity TierVerifier, got (%q, %q)", ModelAntigravityNeon, "medium", model, effort)
	}

	fastSpec := &config.SubagentSpec{
		ID:             "quick-fixer",
		Tier:           config.TierFast,
		HasFrontmatter: true,
	}
	model, effort, _ = ResolveExecutionModelWithSpec(config.LayerConfig{Role: "backend"}, fastSpec, "antigravity", 0)
	if model != ModelAntigravityHydrogen || effort != "high" {
		t.Fatalf("expected (%q, %q) for Antigravity TierFast, got (%q, %q)", ModelAntigravityHydrogen, "high", model, effort)
	}

	// Explicit layer model must still win over spec.Tier.
	model, _, _ = ResolveExecutionModelWithSpec(config.LayerConfig{Role: "backend", Model: ModelAntigravityNeonXHigh}, fastSpec, "antigravity", 0)
	if model != ModelAntigravityNeonXHigh {
		t.Fatalf("expected explicit layer model %q to override tier, got %q", ModelAntigravityNeonXHigh, model)
	}
}

func TestResolveAutoHealedHookWithBase_IncludesCommittedChanges(t *testing.T) {
	repo := initTestGoGitRepo(t, map[string]string{
		"go.mod":        "module example.com/app\n\ngo 1.22\n",
		"pkg/a/a.go":    "package a\n",
		"pkg/b/b.go":    "package b\n",
		"pkg/c/c.go":    "package c\n",
	})

	runGit(t, repo, "checkout", "-b", "base-branch")
	runGit(t, repo, "checkout", "-b", "feat/worktree")

	// Agent edits pkg/b and commits before postHook runs (leaving working tree clean).
	writeRepoFile(t, repo, "pkg/b/b.go", "package b\n// committed change\n")
	runGit(t, repo, "add", "pkg/b/b.go")
	runGit(t, repo, "commit", "-m", "agent commit")

	// Without baseRef, clean working tree falls back to ./...
	resNoBase := resolveAutoHealedHook(repo, "go test ./...")
	if resNoBase.Command != "go test ./..." {
		t.Fatalf("expected unscoped without baseRef on clean tree, got %q", resNoBase.Command)
	}

	// With baseRef, committed changes since base-branch are scoped!
	resWithBase := resolveAutoHealedHookWithBase(repo, "go test ./...", "base-branch")
	if !resWithBase.Healed || resWithBase.Command != "go test ./pkg/b" {
		t.Fatalf("expected scoped command %q with baseRef, got %+v", "go test ./pkg/b", resWithBase)
	}
}

func TestParseVerifierVerdictAndAffectedLayers(t *testing.T) {
	if got := parseVerifierVerdict("VERDICT: PASS\nNo CHANGES_REQUESTED needed."); got != "PASS" {
		t.Fatalf("expected PASS on negated prose, got %q", got)
	}
	if got := parseVerifierVerdict("VERDICT: CHANGES_REQUESTED\nAFFECTED_LAYERS: frontend, zenit-ui\nDetails..."); got != "CHANGES_REQUESTED" {
		t.Fatalf("expected CHANGES_REQUESTED, got %q", got)
	}

	layers := map[string]*LayerExecution{
		"backend":  {LayerID: "backend", LayerName: "Backend API"},
		"frontend": {LayerID: "frontend", LayerName: "Frontend Web"},
		"zenit-ui": {LayerID: "zenit-ui", LayerName: "Zenit UI"},
	}
	affected := parseVerifierAffectedLayers("VERDICT: CHANGES_REQUESTED\nAFFECTED_LAYERS: `frontend`, Zenit UI\n", layers)
	if len(affected) != 2 || affected[0] != "frontend" || affected[1] != "zenit-ui" {
		t.Fatalf("expected [frontend zenit-ui], got %v", affected)
	}
}

func TestBuildSteuererHubPromptContext_PreservesInstructionsOnLargeWorkspace(t *testing.T) {
	ws := config.Workspace{
		ID:   "ws-multi",
		Name: "Multi-Repo Workspace",
		Path: t.TempDir(),
	}
	hub := config.LayerConfig{ID: "hub", Name: "Steuerer", Role: "orchestrator", Access: "read-only"}
	ws.Layers = append(ws.Layers, hub)
	run := &PipelineRun{
		ID:         "run-1",
		Ticket:     "Großes Multi-Repo-Feature über viele Services",
		LayerOrder: []string{"hub"},
		Layers:     map[string]*LayerExecution{"hub": {LayerID: "hub", LayerName: "Steuerer", Role: "orchestrator", Status: StateRunning}},
	}
	for i := 0; i < 20; i++ {
		id := fmt.Sprintf("service-%02d", i)
		ws.Layers = append(ws.Layers, config.LayerConfig{
			ID:         id,
			Name:       fmt.Sprintf("Service %02d", i),
			Role:       "backend",
			CanRequest: []string{"hub"},
		})
		run.LayerOrder = append(run.LayerOrder, id)
		run.Layers[id] = &LayerExecution{
			LayerID:         id,
			LayerName:       fmt.Sprintf("Service %02d", i),
			Role:            "backend",
			Status:          StateDone,
			Summary:         strings.Repeat("Detaillierte Zusammenfassung ", 12),
			ContractSnippet: strings.Repeat("export interface Payload { id: string; }\n", 20),
		}
	}

	out := buildSteuererHubPromptContext(ws, hub, run, false)
	if !strings.Contains(out, "## Steuerer-Handlungsanweisung") {
		t.Fatalf("expected mandatory Steuerer-Handlungsanweisung to be preserved, got tail: %q", out[max(0, len(out)-200):])
	}
	if !strings.Contains(out, "STATUS: DONE") {
		t.Fatalf("expected STATUS: DONE instruction to be preserved")
	}
}
