package reviewer

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// High-confidence secret detection patterns
	rePrivateKey     = regexp.MustCompile(`(?i)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)
	rePrivateKeyEnd  = regexp.MustCompile(`(?i)-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	reAWSAccessKey   = regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)
	reGitHubToken    = regexp.MustCompile(`\b(?:ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|gh[ousr]_[A-Za-z0-9]{20,})\b`)
	reGitLabToken    = regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}\b`)
	reAnthropicKey   = regexp.MustCompile(`\bsk-ant-(?:api\d{2}-)?[A-Za-z0-9_-]{20,}\b`)
	reOpenAIKey      = regexp.MustCompile(`\bsk-(?:proj-|svcacct-|admin-)?[A-Za-z0-9_-]{20,}\b`)
	reStripeKey      = regexp.MustCompile(`\b[sr]k_live_[A-Za-z0-9]{16,}\b`)
	reGCPAPIKey      = regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)
	reSlackToken     = regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`)
	reJWTToken       = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`)
	reDBURIWithCreds = regexp.MustCompile(`(?i)\b(?:postgres(?:ql)?|mysql|mariadb|mongodb(?:\+srv)?|redis|rediss)://([^:/@\s]+):([^@\s/"'` + "`" + `]+)@([^\s/"'` + "`" + `]+)`)
	reGenericSecret  = regexp.MustCompile(`(?i)\b([a-z0-9_.-]*(?:api[_-]?key|secret(?:[_-]?key)?|password|passwd|access[_-]?token|auth[_-]?token|private[_-]?token|bearer[_-]?token|client[_-]?secret|token)[a-z0-9_.-]*)\s*(?::=|=|:)\s*(?:["'` + "`" + `]([^"'` + "`" + `\r\n]{10,})["'` + "`" + `]|([A-Za-z0-9_+./=-]{16,}))`)
	reEnvFallback    = regexp.MustCompile(`(?i)\b([a-z0-9_.-]*(?:api[_-]?key|secret(?:[_-]?key)?|password|passwd|access[_-]?token|auth[_-]?token|private[_-]?token|bearer[_-]?token|client[_-]?secret|token)[a-z0-9_.-]*)\s*(?::=|=|:)[^\r\n]*(?:os\.getenv|os\.lookupenv|process\.env|import\.meta\.env|os\.environ|getenv\(|env\.get\()[^\r\n]*?(?:\|\||\?\?|\bor\b)\s*["'` + "`" + `]([^"'` + "`" + `\r\n]{10,})["'` + "`" + `]`)
	reEnvKeyFallback = regexp.MustCompile(`(?i)(?:process\.env\.|import\.meta\.env\.|(?:os\.getenv|os\.lookupenv|getenv|env\.get)\s*\(\s*["'` + "`" + `]|os\.environ(?:\.get)?\s*[\[(]\s*["'` + "`" + `])([a-z0-9_.-]*(?:api[_-]?key|secret(?:[_-]?key)?|password|passwd|access[_-]?token|auth[_-]?token|private[_-]?token|bearer[_-]?token|client[_-]?secret|token)[a-z0-9_.-]*)[^\r\n]*?(?:\|\||\?\?|\bor\b)\s*["'` + "`" + `]([^"'` + "`" + `\r\n]{10,})["'` + "`" + `]`)

	// Debug leftover patterns
	reConsoleLog = regexp.MustCompile(`\bconsole\.log\s*\(`)
	reDebugger   = regexp.MustCompile(`\bdebugger\s*;`)
	reFmtDebug   = regexp.MustCompile(`(?i)\bfmt\.Print(?:ln|f)?\s*\(\s*["'\x60]debug\b`)
	rePdbTrace   = regexp.MustCompile(`\bpdb\.set_trace\s*\(`)
	reTodoRemove = regexp.MustCompile(`(?i)TODO\s*\(\s*remove\s*\)`)
)

