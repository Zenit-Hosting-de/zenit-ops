package envvault

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envarch"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

const (
	maxNonSecretPreviewLen = 48
	maxDefaultHintLen      = 64
	maxScanFilesPerRepo    = 600
	maxScanFileBytes       = 512 * 1024 // 512 KiB
	maxSecretFindings      = 50
	gitCommandTimeout      = 3 * time.Second
)

var (
	envKeyRegex     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	composeVarRegex = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?:(:-|-)([^}]*)|(?::\?|\?|:\+|\+)[^}]*)?\}`)
	uriCredsRegex   = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^/\s:@]*:[^/\s@]+@`)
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

type scanTarget struct {
	repoPath  string
	layerName string
	isPrimary bool
}

type parsedEnvEntry struct {
	key   string
	value string
}

type envVarAccumulator struct {
	key          string
	repoPath     string
	layerName    string
	sources      []string
	sourceSet    map[string]bool
	definedIn    []string
	definedInSet map[string]bool
	hasLocalKey  bool
	localValue   string
	localPrio    int
	fileValues   map[string]string // raw per-file local values (masked before emitting!)
	defaultHint  string
}

func newEnvVarAccumulator(key, repoPath, layerName string) *envVarAccumulator {
	return &envVarAccumulator{
		key:          key,
		repoPath:     repoPath,
		layerName:    layerName,
		sources:      []string{},
		sourceSet:    map[string]bool{},
		definedIn:    []string{},
		definedInSet: map[string]bool{},
		fileValues:   map[string]string{},
	}
}

func localEnvFilePriority(relPath string) int {
	base := filepath.Base(relPath)
	switch base {
	case ".env.local":
		return 3
	case ".env":
		return 2
	default:
		return 1
	}
}

func (a *envVarAccumulator) recordLocalValue(relPath, val string) {
	a.addDefinedIn(relPath)
	a.fileValues[relPath] = val

	prio := localEnvFilePriority(relPath)
	if !a.hasLocalKey || prio > a.localPrio || (prio == a.localPrio && a.localValue == "" && val != "") {
		a.hasLocalKey = true
		a.localPrio = prio
		a.localValue = val
	}
}

func (a *envVarAccumulator) addSource(src string) {
	if src == "" || a.sourceSet[src] {
		return
	}
	a.sourceSet[src] = true
	a.sources = append(a.sources, src)
}

func (a *envVarAccumulator) addDefinedIn(src string) {
	if src == "" || a.definedInSet[src] {
		return
	}
	a.definedInSet[src] = true
	a.definedIn = append(a.definedIn, src)
}

