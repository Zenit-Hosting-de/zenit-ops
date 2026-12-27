package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

const (
	defaultViewportWidth      = 1440
	defaultViewportHeight     = 900
	defaultMaxSnapChars       = 4000
	maxLogEntries             = 200
	maxTrackedRequests        = 500
	maxRetainedScreenshots    = 100
	maxErrorResponseBodyBytes = 4096
	errBodyFetchTimeout       = 1500 * time.Millisecond
	cdpStartupTimeout         = 35 * time.Second
	cdpDefaultCallTimeout     = 30 * time.Second
)

var reDevToolsWS = regexp.MustCompile(`DevTools listening on (ws://[^\s]+)`)

// ConsoleEntry records a single browser console message or uncaught JS exception.
type ConsoleEntry struct {
	Level     string    `json:"level"`
	Text      string    `json:"text"`
	URL       string    `json:"url,omitempty"`
	Line      int       `json:"line,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// NetworkError records an HTTP >= 400 response or failed network request.
type NetworkError struct {
	URL          string    `json:"url"`
	Method       string    `json:"method,omitempty"`
	Status       int       `json:"status,omitempty"`
	ErrorText    string    `json:"errorText,omitempty"`
	ResourceType string    `json:"resourceType,omitempty"`
	ResponseBody string    `json:"responseBody,omitempty"`
	Timestamp    time.Time `json:"timestamp"`
	seq          int64
}

// InteractiveElement describes a visible interactive DOM element and a unique CSS selector for it.
type InteractiveElement struct {
	Tag         string `json:"tag"`
	Role        string `json:"role,omitempty"`
	Text        string `json:"text,omitempty"`
	Selector    string `json:"selector"`
	Type        string `json:"type,omitempty"`
	Name        string `json:"name,omitempty"`
	Href        string `json:"href,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	AriaLabel   string `json:"ariaLabel,omitempty"`
}

// DOMSnapshot holds a compact, LLM- and UI-friendly structural snapshot of the current page.
type DOMSnapshot struct {
	URL          string               `json:"url"`
	Title        string               `json:"title"`
	Headings     []string             `json:"headings"`
	Elements     []InteractiveElement `json:"elements"`
	TextPreview  string               `json:"textPreview"`
	ElementCount int                  `json:"elementCount"`
}

// NavigateResult summarizes the outcome of navigating to a URL.
type NavigateResult struct {
	URL           string `json:"url"`
	Title         string `json:"title"`
	Status        int    `json:"status"`
	ConsoleErrors int    `json:"consoleErrors"`
	NetworkErrors int    `json:"networkErrors"`
	DurationMs    int64  `json:"durationMs"`
}

// StatusInfo describes the availability and live state of the managed headless browser.
type StatusInfo struct {
	Available      bool   `json:"available"`
	BinaryPath     string `json:"binaryPath"`
	Running        bool   `json:"running"`
	CurrentURL     string `json:"currentUrl"`
	Title          string `json:"title"`
	ViewportWidth  int    `json:"viewportWidth"`
	ViewportHeight int    `json:"viewportHeight"`
	ConsoleCount   int    `json:"consoleCount"`
	ConsoleErrors  int    `json:"consoleErrors"`
	NetworkErrors  int    `json:"networkErrors"`
	LastScreenshot string `json:"lastScreenshot,omitempty"`
}

