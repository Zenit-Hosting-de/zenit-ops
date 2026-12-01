package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envarch"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envvault"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/worktree"
)

type serviceStatusItem struct {
	Spec            devstack.ServiceSpec `json:"spec"`
	Status          string               `json:"status"` // "stopped", "running", "healthy"
	PortInUse       bool                 `json:"portInUse"`
	HealthOK        bool                 `json:"healthOk"`
	HealthLatencyMs int64                `json:"healthLatencyMs,omitempty"`
}

type serviceListResponse struct {
	WorkspaceID   string              `json:"workspaceId"`
	WorkspacePath string              `json:"workspacePath"`
	Services      []serviceStatusItem `json:"services"`
	Ports         []devstack.PortInfo `json:"ports"`
	TotalCount    int                 `json:"totalCount"`
	RunningCount  int                 `json:"runningCount"`
	HealthyCount  int                 `json:"healthyCount"`
}

type serviceLogsResponse struct {
	WorkspaceID       string                `json:"workspaceId"`
	WorkspacePath     string                `json:"workspacePath"`
	ServiceID         string                `json:"serviceId,omitempty"`
	Service           *devstack.ServiceSpec `json:"service,omitempty"`
	Status            string                `json:"status"` // "healthy", "running", "stopped", "unreachable", "unknown"
	Port              int                   `json:"port,omitempty"`
	PortInUse         bool                  `json:"portInUse"`
	HealthURL         string                `json:"healthUrl,omitempty"`
	HealthOK          bool                  `json:"healthOk"`
	HTTPStatus        int                   `json:"httpStatus,omitempty"`
	HealthLatencyMs   int64                 `json:"healthLatencyMs,omitempty"`
	HealthError       string                `json:"healthError,omitempty"`
	Diagnostics       []string              `json:"diagnostics"`
	AvailableServices []string              `json:"availableServices"`
}

