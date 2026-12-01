package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func boolPtr(v bool) *bool { return &v }

func setupPreviewFixture(t *testing.T) (*Runner, config.Workspace) {
	t.Helper()

	dataDir := t.TempDir()
	wsDir := t.TempDir()

	// Create a minimal Go source fixture and build its real Code Knowledge Graph.
	srcDir := filepath.Join(wsDir, "internal", "billing")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	goFixture := `package billing

import "fmt"

// InvoiceService handles billing calculations and ledger exports.
type InvoiceService struct{}

func (s *InvoiceService) CalculateTotal(cents int64) string {
	return fmt.Sprintf("%.2f EUR", float64(cents)/100)
}
`
	if err := os.WriteFile(filepath.Join(srcDir, "invoice.go"), []byte(goFixture), 0o644); err != nil {
		t.Fatalf("WriteFile invoice.go: %v", err)
	}
	g, err := codegraph.BuildGraph(wsDir)
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}
	if _, _, err := codegraph.WriteArtifacts(wsDir, g); err != nil {
		t.Fatalf("WriteArtifacts: %v", err)
	}

	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ws, err := store.AddWorkspace("BillingApp", wsDir, "Core", "mock")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatalf("NewTracker: %v", err)
	}
	guardian := telemetry.NewGuardian(tracker, store)
	collector := telemetry.NewMetricsCollector()
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	r := New(evBus, reg, store, tracker, guardian, collector)

	// Attach structured Long-Term Memory with pinned & relevant entries.
	memStore, err := memory.NewStore(dataDir)
	if err != nil {
		t.Fatalf("memory.NewStore: %v", err)
	}
	if _, err := memStore.Create(ws.ID, memory.Entry{
		Type:    memory.TypeADR,
		Title:   "Billing Ledger Precision",
		Content: "All invoice amounts must be stored in integer EUR cents to avoid floating-point drift.",
		Tags:    []string{"billing", "invoice"},
		Pinned:  true,
	}); err != nil {
		t.Fatalf("memStore.Create: %v", err)
	}
	r.SetMemoryStore(memStore)

	// Attach SSH Store with a host and group assigned to the workspace.
	sshStore, err := sshclient.NewStore(dataDir)
	if err != nil {
		t.Fatalf("sshclient.NewStore: %v", err)
	}
	host, err := sshStore.Add(sshclient.Host{
		Name: "Billing Staging",
		Host: "10.0.10.25",
		Port: 22,
		User: "deploy",
	})
	if err != nil {
		t.Fatalf("sshStore.Add: %v", err)
	}
	grp, err := sshStore.UpsertGroup(sshclient.SSHGroup{
		Name:            "Staging Cluster",
		Description:     "Read-only staging diagnostics",
		HostIDs:         []string{host.ID},
		AccessMode:      sshclient.AccessReadOnly,
		AllowedCommands: []string{"journalctl", "uptime"},
	})
	if err != nil {
		t.Fatalf("sshStore.UpsertGroup: %v", err)
	}
	ws.SSHGroups = []string{grp.ID}
	r.SetSSHStore(sshStore)

	return r, ws
}

