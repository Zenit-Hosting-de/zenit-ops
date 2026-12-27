package mcp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func (s *Server) buildPromptsList() promptsListResult {
	templates := config.NewDXStore(s.dataDir).ListTemplates("")
	prompts := make([]mcpPrompt, 0, len(templates))
	for _, tpl := range templates {
		prompts = append(prompts, mcpPrompt{
			Name:        tpl.ID,
			Description: formatPromptDescription(tpl),
			Arguments:   extractPromptArguments(tpl.Prompt),
		})
	}
	return promptsListResult{Prompts: prompts}
}

func (s *Server) getPrompt(name string, args map[string]string) (getPromptResult, *rpcError) {
	templates := config.NewDXStore(s.dataDir).ListTemplates("")
	var matched *config.SavedTemplate
	for i := range templates {
		if templates[i].ID == name {
			cp := templates[i]
			matched = &cp
			break
		}
	}
	if matched == nil {
		for i := range templates {
			if strings.EqualFold(templates[i].ID, name) {
				cp := templates[i]
				matched = &cp
				break
			}
		}
	}
	if matched == nil {
		return getPromptResult{}, &rpcError{
			Code:    errCodeInvalidParams,
			Message: fmt.Sprintf("Prompt not found: %s", name),
		}
	}

	rendered := renderPromptText(matched.Prompt, args)
	return getPromptResult{
		Description: formatPromptDescription(*matched),
		Messages: []promptMessage{
			{
				Role: "user",
				Content: promptMessageContent{
					Type: "text",
					Text: rendered,
				},
			},
		},
	}, nil
}

func formatPromptDescription(tpl config.SavedTemplate) string {
	title := strings.TrimSpace(tpl.Title)
	desc := strings.TrimSpace(tpl.Description)
	switch {
	case title != "" && desc != "":
		return title + " — " + desc
	case title != "":
		return title
	default:
		return desc
	}
}

func extractPromptArguments(promptText string) []mcpPromptArgument {
	seen := make(map[string]bool)
	args := []mcpPromptArgument{}

	remaining := promptText
	for {
		start := strings.Index(remaining, "{{")
		if start < 0 {
			break
		}
		remaining = remaining[start+2:]
		end := strings.Index(remaining, "}}")
		if end < 0 {
			break
		}
		key := strings.TrimSpace(remaining[:end])
		remaining = remaining[end+2:]
		if key == "" || seen[key] || strings.ContainsAny(key, " \t\r\n{}") {
			continue
		}
		seen[key] = true
		args = append(args, mcpPromptArgument{
			Name:        key,
			Description: fmt.Sprintf("Wert für Platzhalter {{%s}}.", key),
			Required:    false,
		})
	}

	if !seen["context"] {
		args = append(args, mcpPromptArgument{
			Name:        "context",
			Description: "Optionaler zusätzlicher Kontext, Ticket-Details oder Fokusdateien.",
			Required:    false,
		})
	}
	return args
}

func renderPromptText(promptText string, args map[string]string) string {
	if len(args) == 0 {
		return promptText
	}
	out := promptText
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var extras []string
	var extraContext string
	for _, k := range keys {
		val := strings.TrimSpace(args[k])
		if val == "" {
			continue
		}
		placeholder := "{{" + k + "}}"
		if strings.Contains(out, placeholder) {
			out = strings.ReplaceAll(out, placeholder, val)
			continue
		}
		if strings.EqualFold(k, "context") {
			extraContext = val
		} else {
			extras = append(extras, fmt.Sprintf("%s: %s", k, val))
		}
	}

	if len(extras) > 0 {
		out += "\n\n" + strings.Join(extras, "\n")
	}
	if extraContext != "" {
		out += "\n\nZusätzlicher Kontext:\n" + extraContext
	}
	return out
}

const (
	resourceURIAgentsMD   = "zenit://workspace/agents-md"
	resourceURIAgentBrief = "zenit://workspace/agent-brief"
	resourceURIHandoff    = "zenit://workspace/handoff"
	resourceURIMemory     = "zenit://workspace/memory"
	resourceURIContracts  = "zenit://workspace/contracts"
)

func (s *Server) buildResourcesList() resourcesListResult {
	return resourcesListResult{
		Resources: []mcpResource{
			{
				URI:         resourceURIAgentsMD,
				Name:        "AGENTS.md",
				Description: "Workspace agent operating instructions (AGENTS.md / .agent/AGENTS.md).",
				MimeType:    "text/markdown",
			},
			{
				URI:         resourceURIAgentBrief,
				Name:        "Agent Architecture Brief",
				Description: "Token-budgeted architectural orientation brief (.zenit-graph/agent-brief.md or dynamically generated from the Code Knowledge Graph).",
				MimeType:    "text/markdown",
			},
			{
				URI:         resourceURIHandoff,
				Name:        "Session Handoff",
				Description: "Latest compact session handoff (.agent/HANDOFF.md or handoff store).",
				MimeType:    "text/markdown",
			},
			{
				URI:         resourceURIMemory,
				Name:        "Long-Term Workspace Memory",
				Description: "Curated workspace ADRs, conventions, gotchas, and contracts (.agent/memory.md or memory store).",
				MimeType:    "text/markdown",
			},
			{
				URI:         resourceURIContracts,
				Name:        "CONTRACTS.md",
				Description: "Workspace API and architecture contracts (CONTRACTS.md / .agent/CONTRACTS.md).",
				MimeType:    "text/markdown",
			},
		},
	}
}

