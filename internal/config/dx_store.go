package config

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

const (
	maxUserRecents = 30
	dxStateFile    = "dx_state.json"

	TemplateKindPrompt         = "prompt"
	TemplateKindSnippet        = "snippet"
	TemplateKindPipelinePreset = "pipeline_preset"

	FavoriteKindWorkspace = "workspace"
	FavoriteKindRoute     = "route"
	FavoriteKindTemplate  = "template"
	FavoriteKindPipeline  = "pipeline"
	FavoriteKindAgent     = "agent"
)

var (
	// ErrBuiltinTemplateImmutable is returned when a caller attempts to modify or delete a built-in template.
	ErrBuiltinTemplateImmutable = errors.New("built-in template cannot be modified or deleted")
	// ErrDXItemNotFound is returned when a template or favorite ID does not exist.
	ErrDXItemNotFound = errors.New("dx state item not found")
)

// TemplatePipelineConfig holds optional Steuerer-Hub / multi-layer pipeline preset parameters.
type TemplatePipelineConfig struct {
	StartLayer     string  `json:"startLayer,omitempty"`
	AutoPlan       bool    `json:"autoPlan,omitempty"`
	VerifyAfterRun bool    `json:"verifyAfterRun,omitempty"`
	MaxCostUSD     float64 `json:"maxCostUsd,omitempty"`
}

// SavedTemplate represents a reusable prompt template, snippet, or Steuerer-Hub pipeline preset.
type SavedTemplate struct {
	ID             string                  `json:"id"`
	Kind           string                  `json:"kind"` // "prompt" | "snippet" | "pipeline_preset"
	Title          string                  `json:"title"`
	Description    string                  `json:"description,omitempty"`
	Category       string                  `json:"category,omitempty"`
	Prompt         string                  `json:"prompt"`
	WorkspaceID    string                  `json:"workspaceId,omitempty"`
	Builtin        bool                    `json:"builtin,omitempty"`
	CreatedAt      time.Time               `json:"createdAt"`
	PipelineConfig *TemplatePipelineConfig `json:"pipelineConfig,omitempty"`
}

