package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
)

// --- Browser & QA Tool Implementations ---

func (s *Server) toolBrowserNavigate(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		URL            string `json:"url"`
		ViewportWidth  int    `json:"viewportWidth"`
		ViewportHeight int    `json:"viewportHeight"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_navigate: %v", err))
	}

	targetURL := strings.TrimSpace(args.URL)
	if targetURL == "" {
		return toolError("Parameter 'url' ist erforderlich.")
	}
	if args.ViewportWidth < 0 || args.ViewportHeight < 0 {
		return toolError("Parameter 'viewportWidth' und 'viewportHeight' müssen positiv sein.")
	}
	runCtx := ensureContext(ctx)
	mgr := s.ensureBrowser()
	if err := s.checkSelfSSRF(targetURL); err != nil {
		return toolError(fmt.Sprintf("Navigation blockiert: %v", err))
	}
	if err := mgr.ValidateTargetURL(runCtx, targetURL); err != nil {
		return toolError(fmt.Sprintf("Navigation blockiert: %v", err))
	}

	if args.ViewportWidth > 0 || args.ViewportHeight > 0 {
		st := mgr.Status()
		w, h := args.ViewportWidth, args.ViewportHeight
		if w == 0 {
			w = st.ViewportWidth
			if w <= 0 {
				w = 1440
			}
		}
		if h == 0 {
			h = st.ViewportHeight
			if h <= 0 {
				h = 900
			}
		}
		if err := mgr.SetViewport(runCtx, w, h); err != nil {
			return toolError(fmt.Sprintf("Viewport konnte nicht gesetzt werden: %v", err))
		}
	}

	res, err := mgr.Navigate(runCtx, targetURL)
	if err != nil {
		return toolError(fmt.Sprintf("Navigation fehlgeschlagen: %v", err))
	}
	return toolSuccessJSON(res)
}

func (s *Server) toolBrowserDOM(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		MaxChars int `json:"maxChars"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_dom: %v", err))
	}
	if args.MaxChars < 0 {
		return toolError("Parameter 'maxChars' darf nicht negativ sein.")
	}
	mgr := s.ensureBrowser()

	snap, err := mgr.DOMSnapshot(ensureContext(ctx), args.MaxChars)
	if err != nil {
		return toolError(fmt.Sprintf("DOM-Snapshot fehlgeschlagen: %v", err))
	}
	return toolSuccessJSON(snap)
}

func (s *Server) toolBrowserClick(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Selector string `json:"selector"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_click: %v", err))
	}

	selector := strings.TrimSpace(args.Selector)
	if selector == "" {
		return toolError("Parameter 'selector' ist erforderlich.")
	}
	mgr := s.ensureBrowser()

	desc, err := mgr.Click(ensureContext(ctx), selector)
	if err != nil {
		return toolError(fmt.Sprintf("Klick fehlgeschlagen: %v", err))
	}
	st := mgr.Status()
	return toolSuccessJSON(map[string]any{
		"clicked": desc,
		"url":     st.CurrentURL,
		"title":   st.Title,
	})
}

func (s *Server) toolBrowserType(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Selector string  `json:"selector"`
		Text     *string `json:"text"`
		Clear    *bool   `json:"clear"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_type: %v", err))
	}

	selector := strings.TrimSpace(args.Selector)
	if selector == "" {
		return toolError("Parameter 'selector' ist erforderlich.")
	}
	if args.Text == nil {
		return toolError("Parameter 'text' ist erforderlich.")
	}
	mgr := s.ensureBrowser()

	clearFirst := true
	if args.Clear != nil {
		clearFirst = *args.Clear
	}

	if err := mgr.Type(ensureContext(ctx), selector, *args.Text, clearFirst); err != nil {
		return toolError(fmt.Sprintf("Texteingabe fehlgeschlagen: %v", err))
	}
	return toolSuccessJSON(map[string]any{
		"ok":       true,
		"selector": selector,
		"text":     *args.Text,
		"clear":    clearFirst,
	})
}

