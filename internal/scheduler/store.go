package scheduler

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func clampInterval(minutes int) int {
	if minutes <= 0 {
		return DefaultIntervalMinutes
	}
	if minutes < MinIntervalMinutes {
		return MinIntervalMinutes
	}
	if minutes > MaxIntervalMinutes {
		return MaxIntervalMinutes
	}
	return minutes
}

func clampTimeoutMinutes(minutes int) int {
	if minutes <= 0 {
		return DefaultTimeoutMinutes
	}
	if minutes < MinTimeoutMinutes {
		return MinTimeoutMinutes
	}
	if minutes > MaxTimeoutMinutes {
		return MaxTimeoutMinutes
	}
	return minutes
}

func clampMaxRetries(n int) int {
	if n <= MinMaxRetries {
		return MinMaxRetries
	}
	if n > MaxMaxRetries {
		return MaxMaxRetries
	}
	return n
}

func computeNextRun(task Task, after time.Time) (time.Time, error) {
	ref := after.UTC()
	if expr := strings.TrimSpace(task.CronExpr); expr != "" {
		sched, err := ParseCron(expr)
		if err != nil {
			return time.Time{}, err
		}
		return sched.Next(ref)
	}
	return ref.Add(time.Duration(clampInterval(task.IntervalMinutes)) * time.Minute), nil
}

func (e *Engine) now() time.Time {
	if e.nowFn != nil {
		return e.nowFn().UTC()
	}
	return time.Now().UTC()
}

func (e *Engine) findIndexLocked(workspaceID, id string) int {
	for i := range e.tasks {
		if e.tasks[i].ID == id && (workspaceID == "" || e.tasks[i].WorkspaceID == workspaceID) {
			return i
		}
	}
	return -1
}

func (e *Engine) load() error {
	raw, err := os.ReadFile(e.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return e.saveTasksLocked([]Task{})
		}
		return fmt.Errorf("read schedules.json: %w", err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		e.tasks = []Task{}
		return nil
	}

	var loaded []Task
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return fmt.Errorf("parse schedules.json: %w", err)
	}
	if loaded == nil {
		loaded = []Task{}
	}

	now := e.now()
	coalesced := false
	for i := range loaded {
		loaded[i].IntervalMinutes = clampInterval(loaded[i].IntervalMinutes)
		loaded[i].TimeoutMinutes = clampTimeoutMinutes(loaded[i].TimeoutMinutes)
		loaded[i].MaxRetries = clampMaxRetries(loaded[i].MaxRetries)
		if loaded[i].LastStatus == StatusRunning {
			loaded[i].LastStatus = ""
			coalesced = true
		}
		if len(loaded[i].History) > MaxHistoryEntries {
			loaded[i].History = append([]RunLog(nil), loaded[i].History[len(loaded[i].History)-MaxHistoryEntries:]...)
		}
		// Missed-run coalesce on startup: advance stale NextRunAt cleanly into the future
		// instead of firing a stampede of missed schedules immediately on daemon restart.
		if loaded[i].Enabled && (loaded[i].NextRunAt == nil || loaded[i].NextRunAt.Before(now)) {
			if nextRun, err := computeNextRun(loaded[i], now); err == nil {
				loaded[i].NextRunAt = &nextRun
				coalesced = true
			}
		}
	}
	e.tasks = loaded
	if coalesced {
		_ = e.saveTasksLocked(e.tasks)
	}
	return nil
}

func (e *Engine) saveTasksLocked(list []Task) error {
	if list == nil {
		list = []Task{}
	}
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal schedules: %w", err)
	}

	dir := filepath.Dir(e.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create scheduler dir: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".schedules-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp schedules file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp schedules file: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp schedules file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp schedules file: %w", err)
	}
	if err := os.Rename(tmpPath, e.path); err != nil {
		return fmt.Errorf("rename schedules file: %w", err)
	}
	cleanup = false
	return nil
}

func cloneTask(t Task) Task {
	cp := t
	if t.LastRunAt != nil {
		v := t.LastRunAt.UTC()
		cp.LastRunAt = &v
	}
	if t.NextRunAt != nil {
		v := t.NextRunAt.UTC()
		cp.NextRunAt = &v
	}
	if len(t.History) > 0 {
		cp.History = make([]RunLog, len(t.History))
		copy(cp.History, t.History)
	} else {
		cp.History = nil
	}
	return cp
}

func resolveWorkspaceLayer(ws config.Workspace, layerFilter string) (repoPath, layerID, layerName string, err error) {
	filter := strings.TrimSpace(layerFilter)
	if len(ws.Layers) == 0 {
		if filter == "" || filter == "root" {
			name := strings.TrimSpace(ws.Name)
			if name == "" {
				name = "Workspace"
			}
			return ws.Path, "root", name, nil
		}
		return "", "", "", fmt.Errorf("layer %q not found", filter)
	}

	for _, l := range ws.Layers {
		if l.ID == filter {
			p := config.ResolveLayerPath(ws.Path, l.Path, l.Role)
			name := strings.TrimSpace(l.Name)
			if name == "" {
				name = l.ID
			}
			return p, l.ID, name, nil
		}
	}
	return "", "", "", fmt.Errorf("layer %q not found", filter)
}

func resolveModelForPressure(ws config.Workspace, task Task) string {
	if m := strings.TrimSpace(task.Model); m != "" {
		return m
	}
	provider := strings.TrimSpace(task.Provider)
	if provider == "" {
		provider = strings.TrimSpace(ws.DefaultProvider)
	}
	switch provider {
	case "antigravity":
		return "gemini-4-neon"
	case "claude-code":
		return "claude-sonnet-4-6"
	case "codex":
		return "gpt-5.4"
	default:
		return provider
	}
}

func compactSnippet(s string, maxRunes int) string {
	collapsed := strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if collapsed == "" || maxRunes <= 0 {
		return ""
	}
	if utf8.RuneCountInString(collapsed) <= maxRunes {
		return collapsed
	}
	count := 0
	for idx := range collapsed {
		if count == maxRunes-3 {
			return strings.TrimRight(collapsed[:idx], " ,;:") + "..."
		}
		count++
	}
	return collapsed
}

func roundSec(d time.Duration) float64 {
	return math.Round(d.Seconds()*100) / 100
}

func newTaskID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "sched-" + hex.EncodeToString(b[:])
}
