package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
)

func TestDeployRun_GitLabCIAndMissingSSHTarget(t *testing.T) {
	b := bus.New(t.TempDir())
	sshStore, err := sshclient.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("sshclient.NewStore: %v", err)
	}
	eng := &Engine{
		bus:      b,
		sshStore: sshStore,
		runs:     make(map[string]*runRuntime),
	}

	now := time.Now().UTC()
	rt := &runRuntime{
		run: &PipelineRun{
			ID:          "pipe-deploy-1",
			WorkspaceID: "ws-1",
			Status:      RunDone,
			LayerOrder:  []string{"backend", "frontend", "daemon"},
			Layers: map[string]*LayerExecution{
				"backend": {
					LayerID:   "backend",
					LayerName: "Zenit Backend",
					Role:      "backend",
					Status:    StateDone,
					PRURL:     "https://gitlab.example.com/zenit/backend/-/merge_requests/42",
				},
				"frontend": {
					LayerID:   "frontend",
					LayerName: "Zenit Frontend",
					Role:      "frontend",
					Status:    StateSkipped,
				},
				"daemon": {
					LayerID:   "daemon",
					LayerName: "Zenit Daemon (zenitd)",
					Role:      "daemon",
					Status:    StateDone,
				},
			},
			CreatedAt:  now,
			FinishedAt: now,
		},
		layerConfigs: map[string]config.LayerConfig{
			"backend": {
				ID:                 "backend",
				Name:               "Zenit Backend",
				Role:               "backend",
				DeployMode:         "gitlab-ci",
				DeployEnvironment:  "dev",
				TargetBranch:       "develop",
				AutoMergeWhenGreen: true,
				AutoDeploy:         true,
			},
			"frontend": {
				ID:         "frontend",
				Name:       "Zenit Frontend",
				Role:       "frontend",
				DeployMode: "gitlab-ci",
			},
			"daemon": {
				ID:            "daemon",
				Name:          "Zenit Daemon (zenitd)",
				Role:          "daemon",
				DeployMode:    "ssh",
				DeployTarget:  "dev",
				DeployCommand: "systemctl restart zenitd",
				AutoDeploy:    true,
			},
		},
	}
	eng.runs[rt.run.ID] = rt

	needPR, needDeploy := eng.hasAutoDeployLayers("ws-1", "pipe-deploy-1")
	if !needPR || !needDeploy {
		t.Fatalf("expected needPR=true and needDeploy=true, got needPR=%v needDeploy=%v", needPR, needDeploy)
	}

	results, err := eng.DeployRun(context.Background(), "ws-1", "pipe-deploy-1", nil)
	if err != nil {
		t.Fatalf("DeployRun: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 results (backend gitlab-ci + daemon ssh; frontend skipped), got %d: %+v", len(results), results)
	}
	if results[0].LayerID != "backend" || results[0].Status != "ci_triggered" || !strings.Contains(results[0].Message, "merge_requests/42") {
		t.Fatalf("unexpected backend deploy result: %+v", results[0])
	}
	if results[1].LayerID != "daemon" || results[1].Status != "failed" || !strings.Contains(results[1].Error, `SSH-Ziel "dev"`) {
		t.Fatalf("unexpected daemon deploy result: %+v", results[1])
	}
}

