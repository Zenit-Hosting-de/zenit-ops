package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
)

const (
	defaultMaxParallelSubagents  = 4
	maxTrackedSubagentRuns       = 100
	maxRetainedSubagentWorktrees = 8
	staleSubagentWorktreeMaxAge  = 24 * time.Hour
)

// SpawnSubagentRequest configures a delegated subagent execution.
type SpawnSubagentRequest struct {
	Subagent     string         `json:"subagent"`               // ID or filename from .agent/agents/*.md (e.g. "code-reviewer", "backend-engineer")
	Prompt       string         `json:"prompt"`                 // Focused subtask prompt
	LayerID      string         `json:"layerId,omitempty"`      // Optional target layer repo
	Provider     string         `json:"provider,omitempty"`     // Optional provider override
	Model        string         `json:"model,omitempty"`        // Optional model override
	Effort       string         `json:"effort,omitempty"`       // Optional effort override
	Access       string         `json:"access,omitempty"`       // Optional access override (read-only, workspace-write, worktree-write)
	UseWorktree  bool           `json:"useWorktree,omitempty"`  // Isolate writing subagent in a dedicated git worktree
	KeepWorktree bool           `json:"keepWorktree,omitempty"` // Preserve completed dirty worktree until explicitly cleaned up
	TimeoutSec   int            `json:"timeoutSec,omitempty"`   // Execution timeout in seconds
	ParentRunID  string         `json:"parentRunId,omitempty"`  // Parent orchestrator/pipeline run ID
	ParentSpanID string         `json:"parentSpanId,omitempty"` // Parent span ID for hierarchical tracing
	Wait         bool           `json:"wait,omitempty"`         // Block until subagent completes
	Context      ContextOptions `json:"context,omitempty"`
}

// SubagentRun tracks the lifecycle, isolation, output, and static diff-review result of a spawned subagent.
type SubagentRun struct {
	ID              string             `json:"id"`
	JobID           string             `json:"jobId"`
	WorkspaceID     string             `json:"workspaceId"`
	ParentRunID     string             `json:"parentRunId,omitempty"`
	ParentSpanID    string             `json:"parentSpanId,omitempty"`
	SpanID          string             `json:"spanId"`
	SubagentID      string             `json:"subagentId"`
	SubagentTitle   string             `json:"subagentTitle,omitempty"`
	Tier            string             `json:"tier,omitempty"`
	Access          string             `json:"access,omitempty"`
	LayerID         string             `json:"layerId,omitempty"`
	RepoPath        string             `json:"repoPath"`
	WorkDir         string             `json:"workDir"`
	WorktreeRoot    string             `json:"worktreeRoot,omitempty"`
	WorktreeCleaned bool               `json:"worktreeCleaned,omitempty"`
	UsingWorktree   bool               `json:"usingWorktree,omitempty"`
	Branch          string             `json:"branch,omitempty"`
	Provider        string             `json:"provider"`
	Model           string             `json:"model,omitempty"`
	Effort          string             `json:"effort,omitempty"`
	Prompt          string             `json:"prompt"`
	Status          JobStatus          `json:"status"`
	Output          string             `json:"output,omitempty"`
	Summary         string             `json:"summary,omitempty"`
	ChangedFiles    []string           `json:"changedFiles,omitempty"`
	ReviewSafe      *bool              `json:"reviewSafe,omitempty"`
	ReviewFindings  []reviewer.Finding `json:"reviewFindings,omitempty"`
	Error           string             `json:"error,omitempty"`
	CreatedAt       time.Time          `json:"createdAt"`
	StartedAt       time.Time          `json:"startedAt,omitempty"`
	FinishedAt      time.Time          `json:"finishedAt,omitempty"`
	RuntimeSec      float64            `json:"runtimeSec"`
}

