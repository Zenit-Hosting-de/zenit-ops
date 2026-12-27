package pipeline

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
)

func resetDeploySelfState(t *testing.T, selfAddr string) {
	t.Helper()
	t.Setenv("ZENIT_OPS_PORT", "")
	t.Setenv("ZENIT_OPS_URL", "")
	netguard.ClearSelfListenAddrs()
	if selfAddr != "" {
		netguard.RegisterSelfListenAddr(selfAddr)
	}
	t.Cleanup(netguard.ClearSelfListenAddrs)
}

func newWebhookTestEngine(t *testing.T, targetURL string) *Engine {
	t.Helper()
	eng := &Engine{
		bus:  bus.New(t.TempDir()),
		runs: make(map[string]*runRuntime),
	}
	now := time.Now().UTC()
	eng.runs["pipe-ssrf-1"] = &runRuntime{
		run: &PipelineRun{
			ID:          "pipe-ssrf-1",
			WorkspaceID: "ws-1",
			Status:      RunDone,
			LayerOrder:  []string{"notify"},
			Layers: map[string]*LayerExecution{
				"notify": {
					LayerID:   "notify",
					LayerName: "Webhook Layer",
					Role:      "service",
					Status:    StateDone,
					Branch:    "main",
				},
			},
			CreatedAt:  now,
			FinishedAt: now,
		},
		layerConfigs: map[string]config.LayerConfig{
			"notify": {
				ID:   "notify",
				Name: "Webhook Layer",
				Role: "service",
				DeployProfiles: []config.DeployProfile{
					{
						Environment:  "prod",
						Mode:         "webhook",
						Target:       targetURL,
						TargetBranch: "main",
					},
				},
			},
		},
	}
	return eng
}

func TestDeployWebhookSSRF_BlocksIMDSAndMetadata(t *testing.T) {
	resetDeploySelfState(t, "")

	cases := []struct {
		name    string
		url     string
		wantErr string
	}{
		{name: "aws imds ipv4", url: "http://169.254.169.254/latest/meta-data/", wantErr: "metadata"},
		{name: "gcp metadata hostname", url: "http://metadata.google.internal/computeMetadata/v1/", wantErr: "metadata"},
		{name: "obfuscated hex imds", url: "http://0xA9FEA9FE/latest/meta-data/", wantErr: "obfuscated"},
		{name: "unspecified ipv4", url: "http://0.0.0.0:8080/hook", wantErr: "metadata"},
	}

	for _, tc := range cases {
		for _, dryRun := range []bool{false, true} {
			mode := "live"
			if dryRun {
				mode = "dry-run"
			}
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				eng := newWebhookTestEngine(t, tc.url)
				results, err := eng.DeployRunWithOptions(context.Background(), "ws-1", "pipe-ssrf-1", DeployRunOptions{
					LayerIDs:    []string{"notify"},
					Environment: "prod",
					DryRun:      dryRun,
				})
				if err != nil {
					t.Fatalf("DeployRunWithOptions returned unexpected error: %v", err)
				}
				if len(results) != 1 {
					t.Fatalf("expected 1 result, got %d: %+v", len(results), results)
				}
				res := results[0]
				if res.Status != "failed" || !strings.Contains(strings.ToLower(res.Error), tc.wantErr) {
					t.Fatalf("expected failed webhook containing %q, got status=%q error=%q", tc.wantErr, res.Status, res.Error)
				}
			})
		}
	}
}

func TestDeployWebhookSSRF_BlocksSelfTarget(t *testing.T) {
	var selfHit atomic.Bool
	selfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		selfHit.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer selfSrv.Close()

	resetDeploySelfState(t, selfSrv.URL)

	for _, dryRun := range []bool{false, true} {
		mode := "live"
		if dryRun {
			mode = "dry-run"
		}
		t.Run("registered_self/"+mode, func(t *testing.T) {
			eng := newWebhookTestEngine(t, selfSrv.URL+"/api/config")
			results, err := eng.DeployRunWithOptions(context.Background(), "ws-1", "pipe-ssrf-1", DeployRunOptions{
				LayerIDs:    []string{"notify"},
				Environment: "prod",
				DryRun:      dryRun,
			})
			if err != nil {
				t.Fatalf("DeployRunWithOptions returned unexpected error: %v", err)
			}
			if len(results) != 1 || results[0].Status != "failed" || !strings.Contains(results[0].Error, "self-SSRF") {
				t.Fatalf("expected self-SSRF failure, got %+v", results)
			}
		})
	}
	if selfHit.Load() {
		t.Fatalf("self server must not receive webhook request")
	}

	t.Run("default_self_port_3333", func(t *testing.T) {
		resetDeploySelfState(t, "")
		eng := newWebhookTestEngine(t, "http://127.0.0.1:3333/api/config")
		results, err := eng.DeployRunWithOptions(context.Background(), "ws-1", "pipe-ssrf-1", DeployRunOptions{
			LayerIDs:    []string{"notify"},
			Environment: "prod",
		})
		if err != nil {
			t.Fatalf("DeployRunWithOptions returned unexpected error: %v", err)
		}
		if len(results) != 1 || results[0].Status != "failed" || !strings.Contains(results[0].Error, "self-SSRF") {
			t.Fatalf("expected default port self-SSRF failure, got %+v", results)
		}
	})
}

