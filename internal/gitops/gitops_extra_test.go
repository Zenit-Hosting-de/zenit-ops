package gitops

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// --- LimitedBuffer & UTF-8 truncation ---

func TestLimitedBuffer_EdgeCases(t *testing.T) {
	defBuf := NewLimitedBuffer(0)
	if defBuf.limit != DefaultMaxGitOutputBytes {
		t.Fatalf("NewLimitedBuffer(0) limit=%d, want %d", defBuf.limit, DefaultMaxGitOutputBytes)
	}
	negBuf := NewLimitedBuffer(-10)
	if negBuf.limit != DefaultMaxGitOutputBytes {
		t.Fatalf("NewLimitedBuffer(-10) limit=%d, want %d", negBuf.limit, DefaultMaxGitOutputBytes)
	}

	lb := NewLimitedBuffer(8)
	if n, err := lb.Write(nil); err != nil || n != 0 || lb.Truncated() || lb.Len() != 0 {
		t.Fatalf("empty Write(nil): n=%d err=%v truncated=%v len=%d", n, err, lb.Truncated(), lb.Len())
	}
	if n, err := lb.Write([]byte{}); err != nil || n != 0 || lb.Truncated() {
		t.Fatalf("empty Write([]byte{}): n=%d err=%v truncated=%v", n, err, lb.Truncated())
	}

	// Exact fit should NOT mark truncated.
	if n, err := lb.Write([]byte("abcd")); err != nil || n != 4 || lb.Truncated() {
		t.Fatalf("Write 1 failed: n=%d err=%v truncated=%v", n, err, lb.Truncated())
	}
	if n, err := lb.Write([]byte("efgh")); err != nil || n != 4 || lb.Truncated() {
		t.Fatalf("exact fit Write 2 should not truncate: n=%d err=%v truncated=%v", n, err, lb.Truncated())
	}
	if lb.String() != "abcdefgh" || string(lb.Bytes()) != "abcdefgh" || lb.Len() != 8 {
		t.Fatalf("unexpected exact-fit state: %q len=%d", lb.String(), lb.Len())
	}

	// Overflow when remaining == 0 discards silently and flags truncated.
	if n, err := lb.Write([]byte("xyz")); err != nil || n != 3 || !lb.Truncated() {
		t.Fatalf("overflow Write failed: n=%d err=%v truncated=%v", n, err, lb.Truncated())
	}
	if lb.String() != "abcdefgh" || lb.Len() != 8 {
		t.Fatalf("overflow mutated captured buffer: %q len=%d", lb.String(), lb.Len())
	}

	// Partial fit across boundary captures remaining bytes and flags truncated.
	lb2 := NewLimitedBuffer(6)
	_, _ = lb2.Write([]byte("12"))
	if n, err := lb2.Write([]byte("345678")); err != nil || n != 6 || !lb2.Truncated() {
		t.Fatalf("partial overflow Write failed: n=%d err=%v truncated=%v", n, err, lb2.Truncated())
	}
	if lb2.String() != "123456" || lb2.Len() != 6 {
		t.Fatalf("partial overflow buffer=%q len=%d, want 123456 (6)", lb2.String(), lb2.Len())
	}
}

func TestTruncateUTF8Helpers_AndRunResultCombined(t *testing.T) {
	if got := TruncateUTF8("abc", 0); got != "" {
		t.Fatalf("TruncateUTF8(0) = %q", got)
	}
	if got := TruncateUTF8("abc", 10); got != "abc" {
		t.Fatalf("TruncateUTF8(10) = %q", got)
	}
	// Invalid UTF-8 trailing sequence trimmed cleanly.
	if got := TruncateUTF8("ab\xff\xfe", 3); got != "ab" {
		t.Fatalf("TruncateUTF8 invalid bytes = %q, want %q", got, "ab")
	}

	if got := TruncateUTF8WithSuffix("hello", 0, "..."); got != "hello" {
		t.Fatalf("TruncateUTF8WithSuffix(0) = %q", got)
	}
	if got := TruncateUTF8WithSuffix("hello", 5, "..."); got != "hello" {
		t.Fatalf("TruncateUTF8WithSuffix(exact) = %q", got)
	}
	if got := TruncateUTF8WithSuffix("hello world", 4, "...longer-suffix"); got != "hell" {
		t.Fatalf("TruncateUTF8WithSuffix(suffix >= max) = %q, want %q", got, "hell")
	}
	if got := TruncateUTF8WithSuffix("äöüß🚀", 7, "..."); len(got) > 7 || !utf8.ValidString(got) || !strings.HasSuffix(got, "...") {
		t.Fatalf("TruncateUTF8WithSuffix(multibyte) = %q", got)
	}

	if got := TruncateUTF8Tail("abc", 0); got != "" {
		t.Fatalf("TruncateUTF8Tail(0) = %q", got)
	}
	if got := TruncateUTF8Tail("", 5); got != "" {
		t.Fatalf("TruncateUTF8Tail(empty) = %q", got)
	}
	if got := TruncateUTF8Tail("ab\xffcd", 10); got != "abcd" {
		t.Fatalf("TruncateUTF8Tail(invalid within limit) = %q, want %q", got, "abcd")
	}
	if got := TruncateUTF8Tail("prefix\xffxyz", 4); !utf8.ValidString(got) || !strings.HasSuffix(got, "xyz") {
		t.Fatalf("TruncateUTF8Tail(invalid cut start) = %q", got)
	}

	cases := []struct {
		res  RunResult
		want string
	}{
		{RunResult{Stdout: "  out \n", Stderr: " err "}, "out\nerr"},
		{RunResult{Stdout: "  out \n"}, "out"},
		{RunResult{Stderr: " err\n"}, "err"},
		{RunResult{}, ""},
	}
	for _, tc := range cases {
		if got := tc.res.Combined(); got != tc.want {
			t.Fatalf("Combined(%+v) = %q, want %q", tc.res, got, tc.want)
		}
	}
}

// --- SanitizeURL & redaction ---