// ScanWorkspace inspects a workspace (and configured layers) for .env drift, MCP required env vars,
// .gitignore / Git tracking hygiene, and high-signal hardcoded secret leaks.
// Raw secret values are NEVER included in the returned VaultReport.
func ScanWorkspace(ws config.Workspace, mcpSpecs []envarch.MCPServerSpec) VaultReport {
	report := VaultReport{
		WorkspaceID:     ws.ID,
		RepoPath:        ws.Path,
		Files:           []EnvFileSummary{},
		Variables:       []EnvVarEntry{},
		SecretFindings:  []SecretFinding{},
		GitIgnoreSafe:   true,
		Recommendations: []string{},
		ClaudeProtected: true,
	}

	targets := collectScanTargets(ws)
	if len(targets) == 0 {
		report.GitIgnoreSafe = false
		report.HealthScore = computeHealthScore(0, 0, report.GitIgnoreSafe, report.SecretFindings)
		report.Recommendations = buildRecommendations(report, 0, false, false)
		return report
	}

	processOnlyCount := 0
	anyTrackedLocalEnv := false
	rootHasExample := false
	rootHasLocalEnv := false
	seenFindings := map[string]bool{}

	for _, target := range targets {
		ignoreMatcher := loadGitIgnoreMatcher(target.repoPath)
		trackedFiles := listGitTrackedEnvFiles(target.repoPath)

		discoveredFiles := discoverEnvFiles(target.repoPath, target.isPrimary)
		vars := map[string]*envVarAccumulator{}
		getOrCreate := func(key string) *envVarAccumulator {
			acc, ok := vars[key]
			if !ok {
				acc = newEnvVarAccumulator(key, target.repoPath, target.layerName)
				vars[key] = acc
			}
			return acc
		}

		hasExampleInTarget := false
		hasLocalEnvInTarget := false

		// Process example files first, then local files preserving per-file values and prioritizing .env.local > .env > other .env.*.
		for _, f := range discoveredFiles {
			fullPath := filepath.Join(target.repoPath, f.relPath)
			isExample := isExampleEnvFile(f.relPath)
			isIgnored := ignoreMatcher.isIgnored(f.relPath)
			isTracked := trackedFiles[f.relPath]

			summary := EnvFileSummary{
				RelPath:      f.relPath,
				RepoPath:     target.repoPath,
				Exists:       f.exists,
				IsExample:    isExample,
				IsGitIgnored: isIgnored,
				IsTracked:    isTracked,
			}

			if f.exists {
				entries, err := parseEnvFile(fullPath)
				if err == nil {
					summary.KeyCount = len(entries)
					if isExample {
						hasExampleInTarget = true
						for _, entry := range entries {
							acc := getOrCreate(entry.key)
							acc.addSource(f.relPath)
							if acc.defaultHint == "" && entry.value != "" {
								acc.defaultHint = sanitizeDefaultHint(entry.key, entry.value)
							}
						}
					} else {
						hasLocalEnvInTarget = true
						for _, entry := range entries {
							acc := getOrCreate(entry.key)
							acc.recordLocalValue(f.relPath, entry.value)
						}
					}
				}
			}

			report.Files = append(report.Files, summary)

			// Hygiene checks for non-example local env files.
			if !isExample {
				if isTracked && f.exists {
					report.GitIgnoreSafe = false
					anyTrackedLocalEnv = true
				}
				if f.exists && !isIgnored {
					report.GitIgnoreSafe = false
				}
			}
		}

		// Primary repo must always ignore .env in .gitignore even before .env is created.
		if target.isPrimary {
			rootHasExample = hasExampleInTarget
			rootHasLocalEnv = hasLocalEnvInTarget
			if !ignoreMatcher.isIgnored(".env") {
				report.GitIgnoreSafe = false
			}
		}

		// Parse docker-compose.yml / compose.yml variable references.
		for _, composeName := range composeFilenames {
			composePath := filepath.Join(target.repoPath, composeName)
			if config.IsProtectedPath(composeName) {
				continue
			}
			refs, err := parseComposeEnvRefs(composePath)
			if err != nil {
				continue
			}
			for _, ref := range refs {
				acc := getOrCreate(ref.key)
				acc.addSource(composeName)
				if acc.defaultHint == "" && ref.defaultVal != "" {
					acc.defaultHint = sanitizeDefaultHint(ref.key, ref.defaultVal)
				}
			}
		}

		// Merge MCP server required environment variables onto the primary workspace target.
		if target.isPrimary {
			for _, spec := range mcpSpecs {
				srcID := strings.TrimSpace(spec.ID)
				if srcID == "" {
					srcID = strings.TrimSpace(spec.Name)
				}
				srcLabel := "mcp"
				if srcID != "" {
					srcLabel = "mcp:" + srcID
				}
				for _, rawKey := range spec.RequiredEnv {
					key := strings.TrimSpace(rawKey)
					if !envKeyRegex.MatchString(key) {
						continue
					}
					acc := getOrCreate(key)
					acc.addSource(srcLabel)
				}
			}
		}

		// Finalize EnvVarEntry statuses for this target.
		for _, acc := range vars {
			procVal, hasProc := os.LookupEnv(acc.key)
			if hasProc && procVal != "" {
				acc.addDefinedIn("process")
			}

			isRequired := len(acc.sources) > 0
			var status string
			var effectiveVal string

			if isRequired {
				switch {
				case acc.hasLocalKey && acc.localValue != "":
					status = "present"
					effectiveVal = acc.localValue
					report.PresentCount++
				case acc.hasLocalKey && acc.localValue == "":
					status = "empty"
					report.EmptyCount++
				case hasProc && procVal != "":
					status = "process_only"
					effectiveVal = procVal
					processOnlyCount++
				default:
					status = "missing"
					report.MissingCount++
				}
			} else {
				// Defined only in local .env* (not listed in .env.example / compose / MCP).
				switch {
				case hasExampleInTarget && acc.localValue != "":
					status = "extra"
					effectiveVal = acc.localValue
				case hasExampleInTarget && acc.localValue == "":
					status = "empty"
					report.EmptyCount++
				case acc.localValue != "":
					status = "present"
					effectiveVal = acc.localValue
					report.PresentCount++
				default:
					status = "empty"
					report.EmptyCount++
				}
			}

			isSecret := IsLikelySecretKey(acc.key) || isLikelySecretValue(effectiveVal)
			var maskedFileValues map[string]string
			if len(acc.fileValues) > 0 {
				maskedFileValues = make(map[string]string, len(acc.fileValues))
				for fname, rawVal := range acc.fileValues {
					if isLikelySecretValue(rawVal) {
						isSecret = true
					}
					maskedFileValues[fname] = MaskValue(acc.key, rawVal)
				}
			}
			entry := EnvVarEntry{
				Key:         acc.key,
				Status:      status,
				MaskedValue: MaskValue(acc.key, effectiveVal),
				FileValues:  maskedFileValues,
				IsSecret:    isSecret,
				Sources:     acc.sources,
				DefinedIn:   acc.definedIn,
				DefaultHint: acc.defaultHint,
				RepoPath:    acc.repoPath,
				LayerName:   acc.layerName,
			}
			report.Variables = append(report.Variables, entry)
		}

		// Run bounded secret leak scan for this target.
		if len(report.SecretFindings) < maxSecretFindings {
			remaining := maxSecretFindings - len(report.SecretFindings)
			findings, truncated := scanRepoForSecrets(target.repoPath, ws.Path, target.layerName, trackedFiles, ignoreMatcher, remaining)
			if truncated {
				report.ScanTruncated = true
			}
			for _, f := range findings {
				key := fmt.Sprintf("%s:%d:%s", f.File, f.Line, f.Rule)
				if seenFindings[key] {
					continue
				}
				seenFindings[key] = true
				report.SecretFindings = append(report.SecretFindings, f)
				if len(report.SecretFindings) >= maxSecretFindings {
					report.ScanTruncated = true
					break
				}
			}
		} else {
			report.ScanTruncated = true
		}
	}

	sortVariables(report.Variables)
	report.HealthScore = computeHealthScore(report.MissingCount, report.EmptyCount, report.GitIgnoreSafe, report.SecretFindings)
	report.Recommendations = buildRecommendations(report, processOnlyCount, anyTrackedLocalEnv, !rootHasExample && rootHasLocalEnv)
	return report
}

