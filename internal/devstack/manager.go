package devstack

import (
	"bufio"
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
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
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

	category := strings.TrimSpace(req.Category)
	if category == "" {
		category = "custom"
	}

	workingDir := strings.TrimSpace(req.WorkingDir)
	if workingDir == "" {
		workingDir = ws.Path
	} else if !filepath.IsAbs(workingDir) && strings.TrimSpace(ws.Path) != "" {
		workingDir = filepath.Join(ws.Path, workingDir)
	}
	workingDir = cleanAbsPath(workingDir)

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
		HealthURL:      strings.TrimSpace(req.HealthURL),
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
	delete(m.services, serviceKey{wsID: ws.ID, serviceID: serviceID})
	return nil
}

// Start launches the specified service inside its working directory with process-group isolation
// and begins streaming stdout/stderr into its ring buffer.
func (m *Manager) Start(ws config.Workspace, serviceID string) (ServiceRuntime, error) {
	spec, ok := m.findSpec(ws, serviceID)
	if !ok {
		return ServiceRuntime{}, fmt.Errorf("service %q not found in workspace %q", serviceID, ws.ID)
	}

	key := serviceKey{wsID: ws.ID, serviceID: spec.ID}

	m.mu.Lock()
	svc := m.services[key]
	if svc != nil && svc.cmd != nil && isActiveStatus(svc.status) {
		rt := buildRuntimeLocked(spec, svc)
		m.mu.Unlock()
		return rt, nil
	}
	if svc == nil {
		svc = &managedService{}
		m.services[key] = svc
	}
	if svc.restartCancel != nil {
		svc.restartCancel()
		svc.restartCancel = nil
	}
	svc.restartCount = 0

	rt, cmd, stdoutPipe, stderrPipe, done, gen, err := m.launchProcessLocked(ws, spec, svc, true)
	m.mu.Unlock()
	if err != nil {
		return ServiceRuntime{}, err
	}

	m.publishEvent(ws.ID, bus.EventTask, spec.Name,
		fmt.Sprintf("Started service %s (pid %d)", spec.Name, rt.PID),
		map[string]any{
			"serviceId": spec.ID,
			"pid":       rt.PID,
			"status":    rt.Status,
			"port":      spec.Port,
		})

	go m.monitorProcess(ws, spec, svc, cmd, stdoutPipe, stderrPipe, done, gen)

	return rt, nil
}

func (m *Manager) launchProcessLocked(
	ws config.Workspace,
	spec ServiceSpec,
	svc *managedService,
	resetLogs bool,
) (ServiceRuntime, *exec.Cmd, io.ReadCloser, io.ReadCloser, chan struct{}, uint64, error) {
	workDir := strings.TrimSpace(spec.WorkingDir)
	if workDir == "" {
		workDir = strings.TrimSpace(ws.Path)
	}
	if workDir != "" {
		workDir = cleanAbsPath(workDir)
		if !dirExists(workDir) {
			return ServiceRuntime{}, nil, nil, nil, nil, 0, fmt.Errorf("working directory %q does not exist", workDir)
		}
	}

	cmd := shellCommand(spec.Command)
	if workDir != "" {
		cmd.Dir = workDir
	}
	cmd.Env = buildCommandEnv(workDir, ws.Path, spec.Env)
	configureProcGroup(cmd)

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return ServiceRuntime{}, nil, nil, nil, nil, 0, fmt.Errorf("stdout pipe: %w", err)
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return ServiceRuntime{}, nil, nil, nil, nil, 0, fmt.Errorf("stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return ServiceRuntime{}, nil, nil, nil, nil, 0, fmt.Errorf("start service %q: %w", spec.Name, err)
	}

	now := time.Now().UTC()
	done := make(chan struct{})
	svc.gen++
	gen := svc.gen
	svc.spec = cloneServiceSpec(spec)
	svc.ws = ws
	svc.status = "running"
	svc.cmd = cmd
	svc.pid = cmd.Process.Pid
	svc.startedAt = &now
	svc.stoppedAt = nil
	svc.exitCode = 0
	svc.lastError = ""
	svc.stopping = false
	svc.done = done
	if resetLogs {
		svc.logs = make([]LogLine, 0, 64)
		svc.errorCount = 0
		svc.warnCount = 0
	}
	startMsg := fmt.Sprintf("Started %s (pid %d): %s", spec.Name, svc.pid, spec.Command)
	if !resetLogs && svc.restartCount > 0 {
		startMsg = fmt.Sprintf("Restarted %s (pid %d, attempt %d): %s", spec.Name, svc.pid, svc.restartCount, spec.Command)
	}
	appendLogLocked(svc, LogLine{
		Timestamp: now,
		Stream:    "system",
		Text:      startMsg,
		Level:     "info",
	})

	return buildRuntimeLocked(spec, svc), cmd, stdoutPipe, stderrPipe, done, gen, nil
}

