package dockerops

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	defaultComposeTimeout      = 3 * time.Minute
	defaultComposeBuildTimeout = 5 * time.Minute

	maxComposeFileBytes = 2 << 20 // 2 MiB
)

var (
	reComposeFileVariant = regexp.MustCompile(`^(?:docker-compose|compose)(?:\.([A-Za-z0-9][A-Za-z0-9_.-]*))?\.ya?ml$`)
)

var ignoredScanDirs = map[string]bool{
	".git":         true,
	".idea":        true,
	".vscode":      true,
	".next":        true,
	".nuxt":        true,
	".venv":        true,
	".zenit-ops":   true,
	"node_modules": true,
	"vendor":       true,
	"venv":         true,
	"__pycache__":  true,
	"dist":         true,
	"build":        true,
	"target":       true,
}

func isComposeFilename(name string) bool {
	if name == "" || strings.Contains(name, "..") {
		return false
	}
	return reComposeFileVariant.MatchString(name)
}

func composeFileVariant(name string) string {
	m := reComposeFileVariant.FindStringSubmatch(name)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

// DiscoverComposeStacks scans the workspace root, configured layers, and their subdirectories
// up to depth 2 (e.g. deploy/, docker/, infra/ and nested env folders) for Docker Compose files
// including override/env variants (docker-compose.*.yml, compose.*.yml) while never touching protected paths.
func (c *Client) DiscoverComposeStacks(ws config.Workspace) []ComposeStack {
	stacks := []ComposeStack{}
	seenFiles := make(map[string]bool)

	type scanRoot struct {
		dir       string
		layerName string
		isWSRoot  bool
	}

	var roots []scanRoot
	wsRoot := ""
	if strings.TrimSpace(ws.Path) != "" {
		if abs, err := filepath.Abs(ws.Path); err == nil {
			wsRoot = filepath.Clean(abs)
		}
	}

	// Scan workspace root itself (depth 0) first, then layers (depth 0..2) so layer subdirs
	// inside the workspace keep their LayerName, then workspace root depth-1..2 subdirs.
	scanDir := func(dir, layerName string, isWSRoot bool) {
		if dir == "" || config.IsProtectedPath(dir) {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		var composeFiles []string
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			fname := entry.Name()
			if isComposeFilename(fname) {
				composeFiles = append(composeFiles, fname)
			}
		}
		sort.Strings(composeFiles)

		for _, fname := range composeFiles {
			candidate := filepath.Join(dir, fname)
			info, err := os.Stat(candidate)
			if err != nil || info.IsDir() {
				continue
			}
			absFile, err := filepath.Abs(candidate)
			if err != nil {
				continue
			}
			absFile = filepath.Clean(absFile)
			realPath, err := filepath.EvalSymlinks(absFile)
			if err != nil || config.IsProtectedPath(realPath) {
				continue
			}
			dedupKey := realPath
			if seenFiles[dedupKey] {
				continue
			}
			seenFiles[dedupKey] = true

			projName, services := parseComposeFile(absFile)
			stackName := projName
			if stackName == "" {
				if isWSRoot && strings.TrimSpace(ws.Name) != "" {
					stackName = strings.TrimSpace(ws.Name)
				} else if layerName != "" && filepath.Clean(dir) == resolveLayerRoot(wsRoot, layerName, ws.Layers) {
					stackName = layerName
				} else {
					stackName = filepath.Base(dir)
				}
				if variant := composeFileVariant(fname); variant != "" {
					stackName = fmt.Sprintf("%s (%s)", stackName, variant)
				}
			}

			stacks = append(stacks, ComposeStack{
				ID:         deterministicStackID(absFile),
				Name:       stackName,
				FilePath:   absFile,
				WorkingDir: dir,
				LayerName:  layerName,
				Services:   services,
			})
		}
	}

	var scanSubdirs func(baseDir, layerName string, depth int)
	scanSubdirs = func(baseDir, layerName string, depth int) {
		if depth <= 0 || baseDir == "" || config.IsProtectedPath(baseDir) {
			return
		}
		entries, err := os.ReadDir(baseDir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := entry.Name()
			if shouldSkipScanDir(name) {
				continue
			}
			subDir := filepath.Join(baseDir, name)
			scanDir(subDir, layerName, false)
			if depth > 1 {
				scanSubdirs(subDir, layerName, depth-1)
			}
		}
	}

	if wsRoot != "" {
		scanDir(wsRoot, "", true)
	}

	for _, layer := range ws.Layers {
		layerPath := resolveLayerPath(wsRoot, layer.Path)
		if layerPath == "" {
			continue
		}
		lName := strings.TrimSpace(layer.Name)
		if lName == "" {
			lName = strings.TrimSpace(layer.ID)
		}
		roots = append(roots, scanRoot{dir: layerPath, layerName: lName})
	}

	for _, r := range roots {
		scanDir(r.dir, r.layerName, false)
		scanSubdirs(r.dir, r.layerName, 2)
	}

	if wsRoot != "" {
		scanSubdirs(wsRoot, "", 2)
	}

	sort.Slice(stacks, func(i, j int) bool {
		return stacks[i].FilePath < stacks[j].FilePath
	})

	return stacks
}

func resolveLayerPath(wsRoot, rawPath string) string {
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		return ""
	}
	if !filepath.IsAbs(rawPath) && wsRoot != "" {
		rawPath = filepath.Join(wsRoot, rawPath)
	}
	abs, err := filepath.Abs(rawPath)
	if err != nil {
		return ""
	}
	return filepath.Clean(abs)
}

