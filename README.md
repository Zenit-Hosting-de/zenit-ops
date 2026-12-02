# Zenit Ops `v1.13.1` (`zenit-ops`)

**Zenit Ops** ist die zentrale Open-Source **AI-Orchestration- & DevOps-Workstation** aus dem **Zenit-Hosting**-Ökosystem: eine eigenständige, als Single-Binary (`//go:embed`) kompilierte Go-Desktop-App (rahmenloses App-Fenster + installierbare PWA) mit netzwerkfähiger Remote-WebUI (`0.0.0.0:3333`), **vollständigem Git-Client (`v1.13.0`, `/git-client` & `zenit-ops git`)** (komplettes Klonen inkl. visuellem Ordner-Browser, `--branch`/`--depth`/`--recurse-submodules`, SSH→PAT-HTTPS, `git init`, Split-View Staging/Unstaging/Discard/Diff/Commit/Amend/Commit+Push, durchsuchbare Commit-Historie & Diff-Inspektor, Cherry-Pick/Revert/Reset, Branch-Management, Merge/Rebase & Konfliktlösung inkl. Ours/Theirs/KI-Fix, Stash-Manager, Remotes & Submodules), **kompletter GitHub- & GitLab-Integration inkl. Custom Instances, Token-Pull/Push & End-to-End Release-Publishing (`v1.11.0–v1.12.0`, `/git-forge`, `/releases` & `zenit-ops forge`)** (GitHub.com, GitHub Enterprise Server `/api/v3`, GitLab.com & beliebige Self-Hosted GitLab-Instanzen `/api/v4` mit Nested Subgroups, optionalem Self-Signed TLS, maskierter `0600`-PAT-Verwaltung, Token-authentifiziertem `fetch`/`pull`/`push`/Branch-/Tag-Sync inkl. SSH→PAT-HTTPS-Fallback, Auto-Remote-Detection, Issues, Pull-/Merge-Requests, CI/CD-Logs & 1-Klick-KI-Debug, SemVer-Release-Planung mit Conventional-Commits-Changelog, `CHANGELOG.md`-Auto-Update, annotierten Tags & 1-Klick-GitHub/GitLab-Release-Publishing, Remote-Repo-Suche, 1-Klick-Klonen & Multi-Repo-Pipeline Linked PRs/MRs), **Subagent- & Organisator-Agent-Architektur v2 (`v1.10.0`)** (deklarative `.agent/agents/*.md`-Personas mit YAML-Frontmatter, parallele Verzeichnis-Lanes & Worktree-Subagent-Spawner, Hybrid-Organisator mit Zero-LLM Graph-Pre-Plan + Master-Dekomposition, DAG-Fan-In-Barrieren, Run-Blackboard, automatischer Read-Only-Verifier & SPOC-Synthese, Static Diff-Review Gate, Auto-Healing `postHook`, Stall-Watchdog, Live-Observability sowie hierarchischem Span-Tracing), **herstellerunabhängigem `.agent/`- & `.agentignore`-Standard inkl. automatischer Startup-Migration & 1-Klick-Migrations-UI**, **Code Knowledge Graph Engine v5+ (`/graph`)** inkl. **Autonomous Background Pipeline**, **API Endpoint Studio (`/api-studio`)**, **Browser A11y- & Perf-Audits (`/browser`)**, **100 % secret-freien Team-Blueprints (`/cockpit`)**, **Closed-Loop DevStack (`/services`)**, **Git Worktree Sandboxes (`/worktrees`)**, **KI-Umgebungs-Architekt (`/env-setup` & `zenit-ops init-ai`)** und nativem **68-Tool MCP-Server**.

Zenit Ops richtet komplette AI-Entwicklungsumgebungen für beliebige Repositories vollautomatisch nach dem **generischen `.agent/`-Standard** ein (Deep Stack Fingerprinting, 12 kuratierte MCP-Server, Live-JSON-RPC-Probing & interaktiver Tool-Playground, sicheres Multi-Client-Merging, Stack-Regeln, Subagents, **automatische nicht-destruktive Migration von `.agents/` / `.agentsignore` / optionalem `.claude/` beim Start sowie per `zenit-ops migrate-agent` / `zenit_migrate_agent` / `/env-setup`** & autonomer `env-architect`), pflegt per **Live Background Watcher**, **Startup Pre-Warm** und **Autonomous Background Pipeline** (Auto-Duplicate Clone Alerts, automatische `.zenit-graph/history.jsonl`-Snapshots, automatischer Refresh des kompakten **`.zenit-graph/agent-brief.md`** sowie automatisches idempotentes **Graph-to-Memory LTM-Learning** mit `source: "codegraph-auto"`) einen inkrementellen, multi-core-geparsten **Code Knowledge Graph** (persistenter `<0,1 ms` Hot-`GraphIndex`, **Token-Budgeted Agent Brief** per `zenit_graph_brief` / `GET /api/workspaces/{id}/graph/brief` / `zenit-ops graph-brief`, **Semantische Code-Ähnlichkeit & Clone-Radar** per pure-Go TF-IDF + 5-Gramm FNV-1a Token-Shingles mit Inverted-Index Upper-Bound Pruning, **In-Memory Git-Ref Architektur-Diff** via `git cat-file --batch` ohne Working-Tree-Checkout, **Symbol-Level Refactor-Vorschau** mit Word-Boundary-Referenzkarte & Namenskonflikt-Detektor, **Live Engine Performance Benchmark** Cold vs. Warm + µs-Latenzen & Note `S–C`, **GQL-Lite-Abfragesprache** inkl. 8 Presets, **Frontend↔Backend API-Contract-Drift-Radar**, **Zero-LLM 5-Phasen-Aufgaben-Planer**, **Multi-Path Call-Chain Tracer** mit Mermaid, proaktive **Background-Intel-Alerts** in `.zenit-graph/intel_digest.json`, Tarjan-Zyklen, PageRank, Git-Churn-Hotspots, Blast-Radius-Simulation, Smart Context Packer mit 70–90 % Token-Ersparnis, emergente Community-Detection mit Modularity $Q$ & Misplaced-File-Erkennung, deklarative Architektur-Guardrails in `.agent/arch-rules.json` inkl. CI `--strict` Gate, zeitlicher Architektur-Verlauf & Drift-Diff, K-Hop Subgraph-Extraktor, Mermaid/DOT/Markdown-Export & Federated Multi-Repo Links), startet und überwacht lokale Dev-Services, Docker-Compose-Stacks sowie `.env`/Secret-Hygiene, erkennt und testet Backend-APIs direkt im eingebauten **API Endpoint Studio**, orchestriert Single- und Multi-Repo-Projekte mit CLI-Coding-Agenten (**Google Antigravity**, **Claude Code**, **Codex CLI**, **Gemini CLI** & Custom CLIs) über isolierte Git Worktrees und einen typisierten Go-Event-Bus, prüft Web-Apps live im **Headless-CDP-Browser** inkl. A11y-/Perf-Audits und bündelt Langzeit-Speicher, Qualitäts-Gates, Diff-Review, Team-Blueprints, Kubernetes, SSH und Release-Planung in einer Oberfläche.

> **Weiterführende Entwickler-Guides:**
> - **Multi-Repo Quickstart-Guide mit Screenshots: Backend + Frontend + `zenitdaemon` + `zenit-ui` einrichten & ersten Auftrag starten (`v1.9.0+`)** → [docs/MULTI_REPO_QUICKSTART.md](docs/MULTI_REPO_QUICKSTART.md)
> - **Code Knowledge Graph Engine v5+ (`/graph`), Autonomous Background Pipeline, Agent Brief (`agent-brief.md`), Similarity & Clone-Radar, Git-Ref Arch Diff, Refactor-Preview, Auto-Memory, Live Benchmark, GQL-Lite, Contracts, Planer & alle 68 MCP-Tools (`v1.13.1`)** → [docs/CODE_GRAPH_ENGINE.md](docs/CODE_GRAPH_ENGINE.md)
> - **API Endpoint Studio (`/api-studio`), Browser A11y/Perf Audits & 100 % secret-freie Team-Blueprints** → [docs/API_STUDIO_AUDITS.md](docs/API_STUDIO_AUDITS.md)
> - **Closed-Loop DevStack (`/services`), Docker Quick-Ops, EnvVault, Git Worktrees (`/worktrees`) & Live MCP Prober** → [docs/DEVSTACK_WORKTREES.md](docs/DEVSTACK_WORKTREES.md)
> - **KI-Umgebungs-Architekt (`/env-setup`), Generischer `.agent/`-Standard, Auto-Migration (`migrate-agent`) & `zenit-ops init-ai`** → [docs/AI_ENVIRONMENT_ARCHITECT.md](docs/AI_ENVIRONMENT_ARCHITECT.md)
> - **Antigravity (`agy`) mit Gemini 4 Neon + Hydrogen, nativem MCP-Server (68 Tools) & Browser-QA (`qa-browser`)** → [docs/ANTIGRAVITY_MCP_BROWSER.md](docs/ANTIGRAVITY_MCP_BROWSER.md)

---

## Kernfunktionen (`v1.13.1`)

