package releases

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

func runTestGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func TestParseSemVer(t *testing.T) {
	cases := []struct {
		name       string
		input      string
		wantPrefix string
		wantMaj    int
		wantMin    int
		wantPat    int
		wantOK     bool
	}{
		{"lowercase v", "v1.2.3", "v", 1, 2, 3, true},
		{"uppercase V normalized", "  V2.10.4  ", "v", 2, 10, 4, true},
		{"bare semver", "0.9.1", "", 0, 9, 1, true},
		{"prerelease and build metadata", "v3.4.5-rc.1+build.42", "v", 3, 4, 5, true},
		{"empty string", "", "", 0, 0, 0, false},
		{"missing patch", "v1.2", "", 0, 0, 0, false},
		{"non semver text", "release-2026", "", 0, 0, 0, false},
		{"integer overflow", "v999999999999999999999999999999.0.0", "", 0, 0, 0, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prefix, maj, min, pat, ok := parseSemVer(tc.input)
			if ok != tc.wantOK || prefix != tc.wantPrefix || maj != tc.wantMaj || min != tc.wantMin || pat != tc.wantPat {
				t.Fatalf("parseSemVer(%q) = (%q, %d, %d, %d, %v), want (%q, %d, %d, %d, %v)",
					tc.input, prefix, maj, min, pat, ok,
					tc.wantPrefix, tc.wantMaj, tc.wantMin, tc.wantPat, tc.wantOK)
			}
		})
	}
}

func TestParseConventionalCommitAndBody(t *testing.T) {
	cases := []struct {
		name         string
		subject      string
		body         string
		wantTyp      string
		wantScope    string
		wantBreaking bool
		wantSecurity bool
	}{
		{"bang breaking with scope", "feat(api)!: drop v1", "", "feat", "api", true, false},
		{"breaking change keyword", "chore: contains breaking change in api", "", "chore", "", true, false},
		{"breaking-change keyword", "refactor: breaking-change note", "", "refactor", "", true, false},
		{"breaking colon keyword", "breaking: drop old config", "", "breaking", "", true, false},
		{"bracket breaking", "chore: [BREAKING] remove flag", "", "chore", "", true, false},
		{"breaking space prefix", "BREAKING rename env vars", "", "", "", true, false},
		{"exact breaking", "BREAKING", "", "", "", true, false},
		{"body breaking change crlf", "fix(core): adjust timeout", "line 1\r\nBREAKING CHANGE: default changed\r\n", "fix", "core", true, false},
		{"body breaking-change mid-line", "chore: update", "note: breaking-change: new format", "chore", "", true, false},
		{"body breaking change mid-line", "chore: update", "note: breaking change: new schema", "chore", "", true, false},
		{"empty body not breaking", "feat: add panel", "   \r\n  ", "feat", "", false, false},
		{"non breaking body", "fix: minor tweak", "just a normal explanation", "fix", "", false, false},
		{"sec type", "sec: harden headers", "", "sec", "", false, true},
		{"cve type", "cve: patch parser", "", "cve", "", false, true},
		{"sec scope", "fix(sec): tighten acl", "", "fix", "sec", false, true},
		{"security scope", "chore(security): rotate keys", "", "chore", "security", false, true},
		{"cve mention in subject", "fix: resolve CVE-2026-12345 crash", "", "fix", "", false, true},
		{"plain non-conventional subject", "Update readme wording", "", "", "", false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pc := parseCommit(gitops.CommitInfo{Subject: tc.subject, Body: tc.body})
			if pc.typ != tc.wantTyp || pc.scope != tc.wantScope || pc.breaking != tc.wantBreaking || pc.security != tc.wantSecurity {
				t.Fatalf("parseCommit(%q, %q) = %+v, want {typ:%q scope:%q breaking:%v security:%v}",
					tc.subject, tc.body, pc, tc.wantTyp, tc.wantScope, tc.wantBreaking, tc.wantSecurity)
			}
		})
	}
}

