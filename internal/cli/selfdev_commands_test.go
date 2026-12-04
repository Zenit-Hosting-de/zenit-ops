package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/selfdev"
)

func createSyntheticZenitOpsRepo(t *testing.T, withHarness bool, stylesCSS string) string {
	t.Helper()
	root := t.TempDir()

	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	writeFile("go.mod", "module github.com/Zenit-Hosting-de/zenit-ops\n\ngo 1.24\n")
	writeFile("cmd/zenit-ops/main.go", "package main\n\nfunc main() {}\n")
	writeFile("frontend/package.json", `{"name":"zenit-ops-frontend","version":"1.19.0"}`)
	if stylesCSS == "" {
		stylesCSS = "body { background: var(--bg); color: var(--text); }\n"
	}
	writeFile("frontend/src/styles.css", stylesCSS)
	writeFile("frontend/src/app/app.component.ts", "export class AppComponent {}\n")

	if withHarness {
		harnessFiles := []string{
			".agent/AGENTS.md",
			".agent/quality.json",
			".agent/services.json",
			".agent/browser-scenarios.json",
			".agent/mcp.json",
			".agent/rules/01-zenit-ui-tokens.md",
			".agent/rules/02-self-improvement-loop.md",
			".agent/agents/self-improver.md",
		}
		for _, rel := range harnessFiles {
			writeFile(rel, "# synthetic harness\n")
		}
	}

	return root
}

func TestSelfDev_HelpFlagsAndRootHelp(t *testing.T) {
	dataDir := t.TempDir()

	cases := []struct {
		subcmd   string
		expected string
	}{
		{"self-status", "Verwendung: zenit-ops self-status"},
		{"self-verify", "Verwendung: zenit-ops self-verify"},
		{"self-promote", "Verwendung: zenit-ops self-promote"},
		{"self-improve", "Verwendung: zenit-ops self-improve"},
	}

	for _, tc := range cases {
		var stdout, stderr bytes.Buffer
		handled, code := Run([]string{tc.subcmd, "--help"}, &stdout, &stderr, "1.19.0", dataDir)
		if !handled || code != 0 {
			t.Fatalf("%s --help failed: handled=%v code=%d stderr=%q", tc.subcmd, handled, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), tc.expected) {
			t.Fatalf("%s --help output missing %q:\n%s", tc.subcmd, tc.expected, stdout.String())
		}
	}

	// Root `help` must document self-verify, self-promote, self-improve, self-status and 80 Tools.
	var helpOut, helpErr bytes.Buffer
	handled, code := Run([]string{"help"}, &helpOut, &helpErr, "1.19.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("help failed: handled=%v code=%d stderr=%q", handled, code, helpErr.String())
	}
	hText := helpOut.String()
	for _, want := range []string{"self-status", "self-verify", "self-promote", "self-improve", "80 Tools"} {
		if !strings.Contains(hText, want) {
			t.Fatalf("help output missing %q:\n%s", want, hText)
		}
	}
}

