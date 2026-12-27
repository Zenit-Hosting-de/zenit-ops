package devstack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
)

const (
	maxLogLines               = 500
	defaultHealthProbe        = 600 * time.Millisecond
	defaultPortProbe          = 200 * time.Millisecond
	stopGraceTimeout          = 2 * time.Second
	stopKillWaitTimeout       = 2 * time.Second
	defaultMaxRestarts        = 5
	defaultRestartBaseDelay   = 1 * time.Second
	defaultRestartMaxDelay    = 30 * time.Second
	defaultRestartResetWindow = 60 * time.Second
	defaultDepReadyTimeout    = 2 * time.Second
)

type serviceKey struct {
	wsID      string
	serviceID string
}

type managedService struct {
	spec          ServiceSpec
	ws            config.Workspace
	status        string
	cmd           *exec.Cmd
	pid           int
	startedAt     *time.Time
	stoppedAt     *time.Time
	exitCode      int
	lastError     string
	restartCount  int
	gen           uint64
	stopping      bool
	restartCancel context.CancelFunc
	done          chan struct{}
	stdoutPipe    io.ReadCloser
	stderrPipe    io.ReadCloser
	logs          []LogLine
	errorCount    int
	warnCount     int
}

// Manager manages auto-discovered and custom local dev services per workspace,
// including process lifecycle, log ring buffers, health/port probing, and persistence.
type Manager struct {
	mu       sync.RWMutex
	dataDir  string
	eventBus *bus.Bus
	services map[serviceKey]*managedService
	custom   map[string][]ServiceSpec
	loaded   map[string]bool

	// Optional overrides for deterministic testing.
	restartBaseDelay   time.Duration
	restartMaxDelay    time.Duration
	restartResetWindow time.Duration
	depReadyTimeout    time.Duration
}

// NewManager creates a new devstack service Manager persisting custom service configs
// under <dataDir>/devstack/<wsID>.json and publishing lifecycle/error events to eventBus.
func NewManager(dataDir string, eventBus *bus.Bus) *Manager {
	return &Manager{
		dataDir:  strings.TrimSpace(dataDir),
		eventBus: eventBus,
		services: make(map[serviceKey]*managedService),
		custom:   make(map[string][]ServiceSpec),
		loaded:   make(map[string]bool),
	}
}

// Snapshot merges auto-discovered and custom services for ws, evaluates live runtime status,
// TCP port availability/conflicts, and HTTP health probes (600ms timeout) without holding locks.
func (m *Manager) Snapshot(ws config.Workspace) WorkspaceServicesSnapshot {
	specs := m.mergedSpecs(ws)
	runtimes := make([]ServiceRuntime, len(specs))

	m.mu.RLock()
	for i, spec := range specs {
		svc := m.services[serviceKey{wsID: ws.ID, serviceID: spec.ID}]
		runtimes[i] = buildRuntimeLocked(spec, svc)
	}
	m.mu.RUnlock()

	// Run port and health probes concurrently without holding m.mu.
	var wg sync.WaitGroup
	for i := range runtimes {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			rt := &runtimes[idx]
			isActive := isActiveStatus(rt.Status)

			if rt.Spec.Port > 0 {
				rt.PortInUse = ProbePort(rt.Spec.Port, defaultPortProbe)
				rt.PortConflict = !isActive && rt.PortInUse
			}

			if isActive && strings.TrimSpace(rt.Spec.HealthURL) != "" {
				ctx, cancel := context.WithTimeout(context.Background(), defaultHealthProbe)
				ok, latencyMs := ProbeHealthURL(ctx, rt.Spec.HealthURL)
				cancel()
				rt.HealthOK = ok
				rt.HealthLatency = latencyMs
				if ok {
					rt.Status = "healthy"
				}
			}
		}(i)
	}
	wg.Wait()

	ports := make([]PortInfo, 0, len(runtimes))
	runningCount := 0
	healthyCount := 0
	errorCount := 0

	for _, rt := range runtimes {
		isActive := isActiveStatus(rt.Status)
		if isActive {
			runningCount++
		}
		if rt.HealthOK || rt.Status == "healthy" {
			healthyCount++
		}
		errorCount += rt.ErrorCount

		if rt.Spec.Port > 0 {
			ports = append(ports, PortInfo{
				Port:        rt.Spec.Port,
				ServiceID:   rt.Spec.ID,
				ServiceName: rt.Spec.Name,
				InUse:       rt.PortInUse,
				Managed:     isActive,
			})
		}
	}

	sort.Slice(ports, func(i, j int) bool {
		if ports[i].Port != ports[j].Port {
			return ports[i].Port < ports[j].Port
		}
		return ports[i].ServiceID < ports[j].ServiceID
	})

	return WorkspaceServicesSnapshot{
		WorkspaceID:  ws.ID,
		Services:     runtimes,
		Ports:        ports,
		RunningCount: runningCount,
		HealthyCount: healthyCount,
		ErrorCount:   errorCount,
	}
}

