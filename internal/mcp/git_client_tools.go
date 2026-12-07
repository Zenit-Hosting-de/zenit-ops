package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

const gitClientToolCategory = "Git-Client"

func gitClientTools() []toolDefinition {
	return []toolDefinition{
		{
			Info: ToolInfo{
				Name:        "zenit_git_clone",
				Category:    gitClientToolCategory,
				Description: "Klont beliebige Git-Repositories (GitHub, GitHub Enterprise, GitLab, Custom Self-Hosted oder SSH) mit optionaler PAT-Token-Authentifizierung, Branch-Auswahl, Shallow-Depth, rekursiven Submodules und Zielordnername — oder initialisiert ein neues lokales Git-Repository (action='init').",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"description": "Auszuführende Aktion: clone (Standard) zum Klonen einer Git-URL oder init zum Initialisieren eines neuen lokalen Git-Repositories.",
						"enum":        []string{"clone", "init"},
					},
					"cloneUrl": map[string]any{
						"type":        "string",
						"description": "Git-Repository-URL (https://, http://, ssh:// oder git@...) — erforderlich für action='clone'.",
					},
					"targetDir": map[string]any{
						"type":        "string",
						"description": "Ziel-Elternverzeichnis für action='clone' (wird bei Bedarf erstellt; unterstützt '~'). Dient auch als Fallback für parentDir bei action='init'.",
					},
					"parentDir": map[string]any{
						"type":        "string",
						"description": "Ziel-Elternverzeichnis für action='init' (Fallback: targetDir oder path; unterstützt '~').",
					},
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler Pfad-Alias für targetDir (clone) bzw. parentDir (init).",
					},
					"folderName": map[string]any{
						"type":        "string",
						"description": "Optionaler Zielordnername für action='clone' (Standard: aus URL abgeleitet); erforderlich für action='init'.",
					},
					"instanceId": map[string]any{
						"type":        "string",
						"description": "Optionale Forge-Instanz-ID aus zenit_forge_instances für In-Memory-PAT-Authentifizierung bei action='clone'.",
					},
					"branch": map[string]any{
						"type":        "string",
						"description": "Optionaler Branch für action='clone' (--branch) oder Fallback für defaultBranch bei action='init'.",
					},
					"depth": map[string]any{
						"type":        "integer",
						"description": "Optionale Shallow-Clone-Tiefe (--depth N) für action='clone'.",
					},
					"recursive": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='clone': true klont Submodules rekursiv (--recurse-submodules).",
					},
					"useTokenHttps": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='clone': true erzwingt Token-authentifiziertes HTTPS (auch bei SSH-URL) über die konfigurierte Forge-Instanz.",
					},
					"defaultBranch": map[string]any{
						"type":        "string",
						"description": "Optionaler Standard-Branch für action='init' (Standard: main).",
					},
					"createReadme": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='init': true erstellt eine initiale README.md.",
					},
					"gitignoreKind": map[string]any{
						"type":        "string",
						"description": "Optionales .gitignore-Template für action='init': node, go, python oder generic.",
						"enum":        []string{"", "node", "go", "python", "generic"},
					},
					"initialCommit": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='init': true erzeugt direkt einen initialen Git-Commit.",
					},
					"remoteUrl": map[string]any{
						"type":        "string",
						"description": "Optionale origin-Remote-URL für action='init'.",
					},
					"addAsWorkspace": map[string]any{
						"type":        "boolean",
						"description": "Optional: markiert das geklonte oder initialisierte Repository zur Übernahme als Workspace.",
					},
					"workspaceName": map[string]any{
						"type":        "string",
						"description": "Optionaler Workspace-Anzeigename für action='clone'.",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_git_changes",
				Category:    gitClientToolCategory,
				Description: "Working-Tree-Änderungen & Staging im Git-Client: Live-Status (staged/unstaged/untracked/conflicted), Datei-Diff, Stage, Unstage, Discard, Commit (inkl. Amend & StageAll) und Konfliktlösung.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"description": "Auszuführende Aktion: status (Standard), diff, stage, unstage, discard, commit oder resolve_conflict.",
						"enum":        []string{"status", "diff", "stage", "unstage", "discard", "commit", "resolve_conflict"},
					},
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler lokaler Repository-Pfad (Standard: aktiver Workspace).",
					},
					"files": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Liste relativer Dateipfade für action='stage', action='unstage' oder action='discard'.",
					},
					"all": map[string]any{
						"type":        "boolean",
						"description": "Optional für stage, unstage oder discard: true wendet die Aktion auf alle geänderten Dateien an.",
					},
					"file": map[string]any{
						"type":        "string",
						"description": "Relativer Dateipfad für action='diff' oder action='resolve_conflict' (auch als Einzeldatei-Fallback für stage/unstage/discard).",
					},
					"staged": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='diff': true zeigt den Staged-Diff (--cached) statt Working-Tree-Diff.",
					},
					"message": map[string]any{
						"type":        "string",
						"description": "Commit-Betreff (erforderlich für action='commit').",
					},
					"body": map[string]any{
						"type":        "string",
						"description": "Optionaler mehrzeiliger Commit-Body für action='commit'.",
					},
					"amend": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='commit': true ändert den letzten Commit (--amend).",
					},
					"stageAll": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='commit': true staged vor dem Commit automatisch alle Änderungen (git add -A).",
					},
					"includeUntracked": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='discard' mit all=true: true entfernt zusätzlich ungetrackte Dateien (git clean -fd).",
					},
					"strategy": map[string]any{
						"type":        "string",
						"description": "Konfliktlösungsstrategie für action='resolve_conflict': ours, theirs oder mark_resolved.",
						"enum":        []string{"ours", "theirs", "mark_resolved"},
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_git_history",
				Category:    gitClientToolCategory,
				Description: "Git-Commit-Historie & Commit-Operationen: Commit-Log (Such-, Branch-, Autor- und Dateifilter), Commit-Details inkl. Diff, Cherry-Pick, Revert und Reset (soft/mixed/hard).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"description": "Auszuführende Aktion: log (Standard), show, cherry_pick, revert oder reset.",
						"enum":        []string{"log", "show", "cherry_pick", "revert", "reset"},
					},
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler lokaler Repository-Pfad (Standard: aktiver Workspace).",
					},
					"query": map[string]any{
						"type":        "string",
						"description": "Optionaler Suchbegriff in Commit-Nachrichten (--grep) für action='log'.",
					},
					"branch": map[string]any{
						"type":        "string",
						"description": "Optionaler Branch- oder Ref-Filter für action='log'.",
					},
					"author": map[string]any{
						"type":        "string",
						"description": "Optionaler Autor-Filter für action='log'.",
					},
					"file": map[string]any{
						"type":        "string",
						"description": "Optionaler relativer Dateipfad-Filter für action='log'.",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Optionale maximale Anzahl zurückgegebener Commits bei action='log' (Standard: 50).",
					},
					"skip": map[string]any{
						"type":        "integer",
						"description": "Optionale Anzahl zu überspringender Commits für Pagination bei action='log'.",
					},
					"sha": map[string]any{
						"type":        "string",
						"description": "Commit-SHA oder Git-Ref (erforderlich für action='show', 'cherry_pick', 'revert' und 'reset').",
					},
					"mode": map[string]any{
						"type":        "string",
						"description": "Reset-Modus für action='reset': soft, mixed (Standard) oder hard.",
						"enum":        []string{"soft", "mixed", "hard"},
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_git_branch_stash",
				Category:    gitClientToolCategory,
				Description: "Branches, Merge/Rebase, Operation-Steuerung (continue/abort), Stashes, Remotes, Submodules und lokale Tag-Löschung im Git-Client.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"description": "Auszuführende Aktion: branches (Standard), merge, rebase, delete_branch, rename_branch, continue, abort, stash_list, stash_save, stash_diff, stash_apply, stash_pop, stash_drop, remotes, submodules oder delete_tag.",
						"enum": []string{
							"branches", "merge", "rebase", "delete_branch", "rename_branch",
							"continue", "abort",
							"stash_list", "stash_save", "stash_diff", "stash_apply", "stash_pop", "stash_drop",
							"remotes", "submodules", "delete_tag",
						},
					},
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler lokaler Repository-Pfad (Standard: aktiver Workspace).",
					},
					"branch": map[string]any{
						"type":        "string",
						"description": "Branch-Name für merge, rebase, delete_branch oder Quell-Branch-Fallback für rename_branch.",
					},
					"force": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='delete_branch': true erzwingt die Löschung (-D).",
					},
					"noFf": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='merge': true erzwingt einen Merge-Commit (--no-ff).",
					},
					"squash": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='merge': true führt einen Squash-Merge durch (--squash).",
					},
					"oldName": map[string]any{
						"type":        "string",
						"description": "Bisheriger Branch-Name für action='rename_branch' (Fallback: branch).",
					},
					"newName": map[string]any{
						"type":        "string",
						"description": "Neuer Branch-Name für action='rename_branch' (erforderlich).",
					},
					"op": map[string]any{
						"type":        "string",
						"description": "Optionale laufende Git-Operation für action='continue' oder action='abort': merge, rebase, cherry-pick oder revert (wird bei leerem Wert automatisch aus dem Repository-Status erkannt).",
						"enum":        []string{"merge", "rebase", "cherry-pick", "revert"},
					},
					"message": map[string]any{
						"type":        "string",
						"description": "Optionale Beschreibung für action='stash_save'.",
					},
					"includeUntracked": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='stash_save': true schließt ungetrackte Dateien mit ein (-u).",
					},
					"keepIndex": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='stash_save': true behält gestagte Änderungen im Index (-k).",
					},
					"ref": map[string]any{
						"type":        "string",
						"description": "Stash-Referenz (z. B. 'stash@{0}', Standard: 'stash@{0}') für stash_diff, stash_apply, stash_pop und stash_drop.",
					},
					"remoteAction": map[string]any{
						"type":        "string",
						"description": "Unteraktion für action='remotes': list (Standard), add, set_url oder remove.",
						"enum":        []string{"list", "add", "set_url", "remove"},
					},
					"remoteName": map[string]any{
						"type":        "string",
						"description": "Name des Remotes (z. B. 'upstream') für action='remotes' mit add, set_url oder remove.",
					},
					"remoteUrl": map[string]any{
						"type":        "string",
						"description": "URL des Remotes für action='remotes' mit add oder set_url.",
					},
					"submoduleAction": map[string]any{
						"type":        "string",
						"description": "Unteraktion für action='submodules': list (Standard) oder update (--init --recursive).",
						"enum":        []string{"list", "update"},
					},
					"update": map[string]any{
						"type":        "boolean",
						"description": "Optionaler Shortcut für action='submodules': true führt git submodule update --init --recursive aus.",
					},
					"tagName": map[string]any{
						"type":        "string",
						"description": "Name des zu löschenden lokalen Git-Tags (erforderlich für action='delete_tag').",
					},
				},
			},
		},
	}
}

