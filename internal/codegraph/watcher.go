package codegraph

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const defaultWatchInterval = 6 * time.Second

// repoFingerprint is a fast, cross-platform snapshot of non-ignored source files in a repository.
type repoFingerprint struct {
	FileCount int
	XorHash   uint64
	SumHash   uint64
	Files     map[string]uint64
}

type watchTarget struct {
	workspaceID string
	repoPath    string
	key         string
}

// SetWatchPaths registers explicit repository directories to monitor in addition to (or without) config.Store.
func (e *Engine) SetWatchPaths(paths []string) {
	seen := make(map[string]struct{}, len(paths))
	cleaned := make([]string, 0, len(paths))
	for _, raw := range paths {
		cleanRoot, key, err := normalizeEngineRoot(raw)
		if err != nil {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		cleaned = append(cleaned, cleanRoot)
	}

	e.watcherMu.Lock()
	e.watchPaths = cleaned
	e.watcherMu.Unlock()

	targets := e.collectWatchTargets()
	e.watcherMu.Lock()
	e.watcherStatus.WatchedRepos = len(targets)
	e.watcherMu.Unlock()
}

// StartWatcher launches a lightweight, cross-platform background goroutine that detects source file
// changes via fast directory fingerprints and automatically rebuilds stale repository graphs.
func (e *Engine) StartWatcher(ctx context.Context, interval time.Duration) {
	if ctx == nil {
		ctx = context.Background()
	}
	if interval <= 0 {
		interval = defaultWatchInterval
	}
	pollSec := int(interval / time.Second)
	if pollSec < 1 {
		pollSec = 1
	}

	e.watcherMu.Lock()
	if e.watcherRunning {
		e.watcherMu.Unlock()
		return
	}
	watchCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	e.watcherRunning = true
	e.watcherCancel = cancel
	e.watcherDone = done
	e.pollIntervalSec = pollSec
	e.watcherStatus.Running = true
	e.watcherStatus.Enabled = e.watcherEnabled
	e.watcherStatus.PollIntervalSec = pollSec
	e.watcherMu.Unlock()

	go func() {
		defer func() {
			e.watcherMu.Lock()
			e.watcherRunning = false
			e.watcherStatus.Running = false
			e.watcherCancel = nil
			e.watcherMu.Unlock()
			close(done)
		}()

		// Capture initial fingerprints immediately so baseline settles without spurious rebuilds.
		e.watcherTick(watchCtx, true)

		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-watchCtx.Done():
				return
			case <-ticker.C:
				e.watcherTick(watchCtx, false)
			}
		}
	}()
}

