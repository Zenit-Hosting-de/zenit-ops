package mcp

import (
	"context"
	"encoding/json"
	"fmt"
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
	if s.browser == nil {
		s.browser = browser.NewManager(s.dataDir)
	}
	return s.browser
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
		return toolError("Geschützter Pfad (.claude / CLAUDE.md) darf nicht analysiert werden.")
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

	method := strings.ToUpper(strings.TrimSpace(args.Method))
	if method == "" {
		method = "GET"
	}

	// Enforce strict loopback-only SSRF protection (localOnly: true).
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

	report, err := s.ensureBrowser().AuditPage(ensureContext(ctx), strings.TrimSpace(args.URL))
	if err != nil {
		return toolError(fmt.Sprintf("Browser-Audit fehlgeschlagen: %v", err))
	}
	return toolSuccessJSON(report)
}
