package codegraph

import "time"

// SimilarFileMatch represents a semantically or structurally similar file found via TF-IDF + token shingles.
type SimilarFileMatch struct {
	File           string   `json:"file"`
	Subsystem      string   `json:"subsystem"`
	Language       string   `json:"language"`
	Similarity     float64  `json:"similarity"`
	SimilarityPct  int      `json:"similarityPct"`
	SharedTokens   []string `json:"sharedTokens"`
	SharedShingles int      `json:"sharedShingles"`
	LineCount      int      `json:"lineCount"`
	Reason         string   `json:"reason"`
}

// SimilarityReport returns the closest semantic/structural neighbors for a target file.
type SimilarityReport struct {
	TargetFile    string             `json:"targetFile"`
	AnalyzedFiles int                `json:"analyzedFiles"`
	DurationMs    int64              `json:"durationMs"`
	Matches       []SimilarFileMatch `json:"matches"`
	Summary       string             `json:"summary"`
}

// DuplicatePair flags two repository files that share substantial copy-pasted or near-duplicate code structure.
type DuplicatePair struct {
	FileA          string   `json:"fileA"`
	FileB          string   `json:"fileB"`
	SubsystemA     string   `json:"subsystemA"`
	SubsystemB     string   `json:"subsystemB"`
	Similarity     float64  `json:"similarity"`
	SimilarityPct  int      `json:"similarityPct"`
	SharedShingles int      `json:"sharedShingles"`
	SharedTokens   []string `json:"sharedTokens"`
	Severity       string   `json:"severity"` // "high", "medium", "low"
	Suggestion     string   `json:"suggestion"`
}

// DuplicateReport summarizes near-duplicate / clone pairs across a repository.
type DuplicateReport struct {
	MinSimilarity  float64         `json:"minSimilarity"`
	AnalyzedFiles  int             `json:"analyzedFiles"`
	DuplicateCount int             `json:"duplicateCount"`
	DurationMs     int64           `json:"durationMs"`
	Pairs          []DuplicatePair `json:"pairs"`
	Summary        string          `json:"summary"`
}

// ArchDiffFileDelta captures the structural delta of a single file between a Git base ref and the current workspace.
type ArchDiffFileDelta struct {
	File             string   `json:"file"`
	Status           string   `json:"status"` // "added", "modified", "deleted"
	Subsystem        string   `json:"subsystem"`
	ComplexityBefore int      `json:"complexityBefore"`
	ComplexityAfter  int      `json:"complexityAfter"`
	ComplexityDelta  int      `json:"complexityDelta"`
	AddedSymbols     []string `json:"addedSymbols"`
	RemovedSymbols   []string `json:"removedSymbols"`
	AddedImports     []string `json:"addedImports"`
	RemovedImports   []string `json:"removedImports"`
	PageRank         float64  `json:"pageRank"`
}

// GitArchDiffReport summarizes structural architecture changes between any Git ref (e.g. HEAD~1, main, v1.5.0) and the live workspace.
type GitArchDiffReport struct {
	BaseRef         string              `json:"baseRef"`
	HeadRef         string              `json:"headRef"`
	BaseCommit      string              `json:"baseCommit,omitempty"`
	HeadCommit      string              `json:"headCommit,omitempty"`
	ChangedFiles    int                 `json:"changedFiles"`
	AddedFiles      int                 `json:"addedFiles"`
	ModifiedFiles   int                 `json:"modifiedFiles"`
	DeletedFiles    int                 `json:"deletedFiles"`
	AddedSymbols    int                 `json:"addedSymbols"`
	RemovedSymbols  int                 `json:"removedSymbols"`
	AddedEdges      int                 `json:"addedEdges"`
	RemovedEdges    int                 `json:"removedEdges"`
	ComplexityDelta int                 `json:"complexityDelta"`
	NewCycles       int                 `json:"newCycles"`
	ResolvedCycles  int                 `json:"resolvedCycles"`
	NewRoutes       []string            `json:"newRoutes"`
	RemovedRoutes   []string            `json:"removedRoutes"`
	RiskLevel       string              `json:"riskLevel"` // "low", "medium", "high"
	RiskScore       int                 `json:"riskScore"` // 0-100
	FileDeltas      []ArchDiffFileDelta `json:"fileDeltas"`
	Summary         string              `json:"summary"`
}