// SyncMissing non-destructively appends missing required keys (from .env.example/.env.template/.env.dist, compose, and mcpSpecs)
// into the requested local .env file while preserving all existing lines and comments.
func SyncMissing(repoPath string, mcpSpecs []envarch.MCPServerSpec, req SyncRequest) (SyncResult, error) {
	result := SyncResult{
		AddedKeys:   []string{},
		SkippedKeys: []string{},
	}

	realRepo, relTarget, absTarget, err := resolveSafeEnvTargetInRoot(repoPath, req.TargetFile)
	if err != nil {
		return result, err
	}
	result.TargetFile = relTarget

	// Collect all required keys + hints in deterministic order.
	requiredOrder := []string{}
	requiredHints := map[string]string{}
	addRequired := func(key, hint string) {
		if !envKeyRegex.MatchString(key) {
			return
		}
		if _, exists := requiredHints[key]; !exists {
			requiredOrder = append(requiredOrder, key)
			requiredHints[key] = hint
		} else if requiredHints[key] == "" && hint != "" {
			requiredHints[key] = hint
		}
	}

	for _, exName := range []string{".env.example", ".env.local.example", ".env.sample", ".env.template", ".env.dist"} {
		exPath := filepath.Join(repoPath, exName)
		entries, err := parseEnvFile(exPath)
		if err != nil {
			continue
		}
		for _, e := range entries {
			addRequired(e.key, e.value)
		}
	}

	for _, composeName := range composeFilenames {
		refs, err := parseComposeEnvRefs(filepath.Join(repoPath, composeName))
		if err != nil {
			continue
		}
		for _, ref := range refs {
			addRequired(ref.key, ref.defaultVal)
		}
	}

	for _, spec := range mcpSpecs {
		for _, rawKey := range spec.RequiredEnv {
			addRequired(strings.TrimSpace(rawKey), "")
		}
	}

	// Determine candidate keys to sync.
	candidateKeys := requiredOrder
	if len(req.Keys) > 0 {
		candidateKeys = make([]string, 0, len(req.Keys))
		seen := map[string]bool{}
		for _, rawKey := range req.Keys {
			key := strings.TrimSpace(rawKey)
			if !envKeyRegex.MatchString(key) {
				return result, fmt.Errorf("invalid environment variable key: %q", rawKey)
			}
			if !seen[key] {
				seen[key] = true
				candidateKeys = append(candidateKeys, key)
			}
		}
	}

	// Read existing target file verbatim if it exists.
	targetExisted := false
	var existingBytes []byte
	existingKeys := map[string]bool{}
	if data, err := fsutil.ReadFileInRoot(realRepo, filepath.FromSlash(relTarget), 0); err == nil {
		targetExisted = true
		existingBytes = data
		for _, e := range parseEnvBytes(data) {
			existingKeys[e.key] = true
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return result, fmt.Errorf("read target env file: %w", err)
	}

	// Filter into added vs skipped keys.
	var linesToAppend []string
	for _, key := range candidateKeys {
		if existingKeys[key] {
			result.SkippedKeys = append(result.SkippedKeys, key)
			continue
		}
		hint := requiredHints[key]
		val := ""
		if !IsLikelySecretKey(key) && isSafeDefaultValue(hint) {
			val = formatEnvValue(hint)
		}
		linesToAppend = append(linesToAppend, fmt.Sprintf("%s=%s", key, val))
		result.AddedKeys = append(result.AddedKeys, key)
	}

	// Ensure .gitignore protects .env & .env.local when requested or when creating a new .env* file.
	if req.EnsureGitIgnore || !targetExisted {
		updated, err := ensureGitIgnoreEntries(repoPath, relTarget)
		if err != nil {
			return result, err
		}
		result.GitIgnoreUpdated = updated
	}

	if len(linesToAppend) > 0 {
		var buf bytes.Buffer
		buf.Write(existingBytes)
		if len(existingBytes) > 0 {
			if !bytes.HasSuffix(existingBytes, []byte("\n")) {
				buf.WriteByte('\n')
			}
			buf.WriteByte('\n')
		}
		buf.WriteString("# Added by Zenit Ops EnvVault\n")
		for _, line := range linesToAppend {
			buf.WriteString(line)
			buf.WriteByte('\n')
		}
		if err := writeFileStrict0600(absTarget, buf.Bytes()); err != nil {
			return result, fmt.Errorf("write target env file: %w", err)
		}
		result.Message = fmt.Sprintf("%d fehlende Variable(n) sicher zu %s hinzugefügt.", len(result.AddedKeys), relTarget)
	} else {
		result.Message = fmt.Sprintf("Alle benötigten Variablen sind bereits in %s vorhanden.", relTarget)
	}

	return result, nil
}

// SetVariable validates and writes or updates a single KEY=VALUE entry in a local .env* file
// with strict 0600 permissions, refusing to write secrets into Git-tracked files and ensuring
// .gitignore protects local .env files.
func SetVariable(repoPath string, req SetVarRequest) error {
	key := strings.TrimSpace(req.Key)
	if !envKeyRegex.MatchString(key) {
		return fmt.Errorf("invalid environment variable key %q: must match ^[A-Za-z_][A-Za-z0-9_]*$", req.Key)
	}
	if strings.ContainsRune(req.Value, 0) {
		return errors.New("environment variable value must not contain NUL bytes")
	}

	realRepo, relTarget, absTarget, err := resolveSafeEnvTargetInRoot(repoPath, req.TargetFile)
	if err != nil {
		return err
	}

	// Security guard: refuse to write secrets into a file that is already tracked by Git!
	if isGitTrackedFile(repoPath, relTarget) {
		return fmt.Errorf("refusing to write secrets to Git-tracked file %q; untrack it first with: git rm --cached %s", relTarget, relTarget)
	}

	// Ensure .gitignore protects .env (and custom target if applicable) before writing secrets.
	if _, err := ensureGitIgnoreEntries(repoPath, relTarget); err != nil {
		return err
	}

	formattedVal := formatEnvValue(req.Value)

	var existingBytes []byte
	if data, err := fsutil.ReadFileInRoot(realRepo, filepath.FromSlash(relTarget), 0); err == nil {
		existingBytes = data
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read target env file: %w", err)
	}

	updatedBytes := upsertEnvLine(existingBytes, key, formattedVal)
	if err := writeFileStrict0600(absTarget, updatedBytes); err != nil {
		return fmt.Errorf("write target env file: %w", err)
	}
	return nil
}

// DeleteVariable removes a single KEY entry (including multiline quoted definitions) from a local .env* file
// while preserving comments, formatting, and strict 0600 permissions.
func DeleteVariable(repoPath, fileName, key string) error {
	key = strings.TrimSpace(key)
	if !envKeyRegex.MatchString(key) {
		return fmt.Errorf("invalid environment variable key %q: must match ^[A-Za-z_][A-Za-z0-9_]*$", key)
	}

	realRepo, relTarget, absTarget, err := resolveSafeEnvTargetInRoot(repoPath, fileName)
	if err != nil {
		return err
	}

	existingBytes, err := fsutil.ReadFileInRoot(realRepo, filepath.FromSlash(relTarget), 0)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("env file %q does not exist", relTarget)
		}
		return fmt.Errorf("read target env file: %w", err)
	}

	updatedBytes, removed := deleteEnvLine(existingBytes, key)
	if !removed {
		return fmt.Errorf("variable %q not found in %s", key, relTarget)
	}
	if err := writeFileStrict0600(absTarget, updatedBytes); err != nil {
		return fmt.Errorf("write target env file: %w", err)
	}
	return nil
}

