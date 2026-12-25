package gitforge

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGitHubEnableAutoMergeNeverMergesBeforeCIIsGreen(t *testing.T) {
	const clean = `{"errors":[{"message":"Pull request is in clean status"}]}`
	cases := []struct {
		name, graphql, runs, workflows string
		wantMerge, wantPending         bool
	}{
		{name: "native auto-merge", graphql: `{"data":{}}`},
		{name: "ci running", graphql: clean, runs: `{"total_count":2,"workflow_runs":[{"status":"completed","conclusion":"success"},{"status":"in_progress"}]}`, wantPending: true},
		{name: "ci failed", graphql: clean, runs: `{"total_count":1,"workflow_runs":[{"status":"completed","conclusion":"failure"}]}`, wantPending: true},
		{name: "ci not started yet", graphql: clean, runs: `{"total_count":0,"workflow_runs":[]}`, workflows: `{"total_count":1}`, wantPending: true},
		{name: "ci green", graphql: clean, runs: `{"total_count":1,"workflow_runs":[{"status":"completed","conclusion":"success"}]}`, wantMerge: true},
		{name: "repository without ci", graphql: clean, runs: `{"total_count":0,"workflow_runs":[]}`, workflows: `{"total_count":0}`, wantMerge: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			merged := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				body := ""
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/api/graphql":
					body = tc.graphql
				case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/pulls/7/merge"):
					merged = true
					body = `{"merged":true}`
				case strings.HasSuffix(r.URL.Path, "/pulls/7"):
					body = `{"node_id":"PR_x","head":{"sha":"abc"}}`
				case strings.HasSuffix(r.URL.Path, "/actions/runs") && r.URL.Query().Get("head_sha") == "abc":
					body = tc.runs
				case strings.HasSuffix(r.URL.Path, "/actions/workflows"):
					body = tc.workflows
				}
				if body == "" {
					http.NotFound(w, r)
					return
				}
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()

			client := NewGitHubClient(InstanceConfig{ID: "ghe", BaseURL: srv.URL, Token: "test-token"})
			err := client.EnableAutoMerge(context.Background(), "acme/demo", 7, MergePRRequest{Method: "merge"})
			if merged != tc.wantMerge {
				t.Fatalf("merged=%v, want %v (err=%v)", merged, tc.wantMerge, err)
			}
			if errors.Is(err, ErrAutoMergeCIPending) != tc.wantPending || (!tc.wantPending && err != nil) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
