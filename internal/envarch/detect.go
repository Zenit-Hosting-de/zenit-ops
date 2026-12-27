package envarch

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// StackPresets returns the curated catalog of selectable project stack archetypes.
func StackPresets() []StackPreset {
	return []StackPreset{
		{
			ID:             "angular",
			Label:          "Angular (Standalone & Signals)",
			Category:       "frontend",
			Description:    "Modernes Angular-Frontend mit Standalone-Komponenten, Signals, TypeScript und RxJS.",
			Frameworks:     []string{"Angular"},
			Languages:      []string{"TypeScript"},
			DefaultDevURL:  "http://127.0.0.1:4200",
			DefaultBuild:   "npm run build",
			DefaultTest:    "npm test",
			RecommendedMCP: []string{"zenit-ops", "angular-cli", "context7", "playwright"},
		},
		{
			ID:             "react",
			Label:          "React + Vite / TypeScript",
			Category:       "frontend",
			Description:    "Schnelle React-Single-Page-Application mit Vite, TypeScript und modernem Komponenten-Ökosystem.",
			Frameworks:     []string{"React", "Vite"},
			Languages:      []string{"TypeScript"},
			DefaultDevURL:  "http://127.0.0.1:5173",
			DefaultBuild:   "npm run build",
			DefaultTest:    "npm test",
			RecommendedMCP: []string{"zenit-ops", "context7", "playwright"},
		},
		{
			ID:             "nextjs",
			Label:          "Next.js Fullstack (App Router)",
			Category:       "fullstack",
			Description:    "Fullstack-Webanwendung mit Next.js App Router, React Server Components, API-Routen und TypeScript.",
			Frameworks:     []string{"Next.js", "React"},
			Languages:      []string{"TypeScript"},
			DefaultDevURL:  "http://127.0.0.1:3000",
			DefaultBuild:   "npm run build",
			DefaultTest:    "npm test",
			RecommendedMCP: []string{"zenit-ops", "context7", "playwright", "postgres"},
		},
		{
			ID:             "vue",
			Label:          "Vue 3 / Nuxt",
			Category:       "frontend",
			Description:    "Reaktives Vue-3- oder Nuxt-Frontend mit Composition API, Vite und TypeScript.",
			Frameworks:     []string{"Vue", "Nuxt"},
			Languages:      []string{"TypeScript"},
			DefaultDevURL:  "http://127.0.0.1:5173",
			DefaultBuild:   "npm run build",
			DefaultTest:    "npm test",
			RecommendedMCP: []string{"zenit-ops", "context7", "playwright"},
		},
		{
			ID:             "svelte",
			Label:          "Svelte / SvelteKit",
			Category:       "frontend",
			Description:    "Kompaktes Svelte- oder SvelteKit-Frontend mit Vite, TypeScript und reaktivem Compiler.",
			Frameworks:     []string{"Svelte", "SvelteKit"},
			Languages:      []string{"TypeScript"},
			DefaultDevURL:  "http://127.0.0.1:5173",
			DefaultBuild:   "npm run build",
			DefaultTest:    "npm test",
			RecommendedMCP: []string{"zenit-ops", "context7", "playwright"},
		},
		{
			ID:             "go",
			Label:          "Go Backend / CLI / Microservice",
			Category:       "backend",
			Description:    "Performantes Go-Backend, REST-/gRPC-Microservice oder CLI-Tool mit minimalem Ressourcenbedarf.",
			Frameworks:     []string{"Go"},
			Languages:      []string{"Go"},
			DefaultDevURL:  "http://127.0.0.1:8080",
			DefaultBuild:   "go build ./...",
			DefaultTest:    "go test ./...",
			RecommendedMCP: []string{"zenit-ops", "context7", "github"},
		},
		{
			ID:             "node-ts",
			Label:          "Node.js / TypeScript API (Express/NestJS/Fastify)",
			Category:       "backend",
			Description:    "Node.js-Backend mit TypeScript auf Basis von Express, NestJS, Fastify oder Hono.",
			Frameworks:     []string{"Node.js"},
			Languages:      []string{"TypeScript"},
			DefaultDevURL:  "http://127.0.0.1:3000",
			DefaultBuild:   "npm run build",
			DefaultTest:    "npm test",
			RecommendedMCP: []string{"zenit-ops", "context7", "postgres"},
		},
		{
			ID:             "python",
			Label:          "Python / FastAPI / Django",
			Category:       "backend",
			Description:    "Python-Backend oder API-Service mit FastAPI, Django oder Flask sowie pytest-Testsuite.",
			Frameworks:     []string{"FastAPI", "Django"},
			Languages:      []string{"Python"},
			DefaultDevURL:  "http://127.0.0.1:8000",
			DefaultBuild:   "python3 -m compileall .",
			DefaultTest:    "pytest",
			RecommendedMCP: []string{"zenit-ops", "context7", "postgres"},
		},
		{
			ID:             "rust",
			Label:          "Rust / Cargo / Axum",
			Category:       "systems",
			Description:    "Speichersichere Rust-Anwendung, Systemdienst oder Web-API mit Cargo, Tokio und Axum.",
			Frameworks:     []string{"Axum", "Tokio"},
			Languages:      []string{"Rust"},
			DefaultDevURL:  "http://127.0.0.1:8080",
			DefaultBuild:   "cargo build",
			DefaultTest:    "cargo test",
			RecommendedMCP: []string{"zenit-ops", "context7"},
		},
	}
}

