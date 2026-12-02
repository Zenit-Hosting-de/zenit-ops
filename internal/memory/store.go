package memory

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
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
	target := s.workspaceFilePath(wsID)
	info, err := os.Stat(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.entries[wsID] = []Entry{}
			s.stamps[wsID] = fileStamp{exists: false}
			return nil
		}
		return fmt.Errorf("stat memory file %s: %w", filepath.Base(target), err)
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.entries[wsID] = []Entry{}
			s.stamps[wsID] = fileStamp{exists: false}
			return nil
		}
		return fmt.Errorf("read memory file %s: %w", filepath.Base(target), err)
	}
	entries, err := parseWorkspaceFile(wsID, raw)
	if err != nil {
		return fmt.Errorf("parse memory file %s: %w", filepath.Base(target), err)
	}
	s.entries[wsID] = entries
	s.stamps[wsID] = fileStamp{
		exists:  true,
		modTime: info.ModTime(),
		size:    info.Size(),
	}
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
	cur = s.statWorkspaceFile(wsID)
	if prev, known = s.stamps[wsID]; known && prev.equal(cur) {
		return
	}
	_ = s.reloadWorkspaceLocked(wsID)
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

// RenderRelevantPromptBlock formats a compact prompt section prioritizing pinned entries
// plus top TF-IDF relevance-scored non-pinned entries matching ticketQuery, strictly capped
// at maxChars runes (default 3000) including pinned entries so oversized notes cannot blow up prompts.
func (s *Store) RenderRelevantPromptBlock(workspaceID, ticketQuery string, maxChars int) string {
	wsID, err := validateWorkspaceID(workspaceID)
	if err != nil {
		return ""
	}
	if maxChars <= 0 {
		maxChars = defaultPromptMaxChars
	}

	s.refreshWorkspaceIfChanged(wsID)

	s.mu.RLock()
	rawList := s.entries[wsID]
	if len(rawList) == 0 {
		s.mu.RUnlock()
		return ""
	}
	list := make([]Entry, len(rawList))
	for i, e := range rawList {
		list[i] = cloneEntry(e)
	}
	s.mu.RUnlock()

	q := strings.TrimSpace(ticketQuery)
	qLower := strings.ToLower(q)
	tokens := tokenizeQuery(q)
	stats := buildCorpusStats(list, tokens)

	type scoredEntry struct {
		entry Entry
		score float64
	}

	var pinned []scoredEntry
	var unpinned []scoredEntry

	for _, e := range list {
		var sc float64
		if q != "" {
			sc = scoreEntryTFIDF(e, qLower, tokens, stats)
		}
		if e.Pinned {
			pinned = append(pinned, scoredEntry{entry: e, score: sc})
		} else if q == "" || sc > 0 {
			unpinned = append(unpinned, scoredEntry{entry: e, score: sc})
		}
	}

	if len(pinned) == 0 && len(unpinned) == 0 {
		return ""
	}

	sort.Slice(pinned, func(i, j int) bool {
		if pinned[i].score != pinned[j].score {
			return pinned[i].score > pinned[j].score
		}
		return entryBefore(pinned[i].entry, pinned[j].entry)
	})
	sort.Slice(unpinned, func(i, j int) bool {
		if unpinned[i].score != unpinned[j].score {
			return unpinned[i].score > unpinned[j].score
		}
		return entryBefore(unpinned[i].entry, unpinned[j].entry)
	})

	const header = "## Langzeit-Speicher (Projekt-Wissen & ADRs)\n"
	headerRunes := utf8.RuneCountInString(header)
	if maxChars <= headerRunes {
		return truncateRunes(header, maxChars)
	}

	var sb strings.Builder
	sb.WriteString(header)
	usedRunes := headerRunes

	appendCapped := func(e Entry, minExcerpt int) bool {
		remaining := maxChars - usedRunes
		if remaining <= 0 {
			return false
		}
		line := formatPromptEntryLine(e)
		lineRunes := utf8.RuneCountInString(line)
		if lineRunes <= remaining {
			sb.WriteString(line)
			usedRunes += lineRunes
			return true
		}
		if remaining >= minExcerpt && remaining > 4 {
			truncated := strings.TrimRight(truncateRunes(line, remaining-4), " \t\r\n") + "...\n"
			if tRunes := utf8.RuneCountInString(truncated); tRunes <= remaining {
				sb.WriteString(truncated)
				usedRunes += tRunes
			}
		}
		return false
	}

	// Prioritize pinned entries first while strictly enforcing the maxChars budget.
	for _, item := range pinned {
		if !appendCapped(item.entry, 40) {
			break
		}
	}

	// Fill remaining budget with top relevance-scored non-pinned entries.
	for _, item := range unpinned {
		if !appendCapped(item.entry, 100) {
			break
		}
	}

	return sb.String()
}

