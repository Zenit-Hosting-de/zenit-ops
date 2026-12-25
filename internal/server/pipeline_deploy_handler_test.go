package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A malformed body may have been meant as a dry-run, so it must never fall through to a real deploy.
func TestDeployPipelineRejectsMalformedBody(t *testing.T) {
	for _, body := range []string{`{"dryRun": true`, `{"layerIds": "daemon"}`} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/workspaces/ws/pipeline/run/deploy", strings.NewReader(body))
		(&Server{}).handleDeployPipeline(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q: expected 400, got %d", body, rec.Code)
		}
	}
}
