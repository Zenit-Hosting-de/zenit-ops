package apistudio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestRedirectStripsCustomCredentialHeadersCrossHost(t *testing.T) {
	seen := make(chan http.Header, 1)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Clone()
	}))
	defer target.Close()
	crossHost := strings.Replace(target.URL, "127.0.0.1", "localhost", 1) + "/final"
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, crossHost, http.StatusFound)
	}))
	defer redir.Close()

	resp := Execute(context.Background(), ExecuteRequest{
		Method: "GET",
		URL:    redir.URL + "/start?token=query-secret",
		Headers: map[string]string{
			"X-Auth-Token":  "hdr-secret",
			"Private-Token": "glpat-secret",
			"Accept":        "text/plain",
		},
		Auth: &APIAuthConfig{Type: "api_key", HeaderName: "X-Custom-Auth", Value: "apikey-secret"},
	}, true)
	if resp.Error != "" || resp.StatusCode != http.StatusOK {
		t.Fatalf("redirect request failed: %+v", resp)
	}
	got := <-seen
	for _, h := range []string{"X-Auth-Token", "Private-Token", "X-Custom-Auth"} {
		if v := got.Get(h); v != "" {
			t.Errorf("%s leaked to another host on redirect: %q", h, v)
		}
	}
	if ref := got.Get("Referer"); strings.Contains(ref, "query-secret") {
		t.Errorf("Referer leaked the previous URL's query to another host: %q", ref)
	}
	if got.Get("Accept") != "text/plain" {
		t.Errorf("non-credential header dropped on redirect: %q", got.Get("Accept"))
	}
}

func TestDotEnvFallbackSkipsOversizedAndDeviceFiles(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, ".env")
	if err := os.WriteFile(big, []byte("BIG=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(big, 2<<20); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env.local"), []byte("SMALL=2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	vars := loadWorkspaceDotEnvFallback(dir)
	if _, ok := vars["BIG"]; ok {
		t.Errorf("oversized .env was parsed: %v", vars)
	}
	if vars["SMALL"] != "2" {
		t.Errorf("SMALL = %q, want 2", vars["SMALL"])
	}

	if runtime.GOOS == "windows" {
		return
	}
	devDir := t.TempDir()
	if err := os.Symlink("/dev/zero", filepath.Join(devDir, ".env")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if err := os.Symlink("/dev/zero", filepath.Join(devDir, "go.mod")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	writeTestFile(t, devDir, "package.json", `{}`)
	if got := loadWorkspaceDotEnvFallback(devDir); len(got) != 0 {
		t.Errorf("device .env produced vars: %v", got)
	}
	if got := InferBaseURL(config.Workspace{Name: "hostile", Path: devDir}); got != "http://127.0.0.1:3000" {
		t.Errorf("InferBaseURL with device go.mod = %q, want :3000", got)
	}
}

func TestOpenAPIJSONLinesAndLinearLookup(t *testing.T) {
	spec := "{\n  \"paths\": {\n    \"/b\": {\n      \"get\": {},\n      \"post\": {}\n    },\n    \"/a\": {\n      \"get\": {}\n    }\n  }\n}\n"
	want := map[string]int{"GET /a": 8, "GET /b": 4, "POST /b": 5}
	for _, r := range extractOpenAPIJSON("openapi.json", []byte(spec), "") {
		key := r.Method + " " + r.Path
		if r.Line != want[key] {
			t.Errorf("%s line = %d, want %d", key, r.Line, want[key])
		}
		delete(want, key)
	}
	if len(want) != 0 {
		t.Errorf("missing routes: %v", want)
	}

	// Escaped keys never match the raw text, which made every lookup scan the whole file.
	var b strings.Builder
	b.WriteString("{\"paths\": {\n")
	n := 0
	for b.Len() < maxDiscoverFileBytes-200 {
		if n > 0 {
			b.WriteString(",\n")
		}
		fmt.Fprintf(&b, "\"/\\u0070%05d\": {\"g\\u0065t\": {}}", n)
		n++
	}
	b.WriteString("\n}}")
	start := time.Now()
	routes := extractOpenAPIJSON("openapi.json", []byte(b.String()), "")
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("hostile OpenAPI spec took %s for %d paths", took, n)
	}
	if len(routes) != n {
		t.Fatalf("routes = %d, want %d", len(routes), n)
	}
}

func TestExportCURLQuotesInvalidMethod(t *testing.T) {
	out := ExportCURL(ExecuteRequest{Method: "GET;$HOME", URL: "http://127.0.0.1:8080/"})
	if !strings.Contains(out, "-X 'GET;$HOME'") {
		t.Fatalf("invalid method not shell-quoted: %s", out)
	}
	if out := ExportCURL(ExecuteRequest{Method: "post", URL: "http://127.0.0.1:8080/"}); !strings.Contains(out, "-X POST ") {
		t.Fatalf("valid method changed: %s", out)
	}
}
