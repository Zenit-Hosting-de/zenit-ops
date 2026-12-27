package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/worktree"
)

// --- 3. zenit_subagents_manage ---

func (s *Server) toolSubagentsManage(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Action          string               `json:"action"`
		Category        string               `json:"category"`
		TemplateID      string               `json:"templateId"`
		TemplateIDs     []string             `json:"templateIds"`
		Overwrite       bool                 `json:"overwrite"`
		ID              string               `json:"id"`
		Name            string               `json:"name"`
		Ref             string               `json:"ref"`
		Spec            *config.SubagentSpec `json:"spec"`
		Title           string               `json:"title"`
		Description     string               `json:"description"`
		Icon            string               `json:"icon"`
		Tags            []string             `json:"tags"`
		DefaultPrompt   string               `json:"defaultPrompt"`
		Tier            string               `json:"tier"`
		Access          string               `json:"access"`
		Worktree        bool                 `json:"worktree"`
		Provider        string               `json:"provider"`
		Model           string               `json:"model"`
		Effort          string               `json:"effort"`
		Rules           []string             `json:"rules"`
		AllowedMCPTools []string             `json:"allowedMcpTools"`
		MaxTokens       int64                `json:"maxTokens"`
		TimeoutSec      int                  `json:"timeoutSec"`
		EscalateOnRetry bool                 `json:"escalateOnRetry"`
		Body            string               `json:"body"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_subagents_manage: %v", err))
	}
	if strings.TrimSpace(s.workspacePath) == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return toolError("Geschützter Pfad darf nicht verwaltet werden.")
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "list"
	}

	switch action {
	case "list":
		agents, err := config.ListSubagents(s.workspacePath)
		if err != nil {
			return toolError(fmt.Sprintf("Subagents konnten nicht geladen werden: %v", err))
		}
		specs := make([]config.SubagentSpec, 0, len(agents))
		for _, a := range agents {
			if a.Spec != nil {
				specs = append(specs, *a.Spec)
			}
		}
		return toolSuccessJSON(map[string]any{
			"action":        action,
			"workspaceId":   s.workspaceID,
			"workspacePath": s.workspacePath,
			"count":         len(specs),
			"agents":        specs,
		})

	case "catalog":
		catFilter := strings.ToLower(strings.TrimSpace(args.Category))
		installedIDs := make(map[string]bool)
		if existing, err := config.ListSubagents(s.workspacePath); err == nil {
			for _, a := range existing {
				if a.Spec != nil && a.Spec.ID != "" {
					installedIDs[strings.ToLower(a.Spec.ID)] = true
				}
			}
		}

		type catalogItem struct {
			config.SubagentTemplate
			Installed bool `json:"installed"`
		}
		rawCatalog := config.BuiltinSubagentCatalog()
		items := make([]catalogItem, 0, len(rawCatalog))
		for _, tpl := range rawCatalog {
			if catFilter != "" && !strings.EqualFold(tpl.Category, catFilter) {
				continue
			}
			items = append(items, catalogItem{
				SubagentTemplate: tpl,
				Installed:        installedIDs[strings.ToLower(tpl.ID)],
			})
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"category":   catFilter,
			"categories": config.SubagentCategories(),
			"count":      len(items),
			"templates":  items,
		})

	case "install":
		ids := make([]string, 0, len(args.TemplateIDs)+1)
		for _, tid := range args.TemplateIDs {
			if trimmed := strings.TrimSpace(tid); trimmed != "" {
				ids = append(ids, trimmed)
			}
		}
		singleID := strings.TrimSpace(args.TemplateID)
		if singleID == "" && len(ids) == 0 {
			singleID = firstNonEmptyString(args.ID, args.Name)
		}

		if len(ids) > 0 || strings.EqualFold(singleID, "all") || singleID == "*" || strings.EqualFold(singleID, "recommended") {
			if singleID != "" {
				ids = append([]string{singleID}, ids...)
			}
			installed, err := config.InstallSubagentBundle(s.workspacePath, ids, args.Overwrite)
			if err != nil {
				return toolError(fmt.Sprintf("Subagent-Vorlagen konnten nicht installiert werden: %v", err))
			}
			if installed == nil {
				installed = []config.SubagentSpec{}
			}
			return toolSuccessJSON(map[string]any{
				"action":    action,
				"count":     len(installed),
				"installed": installed,
			})
		}

		if singleID == "" {
			return toolError("Parameter 'templateId' oder 'templateIds' ist für action='install' erforderlich.")
		}
		spec, err := config.InstallSubagentTemplate(s.workspacePath, singleID, args.Overwrite)
		if err != nil {
			return toolError(fmt.Sprintf("Subagent-Vorlage %q konnte nicht installiert werden: %v", singleID, err))
		}
		return toolSuccessJSON(map[string]any{
			"action":    action,
			"installed": spec,
		})

	case "save":
		var spec config.SubagentSpec
		if args.Spec != nil {
			spec = *args.Spec
		}
		if strings.TrimSpace(args.ID) != "" {
			spec.ID = strings.TrimSpace(args.ID)
		}
		if strings.TrimSpace(args.Name) != "" {
			spec.Name = strings.TrimSpace(args.Name)
		}
		if strings.TrimSpace(args.Title) != "" {
			spec.Title = strings.TrimSpace(args.Title)
		}
		if strings.TrimSpace(args.Description) != "" {
			spec.Description = strings.TrimSpace(args.Description)
		}
		if strings.TrimSpace(args.Category) != "" {
			spec.Category = strings.TrimSpace(args.Category)
		}
		if strings.TrimSpace(args.Icon) != "" {
			spec.Icon = strings.TrimSpace(args.Icon)
		}
		if len(args.Tags) > 0 {
			spec.Tags = args.Tags
		}
		if strings.TrimSpace(args.DefaultPrompt) != "" {
			spec.DefaultPrompt = strings.TrimSpace(args.DefaultPrompt)
		}
		if strings.TrimSpace(args.Tier) != "" {
			spec.Tier = strings.TrimSpace(args.Tier)
		}
		if strings.TrimSpace(args.Access) != "" {
			spec.Access = strings.TrimSpace(args.Access)
		}
		if args.Worktree {
			spec.Worktree = true
		}
		if strings.TrimSpace(args.Provider) != "" {
			spec.Provider = strings.TrimSpace(args.Provider)
		}
		if strings.TrimSpace(args.Model) != "" {
			spec.Model = strings.TrimSpace(args.Model)
		}
		if strings.TrimSpace(args.Effort) != "" {
			spec.Effort = strings.TrimSpace(args.Effort)
		}
		if len(args.Rules) > 0 {
			spec.Rules = args.Rules
		}
		if len(args.AllowedMCPTools) > 0 {
			spec.AllowedMCPTools = args.AllowedMCPTools
		}
		if args.MaxTokens > 0 {
			spec.MaxTokens = args.MaxTokens
		}
		if args.TimeoutSec > 0 {
			spec.TimeoutSec = args.TimeoutSec
		}
		if args.EscalateOnRetry {
			spec.EscalateOnRetry = true
		}
		if strings.TrimSpace(args.Body) != "" {
			spec.Body = args.Body
		}

		saved, err := config.SaveSubagentSpec(s.workspacePath, spec)
		if err != nil {
			return toolError(fmt.Sprintf("Subagent konnte nicht gespeichert werden: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"saved":  saved,
		})

	case "delete":
		ref := firstNonEmptyString(args.ID, args.Name, args.Ref)
		if ref == "" {
			return toolError("Parameter 'id' (oder 'name') ist für action='delete' erforderlich.")
		}
		if err := config.DeleteSubagentSpec(s.workspacePath, ref); err != nil {
			return toolError(fmt.Sprintf("Subagent %q konnte nicht gelöscht werden: %v", ref, err))
		}
		return toolSuccessJSON(map[string]any{
			"action":  action,
			"ok":      true,
			"deleted": ref,
		})

	default:
		return toolError(fmt.Sprintf("Unbekannte Aktion %q für zenit_subagents_manage (erlaubt: list, catalog, install, save, delete).", args.Action))
	}
}

// --- 7. zenit_worktree_manage ---

func (s *Server) resolveListedWorktree(ctx context.Context, ref string) (worktree.WorktreeInfo, error) {
	needle := strings.TrimSpace(ref)
	if needle == "" {
		return worktree.WorktreeInfo{}, fmt.Errorf("Parameter 'worktreePath' (oder 'branch'/'name') ist erforderlich.")
	}
	if isProtectedPath(needle) {
		return worktree.WorktreeInfo{}, fmt.Errorf("Geschützter Pfad ist für Worktree-Operationen nicht erlaubt.")
	}

	listResp, err := worktree.List(ctx, s.dataDir, s.workspaceID, s.workspacePath)
	if err != nil {
		return worktree.WorktreeInfo{}, fmt.Errorf("Git-Worktrees konnten nicht ermittelt werden: %v", err)
	}

	needleAbs, needleResolved := canonicalMatchVariants(needle)

	for _, wt := range listResp.Worktrees {
		wtAbs, wtResolved := canonicalMatchVariants(wt.Path)
		if wt.Path == needle || (needleAbs != "" && wtAbs == needleAbs) || (needleResolved != "" && wtResolved == needleResolved) {
			return wt, nil
		}
	}
	for _, wt := range listResp.Worktrees {
		if strings.EqualFold(wt.ID, needle) || strings.EqualFold(wt.Branch, needle) || strings.EqualFold(filepath.Base(wt.Path), needle) {
			return wt, nil
		}
	}
	return worktree.WorktreeInfo{}, fmt.Errorf("Worktree %q wurde im Repository %s nicht gefunden.", needle, s.workspacePath)
}

func (s *Server) toolWorktreeManage(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Action           string `json:"action"`
		WorktreePath     string `json:"worktreePath"`
		Path             string `json:"path"`
		Name             string `json:"name"`
		ID               string `json:"id"`
		Branch           string `json:"branch"`
		SourceBranch     string `json:"sourceBranch"`
		BaseRef          string `json:"baseRef"`
		MaxBytes         int    `json:"maxBytes"`
		Strategy         string `json:"strategy"`
		ForceDirtySource bool   `json:"forceDirtySource"`
		DeleteAfterMerge bool   `json:"deleteAfterMerge"`
		DeleteBranch     bool   `json:"deleteBranch"`
		CommitMessage    string `json:"commitMessage"`
		Force            bool   `json:"force"`
		Reason           string `json:"reason"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_worktree_manage: %v", err))
	}
	if strings.TrimSpace(s.workspacePath) == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return toolError("Geschützter Pfad darf nicht verwaltet werden.")
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		return toolError("Parameter 'action' ist erforderlich (diff, merge, remove, prune, lock, unlock).")
	}

	runCtx := ensureContext(ctx)
	wtRef := firstNonEmptyString(args.WorktreePath, args.Path, args.Name, args.ID, args.Branch)

	switch action {
	case "diff":
		if args.MaxBytes < 0 {
			return toolError("Parameter 'maxBytes' darf nicht negativ sein.")
		}
		wt, err := s.resolveListedWorktree(runCtx, wtRef)
		if err != nil {
			return toolError(err.Error())
		}
		var (
			summary worktree.DiffSummary
			diffErr error
		)
		if baseRef := strings.TrimSpace(args.BaseRef); baseRef != "" {
			summary, diffErr = worktree.DiffAgainst(runCtx, wt.Path, baseRef, args.MaxBytes)
		} else {
			summary, diffErr = worktree.Diff(runCtx, wt.Path, args.MaxBytes)
		}
		if diffErr != nil {
			return toolError(fmt.Sprintf("Worktree-Diff fehlgeschlagen: %v", diffErr))
		}
		if summary.ChangedFiles == nil {
			summary.ChangedFiles = []string{}
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"diff":   summary,
		})

	case "merge":
		sourceBranch := firstNonEmptyString(args.SourceBranch, args.Branch)
		if sourceBranch == "" && wtRef != "" {
			wt, err := s.resolveListedWorktree(runCtx, wtRef)
			if err != nil {
				return toolError(err.Error())
			}
			sourceBranch = strings.TrimSpace(wt.Branch)
		}
		if sourceBranch == "" {
			return toolError("Parameter 'branch' (oder 'worktreePath') ist für action='merge' erforderlich.")
		}
		res, err := worktree.MergeIntoMain(runCtx, s.workspacePath, sourceBranch, worktree.MergeOptions{
			Strategy:         strings.TrimSpace(args.Strategy),
			ForceDirtySource: args.ForceDirtySource,
			DeleteAfterMerge: args.DeleteAfterMerge,
			DeleteBranch:     args.DeleteBranch,
			CommitMessage:    strings.TrimSpace(args.CommitMessage),
		})
		if err != nil {
			return toolError(fmt.Sprintf("Worktree-Merge fehlgeschlagen: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	case "remove":
		wt, err := s.resolveListedWorktree(runCtx, wtRef)
		if err != nil {
			return toolError(err.Error())
		}
		if wt.IsMain {
			return toolError("Haupt-Worktree darf nicht entfernt werden.")
		}
		if err := worktree.Remove(runCtx, s.workspacePath, wt.Path, args.Force, worktree.RemoveOptions{
			DeleteBranch: args.DeleteBranch,
		}); err != nil {
			return toolError(fmt.Sprintf("Worktree konnte nicht entfernt werden: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action":       action,
			"ok":           true,
			"worktreePath": wt.Path,
			"branch":       wt.Branch,
			"force":        args.Force,
			"deleteBranch": args.DeleteBranch,
		})

	case "prune":
		out, err := worktree.Prune(runCtx, s.workspacePath)
		if err != nil {
			return toolError(fmt.Sprintf("Worktree-Prune fehlgeschlagen: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"ok":     true,
			"output": out,
		})

	case "lock":
		wt, err := s.resolveListedWorktree(runCtx, wtRef)
		if err != nil {
			return toolError(err.Error())
		}
		if wt.IsMain {
			return toolError("Haupt-Worktree kann nicht gesperrt werden.")
		}
		reason := strings.TrimSpace(args.Reason)
		if err := worktree.LockWorktree(runCtx, s.workspacePath, wt.Path, reason); err != nil {
			return toolError(fmt.Sprintf("Worktree konnte nicht gesperrt werden: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action":       action,
			"ok":           true,
			"worktreePath": wt.Path,
			"branch":       wt.Branch,
			"reason":       reason,
			"lockedAt":     time.Now().UTC(),
		})

	case "unlock":
		wt, err := s.resolveListedWorktree(runCtx, wtRef)
		if err != nil {
			return toolError(err.Error())
		}
		if wt.IsMain {
			return toolError("Haupt-Worktree kann nicht entsperrt werden.")
		}
		if err := worktree.UnlockWorktree(runCtx, s.workspacePath, wt.Path); err != nil {
			return toolError(fmt.Sprintf("Worktree konnte nicht entsperrt werden: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action":       action,
			"ok":           true,
			"worktreePath": wt.Path,
			"branch":       wt.Branch,
		})

	default:
		return toolError(fmt.Sprintf("Unbekannte Aktion %q für zenit_worktree_manage (erlaubt: diff, merge, remove, prune, lock, unlock).", args.Action))
	}
}
