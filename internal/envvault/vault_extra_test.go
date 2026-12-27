package envvault

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envarch"
)

func TestParseEnvEdgeCasesAndFormatting(t *testing.T) {
	input := strings.Join([]string{
		"# full-line comment",
		"   # indented comment",
		"",
		"   ",
		"NO_EQUALS_LINE",
		"=VALUE_WITHOUT_KEY",
		"1INVALID=value",
		"BAD-KEY=value",
		"BAD KEY=value",
		"  export   EXPORTED_KEY = simple_value",
		"EMPTY_VAL=",
		"EMPTY_QUOTED=\"\"",
		"EMPTY_SINGLE=''",
		"UNQUOTED_COMMENT=hello # trailing comment",
		"UNQUOTED_TAB_COMMENT=world\t# tab comment",
		"UNQUOTED_HASH_NO_SPACE=foo#bar",
		`DOUBLE_ESCAPED="line1\nline2\r\ttab\"quote\\slash\x"`,
		"DOUBLE_MULTILINE=\"first line",
		"second \\\"quoted\\\" line",
		"third line\"",
		"SINGLE_MULTILINE='alpha",
		"beta # literal",
		"gamma\\nraw'",
		"SINGLE_UNCLOSED='never closed",
	}, "\r\n") + "\r\n"

	parsed := parseEnvBytes([]byte(input))
	got := make(map[string]string, len(parsed))
	for _, entry := range parsed {
		got[entry.key] = entry.value
	}

	want := map[string]string{
		"EXPORTED_KEY":           "simple_value",
		"EMPTY_VAL":              "",
		"EMPTY_QUOTED":           "",
		"EMPTY_SINGLE":           "",
		"UNQUOTED_COMMENT":       "hello",
		"UNQUOTED_TAB_COMMENT":   "world",
		"UNQUOTED_HASH_NO_SPACE": "foo#bar",
		"DOUBLE_ESCAPED":         "line1\nline2\r\ttab\"quote\\slash\\x",
		"DOUBLE_MULTILINE":       "first line\nsecond \"quoted\" line\nthird line",
		"SINGLE_MULTILINE":       "alpha\nbeta # literal\ngamma\\nraw",
		"SINGLE_UNCLOSED":        "never closed\n",
	}

	if len(got) != len(want) {
		t.Fatalf("parsed %d entries, want %d: got=%#v", len(got), len(want), got)
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("key %s = %q, want %q", k, got[k], w)
		}
	}

	// Unclosed double quote parsed separately so it doesn't swallow subsequent keys.
	unclosedDouble := parseEnvBytes([]byte("OPEN_DOUBLE=\"first\nsecond"))
	if len(unclosedDouble) != 1 || unclosedDouble[0].key != "OPEN_DOUBLE" || unclosedDouble[0].value != "first\nsecond" {
		t.Errorf("unclosed double quote = %#v, want OPEN_DOUBLE=first\\nsecond", unclosedDouble)
	}

	// Direct unquoteEnvValue / hasClosingEnvQuote edge cases.
	if v := unquoteEnvValue(""); v != "" {
		t.Errorf("unquoteEnvValue(\"\") = %q, want empty", v)
	}
	if v := unquoteEnvValue("\"trailing\\"); v != "trailing" {
		t.Errorf("unquoteEnvValue trailing backslash = %q, want trailing", v)
	}
	if hasClosingEnvQuote("\"", '"') {
		t.Errorf("single quote char should not be closed")
	}
	if hasClosingEnvQuote("abc\"", '"') {
		t.Errorf("mismatched opening quote should return false")
	}
	if hasClosingEnvQuote("\"escaped\\\"", '"') {
		t.Errorf("escaped closing quote should return false")
	}
	if !hasClosingEnvQuote("\"closed\\\\\"", '"') {
		t.Errorf("escaped backslash before closing quote should return true")
	}
	if !hasClosingEnvQuote("'single'", '\'') {
		t.Errorf("single-quoted string should be closed")
	}

	// formatEnvValue round-trip across special characters.
	formatCases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"plain_value-123", "plain_value-123"},
		{" padded ", "\" padded \""},
		{"a\nb\rc\td\"e\\f#g$h`i'j", `"a\nb\rc\td\"e\\f#g$h` + "`" + `i'j"`},
	}
	for _, tc := range formatCases {
		encoded := formatEnvValue(tc.in)
		if encoded != tc.want {
			t.Errorf("formatEnvValue(%q) = %q, want %q", tc.in, encoded, tc.want)
		}
		if tc.in != "" && unquoteEnvValue(encoded) != tc.in {
			t.Errorf("round-trip failed for %q via %q", tc.in, encoded)
		}
	}

	// upsertEnvLine edge cases: empty input, CRLF without trailing newline, append, preserve indent + export.
	if out := string(upsertEnvLine(nil, "NEW", "1")); out != "NEW=1\n" {
		t.Errorf("upsertEnvLine(nil) = %q, want NEW=1\\n", out)
	}
	baseCRLF := []byte("  export FOO=old\r\nBAR=2")
	if out := string(upsertEnvLine(baseCRLF, "FOO", "new")); out != "  export FOO=new\nBAR=2\n" {
		t.Errorf("upsertEnvLine update CRLF = %q", out)
	}
	if out := string(upsertEnvLine(baseCRLF, "BAZ", "3")); out != "  export FOO=old\nBAR=2\nBAZ=3\n" {
		t.Errorf("upsertEnvLine append CRLF = %q", out)
	}

	// deleteEnvLine edge cases: empty input, missing key, deleting only key, deleting duplicate keys with CRLF.
	if out, ok := deleteEnvLine(nil, "A"); ok || len(out) != 0 {
		t.Errorf("deleteEnvLine(nil) = (%q, %v), want (\"\", false)", out, ok)
	}
	if out, ok := deleteEnvLine([]byte("A=1\n"), "MISSING"); ok || string(out) != "A=1\n" {
		t.Errorf("deleteEnvLine missing = (%q, %v)", out, ok)
	}
	if out, ok := deleteEnvLine([]byte("ONLY=1\n"), "ONLY"); !ok || string(out) != "" {
		t.Errorf("deleteEnvLine only key = (%q, %v), want (\"\", true)", out, ok)
	}
	if out, ok := deleteEnvLine([]byte("DUP=1\r\nKEEP=2\r\nDUP=\"a\r\nb\""), "DUP"); !ok || string(out) != "KEEP=2\n" {
		t.Errorf("deleteEnvLine duplicate multiline CRLF = (%q, %v), want (KEEP=2\\n, true)", out, ok)
	}
}

