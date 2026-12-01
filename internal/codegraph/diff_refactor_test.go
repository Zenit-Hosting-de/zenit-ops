package codegraph

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func diffRefactorRunGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Zenit Test",
		"GIT_AUTHOR_EMAIL=test@zenit.local",
		"GIT_COMMITTER_NAME=Zenit Test",
		"GIT_COMMITTER_EMAIL=test@zenit.local",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\noutput: %s", args, err, string(out))
	}
}

func diffRefactorWriteFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestComputeGitArchDiff_MultiCommitAndUncommitted(t *testing.T) {
	tmpDir := t.TempDir()
	diffRefactorRunGit(t, tmpDir, "init")

	// Commit v1
	diffRefactorWriteFile(t, tmpDir, "go.mod", "module example.com/archdiff\n\ngo 1.22\n")
	diffRefactorWriteFile(t, tmpDir, "internal/api/handler.go", `package api

import "net/http"

func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/users", HandleUsers)
	mux.HandleFunc("DELETE /api/v1/legacy", LegacyHandler)
}

func HandleUsers(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func LegacyHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusGone)
}
`)
	diffRefactorWriteFile(t, tmpDir, "internal/old/obsolete.go", `package old

func ObsoleteFunc() string {
	return "bye"
}
`)
	diffRefactorWriteFile(t, tmpDir, "web/app/helper.ts", `export function formatUser(name: string): string {
	return name.trim();
}
`)
	diffRefactorWriteFile(t, tmpDir, "web/app/user.service.ts", `import { formatUser } from './helper';

export class UserService {
	getName(n: string): string {
		return formatUser(n);
	}
}
`)
	diffRefactorWriteFile(t, tmpDir, ".claude/secret.go", `package secret
func HiddenClaudeFunc() {}
`)

	diffRefactorRunGit(t, tmpDir, "add", ".")
	diffRefactorRunGit(t, tmpDir, "commit", "-m", "v1 initial")

	// Commit v2: modify Go + TS files, add Go file, delete Go file, touch protected/lockfile
	diffRefactorWriteFile(t, tmpDir, "internal/api/handler.go", `package api

import (
	"net/http"
	"strings"
)

func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/users", HandleUsers)
	mux.HandleFunc("POST /api/v1/users", CreateUser)
}

func HandleUsers(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "users") {
		for i := 0; i < 2; i++ {
			if i == 1 || r.Header.Get("X-Debug") != "" {
				w.WriteHeader(http.StatusOK)
			}
		}
	}
}

func CreateUser(w http.ResponseWriter, r *http.Request) {
	if r.Body == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusCreated)
}
`)
	if err := os.Remove(filepath.Join(tmpDir, "internal", "old", "obsolete.go")); err != nil {
		t.Fatalf("remove obsolete.go: %v", err)
	}
	diffRefactorWriteFile(t, tmpDir, "internal/api/validator.go", `package api

func ValidateUser(name string) bool {
	return len(name) > 0
}
`)
	diffRefactorWriteFile(t, tmpDir, "web/app/user.service.ts", `import { formatUser } from './helper';

export class UserService {
	getName(n: string): string {
		return formatUser(n);
	}
}

export function fetchProfile(id: string): string {
	if (id.length > 0) {
		return formatUser(id);
	}
	return '';
}
`)
	diffRefactorWriteFile(t, tmpDir, ".claude/secret.go", `package secret
func HiddenClaudeFunc() {}
func HiddenClaudeFuncV2() {}
`)
	diffRefactorWriteFile(t, tmpDir, "package-lock.json", `{"name":"demo","lockfileVersion":3}`)

	diffRefactorRunGit(t, tmpDir, "add", "-A")
	diffRefactorRunGit(t, tmpDir, "commit", "-m", "v2 feature changes")

	// Add an untracked Go file in working tree (must also be picked up for HEAD~1)
	diffRefactorWriteFile(t, tmpDir, "internal/api/extra.go", `package api

func ExtraHelper() int {
	return 42
}
`)

	g, err := BuildGraph(tmpDir)
	if err != nil {
		t.Fatalf("BuildGraph failed: %v", err)
	}

	report, err := ComputeGitArchDiff(g, tmpDir, "HEAD~1")
	if err != nil {
		t.Fatalf("ComputeGitArchDiff failed: %v", err)
	}

	if report.BaseRef != "HEAD~1" {
		t.Fatalf("expected BaseRef HEAD~1, got %q", report.BaseRef)
	}
	if report.BaseCommit == "" || report.HeadCommit == "" || report.BaseCommit == report.HeadCommit {
		t.Fatalf("expected distinct non-empty commits, got base=%q head=%q", report.BaseCommit, report.HeadCommit)
	}
	if report.AddedFiles != 2 { // validator.go + untracked extra.go
		t.Fatalf("expected 2 added files, got %d (deltas=%+v)", report.AddedFiles, report.FileDeltas)
	}
	if report.ModifiedFiles != 2 { // handler.go + user.service.ts
		t.Fatalf("expected 2 modified files, got %d (deltas=%+v)", report.ModifiedFiles, report.FileDeltas)
	}
	if report.DeletedFiles != 1 { // obsolete.go
		t.Fatalf("expected 1 deleted file, got %d (deltas=%+v)", report.DeletedFiles, report.FileDeltas)
	}
	if report.ChangedFiles != 5 {
		t.Fatalf("expected 5 changed files, got %d", report.ChangedFiles)
	}

	// Verify .claude/ and lockfiles were skipped
	deltaByFile := make(map[string]ArchDiffFileDelta, len(report.FileDeltas))
	for _, fd := range report.FileDeltas {
		if strings.Contains(fd.File, ".claude") || strings.HasSuffix(fd.File, "package-lock.json") {
			t.Fatalf("protected or lockfile leaked into FileDeltas: %s", fd.File)
		}
		deltaByFile[fd.File] = fd
	}

	handlerDelta, ok := deltaByFile["internal/api/handler.go"]
	if !ok {
		t.Fatalf("missing delta for internal/api/handler.go")
	}
	if !slices.Contains(handlerDelta.AddedSymbols, "CreateUser") {
		t.Errorf("expected CreateUser in AddedSymbols, got %v", handlerDelta.AddedSymbols)
	}
	if !slices.Contains(handlerDelta.RemovedSymbols, "LegacyHandler") {
		t.Errorf("expected LegacyHandler in RemovedSymbols, got %v", handlerDelta.RemovedSymbols)
	}
	if !slices.Contains(handlerDelta.AddedImports, "strings") {
		t.Errorf("expected strings in AddedImports, got %v", handlerDelta.AddedImports)
	}
	if handlerDelta.ComplexityDelta <= 0 {
		t.Errorf("expected positive ComplexityDelta on handler.go, got %d (before=%d after=%d)",
			handlerDelta.ComplexityDelta, handlerDelta.ComplexityBefore, handlerDelta.ComplexityAfter)
	}

	obsoleteDelta, ok := deltaByFile["internal/old/obsolete.go"]
	if !ok || obsoleteDelta.Status != "deleted" {
		t.Fatalf("expected deleted delta for internal/old/obsolete.go, got %+v", obsoleteDelta)
	}
	if !slices.Contains(obsoleteDelta.RemovedSymbols, "ObsoleteFunc") {
		t.Errorf("expected ObsoleteFunc in RemovedSymbols, got %v", obsoleteDelta.RemovedSymbols)
	}

	if !slices.Contains(report.NewRoutes, "POST /api/v1/users") {
		t.Errorf("expected POST /api/v1/users in NewRoutes, got %v", report.NewRoutes)
	}
	if !slices.Contains(report.RemovedRoutes, "DELETE /api/v1/legacy") {
		t.Errorf("expected DELETE /api/v1/legacy in RemovedRoutes, got %v", report.RemovedRoutes)
	}
	if report.RiskScore <= 0 || report.RiskScore > 100 {
		t.Errorf("expected RiskScore in 1..100, got %d", report.RiskScore)
	}
	if report.RiskLevel != "low" && report.RiskLevel != "medium" && report.RiskLevel != "high" {
		t.Errorf("unexpected RiskLevel: %q", report.RiskLevel)
	}
	if report.Summary == "" {
		t.Errorf("expected non-empty German summary")
	}

	// Verify JSON has no null slices
	rawJSON, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if strings.Contains(string(rawJSON), ":null") {
		t.Errorf("JSON output must not contain null slices: %s", string(rawJSON))
	}

	// Default empty baseRef should behave identically to HEAD~1
	defaultReport, err := ComputeGitArchDiff(g, tmpDir, "")
	if err != nil {
		t.Fatalf("ComputeGitArchDiff with empty baseRef failed: %v", err)
	}
	if defaultReport.ChangedFiles != report.ChangedFiles {
		t.Errorf("default baseRef ChangedFiles=%d != HEAD~1 ChangedFiles=%d", defaultReport.ChangedFiles, report.ChangedFiles)
	}
}

