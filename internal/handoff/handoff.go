package handoff

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

const (
	// Pressure level thresholds and values.
	LevelHealthy  = "healthy"
	LevelWarning  = "warning"
	LevelCritical = "critical"

	// Handoff trigger values matching frontend/src/app/core/models.ts.
	TriggerManual             = "manual"
	TriggerContextThreshold   = "context_threshold"
	TriggerPipelineCheckpoint = "pipeline_checkpoint"

	// MaxHandoffsPerWorkspace caps how many recent handoffs are retained per workspace.
	MaxHandoffsPerWorkspace = 50
)

var (
	// ErrNotFound is returned when a requested handoff record does not exist.
	ErrNotFound = errors.New("handoff not found")
	// ErrInvalidInput is returned when handoff creation or lookup arguments are invalid.
	ErrInvalidInput = errors.New("invalid handoff input")
)

// ContextPressure summarizes the current session token load and recommends
// when to compress state into a structured Handoff.
type ContextPressure struct {
	WorkspaceID      string     `json:"workspaceId"`
	Model            string     `json:"model"`
	ContextWindow    int64      `json:"contextWindow"`
	EstimatedTokens  int64      `json:"estimatedTokens"`
	PercentUsed      float64    `json:"percentUsed"`
	Level            string     `json:"level"` // "healthy", "warning", "critical"
	RecommendHandoff bool       `json:"recommendHandoff"`
	Message          string     `json:"message"`
	RecentJobCount   int        `json:"recentJobCount"`
	LastHandoffAt    *time.Time `json:"lastHandoffAt,omitempty"`
}

// HandoffRecord represents a persisted, compact structured session handout
// designed to bootstrap a fresh agent session without context rot.
type HandoffRecord struct {
	ID                  string    `json:"id"`
	WorkspaceID         string    `json:"workspaceId"`
	LayerID             string    `json:"layerId,omitempty"`
	Title               string    `json:"title"`
	Trigger             string    `json:"trigger"` // "manual", "context_threshold", "pipeline_checkpoint"
	Branch              string    `json:"branch,omitempty"`
	Summary             string    `json:"summary"`
	ChangedFiles        []string  `json:"changedFiles"`
	OpenTasks           []string  `json:"openTasks"`
	KeyDecisions        []string  `json:"keyDecisions"`
	GraphHighlights     []string  `json:"graphHighlights"`
	NextSteps           []string  `json:"nextSteps"`
	ResumePrompt        string    `json:"resumePrompt"`
	Markdown            string    `json:"markdown"`
	TokenEstimate       int64     `json:"tokenEstimate"`
	SavedTokensEstimate int64     `json:"savedTokensEstimate"`
	CreatedAt           time.Time `json:"createdAt"`
}

// CreateInput contains the raw workspace state to compress into a HandoffRecord.
type CreateInput struct {
	WorkspaceID       string
	WorkspaceName     string
	RepoPath          string
	LayerID           string
	Title             string
	Trigger           string
	Branch            string
	Summary           string
	ChangedFiles      []string
	RecentEvents      []string
	OpenTasks         []string
	KeyDecisions      []string
	GraphHighlights   []string
	NextSteps         []string
	PreviousTokens    int64 // cumulative context tokens before compression
	SyncToRepoHandoff bool  // if true and RepoPath != "", also writes .agent/HANDOFF.md
}

// Store persists workspace handoff records atomically under <dataDir>/handoffs/<workspaceID>.json.
type Store struct {
	mu   sync.RWMutex
	dir  string
	byWS map[string][]HandoffRecord
}

