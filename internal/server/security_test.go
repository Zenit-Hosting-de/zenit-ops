package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

func TestSecurityCORSAllowlistAndPreflight(t *testing.T) {
	env := newIntegrationEnv(t, "CORSTOK1")
	tsURL, err := url.Parse(env.ts.URL)
	if err != nil {
		t.Fatalf("parse ts URL: %v", err)
	}
	port := tsURL.Port()

	allowedOrigins := []string{
		"http://127.0.0.1:" + port,
		"http://localhost:" + port,
		"http://[::1]:" + port,
		"http://192.168.1.50:3333", // configured LANURL
	}

	for _, origin := range allowedOrigins {
		t.Run("allowed_preflight_"+origin, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodOptions, env.ts.URL+"/api/workspaces", nil)
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			req.Header.Set("Origin", origin)
			resp, err := env.client.Do(req)
			if err != nil {
				t.Fatalf("do request: %v", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusNoContent {
				t.Fatalf("expected 204 for allowed preflight %q, got %d", origin, resp.StatusCode)
			}
			if got := resp.Header.Get("Access-Control-Allow-Origin"); got != origin {
				t.Fatalf("expected ACAO=%q, got %q", origin, got)
			}
			if got := resp.Header.Get("Vary"); !strings.Contains(got, "Origin") {
				t.Fatalf("expected Vary to contain Origin, got %q", got)
			}
			if methods := resp.Header.Get("Access-Control-Allow-Methods"); !strings.Contains(methods, "PATCH") {
				t.Fatalf("expected Access-Control-Allow-Methods to include PATCH, got %q", methods)
			}
		})
	}

	disallowedOrigins := []string{
		"https://evil.example",
		"http://evil.example:" + port,
		"http://127.0.0.1:9999",
		"http://localhost:9999",
		"null",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"http://127.0.0.1:" + port + "/extra-path",
		"http://user:pass@127.0.0.1:" + port,
	}

	for _, origin := range disallowedOrigins {
		t.Run("rejected_preflight_"+origin, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodOptions, env.ts.URL+"/api/workspaces", nil)
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			req.Header.Set("Origin", origin)
			resp, err := env.client.Do(req)
			if err != nil {
				t.Fatalf("do request: %v", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("expected 403 for disallowed preflight %q, got %d", origin, resp.StatusCode)
			}
			if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
				t.Fatalf("disallowed origin %q must not be reflected in ACAO, got %q", origin, got)
			}
			if got := resp.Header.Get("Vary"); !strings.Contains(got, "Origin") {
				t.Fatalf("expected Vary to contain Origin, got %q", got)
			}
		})

		t.Run("no_acao_on_get_"+origin, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, env.ts.URL+"/api/health", nil)
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			req.Header.Set("Origin", origin)
			resp, err := env.client.Do(req)
			if err != nil {
				t.Fatalf("do request: %v", err)
			}
			defer resp.Body.Close()

			if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
				t.Fatalf("disallowed origin %q must not be reflected on GET, got %q", origin, got)
			}
		})
	}
}

