package server

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// DirEntry describes a subdirectory in the local folder browser.
type DirEntry struct {
	Name          string   `json:"name"`
	Path          string   `json:"path"`
	IsGitRepo     bool     `json:"isGitRepo"`
	HasHarness    bool     `json:"hasHarness"`
	HasAgentDir   bool     `json:"hasAgentDir"`
	HasClaudeDir  bool     `json:"hasClaudeDir"`
	TechStack     []string `json:"techStack"`
	SuggestedRole string   `json:"suggestedRole,omitempty"`
	Registered    bool     `json:"registered"`
}

// DetectedSolutionGroup groups 2+ sibling Git repositories living under the same parent directory
// (e.g. /home/user/Hosting/{backend,frontend,zenitd,zenit-ui}) for instant 1-Click Multi-Repo setup.
type DetectedSolutionGroup struct {
	Name              string     `json:"name"`
	ParentPath        string     `json:"parentPath"`
	Repos             []DirEntry `json:"repos"`
	SuggestedTopology string     `json:"suggestedTopology"`
	AlreadyRegistered bool       `json:"alreadyRegistered"`
}

func isSameOrWithinPath(candidate, base string) bool {
	if strings.TrimSpace(candidate) == "" || strings.TrimSpace(base) == "" {
		return false
	}
	cleanCand := filepath.Clean(candidate)
	cleanBase := filepath.Clean(base)
	rel, err := filepath.Rel(cleanBase, cleanCand)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func hasSensitiveDirSegment(p string) bool {
	slash := filepath.ToSlash(filepath.Clean(p))
	for _, seg := range strings.Split(slash, "/") {
		switch strings.ToLower(strings.TrimSpace(seg)) {
		case ".zenit-ops", ".ssh":
			return true
		}
	}
	return false
}

func (s *Server) isRestrictedBrowsePath(absPath string) bool {
	clean := filepath.Clean(absPath)
	if config.IsProtectedPath(clean) || hasSensitiveDirSegment(clean) {
		return true
	}
	home, homeErr := os.UserHomeDir()
	if homeErr == nil && strings.TrimSpace(home) != "" {
		cleanHome := filepath.Clean(home)
		if isSameOrWithinPath(clean, filepath.Join(cleanHome, ".zenit-ops")) ||
			isSameOrWithinPath(clean, filepath.Join(cleanHome, ".ssh")) {
			return true
		}
	}
	if s != nil {
		dataDir := strings.TrimSpace(s.deps.DataDir)
		if dataDir == "" && s.deps.Store != nil {
			dataDir = strings.TrimSpace(s.deps.Store.DataDir())
		}
		if dataDir != "" {
			if absDataDir, err := filepath.Abs(dataDir); err == nil {
				cleanData := filepath.Clean(absDataDir)
				if (homeErr != nil || cleanData != filepath.Clean(home)) && isSameOrWithinPath(clean, cleanData) {
					return true
				}
			}
		}
	}
	return false
}

func (s *Server) isRestrictedBrowsePathOrTarget(absPath string) bool {
	if s.isRestrictedBrowsePath(absPath) {
		return true
	}
	if realPath, err := filepath.EvalSymlinks(absPath); err == nil {
		if s.isRestrictedBrowsePath(realPath) {
			return true
		}
	}
	return false
}

func (s *Server) handleFSBrowse(w http.ResponseWriter, r *http.Request) {
	rawPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if rawPath == "" {
		if home, err := os.UserHomeDir(); err == nil {
			rawPath = home
		} else {
			rawPath = "."
		}
	}
	if strings.HasPrefix(rawPath, "~/") || rawPath == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			rawPath = filepath.Join(home, strings.TrimPrefix(rawPath, "~"))
		}
	}
	absPath, err := filepath.Abs(rawPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "ungültiger Pfad: "+err.Error())
		return
	}
	if s.isRestrictedBrowsePath(absPath) {
		writeErr(w, http.StatusForbidden, "Zugriff verweigert: geschütztes Verzeichnis")
		return
	}
	info, err := os.Stat(absPath)
	if err != nil || !info.IsDir() {
		writeErr(w, http.StatusNotFound, "Ordner existiert nicht oder ist nicht lesbar")
		return
	}
	if s.isRestrictedBrowsePathOrTarget(absPath) {
		writeErr(w, http.StatusForbidden, "Zugriff verweigert: geschütztes Verzeichnis")
		return
	}

	registeredPaths := s.registeredWorkspacePaths()
	entries, err := os.ReadDir(absPath)
	if err != nil {
		writeErr(w, http.StatusForbidden, "Ordner nicht lesbar: "+err.Error())
		return
	}

	dirs := make([]DirEntry, 0, 32)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") || name == "node_modules" || name == "AppData" {
			continue
		}
		full := filepath.Join(absPath, name)
		if s.isRestrictedBrowsePathOrTarget(full) {
			continue
		}
		dirs = append(dirs, inspectDirectory(name, full, registeredPaths))
	}

	// Sort git repos first, then alphabetically
	sort.Slice(dirs, func(i, j int) bool {
		if dirs[i].IsGitRepo != dirs[j].IsGitRepo {
			return dirs[i].IsGitRepo
		}
		return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name)
	})

	parent := filepath.Dir(absPath)
	if parent == absPath {
		parent = ""
	}
	currentMeta := inspectDirectory(filepath.Base(absPath), absPath, registeredPaths)

	writeJSON(w, http.StatusOK, map[string]any{
		"currentPath": absPath,
		"parentPath":  parent,
		"current":     currentMeta,
		"directories": dirs,
	})
}

