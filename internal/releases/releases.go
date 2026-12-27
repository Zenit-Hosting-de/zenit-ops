package releases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

const maxReleasesStoreBytes = 4 << 20 // 4 MiB

// ChecklistItem represents a single verification item for a release.
type ChecklistItem struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Done  bool   `json:"done"`
}

// ReleasePlan combines git tags, commits since the latest tag, a generated changelog draft,
// and a persistent release readiness checklist.
type ReleasePlan struct {
	WorkspaceID   string              `json:"workspaceId"`
	WorkspaceName string              `json:"workspaceName"`
	LatestTag     string              `json:"latestTag"`
	Tags          []string            `json:"tags"`
	SuggestedNext string              `json:"suggestedNext"`
	Commits       []gitops.CommitInfo `json:"commits"`
	DraftMarkdown string              `json:"draftMarkdown"`
	Checklist     []ChecklistItem     `json:"checklist"`
}

// Planner defines the extensible Release Planning module interface.
type Planner interface {
	Plan(ctx context.Context, workspaceID, workspaceName, repoPath string) (*ReleasePlan, error)
	UpdateChecklist(workspaceID string, items []ChecklistItem) ([]ChecklistItem, error)
	BuildRefinePrompt(plan *ReleasePlan) string
}

// Service implements Planner with persistent per-workspace checklists in ~/.zenit-ops/releases.json.
type Service struct {
	mu         sync.RWMutex
	storePath  string
	checklists map[string][]ChecklistItem
}

// NewService creates a Release Planning service backed by dataDir/releases.json.
func NewService(dataDir string) (*Service, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	s := &Service{
		storePath:  filepath.Join(dataDir, "releases.json"),
		checklists: make(map[string][]ChecklistItem),
	}
	if err := s.load(); err != nil {
		return nil, fmt.Errorf("releases: load %s: %w", s.storePath, err)
	}
	return s, nil
}

func cloneChecklist(items []ChecklistItem) []ChecklistItem {
	out := make([]ChecklistItem, len(items))
	copy(out, items)
	return out
}

func (s *Service) load() error {
	f, err := os.Open(s.storePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("releases store path is a directory: %s", s.storePath)
	}
	if info.Size() > maxReleasesStoreBytes {
		return fmt.Errorf("releases store exceeds max size of %d bytes", maxReleasesStoreBytes)
	}

	raw, err := io.ReadAll(io.LimitReader(f, maxReleasesStoreBytes+1))
	if err != nil {
		return err
	}
	if int64(len(raw)) > maxReleasesStoreBytes {
		return fmt.Errorf("releases store exceeds max size of %d bytes", maxReleasesStoreBytes)
	}

	var data map[string][]ChecklistItem
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}
	if data != nil {
		s.checklists = data
	}
	return nil
}