func TestSanitizeURL_Comprehensive(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"whitespace", "   \t\n ", ""},
		{"https user pass", "https://oauth2:ghp_secret@github.com/org/repo.git", "https://github.com/org/repo.git"},
		{"http token only", "  http://secret-token@git.internal:8080/a/b.git?x=1#f  ", "http://git.internal:8080/a/b.git?x=1#f"},
		{"https uppercase scheme", "HTTPS://user:pass@example.com/repo.git", "https://example.com/repo.git"},
		{"https without creds", "https://github.com/org/repo.git", "https://github.com/org/repo.git"},
		{"ssh user and pass keeps user", "ssh://deploy:s3cr3t@git.example.com:2222/org/repo.git", "ssh://deploy@git.example.com:2222/org/repo.git"},
		{"ssh empty user with pass strips userinfo", "ssh://:s3cr3t@git.example.com/org/repo.git", "ssh://git.example.com/org/repo.git"},
		{"ssh user without pass unchanged", "ssh://git@github.com/org/repo.git", "ssh://git@github.com/org/repo.git"},
		{"git user and pass keeps user", "git://reader:pw@git.example.com/repo.git", "git://reader@git.example.com/repo.git"},
		{"git without creds unchanged", "git://git.example.com/repo.git", "git://git.example.com/repo.git"},
		{"unsupported scheme unchanged", "file:///tmp/my-repo.git", "file:///tmp/my-repo.git"},
		{"ftp scheme unchanged", "ftp://user:pass@files.example.com/repo", "ftp://user:pass@files.example.com/repo"},
		{"malformed url with scheme marker", "https://[::1", "https://[::1"},
		{"scp with embedded pass", "git:myPass123@github.com:org/repo.git", "git@github.com:org/repo.git"},
		{"scp without pass unchanged", "git@github.com:org/repo.git", "git@github.com:org/repo.git"},
		{"local path with colon and at unchanged", "/home/user:1/foo@bar", "/home/user:1/foo@bar"},
		{"windows path with backslash before at", `C:\user:1\foo@bar`, `C:\user:1\foo@bar`},
		{"plain local path", "/srv/repos/zenit-ops", "/srv/repos/zenit-ops"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SanitizeURL(tc.in); got != tc.want {
				t.Fatalf("SanitizeURL(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestSanitizeGitArgRedactSecretsAndEnv(t *testing.T) {
	if got := safeGitSubcmd(nil); got != "" {
		t.Fatalf("safeGitSubcmd(nil) = %q", got)
	}
	if got := sanitizeGitArg("", nil); got != "" {
		t.Fatalf("sanitizeGitArg('') = %q", got)
	}

	tok := "tok_xyz_123"
	b64OAuth := base64.StdEncoding.EncodeToString([]byte("oauth2:" + tok))
	b64XAccess := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + tok))

	args := []string{
		"remote.origin.password=hunter2",
		"api.token=abc",
		"app.secret=shh",
		"Authorization=Bearer raw",
		"url.base=git:scpPass@github.com:org/repo.git",
		"deploy:scpPass2@gitlab.com:org/repo.git",
		"msg with embedded https://u:embPass@example.com/r.git inside",
		"Authorization: Bearer " + tok,
		"hdr=" + b64OAuth + " " + b64XAccess,
	}
	got := safeGitSubcmd(args, "  ", tok)
	for _, secret := range []string{"hunter2", "shh", "scpPass", "scpPass2", "embPass", tok, b64OAuth, b64XAccess} {
		if strings.Contains(got, secret) {
			t.Fatalf("safeGitSubcmd leaked %q in %q", secret, got)
		}
	}
	if !strings.Contains(got, "git@github.com:org/repo.git") || !strings.Contains(got, "deploy@gitlab.com:org/repo.git") {
		t.Fatalf("expected SCP user preserved in %q", got)
	}
	if !strings.Contains(got, "https://example.com/r.git") {
		t.Fatalf("expected embedded URL sanitized in %q", got)
	}

	if got := redactSecrets("", []string{"x"}); got != "" {
		t.Fatalf("redactSecrets empty text = %q", got)
	}
	if got := redactSecrets("hello", nil); got != "hello" {
		t.Fatalf("redactSecrets nil secrets = %q", got)
	}

	if got := ensureSSHBatchMode(""); got != "ssh -o BatchMode=yes" {
		t.Fatalf("ensureSSHBatchMode('') = %q", got)
	}
	if got := ensureSSHBatchMode("ssh -o BatchMode=YES -p 2222"); got != "ssh -o BatchMode=YES -p 2222" {
		t.Fatalf("ensureSSHBatchMode existing = %q", got)
	}

	// buildGitEnv ignores malformed entries and strips inherited GIT_CONFIG_* from extraEnv too.
	env := buildGitEnv(
		[]string{"INVALID_NO_EQ", "=emptykey", "KEEP=1", "GIT_CONFIG_COUNT=9"},
		[]string{"NOEQ2", "=empty2", "GIT_CONFIG_KEY_0=bad", "CUSTOM=ok"},
		[]GitConfigKV{{Key: "core.autocrlf", Value: "false"}},
	)
	m := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		m[k] = v
	}
	if m["KEEP"] != "1" || m["CUSTOM"] != "ok" || m["GIT_CONFIG_COUNT"] != "1" || m["GIT_CONFIG_KEY_0"] != "core.autocrlf" || m["GIT_SSH_COMMAND"] != "ssh -o BatchMode=yes" {
		t.Fatalf("unexpected buildGitEnv map: %+v", m)
	}
}

func TestLockRepoCanonicalizeAndRunGitEdgeCases(t *testing.T) {
	// nil ctx & empty path
	ctx, unlock := LockRepo(nil, "") //nolint:staticcheck // intentionally testing nil context guard
	unlock()
	if ctx == nil {
		t.Fatal("expected non-nil context from LockRepo(nil, '')")
	}

	// Re-entrant LockRepo on the same call chain must not deadlock.
	dir := t.TempDir()
	ctx, unlock1 := LockRepo(context.Background(), dir)
	ctx2, unlock2 := LockRepo(ctx, dir)
	unlock2()
	unlock1()
	if ctx2 == nil {
		t.Fatal("expected non-nil nested context")
	}

	// canonicalizePath walks up when leaf directories do not exist yet.
	missingLeaf := filepath.Join(dir, "does-not-exist", "nested", "leaf")
	canon := canonicalizePath(missingLeaf)
	if !strings.HasSuffix(canon, filepath.Join("does-not-exist", "nested", "leaf")) {
		t.Fatalf("unexpected canonicalizePath(%q) = %q", missingLeaf, canon)
	}

	// probeGitCommonDir on non-dir returns "".
	if got := probeGitCommonDir(context.Background(), filepath.Join(dir, "missing")); got != "" {
		t.Fatalf("expected empty common dir for missing path, got %q", got)
	}

	// RunGit with nil ctx, MaxOutputBytes truncation, and timeout.
	repo := chgTestInitRepo(t, true)
	res, err := RunGit(nil, RunOptions{ //nolint:staticcheck // intentionally testing nil context guard
		Dir:            repo,
		MaxOutputBytes: 4,
	}, "log", "-1", "--pretty=%H")
	if err != nil {
		t.Fatalf("RunGit failed: %v", err)
	}
	if !res.StdoutTruncated || len(res.Stdout) != 4 {
		t.Fatalf("expected truncated 4-byte stdout, got %+v", res)
	}

	// Timeout error path.
	shortCtx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	_, err = RunGit(shortCtx, RunOptions{Dir: repo, Timeout: 10 * time.Millisecond}, "status")
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded error, got %v", err)
	}

	// LockRepo against a linked worktree (.git file path).
	wtBase := t.TempDir()
	wt, err := EnsureWorktree(context.Background(), repo, wtBase, "feat/lock-", "wt1")
	if err != nil {
		t.Fatalf("EnsureWorktree: %v", err)
	}
	wtKey := resolveRepoLockKey(context.Background(), wt.WorktreeRoot)
	repoKey := resolveRepoLockKey(context.Background(), repo)
	if wtKey == "" || wtKey != repoKey {
		t.Fatalf("expected worktree and repo lock keys to match: wt=%q repo=%q", wtKey, repoKey)
	}
}

// --- Porcelain v2 parsing edge cases ---