### 0. Vollständiger Git-Client (`v1.13.0`, `/git-client` & `zenit-ops git`)
- **Komplettes Klonen & `git init` (auch ohne Workspace)**: Klone beliebige HTTPS-/SSH-URLs oder suche direkt in deinen konfigurierten GitHub-, GitHub-Enterprise- und Self-Hosted-GitLab-Instanzen — inkl. **visuellem Ordner-Browser** (`/api/fs/browse`), `--branch`, Shallow Clone (`--depth`), `--recurse-submodules`, In-Memory-PAT-Auth (`useTokenHttps` & automatischer SSH→PAT-Fallback) und optionalem **1-Klick als Workspace öffnen** sowie `git init` mit `.gitignore`-Vorlagen (`node`/`go`/`python`/`generic`), `README.md`, Initial-Commit und `origin`-Remote.
- **Split-View Staging, Live-Diff & Commit-Composer**: Dateigenaues **Stagen / Unstagen / Verwerfen** (inkl. Untracked-Diff-Vorschau & Unborn-HEAD-Unterstützung), farbcodierter Unified-Diff-Viewer, Commit-Subject + Body, **`--amend`** und **1-Klick Commit & Push (Token)**.
- **Commit-Historie, Diff-Inspektor & Rewrite-Aktionen**: Durchsuchbarer Commit-Verlauf (`query`, `branch`, `author`), Commit-Details mit Dateistatistik (`+add`/`-del`) & Diff sowie **Cherry-Pick**, **Revert**, **Reset (`soft`/`mixed`/`hard`)**, **Branch ab Commit** und **Tag ab Commit**.
- **Branches, Merge, Rebase, Konflikte, Stash, Remotes & Submodules**: Vollständiges Branch-Management (Create, Checkout, Merge `--no-ff`/`--squash`, Rebase, Umbenennen, Lokal- & Remote-Löschen mit Token), **Konflikt-Banner** bei aktivem Merge/Rebase/Cherry-Pick/Revert mit **Ours / Theirs / Als gelöst markieren / Mit KI lösen / `--continue` / `--abort`**, kompletter **Stash-Manager** (Save mit Untracked/Keep-Index, Diff, Apply, Pop, Drop), Remote-CRUD (`origin`, `upstream`), Submodule-Sync (`--init --recursive`) & Tag-Löschen (lokal + Remote).
- **CLI (`zenit-ops git`) & 4 neue MCP-Tools (68 MCP-Tools gesamt)**: `zenit-ops git clone|init|status|stage|unstage|commit|log|show|branches|merge|rebase|cherry-pick|revert|stash|remotes` sowie `zenit_git_clone`, `zenit_git_changes`, `zenit_git_history`, `zenit_git_branch_stash`.

### 0a. Komplette GitHub & GitLab Integration inkl. Custom Instances, Token-Pull/Push & Release-Publishing (`v1.11.0–v1.12.0`, `/git-forge`, `/releases` & `zenit-ops forge`)
- **GitHub.com, GitHub Enterprise Server & GitLab.com + Custom Self-Hosted GitLab**: Reines Go `net/http` (`internal/gitforge`) ohne externe CLI-Pflicht — unterstützt `github.com`, selbstgehostetes GitHub Enterprise (`<baseUrl>/api/v3`), `gitlab.com` sowie beliebige Self-Hosted GitLab-Instanzen (`<baseUrl>/api/v4`) inkl. verschachtelter Subgroups (`group/subgroup/repo`), optionalem Self-Signed TLS (`insecureSkipVerify`) und strikt maskierter, atomarer Token-Speicherung (`~/.zenit-ops/forges.json`, `0600`).
- **Token-authentifiziertes Git Pull, Push, Fetch, Branches & Tags (`v1.12.0+`)**:
  - Alle Pull-, Push-, Fetch- und Tag-Push-Operationen (sowohl im Tab **Git Sync (Pull & Push)** unter `/git-forge` als auch in **Git Studio** (`/git-client`), `/repos`, per REST, CLI und MCP) authentifizieren sich automatisch mit dem konfigurierten GitHub-/GitLab-PAT **rein über Prozess-Umgebungsvariablen** (`GIT_CONFIG_COUNT` mit strikt auf den Ziel-Host gescoped `http.<scheme>://<host>/.extraHeader`, `credential.helper=`, optional `http.<origin>/.sslVerify=false`) — der Token erscheint **niemals** in `.git/config` oder `/proc/<pid>/cmdline`, wird gegen strikte Host-Übereinstimmung (`instanceID` ↔ Ziel-URL) verifiziert und aus jeder Ausgabe/Fehlermeldung redigiert.
  - **SSH → PAT-HTTPS Fallback**: Selbst bei per SSH geklonten Repositories kann optional (oder automatisch bei SSH-Auth-Fehler) direkt über den hinterlegten GitHub-/GitLab-Token per HTTPS gepullt und gepusht werden.
  - Inkl. optionalem **Rebase / Autostash**, **Vorab-Commit vor dem Push**, **Upstream-Tracking (`-u`)**, **Tag-Push (`--tags`)**, **Branch-Wechsel / Branch-Erstellung** und **Schnell-Tagging**.
- **Release-Planung, Tags, Changelog & 1-Klick-Publishing (`v1.12.0`, `/releases` & `/git-forge`)**:
  - **SemVer-Versionsvorschläge**: Automatische Berechnung von `Patch`, `Minor`, `Major`, `Pre-Release` und empfohlener Version anhand von Conventional Commits (inkl. Breaking-Change-, Feature-, Fix- & Security-Analyse).
  - **Conventional-Commits-Changelog & Compare-Links**: Gruppiert Commits sauber nach Breaking Changes, Features, Bugfixes, Sicherheit, Refactoring & Doku inkl. direktem GitHub- (`/compare/...`) bzw. GitLab-Compare-Link (`/-/compare/...`), 1-Klick-KI-Verfeinerung und atomarer, Symlink-sicherer `CHANGELOG.md`-Aktualisierung.
  - **1-Klick End-to-End Release-Pipeline**: Führt frei konfigurierbar alle Schritte am Stück aus — `CHANGELOG.md` idempotent aktualisieren → committen → Branch mit Token pushen → annotierten Git-Tag erstellen → Tag mit Token pushen → offizielles **GitHub Release / GitLab Release** (Draft / Pre-Release / Final) veröffentlichen — inkl. Schritt-für-Schritt-Status, Release-Checkliste und Vergleich lokaler Tags vs. veröffentlichter Remote-Releases.
- **Einheitliches DevOps-Cockpit (`/git-forge`)**: Instanzverwaltung + Live-Verbindungstest & Auto-Detection, **Pull Requests & Merge Requests** (inkl. Cross-Repo Linked PRs/MRs aus Multi-Repo-Pipelines), **Issues & 1-Klick „Mit KI lösen“**, **CI/CD (GitHub Actions & GitLab CI)** inkl. Logs, Retry & **„Mit KI debuggen“**, **Git Sync (Pull & Push)**, **Release-Planung & Changelog** sowie **Remote-Repos & 1-Klick-Klonen**.
- **CLI (`zenit-ops forge`) & 9 Forge-MCP-Tools (68 MCP-Tools gesamt)**: Vollständige Steuerung über `zenit-ops forge list|add|remove|test|detect|issues|prs|ci|status|fetch|pull|push|tag|changelog|release [--json]` sowie `zenit_forge_instances`, `zenit_forge_issues`, `zenit_forge_prs`, `zenit_forge_pipelines`, `zenit_forge_releases`, `zenit_forge_repos`, `zenit_forge_git_sync`, `zenit_forge_changelog` und `zenit_forge_release_publish`.

### 0a. Subagent- & Organisator-Agent-Architektur v2, Live-Observability & Auto-Healing (`v1.10.0–v1.10.5`)
- **Deklarative `.agent/agents/*.md`-Personas & Guardrails**: Jede Subagent-Datei unterstützt strukturiertes YAML-Frontmatter (`name`, `role`, `access`, `modelTier`, `timeoutSec`, `maxTokens`, `allowedTools`, `rules`, `worktree`), wird zur Laufzeit in Runner & Pipeline geladen und mit gefilterten `.agent/rules/*.md`-Regeln sowie Read-Only-Guardrails (`--permission-mode plan` / `--sandbox read-only` + Post-Run Dirty-Check) injiziert.
- **Parallele Verzeichnis-Lanes & On-Demand Subagent-Spawner (`/mission-control`)**: Der Runner schlüsselt Ausführungslanes nach `(workspaceID, path)` — isolierte Worktrees und Multi-Repo-Layer laufen echt parallel (bis zu 4 parallele Subagents, direkt start-/stoppbar in `/mission-control`, per REST und über 6 MCP-Tools).
- **Hybrid Organisator-Agent (`AutoPlan`), DAG-Fan-In, Auto-Healing & Live-Daten (`/pipelines`)**: Kombiniert deterministische **Zero-LLM Graph-Vorplanung**, Master-Dekomposition, Fan-In-Barrieren, Aktivitäts-/Stall-Watchdog, direktes Weiterführen abgebrochener/fehlgeschlagener Läufe, Live-Observability-Stream (Echtzeit-Agent-Output + Worktree-Monitor), automatische `postHook`-Selbstheilung (inkl. `node_modules`-Symlinking, transient Retry & Skip-Hook) sowie Panic-Recovery.
- **Provider-agnostisches Tier-Routing & Hierarchisches Tracing**: Automatisches Tier-Routing (`high` / `medium` / `low` / `fast`) über Antigravity, Claude Code, Codex CLI und Gemini CLI sowie `RunID`/`SpanID`/`ParentSpanID`/`Subagent`-Tracing im Event-Bus.

