package codegraph

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	readyRepoScoreThreshold = 80
	maxWorkspaceWorkers     = 4
)

// LayerAuditEntry binds a workspace layer definition to its repository readiness audit.
type LayerAuditEntry struct {
	LayerID   string          `json:"layerId"`
	LayerName string          `json:"layerName"`
	Role      string          `json:"role,omitempty"`
	RepoPath  string          `json:"repoPath"`
	Audit     RepoAuditResult `json:"audit"`
}

// WorkspaceAuditReport aggregates AI-readiness audit scores across all unique repositories of a workspace.
type WorkspaceAuditReport struct {
	WorkspaceID   string            `json:"workspaceId"`
	WorkspaceName string            `json:"workspaceName"`
	AverageScore  int               `json:"averageScore"`
	Grade         string            `json:"grade"`
	TotalRepos    int               `json:"totalRepos"`
	ReadyRepos    int               `json:"readyRepos"` // score >= 80
	Layers        []LayerAuditEntry `json:"layers"`
}

// WorkspaceOptimizeReport summarizes a 1-click multi-repository optimization pass across a workspace.
type WorkspaceOptimizeReport struct {
	WorkspaceID        string               `json:"workspaceId"`
	WorkspaceName      string               `json:"workspaceName"`
	AverageScoreBefore int                  `json:"averageScoreBefore"`
	AverageScoreAfter  int                  `json:"averageScoreAfter"`
	GradeAfter         string               `json:"gradeAfter"`
	TotalCreated       int                  `json:"totalCreated"`
	TotalUpdated       int                  `json:"totalUpdated"`
	TotalNodes         int                  `json:"totalNodes"`
	TotalEdges         int                  `json:"totalEdges"`
	Results            []RepoOptimizeResult `json:"results"`
	Message            string               `json:"message"`
}

type workspaceRepoTarget struct {
	layerID   string
	layerName string
	role      string
	repoPath  string
}

// AuditWorkspace evaluates AI-readiness across all unique repositories in ws using bounded parallelism
// while preserving deterministic output order.
func AuditWorkspace(ws config.Workspace) WorkspaceAuditReport {
	targets := resolveWorkspaceTargets(ws)
	entries := make([]LayerAuditEntry, len(targets))

	if len(targets) > 0 {
		sem := make(chan struct{}, min(maxWorkspaceWorkers, len(targets)))
		var wg sync.WaitGroup
		for i, target := range targets {
			wg.Add(1)
			go func(idx int, t workspaceRepoTarget) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				entries[idx] = LayerAuditEntry{
					LayerID:   t.layerID,
					LayerName: t.layerName,
					Role:      t.role,
					RepoPath:  t.repoPath,
					Audit:     AuditRepo(ws.ID, t.layerID, t.repoPath),
				}
			}(i, target)
		}
		wg.Wait()
	}

	totalScore := 0
	readyCount := 0
	for _, entry := range entries {
		totalScore += entry.Audit.Score
		if entry.Audit.Score >= readyRepoScoreThreshold {
			readyCount++
		}
	}

	avgScore := 0
	if len(entries) > 0 {
		avgScore = int(math.Round(float64(totalScore) / float64(len(entries))))
	}

	return WorkspaceAuditReport{
		WorkspaceID:   ws.ID,
		WorkspaceName: ws.Name,
		AverageScore:  avgScore,
		Grade:         workspaceGradeForScore(avgScore),
		TotalRepos:    len(entries),
		ReadyRepos:    readyCount,
		Layers:        entries,
	}
}

