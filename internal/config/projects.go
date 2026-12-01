package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ProjectBlueprintSchemaVersion identifies the portable Zenit Ops project blueprint format.
const ProjectBlueprintSchemaVersion = "zenit-ops.project-blueprint/v1"

// ProjectMetaPatch describes a partial update to durable workspace metadata.
type ProjectMetaPatch struct {
	Description *string   `json:"description,omitempty"`
	Tags        *[]string `json:"tags,omitempty"`
	Pinned      *bool     `json:"pinned,omitempty"`
	Archived    *bool     `json:"archived,omitempty"`
	Group       *string   `json:"group,omitempty"`
}

// ProjectBlueprintWorkspace is the portable subset of a Workspace exported in a blueprint.
type ProjectBlueprintWorkspace struct {
	Name            string        `json:"name"`
	Path            string        `json:"path"`
	Group           string        `json:"group"`
	Description     string        `json:"description,omitempty"`
	Tags            []string      `json:"tags,omitempty"`
	Pinned          bool          `json:"pinned,omitempty"`
	DefaultProvider string        `json:"defaultProvider,omitempty"`
	SSHGroups       []string      `json:"sshGroups,omitempty"`
	Layers          []LayerConfig `json:"layers,omitempty"`
	Policy          *PolicyConfig `json:"policy,omitempty"`
}

// ProjectBlueprint bundles a workspace's full configuration and optional memory entries
// for backup, migration, and reproducible multi-repo project sharing.
type ProjectBlueprint struct {
	SchemaVersion string                    `json:"schemaVersion"`
	ExportedAt    time.Time                 `json:"exportedAt"`
	Workspace     ProjectBlueprintWorkspace `json:"workspace"`
	MemoryEntries any                       `json:"memoryEntries,omitempty"`
}

// UpdateWorkspaceMeta updates durable project metadata fields and persists config.json atomically.
func (s *Store) UpdateWorkspaceMeta(id string, patch ProjectMetaPatch) (Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.cfg.Workspaces {
		if s.cfg.Workspaces[i].ID != id {
			continue
		}
		prev := s.cfg.Workspaces[i]
		ws := prev

		if patch.Description != nil {
			ws.Description = strings.TrimSpace(*patch.Description)
		}
		if patch.Tags != nil {
			ws.Tags = cleanStringList(*patch.Tags)
		}
		if patch.Pinned != nil {
			ws.Pinned = *patch.Pinned
		}
		if patch.Archived != nil {
			ws.Archived = *patch.Archived
		}
		if patch.Group != nil {
			if g := strings.TrimSpace(*patch.Group); g != "" {
				ws.Group = g
			}
		}
		ws.UpdatedAt = time.Now().UTC()

		s.cfg.Workspaces[i] = ws
		if err := s.saveLocked(); err != nil {
			s.cfg.Workspaces[i] = prev
			return Workspace{}, err
		}
		return enrichWorkspace(s.cfg.Workspaces[i]), nil
	}
	return Workspace{}, errors.New("workspace not found")
}

// ExportBlueprint builds a self-contained ProjectBlueprint snapshot for a workspace.
func (s *Store) ExportBlueprint(workspaceID string) (ProjectBlueprint, error) {
	ws, ok := s.GetWorkspace(workspaceID)
	if !ok {
		return ProjectBlueprint{}, errors.New("workspace not found")
	}

	var polCopy *PolicyConfig
	if ws.Policy != nil {
		norm := NormalizePolicy(*ws.Policy)
		norm.ProtectedPaths = append([]string(nil), norm.ProtectedPaths...)
		norm.BlockedCommands = append([]string(nil), norm.BlockedCommands...)
		norm.CustomRules = append([]RuleItem(nil), norm.CustomRules...)
		polCopy = &norm
	} else {
		def := DefaultPolicy()
		polCopy = &def
	}

	layersCopy := cloneLayerConfigs(ws.Layers)

	return ProjectBlueprint{
		SchemaVersion: ProjectBlueprintSchemaVersion,
		ExportedAt:    time.Now().UTC(),
		Workspace: ProjectBlueprintWorkspace{
			Name:            ws.Name,
			Path:            ws.Path,
			Group:           ws.Group,
			Description:     ws.Description,
			Tags:            cleanStringList(ws.Tags),
			Pinned:          ws.Pinned,
			DefaultProvider: ws.DefaultProvider,
			SSHGroups:       cleanStringList(ws.SSHGroups),
			Layers:          layersCopy,
			Policy:          polCopy,
		},
	}, nil
}

