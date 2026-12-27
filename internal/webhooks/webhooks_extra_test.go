package webhooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/secretvault"
)

func TestVerifyGitHubSignatureEdgeCases(t *testing.T) {
	secret := "whsec_edge_case_secret"
	body := []byte(`{"action":"opened","number":7}`)
	validSig := signGitHub(secret, body)
	validHex := strings.TrimPrefix(validSig, "sha256=")
	emptyBodySig := signGitHub(secret, nil)

	// Flip the least-significant nibble of the last hex byte.
	lastByte := validHex[len(validHex)-1]
	flipped := "0"
	if lastByte == '0' {
		flipped = "1"
	}
	oneBitOff := "sha256=" + validHex[:len(validHex)-1] + flipped

	cases := []struct {
		name   string
		secret string
		body   []byte
		header string
		want   bool
	}{
		{name: "exact valid signature", secret: secret, body: body, header: validSig, want: true},
		{name: "uppercase prefix", secret: secret, body: body, header: "SHA256=" + validHex, want: true},
		{name: "uppercase hex digest", secret: secret, body: body, header: "sha256=" + strings.ToUpper(validHex), want: true},
		{name: "surrounding whitespace", secret: secret, body: body, header: "  " + validSig + " \t\n", want: true},
		{name: "whitespace after prefix", secret: secret, body: body, header: "sha256= " + validHex, want: true},
		{name: "empty body valid signature", secret: secret, body: []byte{}, header: emptyBodySig, want: true},
		{name: "empty header", secret: secret, body: body, header: "", want: false},
		{name: "whitespace header", secret: secret, body: body, header: "   ", want: false},
		{name: "prefix only", secret: secret, body: body, header: "sha256=", want: false},
		{name: "prefix with whitespace only", secret: secret, body: body, header: "sha256=   ", want: false},
		{name: "non-hex characters", secret: secret, body: body, header: "sha256=" + strings.Repeat("z", 64), want: false},
		{name: "valid hex 31 bytes", secret: secret, body: body, header: "sha256=" + validHex[:62], want: false},
		{name: "valid hex 33 bytes", secret: secret, body: body, header: "sha256=" + validHex + "aa", want: false},
		{name: "single nibble flipped", secret: secret, body: body, header: oneBitOff, want: false},
		{name: "missing prefix", secret: secret, body: body, header: validHex, want: false},
		{name: "sha1 prefix", secret: secret, body: body, header: "sha1=" + validHex, want: false},
		{name: "empty secret", secret: "", body: body, header: validSig, want: false},
		{name: "tampered body", secret: secret, body: []byte(`{"action":"closed","number":7}`), header: validSig, want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := VerifyGitHubSignature(tc.secret, tc.body, tc.header); got != tc.want {
				t.Fatalf("VerifyGitHubSignature(%q) = %v, want %v", tc.header, got, tc.want)
			}
		})
	}
}

func TestVerifyGitLabTokenEdgeCases(t *testing.T) {
	cases := []struct {
		name   string
		secret string
		token  string
		want   bool
	}{
		{name: "exact match", secret: "tok_abc", token: "tok_abc", want: true},
		{name: "both empty", secret: "", token: "", want: false},
		{name: "empty secret", secret: "", token: "tok_abc", want: false},
		{name: "empty token", secret: "tok_abc", token: "", want: false},
		{name: "length mismatch", secret: "tok_abc", token: "tok_abcd", want: false},
		{name: "single char mismatch", secret: "tok_abc", token: "tok_abd", want: false},
		{name: "leading whitespace rejected", secret: "tok_abc", token: " tok_abc", want: false},
		{name: "trailing whitespace rejected", secret: "tok_abc", token: "tok_abc ", want: false},
		{name: "case sensitive", secret: "Tok_Abc", token: "tok_abc", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := VerifyGitLabToken(tc.secret, tc.token); got != tc.want {
				t.Fatalf("VerifyGitLabToken(%q, %q) = %v, want %v", tc.secret, tc.token, got, tc.want)
			}
		})
	}
}