func TestSelfDev_StatusNonRepoSyntheticAndStrict(t *testing.T) {
	dataDir := t.TempDir()

	// 1. Non-zenit-ops directory: --json returns exit 0 with isZenitOpsRepo=false
	nonRepo := t.TempDir()
	var out1, err1 bytes.Buffer
	handled, code := Run([]string{"self-status", nonRepo, "--json"}, &out1, &err1, "1.19.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("self-status on non-repo failed: handled=%v code=%d stderr=%q", handled, code, err1.String())
	}
	var st1 selfdev.Status
	if err := json.Unmarshal(out1.Bytes(), &st1); err != nil {
		t.Fatalf("unmarshal self-status json: %v\nraw=%s", err, out1.String())
	}
	if st1.IsZenitOpsRepo {
		t.Fatalf("expected isZenitOpsRepo=false for %s", nonRepo)
	}
	if st1.HarnessReady {
		t.Fatalf("expected harnessReady=false for %s", nonRepo)
	}

	// 2. Non-zenit-ops directory with --strict -> exit 1
	var outStrictNon, errStrictNon bytes.Buffer
	handled, code = Run([]string{"self-status", nonRepo, "--strict", "--json"}, &outStrictNon, &errStrictNon, "1.19.0", dataDir)
	if !handled || code != 1 {
		t.Fatalf("expected exit 1 for self-status --strict on non-repo, got handled=%v code=%d stderr=%q", handled, code, errStrictNon.String())
	}
	var stStrictNon selfdev.Status
	if err := json.Unmarshal(outStrictNon.Bytes(), &stStrictNon); err != nil {
		t.Fatalf("expected valid JSON even on --strict failure: %v\nraw=%s", err, outStrictNon.String())
	}

	// 3. Synthetic zenit-ops repo WITHOUT .agent/ harness:
	//    normal -> exit 0, --strict -> exit 1
	repoNoHarness := createSyntheticZenitOpsRepo(t, false, "")
	var out2, err2 bytes.Buffer
	handled, code = Run([]string{"self-status", repoNoHarness, "--json"}, &out2, &err2, "1.19.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("self-status on repo without harness failed: handled=%v code=%d stderr=%q", handled, code, err2.String())
	}
	var st2 selfdev.Status
	if err := json.Unmarshal(out2.Bytes(), &st2); err != nil {
		t.Fatalf("unmarshal self-status json: %v", err)
	}
	if !st2.IsZenitOpsRepo || st2.HarnessReady {
		t.Fatalf("expected isZenitOpsRepo=true and harnessReady=false, got %+v", st2)
	}

	var out2Strict, err2Strict bytes.Buffer
	handled, code = Run([]string{"self-status", repoNoHarness, "--strict"}, &out2Strict, &err2Strict, "1.19.0", dataDir)
	if !handled || code != 1 {
		t.Fatalf("expected exit 1 for self-status --strict without harness, got handled=%v code=%d", handled, code)
	}

	// 4. Synthetic zenit-ops repo WITH full .agent/ harness:
	//    --strict --json -> exit 0, text output includes key German sections
	repoReady := createSyntheticZenitOpsRepo(t, true, "")
	var out3, err3 bytes.Buffer
	handled, code = Run([]string{"self-status", repoReady, "--strict", "--json"}, &out3, &err3, "1.19.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("self-status --strict on complete synthetic repo failed: handled=%v code=%d stderr=%q", handled, code, err3.String())
	}
	var st3 selfdev.Status
	if err := json.Unmarshal(out3.Bytes(), &st3); err != nil {
		t.Fatalf("unmarshal ready status json: %v", err)
	}
	if !st3.IsZenitOpsRepo || !st3.HarnessReady {
		t.Fatalf("expected isZenitOpsRepo=true and harnessReady=true, got %+v", st3)
	}

	var textOut, textErr bytes.Buffer
	handled, code = Run([]string{"self-status", repoReady, "--port", "3333"}, &textOut, &textErr, "1.19.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("self-status text failed: handled=%v code=%d stderr=%q", handled, code, textErr.String())
	}
	text := textOut.String()
	for _, want := range []string{
		"Zenit Ops Self-Development Status:",
		"Repo-Status:",
		"Toolchain:",
		".agent/ Self-Improvement-Harness:",
		"Isolierter Dev-Stack",
		"Produktiv-Daemon:",
		"Ziel-Binary:",
		"Backup (*.prev):",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("self-status text output missing %q:\n%s", want, text)
		}
	}
}

