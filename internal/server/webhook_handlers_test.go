package server

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/webhooks"
)

func signGitHubPayload(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestWebhookHandlersConfigAndInboundFlows(t *testing.T) {
	env := newIntegrationEnv(t, "test-webhook-token")
	wsDir := t.TempDir()
	ws, err := env.store.AddWorkspace("Webhook WS", wsDir, "codex", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// 1. GET config returns redacted defaults + empty deliveries
	req := httptest.NewRequest(http.MethodGet, "/api/workspaces/"+ws.ID+"/webhooks/config", nil)
	req.SetPathValue("id", ws.ID)
	rr := httptest.NewRecorder()
	env.srv.handleGetWebhookConfig(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET config status=%d body=%s", rr.Code, rr.Body.String())
	}
	var getResp struct {
		Config     webhooks.Config     `json:"config"`
		Deliveries []webhooks.Delivery `json:"deliveries"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &getResp); err != nil {
		t.Fatalf("decode GET config: %v", err)
	}
	if getResp.Config.Enabled || getResp.Config.HasSecret || len(getResp.Deliveries) != 0 {
		t.Fatalf("unexpected default GET config response: %+v", getResp)
	}

	// 2. PUT config enables webhooks + sets secret + automation flags
	const secret = "whsec_test_12345"
	putBody, _ := json.Marshal(map[string]any{
		"enabled":               true,
		"secret":                secret,
		"autoCreateTaskOnIssue": true,
		"issueLabelFilter":      "autopilot",
		"autoReviewOnPR":        true,
		"autoAlertOnCIFailure":  true,
	})
	req = httptest.NewRequest(http.MethodPut, "/api/workspaces/"+ws.ID+"/webhooks/config", bytes.NewReader(putBody))
	req.SetPathValue("id", ws.ID)
	rr = httptest.NewRecorder()
	env.srv.handleUpdateWebhookConfig(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT config status=%d body=%s", rr.Code, rr.Body.String())
	}
	var putResp struct {
		Config webhooks.Config `json:"config"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &putResp); err != nil {
		t.Fatalf("decode PUT config: %v", err)
	}
	if !putResp.Config.Enabled || !putResp.Config.HasSecret || putResp.Config.Secret != webhooks.RedactedSecretMask {
		t.Fatalf("expected enabled + redacted secret, got %+v", putResp.Config)
	}

	// 3. Invalid GitHub signature -> 401
	issuePayload := []byte(`{
		"action": "opened",
		"issue": {
			"number": 42,
			"title": "Automate billing retry",
			"body": "Retry failed invoices automatically",
			"state": "open",
			"html_url": "https://github.com/zenit/ops/issues/42",
			"labels": [{"name": "autopilot"}]
		}
	}`)
	req = httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/webhooks/github", bytes.NewReader(issuePayload))
	req.SetPathValue("id", ws.ID)
	req.SetPathValue("provider", "github")
	req.Header.Set("X-GitHub-Event", "issues")
	req.Header.Set("X-Hub-Signature-256", "sha256=0000000000000000000000000000000000000000000000000000000000000000")
	rr = httptest.NewRecorder()
	env.srv.handleInboundWebhook(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid signature, got %d: %s", rr.Code, rr.Body.String())
	}

	// 4. Valid GitHub issue with matching label -> creates Kanban task + notifies Autopilot
	req = httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/webhooks/github", bytes.NewReader(issuePayload))
	req.SetPathValue("id", ws.ID)
	req.SetPathValue("provider", "github")
	req.Header.Set("X-GitHub-Event", "issues")
	req.Header.Set("X-Hub-Signature-256", signGitHubPayload(secret, issuePayload))
	rr = httptest.NewRecorder()
	env.srv.handleInboundWebhook(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid GitHub issue, got %d: %s", rr.Code, rr.Body.String())
	}
	var issueResp struct {
		Delivery webhooks.Delivery `json:"delivery"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &issueResp); err != nil {
		t.Fatalf("decode issue delivery: %v", err)
	}
	if issueResp.Delivery.Status != webhooks.StatusProcessed || issueResp.Delivery.TaskID == "" || issueResp.Delivery.ActionTaken != "task_created" {
		t.Fatalf("expected task_created delivery, got %+v", issueResp.Delivery)
	}

	createdTasks := env.srv.deps.Tasks.List(ws.ID)
	if len(createdTasks) != 1 {
		t.Fatalf("expected 1 Kanban task created, got %d", len(createdTasks))
	}
	if createdTasks[0].GitHubIssue != 42 || createdTasks[0].ForgeIssueURL != "https://github.com/zenit/ops/issues/42" {
		t.Fatalf("unexpected task metadata: %+v", createdTasks[0])
	}

	// 5. GitHub PR opened -> publishes bus.EventTask
	prPayload := []byte(`{
		"action": "opened",
		"pull_request": {
			"number": 88,
			"title": "Add webhook handlers",
			"state": "open",
			"html_url": "https://github.com/zenit/ops/pull/88",
			"head": {"ref": "feat/webhooks"}
		}
	}`)
	req = httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/webhooks/github", bytes.NewReader(prPayload))
	req.SetPathValue("id", ws.ID)
	req.SetPathValue("provider", "github")
	req.Header.Set("X-GitHub-Event", "pull_request")
	req.Header.Set("X-Hub-Signature-256", signGitHubPayload(secret, prPayload))
	rr = httptest.NewRecorder()
	env.srv.handleInboundWebhook(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on PR webhook, got %d: %s", rr.Code, rr.Body.String())
	}

	// 6. GitLab pipeline failure -> publishes bus.EventError
	pipelinePayload := []byte(`{
		"object_kind": "pipeline",
		"project": {"path_with_namespace": "zenit/ops", "web_url": "https://gitlab.example.com/zenit/ops"},
		"object_attributes": {
			"id": 777,
			"ref": "main",
			"status": "failed"
		}
	}`)
	req = httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/webhooks/gitlab", bytes.NewReader(pipelinePayload))
	req.SetPathValue("id", ws.ID)
	req.SetPathValue("provider", "gitlab")
	req.Header.Set("X-Gitlab-Event", "Pipeline Hook")
	req.Header.Set("X-Gitlab-Token", secret)
	rr = httptest.NewRecorder()
	env.srv.handleInboundWebhook(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on GitLab pipeline failure, got %d: %s", rr.Code, rr.Body.String())
	}
	var pipeResp struct {
		Delivery webhooks.Delivery `json:"delivery"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &pipeResp); err != nil {
		t.Fatalf("decode pipeline delivery: %v", err)
	}
	if pipeResp.Delivery.Status != webhooks.StatusProcessed || pipeResp.Delivery.ActionTaken != "ci_failure_alerted" {
		t.Fatalf("expected ci_failure_alerted delivery, got %+v", pipeResp.Delivery)
	}

	// Verify bus events were emitted (task + error)
	hist := env.srv.deps.Bus.History(ws.ID, 50)
	hasTaskEv := false
	hasErrorEv := false
	for _, ev := range hist {
		if ev.Type == bus.EventTask && ev.AgentName == "webhook" {
			hasTaskEv = true
		}
		if ev.Type == bus.EventError && ev.AgentName == "webhook" {
			hasErrorEv = true
		}
	}
	if !hasTaskEv {
		t.Fatalf("expected bus.EventTask to be published for webhook")
	}
	if !hasErrorEv {
		t.Fatalf("expected bus.EventError to be published for CI pipeline failure")
	}

	// 6b. Replays of the same signed payload are answered as duplicate and coalesced in the log
	for i := 0; i < 2; i++ {
		req = httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/webhooks/github", bytes.NewReader(prPayload))
		req.SetPathValue("id", ws.ID)
		req.SetPathValue("provider", "github")
		req.Header.Set("X-GitHub-Event", "pull_request")
		req.Header.Set("X-Hub-Signature-256", signGitHubPayload(secret, prPayload))
		rr = httptest.NewRecorder()
		env.srv.handleInboundWebhook(rr, req)
		if rr.Code != http.StatusOK || !bytes.Contains(rr.Body.Bytes(), []byte(`"duplicate"`)) {
			t.Fatalf("replay %d: expected duplicate, got %d: %s", i+1, rr.Code, rr.Body.String())
		}
		whStore, err := env.srv.webhookStore()
		if err != nil {
			t.Fatal(err)
		}
		list, err := whStore.ListDeliveries(ws.ID)
		if err != nil {
			t.Fatal(err)
		}
		var dup *webhooks.Delivery
		for j := range list {
			if list[j].ActionTaken == "duplicate" {
				dup = &list[j]
				break
			}
		}
		if dup == nil || dup.Count != i+1 {
			t.Fatalf("replay %d: expected duplicate entry with count %d, got %+v", i+1, i+1, dup)
		}
	}

	// 7. GET config now lists recorded deliveries
	req = httptest.NewRequest(http.MethodGet, "/api/workspaces/"+ws.ID+"/webhooks/config", nil)
	req.SetPathValue("id", ws.ID)
	rr = httptest.NewRecorder()
	env.srv.handleGetWebhookConfig(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET config after deliveries status=%d", rr.Code)
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &getResp); err != nil {
		t.Fatalf("decode GET config after deliveries: %v", err)
	}
	if len(getResp.Deliveries) < 4 {
		t.Fatalf("expected at least 4 recorded deliveries, got %d", len(getResp.Deliveries))
	}
}
