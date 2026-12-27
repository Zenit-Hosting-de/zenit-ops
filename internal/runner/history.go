package runner

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"weak"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

const (
	maxJobHistoryPerWorkspace  = 60
	defaultJobHistoryLimit     = 30
	maxStoredPromptRunes       = 1200
	maxStoredRawPromptRunes    = 8000
	maxJobHistoryFileBytes     = 16 << 20 // 16 MiB bound for persisted workspace history JSON
	maxHistoryWorkspaceIDLen   = 128
	promptTruncatedSuffix      = "\n… [gekürzt]"
	historyRedactedPlaceholder = "[REDACTED]"
)

var (
	// Keyed by weak.Pointer[Runner] with runtime.AddCleanup so ephemeral/deleted
	// Runner instances and their cached histories are reclaimed by GC.
	runnerHistoryStores sync.Map // map[weak.Pointer[Runner]]*jobHistoryStore

	reHistoryPEMBlock        = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	reHistoryPEMUnclosed     = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*`)
	reHistoryAuthHeader      = regexp.MustCompile(`(?i)\b(authorization\s*[:=]\s*(?:bearer|basic|token)\s+)([^\s"'` + "`" + `,;]+)`)
	reHistoryBearer          = regexp.MustCompile(`(?i)\b(bearer\s+)[A-Za-z0-9._~+/=-]{16,}`)
	reHistoryGitHubToken     = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9_-]{4,}|github_pat_[A-Za-z0-9_-]{8,})\b`)
	reHistoryGitLabToken     = regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{8,}\b`)
	reHistorySlackToken      = regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{8,}\b`)
	reHistorySecretKey       = regexp.MustCompile(`\b(?:sk|rk)[-_](?:proj-|ant-|live-|test-)?[A-Za-z0-9_-]{6,}\b`)
	reHistoryAWSAccess       = regexp.MustCompile(`\bAKIA[0-9A-Z]{8,}\b`)
	reHistoryGCPAPIKey       = regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)
	reHistoryJWT             = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`)
	reHistoryCredentialedURL = regexp.MustCompile(`(?i)\b((?:https?|postgres(?:ql)?|mysql|mariadb|mongodb(?:\+srv)?|redis|rediss|amqp|amqps)://)([^/\s:@]+:[^/\s@]+)@`)
	reHistoryURLQuerySecret  = regexp.MustCompile(`(?i)([?&](?:api[_-]?key|apikey|x-api-key|token|access[_-]?token|auth[_-]?token|refresh[_-]?token|id[_-]?token|secret|client[_-]?secret|password|passwd|pwd|private[_-]?key|sig|signature)=)([^&#\s"'` + "`" + `<>]+)`)
	reHistoryKVSecret        = regexp.MustCompile(`(?i)\b((?:[a-z0-9_-]*[_-])?(?:api[_-]?key|apikey|access[_-]?token|auth[_-]?token|refresh[_-]?token|client[_-]?secret|private[_-]?key|password|passwd|secret)\s*=\s*["']?)([^\s"',;}]+)`)
	reHistoryJSONSecret      = regexp.MustCompile(`(?i)("(?:[a-z0-9_-]*[_-])?(?:api[_-]?key|apikey|access[_-]?token|auth[_-]?token|refresh[_-]?token|client[_-]?secret|private[_-]?key|password|passwd|secret)"\s*:\s*")([^"]+)`)
)

type jobHistoryStore struct {
	mu     sync.Mutex
	dir    string
	byWS   map[string][]Job
	loaded map[string]bool
}

func newJobHistoryStore(dir string) *jobHistoryStore {
	return &jobHistoryStore{
		dir:    dir,
		byWS:   make(map[string][]Job),
		loaded: make(map[string]bool),
	}
}

func (r *Runner) historyStore() *jobHistoryStore {
	if r == nil {
		return nil
	}
	key := weak.Make(r)
	if v, ok := runnerHistoryStores.Load(key); ok {
		return v.(*jobHistoryStore)
	}
	var dir string
	if r.store != nil {
		if dd := strings.TrimSpace(r.store.DataDir()); dd != "" {
			dir = filepath.Join(dd, "jobs")
		}
	}
	candidate := newJobHistoryStore(dir)
	actual, loaded := runnerHistoryStores.LoadOrStore(key, candidate)
	if !loaded {
		runtime.AddCleanup(r, func(k weak.Pointer[Runner]) {
			runnerHistoryStores.Delete(k)
		}, key)
	}
	return actual.(*jobHistoryStore)
}

