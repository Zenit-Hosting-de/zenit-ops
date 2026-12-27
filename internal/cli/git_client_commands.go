package cli

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

const (
	cliGitLocalTimeout   = 20 * time.Second
	cliGitNetworkTimeout = 180 * time.Second
	cliGitDefaultLogLim  = 20
)

func runGitCommand(args []string, stdout, stderr io.Writer, dataDir string) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if len(args) == 0 {
		printGitClientUsage(stdout)
		return 0
	}

	first := strings.TrimSpace(args[0])
	switch first {
	case "", "help", "--help", "-h":
		printGitClientUsage(stdout)
		return 0
	case "clone":
		return runGitClone(args[1:], stdout, stderr, dataDir)
	case "init":
		return runGitInit(args[1:], stdout, stderr)
	case "status", "st":
		return runGitStatus(args[1:], stdout, stderr)
	case "stage", "add":
		return runGitStage(args[1:], stdout, stderr)
	case "unstage":
		return runGitUnstage(args[1:], stdout, stderr)
	case "commit":
		return runGitCommit(args[1:], stdout, stderr)
	case "log":
		return runGitLog(args[1:], stdout, stderr)
	case "show":
		return runGitShow(args[1:], stdout, stderr)
	case "branches", "branch":
		return runGitBranches(args[1:], stdout, stderr)
	case "merge":
		return runGitMerge(args[1:], stdout, stderr)
	case "rebase":
		return runGitRebase(args[1:], stdout, stderr)
	case "cherry-pick":
		return runGitCherryPick(args[1:], stdout, stderr)
	case "revert":
		return runGitRevert(args[1:], stdout, stderr)
	case "stash":
		return runGitStash(args[1:], stdout, stderr)
	case "remotes", "remote":
		return runGitRemotes(args[1:], stdout, stderr)
	default:
		if strings.HasPrefix(first, "-") {
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für git: %s\n", first)
			return 2
		}
		fmt.Fprintf(stderr, "Fehler: unbekannter git-Unterbefehl %q (verfügbar: clone, init, status, stage, unstage, commit, log, show, branches, merge, rebase, cherry-pick, revert, stash, remotes, help).\n", first)
		return 2
	}
}

func printGitClientUsage(w io.Writer) {
	fmt.Fprintln(w, "Zenit Ops Git-Client CLI (Lokaler Git-Workflow, History, Branches, Stash & Clone)")
	fmt.Fprintln(w, "==================================================================================")
	fmt.Fprintln(w, "Verwendung:")
	fmt.Fprintln(w, "  zenit-ops git clone <url> [zielordner] [--folder <name>] [--branch <name>] [--depth <n>] [--recursive] [--instance <id>] [--https-token] [--json]")
	fmt.Fprintln(w, "      Repository klonen (optional mit Branch, Shallow-Depth, Submodulen und Forge-Auth)")
	fmt.Fprintln(w, "  zenit-ops git init <elternordner> <ordnername> [--branch main] [--readme] [--gitignore node|go|python|generic] [--commit] [--remote <url>] [--json]")
	fmt.Fprintln(w, "      Neues lokales Git-Repository mit optionalem README, .gitignore, Initial-Commit & Remote anlegen")
	fmt.Fprintln(w, "  zenit-ops git status [pfad] [--json]")
	fmt.Fprintln(w, "      Arbeitsbaum-Status (Staged, Unstaged, Untracked, Konflikte, Branch & Ahead/Behind) anzeigen")
	fmt.Fprintln(w, "  zenit-ops git stage [pfad] [--all | <datei>...] [--json]")
	fmt.Fprintln(w, "      Einzelne Dateien oder alle Änderungen (--all) für den nächsten Commit vormerken")
	fmt.Fprintln(w, "  zenit-ops git unstage [pfad] [--all | <datei>...] [--json]")
	fmt.Fprintln(w, "      Vorgemerkte Dateien (oder alle mit --all) wieder aus dem Index entfernen")
	fmt.Fprintln(w, "  zenit-ops git commit [pfad] -m <nachricht> [--body <text>] [--amend] [--all] [--json]")
	fmt.Fprintln(w, "      Commit erstellen oder letzten Commit mit --amend anpassen (optional mit --all)")
	fmt.Fprintln(w, "  zenit-ops git log [pfad] [--limit 20] [--query <text>] [--branch <name>] [--author <name>] [--json]")
	fmt.Fprintln(w, "      Commit-Historie durchsuchen und kompakt anzeigen")
	fmt.Fprintln(w, "  zenit-ops git show <sha> [pfad] [--json]")
	fmt.Fprintln(w, "      Commit-Metadaten, geänderte Dateien und Unified-Diff für einen Commit anzeigen")
	fmt.Fprintln(w, "  zenit-ops git branches [pfad] [--json]")
	fmt.Fprintln(w, "      Alle lokalen und Remote-Tracking-Branches inkl. Upstream-Status auflisten")
	fmt.Fprintln(w, "  zenit-ops git merge <branch> [pfad] [--no-ff] [--squash] [--json]")
	fmt.Fprintln(w, "      Einen Branch in den aktuellen Branch zusammenführen")
	fmt.Fprintln(w, "  zenit-ops git rebase <branch> [pfad] [--json]")
	fmt.Fprintln(w, "      Aktuellen Branch auf einen Ziel-Branch rebasen")
	fmt.Fprintln(w, "  zenit-ops git cherry-pick <sha> [pfad] [--json]")
	fmt.Fprintln(w, "      Einzelnen Commit gezielt auf den aktuellen Branch übernehmen")
	fmt.Fprintln(w, "  zenit-ops git revert <sha> [pfad] [--json]")
	fmt.Fprintln(w, "      Einen bestehenden Commit sauber per Revert-Commit rückgängig machen")
	fmt.Fprintln(w, "  zenit-ops git stash [list|save [nachricht]|apply [ref]|pop [ref]|drop [ref]] [pfad] [--untracked] [--json]")
	fmt.Fprintln(w, "      Arbeitsbaum-Änderungen zwischenspeichern, auflisten, anwenden oder entfernen")
	fmt.Fprintln(w, "  zenit-ops git remotes [pfad] [--json]")
	fmt.Fprintln(w, "      Konfigurierte Git-Remotes (Fetch-/Push-URLs) anzeigen")
	fmt.Fprintln(w, "  zenit-ops git help")
	fmt.Fprintln(w, "      Diese Hilfe anzeigen")
}

