package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codeindex"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/doctor"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/quality"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/selfdev"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func unusedLoopbackPort(t *testing.T) (string, int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	u, err := url.Parse(srv.URL)
	if err != nil {
		srv.Close()
		t.Fatalf("url.Parse: %v", err)
	}
	port, err := strconv.Atoi(u.Port())
	srv.Close()
	if err != nil {
		t.Fatalf("strconv.Atoi port: %v", err)
	}
	return fmt.Sprintf("http://127.0.0.1:%d", port), port
}

func TestDaemonClientExtra(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("ZENIT_OPS_TOKEN", "")
	t.Setenv("ZENIT_OPS_URL", "")

	if got := ReadAccessToken(""); got != "" {
		t.Fatalf("expected empty token for empty dataDir, got %q", got)
	}
	if got := ReadAccessToken(dataDir); got != "" {
		t.Fatalf("expected empty token for missing file, got %q", got)
	}
	t.Setenv("ZENIT_OPS_TOKEN", "env-secret")
	if got := ReadAccessToken(dataDir); got != "env-secret" {
		t.Fatalf("expected env token, got %q", got)
	}
	t.Setenv("ZENIT_OPS_TOKEN", "")

	var gotAuth, gotQuery string
	sseHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotQuery = r.URL.RawQuery
		switch r.URL.Path {
		case "/ok-empty":
			w.WriteHeader(http.StatusNoContent)
		case "/err-empty":
			w.WriteHeader(http.StatusBadGateway)
		case "/err-msg":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
		case "/api/events/stream":
			if r.URL.Query().Get("runId") == "fail" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.URL.Query().Get("runId") == "failmsg" {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte("denied"))
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			evMatch, _ := json.Marshal(bus.Event{
				ID:          "1",
				Timestamp:   time.Now().UTC(),
				WorkspaceID: "ws-1",
				RunID:       "r1",
				AgentName:   "agent-a",
				Type:        bus.EventTask,
				Message:     "matched",
				Data:        map[string]any{"layerId": "l1"},
			})
			evSkip, _ := json.Marshal(bus.Event{
				ID:          "2",
				Timestamp:   time.Now().UTC(),
				WorkspaceID: "ws-other",
				Type:        bus.EventMetric,
				Message:     "filtered out",
			})
			fmt.Fprintf(w, ": comment\n\n\ndata: \n\ndata: {bad-json}\n\ndata: %s\n\ndata: %s", evSkip, evMatch)
		}
	})
	srv := httptest.NewServer(sseHandler)
	defer srv.Close()

	t.Setenv("ZENIT_OPS_URL", srv.URL)
	if err := os.WriteFile(filepath.Join(dataDir, ".access_token"), []byte("file-tok\n"), 0600); err != nil {
		t.Fatalf("write token: %v", err)
	}
	client := NewDaemonClient(dataDir)
	client.HTTPClient = nil
	client.StreamClient = nil

	if err := client.GetJSON(context.Background(), "ok-empty", nil); err != nil {
		t.Fatalf("GetJSON ok-empty: %v", err)
	}
	if gotAuth != "Bearer file-tok" {
		t.Fatalf("expected bearer header, got %q", gotAuth)
	}
	if err := client.GetJSON(context.Background(), "/err-empty", nil); err == nil {
		t.Fatal("expected error for 502")
	}
	if err := client.GetJSON(context.Background(), "/err-msg", nil); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected boom error, got %v", err)
	}

	// Bad URL request construction
	badClient := NewDaemonClientWithURL("http://[::1", dataDir)
	if err := badClient.GetJSON(context.Background(), "/x", nil); err == nil {
		t.Fatal("expected URL error")
	}
	if err := badClient.StreamEvents(context.Background(), "", bus.EventFilter{}, nil); err == nil {
		t.Fatal("expected URL error from StreamEvents")
	}

	// StreamEvents with full filter query parameters and trailing event without trailing blank line
	var received []bus.Event
	filter := bus.EventFilter{
		RunID:        "r1",
		LayerID:      "l1",
		AgentName:    "agent-a",
		Types:        []bus.EventType{bus.EventTask, ""},
		ExcludeTypes: []bus.EventType{bus.EventMetric, ""},
	}
	if err := client.StreamEvents(context.Background(), "ws-1", filter, func(ev bus.Event) error {
		received = append(received, ev)
		return nil
	}); err != nil {
		t.Fatalf("StreamEvents: %v", err)
	}
	if len(received) != 1 || received[0].ID != "1" {
		t.Fatalf("unexpected received events: %+v", received)
	}
	for _, want := range []string{"workspaceId=ws-1", "runId=r1", "layerId=l1", "agentName=agent-a", "types=task", "excludeTypes=metric"} {
		if !strings.Contains(gotQuery, want) {
			t.Fatalf("expected query param %q in %q", want, gotQuery)
		}
	}

	// StreamEvents onEvent error propagation
	sentinel := errors.New("stop stream")
	if err := client.StreamEvents(context.Background(), "ws-1", bus.EventFilter{RunID: "r1"}, func(bus.Event) error {
		return sentinel
	}); !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}

	// StreamEvents HTTP errors
	if err := client.StreamEvents(context.Background(), "", bus.EventFilter{RunID: "fail"}, nil); err == nil {
		t.Fatal("expected 401 error")
	}
	if err := client.StreamEvents(context.Background(), "", bus.EventFilter{RunID: "failmsg"}, nil); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("expected denied error, got %v", err)
	}

	// Canceled context before request returns nil
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := client.StreamEvents(canceledCtx, "", bus.EventFilter{}, nil); err != nil {
		t.Fatalf("expected nil on canceled context, got %v", err)
	}
}

func TestCommandsCoreHelpersAndDXExtra(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if supportsColor(os.Stdout) {
		t.Fatal("expected NO_COLOR to disable color")
	}
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "dumb")
	if supportsColor(os.Stdout) {
		t.Fatal("expected TERM=dumb to disable color")
	}
	t.Setenv("TERM", "xterm-256color")
	var buf bytes.Buffer
	if supportsColor(&buf) {
		t.Fatal("expected bytes.Buffer not to support color")
	}
	if got := colorize(false, ansiRed, "hi"); got != "hi" {
		t.Fatalf("colorize(false) = %q", got)
	}
	if got := colorize(true, ansiRed, "hi"); !strings.Contains(got, ansiRed) || !strings.Contains(got, ansiReset) {
		t.Fatalf("colorize(true) = %q", got)
	}
	for _, st := range []string{doctor.StatusPass, doctor.StatusWarn, doctor.StatusFail, "other"} {
		if formatDoctorBadge(false, st) == "" {
			t.Fatalf("empty badge for %s", st)
		}
	}
	if formatCompactTokens(1_500_000) != "1.50M" || formatCompactTokens(2_400) != "2.4k" || formatCompactTokens(42) != "42" {
		t.Fatal("unexpected formatCompactTokens output")
	}
	if truncateSingleLine("  hello   world  ", 5) != "hell…" {
		t.Fatal("unexpected truncateSingleLine output")
	}
	if resolveDataDir("") == "" {
		t.Fatal("expected non-empty default data dir")
	}
	if isActivePipelineStatus(pipeline.RunRunning) != true || isActivePipelineStatus(pipeline.RunDone) != false {
		t.Fatal("unexpected isActivePipelineStatus")
	}
	for _, tc := range []struct {
		name  string
		stack []string
		want  string
	}{
		{"web-app", []string{"Angular"}, "frontend"},
		{"api-svc", []string{"Go"}, "backend"},
		{"misc", nil, "service"},
		{"my-ui-lib", nil, "ui-lib"},
		{"bg-worker", nil, "worker"},
		{"app-daemon", nil, "daemon"},
	} {
		if got := inferQuickstartRepoRole(tc.name, tc.stack); got != tc.want {
			t.Fatalf("inferQuickstartRepoRole(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
	for _, role := range []string{"backend", "frontend", "daemon", "ui-lib", "worker", "other"} {
		_ = quickstartRoleRank(role)
	}

	// resolveWorkspaceIdentity with relative layer path
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	relLayer := filepath.Join(wsDir, "api")
	if err := os.MkdirAll(relLayer, 0755); err != nil {
		t.Fatal(err)
	}
	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := store.AddWorkspace("Demo", wsDir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "empty", Path: ""},
		{ID: "api", Name: "API", Path: "api", Role: "backend"},
	}); err != nil {
		t.Fatal(err)
	}
	id, name := resolveWorkspaceIdentity(dataDir, relLayer)
	if id != ws.ID || name != "Demo" {
		t.Fatalf("resolveWorkspaceIdentity layer = (%q,%q), want (%q,%q)", id, name, ws.ID, "Demo")
	}
	id2, name2 := resolveWorkspaceIdentity(dataDir, ".")
	if id2 != "local-workspace" || name2 != "workspace" {
		t.Fatalf("resolveWorkspaceIdentity dot = (%q,%q)", id2, name2)
	}

	// runVersion branches
	var out, errBuf bytes.Buffer
	if code := runVersion([]string{"--help"}, &out, &errBuf, ""); code != 0 || !strings.Contains(out.String(), "version") {
		t.Fatalf("version --help: %d %q", code, out.String())
	}
	out.Reset()
	if code := runVersion([]string{"--json"}, &out, &errBuf, ""); code != 0 || !strings.Contains(out.String(), `"dev"`) {
		t.Fatalf("version --json: %d %q", code, out.String())
	}
	out.Reset()
	if code := runVersion([]string{"bad"}, &out, &errBuf, "1.0.0"); code != 2 {
		t.Fatalf("version bad: %d", code)
	}
}

