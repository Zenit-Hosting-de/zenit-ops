package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
)

const (
	cliForgeDefaultIssuesLimit = 20
	cliForgeDefaultPRsLimit    = 20
	cliForgeDefaultCILimit     = 15
	cliForgeRequestTimeout     = 25 * time.Second
	cliForgeDetectTimeout      = 10 * time.Second
)

type forgeListOutput struct {
	Instances []gitforge.InstanceConfig `json:"instances"`
	Count     int                       `json:"count"`
}

type forgeRemoveOutput struct {
	Removed bool   `json:"removed"`
	ID      string `json:"id"`
}

type forgeIssuesOutput struct {
	Repo   gitforge.DetectedForgeRepo `json:"repo"`
	State  string                     `json:"state"`
	Count  int                        `json:"count"`
	Issues []gitforge.Issue           `json:"issues"`
}

type forgePRsOutput struct {
	Repo         gitforge.DetectedForgeRepo `json:"repo"`
	State        string                     `json:"state"`
	Count        int                        `json:"count"`
	PullRequests []gitforge.PullRequest     `json:"pullRequests"`
}

type forgeCIOutput struct {
	Repo      gitforge.DetectedForgeRepo `json:"repo"`
	Count     int                        `json:"count"`
	Pipelines []gitforge.CIPipeline      `json:"pipelines"`
}

func runForgeCommand(args []string, stdout, stderr io.Writer, dataDir string) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if len(args) == 0 {
		printForgeUsage(stdout)
		return 0
	}

	first := strings.TrimSpace(args[0])
	switch first {
	case "", "help", "--help", "-h":
		printForgeUsage(stdout)
		return 0
	case "list", "ls":
		return runForgeList(args[1:], stdout, stderr, dataDir)
	case "add":
		return runForgeAdd(args[1:], stdout, stderr, dataDir)
	case "remove", "rm", "delete":
		return runForgeRemove(args[1:], stdout, stderr, dataDir)
	case "test":
		return runForgeTest(args[1:], stdout, stderr, dataDir)
	case "detect":
		return runForgeDetect(args[1:], stdout, stderr, dataDir)
	case "issues":
		return runForgeIssues(args[1:], stdout, stderr, dataDir)
	case "prs", "mrs":
		return runForgePRs(args[1:], stdout, stderr, dataDir)
	case "ci", "pipelines":
		return runForgeCI(args[1:], stdout, stderr, dataDir)
	default:
		if strings.HasPrefix(first, "-") {
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für forge: %s\n", first)
			return 2
		}
		svc, err := gitforge.NewService(resolveDataDir(dataDir))
		if err != nil {
			fmt.Fprintf(stderr, "Fehler: Git-Forge-Service konnte nicht initialisiert werden: %v\n", err)
			return 1
		}
		if handled, code := runForgeSyncSubcommand(first, args[1:], stdout, stderr, svc); handled {
			return code
		}
		fmt.Fprintf(stderr, "Fehler: unbekannter forge-Unterbefehl %q (verfügbar: list, add, remove, test, detect, issues, prs, ci, status, fetch, pull, push, tag, changelog, release).\n", first)
		return 2
	}
}