func TestParsePorcelainV2Z_EdgeCases(t *testing.T) {
	// Empty input returns initialized non-nil slices.
	empty := parsePorcelainV2Z("")
	if empty.Staged == nil || empty.Unstaged == nil || empty.Untracked == nil || empty.Conflicted == nil || empty.Files == nil {
		t.Fatalf("expected all slices non-nil on empty input: %+v", empty)
	}

	// Short OID, unborn, upstream, ahead/behind, malformed records, rename edge cases, ignored, unknown.
	raw := strings.Join([]string{
		"",
		"# branch.oid (initial)",
		"# branch.head main",
		"# branch.upstream origin/main",
		"# branch.ab +3 -5",
		"# branch.ab +bad -also",
		"# branch.ab +9",
		"1",                                   // malformed 1
		"1 M 0000 0000 0000 0000 0000 0000 a", // len(xy) < 2
		"1 M. N... 100644 100644 100644 aaa bbb staged.txt",
		"1 .M N... 100644 100644 100644 aaa bbb unstaged.txt",
		"1 MM N... 100644 100644 100644 aaa bbb both.txt",
		"2", // malformed 2
		"2 R. N... 100644 100644 100644 aaa bbb R100 new name.txt", "old name.txt",
		"2 R. N... 100644 100644 100644 aaa bbb R100 empty-orig.txt", "",
		"2 .R N... 100644 100644 100644 aaa bbb R100 unstaged-rename.txt", "src-unstaged.txt",
		"u", // malformed u
		"u UU N... 100644 100644 100644 100644 aaa bbb ccc conflict äöü.txt",
		"? untracked mit leerzeichen.txt",
		"! ignored.log",
		"z unknown record",
		"2 RM N... 100644 100644 100644 aaa bbb R090 no-trailing-token.txt", // last token, no origPath follows
	}, "\x00")

	parsed := parsePorcelainV2Z(raw)
	if !parsed.Unborn || parsed.HeadOID != "" || parsed.HeadShort != "" {
		t.Fatalf("expected unborn header, got %+v", parsed)
	}
	if parsed.Branch != "main" || parsed.Upstream != "origin/main" || parsed.Ahead != 3 || parsed.Behind != 5 {
		t.Fatalf("unexpected branch header: branch=%q up=%q +%d -%d", parsed.Branch, parsed.Upstream, parsed.Ahead, parsed.Behind)
	}
	if len(parsed.Staged) != 5 || len(parsed.Unstaged) != 4 || len(parsed.Conflicted) != 1 || len(parsed.Untracked) != 1 {
		t.Fatalf("unexpected counts: staged=%d unstaged=%d conflicted=%d untracked=%d",
			len(parsed.Staged), len(parsed.Unstaged), len(parsed.Conflicted), len(parsed.Untracked))
	}
	if len(parsed.Files) != 9 {
		t.Fatalf("expected 9 total files, got %d: %+v", len(parsed.Files), parsed.Files)
	}

	// Verify rename short lines both with and without origPath.
	joined := strings.Join(parsed.ShortLines, "\n")
	if !strings.Contains(joined, "R  old name.txt -> new name.txt") {
		t.Fatalf("missing rename short line in %q", joined)
	}
	if !strings.Contains(joined, "R  empty-orig.txt") {
		t.Fatalf("missing empty-orig short line in %q", joined)
	}
	if !strings.Contains(joined, "RM no-trailing-token.txt") {
		t.Fatalf("missing trailing-token rename short line in %q", joined)
	}
	if strings.Contains(joined, "ignored.log") || strings.Contains(joined, "unknown record") {
		t.Fatalf("ignored/unknown record leaked into ShortLines: %q", joined)
	}

	// Short OID (< 7 chars) and detached head.
	shortParsed := parsePorcelainV2Z("# branch.oid abc12\x00# branch.head (detached)\x00")
	if shortParsed.HeadOID != "abc12" || shortParsed.HeadShort != "abc12" || !shortParsed.Detached || shortParsed.Branch != "HEAD" {
		t.Fatalf("unexpected short/detached header: %+v", shortParsed)
	}

	// Full OID (>= 7 chars).
	fullOID := "0123456789abcdef0123456789abcdef01234567"
	fullParsed := parsePorcelainV2Z("# branch.oid " + fullOID + "\x00")
	if fullParsed.HeadOID != fullOID || fullParsed.HeadShort != "0123456" {
		t.Fatalf("unexpected full OID header: %+v", fullParsed)
	}
	if normalizeV2XY('.') != " " || normalizeV2XY('M') != "M" {
		t.Fatal("unexpected normalizeV2XY behavior")
	}
}

// --- Path, ref, and parser validation ---

