package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type errRoundTripper struct {
	err error
}

func (e errRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, e.err
}

type errWriter struct {
	err error
}

func (e errWriter) Write([]byte) (int, error) {
	return 0, e.err
}

type errReadCloser struct {
	data []byte
	read bool
	err  error
}

func (e *errReadCloser) Read(p []byte) (int, error) {
	if !e.read && len(e.data) > 0 {
		e.read = true
		n := copy(p, e.data)
		return n, nil
	}
	return 0, e.err
}

func (e *errReadCloser) Close() error { return nil }

func TestExpectedAssetName(t *testing.T) {
	cases := []struct {
		goos, goarch string
		want         string
	}{
		{"linux", "amd64", "zenit-ops-linux-amd64"},
		{"linux", "arm64", "zenit-ops-linux-arm64"},
		{"darwin", "arm64", "zenit-ops-darwin-arm64"},
		{"windows", "amd64", "zenit-ops-windows-amd64.exe"},
		{"windows", "arm64", "zenit-ops-windows-arm64.exe"},
	}
	for _, tc := range cases {
		if got := ExpectedAssetName(tc.goos, tc.goarch); got != tc.want {
			t.Errorf("ExpectedAssetName(%q, %q) = %q, want %q", tc.goos, tc.goarch, got, tc.want)
		}
	}
}