// RecordJobHistory persists a finished (completed/failed/canceled) job to the workspace's
// newest-first job history under <dataDir>/jobs/<workspaceID>.json, redacting common secret
// patterns, truncating oversized Prompt (> 1200 runes) while preserving RawPrompt up to
// 8000 runes, and capping retained entries at 60 per workspace.
func (r *Runner) RecordJobHistory(job Job) {
	store := r.historyStore()
	if store == nil {
		return
	}
	wsID, ok := validateHistoryWorkspaceID(job.WorkspaceID)
	if !ok {
		return
	}
	job.WorkspaceID = wsID
	job = compactJobForHistory(job)
	store.record(wsID, job)
}

// JobHistory returns up to limit (default 30) newest-first persisted jobs for workspaceID.
// Always returns a non-nil slice.
func (r *Runner) JobHistory(workspaceID string, limit int) []Job {
	store := r.historyStore()
	if store == nil {
		return []Job{}
	}
	wsID, ok := validateHistoryWorkspaceID(workspaceID)
	if !ok {
		return []Job{}
	}
	if limit <= 0 {
		limit = defaultJobHistoryLimit
	}
	return store.list(wsID, limit)
}

// GetHistoryJob returns a job belonging to workspaceID by ID, checking active/tracked
// in-memory jobs first and falling back to persisted workspace history on disk so callers
// can inspect or rerun jobs cleanly across daemon restarts.
func (r *Runner) GetHistoryJob(workspaceID, jobID string) (Job, bool) {
	if r == nil {
		return Job{}, false
	}
	wsID, ok := validateHistoryWorkspaceID(workspaceID)
	if !ok {
		return Job{}, false
	}
	id := strings.TrimSpace(jobID)
	if id == "" {
		return Job{}, false
	}
	if j, found := r.GetJob(id); found && j.WorkspaceID == wsID {
		return j, true
	}
	store := r.historyStore()
	if store == nil {
		return Job{}, false
	}
	return store.get(wsID, id)
}

func (s *jobHistoryStore) record(wsID string, job Job) {
	validWSID, ok := validateHistoryWorkspaceID(wsID)
	if !ok {
		return
	}
	job.WorkspaceID = validWSID

	s.mu.Lock()
	defer s.mu.Unlock()

	s.ensureLoadedLocked(validWSID)

	existing := s.byWS[validWSID]
	next := make([]Job, 0, len(existing)+1)
	next = append(next, job)
	for _, item := range existing {
		if job.ID != "" && item.ID == job.ID {
			continue
		}
		next = append(next, item)
	}
	if len(next) > maxJobHistoryPerWorkspace {
		next = next[:maxJobHistoryPerWorkspace]
	}

	s.byWS[validWSID] = next
	_ = s.saveWorkspaceLocked(validWSID, next)
}