func TestDeployWebhookSSRF_BlocksRedirectsAndEnforcesLimit(t *testing.T) {
	var selfHit atomic.Bool
	selfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		selfHit.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer selfSrv.Close()

	resetDeploySelfState(t, selfSrv.URL)

	t.Run("redirect_to_imds", func(t *testing.T) {
		redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusTemporaryRedirect)
		}))
		defer redirSrv.Close()

		eng := newWebhookTestEngine(t, redirSrv.URL)
		results, err := eng.DeployRunWithOptions(context.Background(), "ws-1", "pipe-ssrf-1", DeployRunOptions{
			LayerIDs:    []string{"notify"},
			Environment: "prod",
		})
		if err != nil {
			t.Fatalf("DeployRunWithOptions returned unexpected error: %v", err)
		}
		if len(results) != 1 || results[0].Status != "failed" || !strings.Contains(results[0].Error, "redirect blocked") {
			t.Fatalf("expected blocked redirect to IMDS, got %+v", results)
		}
	})

	t.Run("redirect_to_self", func(t *testing.T) {
		redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, selfSrv.URL+"/api/config", http.StatusTemporaryRedirect)
		}))
		defer redirSrv.Close()

		eng := newWebhookTestEngine(t, redirSrv.URL)
		results, err := eng.DeployRunWithOptions(context.Background(), "ws-1", "pipe-ssrf-1", DeployRunOptions{
			LayerIDs:    []string{"notify"},
			Environment: "prod",
		})
		if err != nil {
			t.Fatalf("DeployRunWithOptions returned unexpected error: %v", err)
		}
		if len(results) != 1 || results[0].Status != "failed" || !strings.Contains(results[0].Error, "self-SSRF") {
			t.Fatalf("expected blocked redirect to self, got %+v", results)
		}
		if selfHit.Load() {
			t.Fatalf("self server must not be reached via redirect")
		}
	})

	t.Run("too_many_redirects", func(t *testing.T) {
		var hopCount atomic.Int32
		loopSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hopCount.Add(1)
			http.Redirect(w, r, r.URL.Path, http.StatusTemporaryRedirect)
		}))
		defer loopSrv.Close()

		eng := newWebhookTestEngine(t, loopSrv.URL+"/hop")
		results, err := eng.DeployRunWithOptions(context.Background(), "ws-1", "pipe-ssrf-1", DeployRunOptions{
			LayerIDs:    []string{"notify"},
			Environment: "prod",
		})
		if err != nil {
			t.Fatalf("DeployRunWithOptions returned unexpected error: %v", err)
		}
		if len(results) != 1 || results[0].Status != "failed" || !strings.Contains(results[0].Error, "stopped after 5 redirects") {
			t.Fatalf("expected redirect limit failure, got %+v", results)
		}
		if got := hopCount.Load(); got != 5 {
			t.Fatalf("expected 5 hops before stopping, got %d", got)
		}
	})
}

func TestDeployWebhookSSRF_AllowsNonSelfLoopback(t *testing.T) {
	selfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer selfSrv.Close()
	resetDeploySelfState(t, selfSrv.URL)

	var received atomic.Bool
	var payload map[string]any
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		received.Store(true)
		_ = json.NewDecoder(r.Body).Decode(&payload)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer hookSrv.Close()

	eng := newWebhookTestEngine(t, hookSrv.URL)
	results, err := eng.DeployRunWithOptions(context.Background(), "ws-1", "pipe-ssrf-1", DeployRunOptions{
		LayerIDs:    []string{"notify"},
		Environment: "prod",
		ReleaseTag:  "v1.2.3",
	})
	if err != nil {
		t.Fatalf("DeployRunWithOptions returned unexpected error: %v", err)
	}
	if len(results) != 1 || results[0].Status != "deployed" {
		t.Fatalf("expected allowed non-self loopback webhook to deploy, got %+v", results)
	}
	if !received.Load() || payload["tag"] != "v1.2.3" {
		t.Fatalf("expected POST payload to be delivered, received=%v payload=%+v", received.Load(), payload)
	}

	// Non-self loopback 307 redirect preserves POST method and JSON body.
	received.Store(false)
	payload = nil
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, hookSrv.URL, http.StatusTemporaryRedirect)
	}))
	defer redirSrv.Close()

	engRedir := newWebhookTestEngine(t, redirSrv.URL)
	redirRes, err := engRedir.DeployRunWithOptions(context.Background(), "ws-1", "pipe-ssrf-1", DeployRunOptions{
		LayerIDs:    []string{"notify"},
		Environment: "prod",
		ReleaseTag:  "v1.2.4",
	})
	if err != nil {
		t.Fatalf("DeployRunWithOptions(redirect) returned unexpected error: %v", err)
	}
	if len(redirRes) != 1 || redirRes[0].Status != "deployed" || !received.Load() || payload["tag"] != "v1.2.4" {
		t.Fatalf("expected non-self loopback redirect to succeed, res=%+v received=%v payload=%+v", redirRes, received.Load(), payload)
	}
}