func TestComputeBumpSuggestionBranches(t *testing.T) {
	cases := []struct {
		name        string
		latestTag   string
		commits     []gitops.CommitInfo
		wantRec     string
		wantContain string
	}{
		{
			name:        "whitespace tag treated as initial release",
			latestTag:   "   ",
			commits:     nil,
			wantRec:     "v0.1.0",
			wantContain: "initiales Release",
		},
		{
			name:      "single breaking change singular reason",
			latestTag: "V1.2.3",
			commits: []gitops.CommitInfo{
				{Subject: "feat!: break contract"},
			},
			wantRec:     "v2.0.0",
			wantContain: "1 Breaking Change",
		},
		{
			name:      "multiple breaking changes plural reason",
			latestTag: "v1.2.3",
			commits: []gitops.CommitInfo{
				{Subject: "feat!: break one"},
				{Subject: "fix!: break two"},
			},
			wantRec:     "v2.0.0",
			wantContain: "2 Breaking Changes",
		},
		{
			name:      "single feature singular reason",
			latestTag: "v1.2.3",
			commits: []gitops.CommitInfo{
				{Subject: "feature(ui): add card"},
			},
			wantRec:     "v1.3.0",
			wantContain: "1 neues Feature",
		},
		{
			name:      "multiple features plural reason",
			latestTag: "v1.2.3",
			commits: []gitops.CommitInfo{
				{Subject: "feat: one"},
				{Subject: "feat: two"},
			},
			wantRec:     "v1.3.0",
			wantContain: "2 neue Features",
		},
		{
			name:      "security and fix combined",
			latestTag: "v1.2.3",
			commits: []gitops.CommitInfo{
				{Subject: "security: tighten auth"},
				{Subject: "hotfix: avoid nil panic"},
			},
			wantRec:     "v1.2.4",
			wantContain: "Sicherheits- und Fehlerbehebungen",
		},
		{
			name:      "security only",
			latestTag: "v1.2.3",
			commits: []gitops.CommitInfo{
				{Subject: "sec: harden cookie flags"},
			},
			wantRec:     "v1.2.4",
			wantContain: "Sicherheitsänderungen",
		},
		{
			name:      "fix only via bugfix",
			latestTag: "v1.2.3",
			commits: []gitops.CommitInfo{
				{Subject: "bugfix: correct calculation"},
			},
			wantRec:     "v1.2.4",
			wantContain: "Fehlerbehebungen",
		},
		{
			name:      "maintenance only default patch",
			latestTag: "v1.2.3",
			commits: []gitops.CommitInfo{
				{Subject: "chore: update scripts"},
			},
			wantRec:     "v1.2.4",
			wantContain: "Wartungs-, Doku- oder Refactoring",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ComputeBumpSuggestion(tc.latestTag, tc.commits)
			if got.Recommended != tc.wantRec {
				t.Fatalf("Recommended = %q, want %q", got.Recommended, tc.wantRec)
			}
			if !strings.Contains(got.Reason, tc.wantContain) {
				t.Fatalf("Reason = %q, want substring %q", got.Reason, tc.wantContain)
			}
		})
	}
}

func TestSuggestNextVersionBranches(t *testing.T) {
	if got := suggestNextVersion("", nil); got != "v0.1.0" {
		t.Fatalf("expected v0.1.0 for empty tag, got %q", got)
	}
	if got := suggestNextVersion("nightly", nil); got != "nightly-next" {
		t.Fatalf("expected nightly-next for non-semver tag, got %q", got)
	}
	if got := suggestNextVersion("v1.2.3", []gitops.CommitInfo{{Subject: "feat!: break"}}); got != "v2.0.0" {
		t.Fatalf("expected v2.0.0 for breaking commit, got %q", got)
	}
	if got := suggestNextVersion("v1.2.3", []gitops.CommitInfo{{Subject: "feature: new option"}}); got != "v1.3.0" {
		t.Fatalf("expected v1.3.0 for feature commit, got %q", got)
	}
	if got := suggestNextVersion("v1.2.3", []gitops.CommitInfo{{Subject: "fix: minor"}}); got != "v1.2.4" {
		t.Fatalf("expected v1.2.4 for fix commit, got %q", got)
	}
}

