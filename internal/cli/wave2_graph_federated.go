package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// ---------------------------------------------------------------------------
// 2. zenit-ops graph-federated [path] [--workspaces id1,id2] [--impact <target>] [--json]
// ---------------------------------------------------------------------------

type federatedCLIOutput struct {
	*codegraph.FederatedGraphSummary
	Impact *codegraph.ImpactReport `json:"impact,omitempty"`
}

func runGraphFederated(args []string, stdout, stderr io.Writer, dataDir string) int {
	repoArg := "."
	pathSet := false
	var workspaceSelectors []string
	impactTarget := ""
	maxHops := cliWave2DefaultFederatedHops
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--workspaces" || arg == "-w":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --workspaces benötigt eine kommaseparierte Liste von Workspace-IDs.")
				return 2
			}
			i++
			workspaceSelectors = append(workspaceSelectors, splitCSVItems(args[i])...)
		case strings.HasPrefix(arg, "--workspaces="):
			workspaceSelectors = append(workspaceSelectors, splitCSVItems(strings.TrimPrefix(arg, "--workspaces="))...)
		case arg == "--impact" || arg == "-i":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --impact benötigt einen Zielknoten, Dateipfad oder eine API-Route.")
				return 2
			}
			i++
			impactTarget = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--impact="):
			impactTarget = strings.TrimSpace(strings.TrimPrefix(arg, "--impact="))
		case arg == "--hops":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --hops benötigt eine positive Ganzzahl.")
				return 2
			}
			i++
			n, err := parsePositiveIntArg(args[i])
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --hops %q (erwartet >= 1).\n", args[i])
				return 2
			}
			maxHops = n
		case strings.HasPrefix(arg, "--hops="):
			raw := strings.TrimPrefix(arg, "--hops=")
			n, err := parsePositiveIntArg(raw)
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --hops %q (erwartet >= 1).\n", raw)
				return 2
			}
			maxHops = n
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := parseCLIBoolArg(arg, "--json=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-federated [pfad] [--workspaces id1,id2] [--impact <ziel>] [--hops 4] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für graph-federated: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für graph-federated: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	resolvedDataDir := resolveDataDir(dataDir)
	var (
		fed *codegraph.FederatedGraphSummary
		err error
	)

	if len(workspaceSelectors) > 0 {
		workspaces, resolveErr := resolveWorkspacesBySelectors(resolvedDataDir, workspaceSelectors)
		if resolveErr != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", resolveErr)
			return 1
		}
		fed, err = codegraph.BuildMultiWorkspaceGraph(workspaces, nil)
	} else {
		absPath, dirErr := resolveExistingDir(repoArg)
		if dirErr != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", dirErr)
			return 1
		}
		ws := resolveWorkspaceConfigForCLI(resolvedDataDir, absPath)
		fed, err = codegraph.BuildFederatedGraph(ws, nil)
	}
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Aufbau des föderierten Code-Graphs: %v\n", err)
		return 1
	}

	var impactReport *codegraph.ImpactReport
	if impactTarget != "" {
		rep := codegraph.SimulateFederatedImpact(fed, impactTarget, maxHops)
		impactReport = &rep
	}

	if asJSON {
		return writeCLIJSON(stdout, federatedCLIOutput{
			FederatedGraphSummary: fed,
			Impact:                impactReport,
		})
	}

	printFederatedGraphReport(stdout, fed, impactReport)
	return 0
}

