package runner

import (
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const contextPreviewMaxRunes = 240

// ContextSection represents a single context layer injected into an agent prompt,
// including its toggle state, exact character/token estimates, and a short preview excerpt.
type ContextSection struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Enabled bool   `json:"enabled"`
	Tokens  int64  `json:"tokens"`
	Chars   int    `json:"chars"`
	Preview string `json:"preview,omitempty"`
}

// ContextBreakdown reports the estimated token budget across every injected context layer
// and the user's prompt before starting a job.
type ContextBreakdown struct {
	WorkspaceID  string           `json:"workspaceId"`
	LayerID      string           `json:"layerId,omitempty"`
	PolicyTokens int64            `json:"policyTokens"`
	MemoryTokens int64            `json:"memoryTokens"`
	GraphTokens  int64            `json:"graphTokens"`
	SSHTokens    int64            `json:"sshTokens"`
	PromptTokens int64            `json:"promptTokens"`
	TotalTokens  int64            `json:"totalTokens"`
	Sections     []ContextSection `json:"sections"`
}

// PreviewContext computes the exact context breakdown for a prospective job without enqueueing it,
// using the same policy, memory, SSH, and codegraph rendering pipeline as EnqueueWithOptions.
func (r *Runner) PreviewContext(ws config.Workspace, mode, prompt, layerID string, opts ContextOptions) ContextBreakdown {
	mode = strings.TrimSpace(mode)
	if mode == "" {
		mode = "chat"
	}
	layerID = strings.TrimSpace(layerID)

	pol := config.DefaultPolicy()
	if r.store != nil {
		if loaded, err := r.store.GetPolicy(ws.ID); err == nil {
			pol = loaded
		}
	}

	includePolicies := boolOrTrue(opts.IncludePolicies)
	var policyBlock string
	if includePolicies {
		spoc := buildSPOCPrompt(pol, mode, prompt)
		if prompt != "" && strings.HasSuffix(spoc, prompt) {
			policyBlock = spoc[:len(spoc)-len(prompt)]
		} else {
			policyBlock = spoc
		}
	}

	r.mu.Lock()
	sshStore := r.sshStore
	memStore := r.memoryStore
	r.mu.Unlock()

	targetDir := ws.Path
	if layerID != "" {
		for _, l := range ws.Layers {
			if l.ID == layerID {
				if resolved := config.ResolveLayerPath(ws.Path, l.Path, l.Role); resolved != "" {
					targetDir = resolved
				}
				break
			}
		}
	}

	includeMemory := boolOrTrue(opts.IncludeMemory)
	var memoryBlock string
	if includeMemory {
		if memStore != nil {
			memoryBlock = memStore.RenderRelevantPromptBlock(ws.ID, prompt, 3000)
		}
		if memoryBlock == "" {
			memoryBlock = config.RenderMemoryPromptBlock(targetDir)
		}
		if memoryBlock == "" && ws.Path != "" && ws.Path != targetDir {
			memoryBlock = config.RenderMemoryPromptBlock(ws.Path)
		}
	}

	includeGraph := boolOrTrue(opts.IncludeGraph)
	var graphBlock string
	if includeGraph {
		graphBlock = codegraph.RenderPromptGraphBlock(targetDir, prompt, 1800)
	}

	includeSSH := boolOrTrue(opts.IncludeSSH)
	var sshBlock string
	if includeSSH && sshStore != nil && len(ws.SSHGroups) > 0 {
		sshBlock = sshStore.RenderAgentSSHContext(ws.SSHGroups, ws.ID, layerID)
	}

	policyTokens := estimateContextTokens(policyBlock)
	memoryTokens := estimateContextTokens(memoryBlock)
	graphTokens := estimateContextTokens(graphBlock)
	sshTokens := estimateContextTokens(sshBlock)
	promptTokens := estimateContextTokens(prompt)

	sections := []ContextSection{
		{
			ID:      "policies",
			Label:   "Policies & SPOC-Regeln",
			Enabled: includePolicies,
			Tokens:  policyTokens,
			Chars:   len(policyBlock),
			Preview: trimContextPreview(policyBlock, contextPreviewMaxRunes),
		},
		{
			ID:      "memory",
			Label:   "Long-Term Memory",
			Enabled: includeMemory,
			Tokens:  memoryTokens,
			Chars:   len(memoryBlock),
			Preview: trimContextPreview(memoryBlock, contextPreviewMaxRunes),
		},
		{
			ID:      "graph",
			Label:   "Code Knowledge Graph",
			Enabled: includeGraph,
			Tokens:  graphTokens,
			Chars:   len(graphBlock),
			Preview: trimContextPreview(graphBlock, contextPreviewMaxRunes),
		},
		{
			ID:      "ssh",
			Label:   "SSH-Gruppen & Server",
			Enabled: includeSSH,
			Tokens:  sshTokens,
			Chars:   len(sshBlock),
			Preview: trimContextPreview(sshBlock, contextPreviewMaxRunes),
		},
		{
			ID:      "prompt",
			Label:   "Prompt",
			Enabled: true,
			Tokens:  promptTokens,
			Chars:   len(prompt),
			Preview: trimContextPreview(prompt, contextPreviewMaxRunes),
		},
	}

	return ContextBreakdown{
		WorkspaceID:  ws.ID,
		LayerID:      layerID,
		PolicyTokens: policyTokens,
		MemoryTokens: memoryTokens,
		GraphTokens:  graphTokens,
		SSHTokens:    sshTokens,
		PromptTokens: promptTokens,
		TotalTokens:  policyTokens + memoryTokens + graphTokens + sshTokens + promptTokens,
		Sections:     sections,
	}
}

func estimateContextTokens(s string) int64 {
	if len(s) == 0 {
		return 0
	}
	return int64((len(s) + 3) / 4)
}

func trimContextPreview(s string, maxRunes int) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	if len(runes) <= maxRunes {
		return trimmed
	}
	return strings.TrimSpace(string(runes[:maxRunes])) + "…"
}
