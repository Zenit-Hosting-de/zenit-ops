package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
)

// handleListLTM handles GET /api/workspaces/{id}/ltm?type=...
func (s *Server) handleListLTM(w http.ResponseWriter, r *http.Request) {
	if s.deps.Memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "long-term memory store unavailable")
		return
	}
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	filterType := strings.TrimSpace(r.URL.Query().Get("type"))
	entries := s.deps.Memory.List(ws.ID, filterType)
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

// handleSearchLTM handles GET /api/workspaces/{id}/ltm/search?q=...&type=...
func (s *Server) handleSearchLTM(w http.ResponseWriter, r *http.Request) {
	if s.deps.Memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "long-term memory store unavailable")
		return
	}
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	query := r.URL.Query().Get("q")
	filterType := strings.TrimSpace(r.URL.Query().Get("type"))
	entries := s.deps.Memory.Search(ws.ID, query, filterType)
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

// handleCreateLTM handles POST /api/workspaces/{id}/ltm
func (s *Server) handleCreateLTM(w http.ResponseWriter, r *http.Request) {
	if s.deps.Memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "long-term memory store unavailable")
		return
	}
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		Type    memory.EntryType `json:"type"`
		Title   string           `json:"title"`
		Content string           `json:"content"`
		Tags    []string         `json:"tags"`
		Pinned  bool             `json:"pinned"`
		Source  string           `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}

	entry, err := s.deps.Memory.Create(ws.ID, memory.Entry{
		Type:    body.Type,
		Title:   body.Title,
		Content: body.Content,
		Tags:    body.Tags,
		Pinned:  body.Pinned,
		Source:  body.Source,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	if strings.TrimSpace(ws.Path) != "" {
		_ = s.deps.Memory.SyncToMarkdown(ws.ID, ws.Path)
	}
	if s.deps.Bus != nil {
		s.deps.Bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    "zenit-ops",
			AgentName:   "memory",
			Type:        bus.EventHandoff,
			Message:     fmt.Sprintf("Langzeit-Speicher: [%s] %s hinzugefügt.", entry.Type, entry.Title),
		})
	}
	writeJSON(w, http.StatusCreated, entry)
}

// handleUpdateLTM handles PUT /api/workspaces/{id}/ltm/{entryId}
func (s *Server) handleUpdateLTM(w http.ResponseWriter, r *http.Request) {
	if s.deps.Memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "long-term memory store unavailable")
		return
	}
	id := r.PathValue("id")
	entryID := r.PathValue("entryId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		Type    memory.EntryType `json:"type"`
		Title   string           `json:"title"`
		Content string           `json:"content"`
		Tags    []string         `json:"tags"`
		Pinned  *bool            `json:"pinned"`
		Source  string           `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}

	existing, found := s.deps.Memory.Get(ws.ID, entryID)
	if !found {
		writeErr(w, http.StatusNotFound, memory.ErrNotFound.Error())
		return
	}
	pinned := existing.Pinned
	if body.Pinned != nil {
		pinned = *body.Pinned
	}

	updated, err := s.deps.Memory.Update(ws.ID, entryID, memory.Entry{
		Type:    body.Type,
		Title:   body.Title,
		Content: body.Content,
		Tags:    body.Tags,
		Pinned:  pinned,
		Source:  body.Source,
	})
	if err != nil {
		if errors.Is(err, memory.ErrNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	if strings.TrimSpace(ws.Path) != "" {
		_ = s.deps.Memory.SyncToMarkdown(ws.ID, ws.Path)
	}
	writeJSON(w, http.StatusOK, updated)
}

// handleDeleteLTM handles DELETE /api/workspaces/{id}/ltm/{entryId}
func (s *Server) handleDeleteLTM(w http.ResponseWriter, r *http.Request) {
	if s.deps.Memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "long-term memory store unavailable")
		return
	}
	id := r.PathValue("id")
	entryID := r.PathValue("entryId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	if err := s.deps.Memory.Delete(ws.ID, entryID); err != nil {
		if errors.Is(err, memory.ErrNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	if strings.TrimSpace(ws.Path) != "" {
		_ = s.deps.Memory.SyncToMarkdown(ws.ID, ws.Path)
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": entryID})
}

// handleExtractLTM handles POST /api/workspaces/{id}/ltm/extract
func (s *Server) handleExtractLTM(w http.ResponseWriter, r *http.Request) {
	if s.deps.Memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "long-term memory store unavailable")
		return
	}
	if s.deps.Pipeline == nil {
		writeErr(w, http.StatusServiceUnavailable, "pipeline engine unavailable")
		return
	}

	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		RunID string `json:"runId"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
	}

	runs := s.deps.Pipeline.ListRuns(ws.ID)
	var target *pipeline.PipelineRun
	requestedRunID := strings.TrimSpace(body.RunID)
	if requestedRunID != "" {
		for _, run := range runs {
			if run != nil && run.ID == requestedRunID {
				target = run
				break
			}
		}
		if target == nil {
			writeErr(w, http.StatusNotFound, "pipeline run not found")
			return
		}
	} else {
		if len(runs) == 0 {
			writeJSON(w, http.StatusOK, map[string]any{
				"created": []memory.Entry{},
				"count":   0,
			})
			return
		}
		target = runs[0]
	}

	summaries := collectPipelineSummaries(target)
	qaPairs := make([][2]string, 0, len(target.HumanAnswers))
	for _, qa := range target.HumanAnswers {
		qaPairs = append(qaPairs, [2]string{qa.Question, qa.Answer})
	}

	created, err := s.deps.Memory.ExtractFromPipelineSummary(ws.ID, target.ID, target.Ticket, summaries, qaPairs)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	if len(created) > 0 {
		if strings.TrimSpace(ws.Path) != "" {
			_ = s.deps.Memory.SyncToMarkdown(ws.ID, ws.Path)
		}
		if s.deps.Bus != nil {
			s.deps.Bus.Publish(bus.Event{
				WorkspaceID: ws.ID,
				Provider:    "zenit-ops",
				AgentName:   "memory",
				Type:        bus.EventHandoff,
				Message:     fmt.Sprintf("%d Erkenntnisse aus Pipeline-Run %s in den Langzeit-Speicher extrahiert.", len(created), target.ID),
			})
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"created": created,
		"count":   len(created),
	})
}

func collectPipelineSummaries(run *pipeline.PipelineRun) []string {
	if run == nil {
		return nil
	}
	var summaries []string
	seen := make(map[string]struct{}, len(run.Layers))

	appendLayer := func(layerID string, le *pipeline.LayerExecution) {
		if le == nil {
			return
		}
		seen[layerID] = struct{}{}
		label := strings.TrimSpace(le.LayerName)
		if label == "" {
			label = strings.TrimSpace(le.LayerID)
		}
		if label == "" {
			label = layerID
		}
		if summary := strings.TrimSpace(le.Summary); summary != "" {
			summaries = append(summaries, fmt.Sprintf("[%s] %s", label, summary))
		}
		if le.ContractChanged {
			if snippet := strings.TrimSpace(le.ContractSnippet); snippet != "" {
				summaries = append(summaries, fmt.Sprintf("[%s API-Contract] %s", label, snippet))
			}
		}
	}

	for _, lid := range run.LayerOrder {
		if le, ok := run.Layers[lid]; ok {
			appendLayer(lid, le)
		}
	}
	for lid, le := range run.Layers {
		if _, done := seen[lid]; !done {
			appendLayer(lid, le)
		}
	}
	return summaries
}
