package providers

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// IdleWatchdog cancels a derived context only when a running agent produces neither
// stream activity (via Touch) nor filesystem modifications inside workDir for at least
// idleLimit. Active agents that continue streaming output or editing files are never
// interrupted by an arbitrary short wall-clock cutoff.
type IdleWatchdog struct {
	ctx        context.Context
	cancel     context.CancelFunc
	idleLimit  time.Duration
	workDir    string
	lastActive atomic.Int64 // UnixNano
	triggered  atomic.Bool
	done       chan struct{}
	stopOnce   sync.Once
}

// NewIdleWatchdog starts an inactivity/stall watchdog bound to parent.
// If idleLimit <= 0, no automatic timeout is enforced (only parent cancellation applies).
func NewIdleWatchdog(parent context.Context, idleLimit time.Duration, workDir string) *IdleWatchdog {
	ctx, cancel := context.WithCancel(parent)
	w := &IdleWatchdog{
		ctx:       ctx,
		cancel:    cancel,
		idleLimit: idleLimit,
		workDir:   strings.TrimSpace(workDir),
		done:      make(chan struct{}),
	}
	w.lastActive.Store(time.Now().UnixNano())

	if idleLimit > 0 {
		go w.monitor(parent)
	}
	return w
}

// Context returns the watchdog-managed context to pass to provider execution.
func (w *IdleWatchdog) Context() context.Context {
	return w.ctx
}

// Touch records live agent activity (stdout/stderr/tool/thought event) and resets the stall timer.
func (w *IdleWatchdog) Touch() {
	if w == nil {
		return
	}
	w.lastActive.Store(time.Now().UnixNano())
}

// LastActivity returns the timestamp of the most recent recorded agent activity.
func (w *IdleWatchdog) LastActivity() time.Time {
	if w == nil {
		return time.Time{}
	}
	ns := w.lastActive.Load()
	if ns <= 0 {
		return time.Time{}
	}
	return time.Unix(0, ns).UTC()
}

// TimedOut reports whether the watchdog cancelled the context due to inactivity/stall.
func (w *IdleWatchdog) TimedOut() bool {
	if w == nil {
		return false
	}
	return w.triggered.Load()
}

// Stop releases the monitor goroutine and cancels the derived context.
func (w *IdleWatchdog) Stop() {
	if w == nil {
		return
	}
	w.stopOnce.Do(func() {
		close(w.done)
		w.cancel()
	})
}

func (w *IdleWatchdog) monitor(parent context.Context) {
	poll := 5 * time.Second
	if quarter := w.idleLimit / 4; quarter < poll {
		poll = quarter
	}
	if poll < 25*time.Millisecond {
		poll = 25 * time.Millisecond
	}

	ticker := time.NewTicker(poll)
	defer ticker.Stop()

	for {
		select {
		case <-w.done:
			return
		case <-parent.Done():
			w.cancel()
			return
		case now := <-ticker.C:
			last := time.Unix(0, w.lastActive.Load())
			if now.Sub(last) < w.idleLimit {
				continue
			}

			// Before declaring the agent stuck, check if files in the working directory
			// were modified more recently than lastActive (covers CLIs that buffer stdout
			// while editing files or running builds/tests).
			if w.workDir != "" && w.idleLimit >= 5*time.Second {
				if newest, ok := latestWorkDirActivity(w.workDir, last); ok && newest.After(last) {
					w.lastActive.Store(newest.UnixNano())
					if time.Since(newest) < w.idleLimit {
						continue
					}
				}
			}

			w.triggered.Store(true)
			w.cancel()
			return
		}
	}
}

// resolveGitDir returns the effective git metadata directory for workDir.
// It handles both standard repositories (.git directory) and git worktrees/submodules
// where .git is a regular file containing a "gitdir: <path>" pointer.
func resolveGitDir(workDir string) string {
	dotGit := filepath.Join(workDir, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		return ""
	}
	if info.IsDir() {
		return dotGit
	}

	raw, err := os.ReadFile(dotGit)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if len(line) >= 7 && strings.EqualFold(line[:7], "gitdir:") {
			target := strings.TrimSpace(line[7:])
			if target == "" {
				return ""
			}
			if !filepath.IsAbs(target) {
				target = filepath.Clean(filepath.Join(workDir, target))
			}
			if st, statErr := os.Stat(target); statErr == nil && st.IsDir() {
				return target
			}
			return ""
		}
	}
	return ""
}