// SyncToExample appends keys defined in local .env / .env.local (and other local .env* files) that are
// missing from .env.example using empty values only — real secret or local values are NEVER written to .env.example.
func SyncToExample(repoPath string) (SyncResult, error) {
	result := SyncResult{
		TargetFile:  ".env.example",
		AddedKeys:   []string{},
		SkippedKeys: []string{},
	}

	if strings.TrimSpace(repoPath) == "" {
		return result, errors.New("repoPath is required")
	}
	if config.IsProtectedPath(repoPath) {
		return result, config.ErrProtectedPath
	}

	absRepo, err := filepath.Abs(repoPath)
	if err != nil {
		return result, fmt.Errorf("resolve repo path: %w", err)
	}
	info, err := os.Stat(absRepo)
	if err != nil || !info.IsDir() {
		return result, fmt.Errorf("repository directory does not exist: %s", repoPath)
	}
	realRepo, err := filepath.EvalSymlinks(absRepo)
	if err != nil {
		return result, fmt.Errorf("resolve repo symlinks: %w", err)
	}

	examplePath := filepath.Join(realRepo, ".env.example")
	if linfo, err := os.Lstat(examplePath); err == nil {
		if linfo.IsDir() {
			return result, errors.New(".env.example is a directory")
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			realEx, err := filepath.EvalSymlinks(examplePath)
			if err != nil || !isPathWithinDir(realRepo, realEx) || config.IsProtectedPath(realEx) {
				return result, errors.New("refusing to modify .env.example symlink outside repository")
			}
		}
	}

	// Collect keys from local .env* files in deterministic order (.env, .env.local, then sorted profiles).
	discovered := discoverEnvFiles(realRepo, true)
	localOrder := []string{}
	localSeen := map[string]bool{}
	for _, f := range discovered {
		if !f.exists || isExampleEnvFile(f.relPath) {
			continue
		}
		entries, err := parseEnvFile(filepath.Join(realRepo, f.relPath))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !envKeyRegex.MatchString(e.key) || localSeen[e.key] {
				continue
			}
			localSeen[e.key] = true
			localOrder = append(localOrder, e.key)
		}
	}

	var existingBytes []byte
	existingKeys := map[string]bool{}
	if data, err := os.ReadFile(examplePath); err == nil {
		existingBytes = data
		for _, e := range parseEnvBytes(data) {
			existingKeys[e.key] = true
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return result, fmt.Errorf("read .env.example: %w", err)
	}

	var linesToAppend []string
	for _, key := range localOrder {
		if existingKeys[key] {
			result.SkippedKeys = append(result.SkippedKeys, key)
			continue
		}
		// Never write real values into .env.example — always write empty placeholder entry.
		linesToAppend = append(linesToAppend, key+"=")
		result.AddedKeys = append(result.AddedKeys, key)
	}

	if len(linesToAppend) > 0 {
		var buf bytes.Buffer
		buf.Write(existingBytes)
		if len(existingBytes) > 0 {
			if !bytes.HasSuffix(existingBytes, []byte("\n")) {
				buf.WriteByte('\n')
			}
			buf.WriteByte('\n')
		}
		buf.WriteString("# Added by Zenit Ops EnvVault\n")
		for _, line := range linesToAppend {
			buf.WriteString(line)
			buf.WriteByte('\n')
		}
		if err := writeFileModeAtomic(examplePath, buf.Bytes(), 0o644); err != nil {
			return result, fmt.Errorf("write .env.example: %w", err)
		}
		result.Message = fmt.Sprintf("%d fehlende Schlüssel sicher (ohne Werte) in .env.example ergänzt.", len(result.AddedKeys))
	} else {
		result.Message = "Alle lokalen Variablen sind bereits in .env.example dokumentiert."
	}

	return result, nil
}

// --- Security & path validation helpers ---

func resolveSafeEnvTarget(repoPath, targetFile string) (string, string, error) {
	_, relTarget, absTarget, err := resolveSafeEnvTargetInRoot(repoPath, targetFile)
	return relTarget, absTarget, err
}

