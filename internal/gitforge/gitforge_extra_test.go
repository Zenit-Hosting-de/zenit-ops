package gitforge

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

type failingReader struct {
	err error
}

func (f failingReader) Read([]byte) (int, error) {
	return 0, f.err
}

type staticRoundTripper struct {
	fn func(*http.Request) (*http.Response, error)
}

func (s staticRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return s.fn(req)
}

func TestParseRemoteURL_ExtraEdgeCases(t *testing.T) {
	tests := []struct {
		name          string
		raw           string
		wantHost      string
		wantScheme    string
		wantBaseURL   string
		wantProvider  ProviderType
		wantOwner     string
		wantRepo      string
		wantFullPath  string
		wantRawURL    string
		wantNoSubstrs []string
	}{
		{
			name:         "git scheme public github",
			raw:          "git://github.com/acme/widget.git",
			wantHost:     "github.com",
			wantScheme:   "git",
			wantBaseURL:  "https://github.com",
			wantProvider: ProviderGitHub,
			wantOwner:    "acme",
			wantRepo:     "widget",
			wantFullPath: "acme/widget",
			wantRawURL:   "git://github.com/acme/widget.git",
		},
		{
			name:          "git scheme custom port with password stripped",
			raw:           "git://bot:supersecret@git.internal.local:9418/team/app.git",
			wantHost:      "git.internal.local",
			wantScheme:    "git",
			wantBaseURL:   "https://git.internal.local",
			wantProvider:  "",
			wantOwner:     "team",
			wantRepo:      "app",
			wantFullPath:  "team/app",
			wantRawURL:    "git://bot@git.internal.local:9418/team/app.git",
			wantNoSubstrs: []string{"supersecret"},
		},
		{
			name:          "ssh scheme strips password keeps user",
			raw:           "ssh://deploy:s3cr3t@gitlab.internal.local:2222/grp/sub/svc.git",
			wantHost:      "gitlab.internal.local",
			wantScheme:    "ssh",
			wantBaseURL:   "https://gitlab.internal.local",
			wantProvider:  ProviderGitLab,
			wantOwner:     "grp/sub",
			wantRepo:      "svc",
			wantFullPath:  "grp/sub/svc",
			wantRawURL:    "ssh://deploy@gitlab.internal.local:2222/grp/sub/svc.git",
			wantNoSubstrs: []string{"s3cr3t"},
		},
		{
			name:         "https strips default 443 port",
			raw:          "https://github.com:443/acme/repo.GIT/",
			wantHost:     "github.com",
			wantScheme:   "https",
			wantBaseURL:  "https://github.com",
			wantProvider: ProviderGitHub,
			wantOwner:    "acme",
			wantRepo:     "repo",
			wantFullPath: "acme/repo",
		},
		{
			name:         "http strips default 80 port",
			raw:          "http://git.local:80/org/service.git",
			wantHost:     "git.local",
			wantScheme:   "http",
			wantBaseURL:  "http://git.local",
			wantProvider: "",
			wantOwner:    "org",
			wantRepo:     "service",
			wantFullPath: "org/service",
		},
		{
			name:         "https ipv6 with custom port",
			raw:          "https://[2001:db8::1]:8443/org/repo.git",
			wantHost:     "[2001:db8::1]:8443",
			wantScheme:   "https",
			wantBaseURL:  "https://[2001:db8::1]:8443",
			wantProvider: "",
			wantOwner:    "org",
			wantRepo:     "repo",
			wantFullPath: "org/repo",
		},
		{
			name:         "https ipv6 without custom port",
			raw:          "https://[2001:db8::1]/org/repo.git",
			wantHost:     "[2001:db8::1]",
			wantScheme:   "https",
			wantBaseURL:  "https://[2001:db8::1]",
			wantProvider: "",
			wantOwner:    "org",
			wantRepo:     "repo",
			wantFullPath: "org/repo",
		},
		{
			name:         "ssh ipv6 with custom port",
			raw:          "ssh://git@[2001:db8::2]:2222/org/repo.git",
			wantHost:     "2001:db8::2",
			wantScheme:   "ssh",
			wantBaseURL:  "https://[2001:db8::2]",
			wantProvider: "",
			wantOwner:    "org",
			wantRepo:     "repo",
			wantFullPath: "org/repo",
		},
		{
			name:         "gitlab cloud host does not strip gitlab subpath",
			raw:          "https://gitlab.com/gitlab/org/repo.git",
			wantHost:     "gitlab.com",
			wantScheme:   "https",
			wantBaseURL:  "https://gitlab.com",
			wantProvider: ProviderGitLab,
			wantOwner:    "gitlab/org",
			wantRepo:     "repo",
			wantFullPath: "gitlab/org/repo",
		},
		{
			name:         "self-hosted gitlab subpath with only two segments is not stripped",
			raw:          "https://git.company.local/gitlab/repo.git",
			wantHost:     "git.company.local",
			wantScheme:   "https",
			wantBaseURL:  "https://git.company.local",
			wantProvider: "",
			wantOwner:    "gitlab",
			wantRepo:     "repo",
			wantFullPath: "gitlab/repo",
		},
		{
			name:         "self-hosted non-gitlab subpath is not auto-stripped",
			raw:          "https://git.company.local/scm/org/repo.git",
			wantHost:     "git.company.local",
			wantScheme:   "https",
			wantBaseURL:  "https://git.company.local",
			wantProvider: "",
			wantOwner:    "scm/org",
			wantRepo:     "repo",
			wantFullPath: "scm/org/repo",
		},
		{
			name:         "scp ipv6 loopback",
			raw:          "git@[::1]:team/app.git",
			wantHost:     "::1",
			wantScheme:   "ssh",
			wantBaseURL:  "https://[::1]",
			wantProvider: "",
			wantOwner:    "team",
			wantRepo:     "app",
			wantFullPath: "team/app",
			wantRawURL:   "git@[::1]:team/app.git",
		},
		{
			name:         "scp ipv6 without user and subgroup",
			raw:          "[2001:db8::1]:grp/sub/app.git",
			wantHost:     "2001:db8::1",
			wantScheme:   "ssh",
			wantBaseURL:  "https://[2001:db8::1]",
			wantProvider: "",
			wantOwner:    "grp/sub",
			wantRepo:     "app",
			wantFullPath: "grp/sub/app",
			wantRawURL:   "[2001:db8::1]:grp/sub/app.git",
		},
		{
			name:         "scp brackets in path not host",
			raw:          "git@github.com:team/[app].git",
			wantHost:     "github.com",
			wantScheme:   "ssh",
			wantBaseURL:  "https://github.com",
			wantProvider: ProviderGitHub,
			wantOwner:    "team",
			wantRepo:     "[app]",
			wantFullPath: "team/[app]",
			wantRawURL:   "git@github.com:team/[app].git",
		},
		{
			name:         "self-hosted GITLAB subpath uppercase with extra slashes",
			raw:          "https://git.company.local/GITLAB//org//repo.GIT",
			wantHost:     "git.company.local",
			wantScheme:   "https",
			wantBaseURL:  "https://git.company.local/GITLAB",
			wantProvider: ProviderGitLab,
			wantOwner:    "org",
			wantRepo:     "repo",
			wantFullPath: "org/repo",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseRemoteURL(tc.raw)
			if err != nil {
				t.Fatalf("ParseRemoteURL(%q) unexpected error: %v", tc.raw, err)
			}
			if got.Host != tc.wantHost || got.Scheme != tc.wantScheme || got.BaseURL != tc.wantBaseURL ||
				got.ProviderGuess != tc.wantProvider || got.Owner != tc.wantOwner || got.Repo != tc.wantRepo || got.FullPath != tc.wantFullPath {
				t.Fatalf("ParseRemoteURL(%q) = %+v, want host=%q scheme=%q base=%q prov=%q owner=%q repo=%q full=%q",
					tc.raw, got, tc.wantHost, tc.wantScheme, tc.wantBaseURL, tc.wantProvider, tc.wantOwner, tc.wantRepo, tc.wantFullPath)
			}
			if tc.wantRawURL != "" && got.RawURL != tc.wantRawURL {
				t.Errorf("RawURL = %q, want %q", got.RawURL, tc.wantRawURL)
			}
			for _, bad := range tc.wantNoSubstrs {
				if strings.Contains(got.RawURL, bad) || strings.Contains(got.BaseURL, bad) {
					t.Errorf("parsed remote leaked %q: %+v", bad, got)
				}
			}
		})
	}

	invalid := []string{
		"://github.com/org/repo.git",
		"ftp://github.com/org/repo.git",
		"https://github.com/\x7f/repo.git",
		"git@:org/repo.git",
		"git@[]:team/app.git",
		"git@[::1:team/app.git",
		"git@[::1]extra:team/app.git",
		"git@[[::1]]:team/app.git",
		":org/repo.git",
		"foo/bar:org/repo.git",
		`foo\bar:org/repo.git`,
		"https://github.com/.git",
		"https://github.com/   /   ",
	}
	for _, raw := range invalid {
		if _, err := ParseRemoteURL(raw); err == nil {
			t.Errorf("ParseRemoteURL(%q) expected error, got nil", raw)
		}
	}
}

