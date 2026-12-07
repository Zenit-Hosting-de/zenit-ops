package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.0", "0.2.0", -1},
		{"v0.2.0", "0.2.0", 0},
		{"1.0.0", "0.9.9", 1},
		// Pre-release vs stable release
		{"0.2.0-rc1", "0.2.0", -1},
		{"0.2.0", "0.2.0-rc1", 1},
		{"v0.2.0-alpha", "v0.2.0", -1},
		// Pre-release ordering (lexical & numeric dot-separated)
		{"0.2.0-alpha", "0.2.0-beta", -1},
		{"0.2.0-alpha", "0.2.0-alpha.1", -1},
		{"0.2.0-alpha.1", "0.2.0-alpha.beta", -1},
		{"0.2.0-rc.2", "0.2.0-rc.10", -1},
		{"0.2.0-rc.10", "0.2.0-rc.2", 1},
		{"0.2.0-rc1", "0.2.0-rc1", 0},
		{"0.2.0-1", "0.2.0-alpha", -1},
		// Build metadata must be ignored for precedence
		{"0.2.0+build.1", "0.2.0+build.2", 0},
		{"0.2.0-rc.1+sha.aaa", "0.2.0-rc.1+sha.bbb", 0},
		{"0.2.0-rc.1+sha.aaa", "0.2.0+sha.bbb", -1},
	}

	for _, tc := range cases {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}

	u := New("0.2.0-rc1")
	if u.HTTPClient == nil || u.HTTPClient.Timeout != 2*time.Minute {
		t.Fatalf("expected New() HTTPClient.Timeout == 2m, got %v", u.HTTPClient)
	}
}

func TestUpdaterCheckAndApplyWithSHA256(t *testing.T) {
	newPayload := []byte("#!/bin/sh\necho zenit-ops-0.2.0\n")
	sum := sha256.Sum256(newPayload)
	sumHex := hex.EncodeToString(sum[:])
	assetName := ExpectedAssetName("linux", "amd64")

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/Zenit-Hosting-de/zenit-ops/releases/latest":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName:     "v0.2.0",
				HTMLURL:     "https://github.com/Zenit-Hosting-de/zenit-ops/releases/tag/v0.2.0",
				Body:        "Neue Features und Fixes",
				PublishedAt: "2026-12-01T12:00:00Z",
				Assets: []ReleaseAsset{
					{Name: assetName, BrowserDownloadURL: srv.URL + "/download/" + assetName, Size: int64(len(newPayload))},
					{Name: "checksums.txt", BrowserDownloadURL: srv.URL + "/download/checksums.txt"},
				},
			})
		case "/download/" + assetName:
			_, _ = w.Write(newPayload)
		case "/download/checksums.txt":
			_, _ = w.Write([]byte(sumHex + "  " + assetName + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	u := &Updater{
		Repo:           DefaultRepo,
		APIBase:        srv.URL,
		CurrentVersion: "0.1.0",
		HTTPClient:     srv.Client(),
		GOOS:           "linux",
		GOARCH:         "amd64",
	}

	chk := u.Check(context.Background())
	if !chk.UpdateAvailable || chk.LatestVersion != "0.2.0" {
		t.Fatalf("expected update available to 0.2.0, got %+v", chk)
	}

	targetBin := filepath.Join(t.TempDir(), "zenit-ops")
	if err := os.WriteFile(targetBin, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	res, err := u.Apply(context.Background(), targetBin)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !res.Applied || res.InstalledVersion != "0.2.0" || res.SHA256 != sumHex {
		t.Fatalf("unexpected ApplyResult: %+v", res)
	}

	got, err := os.ReadFile(targetBin)
	if err != nil || string(got) != string(newPayload) {
		t.Fatalf("binary was not atomically replaced: %q %v", string(got), err)
	}
}

func TestUpdaterRejectsBadSHA256(t *testing.T) {
	assetName := ExpectedAssetName("linux", "amd64")
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/Zenit-Hosting-de/zenit-ops/releases/latest":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "v0.2.0",
				Assets: []ReleaseAsset{
					{Name: assetName, BrowserDownloadURL: srv.URL + "/download/" + assetName},
					{Name: "checksums.txt", BrowserDownloadURL: srv.URL + "/download/checksums.txt"},
				},
			})
		case "/download/" + assetName:
			_, _ = w.Write([]byte("corrupted-payload"))
		case "/download/checksums.txt":
			_, _ = w.Write([]byte("0000000000000000000000000000000000000000000000000000000000000000  " + assetName + "\n"))
		}
	}))
	defer srv.Close()

	u := &Updater{
		Repo:           DefaultRepo,
		APIBase:        srv.URL,
		CurrentVersion: "0.1.0",
		HTTPClient:     srv.Client(),
		GOOS:           "linux",
		GOARCH:         "amd64",
	}

	targetBin := filepath.Join(t.TempDir(), "zenit-ops")
	_ = os.WriteFile(targetBin, []byte("original-safe"), 0o755)

	if _, err := u.Apply(context.Background(), targetBin); err == nil {
		t.Fatal("expected SHA256 mismatch error")
	}
	got, _ := os.ReadFile(targetBin)
	if string(got) != "original-safe" {
		t.Fatalf("original binary must stay intact on checksum failure, got %q", string(got))
	}
	assertOnlyTarget := func() {
		t.Helper()
		entries, _ := os.ReadDir(filepath.Dir(targetBin))
		if len(entries) != 1 {
			t.Fatalf("partial download left behind: %v", entries)
		}
	}
	assertOnlyTarget()

	// An oversized download is refused and leaves nothing behind.
	defer func(old int64) { maxBinaryBytes = old }(maxBinaryBytes)
	maxBinaryBytes = 8
	if _, err := u.Apply(context.Background(), targetBin); err == nil || !strings.Contains(err.Error(), "Limit") {
		t.Fatalf("expected size limit error, got %v", err)
	}
	assertOnlyTarget()
}

func TestUpdaterFailsClosedWhenChecksumsMissing(t *testing.T) {
	assetName := ExpectedAssetName("linux", "amd64")
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/Zenit-Hosting-de/zenit-ops/releases/latest":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "v0.2.0",
				Assets: []ReleaseAsset{
					{Name: assetName, BrowserDownloadURL: srv.URL + "/download/" + assetName},
					// checksums.txt intentionally omitted
				},
			})
		case "/download/" + assetName:
			_, _ = w.Write([]byte("unverified-binary-payload"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	u := &Updater{
		Repo:           DefaultRepo,
		APIBase:        srv.URL,
		CurrentVersion: "0.1.0",
		HTTPClient:     srv.Client(),
		GOOS:           "linux",
		GOARCH:         "amd64",
	}

	targetBin := filepath.Join(t.TempDir(), "zenit-ops")
	if err := os.WriteFile(targetBin, []byte("original-safe"), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := u.Apply(context.Background(), targetBin); err == nil {
		t.Fatal("expected Apply to fail closed when checksums.txt is missing from release")
	}
	got, _ := os.ReadFile(targetBin)
	if string(got) != "original-safe" {
		t.Fatalf("original binary must remain intact when checksums.txt is missing, got %q", string(got))
	}
}
