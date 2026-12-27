package pipeline

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

func newReviewExtraTestEngine(t *testing.T) *Engine {
	t.Helper()
	dataDir := t.TempDir()
	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	return NewEngine(bus.New(filepath.Join(dataDir, "logs")), nil, store, nil, nil)
}

func runReviewExtraGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Zenit Test",
		"GIT_AUTHOR_EMAIL=test@zenit.local",
		"GIT_COMMITTER_NAME=Zenit Test",
		"GIT_COMMITTER_EMAIL=test@zenit.local",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
}

func initReviewExtraRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	runReviewExtraGit(t, dir, "init")
	runReviewExtraGit(t, dir, "checkout", "-B", "main")
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	runReviewExtraGit(t, dir, "add", "-A")
	runReviewExtraGit(t, dir, "commit", "-m", "initial commit")
	return dir
}

func TestPipelineReviewExtraVerdictParsing(t *testing.T) {
	t.Run("parseVerifierVerdict", func(t *testing.T) {
		cases := []struct {
			name string
			in   string
			want string
		}{
			{"empty", "", ""},
			{"whitespace", "   \n\t  ", ""},
			{"markdown heading pass", "## VERDICT: PASS", "PASS"},
			{"bold ok", "**VERDICT: OK", "PASS"},
			{"quote approved", "> VERDICT: APPROVED", "PASS"},
			{"backtick changes requested", "`VERDICT: CHANGES_REQUESTED`", "CHANGES_REQUESTED"},
			{"bullet fail", "- VERDICT: FAIL", "CHANGES_REQUESTED"},
			{"status failed line", "STATUS: FAILED\nbuild broke", "CHANGES_REQUESTED"},
			{"status changes requested line", "STATUS: CHANGES_REQUESTED", "CHANGES_REQUESTED"},
			{"inline verdict fail", "Result summary; VERDICT: FAIL due to panic", "CHANGES_REQUESTED"},
			{"inline verdict pass", "Checks green. VERDICT: PASS", "PASS"},
			{"negated english", "All checks passed. No CHANGES_REQUESTED found.", "PASS"},
			{"negated german", "Alles sauber, keine CHANGES_REQUESTED offen.", "PASS"},
			{"unnegated changes requested", "Multiple issues: CHANGES_REQUESTED for auth.", "CHANGES_REQUESTED"},
			{"plain prose defaults pass", "Looks good to me.", "PASS"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if got := parseVerifierVerdict(tc.in); got != tc.want {
					t.Errorf("parseVerifierVerdict(%q) = %q, want %q", tc.in, got, tc.want)
				}
			})
		}
	})

	t.Run("parseForgePRReviewOutput", func(t *testing.T) {
		v, sum, findings := parseForgePRReviewOutput("   \n  ")
		if v != "COMMENT" || sum != "Keine Review-Ausgabe erhalten." || len(findings) != 0 {
			t.Fatalf("empty input = (%q, %q, %+v)", v, sum, findings)
		}

		// Multiple JSON fences: last fence wins; verdict aliases, severity normalization, blank message filtered, empty summary synthesized.
		multi := "First draft:\n```json\n" +
			`{"verdict":"PASS","summary":"draft","findings":[]}` +
			"\n```\nFinal:\n```json\n" +
			`{"verdict":"request_changes","summary":"","findings":[` +
			`{"severity":"CRITICAL","file":"a.go","line":10,"message":"SQL injection"},` +
			`{"severity":"Warning","message":"unchecked err"},` +
			`{"severity":"blocker","message":"unknown severity normalized"},` +
			`{"severity":"critical","message":"   "}` +
			`]}` +
			"\n```"
		v, sum, findings = parseForgePRReviewOutput(multi)
		if v != "CHANGES_REQUESTED" {
			t.Fatalf("multi fence verdict = %q, want CHANGES_REQUESTED", v)
		}
		if sum != "KI-Review abgeschlossen (CHANGES_REQUESTED, 3 Hinweise)." {
			t.Fatalf("unexpected fallback summary: %q", sum)
		}
		if len(findings) != 3 {
			t.Fatalf("expected 3 findings after filtering empty message, got %d: %+v", len(findings), findings)
		}
		if findings[0].Severity != "critical" || findings[1].Severity != "warning" || findings[2].Severity != "info" {
			t.Fatalf("unexpected normalized severities: %+v", findings)
		}

		// Unfenced raw JSON with prose wrapper and verdict aliases.
		aliasCases := []struct {
			rawVerdict string
			want       string
		}{
			{"APPROVE", "PASS"},
			{"approved", "PASS"},
			{"FAIL", "CHANGES_REQUESTED"},
			{"FAILED", "CHANGES_REQUESTED"},
			{"SOMETHING_ELSE", "COMMENT"},
		}
		for _, ac := range aliasCases {
			raw := "Note:\n{\"verdict\":\"" + ac.rawVerdict + "\",\"summary\":\"ok\"}\nEnd."
			gotV, gotS, gotF := parseForgePRReviewOutput(raw)
			if gotV != ac.want || gotS != "ok" || len(gotF) != 0 {
				t.Errorf("alias %q => (%q, %q, %+v), want (%q, ok, [])", ac.rawVerdict, gotV, gotS, gotF, ac.want)
			}
		}

		// Invalid JSON falls back to parseVerifierVerdict.
		badJSON := "```json\n{not valid json}\n```\nVERDICT: FAIL"
		v, sum, findings = parseForgePRReviewOutput(badJSON)
		if v != "CHANGES_REQUESTED" || !strings.Contains(sum, "VERDICT: FAIL") || len(findings) != 0 {
			t.Fatalf("invalid JSON fallback = (%q, %q, %+v)", v, sum, findings)
		}
	})

	t.Run("formatForgePRReviewComment", func(t *testing.T) {
		report := &PRReviewReport{
			Verdict:        "CHANGES_REQUESTED",
			Summary:        "Bitte korrigieren.",
			ReviewProvider: "codex",
			ReviewModel:    "o3",
			CriticalCount:  1,
			WarningCount:   1,
			Findings: []PRReviewFinding{
				{Severity: "critical", File: "api.go", Line: 12, Title: "Auth", Message: "Fehlt", Suggestion: "Guard nutzen"},
				{Severity: "warning", File: "ui.ts", Message: "Nur Datei"},
				{Severity: "info", Message: "Ohne Ort und Titel"},
			},
		}
		out := formatForgePRReviewComment(report)
		for _, want := range []string{
			"⚠️ Zenit Ops KI-Review — `CHANGES_REQUESTED`",
			"codex / `o3`",
			"Kritisch: 1 · Warnungen: 1",
			"(`api.go`:12)",
			"**Auth** — Fehlt",
			"*Vorschlag:* Guard nutzen",
			"(`ui.ts`) Nur Datei",
			"- **[INFO]** Ohne Ort und Titel",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("comment missing %q:\n%s", want, out)
			}
		}

		passOut := formatForgePRReviewComment(&PRReviewReport{Verdict: "PASS", ReviewProvider: "claude-code", Summary: "Alles ok"})
		if !strings.Contains(passOut, "✅ Zenit Ops KI-Review — `PASS`") || strings.Contains(passOut, " / `") || strings.Contains(passOut, "#### Befunde") {
			t.Fatalf("unexpected PASS comment:\n%s", passOut)
		}

		commentOut := formatForgePRReviewComment(&PRReviewReport{Verdict: "COMMENT", ReviewProvider: "gemini", Summary: "Hinweis"})
		if !strings.Contains(commentOut, "💬 Zenit Ops KI-Review — `COMMENT`") {
			t.Fatalf("unexpected COMMENT output:\n%s", commentOut)
		}
	})
}