// FindBrowserBinary discovers an installed Chrome, Chromium, Edge, or Brave executable.
// It checks ZENIT_BROWSER_BIN first, then PATH entries, then standard OS install paths.
func FindBrowserBinary() string {
	if custom := strings.TrimSpace(os.Getenv("ZENIT_BROWSER_BIN")); custom != "" {
		if isExecutableFile(custom) {
			return custom
		}
		if p, err := exec.LookPath(custom); err == nil && p != "" {
			return p
		}
	}

	candidates := []string{
		"google-chrome",
		"google-chrome-stable",
		"chromium",
		"chromium-browser",
		"msedge",
		"brave-browser",
	}
	for _, name := range candidates {
		if p, err := exec.LookPath(name); err == nil && p != "" {
			return p
		}
	}

	var paths []string
	switch runtime.GOOS {
	case "darwin":
		paths = []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
		}
	case "windows":
		paths = []string{
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
			`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
			`C:\Program Files\BraveSoftware\Brave-Browser\Application\brave.exe`,
		}
		if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
			paths = append(paths,
				filepath.Join(localAppData, `Google\Chrome\Application\chrome.exe`),
				filepath.Join(localAppData, `Microsoft\Edge\Application\msedge.exe`),
			)
		}
	default:
		paths = []string{
			"/usr/bin/google-chrome",
			"/usr/bin/google-chrome-stable",
			"/usr/bin/chromium",
			"/usr/bin/chromium-browser",
			"/snap/bin/chromium",
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		}
	}

	for _, p := range paths {
		if isExecutableFile(p) {
			return p
		}
	}
	return ""
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

type trackedRequest struct {
	URL          string
	Method       string
	ResourceType string
}

// Manager controls a lazily-started, reusable headless Chromium CDP session.
type Manager struct {
	dataDir string

	// runMu serializes high-level multi-step operations (RunTest, AuditPage) so concurrent
	// runs cannot interleave navigations or corrupt shared console/network logs.
	runMu sync.Mutex

	lifecycleMu sync.Mutex
	sess        *cdpSession
	closing     bool
	closeActive int

	stateMu          sync.RWMutex
	selfListenAddr   string
	currentURL       string
	title            string
	viewportWidth    int
	viewportHeight   int
	lastScreenshot   string
	consoleLogs      []ConsoleEntry
	networkErrors    []NetworkError
	reqMeta          map[string]trackedRequest
	pendingErrBodies map[string]int64
	docStatus        int

	shotSeq       atomic.Int64
	netErrSeq     atomic.Int64
	pendingBodies atomic.Int32
	errBodyWG     sync.WaitGroup
	testStoreMu   sync.Mutex
}

// SetSelfListenAddr configures an instance-specific Zenit Ops listen address to block from browser navigation.
func (m *Manager) SetSelfListenAddr(addr string) {
	if m == nil {
		return
	}
	m.stateMu.Lock()
	m.selfListenAddr = strings.TrimSpace(addr)
	m.stateMu.Unlock()
}

// NewManager creates a new browser Manager. When dataDir is non-empty, screenshots
// and E2E test run histories are persisted under dataDir.
func NewManager(dataDir string) *Manager {
	return &Manager{
		dataDir:          strings.TrimSpace(dataDir),
		viewportWidth:    defaultViewportWidth,
		viewportHeight:   defaultViewportHeight,
		consoleLogs:      make([]ConsoleEntry, 0, 32),
		networkErrors:    make([]NetworkError, 0, 16),
		reqMeta:          make(map[string]trackedRequest, 64),
		pendingErrBodies: make(map[string]int64, 16),
	}
}

// Status returns the current browser availability and live session metrics without launching Chromium.
func (m *Manager) Status() StatusInfo {
	bin := FindBrowserBinary()

	m.lifecycleMu.Lock()
	running := m.sess != nil && !m.sess.isClosed()
	m.lifecycleMu.Unlock()

	m.stateMu.RLock()
	defer m.stateMu.RUnlock()

	consoleErrs := 0
	for _, entry := range m.consoleLogs {
		if entry.Level == "error" {
			consoleErrs++
		}
	}

	return StatusInfo{
		Available:      bin != "",
		BinaryPath:     bin,
		Running:        running,
		CurrentURL:     m.currentURL,
		Title:          m.title,
		ViewportWidth:  m.viewportWidth,
		ViewportHeight: m.viewportHeight,
		ConsoleCount:   len(m.consoleLogs),
		ConsoleErrors:  consoleErrs,
		NetworkErrors:  len(m.networkErrors),
		LastScreenshot: m.lastScreenshot,
	}
}

// EnsureStarted launches headless Chromium and attaches a CDP WebSocket session if not already running.
func (m *Manager) EnsureStarted(ctx context.Context) error {
	_, err := m.ensureSession(ctx)
	return err
}

func (m *Manager) ensureSession(ctx context.Context) (*cdpSession, error) {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	if m.sess != nil && !m.sess.isClosed() {
		return m.sess, nil
	}
	if m.sess != nil {
		_ = m.sess.close()
		m.sess = nil
	}

	bin := FindBrowserBinary()
	if bin == "" {
		return nil, errors.New("no Chrome/Chromium/Edge browser binary found; set ZENIT_BROWSER_BIN or install Chromium/Chrome")
	}

	m.stateMu.RLock()
	vw, vh := m.viewportWidth, m.viewportHeight
	m.stateMu.RUnlock()
	if vw <= 0 {
		vw = defaultViewportWidth
	}
	if vh <= 0 {
		vh = defaultViewportHeight
	}

	sess, err := startCDPSession(ctx, bin, vw, vh, m.handleCDPEvent)
	if err != nil {
		return nil, err
	}

	initCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	for _, method := range []string{"Page.enable", "Runtime.enable", "Network.enable", "DOM.enable"} {
		if _, err := sess.call(initCtx, method, nil); err != nil {
			_ = sess.close()
			return nil, fmt.Errorf("cdp %s failed: %w", method, err)
		}
	}

	// Ensure emulated viewport matches Manager state from the start.
	_, _ = sess.call(initCtx, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width":             vw,
		"height":            vh,
		"deviceScaleFactor": 1,
		"mobile":            vw <= 600,
	})

	m.sess = sess
	return sess, nil
}

// Close shuts down the active CDP WebSocket, terminates the browser process, and cleans up its temp profile.
func (m *Manager) Close() error {
	m.lifecycleMu.Lock()
	m.closeActive++
	m.closing = true
	sess := m.sess
	m.sess = nil
	m.lifecycleMu.Unlock()

	defer func() {
		m.lifecycleMu.Lock()
		m.closeActive--
		if m.closeActive == 0 {
			m.closing = false
		}
		m.lifecycleMu.Unlock()
	}()

	var err error
	if sess != nil {
		err = sess.close()
	}
	m.errBodyWG.Wait()
	return err
}

// SetViewport resizes the headless browser viewport using CDP Emulation.setDeviceMetricsOverride.
func (m *Manager) SetViewport(ctx context.Context, width, height int) error {
	if width < 100 || height < 100 {
		return fmt.Errorf("invalid viewport dimensions %dx%d (minimum 100x100)", width, height)
	}
	sess, err := m.ensureSession(ctx)
	if err != nil {
		return err
	}
	_, err = sess.call(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width":             width,
		"height":            height,
		"deviceScaleFactor": 1,
		"mobile":            width <= 600,
	})
	if err != nil {
		return fmt.Errorf("set viewport failed: %w", err)
	}
	m.stateMu.Lock()
	m.viewportWidth = width
	m.viewportHeight = height
	m.stateMu.Unlock()
	return nil
}

// Navigate loads targetURL (must be http:// or https://), resets console/network error buffers,
// waits for the page load event and a brief settle period, and returns page metadata & error counts.
func (m *Manager) Navigate(ctx context.Context, targetURL string) (NavigateResult, error) {
	return m.navigateInternal(ctx, targetURL, true)
}

func (m *Manager) navigateInternal(ctx context.Context, targetURL string, clearLogs bool) (NavigateResult, error) {
	rawURL := strings.TrimSpace(targetURL)
	if _, err := m.validateNavigationURL(ctx, rawURL); err != nil {
		return NavigateResult{}, err
	}

	sess, err := m.ensureSession(ctx)
	if err != nil {
		return NavigateResult{}, err
	}

	start := time.Now()
	if clearLogs {
		m.ClearLogs()
	} else {
		m.stateMu.Lock()
		m.docStatus = 0
		m.stateMu.Unlock()
	}

	loadCh := sess.addLoadWaiter()
	defer sess.removeLoadWaiter(loadCh)

	resRaw, err := sess.call(ctx, "Page.navigate", map[string]any{
		"url": rawURL,
	})
	if err != nil {
		return NavigateResult{}, fmt.Errorf("navigate failed: %w", err)
	}

	var navResp struct {
		FrameID   string `json:"frameId"`
		LoaderID  string `json:"loaderId"`
		ErrorText string `json:"errorText"`
	}
	if len(resRaw) > 0 {
		_ = json.Unmarshal(resRaw, &navResp)
	}
	if navResp.ErrorText != "" {
		return NavigateResult{}, fmt.Errorf("navigation error: %s", navResp.ErrorText)
	}

	// Only wait for Page.loadEventFired when a new document loader was initiated.
	if navResp.LoaderID != "" {
		waitTimeout := 25 * time.Second
		if deadline, ok := ctx.Deadline(); ok {
			if rem := time.Until(deadline); rem > 0 && rem < waitTimeout {
				waitTimeout = rem
			}
		}
		timer := time.NewTimer(waitTimeout)
		select {
		case <-loadCh:
		case <-timer.C:
		case <-sess.done:
			timer.Stop()
			return NavigateResult{}, errors.New("browser session closed during navigation")
		case <-ctx.Done():
			timer.Stop()
			return NavigateResult{}, ctx.Err()
		}
		timer.Stop()
	}

	// Brief settle period so immediate startup scripts / fetch calls complete.
	settleTimer := time.NewTimer(200 * time.Millisecond)
	select {
	case <-settleTimer.C:
	case <-ctx.Done():
		settleTimer.Stop()
		return NavigateResult{}, ctx.Err()
	}

	m.waitPendingErrorBodies(ctx, 500*time.Millisecond)

	currentURL := rawURL
	title := ""
	if metaVal, evalErr := m.Eval(ctx, `({url: location.href, title: document.title || ""})`); evalErr == nil {
		if mp, ok := metaVal.(map[string]any); ok {
			if u, ok := mp["url"].(string); ok && u != "" {
				currentURL = u
			}
			if t, ok := mp["title"].(string); ok {
				title = t
			}
		}
	}

	m.stateMu.Lock()
	m.currentURL = currentURL
	m.title = title
	status := m.docStatus
	if status == 0 {
		status = http.StatusOK
	}
	consoleErrs := 0
	for _, entry := range m.consoleLogs {
		if entry.Level == "error" {
			consoleErrs++
		}
	}
	netErrs := len(m.networkErrors)
	m.stateMu.Unlock()

	return NavigateResult{
		URL:           currentURL,
		Title:         title,
		Status:        status,
		ConsoleErrors: consoleErrs,
		NetworkErrors: netErrs,
		DurationMs:    time.Since(start).Milliseconds(),
	}, nil
}

// Screenshot captures the current page as a PNG via Page.captureScreenshot.
// When Manager.dataDir is configured, the PNG is also saved under <dataDir>/screenshots/shot-<ts>.png
// and older screenshots beyond the retention cap (100) are pruned.
func (m *Manager) Screenshot(ctx context.Context, fullPage bool) (pngBytes []byte, savedPath string, dataURL string, err error) {
	sess, err := m.ensureSession(ctx)
	if err != nil {
		return nil, "", "", err
	}

	params := map[string]any{
		"format":      "png",
		"fromSurface": true,
	}
	if fullPage {
		params["captureBeyondViewport"] = true
	}

	resRaw, err := sess.call(ctx, "Page.captureScreenshot", params)
	if err != nil {
		return nil, "", "", fmt.Errorf("capture screenshot failed: %w", err)
	}

	var shotResp struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(resRaw, &shotResp); err != nil || shotResp.Data == "" {
		return nil, "", "", fmt.Errorf("empty screenshot data from browser")
	}

	pngBytes, err = base64.StdEncoding.DecodeString(shotResp.Data)
	if err != nil {
		return nil, "", "", fmt.Errorf("decode screenshot base64: %w", err)
	}

	dataURL = "data:image/png;base64," + shotResp.Data

	if m.dataDir != "" {
		dir := filepath.Join(m.dataDir, "screenshots")
		seq := m.shotSeq.Add(1)
		fileName := fmt.Sprintf("shot-%d-%06d.png", time.Now().UnixMilli(), seq)
		target := filepath.Join(dir, fileName)
		if writeErr := fsutil.WriteFileAtomicWithDir(target, pngBytes, 0o700, 0o600); writeErr == nil {
			savedPath = target
			pruneScreenshots(dir, maxRetainedScreenshots)
		}
	}

	m.stateMu.Lock()
	m.lastScreenshot = dataURL
	m.stateMu.Unlock()

	return pngBytes, savedPath, dataURL, nil
}

func pruneScreenshots(dir string, maxKeep int) {
	if maxKeep <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type shotFile struct {
		name    string
		modTime time.Time
		ts      int64
		seq     int64
	}
	shots := make([]shotFile, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".png") {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			continue
		}
		ts, seq := parseShotFileName(name)
		shots = append(shots, shotFile{
			name:    name,
			modTime: info.ModTime(),
			ts:      ts,
			seq:     seq,
		})
	}
	if len(shots) <= maxKeep {
		return
	}
	sort.Slice(shots, func(i, j int) bool {
		if !shots[i].modTime.Equal(shots[j].modTime) {
			return shots[i].modTime.After(shots[j].modTime)
		}
		if shots[i].ts != shots[j].ts {
			return shots[i].ts > shots[j].ts
		}
		if shots[i].seq != shots[j].seq {
			return shots[i].seq > shots[j].seq
		}
		return shots[i].name > shots[j].name
	})
	for _, old := range shots[maxKeep:] {
		_ = os.Remove(filepath.Join(dir, old.name))
	}
}

func parseShotFileName(name string) (int64, int64) {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if !strings.HasPrefix(base, "shot-") {
		return 0, 0
	}
	parts := strings.Split(strings.TrimPrefix(base, "shot-"), "-")
	if len(parts) < 2 {
		return 0, 0
	}
	ts, _ := strconv.ParseInt(parts[0], 10, 64)
	seq, _ := strconv.ParseInt(parts[1], 10, 64)
	return ts, seq
}
