package envarch

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
)

// --- Layer & Command Helpers ---

func antigravityModelForRole(role string) (model, effort, retryModel string) {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "backend", "ui-lib", "architect", "api", "infra", "qa-browser", "qa", "e2e":
		return pipeline.ModelAntigravityNeon, "high", pipeline.ModelAntigravityNeonXHigh
	default:
		return pipeline.ModelAntigravityHydrogen, "high", pipeline.ModelAntigravityNeon
	}
}

func inferLayerRole(lp LayerProfile) string {
	r := strings.ToLower(strings.TrimSpace(lp.Role))
	if r != "" {
		return r
	}
	joined := strings.ToLower(strings.Join(append(append([]string{lp.LayerID, lp.LayerName, lp.PrimaryStack}, lp.Frameworks...), lp.Languages...), " "))
	switch {
	case strings.Contains(joined, "ui-lib") || strings.Contains(joined, "design-system"):
		return "ui-lib"
	case strings.Contains(joined, "qa") || strings.Contains(joined, "e2e") || strings.Contains(joined, "playwright"):
		return "qa-browser"
	case strings.Contains(joined, "daemon") || strings.Contains(joined, "worker"):
		return "daemon"
	case strings.Contains(joined, "angular") || strings.Contains(joined, "react") || strings.Contains(joined, "next") || strings.Contains(joined, "vue") || strings.Contains(joined, "svelte") || strings.Contains(joined, "frontend"):
		return "frontend"
	case strings.Contains(joined, "infra") || strings.Contains(joined, "terraform") || strings.Contains(joined, "helm") || strings.Contains(joined, "k8s"):
		return "infra"
	default:
		return "backend"
	}
}

func buildLayerRolePrompt(role, stack string, frameworks []string, testCmd, devURL string) string {
	if stack == "" && len(frameworks) > 0 {
		stack = strings.Join(uniqueStrings(frameworks), ", ")
	}
	if stack == "" {
		stack = role
	}
	var parts []string
	switch role {
	case "backend", "api":
		parts = append(parts, fmt.Sprintf("Own backend architecture, APIs, and data contracts (%s). Update .agent/CONTRACTS.md before breaking changes.", stack))
	case "ui-lib":
		parts = append(parts, fmt.Sprintf("Own shared UI primitives and design tokens (%s). Keep exports backward-compatible.", stack))
	case "frontend":
		parts = append(parts, fmt.Sprintf("Implement frontend views and state (%s) strictly following .agent/CONTRACTS.md.", stack))
		if devURL != "" {
			parts = append(parts, fmt.Sprintf("Target dev server: %s.", devURL))
		}
	case "qa-browser", "qa", "e2e":
		return buildQABrowserRolePrompt(devURL)
	default:
		parts = append(parts, fmt.Sprintf("Implement and maintain the %s layer (%s) in sync with .agent/CONTRACTS.md.", role, stack))
	}
	if strings.TrimSpace(testCmd) != "" {
		parts = append(parts, fmt.Sprintf("Verify with `%s` before handoff.", strings.TrimSpace(testCmd)))
	}
	return strings.Join(parts, " ")
}

func buildQABrowserRolePrompt(devURL string) string {
	return fmt.Sprintf(
		"Verify rendered UI and interactive user flows at %s using zenit_browser_navigate, zenit_browser_dom, zenit_browser_click, zenit_browser_type, zenit_browser_console, and zenit_browser_test. Fail on any console error or broken contract.",
		devURL,
	)
}

