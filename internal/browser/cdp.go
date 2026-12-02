package browser

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

const (
	defaultViewportWidth  = 1440
	defaultViewportHeight = 900
	defaultMaxSnapChars   = 4000
	maxLogEntries         = 200
	maxTrackedRequests    = 500
	cdpStartupTimeout     = 35 * time.Second
	cdpDefaultCallTimeout = 30 * time.Second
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
	Timestamp    time.Time `json:"timestamp"`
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

var (
	browserSelfListenMu    sync.RWMutex
	browserSelfListenAddrs []string

	browserMetadataPrefixes = []netip.Prefix{
		netip.MustParsePrefix("169.254.0.0/16"),
		netip.MustParsePrefix("fe80::/10"),
		netip.MustParsePrefix("fd00:ec2::254/128"),
		netip.MustParsePrefix("100.100.100.200/32"),
	}
)

// RegisterSelfListenAddr registers Zenit Ops's own HTTP listen address (e.g. "127.0.0.1:4310" or ":3333")
// so headless browser navigation and audits cannot target Zenit Ops's own admin HTTP API.
// Passing an empty string clears previously registered addresses.
func RegisterSelfListenAddr(addr string) {
	browserSelfListenMu.Lock()
	defer browserSelfListenMu.Unlock()
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		browserSelfListenAddrs = nil
		return
	}
	for _, existing := range browserSelfListenAddrs {
		if existing == trimmed {
			return
		}
	}
	browserSelfListenAddrs = append(browserSelfListenAddrs, trimmed)
}

// Manager controls a lazily-started, reusable headless Chromium CDP session.
type Manager struct {
	dataDir string

	lifecycleMu sync.Mutex
	sess        *cdpSession

	stateMu        sync.RWMutex
	selfListenAddr string
	currentURL     string
	title          string
	viewportWidth  int
	viewportHeight int
	lastScreenshot string
	consoleLogs    []ConsoleEntry
	networkErrors  []NetworkError
	reqMeta        map[string]trackedRequest
	docStatus      int

	shotSeq     atomic.Int64
	testStoreMu sync.Mutex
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
		dataDir:        strings.TrimSpace(dataDir),
		viewportWidth:  defaultViewportWidth,
		viewportHeight: defaultViewportHeight,
		consoleLogs:    make([]ConsoleEntry, 0, 32),
		networkErrors:  make([]NetworkError, 0, 16),
		reqMeta:        make(map[string]trackedRequest, 64),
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
	sess := m.sess
	m.sess = nil
	m.lifecycleMu.Unlock()

	if sess == nil {
		return nil
	}
	return sess.close()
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
	rawURL := strings.TrimSpace(targetURL)
	if _, err := m.validateNavigationURL(ctx, rawURL); err != nil {
		return NavigateResult{}, err
	}

	sess, err := m.ensureSession(ctx)
	if err != nil {
		return NavigateResult{}, err
	}

	start := time.Now()
	m.ClearLogs()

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
// When Manager.dataDir is configured, the PNG is also saved under <dataDir>/screenshots/shot-<ts>.png.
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
		if mkErr := os.MkdirAll(dir, 0o755); mkErr == nil {
			seq := m.shotSeq.Add(1)
			fileName := fmt.Sprintf("shot-%d-%d.png", time.Now().UnixMilli(), seq)
			target := filepath.Join(dir, fileName)
			if writeErr := os.WriteFile(target, pngBytes, 0o600); writeErr == nil {
				savedPath = target
			}
		}
	}

	m.stateMu.Lock()
	m.lastScreenshot = dataURL
	m.stateMu.Unlock()

	return pngBytes, savedPath, dataURL, nil
}