var nonSecretKeySuffixes = []string{
	"path", "file", "dir", "url", "uri", "header", "param", "field",
	"label", "title", "message", "msg", "error", "err", "hint",
	"placeholder", "regex", "pattern", "prefix", "suffix", "type",
	"name", "count", "len", "length", "timeout", "ttl", "expiry",
	"duration", "format", "env", "var", "keyname",
	"service", "provider", "factory", "handler", "manager", "store",
	"repository", "repo", "validator", "generator", "resolver",
	"middleware", "scheme", "claim", "cookie", "issuer", "audience",
	"endpoint", "route", "section",
}

var placeholderTokens = []string{
	"example", "dummy", "placeholder", "changeme", "change_me", "change-me",
	"your_", "your-", "fake", "mock", "sample", "test", "xxx", "***",
	"redacted", "todo", "replace", "insert", "localhost", "127.0.0.1",
}

var envLookupMarkers = []string{
	"os.getenv", "os.lookupenv", "process.env", "import.meta.env",
	"os.environ", "getenv(", "env.get(",
}

func detectSecretFindings(repoName, file string, lineNum int, content string) []Finding {
	var out []Finding
	matchedTokens := make(map[string]bool)
	recordMatched := func(tok string) {
		if tok != "" {
			matchedTokens[tok] = true
		}
	}
	alreadyCovered := func(val string) bool {
		if matchedTokens[val] {
			return true
		}
		for tok := range matchedTokens {
			if tok != "" && strings.Contains(val, tok) {
				return true
			}
		}
		return false
	}

	// 1. High-confidence literal secret detectors (never exempted by env lookup markers,
	//    and all matching patterns on the same line are reported without early return).
	for _, m := range rePrivateKey.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Privater Schlüssel (Private Key) im Diff erkannt",
			Snippet:  redactLine(content, m, "-----BEGIN ***REDACTED*** PRIVATE KEY-----"),
		})
	}

	for _, m := range reAWSAccessKey.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "AWS Access Key ID im Diff erkannt",
			Snippet:  redactLine(content, m, "AKIA***REDACTED***"),
		})
	}

	for _, m := range reGitHubToken.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		prefix := "gh_***REDACTED***"
		switch {
		case strings.HasPrefix(m, "github_pat_"):
			prefix = "github_pat_***REDACTED***"
		case strings.HasPrefix(m, "ghp_"):
			prefix = "ghp_***REDACTED***"
		}
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "GitHub Access Token im Diff erkannt",
			Snippet:  redactLine(content, m, prefix),
		})
	}

	for _, m := range reGitLabToken.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "GitLab Personal Access Token im Diff erkannt",
			Snippet:  redactLine(content, m, "glpat-***REDACTED***"),
		})
	}

	for _, m := range reAnthropicKey.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Anthropic API Key im Diff erkannt",
			Snippet:  redactLine(content, m, "sk-ant-***REDACTED***"),
		})
	}

	for _, m := range reOpenAIKey.FindAllString(content, -1) {
		if strings.HasPrefix(m, "sk-ant-") || matchedTokens[m] {
			continue
		}
		recordMatched(m)
		prefix := "sk-***REDACTED***"
		if strings.HasPrefix(m, "sk-proj-") {
			prefix = "sk-proj-***REDACTED***"
		}
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "OpenAI API Key im Diff erkannt",
			Snippet:  redactLine(content, m, prefix),
		})
	}

	for _, m := range reStripeKey.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		prefix := m[:8] + "***REDACTED***"
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Stripe Live API Key im Diff erkannt",
			Snippet:  redactLine(content, m, prefix),
		})
	}

	for _, m := range reGCPAPIKey.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Google Cloud (GCP) API Key im Diff erkannt",
			Snippet:  redactLine(content, m, "AIza***REDACTED***"),
		})
	}

	for _, m := range reSlackToken.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		prefix := m[:5] + "***REDACTED***"
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Slack Token im Diff erkannt",
			Snippet:  redactLine(content, m, prefix),
		})
	}

	for _, m := range reJWTToken.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Hardcodiertes JWT-Token im Diff erkannt",
			Snippet:  redactLine(content, m, "eyJ***REDACTED***"),
		})
	}

	for _, m := range reDBURIWithCreds.FindAllStringSubmatch(content, -1) {
		if len(m) < 4 {
			continue
		}
		fullURI, pass := m[0], m[2]
		if !isLikelyDBPassword(pass) || matchedTokens[fullURI] {
			continue
		}
		recordMatched(fullURI)
		recordMatched(pass)
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Datenbank-URI mit eingebetteten Zugangsdaten im Diff erkannt",
			Snippet:  redactLine(content, pass, "***REDACTED***"),
		})
	}

	// 2. Generic secret assignments (skip heuristic generic checks in test files;
	//    high-confidence key formats like sk-, ghp_, AKIA, BEGIN PRIVATE KEY are already caught above).
	if isTestFile(file) {
		return out
	}

	// Do NOT blanket-exempt lines containing env lookup markers;
	// instead skip only values that are themselves env lookups, and also catch hardcoded fallbacks.
	for _, idx := range reGenericSecret.FindAllStringSubmatchIndex(content, -1) {
		if len(idx) != 8 || idx[2] < 0 || idx[3] < 0 {
			continue
		}
		rawKey := content[idx[2]:idx[3]]
		keyName := strings.ToLower(rawKey)
		isQuoted := idx[4] >= 0 && idx[5] > idx[4]
		var val string
		if isQuoted {
			val = content[idx[4]:idx[5]]
		} else if idx[6] >= 0 && idx[7] > idx[6] {
			// In programming language source files, unquoted RHS tokens are code expressions
			// (DI lookups, method calls, type/variable references), never hardcoded string literals.
			if isSourceCodeFile(file) {
				continue
			}
			if !hasValidUnquotedTerminator(content, idx[7]) {
				continue
			}
			val = content[idx[6]:idx[7]]
			if isLikelyUnquotedCodeValue(val) {
				continue
			}
		} else {
			continue
		}
		if isEnvLookupValue(val) || alreadyCovered(val) {
			continue
		}
		if isLikelyRealSecret(keyName, val) {
			recordMatched(val)
			out = append(out, Finding{
				Severity: "critical",
				Category: "secret",
				Repo:     repoName,
				File:     file,
				Line:     lineNum,
				Message:  fmt.Sprintf("Möglicherweise hartcodiertes Secret (%s) im Diff erkannt", rawKey),
				Snippet:  redactLine(content, val, "***REDACTED***"),
			})
		}
	}

	for _, reFB := range []*regexp.Regexp{reEnvFallback, reEnvKeyFallback} {
		for _, m := range reFB.FindAllStringSubmatch(content, -1) {
			if len(m) != 3 {
				continue
			}
			keyName := strings.ToLower(m[1])
			val := m[2]
			if isEnvLookupValue(val) || alreadyCovered(val) {
				continue
			}
			if isLikelyRealSecret(keyName, val) {
				recordMatched(val)
				out = append(out, Finding{
					Severity: "critical",
					Category: "secret",
					Repo:     repoName,
					File:     file,
					Line:     lineNum,
					Message:  fmt.Sprintf("Hartcodiertes Fallback-Secret (%s) neben Env-Lookup im Diff erkannt", m[1]),
					Snippet:  redactLine(content, val, "***REDACTED***"),
				})
			}
		}
	}

	return out
}

