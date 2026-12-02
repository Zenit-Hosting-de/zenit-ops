package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun_EnvCheckAndSyncMasking(t *testing.T) {
	repo := createCLITestRepo(t, false)
	dataDir := t.TempDir()

	rawSecret := "sk-cli-supersecret-9876543210abcdef"
	if err := os.WriteFile(filepath.Join(repo, ".env.example"), []byte("APP_PORT=8080\nOPENAI_API_KEY=\nDATABASE_URL=\n"), 0o644); err != nil {
		t.Fatalf("write .env.example: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".env"), []byte("APP_PORT=8080\nOPENAI_API_KEY="+rawSecret+"\n"), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	// 1. Run env-check without --sync
	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{"env-check", repo}, &stdout, &stderr, "1.2.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("env-check failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}

	out := stdout.String()
	for _, want := range []string{"Hygiene-Score:", ".gitignore:", "DATABASE_URL", "OPENAI_API_KEY", "Secret-Findings"} {
		if !strings.Contains(out, want) {
			t.Fatalf("env-check output missing %q:\n%s", want, out)
		}
	}
	// CRITICAL: Raw secret must NEVER appear anywhere in stdout or stderr!
	if strings.Contains(out, rawSecret) || strings.Contains(stderr.String(), rawSecret) {
		t.Fatalf("env-check leaked raw secret in output!\nstdout:\n%s\nstderr:\n%s", out, stderr.String())
	}
	// Verify masked representation is shown
	if !strings.Contains(out, "••••") {
		t.Fatalf("expected masked secret marker '••••' in output:\n%s", out)
	}

	// 2. Run env-check --sync -> appends DATABASE_URL to .env and adds .env to .gitignore
	var syncOut, syncErr bytes.Buffer
	handled, code = Run([]string{"env-check", repo, "--sync"}, &syncOut, &syncErr, "1.2.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("env-check --sync failed: handled=%v code=%d stderr=%q", handled, code, syncErr.String())
	}
	sOut := syncOut.String()
	if strings.Contains(sOut, rawSecret) || strings.Contains(syncErr.String(), rawSecret) {
		t.Fatalf("env-check --sync leaked raw secret!")
	}
	for _, want := range []string{"Sync-Ergebnis:", "DATABASE_URL", ".gitignore:      OK"} {
		if !strings.Contains(sOut, want) {
			t.Fatalf("env-check --sync output missing %q:\n%s", want, sOut)
		}
	}

	envBytes, err := os.ReadFile(filepath.Join(repo, ".env"))
	if err != nil {
		t.Fatalf("read .env after sync: %v", err)
	}
	if !strings.Contains(string(envBytes), "DATABASE_URL=") || !strings.Contains(string(envBytes), rawSecret) {
		t.Fatalf("expected .env to preserve existing secret and append DATABASE_URL=, got:\n%s", string(envBytes))
	}
	gitignoreBytes, err := os.ReadFile(filepath.Join(repo, ".gitignore"))
	if err != nil || !strings.Contains(string(gitignoreBytes), ".env") {
		t.Fatalf("expected .gitignore to protect .env after --sync, err=%v content=%q", err, string(gitignoreBytes))
	}

	// Verify .claude/ and CLAUDE.md remain completely untouched
	claudeMD, err := os.ReadFile(filepath.Join(repo, "CLAUDE.md"))
	if err != nil || string(claudeMD) != "# Private Claude Guide\nDO NOT TOUCH\n" {
		t.Fatalf("CLAUDE.md was modified: %q (err=%v)", string(claudeMD), err)
	}
}

func TestRun_WorktreeListCreateAndPrune(t *testing.T) {
	repo := createCLITestRepo(t, true)
	dataDir := t.TempDir()

	// 1. worktree list
	var listOut, listErr bytes.Buffer
	handled, code := Run([]string{"worktree", "list", repo}, &listOut, &listErr, "1.2.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("worktree list failed: handled=%v code=%d stderr=%q", handled, code, listErr.String())
	}
	if !strings.Contains(listOut.String(), "[MAIN") || !strings.Contains(listOut.String(), "Gesamt: 1 Worktree(s)") {
		t.Fatalf("unexpected worktree list output:\n%s", listOut.String())
	}

	// 2. worktree create <name> --branch ... --base HEAD <repo>
	var createOut, createErr bytes.Buffer
	handled, code = Run([]string{"worktree", "create", "feature-cli", "--branch", "feat/cli-wt", "--base", "HEAD", repo}, &createOut, &createErr, "1.2.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("worktree create failed: handled=%v code=%d stderr=%q", handled, code, createErr.String())
	}
	cOut := createOut.String()
	for _, want := range []string{"Git-Worktree erstellt:", "feature-cli", "feat/cli-wt", "Pfad:"} {
		if !strings.Contains(cOut, want) {
			t.Fatalf("worktree create output missing %q:\n%s", want, cOut)
		}
	}

	// Extract created path from output line "  Pfad:          ..."
	var createdWTPath string
	for _, line := range strings.Split(cOut, "\n") {
		if strings.Contains(line, "Pfad:") {
			createdWTPath = strings.TrimSpace(strings.SplitN(line, "Pfad:", 2)[1])
		}
	}
	if createdWTPath == "" {
		t.Fatalf("could not parse created worktree path from output:\n%s", cOut)
	}
	if _, err := os.Stat(createdWTPath); err != nil {
		t.Fatalf("expected created worktree dir at %s: %v", createdWTPath, err)
	}

	// 3. worktree list now shows 2 worktrees (1 managed)
	var list2Out, list2Err bytes.Buffer
	handled, code = Run([]string{"worktree", "list", repo}, &list2Out, &list2Err, "1.2.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("worktree list (after create) failed: handled=%v code=%d stderr=%q", handled, code, list2Err.String())
	}
	if !strings.Contains(list2Out.String(), "Gesamt: 2 Worktree(s)") || !strings.Contains(list2Out.String(), "Verwaltet: 1") || !strings.Contains(list2Out.String(), "feat/cli-wt") {
		t.Fatalf("unexpected worktree list output after create:\n%s", list2Out.String())
	}

	// 4. Delete worktree folder manually and run `worktree prune`
	if err := os.RemoveAll(createdWTPath); err != nil {
		t.Fatalf("remove worktree dir: %v", err)
	}
	var pruneOut, pruneErr bytes.Buffer
	handled, code = Run([]string{"worktree", "prune", repo}, &pruneOut, &pruneErr, "1.2.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("worktree prune failed: handled=%v code=%d stderr=%q", handled, code, pruneErr.String())
	}
	if !strings.Contains(pruneOut.String(), "Git-Worktree Prune abgeschlossen") {
		t.Fatalf("unexpected prune output:\n%s", pruneOut.String())
	}

	// Verify list is back to 1 worktree after prune
	var list3Out, list3Err bytes.Buffer
	handled, code = Run([]string{"worktree", "list", repo}, &list3Out, &list3Err, "1.2.0", dataDir)
	if !handled || code != 0 || !strings.Contains(list3Out.String(), "Gesamt: 1 Worktree(s)") {
		t.Fatalf("expected 1 worktree after prune, got code=%d out:\n%s", code, list3Out.String())
	}

	// Missing name for worktree create -> exit 2
	var badOut, badErr bytes.Buffer
	handled, code = Run([]string{"worktree", "create"}, &badOut, &badErr, "1.2.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for missing worktree create name, got handled=%v code=%d", handled, code)
	}
}