// ExtractFromPipelineSummary extracts and deduplicates concise learnings from completed
// pipeline summaries and human-in-the-loop Q&As, persists them, and returns created entries.
func (s *Store) ExtractFromPipelineSummary(
	workspaceID, runID, ticket string,
	summaries []string,
	qaPairs [][2]string,
) ([]Entry, error) {
	wsID, err := validateWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}

	source := "pipeline"
	if trimmedRun := strings.TrimSpace(runID); trimmedRun != "" {
		source = "pipeline:" + trimmedRun
	}
	cleanTicket := collapseWhitespace(ticket)

	var candidates []Entry

	for _, rawSummary := range summaries {
		cleaned := cleanMarkdownNoise(rawSummary)
		if utf8.RuneCountInString(cleaned) < 10 {
			continue
		}
		layerTag, body := splitLeadingLayerTag(cleaned)
		if utf8.RuneCountInString(body) < 8 {
			body = cleaned
		}
		entryType := inferEntryType(body)
		titleCore := firstClause(body, 72)
		if titleCore == "" {
			continue
		}
		title := titleCore
		if layerTag != "" {
			title = fmt.Sprintf("[%s] %s", layerTag, titleCore)
		}
		title = truncateRunes(title, 96)

		content := truncateRunes(body, maxExtractedContent)
		if cleanTicket != "" {
			content = fmt.Sprintf("Ticket: %s\n%s", truncateRunes(cleanTicket, 140), content)
		}

		tags := []string{"auto-extracted", "pipeline"}
		if layerTag != "" {
			tags = append(tags, strings.ToLower(layerTag))
		}
		candidates = append(candidates, Entry{
			WorkspaceID: wsID,
			Type:        entryType,
			Title:       title,
			Content:     content,
			Tags:        sanitizeTags(tags),
			Pinned:      false,
			Source:      source,
		})
	}

	for _, pair := range qaPairs {
		q := collapseWhitespace(pair[0])
		a := collapseWhitespace(pair[1])
		if a == "" {
			continue
		}
		combined := q + " " + a
		entryType := inferEntryType(combined)
		if entryType == TypeConvention {
			// Human answers during a blocked run usually codify architectural or product decisions.
			entryType = TypeADR
		}

		var title string
		if q != "" {
			title = "Entscheidung: " + truncateRunes(firstClause(q, 76), 76)
		} else {
			title = "Klärung: " + truncateRunes(firstClause(a, 76), 76)
		}

		var contentBuilder strings.Builder
		if cleanTicket != "" {
			fmt.Fprintf(&contentBuilder, "Ticket: %s\n", truncateRunes(cleanTicket, 140))
		}
		if q != "" {
			fmt.Fprintf(&contentBuilder, "Frage: %s\n", truncateRunes(q, 320))
		}
		fmt.Fprintf(&contentBuilder, "Antwort: %s", truncateRunes(a, 420))

		candidates = append(candidates, Entry{
			WorkspaceID: wsID,
			Type:        entryType,
			Title:       title,
			Content:     contentBuilder.String(),
			Tags:        sanitizeTags([]string{"auto-extracted", "pipeline", "human-qa"}),
			Pinned:      false,
			Source:      source,
		})
	}

	if len(candidates) == 0 {
		return []Entry{}, nil
	}

	unlock, err := acquireFileLock(s.workspaceFilePath(wsID)+".lock", fileLockTimeout, fileLockStaleAge)
	if err != nil {
		return nil, err
	}
	defer unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reloadWorkspaceLocked(wsID); err != nil {
		return nil, err
	}

	existing := s.entries[wsID]
	seenKeys := make(map[string]struct{}, len(existing)+len(candidates))
	seenContents := make(map[string]struct{}, len(existing)+len(candidates))
	for _, item := range existing {
		seenKeys[dedupeKey(item.Type, item.Title)] = struct{}{}
		seenContents[normalizeFingerprint(item.Content)] = struct{}{}
	}

	now := time.Now().UTC()
	next := make([]Entry, len(existing), len(existing)+len(candidates))
	copy(next, existing)
	created := make([]Entry, 0, len(candidates))

	for _, cand := range candidates {
		key := dedupeKey(cand.Type, cand.Title)
		fp := normalizeFingerprint(cand.Content)
		if _, dup := seenKeys[key]; dup {
			continue
		}
		if fp != "" {
			if _, dup := seenContents[fp]; dup {
				continue
			}
		}

		cand.ID = newEntryID()
		cand.WorkspaceID = wsID
		cand.CreatedAt = now
		cand.UpdatedAt = now

		seenKeys[key] = struct{}{}
		if fp != "" {
			seenContents[fp] = struct{}{}
		}
		next = append(next, cand)
		created = append(created, cloneEntry(cand))
	}

	if len(created) == 0 {
		return []Entry{}, nil
	}
	if err := s.saveWorkspaceLocked(wsID, next); err != nil {
		return nil, err
	}
	s.entries[wsID] = next
	return created, nil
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
	tmp, err := os.CreateTemp(s.dir, ".ltm-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp memory store file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp memory store file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp memory store file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp memory store file: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return fmt.Errorf("rename memory store file: %w", err)
	}
	cleanup = false

	s.stamps[workspaceID] = s.statWorkspaceFile(workspaceID)
	return nil
}