func (m *Manager) monitorProcess(
	ws config.Workspace,
	spec ServiceSpec,
	svc *managedService,
	cmd *exec.Cmd,
	stdoutPipe io.ReadCloser,
	stderrPipe io.ReadCloser,
	done chan struct{},
	gen uint64,
) {
	defer close(done)

	wsID := ws.ID

	var readWG sync.WaitGroup
	readWG.Add(2)
	go func() {
		defer readWG.Done()
		m.streamPipe(wsID, spec, svc, cmd, "stdout", stdoutPipe)
	}()
	go func() {
		defer readWG.Done()
		m.streamPipe(wsID, spec, svc, cmd, "stderr", stderrPipe)
	}()

	readWG.Wait()
	waitErr := cmd.Wait()

	exitCode := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}

	now := time.Now().UTC()
	var (
		crashed        bool
		finalState     string
		restartCtx     context.Context
		restartBackoff time.Duration
		restartAttempt int
		restartSpec    ServiceSpec
	)

	m.mu.Lock()
	if svc.cmd == cmd && svc.gen == gen {
		startedAt := svc.startedAt
		wasStopping := svc.stopping
		svc.cmd = nil
		svc.pid = 0
		svc.stoppedAt = &now
		svc.exitCode = exitCode
		restartSpec = cloneServiceSpec(svc.spec)

		if wasStopping {
			svc.status = "stopped"
			svc.stopping = false
			finalState = "stopped"
			appendLogLocked(svc, LogLine{
				Timestamp: now,
				Stream:    "system",
				Text:      fmt.Sprintf("Stopped %s", spec.Name),
				Level:     "info",
			})
		} else {
			if waitErr != nil {
				svc.lastError = waitErr.Error()
				crashed = true
				appendLogLocked(svc, LogLine{
					Timestamp: now,
					Stream:    "system",
					Text:      fmt.Sprintf("Service exited unexpectedly (code %d): %v", exitCode, waitErr),
					Level:     "error",
				})
			} else {
				appendLogLocked(svc, LogLine{
					Timestamp: now,
					Stream:    "system",
					Text:      "Service exited cleanly (code 0)",
					Level:     "info",
				})
			}

			policy := strings.ToLower(strings.TrimSpace(restartSpec.RestartPolicy))
			eligible := policy == "always" || (policy == "on-failure" && waitErr != nil)
			if eligible {
				resetWindow := m.restartResetWindow
				if resetWindow <= 0 {
					resetWindow = defaultRestartResetWindow
				}
				if startedAt != nil && now.Sub(*startedAt) >= resetWindow {
					svc.restartCount = 0
				}
				maxR := restartSpec.MaxRestarts
				if maxR <= 0 {
					maxR = defaultMaxRestarts
				}
				if svc.restartCount < maxR {
					svc.restartCount++
					restartAttempt = svc.restartCount
					restartBackoff = m.computeRestartBackoff(restartAttempt)
					var cancel context.CancelFunc
					restartCtx, cancel = context.WithCancel(context.Background())
					svc.restartCancel = cancel
					svc.status = "starting"
					finalState = "starting"
					appendLogLocked(svc, LogLine{
						Timestamp: now,
						Stream:    "system",
						Text:      fmt.Sprintf("Scheduling restart for %s in %s (attempt %d/%d)", spec.Name, restartBackoff, restartAttempt, maxR),
						Level:     "warn",
					})
				} else {
					if waitErr != nil {
						svc.status = "crashed"
						finalState = "crashed"
					} else {
						svc.status = "stopped"
						finalState = "stopped"
					}
					appendLogLocked(svc, LogLine{
						Timestamp: now,
						Stream:    "system",
						Text:      fmt.Sprintf("Max restarts reached (%d/%d) for %s; not restarting", svc.restartCount, maxR, spec.Name),
						Level:     "error",
					})
				}
			} else if waitErr != nil {
				svc.status = "crashed"
				finalState = "crashed"
			} else {
				svc.status = "stopped"
				finalState = "stopped"
			}
		}
	}
	m.mu.Unlock()

	if crashed {
		m.publishEvent(wsID, bus.EventError, spec.Name,
			fmt.Sprintf("Service %s crashed (exit code %d)", spec.Name, exitCode),
			map[string]any{
				"serviceId":    spec.ID,
				"exitCode":     exitCode,
				"status":       finalState,
				"restartCount": restartAttempt,
			})
	} else if finalState != "" && restartCtx == nil {
		m.publishEvent(wsID, bus.EventTask, spec.Name,
			fmt.Sprintf("Stopped service %s", spec.Name),
			map[string]any{
				"serviceId": spec.ID,
				"exitCode":  exitCode,
				"status":    finalState,
			})
	}

	if restartCtx != nil {
		go m.scheduleRestart(restartCtx, ws, restartSpec, svc, gen, restartBackoff, restartAttempt)
	}
}

