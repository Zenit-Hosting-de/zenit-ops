package repochats

import (
	"context"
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

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

const (
	maxRecapMessages       = 8
	maxRecapMessageRunes   = 1500
	deltaThrottleAfter     = 5
	deltaThrottleInterval  = 35 * time.Millisecond
	maxToolDetailRunes     = 240
	defaultFallbackProvID  = "claude-code"
	defaultSingleLayerID   = "main"
	defaultSingleLayerRole = "workspace"
)

type workspaceStoreFile struct {
	WorkspaceID string     `json:"workspaceId"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	Sessions    []*Session `json:"sessions"`
}

// Manager coordinates persistent per-repository chat sessions, parallel multi-repo
// broadcasts, native CLI session resume, atomic disk persistence, live EventBus
// streaming, and 1-click native terminal handoff.
type Manager struct {
	dataDir          string
	registry         *providers.Registry
	bus              *bus.Bus
	tracker          *telemetry.Tracker
	guardian         *telemetry.Guardian
	terminalLauncher func(repoPath, title, command string) (terminal string, err error)

	mu         sync.Mutex
	sessions   map[string]map[string]*Session // workspaceID -> layerID -> *Session
	layerOrder map[string][]string            // workspaceID -> ordered layerIDs
	loaded     map[string]bool                // workspaceID -> lazy-loaded from disk
	cancels    map[string]context.CancelFunc  // "workspaceID:layerID" -> active cancel
	runSeq     map[string]uint64              // "workspaceID:layerID" -> monotonic generation counter
	wg         sync.WaitGroup
}

// NewManager constructs a persistent multi-repo chat manager wired to the provider
// registry, central EventBus, and optional telemetry tracker & budget guardian.
func NewManager(
	dataDir string,
	registry *providers.Registry,
	eventBus *bus.Bus,
	tracker *telemetry.Tracker,
	guardian *telemetry.Guardian,
) *Manager {
	return &Manager{
		dataDir:    strings.TrimSpace(dataDir),
		registry:   registry,
		bus:        eventBus,
		tracker:    tracker,
		guardian:   guardian,
		sessions:   make(map[string]map[string]*Session),
		layerOrder: make(map[string][]string),
		loaded:     make(map[string]bool),
		cancels:    make(map[string]context.CancelFunc),
		runSeq:     make(map[string]uint64),
	}
}

// Wait blocks until all currently executing chat turn goroutines have finished.
func (m *Manager) Wait() {
	m.wg.Wait()
}

// EnsureWorkspaceChats ensures that every configured repository layer (or a single
// "main" session for single-repo workspaces) has a persistent Session synced with the
// current workspace configuration, returning deep-cloned snapshots in clean layer order.
func (m *Manager) EnsureWorkspaceChats(ws config.Workspace) []Session {
	m.mu.Lock()
	defer m.mu.Unlock()

	ordered := m.ensureWorkspaceChatsLocked(ws)
	out := make([]Session, 0, len(ordered))
	wsMap := m.sessions[ws.ID]
	for _, lid := range ordered {
		if s, ok := wsMap[lid]; ok && s != nil {
			out = append(out, cloneSession(s))
		}
	}
	return out
}

// GetSession returns a single deep-cloned chat session for workspace ws and layerID.
func (m *Manager) GetSession(ws config.Workspace, layerID string) (Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.ensureWorkspaceChatsLocked(ws)
	lid := strings.TrimSpace(layerID)
	if lid == "" && len(ws.Layers) == 0 {
		lid = defaultSingleLayerID
	}
	s, ok := m.sessions[ws.ID][lid]
	if !ok || s == nil {
		return Session{}, false
	}
	return cloneSession(s), true
}

type pendingLaunch struct {
	wsID            string
	layerID         string
	sessionID       string
	assistantMsgID  string
	repoName        string
	repoPath        string
	readOnly        bool
	providerID      string
	model           string
	effort          string
	resumeSessionID string
	prompt          string
	rawMessage      string
	ctx             context.Context
	cancel          context.CancelFunc
	gen             uint64
	startSnapshot   Session
}

type layerSendInput struct {
	layerID           string
	message           string
	answeredByID      map[string]string
	answeredByNorm    map[string]string
	defaultAnswerText string
}

// SendMessage sends a natural user message to one or more repository chat sessions in
// parallel, persisting immediately, streaming live EventBus updates, and returning the
// updated workspace session snapshots alongside the list of started layer IDs.
func (m *Manager) SendMessage(ws config.Workspace, req SendRequest) ([]Session, []string, error) {
	msgText := strings.TrimSpace(req.Message)
	if msgText == "" {
		return nil, nil, errors.New("Nachricht darf nicht leer sein")
	}
	if m.registry == nil {
		return nil, nil, errors.New("Provider-Registry ist nicht initialisiert")
	}

	m.mu.Lock()
	ordered := m.ensureWorkspaceChatsLocked(ws)
	wsMap := m.sessions[ws.ID]

	targets, err := resolveTargetLayerIDsLocked(ordered, wsMap, req.LayerIDs)
	if err != nil {
		m.mu.Unlock()
		return nil, nil, err
	}

	inputs := make([]layerSendInput, 0, len(targets))
	for _, lid := range targets {
		inputs = append(inputs, layerSendInput{
			layerID:           lid,
			message:           msgText,
			defaultAnswerText: msgText,
		})
	}
	return m.prepareAndLaunchLocked(ws, ordered, inputs, req.Provider, req.Model, req.Effort, req.ResetSession)
}

// AnswerQuestions formats structured answers (or a RawMessage override) for a single repo chat
// layer, marks matching historical questions as answered, clears PendingQuestions, and sends
// the answer into the session (resuming the native CLI session when available).
func (m *Manager) AnswerQuestions(ws config.Workspace, layerID string, req AnswerRequest) (Session, error) {
	if m.registry == nil {
		return Session{}, errors.New("Provider-Registry ist nicht initialisiert")
	}

	m.mu.Lock()
	ordered := m.ensureWorkspaceChatsLocked(ws)
	lid := strings.TrimSpace(layerID)
	if lid == "" && len(ws.Layers) == 0 {
		lid = defaultSingleLayerID
	}
	sess, ok := m.sessions[ws.ID][lid]
	if !ok || sess == nil {
		m.mu.Unlock()
		return Session{}, fmt.Errorf("unbekannter Repo-Chat-Layer: %s", lid)
	}

	formatted := FormatAnswersMessage(sess.PendingQuestions, req)
	if strings.TrimSpace(formatted) == "" {
		m.mu.Unlock()
		return Session{}, errors.New("Antwort darf nicht leer sein")
	}

	input := buildLayerSendInput(lid, formatted, req)
	snaps, _, err := m.prepareAndLaunchLocked(ws, ordered, []layerSendInput{input}, req.Provider, req.Model, req.Effort, false)
	if err != nil {
		return Session{}, err
	}
	for _, s := range snaps {
		if s.LayerID == lid {
			return s, nil
		}
	}
	return Session{}, fmt.Errorf("unbekannter Repo-Chat-Layer: %s", lid)
}

// AnswerBatch answers pending questions across multiple repo chat layers in parallel,
// sending each layer its own formatted answer message and returning all workspace session
// snapshots alongside the list of started layer IDs.
func (m *Manager) AnswerBatch(ws config.Workspace, req BatchAnswerRequest) ([]Session, []string, error) {
	if m.registry == nil {
		return nil, nil, errors.New("Provider-Registry ist nicht initialisiert")
	}
	if len(req.Items) == 0 {
		return nil, nil, errors.New("keine Antworten angegeben")
	}

	m.mu.Lock()
	ordered := m.ensureWorkspaceChatsLocked(ws)
	wsMap := m.sessions[ws.ID]

	inputs := make([]layerSendInput, 0, len(req.Items))
	seen := make(map[string]bool, len(req.Items))

	for _, item := range req.Items {
		lid := strings.TrimSpace(item.LayerID)
		if lid == "" && len(ws.Layers) == 0 {
			lid = defaultSingleLayerID
		}
		if lid == "" {
			m.mu.Unlock()
			return nil, nil, errors.New("layerId darf nicht leer sein")
		}
		if seen[lid] {
			continue
		}
		sess, ok := wsMap[lid]
		if !ok || sess == nil {
			m.mu.Unlock()
			return nil, nil, fmt.Errorf("unbekannter Repo-Chat-Layer: %s", lid)
		}

		subReq := AnswerRequest{
			Answers:    item.Answers,
			RawMessage: item.RawMessage,
		}
		formatted := FormatAnswersMessage(sess.PendingQuestions, subReq)
		if strings.TrimSpace(formatted) == "" {
			continue
		}
		seen[lid] = true
		inputs = append(inputs, buildLayerSendInput(lid, formatted, subReq))
	}

	if len(inputs) == 0 {
		m.mu.Unlock()
		return nil, nil, errors.New("keine gültigen Antworten angegeben")
	}

	return m.prepareAndLaunchLocked(ws, ordered, inputs, req.Provider, req.Model, req.Effort, false)
}

func buildLayerSendInput(layerID, formatted string, req AnswerRequest) layerSendInput {
	in := layerSendInput{
		layerID:           layerID,
		message:           formatted,
		defaultAnswerText: formatted,
	}
	if strings.TrimSpace(req.RawMessage) != "" || len(req.Answers) == 0 {
		return in
	}
	byID := make(map[string]string, len(req.Answers))
	byNorm := make(map[string]string, len(req.Answers))
	for _, ans := range req.Answers {
		ansText := combineAnswerInputText(ans)
		if ansText == "" {
			continue
		}
		if qid := strings.TrimSpace(ans.QuestionID); qid != "" {
			byID[qid] = ansText
		}
		if norm := normalizeQuestionKey(ans.Question); norm != "" {
			byNorm[norm] = ansText
		}
	}
	if len(byID) > 0 || len(byNorm) > 0 {
		in.answeredByID = byID
		in.answeredByNorm = byNorm
	}
	return in
}

func markQuestionsAnsweredOnSession(sess *Session, in layerSendInput) {
	if sess == nil {
		return
	}
	hasPending := len(sess.PendingQuestions) > 0
	hasExplicit := len(in.answeredByID) > 0 || len(in.answeredByNorm) > 0
	if !hasPending && !hasExplicit {
		return
	}

	pendingIDs := make(map[string]bool, len(sess.PendingQuestions))
	pendingNorms := make(map[string]bool, len(sess.PendingQuestions))
	for _, pq := range sess.PendingQuestions {
		if id := strings.TrimSpace(pq.ID); id != "" {
			pendingIDs[id] = true
		}
		if norm := normalizeQuestionKey(pq.Question); norm != "" {
			pendingNorms[norm] = true
		}
	}

	for i := len(sess.Messages) - 1; i >= 0; i-- {
		if sess.Messages[i].Role != "assistant" || len(sess.Messages[i].Questions) == 0 {
			continue
		}
		for qi := range sess.Messages[i].Questions {
			q := &sess.Messages[i].Questions[qi]
			qID := strings.TrimSpace(q.ID)
			qNorm := normalizeQuestionKey(q.Question)

			if hasExplicit {
				if ansText, ok := in.answeredByID[qID]; ok {
					q.Answered = true
					if strings.TrimSpace(ansText) != "" {
						q.AnswerText = ansText
					}
					continue
				}
				if ansText, ok := in.answeredByNorm[qNorm]; ok {
					q.Answered = true
					if strings.TrimSpace(ansText) != "" {
						q.AnswerText = ansText
					}
					continue
				}
			} else if pendingIDs[qID] || pendingNorms[qNorm] || !q.Answered {
				q.Answered = true
				if strings.TrimSpace(q.AnswerText) == "" {
					q.AnswerText = in.defaultAnswerText
				}
			}
		}
		break
	}

	sess.PendingQuestions = nil
}

// prepareAndLaunchLocked validates and starts turns for inputs while m.mu is held,
// releasing m.mu before returning or publishing events.
func (m *Manager) prepareAndLaunchLocked(
	ws config.Workspace,
	ordered []string,
	inputs []layerSendInput,
	rawProvider, rawModel, rawEffort string,
	resetSession bool,
) ([]Session, []string, error) {
	wsMap := m.sessions[ws.ID]
	layerCfgByID := make(map[string]config.LayerConfig, len(ws.Layers))
	for _, l := range ws.Layers {
		layerCfgByID[strings.TrimSpace(l.ID)] = l
	}

	var skippedRunning []string
	var budgetBlocked []string
	var launches []pendingLaunch

	reqProvider := strings.TrimSpace(rawProvider)
	reqModel := strings.TrimSpace(rawModel)
	reqEffort := strings.TrimSpace(rawEffort)
	now := time.Now().UTC()

	type resolvedTarget struct {
		in          layerSendInput
		sess        *Session
		effProvider string
		effModel    string
		effEffort   string
	}
	ready := make([]resolvedTarget, 0, len(inputs))

	for _, in := range inputs {
		sess := wsMap[in.layerID]
		if sess == nil {
			continue
		}
		if sess.Status == StatusRunning {
			skippedRunning = append(skippedRunning, in.layerID)
			continue
		}

		layerCfg, hasLayerCfg := layerCfgByID[in.layerID]
		effProvider, effModel, effEffort := resolveEffectiveAgentConfig(sess, layerCfg, hasLayerCfg, ws.DefaultProvider, reqProvider, reqModel, reqEffort)

		if _, ok := m.registry.Get(effProvider); !ok {
			m.mu.Unlock()
			return nil, nil, fmt.Errorf("unbekannter Provider: %s", effProvider)
		}

		if m.guardian != nil {
			if allowed, budgetSt := m.guardian.AllowRun(effProvider); !allowed {
				reason := strings.TrimSpace(budgetSt.Reason)
				if reason == "" {
					reason = fmt.Sprintf("Budget-Limit für Provider %s erreicht", effProvider)
				}
				budgetBlocked = append(budgetBlocked, fmt.Sprintf("%s: %s", in.layerID, reason))
				continue
			}
		}

		ready = append(ready, resolvedTarget{
			in:          in,
			sess:        sess,
			effProvider: effProvider,
			effModel:    effModel,
			effEffort:   effEffort,
		})
	}

	for _, rt := range ready {
		sess := rt.sess
		lid := rt.in.layerID
		msgText := rt.in.message

		if resetSession {
			sess.Messages = []Message{}
			sess.PendingQuestions = nil
			sess.ProviderSessionID = ""
			sess.LastError = ""
			sess.TotalTokens = 0
			sess.TotalCostUSD = 0
		} else {
			markQuestionsAnsweredOnSession(sess, rt.in)
		}

		// Never reuse a native session ID from a different provider.
		if sess.Provider != "" && !strings.EqualFold(sess.Provider, rt.effProvider) {
			sess.ProviderSessionID = ""
		}

		sess.Provider = rt.effProvider
		sess.Model = rt.effModel
		sess.Effort = rt.effEffort

		resumeID := strings.TrimSpace(sess.ProviderSessionID)
		prompt := buildChatPrompt(msgText, resumeID, sess.Messages)

		userMsg := Message{
			ID:        newID("msg"),
			Role:      "user",
			Content:   msgText,
			CreatedAt: now,
		}
		assistantMsg := Message{
			ID:        newID("msg"),
			Role:      "assistant",
			Content:   "",
			Provider:  rt.effProvider,
			Model:     rt.effModel,
			CreatedAt: now,
		}
		sess.Messages = append(sess.Messages, userMsg, assistantMsg)
		sess.Status = StatusRunning
		sess.ActiveMessageID = assistantMsg.ID
		sess.LastError = ""
		sess.UpdatedAt = now
		sess.ResumeCommand = m.buildResumeCommand(sess.Provider, sess.RepoPath, sess.ProviderSessionID, sess.Model, sess.Effort)

		runKey := makeRunKey(ws.ID, lid)
		ctx, cancel := context.WithCancel(context.Background())
		m.runSeq[runKey]++
		gen := m.runSeq[runKey]
		m.cancels[runKey] = cancel

		launches = append(launches, pendingLaunch{
			wsID:            ws.ID,
			layerID:         lid,
			sessionID:       sess.ID,
			assistantMsgID:  assistantMsg.ID,
			repoName:        sess.RepoName,
			repoPath:        sess.RepoPath,
			readOnly:        sess.ReadOnly,
			providerID:      rt.effProvider,
			model:           rt.effModel,
			effort:          rt.effEffort,
			resumeSessionID: resumeID,
			prompt:          prompt,
			rawMessage:      msgText,
			ctx:             ctx,
			cancel:          cancel,
			gen:             gen,
			startSnapshot:   cloneSession(sess),
		})
	}

	if len(launches) == 0 {
		snaps := m.snapshotOrderedLocked(ws.ID, ordered)
		m.mu.Unlock()
		if len(skippedRunning) > 0 && len(budgetBlocked) == 0 {
			return snaps, nil, fmt.Errorf("ausgewählte Repo-Chats laufen bereits: %s", strings.Join(skippedRunning, ", "))
		}
		if len(budgetBlocked) > 0 {
			return snaps, nil, errors.New(strings.Join(budgetBlocked, "; "))
		}
		return snaps, nil, errors.New("kein Ziel-Repo-Chat zum Starten verfügbar")
	}

	_ = m.saveWorkspaceLocked(ws.ID)
	snaps := m.snapshotOrderedLocked(ws.ID, ordered)
	m.mu.Unlock()

	startedLayers := make([]string, 0, len(launches))
	for _, launch := range launches {
		startedLayers = append(startedLayers, launch.layerID)
		m.publish(bus.Event{
			WorkspaceID: launch.wsID,
			Provider:    launch.providerID,
			AgentName:   "chat:" + launch.layerID,
			Type:        bus.EventChat,
			Message:     launch.rawMessage,
			Data: map[string]any{
				"repoChat":  true,
				"layerId":   launch.layerID,
				"sessionId": launch.sessionID,
				"messageId": launch.assistantMsgID,
				"kind":      "start",
				"session":   launch.startSnapshot,
			},
		})
		m.wg.Add(1)
		go m.executeTurn(launch)
	}

	return snaps, startedLayers, nil
}

// StopChat cancels an active chat turn for (workspaceID, layerID). It returns the
// latest Session snapshot and reports whether an active run was stopped.
func (m *Manager) StopChat(workspaceID, layerID string) (Session, bool) {
	wsID := strings.TrimSpace(workspaceID)
	lid := strings.TrimSpace(layerID)

	m.mu.Lock()
	m.ensureLoadedLocked(wsID)
	sess, ok := m.sessions[wsID][lid]
	if !ok || sess == nil {
		m.mu.Unlock()
		return Session{}, false
	}

	runKey := makeRunKey(wsID, lid)
	cancel, hasCancel := m.cancels[runKey]
	wasRunning := hasCancel || sess.Status == StatusRunning
	if !wasRunning {
		snap := cloneSession(sess)
		m.mu.Unlock()
		return snap, false
	}

	delete(m.cancels, runKey)
	m.runSeq[runKey]++
	prevMsgID := sess.ActiveMessageID
	sess.Status = StatusIdle
	sess.ActiveMessageID = ""
	sess.UpdatedAt = time.Now().UTC()
	if prevMsgID != "" {
		if idx := findMessageIndex(sess.Messages, prevMsgID); idx >= 0 {
			if strings.TrimSpace(sess.Messages[idx].Content) == "" && sess.Messages[idx].Error == "" {
				sess.Messages[idx].Error = "Vom Nutzer gestoppt"
			}
		}
	}
	_ = m.saveWorkspaceLocked(wsID)
	snap := cloneSession(sess)
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	m.publish(bus.Event{
		WorkspaceID: wsID,
		Provider:    snap.Provider,
		AgentName:   "chat:" + lid,
		Type:        bus.EventChat,
		Message:     "Repo-Chat gestoppt",
		Data: map[string]any{
			"repoChat":  true,
			"layerId":   lid,
			"sessionId": snap.ID,
			"messageId": prevMsgID,
			"kind":      "done",
			"stopped":   true,
			"session":   snap,
		},
	})
	return snap, true
}

// StopAll cancels every running repo chat turn in workspaceID and returns the count
// of stopped chats alongside all workspace sessions in deterministic order.
func (m *Manager) StopAll(workspaceID string) (int, []Session) {
	wsID := strings.TrimSpace(workspaceID)

	m.mu.Lock()
	m.ensureLoadedLocked(wsID)
	wsMap := m.sessions[wsID]
	order := m.orderedLayerIDsLocked(wsID)

	type stoppedItem struct {
		layerID   string
		prevMsgID string
		cancel    context.CancelFunc
		snap      Session
	}

	var stopped []stoppedItem
	now := time.Now().UTC()

	for _, lid := range order {
		sess := wsMap[lid]
		if sess == nil {
			continue
		}
		runKey := makeRunKey(wsID, lid)
		cancel, hasCancel := m.cancels[runKey]
		if !hasCancel && sess.Status != StatusRunning {
			continue
		}
		delete(m.cancels, runKey)
		m.runSeq[runKey]++
		prevMsgID := sess.ActiveMessageID
		sess.Status = StatusIdle
		sess.ActiveMessageID = ""
		sess.UpdatedAt = now
		if prevMsgID != "" {
			if idx := findMessageIndex(sess.Messages, prevMsgID); idx >= 0 {
				if strings.TrimSpace(sess.Messages[idx].Content) == "" && sess.Messages[idx].Error == "" {
					sess.Messages[idx].Error = "Vom Nutzer gestoppt"
				}
			}
		}
		stopped = append(stopped, stoppedItem{
			layerID:   lid,
			prevMsgID: prevMsgID,
			cancel:    cancel,
			snap:      cloneSession(sess),
		})
	}

	if len(stopped) > 0 {
		_ = m.saveWorkspaceLocked(wsID)
	}
	snaps := m.snapshotOrderedLocked(wsID, order)
	m.mu.Unlock()

	for _, item := range stopped {
		if item.cancel != nil {
			item.cancel()
		}
		m.publish(bus.Event{
			WorkspaceID: wsID,
			Provider:    item.snap.Provider,
			AgentName:   "chat:" + item.layerID,
			Type:        bus.EventChat,
			Message:     "Repo-Chat gestoppt",
			Data: map[string]any{
				"repoChat":  true,
				"layerId":   item.layerID,
				"sessionId": item.snap.ID,
				"messageId": item.prevMsgID,
				"kind":      "done",
				"stopped":   true,
				"session":   item.snap,
			},
		})
	}

	return len(stopped), snaps
}

// ResetChat stops any active turn on layerID, clears chat history, provider session ID,
// errors, and accumulated token/cost totals, refreshes ResumeCommand, persists to disk,
// and emits a `kind: "reset"` EventBus update.
func (m *Manager) ResetChat(ws config.Workspace, layerID string) (Session, error) {
	m.mu.Lock()
	m.ensureWorkspaceChatsLocked(ws)
	lid := strings.TrimSpace(layerID)
	if lid == "" && len(ws.Layers) == 0 {
		lid = defaultSingleLayerID
	}
	sess, ok := m.sessions[ws.ID][lid]
	if !ok || sess == nil {
		m.mu.Unlock()
		return Session{}, fmt.Errorf("unbekannter Repo-Chat-Layer: %s", lid)
	}

	runKey := makeRunKey(ws.ID, lid)
	cancel := m.cancels[runKey]
	delete(m.cancels, runKey)
	m.runSeq[runKey]++

	sess.Messages = []Message{}
	sess.PendingQuestions = nil
	sess.ProviderSessionID = ""
	sess.Status = StatusIdle
	sess.ActiveMessageID = ""
	sess.LastError = ""
	sess.TotalTokens = 0
	sess.TotalCostUSD = 0
	sess.UpdatedAt = time.Now().UTC()
	sess.ResumeCommand = m.buildResumeCommand(sess.Provider, sess.RepoPath, "", sess.Model, sess.Effort)

	_ = m.saveWorkspaceLocked(ws.ID)
	snap := cloneSession(sess)
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	m.publish(bus.Event{
		WorkspaceID: ws.ID,
		Provider:    snap.Provider,
		AgentName:   "chat:" + lid,
		Type:        bus.EventChat,
		Message:     "Repo-Chat zurückgesetzt",
		Data: map[string]any{
			"repoChat":  true,
			"layerId":   lid,
			"sessionId": snap.ID,
			"kind":      "reset",
			"session":   snap,
		},
	})

	return snap, nil
}

func (m *Manager) executeTurn(launch pendingLaunch) {
	defer m.wg.Done()
	defer launch.cancel()

	startedAt := time.Now().UTC()
	runKey := makeRunKey(launch.wsID, launch.layerID)

	prov, ok := m.registry.Get(launch.providerID)
	if !ok || prov == nil {
		m.finishTurn(launch, runKey, startedAt, 0, 0, "", fmt.Sprintf("unbekannter Provider: %s", launch.providerID))
		return
	}

	runReq := providers.RunRequest{
		WorkspaceID:   launch.wsID,
		WorkspacePath: launch.repoPath,
		Prompt:        launch.prompt,
		AgentName:     "chat:" + launch.layerID,
		Mode:          "chat",
		Model:         launch.model,
		Effort:        launch.effort,
		ReadOnly:      launch.readOnly,
		SessionID:     launch.resumeSessionID,
	}
	if strings.EqualFold(launch.providerID, "antigravity") {
		runReq.ExtraArgs = []string{"--output-format", "stream-json"}
	}

	var (
		stderrBuf        strings.Builder
		streamErrMsg     string
		capturedModel    = launch.model
		aggregateUsage   *providers.UsageHint
		sumUsage         providers.UsageHint
		hasSumUsage      bool
		streamedAnyText  bool
		deltaCount       int
		lastDeltaPublish time.Time
	)

	handleLine := func(line providers.ParsedLine) {
		if launch.ctx.Err() != nil {
			return
		}

		// Capture model hint if reported in stream metadata.
		if line.Data != nil {
			if mStr := stringFromAny(line.Data["model"]); mStr != "" {
				capturedModel = mStr
			}
		}

		// Capture native provider session / conversation / thread ID.
		if sid := extractSessionID(line); sid != "" {
			m.mu.Lock()
			if m.runSeq[runKey] == launch.gen {
				if sess := m.sessions[launch.wsID][launch.layerID]; sess != nil && sess.ProviderSessionID != sid {
					sess.ProviderSessionID = sid
					sess.ResumeCommand = m.buildResumeCommand(sess.Provider, sess.RepoPath, sid, sess.Model, sess.Effort)
					sess.UpdatedAt = time.Now().UTC()
				}
			}
			m.mu.Unlock()
		}

		// Extract structured clarifying questions from native tool call data (e.g. AskUserQuestion / ask_question).
		if toolQs := ExtractQuestionsFromToolData(line.Data); len(toolQs) > 0 {
			m.mu.Lock()
			var qSnap Session
			var mergedQs []ChatQuestion
			qChanged := false
			if m.runSeq[runKey] == launch.gen {
				if sess := m.sessions[launch.wsID][launch.layerID]; sess != nil {
					if idx := findMessageIndex(sess.Messages, launch.assistantMsgID); idx >= 0 {
						merged, changed := mergeQuestions(sess.Messages[idx].Questions, toolQs)
						if changed {
							sess.Messages[idx].Questions = merged
							sess.PendingQuestions = collectUnansweredQuestions(merged)
							sess.UpdatedAt = time.Now().UTC()
							mergedQs = cloneQuestions(merged)
							qSnap = cloneSession(sess)
							qChanged = true
						}
					}
				}
			}
			m.mu.Unlock()

			if qChanged {
				m.publish(bus.Event{
					WorkspaceID: launch.wsID,
					Provider:    launch.providerID,
					AgentName:   "chat:" + launch.layerID,
					Type:        bus.EventChat,
					Message:     fmt.Sprintf("%d Rückfrage(n) erkannt", len(mergedQs)),
					Data: map[string]any{
						"repoChat":  true,
						"layerId":   launch.layerID,
						"sessionId": launch.sessionID,
						"messageId": launch.assistantMsgID,
						"kind":      "questions",
						"questions": mergedQs,
						"session":   qSnap,
					},
				})
			}
		}

		// Track token & cost usage (reconciling per-turn/per-step deltas against aggregate totals).
		if line.Usage != nil {
			u := *line.Usage
			if u.Model != "" {
				capturedModel = u.Model
			}
			if u.IsAggregate {
				aggregateUsage = &u
			} else {
				hasSumUsage = true
				sumUsage.InputTokens += u.InputTokens
				sumUsage.OutputTokens += u.OutputTokens
				sumUsage.CacheReadTokens += u.CacheReadTokens
				sumUsage.CacheWriteTokens += u.CacheWriteTokens
				sumUsage.CostUSD += u.CostUSD
				if sumUsage.Model == "" {
					sumUsage.Model = u.Model
				}
				if sumUsage.Source == "" {
					sumUsage.Source = u.Source
				}
			}
		} else if parsedRec, ok := telemetry.ParseUsageLine(launch.wsID, launch.providerID, line.Raw); ok && parsedRec != nil {
			u := providers.UsageHint{
				InputTokens:      parsedRec.InputTokens,
				OutputTokens:     parsedRec.OutputTokens,
				CacheReadTokens:  parsedRec.CacheReadTokens,
				CacheWriteTokens: parsedRec.CacheWriteTokens,
				CostUSD:          parsedRec.CostUSD,
				Model:            parsedRec.Model,
				Source:           parsedRec.Source,
			}
			hasSumUsage = true
			sumUsage.InputTokens += u.InputTokens
			sumUsage.OutputTokens += u.OutputTokens
			sumUsage.CacheReadTokens += u.CacheReadTokens
			sumUsage.CacheWriteTokens += u.CacheWriteTokens
			sumUsage.CostUSD += u.CostUSD
			if sumUsage.Model == "" {
				sumUsage.Model = u.Model
			}
			if sumUsage.Source == "" {
				sumUsage.Source = u.Source
			}
		}

		switch line.EventType {
		case bus.EventStderr:
			if trimmed := strings.TrimSpace(line.Message); trimmed != "" {
				if stderrBuf.Len() > 0 {
					stderrBuf.WriteByte('\n')
				}
				stderrBuf.WriteString(trimmed)
			}
			// Antigravity stream-json ERROR result frames emit EventStderr with resultEvent=true.
			if line.Data != nil && boolFromAny(line.Data["resultEvent"]) {
				if errText := stringFromAny(line.Data["error"]); errText != "" {
					streamErrMsg = errText
				} else if trimmed := strings.TrimSpace(line.Message); trimmed != "" {
					streamErrMsg = trimmed
				}
			}

		case bus.EventError:
			if trimmed := strings.TrimSpace(line.Message); trimmed != "" {
				streamErrMsg = trimmed
			}

		case bus.EventToolCall:
			tc := buildToolCallFromLine(line)
			m.mu.Lock()
			if m.runSeq[runKey] != launch.gen {
				m.mu.Unlock()
				return
			}
			sess := m.sessions[launch.wsID][launch.layerID]
			if sess == nil {
				m.mu.Unlock()
				return
			}
			if idx := findMessageIndex(sess.Messages, launch.assistantMsgID); idx >= 0 {
				tcs := sess.Messages[idx].ToolCalls
				if n := len(tcs); n > 0 && tcs[n-1].Name == tc.Name && tcs[n-1].Detail == tc.Detail && tc.Status != "" && tcs[n-1].Status != tc.Status {
					tcs[n-1].Status = tc.Status
					tcs[n-1].Timestamp = tc.Timestamp
					sess.Messages[idx].ToolCalls = tcs
				} else {
					sess.Messages[idx].ToolCalls = append(tcs, tc)
				}
			}
			sess.UpdatedAt = time.Now().UTC()
			snap := cloneSession(sess)
			m.mu.Unlock()

			m.publish(bus.Event{
				WorkspaceID: launch.wsID,
				Provider:    launch.providerID,
				AgentName:   "chat:" + launch.layerID,
				Type:        bus.EventChat,
				Message:     "Tool: " + tc.Name,
				Data: map[string]any{
					"repoChat":  true,
					"layerId":   launch.layerID,
					"sessionId": launch.sessionID,
					"messageId": launch.assistantMsgID,
					"kind":      "tool",
					"toolCall":  tc,
					"session":   snap,
				},
			})

		case bus.EventStdout, bus.EventChat, bus.EventHandoff:
			isResultEvent := line.EventType == bus.EventHandoff ||
				(line.Data != nil && (boolFromAny(line.Data["resultEvent"]) || strings.EqualFold(stringFromAny(line.Data["type"]), "result")))
			isDelta := line.Data != nil && boolFromAny(line.Data["delta"])

			chunk := line.Message
			if isResultEvent {
				if chunk == "" && line.Data != nil {
					chunk = stringFromAny(line.Data["finalResponse"])
				}
				if isSyntheticResultSummary(line, chunk) {
					return
				}
			} else if isIgnoredStatusEnvelope(line, chunk) {
				return
			}

			if chunk == "" {
				return
			}

			m.mu.Lock()
			if m.runSeq[runKey] != launch.gen {
				m.mu.Unlock()
				return
			}
			sess := m.sessions[launch.wsID][launch.layerID]
			if sess == nil {
				m.mu.Unlock()
				return
			}
			idx := findMessageIndex(sess.Messages, launch.assistantMsgID)
			if idx < 0 {
				m.mu.Unlock()
				return
			}
			existing := sess.Messages[idx].Content
			if isResultEvent && strings.TrimSpace(existing) != "" {
				// Avoid duplicating final text when deltas already streamed.
				m.mu.Unlock()
				return
			}
			if isDelta {
				sess.Messages[idx].Content = existing + chunk
			} else if existing == "" {
				sess.Messages[idx].Content = chunk
			} else if strings.HasSuffix(existing, "\n") {
				sess.Messages[idx].Content = existing + chunk
			} else {
				sess.Messages[idx].Content = existing + "\n" + chunk
			}
			streamedAnyText = true
			currentContent := sess.Messages[idx].Content
			currentProvSessID := sess.ProviderSessionID
			currentResumeCmd := sess.ResumeCommand
			sess.UpdatedAt = time.Now().UTC()
			m.mu.Unlock()

			deltaCount++
			now := time.Now()
			shouldPublish := deltaCount <= deltaThrottleAfter || now.Sub(lastDeltaPublish) >= deltaThrottleInterval
			if shouldPublish {
				lastDeltaPublish = now
				m.publish(bus.Event{
					WorkspaceID: launch.wsID,
					Provider:    launch.providerID,
					AgentName:   "chat:" + launch.layerID,
					Type:        bus.EventChat,
					Message:     chunk,
					Data: map[string]any{
						"repoChat":          true,
						"layerId":           launch.layerID,
						"sessionId":         launch.sessionID,
						"messageId":         launch.assistantMsgID,
						"kind":              "delta",
						"delta":             chunk,
						"content":           currentContent,
						"providerSessionId": currentProvSessID,
						"resumeCommand":     currentResumeCmd,
					},
				})
			}
		}
	}

	runErr := prov.Run(launch.ctx, runReq, handleLine)

	// Automatic compatibility fallback for older Antigravity CLI binaries that do not
	// yet support `--output-format stream-json`.
	if runErr != nil &&
		strings.EqualFold(launch.providerID, "antigravity") &&
		len(runReq.ExtraArgs) > 0 &&
		launch.ctx.Err() == nil &&
		!streamedAnyText &&
		isUnknownFlagError(runErr, stderrBuf.String()) {
		stderrBuf.Reset()
		streamErrMsg = ""
		aggregateUsage = nil
		sumUsage = providers.UsageHint{}
		hasSumUsage = false
		deltaCount = 0
		lastDeltaPublish = time.Time{}

		retryReq := runReq
		retryReq.ExtraArgs = nil
		runErr = prov.Run(launch.ctx, retryReq, handleLine)
	}

	// Reconcile final usage & record with telemetry tracker if configured.
	var finalHint *providers.UsageHint
	if aggregateUsage != nil {
		u := *aggregateUsage
		if u.InputTokens == 0 && u.OutputTokens == 0 && u.CacheReadTokens == 0 && u.CacheWriteTokens == 0 && hasSumUsage {
			u.InputTokens = sumUsage.InputTokens
			u.OutputTokens = sumUsage.OutputTokens
			u.CacheReadTokens = sumUsage.CacheReadTokens
			u.CacheWriteTokens = sumUsage.CacheWriteTokens
		}
		if u.Model == "" {
			u.Model = capturedModel
		}
		finalHint = &u
	} else if hasSumUsage {
		u := sumUsage
		if u.Model == "" {
			u.Model = capturedModel
		}
		finalHint = &u
	}

	var turnTokens int64
	var turnCost float64
	usageMeta := telemetry.UsageMeta{
		Model:       capturedModel,
		Purpose:     "chat",
		AgentName:   "chat:" + launch.layerID,
		LayerID:     launch.layerID,
		TaskSummary: launch.rawMessage,
		JobID:       launch.assistantMsgID,
	}

	if finalHint != nil {
		if m.tracker != nil {
			rec := m.tracker.RecordFromHintWithMeta(launch.wsID, launch.providerID, finalHint, usageMeta)
			turnTokens = rec.TotalTokens
			turnCost = rec.CostUSD
		} else {
			turnTokens = finalHint.InputTokens + finalHint.OutputTokens + finalHint.CacheReadTokens + finalHint.CacheWriteTokens
			turnCost = finalHint.CostUSD
			if turnCost == 0 && turnTokens > 0 {
				turnCost = telemetry.EstimateCostUSDForModel(
					launch.providerID,
					firstNonEmpty(finalHint.Model, capturedModel),
					finalHint.InputTokens,
					finalHint.OutputTokens,
					finalHint.CacheReadTokens,
					finalHint.CacheWriteTokens,
				)
			}
		}
	} else if m.tracker != nil && streamedAnyText {
		m.mu.Lock()
		var outText string
		if sess := m.sessions[launch.wsID][launch.layerID]; sess != nil {
			if idx := findMessageIndex(sess.Messages, launch.assistantMsgID); idx >= 0 {
				outText = sess.Messages[idx].Content
			}
		}
		m.mu.Unlock()
		if outText != "" {
			fb := telemetry.EstimateFallbackWithMeta(launch.wsID, launch.providerID, launch.prompt, outText, usageMeta)
			rec := m.tracker.Record(fb)
			turnTokens = rec.TotalTokens
			turnCost = rec.CostUSD
		}
	}

	errText := ""
	if runErr != nil {
		errText = formatRunError(runErr, streamErrMsg, stderrBuf.String())
	} else if streamErrMsg != "" && !streamedAnyText {
		errText = streamErrMsg
	}

	m.finishTurn(launch, runKey, startedAt, turnTokens, turnCost, capturedModel, errText)
}

func (m *Manager) finishTurn(
	launch pendingLaunch,
	runKey string,
	startedAt time.Time,
	turnTokens int64,
	turnCost float64,
	capturedModel string,
	errText string,
) {
	finishedAt := time.Now().UTC()
	durationSec := math.Round(finishedAt.Sub(startedAt).Seconds()*100) / 100

	m.mu.Lock()
	if m.runSeq[runKey] != launch.gen {
		// Session was already stopped or reset by the user; do not overwrite state.
		m.mu.Unlock()
		return
	}
	delete(m.cancels, runKey)

	sess := m.sessions[launch.wsID][launch.layerID]
	if sess == nil {
		m.mu.Unlock()
		return
	}

	var finalContent string
	if idx := findMessageIndex(sess.Messages, launch.assistantMsgID); idx >= 0 {
		sess.Messages[idx].DurationSec = durationSec
		sess.Messages[idx].Tokens = turnTokens
		sess.Messages[idx].CostUSD = roundUSD(turnCost)
		if sess.Messages[idx].Model == "" && capturedModel != "" {
			sess.Messages[idx].Model = capturedModel
		}
		if errText != "" {
			sess.Messages[idx].Error = errText
		} else {
			if len(sess.Messages[idx].Questions) == 0 && strings.TrimSpace(sess.Messages[idx].Content) != "" {
				if mdQs := ExtractQuestionsFromMarkdown(sess.Messages[idx].Content); len(mdQs) > 0 {
					sess.Messages[idx].Questions = mdQs
				}
			}
			sess.PendingQuestions = collectUnansweredQuestions(sess.Messages[idx].Questions)
		}
		finalContent = sess.Messages[idx].Content
	}

	sess.TotalTokens += turnTokens
	sess.TotalCostUSD = roundUSD(sess.TotalCostUSD + turnCost)
	sess.ActiveMessageID = ""
	sess.UpdatedAt = finishedAt
	sess.ResumeCommand = m.buildResumeCommand(sess.Provider, sess.RepoPath, sess.ProviderSessionID, sess.Model, sess.Effort)

	kind := "done"
	evMessage := finalContent
	if errText != "" {
		sess.Status = StatusError
		sess.LastError = errText
		kind = "error"
		evMessage = errText
	} else {
		sess.Status = StatusIdle
		sess.LastError = ""
	}

	_ = m.saveWorkspaceLocked(launch.wsID)
	snap := cloneSession(sess)
	m.mu.Unlock()

	data := map[string]any{
		"repoChat":          true,
		"layerId":           launch.layerID,
		"sessionId":         launch.sessionID,
		"messageId":         launch.assistantMsgID,
		"kind":              kind,
		"providerSessionId": snap.ProviderSessionID,
		"resumeCommand":     snap.ResumeCommand,
		"session":           snap,
	}
	if len(snap.PendingQuestions) > 0 {
		data["questions"] = snap.PendingQuestions
	}
	if errText != "" {
		data["error"] = errText
	}

	m.publish(bus.Event{
		WorkspaceID: launch.wsID,
		Provider:    launch.providerID,
		AgentName:   "chat:" + launch.layerID,
		Type:        bus.EventChat,
		Message:     evMessage,
		Data:        data,
	})
}

func (m *Manager) ensureWorkspaceChatsLocked(ws config.Workspace) []string {
	m.ensureLoadedLocked(ws.ID)
	wsMap := m.sessions[ws.ID]
	if wsMap == nil {
		wsMap = make(map[string]*Session)
		m.sessions[ws.ID] = wsMap
	}

	now := time.Now().UTC()
	changed := false
	ordered := make([]string, 0, max(1, len(ws.Layers)))

	if len(ws.Layers) > 0 {
		for _, l := range ws.Layers {
			lid := strings.TrimSpace(l.ID)
			if lid == "" {
				continue
			}
			ordered = append(ordered, lid)

			repoName := strings.TrimSpace(l.Name)
			if repoName == "" {
				repoName = lid
			}
			repoPath := resolveLayerChatPath(ws, l)
			role := strings.TrimSpace(l.Role)
			if role == "" {
				role = "repo"
			}
			readOnly := isReadOnlyLayer(l)
			defProvider := firstNonEmpty(l.Provider, ws.DefaultProvider, defaultFallbackProvID)
			defModel := strings.TrimSpace(l.Model)
			defEffort := strings.TrimSpace(l.Effort)

			existing, ok := wsMap[lid]
			if !ok || existing == nil {
				s := &Session{
					ID:          newID("rchat"),
					WorkspaceID: ws.ID,
					LayerID:     lid,
					RepoName:    repoName,
					RepoPath:    repoPath,
					Role:        role,
					ReadOnly:    readOnly,
					Provider:    defProvider,
					Model:       defModel,
					Effort:      defEffort,
					Status:      StatusIdle,
					Messages:    []Message{},
					CreatedAt:   now,
					UpdatedAt:   now,
				}
				s.ResumeCommand = m.buildResumeCommand(s.Provider, s.RepoPath, s.ProviderSessionID, s.Model, s.Effort)
				wsMap[lid] = s
				changed = true
				continue
			}

			if syncSessionMetadata(existing, repoName, repoPath, role, readOnly, defProvider, defModel, defEffort, m) {
				existing.UpdatedAt = now
				changed = true
			}
		}
	} else {
		lid := defaultSingleLayerID
		ordered = append(ordered, lid)

		repoName := strings.TrimSpace(ws.Name)
		if repoName == "" && strings.TrimSpace(ws.Path) != "" {
			repoName = filepath.Base(ws.Path)
		}
		if repoName == "" {
			repoName = "Workspace"
		}
		repoPath := strings.TrimSpace(ws.Path)
		defProvider := firstNonEmpty(ws.DefaultProvider, defaultFallbackProvID)

		existing, ok := wsMap[lid]
		if !ok || existing == nil {
			s := &Session{
				ID:          newID("rchat"),
				WorkspaceID: ws.ID,
				LayerID:     lid,
				RepoName:    repoName,
				RepoPath:    repoPath,
				Role:        defaultSingleLayerRole,
				ReadOnly:    false,
				Provider:    defProvider,
				Status:      StatusIdle,
				Messages:    []Message{},
				CreatedAt:   now,
				UpdatedAt:   now,
			}
			s.ResumeCommand = m.buildResumeCommand(s.Provider, s.RepoPath, s.ProviderSessionID, s.Model, s.Effort)
			wsMap[lid] = s
			changed = true
		} else if syncSessionMetadata(existing, repoName, repoPath, defaultSingleLayerRole, false, defProvider, "", "", m) {
			existing.UpdatedAt = now
			changed = true
		}
	}

	m.layerOrder[ws.ID] = append([]string(nil), ordered...)
	if changed {
		_ = m.saveWorkspaceLocked(ws.ID)
	}
	return ordered
}

func syncSessionMetadata(
	s *Session,
	repoName, repoPath, role string,
	readOnly bool,
	defProvider, defModel, defEffort string,
	m *Manager,
) bool {
	changed := false
	if s.RepoName != repoName {
		s.RepoName = repoName
		changed = true
	}
	if s.RepoPath != repoPath {
		s.RepoPath = repoPath
		changed = true
	}
	if s.Role != role {
		s.Role = role
		changed = true
	}
	if s.ReadOnly != readOnly {
		s.ReadOnly = readOnly
		changed = true
	}
	if s.Messages == nil {
		s.Messages = []Message{}
		changed = true
	}
	if s.Status == "" {
		s.Status = StatusIdle
		changed = true
	}
	// Propagate config defaults while the session has no active conversation yet.
	isFresh := len(s.Messages) == 0 && strings.TrimSpace(s.ProviderSessionID) == ""
	if s.Provider == "" || (isFresh && s.Provider != defProvider) {
		s.Provider = defProvider
		changed = true
	}
	if isFresh && defModel != "" && s.Model != defModel {
		s.Model = defModel
		changed = true
	}
	if isFresh && defEffort != "" && s.Effort != defEffort {
		s.Effort = defEffort
		changed = true
	}
	resume := m.buildResumeCommand(s.Provider, s.RepoPath, s.ProviderSessionID, s.Model, s.Effort)
	if s.ResumeCommand != resume {
		s.ResumeCommand = resume
		changed = true
	}
	return changed
}

func (m *Manager) ensureLoadedLocked(workspaceID string) {
	if m.loaded[workspaceID] {
		return
	}
	m.loaded[workspaceID] = true
	if m.sessions[workspaceID] == nil {
		m.sessions[workspaceID] = make(map[string]*Session)
	}
	if m.dataDir == "" {
		return
	}

	path := m.storeFilePath(workspaceID)
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}

	var loadedSessions []*Session
	var wrapper workspaceStoreFile
	if err := json.Unmarshal(raw, &wrapper); err == nil && wrapper.Sessions != nil {
		loadedSessions = wrapper.Sessions
	} else {
		var rawList []*Session
		if err := json.Unmarshal(raw, &rawList); err == nil {
			loadedSessions = rawList
		}
	}

	order := make([]string, 0, len(loadedSessions))
	needsSave := false
	for _, s := range loadedSessions {
		if s == nil {
			continue
		}
		lid := strings.TrimSpace(s.LayerID)
		if lid == "" {
			continue
		}
		s.LayerID = lid
		if s.WorkspaceID == "" {
			s.WorkspaceID = workspaceID
		}
		if s.ID == "" {
			s.ID = newID("rchat")
		}
		if s.Messages == nil {
			s.Messages = []Message{}
		}
		for mi := range s.Messages {
			if len(s.Messages[mi].Questions) > 0 {
				s.Messages[mi].Questions = cloneQuestions(s.Messages[mi].Questions)
			}
		}
		if len(s.PendingQuestions) > 0 {
			s.PendingQuestions = cloneQuestions(s.PendingQuestions)
		}
		// Normalize stale RUNNING status left behind by a prior crash/restart.
		if s.Status == StatusRunning || s.Status == "" {
			if s.Status == StatusRunning {
				needsSave = true
			}
			s.Status = StatusIdle
			s.ActiveMessageID = ""
		}
		s.ResumeCommand = m.buildResumeCommand(s.Provider, s.RepoPath, s.ProviderSessionID, s.Model, s.Effort)
		m.sessions[workspaceID][lid] = s
		order = append(order, lid)
	}
	if len(order) > 0 && len(m.layerOrder[workspaceID]) == 0 {
		m.layerOrder[workspaceID] = order
	}
	if needsSave {
		_ = m.saveWorkspaceLocked(workspaceID)
	}
}

func (m *Manager) saveWorkspaceLocked(workspaceID string) error {
	if m.dataDir == "" {
		return nil
	}
	wsMap := m.sessions[workspaceID]
	order := m.orderedLayerIDsLocked(workspaceID)

	list := make([]*Session, 0, len(order))
	for _, lid := range order {
		if s, ok := wsMap[lid]; ok && s != nil {
			cp := cloneSession(s)
			list = append(list, &cp)
		}
	}

	payload := workspaceStoreFile{
		WorkspaceID: workspaceID,
		UpdatedAt:   time.Now().UTC(),
		Sessions:    list,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(m.storeFilePath(workspaceID), raw)
}

func (m *Manager) storeFilePath(workspaceID string) string {
	return filepath.Join(m.dataDir, "repochats", sanitizeID(workspaceID)+".json")
}

func (m *Manager) orderedLayerIDsLocked(workspaceID string) []string {
	wsMap := m.sessions[workspaceID]
	if len(wsMap) == 0 {
		return []string{}
	}
	seen := make(map[string]bool, len(wsMap))
	out := make([]string, 0, len(wsMap))
	for _, lid := range m.layerOrder[workspaceID] {
		if _, ok := wsMap[lid]; ok && !seen[lid] {
			seen[lid] = true
			out = append(out, lid)
		}
	}
	var extras []string
	for lid := range wsMap {
		if !seen[lid] {
			extras = append(extras, lid)
		}
	}
	sort.Strings(extras)
	return append(out, extras...)
}

func (m *Manager) snapshotOrderedLocked(workspaceID string, order []string) []Session {
	wsMap := m.sessions[workspaceID]
	out := make([]Session, 0, len(order))
	for _, lid := range order {
		if s, ok := wsMap[lid]; ok && s != nil {
			out = append(out, cloneSession(s))
		}
	}
	return out
}

func (m *Manager) publish(ev bus.Event) {
	if m == nil || m.bus == nil {
		return
	}
	m.bus.Publish(ev)
}

func resolveTargetLayerIDsLocked(ordered []string, wsMap map[string]*Session, requested []string) ([]string, error) {
	if len(requested) > 0 {
		seen := make(map[string]bool, len(requested))
		targets := make([]string, 0, len(requested))
		for _, raw := range requested {
			lid := strings.TrimSpace(raw)
			if lid == "" || seen[lid] {
				continue
			}
			if _, ok := wsMap[lid]; !ok {
				return nil, fmt.Errorf("unbekannter Repo-Chat-Layer: %s", lid)
			}
			seen[lid] = true
			targets = append(targets, lid)
		}
		if len(targets) > 0 {
			return targets, nil
		}
	}

	// Default: all non-read-only repository layers (excluding read-only hub/orchestrator),
	// falling back to all layers if every layer is read-only or there is only one layer.
	writable := make([]string, 0, len(ordered))
	for _, lid := range ordered {
		if s := wsMap[lid]; s != nil && !s.ReadOnly {
			writable = append(writable, lid)
		}
	}
	if len(writable) > 0 {
		return writable, nil
	}
	return append([]string(nil), ordered...), nil
}

func resolveEffectiveAgentConfig(
	sess *Session,
	layerCfg config.LayerConfig,
	hasLayerCfg bool,
	wsDefaultProvider string,
	reqProvider, reqModel, reqEffort string,
) (providerID, model, effort string) {
	layerProvider := ""
	layerModel := ""
	layerEffort := ""
	if hasLayerCfg {
		layerProvider = strings.TrimSpace(layerCfg.Provider)
		layerModel = strings.TrimSpace(layerCfg.Model)
		layerEffort = strings.TrimSpace(layerCfg.Effort)
	}

	// Priority: explicit request override > active session provider > layer config > workspace default > claude-code
	providerID = firstNonEmpty(reqProvider, sess.Provider, layerProvider, wsDefaultProvider, defaultFallbackProvID)
	providerChanged := sess.Provider != "" && !strings.EqualFold(sess.Provider, providerID)

	if reqModel != "" {
		model = reqModel
	} else if !providerChanged && strings.TrimSpace(sess.Model) != "" {
		model = strings.TrimSpace(sess.Model)
	} else if layerModel != "" && (layerProvider == "" || strings.EqualFold(layerProvider, providerID)) {
		model = layerModel
	}

	if reqEffort != "" {
		effort = reqEffort
	} else if !providerChanged && strings.TrimSpace(sess.Effort) != "" {
		effort = strings.TrimSpace(sess.Effort)
	} else if layerEffort != "" {
		effort = layerEffort
	}

	return providerID, model, effort
}

func buildChatPrompt(userMessage, resumeSessionID string, priorMessages []Message) string {
	// Native CLI resume or fresh turn 1: send ONLY the clean user message with zero wrapper bloat.
	if strings.TrimSpace(resumeSessionID) != "" {
		return userMessage
	}

	completed := make([]Message, 0, len(priorMessages))
	for _, m := range priorMessages {
		if strings.TrimSpace(m.Content) == "" {
			continue
		}
		completed = append(completed, m)
	}
	if len(completed) == 0 {
		return userMessage
	}
	if len(completed) > maxRecapMessages {
		completed = completed[len(completed)-maxRecapMessages:]
	}

	var sb strings.Builder
	sb.WriteString("Bisheriger Gesprächsverlauf:\n")
	for _, m := range completed {
		label := "User"
		switch strings.ToLower(strings.TrimSpace(m.Role)) {
		case "assistant":
			label = "Assistant"
		case "system":
			label = "System"
		}
		sb.WriteString(label)
		sb.WriteString(": ")
		sb.WriteString(truncateRunes(strings.TrimSpace(m.Content), maxRecapMessageRunes))
		sb.WriteString("\n\n")
	}
	sb.WriteString("Aktuelle Nachricht:\n")
	sb.WriteString(userMessage)
	return sb.String()
}

func isReadOnlyLayer(l config.LayerConfig) bool {
	if strings.EqualFold(strings.TrimSpace(l.Access), "read-only") {
		return true
	}
	return isOrchestratorRole(l.Role)
}

func isOrchestratorRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "orchestrator", "master", "controller", "hub":
		return true
	default:
		return false
	}
}

func resolveLayerChatPath(ws config.Workspace, l config.LayerConfig) string {
	trimmed := strings.TrimSpace(l.Path)
	if isOrchestratorRole(l.Role) && (trimmed == "" || trimmed == ".") {
		if common := resolveCommonParentDir(ws); common != "" {
			return common
		}
	}
	if trimmed == "" {
		return strings.TrimSpace(ws.Path)
	}
	return config.ResolveLayerPath(ws.Path, trimmed, l.Role)
}

func resolveCommonParentDir(ws config.Workspace) string {
	var dirs []string
	for _, l := range ws.Layers {
		if isOrchestratorRole(l.Role) {
			continue
		}
		raw := strings.TrimSpace(l.Path)
		if raw == "" {
			continue
		}
		d := config.ResolveLayerPath(ws.Path, raw, l.Role)
		if d == "" {
			continue
		}
		if abs, err := filepath.Abs(d); err == nil {
			d = filepath.Clean(abs)
		}
		dirs = append(dirs, d)
	}
	if len(dirs) < 2 {
		return ""
	}
	parent := filepath.Dir(dirs[0])
	for _, d := range dirs[1:] {
		for parent != "" && parent != filepath.Dir(parent) {
			if d == parent || strings.HasPrefix(d, parent+string(filepath.Separator)) {
				break
			}
			parent = filepath.Dir(parent)
		}
	}
	parent = filepath.Clean(parent)
	if parent == "" || parent == "." || parent == string(filepath.Separator) || parent == filepath.Dir(parent) || config.IsProtectedPath(parent) {
		return ""
	}
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return ""
	}
	return parent
}

func extractSessionID(line providers.ParsedLine) string {
	if len(line.Data) == 0 {
		return ""
	}
	return extractSessionIDFromMap(line.Data)
}

func extractSessionIDFromMap(m map[string]any) string {
	if len(m) == 0 {
		return ""
	}
	for _, key := range []string{"sessionId", "session_id", "conversationId", "conversation_id", "threadId", "thread_id"} {
		if s := stringFromAny(m[key]); s != "" {
			return s
		}
	}
	for _, nestedKey := range []string{"init", "step_update", "result", "session", "data"} {
		if sub, ok := m[nestedKey].(map[string]any); ok {
			if s := extractSessionIDFromMap(sub); s != "" {
				return s
			}
		}
	}
	return ""
}

func buildToolCallFromLine(line providers.ParsedLine) ToolCall {
	name := strings.TrimSpace(line.ToolName)
	if name == "" && line.Data != nil {
		name = firstNonEmpty(
			stringFromAny(line.Data["toolName"]),
			stringFromAny(line.Data["tool_name"]),
			stringFromAny(line.Data["tool"]),
			stringFromAny(line.Data["name"]),
		)
	}
	if name == "" {
		name = "tool"
	}

	detail := ""
	if line.Data != nil {
		detail = firstNonEmpty(
			stringFromAny(line.Data["detail"]),
			stringFromAny(line.Data["command"]),
			stringFromAny(line.Data["path"]),
		)
		if detail == "" {
			if errStr := stringFromAny(line.Data["toolError"]); errStr != "" {
				detail = errStr
			}
		}
	}
	if detail == "" {
		msg := strings.TrimSpace(line.Message)
		prefix := "Tool call: " + name
		if msg != "" && msg != prefix {
			detail = strings.TrimSpace(strings.TrimPrefix(msg, "Tool call:"))
		}
	}
	detail = truncateRunes(detail, maxToolDetailRunes)

	status := ""
	if line.Data != nil {
		status = firstNonEmpty(
			stringFromAny(line.Data["status"]),
			stringFromAny(line.Data["state"]),
		)
	}
	if status == "" {
		status = "running"
	}

	return ToolCall{
		Name:      name,
		Detail:    detail,
		Status:    status,
		Timestamp: time.Now().UTC(),
	}
}

func isUnknownFlagError(runErr error, stderr string) bool {
	combined := strings.ToLower(strings.TrimSpace(stderr))
	if runErr != nil {
		if combined != "" {
			combined += "\n"
		}
		combined += strings.ToLower(runErr.Error())
	}
	if combined == "" {
		return false
	}
	for _, needle := range []string{
		"unknown flag",
		"flag provided but not defined",
		"unrecognized option",
		"unknown option",
		"unexpected argument '--output-format'",
		"invalid option: --output-format",
	} {
		if strings.Contains(combined, needle) {
			return true
		}
	}
	if strings.Contains(combined, "--output-format") &&
		(strings.Contains(combined, "unknown") || strings.Contains(combined, "unrecognized") || strings.Contains(combined, "invalid") || strings.Contains(combined, "unexpected")) {
		return true
	}
	return false
}

func isSyntheticResultSummary(line providers.ParsedLine, chunk string) bool {
	if !strings.HasPrefix(chunk, "Run completed (") {
		return false
	}
	if line.Data == nil {
		return false
	}
	rawResult := stringFromAny(line.Data["result"])
	return rawResult == ""
}

func isIgnoredStatusEnvelope(line providers.ParsedLine, chunk string) bool {
	if line.EventType != bus.EventStdout || line.Data == nil {
		return false
	}
	trimmed := strings.TrimSpace(chunk)
	if !strings.HasPrefix(trimmed, "{") || trimmed != strings.TrimSpace(line.Raw) {
		return false
	}
	t := strings.ToLower(stringFromAny(line.Data["type"]))
	switch t {
	case "init", "system", "thread.started", "turn.started", "ping", "heartbeat":
		return true
	default:
		return false
	}
}

func formatRunError(runErr error, streamErrMsg, stderr string) string {
	if strings.TrimSpace(streamErrMsg) != "" {
		return strings.TrimSpace(streamErrMsg)
	}
	trimmedStderr := strings.TrimSpace(stderr)
	if trimmedStderr != "" {
		lines := strings.Split(trimmedStderr, "\n")
		if len(lines) > 4 {
			lines = lines[len(lines)-4:]
		}
		tail := strings.TrimSpace(strings.Join(lines, "\n"))
		if tail != "" {
			return fmt.Sprintf("%v: %s", runErr, truncateRunes(tail, 500))
		}
	}
	return runErr.Error()
}

func findMessageIndex(msgs []Message, id string) int {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].ID == id {
			return i
		}
	}
	return -1
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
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
		return err
	}
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func makeRunKey(workspaceID, layerID string) string {
	return workspaceID + ":" + layerID
}

func sanitizeID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "workspace"
	}
	var sb strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	return sb.String()
}

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func stringFromAny(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func boolFromAny(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || s == "" {
		return s
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

func roundUSD(v float64) float64 {
	return math.Round(v*100000) / 100000
}
