package pipeline

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

func TestIsAllowedAutoMergeTarget(t *testing.T) {
	cases := []struct {
		name      string
		branch    string
		protected []string
		want      bool
	}{
		{"default develop", "develop", nil, true},
		{"default staging", "staging", nil, true},
		{"default integration", "integration", nil, true},
		{"default dev", "dev", nil, true},
		{"default feature branch", "feature/foo", nil, true},
		{"default main blocked", "main", nil, false},
		{"default MAIN case-insensitive blocked", "MAIN", nil, false},
		{"default master blocked", "master", nil, false},
		{"default prod blocked", "prod", nil, false},
		{"default production blocked", "production", nil, false},
		{"default release glob blocked", "release/1.0", nil, false},
		{"default RELEASE glob case-insensitive", "RELEASE/v2.3.4", nil, false},
		{"default hotfix glob blocked", "hotfix/urgent", nil, false},
		{"empty blocked", "", nil, false},
		{"whitespace blocked", " ", nil, false},
		{"trailing space blocked", "develop ", nil, false},
		{"leading space blocked", " develop", nil, false},
		{"full ref blocked", "refs/heads/develop", nil, false},
		{"leading dash blocked", "-develop", nil, false},
		{"custom protected blocks staging", "staging", []string{"main", "staging"}, false},
		{"custom protected case-insensitive blocks STAGING", "STAGING", []string{"main", "staging"}, false},
		{"custom protected allows develop", "develop", []string{"main", "staging"}, true},
		{"custom protected glob blocks env/prod", "env/prod", []string{"main", "env/*"}, false},
	}
	for _, tc := range cases {
		if got := isAllowedAutoMergeTarget(tc.branch, tc.protected); got != tc.want {
			t.Errorf("%s: isAllowedAutoMergeTarget(%q, %v) = %v, want %v", tc.name, tc.branch, tc.protected, got, tc.want)
		}
	}
}

func gitOutputInDir(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestAutoMergeToDevelop_SkipsWhenOnlyMainExists(t *testing.T) {
	repoDir := t.TempDir()
	initPipelineGitRepo(t, repoDir)
	// Ensure default branch is named "main" and no "develop" branch exists.
	gitOutputInDir(t, repoDir, "branch", "-M", "main")
	mainSHABefore := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/main")

	up := &usageProvider{
		handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			if err := os.WriteFile(filepath.Join(req.WorkspacePath, "only_main_feature.go"), []byte("package app\nfunc OnlyMain() {}\n"), 0o644); err != nil {
				return err
			}
			onLine(providers.ParsedLine{
				EventType: bus.EventChat,
				Message:   "STATUS: DONE\nSUMMARY: Added only_main_feature.go",
			})
			return nil
		},
	}

	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: repoDir, Provider: "scripted"},
	}, &scriptedProvider{})
	eng.registry.Register(up)

	ch, unsub := eng.bus.Subscribe(ws.ID)
	defer unsub()

	useWT := true
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer:         "backend",
		Ticket:             "Protect main when develop missing",
		UseWorktrees:       &useWT,
		AutoMergeToDevelop: true,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	if !run.AutoMergeToDevelop {
		t.Fatalf("expected run.AutoMergeToDevelop=true")
	}

	waitForStatus(t, eng, run.ID, RunDone)

	wantSkipMsg := "Auto-Merge übersprungen für backend: Ziel-Branch 'develop' nicht vorhanden"
	sawSkipEvent := false
	deadline := time.After(4 * time.Second)
	for !sawSkipEvent {
		select {
		case ev := <-ch:
			if strings.Contains(ev.Message, wantSkipMsg) {
				sawSkipEvent = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for skip event %q", wantSkipMsg)
		}
	}

	mainSHAAfter := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/main")
	if mainSHAAfter != mainSHABefore {
		t.Fatalf("main branch was modified! before=%s after=%s", mainSHABefore, mainSHAAfter)
	}
	if hasLocalBranch(context.Background(), repoDir, "develop") {
		t.Fatalf("expected no develop branch to exist")
	}
}

