package snapshot

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/apistudio"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
)

func TestExportWorkspace_ProtectedContractTriggersAssertionsAndRedaction(t *testing.T) {
	baseDir := t.TempDir()
	dataDir := filepath.Join(baseDir, "data")
	wsRoot := filepath.Join(baseDir, "ws")
	if err := os.MkdirAll(wsRoot, 0o755); err != nil {
		t.Fatalf("mkdir wsRoot: %v", err)
	}

	memStore, err := memory.NewStore(dataDir)
	if err != nil {
		t.Fatalf("memory.NewStore: %v", err)
	}
	devMgr := devstack.NewManager(dataDir, nil)
	apiStore := apistudio.NewStore(dataDir)

	unclosedPEM := "-----BEGIN OPENSSH PRIVATE KEY-----\nAAAAb3BlbnNzaC1rZXktdjE="
	policy := config.DefaultPolicy()
	policy.ProtectedPaths = []string{".env"}
	policy.BlockedCommands = []string{"rm -rf /"}
	policy.CustomRules = []config.RuleItem{
		{
			ID:          "r1",
			Title:       "Avoid " + "ghp_" + "RuleTitleSecret12345",
			Instruction: "Never paste " + unclosedPEM,
			Enabled:     true,
		},
	}

	ws := config.Workspace{
		ID:          "ws-extra-export",
		Name:        "Extra Export",
		Path:        wsRoot,
		Description: "desc " + "glpat-" + "DescSecret987654",
		Policy:      &policy,
		Layers: []config.LayerConfig{
			{
				ID:           "protected-contract",
				Name:         "Protected Contract",
				Path:         wsRoot,
				ContractFile: ".env",
				Triggers:     []string{"  ", "web", "\t", "api", ""},
			},
			{
				ID:           "git-contract",
				Name:         "Git Contract",
				Path:         wsRoot,
				ContractFile: ".git/config",
			},
		},
	}

	if _, err := devMgr.SaveCustomService(ws, devstack.CreateServiceRequest{
		ID:         "svc-secret",
		Name:       "Secret Svc",
		Command:    "serve --token=" + "glpat-" + "CmdSecretToken12345",
		WorkingDir: "",
		Port:       8085,
		HealthURL:  "http://127.0.0.1:8085/health?api_key=HealthSecret123",
	}); err != nil {
		t.Fatalf("SaveCustomService: %v", err)
	}

	if _, err := apiStore.SaveRequest(ws.ID, apistudio.SavedRequest{
		ID:     "req-assert",
		Name:   "With Assertions",
		Method: "GET",
		URL:    "http://127.0.0.1:8085/status",
		Headers: map[string]string{
			"":                      "empty-key-kept",
			"Proxy-Authorization":   "Basic c2VjcmV0",
			"Set-Cookie":            "sid=123",
			"API-Key":               "k1",
			"X-Zenit-Token":         "t1",
			"X-Auth-Token":          "t2",
			"X-Custom-Token":        "t3",
			"X-Webhook-Secret":      "s1",
			"X-Service-ApiKey":      "ak1",
			"X-User-Password":       "pw1",
			"X-SSH-Private-Key":     "pk1",
			"X-Extra-Authorization": "Bearer x",
			"X-Note":                "safe " + "ghp_" + "HeaderNoteSecret1234",
		},
		Assertions: []apistudio.AssertionSpec{
			{Type: "status_eq", Expected: "200"},
		},
	}); err != nil {
		t.Fatalf("SaveRequest assertions: %v", err)
	}

	if _, err := apiStore.SaveRequest(ws.ID, apistudio.SavedRequest{
		ID:     "req-no-headers",
		Name:   "No Headers",
		Method: "GET",
		URL:    "http://127.0.0.1:8085/ping",
	}); err != nil {
		t.Fatalf("SaveRequest no headers: %v", err)
	}

	bundle := ExportWorkspace(ws, " 2.0.0 ", memStore, devMgr, apiStore)

	if bundle.SourceVersion != "2.0.0" {
		t.Errorf("SourceVersion = %q, want 2.0.0", bundle.SourceVersion)
	}
	if bundle.Layers[0].ContractFile != "" || bundle.Layers[1].ContractFile != "" {
		t.Errorf("protected ContractFile must be cleared: %+v", bundle.Layers)
	}
	if len(bundle.Layers[0].Triggers) != 2 || bundle.Layers[0].Triggers[0] != "web" || bundle.Layers[0].Triggers[1] != "api" {
		t.Errorf("unexpected filtered Triggers: %#v", bundle.Layers[0].Triggers)
	}
	if strings.Contains(bundle.Policy.CustomRules[0].Title, "RuleTitleSecret12345") ||
		!strings.Contains(bundle.Policy.CustomRules[0].Title, redactedPlaceholder) {
		t.Errorf("policy rule title not redacted: %q", bundle.Policy.CustomRules[0].Title)
	}
	if strings.Contains(bundle.Policy.CustomRules[0].Instruction, "AAAAb3BlbnNzaC1rZXktdjE") ||
		!strings.Contains(bundle.Policy.CustomRules[0].Instruction, redactedPlaceholder) {
		t.Errorf("policy rule instruction not redacted: %q", bundle.Policy.CustomRules[0].Instruction)
	}

	// Verify policy slices were cloned.
	policy.ProtectedPaths[0] = "mutated"
	policy.BlockedCommands[0] = "mutated"
	if bundle.Policy.ProtectedPaths[0] == "mutated" || bundle.Policy.BlockedCommands[0] == "mutated" {
		t.Error("exported policy slices alias caller memory")
	}

	if len(bundle.CustomServices) != 1 {
		t.Fatalf("expected 1 custom service, got %d", len(bundle.CustomServices))
	}
	if strings.Contains(bundle.CustomServices[0].Command, "CmdSecretToken12345") ||
		strings.Contains(bundle.CustomServices[0].HealthURL, "HealthSecret123") {
		t.Errorf("custom service leaked secrets: %+v", bundle.CustomServices[0])
	}

	var assertReq, noHdrReq *apistudio.SavedRequest
	for i := range bundle.SavedRequests {
		switch bundle.SavedRequests[i].ID {
		case "req-assert":
			assertReq = &bundle.SavedRequests[i]
		case "req-no-headers":
			noHdrReq = &bundle.SavedRequests[i]
		}
	}
	if assertReq == nil || noHdrReq == nil {
		t.Fatalf("missing exported requests: %+v", bundle.SavedRequests)
	}
	if len(assertReq.Assertions) != 1 || assertReq.Assertions[0].Expected != "200" {
		t.Errorf("Assertions not preserved: %+v", assertReq.Assertions)
	}
	if assertReq.Headers[""] != "empty-key-kept" {
		t.Errorf("empty header key altered: %q", assertReq.Headers[""])
	}
	if assertReq.Headers["X-Note"] != "safe "+redactedPlaceholder {
		t.Errorf("non-sensitive header value not redacted: %q", assertReq.Headers["X-Note"])
	}
	for _, k := range []string{
		"Proxy-Authorization", "Set-Cookie", "API-Key", "X-Zenit-Token",
		"X-Auth-Token", "X-Custom-Token", "X-Webhook-Secret", "X-Service-ApiKey",
		"X-User-Password", "X-SSH-Private-Key", "X-Extra-Authorization",
	} {
		if assertReq.Headers[k] != redactedPlaceholder {
			t.Errorf("header %q = %q, want %s", k, assertReq.Headers[k], redactedPlaceholder)
		}
	}
	if noHdrReq.Headers != nil || noHdrReq.Assertions != nil {
		t.Errorf("expected nil Headers/Assertions when absent, got %+v", noHdrReq)
	}

	// Empty ws.ID skips memory & apistudio listings cleanly.
	emptyIDBundle := ExportWorkspace(config.Workspace{ID: "  ", Path: wsRoot}, "2.0.0", memStore, nil, apiStore)
	if len(emptyIDBundle.PinnedMemory) != 0 || len(emptyIDBundle.SavedRequests) != 0 {
		t.Errorf("expected empty lists for blank workspace ID, got mem=%d req=%d",
			len(emptyIDBundle.PinnedMemory), len(emptyIDBundle.SavedRequests))
	}
}

