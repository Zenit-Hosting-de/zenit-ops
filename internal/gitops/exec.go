package gitops

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// DefaultGitTimeout is the default execution timeout for local git commands.
	DefaultGitTimeout = 20 * time.Second
	// DefaultMaxGitOutputBytes caps captured stdout and stderr per git invocation (4 MiB).
	DefaultMaxGitOutputBytes = 4 * 1024 * 1024
)

// GitConfigKV represents a single git config entry injected via GIT_CONFIG_COUNT/KEY/VALUE env vars.
type GitConfigKV struct {
	Key   string
	Value string
}

// RunOptions configures a single git subprocess execution via RunGit.
type RunOptions struct {
	Dir            string
	Timeout        time.Duration
	Env            []string      // Additional KEY=VALUE entries merged cleanly over process env
	Config         []GitConfigKV // Injected via GIT_CONFIG_COUNT/GIT_CONFIG_KEY_N/GIT_CONFIG_VALUE_N
	Stdin          io.Reader     // Defaults to an empty reader when nil
	MaxOutputBytes int           // Defaults to DefaultMaxGitOutputBytes (4 MiB)
	Mutating       bool          // Acquires per-repo write lock around execution
	RedactSecrets  []string      // Optional secrets redacted from returned stdout/stderr/errors
}

// RunResult captures bounded stdout and stderr from a git subprocess.
type RunResult struct {
	Stdout          string
	Stderr          string
	StdoutTruncated bool
	StderrTruncated bool
}

// Combined returns trimmed stdout and stderr joined by a newline when both are present.
func (r RunResult) Combined() string {
	out := strings.TrimSpace(r.Stdout)
	errOut := strings.TrimSpace(r.Stderr)
	switch {
	case out != "" && errOut != "":
		return out + "\n" + errOut
	case out != "":
		return out
	default:
		return errOut
	}
}

// LimitedBuffer is an io.Writer that stores up to limit bytes and silently discards
// overflow bytes so subprocess pipes never block or trigger OOM on huge diffs.
// It is safe for concurrent use (e.g. shared as cmd.Stdout and cmd.Stderr).
type LimitedBuffer struct {
	mu        sync.Mutex
	limit     int
	buf       bytes.Buffer
	truncated bool
}

// NewLimitedBuffer creates a LimitedBuffer capped at limit bytes (defaults to DefaultMaxGitOutputBytes).
func NewLimitedBuffer(limit int) *LimitedBuffer {
	if limit <= 0 {
		limit = DefaultMaxGitOutputBytes
	}
	return &LimitedBuffer{limit: limit}
}

// Write appends up to the remaining capacity and discards any excess without error.
func (b *LimitedBuffer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	remaining := b.limit - b.buf.Len()
	if remaining <= 0 {
		b.truncated = true
		return len(p), nil
	}
	if len(p) <= remaining {
		_, _ = b.buf.Write(p)
		return len(p), nil
	}
	_, _ = b.buf.Write(p[:remaining])
	b.truncated = true
	return len(p), nil
}

