package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
)

// QuickstartResult summarizes what `zenit-ops quickstart` registered and initialized.
type QuickstartResult struct {
	Mode              string           `json:"mode"` // "steuerer-hub" | "single-repo"
	Workspace         config.Workspace `json:"workspace"`
	AlreadyRegistered bool             `json:"alreadyRegistered"`
	HarnessCreated    []string         `json:"harnessCreated,omitempty"`
	UIURL             string           `json:"uiUrl"`
	DaemonRunning     bool             `json:"daemonRunning"`
}

type quickstartRepo struct {
	Name      string
	Path      string
	TechStack []string
	Role      string
}

func runQuickstart(args []string, stdout, stderr io.Writer, dataDir string) int {
	dirArg := "."
	pathSet := false
	customName := ""
	customGroup := ""
	customProvider := ""
	initHarness := true
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--name":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --name benötigt einen Wert.")
				return 2
			}
			i++
			customName = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--name="):
			customName = strings.TrimSpace(strings.TrimPrefix(arg, "--name="))
		case arg == "--group":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --group benötigt einen Wert.")
				return 2
			}
			i++
			customGroup = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--group="):
			customGroup = strings.TrimSpace(strings.TrimPrefix(arg, "--group="))
		case arg == "--provider":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --provider benötigt einen Wert.")
				return 2
			}
			i++
			customProvider = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--provider="):
			customProvider = strings.TrimSpace(strings.TrimPrefix(arg, "--provider="))
		case arg == "--no-harness":
			initHarness = false
		case arg == "--json":
			asJSON = true
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops quickstart [dir] [--name <name>] [--group <gruppe>] [--provider <id>] [--no-harness] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für quickstart: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", arg)
				return 2
			}
			dirArg = arg
			pathSet = true
		}
	}

	absDir, err := resolveExistingDir(dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	resolvedDataDir := resolveDataDir(dataDir)
	store, err := config.NewStore(resolvedDataDir)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Öffnen der Konfiguration: %v\n", err)
		return 1
	}

	wsName := customName
	if wsName == "" {
		wsName = filepath.Base(absDir)
	}

	selfIsGit := isGitRepoDir(absDir)
	childRepos := scanChildGitRepos(absDir)

	var ws config.Workspace
	mode := "single-repo"
	alreadyRegistered := false

	if !selfIsGit && len(childRepos) >= 2 {
		mode = "steuerer-hub"
		group := customGroup
		if group == "" {
			group = "Solutions"
		}
		layers := buildSteuererHubLayers(wsName, absDir, childRepos, customProvider)

		// Reuse existing solution workspace if already registered for this hub parent directory.
		for _, existing := range store.ListWorkspaces() {
			if matchesHubWorkspace(existing, absDir) {
				ws = existing
				alreadyRegistered = true
				break
			}
		}
		if !alreadyRegistered {
			ws, err = store.AddSolutionWorkspace(wsName, group, customProvider, layers)
			if err != nil {
				fmt.Fprintf(stderr, "Fehler beim Registrieren des Steuerer-Hub Workspaces: %v\n", err)
				return 1
			}
		}
	} else {
		group := customGroup
		if group == "" {
			group = "Default"
		}
		for _, existing := range store.ListWorkspaces() {
			if filepath.Clean(existing.Path) == filepath.Clean(absDir) {
				ws = existing
				alreadyRegistered = true
				break
			}
		}
		if !alreadyRegistered {
			ws, err = store.AddWorkspace(wsName, absDir, group, customProvider)
			if err != nil {
				fmt.Fprintf(stderr, "Fehler beim Registrieren des Workspaces: %v\n", err)
				return 1
			}
		}
	}

	var harnessCreated []string
	if initHarness {
		if mode == "steuerer-hub" {
			seen := make(map[string]bool)
			for _, layer := range ws.Layers {
				if isQuickstartHubRole(layer.Role) {
					continue
				}
				lp := config.ResolveLayerPath(ws.Path, layer.Path, layer.Role)
				if seen[lp] || !isDirPath(lp) {
					continue
				}
				seen[lp] = true
				if !hasHarnessOrAgent(lp) {
					if res, hErr := config.SetupHarness(lp); hErr == nil && len(res.Created) > 0 {
						harnessCreated = append(harnessCreated, fmt.Sprintf("%s (%d Dateien)", layer.ID, len(res.Created)))
					}
				}
			}
		} else if !hasHarnessOrAgent(ws.Path) {
			if res, hErr := config.SetupHarness(ws.Path); hErr == nil && len(res.Created) > 0 {
				harnessCreated = append(harnessCreated, res.Created...)
			}
		}
		if refreshed, ok := store.GetWorkspace(ws.ID); ok {
			ws = refreshed
		}
	}

	uiURL := DiscoverDaemonURL(resolvedDataDir)
	st := daemon.GetStatus(resolvedDataDir, DiscoverDaemonPort(resolvedDataDir))

	result := QuickstartResult{
		Mode:              mode,
		Workspace:         ws,
		AlreadyRegistered: alreadyRegistered,
		HarnessCreated:    harnessCreated,
		UIURL:             uiURL,
		DaemonRunning:     st.Running,
	}

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(result); err != nil {
			fmt.Fprintf(stderr, "Fehler beim Schreiben der JSON-Ausgabe: %v\n", err)
			return 1
		}
		return 0
	}

	useColor := supportsColor(stdout)
	if mode == "steuerer-hub" {
		fmt.Fprintf(stdout, "%s %s\n", colorize(useColor, ansiGreen, "[OK]"), colorize(useColor, ansiBold, "Steuerer-Hub Multi-Repo Solution eingerichtet"))
	} else {
		fmt.Fprintf(stdout, "%s %s\n", colorize(useColor, ansiGreen, "[OK]"), colorize(useColor, ansiBold, "Workspace eingerichtet"))
	}
	fmt.Fprintf(stdout, "  Workspace:   %s (%s)\n", ws.Name, ws.ID)
	if alreadyRegistered {
		fmt.Fprintln(stdout, "  Status:      bereits registriert (wiederverwendet)")
	}
	fmt.Fprintf(stdout, "  Primärpfad:  %s\n", ws.Path)
	if len(ws.Layers) > 0 {
		fmt.Fprintf(stdout, "  Layer (%d):\n", len(ws.Layers))
		for _, l := range ws.Layers {
			reqNote := ""
			if len(l.CanRequest) > 0 {
				reqNote = fmt.Sprintf(" -> [%s]", strings.Join(l.CanRequest, ", "))
			}
			fmt.Fprintf(stdout, "    - %-12s %-12s %-14s %s%s\n", l.ID, l.Role, l.Access, l.Path, reqNote)
		}
	}
	if initHarness {
		if len(harnessCreated) > 0 {
			fmt.Fprintf(stdout, "  Harness:     .agent/ initialisiert (%s)\n", strings.Join(harnessCreated, ", "))
		} else {
			fmt.Fprintln(stdout, "  Harness:     .agent/ bereits vorhanden")
		}
	}
	fmt.Fprintf(stdout, "  Web-UI URL:  %s\n", uiURL)
	if !st.Running {
		fmt.Fprintln(stdout, "  Hinweis:     Daemon läuft nicht — starte mit `zenit-ops daemon start` oder öffne direkt mit `zenit-ops`.")
	}
	return 0
}

