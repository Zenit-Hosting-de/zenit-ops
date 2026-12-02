package pipeline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	statusLineRe      = regexp.MustCompile(`(?im)^\s*STATUS\s*:\s*(DONE|FAILED|NEEDS_UPSTREAM|BLOCKED|NEEDS_REVIEW)\b`)
	targetLayerLineRe = regexp.MustCompile(`(?im)^\s*(?:TARGET_LAYER|TARGET)\s*:\s*([^\r\n]+)`)
	requestLineRe     = regexp.MustCompile(`(?im)^\s*(?:REQUEST|REQUIREMENT)\s*:\s*([^\r\n]+)`)
	reasonLineRe      = regexp.MustCompile(`(?im)^\s*(?:REASON|BLOCKED_REASON|ERROR)\s*:\s*([^\r\n]+)`)
	summaryLineRe     = regexp.MustCompile(`(?im)^\s*(?:SUMMARY|DIFF_SUMMARY)\s*:\s*([^\r\n]+)`)
	jsonFenceRe       = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*?\\})\\s*```")
)

// DoneFilePath returns the structured session output path state/done_<layer>.md for a layer.
func DoneFilePath(layerPath, layerID string) string {
	return filepath.Join(layerPath, "state", "done_"+sanitizeFileToken(layerID)+".md")
}

// ParseOutcome resolves the structured exit status from state/done_<layer>.md first,
// then falls back to parsing JSON blocks or STATUS: directives from stream output.
func ParseOutcome(layerPath, layerID, streamOutput string) SessionOutcome {
	// 1. Prefer explicit state/done_<layer>.md written by the ephemeral agent
	if layerPath != "" {
		if raw, err := os.ReadFile(DoneFilePath(layerPath, layerID)); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
			if out, ok := parseOutcomeText(string(raw)); ok {
				out.ExplicitMarker = true
				return out
			}
		}
	}

	// 2. Fall back to structured JSON or STATUS: block in agent output
	if out, ok := parseOutcomeText(streamOutput); ok {
		out.ExplicitMarker = true
		return out
	}

	// 3. Default to DONE with tail summary (ExplicitMarker=false so strictOutcome can flag it)
	tail := strings.TrimSpace(streamOutput)
	if tailRunes := []rune(tail); len(tailRunes) > 400 {
		tail = string(tailRunes[len(tailRunes)-400:])
	}
	return SessionOutcome{
		Status:         OutcomeDone,
		Summary:        tail,
		ExplicitMarker: false,
	}
}

func parseOutcomeText(text string) (SessionOutcome, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return SessionOutcome{}, false
	}

	// Try fenced JSON blocks (check last match first so final output wins)
	if matches := jsonFenceRe.FindAllStringSubmatch(trimmed, -1); len(matches) > 0 {
		for i := len(matches) - 1; i >= 0; i-- {
			if out, ok := tryParseOutcomeJSON(matches[i][1]); ok {
				return out, true
			}
		}
	}

	// Try raw JSON lines (reverse order so final emitted JSON wins)
	lines := strings.Split(trimmed, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "{") && strings.HasSuffix(line, "}") {
			if out, ok := tryParseOutcomeJSON(line); ok {
				return out, true
			}
		}
	}

	// Try STATUS: directive lines (use last occurrence)
	allStatus := statusLineRe.FindAllStringSubmatchIndex(trimmed, -1)
	if len(allStatus) > 0 {
		last := allStatus[len(allStatus)-1]
		statusStr := strings.ToUpper(strings.TrimSpace(trimmed[last[2]:last[3]]))
		section := trimmed[last[0]:]

		out := SessionOutcome{
			Status: OutcomeStatus(statusStr),
		}
		if m := targetLayerLineRe.FindStringSubmatch(section); len(m) == 2 {
			out.TargetLayer = strings.TrimSpace(m[1])
		}
		if m := requestLineRe.FindStringSubmatch(section); len(m) == 2 {
			out.Request = strings.TrimSpace(m[1])
		}
		if m := reasonLineRe.FindStringSubmatch(section); len(m) == 2 {
			out.Reason = strings.TrimSpace(m[1])
		}
		if m := summaryLineRe.FindStringSubmatch(section); len(m) == 2 {
			out.Summary = strings.TrimSpace(m[1])
		}
		if out.Summary == "" && (out.Status == OutcomeDone || out.Status == OutcomeNeedsReview) {
			// Grab remaining non-empty lines after STATUS: DONE as summary
			rest := strings.TrimSpace(section[last[1]-last[0]:])
			out.Summary = truncateRunes(rest, 500, "")
		}
		return out, true
	}

	return SessionOutcome{}, false
}

func tryParseOutcomeJSON(raw string) (SessionOutcome, bool) {
	var obj struct {
		Status        string   `json:"status"`
		Summary       string   `json:"summary"`
		TargetLayer   string   `json:"targetLayer"`
		Target        string   `json:"target"`
		Request       string   `json:"request"`
		Reason        string   `json:"reason"`
		ContractDiff  string   `json:"contractDiff"`
		ChangedFiles  []string `json:"changedFiles"`
		TestsRun      []string `json:"testsRun"`
		OpenQuestions []string `json:"openQuestions"`
	}
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return SessionOutcome{}, false
	}
	st := strings.ToUpper(strings.TrimSpace(obj.Status))
	switch OutcomeStatus(st) {
	case OutcomeDone, OutcomeFailed, OutcomeNeedsUpstream, OutcomeBlocked, OutcomeNeedsReview:
		target := strings.TrimSpace(obj.TargetLayer)
		if target == "" {
			target = strings.TrimSpace(obj.Target)
		}
		return SessionOutcome{
			Status:        OutcomeStatus(st),
			Summary:       strings.TrimSpace(obj.Summary),
			TargetLayer:   target,
			Request:       strings.TrimSpace(obj.Request),
			Reason:        strings.TrimSpace(obj.Reason),
			ContractDiff:  strings.TrimSpace(obj.ContractDiff),
			ChangedFiles:  obj.ChangedFiles,
			TestsRun:      obj.TestsRun,
			OpenQuestions: obj.OpenQuestions,
		}, true
	default:
		return SessionOutcome{}, false
	}
}

func sanitizeFileToken(s string) string {
	var sb strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	if sb.Len() == 0 {
		return "layer"
	}
	return sb.String()
}
