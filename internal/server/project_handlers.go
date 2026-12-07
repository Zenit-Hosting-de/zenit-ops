package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
)

// handleExportWorkspace handles GET and POST /api/workspaces/{id}/export.
// It exports a portable ProjectBlueprint (including structured memories if configured) and returns the blueprint JSON.
// Only POST (covered by the CSRF check) also persists a backup snapshot under <dataDir>/backups/<workspaceID>.json.
func (s *Server) handleExportWorkspace(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	bp, err := s.deps.Store.ExportBlueprint(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}

	if s.deps.Memory != nil {
		bp.MemoryEntries = s.deps.Memory.List(id, "")
	}

	if r.Method == http.MethodPost {
		if backupPath, err := s.deps.Store.SaveBackupSnapshot(id, bp); err == nil && backupPath != "" {
			w.Header().Set("X-Zenit-Backup-Path", backupPath)
		}
	}

	if dl := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("download"))); dl == "1" || dl == "true" {
		safeName := strings.NewReplacer("/", "-", "\\", "-", "\"", "", " ", "_").Replace(bp.Workspace.Name)
		if safeName == "" {
			safeName = id
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", safeName+"-blueprint.json"))
	}

	writeJSON(w, http.StatusOK, bp)
}

// handleImportWorkspace handles POST /api/workspaces/import.
// It decodes a ProjectBlueprint (including optional memoryEntries), imports the workspace atomically
// via Store.ImportBlueprint, imports any memory entries, and returns { workspace, importedMemories }.
func (s *Server) handleImportWorkspace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SchemaVersion string                           `json:"schemaVersion"`
		ExportedAt    time.Time                        `json:"exportedAt"`
		Workspace     config.ProjectBlueprintWorkspace `json:"workspace"`
		MemoryEntries []memory.Entry                   `json:"memoryEntries,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid blueprint payload")
		return
	}

	bp := config.ProjectBlueprint{
		SchemaVersion: body.SchemaVersion,
		ExportedAt:    body.ExportedAt,
		Workspace:     body.Workspace,
	}

	ws, err := s.deps.Store.ImportBlueprint(bp)
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	importedMemories := 0
	if s.deps.Memory != nil && len(body.MemoryEntries) > 0 {
		importedMemories = s.deps.Memory.ImportEntries(ws.ID, body.MemoryEntries)
	}

	view := workspaceView{
		Workspace: ws,
	}
	if s.deps.Runner != nil {
		view.Runtime = s.deps.Runner.State(ws.ID)
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"workspace":        view,
		"importedMemories": importedMemories,
	})
}

// handleUpdateWorkspaceMeta handles PATCH /api/workspaces/{id}/meta.
// It updates durable workspace metadata (description, tags, pinned, archived, group) and returns the updated workspace.
func (s *Server) handleUpdateWorkspaceMeta(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var patch config.ProjectMetaPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request payload")
		return
	}

	ws, err := s.deps.Store.UpdateWorkspaceMeta(id, patch)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}

	view := workspaceView{
		Workspace: ws,
	}
	if s.deps.Runner != nil {
		view.Runtime = s.deps.Runner.State(ws.ID)
	}

	writeJSON(w, http.StatusOK, view)
}
