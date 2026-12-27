package codegraph

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

const (
	graphDirName    = ".zenit-graph"
	graphJSONName   = "graph.json"
	graphReportName = "GRAPH_REPORT.md"
	maxGodNodes     = 15
)

// GraphNode represents a code artifact, package, symbol, route, doc, or schema in the repository graph.
type GraphNode struct {
	ID          string      `json:"id"`
	Label       string      `json:"label"`
	Kind        string      `json:"kind"` // file, package, symbol, route, doc, schema
	Language    string      `json:"language,omitempty"`
	File        string      `json:"file,omitempty"`
	Line        int         `json:"line,omitempty"`
	Subsystem   string      `json:"subsystem"`
	InDegree    int         `json:"inDegree"`
	OutDegree   int         `json:"outDegree"`
	Degree      int         `json:"degree"`
	PageRank    float64     `json:"pageRank,omitempty"`
	CommitCount int         `json:"commitCount,omitempty"`
	AuthorCount int         `json:"authorCount,omitempty"`
	ByteSize    int         `json:"byteSize,omitempty"`
	Complexity  int         `json:"complexity,omitempty"`
	Symbols     []string    `json:"symbols,omitempty"`
	SymbolDefs  []SymbolDef `json:"symbolDefs,omitempty"`
}

// GraphEdge represents a directed relationship between two GraphNodes.
type GraphEdge struct {
	From       string  `json:"from"`
	To         string  `json:"to"`
	Relation   string  `json:"relation"`   // IMPORTS, DEFINES, CALLS, ROUTES_TO, DOCUMENTS, REFERENCES, TESTS, INJECTS, USES_TYPE, CO_CHANGES_WITH
	Confidence string  `json:"confidence"` // EXTRACTED, INFERRED
	Weight     float64 `json:"weight,omitempty"`
}

// GraphSubsystem summarizes an architectural cluster/directory in the graph.
type GraphSubsystem struct {
	Name      string   `json:"name"`
	NodeCount int      `json:"nodeCount"`
	EdgeCount int      `json:"edgeCount"`
	TopNodes  []string `json:"topNodes"`
}

// CodeGraphSummary is the complete persisted and API-served Code Knowledge Graph model.
type CodeGraphSummary struct {
	RootPath              string           `json:"rootPath"`
	LayerID               string           `json:"layerId,omitempty"`
	LayerName             string           `json:"layerName,omitempty"`
	GeneratedAt           time.Time        `json:"generatedAt"`
	FileCount             int              `json:"fileCount"`
	NodeCount             int              `json:"nodeCount"`
	EdgeCount             int              `json:"edgeCount"`
	SubsystemCount        int              `json:"subsystemCount"`
	Languages             map[string]int   `json:"languages"`
	Subsystems            []GraphSubsystem `json:"subsystems"`
	GodNodes              []GraphNode      `json:"godNodes"`
	Nodes                 []GraphNode      `json:"nodes"`
	Edges                 []GraphEdge      `json:"edges"`
	ReportPath            string           `json:"reportPath,omitempty"`
	GraphPath             string           `json:"graphPath,omitempty"`
	EstimatedTokenSavings string           `json:"estimatedTokenSavings"`
	BuildStats            *BuildStats      `json:"buildStats,omitempty"`
	Analytics             *GraphAnalytics  `json:"analytics,omitempty"`
}

// GraphQueryResult returns nodes matching a query plus 1-hop neighborhood and a prompt-ready snippet.
type GraphQueryResult struct {
	Query          string      `json:"query"`
	MatchedNodes   []GraphNode `json:"matchedNodes"`
	RelatedEdges   []GraphEdge `json:"relatedEdges"`
	ContextSnippet string      `json:"contextSnippet"`
}

// GraphPathResult describes the shortest dependency path between two nodes.
type GraphPathResult struct {
	From  string      `json:"from"`
	To    string      `json:"to"`
	Found bool        `json:"found"`
	Hops  int         `json:"hops"`
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

// GraphNodeExplain provides full incoming/outgoing edge and neighbor context for a single node.
type GraphNodeExplain struct {
	Node      GraphNode   `json:"node"`
	Incoming  []GraphEdge `json:"incoming"`
	Outgoing  []GraphEdge `json:"outgoing"`
	Neighbors []GraphNode `json:"neighbors"`
}

// WriteArtifacts persists .zenit-graph/graph.json and .zenit-graph/GRAPH_REPORT.md atomically.
func WriteArtifacts(rootPath string, g *CodeGraphSummary) (graphPath, reportPath string, err error) {
	if g == nil {
		return "", "", errors.New("code graph summary is nil")
	}
	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" {
		return "", "", errors.New("rootPath must not be empty")
	}
	if isProtectedCodegraphPath(cleanRoot) {
		return "", "", config.ErrProtectedPath
	}

	dir := filepath.Join(cleanRoot, graphDirName)
	if config.IsProtectedPath(dir) {
		return "", "", config.ErrProtectedPath
	}
	root, err := os.OpenRoot(cleanRoot)
	if err != nil {
		return "", "", fmt.Errorf("open root %s: %w", cleanRoot, err)
	}
	defer root.Close()
	if err := root.Mkdir(graphDirName, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", "", fmt.Errorf("create %s: %w", graphDirName, err)
	}

	graphPath = filepath.Join(dir, graphJSONName)
	reportPath = filepath.Join(dir, graphReportName)
	g.GraphPath = graphPath
	g.ReportPath = reportPath
	normalizeGraphSlices(g)

	rawJSON, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return "", "", fmt.Errorf("marshal graph.json: %w", err)
	}
	rawJSON = append(rawJSON, '\n')
	if err := writeFileAtomic(graphPath, rawJSON, 0o644); err != nil {
		return "", "", fmt.Errorf("write graph.json: %w", err)
	}

	reportMD := renderGraphReportMarkdown(g)
	if err := writeFileAtomic(reportPath, []byte(reportMD), 0o644); err != nil {
		return "", "", fmt.Errorf("write GRAPH_REPORT.md: %w", err)
	}

	return graphPath, reportPath, nil
}

