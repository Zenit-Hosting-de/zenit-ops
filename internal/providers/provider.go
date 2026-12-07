package providers

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/procgroup"
)

// ModelOption describes an available model preset or live-discovered model for a provider.
type ModelOption struct {
	ID             string `json:"id"`
	Label          string `json:"label"`
	Tier           string `json:"tier,omitempty"` // "planner", "fast", "deep", "orchestrator", "standard"
	Description    string `json:"description,omitempty"`
	SupportsEffort bool   `json:"supportsEffort,omitempty"`
	Discovered     bool   `json:"discovered,omitempty"`
}

// ProviderStatus reports auto-discovery metadata for a CLI provider.
type ProviderStatus struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Binary       string        `json:"binary"`
	Found        bool          `json:"found"`
	ResolvedPath string        `json:"resolvedPath,omitempty"`
	Version      string        `json:"version,omitempty"`
	Flags        []string      `json:"flags"`
	Models       []ModelOption `json:"models,omitempty"`
	HelpExcerpt  string        `json:"helpExcerpt,omitempty"`
	Error        string        `json:"error,omitempty"`
	CheckedAt    string        `json:"checkedAt"`
}

// LargePromptArgvThreshold is the prompt byte length above which adapters prefer
// delivering the prompt over stdin (when supported) to avoid Windows argv length
// limits and exposing large prompts in process command lines.
const LargePromptArgvThreshold = 6000

// maxScannerBufferSize caps individual streamed stdout/stderr lines at 8 MiB.
// Declared as a package var so unit tests can exercise ErrTooLong deterministically.
var maxScannerBufferSize = 8 * 1024 * 1024