// SymbolOccurrence pinpoints one exact definition or reference of a symbol in source code.
type SymbolOccurrence struct {
	File         string `json:"file"`
	Line         int    `json:"line"`
	Column       int    `json:"column"`
	Snippet      string `json:"snippet"`
	IsDefinition bool   `json:"isDefinition"`
	IsTest       bool   `json:"isTest"`
	PreviewLine  string `json:"previewLine,omitempty"`
}

// SymbolRefactorPreview provides a complete cross-repo reference map, risk assessment, and dry-run rename preview.
type SymbolRefactorPreview struct {
	Symbol            string             `json:"symbol"`
	NewName           string             `json:"newName,omitempty"`
	Kind              string             `json:"kind"`
	DefinedIn         string             `json:"definedIn"`
	DefinedLine       int                `json:"definedLine"`
	Subsystem         string             `json:"subsystem"`
	TotalReferences   int                `json:"totalReferences"`
	AffectedFiles     int                `json:"affectedFiles"`
	AffectedTestFiles int                `json:"affectedTestFiles"`
	RiskLevel         string             `json:"riskLevel"` // "low", "medium", "high"
	RiskScore         int                `json:"riskScore"` // 0-100
	NameConflict      bool               `json:"nameConflict"`
	ConflictDetail    string             `json:"conflictDetail,omitempty"`
	Occurrences       []SymbolOccurrence `json:"occurrences"`
	BlastRadiusFiles  []string           `json:"blastRadiusFiles"`
	RecommendedTests  []string           `json:"recommendedTests"`
	Summary           string             `json:"summary"`
}

// MemorySyncItem records one architectural insight distilled from the graph into Long-Term Memory.
type MemorySyncItem struct {
	Type   string   `json:"type"`
	Title  string   `json:"title"`
	Action string   `json:"action"` // "created", "updated", "unchanged"
	Tags   []string `json:"tags"`
}

// MemorySyncReport summarizes an idempotent Graph-to-Long-Term-Memory synchronization pass.
type MemorySyncReport struct {
	WorkspaceID string           `json:"workspaceId"`
	SyncedAt    time.Time        `json:"syncedAt"`
	Created     int              `json:"created"`
	Updated     int              `json:"updated"`
	Unchanged   int              `json:"unchanged"`
	Items       []MemorySyncItem `json:"items"`
	Summary     string           `json:"summary"`
}

// GraphBenchmarkReport measures live end-to-end performance of the Code Graph Engine on the workspace.
type GraphBenchmarkReport struct {
	RootPath      string    `json:"rootPath"`
	MeasuredAt    time.Time `json:"measuredAt"`
	TotalFiles    int       `json:"totalFiles"`
	TotalNodes    int       `json:"totalNodes"`
	TotalEdges    int       `json:"totalEdges"`
	ColdBuildMs   int64     `json:"coldBuildMs"`
	WarmBuildMs   int64     `json:"warmBuildMs"`
	SpeedupFactor float64   `json:"speedupFactor"`
	CacheHitRate  float64   `json:"cacheHitRate"`
	IndexBuildUs  int64     `json:"indexBuildUs"`
	BM25SearchUs  int64     `json:"bm25SearchUs"`
	GQLQueryUs    int64     `json:"gqlQueryUs"`
	ImpactBFSUs   int64     `json:"impactBFSUs"`
	ContextPackUs int64     `json:"contextPackUs"`
	SimilarityMs  int64     `json:"similarityMs"`
	MemoryAllocKB uint64    `json:"memoryAllocKB"`
	Grade         string    `json:"grade"` // "S", "A", "B", "C"
	Summary       string    `json:"summary"`
}