// DOMSnapshot collects visible headings, interactive elements with smart unique CSS selectors,
// and a compact text preview bounded by maxChars (default 4000).
func (m *Manager) DOMSnapshot(ctx context.Context, maxChars int) (DOMSnapshot, error) {
	if maxChars <= 0 {
		maxChars = defaultMaxSnapChars
	}

	script := fmt.Sprintf(`(() => {
		const maxChars = %d;
		const cssEscape = (v) => {
			if (window.CSS && typeof window.CSS.escape === 'function') return window.CSS.escape(v);
			return String(v).replace(/([!"#$%%&'()*+,.\/:;<=>?@[\\\]^`+"`"+`{|}~])/g, '\\$1');
		};
		const isVisible = (el) => {
			if (!el || el.nodeType !== 1) return false;
			const st = window.getComputedStyle(el);
			if (!st || st.display === 'none' || st.visibility === 'hidden' || parseFloat(st.opacity) === 0) return false;
			const rect = el.getBoundingClientRect();
			return rect.width > 0 || rect.height > 0 || el.offsetParent !== null;
		};
		const cleanText = (s, maxLen) => {
			const t = String(s || '').replace(/\s+/g, ' ').trim();
			return t.length > maxLen ? t.slice(0, maxLen - 1) + '…' : t;
		};
		const isUnique = (sel) => {
			try { return document.querySelectorAll(sel).length === 1; } catch { return false; }
		};
		const attrVal = (v) => String(v).replace(/\\/g, '\\\\').replace(/"/g, '\\"');
		const buildSelector = (el) => {
			if (el.id) {
				const idSel = '#' + cssEscape(el.id);
				if (isUnique(idSel)) return idSel;
			}
			const tag = el.tagName.toLowerCase();
			for (const attr of ['data-testid', 'data-cy', 'data-test', 'name', 'aria-label', 'placeholder']) {
				const val = el.getAttribute(attr);
				if (val && val.length <= 80) {
					const s = tag + '[' + attr + '="' + attrVal(val) + '"]';
					if (isUnique(s)) return s;
				}
			}
			const parts = [];
			let cur = el;
			while (cur && cur.nodeType === 1 && cur.tagName !== 'HTML') {
				if (cur.id) {
					const idSel = '#' + cssEscape(cur.id);
					if (isUnique(idSel)) {
						parts.unshift(idSel);
						break;
					}
				}
				const curTag = cur.tagName.toLowerCase();
				let idx = 1;
				let sib = cur.previousElementSibling;
				while (sib) {
					if (sib.tagName === cur.tagName) idx++;
					sib = sib.previousElementSibling;
				}
				const part = curTag + ':nth-of-type(' + idx + ')';
				parts.unshift(part);
				const candidate = parts.join(' > ');
				if (isUnique(candidate)) return candidate;
				cur = cur.parentElement;
			}
			return parts.join(' > ') || tag;
		};

		const headings = [];
		const seenHeadings = new Set();
		for (const h of document.querySelectorAll('h1, h2, h3, h4, [role="heading"]')) {
			if (!isVisible(h)) continue;
			const txt = cleanText(h.innerText || h.textContent, 160);
			if (txt && !seenHeadings.has(txt)) {
				seenHeadings.add(txt);
				headings.push(txt);
				if (headings.length >= 40) break;
			}
		}

		const interactiveNodes = document.querySelectorAll('a, button, input, select, textarea, [role="button"], [role="link"]');
		const elements = [];
		let totalVisible = 0;
		for (const el of interactiveNodes) {
			if (!isVisible(el)) continue;
			totalVisible++;
			if (elements.length >= 120) continue;
			const tag = el.tagName.toLowerCase();
			let txt = cleanText(el.innerText || el.textContent || '', 120);
			if (!txt && (tag === 'input' || tag === 'textarea')) {
				txt = cleanText(el.value || '', 80);
			}
			elements.push({
				tag,
				role: el.getAttribute('role') || '',
				text: txt,
				selector: buildSelector(el),
				type: el.getAttribute('type') || '',
				name: el.getAttribute('name') || '',
				href: tag === 'a' ? (el.getAttribute('href') || '') : '',
				placeholder: el.getAttribute('placeholder') || '',
				ariaLabel: el.getAttribute('aria-label') || ''
			});
		}

		const rawText = (document.body && (document.body.innerText || document.body.textContent)) || '';
		const normalizedText = rawText.replace(/[ \t]+/g, ' ').replace(/\n{3,}/g, '\n\n').trim();
		const textPreview = normalizedText.length > maxChars ? normalizedText.slice(0, maxChars) : normalizedText;

		return {
			url: location.href,
			title: document.title || '',
			headings,
			elements,
			textPreview,
			elementCount: totalVisible
		};
	})()`, maxChars)

	val, err := m.Eval(ctx, script)
	if err != nil {
		return DOMSnapshot{}, fmt.Errorf("dom snapshot failed: %w", err)
	}

	raw, err := json.Marshal(val)
	if err != nil {
		return DOMSnapshot{}, fmt.Errorf("marshal dom snapshot: %w", err)
	}

	var snap DOMSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return DOMSnapshot{}, fmt.Errorf("unmarshal dom snapshot: %w", err)
	}
	if snap.Headings == nil {
		snap.Headings = []string{}
	}
	if snap.Elements == nil {
		snap.Elements = []InteractiveElement{}
	}

	m.stateMu.Lock()
	if snap.URL != "" {
		m.currentURL = snap.URL
	}
	m.title = snap.Title
	m.stateMu.Unlock()

	return snap, nil
}