// LoadOrBuild loads an existing .zenit-graph/graph.json or builds and writes a fresh graph if missing.
func LoadOrBuild(rootPath string) (*CodeGraphSummary, error) {
	if g, err := loadGraphIfExists(rootPath); err == nil && g != nil {
		return g, nil
	}
	g, err := BuildGraph(rootPath)
	if err != nil {
		return nil, err
	}
	if _, _, err := WriteArtifacts(rootPath, g); err != nil {
		return nil, err
	}
	return g, nil
}

func loadGraphIfExists(rootPath string) (*CodeGraphSummary, error) {
	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" || isProtectedCodegraphPath(cleanRoot) {
		return nil, os.ErrNotExist
	}
	graphPath := filepath.Join(cleanRoot, graphDirName, graphJSONName)
	raw, err := fsutil.ReadFileInRoot(cleanRoot, filepath.Join(graphDirName, graphJSONName), 0)
	if err != nil {
		return nil, err
	}
	var g CodeGraphSummary
	if err := json.Unmarshal(raw, &g); err != nil {
		return nil, err
	}
	if g.GraphPath == "" {
		g.GraphPath = graphPath
	}
	if g.ReportPath == "" {
		g.ReportPath = filepath.Join(cleanRoot, graphDirName, graphReportName)
	}
	normalizeGraphSlices(&g)
	return &g, nil
}

func normalizeGraphSlices(g *CodeGraphSummary) {
	if g.Languages == nil {
		g.Languages = map[string]int{}
	}
	if g.Subsystems == nil {
		g.Subsystems = []GraphSubsystem{}
	}
	for i := range g.Subsystems {
		if g.Subsystems[i].TopNodes == nil {
			g.Subsystems[i].TopNodes = []string{}
		}
	}
	if g.GodNodes == nil {
		g.GodNodes = []GraphNode{}
	}
	if g.Nodes == nil {
		g.Nodes = []GraphNode{}
	}
	if g.Edges == nil {
		g.Edges = []GraphEdge{}
	}
	if g.Analytics != nil {
		if g.Analytics.Cycles == nil {
			g.Analytics.Cycles = []DependencyCycle{}
		}
		for i := range g.Analytics.Cycles {
			if g.Analytics.Cycles[i].Nodes == nil {
				g.Analytics.Cycles[i].Nodes = []string{}
			}
		}
		if g.Analytics.Subsystems == nil {
			g.Analytics.Subsystems = []SubsystemMetric{}
		}
		if g.Analytics.Orphans == nil {
			g.Analytics.Orphans = []OrphanCandidate{}
		}
		if g.Analytics.TopPageRank == nil {
			g.Analytics.TopPageRank = []GraphNode{}
		}
		if g.Analytics.Hotspots == nil {
			g.Analytics.Hotspots = []GitHotspot{}
		}
		if g.Analytics.CoChanges == nil {
			g.Analytics.CoChanges = []CoChangePair{}
		}
		if g.Analytics.Findings == nil {
			g.Analytics.Findings = []ArchitectureFinding{}
		}
	}
}

func appendUnique(list []string, item string) []string {
	for _, existing := range list {
		if existing == item {
			return list
		}
	}
	return append(list, item)
}

// isProtectedCodegraphPath checks both full path and basename against config.IsProtectedPath
// so directory roots ending directly with /.git (without trailing slash) are also rejected.
func isProtectedCodegraphPath(p string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return false
	}
	if config.IsProtectedPath(trimmed) {
		return true
	}
	base := filepath.Base(filepath.Clean(trimmed))
	if base != "" && base != "." && base != "/" {
		return config.IsProtectedPath(base)
	}
	return false
}

func writeFileAtomic(target string, data []byte, perm os.FileMode) error {
	if isProtectedCodegraphPath(target) {
		return config.ErrProtectedPath
	}
	return writeFileAtomicRaw(target, data, perm)
}

func writeFileAtomicRaw(target string, data []byte, perm os.FileMode) error {
	return fsutil.WriteFileAtomicNoSync(target, data, perm)
}
