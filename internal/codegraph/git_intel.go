package codegraph

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	gitIntelCacheFile       = "git_intel.json"
	gitIntelDefaultCommits  = 200
	gitIntelHeadTimeout     = 2 * time.Second
	gitIntelLogTimeout      = 5 * time.Second
	gitIntelMinCoFiles      = 2
	gitIntelMaxCoFiles      = 15
	gitIntelMinCoCommits    = 2
	gitIntelMinCoConfidence = 0.4
	gitIntelMaxCoPairs      = 40
	gitIntelMaxHotspots     = 15
	gitIntelMaxCoEdges      = 25
	gitIntelMinEdgeConf     = 0.5
)

// GitFileStat captures commit frequency, contributor breadth, and recency for a single repository file.
type GitFileStat struct {
	Commits     int       `json:"commits"`
	Authors     int       `json:"authors"`
	LastChanged time.Time `json:"lastChanged,omitempty"`
}

// GitIntel holds cached Git churn statistics and temporal co-change pairs for a repository.
type GitIntel struct {
	HeadSHA    string                 `json:"headSha"`
	FileStats  map[string]GitFileStat `json:"fileStats"`
	CoChanges  []CoChangePair         `json:"coChanges"`
	DurationMs int64                  `json:"durationMs"`
}

// CollectGitIntel inspects local Git history (with HEAD-SHA caching in .zenit-graph/git_intel.json)
// to compute per-file churn and temporal co-change pairs. Never errors or panics if git is absent or
// rootPath is not a git repository.
func CollectGitIntel(rootPath string, maxCommits int) GitIntel {
	start := time.Now()
	empty := GitIntel{
		FileStats: map[string]GitFileStat{},
		CoChanges: []CoChangePair{},
	}

	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" || cleanRoot == "." || config.IsProtectedClaudePath(cleanRoot) {
		return empty
	}
	if maxCommits <= 0 {
		maxCommits = gitIntelDefaultCommits
	}

	headSHA, ok := gitIntelHeadSHA(cleanRoot)
	if !ok || headSHA == "" {
		return empty
	}

	cachePath := filepath.Join(cleanRoot, graphDirName, gitIntelCacheFile)
	if cached, hit := gitIntelLoadCache(cachePath, headSHA); hit {
		cached.DurationMs = time.Since(start).Milliseconds()
		return cached
	}

	logOut, ok := gitIntelRunLog(cleanRoot, maxCommits)
	if !ok {
		return empty
	}

	fileStats, coChanges := gitIntelParseLog(logOut)
	intel := GitIntel{
		HeadSHA:    headSHA,
		FileStats:  fileStats,
		CoChanges:  coChanges,
		DurationMs: time.Since(start).Milliseconds(),
	}

	gitIntelSaveCache(cleanRoot, cachePath, intel)
	return intel
}

