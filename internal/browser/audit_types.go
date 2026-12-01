package browser

import "time"

// AuditFinding describes a single Accessibility, Performance, or DOM Hygiene issue discovered on a live page.
type AuditFinding struct {
	ID       string `json:"id"`
	Category string `json:"category"` // "a11y", "performance", "seo", "hygiene"
	Severity string `json:"severity"` // "critical", "warning", "info"
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Selector string `json:"selector,omitempty"`
	Count    int    `json:"count,omitempty"`
}

// AuditMetrics captures browser performance and DOM complexity numbers from window.performance.
type AuditMetrics struct {
	TTFBMs             int64 `json:"ttfbMs"`
	DOMContentLoadedMs int64 `json:"domContentLoadedMs"`
	LoadTimeMs         int64 `json:"loadTimeMs"`
	DOMNodeCount       int   `json:"domNodeCount"`
	ResourceCount      int   `json:"resourceCount"`
	ImageCount         int   `json:"imageCount"`
	MissingAltImages   int   `json:"missingAltImages"`
	UnlabeledControls  int   `json:"unlabeledControls"`
	DuplicateIDCount   int   `json:"duplicateIdCount"`
	HeadingCount       int   `json:"headingCount"`
	H1Count            int   `json:"h1Count"`
	ConsoleErrors      int   `json:"consoleErrors"`
	NetworkErrors      int   `json:"networkErrors"`
}

// PageAuditReport bundles Lighthouse-inspired Accessibility, Performance, and DOM Hygiene scores + findings.
type PageAuditReport struct {
	URL          string         `json:"url"`
	Title        string         `json:"title"`
	Lang         string         `json:"lang"`
	HasViewport  bool           `json:"hasViewport"`
	AuditedAt    time.Time      `json:"auditedAt"`
	DurationMs   int64          `json:"durationMs"`
	OverallScore int            `json:"overallScore"` // 0-100
	A11yScore    int            `json:"a11yScore"`    // 0-100
	PerfScore    int            `json:"perfScore"`    // 0-100
	HygieneScore int            `json:"hygieneScore"` // 0-100
	Grade        string         `json:"grade"`        // A, B, C, D, F
	Metrics      AuditMetrics   `json:"metrics"`
	Findings     []AuditFinding `json:"findings"`
	Summary      string         `json:"summary"`
}
