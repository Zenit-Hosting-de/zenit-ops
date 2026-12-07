package updater

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultRepo    = "Zenit-Hosting-de/zenit-ops"
	DefaultAPIBase = "https://api.github.com"
)

// maxBinaryBytes caps the release binary download; real builds are far smaller.
var maxBinaryBytes int64 = 500 << 20

// ReleaseAsset describes a downloadable file attached to a GitHub Release.
type ReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

// CheckResult reports whether a newer version is available on GitHub Releases.
type CheckResult struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	AssetName       string `json:"assetName"`
	DownloadURL     string `json:"downloadUrl,omitempty"`
	ChecksumsURL    string `json:"checksumsUrl,omitempty"`
	ReleaseURL      string `json:"releaseUrl,omitempty"`
	ReleaseNotes    string `json:"releaseNotes,omitempty"`
	PublishedAt     string `json:"publishedAt,omitempty"`
	Error           string `json:"error,omitempty"`
}

// ApplyResult reports the outcome of downloading, verifying, and installing an update.
type ApplyResult struct {
	Applied          bool   `json:"applied"`
	PreviousVersion  string `json:"previousVersion"`
	InstalledVersion string `json:"installedVersion"`
	BinaryPath       string `json:"binaryPath"`
	SHA256           string `json:"sha256"`
	RestartRequired  bool   `json:"restartRequired"`
	Message          string `json:"message"`
}

// Updater checks GitHub Releases and performs SHA256-verified atomic self-updates.
type Updater struct {
	Repo           string
	APIBase        string
	CurrentVersion string
	HTTPClient     *http.Client
	GOOS           string
	GOARCH         string
}

// New creates an Updater for Zenit-Hosting-de/zenit-ops.
func New(currentVersion string) *Updater {
	return &Updater{
		Repo:           DefaultRepo,
		APIBase:        DefaultAPIBase,
		CurrentVersion: normalizeVersion(currentVersion),
		HTTPClient:     &http.Client{Timeout: 2 * time.Minute},
		GOOS:           runtime.GOOS,
		GOARCH:         runtime.GOARCH,
	}
}

// ExpectedAssetName returns the canonical release asset filename for goos/goarch.
func ExpectedAssetName(goos, goarch string) string {
	name := fmt.Sprintf("zenit-ops-%s-%s", goos, goarch)
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

// CleanupOldBinary removes leftover *.old binary files created during Windows self-updates.
func CleanupOldBinary() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	_ = os.Remove(exe + ".old")
}

type githubRelease struct {
	TagName     string         `json:"tag_name"`
	HTMLURL     string         `json:"html_url"`
	Body        string         `json:"body"`
	PublishedAt string         `json:"published_at"`
	Assets      []ReleaseAsset `json:"assets"`
}

// Check queries GitHub Releases for the latest version and matching platform binary.
func (u *Updater) Check(ctx context.Context) CheckResult {
	assetName := ExpectedAssetName(u.GOOS, u.GOARCH)
	res := CheckResult{
		CurrentVersion: u.CurrentVersion,
		AssetName:      assetName,
	}

	url := fmt.Sprintf("%s/repos/%s/releases/latest", strings.TrimRight(u.APIBase, "/"), u.Repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "zenit-ops/"+u.CurrentVersion)

	resp, err := u.HTTPClient.Do(req)
	if err != nil {
		res.Error = fmt.Sprintf("GitHub Release-Prüfung fehlgeschlagen: %v", err)
		return res
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		res.LatestVersion = u.CurrentVersion
		res.Error = "Noch kein GitHub Release veröffentlicht."
		return res
	}
	if resp.StatusCode != http.StatusOK {
		res.Error = fmt.Sprintf("GitHub API Status %d", resp.StatusCode)
		return res
	}

	var rel githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		res.Error = fmt.Sprintf("Release-Antwort ungültig: %v", err)
		return res
	}

	res.LatestVersion = normalizeVersion(rel.TagName)
	res.ReleaseURL = rel.HTMLURL
	res.ReleaseNotes = strings.TrimSpace(rel.Body)
	res.PublishedAt = rel.PublishedAt

	for _, a := range rel.Assets {
		if a.Name == assetName {
			res.DownloadURL = a.BrowserDownloadURL
		}
		if a.Name == "checksums.txt" {
			res.ChecksumsURL = a.BrowserDownloadURL
		}
	}

	res.UpdateAvailable = CompareVersions(u.CurrentVersion, res.LatestVersion) < 0 && res.DownloadURL != ""
	return res
}

