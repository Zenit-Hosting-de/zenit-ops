package doctor

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
)

func findCheck(t *testing.T, rep Report, id string) Check {
	t.Helper()
	for _, c := range rep.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("check %q not found in report (%d checks)", id, len(rep.Checks))
	return Check{}
}

func TestDoctorHealthyWithSingleAICLIAndReachableDaemon(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	layerDir := filepath.Join(t.TempDir(), "frontend")
	if err := os.MkdirAll(layerDir, 0o755); err != nil {
		t.Fatalf("mkdir layerDir: %v", err)
	}

	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := store.AddWorkspace("Demo", wsDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: wsDir},
		{ID: "frontend", Name: "Frontend", Role: "frontend", Path: layerDir},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	// Spin up a local health endpoint and record current PID as running daemon metadata
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse server url: %v", err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("parse server port: %v", err)
	}
	if err := daemon.WriteDaemonPID(dataDir, os.Getpid(), u.Hostname(), port); err != nil {
		t.Fatalf("WriteDaemonPID: %v", err)
	}

	present := map[string]string{
		"git":           "/usr/bin/git",
		"go":            "/usr/bin/go",
		"node":          "/usr/bin/node",
		"npm":           "/usr/bin/npm",
		"docker":        "/usr/bin/docker",
		"google-chrome": "/usr/bin/google-chrome",
		"claude":        "/usr/local/bin/claude",
		"gh":            "/usr/bin/gh",
	}

	rep := RunWithOptions(context.Background(), Options{
		DataDir: dataDir,
		Store:   store,
		LookPath: func(bin string) (string, error) {
			if p, ok := present[bin]; ok {
				return p, nil
			}
			return "", errors.New("not found")
		},
		RunCmd: func(ctx context.Context, name string, args ...string) (string, error) {
			if strings.HasSuffix(name, "gh") && len(args) >= 2 && args[0] == "auth" && args[1] == "status" {
				return "Logged in to github.com", nil
			}
			return filepath.Base(name) + " version 1.2.3", nil
		},
	})

	if !rep.OK {
		t.Fatalf("expected OK=true when git, >=1 AI CLI, daemon, and workspaces are valid; got summary=%+v checks=%+v", rep.Summary, rep.Checks)
	}
	if rep.Summary.Fail != 0 {
		t.Fatalf("expected 0 fails, got %d", rep.Summary.Fail)
	}
	if rep.CheckedAt.IsZero() {
		t.Fatal("expected non-zero CheckedAt timestamp")
	}

	gitChk := findCheck(t, rep, "toolchain-git")
	if gitChk.Status != StatusPass || gitChk.Version != "git version 1.2.3" {
		t.Fatalf("unexpected git check: %+v", gitChk)
	}
	claudeChk := findCheck(t, rep, "ai-claude")
	if claudeChk.Status != StatusPass {
		t.Fatalf("expected ai-claude pass, got %+v", claudeChk)
	}
	codexChk := findCheck(t, rep, "ai-codex")
	if codexChk.Status != StatusWarn {
		t.Fatalf("expected missing codex to be warn when claude is present, got %+v", codexChk)
	}
	ghChk := findCheck(t, rep, "forge-gh")
	if ghChk.Status != StatusPass || !strings.Contains(ghChk.Detail, "authentifiziert") {
		t.Fatalf("expected authenticated gh pass, got %+v", ghChk)
	}
	daemonChk := findCheck(t, rep, "daemon-status")
	if daemonChk.Status != StatusPass || !strings.Contains(daemonChk.Detail, "erreichbar") {
		t.Fatalf("expected reachable daemon pass, got %+v", daemonChk)
	}
	wsChk := findCheck(t, rep, "workspace-"+ws.ID)
	if wsChk.Status != StatusPass || !strings.Contains(wsChk.Detail, "2 Layer OK") {
		t.Fatalf("expected workspace pass, got %+v", wsChk)
	}
}

func TestDoctorFailuresMissingGitNoAICLIUnauthGHAndMissingWorkspacePaths(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	layerDir := filepath.Join(t.TempDir(), "missing-spoke")
	if err := os.MkdirAll(layerDir, 0o755); err != nil {
		t.Fatalf("mkdir layerDir: %v", err)
	}

	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := store.AddWorkspace("Broken Solution", wsDir, "Solutions", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: wsDir},
		{ID: "spoke", Name: "Missing Spoke", Role: "service", Path: layerDir},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}
	// Remove spoke directory after registration so doctor flags the broken path!
	if err := os.RemoveAll(layerDir); err != nil {
		t.Fatalf("remove layerDir: %v", err)
	}

	rep := RunWithOptions(context.Background(), Options{
		DataDir: dataDir,
		Store:   store,
		LookPath: func(bin string) (string, error) {
			if bin == "gh" {
				return "/usr/bin/gh", nil
			}
			return "", errors.New("not found")
		},
		RunCmd: func(ctx context.Context, name string, args ...string) (string, error) {
			if len(args) >= 2 && args[0] == "auth" && args[1] == "status" {
				return "not logged in", errors.New("exit status 1")
			}
			return "gh version 2.60.0", nil
		},
		CheckHTTP: func(ctx context.Context, url string) error {
			return errors.New("connection refused")
		},
	})

	if rep.OK {
		t.Fatalf("expected OK=false when git, all AI CLIs, and layer path are missing")
	}
	if rep.Summary.Fail < 3 {
		t.Fatalf("expected at least 3 failures (git, ai-cli, missing layer), got %+v", rep.Summary)
	}

	if chk := findCheck(t, rep, "toolchain-git"); chk.Status != StatusFail || chk.FixHint == "" {
		t.Fatalf("expected git fail with fixHint, got %+v", chk)
	}
	if chk := findCheck(t, rep, "ai-cli-availability"); chk.Status != StatusFail || !strings.Contains(chk.FixHint, "Keine AI-CLI") {
		t.Fatalf("expected ai-cli-availability fail, got %+v", chk)
	}
	if chk := findCheck(t, rep, "forge-gh"); chk.Status != StatusWarn || !strings.Contains(chk.FixHint, "gh auth login") {
		t.Fatalf("expected unauthenticated gh warn with login hint, got %+v", chk)
	}
	if chk := findCheck(t, rep, "daemon-status"); chk.Status != StatusWarn {
		t.Fatalf("expected stopped daemon warn, got %+v", chk)
	}
	layerChk := findCheck(t, rep, "workspace-"+ws.ID+"-layer-spoke")
	if layerChk.Status != StatusFail || layerChk.FixHint == "" {
		t.Fatalf("expected missing layer fail with fixHint, got %+v", layerChk)
	}
}

func TestDoctorRunDefaultSignature(t *testing.T) {
	dataDir := t.TempDir()
	rep := Run(context.Background(), dataDir, nil)
	if len(rep.Checks) == 0 {
		t.Fatal("expected checks from doctor.Run")
	}
	if rep.Summary.Pass+rep.Summary.Warn+rep.Summary.Fail != len(rep.Checks) {
		t.Fatalf("summary counts %+v do not sum to len(checks)=%d", rep.Summary, len(rep.Checks))
	}
}
