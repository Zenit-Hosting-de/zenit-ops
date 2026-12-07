package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

func (s *Server) requireBrowser(w http.ResponseWriter) (*browser.Manager, bool) {
	if s.deps.Browser == nil {
		writeErr(w, http.StatusServiceUnavailable, "browser manager not configured")
		return nil, false
	}
	return s.deps.Browser, true
}

func (s *Server) handleBrowserStatus(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.requireBrowser(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, mgr.Status())
}

func (s *Server) handleBrowserNavigate(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.requireBrowser(w)
	if !ok {
		return
	}
	var body struct {
		URL            string `json:"url"`
		ViewportWidth  int    `json:"viewportWidth"`
		ViewportHeight int    `json:"viewportHeight"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if err := s.validateSSRFTargetURL(r, body.URL); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.ViewportWidth > 0 && body.ViewportHeight > 0 {
		if err := mgr.SetViewport(r.Context(), body.ViewportWidth, body.ViewportHeight); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	res, err := mgr.Navigate(r.Context(), body.URL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_, _, dataURL, _ := mgr.Screenshot(r.Context(), false)
	writeJSON(w, http.StatusOK, map[string]any{
		"url":           res.URL,
		"title":         res.Title,
		"status":        res.Status,
		"consoleErrors": res.ConsoleErrors,
		"networkErrors": res.NetworkErrors,
		"durationMs":    res.DurationMs,
		"screenshot":    dataURL,
	})
}

func (s *Server) handleBrowserScreenshot(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.requireBrowser(w)
	if !ok {
		return
	}
	var body struct {
		FullPage bool `json:"fullPage"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	_, savedPath, dataURL, err := mgr.Screenshot(r.Context(), body.FullPage)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dataUrl":   dataURL,
		"savedPath": savedPath,
	})
}