func TestConfigRedactedAndMatchesLabelFilterEdgeCases(t *testing.T) {
	emptyRedacted := (Config{Secret: "   ", HasSecret: true}).Redacted()
	if emptyRedacted.Secret != "" || emptyRedacted.HasSecret {
		t.Fatalf("expected whitespace secret to redact to empty/false, got %+v", emptyRedacted)
	}

	setRedacted := (Config{Secret: "real-secret", HasSecret: false}).Redacted()
	if setRedacted.Secret != RedactedSecretMask || !setRedacted.HasSecret {
		t.Fatalf("expected non-empty secret to redact to mask/true, got %+v", setRedacted)
	}

	ev := ParsedEvent{Labels: []string{"  Bug  ", "AutoPilot"}}
	cases := []struct {
		filter string
		want   bool
	}{
		{"", true},
		{"   ", true},
		{" , bug , , feature ", true},
		{"autopilot", true},
		{"wontfix,  AUTOPILOT  ", true},
		{" , , ", false},
		{"enhancement, docs", false},
	}
	for _, tc := range cases {
		if got := ev.MatchesLabelFilter(tc.filter); got != tc.want {
			t.Fatalf("MatchesLabelFilter(%q) = %v, want %v", tc.filter, got, tc.want)
		}
	}

	noLabels := ParsedEvent{}
	if noLabels.MatchesLabelFilter("bug") {
		t.Fatalf("expected event without labels not to match non-empty filter")
	}
}

func TestParseEventErrorsAndProviderNormalization(t *testing.T) {
	if _, err := ParseEvent("bitbucket", "push", []byte(`{}`)); err == nil {
		t.Fatalf("expected error for unsupported provider")
	}
	if _, err := ParseEvent("  ", "push", []byte(`{}`)); err == nil {
		t.Fatalf("expected error for blank provider")
	}
	if _, err := ParseEvent("github", "issues", []byte(`{bad-json`)); err == nil {
		t.Fatalf("expected error for invalid GitHub JSON")
	}
	if _, err := ParseEvent("gitlab", "Issue Hook", []byte(`{bad-json`)); err == nil {
		t.Fatalf("expected error for invalid GitLab JSON")
	}

	evGH, err := ParseEvent("  GiThUb  ", "  ping  ", []byte(`{"repository":{"full_name":" zenit/ops "}}`))
	if err != nil {
		t.Fatalf("ParseEvent normalized GitHub: %v", err)
	}
	if evGH.Provider != ProviderGitHub || evGH.Kind != KindOther || evGH.Title != "ping" || evGH.Repo != "zenit/ops" {
		t.Fatalf("unexpected GitHub ping event: %+v", evGH)
	}

	evGL, err := ParseEvent("  GitLab ", "   ", []byte(`{"object_kind":"tag_push","user":{"name":"Carol"}}`))
	if err != nil {
		t.Fatalf("ParseEvent normalized GitLab: %v", err)
	}
	if evGL.Provider != ProviderGitLab || evGL.Kind != KindOther || evGL.Title != "tag_push" || evGL.Author != "Carol" {
		t.Fatalf("unexpected GitLab fallback event: %+v", evGL)
	}
}

