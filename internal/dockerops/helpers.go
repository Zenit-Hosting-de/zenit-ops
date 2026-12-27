package dockerops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

type limitedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	origLen := len(p)
	if b.limit <= 0 {
		return origLen, nil
	}
	rem := b.limit - b.buf.Len()
	if rem <= 0 {
		b.truncated = true
		return origLen, nil
	}
	if len(p) > rem {
		_, _ = b.buf.Write(p[:rem])
		b.truncated = true
		return origLen, nil
	}
	_, _ = b.buf.Write(p)
	return origLen, nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.truncated {
		return b.buf.String()
	}
	return b.buf.String() + "\n... [output truncated at 2 MiB]"
}

func withTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

func parseDockerVersionOutput(raw string) (clientVer, serverVer string) {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if line == "" {
			continue
		}
		line = strings.Trim(line, "'\"")
		if idx := strings.IndexByte(line, '|'); idx >= 0 {
			cVer := cleanDockerField(line[:idx])
			sVer := cleanDockerField(line[idx+1:])
			return cVer, sVer
		}
	}
	return "", ""
}

func cleanDockerField(s string) string {
	s = strings.TrimSpace(s)
	if s == "<no value>" {
		return ""
	}
	return s
}

func normalizeComposeProject(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(name))
	for i := 0; i < len(name); i++ {
		ch := name[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-' {
			b.WriteByte(ch)
		}
	}
	return strings.TrimLeft(b.String(), "_-")
}

func validateContainerID(id string) error {
	if id == "" {
		return errors.New("Container-ID darf nicht leer sein.")
	}
	if len(id) > 128 {
		return errors.New("Container-ID ist zu lang.")
	}
	if strings.HasPrefix(id, "-") {
		return fmt.Errorf("Ungültige Container-ID %q: darf nicht mit '-' beginnen.", id)
	}
	if strings.HasPrefix(id, ".") {
		return fmt.Errorf("Ungültige Container-ID %q: darf nicht mit '.' beginnen.", id)
	}
	if strings.Contains(id, "..") {
		return fmt.Errorf("Ungültige Container-ID %q: darf kein '..' enthalten.", id)
	}
	for i := 0; i < len(id); i++ {
		ch := id[i]
		valid := (ch >= 'a' && ch <= 'z') ||
			(ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '-' || ch == '_' || ch == '.'
		if !valid {
			return fmt.Errorf("Ungültige Container-ID %q: nur Buchstaben, Ziffern, '-', '_' und '.' erlaubt.", id)
		}
	}
	return nil
}

func countLeadingSpaces(s string) int {
	n := 0
	for n < len(s) && s[n] == ' ' {
		n++
	}
	return n
}

func splitYAMLMappingLine(trimmed string) (key, rest string, ok bool) {
	if trimmed == "" || strings.HasPrefix(trimmed, "-") {
		return "", "", false
	}

	// Quoted key: "foo": or 'foo':
	if trimmed[0] == '"' || trimmed[0] == '\'' {
		quote := trimmed[0]
		end := -1
		for i := 1; i < len(trimmed); i++ {
			if trimmed[i] == '\\' && quote == '"' && i+1 < len(trimmed) {
				i++
				continue
			}
			if trimmed[i] == quote {
				end = i
				break
			}
		}
		if end < 0 {
			return "", "", false
		}
		after := strings.TrimLeft(trimmed[end+1:], " \t")
		if !strings.HasPrefix(after, ":") {
			return "", "", false
		}
		colonRest := after[1:]
		if colonRest != "" && colonRest[0] != ' ' && colonRest[0] != '\t' {
			return "", "", false
		}
		return strings.TrimSpace(trimmed[1:end]), strings.TrimSpace(colonRest), true
	}

	// Unquoted key: find ':' followed by EOL or whitespace.
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] == '#' {
			return "", "", false
		}
		if trimmed[i] == ':' {
			if i == len(trimmed)-1 || trimmed[i+1] == ' ' || trimmed[i+1] == '\t' {
				k := strings.TrimSpace(trimmed[:i])
				if k == "" {
					return "", "", false
				}
				return k, strings.TrimSpace(trimmed[i+1:]), true
			}
		}
	}
	return "", "", false
}

func stripYAMLInlineComment(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	inSingle := false
	inDouble := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
		} else if ch == '"' && !inSingle {
			inDouble = !inDouble
		} else if ch == '#' && !inSingle && !inDouble {
			if i == 0 || s[i-1] == ' ' || s[i-1] == '\t' {
				return strings.TrimSpace(s[:i])
			}
		}
	}
	return s
}

func parseYAMLScalarValue(rest string) string {
	val := stripYAMLInlineComment(rest)
	if len(val) >= 2 {
		if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
			val = val[1 : len(val)-1]
		}
	}
	return strings.TrimSpace(val)
}
