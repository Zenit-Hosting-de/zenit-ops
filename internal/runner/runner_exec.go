package runner

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

type jobExecResult struct {
	status      JobStatus
	errMsg      string
	output      string
	finishedAt  time.Time
	totalTokens int64
	costUSD     float64
}

func (r *Runner) executeJob(ctx context.Context, job Job) (res jobExecResult) {
	defer func() {
		if rec := recover(); rec != nil {
			res.status = JobFailed
			res.errMsg = fmt.Sprintf("Interner Fehler abgefangen (Auto-Recovery): %v", rec)
			res.finishedAt = time.Now().UTC()
			if r.bus != nil {
				r.bus.Publish(bus.Event{
					WorkspaceID:  job.WorkspaceID,
					Provider:     job.Provider,
					AgentName:    job.AgentName,
					RunID:        job.RunID,
					SpanID:       job.SpanID,
					ParentSpanID: job.ParentSpanID,
					Subagent:     job.Subagent,
					Type:         bus.EventError,
					Message:      res.errMsg,
					Data:         map[string]any{"jobId": job.ID, "status": JobFailed, "recoveredPanic": true},
				})
			}
		}
	}()

	prov, ok := r.registry.Get(job.Provider)
	if !ok {
		return jobExecResult{status: JobFailed, errMsg: "provider not found", finishedAt: time.Now().UTC()}
	}

	var watchdog *providers.IdleWatchdog
	execCtx := ctx
	if job.TimeoutSec > 0 {
		watchdog = providers.NewIdleWatchdog(ctx, time.Duration(job.TimeoutSec)*time.Second, job.WorkspacePath)
		execCtx = watchdog.Context()
		defer watchdog.Stop()
	}

	// Capture git status baseline for read-only subagent enforcement.
	isReadOnly := strings.EqualFold(job.Access, config.AccessReadOnly)
	var beforeFiles map[string]string
	if isReadOnly && strings.TrimSpace(job.WorkspacePath) != "" {
		beforeFiles = snapshotGitDirtyFiles(job.WorkspacePath)
	}

	r.bus.Publish(bus.Event{
		WorkspaceID:  job.WorkspaceID,
		Provider:     job.Provider,
		AgentName:    job.AgentName,
		RunID:        job.RunID,
		SpanID:       job.SpanID,
		ParentSpanID: job.ParentSpanID,
		Subagent:     job.Subagent,
		Type:         bus.EventTask,
		Message:      fmt.Sprintf("Starte %s (%s) — Job %s", prov.Name(), job.Mode, job.ID),
		Data:         map[string]any{"jobId": job.ID, "mode": job.Mode, "subagent": job.Subagent, "access": job.Access},
	})

	outputBuf := newBoundedTailBuffer(maxJobOutputBufferBytes)
	recordedExactUsage := false
	usageMeta := telemetry.UsageMeta{
		Model:         job.Model,
		Purpose:       job.Mode,
		AgentName:     job.AgentName,
		LayerID:       job.LayerID,
		TaskSummary:   job.TaskSummary,
		JobID:         job.ID,
		ContextTokens: job.ContextTokens,
	}

	err := prov.Run(execCtx, providers.RunRequest{
		WorkspaceID:   job.WorkspaceID,
		WorkspacePath: job.WorkspacePath,
		Prompt:        job.Prompt,
		AgentName:     job.AgentName,
		Mode:          job.Mode,
		Model:         job.Model,
		Effort:        job.Effort,
		ReadOnly:      isReadOnly,
		AllowedTools:  job.AllowedTools,
	}, func(line providers.ParsedLine) {
		watchdog.Touch()
		outputBuf.WriteString(line.Message)
		outputBuf.WriteByte('\n')

		if line.Usage != nil {
			rec := r.tracker.RecordFromHintWithMeta(job.WorkspaceID, job.Provider, line.Usage, usageMeta)
			recordedExactUsage = true
			res.totalTokens += rec.TotalTokens
			res.costUSD += rec.CostUSD
			r.bus.Publish(bus.Event{
				WorkspaceID:  job.WorkspaceID,
				Provider:     job.Provider,
				AgentName:    "telemetry",
				RunID:        job.RunID,
				SpanID:       job.SpanID,
				ParentSpanID: job.ParentSpanID,
				Subagent:     job.Subagent,
				Type:         bus.EventMetric,
				Message:      fmt.Sprintf("Tokens (%s): %d in / %d out / %d cache — $%.4f", rec.Source, rec.InputTokens, rec.OutputTokens, rec.CacheReadTokens+rec.CacheWriteTokens, rec.CostUSD),
				Data:         map[string]any{"usage": rec, "jobId": job.ID},
			})
		} else if parsedRec, ok := telemetry.ParseUsageLine(job.WorkspaceID, job.Provider, line.Raw); ok {
			telemetry.ApplyMeta(parsedRec, usageMeta)
			rec := r.tracker.Record(*parsedRec)
			recordedExactUsage = true
			res.totalTokens += rec.TotalTokens
			res.costUSD += rec.CostUSD
			r.bus.Publish(bus.Event{
				WorkspaceID:  job.WorkspaceID,
				Provider:     job.Provider,
				AgentName:    "telemetry",
				RunID:        job.RunID,
				SpanID:       job.SpanID,
				ParentSpanID: job.ParentSpanID,
				Subagent:     job.Subagent,
				Type:         bus.EventMetric,
				Message:      fmt.Sprintf("Tokens (%s): %d in / %d out — $%.4f", rec.Source, rec.InputTokens, rec.OutputTokens, rec.CostUSD),
				Data:         map[string]any{"usage": rec, "jobId": job.ID},
			})
		}

		evData := line.Data
		if line.ToolName != "" {
			if evData == nil {
				evData = map[string]any{}
			}
			evData["toolName"] = line.ToolName
		}
		r.bus.Publish(bus.Event{
			WorkspaceID:  job.WorkspaceID,
			Provider:     job.Provider,
			AgentName:    line.AgentName,
			RunID:        job.RunID,
			SpanID:       job.SpanID,
			ParentSpanID: job.ParentSpanID,
			Subagent:     job.Subagent,
			Type:         line.EventType,
			Message:      line.Message,
			Data:         evData,
		})
	})

	res.output = gitops.TruncateUTF8Tail(strings.TrimSpace(outputBuf.String()), 32*1024)

	// Character-based fallback if provider emitted no structured usage figures
	if !recordedExactUsage && (len(job.Prompt) > 0 || outputBuf.TotalBytes() > 0) {
		fallback := telemetry.EstimateFallbackWithMeta(job.WorkspaceID, job.Provider, job.Prompt, "", usageMeta)
		if outTotal := outputBuf.TotalBytes(); outTotal > 0 {
			outTokens := outTotal / 4
			if outTotal%4 != 0 {
				outTokens++
			}
			fallback.OutputTokens = outTokens
			fallback.TotalTokens = fallback.InputTokens + outTokens
			fallback.CostUSD = telemetry.EstimateCostUSDForModel(fallback.Provider, fallback.Model, fallback.InputTokens, fallback.OutputTokens, fallback.CacheReadTokens, fallback.CacheWriteTokens)
		}
		rec := r.tracker.Record(fallback)
		res.totalTokens += rec.TotalTokens
		res.costUSD += rec.CostUSD
		r.bus.Publish(bus.Event{
			WorkspaceID:  job.WorkspaceID,
			Provider:     job.Provider,
			AgentName:    "telemetry",
			RunID:        job.RunID,
			SpanID:       job.SpanID,
			ParentSpanID: job.ParentSpanID,
			Subagent:     job.Subagent,
			Type:         bus.EventMetric,
			Message:      fmt.Sprintf("Tokens [geschätzt / char-fallback]: ~%d in / ~%d out — ~$%.4f", rec.InputTokens, rec.OutputTokens, rec.CostUSD),
			Data:         map[string]any{"usage": rec, "estimated": true, "jobId": job.ID},
		})
	}

	res.finishedAt = time.Now().UTC()
	if watchdog.TimedOut() || errors.Is(err, context.DeadlineExceeded) {
		msg := fmt.Sprintf("Job %s nach Inaktivitäts-Timeout (%ds ohne Output/Aktivität) abgebrochen.", job.ID, job.TimeoutSec)
		r.bus.Publish(bus.Event{
			WorkspaceID:  job.WorkspaceID,
			Provider:     job.Provider,
			AgentName:    job.AgentName,
			RunID:        job.RunID,
			SpanID:       job.SpanID,
			ParentSpanID: job.ParentSpanID,
			Subagent:     job.Subagent,
			Type:         bus.EventError,
			Message:      msg,
			Data:         map[string]any{"jobId": job.ID, "status": JobFailed, "timeoutSec": job.TimeoutSec, "idleTimeout": true},
		})
		res.status = JobFailed
		res.errMsg = msg
		return res
	}
	if errors.Is(err, context.Canceled) {
		r.bus.Publish(bus.Event{
			WorkspaceID:  job.WorkspaceID,
			Provider:     job.Provider,
			AgentName:    "runner",
			RunID:        job.RunID,
			SpanID:       job.SpanID,
			ParentSpanID: job.ParentSpanID,
			Subagent:     job.Subagent,
			Type:         bus.EventHandoff,
			Message:      fmt.Sprintf("Job %s wurde per Kill-Switch gestoppt.", job.ID),
			Data:         map[string]any{"jobId": job.ID, "status": JobCanceled},
		})
		res.status = JobCanceled
		res.errMsg = "stopped by user"
		return res
	}
	if err != nil {
		r.bus.Publish(bus.Event{
			WorkspaceID:  job.WorkspaceID,
			Provider:     job.Provider,
			AgentName:    job.AgentName,
			RunID:        job.RunID,
			SpanID:       job.SpanID,
			ParentSpanID: job.ParentSpanID,
			Subagent:     job.Subagent,
			Type:         bus.EventError,
			Message:      fmt.Sprintf("Job %s fehlgeschlagen: %v", job.ID, err),
			Data:         map[string]any{"jobId": job.ID, "status": JobFailed},
		})
		res.status = JobFailed
		res.errMsg = err.Error()
		return res
	}

	// Verify read-only guardrail post-run if enforced.
	if isReadOnly && beforeFiles != nil {
		afterFiles := snapshotGitDirtyFiles(job.WorkspacePath)
		if violations := diffDirtySnapshots(beforeFiles, afterFiles); len(violations) > 0 {
			msg := fmt.Sprintf("Read-Only-Verletzung durch Subagent %s: unerlaubte Dateiänderungen erkannt (%s)", job.AgentName, strings.Join(violations, ", "))
			r.bus.Publish(bus.Event{
				WorkspaceID:  job.WorkspaceID,
				Provider:     job.Provider,
				AgentName:    job.AgentName,
				RunID:        job.RunID,
				SpanID:       job.SpanID,
				ParentSpanID: job.ParentSpanID,
				Subagent:     job.Subagent,
				Type:         bus.EventError,
				Message:      msg,
				Data:         map[string]any{"jobId": job.ID, "status": JobFailed, "violations": violations},
			})
			res.status = JobFailed
			res.errMsg = msg
			return res
		}
	}

	r.bus.Publish(bus.Event{
		WorkspaceID:  job.WorkspaceID,
		Provider:     job.Provider,
		AgentName:    job.AgentName,
		RunID:        job.RunID,
		SpanID:       job.SpanID,
		ParentSpanID: job.ParentSpanID,
		Subagent:     job.Subagent,
		Type:         bus.EventHandoff,
		Message:      fmt.Sprintf("Job %s abgeschlossen (Laufzeit %.1fs).", job.ID, res.finishedAt.Sub(job.StartedAt).Seconds()),
		Data:         map[string]any{"jobId": job.ID, "status": JobCompleted},
	})
	res.status = JobCompleted
	return res
}