// NewStore opens or initializes a persistent handoff store under <dataDir>/handoffs.
func NewStore(dataDir string) (*Store, error) {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return nil, fmt.Errorf("%w: dataDir is required", ErrInvalidInput)
	}
	dir := filepath.Join(dataDir, "handoffs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create handoffs directory: %w", err)
	}
	s := &Store{
		dir:  dir,
		byWS: make(map[string][]HandoffRecord),
	}
	if err := s.loadAll(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) loadAll() error {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return fmt.Errorf("read handoffs directory: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") || strings.HasPrefix(name, ".") {
			continue
		}
		rawWSID := strings.TrimSuffix(name, ".json")
		wsID, err := validateWorkspaceID(rawWSID)
		if err != nil || wsID != rawWSID {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.dir, name))
		if err != nil {
			return fmt.Errorf("read handoff file %s: %w", name, err)
		}
		var loaded []HandoffRecord
		if err := json.Unmarshal(raw, &loaded); err != nil {
			return fmt.Errorf("parse handoff file %s: %w", name, err)
		}
		if loaded == nil {
			loaded = []HandoffRecord{}
		}
		for i := range loaded {
			if loaded[i].WorkspaceID == "" {
				loaded[i].WorkspaceID = wsID
			}
			loaded[i].Trigger = normalizeTrigger(loaded[i].Trigger)
			loaded[i] = normalizeRecordSlices(loaded[i])
		}
		sortNewestFirst(loaded)
		s.byWS[wsID] = loaded
	}
	return nil
}

// List returns all handoff records for a workspace sorted newest-first.
func (s *Store) List(workspaceID string) ([]HandoffRecord, error) {
	wsID, err := validateWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	items := s.byWS[wsID]
	out := make([]HandoffRecord, len(items))
	for i, rec := range items {
		out[i] = cloneRecord(rec)
	}
	s.mu.RUnlock()

	sortNewestFirst(out)
	return out, nil
}