func TestRun_MCPProbeAndHelpDocumentation(t *testing.T) {
	repo := createCLITestRepo(t, false)
	dataDir := t.TempDir()

	// 1. mcp-probe probes native zenit-ops server via real JSON-RPC 2.0 handshake (27 tools)
	var out, errBuf bytes.Buffer
	handled, code := Run([]string{"mcp-probe", repo}, &out, &errBuf, "1.3.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("mcp-probe failed: handled=%v code=%d stdout=%q stderr=%q", handled, code, out.String(), errBuf.String())
	}
	text := out.String()
	for _, want := range []string{"Zenit Ops MCP-Server Live-Probe", "[OK]", "zenit-ops", "2024-11-05", "64 Tools", "Ergebnis: 1/1 MCP-Server erreichbar."} {
		if !strings.Contains(text, want) {
			t.Fatalf("mcp-probe output missing %q:\n%s", want, text)
		}
	}

	// 2. mcp-probe with --server zenit-ops
	var fOut, fErr bytes.Buffer
	handled, code = Run([]string{"mcp-probe", repo, "--server", "zenit-ops"}, &fOut, &fErr, "1.3.0", dataDir)
	if !handled || code != 0 || !strings.Contains(fOut.String(), "64 Tools") {
		t.Fatalf("mcp-probe --server zenit-ops failed: handled=%v code=%d out=%q err=%q", handled, code, fOut.String(), fErr.String())
	}

	// 3. mcp-probe with unmatched --server filter returns exit 1
	var noMatchOut, noMatchErr bytes.Buffer
	handled, code = Run([]string{"mcp-probe", repo, "--server=nonexistent-mcp"}, &noMatchOut, &noMatchErr, "1.3.0", dataDir)
	if !handled || code != 1 {
		t.Fatalf("expected exit 1 for unmatched --server filter, got handled=%v code=%d out=%q", handled, code, noMatchOut.String())
	}

	// 4. help output documents all CLI commands and 55 MCP tools
	var helpOut, helpErr bytes.Buffer
	handled, code = Run([]string{"help"}, &helpOut, &helpErr, "1.3.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("help failed: handled=%v code=%d", handled, code)
	}
	hText := helpOut.String()
	for _, want := range []string{"env-check", "worktree", "mcp-probe", "migrate-agent", "64 Tools"} {
		if !strings.Contains(hText, want) {
			t.Fatalf("help output missing %q:\n%s", want, hText)
		}
	}
}