func isEnvLookupValue(val string) bool {
	lv := strings.ToLower(strings.TrimSpace(val))
	for _, marker := range envLookupMarkers {
		if strings.Contains(lv, marker) {
			return true
		}
	}
	return false
}

func isTestFile(path string) bool {
	if path == "" {
		return false
	}
	lower := strings.ToLower(filepath.ToSlash(path))
	base := filepath.Base(lower)
	return strings.HasSuffix(base, "_test.go") ||
		strings.HasSuffix(base, "tests.cs") ||
		strings.HasSuffix(base, "test.cs") ||
		strings.HasSuffix(base, ".spec.ts") ||
		strings.HasSuffix(base, ".spec.tsx") ||
		strings.HasSuffix(base, ".test.ts") ||
		strings.HasSuffix(base, ".test.tsx") ||
		strings.HasSuffix(base, ".spec.js") ||
		strings.HasSuffix(base, ".spec.jsx") ||
		strings.HasSuffix(base, ".test.js") ||
		strings.HasSuffix(base, ".test.jsx") ||
		strings.HasSuffix(base, "_test.py") ||
		strings.HasPrefix(base, "test_") ||
		strings.HasSuffix(base, "test.java") ||
		strings.HasSuffix(base, "tests.java") ||
		strings.HasSuffix(base, "_test.rs") ||
		strings.Contains("/"+lower, "/tests/") ||
		strings.Contains("/"+lower, "/test/") ||
		strings.Contains("/"+lower, "/__tests__/") ||
		strings.Contains("/"+lower, "/fixtures/") ||
		strings.Contains("/"+lower, "/testdata/")
}

func isSourceCodeFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".go", ".cs", ".csx", ".fs", ".vb",
		".ts", ".tsx", ".mts", ".cts",
		".js", ".jsx", ".mjs", ".cjs",
		".py", ".pyi",
		".java", ".kt", ".kts", ".scala", ".groovy",
		".rs", ".rb", ".php",
		".c", ".cc", ".cpp", ".cxx", ".h", ".hh", ".hpp",
		".swift", ".m", ".mm", ".dart", ".lua", ".zig", ".ex", ".exs",
		".json", ".jsonc", ".toml":
		return true
	default:
		return false
	}
}

func hasValidUnquotedTerminator(content string, endIdx int) bool {
	if endIdx >= len(content) {
		return true
	}
	switch content[endIdx] {
	case ' ', '\t', '\r', '\n', ';', ',', '#', '}', ']':
		return true
	default:
		return false
	}
}

func isLikelyUnquotedCodeValue(val string) bool {
	v := strings.TrimSpace(val)
	if v == "" {
		return true
	}
	// Reject dotted identifier chains such as "scope.ServiceProvider.GetRequiredService"
	if strings.Contains(v, ".") {
		parts := strings.Split(v, ".")
		allIdent := true
		for _, p := range parts {
			if !isIdentifierToken(p) {
				allIdent = false
				break
			}
		}
		if allIdent {
			return true
		}
	}
	// Unquoted generic secret values in config/env files must contain at least one digit;
	// pure alphabetic/underscore/hyphen tokens are typically type names, enums, or variable references.
	for _, r := range v {
		if r >= '0' && r <= '9' {
			return false
		}
	}
	return true
}

func isIdentifierToken(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		isLetter := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_'
		isDigit := r >= '0' && r <= '9'
		if i == 0 && !isLetter {
			return false
		}
		if !isLetter && !isDigit {
			return false
		}
	}
	return true
}

func isLikelyDBPassword(pass string) bool {
	p := strings.TrimSpace(pass)
	if len(p) < 4 {
		return false
	}
	if strings.Contains(p, "${") || strings.Contains(p, "{{") || (strings.HasPrefix(p, "<") && strings.HasSuffix(p, ">")) {
		return false
	}
	lp := strings.ToLower(p)
	for _, ph := range placeholderTokens {
		if strings.Contains(lp, ph) {
			return false
		}
	}
	switch lp {
	case "pass", "password", "passwd", "secret", "postgres", "root", "admin", "user":
		return false
	}
	return true
}

