package codegraph

import "time"

// GQLPreset describes a ready-to-use structured Graph Query Language preset.
type GQLPreset struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Query       string `json:"query"`
	Description string `json:"description"`
	Category    string `json:"category"` // "quality", "architecture", "security", "navigation"
}

// GQLResult holds the execution result of a structured Graph Query Language expression.
type GQLResult struct {
	Query       string      `json:"query"`
	ParsedTerms []string    `json:"parsedTerms"`
	SortBy      string      `json:"sortBy"`
	TotalMatch  int         `json:"totalMatch"`
	DurationUs  int64       `json:"durationUs"` // microseconds!
	Nodes       []GraphNode `json:"nodes"`
	Edges       []GraphEdge `json:"edges"`
	Summary     string      `json:"summary"`
	Error       string      `json:"error,omitempty"`
}

// ContractLink maps a Frontend API call to its Backend route handler (or flags a method mismatch/broken/unused contract).
type ContractLink struct {
	Status        string   `json:"status"` // "matched", "method_mismatch", "broken_frontend_call", "unused_backend_route", "not_analyzed"
	Method        string   `json:"method,omitempty"`
	BackendMethod string   `json:"backendMethod,omitempty"`
	Route         string   `json:"route"`
	FrontendFile  string   `json:"frontendFile,omitempty"`
	FrontendLine  int      `json:"frontendLine,omitempty"`
	BackendRoute  string   `json:"backendRoute,omitempty"`
	BackendFile   string   `json:"backendFile,omitempty"`
	BackendLine   int      `json:"backendLine,omitempty"`
	Handler       string   `json:"handler,omitempty"`
	QueryParams   []string `json:"queryParams,omitempty"`
	ResponseType  string   `json:"responseType,omitempty"`
	Detail        string   `json:"detail,omitempty"`
}

// ContractDriftReport summarizes Frontend<->Backend API contract alignment across a repository or federated graph.
type ContractDriftReport struct {
	TotalBackendRoutes  int            `json:"totalBackendRoutes"`
	TotalFrontendCalls  int            `json:"totalFrontendCalls"`
	MatchedCount        int            `json:"matchedCount"`
	MethodMismatchCount int            `json:"methodMismatchCount"`
	BrokenCallCount     int            `json:"brokenCallCount"`
	UnusedRouteCount    int            `json:"unusedRouteCount"`
	CoveragePercent     int            `json:"coveragePercent"` // 0-100
	HealthGrade         string         `json:"healthGrade"`     // A-F
	MethodMismatches    []ContractLink `json:"methodMismatches"`
	BrokenCalls         []ContractLink `json:"brokenCalls"`
	UnusedRoutes        []ContractLink `json:"unusedRoutes"`
	MatchedContracts    []ContractLink `json:"matchedContracts"`
	Summary             string         `json:"summary"`
	// NotAnalyzedRoutes are unmatched routes an analysis cap may have hidden callers for (not "unused").
	NotAnalyzedRoutes     []ContractLink `json:"notAnalyzedRoutes,omitempty"`
	NotAnalyzedRouteCount int            `json:"notAnalyzedRouteCount,omitempty"`
	Truncated             bool           `json:"truncated,omitempty"`
	TruncationNote        string         `json:"truncationNote,omitempty"`
}

// TaskPlanStep represents a single dependency-ordered implementation or verification step generated from the graph.
type TaskPlanStep struct {
	Order      int      `json:"order"`
	Phase      string   `json:"phase"` // "types_contracts", "backend_domain", "backend_api", "frontend_ui", "verification"
	NodeID     string   `json:"nodeId"`
	File       string   `json:"file"`
	Subsystem  string   `json:"subsystem"`
	Action     string   `json:"action"`
	Reason     string   `json:"reason"`
	Risk       string   `json:"risk"` // "low", "medium", "high"
	KeySymbols []string `json:"keySymbols,omitempty"`
}

// TaskExecutionPlan is a zero-LLM dependency-ordered implementation & test plan computed directly from the graph.
type TaskExecutionPlan struct {
	Task              string         `json:"task"`
	RiskLevel         string         `json:"riskLevel"`
	RiskScore         int            `json:"riskScore"`
	EstimatedFiles    int            `json:"estimatedFiles"`
	Steps             []TaskPlanStep `json:"steps"`
	AffectedRoutes    []string       `json:"affectedRoutes"`
	AffectedTests     []string       `json:"affectedTests"`
	CoChangeChecklist []string       `json:"coChangeChecklist"`
	RecommendedCmds   []string       `json:"recommendedCommands"`
	PlanMarkdown      string         `json:"planMarkdown"`
	Summary           string         `json:"summary"`
}

// CallChainPath describes a single directed or architectural path between two symbols/files/routes.
type CallChainPath struct {
	Hops     int         `json:"hops"`
	Directed bool        `json:"directed"`
	Nodes    []GraphNode `json:"nodes"`
	Edges    []GraphEdge `json:"edges"`
	Summary  string      `json:"summary"`
}

// CallChainReport returns up to N distinct shortest/alternative call chains between two targets.
type CallChainReport struct {
	From      string          `json:"from"`
	To        string          `json:"to"`
	FromNode  *GraphNode      `json:"fromNode,omitempty"`
	ToNode    *GraphNode      `json:"toNode,omitempty"`
	Found     bool            `json:"found"`
	PathCount int             `json:"pathCount"`
	Paths     []CallChainPath `json:"paths"`
	Mermaid   string          `json:"mermaid,omitempty"`
	Summary   string          `json:"summary"`
	// Truncated is set only when the state budget stopped the search before maxPaths chains were found.
	Truncated      bool   `json:"truncated,omitempty"`
	TruncationNote string `json:"truncationNote,omitempty"`
}

// BackgroundAlert represents a proactive architectural warning discovered continuously in the background.
type BackgroundAlert struct {
	ID         string    `json:"id"`
	Severity   string    `json:"severity"` // "critical", "warning", "info"
	Category   string    `json:"category"` // "cycle", "contract_drift", "untested_hotspot", "guardrail", "health_drop"
	Title      string    `json:"title"`
	Detail     string    `json:"detail"`
	Nodes      []string  `json:"nodes,omitempty"`
	DetectedAt time.Time `json:"detectedAt"`
}

// BackgroundIntelReport captures the continuously updated background intelligence digest for a workspace.
type BackgroundIntelReport struct {
	RootPath         string            `json:"rootPath"`
	UpdatedAt        time.Time         `json:"updatedAt"`
	SweepDurationMs  int64             `json:"sweepDurationMs"`
	TotalSweeps      int               `json:"totalSweeps"`
	HealthScore      int               `json:"healthScore"`
	HealthGrade      string            `json:"healthGrade"`
	Modularity       float64           `json:"modularity"`
	GuardCompliance  int               `json:"guardCompliance"`
	ContractCoverage int               `json:"contractCoverage"`
	UntestedHotspots []GraphNode       `json:"untestedHotspots"`
	Alerts           []BackgroundAlert `json:"alerts"`
	Summary          string            `json:"summary"`
}
