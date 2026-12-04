package releases

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

// PreflightCheck represents a single automated readiness gate check for a release.
type PreflightCheck struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Status  string `json:"status"` // "pass", "warn", "fail"
	Message string `json:"message"`
	Details string `json:"details,omitempty"`
}

// IncludedPR summarizes a merged or closed Pull Request / Merge Request relevant to the release.
type IncludedPR struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Author string `json:"author,omitempty"`
	URL    string `json:"url,omitempty"`
	State  string `json:"state"`
}

// IncludedTask summarizes a completed or review-stage Kanban task relevant to the release.
type IncludedTask struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Status   string `json:"status"`
	Priority string `json:"priority,omitempty"`
	Branch   string `json:"branch,omitempty"`
}

// ReleasePreflightReport aggregates automated release readiness checks, overall readiness score,
// blockers/warnings, and contextual PRs and tasks for a workspace or layer.
type ReleasePreflightReport struct {
	WorkspaceID   string           `json:"workspaceId"`
	WorkspaceName string           `json:"workspaceName"`
	LayerID       string           `json:"layerId"`
	Tag           string           `json:"tag,omitempty"`
	TargetRef     string           `json:"targetRef,omitempty"`
	Ready         bool             `json:"ready"`
	Score         int              `json:"score"`
	Checks        []PreflightCheck `json:"checks"`
	Blockers      []string         `json:"blockers"`
	Warnings      []string         `json:"warnings"`
	IncludedPRs   []IncludedPR     `json:"includedPRs"`
	IncludedTasks []IncludedTask   `json:"includedTasks"`
	EvaluatedAt   time.Time        `json:"evaluatedAt"`
}

// EvaluatePreflight computes Ready, Score (0-100), Blockers, and Warnings from report.Checks
// and normalizes nil slices so JSON serialization always produces arrays.
func EvaluatePreflight(report *ReleasePreflightReport) {
	if report == nil {
		return
	}
	if report.Checks == nil {
		report.Checks = []PreflightCheck{}
	}
	if report.IncludedPRs == nil {
		report.IncludedPRs = []IncludedPR{}
	}
	if report.IncludedTasks == nil {
		report.IncludedTasks = []IncludedTask{}
	}
	report.Blockers = []string{}
	report.Warnings = []string{}

	if len(report.Checks) == 0 {
		report.Ready = true
		report.Score = 100
		if report.EvaluatedAt.IsZero() {
			report.EvaluatedAt = time.Now().UTC()
		}
		return
	}

	var points float64
	for _, c := range report.Checks {
		status := strings.ToLower(strings.TrimSpace(c.Status))
		label := strings.TrimSpace(c.Label)
		if label == "" {
			label = c.ID
		}
		summary := label
		if strings.TrimSpace(c.Message) != "" {
			summary = fmt.Sprintf("%s: %s", label, strings.TrimSpace(c.Message))
		}
		switch status {
		case "pass":
			points += 1.0
		case "warn":
			points += 0.5
			report.Warnings = append(report.Warnings, summary)
		case "fail":
			report.Blockers = append(report.Blockers, summary)
		default:
			points += 0.5
			report.Warnings = append(report.Warnings, summary)
		}
	}

	score := int(math.Round((points / float64(len(report.Checks))) * 100))
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	report.Score = score
	report.Ready = len(report.Blockers) == 0
	if report.EvaluatedAt.IsZero() {
		report.EvaluatedAt = time.Now().UTC()
	}
}

const maxReleasePlanChangelogBytes = 16 * 1024

