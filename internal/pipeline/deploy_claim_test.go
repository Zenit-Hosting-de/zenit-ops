package pipeline

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
)

func webhookLayer(id, target string) config.LayerConfig {
	return config.LayerConfig{ID: id, Name: id, DeployMode: "webhook", DeployTarget: target}
}

func newDeployTestEngine(t *testing.T, states map[string]LayerState, layers ...config.LayerConfig) *Engine {
	t.Helper()
	run := &PipelineRun{ID: "run-1", WorkspaceID: "ws-1", Status: RunDone, Layers: map[string]*LayerExecution{}}
	cfgs := map[string]config.LayerConfig{}
	for _, l := range layers {
		state := StateDone
		if s, ok := states[l.ID]; ok {
			state = s
		}
		run.LayerOrder = append(run.LayerOrder, l.ID)
		run.Layers[l.ID] = &LayerExecution{LayerID: l.ID, LayerName: l.Name, Status: state, Branch: "feat/x"}
		cfgs[l.ID] = l
	}
	return &Engine{
		bus:  bus.New(t.TempDir()),
		runs: map[string]*runRuntime{"run-1": {run: run, layerConfigs: cfgs}},
	}
}

// blockingHook accepts a webhook call, reports it on started and answers once release is closed.
func blockingHook(t *testing.T) (url string, started chan struct{}, release chan struct{}) {
	t.Helper()
	started = make(chan struct{}, 10)
	release = make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-release:
		case <-time.After(10 * time.Second):
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, started, release
}

func deployEvents(e *Engine) []string {
	var names []string
	for _, ev := range e.bus.History("ws-1", 100) {
		if name, ok := ev.Data["event"].(string); ok {
			names = append(names, name)
		}
	}
	return names
}

