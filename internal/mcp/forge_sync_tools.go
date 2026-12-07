package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/releases"
)

func forgeSyncTools() []toolDefinition {
	return []toolDefinition{
		{
			Info: ToolInfo{
				Name:        "zenit_forge_git_sync",
				Category:    forgeToolCategory,
				Description: "Token-authentifizierter Git-Sync für GitHub, GitHub Enterprise, GitLab.com und selbstgehostete GitLab-Instanzen (Status, Fetch, Pull, Push, Branch-Wechsel und Git-Tags).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"description": "Auszuführende Git-Sync-Aktion: status (Standard), fetch, pull, push, switch_branch oder tag.",
						"enum":        []string{"status", "fetch", "pull", "push", "switch_branch", "tag"},
					},
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler lokaler Repository-Pfad (Standard: aktiver Workspace).",
					},
					"instanceId": map[string]any{
						"type":        "string",
						"description": "Optionale Instanz-ID aus zenit_forge_instances für die Token-Authentifizierung (überschreibt die automatische Erkennung).",
					},
					"remote": map[string]any{
						"type":        "string",
						"description": "Optionaler Git-Remote-Name für fetch, pull oder push (Standard: origin).",
					},
					"branch": map[string]any{
						"type":        "string",
						"description": "Branch-Name für action='pull', action='push' oder action='switch_branch' (erforderlich für switch_branch).",
					},
					"prune": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='fetch': true entfernt verwaiste Remote-Tracking-Referenzen (--prune).",
					},
					"tags": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='fetch': true lädt zusätzlich alle Remote-Tags (--tags).",
					},
					"rebase": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='pull': true verwendet git pull --rebase.",
					},
					"autostash": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='pull': true aktiviert --autostash bei lokalen Änderungen.",
					},
					"commitMessage": map[string]any{
						"type":        "string",
						"description": "Optionale Commit-Nachricht für action='push': staged und committet offene Änderungen vor dem Push.",
					},
					"setUpstream": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='push': true setzt den Upstream-Tracking-Branch (-u).",
					},
					"pushTags": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='push': true pusht zusätzlich lokale Tags mit.",
					},
					"forceWithLease": map[string]any{
						"type":        "boolean",
						"description": "Nicht unterstützt: action='push' mit forceWithLease=true wird abgelehnt. Force-Push nur durch den Nutzer in der Oberfläche oder per CLI.",
					},
					"create": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='switch_branch': true erstellt den Branch neu (-c/-b).",
					},
					"startPoint": map[string]any{
						"type":        "string",
						"description": "Optionaler Startpunkt (Branch, Tag oder Commit-SHA) für action='switch_branch' mit create=true.",
					},
					"tagName": map[string]any{
						"type":        "string",
						"description": "Name des Git-Tags, z. B. 'v1.4.0' (erforderlich für action='tag').",
					},
					"targetRef": map[string]any{
						"type":        "string",
						"description": "Optionaler Ziel-Commit oder Branch für action='tag' (Standard: HEAD).",
					},
					"tagMessage": map[string]any{
						"type":        "string",
						"description": "Optionale Tag-Nachricht für annotierte Tags bei action='tag'.",
					},
					"annotated": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='tag': true erstellt einen annotierten Git-Tag (Standard: true wenn tagMessage gesetzt ist).",
					},
					"push": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='tag': true pusht den erstellten Tag direkt zum Remote.",
					},
					"useTokenHttps": map[string]any{
						"type":        "boolean",
						"description": "Optional: true erzwingt Token-authentifiziertes HTTPS (auch bei SSH-Remote) über die konfigurierte Forge-Instanz.",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_forge_changelog",
				Category:    forgeToolCategory,
				Description: "Generiert ein Conventional-Commits-Changelog aus der Git-Historie inkl. SemVer-Bump-Vorschlägen (patch/minor/major/prerelease), GitHub/GitLab-Compare-URL und CHANGELOG.md-Status.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler lokaler Repository-Pfad (Standard: aktiver Workspace).",
					},
					"instanceId": map[string]any{
						"type":        "string",
						"description": "Optionale Instanz-ID aus zenit_forge_instances für Remote-Erkennung und optionales Tag-Fetching.",
					},
					"fromTag": map[string]any{
						"type":        "string",
						"description": "Optionaler Start-Tag für den Commit-Bereich (Standard: neuester erreichbarer Git-Tag).",
					},
					"nextTag": map[string]any{
						"type":        "string",
						"description": "Optionaler Ziel-Tag-Name für das Changelog (z. B. 'v1.5.0'; überschreibt die automatische SemVer-Berechnung).",
					},
					"bump": map[string]any{
						"type":        "string",
						"description": "Optionaler expliziter SemVer-Bump: patch, minor, major oder prerelease.",
						"enum":        []string{"patch", "minor", "major", "prerelease"},
					},
					"fetchTags": map[string]any{
						"type":        "boolean",
						"description": "Optional: true lädt vor der Changelog-Erstellung aktuelle Remote-Tags.",
					},
					"useTokenHttps": map[string]any{
						"type":        "boolean",
						"description": "Optional: true verwendet Token-authentifiziertes HTTPS beim Laden von Remote-Tags.",
					},
					"maxCommits": map[string]any{
						"type":        "integer",
						"description": "Optionale maximale Anzahl auszuwertender Commits.",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_forge_release_publish",
				Category:    forgeToolCategory,
				Description: "Führt die End-to-End-Release-Pipeline aus: optionales CHANGELOG.md-Update + Commit + Token-authentifizierter Branch-Push + annotierter Git-Tag + Tag-Push + GitHub/GitLab Release Publish.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler lokaler Repository-Pfad (Standard: aktiver Workspace).",
					},
					"instanceId": map[string]any{
						"type":        "string",
						"description": "Optionale Instanz-ID aus zenit_forge_instances (überschreibt die automatische Erkennung).",
					},
					"repo": map[string]any{
						"type":        "string",
						"description": "Optionaler Repository-Pfad auf dem Forge (z. B. 'owner/repo' oder 'group/subgroup/repo').",
					},
					"tagName": map[string]any{
						"type":        "string",
						"description": "Git-Tag-Name des Releases, z. B. 'v1.5.0' (erforderlich).",
					},
					"targetRef": map[string]any{
						"type":        "string",
						"description": "Optionaler Ziel-Branch oder Commit-SHA für Tag und Forge-Release.",
					},
					"name": map[string]any{
						"type":        "string",
						"description": "Optionaler Titel des Releases (Standard: tagName).",
					},
					"body": map[string]any{
						"type":        "string",
						"description": "Optionale Release-Notes / Markdown-Beschreibung (wird bei leerem Wert automatisch per Conventional-Commits generiert).",
					},
					"draft": map[string]any{
						"type":        "boolean",
						"description": "Optional: true erstellt das Forge-Release als Entwurf (Draft).",
					},
					"prerelease": map[string]any{
						"type":        "boolean",
						"description": "Optional: true markiert das Release als Vorabversion (Pre-Release).",
					},
					"writeChangelogFile": map[string]any{
						"type":        "boolean",
						"description": "Optional: true aktualisiert oder erstellt CHANGELOG.md mit dem Release-Abschnitt (Standard: false).",
					},
					"commitChangelog": map[string]any{
						"type":        "boolean",
						"description": "Optional: true committet das aktualisierte CHANGELOG.md vor dem Tagging (Standard: false).",
					},
					"commitMessage": map[string]any{
						"type":        "string",
						"description": "Optionale Commit-Nachricht für den Changelog-Commit.",
					},
					"pushBranch": map[string]any{
						"type":        "boolean",
						"description": "Optional: true pusht den aktuellen Branch vor dem Release-Publish zum Remote (Standard: false).",
					},
					"createTag": map[string]any{
						"type":        "boolean",
						"description": "Optional: true erstellt den annotierten Git-Tag lokal (Standard: true).",
					},
					"tagMessage": map[string]any{
						"type":        "string",
						"description": "Optionale Nachricht für den annotierten Git-Tag.",
					},
					"pushTag": map[string]any{
						"type":        "boolean",
						"description": "Optional: true pusht den Git-Tag zum Remote (Standard: true).",
					},
					"publishForgeRelease": map[string]any{
						"type":        "boolean",
						"description": "Optional: true veröffentlicht das Release auf GitHub oder GitLab (Standard: true).",
					},
					"useTokenHttps": map[string]any{
						"type":        "boolean",
						"description": "Optional: true erzwingt Token-authentifiziertes HTTPS für Branch- und Tag-Push.",
					},
				},
				"required": []string{"tagName"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_release_plan",
				Category:    forgeToolCategory,
				Description: "Liefert den vollständigen Release-Plan inkl. Git-Tags, Commits seit letztem Tag, empfohlenem SemVer-Bump, Changelog-Entwurf und persistenter Release-Checkliste.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler lokaler Repository-Pfad (Standard: aktiver Workspace).",
					},
					"workspaceId": map[string]any{
						"type":        "string",
						"description": "Optionale Workspace-ID für die persistente Release-Checkliste (Standard: aktiver Workspace).",
					},
					"workspaceName": map[string]any{
						"type":        "string",
						"description": "Optionaler Anzeigename für den Changelog-Entwurf.",
					},
				},
			},
		},
	}
}