// ApplyGitIntel annotates graph nodes with Git churn metrics, computes ranked architectural hotspots,
// evaluates HasCodeEdge on temporal co-change pairs, and injects high-confidence CO_CHANGES_WITH edges.
func ApplyGitIntel(g *CodeGraphSummary, intel GitIntel) ([]GitHotspot, []CoChangePair) {
	if g == nil {
		return []GitHotspot{}, []CoChangePair{}
	}

	nodeIdxByPath := make(map[string]int, len(g.Nodes))
	nodeIdxByID := make(map[string]int, len(g.Nodes))
	for i, n := range g.Nodes {
		nodeIdxByID[n.ID] = i
		if n.Kind == "route" || n.Kind == "package" {
			continue
		}
		normID := gitIntelNormalizePath(n.ID)
		if normID != "" {
			nodeIdxByPath[normID] = i
		}
		if n.File != "" {
			normFile := gitIntelNormalizePath(n.File)
			if normFile != "" {
				if _, exists := nodeIdxByPath[normFile]; !exists {
					nodeIdxByPath[normFile] = i
				}
			}
		}
	}

	lastChangedByID := make(map[string]time.Time, len(intel.FileStats))
	for rawFile, stat := range intel.FileStats {
		norm := gitIntelNormalizePath(rawFile)
		if norm == "" || config.IsProtectedClaudePath(norm) {
			continue
		}
		idx, ok := nodeIdxByPath[norm]
		if !ok {
			continue
		}
		g.Nodes[idx].CommitCount = stat.Commits
		g.Nodes[idx].AuthorCount = stat.Authors
		if !stat.LastChanged.IsZero() {
			lastChangedByID[g.Nodes[idx].ID] = stat.LastChanged
		}
	}

	// Build direct code-edge and existing CO_CHANGES_WITH lookup tables (undirected pairs).
	type nodePair struct{ a, b string }
	canonPair := func(a, b string) nodePair {
		if a > b {
			return nodePair{a: b, b: a}
		}
		return nodePair{a: a, b: b}
	}

	codeEdgePairs := make(map[nodePair]bool, len(g.Edges))
	coChangeEdgePairs := make(map[nodePair]bool)
	for _, e := range g.Edges {
		p := canonPair(e.From, e.To)
		if e.Relation == "CO_CHANGES_WITH" {
			coChangeEdgePairs[p] = true
		} else {
			codeEdgePairs[p] = true
		}
	}

	outCoChanges := make([]CoChangePair, 0, len(intel.CoChanges))
	addedCoEdges := 0
	for _, pair := range intel.CoChanges {
		fileA := gitIntelNormalizePath(pair.FileA)
		fileB := gitIntelNormalizePath(pair.FileB)
		if fileA == "" || fileB == "" || fileA == fileB {
			continue
		}
		if config.IsProtectedClaudePath(fileA) || config.IsProtectedClaudePath(fileB) {
			continue
		}

		idxA, okA := nodeIdxByPath[fileA]
		idxB, okB := nodeIdxByPath[fileB]

		enriched := pair
		enriched.FileA = fileA
		enriched.FileB = fileB
		if okA && okB {
			idA := g.Nodes[idxA].ID
			idB := g.Nodes[idxB].ID
			p := canonPair(idA, idB)
			enriched.HasCodeEdge = codeEdgePairs[p]

			if enriched.Confidence >= gitIntelMinEdgeConf &&
				enriched.CoCommits >= gitIntelMinCoCommits &&
				addedCoEdges < gitIntelMaxCoEdges &&
				idA != idB &&
				!coChangeEdgePairs[p] {
				g.Edges = append(g.Edges, GraphEdge{
					From:       idA,
					To:         idB,
					Relation:   "CO_CHANGES_WITH",
					Confidence: "INFERRED",
					Weight:     enriched.Confidence,
				})
				coChangeEdgePairs[p] = true
				g.Nodes[idxA].OutDegree++
				g.Nodes[idxA].Degree = g.Nodes[idxA].InDegree + g.Nodes[idxA].OutDegree
				g.Nodes[idxB].InDegree++
				g.Nodes[idxB].Degree = g.Nodes[idxB].InDegree + g.Nodes[idxB].OutDegree
				addedCoEdges++
			}
		}
		outCoChanges = append(outCoChanges, enriched)
	}
	if addedCoEdges > 0 {
		g.EdgeCount = len(g.Edges)
	}

	// Sync updated churn/degree fields onto GodNodes if already populated.
	for i, gn := range g.GodNodes {
		if idx, ok := nodeIdxByID[gn.ID]; ok {
			g.GodNodes[i].CommitCount = g.Nodes[idx].CommitCount
			g.GodNodes[i].AuthorCount = g.Nodes[idx].AuthorCount
			g.GodNodes[i].InDegree = g.Nodes[idx].InDegree
			g.GodNodes[i].OutDegree = g.Nodes[idx].OutDegree
			g.GodNodes[i].Degree = g.Nodes[idx].Degree
		}
	}

	// Compute architectural hotspots for file nodes with CommitCount >= 2.
	var candidates []GraphNode
	maxCommits := 0
	maxPR := 0.0
	maxDeg := 0
	for _, n := range g.Nodes {
		if n.PageRank > maxPR {
			maxPR = n.PageRank
		}
		if n.Degree > maxDeg {
			maxDeg = n.Degree
		}
		if n.Kind == "route" || n.Kind == "package" {
			continue
		}
		if n.CommitCount >= 2 {
			candidates = append(candidates, n)
			if n.CommitCount > maxCommits {
				maxCommits = n.CommitCount
			}
		}
	}

	if len(candidates) == 0 {
		return []GitHotspot{}, outCoChanges
	}

	commitValues := make([]float64, len(candidates))
	centralityValues := make([]float64, len(candidates))
	for i, n := range candidates {
		commitValues[i] = float64(n.CommitCount)
		centralityValues[i] = gitIntelRawCentrality(n, maxPR, maxDeg)
	}

	hotspots := make([]GitHotspot, 0, len(candidates))
	for i, n := range candidates {
		commitRatio := float64(n.CommitCount) / float64(maxCommits)
		commitRank := gitIntelPercentileRank(commitValues[i], commitValues)
		churnComponent := 0.5*commitRatio + 0.5*commitRank

		centralityComponent := 0.5
		if maxPR > 0 || maxDeg > 0 {
			centRank := gitIntelPercentileRank(centralityValues[i], centralityValues)
			centralityComponent = 0.5*centralityValues[i] + 0.5*centRank
		}

		score := (0.55*churnComponent + 0.45*centralityComponent) * 100.0
		if score < 0 {
			score = 0
		}
		if score > 100 {
			score = 100
		}
		score = math.Round(score*10) / 10

		risk := "medium"
		switch {
		case score >= 75:
			risk = "critical"
		case score >= 50:
			risk = "high"
		case score >= 25:
			risk = "medium"
		default:
			risk = "medium"
		}

		file := n.File
		if file == "" {
			file = n.ID
		}
		hotspots = append(hotspots, GitHotspot{
			NodeID:       n.ID,
			File:         file,
			Subsystem:    n.Subsystem,
			CommitCount:  n.CommitCount,
			AuthorCount:  n.AuthorCount,
			PageRank:     n.PageRank,
			Degree:       n.Degree,
			HotspotScore: score,
			RiskLevel:    risk,
			LastChanged:  lastChangedByID[n.ID],
		})
	}

	sort.Slice(hotspots, func(i, j int) bool {
		if hotspots[i].HotspotScore != hotspots[j].HotspotScore {
			return hotspots[i].HotspotScore > hotspots[j].HotspotScore
		}
		if hotspots[i].CommitCount != hotspots[j].CommitCount {
			return hotspots[i].CommitCount > hotspots[j].CommitCount
		}
		if hotspots[i].Degree != hotspots[j].Degree {
			return hotspots[i].Degree > hotspots[j].Degree
		}
		return hotspots[i].NodeID < hotspots[j].NodeID
	})

	if len(hotspots) > gitIntelMaxHotspots {
		hotspots = hotspots[:gitIntelMaxHotspots]
	}

	return hotspots, outCoChanges
}