func TestSecurityLoopbackCSRFProtection(t *testing.T) {
	env := newIntegrationEnv(t, "CSRFTOK1")

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		t.Run("reject_evil_origin_"+method, func(t *testing.T) {
			req, err := http.NewRequest(method, env.ts.URL+"/api/workspaces", strings.NewReader(`{}`))
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", "https://evil.example")
			resp, err := env.client.Do(req)
			if err != nil {
				t.Fatalf("do request: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("%s with evil Origin: got %d, want 403", method, resp.StatusCode)
			}
		})

		t.Run("reject_cross_site_sec_fetch_"+method, func(t *testing.T) {
			req, err := http.NewRequest(method, env.ts.URL+"/api/workspaces", strings.NewReader(`{}`))
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Sec-Fetch-Site", "cross-site")
			resp, err := env.client.Do(req)
			if err != nil {
				t.Fatalf("do request: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("%s with Sec-Fetch-Site: cross-site: got %d, want 403", method, resp.StatusCode)
			}
		})
	}

	t.Run("allow_cli_post_without_origin", func(t *testing.T) {
		wsDir := t.TempDir()
		req, err := http.NewRequest(http.MethodPost, env.ts.URL+"/api/workspaces", strings.NewReader(`{"name":"CLI WS","path":`+strconv.Quote(wsDir)+`}`))
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := env.client.Do(req)
		if err != nil {
			t.Fatalf("do request: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("CLI POST without Origin: got %d, want 201 (body=%s)", resp.StatusCode, string(body))
		}
	})

	t.Run("allow_same_origin_browser_post", func(t *testing.T) {
		wsDir := t.TempDir()
		req, err := http.NewRequest(http.MethodPost, env.ts.URL+"/api/workspaces", strings.NewReader(`{"name":"Browser WS","path":`+strconv.Quote(wsDir)+`}`))
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", env.ts.URL)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		resp, err := env.client.Do(req)
		if err != nil {
			t.Fatalf("do request: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("same-origin POST: got %d, want 201 (body=%s)", resp.StatusCode, string(body))
		}
	})
}

func TestSecurityWebSocketCSWSHProtection(t *testing.T) {
	// 1. Direct unit checks on eventWSUpgrader.CheckOrigin
	cases := []struct {
		name         string
		host         string
		origin       string
		secFetchSite string
		want         bool
	}{
		{"same origin loopback", "127.0.0.1:3333", "http://127.0.0.1:3333", "same-origin", true},
		{"localhost alias same port", "127.0.0.1:3333", "http://localhost:3333", "same-site", true},
		{"ipv6 loopback same port", "127.0.0.1:3333", "http://[::1]:3333", "", true},
		{"non-browser empty origin", "127.0.0.1:3333", "", "", true},
		{"evil origin rejected", "127.0.0.1:3333", "https://evil.example", "", false},
		{"wrong port loopback rejected", "127.0.0.1:3333", "http://127.0.0.1:9999", "", false},
		{"cross-site sec-fetch rejected even with empty origin", "127.0.0.1:3333", "", "cross-site", false},
		{"cross-site sec-fetch rejected even with matching origin", "127.0.0.1:3333", "http://127.0.0.1:3333", "cross-site", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://"+tc.host+"/api/events/ws", nil)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.secFetchSite != "" {
				req.Header.Set("Sec-Fetch-Site", tc.secFetchSite)
			}
			if got := eventWSUpgrader.CheckOrigin(req); got != tc.want {
				t.Fatalf("CheckOrigin() = %v, want %v", got, tc.want)
			}
		})
	}

	// 2. Live WebSocket upgrade test via httptest.Server
	env := newIntegrationEnv(t, "WSTOKEN1")
	wsURL := "ws" + strings.TrimPrefix(env.ts.URL, "http") + "/api/events/ws"

	evilHeaders := http.Header{}
	evilHeaders.Set("Origin", "https://evil.example")
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, evilHeaders)
	if err == nil {
		conn.Close()
		t.Fatalf("expected evil-origin WS dial to fail, but succeeded")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("expected 403 Forbidden for evil-origin WS handshake, got %d (err=%v)", status, err)
	}

	goodHeaders := http.Header{}
	goodHeaders.Set("Origin", env.ts.URL)
	conn, resp, err = websocket.DefaultDialer.Dial(wsURL, goodHeaders)
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("expected allowed-origin WS dial to succeed, got err=%v (status=%d)", err, status)
	}
	_ = conn.Close()
}

