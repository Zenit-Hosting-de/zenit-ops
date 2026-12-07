package devstack

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

var (
	reScriptPortFlag = regexp.MustCompile(`(?:--port|-p)(?:=|\s+)(\d{2,5})\b`)
	reGoListenPort   = regexp.MustCompile(`(?:127\.0\.0\.1|localhost|0\.0\.0\.0)?:\s*(\d{4,5})\b`)
	reMakeTarget     = regexp.MustCompile(`^([a-zA-Z0-9][a-zA-Z0-9_.-]*)\s*:(?:[^=]|$)`)
	reSlugUnsafe     = regexp.MustCompile(`[^a-z0-9]+`)
	reCleanServiceID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

	sharedHealthTransport = &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   2 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     30 * time.Second,
	}
	sharedHealthClient = &http.Client{
		Transport: sharedHealthTransport,
	}
)

type discoveryTarget struct {
	dir       string
	layerID   string
	layerName string
	layerRole string
	warnings  *[]string
}

// noteOversized records a warning when path exceeds maxRepoFileBytes, which leaves it unparseable.
func (t discoveryTarget) noteOversized(path string) {
	if info, err := os.Stat(path); err == nil && info.Size() > maxRepoFileBytes && t.warnings != nil {
		*t.warnings = append(*t.warnings, fmt.Sprintf("%s ist größer als %d MiB (Lese-Limit) und wurde bei der Service-Erkennung übersprungen.", path, maxRepoFileBytes>>20))
	}
}

type repoServicesConfig struct {
	Mode     string        `json:"mode,omitempty"`     // "override" or "merge" (default: "override" when services non-empty)
	Override bool          `json:"override,omitempty"` // shorthand for mode="override"
	Services []ServiceSpec `json:"services"`
}

type nodePackageJSON struct {
	Name            string            `json:"name"`
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
}

// DiscoverServices inspects the workspace root and all configured layers (deduplicating paths)
// to detect runnable local development services with deterministic, URL-safe IDs.
func DiscoverServices(ws config.Workspace) []ServiceSpec {
	specs, _ := DiscoverServicesWithWarnings(ws)
	return specs
}

// DiscoverServicesWithWarnings also returns German notes on manifests that were skipped (e.g. over the read limit).
func DiscoverServicesWithWarnings(ws config.Workspace) ([]ServiceSpec, []string) {
	targets := collectDiscoveryTargets(ws)
	if len(targets) == 0 {
		return []ServiceSpec{}, nil
	}
	var warnings []string
	for i := range targets {
		targets[i].warnings = &warnings
	}

	out := make([]ServiceSpec, 0, 8)
	usedIDs := make(map[string]int)
	seenWorkCmd := make(map[string]bool)
	seenPkgDirs := make(map[string]bool)

	registerService := func(spec ServiceSpec, dedupeByWorkCmd bool, slugParts ...string) {
		spec.WorkspaceID = ws.ID
		spec.AutoDiscovered = true
		spec.WorkingDir = cleanAbsPath(spec.WorkingDir)

		workCmdKey := spec.WorkingDir + "\x00" + strings.TrimSpace(spec.Command)
		if dedupeByWorkCmd && seenWorkCmd[workCmdKey] {
			return
		}
		seenWorkCmd[workCmdKey] = true

		baseID := ""
		if rawID := strings.TrimSpace(spec.ID); rawID != "" {
			if reCleanServiceID.MatchString(rawID) {
				baseID = rawID
			} else if s := slugify(rawID); s != "" {
				baseID = buildServiceID(s)
			}
		}
		if baseID == "" {
			baseID = buildServiceID(slugParts...)
		}

		if count, exists := usedIDs[baseID]; exists {
			for {
				count++
				cand := fmt.Sprintf("%s-%d", baseID, count)
				if _, taken := usedIDs[cand]; !taken {
					usedIDs[baseID] = count
					usedIDs[cand] = 1
					spec.ID = cand
					break
				}
			}
		} else {
			usedIDs[baseID] = 1
			spec.ID = baseID
		}

		out = append(out, spec)
	}

	addService := func(spec ServiceSpec, slugParts ...string) {
		registerService(spec, true, slugParts...)
	}

	for _, t := range targets {
		if !dirExists(t.dir) {
			continue
		}

		// 0. Repo-bundled DevStack services (<target>/.agent/services.json)
		if discoverRepoServices(t, seenPkgDirs, registerService) {
			continue
		}

		beforeTarget := len(out)

		// 1. Frontend / Node package.json (root, common subdirectories, and monorepo workspaces)
		discoverNodeServices(t, seenPkgDirs, addService)

		// 2. Go (go.mod + cmd/<name>/main.go or root main.go)
		discoverGoServices(t, addService)

		// 3. Python (Django / FastAPI / Uvicorn / Flask)
		discoverPythonServices(t, addService)

		// 4. Rust (Cargo.toml binary)
		discoverRustServices(t, addService)

		// 4b. Monorepo apps/* and services/* subdirectories for Go / Python / Rust services
		discoverMonorepoBackendSubdirs(t, addService)

		// 5. Makefile fallback (targets dev / serve) if nothing else covered this directory
		if len(out) == beforeTarget {
			discoverMakeService(t, addService)
		}
	}

	return out, warnings
}