func TestDeployHealthCheckSSRF_BlocksIMDSAndSelf(t *testing.T) {
	var selfHit atomic.Bool
	selfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		selfHit.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer selfSrv.Close()

	resetDeploySelfState(t, selfSrv.URL)

	cases := []struct {
		name    string
		url     string
		wantErr string
	}{
		{name: "aws imds ipv4", url: "http://169.254.169.254/latest/meta-data/", wantErr: "metadata"},
		{name: "gcp metadata hostname", url: "http://metadata.google.internal/computeMetadata/v1/", wantErr: "metadata"},
		{name: "obfuscated hex imds", url: "http://0xA9FEA9FE/health", wantErr: "obfuscated"},
		{name: "unspecified ipv6", url: "http://[::]/health", wantErr: "metadata"},
		{name: "registered self", url: selfSrv.URL + "/api/health", wantErr: "self-SSRF"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ok, out := runPostDeployHealthCheck(context.Background(), nil, "", tc.url)
			if ok || !strings.Contains(strings.ToLower(out), strings.ToLower(tc.wantErr)) {
				t.Fatalf("expected health check failure containing %q, got ok=%v out=%q", tc.wantErr, ok, out)
			}
		})
	}
	if selfHit.Load() {
		t.Fatalf("self server must not receive health check request")
	}

	t.Run("default_self_port_3333", func(t *testing.T) {
		resetDeploySelfState(t, "")
		ok, out := runPostDeployHealthCheck(context.Background(), nil, "", "http://127.0.0.1:3333/api/health")
		if ok || !strings.Contains(out, "self-SSRF") {
			t.Fatalf("expected default port self-SSRF failure, got ok=%v out=%q", ok, out)
		}
	})
}

func TestDeployHealthCheckSSRF_BlocksRedirectsToIMDSAndSelf(t *testing.T) {
	var selfHit atomic.Bool
	selfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		selfHit.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer selfSrv.Close()

	resetDeploySelfState(t, selfSrv.URL)

	t.Run("redirect_to_imds", func(t *testing.T) {
		redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
		}))
		defer redirSrv.Close()

		ok, out := runPostDeployHealthCheck(context.Background(), nil, "", redirSrv.URL)
		if ok || !strings.Contains(out, "redirect blocked") {
			t.Fatalf("expected redirect to IMDS to be blocked, got ok=%v out=%q", ok, out)
		}
	})

	t.Run("redirect_to_self", func(t *testing.T) {
		redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, selfSrv.URL+"/api/health", http.StatusFound)
		}))
		defer redirSrv.Close()

		ok, out := runPostDeployHealthCheck(context.Background(), nil, "", redirSrv.URL)
		if ok || !strings.Contains(out, "self-SSRF") {
			t.Fatalf("expected redirect to self to be blocked, got ok=%v out=%q", ok, out)
		}
		if selfHit.Load() {
			t.Fatalf("self server must not be reached via health check redirect")
		}
	})
}

func TestDeployHealthCheckSSRF_AllowsNonSelfLoopback(t *testing.T) {
	selfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer selfSrv.Close()
	resetDeploySelfState(t, selfSrv.URL)

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer okSrv.Close()

	ok, out := runPostDeployHealthCheck(context.Background(), nil, "", okSrv.URL)
	if !ok || !strings.Contains(out, "HTTP 200") || !strings.Contains(out, "ok") {
		t.Fatalf("expected non-self loopback health check to pass, got ok=%v out=%q", ok, out)
	}

	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, okSrv.URL, http.StatusFound)
	}))
	defer redirSrv.Close()

	ok, out = runPostDeployHealthCheck(context.Background(), nil, "", redirSrv.URL)
	if !ok || !strings.Contains(out, "HTTP 200") {
		t.Fatalf("expected non-self loopback health redirect to pass, got ok=%v out=%q", ok, out)
	}
}