// Click finds an element by CSS selector first, falling back to visible text matching on clickable elements,
// scrolls it into view, clicks it, and returns a human-readable description of the clicked element.
func (m *Manager) Click(ctx context.Context, selectorOrText string) (string, error) {
	target := strings.TrimSpace(selectorOrText)
	if target == "" {
		return "", errors.New("click target must not be empty")
	}

	targetJSON, _ := json.Marshal(target)
	script := fmt.Sprintf(`(() => {
		const target = %s;
		const isVisible = (el) => {
			if (!el || el.nodeType !== 1) return false;
			const st = window.getComputedStyle(el);
			if (!st || st.display === 'none' || st.visibility === 'hidden' || parseFloat(st.opacity) === 0) return false;
			const rect = el.getBoundingClientRect();
			return rect.width > 0 || rect.height > 0 || el.offsetParent !== null;
		};
		const norm = (s) => String(s || '').replace(/\s+/g, ' ').trim();
		const lower = target.toLowerCase();

		let el = null;
		try {
			el = document.querySelector(target);
		} catch (_) {
			el = null;
		}

		if (!el) {
			const clickables = Array.from(document.querySelectorAll('button, a, [role="button"], [role="link"], input[type="submit"], input[type="button"], label, summary, [onclick]'))
				.filter(isVisible);
			const getLabel = (node) => norm(node.innerText || node.textContent || node.value || node.getAttribute('aria-label') || node.getAttribute('title') || '');
			el = clickables.find(n => getLabel(n).toLowerCase() === lower)
				|| clickables.find(n => getLabel(n).toLowerCase().includes(lower));
		}

		if (!el) {
			return { ok: false, error: 'element not found for selector or text: ' + target };
		}
		if (el.disabled) {
			return { ok: false, error: 'element is disabled: ' + target };
		}

		el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
		if (typeof el.focus === 'function') {
			try { el.focus(); } catch (_) {}
		}
		el.click();

		const tag = el.tagName.toLowerCase();
		const idPart = el.id ? '#' + el.id : '';
		const label = norm(el.innerText || el.textContent || el.value || el.getAttribute('aria-label') || '').slice(0, 80);
		return {
			ok: true,
			description: label ? (tag + idPart + ' ("' + label + '")') : (tag + idPart),
			url: location.href,
			title: document.title || ''
		};
	})()`, string(targetJSON))

	val, err := m.Eval(ctx, script)
	if err != nil {
		return "", fmt.Errorf("click eval failed: %w", err)
	}

	mp, ok := val.(map[string]any)
	if !ok {
		return "", errors.New("unexpected click evaluation response")
	}
	if okFlag, _ := mp["ok"].(bool); !okFlag {
		errMsg, _ := mp["error"].(string)
		if errMsg == "" {
			errMsg = fmt.Sprintf("click failed for %q", target)
		}
		return "", errors.New(errMsg)
	}

	// Allow immediate click handlers / microtasks to settle.
	timer := time.NewTimer(100 * time.Millisecond)
	select {
	case <-timer.C:
	case <-ctx.Done():
		timer.Stop()
		return "", ctx.Err()
	}

	if u, ok := mp["url"].(string); ok && u != "" {
		m.stateMu.Lock()
		m.currentURL = u
		if t, ok := mp["title"].(string); ok {
			m.title = t
		}
		m.stateMu.Unlock()
	}

	desc, _ := mp["description"].(string)
	return desc, nil
}

// Type finds an input, textarea, or contenteditable element by CSS selector, placeholder,
// aria-label, name, or label text, sets its value using the native value setter so Angular/React/Vue
// detect the update, and dispatches input + change events.
func (m *Manager) Type(ctx context.Context, selector, text string, clearFirst bool) error {
	target := strings.TrimSpace(selector)
	if target == "" {
		return errors.New("type target selector must not be empty")
	}

	targetJSON, _ := json.Marshal(target)
	textJSON, _ := json.Marshal(text)
	script := fmt.Sprintf(`(() => {
		const target = %s;
		const text = %s;
		const clearFirst = %t;
		const lower = target.toLowerCase();
		const norm = (s) => String(s || '').replace(/\s+/g, ' ').trim().toLowerCase();

		let el = null;
		try {
			el = document.querySelector(target);
		} catch (_) {
			el = null;
		}

		if (!el) {
			const inputs = Array.from(document.querySelectorAll('input, textarea, select, [contenteditable="true"], [role="textbox"]'));
			el = inputs.find(n =>
				norm(n.getAttribute('placeholder')) === lower ||
				norm(n.getAttribute('aria-label')) === lower ||
				norm(n.getAttribute('name')) === lower ||
				norm(n.id) === lower
			) || inputs.find(n =>
				norm(n.getAttribute('placeholder')).includes(lower) ||
				norm(n.getAttribute('aria-label')).includes(lower) ||
				norm(n.getAttribute('name')).includes(lower)
			);
			if (!el) {
				for (const lbl of document.querySelectorAll('label')) {
					if (norm(lbl.textContent).includes(lower)) {
						if (lbl.htmlFor) {
							el = document.getElementById(lbl.htmlFor);
						} else {
							el = lbl.querySelector('input, textarea, select');
						}
						if (el) break;
					}
				}
			}
		}

		if (!el) {
			return { ok: false, error: 'input element not found: ' + target };
		}

		el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
		if (typeof el.focus === 'function') {
			el.focus();
		}

		if (el.isContentEditable) {
			el.textContent = clearFirst ? text : ((el.textContent || '') + text);
		} else {
			const nextVal = clearFirst ? text : (String(el.value || '') + text);
			const proto = el.tagName === 'TEXTAREA'
				? window.HTMLTextAreaElement.prototype
				: el.tagName === 'SELECT'
					? window.HTMLSelectElement.prototype
					: window.HTMLInputElement.prototype;
			const desc = proto ? Object.getOwnPropertyDescriptor(proto, 'value') : null;
			if (desc && typeof desc.set === 'function') {
				desc.set.call(el, nextVal);
			} else {
				el.value = nextVal;
			}
		}

		el.dispatchEvent(new Event('input', { bubbles: true, cancelable: true }));
		el.dispatchEvent(new Event('change', { bubbles: true, cancelable: true }));
		return { ok: true };
	})()`, string(targetJSON), string(textJSON), clearFirst)

	val, err := m.Eval(ctx, script)
	if err != nil {
		return fmt.Errorf("type eval failed: %w", err)
	}
	mp, ok := val.(map[string]any)
	if !ok {
		return errors.New("unexpected type evaluation response")
	}
	if okFlag, _ := mp["ok"].(bool); !okFlag {
		errMsg, _ := mp["error"].(string)
		if errMsg == "" {
			errMsg = fmt.Sprintf("type failed for %q", target)
		}
		return errors.New(errMsg)
	}
	return nil
}

