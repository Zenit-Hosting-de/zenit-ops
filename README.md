# Zenit Ops `v1.20.0` (`zenit-ops`)

**Zenit Ops** ist eine Open-Source **AI-Orchestration- & DevOps-Workstation**: eine eigenständige, als Single-Binary (`//go:embed`) kompilierte Go-Desktop-App (rahmenloses App-Fenster + installierbare PWA) mit netzwerkfähiger Remote-WebUI (`0.0.0.0:3333`), **Goals & Autopilot (`/goals`, `v1.20.0`)** (zielbasierte Multi-Repo-Orchestrierung mit konfigurierbarem Auto-Merge & Protected Branches), **Environments & DB Studio (`/environments`)**, **Kubernetes-over-SSH (`/kubernetes`)**, **Webhooks**, **vollständiger In-App Self-Improvement-Integration (`/self-dev`, `v1.18.0–v1.19.0`)** (plattformübergreifende Go-Core-Engine `internal/selfdev/` ohne Bash-Pflicht, automatische Self-Hosting-Erkennung im Cockpit, autonomer **Code → Compiler/CSS/Tests/Browser-QA → Auto-Fix**-Loop, 1-Klick isolierter Dev-Stack `:3334`/`:4200`, 1-Klick 6-Gate-Verifikation, sicheres Self-Promote inkl. Ephemeral-Healthcheck & `*.prev`-Rollback sowie Go-CLI `self-status`/`self-verify`/`self-promote`/`self-improve` & 3 Self-Dev-MCP-Tools), **Persistenten Multi-Repo-Chats (`/chats`, `v1.16.0–v1.17.0`)** (1 normaler Chat pro Repo mit nativer CLI-Session-Fortsetzung `--resume` / `--conversation`, Parallel-Broadcast an ausgewählte Repos, **automatischer Extraktion offener Rückfragen & klickbarer Antwortoptionen inkl. Multi-Repo-Batch-Antworten** sowie 1-Klick **„Im Terminal fortsetzen“**), **Alltags-DX & Tastatur-Ergonomie (`v1.15.0`)** (`Ctrl+J` Quick-Launch-Modal, `Ctrl+K` Live-Suche + MRU + Quick-Actions, konfliktfreie `g <Taste>`-Chords inkl. `g r` Repo-Chats & `g i` Self-Improve, `/` Suchfokus, `Ctrl+B` einklappbare Sidebar, globale Attention-Bar, **`ZTheme`** Dark/Light/Kontrast/System & 8 Akzentfarben im **Design & Theme Studio** sowie interaktivem **System-Doctor** unter `/providers`), **Pipeline- & Steuerer-Hub-Observability** (Per-Layer Token-/Kosten-/Phasen-Tracking, `SteuererHubView` inkl. Mediations-Queue, granulare Recovery-/Merge-/PR-Dry-Run-Workflows), **Subagent-Studio (`/agents` & `zenit-ops agents`)** mit **12 Spezialisten-Personas** & **Parallel-Swarm (bis zu 20 parallele Subagents)**, **API-Verbindungen-Explorer (`/graph?tab=api`)** & **Multi-Projekt-Graph (`/graph?tab=multi-project`)**, **tiefer DevOps-Integration** (Kubernetes, Docker, API-Studio Environments & cURL-Export, Browser-E2E-Szenarien, EnvVault, 5-Feld-Cron-Automationen, `.agent/quality.json`, Git Studio & GitHub/GitLab Forge inkl. Release-Publishing), **Code Knowledge Graph Engine v5+ (`/graph`)**, **Git Worktree Sandboxes (`/worktrees`)**, **KI-Umgebungs-Architekt (`/env-setup`)** und nativem **96-Tool MCP-Server** inkl. Concurrent `ServeStdio`, **nativen MCP Prompts (`prompts/list`, `prompts/get`)**, **5 MCP Resources** & **Image Content Blocks**.

Zenit Ops richtet komplette AI-Entwicklungsumgebungen für beliebige Repositories vollautomatisch nach dem **generischen `.agent/`-Standard** ein (Deep Stack Fingerprinting, 12 kuratierte MCP-Server, Live-JSON-RPC-Probing & interaktiver Tool-Playground, sicheres Multi-Client-Merging, Stack-Regeln, 12 Spezialisten-Subagents, **automatische nicht-destruktive Migration von `.agents/` / `.agentsignore` / optionalem `.claude/` beim Start sowie per `zenit-ops migrate-agent` / `zenit_migrate_agent` / `/env-setup`** & autonomer `env-architect`), pflegt per **Live Background Watcher**, **Startup Pre-Warm** und **Autonomous Background Pipeline** (Auto-Duplicate Clone Alerts, automatische `.zenit-graph/history.jsonl`-Snapshots, automatischer Refresh des kompakten **`.zenit-graph/agent-brief.md`** sowie automatisches idempotentes **Graph-to-Memory LTM-Learning** mit `source: "codegraph-auto"`) einen inkrementellen, multi-core-geparsten **Code Knowledge Graph** (persistenter `<0,1 ms` Hot-`GraphIndex`, **Endpunkt-für-Endpunkt API-Verbindungen-Explorer** inkl. 3-Tier-Flow-Subgraph & Methoden-/Query-Param-Drift, **Multi-Projekt- & Multi-Workspace-Graph** inkl. Abhängigkeitsmatrix & Cross-Projekt Blast-Radius, `tsconfig.json`-/`go.work`- & Go-Generics-Auflösung, **Token-Budgeted Agent Brief**, **Semantische Code-Ähnlichkeit & Clone-Radar** per pure-Go TF-IDF + 5-Gramm FNV-1a Token-Shingles, **In-Memory Git-Ref Architektur-Diff** via `git cat-file --batch`, **Symbol-Level Refactor-Vorschau**, **Live Engine Performance Benchmark**, **GQL-Lite-Abfragesprache** inkl. 8 Presets, **Frontend↔Backend API-Contract-Drift-Radar**, **Zero-LLM 5-Phasen-Aufgaben-Planer**, **Multi-Path Call-Chain Tracer** mit Mermaid, Tarjan-Zyklen, PageRank, Git-Churn-Hotspots, Smart Context Packer mit 70–90 % Token-Ersparnis, emergente Community-Detection mit Modularity $Q$ & deklarative Architektur-Guardrails in `.agent/arch-rules.json`), startet und überwacht lokale Dev-Services, Docker-Compose-Stacks sowie `.env`/Secret-Hygiene, erkennt und testet Backend-APIs mit Environments direkt im eingebauten **API Endpoint Studio**, orchestriert Single- und Multi-Repo-Projekte mit CLI-Coding-Agenten (**Google Antigravity**, **Claude Code**, **Codex CLI**, **Gemini CLI** & Custom CLIs) über isolierte Git Worktrees und einen typisierten Go-Event-Bus, prüft Web-Apps live im **Headless-CDP-Browser** inkl. A11y-/Perf-Audits und bündelt Langzeit-Speicher, Qualitäts-Gates, Diff-Review, Team-Blueprints, Kubernetes, SSH und Release-Planung in einer Oberfläche.

> **Weiterführende Entwickler-Guides:**
> - **Release-Historie `v1.19.0` (In-App Self-Improvement Studio `/self-dev`, Cross-Platform Go-Engine, Autonomer Compile→Fix-Loop, 80 MCP-Tools, Repo-Chats & Alltags-DX)** → [CHANGELOG.md](CHANGELOG.md)
> - **Subagent-Studio (`/agents`), API-Verbindungen (`/graph?tab=api`), Multi-Projekt-Graph (`/graph?tab=multi-project`), UI-Redesign & DevOps-Tiefe (`v1.14.0+`)** → [docs/SUBAGENTS_MULTIPROJECT_DEVOPS_V114.md](docs/SUBAGENTS_MULTIPROJECT_DEVOPS_V114.md)
> - **Multi-Repo Quickstart-Guide mit Screenshots: Backend + Frontend + Daemon/Worker + UI-Library einrichten & ersten Auftrag starten (`v1.9.0+`)** → [docs/MULTI_REPO_QUICKSTART.md](docs/MULTI_REPO_QUICKSTART.md)
> - **Code Knowledge Graph Engine v5+ (`/graph`), API-Verbindungen, Multi-Projekt-Graph, Autonomous Background Pipeline, Agent Brief (`agent-brief.md`), Similarity & Clone-Radar, Git-Ref Arch Diff, Refactor-Preview, Auto-Memory, Live Benchmark, GQL-Lite, Contracts, Planer & alle Graph-MCP-Tools** → [docs/CODE_GRAPH_ENGINE.md](docs/CODE_GRAPH_ENGINE.md)
> - **API Endpoint Studio (`/api-studio`), Browser A11y/Perf Audits & 100 % secret-freie Team-Blueprints** → [docs/API_STUDIO_AUDITS.md](docs/API_STUDIO_AUDITS.md)
> - **Closed-Loop DevStack (`/services`), Docker Quick-Ops, EnvVault, Git Worktrees (`/worktrees`) & Live MCP Prober** → [docs/DEVSTACK_WORKTREES.md](docs/DEVSTACK_WORKTREES.md)
> - **KI-Umgebungs-Architekt (`/env-setup`), Generischer `.agent/`-Standard, Auto-Migration (`migrate-agent`) & `zenit-ops init-ai`** → [docs/AI_ENVIRONMENT_ARCHITECT.md](docs/AI_ENVIRONMENT_ARCHITECT.md)
> - **Antigravity (`agy`) mit Gemini 4 Neon + Hydrogen, nativem MCP-Server (96 Tools + Prompts) & Browser-QA (`qa-browser`)** → [docs/ANTIGRAVITY_MCP_BROWSER.md](docs/ANTIGRAVITY_MCP_BROWSER.md)
> - **Security Hardening & Schutzmechanismen (`fsutil`, `netguard`, `secretvault`, DB-/K8s-Guardrails, Webhooks, Stream-Tickets, Headers & SPA-Caching)** → [docs/SECURITY_HARDENING.md](docs/SECURITY_HARDENING.md)

---

## Kernfunktionen (`v1.20.0`)

### 0. Neu in `v1.18.0–v1.19.0`: In-App Self-Improvement Studio (`/self-dev`), Cross-Platform Go-Engine & Autonomer Compile→Fix-Loop
- **Self-Improvement Studio (`/self-dev`, Sidebar *Steuerzentrale*, `Ctrl+K` & Shortcut `g i`)**: Erkennt ein lokal geclontes `zenit-ops`-Repository automatisch (inkl. Self-Hosting-Banner direkt im `/cockpit`) und steuert den gesamten Entwicklungs-, Compiler-, Browser-QA- und Promote-Zyklus direkt aus der App.
- **Autonomer Closed-Loop (`Code → Verify → Auto-Fix → Ready to Promote`)**: Aufgabe beschreiben, Provider/Modell & Max-Runden (`1–5`) wählen — Zenit Ops implementiert, prüft alle 6 Compiler-/CSS-/Test-Gates + optional Live-Browser-Audits, gibt exakte `datei:zeile`-Fehler per nativer CLI-Session-Fortsetzung zurück in die nächste Auto-Fix-Runde und meldet erst bei 100 % Grün **`READY_TO_PROMOTE`** (inkl. Live-Stepper, Streaming-Konsole & globaler Attention-Bar).
- **Plattformübergreifende Go-Engine (`internal/selfdev/` — Linux, macOS & Windows ohne Bash-Pflicht)**: Pure-Go CSS- & `zenit-ui`-Token-Audit, Pure-Go Frontend-Embed nach `internal/webui/dist/`, `ngc`, `go vet`, `go test -count=1 -race`, Ephemeral-Binary-Healthcheck, atomares Self-Promote mit `*.prev`-Backup & 1-Klick-Rollback — verfügbar im WebUI (`/self-dev`), per CLI (`zenit-ops self-status|self-verify|self-promote|self-improve`) und über 3 neue MCP-Tools (`zenit_self_status`, `zenit_self_verify`, `zenit_self_promote`).

### 0.1 Neu in `v1.16.0–v1.17.0`: Persistente Multi-Repo-Chats (`/chats`), Automatische Fragen- & Antwort-Extraktion & 1-Klick „Im Terminal fortsetzen“
- **1 echter Chat pro Repository (`/chats` & Shortcut `g r`)**: Öffnet automatisch für jedes Repository im Workspace (z. B. `backend`, `frontend`, `daemon`, `ui-lib` + optional `steuerer`) einen normalen persistenten Chat — nebeneinander in der **Split-Ansicht** oder groß im **Einzel-Fokus**.
- **Automatische Fragen- & Antwort-Extraktion (`v1.17.0`)**: Extrahiert offene Rückfragen & klickbare Antwortoptionen automatisch aus strukturierten CLI-Tools (`AskUserQuestion`, `ask_question`, `ask_user`, `request_user_input`) sowie normalen deutschen & englischen Markdown-Antworten (inkl. `(Empfohlen)`-Markierung & Mehrfachauswahl), bündelt sie oben in einem **„Offene Rückfragen“-Panel** mit **1-Klick-Batch-Absenden** über mehrere Repos und meldet offene Fragen global in Sidebar & Attention-Bar.
- **Parallel-Broadcast & direkte Rückfragen**: Schreibe eine Nachricht gleichzeitig in alle ausgewählten Repo-Chats (`Ctrl+Enter`) und antworte danach direkt im jeweiligen Repo-Chat weiter.
- **Native CLI-Session-Fortsetzung & 1-Klick-Terminal**: Erfasst automatisch `session_id` / `conversation_id` / `thread_id` (`claude --resume`, `agy --conversation` inkl. `stream-json`, `codex exec resume`, `gemini --resume`), persistiert den Verlauf in `~/.zenit-ops/repochats/` und öffnet jede Session auf Klick direkt im lokalen Terminal (bzw. kopiert den fertigen Befehl auf Headless-Servern).

### 0.1 Neu in `v1.15.0`: Alltags-DX, Quick-Launcher, Tastatur-Ergonomie, System-Doctor, Theme-Studio & 77 MCP-Tools + Prompts
- **Globale UI-Shell, Quick-Launcher & Tastatur-Ergonomie**:
  - **Quick-Launch-Modal (`Ctrl+J` / `Cmd+J`)**: Startet von jeder Route aus Pipelines, Agent-Prompts oder neue Tasks (inkl. persistenter Vorlagen aus `DXStore`).
  - **Live-Befehlspalette (`Ctrl+K` / `Cmd+K`)**: Durchsucht Workspaces, Tasks, Memory, Pipelines, Subagents & Code über `GET /api/search`, merkt sich zuletzt besuchte Ziele (**MRU**) und bietet 1-Klick-Quick-Actions.
  - **Konfliktfreie DX-Tastenkürzel**: `g <Taste>`-Navigations-Chords (`g c` Cockpit, `g r` Repo-Chats, `g m` Mission Control, `g p` Pipelines, `g a` Subagents, `g t` Tasks, `g g` Git Studio, `g k` Graph, `g s` Services, `g e` KI-Umgebung, `g d` Provider & System-Doctor), `/` fokussiert das aktive Seiten-Suchfeld, `Ctrl+B` klappt die Sidebar ein/aus, `Ctrl+Enter` sendet Formulare/Prompts/Commits, `Ctrl+S` speichert geöffnete Editoren, `?` öffnet die Shortcut-Übersicht und `Esc` schließt aktive Overlays.
  - **Globale Attention-Bar, Live-Toasts & Theme Studio**: Permanente Hinweis-Leiste für wartende `AWAITING_APPROVAL`-/`BLOCKED`-Pipelines, klickbare Status-/Budget-Pills, Live-Toasts mit „Öffnen“-Sprung, dynamische Tab-Titel sowie **`ZTheme`-Unterstützung** (`Dunkel`, `Hell`, `Hoher Kontrast`, `System` + 8 Akzentfarben) im **Design & Theme Studio** unter `/providers`.
- **Pipelines & Steuerer-Hub Observability (`/pipelines`)**:
  - Per-Layer Token-, Kosten- & Phasen-Anzeige + `CostSummary`, visuelle **`SteuererHubView`** (inkl. persistierter Mediations-Warteschlange & Parse-Warnung), paralleles `/live`-Probing, gezieltes Layer-Approval (`layerId`), granulare Recovery-Aktionen (**Nur Hook**, **Nur Layer**, **Alle fehlgeschlagenen**, **Klonen**, **Lokal mergen**, **PR-Vorschau/Dry-Run**) und `ZDialog.confirm`-Schutz für Presets.