// acquireFileLock creates an atomic cross-process advisory lockfile using O_CREATE|O_EXCL,
// retrying up to timeout and automatically recovering stale locks older than staleAfter.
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

	deadline := time.Now().Add(timeout)
	backoff := 2 * time.Millisecond
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = fmt.Fprintf(f, "%d %d\n", os.Getpid(), time.Now().UTC().UnixNano())
			_ = f.Close()
			return func() {
				_ = os.Remove(lockPath)
			}, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("acquire lock %s: %w", filepath.Base(lockPath), err)
		}

		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > staleAfter {
			_ = os.Remove(lockPath)
			continue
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

// --- Scoring, sorting & formatting helpers ---

var queryStopWords = map[string]struct{}{
	// German stop words
	"der": {}, "die": {}, "das": {}, "den": {}, "dem": {}, "des": {},
	"ein": {}, "eine": {}, "einer": {}, "einem": {}, "einen": {}, "eines": {},
	"und": {}, "oder": {}, "aber": {}, "doch": {}, "denn": {}, "weil": {}, "dass": {},
	"wenn": {}, "als": {}, "wie": {}, "für": {}, "fuer": {}, "mit": {}, "von": {}, "vom": {},
	"aus": {}, "bei": {}, "beim": {}, "nach": {}, "vor": {}, "über": {}, "ueber": {},
	"unter": {}, "durch": {}, "auf": {}, "im": {}, "in": {}, "am": {}, "an": {}, "um": {},
	"zu": {}, "zum": {}, "zur": {}, "ist": {}, "sind": {}, "war": {}, "waren": {},
	"wird": {}, "werden": {}, "hat": {}, "haben": {}, "hatte": {}, "kann": {}, "können": {},
	"koennen": {}, "soll": {}, "sollen": {}, "muss": {}, "müssen": {}, "muessen": {},
	"nicht": {}, "kein": {}, "keine": {}, "auch": {}, "noch": {}, "nur": {}, "schon": {},
	"sehr": {}, "mehr": {}, "hier": {}, "dort": {}, "dies": {}, "diese": {}, "dieser": {},
	"dieses": {}, "alle": {}, "alles": {}, "wir": {}, "ihr": {}, "sie": {}, "ich": {},
	"bitte": {}, "mal": {}, "sich": {}, "so": {}, "da": {}, "es": {}, "er": {},
	// English stop words
	"the": {}, "and": {}, "for": {}, "that": {}, "this": {}, "with": {}, "from": {},
	"into": {}, "onto": {}, "over": {}, "under": {}, "about": {}, "above": {}, "below": {},
	"between": {}, "through": {}, "during": {}, "before": {}, "after": {}, "are": {},
	"was": {}, "were": {}, "been": {}, "being": {}, "have": {}, "has": {}, "had": {},
	"does": {}, "did": {}, "will": {}, "would": {}, "shall": {}, "should": {}, "can": {},
	"could": {}, "may": {}, "might": {}, "must": {}, "not": {}, "only": {}, "also": {},
	"very": {}, "just": {}, "more": {}, "most": {}, "some": {}, "any": {}, "all": {},
	"each": {}, "every": {}, "both": {}, "such": {}, "than": {}, "then": {}, "when": {},
	"where": {}, "which": {}, "who": {}, "whom": {}, "whose": {}, "what": {}, "why": {},
	"how": {}, "our": {}, "your": {}, "their": {}, "its": {}, "his": {}, "her": {},
	"you": {}, "they": {}, "them": {}, "she": {}, "him": {}, "but": {}, "nor": {},
	"yet": {}, "out": {}, "off": {}, "use": {}, "using": {}, "please": {}, "make": {},
	"need": {}, "to": {}, "of": {}, "on": {}, "at": {}, "by": {}, "is": {}, "it": {},
	"as": {}, "be": {}, "or": {}, "we": {}, "do": {},
}

type corpusStats struct {
	docCount   int
	avgDocLen  float64
	docFreq    map[string]int
}

func buildCorpusStats(entries []Entry, tokens []string) corpusStats {
	stats := corpusStats{
		docCount: len(entries),
		docFreq:  make(map[string]int, len(tokens)),
	}
	if len(entries) == 0 {
		stats.avgDocLen = 1
		return stats
	}

	totalLen := 0
	for _, e := range entries {
		totalLen += len(e.Title) + len(e.Content)
		if len(tokens) == 0 {
			continue
		}
		combined := strings.ToLower(e.Title + " " + e.Content + " " + string(e.Type) + " " + strings.Join(e.Tags, " "))
		for _, tok := range tokens {
			if strings.Contains(combined, tok) {
				stats.docFreq[tok]++
			}
		}
	}
	stats.avgDocLen = float64(totalLen) / float64(len(entries))
	if stats.avgDocLen < 32 {
		stats.avgDocLen = 32
	}
	return stats
}

func scoreEntryTFIDF(e Entry, queryLower string, tokens []string, stats corpusStats) float64 {
	titleLower := strings.ToLower(e.Title)
	contentLower := strings.ToLower(e.Content)
	typeLower := strings.ToLower(string(e.Type))
	sourceLower := strings.ToLower(e.Source)
	tagsLower := make([]string, len(e.Tags))
	for i, tag := range e.Tags {
		tagsLower[i] = strings.ToLower(tag)
	}

	var score float64

	// Phrase matches give strong signal when the query contains multiple tokens.
	if queryLower != "" && len(tokens) > 0 {
		if strings.Contains(titleLower, queryLower) {
			score += 14.0
		}
		if strings.Contains(contentLower, queryLower) {
			score += 7.0
		}
	}

	docLen := float64(len(e.Title) + len(e.Content))
	if docLen < 16 {
		docLen = 16
	}
	lengthNorm := 0.7 + 0.3*(docLen/stats.avgDocLen)

	matchedTokens := 0
	for _, tok := range tokens {
		var tokScore float64

		if tfTitle := strings.Count(titleLower, tok); tfTitle > 0 {
			tokScore += 8.0 * (1.0 + math.Log(float64(tfTitle)))
			if containsWord(titleLower, tok) {
				tokScore += 3.5
			}
		}

		for _, tag := range tagsLower {
			if tag == tok {
				tokScore += 11.0
				break
			}
			if strings.Contains(tag, tok) {
				tokScore += 5.5
				break
			}
		}

		if typeLower == tok {
			tokScore += 6.5
		} else if strings.Contains(typeLower, tok) {
			tokScore += 3.0
		}

		if tfContent := strings.Count(contentLower, tok); tfContent > 0 {
			// Sublinear TF weighting normalized by document length (BM25-inspired).
			tfWeight := (1.0 + math.Log(float64(tfContent))) / lengthNorm
			if containsWord(contentLower, tok) {
				tfWeight *= 1.25
			}
			tokScore += 4.0 * tfWeight
		}

		if sourceLower != "" && strings.Contains(sourceLower, tok) {
			tokScore += 1.0
		}

		if tokScore > 0 {
			df := stats.docFreq[tok]
			idf := 1.0
			if stats.docCount > 0 {
				idf = 1.0 + math.Log(float64(stats.docCount+1)/float64(df+1))
			}
			matchedTokens++
			score += tokScore * idf
		}
	}

	if len(tokens) > 1 && matchedTokens > 0 {
		coverage := float64(matchedTokens) / float64(len(tokens))
		score += 6.0 * coverage
		if matchedTokens == len(tokens) {
			score += 8.0
		}
	}

	if score > 0 && e.Pinned {
		score += 2.0
	}

	return score
}

func tokenizeQuery(q string) []string {
	raw := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-'
	})
	seen := make(map[string]struct{}, len(raw)*2)
	tokens := make([]string, 0, len(raw))
	add := func(tok string) {
		tok = strings.Trim(tok, "-_")
		if tok == "" {
			return
		}
		if _, ok := seen[tok]; ok {
			return
		}
		seen[tok] = struct{}{}
		tokens = append(tokens, tok)
	}

	for _, part := range raw {
		add(part)
		if strings.ContainsAny(part, "-_") {
			for _, sub := range strings.FieldsFunc(part, func(r rune) bool {
				return r == '-' || r == '_'
			}) {
				if utf8.RuneCountInString(sub) >= 2 {
					add(sub)
				}
			}
		}
	}

	// Filter 1-char noise tokens and German/English stop words whenever meaningful tokens remain.
	meaningful := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		if utf8.RuneCountInString(tok) < 2 {
			continue
		}
		if _, isStop := queryStopWords[tok]; isStop {
			continue
		}
		meaningful = append(meaningful, tok)
	}
	if len(meaningful) > 0 {
		return meaningful
	}

	// Fallback if query consisted solely of stop words or 1-char terms: keep non-trivial tokens.
	if len(tokens) > 1 {
		filtered := make([]string, 0, len(tokens))
		for _, tok := range tokens {
			if utf8.RuneCountInString(tok) >= 2 {
				filtered = append(filtered, tok)
			}
		}
		if len(filtered) > 0 {
			return filtered
		}
	}
	return tokens
}

