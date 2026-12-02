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

// latestWorkDirActivity scans workDir (bounded to prevent overhead on huge repos)
// to detect file writes or git index updates newer than since.
func latestWorkDirActivity(workDir string, since time.Time) (time.Time, bool) {
	var newest time.Time
	consider := func(t time.Time) {
		if t.After(newest) {
			newest = t
		}
	}

	// Fast-path git metadata checks (index, HEAD, logs)
	for _, rel := range []string{
		filepath.Join(".git", "index"),
		filepath.Join(".git", "HEAD"),
		filepath.Join(".git", "logs", "HEAD"),
	} {
		if st, err := os.Stat(filepath.Join(workDir, rel)); err == nil {
			consider(st.ModTime())
		}
	}
	if newest.After(since) {
		return newest, true
	}

	// Bounded walk over workspace files (skipping heavy dependency/build dirs)
	const maxEntries = 2000
	visited := 0
	_ = filepath.WalkDir(workDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != workDir && shouldSkipWatchdogDir(name) {
				return filepath.SkipDir
			}
			return nil
		}
		visited++
		if visited > maxEntries {
			return filepath.SkipAll
		}
		if info, statErr := d.Info(); statErr == nil {
			consider(info.ModTime())
			if newest.After(since) {
				return filepath.SkipAll
			}
		}
		return nil
	})

	return newest, newest.After(since)
}

func shouldSkipWatchdogDir(name string) bool {
	switch strings.ToLower(name) {
	case ".git", "node_modules", "vendor", "dist", "build", "target", ".angular", ".next", ".zenit-graph", "__pycache__", ".venv", "venv":
		return true
	}
	return false
}