// SaveCustomService validates and persists a custom service for ws, returning its runtime state.
func (m *Manager) SaveCustomService(ws config.Workspace, req CreateServiceRequest) (ServiceRuntime, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return ServiceRuntime{}, errors.New("service name is required")
	}
	command := strings.TrimSpace(req.Command)
	if command == "" {
		return ServiceRuntime{}, errors.New("service command is required")
	}
	if req.Port < 0 || req.Port > 65535 {
		return ServiceRuntime{}, fmt.Errorf("invalid port %d", req.Port)
	}
	restartPolicy, err := normalizeRestartPolicy(req.RestartPolicy)
	if err != nil {
		return ServiceRuntime{}, err
	}
	if req.MaxRestarts < 0 {
		return ServiceRuntime{}, fmt.Errorf("invalid maxRestarts %d", req.MaxRestarts)
	}

	healthURL := strings.TrimSpace(req.HealthURL)
	if healthURL != "" {
		if _, err := netguard.ValidateOutboundURL(healthURL, healthURLPolicy); err != nil {
			return ServiceRuntime{}, fmt.Errorf("invalid healthUrl: %w", err)
		}
	}

	category := strings.TrimSpace(req.Category)
	if category == "" {
		category = "custom"
	}

	if wsPath := strings.TrimSpace(ws.Path); wsPath != "" && isProtectedDirPath(wsPath) {
		return ServiceRuntime{}, config.ErrProtectedPath
	}

	workingDir := strings.TrimSpace(req.WorkingDir)
	if workingDir == "" {
		workingDir = ws.Path
	} else if !filepath.IsAbs(workingDir) && strings.TrimSpace(ws.Path) != "" {
		workingDir = filepath.Join(ws.Path, workingDir)
	}
	workingDir = cleanAbsPath(workingDir)
	if workingDir != "" && isProtectedDirPath(workingDir) {
		return ServiceRuntime{}, config.ErrProtectedPath
	}

	m.mu.Lock()
	existing := m.ensureCustomLoadedLocked(ws.ID)

	serviceID := strings.TrimSpace(req.ID)
	if serviceID == "" {
		baseID := buildServiceID("custom", name)
		serviceID = baseID
		taken := make(map[string]bool, len(existing))
		for _, item := range existing {
			taken[item.ID] = true
		}
		if taken[serviceID] {
			for n := 2; ; n++ {
				cand := fmt.Sprintf("%s-%d", baseID, n)
				if !taken[cand] {
					serviceID = cand
					break
				}
			}
		}
	}

	spec := ServiceSpec{
		ID:             serviceID,
		WorkspaceID:    ws.ID,
		Name:           name,
		Category:       category,
		Command:        command,
		WorkingDir:     workingDir,
		Port:           req.Port,
		HealthURL:      healthURL,
		Env:            cloneEnvMap(req.Env),
		RestartPolicy:  restartPolicy,
		MaxRestarts:    req.MaxRestarts,
		DependsOn:      cleanStringSlice(req.DependsOn),
		Disabled:       req.Disabled,
		AutoDiscovered: false,
		Evidence:       "custom",
	}

	updated := make([]ServiceSpec, 0, len(existing)+1)
	replaced := false
	for _, item := range existing {
		if item.ID == spec.ID {
			updated = append(updated, spec)
			replaced = true
		} else {
			updated = append(updated, item)
		}
	}
	if !replaced {
		updated = append(updated, spec)
	}

	if err := m.persistCustomLocked(ws.ID, updated); err != nil {
		m.mu.Unlock()
		return ServiceRuntime{}, err
	}
	m.custom[ws.ID] = updated
	m.loaded[ws.ID] = true

	key := serviceKey{wsID: ws.ID, serviceID: spec.ID}
	if svc, ok := m.services[key]; ok {
		svc.spec = cloneServiceSpec(spec)
	}
	rt := buildRuntimeLocked(spec, m.services[key])
	m.mu.Unlock()

	return rt, nil
}

