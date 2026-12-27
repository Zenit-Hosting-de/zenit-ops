package server

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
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
	if len(getResp.Deliveries) < 3 {
		t.Fatalf("expected at least 3 recorded deliveries, got %d", len(getResp.Deliveries))
	}
	for _, d := range getResp.Deliveries {
		if d.ActionTaken == "invalid_signature" || d.Status == webhooks.StatusRejected {
			t.Fatalf("unexpected rejected delivery persisted in store: %+v", d)
		}
	}
}

func TestWebhookHandlersRequireSecretWhenEnabled(t *testing.T) {
	env := newIntegrationEnv(t, "test-webhook-secret-req")
	ws, err := env.store.AddWorkspace("NoSecret WS", t.TempDir(), "codex", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	putBody, _ := json.Marshal(map[string]any{
		"enabled": true,
	})
	req := httptest.NewRequest(http.MethodPut, "/api/workspaces/"+ws.ID+"/webhooks/config", bytes.NewReader(putBody))
	req.SetPathValue("id", ws.ID)
	rr := httptest.NewRecorder()
	env.srv.handleUpdateWebhookConfig(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT config status=%d body=%s", rr.Code, rr.Body.String())
	}

	payload := []byte(`{"action":"opened","issue":{"number":1,"title":"Unauthenticated"}}`)
	req = httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/webhooks/github", bytes.NewReader(payload))
	req.RemoteAddr = "198.51.100.10:1234"
	req.SetPathValue("id", ws.ID)
	req.SetPathValue("provider", "github")
	req.Header.Set("X-GitHub-Event", "issues")
	rr = httptest.NewRecorder()
	env.srv.handleInboundWebhook(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when enabled without secret, got %d: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "webhook secret must be configured") {
		t.Fatalf("expected missing secret error message, got %s", rr.Body.String())
	}

	store, err := env.srv.webhookStore()
	if err != nil {
		t.Fatalf("webhookStore: %v", err)
	}
	deliveries, err := store.ListDeliveries(ws.ID)
	if err != nil {
		t.Fatalf("ListDeliveries: %v", err)
	}
	if len(deliveries) != 0 {
		t.Fatalf("expected rejected missing_secret delivery not to be persisted, got %+v", deliveries)
	}
}

func TestWebhookHandlersDeliveryIDDeduplication(t *testing.T) {
	env := newIntegrationEnv(t, "test-webhook-dedup")
	ws, err := env.store.AddWorkspace("Dedup WS", t.TempDir(), "codex", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	const secret = "whsec_dedup_12345"
	putBody, _ := json.Marshal(map[string]any{
		"enabled":               true,
		"secret":                secret,
		"autoCreateTaskOnIssue": true,
		"autoAlertOnCIFailure":  true,
	})
	req := httptest.NewRequest(http.MethodPut, "/api/workspaces/"+ws.ID+"/webhooks/config", bytes.NewReader(putBody))
	req.SetPathValue("id", ws.ID)
	rr := httptest.NewRecorder()
	env.srv.handleUpdateWebhookConfig(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT config status=%d body=%s", rr.Code, rr.Body.String())
	}

	// GitHub: invalid signature carrying a delivery ID must NOT poison deduplication.
	issuePayload := []byte(`{"action":"opened","issue":{"number":7,"title":"Dedup issue"}}`)
	req = httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/webhooks/github", bytes.NewReader(issuePayload))
	req.RemoteAddr = "198.51.100.11:1234"
	req.SetPathValue("id", ws.ID)
	req.SetPathValue("provider", "github")
	req.Header.Set("X-GitHub-Event", "issues")
	req.Header.Set("X-GitHub-Delivery", "gh-uuid-7")
	req.Header.Set("X-Hub-Signature-256", "sha256=bad")
	rr = httptest.NewRecorder()
	env.srv.handleInboundWebhook(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on bad sig, got %d", rr.Code)
	}

	// First valid GitHub delivery -> processed & task created.
	req = httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/webhooks/github", bytes.NewReader(issuePayload))
	req.RemoteAddr = "198.51.100.11:1234"
	req.SetPathValue("id", ws.ID)
	req.SetPathValue("provider", "github")
	req.Header.Set("X-GitHub-Event", "issues")
	req.Header.Set("X-GitHub-Delivery", "gh-uuid-7")
	req.Header.Set("X-Hub-Signature-256", signGitHubPayload(secret, issuePayload))
	rr = httptest.NewRecorder()
	env.srv.handleInboundWebhook(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on first valid GitHub delivery, got %d: %s", rr.Code, rr.Body.String())
	}
	var firstGH struct {
		Delivery webhooks.Delivery `json:"delivery"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &firstGH); err != nil {
		t.Fatalf("decode first GitHub delivery: %v", err)
	}
	if firstGH.Delivery.DeliveryID != "gh-uuid-7" || firstGH.Delivery.TaskID == "" {
		t.Fatalf("expected recorded deliveryId gh-uuid-7 and taskId, got %+v", firstGH.Delivery)
	}

	// Duplicate GitHub delivery -> 200 deduplicated, no second task.
	req = httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/webhooks/github", bytes.NewReader(issuePayload))
	req.RemoteAddr = "198.51.100.11:1234"
	req.SetPathValue("id", ws.ID)
	req.SetPathValue("provider", "github")
	req.Header.Set("X-GitHub-Event", "issues")
	req.Header.Set("X-GitHub-Delivery", "gh-uuid-7")
	req.Header.Set("X-Hub-Signature-256", signGitHubPayload(secret, issuePayload))
	rr = httptest.NewRecorder()
	env.srv.handleInboundWebhook(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on duplicate GitHub delivery, got %d", rr.Code)
	}
	var dupResp struct {
		Deduplicated bool   `json:"deduplicated"`
		DeliveryID   string `json:"deliveryId"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &dupResp); err != nil {
		t.Fatalf("decode duplicate response: %v", err)
	}
	if !dupResp.Deduplicated || dupResp.DeliveryID != "gh-uuid-7" {
		t.Fatalf("expected deduplicated gh-uuid-7 response, got %+v", dupResp)
	}
	if got := len(env.srv.deps.Tasks.List(ws.ID)); got != 1 {
		t.Fatalf("expected exactly 1 task after duplicate delivery, got %d", got)
	}

	// GitLab X-Gitlab-Event-UUID deduplication.
	pipePayload := []byte(`{"object_kind":"pipeline","object_attributes":{"id":90,"ref":"main","status":"failed"}}`)
	sendGitLab := func(headerName, uuid string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/webhooks/gitlab", bytes.NewReader(pipePayload))
		r.RemoteAddr = "198.51.100.12:1234"
		r.SetPathValue("id", ws.ID)
		r.SetPathValue("provider", "gitlab")
		r.Header.Set("X-Gitlab-Event", "Pipeline Hook")
		r.Header.Set("X-Gitlab-Token", secret)
		r.Header.Set(headerName, uuid)
		rec := httptest.NewRecorder()
		env.srv.handleInboundWebhook(rec, r)
		return rec
	}
	if rec := sendGitLab("X-Gitlab-Event-UUID", "gl-evt-90"); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on first GitLab event, got %d: %s", rec.Code, rec.Body.String())
	}
	rec := sendGitLab("X-Gitlab-Event-UUID", "gl-evt-90")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on duplicate GitLab event, got %d", rec.Code)
	}
	dupResp = struct {
		Deduplicated bool   `json:"deduplicated"`
		DeliveryID   string `json:"deliveryId"`
	}{}
	if err := json.Unmarshal(rec.Body.Bytes(), &dupResp); err != nil {
		t.Fatalf("decode GitLab dup response: %v", err)
	}
	if !dupResp.Deduplicated || dupResp.DeliveryID != "gl-evt-90" {
		t.Fatalf("expected deduplicated gl-evt-90, got %+v", dupResp)
	}

	// GitLab fallback header X-Gitlab-Webhook-UUID.
	if rec := sendGitLab("X-Gitlab-Webhook-UUID", "gl-wh-91"); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on first GitLab webhook UUID event, got %d", rec.Code)
	}
	rec = sendGitLab("X-Gitlab-Webhook-UUID", "gl-wh-91")
	dupResp = struct {
		Deduplicated bool   `json:"deduplicated"`
		DeliveryID   string `json:"deliveryId"`
	}{}
	if err := json.Unmarshal(rec.Body.Bytes(), &dupResp); err != nil {
		t.Fatalf("decode GitLab fallback dup response: %v", err)
	}
	if !dupResp.Deduplicated || dupResp.DeliveryID != "gl-wh-91" {
		t.Fatalf("expected deduplicated gl-wh-91, got %+v", dupResp)
	}
}

