package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/doctor"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func TestRun_CompletionAllFourShells(t *testing.T) {
	shells := []struct {
		name      string
		mustMatch []string
	}{
		{
			name:      "bash",
			mustMatch: []string{"_zenit_ops_completions", "complete -F _zenit_ops_completions zenit-ops", "quickstart", "status", "watch", "doctor", "daemon"},
		},
		{
			name:      "zsh",
			mustMatch: []string{"#compdef zenit-ops", "_zenit_ops()", "compdef _zenit_ops zenit-ops", "quickstart", "status", "watch", "doctor"},
		},
		{
			name:      "fish",
			mustMatch: []string{"complete -c zenit-ops", "__fish_use_subcommand", "quickstart", "status", "watch", "doctor", "daemon"},
		},
		{
			name:      "powershell",
			mustMatch: []string{"Register-ArgumentCompleter", "-CommandName zenit-ops", "quickstart", "status", "watch", "doctor", "daemon"},
		},
	}

	dataDir := t.TempDir()
	for _, tc := range shells {
		var stdout, stderr bytes.Buffer
		handled, code := Run([]string{"completion", tc.name}, &stdout, &stderr, "1.15.0", dataDir)
		if !handled || code != 0 {
			t.Fatalf("completion %s failed: handled=%v code=%d stderr=%q", tc.name, handled, code, stderr.String())
		}
		out := stdout.String()
		for _, want := range tc.mustMatch {
			if !strings.Contains(out, want) {
				t.Fatalf("completion %s output missing %q:\n%s", tc.name, want, out)
			}
		}
	}

	// Unsupported shell must return exit code 2
	var badOut, badErr bytes.Buffer
	handled, code := Run([]string{"completion", "tcsh"}, &badOut, &badErr, "1.15.0", dataDir)
	if !handled || code != 2 || !strings.Contains(badErr.String(), "unbekannte Shell") {
		t.Fatalf("expected exit 2 for unknown shell, got handled=%v code=%d stderr=%q", handled, code, badErr.String())
	}
}