func resolveWorkspacesBySelectors(dataDir string, selectors []string) ([]config.Workspace, error) {
	if len(selectors) == 0 {
		return nil, errors.New("keine Workspaces angegeben")
	}

	var stored []config.Workspace
	cfgPath := filepath.Join(dataDir, "config.json")
	if _, err := os.Stat(cfgPath); err == nil {
		if cfgStore, err := config.NewStore(dataDir); err == nil {
			stored = cfgStore.ListWorkspaces()
		}
	}

	var out []config.Workspace
	seen := make(map[string]bool)
	addWS := func(ws config.Workspace) {
		key := strings.TrimSpace(ws.ID)
		if key == "" {
			key = filepath.Clean(ws.Path)
		}
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, ws)
	}

	for _, raw := range selectors {
		sel := strings.TrimSpace(raw)
		if sel == "" {
			continue
		}
		if sel == "*" || strings.EqualFold(sel, "all") {
			for _, ws := range stored {
				addWS(ws)
			}
			continue
		}
		matched := false
		for _, ws := range stored {
			if ws.ID == sel || strings.EqualFold(ws.Name, sel) {
				addWS(ws)
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		// Fallback: allow passing existing repository directories directly in --workspaces.
		if absDir, err := resolveExistingDir(sel); err == nil {
			wsID, wsName := resolveWorkspaceIdentity(dataDir, absDir)
			addWS(config.Workspace{
				ID:   wsID,
				Name: wsName,
				Path: absDir,
			})
			continue
		}
		return nil, fmt.Errorf("Workspace %q nicht gefunden (in %s)", sel, cfgPath)
	}

	if len(out) == 0 {
		return nil, errors.New("keine gültigen Workspaces für den föderierten Graph gefunden")
	}
	return out, nil
}

func printFederatedGraphReport(stdout io.Writer, fed *codegraph.FederatedGraphSummary, impact *codegraph.ImpactReport) {
	fmt.Fprintf(stdout, "Zenit Ops Föderierter Multi-Projekt-Graph: %s (%s)\n",
		fallbackDash(fed.WorkspaceName), fallbackDash(fed.WorkspaceID))
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Layer / Projekte:   %d | Dateien: %d | Knoten: %d | Kanten: %d\n",
		fed.LayerCount, fed.TotalFiles, fed.TotalNodes, fed.TotalEdges)
	fmt.Fprintf(stdout, "  Cross-Layer-Links:  %d | Matrix-Beziehungen: %d\n",
		len(fed.CrossLayerLinks), len(fed.ProjectMatrix))
	if fed.Unified != nil && fed.Unified.Analytics != nil {
		an := fed.Unified.Analytics
		fmt.Fprintf(stdout, "  Unified Health:     %d/100 (Note %s) | Zyklen: %d\n",
			an.HealthScore, fallbackDash(an.HealthGrade), an.CycleCount)
	}

	if len(fed.Layers) > 0 {
		fmt.Fprintf(stdout, "\nLayer / Projekte (%d):\n", len(fed.Layers))
		for _, lg := range fed.Layers {
			name := strings.TrimSpace(lg.LayerName)
			if name == "" {
				name = lg.LayerID
			}
			fmt.Fprintf(stdout, "  - %-22s (%s)  Dateien: %d · Knoten: %d · Kanten: %d\n",
				name, lg.LayerID, lg.FileCount, lg.NodeCount, lg.EdgeCount)
			if strings.TrimSpace(lg.RootPath) != "" {
				fmt.Fprintf(stdout, "    Pfad: %s\n", lg.RootPath)
			}
		}
	}

	fmt.Fprintf(stdout, "\nProject Dependency Matrix (%d):\n", len(fed.ProjectMatrix))
	if len(fed.ProjectMatrix) == 0 {
		fmt.Fprintln(stdout, "  Keine Cross-Projekt-Abhängigkeiten erkannt.")
	} else {
		for _, link := range fed.ProjectMatrix {
			fmt.Fprintf(stdout, "  %s (%s)  -->  %s (%s)  [Gesamt: %d | API: %d | Imports: %d | Contracts: %d]\n",
				fallbackDash(link.FromName), link.FromLayer,
				fallbackDash(link.ToName), link.ToLayer,
				link.TotalLinks, link.APILinkCount, link.ImportLinkCount, link.ContractCount)
			if len(link.SampleEndpoints) > 0 {
				fmt.Fprintf(stdout, "      API-Beispiele:     %s\n", strings.Join(link.SampleEndpoints, ", "))
			}
			if len(link.SamplePackages) > 0 {
				fmt.Fprintf(stdout, "      Paket-Beispiele:   %s\n", strings.Join(link.SamplePackages, ", "))
			}
		}
	}

	if fed.APIConnections != nil {
		s := fed.APIConnections.Summary
		fmt.Fprintf(stdout, "\nCross-Project API-Connections:\n")
		fmt.Fprintf(stdout, "  Coverage: %d%% (Note %s) | Gematcht: %d | Mismatch: %d | Broken: %d | Unused: %d | Cross-Repo: %d\n",
			s.CoveragePercent, fallbackDash(s.HealthGrade), s.MatchedCount, s.MethodMismatchCount,
			s.BrokenCallCount, s.UnusedRouteCount, s.CrossRepoConnections)
	}

	if len(fed.CrossLayerLinks) > 0 {
		limit := min(20, len(fed.CrossLayerLinks))
		fmt.Fprintf(stdout, "\nCross-Layer Links (%d, angezeigt %d):\n", len(fed.CrossLayerLinks), limit)
		for i := 0; i < limit; i++ {
			cl := fed.CrossLayerLinks[i]
			extra := ""
			if cl.Route != "" {
				extra = " (" + cl.Route + ")"
			} else if cl.Package != "" {
				extra = " (" + cl.Package + ")"
			}
			fmt.Fprintf(stdout, "  [%s] %s  ->  %s%s\n", cl.Relation, cl.FromNode, cl.ToNode, extra)
		}
	}

	if impact != nil {
		fmt.Fprintln(stdout, "\nCross-Projekt Blast-Radius Simulation:")
		fmt.Fprintf(stdout, "  Ziel:               %s\n", strings.Join(impact.Targets, ", "))
		fmt.Fprintf(stdout, "  Risiko:             %s (Score %d/100)\n", strings.ToUpper(impact.RiskLevel), impact.RiskScore)
		fmt.Fprintf(stdout, "  Betroffen:          %d direkt | %d transitiv | %d Routen | %d Tests\n",
			impact.DirectCount, impact.TransitiveCount, len(impact.AffectedRoutes), len(impact.AffectedTests))
		if len(impact.AffectedSubsys) > 0 {
			fmt.Fprintf(stdout, "  Betroffene Layer:   %s\n", strings.Join(impact.AffectedSubsys, ", "))
		}
		if strings.TrimSpace(impact.Summary) != "" {
			fmt.Fprintf(stdout, "  Zusammenfassung:    %s\n", impact.Summary)
		}
		if len(impact.AffectedNodes) > 0 {
			limit := min(15, len(impact.AffectedNodes))
			fmt.Fprintf(stdout, "  Top betroffene Knoten (%d/%d):\n", limit, len(impact.AffectedNodes))
			for i := 0; i < limit; i++ {
				an := impact.AffectedNodes[i]
				fmt.Fprintf(stdout, "    - [Hop %d · %-10s] %s (%s)\n", an.Distance, an.ImpactKind, an.Node.ID, fallbackDash(an.Via))
			}
		}
	}
}