// techAccumulator maintains deduplicated, deterministic technology entries.
type techAccumulator struct {
	order []string
	byID  map[string]DetectedTech
}

func newTechAccumulator() *techAccumulator {
	return &techAccumulator{
		order: []string{},
		byID:  make(map[string]DetectedTech),
	}
}

func confidenceRank(c string) int {
	switch c {
	case "user_override":
		return 3
	case "high":
		return 2
	case "medium":
		return 1
	default:
		return 0
	}
}

func (a *techAccumulator) add(t DetectedTech) {
	t.ID = strings.TrimSpace(strings.ToLower(t.ID))
	if t.ID == "" {
		return
	}
	if t.Confidence == "" {
		t.Confidence = "high"
	}
	existing, ok := a.byID[t.ID]
	if !ok {
		a.order = append(a.order, t.ID)
		a.byID[t.ID] = t
		return
	}
	// Merge richer fields deterministically.
	if confidenceRank(t.Confidence) > confidenceRank(existing.Confidence) {
		existing.Confidence = t.Confidence
	}
	if existing.Version == "" && t.Version != "" {
		existing.Version = t.Version
	}
	if existing.Name == "" && t.Name != "" {
		existing.Name = t.Name
	}
	if existing.Category == "" && t.Category != "" {
		existing.Category = t.Category
	}
	if t.Evidence != "" && !strings.Contains(existing.Evidence, t.Evidence) {
		if existing.Evidence == "" {
			existing.Evidence = t.Evidence
		} else {
			existing.Evidence = existing.Evidence + ", " + t.Evidence
		}
	}
	a.byID[t.ID] = existing
}

func (a *techAccumulator) has(id string) bool {
	_, ok := a.byID[strings.ToLower(id)]
	return ok
}

func (a *techAccumulator) get(id string) (DetectedTech, bool) {
	t, ok := a.byID[strings.ToLower(id)]
	return t, ok
}

func (a *techAccumulator) list() []DetectedTech {
	out := make([]DetectedTech, 0, len(a.order))
	for _, id := range a.order {
		out = append(out, a.byID[id])
	}
	return out
}

func (a *techAccumulator) namesByCategories(cats ...string) []string {
	allowed := make(map[string]bool, len(cats))
	for _, c := range cats {
		allowed[c] = true
	}
	seen := make(map[string]bool)
	out := []string{}
	for _, id := range a.order {
		t := a.byID[id]
		if !allowed[t.Category] || t.Name == "" {
			continue
		}
		if !seen[t.Name] {
			seen[t.Name] = true
			out = append(out, t.Name)
		}
	}
	return out
}

