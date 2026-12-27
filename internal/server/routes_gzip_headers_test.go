package server

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func newNoCompressionClient(t *testing.T) *http.Client {
	t.Helper()
	tr := &http.Transport{DisableCompression: true}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{
		Transport: tr,
		Timeout:   5 * time.Second,
	}
}

func varyTokenCounts(h http.Header) map[string]int {
	counts := make(map[string]int)
	for _, raw := range h.Values("Vary") {
		for _, tok := range strings.Split(raw, ",") {
			norm := strings.ToLower(strings.TrimSpace(tok))
			if norm != "" {
				counts[norm]++
			}
		}
	}
	return counts
}

func assertSecurityHeaders(t *testing.T, h http.Header, wantNoStore bool) {
	t.Helper()
	checks := map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "SAMEORIGIN",
		"Referrer-Policy":        "no-referrer",
	}
	for name, want := range checks {
		if got := h.Get(name); got != want {
			t.Errorf("header %s = %q, want %q", name, got, want)
		}
	}
	if h.Get("Permissions-Policy") == "" {
		t.Error("expected non-empty Permissions-Policy header")
	}
	if h.Get("Content-Security-Policy") == "" {
		t.Error("expected non-empty Content-Security-Policy header")
	}
	if wantNoStore {
		if got := h.Get("Cache-Control"); got != "no-store" {
			t.Errorf("Cache-Control = %q, want %q", got, "no-store")
		}
	}
}

func decodeSinglePassGzipJSON(t *testing.T, body []byte) map[string]any {
	t.Helper()
	gr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("gzip.NewReader failed: %v", err)
	}
	defer gr.Close()

	plain, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("io.ReadAll(gzip) failed: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(plain, &payload); err != nil {
		t.Fatalf("decompressed body is not valid single-pass JSON (%q): %v", string(plain), err)
	}
	return payload
}

func assertHealthPayload(t *testing.T, payload map[string]any) {
	t.Helper()
	if got := payload["status"]; got != "ok" {
		t.Errorf("health status = %v, want %q", got, "ok")
	}
	if got := payload["name"]; got != "zenit-ops" {
		t.Errorf("health name = %v, want %q", got, "zenit-ops")
	}
}

func assertSSEBypass(t *testing.T, client *http.Client, baseURL string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/events/stream", nil)
	if err != nil {
		t.Fatalf("new SSE request: %v", err)
	}
	req.Header.Set("Accept-Encoding", "gzip")

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET /api/events/stream failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Encoding"); got != "" {
		t.Errorf("SSE Content-Encoding = %q, want empty", got)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Errorf("SSE Content-Type = %q, want text/event-stream", ct)
	}
	vary := varyTokenCounts(resp.Header)
	if vary["accept-encoding"] != 1 || vary["origin"] < 1 {
		t.Errorf("SSE Vary tokens = %v, want origin and single accept-encoding", vary)
	}
	assertSecurityHeaders(t, resp.Header, false)

	line, err := bufio.NewReader(resp.Body).ReadString('\n')
	if err != nil {
		t.Fatalf("reading initial SSE line failed: %v", err)
	}
	if !strings.HasPrefix(line, "retry:") {
		t.Errorf("initial SSE line = %q, want prefix %q", line, "retry:")
	}
}