func TestSecurityAuthRateLimitingAndReset(t *testing.T) {
	const secret = "RATE8888"
	env := newIntegrationEnv(t, secret)
	handler := env.srv.Handler()

	// 1. Repeated failed attempts on POST /api/auth/verify trigger 429 with Retry-After.
	attackerIP := "192.168.50.77:51000"
	for i := 1; i < defaultAuthMaxFailures; i++ {
		req := httptest.NewRequest(http.MethodPost, "http://192.168.1.50:3333/api/auth/verify", strings.NewReader(`{"token":"WRONG"}`))
		req.RemoteAddr = attackerIP
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: got %d, want 401", i, rec.Code)
		}
	}

	// Threshold attempt triggers 429 + Retry-After header.
	reqBlock := httptest.NewRequest(http.MethodPost, "http://192.168.1.50:3333/api/auth/verify", strings.NewReader(`{"token":"WRONG"}`))
	reqBlock.RemoteAddr = attackerIP
	recBlock := httptest.NewRecorder()
	handler.ServeHTTP(recBlock, reqBlock)
	if recBlock.Code != http.StatusTooManyRequests {
		t.Fatalf("threshold attempt: got %d, want 429 (body=%s)", recBlock.Code, recBlock.Body.String())
	}
	if ra := recBlock.Header().Get("Retry-After"); ra == "" {
		t.Fatalf("expected Retry-After header on 429 response")
	}

	// Blocked IP is also blocked on protected LAN routes even if sending valid token during backoff.
	reqProtectedBlocked := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/workspaces", nil)
	reqProtectedBlocked.RemoteAddr = attackerIP
	reqProtectedBlocked.Header.Set("Authorization", "Bearer "+secret)
	recProtectedBlocked := httptest.NewRecorder()
	handler.ServeHTTP(recProtectedBlocked, reqProtectedBlocked)
	if recProtectedBlocked.Code != http.StatusTooManyRequests {
		t.Fatalf("blocked IP on protected route: got %d, want 429", recProtectedBlocked.Code)
	}

	// 2. Different LAN IP is isolated and resets failure counter on successful auth.
	otherIP := "192.168.50.88:52000"
	for i := 1; i < defaultAuthMaxFailures; i++ {
		req := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/workspaces", nil)
		req.RemoteAddr = otherIP
		req.Header.Set("Authorization", "Bearer BADTOKEN")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("otherIP fail %d: got %d, want 401", i, rec.Code)
		}
	}

	// Valid auth resets failure count.
	reqOK := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/workspaces", nil)
	reqOK.RemoteAddr = otherIP
	reqOK.Header.Set("Authorization", "Bearer "+secret)
	recOK := httptest.NewRecorder()
	handler.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("otherIP valid auth before threshold: got %d, want 200", recOK.Code)
	}

	// Next single failure should be 401 (not 429) because the counter was reset.
	reqAfterReset := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/workspaces", nil)
	reqAfterReset.RemoteAddr = otherIP
	reqAfterReset.Header.Set("Authorization", "Bearer BADAGAIN")
	recAfterReset := httptest.NewRecorder()
	handler.ServeHTTP(recAfterReset, reqAfterReset)
	if recAfterReset.Code != http.StatusUnauthorized {
		t.Fatalf("otherIP first failure after reset: got %d, want 401", recAfterReset.Code)
	}

	// 3. Verify stale-entry cleanup prevents unbounded growth.
	now := time.Now()
	lim := newAuthRateLimiter()
	lim.nowFn = func() time.Time { return now }
	for i := 0; i < 80; i++ {
		lim.recordFailure("10.0.0." + strconv.Itoa(i))
	}
	now = now.Add(defaultAuthEntryTTL + time.Minute)
	// Trigger cleanup pass
	for i := 0; i < defaultAuthCleanupEvery; i++ {
		lim.check("10.1.0.1")
	}
	lim.mu.Lock()
	remaining := len(lim.entries)
	lim.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected stale rate-limiter entries to be evicted, %d remaining", remaining)
	}
}

func TestSecurityMaxBytesReaderLimit(t *testing.T) {
	env := newIntegrationEnv(t, "MAXBYTES")

	// 1. Known Content-Length exceeding 10 MiB returns 413 Request Entity Too Large.
	oversized := bytes.Repeat([]byte("a"), maxAPIBodyBytes+1024)
	req, err := http.NewRequest(http.MethodPost, env.ts.URL+"/api/workspaces", bytes.NewReader(oversized))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := env.client.Do(req)
	if err != nil {
		t.Fatalf("do oversized request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("oversized request with Content-Length: got %d, want 413 (body=%s)", resp.StatusCode, string(body))
	}

	// 2. Chunked request (unknown Content-Length) exceeding 10 MiB is rejected by MaxBytesReader.
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write([]byte(`{"name":"`))
		chunk := bytes.Repeat([]byte("x"), 64*1024)
		for written := 0; written < maxAPIBodyBytes+256*1024; written += len(chunk) {
			if _, err := pw.Write(chunk); err != nil {
				_ = pw.Close()
				return
			}
		}
		_, _ = pw.Write([]byte(`","path":"/tmp"}`))
		_ = pw.Close()
	}()
	chunkedReq, err := http.NewRequest(http.MethodPost, env.ts.URL+"/api/workspaces", pr)
	if err != nil {
		t.Fatalf("new chunked request: %v", err)
	}
	chunkedReq.ContentLength = -1
	chunkedReq.Header.Set("Content-Type", "application/json")
	chunkedResp, err := env.client.Do(chunkedReq)
	if err != nil {
		// Server closing connection due to MaxBytesReader overflow is also a valid rejection.
		return
	}
	defer chunkedResp.Body.Close()
	if chunkedResp.StatusCode < 400 {
		t.Fatalf("chunked oversized request should be rejected (>=400), got %d", chunkedResp.StatusCode)
	}
}

