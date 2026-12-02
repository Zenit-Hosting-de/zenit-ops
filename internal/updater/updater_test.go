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
	"testing"
)

func TestCompareVersions(t *testing.T) {
	if CompareVersions("0.1.0", "0.2.0") != -1 {
		t.Fatal("expected 0.1.0 < 0.2.0")
	}
	if CompareVersions("v0.2.0", "0.2.0") != 0 {
		t.Fatal("expected v0.2.0 == 0.2.0")
	}
	if CompareVersions("1.0.0", "0.9.9") != 1 {
		t.Fatal("expected 1.0.0 > 0.9.9")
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
