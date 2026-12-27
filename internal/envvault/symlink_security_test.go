package envvault

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestCollectScanTargetsRejectsSymlinkedProtectedDirAndStoresRealPath(t *testing.T) {
	base := t.TempDir()
	wsDir := filepath.Join(base, "ws")
	protectedDir := filepath.Join(base, ".ssh")
	realLayer := filepath.Join(base, "real-layer")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(protectedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(realLayer, 0o755); err != nil {
		t.Fatal(err)
	}

	synGHP := "ghp_" + "AbCdEfGhIj1234567890KlMn"
	writeTestFile(t, filepath.Join(wsDir, ".gitignore"), ".env\n.env.local\n")
	writeTestFile(t, filepath.Join(protectedDir, ".env"), "SSH_DIR_VAR=should_not_appear\n")
	writeTestFile(t, filepath.Join(protectedDir, "notes.txt"), "TOKEN="+synGHP+"\n")
	writeTestFile(t, filepath.Join(realLayer, ".env"), "LAYER_VAR=ok\n")

	linkToProtected := filepath.Join(wsDir, "layer-protected")
	if err := os.Symlink(protectedDir, linkToProtected); err != nil {
		t.Fatal(err)
	}
	linkToReal := filepath.Join(wsDir, "layer-real")
	if err := os.Symlink(realLayer, linkToReal); err != nil {
		t.Fatal(err)
	}

	ws := config.Workspace{
		ID:   "ws-sym",
		Path: wsDir,
		Layers: []config.LayerConfig{
			{ID: "prot", Name: "Protected", Path: linkToProtected},
			{ID: "real", Name: "Real", Path: linkToReal},
		},
	}

	targets := collectScanTargets(ws)
	if len(targets) != 2 {
		t.Fatalf("expected 2 targets (ws + real layer), got %d: %+v", len(targets), targets)
	}
	wantRealLayer := evalRealPath(t, realLayer)
	if targets[1].repoPath != wantRealLayer {
		t.Errorf("targets[1].repoPath = %q, want resolved realPath %q", targets[1].repoPath, wantRealLayer)
	}

	report := ScanWorkspace(ws, nil)
	for _, v := range report.Variables {
		if v.Key == "SSH_DIR_VAR" {
			t.Errorf("ScanWorkspace leaked variable from symlinked protected directory: %+v", v)
		}
	}
	if len(report.SecretFindings) != 0 {
		t.Errorf("ScanWorkspace leaked secret findings from symlinked protected directory: %+v", report.SecretFindings)
	}
}

func TestDiscoverEnvFilesSkipsSymlinkedEnvFiles(t *testing.T) {
	repo := t.TempDir()
	outside := t.TempDir()

	writeTestFile(t, filepath.Join(repo, ".gitignore"), ".env\n.env.local\n")
	writeTestFile(t, filepath.Join(outside, "secret.env"), "LEAKED_ENV_KEY=outside_value\n")
	writeTestFile(t, filepath.Join(outside, "example.env"), "LEAKED_EXAMPLE_KEY=hint\n")
	writeTestFile(t, filepath.Join(repo, ".env"), "REAL_KEY=1\n")

	if err := os.Symlink(filepath.Join(outside, "secret.env"), filepath.Join(repo, ".env.local")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.env"), filepath.Join(repo, ".env.production")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "example.env"), filepath.Join(repo, ".env.sample")); err != nil {
		t.Fatal(err)
	}

	discovered := discoverEnvFiles(repo, true)
	for _, f := range discovered {
		if (f.relPath == ".env.local" || f.relPath == ".env.production" || f.relPath == ".env.sample") && f.exists {
			t.Errorf("discoverEnvFiles should skip symlinked env file %q, got %+v", f.relPath, discovered)
		}
	}

	report := ScanWorkspace(config.Workspace{ID: "ws-env-sym", Path: repo}, nil)
	for _, v := range report.Variables {
		if v.Key == "LEAKED_ENV_KEY" || v.Key == "LEAKED_EXAMPLE_KEY" {
			t.Errorf("ScanWorkspace read symlinked env file variable %+v", v)
		}
	}

	res, err := SyncToExample(repo)
	if err != nil {
		t.Fatalf("SyncToExample failed: %v", err)
	}
	if sliceContains(res.AddedKeys, "LEAKED_ENV_KEY") {
		t.Errorf("SyncToExample should not include keys from symlinked local env file: %+v", res)
	}
}

func TestSymlinkedProtectedRepoAndInternalParentRejected(t *testing.T) {
	base := t.TempDir()
	protectedDir := filepath.Join(base, ".git")
	if err := os.MkdirAll(protectedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	synGHP := "ghp_" + "AbCdEfGhIj1234567890KlMn"
	writeTestFile(t, filepath.Join(protectedDir, "leak.txt"), "TOKEN="+synGHP+"\n")

	linkToProtected := filepath.Join(base, "repo-link")
	if err := os.Symlink(protectedDir, linkToProtected); err != nil {
		t.Fatal(err)
	}

	if _, _, _, err := resolveSafeEnvTargetInRoot(linkToProtected, ".env"); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("resolveSafeEnvTargetInRoot err = %v, want ErrProtectedPath", err)
	}
	if _, err := ensureGitIgnoreEntries(linkToProtected, ".env"); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("ensureGitIgnoreEntries err = %v, want ErrProtectedPath", err)
	}
	if _, err := SyncToExample(linkToProtected); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("SyncToExample err = %v, want ErrProtectedPath", err)
	}
	if findings, _ := scanRepoForSecrets(linkToProtected, "", "", nil, gitIgnoreMatcher{}, 10); len(findings) != 0 {
		t.Errorf("scanRepoForSecrets should reject symlinked protected repo, got %+v", findings)
	}

	// Symlinked parent directory even pointing inside repo must be rejected by resolveSafeEnvTargetInRoot.
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "real-sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, "real-sub"), filepath.Join(repo, "sub-link-abs")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real-sub", filepath.Join(repo, "sub-link-rel")); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"sub-link-abs/.env", "sub-link-rel/.env"} {
		if _, _, _, err := resolveSafeEnvTargetInRoot(repo, target); err == nil {
			t.Errorf("expected resolveSafeEnvTargetInRoot to reject symlink parent %q", target)
		}
	}

	// Internal absolute symlink target file must be rejected directly by resolveSafeEnvTargetInRoot.
	writeTestFile(t, filepath.Join(repo, ".env.real"), "OK=1\n")
	if err := os.Symlink(filepath.Join(repo, ".env.real"), filepath.Join(repo, ".env.abs")); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := resolveSafeEnvTargetInRoot(repo, ".env.abs"); err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Errorf("expected resolveSafeEnvTargetInRoot to reject internal absolute symlink, got %v", err)
	}

	// Outside symlinks for .env.example and docker-compose.yml must not be read by SyncMissing or ScanWorkspace.
	outside := t.TempDir()
	writeTestFile(t, filepath.Join(outside, "ext.example"), "OUTSIDE_EX_KEY=1\n")
	writeTestFile(t, filepath.Join(outside, "compose.yml"), "services:\n  app:\n    environment:\n      - X=${OUTSIDE_COMPOSE_KEY}\n")
	syncRepo := t.TempDir()
	writeTestFile(t, filepath.Join(syncRepo, ".gitignore"), ".env\n.env.local\n")
	if err := os.Symlink(filepath.Join(outside, "ext.example"), filepath.Join(syncRepo, ".env.example")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "compose.yml"), filepath.Join(syncRepo, "docker-compose.yml")); err != nil {
		t.Fatal(err)
	}
	syncRes, err := SyncMissing(syncRepo, nil, SyncRequest{})
	if err != nil {
		t.Fatalf("SyncMissing failed: %v", err)
	}
	if len(syncRes.AddedKeys) != 0 {
		t.Errorf("SyncMissing read outside symlinked files: added %v", syncRes.AddedKeys)
	}
	scanRep := ScanWorkspace(config.Workspace{ID: "ws-compose-sym", Path: syncRepo}, nil)
	for _, v := range scanRep.Variables {
		if v.Key == "OUTSIDE_EX_KEY" || v.Key == "OUTSIDE_COMPOSE_KEY" {
			t.Errorf("ScanWorkspace read outside symlinked file variable %+v", v)
		}
	}
}
