package envvault

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

// secretKeyTokens are case-insensitive substrings indicating a secret environment variable name.
var secretKeyTokens = []string{
	"TOKEN",
	"SECRET",
	"KEY",
	"PASS",
	"PWD",
	"AUTH",
	"CREDENTIAL",
	"DSN",
	"DATABASE_URL",
	"PRIVATE",
	"COOKIE",
	"JWT",
	"CERT",
	"WEBHOOK",
}

type secretPatternRule struct {
	name     string
	severity string
	re       *regexp.Regexp
	isPEM    bool
	isDBURI  bool
}

var secretLeakRules = []secretPatternRule{
	{
		name:     "github_classic_token",
		severity: "high",
		re:       regexp.MustCompile(`ghp_[A-Za-z0-9]{20,}`),
	},
	{
		name:     "github_fine_grained_pat",
		severity: "high",
		re:       regexp.MustCompile(`github_pat_[A-Za-z0-9_]{10,}`),
	},
	{
		name:     "gitlab_pat",
		severity: "high",
		re:       regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}\b`),
	},
	{
		name:     "stripe_live_key",
		severity: "high",
		re:       regexp.MustCompile(`\b(?:sk|rk)_live_[A-Za-z0-9]{16,}\b`),
	},
	{
		name:     "gcp_api_key",
		severity: "high",
		re:       regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`),
	},
	{
		name:     "api_secret_key",
		severity: "high",
		re:       regexp.MustCompile(`(?:^|[^A-Za-z0-9_-])(sk-[A-Za-z0-9_-]{20,})`),
	},
	{
		name:     "aws_access_key_id",
		severity: "high",
		re:       regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	},
	{
		name:     "private_key_block",
		severity: "high",
		re:       regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----`),
		isPEM:    true,
	},
	{
		name:     "slack_token",
		severity: "high",
		re:       regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}`),
	},
	{
		name:     "database_uri_credentials",
		severity: "high",
		re:       regexp.MustCompile(`\b(?:postgres(?:ql)?|mysql|mariadb|mongodb(?:\+srv)?|rediss?)://[^/\s:@]*:[^/\s@${}]{3,}@[^\s"'` + "`" + `]+`),
		isDBURI:  true,
	},
	{
		name:     "jwt_token",
		severity: "medium",
		re:       regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{16,}\b`),
	},
}

var skippedScanDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	".next":        true,
	".nuxt":        true,
	".angular":     true,
	".cache":       true,
	"vendor":       true,
	"target":       true,
	"__pycache__":  true,
	".venv":        true,
	"venv":         true,
	"coverage":     true,
}

var skippedBinaryExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".ico": true,
	".pdf": true, ".zip": true, ".tar": true, ".gz": true, ".bz2": true, ".xz": true, ".7z": true,
	".wasm": true, ".exe": true, ".dll": true, ".so": true, ".dylib": true, ".a": true, ".o": true,
	".woff": true, ".woff2": true, ".ttf": true, ".otf": true, ".eot": true,
	".mp3": true, ".mp4": true, ".mov": true, ".avi": true, ".mkv": true, ".wav": true,
	".db": true, ".sqlite": true, ".sqlite3": true,
}

var skippedLockFiles = map[string]bool{
	"package-lock.json": true,
	"pnpm-lock.yaml":    true,
	"yarn.lock":         true,
	"go.sum":            true,
	"cargo.lock":        true,
	"composer.lock":     true,
	"poetry.lock":       true,
}

var composeFilenames = []string{
	"docker-compose.yml",
	"docker-compose.yaml",
	"compose.yml",
	"compose.yaml",
}

// IsLikelySecretKey returns true if the environment variable key name likely holds a secret.
func IsLikelySecretKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	if upper == "" {
		return false
	}
	for _, token := range secretKeyTokens {
		if strings.Contains(upper, token) {
			return true
		}
	}
	return false
}

// isLikelySecretValue returns true if a raw value matches a known high-signal secret token or credential URI.
func isLikelySecretValue(val string) bool {
	if val == "" {
		return false
	}
	for _, rule := range secretLeakRules {
		if rule.re.MatchString(val) {
			return true
		}
	}
	return uriCredsRegex.MatchString(val)
}

// MaskValue strictly masks secret values and truncates non-secret previews.
// Raw secret values are NEVER returned.
func MaskValue(key, val string) string {
	if val == "" {
		return ""
	}
	if IsLikelySecretKey(key) || isLikelySecretValue(val) {
		return maskSecret(val)
	}
	clean := strings.ReplaceAll(val, "\r", " ")
	clean = strings.ReplaceAll(clean, "\n", " ")
	runes := []rune(clean)
	if len(runes) <= maxNonSecretPreviewLen {
		return clean
	}
	return string(runes[:maxNonSecretPreviewLen-3]) + "..."
}

func maskSecret(val string) string {
	if strings.ContainsAny(val, "\r\n") || strings.Contains(val, "PRIVATE KEY") {
		return "••••••"
	}
	runes := []rune(val)
	if len(runes) <= 6 {
		return fmt.Sprintf("•••• (%d)", len(runes))
	}
	return string(runes[:3]) + "••••" + string(runes[len(runes)-2:])
}

// --- Secret leak scanner ---

var scanFileLimit = maxScanFilesPerRepo

func scanRepoForSecrets(repoPath, wsRootPath, layerName string, trackedFiles map[string]bool, ignoreMatcher gitIgnoreMatcher, limit int) ([]SecretFinding, bool) {
	if limit <= 0 {
		return nil, true
	}
	absRepo, err := filepath.Abs(repoPath)
	if err != nil {
		return nil, false
	}
	realRepo, err := filepath.EvalSymlinks(absRepo)
	if err != nil {
		return nil, false
	}
	realRepo = filepath.Clean(realRepo)
	if config.IsProtectedPath(repoPath) || config.IsProtectedPath(absRepo) || config.IsProtectedPath(realRepo) {
		return nil, false
	}

	var findings []SecretFinding
	scannedFiles := 0
	truncated := false
	fileCap := scanFileLimit
	if fileCap <= 0 {
		fileCap = maxScanFilesPerRepo
	}

	_ = filepath.WalkDir(realRepo, func(fullPath string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if len(findings) >= limit {
			truncated = true
			return fs.SkipAll
		}

		rel, relErr := filepath.Rel(realRepo, fullPath)
		if relErr != nil || rel == "." {
			return nil
		}
		relSlash := filepath.ToSlash(rel)

		// Strictly skip protected system/secret paths.
		if config.IsProtectedPath(relSlash) || config.IsProtectedPath(d.Name()) || config.IsProtectedPath(fullPath) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			if skippedScanDirs[strings.ToLower(d.Name())] {
				return filepath.SkipDir
			}
			return nil
		}

		// Skip symlinks to prevent escaping repository or looping.
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}

		baseLower := strings.ToLower(d.Name())
		if skippedLockFiles[baseLower] {
			return nil
		}
		if skippedBinaryExts[strings.ToLower(filepath.Ext(baseLower))] {
			return nil
		}

		// Local non-example .env files are supposed to hold local secrets unless tracked in Git!
		if isLocalEnvFilename(d.Name()) && !trackedFiles[relSlash] {
			return nil
		}

		// Skip gitignored non-tracked files (e.g. local caches/artifacts).
		if !trackedFiles[relSlash] && ignoreMatcher.isIgnored(relSlash) {
			return nil
		}

		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > maxScanFileBytes {
			return nil
		}

		if scannedFiles >= fileCap {
			truncated = true
			return fs.SkipAll
		}

		data, err := fsutil.ReadFileInRoot(realRepo, rel, maxScanFileBytes)
		if err != nil || isBinaryData(data) {
			return nil
		}
		scannedFiles++

		displayPath := formatFindingPath(fullPath, wsRootPath, layerName, relSlash)
		lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		for idx, line := range lines {
			if len(findings) >= limit {
				truncated = true
				break
			}
			for _, rule := range secretLeakRules {
				if !rule.re.MatchString(line) {
					continue
				}
				findings = append(findings, SecretFinding{
					File:     displayPath,
					Line:     idx + 1,
					Rule:     rule.name,
					Severity: rule.severity,
					Snippet:  redactSecretSnippet(line),
				})
				break // one finding per line is sufficient
			}
		}
		return nil
	})

	return findings, truncated
}

func isBinaryData(data []byte) bool {
	sample := data
	if len(sample) > 512 {
		sample = sample[:512]
		// Avoid splitting a valid multi-byte UTF-8 rune right at byte 512.
		for trim := 0; trim < 3 && len(sample) > 0 && !utf8.Valid(sample); trim++ {
			sample = sample[:len(sample)-1]
		}
	}
	if bytes.IndexByte(sample, 0) >= 0 {
		return true
	}
	return !utf8.Valid(sample)
}

func formatFindingPath(fullPath, wsRootPath, layerName, relSlash string) string {
	if wsRootPath != "" {
		if relToRoot, err := filepath.Rel(wsRootPath, fullPath); err == nil {
			clean := filepath.ToSlash(relToRoot)
			if clean != ".." && !strings.HasPrefix(clean, "../") {
				return clean
			}
		}
	}
	if layerName != "" {
		return layerName + "/" + relSlash
	}
	return relSlash
}

func redactSecretSnippet(line string) string {
	redacted := strings.TrimSpace(line)
	for _, rule := range secretLeakRules {
		redacted = rule.re.ReplaceAllStringFunc(redacted, func(match string) string {
			if rule.isPEM {
				return "[REDACTED PRIVATE KEY]"
			}
			if rule.isDBURI {
				schemeIdx := strings.Index(match, "://")
				atIdx := strings.LastIndex(match, "@")
				if schemeIdx >= 0 && atIdx > schemeIdx+3 {
					return match[:schemeIdx+3] + "••••[REDACTED]" + match[atIdx:]
				}
				return "••••[REDACTED]"
			}
			// Preserve a leading delimiter if captured by api_secret_key's non-word prefix.
			prefix := ""
			token := match
			if rule.name == "api_secret_key" && !strings.HasPrefix(token, "sk-") && len(token) > 1 {
				prefix = token[:1]
				token = token[1:]
			}
			runes := []rune(token)
			if len(runes) <= 6 {
				return prefix + "••••[REDACTED]"
			}
			return prefix + string(runes[:4]) + "••••[REDACTED]"
		})
	}
	runes := []rune(redacted)
	if len(runes) > 96 {
		return string(runes[:93]) + "..."
	}
	return redacted
}