func TestPathAndRefValidation_EdgeCases(t *testing.T) {
	repo := t.TempDir()

	// chgValidateRelPath
	for _, bad := range []string{
		"", "   ", "a\x00b", "-flag", "/abs/path", `\abs\path`,
		"../out", "a/../../out", `a\..\b`, ".git", ".git/config", "sub/.git/HEAD",
		".", "./", "./-flag",
	} {
		if _, err := chgValidateRelPath(repo, bad); err == nil {
			t.Fatalf("chgValidateRelPath(%q) expected error", bad)
		}
	}
	if _, err := chgValidateRelPath("  ", "file.txt"); err == nil {
		t.Fatal("chgValidateRelPath empty repoPath expected error")
	}
	if got, err := chgValidateRelPath(repo, `dir\sub\file.txt`); err != nil || got != "dir/sub/file.txt" {
		t.Fatalf("chgValidateRelPath valid = (%q, %v)", got, err)
	}

	// chgSafeAbsPath symlink escape vs safe internal symlink.
	outside := t.TempDir()
	escLink := filepath.Join(repo, "escape")
	if err := os.Symlink(outside, escLink); err != nil {
		t.Fatal(err)
	}
	if _, _, err := chgSafeAbsPath(repo, "escape/file.txt"); err == nil {
		t.Fatal("chgSafeAbsPath should block symlink escaping repo root")
	}
	realSub := filepath.Join(repo, "real")
	if err := os.MkdirAll(realSub, 0o755); err != nil {
		t.Fatal(err)
	}
	safeLink := filepath.Join(repo, "safe-link")
	if err := os.Symlink(realSub, safeLink); err != nil {
		t.Fatal(err)
	}
	if rel, _, err := chgSafeAbsPath(repo, "safe-link/new/file.txt"); err != nil || rel != "safe-link/new/file.txt" {
		t.Fatalf("chgSafeAbsPath internal symlink failed: (%q, %v)", rel, err)
	}

	// chgValidateFolderName / chgValidateBranchName / chgGitignoreTemplate / chgExpandHomeDir / chgNormalizePatch
	for _, bad := range []string{"", ".", "..", "-x", "a\x00b", "a/b", `a\b`, "a..b"} {
		if err := chgValidateFolderName(bad); err == nil {
			t.Fatalf("chgValidateFolderName(%q) expected error", bad)
		}
	}
	if err := chgValidateFolderName("valid-repo_1"); err != nil {
		t.Fatalf("chgValidateFolderName valid: %v", err)
	}
	for _, bad := range []string{"", "-x", "/a", "a/", "a.", "a b", "a~1", "a..b", "a@{0}"} {
		if err := chgValidateBranchName(bad); err == nil {
			t.Fatalf("chgValidateBranchName(%q) expected error", bad)
		}
	}
	if err := chgValidateBranchName("feat/ok-1"); err != nil {
		t.Fatalf("chgValidateBranchName valid: %v", err)
	}
	for _, kind := range []string{"", "node", "GO", " Python ", "generic"} {
		content, has, err := chgGitignoreTemplate(kind)
		if err != nil {
			t.Fatalf("chgGitignoreTemplate(%q) err=%v", kind, err)
		}
		if kind == "" && has {
			t.Fatal("expected has=false for empty gitignore kind")
		}
		if kind != "" && (!has || content == "") {
			t.Fatalf("expected non-empty template for %q", kind)
		}
	}
	if _, _, err := chgGitignoreTemplate("unknown"); err == nil {
		t.Fatal("expected error for unknown gitignore template")
	}

	if _, err := chgExpandHomeDir("  "); err == nil {
		t.Fatal("expected error for empty parentDir")
	}
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	if got, err := chgExpandHomeDir("~"); err != nil || got != fakeHome {
		t.Fatalf("chgExpandHomeDir('~') = (%q, %v), want %q", got, err, fakeHome)
	}

	if _, err := chgNormalizePatch("   "); err == nil {
		t.Fatal("chgNormalizePatch empty expected error")
	}
	if _, err := chgNormalizePatch("a\x00b"); err == nil {
		t.Fatal("chgNormalizePatch NUL expected error")
	}
	if got, err := chgNormalizePatch("line"); err != nil || got != "line\n" {
		t.Fatalf("chgNormalizePatch append newline = (%q, %v)", got, err)
	}

	// hbValidate* helpers
	if _, err := hbValidateRepoPath(""); err == nil {
		t.Fatal("hbValidateRepoPath empty expected error")
	}
	if _, err := hbValidateRepoPath("a\x00b"); err == nil {
		t.Fatal("hbValidateRepoPath NUL expected error")
	}
	if got, err := hbValidateSHA("deadBEEF1234"); err != nil || got != "deadBEEF1234" {
		t.Fatalf("hbValidateSHA valid = (%q, %v)", got, err)
	}
	longStr := strings.Repeat("a", 257)
	for _, bad := range []string{"", longStr, "-a", ".a", "/a", "a.", "a/", "a.lock", "@", "a..b", "a//b", "a@{0}", "a/.b", "a b", "a\tb", "a\nb", "a~1"} {
		if _, err := hbValidateBranchName(bad, "branch"); err == nil {
			t.Fatalf("hbValidateBranchName(%q) expected error", bad)
		}
	}
	for _, bad := range []string{"", longStr, "-a", "a..b", "a@{0}", "a b", "a;b", "a?b"} {
		if _, err := hbValidateRevision(bad); err == nil {
			t.Fatalf("hbValidateRevision(%q) expected error", bad)
		}
	}
	if got, err := hbValidateRevision("HEAD~2"); err != nil || got != "HEAD~2" {
		t.Fatalf("hbValidateRevision valid = (%q, %v)", got, err)
	}
	for _, bad := range []string{"", longStr, "-a", ".a", "/a", "~a", "^a", "a.", "a/", "a.lock", "a..b", "a//b", "a/.b", "a@{0}", "a b", "a:b", "a$b"} {
		if _, err := hbValidateCommitRef(bad); err == nil {
			t.Fatalf("hbValidateCommitRef(%q) expected error", bad)
		}
	}
	if got, err := hbValidateLogRevSpec(""); err != nil || got != "" {
		t.Fatalf("hbValidateLogRevSpec('') = (%q, %v)", got, err)
	}
	if got, err := hbValidateLogRevSpec("main...feature"); err != nil || got != "main...feature" {
		t.Fatalf("hbValidateLogRevSpec('main...feature') = (%q, %v)", got, err)
	}
	for _, bad := range []string{longStr, "-x", "a:b", "a..b..c", "a..", "..b", "-a..b", "a..-b"} {
		if _, err := hbValidateLogRevSpec(bad); err == nil {
			t.Fatalf("hbValidateLogRevSpec(%q) expected error", bad)
		}
	}
	if got, err := hbValidateFilterArg("  hello world ", "query"); err != nil || got != "hello world" {
		t.Fatalf("hbValidateFilterArg valid = (%q, %v)", got, err)
	}
	if _, err := hbValidateFilterArg("bad\x01ctrl", "query"); err == nil {
		t.Fatal("hbValidateFilterArg ctrl expected error")
	}
	for _, bad := range []string{"-f", ":(top)x", "a\x01b", "/abs/file", "../out"} {
		if _, err := hbValidateFilePath(bad); err == nil {
			t.Fatalf("hbValidateFilePath(%q) expected error", bad)
		}
	}
	if got, err := hbValidateFilePath("dir/my file.txt"); err != nil || got != "dir/my file.txt" {
		t.Fatalf("hbValidateFilePath valid = (%q, %v)", got, err)
	}
	if got, err := hbValidateRemoteURL("/srv/bare/repo.git"); err != nil || got != "/srv/bare/repo.git" {
		t.Fatalf("hbValidateRemoteURL local abs = (%q, %v)", got, err)
	}
	if got, err := hbValidateRemoteURL("file:///tmp/repo.git"); err != nil || got != "file:///tmp/repo.git" {
		t.Fatalf("hbValidateRemoteURL file:// = (%q, %v)", got, err)
	}
	if got, err := hbValidateRemoteURL("git@github.com:org/repo.git"); err != nil || got != "git@github.com:org/repo.git" {
		t.Fatalf("hbValidateRemoteURL scp = (%q, %v)", got, err)
	}
	for _, bad := range []string{
		strings.Repeat("a", 2049),
		"git@github.com:-evil/repo.git",
		"https://",
		"file://",
		"http://[::1",
	} {
		if _, err := hbValidateRemoteURL(bad); err == nil {
			t.Fatalf("hbValidateRemoteURL(%q) expected error", bad)
		}
	}
}

