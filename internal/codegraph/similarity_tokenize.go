package codegraph

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

var similarityStopKeywords = map[string]bool{
	"import":    true,
	"package":   true,
	"return":    true,
	"func":      true,
	"const":     true,
	"var":       true,
	"let":       true,
	"if":        true,
	"else":      true,
	"for":       true,
	"range":     true,
	"switch":    true,
	"case":      true,
	"default":   true,
	"type":      true,
	"struct":    true,
	"interface": true,
	"export":    true,
	"from":      true,
	"class":     true,
	"public":    true,
	"private":   true,
	"protected": true,
	"readonly":  true,
	"async":     true,
	"await":     true,
	"true":      true,
	"false":     true,
	"nil":       true,
	"null":      true,
	"undefined": true,
	"string":    true,
	"int":       true,
	"bool":      true,
	"error":     true,
	"err":       true,
	"void":      true,
	"number":    true,
	"boolean":   true,
	"this":      true,
	"self":      true,
	"def":       true,
	"fn":        true,
	"pub":       true,
	"use":       true,
	"mod":       true,
}

func similarityExtractFeatures(node GraphNode, relPath string, raw []byte, interner *similarityInterner) *similarityDoc {
	lineCount, nonEmptyLines := similarityCountLines(raw)
	stripped := similarityStripCommentsForLang(raw, similarityEffectiveLang(node.Language, relPath))
	return similarityExtractFeaturesPrepped(node, relPath, lineCount, nonEmptyLines, stripped, interner)
}

func similarityExtractFeaturesPrepped(node GraphNode, relPath string, lineCount, nonEmptyLines int, stripped []byte, interner *similarityInterner) *similarityDoc {
	tfByID := make(map[uint32]int, 64)
	shingleIDs := make([]uint32, 0, 128)
	totalTokens := 0

	// Single-pass identifier scanner over comment-stripped source.
	n := len(stripped)
	i := 0
	for i < n {
		b := stripped[i]
		if similarityIsASCIIIdentStart(b) {
			start := i
			i++
			for i < n && similarityIsASCIIIdentPart(stripped[i]) {
				i++
			}
			totalTokens += similarityEmitASCIIIdent(stripped[start:i], interner, tfByID, &shingleIDs)
			continue
		}
		if b >= 0x80 {
			r, size := utf8.DecodeRune(stripped[i:])
			if unicode.IsLetter(r) {
				start := i
				i += size
				for i < n {
					if stripped[i] < 0x80 {
						if !similarityIsASCIIIdentPart(stripped[i]) {
							break
						}
						i++
					} else {
						r2, sz2 := utf8.DecodeRune(stripped[i:])
						if !unicode.IsLetter(r2) && !unicode.IsDigit(r2) {
							break
						}
						i += sz2
					}
				}
				totalTokens += similarityEmitUnicodeIdent(string(stripped[start:i]), interner, tfByID, &shingleIDs)
			} else {
				if size <= 0 {
					size = 1
				}
				i += size
			}
			continue
		}
		i++
	}

	var shingles []uint64
	if len(shingleIDs) >= similarityShingleSize {
		shingles = make([]uint64, len(shingleIDs)-similarityShingleSize+1)
		for idx := 0; idx <= len(shingleIDs)-similarityShingleSize; idx++ {
			shingles[idx] = similarityHashShingleIDs(shingleIDs[idx : idx+similarityShingleSize])
		}
		slices.Sort(shingles)
		shingles = slices.Compact(shingles)
	}

	return &similarityDoc{
		nodeID:        node.ID,
		relPath:       relPath,
		subsystem:     node.Subsystem,
		language:      node.Language,
		lineCount:     lineCount,
		nonEmptyLines: nonEmptyLines,
		totalTokens:   totalTokens,
		tfByID:        tfByID,
		shingles:      shingles,
	}
}

