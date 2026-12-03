package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/repochats"
)

type repoChatStubProvider struct {
	id       string
	mu       sync.Mutex
	requests []providers.RunRequest
}

func (p *repoChatStubProvider) ID() string     { return p.id }
func (p *repoChatStubProvider) Name() string   { return "Stub " + p.id }
func (p *repoChatStubProvider) Binary() string { return p.id }
func (p *repoChatStubProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: p.id, Name: p.Name(), Binary: p.id, Found: true}
}
func (p *repoChatStubProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "true"), nil
}
func (p *repoChatStubProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventStdout, Message: line, Raw: line}
}
func (p *repoChatStubProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	p.mu.Lock()
	p.requests = append(p.requests, req)
	call := len(p.requests)
	p.mu.Unlock()

	sessionID := req.SessionID
	if sessionID == "" {
		sessionID = fmt.Sprintf("sess-%s-%d", filepath.Base(req.WorkspacePath), call)
	}
	onLine(providers.ParsedLine{
		EventType: bus.EventTask,
		Data:      map[string]any{"sessionId": sessionID},
	})
	onLine(providers.ParsedLine{
		EventType: bus.EventStdout,
		Message:   fmt.Sprintf("[%s] Antwort auf: %s (resume=%s)", filepath.Base(req.WorkspacePath), req.Prompt, req.SessionID),
		Data:      map[string]any{"sessionId": sessionID, "delta": true},
		Usage: &providers.UsageHint{
			InputTokens:  120,
			OutputTokens: 45,
			CostUSD:      0.0012,
			IsAggregate:  true,
		},
	})
	return nil
}

