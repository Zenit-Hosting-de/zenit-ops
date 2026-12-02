package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveLayerPath_ExactAndSmartSiblingResolution(t *testing.T) {
	hostingDir := t.TempDir()
	backendDir := filepath.Join(hostingDir, "zenit-backend")
	frontendDir := filepath.Join(hostingDir, "frontend")
	daemonDir := filepath.Join(hostingDir, "zenitdaemon")
	uiDir := filepath.Join(hostingDir, "zenit-ui")

	for _, d := range []string{backendDir, frontendDir, daemonDir, uiDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	_ = os.WriteFile(filepath.Join(frontendDir, "angular.json"), []byte("{}"), 0o644)
	_ = os.WriteFile(filepath.Join(daemonDir, "go.mod"), []byte("module example.com/zenitdaemon\n"), 0o644)

	// 1. Exact existing path resolves directly
	if got := ResolveLayerPath(backendDir, "../zenit-ui", "ui-lib"); got != uiDir {
		t.Fatalf("exact match: got %q, want %q", got, uiDir)
	}

	// 2. Separator-insensitive match: ../zenit-daemon -> zenitdaemon
	if got := ResolveLayerPath(backendDir, "../zenit-daemon", "daemon"); got != daemonDir {
		t.Fatalf("separator-insensitive match: got %q, want %q", got, daemonDir)
	}

	// 3. Stripped-prefix match: ../zenit-frontend -> frontend
	if got := ResolveLayerPath(backendDir, "../zenit-frontend", "frontend"); got != frontendDir {
		t.Fatalf("stripped-prefix match: got %q, want %q", got, frontendDir)
	}

	// 4. Unrelated missing path must NOT falsely match sibling repos
	wantMissing := filepath.Join(hostingDir, "does-not-exist")
	if got := ResolveLayerPath(backendDir, "../does-not-exist", ""); got != wantMissing {
		t.Fatalf("missing path must stay missing: got %q, want %q", got, wantMissing)
	}
}

func TestResolveLayerPath_CaseInsensitiveAndParentOvershoot(t *testing.T) {
	root := t.TempDir()
	panelDir := filepath.Join(root, "Zenit-Frontend")
	if err := os.MkdirAll(panelDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	backendDir := filepath.Join(root, "Zenit-Backend")
	if err := os.MkdirAll(backendDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// Case-insensitive sibling match
	if got := ResolveLayerPath(backendDir, "../zenit-frontend", "frontend"); got != panelDir {
		t.Fatalf("case-insensitive sibling: got %q, want %q", got, panelDir)
	}

	// Parent overshoot: wsBase is already root, rawPath is ../zenit-frontend -> finds root/Zenit-Frontend
	if got := ResolveLayerPath(root, "../zenit-frontend", "frontend"); got != panelDir {
		t.Fatalf("parent overshoot: got %q, want %q", got, panelDir)
	}
}

func TestResolveLayerPath_RoleAliasMatch(t *testing.T) {
	root := t.TempDir()
	backendDir := filepath.Join(root, "api")
	panelDir := filepath.Join(root, "zenit-panel")
	for _, d := range []string{backendDir, panelDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	_ = os.WriteFile(filepath.Join(panelDir, "angular.json"), []byte("{}"), 0o644)

	if got := ResolveLayerPath(backendDir, "../zenit-frontend", "frontend"); got != panelDir {
		t.Fatalf("role alias match: got %q, want %q", got, panelDir)
	}
}