func resolveSafeEnvTargetInRoot(repoPath, targetFile string) (string, string, string, error) {
	if strings.TrimSpace(repoPath) == "" {
		return "", "", "", errors.New("repoPath is required")
	}
	if config.IsProtectedPath(repoPath) {
		return "", "", "", config.ErrProtectedPath
	}

	absRepo, err := filepath.Abs(repoPath)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve repo path: %w", err)
	}
	info, err := os.Stat(absRepo)
	if err != nil || !info.IsDir() {
		return "", "", "", fmt.Errorf("repository directory does not exist: %s", repoPath)
	}
	realRepo, err := filepath.EvalSymlinks(absRepo)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve repo symlinks: %w", err)
	}
	realRepo = filepath.Clean(realRepo)

	rawTarget := strings.TrimSpace(targetFile)
	if rawTarget == "" {
		rawTarget = ".env"
	}
	if filepath.IsAbs(rawTarget) {
		return "", "", "", fmt.Errorf("targetFile must be a relative path inside repository: %q", targetFile)
	}

	// Normalize separators and check traversal before joining.
	slashTarget := filepath.ToSlash(rawTarget)
	for _, seg := range strings.Split(slashTarget, "/") {
		if seg == ".." {
			return "", "", "", fmt.Errorf("path traversal rejected in targetFile: %q", targetFile)
		}
	}

	cleanRel := filepath.Clean(rawTarget)
	if cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", "", "", fmt.Errorf("path traversal rejected in targetFile: %q", targetFile)
	}
	parentRel := filepath.ToSlash(filepath.Dir(cleanRel))
	if parentRel != "." && (config.IsProtectedPath(parentRel) || config.IsProtectedPath(parentRel+"/")) {
		return "", "", "", config.ErrProtectedPath
	}

	base := filepath.Base(cleanRel)
	if !isLocalEnvFilename(base) {
		return "", "", "", fmt.Errorf("refusing to write non-local or example file %q: target must be a local .env* file (never .env.example)", cleanRel)
	}

	absTarget := filepath.Clean(filepath.Join(realRepo, cleanRel))
	if !strings.HasPrefix(absTarget, realRepo+string(filepath.Separator)) {
		return "", "", "", fmt.Errorf("targetFile escapes repository root: %q", targetFile)
	}
	relCheck, err := filepath.Rel(realRepo, absTarget)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", "", "", fmt.Errorf("targetFile escapes repository root: %q", targetFile)
	}

	root, err := os.OpenRoot(realRepo)
	if err != nil {
		return "", "", "", fmt.Errorf("open repository root: %w", err)
	}
	defer root.Close()

	// Verify parent directory exists inside repo and does not symlink outside.
	parentDirRel := filepath.Dir(cleanRel)
	parentDir := filepath.Dir(absTarget)
	parentInfo, err := root.Stat(parentDirRel)
	if err != nil || !parentInfo.IsDir() {
		return "", "", "", fmt.Errorf("target parent directory does not exist: %s", filepath.Dir(cleanRel))
	}
	realParent, err := filepath.EvalSymlinks(parentDir)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve parent directory symlinks: %w", err)
	}
	if !isPathWithinDir(realRepo, realParent) {
		return "", "", "", fmt.Errorf("targetFile parent escapes repository via symlink: %q", targetFile)
	}
	if config.IsProtectedPath(realParent) || config.IsProtectedPath(filepath.ToSlash(realParent)+"/") {
		return "", "", "", config.ErrProtectedPath
	}

	// If target itself already exists, verify it is not a directory and does not symlink outside repo.
	if linfo, err := root.Lstat(cleanRel); err == nil {
		if linfo.IsDir() {
			return "", "", "", fmt.Errorf("targetFile is a directory: %q", cleanRel)
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			realTarget, err := filepath.EvalSymlinks(absTarget)
			if err != nil || !isPathWithinDir(realRepo, realTarget) || config.IsProtectedPath(filepath.ToSlash(filepath.Dir(realTarget))+"/") || !isLocalEnvFilename(filepath.Base(realTarget)) {
				return "", "", "", fmt.Errorf("targetFile symlink escapes repository or targets protected path: %q", targetFile)
			}
		}
	}

	return realRepo, filepath.ToSlash(cleanRel), absTarget, nil
}

func isPathWithinDir(baseDir, candidate string) bool {
	rel, err := filepath.Rel(baseDir, candidate)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func isEnvFilename(name string) bool {
	base := filepath.Base(name)
	return base == ".env" || strings.HasPrefix(base, ".env.")
}

func isExampleEnvFile(name string) bool {
	lower := strings.ToLower(filepath.Base(name))
	if !isEnvFilename(lower) {
		return false
	}
	return strings.HasSuffix(lower, ".example") ||
		strings.HasSuffix(lower, ".sample") ||
		strings.HasSuffix(lower, ".template") ||
		strings.HasSuffix(lower, ".dist")
}

func isLocalEnvFilename(name string) bool {
	return isEnvFilename(name) && !isExampleEnvFile(name)
}

func writeFileStrict0600(targetPath string, data []byte) error {
	return writeFileModeAtomic(targetPath, data, 0o600)
}

func writeFileModeAtomic(targetPath string, data []byte, mode os.FileMode) error {
	return fsutil.WriteFileAtomic(targetPath, data, mode)
}

// --- Workspace discovery & parsing helpers ---

func collectScanTargets(ws config.Workspace) []scanTarget {
	var targets []scanTarget
	seen := map[string]bool{}

	addTarget := func(rawPath, layerName string, isPrimary bool) {
		p := strings.TrimSpace(rawPath)
		if p == "" || config.IsProtectedPath(p) {
			return
		}
		if !filepath.IsAbs(p) && ws.Path != "" {
			p = filepath.Join(ws.Path, p)
		}
		absPath, err := filepath.Abs(p)
		if err != nil {
			return
		}
		info, err := os.Stat(absPath)
		if err != nil || !info.IsDir() {
			return
		}
		key := filepath.Clean(absPath)
		if realPath, err := filepath.EvalSymlinks(absPath); err == nil {
			key = filepath.Clean(realPath)
		}
		if seen[key] {
			return
		}
		seen[key] = true
		targets = append(targets, scanTarget{
			repoPath:  absPath,
			layerName: layerName,
			isPrimary: isPrimary,
		})
	}

	addTarget(ws.Path, "", true)
	for _, layer := range ws.Layers {
		name := strings.TrimSpace(layer.Name)
		if name == "" {
			name = strings.TrimSpace(layer.ID)
		}
		addTarget(layer.Path, name, false)
	}
	return targets
}

type discoveredEnvFile struct {
	relPath string
	exists  bool
}

func discoverEnvFiles(repoPath string, isPrimary bool) []discoveredEnvFile {
	// Ordered so example files come first, then .env, then .env.local, then any other .env.* files.
	canonicalExample := []string{".env.example", ".env.local.example", ".env.sample", ".env.template", ".env.dist"}
	canonicalLocal := []string{".env", ".env.local"}

	existingSet := map[string]bool{}
	var extraExamples []string
	var extraLocals []string

	if entries, err := os.ReadDir(repoPath); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if !isEnvFilename(name) {
				continue
			}
			existingSet[name] = true
			if !containsString(canonicalExample, name) && !containsString(canonicalLocal, name) {
				if isExampleEnvFile(name) {
					extraExamples = append(extraExamples, name)
				} else {
					extraLocals = append(extraLocals, name)
				}
			}
		}
	}
	sort.Strings(extraExamples)
	sort.Strings(extraLocals)

	var result []discoveredEnvFile
	addIfRelevant := func(name string, alwaysForPrimary bool) {
		exists := existingSet[name]
		if exists || (isPrimary && alwaysForPrimary) {
			result = append(result, discoveredEnvFile{relPath: name, exists: exists})
		}
	}

	addIfRelevant(".env.example", true)
	addIfRelevant(".env.local.example", false)
	addIfRelevant(".env.sample", false)
	addIfRelevant(".env.template", false)
	addIfRelevant(".env.dist", false)
	for _, name := range extraExamples {
		result = append(result, discoveredEnvFile{relPath: name, exists: true})
	}
	addIfRelevant(".env", true)
	addIfRelevant(".env.local", false)
	for _, name := range extraLocals {
		result = append(result, discoveredEnvFile{relPath: name, exists: true})
	}

	return result
}

