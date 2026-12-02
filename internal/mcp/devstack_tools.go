package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envarch"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envvault"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/worktree"
)

const (
	defaultServiceLogLimit = 100
	maxServiceLogLimit     = 500
	maxServiceLogFileBytes = 64 * 1024
)

var serviceHealthMetadataPrefixes = []netip.Prefix{
	netip.MustParsePrefix("169.254.0.0/16"),     // IPv4 link-local & AWS/GCP/Azure IMDS
	netip.MustParsePrefix("fe80::/10"),          // IPv6 link-local
	netip.MustParsePrefix("fd00:ec2::254/128"),  // AWS IPv6 IMDS
	netip.MustParsePrefix("100.100.100.200/32"), // Alibaba Cloud metadata
}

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
	LogSource         string                `json:"logSource,omitempty"` // "daemon", "file", "probe_only"
	LogFiles          []string              `json:"logFiles,omitempty"`
	Logs              []devstack.LogLine    `json:"logs,omitempty"`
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
		return toolError("Geschützter Pfad darf nicht analysiert werden.")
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
			if _, vErr := s.validateServiceHealthURL(spec.HealthURL); vErr == nil {
				probeCtx, cancel := context.WithTimeout(ensureContext(ctx), 2*time.Second)
				ok, _, lat, _ := s.probeHTTPHealthDetailed(probeCtx, spec.HealthURL)
				cancel()
				healthOK = ok
				latencyMs = lat
			}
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
		Limit     int    `json:"limit"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_service_logs: %v", err))
	}
	if s.workspacePath == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return toolError("Geschützter Pfad darf nicht geprüft werden.")
	}
	if args.Limit < 0 {
		return toolError("Parameter 'limit' darf nicht negativ sein.")
	}
	logLimit := args.Limit
	if logLimit == 0 {
		logLimit = defaultServiceLogLimit
	}
	if logLimit > maxServiceLogLimit {
		logLimit = maxServiceLogLimit
	}

	runCtx := ensureContext(ctx)
	ws := s.resolveWorkspaceConfig()
	specs := devstack.DiscoverServices(ws)

	available := make([]string, 0, len(specs))
	for _, spec := range specs {
		available = append(available, spec.ID)
	}

	serviceID := strings.TrimSpace(args.ServiceID)
	explicitURL := strings.TrimSpace(args.HealthURL)

	// Validate explicit healthUrl immediately against loopback, cloud-metadata, and self-SSRF guards.
	if explicitURL != "" {
		if _, err := s.validateServiceHealthURL(explicitURL); err != nil {
			return toolError(fmt.Sprintf("Ungültige oder blockierte healthUrl: %v", err))
		}
	}

	var matched *devstack.ServiceSpec
	if serviceID != "" {
		for i := range specs {
			if strings.EqualFold(specs[i].ID, serviceID) || strings.EqualFold(specs[i].Name, serviceID) {
				cp := specs[i]
				matched = &cp
				break
			}
		}
	}

	// Attempt to fetch live daemon logs if a Zenit Ops daemon is reachable.
	targetLogServiceID := serviceID
	if matched != nil {
		targetLogServiceID = matched.ID
	}
	daemonLogs, daemonBase, daemonOK := s.fetchDaemonServiceLogs(runCtx, targetLogServiceID, logLimit)

	if serviceID != "" && matched == nil && explicitURL == "" && !daemonOK {
		if len(available) == 0 {
			return toolError(fmt.Sprintf("Service %q nicht gefunden (keine automatisch erkannten Services im Workspace).", serviceID))
		}
		return toolError(fmt.Sprintf("Service %q nicht gefunden. Verfügbare Services: %s", serviceID, strings.Join(available, ", ")))
	}

	resp := serviceLogsResponse{
		WorkspaceID:       s.workspaceID,
		WorkspacePath:     s.workspacePath,
		ServiceID:         targetLogServiceID,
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
		if _, err := s.validateServiceHealthURL(effectiveHealthURL); err != nil {
			return toolError(fmt.Sprintf("Ungültige oder blockierte healthUrl: %v", err))
		}
		resp.HealthURL = effectiveHealthURL

		// Always probe when explicitly supplied, or when matched service port is open / unspecified.
		if explicitURL != "" || matched == nil || matched.Port == 0 || resp.PortInUse {
			probeCtx, cancel := context.WithTimeout(runCtx, 3*time.Second)
			ok, statusCode, latencyMs, probeErr := s.probeHTTPHealthDetailed(probeCtx, effectiveHealthURL)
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
	} else if matched == nil && !daemonOK {
		if len(available) == 0 {
			resp.Diagnostics = append(resp.Diagnostics, "Keine lokalen Dev-Services im Workspace erkannt. Übergib 'healthUrl' für einen direkten HTTP-Check.")
		} else {
			resp.Diagnostics = append(resp.Diagnostics, fmt.Sprintf("%d lokale(r) Service(s) erkannt. Übergib 'serviceId' (z. B. %s) oder 'healthUrl' für Live-Diagnosen.", len(available), available[0]))
		}
	}

	// Attach real logs: prefer live daemon ring buffer, then local workspace .log files.
	if daemonOK && len(daemonLogs) > 0 {
		resp.LogSource = "daemon"
		resp.Logs = daemonLogs
		resp.Diagnostics = append(resp.Diagnostics, fmt.Sprintf("Live-Service-Logs vom Zenit-Ops-Daemon (%s) geladen: %d Zeile(n).", daemonBase, len(daemonLogs)))
		if resp.Status == "unknown" {
			resp.Status = "running"
		}
	} else {
		fileLogs, logFiles := s.readWorkspaceServiceLogFiles(matched, targetLogServiceID, logLimit)
		if len(fileLogs) > 0 {
			resp.LogSource = "file"
			resp.LogFiles = logFiles
			resp.Logs = fileLogs
			resp.Diagnostics = append(resp.Diagnostics, fmt.Sprintf("Lokale Log-Datei(en) gelesen (%s): %d Zeile(n).", strings.Join(logFiles, ", "), len(fileLogs)))
		} else if daemonOK {
			resp.LogSource = "daemon"
			resp.Logs = []devstack.LogLine{}
			resp.Diagnostics = append(resp.Diagnostics, fmt.Sprintf("Zenit-Ops-Daemon (%s) erreichbar, aber noch keine Log-Zeilen für Service %q vorhanden.", daemonBase, targetLogServiceID))
		} else {
			resp.LogSource = "probe_only"
			resp.Diagnostics = append(resp.Diagnostics, "Kein laufender Zenit-Ops-Daemon und keine passenden lokalen .log-Dateien gefunden — Bericht basiert auf Live-Port-/Health-Diagnose.")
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
		return toolError("Geschützter Pfad darf nicht geprüft werden.")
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
		return toolError("Geschützter Pfad darf nicht verändert werden.")
	}

	name := strings.TrimSpace(args.Name)
	if name == "" {
		return toolError("Parameter 'name' ist erforderlich.")
	}
	if isProtectedPath(name) || isProtectedPath(args.Branch) {
		return toolError("Geschützter Pfad ist als Worktree- oder Branch-Name nicht erlaubt.")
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
		return toolError("Geschützter Pfad darf nicht geprüft werden.")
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

func normalizeHealthHost(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	h = strings.TrimRight(h, ".")
	return h
}

func isBlockedHealthMetadataAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	a := addr.Unmap()
	if a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() {
		return true
	}
	for _, pfx := range serviceHealthMetadataPrefixes {
		if pfx.Contains(a) {
			return true
		}
	}
	return false
}

func isBlockedHealthMetadataHost(host string) bool {
	h := normalizeHealthHost(host)
	switch h {
	case "metadata.google.internal", "metadata.goog", "metadata.internal", "instance-data", "169.254.169.254", "100.100.100.200", "fd00:ec2::254":
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		return isBlockedHealthMetadataAddr(addr)
	}
	return false
}

func isStrictLoopbackHost(host string) bool {
	h := normalizeHealthHost(host)
	switch h {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		return addr.Unmap().IsLoopback()
	}
	return false
}

func (s *Server) validateServiceHealthURL(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	parsedURL, err := url.Parse(trimmed)
	if err != nil || parsedURL == nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || parsedURL.Host == "" {
		return nil, fmt.Errorf("%q (erwartet http:// oder https://)", rawURL)
	}
	host := normalizeHealthHost(parsedURL.Hostname())
	if host == "" {
		return nil, fmt.Errorf("%q: Host fehlt", rawURL)
	}
	if isBlockedHealthMetadataHost(host) {
		return nil, fmt.Errorf("Host %q durch Cloud-Metadata-/Link-Local-SSRF-Schutz blockiert", host)
	}
	if err := s.checkSelfSSRF(trimmed); err != nil {
		return nil, err
	}
	if !isStrictLoopbackHost(host) {
		return nil, fmt.Errorf("Host %q durch Loopback-SSRF-Schutz blockiert (nur localhost, 127.0.0.1 oder ::1 erlaubt)", host)
	}
	return parsedURL, nil
}

func (s *Server) probeHTTPHealthDetailed(ctx context.Context, rawURL string) (ok bool, statusCode int, latencyMs int64, errMsg string) {
	if _, err := s.validateServiceHealthURL(rawURL); err != nil {
		return false, 0, 0, err.Error()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false, 0, 0, err.Error()
	}

	dialer := &net.Dialer{Timeout: 2 * time.Second}
	client := &http.Client{
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(dialCtx context.Context, network, addr string) (net.Conn, error) {
				host, port, splitErr := net.SplitHostPort(addr)
				if splitErr != nil {
					return nil, splitErr
				}
				normHost := normalizeHealthHost(host)
				if isBlockedHealthMetadataHost(normHost) {
					return nil, fmt.Errorf("Host %q durch Cloud-Metadata-SSRF-Schutz blockiert", normHost)
				}
				ips, lookupErr := net.DefaultResolver.LookupIPAddr(dialCtx, normHost)
				if lookupErr != nil {
					return nil, lookupErr
				}
				if len(ips) == 0 {
					return nil, fmt.Errorf("keine IP-Adresse für %q gefunden", normHost)
				}
				var lastErr error
				for _, ipAddr := range ips {
					parsedIP, ok := netip.AddrFromSlice(ipAddr.IP)
					if !ok {
						continue
					}
					unmapped := parsedIP.Unmap()
					if isBlockedHealthMetadataAddr(unmapped) {
						return nil, fmt.Errorf("aufgelöste IP %s für %q durch Cloud-Metadata-SSRF-Schutz blockiert", unmapped.String(), normHost)
					}
					if !unmapped.IsLoopback() {
						return nil, fmt.Errorf("aufgelöste IP %s für %q durch Loopback-SSRF-Schutz blockiert", unmapped.String(), normHost)
					}
					if selfErr := s.checkSelfSSRF("http://" + net.JoinHostPort(unmapped.String(), port)); selfErr != nil {
						return nil, selfErr
					}
					conn, dialErr := dialer.DialContext(dialCtx, network, net.JoinHostPort(unmapped.String(), port))
					if dialErr == nil {
						return conn, nil
					}
					lastErr = dialErr
				}
				if lastErr != nil {
					return nil, lastErr
				}
				return nil, fmt.Errorf("Verbindung zu %q fehlgeschlagen", addr)
			},
		},
		CheckRedirect: func(nextReq *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("zu viele HTTP-Redirects (max. 5)")
			}
			if _, vErr := s.validateServiceHealthURL(nextReq.URL.String()); vErr != nil {
				return fmt.Errorf("Redirect blockiert: %v", vErr)
			}
			return nil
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

func (s *Server) fetchDaemonServiceLogs(ctx context.Context, serviceID string, limit int) ([]devstack.LogLine, string, bool) {
	if strings.TrimSpace(serviceID) == "" || strings.TrimSpace(s.workspaceID) == "" {
		return nil, "", false
	}
	probeCtx, cancel := context.WithTimeout(ensureContext(ctx), 800*time.Millisecond)
	defer cancel()
	baseURL := s.resolveDaemonBaseURL(probeCtx)
	if baseURL == "" {
		return nil, "", false
	}

	endpoint := fmt.Sprintf("%s/api/workspaces/%s/services/%s/logs?limit=%d",
		baseURL,
		url.PathEscape(s.workspaceID),
		url.PathEscape(serviceID),
		limit,
	)
	reqCtx, reqCancel := context.WithTimeout(ensureContext(ctx), 2*time.Second)
	defer reqCancel()
	body, status, err := s.callDaemonJSON(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil || status < 200 || status >= 300 {
		return nil, baseURL, false
	}

	var payload struct {
		ServiceID string             `json:"serviceId"`
		Lines     []devstack.LogLine `json:"lines"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, baseURL, false
	}
	if payload.Lines == nil {
		payload.Lines = []devstack.LogLine{}
	}
	return payload.Lines, baseURL, true
}

