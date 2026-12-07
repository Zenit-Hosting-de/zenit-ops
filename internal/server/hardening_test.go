package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/webhooks"
)

func TestHardeningRejectsForeignHostHeader(t *testing.T) {
	env := newIntegrationEnv(t, "HOSTTOK1")
	port := env.ts.URL[strings.LastIndex(env.ts.URL, ":")+1:]

	get := func(host string) (int, string) {
		req, _ := http.NewRequest(http.MethodGet, env.ts.URL+"/api/system/info", nil)
		req.Host = host
		resp, err := env.client.Do(req)
		if err != nil {
			t.Fatalf("GET with Host %q: %v", host, err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}

	if code, body := get("evil.example:" + port); code != http.StatusForbidden || strings.Contains(body, "HOSTTOK1") {
		t.Fatalf("rebinding Host: got %d body=%s, want 403 without token", code, body)
	}
	if code, _ := get("localhost:" + port); code != http.StatusOK {
		t.Fatalf("localhost Host: got %d, want 200", code)
	}

	req, _ := http.NewRequest(http.MethodPost, env.ts.URL+"/api/workspaces", strings.NewReader(`{}`))
	req.Host = "evil.example:" + port
	req.Header.Set("Origin", "http://evil.example:"+port)
	resp, err := env.client.Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("rebinding POST: got %d, want 403", resp.StatusCode)
	}
}

func TestHardeningHostCheckForwardedHostAndWebhookTunnel(t *testing.T) {
	t.Setenv("ZENIT_TRUST_PROXY", "")
	env := newIntegrationEnv(t, "TUNNEL01")
	h := env.srv.Handler()

	// Without ZENIT_TRUST_PROXY a loopback peer cannot launder a foreign Host via X-Forwarded-Host.
	req := httptest.NewRequest(http.MethodGet, "http://evil.example/api/health", nil)
	req.RemoteAddr = "127.0.0.1:40000"
	req.Header.Set("X-Forwarded-Host", "evil.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("X-Forwarded-Host without trust env: got %d, want 403", rec.Code)
	}

	// A webhook arriving through a tunnel keeps its public Host and must reach the signature check.
	req = httptest.NewRequest(http.MethodPost, "http://abc.ngrok-free.app/api/workspaces/nope/webhooks/github", strings.NewReader(`{}`))
	req.RemoteAddr = "127.0.0.1:40000"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code == http.StatusForbidden {
		t.Fatalf("tunnelled webhook blocked by Host check: %s", rec.Body.String())
	}

	// The exemption is limited to that route.
	req = httptest.NewRequest(http.MethodGet, "http://abc.ngrok-free.app/api/workspaces/nope/webhooks/config", nil)
	req.RemoteAddr = "127.0.0.1:40000"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-webhook route with foreign Host: got %d, want 403", rec.Code)
	}
}

func TestHardeningLoopbackPeerWithPublicHostNeedsToken(t *testing.T) {
	t.Setenv("ZENIT_ALLOWED_HOSTS", "ops.example.com")
	env := newIntegrationEnv(t, "PROXYTK2")
	h := env.srv.Handler()

	req := httptest.NewRequest(http.MethodGet, "http://ops.example.com/api/workspaces", nil)
	req.RemoteAddr = "127.0.0.1:40000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("proxied request without forwarded headers: got %d, want 401", rec.Code)
	}
}