- **Alltags-DX & System-Doctor (`/cockpit`, `/providers`, `/tasks`, `/git-client`, `/mission-control`, `/ssh`, `/services`)**:
  - Interaktiver **System-Doctor** (`GET /api/system/doctor` & `internal/doctor`, gruppiert nach `Toolchain`, `AI-CLIs`, `Git & Forge`, `Daemon`, `Workspaces` mit `fixHint`-Empfehlungen) + aufklappbare CLI-/Shell-Completion-Kurzreferenz unter `/providers`; Inline Quick-Action Composer & Doctor-Pill im Cockpit; Task-Board 1-Zeilen Quick-Add, Live-Filter & Drag-and-Drop; Git Studio Dateifilter, Tastaturnavigation, Conventional-Commit-Chips & Zeichenzähler; Mission Control Live Auto-Scroll & 1-Klick-Job-Wiederholung (`POST /api/workspaces/{id}/jobs/{jobId}/rerun`); SSH-Befehlshistorie (`↑`/`↓`) + ANSI-Bereinigung; Services Auto-Scroll & `<z-skeleton>`-Ladezustände sowie `ZDialog.confirm` vor destruktiven Löschaktionen.
- **CLI, SSE & MCP (`77 Live-Tools` + `MCP Prompts`)**:
  - Neue CLI-Subcommands: `zenit-ops status`, `quickstart`, `completion bash|zsh|fish|powershell`, `watch`, `daemon`, `version` und `doctor --json` inkl. automatischer Daemon-Port-Erkennung (`daemon.json`).
  - Gehärtetes SSE-Streaming (`id:`, `retry`, `X-Accel-Buffering: no`, `Last-Event-ID`-Replay & Event-Filter), native **MCP Prompts** (`prompts/list`, `prompts/get`) sowie 2 neue MCP-Tools: **`zenit_pipeline_status`** und **`zenit_global_search`** (**77 Live-Tools gesamt**).

### 0.1 Highlights aus `v1.14.0`: Subagent-Studio, API-Verbindungen, Multi-Projekt-Graph, UI-Redesign & DevOps-Tiefe
- **Subagent-Studio (`/agents` + `/subagents` Redirect & `zenit-ops agents`)**:
  - **12 kuratierte Built-in-Spezialisten in 9 Kategorien**: `security-auditor`, `code-quality`, `performance-analyst`, `ui-ux-reviewer`, `api-architect`, `test-engineer`, `devops-sre`, `refactoring-specialist`, `backend-engineer`, `frontend-engineer`, `qa-browser-tester` und `architect` — einzeln, als empfohlene Auswahl (`recommended`) oder komplett (`all`) per 1 Klick oder CLI (`zenit-ops agents install`) nach `.agent/agents/*.md` installierbar.
  - **Visueller Persona-Editor & Guardrail-Scoping**: Bearbeite YAML-Frontmatter (`tier`, `access`, `worktree`, `provider`, `model`, `effort`, `rules`, `allowedMcpTools`, `tags`, `defaultPrompt`, `timeoutSec`) und Markdown-Systemprompts direkt in der WebUI oder über das neue MCP-Tool `zenit_subagents_manage`.
  - **Parallel-Swarm-Launcher (bis zu 20 gleichzeitige Subagents)**: Starte spezialisierte Subagent-Schwärme (Default-Parallelität auf **8** erhöht, konfigurierbar `1–20`) atomar in isolierten Worktrees inkl. Live-Status-Badge in der Sidebar, Worktree-Diff-Inspektor, 1-Klick-Merge und sauberem Cleanup.
- **API-Verbindungen-Explorer (`/graph?tab=api` & `zenit-ops graph-api`)**:
  - Endpunkt-für-Endpunkt-Kartierung aller **Frontend↔Backend API-Verbindungen** (einzelnes Repo oder `--federated` über alle Layer/Workspaces): prüft HTTP-Methoden-Mismatches, Query-Parameter-Drift, Request-/Response-Typ-Inferenz, defekte Frontend-Calls und ungenutzte Backend-Routen, gruppiert nach API-Domain inkl. **3-Tier-Flow-Subgraph** und CI-Gate (`--strict`).
- **Multi-Projekt-Graph (`/graph?tab=multi-project` & `zenit-ops graph-federated`)**:
  - Verbindet beliebig viele registrierte Workspaces und Layer zu einem **föderierten Multi-Projekt-Code-Graph** inkl. Projekt-Abhängigkeitsmatrix, Cross-Project-API-/Import-Verbindungen, Unified-Health-Analytik und **Cross-Projekt Blast-Radius-Simulation** (`--impact <target>`) — ergänzt durch `tsconfig.json`-(`paths`/`baseUrl`), `go.work`- & Go-Generics-Parser-Upgrades.
- **UI-Redesign, Topbar-Switcher & In-App-Notification-Center**:
  - **Einklappbare 4-Gruppen-Sidebar**: Alle 28 Angular-Routen klar gegliedert in *Steuerzentrale*, *Architektur & Wissen*, *Git & Releases* und *DevOps & Infrastruktur* mit `localStorage`-Persistenz, Active-Route-Indikator und Live-Subagent-/Pipeline-Zählern.
  - **Kompakter Topbar-Switcher & Notification-Center**: Direkter Workspace- und Provider-Wechsel in der Topbar, **In-App-Notification-Drawer** mit Ungelesen-Badge & Filterung, überarbeitete Command-Palette (`Ctrl+K`) & Tastenkürzel-Modal (`Shift+?`) sowie automatisches **WebSocket → SSE-Fallback** nach 3 Verbindungsfehlern.
- **Tiefe DevOps-, Git-, Forge-, MCP- & Qualitäts-Integration**:
  - **Kubernetes (`/kubernetes`)**: Kontext-Wechsel, Workloads-Ansicht, `describe`, YAML-Inspektor, erweiterte Pod-Logs (`container`, `previous`, `tail`), `rollout restart`, `scale` und Pod-Löschen.
  - **Docker, DevStack & EnvVault (`/services`)**: Container `exec`, Secret-redigiertes `inspect`, Live-Stats, `rm`, Compose-Discovery (Tiefe 2 + Override-Dateien), Monorepo-Service-Discovery sowie EnvVault Per-Layer-CRUD (inkl. Multiline-Werte, Löschen & `sync-example`) mit `git ls-files`-Tracking-Schutz.
  - **API-Studio & Browser-QA (`/api-studio`, `/browser`)**: Persistente **API-Environments** (`{{VAR}}`-Interpolation, Auth-Profile, `.env`-Fallback & Secret-Redaction), **cURL-Export**, persistente benutzerdefinierte Browser-E2E-Szenarien (`~/.zenit-ops/browser-scenarios/<ws>.json`), erweiterte CDP-Schritte (`press_key`, `hover`, `select_option`, `assert_url`, `assert_not_visible`), HTTP-Fehler-Body-Capture und Screenshot-Auto-Pruning (Top 100).
  - **Git Studio, GitHub/GitLab & Worktrees**: Hunk-/Patch-Staging & -Discard, 3-Wege-Konflikteditor, `git blame` & Datei-Historie (`FileAtCommit`), GitHub/GitLab PR-Diffs, Kommentare & Review-Submission, Issue-Status-Toggle, einzelne CI-Job-Logs, Pipeline-Abbruch, `--token-env <VAR>` für PATs, erweiterte Worktree-Operations (`diff`, `merge` mit `no-ff`/`squash`/`ff-only`, `lock`/`unlock`).
  - **Cron-Automationen, Quality-Gate, Diff-Review, Code-Suche & MCP-Protokoll**: 5-Feld-**Cron-Scheduler** (`/automations`), `.agent/quality.json` (Merge/Override + `pnpm`/`yarn`/`bun`/`uv`/`poetry`), Diff-Review-Scopes (`working`/`staged`/`range:A..B`) + Inline-Ignore, Pure-Go Cross-Repo Code-Suche (`zenit-ops search`), **75 MCP-Tools**, Concurrent `ServeStdio` (`notifications/cancelled`), **5 MCP Resources** & native **Image Content Blocks**. Details siehe [docs/SUBAGENTS_MULTIPROJECT_DEVOPS_V114.md](docs/SUBAGENTS_MULTIPROJECT_DEVOPS_V114.md).

### 1. Vollständiger Git-Client (`v1.13.0+`, `/git-client` & `zenit-ops git`)
- **Komplettes Klonen & `git init` (auch ohne Workspace)**: Klone beliebige HTTPS-/SSH-URLs oder suche direkt in deinen konfigurierten GitHub-, GitHub-Enterprise- und Self-Hosted-GitLab-Instanzen — inkl. **visuellem Ordner-Browser** (`/api/fs/browse`), `--branch`, Shallow Clone (`--depth`), `--recurse-submodules`, In-Memory-PAT-Auth (`useTokenHttps` & automatischer SSH→PAT-Fallback) und optionalem **1-Klick als Workspace öffnen** sowie `git init` mit `.gitignore`-Vorlagen (`node`/`go`/`python`/`generic`), `README.md`, Initial-Commit und `origin`-Remote.
- **Split-View Staging, Hunk-Patches, Live-Diff & Commit-Composer**: Dateigenaues und **Hunk-/Patch-genaues Stagen / Unstagen / Verwerfen** (inkl. Untracked-Diff-Vorschau & Unborn-HEAD-Unterstützung), farbcodierter Unified-Diff-Viewer, Commit-Subject + Body, **`--amend`** und **1-Klick Commit & Push (Token)**.
- **Commit-Historie, Blame, Datei-Inspektor & Rewrite-Aktionen**: Durchsuchbarer Commit-Verlauf (`query`, `branch`, `author`), Commit-Details mit Dateistatistik (`+add`/`-del`) & Diff, **`git blame`** & Dateiversionen pro Commit (`FileAtCommit`) sowie **Cherry-Pick**, **Revert**, **Reset (`soft`/`mixed`/`hard`)**, **Branch ab Commit** und **Tag ab Commit**.
- **Branches, Merge, Rebase, 3-Wege-Konflikte, Stash, Remotes & Submodules**: Vollständiges Branch-Management (Create, Checkout, Merge `--no-ff`/`--squash`, Rebase, Umbenennen, Lokal- & Remote-Löschen mit Token), **3-Wege-Konflikteditor & Konflikt-Banner** bei aktivem Merge/Rebase/Cherry-Pick/Revert mit **Ours / Theirs / Base / Manuell speichern / Mit KI lösen / `--continue` / `--abort`** (inkl. korrigierter Rebase-Seitenzuordnung & Delete/Modify-Fallback), kompletter **Stash-Manager** (Save mit Untracked/Keep-Index, Diff, Apply, Pop, Drop), Remote-CRUD (`origin`, `upstream`), Submodule-Sync (`--init --recursive`) & Tag-Löschen (lokal + Remote).
- **CLI (`zenit-ops git`) & 4 Git-Client-MCP-Tools**: `zenit-ops git clone|init|status|stage|unstage|commit|log|show|branches|merge|rebase|cherry-pick|revert|stash|remotes` sowie `zenit_git_clone`, `zenit_git_changes`, `zenit_git_history`, `zenit_git_branch_stash`.

### 2. Komplette GitHub & GitLab Integration inkl. Custom Instances, Token-Pull/Push & Release-Publishing (`v1.11.0–v1.14.0`, `/git-forge`, `/releases` & `zenit-ops forge`)
- **GitHub.com, GitHub Enterprise Server & GitLab.com + Custom Self-Hosted GitLab**: Reines Go `net/http` (`internal/gitforge`) ohne externe CLI-Pflicht — unterstützt `github.com`, selbstgehostetes GitHub Enterprise (`<baseUrl>/api/v3`), `gitlab.com` sowie beliebige Self-Hosted GitLab-Instanzen (`<baseUrl>/api/v4`) inkl. verschachtelter Subgroups (`group/subgroup/repo`) & Subpath-Installationen, optionalem Self-Signed TLS (`insecureSkipVerify`), strikt maskierter, atomarer Token-Speicherung (`~/.zenit-ops/forges.json`, `0600`) sowie direkter **Umgebungsvariablen-Referenzierung (`--token-env <VAR>`)**.
- **Token-authentifiziertes Git Pull, Push, Fetch, Branches & Tags**:
  - Alle Pull-, Push-, Fetch- und Tag-Push-Operationen (sowohl im Tab **Git Sync (Pull & Push)** unter `/git-forge` als auch in **Git Studio** (`/git-client`), `/repos`, per REST, CLI und MCP) authentifizieren sich automatisch mit dem konfigurierten GitHub-/GitLab-PAT **rein über Prozess-Umgebungsvariablen** (`GIT_CONFIG_COUNT` mit strikt auf den Ziel-Host gescoped `http.<scheme>://<host>/.extraHeader`, `credential.helper=`, optional `http.<origin>/.sslVerify=false`) — der Token erscheint **niemals** in `.git/config` oder `/proc/<pid>/cmdline`, wird gegen strikte Host-Übereinstimmung (`instanceID` ↔ Ziel-URL) verifiziert und aus jeder Ausgabe/Fehlermeldung via `safeGitSubcmd` redigiert.
  - **SSH → PAT-HTTPS Fallback**: Selbst bei per SSH geklonten Repositories kann optional (oder automatisch bei SSH-Auth-Fehler) direkt über den hinterlegten GitHub-/GitLab-Token per HTTPS gepullt und gepusht werden.
  - Inkl. optionalem **Rebase / Autostash**, **Vorab-Commit vor dem Push**, **Upstream-Tracking (`-u`)**, **Tag-Push (`--tags`)**, **Branch-Wechsel / Branch-Erstellung** und **Schnell-Tagging**.
- **Release-Planung, Tags, Changelog & 1-Klick-Publishing (`/releases` & `/git-forge`)**:
  - **SemVer-Versionsvorschläge**: Automatische Berechnung von `Patch`, `Minor`, `Major`, `Pre-Release` und empfohlener Version anhand von Conventional Commits (inkl. `BREAKING CHANGE:`-Erkennung in Commit-Bodies, Feature-, Fix- & Security-Analyse).
  - **Conventional-Commits-Changelog & Compare-Links**: Gruppiert Commits sauber nach Breaking Changes, Features, Bugfixes, Sicherheit, Refactoring & Doku inkl. direktem GitHub- (`/compare/...`) bzw. GitLab-Compare-Link (`/-/compare/...`), 1-Klick-KI-Verfeinerung und atomarer, Symlink-sicherer `CHANGELOG.md`-Aktualisierung.
  - **1-Klick End-to-End Release-Pipeline**: Führt frei konfigurierbar alle Schritte am Stück aus — `CHANGELOG.md` idempotent aktualisieren → committen → Branch mit Token pushen → annotierten Git-Tag erstellen → Tag mit Token pushen → offizielles **GitHub Release / GitLab Release** (Draft / Pre-Release / Final) veröffentlichen — inkl. Schritt-für-Schritt-Status, Release-Checkliste und Vergleich lokaler Tags vs. veröffentlichter Remote-Releases.
- **Einheitliches DevOps-Cockpit (`/git-forge`)**: Instanzverwaltung + Live-Verbindungstest & Auto-Detection, **Pull Requests & Merge Requests** (inkl. File-Diffs, Kommentaren, Review-Submission `APPROVE`/`REQUEST_CHANGES`/`COMMENT` & Cross-Repo Linked PRs/MRs aus Multi-Repo-Pipelines), **Issues** (inkl. Open/Close-Toggle & 1-Klick „Mit KI lösen“), **CI/CD (GitHub Actions & GitLab CI)** inkl. einzelner Job-Logs, Pipeline-Abbruch, Retry & **„Mit KI debuggen“**, **Git Sync (Pull & Push)**, **Release-Planung & Changelog** sowie **Remote-Repos & 1-Klick-Klonen**.
- **CLI (`zenit-ops forge`) & 9 Forge-MCP-Tools**: Vollständige Steuerung über `zenit-ops forge list|add|remove|test|detect|issues|prs|ci|status|fetch|pull|push|tag|changelog|release [--json]` (inkl. `forge add --token-env <VAR>`) sowie `zenit_forge_instances`, `zenit_forge_issues`, `zenit_forge_prs`, `zenit_forge_pipelines`, `zenit_forge_releases`, `zenit_forge_repos`, `zenit_forge_git_sync`, `zenit_forge_changelog` und `zenit_forge_release_publish`.