func loadRepoServicesConfig(dir string) (repoServicesConfig, bool) {
	cfgPath := filepath.Join(dir, ".agent", "services.json")
	raw, err := readRepoFile(cfgPath)
	if err != nil || len(raw) == 0 {
		return repoServicesConfig{}, false
	}
	var cfg repoServicesConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return repoServicesConfig{}, false
	}
	if len(cfg.Services) == 0 {
		return repoServicesConfig{}, false
	}
	return cfg, true
}

func discoverRepoServices(t discoveryTarget, seenPkgDirs map[string]bool, register func(ServiceSpec, bool, ...string)) bool {
	cfg, ok := loadRepoServicesConfig(t.dir)
	if !ok {
		t.noteOversized(filepath.Join(t.dir, ".agent", "services.json"))
		return false
	}

	shouldOverride := cfg.Override || !strings.EqualFold(strings.TrimSpace(cfg.Mode), "merge")
	added := 0

	for _, raw := range cfg.Services {
		cmd := strings.TrimSpace(raw.Command)
		if cmd == "" {
			continue
		}

		name := strings.TrimSpace(raw.Name)
		if name == "" {
			if id := strings.TrimSpace(raw.ID); id != "" {
				name = id
			} else {
				name = cmd
			}
		}

		category := strings.TrimSpace(raw.Category)
		if category == "" {
			category = "custom"
		}

		workDir := strings.TrimSpace(raw.WorkingDir)
		if workDir == "" {
			workDir = t.dir
		} else if !filepath.IsAbs(workDir) {
			workDir = filepath.Join(t.dir, workDir)
		}
		workDir = cleanAbsPath(workDir)

		port := raw.Port
		if port < 0 || port > 65535 {
			port = 0
		}

		layerID := strings.TrimSpace(raw.LayerID)
		if layerID == "" {
			layerID = t.layerID
		}

		restartPolicy, err := normalizeRestartPolicy(raw.RestartPolicy)
		if err != nil {
			restartPolicy = ""
		}

		maxRestarts := raw.MaxRestarts
		if maxRestarts < 0 {
			maxRestarts = 0
		}

		env := cloneEnvMap(raw.Env)
		if env != nil {
			if homeVal, hasHome := env["ZENIT_OPS_HOME"]; hasHome {
				trimmedHome := strings.TrimSpace(homeVal)
				if trimmedHome != "" && !filepath.IsAbs(trimmedHome) && !strings.HasPrefix(trimmedHome, "~") {
					env["ZENIT_OPS_HOME"] = cleanAbsPath(filepath.Join(t.dir, trimmedHome))
				}
			}
		}

		slugParts := []string{}
		if layerID != "" {
			slugParts = append(slugParts, layerID)
		}
		slugParts = append(slugParts, name)

		register(ServiceSpec{
			ID:            strings.TrimSpace(raw.ID),
			Name:          name,
			Category:      category,
			Command:       cmd,
			WorkingDir:    workDir,
			LayerID:       layerID,
			Port:          port,
			HealthURL:     strings.TrimSpace(raw.HealthURL),
			Env:           env,
			RestartPolicy: restartPolicy,
			MaxRestarts:   maxRestarts,
			DependsOn:     config.CleanStringSlice(raw.DependsOn),
			Disabled:      raw.Disabled,
			Evidence:      ".agent/services.json",
		}, false, slugParts...)
		added++

		if shouldOverride && workDir != "" {
			seenPkgDirs[workDir] = true
		}
	}

	if added == 0 {
		return false
	}
	return shouldOverride
}