func TestParseEventGitHubEdgeCases(t *testing.T) {
	t.Run("issue appends new label and deduplicates case-insensitively", func(t *testing.T) {
		addPayload := []byte(`{
			"action": "  Labeled ",
			"label": {"name": "  urgent  "},
			"issue": {
				"number": 12,
				"title": "  Outage  ",
				"body": "  Body  ",
				"state": " OPEN ",
				"html_url": " https://github.com/zenit/ops/issues/12 ",
				"user": {"login": " alice "},
				"labels": [{"name": "bug"}, {"name": "   "}]
			}
		}`)
		ev, err := ParseEvent(ProviderGitHub, "Issues", addPayload)
		if err != nil {
			t.Fatalf("ParseEvent issue add label: %v", err)
		}
		if ev.Action != "labeled" || ev.Status != "open" || ev.Author != "alice" || ev.Title != "Outage" || ev.Description != "Body" {
			t.Fatalf("unexpected issue fields: %+v", ev)
		}
		wantLabels := []string{"bug", "urgent"}
		if !reflect.DeepEqual(ev.Labels, wantLabels) {
			t.Fatalf("labels = %v, want %v", ev.Labels, wantLabels)
		}

		dupPayload := []byte(`{
			"action": "labeled",
			"label": {"name": "BUG"},
			"issue": {"number": 13, "labels": [{"name": "bug"}]}
		}`)
		dupEv, err := ParseEvent(ProviderGitHub, "issues", dupPayload)
		if err != nil {
			t.Fatalf("ParseEvent issue dup label: %v", err)
		}
		if !reflect.DeepEqual(dupEv.Labels, []string{"bug"}) {
			t.Fatalf("expected case-insensitive dedup of labels, got %v", dupEv.Labels)
		}
	})

	t.Run("pull_request full metadata and blank label skipped", func(t *testing.T) {
		payload := []byte(`{
			"action": "synchronize",
			"pull_request": {
				"number": 88,
				"title": "Update deps",
				"body": "Bumps minor versions",
				"state": "OPEN",
				"html_url": "https://github.com/zenit/ops/pull/88",
				"head": {"ref": "chore/deps"},
				"user": {"login": "dependabot"},
				"labels": [{"name": "deps"}, {"name": ""}]
			}
		}`)
		ev, err := ParseEvent(ProviderGitHub, "pull_request", payload)
		if err != nil {
			t.Fatalf("ParseEvent PR: %v", err)
		}
		if ev.Description != "Bumps minor versions" || ev.Status != "open" || ev.Author != "dependabot" || ev.Branch != "chore/deps" {
			t.Fatalf("unexpected PR metadata: %+v", ev)
		}
		if !reflect.DeepEqual(ev.Labels, []string{"deps"}) {
			t.Fatalf("unexpected PR labels: %v", ev.Labels)
		}
	})

	t.Run("workflow_run fallback status and cancelled normalization", func(t *testing.T) {
		inProgress := []byte(`{"workflow_run":{"name":"Build","run_number":3,"status":"IN_PROGRESS","conclusion":"","head_branch":"dev","html_url":"https://example.com/run/3"}}`)
		ev, err := ParseEvent(ProviderGitHub, "workflow_run", inProgress)
		if err != nil {
			t.Fatalf("ParseEvent workflow_run in_progress: %v", err)
		}
		if ev.Kind != KindPipeline || ev.Status != "in_progress" || ev.Number != 3 || ev.Title != "Build" {
			t.Fatalf("unexpected workflow_run in_progress: %+v", ev)
		}

		cancelled := []byte(`{"workflow_run":{"name":"Build","conclusion":"cancelled","status":"completed"}}`)
		ev2, err := ParseEvent(ProviderGitHub, "workflow_run", cancelled)
		if err != nil {
			t.Fatalf("ParseEvent workflow_run cancelled: %v", err)
		}
		if ev2.Status != "canceled" {
			t.Fatalf("expected canceled status, got %q", ev2.Status)
		}
	})

	t.Run("check_suite and check_run", func(t *testing.T) {
		csPayload := []byte(`{"check_suite":{"status":"completed","conclusion":"failure","head_branch":"main","url":"https://example.com/cs/1"}}`)
		csEv, err := ParseEvent(ProviderGitHub, "check_suite", csPayload)
		if err != nil {
			t.Fatalf("ParseEvent check_suite: %v", err)
		}
		if csEv.Kind != KindPipeline || csEv.Title != "Check Suite" || csEv.Branch != "main" || csEv.Status != "failed" || csEv.URL != "https://example.com/cs/1" {
			t.Fatalf("unexpected check_suite event: %+v", csEv)
		}

		crPayload := []byte(`{"check_run":{"name":"unit-tests","status":"completed","conclusion":"success","html_url":"https://example.com/cr/2","check_suite":{"head_branch":"feat/x"}}}`)
		crEv, err := ParseEvent(ProviderGitHub, "check_run", crPayload)
		if err != nil {
			t.Fatalf("ParseEvent check_run: %v", err)
		}
		if crEv.Kind != KindPipeline || crEv.Title != "unit-tests" || crEv.Branch != "feat/x" || crEv.Status != "success" || crEv.URL != "https://example.com/cr/2" {
			t.Fatalf("unexpected check_run event: %+v", crEv)
		}
	})

	t.Run("push branch ref tag ref and multiline commit message", func(t *testing.T) {
		payload := []byte(`{
			"ref": "refs/heads/release/v1",
			"compare": "https://github.com/zenit/ops/compare/a...b",
			"head_commit": {"message": "  First line \r\nSecond line\nThird line"}
		}`)
		ev, err := ParseEvent(ProviderGitHub, "push", payload)
		if err != nil {
			t.Fatalf("ParseEvent push: %v", err)
		}
		if ev.Kind != KindPush || ev.Branch != "release/v1" || ev.Title != "First line" || ev.URL != "https://github.com/zenit/ops/compare/a...b" {
			t.Fatalf("unexpected push event: %+v", ev)
		}

		tagPayload := []byte(`{"ref":"refs/tags/v1.0.0","head_commit":{"message":"Release v1.0.0"}}`)
		tagEv, err := ParseEvent(ProviderGitHub, "push", tagPayload)
		if err != nil {
			t.Fatalf("ParseEvent tag push: %v", err)
		}
		if tagEv.Branch != "refs/tags/v1.0.0" || tagEv.Title != "Release v1.0.0" {
			t.Fatalf("unexpected tag push event: %+v", tagEv)
		}
	})
}

