package envvault

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

// --- Workspace discovery & parsing helpers ---

func collectScanTargets(ws config.Workspace) []scanTarget {
	var targets []scanTarget
	seen := map[string]bool{}

	addTarget := func(rawPath, layerName string, isPrimary bool) {
		p := strings.TrimSpace(rawPath)
		if p == "" {
			return
		}
		if !filepath.IsAbs(p) && ws.Path != "" {
			p = filepath.Join(ws.Path, p)
		}
		absPath, err := filepath.Abs(p)
		if err != nil {
			return
		}
		realPath, err := filepath.EvalSymlinks(absPath)
		if err != nil {
			return
		}
		realPath = filepath.Clean(realPath)
		if config.IsProtectedPath(p) || config.IsProtectedPath(absPath) || config.IsProtectedPath(realPath) {
			return
		}
		info, err := os.Stat(realPath)
		if err != nil || !info.IsDir() {
			return
		}
		if seen[realPath] {
			return
		}
		seen[realPath] = true
		targets = append(targets, scanTarget{
			repoPath:  realPath,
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
			if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
				continue
			}
			name := e.Name()
			if !isEnvFilename(name) {
				continue
			}
			// Re-check via Lstat to skip symlinks and non-regular files even if d.Type() is unknown.
			linfo, err := os.Lstat(filepath.Join(repoPath, name))
			if err != nil || !linfo.Mode().IsRegular() {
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

func parseEnvFile(rootDir, relPath string) ([]parsedEnvEntry, error) {
	data, err := fsutil.ReadFileInRoot(rootDir, filepath.FromSlash(relPath), 0)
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

func parseComposeEnvRefs(rootDir, relPath string) ([]composeEnvRef, error) {
	data, err := fsutil.ReadFileInRoot(rootDir, filepath.FromSlash(relPath), 0)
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