// DeleteCustomService stops the service if running and deletes it from workspace custom services.
func (m *Manager) DeleteCustomService(ws config.Workspace, serviceID string) error {
	serviceID = strings.TrimSpace(serviceID)
	if serviceID == "" {
		return errors.New("service id is required")
	}

	m.mu.Lock()
	existing := m.ensureCustomLoadedLocked(ws.ID)
	found := false
	for _, item := range existing {
		if item.ID == serviceID {
			found = true
			break
		}
	}
	m.mu.Unlock()

	if !found {
		return fmt.Errorf("custom service %q not found", serviceID)
	}

	// Stop the service outside the lock if running.
	_, _ = m.Stop(ws.ID, serviceID)

	m.mu.Lock()
	defer m.mu.Unlock()

	existing = m.ensureCustomLoadedLocked(ws.ID)
	updated := make([]ServiceSpec, 0, len(existing))
	removed := false
	for _, item := range existing {
		if item.ID == serviceID {
			removed = true
			continue
		}
		updated = append(updated, item)
	}
	if !removed {
		return fmt.Errorf("custom service %q not found", serviceID)
	}

	if err := m.persistCustomLocked(ws.ID, updated); err != nil {
		return err
	}
	m.custom[ws.ID] = updated
	m.loaded[ws.ID] = true
	key := serviceKey{wsID: ws.ID, serviceID: serviceID}
	if svc := m.services[key]; svc != nil && !isActiveStatus(svc.status) && svc.cmd == nil && svc.restartCancel == nil {
		delete(m.services, key)
	}
	return nil
}

// Logs returns up to limit most recent log lines for the specified service (never nil).
func (m *Manager) Logs(wsID, serviceID string, limit int) []LogLine {
	m.mu.RLock()
	svc := m.services[serviceKey{wsID: wsID, serviceID: serviceID}]
	if svc == nil || len(svc.logs) == 0 {
		m.mu.RUnlock()
		return []LogLine{}
	}
	total := len(svc.logs)
	start := 0
	if limit > 0 && limit < total {
		start = total - limit
	}
	out := make([]LogLine, total-start)
	copy(out, svc.logs[start:])
	m.mu.RUnlock()
	return out
}

// RecentErrorLogs returns up to limit recent log lines prioritizing errors, warnings, and the
// latest tail lines in chronological order for AI debugging context (never nil).
func (m *Manager) RecentErrorLogs(wsID, serviceID string, limit int) []LogLine {
	if limit <= 0 {
		limit = 50
	}

	m.mu.RLock()
	svc := m.services[serviceKey{wsID: wsID, serviceID: serviceID}]
	if svc == nil || len(svc.logs) == 0 {
		m.mu.RUnlock()
		return []LogLine{}
	}
	all := make([]LogLine, len(svc.logs))
	copy(all, svc.logs)
	m.mu.RUnlock()

	if len(all) <= limit {
		return all
	}

	selected := make(map[int]bool, limit)

	// 1. Always preserve the latest tail slice for current state context.
	tailQuota := limit / 3
	if tailQuota < 1 {
		tailQuota = 1
	}
	for i := len(all) - 1; i >= 0 && len(selected) < tailQuota; i-- {
		selected[i] = true
	}

	// 2. Prioritize the most recent error lines.
	for i := len(all) - 1; i >= 0 && len(selected) < limit; i-- {
		if !selected[i] && all[i].Level == "error" {
			selected[i] = true
		}
	}

	// 3. Fill remaining capacity with recent warning lines.
	for i := len(all) - 1; i >= 0 && len(selected) < limit; i-- {
		if !selected[i] && all[i].Level == "warn" {
			selected[i] = true
		}
	}

	// 4. Fill any remaining slots with the newest remaining lines.
	for i := len(all) - 1; i >= 0 && len(selected) < limit; i-- {
		if !selected[i] {
			selected[i] = true
		}
	}

	indices := make([]int, 0, len(selected))
	for idx := range selected {
		indices = append(indices, idx)
	}
	sort.Ints(indices)

	out := make([]LogLine, 0, len(indices))
	for _, idx := range indices {
		out = append(out, all[idx])
	}
	return out
}