func TestBuildCompareURLEdgeCases(t *testing.T) {
	cases := []struct {
		name     string
		provider string
		baseURL  string
		fullPath string
		fromTag  string
		toTag    string
		want     string
	}{
		{
			name:     "escapes tag segments while preserving slashes",
			provider: "github",
			baseURL:  "https://github.com",
			fullPath: "org/repo",
			fromTag:  "release/v1.0.0+build 1",
			toTag:    "release/v1.1.0",
			want:     "https://github.com/org/repo/compare/release/v1.0.0+build%201...release/v1.1.0",
		},
		{
			name:     "infers github from baseURL without scheme",
			provider: "",
			baseURL:  "github.example.com",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "https://github.example.com/org/repo/compare/v1.0.0...v1.1.0",
		},
		{
			name:     "empty provider and empty baseURL",
			provider: "",
			baseURL:  "",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "unknown host with empty provider",
			provider: "",
			baseURL:  "https://git.example.com",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "empty repo path",
			provider: "github",
			baseURL:  "https://github.com",
			fullPath: "  /.git/  ",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "empty toTag",
			provider: "gitlab",
			baseURL:  "https://gitlab.com",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "   ",
			want:     "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := BuildCompareURL(tc.provider, tc.baseURL, tc.fullPath, tc.fromTag, tc.toTag); got != tc.want {
				t.Fatalf("BuildCompareURL() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestBuildEnhancedChangelogBranches(t *testing.T) {
	commits := []gitops.CommitInfo{
		{Short: "111", Subject: "feature: short only", Author: ""},
		{Short: "", Subject: "bugfix: author only", Author: "Alice"},
		{Short: "", Subject: "doc: neither short nor author", Author: ""},
		{Short: "222", Subject: "cve: patch vulnerability", Author: "Bob"},
		{Short: "333", Subject: "hotfix: crash fix", Author: "Cara"},
	}

	res := BuildEnhancedChangelog("", "v0.9.0", "", "", "", "", commits)
	if !strings.Contains(res.Markdown, "## Unreleased (") {
		t.Fatalf("expected Unreleased heading, got:\n%s", res.Markdown)
	}
	if !strings.Contains(res.Markdown, "_Änderungen seit `v0.9.0` (5 Commits)_") {
		t.Fatalf("expected subtitle without repo name prefix, got:\n%s", res.Markdown)
	}
	for _, want := range []string{
		"- feature: short only (`111`)\n",
		"- bugfix: author only (Alice)\n",
		"- doc: neither short nor author\n",
		"- cve: patch vulnerability (`222`, Bob)\n",
		"- hotfix: crash fix (`333`, Cara)\n",
	} {
		if !strings.Contains(res.Markdown, want) {
			t.Errorf("Markdown missing %q:\n%s", want, res.Markdown)
		}
	}
	if res.FeatureCount != 1 || res.FixCount != 2 || res.SecurityCount != 1 {
		t.Fatalf("unexpected counts: %+v", res)
	}
}

func TestGenerateDraftMarkdownAllGroupsAndEmpty(t *testing.T) {
	commits := []gitops.CommitInfo{
		{Short: "1", Subject: "feat!: break", Author: "A"},
		{Short: "2", Subject: "feature: add feature", Author: "B"},
		{Short: "3", Subject: "hotfix: fix crash", Author: "C"},
		{Short: "4", Subject: "sec: rotate tokens", Author: "D"},
		{Short: "5", Subject: "performance: speed up query", Author: "E"},
		{Short: "6", Subject: "doc: add guide", Author: "F"},
		{Short: "7", Subject: "chore: tidy up", Author: "G"},
	}

	draft := GenerateDraftMarkdown("zenit-ops", "", "v0.1.0", commits)
	for _, want := range []string{
		"_Initiales Release (7 Commits)_",
		"### Breaking Changes",
		"### Neue Features",
		"### Fehlerbehebungen",
		"### Sicherheit",
		"### Refactoring & Performance",
		"### Dokumentation",
		"### Sonstige Änderungen",
	} {
		if !strings.Contains(draft, want) {
			t.Errorf("draft missing %q:\n%s", want, draft)
		}
	}

	emptyDraft := GenerateDraftMarkdown("zenit-ops", "v0.1.0", "v0.1.1", nil)
	if !strings.Contains(emptyDraft, "_Keine neuen Commits seit dem letzten Tag gefunden._") {
		t.Fatalf("expected empty commits notice, got:\n%s", emptyDraft)
	}
}

func TestTagHeadingVariantsAndHasTagHeading(t *testing.T) {
	if got := tagHeadingVariants("   "); got != nil {
		t.Fatalf("expected nil variants for blank tag, got %v", got)
	}
	if got := tagHeadingVariants("V1.2.3"); len(got) != 2 {
		t.Fatalf("expected 2 variants for V1.2.3, got %v", got)
	}
	if got := tagHeadingVariants("release-alpha"); len(got) != 1 {
		t.Fatalf("expected 1 variant for non-numeric tag, got %v", got)
	}

	if hasTagHeading("## v1.0.0\n", "  ") {
		t.Fatal("expected false for blank tag")
	}
	if hasTagHeading("Not a heading v1.0.0\n", "v1.0.0") {
		t.Fatal("expected false when tag only appears outside heading")
	}
	if !hasTagHeading("# Changelog\r\n\r\n## V1.0.0 — 2026-12-01\r\n", "1.0.0") {
		t.Fatal("expected true for CRLF uppercase V heading")
	}
	if !hasTagHeading("### [v2.3.4] - 2026-12-01\n", "v2.3.4") {
		t.Fatal("expected true for ### heading matching tag")
	}
}

func TestMergeChangelogContent(t *testing.T) {
	section := "## v2.0.0\n\n- new"

	cases := []struct {
		name     string
		existing string
		want     string
	}{
		{
			name:     "empty existing",
			existing: "   \r\n  ",
			want:     "# Changelog\n\n## v2.0.0\n\n- new\n",
		},
		{
			name:     "firstH2 at line 0 without trailing newline",
			existing: "## v1.0.0\n- old",
			want:     "## v2.0.0\n\n- new\n\n## v1.0.0\n- old\n",
		},
		{
			name:     "firstH2 after blank lines only",
			existing: "\n\n## v1.0.0\n- old\n",
			want:     "## v2.0.0\n\n- new\n\n## v1.0.0\n- old\n",
		},
		{
			name:     "firstH2 after intro without trailing newline",
			existing: "# Changelog\n\nIntro\n\n## v1.0.0\n- old",
			want:     "# Changelog\n\nIntro\n\n## v2.0.0\n\n- new\n\n## v1.0.0\n- old\n",
		},
		{
			name:     "H1 with leading blank lines and no H2",
			existing: "\n# Changelog\n\nIntro line\n",
			want:     "\n# Changelog\n\nIntro line\n\n## v2.0.0\n\n- new\n",
		},
		{
			name:     "plain text without H1 or H2 and no trailing newline",
			existing: "Legacy notes line",
			want:     "## v2.0.0\n\n- new\n\nLegacy notes line\n",
		},
		{
			name:     "crlf normalized",
			existing: "## v1.0.0\r\n- old\r\n",
			want:     "## v2.0.0\n\n- new\n\n## v1.0.0\n- old\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := mergeChangelogContent(tc.existing, section); got != tc.want {
				t.Fatalf("mergeChangelogContent() =\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

func TestResolveSafeChangelogPathAndReadEdges(t *testing.T) {
	if _, err := resolveSafeChangelogPath("  ", true); err == nil {
		t.Fatal("expected error for empty repoPath")
	}
	if _, err := resolveSafeChangelogPath(filepath.Join(t.TempDir(), "missing"), true); err == nil {
		t.Fatal("expected error for missing repoPath")
	}

	filePath := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(filePath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveSafeChangelogPath(filePath, true); err == nil {
		t.Fatal("expected error when repoPath is a file")
	}

	repoDir := t.TempDir()
	changelogDir := filepath.Join(repoDir, "CHANGELOG.md")
	if err := os.Mkdir(changelogDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveSafeChangelogPath(repoDir, true); err == nil {
		t.Fatal("expected error when CHANGELOG.md is a directory")
	}
	if content, exists := ReadExistingChangelog(repoDir, 1024); exists || content != "" {
		t.Fatalf("expected missing/invalid read for directory, got (%q, %v)", content, exists)
	}
	if err := os.Remove(changelogDir); err != nil {
		t.Fatal(err)
	}

	// Internal symlink pointing to a regular file inside repo.
	realNotes := filepath.Join(repoDir, "NOTES.md")
	if err := os.WriteFile(realNotes, []byte("# Notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realNotes, changelogDir); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveSafeChangelogPath(repoDir, false); err == nil {
		t.Fatal("expected error when symlink is disallowed")
	}
	if _, err := resolveSafeChangelogPath(repoDir, true); err != nil {
		t.Fatalf("expected internal symlink to be allowed for read: %v", err)
	}
	if content, exists := ReadExistingChangelog(repoDir, 1024); !exists || content != "# Notes\n" {
		t.Fatalf("expected internal symlink content, got (%q, %v)", content, exists)
	}

	// Internal symlink pointing to a directory inside repo.
	subDir := filepath.Join(repoDir, "subdir")
	if err := os.Mkdir(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(changelogDir)
	if err := os.Symlink(subDir, changelogDir); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveSafeChangelogPath(repoDir, true); err == nil {
		t.Fatal("expected error for internal symlink to directory")
	}

	// Dangling symlink inside repo.
	_ = os.Remove(changelogDir)
	if err := os.Symlink(filepath.Join(repoDir, "does-not-exist.md"), changelogDir); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveSafeChangelogPath(repoDir, true); err == nil {
		t.Fatal("expected error for dangling symlink")
	}

	// Unreadable CHANGELOG.md (non-root only).
	if os.Geteuid() != 0 {
		_ = os.Remove(changelogDir)
		if err := os.WriteFile(changelogDir, []byte("# Secret\n"), 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(changelogDir, 0o600) })
		if content, exists := ReadExistingChangelog(repoDir, 1024); exists || content != "" {
			t.Fatalf("expected false for unreadable file, got (%q, %v)", content, exists)
		}
		if _, err := PrependChangelogFile(repoDir, "v1.0.0", "## v1.0.0\n- x"); err == nil {
			t.Fatal("expected error when PrependChangelogFile cannot read existing CHANGELOG.md")
		}
	}
}

func TestPrependChangelogFileEdgeCases(t *testing.T) {
	t.Run("preserves 0600 permissions and handles bare tag duplicate", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, "CHANGELOG.md")
		if err := os.WriteFile(p, []byte("## v1.0.0\n- init"), 0o600); err != nil {
			t.Fatal(err)
		}

		dup, err := PrependChangelogFile(dir, "1.0.0", "## 1.0.0\n- dup")
		if err != nil {
			t.Fatal(err)
		}
		if !dup.AlreadyPresent {
			t.Fatalf("expected AlreadyPresent=true for bare tag variant, got %+v", dup)
		}

		res, err := PrependChangelogFile(dir, "v1.1.0", "## v1.1.0\n- feat: next")
		if err != nil {
			t.Fatal(err)
		}
		if !res.Updated || res.Created {
			t.Fatalf("expected Updated=true, got %+v", res)
		}
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("expected mode 0600 preserved, got %o", info.Mode().Perm())
		}
	})

	t.Run("rejects directory named CHANGELOG.md", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "CHANGELOG.md"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := PrependChangelogFile(dir, "v1.0.0", "## v1.0.0\n- x"); err == nil {
			t.Fatal("expected error when CHANGELOG.md is a directory")
		}
	})
}

func TestServiceLifecyclePlanAndErrors(t *testing.T) {
	t.Run("NewService rejects file path as dataDir", func(t *testing.T) {
		filePath := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(filePath, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := NewService(filePath); err == nil {
			t.Fatal("expected NewService error when dataDir is a file")
		}
	})

	t.Run("NewService rejects corrupt and directory releases.json while tolerating missing and null", func(t *testing.T) {
		svcMissing, err := NewService(t.TempDir())
		if err != nil {
			t.Fatalf("expected nil error when releases.json is missing, got %v", err)
		}
		if svcMissing.checklists == nil || len(svcMissing.checklists) != 0 {
			t.Fatalf("expected empty non-nil checklists when releases.json is missing, got %#v", svcMissing.checklists)
		}

		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "releases.json"), []byte("{not-json"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := NewService(dir); err == nil {
			t.Fatal("expected NewService error for corrupt JSON")
		}

		if err := os.WriteFile(filepath.Join(dir, "releases.json"), []byte("null"), 0o600); err != nil {
			t.Fatal(err)
		}
		svc, err := NewService(dir)
		if err != nil {
			t.Fatalf("expected nil error after null JSON, got %v", err)
		}
		if svc.checklists == nil || len(svc.checklists) != 0 {
			t.Fatalf("expected empty non-nil checklists after null JSON, got %#v", svc.checklists)
		}
		if err := svc.load(); err != nil || svc.checklists == nil {
			t.Fatalf("expected non-nil checklists on reload of null JSON, err=%v", err)
		}

		dirWithSubdir := t.TempDir()
		storeDir := filepath.Join(dirWithSubdir, "releases.json")
		if err := os.Mkdir(storeDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := NewService(dirWithSubdir); err == nil {
			t.Fatal("expected NewService error when releases.json is a directory")
		}
		svc2 := &Service{storePath: storeDir, checklists: map[string][]ChecklistItem{}}
		if err := svc2.load(); err == nil {
			t.Fatal("expected load error when releases.json is a directory")
		}
	})

	t.Run("UpdateChecklist normalizes nil and saveLocked handles write errors", func(t *testing.T) {
		dir := t.TempDir()
		svc, err := NewService(dir)
		if err != nil {
			t.Fatal(err)
		}
		items, err := svc.UpdateChecklist("ws-nil", nil)
		if err != nil {
			t.Fatal(err)
		}
		if items == nil || len(items) != 0 {
			t.Fatalf("expected empty non-nil slice, got %#v", items)
		}

		// Rename failure when storePath is a non-empty directory.
		badDir := t.TempDir()
		storeDir := filepath.Join(badDir, "releases.json")
		if err := os.Mkdir(storeDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(storeDir, "keep"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		svcBad := &Service{storePath: storeDir, checklists: map[string][]ChecklistItem{}}
		if _, err := svcBad.UpdateChecklist("ws-1", []ChecklistItem{{ID: "a", Label: "A"}}); err == nil {
			t.Fatal("expected error when storePath is a non-empty directory")
		}
		entries, _ := os.ReadDir(badDir)
		if len(entries) != 1 || entries[0].Name() != "releases.json" {
			t.Fatalf("expected failed temp file to be cleaned up, got %v", entries)
		}

		// MkdirAll failure when parent path is a regular file.
		parentFile := filepath.Join(t.TempDir(), "parent-file")
		if err := os.WriteFile(parentFile, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		svcParentFile := &Service{storePath: filepath.Join(parentFile, "releases.json"), checklists: map[string][]ChecklistItem{}}
		if err := svcParentFile.saveLocked(); err == nil {
			t.Fatal("expected saveLocked error when parent dir is a file")
		}

		// CreateTemp failure on read-only directory (non-root only).
		if os.Geteuid() != 0 {
			roDir := t.TempDir()
			if err := os.Chmod(roDir, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(roDir, 0o700) })
			svcRO := &Service{storePath: filepath.Join(roDir, "releases.json"), checklists: map[string][]ChecklistItem{}}
			if err := svcRO.saveLocked(); err == nil {
				t.Fatal("expected saveLocked error on read-only directory")
			}
		}
	})

	t.Run("Plan on non-git dir and real git repo plus BuildRefinePrompt", func(t *testing.T) {
		svc, err := NewService(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}

		// Non-git dir falls back to empty commits and default checklist.
		nonGit := t.TempDir()
		planEmpty, err := svc.Plan(context.Background(), "ws-empty", "EmptyApp", nonGit)
		if err != nil {
			t.Fatal(err)
		}
		if planEmpty.LatestTag != "" || planEmpty.SuggestedNext != "v0.1.0" || len(planEmpty.Commits) != 0 {
			t.Fatalf("unexpected non-git plan: %+v", planEmpty)
		}
		if len(planEmpty.Checklist) != len(defaultChecklist()) {
			t.Fatalf("expected default checklist (%d), got %d", len(defaultChecklist()), len(planEmpty.Checklist))
		}

		// Real temp git repository with tag and commits since tag.
		repoDir := t.TempDir()
		runTestGit(t, repoDir, "init")
		runTestGit(t, repoDir, "config", "user.name", "Test User")
		runTestGit(t, repoDir, "config", "user.email", "test@example.com")
		if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("init\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runTestGit(t, repoDir, "add", "README.md")
		runTestGit(t, repoDir, "commit", "-m", "chore: initial commit")
		runTestGit(t, repoDir, "tag", "v0.2.0")

		if err := os.WriteFile(filepath.Join(repoDir, "app.go"), []byte("package main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runTestGit(t, repoDir, "add", "app.go")
		runTestGit(t, repoDir, "commit", "-m", "feat(core): add app entrypoint")

		customChecklist := []ChecklistItem{{ID: "custom", Label: "Custom check", Done: true}}
		if _, err := svc.UpdateChecklist("ws-git", customChecklist); err != nil {
			t.Fatal(err)
		}

		plan, err := svc.Plan(context.Background(), "ws-git", "Zenit Demo", repoDir)
		if err != nil {
			t.Fatal(err)
		}
		if plan.LatestTag != "v0.2.0" || plan.SuggestedNext != "v0.3.0" {
			t.Fatalf("unexpected git plan tags: latest=%q next=%q", plan.LatestTag, plan.SuggestedNext)
		}
		if len(plan.Commits) != 1 || !strings.Contains(plan.DraftMarkdown, "add app entrypoint") {
			t.Fatalf("unexpected git plan commits/draft: commits=%+v draft=\n%s", plan.Commits, plan.DraftMarkdown)
		}
		if len(plan.Checklist) != 1 || plan.Checklist[0].ID != "custom" {
			t.Fatalf("expected persisted custom checklist, got %+v", plan.Checklist)
		}

		prompt := svc.BuildRefinePrompt(plan)
		for _, want := range []string{"Zenit Demo", "v0.3.0", "v0.2.0", "add app entrypoint"} {
			if !strings.Contains(prompt, want) {
				t.Errorf("BuildRefinePrompt missing %q:\n%s", want, prompt)
			}
		}

		// Empty persisted checklist falls back to defaultChecklist().
		if _, err := svc.UpdateChecklist("ws-git", []ChecklistItem{}); err != nil {
			t.Fatal(err)
		}
		planDefault, err := svc.Plan(context.Background(), "ws-git", "Zenit Demo", repoDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(planDefault.Checklist) != len(defaultChecklist()) {
			t.Fatalf("expected default checklist fallback, got %+v", planDefault.Checklist)
		}
	})
}

func TestEvaluatePreflightEdgeCases(t *testing.T) {
	// nil report must be a safe no-op.
	EvaluatePreflight(nil)

	fixedTime := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	emptyRep := ReleasePreflightReport{EvaluatedAt: fixedTime}
	EvaluatePreflight(&emptyRep)
	if !emptyRep.EvaluatedAt.Equal(fixedTime) {
		t.Fatalf("expected pre-set EvaluatedAt to be preserved on empty checks, got %v", emptyRep.EvaluatedAt)
	}

	rep := ReleasePreflightReport{
		EvaluatedAt: fixedTime,
		Checks: []PreflightCheck{
			{ID: "c1", Label: "  ", Status: "  PASS  ", Message: ""},
			{ID: "c2", Label: "Lint", Status: "unknown_state", Message: "  skipped  "},
			{ID: "c3", Label: "Gate", Status: " FAIL ", Message: ""},
		},
	}
	EvaluatePreflight(&rep)

	if rep.Ready {
		t.Fatal("expected Ready=false with fail check")
	}
	// (1.0 + 0.5 + 0.0) / 3 = 0.5 -> 50
	if rep.Score != 50 {
		t.Fatalf("expected Score=50, got %d", rep.Score)
	}
	if len(rep.Warnings) != 1 || rep.Warnings[0] != "Lint: skipped" {
		t.Fatalf("unexpected warnings: %+v", rep.Warnings)
	}
	if len(rep.Blockers) != 1 || rep.Blockers[0] != "Gate" {
		t.Fatalf("unexpected blockers: %+v", rep.Blockers)
	}
	if !rep.EvaluatedAt.Equal(fixedTime) {
		t.Fatalf("expected pre-set EvaluatedAt to be preserved, got %v", rep.EvaluatedAt)
	}
}

func TestBuildAIReleasePlanPromptEdgeCases(t *testing.T) {
	prs := make([]IncludedPR, 27)
	for i := range prs {
		prs[i] = IncludedPR{Number: i + 1, Title: fmt.Sprintf("PR-%d", i+1), State: "merged"}
	}
	tasks := make([]IncludedTask, 27)
	for i := range tasks {
		tasks[i] = IncludedTask{ID: fmt.Sprintf("t-%d", i+1), Title: fmt.Sprintf("Task-%d", i+1), Status: "done"}
	}

	rep := ReleasePreflightReport{
		WorkspaceID:   "ws-fallback",
		WorkspaceName: "   ",
		LayerID:       "",
		Checks:        nil,
		Warnings:      []string{"Manual check pending"},
		IncludedPRs:   prs,
		IncludedTasks: tasks,
		Ready:         true,
		Score:         90,
	}

	// Build changelog > 16 KiB with multi-byte 'Ä' spanning byte 16384.
	longChangelog := strings.Repeat("a", maxReleasePlanChangelogBytes-1) + "Ä" + strings.Repeat("b", 50)
	prompt := BuildAIReleasePlanPrompt(rep, "", "", longChangelog, "")

	for _, want := range []string{
		"**ws-fallback**",
		"- Layer: —",
		"- Letzter Tag: —",
		"- Ziel-Tag / Vorschlag: —",
		"- Target-Ref / Branch: —",
		"BEREIT (READY)",
		"Keine automatisierten Checks vorhanden.",
		"### Warnungen",
		"- Manual check pending",
		"- #25 PR-25 (merged)",
		"- [done] Task-25 (Prio: —)",
		"... (gekuerzt)",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
	for _, unwanted := range []string{
		"PR-26",
		"Task-26",
		"Zusaetzliche Anweisungen des Nutzers",
	} {
		if strings.Contains(prompt, unwanted) {
			t.Errorf("prompt should not contain %q", unwanted)
		}
	}
	if !utf8.ValidString(prompt) {
		t.Fatal("truncated prompt is not valid UTF-8")
	}
}

func TestTruncateReleaseUTF8(t *testing.T) {
	if got := truncateReleaseUTF8("hello", 0); got != "hello" {
		t.Fatalf("expected unchanged string when maxBytes <= 0, got %q", got)
	}
	if got := truncateReleaseUTF8("hello", 10); got != "hello" {
		t.Fatalf("expected unchanged short string, got %q", got)
	}
	// 'ä' is 2 bytes: bytes 1..2 of "aäb"
	got := truncateReleaseUTF8("aäb", 2)
	if !utf8.ValidString(got) || got != "a\n... (gekuerzt)" {
		t.Fatalf("unexpected UTF-8 truncation result: %q", got)
	}
}