func TestComputeGitArchDiff_SingleCommitFallback(t *testing.T) {
	tmpDir := t.TempDir()
	diffRefactorRunGit(t, tmpDir, "init")

	diffRefactorWriteFile(t, tmpDir, "go.mod", "module example.com/single\n\ngo 1.22\n")
	diffRefactorWriteFile(t, tmpDir, "main.go", "package main\n\nfunc main() {}\n")
	diffRefactorRunGit(t, tmpDir, "add", ".")
	diffRefactorRunGit(t, tmpDir, "commit", "-m", "only commit")

	// Uncommitted modification in working tree
	diffRefactorWriteFile(t, tmpDir, "main.go", "package main\n\nfunc main() {}\nfunc Helper() {}\n")

	g, err := BuildGraph(tmpDir)
	if err != nil {
		t.Fatalf("BuildGraph failed: %v", err)
	}

	report, err := ComputeGitArchDiff(g, tmpDir, "")
	if err != nil {
		t.Fatalf("expected graceful fallback on single-commit repo, got error: %v", err)
	}
	if report.BaseRef != "HEAD" {
		t.Errorf("expected fallback BaseRef HEAD, got %q", report.BaseRef)
	}
	if report.ModifiedFiles != 1 || report.AddedSymbols < 1 {
		t.Errorf("expected uncommitted Helper addition detected, got %+v", report)
	}
}

