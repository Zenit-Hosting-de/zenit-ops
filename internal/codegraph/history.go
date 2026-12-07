package codegraph

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	historyFileName     = "history.jsonl"
	maxHistoryPoints    = 100
	defaultHistoryLimit = 30
	historyGitTimeout   = 1500 * time.Millisecond
	maxHistoryTopHubs   = 5
)

var historyFileLocks sync.Map // canonicalPathKey -> *sync.Mutex

func lockHistoryFile(key string) *sync.Mutex {
	if existing, ok := historyFileLocks.Load(key); ok {
		return existing.(*sync.Mutex)
	}
	mu := &sync.Mutex{}
	actual, _ := historyFileLocks.LoadOrStore(key, mu)
	return actual.(*sync.Mutex)
}

func emptyHistoryReport() GraphHistoryReport {
	return GraphHistoryReport{
		Points: []GraphHistoryPoint{},
		Delta: GraphHistoryDelta{
			HasBaseline: false,
			NewHubs:     []string{},
			Trend:       "stable",
			Summary:     "Noch kein Vergleichs-Checkpoint vorhanden.",
		},
	}
}

// BuildHistoryPoint constructs a lightweight architecture telemetry checkpoint from a CodeGraphSummary.
// Git HEAD SHA (8-char short) and branch are resolved best-effort with a 1.5s timeout and remain empty
// for non-git directories.
func BuildHistoryPoint(rootPath string, g *CodeGraphSummary) GraphHistoryPoint {
	ts := time.Now().UTC()
	if g != nil && !g.GeneratedAt.IsZero() {
		ts = g.GeneratedAt.UTC()
	}

	headSHA, branch := resolveHistoryGitHead(rootPath)
	pt := GraphHistoryPoint{
		Timestamp: ts,
		HeadSHA:   headSHA,
		Branch:    branch,
	}
	if g == nil {
		return pt
	}

	pt.FileCount = g.FileCount
	pt.NodeCount = g.NodeCount
	pt.EdgeCount = g.EdgeCount
	pt.SubsystemCount = g.SubsystemCount

	if g.Analytics != nil {
		pt.HealthScore = g.Analytics.HealthScore
		pt.HealthGrade = g.Analytics.HealthGrade
		pt.CycleCount = g.Analytics.CycleCount
		pt.OrphanCount = len(g.Analytics.Orphans)
		pt.HotspotCount = len(g.Analytics.Hotspots)
		pt.TestCoverageHint = g.Analytics.TestCoverageHint
	}

	if g.BuildStats != nil {
		pt.BuildMs = g.BuildStats.DurationMs
		pt.CacheHitRate = g.BuildStats.CacheHitRate
	}

	if len(g.GodNodes) > 0 {
		hubs := make([]string, 0, min(maxHistoryTopHubs, len(g.GodNodes)))
		seen := make(map[string]struct{}, maxHistoryTopHubs)
		for _, gn := range g.GodNodes {
			id := strings.TrimSpace(gn.ID)
			if id == "" {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			hubs = append(hubs, id)
			if len(hubs) >= maxHistoryTopHubs {
				break
			}
		}
		if len(hubs) > 0 {
			pt.TopHubIDs = hubs
		}
	}

	return pt
}

// RecordHistoryPoint appends a timestamped architecture checkpoint to <rootPath>/.zenit-graph/history.jsonl.
// Identical consecutive checkpoints (same HeadSHA, FileCount, NodeCount, EdgeCount, HealthScore, CycleCount)
// are deduplicated without writing. Enforces protected path restrictions and caps history at 100 entries.
func RecordHistoryPoint(rootPath string, g *CodeGraphSummary) (GraphHistoryPoint, error) {
	if g == nil {
		return GraphHistoryPoint{}, errors.New("graph summary must not be nil")
	}

	cleanRoot, key, err := normalizeHistoryRoot(rootPath)
	if err != nil {
		return GraphHistoryPoint{}, err
	}

	dir := filepath.Join(cleanRoot, graphDirName)
	target := filepath.Join(dir, historyFileName)
	if config.IsProtectedPath(dir) || config.IsProtectedPath(target) {
		return GraphHistoryPoint{}, config.ErrProtectedPath
	}

	pt := BuildHistoryPoint(cleanRoot, g)

	mu := lockHistoryFile(key)
	mu.Lock()
	defer mu.Unlock()

	existing := readHistoryFile(target)
	if len(existing) > 0 {
		last := existing[len(existing)-1]
		if isSameHistoryCheckpoint(last, pt) {
			return last, nil
		}
	}

	existing = append(existing, pt)
	if len(existing) > maxHistoryPoints {
		existing = existing[len(existing)-maxHistoryPoints:]
	}

	if err := mkdirInRepo(cleanRoot, dir); err != nil {
		return GraphHistoryPoint{}, err
	}

	var buf bytes.Buffer
	for _, entry := range existing {
		line, mErr := json.Marshal(entry)
		if mErr != nil {
			return GraphHistoryPoint{}, mErr
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}

	if err := writeFileAtomic(target, buf.Bytes(), 0o644); err != nil {
		return GraphHistoryPoint{}, err
	}

	return pt, nil
}

// DiffHistoryPoints computes structural deltas, newly emerged architectural hubs, trend classification,
// and a crisp German summary comparing two chronological architecture checkpoints.
func DiffHistoryPoints(before, after GraphHistoryPoint) GraphHistoryDelta {
	delta := GraphHistoryDelta{
		HasBaseline:     true,
		FromSHA:         before.HeadSHA,
		ToSHA:           after.HeadSHA,
		FilesDelta:      after.FileCount - before.FileCount,
		NodesDelta:      after.NodeCount - before.NodeCount,
		EdgesDelta:      after.EdgeCount - before.EdgeCount,
		HealthDelta:     after.HealthScore - before.HealthScore,
		CyclesDelta:     after.CycleCount - before.CycleCount,
		OrphansDelta:    after.OrphanCount - before.OrphanCount,
		ViolationsDelta: after.ViolationCount - before.ViolationCount,
		NewHubs:         []string{},
	}

	beforeHubs := make(map[string]struct{}, len(before.TopHubIDs))
	for _, id := range before.TopHubIDs {
		if id != "" {
			beforeHubs[id] = struct{}{}
		}
	}
	seenNew := make(map[string]struct{}, len(after.TopHubIDs))
	for _, id := range after.TopHubIDs {
		if id == "" {
			continue
		}
		if _, existed := beforeHubs[id]; existed {
			continue
		}
		if _, dup := seenNew[id]; dup {
			continue
		}
		seenNew[id] = struct{}{}
		delta.NewHubs = append(delta.NewHubs, id)
	}

	worse := delta.HealthDelta < 0 || delta.CyclesDelta > 0 || delta.ViolationsDelta > 0
	better := delta.HealthDelta > 0 || delta.CyclesDelta < 0 || delta.ViolationsDelta < 0

	switch {
	case better && !worse:
		delta.Trend = "improving"
	case worse:
		delta.Trend = "degrading"
	default:
		delta.Trend = "stable"
	}

	delta.Summary = formatHistoryDeltaSummary(delta)
	return delta
}

// LoadHistory reads chronological architecture checkpoints from <rootPath>/.zenit-graph/history.jsonl,
// tolerating missing files and corrupt lines gracefully. Returns at most limit checkpoints (default 30, max 100),
// the latest checkpoint, and the delta between the previous and latest checkpoints when >= 2 exist.
func LoadHistory(rootPath string, limit int) GraphHistoryReport {
	report := emptyHistoryReport()

	if limit <= 0 {
		limit = defaultHistoryLimit
	}
	if limit > maxHistoryPoints {
		limit = maxHistoryPoints
	}

	cleanRoot, _, err := normalizeHistoryRoot(rootPath)
	if err != nil {
		return report
	}

	target := filepath.Join(cleanRoot, graphDirName, historyFileName)
	if config.IsProtectedPath(target) {
		return report
	}

	points := readHistoryFile(target)
	if len(points) > limit {
		points = points[len(points)-limit:]
	}
	if points == nil {
		points = []GraphHistoryPoint{}
	}

	report.Points = points
	if len(points) >= 1 {
		latest := points[len(points)-1]
		report.Latest = &latest
	}
	if len(points) >= 2 {
		report.Delta = DiffHistoryPoints(points[len(points)-2], points[len(points)-1])
	}

	return report
}

func isSameHistoryCheckpoint(a, b GraphHistoryPoint) bool {
	return a.HeadSHA == b.HeadSHA &&
		a.FileCount == b.FileCount &&
		a.NodeCount == b.NodeCount &&
		a.EdgeCount == b.EdgeCount &&
		a.HealthScore == b.HealthScore &&
		a.CycleCount == b.CycleCount
}

func normalizeHistoryRoot(rootPath string) (cleanRoot string, key string, err error) {
	trimmed := strings.TrimSpace(rootPath)
	if trimmed == "" {
		return "", "", errors.New("rootPath must not be empty")
	}
	if isProtectedCodegraphPath(trimmed) {
		return "", "", config.ErrProtectedPath
	}
	cleanRoot, key, err = normalizeEngineRoot(trimmed)
	if err != nil {
		return "", "", err
	}
	// Guard against paths ending directly with a protected directory (e.g. /.git).
	if isProtectedCodegraphPath(cleanRoot) || config.IsProtectedPath(filepath.Join(cleanRoot, graphDirName)) {
		return "", "", config.ErrProtectedPath
	}
	return cleanRoot, key, nil
}

func readHistoryFile(target string) []GraphHistoryPoint {
	f, err := os.Open(target)
	if err != nil {
		return []GraphHistoryPoint{}
	}
	defer f.Close()

	points := make([]GraphHistoryPoint, 0, 16)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var pt GraphHistoryPoint
		if err := json.Unmarshal([]byte(line), &pt); err != nil {
			continue
		}
		points = append(points, pt)
	}
	return points
}

func resolveHistoryGitHead(rootPath string) (headSHA string, branch string) {
	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" || cleanRoot == "." || isProtectedCodegraphPath(cleanRoot) {
		return "", ""
	}
	if info, err := os.Stat(cleanRoot); err != nil || !info.IsDir() {
		return "", ""
	}

	ctx, cancel := context.WithTimeout(context.Background(), historyGitTimeout)
	defer cancel()

	shaCmd := exec.CommandContext(ctx, "git", "-C", cleanRoot, "rev-parse", "HEAD")
	if out, err := shaCmd.Output(); err == nil {
		sha := strings.TrimSpace(string(out))
		if len(sha) > 8 {
			sha = sha[:8]
		}
		headSHA = sha
	}
	if headSHA == "" {
		return "", ""
	}

	branchCmd := exec.CommandContext(ctx, "git", "-C", cleanRoot, "rev-parse", "--abbrev-ref", "HEAD")
	if out, err := branchCmd.Output(); err == nil {
		branch = strings.TrimSpace(string(out))
	}

	return headSHA, branch
}