func (s *Server) toolServiceList(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		CheckHealth *bool `json:"checkHealth"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_service_list: %v", err))
	}
	if s.workspacePath == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return toolError("Geschützter Pfad (.claude / CLAUDE.md) darf nicht analysiert werden.")
	}

	checkHealth := true
	if args.CheckHealth != nil {
		checkHealth = *args.CheckHealth
	}

	ws := s.resolveWorkspaceConfig()
	specs := devstack.DiscoverServices(ws)

	services := make([]serviceStatusItem, 0, len(specs))
	ports := make([]devstack.PortInfo, 0, len(specs))
	seenPorts := make(map[int]bool, len(specs))

	runningCount := 0
	healthyCount := 0

	for _, spec := range specs {
		portInUse := false
		if spec.Port > 0 {
			portInUse = devstack.ProbePort(spec.Port, 250*time.Millisecond)
			if !seenPorts[spec.Port] {
				seenPorts[spec.Port] = true
				ports = append(ports, devstack.PortInfo{
					Port:        spec.Port,
					ServiceID:   spec.ID,
					ServiceName: spec.Name,
					InUse:       portInUse,
					Managed:     false,
				})
			}
		}

		healthOK := false
		var latencyMs int64
		if checkHealth && strings.TrimSpace(spec.HealthURL) != "" && (spec.Port == 0 || portInUse) {
			probeCtx, cancel := context.WithTimeout(ensureContext(ctx), 2*time.Second)
			healthOK, latencyMs = devstack.ProbeHealthURL(probeCtx, spec.HealthURL)
			cancel()
		}

		status := "stopped"
		if healthOK {
			status = "healthy"
			runningCount++
			healthyCount++
		} else if portInUse {
			status = "running"
			runningCount++
		}

		services = append(services, serviceStatusItem{
			Spec:            spec,
			Status:          status,
			PortInUse:       portInUse,
			HealthOK:        healthOK,
			HealthLatencyMs: latencyMs,
		})
	}

	return toolSuccessJSON(serviceListResponse{
		WorkspaceID:   s.workspaceID,
		WorkspacePath: s.workspacePath,
		Services:      services,
		Ports:         ports,
		TotalCount:    len(services),
		RunningCount:  runningCount,
		HealthyCount:  healthyCount,
	})
}

func (s *Server) toolServiceLogs(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		ServiceID string `json:"serviceId"`
		HealthURL string `json:"healthUrl"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_service_logs: %v", err))
	}
	if s.workspacePath == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return toolError("Geschützter Pfad (.claude / CLAUDE.md) darf nicht geprüft werden.")
	}

	ws := s.resolveWorkspaceConfig()
	specs := devstack.DiscoverServices(ws)

	available := make([]string, 0, len(specs))
	for _, spec := range specs {
		available = append(available, spec.ID)
	}

	serviceID := strings.TrimSpace(args.ServiceID)
	explicitURL := strings.TrimSpace(args.HealthURL)

	var matched *devstack.ServiceSpec
	if serviceID != "" {
		for i := range specs {
			if strings.EqualFold(specs[i].ID, serviceID) || strings.EqualFold(specs[i].Name, serviceID) {
				cp := specs[i]
				matched = &cp
				break
			}
		}
		if matched == nil && explicitURL == "" {
			if len(available) == 0 {
				return toolError(fmt.Sprintf("Service %q nicht gefunden (keine automatisch erkannten Services im Workspace).", serviceID))
			}
			return toolError(fmt.Sprintf("Service %q nicht gefunden. Verfügbare Services: %s", serviceID, strings.Join(available, ", ")))
		}
	}

	resp := serviceLogsResponse{
		WorkspaceID:       s.workspaceID,
		WorkspacePath:     s.workspacePath,
		ServiceID:         serviceID,
		Status:            "unknown",
		Diagnostics:       []string{},
		AvailableServices: available,
	}

	effectiveHealthURL := explicitURL
	if matched != nil {
		resp.ServiceID = matched.ID
		resp.Service = matched
		resp.Port = matched.Port
		if effectiveHealthURL == "" {
			effectiveHealthURL = strings.TrimSpace(matched.HealthURL)
		}
		if matched.Port > 0 {
			resp.PortInUse = devstack.ProbePort(matched.Port, 250*time.Millisecond)
			if resp.PortInUse {
				resp.Status = "running"
				resp.Diagnostics = append(resp.Diagnostics, fmt.Sprintf("Port %d ist lokal aktiv (TCP erreichbar).", matched.Port))
			} else {
				resp.Status = "stopped"
				resp.Diagnostics = append(resp.Diagnostics, fmt.Sprintf("Port %d ist derzeit nicht belegt — Service '%s' läuft lokal vermutlich nicht (Startbefehl: %s).", matched.Port, matched.Name, matched.Command))
			}
		} else {
			resp.Status = "stopped"
			resp.Diagnostics = append(resp.Diagnostics, fmt.Sprintf("Für Service '%s' ist kein fester Port hinterlegt (Startbefehl: %s).", matched.Name, matched.Command))
		}
	}

	if effectiveHealthURL != "" {
		parsedURL, err := url.Parse(effectiveHealthURL)
		if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || parsedURL.Host == "" {
			return toolError(fmt.Sprintf("Ungültige healthUrl %q (erwartet http:// oder https://).", effectiveHealthURL))
		}
		resp.HealthURL = effectiveHealthURL

		// Always probe when explicitly supplied, or when matched service port is open / unspecified.
		if explicitURL != "" || matched == nil || matched.Port == 0 || resp.PortInUse {
			probeCtx, cancel := context.WithTimeout(ensureContext(ctx), 3*time.Second)
			ok, statusCode, latencyMs, probeErr := probeHTTPHealthDetailed(probeCtx, effectiveHealthURL)
			cancel()

			resp.HealthOK = ok
			resp.HTTPStatus = statusCode
			resp.HealthLatencyMs = latencyMs
			if probeErr != "" {
				resp.HealthError = probeErr
				resp.Diagnostics = append(resp.Diagnostics, fmt.Sprintf("HTTP-Health-Probe (%s) fehlgeschlagen: %s", effectiveHealthURL, probeErr))
				if !resp.PortInUse {
					resp.Status = "unreachable"
				}
			} else if ok {
				resp.Status = "healthy"
				resp.Diagnostics = append(resp.Diagnostics, fmt.Sprintf("HTTP-Health-Probe (%s) erfolgreich: HTTP %d in %d ms.", effectiveHealthURL, statusCode, latencyMs))
			} else {
				resp.Diagnostics = append(resp.Diagnostics, fmt.Sprintf("HTTP-Health-Probe (%s) antwortete mit Fehlerstatus HTTP %d in %d ms.", effectiveHealthURL, statusCode, latencyMs))
				if resp.Status == "unknown" {
					resp.Status = "running"
				}
			}
		}
	} else if matched == nil {
		if len(available) == 0 {
			resp.Diagnostics = append(resp.Diagnostics, "Keine lokalen Dev-Services im Workspace erkannt. Übergib 'healthUrl' für einen direkten HTTP-Check.")
		} else {
			resp.Diagnostics = append(resp.Diagnostics, fmt.Sprintf("%d lokale(r) Service(s) erkannt. Übergib 'serviceId' (z. B. %s) oder 'healthUrl' für Live-Diagnosen.", len(available), available[0]))
		}
	}

	return toolSuccessJSON(resp)
}