// StopWatcher cleanly cancels the background watcher goroutine and waits for it to exit.
// Safe to call multiple times or when the watcher was never started.
func (e *Engine) StopWatcher() {
	e.watcherMu.Lock()
	cancel := e.watcherCancel
	done := e.watcherDone
	e.watcherMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

// SetWatcherEnabled toggles live automatic graph rebuilds without stopping the background watcher loop.
func (e *Engine) SetWatcherEnabled(enabled bool) WatcherStatus {
	e.watcherMu.Lock()
	e.watcherEnabled = enabled
	e.watcherStatus.Enabled = enabled
	e.watcherMu.Unlock()
	return e.WatcherStatus()
}

// WatcherStatus returns a thread-safe snapshot of the current background graph watcher state.
func (e *Engine) WatcherStatus() WatcherStatus {
	e.watcherMu.Lock()
	st := e.watcherStatus
	st.Running = e.watcherRunning
	st.Enabled = e.watcherEnabled
	if e.pollIntervalSec > 0 {
		st.PollIntervalSec = e.pollIntervalSec
	}
	if st.LastCheckAt != nil {
		cp := *st.LastCheckAt
		st.LastCheckAt = &cp
	}
	if st.LastRebuildAt != nil {
		cp := *st.LastRebuildAt
		st.LastRebuildAt = &cp
	}
	e.watcherMu.Unlock()

	if hits, misses := e.cacheHits.Load(), e.cacheMisses.Load(); hits+misses > 0 {
		st.CacheHitRate = clampPercent(int((hits * 100) / (hits + misses)))
	}
	return st
}

// SyncWorkspace immediately rebuilds ws.Path, refreshes its watcher fingerprint, and best-effort
// rebuilds all additional configured workspace layers.
func (e *Engine) SyncWorkspace(ws config.Workspace) (*CodeGraphSummary, WatcherStatus, error) {
	wsBase := resolveRepoPath("", ws.Path)
	if wsBase == "" && len(ws.Layers) > 0 {
		wsBase = resolveRepoPath("", ws.Layers[0].Path)
	}
	if wsBase == "" {
		return nil, e.WatcherStatus(), errors.New("workspace path must not be empty")
	}
	if config.IsProtectedClaudePath(wsBase) {
		return nil, e.WatcherStatus(), config.ErrProtectedPath
	}

	primaryGraph, err := e.Rebuild(wsBase)
	if err != nil {
		return nil, e.WatcherStatus(), err
	}

	if fp, fpErr := computeRepoFingerprint(wsBase); fpErr == nil {
		e.watcherMu.Lock()
		e.fingerprints[canonicalPathKey(wsBase)] = fp
		now := time.Now().UTC()
		e.watcherStatus.LastCheckAt = &now
		e.watcherMu.Unlock()
	}

	// Best-effort sync of all distinct layer repositories.
	seen := map[string]struct{}{canonicalPathKey(wsBase): {}}
	for _, layer := range ws.Layers {
		layerPath := resolveRepoPath(wsBase, layer.Path)
		if layerPath == "" || config.IsProtectedClaudePath(layerPath) {
			continue
		}
		key := canonicalPathKey(layerPath)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		if info, statErr := os.Stat(layerPath); statErr != nil || !info.IsDir() {
			continue
		}
		if _, lErr := e.Rebuild(layerPath); lErr == nil {
			if fp, fpErr := computeRepoFingerprint(layerPath); fpErr == nil {
				e.watcherMu.Lock()
				e.fingerprints[key] = fp
				e.watcherMu.Unlock()
			}
		}
	}

	return primaryGraph, e.WatcherStatus(), nil
}

func (e *Engine) watcherTick(ctx context.Context, isBaseline bool) {
	if ctx.Err() != nil {
		return
	}

	e.watcherMu.Lock()
	enabled := e.watcherEnabled
	e.watcherMu.Unlock()

	targets := e.collectWatchTargets()
	now := time.Now().UTC()

	e.watcherMu.Lock()
	e.watcherStatus.WatchedRepos = len(targets)
	e.watcherStatus.LastCheckAt = &now
	e.watcherMu.Unlock()

	if !enabled && !isBaseline {
		return
	}

	activeKeys := make(map[string]struct{}, len(targets))
	for _, target := range targets {
		if ctx.Err() != nil {
			return
		}
		activeKeys[target.key] = struct{}{}

		currFP, err := computeRepoFingerprint(target.repoPath)
		if err != nil {
			continue
		}

		e.watcherMu.Lock()
		prevFP, seen := e.fingerprints[target.key]
		if !seen || isBaseline {
			e.fingerprints[target.key] = currFP
			e.watcherMu.Unlock()
			continue
		}
		e.watcherMu.Unlock()

		if fingerprintsEqual(prevFP, currFP) {
			continue
		}

		changedCnt := diffFingerprintCount(prevFP, currFP)
		if changedCnt <= 0 {
			changedCnt = 1
		}

		start := time.Now()
		g, rebuildErr := e.Rebuild(target.repoPath)
		rebuildMs := time.Since(start).Milliseconds()

		if rebuildErr != nil {
			e.watcherMu.Lock()
			e.watcherStatus.LastError = rebuildErr.Error()
			e.watcherMu.Unlock()
			continue
		}

		rebuiltAt := time.Now().UTC()
		hitRate := e.computeCacheHitRate(g)

		e.watcherMu.Lock()
		e.fingerprints[target.key] = currFP
		e.watcherStatus.TotalAutoBuilds++
		e.watcherStatus.LastRebuildAt = &rebuiltAt
		e.watcherStatus.LastRebuildMs = rebuildMs
		e.watcherStatus.LastChangedCnt = changedCnt
		e.watcherStatus.CacheHitRate = hitRate
		e.watcherStatus.LastError = ""
		e.watcherMu.Unlock()

		if e.bus != nil {
			wsID := target.workspaceID
			if wsID == "" {
				wsID = "global"
			}
			nodeCnt := 0
			edgeCnt := 0
			fileCnt := 0
			if g != nil {
				nodeCnt = g.NodeCount
				edgeCnt = g.EdgeCount
				fileCnt = g.FileCount
			}
			e.bus.Publish(bus.Event{
				WorkspaceID: wsID,
				Provider:    "zenit-ops",
				AgentName:   "graph-watcher",
				Type:        bus.EventTask,
				Message: fmt.Sprintf("Code-Graph aktualisiert (%s: %d Datei(en) geändert, %d Knoten, %d Kanten in %dms)",
					filepath.Base(target.repoPath), changedCnt, nodeCnt, edgeCnt, rebuildMs),
				Data: map[string]any{
					"repoPath":     target.repoPath,
					"changedCount": changedCnt,
					"fileCount":    fileCnt,
					"nodeCount":    nodeCnt,
					"edgeCount":    edgeCnt,
					"rebuildMs":    rebuildMs,
				},
			})
		}
	}

	// Prune fingerprints for repos no longer watched.
	e.watcherMu.Lock()
	for k := range e.fingerprints {
		if _, ok := activeKeys[k]; !ok {
			delete(e.fingerprints, k)
		}
	}
	e.watcherMu.Unlock()
}

func (e *Engine) collectWatchTargets() []watchTarget {
	seen := make(map[string]struct{})
	targets := make([]watchTarget, 0)

	addTarget := func(wsID, rawPath string) {
		cleanRoot, key, err := normalizeEngineRoot(rawPath)
		if err != nil {
			return
		}
		if _, dup := seen[key]; dup {
			return
		}
		info, err := os.Stat(cleanRoot)
		if err != nil || !info.IsDir() {
			return
		}
		seen[key] = struct{}{}
		targets = append(targets, watchTarget{
			workspaceID: wsID,
			repoPath:    cleanRoot,
			key:         key,
		})
	}

	if e.store != nil {
		for _, ws := range e.store.ListWorkspaces() {
			if ws.Archived {
				continue
			}
			wsBase := resolveRepoPath("", ws.Path)
			if wsBase != "" {
				addTarget(ws.ID, wsBase)
			}
			for _, layer := range ws.Layers {
				layerPath := resolveRepoPath(wsBase, layer.Path)
				if layerPath != "" {
					addTarget(ws.ID, layerPath)
				}
			}
		}
	}

	e.watcherMu.Lock()
	manual := append([]string(nil), e.watchPaths...)
	e.watcherMu.Unlock()
	for _, p := range manual {
		addTarget("global", p)
	}

	return targets
}

// computeRepoFingerprint walks rootPath without reading file contents, skipping ignored/protected paths
// (.git, node_modules, dist, .zenit-graph, .claude, CLAUDE.md, .agentsignore) and hashing size ^ modTime.
func computeRepoFingerprint(rootPath string) (repoFingerprint, error) {
	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" || config.IsProtectedClaudePath(cleanRoot) {
		return repoFingerprint{}, config.ErrProtectedPath
	}

	info, err := os.Stat(cleanRoot)
	if err != nil {
		return repoFingerprint{}, err
	}
	if !info.IsDir() {
		return repoFingerprint{}, fs.ErrInvalid
	}

	ignores := loadIgnoreMatcher(cleanRoot)
	fp := repoFingerprint{
		Files: make(map[string]uint64, 64),
	}

	walkErr := filepath.WalkDir(cleanRoot, func(fullPath string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if fullPath == cleanRoot {
			return nil
		}

		rel, relErr := filepath.Rel(cleanRoot, fullPath)
		if relErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		name := d.Name()
		lowerName := strings.ToLower(name)

		// Strictly protect .claude/ and CLAUDE.md — never inspect or trigger rebuilds on them.
		if config.IsProtectedClaudePath(relSlash) || config.IsProtectedClaudePath(name) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			if defaultSkipDirs[name] || defaultSkipDirs[lowerName] {
				return filepath.SkipDir
			}
			if ignores.Match(relSlash, true) {
				return filepath.SkipDir
			}
			return nil
		}

		if fp.FileCount >= maxScanFiles {
			return fs.SkipAll
		}
		if skipFileNames[lowerName] {
			return nil
		}
		if strings.HasSuffix(lowerName, ".min.js") ||
			strings.HasSuffix(lowerName, ".min.css") ||
			strings.HasSuffix(lowerName, ".map") {
			return nil
		}
		if ignores.Match(relSlash, false) {
			return nil
		}

		ext := strings.ToLower(filepath.Ext(name))
		if binaryExtensions[ext] {
			return nil
		}
		if _, _, supported := detectLanguage(relSlash, ext); !supported && lowerName != "go.mod" {
			return nil
		}

		fi, statErr := d.Info()
		if statErr != nil || !fi.Mode().IsRegular() || fi.Size() > maxFileBytes {
			return nil
		}

		sig := uint64(fi.Size()) ^ uint64(fi.ModTime().UnixNano())
		entryHash := fnv64aString(relSlash) ^ (sig * 0x9e3779b97f4a7c15)

		fp.FileCount++
		fp.XorHash ^= entryHash
		fp.SumHash += entryHash
		fp.Files[relSlash] = sig
		return nil
	})
	if walkErr != nil && walkErr != fs.SkipAll {
		return repoFingerprint{}, walkErr
	}

	return fp, nil
}

func fingerprintsEqual(a, b repoFingerprint) bool {
	if a.FileCount != b.FileCount || a.XorHash != b.XorHash || a.SumHash != b.SumHash {
		return false
	}
	if len(a.Files) != len(b.Files) {
		return false
	}
	for k, v := range a.Files {
		if bv, ok := b.Files[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

func diffFingerprintCount(prev, curr repoFingerprint) int {
	changed := 0
	for k, v := range curr.Files {
		if pv, ok := prev.Files[k]; !ok || pv != v {
			changed++
		}
	}
	for k := range prev.Files {
		if _, ok := curr.Files[k]; !ok {
			changed++
		}
	}
	return changed
}

func fnv64aString(s string) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	var h uint64 = offset64
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= prime64
	}
	return h
}
