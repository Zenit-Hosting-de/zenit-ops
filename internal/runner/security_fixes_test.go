package runner

import (
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

func TestRunnerSecurityBoundedTailBufferAndFallbackTokens(t *testing.T) {
	// Direct unit checks on boundedTailBuffer.
	b := newBoundedTailBuffer(16)
	b.WriteString("hello")
	b.WriteByte('!')
	if b.String() != "hello!" || b.TotalBytes() != 6 {
		t.Fatalf("unexpected small buffer state: got=%q total=%d", b.String(), b.TotalBytes())
	}
	b.WriteString("0123456789abcdef") // exact max
	if b.String() != "0123456789abcdef" || b.TotalBytes() != 22 || cap(b.buf) > 16 {
		t.Fatalf("unexpected exact-max buffer state: got=%q total=%d cap=%d", b.String(), b.TotalBytes(), cap(b.buf))
	}
	b.WriteByte('Z')
	if b.String() != "123456789abcdefZ" || b.TotalBytes() != 23 {
		t.Fatalf("unexpected byte-overflow state: got=%q total=%d", b.String(), b.TotalBytes())
	}

	// Overflow via multi-chunk writes spanning maxJobOutputBufferBytes (64 KiB).
	large := newBoundedTailBuffer(maxJobOutputBufferBytes)
	chunk := strings.Repeat("A", 10*1024)
	var written int64
	for i := 0; i < 20; i++ {
		large.WriteString(chunk)
		written += int64(len(chunk))
	}
	tailMarker := "FINAL-MARKER-12345"
	large.WriteString(tailMarker)
	large.WriteByte('\n')
	written += int64(len(tailMarker) + 1)

	if got := large.String(); len(got) != maxJobOutputBufferBytes || !strings.HasSuffix(got, tailMarker+"\n") {
		t.Fatalf("expected bounded 64 KiB tail ending with marker, got len=%d", len(got))
	}
	if cap(large.buf) > maxJobOutputBufferBytes {
		t.Fatalf("expected backing cap <= %d, got %d", maxJobOutputBufferBytes, cap(large.buf))
	}
	if large.TotalBytes() != written {
		t.Fatalf("expected TotalBytes=%d, got %d", written, large.TotalBytes())
	}

	// End-to-end Runner test verifying output tail cap and total-byte token fallback.
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	r, store, _, _ := newTestRunnerDeps(t, dataDir)
	ws, err := store.AddWorkspace("BoundedWS", wsDir, "Core", "mock")
	if err != nil {
		t.Fatal(err)
	}

	const lines = 250
	lineText := strings.Repeat("x", 1024) // 250 KiB total (> 64 KiB cap)
	const sentinel = "END-OF-STREAM-SENTINEL"
	var totalOutBytes int64
	prov := &mockSubagentProvider{
		id: "mock",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			for i := 0; i < lines; i++ {
				onLine(providers.ParsedLine{EventType: bus.EventChat, Message: lineText})
				totalOutBytes += int64(len(lineText) + 1)
			}
			onLine(providers.ParsedLine{EventType: bus.EventChat, Message: sentinel})
			totalOutBytes += int64(len(sentinel) + 1)
			return nil
		},
	}
	r.registry.Register(prov)

	job, err := r.Enqueue(ws, "mock", "chat", "Run large output", "master")
	if err != nil {
		t.Fatal(err)
	}
	finalJob, ok, err := r.WaitJob(context.Background(), job.ID)
	if err != nil || !ok || finalJob.Status != JobCompleted {
		t.Fatalf("expected completed job, got ok=%v err=%v job=%+v", ok, err, finalJob)
	}
	if len(finalJob.Output) > 32*1024 || !utf8.ValidString(finalJob.Output) || !strings.HasSuffix(finalJob.Output, sentinel) {
		t.Fatalf("unexpected truncated job output: len=%d validUTF8=%v hasSentinel=%v", len(finalJob.Output), utf8.ValidString(finalJob.Output), strings.HasSuffix(finalJob.Output, sentinel))
	}
	expectedIn := (int64(len(finalJob.Prompt)) + 3) / 4
	expectedOut := (totalOutBytes + 3) / 4
	if finalJob.TotalTokens != expectedIn+expectedOut {
		t.Fatalf("expected fallback TotalTokens=%d (in=%d out=%d), got %d", expectedIn+expectedOut, expectedIn, expectedOut, finalJob.TotalTokens)
	}
}

