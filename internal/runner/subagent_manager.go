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
	defaultMaxParallelSubagents  = 12
	maxAllowedParallelSubagents  = 32
	maxTrackedSubagentRuns       = 100
	maxRetainedSubagentWorktrees = 12
	staleSubagentWorktreeMaxAge  = 24 * time.Hour
)

// SetMaxParallelSubagents updates the per-workspace concurrent subagent limit (clamped to 1..32).
func (r *Runner) SetMaxParallelSubagents(limit int) {
	if limit < 1 {
		limit = 1
	}
	if limit > maxAllowedParallelSubagents {
		limit = maxAllowedParallelSubagents
	}
	r.subagentsMu.Lock()
	r.maxParallelSubagents = limit
	r.subagentsMu.Unlock()
}

// MaxParallelSubagents returns the configured per-workspace concurrent subagent limit (default 8).
func (r *Runner) MaxParallelSubagents() int {
	r.subagentsMu.RLock()
	defer r.subagentsMu.RUnlock()
	return r.maxParallelSubagentsLocked()
}

func (r *Runner) maxParallelSubagentsLocked() int {
	if r.maxParallelSubagents > 0 {
		if r.maxParallelSubagents > maxAllowedParallelSubagents {
			return maxAllowedParallelSubagents
		}
		return r.maxParallelSubagents
	}
	return defaultMaxParallelSubagents
}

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
	BaseBranch      string             `json:"baseBranch,omitempty"`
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

// SubagentWorktreeDiff summarizes uncommitted and committed changes in a subagent's isolated worktree.
type SubagentWorktreeDiff struct {
	RunID          string              `json:"runId"`
	SubagentID     string              `json:"subagentId"`
	WorkspaceID    string              `json:"workspaceId"`
	LayerID        string              `json:"layerId,omitempty"`
	RepoPath       string              `json:"repoPath"`
	WorkDir        string              `json:"workDir"`
	Branch         string              `json:"branch"`
	BaseBranch     string              `json:"baseBranch,omitempty"`
	CommitCount    int                 `json:"commitCount"`
	ChangedFiles   []gitops.FileChange `json:"changedFiles"`
	DiffStat       string              `json:"diffStat,omitempty"`
	Diff           string              `json:"diff,omitempty"`
	HasChanges     bool                `json:"hasChanges"`
	ReviewSafe     *bool               `json:"reviewSafe,omitempty"`
	ReviewFindings []reviewer.Finding  `json:"reviewFindings,omitempty"`
}

// SubagentMergeResult reports the outcome of merging a subagent's isolated worktree branch back into its repo.
type SubagentMergeResult struct {
	RunID        string `json:"runId"`
	SubagentID   string `json:"subagentId"`
	RepoPath     string `json:"repoPath"`
	SourceBranch string `json:"sourceBranch"`
	TargetBranch string `json:"targetBranch"`
	Strategy     string `json:"strategy"`
	CommitSHA    string `json:"commitSha,omitempty"`
	Merged       bool   `json:"merged"`
	AutoCommit   bool   `json:"autoCommit,omitempty"`
	Message      string `json:"message,omitempty"`
	Output       string `json:"output,omitempty"`
}

