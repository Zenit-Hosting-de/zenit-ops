package server

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type gzipExtraStatusRecorder struct {
	*httptest.ResponseRecorder
	statuses []int
	events   []string
	hijack   bool
	hjErr    error
	flushed  int
}

func newGzipExtraStatusRecorder() *gzipExtraStatusRecorder {
	return &gzipExtraStatusRecorder{ResponseRecorder: httptest.NewRecorder()}
}

func (r *gzipExtraStatusRecorder) WriteHeader(code int) {
	r.statuses = append(r.statuses, code)
	r.events = append(r.events, fmt.Sprintf("writeHeader:%d", code))
	if code >= 100 && code < 200 {
		return
	}
	r.ResponseRecorder.WriteHeader(code)
}

func (r *gzipExtraStatusRecorder) Write(p []byte) (int, error) {
	r.events = append(r.events, "write")
	return r.ResponseRecorder.Write(p)
}

func (r *gzipExtraStatusRecorder) Flush() {
	r.flushed++
	r.events = append(r.events, "flush")
	r.ResponseRecorder.Flush()
}

func (r *gzipExtraStatusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	r.events = append(r.events, "hijack")
	if r.hjErr != nil {
		return nil, nil, r.hjErr
	}
	r.hijack = true
	client, server := net.Pipe()
	_ = client.Close()
	return server, bufio.NewReadWriter(bufio.NewReader(server), bufio.NewWriter(server)), nil
}

func gzipExtraDecode(t *testing.T, raw []byte) string {
	t.Helper()
	gr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("gzip.NewReader failed: %v", err)
	}
	defer gr.Close()
	out, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("reading gzip body failed: %v", err)
	}
	return string(out)
}

func TestGzipAcceptEncodingQValuesAndVary(t *testing.T) {
	body := `{"status":"ok","payload":"compress-me-compress-me-compress-me"}`
	h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))

	cases := []struct {
		name    string
		headers []string
		wantGz  bool
	}{
		{name: "q=0", headers: []string{"gzip;q=0"}, wantGz: false},
		{name: "q=0.0", headers: []string{"gzip;q=0.0"}, wantGz: false},
		{name: "q=0.000", headers: []string{"gzip;q=0.000"}, wantGz: false},
		{name: "negative q", headers: []string{"gzip;q=-0.5"}, wantGz: false},
		{name: "br then gzip q=0.5", headers: []string{"br, gzip;q=0.5"}, wantGz: true},
		{name: "br then gzip q=0.001", headers: []string{"br;q=1.0, gzip;q=0.001"}, wantGz: true},
		{name: "uppercase with spaces", headers: []string{"deflate, GZIP ; Q = 0.75"}, wantGz: true},
		{name: "extra param then q=0.8", headers: []string{"gzip;level=5;q=0.8"}, wantGz: true},
		{name: "extra param then q=0", headers: []string{"gzip;level=5;q=0"}, wantGz: false},
		{name: "invalid q defaults to 1", headers: []string{"gzip;q=invalid"}, wantGz: true},
		{name: "last valid q wins zero", headers: []string{"gzip;q=0.5;q=0"}, wantGz: false},
		{name: "invalid q keeps prior zero", headers: []string{"gzip;q=0;q=invalid"}, wantGz: false},
		{name: "first gzip token wins zero", headers: []string{"gzip;q=0, gzip;q=1"}, wantGz: false},
		{name: "first gzip token wins one", headers: []string{"gzip;q=1, gzip;q=0"}, wantGz: true},
		{name: "non-exact token names", headers: []string{"gzip-custom, xgzip"}, wantGz: false},
		{name: "wildcard not matched", headers: []string{"*"}, wantGz: false},
		{name: "empty list entries", headers: []string{" , , gzip;q=0.2 , "}, wantGz: true},
		{name: "multiple header lines accept", headers: []string{"br", "gzip;q=0.5"}, wantGz: true},
		{name: "multiple header lines reject", headers: []string{"br", "gzip;q=0"}, wantGz: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/qtest", nil)
			for _, v := range tc.headers {
				req.Header.Add("Accept-Encoding", v)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
				t.Errorf("Vary = %q, want Accept-Encoding", got)
			}
			if tc.wantGz {
				if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
					t.Fatalf("Content-Encoding = %q, want gzip", got)
				}
				if got := gzipExtraDecode(t, rec.Body.Bytes()); got != body {
					t.Errorf("decompressed body = %q, want %q", got, body)
				}
			} else {
				if got := rec.Header().Get("Content-Encoding"); got != "" {
					t.Fatalf("Content-Encoding = %q, want empty", got)
				}
				if got := rec.Body.String(); got != body {
					t.Errorf("body = %q, want %q", got, body)
				}
			}
		})
	}

	t.Run("vary header preserves origin and avoids duplicates", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			init []string
			want []string
		}{
			{name: "adds alongside origin", init: []string{"Origin"}, want: []string{"Origin", "Accept-Encoding"}},
			{name: "dedupes lowercase", init: []string{"accept-encoding"}, want: []string{"accept-encoding"}},
			{name: "dedupes combined", init: []string{"Origin, Accept-Encoding"}, want: []string{"Origin, Accept-Encoding"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodGet, "/api/vary", nil)
				req.Header.Set("Accept-Encoding", "gzip")
				rec := httptest.NewRecorder()
				for _, v := range tc.init {
					rec.Header().Add("Vary", v)
				}
				h.ServeHTTP(rec, req)
				if got := rec.Header().Values("Vary"); !reflect.DeepEqual(got, tc.want) {
					t.Errorf("Vary values = %v, want %v", got, tc.want)
				}
			})
		}
	})
}