func (s *Server) readWorkspaceServiceLogFiles(matched *devstack.ServiceSpec, serviceID string, limit int) ([]devstack.LogLine, []string) {
	if strings.TrimSpace(s.workspacePath) == "" || isProtectedPath(s.workspacePath) {
		return nil, nil
	}
	_, resolvedWS, err := canonicalizePathForContainment(s.workspacePath, "")
	if err != nil || isProtectedPath(resolvedWS) {
		return nil, nil
	}

	searchDirs := []string{
		filepath.Join(s.workspacePath, "logs"),
		filepath.Join(s.workspacePath, ".agent", "logs"),
		filepath.Join(s.workspacePath, "tmp"),
		s.workspacePath,
	}
	if matched != nil && strings.TrimSpace(matched.WorkingDir) != "" {
		if _, resolvedWD, wdErr := canonicalizePathForContainment(matched.WorkingDir, s.workspacePath); wdErr == nil &&
			!isProtectedPath(resolvedWD) && isPathWithinAnyRoot(resolvedWD, []string{resolvedWS}) {
			searchDirs = append(searchDirs, filepath.Join(resolvedWD, "logs"), resolvedWD)
		}
	}

	type logFileCandidate struct {
		absPath  string
		relPath  string
		modTime  time.Time
		score    int
	}

	needleID := strings.ToLower(strings.TrimSpace(serviceID))
	needleName := ""
	if matched != nil {
		needleName = strings.ToLower(strings.TrimSpace(matched.Name))
	}

	seen := make(map[string]bool)
	candidates := make([]logFileCandidate, 0, 8)
	for _, dir := range searchDirs {
		entries, readErr := os.ReadDir(dir)
		if readErr != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			lower := strings.ToLower(name)
			if !strings.HasSuffix(lower, ".log") {
				continue
			}
			full := filepath.Join(dir, name)
			if isProtectedPath(full) {
				continue
			}
			resolved, evalErr := filepath.EvalSymlinks(full)
			if evalErr != nil || isProtectedPath(resolved) || !isPathWithinAnyRoot(resolved, []string{resolvedWS}) {
				continue
			}
			if seen[resolved] {
				continue
			}
			seen[resolved] = true

			info, statErr := os.Stat(resolved)
			if statErr != nil || info.IsDir() || info.Size() == 0 {
				continue
			}

			score := 1
			if needleID != "" && strings.Contains(lower, needleID) {
				score += 10
			}
			if needleName != "" && strings.Contains(lower, needleName) {
				score += 8
			}
			// If a specific service was requested, require filename match unless only generic app/service logs exist in logs/
			if needleID != "" && score == 1 {
				baseDirName := strings.ToLower(filepath.Base(dir))
				if baseDirName != "logs" {
					continue
				}
			}

			rel, relErr := filepath.Rel(resolvedWS, resolved)
			if relErr != nil {
				rel = name
			}
			candidates = append(candidates, logFileCandidate{
				absPath: resolved,
				relPath: filepath.ToSlash(rel),
				modTime: info.ModTime(),
				score:   score,
			})
		}
	}

	if len(candidates) == 0 {
		return nil, nil
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		if !candidates[i].modTime.Equal(candidates[j].modTime) {
			return candidates[i].modTime.After(candidates[j].modTime)
		}
		return candidates[i].relPath < candidates[j].relPath
	})

	// If we have explicit name/ID matches, only read those; otherwise read up to 2 most recent log files.
	if candidates[0].score > 1 {
		filtered := candidates[:0]
		for _, c := range candidates {
			if c.score > 1 {
				filtered = append(filtered, c)
			}
		}
		candidates = filtered
	}
	if len(candidates) > 2 {
		candidates = candidates[:2]
	}

	lines := make([]devstack.LogLine, 0, min(limit, 64))
	usedFiles := make([]string, 0, len(candidates))
	perFileLimit := limit
	if len(candidates) > 1 {
		perFileLimit = max(1, limit/len(candidates))
	}

	for _, c := range candidates {
		tailLines := readTailLogLines(c.absPath, perFileLimit, maxServiceLogFileBytes)
		if len(tailLines) == 0 {
			continue
		}
		usedFiles = append(usedFiles, c.relPath)
		for _, text := range tailLines {
			lines = append(lines, devstack.LogLine{
				Timestamp: c.modTime.UTC(),
				Stream:    "file:" + c.relPath,
				Level:     inferServiceLogLevel(text),
				Text:      text,
			})
		}
	}

	if len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	return lines, usedFiles
}

func readTailLogLines(filePath string, maxLines int, maxBytes int64) []string {
	f, err := os.Open(filePath)
	if err != nil {
		return nil
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.Size() <= 0 {
		return nil
	}
	size := info.Size()
	offset := int64(0)
	if size > maxBytes {
		offset = size - maxBytes
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes))
	if err != nil {
		return nil
	}

	content := string(raw)
	if offset > 0 {
		if idx := strings.IndexByte(content, '\n'); idx >= 0 {
			content = content[idx+1:]
		}
	}
	rawLines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		trimmed := strings.TrimRight(line, " \t\r")
		if strings.TrimSpace(trimmed) == "" {
			continue
		}
		out = append(out, trimmed)
	}
	if maxLines > 0 && len(out) > maxLines {
		out = out[len(out)-maxLines:]
	}
	return out
}

func inferServiceLogLevel(line string) string {
	lower := strings.ToLower(line)
	switch {
	case strings.Contains(lower, "panic") || strings.Contains(lower, "fatal") || strings.Contains(lower, "error") || strings.Contains(lower, "exception"):
		return "error"
	case strings.Contains(lower, "warn"):
		return "warn"
	default:
		return "info"
	}
}
