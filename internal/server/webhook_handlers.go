package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/webhooks"
)

const (
	webhookRateLimitPerMin       = 60
	webhookRateLimitBurst        = 20
	webhookRateLimitMaxEntries   = 4096
	webhookRateLimitEntryTTL     = 10 * time.Minute
	webhookRateLimitCleanupEvery = 64
	webhookPRReviewTimeout       = 5 * time.Minute
	webhookPRReviewMaxConcurrent = 4
)

var (
	webhookStoreCacheMu       sync.Mutex
	webhookStoreCache         = make(map[string]*webhooks.Store)
	inboundWebhookRateLimiter = newWebhookRateLimiter(webhookRateLimitPerMin, webhookRateLimitBurst, webhookRateLimitMaxEntries)
	inFlightDeliveriesMu      sync.Mutex
	inFlightDeliveries        = make(map[string]bool)
	inFlightPRReviewsMu       sync.Mutex
	inFlightPRReviews         = make(map[string]bool)
	webhookPRReviewSem        = make(chan struct{}, webhookPRReviewMaxConcurrent)
)

type webhookBucket struct {
	tokens     float64
	lastRefill time.Time
	lastSeen   time.Time
}

type webhookRateLimiter struct {
	mu           sync.Mutex
	entries      map[string]*webhookBucket
	refillPerSec float64
	burst        float64
	maxEntries   int
	entryTTL     time.Duration
	ops          int
	nowFn        func() time.Time
}

func newWebhookRateLimiter(reqPerMin, burst, maxEntries int) *webhookRateLimiter {
	return &webhookRateLimiter{
		entries:      make(map[string]*webhookBucket),
		refillPerSec: float64(reqPerMin) / 60.0,
		burst:        float64(burst),
		maxEntries:   maxEntries,
		entryTTL:     webhookRateLimitEntryTTL,
		nowFn:        time.Now,
	}
}