func TestAutoMergeToDevelop_MergesIntoDevelopAndProtectsMain(t *testing.T) {
	repoDir := t.TempDir()
	initPipelineGitRepo(t, repoDir)
	if err := os.WriteFile(filepath.Join(repoDir, ".gitignore"), []byte(".zenit-graph/\nstate/\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	gitOutputInDir(t, repoDir, "add", ".gitignore")
	gitOutputInDir(t, repoDir, "commit", "-m", "ignore ephemeral zenit files")
	gitOutputInDir(t, repoDir, "branch", "-M", "main")
	gitOutputInDir(t, repoDir, "branch", "develop")
	mainSHABefore := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/main")
	developSHABefore := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/develop")

	up := &usageProvider{
		handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			if req.Mode == "verifier" {
				onLine(providers.ParsedLine{
					EventType: bus.EventChat,
					Message:   "VERDICT: PASS\nLooks clean.",
				})
				return nil
			}
			if err := os.WriteFile(filepath.Join(req.WorkspacePath, "dev_feature.go"), []byte("package app\nfunc DevFeature() {}\n"), 0o644); err != nil {
				return err
			}
			onLine(providers.ParsedLine{
				EventType: bus.EventChat,
				Message:   "STATUS: DONE\nSUMMARY: Added dev_feature.go",
			})
			return nil
		},
	}

	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: repoDir, Provider: "scripted"},
	}, &scriptedProvider{})
	eng.registry.Register(up)

	ch, unsub := eng.bus.Subscribe(ws.ID)
	defer unsub()

	useWT := true
	run, err := eng.StartRun(ws, StartRequest{
		StartLayer:         "backend",
		Ticket:             "Auto merge into develop",
		UseWorktrees:       &useWT,
		EnableVerifier:     true,
		AutoMergeToDevelop: true,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}

	waitForStatus(t, eng, run.ID, RunDone)

	sawSummary := false
	var summaryEv bus.Event
	deadline := time.After(5 * time.Second)
	for !sawSummary {
		select {
		case ev := <-ch:
			if ev.Type == bus.EventHandoff && strings.Contains(ev.Message, "Auto-Merge nach 'develop' abgeschlossen") {
				sawSummary = true
				summaryEv = ev
			}
		case <-deadline:
			t.Fatalf("timed out waiting for auto-merge summary event")
		}
	}

	mainSHAAfter := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/main")
	if mainSHAAfter != mainSHABefore {
		t.Fatalf("main branch must NEVER be touched! before=%s after=%s", mainSHABefore, mainSHAAfter)
	}

	developSHAAfter := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/develop")
	if developSHAAfter == developSHABefore {
		st := gitOutputInDir(t, repoDir, "status", "--porcelain")
		t.Fatalf("expected develop branch to advance after auto-merge, still at %s (status=%q event=%s data=%+v)", developSHAAfter, st, summaryEv.Message, summaryEv.Data)
	}

	// Verify dev_feature.go exists on develop and NOT on main.
	devFiles := gitOutputInDir(t, repoDir, "ls-tree", "--name-only", "refs/heads/develop")
	if !strings.Contains(devFiles, "dev_feature.go") {
		t.Fatalf("expected dev_feature.go on develop, got files:\n%s", devFiles)
	}
	mainFiles := gitOutputInDir(t, repoDir, "ls-tree", "--name-only", "refs/heads/main")
	if strings.Contains(mainFiles, "dev_feature.go") {
		t.Fatalf("dev_feature.go must NOT exist on main, got files:\n%s", mainFiles)
	}
}

