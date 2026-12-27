package scheduler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
)

type chainStateKeyType struct{}

type chainState struct {
	depth   int
	visited map[string]bool
}

func chainStateFromContext(ctx context.Context) chainState {
	if ctx != nil {
		if cs, ok := ctx.Value(chainStateKeyType{}).(chainState); ok {
			return cs
		}
	}
	return chainState{depth: 0, visited: map[string]bool{}}
}

func normalizeTriggerEvent(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case TriggerPipelineCompleted:
		return TriggerPipelineCompleted
	case TriggerDeploySucceeded:
		return TriggerDeploySucceeded
	case TriggerDeployFailed:
		return TriggerDeployFailed
	default:
		return TriggerSchedule
	}
}

func normalizeNotifyOn(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case NotifyOnAlways:
		return NotifyOnAlways
	case NotifyOnSuccess:
		return NotifyOnSuccess
	case NotifyOnError:
		return NotifyOnError
	default:
		return ""
	}
}

func shouldNotify(notifyOn string, ok bool) bool {
	switch normalizeNotifyOn(notifyOn) {
	case NotifyOnAlways:
		return true
	case NotifyOnSuccess:
		return ok
	default: // "error" or empty defaults to alert on failure
		return !ok
	}
}

func (e *Engine) handleBusEvent(ctx context.Context, ev bus.Event) {
	wsID := strings.TrimSpace(ev.WorkspaceID)
	if wsID == "" || ev.Data == nil {
		return
	}
	if rawEv, ok := ev.Data["event"].(string); ok {
		evName := normalizeTriggerEvent(rawEv)
		if evName != "" {
			e.TriggerEvent(ctx, wsID, evName)
			return
		}
	}
	if ev.Provider == "pipeline" {
		if status, ok := ev.Data["pipelineStatus"].(string); ok && strings.EqualFold(strings.TrimSpace(status), "DONE") {
			e.TriggerEvent(ctx, wsID, TriggerPipelineCompleted)
		}
	}
}

// TriggerEvent dispatches all enabled automations in workspaceID subscribed to eventName.
// Returns the number of dispatched tasks.
func (e *Engine) TriggerEvent(ctx context.Context, workspaceID, eventName string) int {
	wsID := strings.TrimSpace(workspaceID)
	evName := normalizeTriggerEvent(eventName)
	if wsID == "" || evName == "" {
		return 0
	}
	if ctx == nil {
		ctx = context.Background()
	}

	type queued struct {
		task       Task
		prevStatus string
		ctx        context.Context
		cancel     context.CancelFunc
	}

	e.mu.Lock()
	execFn := e.exec
	if execFn == nil {
		e.mu.Unlock()
		return 0
	}
	var items []queued
	for i := range e.tasks {
		t := &e.tasks[i]
		if t.WorkspaceID != wsID || !t.Enabled || t.TriggerEvent != evName || e.running[t.ID] {
			continue
		}
		taskCtx, taskCancel := context.WithCancel(ctx)
		prevStatus := t.LastStatus
		e.running[t.ID] = true
		e.cancelFuncs[t.ID] = runningCancel{wsID: t.WorkspaceID, cancel: taskCancel}
		t.LastStatus = StatusRunning
		items = append(items, queued{
			task:       cloneTask(*t),
			prevStatus: prevStatus,
			ctx:        taskCtx,
			cancel:     taskCancel,
		})
	}
	e.mu.Unlock()

	now := e.now()
	for _, item := range items {
		e.activeWG.Add(1)
		go func(q queued) {
			defer e.activeWG.Done()
			select {
			case e.sem <- struct{}{}:
				defer func() { <-e.sem }()
			case <-q.ctx.Done():
				q.cancel()
				e.mu.Lock()
				delete(e.running, q.task.ID)
				delete(e.cancelFuncs, q.task.ID)
				if curIdx := e.findIndexLocked(q.task.WorkspaceID, q.task.ID); curIdx >= 0 && e.tasks[curIdx].LastStatus == StatusRunning {
					e.tasks[curIdx].LastStatus = q.prevStatus
				}
				e.mu.Unlock()
				return
			}
			_, _ = e.executeReservedTask(q.ctx, q.cancel, q.task, execFn, now)
		}(item)
	}
	return len(items)
}

func (e *Engine) dispatchChainedTask(workspaceID, taskID string, nextState chainState) {
	e.mu.Lock()
	execFn := e.exec
	if execFn == nil || e.running[taskID] {
		e.mu.Unlock()
		return
	}
	idx := e.findIndexLocked(workspaceID, taskID)
	if idx < 0 || !e.tasks[idx].Enabled {
		e.mu.Unlock()
		return
	}
	taskCtx, taskCancel := context.WithCancel(context.WithValue(context.Background(), chainStateKeyType{}, nextState))
	prevStatus := e.tasks[idx].LastStatus
	e.running[taskID] = true
	e.cancelFuncs[taskID] = runningCancel{wsID: workspaceID, cancel: taskCancel}
	e.tasks[idx].LastStatus = StatusRunning
	snap := cloneTask(e.tasks[idx])
	e.mu.Unlock()

	now := e.now()
	e.activeWG.Add(1)
	go func() {
		defer e.activeWG.Done()
		select {
		case e.sem <- struct{}{}:
			defer func() { <-e.sem }()
		case <-taskCtx.Done():
			taskCancel()
			e.mu.Lock()
			delete(e.running, snap.ID)
			delete(e.cancelFuncs, snap.ID)
			if curIdx := e.findIndexLocked(snap.WorkspaceID, snap.ID); curIdx >= 0 && e.tasks[curIdx].LastStatus == StatusRunning {
				e.tasks[curIdx].LastStatus = prevStatus
			}
			e.mu.Unlock()
			return
		}
		_, _ = e.executeReservedTask(taskCtx, taskCancel, snap, execFn, now)
	}()
}

func (e *Engine) fireCompletionNotify(task Task, ok bool, summary string, durSec float64) {
	targetURL := strings.TrimSpace(task.NotifyWebhookURL)
	if targetURL == "" {
		return
	}
	webhookPolicy := netguard.URLPolicy{
		AllowLoopback: true,
		BlockSelf:     true,
		BlockMetadata: true,
	}
	parsedURL, err := netguard.ValidateOutboundURL(targetURL, webhookPolicy)
	if err != nil {
		return
	}
	status := "ok"
	emoji := "✅"
	if !ok {
		status = "error"
		emoji = "❌"
	}
	msg := fmt.Sprintf("%s [Zenit Ops] %s (%s): %s (%.1fs)", emoji, task.Name, task.Kind, summary, durSec)
	payload, err := json.Marshal(map[string]any{
		"event":       "automation." + status,
		"workspaceId": task.WorkspaceID,
		"taskId":      task.ID,
		"taskName":    task.Name,
		"kind":        task.Kind,
		"status":      status,
		"ok":          ok,
		"summary":     summary,
		"durationSec": durSec,
		"timestamp":   e.now().Format(time.RFC3339),
		"content":     msg, // Discord compatible
		"text":        msg, // Slack compatible
	})
	if err != nil {
		return
	}
	e.activeWG.Add(1)
	go func() {
		defer e.activeWG.Done()
		reqCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodPost, parsedURL.String(), bytes.NewReader(payload))
		if reqErr != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Zenit-Ops-Automation/1.0")
		client := netguard.NewHardenedHTTPClient(10*time.Second, 5, webhookPolicy)
		if tr, ok := client.Transport.(*http.Transport); ok {
			defer tr.CloseIdleConnections()
		}
		resp, doErr := client.Do(req)
		if doErr != nil {
			return
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()
}
