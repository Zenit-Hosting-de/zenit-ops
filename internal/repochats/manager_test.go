package repochats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

type fakeProvider struct {
	id     string
	name   string
	binary string
	runFn  func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error
}

func (f *fakeProvider) ID() string     { return f.id }
func (f *fakeProvider) Name() string   { return f.name }
func (f *fakeProvider) Binary() string { return f.binary }
func (f *fakeProvider) Discover(_ context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: f.id, Name: f.name, Binary: f.binary, Found: true}
}
func (f *fakeProvider) BuildCommand(_ context.Context, _ providers.RunRequest) (*exec.Cmd, error) {
	return nil, errors.New("not used in fakeProvider")
}
func (f *fakeProvider) ParseStreamLine(line string, _ bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventStdout, Message: line, Raw: line}
}
func (f *fakeProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	if f.runFn != nil {
		return f.runFn(ctx, req, onLine)
	}
	return nil
}

func makeMultiRepoWorkspace(t *testing.T) (string, config.Workspace) {
	t.Helper()
	root := t.TempDir()
	backendDir := filepath.Join(root, "backend")
	frontendDir := filepath.Join(root, "frontend")
	daemonDir := filepath.Join(root, "nodedaemon")
	uiDir := filepath.Join(root, "zenit-ui")
	for _, d := range []string{backendDir, frontendDir, daemonDir, uiDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("MkdirAll %s: %v", d, err)
		}
	}

	ws := config.Workspace{
		ID:              "ws-acme-platform",
		Name:            "Acme Platform",
		Path:            backendDir,
		DefaultProvider: "claude-code",
		Layers: []config.LayerConfig{
			{
				ID:       "steuerer",
				Name:     "Hub Orchestrator (Steuerer)",
				Role:     "orchestrator",
				Access:   "read-only",
				Path:     "",
				Provider: "claude-code",
				Model:    "claude-opus-4-6",
				Effort:   "high",
			},
			{
				ID:       "backend",
				Name:     "Backend",
				Role:     "backend",
				Path:     backendDir,
				Provider: "claude-code",
				Model:    "claude-sonnet-4-6",
				Effort:   "high",
			},
			{
				ID:       "frontend",
				Name:     "Frontend",
				Role:     "frontend",
				Path:     frontendDir,
				Provider: "claude-code",
				Model:    "claude-sonnet-4-6",
			},
			{
				ID:       "daemon",
				Name:     "Service Daemon",
				Role:     "daemon",
				Path:     daemonDir,
				Provider: "claude-code",
			},
			{
				ID:       "zenit-ui",
				Name:     "Zenit UI",
				Role:     "ui-lib",
				Path:     uiDir,
				Provider: "claude-code",
			},
		},
	}
	return root, ws
}

