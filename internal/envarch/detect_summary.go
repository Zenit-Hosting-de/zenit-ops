package envarch

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func inferStackPresets(acc *techAccumulator) []string {
	var out []string
	if acc.has("angular") {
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
	// Handle npm alias syntax like "npm:@scope/pkg@^0.2.4"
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