func TestLegacyPorcelainAndHBParserHelpers(t *testing.T) {
	// chgParseBranchHeader
	hdrCases := map[string]string{
		"":                       "",
		"No commits yet on main": "main",
		"Initial commit on dev":  "dev",
		"HEAD (no branch)":       "HEAD",
		"HEAD":                   "HEAD",
		"main...origin/main":     "main",
		"feature [ahead 2]":      "feature",
		"plain":                  "plain",
	}
	for in, want := range hdrCases {
		if got := chgParseBranchHeader(in); got != want {
			t.Fatalf("chgParseBranchHeader(%q) = %q, want %q", in, got, want)
		}
	}

	// chgParsePorcelainStatus edge lines (ignored, malformed, unsplit rename)
	st := WorkingTreeStatus{Staged: []FileChange{}, Unstaged: []FileChange{}, Untracked: []FileChange{}, Conflicted: []FileChange{}, Files: []FileChange{}}
	branch := chgParsePorcelainStatus("## dev\r\n\r\n!! ignored.txt\nxx\nMMxbad\nR  only-one.txt\n", &st)
	if branch != "dev" || len(st.Staged) != 1 || st.Staged[0].Path != "only-one.txt" {
		t.Fatalf("unexpected legacy porcelain parse: branch=%q staged=%+v", branch, st.Staged)
	}

	// chgSplitRenamePaths & chgFindClosingQuote & chgUnquoteGitPath
	if _, _, ok := chgSplitRenamePaths(`"unterminated`); ok {
		t.Fatal("expected false for unterminated quoted rename")
	}
	if _, _, ok := chgSplitRenamePaths("no-arrow"); ok {
		t.Fatal("expected false for rename without arrow")
	}
	if l, r, ok := chgSplitRenamePaths("a.txt -> b.txt"); !ok || l != "a.txt" || r != "b.txt" {
		t.Fatalf("unexpected unquoted rename split: %q %q %v", l, r, ok)
	}
	quotedAll := `"\a\b\f\n\r\t\v\\\"\303\251\x"`
	wantUnquoted := "\a\b\f\n\r\t\v\\\"éx"
	if got := chgUnquoteGitPath(quotedAll); got != wantUnquoted {
		t.Fatalf("chgUnquoteGitPath(%q) = %q, want %q", quotedAll, got, wantUnquoted)
	}
	if got := chgUnquoteGitPath("plain.txt"); got != "plain.txt" {
		t.Fatalf("chgUnquoteGitPath plain = %q", got)
	}

	// hbParseCommitRecords, hbParseNameStatusZ, hbParseNumstatZ
	if got := hbParseCommitRecords("   "); len(got) != 0 {
		t.Fatalf("expected empty commit records, got %+v", got)
	}
	if got := hbParseCommitRecords("\x1e\x1eshort\x1fonly"); len(got) != 0 {
		t.Fatalf("expected short commit record skipped, got %+v", got)
	}
	if got := hbParseNameStatusZ(""); len(got) != 0 {
		t.Fatalf("expected empty name-status, got %+v", got)
	}
	ns := hbParseNameStatusZ("\n\x00C100\x00src.go\x00dst.go\x00M\x00mod.go\x00TRAILING")
	if len(ns) != 2 || ns[0].Status != "C" || ns[0].OldPath != "src.go" || ns[0].Path != "dst.go" || ns[1].Path != "mod.go" {
		t.Fatalf("unexpected hbParseNameStatusZ: %+v", ns)
	}
	if got := hbParseNumstatZ(""); len(got) != 0 {
		t.Fatalf("expected empty numstat, got %+v", got)
	}
	num := hbParseNumstatZ("\n\x00badline\x003\t1\t\x00old.go\x00new.go\x00-\t-\tbin.dat\x00")
	if num["new.go"].add != 3 || num["new.go"].del != 1 || !num["bin.dat"].binary {
		t.Fatalf("unexpected hbParseNumstatZ: %+v", num)
	}

	// hbParseStashLine
	if _, ok := hbParseStashLine("bad"); ok {
		t.Fatal("expected false for short stash line")
	}
	if _, ok := hbParseStashLine("HEAD\x1f2026-01-01\x1fmsg"); ok {
		t.Fatal("expected false for non-stash ref")
	}
	if e, ok := hbParseStashLine("stash@{2}\x1f2026-01-01\x1fOn feat: my note"); !ok || e.Index != 2 || e.Branch != "feat" || e.Message != "my note" {
		t.Fatalf("unexpected 'On ' stash parse: %+v ok=%v", e, ok)
	}
	if e, ok := hbParseStashLine("stash@{0}\x1f2026-01-01\x1fcustom msg"); !ok || e.Branch != "" || e.Message != "custom msg" {
		t.Fatalf("unexpected custom stash parse: %+v ok=%v", e, ok)
	}

	// hbParseSubmoduleLine edge cases
	for _, bad := range []string{"", " ", " a", " abc ", " abc  "} {
		if _, ok := hbParseSubmoduleLine(bad); ok {
			t.Fatalf("hbParseSubmoduleLine(%q) expected false", bad)
		}
	}

	// hbParseBlameLinePorcelain edge cases (empty, invalid header, short SHA, CRLF)
	if got := hbParseBlameLinePorcelain("", 10); len(got) != 0 {
		t.Fatalf("expected empty blame, got %+v", got)
	}
	blameRaw := "not-a-sha 1 1\n" +
		"deadbeef 1 1 1\n" +
		"author Alice\n" +
		"author-mail <alice@example.com>\n" +
		"author-time 1700000000\n" +
		"summary init\r\n" +
		"\thello\r\n"
	blame := hbParseBlameLinePorcelain(blameRaw, 10)
	if len(blame) != 1 || blame[0].Short != "deadbee" || blame[0].Author != "Alice" || blame[0].Email != "alice@example.com" || blame[0].Summary != "init" || blame[0].Content != "hello" || blame[0].Date == "" {
		t.Fatalf("unexpected blame parse: %+v", blame)
	}

	// sanitizeBranchSuffix
	if got := sanitizeBranchSuffix("  !!!  "); got != "session" {
		t.Fatalf("sanitizeBranchSuffix punctuation = %q, want session", got)
	}
	longSuffix := sanitizeBranchSuffix("Super Long Feature Branch Name With Many Words And Symbols 1234567890")
	if len(longSuffix) > 36 || strings.HasSuffix(longSuffix, "-") {
		t.Fatalf("sanitizeBranchSuffix long = %q (len=%d)", longSuffix, len(longSuffix))
	}
}

// --- gitops.go helpers & flows ---