func collectWorkspaceCommands(profile ProjectProfile, sig stackSignals) (buildCmds, testCmds []string) {
	for _, l := range profile.Layers {
		if c := strings.TrimSpace(l.BuildCommand); c != "" {
			buildCmds = append(buildCmds, c)
		}
		if c := strings.TrimSpace(l.TestCommand); c != "" {
			testCmds = append(testCmds, c)
		}
	}

	if len(buildCmds) == 0 {
		if sig.hasAngular {
			buildCmds = append(buildCmds, "npm run build")
		} else if sig.hasReact || sig.hasVue || sig.hasSvelte || sig.hasNodeBackend {
			buildCmds = append(buildCmds, "npm run build")
		}
		if sig.hasGo {
			buildCmds = append(buildCmds, "go build ./...")
		}
		if sig.hasRust {
			buildCmds = append(buildCmds, "cargo build")
		}
		if sig.hasPHP {
			buildCmds = append(buildCmds, "composer validate --strict")
		}
		if sig.hasJava {
			buildCmds = append(buildCmds, "./mvnw -B compile || ./gradlew classes")
		}
		if sig.hasCSharp {
			buildCmds = append(buildCmds, "dotnet build")
		}
	}

	if len(testCmds) == 0 {
		if sig.hasGo {
			testCmds = append(testCmds, "go test -race ./...", "go vet ./...")
		}
		if sig.hasAngular || sig.hasReact || sig.hasVue || sig.hasSvelte || sig.hasNodeBackend {
			testCmds = append(testCmds, "npm test")
		}
		if sig.hasPython {
			testCmds = append(testCmds, "pytest")
		}
		if sig.hasRust {
			testCmds = append(testCmds, "cargo test", "cargo clippy --all-targets -- -D warnings")
		}
		if sig.hasPHP {
			testCmds = append(testCmds, "vendor/bin/phpunit")
		}
		if sig.hasJava {
			testCmds = append(testCmds, "./mvnw -B test || ./gradlew test")
		}
		if sig.hasCSharp {
			testCmds = append(testCmds, "dotnet test")
		}
	}

	buildCmds = uniqueStrings(buildCmds)
	testCmds = uniqueStrings(testCmds)
	if len(buildCmds) == 0 {
		buildCmds = []string{"(configure project build command)"}
	}
	if len(testCmds) == 0 {
		testCmds = []string{"(configure project test command)"}
	}
	return buildCmds, testCmds
}

func defaultFrontendTestCmd(sig stackSignals) string {
	if sig.hasAngular {
		return "npm run build && npm test"
	}
	return "npm test"
}

func defaultBackendTestCmd(sig stackSignals) string {
	switch {
	case sig.hasGo:
		return "go test -race ./..."
	case sig.hasRust:
		return "cargo test"
	case sig.hasPython:
		return "pytest"
	case sig.hasPHP:
		return "vendor/bin/phpunit"
	case sig.hasJava:
		return "./mvnw -B test || ./gradlew test"
	case sig.hasCSharp:
		return "dotnet test"
	case sig.hasNodeBackend:
		return "npm test"
	default:
		return "npm test"
	}
}

func resolveDevServerURL(profile ProjectProfile, sig stackSignals) string {
	if u := strings.TrimSpace(profile.DevServerURL); u != "" {
		return u
	}
	for _, l := range profile.Layers {
		if u := strings.TrimSpace(l.DevServerURL); u != "" {
			return u
		}
	}
	switch {
	case sig.hasAngular:
		return "http://localhost:4200"
	case sig.hasNextJS:
		return "http://localhost:3000"
	case sig.hasReact || sig.hasVue || sig.hasSvelte:
		return "http://localhost:5173"
	default:
		return "http://localhost:3000"
	}
}

func workspaceDisplayName(profile ProjectProfile) string {
	if n := strings.TrimSpace(profile.WorkspaceName); n != "" {
		return n
	}
	if r := strings.TrimSpace(profile.RootPath); r != "" {
		base := filepath.Base(filepath.Clean(r))
		if base != "" && base != "." && base != string(filepath.Separator) {
			return base
		}
	}
	return "Workspace"
}

