package environments

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
)

func TestBuiltInPostgresSnippetsReadOnlySafe(t *testing.T) {
	builtins := BuiltInPostgresSnippets()
	if len(builtins) != 5 {
		t.Fatalf("expected 5 built-in snippets, got %d", len(builtins))
	}

	seenIDs := make(map[string]bool, len(builtins))
	expectedKeywords := []string{
		"__EFMigrationsHistory",
		"pg_total_relation_size",
		"pg_stat_activity",
		"pg_locks",
		"pg_size_pretty",
	}

	for i, sn := range builtins {
		if sn.ID == "" || seenIDs[sn.ID] {
			t.Fatalf("duplicate or empty built-in snippet ID at %d: %q", i, sn.ID)
		}
		seenIDs[sn.ID] = true
		if !sn.BuiltIn {
			t.Errorf("snippet %q expected BuiltIn=true", sn.ID)
		}
		if strings.TrimSpace(sn.Name) == "" || strings.TrimSpace(sn.Query) == "" {
			t.Errorf("snippet %q has empty name or query", sn.ID)
		}
		if err := ValidateSQLSafety(sn.Query, true); err != nil {
			t.Errorf("built-in snippet %q failed read-only SQL safety check: %v", sn.ID, err)
		}
		if !strings.Contains(sn.Query, expectedKeywords[i]) {
			t.Errorf("built-in snippet %q expected query to contain %q, got %q", sn.ID, expectedKeywords[i], sn.Query)
		}
	}
}

func TestSnippetStoreCRUDAndPersistence(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewSnippetStore(dataDir)
	if err != nil {
		t.Fatalf("NewSnippetStore: %v", err)
	}

	wsID := "ws-snip-1"
	envA := "env-prod"
	envB := "env-dev"

	// Initial list contains only built-in snippets.
	initial := store.List(wsID, envA)
	if len(initial) != 5 {
		t.Fatalf("expected 5 built-in snippets initially, got %d", len(initial))
	}

	// Validation errors.
	if _, err := store.Create(wsID, envA, SQLSnippet{Name: "", Query: "SELECT 1"}); err == nil {
		t.Fatal("expected error when creating snippet with empty name")
	}
	if _, err := store.Create(wsID, envA, SQLSnippet{Name: "Empty", Query: "   "}); err == nil {
		t.Fatal("expected error when creating snippet with empty query")
	}
	if _, err := store.Create("../evil", envA, SQLSnippet{Name: "BadWS", Query: "SELECT 1"}); err == nil {
		t.Fatal("expected error for invalid workspaceId")
	}

	// Create custom snippets in envA and envB.
	createdA, err := store.Create(wsID, envA, SQLSnippet{
		ID:          "builtin-hijack", // must be replaced with generated snip-* ID
		Name:        "Recent Orders",
		Description: "Last 10 orders",
		Query:       "SELECT id, status FROM orders ORDER BY created_at DESC LIMIT 10",
		Category:    "diagnostics",
		BuiltIn:     true, // must be forced to false
	})
	if err != nil {
		t.Fatalf("Create envA: %v", err)
	}
	if createdA.BuiltIn {
		t.Fatal("expected custom snippet to have BuiltIn=false")
	}
	if !strings.HasPrefix(createdA.ID, "snip-") {
		t.Fatalf("expected generated snip-* ID, got %q", createdA.ID)
	}
	if createdA.CreatedAt.IsZero() {
		t.Fatal("expected non-zero CreatedAt")
	}

	createdB, err := store.Create(wsID, envB, SQLSnippet{
		Name:     "Users Count",
		Query:    "SELECT count(*) FROM users",
		Category: "unknown-cat", // defaults to custom
	})
	if err != nil {
		t.Fatalf("Create envB: %v", err)
	}
	if createdB.Category != "custom" {
		t.Fatalf("expected default category 'custom', got %q", createdB.Category)
	}

	// Verify file location and 0600 permissions.
	snippetFile := filepath.Join(dataDir, "environments", wsID+"_snippets.json")
	info, err := os.Stat(snippetFile)
	if err != nil {
		t.Fatalf("stat snippets file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected 0600 permissions on snippets file, got %o", perm)
	}

	// Verify environment scoping.
	listA := store.List(wsID, envA)
	if len(listA) != 6 || listA[5].ID != createdA.ID {
		t.Fatalf("unexpected envA snippets: len=%d", len(listA))
	}
	listB := store.List(wsID, envB)
	if len(listB) != 6 || listB[5].ID != createdB.ID {
		t.Fatalf("unexpected envB snippets: len=%d", len(listB))
	}

	// Reload from disk in a fresh store instance.
	reloaded, err := NewSnippetStore(dataDir)
	if err != nil {
		t.Fatalf("NewSnippetStore reload: %v", err)
	}
	reloadedA := reloaded.List(wsID, envA)
	if len(reloadedA) != 6 || reloadedA[5].Name != "Recent Orders" {
		t.Fatalf("reloaded envA snippets mismatch: %+v", reloadedA)
	}

	// Deleting a built-in snippet must be rejected.
	if err := reloaded.Delete(wsID, envA, "builtin-ef-migrations"); !errors.Is(err, ErrBuiltInSnippet) {
		t.Fatalf("expected ErrBuiltInSnippet, got %v", err)
	}

	// Deleting a missing snippet returns ErrSnippetNotFound.
	if err := reloaded.Delete(wsID, envA, "snip-does-not-exist"); !errors.Is(err, ErrSnippetNotFound) {
		t.Fatalf("expected ErrSnippetNotFound, got %v", err)
	}

	// Deleting a custom snippet succeeds and leaves envB intact.
	if err := reloaded.Delete(wsID, envA, createdA.ID); err != nil {
		t.Fatalf("Delete custom snippet: %v", err)
	}
	if len(reloaded.List(wsID, envA)) != 5 {
		t.Fatalf("expected only 5 built-ins left in envA after delete")
	}
	if len(reloaded.List(wsID, envB)) != 6 {
		t.Fatalf("expected envB snippet to remain intact")
	}
}