func collectDiscoveryTargets(ws config.Workspace) []discoveryTarget {
	targets := make([]discoveryTarget, 0, 1+len(ws.Layers))
	indexByPath := make(map[string]int)

	rootPath := ""
	if p := strings.TrimSpace(ws.Path); p != "" {
		rootPath = cleanAbsPath(p)
		indexByPath[rootPath] = len(targets)
		targets = append(targets, discoveryTarget{
			dir:       rootPath,
			layerID:   "",
			layerName: strings.TrimSpace(ws.Name),
		})
	}

	for _, layer := range ws.Layers {
		lp := strings.TrimSpace(layer.Path)
		if lp == "" {
			continue
		}
		if !filepath.IsAbs(lp) && rootPath != "" {
			lp = filepath.Join(rootPath, lp)
		}
		lp = cleanAbsPath(lp)

		if idx, exists := indexByPath[lp]; exists {
			// Enrich existing root target with layer metadata if it had none.
			if targets[idx].layerID == "" && layer.ID != "" {
				targets[idx].layerID = layer.ID
				if strings.TrimSpace(layer.Name) != "" {
					targets[idx].layerName = strings.TrimSpace(layer.Name)
				}
				targets[idx].layerRole = strings.TrimSpace(layer.Role)
			}
			continue
		}

		indexByPath[lp] = len(targets)
		targets = append(targets, discoveryTarget{
			dir:       lp,
			layerID:   strings.TrimSpace(layer.ID),
			layerName: strings.TrimSpace(layer.Name),
			layerRole: strings.TrimSpace(layer.Role),
		})
	}

	return targets
}

func collectMonorepoChildSubdirs(baseDir string, parents ...string) []string {
	var found []string
	for _, parent := range parents {
		parentDir := filepath.Join(baseDir, parent)
		entries, err := os.ReadDir(parentDir)
		if err != nil {
			continue
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			n := e.Name()
			if strings.HasPrefix(n, ".") || n == "node_modules" || n == "vendor" || n == "dist" || n == "build" {
				continue
			}
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			found = append(found, filepath.ToSlash(filepath.Join(parent, n)))
		}
	}
	return found
}

func discoverMonorepoBackendSubdirs(t discoveryTarget, add func(ServiceSpec, ...string)) {
	for _, sub := range collectMonorepoChildSubdirs(t.dir, "apps", "services") {
		subDir := cleanAbsPath(filepath.Join(t.dir, filepath.FromSlash(sub)))
		subTarget := discoveryTarget{
			dir:       subDir,
			layerID:   t.layerID,
			layerName: sub,
			layerRole: t.layerRole,
		}
		discoverGoServices(subTarget, add)
		discoverPythonServices(subTarget, add)
		discoverRustServices(subTarget, add)
	}
}