func snapshotGitDirtyFiles(dir string) map[string]string {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	st := gitops.Status(ctx, dir)
	if !st.IsGitRepo {
		return nil
	}
	out := make(map[string]string, len(st.ChangedFiles))
	for _, ch := range st.ChangedFiles {
		out[ch.Path] = ch.Status
	}
	return out
}

func isEphemeralReadOnlyPath(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return true
	}
	p := strings.ToLower(filepath.ToSlash(filepath.Clean(trimmed)))
	p = strings.TrimPrefix(p, "./")
	if p == "" || p == "." {
		return true
	}
	base := filepath.Base(p)
	switch base {
	case "handoff.md", "contracts.md", ".ds_store", "thumbs.db":
		return true
	}
	for _, ext := range []string{".log", ".tmp", ".jsonl", ".pid", ".bak"} {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}
	for _, prefix := range []string{
		".zenit-graph/", ".angular/", ".cache/",
		"state/", "logs/", "coverage/", "testresults/",
	} {
		if strings.HasPrefix(p, prefix) || strings.Contains(p, "/"+prefix) {
			return true
		}
	}
	return false
}

func diffDirtySnapshots(before, after map[string]string) []string {
	var changed []string
	for p, st := range after {
		if isEphemeralReadOnlyPath(p) {
			continue
		}
		if prev, ok := before[p]; !ok || prev != st {
			changed = append(changed, p)
		}
	}
	sort.Strings(changed)
	return changed
}
