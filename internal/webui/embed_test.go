package webui

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func testFS() fstest.MapFS {
	return fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html><html><body>zenit</body></html>")},
		"sw.js":                {Data: []byte("self.addEventListener('fetch', () => {});")},
		"manifest.webmanifest": {Data: []byte(`{"name":"Zenit Ops"}`)},
		"main-ABCD1234.js":     {Data: []byte("console.log('main');")},
		"styles-XYZ98765.css":  {Data: []byte("body{margin:0}")},
		"icons/icon.svg":       {Data: []byte("<svg></svg>")},
	}
}

func TestHandlerIndexAndSPAFallbackHeaders(t *testing.T) {
	h := newHandler(testFS())

	for _, reqPath := range []string{"/", "/index.html", "/cockpit"} {
		t.Run(reqPath, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, reqPath, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want %d (Location=%q)", reqPath, rec.Code, http.StatusOK, rec.Header().Get("Location"))
			}
			if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
				t.Errorf("GET %s Content-Type = %q, want text/html prefix", reqPath, got)
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-cache, must-revalidate" {
				t.Errorf("GET %s Cache-Control = %q, want %q", reqPath, got, "no-cache, must-revalidate")
			}
			if !strings.Contains(rec.Body.String(), "zenit") {
				t.Errorf("GET %s body = %q, expected index.html content", reqPath, rec.Body.String())
			}
		})
	}
}

func TestHandlerAssetCacheHeaders(t *testing.T) {
	h := newHandler(testFS())

	t.Run("sw.js", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/sw.js", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("Cache-Control = %q, want %q", got, "no-cache")
		}
		if got := rec.Header().Get("Service-Worker-Allowed"); got != "/" {
			t.Errorf("Service-Worker-Allowed = %q, want %q", got, "/")
		}
	})

	t.Run("manifest.webmanifest", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/manifest.webmanifest", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("Cache-Control = %q, want %q", got, "no-cache")
		}
	})

	for _, assetPath := range []string{"/main-ABCD1234.js", "/styles-XYZ98765.css"} {
		t.Run(assetPath, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, assetPath, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", assetPath, rec.Code)
			}
			wantCC := "public, max-age=31536000, immutable"
			if got := rec.Header().Get("Cache-Control"); got != wantCC {
				t.Errorf("GET %s Cache-Control = %q, want %q", assetPath, got, wantCC)
			}
		})
	}

	t.Run("unhashed asset", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/icons/icon.svg", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "" {
			t.Errorf("Cache-Control = %q, want empty", got)
		}
	})
}

func TestHandlerMissingIndexReturns503(t *testing.T) {
	h := newHandler(fstest.MapFS{})

	for _, reqPath := range []string{"/", "/index.html", "/cockpit"} {
		t.Run(reqPath, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, reqPath, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("GET %s status = %d, want %d", reqPath, rec.Code, http.StatusServiceUnavailable)
			}
			if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/plain") {
				t.Errorf("GET %s Content-Type = %q, want text/plain prefix", reqPath, got)
			}
		})
	}
}

func TestEmbeddedIndexHTMLStrictCSPCompatible(t *testing.T) {
	raw, err := fs.ReadFile(embeddedFiles, "dist/index.html")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			t.Skip("embedded dist/index.html not built yet")
		}
		t.Fatalf("read embedded dist/index.html: %v", err)
	}
	html := string(raw)
	if !strings.Contains(html, `rel="stylesheet"`) {
		t.Error("expected embedded dist/index.html to contain a stylesheet link")
	}
	if strings.Contains(html, "data-beasties-media") {
		t.Error("embedded dist/index.html must not contain data-beasties-media (blocked by strict script-src 'self' CSP)")
	}
	if strings.Contains(html, `media="print"`) {
		t.Error("embedded dist/index.html must not defer stylesheets with media=\"print\"")
	}
	scriptPattern := regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`)
	srcAttrPattern := regexp.MustCompile(`(?i)\bsrc\s*=`)
	for _, match := range scriptPattern.FindAllStringSubmatch(html, -1) {
		attrs, body := match[1], match[2]
		if !srcAttrPattern.MatchString(attrs) {
			t.Errorf("embedded dist/index.html contains inline <script> without src attribute: %s", match[0])
		}
		if strings.TrimSpace(body) != "" {
			t.Errorf("embedded dist/index.html contains non-empty <script> body: %q", body)
		}
	}
}
