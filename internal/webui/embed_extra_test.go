package webui

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func extraTestFS() fstest.MapFS {
	return fstest.MapFS{
		"index.html":                   {Data: []byte("<!doctype html><html><body>zenit-extra</body></html>")},
		"sw.js":                        {Data: []byte("self.addEventListener('fetch', () => {});")},
		"sub/sw.js":                    {Data: []byte("console.log('nested sw');")},
		"manifest.webmanifest":         {Data: []byte(`{"name":"Zenit Ops"}`)},
		"sub/manifest.webmanifest":     {Data: []byte(`{"name":"Nested"}`)},
		"sub/index.html":               {Data: []byte("<!doctype html><html><body>nested</body></html>")},
		"main-ABCD1234.js":             {Data: []byte("console.log('main');")},
		"styles-XYZ98765.css":          {Data: []byte("body{margin:0}")},
		"assets/font-AbCd_12-34.woff2": {Data: []byte("wOF2")},
		"assets/font-AbCd1234.woff":    {Data: []byte("wOFF")},
		"assets/logo-AbCd1234.svg":     {Data: []byte("<svg xmlns='http://www.w3.org/2000/svg'></svg>")},
		"assets/hero-AbCd1234.png":     {Data: []byte("\x89PNG\r\n\x1a\n")},
		"assets/banner-AbCd1234.webp":  {Data: []byte("RIFF\x00\x00\x00\x00WEBP")},
		"assets/short-1234567.js":      {Data: []byte("console.log('short');")},
		"assets/plain.js":              {Data: []byte("console.log('plain');")},
		"assets/notes-AbCd1234.txt":    {Data: []byte("plain text notes")},
		"icons/icon.svg":               {Data: []byte("<svg></svg>")},
		"icons/nested/icon.png":        {Data: []byte("\x89PNG\r\n\x1a\n")},
	}
}

type statErrFS struct {
	base   fs.FS
	target string
	err    error
}

func (s statErrFS) Open(name string) (fs.File, error) {
	f, err := s.base.Open(name)
	if err != nil {
		return nil, err
	}
	if name == s.target {
		return statErrFile{File: f, err: s.err}, nil
	}
	return f, nil
}

type statErrFile struct {
	fs.File
	err error
}

func (f statErrFile) Stat() (fs.FileInfo, error) {
	return nil, f.err
}

func TestExtraEmbeddedHandler(t *testing.T) {
	h := Handler()

	for _, tc := range []struct {
		name   string
		method string
		path   string
	}{
		{name: "GET root", method: http.MethodGet, path: "/"},
		{name: "HEAD root", method: http.MethodHead, path: "/"},
		{name: "GET spa route", method: http.MethodGet, path: "/settings/nonexistent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			switch rec.Code {
			case http.StatusOK:
				if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
					t.Errorf("%s %s Content-Type = %q, want text/html prefix", tc.method, tc.path, got)
				}
				if got := rec.Header().Get("Cache-Control"); got != "no-cache, must-revalidate" {
					t.Errorf("%s %s Cache-Control = %q, want %q", tc.method, tc.path, got, "no-cache, must-revalidate")
				}
				if tc.method == http.MethodHead && rec.Body.Len() != 0 {
					t.Errorf("HEAD %s body len = %d, want 0", tc.path, rec.Body.Len())
				}
				if tc.method == http.MethodGet && rec.Body.Len() == 0 {
					t.Errorf("GET %s returned empty body", tc.path)
				}
			case http.StatusServiceUnavailable:
				if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/plain") {
					t.Errorf("%s %s Content-Type = %q, want text/plain prefix", tc.method, tc.path, got)
				}
				if tc.method == http.MethodHead && rec.Body.Len() != 0 {
					t.Errorf("HEAD %s body len = %d, want 0", tc.path, rec.Body.Len())
				}
			default:
				t.Fatalf("%s %s status = %d, want 200 or 503", tc.method, tc.path, rec.Code)
			}
		})
	}
}