// Get retrieves a single handoff record by workspace and handoff ID.
func (s *Store) Get(workspaceID, id string) (HandoffRecord, bool) {
	wsID := strings.TrimSpace(workspaceID)
	id = strings.TrimSpace(id)
	if wsID == "" || id == "" {
		return HandoffRecord{}, false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, rec := range s.byWS[wsID] {
		if rec.ID == id {
			return cloneRecord(rec), true
		}
	}
	return HandoffRecord{}, false
}

// Latest returns the most recent handoff record for a workspace.
func (s *Store) Latest(workspaceID string) (HandoffRecord, bool) {
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" {
		return HandoffRecord{}, false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	items := s.byWS[wsID]
	if len(items) == 0 {
		return HandoffRecord{}, false
	}
	return cloneRecord(items[0]), true
}

// Create generates a structured German+Markdown session handoff, computes token
// savings, optionally syncs it to <RepoPath>/.agent/HANDOFF.md, and persists it atomically.
func (s *Store) Create(in CreateInput) (HandoffRecord, error) {
	wsID, err := validateWorkspaceID(in.WorkspaceID)
	if err != nil {
		return HandoffRecord{}, err
	}

	now := time.Now().UTC()
	wsName := strings.TrimSpace(in.WorkspaceName)
	layerID := strings.TrimSpace(in.LayerID)
	branch := strings.TrimSpace(in.Branch)
	trigger := normalizeTrigger(in.Trigger)

	changedFiles := cleanStringSlice(in.ChangedFiles)
	recentEvents := cleanStringSlice(in.RecentEvents)
	openTasks := cleanStringSlice(in.OpenTasks)
	keyDecisions := cleanStringSlice(in.KeyDecisions)
	graphHighlights := cleanStringSlice(in.GraphHighlights)
	nextSteps := cleanStringSlice(in.NextSteps)

	title := strings.TrimSpace(in.Title)
	if title == "" {
		label := wsName
		if label == "" {
			label = wsID
		}
		if layerID != "" {
			title = fmt.Sprintf("Session-Handoff (%s / %s)", label, layerID)
		} else {
			title = fmt.Sprintf("Session-Handoff (%s)", label)
		}
	}

	summary := strings.TrimSpace(in.Summary)
	if summary == "" {
		summary = buildFallbackSummary(changedFiles, openTasks, nextSteps, recentEvents)
	}

	rec := HandoffRecord{
		ID:              newHandoffID(),
		WorkspaceID:     wsID,
		LayerID:         layerID,
		Title:           title,
		Trigger:         trigger,
		Branch:          branch,
		Summary:         summary,
		ChangedFiles:    changedFiles,
		OpenTasks:       openTasks,
		KeyDecisions:    keyDecisions,
		GraphHighlights: graphHighlights,
		NextSteps:       nextSteps,
		CreatedAt:       now,
	}

	rec.Markdown = buildHandoffMarkdown(rec, wsName, recentEvents)
	rec.ResumePrompt = BuildResumePrompt(rec, "")
	rec.TokenEstimate = estimateTokens(rec.Markdown)
	if in.PreviousTokens > rec.TokenEstimate {
		rec.SavedTokensEstimate = in.PreviousTokens - rec.TokenEstimate
	}

	repoPath := strings.TrimSpace(in.RepoPath)
	if in.SyncToRepoHandoff && repoPath != "" {
		if err := writeRepoHandoff(repoPath, rec.Markdown); err != nil {
			return HandoffRecord{}, err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	existing := s.byWS[wsID]
	next := make([]HandoffRecord, 0, len(existing)+1)
	next = append(next, rec)
	next = append(next, existing...)
	sortNewestFirst(next)
	if len(next) > MaxHandoffsPerWorkspace {
		next = next[:MaxHandoffsPerWorkspace]
	}

	if err := s.saveWorkspaceLocked(wsID, next); err != nil {
		return HandoffRecord{}, err
	}
	s.byWS[wsID] = next
	return cloneRecord(rec), nil
}

// Delete removes a handoff record by ID and persists the updated workspace file atomically.
func (s *Store) Delete(workspaceID, id string) error {
	wsID, err := validateWorkspaceID(workspaceID)
	if err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrNotFound
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	current := s.byWS[wsID]
	idx := -1
	for i := range current {
		if current[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrNotFound
	}

	next := make([]HandoffRecord, 0, len(current)-1)
	next = append(next, current[:idx]...)
	next = append(next, current[idx+1:]...)

	if err := s.saveWorkspaceLocked(wsID, next); err != nil {
		return err
	}
	s.byWS[wsID] = next
	return nil
}

// BuildResumePrompt delegates to the package-level BuildResumePrompt helper.
func (s *Store) BuildResumePrompt(rec HandoffRecord, extraPrompt string) string {
	return BuildResumePrompt(rec, extraPrompt)
}

// BuildResumePrompt builds a crisp, low-token prompt to launch a fresh agent session
// grounded in .agent/HANDOFF.md and .zenit-graph/GRAPH_REPORT.md.
func BuildResumePrompt(rec HandoffRecord, extraPrompt string) string {
	var b strings.Builder

	b.WriteString("Starte eine frische, saubere Agent-Session basierend auf dem kompakten Session-Handoff (keine alte Chat-Historie neu laden).\n\n")
	b.WriteString("Pflicht-Referenzen (bei Detailbedarf zuerst gezielt lesen):\n")
	if rec.ID != "" {
		fmt.Fprintf(&b, "- `.agent/HANDOFF.md` (vollständiges Session-Handout, ID: `%s`)\n", rec.ID)
	} else {
		b.WriteString("- `.agent/HANDOFF.md` (vollständiges Session-Handout)\n")
	}
	b.WriteString("- `.zenit-graph/GRAPH_REPORT.md` (Code-Knowledge-Graph & Architektur-Hotspots)\n\n")

	b.WriteString("Kontext:\n")
	if title := strings.TrimSpace(rec.Title); title != "" {
		fmt.Fprintf(&b, "- Handoff: %s\n", title)
	}
	var meta []string
	if ws := strings.TrimSpace(rec.WorkspaceID); ws != "" {
		meta = append(meta, fmt.Sprintf("Workspace: `%s`", ws))
	}
	if layer := strings.TrimSpace(rec.LayerID); layer != "" {
		meta = append(meta, fmt.Sprintf("Layer: `%s`", layer))
	}
	if branch := strings.TrimSpace(rec.Branch); branch != "" {
		meta = append(meta, fmt.Sprintf("Branch: `%s`", branch))
	}
	if len(meta) > 0 {
		fmt.Fprintf(&b, "- %s\n", strings.Join(meta, " | "))
	}
	if summary := strings.TrimSpace(rec.Summary); summary != "" {
		fmt.Fprintf(&b, "- Stand & Zusammenfassung: %s\n", summary)
	}

	writePromptBulletSection(&b, "Geänderte Dateien", rec.ChangedFiles, 15, true)
	writePromptBulletSection(&b, "Wichtige Entscheidungen", rec.KeyDecisions, 8, false)
	writePromptBulletSection(&b, "Code-Graph Hotspots", rec.GraphHighlights, 8, false)
	writePromptBulletSection(&b, "Offene Aufgaben", rec.OpenTasks, 10, false)
	writePromptNumberedSection(&b, "Nächste Schritte", rec.NextSteps, 10)

	if extra := strings.TrimSpace(extraPrompt); extra != "" {
		b.WriteString("\nZusätzlicher Auftrag:\n")
		b.WriteString(extra)
		b.WriteByte('\n')
	}

	return strings.TrimSpace(b.String())
}

// MaxContextWindowForModel returns the practical working-context token threshold for a model
// (lower than raw theoretical limits to prevent quality degradation / context rot).
func MaxContextWindowForModel(model string) int64 {
	m := strings.ToLower(strings.TrimSpace(model))
	if idx := strings.LastIndex(m, "/"); idx >= 0 && idx < len(m)-1 {
		m = m[idx+1:]
	}

	switch {
	case strings.HasPrefix(m, "gemini-4"),
		strings.HasPrefix(m, "gemini-3"),
		strings.HasPrefix(m, "gemini-2.5"),
		m == "gemini-cli":
		return 250000
	case strings.HasPrefix(m, "claude-"):
		return 180000
	case strings.HasPrefix(m, "gpt-5"),
		strings.HasPrefix(m, "gpt-4.1"),
		strings.HasPrefix(m, "gpt-4.5"),
		m == "o4" || strings.HasPrefix(m, "o4-"),
		m == "o3" || strings.HasPrefix(m, "o3-"),
		m == "o1" || strings.HasPrefix(m, "o1-"):
		return 160000
	case strings.HasPrefix(m, "gpt-4"):
		return 100000
	case m == "custom" || strings.HasPrefix(m, "custom-"):
		return 150000
	default:
		return 150000
	}
}

// ModelContextWindow returns the practical working-context token threshold for a model.
func ModelContextWindow(model string) int64 {
	return MaxContextWindowForModel(model)
}

// EvaluatePressure computes context utilization against the model's practical working
// window and determines whether a Session Handoff should be recommended.
func EvaluatePressure(workspaceID, model string, recentTokensSinceHandoff int64, recentJobCount int, lastHandoffAt *time.Time) ContextPressure {
	wsID := strings.TrimSpace(workspaceID)
	cleanModel := strings.TrimSpace(model)
	if recentTokensSinceHandoff < 0 {
		recentTokensSinceHandoff = 0
	}
	if recentJobCount < 0 {
		recentJobCount = 0
	}

	window := MaxContextWindowForModel(cleanModel)
	rawPct := (float64(recentTokensSinceHandoff) / float64(window)) * 100.0
	percentUsed := math.Round(rawPct*10) / 10
	if percentUsed > 100 {
		percentUsed = 100
	}
	if percentUsed < 0 {
		percentUsed = 0
	}

	level := LevelHealthy
	switch {
	case percentUsed >= 80.0:
		level = LevelCritical
	case percentUsed >= 65.0:
		level = LevelWarning
	}

	recommend := percentUsed >= 75.0
	msg := buildPressureMessage(level, recommend, percentUsed, window, recentJobCount)

	var lastCopy *time.Time
	if lastHandoffAt != nil {
		t := lastHandoffAt.UTC()
		lastCopy = &t
	}

	return ContextPressure{
		WorkspaceID:      wsID,
		Model:            cleanModel,
		ContextWindow:    window,
		EstimatedTokens:  recentTokensSinceHandoff,
		PercentUsed:      percentUsed,
		Level:            level,
		RecommendHandoff: recommend,
		Message:          msg,
		RecentJobCount:   recentJobCount,
		LastHandoffAt:    lastCopy,
	}
}

func buildPressureMessage(level string, recommend bool, percentUsed float64, window int64, recentJobCount int) string {
	winLabel := formatTokenBudget(window)
	switch level {
	case LevelCritical:
		return fmt.Sprintf(
			"Kritische Kontext-Auslastung (%.1f%% von %s Tokens, %d Jobs) – jetzt Session-Handoff erstellen und mit frischem Resume-Prompt neu starten (~80–90%% weniger Input-Tokens, kein Context Rot).",
			percentUsed, winLabel, recentJobCount,
		)
	case LevelWarning:
		if recommend {
			return fmt.Sprintf(
				"Hohe Kontext-Auslastung (%.1f%% von %s Tokens, %d Jobs) – Session-Handoff empfohlen, um den Kontext kompakt zu komprimieren und Qualitätsverlust vorzubeugen.",
				percentUsed, winLabel, recentJobCount,
			)
		}
		return fmt.Sprintf(
			"Erhöhte Kontext-Auslastung (%.1f%% von %s Tokens, %d Jobs) – Kontext im Blick behalten und nach dem aktuellen Schritt ein Session-Handoff einplanen.",
			percentUsed, winLabel, recentJobCount,
		)
	default:
		return fmt.Sprintf(
			"Kontext-Auslastung im grünen Bereich (%.1f%% von %s Tokens, %d Jobs) – kein Handoff erforderlich.",
			percentUsed, winLabel, recentJobCount,
		)
	}
}

func formatTokenBudget(tokens int64) string {
	if tokens >= 1000 && tokens%1000 == 0 {
		return fmt.Sprintf("%dk", tokens/1000)
	}
	return fmt.Sprintf("%d", tokens)
}

func buildHandoffMarkdown(rec HandoffRecord, workspaceName string, recentEvents []string) string {
	var b strings.Builder

	fmt.Fprintf(&b, "# Session-Handoff: %s\n\n", rec.Title)

	fmt.Fprintf(&b, "- **Handoff-ID:** `%s`\n", rec.ID)
	if workspaceName != "" && workspaceName != rec.WorkspaceID {
		fmt.Fprintf(&b, "- **Workspace:** %s (`%s`)\n", workspaceName, rec.WorkspaceID)
	} else {
		fmt.Fprintf(&b, "- **Workspace:** `%s`\n", rec.WorkspaceID)
	}
	if rec.LayerID != "" {
		fmt.Fprintf(&b, "- **Layer:** `%s`\n", rec.LayerID)
	}
	if rec.Branch != "" {
		fmt.Fprintf(&b, "- **Branch:** `%s`\n", rec.Branch)
	}
	fmt.Fprintf(&b, "- **Auslöser:** `%s`\n", rec.Trigger)
	fmt.Fprintf(&b, "- **Erstellt:** `%s`\n", rec.CreatedAt.UTC().Format(time.RFC3339))

	b.WriteString("\n## Stand & Zusammenfassung\n\n")
	b.WriteString(rec.Summary)
	b.WriteByte('\n')

	if len(recentEvents) > 0 {
		b.WriteString("\n### Letzte relevante Ereignisse\n\n")
		limit := len(recentEvents)
		if limit > 8 {
			limit = 8
		}
		for _, ev := range recentEvents[:limit] {
			fmt.Fprintf(&b, "- %s\n", ev)
		}
	}

	b.WriteString("\n## Geänderte Dateien\n\n")
	if len(rec.ChangedFiles) == 0 {
		b.WriteString("_Keine geänderten Dateien erfasst._\n")
	} else {
		for _, f := range rec.ChangedFiles {
			fmt.Fprintf(&b, "- `%s`\n", f)
		}
	}

	b.WriteString("\n## Architektur-Entscheidungen & Memory\n\n")
	if len(rec.KeyDecisions) == 0 {
		b.WriteString("_Keine besonderen Architektur-Entscheidungen vermerkt._\n")
	} else {
		for _, d := range rec.KeyDecisions {
			fmt.Fprintf(&b, "- %s\n", d)
		}
	}

	b.WriteString("\n## Code-Graph Hotspots\n\n")
	if len(rec.GraphHighlights) == 0 {
		b.WriteString("_Keine Code-Graph-Hotspots vermerkt (siehe `.zenit-graph/GRAPH_REPORT.md`)._\n")
	} else {
		for _, g := range rec.GraphHighlights {
			fmt.Fprintf(&b, "- %s\n", g)
		}
	}

	b.WriteString("\n## Offene Aufgaben\n\n")
	if len(rec.OpenTasks) == 0 {
		b.WriteString("_Keine offenen Aufgaben erfasst._\n")
	} else {
		for _, t := range rec.OpenTasks {
			fmt.Fprintf(&b, "- [ ] %s\n", t)
		}
	}

	b.WriteString("\n## Nächste Schritte\n\n")
	if len(rec.NextSteps) == 0 {
		b.WriteString("_Keine konkreten nächsten Schritte definiert._\n")
	} else {
		for i, step := range rec.NextSteps {
			fmt.Fprintf(&b, "%d. %s\n", i+1, step)
		}
	}

	return b.String()
}

func buildFallbackSummary(changedFiles, openTasks, nextSteps, recentEvents []string) string {
	var parts []string
	if len(changedFiles) > 0 {
		parts = append(parts, fmt.Sprintf("%d geänderte Datei(en)", len(changedFiles)))
	}
	if len(openTasks) > 0 {
		parts = append(parts, fmt.Sprintf("%d offene Aufgabe(n)", len(openTasks)))
	}
	if len(nextSteps) > 0 {
		parts = append(parts, fmt.Sprintf("%d geplante nächste Schritte", len(nextSteps)))
	}
	if len(parts) == 0 && len(recentEvents) > 0 {
		return recentEvents[len(recentEvents)-1]
	}
	if len(parts) == 0 {
		return "Kompakter Session-Kontext-Schnappschuss für einen sauberen Neustart."
	}
	return "Kompakter Session-Stand erfasst (" + strings.Join(parts, ", ") + ")."
}

func writePromptBulletSection(b *strings.Builder, heading string, items []string, limit int, codeWrap bool) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "\n%s:\n", heading)
	shown := items
	extra := 0
	if len(items) > limit {
		shown = items[:limit]
		extra = len(items) - limit
	}
	for _, item := range shown {
		if codeWrap {
			fmt.Fprintf(b, "- `%s`\n", item)
		} else {
			fmt.Fprintf(b, "- %s\n", item)
		}
	}
	if extra > 0 {
		fmt.Fprintf(b, "- (+%d weitere in `.agent/HANDOFF.md`)\n", extra)
	}
}

func writePromptNumberedSection(b *strings.Builder, heading string, items []string, limit int) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "\n%s:\n", heading)
	shown := items
	extra := 0
	if len(items) > limit {
		shown = items[:limit]
		extra = len(items) - limit
	}
	for i, item := range shown {
		fmt.Fprintf(b, "%d. %s\n", i+1, item)
	}
	if extra > 0 {
		fmt.Fprintf(b, "... (+%d weitere in `.agent/HANDOFF.md`)\n", extra)
	}
}

