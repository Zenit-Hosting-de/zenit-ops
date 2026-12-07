package webhooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func signGitHub(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestVerifyGitHubSignature(t *testing.T) {
	secret := "top-secret-key"
	body := []byte(`{"action":"opened","issue":{"number":42}}`)
	validSig := signGitHub(secret, body)

	if !VerifyGitHubSignature(secret, body, validSig) {
		t.Fatalf("expected valid signature to pass")
	}
	if VerifyGitHubSignature(secret, body, "sha256=deadbeef") {
		t.Fatalf("expected truncated signature to fail")
	}
	if VerifyGitHubSignature(secret, body, "sha1="+validSig[7:]) {
		t.Fatalf("expected wrong prefix to fail")
	}
	if VerifyGitHubSignature("wrong-secret", body, validSig) {
		t.Fatalf("expected wrong secret to fail")
	}
	if VerifyGitHubSignature("", body, validSig) {
		t.Fatalf("expected empty secret to fail")
	}
	if VerifyGitHubSignature(secret, []byte(`{"tampered":true}`), validSig) {
		t.Fatalf("expected tampered payload to fail")
	}
}

func TestVerifyGitLabToken(t *testing.T) {
	if !VerifyGitLabToken("gl-token-123", "gl-token-123") {
		t.Fatalf("expected matching GitLab token to pass")
	}
	if VerifyGitLabToken("gl-token-123", "gl-token-999") {
		t.Fatalf("expected mismatched GitLab token to fail")
	}
	if VerifyGitLabToken("", "gl-token-123") {
		t.Fatalf("expected empty secret to fail")
	}
	if VerifyGitLabToken("gl-token-123", "") {
		t.Fatalf("expected empty header token to fail")
	}
}

func TestParseEventGitHub(t *testing.T) {
	t.Run("issue", func(t *testing.T) {
		payload := []byte(`{
			"action": "opened",
			"repository": {"full_name": "zenit/ops"},
			"issue": {
				"number": 101,
				"title": "Fix memory leak",
				"body": "Details here",
				"state": "open",
				"html_url": "https://github.com/zenit/ops/issues/101",
				"user": {"login": "alice"},
				"labels": [{"name": "bug"}, {"name": "autopilot"}]
			}
		}`)
		ev, err := ParseEvent(ProviderGitHub, "issues", payload)
		if err != nil {
			t.Fatalf("ParseEvent issue: %v", err)
		}
		if ev.Kind != KindIssue || ev.Action != "opened" || ev.Number != 101 {
			t.Fatalf("unexpected parsed issue: %+v", ev)
		}
		if ev.Title != "Fix memory leak" || ev.URL != "https://github.com/zenit/ops/issues/101" {
			t.Fatalf("unexpected issue fields: %+v", ev)
		}
		if !ev.MatchesLabelFilter("autopilot") || !ev.MatchesLabelFilter("") || ev.MatchesLabelFilter("wontfix") {
			t.Fatalf("unexpected label filter matching for %v", ev.Labels)
		}
	})

	t.Run("pull_request", func(t *testing.T) {
		payload := []byte(`{
			"action": "opened",
			"pull_request": {
				"number": 55,
				"title": "Add webhook support",
				"state": "open",
				"html_url": "https://github.com/zenit/ops/pull/55",
				"head": {"ref": "feat/webhooks"}
			}
		}`)
		ev, err := ParseEvent(ProviderGitHub, "pull_request", payload)
		if err != nil {
			t.Fatalf("ParseEvent pr: %v", err)
		}
		if ev.Kind != KindPullRequest || ev.Action != "opened" || ev.Number != 55 || ev.Branch != "feat/webhooks" {
			t.Fatalf("unexpected parsed PR: %+v", ev)
		}
	})

	t.Run("workflow_run_failed", func(t *testing.T) {
		payload := []byte(`{
			"action": "completed",
			"workflow_run": {
				"name": "CI",
				"run_number": 9,
				"status": "completed",
				"conclusion": "failure",
				"head_branch": "main",
				"html_url": "https://github.com/zenit/ops/actions/runs/9"
			}
		}`)
		ev, err := ParseEvent(ProviderGitHub, "workflow_run", payload)
		if err != nil {
			t.Fatalf("ParseEvent workflow_run: %v", err)
		}
		if ev.Kind != KindPipeline || ev.Status != "failed" || ev.Branch != "main" {
			t.Fatalf("unexpected parsed workflow_run: %+v", ev)
		}
	})
}

func TestParseEventGitLab(t *testing.T) {
	t.Run("issue", func(t *testing.T) {
		payload := []byte(`{
			"object_kind": "issue",
			"project": {"path_with_namespace": "zenit/ops"},
			"user": {"username": "bob"},
			"object_attributes": {
				"iid": 7,
				"title": "GitLab issue",
				"description": "Investigate latency",
				"action": "open",
				"state": "opened",
				"url": "https://gitlab.example.com/zenit/ops/-/issues/7"
			},
			"labels": [{"title": "autopilot"}]
		}`)
		ev, err := ParseEvent(ProviderGitLab, "Issue Hook", payload)
		if err != nil {
			t.Fatalf("ParseEvent gitlab issue: %v", err)
		}
		if ev.Kind != KindIssue || ev.Action != "opened" || ev.Number != 7 {
			t.Fatalf("unexpected gitlab issue: %+v", ev)
		}
		if !ev.MatchesLabelFilter("autopilot") {
			t.Fatalf("expected autopilot label match, got %v", ev.Labels)
		}
	})

	t.Run("merge_request", func(t *testing.T) {
		payload := []byte(`{
			"object_kind": "merge_request",
			"object_attributes": {
				"iid": 12,
				"title": "Refactor store",
				"action": "reopen",
				"state": "opened",
				"source_branch": "refactor/store",
				"url": "https://gitlab.example.com/zenit/ops/-/merge_requests/12"
			}
		}`)
		ev, err := ParseEvent(ProviderGitLab, "Merge Request Hook", payload)
		if err != nil {
			t.Fatalf("ParseEvent gitlab MR: %v", err)
		}
		if ev.Kind != KindPullRequest || ev.Action != "reopened" || ev.Branch != "refactor/store" || ev.Number != 12 {
			t.Fatalf("unexpected gitlab MR: %+v", ev)
		}
	})

	t.Run("pipeline_failed", func(t *testing.T) {
		payload := []byte(`{
			"object_kind": "pipeline",
			"project": {"path_with_namespace": "zenit/ops", "web_url": "https://gitlab.example.com/zenit/ops"},
			"object_attributes": {
				"id": 999,
				"ref": "main",
				"status": "failed"
			}
		}`)
		ev, err := ParseEvent(ProviderGitLab, "Pipeline Hook", payload)
		if err != nil {
			t.Fatalf("ParseEvent gitlab pipeline: %v", err)
		}
		if ev.Kind != KindPipeline || ev.Status != "failed" || ev.Branch != "main" || ev.Number != 999 {
			t.Fatalf("unexpected gitlab pipeline: %+v", ev)
		}
		if ev.URL != "https://gitlab.example.com/zenit/ops/-/pipelines/999" {
			t.Fatalf("unexpected constructed pipeline URL: %s", ev.URL)
		}
	})
}

func TestStorePersistenceSecretRedactionAndDeliveryCap(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	wsID := "ws-alpha"

	// Default config
	defCfg, err := store.GetConfig(wsID)
	if err != nil {
		t.Fatalf("GetConfig default: %v", err)
	}
	if defCfg.Enabled || defCfg.HasSecret || defCfg.Secret != "" {
		t.Fatalf("unexpected default config: %+v", defCfg)
	}

	// Save config with secret
	saved, err := store.SetConfig(wsID, Config{
		Enabled:               true,
		Secret:                "super-secret-value",
		AutoCreateTaskOnIssue: true,
		IssueLabelFilter:      "autopilot",
		AutoReviewOnPR:        true,
		AutoAlertOnCIFailure:  true,
	})
	if err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	if !saved.HasSecret || saved.Secret != "super-secret-value" || saved.UpdatedAt.IsZero() {
		t.Fatalf("unexpected saved config: %+v", saved)
	}

	// Verify 0600 file permissions
	filePath := filepath.Join(dataDir, "webhooks", wsID+".json")
	info, err := os.Stat(filePath)
	if err != nil {
		t.Fatalf("stat webhook file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected 0600 permissions, got %o", perm)
	}

	// Redacted helper masks secret
	redacted := saved.Redacted()
	if redacted.Secret != RedactedSecretMask || !redacted.HasSecret {
		t.Fatalf("expected redacted mask %q and HasSecret=true, got %+v", RedactedSecretMask, redacted)
	}

	// Updating with empty or masked secret preserves existing secret
	updatedEmpty, err := store.SetConfig(wsID, Config{
		Enabled: true,
		Secret:  "",
	})
	if err != nil {
		t.Fatalf("SetConfig empty secret: %v", err)
	}
	if updatedEmpty.Secret != "super-secret-value" || !updatedEmpty.HasSecret {
		t.Fatalf("expected empty secret update to preserve existing secret, got %+v", updatedEmpty)
	}

	updatedMask, err := store.SetConfig(wsID, Config{
		Enabled: false,
		Secret:  RedactedSecretMask,
	})
	if err != nil {
		t.Fatalf("SetConfig masked secret: %v", err)
	}
	if updatedMask.Secret != "super-secret-value" || !updatedMask.HasSecret {
		t.Fatalf("expected masked secret update to preserve existing secret, got %+v", updatedMask)
	}

	// Delivery cap at 50 + concurrent writes under -race
	var wg sync.WaitGroup
	for i := 0; i < 65; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, recErr := store.RecordDelivery(wsID, Delivery{
				Provider:  ProviderGitHub,
				EventType: "issues.opened",
				Summary:   fmt.Sprintf("Delivery #%d", i),
				Status:    StatusProcessed,
			})
			if recErr != nil {
				t.Errorf("RecordDelivery %d: %v", i, recErr)
			}
		}()
	}
	wg.Wait()

	deliveries, err := store.ListDeliveries(wsID)
	if err != nil {
		t.Fatalf("ListDeliveries: %v", err)
	}
	if len(deliveries) != MaxDeliveries {
		t.Fatalf("expected %d deliveries capped, got %d", MaxDeliveries, len(deliveries))
	}
}

