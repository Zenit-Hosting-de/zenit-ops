package envarch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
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
			ID:             "angular-zenit",
			Label:          "Angular + @zenit-hosting/zenit-ui",
			Category:       "frontend",
			Description:    "Angular-Anwendung mit dem @zenit-hosting/zenit-ui Design-System, Standalone-Komponenten und Signals.",
			Frameworks:     []string{"Angular", "@zenit-hosting/zenit-ui"},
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

type inspectResult struct {
	packageManager string
	frontendDevURL string
	backendDevURL  string
	buildCmd       string
	testCmd        string
}

type packageJSONFile struct {
	Name             string            `json:"name"`
	Scripts          map[string]string `json:"scripts"`
	Dependencies     map[string]string `json:"dependencies"`
	DevDependencies  map[string]string `json:"devDependencies"`
	PeerDependencies map[string]string `json:"peerDependencies"`
	PackageManager   string            `json:"packageManager"`
}

func inspectPackageJSON(repoRoot, dir, sub, pkgPath, relPkg string, acc *techAccumulator) inspectResult {
	var res inspectResult
	raw, err := os.ReadFile(pkgPath)
	if err != nil {
		return res
	}
	var pkg packageJSONFile
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return res
	}

	// Merge dependencies deterministically (dependencies take precedence over devDependencies for version).
	deps := make(map[string]string, len(pkg.Dependencies)+len(pkg.DevDependencies))
	for k, v := range pkg.DevDependencies {
		deps[k] = v
	}
	for k, v := range pkg.Dependencies {
		deps[k] = v
	}

	// Detect package manager from lockfiles or packageManager field.
	pm, pmEvidence := detectJSPackageManager(repoRoot, dir, sub, pkg.PackageManager)
	res.packageManager = pm
	acc.add(DetectedTech{
		ID:         pm,
		Name:       pm,
		Category:   "package_manager",
		Confidence: "high",
		Evidence:   pmEvidence,
	})

	// TypeScript vs JavaScript
	if tsVer, ok := deps["typescript"]; ok {
		acc.add(DetectedTech{
			ID:         "typescript",
			Name:       "TypeScript",
			Category:   "language",
			Version:    cleanVersion(tsVer),
			Confidence: "high",
			Evidence:   relPkg,
		})
	} else if fileExists(filepath.Join(dir, "tsconfig.json")) {
		acc.add(DetectedTech{
			ID:         "typescript",
			Name:       "TypeScript",
			Category:   "language",
			Confidence: "high",
			Evidence:   relEvidence(sub, "tsconfig.json"),
		})
	} else {
		acc.add(DetectedTech{
			ID:         "javascript",
			Name:       "JavaScript",
			Category:   "language",
			Confidence: "high",
			Evidence:   relPkg,
		})
	}

	// Ordered deterministic dependency checks:
	// 1. Frontend & Meta-Frameworks
	if ver, ok := deps["@angular/core"]; ok {
		acc.add(DetectedTech{ID: "angular", Name: "Angular", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if zenitVer, ok := detectZenitUI(deps); ok {
		acc.add(DetectedTech{ID: "zenit-ui", Name: "@zenit-hosting/zenit-ui", Category: "ui", Version: cleanVersion(zenitVer), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["next"]; ok {
		acc.add(DetectedTech{ID: "nextjs", Name: "Next.js", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["react"]; ok {
		acc.add(DetectedTech{ID: "react", Name: "React", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["@remix-run/react"]; ok {
		acc.add(DetectedTech{ID: "remix", Name: "Remix", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	} else if ver, ok := deps["remix"]; ok {
		acc.add(DetectedTech{ID: "remix", Name: "Remix", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["nuxt"]; ok {
		acc.add(DetectedTech{ID: "nuxt", Name: "Nuxt", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	} else if ver, ok := deps["nuxt3"]; ok {
		acc.add(DetectedTech{ID: "nuxt", Name: "Nuxt", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["vue"]; ok {
		acc.add(DetectedTech{ID: "vue", Name: "Vue", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["@sveltejs/kit"]; ok {
		acc.add(DetectedTech{ID: "sveltekit", Name: "SvelteKit", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["svelte"]; ok {
		acc.add(DetectedTech{ID: "svelte", Name: "Svelte", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["astro"]; ok {
		acc.add(DetectedTech{ID: "astro", Name: "Astro", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["vite"]; ok {
		acc.add(DetectedTech{ID: "vite", Name: "Vite", Category: "frontend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}

	// 2. UI Libraries & Monorepo tools
	if ver, ok := deps["tailwindcss"]; ok {
		acc.add(DetectedTech{ID: "tailwindcss", Name: "Tailwind CSS", Category: "ui", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["primeng"]; ok {
		acc.add(DetectedTech{ID: "primeng", Name: "PrimeNG", Category: "ui", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["@angular/material"]; ok {
		acc.add(DetectedTech{ID: "angular-material", Name: "Angular Material", Category: "ui", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["nx"]; ok {
		acc.add(DetectedTech{ID: "nx", Name: "Nx", Category: "devops", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	} else if ver, ok := deps["@nx/workspace"]; ok {
		acc.add(DetectedTech{ID: "nx", Name: "Nx", Category: "devops", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	} else if ver, ok := deps["@nx/angular"]; ok {
		acc.add(DetectedTech{ID: "nx", Name: "Nx", Category: "devops", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	} else if fileExists(filepath.Join(dir, "nx.json")) {
		acc.add(DetectedTech{ID: "nx", Name: "Nx", Category: "devops", Confidence: "high", Evidence: relEvidence(sub, "nx.json")})
	}

	// 3. Node.js Backend Frameworks
	if ver, ok := deps["@nestjs/core"]; ok {
		acc.add(DetectedTech{ID: "nestjs", Name: "NestJS", Category: "backend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["express"]; ok {
		acc.add(DetectedTech{ID: "express", Name: "Express", Category: "backend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["fastify"]; ok {
		acc.add(DetectedTech{ID: "fastify", Name: "Fastify", Category: "backend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["hono"]; ok {
		acc.add(DetectedTech{ID: "hono", Name: "Hono", Category: "backend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["@trpc/server"]; ok {
		acc.add(DetectedTech{ID: "trpc", Name: "tRPC", Category: "backend", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}

	// 4. Databases & ORMs
	if ver, ok := deps["@prisma/client"]; ok {
		acc.add(DetectedTech{ID: "prisma", Name: "Prisma", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	} else if ver, ok := deps["prisma"]; ok {
		acc.add(DetectedTech{ID: "prisma", Name: "Prisma", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["drizzle-orm"]; ok {
		acc.add(DetectedTech{ID: "drizzle", Name: "Drizzle ORM", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["typeorm"]; ok {
		acc.add(DetectedTech{ID: "typeorm", Name: "TypeORM", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["pg"]; ok {
		acc.add(DetectedTech{ID: "postgres", Name: "PostgreSQL", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (pg)"})
	} else if ver, ok := deps["postgres"]; ok {
		acc.add(DetectedTech{ID: "postgres", Name: "PostgreSQL", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (postgres)"})
	}
	if ver, ok := deps["mysql2"]; ok {
		acc.add(DetectedTech{ID: "mysql", Name: "MySQL", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (mysql2)"})
	} else if ver, ok := deps["mysql"]; ok {
		acc.add(DetectedTech{ID: "mysql", Name: "MySQL", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (mysql)"})
	}
	if ver, ok := deps["mongodb"]; ok {
		acc.add(DetectedTech{ID: "mongodb", Name: "MongoDB", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (mongodb)"})
	} else if ver, ok := deps["mongoose"]; ok {
		acc.add(DetectedTech{ID: "mongodb", Name: "MongoDB", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (mongoose)"})
	}
	if ver, ok := deps["redis"]; ok {
		acc.add(DetectedTech{ID: "redis", Name: "Redis", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (redis)"})
	} else if ver, ok := deps["ioredis"]; ok {
		acc.add(DetectedTech{ID: "redis", Name: "Redis", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (ioredis)"})
	}
	if ver, ok := deps["better-sqlite3"]; ok {
		acc.add(DetectedTech{ID: "sqlite", Name: "SQLite", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (better-sqlite3)"})
	} else if ver, ok := deps["sqlite3"]; ok {
		acc.add(DetectedTech{ID: "sqlite", Name: "SQLite", Category: "database", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg + " (sqlite3)"})
	}

	// Peek at prisma/schema.prisma if present to detect datasource provider.
	inspectPrismaSchema(dir, sub, acc)

	// 5. Testing frameworks
	if ver, ok := deps["@playwright/test"]; ok {
		acc.add(DetectedTech{ID: "playwright", Name: "Playwright", Category: "testing", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	} else if ver, ok := deps["playwright"]; ok {
		acc.add(DetectedTech{ID: "playwright", Name: "Playwright", Category: "testing", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["cypress"]; ok {
		acc.add(DetectedTech{ID: "cypress", Name: "Cypress", Category: "testing", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["vitest"]; ok {
		acc.add(DetectedTech{ID: "vitest", Name: "Vitest", Category: "testing", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["jest"]; ok {
		acc.add(DetectedTech{ID: "jest", Name: "Jest", Category: "testing", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if ver, ok := deps["karma"]; ok {
		acc.add(DetectedTech{ID: "karma", Name: "Karma", Category: "testing", Version: cleanVersion(ver), Confidence: "high", Evidence: relPkg})
	}
	if sbVer, ok := detectStorybook(deps); ok {
		acc.add(DetectedTech{ID: "storybook", Name: "Storybook", Category: "testing", Version: cleanVersion(sbVer), Confidence: "high", Evidence: relPkg})
	}

	// 6. Commands from scripts
	if _, ok := pkg.Scripts["build"]; ok {
		cmd := formatJSScriptCmd(pm, "build")
		if sub != "" {
			cmd = fmt.Sprintf("cd %s && %s", sub, cmd)
		}
		res.buildCmd = cmd
	}
	if _, ok := pkg.Scripts["test"]; ok {
		cmd := formatJSScriptCmd(pm, "test")
		if sub != "" {
			cmd = fmt.Sprintf("cd %s && %s", sub, cmd)
		}
		res.testCmd = cmd
	} else if _, ok := pkg.Scripts["test:e2e"]; ok {
		cmd := formatJSScriptCmd(pm, "test:e2e")
		if sub != "" {
			cmd = fmt.Sprintf("cd %s && %s", sub, cmd)
		}
		res.testCmd = cmd
	}

	// 7. Smart DevServerURL
	_, hasAngular := deps["@angular/core"]
	_, hasNext := deps["next"]
	_, hasNuxt := deps["nuxt"]
	_, hasNuxt3 := deps["nuxt3"]
	_, hasSvelteKit := deps["@sveltejs/kit"]
	_, hasVite := deps["vite"]
	_, hasAstro := deps["astro"]
	_, hasReact := deps["react"]
	_, hasVue := deps["vue"]
	_, hasSvelte := deps["svelte"]
	_, hasNest := deps["@nestjs/core"]
	_, hasExpress := deps["express"]
	_, hasFastify := deps["fastify"]
	_, hasHono := deps["hono"]

	switch {
	case hasAngular:
		res.frontendDevURL = "http://127.0.0.1:4200"
	case hasNext:
		res.frontendDevURL = "http://127.0.0.1:3000"
	case hasNuxt || hasNuxt3:
		res.frontendDevURL = "http://127.0.0.1:3000"
	case hasSvelteKit:
		res.frontendDevURL = "http://127.0.0.1:5173"
	case hasVite:
		res.frontendDevURL = "http://127.0.0.1:5173"
	case hasAstro:
		res.frontendDevURL = "http://127.0.0.1:4321"
	case hasReact:
		res.frontendDevURL = "http://127.0.0.1:3000"
	case hasVue || hasSvelte:
		res.frontendDevURL = "http://127.0.0.1:5173"
	}

	if hasNest || hasExpress || hasFastify || hasHono {
		res.backendDevURL = "http://127.0.0.1:3000"
	}

	return res
}

func detectZenitUI(deps map[string]string) (string, bool) {
	if ver, ok := deps["@zenit-hosting/zenit-ui"]; ok {
		return ver, true
	}
	if ver, ok := deps["zenit-ui"]; ok {
		return ver, true
	}
	// Check npm alias values deterministically
	keys := make([]string, 0, len(deps))
	for k := range deps {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if strings.Contains(deps[k], "@zenit-hosting/zenit-ui") {
			return deps[k], true
		}
	}
	return "", false
}

func detectStorybook(deps map[string]string) (string, bool) {
	if ver, ok := deps["storybook"]; ok {
		return ver, true
	}
	keys := make([]string, 0, len(deps))
	for k := range deps {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if strings.HasPrefix(k, "@storybook/") {
			return deps[k], true
		}
	}
	return "", false
}

func detectJSPackageManager(repoRoot, dir, sub, pkgManagerField string) (string, string) {
	type lockCheck struct {
		file string
		pm   string
	}
	checks := []lockCheck{
		{"pnpm-lock.yaml", "pnpm"},
		{"yarn.lock", "yarn"},
		{"bun.lockb", "bun"},
		{"bun.lock", "bun"},
	}
	for _, c := range checks {
		if fileExists(filepath.Join(dir, c.file)) {
			return c.pm, relEvidence(sub, c.file)
		}
	}
	if dir != repoRoot {
		for _, c := range checks {
			if fileExists(filepath.Join(repoRoot, c.file)) {
				return c.pm, c.file
			}
		}
	}
	pmField := strings.ToLower(strings.TrimSpace(pkgManagerField))
	switch {
	case strings.HasPrefix(pmField, "pnpm"):
		return "pnpm", relEvidence(sub, "package.json")
	case strings.HasPrefix(pmField, "yarn"):
		return "yarn", relEvidence(sub, "package.json")
	case strings.HasPrefix(pmField, "bun"):
		return "bun", relEvidence(sub, "package.json")
	}
	if fileExists(filepath.Join(dir, "package-lock.json")) {
		return "npm", relEvidence(sub, "package-lock.json")
	}
	return "npm", relEvidence(sub, "package.json")
}

func formatJSScriptCmd(pm, script string) string {
	switch pm {
	case "pnpm":
		if script == "test" {
			return "pnpm test"
		}
		return "pnpm run " + script
	case "yarn":
		return "yarn " + script
	case "bun":
		return "bun run " + script
	default:
		if script == "test" {
			return "npm test"
		}
		return "npm run " + script
	}
}

func inspectPrismaSchema(dir, sub string, acc *techAccumulator) {
	schemaPath := filepath.Join(dir, "prisma", "schema.prisma")
	raw, err := os.ReadFile(schemaPath)
	if err != nil {
		return
	}
	rel := relEvidence(sub, "prisma/schema.prisma")
	acc.add(DetectedTech{ID: "prisma", Name: "Prisma", Category: "database", Confidence: "high", Evidence: rel})
	lower := strings.ToLower(string(raw))
	switch {
	case strings.Contains(lower, `"postgresql"`) || strings.Contains(lower, `"postgres"`):
		acc.add(DetectedTech{ID: "postgres", Name: "PostgreSQL", Category: "database", Confidence: "high", Evidence: rel})
	case strings.Contains(lower, `"mysql"`):
		acc.add(DetectedTech{ID: "mysql", Name: "MySQL", Category: "database", Confidence: "high", Evidence: rel})
	case strings.Contains(lower, `"sqlite"`):
		acc.add(DetectedTech{ID: "sqlite", Name: "SQLite", Category: "database", Confidence: "high", Evidence: rel})
	case strings.Contains(lower, `"mongodb"`):
		acc.add(DetectedTech{ID: "mongodb", Name: "MongoDB", Category: "database", Confidence: "high", Evidence: rel})
	}
}

func inspectGoMod(goModPath, relMod string, acc *techAccumulator) {
	raw, err := os.ReadFile(goModPath)
	if err != nil {
		return
	}
	lines := strings.Split(string(raw), "\n")
	goVersion := ""
	type modRule struct {
		prefix   string
		id       string
		name     string
		category string
	}
	rules := []modRule{
		{"github.com/gin-gonic/gin", "gin", "Gin", "backend"},
		{"github.com/labstack/echo", "echo", "Echo", "backend"},
		{"github.com/gofiber/fiber", "fiber", "Fiber", "backend"},
		{"github.com/go-chi/chi", "chi", "Chi", "backend"},
		{"google.golang.org/grpc", "grpc", "gRPC", "backend"},
		{"github.com/jackc/pgx", "postgres", "PostgreSQL", "database"},
		{"github.com/lib/pq", "postgres", "PostgreSQL", "database"},
		{"gorm.io/driver/postgres", "postgres", "PostgreSQL", "database"},
		{"gorm.io/gorm", "gorm", "GORM", "database"},
		{"gorm.io/driver/mysql", "mysql", "MySQL", "database"},
		{"github.com/go-sql-driver/mysql", "mysql", "MySQL", "database"},
		{"gorm.io/driver/sqlite", "sqlite", "SQLite", "database"},
		{"github.com/mattn/go-sqlite3", "sqlite", "SQLite", "database"},
		{"modernc.org/sqlite", "sqlite", "SQLite", "database"},
		{"github.com/redis/go-redis", "redis", "Redis", "database"},
		{"github.com/go-redis/redis", "redis", "Redis", "database"},
		{"go.mongodb.org/mongo-driver", "mongodb", "MongoDB", "database"},
	}

	found := make(map[string]DetectedTech)
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		// Strip trailing inline comments
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "go" && goVersion == "" {
			goVersion = cleanVersion(fields[1])
			continue
		}
		modPath := ""
		modVer := ""
		if len(fields) >= 3 && fields[0] == "require" {
			modPath = fields[1]
			modVer = cleanVersion(fields[2])
		} else if len(fields) >= 2 && !strings.HasPrefix(fields[0], "module") && !strings.HasPrefix(fields[0], "replace") && !strings.HasPrefix(fields[0], "exclude") && !strings.HasPrefix(fields[0], "toolchain") {
			modPath = fields[0]
			modVer = cleanVersion(fields[1])
		}
		if modPath == "" {
			continue
		}
		for _, r := range rules {
			if strings.HasPrefix(modPath, r.prefix) {
				if _, exists := found[r.id]; !exists {
					found[r.id] = DetectedTech{
						ID:         r.id,
						Name:       r.name,
						Category:   r.category,
						Version:    modVer,
						Confidence: "high",
						Evidence:   relMod,
					}
				}
			}
		}
	}

	acc.add(DetectedTech{
		ID:         "go",
		Name:       "Go",
		Category:   "language",
		Version:    goVersion,
		Confidence: "high",
		Evidence:   relMod,
	})
	// Emit in deterministic rule order
	seen := make(map[string]bool)
	for _, r := range rules {
		if seen[r.id] {
			continue
		}
		if t, ok := found[r.id]; ok {
			seen[r.id] = true
			acc.add(t)
		}
	}
}

type compiledTechRule struct {
	re       *regexp.Regexp
	id       string
	name     string
	category string
}

var (
	pyRequiresRe = regexp.MustCompile(`(?i)requires-python\s*=\s*["']([^"']+)["']`)
	pyTechRules  = []compiledTechRule{
		{regexp.MustCompile(`(?i)\bfastapi\b`), "fastapi", "FastAPI", "backend"},
		{regexp.MustCompile(`(?i)\bdjango\b`), "django", "Django", "backend"},
		{regexp.MustCompile(`(?i)\bflask\b`), "flask", "Flask", "backend"},
		{regexp.MustCompile(`(?i)\bsqlalchemy\b`), "sqlalchemy", "SQLAlchemy", "database"},
		{regexp.MustCompile(`(?i)\b(psycopg2?-binary|psycopg2?|asyncpg)\b`), "postgres", "PostgreSQL", "database"},
		{regexp.MustCompile(`(?i)\b(pymysql|mysqlclient)\b`), "mysql", "MySQL", "database"},
		{regexp.MustCompile(`(?i)\b(pymongo|motor)\b`), "mongodb", "MongoDB", "database"},
		{regexp.MustCompile(`(?i)\b(redis|aioredis)\b`), "redis", "Redis", "database"},
		{regexp.MustCompile(`(?i)\baiosqlite\b`), "sqlite", "SQLite", "database"},
		{regexp.MustCompile(`(?i)\bpytest\b`), "pytest", "pytest", "testing"},
	}
	cargoEditionRe = regexp.MustCompile(`(?m)^\s*edition\s*=\s*"([^"]+)"`)
	rustTechRules  = []compiledTechRule{
		{regexp.MustCompile(`(?m)(^\s*axum\s*=|["']axum["'])`), "axum", "Axum", "backend"},
		{regexp.MustCompile(`(?m)(^\s*actix-web\s*=|["']actix-web["'])`), "actix-web", "Actix-web", "backend"},
		{regexp.MustCompile(`(?m)(^\s*tokio\s*=|["']tokio["'])`), "tokio", "Tokio", "backend"},
		{regexp.MustCompile(`(?m)(^\s*sqlx\s*=|["']sqlx["'])`), "sqlx", "SQLx", "database"},
		{regexp.MustCompile(`(?m)(^\s*diesel\s*=|["']diesel["'])`), "diesel", "Diesel", "database"},
		{regexp.MustCompile(`(?m)(^\s*redis\s*=|["']redis["'])`), "redis", "Redis", "database"},
	}
)

func inspectPython(dir, sub, pyProjPath, reqTxtPath string, acc *techAccumulator) inspectResult {
	var res inspectResult
	var combined strings.Builder
	evidence := ""
	pyVersion := ""

	if raw, err := os.ReadFile(pyProjPath); err == nil {
		evidence = relEvidence(sub, "pyproject.toml")
		text := string(raw)
		combined.WriteString(text)
		combined.WriteByte('\n')
		if m := pyRequiresRe.FindStringSubmatch(text); len(m) == 2 {
			pyVersion = cleanVersion(m[1])
		}
	}
	if raw, err := os.ReadFile(reqTxtPath); err == nil {
		if evidence == "" {
			evidence = relEvidence(sub, "requirements.txt")
		}
		combined.Write(raw)
		combined.WriteByte('\n')
	}

	acc.add(DetectedTech{
		ID:         "python",
		Name:       "Python",
		Category:   "language",
		Version:    pyVersion,
		Confidence: "high",
		Evidence:   evidence,
	})

	lower := strings.ToLower(combined.String())

	// Package manager detection
	switch {
	case fileExists(filepath.Join(dir, "uv.lock")) || strings.Contains(lower, "[tool.uv]"):
		res.packageManager = "uv"
		acc.add(DetectedTech{ID: "uv", Name: "uv", Category: "package_manager", Confidence: "high", Evidence: evidence})
	case fileExists(filepath.Join(dir, "poetry.lock")) || strings.Contains(lower, "[tool.poetry]"):
		res.packageManager = "poetry"
		acc.add(DetectedTech{ID: "poetry", Name: "Poetry", Category: "package_manager", Confidence: "high", Evidence: evidence})
	default:
		res.packageManager = "pip"
		acc.add(DetectedTech{ID: "pip", Name: "pip", Category: "package_manager", Confidence: "high", Evidence: evidence})
	}

	hasFastAPI := false
	hasDjango := false
	hasFlask := false
	hasPytest := false

	for _, r := range pyTechRules {
		if r.re.MatchString(lower) {
			acc.add(DetectedTech{
				ID:         r.id,
				Name:       r.name,
				Category:   r.category,
				Confidence: "high",
				Evidence:   evidence,
			})
			switch r.id {
			case "fastapi":
				hasFastAPI = true
			case "django":
				hasDjango = true
			case "flask":
				hasFlask = true
			case "pytest":
				hasPytest = true
			}
		}
	}

	switch {
	case hasFastAPI || hasDjango:
		res.backendDevURL = "http://127.0.0.1:8000"
	case hasFlask:
		res.backendDevURL = "http://127.0.0.1:5000"
	default:
		res.backendDevURL = "http://127.0.0.1:8000"
	}

	res.buildCmd = "python3 -m compileall ."
	if hasPytest {
		switch res.packageManager {
		case "uv":
			res.testCmd = "uv run pytest"
		case "poetry":
			res.testCmd = "poetry run pytest"
		default:
			res.testCmd = "pytest"
		}
	}
	if sub != "" {
		res.buildCmd = fmt.Sprintf("cd %s && %s", sub, res.buildCmd)
		if res.testCmd != "" {
			res.testCmd = fmt.Sprintf("cd %s && %s", sub, res.testCmd)
		}
	}
	return res
}

func inspectCargoToml(cargoPath, relCargo string, acc *techAccumulator) inspectResult {
	var res inspectResult
	raw, err := os.ReadFile(cargoPath)
	if err != nil {
		return res
	}
	text := string(raw)
	edition := ""
	if m := cargoEditionRe.FindStringSubmatch(text); len(m) == 2 {
		edition = m[1]
	}

	acc.add(DetectedTech{
		ID:         "rust",
		Name:       "Rust",
		Category:   "language",
		Version:    edition,
		Confidence: "high",
		Evidence:   relCargo,
	})
	acc.add(DetectedTech{
		ID:         "cargo",
		Name:       "Cargo",
		Category:   "package_manager",
		Confidence: "high",
		Evidence:   relCargo,
	})

	lower := strings.ToLower(text)
	for _, r := range rustTechRules {
		if r.re.MatchString(lower) {
			acc.add(DetectedTech{
				ID:         r.id,
				Name:       r.name,
				Category:   r.category,
				Confidence: "high",
				Evidence:   relCargo,
			})
		}
	}
	if strings.Contains(lower, `"postgres"`) && (acc.has("sqlx") || acc.has("diesel")) {
		acc.add(DetectedTech{ID: "postgres", Name: "PostgreSQL", Category: "database", Confidence: "high", Evidence: relCargo})
	}
	res.backendDevURL = "http://127.0.0.1:8080"
	return res
}

type composerJSONFile struct {
	Require    map[string]string `json:"require"`
	RequireDev map[string]string `json:"require-dev"`
}

func inspectComposerJSON(compPath, relComp string, acc *techAccumulator) inspectResult {
	var res inspectResult
	raw, err := os.ReadFile(compPath)
	if err != nil {
		return res
	}
	var comp composerJSONFile
	if err := json.Unmarshal(raw, &comp); err != nil {
		return res
	}
	phpVer := cleanVersion(comp.Require["php"])
	acc.add(DetectedTech{ID: "php", Name: "PHP", Category: "language", Version: phpVer, Confidence: "high", Evidence: relComp})
	acc.add(DetectedTech{ID: "composer", Name: "Composer", Category: "package_manager", Confidence: "high", Evidence: relComp})

	if ver, ok := comp.Require["laravel/framework"]; ok {
		acc.add(DetectedTech{ID: "laravel", Name: "Laravel", Category: "backend", Version: cleanVersion(ver), Confidence: "high", Evidence: relComp})
		res.testCmd = "php artisan test"
	}
	hasSymfony := false
	for k := range comp.Require {
		if strings.HasPrefix(k, "symfony/framework-bundle") || strings.HasPrefix(k, "symfony/http-kernel") {
			hasSymfony = true
			break
		}
	}
	if hasSymfony {
		acc.add(DetectedTech{ID: "symfony", Name: "Symfony", Category: "backend", Confidence: "high", Evidence: relComp})
	}
	if _, ok := comp.RequireDev["phpunit/phpunit"]; ok {
		acc.add(DetectedTech{ID: "phpunit", Name: "PHPUnit", Category: "testing", Confidence: "high", Evidence: relComp})
		if res.testCmd == "" {
			res.testCmd = "vendor/bin/phpunit"
		}
	}
	res.backendDevURL = "http://127.0.0.1:8000"
	return res
}

func inspectJava(dir, sub string, acc *techAccumulator) (inspectResult, bool) {
	var res inspectResult
	pomPath := filepath.Join(dir, "pom.xml")
	gradlePath := filepath.Join(dir, "build.gradle")
	gradleKtsPath := filepath.Join(dir, "build.gradle.kts")

	var content, evidence string
	switch {
	case fileExists(pomPath):
		raw, err := os.ReadFile(pomPath)
		if err != nil {
			return res, false
		}
		content = string(raw)
		evidence = relEvidence(sub, "pom.xml")
		res.packageManager = "maven"
		res.buildCmd = "mvn package -DskipTests"
		res.testCmd = "mvn test"
		acc.add(DetectedTech{ID: "maven", Name: "Maven", Category: "package_manager", Confidence: "high", Evidence: evidence})
	case fileExists(gradlePath):
		raw, err := os.ReadFile(gradlePath)
		if err != nil {
			return res, false
		}
		content = string(raw)
		evidence = relEvidence(sub, "build.gradle")
		res.packageManager = "gradle"
		res.buildCmd = "./gradlew build -x test"
		res.testCmd = "./gradlew test"
		acc.add(DetectedTech{ID: "gradle", Name: "Gradle", Category: "package_manager", Confidence: "high", Evidence: evidence})
	case fileExists(gradleKtsPath):
		raw, err := os.ReadFile(gradleKtsPath)
		if err != nil {
			return res, false
		}
		content = string(raw)
		evidence = relEvidence(sub, "build.gradle.kts")
		res.packageManager = "gradle"
		res.buildCmd = "./gradlew build -x test"
		res.testCmd = "./gradlew test"
		acc.add(DetectedTech{ID: "gradle", Name: "Gradle", Category: "package_manager", Confidence: "high", Evidence: evidence})
	default:
		return res, false
	}

	acc.add(DetectedTech{ID: "java", Name: "Java", Category: "language", Confidence: "high", Evidence: evidence})
	lower := strings.ToLower(content)
	if strings.Contains(lower, "spring-boot") || strings.Contains(lower, "org.springframework.boot") {
		acc.add(DetectedTech{ID: "spring-boot", Name: "Spring Boot", Category: "backend", Confidence: "high", Evidence: evidence})
	}
	if strings.Contains(lower, "postgresql") {
		acc.add(DetectedTech{ID: "postgres", Name: "PostgreSQL", Category: "database", Confidence: "high", Evidence: evidence})
	}
	if strings.Contains(lower, "junit") {
		acc.add(DetectedTech{ID: "junit", Name: "JUnit", Category: "testing", Confidence: "high", Evidence: evidence})
	}
	res.backendDevURL = "http://127.0.0.1:8080"
	return res, true
}

func inspectDotNet(dir, sub string, acc *techAccumulator) (inspectResult, bool) {
	var res inspectResult
	entries, err := os.ReadDir(dir)
	if err != nil {
		return res, false
	}
	var csprojFiles []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".csproj") {
			csprojFiles = append(csprojFiles, e.Name())
		}
	}
	if len(csprojFiles) == 0 {
		return res, false
	}
	sort.Strings(csprojFiles)
	evidence := relEvidence(sub, csprojFiles[0])
	acc.add(DetectedTech{ID: "csharp", Name: "C#", Category: "language", Confidence: "high", Evidence: evidence})
	acc.add(DetectedTech{ID: "dotnet", Name: ".NET", Category: "backend", Confidence: "high", Evidence: evidence})
	acc.add(DetectedTech{ID: "dotnet-cli", Name: "dotnet", Category: "package_manager", Confidence: "high", Evidence: evidence})

	if raw, err := os.ReadFile(filepath.Join(dir, csprojFiles[0])); err == nil {
		lower := strings.ToLower(string(raw))
		if strings.Contains(lower, "npgsql") {
			acc.add(DetectedTech{ID: "postgres", Name: "PostgreSQL", Category: "database", Confidence: "high", Evidence: evidence})
		}
		if strings.Contains(lower, "xunit") {
			acc.add(DetectedTech{ID: "xunit", Name: "xUnit", Category: "testing", Confidence: "high", Evidence: evidence})
		}
	}
	res.backendDevURL = "http://127.0.0.1:5000"
	return res, true
}

func inspectDevOps(repoPath string, acc *techAccumulator) {
	// Dockerfile (root or common subdirs)
	for _, candidate := range []string{"Dockerfile", "dockerfile", "frontend/Dockerfile", "backend/Dockerfile"} {
		if fileExists(filepath.Join(repoPath, candidate)) {
			acc.add(DetectedTech{ID: "docker", Name: "Docker", Category: "devops", Confidence: "high", Evidence: candidate})
			break
		}
	}

	// Docker Compose
	for _, candidate := range []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"} {
		if fileExists(filepath.Join(repoPath, candidate)) {
			acc.add(DetectedTech{ID: "docker-compose", Name: "Docker Compose", Category: "devops", Confidence: "high", Evidence: candidate})
			acc.add(DetectedTech{ID: "docker", Name: "Docker", Category: "devops", Confidence: "high", Evidence: candidate})
			break
		}
	}

	// Kubernetes / Helm
	for _, candidate := range []string{"k8s", "kubernetes", "deploy/k8s"} {
		if dirExists(filepath.Join(repoPath, candidate)) {
			acc.add(DetectedTech{ID: "kubernetes", Name: "Kubernetes", Category: "devops", Confidence: "high", Evidence: candidate + "/"})
			break
		}
	}
	if fileExists(filepath.Join(repoPath, "Chart.yaml")) {
		acc.add(DetectedTech{ID: "helm", Name: "Helm", Category: "devops", Confidence: "high", Evidence: "Chart.yaml"})
		acc.add(DetectedTech{ID: "kubernetes", Name: "Kubernetes", Category: "devops", Confidence: "high", Evidence: "Chart.yaml"})
	} else if dirExists(filepath.Join(repoPath, "helm")) {
		acc.add(DetectedTech{ID: "helm", Name: "Helm", Category: "devops", Confidence: "high", Evidence: "helm/"})
		acc.add(DetectedTech{ID: "kubernetes", Name: "Kubernetes", Category: "devops", Confidence: "high", Evidence: "helm/"})
	} else if dirExists(filepath.Join(repoPath, "charts")) {
		acc.add(DetectedTech{ID: "helm", Name: "Helm", Category: "devops", Confidence: "high", Evidence: "charts/"})
		acc.add(DetectedTech{ID: "kubernetes", Name: "Kubernetes", Category: "devops", Confidence: "high", Evidence: "charts/"})
	}

	// Terraform (*.tf in root, terraform/, or infra/)
	if tfEvidence := findTerraformEvidence(repoPath); tfEvidence != "" {
		acc.add(DetectedTech{ID: "terraform", Name: "Terraform", Category: "devops", Confidence: "high", Evidence: tfEvidence})
	}

	// GitHub Actions (.github/workflows/)
	if dirExists(filepath.Join(repoPath, ".github", "workflows")) {
		acc.add(DetectedTech{ID: "github-actions", Name: "GitHub Actions", Category: "devops", Confidence: "high", Evidence: ".github/workflows/"})
	}

	// GitHub remote in .git/config (read-only)
	if raw, err := os.ReadFile(filepath.Join(repoPath, ".git", "config")); err == nil {
		if strings.Contains(strings.ToLower(string(raw)), "github.com") {
			acc.add(DetectedTech{ID: "github", Name: "GitHub", Category: "devops", Confidence: "high", Evidence: ".git/config"})
		}
	}

	// Standalone Playwright config if not already detected via package.json
	for _, candidate := range []string{"playwright.config.ts", "playwright.config.js", "frontend/playwright.config.ts"} {
		if fileExists(filepath.Join(repoPath, candidate)) {
			acc.add(DetectedTech{ID: "playwright", Name: "Playwright", Category: "testing", Confidence: "high", Evidence: candidate})
			break
		}
	}
}

func findTerraformEvidence(repoPath string) string {
	for _, sub := range []string{"", "terraform", "infra"} {
		dir := joinSubdir(repoPath, sub)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		var matches []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".tf") {
				matches = append(matches, e.Name())
			}
		}
		if len(matches) > 0 {
			sort.Strings(matches)
			return relEvidence(sub, matches[0])
		}
	}
	return ""
}

func normalizeStackID(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	switch s {
	case "angular-zenit", "angular+zenit-ui", "zenit-angular":
		return "angular-zenit"
	case "angular", "ng":
		return "angular"
	case "react", "react-vite":
		return "react"
	case "next", "nextjs", "next.js":
		return "nextjs"
	case "vue", "vue3", "nuxt", "nuxt3":
		return "vue"
	case "svelte", "sveltekit":
		return "svelte"
	case "go", "golang":
		return "go"
	case "node", "nodejs", "node.js", "node-ts", "express", "nestjs", "nest", "fastify":
		return "node-ts"
	case "python", "py", "fastapi", "django", "flask":
		return "python"
	case "rust", "cargo", "axum":
		return "rust"
	case "postgresql", "postgres", "pg":
		return "postgres"
	case "k8s", "kubernetes":
		return "kubernetes"
	case "mongo", "mongodb":
		return "mongodb"
	case "tailwind", "tailwindcss":
		return "tailwindcss"
	default:
		return s
	}
}

func applyStackToken(token, evidence string, acc *techAccumulator) {
	switch token {
	case "angular":
		acc.add(DetectedTech{ID: "angular", Name: "Angular", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "typescript", Name: "TypeScript", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "angular-zenit":
		acc.add(DetectedTech{ID: "angular", Name: "Angular", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "zenit-ui", Name: "@zenit-hosting/zenit-ui", Category: "ui", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "typescript", Name: "TypeScript", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "zenit-ui":
		acc.add(DetectedTech{ID: "zenit-ui", Name: "@zenit-hosting/zenit-ui", Category: "ui", Confidence: "user_override", Evidence: evidence})
	case "react":
		acc.add(DetectedTech{ID: "react", Name: "React", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "typescript", Name: "TypeScript", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "vite":
		acc.add(DetectedTech{ID: "vite", Name: "Vite", Category: "frontend", Confidence: "user_override", Evidence: evidence})
	case "nextjs":
		acc.add(DetectedTech{ID: "nextjs", Name: "Next.js", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "react", Name: "React", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "typescript", Name: "TypeScript", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "vue":
		acc.add(DetectedTech{ID: "vue", Name: "Vue", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "typescript", Name: "TypeScript", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "nuxt":
		acc.add(DetectedTech{ID: "nuxt", Name: "Nuxt", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "vue", Name: "Vue", Category: "frontend", Confidence: "user_override", Evidence: evidence})
	case "svelte":
		acc.add(DetectedTech{ID: "svelte", Name: "Svelte", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "typescript", Name: "TypeScript", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "sveltekit":
		acc.add(DetectedTech{ID: "sveltekit", Name: "SvelteKit", Category: "frontend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "svelte", Name: "Svelte", Category: "frontend", Confidence: "user_override", Evidence: evidence})
	case "astro":
		acc.add(DetectedTech{ID: "astro", Name: "Astro", Category: "frontend", Confidence: "user_override", Evidence: evidence})
	case "go":
		acc.add(DetectedTech{ID: "go", Name: "Go", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "node-ts":
		acc.add(DetectedTech{ID: "nodejs", Name: "Node.js", Category: "backend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "typescript", Name: "TypeScript", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "nestjs":
		acc.add(DetectedTech{ID: "nestjs", Name: "NestJS", Category: "backend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "typescript", Name: "TypeScript", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "express":
		acc.add(DetectedTech{ID: "express", Name: "Express", Category: "backend", Confidence: "user_override", Evidence: evidence})
	case "fastify":
		acc.add(DetectedTech{ID: "fastify", Name: "Fastify", Category: "backend", Confidence: "user_override", Evidence: evidence})
	case "python":
		acc.add(DetectedTech{ID: "python", Name: "Python", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "fastapi":
		acc.add(DetectedTech{ID: "fastapi", Name: "FastAPI", Category: "backend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "python", Name: "Python", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "django":
		acc.add(DetectedTech{ID: "django", Name: "Django", Category: "backend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "python", Name: "Python", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "flask":
		acc.add(DetectedTech{ID: "flask", Name: "Flask", Category: "backend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "python", Name: "Python", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "rust":
		acc.add(DetectedTech{ID: "rust", Name: "Rust", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "axum":
		acc.add(DetectedTech{ID: "axum", Name: "Axum", Category: "backend", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "rust", Name: "Rust", Category: "language", Confidence: "user_override", Evidence: evidence})
	case "postgres":
		acc.add(DetectedTech{ID: "postgres", Name: "PostgreSQL", Category: "database", Confidence: "user_override", Evidence: evidence})
	case "mysql":
		acc.add(DetectedTech{ID: "mysql", Name: "MySQL", Category: "database", Confidence: "user_override", Evidence: evidence})
	case "sqlite":
		acc.add(DetectedTech{ID: "sqlite", Name: "SQLite", Category: "database", Confidence: "user_override", Evidence: evidence})
	case "mongodb":
		acc.add(DetectedTech{ID: "mongodb", Name: "MongoDB", Category: "database", Confidence: "user_override", Evidence: evidence})
	case "redis":
		acc.add(DetectedTech{ID: "redis", Name: "Redis", Category: "database", Confidence: "user_override", Evidence: evidence})
	case "prisma":
		acc.add(DetectedTech{ID: "prisma", Name: "Prisma", Category: "database", Confidence: "user_override", Evidence: evidence})
	case "docker":
		acc.add(DetectedTech{ID: "docker", Name: "Docker", Category: "devops", Confidence: "user_override", Evidence: evidence})
	case "kubernetes":
		acc.add(DetectedTech{ID: "kubernetes", Name: "Kubernetes", Category: "devops", Confidence: "user_override", Evidence: evidence})
	case "helm":
		acc.add(DetectedTech{ID: "helm", Name: "Helm", Category: "devops", Confidence: "user_override", Evidence: evidence})
		acc.add(DetectedTech{ID: "kubernetes", Name: "Kubernetes", Category: "devops", Confidence: "user_override", Evidence: evidence})
	case "terraform":
		acc.add(DetectedTech{ID: "terraform", Name: "Terraform", Category: "devops", Confidence: "user_override", Evidence: evidence})
	case "github":
		acc.add(DetectedTech{ID: "github", Name: "GitHub", Category: "devops", Confidence: "user_override", Evidence: evidence})
	case "playwright":
		acc.add(DetectedTech{ID: "playwright", Name: "Playwright", Category: "testing", Confidence: "user_override", Evidence: evidence})
	case "cypress":
		acc.add(DetectedTech{ID: "cypress", Name: "Cypress", Category: "testing", Confidence: "user_override", Evidence: evidence})
	case "vitest":
		acc.add(DetectedTech{ID: "vitest", Name: "Vitest", Category: "testing", Confidence: "user_override", Evidence: evidence})
	case "jest":
		acc.add(DetectedTech{ID: "jest", Name: "Jest", Category: "testing", Confidence: "user_override", Evidence: evidence})
	case "pytest":
		acc.add(DetectedTech{ID: "pytest", Name: "pytest", Category: "testing", Confidence: "user_override", Evidence: evidence})
	case "tailwindcss":
		acc.add(DetectedTech{ID: "tailwindcss", Name: "Tailwind CSS", Category: "ui", Confidence: "user_override", Evidence: evidence})
	case "primeng":
		acc.add(DetectedTech{ID: "primeng", Name: "PrimeNG", Category: "ui", Confidence: "user_override", Evidence: evidence})
	}
}

type hintRule struct {
	re      *regexp.Regexp
	tokens  []string
	stackID string
}

var (
	angularVerHintRe = regexp.MustCompile(`(?i)\bangular\s+(\d+(?:\.\d+)?)\b`)
	hintRules        = []hintRule{
		{regexp.MustCompile(`(?i)(@zenit-hosting/zenit-ui|\bzenit[- ]?ui\b)`), []string{"zenit-ui"}, ""},
		{regexp.MustCompile(`(?i)\bangular\b`), []string{"angular"}, "angular"},
		{regexp.MustCompile(`(?i)\bnext(?:\.?js)?\b`), []string{"nextjs"}, "nextjs"},
		{regexp.MustCompile(`(?i)\breact\b`), []string{"react"}, "react"},
		{regexp.MustCompile(`(?i)\bvite\b`), []string{"vite"}, ""},
		{regexp.MustCompile(`(?i)\bnuxt\b`), []string{"nuxt"}, "vue"},
		{regexp.MustCompile(`(?i)\bvue(?:\s*3)?\b`), []string{"vue"}, "vue"},
		{regexp.MustCompile(`(?i)\bsveltekit\b`), []string{"sveltekit"}, "svelte"},
		{regexp.MustCompile(`(?i)\bsvelte\b`), []string{"svelte"}, "svelte"},
		{regexp.MustCompile(`(?i)\bastro\b`), []string{"astro"}, ""},
		{regexp.MustCompile(`(?i)\b(golang|go)\b`), []string{"go"}, "go"},
		{regexp.MustCompile(`(?i)\bnest(?:js)?\b`), []string{"nestjs"}, "node-ts"},
		{regexp.MustCompile(`(?i)\bexpress(?:js)?\b`), []string{"express"}, "node-ts"},
		{regexp.MustCompile(`(?i)\bfastify\b`), []string{"fastify"}, "node-ts"},
		{regexp.MustCompile(`(?i)\bnode(?:\.?js)?\b`), []string{"node-ts"}, "node-ts"},
		{regexp.MustCompile(`(?i)\bfastapi\b`), []string{"fastapi"}, "python"},
		{regexp.MustCompile(`(?i)\bdjango\b`), []string{"django"}, "python"},
		{regexp.MustCompile(`(?i)\bflask\b`), []string{"flask"}, "python"},
		{regexp.MustCompile(`(?i)\bpython\b`), []string{"python"}, "python"},
		{regexp.MustCompile(`(?i)\baxum\b`), []string{"axum"}, "rust"},
		{regexp.MustCompile(`(?i)\b(rust|cargo)\b`), []string{"rust"}, "rust"},
		{regexp.MustCompile(`(?i)\b(postgres(?:ql)?)\b`), []string{"postgres"}, ""},
		{regexp.MustCompile(`(?i)\bmysql\b`), []string{"mysql"}, ""},
		{regexp.MustCompile(`(?i)\bsqlite\b`), []string{"sqlite"}, ""},
		{regexp.MustCompile(`(?i)\bmongo(?:db)?\b`), []string{"mongodb"}, ""},
		{regexp.MustCompile(`(?i)\bredis\b`), []string{"redis"}, ""},
		{regexp.MustCompile(`(?i)\bprisma\b`), []string{"prisma"}, ""},
		{regexp.MustCompile(`(?i)\bdocker\b`), []string{"docker"}, ""},
		{regexp.MustCompile(`(?i)\b(kubernetes|k8s)\b`), []string{"kubernetes"}, ""},
		{regexp.MustCompile(`(?i)\bhelm\b`), []string{"helm"}, ""},
		{regexp.MustCompile(`(?i)\bterraform\b`), []string{"terraform"}, ""},
		{regexp.MustCompile(`(?i)\bgithub\b`), []string{"github"}, ""},
		{regexp.MustCompile(`(?i)\bplaywright\b`), []string{"playwright"}, ""},
		{regexp.MustCompile(`(?i)\bcypress\b`), []string{"cypress"}, ""},
		{regexp.MustCompile(`(?i)\bvitest\b`), []string{"vitest"}, ""},
		{regexp.MustCompile(`(?i)\bjest\b`), []string{"jest"}, ""},
		{regexp.MustCompile(`(?i)\bpytest\b`), []string{"pytest"}, ""},
		{regexp.MustCompile(`(?i)\btailwind(?:css)?\b`), []string{"tailwindcss"}, ""},
		{regexp.MustCompile(`(?i)\bprimeng\b`), []string{"primeng"}, ""},
	}
)

func parseProjectHint(hint string, acc *techAccumulator) []string {
	var matchedStacks []string
	seen := make(map[string]bool)
	for _, r := range hintRules {
		if r.re.MatchString(hint) {
			for _, tok := range r.tokens {
				applyStackToken(tok, "projectHint", acc)
			}
			if r.stackID != "" && !seen[r.stackID] {
				seen[r.stackID] = true
				matchedStacks = append(matchedStacks, r.stackID)
			}
		}
	}
	// If Angular version is explicitly mentioned in hint (e.g. "Angular 22"), preserve it when not already known.
	if m := angularVerHintRe.FindStringSubmatch(hint); len(m) == 2 {
		if t, ok := acc.get("angular"); ok && t.Version == "" {
			t.Version = m[1]
			acc.byID["angular"] = t
		}
	}
	if acc.has("angular") && acc.has("zenit-ui") && !seen["angular-zenit"] {
		matchedStacks = append(matchedStacks, "angular-zenit")
	}
	return matchedStacks
}

func inferStackPresets(acc *techAccumulator) []string {
	var out []string
	if acc.has("angular") && acc.has("zenit-ui") {
		out = append(out, "angular-zenit")
	} else if acc.has("angular") {
		out = append(out, "angular")
	}
	if acc.has("nextjs") {
		out = append(out, "nextjs")
	} else if acc.has("react") {
		out = append(out, "react")
	}
	if acc.has("vue") || acc.has("nuxt") {
		out = append(out, "vue")
	}
	if acc.has("svelte") || acc.has("sveltekit") {
		out = append(out, "svelte")
	}
	if acc.has("go") {
		out = append(out, "go")
	}
	if acc.has("nestjs") || acc.has("express") || acc.has("fastify") || acc.has("hono") || acc.has("nodejs") {
		out = append(out, "node-ts")
	}
	if acc.has("python") || acc.has("fastapi") || acc.has("django") || acc.has("flask") {
		out = append(out, "python")
	}
	if acc.has("rust") || acc.has("axum") || acc.has("actix-web") {
		out = append(out, "rust")
	}
	return out
}

func hasFrontendSignal(acc *techAccumulator, layers []LayerProfile) bool {
	for _, t := range acc.list() {
		if t.Category == "frontend" || t.Category == "ui" {
			return true
		}
	}
	for _, l := range layers {
		switch strings.ToLower(strings.TrimSpace(l.Role)) {
		case "frontend", "ui", "ui-lib", "web":
			return true
		}
	}
	return false
}

func hasBackendSignal(acc *techAccumulator, layers []LayerProfile) bool {
	for _, t := range acc.list() {
		if t.Category == "backend" {
			return true
		}
		switch t.ID {
		case "go", "python", "rust", "php", "java", "csharp", "nextjs", "nuxt", "sveltekit", "remix":
			return true
		}
	}
	for _, l := range layers {
		switch strings.ToLower(strings.TrimSpace(l.Role)) {
		case "backend", "api", "service", "daemon", "worker":
			return true
		}
	}
	return false
}

func resolveWorkspaceDevURL(layers []LayerProfile, selectedStacks []string, acc *techAccumulator) string {
	// 1. Prefer a layer with frontend tech or frontend role
	for _, l := range layers {
		if l.DevServerURL == "" {
			continue
		}
		role := strings.ToLower(l.Role)
		if role == "frontend" || role == "web" || role == "ui" {
			return l.DevServerURL
		}
		for _, t := range l.Techs {
			if t.Category == "frontend" {
				return l.DevServerURL
			}
		}
	}
	// 2. Any layer with a DevServerURL
	for _, l := range layers {
		if l.DevServerURL != "" {
			return l.DevServerURL
		}
	}
	// 3. Fallback from selected stacks / preset defaults (frontend/fullstack first)
	presets := StackPresets()
	presetMap := make(map[string]StackPreset, len(presets))
	for _, p := range presets {
		presetMap[p.ID] = p
	}
	for _, s := range selectedStacks {
		if p, ok := presetMap[s]; ok && (p.Category == "frontend" || p.Category == "fullstack") && p.DefaultDevURL != "" {
			return p.DefaultDevURL
		}
	}
	for _, s := range selectedStacks {
		if p, ok := presetMap[s]; ok && p.DefaultDevURL != "" {
			return p.DefaultDevURL
		}
	}
	// 4. Direct tech fallback
	switch {
	case acc.has("angular"):
		return "http://127.0.0.1:4200"
	case acc.has("vite") || acc.has("sveltekit") || acc.has("vue") || acc.has("svelte"):
		return "http://127.0.0.1:5173"
	case acc.has("nextjs") || acc.has("nuxt") || acc.has("react") || acc.has("express") || acc.has("nestjs") || acc.has("fastify"):
		return "http://127.0.0.1:3000"
	case acc.has("python") || acc.has("fastapi") || acc.has("django"):
		return "http://127.0.0.1:8000"
	case acc.has("go") || acc.has("rust") || acc.has("java"):
		return "http://127.0.0.1:8080"
	}
	return ""
}

func buildPrimaryStack(acc *techAccumulator, isMultiRepo bool) string {
	var frontendPart string
	switch {
	case acc.has("angular"):
		t, _ := acc.get("angular")
		frontendPart = formatWithMajor("Angular", t.Version)
		if acc.has("zenit-ui") && !hasBackendTech(acc) {
			frontendPart += " + @zenit-hosting/zenit-ui"
		}
	case acc.has("nextjs"):
		t, _ := acc.get("nextjs")
		frontendPart = formatWithMajor("Next.js", t.Version) + " Fullstack"
	case acc.has("nuxt"):
		t, _ := acc.get("nuxt")
		frontendPart = formatWithMajor("Nuxt", t.Version)
	case acc.has("sveltekit"):
		frontendPart = "SvelteKit"
	case acc.has("remix"):
		frontendPart = "Remix"
	case acc.has("react"):
		frontendPart = "React"
		if acc.has("vite") {
			frontendPart += " + Vite"
		}
	case acc.has("vue"):
		t, _ := acc.get("vue")
		frontendPart = formatWithMajor("Vue", t.Version)
		if acc.has("vite") {
			frontendPart += " + Vite"
		}
	case acc.has("svelte"):
		frontendPart = "Svelte"
		if acc.has("vite") {
			frontendPart += " + Vite"
		}
	case acc.has("astro"):
		frontendPart = "Astro"
	}

	var backendPart string
	switch {
	case acc.has("go"):
		switch {
		case acc.has("gin"):
			backendPart = "Go (Gin) Backend"
		case acc.has("echo"):
			backendPart = "Go (Echo) Backend"
		case acc.has("fiber"):
			backendPart = "Go (Fiber) Backend"
		case acc.has("chi"):
			backendPart = "Go (Chi) Backend"
		default:
			backendPart = "Go Backend"
		}
	case acc.has("fastapi"):
		backendPart = "Python FastAPI"
	case acc.has("django"):
		backendPart = "Python Django"
	case acc.has("flask"):
		backendPart = "Python Flask"
	case acc.has("python"):
		backendPart = "Python Backend"
	case acc.has("axum"):
		backendPart = "Rust (Axum)"
	case acc.has("actix-web"):
		backendPart = "Rust (Actix-web)"
	case acc.has("rust"):
		backendPart = "Rust"
	case acc.has("nestjs"):
		backendPart = "NestJS API"
	case acc.has("fastify"):
		backendPart = "Fastify API"
	case acc.has("express"):
		backendPart = "Express API"
	case acc.has("hono"):
		backendPart = "Hono API"
	case acc.has("nodejs"):
		backendPart = "Node.js API"
	case acc.has("spring-boot"):
		backendPart = "Java Spring Boot"
	case acc.has("java"):
		backendPart = "Java Backend"
	case acc.has("laravel"):
		backendPart = "PHP Laravel"
	case acc.has("symfony"):
		backendPart = "PHP Symfony"
	case acc.has("php"):
		backendPart = "PHP Backend"
	case acc.has("dotnet"):
		backendPart = ".NET Backend"
	}

	result := ""
	switch {
	case frontendPart != "" && backendPart != "":
		result = frontendPart + " + " + backendPart
	case frontendPart != "":
		result = frontendPart
	case backendPart != "":
		result = backendPart
	default:
		langs := acc.namesByCategories("language")
		if len(langs) > 0 {
			result = strings.Join(langs, " + ")
		} else if acc.has("terraform") || acc.has("kubernetes") || acc.has("docker") {
			result = "DevOps / Infrastruktur"
		} else {
			result = "Allgemeines Softwareprojekt"
		}
	}

	if isMultiRepo {
		result += " (Multi-Repo)"
	}
	return result
}

func hasBackendTech(acc *techAccumulator) bool {
	for _, t := range acc.list() {
		if t.Category == "backend" {
			return true
		}
		switch t.ID {
		case "go", "python", "rust", "php", "java", "csharp":
			return true
		}
	}
	return false
}

func buildGermanSummary(p ProjectProfile, isMultiRepo bool) string {
	var parts []string
	if isMultiRepo {
		parts = append(parts, fmt.Sprintf("Multi-Repo-Solution (%d Layer): %s.", len(p.Layers), p.ProjectType))
	} else {
		parts = append(parts, fmt.Sprintf("Erkannter Stack: %s.", p.ProjectType))
	}
	if len(p.Languages) > 0 {
		parts = append(parts, "Sprachen: "+strings.Join(p.Languages, ", ")+".")
	}
	if len(p.Frameworks) > 0 {
		parts = append(parts, "Frameworks & UI: "+strings.Join(p.Frameworks, ", ")+".")
	}
	if len(p.Databases) > 0 {
		parts = append(parts, "Datenbanken/ORMs: "+strings.Join(p.Databases, ", ")+".")
	}
	if len(p.Testing) > 0 {
		parts = append(parts, "Tests: "+strings.Join(p.Testing, ", ")+".")
	}
	if len(p.DevOps) > 0 {
		parts = append(parts, "DevOps: "+strings.Join(p.DevOps, ", ")+".")
	}
	if p.UserDescription != "" {
		parts = append(parts, "Benutzerhinweise wurden berücksichtigt.")
	}
	return strings.Join(parts, " ")
}

func formatWithMajor(name, ver string) string {
	major := extractMajor(ver)
	if major == "" {
		return name
	}
	return name + " " + major
}

var majorNumRe = regexp.MustCompile(`(\d+)`)

func extractMajor(ver string) string {
	ver = strings.TrimSpace(ver)
	if ver == "" {
		return ""
	}
	m := majorNumRe.FindStringSubmatch(ver)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

var semverCleanRe = regexp.MustCompile(`(\d+(?:\.\d+){0,2})`)

func cleanVersion(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || s == "*" || strings.EqualFold(s, "latest") {
		return ""
	}
	// Handle npm alias syntax like "npm:@zenit-hosting/zenit-ui@^0.2.4"
	if strings.HasPrefix(s, "npm:") {
		if idx := strings.LastIndex(s, "@"); idx > 4 {
			s = s[idx+1:]
		}
	}
	m := semverCleanRe.FindStringSubmatch(s)
	if len(m) >= 2 {
		return m[1]
	}
	return ""
}

func joinSubdir(base, sub string) string {
	if sub == "" {
		return base
	}
	return filepath.Join(base, sub)
}

func relEvidence(sub, file string) string {
	if sub == "" {
		return file
	}
	return sub + "/" + file
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}