// SpawnSubagent launches a named subagent persona from .agent/agents/*.md with optional worktree
// isolation, concurrency limits, read-only guardrails, and post-run static diff review.
func (r *Runner) SpawnSubagent(ctx context.Context, ws config.Workspace, req SpawnSubagentRequest) (*SubagentRun, error) {
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return nil, errors.New("prompt is required")
	}

	// Enforce per-workspace active subagent concurrency cap.
	if active := r.activeSubagentCount(ws.ID); active >= defaultMaxParallelSubagents {
		return nil, fmt.Errorf("maximale parallele Subagents erreicht (%d/%d) — bitte warten oder laufenden Subagent abbrechen", active, defaultMaxParallelSubagents)
	}

	targetDir := ws.Path
	layerID := strings.TrimSpace(req.LayerID)
	layerProvider := ""
	layerModel := ""
	layerEffort := ""
	if layerID != "" {
		found := false
		for _, l := range ws.Layers {
			if l.ID == layerID {
				targetDir = resolveRunnerLayerPath(ws.Path, l.Path)
				layerProvider = l.Provider
				layerModel = l.Model
				layerEffort = l.Effort
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("layer %q not found in workspace", layerID)
		}
	}

	subRef := strings.TrimSpace(req.Subagent)
	if subRef == "" {
		subRef = "builder"
	}

	// Look up subagent persona in target layer first, then workspace root.
	spec, hasSpec := config.LoadSubagent(targetDir, subRef)
	if !hasSpec && targetDir != ws.Path {
		spec, hasSpec = config.LoadSubagent(ws.Path, subRef)
	}
	if !hasSpec {
		spec = config.ParseSubagentMarkdown(subRef+".md", "", "# "+subRef+"\n")
	}

	access := strings.ToLower(strings.TrimSpace(req.Access))
	if access == "" {
		access = spec.Access
	}
	if access == "" {
		access = config.AccessWorktreeWrite
	}

	subRunID := newSubagentRunID()
	spanID := "span-" + strings.TrimPrefix(subRunID, "sub-")
	parentRunID := strings.TrimSpace(req.ParentRunID)
	if parentRunID == "" {
		parentRunID = subRunID
	}

	workDir := targetDir
	worktreeRoot := ""
	wtBase := ""
	usingWorktree := false
	branch := ""
	if req.UseWorktree && access != config.AccessReadOnly && r.store != nil {
		// Opportunistically prune stale/excess subagent worktrees before creating a new one.
		r.PruneSubagentWorktrees(staleSubagentWorktreeMaxAge)

		wtBase = filepath.Join(r.store.DataDir(), "worktrees", "subagents", subRunID)
		wtCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		wtRes, wtErr := gitops.EnsureWorktree(wtCtx, targetDir, wtBase, "subagent/", subRunID+"-"+spec.ID)
		cancel()
		if wtErr == nil && wtRes.WorkDir != "" {
			workDir = wtRes.WorkDir
			worktreeRoot = wtRes.WorktreeRoot
			usingWorktree = true
			branch = wtRes.Branch
		}
	}

	prov := strings.TrimSpace(req.Provider)
	if prov == "" {
		prov = spec.Provider
	}
	if prov == "" {
		prov = layerProvider
	}
	if prov == "" {
		prov = ws.DefaultProvider
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = spec.Model
	}
	if model == "" {
		model = layerModel
	}
	effort := strings.TrimSpace(req.Effort)
	if effort == "" {
		effort = spec.Effort
	}
	if effort == "" {
		effort = layerEffort
	}
	timeoutSec := req.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = spec.TimeoutSec
	}
	if timeoutSec <= 0 {
		timeoutSec = 600
	}

	scopedWS := ws
	scopedWS.Path = workDir

	job, err := r.EnqueueWithOptions(scopedWS, EnqueueOptions{
		Provider:     prov,
		Model:        model,
		Effort:       effort,
		Mode:         "subagent",
		Prompt:       prompt,
		AgentName:    "subagent:" + spec.ID,
		Subagent:     spec.ID,
		Access:       access,
		LayerID:      layerID,
		TaskSummary:  fmt.Sprintf("[%s] %s", spec.ID, truncateRunSummary(prompt, 120)),
		TimeoutSec:   timeoutSec,
		RunID:        parentRunID,
		SpanID:       spanID,
		ParentSpanID: strings.TrimSpace(req.ParentSpanID),
		AllowedTools: spec.AllowedMCPTools,
		Context:      req.Context,
	})
	if err != nil {
		if usingWorktree {
			cleanupSubagentWorktreeDir(targetDir, worktreeRoot, wtBase)
		}
		return nil, err
	}

	sr := &SubagentRun{
		ID:            subRunID,
		JobID:         job.ID,
		WorkspaceID:   ws.ID,
		ParentRunID:   parentRunID,
		ParentSpanID:  strings.TrimSpace(req.ParentSpanID),
		SpanID:        spanID,
		SubagentID:    spec.ID,
		SubagentTitle: spec.Title,
		Tier:          spec.Tier,
		Access:        access,
		LayerID:       layerID,
		RepoPath:      targetDir,
		WorkDir:       workDir,
		WorktreeRoot:  worktreeRoot,
		UsingWorktree: usingWorktree,
		Branch:        branch,
		Provider:      job.Provider,
		Model:         job.Model,
		Effort:        job.Effort,
		Prompt:        prompt,
		Status:        job.Status,
		CreatedAt:     job.CreatedAt,
	}

	r.subagentsMu.Lock()
	r.subagents[sr.ID] = sr
	evicted := r.pruneSubagentRunsLocked()
	snap := cloneSubagentRun(sr)
	r.subagentsMu.Unlock()

	if len(evicted) > 0 {
		go func(items []worktreeCleanupTarget) {
			for _, it := range items {
				cleanupSubagentWorktreeDir(it.repoPath, it.wtRoot, it.wtBase)
			}
		}(evicted)
	}

	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		finalJob, ok, _ := r.WaitJob(context.Background(), job.ID)
		if !ok {
			if usingWorktree && !req.KeepWorktree {
				cleanupSubagentWorktreeDir(targetDir, worktreeRoot, wtBase)
			}
			return
		}

		// Collect changed files and run deterministic static diff + untracked review on completion.
		var changedFiles []string
		var reviewSafe *bool
		var findings []reviewer.Finding
		if workDir != "" {
			gitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			st := gitops.Status(gitCtx, workDir)
			if st.IsGitRepo {
				for _, ch := range st.ChangedFiles {
					changedFiles = append(changedFiles, ch.Path)
				}
				var allFindings []reviewer.Finding
				if diffText, dErr := gitops.Diff(gitCtx, workDir, ""); dErr == nil && strings.TrimSpace(diffText) != "" {
					f, _, _, _, _ := reviewer.AnalyzeDiff(filepath.Base(workDir), diffText)
					allFindings = append(allFindings, f...)
				}
				if uf, _, _, _, _ := reviewer.ScanUntrackedFiles(gitCtx, filepath.Base(workDir), workDir); len(uf) > 0 {
					allFindings = append(allFindings, uf...)
				}
				findings = allFindings
				safe := true
				for _, item := range allFindings {
					if item.Severity == "critical" {
						safe = false
						break
					}
				}
				reviewSafe = &safe
			}
			cancel()
		}

		// Clean up ephemeral subagent worktrees automatically on failure/cancel or when no
		// uncommitted changes need preservation (unless KeepWorktree was explicitly requested).
		cleaned := false
		if usingWorktree && !req.KeepWorktree && (finalJob.Status != JobCompleted || len(changedFiles) == 0) {
			cleanupSubagentWorktreeDir(targetDir, worktreeRoot, wtBase)
			cleaned = true
		}

		summary := extractSubagentSummary(finalJob.Output, finalJob.Error)
		runtimeSec := 0.0
		if !finalJob.StartedAt.IsZero() && !finalJob.FinishedAt.IsZero() {
			runtimeSec = finalJob.FinishedAt.Sub(finalJob.StartedAt).Seconds()
		}

		r.subagentsMu.Lock()
		if cur, exists := r.subagents[subRunID]; exists {
			cur.Status = finalJob.Status
			cur.Output = finalJob.Output
			cur.Summary = summary
			cur.Error = finalJob.Error
			cur.StartedAt = finalJob.StartedAt
			cur.FinishedAt = finalJob.FinishedAt
			cur.RuntimeSec = runtimeSec
			cur.ChangedFiles = changedFiles
			cur.ReviewSafe = reviewSafe
			cur.ReviewFindings = findings
			if cleaned {
				cur.UsingWorktree = false
				cur.WorktreeRoot = ""
				cur.WorkDir = targetDir
				cur.WorktreeCleaned = true
			}
		}
		r.subagentsMu.Unlock()
	}()

	if req.Wait {
		if ctx == nil {
			ctx = context.Background()
		}
		select {
		case <-doneCh:
		case <-ctx.Done():
			return r.GetSubagentRunOrNil(ws.ID, subRunID), ctx.Err()
		}
		if finished, ok := r.GetSubagentRun(ws.ID, subRunID); ok {
			return finished, nil
		}
	}

	return snap, nil
}

