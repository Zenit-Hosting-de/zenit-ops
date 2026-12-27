package cli

import (
	"fmt"
	"io"
	"strings"
)

func runCompletion(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "Fehler: Shell angeben (bash, zsh, fish, powershell).")
		fmt.Fprintln(stderr, "Verwendung: zenit-ops completion <bash|zsh|fish|powershell>")
		return 2
	}
	shell := strings.ToLower(strings.TrimSpace(args[0]))
	switch shell {
	case "--help", "-h", "help":
		fmt.Fprintln(stdout, `Verwendung: zenit-ops completion <bash|zsh|fish|powershell>

Beispiele:
  Bash:       eval "$(zenit-ops completion bash)"
  Zsh:        eval "$(zenit-ops completion zsh)"
  Fish:       zenit-ops completion fish | source
  PowerShell: zenit-ops completion powershell | Out-String | Invoke-Expression`)
		return 0
	case "bash":
		fmt.Fprint(stdout, bashCompletionScript())
		return 0
	case "zsh":
		fmt.Fprint(stdout, zshCompletionScript())
		return 0
	case "fish":
		fmt.Fprint(stdout, fishCompletionScript())
		return 0
	case "powershell", "pwsh":
		fmt.Fprint(stdout, powershellCompletionScript())
		return 0
	default:
		fmt.Fprintf(stderr, "Fehler: unbekannte Shell %q (unterstützt: bash, zsh, fish, powershell).\n", args[0])
		return 2
	}
}

var allCLISubcommands = []string{
	"status", "version", "doctor", "quickstart", "daemon", "open", "watch", "completion",
	"graph", "graph-impact", "graph-health", "graph-pack", "graph-guard", "graph-export",
	"graph-history", "graph-query", "graph-contracts", "graph-api", "graph-federated",
	"graph-plan", "graph-similar", "graph-diff", "graph-bench", "graph-brief",
	"optimize", "init-ai", "migrate-agent", "agents", "quality", "review", "search",
	"handoff", "env-check", "worktree", "forge", "git", "api-routes", "audit",
	"self-status", "self-verify", "self-promote", "self-improve",
	"mcp", "mcp-config", "mcp-probe", "help",
}

func bashCompletionScript() string {
	cmds := strings.Join(allCLISubcommands, " ")
	return fmt.Sprintf(`# bash completion for zenit-ops
_zenit_ops_completions() {
    local cur prev words cword
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"

    local commands="%s"
    local global_flags="--port --host --headless --version --check-update --update --daemon --stop-daemon --daemon-status --install-autostart --uninstall-autostart --help --help-cli"

    if [[ ${COMP_CWORD} -eq 1 ]]; then
        if [[ "${cur}" == -* ]]; then
            COMPREPLY=( $(compgen -W "${global_flags}" -- "${cur}") )
        else
            COMPREPLY=( $(compgen -W "${commands}" -- "${cur}") )
        fi
        return 0
    fi

    case "${COMP_WORDS[1]}" in
        daemon)
            COMPREPLY=( $(compgen -W "start stop restart status logs --port --host --tail --json --help" -- "${cur}") )
            return 0
            ;;
        completion)
            COMPREPLY=( $(compgen -W "bash zsh fish powershell" -- "${cur}") )
            return 0
            ;;
        doctor)
            COMPREPLY=( $(compgen -W "--json --port --strict --help" -- "${cur}") )
            return 0
            ;;
        status)
            COMPREPLY=( $(compgen -W "--json --port --url --help" -- "${cur}") )
            return 0
            ;;
        quickstart)
            COMPREPLY=( $(compgen -W "--name --group --provider --no-harness --json --help" -- "${cur}") )
            return 0
            ;;
        watch)
            COMPREPLY=( $(compgen -W "--workspace --run --layer --types --exclude --agent --url --json --help" -- "${cur}") )
            return 0
            ;;
        agents)
            COMPREPLY=( $(compgen -W "list catalog install delete --path --overwrite --json --help" -- "${cur}") )
            return 0
            ;;
        worktree)
            COMPREPLY=( $(compgen -W "list create diff merge remove prune --help" -- "${cur}") )
            return 0
            ;;
        forge)
            COMPREPLY=( $(compgen -W "list add remove test detect issues prs ci status fetch pull push tag changelog release --help" -- "${cur}") )
            return 0
            ;;
        git)
            COMPREPLY=( $(compgen -W "clone init status stage unstage commit log show branches merge rebase cherry-pick revert stash remotes --help" -- "${cur}") )
            return 0
            ;;
        self-status)
            COMPREPLY=( $(compgen -W "--port --strict --json --help" -- "${cur}") )
            return 0
            ;;
        self-verify)
            COMPREPLY=( $(compgen -W "--fast --css-only --skip-tests --browser --browser-url --json --help" -- "${cur}") )
            return 0
            ;;
        self-promote)
            COMPREPLY=( $(compgen -W "--target --port --fast --skip-tests --skip-verify --browser --no-restart --rollback --json --help" -- "${cur}") )
            return 0
            ;;
        self-improve)
            COMPREPLY=( $(compgen -W "--path --provider --model --effort --max-iterations --fast --browser --browser-url --auto-promote --port --json --help" -- "${cur}") )
            return 0
            ;;
    esac

    COMPREPLY=( $(compgen -f -- "${cur}") )
}

complete -F _zenit_ops_completions zenit-ops
`, cmds)
}

