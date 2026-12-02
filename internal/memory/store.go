package memory

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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

// Store persists structured per-workspace long-term memory in <dataDir>/memory/<workspaceId>.json.
type Store struct {
	mu      sync.RWMutex
	dir     string
	entries map[string][]Entry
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
	}
	if err := s.loadAll(); err != nil {
		return nil, err
	}
	return s, nil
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

// Search performs case-insensitive multi-token relevance scoring across Title, Tags, Content, and Type.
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

	s.mu.RLock()
	list := s.entries[wsID]
	type scored struct {
		entry Entry
		score int
	}
	matches := make([]scored, 0, len(list))
	for _, e := range list {
		if ft != "" && e.Type != ft {
			continue
		}
		sc := scoreEntry(e, qLower, tokens)
		if sc <= 0 {
			continue
		}
		matches = append(matches, scored{entry: cloneEntry(e), score: sc})
	}
	s.mu.RUnlock()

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

	s.mu.Lock()
	defer s.mu.Unlock()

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

	s.mu.Lock()
	defer s.mu.Unlock()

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

	s.mu.Lock()
	defer s.mu.Unlock()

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

	s.mu.Lock()
	defer s.mu.Unlock()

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
	_ = config.EnsureAgentDirMigrated(cleanPath)

	entries := s.List(wsID, "")
	md := renderMarkdownDocument(entries)
	_, err = config.WriteMemory(wsID, cleanPath, md)
	return err
}

// RenderRelevantPromptBlock formats a compact prompt section containing ALL pinned entries
// plus top relevance-scored non-pinned entries matching ticketQuery up to maxChars (default 3000).
func (s *Store) RenderRelevantPromptBlock(workspaceID, ticketQuery string, maxChars int) string {
	wsID, err := validateWorkspaceID(workspaceID)
	if err != nil {
		return ""
	}
	if maxChars <= 0 {
		maxChars = defaultPromptMaxChars
	}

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

	type scoredEntry struct {
		entry Entry
		score int
	}

	var pinned []scoredEntry
	var unpinned []scoredEntry

	for _, e := range list {
		sc := 0
		if q != "" {
			sc = scoreEntry(e, qLower, tokens)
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
	var sb strings.Builder
	sb.WriteString(header)
	usedRunes := utf8.RuneCountInString(header)

	// Always include every pinned entry.
	for _, item := range pinned {
		line := formatPromptEntryLine(item.entry)
		sb.WriteString(line)
		usedRunes += utf8.RuneCountInString(line)
	}

	// Fill remaining budget with top relevance-scored non-pinned entries.
	for _, item := range unpinned {
		remaining := maxChars - usedRunes
		if remaining <= 0 {
			break
		}
		line := formatPromptEntryLine(item.entry)
		lineRunes := utf8.RuneCountInString(line)
		if lineRunes <= remaining {
			sb.WriteString(line)
			usedRunes += lineRunes
			continue
		}
		// If enough budget remains for a meaningful truncated line, include a compact excerpt.
		if remaining >= 100 {
			truncated := strings.TrimRight(truncateRunes(line, remaining-4), " \t\r\n") + "...\n"
			if utf8.RuneCountInString(truncated) <= remaining {
				sb.WriteString(truncated)
				usedRunes += utf8.RuneCountInString(truncated)
			}
		}
		break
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

	s.mu.Lock()
	defer s.mu.Unlock()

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
		raw, err := os.ReadFile(filepath.Join(s.dir, de.Name()))
		if err != nil {
			return fmt.Errorf("read memory file %s: %w", de.Name(), err)
		}
		entries, err := parseWorkspaceFile(wsID, raw)
		if err != nil {
			return fmt.Errorf("parse memory file %s: %w", de.Name(), err)
		}
		s.entries[wsID] = entries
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

	targetPath := filepath.Join(s.dir, workspaceID+".json")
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
	return nil
}

// --- Scoring, sorting & formatting helpers ---

func scoreEntry(e Entry, queryLower string, tokens []string) int {
	titleLower := strings.ToLower(e.Title)
	contentLower := strings.ToLower(e.Content)
	typeLower := strings.ToLower(string(e.Type))
	sourceLower := strings.ToLower(e.Source)
	tagsLower := make([]string, len(e.Tags))
	for i, tag := range e.Tags {
		tagsLower[i] = strings.ToLower(tag)
	}

	score := 0

	// Phrase matches give strong signal when the query contains multiple tokens.
	if queryLower != "" {
		if strings.Contains(titleLower, queryLower) {
			score += 12
		}
		if strings.Contains(contentLower, queryLower) {
			score += 6
		}
	}

	matchedTokens := 0
	for _, tok := range tokens {
		tokScore := 0

		if strings.Contains(titleLower, tok) {
			tokScore += 8
			if containsWord(titleLower, tok) {
				tokScore += 3
			}
		}

		for _, tag := range tagsLower {
			if tag == tok {
				tokScore += 10
				break
			}
			if strings.Contains(tag, tok) {
				tokScore += 5
				break
			}
		}

		if typeLower == tok {
			tokScore += 6
		} else if strings.Contains(typeLower, tok) {
			tokScore += 3
		}

		if strings.Contains(contentLower, tok) {
			count := strings.Count(contentLower, tok)
			if count > 4 {
				count = 4
			}
			tokScore += 3 + (count - 1)
		}

		if sourceLower != "" && strings.Contains(sourceLower, tok) {
			tokScore += 1
		}

		if tokScore > 0 {
			matchedTokens++
			score += tokScore
		}
	}

	if len(tokens) > 1 && matchedTokens == len(tokens) {
		score += 10
	}

	if score > 0 && e.Pinned {
		score += 2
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

	// Drop 1-char noise tokens when longer tokens exist.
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
