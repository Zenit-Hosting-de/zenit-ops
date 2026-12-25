package cli

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
)

func createCLITestRepo(t *testing.T, initGit bool) string {
	t.Helper()
	root := t.TempDir()

	files := map[string]string{
		"go.mod": "module example.com/clitest\n\ngo 1.24.0\n",
		"internal/auth/token.go": `package auth

type Verifier struct{}

func NewVerifier() *Verifier { return &Verifier{} }

func (v *Verifier) Verify(tok string) bool { return tok != "" }
`,
		"internal/api/server.go": `package api

import (
	"net/http"
	"example.com/clitest/internal/auth"
)

type Server struct {
	verifier *auth.Verifier
}

func NewServer() *Server {
	return &Server{verifier: auth.NewVerifier()}
}

func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ping", s.ping)
}

func (s *Server) ping(w http.ResponseWriter, r *http.Request) {}
`,
		"CLAUDE.md":             "# Private Claude Guide\nDO NOT TOUCH\n",
		".claude/settings.json": `{"keep":"intact"}` + "\n",
	}

	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	if initGit {
		runGitCmd(t, root, "init")
		runGitCmd(t, root, "config", "user.name", "Zenit Test")
		runGitCmd(t, root, "config", "user.email", "test@example.com")
		runGitCmd(t, root, "add", "go.mod", "internal/auth/token.go", "internal/api/server.go")
		runGitCmd(t, root, "commit", "-m", "feat: initial service")
		// Make an uncommitted change so gitops.Status detects live dirty files
		if err := os.WriteFile(filepath.Join(root, "internal/api/server.go"), []byte(`package api

import (
	"net/http"
	"example.com/clitest/internal/auth"
)

type Server struct {
	verifier *auth.Verifier
}

func NewServer() *Server {
	return &Server{verifier: auth.NewVerifier()}
}

func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ping", s.ping)
	mux.HandleFunc("GET /api/status", s.ping)
}

func (s *Server) ping(w http.ResponseWriter, r *http.Request) {}
`), 0o644); err != nil {
			t.Fatalf("modify server.go: %v", err)
		}
	} else {
		if err := os.MkdirAll(filepath.Join(root, ".git", "hooks"), 0o755); err != nil {
			t.Fatalf("mkdir .git/hooks: %v", err)
		}
	}

	return root
}

func runGitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
}

func TestRun_FallthroughForFlagsAndUnknownCommands(t *testing.T) {
	cases := [][]string{
		nil,
		{},
		{"--port", "3333"},
		{"--daemon"},
		{"--daemon-status"},
		{"--version"},
		{"-headless"},
		{"unknown-subcommand"},
	}
	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		handled, code := Run(args, &stdout, &stderr, "0.9.0", t.TempDir())
		if handled || code != 0 {
			t.Fatalf("Run(%v) = (handled=%v, code=%d), want (false, 0)", args, handled, code)
		}
		if stdout.Len() != 0 || stderr.Len() != 0 {
			t.Fatalf("expected no output on fallthrough for %v, got stdout=%q stderr=%q", args, stdout.String(), stderr.String())
		}
	}
}

func TestRun_HelpAndHelpCLI(t *testing.T) {
	for _, cmd := range []string{"help", "--help-cli"} {
		var stdout, stderr bytes.Buffer
		handled, code := Run([]string{cmd}, &stdout, &stderr, "0.9.0", t.TempDir())
		if !handled || code != 0 {
			t.Fatalf("Run(%q) = (handled=%v, code=%d), want (true, 0)", cmd, handled, code)
		}
		out := stdout.String()
		for _, want := range []string{"Zenit Ops v0.9.0", "doctor", "graph", "optimize", "handoff", "--daemon", "--install-autostart"} {
			if !strings.Contains(out, want) {
				t.Fatalf("help output for %q missing %q:\n%s", cmd, want, out)
			}
		}
	}
}