### 0b. Herstellerunabhängiger `.agent/`-Standard & Automatische Migration (`v1.9.0`)
- **Kanonisches `.agent/`- & `.agentignore`-Layout**: Alle Workspace-Agent-Artefakte (`.agent/rules/`, `.agent/agents/`, `.agent/mcp.json`, `.agent/arch-rules.json`, `.agent/memory.md`, `.agent/HANDOFF.md`) sowie Ausschlussregeln (`.agentignore`) folgen dem einheitlichen, vendor-neutralen `.agent/`-Standard — vollständig kompatibel mit Antigravity, Codex CLI, Gemini CLI, Claude Code, Cursor & VS Code.
- **Automatische Migration beim Server-/Daemon-Start**: Beim Start von `zenit-ops` migriert `Store.MigrateAllWorkspaces()` bestehende Workspaces und Layer automatisch und **100 % nicht-destruktiv** von `.agents/` → `.agent/` und `.agentsignore` → `.agentignore`, bereinigt leere Legacy-Ordner und importiert vorhandene Alt-Regeln/Subagents/MCP-Server (z. B. aus `.claude/` oder `CLAUDE.md`) read-only nach `.agent/` — bestehende Zieldateien werden niemals überschrieben.
- **1-Klick-UI, CLI, REST & MCP**: Dry-Run-Vorschau und direkte Migration jederzeit über das **Auto-Migration-Panel in `/env-setup`**, im Terminal via **`zenit-ops migrate-agent [pfad] [--dry-run] [--no-claude] [--keep-legacy]`**, per REST (`POST /api/workspaces/{id}/agent/migrate`) oder direkt für AI-Agenten über das MCP-Tool **`zenit_migrate_agent`**.

### 1. Code Knowledge Graph Engine v5+: Autonomous Background Pipeline, Agent Brief, Similarity, Diff, Refactor & GQL (`/graph`)
- **Autonomous Background Pipeline (0 LLM-Calls)**: Jeder Background-Intel-Sweep (`Engine.StartBackgroundIntelLoop`, leerlauffrei) führt automatisch vier kontinuierliche Automationsstufen aus: **Auto-Duplicate Clone Alerts** (proaktive Clone-Warnungen aus dem Duplikat-Radar), **Auto-History-Snapshots** (`.zenit-graph/history.jsonl`), **Auto-Refresh von `.zenit-graph/agent-brief.md`** sowie **automatisches idempotentes Graph-to-Memory LTM-Learning** (`source: "codegraph-auto"` in `internal/memory/Store` + `.agent/memory.md`).
- **Token-Budgeted Agent Brief (`graph-brief`, `zenit_graph_brief` & `GET /api/workspaces/{id}/graph/brief`)**: Destilliert den gesamten Code Knowledge Graph mit **0 LLM-Calls** in ein kompaktes Markdown-Orientierungs-Briefing (~500–800 Tokens Standard) inkl. Architektur-Health (`A–F`), Modularity $Q$, API-Contract-Coverage, Top-God-Nodes, wichtigsten Subsystemen, aktiven Warnungen und empfohlenen MCP-Tools — optional atomar persistiert in **`.zenit-graph/agent-brief.md`** (mit striktem Schutz sensibler Pfade wie `.env` & `.git/`).
- **Semantische Code-Ähnlichkeit & Clone-Radar (`graph-similar` — 0 LLM-Calls)**: Pure-Go **TF-IDF + 5-Gramm FNV-1a Token-Shingles** mit **Inverted-Index Upper-Bound Pruning** finden semantisch verwandte Dateien sowie Copy-Paste-/Near-Duplicate-Clones inkl. Schweregrad & Refactoring-Empfehlung.
- **In-Memory Git-Ref Architektur-Diff (`graph-diff`)**: Vergleicht den Workspace per `git show <ref>:<file>` gegen beliebige Git-Refs (`HEAD~1`, `main`, Release-Tags) **ohne Working-Tree-Checkout** und liefert Symbol-, Import-, Komplexitäts-, Zyklus- und API-Routen-Deltas samt Risiko-Score.
- **Symbol-Level Refactor-Vorschau, Graph-to-Memory Auto-Learning & Live Benchmark (`graph-bench`)**: Schreibfreie Word-Boundary-Referenzkarte mit **Namenskonflikt-Detektor**, zeilenweiser Dry-Run-Umbenennung, Blast-Radius & empfohlenen Tests; idempotente **Graph-to-Memory Upserts** (`source: "codegraph-auto"`) in `internal/memory/Store`; sowie **Live Performance Benchmark** (Cold vs. Warm Incremental Build, Speedup, Cache-Hit-Rate, µs-Latenzen & Note `S–C`).
- **GQL-Lite Structured Graph Query Language (`graph-query` — µs-Queries)**: Filtert Knoten & induzierte Kanten in Mikrosekunden über den Hot `GraphIndex` (`kind:`, `lang:`, `subsystem:`, `degree:>N`, `pagerank:`, `complexity:`, `commits:`, `has:`/`!has:`, `calls:`, `called_by:`, `cycle:`, `orphan:`, `hotspot:`, `sort:`, `limit:`) inkl. **8 kuratierter Schnell-Presets** und Canvas-Hervorhebung.
- **Frontend↔Backend API Contract Drift Radar (`graph-contracts`)**: Gleicht Frontend-TS/JS-API-Calls gegen erkannte Backend-HTTP-Routen ab, meldet **defekte Frontend-Aufrufe** und **ungenutzte Backend-Routen** inkl. Abdeckung (`%`) & Note (`A–F`) und funktioniert per `zenit-ops graph-contracts --strict` direkt als CI-Gate.
- **Zero-LLM Graph-Powered Aufgaben- & Test-Planer (`graph-plan`) & Multi-Path Call-Chain Tracer**: Erstellt deterministische, topologisch sortierte **5-Phasen-Ausführungspläne** (`types_contracts` → `backend_domain` → `backend_api` → `frontend_ui` → `verification`) inkl. Risiko-Score, Co-Change-Checkliste, Test-Befehlen & `planMarkdown` sowie **bis zu 5 distinkte Call-Chains** mit Mermaid-Export.
- **Multi-Core Inkrementeller Parser, Hot `GraphIndex` (<0,1 ms) & Startup Pre-Warm (0 LLM-Calls)**: Parst Go-ASTs, TypeScript/Angular, JS, Python, Rust, Routen & Schemas parallel über alle CPU-Kerne mit `.zenit-graph/cache.json`-Cache, Deep Call-Graph (`CALLS`, `INJECTS`, `USES_TYPE`, `TESTS`), `<0,1 ms` BM25+PageRank-Suche und automatischem **Startup Pre-Warm**.
- **Architektur-Guardrails (`graph-guard`), Emergente Communities, Verlauf/Drift & Export (`graph-history`, `graph-export`)**: Deklarative Regeln in `.agent/arch-rules.json` (+ CI `--strict` Gate), LPAm-Communities (Modularity $Q$, Bridge-Nodes & Misplaced File Detector), `.zenit-graph/history.jsonl`-Drift-Verlauf, K-Hop Subgraphen sowie Mermaid-/DOT-/Markdown-Export.
- **Analytics, Git-Intelligenz, Blast-Radius (`graph-impact`) & Smart Context Packer (`graph-pack` — 70–90 % Token-Ersparnis)**: PageRank, Tarjan SCC Zyklen, Robert-C.-Martin-Kopplung (`Ca`/`Ce`/`I`), Git-Churn-Hotspots, Co-Change-Kopplung, Live-Git-Diff-Impact, Token-budgetiertes Packing, Live Background Watcher, interaktiver Canvas, Federated Multi-Repo & 1-Klick AI-Repo-Optimizer (erstellt `.agent/` & `.agentignore`, schützt `.env` & `.git/` strikt). Details siehe [docs/CODE_GRAPH_ENGINE.md](docs/CODE_GRAPH_ENGINE.md).

### 2. API Endpoint Studio, Browser A11y/Perf Audits & Team-Blueprints
- **API Endpoint Studio (`/api-studio`)**: Statische Auto-Route-Discovery über alle Repos/Layer (**Go `net/http`/Gin/Echo/Chi, Express, NestJS, FastAPI, Flask & OpenAPI**), integrierter Live-HTTP-Runner mit **6 Assertion-Typen** (`status_eq`, `status_2xx`, `body_contains`, `json_field_eq`, `latency_lt_ms`, `header_exists`), automatischer Secret-Redaction (`[REDACTED]`) in gespeicherten Requests/Historie und **1-Klick KI-Debug** inkl. Handler-Datei & Zeilennummer.
- **Browser Accessibility, Performance & DOM-Hygiene Audits (`/browser`)**: Lighthouse-inspirierte Live-Audits im Headless-Chromium mit Scores (`0–100`), Note **A–F**, Performance-KPIs (`TTFB`, `DOMContentLoaded`, `Load`, `DOM-Knoten`, fehlende Alt-Texte, unbeschriftete Controls, doppelte IDs), exakten CSS-Selektor-Findings und **1-Klick „Audit-Probleme mit KI beheben“**.
- **100 % Secret-freie Team-Blueprints (`/cockpit`)**: Exportiert Policies, gepinnte ADRs/Memory, Custom-Services, gespeicherte API-Requests und relative Layer-Strukturen als portables JSON (`zenit-ops-blueprint/v1`) garantiert ohne Tokens/Keys/`.env` — inklusive selektivem Import und risikofreiem **Trockenlauf (Dry-Run)**. Details siehe [docs/API_STUDIO_AUDITS.md](docs/API_STUDIO_AUDITS.md).

