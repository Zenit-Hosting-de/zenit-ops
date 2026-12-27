package memory

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// --- Validation & extraction helpers ---

func validateWorkspaceID(workspaceID string) (string, error) {
	id := strings.TrimSpace(workspaceID)
	if id == "" {
		return "", errors.New("workspaceId is required")
	}
	if id == "." || id == ".." || strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return "", errors.New("invalid workspaceId")
	}
	return id, nil
}

func normalizeEntryType(t EntryType, defaultIfEmpty bool) (EntryType, error) {
	norm := EntryType(strings.ToLower(strings.TrimSpace(string(t))))
	if norm == "" && defaultIfEmpty {
		return TypeConvention, nil
	}
	if !ValidEntryType(norm) {
		return "", fmt.Errorf("invalid entry type %q (allowed: adr, convention, gotcha, api_contract, infra, snippet)", t)
	}
	return norm, nil
}

func sanitizeTags(tags []string) []string {
	if len(tags) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, raw := range tags {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, t)
	}
	return out
}

func cloneEntry(e Entry) Entry {
	cp := e
	if e.Tags != nil {
		cp.Tags = make([]string, len(e.Tags))
		copy(cp.Tags, e.Tags)
	} else {
		cp.Tags = []string{}
	}
	return cp
}

func dedupeKey(t EntryType, title string) string {
	return string(t) + "|" + normalizeFingerprint(title)
}

func normalizeFingerprint(s string) string {
	return strings.ToLower(collapseWhitespace(s))
}

func collapseWhitespace(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

func cleanMarkdownNoise(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		l := strings.TrimSpace(line)
		l = strings.TrimLeft(l, "#*-•> ")
		l = strings.TrimSpace(l)
		if l != "" {
			cleaned = append(cleaned, l)
		}
	}
	return strings.Join(cleaned, " ")
}

func splitLeadingLayerTag(s string) (string, string) {
	if strings.HasPrefix(s, "[") {
		if end := strings.Index(s, "]"); end > 1 && end <= 36 {
			tag := strings.TrimSpace(s[1:end])
			rest := strings.TrimSpace(s[end+1:])
			if tag != "" && rest != "" {
				return tag, rest
			}
		}
	}
	return "", s
}

func firstClause(s string, maxLen int) string {
	s = collapseWhitespace(s)
	if s == "" {
		return ""
	}
	for _, sep := range []string{". ", "! ", "? ", "; ", " — ", " - "} {
		if idx := strings.Index(s, sep); idx >= 12 && idx <= maxLen {
			return strings.TrimSpace(s[:idx])
		}
	}
	return strings.TrimRight(truncateRunes(s, maxLen), " ,;:-")
}

func inferEntryType(text string) EntryType {
	lower := strings.ToLower(text)
	switch {
	case containsAnyKeyword(lower, "api-contract", "api contract", "openapi", "swagger", "endpoint", "dto", "schema", "grpc", "graphql", "rest api", "payload", "breaking change"):
		return TypeAPIContract
	case containsAnyKeyword(lower, "gotcha", "workaround", "caveat", "pitfall", "fallstrick", "achtung", "race condition", "deadlock", "bug", "regression", "hotfix"):
		return TypeGotcha
	case containsAnyKeyword(lower, "kubernetes", "k8s", "docker", "helm", "terraform", "nginx", "systemd", "ssh", "deploy", "ci/cd", "github actions", "ingress", "pod", "cluster", "postgres", "redis"):
		return TypeInfra
	case containsAnyKeyword(lower, "adr", "architektur", "architecture", "entscheidung", "decision", "design choice", "migration strategy"):
		return TypeADR
	case containsAnyKeyword(lower, "snippet", "command:", "befehl:", "```"):
		return TypeSnippet
	default:
		return TypeConvention
	}
}

func containsAnyKeyword(lower string, keywords ...string) bool {
	for _, kw := range keywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	count := 0
	for idx := range s {
		if count == max {
			return s[:idx]
		}
		count++
	}
	return s
}

func newEntryID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("mem-%d", time.Now().UnixNano())
	}
	return "mem-" + hex.EncodeToString(b[:])
}
