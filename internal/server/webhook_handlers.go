package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/webhooks"
)

var (
	webhookStoreCacheMu sync.Mutex
	webhookStoreCache   = make(map[string]*webhooks.Store)
)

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
	// Empty or masked input keeps the stored secret (same rule as webhooks.Store.SetConfig).
	if body.Secret != nil {
		if sec := strings.TrimSpace(*body.Secret); sec != "" && sec != webhooks.RedactedSecretMask {
			cfg.Secret = sec
		}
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

	if cfg.Enabled && strings.TrimSpace(cfg.Secret) == "" {
		writeErr(w, http.StatusBadRequest, "Webhooks können nur mit gesetztem Secret aktiviert werden")
		return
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

	if !cfg.Enabled {
		_ = store.RecordRejected(ws.ID, webhooks.Delivery{
			Provider:    provider,
			EventType:   eventHeader,
			Summary:     "Inbound webhook rejected: webhooks disabled",
			ActionTaken: "webhooks_disabled",
			Status:      webhooks.StatusRejected,
		})
		writeErr(w, http.StatusForbidden, "webhooks are disabled for this workspace")
		return
	}

	// The route is public: without a secret there is nothing to authenticate the sender with.
	valid := false
	if strings.TrimSpace(cfg.Secret) != "" {
		if provider == webhooks.ProviderGitHub {
			valid = webhooks.VerifyGitHubSignature(cfg.Secret, rawBody, r.Header.Get("X-Hub-Signature-256"))
		} else {
			valid = webhooks.VerifyGitLabToken(cfg.Secret, r.Header.Get("X-Gitlab-Token"))
		}
	}
	if !valid {
		_ = store.RecordRejected(ws.ID, webhooks.Delivery{
			Provider:    provider,
			EventType:   eventHeader,
			Summary:     "Inbound webhook rejected: missing secret, invalid signature or token",
			ActionTaken: "invalid_signature",
			Status:      webhooks.StatusRejected,
		})
		writeErr(w, http.StatusUnauthorized, "invalid webhook signature")
		return
	}

	// Delivery headers are not covered by the GitHub signature, so the signed body hash is always checked too.
	bodySum := sha256.Sum256(rawBody)
	seenKeys := []string{"sha256:" + hex.EncodeToString(bodySum[:])}
	deliveryHeader := r.Header.Get("X-GitHub-Delivery")
	if provider == webhooks.ProviderGitLab {
		deliveryHeader = r.Header.Get("X-Gitlab-Event-UUID")
	}
	if h := strings.TrimSpace(deliveryHeader); h != "" {
		seenKeys = append(seenKeys, provider+":"+config.TruncateRunes(h, 128))
	}
	duplicate, err := store.MarkSeen(ws.ID, seenKeys...)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if duplicate {
		_ = store.RecordRejected(ws.ID, webhooks.Delivery{
			Provider:    provider,
			EventType:   eventHeader,
			Summary:     "Wiederholte Zustellung ignoriert",
			ActionTaken: "duplicate",
			Status:      webhooks.StatusIgnored,
		})
		writeJSON(w, http.StatusOK, map[string]any{"status": "duplicate"})
		return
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
					_ = store.ForgetSeen(ws.ID, seenKeys...)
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
		if ev.Action == "opened" || ev.Action == "reopened" {
			delivery.Status = webhooks.StatusProcessed
			if cfg.AutoReviewOnPR {
				delivery.ActionTaken = "pr_review_queued"
			} else {
				delivery.ActionTaken = "pr_notified"
			}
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