func gitIntelHeadSHA(rootPath string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), gitIntelHeadTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "-C", rootPath, "rev-parse", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	sha := strings.TrimSpace(string(out))
	if sha == "" {
		return "", false
	}
	return sha, true
}

func gitIntelRunLog(rootPath string, maxCommits int) ([]byte, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), gitIntelLogTimeout)
	defer cancel()

	cmd := exec.CommandContext(
		ctx,
		"git",
		"-C", rootPath,
		"-c", "core.quotepath=false",
		"log",
		"-n", strconv.Itoa(maxCommits),
		"--name-only",
		"--pretty=format:COMMIT|%an|%at",
	)
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}
	return out, true
}

func gitIntelLoadCache(cachePath, headSHA string) (GitIntel, bool) {
	if config.IsProtectedClaudePath(cachePath) {
		return GitIntel{}, false
	}
	raw, err := os.ReadFile(cachePath)
	if err != nil {
		return GitIntel{}, false
	}
	var cached GitIntel
	if err := json.Unmarshal(raw, &cached); err != nil {
		return GitIntel{}, false
	}
	if cached.HeadSHA == "" || cached.HeadSHA != headSHA {
		return GitIntel{}, false
	}
	if cached.FileStats == nil {
		cached.FileStats = map[string]GitFileStat{}
	}
	if cached.CoChanges == nil {
		cached.CoChanges = []CoChangePair{}
	}
	return cached, true
}