func printForgeUsage(w io.Writer) {
	fmt.Fprintln(w, "Zenit Ops Git-Forge CLI (GitHub, GitHub Enterprise, GitLab & Self-Hosted)")
	fmt.Fprintln(w, "========================================================================")
	fmt.Fprintln(w, "Verwendung:")
	fmt.Fprintln(w, "  zenit-ops forge list [--json]")
	fmt.Fprintln(w, "      Konfigurierte GitHub-/GitLab-/Custom-Instanzen auflisten (Tokens maskiert)")
	fmt.Fprintln(w, "  zenit-ops forge add --name <name> --provider github|gitlab --url <baseUrl>")
	fmt.Fprintln(w, "                      [--api-url <url>] [--token <pat> | --token-env <envVar>]")
	fmt.Fprintln(w, "                      [--namespace <ns>] [--insecure] [--default] [--json]")
	fmt.Fprintln(w, "      Neue GitHub-, GitHub-Enterprise-, GitLab- oder Self-Hosted-Instanz anlegen")
	fmt.Fprintln(w, "  zenit-ops forge remove <id>  (Aliase: rm, delete)")
	fmt.Fprintln(w, "      Konfigurierte Instanz anhand der ID entfernen")
	fmt.Fprintln(w, "  zenit-ops forge test <id> [--json]")
	fmt.Fprintln(w, "      Verbindung & Authentifizierung live gegen die Instanz prüfen")
	fmt.Fprintln(w, "  zenit-ops forge detect [pfad] [--json]")
	fmt.Fprintln(w, "      Forge-Provider, Instanz & Repository aus dem lokalen Git-Remote erkennen")
	fmt.Fprintln(w, "  zenit-ops forge issues [pfad] [--state open|closed|all] [--instance <id>] [--limit 20] [--json]")
	fmt.Fprintln(w, "      GitHub- oder GitLab-Issues für das Repository auflisten")
	fmt.Fprintln(w, "  zenit-ops forge prs [pfad] [--state open|closed|all] [--instance <id>] [--limit 20] [--json]")
	fmt.Fprintln(w, "      GitHub Pull Requests oder GitLab Merge Requests auflisten")
	fmt.Fprintln(w, "  zenit-ops forge ci [pfad] [--instance <id>] [--limit 15] [--json]")
	fmt.Fprintln(w, "      GitHub Actions Workflow-Runs oder GitLab CI Pipelines auflisten")
	fmt.Fprint(w, forgeSyncHelpText())
	fmt.Fprintln(w, "  zenit-ops forge help")
	fmt.Fprintln(w, "      Diese Hilfe anzeigen")
}

func sanitizeForgeInstanceForOutput(inst gitforge.InstanceConfig) gitforge.InstanceConfig {
	inst.Token = ""
	return inst
}

func runForgeList(args []string, stdout, stderr io.Writer, dataDir string) int {
	asJSON := false

	for _, arg := range args {
		switch {
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--json="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops forge list [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für forge list: %s\n", arg)
			return 2
		default:
			fmt.Fprintf(stderr, "Fehler: unerwartetes Positionsargument für forge list: %s\n", arg)
			return 2
		}
	}

	svc, err := gitforge.NewService(resolveDataDir(dataDir))
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Öffnen des Git-Forge-Speichers: %v\n", err)
		return 1
	}

	rawList := svc.Store().List()
	instances := make([]gitforge.InstanceConfig, 0, len(rawList))
	for _, inst := range rawList {
		instances = append(instances, sanitizeForgeInstanceForOutput(inst))
	}

	if asJSON {
		return writeCLIJSON(stdout, forgeListOutput{
			Instances: instances,
			Count:     len(instances),
		})
	}

	fmt.Fprintln(stdout, "Zenit Ops Git-Forge Instanzen")
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Gesamt: %d Instanz(en)\n", len(instances))

	if len(instances) == 0 {
		fmt.Fprintln(stdout, "\n  Keine Git-Forge-Instanzen konfiguriert.")
		fmt.Fprintln(stdout, "  Tipp: zenit-ops forge add --name \"Corp GitLab\" --provider gitlab --url https://git.firma.de --token <PAT>")
		return 0
	}

	fmt.Fprintln(stdout)
	for _, inst := range instances {
		defTag := ""
		if inst.IsDefault {
			defTag = " [STANDARD]"
		}
		insecureTag := ""
		if inst.InsecureSkipVerify {
			insecureTag = " [TLS-INSECURE]"
		}
		tokenDisplay := "(kein Token)"
		if inst.HasToken {
			if strings.TrimSpace(inst.TokenHint) != "" {
				tokenDisplay = inst.TokenHint
			} else {
				tokenDisplay = "****"
			}
		}
		fmt.Fprintf(stdout, "  [%-6s] %-22s ID: %s%s%s\n",
			strings.ToUpper(string(inst.Provider)), inst.Name, inst.ID, defTag, insecureTag)
		fmt.Fprintf(stdout, "           URL: %s  |  API: %s\n", inst.BaseURL, fallbackDash(inst.APIBaseURL))
		fmt.Fprintf(stdout, "           Token: %s  |  Benutzer: %s  |  Namespace: %s\n",
			tokenDisplay, fallbackDash(inst.Username), fallbackDash(inst.DefaultNamespace))
	}
	return 0
}

