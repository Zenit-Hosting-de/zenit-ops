package repochats

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func (m *Manager) ensureWorkspaceChatsLocked(ws config.Workspace) []string {
	m.ensureLoadedLocked(ws.ID)
	wsMap := m.sessions[ws.ID]
	if wsMap == nil {
		wsMap = make(map[string]*Session)
		m.sessions[ws.ID] = wsMap
	}

	now := time.Now().UTC()
	changed := false
	ordered := make([]string, 0, max(1, len(ws.Layers)))

	if len(ws.Layers) > 0 {
		for _, l := range ws.Layers {
			lid := strings.TrimSpace(l.ID)
			if lid == "" {
				continue
			}
			ordered = append(ordered, lid)

			repoName := strings.TrimSpace(l.Name)
			if repoName == "" {
				repoName = lid
			}
			repoPath := resolveLayerChatPath(ws, l)
			role := strings.TrimSpace(l.Role)
			if role == "" {
				role = "repo"
			}
			readOnly := isReadOnlyLayer(l)
			defProvider := firstNonEmpty(l.Provider, ws.DefaultProvider, defaultFallbackProvID)
			defModel := strings.TrimSpace(l.Model)
			defEffort := strings.TrimSpace(l.Effort)

			existing, ok := wsMap[lid]
			if !ok || existing == nil {
				s := &Session{
					ID:          newID("rchat"),
					WorkspaceID: ws.ID,
					LayerID:     lid,
					RepoName:    repoName,
					RepoPath:    repoPath,
					Role:        role,
					ReadOnly:    readOnly,
					Provider:    defProvider,
					Model:       defModel,
					Effort:      defEffort,
					Status:      StatusIdle,
					Messages:    []Message{},
					CreatedAt:   now,
					UpdatedAt:   now,
				}
				s.ResumeCommand = m.buildResumeCommand(s.Provider, s.RepoPath, s.ProviderSessionID, s.Model, s.Effort)
				wsMap[lid] = s
				changed = true
				continue
			}

			if syncSessionMetadata(existing, repoName, repoPath, role, readOnly, defProvider, defModel, defEffort, m) {
				existing.UpdatedAt = now
				changed = true
			}
		}
	} else {
		lid := defaultSingleLayerID
		ordered = append(ordered, lid)

		repoName := strings.TrimSpace(ws.Name)
		if repoName == "" && strings.TrimSpace(ws.Path) != "" {
			repoName = filepath.Base(ws.Path)
		}
		if repoName == "" {
			repoName = "Workspace"
		}
		repoPath := strings.TrimSpace(ws.Path)
		defProvider := firstNonEmpty(ws.DefaultProvider, defaultFallbackProvID)

		existing, ok := wsMap[lid]
		if !ok || existing == nil {
			s := &Session{
				ID:          newID("rchat"),
				WorkspaceID: ws.ID,
				LayerID:     lid,
				RepoName:    repoName,
				RepoPath:    repoPath,
				Role:        defaultSingleLayerRole,
				ReadOnly:    false,
				Provider:    defProvider,
				Status:      StatusIdle,
				Messages:    []Message{},
				CreatedAt:   now,
				UpdatedAt:   now,
			}
			s.ResumeCommand = m.buildResumeCommand(s.Provider, s.RepoPath, s.ProviderSessionID, s.Model, s.Effort)
			wsMap[lid] = s
			changed = true
		} else if syncSessionMetadata(existing, repoName, repoPath, defaultSingleLayerRole, false, defProvider, "", "", m) {
			existing.UpdatedAt = now
			changed = true
		}
	}

	m.layerOrder[ws.ID] = append([]string(nil), ordered...)
	if changed {
		_ = m.saveWorkspaceLocked(ws.ID)
	}
	return ordered
}

func syncSessionMetadata(
	s *Session,
	repoName, repoPath, role string,
	readOnly bool,
	defProvider, defModel, defEffort string,
	m *Manager,
) bool {
	changed := false
	if s.RepoName != repoName {
		s.RepoName = repoName
		changed = true
	}
	if s.RepoPath != repoPath {
		s.RepoPath = repoPath
		changed = true
	}
	if s.Role != role {
		s.Role = role
		changed = true
	}
	if s.ReadOnly != readOnly {
		s.ReadOnly = readOnly
		changed = true
	}
	if s.Messages == nil {
		s.Messages = []Message{}
		changed = true
	}
	if s.Status == "" {
		s.Status = StatusIdle
		changed = true
	}
	// Propagate config defaults while the session has no active conversation yet.
	isFresh := len(s.Messages) == 0 && strings.TrimSpace(s.ProviderSessionID) == ""
	if s.Provider == "" || (isFresh && s.Provider != defProvider) {
		s.Provider = defProvider
		changed = true
	}
	if isFresh && defModel != "" && s.Model != defModel {
		s.Model = defModel
		changed = true
	}
	if isFresh && defEffort != "" && s.Effort != defEffort {
		s.Effort = defEffort
		changed = true
	}
	resume := m.buildResumeCommand(s.Provider, s.RepoPath, s.ProviderSessionID, s.Model, s.Effort)
	if s.ResumeCommand != resume {
		s.ResumeCommand = resume
		changed = true
	}
	return changed
}

