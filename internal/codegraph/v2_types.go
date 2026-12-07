package codegraph

import "time"

// SymbolDef represents a parsed code symbol with exact source location and complexity metadata.
type SymbolDef struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"` // func, method, struct, interface, class, component, service, route, table, const, type
	File       string `json:"file"`
	Line       int    `json:"line"`
	Receiver   string `json:"receiver,omitempty"`
	Exported   bool   `json:"exported"`
	Complexity int    `json:"complexity,omitempty"`
	Signature  string `json:"signature,omitempty"`
}

// BuildStats captures performance and cache efficiency metrics for a graph build.
type BuildStats struct {
	DurationMs    int64  `json:"durationMs"`
	Incremental   bool   `json:"incremental"`
	CacheHits     int    `json:"cacheHits"`
	CacheMisses   int    `json:"cacheMisses"`
	CacheHitRate  int    `json:"cacheHitRate"` // 0-100 percent
	WorkersUsed   int    `json:"workersUsed"`
	GitIntelMs    int64  `json:"gitIntelMs,omitempty"`
	AnalyticsMs   int64  `json:"analyticsMs,omitempty"`
	EngineVersion string `json:"engineVersion"`
}

// DependencyCycle represents a strongly connected component (circular dependency) found via Tarjan's algorithm.
type DependencyCycle struct {
	ID       string   `json:"id"`
	Length   int      `json:"length"`
	Severity string   `json:"severity"` // "high", "medium"
	Nodes    []string `json:"nodes"`
	Summary  string   `json:"summary"`
}

// SubsystemMetric reports Robert C. Martin style coupling & instability metrics per subsystem.
type SubsystemMetric struct {
	Name             string  `json:"name"`
	NodeCount        int     `json:"nodeCount"`
	InternalEdges    int     `json:"internalEdges"`
	AfferentCoupling int     `json:"afferentCoupling"` // Ca: incoming from other subsystems
	EfferentCoupling int     `json:"efferentCoupling"` // Ce: outgoing to other subsystems
	Instability      float64 `json:"instability"`      // Ce / (Ca + Ce), 0=stable, 1=unstable
	Cohesion         float64 `json:"cohesion"`         // internal / (internal + external)
	AvgPageRank      float64 `json:"avgPageRank"`
	TopHub           string  `json:"topHub,omitempty"`
}

// OrphanCandidate identifies a non-entrypoint, non-test code file with zero incoming graph references.
type OrphanCandidate struct {
	NodeID    string `json:"nodeId"`
	File      string `json:"file"`
	Language  string `json:"language"`
	Subsystem string `json:"subsystem"`
	OutDegree int    `json:"outDegree"`
	Reason    string `json:"reason"`
}

// GitHotspot highlights a file combining high architectural centrality (PageRank/Degree) with high Git churn.
type GitHotspot struct {
	NodeID       string    `json:"nodeId"`
	File         string    `json:"file"`
	Subsystem    string    `json:"subsystem"`
	CommitCount  int       `json:"commitCount"`
	AuthorCount  int       `json:"authorCount"`
	PageRank     float64   `json:"pageRank"`
	Degree       int       `json:"degree"`
	HotspotScore float64   `json:"hotspotScore"` // normalized 0-100
	RiskLevel    string    `json:"riskLevel"`    // "critical", "high", "medium"
	LastChanged  time.Time `json:"lastChanged,omitempty"`
}

// CoChangePair captures temporal coupling: two files frequently modified in the same Git commits.
type CoChangePair struct {
	FileA       string  `json:"fileA"`
	FileB       string  `json:"fileB"`
	CoCommits   int     `json:"coCommits"`
	Confidence  float64 `json:"confidence"` // 0.0-1.0
	HasCodeEdge bool    `json:"hasCodeEdge"`
}

// ArchitectureFinding describes a concrete structural insight or warning detected by Graph Analytics.
type ArchitectureFinding struct {
	Severity string   `json:"severity"` // "critical", "warning", "info"
	Category string   `json:"category"` // "cycle", "hotspot", "coupling", "orphan", "god_node"
	Title    string   `json:"title"`
	Detail   string   `json:"detail"`
	Nodes    []string `json:"nodes,omitempty"`
}

