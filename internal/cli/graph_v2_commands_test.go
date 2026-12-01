package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func createGraphV2FixtureRepo(t *testing.T, withGit bool) (repoDir string, hasGit bool) {
	t.Helper()
	repoDir = t.TempDir()

	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	writeFile("go.mod", "module example.com/graphv2cli\n\ngo 1.24.0\n")
	writeFile("internal/db/store.go", `package db

type Store struct{}

func NewStore() *Store { return &Store{} }

func (s *Store) FindUser(id string) string {
	return "user:" + id
}
`)
	writeFile("internal/auth/service.go", `package auth

import "example.com/graphv2cli/internal/db"

type Service struct {
	store *db.Store
}

func NewService(store *db.Store) *Service {
	return &Service{store: store}
}

func (s *Service) Authenticate(userID string) bool {
	return s.store.FindUser(userID) != ""
}
`)
	writeFile("internal/auth/service_test.go", `package auth

import (
	"testing"
	"example.com/graphv2cli/internal/db"
)

func TestAuthenticate(t *testing.T) {
	svc := NewService(db.NewStore())
	if !svc.Authenticate("42") {
		t.Fatal("expected auth success")
	}
}
`)
	writeFile("internal/api/routes.go", `package api

import (
	"net/http"
	"example.com/graphv2cli/internal/auth"
)

func Register(mux *http.ServeMux, svc *auth.Service) {
	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
		_ = svc.Authenticate("1")
	})
}
`)
	writeFile("cmd/app/main.go", `package main

import (
	"net/http"
	"example.com/graphv2cli/internal/api"
	"example.com/graphv2cli/internal/auth"
	"example.com/graphv2cli/internal/db"
)

func main() {
	mux := http.NewServeMux()
	api.Register(mux, auth.NewService(db.NewStore()))
}
`)
	writeFile("internal/unused/orphan.go", `package unused

func UnusedHelper() string {
	return "orphan"
}
`)

	if withGit {
		if _, err := exec.LookPath("git"); err == nil {
			hasGit = true
			runGit := func(args ...string) {
				t.Helper()
				cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
				cmd.Env = append(os.Environ(),
					"GIT_AUTHOR_NAME=Zenit Tester",
					"GIT_AUTHOR_EMAIL=tester@zenit.local",
					"GIT_COMMITTER_NAME=Zenit Tester",
					"GIT_COMMITTER_EMAIL=tester@zenit.local",
				)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
				}
			}

			runGit("init")
			runGit("add", ".")
			runGit("commit", "-m", "initial commit")

			// Two co-change commits touching db/store.go and auth/service.go together
			writeFile("internal/db/store.go", `package db

type Store struct{}

func NewStore() *Store { return &Store{} }

func (s *Store) FindUser(id string) string {
	// v2
	return "user:" + id
}
`)
			writeFile("internal/auth/service.go", `package auth

import "example.com/graphv2cli/internal/db"

type Service struct {
	store *db.Store
}

func NewService(store *db.Store) *Service {
	return &Service{store: store}
}

func (s *Service) Authenticate(userID string) bool {
	// v2
	return s.store.FindUser(userID) != ""
}
`)
			runGit("add", "internal/db/store.go", "internal/auth/service.go")
			runGit("commit", "-m", "co-change v2")

			writeFile("internal/db/store.go", `package db

type Store struct{}

func NewStore() *Store { return &Store{} }

func (s *Store) FindUser(id string) string {
	// v3
	return "user:" + id
}
`)
			writeFile("internal/auth/service.go", `package auth

import "example.com/graphv2cli/internal/db"

type Service struct {
	store *db.Store
}

func NewService(store *db.Store) *Service {
	return &Service{store: store}
}

func (s *Service) Authenticate(userID string) bool {
	// v3
	return s.store.FindUser(userID) != ""
}
`)
			runGit("add", "internal/db/store.go", "internal/auth/service.go")
			runGit("commit", "-m", "co-change v3")
		}
	}

	return repoDir, hasGit
}

func TestRun_GraphV2ImpactTargetAndDiff(t *testing.T) {
	repo, hasGit := createGraphV2FixtureRepo(t, true)
	dataDir := t.TempDir()

	// 1. Target-based impact analysis
	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{"graph-impact", repo, "--target", "internal/db/store.go", "--hops", "3"}, &stdout, &stderr, "1.4.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-impact --target failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"Zenit Ops Graph Impact-Analyse:",
		"Ziele:              internal/db/store.go",
		"Aufgelöste Seeds:   1",
		"Max. Hops:          3",
		"Risiko:",
		"Betroffen:",
		"Betroffene Routen",
		"Betroffene Tests",
		"Co-Change Dateien",
		"Empfohlene Test-Befehle",
		"go test -race",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("graph-impact output missing %q:\n%s", want, out)
		}
	}

	// 2. Live --diff mode on uncommitted change
	if hasGit {
		storePath := filepath.Join(repo, "internal", "db", "store.go")
		if err := os.WriteFile(storePath, []byte(`package db

type Store struct{}

func NewStore() *Store { return &Store{} }

func (s *Store) FindUser(id string) string {
	// uncommitted edit
	return "user:" + id
}
`), 0o644); err != nil {
			t.Fatalf("modify store.go: %v", err)
		}

		var diffOut, diffErr bytes.Buffer
		handled, code = Run([]string{"graph-impact", repo, "--diff", "--hops=2"}, &diffOut, &diffErr, "1.4.0", dataDir)
		if !handled || code != 0 {
			t.Fatalf("graph-impact --diff failed: handled=%v code=%d stderr=%q", handled, code, diffErr.String())
		}
		dText := diffOut.String()
		for _, want := range []string{
			"Modus:              Git-Diff (uncommittete Änderungen)",
			"Aufgelöste Seeds:   1",
			"Max. Hops:          2",
			"Risiko:",
		} {
			if !strings.Contains(dText, want) {
				t.Fatalf("graph-impact --diff output missing %q:\n%s", want, dText)
			}
		}
	}

	// 3. Help and argument validation
	var helpOut, helpErr bytes.Buffer
	handled, code = Run([]string{"graph-impact", "--help"}, &helpOut, &helpErr, "1.4.0", dataDir)
	if !handled || code != 0 || !strings.Contains(helpOut.String(), "zenit-ops graph-impact") {
		t.Fatalf("graph-impact --help unexpected: handled=%v code=%d out=%q", handled, code, helpOut.String())
	}

	var missingOut, missingErr bytes.Buffer
	handled, code = Run([]string{"graph-impact", repo}, &missingOut, &missingErr, "1.4.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 when neither --target nor --diff given, got handled=%v code=%d", handled, code)
	}

	var conflictOut, conflictErr bytes.Buffer
	handled, code = Run([]string{"graph-impact", repo, "--target", "internal/db/store.go", "--diff"}, &conflictOut, &conflictErr, "1.4.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 when both --target and --diff given, got handled=%v code=%d", handled, code)
	}
}

