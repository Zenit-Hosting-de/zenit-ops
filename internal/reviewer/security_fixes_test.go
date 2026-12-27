package reviewer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestLimitedBufferAndRunGitHardening(t *testing.T) {
	t.Run("limitedBuffer enforces cap and tracks truncation", func(t *testing.T) {
		b := &limitedBuffer{limit: 8}
		n, err := b.Write([]byte("12345"))
		if err != nil || n != 5 || b.Truncated() || b.String() != "12345" {
			t.Fatalf("first write unexpected: n=%d err=%v trunc=%v str=%q", n, err, b.Truncated(), b.String())
		}
		n, err = b.Write([]byte("67890"))
		if err != nil || n != 5 || !b.Truncated() || b.String() != "12345678" {
			t.Fatalf("second write unexpected: n=%d err=%v trunc=%v str=%q", n, err, b.Truncated(), b.String())
		}
		n, err = b.Write([]byte("more"))
		if err != nil || n != 4 || !b.Truncated() || b.String() != "12345678" {
			t.Fatalf("third write unexpected: n=%d err=%v trunc=%v str=%q", n, err, b.Truncated(), b.String())
		}

		zero := &limitedBuffer{limit: 0}
		n, err = zero.Write([]byte("x"))
		if err != nil || n != 1 || !zero.Truncated() || zero.String() != "" {
			t.Fatalf("zero buffer unexpected: n=%d err=%v trunc=%v str=%q", n, err, zero.Truncated(), zero.String())
		}
	})

	t.Run("runGit preserves context cancellation and rejects protected root", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := runGit(ctx, t.TempDir(), "status")
		if err == nil {
			t.Fatal("expected error for canceled context")
		}
		if !errors.Is(err, context.Canceled) && !strings.Contains(err.Error(), "signal: killed") {
			t.Errorf("expected context cancellation error, got: %v", err)
		}

		protectedRoot := filepath.Join(t.TempDir(), ".ssh")
		if err := os.MkdirAll(protectedRoot, 0o700); err != nil {
			t.Fatal(err)
		}
		_, err = runGit(context.Background(), protectedRoot, "status")
		if !errors.Is(err, config.ErrProtectedPath) {
			t.Fatalf("expected ErrProtectedPath from runGit on .ssh root, got: %v", err)
		}
	})

	t.Run("runGit caps large stdout without error or OOM", func(t *testing.T) {
		repo := t.TempDir()
		mustRunGit(t, repo, "init")
		mustRunGit(t, repo, "config", "user.email", "test@zenit-ops.local")
		mustRunGit(t, repo, "config", "user.name", "Zenit Test")
		// Create a file slightly larger than maxGitStdoutBytes (4 MiB).
		bigContent := strings.Repeat("a", maxGitStdoutBytes+128*1024)
		if err := os.WriteFile(filepath.Join(repo, "big.txt"), []byte(bigContent), 0o644); err != nil {
			t.Fatal(err)
		}
		mustRunGit(t, repo, "add", "big.txt")
		mustRunGit(t, repo, "commit", "-m", "big")

		out, err := runGit(context.Background(), repo, "show", "HEAD:big.txt")
		if err != nil {
			t.Fatalf("expected bounded stdout without error, got: %v", err)
		}
		if len(out) != maxGitStdoutBytes {
			t.Fatalf("expected stdout capped at %d bytes, got %d", maxGitStdoutBytes, len(out))
		}
	})
}