func runForgeAdd(args []string, stdout, stderr io.Writer, dataDir string) int {
	var (
		name      string
		provider  string
		baseURL   string
		apiURL    string
		token     string
		tokenEnv  string
		namespace string
		insecure  bool
		isDefault bool
		asJSON    bool
	)

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--name" || arg == "-n":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --name benötigt einen Instanznamen.")
				return 2
			}
			i++
			name = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--name="):
			name = strings.TrimSpace(strings.TrimPrefix(arg, "--name="))
		case arg == "--provider" || arg == "-p":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --provider benötigt 'github' oder 'gitlab'.")
				return 2
			}
			i++
			provider = strings.ToLower(strings.TrimSpace(args[i]))
		case strings.HasPrefix(arg, "--provider="):
			provider = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(arg, "--provider=")))
		case arg == "--url" || arg == "--base-url":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "Fehler: %s benötigt eine Basis-URL (z. B. https://gitlab.firma.de).\n", arg)
				return 2
			}
			i++
			baseURL = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--url="):
			baseURL = strings.TrimSpace(strings.TrimPrefix(arg, "--url="))
		case strings.HasPrefix(arg, "--base-url="):
			baseURL = strings.TrimSpace(strings.TrimPrefix(arg, "--base-url="))
		case arg == "--api-url" || arg == "--api-base-url":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "Fehler: %s benötigt eine API-URL.\n", arg)
				return 2
			}
			i++
			apiURL = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--api-url="):
			apiURL = strings.TrimSpace(strings.TrimPrefix(arg, "--api-url="))
		case strings.HasPrefix(arg, "--api-base-url="):
			apiURL = strings.TrimSpace(strings.TrimPrefix(arg, "--api-base-url="))
		case arg == "--token" || arg == "-t":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --token benötigt ein Personal Access Token.")
				return 2
			}
			i++
			token = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--token="):
			token = strings.TrimSpace(strings.TrimPrefix(arg, "--token="))
		case arg == "--token-env":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --token-env benötigt den Namen einer Umgebungsvariable (z. B. GITLAB_TOKEN).")
				return 2
			}
			i++
			tokenEnv = strings.TrimSpace(args[i])
			if tokenEnv == "" {
				fmt.Fprintln(stderr, "Fehler: --token-env benötigt einen nicht-leeren Variablennamen.")
				return 2
			}
		case strings.HasPrefix(arg, "--token-env="):
			tokenEnv = strings.TrimSpace(strings.TrimPrefix(arg, "--token-env="))
			if tokenEnv == "" {
				fmt.Fprintln(stderr, "Fehler: --token-env benötigt einen nicht-leeren Variablennamen.")
				return 2
			}
		case arg == "--namespace":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --namespace benötigt eine Organisation oder Gruppe.")
				return 2
			}
			i++
			namespace = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--namespace="):
			namespace = strings.TrimSpace(strings.TrimPrefix(arg, "--namespace="))
		case arg == "--insecure":
			insecure = true
		case strings.HasPrefix(arg, "--insecure="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--insecure="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --insecure: %s\n", arg)
				return 2
			}
			insecure = v
		case arg == "--default":
			isDefault = true
		case strings.HasPrefix(arg, "--default="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--default="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --default: %s\n", arg)
				return 2
			}
			isDefault = v
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--json="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops forge add --name <name> --provider github|gitlab --url <baseUrl> [--api-url <url>] [--token <pat> | --token-env <envVar>] [--namespace <ns>] [--insecure] [--default] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für forge add: %s\n", arg)
			return 2
		default:
			fmt.Fprintf(stderr, "Fehler: unerwartetes Positionsargument für forge add: %s\n", arg)
			return 2
		}
	}

	if provider != string(gitforge.ProviderGitHub) && provider != string(gitforge.ProviderGitLab) {
		fmt.Fprintln(stderr, "Fehler: --provider ist erforderlich und muss 'github' oder 'gitlab' sein.")
		return 2
	}
	if name == "" {
		fmt.Fprintln(stderr, "Fehler: --name ist erforderlich.")
		return 2
	}
	if baseURL == "" {
		fmt.Fprintln(stderr, "Fehler: --url ist erforderlich (z. B. https://github.com oder https://git.firma.de).")
		return 2
	}
	if token != "" && tokenEnv != "" {
		fmt.Fprintln(stderr, "Fehler: --token und --token-env können nicht gleichzeitig verwendet werden.")
		return 2
	}
	if tokenEnv != "" {
		envVal, ok := os.LookupEnv(tokenEnv)
		envVal = strings.TrimSpace(envVal)
		if !ok || envVal == "" {
			fmt.Fprintf(stderr, "Fehler: Umgebungsvariable %q ist nicht gesetzt oder leer.\n", tokenEnv)
			return 1
		}
		token = envVal
	}

	svc, err := gitforge.NewService(resolveDataDir(dataDir))
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Öffnen des Git-Forge-Speichers: %v\n", err)
		return 1
	}

	created, err := svc.Store().Add(gitforge.InstanceConfig{
		Name:               name,
		Provider:           gitforge.ProviderType(provider),
		BaseURL:            baseURL,
		APIBaseURL:         apiURL,
		Token:              token,
		DefaultNamespace:   namespace,
		InsecureSkipVerify: insecure,
		IsDefault:          isDefault,
	})
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Hinzufügen der Git-Forge-Instanz: %v\n", err)
		return 1
	}

	safe := sanitizeForgeInstanceForOutput(created)
	if asJSON {
		return writeCLIJSON(stdout, safe)
	}

	tokenDisplay := "(kein Token)"
	if safe.HasToken {
		if strings.TrimSpace(safe.TokenHint) != "" {
			tokenDisplay = safe.TokenHint
		} else {
			tokenDisplay = "****"
		}
	}

	fmt.Fprintf(stdout, "Git-Forge-Instanz gespeichert: %s\n", safe.Name)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  ID:          %s\n", safe.ID)
	fmt.Fprintf(stdout, "  Provider:    %s\n", safe.Provider)
	fmt.Fprintf(stdout, "  Basis-URL:   %s\n", safe.BaseURL)
	fmt.Fprintf(stdout, "  API-URL:     %s\n", fallbackDash(safe.APIBaseURL))
	fmt.Fprintf(stdout, "  Token:       %s\n", tokenDisplay)
	if safe.DefaultNamespace != "" {
		fmt.Fprintf(stdout, "  Namespace:   %s\n", safe.DefaultNamespace)
	}
	if safe.IsDefault {
		fmt.Fprintln(stdout, "  Standard:    ja")
	}
	if safe.InsecureSkipVerify {
		fmt.Fprintln(stdout, "  TLS-Verify:  deaktiviert (--insecure)")
	}
	return 0
}