func TestExtraCacheControlHeaders(t *testing.T) {
	h := newHandler(extraTestFS())
	const immutable = "public, max-age=31536000, immutable"

	tests := []struct {
		path    string
		wantCC  string
		wantSWA string
	}{
		{path: "/", wantCC: "no-cache, must-revalidate"},
		{path: "/index.html", wantCC: "no-cache, must-revalidate"},
		{path: "/repos/zenit/chats", wantCC: "no-cache, must-revalidate"},
		{path: "/sw.js", wantCC: "no-cache", wantSWA: "/"},
		{path: "/sub/sw.js", wantCC: "", wantSWA: ""},
		{path: "/manifest.webmanifest", wantCC: "no-cache"},
		{path: "/sub/manifest.webmanifest", wantCC: ""},
		{path: "/main-ABCD1234.js", wantCC: immutable},
		{path: "/styles-XYZ98765.css", wantCC: immutable},
		{path: "/assets/font-AbCd_12-34.woff2", wantCC: immutable},
		{path: "/assets/font-AbCd1234.woff", wantCC: immutable},
		{path: "/assets/logo-AbCd1234.svg", wantCC: immutable},
		{path: "/assets/hero-AbCd1234.png", wantCC: immutable},
		{path: "/assets/banner-AbCd1234.webp", wantCC: immutable},
		{path: "/assets/short-1234567.js", wantCC: ""},
		{path: "/assets/plain.js", wantCC: ""},
		{path: "/assets/notes-AbCd1234.txt", wantCC: ""},
		{path: "/icons/icon.svg", wantCC: ""},
	}

	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", tc.path, rec.Code)
			}
			if got := rec.Header().Get("Cache-Control"); got != tc.wantCC {
				t.Errorf("GET %s Cache-Control = %q, want %q", tc.path, got, tc.wantCC)
			}
			if got := rec.Header().Get("Service-Worker-Allowed"); got != tc.wantSWA {
				t.Errorf("GET %s Service-Worker-Allowed = %q, want %q", tc.path, got, tc.wantSWA)
			}
		})
	}
}

func TestExtraNestedIndexDelegatedToFileServer(t *testing.T) {
	h := newHandler(extraTestFS())

	req := httptest.NewRequest(http.MethodGet, "/sub/index.html", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusMovedPermanently {
		t.Fatalf("GET /sub/index.html status = %d, want %d", rec.Code, http.StatusMovedPermanently)
	}
	if got := rec.Header().Get("Cache-Control"); got != "" {
		t.Errorf("GET /sub/index.html Cache-Control = %q, want empty", got)
	}
	if got := rec.Header().Get("Location"); got != "./" {
		t.Errorf("GET /sub/index.html Location = %q, want %q", got, "./")
	}
}

func TestExtraSPAFallback(t *testing.T) {
	h := newHandler(extraTestFS())

	routes := []string{
		"/cockpit/overview",
		"/repos/123/chats/abc",
		"/settings/profile/",
		"//cockpit//",
		"/icons",
		"/icons/",
		"/icons/nested",
		"/assets",
		"/.",
		".",
	}

	for _, route := range routes {
		t.Run(route, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.URL.Path = route
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %q status = %d, want 200 (Location=%q)", route, rec.Code, rec.Header().Get("Location"))
			}
			if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
				t.Errorf("GET %q Content-Type = %q, want text/html prefix", route, got)
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-cache, must-revalidate" {
				t.Errorf("GET %q Cache-Control = %q, want %q", route, got, "no-cache, must-revalidate")
			}
			if !strings.Contains(rec.Body.String(), "zenit-extra") {
				t.Errorf("GET %q body = %q, expected index.html content", route, rec.Body.String())
			}
		})
	}
}