// Rejected deliveries are logged before authentication, with the event header as EventType.
func TestRecordDeliveryCapsHeaderSizedFields(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	huge := strings.Repeat("A", 1<<20)
	for i := 0; i < MaxDeliveries; i++ {
		if _, err := store.RecordDelivery("ws-1", Delivery{
			Provider:  ProviderGitHub,
			EventType: huge,
			Summary:   huge,
			Status:    StatusRejected,
		}); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(filepath.Join(dir, "webhooks", "ws-1.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > 256*1024 {
		t.Fatalf("delivery log grew to %d bytes from unauthenticated header data", info.Size())
	}
}

// Entries written before Delivery.Count existed load as count 0 and still coalesce correctly.
func TestRejectedCountBackwardCompatible(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	legacy := `{"config":{},"deliveries":[],"rejected":[{"id":"d1","provider":"github","actionTaken":"rejected_signature","receivedAt":"2024-01-01T00:00:00Z"}]}`
	if err := os.WriteFile(filepath.Join(dir, "webhooks", "ws.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordRejected("ws", Delivery{Provider: "github", ActionTaken: "rejected_signature"}); err != nil {
		t.Fatal(err)
	}
	list, err := store.ListDeliveries("ws")
	if err != nil || len(list) != 1 || list[0].Count != 2 {
		t.Fatalf("list = %+v, err = %v", list, err)
	}
	if raw, _ := json.Marshal(Delivery{ID: "x"}); strings.Contains(string(raw), "count") {
		t.Fatalf("count must be omitted when unset: %s", raw)
	}
}
