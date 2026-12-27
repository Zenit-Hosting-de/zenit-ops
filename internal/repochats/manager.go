package repochats

import (
	"context"
	"errors"
	"fmt"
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