func (s *Server) callGitClientTool(ctx context.Context, name string, rawArgs json.RawMessage) (callToolResult, bool) {
	switch name {
	case "zenit_git_clone":
		return s.toolGitClone(ctx, rawArgs), true
	case "zenit_git_changes":
		return s.toolGitChanges(ctx, rawArgs), true
	case "zenit_git_history":
		return s.toolGitHistory(ctx, rawArgs), true
	case "zenit_git_branch_stash":
		return s.toolGitBranchStash(ctx, rawArgs), true
	default:
		return callToolResult{}, false
	}
}

func (s *Server) requireGitClientRepoPath(explicitPath string) (string, error) {
	repoPath, err := s.resolveForgeRepoPath(explicitPath, false)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(repoPath) == "" {
		return "", fmt.Errorf("Repository-Pfad fehlt — bitte Parameter 'path' angeben oder einen Workspace konfigurieren")
	}
	return repoPath, nil
}

func (s *Server) isProtectedGitTargetPath(absPath string) bool {
	clean := filepath.Clean(strings.TrimSpace(absPath))
	if clean == "" {
		return true
	}
	if isProtectedPath(clean) {
		return true
	}

	slash := strings.ToLower(filepath.ToSlash(clean))
	if slash == "/" || slash == "." || (len(slash) == 2 && slash[1] == ':') || (len(slash) == 3 && slash[1] == ':' && slash[2] == '/') {
		return true
	}

	for _, seg := range strings.Split(slash, "/") {
		switch seg {
		case ".git", ".ssh", ".zenit-ops", ".gnupg", ".aws", ".kube", ".docker":
			return true
		}
	}

	protectedPrefixes := []string{
		"/etc",
		"/proc",
		"/sys",
		"/dev",
		"/boot",
		"/root",
		"/bin",
		"/sbin",
		"/usr",
		"/lib",
		"/lib64",
		"/run",
		"/var/run",
		"/system",
		"/library",
		"/private/etc",
		"/private/var/db",
		"c:/windows",
		"c:/program files",
		"c:/program files (x86)",
	}
	for _, pfx := range protectedPrefixes {
		if slash == pfx || strings.HasPrefix(slash, pfx+"/") {
			return true
		}
	}

	if s.isHomeAutoloadTarget(clean, slash) {
		return true
	}

	if dataDir := strings.TrimSpace(s.dataDir); dataDir != "" {
		home, homeErr := os.UserHomeDir()
		if absData, resolvedData, err := canonicalizePathForContainment(dataDir, ""); err == nil {
			homeClean := ""
			if homeErr == nil && strings.TrimSpace(home) != "" {
				homeClean = filepath.Clean(home)
			}
			if homeClean == "" || absData != homeClean {
				if isPathWithinAnyRoot(clean, []string{absData, resolvedData}) {
					return true
				}
			}
		}
	}
	return false
}