// Eval evaluates a JavaScript expression in the page context with returnByValue and awaitPromise enabled.
func (m *Manager) Eval(ctx context.Context, expression string) (any, error) {
	sess, err := m.ensureSession(ctx)
	if err != nil {
		return nil, err
	}

	resRaw, err := sess.call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
		"awaitPromise":  true,
	})
	if err != nil {
		return nil, fmt.Errorf("runtime evaluate failed: %w", err)
	}

	var evalResp struct {
		Result struct {
			Type        string          `json:"type"`
			Subtype     string          `json:"subtype"`
			Value       json.RawMessage `json:"value"`
			Description string          `json:"description"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
				Value       any    `json:"value"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(resRaw, &evalResp); err != nil {
		return nil, fmt.Errorf("unmarshal evaluate response: %w", err)
	}

	if evalResp.ExceptionDetails != nil {
		msg := evalResp.ExceptionDetails.Text
		if evalResp.ExceptionDetails.Exception != nil && evalResp.ExceptionDetails.Exception.Description != "" {
			msg = evalResp.ExceptionDetails.Exception.Description
		}
		return nil, fmt.Errorf("js exception: %s", msg)
	}

	if len(evalResp.Result.Value) == 0 || string(evalResp.Result.Value) == "undefined" {
		if evalResp.Result.Type == "undefined" {
			return nil, nil
		}
		if evalResp.Result.Description != "" {
			return evalResp.Result.Description, nil
		}
		return nil, nil
	}

	var decoded any
	if err := json.Unmarshal(evalResp.Result.Value, &decoded); err != nil {
		return string(evalResp.Result.Value), nil
	}
	return decoded, nil
}

// WaitFor polls until an element matching the CSS selector is present and visible, or until timeoutMs elapses.
func (m *Manager) WaitFor(ctx context.Context, selector string, timeoutMs int) error {
	sel := strings.TrimSpace(selector)
	if sel == "" {
		return errors.New("wait selector must not be empty")
	}
	if timeoutMs <= 0 {
		timeoutMs = 5000
	}

	selJSON, _ := json.Marshal(sel)
	expr := fmt.Sprintf(`(() => {
		try {
			const el = document.querySelector(%s);
			if (!el) return false;
			const st = window.getComputedStyle(el);
			if (!st || st.display === 'none' || st.visibility === 'hidden' || parseFloat(st.opacity) === 0) return false;
			return true;
		} catch (_) {
			return false;
		}
	})()`, string(selJSON))

	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	for {
		val, err := m.Eval(ctx, expr)
		if err != nil {
			return err
		}
		if found, _ := val.(bool); found {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timeout after %dms waiting for selector %q", timeoutMs, sel)
		}
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}
}

// ConsoleLogs returns a copy of captured console entries (up to 200 most recent).
func (m *Manager) ConsoleLogs() []ConsoleEntry {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()

	out := make([]ConsoleEntry, len(m.consoleLogs))
	copy(out, m.consoleLogs)
	return out
}

// NetworkErrors returns a copy of captured HTTP >= 400 responses and failed network requests (up to 200 most recent).
func (m *Manager) NetworkErrors() []NetworkError {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()

	out := make([]NetworkError, len(m.networkErrors))
	copy(out, m.networkErrors)
	return out
}

// ClearLogs clears the captured console log and network error ring buffers.
func (m *Manager) ClearLogs() {
	m.stateMu.Lock()
	m.consoleLogs = m.consoleLogs[:0]
	m.networkErrors = m.networkErrors[:0]
	m.reqMeta = make(map[string]trackedRequest, 64)
	m.docStatus = 0
	m.stateMu.Unlock()
}

func (m *Manager) appendConsole(entry ConsoleEntry) {
	m.stateMu.Lock()
	defer m.stateMu.Unlock()

	if len(m.consoleLogs) >= maxLogEntries {
		copy(m.consoleLogs, m.consoleLogs[1:])
		m.consoleLogs[len(m.consoleLogs)-1] = entry
		return
	}
	m.consoleLogs = append(m.consoleLogs, entry)
}

func (m *Manager) appendNetworkError(entry NetworkError) {
	m.stateMu.Lock()
	defer m.stateMu.Unlock()

	if len(m.networkErrors) >= maxLogEntries {
		copy(m.networkErrors, m.networkErrors[1:])
		m.networkErrors[len(m.networkErrors)-1] = entry
		return
	}
	m.networkErrors = append(m.networkErrors, entry)
}

func (m *Manager) handleCDPEvent(method string, params json.RawMessage) {
	switch method {
	case "Runtime.consoleAPICalled":
		var ev struct {
			Type string `json:"type"`
			Args []struct {
				Type                string          `json:"type"`
				Value               json.RawMessage `json:"value"`
				Description         string          `json:"description"`
				UnserializableValue string          `json:"unserializableValue"`
			} `json:"args"`
			StackTrace *struct {
				CallFrames []struct {
					URL        string `json:"url"`
					LineNumber int    `json:"lineNumber"`
				} `json:"callFrames"`
			} `json:"stackTrace"`
		}
		if err := json.Unmarshal(params, &ev); err != nil {
			return
		}
		parts := make([]string, 0, len(ev.Args))
		for _, arg := range ev.Args {
			switch {
			case len(arg.Value) > 0:
				var str string
				if err := json.Unmarshal(arg.Value, &str); err == nil {
					parts = append(parts, str)
				} else {
					parts = append(parts, string(arg.Value))
				}
			case arg.Description != "":
				parts = append(parts, arg.Description)
			case arg.UnserializableValue != "":
				parts = append(parts, arg.UnserializableValue)
			case arg.Type != "":
				parts = append(parts, arg.Type)
			}
		}

		level := strings.ToLower(ev.Type)
		switch level {
		case "warning":
			level = "warn"
		case "assert", "error":
			level = "error"
		case "info", "debug", "log":
		default:
			level = "log"
		}

		entry := ConsoleEntry{
			Level:     level,
			Text:      strings.Join(parts, " "),
			Timestamp: time.Now().UTC(),
		}
		if ev.StackTrace != nil && len(ev.StackTrace.CallFrames) > 0 {
			entry.URL = ev.StackTrace.CallFrames[0].URL
			entry.Line = ev.StackTrace.CallFrames[0].LineNumber + 1
		}
		m.appendConsole(entry)

	case "Runtime.exceptionThrown":
		var ev struct {
			ExceptionDetails struct {
				Text       string `json:"text"`
				URL        string `json:"url"`
				LineNumber int    `json:"lineNumber"`
				Exception  *struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		}
		if err := json.Unmarshal(params, &ev); err != nil {
			return
		}
		msg := ev.ExceptionDetails.Text
		if ev.ExceptionDetails.Exception != nil && ev.ExceptionDetails.Exception.Description != "" {
			msg = ev.ExceptionDetails.Exception.Description
		}
		m.appendConsole(ConsoleEntry{
			Level:     "error",
			Text:      msg,
			URL:       ev.ExceptionDetails.URL,
			Line:      ev.ExceptionDetails.LineNumber + 1,
			Timestamp: time.Now().UTC(),
		})

	case "Network.requestWillBeSent":
		var ev struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			Request   struct {
				URL    string `json:"url"`
				Method string `json:"method"`
			} `json:"request"`
		}
		if err := json.Unmarshal(params, &ev); err != nil || ev.RequestID == "" {
			return
		}
		m.stateMu.Lock()
		if len(m.reqMeta) >= maxTrackedRequests {
			m.reqMeta = make(map[string]trackedRequest, 64)
		}
		m.reqMeta[ev.RequestID] = trackedRequest{
			URL:          ev.Request.URL,
			Method:       ev.Request.Method,
			ResourceType: ev.Type,
		}
		m.stateMu.Unlock()

	case "Network.responseReceived":
		var ev struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			Response  struct {
				URL        string `json:"url"`
				Status     int    `json:"status"`
				StatusText string `json:"statusText"`
			} `json:"response"`
		}
		if err := json.Unmarshal(params, &ev); err != nil {
			return
		}
		m.stateMu.Lock()
		meta := m.reqMeta[ev.RequestID]
		if ev.Type == "Document" && ev.Response.Status > 0 {
			m.docStatus = ev.Response.Status
		}
		m.stateMu.Unlock()

		if ev.Response.Status >= 400 {
			reqURL := ev.Response.URL
			if reqURL == "" {
				reqURL = meta.URL
			}
			resType := ev.Type
			if resType == "" {
				resType = meta.ResourceType
			}
			m.appendNetworkError(NetworkError{
				URL:          reqURL,
				Method:       meta.Method,
				Status:       ev.Response.Status,
				ErrorText:    ev.Response.StatusText,
				ResourceType: resType,
				Timestamp:    time.Now().UTC(),
			})
		}

	case "Network.loadingFailed":
		var ev struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			ErrorText string `json:"errorText"`
			Canceled  bool   `json:"canceled"`
		}
		if err := json.Unmarshal(params, &ev); err != nil || ev.Canceled {
			return
		}
		m.stateMu.RLock()
		meta := m.reqMeta[ev.RequestID]
		m.stateMu.RUnlock()

		resType := ev.Type
		if resType == "" {
			resType = meta.ResourceType
		}
		m.appendNetworkError(NetworkError{
			URL:          meta.URL,
			Method:       meta.Method,
			Status:       0,
			ErrorText:    ev.ErrorText,
			ResourceType: resType,
			Timestamp:    time.Now().UTC(),
		})
	}
}

