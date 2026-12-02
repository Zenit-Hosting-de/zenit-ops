package reviewer

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestAnalyzeDiff_SecretsAndRedaction(t *testing.T) {
	rawAWS := "AKIA" + "9876543210ABCDEF"
	rawGH := "ghp_" + "AbCdEfGhIjKlMnOpQrStUvWxYz123456"
	rawGHPat := "github_pat_" + "11ABCDEFG0123456789_xyz987654321"
	rawSlack := "xoxb-" + "123456789012-987654321098-secretTokenXYZ"
	rawGeneric := "ProdLiveKey_9f8e7d6c5b4a3210"
	rawDeleted := "ghp_" + "DeletedOldTokenShouldNotBeScanned99999"

	diff := fmt.Sprintf(`diff --git a/internal/auth/client.go b/internal/auth/client.go
index 1111111..2222222 100644
--- a/internal/auth/client.go
+++ b/internal/auth/client.go
@@ -10,4 +10,11 @@ package auth
 func initCreds() {
-	oldToken := "%s"
+	keyHeader := "-----BEGIN RSA PRIVATE KEY-----"
+	awsID := "%s"
+	ghToken := "%s"
+	ghPat := "%s"
+	slackTok := "%s"
+	api_key := "%s"
 }
`, rawDeleted, rawAWS, rawGH, rawGHPat, rawSlack, rawGeneric)

	findings, changedFiles, additions, deletions, touched := AnalyzeDiff("backend", diff)
	if changedFiles != 1 {
		t.Fatalf("expected 1 changed file, got %d", changedFiles)
	}
	if additions != 6 || deletions != 1 {
		t.Fatalf("expected +6/-1, got +%d/-%d", additions, deletions)
	}
	if len(touched) != 1 || touched[0] != "internal/auth/client.go" {
		t.Fatalf("unexpected touchedPaths: %v", touched)
	}

	if len(findings) != 6 {
		t.Fatalf("expected 6 secret findings (deleted line ignored), got %d: %+v", len(findings), findings)
	}

	rawSecrets := []string{rawAWS, rawGH, rawGHPat, rawSlack, rawGeneric, rawDeleted}
	for i, f := range findings {
		if f.Severity != "critical" {
			t.Errorf("finding[%d] severity = %q, want critical", i, f.Severity)
		}
		if f.Category != "secret" {
			t.Errorf("finding[%d] category = %q, want secret", i, f.Category)
		}
		if f.Repo != "backend" || f.File != "internal/auth/client.go" {
			t.Errorf("finding[%d] unexpected location %s/%s", i, f.Repo, f.File)
		}
		if f.Line != 11+i {
			t.Errorf("finding[%d] line = %d, want %d", i, f.Line, 11+i)
		}
		if !strings.Contains(f.Snippet, "REDACTED") {
			t.Errorf("finding[%d] snippet not redacted: %q", i, f.Snippet)
		}
		for _, raw := range rawSecrets {
			if strings.Contains(f.Snippet, raw) {
				t.Errorf("finding[%d] snippet leaked raw secret %q: %q", i, raw, f.Snippet)
			}
		}
	}
}

func TestAnalyzeDiff_SecretPlaceholdersIgnored(t *testing.T) {
	diff := `diff --git a/internal/auth/config.go b/internal/auth/config.go
--- a/internal/auth/config.go
+++ b/internal/auth/config.go
@@ -1,2 +1,11 @@
 package auth
+var k1 = os.Getenv("STRIPE_API_KEY")
+const k2 = process.env.API_SECRET
+var api_key = "example_key_1234567890"
+var secret = "dummy_secret_value_1234"
+var password = "test_password_987654321"
+var token = "xxxxxxxxxxxxxxxxxxxx"
+var tokenPath = "/var/run/secrets/access_token"
+var authUrl = "https://auth.internal.local/oauth/token"
+var passwordLabel = "Bitte Passwort eingeben"
`
	findings, _, _, _, _ := AnalyzeDiff("backend", diff)
	if len(findings) != 0 {
		t.Fatalf("expected 0 findings for env lookups and placeholders, got %d: %+v", len(findings), findings)
	}
}