func (s *Service) saveLocked() error {
	raw, err := json.MarshalIndent(s.checklists, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomicWithDir(s.storePath, raw, 0o700, 0o600)
}

func defaultChecklist() []ChecklistItem {
	return []ChecklistItem{
		{ID: "tests", Label: "Unit- & Integrationstests vollständig grün", Done: false},
		{ID: "contracts", Label: "CONTRACTS.md & Breaking Changes geprüft", Done: false},
		{ID: "changelog", Label: "Release-Notes & Changelog finalisiert", Done: false},
		{ID: "version", Label: "Versionsnummer & Git-Tag vorbereitet", Done: false},
		{ID: "rollback", Label: "Rollback- & Deployment-Strategie verifiziert", Done: false},
	}
}

// Plan inspects git tags and commits since the latest tag and builds a release draft.
func (s *Service) Plan(ctx context.Context, workspaceID, workspaceName, repoPath string) (*ReleasePlan, error) {
	tags, _ := gitops.ListTags(ctx, repoPath)
	latestTag := ""
	if len(tags) > 0 {
		latestTag = tags[0]
	}

	commits, err := gitops.CommitsSince(ctx, repoPath, latestTag, 100)
	if err != nil {
		commits = []gitops.CommitInfo{}
	}

	nextVer := suggestNextVersion(latestTag, commits)
	draft := GenerateDraftMarkdown(workspaceName, latestTag, nextVer, commits)

	s.mu.RLock()
	var items []ChecklistItem
	if existing, ok := s.checklists[workspaceID]; ok && len(existing) > 0 {
		items = cloneChecklist(existing)
	}
	s.mu.RUnlock()
	if len(items) == 0 {
		items = defaultChecklist()
	}

	return &ReleasePlan{
		WorkspaceID:   workspaceID,
		WorkspaceName: workspaceName,
		LatestTag:     latestTag,
		Tags:          tags,
		SuggestedNext: nextVer,
		Commits:       commits,
		DraftMarkdown: draft,
		Checklist:     items,
	}, nil
}

// UpdateChecklist persists checklist item states for a workspace.
func (s *Service) UpdateChecklist(workspaceID string, items []ChecklistItem) ([]ChecklistItem, error) {
	stored := cloneChecklist(items)

	s.mu.Lock()
	defer s.mu.Unlock()
	prev, hadPrev := s.checklists[workspaceID]
	s.checklists[workspaceID] = stored
	if err := s.saveLocked(); err != nil {
		if hadPrev {
			s.checklists[workspaceID] = prev
		} else {
			delete(s.checklists, workspaceID)
		}
		return nil, err
	}
	return cloneChecklist(stored), nil
}

// BuildRefinePrompt constructs an AI prompt to polish raw changelog notes.
func (s *Service) BuildRefinePrompt(plan *ReleasePlan) string {
	return fmt.Sprintf(
		"Verfeinere den folgenden Release-Notes-Entwurf für %s (Version %s, Basis-Tag: %s). "+
			"Gruppiere sauber nach Highlights, Features, Bugfixes und Breaking Changes, halte den Ton prägnant auf Deutsch und gib fertiges Markdown aus:\n\n%s",
		plan.WorkspaceName, plan.SuggestedNext, plan.LatestTag, plan.DraftMarkdown,
	)
}

// GenerateDraftMarkdown groups conventional commits (including Breaking Changes and Security fixes)
// into a structured Markdown changelog draft.
func GenerateDraftMarkdown(name, latestTag, nextVersion string, commits []gitops.CommitInfo) string {
	var breaking, features, fixes, security, refactors, docs, other []gitops.CommitInfo
	for _, c := range commits {
		pc := parseCommit(c)
		switch {
		case pc.breaking:
			breaking = append(breaking, c)
		case pc.security:
			security = append(security, c)
		case pc.typ == "feat" || pc.typ == "feature":
			features = append(features, c)
		case pc.typ == "fix" || pc.typ == "bugfix" || pc.typ == "hotfix":
			fixes = append(fixes, c)
		case pc.typ == "refactor" || pc.typ == "perf" || pc.typ == "performance":
			refactors = append(refactors, c)
		case pc.typ == "docs" || pc.typ == "doc":
			docs = append(docs, c)
		default:
			other = append(other, c)
		}
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "## %s — Release %s (%s)\n\n", name, nextVersion, time.Now().Format("2006-01-02"))
	if latestTag != "" {
		fmt.Fprintf(&sb, "_Änderungen seit `%s` (%d Commits)_\n\n", latestTag, len(commits))
	} else {
		fmt.Fprintf(&sb, "_Initiales Release (%d Commits)_\n\n", len(commits))
	}

	writeGroup := func(title string, list []gitops.CommitInfo) {
		if len(list) == 0 {
			return
		}
		fmt.Fprintf(&sb, "### %s\n", title)
		for _, c := range list {
			fmt.Fprintf(&sb, "- %s (`%s`, %s)\n", c.Subject, c.Short, c.Author)
		}
		sb.WriteString("\n")
	}

	writeGroup("Breaking Changes", breaking)
	writeGroup("Neue Features", features)
	writeGroup("Fehlerbehebungen", fixes)
	writeGroup("Sicherheit", security)
	writeGroup("Refactoring & Performance", refactors)
	writeGroup("Dokumentation", docs)
	writeGroup("Sonstige Änderungen", other)

	if len(commits) == 0 {
		sb.WriteString("_Keine neuen Commits seit dem letzten Tag gefunden._\n")
	}

	return sb.String()
}

func suggestNextVersion(latestTag string, commits []gitops.CommitInfo) string {
	if latestTag == "" {
		return "v0.1.0"
	}
	trimmed := strings.TrimPrefix(latestTag, "v")
	var maj, min, patch int
	if _, err := fmt.Sscanf(trimmed, "%d.%d.%d", &maj, &min, &patch); err != nil {
		return latestTag + "-next"
	}
	hasFeat := false
	hasBreaking := false
	for _, c := range commits {
		pc := parseCommit(c)
		if pc.breaking {
			hasBreaking = true
		} else if pc.typ == "feat" || pc.typ == "feature" {
			hasFeat = true
		}
	}
	switch {
	case hasBreaking:
		maj++
		min = 0
		patch = 0
	case hasFeat:
		min++
		patch = 0
	default:
		patch++
	}
	return fmt.Sprintf("v%d.%d.%d", maj, min, patch)
}