// ListSubagentRuns returns all tracked subagent runs for workspaceID (newest first).
func (r *Runner) ListSubagentRuns(workspaceID string) []*SubagentRun {
	r.subagentsMu.RLock()
	var out []*SubagentRun
	for _, sr := range r.subagents {
		if workspaceID != "" && sr.WorkspaceID != workspaceID {
			continue
		}
		cp := cloneSubagentRun(sr)
		// Reflect live running status from tracked job if not finished yet.
		if cp.Status == JobQueued || cp.Status == JobRunning {
			if j, ok := r.GetJob(cp.JobID); ok {
				cp.Status = j.Status
				cp.StartedAt = j.StartedAt
				if !j.StartedAt.IsZero() && cp.FinishedAt.IsZero() {
					cp.RuntimeSec = time.Since(j.StartedAt).Seconds()
				}
			}
		}
		out = append(out, cp)
	}
	r.subagentsMu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if out == nil {
		return []*SubagentRun{}
	}
	return out
}

// GetSubagentRun retrieves a single subagent run by ID.
func (r *Runner) GetSubagentRun(workspaceID, runID string) (*SubagentRun, bool) {
	r.subagentsMu.RLock()
	sr, ok := r.subagents[strings.TrimSpace(runID)]
	if !ok || (workspaceID != "" && sr.WorkspaceID != workspaceID) {
		r.subagentsMu.RUnlock()
		return nil, false
	}
	cp := cloneSubagentRun(sr)
	r.subagentsMu.RUnlock()

	if cp.Status == JobQueued || cp.Status == JobRunning {
		if j, exists := r.GetJob(cp.JobID); exists {
			cp.Status = j.Status
			cp.StartedAt = j.StartedAt
			if !j.StartedAt.IsZero() && cp.FinishedAt.IsZero() {
				cp.RuntimeSec = time.Since(j.StartedAt).Seconds()
			}
		}
	}
	return cp, true
}

