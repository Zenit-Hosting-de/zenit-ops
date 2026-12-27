package devstack

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

const (
	maxDotEnvBytes   = 512 * 1024 // 512 KiB
	redactedEnvValue = "[REDACTED]"
)

var (
	reEnvVarKey            = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	reSensitiveEnvURICreds = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^/\s:@]*:[^/\s@]+@`)
	reSensitiveEnvVal      = regexp.MustCompile(`(?:ghp_[A-Za-z0-9]{20,}|gho_[A-Za-z0-9]{20,}|ghs_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{10,}|glpat-[A-Za-z0-9_-]{20,}|(?:sk|rk)_live_[A-Za-z0-9]{16,}|sk-[A-Za-z0-9_-]{20,}|AKIA[0-9A-Z]{16}|ASIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{35}|xox[baprs]-[A-Za-z0-9-]{10,}|-----BEGIN (?:RSA |EC |OPENSSH |DSA |ENCRYPTED )?PRIVATE KEY-----|(?i:\bbearer\s+\S+))`)
	reSensitiveEnvHeader   = regexp.MustCompile(`(?i)\b(?:authorization|proxy-authorization|x-api-key|api-key|cookie|set-cookie)\s*:\s*\S+`)
)

var blockedLoaderEnvVars = map[string]bool{
	"LD_PRELOAD":            true,
	"LD_LIBRARY_PATH":       true,
	"DYLD_INSERT_LIBRARIES": true,
	"DYLD_LIBRARY_PATH":     true,
	"NODE_OPTIONS":          true,
	"PYTHONSTARTUP":         true,
	"PYTHONPATH":            true,
}

var exactSensitiveEnvKeys = map[string]bool{
	"ZENIT_OPS_TOKEN":                true,
	"ZENIT_LAN_ACCESS_TOKEN":         true,
	"ZENIT_AUTH_TOKEN":               true,
	"ZENIT_SESSION_SECRET":           true,
	"ZENIT_VAULT_KEY":                true,
	"ZENIT_WEBHOOK_SECRET":           true,
	"GITHUB_TOKEN":                   true,
	"GH_TOKEN":                       true,
	"GH_ENTERPRISE_TOKEN":            true,
	"GITLAB_TOKEN":                   true,
	"GL_TOKEN":                       true,
	"GITEA_TOKEN":                    true,
	"FORGEJO_TOKEN":                  true,
	"BITBUCKET_TOKEN":                true,
	"AWS_ACCESS_KEY_ID":              true,
	"AWS_SECRET_ACCESS_KEY":          true,
	"AWS_SESSION_TOKEN":              true,
	"AWS_SECURITY_TOKEN":             true,
	"GOOGLE_APPLICATION_CREDENTIALS": true,
	"SSH_AUTH_SOCK":                  true,
	"GPG_AGENT_INFO":                 true,
	"DATABASE_URL":                   true,
}

var sensitiveEnvKeySubstrings = []string{
	"TOKEN",
	"SECRET",
	"PASSWORD",
	"PASSWD",
	"PASSPHRASE",
	"CREDENTIAL",
	"APIKEY",
	"API_KEY",
	"PRIVATE_KEY",
	"ACCESS_KEY",
	"CONNECTION_STRING",
	"DATABASE_URL",
}

var sensitiveEnvKeySegments = map[string]bool{
	"KEY":    true,
	"PASS":   true,
	"PWD":    true,
	"AUTH":   true,
	"BEARER": true,
	"JWT":    true,
	"HMAC":   true,
	"DSN":    true,
	"PAT":    true,
	"COOKIE": true,
}

func isBlockedLoaderEnvKey(key string) bool {
	return blockedLoaderEnvVars[strings.ToUpper(strings.TrimSpace(key))]
}

func isSensitiveEnvKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	if upper == "" || upper == "PWD" || upper == "OLDPWD" {
		return false
	}
	if exactSensitiveEnvKeys[upper] || strings.HasPrefix(upper, "AWS_SECRET") {
		return true
	}
	for _, sub := range sensitiveEnvKeySubstrings {
		if strings.Contains(upper, sub) {
			return true
		}
	}
	for _, seg := range strings.FieldsFunc(upper, func(r rune) bool { return r == '_' || r == '-' }) {
		if sensitiveEnvKeySegments[seg] {
			return true
		}
	}
	return false
}

func isSensitiveEnvValue(val string) bool {
	if val == "" {
		return false
	}
	return reSensitiveEnvURICreds.MatchString(val) || reSensitiveEnvVal.MatchString(val) || reSensitiveEnvHeader.MatchString(val)
}

func redactEnvMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]string, len(src))
	for k, v := range src {
		if isSensitiveEnvKey(k) || isSensitiveEnvValue(v) {
			dst[k] = redactedEnvValue
		} else {
			dst[k] = v
		}
	}
	return dst
}

func redactServiceSpec(spec ServiceSpec) ServiceSpec {
	spec.Env = redactEnvMap(spec.Env)
	if len(spec.DependsOn) > 0 {
		cp := make([]string, len(spec.DependsOn))
		copy(cp, spec.DependsOn)
		spec.DependsOn = cp
	}
	return spec
}

// buildCommandEnv merges os.Environ() (with sensitive daemon/secret vars stripped),
// workspace/workDir .env & .env.local files, and explicit spec.Env (with dangerous loader vars blocked),
// deduplicating keys so precedence is: spec.Env > workDir/.env.local > workDir/.env > wsPath/.env.local > wsPath/.env > os.Environ().
func buildCommandEnv(workDir, wsPath string, extra map[string]string) []string {
	merged := make(map[string]string, 64)
	for _, entry := range os.Environ() {
		if idx := strings.IndexByte(entry, '='); idx > 0 {
			k := entry[:idx]
			v := entry[idx+1:]
			if isSensitiveEnvKey(k) || isSensitiveEnvValue(v) {
				continue
			}
			merged[k] = v
		}
	}

	absWorkDir := cleanAbsPath(workDir)
	absWSPath := cleanAbsPath(wsPath)

	loadEnvDir := func(dir string) {
		if dir == "" {
			return
		}
		rootDir := dir
		if absWSPath != "" && isLexicallyWithin(absWSPath, dir) {
			rootDir = absWSPath
		}
		for _, fname := range []string{".env", ".env.local"} {
			for _, kv := range parseDotEnvFileInRoot(rootDir, filepath.Join(dir, fname)) {
				if isBlockedLoaderEnvKey(kv.key) {
					continue
				}
				merged[kv.key] = kv.value
			}
		}
	}

	if absWSPath != "" && absWSPath != absWorkDir {
		loadEnvDir(absWSPath)
	}
	loadEnvDir(absWorkDir)

	for k, v := range extra {
		k = strings.TrimSpace(k)
		if k == "" || !reEnvVarKey.MatchString(k) || isBlockedLoaderEnvKey(k) {
			continue
		}
		merged[k] = v
	}

	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	env := make([]string, 0, len(keys))
	for _, k := range keys {
		env = append(env, k+"="+merged[k])
	}
	return env
}

func isLexicallyWithin(rootDir, targetDir string) bool {
	rel, err := filepath.Rel(rootDir, targetDir)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

type dotEnvKV struct {
	key   string
	value string
}

func parseDotEnvFile(path string) []dotEnvKV {
	absPath := cleanAbsPath(path)
	if absPath == "" {
		return nil
	}
	return parseDotEnvFileInRoot(filepath.Dir(absPath), absPath)
}

func parseDotEnvFileInRoot(rootDir, path string) []dotEnvKV {
	absRoot := cleanAbsPath(rootDir)
	absPath := cleanAbsPath(path)
	if absRoot == "" || absPath == "" {
		return nil
	}
	if isProtectedDirPath(absRoot) || isProtectedDirPath(filepath.Dir(absPath)) {
		return nil
	}
	relPath, err := filepath.Rel(absRoot, absPath)
	if err != nil || relPath == "." || relPath == ".." || strings.HasPrefix(relPath, ".."+string(filepath.Separator)) || filepath.IsAbs(relPath) {
		return nil
	}

	fi, err := os.Lstat(absPath)
	if err != nil {
		return nil
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(absPath)
		if err != nil {
			return nil
		}
		if config.IsProtectedPath(resolved) || isProtectedDirPath(filepath.Dir(resolved)) {
			return nil
		}
		rfi, err := os.Stat(resolved)
		if err != nil || !rfi.Mode().IsRegular() {
			return nil
		}
	} else if !fi.Mode().IsRegular() {
		return nil
	}

	raw, err := fsutil.ReadFileInRoot(absRoot, relPath, maxDotEnvBytes)
	if err != nil || len(raw) == 0 {
		return nil
	}
	content := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(content, "\n")
	var out []dotEnvKV

	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "export ") {
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "export "))
		}
		eqIdx := strings.IndexByte(trimmed, '=')
		if eqIdx <= 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:eqIdx])
		if !reEnvVarKey.MatchString(key) {
			continue
		}
		valRaw := strings.TrimLeft(trimmed[eqIdx+1:], " \t")
		if valRaw == "" {
			out = append(out, dotEnvKV{key: key, value: ""})
			continue
		}

		if valRaw[0] == '"' || valRaw[0] == '\'' {
			quote := valRaw[0]
			var buf strings.Builder
			buf.WriteString(valRaw[1:])
			closed := false
			for {
				s := buf.String()
				if pos := findClosingQuote(s, quote); pos >= 0 {
					val := s[:pos]
					if quote == '"' {
						val = unescapeDoubleQuoted(val)
					}
					out = append(out, dotEnvKV{key: key, value: val})
					closed = true
					break
				}
				if i+1 >= len(lines) {
					break
				}
				i++
				buf.WriteByte('\n')
				buf.WriteString(lines[i])
			}
			if !closed {
				val := buf.String()
				if quote == '"' {
					val = unescapeDoubleQuoted(val)
				}
				out = append(out, dotEnvKV{key: key, value: val})
			}
			continue
		}

		// Unquoted value: strip inline comment preceded by whitespace.
		val := strings.TrimSpace(valRaw)
		for j := 0; j < len(val); j++ {
			if val[j] == '#' && j > 0 && (val[j-1] == ' ' || val[j-1] == '\t') {
				val = strings.TrimSpace(val[:j])
				break
			}
		}
		out = append(out, dotEnvKV{key: key, value: val})
	}
	return out
}

func findClosingQuote(s string, quote byte) int {
	escaped := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote == '"' {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
		}
		if ch == quote {
			return i
		}
	}
	return -1
}

func unescapeDoubleQuoted(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n':
				sb.WriteByte('\n')
			case 'r':
				sb.WriteByte('\r')
			case 't':
				sb.WriteByte('\t')
			case '"', '\\':
				sb.WriteByte(s[i])
			default:
				sb.WriteByte('\\')
				sb.WriteByte(s[i])
			}
			continue
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

func normalizeRestartPolicy(raw string) (string, error) {
	p := strings.ToLower(strings.TrimSpace(raw))
	switch p {
	case "", "never", "on-failure", "always":
		return p, nil
	default:
		return "", fmt.Errorf("invalid restartPolicy %q (allowed: never, on-failure, always)", raw)
	}
}

func cleanStringSlice(src []string) []string {
	if len(src) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(src))
	out := make([]string, 0, len(src))
	for _, s := range src {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cloneServiceSpec(spec ServiceSpec) ServiceSpec {
	spec.Env = cloneEnvMap(spec.Env)
	if len(spec.DependsOn) > 0 {
		cp := make([]string, len(spec.DependsOn))
		copy(cp, spec.DependsOn)
		spec.DependsOn = cp
	}
	return spec
}

func cloneEnvMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func sanitizeWorkspaceID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "default"
	}
	var sb strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	return sb.String()
}

func truncateText(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if maxLen <= 0 || utf8.RuneCountInString(s) <= maxLen {
		return s
	}
	runes := []rune(s)
	if maxLen <= 3 {
		return string(runes[:maxLen])
	}
	return string(runes[:maxLen-3]) + "..."
}