func TestAnalyzeDiff_ProtectedPaths(t *testing.T) {
	diff := `diff --git a/.claude/settings.json b/.claude/settings.json
--- a/.claude/settings.json
+++ b/.claude/settings.json
@@ -1,1 +1,2 @@
 {}
+{"changed": true}
diff --git a/CLAUDE.md b/CLAUDE.md
--- a/CLAUDE.md
+++ /dev/null
@@ -1,1 +0,0 @@
-# rules
diff --git a/.env.production b/.env.production
--- /dev/null
+++ b/.env.production
@@ -0,0 +1,1 @@
+PORT=8080
diff --git a/backend/.env.local b/backend/.env.local
--- /dev/null
+++ b/backend/.env.local
@@ -0,0 +1,1 @@
+DEBUG=1
diff --git a/.env.example b/.env.example
--- /dev/null
+++ b/.env.example
@@ -0,0 +1,1 @@
+PORT=8080
`
	findings, changedFiles, _, _, _ := AnalyzeDiff("app", diff)
	if changedFiles != 5 {
		t.Fatalf("expected 5 changed files, got %d", changedFiles)
	}

	protectedFiles := map[string]bool{}
	for _, f := range findings {
		if f.Category == "protection" {
			if f.Severity != "critical" {
				t.Errorf("protection finding severity = %q, want critical", f.Severity)
			}
			protectedFiles[f.File] = true
		}
	}

	for _, want := range []string{".claude/settings.json", "CLAUDE.md", ".env.production", "backend/.env.local"} {
		if !protectedFiles[want] {
			t.Errorf("expected protected path finding for %q, got %v", want, protectedFiles)
		}
	}
	if protectedFiles[".env.example"] {
		t.Errorf("did not expect .env.example to trigger protected path finding")
	}
}

func TestAnalyzeDiff_DebugLeftovers(t *testing.T) {
	diff := `diff --git a/frontend/src/app.ts b/frontend/src/app.ts
--- a/frontend/src/app.ts
+++ b/frontend/src/app.ts
@@ -5,3 +5,8 @@ export function run() {
-  console.log("removed debug line should be ignored");
+  console.log("leftover");
+  debugger;
+  // TODO(remove) clean this up before merge
 }
diff --git a/backend/worker.go b/backend/worker.go
--- a/backend/worker.go
+++ b/backend/worker.go
@@ -20,1 +20,2 @@ func work() {
+	fmt.Println("DEBUG worker payload", x)
 }
diff --git a/scripts/job.py b/scripts/job.py
--- a/scripts/job.py
+++ b/scripts/job.py
@@ -1,1 +1,2 @@
+pdb.set_trace()
`
	findings, changedFiles, _, _, _ := AnalyzeDiff("mono", diff)
	if changedFiles != 3 {
		t.Fatalf("expected 3 changed files, got %d", changedFiles)
	}
	if len(findings) != 5 {
		t.Fatalf("expected 5 debug findings, got %d: %+v", len(findings), findings)
	}
	for i, f := range findings {
		if f.Severity != "warning" || f.Category != "debug" {
			t.Errorf("finding[%d] = (%s/%s), want (warning/debug)", i, f.Severity, f.Category)
		}
		if f.Line <= 0 {
			t.Errorf("finding[%d] expected positive line number, got %d", i, f.Line)
		}
	}
}

func TestAnalyzeDiff_LargeDiffBinaryAndMinified(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("diff --git a/internal/generated.go b/internal/generated.go\n")
	sb.WriteString("--- a/internal/generated.go\n")
	sb.WriteString("+++ b/internal/generated.go\n")
	sb.WriteString("@@ -0,0 +1,405 @@\n")
	for i := 0; i < 405; i++ {
		fmt.Fprintf(&sb, "+var v%d = %d\n", i, i)
	}
	sb.WriteString("diff --git a/assets/logo.png b/assets/logo.png\n")
	sb.WriteString("Binary files a/assets/logo.png and b/assets/logo.png differ\n")
	sb.WriteString("diff --git a/web/vendor.min.js b/web/vendor.min.js\n")
	sb.WriteString("--- /dev/null\n")
	sb.WriteString("+++ b/web/vendor.min.js\n")
	sb.WriteString("@@ -0,0 +1,1 @@\n")
	sb.WriteString("+!function(){}()\n")

	findings, changedFiles, additions, _, _ := AnalyzeDiff("repo", sb.String())
	if changedFiles != 3 {
		t.Fatalf("expected 3 changed files, got %d", changedFiles)
	}
	if additions != 406 {
		t.Fatalf("expected 406 additions, got %d", additions)
	}

	foundByFile := map[string]Finding{}
	for _, f := range findings {
		if f.Category == "large_file" && f.Severity == "info" {
			foundByFile[f.File] = f
		}
	}
	for _, want := range []string{"internal/generated.go", "assets/logo.png", "web/vendor.min.js"} {
		if _, ok := foundByFile[want]; !ok {
			t.Errorf("expected info/large_file finding for %q, got %+v", want, findings)
		}
	}
}