func TestHardeningWebhookRequiresSecret(t *testing.T) {
	env := newIntegrationEnv(t, "WHTOKEN1")
	ws, err := env.store.AddWorkspace("WH", t.TempDir(), "codex", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	req := httptest.NewRequest(http.MethodPut, "/api/workspaces/"+ws.ID+"/webhooks/config", strings.NewReader(`{"enabled":true,"autoCreateTaskOnIssue":true}`))
	req.SetPathValue("id", ws.ID)
	rr := httptest.NewRecorder()
	env.srv.handleUpdateWebhookConfig(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("enable without secret: got %d, want 400", rr.Code)
	}

	// Legacy config saved before the check existed.
	store, err := env.srv.webhookStore()
	if err != nil {
		t.Fatalf("webhookStore: %v", err)
	}
	if _, err := store.SetConfig(ws.ID, webhooks.Config{Enabled: true, AutoCreateTaskOnIssue: true}); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	payload := []byte(`{"action":"opened","issue":{"number":1,"title":"x","state":"open"}}`)
	req = httptest.NewRequest(http.MethodPost, "/api/workspaces/"+ws.ID+"/webhooks/github", bytes.NewReader(payload))
	req.SetPathValue("id", ws.ID)
	req.SetPathValue("provider", "github")
	req.Header.Set("X-GitHub-Event", "issues")
	rr = httptest.NewRecorder()
	env.srv.handleInboundWebhook(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned delivery without secret: got %d, want 401", rr.Code)
	}
	if n := len(env.srv.deps.Tasks.List(ws.ID)); n != 0 {
		t.Fatalf("expected no task, got %d", n)
	}
}

func TestHardeningQueryTokenOnlyOnStreamRoutes(t *testing.T) {
	for path, want := range map[string]string{
		"/api/workspaces?token=ABCD1234":      "",
		"/api/events/ws?token=ABCD1234":       "ABCD1234",
		"/api/events/stream?token=ABCD1234":   "ABCD1234",
		"/api/ssh/host-1/ws?token=ABCD1234":   "ABCD1234",
		"/api/ssh/host-1/test?token=ABCD1234": "",
	} {
		if got := ExtractToken(httptest.NewRequest(http.MethodGet, path, nil)); got != want {
			t.Errorf("ExtractToken(%s) = %q, want %q", path, got, want)
		}
	}
}

func TestHardeningCustomProviderEnvMasked(t *testing.T) {
	env := newIntegrationEnv(t, "ENVTOK12")
	put := func(val string) {
		env.doJSON(t, http.MethodPut, "/api/providers/custom", map[string]any{
			"label": "Custom", "command": "", "env": map[string]string{"API_KEY": val},
		}, http.StatusOK)
	}
	put("sk-real-secret")

	for _, path := range []string{"/api/providers", "/api/system/info"} {
		if body := env.doJSON(t, http.MethodGet, path, nil, http.StatusOK); bytes.Contains(body, []byte("sk-real-secret")) {
			t.Fatalf("%s leaks env value: %s", path, body)
		}
	}

	put(envValueMask)
	if got := env.store.Snapshot().CustomProvider.Env["API_KEY"]; got != "sk-real-secret" {
		t.Fatalf("masked resubmit overwrote stored value: %q", got)
	}
	put("sk-••••et") // old-format mask from a tab opened before the upgrade
	if got := env.store.Snapshot().CustomProvider.Env["API_KEY"]; got != "sk-real-secret" {
		t.Fatalf("old-format mask overwrote stored value: %q", got)
	}

	env.doJSON(t, http.MethodPut, "/api/providers/custom", map[string]any{
		"label": "Custom", "env": map[string]string{"API_KEY": "", "NEW_KEY": "abc••••yz"},
	}, http.StatusBadRequest)

	env.doJSON(t, http.MethodPut, "/api/providers/custom", map[string]any{
		"label": "Custom", "env": map[string]string{"OTHER": "v"},
	}, http.StatusOK)
	got := env.store.Snapshot().CustomProvider.Env
	if _, ok := got["API_KEY"]; ok || got["OTHER"] != "v" {
		t.Fatalf("key absent from submitted env must be deleted: %v", got)
	}
}

func TestHardeningPanicResponseIsGeneric(t *testing.T) {
	env := newIntegrationEnv(t, "PANICTK1")
	env.srv.mux.HandleFunc("GET /panic-probe", func(http.ResponseWriter, *http.Request) { panic("internal-detail-xyz") })

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3333/panic-probe", nil)
	rec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec, req)
	var body map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusInternalServerError || strings.Contains(body["error"], "internal-detail-xyz") {
		t.Fatalf("panic response: %d %s", rec.Code, rec.Body.String())
	}
}
