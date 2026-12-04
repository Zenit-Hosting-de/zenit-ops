package autopilot

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

func isOrchestratorHubLayer(l config.LayerConfig) bool {
	role := strings.ToLower(strings.TrimSpace(l.Role))
	switch role {
	case "orchestrator", "master", "controller", "hub":
		return true
	}
	if strings.EqualFold(strings.TrimSpace(l.Access), config.AccessReadOnly) {
		return true
	}
	return false
}

func layerOrderRank(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "ui-lib", "uilib", "shared", "contracts", "sdk":
		return 0
	case "backend", "api", "server":
		return 1
	case "daemon", "worker", "service", "agent":
		return 2
	case "frontend", "web", "app", "ui", "client":
		return 3
	default:
		return 4
	}
}

// DecomposeInstant deterministically breaks a Goal into dependency-ordered TicketDrafts
// across ws.Layers (excluding read-only orchestrator hub layers).
// Ordering: ui-lib -> backend -> daemon/worker -> frontend -> other.
// If the workspace is single-repo or has fewer than 2 actionable layers, 3 structured stages
// (Architektur & Implementierung -> Tests & Verifikation -> Release & Dokumentation) are emitted.
func DecomposeInstant(ws config.Workspace, goal Goal) []TicketDraft {
	prio := goal.Priority
	if prio == "" {
		prio = tasks.PriorityMedium
	}

	targetSet := make(map[string]bool, len(goal.TargetLayers))
	for _, tl := range goal.TargetLayers {
		if trimmed := strings.ToLower(strings.TrimSpace(tl)); trimmed != "" {
			targetSet[trimmed] = true
		}
	}

	type rankedLayer struct {
		cfg   config.LayerConfig
		rank  int
		index int
	}

	actionable := make([]rankedLayer, 0, len(ws.Layers))
	for i, l := range ws.Layers {
		if isOrchestratorHubLayer(l) {
			continue
		}
		if len(targetSet) > 0 {
			if !targetSet[strings.ToLower(strings.TrimSpace(l.ID))] && !targetSet[strings.ToLower(strings.TrimSpace(l.Name))] {
				continue
			}
		}
		actionable = append(actionable, rankedLayer{
			cfg:   l,
			rank:  layerOrderRank(l.Role),
			index: i,
		})
	}

	goalDesc := strings.TrimSpace(goal.Description)
	if goalDesc == "" {
		goalDesc = goal.Title
	}

	// Single-repo or <= 1 actionable layer -> 3 structured stages.
	if len(actionable) <= 1 {
		targetLayer := ""
		layerHint := ""
		if len(actionable) == 1 {
			targetLayer = actionable[0].cfg.ID
			layerHint = fmt.Sprintf(" (Ebene: %s)", actionable[0].cfg.Name)
		}
		return []TicketDraft{
			{
				Title:       fmt.Sprintf("[1/3] Architektur & Implementierung: %s", goal.Title),
				Description: fmt.Sprintf("Analysiere die Anforderungen%s und implementiere die Kernlogik sauber entlang der bestehenden Architektur.\n\nZielbeschreibung:\n%s", layerHint, goalDesc),
				Priority:    prio,
				TargetLayer: targetLayer,
				Tags:        []string{"autopilot", "implementation"},
			},
			{
				Title:          fmt.Sprintf("[2/3] Tests & Verifikation: %s", goal.Title),
				Description:    fmt.Sprintf("Ergänze gezielte Unit-/Integrationstests%s, prüfe Edge-Cases, Race-Safety und stelle sicher, dass Build & Testsuite grün sind.\n\nZielbeschreibung:\n%s", layerHint, goalDesc),
				Priority:       prio,
				TargetLayer:    targetLayer,
				Tags:           []string{"autopilot", "verification", "tests"},
				DependsOnIndex: []int{0},
			},
			{
				Title:          fmt.Sprintf("[3/3] Release & Dokumentation: %s", goal.Title),
				Description:    fmt.Sprintf("Finalisiere Dokumentation, Changelog/Release-Hinweise und Handoff-Zusammenfassung%s.\n\nZielbeschreibung:\n%s", layerHint, goalDesc),
				Priority:       prio,
				TargetLayer:    targetLayer,
				Tags:           []string{"autopilot", "release", "docs"},
				DependsOnIndex: []int{1},
			},
		}
	}

	sort.SliceStable(actionable, func(i, j int) bool {
		if actionable[i].rank != actionable[j].rank {
			return actionable[i].rank < actionable[j].rank
		}
		return actionable[i].index < actionable[j].index
	})

	drafts := make([]TicketDraft, 0, len(actionable))
	var prevRankIndices []int
	var curRankIndices []int
	lastRank := -1

	for i, rl := range actionable {
		if lastRank != -1 && rl.rank != lastRank {
			prevRankIndices = curRankIndices
			curRankIndices = nil
		}
		lastRank = rl.rank

		layerLabel := strings.TrimSpace(rl.cfg.Name)
		if layerLabel == "" {
			layerLabel = rl.cfg.ID
		}
		roleTag := strings.ToLower(strings.TrimSpace(rl.cfg.Role))
		tags := []string{"autopilot"}
		if roleTag != "" {
			tags = append(tags, roleTag)
		}

		var deps []int
		if len(prevRankIndices) > 0 {
			deps = append([]int(nil), prevRankIndices...)
		}

		desc := fmt.Sprintf(
			"Setze das Ziel %q in der Ebene %s (%s) um. Berücksichtige bestehende Contracts/Schnittstellen und führe Tests/Builds für diese Ebene aus.\n\nZielbeschreibung:\n%s",
			goal.Title, layerLabel, rl.cfg.ID, goalDesc,
		)
		if len(deps) > 0 {
			depNames := make([]string, 0, len(deps))
			for _, di := range deps {
				depNames = append(depNames, drafts[di].TargetLayer)
			}
			desc += fmt.Sprintf("\n\nAbhängig von vorgelagerten Ebenen: %s.", strings.Join(depNames, ", "))
		}

		drafts = append(drafts, TicketDraft{
			Title:          fmt.Sprintf("[%s] %s", layerLabel, goal.Title),
			Description:    desc,
			Priority:       prio,
			TargetLayer:    rl.cfg.ID,
			Tags:           tags,
			DependsOnIndex: deps,
		})
		curRankIndices = append(curRankIndices, i)
	}

	return drafts
}