### 3. Subagent- & Organisator-Agent-Architektur v2, Parallel-Swarm, Live-Observability & Auto-Healing (`v1.10.0–v1.14.0`)
- **Deklarative `.agent/agents/*.md`-Personas, 12-Spezialisten-Katalog & Guardrails**: Jede Subagent-Datei unterstützt strukturiertes YAML-Frontmatter (`name`, `title`, `category`, `role`/`tier`, `access`, `provider`, `model`, `effort`, `timeoutSec`, `maxTokens`, `allowedMcpTools`, `rules`, `tags`, `defaultPrompt`, `worktree`), wird im **Subagent-Studio (`/agents`)** verwaltet, zur Laufzeit in Runner & Pipeline geladen und mit gefilterten `.agent/rules/*.md`-Regeln sowie Read-Only-Guardrails (`--permission-mode plan` / `--sandbox read-only` + Post-Run Dirty-Check) injiziert.
- **Parallele Verzeichnis-Lanes & Parallel-Swarm-Spawner (`/agents`, `/mission-control`)**: Der Runner schlüsselt Ausführungslanes nach `(workspaceID, path)` — isolierte Worktrees und Multi-Repo-Layer laufen echt parallel (**Standard: 8, konfigurierbar bis zu 20 parallele Subagents** mit atomaren Concurrency-Slots, Worktree-Diff-Retention, Merge & sofortigem Cancel-Cleanup; steuerbar in `/agents`, `/mission-control`, per REST, CLI `zenit-ops agents` und über 7 Orchestrierungs-MCP-Tools).
- **Hybrid Organisator-Agent (`AutoPlan`), DAG-Fan-In, Auto-Healing & Live-Daten (`/pipelines`)**: Kombiniert deterministische **Zero-LLM Graph-Vorplanung**, Master-Dekomposition, deadlock-freie Fan-In-Barrieren (inkl. `dependsOn`-only & Diamond-Contract-Skip-Propagation), Aktivitäts-/Stall-Watchdog, Mid-Run `MaxCostUSD`-Budget-Stopp, direktes Weiterführen abgebrochener/fehlgeschlagener Läufe, Live-Observability-Stream (Echtzeit-Agent-Output + Worktree-Monitor), automatische `postHook`-Selbstheilung (inkl. `node_modules`-Symlinking, Process-Group-Isolation, transient Retry & Skip-Hook) sowie Panic-Recovery.
- **Provider-agnostisches Tier-Routing & Hierarchisches Tracing**: Automatisches Tier-Routing (`high` / `medium` / `low` / `fast`) über Antigravity, Claude Code, Codex CLI und Gemini CLI sowie `RunID`/`SpanID`/`ParentSpanID`/`Subagent`-Tracing im Event-Bus.

### 4. Herstellerunabhängiger `.agent/`-Standard & Automatische Migration (`v1.9.0+`)
- **Kanonisches `.agent/`- & `.agentignore`-Layout**: Alle Workspace-Agent-Artefakte (`.agent/rules/`, `.agent/agents/`, `.agent/mcp.json`, `.agent/arch-rules.json`, `.agent/quality.json`, `.agent/memory.md`, `.agent/HANDOFF.md`) sowie Ausschlussregeln (`.agentignore`) folgen dem einheitlichen, vendor-neutralen `.agent/`-Standard — vollständig kompatibel mit Antigravity, Codex CLI, Gemini CLI, Claude Code, Cursor & VS Code.
- **Automatische Migration beim Server-/Daemon-Start**: Beim Start von `zenit-ops` migriert `Store.MigrateAllWorkspaces()` bestehende Workspaces und Layer automatisch und **100 % nicht-destruktiv** von `.agents/` → `.agent/` und `.agentsignore` → `.agentignore`, bereinigt leere Legacy-Ordner und importiert vorhandene Alt-Regeln/Subagents/MCP-Server (z. B. aus `.claude/` oder `CLAUDE.md`) read-only nach `.agent/` — bestehende Zieldateien werden niemals überschrieben.
- **1-Klick-UI, CLI, REST & MCP**: Dry-Run-Vorschau und direkte Migration jederzeit über das **Auto-Migration-Panel in `/env-setup`**, im Terminal via **`zenit-ops migrate-agent [pfad] [--dry-run] [--no-claude] [--keep-legacy]`**, per REST (`POST /api/workspaces/{id}/agent/migrate`) oder direkt für AI-Agenten über das MCP-Tool **`zenit_migrate_agent`**.

### 5. Code Knowledge Graph Engine v5+: API-Verbindungen, Multi-Projekt-Graph, Autonomous Pipeline, Agent Brief, Similarity, Diff, Refactor & GQL (`/graph`)
- **API-Verbindungen-Explorer (`/graph?tab=api`, `zenit-ops graph-api` & `zenit_graph_api_connections`)**: Endpunkt-für-Endpunkt-Analyse aller Frontend↔Backend-HTTP-Aufrufe inkl. Methoden-Mismatches, Backend- vs. Frontend-Query-Parametern, Request-/Response-Typ-Inferenz, Domain-Gruppierung, interaktivem **3-Tier-Flow-Subgraph** und föderiertem Cross-Repo-Modus (mit `--strict` als CI-Gate).
- **Multi-Projekt- & Multi-Workspace-Graph (`/graph?tab=multi-project`, `zenit-ops graph-federated` & `zenit_graph_federated`)**: Kombiniert Multi-Layer-Solutions oder beliebige registrierte Workspaces zu einem gemeinsamen Code-Graph inkl. Projekt-Abhängigkeitsmatrix, Cross-Project-API-/Import-Links, Unified-Health-Bewertung und **Cross-Projekt Blast-Radius-Simulation** (`SimulateFederatedImpact`).
- **Autonomous Background Pipeline (0 LLM-Calls)**: Jeder Background-Intel-Sweep (`Engine.StartBackgroundIntelLoop`, leerlauffrei) führt automatisch vier kontinuierliche Automationsstufen aus: **Auto-Duplicate Clone Alerts**, **Auto-History-Snapshots** (`.zenit-graph/history.jsonl`), **Auto-Refresh von `.zenit-graph/agent-brief.md`** sowie **automatisches idempotentes Graph-to-Memory LTM-Learning** (`source: "codegraph-auto"` in `internal/memory/Store` + `.agent/memory.md`).
- **Token-Budgeted Agent Brief (`graph-brief`, `zenit_graph_brief` & `GET /api/workspaces/{id}/graph/brief`)**: Destilliert den gesamten Code Knowledge Graph mit **0 LLM-Calls** in ein kompaktes Markdown-Orientierungs-Briefing (~500–800 Tokens Standard) inkl. Architektur-Health (`A–F`), Modularity $Q$, API-Contract-Coverage, Top-God-Nodes, wichtigsten Subsystemen, aktiven Warnungen und empfohlenen MCP-Tools — optional atomar persistiert in **`.zenit-graph/agent-brief.md`** (und direkt als MCP Resource `zenit://workspace/agent-brief` abrufbar).
- **Semantische Code-Ähnlichkeit & Clone-Radar (`graph-similar` — 0 LLM-Calls)**: Pure-Go **TF-IDF + 5-Gramm FNV-1a Token-Shingles** mit **Inverted-Index Upper-Bound Pruning** finden semantisch verwandte Dateien sowie Copy-Paste-/Near-Duplicate-Clones inkl. Schweregrad & Refactoring-Empfehlung.
- **In-Memory Git-Ref Architektur-Diff (`graph-diff`)**: Vergleicht den Workspace per `git show <ref>:<file>` gegen beliebige Git-Refs (`HEAD~1`, `main`, Release-Tags) **ohne Working-Tree-Checkout** und liefert Symbol-, Import-, Komplexitäts-, Zyklus- und API-Routen-Deltas samt Risiko-Score.
- **Symbol-Level Refactor-Vorschau, Graph-to-Memory Auto-Learning & Live Benchmark (`graph-bench`)**: Schreibfreie Word-Boundary-Referenzkarte mit **Namenskonflikt-Detektor**, zeilenweiser Dry-Run-Umbenennung, Blast-Radius & empfohlenen Tests; idempotente **Graph-to-Memory Upserts** (`source: "codegraph-auto"`) in `internal/memory/Store`; sowie **Live Performance Benchmark** (Cold vs. Warm Incremental Build, Speedup, Cache-Hit-Rate, µs-Latenzen & Note `S–C`).
- **GQL-Lite Structured Graph Query Language (`graph-query` — µs-Queries)**: Filtert Knoten & induzierte Kanten in Mikrosekunden über den Hot `GraphIndex` (`kind:`, `lang:`, `subsystem:`, `degree:>N`, `pagerank:`, `complexity:`, `commits:`, `has:`/`!has:`, `calls:`, `called_by:`, `cycle:`, `orphan:`, `hotspot:`, `sort:`, `limit:`) inkl. **8 kuratierter Schnell-Presets** und Canvas-Hervorhebung.
- **Frontend↔Backend API Contract Drift Radar (`graph-contracts`), Zero-LLM 5-Phasen-Planer (`graph-plan`) & Multi-Path Call-Chain Tracer**: Gleicht Frontend-TS/JS-API-Calls gegen Backend-Routen ab (`--strict` CI-Gate), erstellt deterministische 5-Phasen-Ausführungspläne (`types_contracts` → `backend_domain` → `backend_api` → `frontend_ui` → `verification`) und verfolgt **bis zu 5 distinkte Call-Chains** mit Mermaid-Export.
- **Multi-Core Inkrementeller Parser, Hot `GraphIndex` (<0,1 ms) & Startup Pre-Warm (0 LLM-Calls)**: Parst Go-ASTs (inkl. Generics, Struct-Field-Typinferenz & `go.work`-Multi-Module), TypeScript/Angular (inkl. `tsconfig.json` `baseUrl`/`paths`- & JSONC-Auflösung), JS, Python, Rust, Routen & Schemas parallel über alle CPU-Kerne mit `.zenit-graph/cache.json`-Cache, Deep Call-Graph (`CALLS`, `INJECTS`, `USES_TYPE`, `TESTS`), `<0,1 ms` BM25+PageRank-Suche und automatischem **Startup Pre-Warm**.
- **Architektur-Guardrails (`graph-guard`), Emergente Communities, Verlauf/Drift, Blast-Radius (`graph-impact`) & Smart Context Packer (`graph-pack`)**: Deklarative Regeln in `.agent/arch-rules.json` (+ CI `--strict` Gate), LPAm-Communities (Modularity $Q$, Bridge-Nodes & Misplaced File Detector), `.zenit-graph/history.jsonl`-Drift-Verlauf, K-Hop Subgraphen, Mermaid-/DOT-/Markdown-Export, PageRank, Tarjan SCC Zyklen, Git-Churn-Hotspots, Live-Git-Diff-Impact und Token-budgetiertes Packing (70–90 % Token-Ersparnis). Details siehe [docs/CODE_GRAPH_ENGINE.md](docs/CODE_GRAPH_ENGINE.md).

### 6. API Endpoint Studio, Browser A11y/Perf Audits & Team-Blueprints
- **API Endpoint Studio (`/api-studio`)**: Statische Auto-Route-Discovery über alle Repos/Layer (**Go `net/http`/Gin/Echo/Chi inkl. Router-Präfixen, Express, NestJS, FastAPI, Flask & OpenAPI**), persistente **API-Environments** (`{{VAR}}`-Interpolation, Auth-Profile, `.env`-Fallback & automatische Secret-Maskierung), **cURL-Export**, integrierter Live-HTTP-Runner mit **Assertions** (`status_eq`, `status_2xx`, `body_contains`, `json_field_eq`, `latency_lt_ms`, `header_exists` u. a.), automatischer Secret-Redaction (`[REDACTED]`), Cross-Host-Redirect-Auth-Stripping und **1-Klick KI-Debug** inkl. Handler-Datei & Zeilennummer.
- **Browser Accessibility, Performance & DOM-Hygiene Audits (`/browser` & `zenit-ops audit`)**: Lighthouse-inspirierte Live-Audits im Headless-Chromium mit Scores (`0–100`), Note **A–F**, Performance-KPIs (`TTFB`, `DOMContentLoaded`, `Load`, `DOM-Knoten`, fehlende Alt-Texte, unbeschriftete Controls, doppelte IDs), exakten CSS-Selektor-Findings, CI-Gate (`zenit-ops audit <url> --min-score <N> --strict --json`) und **1-Klick „Audit-Probleme mit KI beheben“**.
- **100 % Secret-freie Team-Blueprints (`/cockpit`)**: Exportiert Workspace-Metadaten, Policies, gepinnte ADRs/Memory, Custom-Services, deduplizierte/redigierte API-Requests und relative Multi-Repo-Layer-Strukturen als portables JSON (`zenit-ops-blueprint/v1`) garantiert ohne Tokens/Keys/`.env` — inklusive selektivem Import und risikofreiem **Trockenlauf (Dry-Run)**. Details siehe [docs/API_STUDIO_AUDITS.md](docs/API_STUDIO_AUDITS.md).

### 7. Closed-Loop DevStack, Docker Quick-Ops & EnvVault (`/services` & `zenit-ops env-check`)
- **Auto-Discovery & Process Manager**: Erkennt Frontend-, Backend-, Monorepo-Subdir-, Datenbank- und Worker-Dienste automatisch (inkl. Multi-Repo-Layer & eigener Custom-Services), startet/stoppt/restartet Dienste einzeln oder gesamt (saubere Prozessgruppen), überwacht HTTP-Health/Latenz und warnt im **Port-Radar** vor Port-Konflikten.
- **Live Logs & 1-Klick KI-Debug**: Strukturiertes `stdout`/`stderr`-Streaming mit Error-/Warn-Zählern und 1-Klick-Übergabe abgestürzter Services inkl. fokussiertem Log-Kontext an einen KI-Debug-Agenten in `/mission-control`.
- **Docker & Compose Quick-Ops**: Zeigt Docker-Daemon-/Compose-v2-Status, steuert Container (**`start`, `stop`, `restart`, `rm`, `exec`, Secret-redigiertes `inspect`, Live-`stats` & Live-Logs**) und erkannte Compose-Stacks (Tiefe-2-Discovery inkl. Override-Dateien: `up`, `down`, `restart`, `ps` u. v. m.).
- **`.env` & Secret Hygiene (EnvVault)**: Strikt maskierte Per-Layer-Ansicht inkl. Multiline-Parsing, Variable setzen/löschen, Soll-/Ist-Abgleich gegen `.env.example`/`.env.template`/`.env.dist`, **`sync-example`** (exportiert garantiert nur Schlüsselnamen ohne Secrets), Health-Score (0–100 %), `.gitignore`- & **`git ls-files`-Schutz** (verhindert Schreiben von Secrets in Git-getrackte Dateien), erweiterter **Secret Leak Radar** und CI-Gate via `zenit-ops env-check [pfad] [--sync] [--strict] [--json]`. Details siehe [docs/DEVSTACK_WORKTREES.md](docs/DEVSTACK_WORKTREES.md).

### 8. Parallele Git Worktree Sandboxes (`/worktrees` & `zenit-ops worktree`)
- **Isolierte Agenten-Sandboxes**: Erstellt dedizierte Git Worktrees auf eigenen Branches (Standard `agent/<name>`) pro Repository oder Multi-Repo-Layer — mehrere KI-Agenten arbeiten parallel ohne den Main-Branch zu verschmutzen.
- **Kompletter Sandbox-Lifecycle**: Status-Badges (`Main`, `Managed`, `Detached`, `Locked`, Dirty/Untracked, Ahead/Behind), integrierter **Diff- & Stat-Viewer** (inkl. Base-Branch + Uncommitted + Untracked-Preview), Inline-**Agent starten** direkt im Worktree, 1-Klick **In Main mergen** (Strategien `no-ff`, `squash`, `ff-only`, optional `--delete-after-merge` & `--delete-branch`), **Lock / Unlock**, geschütztes **Entfernen** (optional `--force` / `--delete-branch`) und **Prune** — vollständig verfügbar per UI, CLI (`zenit-ops worktree list|create|diff|merge|remove|prune`) und MCP (`zenit_worktree_manage`).

