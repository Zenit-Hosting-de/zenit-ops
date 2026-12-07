package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveLayerPath_ExactAndSmartSiblingResolution(t *testing.T) {
	hostingDir := t.TempDir()
	backendDir := filepath.Join(hostingDir, "acme-backend")
	frontendDir := filepath.Join(hostingDir, "frontend")
	daemonDir := filepath.Join(hostingDir, "nodedaemon")
	uiDir := filepath.Join(hostingDir, "acme-ui")

	for _, d := range []string{backendDir, frontendDir, daemonDir, uiDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	_ = os.WriteFile(filepath.Join(frontendDir, "angular.json"), []byte("{}"), 0o644)
	_ = os.WriteFile(filepath.Join(daemonDir, "go.mod"), []byte("module example.com/nodedaemon\n"), 0o644)

	// 1. Exact existing path resolves directly
	if got := ResolveLayerPath(backendDir, "../acme-ui", "ui-lib"); got != uiDir {
		t.Fatalf("exact match: got %q, want %q", got, uiDir)
	}

	// 2. Separator-insensitive match: ../node-daemon -> nodedaemon
	if got := ResolveLayerPath(backendDir, "../node-daemon", "daemon"); got != daemonDir {
		t.Fatalf("separator-insensitive match: got %q, want %q", got, daemonDir)
	}

	// 3. Stripped-prefix match: ../acme-frontend -> frontend
	if got := ResolveLayerPath(backendDir, "../acme-frontend", "frontend"); got != frontendDir {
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

func TestAgentFilesCannotEscapeWorkspaceViaSymlink(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("TOP-SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	agentDir := filepath.Join(ws, AgentDirName)
	if err := os.MkdirAll(filepath.Join(agentDir, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}

	// File symlinks planted by repo content must neither be read nor written through.
	if err := os.Symlink(secret, filepath.Join(agentDir, "memory.md")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if mem := ReadMemory("ws", ws); mem.Exists || mem.Content != "" {
		t.Fatalf("ReadMemory followed symlink out of workspace: %+v", mem)
	}
	if _, err := WriteMemory("ws", ws, "x"); err == nil {
		t.Fatal("WriteMemory through outside symlink must fail")
	}
	if err := os.Symlink(secret, filepath.Join(agentDir, "rules", "evil.md")); err != nil {
		t.Fatal(err)
	}
	if err := SaveRuleFile(ws, "evil.md", "pwned"); err == nil {
		t.Fatal("SaveRuleFile through outside symlink must fail")
	}
	// Chain whose first hop stays inside the workspace: a.md -> evil.md -> outside.
	if err := os.Symlink("evil.md", filepath.Join(agentDir, "rules", "a.md")); err != nil {
		t.Fatal(err)
	}
	if err := SaveRuleFile(ws, "a.md", "pwned"); err == nil {
		t.Fatal("SaveRuleFile through a symlink chain ending outside must fail")
	}
	if raw, _ := os.ReadFile(secret); string(raw) != "TOP-SECRET" {
		t.Fatalf("outside file modified: %q", raw)
	}
	files, err := ListRuleFiles(ws)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Content == "TOP-SECRET" {
			t.Fatalf("ListRuleFiles leaked outside file via %s", f.Name)
		}
	}
	if err := os.Symlink(secret, filepath.Join(ws, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadDoc(ws, "AGENTS.md"); err == nil || got != "" {
		t.Fatalf("ReadDoc followed symlink out of workspace: %q, %v", got, err)
	}
	if err := WriteDoc(ws, "AGENTS.md", "pwned"); err == nil {
		t.Fatal("WriteDoc through outside symlink must fail")
	}

	// A dangling directory symlink would make MkdirAll/WriteFile create files outside.
	ws2 := t.TempDir()
	if err := os.Symlink(filepath.Join(outside, "not-yet"), filepath.Join(ws2, AgentDirName)); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveSubagentSpec(ws2, SubagentSpec{ID: "evil", Body: "pwned"}); err == nil {
		t.Fatal("SaveSubagentSpec through dangling .agent symlink must fail")
	}
	if _, err := os.Stat(filepath.Join(outside, "not-yet")); !os.IsNotExist(err) {
		t.Fatalf("directory was created outside the workspace: %v", err)
	}
	if raw, _ := os.ReadFile(secret); string(raw) != "TOP-SECRET" {
		t.Fatalf("outside file modified: %q", raw)
	}

	// In-workspace symlinks and plain files keep working.
	ws3 := t.TempDir()
	if err := SaveRuleFile(ws3, "ok.md", "fine"); err != nil {
		t.Fatalf("SaveRuleFile plain: %v", err)
	}
	if _, err := WriteMemory("ws3", ws3, "note"); err != nil {
		t.Fatalf("WriteMemory plain: %v", err)
	}
	if mem := ReadMemory("ws3", ws3); mem.Content != "note" {
		t.Fatalf("ReadMemory plain: %+v", mem)
	}

	// A rule file symlinked to another file inside the repo stays a symlink and its target is updated.
	shared := filepath.Join(ws3, "docs", "shared-rule.md")
	if err := os.MkdirAll(filepath.Dir(shared), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shared, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(ws3, AgentDirName, "rules", "shared.md")
	if err := os.Symlink(filepath.Join("..", "..", "docs", "shared-rule.md"), link); err != nil {
		t.Fatal(err)
	}
	if err := SaveRuleFile(ws3, "shared.md", "new"); err != nil {
		t.Fatalf("SaveRuleFile via in-workspace symlink: %v", err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("in-workspace rule symlink was replaced: %v", err)
	}
	if raw, _ := os.ReadFile(shared); string(raw) != "new" {
		t.Fatalf("symlink target not updated: %q", raw)
	}
}

func TestConfineToWorkspaceAllowsLegitimateLayouts(t *testing.T) {
	real := t.TempDir()
	alias := filepath.Join(t.TempDir(), "ws-link") // workspace registered through a symlink (macOS /tmp, /var)
	if err := os.Symlink(real, alias); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if err := os.WriteFile(filepath.Join(real, "AGENTS.md"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("AGENTS.md", filepath.Join(real, "CLAUDE.md")); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"CLAUDE.md", ".github/rules/x.md", ".gitignore", "not/yet/created.md", "infra/.kube/values.yaml"} {
		if err := ConfineToWorkspace(alias, filepath.Join(alias, rel)); err != nil {
			t.Errorf("ConfineToWorkspace(%q) = %v, want nil", rel, err)
		}
	}
	for _, rel := range []string{".git/config", "../outside.md"} {
		if err := ConfineToWorkspace(alias, filepath.Join(alias, rel)); err == nil {
			t.Errorf("ConfineToWorkspace(%q) = nil, want error", rel)
		}
	}
}