func TestNormalizeVersionAndNew(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "0.0.0"},
		{"   ", "0.0.0"},
		{"v", "0.0.0"},
		{"  v1.2.3  ", "1.2.3"},
		{"1.2.3", "1.2.3"},
		{"vv1.2.3", "v1.2.3"},
		{"v0.4.0-beta.1+meta", "0.4.0-beta.1+meta"},
	}
	for _, tc := range cases {
		if got := normalizeVersion(tc.in); got != tc.want {
			t.Errorf("normalizeVersion(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	u := New("  v1.5.0  ")
	if u.Repo != DefaultRepo || u.APIBase != DefaultAPIBase || u.CurrentVersion != "1.5.0" {
		t.Fatalf("unexpected New() defaults: %+v", u)
	}
	if u.HTTPClient == nil || u.HTTPClient.Timeout != 2*time.Minute {
		t.Fatalf("unexpected HTTPClient: %+v", u.HTTPClient)
	}
}

func TestCompareVersionsEdgeCases(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		// Empty / shorthand / extra components
		{"", "0.0.0", 0},
		{"v", "0.0.0", 0},
		{"  ", "v0.0.0", 0},
		{"1", "1.0.0", 0},
		{"1.2", "1.2.0", 0},
		{"1.2.3.4", "1.2.3", 0},
		{"a.b.c", "0.0.0", 0},
		// Major, minor, patch ordering both directions
		{"0.9.9", "1.0.0", -1},
		{"2.0.0", "1.9.9", 1},
		{"1.2.0", "1.10.0", -1},
		{"1.10.0", "1.2.0", 1},
		{"1.2.3", "1.2.4", -1},
		{"1.2.4", "1.2.3", 1},
		// Trailing dash / empty pre-release
		{"1.0.0-", "1.0.0", 0},
		{"1.0.0-   ", "1.0.0", 0},
		// Pre-release length & mixed segment ordering
		{"0.2.0-alpha.1", "0.2.0-alpha", 1},
		{"0.2.0-alpha", "0.2.0-beta", -1},
		{"0.2.0-beta", "0.2.0-alpha", 1},
		{"0.2.0-alpha.beta", "0.2.0-alpha.1", 1},
		{"0.2.0-alpha", "0.2.0-1", 1},
		{"0.2.0-1a", "0.2.0-2", 1},
		{"0.2.0-alpha.1.0", "0.2.0-alpha.1.2", -1},
		{"0.2.0-01", "0.2.0-1", 0},
		{"0.2.0-alpha..1", "0.2.0-alpha.0.1", 1}, // "" is non-numeric, so numeric "0" < non-numeric ""
		// Arbitrarily large numeric identifiers (exceed uint64 max)
		{"1.0.0-99999999999999999999", "1.0.0-100000000000000000000", -1},
		{"1.0.0-100000000000000000000", "1.0.0-99999999999999999999", 1},
		{"1.0.0-99999999999999999998", "1.0.0-99999999999999999999", -1},
		{"1.0.0-99999999999999999999", "1.0.0-99999999999999999998", 1},
		{"1.0.0-0099999999999999999999", "1.0.0-99999999999999999999", 0},
	}

	for _, tc := range cases {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestIsASCIIUnsignedInt(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"", false},
		{"0", true},
		{"1234567890", true},
		{"-1", false},
		{"+1", false},
		{"1a", false},
		{"1.2", false},
		{" 1", false},
	}
	for _, tc := range cases {
		if got := isASCIIUnsignedInt(tc.in); got != tc.want {
			t.Errorf("isASCIIUnsignedInt(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestParseChecksumEdgeCases(t *testing.T) {
	const (
		hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		hashB = "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
		hashC = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	)
	content := strings.Join([]string{
		"# comment line",
		"",
		"malformed-single-column",
		hashA + "  zenit-ops-linux-amd64.exe",
		hashB + " *zenit-ops-linux-amd64",
		hashC + "\tzenit-ops-darwin-arm64  extra-field",
	}, "\r\n")

	if got := parseChecksum(content, "zenit-ops-linux-amd64"); got != strings.ToLower(hashB) {
		t.Fatalf("expected asterisk binary-mode hash lowercased, got %q", got)
	}
	if got := parseChecksum(content, "zenit-ops-darwin-arm64"); got != hashC {
		t.Fatalf("expected tab-separated hash, got %q", got)
	}
	if got := parseChecksum(content, "zenit-ops-windows-amd64.exe"); got != "" {
		t.Fatalf("expected empty hash for absent file, got %q", got)
	}
	if got := parseChecksum("", "zenit-ops-linux-amd64"); got != "" {
		t.Fatalf("expected empty hash for empty content, got %q", got)
	}
	if got := parseChecksum(hashA+" zenit-ops-linux-amd64\n", "zenit-ops-linux"); got != "" {
		t.Fatalf("expected exact match only, got %q", got)
	}
}

func TestCheckErrorsAndEdgeCases(t *testing.T) {
	t.Run("not found 404", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("Accept"); got != "application/vnd.github+json" {
				t.Errorf("unexpected Accept header: %q", got)
			}
			if got := r.Header.Get("User-Agent"); got != "zenit-ops/0.5.0" {
				t.Errorf("unexpected User-Agent header: %q", got)
			}
			if r.URL.Path != "/repos/org/repo/releases/latest" {
				t.Errorf("unexpected request path: %q", r.URL.Path)
			}
			http.NotFound(w, r)
		}))
		defer srv.Close()

		u := &Updater{
			Repo:           "org/repo",
			APIBase:        srv.URL + "/",
			CurrentVersion: "0.5.0",
			HTTPClient:     srv.Client(),
			GOOS:           "linux",
			GOARCH:         "amd64",
		}
		res := u.Check(context.Background())
		if res.UpdateAvailable || res.LatestVersion != "0.5.0" || !strings.Contains(res.Error, "Noch kein GitHub Release") {
			t.Fatalf("unexpected 404 CheckResult: %+v", res)
		}
	})

	t.Run("non-200 status 500", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "boom", http.StatusInternalServerError)
		}))
		defer srv.Close()

		u := &Updater{
			Repo:           DefaultRepo,
			APIBase:        srv.URL,
			CurrentVersion: "0.5.0",
			HTTPClient:     srv.Client(),
			GOOS:           "linux",
			GOARCH:         "amd64",
		}
		res := u.Check(context.Background())
		if res.UpdateAvailable || res.Error != "GitHub API Status 500" {
			t.Fatalf("unexpected 500 CheckResult: %+v", res)
		}
	})

	t.Run("invalid json body", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("{not-valid-json"))
		}))
		defer srv.Close()

		u := &Updater{
			Repo:           DefaultRepo,
			APIBase:        srv.URL,
			CurrentVersion: "0.5.0",
			HTTPClient:     srv.Client(),
			GOOS:           "linux",
			GOARCH:         "amd64",
		}
		res := u.Check(context.Background())
		if !strings.Contains(res.Error, "Release-Antwort ungültig") {
			t.Fatalf("expected invalid JSON error, got %+v", res)
		}
	})

	t.Run("invalid request URL", func(t *testing.T) {
		u := &Updater{
			Repo:           DefaultRepo,
			APIBase:        "://invalid-url",
			CurrentVersion: "0.5.0",
			HTTPClient:     &http.Client{},
			GOOS:           "linux",
			GOARCH:         "amd64",
		}
		res := u.Check(context.Background())
		if res.Error == "" {
			t.Fatal("expected URL error")
		}
	})

	t.Run("transport error", func(t *testing.T) {
		u := &Updater{
			Repo:           DefaultRepo,
			APIBase:        "http://example.invalid",
			CurrentVersion: "0.5.0",
			HTTPClient:     &http.Client{Transport: errRoundTripper{err: errors.New("dial failed")}},
			GOOS:           "linux",
			GOARCH:         "amd64",
		}
		res := u.Check(context.Background())
		if !strings.Contains(res.Error, "GitHub Release-Prüfung fehlgeschlagen") || !strings.Contains(res.Error, "dial failed") {
			t.Fatalf("expected wrapped transport error, got %+v", res)
		}
	})

	t.Run("context canceled", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		}))
		defer srv.Close()

		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		u := &Updater{
			Repo:           DefaultRepo,
			APIBase:        srv.URL,
			CurrentVersion: "0.5.0",
			HTTPClient:     srv.Client(),
			GOOS:           "linux",
			GOARCH:         "amd64",
		}
		res := u.Check(ctx)
		if !strings.Contains(res.Error, "GitHub Release-Prüfung fehlgeschlagen") {
			t.Fatalf("expected context cancel error, got %+v", res)
		}
	})

	t.Run("newer release missing platform asset and trims notes", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName:     "v0.9.0",
				HTMLURL:     "https://example.invalid/release",
				Body:        "  release notes  \n",
				PublishedAt: "2026-12-20T00:00:00Z",
				Assets: []ReleaseAsset{
					{Name: "zenit-ops-darwin-arm64", BrowserDownloadURL: "http://example.invalid/other"},
					{Name: "checksums.txt", BrowserDownloadURL: "http://example.invalid/checksums.txt"},
				},
			})
		}))
		defer srv.Close()

		u := &Updater{
			Repo:           DefaultRepo,
			APIBase:        srv.URL,
			CurrentVersion: "0.5.0",
			HTTPClient:     srv.Client(),
			GOOS:           "windows",
			GOARCH:         "amd64",
		}
		res := u.Check(context.Background())
		if res.Error != "" || res.UpdateAvailable || res.LatestVersion != "0.9.0" {
			t.Fatalf("expected no update without matching asset, got %+v", res)
		}
		if res.AssetName != "zenit-ops-windows-amd64.exe" || res.ReleaseNotes != "release notes" || res.ChecksumsURL == "" {
			t.Fatalf("unexpected release metadata: %+v", res)
		}
	})
}

