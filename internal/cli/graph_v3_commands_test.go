package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun_GraphV3GuardInitAndStrict(t *testing.T) {
	repo, _ := createGraphV2FixtureRepo(t, false)
	dataDir := t.TempDir()

	// Seed protected .claude/ and CLAUDE.md to verify strict protection during --init
	claudeMDPath := filepath.Join(repo, "CLAUDE.md")
	claudeSettingsPath := filepath.Join(repo, ".claude", "settings.json")
	if err := os.WriteFile(claudeMDPath, []byte("# Keep intact\n"), 0o644); err != nil {
		t.Fatalf("write CLAUDE.md: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(claudeSettingsPath), 0o755); err != nil {
		t.Fatalf("mkdir .claude: %v", err)
	}
	if err := os.WriteFile(claudeSettingsPath, []byte(`{"protected":true}`+"\n"), 0o644); err != nil {
		t.Fatalf("write .claude/settings.json: %v", err)
	}

	// 1. Default run + --init writes .agents/arch-rules.json and passes clean repo
	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{"graph-guard", repo, "--init", "--strict"}, &stdout, &stderr, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-guard --init --strict failed: handled=%v code=%d stderr=%q stdout=%q", handled, code, stderr.String(), stdout.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"Architektur-Regeln initialisiert:",
		"Zenit Ops Architektur-Guard (Graph v3):",
		"Status:            BESTANDEN",
		"Compliance-Score:",
		"(Note ",
		"Regeln:",
		"Architektur-Verstöße",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("graph-guard output missing %q:\n%s", want, out)
		}
	}

	rulesPath := filepath.Join(repo, ".agents", "arch-rules.json")
	if _, err := os.Stat(rulesPath); err != nil {
		t.Fatalf("expected %s to exist after --init: %v", rulesPath, err)
	}

	// Verify .claude/ and CLAUDE.md are untouched
	if got, err := os.ReadFile(claudeMDPath); err != nil || string(got) != "# Keep intact\n" {
		t.Fatalf("CLAUDE.md was altered: %q (err=%v)", string(got), err)
	}
	if got, err := os.ReadFile(claudeSettingsPath); err != nil || string(got) != "{\"protected\":true}\n" {
		t.Fatalf(".claude/settings.json was altered: %q (err=%v)", string(got), err)
	}

	// 2. Write a strict forbid_edge rule that fails on internal/auth -> internal/db
	forbidRule := `{
  "version": "1",
  "rules": [
    {
      "id": "forbid-auth-db",
      "name": "Kein direkter DB-Import aus Auth",
      "kind": "forbid_edge",
      "severity": "critical",
      "fromPattern": "internal/auth/**",
      "toPattern": "internal/db/**",
      "enabled": true
    }
  ]
}`
	if err := os.WriteFile(rulesPath, []byte(forbidRule), 0o644); err != nil {
		t.Fatalf("write custom arch-rules.json: %v", err)
	}

	// Without --strict: prints violation report and returns exit 0
	var softOut, softErr bytes.Buffer
	handled, code = Run([]string{"graph-guard", repo}, &softOut, &softErr, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-guard without --strict expected exit 0, got handled=%v code=%d stderr=%q", handled, code, softErr.String())
	}
	for _, want := range []string{
		"FEHLGESCHLAGEN",
		"forbid-auth-db",
		"Kein direkter DB-Import aus Auth",
		"Empfehlung:",
	} {
		if !strings.Contains(softOut.String(), want) {
			t.Fatalf("graph-guard soft output missing %q:\n%s", want, softOut.String())
		}
	}

	// With --strict: MUST return exit code 1 (CI-pipeline ready!)
	var strictOut, strictErr bytes.Buffer
	handled, code = Run([]string{"graph-guard", repo, "--strict"}, &strictOut, &strictErr, "1.5.0", dataDir)
	if !handled || code != 1 {
		t.Fatalf("graph-guard --strict expected exit 1 on critical violation, got handled=%v code=%d stderr=%q stdout=%q",
			handled, code, strictErr.String(), strictOut.String())
	}
	if !strings.Contains(strictOut.String(), "forbid-auth-db") {
		t.Fatalf("expected violation rule ID in strict output:\n%s", strictOut.String())
	}

	// 3. Help and flag validation
	var helpOut, helpErr bytes.Buffer
	handled, code = Run([]string{"graph-guard", "--help"}, &helpOut, &helpErr, "1.5.0", dataDir)
	if !handled || code != 0 || !strings.Contains(helpOut.String(), "zenit-ops graph-guard") {
		t.Fatalf("graph-guard --help unexpected: handled=%v code=%d out=%q", handled, code, helpOut.String())
	}

	var badOut, badErr bytes.Buffer
	handled, code = Run([]string{"graph-guard", "--unknown-flag"}, &badOut, &badErr, "1.5.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for unknown flag, got handled=%v code=%d", handled, code)
	}
}

