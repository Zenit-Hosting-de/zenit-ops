package cli

import (
	"fmt"
	"io"
)

func runHelp(stdout io.Writer, version string) int {
	ver := displayVersion(version)
	fmt.Fprintf(stdout, `Zenit Ops v%s — CLI-Kurzreferenz
================================================================

CLI-Befehle (direkt im Terminal & für Git-Hooks nutzbar):
  zenit-ops status [--json] [--port <port>]
      1-Kommando-Überblick: Daemon-Status (PID/URL/Erreichbarkeit), registrierte
      Workspaces (inkl. Steuerer-Hub / Layer-Anzahl & Pfad-Status), aktive
      Pipelines sowie heutiger Token-/Kostenverbrauch.

  zenit-ops quickstart [pfad] [--name <name>] [--group <gruppe>] [--no-harness] [--json]
      Intelligentes 1-Kommando-Onboarding: Erkennt Multi-Repo-Ordner (>=2
      Git-Repos wie backend, frontend, worker, ui-lib) und legt automatisch
      einen Steuerer-Hub Solution-Workspace (Read-Only Hub + Spoke-Repos mit
      frontend -> ui-lib Ausnahme) an — oder registriert ein Einzel-Repo,
      initialisiert .agent/ und gibt die UI-URL aus.

  zenit-ops doctor [--json] [--port <port>] [--strict]
      Prüft Toolchain (git, go, node, npm, docker, chrome), AI-CLIs (agy,
      claude, codex, gemini), GitHub CLI (gh + Auth), Daemon & Workspaces.

  zenit-ops daemon <start|stop|restart|status|logs> [--port <port>] [--host <addr>] [--tail <n>]
      Verwaltet den Zenit Ops Hintergrund-Daemon direkt per Subcommand.

  zenit-ops open [--port <port>]
      Öffnet die Zenit Ops Web-/Desktop-UI im Browser oder App-Fenster.

  zenit-ops watch [--workspace <id>] [--run <id>] [--layer <id>] [--types <csv>] [--exclude <csv>] [--json]
      Streamt gefilterte Live-Events per SSE vom laufenden Daemon ins Terminal
      (sauberes Beenden mit Ctrl+C).

  zenit-ops completion <bash|zsh|fish|powershell>
      Generiert fertige Shell-Completion-Skripte für alle Zenit-Ops-Befehle.

  zenit-ops version [--json]
      Gibt die installierte Zenit Ops Version aus (Alias für --version).

  zenit-ops graph [pfad] [--quiet]
      Erzeugt .zenit-graph/graph.json und .zenit-graph/GRAPH_REPORT.md.
      Mit --quiet ohne Ausgabe bei Erfolg (ideal für .git/hooks/post-commit).

  zenit-ops graph-impact [pfad] [--target <csv> | --diff] [--hops 3]
      Berechnet den Blast-Radius für Änderungen an Dateien/Symbolen oder am
      uncommitteten Git-Diff inkl. Risiko-Score, Routen, Tests, Co-Changes
      und empfohlenen Verifikationsbefehlen.

  zenit-ops graph-health [pfad]
      Analysiert die Architektur-Gesundheit (Graph v2): Health-Note (A–F,
      0–100), Tarjan-Zyklen, Top-PageRank-Hubs, Git-Churn-Hotspots,
      Co-Change-Paare, Subsystem-Kopplung und potenzielle Orphans.

  zenit-ops graph-pack [pfad] --task "<aufgabe>" [--tokens 4000] [--snippets] [--tests]
      Packt ein token-budgetiertes, graph-geranktes Kontext-Bündel für KI-
      Aufgaben inkl. Token-Ersparnis (%%) und fertigem Prompt-Markdown.

  zenit-ops graph-guard [pfad] [--init] [--strict]
      Prüft deklarative Architektur-Regeln (.agent/arch-rules.json oder Smart
      Defaults) gegen den Code-Graph (Compliance-Score, Note, Verstöße). Mit
      --init werden Standardregeln angelegt; mit --strict liefert ein
      Regelverstoß Exit-Code 1 (CI-Pipeline-ready).

  zenit-ops graph-export [pfad] [--format mermaid|dot|markdown] [--focus <node>]
      [--subsystem <name>] [--hops 2] [--max-nodes 50] [--cluster subsystem|community|none]
      Exportiert den Code Knowledge Graph pipe-freundlich auf stdout als
      Mermaid-Flowchart, Graphviz-DOT oder Markdown-Architecture-Digest.

  zenit-ops graph-history [pfad] [--limit 20]
      Zeichnet den aktuellen Architektur-Checkpoint auf und zeigt die zeitliche
      Architektur-Trend- & Delta-Tabelle (Zeitpunkt, SHA, Health, Zyklen,
      Knoten/Kanten, Cache-Hit %%).

  zenit-ops graph-query [pfad] "<gql>" [--presets]
      Führt strukturierte GQL-v4-Abfragen gegen den Code-Graph aus (z. B.
      kind:file !has:TESTS degree:>4 sort:pagerank limit:20) und zeigt eine
      ausgerichtete Tabelle (NODE, KIND, SUBSYSTEM, PR, DEG, COMPLEXITY) inkl.
      Laufzeit in µs. Mit --presets werden alle 8 GQL-Presets gelistet.

  zenit-ops graph-contracts [pfad] [--strict]
      Prüft API-Contract-Drift zwischen Frontend-Aufrufen und Backend-Routen
      (Coverage %%, Note, defekte Aufrufe, ungenutzte Routen, gematchte
      Contracts). Mit --strict liefert jeder defekte Aufruf Exit-Code 1.

  zenit-ops graph-api [pfad] [--federated] [--strict] [--json]
      Erzeugt eine tiefe Frontend<->Backend API-Connection- & Method-/Query-Param-
      Drift-Analyse (optional --federated über alle Layer/Projekte). Mit --strict
      führen defekte Aufrufe oder Methoden-Mismatches zu Exit-Code 1.

  zenit-ops graph-federated [pfad] [--workspaces id1,id2] [--impact <ziel>] [--json]
      Baut einen Multi-Projekt-/Föderierten Code-Graph mit Project-Dependency-Matrix,
      Cross-Project-API-Links und optionaler Cross-Projekt Blast-Radius-Simulation.

  zenit-ops graph-plan [pfad] --task "<aufgabe>" [--focus <csv>] [--steps 10]
      Erzeugt einen deterministischen, abhängigkeitsgeordneten Ausführungs- &
      Testplan (PlanMarkdown) direkt aus dem Code Knowledge Graph.

  zenit-ops graph-similar [pfad] [--file <datei>] [--duplicates] [--min 0.5] [--limit 15] [--json]
      Analysiert semantische & strukturelle Code-Ähnlichkeit (TF-IDF + 5-Gramm-
      Shingles, 0 LLM-Calls). Mit --file werden ähnlichste Nachbarn gesucht;
      ohne --file oder mit --duplicates werden Near-Duplicate-Paare erkannt.

  zenit-ops graph-diff [pfad] [--base HEAD~1] [--json]
      Berechnet einen strukturellen Git-Architektur-Diff gegen eine beliebige
      Git-Ref (ohne Working-Tree-Änderung) inkl. Symbol-/Komplexitäts-/Zyklen-/
      Routen-Deltas und Risiko-Score.

  zenit-ops graph-bench [pfad] [--json]
      Führt einen Live-End-to-End-Benchmark der Graph-Engine aus und zeigt eine
      Scorecard mit Note (S/A/B/C), Cold vs. Warm ms, Speedup, Cache-Hit %%,
      Sub-Millisekunden-µs-Latenzen und Speicherverbrauch (KB).

  zenit-ops graph-brief [pfad] [--tokens 800] [--write] [--json]
      Erzeugt ein kompaktes, token-budgetiertes Architektur-Briefing (~500–800
      Tokens, 0 LLM-Calls) mit Health-Note, God Nodes, Subsystemen, API-Contracts,
      Guardrails und Warnungen. Mit --write wird .zenit-graph/agent-brief.md erzeugt.

  zenit-ops optimize [pfad] [--hook]
      Führt die nicht-destruktive 1-Klick AI-Repo-Optimierung (.agent/) aus und
      zeigt den Readiness-Score vorher/nachher. Mit --hook wird zusätzlich der
      post-commit Refresh-Hook installiert.

  zenit-ops init-ai [pfad] [--stack <csv>] [--hint "..."] [--dev-url <url>]
      [--clients <csv>] [--mcps <csv>] [--hook] [--dry-run]
      Erkennt den Projekt-Stack, generiert .agent/-Regeln, Subagents,
      Multi-Client MCP-Konfigurationen (Standard: agents,cursor) sowie den
      Code Knowledge Graph.

  zenit-ops migrate-agent [pfad] [--dry-run] [--no-claude] [--keep-legacy] [--json]
      Migriert Legacy-Agent-Ordner (.agents/, .agentsignore sowie optional
      lesend .claude/ & CLAUDE.md) nicht-destruktiv in das kanonische
      herstellerneutrale .agent/-Layout.

  zenit-ops agents <list|catalog|install|delete> [args] [--path <pfad>] [--overwrite] [--json]
      Verwaltet konfigurierbare Spezialisten-Subagents in .agent/agents/ inkl.
      12 kuratierter Built-in-Vorlagen (security-auditor, code-quality,
      performance-analyst, ui-ux-reviewer, api-architect u. v. m.).

  zenit-ops quality [pfad] [--strict] [--json]
      Führt automatisch erkannte und benutzerdefinierte Quality-Gate-Checks
      (Build, Vet, Lint, Tests, .agent/quality.json) aus. Mit --strict führt
      jeder fehlgeschlagene Check zu Exit-Code 1 (CI-Gate).

  zenit-ops review [pfad] [--scope working|staged|range:...] [--strict] [--json]
      Prüft Git-Diffs und ungetrackte Dateien auf Secret-Leaks, geschützte Pfade,
      Debug-Reste und große Dateien. Mit --strict führen kritische Findings
      zu Exit-Code 1 (CI-Gate).

  zenit-ops search <query> [pfad] [--regex] [--case] [--glob <muster>] [--todos] [--json]
      Schnelle Cross-Repo-Code-Suche (Pure Go, respektiert .gitignore/.agentignore)
      und TODO/FIXME/HACK/BUG-Scanner (--todos).

  zenit-ops handoff [pfad] [--title "..."] [--summary "..."]
      Sammelt Live-Git-Status & Code-Graph-Hotspots, speichert ein kompaktes
      Session-Handoff und synchronisiert .agent/HANDOFF.md.

  zenit-ops env-check [pfad] [--sync] [--strict] [--json]
      Prüft .env-Drift, benötigte MCP-Umgebungsvariablen, .gitignore-Schutz und
      potenzielle Secret-Leaks (100%% maskiert). Mit --sync werden fehlende Keys
      sicher in die lokale .env übernommen; mit --strict Exit-Code 1 bei Leaks
      oder ungeschützten .env-Dateien.

  zenit-ops worktree [list|create|diff|merge|remove|prune] [optionen] [pfad]
      Verwaltet isolierte Git-Worktree-Sandboxes für parallele KI-Agenten
      (list, create, diff, merge --strategy/--delete-after-merge/--delete-branch,
      remove --force/--delete-branch, prune).

  zenit-ops forge [list|add|remove|test|detect|issues|prs|ci|status|fetch|pull|push|tag|changelog|release] [optionen]
      Vollständige GitHub (github.com + GitHub Enterprise) & GitLab (gitlab.com
      + Custom Self-Hosted Instances) Integration inkl. --token-env, Token-Pull/Push,
      Tags, Changelog & 1-Klick-Release-Publishing.

  zenit-ops git [clone|init|status|stage|unstage|commit|log|show|branches|merge|rebase|cherry-pick|revert|stash|remotes]
      Vollständiger Git-Client im Terminal (Klonen mit Token/Branch/Depth/Submodules,
      git init, Staging, Commits/Amend, Historie, Merge/Rebase, Stash & Remotes).

  zenit-ops api-routes [pfad] [--method GET|POST|...] [--filter <text>]
      Erkennt HTTP-API-Routen statisch im Workspace (Go, Express, NestJS,
      FastAPI, Flask, OpenAPI) und gibt eine übersichtliche Tabelle inkl.
      Basis-URL-Hinweis aus.

  zenit-ops audit <url> [--min-score <0-100>] [--strict] [--json]
      Führt ein Lighthouse-inspiriertes Live-Audit (Barrierefreiheit/A11y,
      Performance & DOM-Hygiene) im Headless-Browser aus und zeigt Scores,
      Note (A–F), Kennzahlen sowie Findings mit CSS-Selektoren an. Mit
      --min-score / --strict Exit-Code 1 bei Unterschreitung oder Konsolenfehlern.

  zenit-ops self-status [pfad] [--port <port>] [--strict] [--json]
      Prüft Zenit-Ops-Repository, Toolchain (Go/Node/npm/Chrome), .agent/-Harness,
      isolierten Dev-Stack (:3334/:4200), Produktiv-Daemon sowie Ziel-Binary &
      Backup (*.prev). Mit --strict Exit-Code 1 falls Repo oder Harness unvollständig.

  zenit-ops self-verify [pfad] [--fast] [--css-only] [--skip-tests] [--browser] [--browser-url <url>] [--json]
      Führt die plattformübergreifende 6-Gate-Self-Verification-Pipeline (Pure-Go
      CSS/zenit-ui-Token-Audit, ngc, Angular Build+Embed, go vet, go test -race,
      Single-Binary-Build & optionales Live-Browser-QA) ohne Bash aus.

  zenit-ops self-promote [pfad] [--target <bin>] [--port 3333] [--fast] [--skip-tests] [--skip-verify] [--browser] [--no-restart] [--rollback] [--json]
      Baut das verifizierte Single-Binary, prüft Pre-Swap-Health, sichert die
      aktive Binary als *.prev, tauscht atomar aus, startet den Daemon neu und
      rollt bei Healthcheck-Fehler automatisch zurück (--rollback zum Wiederherstellen).

  zenit-ops self-improve <aufgabe> [--path <pfad>] [--provider <id>] [--model <m>] [--effort <e>] [--max-iterations 3] [--fast] [--browser] [--browser-url <url>] [--auto-promote] [--port 3333] [--json]
      Startet den autonomen KI-Self-Improvement-Loop (Implementieren → 6-Gate-
      Verifikation → Auto-Fix → optionaler Safe Self-Promote) direkt im Terminal.

  zenit-ops mcp [--workspace <pfad>]
      Startet den nativen MCP JSON-RPC 2.0 Stdio-Server (80 Tools + native MCP
      Prompts für Code-Graph & Graph Intelligence v2/v3/v4/v5, globale Suche,
      Pipeline-Status, Git-Client, GitHub & GitLab Custom Instances inkl.
      Token-Sync & Release-Publishing, Subagent-Orchestrierung, Langzeit-Speicher,
      Handoffs, Kanban, Browser-QA & Audit, API-Studio, KI-Umgebung & Migration,
      DevStack, Git-Worktrees, Secret-Hygiene & Self-Development).

  zenit-ops mcp-config [pfad] [--client antigravity|claude-code|codex|gemini-cli|cursor]
      Gibt fertige MCP-Konfigurations-Snippets zum Einfügen aus.

  zenit-ops mcp-probe [pfad] [--server <id>]
      Prüft konfigurierte MCP-Server per Live-JSON-RPC-2.0-Handshake
      (initialize + tools/list) und zeigt Latenz, Protokoll & Tool-Anzahl.

  zenit-ops help | zenit-ops --help-cli
      Zeigt diese CLI-Kurzreferenz an.

Server- & Daemon-Flags:
  --port <port>          HTTP-Port (Standard: 3333)
  --host <adresse>       Bind-Adresse (Standard: 0.0.0.0)
  --headless             Kein Desktop-Fenster automatisch öffnen
  --daemon               Zenit Ops entkoppelt im Hintergrund starten
  --stop-daemon          Laufenden Hintergrund-Daemon beenden
  --daemon-status        Status von Hintergrund-Daemon & Autostart anzeigen
  --install-autostart    OS-Autostart beim Login einrichten
  --uninstall-autostart  OS-Autostart wieder entfernen
  --check-update         Auf neue GitHub-Releases prüfen
  --update               Neuestes Release (SHA256-geprüft) installieren
  --version              Version ausgeben
`, ver)
	return 0
}
