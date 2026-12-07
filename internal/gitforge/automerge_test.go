package gitforge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGitLabClient_MergePullRequest_MergeWhenPipelineSucceeds(t *testing.T) {
	var gotPayload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.EscapedPath() == "/api/v4/projects/zenit%2Fzenitd/merge_requests/19/merge" {
			_ = json.NewDecoder(r.Body).Decode(&gotPayload)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"iid":19,"state":"opened","merge_when_pipeline_succeeds":true}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	client := NewGitLabClient(InstanceConfig{
		ID:       "gl-test",
		Provider: ProviderGitLab,
		BaseURL:  srv.URL,
		Token:    "glpat-test",
	})

	err := client.MergePullRequest(context.Background(), "zenit/zenitd", 19, MergePRRequest{
		Method:                    "merge",
		DeleteBranch:              true,
		MergeWhenPipelineSucceeds: true,
	})
	if err != nil {
		t.Fatalf("MergePullRequest(MWPS): %v", err)
	}
	if mwps, _ := gotPayload["merge_when_pipeline_succeeds"].(bool); !mwps {
		t.Fatalf("expected merge_when_pipeline_succeeds=true in payload, got %+v", gotPayload)
	}
	if rm, _ := gotPayload["should_remove_source_branch"].(bool); !rm {
		t.Fatalf("expected should_remove_source_branch=true in payload, got %+v", gotPayload)
	}
}