func projectTypeDisplay(profile ProjectProfile, sig stackSignals) string {
	if pt := strings.TrimSpace(profile.ProjectType); pt != "" {
		return pt
	}
	var parts []string
	if sig.hasAngular {
		parts = append(parts, "Angular")
	}
	if sig.hasNextJS {
		parts = append(parts, "Next.js")
	} else if sig.hasReact {
		parts = append(parts, "React")
	}
	if sig.hasVue {
		parts = append(parts, "Vue")
	}
	if sig.hasSvelte {
		parts = append(parts, "Svelte")
	}
	if sig.hasGo {
		parts = append(parts, "Go")
	}
	if sig.hasNodeBackend {
		parts = append(parts, "Node/TypeScript")
	}
	if sig.hasPython {
		parts = append(parts, "Python")
	}
	if sig.hasRust {
		parts = append(parts, "Rust")
	}
	if sig.hasPHP {
		parts = append(parts, "PHP")
	}
	if sig.hasJava {
		parts = append(parts, "Java")
	}
	if sig.hasCSharp {
		parts = append(parts, "C#/.NET")
	}
	if len(parts) == 0 {
		return "Polyglot Workspace"
	}
	return strings.Join(parts, " + ")
}

func describeFrontendStack(profile ProjectProfile, sig stackSignals) string {
	var parts []string
	if sig.hasAngular {
		parts = append(parts, "Angular")
	}
	if sig.hasNextJS {
		parts = append(parts, "Next.js")
	} else if sig.hasReact {
		parts = append(parts, "React")
	}
	if sig.hasVue {
		parts = append(parts, "Vue")
	}
	if sig.hasSvelte {
		parts = append(parts, "Svelte")
	}
	if len(parts) == 0 && len(profile.Frameworks) > 0 {
		return strings.Join(uniqueStrings(profile.Frameworks), ", ")
	}
	if len(parts) == 0 {
		return "Web Frontend"
	}
	return strings.Join(parts, " / ")
}

func describeBackendStack(profile ProjectProfile, sig stackSignals) string {
	var parts []string
	if sig.hasGo {
		parts = append(parts, "Go")
	}
	if sig.hasNodeBackend {
		parts = append(parts, "Node/TypeScript")
	}
	if sig.hasPython {
		parts = append(parts, "Python")
	}
	if sig.hasRust {
		parts = append(parts, "Rust")
	}
	if sig.hasPHP {
		parts = append(parts, "PHP")
	}
	if sig.hasJava {
		parts = append(parts, "Java")
	}
	if sig.hasCSharp {
		parts = append(parts, "C#/.NET")
	}
	if len(sig.databases) > 0 {
		parts = append(parts, strings.Join(sig.databases, "/"))
	}
	if len(parts) == 0 && len(profile.Languages) > 0 {
		return strings.Join(uniqueStrings(profile.Languages), ", ")
	}
	if len(parts) == 0 {
		return "Backend API"
	}
	return strings.Join(parts, " + ")
}

func sanitizeLayerID(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return ""
	}
	var sb strings.Builder
	prevDash := false
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			sb.WriteRune(r)
			prevDash = false
		} else if !prevDash && sb.Len() > 0 {
			sb.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(sb.String(), "-")
}

func humanizeRoleName(role, fallback string) string {
	switch role {
	case "backend":
		return "Backend"
	case "frontend":
		return "Frontend"
	case "ui-lib":
		return "UI Library"
	case "daemon":
		return "Daemon"
	case "worker":
		return "Worker"
	case "infra":
		return "Infrastructure"
	case "qa-browser":
		return "Browser QA & E2E"
	default:
		return fallback
	}
}

func fallbackDash(s string) string {
	if t := strings.TrimSpace(s); t != "" {
		return t
	}
	return "—"
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
	}
	return out
}

func containsFold(list []string, target string) bool {
	for _, item := range list {
		if strings.EqualFold(strings.TrimSpace(item), target) {
			return true
		}
	}
	return false
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	return fsutil.WriteFileAtomicWithDirNoSync(path, data, 0o755, perm)
}
