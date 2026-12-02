package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/mcp"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/quality"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/worktree"
)

func TestWave2_UnifiedLocalWorkspaceIDs(t *testing.T) {
	dataDir := t.TempDir()
	baseTmp := t.TempDir()

	cases := []struct {
		dirName string
		wantID  string
	}{
		{"SampleRepo", "local-SampleRepo"},
		{"zenit.ops", "local-zenit.ops"},
		{"My App!", "local-My-App"},
	}

	for _, tc := range cases {
		repoDir := filepath.Join(baseTmp, tc.dirName)
		if err := os.MkdirAll(repoDir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", tc.dirName, err)
		}

		wsID, wsName := resolveWorkspaceIdentity(dataDir, repoDir)
		if wsID != tc.wantID {
			t.Fatalf("resolveWorkspaceIdentity(%q) wsID = %q, want %q", repoDir, wsID, tc.wantID)
		}
		if wsName != tc.dirName {
			t.Fatalf("resolveWorkspaceIdentity(%q) wsName = %q, want %q", repoDir, wsName, tc.dirName)
		}

		// Verify 100% parity with internal/mcp/server.go for unregistered repos.
		srv, err := mcp.NewServer(mcp.Options{
			DataDir:       dataDir,
			WorkspacePath: repoDir,
			Version:       "1.5.0",
		})
		if err != nil {
			t.Fatalf("mcp.NewServer(%s): %v", tc.dirName, err)
		}
		if srv.WorkspaceID() != wsID {
			t.Fatalf("CLI/MCP workspace ID drift for %q: CLI=%q MCP=%q", tc.dirName, wsID, srv.WorkspaceID())
		}
	}

	// Verify standalone handoff stores record under the unified "local-" ID shared with MCP.
	sampleRepo := filepath.Join(baseTmp, "SampleRepo")
	if err := os.WriteFile(filepath.Join(sampleRepo, "go.mod"), []byte("module example.com/sample\n\ngo 1.24.0\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{"handoff", sampleRepo, "--title", "Shared CLI+MCP Handoff"}, &stdout, &stderr, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("handoff failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}
	hStore, err := handoff.NewStore(dataDir)
	if err != nil {
		t.Fatalf("handoff.NewStore: %v", err)
	}
	rec, ok := hStore.Latest("local-SampleRepo")
	if !ok || rec.Title != "Shared CLI+MCP Handoff" {
		t.Fatalf("expected handoff stored under local-SampleRepo, got ok=%v rec=%+v", ok, rec)
	}
}

func TestWave2_HomePathExpansionInMCP(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		t.Skip("UserHomeDir unavailable")
	}

	if got := expandHomePath("~"); got != home {
		t.Fatalf("expandHomePath(~) = %q, want %q", got, home)
	}
	wantSub := filepath.Join(home, "zenit-test-proj")
	if got := expandHomePath("~/zenit-test-proj"); got != wantSub {
		t.Fatalf("expandHomePath(~/zenit-test-proj) = %q, want %q", got, wantSub)
	}

	// mcp-config expands ~ cleanly
	var cfgOut, cfgErr bytes.Buffer
	handled, code := Run([]string{"mcp-config", "~/zenit-test-proj", "--client", "cursor"}, &cfgOut, &cfgErr, "1.5.0", t.TempDir())
	if !handled || code != 0 {
		t.Fatalf("mcp-config failed: handled=%v code=%d stderr=%q", handled, code, cfgErr.String())
	}
	if !strings.Contains(cfgOut.String(), wantSub) {
		t.Fatalf("expected expanded home path %q in mcp-config output, got:\n%s", wantSub, cfgOut.String())
	}
	if strings.Contains(cfgOut.String(), "~/zenit-test-proj") {
		t.Fatalf("unexpanded ~ remained in mcp-config output:\n%s", cfgOut.String())
	}

	// runMCP expands ~ cleanly and exits 0 on empty stdin EOF
	var mcpOut, mcpErr bytes.Buffer
	if code := runMCP([]string{"--workspace", "~/zenit-test-proj"}, strings.NewReader(""), &mcpOut, &mcpErr, "1.5.0", t.TempDir()); code != 0 {
		t.Fatalf("runMCP with ~/ path failed: code=%d stderr=%q", code, mcpErr.String())
	}
}

