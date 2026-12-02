package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/apistudio"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/snapshot"
)

// --- v1.3.0: API Studio, Browser Page Audit & Team Blueprint Snapshots ---

var (
	awsIPv6IMDSAddr   = netip.MustParseAddr("fd00:ec2::254")
	alibabaIMDSv4Addr = netip.MustParseAddr("100.100.100.200")
)

func isObfuscatedNumericHost(host string) bool {
	if host == "" {
		return false
	}
	lower := strings.ToLower(host)
	// Reject single-label pure decimal or hex IP encodings (e.g. 2852039166, 0xa9fea9fe).
	if strings.HasPrefix(lower, "0x") {
		if _, err := strconv.ParseUint(lower[2:], 16, 64); err == nil {
			return true
		}
	}
	allDigits := true
	for _, r := range lower {
		if r < '0' || r > '9' {
			allDigits = false
			break
		}
	}
	if allDigits {
		return true
	}
	// Reject dotted numeric forms with octal/hex components (e.g. 0251.0376.0251.0376 or 0xa9.0xfe.0xa9.0xfe).
	parts := strings.Split(lower, ".")
	if len(parts) >= 2 && len(parts) <= 4 {
		allNumLike := true
		hasObfuscation := false
		for _, p := range parts {
			if p == "" {
				allNumLike = false
				break
			}
			if strings.HasPrefix(p, "0x") {
				if _, err := strconv.ParseUint(p[2:], 16, 32); err == nil {
					hasObfuscation = true
					continue
				}
				allNumLike = false
				break
			}
			if len(p) > 1 && p[0] == '0' {
				hasObfuscation = true
			}
			if _, err := strconv.ParseUint(p, 10, 32); err != nil {
				allNumLike = false
				break
			}
		}
		if allNumLike && (hasObfuscation || len(parts) < 4) {
			return true
		}
	}
	return false
}

// validateSSRFTargetURL validates URL parameters accepted by API Studio and Browser Audit handlers.
// It allows local dev servers on other ports while blocking non-http(s) schemes, cloud metadata /
// link-local endpoints, and self-SSRF loops targeting Zenit Ops's own listen host:port.
func (s *Server) validateSSRFTargetURL(r *http.Request, rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return errors.New("url is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("invalid url: %w", err)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return errors.New("blocked: only http and https URLs are allowed")
	}
	if strings.TrimSpace(u.Host) == "" {
		return errors.New("invalid url: host is required")
	}
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(u.Hostname()), "."))
	if host == "" {
		return errors.New("invalid url: hostname is required")
	}

	// Block known cloud metadata hostnames.
	switch host {
	case "metadata.google.internal", "metadata.goog", "metadata", "instance-data", "metadata.azure.internal":
		return errors.New("blocked: cloud metadata endpoint is not allowed")
	}
	if strings.HasSuffix(host, ".metadata.google.internal") {
		return errors.New("blocked: cloud metadata endpoint is not allowed")
	}

	// Block link-local (169.254.0.0/16, fe80::/10), cloud IMDS IPs (fd00:ec2::254, 100.100.100.200),
	// and unspecified addresses (0.0.0.0, ::), including IPv4-mapped IPv6 forms.
	if addr, err := netip.ParseAddr(host); err == nil {
		addr = addr.Unmap()
		if addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr == awsIPv6IMDSAddr || addr == alibabaIMDSv4Addr {
			return errors.New("blocked: link-local and cloud metadata addresses are not allowed")
		}
		if addr.IsUnspecified() {
			return errors.New("blocked: unspecified bind address is not allowed")
		}
	} else if isObfuscatedNumericHost(host) {
		return errors.New("blocked: non-standard numeric IP host is not allowed")
	}

	// Prevent self-SSRF loops targeting Zenit Ops's own host:port.
	targetPort := effectivePort(scheme, u.Port())
	lanURL := ""
	localURL := ""
	configuredPort := 0
	if s != nil {
		lanURL = s.deps.LANURL
		localURL = s.deps.LocalURL
		configuredPort = s.deps.Port
	}

	var reqHost, reqPort string
	var hasExplicitReqPort bool
	if r != nil && strings.TrimSpace(r.Host) != "" {
		reqHost, reqPort, hasExplicitReqPort = parseHostPort(r.Host, r.TLS != nil)
		if reqHost != "" && host == reqHost && targetPort == reqPort {
			return errors.New("blocked: target URL must not point to Zenit Ops itself")
		}
	}

	for _, rawCfg := range []string{localURL, lanURL} {
		if cfgURL, err := url.Parse(strings.TrimSpace(rawCfg)); err == nil && cfgURL.Host != "" {
			cfgHost := strings.ToLower(strings.TrimSpace(cfgURL.Hostname()))
			cfgPort := effectivePort(cfgURL.Scheme, cfgURL.Port())
			if cfgHost != "" && host == cfgHost && targetPort == cfgPort {
				return errors.New("blocked: target URL must not point to Zenit Ops itself")
			}
		}
	}

	if isLoopbackHost(host) || isAllowedLANHost(host, lanURL) {
		if hasExplicitReqPort && targetPort == reqPort {
			return errors.New("blocked: target URL must not point to Zenit Ops itself")
		}
		if !hasExplicitReqPort && reqPort != "" && targetPort == reqPort && (isLoopbackHost(reqHost) || isAllowedLANHost(reqHost, lanURL)) {
			return errors.New("blocked: target URL must not point to Zenit Ops itself")
		}
		if configuredPort > 0 && targetPort == strconv.Itoa(configuredPort) {
			return errors.New("blocked: target URL must not point to Zenit Ops itself")
		}
	}

	return nil
}