func TestSnippetStoreConcurrentRace(t *testing.T) {
	store, err := NewSnippetStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewSnippetStore: %v", err)
	}

	const workers = 12
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		idx := i
		go func() {
			defer wg.Done()
			sn, err := store.Create("ws-race", "env-1", SQLSnippet{
				Name:  fmt.Sprintf("Query %d", idx),
				Query: fmt.Sprintf("SELECT %d", idx),
			})
			if err != nil {
				t.Errorf("Create(%d): %v", idx, err)
				return
			}
			_ = store.List("ws-race", "env-1")
			if idx%2 == 0 {
				if err := store.Delete("ws-race", "env-1", sn.ID); err != nil {
					t.Errorf("Delete(%d): %v", idx, err)
				}
			}
		}()
	}
	wg.Wait()

	final := store.List("ws-race", "env-1")
	if len(final) != 5+workers/2 {
		t.Fatalf("expected %d snippets after concurrent ops, got %d", 5+workers/2, len(final))
	}
}

func TestProbeHealthBlocksIMDSAndInvalidSchemes(t *testing.T) {
	blockedURLs := []string{
		"http://169.254.169.254/latest/meta-data/",
		"https://169.254.169.254/computeMetadata/v1/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://sub.metadata.google.internal/",
		"http://169.254.12.34/healthz",
		"http://[fe80::1]/healthz",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"ftp://example.com/health",
		"file:///etc/passwd",
		"",
	}

	for _, raw := range blockedURLs {
		res := ProbeHealth(context.Background(), Environment{HealthURL: raw})
		if res.OK {
			t.Errorf("ProbeHealth(%q) expected OK=false, got OK=true", raw)
		}
		if strings.TrimSpace(res.Error) == "" {
			t.Errorf("ProbeHealth(%q) expected non-empty Error", raw)
		}
		if res.CheckedAt.IsZero() {
			t.Errorf("ProbeHealth(%q) expected non-zero CheckedAt", raw)
		}
	}
}