// String returns the captured content as a string.
func (b *LimitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// Bytes returns the captured bytes.
func (b *LimitedBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Bytes()
}

// Len returns the number of captured bytes.
func (b *LimitedBuffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Len()
}

// Truncated reports whether output exceeded the buffer limit.
func (b *LimitedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

// TailBuffer is a concurrency-safe io.Writer that keeps only the trailing limit bytes,
// so a runaway process cannot grow memory while its latest output stays available.
type TailBuffer struct {
	mu        sync.Mutex
	limit     int
	buf       []byte
	truncated bool
}

// NewTailBuffer creates a TailBuffer keeping the last limit bytes (defaults to DefaultMaxGitOutputBytes).
func NewTailBuffer(limit int) *TailBuffer {
	if limit <= 0 {
		limit = DefaultMaxGitOutputBytes
	}
	return &TailBuffer{limit: limit}
}

// Write appends p, dropping the oldest bytes beyond the limit; it never fails.
func (b *TailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	n := len(p)
	if n >= b.limit {
		b.buf = append(b.buf[:0], p[n-b.limit:]...)
		b.truncated = true
		return n, nil
	}
	if len(b.buf)+n > b.limit {
		overflow := len(b.buf) + n - b.limit
		copy(b.buf, b.buf[overflow:])
		b.buf = b.buf[:len(b.buf)-overflow]
		b.truncated = true
	}
	b.buf = append(b.buf, p...)
	return n, nil
}

// String returns the retained tail; after truncation it may start inside a UTF-8 rune.
func (b *TailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

// Truncated reports whether older output was dropped.
func (b *TailBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

// --- Central UTF-8-safe truncation helpers ---

// TruncateUTF8 truncates s to at most maxBytes bytes without splitting any multi-byte UTF-8 rune.
func TruncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	for cut > 0 && !utf8.ValidString(s[:cut]) {
		cut--
	}
	return s[:cut]
}

// TruncateUTF8WithSuffix truncates s to at most maxBytes bytes (including suffix when suffix fits)
// on a valid UTF-8 rune boundary. If len(s) <= maxBytes, s is returned unchanged.
func TruncateUTF8WithSuffix(s string, maxBytes int, suffix string) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	if len(suffix) < maxBytes {
		cut = maxBytes - len(suffix)
	} else {
		suffix = ""
	}
	return TruncateUTF8(s, cut) + suffix
}

// TruncateUTF8Tail keeps at most the last maxBytes bytes of s on a valid UTF-8 rune boundary.
func TruncateUTF8Tail(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) == 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return strings.ToValidUTF8(s, "")
	}
	start := len(s) - maxBytes
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	tail := s[start:]
	if len(tail) > 0 {
		r, size := utf8.DecodeRuneInString(tail)
		if r == utf8.RuneError && size == 1 {
			tail = tail[1:]
		}
	}
	return strings.ToValidUTF8(tail, "")
}

// --- Credential URL sanitization ---

// SanitizeURL strips embedded credentials (user:pass@ or token@) from HTTP(S), SSH, Git, and
// SCP-style remote URLs before returning or displaying them. Non-URL local paths are returned intact.
func SanitizeURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}

	if strings.Contains(trimmed, "://") {
		u, err := url.Parse(trimmed)
		if err != nil || u.Scheme == "" {
			return trimmed
		}
		scheme := strings.ToLower(u.Scheme)
		switch scheme {
		case "http", "https":
			if u.User != nil {
				sanitized := *u
				sanitized.User = nil
				return sanitized.String()
			}
			return trimmed
		case "ssh", "git":
			if u.User != nil {
				if _, hasPass := u.User.Password(); hasPass {
					sanitized := *u
					if user := u.User.Username(); user != "" {
						sanitized.User = url.User(user)
					} else {
						sanitized.User = nil
					}
					return sanitized.String()
				}
			}
			return trimmed
		default:
			return trimmed
		}
	}

	// Handle SCP-style SSH URL with embedded password: user:pass@host:path
	if colonIdx := strings.IndexByte(trimmed, ':'); colonIdx > 0 {
		if atIdx := strings.IndexByte(trimmed, '@'); atIdx > colonIdx {
			// Ensure no path separator before '@'.
			prefix := trimmed[:atIdx]
			if !strings.ContainsAny(prefix, "/\\") {
				user := trimmed[:colonIdx]
				rest := trimmed[atIdx+1:]
				if user != "" {
					return user + "@" + rest
				}
				return rest
			}
		}
	}

	return trimmed
}

// --- Per-repo write locking (keyed by canonical --git-common-dir) ---

var repoLockMap sync.Map // canonicalKey string -> *sync.Mutex

type repoLockCtxKey struct {
	key string
}