// GraphAnalytics bundles all graph-theoretic architecture intelligence computed for a repository.
type GraphAnalytics struct {
	HealthScore      int                   `json:"healthScore"` // 0-100
	HealthGrade      string                `json:"healthGrade"` // A, B, C, D, F
	CycleCount       int                   `json:"cycleCount"`
	Cycles           []DependencyCycle     `json:"cycles"`
	Subsystems       []SubsystemMetric     `json:"subsystems"`
	Orphans          []OrphanCandidate     `json:"orphans"`
	TopPageRank      []GraphNode           `json:"topPageRank"`
	Hotspots         []GitHotspot          `json:"hotspots"`
	CoChanges        []CoChangePair        `json:"coChanges"`
	Findings         []ArchitectureFinding `json:"findings"`
	TestCoverageHint float64               `json:"testCoverageHint"` // % of code files with a TESTS edge
	ComputedAt       time.Time             `json:"computedAt"`
}

// ImpactedNode represents a single downstream node reached during blast-radius traversal.
type ImpactedNode struct {
	Node       GraphNode `json:"node"`
	Distance   int       `json:"distance"`   // hops from seed (1 = direct, 2+ = transitive)
	Via        string    `json:"via"`        // relation chain summary
	ImpactKind string    `json:"impactKind"` // "direct", "transitive", "test", "route", "co_change"
	Score      float64   `json:"score"`
}

// ImpactReport summarizes the blast radius of modifying one or more target files/symbols or a live git diff.
type ImpactReport struct {
	Targets         []string       `json:"targets"`
	ResolvedSeeds   []GraphNode    `json:"resolvedSeeds"`
	MaxHops         int            `json:"maxHops"`
	RiskLevel       string         `json:"riskLevel"` // "low", "medium", "high", "critical"
	RiskScore       int            `json:"riskScore"` // 0-100
	DirectCount     int            `json:"directCount"`
	TransitiveCount int            `json:"transitiveCount"`
	AffectedNodes   []ImpactedNode `json:"affectedNodes"`
	AffectedRoutes  []GraphNode    `json:"affectedRoutes"`
	AffectedTests   []GraphNode    `json:"affectedTests"`
	CoChangeFiles   []string       `json:"coChangeFiles"`
	AffectedSubsys  []string       `json:"affectedSubsystems"`
	Summary         string         `json:"summary"`
	RecommendedCmds []string       `json:"recommendedCommands"`
	Truncated       bool           `json:"truncated,omitempty"`
	TruncationNote  string         `json:"truncationNote,omitempty"`
}

// ContextPackRequest configures token-budgeted intelligent context packing for an AI task.
type ContextPackRequest struct {
	Task            string   `json:"task"`
	FocusFiles      []string `json:"focusFiles,omitempty"`
	MaxTokens       int      `json:"maxTokens,omitempty"` // default 4000, clamped 500..32000
	MaxFiles        int      `json:"maxFiles,omitempty"`  // default 12
	IncludeSnippets bool     `json:"includeSnippets"`
	IncludeTests    bool     `json:"includeTests"`
}

// PackedFileExcerpt is a single ranked file included in a token-budgeted context bundle.
type PackedFileExcerpt struct {
	NodeID          string   `json:"nodeId"`
	File            string   `json:"file"`
	Kind            string   `json:"kind"`
	Subsystem       string   `json:"subsystem"`
	RelevanceScore  float64  `json:"relevanceScore"`
	Reason          string   `json:"reason"`
	EstimatedTokens int      `json:"estimatedTokens"`
	Symbols         []string `json:"symbols,omitempty"`
	Excerpt         string   `json:"excerpt,omitempty"`
}