func TestGzipInformational1xxPassThrough(t *testing.T) {
	t.Run("multiple 1xx before compressed 200", func(t *testing.T) {
		body := `{"ok":true,"note":"after early hints and processing"}`
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusProcessing)
			w.WriteHeader(http.StatusEarlyHints)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, body)
		}))

		req := httptest.NewRequest(http.MethodGet, "/api/hints", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := newGzipExtraStatusRecorder()
		h.ServeHTTP(rec, req)

		wantStatuses := []int{http.StatusProcessing, http.StatusEarlyHints, http.StatusOK}
		if !reflect.DeepEqual(rec.statuses, wantStatuses) {
			t.Fatalf("statuses = %v, want %v", rec.statuses, wantStatuses)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}
		if got := gzipExtraDecode(t, rec.Body.Bytes()); got != body {
			t.Errorf("decompressed body = %q, want %q", got, body)
		}
	})

	for _, finalStatus := range []int{http.StatusNoContent, http.StatusNotModified} {
		t.Run(fmt.Sprintf("103 then %d", finalStatus), func(t *testing.T) {
			h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusEarlyHints)
				w.WriteHeader(finalStatus)
			}))

			req := httptest.NewRequest(http.MethodGet, "/api/hints-empty", nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := newGzipExtraStatusRecorder()
			h.ServeHTTP(rec, req)

			wantStatuses := []int{http.StatusEarlyHints, finalStatus}
			if !reflect.DeepEqual(rec.statuses, wantStatuses) {
				t.Fatalf("statuses = %v, want %v", rec.statuses, wantStatuses)
			}
			if got := rec.Header().Get("Content-Encoding"); got != "" {
				t.Errorf("Content-Encoding = %q, want empty", got)
			}
		})
	}

	t.Run("103 then empty 200 stays uncompressed", func(t *testing.T) {
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusEarlyHints)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest(http.MethodGet, "/api/hints-no-body", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := newGzipExtraStatusRecorder()
		h.ServeHTTP(rec, req)

		wantStatuses := []int{http.StatusEarlyHints, http.StatusOK}
		if !reflect.DeepEqual(rec.statuses, wantStatuses) {
			t.Fatalf("statuses = %v, want %v", rec.statuses, wantStatuses)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Errorf("Content-Encoding = %q, want empty", got)
		}
	})

	t.Run("1xx ignored after pending final header or write", func(t *testing.T) {
		for _, writeFirst := range []bool{false, true} {
			name := "after pending 200"
			if writeFirst {
				name = "after write"
			}
			t.Run(name, func(t *testing.T) {
				body := `{"done":true}`
				h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					if writeFirst {
						_, _ = io.WriteString(w, body)
					}
					w.WriteHeader(http.StatusEarlyHints)
				}))

				req := httptest.NewRequest(http.MethodGet, "/api/late-1xx", nil)
				req.Header.Set("Accept-Encoding", "gzip")
				rec := newGzipExtraStatusRecorder()
				h.ServeHTTP(rec, req)

				if !reflect.DeepEqual(rec.statuses, []int{http.StatusOK}) {
					t.Fatalf("statuses = %v, want [200]", rec.statuses)
				}
			})
		}
	})
}