func (s *jobHistoryStore) list(wsID string, limit int) []Job {
	validWSID, ok := validateHistoryWorkspaceID(wsID)
	if !ok {
		return []Job{}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.ensureLoadedLocked(validWSID)

	items := s.byWS[validWSID]
	if len(items) == 0 {
		return []Job{}
	}
	n := len(items)
	if limit > 0 && n > limit {
		n = limit
	}
	out := make([]Job, n)
	copy(out, items[:n])
	return out
}

func (s *jobHistoryStore) get(wsID, jobID string) (Job, bool) {
	validWSID, ok := validateHistoryWorkspaceID(wsID)
	if !ok {
		return Job{}, false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.ensureLoadedLocked(validWSID)

	for _, item := range s.byWS[validWSID] {
		if item.ID == jobID {
			return item, true
		}
	}
	return Job{}, false
}

func (s *jobHistoryStore) ensureLoadedLocked(wsID string) {
	validWSID, ok := validateHistoryWorkspaceID(wsID)
	if !ok {
		return
	}
	if s.loaded[validWSID] {
		return
	}
	s.loaded[validWSID] = true
	if s.dir == "" {
		return
	}

	f, err := os.OpenInRoot(s.dir, validWSID+".json")
	if err != nil {
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxJobHistoryFileBytes {
		return
	}

	raw, err := io.ReadAll(io.LimitReader(f, maxJobHistoryFileBytes+1))
	if err != nil || int64(len(raw)) > maxJobHistoryFileBytes {
		return
	}

	var jobs []Job
	if err := json.Unmarshal(raw, &jobs); err != nil {
		return
	}
	if jobs == nil {
		jobs = []Job{}
	}
	if len(jobs) > maxJobHistoryPerWorkspace {
		jobs = jobs[:maxJobHistoryPerWorkspace]
	}
	for i := range jobs {
		jobs[i] = redactJobSecrets(jobs[i])
	}
	s.byWS[validWSID] = jobs
}

func (s *jobHistoryStore) saveWorkspaceLocked(wsID string, jobs []Job) error {
	if s.dir == "" {
		return nil
	}
	validWSID, ok := validateHistoryWorkspaceID(wsID)
	if !ok {
		return fmt.Errorf("invalid workspace ID for job history: %q", wsID)
	}
	if jobs == nil {
		jobs = []Job{}
	}
	raw, err := json.MarshalIndent(jobs, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal job history: %w", err)
	}

	target := filepath.Join(s.dir, validWSID+".json")
	if err := fsutil.WriteFileAtomicWithDir(target, raw, 0o700, 0o600); err != nil {
		return fmt.Errorf("write job history file: %w", err)
	}
	return nil
}

func truncateRunesWithSuffix(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	suffixRunes := []rune(promptTruncatedSuffix)
	keep := maxRunes - len(suffixRunes)
	if keep < 0 {
		keep = 0
	}
	return strings.TrimRight(string(runes[:keep]), " \t\r\n") + promptTruncatedSuffix
}

func redactHistoryKV(re *regexp.Regexp, s string) string {
	return re.ReplaceAllStringFunc(s, func(match string) string {
		idx := re.FindStringSubmatchIndex(match)
		if len(idx) < 6 {
			return match
		}
		prefix := match[idx[2]:idx[3]]
		val := match[idx[4]:idx[5]]
		if val == historyRedactedPlaceholder ||
			strings.HasPrefix(val, historyRedactedPlaceholder+"&") ||
			strings.HasPrefix(val, historyRedactedPlaceholder+"#") {
			return match
		}
		return prefix + historyRedactedPlaceholder
	})
}

func redactHistorySecrets(s string) string {
	if s == "" {
		return ""
	}
	out := reHistoryPEMBlock.ReplaceAllString(s, historyRedactedPlaceholder)
	out = reHistoryPEMUnclosed.ReplaceAllString(out, historyRedactedPlaceholder)
	out = reHistoryAuthHeader.ReplaceAllString(out, "${1}"+historyRedactedPlaceholder)
	out = reHistoryBearer.ReplaceAllString(out, "${1}"+historyRedactedPlaceholder)
	out = reHistoryGitHubToken.ReplaceAllString(out, historyRedactedPlaceholder)
	out = reHistoryGitLabToken.ReplaceAllString(out, historyRedactedPlaceholder)
	out = reHistorySlackToken.ReplaceAllString(out, historyRedactedPlaceholder)
	out = reHistorySecretKey.ReplaceAllString(out, historyRedactedPlaceholder)
	out = reHistoryAWSAccess.ReplaceAllString(out, historyRedactedPlaceholder)
	out = reHistoryGCPAPIKey.ReplaceAllString(out, historyRedactedPlaceholder)
	out = reHistoryJWT.ReplaceAllString(out, historyRedactedPlaceholder)
	out = reHistoryCredentialedURL.ReplaceAllString(out, "${1}"+historyRedactedPlaceholder+"@")
	out = reHistoryURLQuerySecret.ReplaceAllString(out, "${1}"+historyRedactedPlaceholder)
	out = redactHistoryKV(reHistoryKVSecret, out)
	out = redactHistoryKV(reHistoryJSONSecret, out)
	return out
}

func redactJobSecrets(job Job) Job {
	job.Prompt = redactHistorySecrets(job.Prompt)
	job.RawPrompt = redactHistorySecrets(job.RawPrompt)
	job.TaskSummary = redactHistorySecrets(job.TaskSummary)
	job.Error = redactHistorySecrets(job.Error)
	job.Output = redactHistorySecrets(job.Output)
	return job
}

func compactJobForHistory(job Job) Job {
	job = redactJobSecrets(job)
	job.Prompt = truncateRunesWithSuffix(job.Prompt, maxStoredPromptRunes)
	job.RawPrompt = truncateRunesWithSuffix(job.RawPrompt, maxStoredRawPromptRunes)
	if job.DurationSec == 0 && !job.StartedAt.IsZero() && !job.FinishedAt.IsZero() {
		if d := job.FinishedAt.Sub(job.StartedAt).Seconds(); d > 0 {
			job.DurationSec = d
		}
	}
	return job
}

func validateHistoryWorkspaceID(workspaceID string) (string, bool) {
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" ||
		len(wsID) > maxHistoryWorkspaceIDLen ||
		strings.HasPrefix(wsID, ".") ||
		strings.Contains(wsID, "..") ||
		strings.ContainsRune(wsID, 0) ||
		strings.ContainsAny(wsID, `/\:`) ||
		filepath.Base(wsID) != wsID {
		return "", false
	}
	for i := 0; i < len(wsID); i++ {
		c := wsID[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if !isAlpha && !isDigit && c != '_' && c != '-' && c != '.' {
			return "", false
		}
	}
	return wsID, true
}