func TestDeployRejectsParallelDeployOfSameLayerOnly(t *testing.T) {
	slowURL, started, release := blockingHook(t)
	fast := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer fast.Close()
	eng := newDeployTestEngine(t, nil, webhookLayer("a", slowURL), webhookLayer("b", fast.URL))

	if err := eng.StartAsyncDeploy("ws-1", "run-1", DeployRunOptions{LayerIDs: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	<-started

	for _, opts := range []DeployRunOptions{{}, {LayerIDs: []string{"a"}}, {LayerIDs: []string{"a"}, SkipWaitForMerge: true}} {
		if _, err := eng.DeployRunWithOptions(context.Background(), "ws-1", "run-1", opts); err == nil {
			t.Fatalf("expected overlapping deploy %+v to be rejected", opts)
		}
	}
	res, err := eng.DeployRunWithOptions(context.Background(), "ws-1", "run-1", DeployRunOptions{LayerIDs: []string{"b"}})
	if err != nil || len(res) != 1 || res[0].Status != "deployed" {
		t.Fatalf("expected independent layer to deploy, got %+v, %v", res, err)
	}

	claim := eng.deployClaims["run-1"][0]
	close(release)
	<-claim.done
	run, _ := eng.GetRun("run-1")
	if len(run.DeployResults) != 2 || run.DeployResults[0].Status != "deployed" || run.DeployResults[1].Status != "deployed" {
		t.Fatalf("expected both layers deployed, got %+v", run.DeployResults)
	}
	if len(eng.deployClaims) != 0 {
		t.Fatalf("expected all claims to be released, got %+v", eng.deployClaims)
	}
}

func TestShutdownCancelsDeployWithoutReportingDeployFailure(t *testing.T) {
	url, started, _ := blockingHook(t)
	eng := newDeployTestEngine(t, nil, webhookLayer("a", url), webhookLayer("b", url))

	done := make(chan []PipelineDeployLayerResult, 1)
	go func() {
		res, _ := eng.DeployRunWithOptions(context.Background(), "ws-1", "run-1", DeployRunOptions{})
		done <- res
	}()
	<-started
	eng.AbortAllActive()

	select {
	case res := <-done:
		if len(res) != 2 || res[0].Status != "failed" || res[1].Status != "failed" || !strings.Contains(res[1].Error, "Server-Shutdown") {
			t.Fatalf("expected both layers aborted, got %+v", res)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("deploy was not canceled on shutdown")
	}
	if len(started) != 0 {
		t.Fatal("second layer must not be deployed after shutdown")
	}
	if got := deployEvents(eng); len(got) != 0 {
		t.Fatalf("shutdown must not trigger deploy automations, got %v", got)
	}
}

func TestSkipWaitForMergeReplacesWaitingDeploy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	eng := newDeployTestEngine(t, nil, webhookLayer("a", srv.URL))

	waitCtx, waiting, releaseWaiting, err := eng.beginDeploy(context.Background(), "ws-1", "run-1", DeployRunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	stale := PipelineDeployLayerResult{LayerID: "a", Environment: "dev", Status: "running", Phase: "waiting_for_mr"}
	eng.publishDeployPhase("ws-1", "run-1", waiting, stale)
	go func() {
		<-waitCtx.Done()
		stale.Status, stale.Phase = "failed", "done"
		eng.publishDeployPhase("ws-1", "run-1", waiting, stale)
		releaseWaiting()
	}()

	res, err := eng.DeployRunWithOptions(context.Background(), "ws-1", "run-1", DeployRunOptions{SkipWaitForMerge: true})
	if err != nil || len(res) != 1 || res[0].Status != "deployed" {
		t.Fatalf("expected replacement deploy to succeed, got %+v, %v", res, err)
	}
	run, _ := eng.GetRun("run-1")
	if len(run.DeployResults) != 1 || run.DeployResults[0].Status != "deployed" {
		t.Fatalf("aborted deploy must not overwrite the newer result, got %+v", run.DeployResults)
	}
}

func TestDeployOnlyShipsCompletedLayers(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer srv.Close()
	eng := newDeployTestEngine(t,
		map[string]LayerState{"failed": StateFailed, "review": StateNeedsReview, "hook": StateFailedHook},
		webhookLayer("failed", srv.URL), webhookLayer("review", srv.URL), webhookLayer("hook", srv.URL), webhookLayer("ok", srv.URL))

	res, err := eng.DeployRun(context.Background(), "ws-1", "run-1", nil)
	if err != nil || len(res) != 1 || res[0].LayerID != "ok" || calls != 1 {
		t.Fatalf("expected only the completed layer to deploy, got %+v (calls=%d, err=%v)", res, calls, err)
	}
}

func TestAutoDeployOnlyCoversLayersThatOptedIn(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = append(got, r.URL.Path) }))
	defer srv.Close()

	manual := webhookLayer("manual", srv.URL+"/manual")
	auto := webhookLayer("auto", srv.URL+"/auto")
	auto.AutoDeploy = true
	profile := config.LayerConfig{ID: "profile", DeployProfiles: []config.DeployProfile{
		{Environment: "prod", Mode: "webhook", Target: srv.URL + "/needs-approval", AutoTrigger: true, RequireApproval: true},
		{Environment: "dev", Mode: "webhook", Target: srv.URL + "/profile", AutoTrigger: true},
	}}
	approval := config.LayerConfig{ID: "approval", DeployProfiles: profile.DeployProfiles[:1]}
	eng := newDeployTestEngine(t, nil, manual, auto, profile, approval)

	eng.autoDeployRun("ws-1", "run-1")
	if strings.Join(got, " ") != "/auto /profile" {
		t.Fatalf("unexpected automatic deploys: %v", got)
	}
}