func (r *Runner) GetSubagentRunOrNil(workspaceID, runID string) *SubagentRun {
	sr, _ := r.GetSubagentRun(workspaceID, runID)
	return sr
}

// CancelSubagentRun cancels a running or queued subagent execution.
func (r *Runner) CancelSubagentRun(workspaceID, runID string) (*SubagentRun, error) {
	r.subagentsMu.RLock()
	sr, ok := r.subagents[strings.TrimSpace(runID)]
	if !ok || (workspaceID != "" && sr.WorkspaceID != workspaceID) {
		r.subagentsMu.RUnlock()
		return nil, errors.New("subagent run not found")
	}
	jobID := sr.JobID
	wsID := sr.WorkspaceID
	r.subagentsMu.RUnlock()

	r.CancelJob(wsID, jobID)

	r.subagentsMu.Lock()
	if cur, exists := r.subagents[strings.TrimSpace(runID)]; exists {
		if cur.Status == JobQueued || cur.Status == JobRunning {
			cur.Status = JobCanceled
			cur.Error = "canceled by orchestrator/user"
			cur.FinishedAt = time.Now().UTC()
		}
		cp := cloneSubagentRun(cur)
		r.subagentsMu.Unlock()
		return cp, nil
	}
	r.subagentsMu.Unlock()
	return nil, errors.New("subagent run not found")
}

func (r *Runner) activeSubagentCount(workspaceID string) int {
	r.subagentsMu.RLock()
	defer r.subagentsMu.RUnlock()
	count := 0
	for _, sr := range r.subagents {
		if sr.WorkspaceID == workspaceID && (sr.Status == JobQueued || sr.Status == JobRunning) {
			count++
		}
	}
	return count
}