// LockRepo acquires the per-repository write lock keyed by canonical `git rev-parse --git-common-dir`
// (falling back to the canonical repoPath if not yet a git repository).
// It tracks held lock keys on ctx so nested calls within the same execution chain never deadlock.
func LockRepo(ctx context.Context, repoPath string) (context.Context, func()) {
	if ctx == nil {
		ctx = context.Background()
	}
	key := resolveRepoLockKey(ctx, repoPath)
	if key == "" {
		return ctx, func() {}
	}
	ctxKey := repoLockCtxKey{key: key}
	if ctx.Value(ctxKey) != nil {
		// Already locked in this call chain.
		return ctx, func() {}
	}

	actual, _ := repoLockMap.LoadOrStore(key, &sync.Mutex{})
	mu := actual.(*sync.Mutex)
	mu.Lock()
	return context.WithValue(ctx, ctxKey, true), mu.Unlock
}

func resolveRepoLockKey(ctx context.Context, repoPath string) string {
	dir := strings.TrimSpace(repoPath)
	if dir == "" {
		return ""
	}
	absDir, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		absDir = filepath.Clean(dir)
	}

	// Fast path: standard repo root with a .git directory avoids spawning a subprocess.
	dotGit := filepath.Join(absDir, ".git")
	if info, statErr := os.Lstat(dotGit); statErr == nil {
		if info.IsDir() {
			return CanonicalizePath(dotGit)
		}
		// Worktree or submodule .git file -> resolve via git rev-parse --git-common-dir.
		if commonDir := probeGitCommonDir(ctx, absDir); commonDir != "" {
			return commonDir
		}
		return CanonicalizePath(absDir)
	}

	// Nested subdirectory or bare repo: probe --git-common-dir.
	if commonDir := probeGitCommonDir(ctx, absDir); commonDir != "" {
		return commonDir
	}
	return CanonicalizePath(absDir)
}

func probeGitCommonDir(ctx context.Context, absDir string) string {
	info, err := os.Stat(absDir)
	if err != nil || !info.IsDir() {
		return ""
	}
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	cmd := exec.CommandContext(probeCtx, "git", "-c", "core.quotepath=false", "rev-parse", "--git-common-dir")
	cmd.Dir = absDir
	cmd.Stdin = bytes.NewReader(nil)
	cmd.Env = buildGitEnv(os.Environ(), nil, nil)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	common := strings.TrimSpace(string(out))
	if common == "" {
		return ""
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(absDir, common)
	}
	return CanonicalizePath(common)
}

// CanonicalizePath returns the absolute, symlink-resolved form of p. For paths that do not
// exist yet it resolves the nearest existing ancestor and re-joins the remainder.
func CanonicalizePath(p string) string {
	abs, err := filepath.Abs(strings.TrimSpace(p))
	if err != nil {
		return filepath.Clean(p)
	}
	if realPath, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(realPath)
	}
	var suffix []string
	cur := abs
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(abs)
		}
		suffix = append([]string{filepath.Base(cur)}, suffix...)
		cur = parent
		if realParent, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{realParent}, suffix...)
			return filepath.Clean(filepath.Join(parts...))
		}
	}
}

// --- Central Git Execution Core ---