// SpawnSubagent launches a named subagent persona from .agent/agents/*.md with optional worktree
// isolation, concurrency limits, read-only guardrails, and post-run static diff review.
func (r *Runner) SpawnSubagent(ctx context.Context, ws config.Workspace, req SpawnSubagentRequest) (*SubagentRun, error) {
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return nil, errors.New("prompt is required")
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
				targetDir = resolveRunnerLayerPath(ws.Path, l.Path, l.Role)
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

	// Atomically reserve a concurrency slot BEFORE worktree creation and enqueueing
	// so concurrent SpawnSubagent calls can never exceed maxParallelSubagents.
	r.subagentsMu.Lock()
	if r.reservedSubagents == nil {
		r.reservedSubagents = make(map[string]int)
	}
	limit := r.maxParallelSubagentsLocked()
	active := r.activeSubagentCountLocked(ws.ID) + r.reservedSubagents[ws.ID]
	if active >= limit {
		r.subagentsMu.Unlock()
		return nil, fmt.Errorf("maximale parallele Subagents erreicht (%d/%d) — bitte warten oder laufenden Subagent abbrechen", active, limit)
	}
	r.reservedSubagents[ws.ID]++
	r.subagentsMu.Unlock()

	slotHeld := true
	defer func() {
		if slotHeld {
			r.subagentsMu.Lock()
			if r.reservedSubagents[ws.ID] > 0 {
				r.reservedSubagents[ws.ID]--
			}
			r.subagentsMu.Unlock()
		}
	}()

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
	baseBranch := ""
	useWT := req.UseWorktree || access == config.AccessWorktreeWrite
	if useWT && access != config.AccessReadOnly {
		if r.store == nil {
			if access == config.AccessWorktreeWrite {
				return nil, fmt.Errorf("worktree-write subagent %q requires configured data store for isolated worktree creation", spec.ID)
			}
		} else {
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
				baseBranch = wtRes.BaseBranch
			} else {
				if isStrictSubagentWorktreeDir(r.store.DataDir(), wtBase) {
					_ = os.RemoveAll(wtBase)
				}
				if access == config.AccessWorktreeWrite {
					if wtErr == nil {
						wtErr = errors.New("empty worktree path returned")
					}
					return nil, fmt.Errorf("isolated worktree creation failed for worktree-write subagent %q: %w", spec.ID, wtErr)
				}
			}
		}
	}

	// Capture starting HEAD SHA as fallback comparison base if not using a worktree.
	startCommitSHA := ""
	if !usingWorktree && workDir != "" {
		startCommitSHA = subagentHeadSHA(workDir)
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
	specCopy := spec

	job, err := r.EnqueueWithOptions(scopedWS, EnqueueOptions{
		Provider:     prov,
		Model:        model,
		Effort:       effort,
		Mode:         "subagent",
		Prompt:       prompt,
		AgentName:    "subagent:" + spec.ID,
		Subagent:     spec.ID,
		SubagentSpec: &specCopy,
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
			cleanupSubagentWorktreeDir(r.dataDir(), targetDir, worktreeRoot, wtBase)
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
		BaseBranch:    baseBranch,
		Provider:      job.Provider,
		Model:         job.Model,
		Effort:        job.Effort,
		Prompt:        prompt,
		Status:        job.Status,
		CreatedAt:     job.CreatedAt,
	}

	doneCh := make(chan struct{})
	r.subagentsMu.Lock()
	r.subagents[sr.ID] = sr
	if r.subagentDone == nil {
		r.subagentDone = make(map[string]chan struct{})
	}
	r.subagentDone[sr.ID] = doneCh
	if r.reservedSubagents[ws.ID] > 0 {
		r.reservedSubagents[ws.ID]--
	}
	slotHeld = false
	evicted := r.pruneSubagentRunsLocked()
	snap := cloneSubagentRun(sr)
	r.subagentsMu.Unlock()

	dataDir := r.dataDir()
	if len(evicted) > 0 {
		go func(items []worktreeCleanupTarget, dir string) {
			for _, it := range items {
				cleanupSubagentWorktreeDir(dir, it.repoPath, it.wtRoot, it.wtBase)
			}
		}(evicted, dataDir)
	}

	go func() {
		defer close(doneCh)
		finalJob, ok, _ := r.WaitJob(context.Background(), job.ID)
		if !ok {
			if usingWorktree && !req.KeepWorktree {
				cleanupSubagentWorktreeDir(dataDir, targetDir, worktreeRoot, wtBase)
			}
			return
		}

		// Collect changed files (BOTH uncommitted AND committed since baseBranch/startCommitSHA)
		// and run deterministic static diff + untracked review on completion.
		var changedFiles []string
		hasCommittedChanges := false
		var reviewSafe *bool
		var findings []reviewer.Finding
		compareBase := strings.TrimSpace(baseBranch)
		if compareBase == "" {
			compareBase = startCommitSHA
		}
		if workDir != "" {
			gitCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			st := gitops.Status(gitCtx, workDir)
			if st.IsGitRepo {
				seenFiles := make(map[string]bool)
				addChangedFile := func(p string) {
					p = strings.TrimSpace(p)
					if p != "" && !seenFiles[p] {
						seenFiles[p] = true
						changedFiles = append(changedFiles, p)
					}
				}
				for _, ch := range st.ChangedFiles {
					addChangedFile(ch.Path)
				}

				// Inspect committed changes since compareBase (<base>...HEAD) in addition to working tree!
				if compareBase != "" {
					revDiff := gitops.InspectReviewDiff(gitCtx, workDir, compareBase)
					if revDiff.CommitCount > 0 {
						hasCommittedChanges = true
					}
					for _, ch := range revDiff.ChangedFiles {
						addChangedFile(ch.Path)
					}
				}

				var allFindings []reviewer.Finding
				seenFindings := make(map[string]struct{})
				appendFindings := func(items []reviewer.Finding) {
					for _, it := range items {
						key := fmt.Sprintf("%s|%s|%s|%d|%s", it.Severity, it.Category, it.File, it.Line, it.Message)
						if _, dup := seenFindings[key]; dup {
							continue
						}
						seenFindings[key] = struct{}{}
						allFindings = append(allFindings, it)
					}
				}

				if compareBase != "" {
					if committedDiff := subagentGitDiffRange(gitCtx, workDir, compareBase); strings.TrimSpace(committedDiff) != "" {
						f, _, _, _, _ := reviewer.AnalyzeDiff(filepath.Base(workDir), committedDiff)
						appendFindings(f)
					}
				}
				if diffText, dErr := gitops.Diff(gitCtx, workDir, ""); dErr == nil && strings.TrimSpace(diffText) != "" {
					f, _, _, _, _ := reviewer.AnalyzeDiff(filepath.Base(workDir), diffText)
					appendFindings(f)
				}
				if uf, _, _, _, _ := reviewer.ScanUntrackedFiles(gitCtx, filepath.Base(workDir), workDir); len(uf) > 0 {
					appendFindings(uf)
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

		// Clean up ephemeral subagent worktrees automatically ONLY on failure/cancel or when
		// neither uncommitted nor committed changes exist (unless KeepWorktree was explicitly requested).
		hasWork := len(changedFiles) > 0 || hasCommittedChanges
		cleaned := false
		if usingWorktree && !req.KeepWorktree && (finalJob.Status != JobCompleted || !hasWork) {
			cleanupSubagentWorktreeDir(dataDir, targetDir, worktreeRoot, wtBase)
			cleaned = true
		}

		summary := extractSubagentSummary(finalJob.Output, finalJob.Error)
		runtimeSec := 0.0
		if !finalJob.StartedAt.IsZero() && !finalJob.FinishedAt.IsZero() {
			runtimeSec = finalJob.FinishedAt.Sub(finalJob.StartedAt).Seconds()
		}

		r.subagentsMu.Lock()
		if cur, exists := r.subagents[subRunID]; exists {
			if cur.Status != JobCanceled {
				cur.Status = finalJob.Status
				cur.Error = finalJob.Error
			}
			cur.Output = finalJob.Output
			cur.Summary = summary
			cur.StartedAt = finalJob.StartedAt
			cur.FinishedAt = finalJob.FinishedAt
			cur.RuntimeSec = runtimeSec
			cur.ChangedFiles = changedFiles
			cur.ReviewSafe = reviewSafe
			cur.ReviewFindings = findings
			if cleaned && !cur.WorktreeCleaned {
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

// CancelSubagentRun cancels a running or queued subagent execution and synchronizes with
// its completion goroutine so status and worktree cleanup never race.
func (r *Runner) CancelSubagentRun(workspaceID, runID string) (*SubagentRun, error) {
	id := strings.TrimSpace(runID)
	r.subagentsMu.RLock()
	sr, ok := r.subagents[id]
	if !ok || (workspaceID != "" && sr.WorkspaceID != workspaceID) {
		r.subagentsMu.RUnlock()
		return nil, errors.New("subagent run not found")
	}
	jobID := sr.JobID
	wsID := sr.WorkspaceID
	doneCh := r.subagentDone[id]
	r.subagentsMu.RUnlock()

	r.CancelJob(wsID, jobID)

	if doneCh != nil {
		select {
		case <-doneCh:
		case <-time.After(3 * time.Second):
		}
	}

	r.subagentsMu.Lock()
	if cur, exists := r.subagents[id]; exists {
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
	return r.activeSubagentCountLocked(workspaceID)
}

func (r *Runner) activeSubagentCountLocked(workspaceID string) int {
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

// DiffSubagentWorktree inspects uncommitted and committed changes (baseBranch...HEAD + working tree)
// in the isolated git worktree of a subagent run.
func (r *Runner) DiffSubagentWorktree(workspaceID, runID string) (*SubagentWorktreeDiff, error) {
	id := strings.TrimSpace(runID)
	r.subagentsMu.RLock()
	sr, ok := r.subagents[id]
	if !ok || (workspaceID != "" && sr.WorkspaceID != workspaceID) {
		r.subagentsMu.RUnlock()
		return nil, errors.New("subagent run not found")
	}
	cp := cloneSubagentRun(sr)
	r.subagentsMu.RUnlock()

	if !cp.UsingWorktree || cp.WorktreeCleaned || strings.TrimSpace(cp.WorkDir) == "" {
		return nil, errors.New("subagent run has no active worktree to diff")
	}
	if _, err := os.Stat(cp.WorkDir); err != nil {
		return nil, fmt.Errorf("subagent worktree directory unavailable: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rd := gitops.InspectReviewDiff(ctx, cp.WorkDir, cp.BaseBranch)
	if rd.Error != "" {
		return nil, errors.New(rd.Error)
	}

	branch := rd.Branch
	if branch == "" {
		branch = cp.Branch
	}
	return &SubagentWorktreeDiff{
		RunID:          cp.ID,
		SubagentID:     cp.SubagentID,
		WorkspaceID:    cp.WorkspaceID,
		LayerID:        cp.LayerID,
		RepoPath:       cp.RepoPath,
		WorkDir:        cp.WorkDir,
		Branch:         branch,
		BaseBranch:     cp.BaseBranch,
		CommitCount:    rd.CommitCount,
		ChangedFiles:   rd.ChangedFiles,
		DiffStat:       rd.DiffStat,
		Diff:           rd.Diff,
		HasChanges:     rd.HasChanges,
		ReviewSafe:     cp.ReviewSafe,
		ReviewFindings: cp.ReviewFindings,
	}, nil
}

// MergeSubagentWorktree merges a completed subagent's isolated worktree branch back into its
// main repository using strategy ("merge" [default], "squash", "ff-only", or "cherry-pick").
// Uncommitted changes inside the subagent worktree are automatically committed first, and any
// merge conflict is cleanly aborted so the target repository is never left half-merged.
func (r *Runner) MergeSubagentWorktree(ctx context.Context, ws config.Workspace, runID, strategy string) (*SubagentMergeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	id := strings.TrimSpace(runID)
	r.subagentsMu.RLock()
	sr, ok := r.subagents[id]
	if !ok || (ws.ID != "" && sr.WorkspaceID != ws.ID) {
		r.subagentsMu.RUnlock()
		return nil, errors.New("subagent run not found")
	}
	cp := cloneSubagentRun(sr)
	doneCh := r.subagentDone[id]
	r.subagentsMu.RUnlock()

	if cp.Status == JobQueued || cp.Status == JobRunning {
		return nil, errors.New("cannot merge worktree while subagent is still running")
	}
	if doneCh != nil {
		select {
		case <-doneCh:
		case <-time.After(3 * time.Second):
		}
	}
	branch := strings.TrimSpace(cp.Branch)
	if !cp.UsingWorktree || cp.WorktreeCleaned || strings.TrimSpace(cp.WorkDir) == "" || branch == "" {
		return nil, errors.New("subagent run has no active worktree branch to merge")
	}
	if strings.HasPrefix(branch, "-") {
		return nil, fmt.Errorf("invalid source branch %q", cp.Branch)
	}

	normStrategy := strings.ToLower(strings.TrimSpace(strategy))
	switch normStrategy {
	case "", "merge", "no-ff":
		normStrategy = "merge"
	case "ff", "ff-only", "fast-forward":
		normStrategy = "ff-only"
	case "squash":
		normStrategy = "squash"
	case "cherry-pick", "cherry_pick":
		normStrategy = "cherry-pick"
	default:
		return nil, fmt.Errorf("invalid merge strategy %q (supported: merge, squash, ff-only, cherry-pick)", strategy)
	}
	if normStrategy == "cherry-pick" && strings.HasPrefix(strings.TrimSpace(cp.BaseBranch), "-") {
		return nil, fmt.Errorf("invalid base branch %q", cp.BaseBranch)
	}

	res := &SubagentMergeResult{
		RunID:        cp.ID,
		SubagentID:   cp.SubagentID,
		RepoPath:     cp.RepoPath,
		SourceBranch: branch,
		Strategy:     normStrategy,
	}

	// 1. Auto-commit any uncommitted changes inside the subagent worktree before merging.
	wtStatus := gitops.Status(ctx, cp.WorkDir)
	if !wtStatus.IsGitRepo {
		return res, fmt.Errorf("subagent worktree is not a git repository: %s", cp.WorkDir)
	}
	if !wtStatus.Clean {
		commitTitle := truncateRunSummary(cp.Summary, 72)
		if commitTitle == "" {
			commitTitle = truncateRunSummary(cp.Prompt, 72)
		}
		if commitTitle == "" {
			commitTitle = "apply subagent changes"
		}
		commitMsg := fmt.Sprintf("subagent(%s): %s", cp.SubagentID, commitTitle)
		if _, err := gitops.WIPCommit(ctx, cp.WorkDir, commitMsg); err != nil {
			if !strings.Contains(strings.ToLower(err.Error()), "nothing to commit") {
				return res, fmt.Errorf("auto-commit subagent worktree changes failed: %w", err)
			}
		} else {
			res.AutoCommit = true
		}
	}

	// 2. Lock target repository and validate target branch cleanliness.
	repoCtx, unlock := gitops.LockRepo(ctx, cp.RepoPath)
	defer unlock()

	targetRes, err := gitops.RunGit(repoCtx, gitops.RunOptions{Dir: cp.RepoPath}, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return res, fmt.Errorf("resolve target branch: %w", err)
	}
	targetBranch := strings.TrimSpace(targetRes.Stdout)
	if targetBranch == "" || targetBranch == "HEAD" {
		return res, errors.New("target repository is in detached HEAD state and cannot be merged")
	}
	res.TargetBranch = targetBranch
	if branch == targetBranch {
		return res, fmt.Errorf("source branch %q is identical to target branch %q", branch, targetBranch)
	}

	mainStatus := gitops.Status(repoCtx, cp.RepoPath)
	if !mainStatus.Clean {
		return res, errors.New("target repository has uncommitted changes — commit or stash before merging subagent worktree")
	}

	mergeMsg := fmt.Sprintf("Merge subagent/%s (%s)", cp.SubagentID, cp.ID)
	var gitOut gitops.RunResult
	var mergeErr error

	switch normStrategy {
	case "merge":
		gitOut, mergeErr = gitops.RunGit(repoCtx, gitops.RunOptions{Dir: cp.RepoPath, Mutating: true}, "merge", "--no-ff", branch, "-m", mergeMsg)
		if mergeErr != nil {
			_, _ = gitops.RunGit(repoCtx, gitops.RunOptions{Dir: cp.RepoPath, Mutating: true}, "merge", "--abort")
		}
	case "ff-only":
		gitOut, mergeErr = gitops.RunGit(repoCtx, gitops.RunOptions{Dir: cp.RepoPath, Mutating: true}, "merge", "--ff-only", branch)
	case "squash":
		gitOut, mergeErr = gitops.RunGit(repoCtx, gitops.RunOptions{Dir: cp.RepoPath, Mutating: true}, "merge", "--squash", branch)
		if mergeErr != nil {
			_, _ = gitops.RunGit(repoCtx, gitops.RunOptions{Dir: cp.RepoPath, Mutating: true}, "reset", "--merge")
		} else {
			commitOut, commitErr := gitops.RunGit(repoCtx, gitops.RunOptions{Dir: cp.RepoPath, Mutating: true}, "commit", "-m", mergeMsg)
			gitOut.Stdout = strings.TrimSpace(gitOut.Stdout + "\n" + commitOut.Stdout)
			gitOut.Stderr = strings.TrimSpace(gitOut.Stderr + "\n" + commitOut.Stderr)
			if commitErr != nil && !strings.Contains(strings.ToLower(commitOut.Combined()), "nothing to commit") {
				mergeErr = commitErr
			}
		}
	case "cherry-pick":
		base := strings.TrimSpace(cp.BaseBranch)
		if base == "" {
			base = targetBranch
		}
		if strings.HasPrefix(base, "-") || strings.HasPrefix(branch, "-") {
			return res, fmt.Errorf("invalid cherry-pick branch reference: base=%q branch=%q", base, branch)
		}
		rangeSpec := base + ".." + branch
		gitOut, mergeErr = gitops.RunGit(repoCtx, gitops.RunOptions{Dir: cp.RepoPath, Mutating: true}, "cherry-pick", rangeSpec)
		if mergeErr != nil {
			_, _ = gitops.RunGit(repoCtx, gitops.RunOptions{Dir: cp.RepoPath, Mutating: true}, "cherry-pick", "--abort")
		}
	}

	res.Output = gitOut.Combined()
	if mergeErr != nil {
		res.Message = fmt.Sprintf("Merge (%s) von %q in %q fehlgeschlagen", normStrategy, cp.Branch, targetBranch)
		return res, fmt.Errorf("%s: %w (%s)", res.Message, mergeErr, res.Output)
	}

	if shaRes, sErr := gitops.RunGit(repoCtx, gitops.RunOptions{Dir: cp.RepoPath}, "rev-parse", "HEAD"); sErr == nil {
		res.CommitSHA = strings.TrimSpace(shaRes.Stdout)
	}
	res.Merged = true
	res.Message = fmt.Sprintf("Subagent-Branch %q erfolgreich per %s in %q übernommen", cp.Branch, normStrategy, targetBranch)
	return res, nil
}

// CleanupSubagentWorktree explicitly removes the isolated git worktree belonging to a
// completed, failed, or canceled subagent run. Active runs cannot be cleaned up.
func (r *Runner) CleanupSubagentWorktree(workspaceID, runID string) error {
	id := strings.TrimSpace(runID)
	r.subagentsMu.RLock()
	sr, ok := r.subagents[id]
	if !ok || (workspaceID != "" && sr.WorkspaceID != workspaceID) {
		r.subagentsMu.RUnlock()
		return errors.New("subagent run not found")
	}
	if sr.Status == JobQueued || sr.Status == JobRunning {
		r.subagentsMu.RUnlock()
		return errors.New("cannot cleanup worktree while subagent is still running")
	}
	doneCh := r.subagentDone[id]
	r.subagentsMu.RUnlock()

	// Wait briefly for the completion goroutine to finish post-run git inspection before removing the dir.
	if doneCh != nil {
		select {
		case <-doneCh:
		case <-time.After(3 * time.Second):
		}
	}

	r.subagentsMu.Lock()
	sr, ok = r.subagents[id]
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

	cleanupSubagentWorktreeDir(r.dataDir(), repoPath, wtRoot, wtBase)
	return nil
}

// PruneSubagentWorktrees removes stale/orphaned subagent worktree directories under
// <dataDir>/worktrees/subagents/ and enforces bounded retention across completed tracked runs.
func (r *Runner) PruneSubagentWorktrees(maxAge time.Duration) int {
	if r == nil || r.store == nil {
		return 0
	}
	dataDir := r.store.DataDir()
	subagentsRoot := filepath.Join(dataDir, "worktrees", "subagents")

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
					wtBase:   r.subagentWorktreeBaseDir(sr.ID),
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
		cleanupSubagentWorktreeDir(dataDir, target.repoPath, target.wtRoot, target.wtBase)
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
		if !isStrictSubagentWorktreeDir(dataDir, fullDir) {
			continue
		}
		if rmErr := os.RemoveAll(fullDir); rmErr == nil {
			removed++
		}
	}
	return removed
}

func (r *Runner) dataDir() string {
	if r == nil || r.store == nil {
		return ""
	}
	return r.store.DataDir()
}

func (r *Runner) subagentWorktreeBaseDir(subRunID string) string {
	if r == nil || r.store == nil || strings.TrimSpace(subRunID) == "" {
		return ""
	}
	if strings.ContainsAny(subRunID, `/\`) || subRunID == "." || subRunID == ".." {
		return ""
	}
	dataDir := r.store.DataDir()
	candidate := filepath.Join(dataDir, "worktrees", "subagents", subRunID)
	if !isStrictSubagentWorktreeDir(dataDir, candidate) {
		return ""
	}
	return candidate
}

func isStrictSubagentWorktreeDir(dataDir, target string) bool {
	dataDir = strings.TrimSpace(dataDir)
	target = strings.TrimSpace(target)
	if dataDir == "" || target == "" {
		return false
	}
	subagentsRoot := filepath.Join(dataDir, "worktrees", "subagents")
	absRoot, err := filepath.Abs(subagentsRoot)
	if err != nil {
		return false
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return false
	}
	if !isStrictSubpath(absRoot, absTarget) {
		return false
	}
	if realRoot, errRoot := filepath.EvalSymlinks(absRoot); errRoot == nil {
		if realTarget, errTarget := filepath.EvalSymlinks(absTarget); errTarget == nil {
			if !isStrictSubpath(realRoot, realTarget) {
				return false
			}
		} else if realParent, errParent := filepath.EvalSymlinks(filepath.Dir(absTarget)); errParent == nil {
			candidate := filepath.Join(realParent, filepath.Base(absTarget))
			if !isStrictSubpath(realRoot, candidate) {
				return false
			}
		}
	}
	return true
}

func isStrictSubpath(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func cleanupSubagentWorktreeDir(dataDir, repoPath, wtRoot, wtBase string) {
	if strings.TrimSpace(wtRoot) != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = gitops.RemoveWorktree(ctx, repoPath, wtRoot)
		cancel()
	}
	if isStrictSubagentWorktreeDir(dataDir, wtBase) {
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
			delete(r.subagentDone, it.id)
		}
	}
	return evicted
}

func subagentHeadSHA(dir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, err := gitops.RunGit(ctx, gitops.RunOptions{Dir: dir, Timeout: 3 * time.Second}, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(res.Stdout)
}

func subagentGitDiffRange(ctx context.Context, dir, baseRef string) string {
	base := strings.TrimSpace(baseRef)
	if base == "" || strings.HasPrefix(base, "-") {
		return ""
	}
	if res, err := gitops.RunGit(ctx, gitops.RunOptions{Dir: dir, Timeout: 5 * time.Second}, "diff", base+"...HEAD", "--"); err == nil {
		return res.Stdout
	}
	if res, err := gitops.RunGit(ctx, gitops.RunOptions{Dir: dir, Timeout: 5 * time.Second}, "diff", base+"..HEAD", "--"); err == nil {
		return res.Stdout
	}
	return ""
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

func resolveRunnerLayerPath(wsPath, layerPath string, roleHint ...string) string {
	return config.ResolveLayerPath(wsPath, layerPath, roleHint...)
}

func newSubagentRunID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "sub-" + hex.EncodeToString(b[:])
}