func (s *Server) handleBrowserDOM(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.requireBrowser(w)
	if !ok {
		return
	}
	// GET must not launch Chromium (it is reachable cross-site); snapshot only an existing session.
	if !mgr.Status().Running {
		writeErr(w, http.StatusConflict, "no active browser session — navigate first")
		return
	}
	maxChars := 4000
	if raw := strings.TrimSpace(r.URL.Query().Get("maxChars")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			maxChars = n
		}
	}
	snap, err := mgr.DOMSnapshot(r.Context(), maxChars)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleBrowserClick(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.requireBrowser(w)
	if !ok {
		return
	}
	var body struct {
		Selector string `json:"selector"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	clicked, err := mgr.Click(r.Context(), body.Selector)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_, _, dataURL, _ := mgr.Screenshot(r.Context(), false)
	writeJSON(w, http.StatusOK, map[string]any{
		"clicked":    clicked,
		"screenshot": dataURL,
	})
}

func (s *Server) handleBrowserType(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.requireBrowser(w)
	if !ok {
		return
	}
	var body struct {
		Selector string `json:"selector"`
		Text     string `json:"text"`
		Clear    *bool  `json:"clear"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	clearFirst := true
	if body.Clear != nil {
		clearFirst = *body.Clear
	}
	if err := mgr.Type(r.Context(), body.Selector, body.Text, clearFirst); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_, _, dataURL, _ := mgr.Screenshot(r.Context(), false)
	writeJSON(w, http.StatusOK, map[string]any{
		"typed":      true,
		"screenshot": dataURL,
	})
}

func (s *Server) handleBrowserEval(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.requireBrowser(w)
	if !ok {
		return
	}
	var body struct {
		Expression string `json:"expression"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	res, err := mgr.Eval(r.Context(), body.Expression)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": res})
}

func (s *Server) handleBrowserLogs(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.requireBrowser(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"console":       mgr.ConsoleLogs(),
		"networkErrors": mgr.NetworkErrors(),
	})
}

func (s *Server) handleBrowserClose(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.requireBrowser(w)
	if !ok {
		return
	}
	if err := mgr.Close(); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"closed": true})
}

func (s *Server) handleBrowserPresets(w http.ResponseWriter, r *http.Request) {
	baseURL := strings.TrimSpace(r.URL.Query().Get("baseUrl"))
	if baseURL == "" {
		baseURL = "http://127.0.0.1:4200"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scenarios": browser.PresetScenarios(baseURL),
	})
}

func (s *Server) handleListBrowserTests(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	mgr, ok := s.requireBrowser(w)
	if !ok {
		return
	}
	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"runs": mgr.ListTestRuns(ws.ID, limit),
	})
}

func (s *Server) handleRunBrowserTest(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	mgr, ok := s.requireBrowser(w)
	if !ok {
		return
	}
	var sc browser.TestScenario
	if err := json.NewDecoder(r.Body).Decode(&sc); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	run, err := mgr.RunTest(r.Context(), ws.ID, sc)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	evType := bus.EventTask
	statusText := "BESTANDEN"
	if !run.Passed {
		evType = bus.EventError
		statusText = fmt.Sprintf("FEHLGESCHLAGEN (%d/%d Schritte)", run.PassedSteps, run.TotalSteps)
	}
	s.deps.Bus.Publish(bus.Event{
		WorkspaceID: ws.ID,
		Provider:    "zenit-ops",
		AgentName:   "browser-qa",
		Type:        evType,
		Message:     fmt.Sprintf("Browser-E2E-Test %q (%s): %s in %.1fs.", run.ScenarioName, run.BaseURL, statusText, run.DurationSec),
	})
	writeJSON(w, http.StatusOK, map[string]any{"run": run})
}

func (s *Server) handleLaunchBrowserTestAgent(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		URL           string `json:"url"`
		Focus         string `json:"focus"`
		LayerID       string `json:"layerId"`
		Provider      string `json:"provider"`
		Model         string `json:"model"`
		Effort        string `json:"effort"`
		RunSmokeFirst *bool  `json:"runSmokeFirst"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	targetURL := strings.TrimSpace(body.URL)
	if targetURL == "" {
		writeErr(w, http.StatusBadRequest, "url is required")
		return
	}

	var smokeRun *browser.TestRunResult
	runSmoke := true
	if body.RunSmokeFirst != nil {
		runSmoke = *body.RunSmokeFirst
	}
	if runSmoke && s.deps.Browser != nil {
		presets := browser.PresetScenarios(targetURL)
		if len(presets) > 0 {
			if run, err := s.deps.Browser.RunTest(r.Context(), ws.ID, presets[0]); err == nil {
				smokeRun = run
			}
		}
	}

	prov := strings.TrimSpace(body.Provider)
	if prov == "" {
		prov = ws.DefaultProvider
	}
	if prov == "" {
		prov = s.deps.Store.Snapshot().DefaultProvider
	}
	model := strings.TrimSpace(body.Model)
	effort := strings.TrimSpace(body.Effort)
	if prov == "antigravity" && model == "" {
		model = "gemini-4-neon"
		if effort == "" {
			effort = "high"
		}
	}

	scopedWS := ws
	if body.LayerID != "" {
		if layer, found := findLayer(ws, body.LayerID); found {
			scopedWS.Path = resolveWorkspaceLayerPath(ws.Path, layer.Path)
		}
	}

	prompt := browser.BuildBrowserQAAgentPrompt(targetURL, body.Focus, ws.Name, smokeRun)
	job, err := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:    prov,
		Model:       model,
		Effort:      effort,
		Mode:        "verifier",
		Prompt:      prompt,
		AgentName:   "qa-browser",
		LayerID:     body.LayerID,
		TaskSummary: fmt.Sprintf("Browser QA-Agent: %s", targetURL),
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":      job,
		"smokeRun": smokeRun,
		"runtime":  s.deps.Runner.State(ws.ID),
	})
}

func (s *Server) handleListBrowserScenarios(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	mgr, ok := s.requireBrowser(w)
	if !ok {
		return
	}
	scenarios := mgr.ListScenariosForWorkspace(ws.ID, ws.Path)
	if scenarios == nil {
		scenarios = []browser.TestScenario{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scenarios": scenarios,
	})
}

func (s *Server) handleSaveBrowserScenario(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	mgr, ok := s.requireBrowser(w)
	if !ok {
		return
	}
	var scenario browser.TestScenario
	if err := json.NewDecoder(r.Body).Decode(&scenario); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(scenario.ID) == "" {
		if pathID := strings.TrimSpace(r.PathValue("scenarioId")); pathID != "" {
			scenario.ID = pathID
		}
	}
	saved, err := mgr.SaveScenario(ws.ID, scenario)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	status := http.StatusCreated
	if r.Method == http.MethodPut {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{
		"scenario": saved,
	})
}

func (s *Server) handleDeleteBrowserScenario(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	mgr, ok := s.requireBrowser(w)
	if !ok {
		return
	}
	scenarioID := strings.TrimSpace(r.PathValue("scenarioId"))
	if scenarioID == "" {
		writeErr(w, http.StatusBadRequest, "scenarioId is required")
		return
	}
	if err := mgr.DeleteScenario(ws.ID, scenarioID); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": scenarioID,
	})
}
