package browser

import (
	"os"
	"path/filepath"
	"testing"
)

func writeRepoScenariosFile(t *testing.T, repoDir, content string) {
	t.Helper()
	agentDir := filepath.Join(repoDir, ".agent")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "browser-scenarios.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestListScenariosForWorkspace_ArrayFormat(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()
	mgr := NewManager(dataDir)
	defer func() { _ = mgr.Close() }()

	writeRepoScenariosFile(t, repoDir, `[
  {
    "id": "zenit-cockpit-smoke",
    "name": "Cockpit Smoke",
    "description": "Verifies cockpit loads without errors",
    "baseUrl": "http://127.0.0.1:4201",
    "viewportWidth": 1440,
    "viewportHeight": 900,
    "steps": [
      {"action": "navigate", "target": "/cockpit"},
      {"action": "assert_no_console_errors"}
    ]
  },
  {
    "id": "zenit-services-smoke",
    "name": "Services View",
    "baseUrl": "http://127.0.0.1:4201",
    "steps": [
      {"action": "navigate", "target": "/services"},
      {"action": "assert_selector", "target": "main"}
    ]
  }
]`)

	wsID := "ws-array-1"
	// Existing ListScenarios must stay unchanged (only user-saved scenarios).
	if savedOnly := mgr.ListScenarios(wsID); len(savedOnly) != 0 {
		t.Fatalf("expected ListScenarios to return 0 user-saved scenarios, got %d", len(savedOnly))
	}

	list := mgr.ListScenariosForWorkspace(wsID, repoDir)
	if len(list) != 2 {
		t.Fatalf("expected 2 repo-bundled scenarios, got %d: %+v", len(list), list)
	}
	if list[0].ID != "zenit-cockpit-smoke" || list[0].Name != "Cockpit Smoke" || list[0].ViewportWidth != 1440 || len(list[0].Steps) != 2 {
		t.Errorf("unexpected first scenario: %+v", list[0])
	}
	if list[1].ID != "zenit-services-smoke" || list[1].Name != "Services View" || len(list[1].Steps) != 2 {
		t.Errorf("unexpected second scenario: %+v", list[1])
	}
}

func TestListScenariosForWorkspace_ObjectFormat(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()
	mgr := NewManager(dataDir)
	defer func() { _ = mgr.Close() }()

	// Include UTF-8 BOM + object wrapper {"scenarios": [...]}.
	writeRepoScenariosFile(t, repoDir, "\xef\xbb\xbf"+`{
  "scenarios": [
    {
      "id": "repo-obj-1",
      "name": "Object Wrapped E2E",
      "description": "Loaded from scenarios object wrapper",
      "baseUrl": "http://127.0.0.1:3334",
      "steps": [
        {"action": "navigate", "target": "/"},
        {"action": "assert_no_network_errors"}
      ]
    },
    {
      "name": "Generated Fallback ID Scenario",
      "baseUrl": "http://127.0.0.1:3334",
      "steps": [
        {"action": "wait", "timeoutMs": 50}
      ]
    },
    {
      "id": "invalid-empty-steps",
      "name": "Skipped Because No Steps",
      "steps": []
    }
  ]
}`)

	list := mgr.ListScenariosForWorkspace("ws-obj-1", repoDir)
	if len(list) != 2 {
		t.Fatalf("expected 2 valid scenarios from object format, got %d: %+v", len(list), list)
	}
	if list[0].ID != "repo-obj-1" || list[0].Description != "Loaded from scenarios object wrapper" {
		t.Errorf("unexpected scenario[0]: %+v", list[0])
	}
	if list[1].ID != "repo-scenario-2" || list[1].Name != "Generated Fallback ID Scenario" {
		t.Errorf("unexpected scenario[1]: %+v", list[1])
	}
}