func (m *Manager) computeRestartBackoff(attempt int) time.Duration {
	base := m.restartBaseDelay
	if base <= 0 {
		base = defaultRestartBaseDelay
	}
	maxDelay := m.restartMaxDelay
	if maxDelay <= 0 {
		maxDelay = defaultRestartMaxDelay
	}
	if maxDelay < base {
		maxDelay = base
	}
	if attempt <= 1 {
		return base
	}
	delay := base
	for i := 1; i < attempt; i++ {
		if delay >= maxDelay/2 {
			return maxDelay
		}
		delay *= 2
	}
	if delay > maxDelay {
		return maxDelay
	}
	return delay
}

func (m *Manager) scheduleRestart(
	ctx context.Context,
	ws config.Workspace,
	spec ServiceSpec,
	svc *managedService,
	expectedGen uint64,
	delay time.Duration,
	attempt int,
) {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}

	m.mu.Lock()
	if svc.gen != expectedGen || svc.stopping || svc.cmd != nil {
		m.mu.Unlock()
		return
	}
	if svc.restartCancel != nil {
		svc.restartCancel()
		svc.restartCancel = nil
	}
	rt, cmd, stdoutPipe, stderrPipe, done, newGen, err := m.launchProcessLocked(ws, spec, svc, false)
	if err != nil {
		now := time.Now().UTC()
		svc.status = "crashed"
		svc.lastError = err.Error()
		svc.stoppedAt = &now
		appendLogLocked(svc, LogLine{
			Timestamp: now,
			Stream:    "system",
			Text:      fmt.Sprintf("Auto-restart attempt %d failed for %s: %v", attempt, spec.Name, err),
			Level:     "error",
		})
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()

	m.publishEvent(ws.ID, bus.EventTask, spec.Name,
		fmt.Sprintf("Auto-restarted service %s (pid %d, attempt %d)", spec.Name, rt.PID, attempt),
		map[string]any{
			"serviceId":    spec.ID,
			"pid":          rt.PID,
			"status":       rt.Status,
			"port":         spec.Port,
			"restartCount": attempt,
		})

	go m.monitorProcess(ws, spec, svc, cmd, stdoutPipe, stderrPipe, done, newGen)
}

func (m *Manager) streamPipe(wsID string, spec ServiceSpec, svc *managedService, cmd *exec.Cmd, stream string, r io.Reader) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		text := scanner.Text()
		level := classifyLogLevel(text)
		line := LogLine{
			Timestamp: time.Now().UTC(),
			Stream:    stream,
			Text:      text,
			Level:     level,
		}

		m.mu.Lock()
		if svc.cmd == cmd {
			appendLogLocked(svc, line)
		}
		m.mu.Unlock()

		if level == "error" {
			m.publishEvent(wsID, bus.EventError, spec.Name, text, map[string]any{
				"serviceId": spec.ID,
				"stream":    stream,
				"level":     level,
			})
		}
	}
}