func handleGitActionResult(operation, absPath string, res gitops.ActionResult, err error, asJSON bool, stdout, stderr io.Writer) int {
	res.Output = sanitizeGitClientText(res.Output)
	if err != nil {
		cleanErr := sanitizeGitClientText(err.Error())
		if asJSON && (res.Action != "" || res.Output != "") {
			res.Success = false
			if strings.TrimSpace(res.Action) == "" {
				res.Action = operation
			}
			if strings.TrimSpace(res.Output) == "" {
				res.Output = cleanErr
			}
			_ = writeCLIJSON(stdout, res)
			return 1
		}
		fmt.Fprintf(stderr, "Fehler bei git %s: %s\n", operation, cleanErr)
		return 1
	}

	if asJSON {
		if code := writeCLIJSON(stdout, res); code != 0 {
			return code
		}
		if !res.Success {
			return 1
		}
		return 0
	}

	printGitActionResult(stdout, operation, absPath, res)
	if !res.Success {
		return 1
	}
	return 0
}

func printGitActionResult(stdout io.Writer, operation, absPath string, res gitops.ActionResult) {
	op := strings.TrimSpace(res.Action)
	if op == "" {
		op = operation
	}
	statusLabel := "OK"
	if !res.Success {
		statusLabel = "FEHLGESCHLAGEN"
	}
	fmt.Fprintf(stdout, "Zenit Ops Git %s: %s\n", strings.ToUpper(op), absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Status:       %s\n", statusLabel)
	writeGitClientIndentedOutput(stdout, res.Output)
}

func parseGitClientBoolFlag(arg, prefix string, stderr io.Writer) (bool, bool) {
	v, err := strconv.ParseBool(strings.TrimPrefix(arg, prefix))
	if err != nil {
		flagName := strings.TrimSuffix(prefix, "=")
		fmt.Fprintf(stderr, "Fehler: ungültiger Wert für %s: %s\n", flagName, arg)
		return false, false
	}
	return v, true
}

func gitClientShortSHA(sha string) string {
	s := strings.TrimSpace(sha)
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

func formatGitChangePath(oldPath, newPath string) string {
	if strings.TrimSpace(oldPath) != "" && oldPath != newPath {
		return oldPath + " -> " + newPath
	}
	return newPath
}

func writeGitClientIndentedOutput(stdout io.Writer, output string) {
	trimmed := strings.TrimSpace(sanitizeGitClientText(output))
	if trimmed == "" {
		return
	}
	fmt.Fprintln(stdout, "  Ausgabe:")
	for _, line := range strings.Split(trimmed, "\n") {
		fmt.Fprintf(stdout, "    %s\n", line)
	}
}

func resolveGitTargetDir(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		p = "."
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				p = home
			} else {
				p = filepath.Join(home, p[2:])
			}
		}
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("ungültiger Pfad %q: %w", raw, err)
	}
	clean := filepath.Clean(abs)
	if config.IsProtectedPath(clean) {
		return "", config.ErrProtectedPath
	}
	if info, statErr := os.Stat(clean); statErr == nil && !info.IsDir() {
		return "", fmt.Errorf("Pfad ist kein Verzeichnis: %s", clean)
	}
	return clean, nil
}

func isExistingDirectory(raw string) bool {
	p := strings.TrimSpace(raw)
	if p == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func isGitClientRepoRoot(raw string) bool {
	p := strings.TrimSpace(raw)
	if p == "" {
		return false
	}
	info, err := os.Stat(p)
	if err != nil || !info.IsDir() {
		return false
	}
	_, err = os.Stat(filepath.Join(p, ".git"))
	return err == nil
}

// sanitizeGitClientURL removes any embedded HTTP/HTTPS/SSH userinfo credentials
// from a Git URL so tokens or passwords are never echoed to stdout/stderr.
func sanitizeGitClientURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "ssh://") {
		return trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.User == nil {
		return trimmed
	}
	if _, hasPass := u.User.Password(); hasPass || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		u.User = url.User("***")
		return u.String()
	}
	return trimmed
}

// sanitizeGitClientText redacts embedded credentials inside http:// or https:// URLs
// within arbitrary command output or error strings.
func sanitizeGitClientText(text string) string {
	if text == "" {
		return ""
	}
	if !strings.Contains(text, "://") || !strings.Contains(text, "@") {
		return text
	}
	var out strings.Builder
	i := 0
	for i < len(text) {
		idx := -1
		for _, scheme := range []string{"https://", "http://"} {
			if pos := strings.Index(strings.ToLower(text[i:]), scheme); pos >= 0 {
				if idx == -1 || pos < idx {
					idx = pos
				}
			}
		}
		if idx == -1 {
			out.WriteString(text[i:])
			break
		}
		out.WriteString(text[i : i+idx])
		start := i + idx
		end := start
		for end < len(text) && !strings.ContainsRune(" \t\r\n'\"<>)", rune(text[end])) {
			end++
		}
		out.WriteString(sanitizeGitClientURL(text[start:end]))
		i = end
	}
	return out.String()
}