func (m *Manager) ensureLoadedLocked(workspaceID string) {
	if m.loaded[workspaceID] {
		return
	}
	m.loaded[workspaceID] = true
	if m.sessions[workspaceID] == nil {
		m.sessions[workspaceID] = make(map[string]*Session)
	}
	if m.dataDir == "" {
		return
	}

	path := m.storeFilePath(workspaceID)
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}

	var loadedSessions []*Session
	var wrapper workspaceStoreFile
	if err := json.Unmarshal(raw, &wrapper); err == nil && wrapper.Sessions != nil {
		loadedSessions = wrapper.Sessions
	} else {
		var rawList []*Session
		if err := json.Unmarshal(raw, &rawList); err == nil {
			loadedSessions = rawList
		}
	}

	order := make([]string, 0, len(loadedSessions))
	needsSave := false
	for _, s := range loadedSessions {
		if s == nil {
			continue
		}
		lid := strings.TrimSpace(s.LayerID)
		if lid == "" {
			continue
		}
		s.LayerID = lid
		if s.WorkspaceID == "" {
			s.WorkspaceID = workspaceID
		}
		if s.ID == "" {
			s.ID = newID("rchat")
		}
		if s.Messages == nil {
			s.Messages = []Message{}
		}
		for mi := range s.Messages {
			if len(s.Messages[mi].Questions) > 0 {
				s.Messages[mi].Questions = cloneQuestions(s.Messages[mi].Questions)
			}
		}
		if len(s.PendingQuestions) > 0 {
			s.PendingQuestions = cloneQuestions(s.PendingQuestions)
		}
		// Normalize stale RUNNING status left behind by a prior crash/restart.
		if s.Status == StatusRunning || s.Status == "" {
			if s.Status == StatusRunning {
				needsSave = true
			}
			s.Status = StatusIdle
			s.ActiveMessageID = ""
		}
		s.ResumeCommand = m.buildResumeCommand(s.Provider, s.RepoPath, s.ProviderSessionID, s.Model, s.Effort)
		m.sessions[workspaceID][lid] = s
		order = append(order, lid)
	}
	if len(order) > 0 && len(m.layerOrder[workspaceID]) == 0 {
		m.layerOrder[workspaceID] = order
	}
	if needsSave {
		_ = m.saveWorkspaceLocked(workspaceID)
	}
}

func (m *Manager) saveWorkspaceLocked(workspaceID string) error {
	if m.dataDir == "" {
		return nil
	}
	wsMap := m.sessions[workspaceID]
	order := m.orderedLayerIDsLocked(workspaceID)

	list := make([]*Session, 0, len(order))
	for _, lid := range order {
		if s, ok := wsMap[lid]; ok && s != nil {
			cp := cloneSession(s)
			list = append(list, &cp)
		}
	}

	payload := workspaceStoreFile{
		WorkspaceID: workspaceID,
		UpdatedAt:   time.Now().UTC(),
		Sessions:    list,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(m.storeFilePath(workspaceID), raw)
}

func (m *Manager) storeFilePath(workspaceID string) string {
	return filepath.Join(m.dataDir, "repochats", sanitizeID(workspaceID)+".json")
}

func (m *Manager) orderedLayerIDsLocked(workspaceID string) []string {
	wsMap := m.sessions[workspaceID]
	if len(wsMap) == 0 {
		return []string{}
	}
	seen := make(map[string]bool, len(wsMap))
	out := make([]string, 0, len(wsMap))
	for _, lid := range m.layerOrder[workspaceID] {
		if _, ok := wsMap[lid]; ok && !seen[lid] {
			seen[lid] = true
			out = append(out, lid)
		}
	}
	var extras []string
	for lid := range wsMap {
		if !seen[lid] {
			extras = append(extras, lid)
		}
	}
	sort.Strings(extras)
	return append(out, extras...)
}

func (m *Manager) snapshotOrderedLocked(workspaceID string, order []string) []Session {
	wsMap := m.sessions[workspaceID]
	out := make([]Session, 0, len(order))
	for _, lid := range order {
		if s, ok := wsMap[lid]; ok && s != nil {
			out = append(out, cloneSession(s))
		}
	}
	return out
}

func (m *Manager) publish(ev bus.Event) {
	if m == nil || m.bus == nil {
		return
	}
	m.bus.Publish(ev)
}
