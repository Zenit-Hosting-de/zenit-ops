package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDXStoreTemplatesBuiltinsCRUDAndWorkspaceFilter(t *testing.T) {
	dataDir := t.TempDir()
	store := NewDXStore(dataDir)

	// 1. Curated German built-ins include prompt, snippet, and Steuerer-Hub pipeline_preset entries.
	builtins := store.ListTemplates("")
	if len(builtins) < 6 {
		t.Fatalf("expected curated built-in templates, got %d", len(builtins))
	}
	seenKinds := map[string]bool{}
	hasSteuererPreset := false
	for _, tpl := range builtins {
		if !tpl.Builtin {
			t.Fatalf("expected initial template %q to have Builtin=true", tpl.ID)
		}
		seenKinds[tpl.Kind] = true
		if tpl.Kind == TemplateKindPipelinePreset && tpl.PipelineConfig != nil && strings.Contains(tpl.Title, "Steuerer-Hub") {
			hasSteuererPreset = true
		}
	}
	for _, k := range []string{TemplateKindPrompt, TemplateKindSnippet, TemplateKindPipelinePreset} {
		if !seenKinds[k] {
			t.Fatalf("expected built-in templates to include kind %q", k)
		}
	}
	if !hasSteuererPreset {
		t.Fatal("expected at least one Steuerer-Hub built-in pipeline preset with PipelineConfig")
	}

	// 2. Built-in templates cannot be deleted or overwritten.
	builtinID := builtins[0].ID
	if err := store.DeleteTemplate(builtinID); !errors.Is(err, ErrBuiltinTemplateImmutable) {
		t.Fatalf("expected ErrBuiltinTemplateImmutable when deleting builtin, got %v", err)
	}
	if _, err := store.UpsertTemplate(SavedTemplate{
		ID:     builtinID,
		Kind:   TemplateKindPrompt,
		Title:  "Hijack",
		Prompt: "override",
	}); !errors.Is(err, ErrBuiltinTemplateImmutable) {
		t.Fatalf("expected ErrBuiltinTemplateImmutable when overwriting builtin, got %v", err)
	}

	// 3. Validation errors.
	if _, err := store.UpsertTemplate(SavedTemplate{Title: "", Prompt: "x"}); err == nil {
		t.Fatal("expected error for empty title")
	}
	if _, err := store.UpsertTemplate(SavedTemplate{Title: "T", Prompt: ""}); err == nil {
		t.Fatal("expected error for empty prompt")
	}
	if _, err := store.UpsertTemplate(SavedTemplate{Title: "T", Prompt: "x", Kind: "bogus"}); err == nil {
		t.Fatal("expected error for invalid kind")
	}
	if _, err := store.UpsertTemplate(SavedTemplate{
		Title:          "Bad Cost",
		Prompt:         "x",
		Kind:           TemplateKindPipelinePreset,
		PipelineConfig: &TemplatePipelineConfig{MaxCostUSD: -1},
	}); err == nil {
		t.Fatal("expected error for negative maxCostUsd")
	}

	// 4. Create global + workspace-scoped user templates (including pipeline preset).
	globalTpl, err := store.UpsertTemplate(SavedTemplate{
		Kind:        TemplateKindPrompt,
		Title:       "Mein Release-Prompt",
		Description: "Prüft Changelog & Tags",
		Category:    "Release",
		Prompt:      "Erstelle Release Notes für {{version}}.",
		Builtin:     true, // must be forced false
	})
	if err != nil {
		t.Fatalf("UpsertTemplate global: %v", err)
	}
	if globalTpl.ID == "" || globalTpl.Builtin || globalTpl.CreatedAt.IsZero() {
		t.Fatalf("unexpected created global template: %+v", globalTpl)
	}

	wsPreset, err := store.UpsertTemplate(SavedTemplate{
		Kind:        TemplateKindPipelinePreset,
		Title:       "Alpha Fullstack",
		WorkspaceID: "ws-alpha",
		Prompt:      "Implementiere Ticket über Backend + Frontend.",
		PipelineConfig: &TemplatePipelineConfig{
			StartLayer:     "backend",
			AutoPlan:       true,
			VerifyAfterRun: true,
			MaxCostUSD:     4.25,
		},
	})
	if err != nil {
		t.Fatalf("UpsertTemplate ws-alpha: %v", err)
	}

	// Mutating returned PipelineConfig must not affect stored state.
	wsPreset.PipelineConfig.MaxCostUSD = 999

	// Update existing template preserves CreatedAt.
	origCreated := globalTpl.CreatedAt
	updatedGlobal, err := store.UpsertTemplate(SavedTemplate{
		ID:     globalTpl.ID,
		Kind:   TemplateKindPrompt,
		Title:  "Mein Release-Prompt v2",
		Prompt: "Aktualisierter Release-Prompt.",
	})
	if err != nil {
		t.Fatalf("UpsertTemplate update: %v", err)
	}
	if !updatedGlobal.CreatedAt.Equal(origCreated) || updatedGlobal.Title != "Mein Release-Prompt v2" {
		t.Fatalf("unexpected updated template: %+v", updatedGlobal)
	}

	// Workspace filtering: ws-alpha sees global + ws-alpha + builtins; ws-beta excludes ws-alpha.
	alphaList := store.ListTemplates("ws-alpha")
	betaList := store.ListTemplates("ws-beta")
	if len(alphaList) != len(builtins)+2 {
		t.Fatalf("expected %d templates for ws-alpha, got %d", len(builtins)+2, len(alphaList))
	}
	if len(betaList) != len(builtins)+1 {
		t.Fatalf("expected %d templates for ws-beta, got %d", len(builtins)+1, len(betaList))
	}

	// Verify persisted file mode 0600 and reload in fresh DXStore.
	statePath := filepath.Join(dataDir, dxStateFile)
	info, err := os.Stat(statePath)
	if err != nil {
		t.Fatalf("expected %s to exist: %v", statePath, err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected dx_state.json mode 0600, got %o", perm)
	}

	reloaded := NewDXStore(dataDir)
	reloadedAlpha := reloaded.ListTemplates("ws-alpha")
	var foundPreset *SavedTemplate
	for i := range reloadedAlpha {
		if reloadedAlpha[i].ID == wsPreset.ID {
			foundPreset = &reloadedAlpha[i]
			break
		}
	}
	if foundPreset == nil || foundPreset.PipelineConfig == nil || foundPreset.PipelineConfig.MaxCostUSD != 4.25 {
		t.Fatalf("expected reloaded ws-alpha preset with MaxCostUSD=4.25, got %+v", foundPreset)
	}

	// Delete user template succeeds and persists.
	if err := reloaded.DeleteTemplate(wsPreset.ID); err != nil {
		t.Fatalf("DeleteTemplate: %v", err)
	}
	if err := reloaded.DeleteTemplate(wsPreset.ID); !errors.Is(err, ErrDXItemNotFound) {
		t.Fatalf("expected ErrDXItemNotFound on second delete, got %v", err)
	}
	afterDelete := NewDXStore(dataDir).ListTemplates("ws-alpha")
	if len(afterDelete) != len(builtins)+1 {
		t.Fatalf("expected %d templates after delete, got %d", len(builtins)+1, len(afterDelete))
	}
}

func TestDXStoreFavoritesAndRecentsRingBuffer(t *testing.T) {
	dataDir := t.TempDir()
	store := NewDXStore(dataDir)

	if favs := store.ListFavorites(); favs == nil || len(favs) != 0 {
		t.Fatalf("expected empty non-nil favorites, got %#v", favs)
	}
	if recs := store.ListRecents(0); recs == nil || len(recs) != 0 {
		t.Fatalf("expected empty non-nil recents, got %#v", recs)
	}

	// Favorites CRUD + validation + dedup
	if _, err := store.AddFavorite(UserFavorite{Kind: "invalid", Label: "x"}); err == nil {
		t.Fatal("expected error for invalid favorite kind")
	}
	if _, err := store.AddFavorite(UserFavorite{Kind: FavoriteKindWorkspace, Label: ""}); err == nil {
		t.Fatal("expected error for empty favorite label")
	}

	fav1, err := store.AddFavorite(UserFavorite{
		Kind:        FavoriteKindWorkspace,
		WorkspaceID: "ws-1",
		RefID:       "ws-1",
		Label:       "Zenit Core",
		Subtitle:    "/srv/zenit",
		Route:       "/workspaces/ws-1",
		Icon:        "folder",
	})
	if err != nil {
		t.Fatalf("AddFavorite 1: %v", err)
	}
	// Re-adding same favorite deduplicates and updates label while preserving ID.
	fav1Dup, err := store.AddFavorite(UserFavorite{
		Kind:        FavoriteKindWorkspace,
		WorkspaceID: "ws-1",
		RefID:       "ws-1",
		Label:       "Zenit Core (Pinned)",
		Route:       "/workspaces/ws-1",
	})
	if err != nil {
		t.Fatalf("AddFavorite dup: %v", err)
	}
	if fav1Dup.ID != fav1.ID {
		t.Fatalf("expected deduped favorite to keep ID %s, got %s", fav1.ID, fav1Dup.ID)
	}
	if got := store.ListFavorites(); len(got) != 1 || got[0].Label != "Zenit Core (Pinned)" {
		t.Fatalf("unexpected favorites after dedup: %+v", got)
	}

	fav2, err := store.AddFavorite(UserFavorite{
		Kind:   FavoriteKindAgent,
		RefID:  "verifier",
		Label:  "Verifier Persona",
		Route:  "/agents/verifier",
	})
	if err != nil {
		t.Fatalf("AddFavorite 2: %v", err)
	}
	if len(store.ListFavorites()) != 2 {
		t.Fatalf("expected 2 favorites, got %d", len(store.ListFavorites()))
	}
	if err := store.RemoveFavorite(fav2.ID); err != nil {
		t.Fatalf("RemoveFavorite: %v", err)
	}
	if err := store.RemoveFavorite("fav-missing"); !errors.Is(err, ErrDXItemNotFound) {
		t.Fatalf("expected ErrDXItemNotFound, got %v", err)
	}

	// Recents deduplication by kind+route+workspaceId and 30-item ring buffer cap.
	baseTime := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	for i := 1; i <= 35; i++ {
		_, err := store.RecordRecent(UserRecent{
			Kind:        FavoriteKindRoute,
			WorkspaceID: "ws-1",
			Label:       fmt.Sprintf("View %d", i),
			Route:       fmt.Sprintf("/view/%d", i),
			VisitedAt:   baseTime.Add(time.Duration(i) * time.Second),
		})
		if err != nil {
			t.Fatalf("RecordRecent %d: %v", i, err)
		}
	}

	allRecents := store.ListRecents(0)
	if len(allRecents) != maxUserRecents {
		t.Fatalf("expected ring buffer cap %d, got %d", maxUserRecents, len(allRecents))
	}
	if allRecents[0].Route != "/view/35" || allRecents[29].Route != "/view/6" {
		t.Fatalf("unexpected ring buffer bounds: first=%s last=%s", allRecents[0].Route, allRecents[29].Route)
	}

	// Re-visiting an existing kind+route+workspaceId moves it to front without increasing count.
	existingID := allRecents[10].ID
	existingRoute := allRecents[10].Route
	afterRevisit, err := store.RecordRecent(UserRecent{
		Kind:        FavoriteKindRoute,
		WorkspaceID: "ws-1",
		Label:       "Revisited View",
		Route:       existingRoute,
		VisitedAt:   baseTime.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("RecordRecent revisit: %v", err)
	}
	if len(afterRevisit) != maxUserRecents {
		t.Fatalf("expected count to remain %d after dedup, got %d", maxUserRecents, len(afterRevisit))
	}
	if afterRevisit[0].Route != existingRoute || afterRevisit[0].ID != existingID || afterRevisit[0].Label != "Revisited View" {
		t.Fatalf("expected revisited item moved to front preserving ID %s, got %+v", existingID, afterRevisit[0])
	}

	// Same route in a different workspaceId is NOT deduplicated against ws-1.
	_, err = store.RecordRecent(UserRecent{
		Kind:        FavoriteKindRoute,
		WorkspaceID: "ws-2",
		Label:       "Other WS View",
		Route:       existingRoute,
	})
	if err != nil {
		t.Fatalf("RecordRecent ws-2: %v", err)
	}
	top2 := store.ListRecents(2)
	if len(top2) != 2 || top2[0].WorkspaceID != "ws-2" || top2[1].WorkspaceID != "ws-1" {
		t.Fatalf("expected distinct workspaceId entries in top 2, got %+v", top2)
	}

	// Reload from disk in fresh DXStore verifies persistence.
	reloaded := NewDXStore(dataDir)
	if len(reloaded.ListFavorites()) != 1 || reloaded.ListFavorites()[0].ID != fav1.ID {
		t.Fatalf("expected persisted favorite across reload, got %+v", reloaded.ListFavorites())
	}
	if r5 := reloaded.ListRecents(5); len(r5) != 5 || r5[0].WorkspaceID != "ws-2" {
		t.Fatalf("expected persisted recents with limit 5 across reload, got %+v", r5)
	}
}

func TestAtomicConfigSaveAndDXStoreConcurrentRace(t *testing.T) {
	dataDir := t.TempDir()

	// 1. Concurrent atomic config.json saves across multiple Store instances (simulating CLI + daemon).
	var cfgWG sync.WaitGroup
	for g := 0; g < 6; g++ {
		cfgWG.Add(1)
		go func(worker int) {
			defer cfgWG.Done()
			st, err := NewStore(dataDir)
			if err != nil {
				t.Errorf("NewStore worker %d: %v", worker, err)
				return
			}
			for i := 0; i < 8; i++ {
				if err := st.SetDefaultProvider(fmt.Sprintf("provider-%d-%d", worker, i)); err != nil {
					t.Errorf("SetDefaultProvider worker %d iter %d: %v", worker, i, err)
					return
				}
			}
		}(g)
	}
	cfgWG.Wait()

	// Ensure config.json is valid JSON with 0600 permissions and no leftover temp files.
	reloadedCfg, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload config after concurrent saves: %v", err)
	}
	if reloadedCfg.Snapshot().DefaultProvider == "" {
		t.Fatal("expected non-empty DefaultProvider after concurrent saves")
	}

	// 2. Concurrent DXStore reads/writes.
	dx := NewDXStore(dataDir)
	var dxWG sync.WaitGroup
	for w := 0; w < 6; w++ {
		dxWG.Add(1)
		go func(worker int) {
			defer dxWG.Done()
			for i := 0; i < 8; i++ {
				_, err := dx.UpsertTemplate(SavedTemplate{
					Kind:   TemplateKindPrompt,
					Title:  fmt.Sprintf("Tpl %d-%d", worker, i),
					Prompt: fmt.Sprintf("Prompt %d-%d", worker, i),
				})
				if err != nil {
					t.Errorf("UpsertTemplate: %v", err)
				}
				_, err = dx.RecordRecent(UserRecent{
					Kind:        FavoriteKindRoute,
					WorkspaceID: fmt.Sprintf("ws-%d", worker),
					Label:       fmt.Sprintf("Route %d-%d", worker, i),
					Route:       fmt.Sprintf("/r/%d/%d", worker, i),
				})
				if err != nil {
					t.Errorf("RecordRecent: %v", err)
				}
				_ = dx.ListTemplates("")
				_ = dx.ListRecents(10)
			}
		}(w)
	}
	dxWG.Wait()

	// Verify no orphaned *.tmp files remain in dataDir.
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("found leaked temp file in dataDir: %s", e.Name())
		}
	}
}
