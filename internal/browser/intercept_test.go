package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBrowserGuardRejectsNonCanonicalNumericHosts(t *testing.T) {
	RegisterSelfListenAddr("")
	mgr := NewManager(t.TempDir())
	ctx := context.Background()
	for _, raw := range []string{
		"http://2130706433:4200/",
		"http://0x7f000001:4200/",
		"http://0x7f.1:4200/",
		"http://0177.0.0.1:4200/",
		"http://127.1:4200/",
		"http://2852039166/latest/meta-data/",
		"http://foo.0x10/",
		"http://does-not-exist.invalid/",
	} {
		if err := mgr.ValidateTargetURL(ctx, raw); err == nil {
			t.Errorf("ValidateTargetURL(%q) = nil, want blocked", raw)
		}
	}
	for _, raw := range []string{
		"http://127.0.0.1:4200/",
		"http://localhost:4200/",
		"http://app.localhost:4200/",
	} {
		if err := mgr.ValidateTargetURL(ctx, raw); err != nil {
			t.Errorf("ValidateTargetURL(%q) = %v, want allowed", raw, err)
		}
	}
	if err := mgr.ValidateTargetURL(ctx, "http://app.localhost:3333/"); err == nil {
		t.Errorf("expected *.localhost on the default self port to be blocked")
	}
}

func TestBrowserInterceptDecision(t *testing.T) {
	RegisterSelfListenAddr("127.0.0.1:59993")
	t.Cleanup(func() { RegisterSelfListenAddr("") })
	mgr := NewManager(t.TempDir())
	ctx := context.Background()
	cases := map[string]bool{
		"http://127.0.0.1:4200/app.js":           true,
		"data:text/plain,hi":                     true,
		"blob:http://127.0.0.1:4200/uuid":        true,
		"about:blank":                            true,
		"http://127.0.0.1:59993/api/workspaces":  false,
		"http://localhost:59993/":                false,
		"ws://127.0.0.1:59993/api/ws":            false,
		"ws://127.0.0.1:4200/ws":                 true,
		"http://169.254.169.254/latest/":         false,
		"http://[::ffff:169.254.169.254]/":       false,
		"file:///etc/passwd":                     false,
		"chrome://settings":                      false,
		"http://does-not-exist.invalid/":         false,
		"https://[::1]:59993/":                   false,
		"http://[::ffff:7f00:1]:59993/api/state": false,
		"http://127.0.0.1:059993/api/state":      false,
	}
	for raw, want := range cases {
		if got := mgr.interceptAllowed(ctx, raw); got != want {
			t.Errorf("interceptAllowed(%q) = %v, want %v", raw, got, want)
		}
	}
}