func TestDeployTemplateValidation(t *testing.T) {
	vars := map[string]string{"branch": "feat/#12-Größe_x", "tag": "", "layer": "$(reboot)"}
	if err := validateDeployTemplates(vars, "deploy {{branch}}"); err != nil {
		t.Fatalf("expected ordinary branch name to be accepted: %v", err)
	}
	for _, tmpl := range []string{"deploy {{layer}}", "deploy --ref {{tag}}"} {
		if err := validateDeployTemplates(vars, tmpl); err == nil {
			t.Fatalf("expected %q to be rejected", tmpl)
		}
	}
	for _, bad := range []string{"a;reboot", "a b", "a`id`", "a$(id)", "a|b", "a&b", "a'b", "a\nb", "--force", "#x"} {
		if isShellSafeDeployValue(bad) {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
	if got := expandDeployTemplate("{{branch}}", map[string]string{"branch": "{{env}}", "env": "prod"}); got != "{{env}}" {
		t.Fatalf("inserted values must not be expanded again, got %q", got)
	}
}

func TestResolveDeploySSHTargetPrefersExactAndRejectsAmbiguous(t *testing.T) {
	store, err := sshclient.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Non-Prod", "Prod", "Edge Berlin"} {
		if _, err := store.UpsertGroup(sshclient.SSHGroup{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	for target, want := range map[string]string{"prod": "Prod", "berlin": "Edge Berlin"} {
		got, err := resolveDeploySSHTarget(store, target)
		if err != nil || got.label != want {
			t.Fatalf("target %q: expected %q, got %+v, %v", target, want, got, err)
		}
	}
	for _, target := range []string{"pro", "", "missing"} {
		if got, err := resolveDeploySSHTarget(store, target); err == nil {
			t.Fatalf("target %q: expected an error, got %+v", target, got)
		}
	}
}

func TestLoadPersistedRunsHealsInterruptedDeploy(t *testing.T) {
	eng, ws := newTestEngine(t, nil, &scriptedProvider{})
	dir := filepath.Join(eng.store.DataDir(), "pipelines")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw := `[{"id":"old","workspaceId":"` + ws.ID + `","status":"DONE","layers":{},"deployResults":[{"layerId":"a","status":"running","phase":"deploying_ssh"}]}]`
	if err := os.WriteFile(filepath.Join(dir, ws.ID+".json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := eng.LoadPersistedRuns(); err != nil {
		t.Fatal(err)
	}
	run, ok := eng.GetRun("old")
	if !ok || run.Status != RunDone || len(run.DeployResults) != 1 || run.DeployResults[0].Status != "failed" {
		t.Fatalf("expected interrupted deploy to be marked failed, got %+v", run)
	}
}

func TestCompletedRunPublishesPipelineCompletedWithOrigin(t *testing.T) {
	sp := &scriptedProvider{handler: func(string, int, providers.RunRequest) (string, error) {
		return "STATUS: DONE\nSUMMARY: ok", nil
	}}
	eng, ws := newTestEngine(t, []config.LayerConfig{{ID: "core", Name: "Core", Path: t.TempDir(), Provider: "scripted"}}, sp)
	events, unsubscribe := eng.bus.Subscribe(ws.ID)
	defer unsubscribe()

	run, err := eng.StartRun(ws, StartRequest{StartLayer: "core", Ticket: "x", AutomationOrigin: []string{"sched-1"}})
	if err != nil {
		t.Fatal(err)
	}
	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Data["event"] != "pipeline.completed" {
				continue
			}
			origin, _ := ev.Data[bus.DataKeyAutomationOrigin].([]string)
			if ev.RunID != run.ID || len(origin) != 1 || origin[0] != "sched-1" {
				t.Fatalf("unexpected completion event: %+v", ev)
			}
			return
		case <-timeout:
			t.Fatal("pipeline.completed was never published")
		}
	}
}

func TestReviewPromptReportsIncompleteDiffs(t *testing.T) {
	build := func(files ...gitforge.PRFileDiff) bool {
		_, complete := buildForgePRReviewPrompt(config.Workspace{}, gitforge.DetectedForgeRepo{}, gitforge.PullRequest{}, files, nil, "")
		return complete
	}
	small := gitforge.PRFileDiff{Path: "a.go", Patch: "+x", Additions: 1}
	if !build(small, gitforge.PRFileDiff{Path: "renamed.go"}, gitforge.PRFileDiff{Path: "x.png", Binary: true}) {
		t.Fatal("expected fully rendered diff to be complete")
	}
	if build(small, gitforge.PRFileDiff{Path: "huge.go", Additions: 90000}) {
		t.Fatal("a patch omitted by the forge must count as incomplete")
	}
	if build(gitforge.PRFileDiff{Path: "long.go", Patch: strings.Repeat("+line\n", 5000), Additions: 5000}) {
		t.Fatal("a truncated patch must count as incomplete")
	}
}