func TestIsLikelySecretKeyValueMaskingAndHints(t *testing.T) {
	cases := []struct {
		key  string
		want bool
	}{
		{"", false},
		{"   \t  ", false},
		{"app_token", true},
		{"  my_secret_val  ", true},
		{"signing_key", true},
		{"db_password", true},
		{"smtp_pwd", true},
		{"oauth_header", true},
		{"service_credential", true},
		{"sentry_dsn", true},
		{"primary_database_url", true},
		{"private_rsa", true},
		{"auth_cookie", true},
		{"access_jwt", true},
		{"client_cert", true},
		{"discord_webhook", true},
		{"PORT", false},
		{"APP_ENV", false},
		{"HOSTNAME", false},
		{"FEATURE_FLAG", false},
	}
	for _, tc := range cases {
		if got := IsLikelySecretKey(tc.key); got != tc.want {
			t.Errorf("IsLikelySecretKey(%q) = %v, want %v", tc.key, got, tc.want)
		}
	}

	// isLikelySecretValue edge cases including non-DB URI credentials.
	if isLikelySecretValue("") {
		t.Errorf("empty value should not be secret")
	}
	if isLikelySecretValue("http://localhost:8080/health") {
		t.Errorf("plain URL without creds should not be secret")
	}
	synHTTPCreds := "https://user:" + "p4ssw0rd" + "@example.com/api"
	if !isLikelySecretValue(synHTTPCreds) {
		t.Errorf("expected URI with embedded credentials to be secret")
	}
	if got := MaskValue("ENDPOINT", synHTTPCreds); strings.Contains(got, "p4ssw0rd") || !strings.Contains(got, "••••") {
		t.Errorf("MaskValue failed to mask credential URI: %q", got)
	}

	// Multiline secret value and PEM marker always collapse to bullets.
	if got := MaskValue("CERT_DATA", "line1\nline2"); got != "••••••" {
		t.Errorf("MaskValue multiline secret = %q, want ••••••", got)
	}
	if got := MaskValue("RAW_BLOB", "-----BEGIN "+"PRIVATE KEY-----"); got != "••••••" {
		t.Errorf("MaskValue PEM marker = %q, want ••••••", got)
	}
	// Non-secret multiline collapses CR/LF to spaces and truncates multi-byte UTF-8 safely.
	if got := MaskValue("NOTE", "a\r\nb"); got != "a  b" {
		t.Errorf("MaskValue non-secret CRLF = %q, want %q", got, "a  b")
	}
	utf8Long := strings.Repeat("ä", 60)
	if got := MaskValue("DESC", utf8Long); len([]rune(got)) != maxNonSecretPreviewLen || !strings.HasSuffix(got, "...") {
		t.Errorf("MaskValue UTF-8 truncation = %q (len=%d)", got, len([]rune(got)))
	}

	// sanitizeDefaultHint edge cases.
	if got := sanitizeDefaultHint("PORT", "   "); got != "" {
		t.Errorf("sanitizeDefaultHint blank = %q", got)
	}
	synGHP := "ghp_" + "AbCdEf1234567890XyZw9876"
	if got := sanitizeDefaultHint("MY_VAR", synGHP); strings.Contains(got, synGHP) || !strings.Contains(got, "••••") {
		t.Errorf("sanitizeDefaultHint leaked secret: %q", got)
	}
	longHint := strings.Repeat("h", maxDefaultHintLen+10)
	if got := sanitizeDefaultHint("DESC", longHint); len([]rune(got)) != maxDefaultHintLen || !strings.HasSuffix(got, "...") {
		t.Errorf("sanitizeDefaultHint truncation = %q (len=%d)", got, len([]rune(got)))
	}
	if got := sanitizeDefaultHint("HOST", " 127.0.0.1 "); got != "127.0.0.1" {
		t.Errorf("sanitizeDefaultHint trim = %q", got)
	}

	// isSafeDefaultValue checks placeholders, secrets, and empty values.
	unsafeDefaults := []string{"", "  ", synGHP, "changeme", "CHANGE-ME", "replace-me", "replace_me", "your_key", "your-token", "<secret>", "TODO: fill", "xxx"}
	for _, v := range unsafeDefaults {
		if isSafeDefaultValue(v) {
			t.Errorf("expected isSafeDefaultValue(%q) == false", v)
		}
	}
	if !isSafeDefaultValue("localhost:5432") {
		t.Errorf("expected localhost:5432 to be safe default")
	}
}