func TestRemoteHelpers_ApplyInstanceBasePathNormalizeResolveMaskAndHostKey(t *testing.T) {
	baseParsed := ParsedRemote{
		BaseURL:  "https://git.local",
		Owner:    "custom/sub/team",
		Repo:     "svc",
		FullPath: "custom/sub/team/svc",
	}

	// Empty instanceBaseURL or empty FullPath returns unchanged.
	if got := ApplyInstanceBasePath(baseParsed, "  "); got != baseParsed {
		t.Errorf("empty baseURL modified parsed: %+v", got)
	}
	if got := ApplyInstanceBasePath(ParsedRemote{BaseURL: "https://git.local"}, "https://git.local/scm"); got.FullPath != "" {
		t.Errorf("empty FullPath modified parsed: %+v", got)
	}
	// Invalid URL or empty base path returns unchanged.
	if got := ApplyInstanceBasePath(baseParsed, "://bad"); got != baseParsed {
		t.Errorf("invalid baseURL modified parsed: %+v", got)
	}
	if got := ApplyInstanceBasePath(baseParsed, "https://git.local/"); got != baseParsed {
		t.Errorf("root baseURL modified parsed: %+v", got)
	}
	// Non-matching prefix returns unchanged.
	if got := ApplyInstanceBasePath(baseParsed, "https://git.local/other"); got != baseParsed {
		t.Errorf("non-matching prefix modified parsed: %+v", got)
	}
	// Remainder with only one segment cannot split into owner/repo.
	shortParsed := ParsedRemote{BaseURL: "https://git.local", Owner: "scm", Repo: "onlyone", FullPath: "scm/onlyone"}
	if got := ApplyInstanceBasePath(shortParsed, "https://git.local/scm"); got != shortParsed {
		t.Errorf("short remainder modified parsed: %+v", got)
	}
	// Schemeless nested subpath matches case-insensitively and updates BaseURL + Owner + Repo + FullPath.
	gotSub := ApplyInstanceBasePath(baseParsed, "git.local/Custom/Sub")
	if gotSub.BaseURL != "https://git.local/Custom/Sub" || gotSub.Owner != "team" || gotSub.Repo != "svc" || gotSub.FullPath != "team/svc" {
		t.Errorf("unexpected ApplyInstanceBasePath nested result: %+v", gotSub)
	}

	// NormalizeBaseURL edge cases.
	if got := NormalizeBaseURL("unknown", ""); got != "" {
		t.Errorf("NormalizeBaseURL(unknown, empty) = %q, want empty", got)
	}
	if got := NormalizeBaseURL(ProviderGitLab, "ftp://Git.Local/sub///"); got != "https://git.local/sub" {
		t.Errorf("NormalizeBaseURL(ftp) = %q, want https://git.local/sub", got)
	}
	if got := NormalizeBaseURL(ProviderGitLab, "://invalid///"); got != "://invalid" {
		t.Errorf("NormalizeBaseURL(invalid) = %q, want ://invalid", got)
	}
	if got := NormalizeBaseURL(ProviderGitHub, "https://user:pass@GitHub.COM:443/"); got != "https://github.com" {
		t.Errorf("NormalizeBaseURL(userinfo+443) = %q, want https://github.com", got)
	}

	// ResolveAPIBaseURL unknown provider cases.
	if got := ResolveAPIBaseURL(InstanceConfig{Provider: "other"}); got != "" {
		t.Errorf("ResolveAPIBaseURL(other empty) = %q, want empty", got)
	}
	if got := ResolveAPIBaseURL(InstanceConfig{Provider: "other", BaseURL: "https://forge.example.local/"}); got != "https://forge.example.local" {
		t.Errorf("ResolveAPIBaseURL(other non-empty) = %q, want https://forge.example.local", got)
	}

	// MaskToken unicode rune length handling.
	if got := MaskToken("αβγδεζηθ"); got != "****" {
		t.Errorf("MaskToken(8 runes) = %q, want ****", got)
	}
	if got := MaskToken("αβγδεζηθικ"); got != "αβγδ...ηθικ" {
		t.Errorf("MaskToken(10 runes) = %q, want αβγδ...ηθικ", got)
	}
	if got := MaskToken("αβγδεζηθικλμν"); got != "αβγδεζ...κλμν" {
		t.Errorf("MaskToken(13 runes) = %q, want αβγδεζ...κλμν", got)
	}

	// normalizeHostKey edge cases.
	for _, empty := range []string{"", "   ", "://bad", "https:///nohost"} {
		if hp, hn := normalizeHostKey(empty); hp != "" || hn != "" {
			t.Errorf("normalizeHostKey(%q) = (%q, %q), want empty", empty, hp, hn)
		}
	}
	if hp, hn := normalizeHostKey("https://Git.Local:443/path"); hp != "git.local" || hn != "git.local" {
		t.Errorf("normalizeHostKey(443) = (%q, %q), want (git.local, git.local)", hp, hn)
	}
	if hp, hn := normalizeHostKey("[::1]:8443"); hp != "[::1]:8443" || hn != "::1" {
		t.Errorf("normalizeHostKey(ipv6:8443) = (%q, %q), want ([::1]:8443, ::1)", hp, hn)
	}
}

func TestHTTPClient_CheckRedirectStrippingAndTransportPool(t *testing.T) {
	// 1. Direct CheckRedirect policy coverage.
	mustParse := func(raw string) *url.URL {
		t.Helper()
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("url.Parse(%q): %v", raw, err)
		}
		return u
	}
	newReqWithHeaders := func(raw string) *http.Request {
		req, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatalf("http.NewRequest(%q): %v", raw, err)
		}
		req.Header.Set("Authorization", "Bearer secret")
		req.Header.Set("PRIVATE-TOKEN", "glpat-secret")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		req.Header.Set("Cookie", "sid=abc")
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "zenit-test")
		return req
	}

	clientStrip := newHardenedHTTPClient(5*time.Second, false, true)
	clientKeepAccept := newHardenedHTTPClient(5*time.Second, false, false)

	// Empty via slice -> nil and untouched headers.
	first := newReqWithHeaders("https://api.example.com/v1")
	if err := clientStrip.CheckRedirect(first, nil); err != nil {
		t.Fatalf("empty via unexpected error: %v", err)
	}
	if first.Header.Get("Authorization") == "" {
		t.Fatalf("empty via unexpectedly stripped Authorization")
	}

	// Exceeding forgeMaxRedirects -> error.
	viaMax := make([]*http.Request, forgeMaxRedirects)
	for i := range viaMax {
		viaMax[i] = &http.Request{URL: mustParse("https://api.example.com/hop")}
	}
	if err := clientStrip.CheckRedirect(newReqWithHeaders("https://api.example.com/next"), viaMax); err == nil || !strings.Contains(err.Error(), "10 redirects") {
		t.Fatalf("expected 10 redirects error, got: %v", err)
	}

	orig := []*http.Request{{URL: mustParse("https://API.Example.com/start")}}

	// Same host & scheme (case-insensitive) -> preserve all headers.
	sameOrigin := newReqWithHeaders("HTTPS://api.example.com/next")
	if err := clientStrip.CheckRedirect(sameOrigin, orig); err != nil {
		t.Fatalf("same-origin redirect error: %v", err)
	}
	for _, h := range []string{"Authorization", "PRIVATE-TOKEN", "X-GitHub-Api-Version", "Cookie", "Accept"} {
		if sameOrigin.Header.Get(h) == "" {
			t.Errorf("same-origin redirect stripped header %q", h)
		}
	}

	// Same host, scheme downgrade (https -> http) -> strip sensitive headers + Accept.
	schemeChange := newReqWithHeaders("http://api.example.com/next")
	if err := clientStrip.CheckRedirect(schemeChange, orig); err != nil {
		t.Fatalf("scheme-change redirect error: %v", err)
	}
	for _, h := range []string{"Authorization", "PRIVATE-TOKEN", "X-GitHub-Api-Version", "Cookie", "Accept"} {
		if schemeChange.Header.Get(h) != "" {
			t.Errorf("scheme-change redirect leaked header %q=%q", h, schemeChange.Header.Get(h))
		}
	}
	if schemeChange.Header.Get("User-Agent") != "zenit-test" {
		t.Errorf("scheme-change redirect unexpectedly stripped User-Agent")
	}

	// Cross-host with stripAcceptOnCrossHost=false -> strips auth/cookie/api-version, preserves Accept.
	crossKeep := newReqWithHeaders("https://cdn.other.example/blob")
	if err := clientKeepAccept.CheckRedirect(crossKeep, orig); err != nil {
		t.Fatalf("cross-host redirect error: %v", err)
	}
	for _, h := range []string{"Authorization", "PRIVATE-TOKEN", "X-GitHub-Api-Version", "Cookie"} {
		if crossKeep.Header.Get(h) != "" {
			t.Errorf("cross-host redirect leaked header %q=%q", h, crossKeep.Header.Get(h))
		}
	}
	if crossKeep.Header.Get("Accept") == "" {
		t.Errorf("expected Accept to be preserved when stripAcceptOnCrossHost=false")
	}

	// 2. End-to-end httptest cross-host redirect verifying all headers stripped on wire.
	gotHeaders := make(chan http.Header, 2)
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeaders <- r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer targetSrv.Close()

	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, targetSrv.URL+"/dest", http.StatusFound)
	}))
	defer redirSrv.Close()

	for _, stripAccept := range []bool{true, false} {
		cl := newHardenedHTTPClient(5*time.Second, false, stripAccept)
		req := newReqWithHeaders(redirSrv.URL + "/start")
		resp, err := cl.Do(req)
		if err != nil {
			t.Fatalf("cl.Do(stripAccept=%v): %v", stripAccept, err)
		}
		_ = resp.Body.Close()
		hdr := <-gotHeaders
		for _, h := range []string{"Authorization", "PRIVATE-TOKEN", "X-GitHub-Api-Version", "Cookie"} {
			if hdr.Get(h) != "" {
				t.Errorf("stripAccept=%v leaked %s=%q", stripAccept, h, hdr.Get(h))
			}
		}
		if stripAccept && hdr.Get("Accept") != "" {
			t.Errorf("stripAccept=true leaked Accept=%q", hdr.Get("Accept"))
		}
		if !stripAccept && hdr.Get("Accept") == "" {
			t.Errorf("stripAccept=false dropped Accept header")
		}
	}

	// 3. Transport pool branches: non-nil TLSClientConfig cloning & non-*http.Transport fallback.
	origDefaultTransport := http.DefaultTransport
	sharedTransports.mu.Lock()
	origSecure := sharedTransports.secure
	origInsecure := sharedTransports.insecure
	sharedTransports.secure = nil
	sharedTransports.insecure = nil
	sharedTransports.mu.Unlock()
	t.Cleanup(func() {
		http.DefaultTransport = origDefaultTransport
		sharedTransports.mu.Lock()
		sharedTransports.secure = origSecure
		sharedTransports.insecure = origInsecure
		sharedTransports.mu.Unlock()
	})

	baseTLS := &tls.Config{MinVersion: tls.VersionTLS13}
	http.DefaultTransport = &http.Transport{TLSClientConfig: baseTLS}
	insecureTr := getSharedTransport(true)
	if insecureTr == nil || insecureTr.TLSClientConfig == nil || !insecureTr.TLSClientConfig.InsecureSkipVerify {
		t.Fatalf("expected insecure transport with InsecureSkipVerify=true")
	}
	if baseTLS.InsecureSkipVerify {
		t.Fatalf("getSharedTransport mutated base TLSClientConfig")
	}
	if insecureTr.TLSClientConfig.MinVersion != tls.VersionTLS13 {
		t.Errorf("cloned TLSClientConfig lost MinVersion: %v", insecureTr.TLSClientConfig.MinVersion)
	}
	if getSharedTransport(true) != insecureTr {
		t.Errorf("expected cached insecure transport to be reused")
	}

	// Non-*http.Transport fallback in cloneDefaultTransport.
	http.DefaultTransport = staticRoundTripper{fn: func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("unused")
	}}
	sharedTransports.mu.Lock()
	sharedTransports.secure = nil
	sharedTransports.mu.Unlock()
	secureTr := getSharedTransport(false)
	if secureTr == nil {
		t.Fatalf("expected non-nil fallback transport")
	}
	if getSharedTransport(false) != secureTr {
		t.Errorf("expected cached secure transport to be reused")
	}
}