// ContextPackResult is a ready-to-inject, token-budgeted context bundle computed from the Code Knowledge Graph.
type ContextPackResult struct {
	Task             string              `json:"task"`
	TokenBudget      int                 `json:"tokenBudget"`
	EstimatedTokens  int                 `json:"estimatedTokens"`
	FullRepoTokens   int                 `json:"fullRepoTokens"`
	SavingsPercent   int                 `json:"savingsPercent"`
	Files            []PackedFileExcerpt `json:"files"`
	RelatedRoutes    []string            `json:"relatedRoutes"`
	RelatedTests     []string            `json:"relatedTests"`
	CoChangeWarnings []string            `json:"coChangeWarnings"`
	PromptMarkdown   string              `json:"promptMarkdown"`
}

// SymbolLookupResult returns exact definition, callers, callees, and test links for a queried symbol.
type SymbolLookupResult struct {
	Query      string      `json:"query"`
	Found      bool        `json:"found"`
	Matches    []SymbolDef `json:"matches"`
	OwnerNodes []GraphNode `json:"ownerNodes"`
	Callers    []GraphNode `json:"callers"`
	Callees    []GraphNode `json:"callees"`
	Tests      []GraphNode `json:"tests"`
}

// WatcherStatus describes the live background graph watcher state for a workspace.
type WatcherStatus struct {
	Running         bool       `json:"running"`
	Enabled         bool       `json:"enabled"`
	WatchedRepos    int        `json:"watchedRepos"`
	PollIntervalSec int        `json:"pollIntervalSec"`
	TotalAutoBuilds int        `json:"totalAutoBuilds"`
	LastCheckAt     *time.Time `json:"lastCheckAt,omitempty"`
	LastRebuildAt   *time.Time `json:"lastRebuildAt,omitempty"`
	LastRebuildMs   int64      `json:"lastRebuildMs,omitempty"`
	LastChangedCnt  int        `json:"lastChangedCount,omitempty"`
	LastError       string     `json:"lastError,omitempty"`
	CacheHitRate    int        `json:"cacheHitRate"`
}

// CrossLayerLink links a frontend/client node in one layer to a backend/API or shared package node in another layer.
type CrossLayerLink struct {
	FromLayer string `json:"fromLayer"`
	FromNode  string `json:"fromNode"`
	ToLayer   string `json:"toLayer"`
	ToNode    string `json:"toNode"`
	Relation  string `json:"relation"`
	Route     string `json:"route,omitempty"`
	Package   string `json:"package,omitempty"`
}

// ProjectDependencyLink summarizes all directed cross-project / cross-layer dependencies
// from one project/layer to another (API calls, shared package imports, and contract links).
type ProjectDependencyLink struct {
	FromLayer       string   `json:"fromLayer"`
	FromName        string   `json:"fromName"`
	ToLayer         string   `json:"toLayer"`
	ToName          string   `json:"toName"`
	TotalLinks      int      `json:"totalLinks"`
	APILinkCount    int      `json:"apiLinkCount"`
	ImportLinkCount int      `json:"importLinkCount"`
	ContractCount   int      `json:"contractCount"`
	SampleEndpoints []string `json:"sampleEndpoints,omitempty"`
	SamplePackages  []string `json:"samplePackages,omitempty"`
}

// FederatedGraphSummary aggregates graphs across all layers of a multi-repo workspace or multi-workspace
// selection plus cross-layer links, project dependency matrix, unified analytics, and API connections.
type FederatedGraphSummary struct {
	WorkspaceID     string                  `json:"workspaceId"`
	WorkspaceName   string                  `json:"workspaceName"`
	WorkspaceIDs    []string                `json:"workspaceIds,omitempty"`
	GeneratedAt     time.Time               `json:"generatedAt"`
	LayerCount      int                     `json:"layerCount"`
	TotalFiles      int                     `json:"totalFiles"`
	TotalNodes      int                     `json:"totalNodes"`
	TotalEdges      int                     `json:"totalEdges"`
	CrossLayerLinks []CrossLayerLink        `json:"crossLayerLinks"`
	ProjectMatrix   []ProjectDependencyLink `json:"projectMatrix"`
	APIConnections  *APIConnectionMap       `json:"apiConnections,omitempty"`
	Layers          []CodeGraphSummary      `json:"layers"`
	Unified         *CodeGraphSummary       `json:"unified,omitempty"`
}