func runForgeRemove(args []string, stdout, stderr io.Writer, dataDir string) int {
	id := ""
	asJSON := false

	for _, arg := range args {
		switch {
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--json="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops forge remove <id> [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für forge remove: %s\n", arg)
			return 2
		default:
			if id != "" {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge remove: %s\n", arg)
				return 2
			}
			id = strings.TrimSpace(arg)
		}
	}

	if id == "" {
		fmt.Fprintln(stderr, "Fehler: Instanz-ID ist erforderlich (Verwendung: zenit-ops forge remove <id>).")
		return 2
	}

	svc, err := gitforge.NewService(resolveDataDir(dataDir))
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Öffnen des Git-Forge-Speichers: %v\n", err)
		return 1
	}

	if err := svc.Store().Delete(id); err != nil {
		fmt.Fprintf(stderr, "Fehler beim Entfernen der Git-Forge-Instanz: %v\n", err)
		return 1
	}

	if asJSON {
		return writeCLIJSON(stdout, forgeRemoveOutput{
			Removed: true,
			ID:      id,
		})
	}

	fmt.Fprintf(stdout, "Git-Forge-Instanz entfernt: %s\n", id)
	return 0
}

func runForgeTest(args []string, stdout, stderr io.Writer, dataDir string) int {
	id := ""
	asJSON := false

	for _, arg := range args {
		switch {
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--json="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops forge test <id> [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für forge test: %s\n", arg)
			return 2
		default:
			if id != "" {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge test: %s\n", arg)
				return 2
			}
			id = strings.TrimSpace(arg)
		}
	}

	if id == "" {
		fmt.Fprintln(stderr, "Fehler: Instanz-ID ist erforderlich (Verwendung: zenit-ops forge test <id> [--json]).")
		return 2
	}

	svc, err := gitforge.NewService(resolveDataDir(dataDir))
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Öffnen des Git-Forge-Speichers: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliForgeRequestTimeout)
	defer cancel()

	res, err := svc.TestInstance(ctx, id)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Verbindungstest: %v\n", err)
		return 1
	}

	if asJSON {
		if code := writeCLIJSON(stdout, res); code != 0 {
			return code
		}
		if !res.OK {
			return 1
		}
		return 0
	}

	statusLabel := "OK"
	if !res.OK {
		statusLabel = "FEHLGESCHLAGEN"
	}

	fmt.Fprintf(stdout, "Zenit Ops Git-Forge Verbindungstest: %s\n", res.InstanceID)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Status:       %s\n", statusLabel)
	fmt.Fprintf(stdout, "  Provider:     %s\n", fallbackDash(string(res.Provider)))
	fmt.Fprintf(stdout, "  Basis-URL:    %s\n", fallbackDash(res.BaseURL))
	fmt.Fprintf(stdout, "  Auth-Quelle:  %s\n", fallbackDash(res.AuthSource))
	fmt.Fprintf(stdout, "  Latenz:       %d ms\n", res.LatencyMs)
	if strings.TrimSpace(res.Username) != "" {
		userLine := res.Username
		if strings.TrimSpace(res.DisplayName) != "" && res.DisplayName != res.Username {
			userLine = fmt.Sprintf("%s (%s)", res.Username, res.DisplayName)
		}
		fmt.Fprintf(stdout, "  Benutzer:     %s\n", userLine)
	}
	if strings.TrimSpace(res.Version) != "" {
		fmt.Fprintf(stdout, "  Version:      %s\n", res.Version)
	}
	if strings.TrimSpace(res.Error) != "" {
		fmt.Fprintf(stdout, "  Fehler:       %s\n", res.Error)
	}

	if !res.OK {
		return 1
	}
	return 0
}