func TestWave2_ForgeAddTokenEnv(t *testing.T) {
	const rawToken = "glpat-env-secret-token-abcdef1234567890"
	t.Setenv("ZENIT_TEST_GITLAB_PAT", rawToken)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("PRIVATE-TOKEN"); got != rawToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"401 Unauthorized"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v4/user":
			_, _ = w.Write([]byte(`{"id":1,"username":"ci-bot","name":"CI Bot"}`))
		case "/api/v4/version":
			_, _ = w.Write([]byte(`{"version":"17.7.0"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dataDir := t.TempDir()

	// 1. forge add using --token-env
	var addOut, addErr bytes.Buffer
	handled, code := Run([]string{
		"forge", "add",
		"--name", "Env GitLab",
		"--provider", "gitlab",
		"--url", srv.URL,
		"--token-env", "ZENIT_TEST_GITLAB_PAT",
		"--json",
	}, &addOut, &addErr, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("forge add --token-env failed: handled=%v code=%d stderr=%q", handled, code, addErr.String())
	}
	if strings.Contains(addOut.String(), rawToken) || strings.Contains(addErr.String(), rawToken) {
		t.Fatalf("forge add --token-env leaked raw token!")
	}
	var added gitforge.InstanceConfig
	if err := json.Unmarshal(addOut.Bytes(), &added); err != nil {
		t.Fatalf("decode forge add json: %v\n%s", err, addOut.String())
	}
	if !added.HasToken || added.ID == "" {
		t.Fatalf("expected stored token & ID, got %+v", added)
	}

	// 2. Verify stored token works against mock GitLab server
	var testOut, testErr bytes.Buffer
	handled, code = Run([]string{"forge", "test", added.ID, "--json"}, &testOut, &testErr, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("forge test failed: handled=%v code=%d out=%q stderr=%q", handled, code, testOut.String(), testErr.String())
	}
	if strings.Contains(testOut.String(), rawToken) || strings.Contains(testErr.String(), rawToken) {
		t.Fatalf("forge test leaked raw token!")
	}

	// 3. Unset env var -> exit 1
	var unsetOut, unsetErr bytes.Buffer
	_, code = Run([]string{
		"forge", "add",
		"--name", "Missing Env",
		"--provider", "gitlab",
		"--url", srv.URL,
		"--token-env", "ZENIT_DEFINITELY_UNSET_TOKEN_VAR",
	}, &unsetOut, &unsetErr, "1.5.0", dataDir)
	if code != 1 || !strings.Contains(unsetErr.String(), "ZENIT_DEFINITELY_UNSET_TOKEN_VAR") {
		t.Fatalf("expected exit 1 for unset --token-env, got code=%d stderr=%q", code, unsetErr.String())
	}

	// 4. Conflicting --token and --token-env -> exit 2
	var conflictOut, conflictErr bytes.Buffer
	_, code = Run([]string{
		"forge", "add",
		"--name", "Conflict",
		"--provider", "gitlab",
		"--url", srv.URL,
		"--token", "abc",
		"--token-env", "ZENIT_TEST_GITLAB_PAT",
	}, &conflictOut, &conflictErr, "1.5.0", dataDir)
	if code != 2 {
		t.Fatalf("expected exit 2 for conflicting --token and --token-env, got code=%d stderr=%q", code, conflictErr.String())
	}
}

func TestWave2_EnvCheckStrict(t *testing.T) {
	dataDir := t.TempDir()
	repo := createCLITestRepo(t, true)

	// 1. Unprotected .env (no .gitignore) -> non-strict exits 0, --strict exits 1
	if err := os.WriteFile(filepath.Join(repo, ".env"), []byte("APP_PORT=8080\n"), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	var out, errBuf bytes.Buffer
	_, code := Run([]string{"env-check", repo}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("non-strict env-check should exit 0, got %d stderr=%q", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"env-check", repo, "--strict"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 1 {
		t.Fatalf("env-check --strict should exit 1 when .env is not gitignored, got %d\n%s", code, out.String())
	}

	// 2. Add .gitignore protecting .env -> --strict exits 0
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte(".env\n.env.local\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"env-check", repo, "--strict"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("env-check --strict should exit 0 when .env is gitignored and clean, got %d\n%s", code, out.String())
	}

	// 3. Hardcoded secret leak in tracked source file -> --strict --json exits 1 and masks secret
	leakedSecret := "ghp_1234567890abcdefghijklmnopqrstuvwxyz"
	leakFile := filepath.Join(repo, "internal", "api", "leak.go")
	if err := os.WriteFile(leakFile, []byte("package api\nconst badToken = \""+leakedSecret+"\"\n"), 0o644); err != nil {
		t.Fatalf("write leak.go: %v", err)
	}
	runGitCmd(t, repo, "add", "internal/api/leak.go")
	runGitCmd(t, repo, "commit", "-m", "test: add leaked secret")

	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"env-check", repo, "--strict", "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 1 {
		t.Fatalf("env-check --strict should exit 1 on secret leak, got %d\n%s", code, out.String())
	}
	if strings.Contains(out.String(), leakedSecret) || strings.Contains(errBuf.String(), leakedSecret) {
		t.Fatalf("env-check --strict --json leaked raw secret!")
	}
	var parsed envCheckJSONOutput
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("decode env-check json: %v\n%s", err, out.String())
	}
	if len(parsed.Report.SecretFindings) == 0 {
		t.Fatalf("expected secret findings in env-check json report")
	}
}

func TestWave2_AuditMinScoreAndStrict(t *testing.T) {
	dataDir := t.TempDir()

	mockRunner := func(score, consoleErrs int) func(context.Context, string) (browser.PageAuditReport, error) {
		return func(_ context.Context, targetURL string) (browser.PageAuditReport, error) {
			return browser.PageAuditReport{
				URL:          targetURL,
				Title:        "Mock Page",
				Lang:         "de",
				HasViewport:  true,
				OverallScore: score,
				A11yScore:    score,
				PerfScore:    score,
				HygieneScore: score,
				Grade:        "B",
				Metrics: browser.AuditMetrics{
					ConsoleErrors: consoleErrs,
				},
			}, nil
		}
	}

	// Pass: score 88 >= 80 and 0 console errors
	var out, errBuf bytes.Buffer
	code := runAuditWithRunner([]string{"http://127.0.0.1:4200", "--min-score", "80", "--strict"}, &out, &errBuf, dataDir, mockRunner(88, 0))
	if code != 0 {
		t.Fatalf("expected exit 0 for score 88 / 0 console errors, got %d stderr=%q", code, errBuf.String())
	}

	// Fail: score 72 < min-score 80
	out.Reset()
	errBuf.Reset()
	code = runAuditWithRunner([]string{"http://127.0.0.1:4200", "--min-score=80"}, &out, &errBuf, dataDir, mockRunner(72, 0))
	if code != 1 || !strings.Contains(errBuf.String(), "--min-score 80") {
		t.Fatalf("expected exit 1 for low score, got code=%d stderr=%q", code, errBuf.String())
	}

	// Fail: --strict with console errors even when score is high
	out.Reset()
	errBuf.Reset()
	code = runAuditWithRunner([]string{"http://127.0.0.1:4200", "--strict", "--json"}, &out, &errBuf, dataDir, mockRunner(95, 2))
	if code != 1 || !strings.Contains(errBuf.String(), "Konsolenfehler") {
		t.Fatalf("expected exit 1 for console errors in --strict, got code=%d stderr=%q", code, errBuf.String())
	}
	var rep browser.PageAuditReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil || rep.OverallScore != 95 || rep.Metrics.ConsoleErrors != 2 {
		t.Fatalf("expected valid audit json on stdout, err=%v rep=%+v", err, rep)
	}

	// Invalid --min-score -> exit 2
	out.Reset()
	errBuf.Reset()
	code = runAuditWithRunner([]string{"http://127.0.0.1:4200", "--min-score", "105"}, &out, &errBuf, dataDir, mockRunner(90, 0))
	if code != 2 {
		t.Fatalf("expected exit 2 for --min-score 105, got %d", code)
	}
}

func TestWave2_WorktreeDiffMergeRemove(t *testing.T) {
	dataDir := t.TempDir()
	repo := t.TempDir()

	// Initialize clean git repo with initial commit
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Worktree Test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGitCmd(t, repo, "init")
	runGitCmd(t, repo, "config", "user.name", "Zenit Test")
	runGitCmd(t, repo, "config", "user.email", "test@zenit-hosting.de")
	runGitCmd(t, repo, "add", "README.md")
	runGitCmd(t, repo, "commit", "-m", "chore: init")

	// 1. Create worktree for diff & merge
	var out, errBuf bytes.Buffer
	handled, code := Run([]string{"worktree", "create", "wt-merge", "--branch", "feat/wt-merge", "--base", "HEAD", repo}, &out, &errBuf, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("worktree create failed: code=%d stderr=%q", code, errBuf.String())
	}
	var wtPath string
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.Contains(line, "Pfad:") {
			wtPath = strings.TrimSpace(strings.SplitN(line, "Pfad:", 2)[1])
		}
	}
	if wtPath == "" {
		t.Fatalf("could not extract worktree path from:\n%s", out.String())
	}

	// Commit a change inside the worktree
	if err := os.WriteFile(filepath.Join(wtPath, "feature.txt"), []byte("hello from worktree\n"), 0o644); err != nil {
		t.Fatalf("write feature.txt: %v", err)
	}
	runGitCmd(t, wtPath, "add", "feature.txt")
	runGitCmd(t, wtPath, "commit", "-m", "feat: add feature.txt")

	// 2. worktree diff by name + repo path (text) and by wtPath (--json)
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"worktree", "diff", "wt-merge", repo}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 || !strings.Contains(out.String(), "feature.txt") || !strings.Contains(out.String(), "hello from worktree") {
		t.Fatalf("worktree diff (text) unexpected: code=%d out=%q stderr=%q", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"worktree", "diff", wtPath, "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("worktree diff --json failed: code=%d stderr=%q", code, errBuf.String())
	}
	var diffSummary worktree.DiffSummary
	if err := json.Unmarshal(out.Bytes(), &diffSummary); err != nil {
		t.Fatalf("decode diff json: %v\n%s", err, out.String())
	}
	if diffSummary.Branch != "feat/wt-merge" || len(diffSummary.ChangedFiles) == 0 {
		t.Fatalf("unexpected diffSummary: %+v", diffSummary)
	}

	// 3. worktree merge with --strategy squash --delete-after-merge --delete-branch --json
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{
		"worktree", "merge", "wt-merge", repo,
		"--strategy", "squash",
		"--delete-after-merge",
		"--delete-branch",
		"--json",
	}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("worktree merge failed: code=%d out=%q stderr=%q", code, out.String(), errBuf.String())
	}
	var mergeRes worktree.MergeResult
	if err := json.Unmarshal(out.Bytes(), &mergeRes); err != nil {
		t.Fatalf("decode merge json: %v\n%s", err, out.String())
	}
	if !mergeRes.Merged || mergeRes.Strategy != "squash" || !mergeRes.WorktreeDeleted || !mergeRes.BranchDeleted {
		t.Fatalf("unexpected mergeResult: %+v", mergeRes)
	}
	if _, err := os.Stat(filepath.Join(repo, "feature.txt")); err != nil {
		t.Fatalf("expected merged feature.txt in main repo: %v", err)
	}
	if _, err := os.Stat(wtPath); !os.IsNotExist(err) {
		t.Fatalf("expected worktree dir removed after --delete-after-merge, err=%v", err)
	}

	// 4. Create second worktree, dirty it, verify remove requires --force, then remove with --force --delete-branch
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"worktree", "create", "wt-rm", "--branch", "feat/wt-rm", "--base", "HEAD", repo}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("create wt-rm failed: code=%d stderr=%q", code, errBuf.String())
	}
	var wtRmPath string
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.Contains(line, "Pfad:") {
			wtRmPath = strings.TrimSpace(strings.SplitN(line, "Pfad:", 2)[1])
		}
	}
	if err := os.WriteFile(filepath.Join(wtRmPath, "uncommitted.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatalf("write dirty file: %v", err)
	}

	// Without --force -> fails (exit 1)
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"worktree", "remove", "wt-rm", repo}, &out, &errBuf, "1.5.0", dataDir)
	if code != 1 {
		t.Fatalf("expected exit 1 removing dirty worktree without --force, got %d", code)
	}

	// With --force --delete-branch --json -> succeeds (exit 0)
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"worktree", "remove", "wt-rm", repo, "--force", "--delete-branch", "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("worktree remove --force --delete-branch failed: code=%d stderr=%q", code, errBuf.String())
	}
	var rmOut worktreeRemoveOutput
	if err := json.Unmarshal(out.Bytes(), &rmOut); err != nil {
		t.Fatalf("decode remove json: %v\n%s", err, out.String())
	}
	if !rmOut.Removed || !rmOut.Force || !rmOut.BranchDeleted {
		t.Fatalf("unexpected worktreeRemoveOutput: %+v", rmOut)
	}
	if _, err := os.Stat(wtRmPath); !os.IsNotExist(err) {
		t.Fatalf("expected wt-rm dir removed, err=%v", err)
	}

	// Validation error on invalid --strategy -> exit 2
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"worktree", "merge", "some-branch", repo, "--strategy", "octopus"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 2 {
		t.Fatalf("expected exit 2 for invalid strategy, got %d", code)
	}
}

func writeFixtureFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
}

func TestWave2_GraphAPI(t *testing.T) {
	dataDir := t.TempDir()

	// 1. Repo with matched, method_mismatch, and broken frontend call
	driftRepo := t.TempDir()
	writeFixtureFiles(t, driftRepo, map[string]string{
		"go.mod": "module example.com/apicheck\n\ngo 1.24.0\n",
		"backend/server.go": `package backend

import "net/http"

func Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/orders", listOrders)
	mux.HandleFunc("POST /api/orders", createOrder)
}

func listOrders(w http.ResponseWriter, r *http.Request) {
	_ = r.URL.Query().Get("status")
}
func createOrder(w http.ResponseWriter, r *http.Request) {}
`,
		"frontend/orders.ts": `export async function loadOrders() {
	await fetch('/api/orders?status=open', { method: 'GET' });
	await fetch('/api/orders', { method: 'DELETE' });
	await fetch('/api/does-not-exist', { method: 'GET' });
}
`,
	})

	// Non-strict text mode -> exit 0
	var out, errBuf bytes.Buffer
	handled, code := Run([]string{"graph-api", driftRepo}, &out, &errBuf, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-api failed: handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	text := out.String()
	for _, want := range []string{"Zenit Ops API-Connections & Drift", "/api/orders", "/api/does-not-exist", "MISMATCH", "BROKEN"} {
		if !strings.Contains(text, want) {
			t.Fatalf("graph-api output missing %q:\n%s", want, text)
		}
	}

	// Strict JSON mode -> exit 1 due to broken call and method mismatch
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"graph-api", driftRepo, "--strict", "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 1 {
		t.Fatalf("graph-api --strict expected exit 1, got %d\n%s", code, out.String())
	}
	var connMap codegraph.APIConnectionMap
	if err := json.Unmarshal(out.Bytes(), &connMap); err != nil {
		t.Fatalf("decode graph-api json: %v\n%s", err, out.String())
	}
	if connMap.Summary.BrokenCallCount == 0 || connMap.Summary.MethodMismatchCount == 0 {
		t.Fatalf("expected broken calls and method mismatches, got summary=%+v", connMap.Summary)
	}

	// 2. Clean repo -> --strict exits 0
	cleanRepo := t.TempDir()
	writeFixtureFiles(t, cleanRepo, map[string]string{
		"go.mod": "module example.com/cleanapi\n\ngo 1.24.0\n",
		"backend/server.go": `package backend

import "net/http"

func Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ping", handlePing)
}

func handlePing(w http.ResponseWriter, r *http.Request) {}
`,
		"frontend/ping.ts": `export async function ping() {
	return fetch('/api/ping', { method: 'GET' });
}
`,
	})
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"graph-api", cleanRepo, "--strict"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("graph-api --strict on clean repo expected exit 0, got %d\n%s", code, out.String())
	}

	// 3. Federated mode via --federated
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"graph-api", cleanRepo, "--federated", "--strict"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 || !strings.Contains(out.String(), "(Föderiert)") {
		t.Fatalf("graph-api --federated unexpected: code=%d out=%q stderr=%q", code, out.String(), errBuf.String())
	}
}

func TestWave2_GraphFederated(t *testing.T) {
	dataDir := t.TempDir()
	backendDir := filepath.Join(t.TempDir(), "billing-api")
	frontendDir := filepath.Join(t.TempDir(), "billing-web")

	writeFixtureFiles(t, backendDir, map[string]string{
		"go.mod": "module example.com/billing-api\n\ngo 1.24.0\n",
		"internal/invoices/handler.go": `package invoices

import "net/http"

func Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/invoices", ListInvoices)
}