func TestRepoChatsHTTPHandlersEndToEnd(t *testing.T) {
	env := newIntegrationEnv(t, "rc-test-token")
	stub := &repoChatStubProvider{id: "claude-code"}
	env.srv.deps.Registry.Register(stub)
	rcMgr := env.srv.getRepoChats()
	rcMgr.SetTerminalLauncher(func(repoPath, title, command string) (string, error) {
		return "mock-terminal", nil
	})

	parentDir := t.TempDir()
	backendDir := filepath.Join(parentDir, "backend")
	frontendDir := filepath.Join(parentDir, "frontend")
	daemonDir := filepath.Join(parentDir, "zenitd")
	uiDir := filepath.Join(parentDir, "zenit-ui")
	for _, d := range []string{backendDir, frontendDir, daemonDir, uiDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("MkdirAll(%s): %v", d, err)
		}
	}

	ws, err := env.store.AddSolutionWorkspace("Zenit Platform", "Produkte", "claude-code", []config.LayerConfig{
		{ID: "steuerer", Name: "Zenit Steuerer", Role: "orchestrator", Access: "read-only", Path: parentDir, Provider: "claude-code"},
		{ID: "backend", Name: "Zenit Backend", Role: "backend", Access: "worktree-write", Path: backendDir, Provider: "claude-code"},
		{ID: "frontend", Name: "Zenit Frontend", Role: "frontend", Access: "worktree-write", Path: frontendDir, Provider: "claude-code"},
		{ID: "daemon", Name: "Zenit Daemon", Role: "daemon", Access: "worktree-write", Path: daemonDir, Provider: "claude-code"},
		{ID: "zenit-ui", Name: "zenit-ui", Role: "ui-lib", Access: "worktree-write", Path: uiDir, Provider: "claude-code"},
	})
	if err != nil {
		t.Fatalf("AddSolutionWorkspace: %v", err)
	}

	doJSON := func(method, path string, payload any) *http.Response {
		t.Helper()
		var body bytes.Buffer
		if payload != nil {
			if err := json.NewEncoder(&body).Encode(payload); err != nil {
				t.Fatalf("encode payload: %v", err)
			}
		}
		req, err := http.NewRequest(method, env.ts.URL+path, &body)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Authorization", "Bearer rc-test-token")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		return resp
	}

	// 1. GET /repo-chats ensures all 5 repo chats exist immediately
	resp := doJSON(http.MethodGet, "/api/workspaces/"+ws.ID+"/repo-chats", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET repo-chats status=%d", resp.StatusCode)
	}
	var listRes struct {
		Sessions []repochats.Session `json:"sessions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&listRes); err != nil {
		t.Fatalf("decode listRes: %v", err)
	}
	resp.Body.Close()
	if len(listRes.Sessions) != 5 {
		t.Fatalf("expected 5 repo chats (steuerer + 4 repos), got %d", len(listRes.Sessions))
	}

	// 2. POST /repo-chats/send with empty layerIds broadcasts to all 4 non-read-only repos in parallel!
	resp = doJSON(http.MethodPost, "/api/workspaces/"+ws.ID+"/repo-chats/send", map[string]any{
		"message": "Teste den Login-Flow in diesem Repo",
	})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST send status=%d", resp.StatusCode)
	}
	var sendRes struct {
		Sessions      []repochats.Session `json:"sessions"`
		StartedLayers []string            `json:"startedLayers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&sendRes); err != nil {
		t.Fatalf("decode sendRes: %v", err)
	}
	resp.Body.Close()
	if len(sendRes.StartedLayers) != 4 {
		t.Fatalf("expected 4 concrete repos started (skipping read-only steuerer), got %v", sendRes.StartedLayers)
	}
	rcMgr.Wait()

	// 3. Follow-up message to backend alone resumes native CLI session ID!
	resp = doJSON(http.MethodPost, "/api/workspaces/"+ws.ID+"/repo-chats/send", map[string]any{
		"layerIds": []string{"backend"},
		"message":  "Zeig mir jetzt die Auth-Middleware",
	})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST follow-up status=%d", resp.StatusCode)
	}
	resp.Body.Close()
	rcMgr.Wait()

	// Verify backend session now has 4 messages (2 user + 2 assistant) and resumed its native session ID
	resp = doJSON(http.MethodGet, "/api/workspaces/"+ws.ID+"/repo-chats", nil)
	var afterRes struct {
		Sessions []repochats.Session `json:"sessions"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&afterRes)
	resp.Body.Close()
	var backendSess repochats.Session
	for _, s := range afterRes.Sessions {
		if s.LayerID == "backend" {
			backendSess = s
		}
	}
	if len(backendSess.Messages) != 4 {
		t.Fatalf("expected 4 messages in backend chat, got %d", len(backendSess.Messages))
	}
	if backendSess.ProviderSessionID == "" {
		t.Fatalf("expected captured ProviderSessionID on backend chat")
	}

	stub.mu.Lock()
	var foundResume bool
	for _, rq := range stub.requests {
		if rq.Prompt == "Zeig mir jetzt die Auth-Middleware" && rq.SessionID == backendSess.ProviderSessionID {
			foundResume = true
		}
	}
	stub.mu.Unlock()
	if !foundResume {
		t.Fatalf("expected turn 2 on backend to pass native SessionID %q with clean prompt", backendSess.ProviderSessionID)
	}

	// 4. Open terminal for single repo & multiple repos
	resp = doJSON(http.MethodPost, "/api/workspaces/"+ws.ID+"/repo-chats/backend/open-terminal", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("open-terminal status=%d", resp.StatusCode)
	}
	var termRes repochats.TerminalLaunchResult
	_ = json.NewDecoder(resp.Body).Decode(&termRes)
	resp.Body.Close()
	if !termRes.Launched || termRes.Terminal != "mock-terminal" || termRes.ProviderSessionID != backendSess.ProviderSessionID {
		t.Fatalf("unexpected open-terminal result: %+v", termRes)
	}

	resp = doJSON(http.MethodPost, "/api/workspaces/"+ws.ID+"/repo-chats/open-terminals", map[string]any{
		"layerIds": []string{"backend", "frontend"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("open-terminals status=%d", resp.StatusCode)
	}
	var multiTermRes struct {
		Results       []repochats.TerminalLaunchResult `json:"results"`
		LaunchedCount int                              `json:"launchedCount"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&multiTermRes)
	resp.Body.Close()
	if multiTermRes.LaunchedCount != 2 || len(multiTermRes.Results) != 2 {
		t.Fatalf("expected 2 launched terminals, got %+v", multiTermRes)
	}

	// 5. Reset backend chat & stop-all
	resp = doJSON(http.MethodPost, "/api/workspaces/"+ws.ID+"/repo-chats/backend/reset", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reset status=%d", resp.StatusCode)
	}
	var resetRes struct {
		Session repochats.Session `json:"session"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&resetRes)
	resp.Body.Close()
	if len(resetRes.Session.Messages) != 0 || resetRes.Session.ProviderSessionID != "" {
		t.Fatalf("expected clean reset session, got %+v", resetRes.Session)
	}

	resp = doJSON(http.MethodPost, "/api/workspaces/"+ws.ID+"/repo-chats/stop-all", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stop-all status=%d", resp.StatusCode)
	}
	resp.Body.Close()
}

type repoChatQuestionStubProvider struct {
	id       string
	mu       sync.Mutex
	requests []providers.RunRequest
}

func (p *repoChatQuestionStubProvider) ID() string     { return p.id }
func (p *repoChatQuestionStubProvider) Name() string   { return "QuestionStub " + p.id }
func (p *repoChatQuestionStubProvider) Binary() string { return p.id }
func (p *repoChatQuestionStubProvider) Discover(ctx context.Context) providers.ProviderStatus {
	return providers.ProviderStatus{ID: p.id, Name: p.Name(), Binary: p.id, Found: true}
}
func (p *repoChatQuestionStubProvider) BuildCommand(ctx context.Context, req providers.RunRequest) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "true"), nil
}
func (p *repoChatQuestionStubProvider) ParseStreamLine(line string, isStderr bool) providers.ParsedLine {
	return providers.ParsedLine{EventType: bus.EventStdout, Message: line, Raw: line}
}
func (p *repoChatQuestionStubProvider) Run(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
	p.mu.Lock()
	p.requests = append(p.requests, req)
	p.mu.Unlock()

	repo := filepath.Base(req.WorkspacePath)
	sessionID := req.SessionID
	if sessionID == "" {
		sessionID = "qsess-" + repo
	}

	if req.SessionID == "" && repo == "backend" {
		onLine(providers.ParsedLine{
			EventType: bus.EventToolCall,
			ToolName:  "AskUserQuestion",
			Message:   "AskUserQuestion",
			Data: map[string]any{
				"sessionId": sessionID,
				"questions": []map[string]any{
					{
						"header":      "Auth",
						"question":    "Welches Token-Verfahren soll das Backend nutzen?",
						"multiSelect": false,
						"options": []map[string]any{
							{"label": "(Empfohlen) JWT + Refresh Cookie", "description": "Stateless Access Token"},
							{"label": "Server-Session (Redis)", "description": "Zentrale Session-Verwaltung"},
						},
					},
				},
			},
		})
		onLine(providers.ParsedLine{
			EventType: bus.EventStdout,
			Message:   "Bitte wähle das gewünschte Auth-Verfahren aus.",
			Data:      map[string]any{"sessionId": sessionID, "delta": true},
		})
		return nil
	}

	if req.SessionID == "" && repo == "frontend" {
		onLine(providers.ParsedLine{
			EventType: bus.EventStdout,
			Message:   "Kurze Rückfrage vor dem Umbau:\n\nWie soll der Login-Fehler angezeigt werden?\n1. **Inline-Alert (Empfohlen)** — Direkt über dem Formular\n2. **Toast-Meldung** — Flüchtiger Hinweis oben rechts\n",
			Data:      map[string]any{"sessionId": sessionID, "delta": true},
		})
		return nil
	}

	onLine(providers.ParsedLine{
		EventType: bus.EventStdout,
		Message:   "Verstanden, setze um: " + req.Prompt,
		Data:      map[string]any{"sessionId": sessionID, "delta": true},
	})
	return nil
}

func TestRepoChatsQuestionsExtractAndBatchAnswerHTTP(t *testing.T) {
	env := newIntegrationEnv(t, "qa-http-token")
	stub := &repoChatQuestionStubProvider{id: "claude-code"}
	env.srv.deps.Registry.Register(stub)
	rcMgr := env.srv.getRepoChats()

	parentDir := t.TempDir()
	backendDir := filepath.Join(parentDir, "backend")
	frontendDir := filepath.Join(parentDir, "frontend")
	for _, d := range []string{backendDir, frontendDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("MkdirAll(%s): %v", d, err)
		}
	}

	ws, err := env.store.AddSolutionWorkspace("Zenit QA", "Produkte", "claude-code", []config.LayerConfig{
		{ID: "backend", Name: "Zenit Backend", Role: "backend", Path: backendDir, Provider: "claude-code"},
		{ID: "frontend", Name: "Zenit Frontend", Role: "frontend", Path: frontendDir, Provider: "claude-code"},
	})
	if err != nil {
		t.Fatalf("AddSolutionWorkspace: %v", err)
	}

	doJSON := func(method, path string, payload any) *http.Response {
		t.Helper()
		var body bytes.Buffer
		if payload != nil {
			_ = json.NewEncoder(&body).Encode(payload)
		}
		req, err := http.NewRequest(method, env.ts.URL+path, &body)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Authorization", "Bearer qa-http-token")
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		return resp
	}

	// 1. Broadcast initial prompt to both repos -> backend returns tool question, frontend returns markdown question
	resp := doJSON(http.MethodPost, "/api/workspaces/"+ws.ID+"/repo-chats/send", map[string]any{
		"message": "Plane den neuen Login",
	})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("send status=%d", resp.StatusCode)
	}
	resp.Body.Close()
	rcMgr.Wait()

	// 2. Verify GET /repo-chats returns extracted pendingQuestions on BOTH repos
	resp = doJSON(http.MethodGet, "/api/workspaces/"+ws.ID+"/repo-chats", nil)
	var listRes struct {
		Sessions []repochats.Session `json:"sessions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&listRes); err != nil {
		t.Fatalf("decode listRes: %v", err)
	}
	resp.Body.Close()

	byLayer := map[string]repochats.Session{}
	for _, s := range listRes.Sessions {
		byLayer[s.LayerID] = s
	}
	if len(byLayer["backend"].PendingQuestions) != 1 || byLayer["backend"].PendingQuestions[0].Source != "tool" {
		t.Fatalf("expected 1 tool question on backend, got %+v", byLayer["backend"].PendingQuestions)
	}
	if len(byLayer["backend"].PendingQuestions[0].Options) != 2 || !byLayer["backend"].PendingQuestions[0].Options[0].Recommended {
		t.Fatalf("expected 2 options with recommended=true on backend, got %+v", byLayer["backend"].PendingQuestions[0].Options)
	}
	if len(byLayer["frontend"].PendingQuestions) != 1 || byLayer["frontend"].PendingQuestions[0].Source != "markdown" {
		t.Fatalf("expected 1 markdown question on frontend, got %+v", byLayer["frontend"].PendingQuestions)
	}
	if len(byLayer["frontend"].PendingQuestions[0].Options) != 2 || !byLayer["frontend"].PendingQuestions[0].Options[0].Recommended {
		t.Fatalf("expected 2 markdown options with recommended=true on frontend, got %+v", byLayer["frontend"].PendingQuestions[0].Options)
	}

	// 3. Batch-answer BOTH repos simultaneously via POST /repo-chats/answer-batch!
	resp = doJSON(http.MethodPost, "/api/workspaces/"+ws.ID+"/repo-chats/answer-batch", map[string]any{
		"items": []map[string]any{
			{
				"layerId": "backend",
				"answers": []map[string]any{
					{
						"questionId":     byLayer["backend"].PendingQuestions[0].ID,
						"selectedLabels": []string{"JWT + Refresh Cookie"},
					},
				},
			},
			{
				"layerId": "frontend",
				"answers": []map[string]any{
					{
						"questionId":     byLayer["frontend"].PendingQuestions[0].ID,
						"selectedLabels": []string{"Inline-Alert"},
					},
				},
			},
		},
	})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("answer-batch status=%d", resp.StatusCode)
	}
	var batchRes struct {
		Sessions      []repochats.Session `json:"sessions"`
		StartedLayers []string            `json:"startedLayers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&batchRes); err != nil {
		t.Fatalf("decode batchRes: %v", err)
	}
	resp.Body.Close()
	if len(batchRes.StartedLayers) != 2 {
		t.Fatalf("expected 2 startedLayers from batch answer, got %v", batchRes.StartedLayers)
	}
	rcMgr.Wait()

	// 4. Verify pendingQuestions are now cleared on both repos & historical questions marked answered
	resp = doJSON(http.MethodGet, "/api/workspaces/"+ws.ID+"/repo-chats", nil)
	var afterRes struct {
		Sessions []repochats.Session `json:"sessions"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&afterRes)
	resp.Body.Close()
	for _, s := range afterRes.Sessions {
		if len(s.PendingQuestions) != 0 {
			t.Fatalf("expected 0 pendingQuestions on %s after batch answer, got %+v", s.LayerID, s.PendingQuestions)
		}
		if len(s.Messages) < 4 {
			t.Fatalf("expected 4 messages on %s after answer, got %d", s.LayerID, len(s.Messages))
		}
		if len(s.Messages[1].Questions) == 0 || !s.Messages[1].Questions[0].Answered {
			t.Fatalf("expected historical question on %s marked answered, got %+v", s.LayerID, s.Messages[1].Questions)
		}
	}
}