// similarityEmitASCIIIdent splits an ASCII identifier by camelCase/PascalCase/acronyms/snake_case
// using stack-allocated lowercase buffers and zero-allocation map interning for known tokens.
func similarityEmitASCIIIdent(ident []byte, interner *similarityInterner, tfByID map[uint32]int, shingleIDs *[]uint32) int {
	start := 0
	end := len(ident)
	for start < end && ident[start] == '_' {
		start++
	}
	for end > start && ident[end-1] == '_' {
		end--
	}
	if start >= end {
		return 0
	}
	trimmed := ident[start:end]

	partCount := 0
	emitted := 0
	var stackBuf [64]byte

	emitPart := func(seg []byte) {
		if len(seg) == 0 {
			return
		}
		partCount++
		if len(seg) < similarityMinTokenLen {
			return
		}
		var lower []byte
		if len(seg) <= len(stackBuf) {
			lower = stackBuf[:len(seg)]
		} else {
			lower = make([]byte, len(seg))
		}
		hasLetter := false
		for k, c := range seg {
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
				hasLetter = true
			} else if c >= 'a' && c <= 'z' {
				hasLetter = true
			}
			lower[k] = c
		}
		if !hasLetter || similarityStopKeywords[string(lower)] {
			return
		}
		tid := interner.internBytes(lower)
		tfByID[tid]++
		*shingleIDs = append(*shingleIDs, tid)
		emitted++
	}

	segStart := 0
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if c == '_' {
			if segStart < i {
				emitPart(trimmed[segStart:i])
			}
			segStart = i + 1
			continue
		}
		if i > segStart && similarityIsASCIIUpper(c) {
			prev := trimmed[i-1]
			if similarityIsASCIILower(prev) || similarityIsASCIIDigit(prev) {
				emitPart(trimmed[segStart:i])
				segStart = i
			} else if similarityIsASCIIUpper(prev) && i+1 < len(trimmed) && similarityIsASCIILower(trimmed[i+1]) {
				emitPart(trimmed[segStart:i])
				segStart = i
			}
		}
	}
	if segStart < len(trimmed) {
		emitPart(trimmed[segStart:])
	}

	// Emit full lowercased original identifier only when compound (partCount > 1).
	if partCount > 1 && len(trimmed) >= similarityMinTokenLen {
		var orig []byte
		if len(trimmed) <= len(stackBuf) {
			orig = stackBuf[:len(trimmed)]
		} else {
			orig = make([]byte, len(trimmed))
		}
		hasLetter := false
		for k, c := range trimmed {
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
				hasLetter = true
			} else if c >= 'a' && c <= 'z' {
				hasLetter = true
			}
			orig[k] = c
		}
		if hasLetter && !similarityStopKeywords[string(orig)] {
			tid := interner.internBytes(orig)
			tfByID[tid]++
			if emitted == 0 {
				*shingleIDs = append(*shingleIDs, tid)
				emitted++
			}
		}
	}

	return emitted
}

func similarityEmitUnicodeIdent(ident string, interner *similarityInterner, tfByID map[uint32]int, shingleIDs *[]uint32) int {
	parts := SplitCodeTokens(ident)
	emitted := 0
	for _, p := range parts {
		if len(p) < similarityMinTokenLen || similarityStopKeywords[p] || !similarityHasLetter(p) {
			continue
		}
		tid := interner.internString(p)
		tfByID[tid]++
		*shingleIDs = append(*shingleIDs, tid)
		emitted++
	}

	orig := strings.Trim(strings.ToLower(ident), "_")
	if len(orig) >= similarityMinTokenLen && !similarityStopKeywords[orig] && similarityHasLetter(orig) {
		if len(parts) != 1 || parts[0] != orig {
			tid := interner.internString(orig)
			tfByID[tid]++
			if emitted == 0 {
				*shingleIDs = append(*shingleIDs, tid)
				emitted++
			}
		}
	}
	return emitted
}

func similarityEffectiveLang(nodeLang, relPath string) string {
	lang := strings.ToLower(strings.TrimSpace(nodeLang))
	if lang != "" {
		return lang
	}
	switch strings.ToLower(filepath.Ext(relPath)) {
	case ".py":
		return "python"
	case ".sh", ".bash", ".zsh":
		return "shell"
	case ".yaml", ".yml":
		return "yaml"
	case ".toml":
		return "toml"
	case ".ts", ".tsx":
		return "typescript"
	case ".js", ".jsx", ".mjs", ".cjs":
		return "javascript"
	case ".rs":
		return "rust"
	case ".go":
		return "go"
	case ".c", ".h", ".cc", ".cpp", ".hpp":
		return "c"
	default:
		return ""
	}
}