func TestSecurityGitPullPushContractAndUnknownLayer404(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	assertContract := func(t *testing.T, withForge bool) {
		t.Helper()
		bareDir, repoDir := setupGitClientBareAndWorkingRepo(t)
		env := newIntegrationEnv(t, "GITTOK01")
		if withForge {
			attachTestForgeService(t, env)
		}

		ws, err := env.store.AddWorkspace("ContractWS", repoDir, "Core", "")
		if err != nil {
			t.Fatalf("AddWorkspace: %v", err)
		}

		// 1. Unknown layerId in body -> 404 Not Found
		env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/pull", map[string]any{
			"layerId": "does-not-exist",
		}, http.StatusNotFound)
		env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/push", map[string]any{
			"layerId": "does-not-exist",
		}, http.StatusNotFound)
		// Unknown layerId in query -> 404 Not Found
		env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/pull?layerId=missing-layer", nil, http.StatusNotFound)
		// Unknown layerId on git client endpoint -> 404 Not Found
		env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/status?layerId=missing-layer", nil, http.StatusNotFound)

		// 2. Pull returns consistent JSON contract (both GitSyncResult and ActionResult fields)
		pullRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/pull", map[string]any{
			"layerId": "root",
		}, http.StatusOK)
		var pullMap map[string]any
		if err := json.Unmarshal(pullRaw, &pullMap); err != nil {
			t.Fatalf("unmarshal pull response: %v", err)
		}
		if okVal, _ := pullMap["ok"].(bool); !okVal {
			t.Fatalf("withForge=%v pull: expected ok=true, got %+v", withForge, pullMap)
		}
		if succVal, _ := pullMap["success"].(bool); !succVal {
			t.Fatalf("withForge=%v pull: expected success=true, got %+v", withForge, pullMap)
		}
		if pullMap["operation"] != "pull" || pullMap["action"] != "pull" {
			t.Fatalf("withForge=%v pull: expected operation=pull & action=pull, got %+v", withForge, pullMap)
		}
		if branch, _ := pullMap["branch"].(string); branch != "main" {
			t.Fatalf("withForge=%v pull: expected branch=main, got %+v", withForge, pullMap)
		}

		// 3. Make a commit and push -> consistent JSON contract
		writeTestFile(t, repoDir, "contract.txt", "verified\n")
		runGitCmd(t, repoDir, "add", "contract.txt")
		runGitCmd(t, repoDir, "commit", "-m", "test: contract check")

		pushRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/push", map[string]any{}, http.StatusOK)
		syncRes := decodeJSON[gitforge.GitSyncResult](t, pushRaw)
		actionRes := decodeJSON[gitops.ActionResult](t, pushRaw)
		if !syncRes.OK || syncRes.Operation != "push" || syncRes.Branch != "main" {
			t.Fatalf("withForge=%v push GitSyncResult mismatch: %+v", withForge, syncRes)
		}
		if !actionRes.Success || actionRes.Action != "push" {
			t.Fatalf("withForge=%v push ActionResult mismatch: %+v", withForge, actionRes)
		}
		if got := runGitOutput(t, bareDir, "log", "-n", "1", "--pretty=%s", "main"); got != "test: contract check" {
			t.Fatalf("withForge=%v expected pushed commit on bare remote, got %q", withForge, got)
		}

		// 4. Commit+push via git client also works consistently without Forge
		if !withForge {
			writeTestFile(t, repoDir, "noforge.txt", "no forge push\n")
			commitResp := decodeJSON[struct {
				Commit     gitops.CommitResult     `json:"commit"`
				PushResult *gitforge.GitSyncResult `json:"pushResult"`
			}](t, env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/commit", map[string]any{
				"message":  "test: commit push without forge",
				"stageAll": true,
				"push":     true,
			}, http.StatusOK))
			if !commitResp.Commit.OK || commitResp.PushResult == nil || !commitResp.PushResult.OK {
				t.Fatalf("expected commit+push without forge to succeed, got %+v", commitResp)
			}
		}
	}

	t.Run("without_forge", func(t *testing.T) { assertContract(t, false) })
	t.Run("with_forge", func(t *testing.T) { assertContract(t, true) })
}