func (s *Server) toolWorktreeList(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct{}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_worktree_list: %v", err))
	}
	if s.workspacePath == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return toolError("Geschützter Pfad (.claude / CLAUDE.md) darf nicht geprüft werden.")
	}

	resp, err := worktree.List(ensureContext(ctx), s.dataDir, s.workspaceID, s.workspacePath)
	if err != nil {
		return toolError(fmt.Sprintf("Git-Worktrees konnten nicht aufgelistet werden: %v", err))
	}
	return toolSuccessJSON(resp)
}

func (s *Server) toolWorktreeCreate(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Name     string `json:"name"`
		Branch   string `json:"branch"`
		BaseRef  string `json:"baseRef"`
		Existing bool   `json:"existing"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_worktree_create: %v", err))
	}
	if s.workspacePath == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return toolError("Geschützter Pfad (.claude / CLAUDE.md) darf nicht verändert werden.")
	}

	name := strings.TrimSpace(args.Name)
	if name == "" {
		return toolError("Parameter 'name' ist erforderlich.")
	}
	if isProtectedPath(name) || isProtectedPath(args.Branch) {
		return toolError("Geschützter Pfad (.claude / CLAUDE.md) ist als Worktree- oder Branch-Name nicht erlaubt.")
	}

	wt, err := worktree.Create(ensureContext(ctx), s.dataDir, s.workspaceID, s.workspacePath, worktree.CreateRequest{
		Name:     name,
		Branch:   strings.TrimSpace(args.Branch),
		BaseRef:  strings.TrimSpace(args.BaseRef),
		Existing: args.Existing,
	})
	if err != nil {
		return toolError(fmt.Sprintf("Git-Worktree konnte nicht erstellt werden: %v", err))
	}
	return toolSuccessJSON(wt)
}

func (s *Server) toolEnvCheck(rawArgs json.RawMessage) callToolResult {
	var args struct{}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_env_check: %v", err))
	}
	if s.workspacePath == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return toolError("Geschützter Pfad (.claude / CLAUDE.md) darf nicht geprüft werden.")
	}

	ws := s.resolveWorkspaceConfig()
	binPath := resolveMCPBinaryPath()

	profile := envarch.DetectWorkspace(ws, envarch.AnalyzeRequest{
		BinaryPath: binPath,
	})
	allMCPs := envarch.RecommendMCPs(profile, binPath)
	recommended := make([]envarch.MCPServerSpec, 0, len(allMCPs))
	for _, spec := range allMCPs {
		if spec.SelectedByDefault {
			recommended = append(recommended, spec)
		}
	}

	report := envvault.ScanWorkspace(ws, recommended)
	return toolSuccessJSON(report)
}

func ensureContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func probeHTTPHealthDetailed(ctx context.Context, rawURL string) (ok bool, statusCode int, latencyMs int64, errMsg string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false, 0, 0, err.Error()
	}

	client := &http.Client{
		Transport: &http.Transport{
			DisableKeepAlives: true,
		},
	}

	start := time.Now()
	resp, err := client.Do(req)
	latencyMs = time.Since(start).Milliseconds()
	if err != nil {
		return false, 0, latencyMs, err.Error()
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()

	statusCode = resp.StatusCode
	ok = statusCode >= 200 && statusCode < 400
	return ok, statusCode, latencyMs, ""
}
