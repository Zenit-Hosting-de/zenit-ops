package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
)

func TestForgeCommand_HelpAndValidation(t *testing.T) {
	dataDir := t.TempDir()

	for _, args := range [][]string{
		{},
		{"help"},
		{"--help"},
		{"-h"},
	} {
		var stdout, stderr bytes.Buffer
		code := runForgeCommand(args, &stdout, &stderr, dataDir)
		if code != 0 {
			t.Fatalf("runForgeCommand(%v) returned %d, want 0 (stderr=%q)", args, code, stderr.String())
		}
		out := stdout.String()
		for _, want := range []string{
			"zenit-ops forge list",
			"zenit-ops forge add",
			"zenit-ops forge remove",
			"zenit-ops forge test",
			"zenit-ops forge detect",
			"zenit-ops forge issues",
			"zenit-ops forge prs",
			"zenit-ops forge ci",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("help output for %v missing %q:\n%s", args, want, out)
			}
		}
	}

	// Unknown subcommand -> exit code 2
	var stdout, stderr bytes.Buffer
	if code := runForgeCommand([]string{"unknown-subcmd"}, &stdout, &stderr, dataDir); code != 2 {
		t.Fatalf("unknown subcmd returned %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "unbekannter forge-Unterbefehl") {
		t.Fatalf("unexpected stderr for unknown subcmd: %q", stderr.String())
	}

	// Missing required flags on add -> exit code 2
	stderr.Reset()
	if code := runForgeCommand([]string{"add", "--name", "Missing Provider"}, &stdout, &stderr, dataDir); code != 2 {
		t.Fatalf("add without --provider returned %d, want 2", code)
	}

	// Missing ID on remove -> exit code 2
	stderr.Reset()
	if code := runForgeCommand([]string{"remove"}, &stdout, &stderr, dataDir); code != 2 {
		t.Fatalf("remove without id returned %d, want 2", code)
	}
}