func (m *Manager) mergedSpecs(ws config.Workspace) []ServiceSpec {
	discovered := DiscoverServices(ws)

	m.mu.Lock()
	custom := append([]ServiceSpec(nil), m.ensureCustomLoadedLocked(ws.ID)...)
	m.mu.Unlock()

	customByID := make(map[string]ServiceSpec, len(custom))
	for _, c := range custom {
		c.WorkspaceID = ws.ID
		c.AutoDiscovered = false
		customByID[c.ID] = c
	}

	merged := make([]ServiceSpec, 0, len(discovered)+len(custom))
	seen := make(map[string]bool, len(discovered)+len(custom))

	for _, d := range discovered {
		if override, ok := customByID[d.ID]; ok {
			merged = append(merged, cloneServiceSpec(override))
		} else {
			merged = append(merged, cloneServiceSpec(d))
		}
		seen[d.ID] = true
	}

	remainingCustom := make([]ServiceSpec, 0, len(custom))
	for _, c := range custom {
		if !seen[c.ID] {
			c.WorkspaceID = ws.ID
			c.AutoDiscovered = false
			remainingCustom = append(remainingCustom, cloneServiceSpec(c))
			seen[c.ID] = true
		}
	}
	sort.Slice(remainingCustom, func(i, j int) bool {
		if remainingCustom[i].Name != remainingCustom[j].Name {
			return remainingCustom[i].Name < remainingCustom[j].Name
		}
		return remainingCustom[i].ID < remainingCustom[j].ID
	})

	merged = append(merged, remainingCustom...)
	return merged
}

func (m *Manager) findSpec(ws config.Workspace, serviceID string) (ServiceSpec, bool) {
	for _, spec := range m.mergedSpecs(ws) {
		if spec.ID == serviceID {
			return spec, true
		}
	}
	return ServiceSpec{}, false
}

func (m *Manager) customFilePath(wsID string) string {
	return filepath.Join(m.dataDir, "devstack", sanitizeWorkspaceID(wsID)+".json")
}

func (m *Manager) ensureCustomLoadedLocked(wsID string) []ServiceSpec {
	if m.loaded[wsID] {
		return m.custom[wsID]
	}
	m.loaded[wsID] = true

	if m.dataDir == "" {
		m.custom[wsID] = []ServiceSpec{}
		return m.custom[wsID]
	}

	raw, err := os.ReadFile(m.customFilePath(wsID))
	if err != nil {
		m.custom[wsID] = []ServiceSpec{}
		return m.custom[wsID]
	}

	var specs []ServiceSpec
	if err := json.Unmarshal(raw, &specs); err != nil {
		m.custom[wsID] = []ServiceSpec{}
		return m.custom[wsID]
	}
	if specs == nil {
		specs = []ServiceSpec{}
	}
	for i := range specs {
		specs[i].WorkspaceID = wsID
		specs[i].AutoDiscovered = false
	}
	m.custom[wsID] = specs
	return m.custom[wsID]
}