func matchesHubWorkspace(ws config.Workspace, hubParentDir string) bool {
	cleanParent := filepath.Clean(hubParentDir)
	for _, l := range ws.Layers {
		if isQuickstartHubRole(l.Role) && filepath.Clean(l.Path) == cleanParent {
			return true
		}
	}
	return false
}

func isQuickstartHubRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "orchestrator", "master", "controller", "hub":
		return true
	default:
		return false
	}
}

func isGitRepoDir(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

func isDirPath(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func hasHarnessOrAgent(dir string) bool {
	if isDirPath(filepath.Join(dir, config.AgentDirName)) {
		return true
	}
	_, err := os.Stat(filepath.Join(dir, "AGENTS.md"))
	return err == nil
}

func scanChildGitRepos(parentDir string) []quickstartRepo {
	entries, err := os.ReadDir(parentDir)
	if err != nil {
		return nil
	}
	var repos []quickstartRepo
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		switch strings.ToLower(name) {
		case "node_modules", "vendor", "dist", "build", "target":
			continue
		}
		full := filepath.Join(parentDir, name)
		if config.IsProtectedPath(full) || !isGitRepoDir(full) {
			continue
		}
		stack := detectQuickstartTechStack(full)
		repos = append(repos, quickstartRepo{
			Name:      name,
			Path:      filepath.Clean(full),
			TechStack: stack,
			Role:      inferQuickstartRepoRole(name, stack),
		})
	}
	sort.Slice(repos, func(i, j int) bool {
		ri, rj := quickstartRoleRank(repos[i].Role), quickstartRoleRank(repos[j].Role)
		if ri != rj {
			return ri < rj
		}
		return strings.ToLower(repos[i].Name) < strings.ToLower(repos[j].Name)
	})
	return repos
}

func detectQuickstartTechStack(dir string) []string {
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
	return stack
}

func inferQuickstartRepoRole(name string, techStack []string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	norm := strings.NewReplacer("-", "", "_", "", ".", "").Replace(n)
	if strings.Contains(n, "ui-lib") || strings.Contains(n, "-ui") || strings.HasSuffix(norm, "ui") ||
		strings.Contains(n, "design") || strings.Contains(n, "components") {
		return "ui-lib"
	}
	if strings.Contains(n, "daemon") || strings.Contains(n, "agent") || strings.Contains(n, "node") {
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

func quickstartRoleRank(role string) int {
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

func buildSteuererHubLayers(solutionName, parentDir string, repos []quickstartRepo, provider string) []config.LayerConfig {
	roleCount := make(map[string]int, len(repos))
	for _, r := range repos {
		roleCount[r.Role]++
	}

	usedIDs := map[string]bool{"steuerer": true}
	assignID := func(r quickstartRepo) string {
		candidate := ""
		switch {
		case r.Role == "ui-lib":
			candidate = strings.ToLower(sanitizeWorkspaceSlug(r.Name))
		case r.Role != "service" && roleCount[r.Role] == 1:
			candidate = r.Role
		default:
			candidate = strings.ToLower(sanitizeWorkspaceSlug(r.Name))
		}
		if candidate == "" || usedIDs[candidate] {
			candidate = strings.ToLower(sanitizeWorkspaceSlug(r.Name))
		}
		base := candidate
		for n := 2; usedIDs[candidate]; n++ {
			candidate = fmt.Sprintf("%s-%d", base, n)
		}
		usedIDs[candidate] = true
		return candidate
	}

	type assignedRepo struct {
		quickstartRepo
		id string
	}
	assigned := make([]assignedRepo, 0, len(repos))
	spokeIDs := make([]string, 0, len(repos))
	uiLibIDs := make([]string, 0, 2)
	for _, r := range repos {
		id := assignID(r)
		assigned = append(assigned, assignedRepo{quickstartRepo: r, id: id})
		spokeIDs = append(spokeIDs, id)
		if r.Role == "ui-lib" {
			uiLibIDs = append(uiLibIDs, id)
		}
	}

	hubName := strings.TrimSpace(solutionName)
	if hubName == "" {
		hubName = "Workspace"
	}

	layers := make([]config.LayerConfig, 0, len(assigned)+1)
	layers = append(layers, config.LayerConfig{
		ID:           "steuerer",
		Name:         hubName + " Steuerer (Hub)",
		Role:         "orchestrator",
		AgentProfile: "architect",
		Access:       config.AccessReadOnly,
		RolePrompt: fmt.Sprintf(
			"Du bist der zentrale Steuerer (Hub-Orchestrator) für %s. Arbeite strikt READ-ONLY, analysiere Ticket und Cross-Repo-Abhängigkeiten über alle Repos (%s) und verteile fokussierte Teilaufträge. Die Spoke-Repos kommunizieren nicht direkt untereinander (einzige Ausnahme: frontend -> ui-lib).",
			hubName, strings.Join(spokeIDs, ", "),
		),
		Path:        parentDir,
		Provider:    provider,
		UseWorktree: false,
		Triggers:    append([]string(nil), spokeIDs...),
		CanRequest:  append([]string(nil), spokeIDs...),
		MaxHops:     6,
	})

	for _, r := range assigned {
		canReq := []string{"steuerer"}
		if r.Role == "frontend" && len(uiLibIDs) > 0 {
			// Explicit Steuerer-Hub exception: frontend may request UI components directly from ui-lib.
			canReq = append(append([]string(nil), uiLibIDs...), "steuerer")
		}
		contractFile := "CONTRACTS.md"
		if r.Role == "ui-lib" {
			contractFile = ""
		}
		layers = append(layers, config.LayerConfig{
			ID:               r.id,
			Name:             r.Name,
			Role:             r.Role,
			Access:           config.AccessWorktreeWrite,
			Path:             r.Path,
			Provider:         provider,
			ContractFile:     contractFile,
			UseWorktree:      true,
			Triggers:         []string{},
			CanRequest:       canReq,
			RequireApproval:  r.Role == "ui-lib",
			AutoBranchPrefix: "feat/agent-",
			MaxHops:          6,
		})
	}

	return layers
}
