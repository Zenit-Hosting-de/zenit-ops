package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func createGraphV4FullstackFixture(t *testing.T, includeBrokenCall bool) string {
	t.Helper()
	repo := t.TempDir()

	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	writeFile("go.mod", "module example.com/graphv4cli\n\ngo 1.24.0\n")
	writeFile("internal/db/store.go", `package db

type Store struct{}

func NewStore() *Store { return &Store{} }

func (s *Store) FindUsers() []string { return []string{"alice"} }
`)
	writeFile("internal/auth/service.go", `package auth

import "example.com/graphv4cli/internal/db"

type Service struct {
	store *db.Store
}

func NewService(store *db.Store) *Service {
	return &Service{store: store}
}

func (s *Service) Verify(user string) bool {
	return user != "" && len(s.store.FindUsers()) > 0
}
`)
	writeFile("internal/api/routes.go", `package api

import (
	"net/http"
	"example.com/graphv4cli/internal/auth"
)

func Register(mux *http.ServeMux, svc *auth.Service) {
	mux.HandleFunc("GET /api/users", func(w http.ResponseWriter, r *http.Request) {
		_ = svc.Verify("alice")
	})
	mux.HandleFunc("GET /api/admin/unused", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}
`)
	writeFile("cmd/app/main.go", `package main

import (
	"net/http"
	"example.com/graphv4cli/internal/api"
	"example.com/graphv4cli/internal/auth"
	"example.com/graphv4cli/internal/db"
)

func main() {
	mux := http.NewServeMux()
	api.Register(mux, auth.NewService(db.NewStore()))
}
`)

	frontendAPI := `export async function getUsers() {
  return fetch('/api/users');
}
`
	if includeBrokenCall {
		frontendAPI += `
export async function getBroken() {
  return fetch('/api/does-not-exist');
}
`
	}
	writeFile("frontend/src/api.ts", frontendAPI)

	return repo
}

func TestRun_GraphV4QueryAndPresets(t *testing.T) {
	repo := createGraphV4FullstackFixture(t, false)
	dataDir := t.TempDir()

	// 1. --presets lists all 8 GQL presets without needing a query
	var pOut, pErr bytes.Buffer
	handled, code := Run([]string{"graph-query", "--presets"}, &pOut, &pErr, "1.6.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-query --presets failed: handled=%v code=%d stderr=%q", handled, code, pErr.String())
	}
	pText := pOut.String()
	for _, want := range []string{
		"Presets (8)",
		"untested-hotspots",
		"unused-routes",
		"complex-files",
		"top-pagerank",
		"cycle-nodes",
		"churn-hotspots",
		"orphans",
		"api-callers",
	} {
		if !strings.Contains(pText, want) {
			t.Fatalf("graph-query --presets missing %q:\n%s", want, pText)
		}
	}

	// 2. Execute structured GQL query and verify aligned German table + µs timing
	var qOut, qErr bytes.Buffer
	handled, code = Run([]string{"graph-query", repo, "kind:file sort:pagerank limit:10"}, &qOut, &qErr, "1.6.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-query failed: handled=%v code=%d stderr=%q", handled, code, qErr.String())
	}
	qText := qOut.String()
	for _, want := range []string{
		"Zenit Ops Graph Query (GQL v4):",
		"Ausführungszeit:",
		"µs",
		"NODE",
		"KIND",
		"SUBSYSTEM",
		"PR",
		"DEG",
		"COMPLEXITY",
		"internal/auth/service.go",
	} {
		if !strings.Contains(qText, want) {
			t.Fatalf("graph-query output missing %q:\n%s", want, qText)
		}
	}

	// 3. Help and validation errors
	var helpOut, helpErr bytes.Buffer
	handled, code = Run([]string{"graph-query", "--help"}, &helpOut, &helpErr, "1.6.0", dataDir)
	if !handled || code != 0 || !strings.Contains(helpOut.String(), "zenit-ops graph-query") {
		t.Fatalf("graph-query --help unexpected: handled=%v code=%d out=%q", handled, code, helpOut.String())
	}

	var emptyOut, emptyErr bytes.Buffer
	handled, code = Run([]string{"graph-query"}, &emptyOut, &emptyErr, "1.6.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 when query and --presets are both omitted, got handled=%v code=%d", handled, code)
	}

	var badGQLOut, badGQLErr bytes.Buffer
	handled, code = Run([]string{"graph-query", repo, "degree:>notanumber"}, &badGQLOut, &badGQLErr, "1.6.0", dataDir)
	if !handled || code != 2 || !strings.Contains(badGQLErr.String(), "Fehler") {
		t.Fatalf("expected exit 2 on invalid GQL expression, got handled=%v code=%d stderr=%q", handled, code, badGQLErr.String())
	}
}