func isLikelyRealSecret(lowerKey, value string) bool {
	v := strings.TrimSpace(value)
	if len(v) < 10 {
		return false
	}
	// Ignore paths, URLs, templates, and natural-language sentences with whitespace
	if strings.ContainsAny(v, " \t") {
		return false
	}
	if strings.HasPrefix(v, "/") || strings.HasPrefix(v, "./") || strings.HasPrefix(v, "../") {
		return false
	}
	lv := strings.ToLower(v)
	if strings.HasPrefix(lv, "http://") || strings.HasPrefix(lv, "https://") || strings.HasPrefix(lv, "ws://") || strings.HasPrefix(lv, "wss://") {
		return false
	}
	if strings.Contains(v, "${") || strings.Contains(v, "{{") || (strings.HasPrefix(v, "<") && strings.HasSuffix(v, ">")) {
		return false
	}
	for _, suf := range nonSecretKeySuffixes {
		if strings.HasSuffix(lowerKey, suf) && lowerKey != suf {
			return false
		}
	}
	for _, ph := range placeholderTokens {
		if strings.Contains(lv, ph) {
			return false
		}
	}
	// Reject low-diversity strings like "aaaaaaaaaaaa" or "000000000000"
	uniq := make(map[rune]bool)
	for _, r := range v {
		uniq[r] = true
	}
	if len(uniq) < 4 {
		return false
	}
	return true
}

func redactLine(line, secret, replacement string) string {
	return clipSnippet(redactText(strings.TrimSpace(line), secret, replacement, false))
}

func redactText(line, secret, replacement string, allowUnquoted bool) string {
	masked := line
	if secret != "" {
		masked = strings.ReplaceAll(masked, secret, replacement)
	}
	// Defense in depth: mask any other known token patterns on the same line
	masked = rePrivateKey.ReplaceAllString(masked, "-----BEGIN ***REDACTED*** PRIVATE KEY-----")
	masked = reAWSAccessKey.ReplaceAllString(masked, "AKIA***REDACTED***")
	masked = reGitHubToken.ReplaceAllString(masked, "gh_***REDACTED***")
	masked = reGitLabToken.ReplaceAllString(masked, "glpat-***REDACTED***")
	masked = reAnthropicKey.ReplaceAllString(masked, "sk-ant-***REDACTED***")
	masked = reOpenAIKey.ReplaceAllString(masked, "sk-***REDACTED***")
	masked = reStripeKey.ReplaceAllString(masked, "sk_live_***REDACTED***")
	masked = reGCPAPIKey.ReplaceAllString(masked, "AIza***REDACTED***")
	masked = reSlackToken.ReplaceAllString(masked, "xox-***REDACTED***")
	masked = reJWTToken.ReplaceAllString(masked, "eyJ***REDACTED***")
	masked = reDBURIWithCreds.ReplaceAllStringFunc(masked, func(u string) string {
		if m := reDBURIWithCreds.FindStringSubmatch(u); len(m) >= 4 {
			return strings.Replace(u, ":"+m[2]+"@", ":***REDACTED***@", 1)
		}
		return "***REDACTED***"
	})
	masked = redactGenericMatches(masked, allowUnquoted)
	for _, reFB := range []*regexp.Regexp{reEnvFallback, reEnvKeyFallback} {
		masked = redactEnvFallbackMatches(masked, reFB)
	}
	return masked
}

func redactGenericMatches(masked string, allowUnquoted bool) string {
	matches := reGenericSecret.FindAllStringSubmatchIndex(masked, -1)
	if len(matches) == 0 {
		return masked
	}
	var sb strings.Builder
	last := 0
	changed := false
	for _, idx := range matches {
		if len(idx) != 8 || idx[2] < 0 || idx[3] < 0 {
			continue
		}
		keyName := strings.ToLower(masked[idx[2]:idx[3]])
		var valStart, valEnd int
		if idx[4] >= 0 && idx[5] > idx[4] {
			valStart, valEnd = idx[4], idx[5]
		} else if allowUnquoted && idx[6] >= 0 && idx[7] > idx[6] {
			if !hasValidUnquotedTerminator(masked, idx[7]) {
				continue
			}
			valStart, valEnd = idx[6], idx[7]
			if isLikelyUnquotedCodeValue(masked[valStart:valEnd]) {
				continue
			}
		} else {
			continue
		}
		val := masked[valStart:valEnd]
		if isEnvLookupValue(val) || !isLikelyRealSecret(keyName, val) {
			continue
		}
		sb.WriteString(masked[last:valStart])
		sb.WriteString("***REDACTED***")
		last = valEnd
		changed = true
	}
	if !changed {
		return masked
	}
	sb.WriteString(masked[last:])
	return sb.String()
}