func TestWebhookHandlersRateLimiting(t *testing.T) {
	t.Run("handler returns 429 and Retry-After after burst", func(t *testing.T) {
		env := newIntegrationEnv(t, "test-webhook-rl")
		const remote = "198.51.100.77:54321"
		for i := 0; i < webhookRateLimitBurst; i++ {
			req := httptest.NewRequest(http.MethodPost, "/api/workspaces/missing/webhooks/github", bytes.NewReader([]byte(`{}`)))
			req.RemoteAddr = remote
			req.SetPathValue("id", "missing")
			req.SetPathValue("provider", "github")
			rr := httptest.NewRecorder()
			env.srv.handleInboundWebhook(rr, req)
			if rr.Code == http.StatusTooManyRequests {
				t.Fatalf("request %d unexpectedly rate limited", i+1)
			}
		}

		req := httptest.NewRequest(http.MethodPost, "/api/workspaces/missing/webhooks/github", bytes.NewReader([]byte(`{}`)))
		req.RemoteAddr = remote
		req.SetPathValue("id", "missing")
		req.SetPathValue("provider", "github")
		rr := httptest.NewRecorder()
		env.srv.handleInboundWebhook(rr, req)
		if rr.Code != http.StatusTooManyRequests {
			t.Fatalf("expected 429 after burst exhausted, got %d", rr.Code)
		}
		ra, err := strconv.Atoi(rr.Header().Get("Retry-After"))
		if err != nil || ra < 1 {
			t.Fatalf("expected positive integer Retry-After header, got %q (err=%v)", rr.Header().Get("Retry-After"), err)
		}
	})

	t.Run("limiter enforces maxEntries and refills over time", func(t *testing.T) {
		now := time.Unix(1_700_000_000, 0)
		lim := newWebhookRateLimiter(60, 2, 3)
		lim.nowFn = func() time.Time { return now }

		for i := 0; i < 10; i++ {
			allowed, _ := lim.allow(fmt.Sprintf("198.51.100.%d", i+1))
			if !allowed {
				t.Fatalf("expected first request from distinct IP %d to be allowed", i+1)
			}
			now = now.Add(10 * time.Millisecond)
		}
		if len(lim.entries) > 3 {
			t.Fatalf("expected bounded limiter map <= 3, got %d", len(lim.entries))
		}

		allowed, _ := lim.allow("198.51.100.10") // 2nd burst token
		if !allowed {
			t.Fatalf("expected second burst token to be allowed")
		}
		allowed, wait := lim.allow("198.51.100.10")
		if allowed || wait < time.Second {
			t.Fatalf("expected rate limit with >=1s wait, got allowed=%v wait=%v", allowed, wait)
		}
		now = now.Add(time.Second)
		if allowed, _ := lim.allow("198.51.100.10"); !allowed {
			t.Fatalf("expected token refill after 1s")
		}
	})
}