func TestRun_Doctor(t *testing.T) {
	dataDir := t.TempDir()
	var stdout, stderr bytes.Buffer

	handled, code := Run([]string{"doctor"}, &stdout, &stderr, "0.9.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("doctor returned handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{"Zenit Ops Doctor (v0.9.0)", "agy", "claude", "codex", "gemini", "git", "gh", "kubectl", "graphify", dataDir, "Daemon:"} {
		if !strings.Contains(out, want) {
			t.Fatalf("doctor output missing %q:\n%s", want, out)
		}
	}

	// Test missing-tools tips deterministically
	var missingOut, missingErr bytes.Buffer
	missingLookPath := func(bin string) (string, error) {
		return "", errors.New("not found")
	}
	if code := runDoctor(nil, &missingOut, &missingErr, "0.9.0", dataDir, missingLookPath); code != 0 {
		t.Fatalf("runDoctor missing tools returned %d", code)
	}
	mText := missingOut.String()
	if !strings.Contains(mText, "Keine AI-CLI") || !strings.Contains(mText, "Git installieren") || !strings.Contains(mText, "GitHub CLI") {
		t.Fatalf("expected actionable German tips when tools are missing, got:\n%s", mText)
	}

	// Test all-tools-present case deterministically
	var allOut, allErr bytes.Buffer
	allLookPath := func(bin string) (string, error) {
		return "/nonexistent/bin/" + bin, nil // never execute tools installed on the test machine
	}
	if code := runDoctor(nil, &allOut, &allErr, "0.9.0", dataDir, allLookPath); code != 0 {
		t.Fatalf("runDoctor all tools returned %d", code)
	}
	if !strings.Contains(allOut.String(), "Alle wichtigen AI- & DevOps-Werkzeuge sind einsatzbereit.") {
		t.Fatalf("expected positive readiness summary, got:\n%s", allOut.String())
	}

	// Test invalid --port flag
	var badOut, badErr bytes.Buffer
	handled, code = Run([]string{"doctor", "--port", "notanumber"}, &badOut, &badErr, "0.9.0", dataDir)
	if !handled || code != 2 || !strings.Contains(badErr.String(), "ungültiger Port") {
		t.Fatalf("expected exit 2 on invalid port, got handled=%v code=%d stderr=%q", handled, code, badErr.String())
	}
}

func TestRun_GraphAndQuietMode(t *testing.T) {
	repo := createCLITestRepo(t, false)
	var stdout, stderr bytes.Buffer

	handled, code := Run([]string{"graph", repo}, &stdout, &stderr, "0.9.0", t.TempDir())
	if !handled || code != 0 {
		t.Fatalf("graph failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{"Code Knowledge Graph erstellt", "Knoten:", "Kanten:", "graph.json", "GRAPH_REPORT.md"} {
		if !strings.Contains(out, want) {
			t.Fatalf("graph output missing %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, ".zenit-graph", "graph.json")); err != nil {
		t.Fatalf("expected .zenit-graph/graph.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".zenit-graph", "GRAPH_REPORT.md")); err != nil {
		t.Fatalf("expected .zenit-graph/GRAPH_REPORT.md: %v", err)
	}

	// Quiet mode with flag AFTER path (typical post-commit hook invocation)
	var qStdout, qStderr bytes.Buffer
	handled, code = Run([]string{"graph", repo, "--quiet"}, &qStdout, &qStderr, "0.9.0", t.TempDir())
	if !handled || code != 0 {
		t.Fatalf("graph --quiet failed: handled=%v code=%d stderr=%q", handled, code, qStderr.String())
	}
	if qStdout.Len() != 0 {
		t.Fatalf("expected empty stdout in --quiet mode, got %q", qStdout.String())
	}

	// Quiet mode with flag BEFORE path
	var q2Stdout, q2Stderr bytes.Buffer
	handled, code = Run([]string{"graph", "-q", repo}, &q2Stdout, &q2Stderr, "0.9.0", t.TempDir())
	if !handled || code != 0 || q2Stdout.Len() != 0 {
		t.Fatalf("graph -q <repo> failed: handled=%v code=%d stdout=%q stderr=%q", handled, code, q2Stdout.String(), q2Stderr.String())
	}

	// Missing path returns exit 1
	var errOut, errErr bytes.Buffer
	handled, code = Run([]string{"graph", filepath.Join(repo, "nonexistent")}, &errOut, &errErr, "0.9.0", t.TempDir())
	if !handled || code != 1 || errErr.Len() == 0 {
		t.Fatalf("expected exit 1 for missing path, got handled=%v code=%d stderr=%q", handled, code, errErr.String())
	}
}

func TestRun_OptimizeWithHookAndClaudeProtection(t *testing.T) {
	repo := createCLITestRepo(t, false)
	var stdout, stderr bytes.Buffer

	handled, code := Run([]string{"optimize", repo, "--hook"}, &stdout, &stderr, "0.9.0", t.TempDir())
	if !handled || code != 0 {
		t.Fatalf("optimize failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{"Readiness Score:", "0/100", "100/100", "Erstellt", ".agent/"} {
		if !strings.Contains(out, want) {
			t.Fatalf("optimize output missing %q:\n%s", want, out)
		}
	}

	// Verify hook and .agent files exist
	for _, rel := range []string{
		".agent/AGENTS.md",
		".agent/CONTRACTS.md",
		".agent/HANDOFF.md",
		".agent/memory.md",
		".agentignore",
		".zenit-graph/graph.json",
		".zenit-graph/GRAPH_REPORT.md",
		".git/hooks/post-commit",
	} {
		if _, err := os.Stat(filepath.Join(repo, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("expected %s to be created: %v", rel, err)
		}
	}

	// Verify .claude/ and CLAUDE.md remain completely untouched
	claudeMD, err := os.ReadFile(filepath.Join(repo, "CLAUDE.md"))
	if err != nil || string(claudeMD) != "# Private Claude Guide\nDO NOT TOUCH\n" {
		t.Fatalf("CLAUDE.md was modified: %q (err=%v)", string(claudeMD), err)
	}
	claudeSettings, err := os.ReadFile(filepath.Join(repo, ".claude", "settings.json"))
	if err != nil || string(claudeSettings) != "{\"keep\":\"intact\"}\n" {
		t.Fatalf(".claude/settings.json was modified: %q (err=%v)", string(claudeSettings), err)
	}
}

func TestRun_HandoffCollectsGitAndGraphAndSyncsRepo(t *testing.T) {
	repo := createCLITestRepo(t, true)
	dataDir := t.TempDir()

	// Register repo in config store to verify workspace ID matching as well
	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := cfgStore.AddWorkspace("CLI Test Workspace", repo, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	var stdout, stderr bytes.Buffer
	handled, code := Run(
		[]string{"handoff", repo, "--title", "Auth-Refactor Abschluss", "--summary", "Token-Verifier & Ping-Endpoint fertiggestellt"},
		&stdout, &stderr, "0.9.0", dataDir,
	)
	if !handled || code != 0 {
		t.Fatalf("handoff failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}

	out := stdout.String()
	handoffPath := filepath.Join(repo, ".agent", "HANDOFF.md")
	for _, want := range []string{"Handoff-ID:", "ho-", "Token-Schätzung:", "Tokens", handoffPath} {
		if !strings.Contains(out, want) {
			t.Fatalf("handoff output missing %q:\n%s", want, out)
		}
	}

	// Verify .agent/HANDOFF.md was synced with title, summary, changed files, and graph hotspots
	rawMD, err := os.ReadFile(handoffPath)
	if err != nil {
		t.Fatalf("read synced HANDOFF.md: %v", err)
	}
	md := string(rawMD)
	for _, want := range []string{"Auth-Refactor Abschluss", "Token-Verifier & Ping-Endpoint fertiggestellt", "internal/api/server.go", "Grad"} {
		if !strings.Contains(md, want) {
			t.Fatalf("HANDOFF.md missing %q:\n%s", want, md)
		}
	}

	// Verify persistence in handoff.Store under the matched workspace ID
	hStore, err := handoff.NewStore(dataDir)
	if err != nil {
		t.Fatalf("handoff.NewStore: %v", err)
	}
	latest, ok := hStore.Latest(ws.ID)
	if !ok {
		t.Fatalf("expected persisted handoff for workspace %s", ws.ID)
	}
	if latest.Title != "Auth-Refactor Abschluss" || latest.TokenEstimate <= 0 {
		t.Fatalf("unexpected persisted handoff: %+v", latest)
	}
	if len(latest.ChangedFiles) == 0 {
		t.Fatalf("expected live git changed files in handoff record")
	}
	if len(latest.GraphHighlights) == 0 {
		t.Fatalf("expected code graph hotspots in handoff record")
	}

	// Also verify handoff works when no config.json exists yet (standalone CLI usage)
	standaloneDataDir := t.TempDir()
	var sOut, sErr bytes.Buffer
	handled, code = Run([]string{"handoff", "--title=Standalone", repo}, &sOut, &sErr, "0.9.0", standaloneDataDir)
	if !handled || code != 0 {
		t.Fatalf("standalone handoff failed: handled=%v code=%d stderr=%q", handled, code, sErr.String())
	}
	if _, err := os.Stat(filepath.Join(standaloneDataDir, "config.json")); err == nil {
		t.Fatalf("standalone handoff should not create config.json as a side effect")
	}
}