func TestGitOps_StatusDiffPullPushTagsCommitsAndBranches(t *testing.T) {
	ctx := context.Background()

	// Empty / missing / non-git Status.
	if st := Status(ctx, ""); st.IsGitRepo {
		t.Fatal("expected IsGitRepo=false for empty path")
	}
	if st := Status(ctx, filepath.Join(t.TempDir(), "missing")); st.IsGitRepo {
		t.Fatal("expected IsGitRepo=false for missing path")
	}
	plainDir := t.TempDir()
	if st := Status(ctx, plainDir); st.IsGitRepo {
		t.Fatal("expected IsGitRepo=false for non-git dir")
	}
	if br, err := EnsureFeatureBranch(ctx, plainDir, "feat/", "x"); err != nil || br.Message != "kein Git-Repository" {
		t.Fatalf("EnsureFeatureBranch non-git = (%+v, %v)", br, err)
	}
	if cd := ContractDiff(ctx, plainDir, "", nil); cd.HasContractChange {
		t.Fatalf("ContractDiff non-git = %+v", cd)
	}

	// Unborn repo: Status, Diff fallback, CommitsSince empty, ListTags empty.
	unborn := chgTestInitRepo(t, false)
	stUnborn := Status(ctx, unborn)
	if !stUnborn.IsGitRepo || stUnborn.LastCommit != nil {
		t.Fatalf("unexpected unborn Status: %+v", stUnborn)
	}
	chgTestWriteFile(t, unborn, "draft.txt", "v1\n")
	chgTestRunGit(t, unborn, "add", "draft.txt")
	chgTestWriteFile(t, unborn, "draft.txt", "v2\n")
	d, err := Diff(ctx, unborn, "draft.txt")
	if err != nil || !strings.Contains(d, "+v2") {
		t.Fatalf("Diff unborn fallback failed: err=%v diff=%q", err, d)
	}
	if tags, err := ListTags(ctx, unborn); err != nil || len(tags) != 0 {
		t.Fatalf("ListTags empty = (%+v, %v)", tags, err)
	}
	if commits, err := CommitsSince(ctx, unborn, "", 0); err != nil || commits == nil || len(commits) != 0 {
		t.Fatalf("expected empty non-nil slice from CommitsSince on unborn repo without HEAD, got commits=%#v err=%v", commits, err)
	}
	if _, err := CommitsSince(ctx, plainDir, "", 5); err == nil {
		t.Fatal("expected error from CommitsSince on non-git dir")
	}

	// WIPCommit with empty message generates timestamped snapshot.
	if res, err := WIPCommit(ctx, unborn, "   "); err != nil || !res.Success {
		t.Fatalf("WIPCommit empty msg failed: (%+v, %v)", res, err)
	}
	if commits, err := CommitsSince(ctx, unborn, "v9.9.9-missing", 5); err != nil || commits == nil || len(commits) != 0 {
		t.Fatalf("expected empty non-nil slice from CommitsSince for missing tag, got commits=%#v err=%v", commits, err)
	}
	for _, badTag := range []string{
		"a..b", "~bad", "^bad", ".hidden", "/leading", "trailing.", "trailing/",
		"ref.lock", "a//b", "a/.b", "v1@{0}", "v1:bad", "v1?x", "v1*x", "v1[0]",
		"v1;x", `v1\x`, strings.Repeat("a", 257),
	} {
		if _, err := CommitsSince(ctx, unborn, badTag, 5); err == nil || !strings.Contains(err.Error(), "invalid sinceTag") {
			t.Fatalf("expected invalid sinceTag error for %q, got %v", badTag, err)
		}
	}

	// Pull & Push against local bare remote.
	bare := t.TempDir()
	chgTestRunGit(t, bare, "init", "--bare", "-b", "main")
	chgTestRunGit(t, unborn, "remote", "add", "origin", bare)
	chgTestRunGit(t, unborn, "push", "-u", "origin", "main")
	chgTestWriteFile(t, unborn, "draft.txt", "v3\n")
	chgTestRunGit(t, unborn, "add", "draft.txt")
	chgTestRunGit(t, unborn, "commit", "-m", "v3")
	if commits, err := CommitsSince(ctx, unborn, "HEAD~1", 5); err != nil || len(commits) != 1 || commits[0].Subject != "v3" {
		t.Fatalf("CommitsSince(HEAD~1) = (%+v, %v), want 1 commit 'v3'", commits, err)
	}
	if commits, err := CommitsSince(ctx, unborn, "HEAD~99", 5); err != nil || commits == nil || len(commits) != 0 {
		t.Fatalf("CommitsSince(HEAD~99) = (%#v, %v), want empty non-nil slice", commits, err)
	}
	if res, err := Push(ctx, unborn); err != nil || !res.Success {
		t.Fatalf("Push failed: (%+v, %v)", res, err)
	}
	if res, err := Pull(ctx, unborn); err != nil || !res.Success {
		t.Fatalf("Pull failed: (%+v, %v)", res, err)
	}
	if _, err := Pull(ctx, plainDir); err == nil {
		t.Fatal("expected Pull on non-git dir to fail")
	}
	if _, err := Push(ctx, plainDir); err == nil {
		t.Fatal("expected Push on non-git dir to fail")
	}

	// EnsureFeatureBranch: empty prefix, create, already on prefix, switch existing, dirty warning.
	if br, err := EnsureFeatureBranch(ctx, unborn, "", "demo"); err != nil || br.Branch != "main" {
		t.Fatalf("EnsureFeatureBranch empty prefix = (%+v, %v)", br, err)
	}
	br1, err := EnsureFeatureBranch(ctx, unborn, "feat/", "My Task")
	if err != nil || !br1.Created || br1.Branch != "feat/my-task" {
		t.Fatalf("EnsureFeatureBranch create = (%+v, %v)", br1, err)
	}
	br2, err := EnsureFeatureBranch(ctx, unborn, "feat/", "Other")
	if err != nil || br2.Created || br2.Branch != "feat/my-task" {
		t.Fatalf("EnsureFeatureBranch already on prefix = (%+v, %v)", br2, err)
	}
	chgTestRunGit(t, unborn, "checkout", "main")
	br3, err := EnsureFeatureBranch(ctx, unborn, "feat/", "My Task")
	if err != nil || br3.Created || br3.Branch != "feat/my-task" {
		t.Fatalf("EnsureFeatureBranch switch existing = (%+v, %v)", br3, err)
	}
	chgTestRunGit(t, unborn, "checkout", "main")
	chgTestWriteFile(t, unborn, "dirty.txt", "wip\n")
	brDirty, err := EnsureFeatureBranch(ctx, unborn, "feat/", "Dirty")
	if err != nil || !brDirty.DirtyWarning || brDirty.Branch != "main" {
		t.Fatalf("EnsureFeatureBranch dirty = (%+v, %v)", brDirty, err)
	}

	// ContractDiff: default patterns, untracked file, committed HEAD fallback, truncation.
	_ = os.Remove(filepath.Join(unborn, "dirty.txt"))
	chgTestWriteFile(t, unborn, "openapi.yaml", "openapi: 3.1.0\ninfo:\n  title: "+strings.Repeat("x", 3500)+"\n")
	cdUntracked := ContractDiff(ctx, unborn, "", nil)
	if !cdUntracked.HasContractChange || !strings.Contains(cdUntracked.DiffExcerpt, "+++ new file: openapi.yaml") || !strings.Contains(cdUntracked.DiffExcerpt, "API-Diff gekürzt") {
		t.Fatalf("unexpected untracked truncated ContractDiff: has=%v files=%v len=%d", cdUntracked.HasContractChange, cdUntracked.ChangedFiles, len(cdUntracked.DiffExcerpt))
	}
	chgTestRunGit(t, unborn, "add", "openapi.yaml")
	chgTestRunGit(t, unborn, "commit", "-m", "add openapi")
	cdCommit := ContractDiff(ctx, unborn, "", nil)
	if !cdCommit.HasContractChange || !reflect.DeepEqual(cdCommit.ChangedFiles, []string{"openapi.yaml"}) {
		t.Fatalf("unexpected committed ContractDiff: %+v", cdCommit)
	}
}

// --- worktree.go edge cases & fake gh ---

func writeFakeGH(t *testing.T, script string) string {
	t.Helper()
	binDir := t.TempDir()
	ghPath := filepath.Join(binDir, "gh")
	if err := os.WriteFile(ghPath, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatalf("write fake gh: %v", err)
	}
	return binDir
}