func (s *Server) callForgeSyncTool(ctx context.Context, name string, rawArgs json.RawMessage) (callToolResult, bool) {
	switch name {
	case "zenit_forge_git_sync":
		return s.toolForgeGitSync(ctx, rawArgs), true
	case "zenit_forge_changelog":
		return s.toolForgeChangelog(ctx, rawArgs), true
	case "zenit_forge_release_publish":
		return s.toolForgeReleasePublish(ctx, rawArgs), true
	case "zenit_release_plan":
		return s.toolReleasePlan(ctx, rawArgs), true
	default:
		return callToolResult{}, false
	}
}

func (s *Server) requireForgeSyncRepoPath(explicitPath string) (string, error) {
	repoPath, err := s.resolveForgeRepoPath(explicitPath, false)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(repoPath) == "" {
		return "", fmt.Errorf("Repository-Pfad fehlt — bitte Parameter 'path' angeben oder einen Workspace konfigurieren")
	}
	return repoPath, nil
}

func boolOrDefault(v *bool, def bool) bool {
	if v == nil {
		return def
	}
	return *v
}

func (s *Server) toolForgeGitSync(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Action         string `json:"action"`
		Path           string `json:"path"`
		InstanceID     string `json:"instanceId"`
		Remote         string `json:"remote"`
		Branch         string `json:"branch"`
		Prune          bool   `json:"prune"`
		Tags           bool   `json:"tags"`
		Rebase         bool   `json:"rebase"`
		Autostash      bool   `json:"autostash"`
		CommitMessage  string `json:"commitMessage"`
		SetUpstream    bool   `json:"setUpstream"`
		PushTags       bool   `json:"pushTags"`
		ForceWithLease bool   `json:"forceWithLease"`
		Create         bool   `json:"create"`
		StartPoint     string `json:"startPoint"`
		TagName        string `json:"tagName"`
		TargetRef      string `json:"targetRef"`
		TagMessage     string `json:"tagMessage"`
		Annotated      *bool  `json:"annotated"`
		Push           bool   `json:"push"`
		UseTokenHTTPS  bool   `json:"useTokenHttps"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_forge_git_sync: %v", err))
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "status"
	}
	// Rewriting remote history needs a human decision; agents get no force-push path.
	if action == "push" && args.ForceWithLease {
		return toolError("Force-Push (forceWithLease) ist über MCP nicht erlaubt. Bitte den Force-Push selbst in der Zenit-Oberfläche oder per CLI ausführen.")
	}

	repoPath, err := s.requireForgeSyncRepoPath(args.Path)
	if err != nil {
		return toolError(err.Error())
	}

	svc, err := s.newForgeService()
	if err != nil {
		return toolError(err.Error())
	}

	runCtx := ensureContext(ctx)
	instanceID := strings.TrimSpace(args.InstanceID)

	switch action {
	case "status":
		status, err := svc.SyncStatus(runCtx, repoPath, instanceID)
		if err != nil {
			return toolError(fmt.Sprintf("Git-Sync-Status konnte nicht ermittelt werden: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"status": status,
		})

	case "fetch":
		res, err := svc.Fetch(runCtx, repoPath, gitforge.GitFetchRequest{
			InstanceID:    instanceID,
			Remote:        strings.TrimSpace(args.Remote),
			Prune:         args.Prune,
			Tags:          args.Tags,
			UseTokenHTTPS: args.UseTokenHTTPS,
		})
		if err != nil {
			return toolError(fmt.Sprintf("Git-Fetch fehlgeschlagen: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	case "pull":
		res, err := svc.Pull(runCtx, repoPath, gitforge.GitPullRequest{
			InstanceID:    instanceID,
			Remote:        strings.TrimSpace(args.Remote),
			Branch:        strings.TrimSpace(args.Branch),
			Rebase:        args.Rebase,
			Autostash:     args.Autostash,
			UseTokenHTTPS: args.UseTokenHTTPS,
		})
		if err != nil {
			return toolError(fmt.Sprintf("Git-Pull fehlgeschlagen: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	case "push":
		res, err := svc.Push(runCtx, repoPath, gitforge.GitPushRequest{
			InstanceID:     instanceID,
			Remote:         strings.TrimSpace(args.Remote),
			Branch:         strings.TrimSpace(args.Branch),
			CommitMessage:  strings.TrimSpace(args.CommitMessage),
			SetUpstream:    args.SetUpstream,
			PushTags:       args.PushTags,
			ForceWithLease: args.ForceWithLease,
			UseTokenHTTPS:  args.UseTokenHTTPS,
		})
		if err != nil {
			return toolError(fmt.Sprintf("Git-Push fehlgeschlagen: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	case "switch_branch":
		branch := strings.TrimSpace(args.Branch)
		if branch == "" {
			return toolError("Parameter 'branch' ist für action='switch_branch' erforderlich.")
		}
		res, err := svc.SwitchBranch(runCtx, repoPath, gitforge.SwitchBranchRequest{
			Branch:     branch,
			Create:     args.Create,
			StartPoint: strings.TrimSpace(args.StartPoint),
		})
		if err != nil {
			return toolError(fmt.Sprintf("Branch-Wechsel auf %q fehlgeschlagen: %v", branch, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	case "tag":
		tagName := strings.TrimSpace(args.TagName)
		if tagName == "" {
			return toolError("Parameter 'tagName' ist für action='tag' erforderlich.")
		}
		tagMessage := strings.TrimSpace(args.TagMessage)
		annotated := boolOrDefault(args.Annotated, tagMessage != "")
		res, err := svc.CreateAndPushTag(runCtx, repoPath, gitforge.CreateTagRequest{
			InstanceID:    instanceID,
			TagName:       tagName,
			TargetRef:     strings.TrimSpace(args.TargetRef),
			Message:       tagMessage,
			Annotated:     annotated,
			Push:          args.Push,
			UseTokenHTTPS: args.UseTokenHTTPS,
		})
		if err != nil {
			return toolError(fmt.Sprintf("Git-Tag %q konnte nicht erstellt/gepusht werden: %v", tagName, err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"tag":    res,
		})

	default:
		return toolError(fmt.Sprintf("Unbekannte Aktion %q für zenit_forge_git_sync (erlaubt: status, fetch, pull, push, switch_branch, tag).", args.Action))
	}
}

func (s *Server) toolForgeChangelog(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Path          string `json:"path"`
		InstanceID    string `json:"instanceId"`
		FromTag       string `json:"fromTag"`
		NextTag       string `json:"nextTag"`
		Bump          string `json:"bump"`
		FetchTags     bool   `json:"fetchTags"`
		UseTokenHTTPS bool   `json:"useTokenHttps"`
		MaxCommits    int    `json:"maxCommits"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_forge_changelog: %v", err))
	}

	bump := strings.ToLower(strings.TrimSpace(args.Bump))
	if bump != "" && bump != "patch" && bump != "minor" && bump != "major" && bump != "prerelease" {
		return toolError(fmt.Sprintf("Ungültiger SemVer-Bump %q für zenit_forge_changelog (erlaubt: patch, minor, major, prerelease).", args.Bump))
	}
	if args.MaxCommits < 0 {
		return toolError("Parameter 'maxCommits' darf nicht negativ sein.")
	}

	repoPath, err := s.requireForgeSyncRepoPath(args.Path)
	if err != nil {
		return toolError(err.Error())
	}

	svc, err := s.newForgeService()
	if err != nil {
		return toolError(err.Error())
	}

	res, err := svc.BuildReleaseChangelog(ensureContext(ctx), repoPath, gitforge.ChangelogRequest{
		InstanceID:    strings.TrimSpace(args.InstanceID),
		FromTag:       strings.TrimSpace(args.FromTag),
		NextTag:       strings.TrimSpace(args.NextTag),
		Bump:          bump,
		FetchTags:     args.FetchTags,
		UseTokenHTTPS: args.UseTokenHTTPS,
		MaxCommits:    args.MaxCommits,
	})
	if err != nil {
		return toolError(fmt.Sprintf("Release-Changelog konnte nicht generiert werden: %v", err))
	}

	return toolSuccessJSON(res)
}