func discoverNodeServices(t discoveryTarget, seenPkgDirs map[string]bool, add func(ServiceSpec, ...string)) {
	subdirs := []string{"", "frontend", "web", "client", "app", "ui", "webui"}
	subdirs = append(subdirs, collectMonorepoChildSubdirs(t.dir, "apps", "packages", "services")...)
	for _, sub := range subdirs {
		pkgDir := t.dir
		if sub != "" {
			pkgDir = filepath.Join(t.dir, filepath.FromSlash(sub))
		}
		pkgDir = cleanAbsPath(pkgDir)
		if seenPkgDirs[pkgDir] {
			continue
		}

		pkgPath := filepath.Join(pkgDir, "package.json")
		raw, err := readRepoFile(pkgPath)
		if err != nil {
			continue
		}
		seenPkgDirs[pkgDir] = true

		var pkg nodePackageJSON
		if err := json.Unmarshal(raw, &pkg); err != nil {
			t.noteOversized(pkgPath)
			continue
		}
		if len(pkg.Scripts) == 0 {
			continue
		}

		pm := detectPackageManager(pkgDir, t.dir)
		framework, scriptName, defaultPort, category := classifyNodeService(pkg, pkgDir, sub, t.layerRole)
		if scriptName == "" {
			continue
		}

		scriptBody := strings.TrimSpace(pkg.Scripts[scriptName])
		port := extractScriptPort(scriptBody, defaultPort)
		healthURL := ""
		if port > 0 {
			healthURL = fmt.Sprintf("http://127.0.0.1:%d", port)
		}

		cmd := formatNodeRunCommand(pm, scriptName)
		relEvidence := "package.json"
		if sub != "" {
			relEvidence = filepath.ToSlash(filepath.Join(sub, "package.json"))
		}
		evidence := fmt.Sprintf("%s (%s: %s)", relEvidence, framework, scriptName)

		name := buildNodeServiceName(framework, sub, t.layerName, pkg.Name)
		slugParts := []string{}
		if t.layerID != "" {
			slugParts = append(slugParts, t.layerID)
		}
		if sub != "" {
			slugParts = append(slugParts, sub)
		}
		slugParts = append(slugParts, strings.ToLower(framework))

		add(ServiceSpec{
			Name:       name,
			Category:   category,
			Command:    cmd,
			WorkingDir: pkgDir,
			LayerID:    t.layerID,
			Port:       port,
			HealthURL:  healthURL,
			Evidence:   evidence,
		}, slugParts...)
	}
}

func detectPackageManager(pkgDir, targetDir string) string {
	checkDirs := []string{pkgDir}
	if targetDir != "" && targetDir != pkgDir {
		checkDirs = append(checkDirs, targetDir)
	}
	for _, d := range checkDirs {
		if fileExists(filepath.Join(d, "bun.lock")) || fileExists(filepath.Join(d, "bun.lockb")) {
			return "bun"
		}
		if fileExists(filepath.Join(d, "pnpm-lock.yaml")) {
			return "pnpm"
		}
		if fileExists(filepath.Join(d, "yarn.lock")) {
			return "yarn"
		}
		if fileExists(filepath.Join(d, "package-lock.json")) {
			return "npm"
		}
	}
	return "npm"
}

func formatNodeRunCommand(pm, script string) string {
	switch pm {
	case "bun":
		return "bun run " + script
	case "pnpm":
		return "pnpm run " + script
	case "yarn":
		return "yarn " + script
	default:
		if script == "start" {
			return "npm start"
		}
		return "npm run " + script
	}
}

func hasNodeDep(pkg nodePackageJSON, names ...string) bool {
	for _, n := range names {
		if _, ok := pkg.Dependencies[n]; ok {
			return true
		}
		if _, ok := pkg.DevDependencies[n]; ok {
			return true
		}
	}
	return false
}

