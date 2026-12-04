package environments

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	// ErrSnippetNotFound is returned when a custom SQL snippet does not exist.
	ErrSnippetNotFound = errors.New("sql snippet not found")
	// ErrBuiltInSnippet is returned when attempting to delete a built-in SQL snippet.
	ErrBuiltInSnippet = errors.New("built-in sql snippets cannot be deleted")
)

// SQLSnippet represents a reusable PostgreSQL query snippet for an environment.
type SQLSnippet struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Query       string    `json:"query"`
	Category    string    `json:"category"` // diagnostics, schema, migrations, custom
	BuiltIn     bool      `json:"builtIn"`
	CreatedAt   time.Time `json:"createdAt"`
}

// BuiltInPostgresSnippets returns 5 read-only diagnostic/schema/migration PostgreSQL snippets.
func BuiltInPostgresSnippets() []SQLSnippet {
	return []SQLSnippet{
		{
			ID:          "builtin-ef-migrations",
			Name:        "EF Core Migrationen",
			Description: "Letzte 25 angewendete Entity Framework Core Migrationen anzeigen.",
			Query:       `SELECT * FROM "__EFMigrationsHistory" ORDER BY "MigrationId" DESC LIMIT 25`,
			Category:    "migrations",
			BuiltIn:     true,
		},
		{
			ID:          "builtin-largest-tables",
			Name:        "Größte Tabellen",
			Description: "Top 25 Benutzer-Tabellen sortiert nach Gesamtgröße inkl. Indizes.",
			Query:       `SELECT schemaname, relname AS table_name, n_live_tup AS row_estimate, pg_size_pretty(pg_total_relation_size(relid)) AS total_size FROM pg_stat_user_tables ORDER BY pg_total_relation_size(relid) DESC LIMIT 25`,
			Category:    "schema",
			BuiltIn:     true,
		},
		{
			ID:          "builtin-active-connections",
			Name:        "Aktive Verbindungen",
			Description: "Aktuelle PostgreSQL-Sessions mit Status, Laufzeit und Query-Vorschau.",
			Query:       `SELECT pid, usename, datname, state, now() - query_start AS duration, left(query, 120) AS query FROM pg_stat_activity WHERE state IS NOT NULL ORDER BY query_start ASC NULLS LAST LIMIT 50`,
			Category:    "diagnostics",
			BuiltIn:     true,
		},
		{
			ID:          "builtin-active-locks",
			Name:        "Laufende Locks",
			Description: "Wartende oder exklusive Datenbank-Locks inklusive zugehöriger Queries.",
			Query:       `SELECT l.pid, a.usename, l.locktype, l.mode, l.granted, left(a.query, 120) AS query FROM pg_locks l JOIN pg_stat_activity a ON l.pid = a.pid WHERE NOT l.granted OR l.mode LIKE '%Exclusive%' ORDER BY l.granted ASC, l.pid LIMIT 50`,
			Category:    "diagnostics",
			BuiltIn:     true,
		},
		{
			ID:          "builtin-db-overview",
			Name:        "Datenbank-Übersicht",
			Description: "Aktuelle Datenbank, Benutzer, PostgreSQL-Version, Größe und Verbindungsanzahl.",
			Query:       `SELECT current_database() AS database, current_user AS db_user, version() AS pg_version, pg_size_pretty(pg_database_size(current_database())) AS db_size, (SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()) AS connections`,
			Category:    "diagnostics",
			BuiltIn:     true,
		},
	}
}

// SnippetStore persists custom per-environment SQL snippets atomically under
// <dataDir>/environments/<wsID>_snippets.json.
type SnippetStore struct {
	mu      sync.Mutex
	baseDir string
	cache   map[string]map[string][]SQLSnippet // wsID -> envID -> []SQLSnippet
}

// NewSnippetStore opens or creates the SQL snippet store inside dataDir.
func NewSnippetStore(dataDir string) (*SnippetStore, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("dataDir is required")
	}
	baseDir := filepath.Join(dataDir, "environments")
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return nil, fmt.Errorf("create environments dir: %w", err)
	}
	return &SnippetStore{
		baseDir: baseDir,
		cache:   make(map[string]map[string][]SQLSnippet),
	}, nil
}

func (s *SnippetStore) filePath(wsID string) string {
	return filepath.Join(s.baseDir, wsID+"_snippets.json")
}

func (s *SnippetStore) loadLocked(wsID string) (map[string][]SQLSnippet, error) {
	if cached, ok := s.cache[wsID]; ok {
		return cached, nil
	}
	path := s.filePath(wsID)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			empty := make(map[string][]SQLSnippet)
			s.cache[wsID] = empty
			return empty, nil
		}
		return nil, fmt.Errorf("read snippets file: %w", err)
	}
	var loaded map[string][]SQLSnippet
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &loaded); err != nil {
			return nil, fmt.Errorf("decode snippets file: %w", err)
		}
	}
	if loaded == nil {
		loaded = make(map[string][]SQLSnippet)
	}
	for envID, list := range loaded {
		for i := range list {
			list[i].BuiltIn = false
			list[i].Category = normalizeSnippetCategory(list[i].Category)
		}
		loaded[envID] = list
	}
	s.cache[wsID] = loaded
	return loaded, nil
}

