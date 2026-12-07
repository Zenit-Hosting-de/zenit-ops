package devstack

import "time"

// ServiceSpec defines a runnable local dev server or background service in a workspace.
type ServiceSpec struct {
	ID             string            `json:"id"`
	WorkspaceID    string            `json:"workspaceId"`
	Name           string            `json:"name"`
	Category       string            `json:"category"`   // "frontend", "backend", "database", "worker", "custom"
	Command        string            `json:"command"`    // e.g. "npm run dev" or "go run ./cmd/zenit-ops"
	WorkingDir     string            `json:"workingDir"` // absolute path
	LayerID        string            `json:"layerId,omitempty"`
	Port           int               `json:"port,omitempty"`
	HealthURL      string            `json:"healthUrl,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	RestartPolicy  string            `json:"restartPolicy,omitempty"` // "never" | "on-failure" | "always"
	MaxRestarts    int               `json:"maxRestarts,omitempty"`
	DependsOn      []string          `json:"dependsOn,omitempty"`
	Disabled       bool              `json:"disabled,omitempty"`
	AutoDiscovered bool              `json:"autoDiscovered"`
	Evidence       string            `json:"evidence,omitempty"`
}

// LogLine represents a single timestamped stdout/stderr line from a managed service.
type LogLine struct {
	Timestamp time.Time `json:"timestamp"`
	Stream    string    `json:"stream"` // "stdout", "stderr", "system"
	Text      string    `json:"text"`
	Level     string    `json:"level"` // "info", "warn", "error"
}

// ServiceRuntime describes the live runtime state of a managed service.
type ServiceRuntime struct {
	Spec          ServiceSpec `json:"spec"`
	Status        string      `json:"status"` // "stopped", "starting", "running", "healthy", "crashed"
	PID           int         `json:"pid,omitempty"`
	StartedAt     *time.Time  `json:"startedAt,omitempty"`
	StoppedAt     *time.Time  `json:"stoppedAt,omitempty"`
	ExitCode      int         `json:"exitCode,omitempty"`
	LastError     string      `json:"lastError,omitempty"`
	RestartCount  int         `json:"restartCount,omitempty"`
	HealthOK      bool        `json:"healthOk"`
	HealthLatency int64       `json:"healthLatencyMs,omitempty"`
	PortInUse     bool        `json:"portInUse"`
	PortConflict  bool        `json:"portConflict"` // port occupied by an external process while service is stopped
	ErrorCount    int         `json:"errorCount"`
	WarnCount     int         `json:"warnCount"`
	LogCount      int         `json:"logCount"`
}

// PortInfo reports whether a local TCP port is currently occupied.
type PortInfo struct {
	Port        int    `json:"port"`
	ServiceID   string `json:"serviceId,omitempty"`
	ServiceName string `json:"serviceName,omitempty"`
	InUse       bool   `json:"inUse"`
	Managed     bool   `json:"managed"`
}

// WorkspaceServicesSnapshot aggregates all discovered/custom services and port states for a workspace.
type WorkspaceServicesSnapshot struct {
	WorkspaceID  string           `json:"workspaceId"`
	Services     []ServiceRuntime `json:"services"`
	Ports        []PortInfo       `json:"ports"`
	RunningCount int              `json:"runningCount"`
	HealthyCount int              `json:"healthyCount"`
	ErrorCount   int              `json:"errorCount"`
	Warnings     []string         `json:"warnings,omitempty"` // discovery notes, e.g. a manifest over the read limit
}

// CreateServiceRequest adds or updates a custom service in a workspace.
type CreateServiceRequest struct {
	ID            string            `json:"id,omitempty"`
	Name          string            `json:"name"`
	Category      string            `json:"category,omitempty"`
	Command       string            `json:"command"`
	WorkingDir    string            `json:"workingDir,omitempty"`
	Port          int               `json:"port,omitempty"`
	HealthURL     string            `json:"healthUrl,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
	RestartPolicy string            `json:"restartPolicy,omitempty"` // "never" | "on-failure" | "always"
	MaxRestarts   int               `json:"maxRestarts,omitempty"`
	DependsOn     []string          `json:"dependsOn,omitempty"`
	Disabled      bool              `json:"disabled,omitempty"`
}