func waitForAllIdle(t *testing.T, mgr *Manager, ws config.Workspace, timeout time.Duration) []Session {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		sessions := mgr.EnsureWorkspaceChats(ws)
		running := false
		for _, s := range sessions {
			if s.Status == StatusRunning {
				running = true
				break
			}
		}
		if !running {
			return sessions
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for all repo chats to leave RUNNING state")
	return nil
}

func TestEnsureWorkspaceChats_MultiRepoAndSingleRepo(t *testing.T) {
	dataDir := t.TempDir()
	root, ws := makeMultiRepoWorkspace(t)
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	mgr := NewManager(dataDir, reg, nil, nil, nil)

	sessions := mgr.EnsureWorkspaceChats(ws)
	if len(sessions) != 5 {
		t.Fatalf("expected 5 sessions (steuerer + 4 repos), got %d", len(sessions))
	}

	wantOrder := []string{"steuerer", "backend", "frontend", "daemon", "zenit-ui"}
	for i, wantID := range wantOrder {
		if sessions[i].LayerID != wantID {
			t.Fatalf("session[%d]: expected layerId %q, got %q", i, wantID, sessions[i].LayerID)
		}
		if sessions[i].Status != StatusIdle {
			t.Fatalf("session[%d]: expected IDLE, got %q", i, sessions[i].Status)
		}
		if sessions[i].Messages == nil {
			t.Fatalf("session[%d]: expected non-nil empty Messages slice", i)
		}
	}

	if !sessions[0].ReadOnly {
		t.Fatalf("expected steuerer hub session to be ReadOnly")
	}
	if filepath.Clean(sessions[0].RepoPath) != filepath.Clean(root) {
		t.Fatalf("expected steuerer RepoPath to resolve to common parent %q, got %q", root, sessions[0].RepoPath)
	}
	for i := 1; i < len(sessions); i++ {
		if sessions[i].ReadOnly {
			t.Fatalf("expected concrete repo %s not to be ReadOnly", sessions[i].LayerID)
		}
	}
	if !strings.Contains(sessions[1].ResumeCommand, "claude --model claude-sonnet-4-6") {
		t.Fatalf("unexpected backend resumeCommand: %q", sessions[1].ResumeCommand)
	}

	// Verify snapshots are deep-cloned (caller mutation does not leak into manager state).
	sessions[1].RepoName = "MUTATED"
	again := mgr.EnsureWorkspaceChats(ws)
	if again[1].RepoName != "Backend" {
		t.Fatalf("expected deep clone protection, got mutated RepoName %q", again[1].RepoName)
	}

	// Single-repo workspace (no Layers configured) creates a single "main" session.
	singleDir := t.TempDir()
	singleWS := config.Workspace{
		ID:              "ws-single",
		Name:            "SingleRepo",
		Path:            singleDir,
		DefaultProvider: "codex",
	}
	singleSessions := mgr.EnsureWorkspaceChats(singleWS)
	if len(singleSessions) != 1 {
		t.Fatalf("expected 1 session for single-repo workspace, got %d", len(singleSessions))
	}
	if singleSessions[0].LayerID != "main" || singleSessions[0].Role != "workspace" || singleSessions[0].RepoName != "SingleRepo" {
		t.Fatalf("unexpected single-repo session: %+v", singleSessions[0])
	}
	if singleSessions[0].Provider != "codex" {
		t.Fatalf("expected default provider codex, got %q", singleSessions[0].Provider)
	}
	if !strings.Contains(singleSessions[0].ResumeCommand, "&& codex") {
		t.Fatalf("unexpected single-repo resumeCommand: %q", singleSessions[0].ResumeCommand)
	}
}

func TestSendMessage_ParallelBroadcast4ReposPersistenceAndEvents(t *testing.T) {
	dataDir := t.TempDir()
	_, ws := makeMultiRepoWorkspace(t)
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatalf("NewTracker: %v", err)
	}

	subCh, unsub := evBus.Subscribe(ws.ID)
	defer unsub()

	// Barrier verifies all 4 writable repos execute concurrently in parallel!
	var inFlight atomic.Int32
	allFourEntered := make(chan struct{})
	var barrierOnce sync.Once

	var reqMu sync.Mutex
	capturedReqs := make(map[string]providers.RunRequest)

	fakeClaude := &fakeProvider{
		id:     "claude-code",
		name:   "Claude Code",
		binary: "claude",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			layerID := strings.TrimPrefix(req.AgentName, "chat:")
			reqMu.Lock()
			capturedReqs[layerID] = req
			reqMu.Unlock()

			if inFlight.Add(1) == 4 {
				barrierOnce.Do(func() { close(allFourEntered) })
			}
			select {
			case <-allFourEntered:
			case <-time.After(3 * time.Second):
				return errors.New("parallel barrier timed out: repos did not run in parallel")
			case <-ctx.Done():
				return ctx.Err()
			}

			sessID := "claude-sess-" + layerID
			onLine(providers.ParsedLine{
				EventType: bus.EventTask,
				Message:   "init",
				Data:      map[string]any{"sessionId": sessID, "model": "claude-sonnet-4-6"},
			})
			onLine(providers.ParsedLine{
				EventType: bus.EventToolCall,
				ToolName:  "Read",
				Message:   "Tool call: Read",
				Data:      map[string]any{"detail": "go.mod", "status": "completed", "sessionId": sessID},
			})
			onLine(providers.ParsedLine{
				EventType: bus.EventStdout,
				Message:   "Geprüft in ",
				Data:      map[string]any{"delta": true, "sessionId": sessID},
			})
			onLine(providers.ParsedLine{
				EventType: bus.EventStdout,
				Message:   layerID + ": alles grün.",
				Data:      map[string]any{"delta": true, "sessionId": sessID},
			})
			// Final result event carrying duplicate text + aggregate usage must NOT duplicate text.
			onLine(providers.ParsedLine{
				EventType: bus.EventStdout,
				Message:   "Geprüft in " + layerID + ": alles grün.",
				Usage: &providers.UsageHint{
					InputTokens:  120,
					OutputTokens: 80,
					CostUSD:      0.012,
					Model:        "claude-sonnet-4-6",
					Source:       "stream-json",
					IsAggregate:  true,
				},
				Data: map[string]any{"resultEvent": true, "sessionId": sessID},
			})
			return nil
		},
	}

	reg := providers.NewRegistry(config.CustomProviderConfig{})
	reg.Register(fakeClaude)
	mgr := NewManager(dataDir, reg, evBus, tracker, nil)

	const userMsg = "Prüfe bitte die API-Verträge"
	initialSessions, startedLayers, err := mgr.SendMessage(ws, SendRequest{Message: userMsg})
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if len(initialSessions) != 5 {
		t.Fatalf("expected 5 sessions returned, got %d", len(initialSessions))
	}
	if len(startedLayers) != 4 {
		t.Fatalf("expected 4 non-read-only repos started by default, got %v", startedLayers)
	}
	for _, lid := range startedLayers {
		if lid == "steuerer" {
			t.Fatalf("read-only steuerer hub should not be auto-targeted in default broadcast")
		}
	}

	mgr.Wait()

	finalSessions := mgr.EnsureWorkspaceChats(ws)
	byLayer := make(map[string]Session, len(finalSessions))
	for _, s := range finalSessions {
		byLayer[s.LayerID] = s
	}

	for _, lid := range []string{"backend", "frontend", "daemon", "zenit-ui"} {
		reqMu.Lock()
		gotReq := capturedReqs[lid]
		reqMu.Unlock()
		if gotReq.Prompt != userMsg {
			t.Fatalf("%s: expected exact clean prompt %q, got %q", lid, userMsg, gotReq.Prompt)
		}
		if gotReq.SessionID != "" {
			t.Fatalf("%s: expected empty SessionID on turn 1, got %q", lid, gotReq.SessionID)
		}

		s := byLayer[lid]
		if s.Status != StatusIdle {
			t.Fatalf("%s: expected IDLE after completion, got %q (lastErr=%q)", lid, s.Status, s.LastError)
		}
		wantSID := "claude-sess-" + lid
		if s.ProviderSessionID != wantSID {
			t.Fatalf("%s: expected providerSessionId %q, got %q", lid, wantSID, s.ProviderSessionID)
		}
		if !strings.Contains(s.ResumeCommand, "claude --resume "+wantSID) {
			t.Fatalf("%s: expected ResumeCommand with --resume %s, got %q", lid, wantSID, s.ResumeCommand)
		}
		if len(s.Messages) != 2 {
			t.Fatalf("%s: expected 2 messages (user+assistant), got %d", lid, len(s.Messages))
		}
		wantContent := "Geprüft in " + lid + ": alles grün."
		if s.Messages[1].Content != wantContent {
			t.Fatalf("%s: expected non-duplicated delta content %q, got %q", lid, wantContent, s.Messages[1].Content)
		}
		if len(s.Messages[1].ToolCalls) != 1 || s.Messages[1].ToolCalls[0].Name != "Read" {
			t.Fatalf("%s: expected 1 Read tool call, got %+v", lid, s.Messages[1].ToolCalls)
		}
		if s.TotalTokens != 200 || s.Messages[1].Tokens != 200 {
			t.Fatalf("%s: expected 200 tokens, got session=%d msg=%d", lid, s.TotalTokens, s.Messages[1].Tokens)
		}
		if s.TotalCostUSD < 0.011 || s.TotalCostUSD > 0.013 {
			t.Fatalf("%s: expected ~0.012 cost, got %f", lid, s.TotalCostUSD)
		}
	}

	// Verify EventBus delivered start, tool, delta, and done events tagged with repoChat=true.
	kindsByLayer := make(map[string]map[string]bool)
	drainDeadline := time.After(500 * time.Millisecond)
