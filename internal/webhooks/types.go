package webhooks

import (
	"strings"
	"time"
)

const (
	// RedactedSecretMask is the placeholder returned in API responses when a webhook secret is configured.
	RedactedSecretMask = "••••••••"

	// MaxDeliveries caps the number of recent webhook deliveries persisted per workspace.
	MaxDeliveries = 50

	ProviderGitHub = "github"
	ProviderGitLab = "gitlab"

	StatusProcessed = "processed"
	StatusIgnored   = "ignored"
	StatusRejected  = "rejected"

	KindIssue       = "issue"
	KindPullRequest = "pull_request"
	KindPipeline    = "pipeline"
	KindPush        = "push"
	KindOther       = "other"
)

// Config holds per-workspace inbound webhook settings and event-driven automation flags.
type Config struct {
	Enabled               bool      `json:"enabled"`
	Secret                string    `json:"secret,omitempty"`
	HasSecret             bool      `json:"hasSecret"`
	AutoCreateTaskOnIssue bool      `json:"autoCreateTaskOnIssue"`
	IssueLabelFilter      string    `json:"issueLabelFilter"`
	AutoReviewOnPR        bool      `json:"autoReviewOnPR"`
	AutoAlertOnCIFailure  bool      `json:"autoAlertOnCIFailure"`
	UpdatedAt             time.Time `json:"updatedAt,omitempty"`
}

// Redacted returns a copy of Config safe for API responses, masking Secret as "••••••••".
func (c Config) Redacted() Config {
	out := c
	if strings.TrimSpace(out.Secret) != "" {
		out.Secret = RedactedSecretMask
		out.HasSecret = true
	} else {
		out.Secret = ""
		out.HasSecret = false
	}
	return out
}

// Delivery records a single inbound webhook delivery and the action taken.
type Delivery struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspaceId"`
	Provider    string    `json:"provider"`
	EventType   string    `json:"eventType"`
	Summary     string    `json:"summary"`
	ActionTaken string    `json:"actionTaken,omitempty"`
	Status      string    `json:"status"`
	TaskID      string    `json:"taskId,omitempty"`
	ReceivedAt  time.Time `json:"receivedAt"`
	// Count is how many identical rejected deliveries were coalesced into this entry.
	Count int `json:"count,omitempty"`
}

// ParsedEvent is the provider-agnostic normalized representation of an inbound webhook payload.
type ParsedEvent struct {
	Provider    string   `json:"provider"`
	EventHeader string   `json:"eventHeader"`
	Kind        string   `json:"kind"`
	Action      string   `json:"action,omitempty"`
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	URL         string   `json:"url,omitempty"`
	Number      int      `json:"number,omitempty"`
	Labels      []string `json:"labels,omitempty"`
	Branch      string   `json:"branch,omitempty"`
	Status      string   `json:"status,omitempty"`
	Repo        string   `json:"repo,omitempty"`
	Author      string   `json:"author,omitempty"`
}

// MatchesLabelFilter checks whether the parsed event matches an optional comma-separated or single label filter.
// An empty filter matches all events.
func (e ParsedEvent) MatchesLabelFilter(filter string) bool {
	filter = strings.TrimSpace(filter)
	if filter == "" {
		return true
	}
	wantLabels := strings.Split(filter, ",")
	for _, want := range wantLabels {
		want = strings.TrimSpace(want)
		if want == "" {
			continue
		}
		for _, have := range e.Labels {
			if strings.EqualFold(strings.TrimSpace(have), want) {
				return true
			}
		}
	}
	return false
}