func TestSecurityFSBrowseBlocksProtectedDirectories(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)

	opsDir := filepath.Join(fakeHome, ".zenit-ops")
	sshDir := filepath.Join(fakeHome, ".ssh")
	sshSubDir := filepath.Join(sshDir, "keys")
	safeDir := filepath.Join(fakeHome, "projects", "demo")
	gitDir := filepath.Join(safeDir, ".git")
	for _, d := range []string{opsDir, sshSubDir, gitDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	// Symlink inside projects pointing to ~/.ssh must also be rejected and hidden.
	sshLink := filepath.Join(fakeHome, "projects", "sneaky-ssh")
	if err := os.Symlink(sshDir, sshLink); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	env := newIntegrationEnv(t, "FSBROWSE")

	blockedPaths := []string{
		"~/.zenit-ops",
		"~/.ssh",
		opsDir,
		sshDir,
		sshSubDir,
		gitDir,
		sshLink,
		env.dataDir,
	}

	for _, p := range blockedPaths {
		t.Run("block_"+p, func(t *testing.T) {
			env.doJSON(t, http.MethodGet, "/api/fs/browse?path="+url.QueryEscape(p), nil, http.StatusForbidden)
		})
	}

	// Browsing projects directory succeeds and omits sneaky-ssh symlink.
	raw := env.doJSON(t, http.MethodGet, "/api/fs/browse?path="+url.QueryEscape(filepath.Join(fakeHome, "projects")), nil, http.StatusOK)
	resp := decodeJSON[struct {
		Directories []DirEntry `json:"directories"`
	}](t, raw)
	foundDemo := false
	for _, d := range resp.Directories {
		if d.Name == "demo" {
			foundDemo = true
		}
		if d.Name == "sneaky-ssh" {
			t.Fatalf("expected symlink to ~/.ssh to be omitted from directory listing, got %+v", resp.Directories)
		}
	}
	if !foundDemo {
		t.Fatalf("expected safe directory 'demo' to be listed, got %+v", resp.Directories)
	}

	// Git init into ~/.ssh or ~/.zenit-ops is also rejected with 403.
	env.doJSON(t, http.MethodPost, "/api/git/init", map[string]any{
		"parentDir":  sshDir,
		"folderName": "evil-repo",
	}, http.StatusForbidden)
	env.doJSON(t, http.MethodPost, "/api/git/init", map[string]any{
		"parentDir":  opsDir,
		"folderName": "evil-repo",
	}, http.StatusForbidden)
}

func TestSecurityV13SSRFParameterValidation(t *testing.T) {
	env := newIntegrationEnv(t, "SSRFTOK1")
	wsDir := t.TempDir()
	ws, err := env.store.AddWorkspace("SSRFWS", wsDir, "Security", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	tsURL, err := url.Parse(env.ts.URL)
	if err != nil {
		t.Fatalf("parse ts URL: %v", err)
	}
	tsPort := tsURL.Port()

	blockedURLs := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://169.254.170.2/v2/credentials",
		"http://[fe80::1]/",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://[fd00:ec2::254%25eth0]/latest/meta-data/",
		"http://[64:ff9b::169.254.169.254]/latest/meta-data/",
		"http://[::ffff:169.254.169.254]/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://0.0.0.0:3333/api/system/info",
		"http://2852039166/latest/meta-data/",
		"http://0xa9fea9fe/latest/meta-data/",
		"file:///etc/passwd",
		"gopher://127.0.0.1:6379/_INFO",
		env.ts.URL + "/api/system/info",
		"http://localhost:" + tsPort + "/api/system/info",
		"http://[::1]:" + tsPort + "/api/system/info",
		"http://127.0.0.1:3333/api/system/info",
	}

	for _, target := range blockedURLs {
		t.Run("api_studio_blocks_"+target, func(t *testing.T) {
			env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/api-studio/execute", map[string]any{
				"method": "GET",
				"url":    target,
			}, http.StatusBadRequest)
		})

		t.Run("browser_audit_blocks_"+target, func(t *testing.T) {
			env.doJSON(t, http.MethodPost, "/api/browser/audit", map[string]any{
				"url": target,
			}, http.StatusBadRequest)
		})

		t.Run("browser_navigate_blocks_"+target, func(t *testing.T) {
			env.doJSON(t, http.MethodPost, "/api/browser/navigate", map[string]any{
				"url": target,
			}, http.StatusBadRequest)
		})
	}

	// Verify a legitimate local dev server on another port is still allowed.
	devSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer devSrv.Close()

	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/api-studio/execute", map[string]any{
		"method": "GET",
		"url":    devSrv.URL + "/health",
	}, http.StatusOK)

	// Verify layer path resolution helper rejects unknown layers cleanly on workspaces with layers.
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Path: "."},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/pull", map[string]any{
		"layerId": "unknown-layer",
	}, http.StatusNotFound)
}