type worktreeCleanupTarget struct {
	repoPath string
	wtRoot   string
	wtBase   string
}

// CleanupSubagentWorktree explicitly removes the isolated git worktree belonging to a
// completed, failed, or canceled subagent run. Active runs cannot be cleaned up.
func (r *Runner) CleanupSubagentWorktree(workspaceID, runID string) error {
	id := strings.TrimSpace(runID)
	r.subagentsMu.Lock()
	sr, ok := r.subagents[id]
	if !ok || (workspaceID != "" && sr.WorkspaceID != workspaceID) {
		r.subagentsMu.Unlock()
		return errors.New("subagent run not found")
	}
	if sr.Status == JobQueued || sr.Status == JobRunning {
		r.subagentsMu.Unlock()
		return errors.New("cannot cleanup worktree while subagent is still running")
	}
	repoPath := sr.RepoPath
	wtRoot := sr.WorktreeRoot
	wtBase := r.subagentWorktreeBaseDir(sr.ID)
	if !sr.UsingWorktree && wtRoot == "" {
		r.subagentsMu.Unlock()
		return nil
	}
	sr.UsingWorktree = false
	sr.WorktreeRoot = ""
	sr.WorkDir = sr.RepoPath
	sr.WorktreeCleaned = true
	r.subagentsMu.Unlock()

	cleanupSubagentWorktreeDir(repoPath, wtRoot, wtBase)
	return nil
}

// PruneSubagentWorktrees removes stale/orphaned subagent worktree directories under
// <dataDir>/worktrees/subagents/ and enforces bounded retention across completed tracked runs.
func (r *Runner) PruneSubagentWorktrees(maxAge time.Duration) int {
	if r == nil || r.store == nil {
		return 0
	}
	subagentsRoot := filepath.Join(r.store.DataDir(), "worktrees", "subagents")

	// 1. Collect active/tracked IDs and enforce bounded retention on inactive tracked worktrees.
	var toClean []worktreeCleanupTarget
	activeOrTracked := make(map[string]bool)

	r.subagentsMu.Lock()
	type trackedWT struct {
		id         string
		finishedAt time.Time
		createdAt  time.Time
		active     bool
	}
	var inactiveWTs []trackedWT
	for id, sr := range r.subagents {
		active := sr.Status == JobQueued || sr.Status == JobRunning
		if active {
			activeOrTracked[id] = true
			continue
		}
		if sr.UsingWorktree && sr.WorktreeRoot != "" {
			activeOrTracked[id] = true
			inactiveWTs = append(inactiveWTs, trackedWT{
				id:         id,
				finishedAt: sr.FinishedAt,
				createdAt:  sr.CreatedAt,
			})
		}
	}
	// Sort oldest first so we evict excess retained worktrees deterministically.
	sort.Slice(inactiveWTs, func(i, j int) bool {
		ti, tj := inactiveWTs[i].finishedAt, inactiveWTs[j].finishedAt
		if ti.IsZero() {
			ti = inactiveWTs[i].createdAt
		}
		if tj.IsZero() {
			tj = inactiveWTs[j].createdAt
		}
		return ti.Before(tj)
	})
	now := time.Now().UTC()
	retained := len(inactiveWTs)
	for _, it := range inactiveWTs {
		ts := it.finishedAt
		if ts.IsZero() {
			ts = it.createdAt
		}
		expired := maxAge > 0 && !ts.IsZero() && now.Sub(ts) > maxAge
		if retained > maxRetainedSubagentWorktrees || expired {
			if sr, exists := r.subagents[it.id]; exists {
				toClean = append(toClean, worktreeCleanupTarget{
					repoPath: sr.RepoPath,
					wtRoot:   sr.WorktreeRoot,
					wtBase:   filepath.Join(subagentsRoot, sr.ID),
				})
				sr.UsingWorktree = false
				sr.WorktreeRoot = ""
				sr.WorkDir = sr.RepoPath
				sr.WorktreeCleaned = true
				delete(activeOrTracked, it.id)
				retained--
			}
		}
	}
	r.subagentsMu.Unlock()

	removed := 0
	for _, target := range toClean {
		cleanupSubagentWorktreeDir(target.repoPath, target.wtRoot, target.wtBase)
		removed++
	}

	// 2. Remove orphaned directories on disk under <dataDir>/worktrees/subagents/ not owned by any active/tracked run.
	entries, err := os.ReadDir(subagentsRoot)
	if err != nil {
		return removed
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if activeOrTracked[name] {
			continue
		}
		if maxAge > 0 {
			if info, statErr := e.Info(); statErr == nil && now.Sub(info.ModTime()) < maxAge {
				continue
			}
		}
		fullDir := filepath.Join(subagentsRoot, name)
		if rmErr := os.RemoveAll(fullDir); rmErr == nil {
			removed++
		}
	}
	return removed
}