func classifyNodeService(pkg nodePackageJSON, pkgDir, sub, layerRole string) (framework, scriptName string, defaultPort int, category string) {
	scripts := pkg.Scripts
	devCmd := strings.ToLower(strings.TrimSpace(scripts["dev"]))
	startCmd := strings.ToLower(strings.TrimSpace(scripts["start"]))
	serveCmd := strings.ToLower(strings.TrimSpace(scripts["serve"]))

	pickScript := func(preferred ...string) string {
		for _, p := range preferred {
			if strings.TrimSpace(scripts[p]) != "" {
				return p
			}
		}
		return ""
	}

	// Angular
	if hasNodeDep(pkg, "@angular/core", "@angular/cli") ||
		fileExists(filepath.Join(pkgDir, "angular.json")) ||
		strings.Contains(startCmd, "ng serve") ||
		strings.Contains(devCmd, "ng serve") {
		if strings.Contains(startCmd, "ng serve") {
			scriptName = "start"
		} else if strings.Contains(devCmd, "ng serve") {
			scriptName = "dev"
		} else {
			scriptName = pickScript("start", "dev", "serve")
		}
		return "Angular", scriptName, 4200, "frontend"
	}

	// Next.js
	if hasNodeDep(pkg, "next") || strings.Contains(devCmd, "next dev") || strings.Contains(startCmd, "next dev") {
		return "Next.js", pickScript("dev", "start"), 3000, "frontend"
	}

	// Nuxt
	if hasNodeDep(pkg, "nuxt", "nuxt3") || strings.Contains(devCmd, "nuxt dev") {
		return "Nuxt", pickScript("dev", "start"), 3000, "frontend"
	}

	// Astro
	if hasNodeDep(pkg, "astro") || strings.Contains(devCmd, "astro dev") {
		return "Astro", pickScript("dev", "start"), 4321, "frontend"
	}

	// Svelte / SvelteKit
	if hasNodeDep(pkg, "svelte", "@sveltejs/kit") {
		return "Svelte", pickScript("dev", "start", "serve"), 5173, "frontend"
	}

	// Vue
	if hasNodeDep(pkg, "vue", "@vue/cli-service") {
		port := 5173
		if strings.Contains(serveCmd, "vue-cli-service") || strings.Contains(devCmd, "vue-cli-service") {
			port = 8080
		}
		return "Vue", pickScript("dev", "serve", "start"), port, "frontend"
	}

	// Vite (standalone or React+Vite)
	if hasNodeDep(pkg, "vite") || strings.Contains(devCmd, "vite") {
		return "Vite", pickScript("dev", "start", "serve"), 5173, "frontend"
	}

	// React (Create React App or custom)
	if hasNodeDep(pkg, "react", "react-scripts") {
		return "React", pickScript("dev", "start"), 3000, "frontend"
	}

	// Node backend frameworks
	if hasNodeDep(pkg, "@nestjs/core", "express", "fastify", "koa", "hono") {
		return "Node API", pickScript("dev", "start", "serve"), 3000, "backend"
	}

	// Fallback if dev/start/serve script exists
	chosen := pickScript("dev", "start", "serve")
	if chosen == "" {
		return "", "", 0, ""
	}
	cat := "frontend"
	if strings.EqualFold(layerRole, "backend") || strings.EqualFold(layerRole, "service") || strings.EqualFold(layerRole, "daemon") {
		cat = "backend"
	}
	return "Node", chosen, 3000, cat
}

func buildNodeServiceName(framework, sub, layerName, pkgName string) string {
	switch {
	case sub != "":
		return fmt.Sprintf("%s (%s)", framework, sub)
	case layerName != "":
		return fmt.Sprintf("%s (%s)", framework, layerName)
	case strings.TrimSpace(pkgName) != "":
		return fmt.Sprintf("%s (%s)", framework, strings.TrimSpace(pkgName))
	default:
		return framework + " Dev Server"
	}
}

func extractScriptPort(script string, fallback int) int {
	if m := reScriptPortFlag.FindStringSubmatch(script); len(m) == 2 {
		if p, err := strconv.Atoi(m[1]); err == nil && p > 0 && p <= 65535 {
			return p
		}
	}
	return fallback
}

