package config

import "strings"

// CleanStringSlice trims entries and drops empty and duplicate ones; nil when nothing remains.
func CleanStringSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// SanitizeID maps id to a file-name-safe token ([A-Za-z0-9_-], other runes become '_');
// fallback is returned for a blank id.
func SanitizeID(id, fallback string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return fallback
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

// FindClosingQuote returns the index of the closing quote in s (backslash escapes count only
// inside double quotes), or -1.
func FindClosingQuote(s string, quote byte) int {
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

// UnescapeDoubleQuoted resolves \n, \r, \t, \" and \\ in a double-quoted dotenv value.
func UnescapeDoubleQuoted(s string) string {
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
