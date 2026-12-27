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

	"github.com/Zenit-Hosting-de/zenit-ops/internal/secretvault"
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

func TestStoreSecretEncryptionLegacyAndDeliveryID(t *testing.T) {
	t.Run("encrypts secret at rest and avoids double encryption on RecordDelivery", func(t *testing.T) {
		dataDir := t.TempDir()
		store, err := NewStore(dataDir)
		if err != nil {
			t.Fatalf("NewStore: %v", err)
		}
		const wsID = "ws-enc"
		const plainSecret = "whsec_ultra_secret_9876"

		saved, err := store.SetConfig(wsID, Config{
			Enabled: true,
			Secret:  plainSecret,
		})
		if err != nil {
			t.Fatalf("SetConfig: %v", err)
		}
		if saved.Secret != plainSecret || !saved.HasSecret {
			t.Fatalf("expected SetConfig to return plaintext secret, got %+v", saved)
		}

		filePath := filepath.Join(dataDir, "webhooks", wsID+".json")
		readRawSecret := func() string {
			t.Helper()
			raw, readErr := os.ReadFile(filePath)
			if readErr != nil {
				t.Fatalf("read webhook file: %v", readErr)
			}
			if strings.Contains(string(raw), plainSecret) {
				t.Fatalf("expected plaintext secret to be absent on disk, got: %s", string(raw))
			}
			var disk workspaceState
			if unmarshalErr := json.Unmarshal(raw, &disk); unmarshalErr != nil {
				t.Fatalf("unmarshal webhook file: %v", unmarshalErr)
			}
			if !strings.HasPrefix(disk.Config.Secret, secretvault.EncryptedPrefix) {
				t.Fatalf("expected %q prefix on disk, got %q", secretvault.EncryptedPrefix, disk.Config.Secret)
			}
			return disk.Config.Secret
		}

		firstEnc := readRawSecret()

		// RecordDelivery must decrypt before saving and never double-encrypt.
		if _, err := store.RecordDelivery(wsID, Delivery{
			DeliveryID: "  gh-deliv-001  ",
			Provider:   ProviderGitHub,
			EventType:  "issues.opened",
			Summary:    "Test delivery",
			Status:     StatusProcessed,
		}); err != nil {
			t.Fatalf("RecordDelivery: %v", err)
		}

		secondEnc := readRawSecret()
		if secondEnc == firstEnc {
			// Fresh GCM nonce is expected; ensure it decrypts cleanly in a fresh Store.
			t.Logf("note: encrypted secret value matched previous ciphertext")
		}

		reopened, err := NewStore(dataDir)
		if err != nil {
			t.Fatalf("NewStore reopen: %v", err)
		}
		got, err := reopened.GetConfig(wsID)
		if err != nil {
			t.Fatalf("GetConfig after reopen: %v", err)
		}
		if got.Secret != plainSecret || !got.HasSecret {
			t.Fatalf("expected decrypted plaintext secret %q after reopen, got %+v", plainSecret, got)
		}

		// HasDeliveryID exact trimmed matching and negative cases.
		if !reopened.HasDeliveryID(wsID, "gh-deliv-001") {
			t.Fatalf("expected HasDeliveryID to match trimmed delivery ID")
		}
		if !reopened.HasDeliveryID(wsID, "  gh-deliv-001 ") {
			t.Fatalf("expected HasDeliveryID to trim query ID")
		}
		if reopened.HasDeliveryID(wsID, "gh-deliv-002") {
			t.Fatalf("expected HasDeliveryID false for unknown ID")
		}
		if reopened.HasDeliveryID(wsID, "   ") {
			t.Fatalf("expected HasDeliveryID false for empty/whitespace ID")
		}
		if reopened.HasDeliveryID("other-ws", "gh-deliv-001") {
			t.Fatalf("expected HasDeliveryID false for other workspace")
		}
		if reopened.HasDeliveryID("../bad", "gh-deliv-001") {
			t.Fatalf("expected HasDeliveryID false for invalid workspace ID")
		}
	})

	t.Run("reloads legacy plaintext secret without creating vault key", func(t *testing.T) {
		dataDir := t.TempDir()
		storeDir := filepath.Join(dataDir, "webhooks")
		if err := os.MkdirAll(storeDir, 0o700); err != nil {
			t.Fatalf("mkdir webhooks: %v", err)
		}
		const wsID = "ws-legacy"
		const legacySecret = "legacy-plain-secret"
		legacyJSON := fmt.Sprintf(`{"config":{"enabled":true,"secret":%q,"hasSecret":true},"deliveries":[{"id":"d1","deliveryId":"legacy-1","workspaceId":%q,"provider":"github","eventType":"push","summary":"legacy","status":"processed"}]}`, legacySecret, wsID)
		if err := os.WriteFile(filepath.Join(storeDir, wsID+".json"), []byte(legacyJSON), 0o600); err != nil {
			t.Fatalf("write legacy json: %v", err)
		}

		store, err := NewStore(dataDir)
		if err != nil {
			t.Fatalf("NewStore: %v", err)
		}
		cfg, err := store.GetConfig(wsID)
		if err != nil {
			t.Fatalf("GetConfig legacy: %v", err)
		}
		if cfg.Secret != legacySecret || !cfg.HasSecret {
			t.Fatalf("expected legacy plaintext secret %q, got %+v", legacySecret, cfg)
		}
		if !store.HasDeliveryID(wsID, "legacy-1") {
			t.Fatalf("expected legacy delivery ID lookup to succeed")
		}

		keyPath := filepath.Join(dataDir, "keys", secretvault.KeyFileName)
		if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
			t.Fatalf("expected %s NOT to be created on legacy plaintext read, stat err=%v", keyPath, err)
		}
	})
}

func TestStoreFilePathSanitizesTraversal(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	p := store.filePath("../../escape")
	if filepath.Dir(p) != filepath.Clean(store.dir) {
		t.Fatalf("expected sanitized path inside %q, got %q", store.dir, p)
	}
}