// --- Low-level CDP WebSocket session ---

type cdpRequest struct {
	ID     int64  `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type cdpMessage struct {
	ID     int64           `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *cdpError       `json:"error,omitempty"`
}

type cdpSession struct {
	cmd         *exec.Cmd
	userDataDir string
	ws          *websocket.Conn
	onEvent     func(method string, params json.RawMessage)

	writeMu   sync.Mutex
	nextID    atomic.Int64
	pendingMu sync.Mutex
	pending   map[int64]chan cdpMessage

	loadMu      sync.Mutex
	loadWaiters map[chan struct{}]struct{}

	done      chan struct{}
	closeOnce sync.Once
	closed    atomic.Bool
}

func startCDPSession(
	ctx context.Context,
	bin string,
	width, height int,
	onEvent func(method string, params json.RawMessage),
) (*cdpSession, error) {
	userDataDir, err := os.MkdirTemp("", "zenit-browser-*")
	if err != nil {
		return nil, fmt.Errorf("create temp user-data-dir: %w", err)
	}

	args := []string{
		"--headless=new",
		"--no-sandbox",
		"--disable-gpu",
		"--disable-dev-shm-usage",
		"--disable-extensions",
		"--disable-background-networking",
		"--disable-default-apps",
		"--disable-sync",
		"--no-first-run",
		"--mute-audio",
		"--remote-debugging-port=0",
		"--user-data-dir=" + userDataDir,
		fmt.Sprintf("--window-size=%d,%d", width, height),
		"about:blank",
	}

	cmd := exec.Command(bin, args...)
	cmd.Stdout = io.Discard
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		_ = os.RemoveAll(userDataDir)
		return nil, fmt.Errorf("create stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(userDataDir)
		return nil, fmt.Errorf("launch browser %q: %w", bin, err)
	}

	cleanupLaunch := func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
		_ = os.RemoveAll(userDataDir)
	}

	wsURLCh := make(chan string, 1)
	stderrTailCh := make(chan string, 1)

	go func() {
		scanner := bufio.NewScanner(stderrPipe)
		scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
		var tail []string
		found := false
		for scanner.Scan() {
			line := scanner.Text()
			if !found {
				if m := reDevToolsWS.FindStringSubmatch(line); len(m) == 2 {
					found = true
					wsURLCh <- m[1]
				} else {
					if len(tail) >= 10 {
						tail = tail[1:]
					}
					tail = append(tail, line)
				}
			}
		}
		if !found {
			stderrTailCh <- strings.Join(tail, "\n")
		}
	}()

	startCtx, cancel := context.WithTimeout(ctx, cdpStartupTimeout)
	defer cancel()

	var browserWS string
	select {
	case browserWS = <-wsURLCh:
	case tail := <-stderrTailCh:
		cleanupLaunch()
		return nil, fmt.Errorf("browser exited before DevTools became ready: %s", strings.TrimSpace(tail))
	case <-startCtx.Done():
		cleanupLaunch()
		return nil, fmt.Errorf("timed out waiting for browser DevTools URL: %w", startCtx.Err())
	}

	parsedWS, err := url.Parse(browserWS)
	if err != nil || parsedWS.Host == "" {
		cleanupLaunch()
		return nil, fmt.Errorf("invalid DevTools WebSocket URL %q", browserWS)
	}

	pageWS, err := discoverPageTargetWS(startCtx, parsedWS.Host)
	if err != nil {
		cleanupLaunch()
		return nil, err
	}

	dialer := websocket.Dialer{
		HandshakeTimeout: 5 * time.Second,
	}
	wsConn, _, err := dialer.DialContext(startCtx, pageWS, nil)
	if err != nil {
		cleanupLaunch()
		return nil, fmt.Errorf("connect CDP WebSocket %q: %w", pageWS, err)
	}

	sess := &cdpSession{
		cmd:         cmd,
		userDataDir: userDataDir,
		ws:          wsConn,
		onEvent:     onEvent,
		pending:     make(map[int64]chan cdpMessage),
		loadWaiters: make(map[chan struct{}]struct{}),
		done:        make(chan struct{}),
	}

	go sess.readLoop()
	return sess, nil
}