drainLoop:
	for {
		select {
		case ev := <-subCh:
			if ev.Type != bus.EventChat {
				continue
			}
			if rc, _ := ev.Data["repoChat"].(bool); !rc {
				continue
			}
			lid, _ := ev.Data["layerId"].(string)
			kind, _ := ev.Data["kind"].(string)
			if kindsByLayer[lid] == nil {
				kindsByLayer[lid] = make(map[string]bool)
			}
			kindsByLayer[lid][kind] = true
		case <-drainDeadline:
			break drainLoop
		}
	}
	for _, lid := range []string{"backend", "frontend", "daemon", "zenit-ui"} {
		for _, wantKind := range []string{"start", "tool", "delta", "done"} {
			if !kindsByLayer[lid][wantKind] {
				t.Fatalf("%s: missing EventBus repoChat kind %q (got %+v)", lid, wantKind, kindsByLayer[lid])
			}
		}
	}

	// Verify atomic persistence file exists with 0600 permissions and survives Manager reload.
	persistedPath := filepath.Join(dataDir, "repochats", sanitizeID(ws.ID)+".json")
	info, err := os.Stat(persistedPath)
	if err != nil {
		t.Fatalf("expected persisted file %s: %v", persistedPath, err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected file mode 0600, got %o", perm)
	}

	// Simulate a prior crash leaving "backend" in stale RUNNING state on disk.
	raw, err := os.ReadFile(persistedPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var disk workspaceStoreFile
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatalf("Unmarshal persisted file: %v", err)
	}
	for _, s := range disk.Sessions {
		if s.LayerID == "backend" {
			s.Status = StatusRunning
			s.ActiveMessageID = "stale-msg"
		}
	}
	mutRaw, _ := json.MarshalIndent(disk, "", "  ")
	if err := os.WriteFile(persistedPath, mutRaw, 0o600); err != nil {
		t.Fatalf("WriteFile stale running state: %v", err)
	}

	reloaded := NewManager(dataDir, reg, evBus, tracker, nil)
	restored := reloaded.EnsureWorkspaceChats(ws)
	var backendRestored Session
	for _, s := range restored {
		if s.LayerID == "backend" {
			backendRestored = s
		}
	}
	if backendRestored.Status != StatusIdle {
		t.Fatalf("expected stale RUNNING normalized to IDLE on reload, got %q", backendRestored.Status)
	}
	if backendRestored.ActiveMessageID != "" {
		t.Fatalf("expected stale ActiveMessageID cleared on reload, got %q", backendRestored.ActiveMessageID)
	}
	if backendRestored.ProviderSessionID != "claude-sess-backend" {
		t.Fatalf("expected persisted providerSessionId restored, got %q", backendRestored.ProviderSessionID)
	}
	if len(backendRestored.Messages) != 2 {
		t.Fatalf("expected 2 persisted messages restored, got %d", len(backendRestored.Messages))
	}
}

func TestSendMessage_FollowUpTurn2NativeResumeAndProviderSwitch(t *testing.T) {
	dataDir := t.TempDir()
	_, ws := makeMultiRepoWorkspace(t)

	var mu sync.Mutex
	var claudeReqs []providers.RunRequest
	var codexReqs []providers.RunRequest

	reg := providers.NewRegistry(config.CustomProviderConfig{})
	reg.Register(&fakeProvider{
		id:     "claude-code",
		name:   "Claude Code",
		binary: "claude",
		runFn: func(_ context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			mu.Lock()
			claudeReqs = append(claudeReqs, req)
			callNum := len(claudeReqs)
			mu.Unlock()
			onLine(providers.ParsedLine{
				EventType: bus.EventStdout,
				Message:   fmt.Sprintf("Claude Antwort %d", callNum),
				Data:      map[string]any{"sessionId": "claude-native-42"},
			})
			return nil
		},
	})
	reg.Register(&fakeProvider{
		id:     "codex",
		name:   "Codex CLI",
		binary: "codex",
		runFn: func(_ context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			mu.Lock()
			codexReqs = append(codexReqs, req)
			mu.Unlock()
			onLine(providers.ParsedLine{
				EventType: bus.EventStdout,
				Message:   "Codex Antwort nach Wechsel",
				Data:      map[string]any{"sessionId": "codex-thread-99"},
			})
			return nil
		},
	})

	mgr := NewManager(dataDir, reg, nil, nil, nil)

	// Turn 1 on backend
	if _, _, err := mgr.SendMessage(ws, SendRequest{
		LayerIDs: []string{"backend"},
		Message:  "Analysiere das Auth-Paket",
	}); err != nil {
		t.Fatalf("turn 1: %v", err)
	}
	mgr.Wait()

	// Turn 2 on backend -> MUST pass native SessionID and ONLY the clean follow-up prompt!
	const followUp = "Schreibe jetzt noch einen Unit-Test dafür"
	if _, _, err := mgr.SendMessage(ws, SendRequest{
		LayerIDs: []string{"backend"},
		Message:  followUp,
	}); err != nil {
		t.Fatalf("turn 2: %v", err)
	}
	mgr.Wait()

	mu.Lock()
	if len(claudeReqs) != 2 {
		mu.Unlock()
		t.Fatalf("expected 2 claude requests, got %d", len(claudeReqs))
	}
	turn2Req := claudeReqs[1]
	mu.Unlock()

	if turn2Req.SessionID != "claude-native-42" {
		t.Fatalf("expected turn 2 SessionID=%q, got %q", "claude-native-42", turn2Req.SessionID)
	}
	if turn2Req.Prompt != followUp {
		t.Fatalf("expected turn 2 Prompt to be ONLY clean follow-up %q, got %q", followUp, turn2Req.Prompt)
	}

	// Turn 3 switches provider from claude-code -> codex:
	// MUST NOT pass Claude session ID or Claude model, and MUST include concise recap!
	if _, _, err := mgr.SendMessage(ws, SendRequest{
		LayerIDs: []string{"backend"},
		Provider: "codex",
		Message:  "Prüfe das Ergebnis mit Codex",
	}); err != nil {
		t.Fatalf("turn 3: %v", err)
	}
	mgr.Wait()

	mu.Lock()
	if len(codexReqs) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 codex request, got %d", len(codexReqs))
	}
	switchReq := codexReqs[0]
	mu.Unlock()

	if switchReq.SessionID != "" {
		t.Fatalf("expected stale Claude SessionID cleared on provider switch, got %q", switchReq.SessionID)
	}
	if switchReq.Model != "" {
		t.Fatalf("expected incompatible Claude model cleared on provider switch, got %q", switchReq.Model)
	}
	if !strings.Contains(switchReq.Prompt, "Analysiere das Auth-Paket") ||
		!strings.Contains(switchReq.Prompt, "Claude Antwort 2") ||
		!strings.Contains(switchReq.Prompt, "Prüfe das Ergebnis mit Codex") {
		t.Fatalf("expected provider-switch recap in prompt, got:\n%s", switchReq.Prompt)
	}

	sess, ok := mgr.GetSession(ws, "backend")
	if !ok {
		t.Fatalf("expected backend session")
	}
	if sess.Provider != "codex" || sess.ProviderSessionID != "codex-thread-99" {
		t.Fatalf("expected updated codex session state, got provider=%q sid=%q", sess.Provider, sess.ProviderSessionID)
	}
	if !strings.Contains(sess.ResumeCommand, "codex resume codex-thread-99") {
		t.Fatalf("expected codex resume command, got %q", sess.ResumeCommand)
	}
}