// Stop gracefully terminates the process group of a running service and marks it stopped.
func (m *Manager) Stop(wsID, serviceID string) (ServiceRuntime, error) {
	key := serviceKey{wsID: wsID, serviceID: serviceID}

	m.mu.Lock()
	svc := m.services[key]
	if svc == nil {
		m.mu.Unlock()
		return ServiceRuntime{
			Spec: ServiceSpec{
				ID:          serviceID,
				WorkspaceID: wsID,
			},
			Status: "stopped",
		}, nil
	}

	if svc.restartCancel != nil {
		svc.restartCancel()
		svc.restartCancel = nil
	}

	if svc.cmd == nil {
		svc.gen++
		svc.status = "stopped"
		svc.stopping = false
		rt := buildRuntimeLocked(svc.spec, svc)
		m.mu.Unlock()
		return rt, nil
	}

	svc.stopping = true
	cmd := svc.cmd
	done := svc.done
	m.mu.Unlock()

	_ = terminateProcGroup(cmd)

	if done != nil {
		select {
		case <-done:
		case <-time.After(stopGraceTimeout):
			_ = killProcGroup(cmd)
			select {
			case <-done:
			case <-time.After(stopKillWaitTimeout):
			}
		}
	}

	now := time.Now().UTC()
	m.mu.Lock()
	if svc.restartCancel != nil {
		svc.restartCancel()
		svc.restartCancel = nil
	}
	if svc.cmd == cmd {
		svc.cmd = nil
		svc.pid = 0
		svc.stoppedAt = &now
	}
	svc.gen++
	svc.status = "stopped"
	svc.stopping = false
	rt := buildRuntimeLocked(svc.spec, svc)
	m.mu.Unlock()

	return rt, nil
}

// Restart stops a service (if running) and starts it again cleanly.
func (m *Manager) Restart(ws config.Workspace, serviceID string) (ServiceRuntime, error) {
	_, _ = m.Stop(ws.ID, serviceID)
	return m.Start(ws, serviceID)
}

// StartAll starts all enabled discovered and custom services in ws in topological dependency order
// and returns the updated snapshot.
func (m *Manager) StartAll(ws config.Workspace) WorkspaceServicesSnapshot {
	specs := m.mergedSpecs(ws)
	enabled := make([]ServiceSpec, 0, len(specs))
	for _, spec := range specs {
		if spec.Disabled {
			continue
		}
		enabled = append(enabled, spec)
	}

	ordered, hasDependents := topoSortSpecs(enabled)
	readyTimeout := m.depReadyTimeout
	if readyTimeout <= 0 {
		readyTimeout = defaultDepReadyTimeout
	}

	for _, spec := range ordered {
		_, err := m.Start(ws, spec.ID)
		if err == nil && hasDependents[spec.ID] && (strings.TrimSpace(spec.HealthURL) != "" || spec.Port > 0) {
			waitForServiceReady(spec, readyTimeout)
		}
	}
	return m.Snapshot(ws)
}