func TestExportWorkspace_CorruptStoreMetadataRecovery(t *testing.T) {
	baseDir := t.TempDir()
	dataDir := filepath.Join(baseDir, "data")
	wsRoot := filepath.Join(baseDir, "ws")
	for _, dir := range []string{
		wsRoot,
		filepath.Join(dataDir, "devstack"),
		filepath.Join(dataDir, "apistudio"),
		filepath.Join(dataDir, "memory"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}

	wsID := "ws-corrupt"
	if err := os.WriteFile(filepath.Join(dataDir, "devstack", wsID+".json"), []byte("{not valid json"), 0o600); err != nil {
		t.Fatalf("write corrupt devstack: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "apistudio", wsID+".json"), []byte("{not valid json"), 0o600); err != nil {
		t.Fatalf("write corrupt apistudio: %v", err)
	}

	devMgr := devstack.NewManager(dataDir, nil)
	apiStore := apistudio.NewStore(dataDir)

	ws := config.Workspace{ID: wsID, Name: "Corrupt Test", Path: wsRoot}
	bundle := ExportWorkspace(ws, "1.0.0", nil, devMgr, apiStore)
	if bundle.SchemaVersion != BundleSchemaVersion {
		t.Fatalf("unexpected SchemaVersion: %q", bundle.SchemaVersion)
	}
	if bundle.PinnedMemory == nil || bundle.CustomServices == nil || bundle.SavedRequests == nil {
		t.Fatalf("expected non-nil slices on corrupt store recovery: %+v", bundle)
	}
	if len(bundle.CustomServices) != 0 || len(bundle.SavedRequests) != 0 {
		t.Errorf("expected empty lists from corrupt devstack/apistudio files, got svc=%d req=%d",
			len(bundle.CustomServices), len(bundle.SavedRequests))
	}

	// memory.NewStore explicitly rejects corrupt workspace JSON rather than silently discarding entries.
	if err := os.WriteFile(filepath.Join(dataDir, "memory", wsID+".json"), []byte("{not valid json"), 0o600); err != nil {
		t.Fatalf("write corrupt memory: %v", err)
	}
	if _, err := memory.NewStore(dataDir); err == nil {
		t.Error("expected memory.NewStore to report corrupt JSON file")
	}
}

func TestImportWorkspace_ValidationAndConfigStoreErrors(t *testing.T) {
	baseDir := t.TempDir()
	dataDir := filepath.Join(baseDir, "data")
	wsRoot := filepath.Join(baseDir, "ws")
	if err := os.MkdirAll(wsRoot, 0o755); err != nil {
		t.Fatalf("mkdir wsRoot: %v", err)
	}

	// Empty workspace ID rejected.
	_, err := ImportWorkspace(config.Workspace{ID: "   ", Path: wsRoot}, ImportRequest{
		Bundle: WorkspaceBundle{SchemaVersion: BundleSchemaVersion},
	}, nil, nil, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "Workspace-ID") {
		t.Fatalf("expected empty Workspace-ID error, got %v", err)
	}

	// cfgStore == nil warnings for policy, metadata, and layers.
	resNil, err := ImportWorkspace(config.Workspace{ID: "ws-1", Path: wsRoot}, ImportRequest{
		Bundle: WorkspaceBundle{
			SchemaVersion: BundleSchemaVersion,
			Group:         "Team",
			Layers:        []PortableLayer{{ID: "api", RelativePath: "."}},
		},
		ImportPolicy:   true,
		ImportMetadata: true,
		ImportLayers:   true,
	}, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error with nil cfgStore: %v", err)
	}
	if len(resNil.Warnings) != 3 {
		t.Fatalf("expected 3 warnings for nil cfgStore, got %d: %#v", len(resNil.Warnings), resNil.Warnings)
	}
	if resNil.PolicyUpdated || resNil.MetadataUpdated || resNil.LayersImported != 0 {
		t.Errorf("unexpected updated flags with nil cfgStore: %+v", resNil)
	}

	// cfgStore == nil with ImportPolicy=true and ImportMetadata=false emits only policy warning.
	resPolicyOnlyNil, err := ImportWorkspace(config.Workspace{ID: "ws-1", Path: wsRoot}, ImportRequest{
		Bundle: WorkspaceBundle{
			SchemaVersion: BundleSchemaVersion,
			Group:         "Team",
		},
		ImportPolicy:   true,
		ImportMetadata: false,
	}, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resPolicyOnlyNil.Warnings) != 1 {
		t.Errorf("expected 1 warning when ImportMetadata=false, got %d: %#v", len(resPolicyOnlyNil.Warnings), resPolicyOnlyNil.Warnings)
	}

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	missingWS := config.Workspace{ID: "does-not-exist", Path: wsRoot}

	// SetPolicy error.
	if _, err := ImportWorkspace(missingWS, ImportRequest{
		Bundle:       WorkspaceBundle{SchemaVersion: BundleSchemaVersion},
		ImportPolicy: true,
	}, cfgStore, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "Policy importieren") {
		t.Errorf("expected SetPolicy error, got %v", err)
	}

	// UpdateWorkspace error.
	if _, err := ImportWorkspace(missingWS, ImportRequest{
		Bundle: WorkspaceBundle{
			SchemaVersion: BundleSchemaVersion,
			Group:         "Ops",
		},
		ImportMetadata: true,
	}, cfgStore, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "Workspace-Metadaten importieren") {
		t.Errorf("expected UpdateWorkspace error, got %v", err)
	}

	// UpdateWorkspaceMeta error (Description only).
	if _, err := ImportWorkspace(missingWS, ImportRequest{
		Bundle: WorkspaceBundle{
			SchemaVersion: BundleSchemaVersion,
			Description:   "Only description",
		},
		ImportMetadata: true,
	}, cfgStore, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "Workspace-Beschreibung importieren") {
		t.Errorf("expected UpdateWorkspaceMeta error, got %v", err)
	}

	// SetLayers error.
	if _, err := ImportWorkspace(missingWS, ImportRequest{
		Bundle: WorkspaceBundle{
			SchemaVersion: BundleSchemaVersion,
			Layers:        []PortableLayer{{ID: "l1", RelativePath: "."}},
		},
		ImportLayers: true,
	}, cfgStore, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "Layer importieren") {
		t.Errorf("expected SetLayers error, got %v", err)
	}

	// Valid workspace: description-only metadata update and empty metadata noop.
	ws, err := cfgStore.AddWorkspace("Meta WS", wsRoot, "OrigGroup", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	resDescOnly, err := ImportWorkspace(ws, ImportRequest{
		Bundle: WorkspaceBundle{
			SchemaVersion: BundleSchemaVersion,
			Description:   "Updated desc",
		},
		ImportMetadata: true,
	}, cfgStore, nil, nil, nil)
	if err != nil {
		t.Fatalf("desc-only import error: %v", err)
	}
	if !resDescOnly.MetadataUpdated {
		t.Error("expected MetadataUpdated=true for description-only import")
	}
	gotWS, _ := cfgStore.GetWorkspace(ws.ID)
	if gotWS.Description != "Updated desc" || gotWS.Group != "OrigGroup" || gotWS.DefaultProvider != "claude-code" {
		t.Errorf("unexpected workspace state after description-only update: %+v", gotWS)
	}

	resNoMeta, err := ImportWorkspace(ws, ImportRequest{
		Bundle:         WorkspaceBundle{SchemaVersion: BundleSchemaVersion},
		ImportMetadata: true,
	}, cfgStore, nil, nil, nil)
	if err != nil {
		t.Fatalf("empty metadata import error: %v", err)
	}
	if resNoMeta.MetadataUpdated {
		t.Error("expected MetadataUpdated=false when bundle has no metadata")
	}
}

func TestImportWorkspace_LayerEdgeCasesAndFiltering(t *testing.T) {
	baseDir := t.TempDir()
	dataDir := filepath.Join(baseDir, "data")
	wsRoot := filepath.Join(baseDir, "ws")
	if err := os.MkdirAll(filepath.Join(wsRoot, "app"), 0o755); err != nil {
		t.Fatalf("mkdir app: %v", err)
	}
	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := cfgStore.AddWorkspace("Layer WS", wsRoot, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	bundle := WorkspaceBundle{
		SchemaVersion: BundleSchemaVersion,
		Layers: []PortableLayer{
			{
				ID:           "",
				Name:         "",
				RelativePath: "app",
				ContractFile: ".env",
				Triggers:     []string{"  ", "frontend", "\n"},
			},
			{
				ID:           "LAYER-1",
				Name:         "Duplicate Case-Insensitive",
				RelativePath: "app",
			},
			{
				ID:           "win-abs",
				Name:         "Windows Drive",
				RelativePath: `C:\Windows\System32`,
			},
			{
				ID:           "git-dir",
				Name:         "Protected Dir",
				RelativePath: ".git",
			},
		},
	}

	res, err := ImportWorkspace(ws, ImportRequest{
		Bundle:       bundle,
		ImportLayers: true,
	}, cfgStore, nil, nil, nil)
	if err != nil {
		t.Fatalf("ImportWorkspace layers error: %v", err)
	}
	if res.LayersImported != 1 {
		t.Fatalf("LayersImported = %d, want 1; warnings=%#v", res.LayersImported, res.Warnings)
	}
	// Warnings: protected ContractFile, duplicate ID, windows drive, protected dir.
	if len(res.Warnings) != 4 {
		t.Fatalf("expected 4 warnings, got %d: %#v", len(res.Warnings), res.Warnings)
	}

	gotWS, _ := cfgStore.GetWorkspace(ws.ID)
	if len(gotWS.Layers) != 1 {
		t.Fatalf("expected 1 persisted layer, got %d", len(gotWS.Layers))
	}
	l := gotWS.Layers[0]
	if l.ID != "layer-1" || l.Name != "layer-1" || l.ContractFile != "" {
		t.Errorf("unexpected imported layer defaults: %+v", l)
	}
	if len(l.Triggers) != 1 || l.Triggers[0] != "frontend" {
		t.Errorf("unexpected imported layer triggers: %#v", l.Triggers)
	}

	// All layers blocked leaves existing layers untouched.
	resBlocked, err := ImportWorkspace(ws, ImportRequest{
		Bundle: WorkspaceBundle{
			SchemaVersion: BundleSchemaVersion,
			Layers:        []PortableLayer{{ID: "bad", RelativePath: "../outside"}},
		},
		ImportLayers: true,
	}, cfgStore, nil, nil, nil)
	if err != nil {
		t.Fatalf("ImportWorkspace all-blocked error: %v", err)
	}
	if resBlocked.LayersImported != 0 || len(resBlocked.Warnings) != 1 {
		t.Errorf("unexpected all-blocked result: %+v", resBlocked)
	}
	gotWS, _ = cfgStore.GetWorkspace(ws.ID)
	if len(gotWS.Layers) != 1 {
		t.Errorf("expected existing layer preserved when all imported layers blocked, got %d", len(gotWS.Layers))
	}
}

func TestImportWorkspace_MemoryEdgeCasesSyncFailureAndPermissions(t *testing.T) {
	baseDir := t.TempDir()
	dataDir := filepath.Join(baseDir, "data")
	wsRoot := filepath.Join(baseDir, "ws")
	if err := os.MkdirAll(wsRoot, 0o755); err != nil {
		t.Fatalf("mkdir wsRoot: %v", err)
	}
	// Create a regular file at .agent so SyncToMarkdown deterministically fails.
	if err := os.WriteFile(filepath.Join(wsRoot, ".agent"), []byte("blocker"), 0o600); err != nil {
		t.Fatalf("write .agent blocker: %v", err)
	}

	memStore, err := memory.NewStore(dataDir)
	if err != nil {
		t.Fatalf("memory.NewStore: %v", err)
	}

	ws := config.Workspace{ID: "ws-mem-edge", Name: "Mem Edge", Path: wsRoot}
	res, err := ImportWorkspace(ws, ImportRequest{
		Bundle: WorkspaceBundle{
			SchemaVersion: BundleSchemaVersion,
			PinnedMemory: []memory.Entry{
				{Title: "   ", Content: "no title"},
				{Title: "No Content", Content: "  "},
				{Title: "Invalid Type Fallback", Content: "Valid body", Type: memory.EntryType("bogus"), Pinned: true},
			},
		},
		ImportMemory: true,
	}, nil, memStore, nil, nil)
	if err != nil {
		t.Fatalf("ImportWorkspace memory error: %v", err)
	}
	if res.MemoryImported != 1 || res.MemorySkipped != 2 {
		t.Errorf("memory counts = (%d, %d), want (1, 2)", res.MemoryImported, res.MemorySkipped)
	}
	// 2 empty-entry warnings + 1 SyncToMarkdown warning.
	if len(res.Warnings) != 3 {
		t.Errorf("expected 3 warnings, got %d: %#v", len(res.Warnings), res.Warnings)
	}
	entries := memStore.List(ws.ID, "")
	if len(entries) != 1 || entries[0].Type != memory.TypeConvention || entries[0].Source != "blueprint-import" {
		t.Errorf("unexpected imported entry: %+v", entries)
	}

	// memStore.Create failure via invalid workspace ID.
	resBadWS, err := ImportWorkspace(config.Workspace{ID: "bad/id", Path: wsRoot}, ImportRequest{
		Bundle: WorkspaceBundle{
			SchemaVersion: BundleSchemaVersion,
			PinnedMemory: []memory.Entry{
				{Title: "Will Fail", Content: "Body", Pinned: true},
			},
		},
		ImportMemory: true,
	}, nil, memStore, nil, nil)
	if err != nil {
		t.Fatalf("ImportWorkspace invalid wsID memory error: %v", err)
	}
	if resBadWS.MemoryImported != 0 || resBadWS.MemorySkipped != 1 || len(resBadWS.Warnings) != 1 {
		t.Errorf("unexpected Create-failure result: %+v", resBadWS)
	}

	// Non-root permission check: read-only workspace dir triggers SyncToMarkdown warning.
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		roRoot := filepath.Join(baseDir, "ws-readonly")
		if err := os.MkdirAll(roRoot, 0o555); err != nil {
			t.Fatalf("mkdir roRoot: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(roRoot, 0o755) })

		resRO, err := ImportWorkspace(config.Workspace{ID: "ws-ro", Path: roRoot}, ImportRequest{
			Bundle: WorkspaceBundle{
				SchemaVersion: BundleSchemaVersion,
				PinnedMemory: []memory.Entry{
					{Title: "RO Sync Test", Content: "Body", Pinned: true},
				},
			},
			ImportMemory: true,
		}, nil, memStore, nil, nil)
		if err != nil {
			t.Fatalf("ImportWorkspace readonly error: %v", err)
		}
		if resRO.MemoryImported != 1 || len(resRO.Warnings) != 1 || !strings.Contains(resRO.Warnings[0], "memory.md") {
			t.Errorf("expected SyncToMarkdown permission warning, got: %+v", resRO)
		}
	}
}

func TestImportWorkspace_ServiceAndAPIRequestEdgeCases(t *testing.T) {
	baseDir := t.TempDir()
	dataDir := filepath.Join(baseDir, "data")
	wsRoot := filepath.Join(baseDir, "ws")
	if err := os.MkdirAll(wsRoot, 0o755); err != nil {
		t.Fatalf("mkdir wsRoot: %v", err)
	}

	devMgr := devstack.NewManager(dataDir, nil)
	apiStore := apistudio.NewStore(dataDir)
	ws := config.Workspace{ID: "ws-svc-api", Name: "SvcAPI", Path: wsRoot}

	bundle := WorkspaceBundle{
		SchemaVersion: BundleSchemaVersion,
		CustomServices: []devstack.CreateServiceRequest{
			{Name: "", Command: "echo hi"},
			{Name: "No Cmd", Command: "   "},
			{Name: "Neg Port", Command: "echo hi", Port: -1},
			{Name: "High Port", Command: "echo hi", Port: 65536},
			{Name: "Port Zero", Command: "echo 0", WorkingDir: "", Port: 0},
			{Name: "Port Max", Command: "echo max", WorkingDir: ".", Port: 65535},
		},
		SavedRequests: []apistudio.SavedRequest{
			{Name: "No URL", Method: "GET", URL: "   "},
			{Name: "Bad Method", Method: "TRACE", URL: "http://127.0.0.1/trace"},
			{Name: "Default Method", Method: "", URL: "http://127.0.0.1/items"},
			{Name: "  default   method ", Method: "GET", URL: "http://127.0.0.1/items"},
			{Name: "Post", Method: "POST", URL: "http://127.0.0.1/items"},
			{Name: "Put", Method: "PUT", URL: "http://127.0.0.1/items"},
			{Name: "Patch", Method: "PATCH", URL: "http://127.0.0.1/items"},
			{Name: "Delete", Method: "DELETE", URL: "http://127.0.0.1/items"},
			{Name: "Head", Method: "HEAD", URL: "http://127.0.0.1/items"},
			{Name: "Options", Method: "OPTIONS", URL: "http://127.0.0.1/items"},
		},
	}

	// Dry-run covers DryRun message with RequestsAdded > 0 && RequestsSkipped > 0.
	dryRes, err := ImportWorkspace(ws, ImportRequest{
		Bundle:            bundle,
		ImportServices:    true,
		ImportAPIRequests: true,
		DryRun:            true,
	}, nil, nil, devMgr, apiStore)
	if err != nil {
		t.Fatalf("dry-run error: %v", err)
	}
	if dryRes.ServicesAdded != 2 || dryRes.RequestsAdded != 7 || dryRes.RequestsSkipped != 1 {
		t.Errorf("unexpected dry-run counts: %+v", dryRes)
	}
	if !strings.Contains(dryRes.Message, "7 API-Requests (1 übersprungen)") {
		t.Errorf("unexpected dry-run message: %q", dryRes.Message)
	}
	if len(dryRes.Warnings) != 6 {
		t.Errorf("expected 6 warnings (4 services + 2 requests), got %d: %#v", len(dryRes.Warnings), dryRes.Warnings)
	}

	// Real import persists valid services and requests.
	realRes, err := ImportWorkspace(ws, ImportRequest{
		Bundle:            bundle,
		ImportServices:    true,
		ImportAPIRequests: true,
	}, nil, nil, devMgr, apiStore)
	if err != nil {
		t.Fatalf("real import error: %v", err)
	}
	if realRes.ServicesAdded != 2 || realRes.RequestsAdded != 7 || realRes.RequestsSkipped != 1 {
		t.Errorf("unexpected real counts: %+v", realRes)
	}

	// Use a regular file as dataDir to deterministically fail SaveCustomService & SaveRequest.
	blockerFile := filepath.Join(baseDir, "not-a-dir")
	if err := os.WriteFile(blockerFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blockerFile: %v", err)
	}
	failingDev := devstack.NewManager(blockerFile, nil)
	failingAPI := apistudio.NewStore(blockerFile)
	failRes, err := ImportWorkspace(ws, ImportRequest{
		Bundle: WorkspaceBundle{
			SchemaVersion: BundleSchemaVersion,
			CustomServices: []devstack.CreateServiceRequest{
				{Name: "Fail Svc", Command: "echo hi", WorkingDir: "."},
			},
			SavedRequests: []apistudio.SavedRequest{
				{Name: "Fail Req", Method: "GET", URL: "http://127.0.0.1/fail"},
			},
		},
		ImportServices:    true,
		ImportAPIRequests: true,
	}, nil, nil, failingDev, failingAPI)
	if err != nil {
		t.Fatalf("failing stores should warn, not return error: %v", err)
	}
	if failRes.ServicesAdded != 0 || failRes.RequestsAdded != 0 || len(failRes.Warnings) != 2 {
		t.Errorf("expected 2 save-failure warnings, got: %+v", failRes)
	}
}

func TestFormatImportMessage_AllBranches(t *testing.T) {
	cases := []struct {
		name string
		res  ImportResult
		want string
	}{
		{
			name: "dry run empty",
			res:  ImportResult{DryRun: true},
			want: "Trockenlauf (Vorschau): Keine Änderungen anzuwenden.",
		},
		{
			name: "real empty",
			res:  ImportResult{DryRun: false},
			want: "Team-Blueprint verarbeitet: Keine neuen Änderungen übernommen.",
		},
		{
			name: "real all sections no skipped requests",
			res: ImportResult{
				DryRun:          false,
				PolicyUpdated:   true,
				MetadataUpdated: true,
				LayersImported:  2,
				MemoryImported:  1,
				MemorySkipped:   3,
				ServicesAdded:   4,
				RequestsAdded:   5,
				Warnings:        []string{"w1"},
			},
			want: "Team-Blueprint importiert: Policy aktualisiert, Metadaten aktualisiert, 2 Layer importiert, 1 Memory-Einträge importiert (3 übersprungen), 4 Custom-Services gespeichert, 5 API-Requests gespeichert. (1 Hinweis(e))",
		},
		{
			name: "dry run all sections with skipped requests",
			res: ImportResult{
				DryRun:          true,
				PolicyUpdated:   true,
				MetadataUpdated: true,
				LayersImported:  1,
				MemoryImported:  2,
				MemorySkipped:   1,
				ServicesAdded:   3,
				RequestsAdded:   4,
				RequestsSkipped: 2,
			},
			want: "Trockenlauf (Vorschau): Policy wird aktualisiert, Metadaten werden aktualisiert, 1 Layer, 2 Memory-Einträge neu (1 übersprungen), 3 Custom-Services, 4 API-Requests (2 übersprungen).",
		},
		{
			name: "real memory skipped only",
			res:  ImportResult{DryRun: false, MemorySkipped: 2},
			want: "Team-Blueprint importiert: 0 Memory-Einträge importiert (2 übersprungen).",
		},
		{
			name: "dry run requests skipped only",
			res:  ImportResult{DryRun: true, RequestsSkipped: 3},
			want: "Trockenlauf (Vorschau): 0 API-Requests (3 übersprungen).",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatImportMessage(tc.res); got != tc.want {
				t.Errorf("formatImportMessage() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPortableRelativePath_EdgeCases(t *testing.T) {
	cases := []struct {
		name   string
		root   string
		target string
		want   string
	}{
		{name: "empty target", root: "/ws", target: "   ", want: "."},
		{name: "root with relative inside", root: "/ws", target: "sub/dir", want: "sub/dir"},
		{name: "root equals target", root: "/ws", target: "/ws", want: "."},
		{name: "root with outside abs target", root: "/ws", target: "/other/repo", want: "repo"},
		{name: "root with slash target", root: "/ws", target: "/", want: "."},
		{name: "empty root dot", root: "", target: ".", want: "."},
		{name: "empty root relative", root: "", target: "apps/web", want: "apps/web"},
		{name: "empty root parent traversal", root: "", target: "../escape", want: "escape"},
		{name: "empty root double dot", root: "", target: "..", want: "."},
		{name: "empty root abs", root: "", target: "/a/b/svc", want: "svc"},
		{name: "empty root slash", root: "", target: "/", want: "."},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := portableRelativePath(tc.root, tc.target); got != tc.want {
				t.Errorf("portableRelativePath(%q, %q) = %q, want %q", tc.root, tc.target, got, tc.want)
			}
		})
	}
}

func TestResolveSafeWorkingDir_EdgeCasesAndSymlinks(t *testing.T) {
	baseDir := t.TempDir()
	wsRoot := filepath.Join(baseDir, "ws")
	outsideDir := filepath.Join(baseDir, "outside")
	safeSub := filepath.Join(wsRoot, "safe")
	envFile := filepath.Join(wsRoot, ".env")
	for _, dir := range []string{wsRoot, outsideDir, safeSub} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	if err := os.WriteFile(envFile, []byte("SECRET=1"), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	// Empty wsPath.
	if _, err := resolveSafeWorkingDir("  ", "sub"); err == nil {
		t.Error("expected error for empty wsPath")
	}

	// Protected wsPath.
	if _, err := resolveSafeWorkingDir(filepath.Join(baseDir, ".git"), "."); err != config.ErrProtectedPath {
		t.Errorf("expected ErrProtectedPath for protected wsPath, got %v", err)
	}

	// Empty and "." workingDir resolve to absRoot.
	for _, wd := range []string{"", "."} {
		got, err := resolveSafeWorkingDir(wsRoot, wd)
		if err != nil || got != wsRoot {
			t.Errorf("resolveSafeWorkingDir(%q) = (%q, %v), want (%q, nil)", wd, got, err, wsRoot)
		}
	}

	// Single character dir name should not trigger Windows drive check.
	if got, err := resolveSafeWorkingDir(wsRoot, "a"); err != nil || got != filepath.Join(wsRoot, "a") {
		t.Errorf("single-char subdir failed: (%q, %v)", got, err)
	}

	// Windows drive prefixes blocked.
	for _, wd := range []string{`C:\temp`, "d:/foo", "Z:bar"} {
		if _, err := resolveSafeWorkingDir(wsRoot, wd); err == nil {
			t.Errorf("expected error for Windows drive prefix %q", wd)
		}
	}

	// Symlink edge cases.
	if runtime.GOOS != "windows" {
		linkOutside := filepath.Join(wsRoot, "link-out")
		if err := os.Symlink(outsideDir, linkOutside); err != nil {
			t.Fatalf("symlink outside: %v", err)
		}
		if _, err := resolveSafeWorkingDir(wsRoot, "link-out"); err == nil || !strings.Contains(err.Error(), "Symlink-Traversal") {
			t.Errorf("expected Symlink-Traversal error, got %v", err)
		}

		linkProtected := filepath.Join(wsRoot, "link-env")
		if err := os.Symlink(envFile, linkProtected); err != nil {
			t.Fatalf("symlink protected: %v", err)
		}
		if _, err := resolveSafeWorkingDir(wsRoot, "link-env"); err != config.ErrProtectedPath {
			t.Errorf("expected ErrProtectedPath for symlink to .env, got %v", err)
		}

		linkSafe := filepath.Join(wsRoot, "link-safe")
		if err := os.Symlink(safeSub, linkSafe); err != nil {
			t.Fatalf("symlink safe: %v", err)
		}
		if got, err := resolveSafeWorkingDir(wsRoot, "link-safe"); err != nil || got != linkSafe {
			t.Errorf("expected safe symlink allowed, got (%q, %v)", got, err)
		}
	}
}

func TestHelpers_RedactionAndDedupe(t *testing.T) {
	if got := redactSecrets(""); got != "" {
		t.Errorf("redactSecrets empty = %q, want empty", got)
	}

	unclosed := "prefix -----BEGIN EC PRIVATE KEY-----\nabc123"
	if got := redactSecrets(unclosed); got != "prefix "+redactedPlaceholder {
		t.Errorf("unclosed PEM = %q", got)
	}

	dbSchemes := []string{
		"postgresql://u:p@h/db",
		"mysql://u:p@h/db",
		"mariadb://u:p@h/db",
		"mongodb://u:p@h/db",
		"redis://u:p@h/0",
		"rediss://u:p@h/0",
		"amqp://u:p@h/",
		"amqps://u:p@h/",
	}
	for _, u := range dbSchemes {
		if got := redactSecrets(u); strings.Contains(got, "u:p@") || !strings.Contains(got, "[REDACTED]@") {
			t.Errorf("DB URL not redacted: %q -> %q", u, got)
		}
	}

	if got := redactSecrets("https://x.test?apikey=1&x-api-key=2&access_token=3&auth_token=4&refresh_token=5&id_token=6&secret=7&client_secret=8&passwd=9&pwd=10&private_key=11&sig=12&signature=13&ok=yes"); strings.Contains(got, "=1&") || !strings.Contains(got, "&ok=yes") {
		t.Errorf("URL query secrets not properly redacted: %q", got)
	}

	if k1, k2 := savedRequestDedupeKey("", "http://x", "  Foo  Bar "), savedRequestDedupeKey("get", "http://x", "foo bar"); k1 != k2 {
		t.Errorf("dedupe keys differ: %q vs %q", k1, k2)
	}

	if got := redactStringSlice(nil); got == nil || len(got) != 0 {
		t.Errorf("redactStringSlice(nil) = %#v, want empty non-nil slice", got)
	}
	if got := redactStringSlice([]string{"ok", "ghp_" + "SliceSecret123456"}); got[0] != "ok" || got[1] != redactedPlaceholder {
		t.Errorf("redactStringSlice unexpected: %#v", got)
	}

	for _, tc := range []struct {
		in   string
		want bool
	}{
		{"", false},
		{"C", false},
		{"1:/foo", false},
		{"C:/foo", true},
		{`d:\bar`, true},
	} {
		if got := hasWindowsDrivePrefix(tc.in); got != tc.want {
			t.Errorf("hasWindowsDrivePrefix(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}

	if isSensitiveHeader("   ") {
		t.Error("blank header must not be sensitive")
	}
	if isSensitiveHeader("Content-Type") {
		t.Error("Content-Type must not be sensitive")
	}
	if isValidHTTPMethod("TRACE") {
		t.Error("TRACE must be invalid")
	}
}