// OptimizeWorkspace captures the pre-optimization readiness baseline, runs OptimizeRepo across every
// deduplicated repository target in parallel (preserving deterministic result order and never writing
// concurrently to the same repository), and returns the aggregated report.
func OptimizeWorkspace(ws config.Workspace, opts OptimizeOptions) (WorkspaceOptimizeReport, error) {
	before := AuditWorkspace(ws)
	targets := resolveWorkspaceTargets(ws)

	report := WorkspaceOptimizeReport{
		WorkspaceID:        ws.ID,
		WorkspaceName:      ws.Name,
		AverageScoreBefore: before.AverageScore,
		AverageScoreAfter:  before.AverageScore,
		GradeAfter:         before.Grade,
		Results:            []RepoOptimizeResult{},
	}

	if len(targets) == 0 {
		err := errors.New("kein gültiges Repository im Workspace konfiguriert")
		report.Message = "Multi-Repo-Optimierung abgebrochen: kein gültiges Repository gefunden."
		return report, err
	}

	rawResults := make([]RepoOptimizeResult, len(targets))
	rawErrs := make([]error, len(targets))

	sem := make(chan struct{}, min(maxWorkspaceWorkers, len(targets)))
	var wg sync.WaitGroup
	for i, target := range targets {
		wg.Add(1)
		go func(idx int, t workspaceRepoTarget) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			res, err := OptimizeRepo(ws.ID, t.layerID, t.repoPath, opts)
			rawResults[idx] = res
			if err != nil {
				rawErrs[idx] = fmt.Errorf("layer %s (%s): %w", t.layerID, t.repoPath, err)
			}
		}(i, target)
	}
	wg.Wait()

	var errs []error
	results := make([]RepoOptimizeResult, 0, len(targets))
	scoreAfterSum := 0
	scoreCount := 0

	for i, res := range rawResults {
		if rawErrs[i] != nil {
			errs = append(errs, rawErrs[i])
			if i < len(before.Layers) {
				scoreAfterSum += before.Layers[i].Audit.Score
				scoreCount++
			}
			continue
		}
		results = append(results, res)
		report.TotalCreated += len(res.Created)
		report.TotalUpdated += len(res.Updated)
		if res.Graph != nil {
			report.TotalNodes += res.Graph.NodeCount
			report.TotalEdges += res.Graph.EdgeCount
		}
		scoreAfterSum += res.Audit.Score
		scoreCount++
	}

	report.Results = results
	if scoreCount > 0 {
		report.AverageScoreAfter = int(math.Round(float64(scoreAfterSum) / float64(scoreCount)))
	}
	report.GradeAfter = workspaceGradeForScore(report.AverageScoreAfter)

	repoLabel := "Repositories"
	if len(targets) == 1 {
		repoLabel = "Repository"
	}

	if len(errs) > 0 {
		report.Message = fmt.Sprintf(
			"Multi-Repo-Optimierung teilweise abgeschlossen (%d/%d %s erfolgreich): Score %d -> %d/100 (Note %s), %d erstellt, %d aktualisiert.",
			len(results), len(targets), repoLabel,
			report.AverageScoreBefore, report.AverageScoreAfter, report.GradeAfter,
			report.TotalCreated, report.TotalUpdated,
		)
		return report, errors.Join(errs...)
	}

	report.Message = fmt.Sprintf(
		"Multi-Repo-Optimierung abgeschlossen (%d %s): Score %d -> %d/100 (Note %s) · %d erstellt, %d aktualisiert · Graph: %d Knoten, %d Kanten.",
		len(results), repoLabel,
		report.AverageScoreBefore, report.AverageScoreAfter, report.GradeAfter,
		report.TotalCreated, report.TotalUpdated, report.TotalNodes, report.TotalEdges,
	)
	return report, nil
}

func resolveWorkspaceTargets(ws config.Workspace) []workspaceRepoTarget {
	basePath := resolveRepoPath("", ws.Path)

	if len(ws.Layers) == 0 {
		if basePath == "" {
			return []workspaceRepoTarget{}
		}
		name := strings.TrimSpace(ws.Name)
		if name == "" {
			name = filepath.Base(basePath)
		}
		return []workspaceRepoTarget{
			{
				layerID:   "root",
				layerName: name,
				repoPath:  basePath,
			},
		}
	}

	hasConcrete := false
	for _, layer := range ws.Layers {
		if !isOrchestratorLayerRole(layer.Role) {
			hasConcrete = true
			break
		}
	}

	seen := make(map[string]struct{}, len(ws.Layers))
	targets := make([]workspaceRepoTarget, 0, len(ws.Layers))
	for i, layer := range ws.Layers {
		if hasConcrete && isOrchestratorLayerRole(layer.Role) {
			continue
		}
		resolved := resolveRepoPathWithRole(basePath, layer.Path, layer.Role)
		if resolved == "" {
			continue
		}
		key := canonicalPathKey(resolved)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		layerID := strings.TrimSpace(layer.ID)
		if layerID == "" {
			layerID = fmt.Sprintf("layer-%d", i+1)
		}
		layerName := strings.TrimSpace(layer.Name)
		if layerName == "" {
			layerName = layerID
		}
		targets = append(targets, workspaceRepoTarget{
			layerID:   layerID,
			layerName: layerName,
			role:      strings.TrimSpace(layer.Role),
			repoPath:  resolved,
		})
	}
	return targets
}

func resolveRepoPath(wsBasePath, rawPath string) string {
	return resolveRepoPathWithRole(wsBasePath, rawPath, "")
}

func resolveRepoPathWithRole(wsBasePath, rawPath, role string) string {
	p := strings.TrimSpace(rawPath)
	if p == "" {
		return wsBasePath
	}
	return config.ResolveLayerPath(wsBasePath, p, role)
}

func expandHomePath(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func canonicalPathKey(p string) string {
	clean := filepath.Clean(p)
	if runtime.GOOS == "windows" {
		return strings.ToLower(clean)
	}
	return clean
}

func workspaceGradeForScore(score int) string {
	switch {
	case score >= 85:
		return "A"
	case score >= 70:
		return "B"
	case score >= 50:
		return "C"
	default:
		return "D"
	}
}