func TestParseEventGitLabEdgeCases(t *testing.T) {
	t.Run("action normalizations and object_kind fallback", func(t *testing.T) {
		cases := []struct {
			rawAction string
			want      string
		}{
			{"open", "opened"},
			{"reopen", "reopened"},
			{"close", "closed"},
			{"merge", "merged"},
			{"update", "updated"},
			{"  Approved ", "approved"},
			{"", ""},
		}
		for _, tc := range cases {
			payload := fmt.Sprintf(`{"object_kind":"issue","object_attributes":{"iid":1,"action":%q}}`, tc.rawAction)
			ev, err := ParseEvent(ProviderGitLab, "", []byte(payload))
			if err != nil {
				t.Fatalf("ParseEvent action %q: %v", tc.rawAction, err)
			}
			if ev.Kind != KindIssue || ev.Action != tc.want {
				t.Fatalf("action %q -> (%s, %q), want (issue, %q)", tc.rawAction, ev.Kind, ev.Action, tc.want)
			}
		}
	})

	t.Run("merge_request matched by header with labels and author name fallback", func(t *testing.T) {
		payload := []byte(`{
			"user": {"name": "Dana"},
			"labels": [{"title": "  backend "}, {"title": ""}],
			"object_attributes": {
				"iid": 21,
				"title": "Fix race",
				"description": "Adds mutex",
				"action": "merge",
				"state": "merged",
				"source_branch": "fix/race",
				"url": "https://gitlab.example.com/mr/21"
			}
		}`)
		ev, err := ParseEvent(ProviderGitLab, "Merge Request Hook", payload)
		if err != nil {
			t.Fatalf("ParseEvent gitlab MR: %v", err)
		}
		if ev.Kind != KindPullRequest || ev.Action != "merged" || ev.Author != "Dana" || ev.Description != "Adds mutex" || ev.Status != "merged" {
			t.Fatalf("unexpected gitlab MR: %+v", ev)
		}
		if !reflect.DeepEqual(ev.Labels, []string{"backend"}) {
			t.Fatalf("unexpected gitlab MR labels: %v", ev.Labels)
		}
	})

	t.Run("pipeline explicit url trailing slash and empty branch", func(t *testing.T) {
		explicit := []byte(`{
			"object_kind": "pipeline",
			"project": {"web_url": "https://gitlab.example.com/zenit/ops/"},
			"object_attributes": {"id": 42, "status": "cancelled", "url": "https://custom.example.com/p/42"}
		}`)
		ev, err := ParseEvent(ProviderGitLab, "Pipeline Hook", explicit)
		if err != nil {
			t.Fatalf("ParseEvent gitlab pipeline explicit url: %v", err)
		}
		if ev.URL != "https://custom.example.com/p/42" || ev.Title != "Pipeline #42" || ev.Status != "canceled" {
			t.Fatalf("unexpected pipeline event: %+v", ev)
		}

		derived := []byte(`{
			"object_kind": "pipeline",
			"project": {"web_url": "https://gitlab.example.com/zenit/ops///"},
			"object_attributes": {"id": 43, "ref": "main", "status": "success"}
		}`)
		ev2, err := ParseEvent(ProviderGitLab, "", derived)
		if err != nil {
			t.Fatalf("ParseEvent gitlab pipeline derived url: %v", err)
		}
		if ev2.URL != "https://gitlab.example.com/zenit/ops/-/pipelines/43" || ev2.Title != "Pipeline #43 (main)" || ev2.Status != "success" {
			t.Fatalf("unexpected derived pipeline event: %+v", ev2)
		}
	})

	t.Run("push uses last commit and handles zero commits", func(t *testing.T) {
		multi := []byte(`{
			"object_kind": "push",
			"ref": "refs/heads/main",
			"commits": [
				{"message": "old commit", "url": "https://gitlab.example.com/c/1"},
				{"message": "latest commit\nmore details", "url": " https://gitlab.example.com/c/2 "}
			]
		}`)
		ev, err := ParseEvent(ProviderGitLab, "Push Hook", multi)
		if err != nil {
			t.Fatalf("ParseEvent gitlab push: %v", err)
		}
		if ev.Kind != KindPush || ev.Branch != "main" || ev.Title != "latest commit" || ev.URL != "https://gitlab.example.com/c/2" {
			t.Fatalf("unexpected gitlab push: %+v", ev)
		}

		empty := []byte(`{"object_kind":"push","ref":"refs/heads/empty","commits":[]}`)
		evEmpty, err := ParseEvent(ProviderGitLab, "", empty)
		if err != nil {
			t.Fatalf("ParseEvent gitlab empty push: %v", err)
		}
		if evEmpty.Kind != KindPush || evEmpty.Branch != "empty" || evEmpty.Title != "" || evEmpty.URL != "" {
			t.Fatalf("unexpected gitlab empty push: %+v", evEmpty)
		}
	})

	t.Run("other event header takes precedence over object_kind", func(t *testing.T) {
		ev, err := ParseEvent(ProviderGitLab, "  Note Hook ", []byte(`{"object_kind":"note"}`))
		if err != nil {
			t.Fatalf("ParseEvent gitlab note: %v", err)
		}
		if ev.Kind != KindOther || ev.Title != "Note Hook" {
			t.Fatalf("unexpected gitlab note event: %+v", ev)
		}
	})
}