func TestWebhookHandlersAutoReviewOnPR(t *testing.T) {
	env := newIntegrationEnv(t, "test-webhook-pr-review")
	ws, err := env.store.AddWorkspace("AutoReview WS", t.TempDir(), "codex", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	const secret = "whsec_pr_12345"
	putBody, _ := json.Marshal(map[string]any{
		"enabled":        true,
		"secret":         secret,
		"autoReviewOnPR": true,
	})
	req := httptest.NewRequest(http.MethodPut, "/api/workspaces/"+ws.ID+"/webhooks/config", bytes.NewReader(putBody))
	req.SetPathValue("id", ws.ID)
	rr := httptest.NewRecorder()
	env.srv.handleUpdateWebhookConfig(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT config status=%d body=%s", rr.Code, rr.Body.String())
	}

	sendPR := func(action string, num int, deliveryID string) webhooks.Delivery {
		t.Helper()
		payload := []byte(fmt.Sprintf(`{"action":%q,"pull_request":{"number":%d,"title":"PR %d","head":{"ref":"feat/%d"}}}`, action, num, num, num))
		r := httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/webhooks/github", bytes.NewReader(payload))
		r.RemoteAddr = "198.51.100.20:1234"
		r.SetPathValue("id", ws.ID)
		r.SetPathValue("provider", "github")
		r.Header.Set("X-GitHub-Event", "pull_request")
		r.Header.Set("X-GitHub-Delivery", deliveryID)
		r.Header.Set("X-Hub-Signature-256", signGitHubPayload(secret, payload))
		rec := httptest.NewRecorder()
		env.srv.handleInboundWebhook(rec, r)
		if rec.Code != http.StatusOK {
			t.Fatalf("PR webhook (%s #%d) status=%d body=%s", action, num, rec.Code, rec.Body.String())
		}
		var resp struct {
			Delivery webhooks.Delivery `json:"delivery"`
		}
		if decErr := json.Unmarshal(rec.Body.Bytes(), &resp); decErr != nil {
			t.Fatalf("decode PR delivery: %v", decErr)
		}
		return resp.Delivery
	}

	// 1. Forge nil -> cleanly skipped without spawning a failing goroutine.
	d := sendPR("synchronize", 101, "pr-no-forge-1")
	if d.ActionTaken != "pr_review_skipped_no_forge" || d.Status != webhooks.StatusProcessed {
		t.Fatalf("expected pr_review_skipped_no_forge, got %+v", d)
	}

	// 2. Forge configured + review already in flight -> pr_review_already_running.
	forgeSvc, err := gitforge.NewService(t.TempDir())
	if err != nil {
		t.Fatalf("gitforge.NewService: %v", err)
	}
	env.srv.deps.Forge = forgeSvc

	reviewKey := ws.ID + ":github:102"
	if !acquireInFlightPRReview(reviewKey) {
		t.Fatalf("expected acquireInFlightPRReview to succeed")
	}
	d = sendPR("opened", 102, "pr-running-1")
	releaseInFlightPRReview(reviewKey)
	if d.ActionTaken != "pr_review_already_running" {
		t.Fatalf("expected pr_review_already_running, got %+v", d)
	}

	// 3. Forge configured + not in flight -> queues goroutine, publishes failure event, and clears in-flight key.
	d = sendPR("opened", 103, "pr-queued-1")
	if d.ActionTaken != "pr_review_queued" {
		t.Fatalf("expected pr_review_queued, got %+v", d)
	}
	key103 := ws.ID + ":github:103"
	deadline := time.Now().Add(3 * time.Second)
	var sawErrorEvent bool
	for time.Now().Before(deadline) {
		inFlightPRReviewsMu.Lock()
		stillRunning := inFlightPRReviews[key103]
		inFlightPRReviewsMu.Unlock()
		if !stillRunning {
			for _, ev := range env.srv.deps.Bus.History(ws.ID, 50) {
				if ev.Type == bus.EventError && ev.AgentName == "webhook" && strings.Contains(ev.Message, "PR #103") {
					sawErrorEvent = true
					break
				}
			}
			if sawErrorEvent {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !sawErrorEvent {
		t.Fatalf("expected background PR review goroutine to finish, clear in-flight key, and publish EventError")
	}

	// 4. Provider-scoped review key: GitHub PR #204 running must NOT block GitLab MR #204.
	ghKey204 := ws.ID + ":github:204"
	if !acquireInFlightPRReview(ghKey204) {
		t.Fatalf("expected acquireInFlightPRReview(%s) to succeed", ghKey204)
	}
	defer releaseInFlightPRReview(ghKey204)

	d = sendPR("opened", 204, "gh-pr-204")
	if d.ActionTaken != "pr_review_already_running" {
		t.Fatalf("expected GitHub PR #204 pr_review_already_running, got %+v", d)
	}

	mrPayload := []byte(`{
		"object_kind": "merge_request",
		"object_attributes": {
			"iid": 204,
			"title": "GitLab MR 204",
			"action": "open",
			"state": "opened",
			"source_branch": "feat/mr-204",
			"url": "https://gitlab.example.com/zenit/ops/-/merge_requests/204"
		}
	}`)
	mrReq := httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/webhooks/gitlab", bytes.NewReader(mrPayload))
	mrReq.RemoteAddr = "198.51.100.21:1234"
	mrReq.SetPathValue("id", ws.ID)
	mrReq.SetPathValue("provider", "gitlab")
	mrReq.Header.Set("X-Gitlab-Event", "Merge Request Hook")
	mrReq.Header.Set("X-Gitlab-Token", secret)
	mrReq.Header.Set("X-Gitlab-Event-UUID", "gl-mr-204")
	mrRec := httptest.NewRecorder()
	env.srv.handleInboundWebhook(mrRec, mrReq)
	if mrRec.Code != http.StatusOK {
		t.Fatalf("GitLab MR #204 status=%d body=%s", mrRec.Code, mrRec.Body.String())
	}
	var mrResp struct {
		Delivery webhooks.Delivery `json:"delivery"`
	}
	if err := json.Unmarshal(mrRec.Body.Bytes(), &mrResp); err != nil {
		t.Fatalf("decode GitLab MR delivery: %v", err)
	}
	if mrResp.Delivery.ActionTaken != "pr_review_queued" {
		t.Fatalf("expected GitLab MR #204 pr_review_queued despite GitHub PR #204 running, got %+v", mrResp.Delivery)
	}
	glKey204 := ws.ID + ":gitlab:204"
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		inFlightPRReviewsMu.Lock()
		stillRunning := inFlightPRReviews[glKey204]
		inFlightPRReviewsMu.Unlock()
		if !stillRunning {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	// 5. Saturated semaphore skips cleanly with pr_review_busy and releases reviewKey.
	for i := 0; i < cap(webhookPRReviewSem); i++ {
		webhookPRReviewSem <- struct{}{}
	}
	defer func() {
		for i := 0; i < cap(webhookPRReviewSem); i++ {
			<-webhookPRReviewSem
		}
	}()
	d = sendPR("opened", 205, "gh-pr-205-busy")
	if d.ActionTaken != "pr_review_busy" || d.Status != webhooks.StatusProcessed {
		t.Fatalf("expected pr_review_busy when semaphore full, got %+v", d)
	}
	inFlightPRReviewsMu.Lock()
	leaked := inFlightPRReviews[ws.ID+":github:205"]
	inFlightPRReviewsMu.Unlock()
	if leaked {
		t.Fatalf("expected in-flight review key to be released on pr_review_busy")
	}
}

func TestWebhookHandlersRejectedDoNotPolluteDeliveryLog(t *testing.T) {
	env := newIntegrationEnv(t, "test-webhook-no-pollute")
	ws, err := env.store.AddWorkspace("NoPollute WS", t.TempDir(), "codex", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	store, err := env.srv.webhookStore()
	if err != nil {
		t.Fatalf("webhookStore: %v", err)
	}

	// 1. Seed a legitimate recorded delivery.
	legit, err := store.RecordDelivery(ws.ID, webhooks.Delivery{
		DeliveryID:  "legit-1",
		Provider:    webhooks.ProviderGitHub,
		EventType:   "issue.opened",
		Summary:     "Legitimate delivery",
		ActionTaken: "task_created",
		Status:      webhooks.StatusProcessed,
	})
	if err != nil {
		t.Fatalf("RecordDelivery: %v", err)
	}

	// 2. Send rejected delivery while disabled -> 403, not recorded.
	payload := []byte(`{"action":"opened","issue":{"number":1,"title":"Spam"}}`)
	req := httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/webhooks/github", bytes.NewReader(payload))
	req.RemoteAddr = "198.51.100.30:1234"
	req.SetPathValue("id", ws.ID)
	req.SetPathValue("provider", "github")
	req.Header.Set("X-GitHub-Event", "issues")
	rr := httptest.NewRecorder()
	env.srv.handleInboundWebhook(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 while disabled, got %d", rr.Code)
	}

	// 3. Enable with secret and send invalid signatures -> 401, not recorded.
	const secret = "whsec_nopollute_123"
	if _, err := store.SetConfig(ws.ID, webhooks.Config{Enabled: true, Secret: secret}); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	for i := 0; i < 5; i++ {
		r := httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/webhooks/github", bytes.NewReader(payload))
		r.RemoteAddr = fmt.Sprintf("198.51.100.%d:1234", 40+i)
		r.SetPathValue("id", ws.ID)
		r.SetPathValue("provider", "github")
		r.Header.Set("X-GitHub-Event", "issues")
		r.Header.Set("X-Hub-Signature-256", "sha256=bad")
		rec := httptest.NewRecorder()
		env.srv.handleInboundWebhook(rec, r)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 on invalid sig #%d, got %d", i, rec.Code)
		}
	}

	deliveries, err := store.ListDeliveries(ws.ID)
	if err != nil {
		t.Fatalf("ListDeliveries: %v", err)
	}
	if len(deliveries) != 1 || deliveries[0].DeliveryID != legit.DeliveryID {
		t.Fatalf("expected only legitimate delivery %q to remain, got %+v", legit.DeliveryID, deliveries)
	}
}

func TestWebhookHandlersConcurrentDuplicateDeliveryID(t *testing.T) {
	env := newIntegrationEnv(t, "test-webhook-concurrent-dedup")
	ws, err := env.store.AddWorkspace("ConcurrentDedup WS", t.TempDir(), "codex", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	const secret = "whsec_concurrent_123"
	store, err := env.srv.webhookStore()
	if err != nil {
		t.Fatalf("webhookStore: %v", err)
	}
	if _, err := store.SetConfig(ws.ID, webhooks.Config{
		Enabled:               true,
		Secret:                secret,
		AutoCreateTaskOnIssue: true,
	}); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}

	payload := []byte(`{"action":"opened","issue":{"number":99,"title":"Concurrent dedup issue"}}`)
	sig := signGitHubPayload(secret, payload)
	const deliveryID = "gh-concurrent-99"
	const workers = 16

	type outcome struct {
		code         int
		deduplicated bool
		actionTaken  string
		body         string
	}
	results := make([]outcome, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		i := i
		go func() {
			defer wg.Done()
			r := httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/webhooks/github", bytes.NewReader(payload))
			r.RemoteAddr = fmt.Sprintf("198.51.100.%d:1234", 100+i)
			r.SetPathValue("id", ws.ID)
			r.SetPathValue("provider", "github")
			r.Header.Set("X-GitHub-Event", "issues")
			r.Header.Set("X-GitHub-Delivery", deliveryID)
			r.Header.Set("X-Hub-Signature-256", sig)
			rec := httptest.NewRecorder()
			<-start
			env.srv.handleInboundWebhook(rec, r)
			var parsed struct {
				Deduplicated bool              `json:"deduplicated"`
				Delivery     webhooks.Delivery `json:"delivery"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &parsed)
			results[i] = outcome{
				code:         rec.Code,
				deduplicated: parsed.Deduplicated,
				actionTaken:  parsed.Delivery.ActionTaken,
				body:         rec.Body.String(),
			}
		}()
	}
	close(start)
	wg.Wait()

	processedCount := 0
	dedupCount := 0
	for i, res := range results {
		if res.code != http.StatusOK {
			t.Fatalf("worker %d returned status %d: %s", i, res.code, res.body)
		}
		if res.deduplicated {
			dedupCount++
		} else if res.actionTaken == "task_created" {
			processedCount++
		} else {
			t.Fatalf("worker %d unexpected response: %+v", i, res)
		}
	}
	if processedCount != 1 || dedupCount != workers-1 {
		t.Fatalf("expected 1 processed and %d deduplicated, got processed=%d dedup=%d", workers-1, processedCount, dedupCount)
	}
	if got := len(env.srv.deps.Tasks.List(ws.ID)); got != 1 {
		t.Fatalf("expected exactly 1 task created across concurrent duplicate deliveries, got %d", got)
	}
	inFlightDeliveriesMu.Lock()
	_, stillReserved := inFlightDeliveries[ws.ID+":"+deliveryID]
	inFlightDeliveriesMu.Unlock()
	if stillReserved {
		t.Fatalf("expected delivery reservation key to be cleared after completion")
	}
}