func TestForgeCommand_CustomGitLabEndToEnd(t *testing.T) {
	const (
		rawToken    = "glpat-supersecret-cli-token-9876543210"
		projectPath = "platform/core/zenit-api"
		encodedProj = "platform%2Fcore%2Fzenit-api"
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("PRIVATE-TOKEN"); got != rawToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"401 Unauthorized"}`))
			return
		}

		w.Header().Set("Content-Type", "application/json")
		escaped := r.URL.EscapedPath()

		switch {
		case escaped == "/api/v4/user":
			_, _ = w.Write([]byte(`{"id":7,"username":"zenit-bot","name":"Zenit Ops Bot"}`))
		case escaped == "/api/v4/version":
			_, _ = w.Write([]byte(`{"version":"17.6.2-ee"}`))
		case escaped == "/api/v4/projects/"+encodedProj+"/issues":
			_, _ = w.Write([]byte(`[
				{
					"iid": 42,
					"title": "Self-hosted GitLab OAuth Timeout",
					"description": "Retry backoff needed",
					"state": "opened",
					"author": {"username": "alice"},
					"labels": ["bug", "gitlab"],
					"assignees": [{"username": "bob"}],
					"web_url": "https://git.corp.local/platform/core/zenit-api/-/issues/42",
					"created_at": "2026-12-01T10:00:00Z",
					"updated_at": "2026-12-02T10:00:00Z"
				}
			]`))
		case escaped == "/api/v4/projects/"+encodedProj+"/merge_requests":
			_, _ = w.Write([]byte(`[
				{
					"iid": 15,
					"title": "feat: add forge CLI subcommands",
					"description": "Adds zenit-ops forge",
					"state": "opened",
					"draft": true,
					"author": {"username": "carol"},
					"source_branch": "feat/forge-cli",
					"target_branch": "main",
					"web_url": "https://git.corp.local/platform/core/zenit-api/-/merge_requests/15",
					"merge_status": "can_be_merged",
					"labels": ["cli"],
					"created_at": "2026-12-01T11:00:00Z",
					"updated_at": "2026-12-02T11:00:00Z"
				}
			]`))
		case escaped == "/api/v4/projects/"+encodedProj+"/pipelines":
			_, _ = w.Write([]byte(`[
				{
					"id": 9001,
					"iid": 88,
					"name": "Build & Test",
					"ref": "main",
					"sha": "abcdef1234567890",
					"status": "success",
					"web_url": "https://git.corp.local/platform/core/zenit-api/-/pipelines/9001",
					"created_at": "2026-12-02T09:00:00Z",
					"updated_at": "2026-12-02T09:05:00Z"
				}
			]`))
		case escaped == "/api/v4/projects/"+encodedProj+"/pipelines/9001/jobs":
			_, _ = w.Write([]byte(`[
				{
					"id": 501,
					"name": "go-test",
					"stage": "test",
					"status": "success",
					"web_url": "https://git.corp.local/platform/core/zenit-api/-/jobs/501"
				}
			]`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"not found"}`))
		}
	}))
	defer srv.Close()

	dataDir := t.TempDir()

	assertNoTokenLeak := func(step, stdout, stderr string) {
		t.Helper()
		if strings.Contains(stdout, rawToken) || strings.Contains(stderr, rawToken) {
			t.Fatalf("%s leaked raw token!\nstdout:\n%s\nstderr:\n%s", step, stdout, stderr)
		}
	}

	// 1. add custom self-hosted GitLab instance
	var addOut, addErr bytes.Buffer
	code := runForgeCommand([]string{
		"add",
		"--name", "Corp GitLab",
		"--provider", "gitlab",
		"--url", srv.URL,
		"--token", rawToken,
		"--namespace", "platform",
		"--insecure",
		"--default",
		"--json",
	}, &addOut, &addErr, dataDir)
	assertNoTokenLeak("add", addOut.String(), addErr.String())
	if code != 0 {
		t.Fatalf("forge add failed: code=%d stderr=%q", code, addErr.String())
	}

	var added gitforge.InstanceConfig
	if err := json.Unmarshal(addOut.Bytes(), &added); err != nil {
		t.Fatalf("unmarshal add --json output: %v\nraw:\n%s", err, addOut.String())
	}
	if added.ID == "" || added.Name != "Corp GitLab" || added.Provider != gitforge.ProviderGitLab {
		t.Fatalf("unexpected added instance: %+v", added)
	}
	if added.Token != "" {
		t.Fatalf("expected added.Token to be empty/masked, got %q", added.Token)
	}
	if !added.HasToken || added.TokenHint == "" {
		t.Fatalf("expected HasToken=true and non-empty TokenHint, got %+v", added)
	}
	if !added.InsecureSkipVerify || !added.IsDefault || added.DefaultNamespace != "platform" {
		t.Fatalf("expected flags persisted on added instance, got %+v", added)
	}

	// 2. list --json (verify token is masked!)
	var listOut, listErr bytes.Buffer
	code = runForgeCommand([]string{"list", "--json"}, &listOut, &listErr, dataDir)
	assertNoTokenLeak("list --json", listOut.String(), listErr.String())
	if code != 0 {
		t.Fatalf("forge list --json failed: code=%d stderr=%q", code, listErr.String())
	}

	var listed forgeListOutput
	if err := json.Unmarshal(listOut.Bytes(), &listed); err != nil {
		t.Fatalf("unmarshal list --json output: %v\nraw:\n%s", err, listOut.String())
	}
	if listed.Count != 1 || len(listed.Instances) != 1 {
		t.Fatalf("expected 1 instance, got %+v", listed)
	}
	if listed.Instances[0].ID != added.ID || listed.Instances[0].Token != "" || !listed.Instances[0].HasToken {
		t.Fatalf("unexpected listed instance or unmasked token: %+v", listed.Instances[0])
	}
	if listed.Instances[0].TokenHint != gitforge.MaskToken(rawToken) {
		t.Fatalf("expected TokenHint %q, got %q", gitforge.MaskToken(rawToken), listed.Instances[0].TokenHint)
	}

	// Also verify human-readable list never leaks raw token
	var listTextOut, listTextErr bytes.Buffer
	if code = runForgeCommand([]string{"list"}, &listTextOut, &listTextErr, dataDir); code != 0 {
		t.Fatalf("forge list failed: code=%d stderr=%q", code, listTextErr.String())
	}
	assertNoTokenLeak("list", listTextOut.String(), listTextErr.String())
	if !strings.Contains(listTextOut.String(), "Corp GitLab") || !strings.Contains(listTextOut.String(), listed.Instances[0].TokenHint) {
		t.Fatalf("expected instance name and masked token hint in text list:\n%s", listTextOut.String())
	}

	// 3. test --json against httptest.NewServer
	var testOut, testErr bytes.Buffer
	code = runForgeCommand([]string{"test", added.ID, "--json"}, &testOut, &testErr, dataDir)
	assertNoTokenLeak("test --json", testOut.String(), testErr.String())
	if code != 0 {
		t.Fatalf("forge test --json failed: code=%d stdout=%q stderr=%q", code, testOut.String(), testErr.String())
	}

	var testRes gitforge.ConnectionTestResult
	if err := json.Unmarshal(testOut.Bytes(), &testRes); err != nil {
		t.Fatalf("unmarshal test --json output: %v\nraw:\n%s", err, testOut.String())
	}
	if !testRes.OK || testRes.Username != "zenit-bot" || testRes.Version != "17.6.2-ee" || testRes.AuthSource != "pat" {
		t.Fatalf("unexpected test result: %+v", testRes)
	}

	// 4. Create temp git repo with custom self-hosted remote and run detect --json
	repoDir := t.TempDir()
	runGitCmd(t, repoDir, "init")
	runGitCmd(t, repoDir, "remote", "add", "origin", srv.URL+"/"+projectPath+".git")

	var detectOut, detectErr bytes.Buffer
	code = runForgeCommand([]string{"detect", repoDir, "--json"}, &detectOut, &detectErr, dataDir)
	assertNoTokenLeak("detect --json", detectOut.String(), detectErr.String())
	if code != 0 {
		t.Fatalf("forge detect --json failed: code=%d stdout=%q stderr=%q", code, detectOut.String(), detectErr.String())
	}

	var detected gitforge.DetectedForgeRepo
	if err := json.Unmarshal(detectOut.Bytes(), &detected); err != nil {
		t.Fatalf("unmarshal detect --json output: %v\nraw:\n%s", err, detectOut.String())
	}
	if !detected.Detected || detected.Provider != gitforge.ProviderGitLab || detected.InstanceID != added.ID {
		t.Fatalf("unexpected detected repo: %+v", detected)
	}
	if detected.FullPath != projectPath || !detected.HasAuth {
		t.Fatalf("expected fullPath=%q and hasAuth=true, got %+v", projectPath, detected)
	}

	// 5. issues --json
	var issuesOut, issuesErr bytes.Buffer
	code = runForgeCommand([]string{"issues", repoDir, "--state", "open", "--limit", "10", "--json"}, &issuesOut, &issuesErr, dataDir)
	assertNoTokenLeak("issues --json", issuesOut.String(), issuesErr.String())
	if code != 0 {
		t.Fatalf("forge issues --json failed: code=%d stderr=%q", code, issuesErr.String())
	}

	var issuesRes forgeIssuesOutput
	if err := json.Unmarshal(issuesOut.Bytes(), &issuesRes); err != nil {
		t.Fatalf("unmarshal issues --json output: %v\nraw:\n%s", err, issuesOut.String())
	}
	if issuesRes.Count != 1 || len(issuesRes.Issues) != 1 {
		t.Fatalf("expected 1 issue, got %+v", issuesRes)
	}
	if issuesRes.Issues[0].Number != 42 || issuesRes.Issues[0].State != "open" || issuesRes.Issues[0].Author != "alice" {
		t.Fatalf("unexpected issue: %+v", issuesRes.Issues[0])
	}

	// 6. prs --json (explicit --instance also exercised)
	var prsOut, prsErr bytes.Buffer
	code = runForgeCommand([]string{"prs", repoDir, "--state", "open", "--instance", added.ID, "--limit", "10", "--json"}, &prsOut, &prsErr, dataDir)
	assertNoTokenLeak("prs --json", prsOut.String(), prsErr.String())
	if code != 0 {
		t.Fatalf("forge prs --json failed: code=%d stderr=%q", code, prsErr.String())
	}

	var prsRes forgePRsOutput
	if err := json.Unmarshal(prsOut.Bytes(), &prsRes); err != nil {
		t.Fatalf("unmarshal prs --json output: %v\nraw:\n%s", err, prsOut.String())
	}
	if prsRes.Count != 1 || len(prsRes.PullRequests) != 1 {
		t.Fatalf("expected 1 PR/MR, got %+v", prsRes)
	}
	mr := prsRes.PullRequests[0]
	if mr.Number != 15 || !mr.Draft || mr.SourceBranch != "feat/forge-cli" || mr.TargetBranch != "main" {
		t.Fatalf("unexpected PR/MR: %+v", mr)
	}

	// 7. ci --json
	var ciOut, ciErr bytes.Buffer
	code = runForgeCommand([]string{"ci", repoDir, "--limit", "5", "--json"}, &ciOut, &ciErr, dataDir)
	assertNoTokenLeak("ci --json", ciOut.String(), ciErr.String())
	if code != 0 {
		t.Fatalf("forge ci --json failed: code=%d stderr=%q", code, ciErr.String())
	}

	var ciRes forgeCIOutput
	if err := json.Unmarshal(ciOut.Bytes(), &ciRes); err != nil {
		t.Fatalf("unmarshal ci --json output: %v\nraw:\n%s", err, ciOut.String())
	}
	if ciRes.Count != 1 || len(ciRes.Pipelines) != 1 {
		t.Fatalf("expected 1 pipeline, got %+v", ciRes)
	}
	pipe := ciRes.Pipelines[0]
	if pipe.ID != "9001" || pipe.Status != "success" || pipe.Ref != "main" || len(pipe.Jobs) != 1 || pipe.Jobs[0].Name != "go-test" {
		t.Fatalf("unexpected CI pipeline: %+v", pipe)
	}

	// 8. remove <id> (and confirm list --json is empty afterward)
	var rmOut, rmErr bytes.Buffer
	code = runForgeCommand([]string{"remove", added.ID}, &rmOut, &rmErr, dataDir)
	assertNoTokenLeak("remove", rmOut.String(), rmErr.String())
	if code != 0 {
		t.Fatalf("forge remove failed: code=%d stderr=%q", code, rmErr.String())
	}
	if !strings.Contains(rmOut.String(), added.ID) {
		t.Fatalf("expected removed instance ID in output:\n%s", rmOut.String())
	}

	var listAfterOut, listAfterErr bytes.Buffer
	if code = runForgeCommand([]string{"list", "--json"}, &listAfterOut, &listAfterErr, dataDir); code != 0 {
		t.Fatalf("forge list --json after remove failed: code=%d stderr=%q", code, listAfterErr.String())
	}
	var listedAfter forgeListOutput
	if err := json.Unmarshal(listAfterOut.Bytes(), &listedAfter); err != nil {
		t.Fatalf("unmarshal list --json after remove: %v", err)
	}
	if listedAfter.Count != 0 || len(listedAfter.Instances) != 0 {
		t.Fatalf("expected 0 instances after remove, got %+v", listedAfter)
	}

	// Removing again should return exit code 1
	var rmAgainOut, rmAgainErr bytes.Buffer
	if code = runForgeCommand([]string{"rm", added.ID}, &rmAgainOut, &rmAgainErr, dataDir); code != 1 {
		t.Fatalf("expected exit code 1 when removing missing instance, got %d", code)
	}
}
