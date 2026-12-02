package releases

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

func TestBreakingChangeInCommitBodyAndDraftSections(t *testing.T) {
	commits := []gitops.CommitInfo{
		{
			Short:   "aaa1111",
			Subject: "feat(api): rotate session format",
			Body:    "Details about migration.\n\nBREAKING CHANGE: legacy cookies are no longer accepted",
			Author:  "Alice",
		},
		{
			Short:   "bbb2222",
			Subject: "refactor(db): update driver",
			Body:    "BREAKING-CHANGE: minimum PostgreSQL version is now 16",
			Author:  "Bob",
		},
		{
			Short:   "ccc3333",
			Subject: "security(auth): fix CVE-2026-9999 token leak",
			Author:  "Cara",
		},
		{
			Short:   "ddd4444",
			Subject: "feat(ui): add hunk staging view",
			Author:  "Dan",
		},
		{
			Short:   "eee5555",
			Subject: "fix(git): handle delete/modify conflicts",
			Author:  "Eve",
		},
	}

	// suggestNextVersion must recommend Major bump from body BREAKING CHANGE footer.
	next := suggestNextVersion("v1.4.2", commits)
	if next != "v2.0.0" {
		t.Fatalf("suggestNextVersion = %q, want v2.0.0", next)
	}

	// ComputeBumpSuggestion must also recommend Major bump.
	bump := ComputeBumpSuggestion("v1.4.2", commits)
	if bump.Recommended != "v2.0.0" {
		t.Fatalf("ComputeBumpSuggestion.Recommended = %q, want v2.0.0", bump.Recommended)
	}

	// BuildEnhancedChangelog counts both body-breaking commits and security commit.
	enhanced := BuildEnhancedChangelog("zenit-ops", "v1.4.2", "v2.0.0", "github", "https://github.com", "Zenit-Hosting-de/zenit-ops", commits)
	if enhanced.BreakingCount != 2 {
		t.Fatalf("BreakingCount = %d, want 2", enhanced.BreakingCount)
	}
	if enhanced.SecurityCount != 1 {
		t.Fatalf("SecurityCount = %d, want 1", enhanced.SecurityCount)
	}

	// GenerateDraftMarkdown includes Breaking Changes AND Sicherheit sections.
	draft := GenerateDraftMarkdown("zenit-ops", "v1.4.2", next, commits)
	for _, want := range []string{
		"### Breaking Changes",
		"rotate session format",
		"update driver",
		"### Sicherheit",
		"CVE-2026-9999",
		"### Neue Features",
		"### Fehlerbehebungen",
	} {
		if !strings.Contains(draft, want) {
			t.Errorf("GenerateDraftMarkdown missing %q:\n%s", want, draft)
		}
	}
}

func TestHasTagHeading_VPrefixVariants(t *testing.T) {
	cases := []struct {
		name    string
		content string
		tag     string
		want    bool
	}{
		{"v tag matches bare heading", "# Changelog\n\n## 1.2.0 (2026-12-01)\n- fix\n", "v1.2.0", true},
		{"bare tag matches v heading", "# Changelog\n\n## [v1.2.0] - 2026-12-01\n- fix\n", "1.2.0", true},
		{"exact match", "## v1.2.0 (2026-12-01)\n", "v1.2.0", true},
		{"does not match prerelease", "## v1.2.0-rc.1 (2026-12-01)\n", "v1.2.0", false},
		{"bare tag does not match prerelease", "## 1.2.0-rc.1 (2026-12-01)\n", "1.2.0", false},
		{"does not match longer version", "## v1.2.01 (2026-12-01)\n", "v1.2.0", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasTagHeading(tc.content, tc.tag); got != tc.want {
				t.Fatalf("hasTagHeading(%q, %q) = %v, want %v", tc.content, tc.tag, got, tc.want)
			}
		})
	}
}

func TestSaveLocked_AtomicTempFileNoLeftovers(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateChecklist("ws-atomic", []ChecklistItem{{ID: "a", Label: "Tests", Done: true}}); err != nil {
		t.Fatalf("UpdateChecklist failed: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "releases.json" {
		t.Fatalf("expected only releases.json with no leftover temp files, got %v", entries)
	}
	info, err := os.Stat(filepath.Join(dir, "releases.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected releases.json mode 0600, got %o", info.Mode().Perm())
	}
}