func runForgeDetect(args []string, stdout, stderr io.Writer, dataDir string) int {
	repoArg := "."
	pathSet := false
	asJSON := false

	for _, arg := range args {
		switch {
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--json="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops forge detect [pfad] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für forge detect: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge detect: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	svc, err := gitforge.NewService(resolveDataDir(dataDir))
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Öffnen des Git-Forge-Speichers: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliForgeDetectTimeout)
	defer cancel()

	detected := svc.DetectRepo(ctx, absPath)

	if asJSON {
		if code := writeCLIJSON(stdout, detected); code != 0 {
			return code
		}
		if !detected.Detected {
			return 1
		}
		return 0
	}

	fmt.Fprintf(stdout, "Zenit Ops Git-Forge Erkennung: %s\n", detected.RepoPath)
	fmt.Fprintln(stdout, "================================================================")
	if detected.Detected {
		fmt.Fprintln(stdout, "  Erkannt:     ja")
		fmt.Fprintf(stdout, "  Provider:    %s\n", fallbackDash(string(detected.Provider)))
		if strings.TrimSpace(detected.InstanceName) != "" || strings.TrimSpace(detected.InstanceID) != "" {
			instInfo := fallbackDash(detected.InstanceName)
			if strings.TrimSpace(detected.InstanceID) != "" {
				instInfo = fmt.Sprintf("%s (%s)", instInfo, detected.InstanceID)
			}
			fmt.Fprintf(stdout, "  Instanz:     %s\n", instInfo)
		}
		fmt.Fprintf(stdout, "  Repository:  %s\n", fallbackDash(detected.FullPath))
		fmt.Fprintf(stdout, "  Basis-URL:   %s\n", fallbackDash(detected.BaseURL))
		fmt.Fprintf(stdout, "  Web-URL:     %s\n", fallbackDash(detected.WebURL))
		fmt.Fprintf(stdout, "  Remote-URL:  %s\n", fallbackDash(detected.RemoteURL))
		authText := "nein (anonym / CLI-Fallback)"
		if detected.HasAuth {
			authText = "ja (PAT konfiguriert)"
		}
		fmt.Fprintf(stdout, "  Auth:        %s\n", authText)
		return 0
	}

	fmt.Fprintln(stdout, "  Erkannt:     nein")
	if strings.TrimSpace(detected.RemoteURL) != "" {
		fmt.Fprintf(stdout, "  Remote-URL:  %s\n", detected.RemoteURL)
	}
	if strings.TrimSpace(detected.FullPath) != "" {
		fmt.Fprintf(stdout, "  Repository:  %s\n", detected.FullPath)
	}
	if strings.TrimSpace(detected.Error) != "" {
		fmt.Fprintf(stdout, "  Hinweis:     %s\n", detected.Error)
	}
	return 1
}

func runForgeIssues(args []string, stdout, stderr io.Writer, dataDir string) int {
	repoArg := "."
	pathSet := false
	state := "open"
	instanceID := ""
	repoOverride := ""
	limit := cliForgeDefaultIssuesLimit
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--state" || arg == "-s":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --state benötigt 'open', 'closed' oder 'all'.")
				return 2
			}
			i++
			state = strings.ToLower(strings.TrimSpace(args[i]))
		case strings.HasPrefix(arg, "--state="):
			state = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(arg, "--state=")))
		case arg == "--instance" || arg == "-i":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --instance benötigt eine Instanz-ID.")
				return 2
			}
			i++
			instanceID = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--instance="):
			instanceID = strings.TrimSpace(strings.TrimPrefix(arg, "--instance="))
		case arg == "--repo":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --repo benötigt einen Repository-Pfad (z. B. owner/repo).")
				return 2
			}
			i++
			repoOverride = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--repo="):
			repoOverride = strings.TrimSpace(strings.TrimPrefix(arg, "--repo="))
		case arg == "--limit" || arg == "-l":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --limit benötigt eine positive Ganzzahl.")
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiges Limit %q (erwartet >= 1).\n", args[i])
				return 2
			}
			limit = n
		case strings.HasPrefix(arg, "--limit="):
			raw := strings.TrimPrefix(arg, "--limit=")
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiges Limit %q (erwartet >= 1).\n", raw)
				return 2
			}
			limit = n
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--json="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops forge issues [pfad] [--state open|closed|all] [--instance <id>] [--limit 20] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für forge issues: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge issues: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	switch state {
	case "open", "closed", "all":
	default:
		fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --state %q (erlaubt: open, closed, all).\n", state)
		return 2
	}

	absPath := ""
	if pathSet || repoOverride == "" {
		resolved, err := resolveExistingDir(repoArg)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", err)
			return 1
		}
		absPath = resolved
	}

	svc, err := gitforge.NewService(resolveDataDir(dataDir))
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Öffnen des Git-Forge-Speichers: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliForgeRequestTimeout)
	defer cancel()

	client, detected, err := svc.ResolveClient(ctx, absPath, instanceID, repoOverride)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Auflösen der Git-Forge-Instanz: %v\n", err)
		return 1
	}
	if strings.TrimSpace(detected.FullPath) == "" {
		fmt.Fprintln(stderr, "Fehler: kein Repository-Pfad erkannt (gib einen Git-Repository-Pfad oder --repo <owner/repo> an).")
		return 1
	}

	issues, err := client.ListIssues(ctx, detected.FullPath, state, limit)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Abrufen der Issues: %v\n", err)
		return 1
	}
	if issues == nil {
		issues = []gitforge.Issue{}
	}

	if asJSON {
		return writeCLIJSON(stdout, forgeIssuesOutput{
			Repo:   detected,
			State:  state,
			Count:  len(issues),
			Issues: issues,
		})
	}

	fmt.Fprintf(stdout, "Zenit Ops Git-Forge Issues: %s (%s)\n", detected.FullPath, detected.Provider)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Status-Filter: %s  |  Treffer: %d\n", state, len(issues))

	if len(issues) == 0 {
		fmt.Fprintln(stdout, "\n  Keine Issues gefunden.")
		return 0
	}

	fmt.Fprintln(stdout)
	for _, iss := range issues {
		labelSuffix := ""
		if len(iss.Labels) > 0 {
			labelSuffix = " [" + strings.Join(iss.Labels, ", ") + "]"
		}
		fmt.Fprintf(stdout, "  #%-5d [%-6s] %s%s\n", iss.Number, strings.ToUpper(iss.State), iss.Title, labelSuffix)
		fmt.Fprintf(stdout, "         Autor: %s  |  URL: %s\n", fallbackDash(iss.Author), fallbackDash(iss.URL))
	}
	return 0
}

