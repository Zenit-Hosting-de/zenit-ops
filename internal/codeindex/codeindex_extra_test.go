package codeindex

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestSearchReposWithOptions_EdgeCases(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()

	// File with CRLF, no trailing newline, and enough lines for context clamping.
	writeTestFile(t, dirA, "a_first.go", "alpha target\r\nmiddle line\r\nomega target")
	// File containing non-ASCII Unicode text.
	writeTestFile(t, dirA, "b_unicode.txt", "Straße in Berlin\nÜbung macht den Meister\n")
	// File with only a newline (splitLinesNoCR returns nil).
	writeTestFile(t, dirA, "c_blank.txt", "\n")
	// File that does not contain ASCII or case-sensitive needles (fast pre-check skips).
	writeTestFile(t, dirA, "d_nomatch.txt", "completely unrelated content\n")
	// Second repo for cross-repo limit breaking.
	writeTestFile(t, dirB, "second.go", "target in repo b\n")

	targets := []RepoTarget{
		{LayerID: "a", LayerName: "Repo A", RepoPath: dirA},
		{LayerID: "b", LayerName: "Repo B", RepoPath: dirB},
	}

	t.Run("nil context and limit clamping", func(t *testing.T) {
		var nilCtx context.Context
		matches, err := SearchReposWithOptions(nilCtx, targets, SearchOptions{
			Query: "target",
			Limit: maxSearchLimit + 500,
		})
		if err != nil {
			t.Fatalf("unexpected error with nil ctx: %v", err)
		}
		if len(matches) != 3 {
			t.Fatalf("expected 3 matches across repos, got %d: %+v", len(matches), matches)
		}
		// Deterministic lexical ordering within repo A then repo B.
		if matches[0].File != "a_first.go" || matches[0].Line != 1 || matches[0].Text != "alpha target" {
			t.Fatalf("unexpected first match: %+v", matches[0])
		}
		if matches[1].File != "a_first.go" || matches[1].Line != 3 || matches[1].Text != "omega target" {
			t.Fatalf("unexpected second match (CRLF/no-LF): %+v", matches[1])
		}
		if matches[2].LayerID != "b" || matches[2].File != "second.go" {
			t.Fatalf("unexpected third match: %+v", matches[2])
		}
	})

	t.Run("limit stops before scanning subsequent repo", func(t *testing.T) {
		matches, err := SearchReposWithOptions(context.Background(), targets, SearchOptions{
			Query: "target",
			Limit: 2,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(matches) != 2 {
			t.Fatalf("expected 2 matches, got %d: %+v", len(matches), matches)
		}
		for _, m := range matches {
			if m.LayerID != "a" {
				t.Fatalf("expected break before repo b, got match: %+v", m)
			}
		}
	})

	t.Run("case-sensitive fast pre-check skips non-matching files", func(t *testing.T) {
		matches, err := SearchReposWithOptions(context.Background(), targets, SearchOptions{
			Query:         "TARGET",
			CaseSensitive: true,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(matches) != 0 {
			t.Fatalf("expected 0 case-sensitive matches, got %+v", matches)
		}
	})

	t.Run("non-ASCII case-insensitive search bypasses ASCII pre-check", func(t *testing.T) {
		matches, err := SearchReposWithOptions(context.Background(), targets, SearchOptions{
			Query: "straße",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(matches) != 1 || matches[0].File != "b_unicode.txt" || matches[0].Line != 1 {
			t.Fatalf("expected 1 Unicode match, got %+v", matches)
		}

		none, err := SearchReposWithOptions(context.Background(), targets, SearchOptions{
			Query: "äöüß-missing",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(none) != 0 {
			t.Fatalf("expected 0 matches for missing Unicode query, got %+v", none)
		}
	})

	t.Run("regex case-insensitive with and without (?i) prefix", func(t *testing.T) {
		m1, err := SearchReposWithOptions(context.Background(), targets, SearchOptions{
			Query: `ALPHA\s+target`,
			Regex: true,
		})
		if err != nil {
			t.Fatalf("regex without (?i) failed: %v", err)
		}
		if len(m1) != 1 || m1[0].File != "a_first.go" {
			t.Fatalf("expected 1 match, got %+v", m1)
		}

		m2, err := SearchReposWithOptions(context.Background(), targets, SearchOptions{
			Query: `(?i)OMEGA\s+TARGET`,
			Regex: true,
		})
		if err != nil {
			t.Fatalf("regex with (?i) failed: %v", err)
		}
		if len(m2) != 1 || m2[0].Line != 3 {
			t.Fatalf("expected 1 match on line 3, got %+v", m2)
		}
	})

	t.Run("context lines clamped for negative, oversized, BOF, EOF, and limit", func(t *testing.T) {
		negCtx, err := SearchReposWithOptions(context.Background(), targets, SearchOptions{
			Query:        "alpha target",
			ContextLines: -5,
		})
		if err != nil {
			t.Fatalf("negative context error: %v", err)
		}
		if len(negCtx) != 1 || len(negCtx[0].Before) != 0 || len(negCtx[0].After) != 0 {
			t.Fatalf("expected no context when negative, got %+v", negCtx)
		}

		bigCtx, err := SearchReposWithOptions(context.Background(), targets, SearchOptions{
			Query:        "target",
			ContextLines: maxContextLines + 20,
			Limit:        2,
		})
		if err != nil {
			t.Fatalf("oversized context error: %v", err)
		}
		if len(bigCtx) != 2 {
			t.Fatalf("expected limit=2 with context, got %d: %+v", len(bigCtx), bigCtx)
		}
		if len(bigCtx[0].Before) != 0 || len(bigCtx[0].After) != 2 {
			t.Fatalf("expected BOF match before=0 after=2, got %+v", bigCtx[0])
		}
		if len(bigCtx[1].Before) != 2 || len(bigCtx[1].After) != 0 {
			t.Fatalf("expected EOF match before=2 after=0, got %+v", bigCtx[1])
		}

		// Regex matching empty line exercises splitLinesNoCR returning nil on "\n".
		_, err = SearchReposWithOptions(context.Background(), targets, SearchOptions{
			Query:        `^$`,
			Regex:        true,
			PathGlob:     "c_blank.txt",
			ContextLines: 1,
		})
		if err != nil {
			t.Fatalf("blank file regex search error: %v", err)
		}
	})

	t.Run("path glob edge cases", func(t *testing.T) {
		// Whitespace/degenerate glob matches all files (returns nil matcher).
		all, err := SearchReposWithOptions(context.Background(), targets, SearchOptions{
			Query:    "target",
			PathGlob: "./",
		})
		if err != nil {
			t.Fatalf("degenerate glob error: %v", err)
		}
		if len(all) != 3 {
			t.Fatalf("expected 3 matches for ./ glob, got %d", len(all))
		}

		// Basename glob without slash.
		goOnly, err := SearchReposWithOptions(context.Background(), targets, SearchOptions{
			Query:    "target",
			PathGlob: "*.go",
		})
		if err != nil {
			t.Fatalf("basename glob error: %v", err)
		}
		if len(goOnly) != 3 {
			t.Fatalf("expected 3 .go matches, got %d", len(goOnly))
		}

		// Backslash glob normalization.
		writeTestFile(t, dirA, "nested/sub/item.md", "target in markdown\n")
		mdOnly, err := SearchReposWithOptions(context.Background(), targets, SearchOptions{
			Query:    "target",
			PathGlob: `nested\**\*.md`,
		})
		if err != nil {
			t.Fatalf("backslash glob error: %v", err)
		}
		if len(mdOnly) != 1 || mdOnly[0].File != "nested/sub/item.md" {
			t.Fatalf("expected nested/sub/item.md match, got %+v", mdOnly)
		}
	})

	t.Run("invalid, empty, and non-directory repo paths are skipped silently", func(t *testing.T) {
		regularFile := filepath.Join(dirA, "b_unicode.txt")
		badTargets := []RepoTarget{
			{LayerID: "empty", RepoPath: "   "},
			{LayerID: "missing", RepoPath: filepath.Join(t.TempDir(), "does-not-exist")},
			{LayerID: "file", RepoPath: regularFile},
		}
		matches, err := SearchRepos(context.Background(), badTargets, "Berlin", 10)
		if err != nil {
			t.Fatalf("expected nil error for unusable repo targets, got %v", err)
		}
		if len(matches) != 0 {
			t.Fatalf("expected 0 matches, got %+v", matches)
		}
	})
}

func TestSearchRepos_IgnoredPathsBinaryAndSizeBoundaries(t *testing.T) {
	dir := t.TempDir()

	// Root .gitignore exercising comments, CRLF, bare "!", bare "/", leading "/", "./", internal "/".
	gitignore := strings.Join([]string{
		"",
		"# comment line",
		"!",
		"/",
		"./",
		"/rootonly.txt",
		"docs/private/",
		"skipdir/",
		"!skipdir/sub/",
	}, "\r\n") + "\r\n"
	writeTestFile(t, dir, ".gitignore", gitignore)

	// Nested .gitignore inside pkg/ applies only under pkg/.
	writeTestFile(t, dir, "pkg/.gitignore", "local.tmp\n*.gen.go\n!keep.gen.go\n")

	// Should be found.
	writeTestFile(t, dir, "sub/rootonly.txt", "findme allowed in subdir\n")
	writeTestFile(t, dir, "other/local.tmp", "findme allowed outside pkg\n")
	writeTestFile(t, dir, "pkg/keep.gen.go", "findme negated in nested gitignore\n")
	// Exact maxScanFileSize boundary (512 KB) MUST be indexed.
	exactPrefix := strings.Repeat("x", maxScanFileSize-len("findme"))
	writeTestFile(t, dir, "boundary/exact512k.txt", exactPrefix+"findme")
	// Allowed control chars (\t, \n, \r, \f, \b) MUST NOT be flagged as binary.
	writeTestFile(t, dir, "boundary/ctrl_ok.txt", "findme\t\n\r\f\btext\n")

	// Must be skipped.
	writeTestFile(t, dir, "rootonly.txt", "findme anchored root ignore\n")
	writeTestFile(t, dir, "docs/private/secret.md", "findme internal slash dir ignore\n")
	writeTestFile(t, dir, "skipdir/a.txt", "findme dirOnly ignored\n")
	writeTestFile(t, dir, "pkg/local.tmp", "findme nested gitignore\n")
	writeTestFile(t, dir, "pkg/auto.gen.go", "findme nested glob ignore\n")
	writeTestFile(t, dir, "assets/style.min.css", ".findme{color:red}")
	writeTestFile(t, dir, "assets/image.png", "findme png extension")
	writeTestFile(t, dir, "assets/module.wasm", "findme wasm extension")
	writeTestFile(t, dir, "empty.txt", "")
	// Over maxScanFileSize by 1 byte MUST be skipped.
	writeTestFile(t, dir, "boundary/over512k.txt", exactPrefix+"findme!")
	// High control-character ratio (>10% without NUL) MUST be skipped as binary.
	ctrlHeavy := "findme" + strings.Repeat("\x01", 20)
	writeTestFile(t, dir, "boundary/ctrl_heavy.txt", ctrlHeavy)

	// Extra skipDirs entries.
	for _, sd := range []string{".angular", ".next", ".nuxt", "__pycache__", ".venv", ".cache", "coverage"} {
		writeTestFile(t, dir, sd+"/file.txt", "findme in "+sd+"\n")
	}

	// Symlink to file and symlink to directory MUST be skipped.
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "outside.txt")
	if err := os.WriteFile(outsideFile, []byte("findme outside symlink\n"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(dir, "link_file.txt")); err != nil {
		t.Fatalf("symlink file: %v", err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(dir, "link_dir")); err != nil {
		t.Fatalf("symlink dir: %v", err)
	}

	// Non-regular FIFO file inside repo MUST be skipped without blocking.
	fifoPath := filepath.Join(dir, "pipe.fifo")
	fifoCreated := syscall.Mkfifo(fifoPath, 0o644) == nil

	// Unreadable dir and file (when not running as root) must not abort search.
	unreadableDir := filepath.Join(dir, "noperm_dir")
	unreadableFile := filepath.Join(dir, "noperm.txt")
	if os.Geteuid() != 0 {
		writeTestFile(t, dir, "noperm_dir/hidden.txt", "findme unreadable dir\n")
		writeTestFile(t, dir, "noperm.txt", "findme unreadable file\n")
		if err := os.Chmod(unreadableDir, 0o000); err != nil {
			t.Fatalf("chmod unreadableDir: %v", err)
		}
		defer os.Chmod(unreadableDir, 0o755)
		if err := os.Chmod(unreadableFile, 0o000); err != nil {
			t.Fatalf("chmod unreadableFile: %v", err)
		}
		defer os.Chmod(unreadableFile, 0o644)
	}

	matches, err := SearchRepos(context.Background(), []RepoTarget{{LayerID: "x", RepoPath: dir}}, "findme", 100)
	if err != nil {
		t.Fatalf("SearchRepos error: %v", err)
	}

	got := map[string]bool{}
	for _, m := range matches {
		got[m.File] = true
	}

	want := []string{
		"sub/rootonly.txt",
		"other/local.tmp",
		"pkg/keep.gen.go",
		"boundary/exact512k.txt",
		"boundary/ctrl_ok.txt",
	}
	if len(got) != len(want) {
		t.Fatalf("expected %d matches (%v), got %d: %+v", len(want), want, len(got), matches)
	}
	for _, f := range want {
		if !got[f] {
			t.Errorf("missing expected match %q in %+v", f, got)
		}
	}

	if fifoCreated {
		if _, err := PreviewFile(dir, "x", "pipe.fifo", 10); err == nil {
			t.Error("expected PreviewFile to reject non-regular FIFO file")
		}
	}
}

func TestScanTodos_EdgeCasesAndFormats(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()

	writeTestFile(t, dirA, "query.sql", "-- TODO: add composite index\r\nSELECT 1;")
	writeTestFile(t, dirA, "block.js", "/**\n * FIXME: handle empty input\n * HACK\n */\n")
	writeTestFile(t, dirA, "lower.go", strings.Join([]string{
		"// todo: lowercase colon marker",
		"// bug(core): lowercase scoped colon marker",
		"// fixme(ui) lowercase scoped without colon",
		"// HACK- dash marker",
		"// " + "TODO: " + strings.Repeat("x", maxSnippetRunes+25),
	}, "\n"))
	writeTestFile(t, dirB, "second.go", "// TODO: in repo B\n")

	targets := []RepoTarget{
		{LayerID: "a", LayerName: "A", RepoPath: dirA},
		{LayerID: "b", LayerName: "B", RepoPath: dirB},
	}

	t.Run("nil ctx and limit clamp above maxTodoLimit", func(t *testing.T) {
		var nilCtx context.Context
		todos, err := ScanTodos(nilCtx, targets, maxTodoLimit+100)
		if err != nil {
			t.Fatalf("ScanTodos error: %v", err)
		}
		if len(todos) != 9 {
			t.Fatalf("expected 9 todos, got %d: %+v", len(todos), todos)
		}
		// Empty HACK marker falls back to trimmed full line.
		foundEmptyHack := false
		foundTrimmedLong := false
		for _, item := range todos {
			if item.Kind == "HACK" && item.Text == "* HACK" {
				foundEmptyHack = true
			}
			if item.Kind == "TODO" && strings.HasSuffix(item.Text, "…") {
				foundTrimmedLong = true
			}
		}
		if !foundEmptyHack {
			t.Errorf("expected empty HACK fallback text '* HACK', got %+v", todos)
		}
		if !foundTrimmedLong {
			t.Errorf("expected long TODO text to be trimmed with ellipsis, got %+v", todos)
		}
	})

	t.Run("default limit and hard limit stopping across repos", func(t *testing.T) {
		def, err := ScanTodos(context.Background(), targets, 0)
		if err != nil {
			t.Fatalf("default limit error: %v", err)
		}
		if len(def) != 9 {
			t.Fatalf("expected 9 todos with default limit, got %d", len(def))
		}

		limited, err := ScanTodos(context.Background(), targets, 2)
		if err != nil {
			t.Fatalf("limited todos error: %v", err)
		}
		if len(limited) != 2 {
			t.Fatalf("expected 2 todos, got %d: %+v", len(limited), limited)
		}
		for _, item := range limited {
			if item.LayerID != "a" {
				t.Fatalf("expected ScanTodos to stop before repo b, got %+v", item)
			}
		}
	})

	t.Run("canceled context stops ScanTodos", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := ScanTodos(ctx, targets, 10)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})
}

func TestPreviewFileWithOptions_EdgeCasesAndErrors(t *testing.T) {
	repoDir := t.TempDir()

	writeTestFile(t, repoDir, "empty.txt", "")
	writeTestFile(t, repoDir, "no_newline.txt", "line1\r\nline2")
	writeTestFile(t, repoDir, "binary.bin", "header\x00body")
	writeTestFile(t, repoDir, "sub/file.txt", "hello\n")

	// File > 2000 lines for maxPreviewMaxLines clamping.
	var many strings.Builder
	for i := 1; i <= maxPreviewMaxLines+50; i++ {
		fmt.Fprintf(&many, "row-%04d\n", i)
	}
	writeTestFile(t, repoDir, "many.txt", many.String())

	// File > 8KB sniff buffer and > 64KB preview cap for paginated byte truncation.
	lineChunk := "äöü-" + strings.Repeat("a", 90) + "\r\n"
	writeTestFile(t, repoDir, "big_paged.txt", strings.Repeat(lineChunk, 900))

	// File where StartLine=2 hits a single huge line > maxPreviewBytes (len(collected) == 0 path).
	hugeLine := "first\n" + strings.Repeat("€", maxPreviewBytes/2) + "\n"
	writeTestFile(t, repoDir, "huge_single_line.txt", hugeLine)

	// Dangling symlink inside repo.
	if err := os.Symlink(filepath.Join(repoDir, "nonexistent-target"), filepath.Join(repoDir, "dangling.txt")); err != nil {
		t.Fatalf("create dangling symlink: %v", err)
	}

	t.Run("validation and filesystem errors", func(t *testing.T) {
		if _, err := PreviewFile("", "l", "a.go", 10); err == nil {
			t.Error("expected error for empty repoPath")
		}
		if _, err := PreviewFile(repoDir, "l", "   ", 10); err == nil {
			t.Error("expected error for empty relPath")
		}
		if _, err := PreviewFile(repoDir, "l", "sub/\x00file.txt", 10); !errors.Is(err, ErrPathTraversal) {
			t.Errorf("expected ErrPathTraversal for NUL byte, got %v", err)
		}
		if _, err := PreviewFile(repoDir, "l", ".", 10); !errors.Is(err, ErrPathTraversal) {
			t.Errorf("expected ErrPathTraversal for '.', got %v", err)
		}
		if _, err := PreviewFile(filepath.Join(t.TempDir(), "missing"), "l", "a.go", 10); err == nil {
			t.Error("expected error for missing repoPath")
		}
		if _, err := PreviewFile(repoDir, "l", "missing.txt", 10); err == nil {
			t.Error("expected error for missing file")
		}
		if _, err := PreviewFile(repoDir, "l", "dangling.txt", 10); err == nil {
			t.Error("expected error for dangling symlink")
		}
		if _, err := PreviewFile(repoDir, "l", "sub", 10); err == nil {
			t.Error("expected error for directory path")
		}
		if _, err := PreviewFile(repoDir, "l", "./.env", 10); !errors.Is(err, config.ErrProtectedPath) {
			t.Errorf("expected ErrProtectedPath for ./.env, got %v", err)
		}
	})

	t.Run("empty file startLine=1 and startLine>1", func(t *testing.T) {
		p1, err := PreviewFileWithOptions(repoDir, "l", "empty.txt", PreviewOptions{StartLine: 0, MaxLines: 10})
		if err != nil {
			t.Fatalf("empty startLine=0 error: %v", err)
		}
		if p1.Lines != 0 || p1.Content != "" || p1.StartLine != 1 || p1.Truncated {
			t.Fatalf("unexpected empty preview: %+v", p1)
		}

		p2, err := PreviewFileWithOptions(repoDir, "l", "empty.txt", PreviewOptions{StartLine: 5, MaxLines: 10})
		if err != nil {
			t.Fatalf("empty startLine=5 error: %v", err)
		}
		if p2.Lines != 0 || p2.Content != "" || p2.StartLine != 5 || p2.Truncated {
			t.Fatalf("unexpected empty paginated preview: %+v", p2)
		}
	})

	t.Run("CRLF and missing trailing newline", func(t *testing.T) {
		p, err := PreviewFile(repoDir, "l", "no_newline.txt", 10)
		if err != nil {
			t.Fatalf("error: %v", err)
		}
		if p.Lines != 2 || p.TotalLines != 2 || p.Content != "line1\nline2" || p.Truncated {
			t.Fatalf("unexpected preview: %+v", p)
		}
	})

	t.Run("maxLines clamped to maxPreviewMaxLines", func(t *testing.T) {
		p, err := PreviewFile(repoDir, "l", "many.txt", maxPreviewMaxLines+500)
		if err != nil {
			t.Fatalf("error: %v", err)
		}
		if p.Lines != maxPreviewMaxLines || !p.Truncated || p.TotalLines != maxPreviewMaxLines+50 {
			t.Fatalf("unexpected clamped preview: lines=%d total=%d truncated=%v", p.Lines, p.TotalLines, p.Truncated)
		}
	})

	t.Run("paginated binary file rejected", func(t *testing.T) {
		_, err := PreviewFileWithOptions(repoDir, "l", "binary.bin", PreviewOptions{StartLine: 2, MaxLines: 10})
		if !errors.Is(err, ErrBinaryFile) {
			t.Fatalf("expected ErrBinaryFile, got %v", err)
		}
	})

	t.Run("paginated byte cap preserves UTF-8 across multi-line and single-line files", func(t *testing.T) {
		p, err := PreviewFileWithOptions(repoDir, "l", "big_paged.txt", PreviewOptions{
			StartLine: 10,
			MaxLines:  2000,
		})
		if err != nil {
			t.Fatalf("big_paged error: %v", err)
		}
		if !p.Truncated || len(p.Content) > maxPreviewBytes || !utf8.ValidString(p.Content) {
			t.Fatalf("unexpected big_paged result: truncated=%v bytes=%d validUTF8=%v", p.Truncated, len(p.Content), utf8.ValidString(p.Content))
		}

		single, err := PreviewFileWithOptions(repoDir, "l", "huge_single_line.txt", PreviewOptions{
			StartLine: 2,
			MaxLines:  10,
		})
		if err != nil {
			t.Fatalf("huge_single_line error: %v", err)
		}
		if !single.Truncated || single.Lines != 1 || len(single.Content) > maxPreviewBytes || !utf8.ValidString(single.Content) {
			t.Fatalf("unexpected huge_single_line result: truncated=%v lines=%d bytes=%d validUTF8=%v", single.Truncated, single.Lines, len(single.Content), utf8.ValidString(single.Content))
		}
	})

	t.Run("paginated file exact maxPreviewBytes boundary with remaining zero", func(t *testing.T) {
		// Line 1 skipped; line 2 fills exact maxPreviewBytes; line 3 causes remaining == -1 (<= 0).
		exact := "hdr\n" + strings.Repeat("z", maxPreviewBytes) + "\nextra\n"
		writeTestFile(t, repoDir, "exact_paged.txt", exact)
		p, err := PreviewFileWithOptions(repoDir, "l", "exact_paged.txt", PreviewOptions{
			StartLine: 2,
			MaxLines:  10,
		})
		if err != nil {
			t.Fatalf("exact_paged error: %v", err)
		}
		if !p.Truncated || p.Lines != 1 || len(p.Content) != maxPreviewBytes {
			t.Fatalf("unexpected exact_paged result: truncated=%v lines=%d bytes=%d", p.Truncated, p.Lines, len(p.Content))
		}
	})
}

func TestMatchersAndHelpers(t *testing.T) {
	t.Run("ignoreMatcher nil, empty, and dirOnly ancestor matching", func(t *testing.T) {
		var nilMatcher *ignoreMatcher
		if nilMatcher.match("a/b.go", false) {
			t.Error("nil matcher should not ignore")
		}
		if (&ignoreMatcher{}).match("a/b.go", false) {
			t.Error("empty matcher should not ignore")
		}

		dir := t.TempDir()
		writeTestFile(t, dir, "sub/.gitignore", "cache/\nbuild/out/\n")
		m := &ignoreMatcher{}
		m.loadFile(filepath.Join(dir, "sub", ".gitignore"), "sub")
		m.loadFile(filepath.Join(dir, "missing.gitignore"), "")

		if !m.match("sub/cache/entry.txt", false) {
			t.Error("expected nested dirOnly rule to match descendant file")
		}
		if m.match("other/cache/entry.txt", false) {
			t.Error("expected nested dirOnly rule not to match outside baseDir")
		}
		if !m.match("sub/build/out/bundle.js", false) {
			t.Error("expected anchored nested dirOnly rule to match descendant file")
		}
		if m.match("sub/src/build/out/bundle.js", false) {
			t.Error("expected anchored nested dirOnly rule not to match deeper path")
		}
	})

	t.Run("globMatcher nil and compileGlobRegex special chars", func(t *testing.T) {
		var nilGlob *globMatcher
		if !nilGlob.Match("any/file.go") {
			t.Error("nil globMatcher should match everything")
		}
		if compileGlobMatcher("") != nil || compileGlobMatcher("   ") != nil || compileGlobMatcher("/") != nil {
			t.Error("expected empty/slash glob patterns to return nil")
		}

		re := compileGlobRegex("src/**/file?.test.[a]+(1){2}$^")
		if re == nil {
			t.Fatal("expected compiled regex")
		}
		if !re.MatchString("src/a/b/file1.test.[a]+(1){2}$^") {
			t.Error("expected regex to match escaped literal characters")
		}
		if re.MatchString("src/a/b/file12.test.[a]+(1){2}$^") {
			t.Error("expected ? to match a single non-slash char")
		}
	})

	t.Run("isBinaryContent edge cases", func(t *testing.T) {
		if isBinaryContent(nil) {
			t.Error("empty slice should not be binary")
		}
		// NUL beyond binarySniffBytes is outside the sniff window.
		largeText := append(bytes.Repeat([]byte("a"), binarySniffBytes+10), 0)
		if isBinaryContent(largeText) {
			t.Error("expected NUL past sniff cap not to be classified as binary")
		}
		if !isBinaryContent([]byte("hello\x00world")) {
			t.Error("expected NUL byte to be binary")
		}
		if !isBinaryContent(bytes.Repeat([]byte{0x02}, 10)) {
			t.Error("expected control-heavy content to be binary")
		}
		if isBinaryContent([]byte("ok\tline\n\r\f\b")) {
			t.Error("expected allowed whitespace controls not to be binary")
		}
	})

	t.Run("trimValidUTF8, trimSnippet, isASCII, bytesContainsFoldASCII", func(t *testing.T) {
		emoji := []byte("hi🎉")
		if got := string(trimValidUTF8(emoji[:len(emoji)-1])); got != "hi" {
			t.Errorf("expected 'hi', got %q", got)
		}
		if got := trimValidUTF8([]byte{0xff, 0xfe}); len(got) != 0 {
			t.Errorf("expected empty slice for all-invalid UTF-8, got %v", got)
		}

		// Byte length > 5 but rune length <= 5 must not truncate.
		if got := trimSnippet("äöü", 5); got != "äöü" {
			t.Errorf("expected untruncated multibyte snippet, got %q", got)
		}
		if got := trimSnippet("abcdef", 3); got != "abc…" {
			t.Errorf("expected 'abc…', got %q", got)
		}

		if !isASCII("abc123") || isASCII("café") {
			t.Error("unexpected isASCII result")
		}

		if !bytesContainsFoldASCII([]byte("abc"), "") {
			t.Error("empty needle should return true")
		}
		if bytesContainsFoldASCII([]byte("ab"), "abc") {
			t.Error("needle longer than haystack should return false")
		}
		if !bytesContainsFoldASCII([]byte("ab__aB_123xyz"), "123xyz") {
			t.Error("expected non-alpha-prefixed fold match")
		}
		if !bytesContainsFoldASCII([]byte("foX foo BAR"), "foo") {
			t.Error("expected match after partial prefix mismatch")
		}
		if bytesContainsFoldASCII([]byte("foX foz"), "foo") {
			t.Error("expected false when needle is absent")
		}
	})

	t.Run("isSkippedGeneratedFile", func(t *testing.T) {
		for _, f := range []string{"package-lock.json", "pnpm-lock.yaml", "yarn.lock", "cargo.lock", "a.min.js", "a.min.css", "a.js.map"} {
			if !isSkippedGeneratedFile(f) {
				t.Errorf("expected %q to be skipped", f)
			}
		}
		if isSkippedGeneratedFile("main.go") {
			t.Error("expected main.go not to be skipped")
		}
	})
}
