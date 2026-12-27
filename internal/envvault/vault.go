package envvault

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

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
				entries, err := parseEnvFile(target.repoPath, f.relPath)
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
			if config.IsProtectedPath(composeName) {
				continue
			}
			refs, err := parseComposeEnvRefs(target.repoPath, composeName)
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

	realRepo, relTarget, _, err := resolveSafeEnvTargetInRoot(repoPath, req.TargetFile)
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
		entries, err := parseEnvFile(realRepo, exName)
		if err != nil {
			continue
		}
		for _, e := range entries {
			addRequired(e.key, e.value)
		}
	}

	for _, composeName := range composeFilenames {
		refs, err := parseComposeEnvRefs(realRepo, composeName)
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
		updated, err := ensureGitIgnoreEntries(realRepo, relTarget)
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
		if err := writeFileStrict0600InRoot(realRepo, relTarget, buf.Bytes()); err != nil {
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

	realRepo, relTarget, _, err := resolveSafeEnvTargetInRoot(repoPath, req.TargetFile)
	if err != nil {
		return err
	}

	// Security guard: refuse to write secrets into a file that is already tracked by Git!
	if isGitTrackedFile(realRepo, relTarget) {
		return fmt.Errorf("refusing to write secrets to Git-tracked file %q; untrack it first with: git rm --cached %s", relTarget, relTarget)
	}

	// Ensure .gitignore protects .env (and custom target if applicable) before writing secrets.
	if _, err := ensureGitIgnoreEntries(realRepo, relTarget); err != nil {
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
	if err := writeFileStrict0600InRoot(realRepo, relTarget, updatedBytes); err != nil {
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

	realRepo, relTarget, _, err := resolveSafeEnvTargetInRoot(repoPath, fileName)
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
	if err := writeFileStrict0600InRoot(realRepo, relTarget, updatedBytes); err != nil {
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
	realRepo = filepath.Clean(realRepo)
	if config.IsProtectedPath(absRepo) || config.IsProtectedPath(realRepo) {
		return result, config.ErrProtectedPath
	}

	root, err := os.OpenRoot(realRepo)
	if err != nil {
		return result, fmt.Errorf("open repository root: %w", err)
	}
	defer root.Close()

	if linfo, err := root.Lstat(".env.example"); err == nil {
		if linfo.IsDir() {
			return result, errors.New(".env.example is a directory")
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			if err := verifySafeTargetSymlinkInRoot(root, realRepo, ".env.example", ".env.example", isExampleEnvFile); err != nil {
				return result, errors.New("refusing to modify .env.example symlink outside repository")
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return result, fmt.Errorf("stat .env.example: %w", err)
	}

	// Collect keys from local .env* files in deterministic order (.env, .env.local, then sorted profiles).
	discovered := discoverEnvFiles(realRepo, true)
	localOrder := []string{}
	localSeen := map[string]bool{}
	for _, f := range discovered {
		if !f.exists || isExampleEnvFile(f.relPath) {
			continue
		}
		entries, err := parseEnvFile(realRepo, f.relPath)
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
	if data, err := fsutil.ReadFileInRoot(realRepo, ".env.example", 0); err == nil {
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
		if err := writeFileModeAtomicInRoot(realRepo, ".env.example", buf.Bytes(), 0o644, isExampleEnvFile); err != nil {
			return result, fmt.Errorf("write .env.example: %w", err)
		}
		result.Message = fmt.Sprintf("%d fehlende Schlüssel sicher (ohne Werte) in .env.example ergänzt.", len(result.AddedKeys))
	} else {
		result.Message = "Alle lokalen Variablen sind bereits in .env.example dokumentiert."
	}

	return result, nil
}