func discoverPageTargetWS(ctx context.Context, host string) (string, error) {
	listURL := fmt.Sprintf("http://%s/json/list", host)
	client := &http.Client{Timeout: 3 * time.Second}
	deadline := time.Now().Add(15 * time.Second)

	type targetInfo struct {
		Type                 string `json:"type"`
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}

	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, listURL, nil)
		if err != nil {
			return "", err
		}
		resp, err := client.Do(req)
		if err == nil {
			body, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if readErr == nil && resp.StatusCode == http.StatusOK {
				var targets []targetInfo
				if json.Unmarshal(body, &targets) == nil {
					for _, t := range targets {
						if t.Type == "page" && t.WebSocketDebuggerURL != "" {
							return t.WebSocketDebuggerURL, nil
						}
					}
				}
			}
		}

		if time.Now().After(deadline) {
			// Fallback: ask Chrome to open a new page target.
			newURL := fmt.Sprintf("http://%s/json/new?about:blank", host)
			for _, method := range []string{http.MethodPut, http.MethodGet} {
				nreq, nerr := http.NewRequestWithContext(ctx, method, newURL, nil)
				if nerr != nil {
					continue
				}
				nresp, nerr := client.Do(nreq)
				if nerr != nil {
					continue
				}
				body, _ := io.ReadAll(nresp.Body)
				_ = nresp.Body.Close()
				var created targetInfo
				if json.Unmarshal(body, &created) == nil && created.WebSocketDebuggerURL != "" {
					return created.WebSocketDebuggerURL, nil
				}
			}
			return "", fmt.Errorf("no CDP page target found at %s within 5s", listURL)
		}

		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return "", ctx.Err()
		}
	}
}

