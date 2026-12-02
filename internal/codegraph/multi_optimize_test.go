package codegraph

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func createMiniServiceRepo(t *testing.T, dir, modName string) string {
	t.Helper()
	files := map[string]string{
		"go.mod": "module " + modName + "\n\ngo 1.24.0\n",
		"internal/service/handler.go": `package service

import "net/http"

type Handler struct{}

func NewHandler() *Handler { return &Handler{} }

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", h.health)
}

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {}
`,
		"cmd/app/main.go": `package main

import (
	"net/http"
	"` + modName + `/internal/service"
)

func main() {
	mux := http.NewServeMux()
	service.NewHandler().Register(mux)
}
`,
		".env":          "SECRET_VALUE=keep-intact\n",
		".access_token": "protected-token-do-not-modify\n",
	}

	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
	// Create .git/hooks so --hook / InstallGitHook can be tested end-to-end
	if err := os.MkdirAll(filepath.Join(dir, ".git", "hooks"), 0o755); err != nil {
		t.Fatalf("mkdir .git/hooks: %v", err)
	}
	return dir
}

func TestAuditWorkspace_SingleRepoRootFallback(t *testing.T) {
	repo := createFixtureRepo(t)
	ws := config.Workspace{
		ID:   "ws-single",
		Name: "Single Repo",
		Path: repo,
	}

	report := AuditWorkspace(ws)
	if report.WorkspaceID != "ws-single" || report.WorkspaceName != "Single Repo" {
		t.Fatalf("unexpected workspace metadata: %+v", report)
	}
	if report.TotalRepos != 1 {
		t.Fatalf("expected TotalRepos=1, got %d", report.TotalRepos)
	}
	if len(report.Layers) != 1 {
		t.Fatalf("expected 1 layer entry, got %d", len(report.Layers))
	}
	if report.Layers[0].LayerID != "root" || report.Layers[0].LayerName != "Single Repo" {
		t.Fatalf("expected root fallback entry, got %+v", report.Layers[0])
	}
	if report.AverageScore != 0 || report.Grade != "D" || report.ReadyRepos != 0 {
		t.Fatalf("expected fresh repo score 0 / grade D / 0 ready, got score=%d grade=%s ready=%d",
			report.AverageScore, report.Grade, report.ReadyRepos)
	}
}

func TestAuditWorkspace_MultiRepoDedupAndOrder(t *testing.T) {
	base := t.TempDir()
	apiDir := createMiniServiceRepo(t, filepath.Join(base, "api"), "example.com/api")
	webDir := createMiniServiceRepo(t, filepath.Join(base, "web"), "example.com/web")
	workerDir := createMiniServiceRepo(t, filepath.Join(base, "worker"), "example.com/worker")

	// Pre-optimize only apiDir so we have mixed scores (1 ready, 2 unready)
	if _, err := OptimizeRepo("ws-multi", "api", apiDir, OptimizeOptions{InstallGitHook: true, RebuildGraph: true}); err != nil {
		t.Fatalf("pre-optimize apiDir: %v", err)
	}

	ws := config.Workspace{
		ID:   "ws-multi",
		Name: "Zenit Platform",
		Path: base,
		Layers: []config.LayerConfig{
			{ID: "api", Name: "Backend API", Role: "backend", Path: "api"},             // relative path
			{ID: "api-dup", Name: "API Duplicate", Role: "worker", Path: apiDir},     // duplicate absolute path -> must be deduplicated
			{ID: "web", Name: "Web Frontend", Role: "frontend", Path: "./web"},       // relative ./ path
			{ID: "worker", Name: "Async Worker", Role: "worker", Path: workerDir},    // absolute path
		},
	}

	report := AuditWorkspace(ws)
	if report.TotalRepos != 3 {
		t.Fatalf("expected TotalRepos=3 after deduplication, got %d", report.TotalRepos)
	}
	if len(report.Layers) != 3 {
		t.Fatalf("expected 3 layer entries, got %d", len(report.Layers))
	}

	// Deterministic ordering must match first-seen layer order
	wantOrder := []struct {
		id   string
		name string
		role string
		path string
	}{
		{"api", "Backend API", "backend", apiDir},
		{"web", "Web Frontend", "frontend", webDir},
		{"worker", "Async Worker", "worker", workerDir},
	}
	for i, want := range wantOrder {
		got := report.Layers[i]
		if got.LayerID != want.id || got.LayerName != want.name || got.Role != want.role || got.RepoPath != want.path {
			t.Fatalf("layer[%d] mismatch: got %+v, want %+v", i, got, want)
		}
	}

	if report.ReadyRepos != 1 {
		t.Fatalf("expected ReadyRepos=1 (only api optimized), got %d", report.ReadyRepos)
	}
	// api=100, web=0, worker=0 => avg ~33 => grade D
	if report.AverageScore != 33 || report.Grade != "D" {
		t.Fatalf("expected AverageScore=33 Grade=D, got score=%d grade=%s", report.AverageScore, report.Grade)
	}

	// Verify JSON contract keys match frontend/src/app/core/models.ts
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal WorkspaceAuditReport: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal WorkspaceAuditReport: %v", err)
	}
	for _, key := range []string{"workspaceId", "workspaceName", "averageScore", "grade", "totalRepos", "readyRepos", "layers"} {
		if _, ok := payload[key]; !ok {
			t.Fatalf("missing expected JSON field %q in %s", key, string(raw))
		}
	}
}

