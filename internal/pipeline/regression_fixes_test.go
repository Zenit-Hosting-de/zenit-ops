package pipeline

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
)

func TestAutoDeploySkipsNonAutoTriggerAndApprovalProfiles(t *testing.T) {
	sshStore, err := sshclient.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("sshclient.NewStore: %v", err)
	}
	eng := &Engine{bus: bus.New(t.TempDir()), sshStore: sshStore, runs: make(map[string]*runRuntime)}
	now := time.Now().UTC()
	rt := &runRuntime{
		run: &PipelineRun{
			ID: "pipe-auto-1", WorkspaceID: "ws-1", Status: RunDone,
			LayerOrder: []string{"a", "b", "c"},
			Layers: map[string]*LayerExecution{
				"a": {LayerID: "a", Role: "backend", Status: StateDone},
				"b": {LayerID: "b", Role: "daemon", Status: StateDone},
				"c": {LayerID: "c", Role: "daemon", Status: StateDone},
			},
			CreatedAt: now, FinishedAt: now,
		},
		layerConfigs: map[string]config.LayerConfig{
			"a": {ID: "a", DeployMode: "gitlab-ci", DeployEnvironment: "dev", AutoDeploy: true},
			"b": {ID: "b", DeployMode: "ssh", DeployEnvironment: "prod", DeployTarget: "prod", DeployCommand: "deploy", AutoDeploy: false},
			"c": {ID: "c", DeployMode: "ssh", DeployEnvironment: "prod", DeployTarget: "prod", DeployCommand: "deploy", AutoDeploy: true},
		},
	}
	eng.runs[rt.run.ID] = rt

	eng.autoDeployRun("ws-1", "pipe-auto-1")
	if got := rt.run.DeployResults; len(got) != 1 || got[0].LayerID != "a" {
		t.Fatalf("auto deploy must only run AutoTrigger profiles without approval, got %+v", got)
	}

	manual, err := eng.DeployRunWithOptions(context.Background(), "ws-1", "pipe-auto-1", DeployRunOptions{DryRun: true})
	if err != nil || len(manual) != 3 {
		t.Fatalf("manual deploy must still cover all layers, got %d results err=%v", len(manual), err)
	}
}

func TestSSHDeployTargetRequiresExactGroupName(t *testing.T) {
	store, err := sshclient.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("sshclient.NewStore: %v", err)
	}
	for _, name := range []string{"prod-db", "preprod"} {
		if _, err := store.UpsertGroup(sshclient.SSHGroup{Name: name}); err != nil {
			t.Fatalf("UpsertGroup(%s): %v", name, err)
		}
	}
	if label, err := resolveSSHTargetLabel(store, "prod"); err == nil {
		t.Fatalf("target prod must not match prod-db/preprod, got %q", label)
	}
	if _, _, err := executeSSHDeploy(context.Background(), store, "prod", "true"); err == nil {
		t.Fatalf("executeSSHDeploy must fail for target prod without an exact group")
	}
	if _, err := store.UpsertGroup(sshclient.SSHGroup{Name: "prod"}); err != nil {
		t.Fatalf("UpsertGroup(prod): %v", err)
	}
	if label, err := resolveSSHTargetLabel(store, "PROD"); err != nil || label != "prod" {
		t.Fatalf("expected exact case-insensitive match on prod, got %q err=%v", label, err)
	}
}