// DetectRepo inspects a single repository (and standard nested frontend/backend subdirectories)
// and returns a deterministic LayerProfile. It never reads .claude/ or CLAUDE.md.
func DetectRepo(repoPath, layerID, layerName, role string) LayerProfile {
	cleanPath := strings.TrimSpace(repoPath)
	if cleanPath != "" {
		cleanPath = filepath.Clean(cleanPath)
	}
	if strings.TrimSpace(layerID) == "" {
		layerID = "root"
	}
	if strings.TrimSpace(layerName) == "" {
		if cleanPath != "" {
			layerName = filepath.Base(cleanPath)
		} else {
			layerName = layerID
		}
	}

	layer := LayerProfile{
		LayerID:    layerID,
		LayerName:  layerName,
		Role:       strings.TrimSpace(role),
		RepoPath:   cleanPath,
		Languages:  []string{},
		Frameworks: []string{},
		Databases:  []string{},
		DevOps:     []string{},
		Testing:    []string{},
		Techs:      []DetectedTech{},
	}

	if cleanPath == "" {
		layer.PrimaryStack = "Unbekannt"
		return layer
	}
	info, err := os.Stat(cleanPath)
	if err != nil || !info.IsDir() {
		layer.PrimaryStack = "Unbekannt"
		return layer
	}

	acc := newTechAccumulator()
	var (
		frontendDevURL string
		backendDevURL  string
		rootBuildCmd   string
		rootTestCmd    string
		subBuildCmd    string
		subTestCmd     string
		pkgManager     string
	)

	// Candidate relative directories to scan (deterministic order).
	// Never includes .claude or CLAUDE.md.
	jsDirs := []string{"", "frontend", "web", "client", "ui", "app", "backend", "server", "api"}
	backendDirs := []string{"", "backend", "server", "api"}

	// 1. JavaScript / TypeScript (package.json)
	for _, sub := range jsDirs {
		dir := joinSubdir(cleanPath, sub)
		pkgPath := filepath.Join(dir, "package.json")
		if !fileExists(pkgPath) {
			continue
		}
		relPkg := relEvidence(sub, "package.json")
		res := inspectPackageJSON(cleanPath, dir, sub, pkgPath, relPkg, acc)
		if pkgManager == "" && res.packageManager != "" {
			pkgManager = res.packageManager
		}
		if frontendDevURL == "" && res.frontendDevURL != "" {
			frontendDevURL = res.frontendDevURL
		}
		if backendDevURL == "" && res.backendDevURL != "" {
			backendDevURL = res.backendDevURL
		}
		if sub == "" {
			if rootBuildCmd == "" && res.buildCmd != "" {
				rootBuildCmd = res.buildCmd
			}
			if rootTestCmd == "" && res.testCmd != "" {
				rootTestCmd = res.testCmd
			}
		} else {
			if subBuildCmd == "" && res.buildCmd != "" {
				subBuildCmd = res.buildCmd
			}
			if subTestCmd == "" && res.testCmd != "" {
				subTestCmd = res.testCmd
			}
		}
	}

	// 2. Go (go.mod)
	for _, sub := range backendDirs {
		dir := joinSubdir(cleanPath, sub)
		goModPath := filepath.Join(dir, "go.mod")
		if !fileExists(goModPath) {
			continue
		}
		relMod := relEvidence(sub, "go.mod")
		inspectGoMod(goModPath, relMod, acc)
		if pkgManager == "" {
			pkgManager = "go"
		}
		if backendDevURL == "" {
			backendDevURL = "http://127.0.0.1:8080"
		}
		if sub == "" {
			if rootBuildCmd == "" {
				rootBuildCmd = "go build ./..."
			}
			if rootTestCmd == "" {
				rootTestCmd = "go test ./..."
			}
		} else {
			if subBuildCmd == "" {
				subBuildCmd = fmt.Sprintf("cd %s && go build ./...", sub)
			}
			if subTestCmd == "" {
				subTestCmd = fmt.Sprintf("cd %s && go test ./...", sub)
			}
		}
	}

	// 3. Python (pyproject.toml / requirements.txt)
	for _, sub := range backendDirs {
		dir := joinSubdir(cleanPath, sub)
		pyProj := filepath.Join(dir, "pyproject.toml")
		reqTxt := filepath.Join(dir, "requirements.txt")
		if !fileExists(pyProj) && !fileExists(reqTxt) {
			continue
		}
		res := inspectPython(dir, sub, pyProj, reqTxt, acc)
		if pkgManager == "" && res.packageManager != "" {
			pkgManager = res.packageManager
		}
		if backendDevURL == "" && res.backendDevURL != "" {
			backendDevURL = res.backendDevURL
		}
		if sub == "" {
			if rootBuildCmd == "" && res.buildCmd != "" {
				rootBuildCmd = res.buildCmd
			}
			if rootTestCmd == "" && res.testCmd != "" {
				rootTestCmd = res.testCmd
			}
		} else {
			if subBuildCmd == "" && res.buildCmd != "" {
				subBuildCmd = res.buildCmd
			}
			if subTestCmd == "" && res.testCmd != "" {
				subTestCmd = res.testCmd
			}
		}
	}

	// 4. Rust (Cargo.toml)
	for _, sub := range backendDirs {
		dir := joinSubdir(cleanPath, sub)
		cargoPath := filepath.Join(dir, "Cargo.toml")
		if !fileExists(cargoPath) {
			continue
		}
		res := inspectCargoToml(cargoPath, relEvidence(sub, "Cargo.toml"), acc)
		if pkgManager == "" {
			pkgManager = "cargo"
		}
		if backendDevURL == "" && res.backendDevURL != "" {
			backendDevURL = res.backendDevURL
		}
		if sub == "" {
			if rootBuildCmd == "" {
				rootBuildCmd = "cargo build"
			}
			if rootTestCmd == "" {
				rootTestCmd = "cargo test"
			}
		} else {
			if subBuildCmd == "" {
				subBuildCmd = fmt.Sprintf("cd %s && cargo build", sub)
			}
			if subTestCmd == "" {
				subTestCmd = fmt.Sprintf("cd %s && cargo test", sub)
			}
		}
	}

	// 5. PHP (composer.json)
	for _, sub := range backendDirs {
		dir := joinSubdir(cleanPath, sub)
		compPath := filepath.Join(dir, "composer.json")
		if !fileExists(compPath) {
			continue
		}
		res := inspectComposerJSON(compPath, relEvidence(sub, "composer.json"), acc)
		if pkgManager == "" {
			pkgManager = "composer"
		}
		if backendDevURL == "" && res.backendDevURL != "" {
			backendDevURL = res.backendDevURL
		}
		if sub == "" {
			if rootTestCmd == "" && res.testCmd != "" {
				rootTestCmd = res.testCmd
			}
		} else if subTestCmd == "" && res.testCmd != "" {
			subTestCmd = res.testCmd
		}
	}

	// 6. Java (pom.xml / build.gradle / build.gradle.kts)
	for _, sub := range backendDirs {
		dir := joinSubdir(cleanPath, sub)
		res, found := inspectJava(dir, sub, acc)
		if !found {
			continue
		}
		if pkgManager == "" && res.packageManager != "" {
			pkgManager = res.packageManager
		}
		if backendDevURL == "" && res.backendDevURL != "" {
			backendDevURL = res.backendDevURL
		}
		if sub == "" {
			if rootBuildCmd == "" && res.buildCmd != "" {
				rootBuildCmd = res.buildCmd
			}
			if rootTestCmd == "" && res.testCmd != "" {
				rootTestCmd = res.testCmd
			}
		} else {
			if subBuildCmd == "" && res.buildCmd != "" {
				subBuildCmd = res.buildCmd
			}
			if subTestCmd == "" && res.testCmd != "" {
				subTestCmd = res.testCmd
			}
		}
	}

	// 7. .NET (*.csproj)
	for _, sub := range append(append([]string{}, backendDirs...), "src") {
		dir := joinSubdir(cleanPath, sub)
		res, found := inspectDotNet(dir, sub, acc)
		if !found {
			continue
		}
		if pkgManager == "" {
			pkgManager = "dotnet"
		}
		if backendDevURL == "" && res.backendDevURL != "" {
			backendDevURL = res.backendDevURL
		}
		if sub == "" {
			if rootBuildCmd == "" {
				rootBuildCmd = "dotnet build"
			}
			if rootTestCmd == "" {
				rootTestCmd = "dotnet test"
			}
		} else {
			if subBuildCmd == "" {
				subBuildCmd = fmt.Sprintf("cd %s && dotnet build", sub)
			}
			if subTestCmd == "" {
				subTestCmd = fmt.Sprintf("cd %s && dotnet test", sub)
			}
		}
	}

	// 8. DevOps, Infrastructure & GitHub signals
	inspectDevOps(cleanPath, acc)

	// Finalize LayerProfile fields
	layer.Techs = acc.list()
	layer.Languages = acc.namesByCategories("language")
	layer.Frameworks = acc.namesByCategories("frontend", "backend", "ui")
	layer.Databases = acc.namesByCategories("database")
	layer.DevOps = acc.namesByCategories("devops")
	layer.Testing = acc.namesByCategories("testing")
	layer.PackageManager = pkgManager

	if frontendDevURL != "" {
		layer.DevServerURL = frontendDevURL
	} else if backendDevURL != "" {
		layer.DevServerURL = backendDevURL
	}

	if rootBuildCmd != "" {
		layer.BuildCommand = rootBuildCmd
	} else {
		layer.BuildCommand = subBuildCmd
	}
	if rootTestCmd != "" {
		layer.TestCommand = rootTestCmd
	} else {
		layer.TestCommand = subTestCmd
	}

	layer.PrimaryStack = buildPrimaryStack(acc, false)
	return layer
}