// isHomeAutoloadTarget reports targets in a hidden, bin, Library or AppData directory directly below home:
// a fresh directory there can be picked up as config or executed (~/.config/git/config core.fsmonitor,
// ~/.local/bin and ~/bin on PATH, ~/.config/autostart, ~/Library/LaunchAgents, %APPDATA%\...\Startup).
// slash is clean in lower-case slash form.
func (s *Server) isHomeAutoloadTarget(clean, slash string) bool {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return false
	}
	homeAbs, homeResolved, err := canonicalizePathForContainment(home, "")
	if err != nil {
		return false
	}
	hit := false
	// Both spellings: on a symlinked home (/home -> /var/home) resolved targets only carry the real path.
	for _, h := range []string{homeAbs, homeResolved} {
		homeSlash := strings.TrimRight(strings.ToLower(filepath.ToSlash(h)), "/")
		if rest, ok := strings.CutPrefix(slash, homeSlash+"/"); ok {
			first, _, _ := strings.Cut(rest, "/")
			hit = hit || strings.HasPrefix(first, ".") || first == "bin" || first == "library" || first == "appdata"
		}
	}
	if !hit {
		return false
	}
	// A workspace the user keeps there (~/.dotfiles, ~/Library/Mobile Documents/…) is fair game: agents
	// already write in it. A root at or above home never counts, or it would lift the rule everywhere.
	_, target, err := canonicalizePathForContainment(clean, "")
	if err != nil {
		return true
	}
	for _, root := range s.allowedWorkspaceRoots() {
		if !isPathWithinAnyRoot(homeResolved, []string{root}) && isPathWithinAnyRoot(target, []string{root}) {
			return false
		}
	}
	return true
}

func (s *Server) resolveSafeGitTargetDir(candidates ...string) (string, error) {
	for _, c := range candidates {
		if trimmed := strings.TrimSpace(c); trimmed != "" {
			cleanAbs, resolved, err := canonicalizePathForContainment(trimmed, s.workspacePath)
			if err != nil {
				return "", err
			}
			if s.isProtectedGitTargetPath(cleanAbs) || s.isProtectedGitTargetPath(resolved) {
				return "", fmt.Errorf("Geschützter System- oder Secret-Pfad darf nicht als Ziel verwendet werden: %s", cleanAbs)
			}
			return resolved, nil
		}
	}
	return "", nil
}