func TestServerGzipIntegrationWrapped(t *testing.T) {
	env := newIntegrationEnv(t, "test-token-gzip-wrap")
	ts := httptest.NewServer(GzipMiddleware(env.srv.Handler()))
	t.Cleanup(ts.Close)

	client := newNoCompressionClient(t)

	t.Run("compresses_json_and_preserves_security_headers", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
		req.Header.Set("Accept-Encoding", "gzip, deflate")

		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET /api/health: %v", err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if got := resp.Header.Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}
		if got := resp.Header.Get("Content-Length"); got != "" && got != strconv.Itoa(len(body)) {
			t.Errorf("Content-Length = %q, want empty or compressed length %d", got, len(body))
		}
		vary := varyTokenCounts(resp.Header)
		if vary["origin"] < 1 || vary["accept-encoding"] != 1 {
			t.Errorf("Vary tokens = %v, want origin and single accept-encoding", vary)
		}
		assertSecurityHeaders(t, resp.Header, true)
		assertHealthPayload(t, decodeSinglePassGzipJSON(t, body))
	})

	t.Run("cors_headers_preserved_with_gzip", func(t *testing.T) {
		const allowedOrigin = "http://127.0.0.1:3333"
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
		req.Header.Set("Origin", allowedOrigin)
		req.Header.Set("Accept-Encoding", "gzip")

		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET /api/health with Origin: %v", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)

		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != allowedOrigin {
			t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, allowedOrigin)
		}
		if resp.Header.Get("Access-Control-Allow-Headers") == "" {
			t.Error("expected Access-Control-Allow-Headers to be preserved")
		}
		if resp.Header.Get("Access-Control-Allow-Methods") == "" {
			t.Error("expected Access-Control-Allow-Methods to be preserved")
		}
		if got := resp.Header.Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}
		vary := varyTokenCounts(resp.Header)
		if vary["origin"] < 1 || vary["accept-encoding"] != 1 {
			t.Errorf("Vary tokens = %v, want origin and single accept-encoding", vary)
		}
		assertSecurityHeaders(t, resp.Header, true)
		assertHealthPayload(t, decodeSinglePassGzipJSON(t, body))
	})

	t.Run("accept_encoding_quality_and_multi_header", func(t *testing.T) {
		cases := []struct {
			name     string
			values   []string
			wantGzip bool
		}{
			{name: "empty", values: nil, wantGzip: false},
			{name: "identity", values: []string{"identity"}, wantGzip: false},
			{name: "q_zero", values: []string{"gzip;q=0"}, wantGzip: false},
			{name: "q_positive", values: []string{"br, gzip;q=0.8"}, wantGzip: true},
			{name: "multi_header", values: []string{"br", "gzip"}, wantGzip: true},
			{name: "case_insensitive", values: []string{"GZIP;Q=0.5"}, wantGzip: true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
				for _, v := range tc.values {
					req.Header.Add("Accept-Encoding", v)
				}
				resp, err := client.Do(req)
				if err != nil {
					t.Fatalf("GET /api/health: %v", err)
				}
				defer resp.Body.Close()
				body, _ := io.ReadAll(resp.Body)

				gotEnc := resp.Header.Get("Content-Encoding")
				if tc.wantGzip {
					if gotEnc != "gzip" {
						t.Fatalf("Content-Encoding = %q, want gzip", gotEnc)
					}
					assertHealthPayload(t, decodeSinglePassGzipJSON(t, body))
				} else {
					if gotEnc != "" {
						t.Fatalf("Content-Encoding = %q, want empty", gotEnc)
					}
					var payload map[string]any
					if err := json.Unmarshal(body, &payload); err != nil {
						t.Fatalf("expected plain JSON, got %q: %v", string(body), err)
					}
					assertHealthPayload(t, payload)
				}
				vary := varyTokenCounts(resp.Header)
				if vary["accept-encoding"] != 1 {
					t.Errorf("Vary accept-encoding count = %d, want 1", vary["accept-encoding"])
				}
			})
		}
	})

	t.Run("bypass_head_range_sse_and_ws", func(t *testing.T) {
		headReq, _ := http.NewRequest(http.MethodHead, ts.URL+"/api/health", nil)
		headReq.Header.Set("Accept-Encoding", "gzip")
		headResp, err := client.Do(headReq)
		if err != nil {
			t.Fatalf("HEAD /api/health: %v", err)
		}
		headResp.Body.Close()
		if got := headResp.Header.Get("Content-Encoding"); got != "" {
			t.Errorf("HEAD Content-Encoding = %q, want empty", got)
		}
		if varyTokenCounts(headResp.Header)["accept-encoding"] != 1 {
			t.Errorf("HEAD Vary missing single accept-encoding: %v", headResp.Header.Values("Vary"))
		}

		rangeReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
		rangeReq.Header.Set("Accept-Encoding", "gzip")
		rangeReq.Header.Set("Range", "bytes=0-10")
		rangeResp, err := client.Do(rangeReq)
		if err != nil {
			t.Fatalf("GET /api/health with Range: %v", err)
		}
		rangeResp.Body.Close()
		if got := rangeResp.Header.Get("Content-Encoding"); got != "" {
			t.Errorf("Range Content-Encoding = %q, want empty", got)
		}

		assertSSEBypass(t, client, ts.URL)

		wsReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/events/ws", nil)
		wsReq.Header.Set("Accept-Encoding", "gzip")
		wsResp, err := client.Do(wsReq)
		if err != nil {
			t.Fatalf("GET /api/events/ws: %v", err)
		}
		wsResp.Body.Close()
		if got := wsResp.Header.Get("Content-Encoding"); got != "" {
			t.Errorf("WS path Content-Encoding = %q, want empty", got)
		}
	})

	t.Run("options_preflight_and_csrf_block", func(t *testing.T) {
		const allowedOrigin = "http://127.0.0.1:3333"
		optReq, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/health", nil)
		optReq.Header.Set("Origin", allowedOrigin)
		optReq.Header.Set("Accept-Encoding", "gzip")
		optResp, err := client.Do(optReq)
		if err != nil {
			t.Fatalf("OPTIONS /api/health: %v", err)
		}
		optResp.Body.Close()
		if optResp.StatusCode != http.StatusNoContent {
			t.Errorf("OPTIONS status = %d, want 204", optResp.StatusCode)
		}
		if got := optResp.Header.Get("Content-Encoding"); got != "" {
			t.Errorf("OPTIONS Content-Encoding = %q, want empty", got)
		}
		if got := optResp.Header.Get("Access-Control-Allow-Origin"); got != allowedOrigin {
			t.Errorf("OPTIONS ACAO = %q, want %q", got, allowedOrigin)
		}
		assertSecurityHeaders(t, optResp.Header, true)

		csrfReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/verify", strings.NewReader(`{}`))
		csrfReq.Header.Set("Content-Type", "application/json")
		csrfReq.Header.Set("Sec-Fetch-Site", "cross-site")
		csrfReq.Header.Set("Accept-Encoding", "gzip")
		csrfResp, err := client.Do(csrfReq)
		if err != nil {
			t.Fatalf("POST /api/auth/verify csrf: %v", err)
		}
		csrfResp.Body.Close()
		if csrfResp.StatusCode != http.StatusForbidden {
			t.Errorf("CSRF status = %d, want 403", csrfResp.StatusCode)
		}
		assertSecurityHeaders(t, csrfResp.Header, true)
	})

	t.Run("concurrent_pooled_writers", func(t *testing.T) {
		const workers = 12
		const reqsPerWorker = 8
		var wg sync.WaitGroup
		errCh := make(chan error, workers*reqsPerWorker)

		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := 0; j < reqsPerWorker; j++ {
					req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
					if err != nil {
						errCh <- err
						return
					}
					req.Header.Set("Accept-Encoding", "gzip")
					resp, err := client.Do(req)
					if err != nil {
						errCh <- err
						return
					}
					body, readErr := io.ReadAll(resp.Body)
					resp.Body.Close()
					if readErr != nil {
						errCh <- readErr
						return
					}
					if resp.Header.Get("Content-Encoding") != "gzip" {
						errCh <- errors.New("expected Content-Encoding: gzip")
						return
					}
					gr, err := gzip.NewReader(bytes.NewReader(body))
					if err != nil {
						errCh <- err
						return
					}
					plain, err := io.ReadAll(gr)
					gr.Close()
					if err != nil {
						errCh <- err
						return
					}
					var payload map[string]any
					if err := json.Unmarshal(plain, &payload); err != nil {
						errCh <- err
						return
					}
					if payload["status"] != "ok" {
						errCh <- errors.New("unexpected health status payload")
						return
					}
				}
			}()
		}

		wg.Wait()
		close(errCh)
		for err := range errCh {
			t.Errorf("concurrent gzip request error: %v", err)
		}
	})
}