func discoverGoServices(t discoveryTarget, add func(ServiceSpec, ...string)) {
	goModPath := filepath.Join(t.dir, "go.mod")
	goModRaw, err := readRepoFile(goModPath)
	if err != nil {
		return
	}
	moduleName := parseGoModuleName(string(goModRaw))

	// Inspect cmd/<name>/main.go
	cmdDir := filepath.Join(t.dir, "cmd")
	entries, err := os.ReadDir(cmdDir)
	foundCmd := false
	if err == nil {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)

		for _, name := range names {
			mainFile := filepath.Join(cmdDir, name, "main.go")
			if !fileExists(mainFile) {
				continue
			}
			foundCmd = true
			port := inferGoPort(name, moduleName, mainFile)
			healthURL := ""
			if port > 0 {
				healthURL = fmt.Sprintf("http://127.0.0.1:%d", port)
			}

			slugParts := []string{}
			if t.layerID != "" {
				slugParts = append(slugParts, t.layerID)
			}
			slugParts = append(slugParts, "go", name)

			add(ServiceSpec{
				Name:       fmt.Sprintf("Go: %s", name),
				Category:   "backend",
				Command:    fmt.Sprintf("go run ./cmd/%s", name),
				WorkingDir: t.dir,
				LayerID:    t.layerID,
				Port:       port,
				HealthURL:  healthURL,
				Evidence:   fmt.Sprintf("go.mod + cmd/%s/main.go", name),
			}, slugParts...)
		}
	}

	if foundCmd {
		return
	}

	// Fallback to root main.go
	rootMain := filepath.Join(t.dir, "main.go")
	if !fileExists(rootMain) {
		return
	}
	baseName := filepath.Base(t.dir)
	if moduleName != "" {
		parts := strings.Split(moduleName, "/")
		if last := strings.TrimSpace(parts[len(parts)-1]); last != "" {
			baseName = last
		}
	}
	port := inferGoPort(baseName, moduleName, rootMain)
	healthURL := ""
	if port > 0 {
		healthURL = fmt.Sprintf("http://127.0.0.1:%d", port)
	}

	slugParts := []string{}
	if t.layerID != "" {
		slugParts = append(slugParts, t.layerID)
	}
	slugParts = append(slugParts, "go", baseName)

	add(ServiceSpec{
		Name:       fmt.Sprintf("Go: %s", baseName),
		Category:   "backend",
		Command:    "go run .",
		WorkingDir: t.dir,
		LayerID:    t.layerID,
		Port:       port,
		HealthURL:  healthURL,
		Evidence:   "go.mod + main.go",
	}, slugParts...)
}

func parseGoModuleName(goMod string) string {
	scanner := bufio.NewScanner(strings.NewReader(goMod))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	return ""
}

func inferGoPort(binaryName, moduleName, mainFile string) int {
	if strings.EqualFold(binaryName, "zenit-ops") ||
		strings.HasSuffix(strings.ToLower(moduleName), "/zenit-ops") ||
		strings.EqualFold(moduleName, "zenit-ops") {
		return 3333
	}

	raw, err := readRepoFile(mainFile)
	if err == nil {
		content := string(raw)
		if matches := reGoListenPort.FindAllStringSubmatch(content, 8); len(matches) > 0 {
			for _, m := range matches {
				if len(m) == 2 {
					if p, err := strconv.Atoi(m[1]); err == nil && p >= 1024 && p <= 65535 {
						return p
					}
				}
			}
		}
	}
	return 8080
}

func discoverPythonServices(t discoveryTarget, add func(ServiceSpec, ...string)) {
	var combined strings.Builder
	evidenceFiles := make([]string, 0, 2)
	for _, fn := range []string{"pyproject.toml", "requirements.txt"} {
		if raw, err := readRepoFile(filepath.Join(t.dir, fn)); err == nil {
			combined.WriteString(strings.ToLower(string(raw)))
			combined.WriteByte('\n')
			evidenceFiles = append(evidenceFiles, fn)
		}
	}
	depsText := combined.String()

	// Django via manage.py
	if fileExists(filepath.Join(t.dir, "manage.py")) {
		slugParts := []string{}
		if t.layerID != "" {
			slugParts = append(slugParts, t.layerID)
		}
		slugParts = append(slugParts, "django")

		name := "Django Server"
		if t.layerName != "" {
			name = fmt.Sprintf("Django (%s)", t.layerName)
		}
		pyCmd := formatPythonCommand(t.dir, depsText, "python3", "manage.py runserver")
		add(ServiceSpec{
			Name:       name,
			Category:   "backend",
			Command:    pyCmd,
			WorkingDir: t.dir,
			LayerID:    t.layerID,
			Port:       8000,
			HealthURL:  "http://127.0.0.1:8000",
			Evidence:   "manage.py (Django)",
		}, slugParts...)
		return
	}

	if len(evidenceFiles) == 0 {
		return
	}

	// FastAPI / Uvicorn
	if strings.Contains(depsText, "fastapi") || strings.Contains(depsText, "uvicorn") {
		asgiTarget := detectPythonASGITarget(t.dir)
		slugParts := []string{}
		if t.layerID != "" {
			slugParts = append(slugParts, t.layerID)
		}
		slugParts = append(slugParts, "fastapi")

		name := "FastAPI (Uvicorn)"
		if t.layerName != "" {
			name = fmt.Sprintf("FastAPI (%s)", t.layerName)
		}
		uvCmd := formatPythonCommand(t.dir, depsText, "uvicorn", fmt.Sprintf("%s --reload", asgiTarget))
		add(ServiceSpec{
			Name:       name,
			Category:   "backend",
			Command:    uvCmd,
			WorkingDir: t.dir,
			LayerID:    t.layerID,
			Port:       8000,
			HealthURL:  "http://127.0.0.1:8000",
			Evidence:   fmt.Sprintf("%s (FastAPI/Uvicorn)", strings.Join(evidenceFiles, ", ")),
		}, slugParts...)
		return
	}

	// Flask
	if strings.Contains(depsText, "flask") && (fileExists(filepath.Join(t.dir, "app.py")) || fileExists(filepath.Join(t.dir, "wsgi.py"))) {
		slugParts := []string{}
		if t.layerID != "" {
			slugParts = append(slugParts, t.layerID)
		}
		slugParts = append(slugParts, "flask")

		name := "Flask Server"
		if t.layerName != "" {
			name = fmt.Sprintf("Flask (%s)", t.layerName)
		}
		flaskCmd := formatPythonCommand(t.dir, depsText, "flask", "run --reload")
		add(ServiceSpec{
			Name:       name,
			Category:   "backend",
			Command:    flaskCmd,
			WorkingDir: t.dir,
			LayerID:    t.layerID,
			Port:       5000,
			HealthURL:  "http://127.0.0.1:5000",
			Evidence:   fmt.Sprintf("%s (Flask)", strings.Join(evidenceFiles, ", ")),
		}, slugParts...)
	}
}

