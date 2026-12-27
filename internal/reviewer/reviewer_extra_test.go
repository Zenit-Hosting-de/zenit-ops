package reviewer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestParseScanScope_ExtraEdgeCases(t *testing.T) {
	valid := []struct {
		raw       string
		wantMode  string
		wantRange string
	}{
		{raw: "", wantMode: "working"},
		{raw: "   ", wantMode: "working"},
		{raw: "WORKING", wantMode: "working"},
		{raw: "  Staged  ", wantMode: "staged"},
		{raw: "range:HEAD~1..HEAD", wantMode: "range", wantRange: "HEAD~1..HEAD"},
		{raw: "RANGE:origin/main...HEAD", wantMode: "range", wantRange: "origin/main...HEAD"},
		{raw: "range: v1.0.0..v1.1.0 ", wantMode: "range", wantRange: "v1.0.0..v1.1.0"},
	}
	for _, tc := range valid {
		mode, rspec, err := parseScanScope(tc.raw)
		if err != nil {
			t.Errorf("parseScanScope(%q) unexpected error: %v", tc.raw, err)
			continue
		}
		if mode != tc.wantMode || rspec != tc.wantRange {
			t.Errorf("parseScanScope(%q) = (%q, %q), want (%q, %q)", tc.raw, mode, rspec, tc.wantMode, tc.wantRange)
		}
	}

	invalid := []string{
		"range:",
		"range:   ",
		"range:-HEAD..HEAD",
		"range:--stat",
		"range:HEAD..",
		"range:..HEAD",
		"range:main..feature extra",
		"range:a..b;rm -rf /",
		"range:a..b$(id)",
		"range:onlyone",
		"unstaged",
	}
	for _, raw := range invalid {
		if _, _, err := parseScanScope(raw); err == nil {
			t.Errorf("parseScanScope(%q) expected error, got nil", raw)
		}
	}
}