func TestStore_EncryptionErrorsLegacyArrayAndRollbackEdgeCases(t *testing.T) {
	// Empty dataDir.
	if _, err := NewStore("   "); err == nil {
		t.Fatalf("expected error for empty dataDir")
	}

	// Unreadable forges.json (directory instead of file).
	dirAsFile := t.TempDir()
	if err := os.Mkdir(filepath.Join(dirAsFile, forgesFileName), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(dirAsFile); err == nil {
		t.Fatalf("expected read error when forges.json is a directory")
	}

	// Empty/whitespace forges.json loads cleanly.
	emptyDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(emptyDir, forgesFileName), []byte("   \n\t "), 0o600); err != nil {
		t.Fatal(err)
	}
	emptyStore, err := NewStore(emptyDir)
	if err != nil || len(emptyStore.List()) != 0 {
		t.Fatalf("expected empty store from whitespace file, got len=%d err=%v", len(emptyStore.List()), err)
	}

	// Legacy JSON array format (valid).
	arrayDir := t.TempDir()
	arrayJSON := `[{"id":"forge-arr1","name":"GH","provider":"github","baseUrl":"https://github.com","token":"ghp_legacyArray12345"}]`
	if err := os.WriteFile(filepath.Join(arrayDir, forgesFileName), []byte(arrayJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	arrayStore, err := NewStore(arrayDir)
	if err != nil {
		t.Fatalf("NewStore(legacy array) failed: %v", err)
	}
	if got, ok := arrayStore.GetRaw("forge-arr1"); !ok || got.Token != "ghp_legacyArray12345" {
		t.Fatalf("unexpected legacy array instance: ok=%v got=%+v", ok, got)
	}

	// Invalid JSON array and invalid wrapper object.
	for name, payload := range map[string]string{
		"bad array":   `[{"id":`,
		"bad wrapper": `{"instances":`,
	} {
		d := t.TempDir()
		if err := os.WriteFile(filepath.Join(d, forgesFileName), []byte(payload), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := NewStore(d); err == nil {
			t.Errorf("%s: expected parse error, got nil", name)
		}
	}

	// PAT encryption edge cases:
	// 1. Corrupted enc:v1: ciphertext.
	corruptDir := t.TempDir()
	sCorrupt, err := NewStore(corruptDir)
	if err != nil {
		t.Fatal(err)
	}
	added, err := sCorrupt.Add(InstanceConfig{
		Provider: ProviderGitHub,
		Token:    "ghp_validSecretToken1234",
	})
	if err != nil {
		t.Fatal(err)
	}
	corruptJSON := `{"instances":[{"id":"` + added.ID + `","provider":"github","baseUrl":"https://github.com","token":"enc:v1:not-valid-base64!!!"}]}`
	if err := os.WriteFile(filepath.Join(corruptDir, forgesFileName), []byte(corruptJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(corruptDir); err == nil || !strings.Contains(err.Error(), added.ID) {
		t.Fatalf("expected decrypt error mentioning %q for corrupted ciphertext, got: %v", added.ID, err)
	}

	// 2. Missing .vault.key with encrypted forges.json.
	missingKeyDir := t.TempDir()
	sMissing, err := NewStore(missingKeyDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sMissing.Add(InstanceConfig{
		Provider: ProviderGitLab,
		BaseURL:  "https://git.enc.local",
		Token:    "glpat_secretEncrypted1234",
	}); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(missingKeyDir, "keys", ".vault.key")
	if err := os.Remove(keyPath); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(missingKeyDir); err == nil {
		t.Fatalf("expected decrypt error when .vault.key is missing")
	}

	// 3. Mismatched .vault.key with encrypted forges.json.
	mismatchDir := t.TempDir()
	sMismatch, err := NewStore(mismatchDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sMismatch.Add(InstanceConfig{
		Provider: ProviderGitLab,
		BaseURL:  "https://git.mismatch.local",
		Token:    "glpat_secretMismatch1234",
	}); err != nil {
		t.Fatal(err)
	}
	otherDir := t.TempDir()
	sOther, err := NewStore(otherDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sOther.Add(InstanceConfig{Provider: ProviderGitHub, Token: "ghp_otherKeyToken1234"}); err != nil {
		t.Fatal(err)
	}
	otherKey, err := os.ReadFile(filepath.Join(otherDir, "keys", ".vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mismatchDir, "keys", ".vault.key"), otherKey, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(mismatchDir); err == nil {
		t.Fatalf("expected decrypt error when .vault.key does not match")
	}

	// Store Add/Update/UpdatePatch/SetUsername/FindByHost/DefaultForProvider edge cases.
	storeDir := t.TempDir()
	store, err := NewStore(storeDir)
	if err != nil {
		t.Fatal(err)
	}
	// Add with TokenClearSentinel clears token, empty Name defaults to host/provider, schemeless APIBaseURL normalized.
	instA, err := store.Add(InstanceConfig{
		Provider:   ProviderGitLab,
		BaseURL:    "https://gitlab.com",
		APIBaseURL: "api.gitlab.example/v4/",
		Token:      TokenClearSentinel,
	})
	if err != nil {
		t.Fatalf("Add(TokenClearSentinel): %v", err)
	}
	if instA.HasToken || instA.Name != "GitLab" || instA.APIBaseURL != "https://api.gitlab.example/v4" {
		t.Fatalf("unexpected instA: %+v", instA)
	}
	// Add with invalid BaseURL.
	if _, err := store.Add(InstanceConfig{Provider: ProviderGitHub, BaseURL: "://"}); err == nil {
		t.Fatalf("expected error for invalid baseUrl")
	}
	// Add self-hosted with empty name uses hostname.
	instCustom, err := store.Add(InstanceConfig{
		Provider:  ProviderGitLab,
		BaseURL:   "https://git.corp.local:8443",
		IsDefault: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if instCustom.Name != "git.corp.local" {
		t.Errorf("default name = %q, want git.corp.local", instCustom.Name)
	}
	// Second instance on same host marked IsDefault must win FindByHost.
	instCustomDef, err := store.Add(InstanceConfig{
		Provider:  ProviderGitLab,
		BaseURL:   "https://git.corp.local:8443",
		Token:     "glpat-defaultWinner1234",
		IsDefault: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if found, ok := store.FindByHost("git.corp.local:8443"); !ok || found.ID != instCustomDef.ID {
		t.Fatalf("FindByHost exact default preference failed: ok=%v found=%+v", ok, found)
	}
	if found, ok := store.FindByHost("git.corp.local"); !ok || found.ID != instCustomDef.ID {
		t.Fatalf("FindByHost hostname default preference failed: ok=%v found=%+v", ok, found)
	}
	if _, ok := store.FindByHost("  "); ok {
		t.Errorf("expected FindByHost empty to return false")
	}
	if _, ok := store.DefaultForProvider(""); ok {
		t.Errorf("expected DefaultForProvider empty to return false")
	}
	if _, ok := store.DefaultForProvider("bitbucket"); ok {
		t.Errorf("expected DefaultForProvider unknown to return false")
	}
	if _, ok := store.Get("missing"); ok {
		t.Errorf("expected Get(missing) false")
	}
	if _, ok := store.GetRaw("missing"); ok {
		t.Errorf("expected GetRaw(missing) false")
	}

	// Update errors and provider switch + sentinel clearing.
	if _, err := store.Update("missing", InstanceConfig{Name: "x"}); err == nil {
		t.Errorf("expected Update missing error")
	}
	if _, err := store.Update(instA.ID, InstanceConfig{Provider: "bitbucket"}); err == nil {
		t.Errorf("expected Update invalid provider error")
	}
	if _, err := store.Update(instA.ID, InstanceConfig{BaseURL: "://"}); err == nil {
		t.Errorf("expected Update invalid baseUrl error")
	}
	switched, err := store.Update(instA.ID, InstanceConfig{
		Provider:         ProviderGitHub,
		BaseURL:          "https://github.com",
		Username:         "alice",
		DefaultNamespace: "my-org",
		Token:            "ghp_updatedToken1234",
	})
	if err != nil {
		t.Fatalf("Update switch provider: %v", err)
	}
	if switched.Provider != ProviderGitHub || switched.APIBaseURL != "https://api.github.com" || switched.Username != "alice" || switched.DefaultNamespace != "my-org" || !switched.HasToken {
		t.Fatalf("unexpected switched instance: %+v", switched)
	}
	clearedSentinels, err := store.Update(instA.ID, InstanceConfig{
		APIBaseURL:       "custom.api.local/v3/",
		Username:         TokenClearSentinel,
		DefaultNamespace: TokenClearSentinel,
	})
	if err != nil {
		t.Fatalf("Update clear sentinels: %v", err)
	}
	if clearedSentinels.Username != "" || clearedSentinels.DefaultNamespace != "" || clearedSentinels.APIBaseURL != "https://custom.api.local/v3" {
		t.Fatalf("unexpected clearedSentinels: %+v", clearedSentinels)
	}

	// UpdatePatch covering every pointer field (including empty strings to clear Token/Username/DefaultNamespace).
	newName := "Patched Name"
	newProv := ProviderGitLab
	newBase := "https://git.patched.local"
	newAPI := "https://git.patched.local/api/v4"
	emptyStr := "  "
	newUser := "bot"
	isDef := true
	skipTLS := true
	patched, err := store.UpdatePatch(instA.ID, InstancePatch{
		Name:               &newName,
		Provider:           &newProv,
		BaseURL:            &newBase,
		APIBaseURL:         &newAPI,
		Token:              &emptyStr,
		Username:           &newUser,
		DefaultNamespace:   &emptyStr,
		InsecureSkipVerify: &skipTLS,
		IsDefault:          &isDef,
	})
	if err != nil {
		t.Fatalf("UpdatePatch: %v", err)
	}
	if patched.Name != newName || patched.Provider != newProv || patched.HasToken || patched.Username != newUser || !patched.IsDefault || !patched.InsecureSkipVerify {
		t.Fatalf("unexpected patched: %+v", patched)
	}
	tokVal := "glpat-patchedToken9876"
	patched2, err := store.UpdatePatch(instA.ID, InstancePatch{
		Token:    &tokVal,
		Username: &emptyStr,
	})
	if err != nil {
		t.Fatalf("UpdatePatch(2): %v", err)
	}
	if !patched2.HasToken || patched2.Username != "" {
		t.Fatalf("unexpected patched2: %+v", patched2)
	}

	// SetUsername no-ops on missing ID and unchanged username.
	store.SetUsername("missing", "ghost")
	store.SetUsername(instA.ID, "")

	// Helper coverage: normalizeAPIBaseURL and defaultInstanceName fallbacks.
	if got := normalizeAPIBaseURL(""); got != "" {
		t.Errorf("normalizeAPIBaseURL empty = %q", got)
	}
	if got := normalizeAPIBaseURL("http://git.local/api/"); got != "http://git.local/api" {
		t.Errorf("normalizeAPIBaseURL http = %q", got)
	}
	if got := defaultInstanceName(ProviderGitHub, "https://github.com"); got != "GitHub" {
		t.Errorf("defaultInstanceName github.com = %q", got)
	}
	if got := defaultInstanceName(ProviderGitHub, ""); got != "GitHub" {
		t.Errorf("defaultInstanceName github empty = %q", got)
	}
	if got := defaultInstanceName(ProviderGitLab, ""); got != "GitLab" {
		t.Errorf("defaultInstanceName gitlab empty = %q", got)
	}

	// Rollback on saveLocked failure (remove file and put a directory at forges.json path).
	beforeCount := len(store.List())
	origFile := filepath.Join(storeDir, forgesFileName)
	if err := os.Remove(origFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(origFile, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add(InstanceConfig{Provider: ProviderGitHub, BaseURL: "https://github.com"}); err == nil {
		t.Errorf("expected Add save error when forges.json is a dir")
	}
	if _, err := store.Update(instA.ID, InstanceConfig{Name: "ShouldRollback"}); err == nil {
		t.Errorf("expected Update save error when forges.json is a dir")
	}
	store.SetUsername(instA.ID, "should-rollback-user")
	if err := store.Delete(instA.ID); err == nil {
		t.Errorf("expected Delete save error when forges.json is a dir")
	}
	if len(store.List()) != beforeCount {
		t.Errorf("rollback failed: got %d instances, want %d", len(store.List()), beforeCount)
	}
	if got, _ := store.Get(instA.ID); got.Name != newName || got.Username != "" {
		t.Errorf("rollback failed for instA: %+v", got)
	}
}

func TestErrorFormattingAndClientHelpers(t *testing.T) {
	// githubAPIError.Error() with and without message.
	if got := (&githubAPIError{StatusCode: 404, Message: "Not Found"}).Error(); got != "github API error (404): Not Found" {
		t.Errorf("githubAPIError with message = %q", got)
	}
	if got := (&githubAPIError{StatusCode: 502}).Error(); got != "github API error (502)" {
		t.Errorf("githubAPIError without message = %q", got)
	}

	// githubReadAPIError branches.
	ghErrDetails := githubReadAPIError(&http.Response{
		StatusCode: http.StatusUnprocessableEntity,
		Body: io.NopCloser(strings.NewReader(`{
			"message":"Validation Failed",
			"errors":[
				{"message":"title is too short"},
				{"field":"head","code":"invalid"},
				{"resource":"PullRequest"}
			]
		}`)),
	})
	if got := ghErrDetails.Error(); !strings.Contains(got, "Validation Failed (title is too short; head invalid)") {
		t.Errorf("unexpected githubReadAPIError details: %q", got)
	}

	longUTF8 := strings.Repeat("ä", 200) // 400 bytes > 300
	ghErrLong := githubReadAPIError(&http.Response{
		StatusCode: http.StatusInternalServerError,
		Body:       io.NopCloser(strings.NewReader(longUTF8)),
	})
	if !utf8.ValidString(ghErrLong.Error()) || len(ghErrLong.Error()) >= len(longUTF8)+20 {
		t.Errorf("expected valid truncated UTF-8 error, got len=%d valid=%v", len(ghErrLong.Error()), utf8.ValidString(ghErrLong.Error()))
	}

	ghErrEmpty := githubReadAPIError(&http.Response{
		StatusCode: http.StatusBadGateway,
		Body:       io.NopCloser(strings.NewReader("   ")),
	})
	if got := ghErrEmpty.Error(); got != "github API error (502): Bad Gateway" {
		t.Errorf("unexpected empty body githubReadAPIError: %q", got)
	}

	// parseGitLabAPIError branches.
	glCases := []struct {
		name       string
		statusCode int
		status     string
		body       string
		wantSubstr string
	}{
		{
			name:       "message string",
			statusCode: 403,
			status:     "403 Forbidden",
			body:       `{"message":"403 Forbidden"}`,
			wantSubstr: "gitlab api GET /projects failed (403): 403 Forbidden",
		},
		{
			name:       "message map encoded",
			statusCode: 400,
			status:     "400 Bad Request",
			body:       `{"message":{"name":["has already been taken"]}}`,
			wantSubstr: `{"name":["has already been taken"]}`,
		},
		{
			name:       "error_description fallback",
			statusCode: 401,
			status:     "401 Unauthorized",
			body:       `{"message":null,"error":"invalid_token","error_description":"Token expired"}`,
			wantSubstr: "Token expired",
		},
		{
			name:       "error fallback",
			statusCode: 401,
			status:     "401 Unauthorized",
			body:       `{"error":"insufficient_scope"}`,
			wantSubstr: "insufficient_scope",
		},
		{
			name:       "plain text body fallback",
			statusCode: 502,
			status:     "502 Bad Gateway",
			body:       "upstream gateway error",
			wantSubstr: "upstream gateway error",
		},
		{
			name:       "empty body status fallback",
			statusCode: 503,
			status:     "503 Service Unavailable",
			body:       "",
			wantSubstr: "503 Service Unavailable",
		},
	}
	for _, tc := range glCases {
		t.Run("gitlab/"+tc.name, func(t *testing.T) {
			err := parseGitLabAPIError(http.MethodGet, "/projects", &http.Response{
				StatusCode: tc.statusCode,
				Status:     tc.status,
				Body:       io.NopCloser(strings.NewReader(tc.body)),
			})
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Errorf("got %q, want substring %q", err.Error(), tc.wantSubstr)
			}
		})
	}

	// GitHub / GitLab doJSON error paths (marshal error, decode error, EOF, 204, non-2xx log).
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/eof":
			w.WriteHeader(http.StatusOK)
		case "/badjson":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("{not-json"))
		case "/nocontent":
			w.WriteHeader(http.StatusNoContent)
		case "/logerr":
			w.WriteHeader(http.StatusGone)
			_, _ = w.Write([]byte("log expired"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	gh := NewGitHubClient(InstanceConfig{BaseURL: srv.URL, APIBaseURL: srv.URL})
	gl := NewGitLabClient(InstanceConfig{BaseURL: srv.URL, APIBaseURL: srv.URL})
	var dummy map[string]any
	if err := gh.doJSON(nil, http.MethodPost, "/eof", make(chan int), &dummy); err == nil || !strings.Contains(err.Error(), "marshal") {
		t.Errorf("expected gh marshal error, got: %v", err)
	}
	if err := gh.doJSON(context.Background(), http.MethodGet, "/eof", nil, &dummy); err != nil {
		t.Errorf("expected gh EOF to succeed, got: %v", err)
	}
	if err := gh.doJSON(context.Background(), http.MethodGet, "/badjson", nil, &dummy); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Errorf("expected gh decode error, got: %v", err)
	}
	if err := gh.doJSON(context.Background(), http.MethodDelete, "/nocontent", nil, &dummy); err != nil {
		t.Errorf("expected gh 204 to succeed, got: %v", err)
	}
	if _, _, err := gh.fetchJobLogTailWithTrunc(nil, "/logerr", 128); err == nil || !strings.Contains(err.Error(), "log expired") {
		t.Errorf("expected gh log error, got: %v", err)
	}

	if err := gl.doJSON(context.Background(), http.MethodPost, "/eof", nil, make(chan int), &dummy); err == nil || !strings.Contains(err.Error(), "marshal") {
		t.Errorf("expected gl marshal error, got: %v", err)
	}
	if err := gl.doJSON(context.Background(), http.MethodGet, "/eof", nil, nil, &dummy); err != nil {
		t.Errorf("expected gl EOF to succeed, got: %v", err)
	}
	if err := gl.doJSON(context.Background(), http.MethodGet, "/badjson", nil, nil, &dummy); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Errorf("expected gl decode error, got: %v", err)
	}
	if err := gl.doJSON(context.Background(), http.MethodDelete, "/nocontent", nil, nil, &dummy); err != nil {
		t.Errorf("expected gl 204 to succeed, got: %v", err)
	}
	if _, err := gl.doTextTail(context.Background(), http.MethodGet, "/logerr", 128); err == nil || !strings.Contains(err.Error(), "log expired") {
		t.Errorf("expected gl log error, got: %v", err)
	}

	// Tail readers edge cases.
	if data, trunc, err := githubReadTailWithTrunc(strings.NewReader("abc"), 0); err != nil || trunc || data != nil {
		t.Errorf("githubReadTailWithTrunc(0) = (%v, %v, %v)", data, trunc, err)
	}
	big := bytes.Repeat([]byte("x"), 20000)
	big = append(big, []byte("TAIL")...)
	if data, err := githubReadTail(bytes.NewReader(big), 10); err != nil || !bytes.HasSuffix(data, []byte("TAIL")) {
		t.Errorf("githubReadTail large failed: len=%d err=%v", len(data), err)
	}
	if _, _, err := githubReadTailWithTrunc(failingReader{err: errors.New("boom")}, 16); err == nil {
		t.Errorf("expected githubReadTailWithTrunc read error")
	}
	// Exact wrap boundary where pos == capSize.
	exact := bytes.Repeat([]byte("z"), 12)
	if data, trunc, err := githubReadTailWithTrunc(bytes.NewReader(exact), 8); err != nil || !trunc || len(data) != 12 {
		t.Errorf("githubReadTailWithTrunc exact wrap = len=%d trunc=%v err=%v", len(data), trunc, err)
	}

	if out, trunc, err := glReadTailUTF8WithTrunc(strings.NewReader("abc"), 0); err != nil || trunc || out != "" {
		t.Errorf("glReadTailUTF8WithTrunc(0) = (%q, %v, %v)", out, trunc, err)
	}
	if out, err := glReadTailUTF8(bytes.NewReader(big), 10); err != nil || !strings.HasSuffix(out, "TAIL") {
		t.Errorf("glReadTailUTF8 large failed: %q err=%v", out, err)
	}
	if _, _, err := glReadTailUTF8WithTrunc(failingReader{err: errors.New("boom")}, 16); err == nil {
		t.Errorf("expected glReadTailUTF8WithTrunc read error")
	}

	// Normalization & utility helpers.
	if githubClampLimit(0) != githubDefaultLimit || githubClampLimit(500) != githubMaxLimit || githubClampLimit(7) != 7 {
		t.Errorf("githubClampLimit mismatch")
	}
	if githubNormalizeIssueState("opened") != "open" || githubNormalizeIssueState("closed") != "closed" ||
		githubNormalizeIssueState("all") != "all" || githubNormalizeIssueState("weird") != "open" {
		t.Errorf("githubNormalizeIssueState mismatch")
	}
	if githubNormalizePRQueryState("merged") != "closed" || githubNormalizePRQueryState("all") != "all" ||
		githubNormalizePRQueryState("opened") != "open" || githubNormalizePRQueryState("weird") != "open" {
		t.Errorf("githubNormalizePRQueryState mismatch")
	}
	statusCases := [][3]string{
		{"in_progress", "", "running"},
		{"queued", "", "pending"},
		{"completed", "success", "success"},
		{"completed", "timed_out", "failed"},
		{"completed", "cancelled", "canceled"},
		{"completed", "skipped", "skipped"},
		{"success", "", "success"},
		{"failure", "", "failed"},
		{"cancelled", "", "canceled"},
		{"skipped", "", "skipped"},
		{"completed", "", "success"},
		{"unknown", "", "pending"},
	}
	for _, sc := range statusCases {
		if got := githubNormalizePipelineStatus(sc[0], sc[1]); got != sc[2] {
			t.Errorf("githubNormalizePipelineStatus(%q,%q) = %q, want %q", sc[0], sc[1], got, sc[2])
		}
	}
	if githubHasPullRequest(nil) || githubHasPullRequest([]byte(" null ")) || !githubHasPullRequest([]byte(`{"url":"x"}`)) {
		t.Errorf("githubHasPullRequest mismatch")
	}
	if !githubHasNextPage(`<https://api.github.com/x?page=2>; rel="next"`) || githubHasNextPage(`<x>; rel="last"`) {
		t.Errorf("githubHasNextPage mismatch")
	}
	if ev, err := normalizeReviewEvent("approved"); err != nil || ev != "APPROVE" {
		t.Errorf("normalizeReviewEvent(approved) = (%q, %v)", ev, err)
	}
	if ev, err := normalizeReviewEvent("changes_requested"); err != nil || ev != "REQUEST_CHANGES" {
		t.Errorf("normalizeReviewEvent(changes_requested) = (%q, %v)", ev, err)
	}
	if ev, err := normalizeReviewEvent(""); err != nil || ev != "COMMENT" {
		t.Errorf("normalizeReviewEvent(empty) = (%q, %v)", ev, err)
	}
	if _, err := normalizeReviewEvent("INVALID"); err == nil {
		t.Errorf("expected normalizeReviewEvent error")
	}
	if reviewEventToState("APPROVE") != "APPROVED" || reviewEventToState("REQUEST_CHANGES") != "CHANGES_REQUESTED" || reviewEventToState("COMMENT") != "COMMENTED" {
		t.Errorf("reviewEventToState mismatch")
	}
	if computePerJobLogBudget(1, 5000, 12000) != 12000 || computePerJobLogBudget(50, 5000, 1000) != 512 {
		t.Errorf("computePerJobLogBudget edge mismatch")
	}
	if err := githubValidatePathSegment("repo", "bad\x01name"); err == nil {
		t.Errorf("expected control char rejection")
	}
	if _, err := encodeGitLabProjectPath("   /.git "); err == nil {
		t.Errorf("expected empty gitlab project path error")
	}
	if normalizeGitLabLimit(0, 20) != 20 || normalizeGitLabLimit(999, 20) != gitlabMaxPerPage || normalizeGitLabLimit(15, 20) != 15 {
		t.Errorf("normalizeGitLabLimit mismatch")
	}
	if normalizeGitLabStatus("preparing") != "running" || normalizeGitLabStatus("manual") != "pending" ||
		normalizeGitLabStatus("cancelled") != "canceled" || normalizeGitLabStatus("skipped") != "skipped" ||
		normalizeGitLabStatus("success") != "success" || normalizeGitLabStatus("failed") != "failed" ||
		normalizeGitLabStatus("custom") != "custom" {
		t.Errorf("normalizeGitLabStatus mismatch")
	}

	// InstanceConfig.UnmarshalJSON error & case-insensitive keys.
	var cfg InstanceConfig
	if err := json.Unmarshal([]byte(`{"ID":123}`), &cfg); err == nil {
		t.Errorf("expected UnmarshalJSON error for wrong type")
	}
	if err := json.Unmarshal([]byte(`{"DEFAULTNAMESPACE":"","INSECURESKIPVERIFY":false,"ISDEFAULT":true}`), &cfg); err != nil {
		t.Fatalf("UnmarshalJSON case-insensitive failed: %v", err)
	}
	if !cfg.defaultNamespaceSet || !cfg.insecureSkipVerifySet || !cfg.isDefaultSet || !cfg.IsDefault {
		t.Errorf("UnmarshalJSON did not record presence flags: %+v", cfg)
	}
}

func TestGitAuthAndServiceValidationEdgeCases(t *testing.T) {
	// Token resolution env fallbacks (GITHUB_TOKEN and GL_TOKEN).
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "ghp_github_token_env")
	t.Setenv("GITLAB_TOKEN", "")
	t.Setenv("GL_TOKEN", "glpat_gl_token_env")

	if tok, src := resolveEffectiveAuthToken(InstanceConfig{Provider: ProviderGitHub, BaseURL: "https://github.com"}); tok != "ghp_github_token_env" || src != "env" {
		t.Errorf("GITHUB_TOKEN fallback = (%q, %q)", tok, src)
	}
	if tok, src := resolveEffectiveAuthToken(InstanceConfig{Provider: ProviderGitLab, BaseURL: ""}); tok != "glpat_gl_token_env" || src != "env" {
		t.Errorf("GL_TOKEN fallback = (%q, %q)", tok, src)
	}
	if tok, src := resolveEffectiveAuthToken(InstanceConfig{Provider: ProviderGitLab, BaseURL: "https://git.private.local"}); tok != "" || src != "anonymous" {
		t.Errorf("self-hosted GitLab must not inherit GL_TOKEN: (%q, %q)", tok, src)
	}
	if tok, src := resolveEffectiveAuthToken(InstanceConfig{Provider: "unknown"}); tok != "" || src != "anonymous" {
		t.Errorf("unknown provider resolveEffectiveAuthToken = (%q, %q)", tok, src)
	}
	// Explicit PAT wins.
	if tok, src := resolveEffectiveAuthToken(InstanceConfig{Provider: ProviderGitHub, Token: "pat_123"}); tok != "pat_123" || src != "pat" {
		t.Errorf("PAT resolution = (%q, %q)", tok, src)
	}
	// githubExtractHost / githubIsDotComHost / githubIsLoopbackHost.
	if h := githubExtractHost(InstanceConfig{APIBaseURL: "api.github.com"}); h != "api.github.com" {
		t.Errorf("githubExtractHost APIBaseURL fallback = %q", h)
	}
	if h := githubExtractHost(InstanceConfig{BaseURL: "://bad"}); h != "" {
		t.Errorf("githubExtractHost invalid = %q", h)
	}
	if h := githubExtractHost(InstanceConfig{}); h != "" {
		t.Errorf("githubExtractHost empty = %q", h)
	}
	if !githubIsDotComHost("api.github.com") || githubIsDotComHost("ghe.example.com") {
		t.Errorf("githubIsDotComHost mismatch")
	}
	if !githubIsLoopbackHost("127.0.0.1") || !githubIsLoopbackHost("::1") || githubIsLoopbackHost("ghe.example.com") {
		t.Errorf("githubIsLoopbackHost mismatch")
	}
	// githubResolveToken on loopback skips gh CLI and returns anonymous.
	if tok, src := githubResolveToken(InstanceConfig{}, "127.0.0.1"); tok != "" || src != "anonymous" {
		t.Errorf("loopback githubResolveToken = (%q, %q)", tok, src)
	}

	// resolveEffectiveInstance branches.
	enriched, ok := resolveEffectiveInstance(InstanceConfig{Provider: ProviderGitLab, BaseURL: "https://gitlab.com"}, true, ParsedRemote{}, false)
	if !ok || enriched.Token != "glpat_gl_token_env" || !enriched.HasToken {
		t.Errorf("resolveEffectiveInstance enrich failed: ok=%v inst=%+v", ok, enriched)
	}
	implicit, ok := resolveEffectiveInstance(InstanceConfig{}, false, ParsedRemote{ProviderGuess: ProviderGitHub, BaseURL: "https://github.com"}, true)
	if !ok || implicit.Token != "ghp_github_token_env" {
		t.Errorf("resolveEffectiveInstance implicit failed: ok=%v inst=%+v", ok, implicit)
	}
	if _, ok := resolveEffectiveInstance(InstanceConfig{}, false, ParsedRemote{ProviderGuess: ""}, true); ok {
		t.Errorf("expected resolveEffectiveInstance false for unknown provider")
	}

	// buildGitHTTPAuthConfig branches.
	if cfg, err := buildGitHTTPAuthConfig(InstanceConfig{Token: "tok"}, "git@github.com:a/b.git"); err != nil || cfg != nil {
		t.Errorf("non-HTTP target should return nil, nil; got (%v, %v)", cfg, err)
	}
	if cfg, err := buildGitHTTPAuthConfig(InstanceConfig{}, "https://github.com/a/b.git"); err != nil || cfg != nil {
		t.Errorf("empty token & !InsecureSkipVerify should return nil, nil; got (%v, %v)", cfg, err)
	}
	cfgSkip, err := buildGitHTTPAuthConfig(InstanceConfig{Provider: ProviderGitLab, BaseURL: "https://git.local", InsecureSkipVerify: true}, "https://git.local/a/b.git")
	if err != nil || len(cfgSkip) != 1 || cfgSkip[0].Key != "http.https://git.local/.sslVerify" {
		t.Errorf("InsecureSkipVerify-only config unexpected: %v err=%v", cfgSkip, err)
	}
	cfgGH, err := buildGitHTTPAuthConfig(InstanceConfig{Provider: ProviderGitHub, BaseURL: "https://github.com", Token: "tok"}, "https://github.com/a/b.git")
	wantGH := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:tok"))
	if err != nil || len(cfgGH) != 2 || cfgGH[1].Value != wantGH {
		t.Errorf("GitHub auth cfg unexpected: %v err=%v", cfgGH, err)
	}

	// verifyInstanceHostMatch branches.
	ghInst := InstanceConfig{Provider: ProviderGitHub, BaseURL: "https://github.com"}
	if err := verifyInstanceHostMatch(ghInst, "  "); err == nil {
		t.Errorf("expected empty target error")
	}
	if err := verifyInstanceHostMatch(InstanceConfig{Provider: "other"}, "https://github.com/a/b.git"); err == nil {
		t.Errorf("expected empty instance baseURL error")
	}
	if err := verifyInstanceHostMatch(InstanceConfig{Provider: ProviderGitHub, BaseURL: "://bad"}, "https://github.com/a/b.git"); err == nil {
		t.Errorf("expected invalid instance baseURL error")
	}
	if err := verifyInstanceHostMatch(ghInst, "https:///nohost/repo.git"); err == nil {
		t.Errorf("expected invalid HTTP target error")
	}
	if err := verifyInstanceHostMatch(ghInst, "git@github.com:org/repo.git"); err != nil {
		t.Errorf("matching SSH SCP should pass: %v", err)
	}
	if err := verifyInstanceHostMatch(ghInst, "git@evil.example.com:org/repo.git"); err == nil {
		t.Errorf("mismatched SSH SCP should fail")
	}
	if err := verifyInstanceHostMatch(ghInst, "git://evil.example.com/org/repo.git"); err == nil {
		t.Errorf("mismatched git:// should fail")
	}
	if err := verifyInstanceHostMatch(ghInst, "ssh://git@github.com"); err == nil {
		t.Errorf("invalid SSH URL path should fail")
	}
	if err := verifyInstanceHostMatch(ghInst, "/local/bare/repo.git"); err != nil {
		t.Errorf("local filesystem path should be allowed: %v", err)
	}
	if _, err := extractHTTPOrigin("ftp://example.com"); err == nil {
		t.Errorf("expected non-http scheme error")
	}
	if _, err := extractHTTPOrigin("https:///missing"); err == nil {
		t.Errorf("expected missing host error")
	}
	if got := buildTransientHTTPSURL(InstanceConfig{Provider: ProviderGitLab, BaseURL: "https://git.local/"}, "/org/app.GIT/"); got != "https://git.local/org/app.git" {
		t.Errorf("buildTransientHTTPSURL = %q", got)
	}
	if got := buildTransientHTTPSURL(InstanceConfig{Provider: ProviderGitLab, BaseURL: "https://git.local"}, ".git"); got != "" {
		t.Errorf("buildTransientHTTPSURL empty path = %q", got)
	}
	if !isSSHOrGitURL("git://github.com/a/b.git") || isSSHURL("") || isSSHURL("https://github.com/a/b.git") {
		t.Errorf("isSSHURL / isSSHOrGitURL mismatch")
	}

	// Service nil & validation edge cases.
	var nilSvc *Service
	if nilSvc.Store() != nil {
		t.Errorf("nil Service.Store() must be nil")
	}
	if _, err := NewService(""); err == nil {
		t.Errorf("expected NewService empty error")
	}
	if _, err := NewClient(InstanceConfig{Provider: "bitbucket"}); err == nil {
		t.Errorf("expected NewClient unknown provider error")
	}
	if _, _, err := nilSvc.ClientForInstance("id"); err == nil {
		t.Errorf("expected nilSvc.ClientForInstance error")
	}
	if _, _, err := nilSvc.ResolveClient(context.Background(), "", "id", ""); err == nil {
		t.Errorf("expected nilSvc.ResolveClient error")
	}
	if _, _, err := nilSvc.ResolveClient(context.Background(), "", "", ""); err == nil {
		t.Errorf("expected ResolveClient empty error")
	}
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.NewClient(InstanceConfig{Provider: "bitbucket"}); err == nil {
		t.Errorf("expected svc.NewClient error")
	}
	if res, err := svc.TestInstance(context.Background(), "missing"); err == nil || res.OK {
		t.Errorf("expected TestInstance missing error, got res=%+v err=%v", res, err)
	}
	if d := svc.DetectRepo(context.Background(), ""); d.Detected || d.Error == "" {
		t.Errorf("expected DetectRepo empty path error: %+v", d)
	}
	if d := svc.DetectRepo(context.Background(), filepath.Join(t.TempDir(), "does-not-exist")); d.Detected || d.Error == "" {
		t.Errorf("expected DetectRepo missing dir error: %+v", d)
	}
	if d := svc.DetectRepo(context.Background(), t.TempDir()); d.Detected || d.Error == "" {
		t.Errorf("expected DetectRepo non-git dir error: %+v", d)
	}
	if _, err := svc.CreatePRForWorktree(context.Background(), "", "main", "feat", "t", "", false); err == nil {
		t.Errorf("expected CreatePRForWorktree empty repo error")
	}
	if _, err := svc.CreatePRForWorktree(context.Background(), t.TempDir(), "main", "feat", "  ", "", false); err == nil {
		t.Errorf("expected CreatePRForWorktree empty title error")
	}
	if _, err := svc.CreatePRForWorktree(context.Background(), t.TempDir(), "main", "-bad", "title", "", false); err == nil {
		t.Errorf("expected CreatePRForWorktree invalid head error")
	}
	if _, err := svc.CreatePRForWorktree(context.Background(), t.TempDir(), "-bad", "feat", "title", "", false); err == nil {
		t.Errorf("expected CreatePRForWorktree invalid base error")
	}
	if _, err := svc.GetPullRequestState(context.Background(), "", 0); err == nil {
		t.Errorf("expected GetPullRequestState invalid error")
	}
	if _, err := svc.GetLatestBranchPipeline(context.Background(), "", ""); err == nil {
		t.Errorf("expected GetLatestBranchPipeline invalid error")
	}
	if err := svc.EnableAutoMergeForPR(context.Background(), "", 1, false); err == nil {
		t.Errorf("expected EnableAutoMergeForPR empty dir error")
	}
	if err := svc.EnableAutoMergeForPR(context.Background(), t.TempDir(), 0, false); err == nil {
		t.Errorf("expected EnableAutoMergeForPR non-positive number error")
	}

	// sanitizeGitSecret redacts raw and both basic-auth encoded forms.
	secret := "tok_super_secret"
	b64GH := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + secret))
	b64GL := base64.StdEncoding.EncodeToString([]byte("oauth2:" + secret))
	redacted := sanitizeGitSecret("raw="+secret+" gh="+b64GH+" gl="+b64GL, secret)
	if strings.Contains(redacted, secret) || strings.Contains(redacted, b64GH) || strings.Contains(redacted, b64GL) {
		t.Errorf("sanitizeGitSecret leaked credential: %q", redacted)
	}
	if got := sanitizeGitSecret("plain msg", "  "); got != "plain msg" {
		t.Errorf("sanitizeGitSecret empty secret altered msg: %q", got)
	}

	// Clone/URL/WebURL helpers.
	if err := validateCloneURL(""); err == nil {
		t.Errorf("expected empty clone URL error")
	}
	if err := validateCloneURL("https://github.com/a/b\n.git"); err == nil {
		t.Errorf("expected control char clone URL error")
	}
	if err := validateCloneURL("ftp://github.com/a/b.git"); err == nil {
		t.Errorf("expected unsupported clone URL scheme error")
	}
	for _, bad := range []string{"", "..", "a/b", `a\b`, "-flag"} {
		if err := validateCloneFolderName(bad); err == nil {
			t.Errorf("validateCloneFolderName(%q) expected error", bad)
		}
	}
	if got := deriveFolderNameFromURL("https://github.com/acme/demo.git"); got != "demo" {
		t.Errorf("deriveFolderNameFromURL = %q", got)
	}
	if got := deriveFolderNameFromURL("/just-repo.git"); got != "just-repo" {
		t.Errorf("deriveFolderNameFromURL fallback = %q", got)
	}
	if got := deriveFolderNameFromURL("://bad"); got != "" {
		t.Errorf("deriveFolderNameFromURL invalid = %q", got)
	}
	if got := buildForgeWebURL("", "org/repo"); got != "" {
		t.Errorf("buildForgeWebURL empty base = %q", got)
	}
	if owner, repo := splitForgeFullPath("single"); owner != "" || repo != "single" {
		t.Errorf("splitForgeFullPath(single) = (%q, %q)", owner, repo)
	}
	if inst := buildImplicitInstance(ProviderGitHub, ""); inst.BaseURL != "https://github.com" || inst.APIBaseURL != "https://api.github.com" {
		t.Errorf("buildImplicitInstance(github) = %+v", inst)
	}
	if inst := buildImplicitInstance(ProviderGitLab, ""); inst.BaseURL != "https://gitlab.com" || inst.APIBaseURL != "https://gitlab.com/api/v4" {
		t.Errorf("buildImplicitInstance(gitlab) = %+v", inst)
	}

	// advanced_clone.go and git_sync.go validation helpers.
	if _, err := advCloneExpandTargetDir(""); err == nil {
		t.Errorf("expected empty target dir error")
	}
	if _, err := advCloneExpandTargetDir("bad\x00dir"); err == nil {
		t.Errorf("expected null byte target dir error")
	}
	if homeDir, err := advCloneExpandTargetDir("~"); err != nil || homeDir == "" {
		t.Errorf("advCloneExpandTargetDir(~) = (%q, %v)", homeDir, err)
	}
	if subDir, err := advCloneExpandTargetDir("~/zenit-sub"); err != nil || !strings.HasSuffix(subDir, "zenit-sub") {
		t.Errorf("advCloneExpandTargetDir(~/zenit-sub) = (%q, %v)", subDir, err)
	}
	fileNotDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(fileNotDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := advCloneEnsureParentDir(fileNotDir); err == nil {
		t.Errorf("expected error when parent path is a file")
	}
	nestedNew := filepath.Join(t.TempDir(), "a", "b")
	if err := advCloneEnsureParentDir(nestedNew); err != nil {
		t.Errorf("advCloneEnsureParentDir create nested failed: %v", err)
	}
	for _, bad := range []string{"", "-b", "@", "/a", "a/", ".a", "a.", "a.lock", "a..b", "a@{1}", "a//b", "a b", "a~b"} {
		if err := advCloneValidateBranch(bad); err == nil {
			t.Errorf("advCloneValidateBranch(%q) expected error", bad)
		}
		if err := advCloneValidateTagName(bad); err == nil {
			t.Errorf("advCloneValidateTagName(%q) expected error", bad)
		}
	}
	if !advCloneIsSSHAuthError("Permission denied (publickey).") || advCloneIsSSHAuthError("network timeout") {
		t.Errorf("advCloneIsSSHAuthError mismatch")
	}
	if syncDetermineAuthMode("https://github.com/a/b.git", true) != "pat-https" ||
		syncDetermineAuthMode("git@github.com:a/b.git", true) != "pat-https-fallback" ||
		syncDetermineAuthMode("git@github.com:a/b.git", false) != "ssh" ||
		syncDetermineAuthMode("/local/repo", false) != "anonymous" {
		t.Errorf("syncDetermineAuthMode mismatch")
	}
	if syncAuthUsedForDirect("https://github.com/a/b.git", true) != "pat-https" ||
		syncAuthUsedForDirect("git@github.com:a/b.git", false) != "ssh" ||
		syncAuthUsedForDirect("/local/repo", false) != "anonymous" {
		t.Errorf("syncAuthUsedForDirect mismatch")
	}
	if got := syncSanitizeDisplayRemoteURL("https://user:secret@github.com/a/b.git"); strings.Contains(got, "secret") {
		t.Errorf("syncSanitizeDisplayRemoteURL leaked secret: %q", got)
	}
	if _, err := syncValidateRepoDir(""); err == nil {
		t.Errorf("expected empty repo dir error")
	}
	if _, err := syncValidateRepoDir(fileNotDir); err == nil {
		t.Errorf("expected non-dir repo path error")
	}
	for _, bad := range []string{"", "-r", "a..b", "a/b", "a\x01b"} {
		if err := syncValidateRemoteName(bad); err == nil {
			t.Errorf("syncValidateRemoteName(%q) expected error", bad)
		}
	}
	for _, bad := range []string{"", "-b", "@", "a..b", "a b", "a\x01b"} {
		if err := syncValidateBranchName(bad); err == nil {
			t.Errorf("syncValidateBranchName(%q) expected error", bad)
		}
	}
	if err := syncValidateStartPoint(""); err != nil {
		t.Errorf("syncValidateStartPoint empty unexpected error: %v", err)
	}
	for _, bad := range []string{"-x", "a b", "a\x01b"} {
		if err := syncValidateStartPoint(bad); err == nil {
			t.Errorf("syncValidateStartPoint(%q) expected error", bad)
		}
	}
}

func TestReleasePipelineHelpersAndServicePRMethods(t *testing.T) {
	// release_pipeline.go validation, semver, classification, and changelog helpers.
	if _, err := relPipeValidateRepoDir(""); err == nil {
		t.Errorf("expected relPipeValidateRepoDir empty error")
	}
	notDir := filepath.Join(t.TempDir(), "plain.txt")
	if err := os.WriteFile(notDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := relPipeValidateRepoDir(notDir); err == nil {
		t.Errorf("expected relPipeValidateRepoDir non-dir error")
	}
	for _, bad := range []string{"", "-v1", "/v1", "v1/", ".v1", "v1.", "v1.lock", "v1..2", "v1@{0}", "v1//2", "v1 2", "v1~2"} {
		if err := relPipeValidateTagName(bad); err == nil {
			t.Errorf("relPipeValidateTagName(%q) expected error", bad)
		}
	}
	if err := relPipeValidateTagName("v1.2.3-rc.1"); err != nil {
		t.Errorf("relPipeValidateTagName valid failed: %v", err)
	}
	for _, bad := range []string{"-head", "main branch", "main\x01"} {
		if err := relPipeValidateRef("targetRef", bad); err == nil {
			t.Errorf("relPipeValidateRef(%q) expected error", bad)
		}
	}
	if relPipeClampMaxCommits(0) != relPipeDefaultMaxCommits || relPipeClampMaxCommits(99999) != relPipeMaxCommitsCap || relPipeClampMaxCommits(25) != 25 {
		t.Errorf("relPipeClampMaxCommits mismatch")
	}
	if _, ok := relPipeParseSemver("release-2026"); ok {
		t.Errorf("expected non-semver parse false")
	}
	svPre, ok := relPipeParseSemver("v1.2.3-rc.2")
	if !ok || relPipeNextPrerelease(svPre, "v1.3.0") != "v1.2.3-rc.3" {
		t.Errorf("relPipeNextPrerelease numeric bump mismatch")
	}
	svAlpha, ok := relPipeParseSemver("v1.2.3-beta")
	if !ok || relPipeNextPrerelease(svAlpha, "v1.3.0") != "v1.2.3-beta.1" {
		t.Errorf("relPipeNextPrerelease non-numeric bump mismatch")
	}
	if relPipeHasBreakingBody("") || relPipeHasBreakingBody("normal body") || !relPipeHasBreakingBody("line1\r\nBREAKING-CHANGE: dropped old API") {
		t.Errorf("relPipeHasBreakingBody mismatch")
	}
	groups := relPipeClassifyCommits([]gitops.CommitInfo{
		{Hash: "1111111222", Subject: "feat(api)!: break schema"},
		{Hash: "2222222333", Subject: "security(auth): patch CVE-2026-0001"},
		{Hash: "3333333444", Subject: "feat(ui): add dark toggle"},
		{Hash: "4444444555", Subject: "fix: null deref"},
		{Hash: "5555555666", Subject: "perf: avoid extra alloc"},
		{Hash: "6666666777", Subject: "docs: update guide"},
		{Hash: "7777777888", Subject: "chore: bump deps"},
	})
	if len(groups.Breaking) != 1 || len(groups.Security) != 1 || len(groups.Features) != 1 ||
		len(groups.Fixes) != 1 || len(groups.Refactor) != 1 || len(groups.Docs) != 1 || len(groups.Other) != 1 {
		t.Fatalf("unexpected commit classification counts: %+v", groups)
	}
	// Non-semver fromTag, prerelease fromTag, breaking/feature/fix/other/empty bump recommendations.
	if opts := relPipeComputeBumpOptions("nightly", groups, 7); opts.Recommended != "v0.1.0" {
		t.Errorf("non-semver bump = %+v", opts)
	}
	if opts := relPipeComputeBumpOptions("v1.0.0-rc.1", relPipeCommitGroups{Fixes: groups.Fixes}, 1); opts.Recommended != "v1.0.0" {
		t.Errorf("prerelease fix bump = %+v", opts)
	}
	if opts := relPipeComputeBumpOptions("v1.0.0", relPipeCommitGroups{}, 0); opts.Recommended != "v1.0.1" {
		t.Errorf("empty commits bump = %+v", opts)
	}
	if opts := relPipeComputeBumpOptions("v1.0.0", relPipeCommitGroups{Other: groups.Other}, 1); opts.Recommended != "v1.0.1" {
		t.Errorf("other commits bump = %+v", opts)
	}
	optsSample := VersionBumpOptions{Recommended: "v1.2.0", Patch: "v1.1.1", Minor: "v1.2.0", Major: "v2.0.0", Prerelease: "v1.2.0-rc.1"}
	if relPipeResolveNextTag("v9.9.9", "patch", optsSample) != "v9.9.9" ||
		relPipeResolveNextTag("", "patch", optsSample) != "v1.1.1" ||
		relPipeResolveNextTag("", "minor", optsSample) != "v1.2.0" ||
		relPipeResolveNextTag("", "major", optsSample) != "v2.0.0" ||
		relPipeResolveNextTag("", "rc", optsSample) != "v1.2.0-rc.1" ||
		relPipeResolveNextTag("", "", optsSample) != "v1.2.0" {
		t.Errorf("relPipeResolveNextTag mismatch")
	}
	md := relPipeRenderMarkdown("v2.0.0", "v1.0.0", groups, "https://github.com/acme/app/compare/v1.0.0...v2.0.0")
	for _, want := range []string{"Breaking Changes", "Neue Features", "Fehlerbehebungen", "Sicherheit", "Refactoring & Performance", "Dokumentation", "Sonstige Änderungen", "Vollständiger Vergleich"} {
		if !strings.Contains(md, want) {
			t.Errorf("rendered markdown missing %q", want)
		}
	}
	if got := relPipeFormatChangelogSection("v1.2.0", ""); !strings.HasPrefix(got, "## v1.2.0 (") {
		t.Errorf("empty section = %q", got)
	}
	if got := relPipeFormatChangelogSection("v1.2.0", "## 1.2.0\n- note"); got != "## 1.2.0\n- note" {
		t.Errorf("matching heading altered: %q", got)
	}
	if got := relPipeFormatChangelogSection("1.2.0", "- note"); !strings.Contains(got, "## 1.2.0 (") {
		t.Errorf("missing heading not prepended: %q", got)
	}
	if relPipeHeadingHasTag("## v1.2.0", "") || !relPipeHeadingHasTag("## [1.2.0]: notes", "v1.2.0") || relPipeHeadingHasTag("## v1.2.00", "v1.2.0") {
		t.Errorf("relPipeHeadingHasTag mismatch")
	}
	if relPipeShortSHA("abcdef12345") != "abcdef1" || relPipeShortSHA("abc") != "abc" {
		t.Errorf("relPipeShortSHA mismatch")
	}
	if relPipeNonEmpty("  ", "fb") != "fb" || relPipeNonEmpty("ok", "fb") != "ok" {
		t.Errorf("relPipeNonEmpty mismatch")
	}
	if relPipeProviderLabel(ProviderGitHub) != "GitHub" || relPipeProviderLabel(ProviderGitLab) != "GitLab" || relPipeProviderLabel("other") != "Git-Forge" {
		t.Errorf("relPipeProviderLabel mismatch")
	}

	// Service.GetPullRequestState, GetLatestBranchPipeline, EnableAutoMergeForPR, CreatePRForWorktree.
	ctx := context.Background()
	var mergeAttempts atomic.Int32
	var mergeMode atomic.Value
	mergeMode.Store("retry-once")
	var cancelOnMerge atomic.Value
	var existingPR atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.EscapedPath()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && p == "/api/v4/projects/acme%2Fapp/merge_requests/12":
			_, _ = w.Write([]byte(`{"iid":12,"state":"merged","title":"Done","source_branch":"feat/x","target_branch":"main"}`))
		case r.Method == http.MethodGet && p == "/api/v4/projects/acme%2Fapp/pipelines":
			_, _ = w.Write([]byte(`[{"id":41,"ref":"feat/x","status":"success","web_url":"https://gl/p/41"},{"id":40,"ref":"main","status":"failed","web_url":"https://gl/p/40"}]`))
		case r.Method == http.MethodPut && p == "/api/v4/projects/acme%2Fapp/merge_requests/12/merge":
			n := mergeAttempts.Add(1)
			mode, _ := mergeMode.Load().(string)
			if mode == "forbidden" {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"message":"403 Forbidden"}`))
				return
			}
			if mode == "cancel-after-first" {
				if fn, ok := cancelOnMerge.Load().(context.CancelFunc); ok && fn != nil {
					fn()
				}
				w.WriteHeader(http.StatusMethodNotAllowed)
				_, _ = w.Write([]byte(`{"message":"Branch cannot be merged"}`))
				return
			}
			if mode == "retry-once" && n == 1 {
				w.WriteHeader(http.StatusMethodNotAllowed)
				_, _ = w.Write([]byte(`{"message":"Branch cannot be merged"}`))
				return
			}
			_, _ = w.Write([]byte(`{"iid":12,"state":"merged"}`))
		case r.Method == http.MethodGet && p == "/api/v4/projects/acme%2Fapp/merge_requests":
			if existingPR.Load() {
				_, _ = w.Write([]byte(`[{"iid":77,"title":"Existing","state":"opened","source_branch":"feat/pr","target_branch":"main"}]`))
				return
			}
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodPost && p == "/api/v4/projects/acme%2Fapp/merge_requests":
			_, _ = w.Write([]byte(`{"iid":88,"title":"New MR","state":"opened","source_branch":"feat/pr","target_branch":"main"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inst, err := svc.Store().Add(InstanceConfig{
		Name:     "Mock GitLab",
		Provider: ProviderGitLab,
		BaseURL:  srv.URL,
		Token:    "glpat_pr_methods_test",
	})
	if err != nil {
		t.Fatal(err)
	}

	// ResolveClient with explicit instanceID + fullPathOverride and missing instanceID.
	if _, _, err := svc.ResolveClient(ctx, "", "missing-id", ""); err == nil {
		t.Errorf("expected ResolveClient missing-id error")
	}
	if _, det, err := svc.ResolveClient(ctx, "", inst.ID, "acme/app"); err != nil || !det.Detected || det.Owner != "acme" || det.Repo != "app" {
		t.Fatalf("ResolveClient explicit failed: det=%+v err=%v", det, err)
	}
	if _, det, err := svc.ResolveClient(ctx, "", inst.ID, ""); err != nil || det.Detected {
		t.Fatalf("ResolveClient without repo/fullPath expected Detected=false: det=%+v err=%v", det, err)
	}

	// Create local git repo pointing at srv.URL/acme/app.git so ResolveClient matches inst.
	repoDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "svc-repo"), "origin", srv.URL+"/acme/app.git")
	syncTestConfigIdentity(t, repoDir)
	syncTestWriteFile(t, repoDir, "README.md", "# test\n")
	syncTestRunGit(t, repoDir, "add", "README.md")
	syncTestRunGit(t, repoDir, "commit", "-m", "init")

	state, err := svc.GetPullRequestState(ctx, repoDir, 12)
	if err != nil || state != "merged" {
		t.Fatalf("GetPullRequestState = (%q, %v), want (merged, nil)", state, err)
	}

	pipe, err := svc.GetLatestBranchPipeline(ctx, repoDir, "FEAT/X")
	if err != nil || pipe == nil || pipe.ID != "41" {
		t.Fatalf("GetLatestBranchPipeline(FEAT/X) = (%+v, %v)", pipe, err)
	}
	missingPipe, err := svc.GetLatestBranchPipeline(ctx, repoDir, "no-such-branch")
	if err != nil || missingPipe != nil {
		t.Fatalf("GetLatestBranchPipeline(missing) = (%+v, %v)", missingPipe, err)
	}

	// EnableAutoMergeForPR retries once on 405 then succeeds.
	if err := svc.EnableAutoMergeForPR(ctx, repoDir, 12, true); err != nil {
		t.Fatalf("EnableAutoMergeForPR retry-once failed: %v", err)
	}
	if mergeAttempts.Load() != 2 {
		t.Errorf("expected 2 merge attempts, got %d", mergeAttempts.Load())
	}

	// Non-retryable 403 returns immediately.
	mergeMode.Store("forbidden")
	if err := svc.EnableAutoMergeForPR(ctx, repoDir, 12, false); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("expected immediate 403 error, got: %v", err)
	}

	// Canceled context during retry backoff returns ctx.Err().
	mergeAttempts.Store(0)
	mergeMode.Store("cancel-after-first")
	cancelCtx, cancel := context.WithCancel(ctx)
	cancelOnMerge.Store(cancel)
	if err := svc.EnableAutoMergeForPR(cancelCtx, repoDir, 12, false); !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got: %v", err)
	}
	cancel()

	// CreatePRForWorktree with local bare remote matching a separate instance is unnecessary for error path,
	// verify duplicate-PR path via smart HTTP server.
	projectRoot := t.TempDir()
	advCloneTestSeedBareRepo(t, projectRoot, "acme/app.git")
	var auths []string
	var mu sync.Mutex
	gitHTTP := advCloneTestNewSmartHTTPHandler(t, projectRoot, &auths, &mu)
	combinedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v4/") {
			srv.Config.Handler.ServeHTTP(w, r)
			return
		}
		gitHTTP.ServeHTTP(w, r)
	}))
	defer combinedSrv.Close()

	combInst, err := svc.Store().Add(InstanceConfig{
		Name:     "Combined GitLab",
		Provider: ProviderGitLab,
		BaseURL:  combinedSrv.URL,
		Token:    "glpat_combined_pr_test",
	})
	if err != nil {
		t.Fatal(err)
	}
	prRepoDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "pr-repo"), "origin", combinedSrv.URL+"/acme/app.git")
	syncTestConfigIdentity(t, prRepoDir)
	syncTestWriteFile(t, prRepoDir, "README.md", "# pr\n")
	syncTestRunGit(t, prRepoDir, "add", "README.md")
	syncTestRunGit(t, prRepoDir, "commit", "-m", "feat: pr")
	syncTestRunGit(t, prRepoDir, "checkout", "-b", "feat/pr")

	// Existing open PR returned instead of creating duplicate.
	existingPR.Store(true)
	pr, err := svc.CreatePRForWorktree(ctx, prRepoDir, "main", "", "Existing PR", "body", false)
	if err != nil || pr.Number != 77 {
		t.Fatalf("CreatePRForWorktree existing = (%+v, %v), want #77 (inst=%s)", pr, err, combInst.ID)
	}

	// No existing open PR -> creates a new MR.
	existingPR.Store(false)
	createdPR, err := svc.CreatePRForWorktree(ctx, prRepoDir, "main", "feat/pr", "New MR", "body", true)
	if err != nil || createdPR.Number != 88 {
		t.Fatalf("CreatePRForWorktree create = (%+v, %v), want #88", createdPR, err)
	}
}
