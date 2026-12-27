package devstack

import (
	"bufio"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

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
		_ = stdoutPipe.Close()
		return ServiceRuntime{}, nil, nil, nil, nil, 0, fmt.Errorf("stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		_ = stdoutPipe.Close()
		_ = stderrPipe.Close()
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
	svc.stdoutPipe = stdoutPipe
	svc.stderrPipe = stderrPipe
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
		svc.stdoutPipe = nil
		svc.stderrPipe = nil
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
	stdoutPipe := svc.stdoutPipe
	stderrPipe := svc.stderrPipe
	expectedGen := svc.gen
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
				if stdoutPipe != nil {
					_ = stdoutPipe.Close()
				}
				if stderrPipe != nil {
					_ = stderrPipe.Close()
				}
				select {
				case <-done:
				case <-time.After(stopKillWaitTimeout):
				}
			}
		}
	}

	now := time.Now().UTC()
	m.mu.Lock()
	if svc.cmd == cmd {
		svc.cmd = nil
		svc.pid = 0
		svc.stdoutPipe = nil
		svc.stderrPipe = nil
		svc.stoppedAt = &now
	}
	if svc.gen == expectedGen {
		if svc.restartCancel != nil {
			svc.restartCancel()
			svc.restartCancel = nil
		}
		svc.gen++
		svc.status = "stopped"
		svc.stopping = false
	}
	rt := buildRuntimeLocked(svc.spec, svc)
	m.mu.Unlock()

	return rt, nil
}

// Restart stops a service (if running) and starts it again cleanly.
func (m *Manager) Restart(ws config.Workspace, serviceID string) (ServiceRuntime, error) {
	_, _ = m.Stop(ws.ID, serviceID)
	return m.Start(ws, serviceID)
}

// tasklistMatchesPID reports whether tasklist CSV output (/FO CSV /NH) contains an entry
// whose exact PID column matches pid.
func tasklistMatchesPID(output string, pid int) bool {
	if pid <= 0 {
		return false
	}
	target := strconv.Itoa(pid)
	normalized := strings.ReplaceAll(output, "\r\n", "\n")
	for _, rawLine := range strings.Split(normalized, "\n") {
		line := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rawLine), "\ufeff"))
		if !strings.HasPrefix(line, `"`) {
			continue
		}
		record, err := csv.NewReader(strings.NewReader(line)).Read()
		if err != nil || len(record) < 2 {
			continue
		}
		if strings.TrimSpace(record[1]) == target {
			return true
		}
	}
	return false
}
