package bus

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestBusPublishRedactsSecretsInSubscriberAndJSONL(t *testing.T) {
	logDir := t.TempDir()
	b := New(logDir)

	sub, unsub := b.Subscribe("ws-sec")
	defer unsub()

	secrets := []string{
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.signaturevalue123",
		"sk-proj-supersecretkey123456",
		"ghp_AbCdEfGhIjKlMnOpQrStUv",
		"glpat-abcdef1234567890",
		"myquerysecretvalue",
		"dbuser:dbpass99",
		"MIIEvgIBADANBgkqhkiG9w0BAQEFAASCBK",
	}

	msg := strings.Join([]string{
		"auth=Bearer " + secrets[0],
		"openai=" + secrets[1],
		"gh=" + secrets[2],
		"gl=" + secrets[3],
		"url=https://api.example.com/v1?api_key=" + secrets[4] + "&ok=1",
		"db=postgres://" + secrets[5] + "@db.internal:5432/app",
		"key=-----BEGIN RSA PRIVATE KEY-----\n" + secrets[6],
	}, " ")

	origData := map[string]any{
		"safe":   "hello-world",
		"header": "Authorization: Bearer " + secrets[0],
		"nested": map[string]any{
			"url":  "https://user:pass123@example.com/path?token=" + secrets[4],
			"list": []any{secrets[1], 42},
		},
		"strMap":   map[string]string{"gh": secrets[2]},
		"strSlice": []string{"gl=" + secrets[3], "plain"},
	}

	published := b.Publish(Event{
		WorkspaceID: "ws-sec",
		Provider:    "test",
		AgentName:   "agent",
		Type:        EventStdout,
		Message:     msg,
		Data:        origData,
	})

	// Ensure caller's map was not mutated in place.
	if got := origData["strMap"].(map[string]string)["gh"]; got != secrets[2] {
		t.Fatalf("caller Event.Data was mutated: got %q", got)
	}

	var gotSub Event
	select {
	case gotSub = <-sub:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for subscriber event")
	}

	rawJSONL, err := os.ReadFile(b.LogFilePath("ws-sec"))
	if err != nil {
		t.Fatalf("ReadFile JSONL: %v", err)
	}
	jsonlStr := string(rawJSONL)

	for _, sec := range secrets {
		if strings.Contains(published.Message, sec) {
			t.Errorf("returned Event.Message leaked secret %q: %s", sec, published.Message)
		}
		if strings.Contains(gotSub.Message, sec) {
			t.Errorf("subscriber Event.Message leaked secret %q: %s", sec, gotSub.Message)
		}
		if strings.Contains(jsonlStr, sec) {
			t.Errorf("JSONL log leaked secret %q: %s", sec, jsonlStr)
		}
	}
	for _, leaked := range []string{"user:pass123"} {
		if strings.Contains(jsonlStr, leaked) {
			t.Errorf("JSONL log leaked credential %q: %s", leaked, jsonlStr)
		}
	}
	if !strings.Contains(gotSub.Message, eventRedactedPlaceholder) || !strings.Contains(jsonlStr, eventRedactedPlaceholder) {
		t.Fatalf("expected %s placeholder in subscriber and JSONL output", eventRedactedPlaceholder)
	}
	if gotSub.Data["safe"] != "hello-world" {
		t.Fatalf("expected benign data field preserved, got %#v", gotSub.Data["safe"])
	}
	if got := gotSub.Data["strMap"].(map[string]string)["gh"]; got != eventRedactedPlaceholder {
		t.Fatalf("expected redacted strMap value, got %q", got)
	}
	if got := gotSub.Data["strSlice"].([]string); got[0] != "gl="+eventRedactedPlaceholder || got[1] != "plain" {
		t.Fatalf("unexpected strSlice after redaction: %#v", got)
	}
	if got := gotSub.Data["nested"].(map[string]any)["list"].([]any); got[0] != eventRedactedPlaceholder || got[1] != 42 {
		t.Fatalf("unexpected nested list after redaction: %#v", got)
	}
	if got := gotSub.Data["nested"].(map[string]any)["url"].(string); got != "https://"+eventRedactedPlaceholder+"@example.com/path?token="+eventRedactedPlaceholder {
		t.Fatalf("unexpected nested url after redaction: %q", got)
	}
}
