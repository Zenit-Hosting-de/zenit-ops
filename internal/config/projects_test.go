package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestUpdateWorkspaceMetaPersistsAcrossReload(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ws, err := store.AddWorkspace("BillingAPI", wsDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	desc := "  Payment & invoicing service  "
	tags := []string{"go", "payments", "go", "  billing  ", ""}
	pinned := true
	archived := false
	group := "Platform"

	updated, err := store.UpdateWorkspaceMeta(ws.ID, ProjectMetaPatch{
		Description: &desc,
		Tags:        &tags,
		Pinned:      &pinned,
		Archived:    &archived,
		Group:       &group,
	})
	if err != nil {
		t.Fatalf("UpdateWorkspaceMeta: %v", err)
	}

	if updated.Description != "Payment & invoicing service" {
		t.Fatalf("unexpected description: %q", updated.Description)
	}
	wantTags := []string{"go", "payments", "billing"}
	if !reflect.DeepEqual(updated.Tags, wantTags) {
		t.Fatalf("tags mismatch: got %v want %v", updated.Tags, wantTags)
	}
	if !updated.Pinned || updated.Archived {
		t.Fatalf("unexpected pinned/archived: pinned=%v archived=%v", updated.Pinned, updated.Archived)
	}
	if updated.Group != "Platform" {
		t.Fatalf("unexpected group: %q", updated.Group)
	}
	if updated.UpdatedAt.IsZero() {
		t.Fatal("expected UpdatedAt to be set")
	}

	// Partial update (archive only) should preserve previously set fields
	archivedTrue := true
	updated2, err := store.UpdateWorkspaceMeta(ws.ID, ProjectMetaPatch{
		Archived: &archivedTrue,
	})
	if err != nil {
		t.Fatalf("UpdateWorkspaceMeta (archive): %v", err)
	}
	if !updated2.Archived || !updated2.Pinned || updated2.Description != "Payment & invoicing service" {
		t.Fatalf("partial patch clobbered fields: %+v", updated2)
	}

	// Reload fresh store from disk to verify atomic persistence
	reloadedStore, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload NewStore: %v", err)
	}
	reloaded, ok := reloadedStore.GetWorkspace(ws.ID)
	if !ok {
		t.Fatalf("workspace %s missing after reload", ws.ID)
	}
	if reloaded.Description != "Payment & invoicing service" ||
		!reflect.DeepEqual(reloaded.Tags, wantTags) ||
		!reloaded.Pinned || !reloaded.Archived || reloaded.Group != "Platform" {
		t.Fatalf("reloaded workspace metadata mismatch: %+v", reloaded)
	}

	// Unknown workspace returns error
	if _, err := store.UpdateWorkspaceMeta("ws-nonexistent", ProjectMetaPatch{Pinned: &pinned}); err == nil {
		t.Fatal("expected error for unknown workspace")
	}
}