func runForgePRs(args []string, stdout, stderr io.Writer, dataDir string) int {
	repoArg := "."
	pathSet := false
	state := "open"
	instanceID := ""
	repoOverride := ""
	limit := cliForgeDefaultPRsLimit
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--state" || arg == "-s":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --state benötigt 'open', 'closed' oder 'all'.")
				return 2
			}
			i++
			state = strings.ToLower(strings.TrimSpace(args[i]))
		case strings.HasPrefix(arg, "--state="):
			state = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(arg, "--state=")))
		case arg == "--instance" || arg == "-i":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --instance benötigt eine Instanz-ID.")
				return 2
			}
			i++
			instanceID = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--instance="):
			instanceID = strings.TrimSpace(strings.TrimPrefix(arg, "--instance="))
		case arg == "--repo":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --repo benötigt einen Repository-Pfad (z. B. owner/repo).")
				return 2
			}
			i++
			repoOverride = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--repo="):
			repoOverride = strings.TrimSpace(strings.TrimPrefix(arg, "--repo="))
		case arg == "--limit" || arg == "-l":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --limit benötigt eine positive Ganzzahl.")
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiges Limit %q (erwartet >= 1).\n", args[i])
				return 2
			}
			limit = n
		case strings.HasPrefix(arg, "--limit="):
			raw := strings.TrimPrefix(arg, "--limit=")
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiges Limit %q (erwartet >= 1).\n", raw)
				return 2
			}
			limit = n
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--json="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops forge prs [pfad] [--state open|closed|all] [--instance <id>] [--limit 20] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für forge prs: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge prs: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	switch state {
	case "open", "closed", "merged", "all":
	default:
		fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --state %q (erlaubt: open, closed, merged, all).\n", state)
		return 2
	}

	absPath := ""
	if pathSet || repoOverride == "" {
		resolved, err := resolveExistingDir(repoArg)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", err)
			return 1
		}
		absPath = resolved
	}

	svc, err := gitforge.NewService(resolveDataDir(dataDir))
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Öffnen des Git-Forge-Speichers: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliForgeRequestTimeout)
	defer cancel()

	client, detected, err := svc.ResolveClient(ctx, absPath, instanceID, repoOverride)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Auflösen der Git-Forge-Instanz: %v\n", err)
		return 1
	}
	if strings.TrimSpace(detected.FullPath) == "" {
		fmt.Fprintln(stderr, "Fehler: kein Repository-Pfad erkannt (gib einen Git-Repository-Pfad oder --repo <owner/repo> an).")
		return 1
	}

	prs, err := client.ListPullRequests(ctx, detected.FullPath, state, limit)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Abrufen der Pull/Merge Requests: %v\n", err)
		return 1
	}
	if prs == nil {
		prs = []gitforge.PullRequest{}
	}

	if asJSON {
		return writeCLIJSON(stdout, forgePRsOutput{
			Repo:         detected,
			State:        state,
			Count:        len(prs),
			PullRequests: prs,
		})
	}

	kind := "Pull Requests"
	prefix := "#"
	if detected.Provider == gitforge.ProviderGitLab {
		kind = "Merge Requests"
		prefix = "!"
	}

	fmt.Fprintf(stdout, "Zenit Ops Git-Forge %s: %s (%s)\n", kind, detected.FullPath, detected.Provider)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Status-Filter: %s  |  Treffer: %d\n", state, len(prs))

	if len(prs) == 0 {
		fmt.Fprintf(stdout, "\n  Keine %s gefunden.\n", kind)
		return 0
	}

	fmt.Fprintln(stdout)
	for _, pr := range prs {
		draftTag := ""
		if pr.Draft {
			draftTag = " [DRAFT]"
		}
		fmt.Fprintf(stdout, "  %s%-5d [%-6s]%s %s\n", prefix, pr.Number, strings.ToUpper(pr.State), draftTag, pr.Title)
		fmt.Fprintf(stdout, "         Branches: %s -> %s  |  Autor: %s\n",
			fallbackDash(pr.SourceBranch), fallbackDash(pr.TargetBranch), fallbackDash(pr.Author))
		fmt.Fprintf(stdout, "         URL: %s\n", fallbackDash(pr.URL))
	}
	return 0
}