func redactEnvFallbackMatches(masked string, reFB *regexp.Regexp) string {
	matches := reFB.FindAllStringSubmatchIndex(masked, -1)
	if len(matches) == 0 {
		return masked
	}
	var sb strings.Builder
	last := 0
	changed := false
	for _, idx := range matches {
		if len(idx) != 6 || idx[2] < 0 || idx[3] < 0 || idx[4] < 0 || idx[5] <= idx[4] {
			continue
		}
		keyName := strings.ToLower(masked[idx[2]:idx[3]])
		val := masked[idx[4]:idx[5]]
		if isEnvLookupValue(val) || !isLikelyRealSecret(keyName, val) {
			continue
		}
		sb.WriteString(masked[last:idx[4]])
		sb.WriteString("***REDACTED***")
		last = idx[5]
		changed = true
	}
	if !changed {
		return masked
	}
	sb.WriteString(masked[last:])
	return sb.String()
}

func redactLineWithKeyState(line string, inPrivateKey bool, allowUnquoted bool) (string, bool) {
	if inPrivateKey {
		if rePrivateKeyEnd.MatchString(line) {
			return "-----END ***REDACTED*** PRIVATE KEY-----", false
		}
		if strings.TrimSpace(line) == "" {
			return line, true
		}
		return "***REDACTED***", true
	}
	if rePrivateKey.MatchString(line) {
		if endIdx := rePrivateKeyEnd.FindStringIndex(line); endIdx != nil {
			if startIdx := rePrivateKey.FindStringIndex(line); startIdx != nil && startIdx[0] < endIdx[1] {
				replaced := line[:startIdx[0]] + "-----BEGIN ***REDACTED*** PRIVATE KEY-----" + line[endIdx[1]:]
				return redactText(replaced, "", "", allowUnquoted), false
			}
		}
		return redactText(line, "", "", allowUnquoted), true
	}
	return redactText(line, "", "", allowUnquoted), false
}

func isDiffHeaderLine(line string) bool {
	return strings.HasPrefix(line, "diff --git ") ||
		strings.HasPrefix(line, "index ") ||
		strings.HasPrefix(line, "--- ") ||
		strings.HasPrefix(line, "+++ ") ||
		strings.HasPrefix(line, "@@ ") ||
		strings.HasPrefix(line, "Binary files ") ||
		line == "GIT binary patch" ||
		strings.HasPrefix(line, "new file mode ") ||
		strings.HasPrefix(line, "deleted file mode ") ||
		strings.HasPrefix(line, "old mode ") ||
		strings.HasPrefix(line, "new mode ") ||
		strings.HasPrefix(line, "similarity index ") ||
		strings.HasPrefix(line, "dissimilarity index ") ||
		strings.HasPrefix(line, "rename from ") ||
		strings.HasPrefix(line, "rename to ") ||
		strings.HasPrefix(line, "copy from ") ||
		strings.HasPrefix(line, "copy to ")
}