func resolveLayerRoot(wsRoot, layerName string, layers []config.LayerConfig) string {
	for _, layer := range layers {
		name := strings.TrimSpace(layer.Name)
		if name == "" {
			name = strings.TrimSpace(layer.ID)
		}
		if name == layerName {
			return resolveLayerPath(wsRoot, layer.Path)
		}
	}
	return ""
}

func shouldSkipScanDir(name string) bool {
	if name == "" {
		return true
	}
	if strings.HasPrefix(name, ".") {
		return true
	}
	return ignoredScanDirs[name]
}

func deterministicStackID(absFilePath string) string {
	sum := sha256.Sum256([]byte(filepath.ToSlash(filepath.Clean(absFilePath))))
	return fmt.Sprintf("stack-%x", sum[:6])
}

// parseComposeFile performs a lightweight, pure-Go line parse of a Docker Compose YAML file
// to extract an optional top-level `name:` and the keys under top-level `services:`.
func parseComposeFile(filePath string) (projectName string, services []string) {
	services = []string{}

	f, err := os.Open(filePath)
	if err != nil {
		return "", services
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxComposeFileBytes))
	if err != nil {
		return "", services
	}

	seen := make(map[string]bool)
	inServices := false
	serviceIndent := -1

	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimRight(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || trimmed == "---" || trimmed == "..." {
			continue
		}

		indent := countLeadingSpaces(line)
		if indent == 0 {
			inServices = false
			serviceIndent = -1

			key, rest, ok := splitYAMLMappingLine(trimmed)
			if !ok {
				continue
			}
			switch key {
			case "name":
				if val := parseYAMLScalarValue(rest); val != "" {
					projectName = val
				}
			case "services":
				val := stripYAMLInlineComment(rest)
				if val == "" {
					inServices = true
					serviceIndent = -1
				}
			}
			continue
		}

		if !inServices {
			continue
		}

		// Ignore YAML sequence items when looking for service mapping keys.
		if strings.HasPrefix(trimmed, "-") {
			continue
		}

		if serviceIndent == -1 {
			if key, _, ok := splitYAMLMappingLine(trimmed); ok && key != "" && key != "<<" {
				serviceIndent = indent
				if !seen[key] {
					seen[key] = true
					services = append(services, key)
				}
			}
			continue
		}

		if indent == serviceIndent {
			if key, _, ok := splitYAMLMappingLine(trimmed); ok && key != "" && key != "<<" {
				if !seen[key] {
					seen[key] = true
					services = append(services, key)
				}
			}
		} else if indent < serviceIndent {
			inServices = false
			serviceIndent = -1
		}
	}

	return projectName, services
}

// ComposeAction executes a validated Docker Compose action (up, down, down_volumes, restart, ps, build, pull, logs)
// against a compose file verified to reside strictly inside the workspace root or one of its layers.
func (c *Client) ComposeAction(ctx context.Context, ws config.Workspace, filePath, action string) (ActionResult, error) {
	normAction := strings.ToLower(strings.TrimSpace(action))
	switch normAction {
	case "up", "down", "down_volumes", "restart", "ps", "build", "pull", "logs":
	default:
		msg := fmt.Sprintf("Ungültige Compose-Aktion %q (erlaubt: up, down, down_volumes, restart, ps, build, pull, logs).", action)
		return ActionResult{
			OK:      false,
			Action:  normAction,
			Target:  filePath,
			Message: msg,
		}, errors.New(msg)
	}

	validatedPath, err := validateWorkspaceComposeFile(ws, filePath)
	if err != nil {
		return ActionResult{
			OK:      false,
			Action:  normAction,
			Target:  filePath,
			Message: err.Error(),
		}, err
	}

	args := []string{"compose", "-f", validatedPath}
	timeout := defaultComposeTimeout
	switch normAction {
	case "up":
		args = append(args, "up", "-d")
	case "down":
		args = append(args, "down")
	case "down_volumes":
		args = append(args, "down", "-v")
	case "restart":
		args = append(args, "restart")
	case "ps":
		args = append(args, "ps")
		timeout = defaultLogsTimeout
	case "build":
		args = append(args, "build")
		timeout = defaultComposeBuildTimeout
	case "pull":
		args = append(args, "pull")
		timeout = defaultComposeBuildTimeout
	case "logs":
		args = append(args, "logs", "--tail", "200", "--no-color")
		timeout = defaultLogsTimeout
	}

	runCtx, cancel := withTimeout(ctx, timeout)
	defer cancel()

	out, err := c.run(runCtx, filepath.Dir(validatedPath), "docker", args...)
	trimmedOut := strings.TrimSpace(out)
	if err != nil {
		return ActionResult{
			OK:      false,
			Action:  normAction,
			Target:  validatedPath,
			Output:  trimmedOut,
			Message: fmt.Sprintf("Compose-Aktion %q fehlgeschlagen.", normAction),
		}, err
	}

	var msg string
	switch normAction {
	case "up":
		msg = "Compose-Stack wurde gestartet."
	case "down":
		msg = "Compose-Stack wurde gestoppt und entfernt."
	case "down_volumes":
		msg = "Compose-Stack inkl. Volumes wurde gestoppt und entfernt."
	case "restart":
		msg = "Compose-Stack wurde neu gestartet."
	case "ps":
		msg = "Compose-Stack-Status abgerufen."
	case "build":
		msg = "Compose-Images wurden gebaut."
	case "pull":
		msg = "Compose-Images wurden aktualisiert."
	case "logs":
		msg = "Compose-Stack-Logs abgerufen."
	}

	return ActionResult{
		OK:      true,
		Action:  normAction,
		Target:  validatedPath,
		Output:  trimmedOut,
		Message: msg,
	}, nil
}