### 3. Closed-Loop DevStack, Docker Quick-Ops & EnvVault (`/services` & `zenit-ops env-check`)
- **Auto-Discovery & Process Manager**: Erkennt Frontend-, Backend-, Datenbank- und Worker-Dienste automatisch (inkl. Multi-Repo-Layer & eigener Custom-Services), startet/stoppt/restartet Dienste einzeln oder gesamt (saubere Prozessgruppen), überwacht HTTP-Health/Latenz und warnt im **Port-Radar** vor Port-Konflikten.
- **Live Logs & 1-Klick KI-Debug**: Strukturiertes `stdout`/`stderr`-Streaming mit Error-/Warn-Zählern und 1-Klick-Übergabe abgestürzter Services inkl. Log-Kontext an einen KI-Debug-Agenten in `/mission-control`.
- **Docker & Compose Quick-Ops**: Zeigt Docker-Daemon-/Compose-v2-Status, steuert Container (`start`, `stop`, `restart`, Live-Logs) und erkannte Compose-Stacks (`up`, `down`, `restart`, `ps`).
- **`.env` & Secret Hygiene (EnvVault)**: Strikt maskierte Darstellung sensibler Variablen, Soll-/Ist-Abgleich gegen `.env.example`, Health-Score (0–100 %), `.gitignore`-Guard, **Secret Leak Radar** und 1-Klick-Sync — auch im Terminal per `zenit-ops env-check`. Details siehe [docs/DEVSTACK_WORKTREES.md](docs/DEVSTACK_WORKTREES.md).

### 4. Parallele Git Worktree Sandboxes (`/worktrees` & `zenit-ops worktree`)
- **Isolierte Agenten-Sandboxes**: Erstellt dedizierte Git Worktrees auf eigenen Branches (Standard `agent/<name>`) pro Repository oder Multi-Repo-Layer — mehrere KI-Agenten arbeiten parallel ohne den Main-Branch zu verschmutzen.
- **Kompletter Sandbox-Lifecycle**: Status-Badges (`Main`, `Managed`, `Detached`, Dirty/Untracked, Ahead/Behind), integrierter **Diff- & Stat-Viewer**, Inline-**Agent starten** direkt im Worktree (mit Link zu `/mission-control`), 1-Klick **In Main mergen**, geschütztes **Entfernen** (optional `--force`) und **Prune** — auch per `zenit-ops worktree`.

### 5. KI-Umgebungs-Architekt, `.agent/` Auto-Migration, Live MCP Prober & Tool-Playground (`/env-setup` & `zenit-ops init-ai`)
- **1-Klick Auto-Migration auf `.agent/` (`v1.9.0`)**: Direkt im Kopfbereich von `/env-setup` lassen sich bestehende `.agents/`-Ordner, `.agentsignore` und optionale Legacy-Konfigurationen per **Dry-Run** prüfen und mit 1 Klick nicht-destruktiv in den generischen `.agent/`-Standard überführen.
- **2-stufiger Einrichtungs-Workflow**:
  1. **Stufe 1 (Deterministisch, 0 LLM-Calls, Dry-Run-fähig):** Analysiert beliebige Single- oder Multi-Repo-Projekte per **Deep Stack Fingerprinting** (Angular, Angular + `zenit-ui`, React, Next.js, Vue, Svelte, Go, Node/TS, Python, Rust, PostgreSQL/SQLite/Mongo/Redis, Docker/Kubernetes, Playwright + eigene Projekt-Hinweise & Stack-Overrides).
  2. **Stufe 2 (Autonomer `env-architect`-Agent auf `gemini-4-neon`):** Inspiziert optional das reale Repository inkl. Code Knowledge Graph und verfeinert `AGENTS.md`, `CONTRACTS.md`, Stack-Regeln, Subagents und Langzeit-Speicher-ADRs gezielt auf das Projektziel.
- **Kuratierter 12-Server-MCP-Katalog + Custom-MCPs**: Empfiehlt und konfiguriert automatisch passende MCP-Server (`zenit-ops` 68-Tool-Core, `@angular/cli mcp`, `context7`, `playwright`, `github`, `postgres`, `sqlite`, `docker`, `kubernetes`, `sequential-thinking`, `fetch`, `filesystem`) sowie eigene `stdio`-/`http`-Server inkl. Live-Vorschau.
- **Live MCP Prober & Interaktiver Tool-Playground**: Testet konfigurierte MCP-Server real per JSON-RPC-2.0-Handshake (`initialize` + `tools/list`) inkl. Latenz, Protokollversion und entdeckten Tools (auch via `zenit-ops mcp-probe`) und erlaubt den direkten Live-Aufruf aller **68 nativen MCP-Tools** mit JSON-Argumenten und Laufzeitmessung.
- **Sicheres Multi-Client-Merging ohne Überschreiben**: Schreibt und mergt nicht-destruktiv in bis zu **7 Client-Ziele** (`.agent/mcp.json`, Cursor `.cursor/mcp.json`, VS Code `.vscode/mcp.json`, `.mcp.json`, Antigravity `~/.gemini/antigravity/mcp_config.json`, Gemini CLI `~/.gemini/settings.json`, Codex `~/.codex/config.toml`) unter striktem Schutz sensibler System- & Geheimnispfade (`.env`, `.git/`). Details siehe [docs/AI_ENVIRONMENT_ARCHITECT.md](docs/AI_ENVIRONMENT_ARCHITECT.md).

### 6. Multi-Provider AI Orchestration & Smart Routing
- **Google Antigravity (`agy -p`)**: Live-Erkennung installierter Modelle via `agy models` (kombiniert mit kuratierten Metadaten), **Gemini 4 Neon + Hydrogen Smart Routing** und automatische **Retry-Eskalation**:
  - Planner-/Architektur-/QA-Rollen (`backend`, `ui-lib`, `architect`, `api`, `infra`, `qa-browser`, `qa`, `e2e`) laufen standardmäßig auf `gemini-4-neon` (`high`) und eskalieren bei Retries automatisch auf `gemini-4-neon-xhigh`.
  - Execution-Rollen (`frontend`, `daemon`, `worker`, `service`, `cli`, `docs`, `tests`) laufen ~4× quota-effizienter auf `gemini-4-hydrogen` (`high`) und eskalieren bei Retries auf `gemini-4-neon` (`high`).
- **Weitere Provider**: **Claude Code** (`claude --output-format stream-json`), **OpenAI Codex CLI** (`codex`), **Gemini CLI** (`gemini`) sowie beliebige **Custom CLIs** — jederzeit pro Workspace, Session oder Pipeline-Layer umschaltbar.

### 7. Multi-Repo Solutions & 4-/5-Agenten-Pipelines (`/pipelines`, `/setup`)
- Verbinde beliebig viele Git-Repositories zu einer zusammenhängenden **Multi-Repo Solution** (z. B. **4-Agenten-Preset** `Backend → Frontend + Daemon ↔ zenit-ui` + optionaler **5. Agent `qa-browser`** für automatische Browser-QA + skalierbare Worker).
- **Isolierte Git Worktrees**: Jeder Pipeline-Layer arbeitet auf seinem eigenen Branch & Worktree (`~/.zenit-ops/worktrees/<run-id>/`) ohne Konflikte im Haupt-Checkout.
- **API-Contract-Diff-Gating**: Downstream-Layer (`frontend`, `daemon`) werden optional nur dann ausgelöst, wenn definierte Contract-/API-Dateien (`CONTRACTS.md`, `watchPatterns`) tatsächlich geändert wurden.
- **Human-in-the-Loop Q&A & Approval-Gates**: Explizite Freigaben für geschützte Upstream-Repos (z. B. `zenit-ui`) sowie strukturierte Rückfragen bei `BLOCKED`-Agenten.
- **Cross-Repo Diff Review & 1-Klick Linked PRs**: Einheitliche Diff-Prüfung über alle geänderten Repositories eines Pipeline-Laufs und verknüpfte Pull Requests über `gh`.

### 8. Eingebauter CDP-Browser, A11y/Perf Audits & Autonome Browser-QA-Agenten (`/browser`)
- Direkte Steuerung eines lokal installierten **Headless Chrome / Chromium / Edge / Brave** über das Chrome DevTools Protocol (CDP, optional per `ZENIT_BROWSER_BIN` steuerbar): Navigate, kompakter DOM-Snapshot, Click, Type, JavaScript-Eval, Viewport-Wechsel, PNG-Screenshots sowie Live-Sammlung von Konsolenfehlern, JS-Exceptions und HTTP-4xx/5xx-Netzwerkfehlern.
- **Deklarative E2E-Szenarien**: 3 fertige Presets (`smoke`, `responsive`, `ui`) plus eigener Schritt-Editor (`navigate`, `wait`, `click`, `type`, `assert_text`, `assert_selector`, `assert_no_console_errors`, `assert_no_network_errors`, `screenshot`, `eval`, `viewport`) mit persistenter Laufhistorie.
- **A11y, Performance & DOM-Hygiene Audits**: Bewertet Barrierefreiheit, TTFB/Load-Zeiten und DOM-Hygiene mit Note `A–F`, zeigt exakte CSS-Selektoren pro Befund und startet per 1 Klick die KI-Behebung in `/mission-control`.
- **Autonomer `qa-browser`-Agent**: Closed-Loop-Workflow (**Testen → Code-Fix → Live-Re-Verifikation**). Startbar über `/browser` (inkl. optionalem Vorab-Smoke-Test und 1-Klick-Übernahme fehlgeschlagener E2E-Schritte) oder als 5. Layer in Multi-Repo-Pipelines.