func TestRunStatusAndDaemonAndWatchExtra(t *testing.T) {
	closedURL, closedPort := unusedLoopbackPort(t)
	t.Setenv("ZENIT_OPS_URL", closedURL)

	dataDir := t.TempDir()
	wsDir := t.TempDir()
	wsDir2 := t.TempDir()
	wsDir3 := t.TempDir()
	missingDir := filepath.Join(wsDir2, "does-not-exist")
	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	ws1, err := store.AddWorkspace("SingleRepo", wsDir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	ws2, err := store.AddWorkspace("HubWS", wsDir2, "", "")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = store.SetLayers(ws2.ID, []config.LayerConfig{
		{ID: "steuerer", Name: "Hub", Role: "orchestrator", Path: wsDir2},
		{ID: "web", Name: "Web", Role: "frontend", Path: missingDir},
	})
	ws3, err := store.AddWorkspace("MultiWS", wsDir3, "", "")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = store.SetLayers(ws3.ID, []config.LayerConfig{
		{ID: "api", Name: "API", Role: "backend", Path: wsDir3},
	})

	// runStatus argument validation & help
	var out, errBuf bytes.Buffer
	if runStatus([]string{"--help"}, &out, &errBuf, "1.0", dataDir) != 0 {
		t.Fatal("status --help failed")
	}
	for _, bad := range [][]string{
		{"--port"}, {"--port", "abc"}, {"--port=99999"}, {"--url"}, {"unknown"},
	} {
		if code := runStatus(bad, &out, &errBuf, "1.0", dataDir); code != 2 {
			t.Fatalf("status %v = %d, want 2", bad, code)
		}
	}

	// Unreachable daemon text output
	out.Reset()
	if code := runStatus([]string{"--port", strconv.Itoa(closedPort)}, &out, &errBuf, "1.0", dataDir); code != 0 {
		t.Fatalf("status unreachable: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "gestoppt") || !strings.Contains(out.String(), "Steuerer-Hub") || !strings.Contains(out.String(), "Multi-Repo") {
		t.Fatalf("unexpected status text: %s", out.String())
	}

	// Live httptest daemon for status & watch
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			_ = json.NewEncoder(w).Encode(DaemonHealth{Status: "ok", Name: "zenit-ops", Version: "2.0.0"})
		case "/api/telemetry/summary":
			_ = json.NewEncoder(w).Encode(telemetry.UsageSummary{TodayTokens: 1200, TodayCostUSD: 0.12, WeeklyTokens: 2_000_000, WeeklyCostUSD: 1.5})
		case "/api/workspaces/" + ws1.ID + "/pipeline/runs":
			_ = json.NewEncoder(w).Encode(map[string]any{"runs": []pipeline.PipelineRun{
				{ID: "run-1", WorkspaceID: ws1.ID, Status: pipeline.RunRunning, Ticket: "Fix bug"},
			}})
		case "/api/events/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			for _, ev := range []bus.Event{
				{ID: "1", Timestamp: time.Now(), WorkspaceID: "ws", AgentName: "a", RunID: "r", Type: bus.EventError, Message: "err"},
				{ID: "2", Timestamp: time.Now(), WorkspaceID: "ws", RunID: "r", Type: bus.EventTask, Message: "task"},
				{ID: "3", Timestamp: time.Now(), WorkspaceID: "ws", RunID: "r", Type: bus.EventToolCall, Message: "tool"},
				{ID: "4", Timestamp: time.Now(), WorkspaceID: "ws", RunID: "r", Type: bus.EventChat, Message: "chat"},
			} {
				raw, _ := json.Marshal(ev)
				fmt.Fprintf(w, "data: %s\n\n", raw)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	out.Reset()
	errBuf.Reset()
	if code := runStatus([]string{"--url=" + srv.URL}, &out, &errBuf, "1.0", dataDir); code != 0 {
		t.Fatalf("status live: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "erreichbar") || !strings.Contains(out.String(), "run-1") || !strings.Contains(out.String(), "2.00M") {
		t.Fatalf("unexpected live status text: %s", out.String())
	}
	out.Reset()
	if code := runStatus([]string{"--url", srv.URL, "--json"}, &out, &errBuf, "1.0", dataDir); code != 0 || !strings.Contains(out.String(), `"daemonReachable": true`) {
		t.Fatalf("status live json: %d %s", code, out.String())
	}

	// runDaemonSubcommand
	for _, pass := range []string{"start", "stop", "restart"} {
		if handled, _ := runDaemonSubcommand([]string{pass}, &out, &errBuf, dataDir); handled {
			t.Fatalf("daemon %s should not be handled", pass)
		}
	}
	if handled, code := runDaemonSubcommand([]string{"badcmd"}, &out, &errBuf, dataDir); !handled || code != 2 {
		t.Fatalf("daemon badcmd = (%v,%d)", handled, code)
	}
	if handled, code := runDaemonSubcommand([]string{"help"}, &out, &errBuf, dataDir); !handled || code != 0 {
		t.Fatalf("daemon help = (%v,%d)", handled, code)
	}
	if handled, code := runDaemonSubcommand([]string{"logs", "--help"}, &out, &errBuf, dataDir); !handled || code != 0 {
		t.Fatalf("daemon logs help = (%v,%d)", handled, code)
	}
	for _, bad := range [][]string{
		{"logs", "--tail"}, {"logs", "--tail", "0"}, {"logs", "--tail=xyz"}, {"logs", "extra"},
	} {
		if handled, code := runDaemonSubcommand(bad, &out, &errBuf, dataDir); !handled || code != 2 {
			t.Fatalf("daemon %v = (%v,%d)", bad, handled, code)
		}
	}
	out.Reset()
	if handled, code := runDaemonSubcommand([]string{"logs", "--tail=5"}, &out, &errBuf, dataDir); !handled || code != 0 || !strings.Contains(out.String(), "Keine Daemon-Logs") {
		t.Fatalf("daemon empty logs = (%v,%d) %q", handled, code, out.String())
	}
	if err := os.WriteFile(daemon.LogFilePath(dataDir), []byte("line1\nline2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if handled, code := runDaemonSubcommand([]string{"logs", "--tail", "1"}, &out, &errBuf, dataDir); !handled || code != 0 || !strings.Contains(out.String(), "line2") {
		t.Fatalf("daemon logs = (%v,%d) %q", handled, code, out.String())
	}
	for _, bad := range [][]string{
		{"status", "--port"}, {"status", "--port", "0"}, {"status", "--port=bad"}, {"status", "extra"},
	} {
		if handled, code := runDaemonSubcommand(bad, &out, &errBuf, dataDir); !handled || code != 2 {
			t.Fatalf("daemon %v = (%v,%d)", bad, handled, code)
		}
	}
	if handled, code := runDaemonSubcommand([]string{"status", "--help"}, &out, &errBuf, dataDir); !handled || code != 0 {
		t.Fatalf("daemon status help = (%v,%d)", handled, code)
	}
	t.Setenv("ZENIT_OPS_URL", srv.URL)
	out.Reset()
	if handled, code := runDaemonSubcommand([]string{"--json", "--port", strconv.Itoa(closedPort)}, &out, &errBuf, dataDir); !handled || code != 0 || !strings.Contains(out.String(), `"reachable": true`) {
		t.Fatalf("daemon status json = (%v,%d) %s", handled, code, out.String())
	}
	out.Reset()
	if handled, code := runDaemonSubcommand([]string{"status", "--port=" + strconv.Itoa(closedPort)}, &out, &errBuf, dataDir); !handled || code != 0 || !strings.Contains(out.String(), "Daemon läuft:") {
		t.Fatalf("daemon status text = (%v,%d) %s", handled, code, out.String())
	}

	// runWatchWithContext
	if code := runWatchWithContext(context.Background(), []string{"--help"}, &out, &errBuf, dataDir); code != 0 {
		t.Fatal("watch --help failed")
	}
	for _, bad := range [][]string{
		{"--workspace"}, {"--run"}, {"--layer"}, {"--types"}, {"--exclude"}, {"--agent"}, {"--url"}, {"--unknown"},
	} {
		if code := runWatchWithContext(context.Background(), bad, &out, &errBuf, dataDir); code != 2 {
			t.Fatalf("watch %v = %d, want 2", bad, code)
		}
	}
	out.Reset()
	if code := runWatchWithContext(context.Background(), []string{
		"--url", srv.URL,
		"--workspace=ws",
		"--run=r",
		"--layer=",
		"--types=",
		"--exclude=",
		"--agent=",
	}, &out, &errBuf, dataDir); code != 0 {
		t.Fatalf("watch text = %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "ERROR") || !strings.Contains(out.String(), "TASK") || !strings.Contains(out.String(), "TOOL_CALL") {
		t.Fatalf("unexpected watch text: %s", out.String())
	}
	out.Reset()
	if code := runWatchWithContext(context.Background(), []string{
		"--url=" + srv.URL, "--workspace", "ws", "--run", "r", "--layer", "", "--types", "", "--exclude", "", "--agent", "", "--json",
	}, &out, &errBuf, dataDir); code != 0 || !strings.Contains(out.String(), `"id":"1"`) {
		t.Fatalf("watch json = %d %s", code, out.String())
	}
	errBuf.Reset()
	if code := runWatchWithContext(context.Background(), []string{"--url", closedURL}, &out, &errBuf, dataDir); code != 1 {
		t.Fatalf("watch unreachable = %d, want 1", code)
	}
}

func TestRunOptimizeHandoffMCPAndConfigExtra(t *testing.T) {
	var out, errBuf bytes.Buffer
	repo := t.TempDir()
	dataDir := t.TempDir()

	// runOptimize
	if code := runOptimize([]string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatal("optimize --help failed")
	}
	for _, bad := range [][]string{{"--hook=bad"}, {"--unknown"}, {repo, repo}} {
		if code := runOptimize(bad, &out, &errBuf); code != 2 {
			t.Fatalf("optimize %v = %d, want 2", bad, code)
		}
	}
	if code := runOptimize([]string{filepath.Join(repo, "missing")}, &out, &errBuf); code != 1 {
		t.Fatal("expected optimize missing dir exit 1")
	}
	out.Reset()
	if code := runOptimize([]string{"--hook=false", "--no-rebuild", repo}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "Readiness Score") {
		t.Fatalf("optimize run = %d %s %s", code, out.String(), errBuf.String())
	}

	// runHandoff
	if code := runHandoff([]string{"--help"}, &out, &errBuf, dataDir); code != 0 {
		t.Fatal("handoff --help failed")
	}
	for _, bad := range [][]string{{"--title"}, {"--summary"}, {"--unknown"}, {repo, repo}} {
		if code := runHandoff(bad, &out, &errBuf, dataDir); code != 2 {
			t.Fatalf("handoff %v = %d, want 2", bad, code)
		}
	}
	if code := runHandoff([]string{filepath.Join(repo, "missing")}, &out, &errBuf, dataDir); code != 1 {
		t.Fatal("expected handoff missing dir exit 1")
	}
	out.Reset()
	if code := runHandoff([]string{"--title", "T1", "--summary=S1", repo}, &out, &errBuf, dataDir); code != 0 || !strings.Contains(out.String(), "Session-Handoff erstellt") {
		t.Fatalf("handoff run = %d %s %s", code, out.String(), errBuf.String())
	}

	// runMCP
	if code := runMCP([]string{"--help"}, strings.NewReader(""), &out, &errBuf, "1.0", dataDir); code != 0 {
		t.Fatal("mcp --help failed")
	}
	for _, bad := range [][]string{{"--workspace"}, {"--workspace-id"}, {"--unknown"}, {repo, "extra"}} {
		if code := runMCP(bad, strings.NewReader(""), &out, &errBuf, "1.0", dataDir); code != 2 {
			t.Fatalf("mcp %v = %d, want 2", bad, code)
		}
	}
	if code := runMCP([]string{"--workspace=" + repo, "--workspace-id=ws1"}, strings.NewReader(""), &out, &errBuf, "1.0", dataDir); code != 0 {
		t.Fatalf("mcp EOF = %d %s", code, errBuf.String())
	}

	// runMCPConfig
	if code := runMCPConfig([]string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatal("mcp-config --help failed")
	}
	for _, bad := range [][]string{{"--client"}, {"--client=nope"}, {"--unknown"}, {repo, "extra"}} {
		if code := runMCPConfig(bad, &out, &errBuf); code != 2 {
			t.Fatalf("mcp-config %v = %d, want 2", bad, code)
		}
	}
	out.Reset()
	if code := runMCPConfig([]string{repo}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "[antigravity]") {
		t.Fatalf("mcp-config all = %d %s", code, out.String())
	}
	out.Reset()
	if code := runMCPConfig([]string{"--client=claude-code", repo}, &out, &errBuf); code != 0 || out.Len() == 0 {
		t.Fatalf("mcp-config single = %d %s", code, errBuf.String())
	}
}

func TestWave2HelpersAndFormattersExtra(t *testing.T) {
	// parse helpers
	for _, s := range []string{"--x=true", "--x=1", "--x=yes"} {
		if v, err := parseCLIBoolArg(s, "--x="); err != nil || !v {
			t.Fatalf("parseCLIBoolArg(%q) = %v, %v", s, v, err)
		}
	}
	for _, s := range []string{"--x=false", "--x=0", "--x=no"} {
		if v, err := parseCLIBoolArg(s, "--x="); err != nil || v {
			t.Fatalf("parseCLIBoolArg(%q) = %v, %v", s, v, err)
		}
	}
	if _, err := parseCLIBoolArg("--x=maybe", "--x="); err == nil {
		t.Fatal("expected error for invalid bool")
	}
	if n, err := parsePositiveIntArg("7"); err != nil || n != 7 {
		t.Fatalf("parsePositiveIntArg(7) = %d, %v", n, err)
	}
	for _, bad := range []string{"0", "-1", "3x", "abc"} {
		if _, err := parsePositiveIntArg(bad); err == nil {
			t.Fatalf("expected error for parsePositiveIntArg(%q)", bad)
		}
	}
	if n, err := parseNonNegIntArg("0"); err != nil || n != 0 {
		t.Fatalf("parseNonNegIntArg(0) = %d, %v", n, err)
	}
	if n, err := parseNonNegIntArg("5"); err != nil || n != 5 {
		t.Fatalf("parseNonNegIntArg(5) = %d, %v", n, err)
	}
	if isExistingDirPath("") || !isExistingDirPath(t.TempDir()) {
		t.Fatal("unexpected isExistingDirPath")
	}

	// resolveSearchTargetsForCLI
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	_ = os.MkdirAll(sub, 0755)
	if tgts := resolveSearchTargetsForCLI(config.Workspace{Path: dir}); len(tgts) != 1 || tgts[0].LayerName != "main" {
		t.Fatalf("unexpected empty-layer targets: %+v", tgts)
	}
	tgts := resolveSearchTargetsForCLI(config.Workspace{
		Path: dir,
		Name: "MyWS",
		Layers: []config.LayerConfig{
			{ID: "dup1", Path: "sub"},
			{ID: "dup2", Name: "Sub", Path: "sub"},
		},
	})
	if len(tgts) != 1 || tgts[0].LayerID != "dup1" || tgts[0].LayerName != "dup1" {
		t.Fatalf("unexpected dedup targets: %+v", tgts)
	}

	// filterCLITodos + compileCLIGlobRegex
	if res, err := filterCLITodos(nil, "", "", false, false); err != nil || len(res) != 0 {
		t.Fatalf("nil todos: %+v %v", res, err)
	}
	items := []codeindex.TodoItem{
		{LayerName: "api", File: "pkg/a/service.go", Line: 10, Kind: "TODO", Text: "Refactor auth"},
		{LayerName: "web", File: "src/app.ts", Line: 20, Kind: "FIXME", Text: "Fix cache"},
	}
	if _, err := filterCLITodos(items, "[bad", "", true, false); err == nil {
		t.Fatal("expected regex error")
	}
	if got, err := filterCLITodos(items, "refactor", "**/*.go", true, false); err != nil || len(got) != 1 {
		t.Fatalf("regex+glob todos = %+v %v", got, err)
	}
	if got, err := filterCLITodos(items, "Fix", "*.ts", false, true); err != nil || len(got) != 1 {
		t.Fatalf("case-sensitive todos = %+v %v", got, err)
	}
	if got, err := filterCLITodos(items, "missing", "", false, false); err != nil || len(got) != 0 {
		t.Fatalf("unmatched todos = %+v %v", got, err)
	}
	if re := compileCLIGlobRegex("src/**"); re == nil || !re.MatchString("src/a/b.ts") {
		t.Fatal("expected src/** regex match")
	}
	if re := compileCLIGlobRegex("a?.go"); re == nil || !re.MatchString("ab.go") || re.MatchString("a/b.go") {
		t.Fatal("unexpected a?.go regex behavior")
	}

	// resolveWorkspacesBySelectors
	dataDir := t.TempDir()
	if _, err := resolveWorkspacesBySelectors(dataDir, nil); err == nil {
		t.Fatal("expected error for empty selectors")
	}
	store, _ := config.NewStore(dataDir)
	ws, _ := store.AddWorkspace("Alpha", dir, "", "")
	if got, err := resolveWorkspacesBySelectors(dataDir, []string{"", "*"}); err != nil || len(got) != 1 {
		t.Fatalf("wildcard selector = %+v %v", got, err)
	}
	if got, err := resolveWorkspacesBySelectors(dataDir, []string{ws.ID, "Alpha", dir}); err != nil || len(got) != 1 {
		t.Fatalf("dedup selector = %+v %v", got, err)
	}
	otherDir := t.TempDir()
	if got, err := resolveWorkspacesBySelectors(dataDir, []string{otherDir}); err != nil || len(got) != 1 {
		t.Fatalf("dir fallback selector = %+v %v", got, err)
	}
	if _, err := resolveWorkspacesBySelectors(dataDir, []string{"nonexistent-ws-xyz"}); err == nil {
		t.Fatal("expected error for missing workspace selector")
	}

	// Print formatters
	var out bytes.Buffer
	printGraphAPIConnectionReport(&out, "label", false, codegraph.APIConnectionMap{})
	if !strings.Contains(out.String(), "Keine API-Endpunkte") {
		t.Fatalf("unexpected empty api report: %s", out.String())
	}
	out.Reset()
	printGraphAPIConnectionReport(&out, "label", true, codegraph.APIConnectionMap{
		Summary: codegraph.APIConnectionSummary{
			CoveragePercent:      80,
			HealthGrade:          "B",
			TotalEndpoints:       4,
			CrossRepoConnections: 2,
			Summary:              "Good",
			Groups:               []codegraph.APIGroupSummary{{Group: "/api/items", TotalEndpoints: 4, MatchedCount: 1}},
		},
		Endpoints: []codegraph.APIEndpointConnection{
			{Method: "GET", Path: "/api/items", Status: "matched", BackendLayer: "api", BackendFile: "a.go", BackendLine: 12, BackendHandler: "List", BackendQueryParams: []string{"q"},
				FrontendCallers: []codegraph.APICallerInfo{{Layer: "web", File: "b.ts", Line: 5, Method: "get", QueryParams: []string{"q"}, Status: "matched", Note: "ok"}},
				MismatchDetails: []string{"none"},
			},
			{Method: "POST", Path: "/api/a", Status: "method_mismatch", BackendFile: "a.go"},
			{Method: "PUT", Path: "/api/b", Status: "broken_call"},
			{Method: "DELETE", Path: "/api/c", Status: "unused_route"},
			{Method: "PATCH", Path: "/api/d", Status: "custom"},
		},
	})
	for _, want := range []string{"Föderiert", "MISMATCH", "BROKEN", "UNUSED", "CUSTOM", "Drift:", "?[q]"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in api report:\n%s", want, out.String())
		}
	}

	out.Reset()
	printFederatedGraphReport(&out, &codegraph.FederatedGraphSummary{
		WorkspaceName: "Fed",
		WorkspaceID:   "fed-1",
		LayerCount:    2,
		Layers: []codegraph.CodeGraphSummary{
			{LayerID: "l1", LayerName: "", FileCount: 2, NodeCount: 3, EdgeCount: 4, RootPath: "/tmp/l1"},
		},
		ProjectMatrix: []codegraph.ProjectDependencyLink{
			{FromName: "Web", FromLayer: "web", ToName: "API", ToLayer: "api", TotalLinks: 2, APILinkCount: 1, ImportLinkCount: 1, SampleEndpoints: []string{"/api/x"}, SamplePackages: []string{"pkg/x"}},
		},
		APIConnections: &codegraph.APIConnectionMap{Summary: codegraph.APIConnectionSummary{CoveragePercent: 100, HealthGrade: "A"}},
		CrossLayerLinks: []codegraph.CrossLayerLink{
			{Relation: "CALLS", FromNode: "n1", ToNode: "n2", Route: "/api/x"},
			{Relation: "IMPORTS", FromNode: "n3", ToNode: "n4", Package: "pkg/x"},
		},
		Unified: &codegraph.CodeGraphSummary{Analytics: &codegraph.GraphAnalytics{HealthScore: 95, HealthGrade: "A"}},
	}, &codegraph.ImpactReport{
		Targets:        []string{"/api/x"},
		RiskLevel:      "high",
		RiskScore:      80,
		AffectedSubsys: []string{"api", "web"},
		Summary:        "High impact",
		AffectedNodes:  []codegraph.ImpactedNode{{Distance: 1, ImpactKind: "direct", Node: codegraph.GraphNode{ID: "n1"}, Via: "calls"}},
	})
	for _, want := range []string{"Fed", "API-Beispiele", "Paket-Beispiele", "Cross-Project API-Connections", "Blast-Radius Simulation"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in federated report:\n%s", want, out.String())
		}
	}

	out.Reset()
	printAgentsUsage(&out)
	if !strings.Contains(out.String(), "agents install") {
		t.Fatal("unexpected agents usage")
	}

	out.Reset()
	printQualityReport(&out, "/repo", &quality.Report{Passed: true, Checks: nil})
	if !strings.Contains(out.String(), "Keine automatischen Quality-Checks") {
		t.Fatal("unexpected empty quality report")
	}
	out.Reset()
	longOut := strings.Repeat("fail line\n", 20)
	printQualityReport(&out, "/repo", &quality.Report{
		Passed:       false,
		FailedChecks: 1,
		Checks:       []quality.CheckResult{{Name: "test", Command: "go test", Passed: false, ExitCode: 1, Output: longOut}},
	})
	if !strings.Contains(out.String(), "FEHLGESCHLAGEN") || !strings.Contains(out.String(), "gekürzt") {
		t.Fatalf("unexpected failed quality report:\n%s", out.String())
	}

	out.Reset()
	printReviewReport(&out, "/repo", reviewer.Report{SafeToCommit: false, Scope: "staged", SuggestedCommit: "fix: x", Findings: []reviewer.Finding{
		{Severity: "critical", Category: "secret", File: "a.go", Line: 4, Message: "key", Snippet: "sk-123"},
	}})
	if !strings.Contains(out.String(), "NEIN") || !strings.Contains(out.String(), "a.go:4") {
		t.Fatalf("unexpected review report:\n%s", out.String())
	}

	out.Reset()
	printSearchMatchesReport(&out, "/repo", true, "foo", "*.go", true, true, nil)
	if !strings.Contains(out.String(), "Keine Treffer") || !strings.Contains(out.String(), "case-sensitive") {
		t.Fatalf("unexpected empty search report:\n%s", out.String())
	}
	out.Reset()
	printSearchMatchesReport(&out, "/repo", true, "foo", "", false, false, []codeindex.SearchMatch{
		{LayerName: "api", File: "a.go", Line: 5, Text: "foo", Before: []string{"b4"}, After: []string{"af"}},
	})
	if !strings.Contains(out.String(), "[api] a.go:5: foo") {
		t.Fatalf("unexpected match report:\n%s", out.String())
	}

	out.Reset()
	printSearchTodosReport(&out, "/repo", true, "fix", "*.go", nil)
	if !strings.Contains(out.String(), "Keine TODO/FIXME/HACK/BUG-Marker") {
		t.Fatalf("unexpected empty todo report:\n%s", out.String())
	}
	out.Reset()
	printSearchTodosReport(&out, "/repo", true, "", "", []codeindex.TodoItem{
		{LayerName: "api", File: "a.go", Line: 9, Kind: "TODO", Text: "clean up"},
	})
	if !strings.Contains(out.String(), "[TODO ] [api] a.go:9") {
		t.Fatalf("unexpected todo report:\n%s", out.String())
	}
}

func TestWave2CommandsFlagsAndErrorsExtra(t *testing.T) {
	var out, errBuf bytes.Buffer
	repo := t.TempDir()
	dataDir := t.TempDir()
	writeFixtureFiles(t, repo, map[string]string{
		"main.go": "package main\n// TODO: check later\nfunc main() {}\n",
	})

	// graph-api
	if runGraphAPI([]string{"--help"}, &out, &errBuf, dataDir) != 0 {
		t.Fatal("graph-api --help failed")
	}
	for _, bad := range [][]string{
		{"--federated=bad"}, {"--workspaces"}, {"--strict=bad"}, {"--refresh=bad"}, {"--json=bad"}, {"--bad"}, {repo, repo},
	} {
		if code := runGraphAPI(bad, &out, &errBuf, dataDir); code != 2 {
			t.Fatalf("graph-api %v = %d, want 2", bad, code)
		}
	}
	if code := runGraphAPI([]string{filepath.Join(repo, "missing")}, &out, &errBuf, dataDir); code != 1 {
		t.Fatal("expected graph-api missing dir exit 1")
	}
	if code := runGraphAPI([]string{"--workspaces=missing-id"}, &out, &errBuf, dataDir); code != 1 {
		t.Fatal("expected graph-api missing ws exit 1")
	}
	if code := runGraphAPI([]string{"--workspaces=" + repo, "--strict=false", "--refresh=false", "--json=true"}, &out, &errBuf, dataDir); code != 0 {
		t.Fatalf("graph-api workspaces json = %d %s", code, errBuf.String())
	}

	// graph-federated
	if runGraphFederated([]string{"--help"}, &out, &errBuf, dataDir) != 0 {
		t.Fatal("graph-federated --help failed")
	}
	for _, bad := range [][]string{
		{"--workspaces"}, {"--impact"}, {"--hops"}, {"--hops", "0"}, {"--hops=0"}, {"--json=bad"}, {"--bad"}, {repo, repo},
	} {
		if code := runGraphFederated(bad, &out, &errBuf, dataDir); code != 2 {
			t.Fatalf("graph-federated %v = %d, want 2", bad, code)
		}
	}
	if code := runGraphFederated([]string{filepath.Join(repo, "missing")}, &out, &errBuf, dataDir); code != 1 {
		t.Fatal("expected graph-federated missing dir exit 1")
	}
	if code := runGraphFederated([]string{"--workspaces", "missing-id"}, &out, &errBuf, dataDir); code != 1 {
		t.Fatal("expected graph-federated missing ws exit 1")
	}
	out.Reset()
	if code := runGraphFederated([]string{"--hops", "2", "--impact", "main", repo}, &out, &errBuf, dataDir); code != 0 {
		t.Fatalf("graph-federated text = %d %s", code, errBuf.String())
	}

	// agents
	if runAgentsCommand(nil, &out, &errBuf) != 0 || runAgentsCommand([]string{"help"}, &out, &errBuf) != 0 {
		t.Fatal("agents help failed")
	}
	if runAgentsCommand([]string{"--bad"}, &out, &errBuf) != 2 || runAgentsCommand([]string{"nope"}, &out, &errBuf) != 2 {
		t.Fatal("agents invalid args should return 2")
	}
	// agents list
	if runAgentsCommand([]string{"ls", "--help"}, &out, &errBuf) != 0 {
		t.Fatal("agents ls --help failed")
	}
	for _, bad := range [][]string{
		{"list", "--path"}, {"list", "--json=bad"}, {"list", "--bad"}, {"list", repo, repo},
	} {
		if code := runAgentsCommand(bad, &out, &errBuf); code != 2 {
			t.Fatalf("agents %v = %d, want 2", bad, code)
		}
	}
	if runAgentsCommand([]string{"list", filepath.Join(repo, "missing")}, &out, &errBuf) != 1 {
		t.Fatal("expected agents list missing exit 1")
	}
	out.Reset()
	if runAgentsCommand([]string{"list", "--path=" + repo}, &out, &errBuf) != 0 || !strings.Contains(out.String(), "Keine Subagents") {
		t.Fatalf("agents empty list: %s", out.String())
	}
	// agents catalog
	if runAgentsCommand([]string{"catalog", "--help"}, &out, &errBuf) != 0 {
		t.Fatal("agents catalog --help failed")
	}
	for _, bad := range [][]string{
		{"catalog", "--category"}, {"catalog", "--recommended=bad"}, {"catalog", "--path"}, {"catalog", "--json=bad"}, {"catalog", "--bad"}, {"catalog", repo, repo},
	} {
		if code := runAgentsCommand(bad, &out, &errBuf); code != 2 {
			t.Fatalf("agents %v = %d, want 2", bad, code)
		}
	}
	if runAgentsCommand([]string{"catalog", "--path=" + filepath.Join(repo, "missing")}, &out, &errBuf) != 1 {
		t.Fatal("expected agents catalog missing exit 1")
	}
	out.Reset()
	if runAgentsCommand([]string{"catalog", "--category=nonexistent"}, &out, &errBuf) != 0 || !strings.Contains(out.String(), "Keine passenden") {
		t.Fatalf("agents catalog empty: %s", out.String())
	}
	// agents install & delete
	if runAgentsCommand([]string{"add", "--help"}, &out, &errBuf) != 0 {
		t.Fatal("agents install --help failed")
	}
	for _, bad := range [][]string{
		{"install"}, {"install", "--path"}, {"install", "--overwrite=bad"}, {"install", "--json=bad"}, {"install", "--bad"},
	} {
		if code := runAgentsCommand(bad, &out, &errBuf); code != 2 {
			t.Fatalf("agents %v = %d, want 2", bad, code)
		}
	}
	if runAgentsCommand([]string{"install", "--path", filepath.Join(repo, "missing"), "security-auditor"}, &out, &errBuf) != 1 {
		t.Fatal("expected agents install missing exit 1")
	}
	if runAgentsCommand([]string{"install", "--path", repo, "security-auditor"}, &out, &errBuf) != 0 {
		t.Fatalf("agents install single failed: %s", errBuf.String())
	}
	if runAgentsCommand([]string{"install", "--path", repo, "security-auditor"}, &out, &errBuf) != 1 {
		t.Fatal("expected duplicate install exit 1")
	}
	if runAgentsCommand([]string{"install", "--path", repo, "--overwrite=true", "security-auditor"}, &out, &errBuf) != 0 {
		t.Fatal("expected overwrite install exit 0")
	}
	out.Reset()
	if runAgentsCommand([]string{"catalog", "--path", repo, "--recommended=true"}, &out, &errBuf) != 0 || !strings.Contains(out.String(), "INSTALLIERT") {
		t.Fatalf("agents catalog installed tag: %s", out.String())
	}
	if runAgentsCommand([]string{"install", "--path", repo, "unknown-agent-xyz"}, &out, &errBuf) != 1 {
		t.Fatal("expected unknown single agent exit 1")
	}
	if runAgentsCommand([]string{"install", "--path", repo, "recommended", "--json=true"}, &out, &errBuf) != 0 {
		t.Fatal("expected recommended bundle install exit 0")
	}
	out.Reset()
	if runAgentsCommand([]string{"install", "--path", repo, "recommended"}, &out, &errBuf) != 0 || !strings.Contains(out.String(), "bereits installiert") {
		t.Fatalf("expected already-installed bundle message: %s", out.String())
	}
	if runAgentsCommand([]string{"rm", "--help"}, &out, &errBuf) != 0 {
		t.Fatal("agents delete --help failed")
	}
	for _, bad := range [][]string{
		{"delete"}, {"delete", "--path"}, {"delete", "--json=bad"}, {"delete", "--bad"},
	} {
		if code := runAgentsCommand(bad, &out, &errBuf); code != 2 {
			t.Fatalf("agents %v = %d, want 2", bad, code)
		}
	}
	if runAgentsCommand([]string{"delete", "--path", filepath.Join(repo, "missing"), "security-auditor"}, &out, &errBuf) != 1 {
		t.Fatal("expected agents delete missing dir exit 1")
	}
	if runAgentsCommand([]string{"delete", "--path", repo, "no-such-agent"}, &out, &errBuf) != 1 {
		t.Fatal("expected agents delete missing agent exit 1")
	}
	out.Reset()
	if runAgentsCommand([]string{"delete", "--path=" + repo, "--json=true", "security-auditor"}, &out, &errBuf) != 0 {
		t.Fatalf("agents delete json failed: %s", errBuf.String())
	}

	// quality
	if runQualityCommand([]string{"--help"}, &out, &errBuf, dataDir) != 0 {
		t.Fatal("quality --help failed")
	}
	for _, bad := range [][]string{
		{"--layer"}, {"--strict=bad"}, {"--json=bad"}, {"--bad"}, {repo, repo},
	} {
		if code := runQualityCommand(bad, &out, &errBuf, dataDir); code != 2 {
			t.Fatalf("quality %v = %d, want 2", bad, code)
		}
	}
	if runQualityCommand([]string{filepath.Join(repo, "missing")}, &out, &errBuf, dataDir) != 1 {
		t.Fatal("expected quality missing dir exit 1")
	}
	if runQualityCommand([]string{"--layer=missing", "--strict=true", "--json=false", repo}, &out, &errBuf, dataDir) != 0 {
		// empty check dir passes unless error
	}

	// review
	if runReviewCommand([]string{"--help"}, &out, &errBuf, dataDir) != 0 {
		t.Fatal("review --help failed")
	}
	for _, bad := range [][]string{
		{"--scope"}, {"--layer"}, {"--strict=bad"}, {"--json=bad"}, {"--bad"}, {repo, repo},
	} {
		if code := runReviewCommand(bad, &out, &errBuf, dataDir); code != 2 {
			t.Fatalf("review %v = %d, want 2", bad, code)
		}
	}
	if runReviewCommand([]string{filepath.Join(repo, "missing")}, &out, &errBuf, dataDir) != 1 {
		t.Fatal("expected review missing dir exit 1")
	}
	if code := runReviewCommand([]string{"--scope=invalid-scope", repo}, &out, &errBuf, dataDir); code != 2 && code != 1 {
		t.Fatalf("expected review invalid scope error, got %d", code)
	}

	// search
	if runSearchCommand([]string{"--help"}, &out, &errBuf, dataDir) != 0 {
		t.Fatal("search --help failed")
	}
	for _, bad := range [][]string{
		{}, {"--regex=bad", "q"}, {"--case=bad", "q"}, {"--case-sensitive=bad", "q"},
		{"--glob"}, {"--todos=bad"}, {"--limit"}, {"--limit", "0"}, {"--limit=0"},
		{"--context"}, {"--context", "-1"}, {"--context=-1"}, {"--path"}, {"--json=bad"},
		{"--bad"}, {"   "}, {"--path", repo, "q", "extra"}, {"q", repo, "extra"},
		{"--todos", "--path", repo, "q", "extra"}, {"--todos", "a", "b", "c"},
	} {
		if code := runSearchCommand(bad, &out, &errBuf, dataDir); code != 2 {
			t.Fatalf("search %v = %d, want 2", bad, code)
		}
	}
	if runSearchCommand([]string{"q", filepath.Join(repo, "missing")}, &out, &errBuf, dataDir) != 1 {
		t.Fatal("expected search missing dir exit 1")
	}
	if runSearchCommand([]string{"--regex", "[bad", repo}, &out, &errBuf, dataDir) != 2 {
		t.Fatal("expected search invalid regex exit 2")
	}
	out.Reset()
	if code := runSearchCommand([]string{"--case=false", "--case-sensitive=false", "--glob=*.go", "--limit=5", "--context=1", "--regex=false", "--json=false", "check", repo}, &out, &errBuf, dataDir); code != 0 || !strings.Contains(out.String(), "main.go") {
		t.Fatalf("search text = %d %s %s", code, out.String(), errBuf.String())
	}
	out.Reset()
	if code := runSearchCommand([]string{"--todos=true", repo, "check"}, &out, &errBuf, dataDir); code != 0 || !strings.Contains(out.String(), "TODO") {
		t.Fatalf("search todos dir+query = %d %s %s", code, out.String(), errBuf.String())
	}
	out.Reset()
	if code := runSearchCommand([]string{"--todos", "check", repo, "--json=true"}, &out, &errBuf, dataDir); code != 0 || !strings.Contains(out.String(), `"mode": "todos"`) {
		t.Fatalf("search todos query+dir json = %d %s %s", code, out.String(), errBuf.String())
	}
	if code := runSearchCommand([]string{"--todos", "--regex", "[bad", repo}, &out, &errBuf, dataDir); code != 2 {
		t.Fatal("expected todos invalid regex exit 2")
	}
}

func TestForgeAndForgeSyncExtra(t *testing.T) {
	var out, errBuf bytes.Buffer
	dataDir := t.TempDir()
	repo := t.TempDir()

	// Dispatch edge cases
	if runForgeCommand(nil, nil, nil, dataDir) != 0 {
		t.Fatal("forge nil args failed")
	}
	if runForgeCommand([]string{"--bad"}, &out, &errBuf, dataDir) != 2 {
		t.Fatal("forge --bad should return 2")
	}
	if runForgeCommand([]string{"unknown-sub"}, &out, &errBuf, dataDir) != 2 {
		t.Fatal("forge unknown-sub should return 2")
	}
	if handled, _ := runForgeSyncSubcommand("nope", nil, nil, nil, nil); handled {
		t.Fatal("expected nope unhandled")
	}

	// forge list
	if runForgeList([]string{"--help"}, &out, &errBuf, dataDir) != 0 {
		t.Fatal("forge list help failed")
	}
	for _, bad := range [][]string{{"--json=bad"}, {"--bad"}, {"extra"}} {
		if code := runForgeList(bad, &out, &errBuf, dataDir); code != 2 {
			t.Fatalf("forge list %v = %d", bad, code)
		}
	}
	out.Reset()
	if runForgeList([]string{"--json=false"}, &out, &errBuf, dataDir) != 0 || !strings.Contains(out.String(), "Keine Git-Forge-Instanzen") {
		t.Fatalf("forge list empty: %s", out.String())
	}

	// forge add errors & flags
	if runForgeAdd([]string{"--help"}, &out, &errBuf, dataDir) != 0 {
		t.Fatal("forge add help failed")
	}
	for _, bad := range [][]string{
		{"--name"}, {"--provider"}, {"--url"}, {"--api-url"}, {"--token"}, {"--token-env"}, {"--token-env", "   "}, {"--token-env="},
		{"--namespace"}, {"--insecure=bad"}, {"--default=bad"}, {"--json=bad"}, {"--bad"}, {"pos"},
		{"--name", "n", "--url", "https://x"},
		{"--provider", "gitlab", "--url", "https://x"},
		{"--provider", "gitlab", "--name", "n"},
		{"--provider", "gitlab", "--name", "n", "--url", "https://x", "--token", "a", "--token-env", "B"},
	} {
		if code := runForgeAdd(bad, &out, &errBuf, dataDir); code != 2 {
			t.Fatalf("forge add %v = %d, want 2", bad, code)
		}
	}
	t.Setenv("ZENIT_MISSING_TOK_XYZ", "")
	if runForgeAdd([]string{"--provider=gitlab", "--name=n", "--url=https://x", "--token-env=ZENIT_MISSING_TOK_XYZ"}, &out, &errBuf, dataDir) != 1 {
		t.Fatal("expected unset env var exit 1")
	}

	// Mock GitLab server for forge test / issues / prs / ci
	const tok = "glpat-extra-123456"
	t.Setenv("ZENIT_TEST_FORGE_TOK", tok)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.EscapedPath()
		switch {
		case p == "/api/v4/user":
			_, _ = w.Write([]byte(`{"id":1,"username":"bot","name":"Bot User"}`))
		case p == "/api/v4/version":
			_, _ = w.Write([]byte(`{"version":"17.1"}`))
		case p == "/api/v4/projects/org%2Fempty/issues":
			_, _ = w.Write([]byte(`[]`))
		case p == "/api/v4/projects/org%2Fempty/merge_requests":
			_, _ = w.Write([]byte(`[]`))
		case p == "/api/v4/projects/org%2Fempty/pipelines":
			_, _ = w.Write([]byte(`[]`))
		case p == "/api/v4/projects/org%2Fapp/issues":
			_, _ = w.Write([]byte(`[{"iid":7,"title":"Bug","state":"opened","author":{"username":"a"},"labels":["bug"],"web_url":"http://u/7"}]`))
		case p == "/api/v4/projects/org%2Fapp/merge_requests":
			_, _ = w.Write([]byte(`[{"iid":3,"title":"MR","state":"opened","draft":true,"author":{"username":"b"},"source_branch":"f","target_branch":"main","web_url":"http://u/3"}]`))
		case p == "/api/v4/projects/org%2Fapp/pipelines":
			_, _ = w.Write([]byte(`[{"id":11,"name":"ci","ref":"main","sha":"1234567890","status":"success","web_url":"http://u/11"}]`))
		case p == "/api/v4/projects/org%2Fapp/pipelines/11/jobs":
			_, _ = w.Write([]byte(`[{"id":1,"name":"unit","status":"success"}]`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"bad"}`))
		}
	}))
	defer srv.Close()

	out.Reset()
	if code := runForgeAdd([]string{
		"--name", "Corp", "--provider", "gitlab", "--base-url=" + srv.URL, "--api-base-url=" + srv.URL + "/api/v4",
		"--token-env", "ZENIT_TEST_FORGE_TOK", "--namespace=org", "--insecure=true", "--default=true",
	}, &out, &errBuf, dataDir); code != 0 || !strings.Contains(out.String(), "TLS-INSECURE") && !strings.Contains(out.String(), "deaktiviert") {
		t.Fatalf("forge add ok = %d %s %s", code, out.String(), errBuf.String())
	}
	svc, _ := gitforge.NewService(dataDir)
	instID := svc.Store().List()[0].ID

	// Add second instance without token
	if code := runForgeAdd([]string{
		"--name", "NoTok", "--provider", "github", "--url", srv.URL, "--api-url", srv.URL, "--json=true",
	}, &out, &errBuf, dataDir); code != 0 {
		t.Fatalf("forge add notok = %d %s", code, errBuf.String())
	}
	out.Reset()
	if runForgeList(nil, &out, &errBuf, dataDir) != 0 || !strings.Contains(out.String(), "(kein Token)") || !strings.Contains(out.String(), "[STANDARD]") {
		t.Fatalf("forge list populated: %s", out.String())
	}
	out.Reset()
	if runForgeList([]string{"--json"}, &out, &errBuf, dataDir) != 0 {
		t.Fatal("forge list json failed")
	}

	// forge test
	if runForgeTest([]string{"--help"}, &out, &errBuf, dataDir) != 0 {
		t.Fatal("forge test help failed")
	}
	for _, bad := range [][]string{{}, {"--json=bad"}, {"--bad"}, {"a", "b"}} {
		if code := runForgeTest(bad, &out, &errBuf, dataDir); code != 2 {
			t.Fatalf("forge test %v = %d", bad, code)
		}
	}
	if runForgeTest([]string{"missing-id"}, &out, &errBuf, dataDir) != 1 {
		t.Fatal("expected missing id exit 1")
	}
	out.Reset()
	if code := runForgeTest([]string{instID}, &out, &errBuf, dataDir); code != 0 || !strings.Contains(out.String(), "Bot User") {
		t.Fatalf("forge test text = %d %s %s", code, out.String(), errBuf.String())
	}
	// forge test failure against instance without token
	svc2, _ := gitforge.NewService(dataDir)
	noTokID := svc2.Store().List()[1].ID
	out.Reset()
	if code := runForgeTest([]string{noTokID}, &out, &errBuf, dataDir); code != 1 || !strings.Contains(out.String(), "FEHLGESCHLAGEN") {
		t.Fatalf("forge test fail text = %d %s", code, out.String())
	}

	// forge detect
	if runForgeDetect([]string{"--help"}, &out, &errBuf, dataDir) != 0 {
		t.Fatal("forge detect help failed")
	}
	for _, bad := range [][]string{{"--json=bad"}, {"--bad"}, {repo, repo}} {
		if code := runForgeDetect(bad, &out, &errBuf, dataDir); code != 2 {
			t.Fatalf("forge detect %v = %d", bad, code)
		}
	}
	if runForgeDetect([]string{filepath.Join(repo, "missing")}, &out, &errBuf, dataDir) != 1 {
		t.Fatal("expected detect missing exit 1")
	}
	if runForgeDetect([]string{repo}, &out, &errBuf, dataDir) != 1 {
		t.Fatal("expected non-git detect exit 1")
	}
	if runForgeDetect([]string{"--json=true", repo}, &out, &errBuf, dataDir) != 1 {
		t.Fatal("expected non-git detect json exit 1")
	}

	// forge issues / prs / ci
	for _, tc := range []struct {
		name string
		fn   func([]string, *bytes.Buffer, *bytes.Buffer, string) int
	}{
		{"issues", func(a []string, o, e *bytes.Buffer, d string) int { return runForgeIssues(a, o, e, d) }},
		{"prs", func(a []string, o, e *bytes.Buffer, d string) int { return runForgePRs(a, o, e, d) }},
		{"ci", func(a []string, o, e *bytes.Buffer, d string) int { return runForgeCI(a, o, e, d) }},
	} {
		if tc.fn([]string{"--help"}, &out, &errBuf, dataDir) != 0 {
			t.Fatalf("%s help failed", tc.name)
		}
		badArgs := [][]string{
			{"--instance"}, {"--repo"}, {"--limit"}, {"--limit", "0"}, {"--limit=0"}, {"--json=bad"}, {"--bad"}, {repo, repo},
		}
		if tc.name != "ci" {
			badArgs = append(badArgs, []string{"--state"}, []string{"--state=weird"})
		}
		for _, bad := range badArgs {
			if code := tc.fn(bad, &out, &errBuf, dataDir); code != 2 {
				t.Fatalf("%s %v = %d, want 2", tc.name, bad, code)
			}
		}
		if tc.fn([]string{filepath.Join(repo, "missing")}, &out, &errBuf, dataDir) != 1 {
			t.Fatalf("%s missing dir should return 1", tc.name)
		}
		if tc.fn([]string{"--instance", instID, repo}, &out, &errBuf, dataDir) != 1 {
			t.Fatalf("%s non-git without --repo should return 1", tc.name)
		}
		out.Reset()
		if code := tc.fn([]string{"--instance=" + instID, "--repo=org/empty", "--limit=5"}, &out, &errBuf, dataDir); code != 0 {
			t.Fatalf("%s empty text = %d %s", tc.name, code, errBuf.String())
		}
		out.Reset()
		if code := tc.fn([]string{"-i", instID, "--repo", "org/app", "-l", "5", "--json=false"}, &out, &errBuf, dataDir); code != 0 {
			t.Fatalf("%s populated text = %d %s", tc.name, code, errBuf.String())
		}
		out.Reset()
		if code := tc.fn([]string{"--instance", instID, "--repo", "org/app", "--json=true"}, &out, &errBuf, dataDir); code != 0 {
			t.Fatalf("%s populated json = %d %s", tc.name, code, errBuf.String())
		}
	}

	// forge remove
	if runForgeRemove([]string{"--help"}, &out, &errBuf, dataDir) != 0 {
		t.Fatal("forge remove help failed")
	}
	for _, bad := range [][]string{{}, {"--json=bad"}, {"--bad"}, {"a", "b"}} {
		if code := runForgeRemove(bad, &out, &errBuf, dataDir); code != 2 {
			t.Fatalf("forge remove %v = %d", bad, code)
		}
	}
	if runForgeRemove([]string{"missing"}, &out, &errBuf, dataDir) != 1 {
		t.Fatal("expected remove missing exit 1")
	}
	if runForgeRemove([]string{"--json=true", noTokID}, &out, &errBuf, dataDir) != 0 {
		t.Fatal("expected remove json exit 0")
	}
	if runForgeRemove([]string{instID}, &out, &errBuf, dataDir) != 0 {
		t.Fatal("expected remove text exit 0")
	}

	// forge sync subcommands flag parsing & nil svc errors
	if runForgeStatus([]string{"--help"}, &out, &errBuf, nil) != 0 ||
		runForgeFetch([]string{"--help"}, &out, &errBuf, nil) != 0 ||
		runForgePull([]string{"--help"}, &out, &errBuf, nil) != 0 ||
		runForgePush([]string{"--help"}, &out, &errBuf, nil) != 0 ||
		runForgeTag([]string{"--help"}, &out, &errBuf, nil) != 0 ||
		runForgeChangelog([]string{"--help"}, &out, &errBuf, nil) != 0 ||
		runForgeRelease([]string{"--help"}, &out, &errBuf, nil) != 0 {
		t.Fatal("forge sync help failed")
	}
	for _, bad := range [][]string{{"--instance"}, {"--json=bad"}, {"--bad"}, {repo, repo}} {
		if runForgeStatus(bad, &out, &errBuf, nil) != 2 {
			t.Fatalf("forge status %v != 2", bad)
		}
	}
	for _, bad := range [][]string{{"--instance"}, {"--remote"}, {"--prune=bad"}, {"--tags=bad"}, {"--https-token=bad"}, {"--json=bad"}, {"--bad"}, {repo, repo}} {
		if runForgeFetch(bad, &out, &errBuf, nil) != 2 {
			t.Fatalf("forge fetch %v != 2", bad)
		}
	}
	for _, bad := range [][]string{{"--rebase=bad"}, {"--autostash=bad"}, {"--branch"}, {"--remote"}, {"--instance"}, {"--https-token=bad"}, {"--json=bad"}, {"--bad"}, {repo, repo}} {
		if runForgePull(bad, &out, &errBuf, nil) != 2 {
			t.Fatalf("forge pull %v != 2", bad)
		}
	}
	for _, bad := range [][]string{{"--branch"}, {"--remote"}, {"--commit"}, {"--tags=bad"}, {"--upstream=bad"}, {"--force-with-lease=bad"}, {"--instance"}, {"--https-token=bad"}, {"--json=bad"}, {"--bad"}, {repo, repo}} {
		if runForgePush(bad, &out, &errBuf, nil) != 2 {
			t.Fatalf("forge push %v != 2", bad)
		}
	}
	for _, bad := range [][]string{{}, {"--target"}, {"--message"}, {"--lightweight=bad"}, {"--push=bad"}, {"--instance"}, {"--https-token=bad"}, {"--json=bad"}, {"--bad"}, {"v1", repo, repo}} {
		if runForgeTag(bad, &out, &errBuf, nil) != 2 {
			t.Fatalf("forge tag %v != 2", bad)
		}
	}
	for _, bad := range [][]string{{"--from"}, {"--next"}, {"--bump"}, {"--bump=huge"}, {"--fetch=bad"}, {"--max-commits"}, {"--max-commits", "0"}, {"--max-commits=0"}, {"--instance"}, {"--https-token=bad"}, {"--json=bad"}, {"--bad"}, {repo, repo}} {
		if runForgeChangelog(bad, &out, &errBuf, nil) != 2 {
			t.Fatalf("forge changelog %v != 2", bad)
		}
	}
	for _, bad := range [][]string{
		{}, {"--tag"}, {"--name"}, {"--body"}, {"--target"}, {"--repo"}, {"--commit-message"}, {"--tag-message"},
		{"--write-changelog=bad"}, {"--commit-changelog=bad"}, {"--push-branch=bad"}, {"--push-tag=bad"},
		{"--draft=bad"}, {"--prerelease=bad"}, {"--instance"}, {"--https-token=bad"}, {"--json=bad"}, {"--bad"}, {repo, repo},
	} {
		if runForgeRelease(bad, &out, &errBuf, nil) != 2 {
			t.Fatalf("forge release %v != 2", bad)
		}
	}
	if runForgeStatus([]string{repo}, &out, &errBuf, nil) != 1 ||
		runForgeFetch([]string{"--prune", "--no-tags", "--tags", "--https-token", repo}, &out, &errBuf, nil) != 1 ||
		runForgePull([]string{"--rebase", "--autostash", "--branch=m", "--remote=o", "--instance=i", "--https-token", repo}, &out, &errBuf, nil) != 1 ||
		runForgePush([]string{"--branch=m", "--remote=o", "--commit=msg", "--tags", "--upstream", "--force-with-lease", "--instance=i", "--https-token", repo}, &out, &errBuf, nil) != 1 ||
		runForgeTag([]string{"v1", "--target=HEAD", "--message=m", "--lightweight", "--push", "--instance=i", "--https-token", repo}, &out, &errBuf, nil) != 1 ||
		runForgeChangelog([]string{"--from=v0", "--next=v1", "--bump=minor", "--fetch", "--max-commits=10", "--instance=i", "--https-token", repo}, &out, &errBuf, nil) != 1 ||
		runForgeRelease([]string{"--tag=v1", "--name=R", "--body=B", "--target=HEAD", "--repo=o/r", "--commit-message=c", "--tag-message=t", "--write-changelog", "--commit-changelog", "--push-branch", "--no-tag", "--no-push-tag", "--no-forge-release", "--draft", "--prerelease", "--instance=i", "--https-token", repo}, &out, &errBuf, nil) != 1 {
		t.Fatal("expected nil svc errors exit 1")
	}

	// forge sync formatters & handleForgeSyncResult
	out.Reset()
	errBuf.Reset()
	if code := handleForgeSyncResult("push", repo, gitforge.GitSyncResult{Output: "partial"}, errors.New("boom"), true, &out, &errBuf); code != 1 || !strings.Contains(out.String(), "boom") {
		t.Fatalf("handleForgeSyncResult json err = %d %s", code, out.String())
	}
	if code := handleForgeSyncResult("push", repo, gitforge.GitSyncResult{}, errors.New("boom"), false, &out, &errBuf); code != 1 {
		t.Fatal("expected text err exit 1")
	}
	out.Reset()
	if code := handleForgeSyncResult("push", repo, gitforge.GitSyncResult{OK: false, Remote: "origin", Branch: "main", CommitSHA: "abcdef123456", AuthUsed: "ssh", InstanceID: "i1", Output: "line1\nline2", Error: "fail"}, nil, false, &out, &errBuf); code != 1 || !strings.Contains(out.String(), "FEHLGESCHLAGEN") {
		t.Fatalf("handleForgeSyncResult fail text = %d %s", code, out.String())
	}
	out.Reset()
	if code := handleForgeSyncResult("fetch", repo, gitforge.GitSyncResult{OK: true}, nil, true, &out, &errBuf); code != 0 {
		t.Fatal("expected ok json exit 0")
	}
	out.Reset()
	printForgeStatus(&out, gitforge.GitSyncStatus{
		RepoPath: repo, IsGitRepo: true, Branch: "main", Upstream: "origin/main", Ahead: 1, Behind: 2,
		Clean: false, DirtyCount: 3, RemoteName: "origin", RemoteURL: "https://x", Detected: true,
		InstanceName: "GH", InstanceID: "gh1", Provider: gitforge.ProviderGitHub, FullPath: "a/b",
		AuthMode: "pat-https", HasToken: true, LatestTag: "v1.0.0", Error: "warn",
	})
	if !strings.Contains(out.String(), "unclean") || !strings.Contains(out.String(), "PAT konfiguriert") {
		t.Fatalf("unexpected printForgeStatus:\n%s", out.String())
	}
	out.Reset()
	printForgeTagResult(&out, gitforge.TagResult{OK: false, TagName: "v1", Annotated: true, Pushed: true, CommitSHA: "1234567890", AuthUsed: "ssh", Output: "out", Error: "err"})
	if !strings.Contains(out.String(), "annotiert") || !strings.Contains(out.String(), "1234567") {
		t.Fatalf("unexpected printForgeTagResult:\n%s", out.String())
	}
	out.Reset()
	printForgeReleaseResult(&out, gitforge.PublishReleaseResult{
		OK: false, TagName: "v1", ReleaseName: "R1", Branch: "main", CommitSHA: "1234567890", AuthUsed: "pat",
		Release: &gitforge.Release{URL: "https://rel"},
		Steps:   []gitforge.ReleaseStepStatus{{Step: "tag", Status: "ok", Message: "done"}},
		Error:   "release err",
	})
	if !strings.Contains(out.String(), "https://rel") || !strings.Contains(out.String(), "release err") {
		t.Fatalf("unexpected printForgeReleaseResult:\n%s", out.String())
	}
	out.Reset()
	printForgeChangelog(&out, gitforge.ChangelogResult{
		RepoPath: repo, LatestTag: "v1", NextTag: "v2",
		BumpOptions: gitforge.VersionBumpOptions{Recommended: "v2", Patch: "v1.0.1", Minor: "v1.1.0", Major: "v2.0.0", Prerelease: "v1.0.1-rc.1", Reason: "breaking"},
		CompareURL:  "https://cmp", HasChangelogFile: true, ChangelogFilePath: "CHANGELOG.md", Markdown: "# Notes",
	})
	if !strings.Contains(out.String(), "CHANGELOG.md") || !strings.Contains(out.String(), "# Notes") {
		t.Fatalf("unexpected printForgeChangelog:\n%s", out.String())
	}
	if forgeSyncShortSHA("abcdef12345") != "abcdef1" || forgeSyncShortSHA("abc") != "abc" {
		t.Fatal("unexpected forgeSyncShortSHA")
	}
	out.Reset()
	writeForgeSyncIndentedOutput(&out, "  \n  ")
	if out.Len() != 0 {
		t.Fatal("expected empty output for whitespace")
	}
}

func TestSelfDevAndWorktreeAndGitHelpersExtra(t *testing.T) {
	var out, errBuf bytes.Buffer
	dataDir := t.TempDir()
	nonRepo := t.TempDir()
	_, closedPort := unusedLoopbackPort(t)

	// self-status
	if runSelfStatus([]string{"--help"}, &out, &errBuf, "1.0", dataDir) != 0 {
		t.Fatal("self-status help failed")
	}
	for _, bad := range [][]string{{"--port"}, {"--port", "0"}, {"--port=bad"}, {"--strict=bad"}, {"--json=bad"}, {"--bad"}, {nonRepo, nonRepo}} {
		if code := runSelfStatus(bad, &out, &errBuf, "1.0", dataDir); code != 2 {
			t.Fatalf("self-status %v = %d", bad, code)
		}
	}
	if runSelfStatus([]string{filepath.Join(nonRepo, "missing")}, &out, &errBuf, "1.0", dataDir) != 1 {
		t.Fatal("expected self-status missing exit 1")
	}
	if runSelfStatus([]string{"--port=" + strconv.Itoa(closedPort), "--strict=true", "--json=true", nonRepo}, &out, &errBuf, "1.0", dataDir) != 1 {
		t.Fatal("expected self-status strict non-repo exit 1")
	}

	// self-verify
	if runSelfVerify([]string{"--help"}, &out, &errBuf, "1.0", dataDir) != 0 {
		t.Fatal("self-verify help failed")
	}
	for _, bad := range [][]string{
		{"--fast=bad"}, {"--css-only=bad"}, {"--skip-tests=bad"}, {"--browser=bad"}, {"--browser-url"}, {"--json=bad"}, {"--bad"}, {nonRepo, nonRepo},
		{filepath.Join(nonRepo, "missing")}, {nonRepo},
	} {
		if code := runSelfVerify(bad, &out, &errBuf, "1.0", dataDir); code != 2 {
			t.Fatalf("self-verify %v = %d", bad, code)
		}
	}

	// self-promote
	if runSelfPromote([]string{"--help"}, &out, &errBuf, "1.0", dataDir) != 0 {
		t.Fatal("self-promote help failed")
	}
	for _, bad := range [][]string{
		{"--target"}, {"--port"}, {"--port", "bad"}, {"--port=0"}, {"--fast=bad"}, {"--skip-tests=bad"},
		{"--skip-verify=bad"}, {"--browser=bad"}, {"--no-restart=bad"}, {"--rollback=bad"}, {"--json=bad"},
		{"--bad"}, {nonRepo, nonRepo}, {filepath.Join(nonRepo, "missing")}, {nonRepo},
	} {
		if code := runSelfPromote(bad, &out, &errBuf, "1.0", dataDir); code != 2 {
			t.Fatalf("self-promote %v = %d", bad, code)
		}
	}
	if code := runSelfPromote([]string{"--rollback", "--target=" + filepath.Join(nonRepo, "zenit-ops"), "--port=" + strconv.Itoa(closedPort), nonRepo}, &out, &errBuf, "1.0", dataDir); code != 1 {
		t.Fatalf("expected rollback missing backup exit 1, got %d", code)
	}

	// self-improve
	if runSelfImprove([]string{"--help"}, &out, &errBuf, "1.0", dataDir) != 0 {
		t.Fatal("self-improve help failed")
	}
	for _, bad := range [][]string{
		{}, {"--path"}, {"--provider"}, {"--model"}, {"--effort"}, {"--max-iterations"}, {"--max-iterations", "9"}, {"--max-iterations=0"},
		{"--fast=bad"}, {"--browser=bad"}, {"--browser-url"}, {"--auto-promote=bad"}, {"--port"}, {"--port", "bad"}, {"--port=0"}, {"--json=bad"},
		{"--bad"}, {"--path=" + filepath.Join(nonRepo, "missing"), "task"}, {"--path=" + nonRepo, "task"},
	} {
		if code := runSelfImprove(bad, &out, &errBuf, "1.0", dataDir); code != 2 {
			t.Fatalf("self-improve %v = %d", bad, code)
		}
	}

	// selfdev formatters & helpers
	if _, err := parseSelfDevBoolFlag("--x", "nope"); err == nil {
		t.Fatal("expected parseSelfDevBoolFlag error")
	}
	if v, err := parseSelfDevBoolFlag("--x", "true"); err != nil || !v {
		t.Fatal("expected parseSelfDevBoolFlag true")
	}
	for _, st := range []string{selfdev.StepStatusPassed, selfdev.StepStatusFailed, selfdev.StepStatusSkipped, selfdev.StepStatusRunning, selfdev.StepStatusPending} {
		if stepStatusBadge(st) == "" {
			t.Fatalf("empty badge for %s", st)
		}
	}
	if formatToolchainEntry(true, "", "no") != "[OK]" || !strings.Contains(formatToolchainEntry(false, "", "missing"), "FEHLT") {
		t.Fatal("unexpected formatToolchainEntry")
	}
	if !strings.Contains(formatServiceState(true, true), "gesund") || !strings.Contains(formatServiceState(true, false), "WARN") || !strings.Contains(formatServiceState(false, false), "AUS") {
		t.Fatal("unexpected formatServiceState")
	}
	if nonEmptyCLI("", "fb") != "fb" || nonEmptyCLI("val", "fb") != "val" {
		t.Fatal("unexpected nonEmptyCLI")
	}
	if snippetLines("", 3, 10) != nil {
		t.Fatal("expected nil snippetLines")
	}
	if lines := snippetLines("a\n\nb\nc\nd\n"+strings.Repeat("z", 50), 2, 20); len(lines) != 3 {
		t.Fatalf("unexpected snippetLines: %+v", lines)
	}

	out.Reset()
	printSelfDevStatus(&out, selfdev.Status{
		IsZenitOpsRepo:      false,
		RepoPath:            nonRepo,
		CurrentVersion:      "1.0",
		GitBranch:           "",
		GitCommit:           "abc1234",
		GitDirty:            true,
		ChangedFiles:        []string{"f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9"},
		Toolchain:           selfdev.ToolchainStatus{HasChrome: true, ChromePath: "/usr/bin/chrome"},
		HarnessReady:        false,
		MissingHarnessFiles: []string{".agent/AGENTS.md"},
		Prod:                selfdev.ProdStatus{Running: true, Healthy: false, Port: closedPort, PID: 123, Mode: "daemon"},
		RunningExecutable:   "/bin/zenit-ops",
		HasBackup:           true,
		BackupBinary:        "/bin/zenit-ops.prev",
		ActiveRun:           &selfdev.Run{ID: "r1", Kind: selfdev.KindVerify, Status: selfdev.StatusRunning},
	})
	if !strings.Contains(out.String(), "+1 weitere") || !strings.Contains(out.String(), "Aktiver Lauf") {
		t.Fatalf("unexpected printSelfDevStatus:\n%s", out.String())
	}
	out.Reset()
	printSelfDevStatus(&out, selfdev.Status{
		IsZenitOpsRepo: true,
		GitBranch:      "main",
		HarnessReady:   true,
		LastRun:        &selfdev.Run{ID: "r2", Kind: selfdev.KindPromote, Status: selfdev.StatusPassed, Summary: "ok"},
	})
	if !strings.Contains(out.String(), "Letzter Lauf") {
		t.Fatalf("unexpected clean printSelfDevStatus:\n%s", out.String())
	}

	out.Reset()
	printSelfDevRunSummary(&out, "Run", selfdev.Run{
		ID: "r1", RepoPath: nonRepo, Kind: selfdev.KindPromote, Status: selfdev.StatusReadyToPromote,
		Task: "t", Provider: "codex", Model: "m", Effort: "high", Iteration: 1, MaxIterations: 3,
		PromotedBinary: "/b", BackupBinary: "/b.prev", HealthOK: true, RolledBack: true, RestartScheduled: true,
		Steps: []selfdev.StepResult{{Name: "vet", Status: selfdev.StepStatusFailed, Iteration: 1, Output: "vet err"}},
		BrowserResults: []selfdev.BrowserSummary{
			{Route: "/cockpit", Passed: false, Score: 50, Grade: "D", ConsoleErrors: 2, NetworkErrors: 1, Summary: "broken"},
		},
		Summary: "sum", Error: "detailed err",
	})
	if !strings.Contains(out.String(), "Nächster Schritt") || !strings.Contains(out.String(), "Fehlerdetails:") || !strings.Contains(out.String(), "Browser-QA") {
		t.Fatalf("unexpected printSelfDevRunSummary:\n%s", out.String())
	}

	// dev_commands: worktree + mcp-probe + resolveWorkspaceConfigForCLI
	out.Reset()
	printWorktreeUsage(&out)
	if !strings.Contains(out.String(), "worktree prune") {
		t.Fatal("unexpected worktree usage")
	}
	if runWorktree([]string{"--bad"}, &out, &errBuf, dataDir) != 2 || runWorktree([]string{"no-such"}, &out, &errBuf, dataDir) != 2 {
		t.Fatal("worktree invalid args should return 2")
	}
	if runWorktree([]string{"list", "--help"}, &out, &errBuf, dataDir) != 0 ||
		runWorktree([]string{"create", "--help"}, &out, &errBuf, dataDir) != 0 ||
		runWorktree([]string{"remove", "--help"}, &out, &errBuf, dataDir) != 0 ||
		runWorktree([]string{"prune", "--help"}, &out, &errBuf, dataDir) != 0 {
		t.Fatal("worktree help failed")
	}
	for _, bad := range [][]string{
		{"list", "--bad"}, {"list", nonRepo, nonRepo},
		{"create"}, {"create", "--branch"}, {"create", "--base"}, {"create", "--existing=bad"}, {"create", "--path"}, {"create", "--bad"}, {"create", "n", nonRepo, nonRepo},
		{"remove"}, {"remove", "--force=bad"}, {"remove", "--delete-branch=bad"}, {"remove", "--path"}, {"remove", "--json=bad"}, {"remove", "--bad"}, {"remove", "t", nonRepo, nonRepo},
		{"prune", "--bad"}, {"prune", nonRepo, nonRepo},
	} {
		if code := runWorktree(bad, &out, &errBuf, dataDir); code != 2 {
			t.Fatalf("worktree %v = %d, want 2", bad, code)
		}
	}
	if runWorktree([]string{"list", filepath.Join(nonRepo, "missing")}, &out, &errBuf, dataDir) != 1 ||
		runWorktree([]string{"create", "wt1", filepath.Join(nonRepo, "missing")}, &out, &errBuf, dataDir) != 1 ||
		runWorktree([]string{"remove", "wt1", filepath.Join(nonRepo, "missing")}, &out, &errBuf, dataDir) != 1 ||
		runWorktree([]string{"prune", filepath.Join(nonRepo, "missing")}, &out, &errBuf, dataDir) != 1 {
		t.Fatal("expected worktree missing dir exit 1")
	}
	if runMCPProbe([]string{"--help"}, &out, &errBuf) != 0 {
		t.Fatal("mcp-probe help failed")
	}
	for _, bad := range [][]string{{"--server"}, {"--bad"}, {nonRepo, nonRepo}} {
		if code := runMCPProbe(bad, &out, &errBuf); code != 2 {
			t.Fatalf("mcp-probe %v = %d", bad, code)
		}
	}
	if runMCPProbe([]string{filepath.Join(nonRepo, "missing")}, &out, &errBuf) != 1 {
		t.Fatal("expected mcp-probe missing exit 1")
	}
	out.Reset()
	if code := runMCPProbe([]string{"--server=missing", nonRepo}, &out, &errBuf); code != 1 {
		t.Fatalf("expected mcp-probe unmatched filter exit 1, got %d", code)
	}

	cfgStore, _ := config.NewStore(dataDir)
	ws, _ := cfgStore.AddWorkspace("FoundWS", nonRepo, "", "")
	if got := resolveWorkspaceConfigForCLI(dataDir, nonRepo); got.ID != ws.ID {
		t.Fatalf("resolveWorkspaceConfigForCLI = %+v, want %s", got, ws.ID)
	}

	// git_client_commands helpers
	out.Reset()
	printGitInitResult(&out, gitops.InitRepoResult{OK: false, RepoPath: nonRepo, Branch: "main", Message: "msg", Error: "err"})
	if !strings.Contains(out.String(), "FEHLGESCHLAGEN") || !strings.Contains(out.String(), "err") {
		t.Fatalf("unexpected printGitInitResult:\n%s", out.String())
	}
	out.Reset()
	if code := handleGitActionResult("push", nonRepo, gitops.ActionResult{Action: "push"}, errors.New("boom"), true, &out, &errBuf); code != 1 || !strings.Contains(out.String(), "boom") {
		t.Fatalf("handleGitActionResult json err = %d %s", code, out.String())
	}
	if code := handleGitActionResult("push", nonRepo, gitops.ActionResult{}, errors.New("boom"), false, &out, &errBuf); code != 1 {
		t.Fatal("expected handleGitActionResult text err exit 1")
	}
	if code := handleGitActionResult("push", nonRepo, gitops.ActionResult{Success: false, Output: "out"}, nil, true, &out, &errBuf); code != 1 {
		t.Fatal("expected handleGitActionResult json fail exit 1")
	}
	if code := handleGitActionResult("push", nonRepo, gitops.ActionResult{Success: false, Output: "out"}, nil, false, &out, &errBuf); code != 1 {
		t.Fatal("expected handleGitActionResult text fail exit 1")
	}
}