func TestRun_GraphV2Health(t *testing.T) {
	repo, hasGit := createGraphV2FixtureRepo(t, true)
	dataDir := t.TempDir()

	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{"graph-health", repo}, &stdout, &stderr, "1.4.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-health failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"Zenit Ops Architektur-Gesundheit (Graph v2):",
		"Architektur-Score:",
		"(Note ",
		"Zirkuläre Abhängigkeiten (Tarjan SCC:",
		"Top PageRank Hubs",
		"Git-Churn Danger Hotspots",
		"Temporale Co-Change-Paare",
		"Subsystem-Kopplung & Instabilität",
		"Potenzielle Orphans",
		"internal/unused/orphan.go",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("graph-health output missing %q:\n%s", want, out)
		}
	}
	if hasGit {
		if !strings.Contains(out, "internal/db/store.go") || !strings.Contains(out, "internal/auth/service.go") {
			t.Fatalf("expected hotspots/co-changes to include store.go and service.go:\n%s", out)
		}
	}

	// --help and unknown option
	var helpOut, helpErr bytes.Buffer
	handled, code = Run([]string{"graph-health", "--help"}, &helpOut, &helpErr, "1.4.0", dataDir)
	if !handled || code != 0 || !strings.Contains(helpOut.String(), "zenit-ops graph-health") {
		t.Fatalf("graph-health --help unexpected: handled=%v code=%d out=%q", handled, code, helpOut.String())
	}

	var badOut, badErr bytes.Buffer
	handled, code = Run([]string{"graph-health", "--bogus"}, &badOut, &badErr, "1.4.0", dataDir)
	if !handled || code != 2 {
		t.Fatalf("expected exit 2 for unknown flag, got handled=%v code=%d", handled, code)
	}
}

func TestRun_GraphV2Pack(t *testing.T) {
	repo, _ := createGraphV2FixtureRepo(t, false)
	dataDir := t.TempDir()

	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{
		"graph-pack",
		repo,
		"--task", "Authenticate user in auth service",
		"--tokens", "3000",
		"--snippets",
		"--tests",
	}, &stdout, &stderr, "1.4.0", dataDir)
	if !handled || code != 0 {
		t.Fatalf("graph-pack failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"Zenit Ops Graph Context-Pack:",
		"Aufgabe:             Authenticate user in auth service",
		"Token-Budget:        3000 Tokens",
		"Gepackte Tokens:",
		"Token-Ersparnis:",
		"Ausgewählte Dateien:",
		"internal/auth/service.go",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("graph-pack output missing %q:\n%s", want, out)
		}
	}

	// Missing --task must fail with exit 2
	var missingOut, missingErr bytes.Buffer
	handled, code = Run([]string{"graph-pack", repo}, &missingOut, &missingErr, "1.4.0", dataDir)
	if !handled || code != 2 || !strings.Contains(missingErr.String(), "--task") {
		t.Fatalf("expected exit 2 for missing --task, got handled=%v code=%d stderr=%q", handled, code, missingErr.String())
	}

	// --help
	var helpOut, helpErr bytes.Buffer
	handled, code = Run([]string{"graph-pack", "--help"}, &helpOut, &helpErr, "1.4.0", dataDir)
	if !handled || code != 0 || !strings.Contains(helpOut.String(), "zenit-ops graph-pack") {
		t.Fatalf("graph-pack --help unexpected: handled=%v code=%d out=%q", handled, code, helpOut.String())
	}
}

func TestRun_GraphV2HelpDocumentsCommandsAnd33Tools(t *testing.T) {
	var stdout, stderr bytes.Buffer
	handled, code := Run([]string{"help"}, &stdout, &stderr, "1.4.0", t.TempDir())
	if !handled || code != 0 {
		t.Fatalf("help failed: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"zenit-ops graph-impact",
		"zenit-ops graph-health",
		"zenit-ops graph-pack",
		"48 Tools",
		"Graph Intelligence v2",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("help output missing %q:\n%s", want, out)
		}
	}
}