func isStrictlyWithinRoot(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func validateRepoChildPath(resolvedRepo, path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("inspect %s: %w", path, err)
	}
	isSymlink := info.Mode()&os.ModeSymlink != 0
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		if isSymlink {
			return fmt.Errorf("symlink %s escapes or cannot be resolved within repository root: %w", path, err)
		}
		return fmt.Errorf("resolve %s: %w", path, err)
	}
	resolved = filepath.Clean(resolved)
	if config.IsProtectedPath(resolved) {
		return config.ErrProtectedPath
	}
	if !isStrictlyWithinRoot(resolvedRepo, resolved) {
		return fmt.Errorf("path %s resolves outside repository root", path)
	}
	return nil
}

func writeRepoHandoff(repoPath, markdown string) error {
	cleanRepo := filepath.Clean(repoPath)
	if config.IsProtectedPath(cleanRepo) {
		return config.ErrProtectedPath
	}
	absRepo, err := filepath.Abs(cleanRepo)
	if err != nil {
		return fmt.Errorf("resolve repository path: %w", err)
	}
	resolvedRepo, err := filepath.EvalSymlinks(absRepo)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			resolvedRepo = absRepo
		} else {
			return fmt.Errorf("resolve repository path: %w", err)
		}
	}
	resolvedRepo = filepath.Clean(resolvedRepo)
	if config.IsProtectedPath(resolvedRepo) {
		return config.ErrProtectedPath
	}

	agentDir := filepath.Join(resolvedRepo, config.AgentDirName)
	target := filepath.Join(agentDir, "HANDOFF.md")
	if err := validateRepoChildPath(resolvedRepo, agentDir); err != nil {
		return err
	}
	if err := validateRepoChildPath(resolvedRepo, target); err != nil {
		return err
	}

	_ = config.EnsureAgentDirMigrated(resolvedRepo)

	if err := validateRepoChildPath(resolvedRepo, agentDir); err != nil {
		return err
	}
	if err := validateRepoChildPath(resolvedRepo, target); err != nil {
		return err
	}

	if err := fsutil.WriteFileAtomicWithDir(target, []byte(markdown), 0o755, 0o644); err != nil {
		return fmt.Errorf("write HANDOFF.md: %w", err)
	}
	return nil
}