func TestVerifierErrorFailsClosedAndBlocksAutoActions(t *testing.T) {
	if got := parseVerifierVerdict("Looks fine to me overall."); got != "" {
		t.Fatalf("output without a verdict must not parse as PASS, got %q", got)
	}

	sp := &scriptedProvider{handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
		if req.Mode == "verifier" {
			return "", errors.New("HTTP 429 too many requests")
		}
		return "STATUS: DONE\nSUMMARY: ok", nil
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: t.TempDir(), Provider: "scripted"},
	}, sp)
	prCalled := make(chan struct{}, 1)
	eng.SetPRCreator(func(ctx context.Context, workDir, branch, title, body, commitMsg string, draft bool) (gitops.PRResult, error) {
		prCalled <- struct{}{}
		return gitops.PRResult{}, nil
	})
	ch, unsub := eng.bus.Subscribe(ws.ID)
	defer unsub()

	useWT := true
	run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "x", EnableVerifier: true, AutoCreatePRs: true, AutoMergeToDevelop: true, UseWorktrees: &useWT})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	final := waitForStatus(t, eng, run.ID, RunDone)
	if final.Synthesis == nil || final.Synthesis.VerifierVerdict != VerifierVerdictUnverified || !strings.Contains(final.Synthesis.Summary, "UNVERIFIED") {
		t.Fatalf("expected UNVERIFIED verifier verdict, got %+v", final.Synthesis)
	}
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ev.Type == bus.EventError && strings.Contains(ev.Message, "UNVERIFIED") {
				select {
				case <-prCalled:
					t.Fatalf("auto-PR must not run when the verifier is UNVERIFIED")
				default:
				}
				after, _ := eng.GetRun(run.ID)
				if after.AutoMergeStatus != "skipped" || !strings.Contains(after.AutoMergeError, "UNVERIFIED") {
					t.Fatalf("expected autoMergeStatus=skipped with reason, got %q/%q", after.AutoMergeStatus, after.AutoMergeError)
				}
				last := after.History[len(after.History)-1]
				if !strings.Contains(last.Message, "übersprungen") || !strings.Contains(last.Message, "UNVERIFIED") {
					t.Fatalf("expected the skip in History, got %q", last.Message)
				}
				return
			}
		case <-deadline:
			t.Fatalf("expected an auto-action blocked event")
		}
	}
}

func TestRevertReadOnlyViolationsBacksUpBeforeReverting(t *testing.T) {
	repo := initGitRepoForPipelineTest(t, "main.go", "package main\n")
	before := gitops.SnapshotDirtyFiles(repo)
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main // user edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "notes", "todo.txt"), []byte("user notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	after := gitops.SnapshotDirtyFiles(repo)
	violations := gitops.DiffDirtySnapshots(before, after)

	if got := revertReadOnlyViolations(repo, "", violations, before, after); len(got) != 0 {
		t.Fatalf("without a backup dir nothing may be reverted, got %v", got)
	}

	backup := t.TempDir()
	if got := revertReadOnlyViolations(repo, backup, violations, before, after); len(got) != len(violations) {
		t.Fatalf("expected all %d violations reverted, got %v", len(violations), got)
	}
	if data, _ := os.ReadFile(filepath.Join(repo, "main.go")); string(data) != "package main\n" {
		t.Fatalf("expected main.go reverted, got %q", data)
	}
	if data, err := os.ReadFile(filepath.Join(backup, "main.go")); err != nil || !strings.Contains(string(data), "user edit") {
		t.Fatalf("expected backup of modified main.go, got %q err=%v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(backup, "notes", "todo.txt")); err != nil || string(data) != "user notes" {
		t.Fatalf("expected backup of untracked notes/todo.txt, got %q err=%v", data, err)
	}
}

func TestRunLayerMissingExecutionDoesNotDeadlock(t *testing.T) {
	eng := &Engine{bus: bus.New(t.TempDir()), runs: make(map[string]*runRuntime)}
	rt := &runRuntime{
		ctx: context.Background(),
		run: &PipelineRun{
			ID: "pipe-new-layer", WorkspaceID: "ws-1", Status: RunDone,
			LayerOrder: []string{"a"},
			Layers:     map[string]*LayerExecution{"a": {LayerID: "a", Status: StateDone}},
		},
		layerConfigs: map[string]config.LayerConfig{
			"a":   {ID: "a", Triggers: []string{"new"}},
			"new": {ID: "new"},
		},
	}
	eng.runs[rt.run.ID] = rt

	if kids := downstreamChildrenLocked(rt, "a"); len(kids) != 0 {
		t.Fatalf("layers without an execution record must not be scheduled, got %v", kids)
	}
	done := make(chan struct{})
	go func() {
		eng.runLayer(rt, "new")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("runLayer deadlocked on a layer missing from the run")
	}
	eng.mu.Lock()
	eng.mu.Unlock()
}

func TestPersonaRulesDirFallsBackForProtectedWorktree(t *testing.T) {
	wsRoot := t.TempDir()
	rulesDir := filepath.Join(wsRoot, ".agent", "rules")
	if err := os.MkdirAll(rulesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "00-base.md"), []byte("ALWAYS-ON-RULE"), 0o644); err != nil {
		t.Fatal(err)
	}
	execDir := filepath.Join(t.TempDir(), ".zenit-ops", "worktrees", "run-1", "repo")
	if err := os.MkdirAll(execDir, 0o755); err != nil {
		t.Fatal(err)
	}
	block := config.RenderSubagentPromptBlock(personaRulesDir(execDir, wsRoot), config.SubagentSpec{ID: "builder"}, 3500)
	if !strings.Contains(block, "ALWAYS-ON-RULE") {
		t.Fatalf("expected workspace rules injected for protected worktree dir, got:\n%s", block)
	}
}