func TestServerGzipIntegrationMounted(t *testing.T) {
	env := newIntegrationEnv(t, "test-token-gzip-mounted")
	client := newNoCompressionClient(t)

	t.Run("health_gzip_mounted_and_headers", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, env.ts.URL+"/api/health", nil)
		req.Header.Set("Accept-Encoding", "gzip")

		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET /api/health: %v", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if got := resp.Header.Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("expected GzipMiddleware mounted on Server.Handler(): Content-Encoding = %q, want gzip", got)
		}
		vary := varyTokenCounts(resp.Header)
		if vary["origin"] < 1 || vary["accept-encoding"] != 1 {
			t.Errorf("Vary tokens = %v, want origin and single accept-encoding", vary)
		}
		assertSecurityHeaders(t, resp.Header, true)
		assertHealthPayload(t, decodeSinglePassGzipJSON(t, body))
	})

	t.Run("health_identity_uncompressed", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, env.ts.URL+"/api/health", nil)
		req.Header.Set("Accept-Encoding", "identity")

		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET /api/health identity: %v", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)

		if got := resp.Header.Get("Content-Encoding"); got != "" {
			t.Fatalf("Content-Encoding = %q, want empty", got)
		}
		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("expected plain JSON, got %q: %v", string(body), err)
		}
		assertHealthPayload(t, payload)
	})

	t.Run("head_range_and_sse_bypassed", func(t *testing.T) {
		headReq, _ := http.NewRequest(http.MethodHead, env.ts.URL+"/api/health", nil)
		headReq.Header.Set("Accept-Encoding", "gzip")
		headResp, err := client.Do(headReq)
		if err != nil {
			t.Fatalf("HEAD /api/health: %v", err)
		}
		headResp.Body.Close()
		if got := headResp.Header.Get("Content-Encoding"); got != "" {
			t.Errorf("HEAD Content-Encoding = %q, want empty", got)
		}

		rangeReq, _ := http.NewRequest(http.MethodGet, env.ts.URL+"/api/health", nil)
		rangeReq.Header.Set("Accept-Encoding", "gzip")
		rangeReq.Header.Set("Range", "bytes=0-5")
		rangeResp, err := client.Do(rangeReq)
		if err != nil {
			t.Fatalf("GET /api/health Range: %v", err)
		}
		rangeResp.Body.Close()
		if got := rangeResp.Header.Get("Content-Encoding"); got != "" {
			t.Errorf("Range Content-Encoding = %q, want empty", got)
		}

		assertSSEBypass(t, client, env.ts.URL)
	})
}