// DetectWorkspace fingerprints a single-repo or multi-repo workspace and merges
// user-provided stack hints, selected stacks, and dev server overrides.
func DetectWorkspace(ws config.Workspace, req AnalyzeRequest) ProjectProfile {
	profile := ProjectProfile{
		WorkspaceID:     ws.ID,
		WorkspaceName:   ws.Name,
		RootPath:        strings.TrimSpace(ws.Path),
		UserDescription: strings.TrimSpace(req.ProjectHint),
		SelectedStacks:  []string{},
		Languages:       []string{},
		Frameworks:      []string{},
		Databases:       []string{},
		DevOps:          []string{},
		Testing:         []string{},
		Techs:           []DetectedTech{},
		Layers:          []LayerProfile{},
		DetectedAt:      time.Now().UTC(),
	}

	acc := newTechAccumulator()

	if len(ws.Layers) == 0 {
		if profile.RootPath != "" {
			layerName := ws.Name
			if strings.TrimSpace(layerName) == "" {
				layerName = filepath.Base(profile.RootPath)
			}
			layer := DetectRepo(profile.RootPath, "root", layerName, "")
			profile.Layers = append(profile.Layers, layer)
			for _, t := range layer.Techs {
				acc.add(t)
			}
		}
	} else {
		scannedPaths := make(map[string]bool)
		for _, l := range ws.Layers {
			p := strings.TrimSpace(l.Path)
			if p == "" {
				p = profile.RootPath
			} else if !filepath.IsAbs(p) && profile.RootPath != "" {
				p = filepath.Join(profile.RootPath, p)
			}
			if p != "" {
				scannedPaths[filepath.Clean(p)] = true
			}
			name := strings.TrimSpace(l.Name)
			if name == "" {
				name = l.ID
			}
			layer := DetectRepo(p, l.ID, name, l.Role)
			profile.Layers = append(profile.Layers, layer)
			for _, t := range layer.Techs {
				acc.add(t)
			}
		}
		// Also pick up root-level DevOps/GitHub signals if rootPath differs from layer paths.
		if profile.RootPath != "" && !scannedPaths[filepath.Clean(profile.RootPath)] {
			if info, err := os.Stat(profile.RootPath); err == nil && info.IsDir() {
				inspectDevOps(profile.RootPath, acc)
			}
		}
	}

	// Merge user hints and explicit stack selections with Confidence: "user_override".
	selectedSet := make(map[string]bool)
	selectedOrder := []string{}
	addSelected := func(id string) {
		id = strings.TrimSpace(strings.ToLower(id))
		if id == "" || selectedSet[id] {
			return
		}
		selectedSet[id] = true
		selectedOrder = append(selectedOrder, id)
	}

	for _, rawStack := range req.SelectedStacks {
		rawLower := strings.TrimSpace(strings.ToLower(rawStack))
		norm := normalizeStackID(rawLower)
		if norm == "" {
			continue
		}
		addSelected(norm)
		applyStackToken(norm, "selectedStacks", acc)
		if rawLower != norm {
			applyStackToken(rawLower, "selectedStacks", acc)
		}
	}

	if profile.UserDescription != "" {
		hintStacks := parseProjectHint(profile.UserDescription, acc)
		for _, s := range hintStacks {
			addSelected(s)
		}
	}

	// Infer matching stack preset IDs from detected technologies so presets reflect reality.
	for _, inferred := range inferStackPresets(acc) {
		addSelected(inferred)
	}

	profile.SelectedStacks = selectedOrder
	profile.Techs = acc.list()
	profile.Languages = acc.namesByCategories("language")
	profile.Frameworks = acc.namesByCategories("frontend", "backend", "ui")
	profile.Databases = acc.namesByCategories("database")
	profile.DevOps = acc.namesByCategories("devops")
	profile.Testing = acc.namesByCategories("testing")

	// Compute capability flags
	profile.HasFrontend = hasFrontendSignal(acc, profile.Layers)
	profile.HasBackend = hasBackendSignal(acc, profile.Layers)
	profile.HasGitHub = acc.has("github") || acc.has("github-actions")
	profile.HasDocker = acc.has("docker") || acc.has("docker-compose")
	profile.HasKubernetes = acc.has("kubernetes") || acc.has("helm")

	// Resolve DevServerURL: explicit override > frontend layer > any layer > preset default
	if overrideURL := strings.TrimSpace(req.DevServerURL); overrideURL != "" {
		profile.DevServerURL = overrideURL
	} else {
		profile.DevServerURL = resolveWorkspaceDevURL(profile.Layers, profile.SelectedStacks, acc)
	}

	isMultiRepo := len(ws.Layers) > 1
	profile.ProjectType = buildPrimaryStack(acc, isMultiRepo)
	profile.Summary = buildGermanSummary(profile, isMultiRepo)

	return profile
}
