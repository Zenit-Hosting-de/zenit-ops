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