func (s *cdpSession) readLoop() {
	defer func() {
		s.closed.Store(true)
		s.pendingMu.Lock()
		for id, ch := range s.pending {
			close(ch)
			delete(s.pending, id)
		}
		s.pendingMu.Unlock()
		close(s.done)
	}()

	for {
		_, data, err := s.ws.ReadMessage()
		if err != nil {
			return
		}
		var msg cdpMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}

		if msg.ID != 0 {
			s.pendingMu.Lock()
			ch, ok := s.pending[msg.ID]
			if ok {
				delete(s.pending, msg.ID)
			}
			s.pendingMu.Unlock()
			if ok {
				ch <- msg
			}
			continue
		}

		if msg.Method == "Page.loadEventFired" {
			s.notifyLoadWaiters()
		}
		if s.onEvent != nil && msg.Method != "" {
			s.onEvent(msg.Method, msg.Params)
		}
	}
}

func (s *cdpSession) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if s.isClosed() {
		return nil, errors.New("browser CDP session is closed")
	}

	callCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		callCtx, cancel = context.WithTimeout(ctx, cdpDefaultCallTimeout)
		defer cancel()
	}

	id := s.nextID.Add(1)
	ch := make(chan cdpMessage, 1)

	s.pendingMu.Lock()
	if s.isClosed() {
		s.pendingMu.Unlock()
		return nil, errors.New("browser CDP session is closed")
	}
	s.pending[id] = ch
	s.pendingMu.Unlock()

	s.writeMu.Lock()
	err := s.ws.WriteJSON(cdpRequest{
		ID:     id,
		Method: method,
		Params: params,
	})
	s.writeMu.Unlock()
	if err != nil {
		s.pendingMu.Lock()
		delete(s.pending, id)
		s.pendingMu.Unlock()
		return nil, fmt.Errorf("cdp send %s: %w", method, err)
	}

	select {
	case msg, ok := <-ch:
		if !ok {
			return nil, fmt.Errorf("cdp session closed waiting for %s", method)
		}
		if msg.Error != nil {
			return nil, fmt.Errorf("cdp %s error (%d): %s", method, msg.Error.Code, msg.Error.Message)
		}
		return msg.Result, nil
	case <-callCtx.Done():
		s.pendingMu.Lock()
		delete(s.pending, id)
		s.pendingMu.Unlock()
		return nil, fmt.Errorf("cdp %s canceled: %w", method, callCtx.Err())
	case <-s.done:
		return nil, fmt.Errorf("cdp session closed during %s", method)
	}
}

func (s *cdpSession) addLoadWaiter() chan struct{} {
	ch := make(chan struct{}, 1)
	s.loadMu.Lock()
	s.loadWaiters[ch] = struct{}{}
	s.loadMu.Unlock()
	return ch
}

func (s *cdpSession) removeLoadWaiter(ch chan struct{}) {
	s.loadMu.Lock()
	delete(s.loadWaiters, ch)
	s.loadMu.Unlock()
}

func (s *cdpSession) notifyLoadWaiters() {
	s.loadMu.Lock()
	for ch := range s.loadWaiters {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	s.loadMu.Unlock()
}

func (s *cdpSession) isClosed() bool {
	return s.closed.Load()
}

func (s *cdpSession) close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		if s.ws != nil {
			s.writeMu.Lock()
			_ = s.ws.WriteControl(
				websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
				time.Now().Add(500*time.Millisecond),
			)
			closeErr = s.ws.Close()
			s.writeMu.Unlock()
		}

		// Wait briefly for readLoop to finish.
		select {
		case <-s.done:
		case <-time.After(1 * time.Second):
		}

		if s.cmd != nil && s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
			_ = s.cmd.Wait()
		}

		if s.userDataDir != "" {
			_ = os.RemoveAll(s.userDataDir)
		}
	})
	return closeErr
}

// ValidateTargetURL checks whether targetURL is safe for browser navigation/auditing:
// requires http(s) scheme, blocks cloud metadata/link-local hosts & IPs, and blocks Zenit Ops's own listen address.
func (m *Manager) ValidateTargetURL(ctx context.Context, targetURL string) error {
	_, err := m.validateNavigationURL(ctx, strings.TrimSpace(targetURL))
	return err
}