func TestExtraMIMETypes(t *testing.T) {
	h := newHandler(extraTestFS())

	strict := []struct {
		path       string
		wantPrefix string
	}{
		{path: "/", wantPrefix: "text/html; charset=utf-8"},
		{path: "/main-ABCD1234.js", wantPrefix: "text/javascript"},
		{path: "/sw.js", wantPrefix: "text/javascript"},
		{path: "/styles-XYZ98765.css", wantPrefix: "text/css"},
		{path: "/assets/logo-AbCd1234.svg", wantPrefix: "image/svg+xml"},
		{path: "/assets/hero-AbCd1234.png", wantPrefix: "image/png"},
		{path: "/assets/banner-AbCd1234.webp", wantPrefix: "image/webp"},
		{path: "/assets/notes-AbCd1234.txt", wantPrefix: "text/plain"},
	}

	for _, tc := range strict {
		t.Run(tc.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", tc.path, rec.Code)
			}
			got := rec.Header().Get("Content-Type")
			if !strings.HasPrefix(got, tc.wantPrefix) {
				t.Errorf("GET %s Content-Type = %q, want prefix %q", tc.path, got, tc.wantPrefix)
			}
		})
	}

	for _, tc := range []struct {
		path    string
		allowed []string
	}{
		{path: "/manifest.webmanifest", allowed: []string{"application/manifest+json", "application/json", "text/plain"}},
		{path: "/assets/font-AbCd_12-34.woff2", allowed: []string{"font/woff2", "application/font-woff2", "application/octet-stream"}},
		{path: "/assets/font-AbCd1234.woff", allowed: []string{"font/woff", "application/font-woff", "application/octet-stream"}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", tc.path, rec.Code)
			}
			got := rec.Header().Get("Content-Type")
			matched := false
			for _, prefix := range tc.allowed {
				if strings.HasPrefix(got, prefix) {
					matched = true
					break
				}
			}
			if !matched {
				t.Errorf("GET %s Content-Type = %q, want one of prefixes %v", tc.path, got, tc.allowed)
			}
		})
	}
}

func TestExtraMissingAssets(t *testing.T) {
	t.Run("falls back to index when index exists", func(t *testing.T) {
		h := newHandler(extraTestFS())
		for _, missing := range []string{
			"/missing-ABCD1234.js",
			"/assets/missing.png",
			"/favicon.ico",
		} {
			req := httptest.NewRequest(http.MethodGet, missing, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", missing, rec.Code)
			}
			if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
				t.Errorf("GET %s Content-Type = %q, want text/html prefix", missing, got)
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-cache, must-revalidate" {
				t.Errorf("GET %s Cache-Control = %q, want %q", missing, got, "no-cache, must-revalidate")
			}
			if !strings.Contains(rec.Body.String(), "zenit-extra") {
				t.Errorf("GET %s body = %q, want index fallback", missing, rec.Body.String())
			}
		}
	})

	t.Run("returns 503 with message when index missing", func(t *testing.T) {
		h := newHandler(fstest.MapFS{
			"sw.js": {Data: []byte("self.addEventListener('fetch', () => {});")},
		})

		req := httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
		}
		if got := rec.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
			t.Errorf("Content-Type = %q, want %q", got, "text/plain; charset=utf-8")
		}
		if got := rec.Body.String(); !strings.Contains(got, "not built yet") {
			t.Errorf("body = %q, want build hint", got)
		}

		// Existing static asset still serves even when index.html is absent.
		swReq := httptest.NewRequest(http.MethodGet, "/sw.js", nil)
		swRec := httptest.NewRecorder()
		h.ServeHTTP(swRec, swReq)
		if swRec.Code != http.StatusOK {
			t.Fatalf("GET /sw.js status = %d, want 200", swRec.Code)
		}
		if got := swRec.Header().Get("Service-Worker-Allowed"); got != "/" {
			t.Errorf("GET /sw.js Service-Worker-Allowed = %q, want /", got)
		}
	})
}

func TestExtraTraversalRejection(t *testing.T) {
	parent := fstest.MapFS{
		"secret.txt":      {Data: []byte("TOP-SECRET")},
		"dist/index.html": {Data: []byte("<!doctype html><html><body>public-spa</body></html>")},
		"dist/sw.js":      {Data: []byte("self.addEventListener('fetch', () => {});")},
	}
	sub, err := fs.Sub(parent, "dist")
	if err != nil {
		t.Fatalf("fs.Sub: %v", err)
	}
	h := newHandler(sub)

	attempts := []string{
		"/../secret.txt",
		"/../../secret.txt",
		"/icons/../../secret.txt",
		"/..%2fsecret.txt",
		"/%2e%2e/secret.txt",
		"/../dist/sw.js",
		"/..",
		"/../../etc/passwd",
		"/a/b/../../../etc/passwd",
	}

	for _, rawPath := range attempts {
		t.Run(rawPath, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, rawPath, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if strings.Contains(rec.Body.String(), "TOP-SECRET") {
				t.Fatalf("GET %s leaked secret.txt content", rawPath)
			}
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200 SPA fallback", rawPath, rec.Code)
			}
			if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
				t.Errorf("GET %s Content-Type = %q, want text/html prefix", rawPath, got)
			}
			if !strings.Contains(rec.Body.String(), "public-spa") {
				t.Errorf("GET %s body = %q, want public index fallback", rawPath, rec.Body.String())
			}
		})
	}
}

