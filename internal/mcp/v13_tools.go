package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/apistudio"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
)

const maxMCPBodyPreviewBytes = 8192

type apiRoutesResponse struct {
	BaseURLHint string                      `json:"baseUrlHint"`
	TotalCount  int                         `json:"totalCount"`
	Routes      []apistudio.DiscoveredRoute `json:"routes"`
}

type apiRequestResponse struct {
	Method        string                      `json:"method"`
	URL           string                      `json:"url"`
	StatusCode    int                         `json:"statusCode"`
	StatusText    string                      `json:"statusText"`
	LatencyMs     int64                       `json:"latencyMs"`
	SizeBytes     int                         `json:"sizeBytes"`
	Headers       map[string]string           `json:"headers"`
	BodyPreview   string                      `json:"bodyPreview"`
	BodyTruncated bool                        `json:"bodyTruncated"`
	IsJSON        bool                        `json:"isJson"`
	Assertions    []apistudio.AssertionResult `json:"assertions"`
	AllPassed     bool                        `json:"allPassed"`
}

func (s *Server) ensureBrowser() *browser.Manager {
	s.mu.Lock()
	if s.browser == nil {
		s.browser = browser.NewManager(s.dataDir)
	}
	mgr := s.browser
	daemon := strings.TrimSpace(s.daemonURL)
	s.mu.Unlock()
	if daemon != "" {
		mgr.SetSelfListenAddr(daemon)
	}
	return mgr
}

func (s *Server) getDaemonURL() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return strings.TrimSpace(s.daemonURL)
}

func (s *Server) checkSelfSSRF(targetURL string) error {
	parsed, err := url.Parse(strings.TrimSpace(targetURL))
	if err != nil || parsed == nil {
		return nil
	}
	if apistudio.IsSelfTarget(parsed) {
		return fmt.Errorf("Ziel %q durch Self-SSRF-Schutz blockiert (interne Zenit-Ops-API nicht erreichbar)", parsed.Host)
	}
	if daemon := s.getDaemonURL(); daemon != "" {
		if du, dErr := url.Parse(daemon); dErr == nil && du != nil && du.Host != "" {
			dPort := du.Port()
			if dPort == "" {
				if strings.EqualFold(du.Scheme, "https") {
					dPort = "443"
				} else {
					dPort = "80"
				}
			}
			tPort := parsed.Port()
			if tPort == "" {
				if strings.EqualFold(parsed.Scheme, "https") {
					tPort = "443"
				} else {
					tPort = "80"
				}
			}
			if dPort != "" && dPort == tPort {
				h := strings.ToLower(strings.Trim(strings.TrimSpace(parsed.Hostname()), "[]"))
				dh := strings.ToLower(strings.Trim(strings.TrimSpace(du.Hostname()), "[]"))
				if h == dh || h == "127.0.0.1" || h == "localhost" || h == "::1" || h == "0.0.0.0" || h == "::" {
					return fmt.Errorf("Ziel %q durch Self-SSRF-Schutz blockiert (interne Zenit-Ops-API nicht erreichbar)", parsed.Host)
				}
			}
		}
	}
	return nil
}

func (s *Server) toolAPIRoutes(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Method string `json:"method"`
		Filter string `json:"filter"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_api_routes: %v", err))
	}
	if s.workspacePath == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return toolError("Geschützter Pfad darf nicht analysiert werden.")
	}

	ws := s.resolveWorkspaceConfig()
	discovered := apistudio.DiscoverRoutes(ws)
	baseURLHint := apistudio.InferBaseURL(ws)

	methodFilter := strings.ToUpper(strings.TrimSpace(args.Method))
	pathFilter := strings.ToLower(strings.TrimSpace(args.Filter))

	filtered := make([]apistudio.DiscoveredRoute, 0, len(discovered))
	for _, route := range discovered {
		if methodFilter != "" && !strings.EqualFold(route.Method, methodFilter) {
			continue
		}
		if pathFilter != "" && !strings.Contains(strings.ToLower(route.Path), pathFilter) {
			continue
		}
		filtered = append(filtered, route)
	}

	return toolSuccessJSON(apiRoutesResponse{
		BaseURLHint: baseURLHint,
		TotalCount:  len(filtered),
		Routes:      filtered,
	})
}

func (s *Server) toolAPIRequest(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Method     string                    `json:"method"`
		URL        string                    `json:"url"`
		Headers    map[string]string         `json:"headers"`
		Body       string                    `json:"body"`
		TimeoutMs  int                       `json:"timeoutMs"`
		Assertions []apistudio.AssertionSpec `json:"assertions"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_api_request: %v", err))
	}

	targetURL := strings.TrimSpace(args.URL)
	if targetURL == "" {
		return toolError("Parameter 'url' ist erforderlich.")
	}
	if err := s.checkSelfSSRF(targetURL); err != nil {
		return toolError(fmt.Sprintf("API-Request blockiert: %v", err))
	}

	method := strings.ToUpper(strings.TrimSpace(args.Method))
	if method == "" {
		method = "GET"
	}

	// Enforce strict loopback-only + self-SSRF + cloud-metadata protection (localOnly: true).
	execResp := apistudio.Execute(ensureContext(ctx), apistudio.ExecuteRequest{
		Method:     method,
		URL:        targetURL,
		Headers:    args.Headers,
		Body:       args.Body,
		TimeoutMs:  args.TimeoutMs,
		Assertions: args.Assertions,
	}, true)

	if execResp.Error != "" {
		return toolError(fmt.Sprintf("API-Request fehlgeschlagen: %s", execResp.Error))
	}

	bodyPreview := execResp.Body
	truncated := execResp.BodyTruncated
	if len(bodyPreview) > maxMCPBodyPreviewBytes {
		bodyPreview = bodyPreview[:maxMCPBodyPreviewBytes]
		truncated = true
	}

	headers := execResp.Headers
	if headers == nil {
		headers = map[string]string{}
	}
	assertions := execResp.Assertions
	if assertions == nil {
		assertions = []apistudio.AssertionResult{}
	}

	return toolSuccessJSON(apiRequestResponse{
		Method:        execResp.Method,
		URL:           execResp.URL,
		StatusCode:    execResp.StatusCode,
		StatusText:    execResp.StatusText,
		LatencyMs:     execResp.LatencyMs,
		SizeBytes:     execResp.SizeBytes,
		Headers:       headers,
		BodyPreview:   bodyPreview,
		BodyTruncated: truncated,
		IsJSON:        execResp.IsJSON,
		Assertions:    assertions,
		AllPassed:     execResp.AllPassed,
	})
}

func (s *Server) toolBrowserAudit(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		URL string `json:"url"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_audit: %v", err))
	}

	runCtx := ensureContext(ctx)
	targetURL := strings.TrimSpace(args.URL)
	mgr := s.ensureBrowser()
	if targetURL != "" {
		if err := s.checkSelfSSRF(targetURL); err != nil {
			return toolError(fmt.Sprintf("Browser-Audit blockiert: %v", err))
		}
		if err := mgr.ValidateTargetURL(runCtx, targetURL); err != nil {
			return toolError(fmt.Sprintf("Browser-Audit blockiert: %v", err))
		}
	}

	report, err := mgr.AuditPage(runCtx, targetURL)
	if err != nil {
		return toolError(fmt.Sprintf("Browser-Audit fehlgeschlagen: %v", err))
	}
	return toolSuccessJSON(report)
}