func TestExportSaveBackupAndImportBlueprintSolutionRoundtrip(t *testing.T) {
	dataDirA := t.TempDir()
	backendDir := t.TempDir()
	frontendDir := t.TempDir()

	// Place protected Claude files in backendDir to ensure ImportBlueprint NEVER touches them
	claudeDir := filepath.Join(backendDir, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	claudeSettings := filepath.Join(claudeDir, "settings.json")
	origSettings := `{"team":"zenit"}`
	if err := os.WriteFile(claudeSettings, []byte(origSettings), 0o644); err != nil {
		t.Fatal(err)
	}
	claudeMD := filepath.Join(backendDir, "CLAUDE.md")
	origClaudeMD := "# Keep untouched"
	if err := os.WriteFile(claudeMD, []byte(origClaudeMD), 0o644); err != nil {
		t.Fatal(err)
	}

	storeA, err := NewStore(dataDirA)
	if err != nil {
		t.Fatalf("NewStore A: %v", err)
	}

	layers := []LayerConfig{
		{
			ID:               "backend",
			Name:             "Go API",
			Role:             "backend",
			RolePrompt:       "Maintain REST contracts",
			Path:             backendDir,
			Provider:         "claude-code",
			Model:            "claude-sonnet",
			PostHook:         "go test ./...",
			ContractFile:     "CONTRACTS.md",
			WatchPatterns:    []string{"api/*.go", "CONTRACTS.md"},
			UseWorktree:      true,
			SSHGroups:        []string{"prod-ro"},
			Triggers:         []string{"frontend"},
			CanRequest:       []string{},
			AutoBranchPrefix: "feat/",
			MaxHops:          3,
		},
		{
			ID:              "frontend",
			Name:            "Angular UI",
			Role:            "frontend",
			Path:            frontendDir,
			Provider:        "codex",
			Triggers:        []string{},
			CanRequest:      []string{"backend"},
			RequireApproval: true,
			MaxHops:         2,
		},
	}

	sol, err := storeA.AddSolutionWorkspace("ZenitCloud", "Solutions", "claude-code", layers)
	if err != nil {
		t.Fatalf("AddSolutionWorkspace: %v", err)
	}

	desc := "Multi-repo Cloud Control Plane"
	tags := []string{"cloud", "fullstack"}
	pinned := true
	if _, err := storeA.UpdateWorkspaceMeta(sol.ID, ProjectMetaPatch{
		Description: &desc,
		Tags:        &tags,
		Pinned:      &pinned,
	}); err != nil {
		t.Fatalf("UpdateWorkspaceMeta: %v", err)
	}
	if _, err := storeA.SetWorkspaceSSHGroups(sol.ID, []string{"staging", "prod-ro"}); err != nil {
		t.Fatalf("SetWorkspaceSSHGroups: %v", err)
	}

	customPolicy := DefaultPolicy()
	customPolicy.ResponseLanguage = "en"
	customPolicy.AllowDirectPush = true
	customPolicy.CustomRules = []RuleItem{
		{
			ID:          "rule-contracts",
			Title:       "Contracts First",
			Category:    "architecture",
			Severity:    "must",
			Enabled:     true,
			Instruction: "Update CONTRACTS.md before frontend changes.",
		},
	}
	if _, err := storeA.SetPolicy(sol.ID, customPolicy); err != nil {
		t.Fatalf("SetPolicy: %v", err)
	}

	// Export blueprint
	bp, err := storeA.ExportBlueprint(sol.ID)
	if err != nil {
		t.Fatalf("ExportBlueprint: %v", err)
	}
	if bp.SchemaVersion != ProjectBlueprintSchemaVersion {
		t.Fatalf("unexpected schemaVersion: %q", bp.SchemaVersion)
	}
	if bp.ExportedAt.IsZero() {
		t.Fatal("expected ExportedAt to be set")
	}
	if bp.Workspace.Name != "ZenitCloud" || bp.Workspace.Description != desc || !bp.Workspace.Pinned {
		t.Fatalf("exported workspace metadata mismatch: %+v", bp.Workspace)
	}
	if len(bp.Workspace.Layers) != 2 {
		t.Fatalf("expected 2 exported layers, got %d", len(bp.Workspace.Layers))
	}

	// Attach opaque memory entries & save backup snapshot
	bp.MemoryEntries = []map[string]any{
		{"id": "mem-1", "title": "Auth flow", "content": "Uses JWT"},
	}
	backupPath, err := storeA.SaveBackupSnapshot(sol.ID, bp)
	if err != nil {
		t.Fatalf("SaveBackupSnapshot: %v", err)
	}
	wantBackupPath := filepath.Join(dataDirA, "backups", sol.ID+".json")
	if backupPath != wantBackupPath {
		t.Fatalf("backup path mismatch: got %q want %q", backupPath, wantBackupPath)
	}
	info, err := os.Stat(backupPath)
	if err != nil {
		t.Fatalf("stat backup file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected backup file mode 0600, got %o", perm)
	}

	// Decode saved backup file as JSON to simulate portable import on another store
	rawBackup, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	var decodedBP ProjectBlueprint
	if err := json.Unmarshal(rawBackup, &decodedBP); err != nil {
		t.Fatalf("unmarshal backup blueprint: %v", err)
	}

	// Import into a completely fresh Store B
	dataDirB := t.TempDir()
	storeB, err := NewStore(dataDirB)
	if err != nil {
		t.Fatalf("NewStore B: %v", err)
	}
	imported, err := storeB.ImportBlueprint(decodedBP)
	if err != nil {
		t.Fatalf("ImportBlueprint: %v", err)
	}
	if imported.ID == "" || imported.ID == sol.ID {
		t.Fatalf("expected fresh workspace ID on import, got %q (orig %q)", imported.ID, sol.ID)
	}

	// Reload Store B from disk to prove durability across restart
	storeBReloaded, err := NewStore(dataDirB)
	if err != nil {
		t.Fatalf("reload Store B: %v", err)
	}
	got, ok := storeBReloaded.GetWorkspace(imported.ID)
	if !ok {
		t.Fatalf("imported workspace missing after reload")
	}

	if got.Name != "ZenitCloud" || got.Group != "Solutions" || got.Description != desc || !got.Pinned {
		t.Fatalf("imported metadata mismatch after reload: %+v", got)
	}
	if !reflect.DeepEqual(got.Tags, tags) {
		t.Fatalf("imported tags mismatch: got %v want %v", got.Tags, tags)
	}
	if !reflect.DeepEqual(got.SSHGroups, []string{"staging", "prod-ro"}) {
		t.Fatalf("imported sshGroups mismatch: got %v", got.SSHGroups)
	}
	if len(got.Layers) != 2 {
		t.Fatalf("expected 2 layers after reload, got %d", len(got.Layers))
	}
	if got.Layers[0].ID != "backend" || got.Layers[0].Path != backendDir || !got.Layers[0].UseWorktree || got.Layers[0].MaxHops != 3 {
		t.Fatalf("layer 0 mismatch: %+v", got.Layers[0])
	}
	if got.Layers[1].ID != "frontend" || got.Layers[1].Path != frontendDir || !got.Layers[1].RequireApproval {
		t.Fatalf("layer 1 mismatch: %+v", got.Layers[1])
	}
	if got.Policy == nil || got.Policy.ResponseLanguage != "en" || !got.Policy.AllowDirectPush || !got.Policy.EnforceSPOC {
		t.Fatalf("imported policy mismatch: %+v", got.Policy)
	}
	if len(got.Policy.CustomRules) != 1 || got.Policy.CustomRules[0].ID != "rule-contracts" {
		t.Fatalf("imported custom rules mismatch: %+v", got.Policy.CustomRules)
	}

	// Also verify importing into the SAME store where the path already exists succeeds gracefully
	importedAgain, err := storeBReloaded.ImportBlueprint(decodedBP)
	if err != nil {
		t.Fatalf("ImportBlueprint into store with existing path failed: %v", err)
	}
	if importedAgain.ID == imported.ID {
		t.Fatal("expected distinct ID when importing duplicate blueprint")
	}

	// Verify .claude/ and CLAUDE.md are byte-for-byte untouched
	gotSettings, err := os.ReadFile(claudeSettings)
	if err != nil || string(gotSettings) != origSettings {
		t.Fatalf(".claude/settings.json modified: %q %v", string(gotSettings), err)
	}
	gotClaudeMD, err := os.ReadFile(claudeMD)
	if err != nil || string(gotClaudeMD) != origClaudeMD {
		t.Fatalf("CLAUDE.md modified: %q %v", string(gotClaudeMD), err)
	}
}

func TestImportBlueprintValidationAndPathProtection(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	wsDir := t.TempDir()

	// Reject protected secret files as contract file in layer
	for _, secretFile := range []string{".env", ".access_token", ".git/config"} {
		_, err = store.ImportBlueprint(ProjectBlueprint{
			Workspace: ProjectBlueprintWorkspace{
				Name: "Evil",
				Path: wsDir,
				Layers: []LayerConfig{
					{ID: "l1", Path: wsDir, ContractFile: secretFile},
				},
			},
		})
		if !errors.Is(err, ErrProtectedPath) {
			t.Fatalf("expected ErrProtectedPath for %q contractFile, got: %v", secretFile, err)
		}
	}

	// Reject protected .git directory as workspace path
	gitPath := filepath.Join(wsDir, ".git")
	if err := os.MkdirAll(gitPath, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = store.ImportBlueprint(ProjectBlueprint{
		Workspace: ProjectBlueprintWorkspace{
			Name: "GitDir",
			Path: gitPath,
		},
	})
	if !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("expected ErrProtectedPath for .git path, got: %v", err)
	}

	// Reject backup snapshot path traversal
	if _, err := store.SaveBackupSnapshot("../escape", ProjectBlueprint{}); err == nil {
		t.Fatal("expected error for path traversal workspaceID in SaveBackupSnapshot")
	}
}

func TestImportBlueprintAndSetLayersRejectSymlinksAndTraversal(t *testing.T) {
	base := t.TempDir()
	protectedDir := filepath.Join(base, ".zenit-ops")
	validDir := filepath.Join(base, "repo")
	siblingDir := filepath.Join(base, "sibling")
	for _, d := range []string{protectedDir, validDir, siblingDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	absLink := filepath.Join(base, "harmless-link")
	if err := os.Symlink(protectedDir, absLink); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	relLink := filepath.Join(validDir, "rel-link")
	if err := os.Symlink(protectedDir, relLink); err != nil {
		t.Fatalf("symlink rel-link: %v", err)
	}

	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// Blueprint root symlink -> .zenit-ops
	if _, err := store.ImportBlueprint(ProjectBlueprint{
		Workspace: ProjectBlueprintWorkspace{Name: "LinkRoot", Path: absLink},
	}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("ImportBlueprint(symlink root) = %v, want ErrProtectedPath", err)
	}

	// Blueprint root fallback via Layers[0].Path symlink -> .zenit-ops
	if _, err := store.ImportBlueprint(ProjectBlueprint{
		Workspace: ProjectBlueprintWorkspace{
			Name:   "LinkLayerRoot",
			Layers: []LayerConfig{{ID: "l1", Path: absLink}},
		},
	}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("ImportBlueprint(symlink layer root) = %v, want ErrProtectedPath", err)
	}

	// Blueprint absolute layer symlink -> .zenit-ops
	if _, err := store.ImportBlueprint(ProjectBlueprint{
		Workspace: ProjectBlueprintWorkspace{
			Name:   "AbsLayerLink",
			Path:   validDir,
			Layers: []LayerConfig{{ID: "l1", Path: absLink}},
		},
	}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("ImportBlueprint(abs layer symlink) = %v, want ErrProtectedPath", err)
	}

	// Blueprint relative layer symlink -> .zenit-ops
	if _, err := store.ImportBlueprint(ProjectBlueprint{
		Workspace: ProjectBlueprintWorkspace{
			Name:   "RelLayerLink",
			Path:   validDir,
			Layers: []LayerConfig{{ID: "l1", Path: "rel-link"}},
		},
	}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("ImportBlueprint(rel layer symlink) = %v, want ErrProtectedPath", err)
	}

	// Blueprint relative layer with symlinked protected ancestor
	if _, err := store.ImportBlueprint(ProjectBlueprint{
		Workspace: ProjectBlueprintWorkspace{
			Name:   "RelAncestorLink",
			Path:   validDir,
			Layers: []LayerConfig{{ID: "l1", Path: "rel-link/nonexistent"}},
		},
	}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("ImportBlueprint(rel layer symlink ancestor) = %v, want ErrProtectedPath", err)
	}

	// Blueprint relative layer escaping workspace root must be rejected via SafeJoinUnder
	if _, err := store.ImportBlueprint(ProjectBlueprint{
		Workspace: ProjectBlueprintWorkspace{
			Name:   "RelEscape",
			Path:   validDir,
			Layers: []LayerConfig{{ID: "l1", Path: "../sibling"}},
		},
	}); err == nil {
		t.Fatal("expected ImportBlueprint relative layer path traversal ../sibling to fail")
	}

	// Blueprint "." relative layer resolves cleanly to absRoot
	dotWS, err := store.ImportBlueprint(ProjectBlueprint{
		Workspace: ProjectBlueprintWorkspace{
			Name:   "DotLayer",
			Path:   validDir,
			Layers: []LayerConfig{{ID: "l1", Path: "."}},
		},
	})
	if err != nil {
		t.Fatalf("ImportBlueprint(dot layer): %v", err)
	}
	if dotWS.Layers[0].Path != dotWS.Path {
		t.Fatalf("dot layer path = %q, want %q", dotWS.Layers[0].Path, dotWS.Path)
	}

	// SetLayers rejects absolute symlink, relative symlink, symlinked ancestor, and healed symlink -> .zenit-ops
	ws := dotWS
	for _, tc := range []struct {
		name string
		path string
	}{
		{"abs symlink", absLink},
		{"rel symlink", "rel-link"},
		{"rel parent symlink", "../harmless-link"},
		{"symlink ancestor", "rel-link/missing"},
	} {
		if _, err := store.SetLayers(ws.ID, []LayerConfig{{ID: "l1", Path: tc.path}}); !errors.Is(err, ErrProtectedPath) {
			t.Fatalf("SetLayers(%s %q) = %v, want ErrProtectedPath", tc.name, tc.path, err)
		}
	}

	// Healed sibling named "frontend" pointing to .zenit-ops must also be rejected
	frontendLink := filepath.Join(base, "frontend")
	if err := os.Symlink(protectedDir, frontendLink); err != nil {
		t.Fatalf("symlink frontend -> .zenit-ops: %v", err)
	}
	if _, err := store.SetLayers(ws.ID, []LayerConfig{{ID: "fe", Role: "frontend", Path: "../acme-frontend"}}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("SetLayers(healed symlink -> .zenit-ops) = %v, want ErrProtectedPath", err)
	}
}