func (s *Server) handleFSScanRepos(w http.ResponseWriter, r *http.Request) {
	registeredPaths := s.registeredWorkspacePaths()
	home, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()

	candidates := []string{cwd}
	if home != "" {
		candidates = append(candidates,
			home,
			filepath.Join(home, "Projects"),
			filepath.Join(home, "projects"),
			filepath.Join(home, "dev"),
			filepath.Join(home, "Dev"),
			filepath.Join(home, "code"),
			filepath.Join(home, "Code"),
			filepath.Join(home, "repos"),
			filepath.Join(home, "Repos"),
			filepath.Join(home, "workspace"),
			filepath.Join(home, "Workspace"),
			filepath.Join(home, "git"),
			filepath.Join(home, "source", "repos"),
			filepath.Join(home, "Documents", "GitHub"),
			filepath.Join(home, "Documents"),
		)
	}

	seen := make(map[string]bool)
	repos := make([]DirEntry, 0, 32)
	const maxScanRepos = 60

	addIfRepo := func(dirPath string) {
		clean := filepath.Clean(dirPath)
		if seen[clean] || s.isRestrictedBrowsePathOrTarget(clean) {
			return
		}
		if _, err := os.Stat(filepath.Join(clean, ".git")); err == nil {
			seen[clean] = true
			repos = append(repos, inspectDirectory(filepath.Base(clean), clean, registeredPaths))
		}
	}

	for _, root := range candidates {
		if strings.TrimSpace(root) == "" || s.isRestrictedBrowsePathOrTarget(root) {
			continue
		}
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			continue
		}
		addIfRepo(root)

		// Scan depth 1 and 2 (skipping hidden / heavy directories)
		l1, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e1 := range l1 {
			if !e1.IsDir() || shouldSkipScanDir(e1.Name()) {
				continue
			}
			p1 := filepath.Join(root, e1.Name())
			if s.isRestrictedBrowsePathOrTarget(p1) {
				continue
			}
			addIfRepo(p1)
			if len(repos) >= maxScanRepos {
				break
			}
			// Depth 2 only if p1 itself wasn't already a git repo
			if !seen[filepath.Clean(p1)] {
				l2, err := os.ReadDir(p1)
				if err != nil {
					continue
				}
				for _, e2 := range l2 {
					if !e2.IsDir() || shouldSkipScanDir(e2.Name()) {
						continue
					}
					p2 := filepath.Join(p1, e2.Name())
					if s.isRestrictedBrowsePathOrTarget(p2) {
						continue
					}
					addIfRepo(p2)
					if len(repos) >= maxScanRepos {
						break
					}
				}
			}
		}
		if len(repos) >= maxScanRepos {
			break
		}
	}

	sort.Slice(repos, func(i, j int) bool {
		if repos[i].Registered != repos[j].Registered {
			return !repos[i].Registered // unregistered first
		}
		return strings.ToLower(repos[i].Name) < strings.ToLower(repos[j].Name)
	})

	solutionGroups := buildDetectedSolutionGroups(repos, home)

	writeJSON(w, http.StatusOK, map[string]any{
		"repos":          repos,
		"solutionGroups": solutionGroups,
	})
}

func buildDetectedSolutionGroups(repos []DirEntry, homeDir string) []DetectedSolutionGroup {
	cleanHome := ""
	if strings.TrimSpace(homeDir) != "" {
		cleanHome = filepath.Clean(homeDir)
	}
	byParent := make(map[string][]DirEntry)
	for _, r := range repos {
		parent := filepath.Clean(filepath.Dir(r.Path))
		if parent == "" || parent == "." || parent == filepath.Dir(parent) {
			continue
		}
		// Never treat $HOME itself as a single multi-repo solution folder
		if cleanHome != "" && parent == cleanHome {
			continue
		}
		byParent[parent] = append(byParent[parent], r)
	}

	groups := make([]DetectedSolutionGroup, 0, len(byParent))
	for parent, members := range byParent {
		if len(members) < 2 {
			continue
		}
		sort.Slice(members, func(i, j int) bool {
			ri, rj := roleSortRank(members[i].SuggestedRole), roleSortRank(members[j].SuggestedRole)
			if ri != rj {
				return ri < rj
			}
			return strings.ToLower(members[i].Name) < strings.ToLower(members[j].Name)
		})
		allRegistered := true
		for _, m := range members {
			if !m.Registered {
				allRegistered = false
				break
			}
		}
		groups = append(groups, DetectedSolutionGroup{
			Name:              filepath.Base(parent),
			ParentPath:        parent,
			Repos:             members,
			SuggestedTopology: "steuerer-hub",
			AlreadyRegistered: allRegistered,
		})
	}

	sort.Slice(groups, func(i, j int) bool {
		if groups[i].AlreadyRegistered != groups[j].AlreadyRegistered {
			return !groups[i].AlreadyRegistered
		}
		if len(groups[i].Repos) != len(groups[j].Repos) {
			return len(groups[i].Repos) > len(groups[j].Repos)
		}
		return strings.ToLower(groups[i].Name) < strings.ToLower(groups[j].Name)
	})
	return groups
}