func TestPipelineDoneEventCarriesCompletedTriggerOnce(t *testing.T) {
	sp := &scriptedProvider{handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
		if req.Mode == "verifier" {
			if callNum == 1 {
				return "VERDICT: CHANGES_REQUESTED\nadd a test", nil
			}
			return "VERDICT: PASS", nil
		}
		return "STATUS: DONE\nSUMMARY: ok", nil
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: t.TempDir(), Provider: "scripted"},
	}, sp)
	ch, unsub := eng.bus.Subscribe(ws.ID)
	var completed atomic.Int32
	stop := make(chan struct{})
	collected := make(chan struct{})
	go func() {
		defer close(collected)
		for {
			select {
			case ev := <-ch:
				if ev.Provider == "pipeline" && ev.Data["event"] == "pipeline.completed" && ev.Data["pipelineStatus"] == "DONE" {
					completed.Add(1)
				}
			case <-stop:
				return
			}
		}
	}()

	run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "x", AutoRetry: true, EnableVerifier: true, MaxVerifierFixLoops: 2})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	final := waitForStatus(t, eng, run.ID, RunDone)
	time.Sleep(200 * time.Millisecond)
	close(stop)
	<-collected
	unsub()
	if final.VerifierFixCount != 1 {
		t.Fatalf("expected one verifier fix loop (re-synthesis), got %d", final.VerifierFixCount)
	}
	if n := completed.Load(); n != 1 {
		t.Fatalf("expected exactly one pipeline.completed event per run, got %d", n)
	}
}

func TestMergeRunWorktreesSkipsNonWorktreeLayers(t *testing.T) {
	repo := initGitRepoForPipelineTest(t, "main.go", "package main\n")
	sp := &scriptedProvider{handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
		if err := os.WriteFile(filepath.Join(req.WorkspacePath, "agent.go"), []byte("package main\n"), 0o644); err != nil {
			return "", err
		}
		return "STATUS: DONE\nSUMMARY: ok", nil
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: repo, Provider: "scripted"},
	}, sp)
	noWT := false
	run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "x", UseWorktrees: &noWT})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	waitForStatus(t, eng, run.ID, RunDone)
	if err := os.WriteFile(filepath.Join(repo, "user-notes.txt"), []byte("unrelated"), 0o644); err != nil {
		t.Fatal(err)
	}
	headBefore := gitOutputInDir(t, repo, "rev-parse", "HEAD")

	results, err := eng.MergeRunWorktrees(context.Background(), ws, run.ID, "no-ff", false)
	if err != nil {
		t.Fatalf("MergeRunWorktrees: %v", err)
	}
	if len(results) != 1 || !results[0].Skipped || results[0].Error != "" {
		t.Fatalf("expected non-worktree layer skipped, got %+v", results)
	}
	if head := gitOutputInDir(t, repo, "rev-parse", "HEAD"); head != headBefore {
		t.Fatalf("main checkout must not get a commit, HEAD %s -> %s", headBefore, head)
	}
	if st := gitOutputInDir(t, repo, "status", "--porcelain"); !strings.Contains(st, "?? user-notes.txt") {
		t.Fatalf("user's unrelated file must stay untracked/unstaged, status:\n%s", st)
	}
}