// topoSortSpecs orders services so dependencies start before dependents using Kahn's algorithm
// with deterministic tie-breaking by original slice order. Cycles are broken deterministically.
func topoSortSpecs(specs []ServiceSpec) ([]ServiceSpec, map[string]bool) {
	n := len(specs)
	if n == 0 {
		return nil, map[string]bool{}
	}

	indexByID := make(map[string]int, n)
	indexByName := make(map[string]int, n)
	for i, s := range specs {
		indexByID[s.ID] = i
		lowerName := strings.ToLower(strings.TrimSpace(s.Name))
		if lowerName != "" {
			if _, exists := indexByName[lowerName]; !exists {
				indexByName[lowerName] = i
			}
		}
	}

	adj := make([][]int, n)
	inDegree := make([]int, n)
	hasDependents := make(map[string]bool)

	for i, s := range specs {
		seenDep := make(map[int]bool)
		for _, dep := range s.DependsOn {
			dep = strings.TrimSpace(dep)
			if dep == "" {
				continue
			}
			depIdx, ok := indexByID[dep]
			if !ok {
				depIdx, ok = indexByName[strings.ToLower(dep)]
			}
			if !ok || depIdx == i || seenDep[depIdx] {
				continue
			}
			seenDep[depIdx] = true
			adj[depIdx] = append(adj[depIdx], i)
			inDegree[i]++
			hasDependents[specs[depIdx].ID] = true
		}
	}

	placed := make([]bool, n)
	ordered := make([]ServiceSpec, 0, n)

	for len(ordered) < n {
		nextIdx := -1
		for i := 0; i < n; i++ {
			if !placed[i] && inDegree[i] == 0 {
				nextIdx = i
				break
			}
		}
		// Break cycle deterministically by picking the first remaining unplaced service.
		if nextIdx == -1 {
			for i := 0; i < n; i++ {
				if !placed[i] {
					nextIdx = i
					break
				}
			}
		}
		placed[nextIdx] = true
		ordered = append(ordered, specs[nextIdx])
		for _, dependentIdx := range adj[nextIdx] {
			if inDegree[dependentIdx] > 0 {
				inDegree[dependentIdx]--
			}
		}
	}

	return ordered, hasDependents
}

func waitForServiceReady(spec ServiceSpec, timeout time.Duration) {
	if timeout <= 0 {
		return
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if healthURL := strings.TrimSpace(spec.HealthURL); healthURL != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
			ok, _ := ProbeHealthURL(ctx, healthURL)
			cancel()
			if ok {
				return
			}
		} else if spec.Port > 0 {
			if ProbePort(spec.Port, 150*time.Millisecond) {
				return
			}
		} else {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// StopAll stops all running services in ws concurrently and returns the updated snapshot.
func (m *Manager) StopAll(ws config.Workspace) WorkspaceServicesSnapshot {
	m.mu.RLock()
	ids := make([]string, 0)
	for key, svc := range m.services {
		if key.wsID == ws.ID && (svc.cmd != nil || svc.restartCancel != nil || isActiveStatus(svc.status)) {
			ids = append(ids, key.serviceID)
		}
	}
	m.mu.RUnlock()

	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(serviceID string) {
			defer wg.Done()
			_, _ = m.Stop(ws.ID, serviceID)
		}(id)
	}
	wg.Wait()

	return m.Snapshot(ws)
}

// StopAllGlobal stops all running managed services across all workspaces on daemon shutdown.
func (m *Manager) StopAllGlobal() {
	m.mu.RLock()
	running := make([]serviceKey, 0)
	for key, svc := range m.services {
		if svc.cmd != nil || svc.restartCancel != nil || isActiveStatus(svc.status) {
			running = append(running, key)
		}
	}
	m.mu.RUnlock()

	var wg sync.WaitGroup
	for _, key := range running {
		wg.Add(1)
		go func(k serviceKey) {
			defer wg.Done()
			_, _ = m.Stop(k.wsID, k.serviceID)
		}(key)
	}
	wg.Wait()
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
	dir := filepath.Join(m.dataDir, "devstack")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create devstack dir: %w", err)
	}
	if specs == nil {
		specs = []ServiceSpec{}
	}
	raw, err := json.MarshalIndent(specs, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal custom services: %w", err)
	}

	target := m.customFilePath(wsID)
	tmpFile, err := os.CreateTemp(dir, ".devstack-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()

	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename custom services file: %w", err)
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
		Spec:   cloneServiceSpec(spec),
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
	reEnvVarKey       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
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

// buildCommandEnv merges os.Environ(), workspace/workDir .env & .env.local files, and explicit spec.Env,
// deduplicating keys so precedence is: spec.Env > workDir/.env.local > workDir/.env > wsPath/.env.local > wsPath/.env > os.Environ().
func buildCommandEnv(workDir, wsPath string, extra map[string]string) []string {
	merged := make(map[string]string, 64)
	for _, entry := range os.Environ() {
		if idx := strings.IndexByte(entry, '='); idx > 0 {
			merged[entry[:idx]] = entry[idx+1:]
		}
	}

	absWorkDir := cleanAbsPath(workDir)
	absWSPath := cleanAbsPath(wsPath)

	loadEnvDir := func(dir string) {
		if dir == "" {
			return
		}
		for _, fname := range []string{".env", ".env.local"} {
			for _, kv := range parseDotEnvFile(filepath.Join(dir, fname)) {
				merged[kv.key] = kv.value
			}
		}
	}

	if absWSPath != "" && absWSPath != absWorkDir {
		loadEnvDir(absWSPath)
	}
	loadEnvDir(absWorkDir)

	for k, v := range extra {
		if strings.TrimSpace(k) == "" {
			continue
		}
		merged[k] = v
	}

	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	env := make([]string, 0, len(keys))
	for _, k := range keys {
		env = append(env, k+"="+merged[k])
	}
	return env
}

type dotEnvKV struct {
	key   string
	value string
}

func parseDotEnvFile(path string) []dotEnvKV {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil
	}
	content := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(content, "\n")
	var out []dotEnvKV

	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "export ") {
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "export "))
		}
		eqIdx := strings.IndexByte(trimmed, '=')
		if eqIdx <= 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:eqIdx])
		if !reEnvVarKey.MatchString(key) {
			continue
		}
		valRaw := strings.TrimLeft(trimmed[eqIdx+1:], " \t")
		if valRaw == "" {
			out = append(out, dotEnvKV{key: key, value: ""})
			continue
		}

		if valRaw[0] == '"' || valRaw[0] == '\'' {
			quote := valRaw[0]
			var buf strings.Builder
			buf.WriteString(valRaw[1:])
			closed := false
			for {
				s := buf.String()
				if pos := findClosingQuote(s, quote); pos >= 0 {
					val := s[:pos]
					if quote == '"' {
						val = unescapeDoubleQuoted(val)
					}
					out = append(out, dotEnvKV{key: key, value: val})
					closed = true
					break
				}
				if i+1 >= len(lines) {
					break
				}
				i++
				buf.WriteByte('\n')
				buf.WriteString(lines[i])
			}
			if !closed {
				val := buf.String()
				if quote == '"' {
					val = unescapeDoubleQuoted(val)
				}
				out = append(out, dotEnvKV{key: key, value: val})
			}
			continue
		}

		// Unquoted value: strip inline comment preceded by whitespace.
		val := strings.TrimSpace(valRaw)
		for j := 0; j < len(val); j++ {
			if val[j] == '#' && j > 0 && (val[j-1] == ' ' || val[j-1] == '\t') {
				val = strings.TrimSpace(val[:j])
				break
			}
		}
		out = append(out, dotEnvKV{key: key, value: val})
	}
	return out
}

