package bus

import (
	"regexp"
	"strings"
)

const eventRedactedPlaceholder = "[REDACTED]"

var (
	// Keep patterns aligned with internal/runner/history.go without introducing an import cycle.
	reEventPEMBlock        = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	reEventPEMUnclosed     = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*`)
	reEventAuthHeader      = regexp.MustCompile(`(?i)\b(authorization\s*[:=]\s*(?:bearer|basic|token)\s+)([^\s"'` + "`" + `,;]+)`)
	reEventBearer          = regexp.MustCompile(`(?i)\b(bearer\s+)[A-Za-z0-9._~+/=-]{16,}`)
	reEventGitHubToken     = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9_-]{4,}|github_pat_[A-Za-z0-9_-]{8,})\b`)
	reEventGitLabToken     = regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{8,}\b`)
	reEventSlackToken      = regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{8,}\b`)
	reEventSecretKey       = regexp.MustCompile(`\b(?:sk|rk)[-_](?:proj-|ant-|live-|test-)?[A-Za-z0-9_-]{6,}\b`)
	reEventAWSAccess       = regexp.MustCompile(`\bAKIA[0-9A-Z]{8,}\b`)
	reEventGCPAPIKey       = regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)
	reEventJWT             = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`)
	reEventCredentialedURL = regexp.MustCompile(`(?i)\b((?:https?|postgres(?:ql)?|mysql|mariadb|mongodb(?:\+srv)?|redis|rediss|amqp|amqps)://)([^/\s:@]+:[^/\s@]+)@`)
	reEventURLQuerySecret  = regexp.MustCompile(`(?i)([?&](?:api[_-]?key|apikey|x-api-key|token|access[_-]?token|auth[_-]?token|refresh[_-]?token|id[_-]?token|secret|client[_-]?secret|password|passwd|pwd|private[_-]?key|sig|signature)=)([^&#\s"'` + "`" + `<>]+)`)
	reEventKVSecret        = regexp.MustCompile(`(?i)\b((?:[a-z0-9_-]*[_-])?(?:api[_-]?key|apikey|access[_-]?token|auth[_-]?token|refresh[_-]?token|client[_-]?secret|private[_-]?key|password|passwd|secret)\s*=\s*["']?)([^\s"',;}]+)`)
	reEventJSONSecret      = regexp.MustCompile(`(?i)("(?:[a-z0-9_-]*[_-])?(?:api[_-]?key|apikey|access[_-]?token|auth[_-]?token|refresh[_-]?token|client[_-]?secret|private[_-]?key|password|passwd|secret)"\s*:\s*")([^"]+)`)
)

func redactEventKV(re *regexp.Regexp, s string) string {
	return re.ReplaceAllStringFunc(s, func(match string) string {
		idx := re.FindStringSubmatchIndex(match)
		if len(idx) < 6 {
			return match
		}
		prefix := match[idx[2]:idx[3]]
		val := match[idx[4]:idx[5]]
		if val == eventRedactedPlaceholder ||
			strings.HasPrefix(val, eventRedactedPlaceholder+"&") ||
			strings.HasPrefix(val, eventRedactedPlaceholder+"#") {
			return match
		}
		return prefix + eventRedactedPlaceholder
	})
}

func redactEventText(s string) string {
	if s == "" {
		return ""
	}
	out := reEventPEMBlock.ReplaceAllString(s, eventRedactedPlaceholder)
	out = reEventPEMUnclosed.ReplaceAllString(out, eventRedactedPlaceholder)
	out = reEventAuthHeader.ReplaceAllString(out, "${1}"+eventRedactedPlaceholder)
	out = reEventBearer.ReplaceAllString(out, "${1}"+eventRedactedPlaceholder)
	out = reEventGitHubToken.ReplaceAllString(out, eventRedactedPlaceholder)
	out = reEventGitLabToken.ReplaceAllString(out, eventRedactedPlaceholder)
	out = reEventSlackToken.ReplaceAllString(out, eventRedactedPlaceholder)
	out = reEventSecretKey.ReplaceAllString(out, eventRedactedPlaceholder)
	out = reEventAWSAccess.ReplaceAllString(out, eventRedactedPlaceholder)
	out = reEventGCPAPIKey.ReplaceAllString(out, eventRedactedPlaceholder)
	out = reEventJWT.ReplaceAllString(out, eventRedactedPlaceholder)
	out = reEventCredentialedURL.ReplaceAllString(out, "${1}"+eventRedactedPlaceholder+"@")
	out = reEventURLQuerySecret.ReplaceAllString(out, "${1}"+eventRedactedPlaceholder)
	out = redactEventKV(reEventKVSecret, out)
	out = redactEventKV(reEventJSONSecret, out)
	return out
}

func redactEventData(data map[string]any) map[string]any {
	if data == nil {
		return nil
	}
	out := make(map[string]any, len(data))
	for k, v := range data {
		out[k] = redactEventValue(v)
	}
	return out
}

func redactEventValue(v any) any {
	switch val := v.(type) {
	case string:
		return redactEventText(val)
	case map[string]any:
		return redactEventData(val)
	case map[string]string:
		if val == nil {
			return nil
		}
		out := make(map[string]string, len(val))
		for k, s := range val {
			out[k] = redactEventText(s)
		}
		return out
	case []any:
		if val == nil {
			return nil
		}
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = redactEventValue(item)
		}
		return out
	case []string:
		if val == nil {
			return nil
		}
		out := make([]string, len(val))
		for i, s := range val {
			out[i] = redactEventText(s)
		}
		return out
	default:
		return v
	}
}