func TestSelfDev_VerifyCSSOnlyCleanAndDirty(t *testing.T) {
	dataDir := t.TempDir()

	// 1. Clean synthetic repo -> exit 0, PASSED
	cleanRepo := createSyntheticZenitOpsRepo(t, true, "body { background: var(--bg); color: var(--text); border-color: var(--border); }\n")
	var cleanOut, cleanErr bytes.Buffer
	handled, code := Run([]string{"self-verify", cleanRepo, "--css-only", "--json"}, &cleanOut, &cleanErr, "1.19.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("self-verify --css-only clean failed: handled=%v code=%d stdout=%q stderr=%q", handled, code, cleanOut.String(), cleanErr.String())
	}
	var cleanRun selfdev.Run
	if err := json.Unmarshal(cleanOut.Bytes(), &cleanRun); err != nil {
		t.Fatalf("unmarshal clean verify run: %v\nraw=%s", err, cleanOut.String())
	}
	if cleanRun.Status != selfdev.StatusPassed {
		t.Fatalf("expected PASSED, got %q (%+v)", cleanRun.Status, cleanRun)
	}
	if len(cleanRun.Steps) != 1 || cleanRun.Steps[0].Status != selfdev.StepStatusPassed {
		t.Fatalf("expected 1 passed css-audit step, got %+v", cleanRun.Steps)
	}

	// Clean human-readable output checks [OK]
	var cleanTextOut, cleanTextErr bytes.Buffer
	handled, code = Run([]string{"self-verify", cleanRepo, "--css-only"}, &cleanTextOut, &cleanTextErr, "1.19.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("self-verify text clean failed: handled=%v code=%d stderr=%q", handled, code, cleanTextErr.String())
	}
	if !strings.Contains(cleanTextOut.String(), "[OK]") || !strings.Contains(cleanTextOut.String(), "PASSED") {
		t.Fatalf("unexpected clean text output:\n%s", cleanTextOut.String())
	}

	// 2. Dirty hex-color repo -> exit 1, FAILED
	dirtyRepo := createSyntheticZenitOpsRepo(t, true, "body { color: #ff00aa; background: var(--bg); }\n")
	var dirtyOut, dirtyErr bytes.Buffer
	handled, code = Run([]string{"self-verify", dirtyRepo, "--css-only", "--json"}, &dirtyOut, &dirtyErr, "1.19.0", dataDir)
	if !handled || code != 1 {
		t.Fatalf("expected exit 1 for dirty css repo, got handled=%v code=%d stdout=%q stderr=%q", handled, code, dirtyOut.String(), dirtyErr.String())
	}
	var dirtyRun selfdev.Run
	if err := json.Unmarshal(dirtyOut.Bytes(), &dirtyRun); err != nil {
		t.Fatalf("unmarshal dirty verify run: %v\nraw=%s", err, dirtyOut.String())
	}
	if dirtyRun.Status != selfdev.StatusFailed {
		t.Fatalf("expected FAILED, got %q", dirtyRun.Status)
	}
	if len(dirtyRun.Steps) != 1 || dirtyRun.Steps[0].Status != selfdev.StepStatusFailed || !strings.Contains(dirtyRun.Steps[0].Output, "#ff00aa") {
		t.Fatalf("expected failed css-audit step mentioning #ff00aa, got %+v", dirtyRun.Steps)
	}

	// Dirty human-readable output includes [FAIL] and snippet
	var dirtyTextOut, dirtyTextErr bytes.Buffer
	handled, code = Run([]string{"self-verify", dirtyRepo, "--css-only"}, &dirtyTextOut, &dirtyTextErr, "1.19.0", dataDir)
	if !handled || code != 1 {
		t.Fatalf("expected exit 1 for dirty text verify, got handled=%v code=%d", handled, code)
	}
	if !strings.Contains(dirtyTextOut.String(), "[FAIL]") || !strings.Contains(dirtyTextOut.String(), "#ff00aa") {
		t.Fatalf("expected [FAIL] and #ff00aa snippet in output:\n%s", dirtyTextOut.String())
	}

	// 3. Non-zenit-ops repo & invalid flag -> exit 2
	var nonRepoOut, nonRepoErr bytes.Buffer
	handled, code = Run([]string{"self-verify", t.TempDir()}, &nonRepoOut, &nonRepoErr, "1.19.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for non-zenit-ops repo, got handled=%v code=%d", handled, code)
	}

	var badFlagOut, badFlagErr bytes.Buffer
	handled, code = Run([]string{"self-verify", "--unknown-flag"}, &badFlagOut, &badFlagErr, "1.19.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for invalid flag, got handled=%v code=%d", handled, code)
	}
}

