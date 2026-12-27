package server

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

type hijackFlushRecorder struct {
	*httptest.ResponseRecorder
	flushed  int
	hijacked bool
}

func (h *hijackFlushRecorder) Flush() {
	h.flushed++
	h.ResponseRecorder.Flush()
}

func (h *hijackFlushRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h.hijacked = true
	client, server := net.Pipe()
	_ = client.Close()
	return server, bufio.NewReadWriter(bufio.NewReader(server), bufio.NewWriter(server)), nil
}

func TestGzipMiddlewareCompressesJSON(t *testing.T) {
	body := `{"status":"ok","items":["alpha","beta","gamma","delta","alpha","beta","gamma"]}`
	h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		_, _ = io.WriteString(w, body)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
		t.Errorf("Vary = %q, want %q", got, "Accept-Encoding")
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want %q", got, "gzip")
	}
	if got := rec.Header().Get("Content-Length"); got != "" {
		t.Errorf("Content-Length = %q, want empty", got)
	}

	gr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("gzip.NewReader failed: %v", err)
	}
	defer gr.Close()

	decompressed, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("reading gzip body failed: %v", err)
	}
	if string(decompressed) != body {
		t.Errorf("decompressed body = %q, want %q", string(decompressed), body)
	}
}

func TestGzipMiddlewareWithoutAcceptEncoding(t *testing.T) {
	body := `{"hello":"world"}`
	h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))

	for _, ae := range []string{"", "identity", "gzip;q=0"} {
		req := httptest.NewRequest(http.MethodGet, "/api/hello", nil)
		if ae != "" {
			req.Header.Set("Accept-Encoding", ae)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
			t.Errorf("AE=%q Vary = %q, want %q", ae, got, "Accept-Encoding")
		}
		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Errorf("AE=%q Content-Encoding = %q, want empty", ae, got)
		}
		if rec.Body.String() != body {
			t.Errorf("AE=%q body = %q, want %q", ae, rec.Body.String(), body)
		}
	}
}

func TestGzipMiddlewareBypassSSEAndFlush(t *testing.T) {
	for _, tc := range []struct {
		name        string
		path        string
		contentType string
	}{
		{name: "sse path", path: "/api/events/stream", contentType: "text/plain"},
		{name: "sse content type", path: "/api/other-stream", contentType: "text/event-stream"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg := "data: ping\n\n"
			h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, msg)
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				} else {
					t.Error("ResponseWriter does not implement http.Flusher")
				}
			}))

			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := &hijackFlushRecorder{ResponseRecorder: httptest.NewRecorder()}
			h.ServeHTTP(rec, req)

			if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
				t.Errorf("Vary = %q, want %q", got, "Accept-Encoding")
			}
			if got := rec.Header().Get("Content-Encoding"); got != "" {
				t.Errorf("Content-Encoding = %q, want empty", got)
			}
			if rec.flushed == 0 {
				t.Error("expected Flush() to be called on underlying ResponseWriter")
			}
			if rec.Body.String() != msg {
				t.Errorf("body = %q, want %q", rec.Body.String(), msg)
			}
		})
	}
}

func TestGzipMiddlewareBypassWebSocketAndHijack(t *testing.T) {
	h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Fatal("ResponseWriter does not implement http.Hijacker")
		}
		conn, _, err := hj.Hijack()
		if err != nil {
			t.Fatalf("Hijack failed: %v", err)
		}
		_ = conn.Close()
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/terminal", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("Upgrade", "websocket")
	rec := &hijackFlushRecorder{ResponseRecorder: httptest.NewRecorder()}
	h.ServeHTTP(rec, req)

	if !rec.hijacked {
		t.Error("expected Hijack() to be called on underlying ResponseWriter")
	}
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("Content-Encoding = %q, want empty", got)
	}
	if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
		t.Errorf("Vary = %q, want %q", got, "Accept-Encoding")
	}
}