// RunGit executes a git command non-interactively with:
//   - `-c core.quotepath=false`
//   - empty stdin unless opts.Stdin is provided
//   - sanitized non-interactive environment (GIT_TERMINAL_PROMPT=0, GCM_INTERACTIVE=never, LC_ALL=C, LANGUAGE=C, GIT_SSH_COMMAND with BatchMode=yes)
//   - optional GIT_CONFIG_COUNT/KEY/VALUE injection (never exposing secrets in argv)
//   - bounded stdout/stderr capture (4 MiB default via LimitedBuffer)
//   - optional per-repo write locking when opts.Mutating is true
func RunGit(ctx context.Context, opts RunOptions, args ...string) (RunResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	if opts.Mutating && strings.TrimSpace(opts.Dir) != "" {
		var unlock func()
		ctx, unlock = LockRepo(ctx, opts.Dir)
		defer unlock()
	}

	runCtx := ctx
	var cancel context.CancelFunc
	timeout := opts.Timeout
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	} else if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		timeout = DefaultGitTimeout
		runCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	fullArgs := make([]string, 0, len(args)+2)
	fullArgs = append(fullArgs, "-c", "core.quotepath=false")
	fullArgs = append(fullArgs, args...)

	cmd := exec.CommandContext(runCtx, "git", fullArgs...)
	if strings.TrimSpace(opts.Dir) != "" {
		cmd.Dir = opts.Dir
	}
	if opts.Stdin != nil {
		cmd.Stdin = opts.Stdin
	} else {
		cmd.Stdin = bytes.NewReader(nil)
	}
	cmd.Env = buildGitEnv(os.Environ(), opts.Env, opts.Config)

	maxBytes := opts.MaxOutputBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxGitOutputBytes
	}
	stdoutBuf := NewLimitedBuffer(maxBytes)
	stderrBuf := NewLimitedBuffer(maxBytes)
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	err := cmd.Run()

	res := RunResult{
		Stdout:          redactSecrets(stdoutBuf.String(), opts.RedactSecrets),
		Stderr:          redactSecrets(stderrBuf.String(), opts.RedactSecrets),
		StdoutTruncated: stdoutBuf.Truncated(),
		StderrTruncated: stderrBuf.Truncated(),
	}

	if err != nil {
		subcmd := safeGitSubcmd(args, opts.RedactSecrets...)
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) && timeout > 0 {
			return res, fmt.Errorf("git %s: Zeitüberschreitung nach %s: %w", subcmd, timeout, runCtx.Err())
		}
		combined := res.Combined()
		return res, fmt.Errorf("git %s: %w (%s)", subcmd, err, combined)
	}
	return res, nil
}

var (
	gitEmbeddedURLRe = regexp.MustCompile(`(?i)\b(?:https?|ssh|git)://[^\s'"<>]+`)
	gitAuthHeaderRe  = regexp.MustCompile(`(?i)(authorization\s*:\s*)(?:basic|bearer|token)\s+[^\s'"]+`)
)

// safeGitSubcmd returns a concise sanitized & redacted label for error messages,
// stripping embedded URL credentials, sensitive config/header values, and explicit secrets.
func safeGitSubcmd(args []string, secrets ...string) string {
	if len(args) == 0 {
		return ""
	}
	sanitized := make([]string, len(args))
	for i, arg := range args {
		sanitized[i] = sanitizeGitArg(arg, secrets)
	}
	return redactSecrets(strings.Join(sanitized, " "), secrets)
}

func sanitizeGitArg(arg string, secrets []string) string {
	if arg == "" {
		return ""
	}

	out := arg

	// Redact sensitive key=value config pairs (e.g. http.extraHeader=..., credential.helper=...).
	if k, v, hasEq := strings.Cut(out, "="); hasEq {
		lk := strings.ToLower(strings.TrimSpace(k))
		if strings.Contains(lk, "extraheader") ||
			strings.Contains(lk, "authorization") ||
			strings.Contains(lk, "password") ||
			strings.Contains(lk, "token") ||
			strings.Contains(lk, "secret") {
			out = k + "=***"
		} else if strings.Contains(v, "://") || (strings.Contains(v, "@") && strings.Contains(v, ":")) {
			out = k + "=" + SanitizeURL(v)
		}
	} else if strings.Contains(out, "://") || (strings.Contains(out, "@") && strings.Contains(out, ":")) {
		out = SanitizeURL(out)
	}

	// Scrub any remaining embedded URLs with credentials inside free-form arguments.
	if strings.Contains(out, "://") {
		out = gitEmbeddedURLRe.ReplaceAllStringFunc(out, func(raw string) string {
			return SanitizeURL(raw)
		})
	}

	// Scrub inline HTTP Authorization headers if passed inside an argument.
	if strings.Contains(strings.ToLower(out), "authorization") {
		out = gitAuthHeaderRe.ReplaceAllString(out, "${1}***")
	}

	return redactSecrets(out, secrets)
}

func redactSecrets(text string, secrets []string) string {
	if text == "" || len(secrets) == 0 {
		return text
	}
	out := text
	for _, secret := range secrets {
		tok := strings.TrimSpace(secret)
		if tok == "" {
			continue
		}
		out = strings.ReplaceAll(out, tok, "***")
		for _, user := range []string{"x-access-token", "oauth2"} {
			encoded := base64.StdEncoding.EncodeToString([]byte(user + ":" + tok))
			out = strings.ReplaceAll(out, encoded, "***")
		}
	}
	return out
}

