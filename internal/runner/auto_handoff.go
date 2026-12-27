package runner

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"
	"weak"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
)

const (
	autoHandoffCooldown         = 10 * time.Minute
	autoHandoffLookback         = 12 * time.Hour
	autoHandoffThresholdPercent = 80.0
	autoHandoffGitTimeout       = 5 * time.Second
)

// Keyed by weak.Pointer[Runner] with runtime.AddCleanup so ephemeral/deleted
// Runner instances and their handoff states are reclaimed by GC.
var runnerHandoffStates sync.Map // map[weak.Pointer[Runner]]*autoHandoffState

type countedMutex struct {
	mu   sync.Mutex
	refs int
}

type autoHandoffState struct {
	mu      sync.RWMutex
	store   *handoff.Store
	locksMu sync.Mutex
	wsLocks map[string]*countedMutex
}

func (s *autoHandoffState) lockWorkspace(wsID string) func() {
	s.locksMu.Lock()
	if s.wsLocks == nil {
		s.wsLocks = make(map[string]*countedMutex)
	}
	entry := s.wsLocks[wsID]
	if entry == nil {
		entry = &countedMutex{}
		s.wsLocks[wsID] = entry
	}
	entry.refs++
	s.locksMu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		s.locksMu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(s.wsLocks, wsID)
		}
		s.locksMu.Unlock()
	}
}

func (r *Runner) handoffState() *autoHandoffState {
	if r == nil {
		return nil
	}
	key := weak.Make(r)
	if v, ok := runnerHandoffStates.Load(key); ok {
		return v.(*autoHandoffState)
	}
	candidate := &autoHandoffState{}
	actual, loaded := runnerHandoffStates.LoadOrStore(key, candidate)
	if !loaded {
		runtime.AddCleanup(r, func(k weak.Pointer[Runner]) {
			runnerHandoffStates.Delete(k)
		}, key)
	}
	return actual.(*autoHandoffState)
}

// SetHandoffStore attaches a persistent handoff store to the Runner for automatic
// safety handoffs when workspace context utilization becomes critical.
func (r *Runner) SetHandoffStore(h *handoff.Store) {
	if r == nil {
		return
	}
	if h == nil {
		if v, ok := runnerHandoffStates.Load(weak.Make(r)); ok {
			state := v.(*autoHandoffState)
			state.mu.Lock()
			state.store = nil
			state.mu.Unlock()
		}
		return
	}
	state := r.handoffState()
	state.mu.Lock()
	state.store = h
	state.mu.Unlock()
}

// MaybeAutoHandoff checks workspace context pressure against the active model's working
// window and automatically creates a safety handoff (including .agent/HANDOFF.md sync and
// an EventHandoff notification) when utilization reaches >= 80%, respecting a 10-minute cooldown.
func (r *Runner) MaybeAutoHandoff(ws config.Workspace, model string) (*handoff.HandoffRecord, bool) {
	return r.maybeAutoHandoff(ws, model, true)
}

