package repochats

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

func resolveTargetLayerIDsLocked(ordered []string, wsMap map[string]*Session, requested []string) ([]string, error) {
	if len(requested) > 0 {
		seen := make(map[string]bool, len(requested))
		targets := make([]string, 0, len(requested))
		for _, raw := range requested {
			lid := strings.TrimSpace(raw)
			if lid == "" || seen[lid] {
				continue
			}
			if _, ok := wsMap[lid]; !ok {
				return nil, fmt.Errorf("unbekannter Repo-Chat-Layer: %s", lid)
			}
			seen[lid] = true
			targets = append(targets, lid)
		}
		if len(targets) > 0 {
			return targets, nil
		}
	}

	// Default: all non-read-only repository layers (excluding read-only hub/orchestrator),
	// falling back to all layers if every layer is read-only or there is only one layer.
	writable := make([]string, 0, len(ordered))
	for _, lid := range ordered {
		if s := wsMap[lid]; s != nil && !s.ReadOnly {
			writable = append(writable, lid)
		}
	}
	if len(writable) > 0 {
		return writable, nil
	}
	return append([]string(nil), ordered...), nil
}

func resolveEffectiveAgentConfig(
	sess *Session,
	layerCfg config.LayerConfig,
	hasLayerCfg bool,
	wsDefaultProvider string,
	reqProvider, reqModel, reqEffort string,
) (providerID, model, effort string) {
	layerProvider := ""
	layerModel := ""
	layerEffort := ""
	if hasLayerCfg {
		layerProvider = strings.TrimSpace(layerCfg.Provider)
		layerModel = strings.TrimSpace(layerCfg.Model)
		layerEffort = strings.TrimSpace(layerCfg.Effort)
	}

	// Priority: explicit request override > active session provider > layer config > workspace default > claude-code
	providerID = firstNonEmpty(reqProvider, sess.Provider, layerProvider, wsDefaultProvider, defaultFallbackProvID)
	providerChanged := sess.Provider != "" && !strings.EqualFold(sess.Provider, providerID)

	if reqModel != "" {
		model = reqModel
	} else if !providerChanged && strings.TrimSpace(sess.Model) != "" {
		model = strings.TrimSpace(sess.Model)
	} else if layerModel != "" && (layerProvider == "" || strings.EqualFold(layerProvider, providerID)) {
		model = layerModel
	}

	if reqEffort != "" {
		effort = reqEffort
	} else if !providerChanged && strings.TrimSpace(sess.Effort) != "" {
		effort = strings.TrimSpace(sess.Effort)
	} else if layerEffort != "" {
		effort = layerEffort
	}

	return providerID, model, effort
}

func buildChatPrompt(userMessage, resumeSessionID string, priorMessages []Message) string {
	// Native CLI resume or fresh turn 1: send ONLY the clean user message with zero wrapper bloat.
	if strings.TrimSpace(resumeSessionID) != "" {
		return userMessage
	}

	completed := make([]Message, 0, len(priorMessages))
	for _, m := range priorMessages {
		if strings.TrimSpace(m.Content) == "" {
			continue
		}
		completed = append(completed, m)
	}
	if len(completed) == 0 {
		return userMessage
	}
	if len(completed) > maxRecapMessages {
		completed = completed[len(completed)-maxRecapMessages:]
	}

	var sb strings.Builder
	sb.WriteString("Bisheriger Gesprächsverlauf:\n")
	for _, m := range completed {
		label := "User"
		switch strings.ToLower(strings.TrimSpace(m.Role)) {
		case "assistant":
			label = "Assistant"
		case "system":
			label = "System"
		}
		sb.WriteString(label)
		sb.WriteString(": ")
		sb.WriteString(truncateRunes(strings.TrimSpace(m.Content), maxRecapMessageRunes))
		sb.WriteString("\n\n")
	}
	sb.WriteString("Aktuelle Nachricht:\n")
	sb.WriteString(userMessage)
	return sb.String()
}

func isReadOnlyLayer(l config.LayerConfig) bool {
	if strings.EqualFold(strings.TrimSpace(l.Access), "read-only") {
		return true
	}
	return isOrchestratorRole(l.Role)
}

func isOrchestratorRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "orchestrator", "master", "controller", "hub":
		return true
	default:
		return false
	}
}

func resolveLayerChatPath(ws config.Workspace, l config.LayerConfig) string {
	trimmed := strings.TrimSpace(l.Path)
	if isOrchestratorRole(l.Role) && (trimmed == "" || trimmed == ".") {
		if common := resolveCommonParentDir(ws); common != "" {
			return common
		}
	}
	if trimmed == "" {
		return strings.TrimSpace(ws.Path)
	}
	return config.ResolveLayerPath(ws.Path, trimmed, l.Role)
}

func resolveCommonParentDir(ws config.Workspace) string {
	var dirs []string
	for _, l := range ws.Layers {
		if isOrchestratorRole(l.Role) {
			continue
		}
		raw := strings.TrimSpace(l.Path)
		if raw == "" {
			continue
		}
		d := config.ResolveLayerPath(ws.Path, raw, l.Role)
		if d == "" {
			continue
		}
		if abs, err := filepath.Abs(d); err == nil {
			d = filepath.Clean(abs)
		}
		dirs = append(dirs, d)
	}
	if len(dirs) < 2 {
		return ""
	}
	parent := filepath.Dir(dirs[0])
	for _, d := range dirs[1:] {
		for parent != "" && parent != filepath.Dir(parent) {
			if d == parent || strings.HasPrefix(d, parent+string(filepath.Separator)) {
				break
			}
			parent = filepath.Dir(parent)
		}
	}
	parent = filepath.Clean(parent)
	if parent == "" || parent == "." || parent == string(filepath.Separator) || parent == filepath.Dir(parent) || config.IsProtectedPath(parent) {
		return ""
	}
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return ""
	}
	return parent
}