func validateWorkspaceComposeFile(ws config.Workspace, rawFilePath string) (string, error) {
	rawFilePath = strings.TrimSpace(rawFilePath)
	if rawFilePath == "" {
		return "", errors.New("Compose-Dateipfad darf nicht leer sein.")
	}

	roots := collectWorkspaceRoots(ws)
	if len(roots) == 0 {
		return "", errors.New("Kein gültiger Workspace-Pfad konfiguriert.")
	}

	wsRoot := ""
	if strings.TrimSpace(ws.Path) != "" {
		if abs, err := filepath.Abs(ws.Path); err == nil {
			wsRoot = filepath.Clean(abs)
		}
	}

	target := rawFilePath
	if !filepath.IsAbs(target) {
		if wsRoot == "" {
			return "", errors.New("Relativer Compose-Pfad ohne Workspace-Root nicht erlaubt.")
		}
		target = filepath.Join(wsRoot, target)
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", fmt.Errorf("Ungültiger Compose-Dateipfad: %w", err)
	}
	absTarget = filepath.Clean(absTarget)

	if config.IsProtectedPath(absTarget) {
		return "", config.ErrProtectedPath
	}

	if !isComposeFilename(filepath.Base(absTarget)) {
		return "", fmt.Errorf("Datei %q ist keine gültige Docker-Compose-Datei.", filepath.Base(absTarget))
	}

	// Lexical containment check before touching the filesystem.
	if !isWithinAnyRoot(absTarget, roots) {
		return "", errors.New("Compose-Dateipfad liegt außerhalb des erlaubten Workspace-Bereichs.")
	}

	info, err := os.Stat(absTarget)
	if err != nil {
		return "", fmt.Errorf("Compose-Datei nicht gefunden: %w", err)
	}
	if info.IsDir() {
		return "", errors.New("Compose-Pfad verweist auf ein Verzeichnis.")
	}

	// Symlink-resolved containment check to prevent symlink escape attacks.
	realTarget, err := filepath.EvalSymlinks(absTarget)
	if err != nil {
		return "", fmt.Errorf("Compose-Dateipfad konnte nicht aufgelöst werden: %w", err)
	}
	if config.IsProtectedPath(realTarget) {
		return "", config.ErrProtectedPath
	}

	realRoots := make([]string, 0, len(roots))
	for _, r := range roots {
		if rr, err := filepath.EvalSymlinks(r); err == nil {
			realRoots = append(realRoots, filepath.Clean(rr))
		} else {
			realRoots = append(realRoots, r)
		}
	}
	if !isWithinAnyRoot(realTarget, realRoots) {
		return "", errors.New("Aufgelöster Compose-Dateipfad liegt außerhalb des erlaubten Workspace-Bereichs.")
	}

	return filepath.Clean(realTarget), nil
}

func collectWorkspaceRoots(ws config.Workspace) []string {
	var roots []string
	seen := make(map[string]bool)
	addRoot := func(p string) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		roots = append(roots, p)
	}

	wsRoot := ""
	if strings.TrimSpace(ws.Path) != "" {
		if abs, err := filepath.Abs(ws.Path); err == nil {
			wsRoot = filepath.Clean(abs)
			addRoot(wsRoot)
		}
	}
	for _, layer := range ws.Layers {
		if lp := resolveLayerPath(wsRoot, layer.Path); lp != "" {
			addRoot(lp)
		}
	}
	return roots
}

func isWithinAnyRoot(target string, roots []string) bool {
	for _, root := range roots {
		if isStrictlyWithinDir(target, root) {
			return true
		}
	}
	return false
}

func isStrictlyWithinDir(target, root string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	return true
}
