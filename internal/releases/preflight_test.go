package releases

import (
	"strings"
	"testing"
)

func TestEvaluatePreflightAllPass(t *testing.T) {
	rep := ReleasePreflightReport{
		WorkspaceID:   "ws-1",
		WorkspaceName: "Zenit Ops",
		LayerID:       "root",
		Checks: []PreflightCheck{
			{ID: "working_tree", Label: "Working Tree", Status: "pass", Message: "clean"},
			{ID: "checklist", Label: "Checklist", Status: "pass", Message: "all done"},
			{ID: "security_scan", Label: "Security Scan", Status: "pass", Message: "no findings"},
			{ID: "ci_status", Label: "CI Status", Status: "pass", Message: "success"},
			{ID: "changelog_commits", Label: "Commits", Status: "pass", Message: "3 commits"},
		},
	}

	EvaluatePreflight(&rep)

	if !rep.Ready {
		t.Fatalf("expected Ready=true, got false (blockers=%v)", rep.Blockers)
	}
	if rep.Score != 100 {
		t.Fatalf("expected Score=100, got %d", rep.Score)
	}
	if len(rep.Blockers) != 0 {
		t.Fatalf("expected 0 blockers, got %v", rep.Blockers)
	}
	if len(rep.Warnings) != 0 {
		t.Fatalf("expected 0 warnings, got %v", rep.Warnings)
	}
	if rep.EvaluatedAt.IsZero() {
		t.Fatalf("expected EvaluatedAt to be populated")
	}
}

func TestEvaluatePreflightWarningsOnly(t *testing.T) {
	rep := ReleasePreflightReport{
		WorkspaceID: "ws-1",
		Checks: []PreflightCheck{
			{ID: "working_tree", Label: "Working Tree", Status: "pass", Message: "clean"},
			{ID: "checklist", Label: "Checklist", Status: "warn", Message: "2 items open"},
			{ID: "security_scan", Label: "Security Scan", Status: "pass", Message: "clean"},
			{ID: "ci_status", Label: "CI Status", Status: "warn", Message: "running"},
		},
	}

	EvaluatePreflight(&rep)

	if !rep.Ready {
		t.Fatalf("expected Ready=true when only warnings are present")
	}
	if rep.Score != 75 {
		t.Fatalf("expected Score=75 (3.0/4.0), got %d", rep.Score)
	}
	if len(rep.Blockers) != 0 {
		t.Fatalf("expected 0 blockers, got %v", rep.Blockers)
	}
	if len(rep.Warnings) != 2 {
		t.Fatalf("expected 2 warnings, got %v", rep.Warnings)
	}
}

func TestEvaluatePreflightWithBlocker(t *testing.T) {
	rep := ReleasePreflightReport{
		WorkspaceID: "ws-1",
		Checks: []PreflightCheck{
			{ID: "working_tree", Label: "Working Tree", Status: "pass", Message: "clean"},
			{ID: "checklist", Label: "Checklist", Status: "warn", Message: "1 item open"},
			{ID: "security_scan", Label: "Security Scan", Status: "fail", Message: "1 critical secret leak"},
			{ID: "ci_status", Label: "CI Status", Status: "fail", Message: "pipeline failed"},
			{ID: "changelog_commits", Label: "Commits", Status: "pass", Message: "4 commits"},
		},
	}

	EvaluatePreflight(&rep)

	if rep.Ready {
		t.Fatalf("expected Ready=false when fail checks exist")
	}
	// (1 + 0.5 + 0 + 0 + 1) / 5 = 2.5 / 5 = 50%
	if rep.Score != 50 {
		t.Fatalf("expected Score=50, got %d", rep.Score)
	}
	if len(rep.Blockers) != 2 {
		t.Fatalf("expected 2 blockers, got %v", rep.Blockers)
	}
	if len(rep.Warnings) != 1 {
		t.Fatalf("expected 1 warning, got %v", rep.Warnings)
	}
}

func TestEvaluatePreflightEmptyChecks(t *testing.T) {
	rep := ReleasePreflightReport{WorkspaceID: "ws-empty"}
	EvaluatePreflight(&rep)

	if !rep.Ready || rep.Score != 100 {
		t.Fatalf("expected Ready=true, Score=100 for empty checks, got ready=%v score=%d", rep.Ready, rep.Score)
	}
	if rep.Checks == nil || rep.Blockers == nil || rep.Warnings == nil || rep.IncludedPRs == nil || rep.IncludedTasks == nil {
		t.Fatalf("expected all slices to be non-nil after EvaluatePreflight")
	}
}

func TestBuildAIReleasePlanPrompt(t *testing.T) {
	rep := ReleasePreflightReport{
		WorkspaceID:   "ws-1",
		WorkspaceName: "Zenit Platform",
		LayerID:       "backend",
		TargetRef:     "main",
		Checks: []PreflightCheck{
			{ID: "working_tree", Label: "Working Tree", Status: "pass", Message: "clean"},
			{ID: "ci_status", Label: "CI Status", Status: "fail", Message: "build failed", Details: "https://ci.example/1"},
		},
		IncludedPRs: []IncludedPR{
			{Number: 101, Title: "feat: add preflight gate", Author: "alice", State: "merged"},
		},
		IncludedTasks: []IncludedTask{
			{ID: "t-1", Title: "Ship v1.2.0", Status: "done", Priority: "high"},
		},
	}
	EvaluatePreflight(&rep)

	prompt := BuildAIReleasePlanPrompt(rep, "v1.1.0", "v1.2.0", "## v1.2.0\n- feat: preflight", "Highlight migration notes")

	expectedParts := []string{
		"Zenit Platform (Layer: backend)",
		"v1.1.0",
		"v1.2.0",
		"NICHT BEREIT (BLOCKED)",
		"[FAIL] **CI Status**",
		"#101 feat: add preflight gate",
		"[done] Ship v1.2.0",
		"feat: preflight",
		"Highlight migration notes",
	}
	for _, part := range expectedParts {
		if !strings.Contains(prompt, part) {
			t.Errorf("expected prompt to contain %q, got:\n%s", part, prompt)
		}
	}
}