func roleSortRank(role string) int {
	switch role {
	case "backend":
		return 0
	case "frontend":
		return 1
	case "daemon":
		return 2
	case "ui-lib":
		return 3
	case "worker":
		return 4
	default:
		return 5
	}
}

func inferRepoRole(name string, techStack []string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	norm := strings.NewReplacer("-", "", "_", "", ".", "").Replace(n)
	if strings.Contains(n, "ui-lib") || strings.Contains(n, "-ui") || strings.HasSuffix(norm, "ui") ||
		strings.Contains(n, "design") || strings.Contains(n, "components") {
		return "ui-lib"
	}
	if norm == "zenitd" || strings.HasSuffix(n, "d") && (strings.Contains(n, "zenit") || strings.Contains(n, "node")) ||
		strings.Contains(n, "daemon") || strings.Contains(n, "wings") || strings.Contains(n, "agent") {
		return "daemon"
	}
	if strings.Contains(n, "worker") || strings.Contains(n, "queue") || strings.Contains(n, "job") ||
		strings.Contains(n, "cron") || strings.Contains(n, "billing") {
		return "worker"
	}
	if strings.Contains(n, "front") || strings.Contains(n, "web") || strings.Contains(n, "panel") ||
		strings.Contains(n, "client") || strings.Contains(n, "portal") {
		return "frontend"
	}
	if strings.Contains(n, "back") || strings.Contains(n, "api") || strings.Contains(n, "server") ||
		strings.Contains(n, "core") {
		return "backend"
	}
	for _, t := range techStack {
		switch t {
		case "Angular", "React", "Next.js", "Vue":
			return "frontend"
		case "Go", "Rust", "Python", "Java":
			return "backend"
		}
	}
	return "service"
}

func (s *Server) registeredWorkspacePaths() map[string]bool {
	out := make(map[string]bool)
	for _, ws := range s.deps.Store.ListWorkspaces() {
		out[filepath.Clean(ws.Path)] = true
		for _, l := range ws.Layers {
			if p := resolveWorkspaceLayerPath(ws.Path, l.Path); p != "" {
				out[filepath.Clean(p)] = true
			}
		}
	}
	return out
}

func inspectDirectory(name, full string, registered map[string]bool) DirEntry {
	clean := filepath.Clean(full)
	stack := detectTechStack(clean)
	d := DirEntry{
		Name:          name,
		Path:          clean,
		TechStack:     stack,
		SuggestedRole: inferRepoRole(name, stack),
		Registered:    registered[clean],
	}
	if _, err := os.Stat(filepath.Join(clean, ".git")); err == nil {
		d.IsGitRepo = true
	}
	if _, err := os.Stat(filepath.Join(clean, "AGENTS.md")); err == nil {
		d.HasHarness = true
	}
	if _, err := os.Stat(filepath.Join(clean, ".agent")); err == nil {
		d.HasAgentDir = true
	}
	if _, err := os.Stat(filepath.Join(clean, ".claude")); err == nil {
		d.HasClaudeDir = true
	} else if _, err := os.Stat(filepath.Join(clean, "CLAUDE.md")); err == nil {
		d.HasClaudeDir = true
	}
	return d
}

func detectTechStack(dir string) []string {
	var stack []string
	check := func(file, label string) {
		if _, err := os.Stat(filepath.Join(dir, file)); err == nil {
			stack = append(stack, label)
		}
	}
	check("go.mod", "Go")
	check("angular.json", "Angular")
	check("frontend/angular.json", "Angular")
	check("package.json", "Node.js")
	check("Cargo.toml", "Rust")
	check("pyproject.toml", "Python")
	check("Dockerfile", "Docker")
	if stack == nil {
		return []string{}
	}
	return stack
}

func shouldSkipScanDir(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch strings.ToLower(name) {
	case "node_modules", "vendor", "dist", "build", "target", "appdata", "library", "downloads", "pictures", "videos", "music", "snap", "go":
		return true
	}
	return false
}
