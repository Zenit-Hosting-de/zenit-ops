package apistudio

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	maxHistoryEntries = 50
	redactedValue     = "[REDACTED]"
)

type persistedWorkspace struct {
	Saved   []SavedRequest `json:"saved"`
	History []HistoryEntry `json:"history"`
}

// Store persists API Studio saved collections and execution history per workspace
// under <dataDir>/apistudio/<wsID>.json using atomic temp-file renames.
type Store struct {
	mu  sync.RWMutex
	dir string
}

// NewStore creates a Store rooted at <dataDir>/apistudio with 0700 permissions.
func NewStore(dataDir string) *Store {
	dir := filepath.Join(strings.TrimSpace(dataDir), "apistudio")
	if strings.TrimSpace(dataDir) != "" {
		_ = os.MkdirAll(dir, 0o700)
	}
	return &Store{dir: dir}
}

// State combines statically discovered routes, saved requests, and execution history for a workspace.
func (s *Store) State(ws config.Workspace, baseURLHint string) StudioState {
	hint := strings.TrimSpace(baseURLHint)
	if hint == "" {
		hint = InferBaseURL(ws)
	}

	routes := DiscoverRoutes(ws)
	if routes == nil {
		routes = []DiscoveredRoute{}
	}

	s.mu.RLock()
	data := s.loadLocked(ws.ID)
	s.mu.RUnlock()

	saved := cloneSavedList(data.Saved)
	history := cloneHistoryList(data.History)

	return StudioState{
		WorkspaceID: ws.ID,
		BaseURLHint: hint,
		Routes:      routes,
		Saved:       saved,
		History:     history,
	}
}

// ListSaved returns all persisted SavedRequests for wsID (never nil).
func (s *Store) ListSaved(wsID string) []SavedRequest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	data := s.loadLocked(wsID)
	return cloneSavedList(data.Saved)
}