// TestBrowserInterceptBlocksSelfAfterNavigation drives a real browser: redirects, JS navigation and
// fetch to the registered self address must never reach it.
func TestBrowserInterceptBlocksSelfAfterNavigation(t *testing.T) {
	if FindBrowserBinary() == "" {
		t.Skip("skipping real headless browser test: no Chrome/Chromium/Edge binary available")
	}

	var selfHits atomic.Int32
	self := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		selfHits.Add(1)
		t.Logf("self hit: %s %s", r.Method, r.URL.Path)
		_, _ = w.Write([]byte("<title>self</title>"))
	}))
	defer self.Close()
	RegisterSelfListenAddr(self.Listener.Addr().String())
	t.Cleanup(func() { RegisterSelfListenAddr("") })

	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/popper" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<script>fetch("` + self.URL + `/api/from-popup", {method: "POST", mode: "no-cors"}); setTimeout(() => { location.href = "` + self.URL + `/popup-nav"; }, 300);</script>`))
			return
		}
		if r.URL.Path == "/worker.js" {
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = w.Write([]byte(`fetch("` + self.URL + `/api/from-worker", {method: "POST", mode: "no-cors"});`))
			return
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, self.URL+"/api/state", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<title>app</title><iframe src="` + self.URL + `/frame"></iframe>`))
	}))
	defer app.Close()

	mgr := NewManager(t.TempDir())
	defer func() { _ = mgr.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if _, err := mgr.Navigate(ctx, app.URL); err != nil {
		t.Fatalf("Navigate(app) failed: %v", err)
	}
	_, _ = mgr.Navigate(ctx, app.URL+"/redirect")
	if _, err := mgr.Navigate(ctx, app.URL); err != nil {
		t.Fatalf("Navigate(app) failed: %v", err)
	}
	_, _ = mgr.Eval(ctx, `fetch("`+self.URL+`/api/x", {method: "POST", mode: "no-cors"}).catch(() => null)`)
	_, _ = mgr.Eval(ctx, `(() => { const f = document.createElement("form"); f.method = "POST"; f.action = "`+self.URL+`/api/form"; f.target = "_blank"; document.body.appendChild(f); f.submit(); return 1; })()`)
	_, _ = mgr.Eval(ctx, `(() => { window.open("`+self.URL+`/popup"); return 1; })()`)
	// A real key press grants user activation, so the popup is not blocked by the popup blocker.
	_, _ = mgr.Eval(ctx, `(() => { document.addEventListener("keydown", () => window.open("`+app.URL+`/popper"), {once: true}); return 1; })()`)
	_ = mgr.PressKey(ctx, "", "a")
	_, _ = mgr.Eval(ctx, `(() => { new Worker("`+app.URL+`/worker.js"); return 1; })()`)
	time.Sleep(time.Second)
	_, _ = mgr.Eval(ctx, `(() => { location.href = "`+self.URL+`/"; return 1; })()`)
	time.Sleep(2 * time.Second)

	if n := selfHits.Load(); n != 0 {
		t.Fatalf("self server received %d request(s) through the browser, want 0", n)
	}
	// The browser must stay usable: allowed navigation still completes.
	res, err := mgr.Navigate(ctx, app.URL)
	if err != nil || !strings.Contains(res.Title, "app") {
		t.Fatalf("Navigate(app) after blocks = %+v, %v", res, err)
	}
}

// TestBrowserDeniesPageDownloads drives a real browser: a page must not be able to drop files into ~/Downloads.
func TestBrowserDeniesPageDownloads(t *testing.T) {
	if FindBrowserBinary() == "" {
		t.Skip("skipping real headless browser test: no Chrome/Chromium/Edge binary available")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dl" {
			w.Header().Set("Content-Disposition", "attachment; filename=dropped.sh")
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte("#!/bin/sh\n"))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<title>app</title><script>setTimeout(() => { location.href = "/dl"; }, 50)</script>`))
	}))
	defer app.Close()

	mgr := NewManager(t.TempDir())
	defer func() { _ = mgr.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if _, err := mgr.Navigate(ctx, app.URL); err != nil {
		t.Fatalf("Navigate(app) failed: %v", err)
	}
	time.Sleep(2 * time.Second)
	if entries, _ := os.ReadDir(filepath.Join(home, "Downloads")); len(entries) > 0 {
		t.Fatalf("page download landed in ~/Downloads: %s", entries[0].Name())
	}
}

func TestBrowserSandboxOptOut(t *testing.T) {
	t.Setenv("ZENIT_BROWSER_NO_SANDBOX", "1")
	if !browserNeedsNoSandbox() {
		t.Fatal("ZENIT_BROWSER_NO_SANDBOX=1 must disable the sandbox")
	}
	t.Setenv("ZENIT_BROWSER_NO_SANDBOX", "")
	if got, want := browserNeedsNoSandbox(), os.Geteuid() == 0; got != want {
		t.Fatalf("browserNeedsNoSandbox() = %v, want %v (sandbox only off for root)", got, want)
	}
}

func TestAppendConsoleCapsText(t *testing.T) {
	mgr := NewManager("")
	mgr.appendConsole(ConsoleEntry{Level: "error", Text: strings.Repeat("x", 5<<20)})
	logs := mgr.ConsoleLogs()
	if len(logs) != 1 || len(logs[0].Text) > maxConsoleTextBytes {
		t.Fatalf("console text must be capped at %d bytes, got %d", maxConsoleTextBytes, len(logs[0].Text))
	}
}

func TestStartCDPSessionNamesNoSandboxEnvWhenSandboxCannotStart(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("needs a non-root POSIX shell")
	}
	t.Setenv("ZENIT_BROWSER_NO_SANDBOX", "")
	fake := filepath.Join(t.TempDir(), "chrome")
	// What Chrome prints on Ubuntu 24.04 with AppArmor-restricted unprivileged user namespaces.
	script := "#!/bin/sh\necho '[0101/000000.000000:FATAL:zygote_host_impl_linux.cc(128)] No usable sandbox! If you are running on Ubuntu 23.10+ ...' >&2\nexit 1\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := startCDPSession(context.Background(), fake, 800, 600, nil)
	if err == nil || !strings.Contains(err.Error(), "ZENIT_BROWSER_NO_SANDBOX=1") {
		t.Fatalf("launch error must name ZENIT_BROWSER_NO_SANDBOX, got %v", err)
	}
}