func TestRunnerSecurityMakeLaneKeySymlinks(t *testing.T) {
	realDir := t.TempDir()
	linkParent := t.TempDir()
	linkDir := filepath.Join(linkParent, "alias")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatalf("Symlink: %v", err)
	}

	kReal := makeLaneKey("ws1", realDir)
	kLink := makeLaneKey("ws1", linkDir)
	if kReal != kLink {
		t.Fatalf("expected symlink alias to share lane key: real=%q link=%q", kReal, kLink)
	}

	dataDir := t.TempDir()
	r, _, _, _ := newTestRunnerDeps(t, dataDir)
	if r.getLane("ws1", realDir) != r.getLane("ws1", linkDir) {
		t.Fatal("expected symlink alias to share the exact same workspaceLane")
	}

	missing := filepath.Join(linkParent, "does-not-exist", "..", "fallback")
	wantFallback := "ws1::" + filepath.Clean(missing)
	if got := makeLaneKey("ws1", missing); got != wantFallback {
		t.Fatalf("expected clean fallback %q, got %q", wantFallback, got)
	}
	if makeLaneKey("ws1", "") != "ws1" || makeLaneKey("ws1", ".") != "ws1" {
		t.Fatal("expected empty and dot paths to return workspaceID")
	}
}

func TestRunnerSecurityIDEntropy(t *testing.T) {
	seenJobs := make(map[string]bool)
	seenSubs := make(map[string]bool)
	for i := 0; i < 32; i++ {
		jid := newJobID()
		if !strings.HasPrefix(jid, "job-") || len(jid) != len("job-")+16 {
			t.Fatalf("expected job ID with 8-byte hex entropy (len 20), got %q", jid)
		}
		if _, err := hex.DecodeString(strings.TrimPrefix(jid, "job-")); err != nil {
			t.Fatalf("invalid hex in job ID %q: %v", jid, err)
		}
		if seenJobs[jid] {
			t.Fatalf("duplicate job ID generated: %q", jid)
		}
		seenJobs[jid] = true

		sid := newSubagentRunID()
		if !strings.HasPrefix(sid, "sub-") || len(sid) != len("sub-")+16 {
			t.Fatalf("expected subagent ID with 8-byte hex entropy (len 20), got %q", sid)
		}
		if _, err := hex.DecodeString(strings.TrimPrefix(sid, "sub-")); err != nil {
			t.Fatalf("invalid hex in subagent ID %q: %v", sid, err)
		}
		if seenSubs[sid] {
			t.Fatalf("duplicate subagent ID generated: %q", sid)
		}
		seenSubs[sid] = true
	}
}

func TestReadOnlyEphemeralPathsNarrowed(t *testing.T) {
	sensitive := []string{
		".agent/AGENTS.md",
		".agent/rules/01-policy.md",
		"sub/.agent/hooks.json",
		".claude/settings.json",
		".cursor/rules/default.mdc",
		"bin/zenit-ops",
		"app/bin/run.sh",
		"dist/index.js",
		"frontend/dist/main.js",
		"obj/debug/net8.0/app.dll",
		"node_modules/pkg/index.js",
		"state/../.agent/AGENTS.md",
	}
	for _, p := range sensitive {
		if isEphemeralReadOnlyPath(p) {
			t.Fatalf("expected sensitive path %q NOT to be exempted as ephemeral", p)
		}
	}

	ephemeral := []string{
		"",
		"   ",
		".",
		"state/runtime.json",
		"logs/app.out",
		"work.tmp",
		"debug.log",
		"trace.jsonl",
		"app.pid",
		"old.bak",
		".zenit-graph/index.json",
		".angular/cache/item",
		".cache/data",
		"coverage/lcov.info",
		"testresults/report.xml",
	}
	for _, p := range ephemeral {
		if !isEphemeralReadOnlyPath(p) {
			t.Fatalf("expected ephemeral path %q to remain exempted", p)
		}
	}

	after := map[string]string{
		".agent/AGENTS.md":        "M",
		".claude/settings.json":   "??",
		".cursor/rules.md":        "M",
		"bin/evil":                "??",
		"dist/bundle.js":          "M",
		"state/runtime.json":      "M",
		"logs/debug.log":          "??",
		".zenit-graph/cache.json": "M",
		"work.tmp":                "??",
	}
	violations := diffDirtySnapshots(map[string]string{}, after)
	want := []string{".agent/AGENTS.md", ".claude/settings.json", ".cursor/rules.md", "bin/evil", "dist/bundle.js"}
	if strings.Join(violations, ",") != strings.Join(want, ",") {
		t.Fatalf("unexpected read-only violations: got=%v want=%v", violations, want)
	}
}