### 9. Nativer MCP-Server (`zenit-ops mcp` — 68 Live-Tools)
- Implementiert das **Model Context Protocol (JSON-RPC 2.0 über Stdio)** ohne externe Laufzeitabhängigkeiten und macht Zenit Ops direkt für externe AI-Clients nutzbar:
  - **4 Git-Client-Tools (`v1.13.0`)**: **`zenit_git_clone`**, **`zenit_git_changes`**, **`zenit_git_history`**, **`zenit_git_branch_stash`**
  - **9 GitHub & GitLab Forge-, Sync- & Release-Tools (`v1.11.0–v1.12.0`, inkl. Custom Instances)**: **`zenit_forge_instances`**, **`zenit_forge_issues`**, **`zenit_forge_prs`**, **`zenit_forge_pipelines`**, **`zenit_forge_releases`**, **`zenit_forge_repos`**, **`zenit_forge_git_sync`**, **`zenit_forge_changelog`**, **`zenit_forge_release_publish`**
  - **6 Subagent- & Pipeline-Orchestrierungs-Tools (`v1.10.0`)**: **`zenit_agents_list`**, **`zenit_subagent_spawn`**, **`zenit_subagent_status`**, **`zenit_subagent_result`**, **`zenit_subagent_cancel`**, **`zenit_pipeline_start`**
  - **25 Code-Graph-Tools (4 Core + 6 Engine v2 + 5 Engine v3 + 5 Engine v4 + 4 Engine v5 + 1 Agent Brief)**: `zenit_graph_query`, `zenit_graph_path`, `zenit_graph_explain`, `zenit_graph_report`, `zenit_graph_impact`, `zenit_graph_diff_impact`, `zenit_graph_context_pack`, `zenit_graph_analytics`, `zenit_graph_symbol`, `zenit_graph_hotspots`, `zenit_graph_subgraph`, `zenit_graph_arch_check`, `zenit_graph_communities`, `zenit_graph_history`, `zenit_graph_export`, `zenit_graph_gql`, `zenit_graph_contracts`, `zenit_graph_plan`, `zenit_graph_alerts`, `zenit_graph_callchain`, `zenit_graph_similar`, `zenit_graph_git_diff`, `zenit_graph_refactor_preview`, `zenit_graph_benchmark`, `zenit_graph_brief`
  - **2 Langzeit-Speicher-Tools**: `zenit_memory_search`, `zenit_memory_save`
  - **1 Handoff-Tool**: `zenit_handoff_latest`
  - **2 Task-Board-Tools**: `zenit_tasks_list`, `zenit_task_update`
  - **9 Live-Browser-, QA- & Audit-Tools**: `zenit_browser_navigate`, `zenit_browser_dom`, `zenit_browser_click`, `zenit_browser_type`, `zenit_browser_eval`, `zenit_browser_screenshot`, `zenit_browser_console`, `zenit_browser_test`, `zenit_browser_audit`
  - **3 KI-Umgebungs-Architekt- & Migrations-Tools**: `zenit_env_analyze`, `zenit_env_status`, `zenit_migrate_agent`
  - **5 DevStack-, Worktree- & EnvVault-Tools**: `zenit_service_list`, `zenit_service_logs`, `zenit_worktree_list`, `zenit_worktree_create`, `zenit_env_check`
  - **2 API-Studio-Tools**: `zenit_api_routes`, `zenit_api_request`
- Automatische Provisionierung in bis zu 7 Clients über `/env-setup` & `zenit-ops init-ai`, Live-Handshake-Check über `/env-setup` & `zenit-ops mcp-probe` sowie Copy-Paste-Snippets für **Antigravity, Claude Code, Codex, Gemini CLI & Cursor** per `zenit-ops mcp-config` und in `/providers`. Details siehe [docs/CODE_GRAPH_ENGINE.md](docs/CODE_GRAPH_ENGINE.md), [docs/API_STUDIO_AUDITS.md](docs/API_STUDIO_AUDITS.md), [docs/DEVSTACK_WORKTREES.md](docs/DEVSTACK_WORKTREES.md), [docs/AI_ENVIRONMENT_ARCHITECT.md](docs/AI_ENVIRONMENT_ARCHITECT.md) und [docs/ANTIGRAVITY_MCP_BROWSER.md](docs/ANTIGRAVITY_MCP_BROWSER.md).

### 10. Context-Guard, Handoff-System & Token-Attribution (`/mission-control`, `/telemetry`)
- **Live-Kontext-Druck-Monitor**: Überwacht den aktuellen Token-Verbrauch gegen das praxisnahe Arbeitsfenster des Modells (Warnung ab 65 %, Handoff-Empfehlung ab 75 %, kritisch ab 80 %).
- **Automatischer Sicherheits-Handoff ab 80 %**: Erstellt automatisch (mit 10-Minuten-Cooldown) ein kompaktes Session-Handoff inkl. Git-Status & Graph-Hotspots, synchronisiert `.agent/HANDOFF.md` und erlaubt nahtloses Fortsetzen in einer frischen Session.
- **Live-Kontext-Vorschau mit Toggles**: Vor dem Absenden eines Prompts lassen sich Kontext-Module (Policies, Langzeit-Speicher, Code-Graph, SSH-Kontext) gezielt zuschalten oder abwählen inkl. Token-Vorschau.
- **Token-Attribution („Wofür wurden Tokens verbraucht?“)**: Aufschlüsselung nach Zweck (Pipeline, Chat, Verifier, Autofix etc.), Agent/Layer, Workspace und Top-Runs — ergänzt durch Tages-/Wochen-Budgets mit automatischem Budget-Wächter.

### 11. Tages-Cockpit, Automationen, Qualitäts-Gate, Diff-Reviewer & DevOps
- **Tages-Cockpit (`/cockpit`)**: Kompakte Startansicht mit aktiven Workspaces, Schnellstarts, Multi-Repo-Readiness, Qualitäts-Checks, **Team-Blueprint Export & Import** und Command-Palette (`Ctrl+K`).
- **Hintergrund-Automationen (`/automations`)**: Zeitgesteuerte Jobs & wiederkehrende Checks (Graph-Refresh, Quality-Gate, Handoffs, Agent-Runs) über den eingebauten Go-Scheduler.
- **Qualitäts-Gate & 1-Klick AI-Autofix (`/repos`)**: Automatische Stack-Erkennung (Go, Angular, Node, Rust, Python), Cross-Repo Build-/Test-Prüfung und 1-Klick-Autofix-Übergabe bei Fehlern.
- **Pre-Commit Diff- & Secret-Scanner (`/repos`)**: Prüft geänderte Dateien vor dem Commit auf Secrets, Risiko-Muster und bietet ein optionales KI-Diff-Review.
- **Projekt-Skript-Runner (`/repos`)**: Erkennt `package.json`-, `Makefile`- und Projekt-Skripte und führt sie direkt mit Live-Output aus.
- **Wissen & Organisation**: Kanban-Task-Board (`/tasks`), Langzeit-Speicher für ADRs/Konventionen/Gotchas/API-Contracts (`/memory`), Cross-Repo Code-Suche & TODO-Scanner (`/code`), Regeln & Policy-Presets (`/rules`).
- **DevOps-Module**:
  - **SSH (`/ssh`)**: Key-only `hosts.json`, lokaler SSH Key Vault, SSH-Gruppen für Workspaces/Agent-SSH-Exec und WebSocket-PTY-Terminal.
  - **Kubernetes (`/kubernetes`)**: Read-only `~/.kube/config` & `kubectl`-Inspector, Live-Pod-Logs und 1-Klick AI-Debug.
  - **GitHub & Releases (`/repos`, `/releases`)**: GitHub Issues & CI-Run-Analyse (inkl. AI-Debug), Release-Planer mit Tags, Changelog-Draft, Checklisten und KI-Refine.

---

## Architektur (`v1.13.x`)