func (s *SnippetStore) saveLocked(wsID string, byEnv map[string][]SQLSnippet) error {
	if err := os.MkdirAll(s.baseDir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(byEnv, "", "  ")
	if err != nil {
		return err
	}
	target := s.filePath(wsID)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	s.cache[wsID] = byEnv
	return nil
}

// List returns the built-in PostgreSQL snippets followed by custom snippets saved for (wsID, envID).
func (s *SnippetStore) List(wsID, envID string) []SQLSnippet {
	out := BuiltInPostgresSnippets()
	cleanWS, err := sanitizeWorkspaceID(wsID)
	if err != nil {
		return out
	}
	cleanEnv := strings.TrimSpace(envID)
	if cleanEnv == "" {
		return out
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	byEnv, err := s.loadLocked(cleanWS)
	if err != nil {
		return out
	}
	custom := byEnv[cleanEnv]
	if len(custom) == 0 {
		return out
	}
	out = append(out, custom...)
	return out
}

// Create validates and persists a custom SQL snippet for (wsID, envID).
func (s *SnippetStore) Create(wsID, envID string, snippet SQLSnippet) (SQLSnippet, error) {
	cleanWS, err := sanitizeWorkspaceID(wsID)
	if err != nil {
		return SQLSnippet{}, err
	}
	cleanEnv := strings.TrimSpace(envID)
	if cleanEnv == "" {
		return SQLSnippet{}, errors.New("environment id is required")
	}

	snippet.Name = strings.TrimSpace(snippet.Name)
	snippet.Description = strings.TrimSpace(snippet.Description)
	snippet.Query = strings.TrimSpace(snippet.Query)
	if snippet.Name == "" {
		return SQLSnippet{}, errors.New("snippet name is required")
	}
	if snippet.Query == "" {
		return SQLSnippet{}, errors.New("snippet query is required")
	}
	snippet.Category = normalizeSnippetCategory(snippet.Category)
	snippet.BuiltIn = false
	snippet.ID = strings.TrimSpace(snippet.ID)
	if snippet.ID == "" || strings.HasPrefix(snippet.ID, "builtin-") {
		snippet.ID = newID("snip")
	}
	snippet.CreatedAt = time.Now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()
	byEnv, err := s.loadLocked(cleanWS)
	if err != nil {
		return SQLSnippet{}, err
	}
	existing := byEnv[cleanEnv]
	updated := make([]SQLSnippet, len(existing)+1)
	copy(updated, existing)
	updated[len(existing)] = snippet

	next := cloneSnippetMap(byEnv)
	next[cleanEnv] = updated
	if err := s.saveLocked(cleanWS, next); err != nil {
		return SQLSnippet{}, err
	}
	return snippet, nil
}

// Delete removes a custom SQL snippet by ID for (wsID, envID).
func (s *SnippetStore) Delete(wsID, envID, snippetID string) error {
	cleanWS, err := sanitizeWorkspaceID(wsID)
	if err != nil {
		return err
	}
	cleanEnv := strings.TrimSpace(envID)
	if cleanEnv == "" {
		return errors.New("environment id is required")
	}
	cleanID := strings.TrimSpace(snippetID)
	if cleanID == "" {
		return errors.New("snippet id is required")
	}
	if isBuiltInSnippetID(cleanID) {
		return ErrBuiltInSnippet
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	byEnv, err := s.loadLocked(cleanWS)
	if err != nil {
		return err
	}
	existing := byEnv[cleanEnv]
	found := false
	filtered := make([]SQLSnippet, 0, len(existing))
	for _, sn := range existing {
		if sn.ID == cleanID {
			found = true
			continue
		}
		filtered = append(filtered, sn)
	}
	if !found {
		return ErrSnippetNotFound
	}

	next := cloneSnippetMap(byEnv)
	if len(filtered) == 0 {
		delete(next, cleanEnv)
	} else {
		next[cleanEnv] = filtered
	}
	return s.saveLocked(cleanWS, next)
}

func normalizeSnippetCategory(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "diagnostics", "schema", "migrations", "custom":
		return strings.ToLower(strings.TrimSpace(cat))
	default:
		return "custom"
	}
}

func isBuiltInSnippetID(id string) bool {
	if strings.HasPrefix(id, "builtin-") {
		return true
	}
	for _, b := range BuiltInPostgresSnippets() {
		if b.ID == id {
			return true
		}
	}
	return false
}

func cloneSnippetMap(in map[string][]SQLSnippet) map[string][]SQLSnippet {
	out := make(map[string][]SQLSnippet, len(in))
	for k, v := range in {
		cp := make([]SQLSnippet, len(v))
		copy(cp, v)
		out[k] = cp
	}
	return out
}