func TestRunStreamingHookDrainsOverlongLine(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := runStreamingHook(ctx, t.TempDir(), "head -c 1048576 /dev/zero | tr '\\0' a; echo; echo after-long-line", nil)
	if err != nil {
		t.Fatalf("hook with an over-long line must succeed, got %v", err)
	}
	if !strings.Contains(out, "after-long-line") || !strings.Contains(out, "gekürzt") {
		t.Fatalf("expected truncated long line followed by the next line, got tail %q", out[max(0, len(out)-200):])
	}
}

func TestCleanupWorktreesCommitsUncommittedWork(t *testing.T) {
	repo := initGitRepoForPipelineTest(t, "main.go", "package main\n")
	sp := &scriptedProvider{handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
		if err := os.WriteFile(filepath.Join(req.WorkspacePath, "wip.go"), []byte("package main // wip\n"), 0o644); err != nil {
			return "", err
		}
		return "STATUS: DONE\nSUMMARY: ok", nil
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: repo, Provider: "scripted", UseWorktree: true, AutoBranchPrefix: "feat/wip-"},
	}, sp)
	useWT := true
	run, err := eng.StartRun(ws, StartRequest{StartLayer: "backend", Ticket: "x", UseWorktrees: &useWT})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	final := waitForStatus(t, eng, run.ID, RunDone)
	le := final.Layers["backend"]
	if !le.UsingWorktree || gitops.Status(context.Background(), le.WorktreeRoot).Clean {
		t.Fatalf("expected a dirty worktree before cleanup, got %+v", le)
	}

	removed, err := eng.CleanupWorktrees(context.Background(), ws.ID, run.ID)
	if err != nil || removed != 1 {
		t.Fatalf("expected 1 worktree removed, got %d err=%v", removed, err)
	}
	if content := gitOutputInDir(t, repo, "show", le.Branch+":wip.go"); !strings.Contains(content, "// wip") {
		t.Fatalf("expected uncommitted work preserved on %s, got %q", le.Branch, content)
	}
}

func TestRevertReadOnlyViolationsDropsPartialBackupAndKeepsOriginal(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs an unreadable file")
	}
	repo := initGitRepoForPipelineTest(t, "main.go", "package main\n")
	before := gitops.SnapshotDirtyFiles(repo)
	// A nested clone shows up as one untracked directory entry, so it is backed up as a tree.
	nested := filepath.Join(repo, "vendor-clone")
	gitOutputInDir(t, repo, "init", "-q", nested)
	if err := os.WriteFile(filepath.Join(nested, "ok.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(nested, "locked.txt")
	if err := os.WriteFile(locked, []byte("secret"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o600) })
	after := gitops.SnapshotDirtyFiles(repo)
	violations := gitops.DiffDirtySnapshots(before, after)
	if len(violations) != 1 || !strings.HasPrefix(violations[0], "vendor-clone") {
		t.Fatalf("expected the nested clone as single violation, got %v", violations)
	}

	backup := t.TempDir()
	if got := revertReadOnlyViolations(repo, backup, violations, before, after); len(got) != 0 {
		t.Fatalf("a path whose backup failed must not be reverted, got %v", got)
	}
	if data, err := os.ReadFile(filepath.Join(nested, "ok.txt")); err != nil || string(data) != "keep" {
		t.Fatalf("original must stay untouched, got %q err=%v", data, err)
	}
	if _, err := os.Stat(filepath.Join(backup, "vendor-clone")); !os.IsNotExist(err) {
		t.Fatalf("partial backup must be removed, stat err=%v", err)
	}
}

