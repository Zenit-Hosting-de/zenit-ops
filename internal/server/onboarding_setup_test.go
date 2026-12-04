package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestInferRepoRoleAndSolutionGroupDetection(t *testing.T) {
	workspace := filepath.Join(t.TempDir(), "Workspace")
	repos := []DirEntry{
		{Name: "ui-lib", Path: filepath.Join(workspace, "ui-lib"), IsGitRepo: true, TechStack: []string{"Angular"}, SuggestedRole: inferRepoRole("ui-lib", []string{"Angular"})},
		{Name: "node-daemon", Path: filepath.Join(workspace, "node-daemon"), IsGitRepo: true, TechStack: []string{"Go"}, SuggestedRole: inferRepoRole("node-daemon", []string{"Go"})},
		{Name: "frontend", Path: filepath.Join(workspace, "frontend"), IsGitRepo: true, TechStack: []string{"Angular"}, SuggestedRole: inferRepoRole("frontend", []string{"Angular"})},
		{Name: "backend", Path: filepath.Join(workspace, "backend"), IsGitRepo: true, TechStack: []string{"Go"}, SuggestedRole: inferRepoRole("backend", []string{"Go"})},
		{Name: "standalone", Path: filepath.Join(t.TempDir(), "standalone"), IsGitRepo: true, TechStack: []string{"Go"}, SuggestedRole: inferRepoRole("standalone", []string{"Go"})},
	}

	if repos[0].SuggestedRole != "ui-lib" {
		t.Fatalf("expected ui-lib -> ui-lib, got %q", repos[0].SuggestedRole)
	}
	if repos[1].SuggestedRole != "daemon" {
		t.Fatalf("expected node-daemon -> daemon, got %q", repos[1].SuggestedRole)
	}
	if repos[2].SuggestedRole != "frontend" {
		t.Fatalf("expected frontend -> frontend, got %q", repos[2].SuggestedRole)
	}
	if repos[3].SuggestedRole != "backend" {
		t.Fatalf("expected backend -> backend, got %q", repos[3].SuggestedRole)
	}

	groups := buildDetectedSolutionGroups(repos, filepath.Dir(workspace))
	if len(groups) != 1 {
		t.Fatalf("expected 1 detected solution group, got %d (%+v)", len(groups), groups)
	}
	g := groups[0]
	if g.Name != "Workspace" || g.SuggestedTopology != "steuerer-hub" || len(g.Repos) != 4 {
		t.Fatalf("unexpected group metadata: %+v", g)
	}
	// Verify deterministic role sort order: backend, frontend, daemon, ui-lib
	gotOrder := []string{g.Repos[0].SuggestedRole, g.Repos[1].SuggestedRole, g.Repos[2].SuggestedRole, g.Repos[3].SuggestedRole}
	wantOrder := []string{"backend", "frontend", "daemon", "ui-lib"}
	for i := range wantOrder {
		if gotOrder[i] != wantOrder[i] {
			t.Fatalf("unexpected role ordering %v, want %v", gotOrder, wantOrder)
		}
	}
}

func TestCreateSolutionWithSteuererHubAndRecommendedSubagents(t *testing.T) {
	env := newIntegrationEnv(t, "setup-token")

	hostingDir := t.TempDir()
	backendDir := filepath.Join(hostingDir, "backend")
	daemonDir := filepath.Join(hostingDir, "nodedaemon")
	for _, d := range []string{backendDir, daemonDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("MkdirAll %s: %v", d, err)
		}
		if err := os.WriteFile(filepath.Join(d, "go.mod"), []byte("module example.com/test\n\ngo 1.24\n"), 0o644); err != nil {
			t.Fatalf("write go.mod: %v", err)
		}
		if err := os.WriteFile(filepath.Join(d, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
			t.Fatalf("write main.go: %v", err)
		}
	}

	body := map[string]any{
		"name":                        "Hosting",
		"group":                       "Produkte",
		"defaultProvider":             "antigravity",
		"setupHarnessAll":             true,
		"installRecommendedSubagents": true,
		"layers": []config.LayerConfig{
			{
				ID:         "steuerer",
				Name:       "Hub Orchestrator (Steuerer)",
				Role:       "orchestrator",
				Access:     config.AccessReadOnly,
				Path:       hostingDir,
				Triggers:   []string{"backend", "daemon"},
				CanRequest: []string{"backend", "daemon"},
				MaxHops:    6,
			},
			{
				ID:         "backend",
				Name:       "Backend",
				Role:       "backend",
				Path:       backendDir,
				CanRequest: []string{"steuerer"},
				MaxHops:    6,
			},
			{
				ID:         "daemon",
				Name:       "nodedaemon",
				Role:       "daemon",
				Path:       daemonDir,
				CanRequest: []string{"steuerer"},
				MaxHops:    6,
			},
		},
	}

	rec := invokeWorkspaceHandler(env.srv.handleCreateSolution, http.MethodPost, "/api/workspaces/solution", "", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("createSolution status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Workspace          config.Workspace `json:"workspace"`
		InstalledSubagents int              `json:"installedSubagents"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	// ws.Path must resolve to concrete backend repo, NOT the read-only Hub parent directory!
	if filepath.Clean(resp.Workspace.Path) != filepath.Clean(backendDir) {
		t.Fatalf("expected ws.Path=%q (concrete backend), got %q", backendDir, resp.Workspace.Path)
	}
	if resp.InstalledSubagents == 0 {
		t.Fatalf("expected recommended subagents installed, got 0")
	}

	// Harness must NOT be created in the shared parent Hub directory!
	if _, err := os.Stat(filepath.Join(hostingDir, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatalf("setupHarnessAll must not drop AGENTS.md into read-only hub parent directory")
	}
	if _, err := os.Stat(filepath.Join(backendDir, "AGENTS.md")); err != nil {
		t.Fatalf("expected AGENTS.md in backend repo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(daemonDir, "AGENTS.md")); err != nil {
		t.Fatalf("expected AGENTS.md in daemon repo: %v", err)
	}

	// OptimizeWorkspace must also skip the read-only Hub parent directory!
	optRep, err := codegraph.OptimizeWorkspace(resp.Workspace, codegraph.OptimizeOptions{RebuildGraph: true})
	if err != nil {
		t.Fatalf("OptimizeWorkspace: %v", err)
	}
	if len(optRep.Results) != 2 {
		t.Fatalf("expected 2 concrete repo optimize results (hub skipped), got %d", len(optRep.Results))
	}
	if _, err := os.Stat(filepath.Join(hostingDir, ".zenit-graph")); !os.IsNotExist(err) {
		t.Fatalf("OptimizeWorkspace must not create .zenit-graph in read-only hub parent directory")
	}
}