func (s *Server) toolBrowserEval(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Expression string `json:"expression"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_eval: %v", err))
	}

	expr := strings.TrimSpace(args.Expression)
	if expr == "" {
		return toolError("Parameter 'expression' ist erforderlich.")
	}
	mgr := s.ensureBrowser()

	val, err := mgr.Eval(ensureContext(ctx), expr)
	if err != nil {
		return toolError(fmt.Sprintf("JavaScript-Auswertung fehlgeschlagen: %v", err))
	}
	return toolSuccessJSON(val)
}

func buildScreenshotToolResult(payload map[string]any, pngBytes []byte) callToolResult {
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return toolError(fmt.Sprintf("JSON-Kodierung fehlgeschlagen: %v", err))
	}
	content := []toolContent{
		{
			Type: "text",
			Text: string(raw),
		},
	}
	if len(pngBytes) > 0 {
		content = append(content, toolContent{
			Type:     "image",
			Data:     base64.StdEncoding.EncodeToString(pngBytes),
			MimeType: "image/png",
		})
	}
	return callToolResult{
		Content: content,
		IsError: false,
	}
}

func (s *Server) toolBrowserScreenshot(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		FullPage bool `json:"fullPage"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_screenshot: %v", err))
	}
	mgr := s.ensureBrowser()

	pngBytes, savedPath, dataURL, err := mgr.Screenshot(ensureContext(ctx), args.FullPage)
	if err != nil {
		return toolError(fmt.Sprintf("Screenshot fehlgeschlagen: %v", err))
	}
	st := mgr.Status()
	payload := map[string]any{
		"path":           savedPath,
		"bytes":          len(pngBytes),
		"url":            st.CurrentURL,
		"title":          st.Title,
		"fullPage":       args.FullPage,
		"viewportWidth":  st.ViewportWidth,
		"viewportHeight": st.ViewportHeight,
	}
	if savedPath == "" && len(dataURL) > 0 && len(dataURL) <= 8192 {
		payload["dataUrl"] = dataURL
	}
	return buildScreenshotToolResult(payload, pngBytes)
}

func (s *Server) toolBrowserConsole(rawArgs json.RawMessage) callToolResult {
	var args struct{}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_console: %v", err))
	}
	mgr := s.ensureBrowser()

	logs := mgr.ConsoleLogs()
	netErrs := mgr.NetworkErrors()
	consoleErrs := 0
	for _, entry := range logs {
		if entry.Level == "error" {
			consoleErrs++
		}
	}
	st := mgr.Status()
	return toolSuccessJSON(map[string]any{
		"url":               st.CurrentURL,
		"consoleCount":      len(logs),
		"consoleErrorCount": consoleErrs,
		"networkErrorCount": len(netErrs),
		"consoleLogs":       logs,
		"networkErrors":     netErrs,
	})
}

type browserTestStepReport struct {
	Index         int    `json:"index"`
	Action        string `json:"action"`
	Target        string `json:"target,omitempty"`
	Value         string `json:"value,omitempty"`
	Passed        bool   `json:"passed"`
	Message       string `json:"message"`
	DurationMs    int64  `json:"durationMs"`
	HasScreenshot bool   `json:"hasScreenshot,omitempty"`
}

type browserTestReport struct {
	ID                  string                  `json:"id"`
	WorkspaceID         string                  `json:"workspaceId"`
	ScenarioName        string                  `json:"scenarioName"`
	BaseURL             string                  `json:"baseUrl"`
	Passed              bool                    `json:"passed"`
	TotalSteps          int                     `json:"totalSteps"`
	PassedSteps         int                     `json:"passedSteps"`
	FailedSteps         int                     `json:"failedSteps"`
	DurationSec         float64                 `json:"durationSec"`
	Steps               []browserTestStepReport `json:"steps"`
	ConsoleErrors       []browser.ConsoleEntry  `json:"consoleErrors"`
	NetworkErrors       []browser.NetworkError  `json:"networkErrors"`
	SavedScreenshots    []string                `json:"savedScreenshots"`
	FinalScreenshotPath string                  `json:"finalScreenshotPath,omitempty"`
	CreatedAt           time.Time               `json:"createdAt"`
}