func TestStoreValidationAndErrorPaths(t *testing.T) {
	if _, err := NewStore(""); err == nil {
		t.Fatalf("expected error for empty dataDir")
	}
	if _, err := NewStore("   "); err == nil {
		t.Fatalf("expected error for whitespace dataDir")
	}

	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker file: %v", err)
	}
	if _, err := NewStore(blocker); err == nil {
		t.Fatalf("expected error when dataDir is a regular file")
	}

	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	invalidIDs := []string{"", "   ", "a/b", `a\b`, "a..b", "bad\x00id"}
	for _, id := range invalidIDs {
		if _, err := store.GetConfig(id); !errors.Is(err, ErrInvalidWorkspaceID) {
			t.Fatalf("GetConfig(%q) err = %v, want ErrInvalidWorkspaceID", id, err)
		}
		if _, err := store.SetConfig(id, Config{Enabled: true}); !errors.Is(err, ErrInvalidWorkspaceID) {
			t.Fatalf("SetConfig(%q) err = %v, want ErrInvalidWorkspaceID", id, err)
		}
		if _, err := store.RecordDelivery(id, Delivery{}); !errors.Is(err, ErrInvalidWorkspaceID) {
			t.Fatalf("RecordDelivery(%q) err = %v, want ErrInvalidWorkspaceID", id, err)
		}
		if _, err := store.ListDeliveries(id); !errors.Is(err, ErrInvalidWorkspaceID) {
			t.Fatalf("ListDeliveries(%q) err = %v, want ErrInvalidWorkspaceID", id, err)
		}
		if store.HasDeliveryID(id, "deliv-1") {
			t.Fatalf("HasDeliveryID(%q) = true, want false", id)
		}
	}

	// Whitespace-only file and null deliveries field should load cleanly with empty slice.
	if err := os.WriteFile(store.filePath("ws-blank"), []byte("  \n\t "), 0o600); err != nil {
		t.Fatalf("write ws-blank: %v", err)
	}
	if got, err := store.ListDeliveries("ws-blank"); err != nil || len(got) != 0 || got == nil {
		t.Fatalf("ws-blank ListDeliveries = (%#v, %v), want empty slice", got, err)
	}
	if err := os.WriteFile(store.filePath("ws-null"), []byte(`{"config":{"enabled":true},"deliveries":null}`), 0o600); err != nil {
		t.Fatalf("write ws-null: %v", err)
	}
	if got, err := store.ListDeliveries("ws-null"); err != nil || len(got) != 0 || got == nil {
		t.Fatalf("ws-null ListDeliveries = (%#v, %v), want empty slice", got, err)
	}

	// Corrupt JSON triggers decode error on all operations.
	if err := os.WriteFile(store.filePath("ws-badjson"), []byte("{not-json"), 0o600); err != nil {
		t.Fatalf("write ws-badjson: %v", err)
	}
	if _, err := store.GetConfig("ws-badjson"); err == nil {
		t.Fatalf("expected GetConfig decode error")
	}
	if _, err := store.SetConfig("ws-badjson", Config{}); err == nil {
		t.Fatalf("expected SetConfig decode error")
	}
	if _, err := store.RecordDelivery("ws-badjson", Delivery{}); err == nil {
		t.Fatalf("expected RecordDelivery decode error")
	}
	if _, err := store.ListDeliveries("ws-badjson"); err == nil {
		t.Fatalf("expected ListDeliveries decode error")
	}
	if store.HasDeliveryID("ws-badjson", "d1") {
		t.Fatalf("expected HasDeliveryID false on corrupt state")
	}

	// Directory at target file path triggers read error (non-ENOENT) and saveLocked atomic write error.
	dirAsFile := store.filePath("ws-dir")
	if err := os.MkdirAll(dirAsFile, 0o700); err != nil {
		t.Fatalf("mkdir ws-dir: %v", err)
	}
	if _, err := store.GetConfig("ws-dir"); err == nil {
		t.Fatalf("expected GetConfig read error when state path is a directory")
	}
	if err := store.saveLocked("ws-dir", workspaceState{}); err == nil {
		t.Fatalf("expected saveLocked write error when state path is a directory")
	}
	if _, err := store.SetConfig("ws-dir", Config{Enabled: true}); err == nil {
		t.Fatalf("expected SetConfig error when state path is a directory")
	}

	// Corrupted ciphertext triggers vault decrypt error.
	if _, err := store.SetConfig("ws-corrupt-sec", Config{Enabled: true, Secret: "initial"}); err != nil {
		t.Fatalf("SetConfig ws-corrupt-sec: %v", err)
	}
	corruptJSON := fmt.Sprintf(`{"config":{"enabled":true,"secret":%q,"hasSecret":true},"deliveries":[]}`, secretvault.EncryptedPrefix+"!!!not-base64!!!")
	if err := os.WriteFile(store.filePath("ws-corrupt-sec"), []byte(corruptJSON), 0o600); err != nil {
		t.Fatalf("write ws-corrupt-sec: %v", err)
	}
	if _, err := store.GetConfig("ws-corrupt-sec"); err == nil {
		t.Fatalf("expected decrypt error on GetConfig")
	}
	if _, err := store.RecordDelivery("ws-corrupt-sec", Delivery{DeliveryID: "x"}); err == nil {
		t.Fatalf("expected decrypt error on RecordDelivery")
	}
	if store.HasDeliveryID("ws-corrupt-sec", "x") {
		t.Fatalf("expected HasDeliveryID false when secret cannot be decrypted")
	}
}