func TestComputeGitArchDiff_RejectsUnsafeAndNonexistentRefs(t *testing.T) {
	tmpDir := t.TempDir()
	diffRefactorRunGit(t, tmpDir, "init")
	diffRefactorWriteFile(t, tmpDir, "main.go", "package main\nfunc main() {}\n")
	diffRefactorRunGit(t, tmpDir, "add", ".")
	diffRefactorRunGit(t, tmpDir, "commit", "-m", "init")

	unsafeRefs := []string{
		"--exec=evil",
		"-n",
		"HEAD..main",
		"main; rm -rf /",
		"main branch",
		"../etc/passwd",
		"$(whoami)",
		"HEAD`id`",
	}
	for _, ref := range unsafeRefs {
		if _, err := ComputeGitArchDiff(nil, tmpDir, ref); err == nil {
			t.Errorf("expected unsafe ref %q to be rejected", ref)
		}
	}

	if _, err := ComputeGitArchDiff(nil, tmpDir, "nonexistent-branch-xyz"); err == nil {
		t.Errorf("expected nonexistent explicit ref to return error")
	}
}

func TestComputeGitArchDiff_CycleDetection(t *testing.T) {
	tmpDir := t.TempDir()
	diffRefactorRunGit(t, tmpDir, "init")

	diffRefactorWriteFile(t, tmpDir, "web/a.ts", "import { bFn } from './b';\nexport function aFn() { return bFn(); }\n")
	diffRefactorWriteFile(t, tmpDir, "web/b.ts", "export function bFn() { return 1; }\n")
	diffRefactorRunGit(t, tmpDir, "add", ".")
	diffRefactorRunGit(t, tmpDir, "commit", "-m", "v1 acyclic")

	// Introduce cycle: b.ts now imports a.ts
	diffRefactorWriteFile(t, tmpDir, "web/b.ts", "import { aFn } from './a';\nexport function bFn() { return aFn(); }\n")
	diffRefactorRunGit(t, tmpDir, "add", ".")
	diffRefactorRunGit(t, tmpDir, "commit", "-m", "v2 introduce cycle")

	g, err := BuildGraph(tmpDir)
	if err != nil {
		t.Fatalf("BuildGraph failed: %v", err)
	}

	report, err := ComputeGitArchDiff(g, tmpDir, "HEAD~1")
	if err != nil {
		t.Fatalf("ComputeGitArchDiff failed: %v", err)
	}
	if report.NewCycles < 1 {
		t.Errorf("expected at least 1 new cycle detected, got NewCycles=%d", report.NewCycles)
	}
}