func formatHistoryDeltaSummary(d GraphHistoryDelta) string {
	var headline string
	switch d.Trend {
	case "improving":
		headline = "Architektur verbessert sich"
	case "degrading":
		headline = "Architektur verschlechtert sich"
	default:
		headline = "Architektur stabil"
	}

	parts := make([]string, 0, 7)
	if d.HealthDelta != 0 {
		parts = append(parts, fmt.Sprintf("Health %+d", d.HealthDelta))
	}
	if d.CyclesDelta != 0 {
		parts = append(parts, fmt.Sprintf("Zyklen %+d", d.CyclesDelta))
	}
	if d.ViolationsDelta != 0 {
		parts = append(parts, fmt.Sprintf("Regelverstöße %+d", d.ViolationsDelta))
	}
	if d.OrphansDelta != 0 {
		parts = append(parts, fmt.Sprintf("Orphans %+d", d.OrphansDelta))
	}
	if d.FilesDelta != 0 {
		parts = append(parts, fmt.Sprintf("Dateien %+d", d.FilesDelta))
	}
	if d.NodesDelta != 0 {
		parts = append(parts, fmt.Sprintf("Knoten %+d", d.NodesDelta))
	}
	if d.EdgesDelta != 0 {
		parts = append(parts, fmt.Sprintf("Kanten %+d", d.EdgesDelta))
	}
	if len(d.NewHubs) > 0 {
		parts = append(parts, fmt.Sprintf("Neue Hubs: %s", strings.Join(d.NewHubs, ", ")))
	}

	if len(parts) == 0 {
		return headline + " (keine strukturellen Änderungen seit letztem Checkpoint)."
	}
	return fmt.Sprintf("%s (%s).", headline, strings.Join(parts, ", "))
}