func TestStoreDeliveryPruningOrderAndCopyIsolation(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	const wsID = "ws-prune"

	fixedTime := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	explicit, err := store.RecordDelivery(wsID, Delivery{
		ID:         "custom-id-0",
		DeliveryID: "ext-0",
		Provider:   ProviderGitHub,
		EventType:  "push",
		Summary:    "delivery 0",
		Status:     StatusProcessed,
		ReceivedAt: fixedTime,
	})
	if err != nil {
		t.Fatalf("RecordDelivery explicit: %v", err)
	}
	if explicit.ID != "custom-id-0" || !explicit.ReceivedAt.Equal(fixedTime) || explicit.WorkspaceID != wsID {
		t.Fatalf("expected explicit ID and ReceivedAt to be preserved, got %+v", explicit)
	}

	total := MaxDeliveries + 5
	for i := 1; i < total; i++ {
		rec, recErr := store.RecordDelivery(wsID, Delivery{
			DeliveryID: fmt.Sprintf("ext-%d", i),
			Provider:   ProviderGitHub,
			EventType:  "issues.opened",
			Summary:    fmt.Sprintf("delivery %d", i),
			Status:     StatusProcessed,
		})
		if recErr != nil {
			t.Fatalf("RecordDelivery %d: %v", i, recErr)
		}
		if !strings.HasPrefix(rec.ID, "whd_") || rec.ReceivedAt.IsZero() {
			t.Fatalf("expected generated ID and timestamp, got %+v", rec)
		}
	}

	list, err := store.ListDeliveries(wsID)
	if err != nil {
		t.Fatalf("ListDeliveries: %v", err)
	}
	if len(list) != MaxDeliveries {
		t.Fatalf("len(list) = %d, want %d", len(list), MaxDeliveries)
	}
	// Newest first: ext-54 down to ext-5; ext-0..ext-4 pruned.
	if list[0].DeliveryID != fmt.Sprintf("ext-%d", total-1) {
		t.Fatalf("newest delivery = %q, want ext-%d", list[0].DeliveryID, total-1)
	}
	if list[len(list)-1].DeliveryID != "ext-5" {
		t.Fatalf("oldest retained delivery = %q, want ext-5", list[len(list)-1].DeliveryID)
	}
	for i := 0; i < 5; i++ {
		if store.HasDeliveryID(wsID, fmt.Sprintf("ext-%d", i)) {
			t.Fatalf("expected pruned delivery ext-%d to be absent", i)
		}
	}
	for i := 5; i < total; i++ {
		if !store.HasDeliveryID(wsID, fmt.Sprintf("ext-%d", i)) {
			t.Fatalf("expected retained delivery ext-%d to be present", i)
		}
	}

	// Mutating the returned slice must not affect persisted state.
	list[0].Summary = "mutated"
	list2, err := store.ListDeliveries(wsID)
	if err != nil {
		t.Fatalf("ListDeliveries second call: %v", err)
	}
	if list2[0].Summary == "mutated" {
		t.Fatalf("expected ListDeliveries to return a defensive copy")
	}

	// Direct saveLocked pruning guard and nil-deliveries initialization.
	oversized := make([]Delivery, MaxDeliveries+10)
	for i := range oversized {
		oversized[i] = Delivery{ID: fmt.Sprintf("d-%d", i), DeliveryID: fmt.Sprintf("bulk-%d", i)}
	}
	store.mu.Lock()
	err = store.saveLocked("ws-direct", workspaceState{
		Config:     Config{Enabled: true, Secret: "   "},
		Deliveries: oversized,
	})
	store.mu.Unlock()
	if err != nil {
		t.Fatalf("saveLocked oversized: %v", err)
	}
	bulk, err := store.ListDeliveries("ws-direct")
	if err != nil {
		t.Fatalf("ListDeliveries ws-direct: %v", err)
	}
	if len(bulk) != MaxDeliveries || bulk[0].DeliveryID != "bulk-0" || bulk[MaxDeliveries-1].DeliveryID != fmt.Sprintf("bulk-%d", MaxDeliveries-1) {
		t.Fatalf("unexpected direct saveLocked pruning result: len=%d first=%q last=%q", len(bulk), bulk[0].DeliveryID, bulk[len(bulk)-1].DeliveryID)
	}
	cfgDirect, err := store.GetConfig("ws-direct")
	if err != nil {
		t.Fatalf("GetConfig ws-direct: %v", err)
	}
	if cfgDirect.Secret != "" || cfgDirect.HasSecret {
		t.Fatalf("expected whitespace secret cleared on saveLocked, got %+v", cfgDirect)
	}
	store.mu.Lock()
	err = store.saveLocked("ws-nildeliv", workspaceState{Config: Config{Enabled: false}, Deliveries: nil})
	store.mu.Unlock()
	if err != nil {
		t.Fatalf("saveLocked nil deliveries: %v", err)
	}
	nilList, err := store.ListDeliveries("ws-nildeliv")
	if err != nil || len(nilList) != 0 {
		t.Fatalf("ListDeliveries ws-nildeliv = (%v, %v), want empty", nilList, err)
	}
}