func TestProtectedRepoRootRejected(t *testing.T) {
	base := t.TempDir()
	realProtected := filepath.Join(base, ".zenit-ops")
	if err := os.MkdirAll(realProtected, 0o700); err != nil {
		t.Fatal(err)
	}
	mustRunGit(t, realProtected, "init")
	if err := os.WriteFile(filepath.Join(realProtected, "leaked.go"), []byte("package x\nconst k = \"ghp_ProtectedRoot1234567890abcdef1234\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	symlinkToProtected := filepath.Join(base, "safe-alias")
	if err := os.Symlink(realProtected, symlinkToProtected); err != nil {
		t.Fatalf("symlink failed: %v", err)
	}

	danglingToProtected := filepath.Join(base, "dangling-alias")
	if err := os.Symlink(filepath.Join(base, ".ssh"), danglingToProtected); err != nil {
		t.Fatalf("dangling symlink failed: %v", err)
	}

	for _, tc := range []struct {
		name string
		path string
	}{
		{name: "raw protected dir", path: realProtected},
		{name: "symlink to protected dir", path: symlinkToProtected},
		{name: "dangling symlink to .ssh", path: danglingToProtected},
		{name: "relative protected segment", path: filepath.Join(".ssh", "repo")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := config.Workspace{ID: "ws-prot", Name: "Prot", Path: tc.path}
			if _, _, err := ScanWorkspaceWithOptions(context.Background(), ws, ScanOptions{Scope: "working"}); !errors.Is(err, config.ErrProtectedPath) {
				t.Errorf("ScanWorkspaceWithOptions(%q) error = %v, want ErrProtectedPath", tc.path, err)
			}

			// Layer root pointing to protected path must also be rejected even when ws.Path is safe.
			safeWS := config.Workspace{
				ID:   "ws-layer-prot",
				Name: "LayerProt",
				Path: t.TempDir(),
				Layers: []config.LayerConfig{
					{ID: "bad", Name: "Bad", Path: tc.path},
				},
			}
			if _, _, err := ScanWorkspaceWithOptions(context.Background(), safeWS, ScanOptions{Scope: "working"}); !errors.Is(err, config.ErrProtectedPath) {
				t.Errorf("ScanWorkspaceWithOptions layer(%q) error = %v, want ErrProtectedPath", tc.path, err)
			}

			findings, changed, adds, touched, synth := ScanUntrackedFiles(context.Background(), "prot", tc.path)
			if len(findings) != 0 || changed != 0 || adds != 0 || len(touched) != 0 || synth != "" {
				t.Errorf("ScanUntrackedFiles(%q) should skip protected root cleanly, got findings=%v changed=%d synth=%q", tc.path, findings, changed, synth)
			}
		})
	}
}

func TestDetectDebugFindings_RedactsAdjacentSecrets(t *testing.T) {
	rawGH := "ghp_" + "DebugLeakToken1234567890abcdef12"
	rawDBPass := "DbgDbPass98765!"
	rawGeneric := "DebugGenericKey_9a8b7c6d5e4f"
	rawFallback := "DbgFallbackSec_9a8b7c6d5e4f"
	rawYaml := "YamlDebugKey_9a8b7c6d5e4f3210"

	cases := []struct {
		file    string
		line    string
		secrets []string
	}{
		{
			file:    "web/app.ts",
			line:    fmt.Sprintf(`console.log("tok", "%s"); // api_key = "%s"`, rawGH, rawGeneric),
			secrets: []string{rawGH, rawGeneric},
		},
		{
			file:    "backend/main.go",
			line:    fmt.Sprintf(`fmt.Println("DEBUG", "postgres://admin:%s@db.internal:5432/app")`, rawDBPass),
			secrets: []string{rawDBPass},
		},
		{
			file:    "web/cfg.ts",
			line:    fmt.Sprintf(`console.log(process.env.API_SECRET || "%s")`, rawFallback),
			secrets: []string{rawFallback},
		},
		{
			file:    "deploy/cfg.yaml",
			line:    fmt.Sprintf(`api_key: %s # TODO(remove)`, rawYaml),
			secrets: []string{rawYaml},
		},
	}

	for _, tc := range cases {
		findings := detectDebugFindings("repo", tc.file, 10, tc.line)
		if len(findings) == 0 {
			t.Fatalf("expected debug finding for %s line %q", tc.file, tc.line)
		}
		for _, f := range findings {
			for _, sec := range tc.secrets {
				if strings.Contains(f.Snippet, sec) {
					t.Errorf("debug finding snippet leaked secret %q in %s: %q", sec, tc.file, f.Snippet)
				}
			}
			if !strings.Contains(f.Snippet, "REDACTED") {
				t.Errorf("expected REDACTED marker in debug finding snippet for %s: %q", tc.file, f.Snippet)
			}
		}
	}

	// Cross-secret redaction in redactLine itself (preserves the recent fix).
	cross := fmt.Sprintf(`const a = "%s"; const api_key = "%s";`, rawGH, rawGeneric)
	masked := redactLine(cross, rawGH, "ghp_***REDACTED***")
	if strings.Contains(masked, rawGH) || strings.Contains(masked, rawGeneric) {
		t.Fatalf("redactLine leaked cross-secret: %q", masked)
	}
}

func TestDiffTextAndUntrackedSyntheticDiffRedaction(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()
	mustRunGit(t, repo, "init")
	mustRunGit(t, repo, "config", "user.email", "test@zenit-ops.local")
	mustRunGit(t, repo, "config", "user.name", "Zenit Test")

	rawCtxSecret := "ghp_" + "ContextSecret1234567890abcdef1234"
	rawDelSecret := "sk-proj-" + "DeletedSecret1234567890abcdef1234"
	rawAddSecret := "AKIA" + "1234567890ABCDEF"
	rawKeyBody := "MIIEowIBAAKCAQEA0Z3VS5JJcds3xfn/ygWyF8PbnGy0AHB7"
	rawTrackedEnv := "TRACKED_ENV_SECRET_VALUE_9876543210"
	rawUntrackedGo := "ghp_" + "UntrackedGoSecret1234567890abcdef"
	rawUntrackedEnv := "UNTRACKED_ENV_SECRET_VALUE_9876543210"
	rawUntrackedPem := "UNTRACKED_PEM_BODY_SECRET_9876543210"
	rawUntrackedKey := "UNTRACKED_KEY_BODY_SECRET_9876543210"
	rawUntrackedSSH := "UNTRACKED_SSH_KEY_SECRET_9876543210"

	initial := fmt.Sprintf("package main\nconst ctxTok = %q\nconst oldTok = %q\n", rawCtxSecret, rawDelSecret)
	if err := os.WriteFile(filepath.Join(repo, "app.go"), []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".env"), []byte("INIT_ENV=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustRunGit(t, repo, "add", ".")
	mustRunGit(t, repo, "commit", "-m", "init")

	// Modify tracked files: add AWS key + PEM block, remove oldTok, keep ctxTok as context, modify tracked .env.
	updated := fmt.Sprintf("package main\nconst ctxTok = %q\nconst aws = %q\nconst pem = `\n-----BEGIN RSA PRIVATE KEY-----\n%s\n-----END RSA PRIVATE KEY-----\n`\n", rawCtxSecret, rawAddSecret, rawKeyBody)
	if err := os.WriteFile(filepath.Join(repo, "app.go"), []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".env"), []byte("APP_SECRET="+rawTrackedEnv+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Untracked non-protected file with a secret (must be detected AND redacted in synthetic diff).
	if err := os.WriteFile(filepath.Join(repo, "new_secret.go"), []byte(fmt.Sprintf("package main\nconst k = %q\n", rawUntrackedGo)), 0o644); err != nil {
		t.Fatal(err)
	}
	// Untracked protected files (must be skipped BEFORE reading or embedding into synthetic diff).
	if err := os.WriteFile(filepath.Join(repo, ".env.production"), []byte("DB_PASS="+rawUntrackedEnv+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "cert.pem"), []byte("-----BEGIN PRIVATE KEY-----\n"+rawUntrackedPem+"\n-----END PRIVATE KEY-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "server.key"), []byte(rawUntrackedKey+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "id_rsa"), []byte(rawUntrackedSSH+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ws := config.Workspace{ID: "ws-redact", Name: "Redact", Path: repo}
	rep, diffText, err := ScanWorkspaceWithOptions(ctx, ws, ScanOptions{Scope: "working"})
	if err != nil {
		t.Fatalf("ScanWorkspaceWithOptions error: %v", err)
	}
	if rep.SafeToCommit {
		t.Fatal("expected SafeToCommit=false")
	}

	allRawSecrets := []string{
		rawCtxSecret, rawDelSecret, rawAddSecret, rawKeyBody, rawTrackedEnv,
		rawUntrackedGo, rawUntrackedEnv, rawUntrackedPem, rawUntrackedKey, rawUntrackedSSH,
	}
	for _, sec := range allRawSecrets {
		if strings.Contains(diffText, sec) {
			t.Errorf("diffText leaked raw secret %q:\n%s", sec, diffText)
		}
	}
	for _, f := range rep.Findings {
		for _, sec := range allRawSecrets {
			if strings.Contains(f.Snippet, sec) {
				t.Errorf("finding snippet leaked raw secret %q: %+v", sec, f)
			}
		}
	}

	// Untracked protected files must produce ONLY critical protection findings (not read for secret/line count).
	protectedSeen := map[string]bool{}
	for _, f := range rep.Findings {
		if f.File == ".env.production" || f.File == "cert.pem" || f.File == "server.key" || f.File == "id_rsa" {
			if f.Category == "protection" && f.Severity == "critical" {
				protectedSeen[f.File] = true
			} else {
				t.Errorf("expected protected untracked file %s to be skipped before content scan, got extra finding: %+v", f.File, f)
			}
		}
	}
	for _, want := range []string{".env.production", "cert.pem", "server.key", "id_rsa"} {
		if !protectedSeen[want] {
			t.Errorf("missing protection finding for untracked %s", want)
		}
	}

	// Verify BuildAIReviewPrompt also redacts raw diff passed directly.
	rawPromptDiff := fmt.Sprintf("diff --git a/x.go b/x.go\n+++ b/x.go\n@@ -0,0 +1,4 @@\n+const k = %q\n+-----BEGIN EC PRIVATE KEY-----\n+%s\n+-----END EC PRIVATE KEY-----\n", rawAddSecret, rawKeyBody)
	prompt := BuildAIReviewPrompt(rep, rawPromptDiff)
	if strings.Contains(prompt, rawAddSecret) || strings.Contains(prompt, rawKeyBody) {
		t.Errorf("BuildAIReviewPrompt leaked raw secret from diffText:\n%s", prompt)
	}
	// Single-line BEGIN...END key block redaction.
	singleLinePEM := "const p = \"-----BEGIN RSA PRIVATE KEY-----" + rawKeyBody + "-----END RSA PRIVATE KEY-----\""
	redSingle, inKey := redactLineWithKeyState(singleLinePEM, false, false)
	if inKey || strings.Contains(redSingle, rawKeyBody) {
		t.Errorf("single-line PEM block not cleanly redacted: inKey=%v out=%q", inKey, redSingle)
	}
}

func TestReadUntrackedFileBounded_SymlinkAndTOCTOU(t *testing.T) {
	outsideDir := t.TempDir()
	outsideSecret := filepath.Join(outsideDir, "outside.txt")
	rawOutTok := "ghp_" + "OutsideSymlinkSecret1234567890abcd"
	if err := os.WriteFile(outsideSecret, []byte(rawOutTok+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	repo := t.TempDir()
	mustRunGit(t, repo, "init")
	mustRunGit(t, repo, "config", "user.email", "test@zenit-ops.local")
	mustRunGit(t, repo, "config", "user.name", "Zenit Test")

	resolvedRepo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(resolvedRepo)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	// 1. Direct file symlink pointing outside repo.
	if err := os.Symlink(outsideSecret, filepath.Join(repo, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	// 2. Directory symlink pointing outside repo.
	if err := os.Symlink(outsideDir, filepath.Join(repo, "escape_dir")); err != nil {
		t.Fatal(err)
	}
	// 3. Directory symlink pointing to protected .ssh subdir inside repo.
	sshDir := filepath.Join(repo, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "note.txt"), []byte("secret-ssh-note\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sshDir, filepath.Join(repo, "alias_dir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(".ssh", filepath.Join(repo, "rel_alias_dir")); err != nil {
		t.Fatal(err)
	}
	// 4. Oversized regular file.
	if err := os.WriteFile(filepath.Join(repo, "oversized.txt"), make([]byte, maxUntrackedFileBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	// 5. Valid regular file.
	if err := os.WriteFile(filepath.Join(repo, "ok.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Direct symlink is skipped.
	if data, _, _, err := readUntrackedFileBounded(root, resolvedRepo, "escape.txt"); err != nil || data != nil {
		t.Errorf("expected symlink escape.txt to be skipped, got data=%v err=%v", data, err)
	}
	// Parent symlink escaping repo is rejected.
	if data, _, _, err := readUntrackedFileBounded(root, resolvedRepo, "escape_dir/outside.txt"); data != nil || err == nil {
		t.Errorf("expected escape_dir/outside.txt to fail containment check, got data=%v err=%v", data, err)
	}
	// Absolute parent symlink is rejected by os.Root.Lstat as escaping root.
	if data, _, _, err := readUntrackedFileBounded(root, resolvedRepo, "alias_dir/note.txt"); data != nil || err == nil {
		t.Errorf("expected alias_dir/note.txt to be rejected by os.Root, got data=%v err=%v", data, err)
	}
	// Relative in-repo parent symlink targeting protected .ssh returns ErrProtectedPath.
	if data, _, _, err := readUntrackedFileBounded(root, resolvedRepo, "rel_alias_dir/note.txt"); data != nil || !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected rel_alias_dir/note.txt to return ErrProtectedPath, got data=%v err=%v", data, err)
	}
	// Non-local paths are skipped.
	for _, bad := range []string{"", "../outside.txt", "/etc/passwd"} {
		if data, _, _, err := readUntrackedFileBounded(root, resolvedRepo, bad); err != nil || data != nil {
			t.Errorf("expected non-local path %q to be skipped, got data=%v err=%v", bad, data, err)
		}
	}
	// Oversized file reports oversized=true without loading data.
	if data, sz, oversized, err := readUntrackedFileBounded(root, resolvedRepo, "oversized.txt"); err != nil || !oversized || data != nil || sz <= maxUntrackedFileBytes {
		t.Errorf("expected oversized=true with nil data, got len=%d sz=%d oversized=%v err=%v", len(data), sz, oversized, err)
	}
	// Valid file succeeds.
	if data, sz, oversized, err := readUntrackedFileBounded(root, resolvedRepo, "ok.txt"); err != nil || oversized || sz != 6 || string(data) != "hello\n" {
		t.Errorf("expected ok.txt read cleanly, got data=%q sz=%d oversized=%v err=%v", string(data), sz, oversized, err)
	}

	// End-to-end ScanUntrackedFiles never leaks external symlink contents.
	findings, _, _, _, synth := ScanUntrackedFiles(context.Background(), "r", repo)
	if strings.Contains(synth, rawOutTok) {
		t.Errorf("ScanUntrackedFiles synthetic diff leaked symlink target secret")
	}
	for _, f := range findings {
		if f.File == "escape.txt" && f.Category == "secret" {
			t.Errorf("ScanUntrackedFiles scanned external symlink target: %+v", f)
		}
	}
}