func TestSendMessage_FallbackRecapWhenProviderHasNoSessionID(t *testing.T) {
	dataDir := t.TempDir()
	singleDir := t.TempDir()
	ws := config.Workspace{
		ID:              "ws-custom-recap",
		Name:            "CustomRepo",
		Path:            singleDir,
		DefaultProvider: "custom",
	}

	var mu sync.Mutex
	var prompts []string

	reg := providers.NewRegistry(config.CustomProviderConfig{Label: "MyCLI", Command: "mycli"})
	reg.Register(&fakeProvider{
		id:     "custom",
		name:   "MyCLI",
		binary: "mycli",
		runFn: func(_ context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			mu.Lock()
			prompts = append(prompts, req.Prompt)
			turn := len(prompts)
			mu.Unlock()
			// Deliberately emit NO sessionId!
			onLine(providers.ParsedLine{
				EventType: bus.EventStdout,
				Message:   fmt.Sprintf("Reply #%d", turn),
			})
			return nil
		},
	})

	mgr := NewManager(dataDir, reg, nil, nil, nil)

	// Send 6 turns (12 messages total -> turn 6 has 10 prior messages, recap should keep only last 8!).
	for i := 1; i <= 6; i++ {
		if _, _, err := mgr.SendMessage(ws, SendRequest{
			Message: fmt.Sprintf("Turn %d question", i),
		}); err != nil {
			t.Fatalf("turn %d: %v", i, err)
		}
		mgr.Wait()
	}

	mu.Lock()
	defer mu.Unlock()
	if len(prompts) != 6 {
		t.Fatalf("expected 6 prompts, got %d", len(prompts))
	}
	// Turn 1: clean message without any wrapper.
	if prompts[0] != "Turn 1 question" {
		t.Fatalf("turn 1 should be pure message, got %q", prompts[0])
	}
	// Turn 2: includes Turn 1 user + assistant recap.
	if !strings.Contains(prompts[1], "Turn 1 question") || !strings.Contains(prompts[1], "Reply #1") || !strings.Contains(prompts[1], "Turn 2 question") {
		t.Fatalf("turn 2 missing recap: %q", prompts[1])
	}
	// Turn 6: 10 prior messages exist, so only last 8 (Turns 2..5) are in the recap; Turn 1 is trimmed!
	if strings.Contains(prompts[5], "Turn 1 question") {
		t.Fatalf("turn 6 recap should cap at last 8 prior messages (excluding Turn 1), got:\n%s", prompts[5])
	}
	if !strings.Contains(prompts[5], "Turn 2 question") || !strings.Contains(prompts[5], "Reply #5") || !strings.Contains(prompts[5], "Turn 6 question") {
		t.Fatalf("turn 6 recap missing expected recent history, got:\n%s", prompts[5])
	}
}