func (m *Manager) validateNavigationURL(ctx context.Context, rawURL string) (*url.URL, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed == nil {
		return nil, fmt.Errorf("invalid target URL %q: only http:// and https:// URLs with a host are allowed", rawURL)
	}
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	if (scheme != "http" && scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("invalid target URL %q: only http:// and https:// URLs with a host are allowed", rawURL)
	}
	host := browserNormalizeHost(parsed.Hostname())
	if host == "" {
		return nil, fmt.Errorf("invalid target URL %q: host is required", rawURL)
	}
	if browserIsBlockedMetadataHost(host) {
		return nil, fmt.Errorf("target URL %q blocked by cloud metadata/link-local SSRF policy", rawURL)
	}
	port := browserEffectivePort(parsed)
	if m.isSelfTarget(host, port) {
		return nil, fmt.Errorf("target URL %q blocked by self-SSRF policy (Zenit Ops internal API cannot be targeted)", rawURL)
	}

	// Best-effort DNS resolution check when host is not an IP literal to block DNS-rebinding to IMDS/link-local.
	if _, parseErr := netip.ParseAddr(host); parseErr != nil && host != "localhost" {
		if ctx == nil {
			ctx = context.Background()
		}
		lookupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		ips, lookupErr := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
		cancel()
		if lookupErr == nil {
			for _, ipAddr := range ips {
				if addr, ok := netip.AddrFromSlice(ipAddr.IP); ok {
					unmapped := addr.Unmap()
					if browserIsBlockedMetadataAddr(unmapped) {
						return nil, fmt.Errorf("resolved IP %s for %q blocked by cloud metadata/link-local SSRF policy", unmapped.String(), host)
					}
					if (unmapped.IsLoopback() || unmapped.IsUnspecified()) && m.isSelfPort(port) {
						return nil, fmt.Errorf("resolved loopback target %s:%s blocked by self-SSRF policy", unmapped.String(), port)
					}
				}
			}
		}
	}

	return parsed, nil
}

func browserNormalizeHost(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	h = strings.TrimRight(h, ".")
	return h
}

func browserEffectivePort(u *url.URL) string {
	if p := strings.TrimSpace(u.Port()); p != "" {
		return p
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

func browserIsBlockedMetadataHost(host string) bool {
	h := browserNormalizeHost(host)
	switch h {
	case "metadata.google.internal", "metadata.goog", "metadata.internal", "instance-data", "169.254.169.254", "100.100.100.200", "fd00:ec2::254":
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		return browserIsBlockedMetadataAddr(addr)
	}
	return false
}

func browserIsBlockedMetadataAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	a := addr.Unmap()
	if a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() {
		return true
	}
	for _, pfx := range browserMetadataPrefixes {
		if pfx.Contains(a) {
			return true
		}
	}
	return false
}

func browserIsLoopbackOrUnspecified(host string) bool {
	h := browserNormalizeHost(host)
	switch h {
	case "127.0.0.1", "localhost", "::1", "0.0.0.0", "::":
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		a := addr.Unmap()
		return a.IsLoopback() || a.IsUnspecified()
	}
	return false
}

func browserParseHostPortSpec(spec string) (host, port string) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return "", ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil {
			return browserNormalizeHost(u.Hostname()), browserEffectivePort(u)
		}
	}
	if strings.HasPrefix(s, ":") {
		return "", strings.TrimPrefix(s, ":")
	}
	if h, p, err := net.SplitHostPort(s); err == nil {
		return browserNormalizeHost(h), strings.TrimSpace(p)
	}
	if _, err := strconv.Atoi(s); err == nil {
		return "", s
	}
	return browserNormalizeHost(s), ""
}

func (m *Manager) isSelfPort(port string) bool {
	p := strings.TrimSpace(port)
	if p == "" {
		return false
	}
	if p == "4310" || p == "3333" {
		return true
	}
	if envPort := strings.TrimSpace(os.Getenv("ZENIT_OPS_PORT")); envPort != "" && p == envPort {
		return true
	}
	if envURL := strings.TrimSpace(os.Getenv("ZENIT_OPS_URL")); envURL != "" {
		if _, ep := browserParseHostPortSpec(envURL); ep != "" && p == ep {
			return true
		}
	}
	if m != nil {
		m.stateMu.RLock()
		instAddr := m.selfListenAddr
		m.stateMu.RUnlock()
		if instAddr != "" {
			if _, ip := browserParseHostPortSpec(instAddr); ip != "" && p == ip {
				return true
			}
		}
	}
	browserSelfListenMu.RLock()
	defer browserSelfListenMu.RUnlock()
	for _, spec := range browserSelfListenAddrs {
		if _, rp := browserParseHostPortSpec(spec); rp != "" && p == rp {
			return true
		}
	}
	return false
}

func (m *Manager) isSelfTarget(host, port string) bool {
	normHost := browserNormalizeHost(host)
	p := strings.TrimSpace(port)
	if normHost == "" || p == "" {
		return false
	}
	if browserIsLoopbackOrUnspecified(normHost) && m.isSelfPort(p) {
		return true
	}
	if m != nil {
		m.stateMu.RLock()
		instAddr := m.selfListenAddr
		m.stateMu.RUnlock()
		if instAddr != "" {
			if ih, ip := browserParseHostPortSpec(instAddr); ip != "" && ip == p && ih != "" && ih == normHost {
				return true
			}
		}
	}
	browserSelfListenMu.RLock()
	defer browserSelfListenMu.RUnlock()
	for _, spec := range browserSelfListenAddrs {
		if rh, rp := browserParseHostPortSpec(spec); rp != "" && rp == p && rh != "" && rh == normHost {
			return true
		}
	}
	return false
}
