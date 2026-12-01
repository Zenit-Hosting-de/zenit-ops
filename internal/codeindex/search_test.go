package codeindex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestSearchReposMultiRepoAndExclusions(t *testing.T) {
	backendDir := t.TempDir()
	frontendDir := t.TempDir()

	// Valid searchable files in repo 1 (backend)
	writeTestFile(t, backendDir, "cmd/api/main.go", "package main\n\nfunc InitAuthToken() string {\n\treturn \"token\"\n}\n")
	writeTestFile(t, backendDir, "internal/service/billing.go", "package service\n// authToken validation helper\n")

	// Valid searchable files in repo 2 (frontend)
	writeTestFile(t, frontendDir, "src/app/auth.service.ts", "export class AuthService {\n  readonly authTokenKey = 'zenit';\n}\n")

	// Protected Claude files (MUST NEVER be searched or returned)
	writeTestFile(t, backendDir, "CLAUDE.md", "Secret AuthToken instructions in CLAUDE.md\n")
	writeTestFile(t, backendDir, "nested/CLAUDE.md", "Nested AuthToken instructions in CLAUDE.md\n")
	writeTestFile(t, backendDir, ".claude/settings.json", `{"authToken": "super-secret"}`)
	writeTestFile(t, frontendDir, "sub/.claude/notes.md", "authToken hidden inside nested .claude\n")

	// Skipped directories
	writeTestFile(t, backendDir, ".git/config", "authToken inside .git\n")
	writeTestFile(t, backendDir, "vendor/lib/lib.go", "authToken inside vendor\n")
	writeTestFile(t, frontendDir, "node_modules/pkg/index.js", "authToken inside node_modules\n")
	writeTestFile(t, frontendDir, "dist/bundle.js", "authToken inside dist\n")
	writeTestFile(t, frontendDir, "build/out.js", "authToken inside build\n")
	writeTestFile(t, backendDir, "target/out.txt", "authToken inside target\n")

	// Binary file (NUL byte inside .txt)
	writeTestFile(t, backendDir, "assets/blob.txt", "authToken\x00binarydata")

	// Oversized file (> 512 KB)
	largeContent := strings.Repeat("a", 520*1024) + "\nauthToken in oversized file\n"
	writeTestFile(t, backendDir, "data/huge.log", largeContent)

	targets := []RepoTarget{
		{LayerID: "backend", LayerName: "Backend API", RepoPath: backendDir},
		{LayerID: "frontend", LayerName: "Frontend App", RepoPath: frontendDir},
	}

	matches, err := SearchRepos(context.Background(), targets, "authtoken", 100)
	if err != nil {
		t.Fatalf("SearchRepos returned unexpected error: %v", err)
	}

	if len(matches) != 3 {
		t.Fatalf("expected 3 matches across both repos, got %d: %+v", len(matches), matches)
	}

	seenLayers := map[string]int{}
	for _, m := range matches {
		seenLayers[m.LayerID]++
		if config.IsProtectedClaudePath(m.File) {
			t.Fatalf("protected Claude file leaked in search results: %+v", m)
		}
		if strings.Contains(m.File, "node_modules") || strings.Contains(m.File, ".git") ||
			strings.Contains(m.File, "vendor") || strings.Contains(m.File, "dist") ||
			strings.Contains(m.File, "build") || strings.Contains(m.File, "target") ||
			strings.Contains(m.File, "blob.txt") || strings.Contains(m.File, "huge.log") {
			t.Fatalf("excluded file leaked in search results: %+v", m)
		}
	}

	if seenLayers["backend"] != 2 || seenLayers["frontend"] != 1 {
		t.Fatalf("unexpected match distribution by layer: %+v", seenLayers)
	}

	// Verify exact line number & metadata on frontend match
	var feMatch SearchMatch
	for _, m := range matches {
		if m.LayerID == "frontend" {
			feMatch = m
		}
	}
	if feMatch.LayerName != "Frontend App" || feMatch.RepoPath != frontendDir || feMatch.File != "src/app/auth.service.ts" || feMatch.Line != 2 {
		t.Fatalf("unexpected frontend match details: %+v", feMatch)
	}

	// Verify JSON field names match frontend/src/app/core/models.ts
	rawJSON, err := json.Marshal(feMatch)
	if err != nil {
		t.Fatalf("marshal SearchMatch: %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(rawJSON, &obj); err != nil {
		t.Fatalf("unmarshal SearchMatch: %v", err)
	}
	for _, key := range []string{"layerId", "layerName", "repoPath", "file", "line", "text"} {
		if _, exists := obj[key]; !exists {
			t.Errorf("SearchMatch JSON missing expected field %q: %s", key, string(rawJSON))
		}
	}
}

func TestSearchReposLimitAndCancellation(t *testing.T) {
	dir := t.TempDir()
	var buf strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&buf, "line %d contains needle\n", i)
	}
	writeTestFile(t, dir, "lines.txt", buf.String())

	targets := []RepoTarget{{LayerID: "main", LayerName: "Main", RepoPath: dir}}

	// Empty query returns empty slice (non-nil)
	empty, err := SearchRepos(context.Background(), targets, "   ", 10)
	if err != nil {
		t.Fatalf("empty query error: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", empty)
	}

	// Limit caps results cleanly
	limited, err := SearchRepos(context.Background(), targets, "needle", 5)
	if err != nil {
		t.Fatalf("limited search error: %v", err)
	}
	if len(limited) != 5 {
		t.Fatalf("expected 5 matches, got %d", len(limited))
	}

	// Canceled context stops immediately
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = SearchRepos(ctx, targets, "needle", 10)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestScanTodosDetectionAndExclusions(t *testing.T) {
	backendDir := t.TempDir()
	frontendDir := t.TempDir()

	writeTestFile(t, backendDir, "api/handler.go", strings.Join([]string{
		"package api",
		"// TODO: add pagination support",
		"func handle() {",
		"\t// fixes a bug in normal prose without marker",
		"\tconst todoList = 1",
		"\tx := 42 // BUG: off by one error",
		"}",
	}, "\n"))

	writeTestFile(t, backendDir, "scripts/deploy.py", strings.Join([]string{
		"# FIXME(ops): rotate TLS certificates automatically",
		"print('ok')",
	}, "\n"))

	writeTestFile(t, frontendDir, "src/app/app.component.ts", strings.Join([]string{
		"/* HACK: temporary Safari flexbox workaround */",
		"export class AppComponent {}",
	}, "\n"))

	writeTestFile(t, frontendDir, "src/app/app.component.html", "<!-- TODO: improve keyboard navigation -->\n<div></div>\n")

	// Protected Claude files with TODOs MUST be excluded
	writeTestFile(t, backendDir, "CLAUDE.md", "// TODO: must never appear\n")
	writeTestFile(t, backendDir, ".claude/rules.md", "# FIXME: must never appear\n")
	writeTestFile(t, frontendDir, "node_modules/x/index.js", "// HACK: must never appear\n")

	targets := []RepoTarget{
		{LayerID: "backend", LayerName: "Backend", RepoPath: backendDir},
		{LayerID: "frontend", LayerName: "Frontend", RepoPath: frontendDir},
	}

	todos, err := ScanTodos(context.Background(), targets, 100)
	if err != nil {
		t.Fatalf("ScanTodos error: %v", err)
	}

	if len(todos) != 5 {
		t.Fatalf("expected 5 TODO/FIXME/HACK/BUG items, got %d: %+v", len(todos), todos)
	}

	kindsFound := map[string]int{}
	for _, item := range todos {
		kindsFound[item.Kind]++
		if config.IsProtectedClaudePath(item.File) {
			t.Fatalf("protected Claude file leaked in ScanTodos: %+v", item)
		}
		if strings.Contains(item.Text, "*/") || strings.Contains(item.Text, "-->") {
			t.Errorf("comment closing delimiter should be stripped from text: %+v", item)
		}
	}

	if kindsFound["TODO"] != 2 || kindsFound["FIXME"] != 1 || kindsFound["HACK"] != 1 || kindsFound["BUG"] != 1 {
		t.Fatalf("unexpected TODO kind counts: %+v (items: %+v)", kindsFound, todos)
	}

	// Verify JSON field names match frontend/src/app/core/models.ts
	rawJSON, err := json.Marshal(todos[0])
	if err != nil {
		t.Fatalf("marshal TodoItem: %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(rawJSON, &obj); err != nil {
		t.Fatalf("unmarshal TodoItem: %v", err)
	}
	for _, key := range []string{"layerId", "layerName", "file", "line", "kind", "text"} {
		if _, exists := obj[key]; !exists {
			t.Errorf("TodoItem JSON missing expected field %q: %s", key, string(rawJSON))
		}
	}
}

func TestPreviewFileTruncationAndSecurity(t *testing.T) {
	parentDir := t.TempDir()
	repoDir := filepath.Join(parentDir, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	outsideFile := filepath.Join(parentDir, "outside-secret.txt")
	if err := os.WriteFile(outsideFile, []byte("TOP SECRET OUTSIDE REPO"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}

	// Regular small file
	writeTestFile(t, repoDir, "src/hello.go", "package main\n\nfunc main() {}\n")

	// Multi-line file (600 lines) for line truncation test
	var longLines strings.Builder
	for i := 1; i <= 600; i++ {
		fmt.Fprintf(&longLines, "line-%03d\n", i)
	}
	writeTestFile(t, repoDir, "src/long.txt", longLines.String())

	// Large file (> 64 KB) for byte truncation test (include multi-byte UTF-8 runes)
	largeBytes := bytes.Repeat([]byte("äöü-data-block-"), 6000) // ~108 KB
	if err := os.WriteFile(filepath.Join(repoDir, "src", "big.txt"), largeBytes, 0o644); err != nil {
		t.Fatalf("write big.txt: %v", err)
	}

	// Binary file
	writeTestFile(t, repoDir, "src/bin.dat", "ELF\x00\x01\x02\x03")

	// Protected Claude files
	writeTestFile(t, repoDir, "CLAUDE.md", "protected claude root doc\n")
	writeTestFile(t, repoDir, "sub/CLAUDE.md", "protected claude nested doc\n")
	writeTestFile(t, repoDir, ".claude/settings.json", `{"secret":true}`)

	// Symlink escaping outside repo
	if err := os.Symlink(outsideFile, filepath.Join(repoDir, "escape-link.txt")); err != nil {
		t.Fatalf("create escape symlink: %v", err)
	}
	// Symlink pointing to protected CLAUDE.md
	if err := os.Symlink(filepath.Join(repoDir, "CLAUDE.md"), filepath.Join(repoDir, "sneaky-claude.txt")); err != nil {
		t.Fatalf("create claude symlink: %v", err)
	}

	t.Run("normal file preview", func(t *testing.T) {
		p, err := PreviewFile(repoDir, "backend", "src/hello.go", 400)
		if err != nil {
			t.Fatalf("PreviewFile error: %v", err)
		}
		if p.LayerID != "backend" || p.File != "src/hello.go" || p.Lines != 3 || p.Truncated {
			t.Fatalf("unexpected preview result: %+v", p)
		}
		if !strings.Contains(p.Content, "func main() {}") {
			t.Fatalf("expected content to include func main, got %q", p.Content)
		}

		// Verify JSON field names match frontend/src/app/core/models.ts
		rawJSON, err := json.Marshal(p)
		if err != nil {
			t.Fatalf("marshal FilePreview: %v", err)
		}
		var obj map[string]any
		if err := json.Unmarshal(rawJSON, &obj); err != nil {
			t.Fatalf("unmarshal FilePreview: %v", err)
		}
		for _, key := range []string{"layerId", "file", "content", "lines", "truncated"} {
			if _, exists := obj[key]; !exists {
				t.Errorf("FilePreview JSON missing expected field %q: %s", key, string(rawJSON))
			}
		}
	})

	t.Run("line count truncation", func(t *testing.T) {
		p, err := PreviewFile(repoDir, "backend", "src/long.txt", 50)
		if err != nil {
			t.Fatalf("PreviewFile error: %v", err)
		}
		if !p.Truncated || p.Lines != 50 {
			t.Fatalf("expected truncated=true and lines=50, got truncated=%v lines=%d", p.Truncated, p.Lines)
		}
		if strings.Contains(p.Content, "line-051") {
			t.Fatalf("expected line-051 to be truncated out")
		}
	})

	t.Run("default 400-line cap", func(t *testing.T) {
		p, err := PreviewFile(repoDir, "backend", "src/long.txt", 0)
		if err != nil {
			t.Fatalf("PreviewFile error: %v", err)
		}
		if !p.Truncated || p.Lines != 400 {
			t.Fatalf("expected truncated=true and lines=400, got truncated=%v lines=%d", p.Truncated, p.Lines)
		}
	})

	t.Run("64KB byte cap preserves valid UTF-8", func(t *testing.T) {
		p, err := PreviewFile(repoDir, "backend", "src/big.txt", 400)
		if err != nil {
			t.Fatalf("PreviewFile error: %v", err)
		}
		if !p.Truncated {
			t.Fatalf("expected big.txt to be truncated")
		}
		if len(p.Content) > maxPreviewBytes {
			t.Fatalf("expected content <= %d bytes, got %d", maxPreviewBytes, len(p.Content))
		}
		if !utf8.ValidString(p.Content) {
			t.Fatalf("truncated preview content is not valid UTF-8")
		}
	})

	t.Run("path traversal strictly rejected", func(t *testing.T) {
		traversalPaths := []string{
			"../../etc/passwd",
			"../outside-secret.txt",
			"src/../../outside-secret.txt",
			`..\..\etc\passwd`,
			"/etc/passwd",
			"escape-link.txt",
		}
		for _, bad := range traversalPaths {
			_, err := PreviewFile(repoDir, "backend", bad, 100)
			if !errors.Is(err, ErrPathTraversal) {
				t.Errorf("PreviewFile(%q) expected ErrPathTraversal, got %v", bad, err)
			}
		}
	})

	t.Run("protected claude paths strictly rejected", func(t *testing.T) {
		claudePaths := []string{
			"CLAUDE.md",
			"claude.md",
			"sub/CLAUDE.md",
			".claude/settings.json",
			".claude",
			"sneaky-claude.txt",
		}
		for _, protected := range claudePaths {
			_, err := PreviewFile(repoDir, "backend", protected, 100)
			if !errors.Is(err, config.ErrProtectedPath) {
				t.Errorf("PreviewFile(%q) expected config.ErrProtectedPath, got %v", protected, err)
			}
		}
	})

	t.Run("binary file rejected", func(t *testing.T) {
		_, err := PreviewFile(repoDir, "backend", "src/bin.dat", 100)
		if !errors.Is(err, ErrBinaryFile) {
			t.Fatalf("expected ErrBinaryFile, got %v", err)
		}
	})
}