func TestListScenariosForWorkspace_UserOverridePrecedenceAndDeterministicOrder(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()
	mgr := NewManager(dataDir)
	defer func() { _ = mgr.Close() }()

	writeRepoScenariosFile(t, repoDir, `{
  "scenarios": [
    {
      "id": "bundled-alpha",
      "name": "Bundled Alpha",
      "baseUrl": "http://127.0.0.1:4201",
      "steps": [{"action": "navigate", "target": "/alpha"}]
    },
    {
      "id": "bundled-shared",
      "name": "Bundled Shared (Default)",
      "baseUrl": "http://127.0.0.1:4201",
      "steps": [{"action": "navigate", "target": "/default"}]
    },
    {
      "id": "bundled-gamma",
      "name": "Bundled Gamma",
      "baseUrl": "http://127.0.0.1:4201",
      "steps": [{"action": "navigate", "target": "/gamma"}]
    },
    {
      "id": "bundled-gamma",
      "name": "Duplicate Bundled Gamma Should Be Ignored",
      "baseUrl": "http://127.0.0.1:4201",
      "steps": [{"action": "navigate", "target": "/dup"}]
    }
  ]
}`)

	wsID := "ws-override-1"
	if _, err := mgr.SaveScenario(wsID, TestScenario{
		ID:      "user-only",
		Name:    "User Only Scenario",
		BaseURL: "http://127.0.0.1:4201",
		Steps:   []TestStep{{Action: "navigate", Target: "/user"}},
	}); err != nil {
		t.Fatalf("SaveScenario user-only failed: %v", err)
	}
	if _, err := mgr.SaveScenario(wsID, TestScenario{
		ID:      "bundled-shared",
		Name:    "User Customized Shared",
		BaseURL: "http://127.0.0.1:4299",
		Steps:   []TestStep{{Action: "navigate", Target: "/custom"}},
	}); err != nil {
		t.Fatalf("SaveScenario bundled-shared override failed: %v", err)
	}

	got := mgr.ListScenariosForWorkspace(wsID, repoDir)
	if len(got) != 4 {
		t.Fatalf("expected 4 merged scenarios, got %d: %+v", len(got), got)
	}

	wantOrder := []struct {
		id   string
		name string
	}{
		{id: "user-only", name: "User Only Scenario"},
		{id: "bundled-shared", name: "User Customized Shared"},
		{id: "bundled-alpha", name: "Bundled Alpha"},
		{id: "bundled-gamma", name: "Bundled Gamma"},
	}
	for i, want := range wantOrder {
		if got[i].ID != want.id || got[i].Name != want.name {
			t.Errorf("index %d: got (%q, %q), want (%q, %q)", i, got[i].ID, got[i].Name, want.id, want.name)
		}
	}
	if got[1].BaseURL != "http://127.0.0.1:4299" {
		t.Errorf("expected overridden baseUrl http://127.0.0.1:4299, got %q", got[1].BaseURL)
	}

	// Deterministic across repeated calls
	gotAgain := mgr.ListScenariosForWorkspace(wsID, repoDir)
	if len(gotAgain) != len(got) {
		t.Fatalf("non-deterministic length: %d vs %d", len(gotAgain), len(got))
	}
	for i := range got {
		if gotAgain[i].ID != got[i].ID || gotAgain[i].Name != got[i].Name {
			t.Fatalf("non-deterministic order at %d: %+v vs %+v", i, gotAgain[i], got[i])
		}
	}

	// Deleting the user override restores the repo-bundled default version cleanly
	if err := mgr.DeleteScenario(wsID, "bundled-shared"); err != nil {
		t.Fatalf("DeleteScenario failed: %v", err)
	}
	afterDelete := mgr.ListScenariosForWorkspace(wsID, repoDir)
	if len(afterDelete) != 4 {
		t.Fatalf("expected 4 scenarios after deleting user override, got %d: %+v", len(afterDelete), afterDelete)
	}
	foundRestored := false
	for _, sc := range afterDelete {
		if sc.ID == "bundled-shared" && sc.Name == "Bundled Shared (Default)" {
			foundRestored = true
		}
	}
	if !foundRestored {
		t.Errorf("expected repo-bundled bundled-shared to be visible again after deleting user override, got %+v", afterDelete)
	}
}

func TestListScenariosForWorkspace_InvalidJSONAndEdgeCaseFallback(t *testing.T) {
	cases := []struct {
		name    string
		payload string
	}{
		{name: "malformed_json", payload: `{"scenarios": [not-valid`},
		{name: "empty_file", payload: `   `},
		{name: "primitive_string", payload: `"hello"`},
		{name: "null_value", payload: `null`},
		{name: "wrong_scenarios_type", payload: `{"scenarios": "not-an-array"}`},
		{name: "object_without_scenarios_key", payload: `{"version": 1}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dataDir := t.TempDir()
			repoDir := t.TempDir()
			mgr := NewManager(dataDir)
			defer func() { _ = mgr.Close() }()

			wsID := "ws-invalid-fallback"
			if _, err := mgr.SaveScenario(wsID, TestScenario{
				ID:      "saved-1",
				Name:    "Saved Scenario",
				BaseURL: "http://127.0.0.1:4200",
				Steps:   []TestStep{{Action: "wait", TimeoutMs: 10}},
			}); err != nil {
				t.Fatalf("SaveScenario failed: %v", err)
			}

			writeRepoScenariosFile(t, repoDir, tc.payload)

			got := mgr.ListScenariosForWorkspace(wsID, repoDir)
			if len(got) != 1 || got[0].ID != "saved-1" {
				t.Fatalf("expected user-saved scenario preserved on fallback, got %+v", got)
			}
		})
	}

	// Empty dataDir still loads repo-bundled scenarios; nil manager returns non-nil empty slice.
	repoDir := t.TempDir()
	writeRepoScenariosFile(t, repoDir, `[{"id":"no-datadir","name":"No DataDir","steps":[{"action":"wait"}]}]`)
	noDataMgr := NewManager("")
	defer func() { _ = noDataMgr.Close() }()
	if got := noDataMgr.ListScenariosForWorkspace("ws-empty-data", repoDir); len(got) != 1 || got[0].ID != "no-datadir" {
		t.Fatalf("expected repo-bundled scenario even with empty dataDir, got %+v", got)
	}
	if got := noDataMgr.ListScenariosForWorkspace("ws-empty-data", ""); got == nil || len(got) != 0 {
		t.Fatalf("expected non-nil empty slice when both dataDir and repoPath are empty, got %#v", got)
	}
	var nilMgr *Manager
	if got := nilMgr.ListScenariosForWorkspace("ws-nil", repoDir); got == nil || len(got) != 0 {
		t.Fatalf("expected non-nil empty slice for nil manager, got %#v", got)
	}
}