func (s *Server) registerClonedWorkspace(repoPath, preferredName string) (*config.Workspace, string) {
	cleanRepo := strings.TrimSpace(repoPath)
	if cleanRepo == "" {
		return nil, "Repository-Pfad fehlt für Workspace-Registrierung"
	}
	if strings.TrimSpace(s.dataDir) == "" {
		return nil, "Kein dataDir für Workspace-Registrierung konfiguriert"
	}
	cfgStore, err := config.NewStore(s.dataDir)
	if err != nil {
		return nil, fmt.Sprintf("Config-Store konnte nicht geöffnet werden: %v", err)
	}
	wsName := strings.TrimSpace(preferredName)
	if wsName == "" {
		wsName = filepath.Base(cleanRepo)
	}
	ws, addErr := cfgStore.AddWorkspace(wsName, cleanRepo, "", "")
	if addErr != nil {
		return nil, addErr.Error()
	}
	return &ws, ""
}

func validateSafeFolderName(folderName string) error {
	name := strings.TrimSpace(folderName)
	if name == "" {
		return nil
	}
	if name == "." || name == ".." || strings.ContainsAny(name, `/\`+"\x00") || filepath.Base(name) != name {
		return fmt.Errorf("Ungültiger Zielordnername (Pfad-Traversal nicht erlaubt): %q", folderName)
	}
	if isProtectedPath(name) {
		return fmt.Errorf("Geschützter Zielordnername darf nicht verwendet werden: %q", folderName)
	}
	return nil
}

func inferCloneFolderName(cloneURL string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(cloneURL), "/\\")
	if trimmed == "" {
		return ""
	}
	// Handle SCP-style git@host:org/repo.git and URLs
	lastSep := strings.LastIndexAny(trimmed, "/:")
	base := trimmed
	if lastSep >= 0 && lastSep+1 < len(trimmed) {
		base = trimmed[lastSep+1:]
	}
	base = strings.TrimSuffix(base, ".git")
	return strings.TrimSpace(base)
}

func collectGitFileList(files []string, single string) []string {
	out := make([]string, 0, len(files)+1)
	seen := make(map[string]bool, len(files)+1)
	for _, f := range files {
		if trimmed := strings.TrimSpace(f); trimmed != "" && !seen[trimmed] {
			seen[trimmed] = true
			out = append(out, trimmed)
		}
	}
	if trimmed := strings.TrimSpace(single); trimmed != "" && !seen[trimmed] {
		out = append(out, trimmed)
	}
	return out
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func (s *Server) toolGitClone(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Action         string `json:"action"`
		CloneURL       string `json:"cloneUrl"`
		URL            string `json:"url"`
		TargetDir      string `json:"targetDir"`
		ParentDir      string `json:"parentDir"`
		Path           string `json:"path"`
		FolderName     string `json:"folderName"`
		InstanceID     string `json:"instanceId"`
		Branch         string `json:"branch"`
		Depth          int    `json:"depth"`
		Recursive      bool   `json:"recursive"`
		UseTokenHTTPS  bool   `json:"useTokenHttps"`
		DefaultBranch  string `json:"defaultBranch"`
		CreateReadme   bool   `json:"createReadme"`
		GitignoreKind  string `json:"gitignoreKind"`
		InitialCommit  bool   `json:"initialCommit"`
		RemoteURL      string `json:"remoteUrl"`
		AddAsWorkspace bool   `json:"addAsWorkspace"`
		WorkspaceName  string `json:"workspaceName"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_git_clone: %v", err))
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "clone"
	}

	runCtx := ensureContext(ctx)

	switch action {
	case "clone":
		cloneURL := firstNonEmptyString(args.CloneURL, args.URL)
		if cloneURL == "" {
			return toolError("Parameter 'cloneUrl' ist für action='clone' erforderlich.")
		}
		if args.Depth < 0 {
			return toolError("Parameter 'depth' darf nicht negativ sein.")
		}

		targetDir, err := s.resolveSafeGitTargetDir(args.TargetDir, args.ParentDir, args.Path)
		if err != nil {
			return toolError(err.Error())
		}
		if targetDir == "" {
			return toolError("Parameter 'targetDir' ist für action='clone' erforderlich.")
		}

		folderName := strings.TrimSpace(args.FolderName)
		if err := validateSafeFolderName(folderName); err != nil {
			return toolError(err.Error())
		}
		effectiveFolder := folderName
		if effectiveFolder == "" {
			effectiveFolder = inferCloneFolderName(cloneURL)
		}
		if effectiveFolder != "" {
			if err := validateSafeFolderName(effectiveFolder); err != nil {
				return toolError(err.Error())
			}
			if _, err := s.resolveSafeGitTargetDir(filepath.Join(targetDir, effectiveFolder)); err != nil {
				return toolError(err.Error())
			}
		}

		svc, err := s.newForgeService()
		if err != nil {
			return toolError(err.Error())
		}

		res, err := svc.CloneAdvanced(runCtx, gitops.AdvancedCloneRequest{
			InstanceID:     strings.TrimSpace(args.InstanceID),
			CloneURL:       cloneURL,
			TargetDir:      targetDir,
			FolderName:     folderName,
			Branch:         strings.TrimSpace(args.Branch),
			Depth:          args.Depth,
			Recursive:      args.Recursive,
			UseTokenHTTPS:  args.UseTokenHTTPS,
			AddAsWorkspace: args.AddAsWorkspace,
			WorkspaceName:  strings.TrimSpace(args.WorkspaceName),
		})
		if err != nil {
			return toolError(fmt.Sprintf("Git-Clone fehlgeschlagen: %v", err))
		}
		payload := map[string]any{
			"action": action,
			"result": res,
		}
		if args.AddAsWorkspace {
			ws, wsErr := s.registerClonedWorkspace(res.RepoPath, firstNonEmptyString(args.WorkspaceName, effectiveFolder))
			if ws != nil {
				payload["workspace"] = ws
				payload["workspaceId"] = ws.ID
			} else if wsErr != "" {
				payload["workspaceError"] = wsErr
			}
		}
		return toolSuccessJSON(payload)

	case "init":
		parentDir, err := s.resolveSafeGitTargetDir(args.ParentDir, args.TargetDir, args.Path)
		if err != nil {
			return toolError(err.Error())
		}
		if parentDir == "" {
			return toolError("Parameter 'parentDir' (oder 'targetDir') ist für action='init' erforderlich.")
		}

		folderName := strings.TrimSpace(args.FolderName)
		if folderName == "" {
			return toolError("Parameter 'folderName' ist für action='init' erforderlich.")
		}
		if err := validateSafeFolderName(folderName); err != nil {
			return toolError(err.Error())
		}
		if _, err := s.resolveSafeGitTargetDir(filepath.Join(parentDir, folderName)); err != nil {
			return toolError(err.Error())
		}

		gitignoreKind := strings.ToLower(strings.TrimSpace(args.GitignoreKind))
		switch gitignoreKind {
		case "", "node", "go", "python", "generic":
		default:
			return toolError(fmt.Sprintf("Ungültiger gitignoreKind %q (erlaubt: node, go, python, generic).", args.GitignoreKind))
		}

		res, err := gitops.InitRepository(runCtx, gitops.InitRepoRequest{
			ParentDir:      parentDir,
			FolderName:     folderName,
			DefaultBranch:  firstNonEmptyString(args.DefaultBranch, args.Branch),
			CreateReadme:   args.CreateReadme,
			GitignoreKind:  gitignoreKind,
			InitialCommit:  args.InitialCommit,
			RemoteURL:      strings.TrimSpace(args.RemoteURL),
			AddAsWorkspace: args.AddAsWorkspace,
		})
		if err != nil {
			return toolError(fmt.Sprintf("Git-Init fehlgeschlagen: %v", err))
		}
		payload := map[string]any{
			"action": action,
			"result": res,
		}
		if args.AddAsWorkspace && res.OK {
			ws, wsErr := s.registerClonedWorkspace(res.RepoPath, firstNonEmptyString(args.WorkspaceName, folderName))
			if ws != nil {
				res.WorkspaceID = ws.ID
				payload["result"] = res
				payload["workspace"] = ws
				payload["workspaceId"] = ws.ID
			} else if wsErr != "" {
				payload["workspaceError"] = wsErr
			}
		}
		return toolSuccessJSON(payload)

	default:
		return toolError(fmt.Sprintf("Unbekannte Aktion %q für zenit_git_clone (erlaubt: clone, init).", args.Action))
	}
}