func TestApplyEdgeCases(t *testing.T) {
	newPayload := []byte("#!/bin/sh\necho updated-v2\n")
	sum := sha256.Sum256(newPayload)
	validHash := hex.EncodeToString(sum[:])

	makeServer := func(t *testing.T, goos, goarch, tag, checksumsBody string, checksumStatus, binStatus int, binPayload []byte, omitChecksums bool) *httptest.Server {
		t.Helper()
		assetName := ExpectedAssetName(goos, goarch)
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/repos/" + DefaultRepo + "/releases/latest":
				assets := []ReleaseAsset{
					{Name: assetName, BrowserDownloadURL: srv.URL + "/download/" + assetName},
				}
				if !omitChecksums {
					assets = append(assets, ReleaseAsset{
						Name:               "checksums.txt",
						BrowserDownloadURL: srv.URL + "/download/checksums.txt",
					})
				}
				_ = json.NewEncoder(w).Encode(githubRelease{TagName: tag, Assets: assets})
			case "/download/checksums.txt":
				if checksumStatus != http.StatusOK {
					http.Error(w, "checksum err", checksumStatus)
					return
				}
				_, _ = w.Write([]byte(checksumsBody))
			case "/download/" + assetName:
				if binStatus != http.StatusOK {
					http.Error(w, "bin err", binStatus)
					return
				}
				_, _ = w.Write(binPayload)
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(srv.Close)
		return srv
	}

	assertNoTempFiles := func(t *testing.T, dir string) {
		t.Helper()
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("ReadDir(%s): %v", dir, err)
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".zenit-ops-update-") {
				t.Errorf("leftover temp file found: %s", e.Name())
			}
		}
	}

	t.Run("check error propagates", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		}))
		defer srv.Close()

		u := &Updater{Repo: DefaultRepo, APIBase: srv.URL, CurrentVersion: "0.1.0", HTTPClient: srv.Client(), GOOS: "linux", GOARCH: "amd64"}
		if _, err := u.Apply(context.Background(), filepath.Join(t.TempDir(), "bin")); err == nil {
			t.Fatal("expected error from 404 Check")
		}
	})

	t.Run("already up to date", func(t *testing.T) {
		srv := makeServer(t, "linux", "amd64", "v0.2.0", "", http.StatusOK, http.StatusOK, nil, false)
		u := &Updater{Repo: DefaultRepo, APIBase: srv.URL, CurrentVersion: "0.2.0", HTTPClient: srv.Client(), GOOS: "linux", GOARCH: "amd64"}
		res, err := u.Apply(context.Background(), filepath.Join(t.TempDir(), "bin"))
		if err != nil {
			t.Fatalf("Apply: %v", err)
		}
		if res.Applied || res.InstalledVersion != "0.2.0" || res.PreviousVersion != "0.2.0" || !strings.Contains(res.Message, "bereits aktuell") {
			t.Fatalf("unexpected ApplyResult: %+v", res)
		}
	})

	t.Run("empty target path resolves executable then fails closed without checksums", func(t *testing.T) {
		srv := makeServer(t, "linux", "amd64", "v0.2.0", "", http.StatusOK, http.StatusOK, newPayload, true)
		u := &Updater{Repo: DefaultRepo, APIBase: srv.URL, CurrentVersion: "0.1.0", HTTPClient: srv.Client(), GOOS: "linux", GOARCH: "amd64"}
		_, err := u.Apply(context.Background(), "")
		if err == nil || !strings.Contains(err.Error(), "kein checksums.txt") {
			t.Fatalf("expected missing checksums error, got %v", err)
		}
	})

	t.Run("checksum download 404", func(t *testing.T) {
		srv := makeServer(t, "linux", "amd64", "v0.2.0", "", http.StatusNotFound, http.StatusOK, newPayload, false)
		u := &Updater{Repo: DefaultRepo, APIBase: srv.URL, CurrentVersion: "0.1.0", HTTPClient: srv.Client(), GOOS: "linux", GOARCH: "amd64"}
		dir := t.TempDir()
		_, err := u.Apply(context.Background(), filepath.Join(dir, "zenit-ops"))
		if err == nil || !strings.Contains(err.Error(), "checksums.txt laden fehlgeschlagen") {
			t.Fatalf("expected checksum download error, got %v", err)
		}
		assertNoTempFiles(t, dir)
	})

	t.Run("missing checksum entry for asset", func(t *testing.T) {
		body := validHash + "  other-asset\n"
		srv := makeServer(t, "linux", "amd64", "v0.2.0", body, http.StatusOK, http.StatusOK, newPayload, false)
		u := &Updater{Repo: DefaultRepo, APIBase: srv.URL, CurrentVersion: "0.1.0", HTTPClient: srv.Client(), GOOS: "linux", GOARCH: "amd64"}
		dir := t.TempDir()
		_, err := u.Apply(context.Background(), filepath.Join(dir, "zenit-ops"))
		if err == nil || !strings.Contains(err.Error(), "kein SHA256-Eintrag") {
			t.Fatalf("expected missing entry error, got %v", err)
		}
		assertNoTempFiles(t, dir)
	})

	t.Run("checksum wrong length", func(t *testing.T) {
		body := "deadbeef  zenit-ops-linux-amd64\n"
		srv := makeServer(t, "linux", "amd64", "v0.2.0", body, http.StatusOK, http.StatusOK, newPayload, false)
		u := &Updater{Repo: DefaultRepo, APIBase: srv.URL, CurrentVersion: "0.1.0", HTTPClient: srv.Client(), GOOS: "linux", GOARCH: "amd64"}
		dir := t.TempDir()
		_, err := u.Apply(context.Background(), filepath.Join(dir, "zenit-ops"))
		if err == nil || !strings.Contains(err.Error(), "ungültiger SHA256-Eintrag") {
			t.Fatalf("expected invalid checksum length error, got %v", err)
		}
		assertNoTempFiles(t, dir)
	})

	t.Run("checksum non-hex 64 chars", func(t *testing.T) {
		body := strings.Repeat("z", 64) + "  zenit-ops-linux-amd64\n"
		srv := makeServer(t, "linux", "amd64", "v0.2.0", body, http.StatusOK, http.StatusOK, newPayload, false)
		u := &Updater{Repo: DefaultRepo, APIBase: srv.URL, CurrentVersion: "0.1.0", HTTPClient: srv.Client(), GOOS: "linux", GOARCH: "amd64"}
		dir := t.TempDir()
		_, err := u.Apply(context.Background(), filepath.Join(dir, "zenit-ops"))
		if err == nil || !strings.Contains(err.Error(), "ungültiger SHA256-Eintrag") {
			t.Fatalf("expected non-hex checksum error, got %v", err)
		}
		assertNoTempFiles(t, dir)
	})

	t.Run("temp file create fails for missing directory", func(t *testing.T) {
		body := validHash + "  zenit-ops-linux-amd64\n"
		srv := makeServer(t, "linux", "amd64", "v0.2.0", body, http.StatusOK, http.StatusOK, newPayload, false)
		u := &Updater{Repo: DefaultRepo, APIBase: srv.URL, CurrentVersion: "0.1.0", HTTPClient: srv.Client(), GOOS: "linux", GOARCH: "amd64"}
		missingTarget := filepath.Join(t.TempDir(), "does-not-exist", "zenit-ops")
		_, err := u.Apply(context.Background(), missingTarget)
		if err == nil || !strings.Contains(err.Error(), "temporäre Update-Datei") {
			t.Fatalf("expected temp file error, got %v", err)
		}
	})

	t.Run("binary download 404 cleans up temp file", func(t *testing.T) {
		body := validHash + "  zenit-ops-linux-amd64\n"
		srv := makeServer(t, "linux", "amd64", "v0.2.0", body, http.StatusOK, http.StatusNotFound, nil, false)
		u := &Updater{Repo: DefaultRepo, APIBase: srv.URL, CurrentVersion: "0.1.0", HTTPClient: srv.Client(), GOOS: "linux", GOARCH: "amd64"}
		dir := t.TempDir()
		target := filepath.Join(dir, "zenit-ops")
		_ = os.WriteFile(target, []byte("keep"), 0o755)
		_, err := u.Apply(context.Background(), target)
		if err == nil || !strings.Contains(err.Error(), "Binary-Download fehlgeschlagen") {
			t.Fatalf("expected binary download error, got %v", err)
		}
		if got, _ := os.ReadFile(target); string(got) != "keep" {
			t.Fatalf("original binary modified: %q", string(got))
		}
		assertNoTempFiles(t, dir)
	})

	t.Run("uppercase checksum with asterisk binary mode and windows backup", func(t *testing.T) {
		body := strings.ToUpper(validHash) + " *zenit-ops-windows-amd64.exe\n"
		srv := makeServer(t, "windows", "amd64", "v0.3.0", body, http.StatusOK, http.StatusOK, newPayload, false)
		u := &Updater{Repo: DefaultRepo, APIBase: srv.URL, CurrentVersion: "0.1.0", HTTPClient: srv.Client(), GOOS: "windows", GOARCH: "amd64"}
		dir := t.TempDir()
		target := filepath.Join(dir, "zenit-ops.exe")
		if err := os.WriteFile(target, []byte("old-win"), 0o755); err != nil {
			t.Fatal(err)
		}

		res, err := u.Apply(context.Background(), target)
		if err != nil {
			t.Fatalf("Apply windows: %v", err)
		}
		if !res.Applied || !res.RestartRequired || res.InstalledVersion != "0.3.0" || res.SHA256 != validHash {
			t.Fatalf("unexpected ApplyResult: %+v", res)
		}
		if got, _ := os.ReadFile(target); string(got) != string(newPayload) {
			t.Fatalf("expected updated windows binary, got %q", string(got))
		}
		if got, _ := os.ReadFile(target + ".old"); string(got) != "old-win" {
			t.Fatalf("expected backup .old binary, got %q", string(got))
		}
		assertNoTempFiles(t, dir)
	})

	t.Run("replace failure when target is non-empty directory", func(t *testing.T) {
		body := validHash + "  zenit-ops-linux-amd64\n"
		srv := makeServer(t, "linux", "amd64", "v0.3.0", body, http.StatusOK, http.StatusOK, newPayload, false)
		u := &Updater{Repo: DefaultRepo, APIBase: srv.URL, CurrentVersion: "0.1.0", HTTPClient: srv.Client(), GOOS: "linux", GOARCH: "amd64"}
		dir := t.TempDir()
		targetDir := filepath.Join(dir, "zenit-ops")
		if err := os.Mkdir(targetDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(targetDir, "child"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}

		_, err := u.Apply(context.Background(), targetDir)
		if err == nil || !strings.Contains(err.Error(), "Binary ersetzen fehlgeschlagen") {
			t.Fatalf("expected replaceBinary error, got %v", err)
		}
		assertNoTempFiles(t, dir)
	})

	t.Run("checksums.txt truncated at 1MiB limit", func(t *testing.T) {
		// Place valid checksum strictly past 1 MiB to prove downloadBytes enforces maxBytes.
		hugeBody := strings.Repeat("# padding line\n", 80000) + validHash + "  zenit-ops-linux-amd64\n"
		srv := makeServer(t, "linux", "amd64", "v0.3.0", hugeBody, http.StatusOK, http.StatusOK, newPayload, false)
		u := &Updater{Repo: DefaultRepo, APIBase: srv.URL, CurrentVersion: "0.1.0", HTTPClient: srv.Client(), GOOS: "linux", GOARCH: "amd64"}
		_, err := u.Apply(context.Background(), filepath.Join(t.TempDir(), "zenit-ops"))
		if err == nil || !strings.Contains(err.Error(), "kein SHA256-Eintrag") {
			t.Fatalf("expected entry past 1MiB limit to be omitted, got %v", err)
		}
	})
}