func TestStoreEncryptedSecretRoundTripAndClear(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	const wsID = "ws-rotate"

	// Set initial secret with surrounding whitespace and label filter whitespace.
	c1, err := store.SetConfig(wsID, Config{
		Enabled:          true,
		Secret:           "  secret-one  ",
		IssueLabelFilter: "  bug, triage  ",
	})
	if err != nil {
		t.Fatalf("SetConfig #1: %v", err)
	}
	if c1.Secret != "secret-one" || !c1.HasSecret || c1.IssueLabelFilter != "bug, triage" {
		t.Fatalf("unexpected config #1: %+v", c1)
	}

	raw1, err := os.ReadFile(store.filePath(wsID))
	if err != nil {
		t.Fatalf("read file #1: %v", err)
	}
	if strings.Contains(string(raw1), "secret-one") {
		t.Fatalf("plaintext secret-one leaked to disk")
	}

	// Preserve secret when passing whitespace or RedactedSecretMask.
	c2, err := store.SetConfig(wsID, Config{Enabled: true, Secret: "   ", IssueLabelFilter: "autopilot"})
	if err != nil {
		t.Fatalf("SetConfig #2: %v", err)
	}
	if c2.Secret != "secret-one" || !c2.HasSecret || c2.IssueLabelFilter != "autopilot" {
		t.Fatalf("expected secret-one preserved on whitespace update, got %+v", c2)
	}

	// Rotate to secret-two, reopen fresh Store, verify decryption and HMAC usability.
	if _, err := store.SetConfig(wsID, Config{Enabled: true, Secret: "secret-two"}); err != nil {
		t.Fatalf("SetConfig rotate: %v", err)
	}
	raw2, err := os.ReadFile(store.filePath(wsID))
	if err != nil {
		t.Fatalf("read file #2: %v", err)
	}
	if strings.Contains(string(raw2), "secret-one") || strings.Contains(string(raw2), "secret-two") {
		t.Fatalf("plaintext secret leaked after rotation")
	}
	var disk workspaceState
	if err := json.Unmarshal(raw2, &disk); err != nil {
		t.Fatalf("unmarshal rotated disk state: %v", err)
	}
	if !strings.HasPrefix(disk.Config.Secret, secretvault.EncryptedPrefix) || !disk.Config.HasSecret {
		t.Fatalf("expected encrypted secret with prefix, got %+v", disk.Config)
	}

	reopened, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore reopen: %v", err)
	}
	got, err := reopened.GetConfig(wsID)
	if err != nil {
		t.Fatalf("GetConfig reopened: %v", err)
	}
	if got.Secret != "secret-two" || !got.HasSecret {
		t.Fatalf("expected secret-two after reopen, got %+v", got)
	}
	payload := []byte(`{"ping":true}`)
	mac := hmac.New(sha256.New, []byte(got.Secret))
	_, _ = mac.Write(payload)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if !VerifyGitHubSignature("secret-two", payload, sig) {
		t.Fatalf("expected decrypted secret to verify HMAC signature")
	}
}