func TestSecurityAuthStatusRateLimitBehavior(t *testing.T) {
	const secret = "STAT9999"
	env := newIntegrationEnv(t, secret)
	handler := env.srv.Handler()

	// Empty token MUST never penalize or lock out a LAN user (e.g., refreshing login page).
	cleanIP := "192.168.60.10:50000"
	for i := 0; i < 10; i++ {
		req := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/auth/status", nil)
		req.RemoteAddr = cleanIP
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("empty token request %d: got %d, want 200 (body=%s)", i+1, rec.Code, rec.Body.String())
		}
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode status: %v", err)
		}
		if payload["authenticated"] != false || payload["tokenRequired"] != true {
			t.Fatalf("unexpected empty-token payload: %+v", payload)
		}
	}

	// Invalid tokens MUST trigger rate limiting (429) at threshold.
	bruteIP := "192.168.60.20:50001"
	for i := 1; i < defaultAuthMaxFailures; i++ {
		req := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/auth/status", nil)
		req.RemoteAddr = bruteIP
		req.Header.Set("X-Zenit-Token", "WRONG000")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("invalid token attempt %d: got %d, want 200", i, rec.Code)
		}
	}
	reqBlock := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/auth/status", nil)
	reqBlock.RemoteAddr = bruteIP
	reqBlock.Header.Set("X-Zenit-Token", "WRONG000")
	recBlock := httptest.NewRecorder()
	handler.ServeHTTP(recBlock, reqBlock)
	if recBlock.Code != http.StatusTooManyRequests {
		t.Fatalf("threshold invalid token attempt on /api/auth/status: got %d, want 429", recBlock.Code)
	}
	if recBlock.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429 response")
	}

	// Valid token resets counter before threshold.
	resetIP := "192.168.60.30:50002"
	for i := 1; i < defaultAuthMaxFailures; i++ {
		req := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/auth/status", nil)
		req.RemoteAddr = resetIP
		req.Header.Set("Authorization", "Bearer BAD"+strconv.Itoa(i))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("resetIP fail %d: got %d, want 200", i, rec.Code)
		}
	}
	reqValid := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/auth/status", nil)
	reqValid.RemoteAddr = resetIP
	reqValid.Header.Set("Authorization", "Bearer "+secret)
	recValid := httptest.NewRecorder()
	handler.ServeHTTP(recValid, reqValid)
	if recValid.Code != http.StatusOK {
		t.Fatalf("resetIP valid: got %d, want 200", recValid.Code)
	}
	reqNextFail := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:3333/api/auth/status", nil)
	reqNextFail.RemoteAddr = resetIP
	reqNextFail.Header.Set("Authorization", "Bearer BADAFTER")
	recNextFail := httptest.NewRecorder()
	handler.ServeHTTP(recNextFail, reqNextFail)
	if recNextFail.Code != http.StatusOK {
		t.Fatalf("expected failure counter reset after valid token, got %d", recNextFail.Code)
	}
}

