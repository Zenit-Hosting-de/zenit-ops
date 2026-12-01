package apistudio

import "time"

// DiscoveredRoute represents an HTTP endpoint discovered statically from source code or OpenAPI specs.
type DiscoveredRoute struct {
	ID          string `json:"id"`
	Method      string `json:"method"` // GET, POST, PUT, PATCH, DELETE, ANY
	Path        string `json:"path"`
	Framework   string `json:"framework"` // "go-net-http", "gin", "echo", "chi", "express", "nestjs", "fastapi", "flask", "openapi"
	Handler     string `json:"handler,omitempty"`
	File        string `json:"file"`
	Line        int    `json:"line"`
	LayerName   string `json:"layerName,omitempty"`
	Description string `json:"description,omitempty"`
}

// AssertionSpec defines an automated check evaluated against an HTTP response.
type AssertionSpec struct {
	Type     string `json:"type"`               // "status_eq", "status_2xx", "body_contains", "json_field_eq", "latency_lt_ms", "header_exists"
	Target   string `json:"target,omitempty"`   // JSON dot-path or header name
	Expected string `json:"expected,omitempty"` // expected value or numeric threshold
}

// AssertionResult records whether a single assertion passed.
type AssertionResult struct {
	Spec    AssertionSpec `json:"spec"`
	Passed  bool          `json:"passed"`
	Actual  string        `json:"actual"`
	Message string        `json:"message"`
}

// ExecuteRequest configures a live HTTP request executed by API Studio.
type ExecuteRequest struct {
	Name       string            `json:"name,omitempty"`
	Method     string            `json:"method"`
	URL        string            `json:"url"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       string            `json:"body,omitempty"`
	TimeoutMs  int               `json:"timeoutMs,omitempty"`
	Assertions []AssertionSpec   `json:"assertions,omitempty"`
	SaveToHist bool              `json:"saveToHistory,omitempty"`
}

// ExecuteResponse captures the live HTTP response, timing, and assertion results.
type ExecuteResponse struct {
	ID            string            `json:"id"`
	Timestamp     time.Time         `json:"timestamp"`
	Method        string            `json:"method"`
	URL           string            `json:"url"`
	StatusCode    int               `json:"statusCode"`
	StatusText    string            `json:"statusText"`
	LatencyMs     int64             `json:"latencyMs"`
	SizeBytes     int               `json:"sizeBytes"`
	Headers       map[string]string `json:"headers"`
	Body          string            `json:"body"`
	BodyTruncated bool              `json:"bodyTruncated"`
	IsJSON        bool              `json:"isJson"`
	Assertions    []AssertionResult `json:"assertions"`
	AllPassed     bool              `json:"allPassed"`
	Error         string            `json:"error,omitempty"`
}

// SavedRequest persists a reusable API collection item (with sensitive header values redacted).
type SavedRequest struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Group      string            `json:"group,omitempty"`
	Method     string            `json:"method"`
	URL        string            `json:"url"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       string            `json:"body,omitempty"`
	Assertions []AssertionSpec   `json:"assertions,omitempty"`
	UpdatedAt  time.Time         `json:"updatedAt"`
}

// HistoryEntry stores a redacted summary of a past API Studio execution.
type HistoryEntry struct {
	ID         string    `json:"id"`
	Timestamp  time.Time `json:"timestamp"`
	Method     string    `json:"method"`
	URL        string    `json:"url"`
	StatusCode int       `json:"statusCode"`
	LatencyMs  int64     `json:"latencyMs"`
	AllPassed  bool      `json:"allPassed"`
	Error      string    `json:"error,omitempty"`
}

// StudioState bundles discovered routes, saved collection requests, and recent history for a workspace.
type StudioState struct {
	WorkspaceID string            `json:"workspaceId"`
	BaseURLHint string            `json:"baseUrlHint"`
	Routes      []DiscoveredRoute `json:"routes"`
	Saved       []SavedRequest    `json:"saved"`
	History     []HistoryEntry    `json:"history"`
}