### 9. KI-Umgebungs-Architekt, `.agent/` Auto-Migration, Live MCP Prober & Tool-Playground (`/env-setup` & `zenit-ops init-ai`)
- **1-Klick Auto-Migration auf `.agent/`**: Direkt im Kopfbereich von `/env-setup` lassen sich bestehende `.agents/`-Ordner, `.agentsignore` und optionale Legacy-Konfigurationen per **Dry-Run** prüfen und mit 1 Klick nicht-destruktiv in den generischen `.agent/`-Standard überführen.
- **2-stufiger Einrichtungs-Workflow**:
  1. **Stufe 1 (Deterministisch, 0 LLM-Calls, Dry-Run-fähig):** Analysiert beliebige Single- oder Multi-Repo-Projekte per **Deep Stack Fingerprinting** (Angular, React, Next.js, Vue, Svelte, Go, Node/TS, Python, Rust, PostgreSQL/SQLite/Mongo/Redis, Docker/Kubernetes, Playwright + eigene Projekt-Hinweise & Stack-Overrides).
  2. **Stufe 2 (Autonomer `env-architect`-Agent auf `gemini-4-neon`):** Inspiziert optional das reale Repository inkl. Code Knowledge Graph und verfeinert `AGENTS.md`, `CONTRACTS.md`, Stack-Regeln, Subagents und Langzeit-Speicher-ADRs gezielt auf das Projektziel.
- **Kuratierter 12-Server-MCP-Katalog + Custom-MCPs**: Empfiehlt und konfiguriert automatisch passende MCP-Server (`zenit-ops` **96-Tool-Core + Prompts**, `@angular/cli mcp`, `context7`, `playwright`, `github`, `postgres`, `sqlite`, `docker`, `kubernetes`, `sequential-thinking`, `fetch`, `filesystem`) sowie eigene `stdio`-/`http`-Server inkl. Live-Vorschau.
- **Live MCP Prober & Interaktiver Tool-Playground**: Testet konfigurierte MCP-Server real per JSON-RPC-2.0-Handshake (`initialize` + `tools/list`) inkl. Latenz, Protokollversion und entdeckten Tools (auch via `zenit-ops mcp-probe` inkl. Layer-Support) und erlaubt den direkten Live-Aufruf aller **96 nativen MCP-Tools** mit JSON-Argumenten und Laufzeitmessung.
- **Sicheres Multi-Client-Merging ohne Überschreiben**: Schreibt und mergt nicht-destruktiv in bis zu **7 Client-Ziele** (`.agent/mcp.json`, Cursor `.cursor/mcp.json`, VS Code `.vscode/mcp.json`, `.mcp.json`, Antigravity `~/.gemini/antigravity/mcp_config.json`, Gemini CLI `~/.gemini/settings.json`, Codex `~/.codex/config.toml`) unter striktem Schutz sensibler System- & Geheimnispfade (`.env`, `.git/`). Details siehe [docs/AI_ENVIRONMENT_ARCHITECT.md](docs/AI_ENVIRONMENT_ARCHITECT.md).

### 10. Multi-Provider AI Orchestration & Smart Routing
- **Google Antigravity (`agy -p`)**: Live-Erkennung installierter Modelle via `agy models` (kombiniert mit kuratierten Metadaten), **Gemini 4 Neon + Hydrogen Smart Routing** und automatische **Retry-Eskalation**:
  - Planner-/Architektur-/QA-Rollen (`backend`, `ui-lib`, `architect`, `api`, `infra`, `qa-browser`, `qa`, `e2e`) laufen standardmäßig auf `gemini-4-neon` (`high`) und eskalieren bei Retries automatisch auf `gemini-4-neon-xhigh`.
  - Execution-Rollen (`frontend`, `daemon`, `worker`, `service`, `cli`, `docs`, `tests`) laufen ~4× quota-effizienter auf `gemini-4-hydrogen` (`high`) und eskalieren bei Retries auf `gemini-4-neon` (`high`).
- **Weitere Provider**: **Claude Code** (`claude --output-format stream-json`), **OpenAI Codex CLI** (`codex`), **Gemini CLI** (`gemini`) sowie beliebige **Custom CLIs** — jederzeit pro Workspace, Session, Subagent oder Pipeline-Layer umschaltbar.

### 11. Multi-Repo Solutions, 1-Klick-Express-Onboarding & Steuerer-Hub (`/setup`, `/pipelines`)
- **1-Klick-Express-Setup (`v1.14.2`)**: Der lokale Repo-Scanner gruppiert Geschwister-Repositories im selben Elternordner (z. B. `~/projects/{backend,frontend,daemon,ui-lib}`) automatisch inkl. Rollen-Erkennung (`backend`, `frontend`, `daemon`, `ui-lib`). Direkt auf `/cockpit` oder `/setup` reicht **1 Klick**, um Steuerer-Hub, `.agent/` Harness, CodeGraph, Auto-MCP (für alle installierten AI-CLIs) und empfohlene Spezialisten-Subagents parallel einzurichten.
- **Steuerer-Hub (Hub-and-Spoke-Orchestrierung, `v1.14.1`)**: 1-Klick-Preset **„Steuerer-Hub (Steuerer → 4 isolierte Repos)“** mit einem zentralen Read-Only-Steuerer (`role: orchestrator`), der Aufgaben dynamisch per JSON-Plan an `backend`, `frontend`, `daemon` und `ui-lib` verteilt, irrelevante Repos überspringt und jede Cross-Repo-Abstimmung vermittelt — bei strikter Repo-Isolation (keine direkte Repo-zu-Repo-Kommunikation außer `frontend ↔ ui-lib`).
- Verbinde beliebig viele Git-Repositories zu einer zusammenhängenden **Multi-Repo Solution** (z. B. **Steuerer-Hub**, **4-Agenten-Preset** `Backend → Frontend + Daemon ↔ UI-Lib` + optionaler **5. Agent `qa-browser`** für automatische Browser-QA + skalierbare Worker).
- **Isolierte Git Worktrees**: Jeder Pipeline-Layer arbeitet auf seinem eigenen Branch & Worktree (`~/.zenit-ops/worktrees/<run-id>/`) ohne Konflikte im Haupt-Checkout.
- **API-Contract-Diff-Gating**: Downstream-Layer (`frontend`, `daemon`) werden optional nur dann ausgelöst, wenn definierte Contract-/API-Dateien (`CONTRACTS.md`, `watchPatterns`) tatsächlich geändert wurden — inklusive deadlock-freier Diamond-Skip-Propagation.
- **Human-in-the-Loop Q&A & Approval-Gates**: Explizite Freigaben für geschützte Upstream-Repos (z. B. `ui-lib`, auch bei parallelem Fan-Out) sowie strukturierte Rückfragen bei `BLOCKED`-Agenten.
- **Cross-Repo Diff Review & 1-Klick Linked PRs**: Einheitliche Diff-Prüfung über alle geänderten Repositories eines Pipeline-Laufs und verknüpfte Pull-/Merge-Requests über GitHub/GitLab Forge.

### 12. Eingebauter CDP-Browser, A11y/Perf Audits & Autonome Browser-QA-Agenten (`/browser`)
- Direkte Steuerung eines lokal installierten **Headless Chrome / Chromium / Edge / Brave** über das Chrome DevTools Protocol (CDP, optional per `ZENIT_BROWSER_BIN` steuerbar): Navigate, kompakter DOM-Snapshot, Click, Type, **PressKey**, **Hover**, **SelectOption**, JavaScript-Eval, Viewport-Wechsel, PNG-Screenshots (mit automatischem Pruning auf die neuesten 100 Dateien) sowie Live-Sammlung von Konsolenfehlern, JS-Exceptions und HTTP-4xx/5xx-Netzwerkfehlern inkl. **Response-Body-Capture**.
- **Persistente deklarative E2E-Szenarien (`~/.zenit-ops/browser-scenarios/<ws>.json`)**: 3 fertige Presets (`smoke`, `responsive`, `ui`) plus persistenter Szenario-CRUD & Schritt-Editor (`navigate`, `wait`, `click`, `type`, `press_key`, `hover`, `select_option`, `assert_text`, `assert_selector`, `assert_url`, `assert_not_visible`, `assert_no_console_errors`, `assert_no_network_errors`, `screenshot`, `eval`, `viewport`) mit persistenter Laufhistorie (ohne aufgeblähte Base64-Blobs im JSON).
- **A11y, Performance & DOM-Hygiene Audits**: Bewertet Barrierefreiheit (ignoriert versteckte Elemente & prüft echte Accessible Names statt Placeholder), TTFB/Load-Zeiten und DOM-Hygiene mit Note `A–F`, zeigt exakte CSS-Selektoren pro Befund und startet per 1 Klick die KI-Behebung in `/mission-control`.
- **Autonomer `qa-browser`-Agent**: Closed-Loop-Workflow (**Testen → Code-Fix → Live-Re-Verifikation**). Startbar über `/browser` (inkl. optionalem Vorab-Smoke-Test und 1-Klick-Übernahme fehlgeschlagener E2E-Schritte) oder als 5. Layer in Multi-Repo-Pipelines.

### 13. Nativer MCP-Server (`zenit-ops mcp` — 96 Live-Tools, MCP Prompts, Resources & Image Content Blocks)
- Implementiert das **Model Context Protocol (JSON-RPC 2.0 über Stdio)** ohne externe Laufzeitabhängigkeiten und macht Zenit Ops direkt für externe AI-Clients nutzbar:
  - **Protokoll-Upgrades (`v1.14.0–v1.19.0`)**:
    - **Native MCP Prompts (`prompts/list`, `prompts/get`)**: Stellt kuratierte Built-in-Vorlagen (inkl. Steuerer-Hub-Presets) und gespeicherte `DXStore`-Templates direkt als parametrisierbare MCP-Prompts mit Platzhalter-Substitution bereit.
    - **Dynamische Daemon-Port-Erkennung**: Erkennt benutzerdefinierte lokale Daemon-Ports automatisch aus `~/.zenit-ops/daemon.json` für Live-Abfragen und fällt bei gestopptem Daemon sauber lokal zurück.
    - **Concurrent `ServeStdio` & `notifications/cancelled`**: Bis zu **16 parallele Tool-Calls** gleichzeitig mit Mutex-serialisierten `stdout`-Writes und echter In-Flight-Context-Stornierung per `notifications/cancelled`.
    - **5 native MCP Resources (`resources/list`, `resources/read`)**: Direkter, Symlink-geschützter Zugriff auf **`zenit://workspace/agents-md`**, **`zenit://workspace/agent-brief`**, **`zenit://workspace/handoff`**, **`zenit://workspace/memory`** und **`zenit://workspace/contracts`** (inkl. automatischem Engine-/Store-Fallback).
    - **Native Image Content Blocks (`type: "image"`, `mimeType: "image/png"`)**: Browser-Screenshots (`zenit_browser_screenshot` & QA-Tools) werden als native MCP-Bildblöcke statt als Base64-Text-Blobs geliefert.
  - **3 neue Self-Improvement-Tools in `v1.19.0`** (damals **80 Live-Tools**, aktuell **96 Live-Tools gesamt**):
    - **`zenit_self_status`**, **`zenit_self_verify`**, **`zenit_self_promote`**
  - **Alle 96 Tools nach Kategorie**:
    - **3 Self-Improvement-Tools**: **`zenit_self_status`**, **`zenit_self_verify`**, **`zenit_self_promote`**
    - **3 Autopilot- & Goal-Tools**: `zenit_goal_create`, `zenit_goal_status`, `zenit_autopilot_control`
    - **4 Environments- & DB-Studio-Tools**: `zenit_env_list`, `zenit_env_context`, `zenit_env_knowledge`, `zenit_env_db_query`
    - **3 Kubernetes-over-SSH-Tools**: `zenit_k8s_nodes`, `zenit_k8s_exec`, `zenit_k8s_create_namespace`
    - **4 Git-Client-Tools**: `zenit_git_clone`, `zenit_git_changes`, `zenit_git_history`, `zenit_git_branch_stash`
    - **10 GitHub & GitLab Forge-, Sync- & Release-Tools (inkl. Custom Instances)**: `zenit_forge_instances`, `zenit_forge_issues`, `zenit_forge_prs`, `zenit_forge_pipelines`, `zenit_forge_releases`, `zenit_forge_repos`, `zenit_forge_git_sync`, `zenit_forge_changelog`, `zenit_forge_release_publish`, `zenit_release_plan`
    - **13 Subagent- & Pipeline-Orchestrierungs-Tools**: `zenit_agents_list`, `zenit_subagents_manage`, `zenit_subagent_spawn`, `zenit_subagent_status`, `zenit_subagent_result`, `zenit_subagent_cancel`, `zenit_pipeline_start`, `zenit_pipeline_status`, `zenit_pipeline_approve`, `zenit_pipeline_respond`, `zenit_pipeline_retry`, `zenit_pipeline_create_prs`, `zenit_pipeline_artifacts`
    - **27 Code-Graph-Tools (4 Core + 6 Engine v2 + 5 Engine v3 + 5 Engine v4 + 5 Engine v5/Brief + 2 API-Verbindungen/Multi-Projekt)**: `zenit_graph_query`, `zenit_graph_path`, `zenit_graph_explain`, `zenit_graph_report`, `zenit_graph_impact`, `zenit_graph_diff_impact`, `zenit_graph_context_pack`, `zenit_graph_analytics`, `zenit_graph_symbol`, `zenit_graph_hotspots`, `zenit_graph_subgraph`, `zenit_graph_arch_check`, `zenit_graph_communities`, `zenit_graph_history`, `zenit_graph_export`, `zenit_graph_gql`, `zenit_graph_contracts`, `zenit_graph_plan`, `zenit_graph_alerts`, `zenit_graph_callchain`, `zenit_graph_similar`, `zenit_graph_git_diff`, `zenit_graph_refactor_preview`, `zenit_graph_benchmark`, `zenit_graph_brief`, `zenit_graph_api_connections`, `zenit_graph_federated`
    - **4 Qualitäts-Gate-, Diff-Review- & Such-Tools**: `zenit_quality_run`, `zenit_diff_review`, `zenit_code_search`, `zenit_global_search`
    - **2 Langzeit-Speicher-Tools**: `zenit_memory_search`, `zenit_memory_save`
    - **1 Handoff-Tool**: `zenit_handoff_latest`
    - **2 Task-Board-Tools**: `zenit_tasks_list`, `zenit_task_update`
    - **9 Live-Browser-, QA- & Audit-Tools**: `zenit_browser_navigate`, `zenit_browser_dom`, `zenit_browser_click`, `zenit_browser_type`, `zenit_browser_eval`, `zenit_browser_screenshot`, `zenit_browser_console`, `zenit_browser_test`, `zenit_browser_audit`
    - **3 KI-Umgebungs-Architekt- & Migrations-Tools**: `zenit_env_analyze`, `zenit_env_status`, `zenit_migrate_agent`
    - **6 DevStack-, Worktree- & EnvVault-Tools**: `zenit_service_list`, `zenit_service_logs`, `zenit_worktree_list`, `zenit_worktree_create`, `zenit_worktree_manage`, `zenit_env_check`
    - **2 API-Studio-Tools**: `zenit_api_routes`, `zenit_api_request`
- Automatische Provisionierung in bis zu 7 Clients über `/env-setup` & `zenit-ops init-ai`, Live-Handshake-Check über `/env-setup` & `zenit-ops mcp-probe` sowie Copy-Paste-Snippets für **Antigravity, Claude Code, Codex, Gemini CLI & Cursor** per `zenit-ops mcp-config` und in `/providers`. Details siehe [docs/SUBAGENTS_MULTIPROJECT_DEVOPS_V114.md](docs/SUBAGENTS_MULTIPROJECT_DEVOPS_V114.md), [docs/CODE_GRAPH_ENGINE.md](docs/CODE_GRAPH_ENGINE.md), [docs/API_STUDIO_AUDITS.md](docs/API_STUDIO_AUDITS.md), [docs/DEVSTACK_WORKTREES.md](docs/DEVSTACK_WORKTREES.md), [docs/AI_ENVIRONMENT_ARCHITECT.md](docs/AI_ENVIRONMENT_ARCHITECT.md) und [docs/ANTIGRAVITY_MCP_BROWSER.md](docs/ANTIGRAVITY_MCP_BROWSER.md).

