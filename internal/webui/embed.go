package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"
)

//go:embed all:dist
var embeddedFiles embed.FS

var hashedAssetPattern = regexp.MustCompile(`-[A-Za-z0-9_-]{8,}\.(js|css|woff2?|svg|png|webp)$`)

// Handler returns an http.Handler serving the embedded Angular SPA
// with client-side route fallback to index.html and PWA headers.
func Handler() http.Handler {
	sub, err := fs.Sub(embeddedFiles, "dist")
	if err != nil {
		return http.NotFoundHandler()
	}
	return newHandler(sub)
}

func newHandler(sub fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if reqPath == "" || reqPath == "." || reqPath == "index.html" {
			serveIndex(w, r, sub)
			return
		}

		// Check if exact static asset exists
		if f, err := sub.Open(reqPath); err == nil {
			info, statErr := f.Stat()
			_ = f.Close()
			if statErr == nil && !info.IsDir() {
				switch {
				case reqPath == "sw.js":
					w.Header().Set("Cache-Control", "no-cache")
					w.Header().Set("Service-Worker-Allowed", "/")
				case reqPath == "manifest.webmanifest":
					w.Header().Set("Cache-Control", "no-cache")
				case hashedAssetPattern.MatchString(reqPath):
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		// SPA fallback to index.html for Angular routes
		serveIndex(w, r, sub)
	})
}

func serveIndex(w http.ResponseWriter, r *http.Request, sub fs.FS) {
	indexBytes, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		if r.Method != http.MethodHead {
			_, _ = w.Write([]byte("Zenit Ops frontend assets not built yet. Run ./build.sh or make build."))
		}
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, must-revalidate")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(indexBytes)
	}
}