func TestResolveSafeEnvTargetAndSymlinkEscapes(t *testing.T) {
	repo := t.TempDir()
	outside := t.TempDir()
	sub := filepath.Join(repo, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	// Valid wrapper call.
	rel, abs, err := resolveSafeEnvTarget(repo, "  ")
	if err != nil || rel != ".env" || abs != filepath.Join(evalRealPath(t, repo), ".env") {
		t.Fatalf("resolveSafeEnvTarget default = (%q, %q, %v)", rel, abs, err)
	}

	// RepoPath validation errors.
	if _, _, err := resolveSafeEnvTarget("", ".env"); err == nil {
		t.Errorf("expected error for empty repoPath")
	}
	if _, _, err := resolveSafeEnvTarget(filepath.Join(repo, ".git"), ".env"); err == nil {
		t.Errorf("expected error for protected repoPath")
	}
	if _, _, err := resolveSafeEnvTarget(filepath.Join(repo, "missing-repo"), ".env"); err == nil {
		t.Errorf("expected error for non-existent repoPath")
	}
	regularFile := filepath.Join(repo, "not-a-dir")
	writeTestFile(t, regularFile, "x")
	if _, _, err := resolveSafeEnvTarget(regularFile, ".env"); err == nil {
		t.Errorf("expected error when repoPath is a file")
	}

	// TargetFile edge errors: directory, missing parent, dot, symlink parent escape, internal bad symlink.
	if err := os.MkdirAll(filepath.Join(repo, ".env.dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repo, "linkdir")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(repo, ".env.example"), "A=1\n")
	if err := os.Symlink(filepath.Join(repo, ".env.example"), filepath.Join(repo, ".env.to_example")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, "missing_target"), filepath.Join(repo, ".env.dangling")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(repo, ".env.real"), "OK=1\n")
	if err := os.Symlink(".env.real", filepath.Join(repo, ".env.internal_ok")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, ".env.real"), filepath.Join(repo, ".env.internal_abs")); err != nil {
		t.Fatal(err)
	}
	// Symlink inside repo pointing to a protected directory (.git).
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, ".git"), filepath.Join(repo, "gitlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, ".git", ".env"), filepath.Join(repo, ".env.to_git")); err != nil {
		t.Fatal(err)
	}

	rejectTargets := []struct {
		name   string
		target string
	}{
		{"dot", "."},
		{"target is directory", ".env.dir"},
		{"missing parent dir", "nope/.env"},
		{"parent symlink escape", "linkdir/.env"},
		{"parent symlink to protected dir", "gitlink/.env"},
		{"internal symlink to example", ".env.to_example"},
		{"internal symlink to protected dir", ".env.to_git"},
		{"dangling symlink", ".env.dangling"},
	}
	for _, tc := range rejectTargets {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := resolveSafeEnvTarget(repo, tc.target); err == nil {
				t.Errorf("expected rejection for target %q", tc.target)
			}
		})
	}

	// Internal relative symlink to a valid local .env file IS permitted.
	if err := SetVariable(repo, SetVarRequest{TargetFile: ".env.internal_ok", Key: "OK", Value: "2"}); err != nil {
		t.Errorf("expected internal relative local .env symlink to succeed, got: %v", err)
	}
	// Internal absolute symlink is still rejected by os.OpenInRoot during read.
	if err := SetVariable(repo, SetVarRequest{TargetFile: ".env.internal_abs", Key: "OK", Value: "3"}); err == nil {
		t.Errorf("expected internal absolute symlink to be rejected by os.OpenInRoot")
	}

	// Prefix-sharing sibling directory must NOT be treated as within repo.
	if isPathWithinDir("/tmp/repo", "/tmp/repo-other/.env") {
		t.Errorf("isPathWithinDir falsely matched sibling directory with shared prefix")
	}
	if !isPathWithinDir("/tmp/repo", "/tmp/repo") {
		t.Errorf("isPathWithinDir should return true for identical path")
	}

	// .gitignore symlink escape refusal.
	escapeGI := t.TempDir()
	if err := os.Symlink(filepath.Join(outside, "outside.gitignore"), filepath.Join(escapeGI, ".gitignore")); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureGitIgnoreEntries(escapeGI, ".env"); err == nil {
		t.Errorf("expected ensureGitIgnoreEntries to reject .gitignore symlink outside repo")
	}
	if err := SetVariable(escapeGI, SetVarRequest{Key: "FOO", Value: "bar"}); err == nil {
		t.Errorf("expected SetVariable to fail when .gitignore escapes repo")
	}
	if _, err := SyncMissing(escapeGI, nil, SyncRequest{EnsureGitIgnore: true}); err == nil {
		t.Errorf("expected SyncMissing to fail when .gitignore escapes repo")
	}
	if _, err := ensureGitIgnoreEntries(filepath.Join(repo, ".git"), ".env"); err == nil {
		t.Errorf("expected ensureGitIgnoreEntries to reject protected repoPath")
	}

	// Internal .gitignore symlink is allowed and updated safely.
	internalGIRepo := t.TempDir()
	writeTestFile(t, filepath.Join(internalGIRepo, "real.gitignore"), "dist/\n")
	if err := os.Symlink(filepath.Join(internalGIRepo, "real.gitignore"), filepath.Join(internalGIRepo, ".gitignore")); err != nil {
		t.Fatal(err)
	}
	if updated, err := ensureGitIgnoreEntries(internalGIRepo, ".env.staging"); err != nil || !updated {
		t.Errorf("expected internal .gitignore symlink update to succeed, got (%v, %v)", updated, err)
	}
}