func (s *Store) saveWorkspaceLocked(workspaceID string, list []HandoffRecord) error {
	if list == nil {
		list = []HandoffRecord{}
	}
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal handoffs: %w", err)
	}
	target := filepath.Join(s.dir, workspaceID+".json")
	if err := fsutil.WriteFileAtomicWithDir(target, raw, 0o700, 0o600); err != nil {
		return fmt.Errorf("write handoff file: %w", err)
	}
	return nil
}

func estimateTokens(markdown string) int64 {
	n := len(markdown)
	if n == 0 {
		return 0
	}
	est := int64((n + 3) / 4)
	if est < 1 {
		return 1
	}
	return est
}

func normalizeTrigger(trigger string) string {
	switch strings.ToLower(strings.TrimSpace(trigger)) {
	case TriggerContextThreshold:
		return TriggerContextThreshold
	case TriggerPipelineCheckpoint:
		return TriggerPipelineCheckpoint
	case TriggerManual, "":
		return TriggerManual
	default:
		return TriggerManual
	}
}

func validateWorkspaceID(workspaceID string) (string, error) {
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" || wsID == "." || wsID == ".." || strings.ContainsAny(wsID, `/\`) || filepath.Base(wsID) != wsID {
		return "", fmt.Errorf("%w: invalid workspace id %q", ErrInvalidInput, workspaceID)
	}
	return wsID, nil
}