// SaveBackupSnapshot atomically writes a timestamped blueprint snapshot to
// <dataDir>/backups/<workspaceID>.json with 0600 permissions.
func (s *Store) SaveBackupSnapshot(workspaceID string, bp ProjectBlueprint) (string, error) {
	safeID, err := sanitizeBackupWorkspaceID(workspaceID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(bp.SchemaVersion) == "" {
		bp.SchemaVersion = ProjectBlueprintSchemaVersion
	}
	if bp.ExportedAt.IsZero() {
		bp.ExportedAt = time.Now().UTC()
	}

	backupDir := filepath.Join(s.dataDir, "backups")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return "", fmt.Errorf("create backups dir: %w", err)
	}

	raw, err := json.MarshalIndent(bp, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal blueprint snapshot: %w", err)
	}

	targetPath := filepath.Join(backupDir, safeID+".json")
	tmpFile, err := os.CreateTemp(backupDir, safeID+".*.tmp")
	if err != nil {
		return "", fmt.Errorf("create temp backup file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return "", fmt.Errorf("chmod temp backup file: %w", err)
	}
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		return "", fmt.Errorf("write temp backup file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return "", fmt.Errorf("close temp backup file: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return "", fmt.Errorf("rename backup snapshot: %w", err)
	}
	cleanupTmp = false
	return targetPath, nil
}

// ImportBlueprint creates a new single-repo or multi-repo solution workspace from a blueprint,
// applying Description, Tags, Pinned, SSHGroups, Layers, and Policy in one atomic config save.
// It strictly validates paths and NEVER touches .claude/ or CLAUDE.md.
func (s *Store) ImportBlueprint(bp ProjectBlueprint) (Workspace, error) {
	bw := bp.Workspace
	rawRoot := strings.TrimSpace(bw.Path)
	if rawRoot == "" && len(bw.Layers) > 0 {
		rawRoot = strings.TrimSpace(bw.Layers[0].Path)
	}
	if rawRoot == "" {
		return Workspace{}, errors.New("workspace path is required")
	}
	if isProtectedBlueprintPath(rawRoot) {
		return Workspace{}, ErrProtectedPath
	}

	absRoot, err := filepath.Abs(expandHome(rawRoot))
	if err != nil {
		return Workspace{}, fmt.Errorf("invalid workspace path: %w", err)
	}
	if isProtectedBlueprintPath(absRoot) {
		return Workspace{}, ErrProtectedPath
	}

	info, err := os.Stat(absRoot)
	if err != nil {
		return Workspace{}, fmt.Errorf("workspace path not accessible: %w", err)
	}
	if !info.IsDir() {
		return Workspace{}, errors.New("workspace path must be a directory")
	}

	isSolution := len(bw.Layers) > 0
	normalizedLayers := []LayerConfig{}
	if isSolution {
		normalizedLayers, err = normalizeBlueprintLayers(absRoot, bw.Layers)
		if err != nil {
			return Workspace{}, err
		}
	}

	name := strings.TrimSpace(bw.Name)
	if name == "" {
		name = filepath.Base(absRoot)
	}
	group := strings.TrimSpace(bw.Group)
	if group == "" {
		if isSolution {
			group = "Solutions"
		} else {
			group = "Default"
		}
	}

	var pol PolicyConfig
	if bw.Policy != nil {
		pol = NormalizePolicy(*bw.Policy)
	} else {
		pol = DefaultPolicy()
	}

	now := time.Now().UTC()

	s.mu.Lock()
	defaultProvider := strings.TrimSpace(bw.DefaultProvider)
	if defaultProvider == "" {
		defaultProvider = s.cfg.DefaultProvider
	}

	polCopy := pol
	ws := Workspace{
		ID:              newID("ws"),
		Name:            name,
		Path:            absRoot,
		Group:           group,
		Description:     strings.TrimSpace(bw.Description),
		Tags:            cleanStringList(bw.Tags),
		Pinned:          bw.Pinned,
		Archived:        false,
		DefaultProvider: defaultProvider,
		CreatedAt:       now,
		UpdatedAt:       now,
		SSHGroups:       cleanStringList(bw.SSHGroups),
		Layers:          normalizedLayers,
		Policy:          &polCopy,
	}

	prevLen := len(s.cfg.Workspaces)
	s.cfg.Workspaces = append(s.cfg.Workspaces, ws)
	if err := s.saveLocked(); err != nil {
		s.cfg.Workspaces = s.cfg.Workspaces[:prevLen]
		s.mu.Unlock()
		return Workspace{}, err
	}
	s.mu.Unlock()

	// Only sync .agents/rules/10-zenit-ops-policies.md if .agents/rules already exists.
	// SyncPolicyRuleFile never touches .claude/ or CLAUDE.md.
	_ = SyncPolicyRuleFile(ws.Path, polCopy)

	return enrichWorkspace(ws), nil
}

func normalizeBlueprintLayers(absRoot string, layers []LayerConfig) ([]LayerConfig, error) {
	seen := make(map[string]bool, len(layers))
	normalized := make([]LayerConfig, 0, len(layers))

	for _, l := range layers {
		l.ID = strings.TrimSpace(l.ID)
		if l.ID == "" {
			return nil, errors.New("layer id is required")
		}
		if seen[l.ID] {
			return nil, fmt.Errorf("duplicate layer id: %s", l.ID)
		}
		seen[l.ID] = true

		l.Name = strings.TrimSpace(l.Name)
		if l.Name == "" {
			l.Name = l.ID
		}
		l.Role = strings.TrimSpace(l.Role)
		l.RolePrompt = strings.TrimSpace(l.RolePrompt)
		l.Provider = strings.TrimSpace(l.Provider)
		l.Model = strings.TrimSpace(l.Model)
		l.PostHook = strings.TrimSpace(l.PostHook)
		l.ContractFile = strings.TrimSpace(l.ContractFile)
		l.AutoBranchPrefix = strings.TrimSpace(l.AutoBranchPrefix)

		rawPath := strings.TrimSpace(l.Path)
		if isProtectedBlueprintPath(l.ContractFile) || isProtectedBlueprintPath(rawPath) {
			return nil, ErrProtectedPath
		}

		if rawPath == "" {
			l.Path = absRoot
		} else {
			expanded := expandHome(rawPath)
			candidate := expanded
			if !filepath.IsAbs(candidate) {
				joined := filepath.Join(absRoot, candidate)
				if st, err := os.Stat(joined); err == nil {
					if !st.IsDir() {
						return nil, fmt.Errorf("layer %s path must be a directory: %s", l.ID, joined)
					}
					candidate = joined
				} else {
					candidate = filepath.Clean(expanded)
				}
			} else {
				candidate = filepath.Clean(candidate)
				if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
					return nil, fmt.Errorf("layer %s path must be a directory: %s", l.ID, candidate)
				}
			}
			if isProtectedBlueprintPath(candidate) {
				return nil, ErrProtectedPath
			}
			l.Path = candidate
		}

		if l.MaxHops <= 0 {
			l.MaxHops = 2
		}
		if l.Triggers == nil {
			l.Triggers = []string{}
		} else {
			l.Triggers = cleanStringList(l.Triggers)
		}
		if l.CanRequest == nil {
			l.CanRequest = []string{}
		} else {
			l.CanRequest = cleanStringList(l.CanRequest)
		}
		l.WatchPatterns = cleanStringList(l.WatchPatterns)
		l.SSHGroups = cleanStringList(l.SSHGroups)

		normalized = append(normalized, l)
	}
	return normalized, nil
}

func isProtectedBlueprintPath(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	if IsProtectedClaudePath(p) {
		return true
	}
	clean := strings.ToLower(filepath.ToSlash(filepath.Clean(strings.TrimSpace(p))))
	return strings.HasSuffix(clean, "/.claude")
}

func cloneLayerConfigs(in []LayerConfig) []LayerConfig {
	out := make([]LayerConfig, len(in))
	for i, l := range in {
		cp := l
		cp.WatchPatterns = append([]string(nil), l.WatchPatterns...)
		cp.SSHGroups = append([]string(nil), l.SSHGroups...)
		cp.Triggers = append([]string(nil), l.Triggers...)
		cp.CanRequest = append([]string(nil), l.CanRequest...)
		out[i] = cp
	}
	return out
}

func sanitizeBackupWorkspaceID(workspaceID string) (string, error) {
	id := strings.TrimSpace(workspaceID)
	if id == "" {
		return "", errors.New("workspace id is required")
	}
	base := filepath.Base(id)
	if base != id || base == "." || base == ".." || strings.ContainsAny(base, `/\`) {
		return "", fmt.Errorf("invalid workspace id: %q", workspaceID)
	}
	return base, nil
}
