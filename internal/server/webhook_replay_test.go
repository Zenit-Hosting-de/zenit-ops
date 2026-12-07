package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/webhooks"
)

func setupReplayWebhookWS(t *testing.T) (*integrationEnv, string, string) {
	t.Helper()
	env := newIntegrationEnv(t, "test-webhook-token")
	ws, err := env.store.AddWorkspace("Replay WS", t.TempDir(), "codex", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	store, err := env.srv.webhookStore()
	if err != nil {
		t.Fatalf("webhookStore: %v", err)
	}
	const secret = "whsec_replay"
	if _, err := store.SetConfig(ws.ID, webhooks.Config{Enabled: true, Secret: secret, AutoCreateTaskOnIssue: true}); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	return env, ws.ID, secret
}

func postGitHubWebhook(env *integrationEnv, wsID string, body []byte, sig, deliveryID string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/workspaces/"+wsID+"/webhooks/github", bytes.NewReader(body))
	req.SetPathValue("id", wsID)
	req.SetPathValue("provider", "github")
	req.Header.Set("X-GitHub-Event", "issues")
	req.Header.Set("X-Hub-Signature-256", sig)
	if deliveryID != "" {
		req.Header.Set("X-GitHub-Delivery", deliveryID)
	}
	rr := httptest.NewRecorder()
	env.srv.handleInboundWebhook(rr, req)
	return rr
}

func TestInboundWebhookRejectsReplay(t *testing.T) {
	env, wsID, secret := setupReplayWebhookWS(t)
	body := []byte(`{"action":"opened","issue":{"number":7,"title":"Replay me","state":"open","html_url":"https://github.com/x/y/issues/7"}}`)
	sig := signGitHubPayload(secret, body)

	for i, id := range []string{"d-1", "d-1", "d-2-forged", ""} {
		rr := postGitHubWebhook(env, wsID, body, sig, id)
		if rr.Code != http.StatusOK {
			t.Fatalf("attempt %d: status %d: %s", i, rr.Code, rr.Body.String())
		}
		if i > 0 && !strings.Contains(rr.Body.String(), "duplicate") {
			t.Fatalf("attempt %d: replay not flagged as duplicate: %s", i, rr.Body.String())
		}
	}
	if n := len(env.srv.deps.Tasks.List(wsID)); n != 1 {
		t.Fatalf("replayed delivery created %d tasks, want 1", n)
	}
}

func TestInboundWebhookUnauthenticatedSpamKeepsDeliveryLog(t *testing.T) {
	env, wsID, secret := setupReplayWebhookWS(t)
	body := []byte(`{"action":"opened","issue":{"number":8,"title":"Real","state":"open","html_url":"https://github.com/x/y/issues/8"}}`)
	if rr := postGitHubWebhook(env, wsID, body, signGitHubPayload(secret, body), "real-1"); rr.Code != http.StatusOK {
		t.Fatalf("real delivery: %d %s", rr.Code, rr.Body.String())
	}
	for i := 0; i < webhooks.MaxDeliveries+10; i++ {
		if rr := postGitHubWebhook(env, wsID, []byte(`{}`), "sha256=00", ""); rr.Code != http.StatusUnauthorized {
			t.Fatalf("spam %d: status %d", i, rr.Code)
		}
	}
	store, _ := env.srv.webhookStore()
	list, err := store.ListDeliveries(wsID)
	if err != nil {
		t.Fatal(err)
	}
	found, rejected := false, 0
	for _, d := range list {
		if d.ActionTaken == "task_created" {
			found = true
		}
		if d.Status == webhooks.StatusRejected {
			rejected++
		}
	}
	if !found {
		t.Fatalf("authenticated delivery pushed out of the log by unauthenticated spam")
	}
	if rejected == 0 || rejected > 5 {
		t.Fatalf("expected 1..5 retained rejected entries, got %d", rejected)
	}
}