func formatPythonCommand(dir, depsText, binName, args string) string {
	// 1. Prefer project-local virtualenv (.venv / venv) binary if present.
	binCandidates := []string{binName}
	if binName == "python3" {
		binCandidates = []string{"python", "python3"}
	}
	venvDirs := []string{".venv", "venv"}
	binSubdir := "bin"
	ext := ""
	if runtime.GOOS == "windows" {
		binSubdir = "Scripts"
		ext = ".exe"
	}
	for _, vd := range venvDirs {
		for _, bc := range binCandidates {
			rel := filepath.Join(vd, binSubdir, bc+ext)
			if fileExists(filepath.Join(dir, rel)) {
				return filepath.ToSlash(rel) + " " + args
			}
		}
	}

	// 2. Detect uv project (uv.lock or [tool.uv]).
	if fileExists(filepath.Join(dir, "uv.lock")) || strings.Contains(depsText, "[tool.uv]") {
		tool := binName
		if tool == "python3" {
			tool = "python"
		}
		return "uv run " + tool + " " + args
	}

	// 3. Detect Poetry project (poetry.lock or [tool.poetry]).
	if fileExists(filepath.Join(dir, "poetry.lock")) || strings.Contains(depsText, "[tool.poetry]") {
		tool := binName
		if tool == "python3" {
			tool = "python"
		}
		return "poetry run " + tool + " " + args
	}

	return binName + " " + args
}

func detectPythonASGITarget(dir string) string {
	candidates := []struct {
		file   string
		target string
	}{
		{"main.py", "main:app"},
		{filepath.Join("app", "main.py"), "app.main:app"},
		{filepath.Join("src", "main.py"), "src.main:app"},
		{"app.py", "app:app"},
	}
	for _, c := range candidates {
		if fileExists(filepath.Join(dir, c.file)) {
			return c.target
		}
	}
	return "main:app"
}

