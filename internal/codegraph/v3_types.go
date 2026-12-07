package codegraph

import "time"

// GraphCommunity represents an emergent architectural cluster discovered via weighted label propagation.
type GraphCommunity struct {
	ID            string   `json:"id"`
	Label         string   `json:"label"`
	DominantSub   string   `json:"dominantSubsystem"`
	NodeCount     int      `json:"nodeCount"`
	InternalEdges int      `json:"internalEdges"`
	ExternalEdges int      `json:"externalEdges"`
	Cohesion      float64  `json:"cohesion"` // internal / (internal + external)
	TopNodes      []string `json:"topNodes"`
	BridgeNodes   []string `json:"bridgeNodes"`
	Subsystems    []string `json:"subsystems"`
}

// MisplacedFile flags a file whose directory/subsystem differs from the community where most of its dependencies live.
type MisplacedFile struct {
	NodeID             string  `json:"nodeId"`
	File               string  `json:"file"`
	CurrentSubsystem   string  `json:"currentSubsystem"`
	SuggestedSubsystem string  `json:"suggestedSubsystem"`
	CommunityID        string  `json:"communityId"`
	ExternalAffinity   float64 `json:"externalAffinity"` // 0.0..1.0 fraction of edges pointing to suggested community
	Reason             string  `json:"reason"`
}

// CommunityReport summarizes emergent architectural communities, modularity Q, bridges, and misplaced files.
type CommunityReport struct {
	Modularity     float64          `json:"modularity"` // Newman-Girvan modularity Q (-0.5..1.0)
	CommunityCount int              `json:"communityCount"`
	Communities    []GraphCommunity `json:"communities"`
	BridgeNodes    []GraphNode      `json:"bridgeNodes"`
	MisplacedFiles []MisplacedFile  `json:"misplacedFiles"`
	Summary        string           `json:"summary"`
}

// ArchRule defines a declarative architectural boundary or structural quality rule (stored in .agent/arch-rules.json).
type ArchRule struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Kind        string   `json:"kind"`                  // "forbid_edge", "max_cycles", "max_fan_out", "max_complexity", "require_tests"
	Severity    string   `json:"severity"`              // "critical", "warning", "info"
	FromPattern string   `json:"fromPattern,omitempty"` // glob/prefix matched against source node ID or subsystem
	ToPattern   string   `json:"toPattern,omitempty"`   // glob/prefix matched against target node ID or subsystem
	Relations   []string `json:"relations,omitempty"`   // optional edge relation filter (empty => structural edges)
	Threshold   int      `json:"threshold,omitempty"`   // used by max_cycles, max_fan_out, max_complexity
	Enabled     bool     `json:"enabled"`
}

// ArchRuleFile is the persisted JSON schema for .agent/arch-rules.json.
type ArchRuleFile struct {
	Version string     `json:"version"`
	Rules   []ArchRule `json:"rules"`
}

// ArchViolation reports a single concrete violation of an ArchRule in the current graph.
type ArchViolation struct {
	RuleID     string `json:"ruleId"`
	RuleName   string `json:"ruleName"`
	Severity   string `json:"severity"`
	From       string `json:"from"`
	To         string `json:"to,omitempty"`
	Relation   string `json:"relation,omitempty"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion,omitempty"`
}

// ArchGuardReport summarizes compliance against all configured or default architectural rules.
type ArchGuardReport struct {
	Source          string          `json:"source"` // "project_file" or "smart_defaults"
	ConfigPath      string          `json:"configPath"`
	ComplianceScore int             `json:"complianceScore"` // 0-100
	Grade           string          `json:"grade"`           // A-F
	Passed          bool            `json:"passed"`          // true if 0 critical violations
	TotalRules      int             `json:"totalRules"`
	PassedRules     int             `json:"passedRules"`
	FailedRules     int             `json:"failedRules"`
	CriticalCount   int             `json:"criticalCount"`
	WarningCount    int             `json:"warningCount"`
	Rules           []ArchRule      `json:"rules"`
	Violations      []ArchViolation `json:"violations"`
	Summary         string          `json:"summary"`
	CheckedAt       time.Time       `json:"checkedAt"`
}