func findClosingQuote(s string, quote byte) int {
	escaped := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote == '"' {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
		}
		if ch == quote {
			return i
		}
	}
	return -1
}

func unescapeDoubleQuoted(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n':
				sb.WriteByte('\n')
			case 'r':
				sb.WriteByte('\r')
			case 't':
				sb.WriteByte('\t')
			case '"', '\\':
				sb.WriteByte(s[i])
			default:
				sb.WriteByte('\\')
				sb.WriteByte(s[i])
			}
			continue
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

func normalizeRestartPolicy(raw string) (string, error) {
	p := strings.ToLower(strings.TrimSpace(raw))
	switch p {
	case "", "never", "on-failure", "always":
		return p, nil
	default:
		return "", fmt.Errorf("invalid restartPolicy %q (allowed: never, on-failure, always)", raw)
	}
}

func cleanStringSlice(src []string) []string {
	if len(src) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(src))
	out := make([]string, 0, len(src))
	for _, s := range src {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cloneServiceSpec(spec ServiceSpec) ServiceSpec {
	spec.Env = cloneEnvMap(spec.Env)
	if len(spec.DependsOn) > 0 {
		cp := make([]string, len(spec.DependsOn))
		copy(cp, spec.DependsOn)
		spec.DependsOn = cp
	}
	return spec
}

func cloneEnvMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func sanitizeWorkspaceID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "default"
	}
	var sb strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	return sb.String()
}

func truncateText(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if maxLen <= 0 || utf8.RuneCountInString(s) <= maxLen {
		return s
	}
	runes := []rune(s)
	if maxLen <= 3 {
		return string(runes[:maxLen])
	}
	return string(runes[:maxLen-3]) + "..."
}
