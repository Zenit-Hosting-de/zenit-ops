package memory

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

// EntryType categorizes structured long-term knowledge items per workspace.
type EntryType string

const (
	TypeADR         EntryType = "adr"
	TypeConvention  EntryType = "convention"
	TypeGotcha      EntryType = "gotcha"
	TypeAPIContract EntryType = "api_contract"
	TypeInfra       EntryType = "infra"
	TypeSnippet     EntryType = "snippet"
)

const (
	defaultPromptMaxChars = 3000
	maxExtractedContent   = 800
	fileLockTimeout       = 10 * time.Second
	fileLockStaleAge      = 15 * time.Second
)

// ErrNotFound is returned when a requested memory entry does not exist.
var ErrNotFound = errors.New("memory entry not found")

// Entry represents a single structured long-term memory record for a workspace.
type Entry struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspaceId"`
	Type        EntryType `json:"type"`
	Title       string    `json:"title"`
	Content     string    `json:"content"`
	Tags        []string  `json:"tags"`
	Pinned      bool      `json:"pinned"`
	Source      string    `json:"source,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type workspaceFile struct {
	WorkspaceID string  `json:"workspaceId"`
	Entries     []Entry `json:"entries"`
}

type fileStamp struct {
	exists  bool
	modTime time.Time
	size    int64
}

func (a fileStamp) equal(b fileStamp) bool {
	if a.exists != b.exists {
		return false
	}
	if !a.exists {
		return true
	}
	return a.size == b.size && a.modTime.Equal(b.modTime)
}

// Store persists structured per-workspace long-term memory in <dataDir>/memory/<workspaceId>.json.
// Reads verify on-disk mtime/size and writes acquire a cross-process advisory lockfile +
// reload-before-mutate so daemon and MCP subprocesses never overwrite each other.
type Store struct {
	mu      sync.RWMutex
	dir     string
	entries map[string][]Entry
	stamps  map[string]fileStamp
}

// ValidEntryType reports whether t is one of the supported EntryType values.
func ValidEntryType(t EntryType) bool {
	switch t {
	case TypeADR, TypeConvention, TypeGotcha, TypeAPIContract, TypeInfra, TypeSnippet:
		return true
	default:
		return false
	}
}

// NewStore opens or initializes the long-term memory store inside <dataDir>/memory.
func NewStore(dataDir string) (*Store, error) {
	cleanDir := strings.TrimSpace(dataDir)
	if cleanDir == "" {
		return nil, errors.New("dataDir is required")
	}
	memDir := filepath.Join(cleanDir, "memory")
	if err := os.MkdirAll(memDir, 0o700); err != nil {
		return nil, fmt.Errorf("create memory dir: %w", err)
	}
	s := &Store{
		dir:     memDir,
		entries: make(map[string][]Entry),
		stamps:  make(map[string]fileStamp),
	}
	if err := s.loadAll(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) workspaceFilePath(wsID string) string {
	return filepath.Join(s.dir, wsID+".json")
}

func (s *Store) statWorkspaceFile(wsID string) fileStamp {
	info, err := os.Stat(s.workspaceFilePath(wsID))
	if err != nil {
		return fileStamp{exists: false}
	}
	return fileStamp{
		exists:  true,
		modTime: info.ModTime(),
		size:    info.Size(),
	}
}

func (s *Store) reloadWorkspaceLocked(wsID string) error {
	return s.reloadWorkspaceFileLocked(wsID, true)
}

func (s *Store) reloadWorkspaceFileLocked(wsID string, force bool) error {
	target := s.workspaceFilePath(wsID)
	f, err := os.Open(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.entries[wsID] = []Entry{}
			s.stamps[wsID] = fileStamp{exists: false}
			return nil
		}
		return fmt.Errorf("stat memory file %s: %w", filepath.Base(target), err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("stat memory file %s: %w", filepath.Base(target), err)
	}
	stamp := fileStamp{
		exists:  true,
		modTime: info.ModTime(),
		size:    info.Size(),
	}
	if !force {
		if prev, known := s.stamps[wsID]; known && prev.equal(stamp) {
			return nil
		}
	}

	raw, err := io.ReadAll(f)
	if err != nil {
		return fmt.Errorf("read memory file %s: %w", filepath.Base(target), err)
	}
	entries, err := parseWorkspaceFile(wsID, raw)
	if err != nil {
		return fmt.Errorf("parse memory file %s: %w", filepath.Base(target), err)
	}
	s.entries[wsID] = entries
	s.stamps[wsID] = stamp
	return nil
}

func (s *Store) refreshWorkspaceIfChanged(wsID string) {
	cur := s.statWorkspaceFile(wsID)

	s.mu.RLock()
	prev, known := s.stamps[wsID]
	s.mu.RUnlock()
	if known && prev.equal(cur) {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.reloadWorkspaceFileLocked(wsID, false)
}

// Get returns a single entry by workspaceID and entryID.
func (s *Store) Get(workspaceID, entryID string) (Entry, bool) {
	wsID, err := validateWorkspaceID(workspaceID)
	if err != nil {
		return Entry{}, false
	}
	id := strings.TrimSpace(entryID)
	if id == "" {
		return Entry{}, false
	}

	s.refreshWorkspaceIfChanged(wsID)

	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, e := range s.entries[wsID] {
		if e.ID == id {
			return cloneEntry(e), true
		}
	}
	return Entry{}, false
}

// List returns entries for workspaceID optionally filtered by type.
// Results are ordered with pinned entries first, then newest UpdatedAt first.
func (s *Store) List(workspaceID, filterType string) []Entry {
	wsID, err := validateWorkspaceID(workspaceID)
	if err != nil {
		return []Entry{}
	}
	ft := EntryType(strings.ToLower(strings.TrimSpace(filterType)))

	s.refreshWorkspaceIfChanged(wsID)

	s.mu.RLock()
	list := s.entries[wsID]
	out := make([]Entry, 0, len(list))
	for _, e := range list {
		if ft != "" && e.Type != ft {
			continue
		}
		out = append(out, cloneEntry(e))
	}
	s.mu.RUnlock()

	sortEntriesDefault(out)
	return out
}

// Search performs case-insensitive stop-word-filtered TF-IDF relevance scoring across
// Title, Tags, Content, Type, and Source.
func (s *Store) Search(workspaceID, query, filterType string) []Entry {
	q := strings.TrimSpace(query)
	if q == "" {
		return s.List(workspaceID, filterType)
	}
	wsID, err := validateWorkspaceID(workspaceID)
	if err != nil {
		return []Entry{}
	}
	ft := EntryType(strings.ToLower(strings.TrimSpace(filterType)))
	tokens := tokenizeQuery(q)
	qLower := strings.ToLower(q)

	s.refreshWorkspaceIfChanged(wsID)

	s.mu.RLock()
	rawList := s.entries[wsID]
	list := make([]Entry, len(rawList))
	for i, e := range rawList {
		list[i] = cloneEntry(e)
	}
	s.mu.RUnlock()

	stats := buildCorpusStats(list, tokens)

	type scored struct {
		entry Entry
		score float64
	}
	matches := make([]scored, 0, len(list))
	for _, e := range list {
		if ft != "" && e.Type != ft {
			continue
		}
		sc := scoreEntryTFIDF(e, qLower, tokens, stats)
		if sc <= 0 {
			continue
		}
		matches = append(matches, scored{entry: e, score: sc})
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return entryBefore(matches[i].entry, matches[j].entry)
	})

	out := make([]Entry, len(matches))
	for i, m := range matches {
		out[i] = m.entry
	}
	return out
}

// Create validates and persists a new long-term memory entry for workspaceID.
func (s *Store) Create(workspaceID string, e Entry) (Entry, error) {
	wsID, err := validateWorkspaceID(workspaceID)
	if err != nil {
		return Entry{}, err
	}
	entryType, err := normalizeEntryType(e.Type, true)
	if err != nil {
		return Entry{}, err
	}
	title := strings.TrimSpace(e.Title)
	if title == "" {
		return Entry{}, errors.New("title is required")
	}
	content := strings.TrimSpace(e.Content)
	if content == "" {
		return Entry{}, errors.New("content is required")
	}
	source := strings.TrimSpace(e.Source)
	if source == "" {
		source = "manual"
	}

	now := time.Now().UTC()
	created := Entry{
		ID:          strings.TrimSpace(e.ID),
		WorkspaceID: wsID,
		Type:        entryType,
		Title:       title,
		Content:     content,
		Tags:        sanitizeTags(e.Tags),
		Pinned:      e.Pinned,
		Source:      source,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if created.ID == "" {
		created.ID = newEntryID()
	}

	unlock, err := acquireFileLock(s.workspaceFilePath(wsID)+".lock", fileLockTimeout, fileLockStaleAge)
	if err != nil {
		return Entry{}, err
	}
	defer unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reloadWorkspaceLocked(wsID); err != nil {
		return Entry{}, err
	}

	existing := s.entries[wsID]
	for _, item := range existing {
		if item.ID == created.ID {
			created.ID = newEntryID()
			break
		}
	}

	next := make([]Entry, len(existing)+1)
	copy(next, existing)
	next[len(existing)] = created

	if err := s.saveWorkspaceLocked(wsID, next); err != nil {
		return Entry{}, err
	}
	s.entries[wsID] = next
	return cloneEntry(created), nil
}

// Update modifies an existing entry in workspaceID and persists the change atomically.
func (s *Store) Update(workspaceID, entryID string, patch Entry) (Entry, error) {
	wsID, err := validateWorkspaceID(workspaceID)
	if err != nil {
		return Entry{}, err
	}
	id := strings.TrimSpace(entryID)
	if id == "" {
		return Entry{}, ErrNotFound
	}

	var parsedType EntryType
	if strings.TrimSpace(string(patch.Type)) != "" {
		parsedType, err = normalizeEntryType(patch.Type, false)
		if err != nil {
			return Entry{}, err
		}
	}

	unlock, err := acquireFileLock(s.workspaceFilePath(wsID)+".lock", fileLockTimeout, fileLockStaleAge)
	if err != nil {
		return Entry{}, err
	}
	defer unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reloadWorkspaceLocked(wsID); err != nil {
		return Entry{}, err
	}

	existing := s.entries[wsID]
	idx := -1
	for i := range existing {
		if existing[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Entry{}, ErrNotFound
	}

	updated := cloneEntry(existing[idx])
	if parsedType != "" {
		updated.Type = parsedType
	}
	if title := strings.TrimSpace(patch.Title); title != "" {
		updated.Title = title
	}
	if content := strings.TrimSpace(patch.Content); content != "" {
		updated.Content = content
	}
	if patch.Tags != nil {
		updated.Tags = sanitizeTags(patch.Tags)
	}
	if source := strings.TrimSpace(patch.Source); source != "" {
		updated.Source = source
	}
	updated.Pinned = patch.Pinned
	updated.UpdatedAt = time.Now().UTC()

	next := make([]Entry, len(existing))
	copy(next, existing)
	next[idx] = updated

	if err := s.saveWorkspaceLocked(wsID, next); err != nil {
		return Entry{}, err
	}
	s.entries[wsID] = next
	return cloneEntry(updated), nil
}

// Delete removes an entry from workspaceID and persists the change atomically.
func (s *Store) Delete(workspaceID, entryID string) error {
	wsID, err := validateWorkspaceID(workspaceID)
	if err != nil {
		return err
	}
	id := strings.TrimSpace(entryID)
	if id == "" {
		return ErrNotFound
	}

	unlock, err := acquireFileLock(s.workspaceFilePath(wsID)+".lock", fileLockTimeout, fileLockStaleAge)
	if err != nil {
		return err
	}
	defer unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reloadWorkspaceLocked(wsID); err != nil {
		return err
	}

	existing := s.entries[wsID]
	idx := -1
	for i := range existing {
		if existing[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrNotFound
	}

	next := make([]Entry, 0, len(existing)-1)
	next = append(next, existing[:idx]...)
	next = append(next, existing[idx+1:]...)

	if err := s.saveWorkspaceLocked(wsID, next); err != nil {
		return err
	}
	s.entries[wsID] = next
	return nil
}

// ImportEntries merges entries into workspaceID, deduplicating by Title+Type and persisting atomically.
// Returns the number of newly added entries.
func (s *Store) ImportEntries(workspaceID string, entries []Entry) int {
	wsID, err := validateWorkspaceID(workspaceID)
	if err != nil || len(entries) == 0 {
		return 0
	}

	unlock, err := acquireFileLock(s.workspaceFilePath(wsID)+".lock", fileLockTimeout, fileLockStaleAge)
	if err != nil {
		return 0
	}
	defer unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reloadWorkspaceLocked(wsID); err != nil {
		return 0
	}

	existing := s.entries[wsID]
	seenKeys := make(map[string]struct{}, len(existing)+len(entries))
	seenIDs := make(map[string]struct{}, len(existing)+len(entries))
	for _, item := range existing {
		seenKeys[dedupeKey(item.Type, item.Title)] = struct{}{}
		seenIDs[item.ID] = struct{}{}
	}

	now := time.Now().UTC()
	next := make([]Entry, len(existing), len(existing)+len(entries))
	copy(next, existing)

	added := 0
	for _, raw := range entries {
		title := strings.TrimSpace(raw.Title)
		content := strings.TrimSpace(raw.Content)
		if title == "" || content == "" {
			continue
		}
		entryType, typeErr := normalizeEntryType(raw.Type, true)
		if typeErr != nil {
			continue
		}
		key := dedupeKey(entryType, title)
		if _, dup := seenKeys[key]; dup {
			continue
		}

		id := strings.TrimSpace(raw.ID)
		if id == "" {
			id = newEntryID()
		}
		if _, exists := seenIDs[id]; exists {
			id = newEntryID()
		}

		createdAt := raw.CreatedAt.UTC()
		if createdAt.IsZero() {
			createdAt = now
		}
		updatedAt := raw.UpdatedAt.UTC()
		if updatedAt.IsZero() {
			updatedAt = createdAt
		}
		source := strings.TrimSpace(raw.Source)
		if source == "" {
			source = "import"
		}

		e := Entry{
			ID:          id,
			WorkspaceID: wsID,
			Type:        entryType,
			Title:       title,
			Content:     content,
			Tags:        sanitizeTags(raw.Tags),
			Pinned:      raw.Pinned,
			Source:      source,
			CreatedAt:   createdAt,
			UpdatedAt:   updatedAt,
		}
		seenKeys[key] = struct{}{}
		seenIDs[e.ID] = struct{}{}
		next = append(next, e)
		added++
	}

	if added == 0 {
		return 0
	}
	if err := s.saveWorkspaceLocked(wsID, next); err != nil {
		return 0
	}
	s.entries[wsID] = next
	return added
}

// SyncToMarkdown regenerates <workspacePath>/.agent/memory.md cleanly from all structured entries,
// strictly respecting config.IsProtectedPath so protected system/secret paths are never touched.
func (s *Store) SyncToMarkdown(workspaceID, workspacePath string) error {
	wsID, err := validateWorkspaceID(workspaceID)
	if err != nil {
		return err
	}
	cleanPath := strings.TrimSpace(workspacePath)
	if cleanPath == "" {
		return errors.New("workspace path is required")
	}
	target := config.MemoryFilePath(cleanPath)
	if config.IsProtectedPath(cleanPath) || config.IsProtectedPath(target) {
		return config.ErrProtectedPath
	}

	entries := s.List(wsID, "")
	md := renderMarkdownDocument(entries)
	_, err = config.WriteMemory(wsID, cleanPath, md)
	return err
}

// --- Persistence helpers ---

func (s *Store) loadAll() error {
	dirEntries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read memory dir: %w", err)
	}
	for _, de := range dirEntries {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".json") || strings.HasPrefix(de.Name(), ".") {
			continue
		}
		wsID := strings.TrimSuffix(de.Name(), ".json")
		if _, err := validateWorkspaceID(wsID); err != nil {
			continue
		}
		if err := s.reloadWorkspaceLocked(wsID); err != nil {
			return err
		}
	}
	return nil
}

func parseWorkspaceFile(wsID string, raw []byte) ([]Entry, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return []Entry{}, nil
	}

	var list []Entry
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
	} else {
		var wf workspaceFile
		if err := json.Unmarshal(raw, &wf); err != nil {
			return nil, err
		}
		list = wf.Entries
	}

	out := make([]Entry, 0, len(list))
	for _, e := range list {
		if strings.TrimSpace(e.ID) == "" {
			e.ID = newEntryID()
		}
		if strings.TrimSpace(e.WorkspaceID) == "" {
			e.WorkspaceID = wsID
		}
		if t, err := normalizeEntryType(e.Type, true); err == nil {
			e.Type = t
		} else {
			e.Type = TypeConvention
		}
		e.Tags = sanitizeTags(e.Tags)
		out = append(out, e)
	}
	return out, nil
}

func (s *Store) saveWorkspaceLocked(workspaceID string, entries []Entry) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("ensure memory dir: %w", err)
	}
	payload := workspaceFile{
		WorkspaceID: workspaceID,
		Entries:     entries,
	}
	if payload.Entries == nil {
		payload.Entries = []Entry{}
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal memory entries: %w", err)
	}
	data = append(data, '\n')

	targetPath := s.workspaceFilePath(workspaceID)
	if err := fsutil.WriteFileAtomicWithDir(targetPath, data, 0o700, 0o600); err != nil {
		var linkErr *os.LinkError
		if errors.As(err, &linkErr) && linkErr.Op == "rename" {
			return fmt.Errorf("rename memory store file: %w", err)
		}
		var pathErr *os.PathError
		if errors.As(err, &pathErr) && pathErr.Op == "open" {
			return fmt.Errorf("create temp memory store file: %w", err)
		}
		return fmt.Errorf("write memory store file: %w", err)
	}

	s.stamps[workspaceID] = s.statWorkspaceFile(workspaceID)
	return nil
}

const maxFileLockTokenBytes = 1024

func newLockToken() (string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d %d %s\n", os.Getpid(), time.Now().UTC().UnixNano(), hex.EncodeToString(nonce[:])), nil
}

func readFileLockState(lockPath string) (string, os.FileInfo, error) {
	f, err := os.Open(lockPath)
	if err != nil {
		return "", nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxFileLockTokenBytes))
	if err != nil {
		return "", nil, err
	}
	return strings.TrimSpace(string(raw)), info, nil
}

func releaseFileLock(lockPath, token string) {
	expected := strings.TrimSpace(token)
	if expected == "" {
		return
	}
	currentToken, currentInfo, err := readFileLockState(lockPath)
	if err != nil || currentToken != expected {
		return
	}
	pathInfo, err := os.Stat(lockPath)
	if err != nil || !os.SameFile(currentInfo, pathInfo) {
		return
	}
	_ = os.Remove(lockPath)
}

func removeStaleFileLock(lockPath, expectedToken string, staleAfter time.Duration) bool {
	return removeStaleFileLockWithStat(lockPath, expectedToken, staleAfter, os.Stat)
}

func removeStaleFileLockWithStat(lockPath, expectedToken string, staleAfter time.Duration, statPath func(string) (os.FileInfo, error)) bool {
	currentToken, currentInfo, err := readFileLockState(lockPath)
	if err != nil {
		return false
	}
	if currentToken != expectedToken || time.Since(currentInfo.ModTime()) <= staleAfter {
		return false
	}
	pathInfo, err := statPath(lockPath)
	if err != nil || !os.SameFile(currentInfo, pathInfo) || time.Since(pathInfo.ModTime()) <= staleAfter {
		return false
	}
	return os.Remove(lockPath) == nil
}

// acquireFileLock creates an atomic cross-process advisory lockfile using O_CREATE|O_EXCL,
// retrying up to timeout and automatically recovering stale locks older than staleAfter.
// A unique PID + timestamp + random nonce token is written to the lockfile and verified before
// removal so a slow holder never deletes a newer holder's lock.
func acquireFileLock(lockPath string, timeout, staleAfter time.Duration) (func(), error) {
	if timeout <= 0 {
		timeout = fileLockTimeout
	}
	if staleAfter <= 0 {
		staleAfter = fileLockStaleAge
	}
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		return nil, fmt.Errorf("ensure lock dir: %w", err)
	}

	token, err := newLockToken()
	if err != nil {
		return nil, fmt.Errorf("generate lock token for %s: %w", filepath.Base(lockPath), err)
	}

	deadline := time.Now().Add(timeout)
	backoff := 2 * time.Millisecond
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, writeErr := f.WriteString(token)
			closeErr := f.Close()
			if writeErr != nil || closeErr != nil {
				_ = os.Remove(lockPath)
				if writeErr != nil {
					return nil, fmt.Errorf("write lock %s: %w", filepath.Base(lockPath), writeErr)
				}
				return nil, fmt.Errorf("close lock %s: %w", filepath.Base(lockPath), closeErr)
			}
			var once sync.Once
			return func() {
				once.Do(func() {
					releaseFileLock(lockPath, token)
				})
			}, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("acquire lock %s: %w", filepath.Base(lockPath), err)
		}

		// Recover stale locks left behind by crashed processes only when token,
		// inode identity, and age still match immediately before removal.
		if observedToken, info, stateErr := readFileLockState(lockPath); stateErr == nil && time.Since(info.ModTime()) > staleAfter {
			if removeStaleFileLock(lockPath, observedToken, staleAfter) {
				continue
			}
		}

		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timeout acquiring lock %s after %s", filepath.Base(lockPath), timeout)
		}
		time.Sleep(backoff)
		if backoff < 20*time.Millisecond {
			backoff *= 2
		}
	}
}