```text
+------------------------------------------------------------------------------+
|  Angular 22 + @zenit-hosting/zenit-ui (Dark Mode, Standalone, PWA, Ctrl+K)   |
|  23 Angular-Routen (+ /git-studio → /git-client Redirect):                   |
|  Alltag:       /cockpit | /mission-control | /pipelines | /tasks             |
|                /services | /api-studio | /automations | /browser             |
|                /env-setup | /setup                                           |
|  Git & Rel.:   /git-client | /git-forge | /worktrees | /releases | /repos    |
|  Wissen:       /graph | /memory | /code | /rules | /telemetry                |
|  DevOps/Sys:   /kubernetes | /ssh | /providers                               |
+--------------------------------------+---------------------------------------+
                                       | REST / WebSocket / SSE (Lokal / LAN-Token)
                                       v
+------------------------------------------------------------------------------+
|  Go Single Binary (cmd/zenit-ops + //go:embed internal/webui/dist)           |
|  34 Go-Pakete unter internal/:                                               |
|                                                                              |
|  [Core, API, Embed & CLI]                                                    |
|  - internal/server/      Auth-/Rate-Limit-/CORS-/CSRF-/MaxBytes-Middleware,  |
|                          REST, WS/SSE (CSWSH-geschützt), Desktop-Launcher    |
|  - internal/webui/       //go:embed des Angular-Production-Builds            |
|  - internal/cli/         CLI-Subcommands (git, forge, doctor, init-ai,       |
|                          migrate-agent, env-check, worktree, mcp-probe,      |
|                          graph, graph-impact, graph-health, graph-pack,      |
|                          graph-guard, graph-export, graph-history,           |
|                          graph-query, graph-contracts, graph-plan,           |
|                          graph-similar, graph-diff, graph-bench, graph-brief,|
|                          optimize, handoff, api-routes, audit, mcp,          |
|                          mcp-config, help)                                   |
|  - internal/bus/         Race-sicherer Event-Bus + JSONL + Run/Span-Tracing  |
|  - internal/config/      config.json, Solutions, Harness, Protected-Paths,   |
|                          Subagent-Specs (.agent/agents/*.md) & Auto-Migration|
|  - internal/daemon/      Hintergrund-Daemon, PID/Logs & OS-Autostart         |
|  - internal/updater/     Fail-closed SHA256-verifizierter Release-Updater    |
|                                                                              |
|  [AI-Orchestrierung, Environment Architect, MCP & Browser-QA]                |
|  - internal/envarch/     Deep Stack Fingerprinting, 12-MCP-Katalog,          |
|                          Multi-Client-Merger (7 Clients) & env-architect     |
|  - internal/providers/   Antigravity (agy + agy models), Claude, Codex,      |
|                          Gemini CLI & Custom CLI (strikte Read-Only-Flags)   |
|  - internal/runner/      Parallele Verzeichnis-Lanes, Subagent-Manager +     |
|                          Worktree-Cleanup, Kontext-Vorschau & Auto-Handoff   |
|  - internal/pipeline/    Hybrid-Organisator, DAG-Fan-In, Tier-Routing,       |
|                          Diff-Gate (inkl. Untracked), Blackboard & Verifier  |
|  - internal/mcp/         Nativer MCP JSON-RPC 2.0 Stdio-Server (68 Tools),   |
|                          Path-Confinement, Self-SSRF-Guard & Live-Prober     |
|  - internal/browser/     Headless CDP-Browser, E2E-Tests, A11y/Perf Audits,  |
|                          SSRF-Guard & autonomer qa-browser-Agent             |
|  - internal/telemetry/   Token-/Kosten-Parser, Budgets, Attribution, CPU/RAM |
|                                                                              |
|  [API Studio, Team-Blueprints, DevStack, Sandboxes & Secrets]                |
|  - internal/apistudio/   Auto-Route-Discovery, HTTP-Runner (IMDS/Self-SSRF   |
|                          Guard), 6 Assertions & Redacted Collections/History |
|  - internal/snapshot/    100 % secret-freie Team-Blueprints Export/Import &  |
|                          Dry-Run-Vorschau                                    |
|  - internal/devstack/    Auto-Discovery, Process Manager, Port-Radar & Logs  |
|  - internal/dockerops/   Docker-Container & Compose-v2 Quick-Ops             |
|  - internal/envvault/    .env-Abgleich, Secret-Masking & Secret Leak Radar   |
|  - internal/worktree/    Isolierte Git Worktree Sandboxes, Diff & Merge      |
|                                                                              |
|  [Code-Intelligenz (Graph Engine v5+), Wissen & Qualität]                    |
|  - internal/codegraph/   Multi-Core Parser, SHA-256 Cache, Hot GraphIndex &  |
|                          Startup Pre-Warm, Autonomous Background Pipeline    |
|                          (Auto-Clones, Auto-History, agent-brief.md & Auto-  |
|                          LTM), Agent Brief, Similarity/Clone-Radar (TF-IDF + |
|                          5-Gramm Shingles), In-Memory Git-Ref Arch Diff      |
|                          (git cat-file --batch), Symbol-Refactor-Preview,    |
|                          Auto-Memory Sync, Live Benchmark (S–C), GQL-Lite,   |
|                          API Contract Drift Radar, Zero-LLM 5-Phasen-Planer, |
|                          Call-Chains, Communities, Guardrails & Watcher      |
|  - internal/codeindex/   Cross-Repo Code-Suche & TODO/FIXME-Scanner          |
|  - internal/handoff/     Context-Guard, Session-Handoffs & HANDOFF.md-Sync   |
|  - internal/memory/      Langzeit-Speicher (ADRs/Contracts) & memory.md-Sync |
|  - internal/tasks/       Persistentes Kanban-Task-Board                      |
|  - internal/quality/     Cross-Repo Quality Gate & AI-Autofix                |
|  - internal/reviewer/    Pre-Commit Diff-/Untracked-Secret-Scanner & Review  |
|  - internal/scheduler/   Hintergrund-Automationen & Zeitpläne                |
|  - internal/scripts/     Projekt-Skript-Discovery & Live-Runner              |
|                                                                              |
|  [Git, Forge & Infrastruktur]                                                |
|  - internal/gitops/      Zentraler Git-Core (Repo-Locks, LimitedBuffer,      |
|                          Porcelain-v2 -z), Changes, History, Branches, Stash |
|  - internal/gitforge/    GitHub/GHE/GitLab API-Clients, Env-PAT-Auth + Host- |
|                          Verifikation, Sync, Advanced Clone & Release-Pipe   |
|  - internal/releases/    Atomare/Symlink-sichere CHANGELOG-Logik & Checklists|
|  - internal/k8s/         Read-only ~/.kube/config (--kubeconfig), Pod-Logs   |
|  - internal/sshclient/   SSH Key Vault, known_hosts/TOFU, Gruppen & WS-PTY   |
+------------------------------------------------------------------------------+
```

---

## Leitplanken & Schutzmechanismen

- **Generischer `.agent/`-Standard & Sicherheits-/Geheimnisschutz (`.env`, `.git/`):** Zenit Ops arbeitet konsequent nach dem herstellerunabhängigen **`.agent/`- & `.agentignore`-Standard** (`.agent/mcp.json`, `.agent/rules/`, `.agent/agents/`, `.agent/arch-rules.json`, `.agent/memory.md`, `.agent/HANDOFF.md`, `.zenit-graph/`, `AGENTS.md`, `CONTRACTS.md`, `HANDOFF.md`). Bestehende Legacy-Strukturen (`.agents/`, `.agentsignore`) werden beim Start sowie auf Wunsch per `zenit-ops migrate-agent`, `zenit_migrate_agent` oder `/env-setup` automatisch und **nicht-destruktiv** migriert (optional inkl. Read-Only-Import vorhandener `.claude/`-/`CLAUDE.md`-Dateien, ohne diese jemals zu verändern oder zu löschen). Sensible System- & Geheimnispfade (`.env`, `.git/`) bleiben strikt geschützt.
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

---

## CLI-Referenz

### Subcommands (Terminal, Automationen & Git-Hooks)