// Apply downloads the latest matching binary, verifies its SHA256 against checksums.txt
// (when published), and atomically replaces targetBinaryPath (or current os.Executable if empty).
func (u *Updater) Apply(ctx context.Context, targetBinaryPath string) (*ApplyResult, error) {
	chk := u.Check(ctx)
	if chk.Error != "" {
		return nil, errors.New(chk.Error)
	}
	if !chk.UpdateAvailable {
		return &ApplyResult{
			Applied:          false,
			PreviousVersion:  chk.CurrentVersion,
			InstalledVersion: chk.CurrentVersion,
			Message:          fmt.Sprintf("Zenit Ops v%s ist bereits aktuell.", chk.CurrentVersion),
		}, nil
	}
	if chk.DownloadURL == "" {
		return nil, fmt.Errorf("kein Release-Binary (%s) für %s/%s gefunden", chk.AssetName, u.GOOS, u.GOARCH)
	}

	if targetBinaryPath == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, fmt.Errorf("aktuellen Binary-Pfad ermitteln: %w", err)
		}
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		targetBinaryPath = exe
	}

	// Require checksums.txt in the release (fail-closed: never install unverified binaries)
	if strings.TrimSpace(chk.ChecksumsURL) == "" {
		return nil, fmt.Errorf("kein checksums.txt im Release v%s gefunden — Update aus Sicherheitsgründen abgebrochen (SHA256-Prüfung erforderlich)", chk.LatestVersion)
	}
	checksumBody, err := u.downloadBytes(ctx, chk.ChecksumsURL, 1024*1024)
	if err != nil {
		return nil, fmt.Errorf("checksums.txt laden fehlgeschlagen: %w", err)
	}
	expectedHash := parseChecksum(string(checksumBody), chk.AssetName)
	if expectedHash == "" {
		return nil, fmt.Errorf("kein SHA256-Eintrag für %s in checksums.txt", chk.AssetName)
	}
	if len(expectedHash) != 64 {
		return nil, fmt.Errorf("ungültiger SHA256-Eintrag für %s in checksums.txt", chk.AssetName)
	}
	if _, decErr := hex.DecodeString(expectedHash); decErr != nil {
		return nil, fmt.Errorf("ungültiger SHA256-Eintrag für %s in checksums.txt: %w", chk.AssetName, decErr)
	}

	// Download new binary into temp file in the same directory for atomic rename
	dir := filepath.Dir(targetBinaryPath)
	tmpFile, err := os.CreateTemp(dir, ".zenit-ops-update-*")
	if err != nil {
		return nil, fmt.Errorf("temporäre Update-Datei in %s anlegen: %w", dir, err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	actualHash, err := u.downloadToFile(ctx, chk.DownloadURL, tmpFile)
	closeErr := tmpFile.Close()
	if err != nil {
		return nil, fmt.Errorf("Binary-Download fehlgeschlagen: %w", err)
	}
	if closeErr != nil {
		return nil, closeErr
	}

	if !strings.EqualFold(actualHash, expectedHash) {
		return nil, fmt.Errorf("SHA256-Prüfung fehlgeschlagen: erwartet %s, erhalten %s", expectedHash, actualHash)
	}

	if err := os.Chmod(tmpPath, 0o755); err != nil && u.GOOS != "windows" {
		return nil, fmt.Errorf("chmod update binary: %w", err)
	}

	if err := replaceBinary(targetBinaryPath, tmpPath, u.GOOS == "windows"); err != nil {
		return nil, fmt.Errorf("Binary ersetzen fehlgeschlagen: %w", err)
	}
	cleanupTmp = false

	return &ApplyResult{
		Applied:          true,
		PreviousVersion:  chk.CurrentVersion,
		InstalledVersion: chk.LatestVersion,
		BinaryPath:       targetBinaryPath,
		SHA256:           actualHash,
		RestartRequired:  true,
		Message:          fmt.Sprintf("Update auf v%s installiert (SHA256 verifiziert). Bitte Zenit Ops neu starten.", chk.LatestVersion),
	}, nil
}

func replaceBinary(targetPath, newPath string, isWindows bool) error {
	if isWindows {
		backupPath := targetPath + ".old"
		_ = os.Remove(backupPath)
		if _, err := os.Stat(targetPath); err == nil {
			if err := os.Rename(targetPath, backupPath); err != nil {
				return err
			}
		}
		if err := os.Rename(newPath, targetPath); err != nil {
			// Rollback backup on failure
			_ = os.Rename(backupPath, targetPath)
			return err
		}
		return nil
	}
	return os.Rename(newPath, targetPath)
}

func (u *Updater) downloadBytes(ctx context.Context, url string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "zenit-ops/"+u.CurrentVersion)
	resp, err := u.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}