func TestProbeHealthLiveHTTPServer(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		// Write > 4 KiB to verify body limit draining works without error.
		_, _ = w.Write([]byte(strings.Repeat("ok", 4096)))
	})
	mux.HandleFunc("/base", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/redirect-ok", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/healthz", http.StatusFound)
	})
	mux.HandleFunc("/redirect-imds", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	})
	mux.HandleFunc("/unhealthy", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("down"))
	})

	ts := httptest.NewServer(mux)
	defer ts.Close()

	// 1. HealthURL takes precedence over BaseURL.
	res := ProbeHealth(context.Background(), Environment{
		BaseURL:   ts.URL + "/unhealthy",
		HealthURL: ts.URL + "/healthz",
	})
	if !res.OK || res.StatusCode != http.StatusOK || res.StatusText != "OK" {
		t.Fatalf("expected healthy 200 OK, got %+v", res)
	}
	if res.URL != ts.URL+"/healthz" || res.FinalURL != ts.URL+"/healthz" {
		t.Fatalf("unexpected URL/FinalURL: %+v", res)
	}
	if res.Error != "" {
		t.Fatalf("expected empty Error, got %q", res.Error)
	}

	// 2. Fallback to BaseURL when HealthURL is empty.
	resBase := ProbeHealth(context.Background(), Environment{
		BaseURL: ts.URL + "/base",
	})
	if !resBase.OK || resBase.StatusCode != http.StatusNoContent {
		t.Fatalf("expected healthy 204 via BaseURL fallback, got %+v", resBase)
	}

	// 3. Safe redirect is followed and updates FinalURL.
	resRedir := ProbeHealth(context.Background(), Environment{
		HealthURL: ts.URL + "/redirect-ok",
	})
	if !resRedir.OK || resRedir.StatusCode != http.StatusOK || resRedir.FinalURL != ts.URL+"/healthz" {
		t.Fatalf("expected followed redirect to /healthz, got %+v", resRedir)
	}

	// 4. Redirect to IMDS is blocked.
	resIMDS := ProbeHealth(context.Background(), Environment{
		HealthURL: ts.URL + "/redirect-imds",
	})
	if resIMDS.OK || !strings.Contains(strings.ToLower(resIMDS.Error), "blocked") {
		t.Fatalf("expected redirect to IMDS to be blocked, got %+v", resIMDS)
	}

	// 5. 503 Service Unavailable yields OK=false with status details.
	resDown := ProbeHealth(context.Background(), Environment{
		HealthURL: ts.URL + "/unhealthy",
	})
	if resDown.OK || resDown.StatusCode != http.StatusServiceUnavailable || resDown.StatusText != "Service Unavailable" {
		t.Fatalf("expected unhealthy 503 result, got %+v", resDown)
	}
}

func TestProbeHealthBlocksSelfAndMetadataWhileAllowingLoopbackServer(t *testing.T) {
	selfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer selfSrv.Close()

	otherSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer otherSrv.Close()

	netguard.ClearSelfListenAddrs()
	netguard.RegisterSelfListenAddr(selfSrv.Listener.Addr().String())
	t.Cleanup(netguard.ClearSelfListenAddrs)

	// Self-target must be blocked.
	resSelf := ProbeHealth(context.Background(), Environment{HealthURL: selfSrv.URL})
	if resSelf.OK || !strings.Contains(strings.ToLower(resSelf.Error), "self-ssrf") {
		t.Fatalf("expected self-target blocked by self-SSRF policy, got %+v", resSelf)
	}

	// Metadata (including obfuscated numeric IPv4) must be blocked.
	for _, raw := range []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://2852039166/latest/meta-data/",
		"http://0xA9FEA9FE/latest/meta-data/",
		"http://100.100.100.200/latest/meta-data/",
		"http://0.0.0.0:8080/health",
	} {
		resMeta := ProbeHealth(context.Background(), Environment{HealthURL: raw})
		if resMeta.OK || !strings.Contains(strings.ToLower(resMeta.Error), "blocked") {
			t.Errorf("expected metadata/unspecified target %q blocked, got %+v", raw, resMeta)
		}
	}

	// Non-self loopback httptest server must still be allowed.
	resOther := ProbeHealth(context.Background(), Environment{HealthURL: otherSrv.URL})
	if !resOther.OK || resOther.StatusCode != http.StatusOK {
		t.Fatalf("expected non-self loopback server allowed, got %+v", resOther)
	}
}