func TestAutoMerge_CustomTargetBranchAndCustomProtectedBranches(t *testing.T) {
	t.Run("merges into custom target branch staging", func(t *testing.T) {
		repoDir := t.TempDir()
		initPipelineGitRepo(t, repoDir)
		if err := os.WriteFile(filepath.Join(repoDir, ".gitignore"), []byte(".zenit-graph/\nstate/\n"), 0o644); err != nil {
			t.Fatalf("write .gitignore: %v", err)
		}
		gitOutputInDir(t, repoDir, "add", ".gitignore")
		gitOutputInDir(t, repoDir, "commit", "-m", "ignore ephemeral zenit files")
		gitOutputInDir(t, repoDir, "branch", "-M", "main")
		gitOutputInDir(t, repoDir, "branch", "staging")
		mainSHABefore := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/main")
		stagingSHABefore := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/staging")

		up := &usageProvider{
			handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
				if err := os.WriteFile(filepath.Join(req.WorkspacePath, "staging_feature.go"), []byte("package app\nfunc StagingFeature() {}\n"), 0o644); err != nil {
					return err
				}
				onLine(providers.ParsedLine{
					EventType: bus.EventChat,
					Message:   "STATUS: DONE\nSUMMARY: Added staging_feature.go",
				})
				return nil
			},
		}

		eng, ws := newTestEngine(t, []config.LayerConfig{
			{ID: "backend", Name: "Backend", Role: "backend", Path: repoDir, Provider: "scripted"},
		}, &scriptedProvider{})
		eng.registry.Register(up)

		ch, unsub := eng.bus.Subscribe(ws.ID)
		defer unsub()

		useWT := true
		run, err := eng.StartRun(ws, StartRequest{
			StartLayer:            "backend",
			Ticket:                "Auto merge into staging",
			UseWorktrees:          &useWT,
			AutoMergeToDevelop:    true,
			AutoMergeTargetBranch: "staging",
		})
		if err != nil {
			t.Fatalf("StartRun: %v", err)
		}
		if run.AutoMergeTargetBranch != "staging" {
			t.Fatalf("expected run.AutoMergeTargetBranch=%q, got %q", "staging", run.AutoMergeTargetBranch)
		}

		waitForStatus(t, eng, run.ID, RunDone)

		sawSummary := false
		deadline := time.After(5 * time.Second)
		for !sawSummary {
			select {
			case ev := <-ch:
				if ev.Type == bus.EventHandoff && strings.Contains(ev.Message, "Auto-Merge nach 'staging' abgeschlossen") {
					sawSummary = true
				}
			case <-deadline:
				t.Fatalf("timed out waiting for staging auto-merge summary event")
			}
		}

		if got := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/main"); got != mainSHABefore {
			t.Fatalf("main must not be touched: before=%s after=%s", mainSHABefore, got)
		}
		if got := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/staging"); got == stagingSHABefore {
			t.Fatalf("expected staging branch to advance after auto-merge, still at %s", got)
		}
		stagingFiles := gitOutputInDir(t, repoDir, "ls-tree", "--name-only", "refs/heads/staging")
		if !strings.Contains(stagingFiles, "staging_feature.go") {
			t.Fatalf("expected staging_feature.go on staging, got:\n%s", stagingFiles)
		}
	})

	t.Run("blocks target branch listed in custom protectedBranches", func(t *testing.T) {
		repoDir := t.TempDir()
		initPipelineGitRepo(t, repoDir)
		gitOutputInDir(t, repoDir, "branch", "-M", "main")
		gitOutputInDir(t, repoDir, "branch", "staging")
		stagingSHABefore := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/staging")

		up := &usageProvider{
			handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
				if err := os.WriteFile(filepath.Join(req.WorkspacePath, "blocked_staging.go"), []byte("package app\nfunc Blocked() {}\n"), 0o644); err != nil {
					return err
				}
				onLine(providers.ParsedLine{
					EventType: bus.EventChat,
					Message:   "STATUS: DONE\nSUMMARY: Added blocked_staging.go",
				})
				return nil
			},
		}

		eng, ws := newTestEngine(t, []config.LayerConfig{
			{ID: "backend", Name: "Backend", Role: "backend", Path: repoDir, Provider: "scripted"},
		}, &scriptedProvider{})
		eng.registry.Register(up)

		ch, unsub := eng.bus.Subscribe(ws.ID)
		defer unsub()

		useWT := true
		run, err := eng.StartRun(ws, StartRequest{
			StartLayer:            "backend",
			Ticket:                "Block staging when protected",
			UseWorktrees:          &useWT,
			AutoMergeToDevelop:    true,
			AutoMergeTargetBranch: "staging",
			ProtectedBranches:     []string{"main", "staging"},
		})
		if err != nil {
			t.Fatalf("StartRun: %v", err)
		}

		waitForStatus(t, eng, run.ID, RunDone)

		sawFail := false
		deadline := time.After(4 * time.Second)
		for !sawFail {
			select {
			case ev := <-ch:
				if ev.Type == bus.EventHandoff && strings.Contains(ev.Message, "Auto-Merge nach 'staging' fehlgeschlagen") {
					sawFail = true
				}
			case <-deadline:
				t.Fatalf("timed out waiting for blocked auto-merge event")
			}
		}

		if _, err := eng.AutoMergeRunToDevelop(context.Background(), ws.ID, run.ID); err == nil {
			t.Fatalf("expected AutoMergeRunToDevelop to reject protected staging branch")
		}
		if got := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/staging"); got != stagingSHABefore {
			t.Fatalf("protected staging branch must not be modified: before=%s after=%s", stagingSHABefore, got)
		}
	})
}