func zshCompletionScript() string {
	var sb strings.Builder
	sb.WriteString(`#compdef zenit-ops

_zenit_ops() {
    local -a commands
    commands=(
        'status:Daemon-, Workspace-, Pipeline- und Kosten-Überblick'
        'version:Installierte Version ausgeben'
        'doctor:System-, Toolchain-, AI-CLI- und Workspace-Diagnose'
        'quickstart:1-Kommando-Onboarding (Single-Repo oder Steuerer-Hub Multi-Repo)'
        'daemon:Hintergrund-Daemon verwalten (start|stop|restart|status|logs)'
        'open:Zenit Ops Web-/Desktop-UI öffnen'
        'watch:Live-Events per SSE vom Daemon streamen'
        'completion:Shell-Completion-Skript generieren (bash|zsh|fish|powershell)'
        'graph:Code Knowledge Graph erzeugen'
        'graph-impact:Blast-Radius-Analyse berechnen'
        'graph-health:Architektur-Gesundheit prüfen'
        'graph-pack:Token-budgetierten Kontext packen'
        'graph-guard:Architektur-Regeln prüfen'
        'graph-export:Graph als Mermaid/DOT/Markdown exportieren'
        'graph-history:Architektur-Trend-Historie anzeigen'
        'graph-query:GQL-Abfrage gegen den Code-Graph ausführen'
        'graph-contracts:API-Contract-Drift prüfen'
        'graph-api:Frontend/Backend API-Verbindungen analysieren'
        'graph-federated:Föderierten Multi-Projekt-Graph bauen'
        'graph-plan:Deterministischen Ausführungsplan erstellen'
        'graph-similar:Semantische Ähnlichkeit und Duplikate suchen'
        'graph-diff:Strukturellen Git-Architektur-Diff berechnen'
        'graph-bench:Graph-Engine Benchmark ausführen'
        'graph-brief:Kompaktes Architektur-Briefing erzeugen'
        'optimize:1-Klick AI-Repo-Optimierung (.agent/)'
        'init-ai:Projekt-Stack erkennen und AI-Harness generieren'
        'migrate-agent:Legacy-Agent-Ordner nach .agent/ migrieren'
        'agents:Spezialisten-Subagents verwalten'
        'quality:Quality-Gate-Checks ausführen'
        'review:Diff-Review und Secret-Scan ausführen'
        'search:Cross-Repo-Code-Suche und TODO-Scanner'
        'handoff:Session-Handoff erstellen und synchronisieren'
        'env-check:.env-Drift und Secret-Hygiene prüfen'
        'worktree:Git-Worktree-Sandboxes verwalten'
        'forge:GitHub & GitLab Integration'
        'git:Vollständiger Git-Client im Terminal'
        'api-routes:HTTP-API-Routen statisch erkennen'
        'audit:Headless-Browser Lighthouse-Audit ausführen'
        'self-status:Zenit-Ops Self-Development-Status (Toolchain, Harness, Dev-Stack, Backup)'
        'self-verify:Plattformübergreifende 6-Gate-Self-Verification ausführen'
        'self-promote:Sicheres atomares Self-Promote mit Healthcheck & Auto-Rollback'
        'self-improve:Autonomer KI-Self-Improvement-Loop (Implementieren → Verify → Fix)'
        'mcp:MCP JSON-RPC 2.0 Stdio-Server starten'
        'mcp-config:MCP-Konfigurations-Snippets ausgeben'
        'mcp-probe:MCP-Server per Live-Handshake prüfen'
        'help:CLI-Kurzreferenz anzeigen'
    )

    if (( CURRENT == 2 )); then
        _describe -t commands 'zenit-ops subcommand' commands
        return
    fi

    case "${words[2]}" in
        daemon)
            _values 'daemon action' start stop restart status logs
            ;;
        completion)
            _values 'shell' bash zsh fish powershell
            ;;
        agents)
            _values 'agents action' list catalog install delete
            ;;
        worktree)
            _values 'worktree action' list create diff merge remove prune
            ;;
        forge)
            _values 'forge action' list add remove test detect issues prs ci status fetch pull push tag changelog release
            ;;
        git)
            _values 'git action' clone init status stage unstage commit log show branches merge rebase cherry-pick revert stash remotes
            ;;
        self-status)
            _values 'self-status options' --port --strict --json --help
            ;;
        self-verify)
            _values 'self-verify options' --fast --css-only --skip-tests --browser --browser-url --json --help
            ;;
        self-promote)
            _values 'self-promote options' --target --port --fast --skip-tests --skip-verify --browser --no-restart --rollback --json --help
            ;;
        self-improve)
            _values 'self-improve options' --path --provider --model --effort --max-iterations --fast --browser --browser-url --auto-promote --port --json --help
            ;;
        *)
            _files
            ;;
    esac
}

compdef _zenit_ops zenit-ops
`)
	return sb.String()
}