### 14. Context-Guard, Handoff-System & Token-Attribution (`/mission-control`, `/telemetry`)
- **Live-Kontext-Druck-Monitor**: Überwacht den aktuellen Token-Verbrauch gegen das praxisnahe Arbeitsfenster des jeweiligen Modells (Warnung ab 65 %, Handoff-Empfehlung ab 75 %, kritisch ab 80 %).
- **Automatischer Sicherheits-Handoff ab 80 %**: Erstellt automatisch (mit 10-Minuten-Cooldown und striktem Read-Only-Schutz) ein kompaktes Session-Handoff inkl. Git-Status & Graph-Hotspots, synchronisiert `.agent/HANDOFF.md` und erlaubt nahtloses Fortsetzen in einer frischen Session.
- **Live-Kontext-Vorschau mit Toggles**: Vor dem Absenden eines Prompts lassen sich Kontext-Module (Policies, Langzeit-Speicher, Code-Graph, SSH-Kontext) gezielt zuschalten oder abwählen inkl. Token-Vorschau.
- **Token-Attribution & verlustfreie Daily Rollups („Wofür wurden Tokens verbraucht?“)**: Aufschlüsselung nach Zweck (Pipeline, Chat, Verifier, Autofix etc.), Agent/Layer, Workspace und Top-Runs — ergänzt durch Tages-/Wochen-Budgets mit automatischem Budget-Wächter und dauerhaften **`usage_rollups.json`-Tagesaggregaten**, sodass Budgets auch bei intensiver Multi-Agent-Nutzung niemals zu niedrig rechnen.

### 15. Tages-Cockpit, Cron-Automationen, Qualitäts-Gate, Diff-Reviewer & DevOps
- **Tages-Cockpit (`/cockpit`)**: Kompakte Startansicht mit aktiven Workspaces, Schnellstarts, Multi-Repo-Readiness, Qualitäts-Checks, **Team-Blueprint Export & Import** und Command-Palette (`Ctrl+K`).
- **Cron- & Hintergrund-Automationen (`/automations`)**: Zeitgesteuerte Jobs mit vollwertigem **5-Feld-Cron-Parser** (`internal/scheduler/cron.go`) sowie Intervall-Zeitplänen (Graph-Refresh, Quality-Gate, Handoffs, Agent-Runs) über den eingebauten Go-Scheduler.
- **Qualitäts-Gate & 1-Klick AI-Autofix (`/repos`, `zenit-ops quality` & `zenit_quality_run`)**: Automatische Stack- & Package-Manager-Erkennung (Go, Angular, Node/`npm`/`pnpm`/`yarn`/`bun`, nested `frontend/`/`apps/*`, Rust, Python/`.venv`/`uv`/`poetry`), konfigurierbare **`.agent/quality.json`** (Merge- oder Override-Modus), Cross-Repo Build-/Test-Prüfung mit Process-Group-Cleanup und 1-Klick-Autofix-Übergabe bei Fehlern.
- **Scope-basierter Diff- & Secret-Scanner (`/repos`, `zenit-ops review` & `zenit_diff_review`)**: Prüft Working-Tree (`working`), Staged-Index (`staged`) oder beliebige Commit-Bereiche (`range:<refA>..<refB>`) inkl. untracked Dateien auf erweiterte Secret-Muster, geschützte Pfade, Debug-Reste & große Dateien (inkl. Inline-Ignore & optionalem KI-Diff-Review).
- **Projekt-Skript-Runner (`/repos`)**: Erkennt `package.json`- (inkl. nested Monorepo-Paketen), Python- und `Makefile`-Skripte und führt sie mit sicherem `.env`-Overlay, bounded Output-Puffer und Process-Group-Cleanup direkt mit Live-Output aus.
- **Wissen & Organisation**: Kanban-Task-Board (`/tasks`), Langzeit-Speicher für ADRs/Konventionen/Gotchas/API-Contracts (`/memory`, beide mit Multi-Prozess-Lockfiles), Pure-Go Cross-Repo Code-Suche & TODO-Scanner (`/code`, `zenit-ops search`, `zenit_code_search`), Regeln & Policy-Presets (`/rules`).
- **DevOps-Module**:
  - **SSH (`/ssh`)**: Key-only `hosts.json`, lokaler SSH Key Vault, **`SSH_AUTH_SOCK`-(`ssh-agent`)-Unterstützung**, kontrollierter **Host-Key-Reset**, SSH-Gruppen für Workspaces/Agent-SSH-Exec und WebSocket-PTY-Terminal.
  - **Kubernetes (`/kubernetes`)**: Multi-Kubeconfig-Support, Kontext-Wechsel, Workloads-Inspektor, `describe`, YAML-Ansicht, erweiterte Pod-Logs (`container`, `previous`, `tail`), `rollout restart`, `scale`, Pod-Löschen und 1-Klick AI-Debug.
  - **GitHub, GitLab & Releases (`/git-forge`, `/releases`, `/repos`)**: Issues, PRs/MRs inkl. Diffs & Reviews, CI-Run-/Job-Log-Analyse (inkl. AI-Debug), Release-Planer mit Tags, Conventional-Commits-Changelog, Checklisten und 1-Klick-Publishing.

---

## Architektur (`v1.15.0`)

```text
+------------------------------------------------------------------------------+
|  Angular 22 + @zenit-hosting/zenit-ui (ZTheme: Dark/Light/Contrast/Accent,   |
|  PWA, Ctrl+J Quick-Launch, Ctrl+K Live-Search, g-Chords, Attention-Bar)      |
|  Topbar-Workspace-/Provider-Switcher, In-App-Notification-Center, WS→SSE     |
|  28 Angular-Routen (4 einklappbare Gruppen + /setup Wizard + Redirects       |
|  /git-studio → /git-client & /subagents → /agents):                          |
|  Steuerzentrale: /cockpit | /mission-control | /agents | /pipelines | /tasks |
|                  /goals | /chats | /self-dev | /automations (+ /setup)       |
|  Arch. & Wissen: /graph (?tab=api, ?tab=multi-project) | /memory | /code     |
|                  /rules | /env-setup | /telemetry                            |
|  Git & Releases: /git-client | /git-forge | /worktrees | /releases | /repos  |
|  DevOps & Infra: /environments | /services | /api-studio | /browser |        |
|                  /kubernetes | /ssh | /providers (Doctor & Theme Studio)     |
+--------------------------------------+---------------------------------------+
                                       | REST / WebSocket / SSE (Lokal / LAN-Token)
                                       v
+------------------------------------------------------------------------------+
|  Go Single Binary (cmd/zenit-ops + //go:embed internal/webui/dist)           |
|  43 Go-Pakete unter internal/ (44 gesamt inkl. cmd/zenit-ops):               |
|                                                                              |
|  [Core, API, Embed & CLI]                                                    |
|  - internal/server/      Auth-/Rate-Limit-/CORS-/CSRF-/MaxBytes-Middleware,  |
|                          X-Forwarded-Proto/ZENIT_TRUST_PROXY, REST, /search, |
|                          WS/SSE (Last-Event-ID & Filter), Desktop-Launcher   |
|  - internal/webui/       //go:embed des Angular-Production-Builds            |
|  - internal/cli/         CLI-Subcommands (status, quickstart, completion,    |
|                          watch, daemon, version, doctor --json, git, forge,  |
|                          init-ai, migrate-agent, agents, quality, review,    |
|                          search, env-check, worktree, mcp-probe, graph*,     |
|                          optimize, handoff, api-routes, audit, mcp,          |
|                          mcp-config, help)                                   |
|  - internal/doctor/      Parallele Systemdiagnose (Toolchain, AI-CLIs,       |
|                          Forge, Daemon & Workspaces) für WebUI & CLI         |
|  - internal/bus/         Race-sicherer Event-Bus, SSE Replay/Filter,         |
|                          5-MiB-JSONL-Rotation & Run-/Span-Tracing            |
|  - internal/config/      Atomare config.json, DXStore (Templates/Favorites/  |
|                          Recents), Solutions, Harness, 12 Subagents & Migr.  |
|  - internal/daemon/      Hintergrund-Daemon, daemon.json, PID/Logs, Autostart|
|  - internal/updater/     Fail-closed SHA256- & SemVer-2.0.0-Release-Updater  |
|                                                                              |
|  [AI-Orchestrierung, Environment Architect, MCP & Browser-QA]                |
|  - internal/envarch/     Deep Stack Fingerprinting, 12-MCP-Katalog,          |
|                          Multi-Client-Merger (7 Clients) & env-architect     |
|  - internal/providers/   Antigravity (agy + agy models), Claude, Codex,      |
|                          Gemini CLI & Custom CLI (strikte Read-Only-Flags)   |
|  - internal/runner/      Parallele Verzeichnis-Lanes, Subagent-Swarm (1–20), |
|                          Job-Rerun (RawPrompt), Worktrees & Auto-Handoff     |
|  - internal/pipeline/    Steuerer-Hub, Per-Layer Cost/Phase, paralleles      |
|                          /live-Probing, Recovery/Clone/Merge & PR-Dry-Run    |
|  - internal/mcp/         Concurrent MCP JSON-RPC 2.0 Stdio-Server (96 Tools, |
|                          MCP Prompts, 5 Resources, Image Blocks, Cancel),    |
|                          Path-Confinement, Self-SSRF-Guard & Live-Prober     |
|  - internal/selfdev/     Cross-Platform Self-Improvement Engine (Pure-Go     |
|                          CSS-Audit, 6-Gate-Verify, Auto-Fix-Loop & Promote)  |
|  - internal/browser/     Headless CDP-Browser, persistente E2E-Szenarien,    |
|                          A11y/Perf Audits, Screenshot-Pruning & qa-browser   |
|  - internal/telemetry/   Token-/Kosten-Parser, Daily-Rollups, Budgets, RAM   |
|                                                                              |
|  [API Studio, Team-Blueprints, DevStack, Sandboxes & Secrets]                |
|  - internal/apistudio/   Auto-Route-Discovery, Environments ({{VAR}}), Auth, |
|                          cURL-Export, HTTP-Runner (IMDS/Self-SSRF) & Assert. |
|  - internal/snapshot/    100 % secret-freie Team-Blueprints Export/Import    |
|                          (inkl. Layer-Topologie) & Dry-Run-Vorschau          |
|  - internal/devstack/    Monorepo-/Service-Discovery, Process Manager, Logs  |
|  - internal/dockerops/   Container (exec/inspect/stats/rm) & Compose v2      |
|  - internal/envvault/    Per-Layer .env-CRUD, sync-example, git ls-files-    |
|                          Schutz, Secret-Masking & Secret Leak Radar          |
|  - internal/worktree/    Git Worktree Sandboxes (Diff, Merge, Lock, Prune)   |
|                                                                              |
|  [Code-Intelligenz (Graph Engine v5+), Wissen & Qualität]                    |
|  - internal/codegraph/   Multi-Core Parser (tsconfig/go.work/Generics),      |
|                          SHA-256 Cache, Hot GraphIndex & Pre-Warm,           |
|                          API-Connections-Explorer (3-Tier-Flow), Multi-      |
|                          Projekt-Graph & Cross-Projekt Blast-Radius,         |
|                          Autonomous Background Pipeline, Agent Brief,        |
|                          Similarity/Clone-Radar, Git-Ref Arch Diff,          |
|                          Refactor-Preview, Live Benchmark (S–C), GQL-Lite,   |
|                          Contract-Drift, Zero-LLM Planer, Call-Chains,       |
|                          Communities, Guardrails & Live Watcher              |
|  - internal/codeindex/   Pure-Go Cross-Repo Code-Suche & TODO/FIXME-Scanner  |
|  - internal/handoff/     Context-Guard, Session-Handoffs & HANDOFF.md-Sync   |
|  - internal/memory/      Multi-Prozess-Lockfile LTM-Store & memory.md-Sync   |
|  - internal/tasks/       Multi-Prozess-Lockfile Kanban-Task-Board            |
|  - internal/quality/     Cross-Repo Quality Gate (.agent/quality.json) & Fix |
|  - internal/reviewer/    Scope-basierter Diff-/Secret-Scanner & KI-Review    |
|  - internal/scheduler/   5-Feld-Cron-Parser, Automationen & Zeitpläne        |
|  - internal/scripts/     Projekt-Skript-Discovery (Monorepo/Python) & Runner |
|                                                                              |
|  [Git, Forge & Infrastruktur]                                                |
|  - internal/gitops/      Zentraler Git-Core (safeGitSubcmd, Repo-Locks,      |
|                          Porcelain-v2 -z), Hunks, 3-Wege-Konflikte & Blame   |
|  - internal/gitforge/    GitHub/GHE/GitLab Clients, Env-PAT/--token-env,     |
|                          PR-Reviews, CI-Job-Logs, Sync & Release-Pipeline    |
|  - internal/releases/    Atomare/Symlink-sichere CHANGELOG-Logik & Checklists|
|  - internal/k8s/         Multi-Kubeconfig, Context, Workloads, Describe/YAML,|
|                          Pod-Logs, Rollout-Restart, Scale & Pod-Delete       |
|  - internal/sshclient/   SSH Key Vault, SSH_AUTH_SOCK, known_hosts/TOFU +    |
|                          Host-Key-Reset, Gruppen & WS-PTY                    |
|  - internal/autopilot/   Zielbasierte Multi-Repo-Orchestrierung & Goals      |
|  - internal/environments/ Environments, DB-Explorer (psql-Hardening) & Health|
|  - internal/repochats/   Persistente Multi-Repo-Chats & Fragen-Extraktion    |
|  - internal/webhooks/    Eingehende Webhooks (HMAC, Rate-Limit, Dedupe)      |
|  - internal/fsutil/      Atomare 0600-Writes, ReadFileInRoot & ShellQuote    |
|  - internal/netguard/    Zentrale SSRF-, DNS-Rebinding- & Redirect-Abwehr    |
|  - internal/secretvault/ AES-256-GCM enc:v1: Secret-Vault at rest            |
+------------------------------------------------------------------------------+
```

---

## Leitplanken & Schutzmechanismen

- **Generischer `.agent/`-Standard & Sicherheits-/Geheimnisschutz (`.env`, `.git/`):** Zenit Ops arbeitet konsequent nach dem herstellerunabhängigen **`.agent/`- & `.agentignore`-Standard** (`.agent/mcp.json`, `.agent/rules/`, `.agent/agents/`, `.agent/arch-rules.json`, `.agent/quality.json`, `.agent/memory.md`, `.agent/HANDOFF.md`, `.zenit-graph/`, `AGENTS.md`, `CONTRACTS.md`, `HANDOFF.md`). Bestehende Legacy-Strukturen (`.agents/`, `.agentsignore`) werden beim Start sowie auf Wunsch per `zenit-ops migrate-agent`, `zenit_migrate_agent` oder `/env-setup` automatisch und **nicht-destruktiv** migriert (optional inkl. Read-Only-Import vorhandener `.claude/`-/`CLAUDE.md`-Dateien, ohne diese jemals zu verändern oder zu löschen). Sensible System- & Geheimnispfade (`.env`, `.git/`) bleiben strikt geschützt.
- **Single-Point-of-Contact (SPOC):** Subagents kommunizieren strukturiert über den zentralen Go-Event-Bus und den Master-/Pipeline-Orchestrator — inklusive nachvollziehbarer Approval- und `BLOCKED`-Gates.
- **Mutex-Lock & Kill-Switch:** Pro Workspace läuft maximal ein schreibender Master-Prozess gleichzeitig; weitere Jobs landen in einer sichtbaren Warteschlange. Über den Kill-Switch (`POST /api/workspaces/{id}/stop`) wird die gesamte Prozessgruppe plattformübergreifend sauber beendet.

---

## Installation & Updates (ohne Go/Node lokal)

Fertige Single-Binaries (Windows, macOS, Linux inkl. SHA256-Prüfsummen) werden automatisch über **GitHub Actions** bei jedem Release-Tag (`v*`) gebaut und veröffentlicht.

### 1-Zeilen-Installation

**Windows (PowerShell):**
```powershell
irm https://raw.githubusercontent.com/Zenit-Hosting-de/zenit-ops/main/install.ps1 | iex
```

**macOS / Linux:**
```bash
curl -fsSL https://raw.githubusercontent.com/Zenit-Hosting-de/zenit-ops/main/install.sh | bash
```

### Direkte Updates (SHA256-verifiziert)
- **In der WebUI:** Bei neuen GitHub Releases erscheint ein Update-Badge in der Top-Bar; unter **Provider & Setup (`/providers`)** lässt sich das Update per 1-Klick einspielen.
- **Per CLI:**
  ```bash
  zenit-ops --check-update
  zenit-ops --update
  ```