func containsString(slice []string, target string) bool {
	for _, s := range slice {
		if s == target {
			return true
		}
	}
	return false
}

func parseEnvFile(path string) ([]parsedEnvEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseEnvBytes(data), nil
}

type envLineRecord struct {
	key       string
	value     string
	prefix    string
	startLine int
	endLine   int
}

func parseEnvRecords(lines []string) []envLineRecord {
	var records []envLineRecord
	for i := 0; i < len(lines); i++ {
		rawLine := lines[i]
		trimmed := strings.TrimLeft(rawLine, " \t")
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		leadingWS := rawLine[:len(rawLine)-len(trimmed)]
		exportPrefix := ""
		rest := trimmed
		if strings.HasPrefix(rest, "export ") {
			exportPrefix = "export "
			rest = strings.TrimLeft(strings.TrimPrefix(rest, "export "), " \t")
		}
		eqIdx := strings.IndexByte(rest, '=')
		if eqIdx <= 0 {
			continue
		}
		key := strings.TrimSpace(rest[:eqIdx])
		if !envKeyRegex.MatchString(key) {
			continue
		}

		startLine := i
		endLine := i
		valRaw := strings.TrimLeft(rest[eqIdx+1:], " \t")
		var val string

		if len(valRaw) > 0 && (valRaw[0] == '"' || valRaw[0] == '\'') {
			quote := valRaw[0]
			var rawBuf strings.Builder
			rawBuf.WriteString(valRaw)
			for !hasClosingEnvQuote(rawBuf.String(), quote) && i+1 < len(lines) {
				i++
				endLine = i
				rawBuf.WriteByte('\n')
				rawBuf.WriteString(lines[i])
			}
			val = unquoteEnvValue(rawBuf.String())
		} else {
			val = unquoteEnvValue(strings.TrimSpace(valRaw))
		}

		records = append(records, envLineRecord{
			key:       key,
			value:     val,
			prefix:    leadingWS + exportPrefix,
			startLine: startLine,
			endLine:   endLine,
		})
	}
	return records
}

func hasClosingEnvQuote(raw string, quote byte) bool {
	if len(raw) < 2 || raw[0] != quote {
		return false
	}
	escaped := false
	for i := 1; i < len(raw); i++ {
		ch := raw[i]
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
			return true
		}
	}
	return false
}

func parseEnvBytes(data []byte) []parsedEnvEntry {
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	records := parseEnvRecords(lines)
	entries := make([]parsedEnvEntry, 0, len(records))
	for _, r := range records {
		entries = append(entries, parsedEnvEntry{key: r.key, value: r.value})
	}
	return entries
}

func unquoteEnvValue(raw string) string {
	if raw == "" {
		return ""
	}
	if raw[0] == '"' {
		var sb strings.Builder
		escaped := false
		for i := 1; i < len(raw); i++ {
			ch := raw[i]
			if escaped {
				switch ch {
				case 'n':
					sb.WriteByte('\n')
				case 'r':
					sb.WriteByte('\r')
				case 't':
					sb.WriteByte('\t')
				case '"', '\\':
					sb.WriteByte(ch)
				default:
					sb.WriteByte('\\')
					sb.WriteByte(ch)
				}
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				return sb.String()
			}
			sb.WriteByte(ch)
		}
		return sb.String()
	}
	if raw[0] == '\'' {
		if end := strings.IndexByte(raw[1:], '\''); end >= 0 {
			return raw[1 : 1+end]
		}
		return raw[1:]
	}

	// Unquoted value: strip inline comment preceded by whitespace.
	for i := 0; i < len(raw); i++ {
		if raw[i] == '#' && i > 0 && (raw[i-1] == ' ' || raw[i-1] == '\t') {
			return strings.TrimSpace(raw[:i])
		}
	}
	return strings.TrimSpace(raw)
}