func ListInvoices(w http.ResponseWriter, r *http.Request) {}
`,
	})
	writeFixtureFiles(t, frontendDir, map[string]string{
		"package.json": `{"name":"billing-web","version":"1.0.0"}` + "\n",
		"src/invoices.ts": `export async function fetchInvoices() {
	return fetch('/api/invoices', { method: 'GET' });
}
`,
	})

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	wsBack, err := cfgStore.AddWorkspace("Billing API", backendDir, "Backend", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace backend: %v", err)
	}
	wsFront, err := cfgStore.AddWorkspace("Billing Web", frontendDir, "Frontend", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace frontend: %v", err)
	}

	// 1. Multi-workspace federated graph + cross-project blast radius (--json)
	var out, errBuf bytes.Buffer
	handled, code := Run([]string{
		"graph-federated",
		"--workspaces", wsBack.ID + "," + wsFront.ID,
		"--impact", "GET /api/invoices",
		"--json",
	}, &out, &errBuf, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-federated --json failed: handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	var parsed federatedCLIOutput
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("decode graph-federated json: %v\n%s", err, out.String())
	}
	if parsed.FederatedGraphSummary == nil || parsed.LayerCount != 2 {
		t.Fatalf("expected 2 federated layers, got %+v", parsed.FederatedGraphSummary)
	}
	if len(parsed.ProjectMatrix) == 0 {
		t.Fatalf("expected non-empty ProjectMatrix between frontend and backend")
	}
	if parsed.Impact == nil || len(parsed.Impact.ResolvedSeeds) == 0 {
		t.Fatalf("expected resolved cross-project impact report, got %+v", parsed.Impact)
	}

	// 2. Text mode
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{
		"graph-federated",
		"--workspaces", wsBack.ID + "," + wsFront.ID,
		"--impact", "GET /api/invoices",
	}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("graph-federated text failed: code=%d stderr=%q", code, errBuf.String())
	}
	text := out.String()
	for _, want := range []string{"Föderierter Multi-Projekt-Graph", "Project Dependency Matrix", "Cross-Project API-Connections", "Blast-Radius Simulation"} {
		if !strings.Contains(text, want) {
			t.Fatalf("graph-federated text output missing %q:\n%s", want, text)
		}
	}

	// 3. Unknown workspace selector -> exit 1
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"graph-federated", "--workspaces", "ws-does-not-exist"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 1 {
		t.Fatalf("expected exit 1 for unknown workspace selector, got %d", code)
	}
}

func TestWave2_AgentsCommand(t *testing.T) {
	repo := createCLITestRepo(t, false)
	dataDir := t.TempDir()

	// 1. catalog --json returns all 12 built-in templates
	var out, errBuf bytes.Buffer
	handled, code := Run([]string{"agents", "catalog", "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("agents catalog failed: handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	var catOut agentsCatalogOutput
	if err := json.Unmarshal(out.Bytes(), &catOut); err != nil {
		t.Fatalf("decode catalog json: %v", err)
	}
	if catOut.Count != 12 || len(catOut.Templates) != 12 {
		t.Fatalf("expected 12 built-in templates, got count=%d len=%d", catOut.Count, len(catOut.Templates))
	}

	// 2. install single specialist
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"agents", "install", "security-auditor", "--path", repo, "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("agents install security-auditor failed: code=%d stderr=%q", code, errBuf.String())
	}
	var instOut agentsInstallOutput
	if err := json.Unmarshal(out.Bytes(), &instOut); err != nil || instOut.InstalledCount != 1 || instOut.Installed[0].ID != "security-auditor" {
		t.Fatalf("unexpected install output: err=%v out=%+v", err, instOut)
	}
	if _, err := os.Stat(filepath.Join(repo, ".agent", "agents", "security-auditor.md")); err != nil {
		t.Fatalf("expected security-auditor.md created: %v", err)
	}

	// 3. Re-install without --overwrite -> exit 1
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"agents", "install", "security-auditor", "--path", repo}, &out, &errBuf, "1.5.0", dataDir)
	if code != 1 || !strings.Contains(errBuf.String(), "--overwrite") {
		t.Fatalf("expected exit 1 on duplicate install without --overwrite, got code=%d stderr=%q", code, errBuf.String())
	}

	// 4. Re-install WITH --overwrite -> exit 0
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"agents", "install", "security-auditor", "--path", repo, "--overwrite"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("agents install --overwrite failed: code=%d stderr=%q", code, errBuf.String())
	}

	// 5. list --json shows installed specialist
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"agents", "list", "--path", repo, "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("agents list failed: code=%d stderr=%q", code, errBuf.String())
	}
	var listOut agentsListOutput
	if err := json.Unmarshal(out.Bytes(), &listOut); err != nil || listOut.Count != 1 {
		t.Fatalf("unexpected agents list output: err=%v out=%+v", err, listOut)
	}

	// 6. delete specialist
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"agents", "delete", "security-auditor", "--path", repo, "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("agents delete failed: code=%d stderr=%q", code, errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(repo, ".agent", "agents", "security-auditor.md")); !os.IsNotExist(err) {
		t.Fatalf("expected security-auditor.md deleted, err=%v", err)
	}

	// 7. Verify CLAUDE.md and .claude/ were never modified
	rawClaude, err := os.ReadFile(filepath.Join(repo, "CLAUDE.md"))
	if err != nil || string(rawClaude) != "# Private Claude Guide\nDO NOT TOUCH\n" {
		t.Fatalf("CLAUDE.md was unexpectedly modified: %q (err=%v)", string(rawClaude), err)
	}
}

func TestWave2_QualityCommand(t *testing.T) {
	dataDir := t.TempDir()
	repo := t.TempDir()

	// 1. Passing custom check via .agent/quality.json
	writeFixtureFiles(t, repo, map[string]string{
		".agent/quality.json": `{"mode":"override","stack":"Custom","checks":[{"name":"Smoke Check","command":"echo quality-ok"}]}`,
	})
	var out, errBuf bytes.Buffer
	handled, code := Run([]string{"quality", repo, "--strict", "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("quality --strict (pass) failed: handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	var rep quality.Report
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("decode quality json: %v\n%s", err, out.String())
	}
	if !rep.Passed || rep.PassedChecks != 1 || rep.FailedChecks != 0 {
		t.Fatalf("unexpected passing quality report: %+v", rep)
	}

	// 2. Failing custom check -> non-strict exits 0, --strict exits 1
	writeFixtureFiles(t, repo, map[string]string{
		".agent/quality.json": `{"mode":"override","stack":"Custom","checks":[{"name":"Broken Check","command":"echo boom && exit 1"}]}`,
	})
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"quality", repo}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 || !strings.Contains(out.String(), "FEHLGESCHLAGEN") || !strings.Contains(out.String(), "[FAIL]") {
		t.Fatalf("quality non-strict unexpected: code=%d out=%q stderr=%q", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"quality", repo, "--strict", "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 1 {
		t.Fatalf("quality --strict expected exit 1 on failed check, got %d", code)
	}
	var failRep quality.Report
	if err := json.Unmarshal(out.Bytes(), &failRep); err != nil || failRep.Passed || failRep.FailedChecks != 1 {
		t.Fatalf("unexpected failing quality json: err=%v rep=%+v", err, failRep)
	}
}

func TestWave2_ReviewCommand(t *testing.T) {
	dataDir := t.TempDir()
	repo := t.TempDir()

	writeFixtureFiles(t, repo, map[string]string{
		"main.go": "package main\n\nfunc main() {}\n",
	})
	runGitCmd(t, repo, "init")
	runGitCmd(t, repo, "config", "user.name", "Zenit Test")
	runGitCmd(t, repo, "config", "user.email", "test@zenit-hosting.de")
	runGitCmd(t, repo, "add", "main.go")
	runGitCmd(t, repo, "commit", "-m", "chore: initial commit")

	// 1. Clean repo -> --strict exits 0
	var out, errBuf bytes.Buffer
	handled, code := Run([]string{"review", repo, "--strict", "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("review clean failed: handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	var cleanRep reviewer.Report
	if err := json.Unmarshal(out.Bytes(), &cleanRep); err != nil || !cleanRep.SafeToCommit || cleanRep.CriticalCount != 0 {
		t.Fatalf("unexpected clean review report: err=%v rep=%+v", err, cleanRep)
	}

	// 2. Add untracked file with secret -> working --strict exits 1, staged --strict exits 0
	secretVal := "ghp_secret1234567890abcdef1234567890abcd"
	writeFixtureFiles(t, repo, map[string]string{
		"secret.go": "package main\n\nconst tok = \"" + secretVal + "\"\n",
	})

	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"review", repo, "--scope", "working", "--strict"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 1 || !strings.Contains(out.String(), "CRITICAL") {
		t.Fatalf("review working --strict expected exit 1 with CRITICAL, got code=%d out=%q stderr=%q", code, out.String(), errBuf.String())
	}
	if strings.Contains(out.String(), secretVal) {
		t.Fatalf("review leaked raw secret in output!")
	}

	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"review", repo, "--scope", "staged", "--strict"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("review staged --strict expected exit 0 before git add, got %d\n%s", code, out.String())
	}

	// 3. Stage & test staged --strict -> exit 1; then commit & test range:HEAD~1..HEAD --strict -> exit 1
	runGitCmd(t, repo, "add", "secret.go")
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"review", repo, "--scope", "staged", "--strict", "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 1 {
		t.Fatalf("review staged --strict expected exit 1 after git add, got %d", code)
	}
	var stagedRep reviewer.Report
	if err := json.Unmarshal(out.Bytes(), &stagedRep); err != nil || stagedRep.CriticalCount == 0 || stagedRep.SafeToCommit {
		t.Fatalf("unexpected staged review json: err=%v rep=%+v", err, stagedRep)
	}

	runGitCmd(t, repo, "commit", "-m", "test: commit secret")
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"review", repo, "--scope", "range:HEAD~1..HEAD", "--strict"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 1 {
		t.Fatalf("review range:HEAD~1..HEAD --strict expected exit 1, got %d", code)
	}

	// 4. Invalid scope -> exit 2
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"review", repo, "--scope", "bogus"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 2 {
		t.Fatalf("expected exit 2 for invalid review scope, got %d", code)
	}
}

func TestWave2_SearchCommand(t *testing.T) {
	dataDir := t.TempDir()
	repo := t.TempDir()
	hiddenSecret := "SUPER_SECRET_NEVER_SEARCH_999"

	writeFixtureFiles(t, repo, map[string]string{
		"internal/orders/service.go": `package orders