func TestRun_GraphV3ExportFormats(t *testing.T) {
	repo, _ := createGraphV2FixtureRepo(t, false)
	dataDir := t.TempDir()

	// 1. Default Mermaid export (clean, pipe-friendly stdout starting with flowchart LR)
	var mmdOut, mmdErr bytes.Buffer
	handled, code := Run([]string{"graph-export", repo, "--format", "mermaid", "--max-nodes", "30", "--cluster", "subsystem"}, &mmdOut, &mmdErr, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-export mermaid failed: handled=%v code=%d stderr=%q", handled, code, mmdErr.String())
	}
	if !strings.HasPrefix(mmdOut.String(), "flowchart LR\n") {
		t.Fatalf("expected clean pipe-friendly Mermaid stdout starting with 'flowchart LR', got:\n%s", mmdOut.String())
	}

	// 2. Graphviz DOT export clustered by community
	var dotOut, dotErr bytes.Buffer
	handled, code = Run([]string{"graph-export", repo, "--format=dot", "--cluster=community", "--max-nodes=25"}, &dotOut, &dotErr, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-export dot failed: handled=%v code=%d stderr=%q", handled, code, dotErr.String())
	}
	if !strings.HasPrefix(dotOut.String(), "digraph ZenitCodeGraph {") {
		t.Fatalf("expected DOT digraph on stdout, got:\n%s", dotOut.String())
	}

	// 3. Markdown Architecture Digest with --focus and --hops
	var mdOut, mdErr bytes.Buffer
	handled, code = Run([]string{
		"graph-export", repo,
		"--format", "markdown",
		"--focus", "internal/auth/service.go",
		"--hops", "2",
		"--cluster", "none",
	}, &mdOut, &mdErr, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-export markdown failed: handled=%v code=%d stderr=%q", handled, code, mdErr.String())
	}
	for _, want := range []string{"# Architecture Digest", "internal/auth/service.go"} {
		if !strings.Contains(mdOut.String(), want) {
			t.Fatalf("graph-export markdown missing %q:\n%s", want, mdOut.String())
		}
	}

	// 4. Subsystem filter
	var subOut, subErr bytes.Buffer
	handled, code = Run([]string{"graph-export", repo, "--subsystem", "internal/auth"}, &subOut, &subErr, "1.5.0", dataDir)
	if !handled || code != 0 || !strings.Contains(subOut.String(), "flowchart LR") {
		t.Fatalf("graph-export --subsystem failed: handled=%v code=%d stderr=%q out=%q", handled, code, subErr.String(), subOut.String())
	}

	// 5. Validation & help
	var helpOut, helpErr bytes.Buffer
	handled, code = Run([]string{"graph-export", "--help"}, &helpOut, &helpErr, "1.5.0", dataDir)
	if !handled || code != 0 || !strings.Contains(helpOut.String(), "zenit-ops graph-export") {
		t.Fatalf("graph-export --help unexpected: handled=%v code=%d out=%q", handled, code, helpOut.String())
	}

	var badFmtOut, badFmtErr bytes.Buffer
	handled, code = Run([]string{"graph-export", repo, "--format", "svg"}, &badFmtOut, &badFmtErr, "1.5.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for invalid format, got handled=%v code=%d", handled, code)
	}

	var badClusterOut, badClusterErr bytes.Buffer
	handled, code = Run([]string{"graph-export", repo, "--cluster", "bogus"}, &badClusterOut, &badClusterErr, "1.5.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for invalid cluster, got handled=%v code=%d", handled, code)
	}
}

func TestRun_GraphV3History(t *testing.T) {
	repo, _ := createGraphV2FixtureRepo(t, true)
	dataDir := t.TempDir()

	// 1. First run records initial checkpoint and prints table
	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{"graph-history", repo, "--limit", "10"}, &stdout, &stderr, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-history failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"Zenit Ops Architektur-Historie (Graph v3):",
		"Checkpoints:  1",
		"Trend:",
		"Zeitpunkt",
		"SHA",
		"Health",
		"Zyklen",
		"Knoten/Kanten",
		"Cache-Hit",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("graph-history output missing %q:\n%s", want, out)
		}
	}

	// 2. Add a new Go file, refresh graph, and run graph-history again -> delta baseline present
	newFile := filepath.Join(repo, "internal", "metrics", "collector.go")
	if err := os.MkdirAll(filepath.Dir(newFile), 0o755); err != nil {
		t.Fatalf("mkdir metrics: %v", err)
	}
	if err := os.WriteFile(newFile, []byte("package metrics\n\nfunc Inc(name string) {}\n"), 0o644); err != nil {
		t.Fatalf("write collector.go: %v", err)
	}

	var buildOut, buildErr bytes.Buffer
	handled, code = Run([]string{"graph", repo, "--quiet"}, &buildOut, &buildErr, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph rebuild failed: handled=%v code=%d stderr=%q", handled, code, buildErr.String())
	}

	var hist2Out, hist2Err bytes.Buffer
	handled, code = Run([]string{"graph-history", repo, "--limit=5"}, &hist2Out, &hist2Err, "1.5.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("second graph-history failed: handled=%v code=%d stderr=%q", handled, code, hist2Err.String())
	}
	out2 := hist2Out.String()
	if !strings.Contains(out2, "Checkpoints:  2") || !strings.Contains(out2, "Delta:") {
		t.Fatalf("expected 2 checkpoints with Delta summary after adding file:\n%s", out2)
	}

	// 3. Help and invalid limit
	var helpOut, helpErr bytes.Buffer
	handled, code = Run([]string{"graph-history", "--help"}, &helpOut, &helpErr, "1.5.0", dataDir)
	if !handled || code != 0 || !strings.Contains(helpOut.String(), "zenit-ops graph-history") {
		t.Fatalf("graph-history --help unexpected: handled=%v code=%d out=%q", handled, code, helpOut.String())
	}

	var badOut, badErr bytes.Buffer
	handled, code = Run([]string{"graph-history", repo, "--limit", "0"}, &badOut, &badErr, "1.5.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for --limit 0, got handled=%v code=%d", handled, code)
	}
}

func TestRun_GraphV3HelpDocumentsCommandsAnd38Tools(t *testing.T) {
	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{"help"}, &stdout, &stderr, "1.5.0", t.TempDir())
	if !handled || code != 0 {
		t.Fatalf("help failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"zenit-ops graph-guard",
		"zenit-ops graph-export",
		"zenit-ops graph-history",
		"38 Tools",
		"Graph Intelligence v2",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("help output missing %q:\n%s", want, out)
		}
	}
}