func runForgeCI(args []string, stdout, stderr io.Writer, dataDir string) int {
	repoArg := "."
	pathSet := false
	instanceID := ""
	repoOverride := ""
	limit := cliForgeDefaultCILimit
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--instance" || arg == "-i":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --instance benötigt eine Instanz-ID.")
				return 2
			}
			i++
			instanceID = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--instance="):
			instanceID = strings.TrimSpace(strings.TrimPrefix(arg, "--instance="))
		case arg == "--repo":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --repo benötigt einen Repository-Pfad (z. B. owner/repo).")
				return 2
			}
			i++
			repoOverride = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--repo="):
			repoOverride = strings.TrimSpace(strings.TrimPrefix(arg, "--repo="))
		case arg == "--limit" || arg == "-l":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --limit benötigt eine positive Ganzzahl.")
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiges Limit %q (erwartet >= 1).\n", args[i])
				return 2
			}
			limit = n
		case strings.HasPrefix(arg, "--limit="):
			raw := strings.TrimPrefix(arg, "--limit=")
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiges Limit %q (erwartet >= 1).\n", raw)
				return 2
			}
			limit = n
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--json="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops forge ci [pfad] [--instance <id>] [--limit 15] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für forge ci: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge ci: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	absPath := ""
	if pathSet || repoOverride == "" {
		resolved, err := resolveExistingDir(repoArg)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", err)
			return 1
		}
		absPath = resolved
	}

	svc, err := gitforge.NewService(resolveDataDir(dataDir))
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Öffnen des Git-Forge-Speichers: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliForgeRequestTimeout)
	defer cancel()

	client, detected, err := svc.ResolveClient(ctx, absPath, instanceID, repoOverride)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Auflösen der Git-Forge-Instanz: %v\n", err)
		return 1
	}
	if strings.TrimSpace(detected.FullPath) == "" {
		fmt.Fprintln(stderr, "Fehler: kein Repository-Pfad erkannt (gib einen Git-Repository-Pfad oder --repo <owner/repo> an).")
		return 1
	}

	pipelines, err := client.ListPipelines(ctx, detected.FullPath, limit)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Abrufen der CI-Pipelines: %v\n", err)
		return 1
	}
	if pipelines == nil {
		pipelines = []gitforge.CIPipeline{}
	}

	if asJSON {
		return writeCLIJSON(stdout, forgeCIOutput{
			Repo:      detected,
			Count:     len(pipelines),
			Pipelines: pipelines,
		})
	}

	fmt.Fprintf(stdout, "Zenit Ops Git-Forge CI-Pipelines: %s (%s)\n", detected.FullPath, detected.Provider)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Treffer: %d\n", len(pipelines))

	if len(pipelines) == 0 {
		fmt.Fprintln(stdout, "\n  Keine CI-Pipelines / Workflow-Runs gefunden.")
		return 0
	}

	fmt.Fprintln(stdout)
	for _, p := range pipelines {
		shortSHA := p.SHA
		if len(shortSHA) > 7 {
			shortSHA = shortSHA[:7]
		}
		fmt.Fprintf(stdout, "  [%-8s] #%-8s %s  (Ref: %s · SHA: %s)\n",
			strings.ToUpper(fallbackDash(p.Status)), p.ID, p.Name, fallbackDash(p.Ref), fallbackDash(shortSHA))
		if len(p.Jobs) > 0 {
			jobSummaries := make([]string, 0, len(p.Jobs))
			for _, j := range p.Jobs {
				jobSummaries = append(jobSummaries, fmt.Sprintf("%s=%s", j.Name, j.Status))
			}
			fmt.Fprintf(stdout, "             Jobs: %s\n", strings.Join(jobSummaries, ", "))
		}
		fmt.Fprintf(stdout, "             URL: %s\n", fallbackDash(p.URL))
	}
	return 0
}