func TestRun_QuickstartSteuererHubMultiRepoAndSingleRepo(t *testing.T) {
	dataDir := t.TempDir()
	solutionDir := filepath.Join(t.TempDir(), "Workspace")

	repoDefs := map[string]map[string]string{
		"backend":     {"go.mod": "module example.com/backend\n\ngo 1.24\n"},
		"frontend":    {"package.json": `{"name":"frontend"}`, "angular.json": `{}`},
		"node-daemon": {"go.mod": "module example.com/node-daemon\n\ngo 1.24\n"},
		"ui-lib":      {"package.json": `{"name":"ui-lib"}`},
	}
	for repoName, files := range repoDefs {
		repoPath := filepath.Join(solutionDir, repoName)
		if err := os.MkdirAll(filepath.Join(repoPath, ".git"), 0o755); err != nil {
			t.Fatalf("mkdir %s/.git: %v", repoName, err)
		}
		for rel, content := range files {
			if err := os.WriteFile(filepath.Join(repoPath, rel), []byte(content), 0o644); err != nil {
				t.Fatalf("write %s/%s: %v", repoName, rel, err)
			}
		}
	}

	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{"quickstart", solutionDir, "--json"}, &stdout, &stderr, "1.15.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("quickstart multi-repo failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}

	var res QuickstartResult
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal quickstart result: %v\nraw=%s", err, stdout.String())
	}
	if res.Mode != "steuerer-hub" {
		t.Fatalf("expected mode=steuerer-hub, got %q", res.Mode)
	}
	if res.AlreadyRegistered {
		t.Fatal("expected AlreadyRegistered=false on first run")
	}
	if res.UIURL == "" || !strings.HasPrefix(res.UIURL, "http://") {
		t.Fatalf("expected valid UI URL, got %q", res.UIURL)
	}
	// Primary workspace path must resolve to concrete backend repo, NOT parent hub directory
	wantBackendPath := filepath.Clean(filepath.Join(solutionDir, "backend"))
	if filepath.Clean(res.Workspace.Path) != wantBackendPath {
		t.Fatalf("expected ws.Path=%q, got %q", wantBackendPath, res.Workspace.Path)
	}
	// 1 read-only steuerer hub + 4 concrete spokes = 5 layers
	if len(res.Workspace.Layers) != 5 {
		t.Fatalf("expected 5 layers (steuerer + 4 spokes), got %d: %+v", len(res.Workspace.Layers), res.Workspace.Layers)
	}

	byID := make(map[string]config.LayerConfig, len(res.Workspace.Layers))
	for _, l := range res.Workspace.Layers {
		byID[l.ID] = l
	}

	hub, ok := byID["steuerer"]
	if !ok {
		t.Fatalf("missing steuerer hub layer in %+v", byID)
	}
	if hub.Role != "orchestrator" || hub.Access != config.AccessReadOnly || filepath.Clean(hub.Path) != filepath.Clean(solutionDir) {
		t.Fatalf("unexpected steuerer hub layer: %+v", hub)
	}
	for _, spokeID := range []string{"backend", "frontend", "daemon", "ui-lib"} {
		if !slices.Contains(hub.Triggers, spokeID) || !slices.Contains(hub.CanRequest, spokeID) {
			t.Fatalf("steuerer hub missing spoke %q in triggers=%v canRequest=%v", spokeID, hub.Triggers, hub.CanRequest)
		}
	}

	// Verify strict Hub-and-Spoke routing with frontend -> ui-lib exception
	frontend := byID["frontend"]
	if frontend.Role != "frontend" || !slices.Contains(frontend.CanRequest, "ui-lib") || !slices.Contains(frontend.CanRequest, "steuerer") {
		t.Fatalf("frontend layer must allow direct ui-lib exception + steuerer: %+v", frontend)
	}
	backend := byID["backend"]
	if backend.Role != "backend" || !slices.Equal(backend.CanRequest, []string{"steuerer"}) {
		t.Fatalf("backend layer must only request steuerer, got %+v", backend)
	}
	daemonLayer := byID["daemon"]
	if daemonLayer.Role != "daemon" || !slices.Equal(daemonLayer.CanRequest, []string{"steuerer"}) {
		t.Fatalf("daemon layer must only request steuerer, got %+v", daemonLayer)
	}
	uiLib := byID["ui-lib"]
	if uiLib.Role != "ui-lib" || !uiLib.RequireApproval || !slices.Equal(uiLib.CanRequest, []string{"steuerer"}) {
		t.Fatalf("ui-lib layer must be ui-lib with RequireApproval=true and canRequest=[steuerer], got %+v", uiLib)
	}

	// Verify .agent/ harness was initialized in all 4 concrete spokes, NEVER in read-only hub parent
	if _, err := os.Stat(filepath.Join(solutionDir, config.AgentDirName)); !os.IsNotExist(err) {
		t.Fatalf("quickstart must NOT create .agent/ inside read-only hub parent directory")
	}
	for repoName := range repoDefs {
		if _, err := os.Stat(filepath.Join(solutionDir, repoName, config.AgentDirName)); err != nil {
			t.Fatalf("expected .agent/ harness initialized in spoke %s: %v", repoName, err)
		}
	}

	// Running quickstart again on the same directory must be idempotent
	var out2, err2 bytes.Buffer
	handled, code = Run([]string{"quickstart", solutionDir, "--json"}, &out2, &err2, "1.15.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("second quickstart failed: code=%d stderr=%q", code, err2.String())
	}
	var res2 QuickstartResult
	if err := json.Unmarshal(out2.Bytes(), &res2); err != nil {
		t.Fatalf("unmarshal second quickstart: %v", err)
	}
	if !res2.AlreadyRegistered || res2.Workspace.ID != res.Workspace.ID {
		t.Fatalf("expected idempotent reuse of workspace %s, got %+v", res.Workspace.ID, res2)
	}

	// Single-repo quickstart test
	singleRepo := filepath.Join(t.TempDir(), "solo-service")
	if err := os.MkdirAll(filepath.Join(singleRepo, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir singleRepo: %v", err)
	}
	var sOut, sErr bytes.Buffer
	handled, code = Run([]string{"quickstart", singleRepo}, &sOut, &sErr, "1.15.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("single-repo quickstart failed: code=%d stderr=%q", code, sErr.String())
	}
	if !strings.Contains(sOut.String(), "Workspace eingerichtet") || !strings.Contains(sOut.String(), "http://") {
		t.Fatalf("unexpected single-repo quickstart output:\n%s", sOut.String())
	}
	if _, err := os.Stat(filepath.Join(singleRepo, config.AgentDirName)); err != nil {
		t.Fatalf("expected .agent/ in single repo: %v", err)
	}
}