func similarityUsesHashComments(lang string) bool {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "python", "py", "shell", "sh", "bash", "zsh", "yaml", "yml", "toml":
		return true
	default:
		return false
	}
}

// similarityStripComments strips // and /* ... */ comments while respecting string literals.
// For language-aware '#' comment handling (Python/Shell/YAML/TOML only), use similarityStripCommentsForLang.
func similarityStripComments(raw []byte) []byte {
	return similarityStripCommentsForLang(raw, "")
}

// similarityStripCommentsForLang strips language-appropriate comments while respecting string literals
// so JS/TS private fields (`this.#field`), Rust attributes (`#[derive]`), and C/C++ preprocessor
// directives (`#include`) are never truncated as comments.
func similarityStripCommentsForLang(raw []byte, lang string) []byte {
	allowHash := similarityUsesHashComments(lang)
	allowSlash := !allowHash

	out := make([]byte, 0, len(raw))
	n := len(raw)
	i := 0

	const (
		stateCode = iota
		stateDoubleQuote
		stateSingleQuote
		stateBacktick
		stateLineComment
		stateBlockComment
	)
	state := stateCode

	for i < n {
		c := raw[i]
		switch state {
		case stateCode:
			if allowSlash && c == '/' && i+1 < n && raw[i+1] == '/' {
				out = append(out, ' ')
				state = stateLineComment
				i += 2
				continue
			}
			if allowSlash && c == '/' && i+1 < n && raw[i+1] == '*' {
				out = append(out, ' ')
				state = stateBlockComment
				i += 2
				continue
			}
			if allowHash && c == '#' {
				out = append(out, ' ')
				state = stateLineComment
				i++
				continue
			}
			if c == '"' {
				out = append(out, ' ')
				state = stateDoubleQuote
				i++
				continue
			}
			if c == '\'' {
				out = append(out, ' ')
				state = stateSingleQuote
				i++
				continue
			}
			if c == '`' {
				out = append(out, ' ')
				state = stateBacktick
				i++
				continue
			}
			out = append(out, c)
			i++

		case stateDoubleQuote:
			if c == '\\' && i+1 < n {
				out = append(out, ' ')
				i += 2
				continue
			}
			if c == '"' || c == '\n' {
				out = append(out, ' ')
				state = stateCode
				i++
				continue
			}
			out = append(out, c)
			i++

		case stateSingleQuote:
			if c == '\\' && i+1 < n {
				out = append(out, ' ')
				i += 2
				continue
			}
			if c == '\'' || c == '\n' {
				out = append(out, ' ')
				state = stateCode
				i++
				continue
			}
			out = append(out, c)
			i++

		case stateBacktick:
			if c == '`' {
				out = append(out, ' ')
				state = stateCode
				i++
				continue
			}
			out = append(out, c)
			i++

		case stateLineComment:
			if c == '\n' {
				out = append(out, '\n')
				state = stateCode
			}
			i++

		case stateBlockComment:
			if c == '*' && i+1 < n && raw[i+1] == '/' {
				out = append(out, ' ')
				state = stateCode
				i += 2
				continue
			}
			if c == '\n' {
				out = append(out, '\n')
			}
			i++
		}
	}

	return out
}

// similarityHashShingleIDs computes a 64-bit FNV-1a hash over 5 consecutive interned token IDs.
func similarityHashShingleIDs(ids []uint32) uint64 {
	h := similarityFNVOffset64
	for _, id := range ids {
		h ^= uint64(byte(id))
		h *= similarityFNVPrime64
		h ^= uint64(byte(id >> 8))
		h *= similarityFNVPrime64
		h ^= uint64(byte(id >> 16))
		h *= similarityFNVPrime64
		h ^= uint64(byte(id >> 24))
		h *= similarityFNVPrime64
	}
	return h
}

func similarityIsASCIIIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func similarityIsASCIIIdentPart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func similarityIsASCIIUpper(b byte) bool { return b >= 'A' && b <= 'Z' }
func similarityIsASCIILower(b byte) bool { return b >= 'a' && b <= 'z' }
func similarityIsASCIIDigit(b byte) bool { return b >= '0' && b <= '9' }

func similarityHasLetter(s string) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') {
			return true
		}
		if b >= 0x80 {
			for _, r := range s {
				if unicode.IsLetter(r) {
					return true
				}
			}
			return false
		}
	}
	return false
}
