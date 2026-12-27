package cli

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/doctor"
)

const defaultDaemonPort = 3333

// Run dispatches Zenit Ops CLI subcommands (status, version, doctor, quickstart, daemon, watch, completion, graph, graph-impact, graph-health, graph-pack, graph-guard, graph-export, graph-history, graph-query, graph-contracts, graph-api, graph-federated, graph-plan, graph-similar, graph-diff, graph-bench, graph-brief, optimize, init-ai, migrate-agent, agents, quality, review, search, handoff, env-check, worktree, forge, git, api-routes, audit, self-status, self-verify, self-promote, self-improve, mcp, mcp-config, mcp-probe, help / --help-cli).
// If args is empty, starts with an unrecognized flag (-...), or uses an unknown subcommand,
// Run returns (false, 0) so cmd/zenit-ops/main.go can fall through to standard flag parsing.
func Run(args []string, stdout, stderr io.Writer, version, dataDir string) (handled bool, exitCode int) {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if len(args) == 0 {
		return false, 0
	}

	subcmd := strings.TrimSpace(args[0])
	if subcmd == "" {
		return false, 0
	}

	switch subcmd {
	case "status":
		return true, runStatus(args[1:], stdout, stderr, version, dataDir)
	case "version":
		return true, runVersion(args[1:], stdout, stderr, version)
	case "completion":
		return true, runCompletion(args[1:], stdout, stderr)
	case "quickstart":
		return true, runQuickstart(args[1:], stdout, stderr, dataDir)
	case "daemon":
		return runDaemonSubcommand(args[1:], stdout, stderr, dataDir)
	case "watch":
		return true, runWatch(args[1:], stdout, stderr, dataDir)
	case "doctor":
		return true, runDoctor(args[1:], stdout, stderr, version, dataDir, exec.LookPath)
	case "graph":
		return true, runGraph(args[1:], stdout, stderr)
	case "graph-impact":
		return true, runGraphImpact(args[1:], stdout, stderr)
	case "graph-health":
		return true, runGraphHealth(args[1:], stdout, stderr)
	case "graph-pack":
		return true, runGraphPack(args[1:], stdout, stderr)
	case "graph-guard":
		return true, runGraphGuard(args[1:], stdout, stderr)
	case "graph-export":
		return true, runGraphExport(args[1:], stdout, stderr)
	case "graph-history":
		return true, runGraphHistory(args[1:], stdout, stderr)
	case "graph-query":
		return true, runGraphQuery(args[1:], stdout, stderr)
	case "graph-contracts":
		return true, runGraphContracts(args[1:], stdout, stderr)
	case "graph-api":
		return true, runGraphAPI(args[1:], stdout, stderr, dataDir)
	case "graph-federated":
		return true, runGraphFederated(args[1:], stdout, stderr, dataDir)
	case "graph-plan":
		return true, runGraphPlan(args[1:], stdout, stderr)
	case "graph-similar":
		return true, runGraphSimilar(args[1:], stdout, stderr)
	case "graph-diff":
		return true, runGraphDiff(args[1:], stdout, stderr)
	case "graph-bench":
		return true, runGraphBench(args[1:], stdout, stderr)
	case "graph-brief":
		return true, runGraphBrief(args[1:], stdout, stderr)
	case "optimize":
		return true, runOptimize(args[1:], stdout, stderr)
	case "init-ai":
		return true, runInitAI(args[1:], stdout, stderr, dataDir)
	case "migrate-agent":
		return true, runMigrateAgent(args[1:], stdout, stderr)
	case "agents":
		return true, runAgentsCommand(args[1:], stdout, stderr)
	case "quality":
		return true, runQualityCommand(args[1:], stdout, stderr, dataDir)
	case "review":
		return true, runReviewCommand(args[1:], stdout, stderr, dataDir)
	case "search":
		return true, runSearchCommand(args[1:], stdout, stderr, dataDir)
	case "handoff":
		return true, runHandoff(args[1:], stdout, stderr, dataDir)
	case "env-check":
		return true, runEnvCheck(args[1:], stdout, stderr, dataDir)
	case "worktree":
		return true, runWorktree(args[1:], stdout, stderr, dataDir)
	case "forge":
		return true, runForgeCommand(args[1:], stdout, stderr, dataDir)
	case "git":
		return true, runGitCommand(args[1:], stdout, stderr, dataDir)
	case "api-routes":
		return true, runAPIRoutes(args[1:], stdout, stderr, dataDir)
	case "audit":
		return true, runAudit(args[1:], stdout, stderr, dataDir)
	case "self-status":
		return true, runSelfStatus(args[1:], stdout, stderr, version, dataDir)
	case "self-verify":
		return true, runSelfVerify(args[1:], stdout, stderr, version, dataDir)
	case "self-promote":
		return true, runSelfPromote(args[1:], stdout, stderr, version, dataDir)
	case "self-improve":
		return true, runSelfImprove(args[1:], stdout, stderr, version, dataDir)
	case "mcp":
		return true, runMCP(args[1:], os.Stdin, stdout, stderr, version, dataDir)
	case "mcp-config":
		return true, runMCPConfig(args[1:], stdout, stderr)
	case "mcp-probe":
		return true, runMCPProbe(args[1:], stdout, stderr)
	case "help", "--help-cli":
		return true, runHelp(stdout, version)
	default:
		return false, 0
	}
}

func expandHomePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func resolveExistingDir(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		p = "."
	}
	p = expandHomePath(p)
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("ungültiger Pfad %q: %w", raw, err)
	}
	clean := filepath.Clean(abs)
	if config.IsProtectedPath(clean) {
		return "", config.ErrProtectedPath
	}
	info, err := os.Stat(clean)
	if err != nil {
		return "", fmt.Errorf("Verzeichnis nicht erreichbar (%s): %w", clean, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("Pfad ist kein Verzeichnis: %s", clean)
	}
	return clean, nil
}

func resolveDataDir(dataDir string) string {
	if trimmed := strings.TrimSpace(dataDir); trimmed != "" {
		return trimmed
	}
	if def, err := config.DefaultDataDir(); err == nil && strings.TrimSpace(def) != "" {
		return def
	}
	return filepath.Join(".", ".zenit-ops")
}

func resolveWorkspaceIdentity(dataDir, repoPath string) (wsID, wsName string) {
	cleanRepo := filepath.Clean(strings.TrimSpace(repoPath))

	// Best-effort match against existing Zenit Ops config without creating config.json as a side effect.
	cfgPath := filepath.Join(dataDir, "config.json")
	if _, err := os.Stat(cfgPath); err == nil {
		if cfgStore, err := config.NewStore(dataDir); err == nil {
			for _, ws := range cfgStore.ListWorkspaces() {
				if filepath.Clean(ws.Path) == cleanRepo {
					return ws.ID, ws.Name
				}
				for _, layer := range ws.Layers {
					lp := strings.TrimSpace(layer.Path)
					if lp == "" {
						continue
					}
					if !filepath.IsAbs(lp) {
						lp = filepath.Join(ws.Path, lp)
					}
					if filepath.Clean(lp) == cleanRepo {
						return ws.ID, ws.Name
					}
				}
			}
		}
	}

	base := filepath.Base(cleanRepo)
	if cleanRepo == "" || cleanRepo == "." || base == "" || base == "." || base == ".." || base == string(filepath.Separator) {
		base = "workspace"
	}
	return "local-" + sanitizeWorkspaceSlug(base), base
}

func sanitizeWorkspaceSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), "-_.")
	if slug == "" || slug == "." || slug == ".." {
		return "workspace"
	}
	return slug
}

func displayVersion(version string) string {
	v := strings.TrimSpace(version)
	if v == "" {
		return "dev"
	}
	return v
}

// --- DX Subcommands: version, status, daemon, completion, quickstart, watch ---

const (
	ansiReset  = "\x1b[0m"
	ansiBold   = "\x1b[1m"
	ansiGreen  = "\x1b[32m"
	ansiYellow = "\x1b[33m"
	ansiRed    = "\x1b[31m"
	ansiCyan   = "\x1b[36m"
	ansiDim    = "\x1b[2m"
)

func supportsColor(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func colorize(enabled bool, code, text string) string {
	if !enabled {
		return text
	}
	return code + text + ansiReset
}

func formatDoctorBadge(useColor bool, status string) string {
	switch status {
	case doctor.StatusPass:
		return colorize(useColor, ansiGreen, "[OK]      ")
	case doctor.StatusWarn:
		return colorize(useColor, ansiYellow, "[WARN]    ")
	case doctor.StatusFail:
		return colorize(useColor, ansiRed, "[FEHLT]   ")
	default:
		return "[INFO]    "
	}
}
