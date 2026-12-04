package browser

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	maxPersistedTestRuns = 30
)

// TestStep defines a single declarative action or assertion in a browser E2E test scenario.
// Supported actions: navigate, wait, click, type, press_key, hover, select_option,
// assert_text, assert_selector, assert_url, assert_not_visible,
// assert_no_console_errors, assert_no_network_errors, screenshot, eval, viewport.
type TestStep struct {
	Action    string `json:"action"`
	Target    string `json:"target,omitempty"`
	Value     string `json:"value,omitempty"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
}

// TestScenario describes a multi-step declarative browser E2E test suite.
type TestScenario struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	Description    string     `json:"description,omitempty"`
	BaseURL        string     `json:"baseUrl"`
	ViewportWidth  int        `json:"viewportWidth,omitempty"`
	ViewportHeight int        `json:"viewportHeight,omitempty"`
	Steps          []TestStep `json:"steps"`
}

// StepResult records the execution outcome of one TestStep.
type StepResult struct {
	Index             int    `json:"index"`
	Action            string `json:"action"`
	Target            string `json:"target,omitempty"`
	Value             string `json:"value,omitempty"`
	Passed            bool   `json:"passed"`
	Message           string `json:"message"`
	DurationMs        int64  `json:"durationMs"`
	ScreenshotDataURL string `json:"screenshotDataUrl,omitempty"`
	ScreenshotPath    string `json:"screenshotPath,omitempty"`
}

// TestRunResult aggregates the full result of a browser E2E test run.
type TestRunResult struct {
	ID                  string         `json:"id"`
	WorkspaceID         string         `json:"workspaceId"`
	ScenarioName        string         `json:"scenarioName"`
	BaseURL             string         `json:"baseUrl"`
	Passed              bool           `json:"passed"`
	TotalSteps          int            `json:"totalSteps"`
	PassedSteps         int            `json:"passedSteps"`
	FailedSteps         int            `json:"failedSteps"`
	DurationSec         float64        `json:"durationSec"`
	Steps               []StepResult   `json:"steps"`
	ConsoleErrors       []ConsoleEntry `json:"consoleErrors"`
	NetworkErrors       []NetworkError `json:"networkErrors"`
	FinalScreenshot     string         `json:"finalScreenshot,omitempty"`
	FinalScreenshotPath string         `json:"finalScreenshotPath,omitempty"`
	CreatedAt           time.Time      `json:"createdAt"`
}

// PresetScenarios returns built-in ready-to-run E2E scenarios for baseURL.
func PresetScenarios(baseURL string) []TestScenario {
	target := strings.TrimSpace(baseURL)
	if target == "" {
		target = "http://localhost:4200"
	}

	return []TestScenario{
		{
			ID:             "smoke-zero-error",
			Name:           "Smoke-Test & Zero-Error Audit",
			Description:    "Öffnet die Ziel-URL, prüft auf nicht-leeres DOM, null Konsolenfehler und null HTTP-4xx/5xx-Netzwerkfehler und erstellt einen Screenshot.",
			BaseURL:        target,
			ViewportWidth:  1440,
			ViewportHeight: 900,
			Steps: []TestStep{
				{Action: "navigate", Target: target},
				{Action: "eval", Target: `Boolean(document.body && (document.body.innerText.trim().length > 0 || document.body.children.length > 0))`},
				{Action: "assert_no_console_errors"},
				{Action: "assert_no_network_errors"},
				{Action: "screenshot"},
			},
		},
		{
			ID:             "responsive-desktop-mobile",
			Name:           "Responsive Check (Desktop + Mobile)",
			Description:    "Prüft Desktop (1440×900) und Mobile (390×844) auf horizontalen Overflow und Konsolenfehler inkl. Screenshots beider Viewports.",
			BaseURL:        target,
			ViewportWidth:  1440,
			ViewportHeight: 900,
			Steps: []TestStep{
				{Action: "viewport", Value: "1440x900"},
				{Action: "navigate", Target: target},
				{Action: "eval", Target: `document.documentElement.scrollWidth <= window.innerWidth + 4`},
				{Action: "screenshot"},
				{Action: "viewport", Value: "390x844"},
				{Action: "wait", TimeoutMs: 250},
				{Action: "eval", Target: `document.documentElement.scrollWidth <= window.innerWidth + 4`},
				{Action: "assert_no_console_errors"},
				{Action: "screenshot"},
			},
		},
		{
			ID:             "interactive-ui-health",
			Name:           "Interaktiver UI-Health-Check",
			Description:    "Verifiziert sichtbare Überschriften und interaktive Bedienelemente sowie fehlerfreie Konsole und Netzwerkanfragen.",
			BaseURL:        target,
			ViewportWidth:  1440,
			ViewportHeight: 900,
			Steps: []TestStep{
				{Action: "navigate", Target: target},
				{Action: "eval", Target: `document.querySelectorAll('h1, h2, h3, h4, [role="heading"]').length > 0`},
				{Action: "eval", Target: `document.querySelectorAll('a, button, input, select, textarea, [role="button"], [role="link"]').length > 0`},
				{Action: "assert_no_console_errors"},
				{Action: "assert_no_network_errors"},
				{Action: "screenshot"},
			},
		},
	}
}

// RunTest executes all steps of a TestScenario sequentially against the live headless CDP browser,
// captures screenshots on failures and completion, collects console/network errors across all pages,
// and persists the last 30 runs per workspace under <dataDir>/browser-tests/<workspaceID>.json.
func (m *Manager) RunTest(ctx context.Context, workspaceID string, sc TestScenario) (*TestRunResult, error) {
	if m == nil {
		return nil, errors.New("browser manager is nil")
	}
	if len(sc.Steps) == 0 {
		return nil, errors.New("test scenario must contain at least one step")
	}

	m.runMu.Lock()
	defer m.runMu.Unlock()

	if err := m.EnsureStarted(ctx); err != nil {
		return nil, err
	}

	startedAt := time.Now()
	if sc.ViewportWidth > 0 && sc.ViewportHeight > 0 {
		if err := m.SetViewport(ctx, sc.ViewportWidth, sc.ViewportHeight); err != nil {
			return nil, err
		}
	}

	// Clear logs once at the beginning of the scenario so multi-page tests accumulate
	// console/network errors across all subsequent navigate steps.
	m.ClearLogs()

	scenarioName := strings.TrimSpace(sc.Name)
	if scenarioName == "" {
		scenarioName = strings.TrimSpace(sc.ID)
	}
	if scenarioName == "" {
		scenarioName = "Browser E2E Test"
	}

	stepResults := make([]StepResult, 0, len(sc.Steps))
	passedSteps := 0
	failedSteps := 0
	lastShotDataURL := ""
	lastShotPath := ""

	for i, step := range sc.Steps {
		if ctx.Err() != nil {
			stepResults = append(stepResults, StepResult{
				Index:   i,
				Action:  step.Action,
				Target:  step.Target,
				Value:   step.Value,
				Passed:  false,
				Message: fmt.Sprintf("canceled: %v", ctx.Err()),
			})
			failedSteps++
			break
		}

		res := m.executeStep(ctx, i, sc.BaseURL, step)
		if res.ScreenshotDataURL != "" {
			lastShotDataURL = res.ScreenshotDataURL
			lastShotPath = res.ScreenshotPath
		}
		if res.Passed {
			passedSteps++
		} else {
			failedSteps++
			// Capture failure screenshot automatically for faster debugging.
			if res.ScreenshotDataURL == "" {
				if _, savedPath, dataURL, shotErr := m.Screenshot(ctx, false); shotErr == nil && dataURL != "" {
					res.ScreenshotDataURL = dataURL
					res.ScreenshotPath = savedPath
					lastShotDataURL = dataURL
					lastShotPath = savedPath
				}
			}
		}
		stepResults = append(stepResults, res)
	}

	// Capture final screenshot unless the last step already captured one.
	finalShot := lastShotDataURL
	finalShotPath := lastShotPath
	if len(stepResults) == 0 || stepResults[len(stepResults)-1].ScreenshotDataURL == "" {
		if _, savedPath, dataURL, shotErr := m.Screenshot(ctx, false); shotErr == nil && dataURL != "" {
			finalShot = dataURL
			finalShotPath = savedPath
		}
	}

	m.waitPendingErrorBodies(ctx, 500*time.Millisecond)

	consoleErrs := make([]ConsoleEntry, 0)
	for _, entry := range m.ConsoleLogs() {
		if entry.Level == "error" {
			consoleErrs = append(consoleErrs, entry)
		}
	}
	netErrs := m.NetworkErrors()

	durationSec := math.Round(time.Since(startedAt).Seconds()*100) / 100

	result := &TestRunResult{
		ID:                  generateRunID(),
		WorkspaceID:         strings.TrimSpace(workspaceID),
		ScenarioName:        scenarioName,
		BaseURL:             strings.TrimSpace(sc.BaseURL),
		Passed:              failedSteps == 0,
		TotalSteps:          len(stepResults),
		PassedSteps:         passedSteps,
		FailedSteps:         failedSteps,
		DurationSec:         durationSec,
		Steps:               stepResults,
		ConsoleErrors:       consoleErrs,
		NetworkErrors:       netErrs,
		FinalScreenshot:     finalShot,
		FinalScreenshotPath: finalShotPath,
		CreatedAt:           time.Now().UTC(),
	}

	if m.dataDir != "" {
		_ = m.persistTestRun(workspaceID, *result)
	}

	return result, nil
}

func (m *Manager) executeStep(ctx context.Context, idx int, baseURL string, step TestStep) StepResult {
	start := time.Now()
	action := strings.ToLower(strings.TrimSpace(step.Action))
	res := StepResult{
		Index:  idx,
		Action: action,
		Target: step.Target,
		Value:  step.Value,
	}

	defer func() {
		res.DurationMs = time.Since(start).Milliseconds()
	}()

	switch action {
	case "navigate":
		targetURL, err := resolveStepURL(baseURL, step.Target)
		if err != nil {
			res.Message = err.Error()
			return res
		}
		navRes, err := m.navigateInternal(ctx, targetURL, false)
		if err != nil {
			res.Message = err.Error()
			return res
		}
		res.Passed = true
		res.Message = fmt.Sprintf("Navigiert zu %s (HTTP %d, Titel: %q)", navRes.URL, navRes.Status, navRes.Title)
		return res

	case "wait":
		if strings.TrimSpace(step.Target) != "" {
			timeout := step.TimeoutMs
			if timeout <= 0 {
				timeout = 5000
			}
			if err := m.WaitFor(ctx, step.Target, timeout); err != nil {
				res.Message = err.Error()
				return res
			}
			res.Passed = true
			res.Message = fmt.Sprintf("Element %q sichtbar", step.Target)
			return res
		}
		ms := step.TimeoutMs
		if ms <= 0 && strings.TrimSpace(step.Value) != "" {
			if parsed, err := strconv.Atoi(strings.TrimSpace(step.Value)); err == nil && parsed > 0 {
				ms = parsed
			}
		}
		if ms <= 0 {
			ms = 500
		}
		timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
		select {
		case <-timer.C:
			res.Passed = true
			res.Message = fmt.Sprintf("%dms gewartet", ms)
		case <-ctx.Done():
			timer.Stop()
			res.Message = ctx.Err().Error()
		}
		return res

	case "click":
		desc, err := m.Click(ctx, step.Target)
		if err != nil {
			res.Message = err.Error()
			return res
		}
		res.Passed = true
		res.Message = fmt.Sprintf("Geklickt: %s", desc)
		return res

	case "type":
		if err := m.Type(ctx, step.Target, step.Value, true); err != nil {
			res.Message = err.Error()
			return res
		}
		res.Passed = true
		res.Message = fmt.Sprintf("Text in %q eingegeben", step.Target)
		return res

	case "press_key":
		selector := strings.TrimSpace(step.Target)
		key := step.Value
		if strings.TrimSpace(key) == "" && key != " " {
			key = selector
			selector = ""
		}
		if err := m.PressKey(ctx, selector, key); err != nil {
			res.Message = err.Error()
			return res
		}
		res.Passed = true
		if selector != "" {
			res.Message = fmt.Sprintf("Taste %q auf %q gedrückt", key, selector)
		} else {
			res.Message = fmt.Sprintf("Taste %q gedrückt", key)
		}
		return res

	case "hover":
		desc, err := m.Hover(ctx, step.Target)
		if err != nil {
			res.Message = err.Error()
			return res
		}
		res.Passed = true
		res.Message = fmt.Sprintf("Hover auf: %s", desc)
		return res

	case "select_option":
		selected, err := m.SelectOption(ctx, step.Target, step.Value)
		if err != nil {
			res.Message = err.Error()
			return res
		}
		res.Passed = true
		res.Message = fmt.Sprintf("Option %q in %q ausgewählt", selected, step.Target)
		return res

	case "assert_text":
		expected := step.Value
		selector := strings.TrimSpace(step.Target)
		if expected == "" {
			expected = selector
			selector = ""
		}
		if expected == "" {
			res.Message = "assert_text benötigt erwarteten Text in value oder target"
			return res
		}
		timeout := step.TimeoutMs
		if timeout <= 0 {
			timeout = 2000
		}
		if err := m.assertTextWithTimeout(ctx, selector, expected, timeout); err != nil {
			res.Message = err.Error()
			return res
		}
		res.Passed = true
		if selector != "" {
			res.Message = fmt.Sprintf("Text %q in %q gefunden", expected, selector)
		} else {
			res.Message = fmt.Sprintf("Text %q auf der Seite gefunden", expected)
		}
		return res

	case "assert_selector":
		sel := strings.TrimSpace(step.Target)
		if sel == "" {
			res.Message = "assert_selector benötigt einen CSS-Selektor in target"
			return res
		}
		timeout := step.TimeoutMs
		if timeout <= 0 {
			timeout = 2000
		}
		if err := m.WaitFor(ctx, sel, timeout); err != nil {
			res.Message = err.Error()
			return res
		}
		res.Passed = true
		res.Message = fmt.Sprintf("Selektor %q vorhanden und sichtbar", sel)
		return res

	case "assert_url":
		expected := strings.TrimSpace(step.Value)
		if expected == "" {
			expected = strings.TrimSpace(step.Target)
		}
		if expected == "" {
			res.Message = "assert_url benötigt eine erwartete URL oder ein Muster in value oder target"
			return res
		}
		timeout := step.TimeoutMs
		if timeout <= 0 {
			timeout = 2000
		}
		gotURL, err := m.assertURLWithTimeout(ctx, expected, timeout)
		if err != nil {
			res.Message = err.Error()
			return res
		}
		res.Passed = true
		res.Message = fmt.Sprintf("URL bestätigt: %s (enthält %q)", gotURL, expected)
		return res

	case "assert_not_visible":
		sel := strings.TrimSpace(step.Target)
		if sel == "" {
			res.Message = "assert_not_visible benötigt einen CSS-Selektor in target"
			return res
		}
		timeout := step.TimeoutMs
		if timeout <= 0 {
			timeout = 2000
		}
		if err := m.assertNotVisibleWithTimeout(ctx, sel, timeout); err != nil {
			res.Message = err.Error()
			return res
		}
		res.Passed = true
		res.Message = fmt.Sprintf("Element %q ist nicht sichtbar", sel)
		return res

	case "assert_no_console_errors":
		errs := make([]string, 0)
		for _, entry := range m.ConsoleLogs() {
			if entry.Level == "error" {
				errs = append(errs, entry.Text)
			}
		}
		if len(errs) > 0 {
			sample := errs
			if len(sample) > 3 {
				sample = sample[:3]
			}
			res.Message = fmt.Sprintf("%d Konsolenfehler gefunden: %s", len(errs), strings.Join(sample, " | "))
			return res
		}
		res.Passed = true
		res.Message = "Keine Konsolenfehler"
		return res

	case "assert_no_network_errors":
		m.waitPendingErrorBodies(ctx, 500*time.Millisecond)
		netErrs := m.NetworkErrors()
		if len(netErrs) > 0 {
			parts := make([]string, 0, min(3, len(netErrs)))
			for i := 0; i < len(netErrs) && i < 3; i++ {
				ne := netErrs[i]
				if ne.Status > 0 {
					parts = append(parts, fmt.Sprintf("%d %s", ne.Status, ne.URL))
				} else {
					parts = append(parts, fmt.Sprintf("%s (%s)", ne.URL, ne.ErrorText))
				}
			}
			res.Message = fmt.Sprintf("%d Netzwerkfehler gefunden: %s", len(netErrs), strings.Join(parts, " | "))
			return res
		}
		res.Passed = true
		res.Message = "Keine HTTP-4xx/5xx- oder Netzwerkfehler"
		return res

	case "screenshot":
		fullPage := strings.EqualFold(strings.TrimSpace(step.Value), "full") ||
			strings.EqualFold(strings.TrimSpace(step.Target), "full")
		_, savedPath, dataURL, err := m.Screenshot(ctx, fullPage)
		if err != nil {
			res.Message = err.Error()
			return res
		}
		res.Passed = true
		res.ScreenshotDataURL = dataURL
		res.ScreenshotPath = savedPath
		if savedPath != "" {
			res.Message = fmt.Sprintf("Screenshot gespeichert: %s", filepath.Base(savedPath))
		} else {
			res.Message = "Screenshot erstellt"
		}
		return res

	case "eval":
		expr := strings.TrimSpace(step.Target)
		if expr == "" {
			res.Message = "eval benötigt einen JS-Ausdruck in target"
			return res
		}
		val, err := m.Eval(ctx, expr)
		if err != nil {
			res.Message = err.Error()
			return res
		}
		expected := strings.TrimSpace(step.Value)
		if expected == "" {
			if b, isBool := val.(bool); isBool && !b {
				res.Message = fmt.Sprintf("JS-Ausdruck ergab false: %s", expr)
				return res
			}
			res.Passed = true
			res.Message = fmt.Sprintf("JS-Ergebnis: %v", val)
			return res
		}
		got := fmt.Sprint(val)
		if !strings.Contains(got, expected) {
			res.Message = fmt.Sprintf("JS-Ergebnis %q enthält nicht %q", got, expected)
			return res
		}
		res.Passed = true
		res.Message = fmt.Sprintf("JS-Ergebnis bestätigt: %s", got)
		return res

	case "viewport":
		spec := strings.TrimSpace(step.Value)
		if spec == "" {
			spec = strings.TrimSpace(step.Target)
		}
		w, h, err := parseViewportSpec(spec)
		if err != nil {
			res.Message = err.Error()
			return res
		}
		if err := m.SetViewport(ctx, w, h); err != nil {
			res.Message = err.Error()
			return res
		}
		res.Passed = true
		res.Message = fmt.Sprintf("Viewport auf %dx%d gesetzt", w, h)
		return res

	default:
		res.Message = fmt.Sprintf("unbekannte Test-Aktion: %q", step.Action)
		return res
	}
}

func (m *Manager) assertTextWithTimeout(ctx context.Context, selector, expected string, timeoutMs int) error {
	selJSON, _ := json.Marshal(selector)
	expJSON, _ := json.Marshal(expected)
	script := fmt.Sprintf(`(() => {
		const sel = %s;
		const exp = %s;
		if (sel) {
			const el = document.querySelector(sel);
			if (!el) return { found: false, reason: 'selector not found: ' + sel };
			const txt = String(el.innerText || el.textContent || '');
			return { found: txt.includes(exp), sample: txt.slice(0, 200) };
		}
		const txt = String((document.body && (document.body.innerText || document.body.textContent)) || '');
		return { found: txt.includes(exp), sample: txt.slice(0, 200) };
	})()`, string(selJSON), string(expJSON))

	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	var lastReason string
	for {
		val, err := m.Eval(ctx, script)
		if err != nil {
			return err
		}
		if mp, ok := val.(map[string]any); ok {
			if found, _ := mp["found"].(bool); found {
				return nil
			}
			if r, ok := mp["reason"].(string); ok && r != "" {
				lastReason = r
			}
		}
		if time.Now().After(deadline) {
			if lastReason != "" {
				return fmt.Errorf("erwarteter Text %q nicht gefunden (%s)", expected, lastReason)
			}
			return fmt.Errorf("erwarteter Text %q nicht gefunden", expected)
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

func (m *Manager) assertURLWithTimeout(ctx context.Context, expected string, timeoutMs int) (string, error) {
	var re *regexp.Regexp
	switch {
	case strings.HasPrefix(expected, "regex:"):
		var err error
		re, err = regexp.Compile(strings.TrimPrefix(expected, "regex:"))
		if err != nil {
			return "", fmt.Errorf("ungültiger URL-Regex %q: %w", expected, err)
		}
	case strings.HasPrefix(expected, "re:"):
		var err error
		re, err = regexp.Compile(strings.TrimPrefix(expected, "re:"))
		if err != nil {
			return "", fmt.Errorf("ungültiger URL-Regex %q: %w", expected, err)
		}
	}

	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	lastURL := ""
	for {
		val, err := m.Eval(ctx, `location.href`)
		if err != nil {
			return "", err
		}
		if s, ok := val.(string); ok {
			lastURL = s
			matched := false
			if re != nil {
				matched = re.MatchString(s)
			} else {
				matched = strings.Contains(s, expected)
			}
			if matched {
				return s, nil
			}
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("aktuelle URL %q entspricht nicht erwartetem Muster %q", lastURL, expected)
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

func (m *Manager) assertNotVisibleWithTimeout(ctx context.Context, selector string, timeoutMs int) error {
	selJSON, _ := json.Marshal(selector)
	script := fmt.Sprintf(`(() => {
		try {
			const el = document.querySelector(%s);
			if (!el) return true;
			let cur = el;
			while (cur && cur.nodeType === 1) {
				if (cur.hasAttribute('hidden')) return true;
				const st = window.getComputedStyle(cur);
				if (!st || st.display === 'none' || st.visibility === 'hidden' || parseFloat(st.opacity) === 0) return true;
				cur = cur.parentElement;
			}
			const rect = el.getBoundingClientRect();
			return rect.width === 0 && rect.height === 0 && el.offsetParent === null;
		} catch (_) {
			return false;
		}
	})()`, string(selJSON))

	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	for {
		val, err := m.Eval(ctx, script)
		if err != nil {
			return err
		}
		if hidden, _ := val.(bool); hidden {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("Element %q ist nach %dms weiterhin sichtbar", selector, timeoutMs)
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

func resolveStepURL(baseURL, target string) (string, error) {
	t := strings.TrimSpace(target)
	b := strings.TrimSpace(baseURL)
	if t == "" {
		if b == "" {
			return "", errors.New("navigate benötigt eine URL in target oder scenario.baseUrl")
		}
		return b, nil
	}
	if strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://") {
		return t, nil
	}
	if b == "" {
		return "", fmt.Errorf("relative URL %q ohne baseUrl", t)
	}
	baseParsed, err := url.Parse(b)
	if err != nil {
		return "", fmt.Errorf("ungültige baseUrl %q: %w", b, err)
	}
	relParsed, err := url.Parse(t)
	if err != nil {
		return "", fmt.Errorf("ungültige Ziel-URL %q: %w", t, err)
	}
	return baseParsed.ResolveReference(relParsed).String(), nil
}

func parseViewportSpec(spec string) (int, int, error) {
	cleaned := strings.TrimSpace(spec)
	cleaned = strings.ReplaceAll(cleaned, "×", "x")
	cleaned = strings.ReplaceAll(cleaned, "X", "x")
	cleaned = strings.ReplaceAll(cleaned, ",", "x")
	parts := strings.Split(cleaned, "x")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("ungültiges Viewport-Format %q (erwartet z.B. 1440x900)", spec)
	}
	w, errW := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, errH := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errW != nil || errH != nil || w < 100 || h < 100 {
		return 0, 0, fmt.Errorf("ungültige Viewport-Größe %q", spec)
	}
	return w, h, nil
}

// ListTestRuns loads persisted E2E test runs for workspaceID (newest first).
func (m *Manager) ListTestRuns(workspaceID string, limit int) []TestRunResult {
	if m.dataDir == "" {
		return []TestRunResult{}
	}

	m.testStoreMu.Lock()
	defer m.testStoreMu.Unlock()

	runs := m.readTestRunsLocked(workspaceID)
	if limit > 0 && len(runs) > limit {
		return runs[:limit]
	}
	return runs
}

func stripPersistedBase64Screenshots(run TestRunResult) TestRunResult {
	persisted := run
	if persisted.FinalScreenshotPath != "" {
		persisted.FinalScreenshot = ""
	}
	if len(run.Steps) > 0 {
		stepsCopy := make([]StepResult, len(run.Steps))
		copy(stepsCopy, run.Steps)
		for i := range stepsCopy {
			if stepsCopy[i].ScreenshotPath != "" {
				stepsCopy[i].ScreenshotDataURL = ""
			}
		}
		persisted.Steps = stepsCopy
	}
	return persisted
}

func (m *Manager) persistTestRun(workspaceID string, run TestRunResult) error {
	m.testStoreMu.Lock()
	defer m.testStoreMu.Unlock()

	dir := filepath.Join(m.dataDir, "browser-tests")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	persisted := stripPersistedBase64Screenshots(run)
	existing := m.readTestRunsLocked(workspaceID)
	updated := make([]TestRunResult, 0, min(len(existing)+1, maxPersistedTestRuns))
	updated = append(updated, persisted)
	for _, item := range existing {
		if len(updated) >= maxPersistedTestRuns {
			break
		}
		updated = append(updated, item)
	}

	payload, err := json.MarshalIndent(updated, "", "  ")
	if err != nil {
		return err
	}

	return writeFileAtomic0600(dir, ".runs-*.tmp", m.testRunsPath(workspaceID), payload)
}

func (m *Manager) readTestRunsLocked(workspaceID string) []TestRunResult {
	data, err := os.ReadFile(m.testRunsPath(workspaceID))
	if err != nil {
		return []TestRunResult{}
	}
	var runs []TestRunResult
	if err := json.Unmarshal(data, &runs); err != nil || runs == nil {
		return []TestRunResult{}
	}
	return runs
}

func (m *Manager) testRunsPath(workspaceID string) string {
	return filepath.Join(m.dataDir, "browser-tests", sanitizeWorkspaceFileID(workspaceID)+".json")
}

// SaveScenario persists or updates a custom E2E TestScenario for workspaceID under
// <dataDir>/browser-scenarios/<workspaceID>.json.
func (m *Manager) SaveScenario(workspaceID string, sc TestScenario) (TestScenario, error) {
	if m == nil {
		return TestScenario{}, errors.New("browser manager is nil")
	}
	if m.dataDir == "" {
		return TestScenario{}, errors.New("browser dataDir is not configured")
	}
	sc.Name = strings.TrimSpace(sc.Name)
	sc.Description = strings.TrimSpace(sc.Description)
	sc.BaseURL = strings.TrimSpace(sc.BaseURL)
	sc.ID = strings.TrimSpace(sc.ID)
	if sc.Name == "" {
		return TestScenario{}, errors.New("scenario name is required")
	}
	if len(sc.Steps) == 0 {
		return TestScenario{}, errors.New("scenario must contain at least one step")
	}
	if sc.ID == "" {
		sc.ID = generateScenarioID()
	}

	stepsCopy := make([]TestStep, len(sc.Steps))
	copy(stepsCopy, sc.Steps)
	sc.Steps = stepsCopy

	m.testStoreMu.Lock()
	defer m.testStoreMu.Unlock()

	dir := filepath.Join(m.dataDir, "browser-scenarios")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return TestScenario{}, err
	}

	existing := m.readScenariosLocked(workspaceID)
	replaced := false
	for i := range existing {
		if existing[i].ID == sc.ID {
			existing[i] = sc
			replaced = true
			break
		}
	}
	if !replaced {
		existing = append(existing, sc)
	}

	payload, err := json.MarshalIndent(existing, "", "  ")
	if err != nil {
		return TestScenario{}, err
	}
	if err := writeFileAtomic0600(dir, ".scenarios-*.tmp", m.scenariosPath(workspaceID), payload); err != nil {
		return TestScenario{}, err
	}
	return sc, nil
}

// ListScenarios returns all persisted custom E2E scenarios for workspaceID.
func (m *Manager) ListScenarios(workspaceID string) []TestScenario {
	if m == nil || m.dataDir == "" {
		return []TestScenario{}
	}

	m.testStoreMu.Lock()
	defer m.testStoreMu.Unlock()

	return m.readScenariosLocked(workspaceID)
}

type repoScenariosEnvelope struct {
	Scenarios []TestScenario `json:"scenarios"`
}

// ListScenariosForWorkspace returns merged E2E scenarios for workspaceID by combining
// user-saved scenarios from <dataDir>/browser-scenarios/<workspaceID>.json with optional
// repo-bundled scenarios from <repoPath>/.agent/browser-scenarios.json.
// User-saved scenarios take precedence on duplicate IDs, followed by repo-bundled
// scenarios not overridden by user-saved ones.
func (m *Manager) ListScenariosForWorkspace(workspaceID, repoPath string) []TestScenario {
	if m == nil {
		return []TestScenario{}
	}

	var saved []TestScenario
	if m.dataDir != "" {
		m.testStoreMu.Lock()
		saved = m.readScenariosLocked(workspaceID)
		m.testStoreMu.Unlock()
	}

	bundled := readRepoScenarios(repoPath)
	if len(bundled) == 0 {
		if saved == nil {
			return []TestScenario{}
		}
		return saved
	}

	merged := make([]TestScenario, 0, len(saved)+len(bundled))
	seenIDs := make(map[string]bool, len(saved)+len(bundled))

	for _, sc := range saved {
		id := strings.TrimSpace(sc.ID)
		if id != "" {
			if seenIDs[id] {
				continue
			}
			seenIDs[id] = true
		}
		merged = append(merged, sc)
	}

	for _, sc := range bundled {
		id := strings.TrimSpace(sc.ID)
		if id != "" {
			if seenIDs[id] {
				continue
			}
			seenIDs[id] = true
		}
		merged = append(merged, sc)
	}

	return merged
}

func readRepoScenarios(repoPath string) []TestScenario {
	root := strings.TrimSpace(repoPath)
	if root == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(root, ".agent", "browser-scenarios.json"))
	if err != nil {
		return nil
	}
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}))
	if len(trimmed) == 0 {
		return nil
	}

	var parsed []TestScenario
	switch trimmed[0] {
	case '[':
		if err := json.Unmarshal(trimmed, &parsed); err != nil {
			return nil
		}
	case '{':
		var env repoScenariosEnvelope
		if err := json.Unmarshal(trimmed, &env); err != nil {
			return nil
		}
		parsed = env.Scenarios
	default:
		return nil
	}

	if len(parsed) == 0 {
		return nil
	}

	out := make([]TestScenario, 0, len(parsed))
	for idx, sc := range parsed {
		sc.ID = strings.TrimSpace(sc.ID)
		sc.Name = strings.TrimSpace(sc.Name)
		sc.Description = strings.TrimSpace(sc.Description)
		sc.BaseURL = strings.TrimSpace(sc.BaseURL)
		if len(sc.Steps) == 0 {
			continue
		}
		if sc.Name == "" {
			if sc.ID != "" {
				sc.Name = sc.ID
			} else {
				continue
			}
		}
		if sc.ID == "" {
			sc.ID = fmt.Sprintf("repo-scenario-%d", idx+1)
		}
		stepsCopy := make([]TestStep, len(sc.Steps))
		copy(stepsCopy, sc.Steps)
		sc.Steps = stepsCopy
		out = append(out, sc)
	}
	return out
}

// DeleteScenario removes a custom E2E scenario by ID for workspaceID.
func (m *Manager) DeleteScenario(workspaceID, scenarioID string) error {
	if m == nil {
		return errors.New("browser manager is nil")
	}
	if m.dataDir == "" {
		return errors.New("browser dataDir is not configured")
	}
	targetID := strings.TrimSpace(scenarioID)
	if targetID == "" {
		return errors.New("scenario ID is required")
	}

	m.testStoreMu.Lock()
	defer m.testStoreMu.Unlock()

	existing := m.readScenariosLocked(workspaceID)
	filtered := make([]TestScenario, 0, len(existing))
	found := false
	for _, sc := range existing {
		if sc.ID == targetID {
			found = true
			continue
		}
		filtered = append(filtered, sc)
	}
	if !found {
		return fmt.Errorf("scenario %q not found", targetID)
	}

	dir := filepath.Join(m.dataDir, "browser-scenarios")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	payload, err := json.MarshalIndent(filtered, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic0600(dir, ".scenarios-*.tmp", m.scenariosPath(workspaceID), payload)
}

func (m *Manager) readScenariosLocked(workspaceID string) []TestScenario {
	data, err := os.ReadFile(m.scenariosPath(workspaceID))
	if err != nil {
		return []TestScenario{}
	}
	var scenarios []TestScenario
	if err := json.Unmarshal(data, &scenarios); err != nil || scenarios == nil {
		return []TestScenario{}
	}
	return scenarios
}

func (m *Manager) scenariosPath(workspaceID string) string {
	return filepath.Join(m.dataDir, "browser-scenarios", sanitizeWorkspaceFileID(workspaceID)+".json")
}

func writeFileAtomic0600(dir, pattern, target string, payload []byte) error {
	tmpFile, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()

	if _, err := tmpFile.Write(payload); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func sanitizeWorkspaceFileID(id string) string {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return "default"
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" {
		return "default"
	}
	return out
}

func generateRunID() string {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("bt-%d", time.Now().UnixNano())
	}
	return "bt-" + hex.EncodeToString(buf[:])
}

func generateScenarioID() string {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("bs-%d", time.Now().UnixNano())
	}
	return "bs-" + hex.EncodeToString(buf[:])
}

// BuildBrowserQAAgentPrompt generates a structured German system/task prompt for an autonomous
// Browser-QA-Test-Agent (`qa-browser`) using Zenit Ops's live `zenit_browser_*` MCP tools.
func BuildBrowserQAAgentPrompt(targetURL, focus, workspaceName string, lastRun *TestRunResult) string {
	var sb strings.Builder

	wsLabel := strings.TrimSpace(workspaceName)
	if wsLabel == "" {
		wsLabel = "aktueller Workspace"
	}
	urlLabel := strings.TrimSpace(targetURL)
	if urlLabel == "" {
		urlLabel = "http://localhost:4200"
	}

	sb.WriteString("Du bist der autonome **Browser-QA-Test-Agent (`qa-browser`)** von Zenit Ops.\n")
	sb.WriteString(fmt.Sprintf("Workspace: **%s**\n", wsLabel))
	sb.WriteString(fmt.Sprintf("Ziel-URL: **%s**\n", urlLabel))
	if f := strings.TrimSpace(focus); f != "" {
		sb.WriteString(fmt.Sprintf("Prüffokus: **%s**\n", f))
	}

	sb.WriteString("\n### Verfügbare Live-Browser-Werkzeuge (`zenit_browser_*` MCP-Tools)\n")
	sb.WriteString("Nutze die eingebauten Browser-Tools aktiv gegen den laufenden Headless-Chromium:\n")
	sb.WriteString("- `zenit_browser_navigate`: URL öffnen und Ladestatus prüfen\n")
	sb.WriteString("- `zenit_browser_snapshot`: Kompaktes DOM-Snapshot (Überschriften, Selektoren, Text) abrufen\n")
	sb.WriteString("- `zenit_browser_screenshot`: Visuellen Screenshot zur Layout- und Rendering-Prüfung erstellen\n")
	sb.WriteString("- `zenit_browser_click` & `zenit_browser_type`: Interaktive User-Flows (Buttons, Formulare, Navigation) durchspielen\n")
	sb.WriteString("- `zenit_browser_console` & `zenit_browser_network`: JavaScript-Exceptions, Konsolenfehler und HTTP-4xx/5xx-Fehler auswerten\n")
	sb.WriteString("- `zenit_browser_viewport` & `zenit_browser_eval`: Responsive-Check (Desktop `1440x900` & Mobile `390x844`) sowie Overflow- und DOM-Checks durchführen\n")
	sb.WriteString("- `zenit_browser_run_test`: Deklarative E2E-Testläufe als Regressions-Verifikation ausführen\n")

	sb.WriteString("\n### Vorgehensweise\n")
	sb.WriteString("1. **Initialer Audit**: Öffne die Ziel-URL mit `zenit_browser_navigate`, hole ein `zenit_browser_snapshot` und prüfe `zenit_browser_console` sowie `zenit_browser_network`.\n")
	sb.WriteString("2. **Interaktive User-Flows**: Klicke zentrale Navigationselemente, teste Formulareingaben (`zenit_browser_type` + `zenit_browser_click`) und verifiziere erwartete UI-Zustände und Fehlermeldungen.\n")
	sb.WriteString("3. **Responsive & Layout**: Prüfe Desktop (`1440x900`) und Mobile (`390x844`) auf horizontalen Overflow (`scrollWidth <= innerWidth + 4`), abgeschnittene Elemente und Lesbarkeit.\n")
	sb.WriteString("4. **Ursachenanalyse & Fix**: Analysiere jeden gefundenen Bug direkt im Quellcode des Workspaces, behebe ihn sauber und minimalinvasiv.\n")
	sb.WriteString("5. **Re-Verifikation im Live-Browser**: Wiederhole den fehlgeschlagenen Flow sowie Konsolen- und Netzwerkprüfung im Browser, bis alle Checks grün sind, und fasse alle Befunde & Fixes kompakt zusammen.\n")

	if lastRun != nil {
		statusText := "BESTANDEN"
		if !lastRun.Passed {
			statusText = "FEHLGESCHLAGEN"
		}
		sb.WriteString(fmt.Sprintf("\n### Kontext aus letztem E2E-Lauf (%s)\n", statusText))
		sb.WriteString(fmt.Sprintf("- Szenario: %s (%d/%d Schritte bestanden, %.2fs)\n",
			lastRun.ScenarioName, lastRun.PassedSteps, lastRun.TotalSteps, lastRun.DurationSec))
		for _, st := range lastRun.Steps {
			if !st.Passed {
				sb.WriteString(fmt.Sprintf("- Fehlgeschlagener Schritt #%d (`%s` %s): %s\n",
					st.Index+1, st.Action, st.Target, st.Message))
			}
		}
		if len(lastRun.ConsoleErrors) > 0 {
			sb.WriteString(fmt.Sprintf("- Konsolenfehler (%d): %s\n", len(lastRun.ConsoleErrors), lastRun.ConsoleErrors[0].Text))
		}
		if len(lastRun.NetworkErrors) > 0 {
			ne := lastRun.NetworkErrors[0]
			sb.WriteString(fmt.Sprintf("- Netzwerkfehler (%d): HTTP %d %s (%s)\n", len(lastRun.NetworkErrors), ne.Status, ne.URL, ne.ErrorText))
		}
		sb.WriteString("Beginne mit der gezielten Analyse und Behebung dieser Fehler und verifiziere den Fix anschließend erneut im Browser.\n")
	}

	return sb.String()
}