func (s *Server) toolGitChanges(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Action           string   `json:"action"`
		Path             string   `json:"path"`
		Files            []string `json:"files"`
		All              bool     `json:"all"`
		File             string   `json:"file"`
		Staged           bool     `json:"staged"`
		Message          string   `json:"message"`
		Body             string   `json:"body"`
		Amend            bool     `json:"amend"`
		StageAll         bool     `json:"stageAll"`
		IncludeUntracked bool     `json:"includeUntracked"`
		Strategy         string   `json:"strategy"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_git_changes: %v", err))
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "status"
	}

	repoPath, err := s.requireGitClientRepoPath(args.Path)
	if err != nil {
		return toolError(err.Error())
	}

	runCtx := ensureContext(ctx)

	switch action {
	case "status":
		st := gitops.WorkingStatus(runCtx, repoPath)
		return toolSuccessJSON(map[string]any{
			"action": action,
			"status": st,
		})

	case "diff":
		files := collectGitFileList(args.Files, args.File)
		file := strings.TrimSpace(args.File)
		if file == "" && len(files) > 0 {
			file = files[0]
		}
		if file == "" {
			return toolError("Parameter 'file' ist für action='diff' erforderlich.")
		}
		diffText, err := gitops.FileDiff(runCtx, repoPath, file, args.Staged)
		if err != nil {
			return toolError(fmt.Sprintf("Datei-Diff für %q fehlgeschlagen: %v", file, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"file":   file,
			"staged": args.Staged,
			"diff":   diffText,
		})

	case "stage":
		files := collectGitFileList(args.Files, args.File)
		if !args.All && len(files) == 0 {
			return toolError("Parameter 'files' (oder 'all=true') ist für action='stage' erforderlich.")
		}
		res, err := gitops.StageFiles(runCtx, repoPath, files, args.All)
		if err != nil {
			return toolError(fmt.Sprintf("Git-Stage fehlgeschlagen: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	case "unstage":
		files := collectGitFileList(args.Files, args.File)
		if !args.All && len(files) == 0 {
			return toolError("Parameter 'files' (oder 'all=true') ist für action='unstage' erforderlich.")
		}
		res, err := gitops.UnstageFiles(runCtx, repoPath, files, args.All)
		if err != nil {
			return toolError(fmt.Sprintf("Git-Unstage fehlgeschlagen: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	case "discard":
		files := collectGitFileList(args.Files, args.File)
		if !args.All && len(files) == 0 {
			return toolError("Parameter 'files' (oder 'all=true') ist für action='discard' erforderlich.")
		}
		var discardPaths []string
		if !args.All {
			discardPaths = files
		}
		res, err := gitops.DiscardFiles(runCtx, repoPath, discardPaths, args.IncludeUntracked)
		if err != nil {
			return toolError(fmt.Sprintf("Verwerfen von Änderungen fehlgeschlagen: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	case "commit":
		msg := strings.TrimSpace(args.Message)
		if msg == "" {
			return toolError("Parameter 'message' ist für action='commit' erforderlich.")
		}
		res, err := gitops.Commit(runCtx, repoPath, gitops.CommitRequest{
			Message:  msg,
			Body:     args.Body,
			Amend:    args.Amend,
			StageAll: args.StageAll,
		})
		if err != nil {
			return toolError(fmt.Sprintf("Git-Commit fehlgeschlagen: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"commit": res,
		})

	case "resolve_conflict":
		files := collectGitFileList(args.Files, args.File)
		file := strings.TrimSpace(args.File)
		if file == "" && len(files) > 0 {
			file = files[0]
		}
		if file == "" {
			return toolError("Parameter 'file' ist für action='resolve_conflict' erforderlich.")
		}
		strategy := strings.ToLower(strings.TrimSpace(args.Strategy))
		switch strategy {
		case "ours", "theirs", "mark_resolved":
		default:
			return toolError(fmt.Sprintf("Ungültige Konfliktlösungsstrategie %q (erlaubt: ours, theirs, mark_resolved).", args.Strategy))
		}
		res, err := gitops.ResolveConflict(runCtx, repoPath, file, strategy)
		if err != nil {
			return toolError(fmt.Sprintf("Konfliktlösung für %q fehlgeschlagen: %v", file, err))
		}
		return toolSuccessJSON(map[string]any{
			"action":   action,
			"file":     file,
			"strategy": strategy,
			"result":   res,
		})

	default:
		return toolError(fmt.Sprintf("Unbekannte Aktion %q für zenit_git_changes (erlaubt: status, diff, stage, unstage, discard, commit, resolve_conflict).", args.Action))
	}
}

func (s *Server) toolGitHistory(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Action string `json:"action"`
		Path   string `json:"path"`
		Query  string `json:"query"`
		Branch string `json:"branch"`
		Author string `json:"author"`
		File   string `json:"file"`
		Limit  int    `json:"limit"`
		Skip   int    `json:"skip"`
		SHA    string `json:"sha"`
		Mode   string `json:"mode"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_git_history: %v", err))
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "log"
	}

	repoPath, err := s.requireGitClientRepoPath(args.Path)
	if err != nil {
		return toolError(err.Error())
	}

	runCtx := ensureContext(ctx)

	switch action {
	case "log":
		if args.Limit < 0 {
			return toolError("Parameter 'limit' darf nicht negativ sein.")
		}
		if args.Skip < 0 {
			return toolError("Parameter 'skip' darf nicht negativ sein.")
		}
		commits, err := gitops.CommitLog(
			runCtx,
			repoPath,
			strings.TrimSpace(args.Query),
			strings.TrimSpace(args.Branch),
			strings.TrimSpace(args.Author),
			strings.TrimSpace(args.File),
			args.Limit,
			args.Skip,
		)
		if err != nil {
			return toolError(fmt.Sprintf("Commit-Log konnte nicht geladen werden: %v", err))
		}
		if commits == nil {
			commits = []gitops.CommitLogEntry{}
		}
		return toolSuccessJSON(map[string]any{
			"action":  action,
			"count":   len(commits),
			"commits": commits,
		})

	case "show":
		sha := strings.TrimSpace(args.SHA)
		if sha == "" {
			return toolError("Parameter 'sha' ist für action='show' erforderlich.")
		}
		detail, err := gitops.CommitDetails(runCtx, repoPath, sha)
		if err != nil {
			return toolError(fmt.Sprintf("Commit-Details für %q konnten nicht geladen werden: %v", sha, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"detail": detail,
		})

	case "cherry_pick":
		sha := strings.TrimSpace(args.SHA)
		if sha == "" {
			return toolError("Parameter 'sha' ist für action='cherry_pick' erforderlich.")
		}
		res, err := gitops.CherryPick(runCtx, repoPath, sha)
		if err != nil {
			return toolError(fmt.Sprintf("Cherry-Pick von %q fehlgeschlagen: %v", sha, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	case "revert":
		sha := strings.TrimSpace(args.SHA)
		if sha == "" {
			return toolError("Parameter 'sha' ist für action='revert' erforderlich.")
		}
		res, err := gitops.RevertCommit(runCtx, repoPath, sha)
		if err != nil {
			return toolError(fmt.Sprintf("Revert von %q fehlgeschlagen: %v", sha, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	case "reset":
		sha := strings.TrimSpace(args.SHA)
		if sha == "" {
			return toolError("Parameter 'sha' ist für action='reset' erforderlich.")
		}
		mode := strings.ToLower(strings.TrimSpace(args.Mode))
		if mode == "" {
			mode = "mixed"
		}
		switch mode {
		case "soft", "mixed", "hard":
		default:
			return toolError(fmt.Sprintf("Ungültiger Reset-Modus %q (erlaubt: soft, mixed, hard).", args.Mode))
		}
		res, err := gitops.ResetTo(runCtx, repoPath, sha, mode)
		if err != nil {
			return toolError(fmt.Sprintf("Git-Reset (%s) auf %q fehlgeschlagen: %v", mode, sha, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"mode":   mode,
			"result": res,
		})

	default:
		return toolError(fmt.Sprintf("Unbekannte Aktion %q für zenit_git_history (erlaubt: log, show, cherry_pick, revert, reset).", args.Action))
	}
}

func (s *Server) toolGitBranchStash(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Action           string `json:"action"`
		Path             string `json:"path"`
		Branch           string `json:"branch"`
		Force            bool   `json:"force"`
		NoFF             bool   `json:"noFf"`
		Squash           bool   `json:"squash"`
		OldName          string `json:"oldName"`
		NewName          string `json:"newName"`
		Op               string `json:"op"`
		Message          string `json:"message"`
		IncludeUntracked bool   `json:"includeUntracked"`
		KeepIndex        bool   `json:"keepIndex"`
		Ref              string `json:"ref"`
		StashRef         string `json:"stashRef"`
		RemoteAction     string `json:"remoteAction"`
		RemoteName       string `json:"remoteName"`
		Name             string `json:"name"`
		RemoteURL        string `json:"remoteUrl"`
		URL              string `json:"url"`
		SubmoduleAction  string `json:"submoduleAction"`
		Update           bool   `json:"update"`
		TagName          string `json:"tagName"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_git_branch_stash: %v", err))
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "branches"
	}

	repoPath, err := s.requireGitClientRepoPath(args.Path)
	if err != nil {
		return toolError(err.Error())
	}

	runCtx := ensureContext(ctx)

	switch action {
	case "branches":
		branches, err := gitops.ListAllBranches(runCtx, repoPath)
		if err != nil {
			return toolError(fmt.Sprintf("Branches konnten nicht aufgelistet werden: %v", err))
		}
		if branches == nil {
			branches = []gitops.LocalBranchInfo{}
		}
		return toolSuccessJSON(map[string]any{
			"action":   action,
			"count":    len(branches),
			"branches": branches,
		})

	case "merge":
		branch := strings.TrimSpace(args.Branch)
		if branch == "" {
			return toolError("Parameter 'branch' ist für action='merge' erforderlich.")
		}
		res, err := gitops.MergeBranch(runCtx, repoPath, branch, args.NoFF, args.Squash)
		if err != nil {
			return toolError(fmt.Sprintf("Merge von Branch %q fehlgeschlagen: %v", branch, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	case "rebase":
		branch := strings.TrimSpace(args.Branch)
		if branch == "" {
			return toolError("Parameter 'branch' ist für action='rebase' erforderlich.")
		}
		res, err := gitops.RebaseBranch(runCtx, repoPath, branch)
		if err != nil {
			return toolError(fmt.Sprintf("Rebase auf %q fehlgeschlagen: %v", branch, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	case "delete_branch":
		branch := strings.TrimSpace(args.Branch)
		if branch == "" {
			return toolError("Parameter 'branch' ist für action='delete_branch' erforderlich.")
		}
		res, err := gitops.DeleteBranch(runCtx, repoPath, branch, args.Force)
		if err != nil {
			return toolError(fmt.Sprintf("Branch %q konnte nicht gelöscht werden: %v", branch, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	case "rename_branch":
		oldName := firstNonEmptyString(args.OldName, args.Branch)
		newName := strings.TrimSpace(args.NewName)
		if oldName == "" {
			return toolError("Parameter 'oldName' (oder 'branch') ist für action='rename_branch' erforderlich.")
		}
		if newName == "" {
			return toolError("Parameter 'newName' ist für action='rename_branch' erforderlich.")
		}
		res, err := gitops.RenameBranch(runCtx, repoPath, oldName, newName)
		if err != nil {
			return toolError(fmt.Sprintf("Branch %q konnte nicht in %q umbenannt werden: %v", oldName, newName, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	case "continue", "abort":
		op := strings.ToLower(strings.TrimSpace(args.Op))
		if op == "" {
			st := gitops.WorkingStatus(runCtx, repoPath)
			op = strings.ToLower(strings.TrimSpace(st.InProgressOp))
		}
		if op == "" {
			return toolError(fmt.Sprintf("Keine laufende Git-Operation erkannt — bitte Parameter 'op' (merge, rebase, cherry-pick oder revert) für action=%q angeben.", action))
		}
		switch op {
		case "merge", "rebase", "cherry-pick", "revert":
		default:
			return toolError(fmt.Sprintf("Ungültige Git-Operation %q (erlaubt: merge, rebase, cherry-pick, revert).", args.Op))
		}
		res, err := gitops.ContinueOrAbortOp(runCtx, repoPath, op, action)
		if err != nil {
			return toolError(fmt.Sprintf("Git-%s --%s fehlgeschlagen: %v", op, action, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"op":     op,
			"result": res,
		})

	case "stash_list":
		stashes, err := gitops.ListStashes(runCtx, repoPath)
		if err != nil {
			return toolError(fmt.Sprintf("Stashes konnten nicht aufgelistet werden: %v", err))
		}
		if stashes == nil {
			stashes = []gitops.StashEntry{}
		}
		return toolSuccessJSON(map[string]any{
			"action":  action,
			"count":   len(stashes),
			"stashes": stashes,
		})

	case "stash_save":
		res, err := gitops.CreateStash(runCtx, repoPath, strings.TrimSpace(args.Message), args.IncludeUntracked, args.KeepIndex)
		if err != nil {
			return toolError(fmt.Sprintf("Stash konnte nicht erstellt werden: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	case "stash_diff":
		ref := firstNonEmptyString(args.Ref, args.StashRef, "stash@{0}")
		diffText, err := gitops.StashDiff(runCtx, repoPath, ref)
		if err != nil {
			return toolError(fmt.Sprintf("Stash-Diff für %q fehlgeschlagen: %v", ref, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"ref":    ref,
			"diff":   diffText,
		})

	case "stash_apply":
		ref := firstNonEmptyString(args.Ref, args.StashRef, "stash@{0}")
		res, err := gitops.ApplyStash(runCtx, repoPath, ref, false)
		if err != nil {
			return toolError(fmt.Sprintf("Stash %q konnte nicht angewendet werden: %v", ref, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"ref":    ref,
			"result": res,
		})

	case "stash_pop":
		ref := firstNonEmptyString(args.Ref, args.StashRef, "stash@{0}")
		res, err := gitops.ApplyStash(runCtx, repoPath, ref, true)
		if err != nil {
			return toolError(fmt.Sprintf("Stash %q konnte nicht per Pop angewendet werden: %v", ref, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"ref":    ref,
			"result": res,
		})

	case "stash_drop":
		ref := firstNonEmptyString(args.Ref, args.StashRef, "stash@{0}")
		res, err := gitops.DropStash(runCtx, repoPath, ref)
		if err != nil {
			return toolError(fmt.Sprintf("Stash %q konnte nicht gelöscht werden: %v", ref, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"ref":    ref,
			"result": res,
		})

	case "remotes":
		remoteAction := strings.ToLower(strings.TrimSpace(args.RemoteAction))
		if remoteAction == "" {
			remoteAction = "list"
		}
		remoteName := firstNonEmptyString(args.RemoteName, args.Name)
		remoteURL := firstNonEmptyString(args.RemoteURL, args.URL)

		switch remoteAction {
		case "list":
			remotes, err := gitops.ListRemotes(runCtx, repoPath)
			if err != nil {
				return toolError(fmt.Sprintf("Remotes konnten nicht aufgelistet werden: %v", err))
			}
			if remotes == nil {
				remotes = []gitops.RemoteEntry{}
			}
			return toolSuccessJSON(map[string]any{
				"action":       action,
				"remoteAction": remoteAction,
				"count":        len(remotes),
				"remotes":      remotes,
			})

		case "add":
			if remoteName == "" {
				return toolError("Parameter 'remoteName' ist für remotes/add erforderlich.")
			}
			if remoteURL == "" {
				return toolError("Parameter 'remoteUrl' ist für remotes/add erforderlich.")
			}
			res, err := gitops.AddRemote(runCtx, repoPath, remoteName, remoteURL)
			if err != nil {
				return toolError(fmt.Sprintf("Remote %q konnte nicht hinzugefügt werden: %v", remoteName, err))
			}
			return toolSuccessJSON(map[string]any{
				"action":       action,
				"remoteAction": remoteAction,
				"result":       res,
			})

		case "set_url":
			if remoteName == "" {
				return toolError("Parameter 'remoteName' ist für remotes/set_url erforderlich.")
			}
			if remoteURL == "" {
				return toolError("Parameter 'remoteUrl' ist für remotes/set_url erforderlich.")
			}
			res, err := gitops.SetRemoteURL(runCtx, repoPath, remoteName, remoteURL)
			if err != nil {
				return toolError(fmt.Sprintf("Remote-URL für %q konnte nicht aktualisiert werden: %v", remoteName, err))
			}
			return toolSuccessJSON(map[string]any{
				"action":       action,
				"remoteAction": remoteAction,
				"result":       res,
			})

		case "remove":
			if remoteName == "" {
				return toolError("Parameter 'remoteName' ist für remotes/remove erforderlich.")
			}
			res, err := gitops.RemoveRemote(runCtx, repoPath, remoteName)
			if err != nil {
				return toolError(fmt.Sprintf("Remote %q konnte nicht entfernt werden: %v", remoteName, err))
			}
			return toolSuccessJSON(map[string]any{
				"action":       action,
				"remoteAction": remoteAction,
				"result":       res,
			})

		default:
			return toolError(fmt.Sprintf("Unbekannte remoteAction %q für zenit_git_branch_stash (erlaubt: list, add, set_url, remove).", args.RemoteAction))
		}

	case "submodules":
		subAction := strings.ToLower(strings.TrimSpace(args.SubmoduleAction))
		if subAction == "" {
			if args.Update {
				subAction = "update"
			} else {
				subAction = "list"
			}
		}

		switch subAction {
		case "list":
			subs, err := gitops.ListSubmodules(runCtx, repoPath)
			if err != nil {
				return toolError(fmt.Sprintf("Submodules konnten nicht aufgelistet werden: %v", err))
			}
			if subs == nil {
				subs = []gitops.SubmoduleEntry{}
			}
			return toolSuccessJSON(map[string]any{
				"action":          action,
				"submoduleAction": subAction,
				"count":           len(subs),
				"submodules":      subs,
			})

		case "update":
			res, err := gitops.UpdateSubmodules(runCtx, repoPath)
			if err != nil {
				return toolError(fmt.Sprintf("Submodules konnten nicht aktualisiert werden: %v", err))
			}
			return toolSuccessJSON(map[string]any{
				"action":          action,
				"submoduleAction": subAction,
				"result":          res,
			})

		default:
			return toolError(fmt.Sprintf("Unbekannte submoduleAction %q für zenit_git_branch_stash (erlaubt: list, update).", args.SubmoduleAction))
		}

	case "delete_tag":
		tagName := strings.TrimSpace(args.TagName)
		if tagName == "" {
			return toolError("Parameter 'tagName' ist für action='delete_tag' erforderlich.")
		}
		res, err := gitops.DeleteTag(runCtx, repoPath, tagName)
		if err != nil {
			return toolError(fmt.Sprintf("Tag %q konnte nicht gelöscht werden: %v", tagName, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	default:
		return toolError(fmt.Sprintf("Unbekannte Aktion %q für zenit_git_branch_stash (erlaubt: branches, merge, rebase, delete_branch, rename_branch, continue, abort, stash_list, stash_save, stash_diff, stash_apply, stash_pop, stash_drop, remotes, submodules, delete_tag).", args.Action))
	}
}