func TestServerGzipIntegrationEdgeWriters(t *testing.T) {
	t.Run("preserves_preexisting_content_encoding", func(t *testing.T) {
		const rawBody = "already-brotli-compressed"
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Encoding", "br")
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, rawBody)
		}))
		req := httptest.NewRequest(http.MethodGet, "/api/preencoded", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if got := rec.Header().Get("Content-Encoding"); got != "br" {
			t.Errorf("Content-Encoding = %q, want br", got)
		}
		if rec.Body.String() != rawBody {
			t.Errorf("body = %q, want %q", rec.Body.String(), rawBody)
		}
	})

	t.Run("empty_write_and_pending_header_flush", func(t *testing.T) {
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Vary", "Origin, Accept-Encoding")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write(nil) // empty write does not trigger gzip
		}))
		req := httptest.NewRequest(http.MethodPost, "/api/empty", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Errorf("status = %d, want 201", rec.Code)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Errorf("Content-Encoding = %q, want empty", got)
		}
		if varyTokenCounts(rec.Header())["accept-encoding"] != 1 {
			t.Errorf("expected single accept-encoding token in Vary: %v", rec.Header().Values("Vary"))
		}
	})

	t.Run("flush_before_write_emits_pending_status_without_gzip", func(t *testing.T) {
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusAccepted)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}))
		req := httptest.NewRequest(http.MethodGet, "/api/flush", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusAccepted {
			t.Errorf("status = %d, want 202", rec.Code)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Errorf("Content-Encoding = %q, want empty", got)
		}
	})

	t.Run("sniffed_and_uncompressible_media_types", func(t *testing.T) {
		pngMagic := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}
		cases := []struct {
			name        string
			contentType string
			body        []byte
		}{
			{name: "sniffed_png", contentType: "", body: pngMagic},
			{name: "malformed_media_type", contentType: "image/png; badparam", body: pngMagic},
			{name: "woff2", contentType: "font/woff2", body: []byte("woff2-bytes")},
			{name: "octet_stream", contentType: "application/octet-stream", body: []byte("binary")},
			{name: "zip", contentType: "application/zip", body: []byte("zip-bytes")},
			{name: "gzip", contentType: "application/gzip", body: []byte("gz-bytes")},
			{name: "video", contentType: "video/mp4", body: []byte("mp4-bytes")},
			{name: "audio", contentType: "audio/mpeg", body: []byte("mp3-bytes")},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if tc.contentType != "" {
						w.Header().Set("Content-Type", tc.contentType)
					}
					_, _ = w.Write(tc.body)
				}))
				req := httptest.NewRequest(http.MethodGet, "/assets/"+tc.name, nil)
				req.Header.Set("Accept-Encoding", "gzip")
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)

				if got := rec.Header().Get("Content-Encoding"); got != "" {
					t.Errorf("%s Content-Encoding = %q, want empty", tc.name, got)
				}
				if !bytes.Equal(rec.Body.Bytes(), tc.body) {
					t.Errorf("%s body mismatch", tc.name)
				}
			})
		}
	})

	t.Run("unwrap_and_hijack_errors", func(t *testing.T) {
		var unwrapped bool
		var hijackErr error
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if u, ok := w.(interface{ Unwrap() http.ResponseWriter }); ok && u.Unwrap() != nil {
				unwrapped = true
			}
			if hj, ok := w.(http.Hijacker); ok {
				_, _, hijackErr = hj.Hijack()
			}
		}))
		req := httptest.NewRequest(http.MethodGet, "/api/unwrap", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if !unwrapped {
			t.Error("expected gzipResponseWriter.Unwrap() to expose underlying ResponseWriter")
		}
		if hijackErr == nil {
			t.Error("expected Hijack() error when underlying ResponseWriter is not a http.Hijacker")
		}
	})

	t.Run("write_after_hijack_returns_err_hijacked", func(t *testing.T) {
		var writeErr error
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hj := w.(http.Hijacker)
			conn, _, err := hj.Hijack()
			if err != nil {
				t.Fatalf("Hijack failed: %v", err)
			}
			_ = conn.Close()
			_, writeErr = w.Write([]byte("late"))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}))
		req := httptest.NewRequest(http.MethodGet, "/api/hijack-late", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := &hijackFlushRecorder{ResponseRecorder: httptest.NewRecorder()}
		h.ServeHTTP(rec, req)

		if !errors.Is(writeErr, http.ErrHijacked) {
			t.Errorf("Write after Hijack err = %v, want http.ErrHijacked", writeErr)
		}
	})
}