func redactUnifiedDiff(diff string) string {
	if diff == "" {
		return ""
	}
	lines := strings.Split(diff, "\n")
	currentFile := ""
	currentProtected := false
	inPrivateKey := false

	for i, rawLine := range lines {
		cr := ""
		line := rawLine
		if strings.HasSuffix(line, "\r") {
			cr = "\r"
			line = strings.TrimSuffix(line, "\r")
		}

		if strings.HasPrefix(line, "diff --git ") {
			inPrivateKey = false
			currentFile = ""
			currentProtected = false
			if m := reDiffGit.FindStringSubmatch(line); len(m) == 3 {
				src := normalizeDiffPath(m[1])
				currentFile = normalizeDiffPath(m[2])
				currentProtected = isProtectedPath(src) || isProtectedPath(currentFile)
			}
			continue
		}
		if strings.HasPrefix(line, "+++ ") {
			inPrivateKey = false
			target := strings.TrimSpace(strings.TrimPrefix(line, "+++ "))
			if target != "/dev/null" {
				p := normalizeDiffPath(strings.TrimPrefix(target, "b/"))
				if p != "" {
					currentFile = p
					currentProtected = currentProtected || isProtectedPath(currentFile)
				}
			}
			continue
		}
		if strings.HasPrefix(line, "--- ") {
			inPrivateKey = false
			target := strings.TrimSpace(strings.TrimPrefix(line, "--- "))
			if target != "/dev/null" {
				p := normalizeDiffPath(strings.TrimPrefix(target, "a/"))
				if p != "" {
					if currentFile == "" {
						currentFile = p
					}
					currentProtected = currentProtected || isProtectedPath(p)
				}
			}
			continue
		}
		if strings.HasPrefix(line, "@@ ") {
			inPrivateKey = false
			continue
		}
		if isDiffHeaderLine(line) || line == `\ No newline at end of file` || line == "" {
			continue
		}

		prefix := ""
		body := line
		if line[0] == '+' || line[0] == '-' || line[0] == ' ' {
			prefix = line[:1]
			body = line[1:]
		}
		// Leave repository separator headers produced by ScanWorkspaceWithOptions intact.
		if prefix == "" && strings.HasPrefix(line, "=== Repository: ") && strings.HasSuffix(line, " ===") {
			inPrivateKey = false
			continue
		}

		if currentProtected {
			if body != "" {
				lines[i] = prefix + "***REDACTED***" + cr
			}
			continue
		}

		allowUnquoted := !isSourceCodeFile(currentFile)
		redacted, nextInKey := redactLineWithKeyState(body, inPrivateKey, allowUnquoted)
		inPrivateKey = nextInKey
		if redacted != body {
			lines[i] = prefix + redacted + cr
		}
	}

	return strings.Join(lines, "\n")
}

func detectDebugFindings(repoName, file string, lineNum int, content string) []Finding {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return nil
	}
	snippet := ""
	getSnippet := func() string {
		if snippet == "" {
			if isSourceCodeFile(file) {
				snippet = redactLine(content, "", "")
			} else {
				snippet = clipSnippet(redactText(trimmed, "", "", true))
			}
		}
		return snippet
	}
	var out []Finding
	if reConsoleLog.MatchString(content) {
		out = append(out, Finding{
			Severity: "warning",
			Category: "debug",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Debug-Rest erkannt: console.log(...)",
			Snippet:  getSnippet(),
		})
	}
	if reDebugger.MatchString(content) {
		out = append(out, Finding{
			Severity: "warning",
			Category: "debug",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Debug-Rest erkannt: debugger;",
			Snippet:  getSnippet(),
		})
	}
	if reFmtDebug.MatchString(content) {
		out = append(out, Finding{
			Severity: "warning",
			Category: "debug",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Debug-Rest erkannt: fmt.Println(\"DEBUG...\")",
			Snippet:  getSnippet(),
		})
	}
	if rePdbTrace.MatchString(content) {
		out = append(out, Finding{
			Severity: "warning",
			Category: "debug",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Debug-Rest erkannt: pdb.set_trace()",
			Snippet:  getSnippet(),
		})
	}
	if reTodoRemove.MatchString(content) {
		out = append(out, Finding{
			Severity: "warning",
			Category: "debug",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Temporärer Marker erkannt: TODO(remove)",
			Snippet:  getSnippet(),
		})
	}
	return out
}