### Selbst bauen (Entwicklung)

**Voraussetzungen:** Go **1.24+** & Node.js **22+** (inkl. `npm`).

```bash
# macOS / Linux
chmod +x build.sh
./build.sh

# Oder per Makefile
make build
```

```powershell
# Windows (PowerShell)
.\build.ps1
```

### Zenit Ops lokal in Zenit Ops selbst weiterentwickeln (`v1.18.0–v1.19.0` Self-Improvement)

Dieses Repository bringt ab **`v1.19.0`** sowohl ein schlüsselfertiges **`.agent/`-Self-Improvement-Harness** als auch eine **vollständige In-App Self-Improvement-Integration (`/self-dev`)** inklusive plattformübergreifender Go-Core-Engine (Linux, macOS & Windows — ohne Bash-Pflicht) mit:

1. **Repository klonen & in Zenit Ops öffnen:**
   ```bash
   git clone https://github.com/Zenit-Hosting-de/zenit-ops.git
   cd zenit-ops
   zenit-ops quickstart .
   ```
   Zenit Ops erkennt das eigene Repository automatisch (inkl. **Self-Hosting-Banner im `/cockpit`**) und lädt `.agent/AGENTS.md`, `.agent/quality.json` (6 Compiler-/CI-Gates), `.agent/services.json` (isolierter Dev-Stack), `.agent/browser-scenarios.json` (4 E2E-Szenarien inkl. `zenit-self-dev-studio`), `.agent/mcp.json` (96 Live-Tools + Prompts), `.agent/rules/` (`01-zenit-ui-tokens.md`, `02-self-improvement-loop.md`) sowie **8 vorkonfigurierte Spezialisten-Subagents** (inkl. **`self-improver`** & **`qa-browser-tester`**).

2. **Direkt in der WebUI über das Self-Improvement Studio (`/self-dev` oder Shortcut `g i`):**
   - **1-Klick Isolierter Dev-Stack (`:3334` + `:4200`):** Startet `zenit-dev-backend` (`http://127.0.0.1:3334` mit isoliertem `ZENIT_OPS_HOME=.zenit-dev-home`) und `zenit-dev-frontend` (`http://127.0.0.1:4200` → `:3334`) konfliktfrei neben `:3333`.
   - **Autonomer Compile→Fix→Verify-Loop:** Aufgabe eingeben (`Ctrl+Enter`), Provider/Modell & Max-Runden (`1–5`) wählen — Zenit Ops implementiert, prüft alle 6 Compiler-/CSS-/Test-Gates + optional Live-Browser-Audits, behebt Compiler-/Test-/CSS-Fehler automatisch in der nächsten Runde über die native CLI-Session und meldet erst bei 100 % Grün **`READY_TO_PROMOTE`**.
   - **1-Klick Compiler-Verify & Safe Self-Promote:** Verifiziert alle Gates live im Stepper, baut & testet die neue Binary vorab auf einem temporären Port (`/api/health`), sichert `*.prev`, tauscht atomar aus und bietet **1-Klick-Rollback auf `*.prev`**.

3. **Plattformübergreifend im Terminal (Linux, macOS & Windows — ohne Bash) oder per Makefile/MCP:**
   ```bash
   zenit-ops self-status                                # Repo, Toolchain, Harness, Dev-Stack & *.prev-Status
   zenit-ops self-verify                                # Alle 6 Compiler-/CSS-/Build-/-race-Gates in reinem Go
   zenit-ops self-verify --browser                      # Zusätzlich Live-Headless-Browser-QA (/cockpit, /chats, /self-dev)
   zenit-ops self-improve "Verbessere ..." --browser    # Autonomer Implement -> Verify -> Auto-Fix Loop
   zenit-ops self-promote                               # Verifizieren, bauen, *.prev sichern, neustarten & Auto-Rollback
   zenit-ops self-promote --rollback                    # Sofortiges Rollback auf *.prev
   # Shell-/Makefile-Alternativen (Linux/macOS): make dev | make verify | make verify-browser | make css-audit | make promote
   ```

---

## Tastenkürzel & Alltags-DX (WebUI)

| Kürzel | Aktion |
| --- | --- |
| `Ctrl+J` / `Cmd+J` | Universelles **Quick-Launch-Modal** (Pipeline, Prompt oder Task direkt starten) |
| `Ctrl+K` / `Cmd+K` | **Befehlspalette** mit Live-Suche (`GET /api/search`), MRU-Verlauf & Quick-Actions (inkl. Self-Verify & Dev-Stack) |
| `g` dann `c / r / m / p / a / t / i / g / k / s / e / d` | Konfliktfreie Navigation zu Cockpit, Repo-Chats, Mission Control, Pipelines, Subagents, Tasks, **Self-Improve**, Git Studio, Graph, Services, KI-Umgebung oder Provider & System-Doctor |
| `/` | Fokussiert das erste sichtbare Such-/Filterfeld der aktiven Ansicht |
| `Ctrl+B` / `Cmd+B` | Desktop-Sidebar ein- oder ausklappen |
| `Ctrl+Enter` / `Cmd+Enter` | Aktives Formular, Prompt, Quick-Task, Self-Improve-Loop oder Git-Commit absenden |
| `Ctrl+S` / `Cmd+S` | Aktiven Editor speichern (Regeln, Memory, Subagents, Konfigurationen) |
| `?` / `Esc` | Tastenkürzel-Übersicht öffnen bzw. aktives Overlay/Modal schließen |

---

## CLI-Referenz

### Subcommands (Terminal, Automationen & Git-Hooks)

| Befehl | Beschreibung |
| --- | --- |
| `zenit-ops self-status [pfad] [--port <port>] [--strict] [--json]` | Prüft Self-Hosting-Status (Repo-Erkennung, Go/Node/npm/`node_modules`/Chrome-Toolchain, `.agent/`-Harness, Dev-Stack `:3334`/`:4200`, Produktiv-Daemon & `*.prev`-Backup). |
| `zenit-ops self-verify [pfad] [--fast] [--css-only] [--skip-tests] [--browser] [--browser-url <url>] [--json]` | Führt plattformübergreifend alle 6/7 Compiler- & CI-Gates in reinem Go aus (Pure-Go CSS-Token-Audit, `ngc`, Angular Build + Embed, `go vet`, `go test -count=1 -race`, Single-Binary-Smoke & optional Live-Headless-Browser-QA). |
| `zenit-ops self-promote [pfad] [--target <bin>] [--port 3333] [--fast] [--skip-tests] [--skip-verify] [--browser] [--no-restart] [--rollback] [--json]` | Baut, verifiziert und installiert die lokale `zenit-ops`-Binary atomar inkl. Ephemeral-Healthcheck, `*.prev`-Backup, Daemon-Neustart & automatischem Rollback bei Fehlschlag (oder explizitem `--rollback`). |
| `zenit-ops self-improve "<aufgabe>" [--path <pfad>] [--provider <id>] [--model <m>] [--max-iterations 3] [--fast] [--browser] [--auto-promote] [--json]` | Startet den autonomen Closed-Loop-Runner (KI-Implementierung → Compiler-/Test-/Browser-Verify → automatische Auto-Fix-Runden via Session-Resume → `READY_TO_PROMOTE` / optional Promote). |
| `zenit-ops status [--json] [--port <port>] [--url <url>]` | Zeigt laufenden Daemon (mit automatischer Port-Erkennung aus `daemon.json`), Workspaces, aktive Pipelines und Tagesbudgets kompakt im Terminal. |
| `zenit-ops quickstart [pfad] [--name <name>] [--group <gruppe>] [--provider <id>] [--no-harness] [--json]` | Registriert das aktuelle (oder angegebene) Projektverzeichnis sofort als Workspace und legt optional das `.agent/`-Harness an. |
| `zenit-ops completion <bash\|zsh\|fish\|powershell>` | Gibt fertige Shell-Autovervollständigungsskripte für alle Subcommands aus (`eval "$(zenit-ops completion bash)"`, `zsh`, `fish`, `powershell`). |
| `zenit-ops watch [--workspace <id>] [--run <id>] [--layer <id>] [--types <csv>] [--exclude <csv>] [--json]` | Streamt Live-Events des laufenden Daemons direkt per SSE ins Terminal (mit Server-Filtern und `Last-Event-ID`-Reconnect). |
| `zenit-ops daemon <status\|logs> [...]` | Prüft Status, PID, Port und Log-Ausgabe des Hintergrund-Daemons im Terminal. |
| `zenit-ops version` | Gibt die installierte Zenit-Ops-Version aus. |
| `zenit-ops doctor [--json] [--port <port>]` | Führt die parallele Systemdiagnose (`internal/doctor`) für Toolchain (`git`, `go`, `node`, `npm`, `docker`, Chrome/Chromium), AI-CLIs (`agy`, `claude`, `codex`, `gemini`), Git & Forge (`gh`), Daemon und Workspaces inkl. konkreter `fixHint`-Empfehlungen aus (`--json` für CI/Skripte). |
| `zenit-ops git <clone\|init\|status\|stage\|unstage\|commit\|log\|show\|branches\|merge\|rebase\|cherry-pick\|revert\|stash\|remotes> [...]` | Vollständiger Git-Client direkt im Terminal (inkl. Token-HTTPS-Auth via Env-Config, `safeGitSubcmd`-Redaction, Per-Repo-Locking & Porcelain-v2 `-z`). |
| `zenit-ops forge <list\|add\|remove\|test\|detect\|issues\|prs\|ci\|status\|fetch\|pull\|push\|tag\|changelog\|release> [...]` | GitHub/GHE/GitLab-Steuerung (Custom Instances inkl. `forge add --token-env <VAR>`, Token-Sync, Issues/PRs/CI, Conventional-Changelog & 1-Klick-Release-Publishing). |
| `zenit-ops agents <list\|catalog\|install\|delete> [...] [--path <pfad>] [--overwrite] [--json]` | Verwaltet konfigurierbare Spezialisten-Subagents in `.agent/agents/*.md` inkl. aller **12 Built-in-Vorlagen** (`security-auditor`, `code-quality`, `performance-analyst`, `ui-ux-reviewer`, `api-architect` u. v. m.; Installation einzeln, `recommended` oder `all`). |
| `zenit-ops quality [pfad] [--layer <id>] [--strict] [--json]` | Führt automatisch erkannte und konfigurierte Quality-Gate-Checks (Go, Node/`pnpm`/`yarn`/`bun`, Rust, Python/`.venv`/`uv`/`poetry` & `.agent/quality.json`) aus. Mit `--strict` Exit-Code `1` bei fehlgeschlagenen Checks (CI-Gate). |
| `zenit-ops review [pfad] [--scope working\|staged\|range:...] [--layer <id>] [--strict] [--json]` | Prüft Git-Diffs (`working`, `staged` oder `range:<refA>..<refB>`) und untracked Dateien auf Secret-Leaks, geschützte Pfade, Debug-Reste & große Dateien (inkl. Inline-Ignore). Mit `--strict` Exit-Code `1` bei kritischen Findings (CI-Gate). |
| `zenit-ops search <query> [pfad] [--regex] [--case] [--glob <pattern>] [--todos] [--limit N] [--context N] [--json]` | Schnelle Pure-Go Cross-Repo-Code-Suche (respektiert `.gitignore`/`.agentignore` & Secret-Schutz) sowie TODO-/FIXME-/HACK-/BUG-Scanner (`--todos`). |
| `zenit-ops migrate-agent [pfad] [--dry-run] [--no-claude] [--keep-legacy] [--json]` | Migriert Legacy-Agent-Dateien (`.agents/` → `.agent/`, `.agentsignore` → `.agentignore`, optionaler Read-Only-Import von Alt-Regeln/MCPs) nicht-destruktiv in den herstellerunabhängigen **`.agent/`-Standard**. Bestehende Zieldateien werden niemals überschrieben. |
| `zenit-ops init-ai [pfad] [--stack angular,go] [--clients agent,cursor,antigravity] [--dry-run]` | Führt den **KI-Umgebungs-Architekt** (Stufe 1) im Terminal aus: Deep Stack Fingerprinting, automatische Auswahl aus 12 kuratierten MCP-Servern, nicht-destruktives Multi-Client-Merging (`agent`, `cursor`, `vscode`, `project_mcp`, `antigravity`, `gemini_cli`, `codex`), Stack-Regeln in `.agent/rules/`, Subagents in `.agent/agents/`, Code-Graph & Memory-ADRs — mit `--dry-run` als sicherer Vorschau. |
| `zenit-ops env-check [pfad] [--sync] [--strict] [--json]` | Prüft `.env`-Dateien gegen `.env.example`/`.env.template`/`.env.dist`, berechnet den Env-Health-Score, prüft `.gitignore`- & `git ls-files`-Sicherheit und führt den **Secret Leak Radar** mit strikter Maskierung aus. Mit `--strict` Exit-Code `1` bei Leaks oder ungeschützten `.env`-Dateien (CI-Gate). |
| `zenit-ops worktree <list\|create\|diff\|merge\|remove\|prune> [...]` | Verwaltet isolierte Git Worktree Sandboxes komplett im Terminal (`list`, `create`, `diff [--base <ref>] [--stat] [--json]`, `merge [--strategy no-ff\|squash\|ff-only] [--delete-after-merge] [--delete-branch] [--force-dirty]`, `remove [--force] [--delete-branch]`, `prune`). |
| `zenit-ops api-routes [pfad] [--method GET\|POST\|...] [--filter <text>]` | Erkennt HTTP-API-Routen statisch im Workspace (Go `net/http`/Gin/Echo/Chi, Express, NestJS, FastAPI, Flask, OpenAPI) inkl. Router-Präfixen und Basis-URL-Hinweis. |
| `zenit-ops audit <url> [--min-score <N>] [--strict] [--json]` | Führt ein Lighthouse-inspiriertes Live-Audit (A11y, Performance & DOM-Hygiene) im Headless-Browser aus inkl. Scores (`0–100`), Note `A–F` & CSS-Selektoren. Mit `--min-score <N>` / `--strict` Exit-Code `1` bei Unterschreitung oder Konsolenfehlern (CI-Gate). |
| `zenit-ops mcp-probe [pfad] [--server <id>]` | Führt einen realen JSON-RPC-2.0-Handshake (`initialize` + `tools/list`) gegen konfigurierte MCP-Server aus und meldet Status, Latenz, Protokollversion & entdeckte Tools. |
| `zenit-ops graph [pfad] [--quiet]` | Erzeugt `.zenit-graph/graph.json`, `.zenit-graph/GRAPH_REPORT.md` und den inkrementellen Parse-Cache `.zenit-graph/cache.json` lokal (ohne LLM-Calls). Mit `--quiet` / `-q` ohne Ausgabe bei Erfolg — ideal für `.git/hooks/post-commit`. |
| `zenit-ops graph-api [pfad] [--federated] [--workspaces id1,id2] [--strict] [--refresh] [--json]` | Endpunkt-für-Endpunkt **Frontend↔Backend API-Verbindungen- & Drift-Analyse** (HTTP-Methoden-Mismatch, Query-Params, Request-/Response-Typen, Domain-Gruppen & 3-Tier-Flow-Subgraph; optional föderiert über Layer/Workspaces). Mit `--strict` Exit-Code `1` bei defekten Aufrufen oder Methoden-Mismatches (CI-Gate). |
| `zenit-ops graph-federated [pfad] [--workspaces id1,id2] [--impact <target>] [--hops 4] [--json]` | Baut einen **Multi-Projekt-/Föderierten Code-Graph** über Layer oder mehrere registrierte Workspaces inkl. Projekt-Abhängigkeitsmatrix, Cross-Project-Links & optionaler **Cross-Projekt Blast-Radius-Simulation** (`--impact`). |
| `zenit-ops graph-impact [pfad] [--target <csv> \| --diff] [--hops 3]` | Berechnet den Blast-Radius für Änderungen an Dateien/Symbolen oder am uncommitteten Git-Diff (`--diff`) inkl. Risiko-Score, betroffener Routen, Tests, Co-Changes und empfohlener Verifikationsbefehle. |
| `zenit-ops graph-health [pfad] [--refresh]` | Analysiert die Architektur-Gesundheit (Graph Engine v2/v3): Health-Note (`A–F`, `0–100`), Tarjan SCC Zyklen, Top-PageRank-Hubs, Git-Churn-Hotspots, Co-Change-Paare, Subsystem-Kopplung (`Ca`/`Ce`/`I`) und Orphans. |
| `zenit-ops graph-pack [pfad] --task "<aufgabe>" [--tokens 4000] [--snippets] [--tests]` | Packt ein token-budgetiertes, graph-geranktes Kontext-Bündel für KI-Aufgaben inkl. Token-Ersparnis (`70–90 %`) und fertigem Prompt-Markdown. |
| `zenit-ops graph-guard [pfad] [--init] [--strict]` | Prüft deklarative Architektur-Guardrails aus `.agent/arch-rules.json` (oder Smart-Defaults) inkl. Compliance-Note (`A–F`). Mit `--init` werden Smart-Defaults geschrieben; `--strict` liefert Exit-Code `1` bei kritischen Verstößen (CI-Gate). |
| `zenit-ops graph-export [pfad] [--format mermaid\|dot\|markdown] [--focus <node>] [--subsystem <name>] [--cluster subsystem\|community\|none]` | Exportiert den Code Knowledge Graph, ein Subsystem oder eine K-Hop-Umgebung pipe-fähig als **Mermaid**, **Graphviz DOT** oder **Markdown Architecture Digest**. |
| `zenit-ops graph-history [pfad] [--limit 20]` | Protokolliert den aktuellen Architektur-Checkpoint in `.zenit-graph/history.jsonl` und zeigt Verlauf, Trend (`improving`/`stable`/`degrading`) und Drift-Deltas (`Health`, `Zyklen`, `Knoten`, `Kanten`, `Neue Hubs`). |
| `zenit-ops graph-query [pfad] "<gql>" [--presets]` | Führt strukturierte **GQL-Lite-Abfragen** in Mikrosekunden über den Hot `GraphIndex` aus (`kind:`, `!has:TESTS`, `degree:>4`, `sort:pagerank`, `limit:20`) oder listet mit `--presets` alle 8 kuratierten Schnell-Abfragen. |
| `zenit-ops graph-contracts [pfad] [--strict]` | Prüft **Frontend↔Backend API-Contract-Drift** (defekte Frontend-Calls, ungenutzte Backend-Routen, Abdeckung `%`, Note `A–F`). Mit `--strict` Exit-Code `1` bei defekten Frontend-Aufrufen (CI-Gate). |
| `zenit-ops graph-plan [pfad] --task "<aufgabe>" [--focus <csv>] [--steps 10]` | Erzeugt deterministisch (**0 LLM-Calls**) einen topologischen **5-Phasen-Implementierungs- & Testplan** inkl. Risiko-Score, Co-Change-Checkliste, Test-Befehlen & `planMarkdown`. |
| `zenit-ops graph-similar [pfad] [--file <datei> \| --duplicates] [--min 0.5] [--limit 15] [--json]` | Berechnet **semantische Datei-Ähnlichkeit** oder scannt das gesamte Repository nach **Near-Duplicate-/Copy-Paste-Clones** (pure-Go TF-IDF + 5-Gramm FNV-1a Token-Shingles, 0 LLM-Calls). |
| `zenit-ops graph-diff [pfad] [--base HEAD~1] [--json]` | Führt einen **In-Memory Git-Ref Architektur-Diff** (`git cat-file --batch`) ohne Working-Tree-Checkout aus und meldet Symbol-, Import-, Komplexitäts-, Zyklus- & Routen-Deltas samt Risiko-Score. |
| `zenit-ops graph-bench [pfad] [--json]` | Führt den **Live Graph Engine Performance Benchmark** aus: Cold vs. Warm Incremental Build, Speedup, Cache-Hit-Rate, µs-Latenzen (Index, BM25, GQL, Impact, Packer), Heap-KB & Note `S–C`. |
| `zenit-ops graph-brief [pfad] [--tokens 800] [--write] [--json]` | Erzeugt einen kompakten, token-budgetierten **Agent-Brief** (0 LLM-Calls) inkl. Health, Modularity $Q$, Top-God-Nodes, Subsystemen & Warnungen; mit `--write` atomare Persistierung nach `.zenit-graph/agent-brief.md`. |
| `zenit-ops optimize [pfad] [--hook] [--no-rebuild]` | Führt die nicht-destruktive 1-Klick AI-Repo-Optimierung nach dem `.agent/`- & `.agentignore`-Standard aus und zeigt den Readiness-Score vorher/nachher. Mit `--hook` wird zusätzlich der `post-commit` Graph-Refresh-Hook installiert. |
| `zenit-ops handoff [pfad] [--title "..."] [--summary "..."]` | Sammelt Live-Git-Status & Code-Graph-Hotspots, speichert ein kompaktes Session-Handoff und synchronisiert `.agent/HANDOFF.md`. |
| `zenit-ops mcp [--workspace <pfad>] [--workspace-id <id>]` | Startet den nativen **Concurrent MCP JSON-RPC 2.0 Stdio-Server** mit allen **96 Live-Tools** (3 Self-Improvement-, 3 Autopilot-/Goal-, 4 Environments-/DB-, 3 Kubernetes-, 4 Git-Client-, 10 Forge/Sync/Release-, 13 Subagent-/Pipeline-, 27 Code-Graph-, 4 Quality-/Review-/Search-, 2 Memory-, 1 Handoff-, 2 Task-Board-, 9 Browser-/QA-/Audit-, 3 Env-Architekt-/Migrations-, 6 DevStack-/Worktree-/EnvVault- & 2 API-Studio-Tools), nativen **MCP Prompts (`prompts/list`, `prompts/get`)**, **5 MCP Resources** (`zenit://workspace/*`), `notifications/cancelled` & **Image Content Blocks**. |
| `zenit-ops mcp-config [pfad] [--client antigravity\|claude-code\|codex\|gemini-cli\|cursor]` | Gibt fertige MCP-Konfigurations-Snippets für alle 5 Clients (oder gezielt per `--client` / `-c`) zum Kopieren aus. |
| `zenit-ops help` / `zenit-ops --help-cli` | Zeigt die integrierte CLI-Kurzreferenz an. |

