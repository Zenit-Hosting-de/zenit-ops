package memory

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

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
