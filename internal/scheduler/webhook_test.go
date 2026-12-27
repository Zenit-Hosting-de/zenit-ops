package scheduler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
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

func TestExecuteWebhook_SSRFBlocked(t *testing.T) {
	var selfHits atomic.Int32
	selfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		selfHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer selfSrv.Close()

	RegisterSelfListenAddr("")
	RegisterSelfListenAddr(selfSrv.URL)
	t.Cleanup(func() { RegisterSelfListenAddr("") })

	var okHits atomic.Int32
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		okHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer okSrv.Close()

	ws := config.Workspace{ID: "ws-ssrf", Name: "backend"}
	blocked := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
		selfSrv.URL + "/api/health",
	}
	for _, target := range blocked {
		if _, err := executeWebhook(context.Background(), ws, Task{Kind: KindWebhook, Prompt: target}); err == nil {
			t.Errorf("expected executeWebhook to block %q", target)
		}
	}

	// Redirect to self port must also be blocked.
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, selfSrv.URL+"/api/system/info", http.StatusFound)
	}))
	defer redirSrv.Close()
	if _, err := executeWebhook(context.Background(), ws, Task{Kind: KindWebhook, Prompt: redirSrv.URL}); err == nil {
		t.Errorf("expected executeWebhook to block redirect to self port %q", selfSrv.URL)
	}

	if selfHits.Load() != 0 {
		t.Fatalf("expected 0 requests to registered self server, got %d", selfHits.Load())
	}

	// Legitimate loopback server on another port must remain allowed.
	if _, err := executeWebhook(context.Background(), ws, Task{Kind: KindWebhook, Prompt: okSrv.URL}); err != nil {
		t.Fatalf("expected loopback webhook on non-self port to succeed, got %v", err)
	}
	if okHits.Load() != 1 {
		t.Fatalf("expected 1 request to allowed loopback server, got %d", okHits.Load())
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