func TestDeployRunWithOptions_DryRunAndTemplateExpansion(t *testing.T) {
	b := bus.New(t.TempDir())
	sshStore, err := sshclient.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("sshclient.NewStore: %v", err)
	}
	if _, err := sshStore.Add(sshclient.Host{
		Name: "zenitd-dev",
		Host: "88.218.227.193",
		Port: 22,
		User: "root",
	}); err != nil {
		t.Fatalf("sshStore.Add: %v", err)
	}

	eng := &Engine{
		bus:      b,
		sshStore: sshStore,
		runs:     make(map[string]*runRuntime),
	}
	now := time.Now().UTC()
	rt := &runRuntime{
		run: &PipelineRun{
			ID:          "pipe-dry-1",
			WorkspaceID: "ws-1",
			Status:      RunDone,
			LayerOrder:  []string{"daemon"},
			Layers: map[string]*LayerExecution{
				"daemon": {
					LayerID:    "daemon",
					LayerName:  "Zenit Daemon (zenitd)",
					Role:       "daemon",
					Status:     StateDone,
					Branch:     "feat/agent-pipe-dry-1-daemon",
					BaseBranch: "main",
					PRURL:      "https://gitlab.example.com/zenit/zenitd/-/merge_requests/7",
				},
			},
			CreatedAt:  now,
			FinishedAt: now,
		},
		layerConfigs: map[string]config.LayerConfig{
			"daemon": {
				ID:                   "daemon",
				Name:                 "Zenit Daemon (zenitd)",
				Role:                 "daemon",
				TargetBranch:         "main",
				DeployMode:           "ssh",
				DeployEnvironment:    "dev",
				DeployTarget:         "zenitd-dev",
				DeployCommand:        "cd /opt/zenitd && git checkout {{targetBranch}} && echo {{layer}}:{{env}}:{{branch}}",
				DeployHealthCheckURL: "ssh:systemctl is-active zenitd",
				DeployAfterMerge:     true,
			},
		},
	}
	eng.runs[rt.run.ID] = rt

	results, err := eng.DeployRunWithOptions(context.Background(), "ws-1", "pipe-dry-1", DeployRunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("DeployRunWithOptions(dryRun): %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 dry-run result, got %d", len(results))
	}
	r := results[0]
	if r.Status != "dry_run" || !r.DryRun || r.Host != "zenitd-dev" {
		t.Fatalf("unexpected dry-run result: %+v", r)
	}
	wantCmd := "cd /opt/zenitd && git checkout main && echo daemon:dev:feat/agent-pipe-dry-1-daemon"
	if r.Command != wantCmd {
		t.Fatalf("expanded command mismatch:\n got: %q\nwant: %q", r.Command, wantCmd)
	}
	if !strings.Contains(r.Message, "wartet auf MR-Merge") {
		t.Fatalf("expected dry-run message to note DeployAfterMerge, got %q", r.Message)
	}
	if len(rt.run.DeployResults) != 0 {
		t.Fatalf("dry-run must not mutate persisted DeployResults")
	}
}

func TestRunPostDeployHealthCheck_HTTP(t *testing.T) {
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("healthy"))
	}))
	defer okSrv.Close()

	ok, out := runPostDeployHealthCheck(context.Background(), nil, "", okSrv.URL)
	if !ok || !strings.Contains(out, "HTTP 200") {
		t.Fatalf("expected HTTP 200 health check to pass, got ok=%v out=%q", ok, out)
	}

	okInvalid, msgInvalid := runPostDeployHealthCheck(context.Background(), nil, "", "ftp://bad")
	if okInvalid || !strings.Contains(msgInvalid, "Unbekanntes Health-Check-Format") {
		t.Fatalf("expected invalid format error, got ok=%v out=%q", okInvalid, msgInvalid)
	}
}

func TestIsLayerWorktreeCleanedAndAbortAllActiveCancelsDeploy(t *testing.T) {
	b := bus.New(t.TempDir())
	eng := &Engine{
		bus:  b,
		runs: make(map[string]*runRuntime),
	}

	var cancelCause error
	eng.deployClaims = map[string][]*deployClaim{
		"pipe-async-1": {{cancel: func(cause error) { cancelCause = cause }}},
	}
	eng.runs["pipe-async-1"] = &runRuntime{
		run: &PipelineRun{
			ID:          "pipe-async-1",
			WorkspaceID: "ws-1",
			Status:      RunDone,
			LayerOrder:  []string{"daemon"},
			Layers: map[string]*LayerExecution{
				"daemon": {LayerID: "daemon", Status: StateDone},
			},
			DeployResults: []PipelineDeployLayerResult{
				{LayerID: "daemon", Status: "running", Phase: "waiting_for_mr"},
			},
		},
	}

	eng.AbortAllActive()
	if !errors.Is(cancelCause, errDeployInterrupted) {
		t.Fatalf("expected AbortAllActive to cancel active async deploy")
	}
	dr := eng.runs["pipe-async-1"].run.DeployResults[0]
	if dr.Status != "failed" || !strings.Contains(dr.Error, "Server-Shutdown") {
		t.Fatalf("expected running deploy result to be marked failed on shutdown, got %+v", dr)
	}

	// Verify isLayerWorktreeCleaned catches both WorktreeCleaned and historical CleanupDone.
	le1 := &LayerExecution{LayerID: "daemon", WorktreeCleaned: true}
	if !isLayerWorktreeCleaned(nil, le1) {
		t.Fatalf("expected WorktreeCleaned=true to be detected")
	}
	run2 := &PipelineRun{
		DeployResults: []PipelineDeployLayerResult{{LayerID: "daemon", CleanupDone: true}},
	}
	le2 := &LayerExecution{LayerID: "daemon", UsingWorktree: false, WorktreeRoot: ""}
	if !isLayerWorktreeCleaned(run2, le2) {
		t.Fatalf("expected historical CleanupDone=true to be detected")
	}
}