// GraphHistoryPoint captures a lightweight timestamped architecture telemetry checkpoint in .zenit-graph/history.jsonl.
type GraphHistoryPoint struct {
	Timestamp        time.Time `json:"timestamp"`
	HeadSHA          string    `json:"headSha,omitempty"`
	Branch           string    `json:"branch,omitempty"`
	FileCount        int       `json:"fileCount"`
	NodeCount        int       `json:"nodeCount"`
	EdgeCount        int       `json:"edgeCount"`
	SubsystemCount   int       `json:"subsystemCount"`
	HealthScore      int       `json:"healthScore"`
	HealthGrade      string    `json:"healthGrade"`
	CycleCount       int       `json:"cycleCount"`
	OrphanCount      int       `json:"orphanCount"`
	HotspotCount     int       `json:"hotspotCount"`
	TestCoverageHint float64   `json:"testCoverageHint"`
	Modularity       float64   `json:"modularity,omitempty"`
	ViolationCount   int       `json:"violationCount,omitempty"`
	BuildMs          int64     `json:"buildMs,omitempty"`
	CacheHitRate     int       `json:"cacheHitRate,omitempty"`
	TopHubIDs        []string  `json:"topHubIds,omitempty"`
}

// GraphHistoryDelta compares two architecture snapshots (e.g. previous vs current).
type GraphHistoryDelta struct {
	HasBaseline     bool     `json:"hasBaseline"`
	FromSHA         string   `json:"fromSha,omitempty"`
	ToSHA           string   `json:"toSha,omitempty"`
	FilesDelta      int      `json:"filesDelta"`
	NodesDelta      int      `json:"nodesDelta"`
	EdgesDelta      int      `json:"edgesDelta"`
	HealthDelta     int      `json:"healthDelta"`
	CyclesDelta     int      `json:"cyclesDelta"`
	OrphansDelta    int      `json:"orphansDelta"`
	ViolationsDelta int      `json:"violationsDelta"`
	NewHubs         []string `json:"newHubs"`
	Trend           string   `json:"trend"` // "improving", "stable", "degrading"
	Summary         string   `json:"summary"`
}

// GraphHistoryReport bundles chronological checkpoints and the latest delta.
type GraphHistoryReport struct {
	Points []GraphHistoryPoint `json:"points"`
	Latest *GraphHistoryPoint  `json:"latest,omitempty"`
	Delta  GraphHistoryDelta   `json:"delta"`
}

// SubgraphRequest configures a focused k-hop subgraph extraction around one or more seed nodes.
type SubgraphRequest struct {
	Seeds     []string `json:"seeds"`
	Direction string   `json:"direction,omitempty"` // "both" (default), "callers", "callees"
	MaxHops   int      `json:"maxHops,omitempty"`   // 1..4 (default 2)
	MaxNodes  int      `json:"maxNodes,omitempty"`  // default 40
	Relations []string `json:"relations,omitempty"` // optional filter
}

// SubgraphResult returns a focused k-hop dependency subgraph with Mermaid diagram and prompt summary.
type SubgraphResult struct {
	Seeds       []GraphNode `json:"seeds"`
	Direction   string      `json:"direction"`
	MaxHops     int         `json:"maxHops"`
	Nodes       []GraphNode `json:"nodes"`
	Edges       []GraphEdge `json:"edges"`
	EntryPoints []string    `json:"entryPoints"`
	LeafNodes   []string    `json:"leafNodes"`
	Mermaid     string      `json:"mermaid"`
	Summary     string      `json:"summary"`
	// Truncated is set only when the seed or node cap dropped nodes.
	Truncated      bool   `json:"truncated,omitempty"`
	TruncationNote string `json:"truncationNote,omitempty"`
}

// ExportOptions configures Mermaid, DOT, or Markdown Architecture Digest export.
type ExportOptions struct {
	Format    string   `json:"format"` // "mermaid", "dot", "markdown"
	Focus     string   `json:"focus,omitempty"`
	Subsystem string   `json:"subsystem,omitempty"`
	MaxHops   int      `json:"maxHops,omitempty"`
	MaxNodes  int      `json:"maxNodes,omitempty"`
	Relations []string `json:"relations,omitempty"`
	ClusterBy string   `json:"clusterBy,omitempty"` // "subsystem" (default), "community", "none"
}

// ExportResult holds the rendered diagram or digest ready to copy or embed.
type ExportResult struct {
	Format    string `json:"format"`
	NodeCount int    `json:"nodeCount"`
	EdgeCount int    `json:"edgeCount"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated"`
}