func TestPipelineReviewExtraDeduplication(t *testing.T) {
	t.Run("cleanBranchPatterns", func(t *testing.T) {
		if got := cleanBranchPatterns(nil); got != nil {
			t.Fatalf("nil input = %v, want nil", got)
		}
		if got := cleanBranchPatterns([]string{"", "   ", "\t"}); got != nil {
			t.Fatalf("blank input = %v, want nil", got)
		}
		got := cleanBranchPatterns([]string{" Main ", "develop", "MAIN", "Release/*", "release/*", ""})
		want := []string{"Main", "develop", "Release/*"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("cleanBranchPatterns = %v, want %v", got, want)
		}
	})

	t.Run("inspectReviewDiffStatOnly_deduplicatesAndHandlesRenamesAndUntracked", func(t *testing.T) {
		repo := initReviewExtraRepo(t, map[string]string{
			"shared.txt": "line1\n",
			"old.txt":    "content for rename detection stays identical across rename\n",
			"clean.txt":  "unchanged\n",
		})
		runReviewExtraGit(t, repo, "checkout", "-b", "feat/review-dedup")
		if err := os.WriteFile(filepath.Join(repo, "shared.txt"), []byte("line1\ncommitted\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runReviewExtraGit(t, repo, "mv", "old.txt", "new.txt")
		runReviewExtraGit(t, repo, "add", "-A")
		runReviewExtraGit(t, repo, "commit", "-m", "branch changes")

		// Modify shared.txt again in working tree so it appears in both git status and base...HEAD diff.
		if err := os.WriteFile(filepath.Join(repo, "shared.txt"), []byte("line1\ncommitted\nuncommitted\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, u := range []string{"u1.txt", "u2.txt", "u3.txt", "u4.txt"} {
			if err := os.WriteFile(filepath.Join(repo, u), []byte("untracked\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}

		diff := inspectReviewDiffStatOnly(context.Background(), repo, "main")
		if diff.Error != "" {
			t.Fatalf("unexpected error: %s", diff.Error)
		}
		if !diff.HasChanges || diff.CommitCount != 1 {
			t.Fatalf("expected HasChanges=true and CommitCount=1, got %+v", diff)
		}

		sharedCount := 0
		var foundRename *gitops.FileChange
		for i := range diff.ChangedFiles {
			f := diff.ChangedFiles[i]
			if f.Path == "shared.txt" {
				sharedCount++
			}
			if f.Path == "new.txt" {
				fc := f
				foundRename = &fc
			}
		}
		if sharedCount != 1 {
			t.Fatalf("expected shared.txt deduplicated to 1 entry, got %d in %+v", sharedCount, diff.ChangedFiles)
		}
		if foundRename == nil || foundRename.OldPath != "old.txt" || !strings.HasPrefix(foundRename.Status, "R") {
			t.Fatalf("expected rename old.txt -> new.txt, got %+v in %+v", foundRename, diff.ChangedFiles)
		}
		if !strings.Contains(diff.DiffStat, "+ 4 untracked:") || !strings.Contains(diff.DiffStat, "(+1 weitere)") {
			t.Fatalf("expected truncated untracked summary in DiffStat, got %q", diff.DiffStat)
		}

		// Untracked-only repo should not have a leading newline in DiffStat.
		untrackedRepo := initReviewExtraRepo(t, map[string]string{"base.txt": "ok\n"})
		if err := os.WriteFile(filepath.Join(untrackedRepo, "only.txt"), []byte("new\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		uDiff := inspectReviewDiffStatOnly(context.Background(), untrackedRepo, "")
		if !uDiff.HasChanges || !strings.HasPrefix(uDiff.DiffStat, "+ 1 untracked: only.txt") {
			t.Fatalf("unexpected untracked-only diff: %+v", uDiff)
		}
	})

	t.Run("onlyEphemeralPipelineFilesDirty", func(t *testing.T) {
		cases := []struct {
			name  string
			files []gitops.FileChange
			want  bool
		}{
			{"empty", nil, true},
			{"ephemeral set", []gitops.FileChange{
				{Path: ".zenit-graph"},
				{Path: " .zenit-graph/index.json "},
				{Path: "state/done_backend.md"},
			}, true},
			{"wrong suffix", []gitops.FileChange{{Path: "state/done_backend.txt"}}, false},
			{"mixed real file", []gitops.FileChange{
				{Path: "state/done_ui.md"},
				{Path: "internal/api.go"},
			}, false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if got := onlyEphemeralPipelineFilesDirty(tc.files); got != tc.want {
					t.Errorf("onlyEphemeralPipelineFilesDirty(%+v) = %v, want %v", tc.files, got, tc.want)
				}
			})
		}
	})
}

func TestPipelineReviewExtraPRMRLinkBuilding(t *testing.T) {
	t.Run("parseAndExtractPRNumbers", func(t *testing.T) {
		cases := []struct {
			url    string
			wantN  int
			wantOK bool
		}{
			{"https://github.com/org/repo/pull/42", 42, true},
			{"https://github.com/org/repo/pulls/7", 7, true},
			{"https://gitlab.example.com/group/sub/repo/-/merge_requests/128", 128, true},
			{"https://github.com/org/repo/pull/99?tab=files#diff", 99, true},
			{"https://gitlab.example.com/g/r/-/merge_requests/15/diffs", 15, true},
			{"  https://github.com/org/repo/pull/3#issuecomment-1  ", 3, true},
			{"https://github.com/org/repo/pull/0", 0, false},
			{"https://github.com/org/repo/pull/abc", 0, false},
			{"https://github.com/org/repo/issues/9", 0, false},
			{"", 0, false},
		}
		for _, tc := range cases {
			gotN, gotOK := parsePRNumberFromURL(tc.url)
			if gotN != tc.wantN || gotOK != tc.wantOK {
				t.Errorf("parsePRNumberFromURL(%q) = (%d, %v), want (%d, %v)", tc.url, gotN, gotOK, tc.wantN, tc.wantOK)
			}
			if gotE := extractPRNumberFromURL(tc.url); gotE != tc.wantN {
				t.Errorf("extractPRNumberFromURL(%q) = %d, want %d", tc.url, gotE, tc.wantN)
			}
		}
	})

	t.Run("CreateLinkedPRs_orderingFilteringAndCrossLinks", func(t *testing.T) {
		makeDirtyRepo := func(file string) string {
			dir := initReviewExtraRepo(t, map[string]string{"base.txt": "base\n"})
			runReviewExtraGit(t, dir, "checkout", "-b", "feat/pr-"+file)
			if err := os.WriteFile(filepath.Join(dir, file), []byte("change\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			return dir
		}
		docsRepo := makeDirtyRepo("docs.md")
		feRepo := makeDirtyRepo("app.ts")
		daemonRepo := makeDirtyRepo("daemon.go")
		beRepo := makeDirtyRepo("api.go")
		uiRepo := makeDirtyRepo("tokens.css")
		cleanRepo := initReviewExtraRepo(t, map[string]string{"keep.txt": "ok\n"})

		eng := newReviewExtraTestEngine(t)
		eng.mu.Lock()
		eng.runs["run-links"] = &runRuntime{
			run: &PipelineRun{
				ID:          "run-links",
				WorkspaceID: "ws-1",
				Ticket:      "Cross-repo link test",
				LayerOrder:  []string{"docs", "fe", "daemon", "be", "ui", "clean"},
				Layers: map[string]*LayerExecution{
					"docs":   {LayerID: "docs", LayerName: "Docs", Role: "docs", Status: StateDone, RepoPath: docsRepo, WorkDir: docsRepo, Branch: "feat/docs"},
					"fe":     {LayerID: "fe", LayerName: "Frontend", Role: "frontend", Status: StateDone, RepoPath: feRepo, WorkDir: feRepo, Branch: "feat/fe"},
					"daemon": {LayerID: "daemon", LayerName: "Daemon", Role: "daemon", Status: StateDone, RepoPath: daemonRepo, WorkDir: daemonRepo, Branch: "feat/daemon"},
					"be":     {LayerID: "be", LayerName: "Backend", Role: "backend", Status: StateDone, RepoPath: beRepo, WorkDir: beRepo, Branch: "feat/be", Summary: "Added API", HookStatus: "PASSED"},
					"ui":     {LayerID: "ui", LayerName: "UI", Role: "ui-lib", Status: StateDone, RepoPath: uiRepo, WorkDir: uiRepo, Branch: "feat/ui"},
					"clean":  {LayerID: "clean", LayerName: "Clean", Role: "backend", Status: StateDone, RepoPath: cleanRepo, WorkDir: cleanRepo, Branch: "main"},
				},
			},
			layerConfigs: map[string]config.LayerConfig{},
		}
		eng.mu.Unlock()

		// Dry-run with single filtered layer omits "Geplante verknüpfte PRs".
		singleDry, err := eng.CreateLinkedPRs(context.Background(), "ws-1", "run-links", CreatePRsRequest{
			LayerIDs: []string{"  be  ", ""},
			DryRun:   true,
		})
		if err != nil {
			t.Fatalf("single DryRun: %v", err)
		}
		if len(singleDry.Preview) != 1 || singleDry.Preview[0].LayerID != "be" {
			t.Fatalf("expected only 'be' preview, got %+v", singleDry.Preview)
		}
		if strings.Contains(singleDry.Preview[0].Body, "Geplante verknüpfte PRs") {
			t.Fatalf("single layer dry-run must omit planned peer links:\n%s", singleDry.Preview[0].Body)
		}
		for _, want := range []string{"Added API", "`PASSED`", "### Änderungen"} {
			if !strings.Contains(singleDry.Preview[0].Body, want) {
				t.Errorf("preview body missing %q:\n%s", want, singleDry.Preview[0].Body)
			}
		}

		// Live run verifies role ordering, upstream URL injection, error propagation without overwrite, and backlinks.
		var callOrder []string
		bodies := make(map[string]string)
		eng.SetPRCreator(func(ctx context.Context, workDir, branch, title, body, commitMsg string, draft bool) (gitops.PRResult, error) {
			callOrder = append(callOrder, title)
			bodies[title] = body
			switch {
			case strings.Contains(title, "[UI]"):
				return gitops.PRResult{RepoPath: workDir, Branch: branch, Title: title, URL: "https://github.com/zenit/ui/pull/1", Created: true}, nil
			case strings.Contains(title, "[Backend]"):
				return gitops.PRResult{RepoPath: workDir, Branch: branch, Title: title, URL: "https://gitlab.example.com/zenit/be/-/merge_requests/2", Created: true}, nil
			case strings.Contains(title, "[Daemon]"):
				return gitops.PRResult{RepoPath: workDir, Branch: branch, Title: title, Error: "preset error"}, errors.New("should not overwrite")
			case strings.Contains(title, "[Frontend]"):
				return gitops.PRResult{RepoPath: workDir, Branch: branch, Title: title}, errors.New("push rejected")
			default:
				return gitops.PRResult{RepoPath: workDir, Branch: branch, Title: title, URL: "https://github.com/zenit/docs/pull/5", Created: true}, nil
			}
		})
		var backlinked []string
		var backlinkBody string
		eng.SetPRBacklinker(func(ctx context.Context, workDir, prURL, commentBody string) error {
			backlinked = append(backlinked, prURL)
			backlinkBody = commentBody
			return nil
		})

		res, err := eng.CreateLinkedPRs(context.Background(), "ws-1", "run-links", CreatePRsRequest{TitlePrefix: "REL"})
		if err != nil {
			t.Fatalf("live CreateLinkedPRs: %v", err)
		}
		wantOrder := []string{
			"REL [UI] Cross-repo link test",
			"REL [Backend] Cross-repo link test",
			"REL [Daemon] Cross-repo link test",
			"REL [Frontend] Cross-repo link test",
			"REL [Docs] Cross-repo link test",
		}
		if !reflect.DeepEqual(callOrder, wantOrder) {
			t.Fatalf("PR creation order = %v, want %v", callOrder, wantOrder)
		}
		if !strings.Contains(bodies[wantOrder[1]], "https://github.com/zenit/ui/pull/1") {
			t.Fatalf("backend PR body missing upstream UI link:\n%s", bodies[wantOrder[1]])
		}
		if !strings.Contains(bodies[wantOrder[4]], "https://gitlab.example.com/zenit/be/-/merge_requests/2") {
			t.Fatalf("docs PR body missing upstream backend MR link:\n%s", bodies[wantOrder[4]])
		}
		// Check skipped clean layer and error preservation/population.
		byID := make(map[string]gitops.PRResult, len(res.Results))
		for _, r := range res.Results {
			byID[r.LayerID] = r
		}
		if !byID["clean"].Skipped {
			t.Fatalf("expected clean layer skipped, got %+v", byID["clean"])
		}
		if byID["daemon"].Error != "preset error" {
			t.Fatalf("expected preset error preserved, got %q", byID["daemon"].Error)
		}
		if byID["fe"].Error != "push rejected" {
			t.Fatalf("expected prErr populated on empty Error, got %q", byID["fe"].Error)
		}
		// Only createdEntries[:len-1] receive backlinks: ui and be (docs is last).
		wantBacklinked := []string{
			"https://github.com/zenit/ui/pull/1",
			"https://gitlab.example.com/zenit/be/-/merge_requests/2",
		}
		if !reflect.DeepEqual(backlinked, wantBacklinked) {
			t.Fatalf("backlinked URLs = %v, want %v", backlinked, wantBacklinked)
		}
		for _, url := range []string{
			"https://github.com/zenit/ui/pull/1",
			"https://gitlab.example.com/zenit/be/-/merge_requests/2",
			"https://github.com/zenit/docs/pull/5",
		} {
			if !strings.Contains(backlinkBody, url) {
				t.Errorf("backlink body missing %q:\n%s", url, backlinkBody)
			}
		}
		cur, _ := eng.GetRun("run-links")
		if cur.Layers["ui"].PRURL != "https://github.com/zenit/ui/pull/1" || cur.Layers["be"].PRURL != "https://gitlab.example.com/zenit/be/-/merge_requests/2" {
			t.Fatalf("expected PRURLs persisted on run layers, got ui=%q be=%q", cur.Layers["ui"].PRURL, cur.Layers["be"].PRURL)
		}
	})

	t.Run("postPRBacklinkBestEffort", func(t *testing.T) {
		called := false
		bl := func(ctx context.Context, workDir, prURL, commentBody string) error {
			called = true
			return errors.New("boom")
		}
		if err := postPRBacklinkBestEffort(context.Background(), "", "", "body", bl, nil, false); err != nil || called {
			t.Fatalf("empty url should short-circuit, err=%v called=%v", err, called)
		}
		if err := postPRBacklinkBestEffort(context.Background(), "", "https://github.com/a/b/pull/1", "  ", bl, nil, false); err != nil || called {
			t.Fatalf("empty comment should short-circuit, err=%v called=%v", err, called)
		}
		if err := postPRBacklinkBestEffort(context.Background(), "", "https://github.com/a/b/pull/1", "hi", bl, nil, false); err == nil || !called {
			t.Fatalf("expected backlinker error, err=%v called=%v", err, called)
		}
		if err := postPRBacklinkBestEffort(context.Background(), "", "https://github.com/a/b/pull/1", "hi", nil, nil, true); err != nil {
			t.Fatalf("customPRCreator without backlinker should return nil, got %v", err)
		}
		if err := postPRBacklinkBestEffort(context.Background(), "", "https://gitlab.example.com/g/r/-/merge_requests/4", "hi", nil, nil, false); err != nil {
			t.Fatalf("non-/pull/ URL without forgeSvc should return nil, got %v", err)
		}
	})
}

func TestPipelineReviewExtraErrorHandling(t *testing.T) {
	ctx := context.Background()
	eng := newReviewExtraTestEngine(t)
	nonGitDir := t.TempDir()
	cleanRepo := initReviewExtraRepo(t, map[string]string{"a.txt": "ok\n"})
	dirtyRepo := initReviewExtraRepo(t, map[string]string{"a.txt": "ok\n"})
	if err := os.WriteFile(filepath.Join(dirtyRepo, "b.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	eng.mu.Lock()
	eng.runs["run-active"] = &runRuntime{
		activeCount: 1,
		run: &PipelineRun{
			ID:                 "run-active",
			WorkspaceID:        "ws-1",
			Status:             RunRunning,
			AutoMergeToDevelop: true,
			UseWorktrees:       true,
		},
	}
	eng.runs["run-failed"] = &runRuntime{
		run: &PipelineRun{
			ID:                 "run-failed",
			WorkspaceID:        "ws-1",
			Status:             RunFailed,
			AutoMergeToDevelop: true,
			UseWorktrees:       true,
		},
	}
	eng.runs["run-disabled"] = &runRuntime{
		run: &PipelineRun{
			ID:                 "run-disabled",
			WorkspaceID:        "ws-1",
			Status:             RunDone,
			AutoMergeToDevelop: false,
			UseWorktrees:       true,
		},
	}
	eng.runs["run-blocked"] = &runRuntime{
		run: &PipelineRun{
			ID:                 "run-blocked",
			WorkspaceID:        "ws-1",
			Status:             RunDone,
			AutoMergeToDevelop: true,
			UseWorktrees:       true,
			Synthesis:          &SynthesisReport{Verdict: "PASS", VerifierVerdict: "CHANGES_REQUESTED"},
		},
	}
	eng.runs["run-protected"] = &runRuntime{
		run: &PipelineRun{
			ID:                    "run-protected",
			WorkspaceID:           "ws-1",
			Status:                RunDone,
			AutoMergeToDevelop:    true,
			UseWorktrees:          true,
			AutoMergeTargetBranch: "main",
		},
	}
	eng.runs["run-filter"] = &runRuntime{
		run: &PipelineRun{
			ID:          "run-filter",
			WorkspaceID: "ws-1",
			Status:      RunDone,
			LayerOrder:  []string{"hub", "skipped", "cleaned", "ok", "missing-meta"},
			Layers: map[string]*LayerExecution{
				"hub":          {LayerID: "hub", Role: "orchestrator", Access: "read-only", Status: StateDone, RepoPath: dirtyRepo},
				"skipped":      {LayerID: "skipped", Role: "backend", Status: StateSkipped, RepoPath: dirtyRepo},
				"cleaned":      {LayerID: "cleaned", Role: "backend", Status: StateDone, RepoPath: dirtyRepo, WorktreeCleaned: true},
				"ok":           {LayerID: "ok", LayerName: "OK", Role: "backend", Status: StateDone, RepoPath: cleanRepo, Branch: "fallback-branch"},
				"missing-meta": {LayerID: "missing-meta", LayerName: "Meta", Role: "backend", Status: StateDone, WorkDir: dirtyRepo},
			},
		},
	}
	eng.mu.Unlock()

	// Not found / workspace mismatch across review, merge, auto-merge, PR, and cleanup.
	if _, err := eng.ReviewRunWithOptions(ctx, "ws-1", "nope", false, ""); err == nil {
		t.Error("ReviewRunWithOptions unknown run should fail")
	}
	if _, err := eng.ReviewRunWithOptions(ctx, "ws-other", "run-filter", false, ""); err == nil {
		t.Error("ReviewRunWithOptions wrong workspace should fail")
	}
	if _, err := eng.MergeRunWorktrees(ctx, config.Workspace{ID: "ws-1"}, "run-filter", "rebase", false); err == nil {
		t.Error("MergeRunWorktrees invalid strategy should fail")
	}
	if _, err := eng.MergeRunWorktrees(ctx, config.Workspace{ID: "ws-other"}, "run-filter", "", false); err == nil {
		t.Error("MergeRunWorktrees wrong workspace should fail")
	}
	if _, err := eng.MergeRunWorktrees(ctx, config.Workspace{ID: "ws-1"}, "run-active", "no-ff", false); err == nil {
		t.Error("MergeRunWorktrees with active layers should fail")
	}
	if _, err := eng.AutoMergeRunToDevelop(ctx, "ws-other", "run-active"); err == nil {
		t.Error("AutoMergeRunToDevelop wrong workspace should fail")
	}
	if _, err := eng.AutoMergeRunToDevelop(ctx, "ws-1", "run-active"); err == nil {
		t.Error("AutoMergeRunToDevelop active run should fail")
	}
	if _, err := eng.AutoMergeRunToDevelop(ctx, "ws-1", "run-failed"); err == nil {
		t.Error("AutoMergeRunToDevelop non-DONE run should fail")
	}
	if res, err := eng.AutoMergeRunToDevelop(ctx, "ws-1", "run-disabled"); err != nil || res != nil {
		t.Errorf("AutoMergeRunToDevelop disabled = (%v, %v), want (nil, nil)", res, err)
	}
	if _, err := eng.AutoMergeRunToDevelop(ctx, "ws-1", "run-blocked"); err == nil {
		t.Error("AutoMergeRunToDevelop verifier CHANGES_REQUESTED should fail")
	}
	if _, err := eng.AutoMergeRunToDevelop(ctx, "ws-1", "run-protected"); err == nil {
		t.Error("AutoMergeRunToDevelop protected target should fail")
	}
	if _, err := eng.CleanupWorktrees(ctx, "ws-other", "run-filter"); err == nil {
		t.Error("CleanupWorktrees wrong workspace should fail")
	}
	if _, err := eng.CleanupWorktrees(ctx, "ws-1", "run-active"); err == nil {
		t.Error("CleanupWorktrees active layers should fail")
	}
	if _, err := eng.CreateLinkedPRs(ctx, "ws-other", "run-filter", CreatePRsRequest{DryRun: true}); err == nil {
		t.Error("CreateLinkedPRs wrong workspace should fail")
	}
	eng.SetPRCreator(nil)
	if _, err := eng.CreateLinkedPRs(ctx, "ws-1", "run-filter", CreatePRsRequest{DryRun: false}); err == nil {
		t.Error("CreateLinkedPRs nil prCreator should fail")
	}

	// ReviewRunWithOptions skips orchestrator/skipped/cleaned layers and falls back to RepoPath.
	rev, err := eng.ReviewRunWithOptions(ctx, "ws-1", "run-filter", true, "")
	if err != nil {
		t.Fatalf("ReviewRunWithOptions(run-filter): %v", err)
	}
	if len(rev.Layers) != 2 || rev.Layers[0].LayerID != "ok" || rev.Layers[1].LayerID != "missing-meta" {
		t.Fatalf("unexpected filtered layers: %+v", rev.Layers)
	}

	// MergeRunWorktrees skips unchanged layer and reports missing RepoPath/Branch on dirty layer.
	mRes, err := eng.MergeRunWorktrees(ctx, config.Workspace{ID: "ws-1"}, "run-filter", "", false)
	if err != nil {
		t.Fatalf("MergeRunWorktrees(run-filter): %v", err)
	}
	if len(mRes) != 2 || !mRes[0].Skipped || mRes[1].Error != "Repository-Pfad oder Quell-Branch fehlt" {
		t.Fatalf("unexpected merge results: %+v", mRes)
	}

	// inspectReviewDiffStatOnly invalid baseBranch and non-git dir.
	for _, bad := range []string{"-flag", "a b", "a\nb", "a\x00b"} {
		d := inspectReviewDiffStatOnly(ctx, cleanRepo, bad)
		if !strings.Contains(d.Error, "ungültiger Base-Branch") {
			t.Errorf("baseBranch %q error = %q", bad, d.Error)
		}
	}
	if d := inspectReviewDiffStatOnly(ctx, nonGitDir, ""); d.Error != "Kein Git-Repository" {
		t.Errorf("non-git error = %q", d.Error)
	}

	// NewForgePRCreator(nil) and createForgePRWithTarget on non-git dir.
	if NewForgePRCreator(nil) == nil {
		t.Error("NewForgePRCreator(nil) returned nil")
	}
	if prRes, err := createForgePRWithTarget(ctx, nil, nonGitDir, "", "feat/x", "T", "B", "C", false); err == nil || prRes.Error != "Kein Git-Repository" {
		t.Errorf("createForgePRWithTarget(non-git) = (%+v, %v)", prRes, err)
	}

	// PR review guards and store edge cases.
	if _, err := eng.ListWorkspaceOpenPRs(ctx, config.Workspace{ID: "ws-1"}); err == nil {
		t.Error("ListWorkspaceOpenPRs nil forgeSvc should fail")
	}
	if _, err := eng.ReviewForgePR(ctx, config.Workspace{ID: "ws-1"}, ReviewForgePRRequest{PRNumber: 0}); err == nil {
		t.Error("ReviewForgePR prNumber<=0 should fail")
	}
	if _, err := eng.ReviewForgePR(ctx, config.Workspace{ID: "ws-1"}, ReviewForgePRRequest{PRNumber: 1}); err == nil {
		t.Error("ReviewForgePR nil forgeSvc should fail")
	}
	if got := (&Engine{}).ListPRReviews("ws-1"); len(got) != 0 {
		t.Errorf("ListPRReviews with nil store = %+v", got)
	}
	reviewStorePath := eng.prReviewStorePath("ws-corrupt")
	if err := os.MkdirAll(filepath.Dir(reviewStorePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(reviewStorePath, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := eng.ListPRReviews("ws-corrupt"); len(got) != 0 {
		t.Errorf("ListPRReviews corrupt JSON = %+v", got)
	}
	if err := os.WriteFile(reviewStorePath, []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := eng.ListPRReviews("ws-corrupt"); len(got) != 0 {
		t.Errorf("ListPRReviews null JSON = %+v", got)
	}

	// Helper edge cases: resolveAutoMergeConfig, isAllowedAutoMergeTarget, git guards, formatAutoMergeHistoryMessage, truncateRunes.
	defTarget, defProt := resolveAutoMergeConfig(nil)
	if defTarget != DefaultAutoMergeTargetBranch || !reflect.DeepEqual(defProt, DefaultProtectedBranches) {
		t.Errorf("resolveAutoMergeConfig(nil) = (%q, %v)", defTarget, defProt)
	}
	customTarget, customProt := resolveAutoMergeConfig(&PipelineRun{AutoMergeTargetBranch: "  staging  ", ProtectedBranches: []string{"", "  "}})
	if customTarget != "staging" || !reflect.DeepEqual(customProt, DefaultProtectedBranches) {
		t.Errorf("resolveAutoMergeConfig(custom) = (%q, %v)", customTarget, customProt)
	}
	for _, bad := range []string{"/dev", "dev/", "dev.", "dev.lock", "a..b", "a//b", "a@{0}", "a~b", "a:b", "any"} {
		prot := []string{"main"}
		if bad == "any" {
			prot = []string{"*"}
		}
		if isAllowedAutoMergeTarget(bad, prot) {
			t.Errorf("expected isAllowedAutoMergeTarget(%q, %v) = false", bad, prot)
		}
	}
	if hasLocalBranch(ctx, "", "main") || hasLocalBranch(ctx, cleanRepo, "") || hasLocalBranch(ctx, cleanRepo, "does-not-exist") {
		t.Error("hasLocalBranch returned unexpected true")
	}
	if commitsAheadOfBranch(ctx, "", "main", "feat") != 0 || commitsAheadOfBranch(ctx, cleanRepo, "main", "main") != 0 || commitsAheadOfBranch(ctx, cleanRepo, "main", "missing") != 0 {
		t.Error("commitsAheadOfBranch returned unexpected non-zero")
	}
	if got := formatAutoMergeHistoryMessage("develop", PipelineMergeLayerResult{Merged: true, SourceBranch: "feat/a", CommitSHA: "abc123"}); !strings.Contains(got, "Commit abc123") {
		t.Errorf("merged with sha = %q", got)
	}
	if got := formatAutoMergeHistoryMessage("develop", PipelineMergeLayerResult{Merged: true, SourceBranch: "feat/a"}); strings.Contains(got, "Commit ") {
		t.Errorf("merged without sha = %q", got)
	}
	if got := formatAutoMergeHistoryMessage("develop", PipelineMergeLayerResult{LayerID: "be", Error: "conflict"}); !strings.Contains(got, "fehlgeschlagen für be: conflict") {
		t.Errorf("error message = %q", got)
	}
	if got := formatAutoMergeHistoryMessage("develop", PipelineMergeLayerResult{LayerID: "be", Skipped: true, Message: "Auto-Merge custom"}); got != "Auto-Merge custom" {
		t.Errorf("prefixed skip = %q", got)
	}
	if got := formatAutoMergeHistoryMessage("develop", PipelineMergeLayerResult{LayerID: "be", Skipped: true}); !strings.Contains(got, "übersprungen") {
		t.Errorf("empty skip = %q", got)
	}
	if got := formatAutoMergeHistoryMessage("develop", PipelineMergeLayerResult{LayerID: "be"}); !strings.Contains(got, "abgeschlossen") {
		t.Errorf("empty non-merged = %q", got)
	}
	if got := truncateRunes("äöü", 0, "..."); got != "" {
		t.Errorf("truncateRunes(0) = %q", got)
	}
	if got := truncateRunes("äöü", 3, "..."); got != "äöü" {
		t.Errorf("truncateRunes exact = %q", got)
	}
	if got := truncateRunes("äöüß", 2, "…"); got != "äö…" {
		t.Errorf("truncateRunes multibyte = %q", got)
	}
}