// RunRequest describes a non-interactive agent execution request.
type RunRequest struct {
	WorkspaceID    string            `json:"workspaceId"`
	WorkspacePath  string            `json:"workspacePath"`
	Prompt         string            `json:"prompt"`
	AgentName      string            `json:"agentName"`
	Mode           string            `json:"mode"` // chat, round, verifier, release_notes, pipeline, subagent
	Model          string            `json:"model,omitempty"`
	Effort         string            `json:"effort,omitempty"` // "", "low", "medium", "high", "xhigh"
	ReadOnly       bool              `json:"readOnly,omitempty"`
	PromptViaStdin bool              `json:"promptViaStdin,omitempty"`
	SessionID      string            `json:"sessionId,omitempty"`
	AllowedTools   []string          `json:"allowedTools,omitempty"`
	ExtraArgs      []string          `json:"extraArgs,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
}

func shouldUseStdinPrompt(req RunRequest) bool {
	if req.Prompt == "" {
		return false
	}
	return req.PromptViaStdin || len(req.Prompt) > LargePromptArgvThreshold
}

// antigravityArgvLimit returns the safe argv byte limit for `agy -p <prompt>`.
// Unlike Claude Code (where `claude -p` reads stdin when no positional prompt is
// given), Antigravity CLI's `-p` consumes the next argument as the literal prompt
// string and ignores stdin. Keeping normal pipeline prompts (typically 6–40 KiB)
// on `-p` works reliably across all `agy` versions on Unix (MAX_ARG_STRLEN = 128 KiB),
// while larger prompts or explicit PromptViaStdin fall back to stdin without `-p`.
func antigravityArgvLimit() int {
	if runtime.GOOS == "windows" {
		return 16 * 1024
	}
	return 64 * 1024
}

// UsageHint carries structured token/cost metrics parsed directly from a CLI stream line.
// When IsAggregate is true, the counts represent a cumulative session total (e.g. Claude
// Code's final "result" event) rather than an individual turn delta.
type UsageHint struct {
	InputTokens      int64   `json:"inputTokens"`
	OutputTokens     int64   `json:"outputTokens"`
	CacheReadTokens  int64   `json:"cacheReadTokens"`
	CacheWriteTokens int64   `json:"cacheWriteTokens"`
	CostUSD          float64 `json:"costUsd"`
	Model            string  `json:"model,omitempty"`
	Source           string  `json:"source,omitempty"`
	IsAggregate      bool    `json:"isAggregate,omitempty"`
}

// ParsedLine is a normalized line emitted by an AgentProvider adapter.
type ParsedLine struct {
	EventType bus.EventType
	AgentName string
	Message   string
	ToolName  string
	Raw       string
	Usage     *UsageHint
	Data      map[string]any
}

// AgentProvider is the clean Go interface for any CLI coding agent.
type AgentProvider interface {
	ID() string
	Name() string
	Binary() string
	Discover(ctx context.Context) ProviderStatus
	BuildCommand(ctx context.Context, req RunRequest) (*exec.Cmd, error)
	ParseStreamLine(line string, isStderr bool) ParsedLine
	Run(ctx context.Context, req RunRequest, onLine func(ParsedLine)) error
}

// Registry manages all registered AgentProviders and caches their discovery status.
type Registry struct {
	mu        sync.RWMutex
	providers map[string]AgentProvider
	order     []string
	statuses  map[string]ProviderStatus
}

// NewRegistry builds a registry populated with all built-in adapters.
func NewRegistry(customCfg config.CustomProviderConfig) *Registry {
	r := &Registry{
		providers: make(map[string]AgentProvider),
		statuses:  make(map[string]ProviderStatus),
	}
	r.Register(NewAntigravityAdapter())
	r.Register(NewClaudeCodeAdapter())
	r.Register(NewCodexAdapter())
	r.Register(NewGeminiCLIAdapter())
	r.Register(NewCustomAdapter(customCfg))
	return r
}

// Register adds or replaces a provider adapter.
func (r *Registry) Register(p AgentProvider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.providers[p.ID()]; !exists {
		r.order = append(r.order, p.ID())
	}
	r.providers[p.ID()] = p
}

// UpdateCustom updates the custom provider adapter configuration.
func (r *Registry) UpdateCustom(cfg config.CustomProviderConfig) {
	r.Register(NewCustomAdapter(cfg))
}

// Get returns a provider by ID.
func (r *Registry) Get(id string) (AgentProvider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.providers[id]
	return p, ok
}

// DiscoverAll probes all registered providers concurrently and caches their statuses.
func (r *Registry) DiscoverAll(ctx context.Context) []ProviderStatus {
	r.mu.RLock()
	list := make([]AgentProvider, 0, len(r.order))
	for _, id := range r.order {
		list = append(list, r.providers[id])
	}
	r.mu.RUnlock()

	results := make([]ProviderStatus, len(list))
	var wg sync.WaitGroup
	for i, p := range list {
		wg.Add(1)
		go func(idx int, prov AgentProvider) {
			defer wg.Done()
			probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			results[idx] = prov.Discover(probeCtx)
		}(i, p)
	}
	wg.Wait()

	r.mu.Lock()
	for _, st := range results {
		r.statuses[st.ID] = st
	}
	r.mu.Unlock()
	return results
}

// Statuses returns the last discovered statuses in deterministic order.
func (r *Registry) Statuses() []ProviderStatus {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ProviderStatus, 0, len(r.order))
	for _, id := range r.order {
		if st, ok := r.statuses[id]; ok {
			out = append(out, st)
		} else if p, ok := r.providers[id]; ok {
			out = append(out, ProviderStatus{
				ID:     p.ID(),
				Name:   p.Name(),
				Binary: p.Binary(),
				Flags:  []string{},
				Models: curatedModelsForProvider(p.ID()),
			})
		}
	}
	return out
}

var flagRegex = regexp.MustCompile(`(?:^|[\s,\[])(--[a-zA-Z0-9][a-zA-Z0-9-]*)`)

// discoverBinary checks PATH, version, and --help flags for a CLI binary.
func discoverBinary(ctx context.Context, id, name, binary string) ProviderStatus {
	st := ProviderStatus{
		ID:        id,
		Name:      name,
		Binary:    binary,
		Flags:     []string{},
		CheckedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if strings.TrimSpace(binary) == "" {
		st.Error = "no binary configured"
		return st
	}
	resolved, err := exec.LookPath(binary)
	if err != nil {
		st.Found = false
		st.Error = "not found in PATH"
		return st
	}
	st.Found = true
	st.ResolvedPath = resolved

	// Probe --version
	if out, err := runProbeCmd(ctx, resolved, "--version"); err == nil && strings.TrimSpace(out) != "" {
		lines := strings.Split(strings.TrimSpace(out), "\n")
		st.Version = strings.TrimSpace(lines[0])
	}

	// Probe --help to extract supported flags
	if helpOut, err := runProbeCmd(ctx, resolved, "--help"); err == nil && strings.TrimSpace(helpOut) != "" {
		st.Flags = extractFlags(helpOut)
		excerpt := strings.TrimSpace(helpOut)
		if len(excerpt) > 600 {
			excerpt = excerpt[:600] + "..."
		}
		st.HelpExcerpt = excerpt
	}
	return st
}

func runProbeCmd(ctx context.Context, binary string, arg string) (string, error) {
	cmd := exec.CommandContext(ctx, binary, arg)
	cmd.Stdin = nil
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	// Some CLIs exit non-zero on --help while still printing useful output
	if buf.Len() > 0 {
		return buf.String(), nil
	}
	return "", err
}

func extractFlags(helpText string) []string {
	matches := flagRegex.FindAllStringSubmatch(helpText, -1)
	seen := make(map[string]bool)
	var flags []string
	for _, m := range matches {
		if len(m) > 1 && !seen[m[1]] {
			seen[m[1]] = true
			flags = append(flags, m[1])
		}
	}
	sort.Strings(flags)
	if len(flags) > 40 {
		flags = flags[:40]
	}
	if flags == nil {
		return []string{}
	}
	return flags
}

// runNonInteractive executes cmd with closed stdin, isolated process group,
// line-by-line streaming, and reliable process-group termination on context cancel.
func runNonInteractive(ctx context.Context, provider AgentProvider, req RunRequest, onLine func(ParsedLine)) error {
	// These values become separate argv entries; "--yolo" as a model would be parsed as a flag by the CLI.
	for _, v := range []string{req.Model, req.Effort, req.SessionID} {
		if strings.HasPrefix(strings.TrimSpace(v), "-") {
			return fmt.Errorf("ungültiger Modell-/Effort-/Session-Wert %q: darf nicht mit '-' beginnen", v)
		}
	}
	cmd, err := provider.BuildCommand(ctx, req)
	if err != nil {
		return err
	}
	if req.WorkspacePath != "" {
		cmd.Dir = req.WorkspacePath
	}

	// Enforce strictly non-interactive environment. The daemon's API token is never handed to agent CLIs,
	// which run repository code.
	var env []string
	const tokenPrefix = "ZENIT_OPS_TOKEN="
	for _, kv := range os.Environ() {
		// EqualFold: Windows env names are case-insensitive, so os.Getenv also finds "zenit_ops_token".
		if len(kv) < len(tokenPrefix) || !strings.EqualFold(kv[:len(tokenPrefix)], tokenPrefix) {
			env = append(env, kv)
		}
	}
	env = append(env,
		"CI=true",
		"TERM=dumb",
		"NONINTERACTIVE=1",
		"NO_COLOR=1",
		"ZENIT_OPS_SPOC=1",
	)
	for k, v := range req.Env {
		env = append(env, fmt.Sprintf("%s=%s", k, v))
	}
	cmd.Env = env
	// Preserve stdin if BuildCommand wired a prompt payload (e.g. large prompt via stdin);
	// otherwise close stdin immediately so no interactive [y/N] prompt can ever hang.
	if cmd.Stdin == nil {
		cmd.Stdin = strings.NewReader("")
	}
	// Windows: no separate process group; Stop kills the tree via taskkill /T.
	if runtime.GOOS != "windows" {
		procgroup.Configure(cmd)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", provider.Binary(), err)
	}

	// Kill process group reliably when context is cancelled
	doneCh := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = procgroup.Stop(cmd)
		case <-doneCh:
		}
	}()

	var onLineMu sync.Mutex
	emitLine := func(parsed ParsedLine) {
		if onLine == nil {
			return
		}
		if parsed.AgentName == "" {
			parsed.AgentName = req.AgentName
		}
		onLineMu.Lock()
		defer onLineMu.Unlock()
		onLine(parsed)
	}

	maxBuf := maxScannerBufferSize
	if maxBuf < 4096 {
		maxBuf = 4096
	}
	initBuf := 64 * 1024
	if initBuf > maxBuf {
		initBuf = maxBuf
	}

	var wg sync.WaitGroup
	streamPipe := func(r io.Reader, isStderr bool) {
		defer wg.Done()
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 0, initBuf), maxBuf)
		for scanner.Scan() {
			line := scanner.Text()
			if onLine != nil {
				parsed := provider.ParseStreamLine(line, isStderr)
				emitLine(parsed)
			}
		}
		if scanErr := scanner.Err(); scanErr != nil {
			// Emit a warning if a line exceeded the buffer limit (or an unexpected
			// read error occurred while the context was not cancelled).
			if errors.Is(scanErr, bufio.ErrTooLong) || ctx.Err() == nil {
				streamName := "stdout"
				if isStderr {
					streamName = "stderr"
				}
				msg := fmt.Sprintf("Warning: %s stream read error: %v", streamName, scanErr)
				if errors.Is(scanErr, bufio.ErrTooLong) {
					msg = fmt.Sprintf("Warning: %s output line exceeded %d-byte buffer limit (%v)", streamName, maxBuf, scanErr)
				}
				emitLine(ParsedLine{
					EventType: bus.EventStderr,
					AgentName: req.AgentName,
					Message:   msg,
					Raw:       msg,
					Data: map[string]any{
						"warning":      true,
						"stream":       streamName,
						"scannerError": scanErr.Error(),
						"tooLong":      errors.Is(scanErr, bufio.ErrTooLong),
					},
				})
			}
			// Drain remaining unread pipe bytes so the child process cannot block on a full pipe.
			_, _ = io.Copy(io.Discard, r)
		}
	}

	wg.Add(2)
	go streamPipe(stdout, false)
	go streamPipe(stderr, true)

	wg.Wait()
	waitErr := cmd.Wait()
	close(doneCh)

	if ctx.Err() != nil {
		return ctx.Err()
	}
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			return fmt.Errorf("%s exited with code %d", provider.ID(), exitErr.ExitCode())
		}
		return waitErr
	}
	return nil
}