func TestRun_GraphV4ContractsAndStrict(t *testing.T) {
	dataDir := t.TempDir()

	// 1. Repo with broken frontend call + unused backend route + matched contract
	brokenRepo := createGraphV4FullstackFixture(t, true)

	// Without --strict -> exit 0, prints coverage, grade, broken, unused, matched
	var softOut, softErr bytes.Buffer
	handled, code := Run([]string{"graph-contracts", brokenRepo}, &softOut, &softErr, "1.6.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-contracts without --strict failed: handled=%v code=%d stderr=%q", handled, code, softErr.String())
	}
	softText := softOut.String()
	for _, want := range []string{
		"Zenit Ops API-Contract-Drift (Graph v4):",
		"Contract-Coverage:",
		"(Note ",
		"Defekte Frontend-Aufrufe",
		"/api/does-not-exist",
		"Ungenutzte Backend-Routen",
		"/api/admin/unused",
		"Gematchte Contracts",
		"/api/users",
	} {
		if !strings.Contains(softText, want) {
			t.Fatalf("graph-contracts output missing %q:\n%s", want, softText)
		}
	}

	// With --strict on broken frontend call -> MUST exit 1!
	var strictOut, strictErr bytes.Buffer
	handled, code = Run([]string{"graph-contracts", brokenRepo, "--strict"}, &strictOut, &strictErr, "1.6.0", dataDir)
	if !handled || code != 1 {
		t.Fatalf("graph-contracts --strict expected exit 1 on broken frontend call, got handled=%v code=%d stderr=%q stdout=%q",
			handled, code, strictErr.String(), strictOut.String())
	}
	if !strings.Contains(strictOut.String(), "/api/does-not-exist") {
		t.Fatalf("expected broken call path in strict output:\n%s", strictOut.String())
	}

	// 2. Clean repo (no broken calls) with --strict -> exit 0!
	cleanRepo := createGraphV4FullstackFixture(t, false)
	var cleanOut, cleanErr bytes.Buffer
	handled, code = Run([]string{"graph-contracts", cleanRepo, "--strict"}, &cleanOut, &cleanErr, "1.6.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-contracts --strict expected exit 0 when no broken calls exist, got handled=%v code=%d stderr=%q stdout=%q",
			handled, code, cleanErr.String(), cleanOut.String())
	}

	// 3. Help and invalid flag
	var helpOut, helpErr bytes.Buffer
	handled, code = Run([]string{"graph-contracts", "--help"}, &helpOut, &helpErr, "1.6.0", dataDir)
	if !handled || code != 0 || !strings.Contains(helpOut.String(), "zenit-ops graph-contracts") {
		t.Fatalf("graph-contracts --help unexpected: handled=%v code=%d out=%q", handled, code, helpOut.String())
	}

	var badOut, badErr bytes.Buffer
	handled, code = Run([]string{"graph-contracts", "--unknown-flag"}, &badOut, &badErr, "1.6.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for unknown flag, got handled=%v code=%d", handled, code)
	}
}

func TestRun_GraphV4Plan(t *testing.T) {
	repo := createGraphV4FullstackFixture(t, false)
	dataDir := t.TempDir()

	// 1. Valid task plan with --focus and --steps
	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{
		"graph-plan", repo,
		"--task", "Extend user authentication and API endpoint",
		"--focus", "internal/auth/service.go,internal/api/routes.go",
		"--steps", "8",
	}, &stdout, &stderr, "1.6.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-plan failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"# Ausführungsplan: Extend user authentication and API endpoint",
		"**Risikostufe:**",
		"internal/auth/service.go",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("graph-plan output missing %q:\n%s", want, out)
		}
	}

	// 2. Missing --task -> exit 2
	var noTaskOut, noTaskErr bytes.Buffer
	handled, code = Run([]string{"graph-plan", repo}, &noTaskOut, &noTaskErr, "1.6.0", dataDir)
	if !handled || code != 2 || !strings.Contains(noTaskErr.String(), "--task") {
		t.Fatalf("expected exit 2 when --task is missing, got handled=%v code=%d stderr=%q", handled, code, noTaskErr.String())
	}

	// 3. Invalid --steps -> exit 2
	var badStepsOut, badStepsErr bytes.Buffer
	handled, code = Run([]string{"graph-plan", repo, "--task", "Fix bug", "--steps", "0"}, &badStepsOut, &badStepsErr, "1.6.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for --steps 0, got handled=%v code=%d", handled, code)
	}

	// 4. Help
	var helpOut, helpErr bytes.Buffer
	handled, code = Run([]string{"graph-plan", "--help"}, &helpOut, &helpErr, "1.6.0", dataDir)
	if !handled || code != 0 || !strings.Contains(helpOut.String(), "zenit-ops graph-plan") {
		t.Fatalf("graph-plan --help unexpected: handled=%v code=%d out=%q", handled, code, helpOut.String())
	}
}

func TestRun_GraphV4HelpDocumentsCommandsAnd43Tools(t *testing.T) {
	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{"help"}, &stdout, &stderr, "1.6.0", t.TempDir())
	if !handled || code != 0 {
		t.Fatalf("help failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"zenit-ops graph-query",
		"zenit-ops graph-contracts",
		"zenit-ops graph-plan",
		"61 Tools",
		"Graph Intelligence v2",
		"Graph Intelligence v2/v3/v4",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("help output missing %q:\n%s", want, out)
		}
	}
}