func TestWorktree_EdgeCasesAndDependencyLinking(t *testing.T) {
	ctx := context.Background()

	// Empty baseDir / non-git dir
	if _, err := EnsureWorktree(ctx, t.TempDir(), "  ", "feat/", "x"); err == nil {
		t.Fatal("expected error for empty worktreeBaseDir")
	}
	if _, err := EnsureWorktree(ctx, t.TempDir(), t.TempDir(), "feat/", "x"); err == nil {
		t.Fatal("expected error for non-git repoPath")
	}

	// isStrictSubpath & isManagedWorktreeFallbackTarget edge cases
	if isStrictSubpath("", "/a/b") || isStrictSubpath("/tmp/wt", "/tmp/wt2/x") || isStrictSubpath("/tmp/wt", "/tmp/wt") {
		t.Fatal("isStrictSubpath returned true for non-subpath")
	}
	repo := chgTestInitRepo(t, true)
	if isManagedWorktreeFallbackTarget(repo, repo) {
		t.Fatal("main repo with .git dir must never be fallback target")
	}
	if isManagedWorktreeFallbackTarget(repo, "") || isManagedWorktreeFallbackTarget(repo, string(filepath.Separator)) {
		t.Fatal("empty/root must never be fallback target")
	}

	// RemoveWorktree safety guards
	if err := RemoveWorktree(ctx, repo, "  "); err != nil {
		t.Fatalf("RemoveWorktree empty should noop, got %v", err)
	}
	if err := RemoveWorktree(ctx, repo, "-evil"); err == nil {
		t.Fatal("RemoveWorktree should reject leading '-'")
	}
	if err := RemoveWorktree(ctx, repo, string(filepath.Separator)); err == nil {
		t.Fatal("RemoveWorktree should reject root '/'")
	}
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	if err := RemoveWorktree(ctx, repo, fakeHome); err == nil {
		t.Fatal("RemoveWorktree should reject home dir")
	}

	// Subdir worktree + ignored node_modules symlinking + existing non-git dir cleanup + registered base fallback.
	chgTestWriteFile(t, repo, ".gitignore", "node_modules\n")
	chgTestWriteFile(t, repo, "services/api/main.go", "package api\n")
	chgTestRunGit(t, repo, "add", "-A")
	chgTestRunGit(t, repo, "commit", "-m", "add api and gitignore")
	if err := os.MkdirAll(filepath.Join(repo, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}

	wtBase := t.TempDir()
	// Pre-create a stale non-git directory where wtRoot will land to exercise RemoveAll cleanup.
	staleNonGit := filepath.Join(wtBase, "sub-wt")
	if err := os.MkdirAll(staleNonGit, 0o755); err != nil {
		t.Fatal(err)
	}
	wt, err := EnsureWorktree(ctx, filepath.Join(repo, "services", "api"), wtBase, "", "sub-wt")
	if err != nil {
		t.Fatalf("EnsureWorktree subdir failed: %v", err)
	}
	if !strings.HasSuffix(wt.WorkDir, filepath.Join("services", "api")) {
		t.Fatalf("expected WorkDir to preserve subdir, got %q", wt.WorkDir)
	}
	if fi, err := os.Lstat(filepath.Join(wt.WorktreeRoot, "node_modules")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected gitignored node_modules symlink in worktree, got fi=%v err=%v", fi, err)
	}
	if err := RemoveWorktree(ctx, repo, wt.WorktreeRoot); err != nil {
		t.Fatalf("RemoveWorktree failed: %v", err)
	}

	// Re-add existing branch into a fresh worktree.
	wt2, err := EnsureWorktree(ctx, repo, wtBase, "", "sub-wt")
	if err != nil || wt2.Branch != "feat/agent-sub-wt" {
		t.Fatalf("EnsureWorktree existing branch = (%+v, %v)", wt2, err)
	}
	_ = RemoveWorktree(ctx, repo, wt2.WorktreeRoot)

	// Registered managed base fallback cleanup on non-worktree dir.
	regBase := t.TempDir()
	RegisterManagedWorktreeBase(regBase)
	orphan := filepath.Join(regBase, "orphan")
	if err := os.MkdirAll(orphan, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RemoveWorktree(ctx, repo, orphan); err != nil {
		t.Fatalf("RemoveWorktree registered base fallback failed: %v", err)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatal("expected orphan dir inside registered base to be removed")
	}

	// InspectReviewDiff: non-git, committed changes ahead of base, >3 untracked files, >24KB diff truncation.
	if rev := InspectReviewDiff(ctx, t.TempDir(), "main"); rev.Error == "" {
		t.Fatal("expected InspectReviewDiff error for non-git dir")
	}
	chgTestRunGit(t, repo, "checkout", "-b", "feat/review")
	chgTestWriteFile(t, repo, "big.txt", strings.Repeat("line content 1234567890\n", 1200))
	chgTestRunGit(t, repo, "add", "big.txt")
	chgTestRunGit(t, repo, "commit", "-m", "add big file")
	for i := 0; i < 4; i++ {
		chgTestWriteFile(t, repo, fmt.Sprintf("u%d.txt", i), "untracked\n")
	}
	rev := InspectReviewDiff(ctx, repo, "main")
	if !rev.HasChanges || rev.CommitCount != 1 || !strings.Contains(rev.DiffStat, "(+1 weitere)") || !strings.Contains(rev.Diff, "Diff gekürzt auf 24 KB") {
		t.Fatalf("unexpected InspectReviewDiff: has=%v commits=%d stat=%q diffLen=%d", rev.HasChanges, rev.CommitCount, rev.DiffStat, len(rev.Diff))
	}

	// Untracked-only review diff summary (when git diff is empty).
	onlyUntracked := chgTestInitRepo(t, true)
	chgTestWriteFile(t, onlyUntracked, "new.txt", "hello\n")
	revU := InspectReviewDiff(ctx, onlyUntracked, "main")
	if !revU.HasChanges || !strings.Contains(revU.Diff, "?? new.txt") {
		t.Fatalf("expected untracked summary in Diff, got %+v", revU)
	}
}

func TestCreateLinkedPR_WithFakeGH(t *testing.T) {
	ctx := context.Background()

	// Non-git & invalid branch guards.
	if _, err := CreateLinkedPR(ctx, t.TempDir(), "main", "t", "b", "m", false); err == nil {
		t.Fatal("expected CreateLinkedPR error on non-git dir")
	}
	repo := chgTestInitRepo(t, true)
	if _, err := CreateLinkedPR(ctx, repo, "--bad", "t", "b", "m", false); err == nil {
		t.Fatal("expected CreateLinkedPR error on invalid branch")
	}

	// Push failure (no origin configured).
	if _, err := CreateLinkedPR(ctx, repo, "", "t", "b", "m", false); err == nil {
		t.Fatal("expected CreateLinkedPR push failure without origin")
	}

	// Set up local bare origin.
	bare := t.TempDir()
	chgTestRunGit(t, bare, "init", "--bare", "-b", "main")
	chgTestRunGit(t, repo, "remote", "add", "origin", bare)
	chgTestRunGit(t, repo, "checkout", "-b", "feat/pr-demo")
	chgTestWriteFile(t, repo, "change.txt", "pr content\n")

	// 1. gh missing from PATH -> branch pushed, helpful message returned.
	gitOnlyDir := t.TempDir()
	if err := os.Symlink(mustLookPath(t, "git"), filepath.Join(gitOnlyDir, "git")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", gitOnlyDir)
	resNoGH, err := CreateLinkedPR(ctx, repo, "", "PR title", "PR body", "", false)
	if err != nil || resNoGH.Created || !strings.Contains(resNoGH.Message, "nicht installiert") {
		t.Fatalf("CreateLinkedPR without gh = (%+v, %v)", resNoGH, err)
	}

	// 2. Fake gh returning an existing PR URL -> reused.
	reuseBin := writeFakeGH(t, `if [ "$1" = "pr" ] && [ "$2" = "view" ]; then echo "https://github.com/org/repo/pull/42"; exit 0; fi; exit 1`)
	t.Setenv("PATH", reuseBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	resReuse, err := CreateLinkedPR(ctx, repo, "feat/pr-demo", "PR title", "PR body", "msg", false)
	if err != nil || resReuse.Created || resReuse.URL != "https://github.com/org/repo/pull/42" {
		t.Fatalf("CreateLinkedPR reuse = (%+v, %v)", resReuse, err)
	}

	// 3. Fake gh creating a new draft PR.
	createBin := writeFakeGH(t, `if [ "$1" = "pr" ] && [ "$2" = "view" ]; then exit 1; fi
if [ "$1" = "pr" ] && [ "$2" = "create" ]; then
  echo "creating draft..."
  echo "https://github.com/org/repo/pull/99"
  exit 0
fi
exit 1`)
	t.Setenv("PATH", createBin+string(os.PathListSeparator)+gitOnlyDir)
	resCreate, err := CreateLinkedPR(ctx, repo, "feat/pr-demo", "PR title", "PR body", "msg", true)
	if err != nil || !resCreate.Created || resCreate.URL != "https://github.com/org/repo/pull/99" {
		t.Fatalf("CreateLinkedPR create = (%+v, %v)", resCreate, err)
	}

	// 4. Fake gh failing on pr create.
	failBin := writeFakeGH(t, `echo "boom" >&2; exit 1`)
	t.Setenv("PATH", failBin+string(os.PathListSeparator)+gitOnlyDir)
	if _, err := CreateLinkedPR(ctx, repo, "feat/pr-demo", "PR title", "PR body", "msg", false); err == nil {
		t.Fatal("expected CreateLinkedPR error when gh pr create fails")
	}
}

func mustLookPath(t *testing.T, name string) string {
	t.Helper()
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		cand := filepath.Join(dir, name)
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	t.Fatalf("binary %q not found in PATH", name)
	return ""
}

// --- github_ops.go with fake gh ---

func TestGitHubOps_ValidationAndFakeGH(t *testing.T) {
	ctx := context.Background()

	// capLogTailUTF8
	if got := capLogTailUTF8("short", 100); got != "short" {
		t.Fatalf("capLogTailUTF8 short = %q", got)
	}
	if got := capLogTailUTF8("short", 0); got != "short" {
		t.Fatalf("capLogTailUTF8(0) = %q", got)
	}
	big := "head-" + strings.Repeat("ä", 20)
	if got := capLogTailUTF8(big, 12); !strings.Contains(got, "CI-Log") || !utf8.ValidString(got) {
		t.Fatalf("capLogTailUTF8 truncated = %q", got)
	}

	// FailedRunLog input validation
	for _, bad := range []string{"", "  ", "-123", "12a3"} {
		if _, err := FailedRunLog(ctx, t.TempDir(), bad); err == nil {
			t.Fatalf("FailedRunLog(%q) expected error", bad)
		}
	}

	origPATH := os.Getenv("PATH")
	gitBin := mustLookPath(t, "git")
	gitOnlyDir := t.TempDir()
	if err := os.Symlink(gitBin, filepath.Join(gitOnlyDir, "git")); err != nil {
		t.Fatal(err)
	}

	// gh missing in PATH
	t.Setenv("PATH", gitOnlyDir)
	if _, err := ListGitHubIssues(ctx, t.TempDir(), 0); err == nil {
		t.Fatal("expected error when gh missing")
	}

	// Prepare fake gh handling issue list, run list, run view, and error scenarios.
	fakeGHDir := writeFakeGH(t, `case "$1 $2" in
  "issue list")
    if [ "${GH_MODE:-ok}" = "badjson" ]; then echo "{bad"; exit 0; fi
    if [ "${GH_MODE:-ok}" = "noauth" ]; then echo "not logged into any github hosts" >&2; exit 1; fi
    if [ "${GH_MODE:-ok}" = "noremote" ]; then echo "none of the git remotes" >&2; exit 1; fi
    if [ "${GH_MODE:-ok}" = "fail" ]; then echo "something broke" >&2; exit 1; fi
    echo '[{"number":7,"title":"Fix bug","state":"OPEN","url":"https://github.com/o/r/issues/7","author":{"login":"alice"},"labels":[{"name":"bug"},{"name":"  "}],"updatedAt":"2026-01-01T00:00:00Z"}]'
    ;;
  "run list")
    if [ "${GH_MODE:-ok}" = "null" ]; then echo "null"; exit 0; fi
    if [ "${GH_MODE:-ok}" = "badjson" ]; then echo "nope"; exit 0; fi
    echo '[{"databaseId":101,"displayTitle":"CI","workflowName":"Test","status":"completed","conclusion":"failure","headBranch":"main","url":"https://github.com/o/r/actions/runs/101","createdAt":"2026-01-01T00:00:00Z"}]'
    ;;
  "run view")
    python3 -c 'print("E" * 20000)' 2>/dev/null || printf '%0.sE' $(seq 1 20000)
    ;;
  *)
    exit 1
    ;;
esac`)
	t.Setenv("PATH", fakeGHDir+string(os.PathListSeparator)+gitOnlyDir+string(os.PathListSeparator)+origPATH)

	// repoPath validation
	if _, err := ListGitHubIssues(ctx, "", 10); err == nil {
		t.Fatal("expected error for empty repoPath")
	}
	if _, err := ListGitHubIssues(ctx, filepath.Join(t.TempDir(), "missing"), 10); err == nil {
		t.Fatal("expected error for missing repoPath")
	}
	if _, err := ListGitHubIssues(ctx, t.TempDir(), 10); err == nil {
		t.Fatal("expected error for non-git repoPath")
	}
	repo := chgTestInitRepo(t, true)
	if _, err := ListGitHubIssues(ctx, repo, 10); err == nil {
		t.Fatal("expected error for repo without remotes")
	}
	chgTestRunGit(t, repo, "remote", "add", "origin", "https://github.com/o/r.git")

	// Happy paths with limit clamping
	issues, err := ListGitHubIssues(ctx, repo, 500)
	if err != nil || len(issues) != 1 || issues[0].Number != 7 || issues[0].Author != "alice" || !reflect.DeepEqual(issues[0].Labels, []string{"bug"}) {
		t.Fatalf("unexpected ListGitHubIssues: %+v err=%v", issues, err)
	}
	runs, err := ListGitHubRuns(ctx, repo, 0)
	if err != nil || len(runs) != 1 || runs[0].DatabaseID != 101 {
		t.Fatalf("unexpected ListGitHubRuns: %+v err=%v", runs, err)
	}
	logOut, err := FailedRunLog(ctx, repo, "101")
	if err != nil || !strings.Contains(logOut, "CI-Log") {
		t.Fatalf("unexpected FailedRunLog: len=%d err=%v", len(logOut), err)
	}

	// Null / bad JSON / error mapping
	t.Setenv("GH_MODE", "null")
	if nullRuns, err := ListGitHubRuns(ctx, repo, 500); err != nil || nullRuns == nil || len(nullRuns) != 0 {
		t.Fatalf("expected empty non-nil runs on null JSON, got %#v err=%v", nullRuns, err)
	}
	t.Setenv("GH_MODE", "badjson")
	if _, err := ListGitHubIssues(ctx, repo, 0); err == nil {
		t.Fatal("expected badjson error from ListGitHubIssues")
	}
	if _, err := ListGitHubRuns(ctx, repo, 5); err == nil {
		t.Fatal("expected badjson error from ListGitHubRuns")
	}
	t.Setenv("GH_MODE", "noauth")
	if _, err := ListGitHubIssues(ctx, repo, 5); err == nil || !strings.Contains(err.Error(), "authentifiziert") {
		t.Fatalf("expected auth error mapping, got %v", err)
	}
	t.Setenv("GH_MODE", "noremote")
	if _, err := ListGitHubIssues(ctx, repo, 5); err == nil || !strings.Contains(err.Error(), "Remote") {
		t.Fatalf("expected remote error mapping, got %v", err)
	}
	t.Setenv("GH_MODE", "fail")
	if _, err := ListGitHubIssues(ctx, repo, 5); err == nil || !strings.Contains(err.Error(), "something broke") {
		t.Fatalf("expected generic gh error mapping, got %v", err)
	}
}