func TestStoreConcurrentMixedAccess(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	const wsA = "ws-conc-a"
	const wsB = "ws-conc-b"
	const initialSecret = "conc-initial-secret"

	if _, err := store.SetConfig(wsA, Config{Enabled: true, Secret: initialSecret}); err != nil {
		t.Fatalf("SetConfig wsA: %v", err)
	}
	if _, err := store.SetConfig(wsB, Config{Enabled: false, Secret: "conc-b-secret"}); err != nil {
		t.Fatalf("SetConfig wsB: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		i := i
		wg.Add(4)

		go func() {
			defer wg.Done()
			if _, recErr := store.RecordDelivery(wsA, Delivery{
				DeliveryID: fmt.Sprintf("conc-%d", i),
				Provider:   ProviderGitHub,
				EventType:  "issues.opened",
				Summary:    fmt.Sprintf("item %d", i),
				Status:     StatusProcessed,
			}); recErr != nil {
				t.Errorf("RecordDelivery %d: %v", i, recErr)
			}
		}()

		go func() {
			defer wg.Done()
			if _, cfgErr := store.SetConfig(wsA, Config{
				Enabled:          true,
				Secret:           RedactedSecretMask,
				IssueLabelFilter: fmt.Sprintf("label-%d", i%3),
			}); cfgErr != nil {
				t.Errorf("SetConfig %d: %v", i, cfgErr)
			}
		}()

		go func() {
			defer wg.Done()
			cfg, cfgErr := store.GetConfig(wsA)
			if cfgErr != nil {
				t.Errorf("GetConfig %d: %v", i, cfgErr)
				return
			}
			if cfg.Secret != initialSecret || !cfg.HasSecret {
				t.Errorf("GetConfig %d saw corrupted secret: %+v", i, cfg)
			}
		}()

		go func() {
			defer wg.Done()
			if _, listErr := store.ListDeliveries(wsA); listErr != nil {
				t.Errorf("ListDeliveries %d: %v", i, listErr)
			}
			_ = store.HasDeliveryID(wsA, fmt.Sprintf("conc-%d", i))
			if store.HasDeliveryID(wsB, fmt.Sprintf("conc-%d", i)) {
				t.Errorf("delivery conc-%d leaked into wsB", i)
			}
		}()
	}
	wg.Wait()

	finalCfg, err := store.GetConfig(wsA)
	if err != nil {
		t.Fatalf("final GetConfig wsA: %v", err)
	}
	if finalCfg.Secret != initialSecret || !finalCfg.HasSecret {
		t.Fatalf("expected secret %q intact after concurrent access, got %+v", initialSecret, finalCfg)
	}
	finalDeliveries, err := store.ListDeliveries(wsA)
	if err != nil {
		t.Fatalf("final ListDeliveries wsA: %v", err)
	}
	if len(finalDeliveries) != 40 {
		t.Fatalf("expected 40 deliveries recorded on wsA, got %d", len(finalDeliveries))
	}
	cfgB, err := store.GetConfig(wsB)
	if err != nil {
		t.Fatalf("final GetConfig wsB: %v", err)
	}
	if cfgB.Secret != "conc-b-secret" || cfgB.Enabled {
		t.Fatalf("wsB state unexpectedly changed: %+v", cfgB)
	}
}