func cleanStringSlice(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func normalizeRecordSlices(rec HandoffRecord) HandoffRecord {
	if rec.ChangedFiles == nil {
		rec.ChangedFiles = []string{}
	}
	if rec.OpenTasks == nil {
		rec.OpenTasks = []string{}
	}
	if rec.KeyDecisions == nil {
		rec.KeyDecisions = []string{}
	}
	if rec.GraphHighlights == nil {
		rec.GraphHighlights = []string{}
	}
	if rec.NextSteps == nil {
		rec.NextSteps = []string{}
	}
	return rec
}

func cloneRecord(rec HandoffRecord) HandoffRecord {
	cp := normalizeRecordSlices(rec)
	cp.ChangedFiles = append([]string{}, cp.ChangedFiles...)
	cp.OpenTasks = append([]string{}, cp.OpenTasks...)
	cp.KeyDecisions = append([]string{}, cp.KeyDecisions...)
	cp.GraphHighlights = append([]string{}, cp.GraphHighlights...)
	cp.NextSteps = append([]string{}, cp.NextSteps...)
	return cp
}

func sortNewestFirst(records []HandoffRecord) {
	sort.SliceStable(records, func(i, j int) bool {
		return records[i].CreatedAt.After(records[j].CreatedAt)
	})
}

func newHandoffID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "ho-" + hex.EncodeToString(b[:])
}