func TestPruneReadOnlyBackupsRemovesOnlyOldRunDirs(t *testing.T) {
	root := filepath.Join(t.TempDir(), "readonly-reverts")
	old := time.Now().Add(-20 * 24 * time.Hour)
	mk := func(rel string, mtime time.Time) string {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "f.go"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		for d := p; d != root; d = filepath.Dir(d) {
			if err := os.Chtimes(d, mtime, mtime); err != nil {
				t.Fatal(err)
			}
		}
		return p
	}
	mk("run-old/layer/20260101-000000.000", old)
	mk("run-keep/layer/20260101-000000.000", old)
	mk("run-new/layer/20261201-000000.000", time.Now())
	// An old run that got a fresh backup in an existing layer dir: only the layer dir mtime moves.
	mk("run-mixed/layer/20260101-000000.000", old)
	mk("run-mixed/layer/20261201-000000.000", time.Now())
	if err := os.Chtimes(filepath.Join(root, "run-mixed"), old, old); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "precious.txt"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(outside, filepath.Join(root, "run-link")); err != nil {
			t.Fatal(err)
		}
	}

	pruneReadOnlyBackups(root, "run-keep", readOnlyBackupMaxAge, time.Now())

	for rel, want := range map[string]bool{"run-old": false, "run-keep": true, "run-new": true, "run-mixed": true} {
		_, err := os.Stat(filepath.Join(root, rel))
		if got := err == nil; got != want {
			t.Errorf("%s exists=%v, want %v", rel, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "precious.txt")); err != nil {
		t.Fatalf("pruning followed a symlink out of the backup dir: %v", err)
	}

	// A symlinked backup root is never pruned through.
	if runtime.GOOS != "windows" {
		linkRoot := filepath.Join(t.TempDir(), "readonly-reverts")
		if err := os.Symlink(root, linkRoot); err != nil {
			t.Fatal(err)
		}
		mk("run-old2/layer/20260101-000000.000", old)
		pruneReadOnlyBackups(linkRoot, "", readOnlyBackupMaxAge, time.Now())
		if _, err := os.Stat(filepath.Join(root, "run-old2")); err != nil {
			t.Fatalf("pruned through a symlinked root: %v", err)
		}
	}
}

// A read-only layer that changed nothing must not report the user's last commit as its contract change.
func TestReadOnlyLayerDoesNotReportLastCommitAsContractChange(t *testing.T) {
	repoDir := t.TempDir()
	initPipelineGitRepo(t, repoDir)
	if err := os.WriteFile(filepath.Join(repoDir, "CONTRACTS.md"), []byte("# contracts\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitOutputInDir(t, repoDir, "add", "CONTRACTS.md")
	gitOutputInDir(t, repoDir, "commit", "-m", "user edits contract")

	sp := &scriptedProvider{handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
		return "STATUS: DONE\nSUMMARY: plan only", nil
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "plan", Name: "Planner", Role: "planner", Access: config.AccessReadOnly, Path: repoDir, Provider: "scripted"},
	}, sp)
	run, err := eng.StartRun(ws, StartRequest{StartLayer: "plan", Ticket: "plan"})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	final := waitForStatus(t, eng, run.ID, RunDone)
	if le := final.Layers["plan"]; le == nil || le.ContractChanged || len(le.ChangedAPIFiles) > 0 {
		t.Fatalf("read-only layer must not report a contract change, got %+v", le)
	}
}