### Server-, Daemon-, Autostart- & Update-Flags

| Flag | Standard | Beschreibung |
| --- | --- | --- |
| `--port <port>` | `3333` | HTTP-Port der WebUI und API. |
| `--host <adresse>` | `0.0.0.0` | Bind-Adresse (für rein lokalen Betrieb `--host 127.0.0.1`). |
| `--headless` | `false` | Startet den Server ohne das Desktop-App-Fenster automatisch zu öffnen. |
| `--daemon` | — | Startet Zenit Ops entkoppelt im Hintergrund (Logs in `~/.zenit-ops/daemon.log`, Metadaten in `~/.zenit-ops/daemon.json`). |
| `--daemon-status` | — | Zeigt Status, PID, Log-Pfad und OS-Autostart-Konfiguration an. |
| `--stop-daemon` | — | Beendet den laufenden Hintergrund-Daemon sauber. |
| `--install-autostart` | — | Richtet automatischen Hintergrund-Start beim Login ein (Windows Startup-VBS, macOS LaunchAgent, Linux `systemd --user`). |
| `--uninstall-autostart` | — | Entfernt den eingerichteten OS-Autostart wieder. |
| `--check-update` | — | Prüft GitHub Releases auf eine neuere Version (SemVer 2.0.0). |
| `--update` | — | Lädt das neueste GitHub Release herunter, prüft die SHA256-Checksumme und ersetzt die Binary. |
| `--version` | — | Gibt die installierte Version aus und beendet sich. |

### Schnellstart-Beispiele

```bash
# Standard: startet auf 0.0.0.0:3333, migriert Legacy-.agents/ automatisch nach .agent/ und öffnet das Desktop-App-Fenster
# Lokal unter http://127.0.0.1:3333 ist KEIN Zugangscode erforderlich!
zenit-ops

# Neu in v1.15.0: Status, Quickstart, System-Doctor JSON, Live-Event-Stream & Shell-Completion
zenit-ops status
zenit-ops quickstart /pfad/zum/repo
zenit-ops doctor --json
zenit-ops watch --types task,error,handoff
eval "$(zenit-ops completion bash)"   # oder zsh / fish / powershell

# Subagent-Studio (12 Spezialisten), API-Verbindungen & Multi-Projekt-Graph
zenit-ops agents catalog --recommended
zenit-ops agents install security-auditor code-quality api-architect --path /pfad/zum/repo
zenit-ops graph-api /pfad/zum/repo --federated --strict
zenit-ops graph-federated /pfad/zum/repo --workspaces ws-backend,ws-frontend --impact internal/server/auth.go

# Neu in v1.14.0: Quality-Gate, Scope-Diff-Review, Code-Suche & CI-Gates
zenit-ops quality /pfad/zum/repo --strict --json
zenit-ops review /pfad/zum/repo --scope staged --strict
zenit-ops search "ZENIT_TRUST_PROXY" /pfad/zum/repo --glob "*.go"
zenit-ops search --todos /pfad/zum/repo --json
zenit-ops env-check /pfad/zum/repo --strict --json
zenit-ops audit http://127.0.0.1:4200 --min-score 80 --strict --json

# Worktree-Lifecycle & Forge-Instanz mit Umgebungsvariable (--token-env)
zenit-ops worktree diff agent/feature-auth /pfad/zum/repo --stat
zenit-ops worktree merge agent/feature-auth --strategy squash --delete-after-merge --delete-branch /pfad/zum/repo
zenit-ops worktree remove agent/feature-auth --delete-branch /pfad/zum/repo
zenit-ops forge add --name gitlab-self --provider gitlab --url https://git.example.com --token-env GITLAB_TOKEN

# Generischer .agent/-Standard: Dry-Run & nicht-destruktive Migration im Terminal
zenit-ops migrate-agent /pfad/zum/repo --dry-run
zenit-ops migrate-agent /pfad/zum/repo

# Autonomous Pipeline & Agent Brief: kompaktes Orientierungs-Briefing für AI-Agenten
zenit-ops graph-brief /pfad/zum/repo --tokens 800 --write
zenit-ops graph-brief /pfad/zum/repo --tokens 600 --json

# Graph Engine v5: Similarity & Clone-Radar, In-Memory Git-Ref Arch Diff & Live Benchmark
zenit-ops graph-similar /pfad/zum/repo --file internal/codegraph/gql.go --limit 10
zenit-ops graph-similar /pfad/zum/repo --duplicates --min 0.55
zenit-ops graph-diff /pfad/zum/repo --base HEAD~1
zenit-ops graph-bench /pfad/zum/repo

# Graph Engine v4: GQL-Lite (µs-Queries), API-Contract-Drift & Zero-LLM Aufgaben-Planer
zenit-ops graph-query /pfad/zum/repo "kind:file !has:TESTS degree:>4 sort:pagerank limit:20"
zenit-ops graph-query /pfad/zum/repo --presets
zenit-ops graph-contracts /pfad/zum/repo --strict
zenit-ops graph-plan /pfad/zum/repo --task "OAuth2 PKCE Login einführen" --focus internal/server/auth.go --steps 12

# Graph Engine v3: Architektur-Guardrails (CI-Gate), Diagramm-Export & Verlauf/Drift
zenit-ops graph-guard /pfad/zum/repo --init
zenit-ops graph-guard /pfad/zum/repo --strict
zenit-ops graph-export /pfad/zum/repo --format mermaid --cluster community > arch.mmd
zenit-ops graph-history /pfad/zum/repo --limit 20

# Graph Engine v2–v5: Architektur-Health, Live Git-Diff Impact & Smart Context Pack
zenit-ops graph-health /pfad/zum/repo
zenit-ops graph-impact /pfad/zum/repo --diff --hops 3
zenit-ops graph-pack /pfad/zum/repo --task "Auth Middleware erweitern" --tokens 4000 --snippets --tests

# Komplette AI-Umgebung (MCP-Server, Stack-Regeln, Subagents, Graph) per 1 Befehl einrichten
zenit-ops init-ai /pfad/zum/repo --dry-run
zenit-ops init-ai /pfad/zum/repo --stack angular,go --clients agent,cursor,antigravity

# Live-MCP-Server prüfen, System-Check & Hintergrund-Daemon inkl. Autostart einrichten
zenit-ops mcp-probe /pfad/zum/repo
zenit-ops doctor
zenit-ops --daemon
zenit-ops --install-autostart

# Repository in 1 Befehl für AI-Agenten optimieren (inkl. Graph & Git-Hook)
zenit-ops optimize /pfad/zum/repo --hook

# MCP-Konfiguration für Antigravity oder Claude Code ausgeben
zenit-ops mcp-config /pfad/zum/repo --client antigravity
zenit-ops mcp-config /pfad/zum/repo --client claude-code

# Optional: eigener Port, Headless-Modus & fester LAN-Zugangscode
ZENIT_OPS_TOKEN=MEINCODE zenit-ops --port 3333 --headless
```

---

## Persistente Dateien (`~/.zenit-ops/`)

| Datei / Ordner | Zweck |
| --- | --- |
| `~/.zenit-ops/.access_token` | 8-stelliger LAN-Zugangscode (Dateirechte `0600`; alternativ per `ZENIT_OPS_TOKEN`) |
| `~/.zenit-ops/config.json` | Workspaces, Multi-Repo Solutions/Layers, Standard-Provider, Custom-CLI, Policies & Budgets (atomar gespeichert) |
| `~/.zenit-ops/dx_state.json` | `DXStore`: Gespeicherte Prompt-/Pipeline-Vorlagen, Favoriten & MRU-Verlauf (`/api/templates`, `/api/user/favorites`, `/api/user/recents`) |
| `~/.zenit-ops/forges.json` | GitHub-/GHE-/GitLab-Instanzkonfigurationen (Dateirechte `0600`, atomar geschrieben, optional rein via `--token-env`) |
| `~/.zenit-ops/usage.json` | Erfasste Token-, Kosten- & Attribution-Metriken (exakt & geschätzt) |
| `~/.zenit-ops/usage_rollups.json` | Dauerhafte tägliche Token-/Kosten-Rollups verdrängter Einträge für verlustfreie Wochen- & Gesamtbudgets |
| `~/.zenit-ops/logs/<workspace-id>.jsonl` | Persistente Event-Bus-Protokolle pro Workspace (mit automatischer 5-MiB-Rotation nach `.1`) |
| `~/.zenit-ops/jobs/<workspace-id>.json` | Persistente Job-Historie (inkl. Replay & Neon-Eskalation) pro Workspace |
| `~/.zenit-ops/pipelines/<workspace-id>.json` | Persistierte Pipeline-Runs, Statusübergänge & Review-Daten |
| `~/.zenit-ops/worktrees/<run-id>/` | Isolierte Git Worktrees laufender Multi-Repo-Pipelines & Agent-Sandboxes |
| `~/.zenit-ops/memory/<workspace-id>.json` | Strukturierter Langzeit-Speicher (Multi-Prozess-Lockfile `*.json.lock`; gespiegelt nach `.agent/memory.md`) |
| `~/.zenit-ops/handoffs/<workspace-id>.json` | Session-Handoffs & Context-Guard-Snapshots (gespiegelt nach `.agent/HANDOFF.md`) |
| `~/.zenit-ops/tasks/<workspace-id>.json` | Persistente Kanban-Aufgaben pro Workspace (Multi-Prozess-Lockfile `*.json.lock`) |
| `~/.zenit-ops/quality/<workspace-id>.json` | Gespeicherte Cross-Repo Quality-Gate-Prüfberichte |
| `~/.zenit-ops/apistudio/<workspace-id>.json` | Gespeicherte API-Studio-Requests, Environments & letzte 50 Ausführungen (sensible Header/Auth als `[REDACTED]`) |
| `~/.zenit-ops/browser-scenarios/<workspace-id>.json` | Gespeicherte benutzerdefinierte Browser-E2E-Szenarien pro Workspace (`0600`, atomar geschrieben) |
| `~/.zenit-ops/browser-tests/<workspace-id>.json` | Letzte 30 Browser-E2E-Testläufe inkl. Schritt-Ergebnissen & Fehlerlogs (ohne Base64-Blobs) |
| `~/.zenit-ops/screenshots/` | Gespeicherte PNG-Screenshots aus Live-Browser, E2E-Tests & MCP-Aufrufen (Auto-Pruning auf die neuesten 100 Dateien) |
| `~/.zenit-ops/schedules.json` | Konfigurierte Cron- & Intervall-Automationen sowie Ausführungsprotokolle |
| `~/.zenit-ops/releases.json` | Persistente Release-Checklisten pro Workspace |
| `~/.zenit-ops/hosts.json` | SSH-Host-Profile (ausschließlich Key-Pfade & gepinnte Host-Keys, niemals Passwörter) |
| `~/.zenit-ops/ssh_keys.json` & `~/.zenit-ops/keys/` | SSH Key Vault Metadaten & lokal verwaltete SSH-Schlüssel |
| `~/.zenit-ops/ssh_groups.json` | SSH-Host-Gruppen für Workspace-Zuordnungen & Agent-SSH-Exec |
| `~/.zenit-ops/backups/<workspace-id>.json` | Automatische Konfigurations-Backups für Multi-Repo-Projekte |
| `~/.zenit-ops/daemon.json`, `~/.zenit-ops/daemon.log` & `~/.zenit-ops/zenit-ops.pid` | Laufzeit-Metadaten (PID/Modus/Port), Log- und PID-Datei des Hintergrund-Daemons |