// BuildAIReleasePlanPrompt constructs a structured German/English prompt for the AI Release Planner
// agent using the preflight gate report, changelog draft, included PRs/tasks, and optional instructions.
func BuildAIReleasePlanPrompt(report ReleasePreflightReport, latestTag, suggestedTag, changelogMarkdown, extraInstructions string) string {
	var sb strings.Builder

	targetName := strings.TrimSpace(report.WorkspaceName)
	if targetName == "" {
		targetName = report.WorkspaceID
	}
	if report.LayerID != "" && report.LayerID != "root" {
		targetName = fmt.Sprintf("%s (Layer: %s)", targetName, report.LayerID)
	}

	readyLabel := "BEREIT (READY)"
	if !report.Ready {
		readyLabel = "NICHT BEREIT (BLOCKED)"
	}

	fmt.Fprintf(&sb, "Du bist ein Senior Release Manager & Principal Engineer. Erstelle einen vollstaendigen, produktionsreifen Release-Plan fuer **%s**.\n\n", targetName)
	sb.WriteString("## Release-Metadaten\n")
	fmt.Fprintf(&sb, "- Workspace: %s (%s)\n", report.WorkspaceName, report.WorkspaceID)
	fmt.Fprintf(&sb, "- Layer: %s\n", fallbackDashRelease(report.LayerID))
	fmt.Fprintf(&sb, "- Letzter Tag: %s\n", fallbackDashRelease(latestTag))
	fmt.Fprintf(&sb, "- Ziel-Tag / Vorschlag: %s\n", fallbackDashRelease(suggestedTag))
	fmt.Fprintf(&sb, "- Target-Ref / Branch: %s\n", fallbackDashRelease(report.TargetRef))
	fmt.Fprintf(&sb, "- Preflight-Status: %s (Score: %d/100)\n\n", readyLabel, report.Score)

	sb.WriteString("## Preflight-Checks\n")
	if len(report.Checks) == 0 {
		sb.WriteString("- Keine automatisierten Checks vorhanden.\n")
	} else {
		for _, c := range report.Checks {
			fmt.Fprintf(&sb, "- [%s] **%s** (`%s`): %s\n", strings.ToUpper(c.Status), c.Label, c.ID, c.Message)
			if strings.TrimSpace(c.Details) != "" {
				fmt.Fprintf(&sb, "  - Details: %s\n", strings.TrimSpace(c.Details))
			}
		}
	}
	if len(report.Blockers) > 0 {
		sb.WriteString("\n### Offene Blocker\n")
		for _, b := range report.Blockers {
			fmt.Fprintf(&sb, "- %s\n", b)
		}
	}
	if len(report.Warnings) > 0 {
		sb.WriteString("\n### Warnungen\n")
		for _, w := range report.Warnings {
			fmt.Fprintf(&sb, "- %s\n", w)
		}
	}

	if len(report.IncludedPRs) > 0 {
		sb.WriteString("\n## Enthaltene Pull/Merge Requests\n")
		limit := len(report.IncludedPRs)
		if limit > 25 {
			limit = 25
		}
		for _, pr := range report.IncludedPRs[:limit] {
			author := ""
			if strings.TrimSpace(pr.Author) != "" {
				author = " @" + strings.TrimSpace(pr.Author)
			}
			fmt.Fprintf(&sb, "- #%d %s (%s%s)\n", pr.Number, pr.Title, pr.State, author)
		}
	}

	if len(report.IncludedTasks) > 0 {
		sb.WriteString("\n## Zugehoerige Kanban-Tasks\n")
		limit := len(report.IncludedTasks)
		if limit > 25 {
			limit = 25
		}
		for _, t := range report.IncludedTasks[:limit] {
			fmt.Fprintf(&sb, "- [%s] %s (Prio: %s)\n", t.Status, t.Title, fallbackDashRelease(t.Priority))
		}
	}

	if trimmedChangelog := strings.TrimSpace(changelogMarkdown); trimmedChangelog != "" {
		sb.WriteString("\n## Automatischer Changelog-Entwurf\n```markdown\n")
		sb.WriteString(truncateReleaseUTF8(trimmedChangelog, maxReleasePlanChangelogBytes))
		sb.WriteString("\n```\n")
	}

	if trimmedExtra := strings.TrimSpace(extraInstructions); trimmedExtra != "" {
		sb.WriteString("\n## Zusaetzliche Anweisungen des Nutzers\n")
		sb.WriteString(trimmedExtra)
		sb.WriteString("\n")
	}

	sb.WriteString(`
## Deine Aufgabe
1. **Release-Readiness & Blocker-Analyse**: Bewerte den Preflight-Report. Liste fuer jeden Blocker oder jede relevante Warnung konkrete Schritte zur Behebung auf.
2. **SemVer-Empfehlung**: Pruefe, ob der vorgeschlagene Tag (` + fallbackDashRelease(suggestedTag) + `) zu den Commits, PRs und eventuellen Breaking Changes passt, und begruende deine Empfehlung.
3. **Polierte Release-Notes (Markdown)**: Erstelle veroeffentlichungsfertige Release-Notes auf Deutsch, gruppiert nach Highlights, Neue Features, Fehlerbehebungen, Sicherheit, Breaking Changes und Migration-Hinweisen.
4. **Rollout- & Rollback-Plan**: Formuliere eine knappe Deployment-Checkliste sowie einen klaren Rollback-Plan fuer den Fehlerfall.`)

	return sb.String()
}

func fallbackDashRelease(v string) string {
	if strings.TrimSpace(v) == "" {
		return "—"
	}
	return strings.TrimSpace(v)
}

func truncateReleaseUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n... (gekuerzt)"
}