func TestSendMessage_AntigravityStreamJSONAndLegacyRetry(t *testing.T) {
	dataDir := t.TempDir()
	singleDir := t.TempDir()
	ws := config.Workspace{
		ID:              "ws-agy-retry",
		Name:            "AgyRepo",
		Path:            singleDir,
		DefaultProvider: "antigravity",
	}

	var mu sync.Mutex
	var recordedExtraArgs [][]string

	reg := providers.NewRegistry(config.CustomProviderConfig{})
	reg.Register(&fakeProvider{
		id:     "antigravity",
		name:   "Antigravity",
		binary: "agy",
		runFn: func(_ context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			mu.Lock()
			recordedExtraArgs = append(recordedExtraArgs, append([]string(nil), req.ExtraArgs...))
			attempt := len(recordedExtraArgs)
			mu.Unlock()

			if attempt == 1 {
				onLine(providers.ParsedLine{
					EventType: bus.EventStderr,
					Message:   "Error: flag provided but not defined: -output-format",
				})
				return errors.New("antigravity exited with code 2")
			}
			onLine(providers.ParsedLine{
				EventType: bus.EventStdout,
				Message:   "Fallback-Antwort von älterem agy",
				Data:      map[string]any{"conversation_id": "conv-legacy-7"},
			})
			return nil
		},
	})

	mgr := NewManager(dataDir, reg, nil, nil, nil)
	if _, _, err := mgr.SendMessage(ws, SendRequest{Message: "Hallo agy"}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	mgr.Wait()

	mu.Lock()
	if len(recordedExtraArgs) != 2 {
		mu.Unlock()
		t.Fatalf("expected 2 attempts (stream-json + fallback retry), got %d", len(recordedExtraArgs))
	}
	firstArgs := strings.Join(recordedExtraArgs[0], " ")
	secondArgs := strings.Join(recordedExtraArgs[1], " ")
	mu.Unlock()

	if firstArgs != "--output-format stream-json" {
		t.Fatalf("expected first attempt ExtraArgs '--output-format stream-json', got %q", firstArgs)
	}
	if secondArgs != "" {
		t.Fatalf("expected retry attempt without ExtraArgs, got %q", secondArgs)
	}

	sess, ok := mgr.GetSession(ws, "main")
	if !ok {
		t.Fatalf("expected main session")
	}
	if sess.Status != StatusIdle {
		t.Fatalf("expected IDLE after successful retry, got %q (err=%q)", sess.Status, sess.LastError)
	}
	if sess.Messages[1].Content != "Fallback-Antwort von älterem agy" {
		t.Fatalf("unexpected assistant content: %q", sess.Messages[1].Content)
	}
	if sess.ProviderSessionID != "conv-legacy-7" {
		t.Fatalf("expected captured conversation_id conv-legacy-7, got %q", sess.ProviderSessionID)
	}
}

func TestStopChat_StopAll_ResetChat_And_AlreadyRunningGuard(t *testing.T) {
	dataDir := t.TempDir()
	_, ws := makeMultiRepoWorkspace(t)
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	subCh, unsub := evBus.Subscribe(ws.ID)
	defer unsub()

	startedCh := make(chan string, 4)

	reg := providers.NewRegistry(config.CustomProviderConfig{})
	reg.Register(&fakeProvider{
		id:     "claude-code",
		name:   "Claude Code",
		binary: "claude",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			lid := strings.TrimPrefix(req.AgentName, "chat:")
			onLine(providers.ParsedLine{
				EventType: bus.EventStdout,
				Message:   "Teilantwort " + lid,
				Data:      map[string]any{"delta": true, "sessionId": "sid-" + lid},
			})
			startedCh <- lid
			<-ctx.Done()
			return ctx.Err()
		},
	})

	mgr := NewManager(dataDir, reg, evBus, nil, nil)

	// Start backend + frontend in parallel.
	_, started, err := mgr.SendMessage(ws, SendRequest{
		LayerIDs: []string{"backend", "frontend"},
		Message:  "Lange Analyse starten",
	})
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if len(started) != 2 {
		t.Fatalf("expected 2 started layers, got %v", started)
	}
	<-startedCh
	<-startedCh

	// Sending again to already-running backend MUST fail with descriptive error.
	if _, _, err := mgr.SendMessage(ws, SendRequest{
		LayerIDs: []string{"backend"},
		Message:  "Noch eine Nachricht",
	}); err == nil {
		t.Fatalf("expected error when sending to already-running repo chat")
	}

	// StopChat on backend stops ONLY backend.
	stoppedSess, wasStopped := mgr.StopChat(ws.ID, "backend")
	if !wasStopped {
		t.Fatalf("expected StopChat(backend) to report stopped=true")
	}
	if stoppedSess.Status != StatusIdle {
		t.Fatalf("expected backend IDLE after StopChat, got %q", stoppedSess.Status)
	}
	// Second StopChat on already-idle backend reports false cleanly.
	if _, secondStop := mgr.StopChat(ws.ID, "backend"); secondStop {
		t.Fatalf("expected second StopChat(backend) to report stopped=false")
	}
	// Frontend must still be RUNNING.
	if fe, _ := mgr.GetSession(ws, "frontend"); fe.Status != StatusRunning {
		t.Fatalf("expected frontend to remain RUNNING, got %q", fe.Status)
	}

	// StopAll cancels remaining running chats (frontend).
	stoppedCount, allSessions := mgr.StopAll(ws.ID)
	if stoppedCount != 1 {
		t.Fatalf("expected StopAll to stop 1 remaining chat, got %d", stoppedCount)
	}
	if len(allSessions) != 5 {
		t.Fatalf("expected 5 sessions from StopAll, got %d", len(allSessions))
	}
	mgr.Wait()

	// Start daemon, then ResetChat while running -> cancels and clears everything cleanly.
	if _, _, err := mgr.SendMessage(ws, SendRequest{
		LayerIDs: []string{"daemon"},
		Message:  "Start daemon session",
	}); err != nil {
		t.Fatalf("SendMessage daemon: %v", err)
	}
	<-startedCh

	resetSess, err := mgr.ResetChat(ws, "daemon")
	if err != nil {
		t.Fatalf("ResetChat: %v", err)
	}
	mgr.Wait()
	if resetSess.Status != StatusIdle || len(resetSess.Messages) != 0 || resetSess.ProviderSessionID != "" || resetSess.TotalTokens != 0 {
		t.Fatalf("expected clean reset session, got %+v", resetSess)
	}
	if strings.Contains(resetSess.ResumeCommand, "--resume") {
		t.Fatalf("expected --resume stripped after reset, got %q", resetSess.ResumeCommand)
	}

	// Verify reset event was emitted on EventBus.
	sawReset := false
	timeout := time.After(400 * time.Millisecond)
	for !sawReset {
		select {
		case ev := <-subCh:
			if ev.Type == bus.EventChat && ev.Data["kind"] == "reset" && ev.Data["layerId"] == "daemon" {
				sawReset = true
			}
		case <-timeout:
			t.Fatalf("timed out waiting for repoChat reset event on bus")
		}
	}

	// Verify everything is idle.
	_ = waitForAllIdle(t, mgr, ws, time.Second)
}

