package dockerops

// DockerStatus reports whether Docker CLI and daemon are available locally.
type DockerStatus struct {
	Available      bool   `json:"available"`
	ComposeV2      bool   `json:"composeV2"`
	ClientVersion  string `json:"clientVersion,omitempty"`
	ServerVersion  string `json:"serverVersion,omitempty"`
	RunningCount   int    `json:"runningCount"`
	TotalCount     int    `json:"totalCount"`
	Message        string `json:"message,omitempty"`
}

// ContainerInfo describes a single local Docker container.
type ContainerInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Image   string `json:"image"`
	State   string `json:"state"`  // "running", "exited", "paused", "restarting", ...
	Status  string `json:"status"` // e.g. "Up 2 hours (healthy)"
	Ports   string `json:"ports"`
	Project string `json:"project,omitempty"`
	Service string `json:"service,omitempty"`
}

// ComposeStack describes a discovered docker-compose file inside a workspace.
type ComposeStack struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	FilePath    string   `json:"filePath"`
	WorkingDir  string   `json:"workingDir"`
	LayerName   string   `json:"layerName,omitempty"`
	Services    []string `json:"services"`
	RunningHint int      `json:"runningHint"`
}

// Overview bundles Docker daemon status, containers, and discovered workspace Compose stacks.
type Overview struct {
	Status     DockerStatus    `json:"status"`
	Containers []ContainerInfo `json:"containers"`
	Stacks     []ComposeStack  `json:"stacks"`
}

// ActionResult captures the result of a container or compose operation.
type ActionResult struct {
	OK      bool   `json:"ok"`
	Action  string `json:"action"`
	Target  string `json:"target"`
	Output  string `json:"output"`
	Message string `json:"message,omitempty"`
}

// ContainerMount describes a bind mount or volume attached to a Docker container.
type ContainerMount struct {
	Type        string `json:"type"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Mode        string `json:"mode,omitempty"`
	RW          bool   `json:"rw"`
}

// ContainerPort describes a published or exposed port mapping on a Docker container.
type ContainerPort struct {
	ContainerPort string `json:"containerPort"`
	HostIP        string `json:"hostIp,omitempty"`
	HostPort      string `json:"hostPort,omitempty"`
}

// ContainerInspect holds structured metadata from `docker inspect` with secret env vars redacted.
type ContainerInspect struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Image        string            `json:"image"`
	State        string            `json:"state"`
	Status       string            `json:"status,omitempty"`
	Health       string            `json:"health,omitempty"`
	RestartCount int               `json:"restartCount"`
	Created      string            `json:"created,omitempty"`
	StartedAt    string            `json:"startedAt,omitempty"`
	WorkingDir   string            `json:"workingDir,omitempty"`
	Command      []string          `json:"command,omitempty"`
	Env          map[string]string `json:"env"`
	Mounts       []ContainerMount  `json:"mounts"`
	Ports        []ContainerPort   `json:"ports"`
	Networks     []string          `json:"networks"`
}

// ContainerStatsInfo holds point-in-time resource usage from `docker stats --no-stream`.
type ContainerStatsInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	CPUPerc  string `json:"cpuPerc"`
	MemUsage string `json:"memUsage"`
	MemPerc  string `json:"memPerc"`
	NetIO    string `json:"netIO"`
	BlockIO  string `json:"blockIO"`
	PIDs     string `json:"pids"`
}