func TestWorkspaceGradeForScore(t *testing.T) {
	cases := []struct {
		score int
		want  string
	}{
		{100, "A"},
		{85, "A"},
		{84, "B"},
		{70, "B"},
		{69, "C"},
		{50, "C"},
		{49, "D"},
		{0, "D"},
	}
	for _, tc := range cases {
		if got := workspaceGradeForScore(tc.score); got != tc.want {
			t.Fatalf("workspaceGradeForScore(%d) = %q, want %q", tc.score, got, tc.want)
		}
	}
}

func TestOptimizeWorkspace_ParallelDedupAndProtectedPaths(t *testing.T) {
	base := t.TempDir()
	repoA := createMiniServiceRepo(t, filepath.Join(base, "service-a"), "example.com/service-a")
	repoB := createMiniServiceRepo(t, filepath.Join(base, "service-b"), "example.com/service-b")
	repoC := createMiniServiceRepo(t, filepath.Join(base, "service-c"), "example.com/service-c")

	ws := config.Workspace{
		ID:   "ws-opt",
		Name: "Multi Solution",
		Path: base,
		Layers: []config.LayerConfig{
			{ID: "svc-a", Name: "Service A", Role: "backend", Path: "service-a"},
			{ID: "svc-a-alias", Name: "Service A Alias", Role: "worker", Path: repoA}, // duplicate path
			{ID: "svc-b", Name: "Service B", Role: "backend", Path: "service-b"},
			{ID: "svc-c", Name: "Service C", Role: "infra", Path: repoC},
		},
	}

	report, err := OptimizeWorkspace(ws, OptimizeOptions{
		InstallGitHook: true,
		RebuildGraph:   true,
	})
	if err != nil {
		t.Fatalf("OptimizeWorkspace failed: %v", err)
	}

	if report.WorkspaceID != "ws-opt" || report.WorkspaceName != "Multi Solution" {
		t.Fatalf("unexpected workspace metadata: %+v", report)
	}
	if report.AverageScoreBefore != 0 {
		t.Fatalf("expected AverageScoreBefore=0, got %d", report.AverageScoreBefore)
	}
	if report.AverageScoreAfter != 100 || report.GradeAfter != "A" {
		t.Fatalf("expected AverageScoreAfter=100 GradeAfter=A, got score=%d grade=%s",
			report.AverageScoreAfter, report.GradeAfter)
	}
	if len(report.Results) != 3 {
		t.Fatalf("expected 3 deduplicated results, got %d", len(report.Results))
	}
	// Deterministic result order must match repoA, repoB, repoC
	if report.Results[0].RepoPath != repoA || report.Results[1].RepoPath != repoB || report.Results[2].RepoPath != repoC {
		t.Fatalf("results order not deterministic: %+v", []string{
			report.Results[0].RepoPath, report.Results[1].RepoPath, report.Results[2].RepoPath,
		})
	}
	if report.TotalCreated == 0 {
		t.Fatalf("expected TotalCreated > 0")
	}
	if report.TotalNodes == 0 || report.TotalEdges == 0 {
		t.Fatalf("expected graph stats aggregated (nodes=%d edges=%d)", report.TotalNodes, report.TotalEdges)
	}
	if !strings.Contains(report.Message, "Multi-Repo-Optimierung") || !strings.Contains(report.Message, "100/100") {
		t.Fatalf("expected crisp German message, got %q", report.Message)
	}

	// Verify .env and .access_token were never modified in any repo
	for _, repo := range []string{repoA, repoB, repoC} {
		rawEnv, err := os.ReadFile(filepath.Join(repo, ".env"))
		if err != nil || string(rawEnv) != "SECRET_VALUE=keep-intact\n" {
			t.Fatalf(".env altered in %s: %q (err=%v)", repo, string(rawEnv), err)
		}
		rawToken, err := os.ReadFile(filepath.Join(repo, ".access_token"))
		if err != nil || string(rawToken) != "protected-token-do-not-modify\n" {
			t.Fatalf(".access_token altered in %s: %q (err=%v)", repo, string(rawToken), err)
		}
	}

	// Verify JSON contract keys
	rawJSON, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal WorkspaceOptimizeReport: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(rawJSON, &payload); err != nil {
		t.Fatalf("unmarshal WorkspaceOptimizeReport: %v", err)
	}
	for _, key := range []string{
		"workspaceId", "workspaceName", "averageScoreBefore", "averageScoreAfter",
		"gradeAfter", "totalCreated", "totalUpdated", "totalNodes", "totalEdges", "results", "message",
	} {
		if _, ok := payload[key]; !ok {
			t.Fatalf("missing expected JSON field %q in %s", key, string(rawJSON))
		}
	}

	// Second idempotent pass with RebuildGraph=false should create 0 files
	second, err := OptimizeWorkspace(ws, OptimizeOptions{
		InstallGitHook: true,
		RebuildGraph:   false,
	})
	if err != nil {
		t.Fatalf("second OptimizeWorkspace failed: %v", err)
	}
	if second.TotalCreated != 0 || second.TotalUpdated != 0 {
		t.Fatalf("expected idempotent second run (0 created/updated), got created=%d updated=%d",
			second.TotalCreated, second.TotalUpdated)
	}
	if second.AverageScoreBefore != 100 || second.AverageScoreAfter != 100 {
		t.Fatalf("expected 100 -> 100 on second run, got %d -> %d",
			second.AverageScoreBefore, second.AverageScoreAfter)
	}
}

