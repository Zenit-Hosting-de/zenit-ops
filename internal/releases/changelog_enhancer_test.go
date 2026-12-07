package releases

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBuildCompareURL(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		baseURL  string
		fullPath string
		fromTag  string
		toTag    string
		want     string
	}{
		{
			name:     "github standard",
			provider: "github",
			baseURL:  "https://github.com/",
			fullPath: "/acme-org/demo-app.git/",
			fromTag:  "v0.1.0",
			toTag:    "v0.2.0",
			want:     "https://github.com/acme-org/demo-app/compare/v0.1.0...v0.2.0",
		},
		{
			name:     "github default baseURL",
			provider: "github",
			baseURL:  "",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "https://github.com/org/repo/compare/v1.0.0...v1.1.0",
		},
		{
			name:     "gitlab self-hosted with subgroups",
			provider: "gitlab",
			baseURL:  "https://git.zenit.internal/",
			fullPath: "platform/core/zenit-ops",
			fromTag:  "v2.0.0",
			toTag:    "v2.1.0-rc.1",
			want:     "https://git.zenit.internal/platform/core/zenit-ops/-/compare/v2.0.0...v2.1.0-rc.1",
		},
		{
			name:     "gitlab default baseURL",
			provider: "gitlab",
			baseURL:  "",
			fullPath: "group/project",
			fromTag:  "1.0.0",
			toTag:    "1.0.1",
			want:     "https://gitlab.com/group/project/-/compare/1.0.0...1.0.1",
		},
		{
			name:     "infer provider from baseURL",
			provider: "",
			baseURL:  "gitlab.example.com",
			fullPath: "team/app",
			fromTag:  "v0.1.0",
			toTag:    "v0.2.0",
			want:     "https://gitlab.example.com/team/app/-/compare/v0.1.0...v0.2.0",
		},
		{
			name:     "missing fromTag returns empty",
			provider: "github",
			baseURL:  "https://github.com",
			fullPath: "org/repo",
			fromTag:  "",
			toTag:    "v0.1.0",
			want:     "",
		},
		{
			name:     "identical tags returns empty",
			provider: "github",
			baseURL:  "https://github.com",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.0.0",
			want:     "",
		},
		{
			name:     "unsupported provider returns empty",
			provider: "bitbucket",
			baseURL:  "https://bitbucket.org",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildCompareURL(tc.provider, tc.baseURL, tc.fullPath, tc.fromTag, tc.toTag)
			if got != tc.want {
				t.Fatalf("BuildCompareURL() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPrependChangelogFile(t *testing.T) {
	t.Run("creates new CHANGELOG.md and stays idempotent", func(t *testing.T) {
		dir := t.TempDir()
		section1 := "## v0.1.0 (2026-12-01)\n\n### Neue Features\n- feat: initial release\n"

		res, err := PrependChangelogFile(dir, "v0.1.0", section1)
		if err != nil {
			t.Fatalf("PrependChangelogFile create failed: %v", err)
		}
		if !res.Created || res.Updated || res.AlreadyPresent || res.BytesWritten <= 0 {
			t.Fatalf("unexpected create result: %+v", res)
		}

		// No temporary file should remain.
		if _, err := os.Stat(filepath.Join(dir, "CHANGELOG.md.tmp")); !os.IsNotExist(err) {
			t.Fatalf("expected CHANGELOG.md.tmp to be cleaned up")
		}

		raw, err := os.ReadFile(res.Path)
		if err != nil {
			t.Fatal(err)
		}
		content := string(raw)
		if !strings.HasPrefix(content, "# Changelog\n") {
			t.Fatalf("expected # Changelog header, got:\n%s", content)
		}
		if !strings.Contains(content, "## v0.1.0 (2026-12-01)") {
			t.Fatalf("expected v0.1.0 section in created file:\n%s", content)
		}

		// Calling again with same tag must be idempotent.
		dup, err := PrependChangelogFile(dir, "v0.1.0", section1)
		if err != nil {
			t.Fatalf("duplicate PrependChangelogFile failed: %v", err)
		}
		if dup.Created || dup.Updated || !dup.AlreadyPresent || dup.BytesWritten != 0 {
			t.Fatalf("expected idempotent AlreadyPresent result, got %+v", dup)
		}
	})

	t.Run("prepends under # Changelog intro preserving header and order", func(t *testing.T) {
		dir := t.TempDir()
		existing := `# Changelog

Custom project intro line.

## v0.2.0-rc.1 (2026-11-28)

### Neue Features
- feat: rc preview
`
		if err := os.WriteFile(filepath.Join(dir, "CHANGELOG.md"), []byte(existing), 0o644); err != nil {
			t.Fatal(err)
		}

		// v0.2.0 must NOT be falsely treated as duplicate of v0.2.0-rc.1.
		section2 := "## v0.2.0 (2026-12-02)\n\n### Neue Features\n- feat: final release\n"
		res, err := PrependChangelogFile(dir, "v0.2.0", section2)
		if err != nil {
			t.Fatalf("PrependChangelogFile prepend failed: %v", err)
		}
		if res.Created || !res.Updated || res.AlreadyPresent || res.BytesWritten <= 0 {
			t.Fatalf("unexpected update result: %+v", res)
		}

		raw, err := os.ReadFile(filepath.Join(dir, "CHANGELOG.md"))
		if err != nil {
			t.Fatal(err)
		}
		got := string(raw)
		idxHeader := strings.Index(got, "# Changelog\n\nCustom project intro line.")
		idxNew := strings.Index(got, "## v0.2.0 (2026-12-02)")
		idxOld := strings.Index(got, "## v0.2.0-rc.1 (2026-11-28)")
		if idxHeader != 0 || !(idxHeader < idxNew && idxNew < idxOld) {
			t.Fatalf("unexpected layout after prepend (header=%d, new=%d, old=%d):\n%s", idxHeader, idxNew, idxOld, got)
		}
	})

	t.Run("prepends to header-only CHANGELOG.md", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "CHANGELOG.md"), []byte("# Changelog\n\nIntro only.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		res, err := PrependChangelogFile(dir, "v0.1.0", "## v0.1.0 (2026-12-02)\n\n- init\n")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !res.Updated {
			t.Fatalf("expected Updated=true, got %+v", res)
		}
		raw, _ := os.ReadFile(filepath.Join(dir, "CHANGELOG.md"))
		if !strings.HasPrefix(string(raw), "# Changelog\n\nIntro only.\n\n## v0.1.0") {
			t.Fatalf("unexpected content:\n%s", string(raw))
		}
	})

	t.Run("rejects symlink escaping repoPath and invalid inputs", func(t *testing.T) {
		outerDir := t.TempDir()
		outsideFile := filepath.Join(outerDir, "outside.md")
		if err := os.WriteFile(outsideFile, []byte("secret"), 0o600); err != nil {
			t.Fatal(err)
		}

		repoDir := t.TempDir()
		if err := os.Symlink(outsideFile, filepath.Join(repoDir, "CHANGELOG.md")); err != nil {
			t.Fatal(err)
		}

		if _, err := PrependChangelogFile(repoDir, "v1.0.0", "## v1.0.0\n- test"); err == nil {
			t.Fatal("expected error when CHANGELOG.md is a symlink")
		}
		// Ensure outside file was untouched.
		gotOutside, _ := os.ReadFile(outsideFile)
		if string(gotOutside) != "secret" {
			t.Fatalf("outside file was modified: %q", string(gotOutside))
		}

		if _, err := PrependChangelogFile("", "v1.0.0", "## v1.0.0"); err == nil {
			t.Fatal("expected error for empty repoPath")
		}
		if _, err := PrependChangelogFile(repoDir, "v1.0.0", "   "); err == nil {
			t.Fatal("expected error for empty sectionMarkdown")
		}
	})
}

func TestReadExistingChangelog(t *testing.T) {
	t.Run("missing file returns false", func(t *testing.T) {
		dir := t.TempDir()
		content, exists := ReadExistingChangelog(dir, 0)
		if exists || content != "" {
			t.Fatalf("expected (\"\", false), got (%q, %v)", content, exists)
		}
	})

	t.Run("reads full file and respects maxBytes with UTF-8 safety", func(t *testing.T) {
		dir := t.TempDir()
		text := "# Changelog\n\n## v1.0.0\n- Änderungen für Übersicht — erfolgreich\n"
		if err := os.WriteFile(filepath.Join(dir, "CHANGELOG.md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}

		full, exists := ReadExistingChangelog(dir, 0)
		if !exists || full != text {
			t.Fatalf("expected full content, exists=%v got=%q", exists, full)
		}

		// Pick a cap that cuts inside a multi-byte UTF-8 character ('Ä' at byte index 25..26).
		idxUmlaut := strings.Index(text, "Ä")
		truncated, exists := ReadExistingChangelog(dir, idxUmlaut+1)
		if !exists {
			t.Fatal("expected exists=true for truncated read")
		}
		if len(truncated) > idxUmlaut+1 {
			t.Fatalf("expected truncated length <= %d, got %d", idxUmlaut+1, len(truncated))
		}
		if !utf8.ValidString(truncated) {
			t.Fatalf("truncated string is not valid UTF-8: %q", truncated)
		}
	})

	t.Run("refuses symlink pointing outside repoPath", func(t *testing.T) {
		outerDir := t.TempDir()
		outsideFile := filepath.Join(outerDir, "secret.txt")
		if err := os.WriteFile(outsideFile, []byte("top-secret"), 0o600); err != nil {
			t.Fatal(err)
		}

		repoDir := t.TempDir()
		if err := os.Symlink(outsideFile, filepath.Join(repoDir, "CHANGELOG.md")); err != nil {
			t.Fatal(err)
		}

		content, exists := ReadExistingChangelog(repoDir, 1024)
		if exists || content != "" {
			t.Fatalf("expected symlink escape to be rejected, got (%q, %v)", content, exists)
		}
	})
}

func TestEnhancerTypesJSONTags(t *testing.T) {
	fr := ChangelogFileResult{Path: "/repo/CHANGELOG.md", Created: true, Updated: false, AlreadyPresent: false, BytesWritten: 42}
	raw, err := json.Marshal(fr)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"path"`, `"created"`, `"updated"`, `"alreadyPresent"`, `"bytesWritten"`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("ChangelogFileResult JSON missing key %s: %s", key, string(raw))
		}
	}
}
