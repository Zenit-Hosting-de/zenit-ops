package server

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DirEntry describes a subdirectory in the local folder browser.
type DirEntry struct {
	Name         string   `json:"name"`
	Path         string   `json:"path"`
	IsGitRepo    bool     `json:"isGitRepo"`
	HasHarness   bool     `json:"hasHarness"`
	HasAgentDir  bool     `json:"hasAgentDir"`
	HasClaudeDir bool     `json:"hasClaudeDir"`
	TechStack    []string `json:"techStack"`
	Registered   bool     `json:"registered"`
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
	info, err := os.Stat(absPath)
	if err != nil || !info.IsDir() {
		writeErr(w, http.StatusNotFound, "Ordner existiert nicht oder ist nicht lesbar")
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
	repos := make([]DirEntry, 0, 24)

	addIfRepo := func(dirPath string) {
		clean := filepath.Clean(dirPath)
		if seen[clean] {
			return
		}
		if _, err := os.Stat(filepath.Join(clean, ".git")); err == nil {
			seen[clean] = true
			repos = append(repos, inspectDirectory(filepath.Base(clean), clean, registeredPaths))
		}
	}

	for _, root := range candidates {
		if strings.TrimSpace(root) == "" {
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
			addIfRepo(p1)
			if len(repos) >= 40 {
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
					addIfRepo(filepath.Join(p1, e2.Name()))
					if len(repos) >= 40 {
						break
					}
				}
			}
		}
		if len(repos) >= 40 {
			break
		}
	}

	sort.Slice(repos, func(i, j int) bool {
		if repos[i].Registered != repos[j].Registered {
			return !repos[i].Registered // unregistered first
		}
		return strings.ToLower(repos[i].Name) < strings.ToLower(repos[j].Name)
	})

	writeJSON(w, http.StatusOK, map[string]any{"repos": repos})
}

func (s *Server) registeredWorkspacePaths() map[string]bool {
	out := make(map[string]bool)
	for _, ws := range s.deps.Store.ListWorkspaces() {
		out[filepath.Clean(ws.Path)] = true
	}
	return out
}

func inspectDirectory(name, full string, registered map[string]bool) DirEntry {
	clean := filepath.Clean(full)
	d := DirEntry{
		Name:       name,
		Path:       clean,
		TechStack:  detectTechStack(clean),
		Registered: registered[clean],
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