// UserFavorite represents a pinned quick-access bookmark in Zenit Ops.
type UserFavorite struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"` // "workspace" | "route" | "template" | "pipeline" | "agent"
	WorkspaceID string    `json:"workspaceId,omitempty"`
	RefID       string    `json:"refId,omitempty"`
	Label       string    `json:"label"`
	Subtitle    string    `json:"subtitle,omitempty"`
	Route       string    `json:"route,omitempty"`
	Icon        string    `json:"icon,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

// UserRecent represents a recently visited workspace, view, template, pipeline, or agent entry.
type UserRecent struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	WorkspaceID string    `json:"workspaceId,omitempty"`
	RefID       string    `json:"refId,omitempty"`
	Label       string    `json:"label"`
	Subtitle    string    `json:"subtitle,omitempty"`
	Route       string    `json:"route,omitempty"`
	Icon        string    `json:"icon,omitempty"`
	VisitedAt   time.Time `json:"visitedAt"`
}

type dxState struct {
	Templates []SavedTemplate `json:"templates"`
	Favorites []UserFavorite  `json:"favorites"`
	Recents   []UserRecent    `json:"recents"`
}

// DXStore persists user templates, favorites, and recent navigation history atomically
// in <dataDir>/dx_state.json with thread-safe access and curated German built-in presets.
type DXStore struct {
	mu       sync.Mutex
	dataDir  string
	path     string
	state    dxState
	loaded   bool
	lastMod  time.Time
	lastSize int64
}

// NewDXStore creates a DXStore backed by <dataDir>/dx_state.json (or in-memory if dataDir is empty).
func NewDXStore(dataDir string) *DXStore {
	dd := strings.TrimSpace(dataDir)
	var filePath string
	if dd != "" {
		dd = filepath.Clean(expandHome(dd))
		filePath = filepath.Join(dd, dxStateFile)
	}
	s := &DXStore{
		dataDir: dd,
		path:    filePath,
		state: dxState{
			Templates: []SavedTemplate{},
			Favorites: []UserFavorite{},
			Recents:   []UserRecent{},
		},
	}
	s.mu.Lock()
	s.syncFromDiskLocked()
	s.mu.Unlock()
	return s
}

// ListTemplates returns merged curated built-in templates and user-saved templates.
// When workspaceID is non-empty, user templates scoped to another workspace are excluded.
func (s *DXStore) ListTemplates(workspaceID string) []SavedTemplate {
	if s == nil {
		return builtinDXTemplates()
	}
	wsID := strings.TrimSpace(workspaceID)

	s.mu.Lock()
	s.syncFromDiskLocked()
	userTemplates := make([]SavedTemplate, 0, len(s.state.Templates))
	for _, tpl := range s.state.Templates {
		if wsID != "" && tpl.WorkspaceID != "" && tpl.WorkspaceID != wsID {
			continue
		}
		userTemplates = append(userTemplates, cloneSavedTemplate(tpl))
	}
	s.mu.Unlock()

	builtins := builtinDXTemplates()
	out := make([]SavedTemplate, 0, len(userTemplates)+len(builtins))
	out = append(out, userTemplates...)
	out = append(out, builtins...)
	return out
}

// UpsertTemplate creates or updates a user-saved template and persists dx_state.json atomically.
func (s *DXStore) UpsertTemplate(tpl SavedTemplate) (SavedTemplate, error) {
	if s == nil {
		return SavedTemplate{}, errors.New("dx store is nil")
	}

	tpl.ID = strings.TrimSpace(tpl.ID)
	tpl.Kind = strings.ToLower(strings.TrimSpace(tpl.Kind))
	if tpl.Kind == "" {
		tpl.Kind = TemplateKindPrompt
	}
	if !isValidTemplateKind(tpl.Kind) {
		return SavedTemplate{}, fmt.Errorf("invalid template kind %q (allowed: prompt, snippet, pipeline_preset)", tpl.Kind)
	}
	tpl.Title = strings.TrimSpace(tpl.Title)
	if tpl.Title == "" {
		return SavedTemplate{}, errors.New("template title is required")
	}
	tpl.Description = strings.TrimSpace(tpl.Description)
	tpl.Category = strings.TrimSpace(tpl.Category)
	if tpl.Category == "" {
		switch tpl.Kind {
		case TemplateKindSnippet:
			tpl.Category = "Snippets"
		case TemplateKindPipelinePreset:
			tpl.Category = "Steuerer-Hub"
		default:
			tpl.Category = "Benutzerdefiniert"
		}
	}
	tpl.Prompt = strings.TrimSpace(tpl.Prompt)
	if tpl.Prompt == "" {
		return SavedTemplate{}, errors.New("template prompt is required")
	}
	tpl.WorkspaceID = strings.TrimSpace(tpl.WorkspaceID)
	tpl.Builtin = false

	if tpl.ID != "" && isBuiltinTemplateID(tpl.ID) {
		return SavedTemplate{}, ErrBuiltinTemplateImmutable
	}
	if tpl.PipelineConfig != nil {
		cfgCopy := *tpl.PipelineConfig
		cfgCopy.StartLayer = strings.TrimSpace(cfgCopy.StartLayer)
		if cfgCopy.MaxCostUSD < 0 {
			return SavedTemplate{}, errors.New("pipeline maxCostUsd cannot be negative")
		}
		tpl.PipelineConfig = &cfgCopy
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.syncFromDiskLocked()

	now := time.Now().UTC()
	if tpl.ID == "" {
		tpl.ID = newID("tpl")
		if tpl.CreatedAt.IsZero() {
			tpl.CreatedAt = now
		}
		s.state.Templates = append([]SavedTemplate{cloneSavedTemplate(tpl)}, s.state.Templates...)
	} else {
		updated := false
		for i := range s.state.Templates {
			if s.state.Templates[i].ID == tpl.ID {
				if tpl.CreatedAt.IsZero() {
					if !s.state.Templates[i].CreatedAt.IsZero() {
						tpl.CreatedAt = s.state.Templates[i].CreatedAt
					} else {
						tpl.CreatedAt = now
					}
				}
				s.state.Templates[i] = cloneSavedTemplate(tpl)
				updated = true
				break
			}
		}
		if !updated {
			if tpl.CreatedAt.IsZero() {
				tpl.CreatedAt = now
			}
			s.state.Templates = append([]SavedTemplate{cloneSavedTemplate(tpl)}, s.state.Templates...)
		}
	}

	if err := s.saveLocked(); err != nil {
		return SavedTemplate{}, err
	}
	return cloneSavedTemplate(tpl), nil
}

// DeleteTemplate deletes a user-saved template by ID. Built-in templates cannot be deleted.
func (s *DXStore) DeleteTemplate(id string) error {
	if s == nil {
		return errors.New("dx store is nil")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("template id is required")
	}
	if isBuiltinTemplateID(id) {
		return ErrBuiltinTemplateImmutable
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.syncFromDiskLocked()

	idx := -1
	for i, tpl := range s.state.Templates {
		if tpl.ID == id {
			idx = i
			break
		}
	}
	if idx == -1 {
		return fmt.Errorf("%w: template %s", ErrDXItemNotFound, id)
	}
	s.state.Templates = append(s.state.Templates[:idx], s.state.Templates[idx+1:]...)
	return s.saveLocked()
}

// ListFavorites returns a copy of all saved favorites.
func (s *DXStore) ListFavorites() []UserFavorite {
	if s == nil {
		return []UserFavorite{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.syncFromDiskLocked()

	out := make([]UserFavorite, len(s.state.Favorites))
	copy(out, s.state.Favorites)
	return out
}

// AddFavorite adds or updates a favorite item and persists dx_state.json atomically.
func (s *DXStore) AddFavorite(fav UserFavorite) (UserFavorite, error) {
	if s == nil {
		return UserFavorite{}, errors.New("dx store is nil")
	}
	fav.ID = strings.TrimSpace(fav.ID)
	fav.Kind = strings.ToLower(strings.TrimSpace(fav.Kind))
	if fav.Kind == "" {
		fav.Kind = FavoriteKindRoute
	}
	if !isValidFavoriteKind(fav.Kind) {
		return UserFavorite{}, fmt.Errorf("invalid favorite kind %q (allowed: workspace, route, template, pipeline, agent)", fav.Kind)
	}
	fav.WorkspaceID = strings.TrimSpace(fav.WorkspaceID)
	fav.RefID = strings.TrimSpace(fav.RefID)
	fav.Label = strings.TrimSpace(fav.Label)
	fav.Subtitle = strings.TrimSpace(fav.Subtitle)
	fav.Route = strings.TrimSpace(fav.Route)
	fav.Icon = strings.TrimSpace(fav.Icon)
	if fav.Label == "" {
		return UserFavorite{}, errors.New("favorite label is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.syncFromDiskLocked()

	now := time.Now().UTC()
	matchIdx := -1
	for i, existing := range s.state.Favorites {
		if fav.ID != "" && existing.ID == fav.ID {
			matchIdx = i
			break
		}
		if existing.Kind == fav.Kind &&
			existing.WorkspaceID == fav.WorkspaceID &&
			existing.RefID == fav.RefID &&
			existing.Route == fav.Route {
			matchIdx = i
			break
		}
	}

	if matchIdx >= 0 {
		existing := s.state.Favorites[matchIdx]
		if fav.ID == "" {
			fav.ID = existing.ID
		}
		if fav.CreatedAt.IsZero() {
			if !existing.CreatedAt.IsZero() {
				fav.CreatedAt = existing.CreatedAt
			} else {
				fav.CreatedAt = now
			}
		}
		s.state.Favorites[matchIdx] = fav
	} else {
		if fav.ID == "" {
			fav.ID = newID("fav")
		}
		if fav.CreatedAt.IsZero() {
			fav.CreatedAt = now
		}
		s.state.Favorites = append([]UserFavorite{fav}, s.state.Favorites...)
	}

	if err := s.saveLocked(); err != nil {
		return UserFavorite{}, err
	}
	return fav, nil
}

// RemoveFavorite removes a favorite item by ID.
func (s *DXStore) RemoveFavorite(id string) error {
	if s == nil {
		return errors.New("dx store is nil")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("favorite id is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.syncFromDiskLocked()

	idx := -1
	for i, fav := range s.state.Favorites {
		if fav.ID == id {
			idx = i
			break
		}
	}
	if idx == -1 {
		return fmt.Errorf("%w: favorite %s", ErrDXItemNotFound, id)
	}
	s.state.Favorites = append(s.state.Favorites[:idx], s.state.Favorites[idx+1:]...)
	return s.saveLocked()
}

// ListRecents returns up to limit newest-first recent navigation items (default: all up to 30).
func (s *DXStore) ListRecents(limit int) []UserRecent {
	if s == nil {
		return []UserRecent{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.syncFromDiskLocked()

	n := len(s.state.Recents)
	if limit > 0 && limit < n {
		n = limit
	}
	out := make([]UserRecent, n)
	copy(out, s.state.Recents[:n])
	return out
}

// RecordRecent inserts or moves a recent item to the front of the ring buffer,
// deduplicating by kind + route + workspaceId and capping retained items at 30.
func (s *DXStore) RecordRecent(item UserRecent) ([]UserRecent, error) {
	if s == nil {
		return nil, errors.New("dx store is nil")
	}
	item.ID = strings.TrimSpace(item.ID)
	item.Kind = strings.ToLower(strings.TrimSpace(item.Kind))
	if item.Kind == "" {
		item.Kind = FavoriteKindRoute
	}
	item.WorkspaceID = strings.TrimSpace(item.WorkspaceID)
	item.RefID = strings.TrimSpace(item.RefID)
	item.Label = strings.TrimSpace(item.Label)
	item.Subtitle = strings.TrimSpace(item.Subtitle)
	item.Route = strings.TrimSpace(item.Route)
	item.Icon = strings.TrimSpace(item.Icon)
	if item.Label == "" {
		item.Label = item.Route
	}
	if item.Label == "" {
		return nil, errors.New("recent item label or route is required")
	}
	if item.VisitedAt.IsZero() {
		item.VisitedAt = time.Now().UTC()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.syncFromDiskLocked()

	next := make([]UserRecent, 0, len(s.state.Recents)+1)
	preservedID := item.ID
	for _, existing := range s.state.Recents {
		if recentDedupMatch(existing, item) {
			if preservedID == "" {
				preservedID = existing.ID
			}
			continue
		}
		next = append(next, existing)
	}
	if preservedID == "" {
		preservedID = newID("rec")
	}
	item.ID = preservedID

	result := make([]UserRecent, 0, len(next)+1)
	result = append(result, item)
	result = append(result, next...)
	if len(result) > maxUserRecents {
		result = result[:maxUserRecents]
	}
	s.state.Recents = result

	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	out := make([]UserRecent, len(s.state.Recents))
	copy(out, s.state.Recents)
	return out, nil
}

func recentDedupMatch(a, b UserRecent) bool {
	return strings.EqualFold(strings.TrimSpace(a.Kind), strings.TrimSpace(b.Kind)) &&
		strings.TrimSpace(a.Route) == strings.TrimSpace(b.Route) &&
		strings.TrimSpace(a.WorkspaceID) == strings.TrimSpace(b.WorkspaceID)
}

func (s *DXStore) syncFromDiskLocked() {
	if s.path == "" {
		s.loaded = true
		return
	}
	info, err := os.Stat(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.loaded = true
			return
		}
		return
	}
	if s.loaded && info.ModTime().Equal(s.lastMod) && info.Size() == s.lastSize {
		return
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var loaded dxState
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return
	}
	if loaded.Templates == nil {
		loaded.Templates = []SavedTemplate{}
	}
	if loaded.Favorites == nil {
		loaded.Favorites = []UserFavorite{}
	}
	if loaded.Recents == nil {
		loaded.Recents = []UserRecent{}
	}
	if len(loaded.Recents) > maxUserRecents {
		loaded.Recents = loaded.Recents[:maxUserRecents]
	}
	s.state = loaded
	s.loaded = true
	s.lastMod = info.ModTime()
	s.lastSize = info.Size()
}

func (s *DXStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create dx state directory: %w", err)
	}
	if s.state.Templates == nil {
		s.state.Templates = []SavedTemplate{}
	}
	if s.state.Favorites == nil {
		s.state.Favorites = []UserFavorite{}
	}
	if s.state.Recents == nil {
		s.state.Recents = []UserRecent{}
	}

	raw, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal dx state: %w", err)
	}

	tmpFile, err := os.CreateTemp(dir, "dx_state-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp dx state file: %w", err)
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
		return fmt.Errorf("chmod temp dx state file: %w", err)
	}
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp dx state file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp dx state file: %w", err)
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		return fmt.Errorf("rename dx state file: %w", err)
	}
	cleanup = false
	if info, err := os.Stat(s.path); err == nil {
		s.lastMod = info.ModTime()
		s.lastSize = info.Size()
	}
	s.loaded = true
	return nil
}

func isValidTemplateKind(kind string) bool {
	switch kind {
	case TemplateKindPrompt, TemplateKindSnippet, TemplateKindPipelinePreset:
		return true
	default:
		return false
	}
}

func isValidFavoriteKind(kind string) bool {
	switch kind {
	case FavoriteKindWorkspace, FavoriteKindRoute, FavoriteKindTemplate, FavoriteKindPipeline, FavoriteKindAgent:
		return true
	default:
		return false
	}
}

func cloneSavedTemplate(tpl SavedTemplate) SavedTemplate {
	if tpl.PipelineConfig != nil {
		cp := *tpl.PipelineConfig
		tpl.PipelineConfig = &cp
	}
	return tpl
}

var builtinDXTimestamp = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func builtinDXTemplates() []SavedTemplate {
	raw := []SavedTemplate{
		{
			ID:          "builtin-prompt-feature-spec",
			Kind:        TemplateKindPrompt,
			Title:       "Feature sauber planen & umsetzen",
			Description: "Code-Graph & Contracts prüfen, minimal-invasiv implementieren und vollständig verifizieren.",
			Category:    "Entwicklung",
			Prompt: "Analysiere zunächst den relevanten Code-Graph-Ausschnitt sowie bestehende CONTRACTS.md / AGENTS.md Regeln. " +
				"Erstelle einen kurzen, klaren Umsetzungsplan, implementiere die Änderung sauber ohne unnötige Nebeneffekte, " +
				"ergänze zielgerichtete Unit-Tests und verifiziere Build & Tests vollständig.",
			Builtin:   true,
			CreatedAt: builtinDXTimestamp,
		},
		{
			ID:          "builtin-prompt-bugfix-rca",
			Kind:        TemplateKindPrompt,
			Title:       "Root-Cause-Analyse & Bugfix",
			Description: "Fehlerursache systematisch reproduzieren, Regressionstest schreiben und gezielt beheben.",
			Category:    "Debugging",
			Prompt: "Reproduziere den gemeldeten Fehler zunächst eindeutig anhand der Logs, Call-Chains und Tests. " +
				"Erkläre die genaue Root Cause, schreibe zuerst einen fehlschlagenden Regressionstest, " +
				"behebe die Ursache minimal-invasiv und prüfe anschließend die komplette Testsuite (inkl. Race-Detector wo verfügbar).",
			Builtin:   true,
			CreatedAt: builtinDXTimestamp,
		},
		{
			ID:          "builtin-prompt-code-review",
			Kind:        TemplateKindPrompt,
			Title:       "Architektur- & Security-Review",
			Description: "Aktuellen Git-Diff auf Sicherheitslücken, Race-Conditions, API-Drift und Wartbarkeit prüfen.",
			Category:    "Qualität",
			Prompt: "Prüfe die aktuellen Änderungen (git diff) strukturiert auf: " +
				"1) Sicherheitsrisiken (Secret-Leaks, Path-Traversal, SSRF, Injection), " +
				"2) Concurrency-/Race-Bugs und Fehlerbehandlung, " +
				"3) API- & Contract-Konsistenz zwischen Backend und Frontend, " +
				"4) fehlende Edge-Case-Tests. Liefere konkrete, nach Schweregrad priorisierte Findings.",
			Builtin:   true,
			CreatedAt: builtinDXTimestamp,
		},
		{
			ID:          "builtin-prompt-refactor-safe",
			Kind:        TemplateKindPrompt,
			Title:       "Sicheres Refactoring mit Blast-Radius-Check",
			Description: "Abhängigkeiten vorab über den Code-Graph prüfen und ohne Breaking Changes refaktorieren.",
			Category:    "Refactoring",
			Prompt: "Ermittle vor dem Refactoring den Blast-Radius aller betroffenen Symbole, Routen und Tests. " +
				"Refaktoriere schrittweise mit stabilen öffentlichen Schnittstellen, behalte bestehende Dokumentation bei " +
				"und belege durch grüne Tests, dass das Verhalten unverändert korrekt bleibt.",
			Builtin:   true,
			CreatedAt: builtinDXTimestamp,
		},
		{
			ID:          "builtin-prompt-handoff-wrap",
			Kind:        TemplateKindPrompt,
			Title:       "Session-Handoff zusammenfassen",
			Description: "Fortschritt, geänderte Dateien, Testergebnisse und nächste Schritte kompakt dokumentieren.",
			Category:    "Workflow",
			Prompt: "Fasse den aktuellen Arbeitsstand für eine nahtlose Übergabe kompakt zusammen: " +
				"erledigte Aufgaben, geänderte Dateien mit Begründung, durchgeführte Verifikationen, " +
				"offene Punkte sowie empfohlener nächster Schritt.",
			Builtin:   true,
			CreatedAt: builtinDXTimestamp,
		},
		{
			ID:          "builtin-snippet-strict-tests",
			Kind:        TemplateKindSnippet,
			Title:       "Test- & Verifikations-Checkliste",
			Description: "Wiederverwendbarer Baustein für verbindliche Build-, Lint- und Race-Test-Prüfungen.",
			Category:    "Snippets",
			Prompt: "Verifikationspflicht:\n" +
				"- Alle relevanten Unit- und Integrationstests ausführen (Go mit `-race`, Frontend mit Build/Typecheck).\n" +
				"- Keine auskommentierten Tests oder ungeprüften Annahmen hinterlassen.\n" +
				"- Abschließend exakte Befehle und Testergebnisse berichten.",
			Builtin:   true,
			CreatedAt: builtinDXTimestamp,
		},
		{
			ID:          "builtin-snippet-api-contract",
			Kind:        TemplateKindSnippet,
			Title:       "API-Contract-Guardrail",
			Description: "Sichert 100% Schema-Konsistenz zwischen Backend-Endpunkten und Frontend-Typen.",
			Category:    "Snippets",
			Prompt: "API-Contract-Regel:\n" +
				"- JSON-Feldnamen (camelCase), HTTP-Statuscodes und Fehlerformate exakt zwischen Backend und Frontend abgleichen.\n" +
				"- Abwärtskompatibilität für bestehende Clients wahren und Contract-Änderungen dokumentieren.",
			Builtin:   true,
			CreatedAt: builtinDXTimestamp,
		},
		{
			ID:          "builtin-pipeline-steuerer-fullstack",
			Kind:        TemplateKindPipelinePreset,
			Title:       "Steuerer-Hub Fullstack-Feature",
			Description: "End-to-End Multi-Layer-Umsetzung über den Steuerer-Hub mit Auto-Planung und Verifier-Gate.",
			Category:    "Steuerer-Hub",
			Prompt: "Zerlege das Ticket über den Steuerer-Hub in koordinierte Backend-, Frontend- und UI-Layer-Aufgaben, " +
				"synchronisiere API-Contracts sauber zwischen den Ebenen und schließe mit dem Read-Only-Verifier-Gate ab.",
			Builtin:   true,
			CreatedAt: builtinDXTimestamp,
			PipelineConfig: &TemplatePipelineConfig{
				StartLayer:     "",
				AutoPlan:       true,
				VerifyAfterRun: true,
				MaxCostUSD:     5.0,
			},
		},
		{
			ID:          "builtin-pipeline-steuerer-hotfix",
			Kind:        TemplateKindPipelinePreset,
			Title:       "Steuerer-Hub Schneller Hotfix",
			Description: "Fokussierter Backend-Hotfix mit niedrigem Kostenlimit und verpflichtender Verifikation.",
			Category:    "Steuerer-Hub",
			Prompt: "Behebe das akute Problem zielgerichtet ab dem Backend-Layer, minimiere den Diff-Umfang, " +
				"ergänze einen Regressionstest und prüfe das Ergebnis im Verifier-Gate.",
			Builtin:   true,
			CreatedAt: builtinDXTimestamp,
			PipelineConfig: &TemplatePipelineConfig{
				StartLayer:     "backend",
				AutoPlan:       false,
				VerifyAfterRun: true,
				MaxCostUSD:     2.0,
			},
		},
		{
			ID:          "builtin-pipeline-steuerer-qa-audit",
			Kind:        TemplateKindPipelinePreset,
			Title:       "Steuerer-Hub QA & Contract-Audit",
			Description: "Schichtübergreifende Qualitäts-, Contract-Drift- und Regression-Prüfung mit Steuerer-Hub.",
			Category:    "Steuerer-Hub",
			Prompt: "Führe eine schichtübergreifende Prüfung aller betroffenen Layer durch: " +
				"API-Contract-Drift, Testabdeckung, Build-Stabilität sowie kritische UI-/Browser-Flows prüfen und konsolidiert berichten.",
			Builtin:   true,
			CreatedAt: builtinDXTimestamp,
			PipelineConfig: &TemplatePipelineConfig{
				StartLayer:     "",
				AutoPlan:       true,
				VerifyAfterRun: true,
				MaxCostUSD:     3.5,
			},
		},
	}

	out := make([]SavedTemplate, len(raw))
	for i, tpl := range raw {
		out[i] = cloneSavedTemplate(tpl)
	}
	return out
}

func isBuiltinTemplateID(id string) bool {
	trimmed := strings.TrimSpace(id)
	for _, tpl := range builtinDXTemplates() {
		if tpl.ID == trimmed {
			return true
		}
	}
	return false
}