func TestSubagentWorktreeGuards(t *testing.T) {
	dataDir := t.TempDir()
	outsideDir := t.TempDir()
	repoDir := t.TempDir()
	initHardeningGitRepo(t, repoDir)

	r, store, _, _ := newTestRunnerDeps(t, dataDir)
	ws, err := store.AddWorkspace("GuardWS", repoDir, "Core", "mock")
	if err != nil {
		t.Fatal(err)
	}

	// 1. Reject leading '-' on Branch across merge strategies and on BaseBranch for cherry-pick.
	r.subagentsMu.Lock()
	r.subagents["dash-branch"] = &SubagentRun{
		ID:            "dash-branch",
		WorkspaceID:   ws.ID,
		RepoPath:      repoDir,
		WorkDir:       repoDir,
		UsingWorktree: true,
		Branch:        "--exec=evil",
		BaseBranch:    "main",
		Status:        JobCompleted,
	}
	r.subagents["dash-base"] = &SubagentRun{
		ID:            "dash-base",
		WorkspaceID:   ws.ID,
		RepoPath:      repoDir,
		WorkDir:       repoDir,
		UsingWorktree: true,
		Branch:        "subagent/ok",
		BaseBranch:    "--upload-pack=evil",
		Status:        JobCompleted,
	}
	r.subagentsMu.Unlock()

	for _, strat := range []string{"merge", "ff-only", "squash", "cherry-pick"} {
		if _, err := r.MergeSubagentWorktree(context.Background(), ws, "dash-branch", strat); err == nil || !strings.Contains(err.Error(), "invalid source branch") {
			t.Fatalf("strategy %s: expected invalid source branch error, got %v", strat, err)
		}
	}
	if _, err := r.MergeSubagentWorktree(context.Background(), ws, "dash-base", "cherry-pick"); err == nil || !strings.Contains(err.Error(), "invalid base branch") {
		t.Fatalf("expected invalid base branch error for cherry-pick, got %v", err)
	}

	// 2. Verify strict containment under <dataDir>/worktrees/subagents/ before os.RemoveAll.
	subagentsRoot := filepath.Join(dataDir, "worktrees", "subagents")
	if err := os.MkdirAll(subagentsRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	validChild := filepath.Join(subagentsRoot, "sub-0123456789abcdef")
	if err := os.MkdirAll(validChild, 0o755); err != nil {
		t.Fatal(err)
	}
	siblingPrefix := filepath.Join(dataDir, "worktrees", "subagents-evil", "sub-1")
	if err := os.MkdirAll(siblingPrefix, 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkEscape := filepath.Join(subagentsRoot, "sub-symlink")
	if err := os.Symlink(outsideDir, symlinkEscape); err != nil {
		t.Fatalf("Symlink: %v", err)
	}

	if !isStrictSubagentWorktreeDir(dataDir, validChild) {
		t.Fatalf("expected %q to be valid subagent worktree dir", validChild)
	}
	invalidTargets := []string{
		"",
		outsideDir,
		subagentsRoot,
		siblingPrefix,
		filepath.Join(subagentsRoot, "..", "other"),
		filepath.Join(subagentsRoot, "..", "..", "victim"),
		symlinkEscape,
	}
	for _, target := range invalidTargets {
		if isStrictSubagentWorktreeDir(dataDir, target) {
			t.Fatalf("expected %q to be rejected by isStrictSubagentWorktreeDir", target)
		}
	}
	if isStrictSubagentWorktreeDir("", validChild) {
		t.Fatal("expected empty dataDir to be rejected")
	}

	cleanupSubagentWorktreeDir(dataDir, "", "", outsideDir)
	if _, err := os.Stat(outsideDir); err != nil {
		t.Fatalf("outsideDir should not be removed: %v", err)
	}
	cleanupSubagentWorktreeDir(dataDir, "", "", siblingPrefix)
	if _, err := os.Stat(siblingPrefix); err != nil {
		t.Fatalf("siblingPrefix should not be removed: %v", err)
	}
	cleanupSubagentWorktreeDir(dataDir, "", "", symlinkEscape)
	if _, err := os.Stat(outsideDir); err != nil {
		t.Fatalf("outsideDir target of symlink should not be removed: %v", err)
	}
	if _, err := os.Lstat(symlinkEscape); err != nil {
		t.Fatalf("symlinkEscape should not be removed when target escapes root: %v", err)
	}
	cleanupSubagentWorktreeDir("", "", "", validChild)
	if _, err := os.Stat(validChild); err != nil {
		t.Fatalf("validChild should not be removed when dataDir is empty: %v", err)
	}
	cleanupSubagentWorktreeDir(dataDir, "", "", validChild)
	if _, err := os.Stat(validChild); !os.IsNotExist(err) {
		t.Fatalf("expected validChild to be removed, stat err=%v", err)
	}

	if got := r.subagentWorktreeBaseDir("../escape"); got != "" {
		t.Fatalf("expected empty base dir for traversal id, got %q", got)
	}
	if got := r.subagentWorktreeBaseDir("a/b"); got != "" {
		t.Fatalf("expected empty base dir for nested id, got %q", got)
	}
}
