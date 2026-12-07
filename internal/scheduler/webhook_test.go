package scheduler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
)

func TestExecuteWebhook_SuccessAndValidation(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"received":true}`))
	}))
	defer srv.Close()

	ws := config.Workspace{ID: "ws-1", Name: "backend"}
	task := Task{
		ID:          "auto-wh-1",
		WorkspaceID: ws.ID,
		LayerID:     "daemon",
		Name:        "n8n Notify",
		Kind:        KindWebhook,
		Prompt:      srv.URL,
	}
	if !IsValidKind(KindWebhook) {
		t.Fatalf("expected KindWebhook to be valid")
	}

	msg, err := executeWebhook(context.Background(), ws, task)
	if err != nil {
		t.Fatalf("executeWebhook: %v", err)
	}
	if !strings.Contains(msg, "HTTP 200") {
		t.Fatalf("expected HTTP 200 summary, got %q", msg)
	}
	if got["event"] != "scheduled_webhook" || got["layerId"] != "daemon" {
		t.Fatalf("unexpected webhook payload: %+v", got)
	}

	if _, err := executeWebhook(context.Background(), ws, Task{Kind: KindWebhook, Prompt: "ftp://bad"}); err == nil {
		t.Fatalf("expected invalid URL error")
	}
}

func TestExecuteSSHCheck_Validation(t *testing.T) {
	if !IsValidKind(KindSSHCheck) {
		t.Fatalf("expected KindSSHCheck to be valid")
	}
	store, err := sshclient.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("sshclient.NewStore: %v", err)
	}
	if _, err := executeSSHCheck(context.Background(), store, Task{Kind: KindSSHCheck, Prompt: "missing-host | uname -a"}); err == nil || !strings.Contains(err.Error(), "missing-host") {
		t.Fatalf("expected missing-host error, got %v", err)
	}
	if _, err := executeSSHCheck(context.Background(), store, Task{Kind: KindSSHCheck, Prompt: ""}); err == nil {
		t.Fatalf("expected empty prompt error")
	}
}
