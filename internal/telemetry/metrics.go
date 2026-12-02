package telemetry

import (
	"bufio"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ActiveRunMetric describes a currently executing agent process.
type ActiveRunMetric struct {
	WorkspaceID string  `json:"workspaceId"`
	JobID       string  `json:"jobId"`
	Provider    string  `json:"provider"`
	AgentName   string  `json:"agentName"`
	Mode        string  `json:"mode"`
	RuntimeSec  float64 `json:"runtimeSec"`
}

// SystemMetrics captures live host & process telemetry.
type SystemMetrics struct {
	Timestamp       time.Time         `json:"timestamp"`
	UptimeSeconds   int64             `json:"uptimeSeconds"`
	ActiveProcesses int               `json:"activeProcesses"`
	QueueLength     int               `json:"queueLength"`
	GoRoutines      int               `json:"goRoutines"`
	NumCPU          int               `json:"numCpu"`
	CPUPercent      float64           `json:"cpuPercent"`
	ProcessMemMB    float64           `json:"processMemMb"`
	HostMemUsedMB   float64           `json:"hostMemUsedMb"`
	HostMemTotalMB  float64           `json:"hostMemTotalMb"`
	HostMemPercent  float64           `json:"hostMemPercent"`
	ActiveRuns      []ActiveRunMetric `json:"activeRuns"`
}

// MetricsCollector samples host CPU/RAM and Go runtime metrics without heavy dependencies.
type MetricsCollector struct {
	mu           sync.Mutex
	startedAt    time.Time
	lastIdle     uint64
	lastTotal    uint64
	hasLastCPU   bool
}

// NewMetricsCollector creates a new MetricsCollector.
func NewMetricsCollector() *MetricsCollector {
	mc := &MetricsCollector{startedAt: time.Now()}
	_, _ = mc.sampleLinuxCPU()
	return mc
}

// Collect gathers a snapshot of system and runner metrics.
func (m *MetricsCollector) Collect(activeRuns []ActiveRunMetric, queueLength int) SystemMetrics {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	if activeRuns == nil {
		activeRuns = []ActiveRunMetric{}
	}

	hostUsed, hostTotal, hostPct := readLinuxMemInfo()
	cpuPct, _ := m.sampleLinuxCPU()

	return SystemMetrics{
		Timestamp:       time.Now().UTC(),
		UptimeSeconds:   int64(time.Since(m.startedAt).Seconds()),
		ActiveProcesses: len(activeRuns),
		QueueLength:     queueLength,
		GoRoutines:      runtime.NumGoroutine(),
		NumCPU:          runtime.NumCPU(),
		CPUPercent:      round1(cpuPct),
		ProcessMemMB:    round1(float64(mem.Alloc) / (1024 * 1024)),
		HostMemUsedMB:   round1(hostUsed),
		HostMemTotalMB:  round1(hostTotal),
		HostMemPercent:  round1(hostPct),
		ActiveRuns:      activeRuns,
	}
}

// sampleLinuxCPU reads aggregate CPU utilization from Linux /proc/stat.
// Cross-platform fallback: on non-Linux hosts (macOS, Windows, BSD), /proc/stat
// is unavailable; Collect gracefully falls back to 0% host CPU while still
// reporting accurate Go runtime metrics (ProcessMemMB, GoRoutines, NumCPU).
func (m *MetricsCollector) sampleLinuxCPU() (float64, bool) {
	if runtime.GOOS != "linux" {
		return 0, false
	}
	f, err := os.Open("/proc/stat")
	if err != nil {
		return 0, false
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	if !scanner.Scan() {
		return 0, false
	}
	fields := strings.Fields(scanner.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, false
	}

	var vals []uint64
	var total uint64
	for _, s := range fields[1:] {
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			continue
		}
		vals = append(vals, v)
		total += v
	}
	if len(vals) < 4 {
		return 0, false
	}
	idle := vals[3]
	if len(vals) > 4 {
		idle += vals[4] // iowait
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasLastCPU {
		m.lastIdle = idle
		m.lastTotal = total
		m.hasLastCPU = true
		return 0, true
	}

	prevIdle := m.lastIdle
	prevTotal := m.lastTotal
	m.lastIdle = idle
	m.lastTotal = total

	if total <= prevTotal {
		return 0, true
	}
	deltaTotal := float64(total - prevTotal)
	var deltaIdle float64
	if idle > prevIdle {
		deltaIdle = float64(idle - prevIdle)
	}
	pct := (1.0 - (deltaIdle / deltaTotal)) * 100.0
	return math.Max(0, math.Min(100, pct)), true
}

// readLinuxMemInfo reads host memory stats from Linux /proc/meminfo.
// Cross-platform fallback: on non-Linux hosts (macOS, Windows, BSD), returns zeros
// safely without failing syscalls while ProcessMemMB remains populated via runtime.MemStats.
func readLinuxMemInfo() (usedMB, totalMB, pct float64) {
	if runtime.GOOS != "linux" {
		return 0, 0, 0
	}
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, 0
	}
	defer f.Close()

	var totalKB, availKB, freeKB float64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		val, err := strconv.ParseFloat(parts[1], 64)
		if err != nil {
			continue
		}
		switch parts[0] {
		case "MemTotal:":
			totalKB = val
		case "MemAvailable:":
			availKB = val
		case "MemFree:":
			freeKB = val
		}
	}
	if totalKB <= 0 {
		return 0, 0, 0
	}
	if availKB <= 0 {
		availKB = freeKB
	}
	usedKB := math.Max(0, totalKB-availKB)
	totalMB = totalKB / 1024.0
	usedMB = usedKB / 1024.0
	pct = (usedKB / totalKB) * 100.0
	return usedMB, totalMB, pct
}