func TestSuggestCommitMessage(t *testing.T) {
	tests := []struct {
		name      string
		paths     []string
		additions int
		deletions int
		want      string
	}{
		{
			name:      "frontend feature",
			paths:     []string{"frontend/src/a.ts", "frontend/src/b.ts", "frontend/src/c.html", "frontend/src/d.scss"},
			additions: 120,
			deletions: 18,
			want:      "feat(frontend): update 4 files (+120/-18)",
		},
		{
			name:      "pipeline tests",
			paths:     []string{"internal/pipeline/engine_test.go"},
			additions: 45,
			deletions: 5,
			want:      "test(pipeline): update engine_test.go (+45/-5)",
		},
		{
			name:      "docs only",
			paths:     []string{"README.md", "docs/architecture.md"},
			additions: 30,
			deletions: 10,
			want:      "docs: update 2 files (+30/-10)",
		},
		{
			name:      "ci workflow",
			paths:     []string{".github/workflows/ci.yml"},
			additions: 12,
			deletions: 2,
			want:      "ci: update ci.yml (+12/-2)",
		},
		{
			name:      "chore dependencies",
			paths:     []string{"go.mod", "go.sum"},
			additions: 8,
			deletions: 4,
			want:      "chore: update 2 files (+8/-4)",
		},
		{
			name:      "empty paths",
			paths:     nil,
			additions: 0,
			deletions: 0,
			want:      "chore: no pending changes",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SuggestCommitMessage(tc.paths, tc.additions, tc.deletions)
			if got != tc.want {
				t.Errorf("SuggestCommitMessage() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestScanWorkspace_RealGitRepos(t *testing.T) {
	ctx := context.Background()

	// Repo 1: committed repo with both unstaged debug leftover and staged secret
	repo1 := t.TempDir()
	mustRunGit(t, repo1, "init")
	mustRunGit(t, repo1, "config", "user.email", "test@zenit-ops.local")
	mustRunGit(t, repo1, "config", "user.name", "Zenit Test")

	mainFile := filepath.Join(repo1, "main.go")
	if err := os.WriteFile(mainFile, []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRunGit(t, repo1, "add", ".")
	mustRunGit(t, repo1, "commit", "-m", "initial")

	// Unstaged debug leftover
	if err := os.WriteFile(mainFile, []byte("package main\nimport \"fmt\"\nfunc main() {\n\tfmt.Println(\"DEBUG boot\")\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Staged secret in a new file
	secretFile := filepath.Join(repo1, "secret.go")
	if err := os.WriteFile(secretFile, []byte("package main\nconst k = \"ghp_1234567890abcdef1234567890abcdef\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRunGit(t, repo1, "add", "secret.go")

	// Repo 2: unborn HEAD (no commits yet) with staged clean file
	repo2 := t.TempDir()
	mustRunGit(t, repo2, "init")
	feDir := filepath.Join(repo2, "frontend")
	if err := os.MkdirAll(feDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(feDir, "app.ts"), []byte("export const ready = true;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRunGit(t, repo2, "add", "frontend/app.ts")

	ws := config.Workspace{
		ID:   "ws-review-1",
		Name: "Zenit Demo",
		Path: repo1,
		Layers: []config.LayerConfig{
			{ID: "backend", Name: "Backend", Path: repo1},
			{ID: "frontend", Name: "Frontend", Path: repo2},
		},
	}

	// Scan all layers
	rep, diffText, err := ScanWorkspace(ctx, ws, "")
	if err != nil {
		t.Fatalf("ScanWorkspace() error: %v", err)
	}
	if rep.WorkspaceID != "ws-review-1" {
		t.Errorf("WorkspaceID = %q, want ws-review-1", rep.WorkspaceID)
	}
	if rep.ScannedRepos != 2 {
		t.Errorf("ScannedRepos = %d, want 2", rep.ScannedRepos)
	}
	if rep.ChangedFiles != 3 {
		t.Errorf("ChangedFiles = %d, want 3", rep.ChangedFiles)
	}
	if rep.CriticalCount != 1 || rep.WarningCount != 1 {
		t.Errorf("expected 1 critical and 1 warning, got critical=%d warning=%d findings=%+v",
			rep.CriticalCount, rep.WarningCount, rep.Findings)
	}
	if rep.SafeToCommit {
		t.Errorf("expected SafeToCommit=false when critical findings exist")
	}
	if !strings.Contains(diffText, "=== Repository: Backend ===") || !strings.Contains(diffText, "=== Repository: Frontend ===") {
		t.Errorf("expected multi-repo headers in combined diff, got:\n%s", diffText)
	}

	// Scan only frontend layer (clean -> SafeToCommit == true)
	feRep, _, err := ScanWorkspace(ctx, ws, "frontend")
	if err != nil {
		t.Fatalf("ScanWorkspace(frontend) error: %v", err)
	}
	if feRep.LayerID != "frontend" || feRep.ScannedRepos != 1 || !feRep.SafeToCommit {
		t.Errorf("unexpected frontend report: %+v", feRep)
	}
	if !strings.HasPrefix(feRep.SuggestedCommit, "feat(frontend):") {
		t.Errorf("unexpected frontend suggested commit: %q", feRep.SuggestedCommit)
	}

	// Unknown layer returns error
	if _, _, err := ScanWorkspace(ctx, ws, "nonexistent"); err == nil {
		t.Errorf("expected error for unknown layer filter")
	}
}

func TestScanWorkspace_DiffTruncation16KB(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()
	mustRunGit(t, repo, "init")
	mustRunGit(t, repo, "config", "user.email", "test@zenit-ops.local")
	mustRunGit(t, repo, "config", "user.name", "Zenit Test")

	f := filepath.Join(repo, "big.txt")
	if err := os.WriteFile(f, []byte("start\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRunGit(t, repo, "add", ".")
	mustRunGit(t, repo, "commit", "-m", "init")

	var big strings.Builder
	for i := 0; i < 600; i++ {
		big.WriteString("äöüß-zeile-mit-utf8-inhalt-0123456789abcdef0123456789abcdef\n")
	}
	if err := os.WriteFile(f, []byte(big.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	ws := config.Workspace{ID: "ws-big", Name: "Big", Path: repo}
	rep, diffText, err := ScanWorkspace(ctx, ws, "")
	if err != nil {
		t.Fatalf("ScanWorkspace error: %v", err)
	}
	if len(diffText) > maxDiffBytes {
		t.Errorf("diffText len = %d, exceeds 16KB (%d)", len(diffText), maxDiffBytes)
	}
	if !utf8.ValidString(diffText) {
		t.Errorf("truncated diffText is not valid UTF-8")
	}
	if rep.InfoCount == 0 {
		t.Errorf("expected large_file info finding for 600 added lines")
	}
}

func TestBuildAIReviewPromptAndJSONContract(t *testing.T) {
	rep := Report{
		WorkspaceID:     "ws-1",
		LayerID:         "backend",
		ScannedRepos:    1,
		ChangedFiles:    2,
		Additions:       42,
		Deletions:       7,
		CriticalCount:   1,
		WarningCount:    1,
		InfoCount:       0,
		SafeToCommit:    false,
		SuggestedCommit: "feat(server): update 2 files (+42/-7)",
		Findings: []Finding{
			{
				Severity: "critical",
				Category: "secret",
				Repo:     "backend",
				File:     "auth.go",
				Line:     14,
				Message:  "GitHub Access Token im Diff erkannt",
				Snippet:  "tok := \"ghp_***REDACTED***\"",
			},
		},
	}

	prompt := BuildAIReviewPrompt(rep, "+func handler() {}")
	for _, want := range []string{
		"Senior Pre-Commit Code-Review",
		"Logikfehler",
		"Race Conditions",
		"Sicherheit",
		"API-Contract",
		"Fehlende Tests",
		"ghp_***REDACTED***",
		"+func handler() {}",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("BuildAIReviewPrompt missing %q", want)
		}
	}

	raw, err := json.Marshal(rep)
	if err != nil {
		t.Fatalf("json.Marshal(Report) failed: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	for _, key := range []string{
		"workspaceId", "layerId", "scannedRepos", "changedFiles",
		"additions", "deletions", "criticalCount", "warningCount",
		"infoCount", "safeToCommit", "suggestedCommit", "findings", "scannedAt",
	} {
		if _, ok := m[key]; !ok {
			t.Errorf("Report JSON missing expected key %q", key)
		}
	}
}

func TestScanWorkspace_UntrackedSecretsAndProtectedFiles(t *testing.T) {
	ctx := context.Background()

	t.Run("untracked .env blocks SafeToCommit", func(t *testing.T) {
		repo := t.TempDir()
		mustRunGit(t, repo, "init")
		mustRunGit(t, repo, "config", "user.email", "test@zenit-ops.local")
		mustRunGit(t, repo, "config", "user.name", "Zenit Test")
		if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# demo\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		mustRunGit(t, repo, "add", ".")
		mustRunGit(t, repo, "commit", "-m", "initial")

		// Create untracked .env (no tracked diff at all!)
		if err := os.WriteFile(filepath.Join(repo, ".env"), []byte("PORT=8080\nDATABASE_URL=postgres://localhost/app\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		ws := config.Workspace{ID: "ws-env", Name: "EnvRepo", Path: repo}
		rep, _, err := ScanWorkspace(ctx, ws, "")
		if err != nil {
			t.Fatalf("ScanWorkspace error: %v", err)
		}
		if rep.SafeToCommit {
			t.Fatalf("expected SafeToCommit == false for untracked .env, got true (findings=%+v)", rep.Findings)
		}
		if rep.CriticalCount < 1 {
			t.Fatalf("expected >= 1 critical finding for untracked .env, got %d", rep.CriticalCount)
		}
		foundProtection := false
		for _, f := range rep.Findings {
			if f.Category == "protection" && f.File == ".env" && f.Severity == "critical" {
				foundProtection = true
			}
		}
		if !foundProtection {
			t.Fatalf("expected critical protection finding for .env, got %+v", rep.Findings)
		}
	})

	t.Run("untracked file with API key and GitHub token blocks SafeToCommit", func(t *testing.T) {
		repo := t.TempDir()
		mustRunGit(t, repo, "init")
		mustRunGit(t, repo, "config", "user.email", "test@zenit-ops.local")
		mustRunGit(t, repo, "config", "user.name", "Zenit Test")
		if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		mustRunGit(t, repo, "add", ".")
		mustRunGit(t, repo, "commit", "-m", "initial")

		rawGH := "ghp_" + "UnTrackedToken1234567890abcdef1234"
		rawKey := "ProdSecretLive_9a8b7c6d5e4f3210"
		content := fmt.Sprintf("package main\nconst gh = %q\nconst api_key = %q\n", rawGH, rawKey)
		if err := os.WriteFile(filepath.Join(repo, "leaked.go"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		// Untracked private key file
		if err := os.WriteFile(filepath.Join(repo, "deploy.key"), []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		// Untracked binary file with NUL bytes containing token-like pattern should be skipped by binary guard
		binPayload := append([]byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0x00}, []byte("ghp_BinaryIgnored1234567890abcdef1234")...)
		if err := os.WriteFile(filepath.Join(repo, "asset.bin"), binPayload, 0o644); err != nil {
			t.Fatal(err)
		}
		// Untracked oversized file (> 512 KiB) should be skipped by size guard
		oversized := strings.Repeat("a", maxUntrackedFileBytes+1024) + "\nghp_OversizedIgnored1234567890abcdef\n"
		if err := os.WriteFile(filepath.Join(repo, "huge.txt"), []byte(oversized), 0o644); err != nil {
			t.Fatal(err)
		}

		ws := config.Workspace{ID: "ws-sec", Name: "SecRepo", Path: repo}
		rep, _, err := ScanWorkspace(ctx, ws, "")
		if err != nil {
			t.Fatalf("ScanWorkspace error: %v", err)
		}
		if rep.SafeToCommit {
			t.Fatalf("expected SafeToCommit == false for untracked secrets, got true")
		}

		sawLeakedSecret := false
		sawDeployKeyProtection := false
		for _, f := range rep.Findings {
			if f.File == "leaked.go" && f.Category == "secret" && f.Severity == "critical" {
				sawLeakedSecret = true
				if strings.Contains(f.Snippet, rawGH) || strings.Contains(f.Snippet, rawKey) {
					t.Errorf("snippet leaked raw secret: %q", f.Snippet)
				}
			}
			if f.File == "deploy.key" && f.Category == "protection" && f.Severity == "critical" {
				sawDeployKeyProtection = true
			}
			if (f.File == "asset.bin" || f.File == "huge.txt") && f.Category == "secret" {
				t.Errorf("binary/oversized file %s should not trigger secret scan: %+v", f.File, f)
			}
		}
		if !sawLeakedSecret {
			t.Errorf("expected secret finding for untracked leaked.go, got %+v", rep.Findings)
		}
		if !sawDeployKeyProtection {
			t.Errorf("expected protection finding for untracked deploy.key, got %+v", rep.Findings)
		}
	})
}

func mustRunGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}