func TestReplaceBinaryWindowsEdgeCases(t *testing.T) {
	t.Run("replaces existing backup and binary", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "app.exe")
		newBin := filepath.Join(dir, "app.new")
		_ = os.WriteFile(target+".old", []byte("stale-backup"), 0o644)
		_ = os.WriteFile(target, []byte("current"), 0o644)
		_ = os.WriteFile(newBin, []byte("next"), 0o644)

		if err := replaceBinary(target, newBin, true); err != nil {
			t.Fatalf("replaceBinary: %v", err)
		}
		if got, _ := os.ReadFile(target); string(got) != "next" {
			t.Fatalf("target = %q, want next", string(got))
		}
		if got, _ := os.ReadFile(target + ".old"); string(got) != "current" {
			t.Fatalf("backup = %q, want current", string(got))
		}
	})

	t.Run("installs when target does not exist yet", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "app.exe")
		newBin := filepath.Join(dir, "app.new")
		_ = os.WriteFile(newBin, []byte("fresh"), 0o644)

		if err := replaceBinary(target, newBin, true); err != nil {
			t.Fatalf("replaceBinary: %v", err)
		}
		if got, _ := os.ReadFile(target); string(got) != "fresh" {
			t.Fatalf("target = %q, want fresh", string(got))
		}
	})

	t.Run("rolls back backup when new binary rename fails", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "app.exe")
		missingNew := filepath.Join(dir, "missing.new")
		_ = os.WriteFile(target, []byte("safe-original"), 0o644)

		if err := replaceBinary(target, missingNew, true); err == nil {
			t.Fatal("expected error when newPath does not exist")
		}
		if got, err := os.ReadFile(target); err != nil || string(got) != "safe-original" {
			t.Fatalf("expected rollback to restore original binary, got %q err=%v", string(got), err)
		}
	})

	t.Run("returns error when moving target to backup fails", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "app.exe")
		newBin := filepath.Join(dir, "app.new")
		_ = os.WriteFile(target, []byte("current"), 0o644)
		_ = os.WriteFile(newBin, []byte("next"), 0o644)

		// Non-empty directory at target.old cannot be removed or overwritten by os.Rename.
		backupDir := target + ".old"
		if err := os.Mkdir(backupDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(backupDir, "keep"), []byte("1"), 0o644); err != nil {
			t.Fatal(err)
		}

		if err := replaceBinary(target, newBin, true); err == nil {
			t.Fatal("expected error when backup rename fails")
		}
		if got, _ := os.ReadFile(target); string(got) != "current" {
			t.Fatalf("target should stay intact, got %q", string(got))
		}
	})
}

func TestDownloadHelpersAndRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != "zenit-ops/1.0.0" {
			t.Errorf("unexpected User-Agent: %q", got)
		}
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/data", http.StatusFound)
		case "/data":
			_, _ = w.Write([]byte("0123456789"))
		case "/empty":
			w.WriteHeader(http.StatusOK)
		case "/forbidden":
			http.Error(w, "denied", http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	u := &Updater{
		CurrentVersion: "1.0.0",
		HTTPClient:     srv.Client(),
	}

	// downloadBytes: redirect + limit
	b, err := u.downloadBytes(context.Background(), srv.URL+"/redirect", 4)
	if err != nil || string(b) != "0123" {
		t.Fatalf("downloadBytes limit = %q, err=%v", string(b), err)
	}
	if _, err := u.downloadBytes(context.Background(), "://bad", 16); err == nil {
		t.Fatal("expected invalid URL error")
	}
	if _, err := u.downloadBytes(context.Background(), srv.URL+"/forbidden", 16); err == nil || !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("expected HTTP 403 error, got %v", err)
	}
	if _, err := (&Updater{CurrentVersion: "1.0.0", HTTPClient: &http.Client{Transport: errRoundTripper{err: errors.New("offline")}}}).downloadBytes(context.Background(), "http://example.invalid", 16); err == nil {
		t.Fatal("expected transport error")
	}

	// downloadToFile: empty body SHA256, redirect, errors
	emptySum := sha256.Sum256(nil)
	var buf strings.Builder
	gotSum, err := u.downloadToFile(context.Background(), srv.URL+"/empty", &buf)
	if err != nil || gotSum != hex.EncodeToString(emptySum[:]) || buf.Len() != 0 {
		t.Fatalf("downloadToFile empty = %q (%d bytes) err=%v", gotSum, buf.Len(), err)
	}
	if _, err := u.downloadToFile(context.Background(), "://bad", io.Discard); err == nil {
		t.Fatal("expected invalid URL error")
	}
	if _, err := u.downloadToFile(context.Background(), srv.URL+"/forbidden", io.Discard); err == nil || !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("expected HTTP 403 error, got %v", err)
	}
	if _, err := u.downloadToFile(context.Background(), srv.URL+"/data", errWriter{err: errors.New("disk full")}); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("expected writer error, got %v", err)
	}
	if _, err := (&Updater{CurrentVersion: "1.0.0", HTTPClient: &http.Client{Transport: errRoundTripper{err: errors.New("offline")}}}).downloadToFile(context.Background(), "http://example.invalid", io.Discard); err == nil {
		t.Fatal("expected transport error")
	}

	// downloadToFile: mid-stream read error
	midStreamClient := &http.Client{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       &errReadCloser{data: []byte("partial"), err: errors.New("stream reset")},
				Header:     make(http.Header),
			}, nil
		}),
	}
	if _, err := (&Updater{CurrentVersion: "1.0.0", HTTPClient: midStreamClient}).downloadToFile(context.Background(), "http://example.invalid", io.Discard); err == nil || !strings.Contains(err.Error(), "stream reset") {
		t.Fatalf("expected stream read error, got %v", err)
	}

	// Verify downloadToFile follows redirects safely on mock server
	buf.Reset()
	wantDataSum := sha256.Sum256([]byte("0123456789"))
	gotSum, err = u.downloadToFile(context.Background(), srv.URL+"/redirect", &buf)
	if err != nil || gotSum != hex.EncodeToString(wantDataSum[:]) || buf.String() != "0123456789" {
		t.Fatalf("downloadToFile redirect = %q %q err=%v", gotSum, buf.String(), err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestCleanupOldBinary(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	oldPath := exe + ".old"
	created := false
	f, err := os.OpenFile(oldPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		created = true
		_, _ = f.WriteString("old")
		_ = f.Close()
		t.Cleanup(func() { _ = os.Remove(oldPath) })
	}

	CleanupOldBinary()

	if created {
		if _, err := os.Stat(oldPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected %s to be removed by CleanupOldBinary, stat err=%v", oldPath, err)
		}
	}
	// Calling again when absent should be a safe no-op.
	CleanupOldBinary()
}

func TestHTTPClientTimeoutHonoredOnSlowMock(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
			fmt.Fprint(w, "{}")
		case <-r.Context().Done():
		}
	}))
	defer func() {
		close(release)
		srv.Close()
	}()

	client := srv.Client()
	client.Timeout = 25 * time.Millisecond
	u := &Updater{
		Repo:           DefaultRepo,
		APIBase:        srv.URL,
		CurrentVersion: "0.1.0",
		HTTPClient:     client,
		GOOS:           "linux",
		GOARCH:         "amd64",
	}
	res := u.Check(context.Background())
	if !strings.Contains(res.Error, "GitHub Release-Prüfung fehlgeschlagen") {
		t.Fatalf("expected timeout error from slow mock server, got %+v", res)
	}
}