func TestScanWorkspaceWithOptions_ExtraEdgeCases(t *testing.T) {
	// Empty layers with valid "root" filter vs invalid filter, plus non-git path.
	nonGit := t.TempDir()
	wsNonGit := config.Workspace{ID: "ws-nongit", Name: "", Path: nonGit}
	rep, diff, err := ScanWorkspaceWithOptions(nil, wsNonGit, ScanOptions{LayerFilter: "root", Scope: ""})
	if err != nil {
		t.Fatalf("expected nil error for non-git dir with root filter, got %v", err)
	}
	if rep.ScannedRepos != 0 || !rep.SafeToCommit || diff != "" {
		t.Errorf("unexpected non-git report: rep=%+v diff=%q", rep, diff)
	}
	if _, _, err := ScanWorkspaceWithOptions(context.Background(), wsNonGit, ScanOptions{LayerFilter: "missing"}); err == nil {
		t.Errorf("expected error for unknown layerFilter on workspace without layers")
	}

	// Workspace path "/" fallback name == "root"
	targets, err := resolveRepoTargets(config.Workspace{Path: "/"}, "")
	if err != nil || len(targets) != 1 || targets[0].name != "root" {
		t.Errorf("resolveRepoTargets('/') = (%+v, %v), want name=root", targets, err)
	}

	// Duplicate layer paths are deduplicated; relative & empty layer paths resolve cleanly.
	base := t.TempDir()
	subRepo := filepath.Join(base, "sub")
	if err := os.MkdirAll(subRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	mustRunGit(t, subRepo, "init")
	mustRunGit(t, subRepo, "config", "user.email", "test@zenit-ops.local")
	mustRunGit(t, subRepo, "config", "user.name", "Zenit Test")
	if err := os.WriteFile(filepath.Join(subRepo, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRunGit(t, subRepo, "add", "a.go")
	// Unborn HEAD with BOTH staged and unstaged changes (no trailing newline on file).
	if err := os.WriteFile(filepath.Join(subRepo, "a.go"), []byte("package a\n// unstaged"), 0o644); err != nil {
		t.Fatal(err)
	}

	wsDup := config.Workspace{
		ID:   "ws-dup",
		Name: "Dup",
		Path: subRepo,
		Layers: []config.LayerConfig{
			{ID: "l1", Name: "Primary", Path: ""},
			{ID: "l2", Name: "Duplicate", Path: subRepo},
		},
	}
	dupRep, dupDiff, err := ScanWorkspaceWithOptions(context.Background(), wsDup, ScanOptions{Scope: "working"})
	if err != nil {
		t.Fatalf("ScanWorkspaceWithOptions(dup) error: %v", err)
	}
	if dupRep.ScannedRepos != 1 {
		t.Errorf("expected duplicate layer path to be scanned once, got ScannedRepos=%d", dupRep.ScannedRepos)
	}
	if !strings.Contains(dupDiff, "unstaged") {
		t.Errorf("expected unborn HEAD unstaged change in diff, got:\n%s", dupDiff)
	}

	// Relative layer path resolution.
	wsRel := config.Workspace{
		ID:   "ws-rel",
		Name: "Rel",
		Path: base,
		Layers: []config.LayerConfig{
			{ID: "sub", Name: "Sub", Path: "sub"},
		},
	}
	relRep, _, err := ScanWorkspaceWithOptions(context.Background(), wsRel, ScanOptions{LayerFilter: "sub", Scope: "staged"})
	if err != nil {
		t.Fatalf("ScanWorkspaceWithOptions(rel) error: %v", err)
	}
	if relRep.ScannedRepos != 1 || relRep.ChangedFiles != 1 {
		t.Errorf("unexpected relRep: %+v", relRep)
	}

	// Home-relative path resolution (~ and ~/...).
	if home, herr := os.UserHomeDir(); herr == nil {
		if got := resolveLayerPath("/ws", "~"); got != filepath.Clean(home) {
			t.Errorf("resolveLayerPath(~) = %q, want %q", got, filepath.Clean(home))
		}
		if got := resolveLayerPath("/ws", "~/proj"); got != filepath.Clean(filepath.Join(home, "proj")) {
			t.Errorf("resolveLayerPath(~/proj) = %q, want %q", got, filepath.Clean(filepath.Join(home, "proj")))
		}
	}

	// Empty commit range & invalid commit range ref on committed repo.
	mustRunGit(t, subRepo, "add", "a.go")
	mustRunGit(t, subRepo, "commit", "-m", "c1")
	emptyRep, emptyDiff, err := ScanWorkspaceWithOptions(context.Background(), wsRel, ScanOptions{Scope: "range:HEAD..HEAD"})
	if err != nil {
		t.Fatalf("empty range scan error: %v", err)
	}
	if emptyRep.ChangedFiles != 0 || emptyDiff != "" || !emptyRep.SafeToCommit {
		t.Errorf("expected clean empty range, got rep=%+v diff=%q", emptyRep, emptyDiff)
	}

	badRefRep, badRefDiff, err := ScanWorkspaceWithOptions(context.Background(), wsRel, ScanOptions{Scope: "range:no_such_ref_1..no_such_ref_2"})
	if err != nil {
		t.Fatalf("unexpected error for non-existent git refs: %v", err)
	}
	if badRefRep.ScannedRepos != 1 || badRefRep.ChangedFiles != 0 || badRefDiff != "" || !badRefRep.SafeToCommit {
		t.Errorf("unexpected report for non-existent git refs: rep=%+v diff=%q", badRefRep, badRefDiff)
	}
}

func TestAnalyzeDiff_EmptyBinaryAndSyntheticEdges(t *testing.T) {
	// Empty and whitespace-only diffs
	for _, empty := range []string{"", "   \n\t\r\n"} {
		findings, changed, adds, dels, touched := AnalyzeDiff("repo", empty)
		if len(findings) != 0 || changed != 0 || adds != 0 || dels != 0 || len(touched) != 0 {
			t.Errorf("AnalyzeDiff(%q) expected zero results, got findings=%v changed=%d +%d/-%d touched=%v",
				empty, findings, changed, adds, dels, touched)
		}
	}

	var sb strings.Builder
	// Deleted file with +++ /dev/null
	sb.WriteString("diff --git a/old.go b/old.go\r\n")
	sb.WriteString("--- a/old.go\r\n")
	sb.WriteString("+++ /dev/null\r\n")
	sb.WriteString("@@ -1,2 +0,0 @@\r\n")
	sb.WriteString("-package old\r\n")
	sb.WriteString("-func dead() {}\r\n")
	// GIT binary patch format
	sb.WriteString("diff --git a/bin/tool.dat b/bin/tool.dat\n")
	sb.WriteString("index 0000000..1111111 100644\n")
	sb.WriteString("GIT binary patch\n")
	sb.WriteString("literal 4\n")
	sb.WriteString("LcmV+0\n")
	// Lockfile noise (> 200 added lines)
	sb.WriteString("diff --git a/go.sum b/go.sum\n")
	sb.WriteString("--- a/go.sum\n")
	sb.WriteString("+++ b/go.sum\n")
	sb.WriteString("@@ -1,0 +1,205 @@\n")
	for i := 0; i < 205; i++ {
		fmt.Fprintf(&sb, "+example.com/mod%d v1.0.0 h1:abc=\n", i)
	}
	// Synthetic file switch via +++ without preceding diff --git (flushes go.sum!)
	sb.WriteString("--- a/web/app.js\n")
	sb.WriteString("+++ b/web/app.js\n")
	sb.WriteString("@@ -1,1 +1,2 @@\n")
	sb.WriteString(" // header\n")
	sb.WriteString("+" + strings.Repeat("x", minifiedLineLength+50) + "\n")
	// Minified CSS & bundle.js detection
	sb.WriteString("diff --git a/web/theme.min.css b/web/theme.min.css\n")
	sb.WriteString("+++ b/web/theme.min.css\n")
	// Target /dev/null or "." in diff --git should not be counted
	sb.WriteString("diff --git a/x b/./\n")
	// Context and added lines with no hunk header (currentLine == 0)
	sb.WriteString("--- a/no_hunk.txt\n")
	sb.WriteString("+++ b/no_hunk.txt\n")
	sb.WriteString(" ctx\n")
	sb.WriteString("+\n")
	sb.WriteString("+   \n")
	sb.WriteString("+TODO(remove) clean me\n")

	findings, changed, adds, dels, touched := AnalyzeDiff("repo", sb.String())
	if dels != 2 {
		t.Errorf("deletions = %d, want 2", dels)
	}
	if adds != 209 {
		t.Errorf("additions = %d, want 209", adds)
	}
	if changed != 6 {
		t.Errorf("changedFiles = %d, want 6 (touched=%v)", changed, touched)
	}

	largeFiles := map[string]string{}
	sawTodo := false
	for _, f := range findings {
		if f.Category == "large_file" {
			largeFiles[f.File] = f.Message
		}
		if f.Category == "debug" && f.File == "no_hunk.txt" && f.Line == 0 {
			sawTodo = true
		}
	}
	for _, want := range []string{"bin/tool.dat", "go.sum", "web/app.js", "web/theme.min.css"} {
		if _, ok := largeFiles[want]; !ok {
			t.Errorf("expected large_file finding for %q, got %+v", want, largeFiles)
		}
	}
	if !strings.Contains(largeFiles["go.sum"], "Lockfile") {
		t.Errorf("expected Lockfile message for go.sum, got %q", largeFiles["go.sum"])
	}
	if !sawTodo {
		t.Errorf("expected debug finding with Line=0 on synthetic diff without hunk header, got %+v", findings)
	}
}

func TestAnalyzeDiff_SecretDetectionEdgeCases(t *testing.T) {
	rawPEM := "-----BEGIN EC PRIVATE KEY-----"
	rawAWS := "AKIA" + "1111222233334444"
	rawGHO := "gho_" + "AbCdEfGhIjKlMnOpQrStUvWxYz123456"
	rawGL := "glpat-" + "1234567890abcdefghij12"
	rawAnt := "sk-ant-" + "api03-1234567890abcdefghij1234"
	rawOA := "sk-" + "1234567890abcdefghij1234"
	rawStripe := "sk_live_" + "abcdef1234567890abcdef12"
	rawGCP := "AIza" + "SyB-1234567890abcdefghijklmnopqrs00"
	rawSlack := "xoxp-" + "123456789012-987654321098-abcdefgh"
	rawJWT := "eyJhbGciOiJIUzI1NiJ9." + "eyJzdWIiOiIxMjM0NTY3ODkwIn0." + "abcDEF1234567890_sig"
	rawDBPass := "UltraStr0ngDbP4ss!"
	rawFallback1 := "FallbackSecretVal_98765!"
	rawFallback2 := "PyFallbackSecret_45678!"
	rawFallback3 := "NullishFallback_123456!"
	rawEnvYaml := "YamlRealTok_9f8e7d6c5b4a"

	// Duplicate tokens on the same line should be reported only once each.
	dupLine := strings.Join([]string{
		rawPEM, rawPEM,
		rawAWS, rawAWS,
		rawGHO, rawGHO,
		rawGL, rawGL,
		rawAnt, rawAnt,
		rawOA, rawOA,
		rawStripe, rawStripe,
		rawGCP, rawGCP,
		rawSlack, rawSlack,
		rawJWT, rawJWT,
		fmt.Sprintf("redis://svc:%s@cache.internal:6379/0", rawDBPass),
		fmt.Sprintf("redis://svc:%s@cache.internal:6379/0", rawDBPass),
	}, " ")
	dupFindings := detectSecretFindings("repo", "cfg.yaml", 7, dupLine)
	if len(dupFindings) != 11 {
		t.Fatalf("expected 11 deduplicated high-confidence findings, got %d: %+v", len(dupFindings), dupFindings)
	}
	for _, f := range dupFindings {
		if strings.Contains(f.Snippet, rawDBPass) || strings.Contains(f.Snippet, rawAWS) || strings.Contains(f.Snippet, rawGHO) {
			t.Errorf("snippet leaked raw secret: %q", f.Snippet)
		}
	}

	// Defense-in-depth redaction when generic secret shares a line with a DB URI.
	mixed := fmt.Sprintf(`api_key = "MixedSecret_9876543210" // postgres://admin:%s@db.prod:5432/app`, rawDBPass)
	mixedFindings := detectSecretFindings("repo", "app.go", 12, mixed)
	if len(mixedFindings) != 2 {
		t.Fatalf("expected 2 findings (db uri + generic), got %d: %+v", len(mixedFindings), mixedFindings)
	}
	for _, f := range mixedFindings {
		if strings.Contains(f.Snippet, rawDBPass) {
			t.Errorf("mixed line snippet leaked DB password: %q", f.Snippet)
		}
		if strings.Contains(f.Snippet, "MixedSecret_9876543210") {
			t.Errorf("mixed line snippet leaked generic secret: %q", f.Snippet)
		}
	}

	// Env fallback patterns (both reEnvFallback and reEnvKeyFallback).
	fallbackLines := []string{
		fmt.Sprintf(`const api_key = os.Getenv("API_KEY") || "%s"`, rawFallback1),
		fmt.Sprintf(`token = os.environ.get("AUTH_TOKEN") or "%s"`, rawFallback2),
		fmt.Sprintf(`const v = import.meta.env.CLIENT_SECRET ?? "%s"`, rawFallback3),
		fmt.Sprintf(`const x = process.env.API_KEY || "example_placeholder_12345"`),
		fmt.Sprintf(`const y = os.getenv("SECRET_KEY") || os.getenv("BACKUP_SECRET_KEY")`),
		fmt.Sprintf(`api_key = "%s" // already covered fallback %s`, rawGHO, rawGHO),
	}
	var fbFindings []Finding
	for i, l := range fallbackLines {
		fbFindings = append(fbFindings, detectSecretFindings("repo", "env.ts", i+1, l)...)
	}
	if len(fbFindings) != 4 {
		t.Fatalf("expected 4 findings across fallback cases (3 fallbacks + 1 gho), got %d: %+v", len(fbFindings), fbFindings)
	}

	// Quoted env lookup, generic already covered, unquoted non-source terminator & code value checks.
	cfgLines := []string{
		`api_key: "process.env.MY_KEY"`,
		`api_key: "short123"`,
		`api_key: "has space inside value"`,
		`api_key: "./local/relative/path123"`,
		`api_key: "../parent/relative/path123"`,
		`api_key: "ws://internal.local:8080/token"`,
		`api_key: "wss://internal.local:8443/token"`,
		`api_key: "${ENV_API_KEY_VALUE}"`,
		`api_key: "{{ .Values.apiKey }}"`,
		`api_key: "<insert-here>"`,
		`api_key: "abababababab"`,
		`api_key: BadTermValue12345!extra`,
		`api_key: pure_alpha_identifier_value`,
		`api_key: foo.bar.baz_token_value`,
		`api_key: ` + rawEnvYaml,
	}
	var cfgFindings []Finding
	for i, l := range cfgLines {
		cfgFindings = append(cfgFindings, detectSecretFindings("repo", "deploy.yaml", i+1, l)...)
	}
	if len(cfgFindings) != 1 || !strings.Contains(cfgFindings[0].Message, "api_key") {
		t.Fatalf("expected exactly 1 finding for real unquoted yaml secret, got %d: %+v", len(cfgFindings), cfgFindings)
	}

	// DB URI weak/placeholder passwords ignored.
	for _, weakURI := range []string{
		"postgres://u:pw@db:5432/app",
		"postgres://u:${DB_PASS}@db:5432/app",
		"postgres://u:{{ .Pass }}@db:5432/app",
		"postgres://u:<password>@db:5432/app",
		"postgres://u:postgres@db:5432/app",
		"mysql://u:changeme123@db:3306/app",
		"mongodb+srv://u:admin@cluster.example/app",
	} {
		if got := detectSecretFindings("repo", "db.yaml", 1, weakURI); len(got) != 0 {
			t.Errorf("expected weak DB URI %q to be ignored, got %+v", weakURI, got)
		}
	}

	// Helper edge cases: isLikelyUnquotedCodeValue, isIdentifierToken, isTestFile, debug whitespace.
	if !isLikelyUnquotedCodeValue("   ") {
		t.Errorf("expected empty/whitespace value to be treated as unquoted code value")
	}
	if isIdentifierToken("") || isIdentifierToken("1abc") || isIdentifierToken("a-b") {
		t.Errorf("isIdentifierToken accepted invalid identifier")
	}
	if isLikelyUnquotedCodeValue("1abc.def_234567890") {
		t.Errorf("expected digit-leading dotted token with digits not to be treated as identifier chain")
	}
	if isTestFile("") {
		t.Errorf("expected isTestFile('') == false")
	}
	for _, tf := range []string{"a_test.py", "test_auth.py", "AuthTest.java", "AuthTests.java", "mod_test.rs", "src/__tests__/a.js", "fixtures/a.yaml", "testdata/a.conf"} {
		if !isTestFile(tf) {
			t.Errorf("expected isTestFile(%q) == true", tf)
		}
	}
	if got := detectDebugFindings("repo", "a.go", 1, "   \t "); len(got) != 0 {
		t.Errorf("expected nil debug findings for whitespace line, got %+v", got)
	}
	if got := normalizeDiffPath("."); got != "" {
		t.Errorf("expected normalizeDiffPath('.') == '', got %q", got)
	}
}

func TestIsProtectedPath_ExtraCases(t *testing.T) {
	if isProtectedPath("") {
		t.Errorf("expected empty path not to be protected")
	}
	protected := []string{
		".ssh/id_rsa",
		"home/.zenit-ops/config.json",
		".access_token",
		".netrc",
		".htpasswd",
		"keys/id_ed25519",
		"keys/id_ecdsa",
		"keys/id_dsa",
		".env.staging",
		"certs/app.p12",
		"certs/app.pfx",
		"certs/trust.jks",
		"certs/ca.pem",
	}
	for _, p := range protected {
		if !isProtectedPath(p) {
			t.Errorf("expected isProtectedPath(%q) == true", p)
		}
	}
	allowed := []string{".env.sample", ".env.template", ".env.dist", "src/main.go"}
	for _, p := range allowed {
		if isProtectedPath(p) {
			t.Errorf("expected isProtectedPath(%q) == false", p)
		}
	}
}

func TestScanUntrackedFiles_ExtraEdgeCases(t *testing.T) {
	// Empty path, nil context, non-git dir
	if f, c, a, p, d := ScanUntrackedFiles(nil, "r", "   "); len(f) != 0 || c != 0 || a != 0 || len(p) != 0 || d != "" {
		t.Errorf("expected empty result for blank repoPath")
	}
	nonGit := t.TempDir()
	if f, c, a, p, d := ScanUntrackedFiles(nil, "r", nonGit); len(f) != 0 || c != 0 || a != 0 || len(p) != 0 || d != "" {
		t.Errorf("expected empty result for non-git dir")
	}

	repo := t.TempDir()
	mustRunGit(t, repo, "init")
	mustRunGit(t, repo, "config", "user.email", "test@zenit-ops.local")
	mustRunGit(t, repo, "config", "user.name", "Zenit Test")

	// Clean repo with no untracked files
	if f, c, a, p, d := ScanUntrackedFiles(context.Background(), "r", repo); len(f) != 0 || c != 0 || a != 0 || len(p) != 0 || d != "" {
		t.Errorf("expected empty result for clean repo")
	}

	// Untracked minified bundle
	if err := os.WriteFile(filepath.Join(repo, "app.bundle.js"), []byte("!function(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Untracked web asset with very long line (> 2000 chars)
	if err := os.WriteFile(filepath.Join(repo, "inline.mjs"), []byte(strings.Repeat("z", minifiedLineLength+20)+"\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Untracked large text file (> 400 lines, < 512 KiB)
	var large strings.Builder
	for i := 0; i < 405; i++ {
		fmt.Fprintf(&large, "line %d\n", i)
	}
	if err := os.WriteFile(filepath.Join(repo, "big.txt"), []byte(large.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	// Untracked lockfile (> 200 lines)
	var lock strings.Builder
	for i := 0; i < 205; i++ {
		fmt.Fprintf(&lock, "pkg%d v1.0.0\n", i)
	}
	if err := os.WriteFile(filepath.Join(repo, "go.sum"), []byte(lock.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	// Untracked file > 16 KiB to exercise synthetic diff truncation cap
	if err := os.WriteFile(filepath.Join(repo, "cap.txt"), []byte(strings.Repeat("0123456789abcdef\n", 1200)), 0o644); err != nil {
		t.Fatal(err)
	}
	// Untracked symlink (should be skipped by IsRegular guard)
	_ = os.Symlink(filepath.Join(repo, "big.txt"), filepath.Join(repo, "link.txt"))

	// Untracked binary file (> 8 KiB) with NUL byte inside sniff window
	bin := append(make([]byte, 16), bytesRepeat(0x41, binarySniffBytes)...)
	bin[4] = 0x00
	if err := os.WriteFile(filepath.Join(repo, "raw.bin"), bin, 0o644); err != nil {
		t.Fatal(err)
	}

	findings, changed, adds, touched, synthDiff := ScanUntrackedFiles(context.Background(), "r", repo)
	if changed != 7 || adds == 0 || len(touched) != 7 {
		t.Fatalf("unexpected untracked summary: changed=%d adds=%d touched=%v", changed, adds, touched)
	}
	if len(synthDiff) < maxDiffBytes {
		t.Errorf("expected synthetic diff to reach maxDiffBytes cap (%d), got %d", maxDiffBytes, len(synthDiff))
	}

	byFile := map[string]string{}
	for _, f := range findings {
		if f.Category == "large_file" {
			byFile[f.File] = f.Message
		}
	}
	for _, want := range []string{"app.bundle.js", "inline.mjs", "big.txt", "go.sum", "raw.bin"} {
		if _, ok := byFile[want]; !ok {
			t.Errorf("expected large_file finding for untracked %q, got %+v", want, byFile)
		}
	}
	if !strings.Contains(byFile["go.sum"], "Lockfile") {
		t.Errorf("expected Lockfile message for untracked go.sum, got %q", byFile["go.sum"])
	}
}

func bytesRepeat(b byte, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return out
}

func TestSuggestCommitMessage_ExtraEdgeCases(t *testing.T) {
	tests := []struct {
		name  string
		paths []string
		want  string
	}{
		{
			name:  "duplicates and blanks skipped",
			paths: []string{"", ".", "src/styles.css", "./src/styles.css"},
			want:  "style(src): update styles.css (+5/-1)",
		},
		{
			name:  "tied scopes omit scope",
			paths: []string{"internal/alpha/a.go", "internal/beta/b.go"},
			want:  "feat: update 2 files (+5/-1)",
		},
		{
			name:  "two-segment internal path uses top dir",
			paths: []string{"internal/main.go"},
			want:  "feat(internal): update main.go (+5/-1)",
		},
		{
			name:  "underscore in scope sanitized to hyphen",
			paths: []string{"internal/repo_chats/service.go"},
			want:  "feat(repo-chats): update service.go (+5/-1)",
		},
		{
			name:  "gitlab ci file",
			paths: []string{".gitlab-ci.yml"},
			want:  "ci: update .gitlab-ci.yml (+5/-1)",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := SuggestCommitMessage(tc.paths, 5, 1); got != tc.want {
				t.Errorf("SuggestCommitMessage(%v) = %q, want %q", tc.paths, got, tc.want)
			}
		})
	}
}

func TestBuildAIReviewPrompt_ExtraEdgeCases(t *testing.T) {
	// Empty workspace ID, SafeToCommit=true, no findings, empty diff
	p1 := BuildAIReviewPrompt(Report{SafeToCommit: true}, "   ")
	for _, want := range []string{"Workspace: unbekannt", "Commit-Freigabe: Ja", "Keine automatischen Findings erkannt.", "(kein Diff vorhanden)"} {
		if !strings.Contains(p1, want) {
			t.Errorf("prompt missing %q:\n%s", want, p1)
		}
	}

	// Over 50 findings truncated; finding without repo, line, or snippet
	findings := make([]Finding, 55)
	for i := range findings {
		findings[i] = Finding{Severity: "info", Category: "quality", File: fmt.Sprintf("f%d.go", i), Message: "note"}
	}
	p2 := BuildAIReviewPrompt(Report{WorkspaceID: "ws-many", Findings: findings, InfoCount: 55, SafeToCommit: true}, "+x")
	if !strings.Contains(p2, "... und 5 weitere Findings.") {
		t.Errorf("expected truncation footer for 55 findings, got:\n%s", p2)
	}
}

func TestClipSnippetAndTruncateHeadUTF8(t *testing.T) {
	// Short string untouched
	if got := clipSnippet("  hello  "); got != "hello" {
		t.Errorf("clipSnippet short = %q, want hello", got)
	}
	// Long UTF-8 string truncated on rune boundary
	longUTF8 := strings.Repeat("äöü", 40) // 240 bytes, 2 bytes per rune
	clipped := clipSnippet(longUTF8)
	if !strings.HasSuffix(clipped, "...") || len(clipped) > maxSnippetBytes || !utf8.ValidString(clipped) {
		t.Errorf("invalid clipped UTF-8 snippet: len=%d valid=%v val=%q", len(clipped), utf8.ValidString(clipped), clipped)
	}

	// truncateHeadUTF8 edge cases
	if got := truncateHeadUTF8("abc", 0); got != "abc" {
		t.Errorf("truncateHeadUTF8(maxBytes=0) = %q, want abc", got)
	}
	if got := truncateHeadUTF8("abc", 10); got != "abc" {
		t.Errorf("truncateHeadUTF8(short) = %q, want abc", got)
	}
	tiny := truncateHeadUTF8(strings.Repeat("é", 50), 10)
	if !utf8.ValidString(tiny) || !strings.Contains(tiny, "Diff gekürzt") {
		t.Errorf("truncateHeadUTF8(tiny) unexpected: valid=%v val=%q", utf8.ValidString(tiny), tiny)
	}

	// fallbackString
	if got := fallbackString("  ok  ", "fb"); got != "ok" {
		t.Errorf("fallbackString = %q, want ok", got)
	}
	if got := fallbackString("   ", "fb"); got != "fb" {
		t.Errorf("fallbackString empty = %q, want fb", got)
	}
}

func TestRunGit_ErrorPath(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := runGit(ctx, t.TempDir(), "status"); err == nil {
		t.Errorf("expected error for canceled context")
	}
}