func TestRefactorPreview_WholeWordAndRenamePreview(t *testing.T) {
	tmpDir := t.TempDir()

	diffRefactorWriteFile(t, tmpDir, "go.mod", "module example.com/refactor\n\ngo 1.22\n")
	diffRefactorWriteFile(t, tmpDir, "internal/calc/calc.go", `package calc

func MyFunc(x int) int {
	return x + 1
}

func MyFuncExtended(x int) int {
	return MyFunc(x) * 2
}

func ExistingHelper() int {
	return 99
}
`)
	diffRefactorWriteFile(t, tmpDir, "internal/app/service.go", `package app

import "example.com/refactor/internal/calc"

func RunService(v int) int {
	localVarInCaller := 10
	a := calc.MyFunc(v)
	b := calc.MyFuncExtended(v)
	return a + b + localVarInCaller
}
`)
	diffRefactorWriteFile(t, tmpDir, "internal/calc/calc_test.go", `package calc

import "testing"

func TestMyFunc(t *testing.T) {
	if got := MyFunc(2); got != 3 {
		t.Fatalf("got %d", got)
	}
}
`)
	diffRefactorWriteFile(t, tmpDir, ".claude/notes.go", `package notes
// MyFunc should never be scanned inside .claude/
func Note() { MyFunc(1) }
`)

	g, err := BuildGraph(tmpDir)
	if err != nil {
		t.Fatalf("BuildGraph failed: %v", err)
	}

	// Inject a synthetic .claude node to verify PreviewSymbolRefactor independently enforces protection.
	g.Nodes = append(g.Nodes, GraphNode{
		ID:        ".claude/notes.go",
		Label:     "notes.go",
		Kind:      "file",
		Language:  "go",
		File:      ".claude/notes.go",
		Subsystem: ".claude",
	})

	preview := PreviewSymbolRefactor(g, nil, tmpDir, "MyFunc", "ComputeNext")

	if preview.Symbol != "MyFunc" || preview.NewName != "ComputeNext" {
		t.Fatalf("unexpected symbol/newName: %+v", preview)
	}
	if preview.DefinedIn != "internal/calc/calc.go" {
		t.Errorf("expected DefinedIn=internal/calc/calc.go, got %q", preview.DefinedIn)
	}
	if preview.DefinedLine != 3 {
		t.Errorf("expected DefinedLine=3, got %d", preview.DefinedLine)
	}
	if preview.Kind != "func" {
		t.Errorf("expected Kind=func, got %q", preview.Kind)
	}
	if preview.Subsystem != "internal/calc" {
		t.Errorf("expected Subsystem=internal/calc, got %q", preview.Subsystem)
	}
	if preview.NameConflict {
		t.Errorf("did not expect NameConflict for ComputeNext, got: %s", preview.ConflictDetail)
	}

	// Exact occurrences:
	// 1) internal/calc/calc.go:3 (def)
	// 2) internal/calc/calc.go:8 (call inside MyFuncExtended)
	// 3) internal/app/service.go:7 (call calc.MyFunc)
	// 4) internal/calc/calc_test.go:6 (call MyFunc(2); NOT TestMyFunc!)
	if preview.TotalReferences != 4 {
		t.Fatalf("expected exactly 4 whole-word references (excluding MyFuncExtended, TestMyFunc, .claude), got %d: %+v",
			preview.TotalReferences, preview.Occurrences)
	}
	if preview.AffectedFiles != 3 {
		t.Errorf("expected 3 affected files, got %d", preview.AffectedFiles)
	}
	if preview.AffectedTestFiles != 1 {
		t.Errorf("expected 1 affected test file, got %d", preview.AffectedTestFiles)
	}

	defCount := 0
	testCount := 0
	for _, occ := range preview.Occurrences {
		if strings.Contains(occ.File, ".claude") {
			t.Fatalf(".claude file leaked into Occurrences: %+v", occ)
		}
		if strings.Contains(occ.Snippet, "MyFuncExtended") || strings.Contains(occ.Snippet, "TestMyFunc") {
			t.Fatalf("partial identifier match leaked into Occurrences: %+v", occ)
		}
		if occ.IsDefinition {
			defCount++
		}
		if occ.IsTest {
			testCount++
		}
		if !strings.Contains(occ.PreviewLine, "ComputeNext") {
			t.Errorf("expected PreviewLine to contain ComputeNext, got %q", occ.PreviewLine)
		}
		if len(refactorFindWholeWordCols(occ.PreviewLine, "MyFunc")) > 0 {
			t.Errorf("expected PreviewLine to replace whole-word MyFunc, got %q", occ.PreviewLine)
		}
	}
	if defCount != 1 {
		t.Errorf("expected 1 definition occurrence, got %d", defCount)
	}
	if testCount != 1 {
		t.Errorf("expected 1 test occurrence, got %d", testCount)
	}
	if !slices.Contains(preview.RecommendedTests, "internal/calc/calc_test.go") {
		t.Errorf("expected internal/calc/calc_test.go in RecommendedTests, got %v", preview.RecommendedTests)
	}
	if !slices.Contains(preview.BlastRadiusFiles, "internal/app/service.go") {
		t.Errorf("expected internal/app/service.go in BlastRadiusFiles, got %v", preview.BlastRadiusFiles)
	}
	for _, f := range preview.BlastRadiusFiles {
		if strings.Contains(f, ".claude") {
			t.Errorf(".claude path leaked into BlastRadiusFiles: %s", f)
		}
	}

	// Name conflict against an existing defined symbol in the same file/subsystem
	conflictDef := PreviewSymbolRefactor(g, BuildIndex(g), tmpDir, "MyFunc", "ExistingHelper")
	if !conflictDef.NameConflict {
		t.Fatalf("expected NameConflict when renaming MyFunc to ExistingHelper")
	}
	if conflictDef.ConflictDetail == "" {
		t.Errorf("expected non-empty German ConflictDetail")
	}
	if conflictDef.RiskLevel != "high" || conflictDef.RiskScore < 70 {
		t.Errorf("expected high risk on NameConflict, got level=%s score=%d", conflictDef.RiskLevel, conflictDef.RiskScore)
	}

	// Name conflict against an identifier already used in an affected caller file
	conflictIdent := PreviewSymbolRefactor(g, BuildIndex(g), tmpDir, "MyFunc", "localVarInCaller")
	if !conflictIdent.NameConflict {
		t.Fatalf("expected NameConflict when renaming MyFunc to identifier already used in caller file")
	}
	if conflictIdent.RiskLevel != "high" {
		t.Errorf("expected high risk on identifier conflict, got %s", conflictIdent.RiskLevel)
	}
}