func fishCompletionScript() string {
	var sb strings.Builder
	sb.WriteString("# fish completion for zenit-ops\n")
	sb.WriteString("complete -c zenit-ops -f\n")
	for _, cmd := range allCLISubcommands {
		fmt.Fprintf(&sb, "complete -c zenit-ops -n '__fish_use_subcommand' -a '%s'\n", cmd)
	}
	sb.WriteString(`
# daemon subcommands
complete -c zenit-ops -n '__fish_seen_subcommand_from daemon' -a 'start stop restart status logs'
# completion shells
complete -c zenit-ops -n '__fish_seen_subcommand_from completion' -a 'bash zsh fish powershell'
# doctor flags
complete -c zenit-ops -n '__fish_seen_subcommand_from doctor' -l json -d 'JSON-Ausgabe'
complete -c zenit-ops -n '__fish_seen_subcommand_from doctor' -l port -d 'Daemon-Port'
complete -c zenit-ops -n '__fish_seen_subcommand_from doctor' -l strict -d 'Exit-Code 1 bei Fehlern'
# status flags
complete -c zenit-ops -n '__fish_seen_subcommand_from status' -l json -d 'JSON-Ausgabe'
complete -c zenit-ops -n '__fish_seen_subcommand_from status' -l port -d 'Daemon-Port'
# quickstart flags
complete -c zenit-ops -n '__fish_seen_subcommand_from quickstart' -l name -d 'Workspace-Name'
complete -c zenit-ops -n '__fish_seen_subcommand_from quickstart' -l group -d 'Workspace-Gruppe'
complete -c zenit-ops -n '__fish_seen_subcommand_from quickstart' -l no-harness -d 'Kein .agent/ Harness anlegen'
complete -c zenit-ops -n '__fish_seen_subcommand_from quickstart' -l json -d 'JSON-Ausgabe'
# watch flags
complete -c zenit-ops -n '__fish_seen_subcommand_from watch' -l workspace -d 'Workspace-ID Filter'
complete -c zenit-ops -n '__fish_seen_subcommand_from watch' -l run -d 'Pipeline-Run-ID Filter'
complete -c zenit-ops -n '__fish_seen_subcommand_from watch' -l layer -d 'Layer-ID Filter'
complete -c zenit-ops -n '__fish_seen_subcommand_from watch' -l types -d 'Kommagetrennte Event-Typen'
complete -c zenit-ops -n '__fish_seen_subcommand_from watch' -l exclude -d 'Auszuschließende Event-Typen'
complete -c zenit-ops -n '__fish_seen_subcommand_from watch' -l json -d 'JSONL-Ausgabe'
# self-status flags
complete -c zenit-ops -n '__fish_seen_subcommand_from self-status' -l port -d 'Produktiv-Daemon-Port'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-status' -l strict -d 'Exit-Code 1 falls kein Zenit-Ops-Repo oder Harness unvollständig'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-status' -l json -d 'JSON-Ausgabe'
# self-verify flags
complete -c zenit-ops -n '__fish_seen_subcommand_from self-verify' -l fast -d 'Go-Tests ohne -race ausführen'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-verify' -l css-only -d 'Nur Pure-Go CSS & zenit-ui Token-Audit'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-verify' -l skip-tests -d 'Go-Tests überspringen'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-verify' -l browser -d 'Live-Browser-QA aktivieren'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-verify' -l browser-url -d 'Basis-URL für Live-Browser-QA'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-verify' -l json -d 'JSON-Ausgabe'
# self-promote flags
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l target -d 'Ziel-Binary-Pfad'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l port -d 'Produktiv-Daemon-Port'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l fast -d 'Go-Tests ohne -race ausführen'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l skip-tests -d 'Go-Tests überspringen'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l skip-verify -d 'Verifikation überspringen'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l browser -d 'Live-Browser-QA aktivieren'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l no-restart -d 'Daemon-Neustart überspringen'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l rollback -d 'Vorheriges *.prev-Backup wiederherstellen'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l json -d 'JSON-Ausgabe'
# self-improve flags
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l path -d 'Pfad zum Zenit-Ops-Repository'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l provider -d 'KI-Provider-ID'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l model -d 'KI-Modell'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l effort -d 'Reasoning-Effort'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l max-iterations -d 'Maximale Auto-Fix-Runden (1-5)'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l fast -d 'Zwischenrunden ohne -race'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l browser -d 'Live-Browser-QA aktivieren'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l browser-url -d 'Basis-URL für Live-Browser-QA'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l auto-promote -d 'Nach bestandener Verifikation automatisch promoten'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l port -d 'Produktiv-Daemon-Port'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l json -d 'JSON-Ausgabe'
`)
	return sb.String()
}