func formatEnvValue(val string) string {
	if val == "" {
		return ""
	}
	needsQuote := strings.TrimSpace(val) != val ||
		strings.ContainsAny(val, " \t\r\n#\"'$`\\")
	if !needsQuote {
		return val
	}
	var sb strings.Builder
	sb.WriteByte('"')
	for i := 0; i < len(val); i++ {
		switch val[i] {
		case '\\':
			sb.WriteString(`\\`)
		case '"':
			sb.WriteString(`\"`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		default:
			sb.WriteByte(val[i])
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

func upsertEnvLine(existing []byte, key, formattedVal string) []byte {
	if len(existing) == 0 {
		return []byte(fmt.Sprintf("%s=%s\n", key, formattedVal))
	}

	content := strings.ReplaceAll(string(existing), "\r\n", "\n")
	if strings.HasSuffix(content, "\n") {
		content = strings.TrimSuffix(content, "\n")
	}
	lines := strings.Split(content, "\n")
	records := parseEnvRecords(lines)

	var matched *envLineRecord
	for i := range records {
		if records[i].key == key {
			matched = &records[i]
		}
	}

	if matched != nil {
		newLine := fmt.Sprintf("%s%s=%s", matched.prefix, key, formattedVal)
		updated := make([]string, 0, len(lines)-(matched.endLine-matched.startLine))
		updated = append(updated, lines[:matched.startLine]...)
		updated = append(updated, newLine)
		updated = append(updated, lines[matched.endLine+1:]...)
		lines = updated
	} else {
		lines = append(lines, fmt.Sprintf("%s=%s", key, formattedVal))
	}

	return []byte(strings.Join(lines, "\n") + "\n")
}

func deleteEnvLine(existing []byte, key string) ([]byte, bool) {
	if len(existing) == 0 {
		return existing, false
	}

	content := strings.ReplaceAll(string(existing), "\r\n", "\n")
	if strings.HasSuffix(content, "\n") {
		content = strings.TrimSuffix(content, "\n")
	}
	lines := strings.Split(content, "\n")
	records := parseEnvRecords(lines)

	removeLine := make([]bool, len(lines))
	removed := false
	for _, r := range records {
		if r.key == key {
			removed = true
			for ln := r.startLine; ln <= r.endLine && ln < len(lines); ln++ {
				removeLine[ln] = true
			}
		}
	}
	if !removed {
		return existing, false
	}

	kept := make([]string, 0, len(lines))
	for i, line := range lines {
		if !removeLine[i] {
			kept = append(kept, line)
		}
	}
	if len(kept) == 0 {
		return []byte(""), true
	}
	return []byte(strings.Join(kept, "\n") + "\n"), true
}

type composeEnvRef struct {
	key        string
	defaultVal string
}

func parseComposeEnvRefs(filePath string) ([]composeEnvRef, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	var refs []composeEnvRef
	seen := map[string]int{}

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		// Skip matches preceded by '$' (compose escaped literal '$${VAR}').
		matches := composeVarRegex.FindAllStringSubmatchIndex(rawLine, -1)
		for _, m := range matches {
			start := m[0]
			if start > 0 && rawLine[start-1] == '$' {
				continue
			}
			key := rawLine[m[2]:m[3]]
			if !envKeyRegex.MatchString(key) {
				continue
			}
			defVal := ""
			if m[6] >= 0 && m[7] >= 0 {
				defVal = strings.TrimSpace(rawLine[m[6]:m[7]])
			}
			if idx, ok := seen[key]; ok {
				if refs[idx].defaultVal == "" && defVal != "" {
					refs[idx].defaultVal = defVal
				}
				continue
			}
			seen[key] = len(refs)
			refs = append(refs, composeEnvRef{key: key, defaultVal: defVal})
		}
	}
	return refs, nil
}

func sanitizeDefaultHint(key, val string) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return ""
	}
	if isLikelySecretValue(val) {
		return MaskValue(key, val)
	}
	runes := []rune(val)
	if len(runes) > maxDefaultHintLen {
		return string(runes[:maxDefaultHintLen-3]) + "..."
	}
	return val
}

func isSafeDefaultValue(val string) bool {
	v := strings.TrimSpace(val)
	if v == "" || isLikelySecretValue(v) {
		return false
	}
	lower := strings.ToLower(v)
	placeholders := []string{"changeme", "change-me", "replace-me", "replace_me", "your_", "your-", "<", "todo", "xxx"}
	for _, p := range placeholders {
		if strings.Contains(lower, p) {
			return false
		}
	}
	return true
}

// --- .gitignore & Git tracking helpers ---

type gitIgnoreRule struct {
	pattern  string
	negated  bool
	anchored bool
}

type gitIgnoreMatcher struct {
	rules []gitIgnoreRule
}

func loadGitIgnoreMatcher(repoPath string) gitIgnoreMatcher {
	data, err := os.ReadFile(filepath.Join(repoPath, ".gitignore"))
	if err != nil {
		return gitIgnoreMatcher{}
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	var rules []gitIgnoreRule
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		negated := false
		if strings.HasPrefix(line, "!") {
			negated = true
			line = strings.TrimPrefix(line, "!")
		}
		if line == "" {
			continue
		}
		anchored := strings.HasPrefix(line, "/") || strings.Contains(strings.TrimSuffix(line, "/"), "/")
		line = strings.TrimPrefix(line, "/")
		line = strings.TrimSuffix(line, "/")
		if line == "" {
			continue
		}
		rules = append(rules, gitIgnoreRule{
			pattern:  line,
			negated:  negated,
			anchored: anchored,
		})
	}
	return gitIgnoreMatcher{rules: rules}
}

func (m gitIgnoreMatcher) isIgnored(relPath string) bool {
	clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(relPath)), "./")
	base := path.Base(clean)
	ignored := false
	for _, r := range m.rules {
		matched := false
		if r.anchored {
			matched, _ = path.Match(r.pattern, clean)
		} else {
			matched, _ = path.Match(r.pattern, base)
			if !matched && clean != base {
				matched, _ = path.Match(r.pattern, clean)
			}
		}
		if matched {
			ignored = !r.negated
		}
	}
	return ignored
}

func ensureGitIgnoreEntries(repoPath, targetRel string) (bool, error) {
	if config.IsProtectedPath(repoPath) {
		return false, config.ErrProtectedPath
	}
	gitIgnorePath := filepath.Join(repoPath, ".gitignore")
	if linfo, err := os.Lstat(gitIgnorePath); err == nil && linfo.Mode()&os.ModeSymlink != 0 {
		absRepo, _ := filepath.Abs(repoPath)
		realRepo, _ := filepath.EvalSymlinks(absRepo)
		realGI, err := filepath.EvalSymlinks(gitIgnorePath)
		if err != nil || !isPathWithinDir(realRepo, realGI) || config.IsProtectedPath(realGI) {
			return false, errors.New("refusing to modify .gitignore symlink outside repository")
		}
	}

	matcher := loadGitIgnoreMatcher(repoPath)
	desired := []string{".env", ".env.local"}
	cleanTarget := filepath.ToSlash(filepath.Clean(targetRel))
	if cleanTarget != "" && cleanTarget != ".env" && cleanTarget != ".env.local" && isLocalEnvFilename(cleanTarget) {
		desired = append(desired, cleanTarget)
	}

	var missing []string
	for _, entry := range desired {
		if !matcher.isIgnored(entry) {
			missing = append(missing, entry)
		}
	}
	if len(missing) == 0 {
		return false, nil
	}

	var existing []byte
	if data, err := os.ReadFile(gitIgnorePath); err == nil {
		existing = data
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("read .gitignore: %w", err)
	}

	var buf bytes.Buffer
	buf.Write(existing)
	if len(existing) > 0 {
		if !bytes.HasSuffix(existing, []byte("\n")) {
			buf.WriteByte('\n')
		}
		buf.WriteByte('\n')
	}
	buf.WriteString("# Zenit Ops EnvVault - protect local env files\n")
	for _, entry := range missing {
		buf.WriteString(entry)
		buf.WriteByte('\n')
	}

	if err := os.WriteFile(gitIgnorePath, buf.Bytes(), 0o644); err != nil {
		return false, fmt.Errorf("write .gitignore: %w", err)
	}
	return true, nil
}