func (l *webhookRateLimiter) allow(key string) (bool, time.Duration) {
	if l == nil || key == "" {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	if l.nowFn != nil {
		now = l.nowFn()
	}

	l.ops++
	if l.ops >= webhookRateLimitCleanupEvery || (l.maxEntries > 0 && len(l.entries) >= l.maxEntries) {
		l.evictStaleLocked(now)
	}

	b, ok := l.entries[key]
	if !ok {
		if l.maxEntries > 0 && len(l.entries) >= l.maxEntries {
			l.evictOldestLocked()
		}
		l.entries[key] = &webhookBucket{
			tokens:     l.burst - 1,
			lastRefill: now,
			lastSeen:   now,
		}
		return true, 0
	}

	if elapsed := now.Sub(b.lastRefill).Seconds(); elapsed > 0 {
		b.tokens = math.Min(l.burst, b.tokens+elapsed*l.refillPerSec)
		b.lastRefill = now
	}
	b.lastSeen = now

	if b.tokens >= 1.0 {
		b.tokens -= 1.0
		return true, 0
	}

	deficit := 1.0 - b.tokens
	wait := time.Duration(math.Ceil((deficit / l.refillPerSec) * float64(time.Second)))
	if wait < time.Second {
		wait = time.Second
	}
	return false, wait
}

func (l *webhookRateLimiter) evictStaleLocked(now time.Time) {
	l.ops = 0
	for k, b := range l.entries {
		if now.Sub(b.lastSeen) > l.entryTTL {
			delete(l.entries, k)
		}
	}
}

func (l *webhookRateLimiter) evictOldestLocked() {
	var oldestKey string
	var oldestTime time.Time
	first := true
	for k, b := range l.entries {
		if first || b.lastSeen.Before(oldestTime) {
			oldestKey = k
			oldestTime = b.lastSeen
			first = false
		}
	}
	if oldestKey != "" {
		delete(l.entries, oldestKey)
	}
}

func acquireInFlightDelivery(key string) bool {
	inFlightDeliveriesMu.Lock()
	defer inFlightDeliveriesMu.Unlock()
	if inFlightDeliveries[key] {
		return false
	}
	inFlightDeliveries[key] = true
	return true
}

func releaseInFlightDelivery(key string) {
	inFlightDeliveriesMu.Lock()
	delete(inFlightDeliveries, key)
	inFlightDeliveriesMu.Unlock()
}

func acquireInFlightPRReview(key string) bool {
	inFlightPRReviewsMu.Lock()
	defer inFlightPRReviewsMu.Unlock()
	if inFlightPRReviews[key] {
		return false
	}
	inFlightPRReviews[key] = true
	return true
}

func releaseInFlightPRReview(key string) {
	inFlightPRReviewsMu.Lock()
	delete(inFlightPRReviews, key)
	inFlightPRReviewsMu.Unlock()
}

func extractWebhookDeliveryID(provider string, headers http.Header) string {
	if provider == webhooks.ProviderGitLab {
		if id := strings.TrimSpace(headers.Get("X-Gitlab-Event-UUID")); id != "" {
			return id
		}
		return strings.TrimSpace(headers.Get("X-Gitlab-Webhook-UUID"))
	}
	return strings.TrimSpace(headers.Get("X-GitHub-Delivery"))
}

func (s *Server) webhookStore() (*webhooks.Store, error) {
	dataDir := strings.TrimSpace(s.deps.DataDir)
	if dataDir == "" && s.deps.Store != nil {
		dataDir = strings.TrimSpace(s.deps.Store.DataDir())
	}
	if dataDir == "" {
		return nil, errors.New("webhook store data directory not configured")
	}

	webhookStoreCacheMu.Lock()
	defer webhookStoreCacheMu.Unlock()

	if existing, ok := webhookStoreCache[dataDir]; ok {
		return existing, nil
	}
	st, err := webhooks.NewStore(dataDir)
	if err != nil {
		return nil, err
	}
	webhookStoreCache[dataDir] = st
	return st, nil
}

// handleGetWebhookConfig handles GET /api/workspaces/{id}/webhooks/config.
func (s *Server) handleGetWebhookConfig(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeErr(w, http.StatusServiceUnavailable, "workspace store not configured")
		return
	}
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	store, err := s.webhookStore()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	cfg, err := store.GetConfig(ws.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	deliveries, err := store.ListDeliveries(ws.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if deliveries == nil {
		deliveries = []webhooks.Delivery{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"config":     cfg.Redacted(),
		"deliveries": deliveries,
	})
}

// handleUpdateWebhookConfig handles PUT /api/workspaces/{id}/webhooks/config.
func (s *Server) handleUpdateWebhookConfig(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeErr(w, http.StatusServiceUnavailable, "workspace store not configured")
		return
	}
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	store, err := s.webhookStore()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	var body struct {
		Enabled               *bool   `json:"enabled"`
		Secret                *string `json:"secret"`
		AutoCreateTaskOnIssue *bool   `json:"autoCreateTaskOnIssue"`
		IssueLabelFilter      *string `json:"issueLabelFilter"`
		AutoReviewOnPR        *bool   `json:"autoReviewOnPR"`
		AutoAlertOnCIFailure  *bool   `json:"autoAlertOnCIFailure"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	cfg, err := store.GetConfig(ws.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if body.Enabled != nil {
		cfg.Enabled = *body.Enabled
	}
	if body.Secret != nil {
		cfg.Secret = *body.Secret
	}
	if body.AutoCreateTaskOnIssue != nil {
		cfg.AutoCreateTaskOnIssue = *body.AutoCreateTaskOnIssue
	}
	if body.IssueLabelFilter != nil {
		cfg.IssueLabelFilter = *body.IssueLabelFilter
	}
	if body.AutoReviewOnPR != nil {
		cfg.AutoReviewOnPR = *body.AutoReviewOnPR
	}
	if body.AutoAlertOnCIFailure != nil {
		cfg.AutoAlertOnCIFailure = *body.AutoAlertOnCIFailure
	}

	updated, err := store.SetConfig(ws.ID, cfg)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"config": updated.Redacted(),
	})
}

// handleInboundWebhook handles POST /api/workspaces/{id}/webhooks/{provider}.
func (s *Server) handleInboundWebhook(w http.ResponseWriter, r *http.Request) {
	if allowed, retryAfter := inboundWebhookRateLimiter.allow(clientRateLimitKey(r)); !allowed {
		secs := int(math.Ceil(retryAfter.Seconds()))
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeErr(w, http.StatusTooManyRequests, "webhook rate limit exceeded")
		return
	}

	if s.deps.Store == nil {
		writeErr(w, http.StatusServiceUnavailable, "workspace store not configured")
		return
	}
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	if provider != webhooks.ProviderGitHub && provider != webhooks.ProviderGitLab {
		writeErr(w, http.StatusBadRequest, "unsupported webhook provider: must be github or gitlab")
		return
	}

	store, err := s.webhookStore()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}

	cfg, err := store.GetConfig(ws.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "failed to read webhook payload")
		return
	}

	eventHeader := r.Header.Get("X-GitHub-Event")
	if provider == webhooks.ProviderGitLab {
		eventHeader = r.Header.Get("X-Gitlab-Event")
	}
	deliveryID := extractWebhookDeliveryID(provider, r.Header)

	if !cfg.Enabled {
		log.Printf("webhook rejected: workspace=%s provider=%s event=%q reason=webhooks_disabled", ws.ID, provider, eventHeader)
		writeErr(w, http.StatusForbidden, "webhooks are disabled for this workspace")
		return
	}

	if strings.TrimSpace(cfg.Secret) == "" {
		log.Printf("webhook rejected: workspace=%s provider=%s event=%q reason=missing_secret", ws.ID, provider, eventHeader)
		writeErr(w, http.StatusForbidden, "webhook secret must be configured before accepting inbound webhooks")
		return
	}

	valid := false
	if provider == webhooks.ProviderGitHub {
		valid = webhooks.VerifyGitHubSignature(cfg.Secret, rawBody, r.Header.Get("X-Hub-Signature-256"))
	} else {
		valid = webhooks.VerifyGitLabToken(cfg.Secret, r.Header.Get("X-Gitlab-Token"))
	}
	if !valid {
		log.Printf("webhook rejected: workspace=%s provider=%s event=%q reason=invalid_signature", ws.ID, provider, eventHeader)
		writeErr(w, http.StatusUnauthorized, "invalid webhook signature")
		return
	}

	if deliveryID != "" {
		deliveryKey := ws.ID + ":" + deliveryID
		if !acquireInFlightDelivery(deliveryKey) {
			writeJSON(w, http.StatusOK, map[string]any{
				"deduplicated": true,
				"deliveryId":   deliveryID,
			})
			return
		}
		defer releaseInFlightDelivery(deliveryKey)
		if store.HasDeliveryID(ws.ID, deliveryID) {
			writeJSON(w, http.StatusOK, map[string]any{
				"deduplicated": true,
				"deliveryId":   deliveryID,
			})
			return
		}
	}

	ev, err := webhooks.ParseEvent(provider, eventHeader, rawBody)
	if err != nil {
		_, _ = store.RecordDelivery(ws.ID, webhooks.Delivery{
			Provider:    provider,
			EventType:   eventHeader,
			Summary:     fmt.Sprintf("Inbound webhook payload parse error: %v", err),
			ActionTaken: "parse_error",
			Status:      webhooks.StatusRejected,
		})
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	delivery := webhooks.Delivery{
		DeliveryID:  deliveryID,
		Provider:    provider,
		EventType:   webhookEventTypeLabel(ev),
		Summary:     webhookEventSummary(ev),
		ActionTaken: "ignored",
		Status:      webhooks.StatusIgnored,
	}

	switch ev.Kind {
	case webhooks.KindIssue:
		if cfg.AutoCreateTaskOnIssue &&
			(ev.Action == "opened" || ev.Action == "labeled" || ev.Action == "reopened") &&
			ev.MatchesLabelFilter(cfg.IssueLabelFilter) {
			if s.deps.Tasks != nil {
				title := strings.TrimSpace(ev.Title)
				if title == "" {
					title = fmt.Sprintf("Issue #%d", ev.Number)
				}
				created, createErr := s.deps.Tasks.Create(ws.ID, tasks.Task{
					Title:         title,
					Description:   buildWebhookIssueDescription(ev),
					Status:        tasks.StatusBacklog,
					Priority:      tasks.PriorityMedium,
					Tags:          []string{"webhook", provider},
					ForgeIssueURL: ev.URL,
					ForgeProvider: provider,
					GitHubIssue:   ev.Number,
				})
				if createErr != nil {
					writeErr(w, http.StatusInternalServerError, fmt.Sprintf("failed to create task from webhook: %v", createErr))
					return
				}
				delivery.TaskID = created.ID
				delivery.Status = webhooks.StatusProcessed
				delivery.ActionTaken = "task_created"

				if s.deps.Bus != nil {
					s.deps.Bus.Publish(bus.Event{
						WorkspaceID: ws.ID,
						Provider:    provider,
						AgentName:   "webhook",
						Type:        bus.EventTask,
						Message:     fmt.Sprintf("Webhook created task %s from %s issue #%d: %s", created.ID, provider, ev.Number, created.Title),
						Data: map[string]any{
							"taskId":   created.ID,
							"provider": provider,
							"issue":    ev.Number,
							"url":      ev.URL,
						},
					})
				}
				if s.deps.Autopilot != nil {
					s.deps.Autopilot.NotifyWorkspace(ws.ID)
				}
			}
		}

	case webhooks.KindPullRequest:
		if ev.Action == "opened" || ev.Action == "reopened" || ev.Action == "synchronize" {
			if cfg.AutoReviewOnPR && s.deps.Pipeline != nil && ev.Number > 0 {
				delivery.Status = webhooks.StatusProcessed
				if s.deps.Forge == nil {
					delivery.ActionTaken = "pr_review_skipped_no_forge"
					if s.deps.Bus != nil {
						s.deps.Bus.Publish(bus.Event{
							WorkspaceID: ws.ID,
							Provider:    provider,
							AgentName:   "webhook",
							Type:        bus.EventTask,
							Message:     fmt.Sprintf("Inbound %s PR #%d (%s): auto-review skipped (Git Forge not configured)", provider, ev.Number, ev.Action),
							Data: map[string]any{
								"kind":       ev.Kind,
								"provider":   provider,
								"action":     ev.Action,
								"number":     ev.Number,
								"title":      ev.Title,
								"url":        ev.URL,
								"branch":     ev.Branch,
								"autoReview": true,
								"skipped":    "no_forge",
							},
						})
					}
				} else {
					reviewKey := ws.ID + ":" + provider + ":" + strconv.Itoa(ev.Number)
					if acquireInFlightPRReview(reviewKey) {
						select {
						case webhookPRReviewSem <- struct{}{}:
							delivery.ActionTaken = "pr_review_queued"
							if s.deps.Bus != nil {
								s.deps.Bus.Publish(bus.Event{
									WorkspaceID: ws.ID,
									Provider:    provider,
									AgentName:   "webhook",
									Type:        bus.EventTask,
									Message:     fmt.Sprintf("Inbound %s PR #%d (%s): auto-review queued: %s", provider, ev.Number, ev.Action, ev.Title),
									Data: map[string]any{
										"kind":       ev.Kind,
										"provider":   provider,
										"action":     ev.Action,
										"number":     ev.Number,
										"title":      ev.Title,
										"url":        ev.URL,
										"branch":     ev.Branch,
										"autoReview": true,
									},
								})
							}
							wsCopy := ws
							evCopy := ev
							pipeEngine := s.deps.Pipeline
							eventBus := s.deps.Bus
							go func() {
								defer func() {
									<-webhookPRReviewSem
									releaseInFlightPRReview(reviewKey)
								}()
								defer func() {
									if rec := recover(); rec != nil {
										log.Printf("webhook PR auto-review panic: workspace=%s provider=%s pr=%d panic=%v", wsCopy.ID, provider, evCopy.Number, rec)
										if eventBus != nil {
											eventBus.Publish(bus.Event{
												WorkspaceID: wsCopy.ID,
												Provider:    provider,
												AgentName:   "webhook",
												Type:        bus.EventError,
												Message:     fmt.Sprintf("Auto-review panicked for %s PR #%d", provider, evCopy.Number),
												Data: map[string]any{
													"kind":     evCopy.Kind,
													"provider": provider,
													"number":   evCopy.Number,
													"title":    evCopy.Title,
													"url":      evCopy.URL,
													"branch":   evCopy.Branch,
													"error":    fmt.Sprintf("panic: %v", rec),
												},
											})
										}
									}
								}()
								ctx, cancel := context.WithTimeout(context.Background(), webhookPRReviewTimeout)
								defer cancel()
								report, reviewErr := pipeEngine.ReviewForgePR(ctx, wsCopy, pipeline.ReviewForgePRRequest{
									PRNumber: evCopy.Number,
									Source:   "external",
								})
								if eventBus == nil {
									return
								}
								if reviewErr != nil {
									eventBus.Publish(bus.Event{
										WorkspaceID: wsCopy.ID,
										Provider:    provider,
										AgentName:   "webhook",
										Type:        bus.EventError,
										Message:     fmt.Sprintf("Auto-review failed for %s PR #%d: %v", provider, evCopy.Number, reviewErr),
										Data: map[string]any{
											"kind":     evCopy.Kind,
											"provider": provider,
											"number":   evCopy.Number,
											"title":    evCopy.Title,
											"url":      evCopy.URL,
											"branch":   evCopy.Branch,
											"error":    reviewErr.Error(),
										},
									})
									return
								}
								data := map[string]any{
									"kind":     evCopy.Kind,
									"provider": provider,
									"number":   evCopy.Number,
									"title":    evCopy.Title,
									"url":      evCopy.URL,
									"branch":   evCopy.Branch,
								}
								msg := fmt.Sprintf("Auto-review completed for %s PR #%d", provider, evCopy.Number)
								if report != nil {
									data["reviewId"] = report.ID
									data["verdict"] = report.Verdict
									msg = fmt.Sprintf("Auto-review completed for %s PR #%d: %s", provider, evCopy.Number, report.Verdict)
								}
								eventBus.Publish(bus.Event{
									WorkspaceID: wsCopy.ID,
									Provider:    provider,
									AgentName:   "webhook",
									Type:        bus.EventTask,
									Message:     msg,
									Data:        data,
								})
							}()
						default:
							releaseInFlightPRReview(reviewKey)
							delivery.ActionTaken = "pr_review_busy"
							if s.deps.Bus != nil {
								s.deps.Bus.Publish(bus.Event{
									WorkspaceID: ws.ID,
									Provider:    provider,
									AgentName:   "webhook",
									Type:        bus.EventTask,
									Message:     fmt.Sprintf("Inbound %s PR #%d (%s): auto-review skipped (review queue full)", provider, ev.Number, ev.Action),
									Data: map[string]any{
										"kind":       ev.Kind,
										"provider":   provider,
										"action":     ev.Action,
										"number":     ev.Number,
										"title":      ev.Title,
										"url":        ev.URL,
										"branch":     ev.Branch,
										"autoReview": true,
										"skipped":    "busy",
									},
								})
							}
						}
					} else {
						delivery.ActionTaken = "pr_review_already_running"
						if s.deps.Bus != nil {
							s.deps.Bus.Publish(bus.Event{
								WorkspaceID: ws.ID,
								Provider:    provider,
								AgentName:   "webhook",
								Type:        bus.EventTask,
								Message:     fmt.Sprintf("Inbound %s PR #%d (%s): auto-review already running", provider, ev.Number, ev.Action),
								Data: map[string]any{
									"kind":       ev.Kind,
									"provider":   provider,
									"action":     ev.Action,
									"number":     ev.Number,
									"title":      ev.Title,
									"url":        ev.URL,
									"branch":     ev.Branch,
									"autoReview": true,
								},
							})
						}
					}
				}
			} else if ev.Action == "opened" || ev.Action == "reopened" {
				delivery.Status = webhooks.StatusProcessed
				delivery.ActionTaken = "pr_notified"
				if s.deps.Bus != nil {
					s.deps.Bus.Publish(bus.Event{
						WorkspaceID: ws.ID,
						Provider:    provider,
						AgentName:   "webhook",
						Type:        bus.EventTask,
						Message:     fmt.Sprintf("Inbound %s PR #%d (%s): %s", provider, ev.Number, ev.Action, ev.Title),
						Data: map[string]any{
							"kind":       ev.Kind,
							"provider":   provider,
							"action":     ev.Action,
							"number":     ev.Number,
							"title":      ev.Title,
							"url":        ev.URL,
							"branch":     ev.Branch,
							"autoReview": cfg.AutoReviewOnPR,
						},
					})
				}
			}
		}

	case webhooks.KindPipeline:
		if cfg.AutoAlertOnCIFailure && (ev.Status == "failed" || ev.Status == "failure") {
			delivery.Status = webhooks.StatusProcessed
			delivery.ActionTaken = "ci_failure_alerted"
			if s.deps.Bus != nil {
				s.deps.Bus.Publish(bus.Event{
					WorkspaceID: ws.ID,
					Provider:    provider,
					AgentName:   "webhook",
					Type:        bus.EventError,
					Message:     fmt.Sprintf("CI pipeline failed on %s (%s): %s", provider, ev.Branch, ev.Title),
					Data: map[string]any{
						"kind":     ev.Kind,
						"provider": provider,
						"number":   ev.Number,
						"title":    ev.Title,
						"url":      ev.URL,
						"branch":   ev.Branch,
						"status":   ev.Status,
					},
				})
			}
		}
	}

	recorded, err := store.RecordDelivery(ws.ID, delivery)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"delivery": recorded,
	})
}

func webhookEventTypeLabel(ev webhooks.ParsedEvent) string {
	if ev.Action != "" {
		return ev.Kind + "." + ev.Action
	}
	if ev.Status != "" && ev.Kind == webhooks.KindPipeline {
		return ev.Kind + "." + ev.Status
	}
	if ev.Kind != "" {
		return ev.Kind
	}
	return ev.EventHeader
}

func webhookEventSummary(ev webhooks.ParsedEvent) string {
	switch ev.Kind {
	case webhooks.KindIssue:
		return fmt.Sprintf("Issue #%d (%s): %s", ev.Number, ev.Action, ev.Title)
	case webhooks.KindPullRequest:
		return fmt.Sprintf("PR #%d (%s): %s", ev.Number, ev.Action, ev.Title)
	case webhooks.KindPipeline:
		return fmt.Sprintf("Pipeline %s on %s: %s", ev.Status, ev.Branch, ev.Title)
	case webhooks.KindPush:
		return fmt.Sprintf("Push to %s: %s", ev.Branch, ev.Title)
	default:
		if ev.Title != "" {
			return ev.Title
		}
		return fmt.Sprintf("Webhook event (%s)", ev.EventHeader)
	}
}

func buildWebhookIssueDescription(ev webhooks.ParsedEvent) string {
	var parts []string
	if ev.Description != "" {
		parts = append(parts, ev.Description)
	}
	if ev.URL != "" {
		parts = append(parts, "Source: "+ev.URL)
	}
	return strings.Join(parts, "\n\n")
}