func (s *Server) toolForgeReleasePublish(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Path                string `json:"path"`
		InstanceID          string `json:"instanceId"`
		Repo                string `json:"repo"`
		TagName             string `json:"tagName"`
		TargetRef           string `json:"targetRef"`
		Name                string `json:"name"`
		Body                string `json:"body"`
		Draft               bool   `json:"draft"`
		Prerelease          bool   `json:"prerelease"`
		WriteChangelogFile  *bool  `json:"writeChangelogFile"`
		CommitChangelog     *bool  `json:"commitChangelog"`
		CommitMessage       string `json:"commitMessage"`
		PushBranch          *bool  `json:"pushBranch"`
		CreateTag           *bool  `json:"createTag"`
		TagMessage          string `json:"tagMessage"`
		PushTag             *bool  `json:"pushTag"`
		PublishForgeRelease *bool  `json:"publishForgeRelease"`
		UseTokenHTTPS       bool   `json:"useTokenHttps"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_forge_release_publish: %v", err))
	}

	tagName := strings.TrimSpace(args.TagName)
	if tagName == "" {
		return toolError("Parameter 'tagName' ist für zenit_forge_release_publish erforderlich.")
	}

	repoPath, err := s.requireForgeSyncRepoPath(args.Path)
	if err != nil {
		return toolError(err.Error())
	}

	svc, err := s.newForgeService()
	if err != nil {
		return toolError(err.Error())
	}

	res, err := svc.PublishRelease(ensureContext(ctx), repoPath, gitforge.PublishReleaseRequest{
		InstanceID:          strings.TrimSpace(args.InstanceID),
		Repo:                strings.TrimSpace(args.Repo),
		TagName:             tagName,
		TargetRef:           strings.TrimSpace(args.TargetRef),
		Name:                strings.TrimSpace(args.Name),
		Body:                args.Body,
		Draft:               args.Draft,
		Prerelease:          args.Prerelease,
		WriteChangelogFile:  boolOrDefault(args.WriteChangelogFile, false),
		CommitChangelog:     boolOrDefault(args.CommitChangelog, false),
		CommitMessage:       strings.TrimSpace(args.CommitMessage),
		PushBranch:          boolOrDefault(args.PushBranch, false),
		CreateTag:           boolOrDefault(args.CreateTag, true),
		TagMessage:          strings.TrimSpace(args.TagMessage),
		PushTag:             boolOrDefault(args.PushTag, true),
		PublishForgeRelease: boolOrDefault(args.PublishForgeRelease, true),
		UseTokenHTTPS:       args.UseTokenHTTPS,
	})
	if err != nil {
		return toolError(fmt.Sprintf("Release %q konnte nicht veröffentlicht werden: %v", tagName, err))
	}

	return toolSuccessJSON(res)
}

func (s *Server) toolReleasePlan(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Path          string `json:"path"`
		WorkspaceID   string `json:"workspaceId"`
		WorkspaceName string `json:"workspaceName"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_release_plan: %v", err))
	}

	repoPath, err := s.requireForgeSyncRepoPath(args.Path)
	if err != nil {
		return toolError(err.Error())
	}

	wsID := strings.TrimSpace(args.WorkspaceID)
	if wsID == "" {
		wsID = strings.TrimSpace(s.workspaceID)
	}
	if wsID == "" {
		wsID = filepath.Base(repoPath)
	}
	wsName := strings.TrimSpace(args.WorkspaceName)
	if wsName == "" {
		wsName = filepath.Base(repoPath)
	}

	dataDir := strings.TrimSpace(s.dataDir)
	if dataDir == "" {
		dataDir = os.TempDir()
	}
	relSvc, err := releases.NewService(dataDir)
	if err != nil {
		return toolError(fmt.Sprintf("Release-Service konnte nicht initialisiert werden: %v", err))
	}

	plan, err := relSvc.Plan(ensureContext(ctx), wsID, wsName, repoPath)
	if err != nil {
		return toolError(fmt.Sprintf("Release-Plan konnte nicht erstellt werden: %v", err))
	}

	completed := 0
	for _, item := range plan.Checklist {
		if item.Done {
			completed++
		}
	}
	suggestedBump := inferSemVerBump(plan.LatestTag, plan.SuggestedNext)

	return toolSuccessJSON(map[string]any{
		"workspaceId":        plan.WorkspaceID,
		"workspaceName":      plan.WorkspaceName,
		"repoPath":           repoPath,
		"latestTag":          plan.LatestTag,
		"tags":               plan.Tags,
		"suggestedNext":      plan.SuggestedNext,
		"suggestedBump":      suggestedBump,
		"commitCount":        len(plan.Commits),
		"commits":            plan.Commits,
		"draftMarkdown":      plan.DraftMarkdown,
		"checklist":          plan.Checklist,
		"checklistCompleted": completed,
		"checklistTotal":     len(plan.Checklist),
		"ready":              len(plan.Checklist) > 0 && completed == len(plan.Checklist),
	})
}