func (m *Manager) persistCustomLocked(wsID string, specs []ServiceSpec) error {
	if m.dataDir == "" {
		return nil
	}
	if specs == nil {
		specs = []ServiceSpec{}
	}
	raw, err := json.MarshalIndent(specs, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal custom services: %w", err)
	}

	target := m.customFilePath(wsID)
	if err := fsutil.WriteFileAtomicWithDir(target, raw, 0o700, 0o600); err != nil {
		return fmt.Errorf("write custom services file: %w", err)
	}
	return nil
}

func (m *Manager) publishEvent(wsID string, evType bus.EventType, agentName, message string, data map[string]any) {
	if m.eventBus == nil {
		return
	}
	m.eventBus.Publish(bus.Event{
		WorkspaceID: wsID,
		Provider:    "devstack",
		AgentName:   agentName,
		Type:        evType,
		Message:     truncateText(message, 240),
		Data:        data,
	})
}

func buildRuntimeLocked(spec ServiceSpec, svc *managedService) ServiceRuntime {
	rt := ServiceRuntime{
		Spec:   redactServiceSpec(spec),
		Status: "stopped",
	}
	if svc == nil {
		return rt
	}
	if svc.status != "" {
		rt.Status = svc.status
	}
	rt.PID = svc.pid
	if svc.startedAt != nil {
		t := *svc.startedAt
		rt.StartedAt = &t
	}
	if svc.stoppedAt != nil {
		t := *svc.stoppedAt
		rt.StoppedAt = &t
	}
	rt.ExitCode = svc.exitCode
	rt.LastError = svc.lastError
	rt.RestartCount = svc.restartCount
	rt.ErrorCount = svc.errorCount
	rt.WarnCount = svc.warnCount
	rt.LogCount = len(svc.logs)
	return rt
}

func appendLogLocked(svc *managedService, line LogLine) {
	if line.Level == "error" {
		svc.errorCount++
	} else if line.Level == "warn" {
		svc.warnCount++
	}
	svc.logs = append(svc.logs, line)
	if len(svc.logs) > maxLogLines {
		excess := len(svc.logs) - maxLogLines
		if cap(svc.logs) > maxLogLines*2 {
			trimmed := make([]LogLine, maxLogLines)
			copy(trimmed, svc.logs[excess:])
			svc.logs = trimmed
		} else {
			svc.logs = svc.logs[excess:]
		}
	}
}

var (
	reANSIEscape      = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)
	reBenignLogPhrase = regexp.MustCompile(`(?i)\b(?:0|zero|no)\s+(?:errors?|err|failures?|failed|warnings?|warns?|error\(s\)|warning\(s\))|\bwithout\s+(?:any\s+)?(?:errors?|warnings?)\b|\berr(?:or)?s?\s*[:=]\s*(?:nil|<nil>|null|none|false|0)\b|\bwarnings?\s*[:=]\s*0\b`)
	reCodeFileOrPath  = regexp.MustCompile(`(?i)[a-z0-9_./\\-]+\.(?:go|ts|tsx|js|jsx|mjs|cjs|py|rs|java|kt|rb|php|cs|c|cc|cpp|h|hpp|css|scss|less|html|htm|json|ya?ml|toml|md|txt|sql|sh|xml|proto)\b|/[a-z0-9_./-]+`)
	reErrorLogToken   = regexp.MustCompile(`(?i)(?:\berr!|\berr_[a-z0-9_]+\b|\b(?:econnrefused|eaddrinuse|etimedout)\b|\b(?:error|errors|panic|fatal|exception|failed|failure)\b|\b[a-z]+(?:error|exception)\b)`)
	reWarnLogToken    = regexp.MustCompile(`(?i)(?:\b(?:warn|warning|warnings)\b|\b[a-z]+warning\b)`)
)

func classifyLogLevel(text string) string {
	clean := reANSIEscape.ReplaceAllString(text, "")
	clean = reBenignLogPhrase.ReplaceAllString(clean, " ")
	clean = reCodeFileOrPath.ReplaceAllString(clean, " ")

	switch {
	case reErrorLogToken.MatchString(clean):
		return "error"
	case reWarnLogToken.MatchString(clean):
		return "warn"
	default:
		return "info"
	}
}

func isActiveStatus(status string) bool {
	return status == "running" || status == "starting" || status == "healthy"
}