// SaveRequest validates, redacts sensitive header values, upserts, and persists a SavedRequest.
func (s *Store) SaveRequest(wsID string, req SavedRequest) (SavedRequest, error) {
	wsID = strings.TrimSpace(wsID)
	if wsID == "" {
		return SavedRequest{}, errors.New("workspace id is required")
	}

	req.URL = strings.TrimSpace(req.URL)
	if req.URL == "" {
		return SavedRequest{}, errors.New("request url is required")
	}
	req.Method = strings.ToUpper(strings.TrimSpace(req.Method))
	if req.Method == "" {
		req.Method = "GET"
	}
	if !isValidHTTPMethod(req.Method) {
		return SavedRequest{}, fmt.Errorf("invalid HTTP method %q", req.Method)
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		req.Name = req.Method + " " + req.URL
	}
	req.Group = strings.TrimSpace(req.Group)
	req.ID = strings.TrimSpace(req.ID)
	if req.ID == "" {
		req.ID = newRandomID("sr")
	}
	req.UpdatedAt = time.Now().UTC()
	req.Headers = redactSensitiveHeaders(req.Headers)
	if len(req.Assertions) > 0 {
		cp := make([]AssertionSpec, len(req.Assertions))
		copy(cp, req.Assertions)
		req.Assertions = cp
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	data := s.loadLocked(wsID)
	updated := false
	for i := range data.Saved {
		if data.Saved[i].ID == req.ID {
			data.Saved[i] = cloneSavedRequest(req)
			updated = true
			break
		}
	}
	if !updated {
		data.Saved = append(data.Saved, cloneSavedRequest(req))
	}

	if err := s.saveLocked(wsID, data); err != nil {
		return SavedRequest{}, err
	}
	return cloneSavedRequest(req), nil
}

// DeleteSaved removes a saved request by ID from wsID's collection.
func (s *Store) DeleteSaved(wsID, reqID string) error {
	wsID = strings.TrimSpace(wsID)
	reqID = strings.TrimSpace(reqID)
	if wsID == "" || reqID == "" {
		return errors.New("workspace id and request id are required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	data := s.loadLocked(wsID)
	idx := -1
	for i := range data.Saved {
		if data.Saved[i].ID == reqID {
			idx = i
			break
		}
	}
	if idx == -1 {
		return errors.New("saved request not found")
	}

	data.Saved = append(data.Saved[:idx], data.Saved[idx+1:]...)
	return s.saveLocked(wsID, data)
}

// AppendHistory records a summary of resp into wsID's history, retaining the latest 50 entries.
func (s *Store) AppendHistory(wsID string, resp ExecuteResponse) error {
	wsID = strings.TrimSpace(wsID)
	if wsID == "" {
		return errors.New("workspace id is required")
	}

	entry := HistoryEntry{
		ID:         strings.TrimSpace(resp.ID),
		Timestamp:  resp.Timestamp,
		Method:     strings.ToUpper(strings.TrimSpace(resp.Method)),
		URL:        strings.TrimSpace(resp.URL),
		StatusCode: resp.StatusCode,
		LatencyMs:  resp.LatencyMs,
		AllPassed:  resp.AllPassed,
		Error:      resp.Error,
	}
	if entry.ID == "" {
		entry.ID = newRandomID("exec")
	}
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now().UTC()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	data := s.loadLocked(wsID)
	history := make([]HistoryEntry, 0, len(data.History)+1)
	history = append(history, entry)
	history = append(history, data.History...)
	if len(history) > maxHistoryEntries {
		history = history[:maxHistoryEntries]
	}
	data.History = history

	return s.saveLocked(wsID, data)
}

func (s *Store) filePathForWorkspace(wsID string) (string, error) {
	safe := sanitizeWorkspaceID(wsID)
	if safe == "" {
		return "", errors.New("invalid workspace id")
	}
	return filepath.Join(s.dir, safe+".json"), nil
}

func (s *Store) loadLocked(wsID string) persistedWorkspace {
	empty := persistedWorkspace{
		Saved:   []SavedRequest{},
		History: []HistoryEntry{},
	}
	path, err := s.filePathForWorkspace(wsID)
	if err != nil {
		return empty
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return empty
	}
	var loaded persistedWorkspace
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return empty
	}
	if loaded.Saved == nil {
		loaded.Saved = []SavedRequest{}
	}
	if loaded.History == nil {
		loaded.History = []HistoryEntry{}
	}
	return loaded
}

func (s *Store) saveLocked(wsID string, data persistedWorkspace) error {
	if s.dir == "" {
		return errors.New("store directory is not configured")
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("create apistudio dir: %w", err)
	}
	targetPath, err := s.filePathForWorkspace(wsID)
	if err != nil {
		return err
	}
	if data.Saved == nil {
		data.Saved = []SavedRequest{}
	}
	if data.History == nil {
		data.History = []HistoryEntry{}
	}

	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal apistudio state: %w", err)
	}

	tmpFile, err := os.CreateTemp(s.dir, ".apistudio-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	cleanup = false
	return nil
}

func redactSensitiveHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	out := make(map[string]string, len(headers))
	for k, v := range headers {
		if isSensitiveHeader(k) {
			out[k] = redactedValue
		} else {
			out[k] = v
		}
	}
	return out
}

func isSensitiveHeader(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return false
	}
	switch lower {
	case "authorization", "proxy-authorization", "cookie", "set-cookie", "x-api-key", "api-key", "x-zenit-token":
		return true
	}
	if strings.Contains(lower, "token") ||
		strings.Contains(lower, "secret") ||
		strings.Contains(lower, "api-key") ||
		strings.Contains(lower, "apikey") ||
		strings.Contains(lower, "password") {
		return true
	}
	return false
}

func sanitizeWorkspaceID(wsID string) string {
	wsID = strings.TrimSpace(wsID)
	if wsID == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(wsID))
	for _, r := range wsID {
		if (r >= 'a' && r <= 'z') ||
			(r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := b.String()
	if out == "." || out == ".." || strings.Contains(out, "..") {
		return ""
	}
	return out
}

func cloneSavedRequest(req SavedRequest) SavedRequest {
	cp := req
	if req.Headers != nil {
		cp.Headers = make(map[string]string, len(req.Headers))
		for k, v := range req.Headers {
			cp.Headers[k] = v
		}
	}
	if req.Assertions != nil {
		cp.Assertions = make([]AssertionSpec, len(req.Assertions))
		copy(cp.Assertions, req.Assertions)
	}
	return cp
}

func cloneSavedList(in []SavedRequest) []SavedRequest {
	out := make([]SavedRequest, len(in))
	for i := range in {
		out[i] = cloneSavedRequest(in[i])
	}
	return out
}

func cloneHistoryList(in []HistoryEntry) []HistoryEntry {
	out := make([]HistoryEntry, len(in))
	copy(out, in)
	return out
}
