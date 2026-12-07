package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

const (
	defaultProbeTimeout = 8 * time.Second
	proberClientName    = "zenit-ops-prober"
	proberClientVersion = "1.2.0"
	maxStderrCapture    = 4096
)

// ProbeTarget defines an MCP stdio server target to probe with a live JSON-RPC 2.0 handshake.
type ProbeTarget struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env,omitempty"`
	WorkDir string            `json:"workDir,omitempty"`
	// Source is the workspace config file the target came from; empty for the built-in native server.
	Source string `json:"source,omitempty"`
}

// ProbePlanEntry describes a process the prober would spawn from a workspace MCP config.
// Env values are never exposed, only their keys.
type ProbePlanEntry struct {
	ID      string   `json:"id"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	EnvKeys []string `json:"envKeys"`
	Source  string   `json:"source"`
}

// ProbeResult captures the outcome of probing an MCP server via initialize + tools/list.
type ProbeResult struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Command         string   `json:"command"`
	Args            []string `json:"args"`
	OK              bool     `json:"ok"`
	LatencyMs       int64    `json:"latencyMs"`
	ServerName      string   `json:"serverName,omitempty"`
	ServerVersion   string   `json:"serverVersion,omitempty"`
	ProtocolVersion string   `json:"protocolVersion,omitempty"`
	ToolCount       int      `json:"toolCount"`
	Tools           []string `json:"tools"`
	Error           string   `json:"error,omitempty"`
}

// ToolCallResult captures the structured output and timing of a direct local MCP tool call.
type ToolCallResult struct {
	Tool       string `json:"tool"`
	OK         bool   `json:"ok"`
	DurationMs int64  `json:"durationMs"`
	Output     any    `json:"output"`
	Error      string `json:"error,omitempty"`
}

// ProbeStdioServer spawns an MCP stdio server (or uses an in-process pipe when probing
// the current `go test` binary for zenit-ops), performs a real JSON-RPC 2.0 handshake
// (initialize -> notifications/initialized -> tools/list), and cleanly terminates the process.
func ProbeStdioServer(ctx context.Context, target ProbeTarget) ProbeResult {
	res := ProbeResult{
		ID:      strings.TrimSpace(target.ID),
		Name:    strings.TrimSpace(target.Name),
		Command: strings.TrimSpace(target.Command),
		Args:    nonNilStrings(target.Args),
		Tools:   []string{},
	}
	if res.Name == "" {
		res.Name = res.ID
	}

	start := time.Now()
	if res.Command == "" {
		res.Error = "Kein Startbefehl (command) für MCP-Server konfiguriert."
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}

	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		probeCtx, cancel = context.WithTimeout(ctx, defaultProbeTimeout)
		defer cancel()
	}

	// Fast in-process real JSON-RPC 2.0 handshake when running inside `go test`
	// against the native zenit-ops binary path (*.test).
	if shouldUseInProcessSelfProbe(res.ID, res.Command, res.Args) {
		probeZenitInProcess(probeCtx, target, &res)
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}

	cmd := exec.CommandContext(probeCtx, res.Command, target.Args...)
	if workDir := strings.TrimSpace(target.WorkDir); workDir != "" {
		cmd.Dir = workDir
	}
	if len(target.Env) > 0 {
		cmd.Env = mergeProcessEnv(os.Environ(), target.Env)
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		res.Error = fmt.Sprintf("Stdin-Pipe konnte nicht erstellt werden: %v", err)
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		res.Error = fmt.Sprintf("Stdout-Pipe konnte nicht erstellt werden: %v", err)
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	stderrCap := gitops.NewLimitedBuffer(maxStderrCapture)
	cmd.Stderr = stderrCap

	if err := cmd.Start(); err != nil {
		res.Error = sanitizeProbeError(fmt.Sprintf("MCP-Server konnte nicht gestartet werden: %v", err), target.Env)
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	cleanupProcess := func() {
		_ = stdin.Close()
		select {
		case <-waitDone:
			return
		case <-time.After(200 * time.Millisecond):
		}
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		select {
		case <-waitDone:
		case <-time.After(1 * time.Second):
		}
	}

	probeErr := runJSONRPCProbe(probeCtx, stdin, stdout, &res)
	cleanupProcess()

	res.LatencyMs = time.Since(start).Milliseconds()
	if probeErr != nil {
		errMsg := probeErr.Error()
		if stderrSnippet := strings.TrimSpace(stderrCap.String()); stderrSnippet != "" {
			if len(stderrSnippet) > 240 {
				stderrSnippet = stderrSnippet[:240] + "..."
			}
			errMsg = fmt.Sprintf("%s (stderr: %s)", errMsg, stderrSnippet)
		}
		res.OK = false
		res.Error = sanitizeProbeError(errMsg, target.Env)
	}
	if res.Tools == nil {
		res.Tools = []string{}
	}
	return res
}

// ProbeWorkspaceConfigs reads `.agent/mcp.json` (falling back gracefully to legacy
// `.agents/mcp.json` if present) in workspacePath (always ensuring the native `zenit-ops`
// server is included as fallback), applies optional filterIDs, and probes all matching MCP
// servers concurrently while preserving deterministic order.
// Commands from the workspace config are repository-controlled, so unless confirmed is true
// nothing is spawned when any such command matches: the second return value then lists
// what would be executed and results is nil.
func ProbeWorkspaceConfigs(ctx context.Context, workspacePath, binaryPath string, filterIDs []string, confirmed bool) ([]ProbeResult, []ProbePlanEntry) {
	wsPath := strings.TrimSpace(workspacePath)
	if wsPath != "" {
		expanded := config.ExpandHomePath(wsPath)
		if abs, err := filepath.Abs(expanded); err == nil {
			wsPath = filepath.Clean(abs)
		} else {
			wsPath = filepath.Clean(expanded)
		}
	}

	binPath := strings.TrimSpace(binaryPath)
	if binPath == "" {
		binPath = resolveMCPBinaryPath()
	}

	targets, nonStdioResults := loadWorkspaceProbeTargets(wsPath, binPath)

	filterSet := make(map[string]bool, len(filterIDs))
	for _, raw := range filterIDs {
		id := strings.ToLower(strings.TrimSpace(raw))
		if id != "" {
			filterSet[id] = true
		}
	}
	matchesFilter := func(id string) bool {
		if len(filterSet) == 0 {
			return true
		}
		return filterSet[strings.ToLower(strings.TrimSpace(id))]
	}

	filteredTargets := make([]ProbeTarget, 0, len(targets))
	for _, t := range targets {
		if matchesFilter(t.ID) {
			filteredTargets = append(filteredTargets, t)
		}
	}

	filteredNonStdio := make([]ProbeResult, 0, len(nonStdioResults))
	for _, r := range nonStdioResults {
		if matchesFilter(r.ID) {
			filteredNonStdio = append(filteredNonStdio, r)
		}
	}

	if !confirmed {
		var plan []ProbePlanEntry
		for _, t := range filteredTargets {
			if t.Source == "" {
				continue
			}
			envKeys := make([]string, 0, len(t.Env))
			for k := range t.Env {
				envKeys = append(envKeys, k)
			}
			sort.Strings(envKeys)
			plan = append(plan, ProbePlanEntry{ID: t.ID, Command: t.Command, Args: nonNilStrings(t.Args), EnvKeys: envKeys, Source: t.Source})
		}
		if len(plan) > 0 {
			return nil, plan
		}
	}

	total := len(filteredTargets) + len(filteredNonStdio)
	if total == 0 {
		return []ProbeResult{}, nil
	}

	results := make([]ProbeResult, len(filteredTargets))
	var wg sync.WaitGroup
	for i, target := range filteredTargets {
		wg.Add(1)
		go func(idx int, tgt ProbeTarget) {
			defer wg.Done()
			results[idx] = ProbeStdioServer(ctx, tgt)
		}(i, target)
	}
	wg.Wait()

	results = append(results, filteredNonStdio...)
	return results, nil
}

// CallLocalTool instantiates a local native MCP Server with opts and directly dispatches
// toolName with JSON-encoded args, returning parsed JSON output when valid JSON.
func CallLocalTool(ctx context.Context, opts Options, toolName string, args map[string]any) ToolCallResult {
	name := strings.TrimSpace(toolName)
	res := ToolCallResult{
		Tool: name,
	}
	start := time.Now()

	if name == "" {
		res.Error = "Tool-Name ist erforderlich."
		res.DurationMs = time.Since(start).Milliseconds()
		return res
	}
	if ctx == nil {
		ctx = context.Background()
	}

	srv, err := NewServer(opts)
	if err != nil {
		res.Error = err.Error()
		res.DurationMs = time.Since(start).Milliseconds()
		return res
	}
	defer func() {
		_ = srv.Close()
	}()

	var rawArgs json.RawMessage
	if len(args) == 0 {
		rawArgs = json.RawMessage("{}")
	} else {
		encoded, encErr := json.Marshal(args)
		if encErr != nil {
			res.Error = fmt.Sprintf("Argumente konnten nicht als JSON kodiert werden: %v", encErr)
			res.DurationMs = time.Since(start).Milliseconds()
			return res
		}
		rawArgs = encoded
	}

	callRes := srv.dispatchTool(ctx, name, rawArgs)
	res.DurationMs = time.Since(start).Milliseconds()

	var textParts []string
	for _, c := range callRes.Content {
		if c.Text != "" {
			textParts = append(textParts, c.Text)
		}
	}
	combined := strings.Join(textParts, "\n")

	if callRes.IsError {
		res.OK = false
		if strings.TrimSpace(combined) != "" {
			res.Error = combined
		} else {
			res.Error = fmt.Sprintf("Tool %s meldete einen Fehler.", name)
		}
		return res
	}

	res.OK = true
	trimmed := strings.TrimSpace(combined)
	if trimmed != "" && (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) {
		var parsed any
		if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
			res.Output = parsed
			return res
		}
	}
	res.Output = combined
	return res
}

// --- Internal probe helpers ---

func isGoTestBinary(command string) bool {
	base := filepath.Base(strings.TrimSpace(command))
	return strings.HasSuffix(base, ".test") || strings.HasSuffix(base, ".test.exe")
}

func shouldUseInProcessSelfProbe(id, command string, args []string) bool {
	if !isGoTestBinary(command) {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(id), serverName) {
		return true
	}
	return len(args) > 0 && strings.TrimSpace(args[0]) == "mcp"
}

func probeZenitInProcess(ctx context.Context, target ProbeTarget, res *ProbeResult) {
	wsPath := extractWorkspaceArg(target.Args)
	if wsPath == "" {
		wsPath = strings.TrimSpace(target.WorkDir)
	}
	wsID := extractFlagArg(target.Args, "--workspace-id")

	srv, err := NewServer(Options{
		WorkspacePath: wsPath,
		WorkspaceID:   wsID,
		Version:       "dev",
	})
	if err != nil {
		res.OK = false
		res.Error = fmt.Sprintf("In-Process MCP-Server konnte nicht initialisiert werden: %v", err)
		return
	}
	defer func() {
		_ = srv.Close()
	}()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.ServeStdio(ctx, inR, outW)
		_ = outW.Close()
	}()

	probeErr := runJSONRPCProbe(ctx, inW, outR, res)
	_ = inW.Close()
	_ = outR.Close()

	select {
	case <-serveDone:
	case <-time.After(1 * time.Second):
	}

	if probeErr != nil {
		res.OK = false
		res.Error = probeErr.Error()
	}
	if res.Tools == nil {
		res.Tools = []string{}
	}
}

func extractWorkspaceArg(args []string) string {
	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		if (arg == "--workspace" || arg == "-w") && i+1 < len(args) {
			return strings.TrimSpace(args[i+1])
		}
		if strings.HasPrefix(arg, "--workspace=") {
			return strings.TrimSpace(strings.TrimPrefix(arg, "--workspace="))
		}
	}
	return ""
}

func extractFlagArg(args []string, flagName string) string {
	prefix := flagName + "="
	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		if arg == flagName && i+1 < len(args) {
			return strings.TrimSpace(args[i+1])
		}
		if strings.HasPrefix(arg, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(arg, prefix))
		}
	}
	return ""
}

func runJSONRPCProbe(ctx context.Context, w io.Writer, r io.Reader, res *ProbeResult) error {
	type readLine struct {
		line string
		err  error
		eof  bool
	}

	lines := make(chan readLine, 8)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 0, 64*1024), maxScanToken)
		for scanner.Scan() {
			select {
			case lines <- readLine{line: scanner.Text()}:
			case <-ctx.Done():
				return
			}
		}
		if err := scanner.Err(); err != nil {
			select {
			case lines <- readLine{err: err}:
			case <-ctx.Done():
			}
			return
		}
		select {
		case lines <- readLine{eof: true}:
		case <-ctx.Done():
		}
	}()

	writeMsg := func(payload any) error {
		raw, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("JSON-RPC Anfrage kodieren: %w", err)
		}
		raw = append(raw, '\n')
		if _, err := w.Write(raw); err != nil {
			return fmt.Errorf("JSON-RPC Anfrage senden: %w", err)
		}
		return nil
	}

	readResponse := func(expectedID int) (json.RawMessage, error) {
		for {
			select {
			case <-ctx.Done():
				if errors.Is(ctx.Err(), context.DeadlineExceeded) {
					return nil, errors.New("Zeitüberschreitung beim Warten auf MCP-Server-Antwort")
				}
				return nil, fmt.Errorf("Probe abgebrochen: %w", ctx.Err())
			case item, ok := <-lines:
				if !ok || item.eof {
					return nil, errors.New("MCP-Server hat Verbindung vorzeitig beendet (EOF)")
				}
				if item.err != nil {
					return nil, fmt.Errorf("Lesen der MCP-Server-Antwort fehlgeschlagen: %w", item.err)
				}
				trimmed := strings.TrimSpace(item.line)
				if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
					// Ignore empty lines or non-JSON startup banner lines on stdout.
					continue
				}

				var env struct {
					JSONRPC string          `json:"jsonrpc"`
					ID      json.RawMessage `json:"id"`
					Result  json.RawMessage `json:"result"`
					Error   *rpcError       `json:"error"`
				}
				if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
					continue
				}
				if !matchesNumericRPCID(env.ID, expectedID) {
					// Skip notifications or unrelated messages.
					continue
				}
				if env.Error != nil {
					return nil, fmt.Errorf("JSON-RPC Fehler (%d): %s", env.Error.Code, env.Error.Message)
				}
				return env.Result, nil
			}
		}
	}

	// 1. initialize (id: 1)
	if err := writeMsg(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities":    map[string]any{},
			"clientInfo": map[string]any{
				"name":    proberClientName,
				"version": proberClientVersion,
			},
		},
	}); err != nil {
		return err
	}

	initRaw, err := readResponse(1)
	if err != nil {
		return fmt.Errorf("initialize fehlgeschlagen: %w", err)
	}
	var initRes struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
	}
	if err := json.Unmarshal(initRaw, &initRes); err != nil {
		return fmt.Errorf("initialize-Antwort ungültig: %w", err)
	}
	res.ProtocolVersion = strings.TrimSpace(initRes.ProtocolVersion)
	res.ServerName = strings.TrimSpace(initRes.ServerInfo.Name)
	res.ServerVersion = strings.TrimSpace(initRes.ServerInfo.Version)

	// 2. notifications/initialized (no id -> no response expected)
	if err := writeMsg(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	}); err != nil {
		return err
	}

	// 3. tools/list (id: 2)
	if err := writeMsg(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/list",
		"params":  map[string]any{},
	}); err != nil {
		return err
	}

	toolsRaw, err := readResponse(2)
	if err != nil {
		return fmt.Errorf("tools/list fehlgeschlagen: %w", err)
	}
	var listRes struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(toolsRaw, &listRes); err != nil {
		return fmt.Errorf("tools/list-Antwort ungültig: %w", err)
	}

	tools := make([]string, 0, len(listRes.Tools))
	for _, t := range listRes.Tools {
		if n := strings.TrimSpace(t.Name); n != "" {
			tools = append(tools, n)
		}
	}
	res.Tools = tools
	res.ToolCount = len(tools)
	res.OK = true
	return nil
}

func matchesNumericRPCID(raw json.RawMessage, expected int) bool {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return false
	}
	if n, err := strconv.Atoi(trimmed); err == nil {
		return n == expected
	}
	var asStr string
	if err := json.Unmarshal(raw, &asStr); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(asStr)); err == nil {
			return n == expected
		}
	}
	return false
}

func loadWorkspaceProbeTargets(wsPath, binPath string) ([]ProbeTarget, []ProbeResult) {
	targets := make([]ProbeTarget, 0, 4)
	nonStdio := make([]ProbeResult, 0)
	hasZenit := false

	if wsPath != "" && !isProtectedPath(wsPath) {
		var raw []byte
		var source string
		for _, candidate := range []string{
			filepath.Join(wsPath, ".agent", "mcp.json"),
			filepath.Join(wsPath, ".agents", "mcp.json"),
		} {
			if isProtectedPath(candidate) {
				continue
			}
			if data, err := os.ReadFile(candidate); err == nil && len(bytes.TrimSpace(data)) > 0 {
				raw = data
				source = candidate
				break
			}
		}
		if len(raw) > 0 {
			var parsed struct {
				MCPServers map[string]mcpJSONEntry `json:"mcpServers"`
				Servers    map[string]mcpJSONEntry `json:"servers"`
			}
			if jsonErr := json.Unmarshal(raw, &parsed); jsonErr == nil {
				entries := parsed.MCPServers
				if len(entries) == 0 && len(parsed.Servers) > 0 {
					entries = parsed.Servers
				}
				ids := make([]string, 0, len(entries))
				for id := range entries {
					ids = append(ids, id)
				}
				sort.Slice(ids, func(i, j int) bool {
					if ids[i] == serverName && ids[j] != serverName {
						return true
					}
					if ids[j] == serverName && ids[i] != serverName {
						return false
					}
					return ids[i] < ids[j]
				})

				for _, id := range ids {
					entry := entries[id]
					cleanID := strings.TrimSpace(id)
					if cleanID == "" {
						continue
					}
					if strings.EqualFold(cleanID, serverName) {
						hasZenit = true
					}

					cmd := strings.TrimSpace(entry.Command)
					if strings.EqualFold(cleanID, serverName) && cmd == serverName && isGoTestBinary(binPath) {
						cmd = binPath
					}
					if cmd == "" && strings.TrimSpace(entry.URL) != "" {
						nonStdio = append(nonStdio, ProbeResult{
							ID:      cleanID,
							Name:    cleanID,
							Command: strings.TrimSpace(entry.URL),
							Args:    []string{},
							OK:      false,
							Tools:   []string{},
							Error:   "HTTP/SSE-Server werden vom Stdio-Handshake-Prober nicht direkt geprüft.",
						})
						continue
					}

					targets = append(targets, ProbeTarget{
						ID:      cleanID,
						Name:    cleanID,
						Command: cmd,
						Args:    nonNilStrings(entry.Args),
						Env:     entry.Env,
						WorkDir: wsPath,
						Source:  source,
					})
				}
			}
		}
	}

	if !hasZenit {
		args := []string{"mcp"}
		if wsPath != "" {
			args = append(args, "--workspace", wsPath)
		}
		nativeTarget := ProbeTarget{
			ID:      serverName,
			Name:    "Zenit Ops (Native)",
			Command: binPath,
			Args:    args,
			WorkDir: wsPath,
		}
		targets = append([]ProbeTarget{nativeTarget}, targets...)
	}

	return targets, nonStdio
}

type mcpJSONEntry struct {
	Type    string            `json:"type,omitempty"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	URL     string            `json:"url,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

func mergeProcessEnv(base []string, extra map[string]string) []string {
	merged := make([]string, 0, len(base)+len(extra))
	overrideKeys := make(map[string]bool, len(extra))
	for k := range extra {
		overrideKeys[strings.TrimSpace(k)] = true
	}
	for _, kv := range base {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			if overrideKeys[kv[:idx]] {
				continue
			}
		}
		merged = append(merged, kv)
	}
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		cleanKey := strings.TrimSpace(k)
		if cleanKey == "" {
			continue
		}
		merged = append(merged, cleanKey+"="+extra[k])
	}
	return merged
}

func sanitizeProbeError(msg string, env map[string]string) string {
	out := msg
	for _, v := range env {
		if len(v) >= 6 {
			out = strings.ReplaceAll(out, v, "[REDACTED]")
		}
	}
	return out
}