func TestSetDeleteAndSyncErrorPaths(t *testing.T) {
	repo := t.TempDir()

	// SetVariable rejects NUL bytes and invalid keys.
	if err := SetVariable(repo, SetVarRequest{Key: "GOOD_KEY", Value: "bad\x00value"}); err == nil {
		t.Errorf("expected SetVariable to reject NUL byte")
	}
	// Creating a brand-new .env from scratch via SetVariable.
	if err := SetVariable(repo, SetVarRequest{Key: "FIRST_KEY", Value: "one"}); err != nil {
		t.Fatalf("SetVariable create new .env failed: %v", err)
	}

	// DeleteVariable error paths: invalid key, bad target, missing file, missing key.
	if err := DeleteVariable(repo, ".env", "1BAD"); err == nil {
		t.Errorf("expected DeleteVariable to reject invalid key")
	}
	if err := DeleteVariable(repo, "../.env", "FIRST_KEY"); err == nil {
		t.Errorf("expected DeleteVariable to reject path traversal")
	}
	if err := DeleteVariable(repo, ".env.missing", "FIRST_KEY"); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("expected missing file error from DeleteVariable, got: %v", err)
	}
	if err := DeleteVariable(repo, ".env", "ABSENT_KEY"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("expected not found error from DeleteVariable, got: %v", err)
	}

	// Git-tracked refusal for nested local env file and DeleteVariable cleanup check.
	if _, err := exec.LookPath("git"); err == nil {
		gitRepo := t.TempDir()
		runGit := func(args ...string) {
			t.Helper()
			cmd := exec.Command("git", append([]string{"-C", gitRepo}, args...)...)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
			}
		}
		runGit("init")
		writeTestFile(t, filepath.Join(gitRepo, "sub", ".env.local"), "SECRET=tracked\n")
		runGit("add", "-f", "sub/.env.local")
		if err := SetVariable(gitRepo, SetVarRequest{TargetFile: "sub/.env.local", Key: "SECRET", Value: "new"}); err == nil {
			t.Errorf("expected SetVariable to refuse Git-tracked sub/.env.local")
		}
		if isGitTrackedFile("", ".env") || isGitTrackedFile(gitRepo, "") {
			t.Errorf("isGitTrackedFile should return false on blank arguments")
		}
		if isGitTrackedFile(gitRepo, ".env.untracked") {
			t.Errorf("isGitTrackedFile should return false for untracked file")
		}
		if !isGitTrackedFile(gitRepo, "sub/.env.local") {
			t.Errorf("isGitTrackedFile should return true for tracked sub/.env.local")
		}
	}

	// SyncMissing error paths and edge cases.
	if _, err := SyncMissing("", nil, SyncRequest{}); err == nil {
		t.Errorf("expected SyncMissing error on empty repoPath")
	}
	syncRepo := t.TempDir()
	writeTestFile(t, filepath.Join(syncRepo, ".env.example"), "1BAD=skip\nDUP_KEY=\nDUP_HOST=\nSHARED_KEY=first\n")
	writeTestFile(t, filepath.Join(syncRepo, ".env.sample"), "DUP_KEY=from_sample\nDUP_HOST=sample.local\n")
	writeTestFile(t, filepath.Join(syncRepo, "compose.yaml"), strings.Join([]string{
		"# comment",
		"",
		"services:",
		"  web:",
		"    environment:",
		"      - A=${COMPOSE_DASH-fallback}",
		"      - B=${COMPOSE_REQ:?must set}",
		"      - C=${COMPOSE_ALT:+alt}",
		"      - D=${COMPOSE_DASH:-better}",
		"      - E=$${ESCAPED_ONLY}",
	}, "\n")+"\n")
	// Pre-existing .env without trailing newline.
	writeTestFile(t, filepath.Join(syncRepo, ".env"), "SHARED_KEY=existing")
	writeTestFile(t, filepath.Join(syncRepo, ".gitignore"), ".env\n.env.local\n")

	if _, err := SyncMissing(syncRepo, nil, SyncRequest{Keys: []string{"VALID", "BAD KEY"}}); err == nil {
		t.Errorf("expected SyncMissing to reject invalid key in req.Keys")
	}
	res, err := SyncMissing(syncRepo, []envarch.MCPServerSpec{{ID: "m", RequiredEnv: []string{"MCP_KEY", " "}}}, SyncRequest{})
	if err != nil {
		t.Fatalf("SyncMissing failed: %v", err)
	}
	for _, k := range []string{"DUP_KEY", "DUP_HOST", "COMPOSE_DASH", "COMPOSE_REQ", "COMPOSE_ALT", "MCP_KEY"} {
		if !sliceContains(res.AddedKeys, k) {
			t.Errorf("expected %q in AddedKeys, got %v", k, res.AddedKeys)
		}
	}
	if !sliceContains(res.SkippedKeys, "SHARED_KEY") {
		t.Errorf("expected SHARED_KEY skipped, got %v", res.SkippedKeys)
	}
	rawSynced, err := os.ReadFile(filepath.Join(syncRepo, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawSynced), "SHARED_KEY=existing\n\n# Added by Zenit Ops EnvVault\n") {
		t.Errorf("expected newline separator before appended block, got:\n%s", string(rawSynced))
	}
	if !strings.Contains(string(rawSynced), "DUP_KEY=\n") {
		t.Errorf("expected secret-like DUP_KEY to remain empty, got:\n%s", string(rawSynced))
	}
	if !strings.Contains(string(rawSynced), "DUP_HOST=sample.local\n") {
		t.Errorf("expected later hint from .env.sample to fill empty DUP_HOST, got:\n%s", string(rawSynced))
	}

	// SyncToExample error and edge paths.
	if _, err := SyncToExample(""); err == nil {
		t.Errorf("expected SyncToExample error for empty repoPath")
	}
	if _, err := SyncToExample(filepath.Join(repo, ".git")); err == nil {
		t.Errorf("expected SyncToExample error for protected repoPath")
	}
	if _, err := SyncToExample(filepath.Join(repo, "does-not-exist")); err == nil {
		t.Errorf("expected SyncToExample error for missing repo")
	}
	dirExRepo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dirExRepo, ".env.example"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := SyncToExample(dirExRepo); err == nil {
		t.Errorf("expected SyncToExample error when .env.example is a directory")
	}
	symExRepo := t.TempDir()
	outsideEx := filepath.Join(t.TempDir(), ".env.example")
	if err := os.Symlink(outsideEx, filepath.Join(symExRepo, ".env.example")); err != nil {
		t.Fatal(err)
	}
	if _, err := SyncToExample(symExRepo); err == nil {
		t.Errorf("expected SyncToExample error when .env.example symlinks outside repo")
	}
	// Existing .env.example without trailing newline, plus duplicate local keys across .env and .env.local.
	noNLRepo := t.TempDir()
	writeTestFile(t, filepath.Join(noNLRepo, ".env.example"), "BASE=1")
	writeTestFile(t, filepath.Join(noNLRepo, ".env"), "BASE=2\nEXTRA=val\n")
	writeTestFile(t, filepath.Join(noNLRepo, ".env.local"), "EXTRA=override\nLOCAL_ONLY=secret\n")
	exRes, err := SyncToExample(noNLRepo)
	if err != nil {
		t.Fatalf("SyncToExample no-newline failed: %v", err)
	}
	if len(exRes.AddedKeys) != 2 || !sliceContains(exRes.AddedKeys, "EXTRA") || !sliceContains(exRes.AddedKeys, "LOCAL_ONLY") {
		t.Errorf("unexpected SyncToExample AddedKeys: %v", exRes.AddedKeys)
	}
	exContent, err := os.ReadFile(filepath.Join(noNLRepo, ".env.example"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(exContent), "BASE=1\n\n# Added by Zenit Ops EnvVault\nEXTRA=\nLOCAL_ONLY=\n") {
		t.Errorf("unexpected .env.example content:\n%s", string(exContent))
	}

	// Permission-based read/write errors (skipped on Windows or root).
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		permRepo := t.TempDir()
		writeTestFile(t, filepath.Join(permRepo, ".gitignore"), ".env\n.env.local\n")
		unreadable := filepath.Join(permRepo, ".env")
		writeTestFile(t, unreadable, "A=1\n")
		if err := os.Chmod(unreadable, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(unreadable, 0o600) })

		if err := SetVariable(permRepo, SetVarRequest{Key: "A", Value: "2"}); err == nil {
			t.Errorf("expected SetVariable read error on unreadable .env")
		}
		if err := DeleteVariable(permRepo, ".env", "A"); err == nil {
			t.Errorf("expected DeleteVariable read error on unreadable .env")
		}
		if _, err := SyncMissing(permRepo, nil, SyncRequest{Keys: []string{"B"}}); err == nil {
			t.Errorf("expected SyncMissing read error on unreadable .env")
		}
		if err := os.Chmod(unreadable, 0o600); err != nil {
			t.Fatal(err)
		}

		// Read-only repo dir forces write failures in SetVariable, DeleteVariable, and SyncMissing.
		if err := os.Chmod(permRepo, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(permRepo, 0o755) })
		if err := SetVariable(permRepo, SetVarRequest{Key: "A", Value: "2"}); err == nil {
			t.Errorf("expected SetVariable write error on read-only repo")
		}
		if err := DeleteVariable(permRepo, ".env", "A"); err == nil {
			t.Errorf("expected DeleteVariable write error on read-only repo")
		}
		if _, err := SyncMissing(permRepo, nil, SyncRequest{Keys: []string{"B"}}); err == nil {
			t.Errorf("expected SyncMissing write error on read-only repo")
		}
		if err := os.Chmod(permRepo, 0o755); err != nil {
			t.Fatal(err)
		}

		// Unreadable .gitignore and .env.example.
		giPath := filepath.Join(permRepo, ".gitignore")
		if err := os.Chmod(giPath, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(giPath, 0o644) })
		if _, err := ensureGitIgnoreEntries(permRepo, ".env"); err == nil {
			t.Errorf("expected ensureGitIgnoreEntries read error on unreadable .gitignore")
		}

		exPath := filepath.Join(permRepo, ".env.example")
		writeTestFile(t, exPath, "A=\n")
		if err := os.Chmod(exPath, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(exPath, 0o644) })
		if _, err := SyncToExample(permRepo); err == nil {
			t.Errorf("expected SyncToExample read error on unreadable .env.example")
		}
	}
}