func TestSecurityStreamTicketEndpointSingleUseWSAndSSE(t *testing.T) {
	const secret = "STKT1234"
	env := newIntegrationEnv(t, secret)
	handler := env.srv.Handler()

	// Unauthenticated LAN request cannot mint a ticket
	unauthReq := httptest.NewRequest(http.MethodPost, "http://192.168.1.50:3333/api/auth/stream-ticket", nil)
	unauthReq.RemoteAddr = "192.168.70.1:12345"
	unauthRec := httptest.NewRecorder()
	handler.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated ticket request: got %d, want 401", unauthRec.Code)
	}

	issueTicket := func(t *testing.T) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "http://192.168.1.50:3333/api/auth/stream-ticket", nil)
		req.RemoteAddr = "192.168.70.1:12346"
		req.Header.Set("Authorization", "Bearer "+secret)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("issue ticket: got %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		var resp struct {
			Ticket       string `json:"ticket"`
			ExpiresInSec int    `json:"expiresInSec"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode ticket response: %v", err)
		}
		if resp.Ticket == "" || resp.ExpiresInSec != 30 {
			t.Fatalf("unexpected ticket response: %+v", resp)
		}
		return resp.Ticket
	}

	// SSE accepts ticket once (via X-Forwarded-For so IsLocalRequest is false) and rejects replay.
	sseTicket := issueTicket(t)
	ctx, cancel := context.WithCancel(context.Background())
	sseReq, err := http.NewRequestWithContext(ctx, http.MethodGet, env.ts.URL+"/api/events/stream?ticket="+url.QueryEscape(sseTicket), nil)
	if err != nil {
		t.Fatalf("new sse req: %v", err)
	}
	sseReq.Header.Set("X-Forwarded-For", "192.168.70.99")
	sseResp, err := env.client.Do(sseReq)
	if err != nil {
		cancel()
		t.Fatalf("sse request: %v", err)
	}
	if sseResp.StatusCode != http.StatusOK {
		_ = sseResp.Body.Close()
		cancel()
		t.Fatalf("sse with valid ticket: got %d, want 200", sseResp.StatusCode)
	}
	if cc := sseResp.Header.Get("Cache-Control"); cc != "no-cache" {
		_ = sseResp.Body.Close()
		cancel()
		t.Fatalf("SSE Cache-Control = %q, want no-cache", cc)
	}
	_ = sseResp.Body.Close()
	cancel()

	// Replay on SSE fails with 401.
	sseReplayReq, _ := http.NewRequest(http.MethodGet, env.ts.URL+"/api/events/stream?ticket="+url.QueryEscape(sseTicket), nil)
	sseReplayReq.Header.Set("X-Forwarded-For", "192.168.70.99")
	sseReplayResp, err := env.client.Do(sseReplayReq)
	if err != nil {
		t.Fatalf("sse replay request: %v", err)
	}
	_ = sseReplayResp.Body.Close()
	if sseReplayResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("sse ticket replay: got %d, want 401", sseReplayResp.StatusCode)
	}

	// WS accepts ticket once and rejects replay with 401.
	wsTicket := issueTicket(t)
	wsURL := "ws" + strings.TrimPrefix(env.ts.URL, "http") + "/api/events/ws?ticket=" + url.QueryEscape(wsTicket)
	hdr := http.Header{}
	hdr.Set("X-Forwarded-For", "192.168.70.99")
	conn, wsResp, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if err != nil {
		t.Fatalf("ws with valid ticket failed: err=%v resp=%v", err, wsResp)
	}
	_ = conn.Close()

	connReplay, wsReplayResp, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if err == nil {
		_ = connReplay.Close()
		t.Fatal("expected replayed WS ticket to fail")
	}
	if wsReplayResp == nil || wsReplayResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("ws ticket replay: got resp=%v err=%v, want 401", wsReplayResp, err)
	}
}

func TestSecurityHeadersAndSSECacheControl(t *testing.T) {
	env := newIntegrationEnv(t, "HDRTOK11")
	handler := env.srv.Handler()

	// 1. Plain HTTP API response sets hardening headers and Cache-Control: no-store, NO HSTS.
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3333/api/health", nil)
	req.RemoteAddr = "127.0.0.1:45000"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("health: got %d, want 200", rec.Code)
	}
	wantHeaders := map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "SAMEORIGIN",
		"Referrer-Policy":        "no-referrer",
		"Permissions-Policy":     "camera=(), microphone=(), geolocation=(), payment=()",
		"Cache-Control":          "no-store",
	}
	for k, want := range wantHeaders {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("header %s = %q, want %q", k, got, want)
		}
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "object-src 'none'") {
		t.Errorf("unexpected CSP header: %q", csp)
	}
	if hsts := rec.Header().Get("Strict-Transport-Security"); hsts != "" {
		t.Errorf("plain HTTP must not emit HSTS, got %q", hsts)
	}

	// 2. Trusted reverse proxy with X-Forwarded-Proto: https DOES emit HSTS.
	tlsProxyReq := httptest.NewRequest(http.MethodGet, "http://ops.example/api/health", nil)
	tlsProxyReq.RemoteAddr = "127.0.0.1:45001"
	tlsProxyReq.Header.Set("X-Forwarded-Proto", "https")
	tlsProxyRec := httptest.NewRecorder()
	handler.ServeHTTP(tlsProxyRec, tlsProxyReq)
	if got := tlsProxyRec.Header().Get("Strict-Transport-Security"); got != "max-age=31536000; includeSubDomains" {
		t.Errorf("trusted HTTPS proxy HSTS = %q, want max-age=31536000; includeSubDomains", got)
	}

	// 3. SSE endpoint preserves Cache-Control: no-cache.
	ctx, cancel := context.WithCancel(context.Background())
	sseReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, env.ts.URL+"/api/events/stream", nil)
	sseResp, err := env.client.Do(sseReq)
	if err != nil {
		cancel()
		t.Fatalf("sse request: %v", err)
	}
	defer func() {
		_ = sseResp.Body.Close()
		cancel()
	}()
	if got := sseResp.Header.Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("SSE Cache-Control = %q, want no-cache", got)
	}
}

func TestSecurityEventsWSLastEventIDReplay(t *testing.T) {
	env := newIntegrationEnv(t, "WSREPLAY")
	ev1 := env.srv.deps.Bus.Publish(bus.Event{WorkspaceID: "ws-replay", Type: bus.EventTask, Message: "first"})
	ev2 := env.srv.deps.Bus.Publish(bus.Event{WorkspaceID: "ws-replay", Type: bus.EventTask, Message: "second"})
	ev3 := env.srv.deps.Bus.Publish(bus.Event{WorkspaceID: "ws-replay", Type: bus.EventTask, Message: "third"})

	wsURL := "ws" + strings.TrimPrefix(env.ts.URL, "http") + "/api/events/ws?workspaceId=ws-replay&lastEventId=" + url.QueryEscape(ev1.ID)
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	defer conn.Close()

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var got []bus.Event
	for len(got) < 2 {
		var ev bus.Event
		if err := conn.ReadJSON(&ev); err != nil {
			t.Fatalf("read replayed event %d: %v", len(got), err)
		}
		got = append(got, ev)
	}
	if got[0].ID != ev2.ID || got[1].ID != ev3.ID {
		t.Fatalf("replayed event IDs = [%s, %s], want [%s, %s]", got[0].ID, got[1].ID, ev2.ID, ev3.ID)
	}

	// Verify live event arrives after replay without duplicates.
	ev4 := env.srv.deps.Bus.Publish(bus.Event{WorkspaceID: "ws-replay", Type: bus.EventTask, Message: "fourth"})
	var live bus.Event
	if err := conn.ReadJSON(&live); err != nil {
		t.Fatalf("read live event: %v", err)
	}
	if live.ID != ev4.ID {
		t.Fatalf("live event ID = %s, want %s", live.ID, ev4.ID)
	}
}

func TestSecurityPanicRecoveryNoLeakAndPostHeaderSafe(t *testing.T) {
	env := newIntegrationEnv(t, "PANICTOK")
	const secretPanic = "TOP-SECRET-DB-PASSWORD-PANIC"

	// 1. Panic before writing headers returns 500 JSON without leaking panic details.
	env.srv.mux.HandleFunc("GET /api/test-panic-before", func(w http.ResponseWriter, r *http.Request) {
		panic(secretPanic)
	})
	// 2. Panic after headers/body were written does NOT overwrite status or append error JSON.
	env.srv.mux.HandleFunc("GET /api/test-panic-after", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("partial-ok"))
		panic(secretPanic)
	})

	handler := env.srv.Handler()

	req1 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3333/api/test-panic-before", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusInternalServerError {
		t.Fatalf("panic-before status = %d, want 500", rec1.Code)
	}
	if strings.Contains(rec1.Body.String(), secretPanic) {
		t.Fatalf("panic recovery leaked raw panic value: %s", rec1.Body.String())
	}

	req2 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3333/api/test-panic-after", nil)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusPartialContent {
		t.Fatalf("panic-after status = %d, want 206", rec2.Code)
	}
	if rec2.Body.String() != "partial-ok" {
		t.Fatalf("panic-after corrupted body: got %q, want %q", rec2.Body.String(), "partial-ok")
	}
}