func TestSendMessage_RespectsBudgetGuardian(t *testing.T) {
	dataDir := t.TempDir()
	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := store.SetBudget("claude-code", config.BudgetLimit{
		DailyTokenLimit: 100,
		AutoPauseAt95:   true,
	}); err != nil {
		t.Fatalf("SetBudget: %v", err)
	}
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		t.Fatalf("NewTracker: %v", err)
	}
	tracker.Record(telemetry.UsageRecord{
		WorkspaceID: "ws-budget",
		Provider:    "claude-code",
		InputTokens: 100,
		TotalTokens: 100,
	})
	guardian := telemetry.NewGuardian(tracker, store)

	reg := providers.NewRegistry(config.CustomProviderConfig{})
	reg.Register(&fakeProvider{id: "claude-code", name: "Claude Code", binary: "claude"})
	mgr := NewManager(dataDir, reg, nil, tracker, guardian)

	ws := config.Workspace{
		ID:              "ws-budget",
		Name:            "BudgetRepo",
		Path:            t.TempDir(),
		DefaultProvider: "claude-code",
	}
	_, _, err = mgr.SendMessage(ws, SendRequest{Message: "Sollte geblockt werden"})
	if err == nil {
		t.Fatalf("expected budget guardian to block SendMessage when limit is reached")
	}
}

func TestBuildResumeCommand_AllProviders(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		path     string
		sid      string
		model    string
		want     string
	}{
		{
			name:     "claude with session and model",
			provider: "claude-code",
			path:     "/home/dev/backend",
			sid:      "sess-abc-123",
			model:    "claude-sonnet-4-6",
			want:     "cd '/home/dev/backend' && claude --resume sess-abc-123 --model claude-sonnet-4-6",
		},
		{
			name:     "claude without session",
			provider: "claude-code",
			path:     "/home/dev/backend",
			want:     "cd '/home/dev/backend' && claude",
		},
		{
			name:     "antigravity with conversation and model",
			provider: "antigravity",
			path:     "/home/dev/frontend",
			sid:      "conv-xyz-789",
			model:    "gemini-4-neon",
			want:     "cd '/home/dev/frontend' && agy --conversation conv-xyz-789 --model gemini-4-neon",
		},
		{
			name:     "antigravity without conversation",
			provider: "antigravity",
			path:     "/home/dev/frontend",
			want:     "cd '/home/dev/frontend' && agy",
		},
		{
			name:     "codex with session and model",
			provider: "codex",
			path:     "/home/dev/daemon",
			sid:      "thread-42",
			model:    "gpt-5.3-codex",
			want:     "cd '/home/dev/daemon' && codex resume thread-42 --model gpt-5.3-codex",
		},
		{
			name:     "codex without session",
			provider: "codex",
			path:     "/home/dev/daemon",
			want:     "cd '/home/dev/daemon' && codex",
		},
		{
			name:     "gemini-cli with session and model",
			provider: "gemini-cli",
			path:     "/home/dev/zenit-ui",
			sid:      "gem-101",
			model:    "gemini-2.5-pro",
			want:     "cd '/home/dev/zenit-ui' && gemini --resume gem-101 --model gemini-2.5-pro",
		},
		{
			name:     "gemini-cli without session",
			provider: "gemini-cli",
			path:     "/home/dev/zenit-ui",
			want:     "cd '/home/dev/zenit-ui' && gemini",
		},
		{
			name:     "path with single quote escaped safely",
			provider: "claude-code",
			path:     "/home/o'reilly/my repo",
			sid:      "s1",
			want:     `cd '/home/o'\''reilly/my repo' && claude --resume s1`,
		},
		{
			name:     "custom fallback binary",
			provider: "aider",
			path:     "/home/dev/app",
			want:     "cd '/home/dev/app' && aider",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildResumeCommand(tc.provider, tc.path, tc.sid, tc.model, "high")
			if got != tc.want {
				t.Fatalf("BuildResumeCommand(%q, %q, %q, %q):\ngot:  %s\nwant: %s", tc.provider, tc.path, tc.sid, tc.model, got, tc.want)
			}
		})
	}
}