func powershellCompletionScript() string {
	quoted := make([]string, len(allCLISubcommands))
	for i, c := range allCLISubcommands {
		quoted[i] = "'" + c + "'"
	}
	return fmt.Sprintf(`# PowerShell completion for zenit-ops
Register-ArgumentCompleter -Native -CommandName zenit-ops -ScriptBlock {
    param($wordToComplete, $commandAst, $cursorPosition)

    $commands = @(%s)
    $elements = $commandAst.CommandElements
    $count = $elements.Count

    if ($count -le 1 -or ($count -eq 2 -and $wordToComplete -ne '')) {
        $commands | Where-Object { $_ -like "$wordToComplete*" } | ForEach-Object {
            [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_)
        }
        return
    }

    $sub = $elements[1].Extent.Text
    $subOptions = switch ($sub) {
        'daemon'       { @('start', 'stop', 'restart', 'status', 'logs', '--port', '--host', '--tail', '--json') }
        'completion'   { @('bash', 'zsh', 'fish', 'powershell') }
        'doctor'       { @('--json', '--port', '--strict', '--help') }
        'status'       { @('--json', '--port', '--url', '--help') }
        'quickstart'   { @('--name', '--group', '--provider', '--no-harness', '--json', '--help') }
        'watch'        { @('--workspace', '--run', '--layer', '--types', '--exclude', '--agent', '--url', '--json', '--help') }
        'agents'       { @('list', 'catalog', 'install', 'delete') }
        'worktree'     { @('list', 'create', 'diff', 'merge', 'remove', 'prune') }
        'forge'        { @('list', 'add', 'remove', 'test', 'detect', 'issues', 'prs', 'ci', 'status', 'fetch', 'pull', 'push', 'tag', 'changelog', 'release') }
        'git'          { @('clone', 'init', 'status', 'stage', 'unstage', 'commit', 'log', 'show', 'branches', 'merge', 'rebase', 'cherry-pick', 'revert', 'stash', 'remotes') }
        'self-status'  { @('--port', '--strict', '--json', '--help') }
        'self-verify'  { @('--fast', '--css-only', '--skip-tests', '--browser', '--browser-url', '--json', '--help') }
        'self-promote' { @('--target', '--port', '--fast', '--skip-tests', '--skip-verify', '--browser', '--no-restart', '--rollback', '--json', '--help') }
        'self-improve' { @('--path', '--provider', '--model', '--effort', '--max-iterations', '--fast', '--browser', '--browser-url', '--auto-promote', '--port', '--json', '--help') }
        default        { @('--help') }
    }

    $subOptions | Where-Object { $_ -like "$wordToComplete*" } | ForEach-Object {
        [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_)
    }
}
`, strings.Join(quoted, ", "))
}