| Befehl | Beschreibung |
| --- | --- |
| `zenit-ops git <clone\|init\|status\|stage\|unstage\|commit\|log\|show\|branches\|merge\|rebase\|cherry-pick\|revert\|stash\|remotes> [...]` | Vollständiger Git-Client direkt im Terminal (inkl. Token-HTTPS-Auth via Env-Config, Per-Repo-Locking & Porcelain-v2 `-z`). |
| `zenit-ops forge <list\|add\|remove\|test\|detect\|issues\|prs\|ci\|status\|fetch\|pull\|push\|tag\|changelog\|release> [...]` | GitHub/GHE/GitLab-Steuerung (Custom Instances, Token-Sync, Issues/PRs/CI, Conventional-Changelog & 1-Klick-Release-Publishing). |
| `zenit-ops doctor [--port <port>]` | Prüft installierte AI-CLIs (`agy`, `claude`, `codex`, `gemini`), DevOps-Tools (`git`, `gh`, `kubectl`, `graphify`), `~/.zenit-ops/`-DataDir, Daemon- und Autostart-Status inkl. Empfehlungen. |
| `zenit-ops migrate-agent [pfad] [--dry-run] [--no-claude] [--keep-legacy] [--json]` | Migriert Legacy-Agent-Dateien (`.agents/` → `.agent/`, `.agentsignore` → `.agentignore`, optionaler Read-Only-Import von Alt-Regeln/MCPs) nicht-destruktiv in den herstellerunabhängigen **`.agent/`-Standard** (`v1.9.0`). Bestehende Zieldateien werden niemals überschrieben. |
| `zenit-ops init-ai [pfad] [--stack angular,go] [--clients agent,cursor,antigravity] [--dry-run]` | Führt den **KI-Umgebungs-Architekt** (Stufe 1) im Terminal aus: Deep Stack Fingerprinting, automatische Auswahl aus 12 kuratierten MCP-Servern, nicht-destruktives Multi-Client-Merging (`agent`, `cursor`, `vscode`, `project_mcp`, `antigravity`, `gemini_cli`, `codex`), Stack-Regeln in `.agent/rules/`, Subagents in `.agent/agents/`, Code-Graph & Memory-ADRs — mit `--dry-run` als sicherer Vorschau. |
| `zenit-ops env-check [pfad]` | Prüft `.env`-Dateien gegen `.env.example`, berechnet den Env-Health-Score, prüft `.gitignore`-Sicherheit und führt den **Secret Leak Radar** mit strikter Maskierung aus. |
| `zenit-ops worktree <list\|create\|remove\|prune> [...]` | Verwaltet isolierte Git Worktree Sandboxes für parallele KI-Agenten-Läufe direkt im Terminal. |
| `zenit-ops mcp-probe [pfad]` | Führt einen realen JSON-RPC-2.0-Handshake (`initialize` + `tools/list`) gegen konfigurierte MCP-Server aus und meldet Status, Latenz, Protokollversion & entdeckte Tools. |
| `zenit-ops graph [pfad] [--quiet]` | Erzeugt `.zenit-graph/graph.json`, `.zenit-graph/GRAPH_REPORT.md` und den inkrementellen Parse-Cache `.zenit-graph/cache.json` lokal (ohne LLM-Calls). Mit `--quiet` / `-q` ohne Ausgabe bei Erfolg — ideal für `.git/hooks/post-commit`. |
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
| `zenit-ops mcp [--workspace <pfad>] [--workspace-id <id>]` | Startet den nativen **MCP JSON-RPC 2.0 Stdio-Server** mit allen **68 Live-Tools** (4 Git-Client-, 9 Forge/Sync/Release-, 6 Subagent-/Pipeline-, 25 Code-Graph-, 2 Memory-, 1 Handoff-, 2 Task-Board-, 9 Browser-/QA-/Audit-, 3 Env-Architekt-/Migrations-, 5 DevStack-/Worktree-/EnvVault- & 2 API-Studio-Tools). |
| `zenit-ops mcp-config [pfad] [--client antigravity\|claude-code\|codex\|gemini-cli\|cursor]` | Gibt fertige MCP-Konfigurations-Snippets für alle 5 Clients (oder gezielt per `--client` / `-c`) zum Kopieren aus. |
| `zenit-ops help` / `zenit-ops --help-cli` | Zeigt die integrierte CLI-Kurzreferenz an. |

### Server-, Daemon-, Autostart- & Update-Flags

| Flag | Standard | Beschreibung |
| --- | --- | --- |
| `--port <port>` | `3333` | HTTP-Port der WebUI und API. |
| `--host <adresse>` | `0.0.0.0` | Bind-Adresse (für rein lokalen Betrieb `--host 127.0.0.1`). |
| `--headless` | `false` | Startet den Server ohne das Desktop-App-Fenster automatisch zu öffnen. |
| `--daemon` | — | Startet Zenit Ops entkoppelt im Hintergrund (Logs in `~/.zenit-ops/daemon.log`). |
| `--daemon-status` | — | Zeigt Status, PID, Log-Pfad und OS-Autostart-Konfiguration an. |
| `--stop-daemon` | — | Beendet den laufenden Hintergrund-Daemon sauber. |
| `--install-autostart` | — | Richtet automatischen Hintergrund-Start beim Login ein (Windows Startup-VBS, macOS LaunchAgent, Linux `systemd --user`). |
| `--uninstall-autostart` | — | Entfernt den eingerichteten OS-Autostart wieder. |
| `--check-update` | — | Prüft GitHub Releases auf eine neuere Version. |
| `--update` | — | Lädt das neueste GitHub Release herunter, prüft die SHA256-Checksumme und ersetzt die Binary. |
| `--version` | — | Gibt die installierte Version aus und beendet sich. |

### Schnellstart-Beispiele

```bash
# Standard: startet auf 0.0.0.0:3333, migriert Legacy-.agents/ automatisch nach .agent/ und öffnet das Desktop-App-Fenster
# Lokal unter http://127.0.0.1:3333 ist KEIN Zugangscode erforderlich!
zenit-ops

# Generischer .agent/-Standard (v1.9.0): Dry-Run & nicht-destruktive Migration im Terminal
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

# .env-Hygiene, Worktree-Sandboxes & Live-MCP-Server im Terminal prüfen
zenit-ops env-check /pfad/zum/repo
zenit-ops worktree list /pfad/zum/repo
zenit-ops mcp-probe /pfad/zum/repo

# System-Check & Hintergrund-Daemon inkl. Autostart einrichten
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
| `~/.zenit-ops/config.json` | Workspaces, Multi-Repo Solutions/Layers, Standard-Provider, Custom-CLI, Policies & Budgets |
| `~/.zenit-ops/usage.json` | Erfasste Token-, Kosten- & Attribution-Metriken (exakt & geschätzt) |
| `~/.zenit-ops/logs/<workspace-id>.jsonl` | Persistente Event-Bus-Protokolle pro Workspace |
| `~/.zenit-ops/jobs/<workspace-id>.json` | Persistente Job-Historie (inkl. Replay & Neon-Eskalation) pro Workspace |
| `~/.zenit-ops/pipelines/<workspace-id>.json` | Persistierte Pipeline-Runs, Statusübergänge & Review-Daten |
| `~/.zenit-ops/worktrees/<run-id>/` | Isolierte Git Worktrees laufender Multi-Repo-Pipelines & Agent-Sandboxes |
| `~/.zenit-ops/memory/<workspace-id>.json` | Strukturierter Langzeit-Speicher (ADRs, Konventionen, Gotchas, Contracts; gespiegelt nach `.agent/memory.md`) |
| `~/.zenit-ops/handoffs/<workspace-id>.json` | Session-Handoffs & Context-Guard-Snapshots (gespiegelt nach `.agent/HANDOFF.md`) |
| `~/.zenit-ops/tasks/<workspace-id>.json` | Persistente Kanban-Aufgaben pro Workspace |
| `~/.zenit-ops/quality/<workspace-id>.json` | Gespeicherte Cross-Repo Quality-Gate-Prüfberichte |
| `~/.zenit-ops/apistudio/<workspace-id>.json` | Gespeicherte API-Studio-Requests & letzte 50 Ausführungen (sensible Header als `[REDACTED]`) |
| `~/.zenit-ops/browser-tests/<workspace-id>.json` | Letzte 30 Browser-E2E-Testläufe inkl. Schritt-Ergebnissen & Fehlerlogs |
| `~/.zenit-ops/screenshots/` | Gespeicherte PNG-Screenshots aus Live-Browser, E2E-Tests & MCP-Aufrufen |
| `~/.zenit-ops/schedules.json` | Konfigurierte Hintergrund-Automationen & Ausführungsprotokolle |
| `~/.zenit-ops/releases.json` | Persistente Release-Checklisten pro Workspace |
| `~/.zenit-ops/hosts.json` | SSH-Host-Profile (ausschließlich Key-Pfade, niemals Passwörter) |
| `~/.zenit-ops/ssh_keys.json` & `~/.zenit-ops/keys/` | SSH Key Vault Metadaten & lokal verwaltete SSH-Schlüssel |
| `~/.zenit-ops/ssh_groups.json` | SSH-Host-Gruppen für Workspace-Zuordnungen & Agent-SSH-Exec |
| `~/.zenit-ops/backups/<workspace-id>.json` | Automatische Konfigurations-Backups für Multi-Repo-Projekte |
| `~/.zenit-ops/daemon.log` & `~/.zenit-ops/zenit-ops.pid` | Log- und PID-Datei des Hintergrund-Daemons |

Zusätzlich legt Zenit Ops im jeweiligen Repository (erst nach expliziter Optimierung, Provisionierung, Migration oder Synchronisation) ausschließlich eigene, klar abgegrenzte Artefakte nach dem generischen **`.agent/`-Standard** an: `.zenit-graph/graph.json`, `.zenit-graph/GRAPH_REPORT.md`, `.zenit-graph/cache.json`, `.zenit-graph/history.jsonl`, `.zenit-graph/intel_digest.json`, `.zenit-graph/agent-brief.md`, `.agent/arch-rules.json`, `.agent/mcp.json`, `.agent/rules/`, `.agent/agents/`, `.agent/memory.md`, `.agent/HANDOFF.md`, `.agentignore`, `AGENTS.md` und `CONTRACTS.md` (sowie optional vom Benutzer gewählte Client-MCP-Dateien im nicht-destruktiven Merge-Modus).

---

## Sicherheit & LAN-Betrieb

`zenit-ops` bindet standardmäßig auf `0.0.0.0:3333`, damit du bequem von Notebook, Tablet oder Smartphone (als installierte PWA) im lokalen Netzwerk darauf zugreifen kannst:
- **Lokal vs. LAN & Rate-Limiting:** Direkt unter `http://127.0.0.1:3333` ist kein Login-Code nötig. Bei jedem Zugriff über das LAN (`http://<LAN-IP>:3333`) sind alle REST-Endpunkte, WebSocket-/SSE-Streams und SSH-Terminal-Sessions zwingend durch den 8-stelligen Zugangscode (`Authorization: Bearer <token>` bzw. `?token=`) geschützt. Fehlgeschlagene Auth-Versuche unterliegen einem Per-IP-Rate-Limiter mit Backoff (`429 Too Many Requests`), und alle `/api/`-Requests sind durch ein globales 10-MiB-`MaxBytesReader`-Limit sowie Server-Timeouts (`ReadHeaderTimeout`, `IdleTimeout`, `MaxHeaderBytes`) geschützt.
- **Strikte Origin-/CORS-Allowlist, Loopback-CSRF & WebSocket-CSWSH-Schutz:** `Access-Control-Allow-Origin` wird niemals blind gespiegelt, sondern streng auf den lokalen/LAN-Origin (gleicher Host/Port) beschränkt. Schreibende Requests (`POST`/`PUT`/`PATCH`/`DELETE`) prüfen auch auf Loopback `Origin` und `Sec-Fetch-Site` (blockiert `cross-site`), und sowohl der Event-WebSocket als auch das SSH-PTY-WebSocket validieren `CheckOrigin` strikt gegen die Allowlist.
- **Kein PAT-Argv-Leak & Cross-Host-Schutz:** GitHub-/GitLab-PATs werden **niemals** als `-c http.extraHeader=...`-Argument (sichtbar in `ps`/`/proc/<pid>/cmdline`) übergeben, sondern ausschließlich über Prozess-Umgebungsvariablen (`GIT_CONFIG_COUNT` mit host-gescoped `http.<origin>/.extraHeader`) und erst nach strikter Host-Übereinstimmungsprüfung (`instanceID` ↔ Ziel-URL). HTTP-Clients strippen Auth-Header bei Cross-Host-Redirects automatisch; alle zurückgegebenen Remote-URLs werden von eingebetteten Credentials bereinigt.
- **MCP-Confinement & Self-SSRF-/IMDS-Schutz:** MCP-Git-/Forge-Tools sind strikt auf den aktiven Workspace bzw. registrierte Workspaces/Layer begrenzt (Path-Traversal- und Symlink-Escape-Schutz). API Studio, Browser-Navigation/-Audit und MCP-HTTP-Tools blockieren Cloud-Metadata-IPs (`169.254.0.0/16`, `fe80::/10`, `metadata.google.internal`) sowie die eigene Zenit-Ops-Listen-Adresse (verhindert Self-SSRF).
- **SSH-Härtung & Keine Klartext-Passwörter:** Das SSH-Modul speichert ausschließlich lokale SSH-Key-Pfade (`~/.ssh/id_ed25519` etc.) bzw. Vault-Schlüssel, prüft Host-Keys gegen `~/.ssh/known_hosts` sowie per-Host-TOFU-Pinning in `hosts.json` (kein `InsecureIgnoreHostKey`) und blockiert Shell-Metazeichen in Read-Only-/Allowlist-Gruppenbefehlen.
- **Fail-Closed Updates, Pre-Commit-Scanner & Geschützte Pfade:** Der Self-Updater verweigert Releases ohne gültige `checksums.txt` (Fail-Closed). Der Pre-Commit-Scanner prüft neben `git diff HEAD` auch **untracked Dateien** gegen Secret- und Protected-Path-Regeln. Sensible System- & Geheimnispfade (`.env`, `.git/`, `~/.zenit-ops`, `~/.ssh`, `forges.json`, `config.json`, `hosts.json`, `ssh_keys.json`) sind gegen Workspace-Registrierung, FS-Browse und automatische Schreibzugriffe gesperrt.
- **Kein ungeschütztes Internet-Exposure:** Exponiere Port `3333` niemals direkt ins öffentliche Internet. Nutze für Remote-Zugriff außerhalb des LAN zwingend ein VPN (z. B. WireGuard oder Tailscale) oder einen TLS-terminierenden Reverse-Proxy; für rein lokalen Betrieb starte mit `zenit-ops --host 127.0.0.1`.

