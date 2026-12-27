package server

import (
	"bufio"
	"compress/gzip"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

var gzipWriterPool = sync.Pool{
	New: func() any {
		gw, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return gw
	},
}

// GzipMiddleware compresses eligible HTTP responses using pooled gzip.BestSpeed writers
// while bypassing streaming, WebSocket, range, HEAD, and already-compressed responses.
func GzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addVaryHeader(w.Header(), "Accept-Encoding")

		if shouldSkipGzipRequest(r) {
			next.ServeHTTP(w, r)
			return
		}

		grw := &gzipResponseWriter{ResponseWriter: w}
		defer grw.close()
		next.ServeHTTP(grw, r)
		grw.flushPendingHeader()
	})
}

func shouldSkipGzipRequest(r *http.Request) bool {
	if !acceptsGzip(r) {
		return true
	}
	if r.Method == http.MethodHead {
		return true
	}
	if r.URL.Path == "/api/events/stream" || r.URL.Path == "/api/events/ws" || strings.HasSuffix(r.URL.Path, "/ws") {
		return true
	}
	if r.Header.Get("Upgrade") != "" {
		return true
	}
	if r.Header.Get("Range") != "" {
		return true
	}
	return false
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(strings.Join(r.Header.Values("Accept-Encoding"), ","), ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		token, params, _ := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(token), "gzip") {
			continue
		}
		q := 1.0
		for _, param := range strings.Split(params, ";") {
			k, v, ok := strings.Cut(param, "=")
			if !ok || !strings.EqualFold(strings.TrimSpace(k), "q") {
				continue
			}
			if parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				q = parsed
			}
		}
		return q > 0
	}
	return false
}

func addVaryHeader(h http.Header, value string) {
	for _, existing := range h.Values("Vary") {
		for _, token := range strings.Split(existing, ",") {
			if strings.EqualFold(strings.TrimSpace(token), value) {
				return
			}
		}
	}
	h.Add("Vary", value)
}

func isUncompressibleContentType(contentType string) bool {
	if contentType == "" {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType, _, _ = strings.Cut(contentType, ";")
	}
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	switch {
	case mediaType == "text/event-stream",
		strings.HasPrefix(mediaType, "image/"),
		strings.HasPrefix(mediaType, "video/"),
		strings.HasPrefix(mediaType, "audio/"),
		mediaType == "font/woff2",
		mediaType == "application/octet-stream",
		mediaType == "application/zip",
		mediaType == "application/gzip":
		return true
	default:
		return false
	}
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gz            *gzip.Writer
	decided       bool
	pendingStatus int
	hijacked      bool
}

func (g *gzipResponseWriter) WriteHeader(code int) {
	if g.decided || g.hijacked || g.pendingStatus != 0 {
		return
	}
	if code >= 100 && code < 200 {
		g.ResponseWriter.WriteHeader(code)
		return
	}
	if code == http.StatusNoContent || code == http.StatusNotModified {
		g.decided = true
		g.pendingStatus = 0
		g.ResponseWriter.WriteHeader(code)
		return
	}
	if g.Header().Get("Content-Encoding") != "" || isUncompressibleContentType(g.Header().Get("Content-Type")) {
		g.decided = true
		g.pendingStatus = 0
		g.ResponseWriter.WriteHeader(code)
		return
	}
	// Defer final decision until first Write so empty responses and sniffed binary types avoid gzip.
	g.pendingStatus = code
}

func (g *gzipResponseWriter) decide(sniff []byte) {
	if g.decided || g.hijacked {
		return
	}
	g.decided = true
	status := g.pendingStatus
	if status == 0 {
		status = http.StatusOK
	}
	g.pendingStatus = 0

	h := g.Header()
	if h.Get("Content-Encoding") != "" {
		g.ResponseWriter.WriteHeader(status)
		return
	}

	ct := h.Get("Content-Type")
	if ct == "" && len(sniff) > 0 {
		ct = http.DetectContentType(sniff)
	}
	if isUncompressibleContentType(ct) {
		g.ResponseWriter.WriteHeader(status)
		return
	}

	if h.Get("Content-Type") == "" && ct != "" {
		h.Set("Content-Type", ct)
	}
	h.Set("Content-Encoding", "gzip")
	h.Del("Content-Length")

	gw := gzipWriterPool.Get().(*gzip.Writer)
	gw.Reset(g.ResponseWriter)
	g.gz = gw
	g.ResponseWriter.WriteHeader(status)
}

func (g *gzipResponseWriter) Write(p []byte) (int, error) {
	if g.hijacked {
		return 0, http.ErrHijacked
	}
	if !g.decided {
		if len(p) == 0 {
			return 0, nil
		}
		g.decide(p)
	}
	if g.gz != nil {
		return g.gz.Write(p)
	}
	return g.ResponseWriter.Write(p)
}

func (g *gzipResponseWriter) Flush() {
	if g.hijacked {
		return
	}
	if !g.decided {
		g.decided = true
		if g.pendingStatus != 0 {
			status := g.pendingStatus
			g.pendingStatus = 0
			g.ResponseWriter.WriteHeader(status)
		}
	}
	if g.gz != nil {
		_ = g.gz.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (g *gzipResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := g.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("underlying ResponseWriter does not implement http.Hijacker")
	}
	conn, rw, err := hj.Hijack()
	if err == nil {
		g.hijacked = true
	}
	return conn, rw, err
}

func (g *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return g.ResponseWriter
}

func (g *gzipResponseWriter) flushPendingHeader() {
	if g.hijacked || g.decided || g.pendingStatus == 0 {
		return
	}
	g.decided = true
	status := g.pendingStatus
	g.pendingStatus = 0
	g.ResponseWriter.WriteHeader(status)
}

func (g *gzipResponseWriter) close() {
	if g.gz == nil {
		return
	}
	gw := g.gz
	g.gz = nil
	if !g.hijacked {
		_ = gw.Close()
	}
	gw.Reset(io.Discard)
	gzipWriterPool.Put(gw)
}
