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
)

func initTestGitRepoForLive(t *testing.T, dir string) {
	t.Helper()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	run("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("init\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	run("add", "README.md")
	run("commit", "-m", "initial commit")
}

func TestGetLiveSnapshotSkipsSkippedLayersAndFallsBackToHistory(t *testing.T) {
	b := bus.New(t.TempDir())
	eng := &Engine{
		bus:  b,
		runs: make(map[string]*runRuntime),
	}

	// Create two git repos: one dirty skipped repo (should NOT be probed),
	// and one active feature-branch repo with 1 committed change + 1 untracked file.
	skippedDir := t.TempDir()
	initTestGitRepoForLive(t, skippedDir)
	if err := os.WriteFile(filepath.Join(skippedDir, "dirty.txt"), []byte("unrelated local edit\n"), 0o644); err != nil {
		t.Fatalf("write dirty.txt: %v", err)
	}

	daemonDir := t.TempDir()
	initTestGitRepoForLive(t, daemonDir)
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = daemonDir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	runGit("checkout", "-b", "feat/agent-pipe-1-daemon")
	if err := os.WriteFile(filepath.Join(daemonDir, "daemon.go"), []byte("package daemon\n"), 0o644); err != nil {
		t.Fatalf("write daemon.go: %v", err)
	}
	runGit("add", "daemon.go")
	runGit("commit", "-m", "feat(daemon): add daemon.go")
	if err := os.WriteFile(filepath.Join(daemonDir, "HANDOFF.md"), []byte("handoff\n"), 0o644); err != nil {
		t.Fatalf("write HANDOFF.md: %v", err)
	}

	now := time.Now().UTC()
	rt := &runRuntime{
		run: &PipelineRun{
			ID:          "pipe-test-live",
			WorkspaceID: "ws-1",
			Status:      RunDone,
			LayerOrder:  []string{"steuerer", "daemon", "frontend"},
			Layers: map[string]*LayerExecution{
				"steuerer": {
					LayerID:  "steuerer",
					Role:     "orchestrator",
					Access:   "read-only",
					Status:   StateIdle,
					RepoPath: skippedDir,
				},
				"daemon": {
					LayerID:       "daemon",
					LayerName:     "Zenit Daemon (zenitd)",
					Role:          "service",
					Access:        "worktree-write",
					Status:        StateDone,
					Branch:        "feat/agent-pipe-1-daemon",
					BaseBranch:    "main",
					WorkDir:       daemonDir,
					UsingWorktree: true,
				},
				"frontend": {
					LayerID:  "frontend",
					Role:     "frontend",
					Access:   "worktree-write",
					Status:   StateSkipped,
					RepoPath: skippedDir,
				},
			},
			History: []TransitionRecord{
				{LayerID: "daemon", State: StateRunning, Message: "Daemon gestartet", Timestamp: now.Add(-10 * time.Second)},
				{LayerID: "daemon", State: StateDone, Message: "Daemon abgeschlossen", Timestamp: now},
			},
			CreatedAt:  now.Add(-20 * time.Second),
			FinishedAt: now,
		},
		layerConfigs: map[string]config.LayerConfig{
			"steuerer": {ID: "steuerer", Role: "orchestrator", Access: "read-only"},
			"daemon":   {ID: "daemon", Role: "service", Access: "worktree-write"},
			"frontend": {ID: "frontend", Role: "frontend", Access: "worktree-write"},
		},
	}
	eng.runs[rt.run.ID] = rt

	snap, err := eng.GetLiveSnapshot("ws-1", "pipe-test-live")
	if err != nil {
		t.Fatalf("GetLiveSnapshot: %v", err)
	}

	// 1. Skipped frontend layer must NOT report unrelated dirty files from its main repo.
	var daemonSnap, frontendSnap *LiveLayerSnapshot
	for i := range snap.Layers {
		switch snap.Layers[i].LayerID {
		case "daemon":
			daemonSnap = &snap.Layers[i]
		case "frontend":
			frontendSnap = &snap.Layers[i]
		}
	}
	if frontendSnap == nil {
		t.Fatalf("expected frontend layer in snapshot")
	}
	if len(frontendSnap.ChangedFiles) != 0 || len(frontendSnap.RecentCommits) != 0 {
		t.Fatalf("skipped layer should not be probed; got files=%v commits=%v", frontendSnap.ChangedFiles, frontendSnap.RecentCommits)
	}

	// 2. Daemon layer must report BOTH the committed daemon.go and untracked HANDOFF.md,
	//    and only the 1 commit ahead of main (not the initial commit).
	if daemonSnap == nil {
		t.Fatalf("expected daemon layer in snapshot")
	}
	if len(daemonSnap.ChangedFiles) != 2 {
		t.Fatalf("expected 2 changed files (HANDOFF.md + daemon.go), got %d: %+v", len(daemonSnap.ChangedFiles), daemonSnap.ChangedFiles)
	}
	if len(daemonSnap.RecentCommits) != 1 || !strings.Contains(daemonSnap.RecentCommits[0], "add daemon.go") {
		t.Fatalf("expected 1 commit ahead of main, got %v", daemonSnap.RecentCommits)
	}

	// 3. Fallback events from run.History when EventBus has 0 events for this run.
	if len(snap.RecentEvents) != 2 {
		t.Fatalf("expected 2 fallback history events, got %d", len(snap.RecentEvents))
	}

	// 4. ReviewRunWithOptions(statOnly=true) annotates untracked file in DiffStat.
	rev, err := eng.ReviewRunWithOptions(context.Background(), "ws-1", "pipe-test-live", true, "daemon")
	if err != nil {
		t.Fatalf("ReviewRunWithOptions: %v", err)
	}
	if len(rev.Layers) != 1 {
		t.Fatalf("expected 1 review layer, got %d", len(rev.Layers))
	}
	if !strings.Contains(rev.Layers[0].DiffStat, "untracked: HANDOFF.md") {
		t.Fatalf("expected DiffStat to annotate untracked HANDOFF.md, got %q", rev.Layers[0].DiffStat)
	}
}