// buildGitEnv builds a clean process environment for non-interactive git invocations,
// cleanly stripping/replacing any inherited GIT_CONFIG_COUNT/KEY/VALUE entries when configs
// are injected, and ensuring BatchMode=yes on GIT_SSH_COMMAND.
func buildGitEnv(baseEnv, extraEnv []string, configs []GitConfigKV) []string {
	type envEntry struct {
		key string
		val string
	}
	order := make([]string, 0, len(baseEnv)+len(extraEnv)+len(configs)*2+8)
	byNormKey := make(map[string]envEntry, len(baseEnv)+16)

	normKey := func(k string) string {
		if runtime.GOOS == "windows" {
			return strings.ToUpper(k)
		}
		return k
	}

	setKV := func(k, v string) {
		nk := normKey(k)
		if _, exists := byNormKey[nk]; !exists {
			order = append(order, nk)
		}
		byNormKey[nk] = envEntry{key: k, val: v}
	}

	isGitConfigEnvKey := func(k string) bool {
		uk := strings.ToUpper(k)
		return uk == "GIT_CONFIG_COUNT" ||
			strings.HasPrefix(uk, "GIT_CONFIG_KEY_") ||
			strings.HasPrefix(uk, "GIT_CONFIG_VALUE_")
	}

	stripInheritedGitConfig := len(configs) > 0
	for _, kv := range baseEnv {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			continue
		}
		if stripInheritedGitConfig && isGitConfigEnvKey(k) {
			continue
		}
		// git refuses to combine these with the GIT_LITERAL_PATHSPECS that per-file commands set.
		if uk := strings.ToUpper(k); uk == "GIT_GLOB_PATHSPECS" || uk == "GIT_NOGLOB_PATHSPECS" || uk == "GIT_ICASE_PATHSPECS" {
			continue
		}
		setKV(k, v)
	}

	// Enforce mandatory non-interactive defaults.
	setKV("GIT_TERMINAL_PROMPT", "0")
	setKV("GCM_INTERACTIVE", "never")
	setKV("LC_ALL", "C")
	setKV("LANGUAGE", "C")

	// Apply caller extraEnv (allows e.g. GIT_EDITOR=true, GIT_SSH_COMMAND overrides).
	for _, kv := range extraEnv {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			continue
		}
		if stripInheritedGitConfig && isGitConfigEnvKey(k) {
			continue
		}
		setKV(k, v)
	}

	// Ensure GIT_SSH_COMMAND has BatchMode=yes without clobbering an existing user/custom value.
	sshKey := normKey("GIT_SSH_COMMAND")
	existingSSH := ""
	if entry, ok := byNormKey[sshKey]; ok {
		existingSSH = strings.TrimSpace(entry.val)
	}
	setKV("GIT_SSH_COMMAND", ensureSSHBatchMode(existingSSH))

	// Inject GIT_CONFIG_COUNT / GIT_CONFIG_KEY_N / GIT_CONFIG_VALUE_N cleanly.
	if len(configs) > 0 {
		setKV("GIT_CONFIG_COUNT", strconv.Itoa(len(configs)))
		for i, kv := range configs {
			idx := strconv.Itoa(i)
			setKV("GIT_CONFIG_KEY_"+idx, kv.Key)
			setKV("GIT_CONFIG_VALUE_"+idx, kv.Value)
		}
	}

	out := make([]string, 0, len(order))
	for _, nk := range order {
		entry := byNormKey[nk]
		out = append(out, entry.key+"="+entry.val)
	}
	return out
}

func ensureSSHBatchMode(existing string) string {
	trimmed := strings.TrimSpace(existing)
	if trimmed == "" {
		return "ssh -o BatchMode=yes"
	}
	if strings.Contains(strings.ToLower(trimmed), "batchmode") {
		return trimmed
	}
	return trimmed + " -o BatchMode=yes"
}