func (s *Server) toolBrowserTest(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		URL    string             `json:"url"`
		Name   string             `json:"name"`
		Preset string             `json:"preset"`
		Steps  []browser.TestStep `json:"steps"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_test: %v", err))
	}

	targetURL := strings.TrimSpace(args.URL)
	if targetURL == "" {
		return toolError("Parameter 'url' ist erforderlich.")
	}
	runCtx := ensureContext(ctx)
	mgr := s.ensureBrowser()
	if err := s.checkSelfSSRF(targetURL); err != nil {
		return toolError(fmt.Sprintf("Browser-Test blockiert: %v", err))
	}
	if err := mgr.ValidateTargetURL(runCtx, targetURL); err != nil {
		return toolError(fmt.Sprintf("Browser-Test blockiert: %v", err))
	}

	preset := strings.ToLower(strings.TrimSpace(args.Preset))
	if preset != "" && len(args.Steps) > 0 {
		return toolError("Bitte entweder 'preset' oder benutzerdefinierte 'steps' angeben, nicht beides.")
	}

	// Also validate any explicit navigate targets in custom steps against SSRF / metadata policies.
	baseParsed, _ := url.Parse(targetURL)
	for i, step := range args.Steps {
		if strings.EqualFold(strings.TrimSpace(step.Action), "navigate") {
			stepTarget := strings.TrimSpace(step.Target)
			if stepTarget == "" {
				continue
			}
			resolvedStepURL := stepTarget
			if baseParsed != nil {
				if ref, err := url.Parse(stepTarget); err == nil {
					resolvedStepURL = baseParsed.ResolveReference(ref).String()
				}
			}
			if err := s.checkSelfSSRF(resolvedStepURL); err != nil {
				return toolError(fmt.Sprintf("Browser-Test Schritt %d blockiert: %v", i+1, err))
			}
			if err := mgr.ValidateTargetURL(runCtx, resolvedStepURL); err != nil {
				return toolError(fmt.Sprintf("Browser-Test Schritt %d blockiert: %v", i+1, err))
			}
		}
	}

	var scenario browser.TestScenario
	if len(args.Steps) > 0 {
		name := strings.TrimSpace(args.Name)
		if name == "" {
			name = "Custom Browser E2E Test"
		}
		scenario = browser.TestScenario{
			Name:    name,
			BaseURL: targetURL,
			Steps:   args.Steps,
		}
	} else {
		if preset == "" {
			preset = "smoke"
		}
		sc, ok := resolvePresetScenario(targetURL, preset)
		if !ok {
			return toolError(fmt.Sprintf("Unbekanntes Browser-Test-Preset %q (erlaubt: smoke, responsive, ui).", args.Preset))
		}
		if customName := strings.TrimSpace(args.Name); customName != "" {
			sc.Name = customName
		}
		scenario = sc
	}

	screenshotsDir := ""
	if s.dataDir != "" {
		screenshotsDir = filepath.Join(s.dataDir, "screenshots")
	}
	beforeShots := listScreenshotFiles(screenshotsDir)

	runRes, err := mgr.RunTest(runCtx, s.workspaceID, scenario)
	if err != nil {
		return toolError(fmt.Sprintf("Browser-Test konnte nicht ausgeführt werden: %v", err))
	}

	savedShots := newScreenshotPaths(screenshotsDir, beforeShots)
	finalShotPath := ""
	if len(savedShots) > 0 {
		finalShotPath = savedShots[len(savedShots)-1]
	}

	steps := make([]browserTestStepReport, len(runRes.Steps))
	for i, st := range runRes.Steps {
		steps[i] = browserTestStepReport{
			Index:         st.Index,
			Action:        st.Action,
			Target:        st.Target,
			Value:         st.Value,
			Passed:        st.Passed,
			Message:       st.Message,
			DurationMs:    st.DurationMs,
			HasScreenshot: st.ScreenshotDataURL != "",
		}
	}

	consoleErrs := runRes.ConsoleErrors
	if consoleErrs == nil {
		consoleErrs = []browser.ConsoleEntry{}
	}
	netErrs := runRes.NetworkErrors
	if netErrs == nil {
		netErrs = []browser.NetworkError{}
	}

	report := browserTestReport{
		ID:                  runRes.ID,
		WorkspaceID:         runRes.WorkspaceID,
		ScenarioName:        runRes.ScenarioName,
		BaseURL:             runRes.BaseURL,
		Passed:              runRes.Passed,
		TotalSteps:          runRes.TotalSteps,
		PassedSteps:         runRes.PassedSteps,
		FailedSteps:         runRes.FailedSteps,
		DurationSec:         runRes.DurationSec,
		Steps:               steps,
		ConsoleErrors:       consoleErrs,
		NetworkErrors:       netErrs,
		SavedScreenshots:    savedShots,
		FinalScreenshotPath: finalShotPath,
		CreatedAt:           runRes.CreatedAt,
	}
	return toolSuccessJSON(report)
}

func resolvePresetScenario(baseURL, preset string) (browser.TestScenario, bool) {
	var wantID string
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "smoke", "smoke-zero-error":
		wantID = "smoke-zero-error"
	case "responsive", "responsive-desktop-mobile":
		wantID = "responsive-desktop-mobile"
	case "ui", "interactive-ui-health":
		wantID = "interactive-ui-health"
	default:
		return browser.TestScenario{}, false
	}

	for _, sc := range browser.PresetScenarios(baseURL) {
		if sc.ID == wantID {
			return sc, true
		}
	}
	return browser.TestScenario{}, false
}

func listScreenshotFiles(dir string) map[string]struct{} {
	existing := make(map[string]struct{})
	if dir == "" {
		return existing
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return existing
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			existing[entry.Name()] = struct{}{}
		}
	}
	return existing
}

func newScreenshotPaths(dir string, before map[string]struct{}) []string {
	if dir == "" {
		return []string{}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []string{}
	}
	names := make([]string, 0)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".png") {
			continue
		}
		if _, existed := before[name]; !existed {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	paths := make([]string, len(names))
	for i, name := range names {
		paths[i] = filepath.Join(dir, name)
	}
	return paths
}
