package server

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// AgentLayerMigrationResult reports the migration result for an individual multi-repo layer.
type AgentLayerMigrationResult struct {
	LayerID   string                      `json:"layerId"`
	LayerName string                      `json:"layerName"`
	Result    config.AgentMigrationResult `json:"result"`
}

// AgentMigrateResponse embeds the canonical AgentMigrationResult at top level (100% compatible
// with single-repo clients) and optionally includes per-layer results for multi-repo workspaces.
type AgentMigrateResponse struct {
	config.AgentMigrationResult
	Layers []AgentLayerMigrationResult `json:"layers,omitempty"`
}

// handleMigrateAgentDir handles POST /api/workspaces/{id}/agent/migrate.
// It migrates legacy .agents/ and .agentsignore (plus optional non-destructive .claude/ & CLAUDE.md import)
// into the canonical vendor-neutral .agent/ layout for the workspace root and any distinct multi-repo layers.
func (s *Server) handleMigrateAgentDir(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		DryRun            bool  `json:"dryRun"`
		IncludeClaude     *bool `json:"includeClaude"`
		RemoveEmptyLegacy *bool `json:"removeEmptyLegacy"`
		RewriteRefs       *bool `json:"rewriteRefs"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	opts := config.DefaultAgentMigrationOptions()
	opts.DryRun = body.DryRun
	if body.IncludeClaude != nil {
		opts.IncludeClaude = *body.IncludeClaude
	}
	if body.RemoveEmptyLegacy != nil {
		opts.RemoveEmptyLegacy = *body.RemoveEmptyLegacy
	}
	if body.RewriteRefs != nil {
		opts.RewriteRefs = *body.RewriteRefs
	}

	rootRes, err := config.MigrateAgentDir(ws.Path, opts)
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	resp := AgentMigrateResponse{
		AgentMigrationResult: rootRes,
	}

	// Migrate any distinct multi-repo layer paths attached to the workspace.
	if len(ws.Layers) > 0 {
		seen := map[string]bool{
			filepath.Clean(ws.Path): true,
		}
		var layerResults []AgentLayerMigrationResult
		for _, layer := range ws.Layers {
			layerPath := filepath.Clean(resolveWorkspaceLayerPath(ws.Path, layer.Path))
			if layerPath == "" || layerPath == "." || seen[layerPath] {
				continue
			}
			seen[layerPath] = true

			if config.IsProtectedPath(layerPath) {
				writeErr(w, http.StatusForbidden, config.ErrProtectedPath.Error())
				return
			}

			lRes, lErr := config.MigrateAgentDir(layerPath, opts)
			if lErr != nil {
				if errors.Is(lErr, config.ErrProtectedPath) {
					writeErr(w, http.StatusForbidden, lErr.Error())
					return
				}
				resp.Skipped = append(resp.Skipped, fmt.Sprintf("[%s] %v", layer.ID, lErr))
				continue
			}

			layerName := strings.TrimSpace(layer.Name)
			if layerName == "" {
				layerName = layer.ID
			}
			layerResults = append(layerResults, AgentLayerMigrationResult{
				LayerID:   layer.ID,
				LayerName: layerName,
				Result:    lRes,
			})

			prefix := layer.ID + ":"
			for _, item := range lRes.Migrated {
				resp.Migrated = append(resp.Migrated, prefix+item)
			}
			for _, item := range lRes.Merged {
				resp.Merged = append(resp.Merged, prefix+item)
			}
			for _, item := range lRes.ClaudeImported {
				resp.ClaudeImported = append(resp.ClaudeImported, prefix+item)
			}
			for _, item := range lRes.Skipped {
				resp.Skipped = append(resp.Skipped, prefix+item)
			}
			for _, item := range lRes.RemovedLegacy {
				resp.RemovedLegacy = append(resp.RemovedLegacy, prefix+item)
			}
			if lRes.Changed {
				resp.Changed = true
			}
		}

		if len(layerResults) > 0 {
			resp.Layers = layerResults
			sort.Strings(resp.Migrated)
			sort.Strings(resp.Merged)
			sort.Strings(resp.ClaudeImported)
			sort.Strings(resp.Skipped)
			sort.Strings(resp.RemovedLegacy)
			resp.Summary = formatAggregatedMigrationSummary(resp.AgentMigrationResult, len(layerResults))
		}
	}

	if !opts.DryRun && resp.Changed && s.deps.Bus != nil {
		s.deps.Bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    "zenit-ops",
			AgentName:   "agent-migrate",
			Type:        bus.EventTask,
			Message:     resp.Summary,
			Data:        map[string]any{"result": resp},
		})
	}

	writeJSON(w, http.StatusOK, resp)
}

func formatAggregatedMigrationSummary(res config.AgentMigrationResult, extraLayers int) string {
	prefix := "Agent-Migration (.agent/)"
	if res.DryRun {
		prefix = "Agent-Migration Dry-Run (.agent/)"
	}
	if !res.Changed && len(res.Skipped) == 0 {
		return fmt.Sprintf("%s (+%d Ebenen): Bereits aktuell — keine Legacy-Dateien gefunden.", prefix, extraLayers)
	}
	return fmt.Sprintf(
		"%s (+%d Ebenen): %d migriert, %d zusammengeführt, %d aus .claude/ importiert, %d übersprungen, %d Legacy-Pfade bereinigt.",
		prefix, extraLayers, len(res.Migrated), len(res.Merged), len(res.ClaudeImported), len(res.Skipped), len(res.RemovedLegacy),
	)
}