func TestRun_DoctorJSONOutput(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	if _, err := store.AddWorkspace("JSON Doctor WS", wsDir, "Core", "claude-code"); err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{"doctor", "--json"}, &stdout, &stderr, "1.15.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("doctor --json failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}

	var rep doctor.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("invalid doctor --json output: %v\nraw=%s", err, stdout.String())
	}
	if rep.CheckedAt.IsZero() {
		t.Fatal("expected non-zero checkedAt in doctor JSON")
	}
	if rep.Summary.Pass+rep.Summary.Warn+rep.Summary.Fail != len(rep.Checks) {
		t.Fatalf("summary counts %+v mismatch checks len %d", rep.Summary, len(rep.Checks))
	}

	seenCategories := map[string]bool{}
	for _, c := range rep.Checks {
		seenCategories[c.Category] = true
	}
	for _, cat := range []string{doctor.CategoryToolchain, doctor.CategoryAICLI, doctor.CategoryForge, doctor.CategoryDaemon, doctor.CategoryWorkspaces} {
		if !seenCategories[cat] {
			t.Fatalf("doctor --json missing expected category %q in %+v", cat, seenCategories)
		}
	}
}

func TestRun_VersionStatusDaemonAndWatchSSE(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	// Write access token so DaemonClient sends Bearer header
	const wantToken = "TEST1234"
	if err := os.WriteFile(filepath.Join(dataDir, ".access_token"), []byte(wantToken+"\n"), 0o600); err != nil {
		t.Fatalf("write .access_token: %v", err)
	}

	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := store.AddWorkspace("Alpha Hub", wsDir, "Solutions", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "steuerer", Name: "Steuerer", Role: "orchestrator", Access: config.AccessReadOnly, Path: wsDir},
		{ID: "backend", Name: "Backend", Role: "backend", Access: config.AccessWorktreeWrite, Path: wsDir},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	// Mock daemon HTTP + SSE server verifying Bearer token header
	var gotAuthHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth := r.Header.Get("Authorization"); auth != "" {
			gotAuthHeader = auth
		}
		switch r.URL.Path {
		case "/api/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "name": "zenit-ops", "version": "1.15.0"})
		case "/api/telemetry/summary":
			_ = json.NewEncoder(w).Encode(telemetry.UsageSummary{
				TodayTokens:   12500,
				TodayCostUSD:  0.42,
				WeeklyTokens:  95000,
				WeeklyCostUSD: 3.15,
			})
		case "/api/workspaces/" + ws.ID + "/pipeline/runs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"runs": []pipeline.PipelineRun{
					{ID: "run-99", WorkspaceID: ws.ID, Ticket: "Add status subcommand", Status: pipeline.RunRunning},
				},
			})
		case "/api/events/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, _ := w.(http.Flusher)
			ev1, _ := json.Marshal(bus.Event{
				ID: "e1", Timestamp: time.Now().UTC(), WorkspaceID: ws.ID,
				AgentName: "pipeline:backend", RunID: "run-99", Type: bus.EventTask, Message: "Backend started",
			})
			ev2, _ := json.Marshal(bus.Event{
				ID: "e2", Timestamp: time.Now().UTC(), WorkspaceID: ws.ID,
				AgentName: "metrics", RunID: "run-other", Type: bus.EventMetric, Message: "CPU 10%",
			})
			fmt.Fprintf(w, ": keepalive\n\nevent: task\ndata: %s\n\nevent: metric\ndata: %s\n\n", ev1, ev2)
			if flusher != nil {
				flusher.Flush()
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}
	port, _ := strconv.Atoi(u.Port())
	if err := daemon.WriteDaemonPID(dataDir, os.Getpid(), u.Hostname(), port); err != nil {
		t.Fatalf("WriteDaemonPID: %v", err)
	}

	// 1. version subcommand
	var vOut, vErr bytes.Buffer
	handled, code := Run([]string{"version"}, &vOut, &vErr, "1.15.0", dataDir)
	if !handled || code != 0 || strings.TrimSpace(vOut.String()) != "zenit-ops 1.15.0" {
		t.Fatalf("version unexpected: handled=%v code=%d out=%q err=%q", handled, code, vOut.String(), vErr.String())
	}

	// 2. status --json (uses daemon.json auto-discovery + .access_token Bearer header)
	var stOut, stErr bytes.Buffer
	handled, code = Run([]string{"status", "--json"}, &stOut, &stErr, "1.15.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("status --json failed: handled=%v code=%d stderr=%q", handled, code, stErr.String())
	}
	if gotAuthHeader != "Bearer "+wantToken {
		t.Fatalf("expected Authorization header %q, got %q", "Bearer "+wantToken, gotAuthHeader)
	}
	var overview StatusOverview
	if err := json.Unmarshal(stOut.Bytes(), &overview); err != nil {
		t.Fatalf("unmarshal status json: %v\n%s", err, stOut.String())
	}
	if !overview.DaemonReachable || overview.WorkspacesCount != 1 || !overview.Workspaces[0].IsSteuererHub {
		t.Fatalf("unexpected status overview: %+v", overview)
	}
	if len(overview.ActivePipelines) != 1 || overview.ActivePipelines[0].RunID != "run-99" {
		t.Fatalf("expected active pipeline run-99, got %+v", overview.ActivePipelines)
	}
	if overview.Telemetry == nil || overview.Telemetry.TodayTokens != 12500 {
		t.Fatalf("expected telemetry summary 12500 today tokens, got %+v", overview.Telemetry)
	}

	// 3. daemon logs & daemon start fallthrough
	if err := os.WriteFile(daemon.LogFilePath(dataDir), []byte("line1\nline2\nline3\n"), 0o600); err != nil {
		t.Fatalf("write daemon.log: %v", err)
	}
	var logOut, logErr bytes.Buffer
	handled, code = Run([]string{"daemon", "logs", "--tail", "2"}, &logOut, &logErr, "1.15.0", dataDir)
	if !handled || code != 0 || logOut.String() != "line2\nline3\n" {
		t.Fatalf("daemon logs unexpected: handled=%v code=%d out=%q err=%q", handled, code, logOut.String(), logErr.String())
	}
	for _, action := range []string{"start", "stop", "restart"} {
		var fOut, fErr bytes.Buffer
		handled, code = Run([]string{"daemon", action}, &fOut, &fErr, "1.15.0", dataDir)
		if handled || code != 0 {
			t.Fatalf("expected daemon %s to fall through to main.go, got handled=%v code=%d", action, handled, code)
		}
	}

	// 4. watch SSE stream with run + type filtering
	var wOut, wErr bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	code = runWatchWithContext(ctx, []string{"--workspace", ws.ID, "--run", "run-99", "--types", "task", "--json"}, &wOut, &wErr, dataDir)
	if code != 0 {
		t.Fatalf("watch failed: code=%d stderr=%q", code, wErr.String())
	}
	lines := strings.Split(strings.TrimSpace(wOut.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected exactly 1 filtered SSE event, got %d:\n%s", len(lines), wOut.String())
	}
	var streamed bus.Event
	if err := json.Unmarshal([]byte(lines[0]), &streamed); err != nil {
		t.Fatalf("unmarshal watched event: %v", err)
	}
	if streamed.ID != "e1" || streamed.RunID != "run-99" || streamed.Type != bus.EventTask {
		t.Fatalf("unexpected watched event: %+v", streamed)
	}
}