// TODO: add exponential backoff
type OrderService struct{}

func HandleCheckout() string { return "orderService" }
`,
		"frontend/orders.ts": `// FIXME: debounce click handler
export const orderService = 'OrderServiceClient';
`,
		".env": "API_KEY=" + hiddenSecret + "\n",
	})

	// 1. Default case-insensitive substring search
	var out, errBuf bytes.Buffer
	handled, code := Run([]string{"search", "OrderService", repo, "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("search failed: handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	var res searchCLIOutput
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("decode search json: %v\n%s", err, out.String())
	}
	if res.Count < 3 {
		t.Fatalf("expected >= 3 case-insensitive matches, got %d (%+v)", res.Count, res.Matches)
	}

	// 2. Case-sensitive search with --case and --glob *.go
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"search", "OrderService", repo, "--case", "--glob", "*.go", "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("search --case --glob failed: code=%d stderr=%q", code, errBuf.String())
	}
	var caseRes searchCLIOutput
	if err := json.Unmarshal(out.Bytes(), &caseRes); err != nil {
		t.Fatalf("decode case search json: %v", err)
	}
	if caseRes.Count != 1 || caseRes.Matches[0].File != "internal/orders/service.go" {
		t.Fatalf("expected exactly 1 case-sensitive .go match, got %+v", caseRes.Matches)
	}

	// 3. Regex search
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"search", `func\s+Handle[A-Z]\w+`, repo, "--regex", "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("search --regex failed: code=%d stderr=%q", code, errBuf.String())
	}
	var reRes searchCLIOutput
	if err := json.Unmarshal(out.Bytes(), &reRes); err != nil || reRes.Count != 1 {
		t.Fatalf("expected 1 regex match, err=%v res=%+v", err, reRes)
	}

	// 4. Protected .env must never be matched
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"search", hiddenSecret, repo, "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("search secret failed: code=%d", code)
	}
	var secRes searchCLIOutput
	if err := json.Unmarshal(out.Bytes(), &secRes); err != nil || secRes.Count != 0 {
		t.Fatalf("search must never scan protected .env files, got %+v", secRes.Matches)
	}

	// 5. TODO/FIXME scanner (--todos) + glob filter
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"search", "--todos", repo, "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("search --todos failed: code=%d stderr=%q", code, errBuf.String())
	}
	var todoRes searchCLIOutput
	if err := json.Unmarshal(out.Bytes(), &todoRes); err != nil || todoRes.Count != 2 {
		t.Fatalf("expected 2 TODO/FIXME items, err=%v res=%+v", err, todoRes)
	}

	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"search", "--todos", repo, "--glob", "*.ts", "--json"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 0 {
		t.Fatalf("search --todos --glob failed: code=%d stderr=%q", code, errBuf.String())
	}
	var tsTodos searchCLIOutput
	if err := json.Unmarshal(out.Bytes(), &tsTodos); err != nil || tsTodos.Count != 1 || tsTodos.Todos[0].Kind != "FIXME" {
		t.Fatalf("expected 1 FIXME in .ts, err=%v res=%+v", err, tsTodos)
	}

	// 6. Missing query without --todos -> exit 2; invalid regex -> exit 2
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"search"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 2 {
		t.Fatalf("expected exit 2 for empty search args, got %d", code)
	}
	out.Reset()
	errBuf.Reset()
	_, code = Run([]string{"search", "[unclosed", repo, "--regex"}, &out, &errBuf, "1.5.0", dataDir)
	if code != 2 {
		t.Fatalf("expected exit 2 for invalid regex, got %d", code)
	}
}

func TestWave2_HelpListsNewCommands(t *testing.T) {
	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{"help"}, &stdout, &stderr, "1.5.0", t.TempDir())
	if !handled || code != 0 {
		t.Fatalf("help failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"graph-api",
		"graph-federated",
		"agents",
		"quality",
		"review",
		"search",
		"--token-env",
		"--min-score",
		"--strict",
		"diff|merge|remove",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("help output missing %q:\n%s", want, out)
		}
	}
}