func TestExtraStatErrorFallsBackToIndex(t *testing.T) {
	h := newHandler(statErrFS{
		base: fstest.MapFS{
			"index.html": {Data: []byte("<!doctype html><html><body>zenit-extra</body></html>")},
			"broken.js":  {Data: []byte("console.log('broken');")},
		},
		target: "broken.js",
		err:    errors.New("stat failed"),
	})

	req := httptest.NewRequest(http.MethodGet, "/broken.js", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /broken.js status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Errorf("GET /broken.js Content-Type = %q, want text/html prefix", got)
	}
	if !strings.Contains(rec.Body.String(), "zenit-extra") {
		t.Errorf("GET /broken.js body = %q, want index fallback", rec.Body.String())
	}
}

func TestExtraHEADRequests(t *testing.T) {
	t.Run("with index", func(t *testing.T) {
		h := newHandler(extraTestFS())

		tests := []struct {
			path    string
			wantCC  string
			wantSWA string
			wantCT  string
		}{
			{path: "/", wantCC: "no-cache, must-revalidate", wantCT: "text/html"},
			{path: "/index.html", wantCC: "no-cache, must-revalidate", wantCT: "text/html"},
			{path: "/cockpit", wantCC: "no-cache, must-revalidate", wantCT: "text/html"},
			{path: "/sw.js", wantCC: "no-cache", wantSWA: "/", wantCT: "text/javascript"},
			{path: "/manifest.webmanifest", wantCC: "no-cache"},
			{path: "/main-ABCD1234.js", wantCC: "public, max-age=31536000, immutable", wantCT: "text/javascript"},
			{path: "/icons/icon.svg", wantCC: "", wantCT: "image/svg+xml"},
		}

		for _, tc := range tests {
			t.Run(tc.path, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodHead, tc.path, nil)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)

				if rec.Code != http.StatusOK {
					t.Fatalf("HEAD %s status = %d, want 200", tc.path, rec.Code)
				}
				if rec.Body.Len() != 0 {
					t.Errorf("HEAD %s body len = %d, want 0", tc.path, rec.Body.Len())
				}
				if got := rec.Header().Get("Cache-Control"); got != tc.wantCC {
					t.Errorf("HEAD %s Cache-Control = %q, want %q", tc.path, got, tc.wantCC)
				}
				if got := rec.Header().Get("Service-Worker-Allowed"); got != tc.wantSWA {
					t.Errorf("HEAD %s Service-Worker-Allowed = %q, want %q", tc.path, got, tc.wantSWA)
				}
				if tc.wantCT != "" {
					if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, tc.wantCT) {
						t.Errorf("HEAD %s Content-Type = %q, want prefix %q", tc.path, got, tc.wantCT)
					}
				}
			})
		}
	})

	t.Run("without index returns 503 empty body", func(t *testing.T) {
		h := newHandler(fstest.MapFS{})

		for _, path := range []string{"/", "/index.html", "/cockpit"} {
			t.Run(path, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodHead, path, nil)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)

				if rec.Code != http.StatusServiceUnavailable {
					t.Fatalf("HEAD %s status = %d, want %d", path, rec.Code, http.StatusServiceUnavailable)
				}
				if rec.Body.Len() != 0 {
					t.Errorf("HEAD %s body len = %d, want 0", path, rec.Body.Len())
				}
				if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/plain") {
					t.Errorf("HEAD %s Content-Type = %q, want text/plain prefix", path, got)
				}
			})
		}
	})
}