func TestOpenInTerminal_MockedAndHeadlessFallback(t *testing.T) {
	dataDir := t.TempDir()
	_, ws := makeMultiRepoWorkspace(t)

	reg := providers.NewRegistry(config.CustomProviderConfig{})
	reg.Register(&fakeProvider{
		id:     "claude-code",
		name:   "Claude Code",
		binary: "claude",
		runFn: func(_ context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			lid := strings.TrimPrefix(req.AgentName, "chat:")
			onLine(providers.ParsedLine{
				EventType: bus.EventStdout,
				Message:   "Ready " + lid,
				Data:      map[string]any{"sessionId": "resume-" + lid},
			})
			return nil
		},
	})

	mgr := NewManager(dataDir, reg, nil, nil, nil)
	if _, _, err := mgr.SendMessage(ws, SendRequest{
		LayerIDs: []string{"backend"},
		Message:  "Initialisiere Session",
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	mgr.Wait()

	// 1. Mocked native terminal launch succeeds cleanly.
	type launchCall struct {
		repoPath string
		title    string
		command  string
	}
	var calls []launchCall
	mgr.SetTerminalLauncher(func(repoPath, title, command string) (string, error) {
		calls = append(calls, launchCall{repoPath: repoPath, title: title, command: command})
		return "ghostty", nil
	})

	res, err := mgr.OpenInTerminal(ws, "backend", "", "")
	if err != nil {
		t.Fatalf("OpenInTerminal: %v", err)
	}
	if !res.Launched || res.Terminal != "ghostty" {
		t.Fatalf("expected Launched=true Terminal=ghostty, got %+v", res)
	}
	if res.ProviderSessionID != "resume-backend" {
		t.Fatalf("expected ProviderSessionID=resume-backend, got %q", res.ProviderSessionID)
	}
	if !strings.Contains(res.Command, "claude --resume resume-backend --model claude-sonnet-4-6") {
		t.Fatalf("unexpected launch command: %q", res.Command)
	}
	if len(calls) != 1 || calls[0].command != res.Command {
		t.Fatalf("expected launcher invoked with exact command, got %+v", calls)
	}

	// 2. Provider override must NOT leak Claude's session ID to Antigravity!
	overrideRes, err := mgr.OpenInTerminal(ws, "backend", "antigravity", "gemini-4-neon")
	if err != nil {
		t.Fatalf("OpenInTerminal override: %v", err)
	}
	if overrideRes.ProviderSessionID != "" {
		t.Fatalf("expected empty ProviderSessionID when overriding provider, got %q", overrideRes.ProviderSessionID)
	}
	if !strings.Contains(overrideRes.Command, "agy --model gemini-4-neon") || strings.Contains(overrideRes.Command, "resume-backend") {
		t.Fatalf("unexpected override command: %q", overrideRes.Command)
	}

	// 3. OpenMultipleInTerminals defaults to all 4 non-read-only repos.
	calls = nil
	multi, err := mgr.OpenMultipleInTerminals(ws, nil, "", "")
	if err != nil {
		t.Fatalf("OpenMultipleInTerminals: %v", err)
	}
	if len(multi) != 4 || len(calls) != 4 {
		t.Fatalf("expected 4 launched terminals for 4 concrete repos, got results=%d calls=%d", len(multi), len(calls))
	}

	// 4. Headless Linux fallback (no DISPLAY / WAYLAND_DISPLAY) never errors hard,
	// returns Launched=false + friendly German hint + exact copy-paste Command!
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	mgr.SetTerminalLauncher(func(repoPath, title, command string) (string, error) {
		return launchTerminalForOS("linux", repoPath, title, command)
	})

	headlessRes, err := mgr.OpenInTerminal(ws, "backend", "", "")
	if err != nil {
		t.Fatalf("headless OpenInTerminal must not return hard error, got: %v", err)
	}
	if headlessRes.Launched {
		t.Fatalf("expected Launched=false in headless environment, got %+v", headlessRes)
	}
	if !strings.Contains(headlessRes.Error, "Headless") || !strings.Contains(headlessRes.Error, "Kopiere") {
		t.Fatalf("expected friendly German headless hint, got %q", headlessRes.Error)
	}
	if !strings.Contains(headlessRes.Command, "claude --resume resume-backend") {
		t.Fatalf("expected ready-to-copy resume command on headless fallback, got %q", headlessRes.Command)
	}
}

func TestSendMessage_ResetSessionErrorStatusAndSteuererHubReadOnly(t *testing.T) {
	dataDir := t.TempDir()
	_, ws := makeMultiRepoWorkspace(t)
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	subCh, unsub := evBus.Subscribe(ws.ID)
	defer unsub()

	var mu sync.Mutex
	var lastReq providers.RunRequest
	failNext := false

	reg := providers.NewRegistry(config.CustomProviderConfig{})
	reg.Register(&fakeProvider{
		id:     "claude-code",
		name:   "Claude Code",
		binary: "claude",
		runFn: func(_ context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			mu.Lock()
			lastReq = req
			shouldFail := failNext
			mu.Unlock()
			if shouldFail {
				onLine(providers.ParsedLine{
					EventType: bus.EventStderr,
					Message:   "API rate limit exceeded",
				})
				return errors.New("claude-code exited with code 1")
			}
			onLine(providers.ParsedLine{
				EventType: bus.EventStdout,
				Message:   "OK",
				Data:      map[string]any{"sessionId": "sid-initial"},
			})
			return nil
		},
	})

	mgr := NewManager(dataDir, reg, evBus, nil, nil)

	// 1. Explicit Steuerer Hub target runs strictly ReadOnly.
	if _, started, err := mgr.SendMessage(ws, SendRequest{
		LayerIDs: []string{"steuerer"},
		Message:  "Überblick über alle 4 Repos",
	}); err != nil {
		t.Fatalf("SendMessage steuerer: %v", err)
	} else if len(started) != 1 || started[0] != "steuerer" {
		t.Fatalf("expected steuerer started, got %v", started)
	}
	mgr.Wait()

	mu.Lock()
	hubReq := lastReq
	mu.Unlock()
	if !hubReq.ReadOnly {
		t.Fatalf("expected Steuerer Hub RunRequest.ReadOnly=true")
	}

	// 2. ResetSession=true clears prior history & providerSessionId before running.
	if _, _, err := mgr.SendMessage(ws, SendRequest{
		LayerIDs:     []string{"steuerer"},
		Message:      "Komplett neue Frage",
		ResetSession: true,
	}); err != nil {
		t.Fatalf("SendMessage reset: %v", err)
	}
	mgr.Wait()

	mu.Lock()
	resetReq := lastReq
	mu.Unlock()
	if resetReq.SessionID != "" {
		t.Fatalf("expected empty SessionID with ResetSession=true, got %q", resetReq.SessionID)
	}
	if resetReq.Prompt != "Komplett neue Frage" {
		t.Fatalf("expected pure prompt after ResetSession=true, got %q", resetReq.Prompt)
	}
	if s, _ := mgr.GetSession(ws, "steuerer"); len(s.Messages) != 2 {
		t.Fatalf("expected exactly 2 messages after ResetSession=true, got %d", len(s.Messages))
	}

	// 3. Provider error transitions session to StatusError, sets LastError & Message.Error, and emits kind=error.
	mu.Lock()
	failNext = true
	mu.Unlock()
	if _, _, err := mgr.SendMessage(ws, SendRequest{
		LayerIDs: []string{"backend"},
		Message:  "Auslöser für Fehler",
	}); err != nil {
		t.Fatalf("SendMessage error case: %v", err)
	}
	mgr.Wait()

	be, _ := mgr.GetSession(ws, "backend")
	if be.Status != StatusError {
		t.Fatalf("expected StatusError, got %q", be.Status)
	}
	if !strings.Contains(be.LastError, "API rate limit exceeded") {
		t.Fatalf("expected stderr diagnostic in LastError, got %q", be.LastError)
	}
	if len(be.Messages) != 2 || !strings.Contains(be.Messages[1].Error, "API rate limit exceeded") {
		t.Fatalf("expected assistant message error populated, got %+v", be.Messages)
	}

	sawErrEvent := false
	deadline := time.After(400 * time.Millisecond)
	for !sawErrEvent {
		select {
		case ev := <-subCh:
			if ev.Type == bus.EventChat && ev.Data["kind"] == "error" && ev.Data["layerId"] == "backend" {
				sawErrEvent = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for repoChat error event")
		}
	}
}

func TestSendMessage_AntigravityRealStreamJSONParserIntegration(t *testing.T) {
	dataDir := t.TempDir()
	singleDir := t.TempDir()
	ws := config.Workspace{
		ID:              "ws-agy-stream",
		Name:            "AgyStreamRepo",
		Path:            singleDir,
		DefaultProvider: "antigravity",
	}

	realParser := providers.NewAntigravityAdapter()
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	reg.Register(&fakeProvider{
		id:     "antigravity",
		name:   "Antigravity",
		binary: "agy",
		runFn: func(_ context.Context, _ providers.RunRequest, onLine func(providers.ParsedLine)) error {
			ndjson := []string{
				`{"event":"init","conversation_id":"conv-real-777","init":{"model":"gemini-4-neon"}}`,
				`{"event":"step_update","step_update":{"step_index":1,"step_type":"tool","state":"running","tool_name":"view_file","tool_info":{"name":"view_file","parameters":{"path":"main.go"}}}}`,
				`{"event":"step_update","step_update":{"step_index":1,"step_type":"tool","state":"completed","tool_name":"view_file","tool_info":{"name":"view_file","parameters":{"path":"main.go"}}}}`,
				`{"event":"step_update","step_update":{"step_index":2,"step_type":"agent_response","text_delta":"Hallo "}}`,
				`{"event":"step_update","step_update":{"step_index":2,"step_type":"agent_response","text_delta":"Welt!"}}`,
				`{"event":"result","result":{"status":"SUCCESS","conversation_id":"conv-real-777","response":"Hallo Welt!","usage":{"input_tokens":300,"output_tokens":150}}}`,
			}
			for _, raw := range ndjson {
				onLine(realParser.ParseStreamLine(raw, false))
			}
			return nil
		},
	})

	mgr := NewManager(dataDir, reg, nil, nil, nil)
	if _, _, err := mgr.SendMessage(ws, SendRequest{Message: "Zeig mir main.go"}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	mgr.Wait()

	sess, ok := mgr.GetSession(ws, "main")
	if !ok {
		t.Fatalf("expected main session")
	}
	if sess.Status != StatusIdle {
		t.Fatalf("expected IDLE, got %q (err=%q)", sess.Status, sess.LastError)
	}
	if sess.ProviderSessionID != "conv-real-777" {
		t.Fatalf("expected conversation_id conv-real-777, got %q", sess.ProviderSessionID)
	}
	if !strings.Contains(sess.ResumeCommand, "agy --conversation conv-real-777") {
		t.Fatalf("unexpected ResumeCommand: %q", sess.ResumeCommand)
	}
	if len(sess.Messages) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(sess.Messages))
	}
	// Deltas concatenated cleanly without spurious newlines and without duplicating result.response!
	if sess.Messages[1].Content != "Hallo Welt!" {
		t.Fatalf("expected exact streamed content %q, got %q", "Hallo Welt!", sess.Messages[1].Content)
	}
	// Same tool step transitioning running -> completed coalesces into 1 clean ToolCall row!
	if len(sess.Messages[1].ToolCalls) != 1 {
		t.Fatalf("expected 1 coalesced tool call, got %+v", sess.Messages[1].ToolCalls)
	}
	if sess.Messages[1].ToolCalls[0].Name != "view_file" || sess.Messages[1].ToolCalls[0].Status != "completed" {
		t.Fatalf("unexpected coalesced tool call: %+v", sess.Messages[1].ToolCalls[0])
	}
	if sess.TotalTokens != 450 {
		t.Fatalf("expected 450 total tokens from aggregate result usage, got %d", sess.TotalTokens)
	}
}

func TestSendMessage_CapsStoredTranscript(t *testing.T) {
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	reg.Register(&fakeProvider{id: "claude-code", name: "Claude Code", binary: "claude",
		runFn: func(_ context.Context, _ providers.RunRequest, onLine func(providers.ParsedLine)) error {
			onLine(providers.ParsedLine{EventType: bus.EventStdout, Message: "ok"})
			return nil
		}})
	mgr := NewManager(t.TempDir(), reg, nil, nil, nil)
	ws := config.Workspace{ID: "ws-cap", Name: "Cap", Path: t.TempDir(), DefaultProvider: "claude-code"}
	mgr.EnsureWorkspaceChats(ws)

	mgr.mu.Lock()
	sess := mgr.sessions[ws.ID][defaultSingleLayerID]
	for i := 0; i < maxStoredMessages; i++ {
		sess.Messages = append(sess.Messages, Message{ID: fmt.Sprintf("old-%d", i), Role: "user", Content: "old"})
	}
	mgr.mu.Unlock()

	if _, _, err := mgr.SendMessage(ws, SendRequest{Message: "new"}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	sessions := waitForAllIdle(t, mgr, ws, 5*time.Second)
	msgs := sessions[0].Messages
	if len(msgs) != maxStoredMessages {
		t.Fatalf("stored %d messages, want %d", len(msgs), maxStoredMessages)
	}
	if last := msgs[len(msgs)-1]; last.Role != "assistant" || last.Content != "ok" {
		t.Fatalf("newest assistant reply lost: %+v", last)
	}
	if msgs[0].ID != "old-2" {
		t.Fatalf("expected the two oldest messages to be dropped, first is %s", msgs[0].ID)
	}
}
