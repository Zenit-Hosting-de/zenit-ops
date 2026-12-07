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
	Type     string `json:"type"`               // "status_eq", "status_2xx", "body_contains", "body_not_contains", "json_field_eq", "json_field_exists", "regex_match", "latency_lt_ms", "header_exists", "header_eq"
	Target   string `json:"target,omitempty"`   // JSON dot-path or header name
	Expected string `json:"expected,omitempty"` // expected value, regex pattern, or numeric threshold
}

// AssertionResult records whether a single assertion passed.
type AssertionResult struct {
	Spec    AssertionSpec `json:"spec"`
	Passed  bool          `json:"passed"`
	Actual  string        `json:"actual"`
	Message string        `json:"message"`
}

// APIAuthConfig configures structured authentication applied to an API Studio request.
type APIAuthConfig struct {
	Type       string `json:"type"`                 // "none", "bearer", "basic", "api_key"
	Token      string `json:"token,omitempty"`      // bearer token (supports {{var}})
	Username   string `json:"username,omitempty"`   // basic auth username (supports {{var}})
	Password   string `json:"password,omitempty"`   // basic auth password (supports {{var}})
	HeaderName string `json:"headerName,omitempty"` // api_key header name (defaults to "X-API-Key")
	Value      string `json:"value,omitempty"`      // api_key value (supports {{var}})
}

// APIEnvironment stores named variable sets for {{var}} interpolation in API Studio.
// Secret values are masked when returned by ListEnvironments/SaveEnvironment; raw values are
// resolved only at request execution time via Store.ResolveEnvironmentVariables.
type APIEnvironment struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Variables map[string]string `json:"variables"`
	UpdatedAt time.Time         `json:"updatedAt,omitempty"`
}

// ExecuteRequest configures a live HTTP request executed by API Studio.
type ExecuteRequest struct {
	Name            string            `json:"name,omitempty"`
	Method          string            `json:"method"`
	URL             string            `json:"url"`
	Headers         map[string]string `json:"headers,omitempty"`
	QueryParams     map[string]string `json:"queryParams,omitempty"`
	Body            string            `json:"body,omitempty"`
	TimeoutMs       int               `json:"timeoutMs,omitempty"`
	Assertions      []AssertionSpec   `json:"assertions,omitempty"`
	SaveToHist      bool              `json:"saveToHistory,omitempty"`
	EnvironmentID   string            `json:"environmentId,omitempty"`
	Auth            *APIAuthConfig    `json:"auth,omitempty"`
	FollowRedirects *bool             `json:"followRedirects,omitempty"`
	Variables       map[string]string `json:"variables,omitempty"`
	// SelfListenAddrs are extra Zenit Ops listen addresses to block (redirects included) when the
	// caller's process has no registered self address, e.g. the stdio MCP server.
	SelfListenAddrs []string `json:"-"`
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

// SavedRequest persists a reusable API collection item (with raw sensitive header/auth values redacted,
// while preserving {{var}} template references intact so requests remain re-runnable).
type SavedRequest struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Group           string            `json:"group,omitempty"`
	Method          string            `json:"method"`
	URL             string            `json:"url"`
	Headers         map[string]string `json:"headers,omitempty"`
	QueryParams     map[string]string `json:"queryParams,omitempty"`
	Body            string            `json:"body,omitempty"`
	Assertions      []AssertionSpec   `json:"assertions,omitempty"`
	EnvironmentID   string            `json:"environmentId,omitempty"`
	Auth            *APIAuthConfig    `json:"auth,omitempty"`
	FollowRedirects *bool             `json:"followRedirects,omitempty"`
	UpdatedAt       time.Time         `json:"updatedAt"`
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

// StudioState bundles discovered routes, saved collection requests, environments, and recent history for a workspace.
type StudioState struct {
	WorkspaceID  string            `json:"workspaceId"`
	BaseURLHint  string            `json:"baseUrlHint"`
	Routes       []DiscoveredRoute `json:"routes"`
	Saved        []SavedRequest    `json:"saved"`
	History      []HistoryEntry    `json:"history"`
	Environments []APIEnvironment  `json:"environments"`
}