Zusätzlich legt Zenit Ops im jeweiligen Repository (erst nach expliziter Optimierung, Provisionierung, Migration oder Synchronisation) ausschließlich eigene, klar abgegrenzte Artefakte nach dem generischen **`.agent/`-Standard** an: `.zenit-graph/graph.json`, `.zenit-graph/GRAPH_REPORT.md`, `.zenit-graph/cache.json`, `.zenit-graph/history.jsonl`, `.zenit-graph/intel_digest.json`, `.zenit-graph/agent-brief.md`, `.agent/arch-rules.json`, `.agent/quality.json`, `.agent/services.json`, `.agent/browser-scenarios.json`, `.agent/mcp.json`, `.agent/AGENTS.md`, `.agent/rules/`, `.agent/agents/`, `.agent/memory.md`, `.agent/HANDOFF.md`, `.agentignore`, `AGENTS.md` und `CONTRACTS.md` (sowie optional vom Benutzer gewählte Client-MCP-Dateien im nicht-destruktiven Merge-Modus).

---

## Sicherheit & LAN-Betrieb

`zenit-ops` bindet standardmäßig auf `0.0.0.0:3333`, damit du bequem von Notebook, Tablet oder Smartphone (als installierte PWA) im lokalen Netzwerk darauf zugreifen kannst:
- **Lokal vs. LAN & Rate-Limiting:** Direkt unter `http://127.0.0.1:3333` ist kein Login-Code nötig. Bei jedem Zugriff über das LAN (`http://<LAN-IP>:3333`) sind alle REST-Endpunkte, WebSocket-/SSE-Streams und SSH-Terminal-Sessions zwingend durch den 8-stelligen Zugangscode (`Authorization: Bearer <token>` bzw. `?token=`) geschützt. Fehlgeschlagene Auth-Versuche unterliegen einem Per-IP-Rate-Limiter mit Backoff (`429 Too Many Requests`), und alle `/api/`-Requests sind durch ein globales 10-MiB-`MaxBytesReader`-Limit sowie Server-Timeouts (`ReadHeaderTimeout`, `IdleTimeout`, `MaxHeaderBytes`) geschützt.
- **Strikte Origin-/CORS-Allowlist, Loopback-CSRF, TLS-Reverse-Proxy (`X-Forwarded-Proto` / `ZENIT_TRUST_PROXY`) & WebSocket-CSWSH-Schutz:** `Access-Control-Allow-Origin` wird niemals blind gespiegelt, sondern streng auf den lokalen/LAN-Origin (gleicher Host/Port) beschränkt. Hinter einem TLS-terminierenden Reverse-Proxy berücksichtigt die Origin- und CSRF-Prüfung `X-Forwarded-Proto` (verhindert HTTPS→HTTP-Downgrade) automatisch für Loopback-Proxys (`127.0.0.1`/`::1`) sowie für explizit vertrauenswürdige nicht-lokale Proxys über `ZENIT_TRUST_PROXY=true` — unvertraute Proxys werden ignoriert und fremde Origins bleiben jederzeit blockiert. Schreibende Requests (`POST`/`PUT`/`PATCH`/`DELETE`) prüfen auch auf Loopback `Origin` und `Sec-Fetch-Site` (blockiert `cross-site`), und sowohl der Event-WebSocket als auch das SSH-PTY-WebSocket validieren `CheckOrigin` strikt gegen die Allowlist.
- **Kein PAT-Argv-Leak, `safeGitSubcmd`-Redaction, `--token-env` & Cross-Host-Schutz:** GitHub-/GitLab-PATs werden **niemals** als `-c http.extraHeader=...`-Argument (sichtbar in `ps`/`/proc/<pid>/cmdline`) übergeben, sondern ausschließlich über Prozess-Umgebungsvariablen (`GIT_CONFIG_COUNT` mit host-gescoped `http.<origin>/.extraHeader`) und erst nach strikter Host-Übereinstimmungsprüfung (`instanceID` ↔ Ziel-URL). Optional lassen sich PATs per `forge add --token-env <VAR>` rein über Umgebungsvariablen referenzieren, ohne sie in `forges.json` abzulegen. Alle Git-Befehls- und Fehlermeldungen werden zentral über `safeGitSubcmd` von eingebetteten Secrets bereinigt; HTTP-Clients (inkl. API-Studio) strippen Auth-Header bei Cross-Host- oder Downgrade-Redirects automatisch.
- **EnvVault `git ls-files`-Schutz & Multi-Prozess-Lockfile-Stores:** EnvVault prüft vor jedem Schreibvorgang per `git ls-files --error-unmatch`, ob eine Zieldatei bereits in Git getrackt wird, und blockiert das Schreiben von Secrets in getrackte Dateien; `sync-example` exportiert garantiert nur Schlüsselnamen ohne Secret-Werte. Langzeit-Speicher (`internal/memory`) und Kanban-Task-Board (`internal/tasks`) sichern Dateizugriffe über atomare Cross-Process-Lockfiles (`O_CREATE|O_EXCL`, `*.json.lock` mit Stale-Lock-Recovery & Reload-Before-Mutate), sodass Daemon und parallele MCP-CLI-Prozesse sich niemals gegenseitig überschreiben.
- **MCP-Confinement & Self-SSRF-/IMDS-Schutz:** MCP-Tools und MCP Resources (`zenit://workspace/*`) sind strikt auf den aktiven Workspace bzw. registrierte Workspaces/Layer begrenzt (Path-Traversal- und Symlink-Escape-Schutz). API Studio, Browser-Navigation/-Audit und MCP-HTTP-Tools blockieren Cloud-Metadata-IPs (`169.254.0.0/16`, `fe80::/10`, `metadata.google.internal`) sowie die eigene Zenit-Ops-Listen-Adresse (verhindert Self-SSRF).
- **SSH-Härtung (`SSH_AUTH_SOCK` & Host-Key-Reset) & Keine Klartext-Passwörter:** Das SSH-Modul speichert ausschließlich lokale SSH-Key-Pfade (`~/.ssh/id_ed25519` etc.) bzw. Vault-Schlüssel, unterstützt Passphrase-geschützte Keys sicher über den laufenden `ssh-agent` (`SSH_AUTH_SOCK`), prüft Host-Keys gegen `~/.ssh/known_hosts` sowie per-Host-TOFU-Pinning in `hosts.json` (kein `InsecureIgnoreHostKey`), bietet einen expliziten **Host-Key-Reset** (`POST /api/ssh/hosts/{id}/reset-host-key` / UI) nach Server-Neuaufsetzen und blockiert Shell-Metazeichen in Read-Only-/Allowlist-Gruppenbefehlen.
- **Fail-Closed Updates, Scope-Pre-Commit-Scanner & Geschützte Pfade:** Der Self-Updater verweigert Releases ohne gültige `checksums.txt` (Fail-Closed). Der Pre-Commit-Scanner und das Pipeline-Diff-Gate prüfen neben Working-Tree/Staged auch **untracked Dateien** sowie committete Worktree-Diffs gegen erweiterte Secret- und Protected-Path-Regeln. Sensible System- & Geheimnispfade (`.env`, `.git/`, `~/.zenit-ops`, `~/.ssh`, `forges.json`, `config.json`, `hosts.json`, `ssh_keys.json`) sind gegen Workspace-Registrierung, FS-Browse und automatische Schreibzugriffe gesperrt.
- **Kein ungeschütztes Internet-Exposure:** Exponiere Port `3333` niemals direkt ins öffentliche Internet. Nutze für Remote-Zugriff außerhalb des LAN zwingend ein VPN (z. B. WireGuard oder Tailscale) oder einen TLS-terminierenden Reverse-Proxy (mit `X-Forwarded-Proto` bzw. `ZENIT_TRUST_PROXY=true`); für rein lokalen Betrieb starte mit `zenit-ops --host 127.0.0.1`. Details zu allen technischen Härtungsmaßnahmen (`fsutil`, `netguard`, `secretvault`, PostgreSQL-/K8s-Guardrails, Webhooks, Stream-Tickets, Security-Headers, Gzip & SPA-Caching) findest du in [docs/SECURITY_HARDENING.md](docs/SECURITY_HARDENING.md).

---

## Dokumentation

- **[Security Hardening & Schutzmechanismen (`docs/SECURITY_HARDENING.md`)](docs/SECURITY_HARDENING.md)** — Technischer Leitfaden zu `internal/fsutil`, `internal/netguard`, `internal/secretvault`, PostgreSQL-Explorer-Hardening, Kubernetes-Console-Guardrails, eingehenden/ausgehenden Webhooks, Auth-/Stream-Tickets, Security-Headers, WebSocket-/SSH-Härtung, SPA-Caching, Gzip-Middleware und Frontend-Vitest-Suite (`npm test`).
- **[Subagent-Studio, API-Verbindungen, Multi-Projekt-Graph, UI-Redesign & DevOps-Tiefe Guide (`v1.14.0`)](docs/SUBAGENTS_MULTIPROJECT_DEVOPS_V114.md)** — Vollständiger Leitfaden zu den Neuerungen in `v1.14.0`: Subagent-Studio (`/agents`) mit 12 kuratierten Spezialisten & Parallel-Swarm (bis zu 20 Subagents), API-Verbindungen-Explorer (`/graph?tab=api`), Multi-Projekt-Graph (`/graph?tab=multi-project`) inkl. Cross-Projekt Blast-Radius, einklappbarer 4-Gruppen-Sidebar, Topbar-Switcher & Notification-Center, allen **7 neuen MCP-Tools (75 gesamt)**, 5 MCP Resources & Image Content Blocks, 6 neuen CLI-Subcommands sowie den tiefen Kubernetes-, Docker-, EnvVault-, API-Studio-, Browser-, Git-, Forge- & Cron-Erweiterungen.
- **[Multi-Repo Quickstart-Guide mit Screenshots: Backend, Frontend, Daemon/Worker & UI-Library (`v1.9.0+`)](docs/MULTI_REPO_QUICKSTART.md)** — Bebilderte Schritt-für-Schritt-Anleitung (6 Live-Screenshots) für das 4-Repo-Setup im Wizard (`/setup`), `.agent/`-Auto-Migration & MCP-Einrichtung (`/env-setup`), Code Knowledge Graph (`/graph`), initialen Onboarding-Auftrag (`/mission-control`) und die erste parallele Multi-Layer-Pipeline (`/pipelines`).
- **[Code Knowledge Graph Engine v5+ Architektur-Guide (`v1.14.0+`)](docs/CODE_GRAPH_ENGINE.md)** — Vollständiger Architektur-Guide zu Multi-Core Incremental Parser (inkl. `tsconfig.json`/`go.work`/Generics) & SHA-256/mtime Cache, persistentem Hot `GraphIndex` (`<0,1 ms`) & Startup Pre-Warm, **API-Verbindungen-Explorer (`/graph?tab=api`)**, **Multi-Projekt-Graph (`/graph?tab=multi-project`)**, **Autonomous Background Pipeline** (Auto-Duplicate Clone Alerts, Auto-History-Snapshots, Auto-Refresh von `.zenit-graph/agent-brief.md` & automatischem idempotentem Graph-to-Memory LTM-Learning nach `.agent/memory.md`), **Token-Budgeted Agent Brief**, **Semantischer Code-Ähnlichkeit & Clone-Radar**, **In-Memory Git-Ref Architektur-Diff**, **Symbol-Level Refactor-Vorschau**, **Live Performance Benchmark**, **GQL-Lite**, **Frontend↔Backend API Contract Drift Radar**, **Zero-LLM 5-Phasen-Aufgaben- & Test-Planer**, **Multi-Path Call-Chain Tracer**, Deep Call-Graph, Tarjan SCC Zyklen, Git-Churn-Hotspots, Blast-Radius, Smart Context Packer (`70–90 %` Token-Ersparnis), Communities (Modularity $Q$), Architektur-Guardrails (`.agent/arch-rules.json`), Verlauf/Drift, K-Hop & Diagramm-Export, Live Background Watcher, Federated Multi-Repo, allen **27 Graph-MCP-Tools (96 Live-Tools gesamt)**, REST-API & 16 Graph-CLIs (`graph`, `graph-api`, `graph-federated`, `graph-impact`, `graph-health`, `graph-pack`, `graph-guard`, `graph-export`, `graph-history`, `graph-query`, `graph-contracts`, `graph-plan`, `graph-similar`, `graph-diff`, `graph-bench`, `graph-brief`).
- **[KI-Umgebungs-Architekt, `.agent/`-Standard & Auto-Migration Guide (`v1.9.0+`)](docs/AI_ENVIRONMENT_ARCHITECT.md)** — Vollständige Anleitung zum herstellerunabhängigen `.agent/`- & `.agentignore`-Standard, automatischer Startup-Migration & 1-Klick-Migrations-UI (`zenit-ops migrate-agent`, `zenit_migrate_agent`, `POST /api/workspaces/{id}/agent/migrate`), dem 2-stufigen `/env-setup`-Workflow, Deep Stack Fingerprinting, allen 12 kuratierten MCP-Servern (+ Custom-MCPs), sicherem Multi-Client-Merging für 7 Clients, autonomem `env-architect`-Agenten (`gemini-4-neon`) und `zenit-ops init-ai`.
- **[API Endpoint Studio, Browser A11y/Perf Audits & Team-Blueprints Guide](docs/API_STUDIO_AUDITS.md)** — Anleitung zu `/api-studio` (Auto-Route-Discovery für Go/Express/NestJS/FastAPI/Flask/OpenAPI, persistente Environments & cURL-Export, Live-HTTP-Runner, Assertions, Secret-Redaction & 1-Klick KI-Debug), Browser A11y/Perf/DOM-Hygiene-Audits & persistenten E2E-Szenarien (`/browser`, Note A–F, CSS-Selektoren & 1-Klick KI-Fix) und 100 % secret-freien Team-Blueprints im Cockpit (Export/Import & Dry-Run).
- **[Closed-Loop DevStack, Git Worktrees, EnvVault & Live MCP Prober Guide](docs/DEVSTACK_WORKTREES.md)** — Anleitung zu `/services` (Auto-Discovery, Process Manager, Port-Radar, Live Logs & 1-Klick KI-Debug), Docker & Compose Quick-Ops (`exec`/`inspect`/`stats`/`rm`), `.env`/Secret-Hygiene (`zenit-ops env-check --strict --json`), Git Worktree Sandboxes (`/worktrees`, `zenit-ops worktree diff|merge|remove`), Live MCP Prober (`zenit-ops mcp-probe`) und Tool-Playground.
- **[Antigravity, MCP-Server (96 Tools + Prompts) & Browser-QA Guide](docs/ANTIGRAVITY_MCP_BROWSER.md)** — Schritt-für-Schritt-Anleitung für Gemini 4 Neon + Hydrogen, 4-/5-Agenten-Pipelines, MCP-Anbindung (Antigravity, Claude Code, Codex, Gemini CLI, Cursor) inkl. MCP Prompts, Resources & Image Content Blocks und lokale E2E-/QA-Browser-Agenten.
- **[Changelog (`CHANGELOG.md`)](CHANGELOG.md)** — Chronologische Release-Historie (`v1.19.0` bis `v1.9.0`) im Keep-a-Changelog-Format.

---

## Lizenz

MIT — siehe [LICENSE](LICENSE).  
Verwendet [`@zenit-hosting/zenit-ui`](https://github.com/KianHelmrich12/zenit-ui) unter MIT-Lizenz.