func discoverRustServices(t discoveryTarget, add func(ServiceSpec, ...string)) {
	cargoPath := filepath.Join(t.dir, "Cargo.toml")
	raw, err := readRepoFile(cargoPath)
	if err != nil {
		return
	}
	content := string(raw)
	if !fileExists(filepath.Join(t.dir, "src", "main.rs")) && !strings.Contains(content, "[[bin]]") {
		return
	}

	lower := strings.ToLower(content)
	webFrameworks := []string{"actix-web", "axum", "rocket", "warp", "tide", "poem", "hyper", "salvo", "tower-http"}
	detectedFramework := ""
	for _, fw := range webFrameworks {
		if strings.Contains(lower, fw) {
			detectedFramework = fw
			break
		}
	}

	port := 0
	healthURL := ""
	evidence := "Cargo.toml (Rust binary)"
	if detectedFramework != "" {
		port = 8080
		healthURL = "http://127.0.0.1:8080"
		evidence = fmt.Sprintf("Cargo.toml (Rust: %s)", detectedFramework)
	}

	slugParts := []string{}
	if t.layerID != "" {
		slugParts = append(slugParts, t.layerID)
	}
	slugParts = append(slugParts, "rust", filepath.Base(t.dir))

	name := fmt.Sprintf("Rust: %s", filepath.Base(t.dir))
	if t.layerName != "" {
		name = fmt.Sprintf("Rust (%s)", t.layerName)
	}

	add(ServiceSpec{
		Name:       name,
		Category:   "backend",
		Command:    "cargo run",
		WorkingDir: t.dir,
		LayerID:    t.layerID,
		Port:       port,
		HealthURL:  healthURL,
		Evidence:   evidence,
	}, slugParts...)
}

func discoverMakeService(t discoveryTarget, add func(ServiceSpec, ...string)) {
	var makeFile string
	for _, candidate := range []string{"Makefile", "makefile", "GNUmakefile"} {
		p := filepath.Join(t.dir, candidate)
		if fileExists(p) {
			makeFile = p
			break
		}
	}
	if makeFile == "" {
		return
	}

	raw, err := readRepoFile(makeFile)
	if err != nil {
		return
	}

	hasDev := false
	hasServe := false
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "\t") || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "#") {
			continue
		}
		if m := reMakeTarget.FindStringSubmatch(line); len(m) == 2 {
			switch m[1] {
			case "dev":
				hasDev = true
			case "serve":
				hasServe = true
			}
		}
	}

	targetName := ""
	if hasDev {
		targetName = "dev"
	} else if hasServe {
		targetName = "serve"
	} else {
		return
	}

	slugParts := []string{}
	if t.layerID != "" {
		slugParts = append(slugParts, t.layerID)
	}
	slugParts = append(slugParts, "make", targetName)

	name := fmt.Sprintf("Make: %s", targetName)
	if t.layerName != "" {
		name = fmt.Sprintf("Make %s (%s)", targetName, t.layerName)
	}

	add(ServiceSpec{
		Name:       name,
		Category:   "backend",
		Command:    "make " + targetName,
		WorkingDir: t.dir,
		LayerID:    t.layerID,
		Evidence:   fmt.Sprintf("%s (target: %s)", filepath.Base(makeFile), targetName),
	}, slugParts...)
}

// ProbePort performs a fast TCP dial to 127.0.0.1:<port> to check if a local port is occupied.
func ProbePort(port int, timeout time.Duration) bool {
	if port <= 0 || port > 65535 {
		return false
	}
	if timeout <= 0 {
		timeout = 250 * time.Millisecond
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), timeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// ProbeHealthURL performs an HTTP GET request against rawURL and reports whether it returned
// a healthy status (2xx-3xx) along with the measured latency in milliseconds.
func ProbeHealthURL(ctx context.Context, rawURL string) (ok bool, latencyMs int64) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return false, 0
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false, 0
	}

	start := time.Now()
	resp, err := sharedHealthClient.Do(req)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return false, elapsed
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()

	return resp.StatusCode >= 200 && resp.StatusCode < 400, elapsed
}

func buildServiceID(parts ...string) string {
	cleaned := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := slugify(p); s != "" {
			cleaned = append(cleaned, s)
		}
	}
	if len(cleaned) == 0 {
		return "svc-service"
	}
	return "svc-" + strings.Join(cleaned, "-")
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = reSlugUnsafe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	return s
}

func cleanAbsPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(p)
}

// maxRepoFileBytes caps how much of one repo-controlled config file is read.
const maxRepoFileBytes = 1 << 20

// readRepoFile reads at most maxRepoFileBytes of a regular file: a repo symlink to
// /dev/zero or a FIFO would otherwise exhaust daemon memory or block forever.
func readRepoFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxRepoFileBytes))
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}
