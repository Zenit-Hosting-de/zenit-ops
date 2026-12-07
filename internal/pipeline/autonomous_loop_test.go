package pipeline

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

func TestAutonomousVerifierFixLoop_FixesAndPasses(t *testing.T) {
	repoDir := t.TempDir()
	initPipelineGitRepo(t, repoDir)

	var mu sync.Mutex
	var builderPrompts []string
	verifierCalls := 0

	up := &usageProvider{
		handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			if req.Mode == "verifier" {
				mu.Lock()
				verifierCalls++
				vc := verifierCalls
				mu.Unlock()
				if vc == 1 {
					onLine(providers.ParsedLine{
						EventType: bus.EventChat,
						Message:   "VERDICT: CHANGES_REQUESTED\nMissing nil-check in handler.go",
					})
				} else {
					onLine(providers.ParsedLine{
						EventType: bus.EventChat,
						Message:   "VERDICT: PASS\nNil-check verified and tests green.",
					})
				}
				return nil
			}
			mu.Lock()
			builderPrompts = append(builderPrompts, req.Prompt)
			mu.Unlock()
			// Each builder pass changes the diff, so the verifier re-checks it.
			_ = os.WriteFile(filepath.Join(req.WorkspacePath, "fix.go"), []byte(fmt.Sprintf("package app\n// pass %d\n", callNum)), 0o644)
			onLine(providers.ParsedLine{
				EventType: bus.EventChat,
				Message:   "STATUS: DONE\nSUMMARY: Implemented fix",
			})
			return nil
		},
	}

	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: repoDir, Provider: "scripted"},
	}, &scriptedProvider{})
	eng.registry.Register(up)
	ws.Path = repoDir

	ch, unsub := eng.bus.Subscribe(ws.ID)
	defer unsub()

	run, err := eng.StartRun(ws, StartRequest{
		StartLayer:          "backend",
		Ticket:              "Add handler with nil check",
		AutoRetry:           true,
		EnableVerifier:      true,
		MaxVerifierFixLoops: 2,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	final := waitForStatus(t, eng, run.ID, RunDone)
	if final.VerifierFixCount != 1 {
		t.Fatalf("expected VerifierFixCount=1, got %d", final.VerifierFixCount)
	}
	if final.Synthesis == nil || final.Synthesis.VerifierVerdict != "PASS" {
		t.Fatalf("expected final verifier PASS, got %+v", final.Synthesis)
	}

	mu.Lock()
	bCount := len(builderPrompts)
	secondPrompt := ""
	if bCount >= 2 {
		secondPrompt = builderPrompts[1]
	}
	vCount := verifierCalls
	mu.Unlock()

	if bCount != 2 || vCount != 2 {
		t.Fatalf("expected 2 builder runs and 2 verifier runs, got builder=%d verifier=%d", bCount, vCount)
	}
	if !strings.Contains(secondPrompt, "Missing nil-check in handler.go") {
		t.Fatalf("expected second builder prompt to contain verifier findings, got:\n%s", secondPrompt)
	}
	if !strings.Contains(secondPrompt, "[Verifier-Fix-Loop 1/2") {
		t.Fatalf("expected second builder prompt to contain fix-loop header, got:\n%s", secondPrompt)
	}

	sawFixEvent := false
	drainDeadline := time.After(200 * time.Millisecond)
	for {
		select {
		case ev := <-ch:
			if ev.Type == bus.EventHandoff && strings.Contains(ev.Message, "Verifier→Builder Fix-Loop (1/2)") {
				sawFixEvent = true
			}
		case <-drainDeadline:
			goto doneDrain
		}
	}
doneDrain:
	if !sawFixEvent {
		t.Fatalf("expected bus.EventHandoff for autonomous Verifier→Builder fix loop")
	}
}

func TestAutonomousVerifierFixLoop_StopsAtMaxLoops(t *testing.T) {
	repoDir := t.TempDir()
	initPipelineGitRepo(t, repoDir)

	var mu sync.Mutex
	verifierCalls := 0
	builderCalls := 0

	up := &usageProvider{
		handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			if req.Mode == "verifier" {
				mu.Lock()
				verifierCalls++
				mu.Unlock()
				onLine(providers.ParsedLine{
					EventType: bus.EventChat,
					Message:   "VERDICT: CHANGES_REQUESTED\nStill failing security check",
				})
				return nil
			}
			mu.Lock()
			builderCalls++
			mu.Unlock()
			_ = os.WriteFile(filepath.Join(req.WorkspacePath, "fix.go"), []byte(fmt.Sprintf("package app\n// pass %d\n", callNum)), 0o644)
			onLine(providers.ParsedLine{
				EventType: bus.EventChat,
				Message:   "STATUS: DONE\nSUMMARY: Attempted fix",
			})
			return nil
		},
	}

	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: repoDir, Provider: "scripted"},
	}, &scriptedProvider{})
	eng.registry.Register(up)
	ws.Path = repoDir

	run, err := eng.StartRun(ws, StartRequest{
		StartLayer:          "backend",
		Ticket:              "Fix persistent security issue",
		AutoRetry:           true,
		EnableVerifier:      true,
		MaxVerifierFixLoops: 2,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	blocked := waitForStatus(t, eng, run.ID, RunBlocked)
	if blocked.VerifierFixCount != 2 {
		t.Fatalf("expected VerifierFixCount=2, got %d", blocked.VerifierFixCount)
	}
	if blocked.Layers["backend"].Status != StateNeedsReview {
		t.Fatalf("expected backend StateNeedsReview, got %s", blocked.Layers["backend"].Status)
	}
	mu.Lock()
	defer mu.Unlock()
	if builderCalls != 3 || verifierCalls != 3 {
		t.Fatalf("expected 3 builder and 3 verifier runs (initial + 2 fix loops), got builder=%d verifier=%d", builderCalls, verifierCalls)
	}
}

func TestAutoCreatePRsOnRunDone(t *testing.T) {
	repoDir := t.TempDir()
	initPipelineGitRepo(t, repoDir)

	up := &usageProvider{
		handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			if err := os.WriteFile(filepath.Join(req.WorkspacePath, "feature.go"), []byte("package app\nfunc Feature() {}\n"), 0o644); err != nil {
				return err
			}
			onLine(providers.ParsedLine{
				EventType: bus.EventChat,
				Message:   "STATUS: DONE\nSUMMARY: Added feature.go",
			})
			return nil
		},
	}

	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: repoDir, Provider: "scripted"},
	}, &scriptedProvider{})
	eng.registry.Register(up)
	ws.Path = repoDir

	var prMu sync.Mutex
	var prCalled bool
	var gotDraft bool
	eng.SetPRCreator(func(ctx context.Context, workDir, branch, title, body, commitMsg string, draft bool) (gitops.PRResult, error) {
		prMu.Lock()
		prCalled = true
		gotDraft = draft
		prMu.Unlock()
		return gitops.PRResult{
			RepoPath: workDir,
			Branch:   branch,
			Title:    title,
			URL:      "https://github.com/acme/backend/pull/42",
			Created:  true,
			Message:  "PR erstellt",
		}, nil
	})

	run, err := eng.StartRun(ws, StartRequest{
		StartLayer:    "backend",
		Ticket:        "Auto PR feature",
		AutoCreatePRs: true,
		AutoPRDraft:   true,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	waitForStatus(t, eng, run.ID, RunDone)

	deadline := time.Now().Add(4 * time.Second)
	var updated *PipelineRun
	for time.Now().Before(deadline) {
		if snap, ok := eng.GetRun(run.ID); ok && snap.Layers["backend"].PRURL != "" {
			updated = snap
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if updated == nil {
		t.Fatalf("expected backend PRURL to be populated automatically after RunDone")
	}
	if updated.Layers["backend"].PRURL != "https://github.com/acme/backend/pull/42" {
		t.Fatalf("unexpected PRURL: %q", updated.Layers["backend"].PRURL)
	}
	prMu.Lock()
	defer prMu.Unlock()
	if !prCalled || !gotDraft {
		t.Fatalf("expected PR creator called with draft=true, got called=%v draft=%v", prCalled, gotDraft)
	}
}

func TestLayerMaxTokensPromptAndWarning(t *testing.T) {
	repoDir := t.TempDir()
	initPipelineGitRepo(t, repoDir)

	var mu sync.Mutex
	var capturedPrompt string

	up := &usageProvider{
		handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			mu.Lock()
			capturedPrompt = req.Prompt
			mu.Unlock()
			onLine(providers.ParsedLine{
				EventType: bus.EventChat,
				Message:   "STATUS: DONE\nSUMMARY: Done within test",
				Usage: &providers.UsageHint{
					Model:        "claude-sonnet-4-6",
					InputTokens:  600,
					OutputTokens: 250,
					CostUSD:      0.01,
				},
			})
			return nil
		},
	}

	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: repoDir, Provider: "scripted", MaxTokens: 500},
	}, &scriptedProvider{})
	eng.registry.Register(up)
	ws.Path = repoDir

	ch, unsub := eng.bus.Subscribe(ws.ID)
	defer unsub()

	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "backend",
		Ticket:     "Respect token budget",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	final := waitForStatus(t, eng, run.ID, RunDone)

	mu.Lock()
	prompt := capturedPrompt
	mu.Unlock()
	if !strings.Contains(prompt, "maximal 500 Tokens") {
		t.Fatalf("expected prompt to include explicit token-budget instruction, got:\n%s", prompt)
	}

	sawWarnHistory := false
	for _, h := range final.History {
		if strings.Contains(h.Message, "Token-Budget überschritten") {
			sawWarnHistory = true
			break
		}
	}
	if !sawWarnHistory {
		t.Fatalf("expected token budget warning in run history, got %+v", final.History)
	}

	sawWarnEvent := false
	drainDeadline := time.After(200 * time.Millisecond)
	for {
		select {
		case ev := <-ch:
			if ev.Type == bus.EventError && strings.Contains(ev.Message, "Token-Budget-Warnung") {
				sawWarnEvent = true
			}
		case <-drainDeadline:
			goto doneDrain
		}
	}