func (r *Runner) maybeAutoHandoff(ws config.Workspace, model string, allowRepoWrite bool) (*handoff.HandoffRecord, bool) {
	if r == nil || strings.TrimSpace(ws.ID) == "" {
		return nil, false
	}
	state := r.handoffState()
	state.mu.RLock()
	hStore := state.store
	state.mu.RUnlock()
	if hStore == nil || r.tracker == nil {
		return nil, false
	}

	unlockWS := state.lockWorkspace(ws.ID)
	defer unlockWS()

	now := time.Now().UTC()
	var since time.Time
	var lastAt *time.Time
	if latest, ok := hStore.Latest(ws.ID); ok {
		if now.Sub(latest.CreatedAt) < autoHandoffCooldown {
			return nil, false
		}
		t := latest.CreatedAt
		since = t
		lastAt = &t
	} else {
		since = now.Add(-autoHandoffLookback)
	}

	resolvedModel := resolveAutoHandoffModel(ws, model)
	tokens, jobCount := r.tracker.TokensSince(ws.ID, since)
	pressure := handoff.EvaluatePressure(ws.ID, resolvedModel, tokens, jobCount, lastAt)
	if pressure.PercentUsed < autoHandoffThresholdPercent {
		return nil, false
	}

	var branch string
	var changedFiles []string
	if repoPath := strings.TrimSpace(ws.Path); repoPath != "" {
		gitCtx, cancel := context.WithTimeout(context.Background(), autoHandoffGitTimeout)
		gitSt := gitops.Status(gitCtx, repoPath)
		cancel()
		branch = gitSt.Branch
		for _, ch := range gitSt.ChangedFiles {
			changedFiles = append(changedFiles, fmt.Sprintf("%s (%s)", ch.Path, ch.Status))
			if len(changedFiles) >= 25 {
				break
			}
		}
	}

	var keyDecisions []string
	r.mu.Lock()
	memStore := r.memoryStore
	r.mu.Unlock()
	if memStore != nil {
		for _, m := range memStore.List(ws.ID, "") {
			if m.Pinned || m.Type == "adr" || m.Type == "api_contract" || m.Type == "gotcha" {
				keyDecisions = append(keyDecisions, fmt.Sprintf("[%s] %s", m.Type, m.Title))
				if len(keyDecisions) >= 10 {
					break
				}
			}
		}
	}

	var recentEvents []string
	if r.bus != nil {
		for _, ev := range r.bus.History(ws.ID, 15) {
			msg := strings.TrimSpace(ev.Message)
			if msg != "" && (ev.Type == bus.EventHandoff || ev.Type == bus.EventTask || ev.Type == bus.EventChat) {
				if runes := []rune(msg); len(runes) > 140 {
					msg = string(runes[:140]) + "…"
				}
				recentEvents = append(recentEvents, fmt.Sprintf("[%s] %s", ev.AgentName, msg))
				if len(recentEvents) >= 8 {
					break
				}
			}
		}
	}

	title := fmt.Sprintf("Auto-Sicherheits-Handoff (%.0f%% Kontext)", pressure.PercentUsed)
	summary := fmt.Sprintf(
		"Automatischer Sicherheits-Handoff bei kritischer Kontext-Auslastung (%.1f%% von %d Tokens über %d Jobs). Arbeitsstand gesichert, um Context Rot zu vermeiden.",
		pressure.PercentUsed,
		pressure.ContextWindow,
		jobCount,
	)
	nextSteps := []string{
		"Frische Agent-Session mit dem generierten Resume-Prompt starten (`.agent/HANDOFF.md`).",
		"Offene Änderungen im Working Tree prüfen und den nächsten Arbeitsschritt gezielt fortsetzen.",
	}

	rec, err := hStore.Create(handoff.CreateInput{
		WorkspaceID:       ws.ID,
		WorkspaceName:     ws.Name,
		RepoPath:          ws.Path,
		Title:             title,
		Trigger:           handoff.TriggerContextThreshold,
		Branch:            branch,
		Summary:           summary,
		ChangedFiles:      changedFiles,
		RecentEvents:      recentEvents,
		KeyDecisions:      keyDecisions,
		NextSteps:         nextSteps,
		PreviousTokens:    tokens,
		SyncToRepoHandoff: allowRepoWrite,
	})
	if err != nil {
		return nil, false
	}

	if r.bus != nil {
		r.bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    "zenit-ops",
			AgentName:   "auto-handoff",
			Type:        bus.EventHandoff,
			Message: fmt.Sprintf(
				"%s erstellt (%s) — ~%d Tokens komprimiert (~%d Tokens gespart). Frische Session über .agent/HANDOFF.md empfohlen.",
				title,
				rec.ID,
				rec.TokenEstimate,
				rec.SavedTokensEstimate,
			),
			Data: map[string]any{
				"handoffId":    rec.ID,
				"trigger":      rec.Trigger,
				"autoHandoff":  true,
				"percentUsed":  pressure.PercentUsed,
				"level":        pressure.Level,
				"tokens":       tokens,
				"savedTokens":  rec.SavedTokensEstimate,
				"handoffTitle": rec.Title,
			},
		})
	}

	return &rec, true
}

func resolveAutoHandoffModel(ws config.Workspace, model string) string {
	m := strings.TrimSpace(model)
	if m != "" {
		return m
	}
	switch strings.ToLower(strings.TrimSpace(ws.DefaultProvider)) {
	case "antigravity":
		return "gemini-4-neon"
	case "claude-code":
		return "claude-sonnet-4-6"
	case "codex":
		return "gpt-5.4"
	case "gemini-cli":
		return "gemini-2.5-pro"
	case "custom":
		return "custom"
	default:
		return strings.TrimSpace(ws.DefaultProvider)
	}
}