func extractSessionID(line providers.ParsedLine) string {
	if len(line.Data) == 0 {
		return ""
	}
	return extractSessionIDFromMap(line.Data)
}

func extractSessionIDFromMap(m map[string]any) string {
	if len(m) == 0 {
		return ""
	}
	for _, key := range []string{"sessionId", "session_id", "conversationId", "conversation_id", "threadId", "thread_id"} {
		if s := stringFromAny(m[key]); s != "" {
			return s
		}
	}
	for _, nestedKey := range []string{"init", "step_update", "result", "session", "data"} {
		if sub, ok := m[nestedKey].(map[string]any); ok {
			if s := extractSessionIDFromMap(sub); s != "" {
				return s
			}
		}
	}
	return ""
}

func buildToolCallFromLine(line providers.ParsedLine) ToolCall {
	name := strings.TrimSpace(line.ToolName)
	if name == "" && line.Data != nil {
		name = firstNonEmpty(
			stringFromAny(line.Data["toolName"]),
			stringFromAny(line.Data["tool_name"]),
			stringFromAny(line.Data["tool"]),
			stringFromAny(line.Data["name"]),
		)
	}
	if name == "" {
		name = "tool"
	}

	detail := ""
	if line.Data != nil {
		detail = firstNonEmpty(
			stringFromAny(line.Data["detail"]),
			stringFromAny(line.Data["command"]),
			stringFromAny(line.Data["path"]),
		)
		if detail == "" {
			if errStr := stringFromAny(line.Data["toolError"]); errStr != "" {
				detail = errStr
			}
		}
	}
	if detail == "" {
		msg := strings.TrimSpace(line.Message)
		prefix := "Tool call: " + name
		if msg != "" && msg != prefix {
			detail = strings.TrimSpace(strings.TrimPrefix(msg, "Tool call:"))
		}
	}
	detail = truncateRunes(detail, maxToolDetailRunes)

	status := ""
	if line.Data != nil {
		status = firstNonEmpty(
			stringFromAny(line.Data["status"]),
			stringFromAny(line.Data["state"]),
		)
	}
	if status == "" {
		status = "running"
	}

	return ToolCall{
		Name:      name,
		Detail:    detail,
		Status:    status,
		Timestamp: time.Now().UTC(),
	}
}

func isUnknownFlagError(runErr error, stderr string) bool {
	combined := strings.ToLower(strings.TrimSpace(stderr))
	if runErr != nil {
		if combined != "" {
			combined += "\n"
		}
		combined += strings.ToLower(runErr.Error())
	}
	if combined == "" {
		return false
	}
	for _, needle := range []string{
		"unknown flag",
		"flag provided but not defined",
		"unrecognized option",
		"unknown option",
		"unexpected argument '--output-format'",
		"invalid option: --output-format",
	} {
		if strings.Contains(combined, needle) {
			return true
		}
	}
	if strings.Contains(combined, "--output-format") &&
		(strings.Contains(combined, "unknown") || strings.Contains(combined, "unrecognized") || strings.Contains(combined, "invalid") || strings.Contains(combined, "unexpected")) {
		return true
	}
	return false
}

func isSyntheticResultSummary(line providers.ParsedLine, chunk string) bool {
	if !strings.HasPrefix(chunk, "Run completed (") {
		return false
	}
	if line.Data == nil {
		return false
	}
	rawResult := stringFromAny(line.Data["result"])
	return rawResult == ""
}

func isIgnoredStatusEnvelope(line providers.ParsedLine, chunk string) bool {
	if line.EventType != bus.EventStdout || line.Data == nil {
		return false
	}
	trimmed := strings.TrimSpace(chunk)
	if !strings.HasPrefix(trimmed, "{") || trimmed != strings.TrimSpace(line.Raw) {
		return false
	}
	t := strings.ToLower(stringFromAny(line.Data["type"]))
	switch t {
	case "init", "system", "thread.started", "turn.started", "ping", "heartbeat":
		return true
	default:
		return false
	}
}

func formatRunError(runErr error, streamErrMsg, stderr string) string {
	if strings.TrimSpace(streamErrMsg) != "" {
		return strings.TrimSpace(streamErrMsg)
	}
	trimmedStderr := strings.TrimSpace(stderr)
	if trimmedStderr != "" {
		lines := strings.Split(trimmedStderr, "\n")
		if len(lines) > 4 {
			lines = lines[len(lines)-4:]
		}
		tail := strings.TrimSpace(strings.Join(lines, "\n"))
		if tail != "" {
			return fmt.Sprintf("%v: %s", runErr, truncateRunes(tail, 500))
		}
	}
	return runErr.Error()
}

func findMessageIndex(msgs []Message, id string) int {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].ID == id {
			return i
		}
	}
	return -1
}

func writeFileAtomic(path string, data []byte) error {
	return fsutil.WriteFileAtomicWithDirNoSync(path, data, 0o700, 0o600)
}

func makeRunKey(workspaceID, layerID string) string {
	return workspaceID + ":" + layerID
}

func sanitizeID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "workspace"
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

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func stringFromAny(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func boolFromAny(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || s == "" {
		return s
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

func roundUSD(v float64) float64 {
	return math.Round(v*100000) / 100000
}