// MaterializeTickets persists all TicketDrafts into taskStore under wsID and goalID,
// resolving every DependsOnIndex into the real created task IDs.
func MaterializeTickets(taskStore *tasks.Store, wsID, goalID string, drafts []TicketDraft) ([]tasks.Task, error) {
	if taskStore == nil {
		return nil, fmt.Errorf("%w: task store is nil", ErrInvalidGoal)
	}
	if len(drafts) == 0 {
		return []tasks.Task{}, nil
	}

	created := make([]tasks.Task, len(drafts))
	needsBackfill := make([]int, 0)

	for i, d := range drafts {
		prio := d.Priority
		if prio == "" {
			prio = tasks.PriorityMedium
		}
		deps := make([]string, 0, len(d.DependsOnIndex))
		hasForward := false
		for _, depIdx := range d.DependsOnIndex {
			if depIdx < 0 || depIdx >= len(drafts) || depIdx == i {
				continue
			}
			if depIdx < i {
				deps = append(deps, created[depIdx].ID)
			} else {
				hasForward = true
			}
		}

		t, err := taskStore.Create(wsID, tasks.Task{
			Title:       d.Title,
			Description: d.Description,
			Status:      tasks.StatusBacklog,
			Priority:    prio,
			TargetLayer: d.TargetLayer,
			Tags:        d.Tags,
			GoalID:      goalID,
			DependsOn:   deps,
		})
		if err != nil {
			return nil, fmt.Errorf("create materialized task %d (%s): %w", i, d.Title, err)
		}
		created[i] = t
		if hasForward {
			needsBackfill = append(needsBackfill, i)
		}
	}

	for _, i := range needsBackfill {
		d := drafts[i]
		deps := make([]string, 0, len(d.DependsOnIndex))
		for _, depIdx := range d.DependsOnIndex {
			if depIdx < 0 || depIdx >= len(created) || depIdx == i {
				continue
			}
			deps = append(deps, created[depIdx].ID)
		}
		updated, err := taskStore.Update(wsID, created[i].ID, tasks.TaskPatch{
			DependsOn: &deps,
		})
		if err != nil {
			return nil, fmt.Errorf("backfill dependencies for task %s: %w", created[i].ID, err)
		}
		created[i] = updated
	}

	return created, nil
}

// BuildAIDecomposePrompt generates a concise prompt for an AI planner agent to analyze
// the workspace layers and output a JSON array of TicketDrafts.
func BuildAIDecomposePrompt(ws config.Workspace, goal Goal) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Zerlege das folgende Entwicklungsziel für den Workspace %q (%s) in konkrete, abhängigkeitsgeordnete Arbeitspakete (TicketDrafts).\n\n", ws.Name, ws.ID)
	fmt.Fprintf(&sb, "## Ziel\n- **Titel:** %s\n- **Priorität:** %s\n", goal.Title, goal.Priority)
	if goal.TargetReleaseTag != "" {
		fmt.Fprintf(&sb, "- **Ziel-Release:** %s\n", goal.TargetReleaseTag)
	}
	if strings.TrimSpace(goal.Description) != "" {
		fmt.Fprintf(&sb, "- **Beschreibung:**\n%s\n", strings.TrimSpace(goal.Description))
	}

	sb.WriteString("\n## Verfügbare Workspace-Ebenen\n")
	if len(ws.Layers) == 0 {
		sb.WriteString("- (Single-Repo Workspace ohne konfigurierte Layer)\n")
	} else {
		for _, l := range ws.Layers {
			if isOrchestratorHubLayer(l) {
				continue
			}
			fmt.Fprintf(&sb, "- `%s` (%s, Rolle: %s, Pfad: %s)\n", l.ID, l.Name, l.Role, l.Path)
		}
	}

	sb.WriteString("\n## Erwartetes Ausgabeformat\n")
	sb.WriteString("Gib ausschließlich ein gültiges JSON-Array aus `TicketDraft`-Objekten zurück:\n")
	sb.WriteString("```json\n")
	sb.WriteString(`[{"title":"...","description":"...","priority":"high","targetLayer":"backend","tags":["autopilot"],"dependsOnIndex":[0]}]`)
	sb.WriteString("\n```\n")
	sb.WriteString("Regeln: Halte Tickets fokussiert, ordne Abhängigkeiten zyklenfrei über `dependsOnIndex` (0-basierter Index im Array) und priorisiere Shared/UI-Lib → Backend → Daemon/Worker → Frontend.")
	return sb.String()
}