func inferSemVerBump(latestTag, suggestedNext string) string {
	parseSemVer := func(tag string) (int, int, int, bool) {
		trimmed := strings.TrimPrefix(strings.TrimSpace(tag), "v")
		if idx := strings.IndexAny(trimmed, "-+"); idx >= 0 {
			trimmed = trimmed[:idx]
		}
		parts := strings.Split(trimmed, ".")
		if len(parts) < 3 {
			return 0, 0, 0, false
		}
		maj, err1 := strconv.Atoi(parts[0])
		min, err2 := strconv.Atoi(parts[1])
		pat, err3 := strconv.Atoi(parts[2])
		if err1 != nil || err2 != nil || err3 != nil {
			return 0, 0, 0, false
		}
		return maj, min, pat, true
	}

	oldMaj, oldMin, oldPat, okOld := parseSemVer(latestTag)
	newMaj, newMin, newPat, okNew := parseSemVer(suggestedNext)
	if !okNew {
		return "patch"
	}
	if !okOld {
		if newMaj > 0 {
			return "major"
		}
		if newMin > 0 {
			return "minor"
		}
		return "patch"
	}
	switch {
	case newMaj > oldMaj:
		return "major"
	case newMin > oldMin:
		return "minor"
	case newPat > oldPat:
		return "patch"
	default:
		return "none"
	}
}