func (u *Updater) downloadToFile(ctx context.Context, url string, dst io.Writer) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "zenit-ops/"+u.CurrentVersion)
	resp, err := u.HTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxBinaryBytes {
		return "", fmt.Errorf("Download zu groß (%d Bytes, Limit %d)", resp.ContentLength, maxBinaryBytes)
	}
	hasher := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, hasher), io.LimitReader(resp.Body, maxBinaryBytes+1))
	if err != nil {
		return "", err
	}
	if n > maxBinaryBytes {
		return "", fmt.Errorf("Download überschreitet das Limit von %d Bytes", maxBinaryBytes)
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func parseChecksum(content, filename string) string {
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 2 {
			name := strings.TrimPrefix(fields[1], "*")
			if name == filename {
				return strings.ToLower(strings.TrimSpace(fields[0]))
			}
		}
	}
	return ""
}

func normalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	if v == "" {
		return "0.0.0"
	}
	return v
}

// CompareVersions compares two semantic version strings (e.g. "0.1.0" vs "0.2.0", "0.2.0-rc1" vs "0.2.0")
// following SemVer 2.0.0 precedence rules.
// Returns -1 if a < b, 0 if equal, 1 if a > b.
func CompareVersions(a, b string) int {
	va := parseSemver(normalizeVersion(a))
	vb := parseSemver(normalizeVersion(b))
	for i := 0; i < 3; i++ {
		if va.core[i] < vb.core[i] {
			return -1
		}
		if va.core[i] > vb.core[i] {
			return 1
		}
	}
	return comparePreRelease(va.pre, vb.pre)
}

type parsedSemver struct {
	core [3]int
	pre  []string
}

func parseSemver(v string) parsedSemver {
	// Build metadata (+...) does not affect version precedence per SemVer 2.0.0 §10.
	if plusIdx := strings.IndexByte(v, '+'); plusIdx != -1 {
		v = v[:plusIdx]
	}

	var pre []string
	if dashIdx := strings.IndexByte(v, '-'); dashIdx != -1 {
		preStr := strings.TrimSpace(v[dashIdx+1:])
		if preStr != "" {
			pre = strings.Split(preStr, ".")
		}
		v = v[:dashIdx]
	}

	parts := strings.Split(v, ".")
	var core [3]int
	for i := 0; i < len(parts) && i < 3; i++ {
		n, _ := strconv.Atoi(parts[i])
		core[i] = n
	}
	return parsedSemver{core: core, pre: pre}
}

func comparePreRelease(a, b []string) int {
	if len(a) == 0 && len(b) == 0 {
		return 0
	}
	// A pre-release version always has lower precedence than a normal version (0.2.0-rc1 < 0.2.0).
	if len(a) == 0 {
		return 1
	}
	if len(b) == 0 {
		return -1
	}

	minLen := len(a)
	if len(b) < minLen {
		minLen = len(b)
	}
	for i := 0; i < minLen; i++ {
		if a[i] == b[i] {
			continue
		}
		aNum := isASCIIUnsignedInt(a[i])
		bNum := isASCIIUnsignedInt(b[i])
		switch {
		case aNum && bNum:
			na, errA := strconv.ParseUint(a[i], 10, 64)
			nb, errB := strconv.ParseUint(b[i], 10, 64)
			if errA == nil && errB == nil {
				if na < nb {
					return -1
				}
				if na > nb {
					return 1
				}
				continue
			}
			// Fallback for arbitrarily large numeric identifiers.
			ta := strings.TrimLeft(a[i], "0")
			tb := strings.TrimLeft(b[i], "0")
			if len(ta) != len(tb) {
				if len(ta) < len(tb) {
					return -1
				}
				return 1
			}
			if ta < tb {
				return -1
			}
			if ta > tb {
				return 1
			}
		case aNum && !bNum:
			// Numeric identifiers always have lower precedence than non-numeric identifiers.
			return -1
		case !aNum && bNum:
			return 1
		default:
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}

	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	return 0
}

func isASCIIUnsignedInt(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