func TestGzipDuplicateWriteHeaderGuards(t *testing.T) {
	t.Run("deferred 201 ignores subsequent 500 with body", func(t *testing.T) {
		body := `{"created":true,"id":"item-12345"}`
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, body)
		}))

		req := httptest.NewRequest(http.MethodPost, "/api/items", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := newGzipExtraStatusRecorder()
		h.ServeHTTP(rec, req)

		if !reflect.DeepEqual(rec.statuses, []int{http.StatusCreated}) {
			t.Fatalf("statuses = %v, want [201]", rec.statuses)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}
		if got := gzipExtraDecode(t, rec.Body.Bytes()); got != body {
			t.Errorf("decompressed body = %q, want %q", got, body)
		}
	})

	t.Run("deferred 201 ignores subsequent 500 with zero-length writes", func(t *testing.T) {
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			w.WriteHeader(http.StatusInternalServerError)
			n1, err1 := w.Write(nil)
			n2, err2 := w.Write([]byte{})
			if n1 != 0 || err1 != nil || n2 != 0 || err2 != nil {
				t.Errorf("empty writes returned (%d,%v) and (%d,%v)", n1, err1, n2, err2)
			}
		}))

		req := httptest.NewRequest(http.MethodPost, "/api/empty", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := newGzipExtraStatusRecorder()
		h.ServeHTTP(rec, req)

		if !reflect.DeepEqual(rec.statuses, []int{http.StatusCreated}) {
			t.Fatalf("statuses = %v, want [201]", rec.statuses)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Errorf("Content-Encoding = %q, want empty", got)
		}
	})

	for _, tc := range []struct {
		name      string
		status1   int
		status2   int
		setHeader func(http.Header)
		wantEnc   string
	}{
		{name: "204 ignores 200", status1: http.StatusNoContent, status2: http.StatusOK},
		{name: "304 ignores 500", status1: http.StatusNotModified, status2: http.StatusInternalServerError},
		{
			name:    "sse bypass ignores 418",
			status1: http.StatusOK,
			status2: http.StatusTeapot,
			setHeader: func(h http.Header) {
				h.Set("Content-Type", "text/event-stream")
			},
		},
		{
			name:    "pre-encoded br ignores 404",
			status1: http.StatusOK,
			status2: http.StatusNotFound,
			setHeader: func(h http.Header) {
				h.Set("Content-Encoding", "br")
			},
			wantEnc: "br",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.setHeader != nil {
					tc.setHeader(w.Header())
				}
				w.WriteHeader(tc.status1)
				w.WriteHeader(tc.status2)
			}))

			req := httptest.NewRequest(http.MethodGet, "/api/dup", nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := newGzipExtraStatusRecorder()
			h.ServeHTTP(rec, req)

			if !reflect.DeepEqual(rec.statuses, []int{tc.status1}) {
				t.Fatalf("statuses = %v, want [%d]", rec.statuses, tc.status1)
			}
			if got := rec.Header().Get("Content-Encoding"); got != tc.wantEnc {
				t.Errorf("Content-Encoding = %q, want %q", got, tc.wantEnc)
			}
		})
	}

	t.Run("implicit writeHeader from write ignores subsequent writeHeader", func(t *testing.T) {
		body := `{"implicit":200}`
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
			w.WriteHeader(http.StatusNotFound)
		}))

		req := httptest.NewRequest(http.MethodGet, "/api/implicit", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := newGzipExtraStatusRecorder()
		h.ServeHTTP(rec, req)

		if !reflect.DeepEqual(rec.statuses, []int{http.StatusOK}) {
			t.Fatalf("statuses = %v, want [200]", rec.statuses)
		}
		if got := gzipExtraDecode(t, rec.Body.Bytes()); got != body {
			t.Errorf("decompressed body = %q, want %q", got, body)
		}
	})
}