func TestDeployRunWithOptions_ProdReleaseAndWebhook(t *testing.T) {
	var webhookPayload map[string]any
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&webhookPayload)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer hookSrv.Close()

	b := bus.New(t.TempDir())
	eng := &Engine{
		bus:  b,
		runs: make(map[string]*runRuntime),
	}
	now := time.Now().UTC()
	eng.runs["pipe-prod-1"] = &runRuntime{
		run: &PipelineRun{
			ID:          "pipe-prod-1",
			WorkspaceID: "ws-1",
			Status:      RunDone,
			LayerOrder:  []string{"backend", "daemon", "notify"},
			Layers: map[string]*LayerExecution{
				"backend": {LayerID: "backend", LayerName: "Zenit Backend", Role: "backend", Status: StateDone, Branch: "feat/x"},
				"daemon":  {LayerID: "daemon", LayerName: "Zenit Daemon (zenitd)", Role: "daemon", Status: StateDone, Branch: "feat/y"},
				"notify":  {LayerID: "notify", LayerName: "n8n Webhook", Role: "service", Status: StateDone, Branch: "main"},
			},
			CreatedAt:  now,
			FinishedAt: now,
		},
		layerConfigs: map[string]config.LayerConfig{
			"backend": {ID: "backend", Name: "Zenit Backend", Role: "backend", TargetBranch: "develop", DeployMode: "gitlab-ci"},
			"daemon":  {ID: "daemon", Name: "Zenit Daemon (zenitd)", Role: "daemon", TargetBranch: "main", DeployMode: "ssh"},
			"notify": {
				ID:   "notify",
				Name: "n8n Webhook",
				Role: "service",
				DeployProfiles: []config.DeployProfile{
					{Environment: "prod", Mode: "webhook", Target: hookSrv.URL, TargetBranch: "main"},
				},
			},
		},
	}

	// 1. Prod Dry-Run covers backend (develop -> main MR), daemon (release-tag v1.0.0-rc.4), and notify (webhook).
	dryRes, err := eng.DeployRunWithOptions(context.Background(), "ws-1", "pipe-prod-1", DeployRunOptions{
		Environment: "prod",
		ReleaseTag:  "v1.0.0-rc.4",
		DryRun:      true,
	})
	if err != nil {
		t.Fatalf("DeployRunWithOptions(prod dryRun): %v", err)
	}
	if len(dryRes) != 3 {
		t.Fatalf("expected 3 prod dry-run results, got %d: %+v", len(dryRes), dryRes)
	}
	if !strings.Contains(dryRes[0].Message, "develop → main") {
		t.Fatalf("expected backend prod dry-run to target develop -> main, got %q", dryRes[0].Message)
	}
	if dryRes[1].Mode != "release-tag" || !strings.Contains(dryRes[1].Message, "v1.0.0-rc.4") {
		t.Fatalf("expected daemon prod dry-run release-tag v1.0.0-rc.4, got %+v", dryRes[1])
	}
	if dryRes[2].Mode != "webhook" || !strings.Contains(dryRes[2].Message, hookSrv.URL) {
		t.Fatalf("expected notify webhook dry-run, got %+v", dryRes[2])
	}

	// 2. Live Webhook deploy fires HTTP POST JSON with environment=prod & tag=v1.0.0-rc.4.
	liveRes, err := eng.DeployRunWithOptions(context.Background(), "ws-1", "pipe-prod-1", DeployRunOptions{
		LayerIDs:    []string{"notify"},
		Environment: "prod",
		ReleaseTag:  "v1.0.0-rc.4",
	})
	if err != nil {
		t.Fatalf("DeployRunWithOptions(webhook): %v", err)
	}
	if len(liveRes) != 1 || liveRes[0].Status != "deployed" {
		t.Fatalf("expected webhook deployed, got %+v", liveRes)
	}
	if webhookPayload["environment"] != "prod" || webhookPayload["tag"] != "v1.0.0-rc.4" {
		t.Fatalf("unexpected webhook payload: %+v", webhookPayload)
	}
}