---

## Dokumentation

- **[Multi-Repo Quickstart-Guide mit Screenshots: Backend, Frontend, `zenitdaemon` & `zenit-ui` (`v1.9.0`)](docs/MULTI_REPO_QUICKSTART.md)** — Bebilderte Schritt-für-Schritt-Anleitung (6 Live-Screenshots) für das 4-Repo-Setup im Wizard (`/setup`), `.agent/`-Auto-Migration & MCP-Einrichtung (`/env-setup`), Code Knowledge Graph (`/graph`), initialen Onboarding-Auftrag (`/mission-control`) und die erste parallele Multi-Layer-Pipeline (`/pipelines`).
- **[Code Knowledge Graph Engine v5+ Architektur-Guide (`v1.13.0`)](docs/CODE_GRAPH_ENGINE.md)** — Vollständiger Architektur-Guide zu Multi-Core Incremental Parser & SHA-256/mtime Cache, persistentem Hot `GraphIndex` (`<0,1 ms`) & Startup Pre-Warm, **Autonomous Background Pipeline** (Auto-Duplicate Clone Alerts, Auto-History-Snapshots, Auto-Refresh von `.zenit-graph/agent-brief.md` & automatischem idempotentem Graph-to-Memory LTM-Learning nach `.agent/memory.md`), **Token-Budgeted Agent Brief** (`zenit_graph_brief`, `GET /api/workspaces/{id}/graph/brief`, `zenit-ops graph-brief`), **Semantischer Code-Ähnlichkeit & Clone-Radar** (TF-IDF + 5-Gramm FNV-1a Token-Shingles, Inverted-Index Upper-Bound Pruning, 0 LLM-Calls), **In-Memory Git-Ref Architektur-Diff** (`git cat-file --batch` ohne Checkout), **Symbol-Level Refactor-Vorschau** (Word-Boundary-Referenzkarte, Namenskonflikt-Detektor & Dry-Run), **Autonomem Graph-to-Memory Auto-Learning** (`source: "codegraph-auto"`), **Live Performance Benchmark** (Cold vs. Warm, µs-Latenzen & Note `S–C`), **GQL-Lite Structured Graph Query Language** (µs-Queries + 8 Presets), **Frontend↔Backend API Contract Drift Radar**, **Zero-LLM 5-Phasen-Aufgaben- & Test-Planer**, **Multi-Path Call-Chain Tracer** (bis zu 5 Pfade + Mermaid), Deep Call-Graph, Tarjan SCC Zyklen, Git-Churn-Hotspots, Blast-Radius, Smart Context Packer (`70–90 %` Token-Ersparnis), Communities (Modularity $Q$), Architektur-Guardrails (`.agent/arch-rules.json`), Verlauf/Drift, K-Hop & Diagramm-Export, Live Background Watcher, Federated Multi-Repo, allen **25 Graph-MCP-Tools (68 Live-Tools gesamt)**, REST-API & 14 Graph-CLIs (`graph`, `graph-impact`, `graph-health`, `graph-pack`, `graph-guard`, `graph-export`, `graph-history`, `graph-query`, `graph-contracts`, `graph-plan`, `graph-similar`, `graph-diff`, `graph-bench`, `graph-brief`).
- **[KI-Umgebungs-Architekt, `.agent/`-Standard & Auto-Migration Guide (`v1.9.0`)](docs/AI_ENVIRONMENT_ARCHITECT.md)** — Vollständige Anleitung zum herstellerunabhängigen `.agent/`- & `.agentignore`-Standard, automatischer Startup-Migration & 1-Klick-Migrations-UI (`zenit-ops migrate-agent`, `zenit_migrate_agent`, `POST /api/workspaces/{id}/agent/migrate`), dem 2-stufigen `/env-setup`-Workflow, Deep Stack Fingerprinting, allen 12 kuratierten MCP-Servern (+ Custom-MCPs), sicherem Multi-Client-Merging für 7 Clients, autonomem `env-architect`-Agenten (`gemini-4-neon`) und `zenit-ops init-ai`.
- **[API Endpoint Studio, Browser A11y/Perf Audits & Team-Blueprints Guide](docs/API_STUDIO_AUDITS.md)** — Anleitung zu `/api-studio` (Auto-Route-Discovery für Go/Express/NestJS/FastAPI/Flask/OpenAPI, Live-HTTP-Runner, 6 Assertions, Secret-Redaction & 1-Klick KI-Debug), Browser A11y/Perf/DOM-Hygiene-Audits (`/browser`, Note A–F, CSS-Selektoren & 1-Klick KI-Fix) und 100 % secret-freien Team-Blueprints im Cockpit (Export/Import & Dry-Run).
- **[Closed-Loop DevStack, Git Worktrees, EnvVault & Live MCP Prober Guide](docs/DEVSTACK_WORKTREES.md)** — Anleitung zu `/services` (Auto-Discovery, Process Manager, Port-Radar, Live Logs & 1-Klick KI-Debug), Docker & Compose Quick-Ops, `.env`/Secret-Hygiene (`zenit-ops env-check`), Git Worktree Sandboxes (`/worktrees`, `zenit-ops worktree`), Live MCP Prober (`zenit-ops mcp-probe`) und Tool-Playground.
- **[Antigravity, MCP-Server (68 Tools) & Browser-QA Guide](docs/ANTIGRAVITY_MCP_BROWSER.md)** — Schritt-für-Schritt-Anleitung für Gemini 4 Neon + Hydrogen, 4-/5-Agenten-Pipelines, MCP-Anbindung (Antigravity, Claude Code, Codex, Gemini CLI, Cursor) und lokale E2E-/QA-Browser-Agenten.

---

## Lizenz

MIT — siehe [LICENSE](LICENSE).  
Verwendet [`@zenit-hosting/zenit-ui`](https://github.com/KianHelmrich12/zenit-ui) unter MIT-Lizenz.