func listGitTrackedEnvFiles(repoPath string) map[string]bool {
	tracked := map[string]bool{}
	if _, err := os.Stat(filepath.Join(repoPath, ".git")); err != nil {
		return tracked
	}

	ctx, cancel := context.WithTimeout(context.Background(), gitCommandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "-C", repoPath, "ls-files", "-z")
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return tracked
	}
	for _, raw := range bytes.Split(out, []byte{0}) {
		if len(raw) == 0 {
			continue
		}
		rel := filepath.ToSlash(string(raw))
		tracked[rel] = true
	}
	return tracked
}

// isGitTrackedFile checks whether relPath is tracked in Git index via `git ls-files --error-unmatch`.
func isGitTrackedFile(repoPath, relPath string) bool {
	relPath = strings.TrimSpace(filepath.ToSlash(relPath))
	if repoPath == "" || relPath == "" {
		return false
	}

	ctx, cancel := context.WithTimeout(context.Background(), gitCommandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "-C", repoPath, "ls-files", "--error-unmatch", "--", relPath)
	return cmd.Run() == nil
}

// --- Secret leak scanner ---

var scanFileLimit = maxScanFilesPerRepo

func scanRepoForSecrets(repoPath, wsRootPath, layerName string, trackedFiles map[string]bool, ignoreMatcher gitIgnoreMatcher, limit int) ([]SecretFinding, bool) {
	if limit <= 0 {
		return nil, true
	}
	var findings []SecretFinding
	scannedFiles := 0
	truncated := false
	fileCap := scanFileLimit
	if fileCap <= 0 {
		fileCap = maxScanFilesPerRepo
	}

	_ = filepath.WalkDir(repoPath, func(fullPath string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if len(findings) >= limit {
			truncated = true
			return fs.SkipAll
		}

		rel, relErr := filepath.Rel(repoPath, fullPath)
		if relErr != nil || rel == "." {
			return nil
		}
		relSlash := filepath.ToSlash(rel)

		// Strictly skip protected system/secret paths.
		if config.IsProtectedPath(relSlash) || config.IsProtectedPath(d.Name()) {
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

		data, err := os.ReadFile(fullPath)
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

// --- Scoring, sorting & German recommendations ---

func computeHealthScore(missingCount, emptyCount int, gitIgnoreSafe bool, findings []SecretFinding) int {
	score := 100

	missingPenalty := missingCount * 10
	if missingPenalty > 40 {
		missingPenalty = 40
	}
	score -= missingPenalty

	emptyPenalty := emptyCount * 5
	if emptyPenalty > 20 {
		emptyPenalty = 20
	}
	score -= emptyPenalty

	if !gitIgnoreSafe {
		score -= 25
	}

	for _, f := range findings {
		if f.Severity == "high" {
			score -= 30
		} else if f.Severity == "medium" {
			score -= 10
		}
	}

	if score < 0 {
		return 0
	}
	if score > 100 {
		return 100
	}
	return score
}

func statusSortOrder(status string) int {
	switch status {
	case "missing":
		return 0
	case "empty":
		return 1
	case "process_only":
		return 2
	case "present":
		return 3
	case "extra":
		return 4
	default:
		return 5
	}
}

func sortVariables(vars []EnvVarEntry) {
	sort.Slice(vars, func(i, j int) bool {
		si, sj := statusSortOrder(vars[i].Status), statusSortOrder(vars[j].Status)
		if si != sj {
			return si < sj
		}
		if vars[i].LayerName != vars[j].LayerName {
			return vars[i].LayerName < vars[j].LayerName
		}
		return vars[i].Key < vars[j].Key
	})
}

func buildRecommendations(report VaultReport, processOnlyCount int, anyTrackedLocalEnv bool, suggestExample bool) []string {
	recs := []string{}

	if len(report.SecretFindings) > 0 {
		recs = append(recs, fmt.Sprintf(
			"Kritisch: %d potenzielle(r) Secret-Fund(e) in Repository-Dateien erkannt – betroffene Schlüssel rotieren und in lokale .env-Dateien auslagern.",
			len(report.SecretFindings),
		))
	}

	if !report.GitIgnoreSafe {
		if anyTrackedLocalEnv {
			recs = append(recs, "Achtung: Mindestens eine lokale .env-Datei wird von Git verfolgt – mit 'git rm --cached .env' aus dem Index entfernen und in .gitignore schützen.")
		} else {
			recs = append(recs, "Sicherheit: '.env' und '.env.local' in .gitignore eintragen, damit lokale Secrets niemals versehentlich committed werden.")
		}
	}

	if report.MissingCount > 0 {
		recs = append(recs, fmt.Sprintf(
			"%d fehlende Umgebungsvariable(n) erkannt – mit EnvVault Sync sicher in die lokale .env übernehmen.",
			report.MissingCount,
		))
	}

	if report.EmptyCount > 0 {
		recs = append(recs, fmt.Sprintf(
			"%d Umgebungsvariable(n) in der lokalen .env sind noch leer – Werte im EnvVault oder lokal ergänzen.",
			report.EmptyCount,
		))
	}

	if processOnlyCount > 0 {
		recs = append(recs, fmt.Sprintf(
			"%d Variable(n) sind nur im Prozess-Environment gesetzt – für reproduzierbare lokale Starts optional in .env hinterlegen.",
			processOnlyCount,
		))
	}

	if suggestExample {
		recs = append(recs, "Tipp: Eine .env.example (ohne echte Secrets) anlegen, damit Teammitglieder und Agenten alle benötigten Variablen kennen.")
	}

	if len(recs) == 0 {
		recs = append(recs, "EnvVault ist gesund: Alle erkannten Variablen sind konfiguriert, .gitignore schützt lokale .env-Dateien und es wurden keine geleakten Secrets gefunden.")
	}

	return recs
}
