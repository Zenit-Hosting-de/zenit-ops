package gitops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestGitHistoryExtraValidators(t *testing.T) {
	t.Run("repoPath", func(t *testing.T) {
		got, err := hbValidateRepoPath("  /tmp/my-repo  ")
		if err != nil || got != "/tmp/my-repo" {
			t.Fatalf("hbValidateRepoPath valid = (%q, %v), want (%q, nil)", got, err, "/tmp/my-repo")
		}
		for _, bad := range []string{"", "   \t\n  ", "/tmp/repo\x00bad"} {
			if _, err := hbValidateRepoPath(bad); err == nil {
				t.Fatalf("hbValidateRepoPath(%q) expected error", bad)
			}
		}
	})

	t.Run("branchAndTagName", func(t *testing.T) {
		maxLen := strings.Repeat("a", 256)
		for _, valid := range []string{
			"main",
			"  feat/sub/item_1.0  ",
			"release/2026.12",
			maxLen,
		} {
			got, err := hbValidateBranchName(valid, "branch")
			if err != nil || got != strings.TrimSpace(valid) {
				t.Fatalf("hbValidateBranchName(%q) = (%q, %v), want trimmed valid", valid, got, err)
			}
		}
		for _, bad := range []string{
			"",
			"   ",
			strings.Repeat("a", 257),
			"-lead",
			".hidden",
			"/slash",
			"trail.",
			"trail/",
			"branch.lock",
			"@",
			"a..b",
			"a//b",
			"ref@{0}",
			"a/.b",
			"bad name",
			"tab\tname",
			"nl\nname",
			"cr\rname",
			"nul\x00name",
			"ctl\x1fname",
			"del\x7fname",
			"a~1",
			"a^1",
			"a:b",
			"a?b",
			"a*b",
			"a[b",
			`a\b`,
		} {
			if _, err := hbValidateBranchName(bad, "branch"); err == nil {
				t.Fatalf("hbValidateBranchName(%q) expected error", bad)
			}
		}
	})

	t.Run("revision", func(t *testing.T) {
		for _, valid := range []string{"HEAD", "  HEAD~2  ", "HEAD^", "origin/main", "v1.2.3"} {
			got, err := hbValidateRevision(valid)
			if err != nil || got != strings.TrimSpace(valid) {
				t.Fatalf("hbValidateRevision(%q) = (%q, %v), want trimmed valid", valid, got, err)
			}
		}
		for _, bad := range []string{
			"",
			"   ",
			strings.Repeat("r", 257),
			"-hard",
			"a..b",
			"HEAD@{1}",
			"a b",
			"a\nb",
			"a?b",
			"a*b",
			"a[b",
			`a\b`,
			"HEAD;id",
		} {
			if _, err := hbValidateRevision(bad); err == nil {
				t.Fatalf("hbValidateRevision(%q) expected error", bad)
			}
		}
	})

	t.Run("commitRef", func(t *testing.T) {
		for _, valid := range []string{"HEAD", "HEAD~2^1", "refs/heads/main", "  origin/feat-1  "} {
			got, err := hbValidateCommitRef(valid)
			if err != nil || got != strings.TrimSpace(valid) {
				t.Fatalf("hbValidateCommitRef(%q) = (%q, %v), want trimmed valid", valid, got, err)
			}
		}
		badList := []string{
			"", "   ", strings.Repeat("c", 257),
			"-r", ".dot", "/abs", "~1", "^1",
			"end.", "end/", "end.lock",
			"a..b", "a//b", "a/.b", "a@{0}",
			"has space", "has\nline",
		}
		for _, ch := range []string{":", "?", "*", "[", `\`, ";", "|", "&", "$", "`", "(", ")", "<", ">", `"`, "'", "!", "{", "}"} {
			badList = append(badList, "ref"+ch+"x")
		}
		for _, bad := range badList {
			if _, err := hbValidateCommitRef(bad); err == nil {
				t.Fatalf("hbValidateCommitRef(%q) expected error", bad)
			}
		}
	})

	t.Run("logRevSpec", func(t *testing.T) {
		if got, err := hbValidateLogRevSpec("   "); err != nil || got != "" {
			t.Fatalf("hbValidateLogRevSpec empty = (%q, %v), want (\"\", nil)", got, err)
		}
		for _, valid := range []string{"main", "HEAD~5..HEAD", "main...feat/x", "  v1.0..v2.0  "} {
			got, err := hbValidateLogRevSpec(valid)
			if err != nil || got != strings.TrimSpace(valid) {
				t.Fatalf("hbValidateLogRevSpec(%q) = (%q, %v), want trimmed valid", valid, got, err)
			}
		}
		for _, bad := range []string{
			strings.Repeat("x", 257),
			"--all",
			"HEAD@{0}..HEAD",
			"main;id",
			"HEAD..",
			"..HEAD",
			"main...",
			"...main",
			"a..b..c",
			"a...b...c",
			"feat.lock..HEAD",
			"HEAD..^main",
		} {
			if _, err := hbValidateLogRevSpec(bad); err == nil {
				t.Fatalf("hbValidateLogRevSpec(%q) expected error", bad)
			}
		}
	})

	t.Run("filterArgAndFilePath", func(t *testing.T) {
		if got, err := hbValidateFilterArg("  ", "author"); err != nil || got != "" {
			t.Fatalf("hbValidateFilterArg blank = (%q, %v)", got, err)
		}
		if got, err := hbValidateFilterArg("  Alice Admin  ", "author"); err != nil || got != "Alice Admin" {
			t.Fatalf("hbValidateFilterArg valid = (%q, %v)", got, err)
		}
		for _, bad := range []string{"--grep=x", "bad\nval", "bad\tval", "bad\x07val", "bad\x7fval"} {
			if _, err := hbValidateFilterArg(bad, "query"); err == nil {
				t.Fatalf("hbValidateFilterArg(%q) expected error", bad)
			}
		}

		if got, err := hbValidateFilePath("  "); err != nil || got != "" {
			t.Fatalf("hbValidateFilePath blank = (%q, %v)", got, err)
		}
		for _, valid := range []string{"dir/my file.txt", "a/../b.txt"} {
			if got, err := hbValidateFilePath(valid); err != nil || got != valid {
				t.Fatalf("hbValidateFilePath(%q) = (%q, %v)", valid, got, err)
			}
		}
		for _, bad := range []string{"-p", ":(glob)*.go", "bad\n.txt", "bad\t.txt", "/etc/passwd", "..", "../secret", "a/../../b"} {
			if _, err := hbValidateFilePath(bad); err == nil {
				t.Fatalf("hbValidateFilePath(%q) expected error", bad)
			}
		}
	})

	t.Run("stashRef", func(t *testing.T) {
		for _, valid := range []string{"stash@{0}", "  stash@{42}  "} {
			got, err := hbValidateStashRef(valid)
			if err != nil || got != strings.TrimSpace(valid) {
				t.Fatalf("hbValidateStashRef(%q) = (%q, %v)", valid, got, err)
			}
		}
		for _, bad := range []string{"", "stash@{-1}", "stash@{abc}", "stash@{0}x", "stash@{ 0 }", "refs/stash", "stash@{}"} {
			if _, err := hbValidateStashRef(bad); err == nil {
				t.Fatalf("hbValidateStashRef(%q) expected error", bad)
			}
		}
	})

	t.Run("remoteName", func(t *testing.T) {
		maxName := "a" + strings.Repeat("b", 127)
		for _, valid := range []string{"origin", "a", "  Remote_1.2-test  ", "origin\n", maxName} {
			got, err := hbValidateRemoteName(valid)
			if err != nil || got != strings.TrimSpace(valid) {
				t.Fatalf("hbValidateRemoteName(%q) = (%q, %v)", valid, got, err)
			}
		}
		for _, bad := range []string{
			"", "   ", "-origin", ".hidden", "_underscore",
			strings.Repeat("a", 129), "foo/bar", "a..b", "bad name", "ori\ngin",
		} {
			if _, err := hbValidateRemoteName(bad); err == nil {
				t.Fatalf("hbValidateRemoteName(%q) expected error", bad)
			}
		}
	})

	t.Run("remoteURL", func(t *testing.T) {
		exact2048 := "https://example.com/" + strings.Repeat("a", 2048-len("https://example.com/"))
		for _, valid := range []string{
			"https://github.com/org/repo.git",
			"HTTPS://github.com/org/repo.git",
			"http://git.local/org/repo.git",
			"ssh://git@github.com/org/repo.git",
			"git://git.local/repo.git",
			"file:///tmp/repo.git",
			"/abs/local/path",
			"git@github.com:org/repo.git",
			"user_1@host-2.local:group/sub/repo.git",
			exact2048,
		} {
			got, err := hbValidateRemoteURL(valid)
			if err != nil || got != valid {
				t.Fatalf("hbValidateRemoteURL(%q) = (%q, %v)", valid, got, err)
			}
		}
		for _, bad := range []string{
			"",
			"   ",
			exact2048 + "x",
			"--upload-pack=sh",
			"https://example.com/a b",
			"https://example.com/a\tb",
			"https://example.com/a\nb",
			"ext::sh -c id",
			"EXT::cmd",
			"fd::1",
			"FD::3",
			"git@github.com:-repo.git",
			"user:pass@github.com:org/repo.git",
			"https://",
			"ssh://",
			"git://",
			"file://",
			"ftp://example.com/repo.git",
			"javascript:alert(1)",
			"../relative/repo.git",
			"https://[::1",
		} {
			if _, err := hbValidateRemoteURL(bad); err == nil {
				t.Fatalf("hbValidateRemoteURL(%q) expected error", bad)
			}
		}
	})
}

func TestGitHistoryExtraParsers(t *testing.T) {
	t.Run("commitRecords", func(t *testing.T) {
		if got := hbParseCommitRecords("   \n\t "); len(got) != 0 {
			t.Fatalf("expected empty slice, got %+v", got)
		}
		raw := strings.Join([]string{
			"\x1emalformed\x1fonly\x1fthree",
			"\x1eabc1234\x1fabc1234\x1f\x1fAlice\x1falice@example.com\x1f2026-01-01T00:00:00Z\x1f1 day ago\x1f\x1froot subject\r\n\x1f\n\n",
			"\x1edef5678\x1fdef5678\x1fp1 p2\x1fBob\x1fbob@example.com\x1f2026-01-02T00:00:00Z\x1f1 hour ago\x1f HEAD -> main , , tag: v1.0 \x1fmerge subject\x1f  line 1\nline 2  ",
		}, "")
		got := hbParseCommitRecords(raw)
		if len(got) != 2 {
			t.Fatalf("expected 2 parsed commits, got %d: %+v", len(got), got)
		}
		if len(got[0].Parents) != 0 || got[0].Parents == nil || len(got[0].Refs) != 0 || got[0].Subject != "root subject" || got[0].Body != "" {
			t.Fatalf("unexpected root commit: %+v", got[0])
		}
		if len(got[1].Parents) != 2 || got[1].Parents[0] != "p1" || got[1].Parents[1] != "p2" {
			t.Fatalf("unexpected merge parents: %+v", got[1].Parents)
		}
		if len(got[1].Refs) != 2 || got[1].Refs[0] != "HEAD -> main" || got[1].Refs[1] != "tag: v1.0" {
			t.Fatalf("unexpected refs: %+v", got[1].Refs)
		}
		if got[1].Body != "line 1\nline 2" {
			t.Fatalf("unexpected body: %q", got[1].Body)
		}
	})

	t.Run("nameStatusZ", func(t *testing.T) {
		if got := hbParseNameStatusZ(""); len(got) != 0 {
			t.Fatalf("expected empty slice, got %+v", got)
		}
		raw := "\r\nA\x00new.txt\x00\x00R100\x00old.txt\x00renamed.txt\x00C095\x00src.txt\x00copy.txt\x00M\x00mod.txt\x00"
		got := hbParseNameStatusZ(raw)
		if len(got) != 4 {
			t.Fatalf("expected 4 entries, got %+v", got)
		}
		if got[0].Status != "A" || got[0].Path != "new.txt" {
			t.Fatalf("unexpected entry 0: %+v", got[0])
		}
		if got[1].Status != "R" || got[1].OldPath != "old.txt" || got[1].Path != "renamed.txt" {
			t.Fatalf("unexpected entry 1: %+v", got[1])
		}
		if got[2].Status != "C" || got[2].OldPath != "src.txt" || got[2].Path != "copy.txt" {
			t.Fatalf("unexpected entry 2: %+v", got[2])
		}
		if got[3].Status != "M" || got[3].Path != "mod.txt" {
			t.Fatalf("unexpected entry 3: %+v", got[3])
		}
		// Truncated 2-token rename falls through to single-path entry without panic; lone status token stops cleanly.
		if got := hbParseNameStatusZ("R100\x00onlyone"); len(got) != 1 || got[0].Status != "R" || got[0].Path != "onlyone" || got[0].OldPath != "" {
			t.Fatalf("unexpected truncated rename result: %+v", got)
		}
		if got := hbParseNameStatusZ("M"); len(got) != 0 {
			t.Fatalf("expected lone status token to be ignored, got %+v", got)
		}
	})

	t.Run("numstatZ", func(t *testing.T) {
		if got := hbParseNumstatZ(""); len(got) != 0 {
			t.Fatalf("expected empty map, got %+v", got)
		}
		raw := "\r\n12\t3\tmain.go\x00-\t-\tlogo.png\x004\t1\t\x00old.go\x00new.go\x00malformed\x005\t0\t\x00onlyone"
		got := hbParseNumstatZ(raw)
		if len(got) != 3 {
			t.Fatalf("expected 3 numstat entries, got %+v", got)
		}
		if got["main.go"] != (hbNumstatEntry{add: 12, del: 3, binary: false}) {
			t.Fatalf("unexpected main.go stat: %+v", got["main.go"])
		}
		if got["logo.png"] != (hbNumstatEntry{add: 0, del: 0, binary: true}) {
			t.Fatalf("unexpected logo.png stat: %+v", got["logo.png"])
		}
		if got["new.go"] != (hbNumstatEntry{add: 4, del: 1, binary: false}) {
			t.Fatalf("unexpected new.go stat: %+v", got["new.go"])
		}
	})

	t.Run("stashLine", func(t *testing.T) {
		validCases := []struct {
			line    string
			wantRef string
			wantIdx int
			wantBr  string
			wantMsg string
			wantDt  string
		}{
			{
				line:    "stash@{0}\x1f2026-12-01T10:00:00Z\x1fWIP on main: abc1234 init commit",
				wantRef: "stash@{0}", wantIdx: 0, wantBr: "main", wantMsg: "WIP: abc1234 init commit", wantDt: "2026-12-01T10:00:00Z",
			},
			{
				line:    "  stash@{12} \x1f 2026-12-02T10:00:00Z \x1f WIP on feat/x: 1234567 fix: edge: case ",
				wantRef: "stash@{12}", wantIdx: 12, wantBr: "feat/x", wantMsg: "WIP: 1234567 fix: edge: case", wantDt: "2026-12-02T10:00:00Z",
			},
			{
				line:    "stash@{1}\x1f2026-12-03T10:00:00Z\x1fOn release/v1: custom: detail",
				wantRef: "stash@{1}", wantIdx: 1, wantBr: "release/v1", wantMsg: "custom: detail", wantDt: "2026-12-03T10:00:00Z",
			},
			{
				line:    "stash@{2}\x1f2026-12-04T10:00:00Z\x1fOn (no branch): detached work",
				wantRef: "stash@{2}", wantIdx: 2, wantBr: "(no branch)", wantMsg: "detached work", wantDt: "2026-12-04T10:00:00Z",
			},
			{
				line:    "stash@{3}\x1f2026-12-05T10:00:00Z\x1fWIP on main without colon",
				wantRef: "stash@{3}", wantIdx: 3, wantBr: "", wantMsg: "WIP on main without colon", wantDt: "2026-12-05T10:00:00Z",
			},
			{
				line:    "stash@{4}\x1f2026-12-06T10:00:00Z\x1fcustom raw subject",
				wantRef: "stash@{4}", wantIdx: 4, wantBr: "", wantMsg: "custom raw subject", wantDt: "2026-12-06T10:00:00Z",
			},
		}
		for _, tc := range validCases {
			got, ok := hbParseStashLine(tc.line)
			if !ok {
				t.Fatalf("hbParseStashLine(%q) returned ok=false", tc.line)
			}
			if got.Ref != tc.wantRef || got.Index != tc.wantIdx || got.Branch != tc.wantBr || got.Message != tc.wantMsg || got.Date != tc.wantDt {
				t.Fatalf("hbParseStashLine(%q) = %+v, want ref=%q idx=%d branch=%q msg=%q date=%q",
					tc.line, got, tc.wantRef, tc.wantIdx, tc.wantBr, tc.wantMsg, tc.wantDt)
			}
		}

		for _, bad := range []string{
			"",
			"stash@{0}\x1f2026-12-01T10:00:00Z",
			"HEAD\x1f2026-12-01T10:00:00Z\x1fOn main: msg",
			"stash@{-1}\x1f2026-12-01T10:00:00Z\x1fOn main: msg",
			"stash@{abc}\x1f2026-12-01T10:00:00Z\x1fOn main: msg",
			"stash@{0} extra\x1f2026-12-01T10:00:00Z\x1fOn main: msg",
			"stash@{99999999999999999999999999}\x1f2026-12-01T10:00:00Z\x1fOn main: msg",
		} {
			if got, ok := hbParseStashLine(bad); ok {
				t.Fatalf("hbParseStashLine(%q) expected ok=false, got %+v", bad, got)
			}
		}
	})

	t.Run("submoduleLine", func(t *testing.T) {
		const sha = "0123456789abcdef0123456789abcdef01234567"
		for _, bad := range []string{"", "   ", " ", " abcdef0123", "  onlypath", " abcdef   "} {
			if got, ok := hbParseSubmoduleLine(bad); ok {
				t.Fatalf("hbParseSubmoduleLine(%q) expected ok=false, got %+v", bad, got)
			}
		}
		validCases := []struct {
			line       string
			wantStatus string
			wantPath   string
			wantDesc   string
		}{
			{" " + sha + " libs/crlf (v1.0.0)\r", "clean", "libs/crlf", "v1.0.0"},
			{" " + sha + " path/with spaces/mod (v1.2.3-rc1)", "clean", "path/with spaces/mod", "v1.2.3-rc1"},
			{" " + sha + " (v1.0)", "clean", "(v1.0)", ""},
			{" " + sha + " libs/weird)", "clean", "libs/weird)", ""},
			{"+" + sha + "   libs/spaced  (v2.0)", "modified", "libs/spaced", "v2.0"},
			{"X" + sha + " libs/unknown", "clean", "libs/unknown", ""},
		}
		for _, tc := range validCases {
			got, ok := hbParseSubmoduleLine(tc.line)
			if !ok || got.Status != tc.wantStatus || got.Path != tc.wantPath || got.Desc != tc.wantDesc || got.SHA != sha {
				t.Fatalf("hbParseSubmoduleLine(%q) = (%+v, %v), want status=%q path=%q desc=%q sha=%q",
					tc.line, got, ok, tc.wantStatus, tc.wantPath, tc.wantDesc, sha)
			}
		}
	})

	t.Run("blameLinePorcelain", func(t *testing.T) {
		if got := hbParseBlameLinePorcelain("", 10); len(got) != 0 {
			t.Fatalf("expected empty blame slice, got %+v", got)
		}
		raw := strings.Join([]string{
			"noise line before header",
			"abc12 1 1 1",
			"author Alice",
			"author-mail <alice@example.com>",
			"author-time not-a-number",
			"summary first line\r",
			"\tline one\r",
			"abc12 2 2",
			"\tline two",
			"0123456789abcdef 3 3 1",
			"author Bob",
			"author-mail <bob@example.com>",
			"author-time 1700000000",
			"summary third",
			"\tline three",
		}, "\n")
		got := hbParseBlameLinePorcelain(raw, 2)
		if len(got) != 2 {
			t.Fatalf("expected maxLines cap of 2, got %d: %+v", len(got), got)
		}
		if got[0].Short != "abc12" || got[0].Email != "alice@example.com" || got[0].Date != "" || got[0].Summary != "first line" || got[0].Content != "line one" {
			t.Fatalf("unexpected blame line 0: %+v", got[0])
		}
		if got[1].Author != "Alice" || got[1].Email != "alice@example.com" || got[1].LineNumber != 2 || got[1].OrigLine != 2 || got[1].Content != "line two" {
			t.Fatalf("expected cached meta on blame line 1, got %+v", got[1])
		}
		all := hbParseBlameLinePorcelain(raw, 10)
		if len(all) != 3 || all[2].Short != "0123456" || all[2].Date == "" {
			t.Fatalf("unexpected third blame line: %+v", all)
		}
	})
}

func TestGitHistoryExtraRepoPathAndActionResultGuards(t *testing.T) {
	ctx := context.Background()
	for _, badRepo := range []string{"", "   ", "/tmp/bad\x00repo"} {
		if got, err := CommitLog(ctx, badRepo, "", "", "", "", 10, 0); err == nil || got == nil || len(got) != 0 {
			t.Fatalf("CommitLog(%q) = (%#v, %v)", badRepo, got, err)
		}
		if _, err := CommitDetails(ctx, badRepo, "abcdef0"); err == nil {
			t.Fatalf("CommitDetails(%q) expected error", badRepo)
		}
		if got, err := ListAllBranches(ctx, badRepo); err == nil || got == nil || len(got) != 0 {
			t.Fatalf("ListAllBranches(%q) = (%#v, %v)", badRepo, got, err)
		}
		if got, err := ListStashes(ctx, badRepo); err == nil || got == nil || len(got) != 0 {
			t.Fatalf("ListStashes(%q) = (%#v, %v)", badRepo, got, err)
		}
		if _, err := StashDiff(ctx, badRepo, "stash@{0}"); err == nil {
			t.Fatalf("StashDiff(%q) expected error", badRepo)
		}
		if got, err := ListRemotes(ctx, badRepo); err == nil || got == nil || len(got) != 0 {
			t.Fatalf("ListRemotes(%q) = (%#v, %v)", badRepo, got, err)
		}
		if got, err := ListSubmodules(ctx, badRepo); err == nil || got == nil || len(got) != 0 {
			t.Fatalf("ListSubmodules(%q) = (%#v, %v)", badRepo, got, err)
		}

		actionChecks := []struct {
			wantAction string
			call       func() (ActionResult, error)
		}{
			{"cherry-pick", func() (ActionResult, error) { return CherryPick(ctx, badRepo, "abcdef0") }},
			{"revert", func() (ActionResult, error) { return RevertCommit(ctx, badRepo, "abcdef0") }},
			{"reset", func() (ActionResult, error) { return ResetTo(ctx, badRepo, "HEAD", "soft") }},
			{"delete-branch", func() (ActionResult, error) { return DeleteBranch(ctx, badRepo, "feat", false) }},
			{"rename-branch", func() (ActionResult, error) { return RenameBranch(ctx, badRepo, "old", "new") }},
			{"merge", func() (ActionResult, error) { return MergeBranch(ctx, badRepo, "feat", false, false) }},
			{"rebase", func() (ActionResult, error) { return RebaseBranch(ctx, badRepo, "main") }},
			{"merge-abort", func() (ActionResult, error) { return ContinueOrAbortOp(ctx, badRepo, "merge", "abort") }},
			{"stash-push", func() (ActionResult, error) { return CreateStash(ctx, badRepo, "msg", false, false) }},
			{"stash-apply", func() (ActionResult, error) { return ApplyStash(ctx, badRepo, "stash@{0}", false) }},
			{"stash-pop", func() (ActionResult, error) { return ApplyStash(ctx, badRepo, "stash@{0}", true) }},
			{"stash-drop", func() (ActionResult, error) { return DropStash(ctx, badRepo, "stash@{0}") }},
			{"remote-add", func() (ActionResult, error) { return AddRemote(ctx, badRepo, "origin", "https://example.com/a.git") }},
			{"remote-set-url", func() (ActionResult, error) {
				return SetRemoteURL(ctx, badRepo, "origin", "https://example.com/a.git")
			}},
			{"remote-remove", func() (ActionResult, error) { return RemoveRemote(ctx, badRepo, "origin") }},
			{"submodule-update", func() (ActionResult, error) { return UpdateSubmodules(ctx, badRepo) }},
			{"delete-tag", func() (ActionResult, error) { return DeleteTag(ctx, badRepo, "v1.0.0") }},
		}
		for _, tc := range actionChecks {
			res, err := tc.call()
			if err == nil || res.Success || res.Action != tc.wantAction || res.Output == "" {
				t.Fatalf("badRepo=%q action=%s got res=%+v err=%v", badRepo, tc.wantAction, res, err)
			}
		}
	}

	dir := hbInitTestRepo(t)
	if res, err := ContinueOrAbortOp(ctx, dir, "unknown", "abort"); err == nil || res.Success || res.Action != "op-control" {
		t.Fatalf("expected op-control error, got res=%+v err=%v", res, err)
	}
	if res, err := ContinueOrAbortOp(ctx, dir, "revert", "skip"); err == nil || res.Success || res.Action != "revert-skip" {
		t.Fatalf("expected revert-skip error, got res=%+v err=%v", res, err)
	}
	if res, err := ContinueOrAbortOp(ctx, dir, "merge", "skip"); err == nil || res.Success || res.Action != "merge-skip" {
		t.Fatalf("expected merge-skip error, got res=%+v err=%v", res, err)
	}
	if res, err := RenameBranch(ctx, dir, "bad..old", "valid-new"); err == nil || res.Success || res.Action != "rename-branch" {
		t.Fatalf("expected RenameBranch to reject invalid oldName, got res=%+v err=%v", res, err)
	}
	for _, badMsg := range []string{"line1\nline2", "has\ttab", "has\x00nul", "has\x7fdel"} {
		if res, err := CreateStash(ctx, dir, badMsg, false, false); err == nil || res.Success || res.Action != "stash-push" {
			t.Fatalf("expected CreateStash to reject control char msg %q, got res=%+v err=%v", badMsg, res, err)
		}
	}
}

func TestGitHistoryExtraBranchesAndTagsEdgeCases(t *testing.T) {
	ctx := context.Background()
	dir := hbInitTestRepo(t)

	// Unborn repo returns empty non-nil branch slice.
	branches, err := ListAllBranches(ctx, dir)
	if err != nil || branches == nil || len(branches) != 0 {
		t.Fatalf("expected empty non-nil branches on unborn repo, got %#v err=%v", branches, err)
	}

	originBare := t.TempDir()
	hbGit(t, originBare, "init", "--bare", "-b", "main")
	upstreamBare := t.TempDir()
	hbGit(t, upstreamBare, "init", "--bare", "-b", "main")

	hbWriteFile(t, dir, "app.txt", "v1\n")
	hbGit(t, dir, "add", "app.txt")
	hbGit(t, dir, "commit", "-m", "initial")

	hbGit(t, dir, "remote", "add", "origin", originBare)
	hbGit(t, dir, "remote", "add", "upstream", upstreamBare)
	hbGit(t, dir, "push", "-u", "origin", "main")
	hbGit(t, dir, "push", "upstream", "main")
	hbGit(t, dir, "remote", "set-head", "origin", "main")
	hbGit(t, dir, "remote", "set-head", "upstream", "main")

	// Branch tracking a remote branch that gets deleted & pruned reports "gone".
	hbGit(t, dir, "checkout", "-b", "feat/gone")
	hbWriteFile(t, dir, "gone.txt", "gone\n")
	hbGit(t, dir, "add", "gone.txt")
	hbGit(t, dir, "commit", "-m", "gone branch commit")
	hbGit(t, dir, "push", "-u", "origin", "feat/gone")
	hbGit(t, originBare, "branch", "-D", "feat/gone")
	hbGit(t, dir, "fetch", "--prune", "origin")

	// Advance main ahead of origin/main by 1 commit.
	hbGit(t, dir, "checkout", "main")
	hbWriteFile(t, dir, "app.txt", "v2\n")
	hbGit(t, dir, "add", "app.txt")
	hbGit(t, dir, "commit", "-m", "ahead commit")

	branches, err = ListAllBranches(ctx, dir)
	if err != nil {
		t.Fatalf("ListAllBranches failed: %v", err)
	}
	byName := make(map[string]LocalBranchInfo, len(branches))
	for _, b := range branches {
		if strings.HasSuffix(b.FullRef, "/HEAD") {
			t.Fatalf("symbolic HEAD ref leaked: %+v", b)
		}
		byName[b.Name] = b
	}
	if b, ok := byName["main"]; !ok || !b.Current || b.TrackStatus != "ahead 1" {
		t.Fatalf("expected main current & ahead 1, got %+v", byName["main"])
	}
	if b, ok := byName["feat/gone"]; !ok || b.TrackStatus != "gone" {
		t.Fatalf("expected feat/gone trackStatus=gone, got %+v", byName["feat/gone"])
	}
	if _, ok := byName["upstream/main"]; !ok || !byName["upstream/main"].Remote {
		t.Fatalf("expected upstream/main remote branch, got %+v", byName)
	}

	// Detached HEAD marks no branch as Current.
	headSHA := hbGit(t, dir, "rev-parse", "HEAD")
	hbGit(t, dir, "checkout", "--detach", headSHA)
	detachedBranches, err := ListAllBranches(ctx, dir)
	if err != nil {
		t.Fatalf("ListAllBranches detached failed: %v", err)
	}
	for _, b := range detachedBranches {
		if b.Current {
			t.Fatalf("expected no current branch in detached HEAD, got %+v", b)
		}
	}
	hbGit(t, dir, "checkout", "main")

	// Fast-forward merge, nonexistent branch/tag/rename/rebase guards.
	hbGit(t, dir, "checkout", "-b", "feat/ff")
	hbWriteFile(t, dir, "ff.txt", "ff\n")
	hbGit(t, dir, "add", "ff.txt")
	hbGit(t, dir, "commit", "-m", "ff commit")
	hbGit(t, dir, "checkout", "main")
	if res, err := MergeBranch(ctx, dir, "feat/ff", false, false); err != nil || !res.Success {
		t.Fatalf("MergeBranch fast-forward failed: res=%+v err=%v", res, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ff.txt")); err != nil {
		t.Fatalf("expected ff.txt after fast-forward merge: %v", err)
	}
	if res, err := RenameBranch(ctx, dir, "  feat/ff  ", "  feat/ff-renamed  "); err != nil || !res.Success {
		t.Fatalf("RenameBranch trimmed failed: res=%+v err=%v", res, err)
	}
	if res, err := RenameBranch(ctx, dir, "does-not-exist", "new-name"); err == nil || res.Success {
		t.Fatalf("expected RenameBranch on missing branch to fail, got res=%+v", res)
	}
	if res, err := DeleteBranch(ctx, dir, "main", false); err == nil || res.Success {
		t.Fatalf("expected safe DeleteBranch on current branch to fail, got res=%+v", res)
	}
	if res, err := DeleteBranch(ctx, dir, "main", true); err == nil || res.Success {
		t.Fatalf("expected force DeleteBranch on current branch to fail, got res=%+v", res)
	}
	if res, err := DeleteBranch(ctx, dir, "does-not-exist", true); err == nil || res.Success {
		t.Fatalf("expected DeleteBranch on missing branch to fail, got res=%+v", res)
	}
	if res, err := MergeBranch(ctx, dir, "does-not-exist", false, false); err == nil || res.Success {
		t.Fatalf("expected MergeBranch on missing branch to fail, got res=%+v", res)
	}
	if res, err := RebaseBranch(ctx, dir, "does-not-exist"); err == nil || res.Success {
		t.Fatalf("expected RebaseBranch on missing branch to fail, got res=%+v", res)
	}

	// Cherry-pick conflict -> skip (with trimmed op/action).
	hbGit(t, dir, "checkout", "-b", "feat/cp")
	hbWriteFile(t, dir, "app.txt", "from-cp\n")
	hbGit(t, dir, "add", "app.txt")
	hbGit(t, dir, "commit", "-m", "cp commit")
	cpSHA := hbGit(t, dir, "rev-parse", "HEAD")

	hbGit(t, dir, "checkout", "main")
	hbWriteFile(t, dir, "app.txt", "from-main\n")
	hbGit(t, dir, "add", "app.txt")
	hbGit(t, dir, "commit", "-m", "main diverge")
	mainSHA := hbGit(t, dir, "rev-parse", "HEAD")

	if res, err := CherryPick(ctx, dir, cpSHA); err == nil || res.Success {
		t.Fatalf("expected CherryPick conflict, got res=%+v", res)
	}
	if res, err := ContinueOrAbortOp(ctx, dir, " cherry-pick ", " skip "); err != nil || !res.Success || res.Action != "cherry-pick-skip" {
		t.Fatalf("ContinueOrAbortOp(cherry-pick, skip) failed: res=%+v err=%v", res, err)
	}

	// Revert conflict -> abort.
	hbWriteFile(t, dir, "app.txt", "later-main-change\n")
	hbGit(t, dir, "add", "app.txt")
	hbGit(t, dir, "commit", "-m", "later main change")
	if res, err := RevertCommit(ctx, dir, mainSHA); err == nil || res.Success {
		t.Fatalf("expected RevertCommit conflict, got res=%+v", res)
	}
	if res, err := ContinueOrAbortOp(ctx, dir, "revert", "abort"); err != nil || !res.Success || res.Action != "revert-abort" {
		t.Fatalf("ContinueOrAbortOp(revert, abort) failed: res=%+v err=%v", res, err)
	}

	// Annotated tag with slash, whitespace trimming, and nonexistent tag deletion.
	hbGit(t, dir, "tag", "-a", "release/v1.0.0", "-m", "release v1.0.0")
	if res, err := DeleteTag(ctx, dir, "  release/v1.0.0  "); err != nil || !res.Success {
		t.Fatalf("DeleteTag(annotated slash tag) failed: res=%+v err=%v", res, err)
	}
	if res, err := DeleteTag(ctx, dir, "release/v1.0.0"); err == nil || res.Success || res.Action != "delete-tag" {
		t.Fatalf("expected DeleteTag on missing tag to fail, got res=%+v err=%v", res, err)
	}
}

func TestGitHistoryExtraStashesEdgeCases(t *testing.T) {
	ctx := context.Background()
	dir := hbInitTestRepo(t)

	hbWriteFile(t, dir, "doc.txt", "base\n")
	hbGit(t, dir, "add", "doc.txt")
	hbGit(t, dir, "commit", "-m", "base")

	// Stash 1: default WIP message (no -m).
	hbWriteFile(t, dir, "doc.txt", "first-wip\n")
	if res, err := CreateStash(ctx, dir, "", false, false); err != nil || !res.Success {
		t.Fatalf("CreateStash(default WIP) failed: res=%+v err=%v", res, err)
	}

	// Stash 2: detached HEAD custom message.
	headSHA := hbGit(t, dir, "rev-parse", "HEAD")
	hbGit(t, dir, "checkout", "--detach", headSHA)
	hbWriteFile(t, dir, "doc.txt", "detached-change\n")
	if res, err := CreateStash(ctx, dir, "detached work", false, false); err != nil || !res.Success {
		t.Fatalf("CreateStash(detached) failed: res=%+v err=%v", res, err)
	}

	stashes, err := ListStashes(ctx, dir)
	if err != nil {
		t.Fatalf("ListStashes failed: %v", err)
	}
	if len(stashes) != 2 {
		t.Fatalf("expected 2 stashes, got %+v", stashes)
	}
	if stashes[0].Ref != "stash@{0}" || stashes[0].Index != 0 || stashes[0].Branch != "(no branch)" || stashes[0].Message != "detached work" {
		t.Fatalf("unexpected stash@{0}: %+v", stashes[0])
	}
	if stashes[1].Ref != "stash@{1}" || stashes[1].Index != 1 || stashes[1].Branch != "main" || !strings.HasPrefix(stashes[1].Message, "WIP: ") {
		t.Fatalf("unexpected stash@{1}: %+v", stashes[1])
	}

	// Diff on stash@{1} shows first-wip, and nonexistent stash errors cleanly.
	diff1, err := StashDiff(ctx, dir, "stash@{1}")
	if err != nil || !strings.Contains(diff1, "+first-wip") {
		t.Fatalf("expected stash@{1} diff to contain +first-wip, got err=%v diff=%q", err, diff1)
	}
	if _, err := StashDiff(ctx, dir, "stash@{99}"); err == nil {
		t.Fatal("expected StashDiff(stash@{99}) error")
	}
	if res, err := ApplyStash(ctx, dir, "stash@{99}", false); err == nil || res.Success || res.Action != "stash-apply" {
		t.Fatalf("expected ApplyStash(stash@{99}) error, got res=%+v err=%v", res, err)
	}
	if res, err := DropStash(ctx, dir, "stash@{99}"); err == nil || res.Success || res.Action != "stash-drop" {
		t.Fatalf("expected DropStash(stash@{99}) error, got res=%+v err=%v", res, err)
	}

	// Drop stash@{1} keeps stash@{0}.
	if res, err := DropStash(ctx, dir, "stash@{1}"); err != nil || !res.Success {
		t.Fatalf("DropStash(stash@{1}) failed: res=%+v err=%v", res, err)
	}
	stashes, err = ListStashes(ctx, dir)
	if err != nil || len(stashes) != 1 || stashes[0].Message != "detached work" {
		t.Fatalf("expected only detached work stash left, got %+v err=%v", stashes, err)
	}

	// StashDiff UTF-8 truncation beyond hbMaxStashDiffBytes (64 KiB).
	hbGit(t, dir, "checkout", "main")
	largeContent := strings.Repeat("äöü€line-payload-0123456789abcdef\n", 2600)
	hbWriteFile(t, dir, "doc.txt", largeContent)
	if res, err := CreateStash(ctx, dir, "huge diff", false, false); err != nil || !res.Success {
		t.Fatalf("CreateStash(huge diff) failed: res=%+v err=%v", res, err)
	}
	hugeDiff, err := StashDiff(ctx, dir, "stash@{0}")
	if err != nil {
		t.Fatalf("StashDiff(huge diff) failed: %v", err)
	}
	const wantSuffix = "\n... [stash diff truncated]\n"
	if len(hugeDiff) > hbMaxStashDiffBytes {
		t.Fatalf("expected truncated stash diff <= %d bytes, got %d", hbMaxStashDiffBytes, len(hugeDiff))
	}
	if !strings.HasSuffix(hugeDiff, wantSuffix) {
		t.Fatalf("expected truncation suffix %q on stash diff", wantSuffix)
	}
	if !utf8.ValidString(hugeDiff) {
		t.Fatal("truncated stash diff is not valid UTF-8")
	}
}

func TestGitHistoryExtraRemotesEdgeCases(t *testing.T) {
	ctx := context.Background()
	nonGit := t.TempDir()
	if got, err := ListRemotes(ctx, nonGit); err == nil || got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil slice and error for non-git dir, got %#v err=%v", got, err)
	}

	dir := hbInitTestRepo(t)
	localBare := t.TempDir()
	hbGit(t, localBare, "init", "--bare", "-b", "main")

	// Valid schemes accepted by AddRemote.
	for name, remoteURL := range map[string]string{
		"localabs": localBare,
		"fileurl":  "file://" + localBare,
		"sshurl":   "ssh://git@example.com/org/repo.git",
		"giturl":   "git://example.com/org/repo.git",
	} {
		if res, err := AddRemote(ctx, dir, name, remoteURL); err != nil || !res.Success {
			t.Fatalf("AddRemote(%s, %s) failed: res=%+v err=%v", name, remoteURL, res, err)
		}
	}

	// Distinct credentialed fetch and push URLs are both sanitized and kept separate.
	hbGit(t, dir, "remote", "add", "dual", "https://fetchuser:fetchsecret@example.com/org/fetch.git")
	hbGit(t, dir, "remote", "set-url", "--push", "dual", "https://pushuser:pushsecret@example.com/org/push.git")

	remotes, err := ListRemotes(ctx, dir)
	if err != nil {
		t.Fatalf("ListRemotes failed: %v", err)
	}
	var foundDual bool
	for _, r := range remotes {
		if r.Name == "dual" {
			foundDual = true
			if r.FetchURL != "https://example.com/org/fetch.git" {
				t.Fatalf("unexpected sanitized FetchURL: %q", r.FetchURL)
			}
			if r.PushURL != "https://example.com/org/push.git" {
				t.Fatalf("unexpected sanitized PushURL: %q", r.PushURL)
			}
			if strings.Contains(r.FetchURL+r.PushURL, "secret") {
				t.Fatalf("credentials leaked in remote entry: %+v", r)
			}
		}
	}
	if !foundDual {
		t.Fatalf("dual remote missing in %+v", remotes)
	}

	// Duplicate add / missing set-url / missing remove fail with expected actions.
	if res, err := AddRemote(ctx, dir, "dual", "https://example.com/dup.git"); err == nil || res.Success || res.Action != "remote-add" {
		t.Fatalf("expected duplicate AddRemote failure, got res=%+v err=%v", res, err)
	}
	if res, err := SetRemoteURL(ctx, dir, "missing", "https://example.com/x.git"); err == nil || res.Success || res.Action != "remote-set-url" {
		t.Fatalf("expected missing SetRemoteURL failure, got res=%+v err=%v", res, err)
	}
	if res, err := RemoveRemote(ctx, dir, "missing"); err == nil || res.Success || res.Action != "remote-remove" {
		t.Fatalf("expected missing RemoveRemote failure, got res=%+v err=%v", res, err)
	}
}

func TestGitHistoryExtraSubmodulesRealRepo(t *testing.T) {
	ctx := context.Background()
	nonGit := t.TempDir()
	if got, err := ListSubmodules(ctx, nonGit); err == nil || got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil slice and error for non-git dir, got %#v err=%v", got, err)
	}

	subRepo := hbInitTestRepo(t)
	hbWriteFile(t, subRepo, "lib.txt", "v1\n")
	hbGit(t, subRepo, "add", "lib.txt")
	hbGit(t, subRepo, "commit", "-m", "sub init")
	subV1 := hbGit(t, subRepo, "rev-parse", "HEAD")

	parentRepo := hbInitTestRepo(t)
	hbWriteFile(t, parentRepo, "README.md", "parent\n")
	hbGit(t, parentRepo, "add", "README.md")
	hbGit(t, parentRepo, "commit", "-m", "parent init")

	hbGit(t, parentRepo, "-c", "protocol.file.allow=always", "submodule", "add", subRepo, "libs/sub")
	hbGit(t, parentRepo, "commit", "-m", "add submodule")

	// Clean initialized submodule.
	subs, err := ListSubmodules(ctx, parentRepo)
	if err != nil {
		t.Fatalf("ListSubmodules(clean) failed: %v", err)
	}
	if len(subs) != 1 || subs[0].Path != "libs/sub" || subs[0].SHA != subV1 || subs[0].Status != "clean" {
		t.Fatalf("unexpected clean submodule list: %+v (want sha=%s)", subs, subV1)
	}

	// UpdateSubmodules succeeds cleanly when submodule is already initialized.
	if res, err := UpdateSubmodules(ctx, parentRepo); err != nil || !res.Success || res.Action != "submodule-update" {
		t.Fatalf("UpdateSubmodules(clean) failed: res=%+v err=%v", res, err)
	}

	// Uninitialized submodule in a non-recursive clone.
	cloneDir := filepath.Join(t.TempDir(), "clone")
	hbGit(t, t.TempDir(), "clone", parentRepo, cloneDir)
	uninitSubs, err := ListSubmodules(ctx, cloneDir)
	if err != nil {
		t.Fatalf("ListSubmodules(uninitialized) failed: %v", err)
	}
	if len(uninitSubs) != 1 || uninitSubs[0].Path != "libs/sub" || uninitSubs[0].SHA != subV1 || uninitSubs[0].Status != "uninitialized" {
		t.Fatalf("unexpected uninitialized submodule list: %+v (want sha=%s)", uninitSubs, subV1)
	}

	// Modified submodule after advancing HEAD inside libs/sub.
	subWork := filepath.Join(parentRepo, "libs", "sub")
	hbWriteFile(t, subWork, "lib.txt", "v2\n")
	hbGit(t, subWork, "add", "lib.txt")
	hbGit(t, subWork, "commit", "-m", "sub advance")
	subV2 := hbGit(t, subWork, "rev-parse", "HEAD")

	modSubs, err := ListSubmodules(ctx, parentRepo)
	if err != nil {
		t.Fatalf("ListSubmodules(modified) failed: %v", err)
	}
	if len(modSubs) != 1 || modSubs[0].Path != "libs/sub" || modSubs[0].SHA != subV2 || modSubs[0].Status != "modified" {
		t.Fatalf("unexpected modified submodule list: %+v (want sha=%s)", modSubs, subV2)
	}
}
