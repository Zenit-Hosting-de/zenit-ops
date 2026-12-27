package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

// --- Helpers ---

func toolSuccess(text string) callToolResult {
	return callToolResult{
		Content: []toolContent{{Type: "text", Text: text}},
		IsError: false,
	}
}

func toolSuccessJSON(v any) callToolResult {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return toolError(fmt.Sprintf("JSON-Kodierung fehlgeschlagen: %v", err))
	}
	return toolSuccess(string(raw))
}

func toolError(message string) callToolResult {
	return callToolResult{
		Content: []toolContent{{Type: "text", Text: message}},
		IsError: true,
	}
}

func decodeToolArgs(raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	return json.Unmarshal(trimmed, dst)
}

func isMissingID(id json.RawMessage) bool {
	trimmed := bytes.TrimSpace(id)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

func normalizeID(id json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(id)
	if len(trimmed) == 0 {
		return json.RawMessage("null")
	}
	cp := make(json.RawMessage, len(trimmed))
	copy(cp, trimmed)
	return cp
}

func isValidTaskStatus(st string) bool {
	switch tasks.Status(st) {
	case tasks.StatusBacklog, tasks.StatusInProgress, tasks.StatusReview, tasks.StatusDone:
		return true
	default:
		return false
	}
}

func canonicalMatchVariants(rawPath string) (absClean string, resolved string) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return "", ""
	}
	expanded := expandHomePath(trimmed)
	if abs, err := filepath.Abs(expanded); err == nil {
		absClean = filepath.Clean(abs)
	} else {
		absClean = filepath.Clean(expanded)
	}
	if realPath, err := filepath.EvalSymlinks(absClean); err == nil {
		resolved = filepath.Clean(realPath)
	} else if realPath, err := resolveSymlinksAllowMissing(absClean); err == nil {
		resolved = filepath.Clean(realPath)
	} else {
		resolved = absClean
	}
	return absClean, resolved
}

func pathMatchesRoot(targetAbs, targetResolved, rootAbs, rootResolved string) (matched bool, exact bool, specificity int) {
	checkPair := func(target, root string) (bool, bool, int) {
		if target == "" || root == "" {
			return false, false, 0
		}
		if target == root {
			return true, true, len(root)
		}
		rel, err := filepath.Rel(root, target)
		if err != nil {
			return false, false, 0
		}
		if rel == "." {
			return true, true, len(root)
		}
		if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return true, false, len(root)
		}
		return false, false, 0
	}

	if ok, ex, spec := checkPair(targetResolved, rootResolved); ok {
		return ok, ex, spec
	}
	return checkPair(targetAbs, rootAbs)
}

func matchWorkspaceIDByPath(cfgStore *config.Store, rawPath string) string {
	if cfgStore == nil || strings.TrimSpace(rawPath) == "" {
		return ""
	}
	targetAbs, targetResolved := canonicalMatchVariants(rawPath)
	if targetAbs == "" {
		return ""
	}

	bestID := ""
	bestExact := false
	bestSpec := -1

	consider := func(wsID, candidateRoot string) {
		rootAbs, rootResolved := canonicalMatchVariants(candidateRoot)
		if rootAbs == "" {
			return
		}
		ok, exact, spec := pathMatchesRoot(targetAbs, targetResolved, rootAbs, rootResolved)
		if !ok {
			return
		}
		if bestID == "" || (exact && !bestExact) || (exact == bestExact && spec > bestSpec) {
			bestID = wsID
			bestExact = exact
			bestSpec = spec
		}
	}

	for _, ws := range cfgStore.ListWorkspaces() {
		wsExpanded := strings.TrimSpace(expandHomePath(ws.Path))
		if wsExpanded != "" {
			consider(ws.ID, wsExpanded)
		}
		for _, layer := range ws.Layers {
			lp := strings.TrimSpace(expandHomePath(layer.Path))
			if lp == "" {
				continue
			}
			if !filepath.IsAbs(lp) && wsExpanded != "" {
				lp = filepath.Join(wsExpanded, lp)
			}
			consider(ws.ID, lp)
		}
	}
	return bestID
}

func fallbackWorkspaceID(workspacePath string) string {
	clean := filepath.Clean(strings.TrimSpace(workspacePath))
	base := filepath.Base(clean)
	if clean == "" || clean == "." || base == "" || base == "." || base == ".." || base == string(filepath.Separator) {
		return "local-workspace"
	}
	var sb strings.Builder
	for _, r := range strings.TrimSpace(base) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('-')
		}
	}
	slug := strings.Trim(sb.String(), "-_.")
	if slug == "" {
		return "local-workspace"
	}
	return "local-" + slug
}

func isProtectedPath(p string) bool {
	return config.IsProtectedPath(p)
}

func expandHomePath(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}