func TestGzipHijackAndFlushOrdering(t *testing.T) {
	t.Run("flush after deferred writeHeader commits uncompressed", func(t *testing.T) {
		body := `{"stream":"plain"}`
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			w.(http.Flusher).Flush()
			_, _ = io.WriteString(w, body)
		}))

		req := httptest.NewRequest(http.MethodGet, "/api/flush-first", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := newGzipExtraStatusRecorder()
		h.ServeHTTP(rec, req)

		wantEvents := []string{"writeHeader:201", "flush", "write"}
		if !reflect.DeepEqual(rec.events, wantEvents) {
			t.Fatalf("events = %v, want %v", rec.events, wantEvents)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Errorf("Content-Encoding = %q, want empty", got)
		}
		if got := rec.Body.String(); got != body {
			t.Errorf("body = %q, want %q", got, body)
		}
	})

	t.Run("flush without writeHeader commits uncompressed", func(t *testing.T) {
		body := "after-flush"
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.(http.Flusher).Flush()
			_, _ = io.WriteString(w, body)
		}))

		req := httptest.NewRequest(http.MethodGet, "/api/flush-bare", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := newGzipExtraStatusRecorder()
		h.ServeHTTP(rec, req)

		wantEvents := []string{"flush", "write"}
		if !reflect.DeepEqual(rec.events, wantEvents) {
			t.Fatalf("events = %v, want %v", rec.events, wantEvents)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Errorf("Content-Encoding = %q, want empty", got)
		}
		if got := rec.Body.String(); got != body {
			t.Errorf("body = %q, want %q", got, body)
		}
	})

	t.Run("write then flush then write streams gzip chunks", func(t *testing.T) {
		chunk1 := `{"chunk":1,"pad":"aaaaaaaaaaaaaaaa"}`
		chunk2 := `{"chunk":2,"pad":"bbbbbbbbbbbbbbbb"}`
		var flushedBytes []byte
		var rec *gzipExtraStatusRecorder

		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, chunk1)
			w.(http.Flusher).Flush()
			flushedBytes = append([]byte(nil), rec.Body.Bytes()...)
			_, _ = io.WriteString(w, chunk2)
		}))

		req := httptest.NewRequest(http.MethodGet, "/api/stream-gz", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec = newGzipExtraStatusRecorder()
		h.ServeHTTP(rec, req)

		if len(flushedBytes) == 0 {
			t.Fatal("expected gzip bytes to be flushed before chunk2")
		}
		if rec.Body.Len() <= len(flushedBytes) {
			t.Fatalf("expected additional bytes after flush, flushed=%d total=%d", len(flushedBytes), rec.Body.Len())
		}
		gr, err := gzip.NewReader(bytes.NewReader(flushedBytes))
		if err != nil {
			t.Fatalf("flushed prefix gzip.NewReader failed: %v", err)
		}
		prefix := make([]byte, len(chunk1))
		if _, err := io.ReadFull(gr, prefix); err != nil {
			_ = gr.Close()
			t.Fatalf("reading flushed chunk1 failed: %v", err)
		}
		_ = gr.Close()
		if string(prefix) != chunk1 {
			t.Fatalf("flushed chunk1 = %q, want %q", string(prefix), chunk1)
		}
		if len(rec.events) < 4 || rec.events[0] != "writeHeader:200" {
			t.Fatalf("unexpected events = %v", rec.events)
		}
		flushIdx := -1
		for i, ev := range rec.events {
			if ev == "flush" {
				if flushIdx != -1 {
					t.Fatalf("expected single flush event, got %v", rec.events)
				}
				flushIdx = i
			}
		}
		if flushIdx <= 1 || flushIdx >= len(rec.events)-1 {
			t.Fatalf("expected writes before and after flush, got %v", rec.events)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}
		if got := gzipExtraDecode(t, rec.Body.Bytes()); got != chunk1+chunk2 {
			t.Errorf("decompressed body = %q, want %q", got, chunk1+chunk2)
		}
	})

	t.Run("hijack before write suppresses pending header flush and writes", func(t *testing.T) {
		var writeErr error
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Fatalf("Hijack failed: %v", err)
			}
			_ = conn.Close()
			w.WriteHeader(http.StatusInternalServerError)
			_, writeErr = w.Write([]byte("should-not-write"))
			w.(http.Flusher).Flush()
		}))

		req := httptest.NewRequest(http.MethodGet, "/api/hijack-pending", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := newGzipExtraStatusRecorder()
		h.ServeHTTP(rec, req)

		if !errors.Is(writeErr, http.ErrHijacked) {
			t.Fatalf("Write after Hijack error = %v, want http.ErrHijacked", writeErr)
		}
		if !reflect.DeepEqual(rec.events, []string{"hijack"}) {
			t.Fatalf("events = %v, want [hijack]", rec.events)
		}
	})

	t.Run("flush then hijack suppresses subsequent write and flush", func(t *testing.T) {
		var writeErr error
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.(http.Flusher).Flush()
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Fatalf("Hijack failed: %v", err)
			}
			_ = conn.Close()
			_, writeErr = w.Write([]byte("after"))
			w.(http.Flusher).Flush()
		}))

		req := httptest.NewRequest(http.MethodGet, "/api/flush-then-hijack", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := newGzipExtraStatusRecorder()
		h.ServeHTTP(rec, req)

		if !errors.Is(writeErr, http.ErrHijacked) {
			t.Fatalf("Write after Hijack error = %v, want http.ErrHijacked", writeErr)
		}
		wantEvents := []string{"flush", "hijack"}
		if !reflect.DeepEqual(rec.events, wantEvents) {
			t.Fatalf("events = %v, want %v", rec.events, wantEvents)
		}
	})

	t.Run("hijack after gzip write skips gzip trailer on close", func(t *testing.T) {
		var writeErr error
		var lenAtHijack int
		var rec *gzipExtraStatusRecorder
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"partial":true}`)
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Fatalf("Hijack failed: %v", err)
			}
			lenAtHijack = rec.Body.Len()
			_ = conn.Close()
			_, writeErr = w.Write([]byte("after"))
			w.(http.Flusher).Flush()
		}))

		req := httptest.NewRequest(http.MethodGet, "/api/hijack-after-write", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec = newGzipExtraStatusRecorder()
		h.ServeHTTP(rec, req)

		if !errors.Is(writeErr, http.ErrHijacked) {
			t.Fatalf("Write after Hijack error = %v, want http.ErrHijacked", writeErr)
		}
		if len(rec.events) < 2 || rec.events[0] != "writeHeader:200" || rec.events[len(rec.events)-1] != "hijack" {
			t.Fatalf("events = %v, want writeHeader:200 ... hijack with nothing after hijack", rec.events)
		}
		if rec.Body.Len() != lenAtHijack {
			t.Errorf("expected no bytes written after hijack (atHijack=%d, final=%d)", lenAtHijack, rec.Body.Len())
		}
	})

	t.Run("non-hijacker underlying writer returns error and stays usable", func(t *testing.T) {
		body := `{"still":"compressed"}`
		var hjErr error
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _, hjErr = w.(http.Hijacker).Hijack()
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
		}))

		req := httptest.NewRequest(http.MethodGet, "/api/no-hijacker", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if hjErr == nil {
			t.Fatal("expected error when underlying ResponseWriter does not implement http.Hijacker")
		}
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}
		if got := gzipExtraDecode(t, rec.Body.Bytes()); got != body {
			t.Errorf("decompressed body = %q, want %q", got, body)
		}
	})

	t.Run("unwrap returns underlying writer", func(t *testing.T) {
		rec := httptest.NewRecorder()
		grw := &gzipResponseWriter{ResponseWriter: rec}
		if grw.Unwrap() != rec {
			t.Fatal("Unwrap() did not return underlying ResponseWriter")
		}
	})
}

func TestGzipBypassesHeadStatusRangeSSEAndWS(t *testing.T) {
	t.Run("request-level bypasses pass raw writer", func(t *testing.T) {
		cases := []struct {
			name    string
			method  string
			path    string
			headers map[string]string
		}{
			{name: "HEAD", method: http.MethodHead, path: "/api/status"},
			{name: "Range", method: http.MethodGet, path: "/api/file", headers: map[string]string{"Range": "bytes=0-15"}},
			{name: "SSE events stream", method: http.MethodGet, path: "/api/events/stream"},
			{name: "WS events", method: http.MethodGet, path: "/api/events/ws"},
			{name: "WS suffix", method: http.MethodGet, path: "/api/terminal/ws"},
			{name: "Upgrade websocket", method: http.MethodGet, path: "/api/sock", headers: map[string]string{"Upgrade": "websocket"}},
			{name: "Upgrade h2c", method: http.MethodGet, path: "/api/h2", headers: map[string]string{"Upgrade": "h2c"}},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var wrapped bool
				body := `{"raw":"response"}`
				h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					_, wrapped = w.(*gzipResponseWriter)
					w.Header().Set("Content-Type", "application/json")
					if tc.headers["Range"] != "" {
						w.WriteHeader(http.StatusPartialContent)
					} else {
						w.WriteHeader(http.StatusOK)
					}
					if tc.method != http.MethodHead {
						_, _ = io.WriteString(w, body)
					}
				}))

				req := httptest.NewRequest(tc.method, tc.path, nil)
				req.Header.Set("Accept-Encoding", "gzip")
				for k, v := range tc.headers {
					req.Header.Set(k, v)
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)

				if wrapped {
					t.Errorf("expected request to bypass gzipResponseWriter")
				}
				if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
					t.Errorf("Vary = %q, want Accept-Encoding", got)
				}
				if got := rec.Header().Get("Content-Encoding"); got != "" {
					t.Errorf("Content-Encoding = %q, want empty", got)
				}
				if tc.method != http.MethodHead && rec.Body.String() != body {
					t.Errorf("body = %q, want %q", rec.Body.String(), body)
				}
			})
		}
	})

	t.Run("content-type and content-encoding bypasses", func(t *testing.T) {
		pngBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x01}
		cases := []struct {
			name        string
			contentType string
			encoding    string
			setLate     bool
			body        []byte
		}{
			{name: "sse with charset", contentType: "text/event-stream; charset=utf-8", body: []byte("data: ok\n\n")},
			{name: "sse malformed params", contentType: "text/event-stream; =invalid", body: []byte("data: ok\n\n")},
			{name: "video/mp4", contentType: "video/mp4", body: []byte("0000ftyp")},
			{name: "audio/mpeg", contentType: "audio/mpeg", body: []byte("ID3\x03")},
			{name: "font/woff2", contentType: "font/woff2", body: []byte("wOF2")},
			{name: "application/octet-stream", contentType: "application/octet-stream", body: []byte{1, 2, 3, 4}},
			{name: "application/zip", contentType: "application/zip", body: []byte("PK\x03\x04")},
			{name: "application/gzip", contentType: "application/gzip", body: []byte{0x1f, 0x8b, 0x08, 0x00}},
			{name: "sniffed png without header", contentType: "", body: pngBytes},
			{name: "late image/png after WriteHeader", contentType: "image/png", setLate: true, body: pngBytes},
			{name: "late Content-Encoding br after WriteHeader", contentType: "application/json", encoding: "br", setLate: true, body: []byte("fake-br")},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if !tc.setLate {
						if tc.contentType != "" {
							w.Header().Set("Content-Type", tc.contentType)
						}
						if tc.encoding != "" {
							w.Header().Set("Content-Encoding", tc.encoding)
						}
					}
					w.WriteHeader(http.StatusOK)
					if tc.setLate {
						if tc.contentType != "" {
							w.Header().Set("Content-Type", tc.contentType)
						}
						if tc.encoding != "" {
							w.Header().Set("Content-Encoding", tc.encoding)
						}
					}
					_, _ = w.Write(tc.body)
				}))

				req := httptest.NewRequest(http.MethodGet, "/api/media", nil)
				req.Header.Set("Accept-Encoding", "gzip")
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)

				if got := rec.Header().Get("Content-Encoding"); got != tc.encoding {
					t.Errorf("Content-Encoding = %q, want %q", got, tc.encoding)
				}
				if !bytes.Equal(rec.Body.Bytes(), tc.body) {
					t.Errorf("body = %x, want %x", rec.Body.Bytes(), tc.body)
				}
			})
		}
	})

	t.Run("missing content-type sniffs text and compresses", func(t *testing.T) {
		body := `{"sniffed":true,"repeat":"abcdefabcdefabcdef"}`
		h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			_, _ = io.WriteString(w, body)
		}))

		req := httptest.NewRequest(http.MethodGet, "/api/sniff", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}
		if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/plain") {
			t.Errorf("Content-Type = %q, want text/plain prefix", got)
		}
		if got := rec.Header().Get("Content-Length"); got != "" {
			t.Errorf("Content-Length = %q, want empty", got)
		}
		if got := gzipExtraDecode(t, rec.Body.Bytes()); got != body {
			t.Errorf("decompressed body = %q, want %q", got, body)
		}
	})
}

func TestGzipConcurrentRequests(t *testing.T) {
	h := GzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/json":
			id := r.URL.Query().Get("id")
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"id":"%s","data":"%s"}`, id, strings.Repeat(id, 4))
		case "/api/stream":
			id := r.URL.Query().Get("id")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, `{"part":1,"id":"%s"}`, id)
			w.(http.Flusher).Flush()
			_, _ = fmt.Fprintf(w, `{"part":2,"id":"%s"}`, id)
		case "/api/204":
			w.WriteHeader(http.StatusNoContent)
		case "/api/304":
			w.WriteHeader(http.StatusNotModified)
		case "/api/events/ws":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, "ws-bypass")
		case "/api/range":
			w.WriteHeader(http.StatusPartialContent)
			_, _ = io.WriteString(w, "range-bytes")
		case "/api/head":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))

	const workers = 32
	const iters = 10

	var wg sync.WaitGroup
	wg.Add(workers)
	for g := range workers {
		go func(worker int) {
			defer wg.Done()
			for i := range iters {
				id := fmt.Sprintf("w%d-i%d", worker, i)
				switch i % 8 {
				case 0:
					req := httptest.NewRequest(http.MethodGet, "/api/json?id="+id, nil)
					req.Header.Set("Accept-Encoding", "br, gzip;q=0.5")
					rec := httptest.NewRecorder()
					h.ServeHTTP(rec, req)
					want := fmt.Sprintf(`{"id":"%s","data":"%s"}`, id, strings.Repeat(id, 4))
					if rec.Header().Get("Vary") != "Accept-Encoding" {
						t.Errorf("%s: Vary = %q, want Accept-Encoding", id, rec.Header().Get("Vary"))
					}
					if rec.Header().Get("Content-Encoding") != "gzip" {
						t.Errorf("%s: Content-Encoding = %q, want gzip", id, rec.Header().Get("Content-Encoding"))
						continue
					}
					gr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
					if err != nil {
						t.Errorf("%s: gzip.NewReader failed: %v", id, err)
						continue
					}
					out, err := io.ReadAll(gr)
					_ = gr.Close()
					if err != nil || string(out) != want {
						t.Errorf("%s: got (%q, %v), want %q", id, string(out), err, want)
					}
				case 1:
					req := httptest.NewRequest(http.MethodGet, "/api/json?id="+id, nil)
					req.Header.Set("Accept-Encoding", "gzip;q=0")
					rec := httptest.NewRecorder()
					h.ServeHTTP(rec, req)
					want := fmt.Sprintf(`{"id":"%s","data":"%s"}`, id, strings.Repeat(id, 4))
					if rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != want {
						t.Errorf("%s: plain mismatch enc=%q body=%q", id, rec.Header().Get("Content-Encoding"), rec.Body.String())
					}
				case 2:
					req := httptest.NewRequest(http.MethodGet, "/api/stream?id="+id, nil)
					req.Header.Set("Accept-Encoding", "gzip")
					rec := httptest.NewRecorder()
					h.ServeHTTP(rec, req)
					want := fmt.Sprintf(`{"part":1,"id":"%s"}{"part":2,"id":"%s"}`, id, id)
					if rec.Header().Get("Content-Encoding") != "gzip" {
						t.Errorf("%s: stream Content-Encoding = %q, want gzip", id, rec.Header().Get("Content-Encoding"))
						continue
					}
					gr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
					if err != nil {
						t.Errorf("%s: stream gzip.NewReader failed: %v", id, err)
						continue
					}
					out, err := io.ReadAll(gr)
					_ = gr.Close()
					if err != nil || string(out) != want {
						t.Errorf("%s: stream got (%q, %v), want %q", id, string(out), err, want)
					}
				case 3:
					req := httptest.NewRequest(http.MethodGet, "/api/204", nil)
					req.Header.Set("Accept-Encoding", "gzip")
					rec := httptest.NewRecorder()
					h.ServeHTTP(rec, req)
					if rec.Code != http.StatusNoContent || rec.Header().Get("Content-Encoding") != "" {
						t.Errorf("%s: 204 code=%d enc=%q", id, rec.Code, rec.Header().Get("Content-Encoding"))
					}
				case 4:
					req := httptest.NewRequest(http.MethodGet, "/api/304", nil)
					req.Header.Set("Accept-Encoding", "gzip")
					rec := httptest.NewRecorder()
					h.ServeHTTP(rec, req)
					if rec.Code != http.StatusNotModified || rec.Header().Get("Content-Encoding") != "" {
						t.Errorf("%s: 304 code=%d enc=%q", id, rec.Code, rec.Header().Get("Content-Encoding"))
					}
				case 5:
					req := httptest.NewRequest(http.MethodGet, "/api/events/ws", nil)
					req.Header.Set("Accept-Encoding", "gzip")
					rec := httptest.NewRecorder()
					h.ServeHTTP(rec, req)
					if rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != "ws-bypass" {
						t.Errorf("%s: ws enc=%q body=%q", id, rec.Header().Get("Content-Encoding"), rec.Body.String())
					}
				case 6:
					req := httptest.NewRequest(http.MethodGet, "/api/range", nil)
					req.Header.Set("Accept-Encoding", "gzip")
					req.Header.Set("Range", "bytes=0-10")
					rec := httptest.NewRecorder()
					h.ServeHTTP(rec, req)
					if rec.Code != http.StatusPartialContent || rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != "range-bytes" {
						t.Errorf("%s: range code=%d enc=%q body=%q", id, rec.Code, rec.Header().Get("Content-Encoding"), rec.Body.String())
					}
				case 7:
					req := httptest.NewRequest(http.MethodHead, "/api/head", nil)
					req.Header.Set("Accept-Encoding", "gzip")
					rec := httptest.NewRecorder()
					h.ServeHTTP(rec, req)
					if rec.Code != http.StatusOK || rec.Header().Get("Vary") != "Accept-Encoding" || rec.Header().Get("Content-Encoding") != "" {
						t.Errorf("%s: head code=%d vary=%q enc=%q", id, rec.Code, rec.Header().Get("Vary"), rec.Header().Get("Content-Encoding"))
					}
				}
			}
		}(g)
	}
	wg.Wait()
}