func (s *Server) apiStudioStore() *apistudio.Store {
	return apistudio.NewStore(s.resolveServerDataDir())
}

func (s *Server) resolveAgentProviderDefaults(ws config.Workspace, provider, model, effort string) (string, string, string) {
	prov := strings.TrimSpace(provider)
	if prov == "" {
		prov = strings.TrimSpace(ws.DefaultProvider)
	}
	if prov == "" && s.deps.Store != nil {
		prov = strings.TrimSpace(s.deps.Store.Snapshot().DefaultProvider)
	}
	m := strings.TrimSpace(model)
	eff := strings.TrimSpace(effort)
	if prov == "antigravity" && m == "" {
		m = "gemini-4-neon"
		if eff == "" {
			eff = "high"
		}
	}
	return prov, m, eff
}

func isBrowserUnavailableErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no chrome/chromium/edge browser binary found") ||
		strings.Contains(msg, "browser binary") ||
		strings.Contains(msg, "browser manager is nil")
}

func (s *Server) handleAPIStudioState(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	store := s.apiStudioStore()
	state := store.State(ws, apistudio.InferBaseURL(ws))
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) handleAPIStudioExecute(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		Name          string                    `json:"name,omitempty"`
		Method        string                    `json:"method"`
		URL           string                    `json:"url"`
		Headers       map[string]string         `json:"headers,omitempty"`
		Body          string                    `json:"body,omitempty"`
		TimeoutMs     int                       `json:"timeoutMs,omitempty"`
		Assertions    []apistudio.AssertionSpec `json:"assertions,omitempty"`
		SaveToHistory *bool                     `json:"saveToHistory,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	rawURL := strings.TrimSpace(body.URL)
	if rawURL == "" {
		writeErr(w, http.StatusBadRequest, "url is required")
		return
	}
	if err := s.validateSSRFTargetURL(r, rawURL); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	method := strings.TrimSpace(body.Method)
	if method == "" {
		method = http.MethodGet
	}

	saveToHist := true
	if body.SaveToHistory != nil {
		saveToHist = *body.SaveToHistory
	}

	req := apistudio.ExecuteRequest{
		Name:       body.Name,
		Method:     method,
		URL:        rawURL,
		Headers:    body.Headers,
		Body:       body.Body,
		TimeoutMs:  body.TimeoutMs,
		Assertions: body.Assertions,
		SaveToHist: saveToHist,
	}

	// WebUI allows testing both local and staging/remote URLs (localOnly = false).
	resp := apistudio.Execute(r.Context(), req, false)
	if saveToHist {
		_ = s.apiStudioStore().AppendHistory(ws.ID, resp)
	}

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAPIStudioSaveRequest(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var req apistudio.SavedRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	saved, err := s.apiStudioStore().SaveRequest(ws.ID, req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"request": saved,
	})
}

func (s *Server) handleAPIStudioDeleteSaved(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	reqID := strings.TrimSpace(r.PathValue("requestId"))
	if reqID == "" {
		writeErr(w, http.StatusBadRequest, "requestId is required")
		return
	}

	if err := s.apiStudioStore().DeleteSaved(ws.ID, reqID); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": reqID,
	})
}

func (s *Server) handleAPIStudioAIDebug(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner not configured")
		return
	}

	var body struct {
		Method       string `json:"method"`
		URL          string `json:"url"`
		StatusCode   int    `json:"statusCode"`
		ResponseBody string `json:"responseBody"`
		RouteFile    string `json:"routeFile"`
		RouteLine    int    `json:"routeLine"`
		Focus        string `json:"focus"`
		Provider     string `json:"provider"`
		Model        string `json:"model"`
		Effort       string `json:"effort"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	if strings.TrimSpace(body.URL) == "" && strings.TrimSpace(body.RouteFile) == "" && strings.TrimSpace(body.Focus) == "" {
		writeErr(w, http.StatusBadRequest, "url, routeFile, or focus is required")
		return
	}

	method := strings.ToUpper(strings.TrimSpace(body.Method))
	if method == "" {
		method = http.MethodGet
	}
	prompt := buildAPIStudioDebugPrompt(
		ws,
		method,
		body.URL,
		body.StatusCode,
		body.ResponseBody,
		body.RouteFile,
		body.RouteLine,
		body.Focus,
	)

	prov, model, effort := s.resolveAgentProviderDefaults(ws, body.Provider, body.Model, body.Effort)
	summaryTarget := strings.TrimSpace(body.URL)
	if summaryTarget == "" {
		summaryTarget = strings.TrimSpace(body.RouteFile)
	}
	if summaryTarget == "" {
		summaryTarget = "API-Endpunkt"
	}

	job, err := s.deps.Runner.EnqueueWithOptions(ws, runner.EnqueueOptions{
		Provider:    prov,
		Model:       model,
		Effort:      effort,
		Mode:        "ci_debug",
		Prompt:      prompt,
		AgentName:   "api-debugger",
		TaskSummary: fmt.Sprintf("API-Debug: %s %s", method, summaryTarget),
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":     job,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}

func buildAPIStudioDebugPrompt(
	ws config.Workspace,
	method string,
	targetURL string,
	statusCode int,
	responseBody string,
	routeFile string,
	routeLine int,
	focus string,
) string {
	var b strings.Builder
	b.WriteString("Du bist der autonome **API-Debugger (`api-debugger`)** von Zenit Ops.\n")
	b.WriteString("Analysiere die fehlerhafte bzw. unerwartete HTTP-Antwort, finde die echte Grundursache im Backend-Code und behebe sie sauber.\n\n")

	b.WriteString("## Betroffener API-Endpunkt\n")
	fmt.Fprintf(&b, "- Workspace: %s (%s)\n", ws.Name, ws.Path)
	fmt.Fprintf(&b, "- Request: `%s %s`\n", strings.ToUpper(strings.TrimSpace(method)), strings.TrimSpace(targetURL))
	if statusCode > 0 {
		fmt.Fprintf(&b, "- HTTP-Status: %d (%s)\n", statusCode, http.StatusText(statusCode))
	}
	if rf := strings.TrimSpace(routeFile); rf != "" {
		if routeLine > 0 {
			fmt.Fprintf(&b, "- Vermuteter Handler / Fundstelle: `%s:%d`\n", rf, routeLine)
		} else {
			fmt.Fprintf(&b, "- Vermuteter Handler / Fundstelle: `%s`\n", rf)
		}
	}
	if f := strings.TrimSpace(focus); f != "" {
		fmt.Fprintf(&b, "- Zusatzfokus: %s\n", f)
	}

	trimmedResp := strings.TrimSpace(responseBody)
	if trimmedResp != "" {
		if len(trimmedResp) > maxPromptLogsBytes {
			trimmedResp = trimmedResp[:maxPromptLogsBytes] + "\n... (Response-Body gekürzt)"
		}
		b.WriteString("\n## Beobachteter Response-Body\n```text\n")
		b.WriteString(trimmedResp)
		b.WriteString("\n```\n")
	}

	b.WriteString("\n## Auftrag & strikte Leitplanken\n")
	b.WriteString("1. **Architektur-Kontext zuerst prüfen**: Lies `.zenit-graph/GRAPH_REPORT.md` (falls vorhanden), um Router, Middleware, Handler und abhängige Services schnell zu lokalisieren.\n")
	if rf := strings.TrimSpace(routeFile); rf != "" {
		if routeLine > 0 {
			fmt.Fprintf(&b, "2. **Handler gezielt inspizieren**: Starte direkt bei `%s:%d` und prüfe Request-Parsing, Validierung, Business-Logik und Fehlerbehandlung.\n", rf, routeLine)
		} else {
			fmt.Fprintf(&b, "2. **Handler gezielt inspizieren**: Starte direkt bei `%s` und prüfe Request-Parsing, Validierung, Business-Logik und Fehlerbehandlung.\n", rf)
		}
	} else {
		b.WriteString("2. **Root Cause beheben**: Lokalisiere den zuständigen Handler im Code und behebe die eigentliche Ursache sauber ohne Workarounds.\n")
	}
	b.WriteString("3. **Live-Verifikation**: Teste den behobenen Endpunkt abschließend erneut per `zenit_api_request` (sowie passenden Unit-/Integrationstests), um Statuscode und Payload zu bestätigen.\n")
	b.WriteString("4. **Striktes Schutzgebot**: Bearbeite, erstelle oder lösche **NIEMALS** geschützte Pfade (`.git/`, `.env`, `.access_token`, private Schlüssel) und halte `.agent/` konsistent.\n")
	b.WriteString("5. Fasse Ursache, Änderung und Verifikation knapp auf Deutsch zusammen.\n")

	return b.String()
}

func (s *Server) handleBrowserAudit(w http.ResponseWriter, r *http.Request) {
	mgr, ok := s.requireBrowser(w)
	if !ok {
		return
	}

	var body struct {
		URL string `json:"url"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	targetURL := strings.TrimSpace(body.URL)
	if targetURL != "" {
		if err := s.validateSSRFTargetURL(r, targetURL); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	if !mgr.Status().Available {
		writeErr(w, http.StatusServiceUnavailable, "no Chrome/Chromium/Edge browser binary available")
		return
	}

	report, err := mgr.AuditPage(r.Context(), targetURL)
	if err != nil {
		if isBrowserUnavailableErr(err) {
			writeErr(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleBrowserAuditFix(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner not configured")
		return
	}

	var body struct {
		Report   browser.PageAuditReport `json:"report"`
		Focus    string                  `json:"focus"`
		Provider string                  `json:"provider"`
		Model    string                  `json:"model"`
		Effort   string                  `json:"effort"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	if strings.TrimSpace(body.Report.URL) == "" && len(body.Report.Findings) == 0 && strings.TrimSpace(body.Focus) == "" {
		writeErr(w, http.StatusBadRequest, "report or focus is required")
		return
	}

	prompt := browser.BuildAuditFixPrompt(body.Report, body.Focus)
	prov, model, effort := s.resolveAgentProviderDefaults(ws, body.Provider, body.Model, body.Effort)

	summaryURL := strings.TrimSpace(body.Report.URL)
	if summaryURL == "" {
		summaryURL = ws.Name
	}

	job, err := s.deps.Runner.EnqueueWithOptions(ws, runner.EnqueueOptions{
		Provider:    prov,
		Model:       model,
		Effort:      effort,
		Mode:        "verifier",
		Prompt:      prompt,
		AgentName:   "a11y-perf-fixer",
		TaskSummary: fmt.Sprintf("A11y/Perf Audit-Fix: %s", summaryURL),
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":     job,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}

func (s *Server) handleSnapshotExport(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	bundle := snapshot.ExportWorkspace(ws, s.deps.Version, s.deps.Memory, s.deps.DevStack, s.apiStudioStore())

	if dl := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("download"))); dl == "1" || dl == "true" {
		safeName := strings.NewReplacer("/", "-", "\\", "-", "\"", "", " ", "_").Replace(ws.Name)
		if safeName == "" {
			safeName = ws.ID
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", safeName+"-snapshot.json"))
	}

	writeJSON(w, http.StatusOK, bundle)
}

func (s *Server) handleSnapshotImport(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var req snapshot.ImportRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	res, err := snapshot.ImportWorkspace(ws, req, s.deps.Store, s.deps.Memory, s.deps.DevStack, s.apiStudioStore())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, res)
}