func containsWord(haystack, needle string) bool {
	idx := 0
	for {
		pos := strings.Index(haystack[idx:], needle)
		if pos < 0 {
			return false
		}
		start := idx + pos
		end := start + len(needle)
		leftOK := start == 0
		if !leftOK {
			r, _ := utf8.DecodeLastRuneInString(haystack[:start])
			leftOK = !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}
		rightOK := end == len(haystack)
		if !rightOK {
			r, _ := utf8.DecodeRuneInString(haystack[end:])
			rightOK = !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}
		if leftOK && rightOK {
			return true
		}
		idx = start + 1
	}
}

func sortEntriesDefault(entries []Entry) {
	sort.Slice(entries, func(i, j int) bool {
		return entryBefore(entries[i], entries[j])
	})
}

func entryBefore(a, b Entry) bool {
	if a.Pinned != b.Pinned {
		return a.Pinned
	}
	if !a.UpdatedAt.Equal(b.UpdatedAt) {
		return a.UpdatedAt.After(b.UpdatedAt)
	}
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.After(b.CreatedAt)
	}
	return a.ID < b.ID
}

func formatPromptEntryLine(e Entry) string {
	badge := strings.ToUpper(string(e.Type))
	if e.Pinned {
		badge += " | PINNED"
	}
	tagStr := ""
	if len(e.Tags) > 0 {
		quoted := make([]string, len(e.Tags))
		for i, t := range e.Tags {
			quoted[i] = "`" + t + "`"
		}
		tagStr = " (" + strings.Join(quoted, ", ") + ")"
	}
	compactContent := collapseWhitespace(e.Content)
	return fmt.Sprintf("- **[%s] %s**%s: %s\n", badge, e.Title, tagStr, compactContent)
}