const maxWorkDirClockSkew = 5 * time.Minute

// latestWorkDirActivity scans workDir (bounded to prevent overhead on huge repos)
// to detect file writes or git index updates newer than since.
func latestWorkDirActivity(workDir string, since time.Time) (time.Time, bool) {
	var newest time.Time
	// A far-future mtime (touch -d 2099 …) would count as activity forever and disable the timeout;
	// the slack keeps fresh files on clock-skewed network filesystems/containers counting.
	latestPlausible := time.Now().Add(maxWorkDirClockSkew)
	consider := func(t time.Time) {
		if t.After(newest) && !t.After(latestPlausible) {
			newest = t
		}
	}

	// Fast-path git metadata checks (supports standard .git dirs and worktree .git files)
	if gitDir := resolveGitDir(workDir); gitDir != "" {
		for _, rel := range []string{
			"index",
			"HEAD",
			filepath.Join("logs", "HEAD"),
		} {
			if st, err := os.Stat(filepath.Join(gitDir, rel)); err == nil {
				consider(st.ModTime())
			}
		}
		if newest.After(since) {
			return newest, true
		}
	}

	// Breadth-first bounded scan over workspace files (skipping heavy dependency/build dirs).
	// BFS + per-directory sampling ensures one large early directory cannot exhaust the budget
	// and starve sibling source directories later in alphabetical order.
	const (
		maxEntries      = 15000
		maxFilesPerDir  = 400
		maxScanDuration = 300 * time.Millisecond
	)
	deadline := time.Now().Add(maxScanDuration)
	visited := 0
	queue := []string{workDir}

	for len(queue) > 0 && visited < maxEntries {
		dir := queue[0]
		queue = queue[1:]

		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}

		var files []fs.DirEntry
		for _, d := range entries {
			// Skip symlinks to prevent directory loops or escaping the workspace root.
			if d.Type()&fs.ModeSymlink != 0 {
				continue
			}
			if d.IsDir() {
				if shouldSkipWatchdogDir(d.Name()) {
					continue
				}
				queue = append(queue, filepath.Join(dir, d.Name()))
				continue
			}
			files = append(files, d)
		}

		if len(files) == 0 {
			continue
		}

		step := 1
		if len(files) > maxFilesPerDir {
			step = len(files) / maxFilesPerDir
			if step < 1 {
				step = 1
			}
		}

		checkFile := func(d fs.DirEntry) bool {
			visited++
			if info, statErr := d.Info(); statErr == nil {
				consider(info.ModTime())
				if newest.After(since) {
					return true
				}
			}
			return false
		}

		for i := 0; i < len(files) && visited < maxEntries; i += step {
			if checkFile(files[i]) {
				return newest, true
			}
			if visited&0xff == 0 && time.Now().After(deadline) {
				return newest, newest.After(since)
			}
		}
		// Always check the last entry in a sampled directory (often the newest file).
		if step > 1 && len(files) > 1 && visited < maxEntries {
			if checkFile(files[len(files)-1]) {
				return newest, true
			}
		}
	}

	return newest, newest.After(since)
}

func shouldSkipWatchdogDir(name string) bool {
	switch strings.ToLower(name) {
	case ".git", ".hg", ".svn",
		"node_modules", "vendor", ".pnpm-store", ".yarn",
		"dist", "build", "target",
		".angular", ".next", ".nuxt", ".svelte-kit", ".turbo", ".cache", ".parcel-cache",
		".gradle", ".mvn",
		".zenit-graph", "__pycache__", ".venv", "venv", ".mypy_cache", ".pytest_cache", ".ruff_cache",
		"coverage", ".nyc_output":
		return true
	}
	return false
}
