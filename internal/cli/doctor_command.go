package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/doctor"
)

func runDoctor(args []string, stdout, stderr io.Writer, version, dataDir string, lookPath func(string) (string, error)) int {
	port := 0
	asJSON := false
	strict := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--port" || arg == "-port":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --port benötigt eine Portnummer.")
				return 2
			}
			i++
			p, err := strconv.Atoi(args[i])
			if err != nil || p <= 0 || p > 65535 {
				fmt.Fprintf(stderr, "Fehler: ungültiger Port %q.\n", args[i])
				return 2
			}
			port = p
		case strings.HasPrefix(arg, "--port="):
			raw := strings.TrimPrefix(arg, "--port=")
			p, err := strconv.Atoi(raw)
			if err != nil || p <= 0 || p > 65535 {
				fmt.Fprintf(stderr, "Fehler: ungültiger Port %q.\n", raw)
				return 2
			}
			port = p
		case arg == "--json":
			asJSON = true
		case arg == "--strict":
			strict = true
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops doctor [--json] [--port <port>] [--strict]")
			return 0
		default:
			fmt.Fprintf(stderr, "Fehler: unbekanntes Argument für doctor: %s\n", arg)
			return 2
		}
	}

	if lookPath == nil {
		lookPath = exec.LookPath
	}
	resolvedDataDir := resolveDataDir(dataDir)
	ver := displayVersion(version)

	var store *config.Store
	if _, err := os.Stat(filepath.Join(resolvedDataDir, "config.json")); err == nil {
		if s, err := config.NewStore(resolvedDataDir); err == nil {
			store = s
		}
	}

	effectivePort := port
	if effectivePort <= 0 {
		effectivePort = DiscoverDaemonPort(resolvedDataDir)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	report := doctor.RunWithOptions(ctx, doctor.Options{
		DataDir:  resolvedDataDir,
		Store:    store,
		Port:     effectivePort,
		LookPath: lookPath,
	})

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintf(stderr, "Fehler beim Schreiben der JSON-Ausgabe: %v\n", err)
			return 1
		}
		if strict && !report.OK {
			return 1
		}
		return 0
	}

	useColor := supportsColor(stdout)
	fmt.Fprintf(stdout, "%s\n", colorize(useColor, ansiBold, fmt.Sprintf("Zenit Ops Doctor (v%s)", ver)))
	fmt.Fprintln(stdout, "================================================================")

	printCategory := func(title, cat string) {
		var items []doctor.Check
		for _, c := range report.Checks {
			if c.Category == cat {
				items = append(items, c)
			}
		}
		if len(items) == 0 {
			return
		}
		fmt.Fprintf(stdout, "\n%s:\n", colorize(useColor, ansiBold, title))
		for _, c := range items {
			badge := formatDoctorBadge(useColor, c.Status)
			label := doctorBinaryLabel(c)
			detail := c.Detail
			if c.Version != "" {
				detail = fmt.Sprintf("%s (%s)", detail, c.Version)
			}
			fmt.Fprintf(stdout, "  %s %-10s %-20s %s\n", badge, label, c.Name, detail)
		}
	}

	printCategory("AI-Agent CLIs", doctor.CategoryAICLI)
	printCategory("Toolchain", doctor.CategoryToolchain)
	printCategory("Forge CLI", doctor.CategoryForge)

	// Optional DevOps extras checked fast via lookPath
	fmt.Fprintf(stdout, "\n%s:\n", colorize(useColor, ansiBold, "Optionale DevOps-Tools"))
	for _, extra := range []struct {
		bin   string
		label string
		note  string
	}{
		{"kubectl", "Kubernetes CLI", "nicht installiert (optional für Kubernetes-Cluster)"},
		{"graphify", "Graphify CLI", "nicht installiert (optional — native Go Graph-Engine aktiv)"},
	} {
		if p, err := lookPath(extra.bin); err == nil && strings.TrimSpace(p) != "" {
			fmt.Fprintf(stdout, "  %s %-10s %-20s %s\n", formatDoctorBadge(useColor, doctor.StatusPass), extra.bin, extra.label, p)
		} else {
			fmt.Fprintf(stdout, "  %s %-10s %-20s %s\n", colorize(useColor, ansiCyan, "[OPTIONAL]"), extra.bin, extra.label, extra.note)
		}
	}

	st := daemon.GetStatus(resolvedDataDir, effectivePort)
	dataDirState := "vorhanden"
	if info, err := os.Stat(resolvedDataDir); err != nil || !info.IsDir() {
		dataDirState = "noch nicht angelegt (wird beim Start erstellt)"
	}

	fmt.Fprintf(stdout, "\n%s:\n", colorize(useColor, ansiBold, "System & Daemon-Status"))
	fmt.Fprintf(stdout, "  DataDir:     %s (%s)\n", resolvedDataDir, dataDirState)
	if st.Running {
		fmt.Fprintf(stdout, "  Daemon:      läuft (PID %d, Port %d, URL: %s)\n", st.PID, st.Port, DiscoverDaemonURL(resolvedDataDir))
	} else {
		fmt.Fprintf(stdout, "  Daemon:      gestoppt (Start mit: zenit-ops daemon start)\n")
	}
	fmt.Fprintf(stdout, "  Log-Datei:   %s\n", st.LogPath)
	if st.AutostartEnabled {
		fmt.Fprintf(stdout, "  Autostart:   aktiv (%s)\n", st.AutostartMethod)
	} else {
		fmt.Fprintf(stdout, "  Autostart:   inaktiv (Aktivieren mit: zenit-ops --install-autostart)\n")
	}

	printCategory("Workspaces", doctor.CategoryWorkspaces)

	fmt.Fprintf(stdout, "\nZusammenfassung: %d OK · %d Warnungen · %d Fehler\n",
		report.Summary.Pass, report.Summary.Warn, report.Summary.Fail)

	// Pre-compute readiness flags across all checks before collecting actionable tips.
	gitOK := false
	ghOK := false
	aiFound := false
	for _, c := range report.Checks {
		if c.ID == "toolchain-git" && c.Status == doctor.StatusPass {
			gitOK = true
		}
		if c.ID == "forge-gh" && c.Status == doctor.StatusPass {
			ghOK = true
		}
		if c.Category == doctor.CategoryAICLI && c.ID != "ai-cli-availability" && c.Status == doctor.StatusPass {
			aiFound = true
		}
	}

	seenHint := make(map[string]bool)
	var tips []string
	for _, c := range report.Checks {
		if c.Status == doctor.StatusPass || strings.TrimSpace(c.FixHint) == "" {
			continue
		}
		// Skip individual missing AI CLI hints when at least one AI CLI is already available.
		if c.Category == doctor.CategoryAICLI && c.ID != "ai-cli-availability" && aiFound {
			continue
		}
		if !seenHint[c.FixHint] {
			seenHint[c.FixHint] = true
			tips = append(tips, c.FixHint)
		}
	}

	fmt.Fprintf(stdout, "\n%s:\n", colorize(useColor, ansiBold, "Hinweise & Empfehlungen"))
	if gitOK && ghOK && aiFound {
		fmt.Fprintln(stdout, "  Alle wichtigen AI- & DevOps-Werkzeuge sind einsatzbereit.")
	}
	for _, tip := range tips {
		fmt.Fprintf(stdout, "  - %s\n", tip)
	}

	if strict && !report.OK {
		return 1
	}
	return 0
}

func doctorBinaryLabel(c doctor.Check) string {
	switch c.ID {
	case "ai-agy":
		return "agy"
	case "ai-claude":
		return "claude"
	case "ai-codex":
		return "codex"
	case "ai-gemini":
		return "gemini"
	case "ai-cli-availability":
		return "ai-cli"
	case "toolchain-git":
		return "git"
	case "toolchain-go":
		return "go"
	case "toolchain-node":
		return "node"
	case "toolchain-npm":
		return "npm"
	case "toolchain-docker":
		return "docker"
	case "toolchain-chrome":
		return "chrome"
	case "forge-gh":
		return "gh"
	default:
		return c.Category
	}
}