doneDrain:
	if !sawWarnEvent {
		t.Fatalf("expected bus.EventError for token budget exceeded")
	}
}

func TestReviewRunSkipsUntouchedIdleAndSkippedLayers(t *testing.T) {
	backendRepo := t.TempDir()
	initPipelineGitRepo(t, backendRepo)
	frontendRepo := t.TempDir()
	initPipelineGitRepo(t, frontendRepo)

	// Create an unrelated dirty file in frontendRepo that should NOT appear in ReviewRun
	if err := os.WriteFile(filepath.Join(frontendRepo, "unrelated.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatalf("write unrelated file: %v", err)
	}

	up := &usageProvider{
		handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			if err := os.WriteFile(filepath.Join(req.WorkspacePath, "api.go"), []byte("package app\nfunc API() {}\n"), 0o644); err != nil {
				return err
			}
			onLine(providers.ParsedLine{
				EventType: bus.EventChat,
				Message:   "STATUS: DONE\nSUMMARY: Updated backend only",
			})
			return nil
		},
	}

	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: backendRepo, Provider: "scripted"},
		{ID: "frontend", Name: "Frontend", Role: "frontend", Path: frontendRepo, Provider: "scripted"},
	}, &scriptedProvider{})
	eng.registry.Register(up)
	ws.Path = backendRepo

	useWT := false
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer:   "backend",
		Ticket:       "Touch backend only",
		UseWorktrees: &useWT,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	waitForStatus(t, eng, run.ID, RunDone)

	review, err := eng.ReviewRun(context.Background(), ws.ID, run.ID)
	if err != nil {
		t.Fatalf("ReviewRun: %v", err)
	}
	if len(review.Layers) != 1 || review.Layers[0].LayerID != "backend" {
		t.Fatalf("expected only backend in review layers (idle frontend skipped), got %+v", review.Layers)
	}
	if review.ChangedRepos != 1 {
		t.Fatalf("expected ChangedRepos=1, got %d", review.ChangedRepos)
	}
}