func TestAutoMergeToDevelop_AlreadyCommittedCleanWorktreeAndHistory(t *testing.T) {
	t.Run("merges clean worktree with committed changes and writes history entry", func(t *testing.T) {
		repoDir := t.TempDir()
		initPipelineGitRepo(t, repoDir)
		if err := os.WriteFile(filepath.Join(repoDir, ".gitignore"), []byte(".zenit-graph/\nstate/\n"), 0o644); err != nil {
			t.Fatalf("write .gitignore: %v", err)
		}
		gitOutputInDir(t, repoDir, "add", ".gitignore")
		gitOutputInDir(t, repoDir, "commit", "-m", "ignore ephemeral zenit files")
		gitOutputInDir(t, repoDir, "branch", "-M", "main")
		gitOutputInDir(t, repoDir, "branch", "develop")
		gitOutputInDir(t, repoDir, "checkout", "develop")
		mainSHABefore := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/main")
		developSHABefore := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/develop")

		up := &usageProvider{
			handler: func(ctx context.Context, layerID string, callNum int, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
				if err := os.WriteFile(filepath.Join(req.WorkspacePath, "already_committed.go"), []byte("package app\nfunc AlreadyCommitted() {}\n"), 0o644); err != nil {
					return err
				}
				// Agent commits directly on the worktree branch, leaving git status clean.
				gitOutputInDir(t, req.WorkspacePath, "add", "already_committed.go")
				gitOutputInDir(t, req.WorkspacePath, "commit", "-m", "feat(frontend): agent committed directly")
				if st := gitOutputInDir(t, req.WorkspacePath, "status", "--porcelain"); st != "" {
					t.Fatalf("expected clean worktree after agent commit, got: %q", st)
				}
				onLine(providers.ParsedLine{
					EventType: bus.EventChat,
					Message:   "STATUS: DONE\nSUMMARY: Committed already_committed.go directly",
				})
				return nil
			},
		}

		eng, ws := newTestEngine(t, []config.LayerConfig{
			{ID: "frontend", Name: "Frontend", Role: "frontend", Path: repoDir, Provider: "scripted"},
		}, &scriptedProvider{})
		eng.registry.Register(up)

		ch, unsub := eng.bus.Subscribe(ws.ID)
		defer unsub()

		useWT := true
		run, err := eng.StartRun(ws, StartRequest{
			StartLayer:         "frontend",
			Ticket:             "Auto merge already committed clean worktree",
			UseWorktrees:       &useWT,
			AutoMergeToDevelop: true,
		})
		if err != nil {
			t.Fatalf("StartRun: %v", err)
		}

		waitForStatus(t, eng, run.ID, RunDone)

		sawSummary := false
		deadline := time.After(5 * time.Second)
		for !sawSummary {
			select {
			case ev := <-ch:
				if ev.Type == bus.EventHandoff && strings.Contains(ev.Message, "Auto-Merge nach 'develop' abgeschlossen") {
					sawSummary = true
				}
			case <-deadline:
				t.Fatalf("timed out waiting for auto-merge summary event")
			}
		}

		if got := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/main"); got != mainSHABefore {
			t.Fatalf("main must not be touched: before=%s after=%s", mainSHABefore, got)
		}
		developSHAAfter := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/develop")
		if developSHAAfter == developSHABefore {
			t.Fatalf("expected develop to advance after merging committed worktree, still at %s", developSHAAfter)
		}
		devFiles := gitOutputInDir(t, repoDir, "ls-tree", "--name-only", "refs/heads/develop")
		if !strings.Contains(devFiles, "already_committed.go") {
			t.Fatalf("expected already_committed.go on develop, got:\n%s", devFiles)
		}

		finalRun, ok := eng.GetRun(run.ID)
		if !ok || finalRun == nil {
			t.Fatalf("expected run %s to exist", run.ID)
		}
		foundHistory := false
		for _, rec := range finalRun.History {
			if strings.Contains(rec.Message, "Auto-Merge nach 'develop' erfolgreich") && strings.Contains(rec.Message, developSHAAfter) {
				foundHistory = true
				break
			}
		}
		if !foundHistory {
			t.Fatalf("expected run.History to contain auto-merge success entry with commit SHA %s, got: %+v", developSHAAfter, finalRun.History)
		}
	})

	t.Run("merges committed clean worktree even when BaseBranch is empty", func(t *testing.T) {
		repoDir := t.TempDir()
		initPipelineGitRepo(t, repoDir)
		gitOutputInDir(t, repoDir, "branch", "-M", "main")
		gitOutputInDir(t, repoDir, "branch", "develop")
		gitOutputInDir(t, repoDir, "checkout", "develop")
		developSHABefore := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/develop")

		wtDir := filepath.Join(t.TempDir(), "wt-frontend")
		branchName := "feat/agent-empty-base-frontend"
		gitOutputInDir(t, repoDir, "worktree", "add", "-b", branchName, wtDir, "develop")
		if err := os.WriteFile(filepath.Join(wtDir, "empty_base_commit.go"), []byte("package app\nfunc EmptyBase() {}\n"), 0o644); err != nil {
			t.Fatalf("write file: %v", err)
		}
		gitOutputInDir(t, wtDir, "add", "empty_base_commit.go")
		gitOutputInDir(t, wtDir, "commit", "-m", "feat(frontend): committed with empty baseBranch")

		eng, ws := newTestEngine(t, []config.LayerConfig{
			{ID: "frontend", Name: "Frontend", Role: "frontend", Path: repoDir, Provider: "scripted"},
		}, &scriptedProvider{})

		now := time.Now().UTC()
		runID := "pipe-empty-base"
		eng.mu.Lock()
		eng.runs[runID] = &runRuntime{
			run: &PipelineRun{
				ID:                 runID,
				WorkspaceID:        ws.ID,
				Ticket:             "Merge when BaseBranch is empty",
				StartLayer:         "frontend",
				Status:             RunDone,
				UseWorktrees:       true,
				AutoMergeToDevelop: true,
				CreatedAt:          now.Add(-time.Minute),
				UpdatedAt:          now,
				FinishedAt:         now,
				LayerOrder:         []string{"frontend"},
				Layers: map[string]*LayerExecution{
					"frontend": {
						LayerID:       "frontend",
						LayerName:     "Frontend",
						Role:          "frontend",
						RepoPath:      repoDir,
						WorkDir:       wtDir,
						WorktreeRoot:  wtDir,
						UsingWorktree: true,
						BaseBranch:    "", // intentionally empty so inspectReviewDiffStatOnly reports HasChanges=false
						Branch:        branchName,
						Status:        StateDone,
					},
				},
			},
			workspace: ws,
		}
		eng.mu.Unlock()

		results, err := eng.AutoMergeRunToDevelop(context.Background(), ws.ID, runID)
		if err != nil {
			t.Fatalf("AutoMergeRunToDevelop: %v", err)
		}
		if len(results) != 1 || !results[0].Merged {
			t.Fatalf("expected 1 merged layer result, got: %+v", results)
		}

		developSHAAfter := gitOutputInDir(t, repoDir, "rev-parse", "refs/heads/develop")
		if developSHAAfter == developSHABefore {
			t.Fatalf("expected develop to advance, still at %s", developSHAAfter)
		}
		finalRun, _ := eng.GetRun(runID)
		foundHistory := false
		for _, rec := range finalRun.History {
			if strings.Contains(rec.Message, "Auto-Merge nach 'develop' erfolgreich") && strings.Contains(rec.Message, results[0].CommitSHA) {
				foundHistory = true
				break
			}
		}
		if !foundHistory {
			t.Fatalf("expected history entry with commit SHA %s, got: %+v", results[0].CommitSHA, finalRun.History)
		}
	})
}