func sectionByID(t *testing.T, sections []ContextSection, id string) ContextSection {
	t.Helper()
	for _, s := range sections {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("section %q not found in %+v", id, sections)
	return ContextSection{}
}

func TestPreviewContextAllEnabledAndToggleReduction(t *testing.T) {
	r, ws := setupPreviewFixture(t)
	prompt := "Implementiere eine neue InvoiceService Methode für Gutschriften im billing Paket."

	full := r.PreviewContext(ws, "round", prompt, "backend", ContextOptions{})

	if full.WorkspaceID != ws.ID {
		t.Fatalf("WorkspaceID = %q, want %q", full.WorkspaceID, ws.ID)
	}
	if full.LayerID != "backend" {
		t.Fatalf("LayerID = %q, want %q", full.LayerID, "backend")
	}
	if full.Sections == nil || len(full.Sections) != 5 {
		t.Fatalf("expected 5 non-nil sections, got %d", len(full.Sections))
	}

	if full.PolicyTokens <= 0 || full.MemoryTokens <= 0 || full.GraphTokens <= 0 || full.SSHTokens <= 0 || full.PromptTokens <= 0 {
		t.Fatalf("expected all token buckets > 0, got %+v", full)
	}

	wantTotal := full.PolicyTokens + full.MemoryTokens + full.GraphTokens + full.SSHTokens + full.PromptTokens
	if full.TotalTokens != wantTotal {
		t.Fatalf("TotalTokens = %d, want %d", full.TotalTokens, wantTotal)
	}

	for _, sec := range full.Sections {
		if !sec.Enabled {
			t.Errorf("section %q expected enabled=true", sec.ID)
		}
		if sec.Chars <= 0 {
			t.Errorf("section %q expected chars > 0", sec.ID)
		}
		wantTok := int64((sec.Chars + 3) / 4)
		if sec.Tokens != wantTok {
			t.Errorf("section %q tokens = %d, want %d (chars=%d)", sec.ID, sec.Tokens, wantTok, sec.Chars)
		}
		if sec.Preview == "" {
			t.Errorf("section %q expected non-empty preview", sec.ID)
		}
		if len([]rune(sec.Preview)) > contextPreviewMaxRunes+1 {
			t.Errorf("section %q preview too long: %d runes", sec.ID, len([]rune(sec.Preview)))
		}
	}

	// Verify toggling off each individual context section accurately drops its tokens.
	cases := []struct {
		name           string
		opts           ContextOptions
		disabledID     string
		expectedDrop   int64
		checkBreakdown func(t *testing.T, b ContextBreakdown)
	}{
		{
			name:         "disable policies",
			opts:         ContextOptions{IncludePolicies: boolPtr(false)},
			disabledID:   "policies",
			expectedDrop: full.PolicyTokens,
			checkBreakdown: func(t *testing.T, b ContextBreakdown) {
				if b.PolicyTokens != 0 {
					t.Errorf("PolicyTokens = %d, want 0", b.PolicyTokens)
				}
				if b.MemoryTokens != full.MemoryTokens || b.GraphTokens != full.GraphTokens || b.SSHTokens != full.SSHTokens {
					t.Errorf("unrelated token counts changed: got %+v", b)
				}
			},
		},
		{
			name:         "disable memory",
			opts:         ContextOptions{IncludeMemory: boolPtr(false)},
			disabledID:   "memory",
			expectedDrop: full.MemoryTokens,
			checkBreakdown: func(t *testing.T, b ContextBreakdown) {
				if b.MemoryTokens != 0 {
					t.Errorf("MemoryTokens = %d, want 0", b.MemoryTokens)
				}
				if b.PolicyTokens != full.PolicyTokens || b.GraphTokens != full.GraphTokens || b.SSHTokens != full.SSHTokens {
					t.Errorf("unrelated token counts changed: got %+v", b)
				}
			},
		},
		{
			name:         "disable graph",
			opts:         ContextOptions{IncludeGraph: boolPtr(false)},
			disabledID:   "graph",
			expectedDrop: full.GraphTokens,
			checkBreakdown: func(t *testing.T, b ContextBreakdown) {
				if b.GraphTokens != 0 {
					t.Errorf("GraphTokens = %d, want 0", b.GraphTokens)
				}
				if b.PolicyTokens != full.PolicyTokens || b.MemoryTokens != full.MemoryTokens || b.SSHTokens != full.SSHTokens {
					t.Errorf("unrelated token counts changed: got %+v", b)
				}
			},
		},
		{
			name:         "disable ssh",
			opts:         ContextOptions{IncludeSSH: boolPtr(false)},
			disabledID:   "ssh",
			expectedDrop: full.SSHTokens,
			checkBreakdown: func(t *testing.T, b ContextBreakdown) {
				if b.SSHTokens != 0 {
					t.Errorf("SSHTokens = %d, want 0", b.SSHTokens)
				}
				if b.PolicyTokens != full.PolicyTokens || b.MemoryTokens != full.MemoryTokens || b.GraphTokens != full.GraphTokens {
					t.Errorf("unrelated token counts changed: got %+v", b)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := r.PreviewContext(ws, "round", prompt, "backend", tc.opts)
			tc.checkBreakdown(t, got)
			if got.TotalTokens != full.TotalTokens-tc.expectedDrop {
				t.Errorf("TotalTokens = %d, want %d (drop %d)", got.TotalTokens, full.TotalTokens-tc.expectedDrop, tc.expectedDrop)
			}
			sec := sectionByID(t, got.Sections, tc.disabledID)
			if sec.Enabled || sec.Tokens != 0 || sec.Chars != 0 || sec.Preview != "" {
				t.Errorf("disabled section %q should be zeroed, got %+v", tc.disabledID, sec)
			}
		})
	}

	// Disabling all optional context layers leaves only prompt tokens.
	minimal := r.PreviewContext(ws, "round", prompt, "", ContextOptions{
		IncludePolicies: boolPtr(false),
		IncludeMemory:   boolPtr(false),
		IncludeGraph:    boolPtr(false),
		IncludeSSH:      boolPtr(false),
	})
	if minimal.TotalTokens != full.PromptTokens {
		t.Fatalf("minimal TotalTokens = %d, want PromptTokens=%d", minimal.TotalTokens, full.PromptTokens)
	}
	if minimal.PolicyTokens != 0 || minimal.MemoryTokens != 0 || minimal.GraphTokens != 0 || minimal.SSHTokens != 0 {
		t.Fatalf("expected all optional context tokens to be 0, got %+v", minimal)
	}
}

func TestPreviewContextLegacyMemoryFallbackAndEmptyPrompt(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	// Write legacy .agents/memory.md file without attaching memoryStore to runner.
	agentsDir := filepath.Join(wsDir, ".agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatalf("MkdirAll .agents: %v", err)
	}
	memMD := "# Project Memory\n- Always run go test -race before opening a PR.\n"
	if err := os.WriteFile(filepath.Join(agentsDir, "memory.md"), []byte(memMD), 0o644); err != nil {
		t.Fatalf("WriteFile memory.md: %v", err)
	}

	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ws, err := store.AddWorkspace("FallbackRepo", wsDir, "Core", "mock")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatalf("NewTracker: %v", err)
	}
	r := New(evBus, providers.NewRegistry(config.CustomProviderConfig{}), store, tracker, telemetry.NewGuardian(tracker, store), telemetry.NewMetricsCollector())

	// Empty prompt in "round" mode still calculates policy + default round preamble and legacy memory.
	got := r.PreviewContext(ws, "round", "", "", ContextOptions{})
	if got.MemoryTokens <= 0 {
		t.Fatalf("expected fallback .agents/memory.md tokens > 0, got %d", got.MemoryTokens)
	}
	memSec := sectionByID(t, got.Sections, "memory")
	if !strings.Contains(memSec.Preview, "go test -race") {
		t.Errorf("expected memory preview to contain legacy memory text, got %q", memSec.Preview)
	}
	if got.PolicyTokens <= 0 {
		t.Fatalf("expected policy tokens > 0 in round mode with empty prompt")
	}
	if got.PromptTokens != 0 {
		t.Fatalf("expected prompt tokens = 0 for empty prompt, got %d", got.PromptTokens)
	}
	if got.GraphTokens != 0 {
		t.Fatalf("expected graph tokens = 0 when no graph exists, got %d", got.GraphTokens)
	}
	if got.SSHTokens != 0 {
		t.Fatalf("expected ssh tokens = 0 when no ssh groups configured, got %d", got.SSHTokens)
	}
}