func TestGzipMiddlewareBypassBinaryAndSpecialStatuses(t *testing.T) {
	t.Run("image/png", func(t *testing.T) {
		pngBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00}
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		}))

		req := httptest.NewRequest(http.MethodGet, "/icons/logo.png", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Errorf("Content-Encoding = %q, want empty", got)
		}
		if !bytes.Equal(rec.Body.Bytes(), pngBytes) {
			t.Errorf("body mismatch for image/png")
		}
	})

	for _, status := range []int{http.StatusNoContent, http.StatusNotModified} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
			}))

			req := httptest.NewRequest(http.MethodGet, "/api/check", nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != status {
				t.Errorf("status = %d, want %d", rec.Code, status)
			}
			if got := rec.Header().Get("Content-Encoding"); got != "" {
				t.Errorf("Content-Encoding = %q, want empty", got)
			}
			if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
				t.Errorf("Vary = %q, want %q", got, "Accept-Encoding")
			}
		})
	}

	t.Run("HEAD", func(t *testing.T) {
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest(http.MethodHead, "/api/status", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Errorf("Content-Encoding = %q, want empty", got)
		}
		if got := rec.Header().Get("Vary"); !strings.Contains(got, "Accept-Encoding") {
			t.Errorf("Vary = %q, want Accept-Encoding", got)
		}
	})
}

type failingHijackRecorder struct {
	*httptest.ResponseRecorder
	hijackErr error
}

func (f *failingHijackRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return nil, nil, f.hijackErr
}

type statusRecordingWriter struct {
	*httptest.ResponseRecorder
	statuses []int
}

func (s *statusRecordingWriter) WriteHeader(code int) {
	s.statuses = append(s.statuses, code)
	if code >= 100 && code < 200 {
		return
	}
	s.ResponseRecorder.WriteHeader(code)
}

func TestGzipResponseWriterHijackErrorAnd100Continue(t *testing.T) {
	t.Run("failing_hijack_does_not_wedge_writer", func(t *testing.T) {
		body := `{"status":"recovered","items":["one","two","three","one","two","three"]}`
		wantErr := errors.New("hijack unsupported")
		var gotHijackErr error
		var gotWriteErr error

		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Fatal("ResponseWriter does not implement http.Hijacker")
			}
			_, _, gotHijackErr = hj.Hijack()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, gotWriteErr = io.WriteString(w, body)
		}))

		req := httptest.NewRequest(http.MethodGet, "/api/recover", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := &failingHijackRecorder{
			ResponseRecorder: httptest.NewRecorder(),
			hijackErr:        wantErr,
		}
		h.ServeHTTP(rec, req)

		if !errors.Is(gotHijackErr, wantErr) {
			t.Fatalf("Hijack error = %v, want %v", gotHijackErr, wantErr)
		}
		if gotWriteErr != nil {
			t.Fatalf("Write after failed Hijack returned error: %v", gotWriteErr)
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}
		gr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Fatalf("gzip.NewReader failed: %v", err)
		}
		defer gr.Close()
		decompressed, err := io.ReadAll(gr)
		if err != nil {
			t.Fatalf("reading gzip body failed: %v", err)
		}
		if string(decompressed) != body {
			t.Fatalf("decompressed body = %q, want %q", string(decompressed), body)
		}
	})

	t.Run("100_continue_followed_by_compressed_200_json", func(t *testing.T) {
		body := `{"ok":true,"message":"accepted after continue","items":["a","b","c","a","b","c"]}`
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusContinue)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, body)
		}))

		req := httptest.NewRequest(http.MethodPost, "/api/upload", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		req.Header.Set("Expect", "100-continue")
		rec := &statusRecordingWriter{ResponseRecorder: httptest.NewRecorder()}
		h.ServeHTTP(rec, req)

		if len(rec.statuses) != 2 || rec.statuses[0] != http.StatusContinue || rec.statuses[1] != http.StatusOK {
			t.Fatalf("statuses = %v, want [100 200]", rec.statuses)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}
		gr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Fatalf("gzip.NewReader failed: %v", err)
		}
		defer gr.Close()
		decompressed, err := io.ReadAll(gr)
		if err != nil {
			t.Fatalf("reading gzip body failed: %v", err)
		}
		if string(decompressed) != body {
			t.Fatalf("decompressed body = %q, want %q", string(decompressed), body)
		}
	})
}
