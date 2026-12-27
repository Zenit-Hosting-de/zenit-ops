package apistudio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	maxHistoryEntries = 50
	redactedValue     = "[REDACTED]"
)

var (
	reTemplateVar      = regexp.MustCompile(`\{\{\s*([A-Za-z_][A-Za-z0-9_.-]*)\s*\}\}`)
	reAuthSchemePrefix = regexp.MustCompile(`(?i)^\s*(?:bearer|basic|token|apikey|api-key|digest)\s+`)
	reCookieKeyPrefix  = regexp.MustCompile(`(?i)(?:^|;\s*)[A-Za-z0-9_.-]+=`)
	reURICredsValue    = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^/\s:@]*:[^/\s@]+@`)
	reHighSignalSecret = regexp.MustCompile(`(?:ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{10,}|glpat-[A-Za-z0-9_-]{20,}|(?:sk|rk)_live_[A-Za-z0-9]{16,}|sk-[A-Za-z0-9_-]{20,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{35}|xox[baprs]-[A-Za-z0-9-]{10,})`)
)

type persistedWorkspace struct {
	Saved        []SavedRequest   `json:"saved"`
	History      []HistoryEntry   `json:"history"`
	Environments []APIEnvironment `json:"environments,omitempty"`
}

// Store persists API Studio saved collections, environments, and execution history per workspace
// under <dataDir>/apistudio/<wsID>.json using atomic temp-file renames with 0600 permissions.
type Store struct {
	mu  sync.RWMutex
	dir string
}

// NewStore creates a Store rooted at <dataDir>/apistudio with 0700 permissions.
// If dataDir is blank, the returned Store leaves dir empty and rejects writes.
func NewStore(dataDir string) *Store {
	trimmed := strings.TrimSpace(dataDir)
	if trimmed == "" {
		return &Store{}
	}
	dir := filepath.Join(trimmed, "apistudio")
	_ = os.MkdirAll(dir, 0o700)
	return &Store{dir: dir}
}

// State combines statically discovered routes, saved requests, masked environments, and execution history for a workspace.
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
	envs := maskEnvironmentList(data.Environments)

	return StudioState{
		WorkspaceID:  ws.ID,
		BaseURLHint:  hint,
		Routes:       routes,
		Saved:        saved,
		History:      history,
		Environments: envs,
	}
}

// ListSaved returns all persisted SavedRequests for wsID (never nil).
func (s *Store) ListSaved(wsID string) []SavedRequest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	data := s.loadLocked(wsID)
	return cloneSavedList(data.Saved)
}

// SaveRequest validates, redacts raw sensitive header/auth values (while preserving {{var}} templates),
// upserts, and persists a SavedRequest.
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
	req.EnvironmentID = strings.TrimSpace(req.EnvironmentID)
	req.ID = strings.TrimSpace(req.ID)
	if req.ID == "" {
		req.ID = newRandomID("sr")
	}
	req.UpdatedAt = time.Now().UTC()
	req.Headers = redactSensitiveHeaders(req.Headers)
	req.Auth = redactSensitiveAuth(req.Auth)
	if len(req.QueryParams) > 0 {
		qp := make(map[string]string, len(req.QueryParams))
		for k, v := range req.QueryParams {
			qp[k] = v
		}
		req.QueryParams = qp
	}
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

// ListEnvironments returns all persisted API Studio environments for wsID with secret values strictly masked (never nil).
func (s *Store) ListEnvironments(wsID string) []APIEnvironment {
	s.mu.RLock()
	defer s.mu.RUnlock()
	data := s.loadLocked(wsID)
	return maskEnvironmentList(data.Environments)
}

// SaveEnvironment validates, upserts, and persists an APIEnvironment, returning a secret-masked view.
// When updating an existing environment, sending "[REDACTED]" or the unchanged masked placeholder for
// a secret key preserves the previously stored runtime secret value.
func (s *Store) SaveEnvironment(wsID string, env APIEnvironment) (APIEnvironment, error) {
	wsID = strings.TrimSpace(wsID)
	if wsID == "" {
		return APIEnvironment{}, errors.New("workspace id is required")
	}
	env.Name = strings.TrimSpace(env.Name)
	if env.Name == "" {
		return APIEnvironment{}, errors.New("environment name is required")
	}
	env.ID = strings.TrimSpace(env.ID)
	if env.ID == "" {
		env.ID = newRandomID("env")
	}
	env.UpdatedAt = time.Now().UTC()

	cleanVars := make(map[string]string, len(env.Variables))
	for rawK, v := range env.Variables {
		k := strings.TrimSpace(rawK)
		if k == "" {
			continue
		}
		if strings.ContainsRune(v, 0) {
			return APIEnvironment{}, fmt.Errorf("environment variable %q contains NUL byte", k)
		}
		cleanVars[k] = v
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	data := s.loadLocked(wsID)
	existingIdx := -1
	for i := range data.Environments {
		if data.Environments[i].ID == env.ID {
			existingIdx = i
			break
		}
	}

	// Preserve previously saved secret value when caller submits back a redacted/masked placeholder.
	if existingIdx >= 0 {
		prevVars := data.Environments[existingIdx].Variables
		for k, v := range cleanVars {
			if prev, ok := prevVars[k]; ok && isSensitiveEnvVar(k, prev) {
				if v == redactedValue || v == maskSecretEnvValue(prev) {
					cleanVars[k] = prev
				}
			}
		}
	}

	stored := APIEnvironment{
		ID:        env.ID,
		Name:      env.Name,
		Variables: cleanVars,
		UpdatedAt: env.UpdatedAt,
	}

	if existingIdx >= 0 {
		data.Environments[existingIdx] = cloneEnvironment(stored)
	} else {
		data.Environments = append(data.Environments, cloneEnvironment(stored))
	}

	if err := s.saveLocked(wsID, data); err != nil {
		return APIEnvironment{}, err
	}
	return maskEnvironment(stored), nil
}

// DeleteEnvironment removes a persisted APIEnvironment by ID from wsID.
func (s *Store) DeleteEnvironment(wsID, envID string) error {
	wsID = strings.TrimSpace(wsID)
	envID = strings.TrimSpace(envID)
	if wsID == "" || envID == "" {
		return errors.New("workspace id and environment id are required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	data := s.loadLocked(wsID)
	idx := -1
	for i := range data.Environments {
		if data.Environments[i].ID == envID {
			idx = i
			break
		}
	}
	if idx == -1 {
		return errors.New("environment not found")
	}

	data.Environments = append(data.Environments[:idx], data.Environments[idx+1:]...)
	return s.saveLocked(wsID, data)
}

// ResolveEnvironmentVariables performs a safe runtime lookup of unmasked variables for envID
// (matching by ID or case-insensitive Name). Returns an empty map if not found.
func (s *Store) ResolveEnvironmentVariables(wsID, envID string) map[string]string {
	out := make(map[string]string)
	if s == nil {
		return out
	}
	wsID = strings.TrimSpace(wsID)
	envID = strings.TrimSpace(envID)
	if wsID == "" || envID == "" {
		return out
	}

	s.mu.RLock()
	data := s.loadLocked(wsID)
	s.mu.RUnlock()

	for _, env := range data.Environments {
		if env.ID == envID || strings.EqualFold(env.Name, envID) {
			for k, v := range env.Variables {
				out[k] = v
			}
			return out
		}
	}
	return out
}

// Execute resolves workspace .env/.env.local fallback variables, overlays the selected API Studio
// environment (req.EnvironmentID) and explicit req.Variables, interpolates {{varName}} placeholders
// across URL, query params, headers, auth, and body, and executes the request.
func (s *Store) Execute(ctx context.Context, ws config.Workspace, req ExecuteRequest, localOnly bool) ExecuteResponse {
	mergedVars := loadWorkspaceDotEnvFallback(ws.Path)
	if req.EnvironmentID != "" && s != nil {
		for k, v := range s.ResolveEnvironmentVariables(ws.ID, req.EnvironmentID) {
			mergedVars[k] = v
		}
	}
	for k, v := range req.Variables {
		mergedVars[k] = v
	}
	req.Variables = mergedVars
	return Execute(ctx, req, localOnly)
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
	if s == nil || strings.TrimSpace(s.dir) == "" {
		return "", errors.New("store directory is not configured")
	}
	safe := sanitizeWorkspaceID(wsID)
	if safe == "" {
		return "", errors.New("invalid workspace id")
	}
	return filepath.Join(s.dir, safe+".json"), nil
}

func (s *Store) loadLocked(wsID string) persistedWorkspace {
	empty := persistedWorkspace{
		Saved:        []SavedRequest{},
		History:      []HistoryEntry{},
		Environments: []APIEnvironment{},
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
	if loaded.Environments == nil {
		loaded.Environments = []APIEnvironment{}
	}
	return loaded
}

func (s *Store) saveLocked(wsID string, data persistedWorkspace) error {
	if s == nil || strings.TrimSpace(s.dir) == "" {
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
	if data.Environments == nil {
		data.Environments = []APIEnvironment{}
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

// isTemplateOnlyValue reports whether value uses {{var}} placeholders without raw secret literals.
func isTemplateOnlyValue(val string) bool {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" || !reTemplateVar.MatchString(trimmed) {
		return false
	}
	stripped := reAuthSchemePrefix.ReplaceAllString(trimmed, "")
	stripped = reCookieKeyPrefix.ReplaceAllString(stripped, "")
	stripped = reTemplateVar.ReplaceAllString(stripped, "")
	stripped = strings.Trim(stripped, " \t;,:=")
	return stripped == ""
}

func redactSensitiveHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	out := make(map[string]string, len(headers))
	for k, v := range headers {
		if isSensitiveHeader(k) && !isTemplateOnlyValue(v) {
			out[k] = redactedValue
		} else {
			out[k] = v
		}
	}
	return out
}

func redactSensitiveAuth(auth *APIAuthConfig) *APIAuthConfig {
	if auth == nil {
		return nil
	}
	cp := *auth
	cp.Type = strings.ToLower(strings.TrimSpace(cp.Type))
	if cp.Token != "" && !isTemplateOnlyValue(cp.Token) {
		cp.Token = redactedValue
	}
	if cp.Password != "" && !isTemplateOnlyValue(cp.Password) {
		cp.Password = redactedValue
	}
	if cp.Value != "" && !isTemplateOnlyValue(cp.Value) {
		cp.Value = redactedValue
	}
	return &cp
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

func isSensitiveEnvVar(key, val string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	for _, tok := range []string{"TOKEN", "SECRET", "KEY", "PASS", "PWD", "AUTH", "CREDENTIAL", "DSN", "DATABASE_URL", "PRIVATE", "COOKIE", "JWT", "CERT", "WEBHOOK"} {
		if strings.Contains(upper, tok) {
			return true
		}
	}
	if val != "" && (reURICredsValue.MatchString(val) || reHighSignalSecret.MatchString(val)) {
		return true
	}
	return false
}

func maskSecretEnvValue(val string) string {
	if val == "" {
		return ""
	}
	runes := []rune(val)
	if len(runes) <= 6 {
		return "••••"
	}
	return string(runes[:3]) + "••••" + string(runes[len(runes)-2:])
}

func maskEnvironment(env APIEnvironment) APIEnvironment {
	cp := APIEnvironment{
		ID:        env.ID,
		Name:      env.Name,
		Variables: make(map[string]string, len(env.Variables)),
		UpdatedAt: env.UpdatedAt,
	}
	for k, v := range env.Variables {
		if isSensitiveEnvVar(k, v) {
			cp.Variables[k] = maskSecretEnvValue(v)
		} else {
			cp.Variables[k] = v
		}
	}
	return cp
}

func maskEnvironmentList(in []APIEnvironment) []APIEnvironment {
	out := make([]APIEnvironment, len(in))
	for i := range in {
		out[i] = maskEnvironment(in[i])
	}
	return out
}

func cloneEnvironment(env APIEnvironment) APIEnvironment {
	cp := APIEnvironment{
		ID:        env.ID,
		Name:      env.Name,
		Variables: make(map[string]string, len(env.Variables)),
		UpdatedAt: env.UpdatedAt,
	}
	for k, v := range env.Variables {
		cp.Variables[k] = v
	}
	return cp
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
	if req.QueryParams != nil {
		cp.QueryParams = make(map[string]string, len(req.QueryParams))
		for k, v := range req.QueryParams {
			cp.QueryParams[k] = v
		}
	}
	if req.Assertions != nil {
		cp.Assertions = make([]AssertionSpec, len(req.Assertions))
		copy(cp.Assertions, req.Assertions)
	}
	if req.Auth != nil {
		authCp := *req.Auth
		cp.Auth = &authCp
	}
	if req.FollowRedirects != nil {
		b := *req.FollowRedirects
		cp.FollowRedirects = &b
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