func (s *Server) readSafeWorkspaceFile(candidates ...string) (string, bool) {
	if strings.TrimSpace(s.workspacePath) == "" || isProtectedPath(s.workspacePath) {
		return "", false
	}
	cleanWS, resolvedWS, err := canonicalizePathForContainment(s.workspacePath, "")
	if err != nil || isProtectedPath(cleanWS) || isProtectedPath(resolvedWS) {
		return "", false
	}
	for _, rel := range candidates {
		full := filepath.Join(s.workspacePath, filepath.FromSlash(rel))
		if isProtectedPath(full) {
			continue
		}
		resolved, evalErr := filepath.EvalSymlinks(full)
		if evalErr != nil {
			continue
		}
		if isProtectedPath(resolved) || !isPathWithinAnyRoot(resolved, []string{resolvedWS}) {
			continue
		}
		info, statErr := os.Stat(resolved)
		if statErr != nil || info.IsDir() {
			continue
		}
		raw, readErr := os.ReadFile(resolved)
		if readErr != nil {
			continue
		}
		if text := strings.TrimSpace(string(raw)); text != "" {
			return text, true
		}
	}
	return "", false
}

func (s *Server) readResource(_ context.Context, uri string) (readResourceResult, *rpcError) {
	switch uri {
	case resourceURIAgentsMD:
		text, ok := s.readSafeWorkspaceFile("AGENTS.md", ".agent/AGENTS.md", ".agents/AGENTS.md")
		if !ok {
			text = "_No AGENTS.md found in workspace._"
		}
		return readResourceResult{
			Contents: []resourceContent{{URI: uri, MimeType: "text/markdown", Text: text}},
		}, nil

	case resourceURIAgentBrief:
		text, ok := s.readSafeWorkspaceFile(".zenit-graph/agent-brief.md")
		if !ok {
			g, idx, err := s.loadGraphV2Indexed()
			if err != nil {
				text = fmt.Sprintf("_Agent brief unavailable: %v_", err)
			} else {
				report := codegraph.GenerateAgentBrief(g, idx, s.workspacePath, graphV5DefaultBriefTokens)
				if strings.TrimSpace(report.BriefMarkdown) != "" {
					text = strings.TrimSpace(report.BriefMarkdown)
				} else {
					text = "_No architectural brief available for workspace._"
				}
			}
		}
		return readResourceResult{
			Contents: []resourceContent{{URI: uri, MimeType: "text/markdown", Text: text}},
		}, nil

	case resourceURIHandoff:
		text, ok := s.readSafeWorkspaceFile(".agent/HANDOFF.md", "HANDOFF.md", ".agents/HANDOFF.md")
		if !ok && s.handoffStore != nil {
			if rec, found := s.handoffStore.Latest(s.workspaceID); found {
				switch {
				case strings.TrimSpace(rec.Markdown) != "":
					text = strings.TrimSpace(rec.Markdown)
					ok = true
				case strings.TrimSpace(rec.ResumePrompt) != "":
					text = strings.TrimSpace(rec.ResumePrompt)
					ok = true
				default:
					text = fmt.Sprintf("# Session-Handoff: %s\n\n%s", rec.Title, rec.Summary)
					ok = true
				}
			}
		}
		if !ok {
			text = "_No session handoff found for workspace._"
		}
		return readResourceResult{
			Contents: []resourceContent{{URI: uri, MimeType: "text/markdown", Text: text}},
		}, nil

	case resourceURIMemory:
		text, ok := s.readSafeWorkspaceFile(".agent/memory.md", ".agents/memory.md")
		if !ok && s.memStore != nil {
			entries := s.memStore.Search(s.workspaceID, "", "")
			if len(entries) > 0 {
				var sb strings.Builder
				sb.WriteString("# Workspace Long-Term Memory\n")
				for _, e := range entries {
					fmt.Fprintf(&sb, "\n## [%s] %s\n%s\n", strings.ToUpper(string(e.Type)), e.Title, strings.TrimSpace(e.Content))
				}
				text = strings.TrimSpace(sb.String())
				ok = true
			}
		}
		if !ok {
			text = "_No workspace memory entries found._"
		}
		return readResourceResult{
			Contents: []resourceContent{{URI: uri, MimeType: "text/markdown", Text: text}},
		}, nil

	case resourceURIContracts:
		text, ok := s.readSafeWorkspaceFile("CONTRACTS.md", ".agent/CONTRACTS.md", ".agents/CONTRACTS.md")
		if !ok {
			text = "_No CONTRACTS.md found in workspace._"
		}
		return readResourceResult{
			Contents: []resourceContent{{URI: uri, MimeType: "text/markdown", Text: text}},
		}, nil

	default:
		return readResourceResult{}, &rpcError{
			Code:    errCodeResourceNotFound,
			Message: fmt.Sprintf("Resource not found: %s", uri),
		}
	}
}