func TestOptimizeWorkspace_PartialFailureAndHomeExpansion(t *testing.T) {
	base := t.TempDir()
	validRepo := createMiniServiceRepo(t, filepath.Join(base, "good"), "example.com/good")
	missingRepo := filepath.Join(base, "does-not-exist")

	ws := config.Workspace{
		ID:   "ws-partial",
		Name: "Partial",
		Path: base,
		Layers: []config.LayerConfig{
			{ID: "good", Name: "Good", Path: validRepo},
			{ID: "bad", Name: "Bad", Path: missingRepo},
		},
	}

	report, err := OptimizeWorkspace(ws, OptimizeOptions{InstallGitHook: false, RebuildGraph: true})
	if err == nil {
		t.Fatalf("expected error for missing layer repository")
	}
	if len(report.Results) != 1 || report.Results[0].RepoPath != validRepo {
		t.Fatalf("expected valid repo to still be optimized, got %+v", report.Results)
	}
	if !strings.Contains(report.Message, "teilweise") {
		t.Fatalf("expected partial German message, got %q", report.Message)
	}

	// Verify ~/ expansion resolves against UserHomeDir
	if home, hErr := os.UserHomeDir(); hErr == nil && home != "" {
		got := expandHomePath("~/projects/demo")
		want := filepath.Join(home, "projects/demo")
		if got != want {
			t.Fatalf("expandHomePath = %q, want %q", got, want)
		}
	}
}

func TestOptimizeWorkspace_SmartSiblingLayerResolution(t *testing.T) {
	hosting := t.TempDir()
	backendDir := createMiniServiceRepo(t, filepath.Join(hosting, "zenit-backend"), "example.com/zenit-backend")
	frontendDir := createMiniServiceRepo(t, filepath.Join(hosting, "frontend"), "example.com/frontend")
	daemonDir := createMiniServiceRepo(t, filepath.Join(hosting, "zenitdaemon"), "example.com/zenitdaemon")
	uiDir := createMiniServiceRepo(t, filepath.Join(hosting, "zenit-ui"), "example.com/zenit-ui")

	ws := config.Workspace{
		ID:   "ws-zenit-hosting",
		Name: "Zenit Hosting",
		Path: backendDir,
		Layers: []config.LayerConfig{
			{ID: "backend", Name: "Zenit Backend", Role: "backend", Path: "."},
			{ID: "frontend", Name: "Zenit Frontend", Role: "frontend", Path: "../zenit-frontend"},
			{ID: "daemon", Name: "Zenit Daemon", Role: "daemon", Path: "../zenit-daemon"},
			{ID: "zenit-ui", Name: "zenit-ui", Role: "ui-lib", Path: "../zenit-ui"},
		},
	}

	report, err := OptimizeWorkspace(ws, OptimizeOptions{InstallGitHook: false, RebuildGraph: true})
	if err != nil {
		t.Fatalf("OptimizeWorkspace should auto-resolve sibling repos, got err: %v", err)
	}
	if len(report.Results) != 4 {
		t.Fatalf("expected all 4 repos optimized, got %d", len(report.Results))
	}
	wantPaths := []string{backendDir, frontendDir, daemonDir, uiDir}
	for i, want := range wantPaths {
		if report.Results[i].RepoPath != want {
			t.Fatalf("result[%d].RepoPath = %q, want %q", i, report.Results[i].RepoPath, want)
		}
	}
}