func TestAutoMergeToDevelop_RecordsHistoryOnDirtyRepoError(t *testing.T) {
	repoDir := t.TempDir()
	initPipelineGitRepo(t, repoDir)
	gitOutputInDir(t, repoDir, "branch", "-M", "main")
	gitOutputInDir(t, repoDir, "branch", "develop")
	gitOutputInDir(t, repoDir, "checkout", "develop")

	wtDir := filepath.Join(t.TempDir(), "wt-dirty-main")
	branchName := "feat/agent-dirty-main-frontend"
	gitOutputInDir(t, repoDir, "worktree", "add", "-b", branchName, wtDir, "develop")
	if err := os.WriteFile(filepath.Join(wtDir, "feature.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatalf("write feature.go: %v", err)
	}
	gitOutputInDir(t, wtDir, "add", "feature.go")
	gitOutputInDir(t, wtDir, "commit", "-m", "feat(frontend): add feature")

	// Dirty a tracked file of the main repository on develop so worktree.MergeIntoMain fails cleanly.
	if err := os.WriteFile(filepath.Join(repoDir, "app.go"), []byte("package app\n// dirty\n"), 0o644); err != nil {
		t.Fatalf("write dirty file: %v", err)
	}

	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "frontend", Name: "Frontend", Role: "frontend", Path: repoDir, Provider: "scripted"},
	}, &scriptedProvider{})

	now := time.Now().UTC()
	runID := "pipe-dirty-repo"
	eng.mu.Lock()
	eng.runs[runID] = &runRuntime{
		run: &PipelineRun{
			ID:                 runID,
			WorkspaceID:        ws.ID,
			Ticket:             "Dirty main repo error history",
			StartLayer:         "frontend",
			Status:             RunDone,
			UseWorktrees:       true,
			AutoMergeToDevelop: true,
			CreatedAt:          now.Add(-time.Minute),
			UpdatedAt:          now,
			FinishedAt:         now,
			LayerOrder:         []string{"frontend"},
			Layers: map[string]*LayerExecution{
				"frontend": {
					LayerID:       "frontend",
					LayerName:     "Frontend",
					Role:          "frontend",
					RepoPath:      repoDir,
					WorkDir:       wtDir,
					WorktreeRoot:  wtDir,
					UsingWorktree: true,
					BaseBranch:    "develop",
					Branch:        branchName,
					Status:        StateDone,
				},
			},
		},
		workspace: ws,
	}
	eng.mu.Unlock()

	results, err := eng.AutoMergeRunToDevelop(context.Background(), ws.ID, runID)
	if err != nil {
		t.Fatalf("AutoMergeRunToDevelop returned unexpected top-level error: %v", err)
	}
	if len(results) != 1 || results[0].Merged || results[0].Error == "" {
		t.Fatalf("expected 1 failed layer result with error, got: %+v", results)
	}

	finalRun, _ := eng.GetRun(runID)
	foundErrHistory := false
	for _, rec := range finalRun.History {
		if strings.Contains(rec.Message, "Auto-Merge nach 'develop' fehlgeschlagen für frontend:") &&
			strings.Contains(rec.Message, "uncommittete Änderungen") {
			foundErrHistory = true
			break
		}
	}
	if !foundErrHistory {
		t.Fatalf("expected run.History to record auto-merge failure reason, got: %+v", finalRun.History)
	}
}