func TestRefactorPreview_EdgeCasesAndOccurrenceCap(t *testing.T) {
	// Empty symbol returns graceful report with non-nil slices
	empty := PreviewSymbolRefactor(nil, nil, "", "   ", "")
	if empty.Occurrences == nil || empty.BlastRadiusFiles == nil || empty.RecommendedTests == nil {
		t.Fatalf("expected non-nil slices for empty symbol report: %+v", empty)
	}
	if empty.Summary == "" {
		t.Errorf("expected German summary for empty symbol")
	}

	// Verify 250 occurrence cap while preserving exact TotalReferences count
	tmpDir := t.TempDir()
	var sb strings.Builder
	sb.WriteString("package hot\n\nfunc HotSym() int { return 1 }\n\nfunc ManyCalls() int {\n\tsum := 0\n")
	for i := 0; i < 299; i++ {
		sb.WriteString("\tsum += HotSym()\n")
	}
	sb.WriteString("\treturn sum\n}\n")
	diffRefactorWriteFile(t, tmpDir, "internal/hot/hot.go", sb.String())

	g, err := BuildGraph(tmpDir)
	if err != nil {
		t.Fatalf("BuildGraph failed: %v", err)
	}

	preview := PreviewSymbolRefactor(g, BuildIndex(g), tmpDir, "HotSym", "CoolSym")
	if preview.TotalReferences != 300 {
		t.Errorf("expected TotalReferences=300, got %d", preview.TotalReferences)
	}
	if len(preview.Occurrences) != 250 {
		t.Errorf("expected Occurrences capped at 250, got %d", len(preview.Occurrences))
	}
	if preview.RiskLevel != "high" {
		t.Errorf("expected high risk for 300 references, got %q", preview.RiskLevel)
	}

	rawJSON, err := json.Marshal(preview)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if strings.Contains(string(rawJSON), ":null") {
		t.Errorf("JSON output must not contain null slices: %s", string(rawJSON))
	}
}