func gitIntelSaveCache(rootPath, cachePath string, intel GitIntel) {
	dir := filepath.Join(rootPath, graphDirName)
	if config.IsProtectedClaudePath(dir) || config.IsProtectedClaudePath(cachePath) {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	raw, err := json.MarshalIndent(intel, "", "  ")
	if err != nil {
		return
	}
	raw = append(raw, '\n')
	_ = writeFileAtomic(cachePath, raw, 0o644)
}

func gitIntelParseLog(raw []byte) (map[string]GitFileStat, []CoChangePair) {
	stats := make(map[string]GitFileStat)
	authorsByFile := make(map[string]map[string]struct{})
	type filePair struct{ a, b string }
	pairCounts := make(map[filePair]int)

	var (
		inCommit    bool
		currAuthor  string
		currTime    time.Time
		commitFiles map[string]struct{}
	)

	flushCommit := func() {
		if !inCommit || len(commitFiles) == 0 {
			return
		}
		files := make([]string, 0, len(commitFiles))
		for f := range commitFiles {
			files = append(files, f)
			st := stats[f]
			st.Commits++
			if !currTime.IsZero() && currTime.After(st.LastChanged) {
				st.LastChanged = currTime
			}
			stats[f] = st

			if currAuthor != "" {
				set, ok := authorsByFile[f]
				if !ok {
					set = make(map[string]struct{})
					authorsByFile[f] = set
				}
				set[currAuthor] = struct{}{}
			}
		}

		if len(files) >= gitIntelMinCoFiles && len(files) <= gitIntelMaxCoFiles {
			sort.Strings(files)
			for i := 0; i < len(files); i++ {
				for j := i + 1; j < len(files); j++ {
					pairCounts[filePair{a: files[i], b: files[j]}]++
				}
			}
		}
	}

	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "COMMIT|") {
			flushCommit()
			inCommit = true
			commitFiles = make(map[string]struct{})
			currAuthor = ""
			currTime = time.Time{}

			rest := strings.TrimPrefix(line, "COMMIT|")
			if sep := strings.LastIndexByte(rest, '|'); sep >= 0 {
				currAuthor = strings.TrimSpace(rest[:sep])
				if tsSec, err := strconv.ParseInt(strings.TrimSpace(rest[sep+1:]), 10, 64); err == nil && tsSec > 0 {
					currTime = time.Unix(tsSec, 0).UTC()
				}
			} else {
				currAuthor = strings.TrimSpace(rest)
			}
			continue
		}
		if !inCommit {
			continue
		}
		norm := gitIntelNormalizePath(line)
		if norm == "" || config.IsProtectedClaudePath(norm) {
			continue
		}
		if norm == graphDirName || strings.HasPrefix(norm, graphDirName+"/") {
			continue
		}
		commitFiles[norm] = struct{}{}
	}
	flushCommit()

	for f, st := range stats {
		st.Authors = len(authorsByFile[f])
		stats[f] = st
	}

	coChanges := make([]CoChangePair, 0)
	for p, coCount := range pairCounts {
		if coCount < gitIntelMinCoCommits {
			continue
		}
		minCommits := min(stats[p.a].Commits, stats[p.b].Commits)
		if minCommits <= 0 {
			continue
		}
		conf := float64(coCount) / float64(minCommits)
		if conf > 1.0 {
			conf = 1.0
		}
		if conf < gitIntelMinCoConfidence {
			continue
		}
		coChanges = append(coChanges, CoChangePair{
			FileA:      p.a,
			FileB:      p.b,
			CoCommits:  coCount,
			Confidence: math.Round(conf*1000) / 1000,
		})
	}

	sort.Slice(coChanges, func(i, j int) bool {
		if coChanges[i].CoCommits != coChanges[j].CoCommits {
			return coChanges[i].CoCommits > coChanges[j].CoCommits
		}
		if coChanges[i].Confidence != coChanges[j].Confidence {
			return coChanges[i].Confidence > coChanges[j].Confidence
		}
		if coChanges[i].FileA != coChanges[j].FileA {
			return coChanges[i].FileA < coChanges[j].FileA
		}
		return coChanges[i].FileB < coChanges[j].FileB
	})

	if len(coChanges) > gitIntelMaxCoPairs {
		coChanges = coChanges[:gitIntelMaxCoPairs]
	}

	return stats, coChanges
}

func gitIntelNormalizePath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.Trim(p, `"`)
	if p == "" {
		return ""
	}
	p = filepath.ToSlash(p)
	p = strings.TrimPrefix(p, "./")
	return p
}

func gitIntelRawCentrality(n GraphNode, maxPR float64, maxDeg int) float64 {
	var prNorm, degNorm float64
	if maxPR > 0 {
		prNorm = n.PageRank / maxPR
	}
	if maxDeg > 0 {
		degNorm = float64(n.Degree) / float64(maxDeg)
	}
	switch {
	case maxPR > 0 && maxDeg > 0:
		return 0.6*prNorm + 0.4*degNorm
	case maxPR > 0:
		return prNorm
	case maxDeg > 0:
		return degNorm
	default:
		return 0.5
	}
}

func gitIntelPercentileRank(val float64, all []float64) float64 {
	if len(all) == 0 {
		return 0
	}
	le := 0
	for _, v := range all {
		if v <= val {
			le++
		}
	}
	return float64(le) / float64(len(all))
}