// Zenit writes .zenit-graph/ into the user's checkout; that untracked cache must not block auto-merge.
func TestAutoMergeToDevelop_IgnoresUntrackedFilesInMainCheckout(t *testing.T) {
	repoDir := t.TempDir()
	initPipelineGitRepo(t, repoDir)
	gitOutputInDir(t, repoDir, "branch", "-M", "main")
	gitOutputInDir(t, repoDir, "branch", "develop")

	wtDir := filepath.Join(t.TempDir(), "wt-untracked-main")
	branchName := "feat/agent-untracked-main-backend"
	gitOutputInDir(t, repoDir, "worktree", "add", "-b", branchName, wtDir, "develop")
	if err := os.WriteFile(filepath.Join(wtDir, "feature.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatalf("write feature.go: %v", err)
	}
	gitOutputInDir(t, wtDir, "add", "feature.go")
	gitOutputInDir(t, wtDir, "commit", "-m", "feat(backend): add feature")

	if err := os.MkdirAll(filepath.Join(repoDir, ".zenit-graph"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, ".zenit-graph", "graph.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: repoDir, Provider: "scripted"},
	}, &scriptedProvider{})
	now := time.Now().UTC()
	runID := "pipe-untracked-main"
	eng.mu.Lock()
	eng.runs[runID] = &runRuntime{
		run: &PipelineRun{
			ID: runID, WorkspaceID: ws.ID, Ticket: "Untracked cache", StartLayer: "backend",
			Status: RunDone, UseWorktrees: true, AutoMergeToDevelop: true, AutoCreatePRs: true,
			CreatedAt: now.Add(-time.Minute), UpdatedAt: now, FinishedAt: now,
			LayerOrder: []string{"backend"},
			Layers: map[string]*LayerExecution{
				"backend": {
					LayerID: "backend", LayerName: "Backend", Role: "backend",
					RepoPath: repoDir, WorkDir: wtDir, WorktreeRoot: wtDir, UsingWorktree: true,
					BaseBranch: "develop", Branch: branchName, Status: StateDone,
				},
			},
		},
		workspace: ws,
	}
	eng.mu.Unlock()

	results, err := eng.AutoMergeRunToDevelop(context.Background(), ws.ID, runID)
	if err != nil {
		t.Fatalf("AutoMergeRunToDevelop: %v", err)
	}
	if len(results) != 1 || !results[0].Merged {
		t.Fatalf("expected merge despite untracked .zenit-graph/, got: %+v", results)
	}
	if files := gitOutputInDir(t, repoDir, "ls-tree", "--name-only", "refs/heads/develop"); !strings.Contains(files, "feature.go") {
		t.Fatalf("expected feature.go on develop, got:\n%s", files)
	}
	if head := gitOutputInDir(t, repoDir, "rev-parse", "--abbrev-ref", "HEAD"); head != "main" {
		t.Fatalf("expected user checkout back on main, got %q", head)
	}
}

func TestComputeRunDurationSec_ResumedRunUsesActiveLayerRuntime(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 53, 56, 0, time.UTC)

	t.Run("resumed run excludes hours of blocked wait time", func(t *testing.T) {
		run := &PipelineRun{
			Status:     RunDone,
			CreatedAt:  now.Add(-19317 * time.Second),
			FinishedAt: now,
			Layers: map[string]*LayerExecution{
				"steuerer": {LayerID: "steuerer", Status: StateDone, RuntimeSec: 247.85},
				"frontend": {LayerID: "frontend", Status: StateDone, RuntimeSec: 738.60},
				"backend":  {LayerID: "backend", Status: StateIdle, RuntimeSec: 0},
			},
			History: []TransitionRecord{
				{LayerID: "frontend", State: StateBlocked, Message: "Budget limit"},
				{LayerID: "frontend", State: StateQueued, Message: "Pipeline-Resume: Starte Frontier-Ebene Frontend"},
			},
		}
		got := computeRunDurationSec(run, now)
		want := 247.85 + 738.60
		if got < want-0.01 || got > want+0.01 {
			t.Fatalf("computeRunDurationSec(resumed) = %.2f, want %.2f", got, want)
		}
	})

	t.Run("normal run preserves wall-clock duration", func(t *testing.T) {
		run := &PipelineRun{
			Status:     RunDone,
			CreatedAt:  now.Add(-120 * time.Second),
			FinishedAt: now,
			Layers: map[string]*LayerExecution{
				"backend": {LayerID: "backend", Status: StateDone, RuntimeSec: 95},
			},
		}
		got := computeRunDurationSec(run, now)
		if got != 120 {
			t.Fatalf("computeRunDurationSec(normal) = %.2f, want 120", got)
		}
	})

	t.Run("zero layer runtime falls back to wall-clock", func(t *testing.T) {
		run := &PipelineRun{
			Status:    RunRunning,
			CreatedAt: now.Add(-15 * time.Second),
			Layers: map[string]*LayerExecution{
				"backend": {LayerID: "backend", Status: StateQueued, RuntimeSec: 0},
			},
		}
		got := computeRunDurationSec(run, now)
		if got != 15 {
			t.Fatalf("computeRunDurationSec(fallback) = %.2f, want 15", got)
		}
	})
}