func (r *Runner) subagentWorktreeBaseDir(subRunID string) string {
	if r == nil || r.store == nil || strings.TrimSpace(subRunID) == "" {
		return ""
	}
	return filepath.Join(r.store.DataDir(), "worktrees", "subagents", subRunID)
}

func cleanupSubagentWorktreeDir(repoPath, wtRoot, wtBase string) {
	if strings.TrimSpace(wtRoot) != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = gitops.RemoveWorktree(ctx, repoPath, wtRoot)
		cancel()
	}
	if strings.TrimSpace(wtBase) != "" {
		_ = os.RemoveAll(wtBase)
	}
}

func (r *Runner) pruneSubagentRunsLocked() []worktreeCleanupTarget {
	if len(r.subagents) <= maxTrackedSubagentRuns {
		return nil
	}
	type item struct {
		id        string
		createdAt time.Time
		active    bool
	}
	all := make([]item, 0, len(r.subagents))
	for id, sr := range r.subagents {
		all = append(all, item{
			id:        id,
			createdAt: sr.CreatedAt,
			active:    sr.Status == JobQueued || sr.Status == JobRunning,
		})
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].createdAt.Before(all[j].createdAt)
	})
	var evicted []worktreeCleanupTarget
	for _, it := range all {
		if len(r.subagents) <= maxTrackedSubagentRuns {
			break
		}
		if !it.active {
			if sr, exists := r.subagents[it.id]; exists && sr.UsingWorktree && sr.WorktreeRoot != "" {
				evicted = append(evicted, worktreeCleanupTarget{
					repoPath: sr.RepoPath,
					wtRoot:   sr.WorktreeRoot,
					wtBase:   r.subagentWorktreeBaseDir(sr.ID),
				})
			}
			delete(r.subagents, it.id)
		}
	}
	return evicted
}

func cloneSubagentRun(src *SubagentRun) *SubagentRun {
	cp := *src
	if src.ChangedFiles != nil {
		cp.ChangedFiles = append([]string(nil), src.ChangedFiles...)
	}
	if src.ReviewFindings != nil {
		cp.ReviewFindings = append([]reviewer.Finding(nil), src.ReviewFindings...)
	}
	if src.ReviewSafe != nil {
		v := *src.ReviewSafe
		cp.ReviewSafe = &v
	}
	return &cp
}

func extractSubagentSummary(output, errMsg string) string {
	if strings.TrimSpace(errMsg) != "" && strings.TrimSpace(output) == "" {
		return strings.TrimSpace(errMsg)
	}
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return ""
	}
	lines := strings.Split(trimmed, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		upper := strings.ToUpper(l)
		if strings.HasPrefix(upper, "SUMMARY:") {
			return strings.TrimSpace(l[len("SUMMARY:"):])
		}
	}
	runes := []rune(trimmed)
	if len(runes) > 320 {
		return "…" + strings.TrimSpace(string(runes[len(runes)-320:]))
	}
	return trimmed
}

func truncateRunSummary(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if maxLen <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return strings.TrimSpace(string(runes[:maxLen])) + "…"
}

func resolveRunnerLayerPath(wsPath, layerPath string) string {
	p := strings.TrimSpace(layerPath)
	if p == "" {
		return wsPath
	}
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~/"))
		}
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(wsPath, p))
}

func newSubagentRunID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "sub-" + hex.EncodeToString(b[:])
}