func TestSelfDev_ImproveMissingTaskAndPromoteRollbackWithoutBackup(t *testing.T) {
	dataDir := t.TempDir()

	// 1. self-improve without task argument -> exit 2
	var impOut, impErr bytes.Buffer
	handled, code := Run([]string{"self-improve"}, &impOut, &impErr, "1.19.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for self-improve without task, got handled=%v code=%d stderr=%q", handled, code, impErr.String())
	}
	if !strings.Contains(impErr.String(), "Verwendung: zenit-ops self-improve") {
		t.Fatalf("expected usage in stderr for missing task, got: %q", impErr.String())
	}

	// Invalid --max-iterations -> exit 2
	var iterOut, iterErr bytes.Buffer
	handled, code = Run([]string{"self-improve", "fix bug", "--max-iterations", "0"}, &iterOut, &iterErr, "1.19.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for --max-iterations 0, got handled=%v code=%d", handled, code)
	}

	// Non-zenit-ops repo for self-improve -> exit 2
	var impNonOut, impNonErr bytes.Buffer
	handled, code = Run([]string{"self-improve", "fix bug", "--path", t.TempDir()}, &impNonOut, &impNonErr, "1.19.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for self-improve on non-zenit-ops repo, got handled=%v code=%d stderr=%q", handled, code, impNonErr.String())
	}

	// 2. self-promote --rollback without .prev backup -> exit 1
	targetBin := filepath.Join(t.TempDir(), "zenit-ops")
	var rbOut, rbErr bytes.Buffer
	handled, code = Run([]string{"self-promote", "--rollback", "--target", targetBin, "--no-restart"}, &rbOut, &rbErr, "1.19.0", dataDir)
	if !handled || code != 1 {
		t.Fatalf("expected exit 1 for self-promote --rollback without backup, got handled=%v code=%d stdout=%q stderr=%q", handled, code, rbOut.String(), rbErr.String())
	}
	if !strings.Contains(rbErr.String(), ".prev") {
		t.Fatalf("expected .prev mention in stderr, got: %q", rbErr.String())
	}

	// 3. self-promote --rollback with existing .prev backup & --no-restart -> exit 0, RolledBack=true
	rollbackDir := t.TempDir()
	rbTarget := filepath.Join(rollbackDir, "zenit-ops")
	rbPrev := rbTarget + ".prev"
	if err := os.WriteFile(rbTarget, []byte("broken-binary"), 0o755); err != nil {
		t.Fatalf("write target binary: %v", err)
	}
	if err := os.WriteFile(rbPrev, []byte("good-backup-binary"), 0o755); err != nil {
		t.Fatalf("write backup binary: %v", err)
	}
	var rbOKOut, rbOKErr bytes.Buffer
	handled, code = Run([]string{"self-promote", "--rollback", "--target", rbTarget, "--no-restart", "--json"}, &rbOKOut, &rbOKErr, "1.19.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("expected exit 0 for self-promote --rollback --no-restart, got handled=%v code=%d stdout=%q stderr=%q", handled, code, rbOKOut.String(), rbOKErr.String())
	}
	var rbRun selfdev.Run
	if err := json.Unmarshal(rbOKOut.Bytes(), &rbRun); err != nil {
		t.Fatalf("unmarshal rollback run: %v\nraw=%s", err, rbOKOut.String())
	}
	if rbRun.Status != selfdev.StatusPassed || !rbRun.RolledBack || !rbRun.HealthOK {
		t.Fatalf("unexpected rollback run result: %+v", rbRun)
	}
	restored, err := os.ReadFile(rbTarget)
	if err != nil || string(restored) != "good-backup-binary" {
		t.Fatalf("expected restored backup contents, got %q (err=%v)", string(restored), err)
	}

	// 4. self-promote on non-zenit-ops repo -> exit 2, invalid --port -> exit 2
	var promNonOut, promNonErr bytes.Buffer
	handled, code = Run([]string{"self-promote", t.TempDir()}, &promNonOut, &promNonErr, "1.19.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for self-promote on non-zenit-ops repo, got handled=%v code=%d", handled, code)
	}

	var badPortOut, badPortErr bytes.Buffer
	handled, code = Run([]string{"self-promote", "--port", "99999"}, &badPortOut, &badPortErr, "1.19.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for invalid --port, got handled=%v code=%d", handled, code)
	}
}

func TestSelfDev_RunSummaryFormatting(t *testing.T) {
	var buf bytes.Buffer
	printSelfDevRunSummary(&buf, "Zenit Ops Self-Improve", selfdev.Run{
		ID:            "sd-test123",
		RepoPath:      "/repo/zenit-ops",
		Kind:          selfdev.KindAutoLoop,
		Status:        selfdev.StatusReadyToPromote,
		Task:          "Verbessere CLI Self-Dev Output",
		Provider:      "claude-code",
		Model:         "sonnet",
		Effort:        "high",
		Iteration:     2,
		MaxIterations: 3,
		DurationSec:   12.34,
		Steps: []selfdev.StepResult{
			{Name: "CSS & zenit-ui Token Audit", Iteration: 1, Status: selfdev.StepStatusPassed, DurationSec: 0.05},
			{Name: "Go Tests", Iteration: 1, Status: selfdev.StepStatusSkipped, DurationSec: 0.00},
		},
		BrowserResults: []selfdev.BrowserSummary{
			{Route: "/self-dev", Passed: true, Score: 96, Grade: "A", ConsoleErrors: 0, NetworkErrors: 0, Summary: "Alles sauber"},
		},
		Summary: "Alle Gates bestanden",
	})
	out := buf.String()
	for _, want := range []string{
		"READY_TO_PROMOTE",
		"Iterationen:      2/3",
		"[OK]",
		"[SKIP]",
		"[Runde 1]",
		"Browser-QA Audits (1):",
		"/self-dev",
		"Score  96/100 (Note A)",
		"zenit-ops self-promote /repo/zenit-ops",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("run summary output missing %q:\n%s", want, out)
		}
	}
}

func TestSelfDev_CompletionIncludesSelfCommands(t *testing.T) {
	dataDir := t.TempDir()
	shells := []string{"bash", "zsh", "fish", "powershell"}

	for _, shell := range shells {
		var stdout, stderr bytes.Buffer
		handled, code := Run([]string{"completion", shell}, &stdout, &stderr, "1.19.0", dataDir)
		if !handled || code != 0 {
			t.Fatalf("completion %s failed: handled=%v code=%d stderr=%q", shell, handled, code, stderr.String())
		}
		out := stdout.String()
		for _, want := range []string{"self-status", "self-verify", "self-promote", "self-improve"} {
			if !strings.Contains(out, want) {
				t.Fatalf("completion %s missing %q:\n%s", shell, want, out)
			}
		}
	}
}