func TestScanWorkspaceGitIgnoreScannerAndScoringEdges(t *testing.T) {
	// Invalid/missing workspace path produces safe empty report.
	emptyReport := ScanWorkspace(config.Workspace{ID: "ws-none", Path: filepath.Join(t.TempDir(), "missing")}, nil)
	if emptyReport.GitIgnoreSafe || len(emptyReport.Recommendations) == 0 {
		t.Errorf("unexpected missing-workspace report: %+v", emptyReport)
	}

	// Healthy workspace gets score 100 and healthy recommendation.
	healthyRepo := t.TempDir()
	writeTestFile(t, filepath.Join(healthyRepo, ".gitignore"), ".env\n.env.local\n")
	writeTestFile(t, filepath.Join(healthyRepo, ".env.example"), "PORT=3000\n")
	writeTestFile(t, filepath.Join(healthyRepo, ".env"), "PORT=3000\n")
	healthyReport := ScanWorkspace(config.Workspace{ID: "ws-ok", Path: healthyRepo}, nil)
	if healthyReport.HealthScore != 100 || !healthyReport.GitIgnoreSafe {
		t.Errorf("expected healthy score 100, got %+v", healthyReport)
	}
	if len(healthyReport.Recommendations) != 1 || !strings.Contains(healthyReport.Recommendations[0], "gesund") {
		t.Errorf("expected healthy recommendation, got %v", healthyReport.Recommendations)
	}

	// Repo without .env.example (only local .env), extra example/local files, dir named .env.sub,
	// negation in .gitignore, secret value under non-secret key, MCP spec fallbacks, and external layer.
	repo := t.TempDir()
	externalLayer := t.TempDir()
	writeTestFile(t, filepath.Join(repo, ".gitignore"), strings.Join([]string{
		"# comment",
		"",
		"!",
		"/",
		".env*",
		"!.env.unignored",
		"/ignored_root.txt",
		"logs/*.log",
	}, "\n")+"\n")
	synGHP := "ghp_" + "AbCdEfGhIj1234567890KlMn"
	writeTestFile(t, filepath.Join(repo, ".env"), "LOCAL_PRESENT=ok\nLOCAL_EMPTY=\nPLAIN_KEY_HOLDING_SECRET="+synGHP+"\n")
	writeTestFile(t, filepath.Join(repo, ".env.unignored"), "EXPOSED=1\n")
	if err := os.MkdirAll(filepath.Join(repo, ".env.subdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Files that scanner must skip: lockfile, binary ext, symlink, gitignored, empty, oversized.
	writeTestFile(t, filepath.Join(repo, "go.sum"), synGHP+"\n")
	writeTestFile(t, filepath.Join(repo, "img.png"), synGHP+"\n")
	writeTestFile(t, filepath.Join(repo, "ignored_root.txt"), synGHP+"\n")
	writeTestFile(t, filepath.Join(repo, "logs", "app.log"), synGHP+"\n")
	writeTestFile(t, filepath.Join(repo, "empty.txt"), "")
	writeTestFile(t, filepath.Join(repo, "huge.txt"), strings.Repeat("x", maxScanFileBytes+1))
	if err := os.Symlink(filepath.Join(repo, ".env"), filepath.Join(repo, "env_link.txt")); err != nil {
		t.Fatal(err)
	}
	// Non-UTF8 binary file without NUL byte.
	if err := os.WriteFile(filepath.Join(repo, "bad_utf8.txt"), []byte{0xff, 0xfe, 0xfd}, 0o644); err != nil {
		t.Fatal(err)
	}
	// External layer with empty Name (falls back to ID) and a secret leak to test formatFindingPath.
	writeTestFile(t, filepath.Join(externalLayer, ".env.staging.example"), "STAGE_VAR=\n")
	writeTestFile(t, filepath.Join(externalLayer, ".env.staging"), "STAGE_VAR=\n")
	writeTestFile(t, filepath.Join(externalLayer, "ext.go"), "package ext\nvar s = \""+synGHP+"\"\n")
	// Duplicate symlink layer pointing at repo should be deduplicated.
	dupLink := filepath.Join(t.TempDir(), "dup-repo")
	if err := os.Symlink(repo, dupLink); err != nil {
		t.Fatal(err)
	}

	ws := config.Workspace{
		ID:   "ws-edges",
		Path: repo,
		Layers: []config.LayerConfig{
			{ID: "ext-id", Name: "", Path: externalLayer},
			{ID: "dup", Name: "Dup", Path: dupLink},
			{ID: "protected", Name: "Git", Path: ".git"},
			{ID: "missing", Name: "Missing", Path: "does-not-exist"},
		},
	}
	mcpSpecs := []envarch.MCPServerSpec{
		{ID: "", Name: "NamedServer", RequiredEnv: []string{"REQ_FROM_NAMED", "INVALID KEY"}},
		{ID: "", Name: "", RequiredEnv: []string{"REQ_FROM_ANON"}},
	}
	report := ScanWorkspace(ws, mcpSpecs)
	if report.GitIgnoreSafe {
		t.Errorf("expected GitIgnoreSafe == false due to !.env.unignored negation")
	}
	byKey := map[string]EnvVarEntry{}
	for _, v := range report.Variables {
		byKey[v.Key] = v
	}
	if byKey["LOCAL_PRESENT"].Status != "present" || byKey["LOCAL_EMPTY"].Status != "empty" {
		t.Errorf("unexpected local-only var statuses: present=%+v empty=%+v", byKey["LOCAL_PRESENT"], byKey["LOCAL_EMPTY"])
	}
	if !byKey["PLAIN_KEY_HOLDING_SECRET"].IsSecret {
		t.Errorf("expected secret value in non-secret key to mark IsSecret=true")
	}
	if byKey["STAGE_VAR"].LayerName != "ext-id" || byKey["STAGE_VAR"].Status != "empty" {
		t.Errorf("unexpected STAGE_VAR: %+v", byKey["STAGE_VAR"])
	}
	if !sliceContains(byKey["REQ_FROM_NAMED"].Sources, "mcp:NamedServer") {
		t.Errorf("expected mcp:NamedServer source, got %v", byKey["REQ_FROM_NAMED"].Sources)
	}
	if !sliceContains(byKey["REQ_FROM_ANON"].Sources, "mcp") {
		t.Errorf("expected fallback mcp source, got %v", byKey["REQ_FROM_ANON"].Sources)
	}
	foundExtFinding := false
	for _, f := range report.SecretFindings {
		if f.File == "ext-id/ext.go" {
			foundExtFinding = true
		}
		if f.File == "go.sum" || f.File == "img.png" || f.File == "ignored_root.txt" || f.File == "logs/app.log" || f.File == "env_link.txt" || f.File == "huge.txt" {
			t.Errorf("scanner should have skipped %s", f.File)
		}
	}
	if !foundExtFinding {
		t.Errorf("expected external layer finding ext-id/ext.go, got %+v", report.SecretFindings)
	}
	foundSuggestExample := false
	for _, r := range report.Recommendations {
		if strings.Contains(r, ".env.example") {
			foundSuggestExample = true
		}
	}
	if !foundSuggestExample {
		t.Errorf("expected .env.example suggestion in recommendations: %v", report.Recommendations)
	}

	// Secret scanner limit <= 0, scanFileLimit <= 0, mid-file truncation, and cross-target truncation.
	if f, trunc := scanRepoForSecrets(repo, repo, "", nil, gitIgnoreMatcher{}, 0); f != nil || !trunc {
		t.Errorf("expected nil,true for limit<=0, got (%v, %v)", f, trunc)
	}
	origLimit := scanFileLimit
	scanFileLimit = 0
	t.Cleanup(func() { scanFileLimit = origLimit })
	if findings, _ := scanRepoForSecrets(externalLayer, "", "", nil, gitIgnoreMatcher{}, 10); len(findings) != 1 || findings[0].File != "ext.go" {
		t.Errorf("expected ext.go finding with scanFileLimit<=0 fallback, got %+v", findings)
	}

	capRepo := t.TempDir()
	writeTestFile(t, filepath.Join(capRepo, ".gitignore"), ".env\n")
	synLine := fmt.Sprintf("const k = %q\n", synGHP)
	writeTestFile(t, filepath.Join(capRepo, "a.go"), strings.Repeat(synLine, maxSecretFindings+5))
	writeTestFile(t, filepath.Join(capRepo, "b.go"), synLine)
	capLayer := t.TempDir()
	writeTestFile(t, filepath.Join(capLayer, "c.go"), synLine)
	capReport := ScanWorkspace(config.Workspace{
		ID:     "ws-cap",
		Path:   capRepo,
		Layers: []config.LayerConfig{{ID: "l2", Path: capLayer}},
	}, nil)
	if !capReport.ScanTruncated || len(capReport.SecretFindings) != maxSecretFindings {
		t.Errorf("expected truncated report at %d findings, got truncated=%v len=%d", maxSecretFindings, capReport.ScanTruncated, len(capReport.SecretFindings))
	}

	// isBinaryData boundary with valid multi-byte UTF-8 rune split across byte 512.
	splitUTF8 := append([]byte(strings.Repeat("a", 511)), []byte("ä")...)
	if isBinaryData(splitUTF8) {
		t.Errorf("valid multi-byte UTF-8 split across byte 512 should not be classified as binary")
	}

	// redactSecretSnippet: leading delimiter on api_secret_key and >96-char truncation.
	synSK := "sk-" + "LiveTestLeak1234567890ABCDEF"
	snip := redactSecretSnippet(strings.Repeat("p", 80) + "=" + synSK + strings.Repeat("z", 30))
	if strings.Contains(snip, synSK) || len([]rune(snip)) != 96 || !strings.HasSuffix(snip, "...") {
		t.Errorf("unexpected redacted snippet: %q (len=%d)", snip, len([]rune(snip)))
	}
	if got := redactSecretSnippet("token=" + synSK); !strings.HasPrefix(got, "token=sk-L••••[REDACTED]") {
		t.Errorf("expected preserved delimiter in redactSecretSnippet, got %q", got)
	}

	// computeHealthScore clamping and medium severity penalty.
	score := computeHealthScore(10, 10, true, []SecretFinding{{Severity: "medium"}})
	// 100 - 40 (missing cap) - 20 (empty cap) - 10 (medium) = 30
	if score != 30 {
		t.Errorf("computeHealthScore = %d, want 30", score)
	}
	if got := computeHealthScore(0, 0, true, nil); got != 100 {
		t.Errorf("computeHealthScore clean = %d, want 100", got)
	}

	// statusSortOrder covers unknown status and sortVariables tie-breaking.
	vars := []EnvVarEntry{
		{Key: "Z", Status: "unknown", LayerName: "b"},
		{Key: "B", Status: "unknown", LayerName: "a"},
		{Key: "A", Status: "unknown", LayerName: "a"},
		{Key: "X", Status: "extra"},
		{Key: "P", Status: "present"},
		{Key: "O", Status: "process_only"},
		{Key: "E", Status: "empty"},
		{Key: "M", Status: "missing"},
	}
	sortVariables(vars)
	wantOrder := []string{"M", "E", "O", "P", "X", "A", "B", "Z"}
	for i, wk := range wantOrder {
		if vars[i].Key != wk {
			t.Errorf("sortVariables[%d] = %s, want %s (%+v)", i, vars[i].Key, wk, vars)
		}
	}

	// listGitTrackedEnvFiles inside non-git dir returns empty map.
	if tracked := listGitTrackedEnvFiles(t.TempDir()); len(tracked) != 0 {
		t.Errorf("expected empty tracked map for non-git dir, got %v", tracked)
	}

	// gitIgnoreMatcher matches unanchored pattern against nested full path.
	matcher := gitIgnoreMatcher{rules: []gitIgnoreRule{{pattern: "sub/*.env", anchored: false}}}
	if !matcher.isIgnored("sub/app.env") {
		t.Errorf("expected unanchored pattern to match nested relative path")
	}

	// loadGitIgnoreMatcher matches directory rules (trailing slash) for directories and descendants,
	// respects anchoring, avoids prefix collisions, and supports negation.
	giRepo := t.TempDir()
	writeTestFile(t, filepath.Join(giRepo, ".gitignore"), strings.Join([]string{
		"build/",
		"logs/",
		"!logs/keep.log",
		"/rootonly/",
		"sub/cache/",
		"*.secret",
		"!keep.secret",
	}, "\n")+"\n")
	m := loadGitIgnoreMatcher(giRepo)
	cases := []struct {
		rel  string
		want bool
	}{
		{"a.secret", true},
		{"keep.secret", false},
		{"build", true},
		{"build/out.js", true},
		{"logs", true},
		{"logs/app.log", true},
		{"logs/nested/app.log", true},
		{"pkg/logs/app.log", true},
		{"logs/keep.log", false},
		{"logs_backup/app.log", false},
		{"rootonly", true},
		{"rootonly/file.txt", true},
		{"nested/rootonly/file.txt", false},
		{"sub/cache", true},
		{"sub/cache/item.bin", true},
		{"other/sub/cache/item.bin", false},
	}
	for _, tc := range cases {
		if got := m.isIgnored(tc.rel); got != tc.want {
			t.Errorf("isIgnored(%q) = %v, want %v", tc.rel, got, tc.want)
		}
	}
}

func evalRealPath(t *testing.T, p string) string {
	t.Helper()
	realP, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", p, err)
	}
	return filepath.Clean(realP)
}