func renderMarkdownDocument(entries []Entry) string {
	var sb strings.Builder
	sb.WriteString("# Projekt-Gedächtnis (Zenit Ops)\n\n")
	sb.WriteString("_Automatisch synchronisiert aus dem strukturierten Langzeit-Speicher (ADRs, Konventionen, Gotchas, API-Contracts, Infra & Snippets)._\n\n")

	if len(entries) == 0 {
		sb.WriteString("## Einträge\n\n")
		sb.WriteString("_Noch keine Einträge im Langzeit-Speicher vorhanden._\n")
		return sb.String()
	}

	var pinned []Entry
	byType := make(map[EntryType][]Entry)
	for _, e := range entries {
		if e.Pinned {
			pinned = append(pinned, e)
		} else {
			byType[e.Type] = append(byType[e.Type], e)
		}
	}

	writeEntry := func(e Entry) {
		prefix := ""
		if e.Pinned {
			prefix = "[PINNED] "
		}
		fmt.Fprintf(&sb, "### %s%s\n", prefix, e.Title)
		meta := []string{fmt.Sprintf("**Typ:** `%s`", e.Type)}
		if len(e.Tags) > 0 {
			quoted := make([]string, len(e.Tags))
			for i, t := range e.Tags {
				quoted[i] = "`" + t + "`"
			}
			meta = append(meta, "**Tags:** "+strings.Join(quoted, ", "))
		}
		if e.Source != "" {
			meta = append(meta, fmt.Sprintf("**Quelle:** `%s`", e.Source))
		}
		if !e.UpdatedAt.IsZero() {
			meta = append(meta, "**Aktualisiert:** "+e.UpdatedAt.UTC().Format("2006-01-02"))
		}
		sb.WriteString("- " + strings.Join(meta, " | ") + "\n\n")
		sb.WriteString(strings.TrimSpace(e.Content) + "\n\n")
	}

	if len(pinned) > 0 {
		sb.WriteString("## Gepinnte Kern-Entscheidungen\n\n")
		for _, e := range pinned {
			writeEntry(e)
		}
	}

	sections := []struct {
		t     EntryType
		title string
	}{
		{TypeADR, "Architektur-Entscheidungen (ADR)"},
		{TypeAPIContract, "API-Contracts"},
		{TypeConvention, "Konventionen"},
		{TypeGotcha, "Bekannte Fallstricke (Gotchas)"},
		{TypeInfra, "Infrastruktur & Betrieb"},
		{TypeSnippet, "Code-Snippets"},
	}

	for _, sec := range sections {
		items := byType[sec.t]
		if len(items) == 0 {
			continue
		}
		fmt.Fprintf(&sb, "## %s\n\n", sec.title)
		for _, e := range items {
			writeEntry(e)
		}
	}

	return sb.String()
}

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
