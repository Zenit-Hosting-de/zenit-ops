# Changelog

Alle nennenswerten Änderungen an **Zenit Ops (`zenit-ops`)** werden in dieser Datei dokumentiert.

Das Format basiert auf [Keep a Changelog](https://keepachangelog.com/de/1.1.0/), und dieses Projekt folgt [Semantic Versioning](https://semver.org/lang/de/).

---

## [v1.14.2] - 2026-12-03

### Verbesserte Einrichtung & 1-Klick-Express-Onboarding (`/setup`, `/cockpit`)
- **Automatische Multi-Repo-Ordner-Erkennung (`GET /api/fs/scan-repos`)**:
  - Gruppiert lokale Git-Repositories automatisch nach gemeinsamen Elternordnern (`solutionGroups`, z. B. `/home/kianh/Hosting` mit `backend`, `frontend`, `zenitd`, `zenit-ui`) und erkennt passende Rollen (`suggestedRole` inkl. `zenitd` → `daemon`, `zenit-ui` → `ui-lib`) automatisch.
  - **1-Klick-Express-Setup** direkt auf der Startseite (`/cockpit`) und ganz oben im Projekt-Assistenten (`/setup`): Ein einziger Klick auf **„Sofort einrichten (Steuerer-Hub)“** richtet `steuerer` + alle erkannten Repos, `.agent/` Harness, Code Knowledge Graph, Auto-MCP für alle installierten AI-CLIs (`Antigravity`, `Cursor`, `Codex`, `Gemini CLI`, `.agent/`) sowie empfohlene Spezialisten-Subagents komplett ein.
- **Ordner-Batch-Import & Suche im Assistenten (`/setup`)**:
  - Neuer Button **„+ Alle X Git-Repos hier übernehmen“** im Ordner-Browser (Pfad einfügen + `Enter` → alle Repos auf einmal hinzufügen) sowie Live-Suchfilter für erkannte Repositories.
  - **Klare Topologie-Wahl in Schritt 2**: Visuelle 2-Karten-Auswahl (**Steuerer-Hub** als Standard mit optionaler Ausnahme `frontend ↔ zenit-ui` vs. **Direkte Kette**), direkte **„Jetzt komplett einrichten“**-Abkürzung ohne Schritt 3 und übersichtlich eingeklappte Experten-Optionen (`<z-disclosure>`).
  - **2× schnellere parallele Provisionierung + Live-Fortschrittsanzeige**: CodeGraph/AI-Readiness und Auto-MCP laufen parallel mit Live-Status-Checkliste; beim anschließenden Start startet die Pipeline direkt auf `steuerer`.
- **Smart Setup-Readiness-Leiste im Cockpit (`/cockpit`)**:
  - Zeigt bei bestehenden Projekten automatisch fehlende Einrichtungsbausteine (`.agent/`, AI-Readiness, Steuerer-Hub) mit **„1-Klick Komplett-Setup“** und blendet sich automatisch aus, sobald alles vollständig eingerichtet ist.
- **Hub-sicheres Multi-Repo-Backend (`AddSolutionWorkspace`, `handleCreateSolution`, `OptimizeWorkspace`)**:
  - Wählt bei Steuerer-Hub-Lösungen automatisch das erste konkrete Repository (bevorzugt `backend`) als primären Workspace-Pfad `ws.Path`, unterstützt atomare Installation empfohlener Subagents (`installRecommendedSubagents`) und spart Read-Only-Hub-Ordner bei Harness-, Audit- und Graph-Optimierung sauber aus.

---

## [v1.14.1] - 2026-12-03

### Neue Funktionen
- **Steuerer-Hub (Strikte Hub-and-Spoke Multi-Repo-Orchestrierung in `/pipelines`)**:
  - Neuer erstklassiger **`orchestrator`-Hub-Layer (`steuerer`)**: Arbeitet strikt **Read-Only** im gemeinsamen Elternverzeichnis aller angebundenen Repositories (z. B. `/home/kianh/Hosting`), erhält automatisch die Zero-LLM-CodeGraph-Analyse, die **Multi-Projekt-Abhängigkeitsmatrix** sowie **Cross-Repo-API-Verbindungen**, zerlegt das Ticket dynamisch per JSON-Verteilungsplan und startet nur die relevanten Repos parallel in isolierten Worktrees (irrelevante Repos werden automatisch als `SKIPPED` markiert).
  - **Strikte Repo-Isolation mit expliziter Ausnahme**: Im 1-Klick-Preset **„Steuerer-Hub (Steuerer → 4 isolierte Repos)“** kommunizieren `backend`, `daemon` (`zenitd`) und `zenit-ui` **niemals direkt untereinander**, sondern vermitteln jeden Cross-Repo-Bedarf ausschließlich über `TARGET_LAYER: steuerer` (`canRequest: ["steuerer"]`); einzige explizit freigegebene Direktverbindung ist **`frontend ↔ zenit-ui`** (`canRequest: ["zenit-ui", "steuerer"]`).
  - **Konkurrenz-sichere Hub-Vermittlungswarteschlange (`pendingUpstreamQueue`)**: Parallele `NEEDS_UPSTREAM`-Anfragen mehrerer Spokes an denselben Steuerer (oder an einen gerade aktiven Spoke) werden deterministisch per FIFO-Queue nacheinander abgearbeitet, ohne Antworten zu überschreiben oder zu vertauschen.
  - **Fan-Out-Approval-Gate**: Geschützte Shared-Library-Ebenen wie `zenit-ui` (`requireApproval: true`) pausieren auch bei direkter Beauftragung durch den Steuerer sauber im Status `AWAITING_APPROVAL`, während parallele Geschwister-Repos weiterlaufen.
  - **Federated-Graph- & Review-Ausschluss für Read-Only-Hubs**: Read-Only-`orchestrator`-Hub-Layer werden im Föderierten Multi-Projekt-Graph (`BuildFederatedGraph`), im `BuildGraphPrePlan`, im Diff-Gate sowie bei `ReviewRun` / `CreateLinkedPRs` sauber ausgespart, damit das übergeordnete Verzeichnis nicht doppelt indiziert wird.

### Verbesserungen & UI-Fixes (`/pipelines`)
- **1-Klick-Preset „Steuerer-Hub (Steuerer → 4 isolierte Repos)“** inkl. automatischer `zenitd`- & Elternverzeichnis-Erkennung und automatischer Auswahl von `steuerer` als Start-Ebene.
- **Layer-Konfigurator aufgeräumt**: Doppelte Preset-Buttons im Panel-Header entfernt, Tabellen-Spalten (`Pfad`, `postHook`, `Aktion`) gegen rechtes Abschneiden von *Bearbeiten*/*Löschen* gehärtet, `Hub / Steuerer`- & `Read-Only`-Badges ergänzt, `orchestrator`-Rolle und `access`-Selector (`read-only` / `worktree-write` / `workspace-write`) im Editor hinzugefügt sowie `.ops-form-row` oben ausgerichtet (`align-items: start`).

---

## [v1.14.0] - 2026-12-02

### Neue Funktionen
- **Subagent-Studio (`/agents`, `/subagents` Redirect & `zenit-ops agents`)**:
  - 12 kuratierte Built-in-Spezialisten in 9 Kategorien (`security-auditor`, `code-quality`, `performance-analyst`, `ui-ux-reviewer`, `api-architect`, `test-engineer`, `devops-sre`, `refactoring-specialist`, `backend-engineer`, `frontend-engineer`, `qa-browser-tester`, `architect`) mit 1-Klick-Katalog-Installation (`all`, `recommended` oder einzeln) nach `.agent/agents/*.md`.
  - Visueller YAML-Frontmatter- & Markdown-Persona-Editor inkl. Tool-Scoping (`allowedMcpTools`), Regel-Bindung, Provider-/Modell-Wahl und Zugriffsmodus (`read-only`, `workspace-write`, `worktree-write`).
  - **Parallel-Swarm-Launcher**: Bis zu **20 parallele Subagents** pro Workspace (Standardlimit auf **8** erhöht, konfigurierbar `1–20`) mit atomaren Concurrency-Slots, isolierten Worktrees, Diff-Inspektion und 1-Klick-Merge.
- **API-Verbindungen-Explorer (`/graph?tab=api` & `zenit-ops graph-api`)**:
  - Endpunkt-für-Endpunkt-Analyse aller Frontend↔Backend-HTTP-Verbindungen inkl. Methoden-Mismatches, Query-Parameter-Drift, Request-/Response-Typ-Inferenz, Domain-Gruppierung, interaktivem **3-Tier-Flow-Subgraph**, föderiertem Cross-Repo-Modus (`--federated`) und CI-Gate (`--strict`).
- **Multi-Projekt-Graph (`/graph?tab=multi-project` & `zenit-ops graph-federated`)**:
  - Föderierter Multi-Layer- & Multi-Workspace-Code-Graph über beliebig viele registrierte Workspaces (`--workspaces id1,id2`) inkl. Projekt-Abhängigkeitsmatrix, Cross-Project-API-/Import-Links, Unified-Health-Bewertung und **Cross-Projekt Blast-Radius-Simulation** (`--impact <target>`).
- **7 neue MCP-Tools (75 Live-Tools gesamt) & MCP-Protokoll-Upgrades**:
  - Neue Tools: `zenit_graph_api_connections`, `zenit_graph_federated`, `zenit_subagents_manage`, `zenit_quality_run`, `zenit_diff_review`, `zenit_code_search`, `zenit_worktree_manage`.
  - **Concurrent `ServeStdio`** (bis zu 16 parallele Tool-Calls mit Mutex-serialisierten `stdout`-Writes) und In-Flight-Stornierung über **`notifications/cancelled`**.
  - **5 native MCP Resources** (`resources/list`, `resources/read`): `zenit://workspace/agents-md`, `zenit://workspace/agent-brief`, `zenit://workspace/handoff`, `zenit://workspace/memory` und `zenit://workspace/contracts`.
  - **Native Image Content Blocks** (`type: "image"`, `mimeType: "image/png"`) für Browser-Screenshots statt aufgeblähter Base64-Data-URLs im Text-Payload.
- **6 neue CLI-Subcommands & erweiterte CI-Flags**:
  - Neu: `zenit-ops graph-api`, `zenit-ops graph-federated`, `zenit-ops agents <list|catalog|install|delete>`, `zenit-ops quality`, `zenit-ops review`, `zenit-ops search`.
  - Erweitert: `env-check --strict --json`, `audit --min-score <N> --strict --json`, `worktree diff|merge|remove` (inkl. `--strategy no-ff|squash|ff-only`, `--delete-after-merge`, `--delete-branch`, `--force-dirty`), `forge add --token-env <VAR>`.
- **Tiefe DevOps-, Git-, Forge-, Browser- & Qualitäts-Integration**:
  - **Kubernetes (`/kubernetes`)**: Multi-Kubeconfig, Context-Switch, Workloads-Ansicht, `describe`, YAML-Inspektor, erweiterte Pod-Logs (`container`, `previous`, `tail`), `rollout restart`, `scale` und Pod-Löschen.
  - **Docker, DevStack & EnvVault (`/services`)**: Container `exec`, Secret-redigiertes `inspect`, Live-`stats`, `rm`, Compose-Discovery (Tiefe 2 + Override-Dateien), Monorepo-Backend-Subdir-Discovery, EnvVault Per-Layer-CRUD (inkl. Multiline-Werten, Löschen & `sync-example`).
  - **API-Studio & Browser-QA (`/api-studio`, `/browser`)**: Persistente API-Environments (`{{VAR}}`-Interpolation, Auth-Profile, `.env`-Fallback & Secret-Maskierung), **cURL-Export**, persistente benutzerdefinierte Browser-E2E-Szenarien (`~/.zenit-ops/browser-scenarios/<ws>.json`), erweiterte CDP-Aktionen (`press_key`, `hover`, `select_option`, `assert_url`, `assert_not_visible`) und HTTP-Fehler-Body-Capture.
  - **Git Studio & GitHub/GitLab Forge (`/git-client`, `/git-forge`)**: Hunk-/Patch-Staging & -Discard, 3-Wege-Konflikteditor, `git blame` & Datei-Inspektion pro Commit (`FileAtCommit`), PR-/MR-File-Diffs, Kommentare & Review-Submission, Issue-Status-Toggle, einzelne CI-Job-Logs & Pipeline-Abbruch.
  - **Cron-Scheduler, `.agent/quality.json` & Daily Rollups**: 5-Feld-Cron-Parser (`/automations`), benutzerdefinierte Quality-Gate-Konfiguration in `.agent/quality.json` (Merge/Override + `pnpm`/`yarn`/`bun`/`uv`/`poetry`- & Monorepo-Erkennung), Diff-Review-Scopes (`working`, `staged`, `range:<refA>..<refB>`) mit Inline-Ignore sowie dauerhafte Daily-Telemetry-Rollups (`~/.zenit-ops/usage_rollups.json`) und Daemon-Metadaten (`~/.zenit-ops/daemon.json`).

### Verbesserungen (UI, Graph & Performance)
- **UI-Redesign mit einklappbarer 4-Gruppen-Sidebar**: Alle 24 Angular-Routen neu strukturiert in *Steuerzentrale*, *Architektur & Wissen*, *Git & Releases* und *DevOps & Infrastruktur* (`localStorage`-Persistenz, Active-Route-Indikator & Live-Zähler).
- **Topbar-Switcher & In-App-Notification-Center**: Schneller Workspace- & AI-Provider-Wechsel in der Topbar, neuer Benachrichtigungs-Drawer (`NotificationDrawerComponent`) mit Ungelesen-Badge & Filterung sowie überarbeitete Command-Palette (`Ctrl+K`) und Tastenkürzel-Hilfe (`Shift+?`).
- **Automatisches WebSocket → SSE-Fallback**: `StreamService` schaltet nach 3 fehlgeschlagenen WebSocket-Verbindungsversuchen nahtlos auf Server-Sent Events (SSE) um (`Live · SSE`).
- **CodeGraph-Parser-Upgrades**: Rekursive `tsconfig.json`-Auflösung (`baseUrl`, `paths`, `extends`, JSONC), `go.work`- & Multi-Module-Go-Erkennung, Go-Generics- & Struct-Field-Typinferenz sowie Router-Präfix-Erkennung für Gin/Echo/Chi.
- **EventBus & Storage-Effizienz**: 5-MiB-JSONL-Log-Rotation (`.1`-Backup) mit deduplizierter Disk+Memory-Historie, Screenshot-Auto-Pruning auf die neuesten 100 PNGs, Strip großer Base64-Screenshots aus persistierten Browser-Testläufen und konstanter Speicherverbrauch im Script-Runner (`boundedTailBuffer`).
- **Team-Blueprints**: Round-Trip für Workspace-Metadaten (`group`, `description`, `defaultProvider`), opt-in Multi-Repo-Layer-Topologie-Import und deduplizierter, redigierter API-Request-Import.

### Fehlerbehebungen & Stabilität
- **Pipeline- & Orchestrator-Härtung**: Behebung von Deadlocks bei Diamond-Contract-Skips und `dependsOn`-only Fan-In-Kindern, Korrektur von `activeCount`-Leaks bei Mid-Loop-`MaxHops`-Abbruch, Erkennung unerfüllbarer Upstream-Abhängigkeiten, saubere `AbortDuringPlanning`/`AbortAllActive`-Behandlung, Durchsetzung von Mid-Run-`MaxCostUSD`-Limits, Verifier-`CHANGES_REQUESTED`-Blockade inkl. Kostenzählung, Persistenz-Round-Trip paralleler Fan-Out-Approvals sowie Process-Group-Isolation für Hooks, Quality-Gate & Skripte (Unix & Windows).
- **Runner- & Subagent-Stabilität**: Korrigiertes Job-Pruning (~200 letzte Jobs erhalten), race-freies Subagent-Cancel mit sofortigem Worktree-Cleanup, Erhalt committeter Subagent-Diffs für Review/Merge, Read-Only-Schutz bei Auto-Handoff & korrekte Modell-Kontextfenster-Auflösung sowie UTF-8-sichere Output-Kürzung.
- **Git-, Forge-, Release- & Updater-Korrekturen**: Korrigierte Rebase-Ours/Theirs-Seitenzuordnung, Delete/Modify-Konflikt-Fallback, sauberes Verwerfen neu gestagter/konfliktbehafteter Dateien, Self-Hosted-GitLab-Subpath-Remote-Parsing, faire Per-Job-Budgets bei abgelaufenen/großen CI-Logs, atomare `CHANGELOG.md`-/`releases.json`-Writes, `BREAKING CHANGE:`-Erkennung in Commit-Bodies, vollständiger SemVer-2.0.0-Präzedenzvergleich im Self-Updater sowie verbesserte LAN-Interface-Auswahl und Headless-Linux-Erkennung im Launcher.
- **Browser-A11y-Audit**: Versteckte DOM-Elemente werden korrekt übersprungen und `placeholder`-Attribute nicht mehr fälschlich als gültiger Accessible Name gewertet.

### Sicherheit
- **TLS-Reverse-Proxy-Support (`X-Forwarded-Proto` & `ZENIT_TRUST_PROXY`)**: Origin-/CORS- & Loopback-CSRF-Prüfungen werten `X-Forwarded-Proto` für Loopback-Proxys (`127.0.0.1`/`::1`) und explizit freigeschaltete Proxys (`ZENIT_TRUST_PROXY=true`) aus, verhindern HTTPS→HTTP-Downgrades und blockieren unvertraute Proxys sowie fremde Origins weiterhin strikt.
- **`safeGitSubcmd`-Redaction & `--token-env`**: Alle Git-Fehler- und Befehlslabels werden zentral über `safeGitSubcmd` von eingebetteten PATs/Secrets bereinigt; Forge-PATs lassen sich zusätzlich rein über Umgebungsvariablen (`--token-env <VAR>`) ohne Speicherung in `forges.json` nutzen.
- **EnvVault `git ls-files`-Schutz**: Schreiboperationen in EnvVault verweigern Dateien, die via `git ls-files --error-unmatch` bereits in Git getrackt werden; `sync-example` schreibt ausschließlich Schlüsselnamen ohne Secret-Werte.
- **Multi-Prozess-Lockfile-Stores**: Langzeit-Speicher (`internal/memory`) und Kanban-Task-Board (`internal/tasks`) sichern Dateizugriffe per atomarem Cross-Process-Lockfile (`O_CREATE|O_EXCL`, `*.json.lock`, Stale-Lock-Recovery & Reload-Before-Mutate) gegen parallele Überschreibungen zwischen Daemon und MCP-CLI.
- **SSH-Härtung (`SSH_AUTH_SOCK` & Host-Key-Reset)**: Passphrase-geschützte Keys werden sicher über den laufenden `ssh-agent` (`SSH_AUTH_SOCK`) unterstützt; ein expliziter **Host-Key-Reset** (`POST /api/ssh/hosts/{id}/reset-host-key`) ermöglicht kontrolliertes Re-Pinning nach Server-Neuaufsetzen ohne unsichere Host-Key-Deaktivierung.
- **Erweiterter Secret- & Diff-Gate-Schutz**: Pipeline-Diff-Gate prüft nun auch committete Änderungen im Worktree gegen Secret-Muster; API-Studio strippt Auth-Header bei Cross-Host-/Protokoll-Downgrade-Redirects und maskiert sensitive Environment-Variablen sowie Docker-`inspect`-Env-Werte.

---

## [v1.13.1] - 2026-12-02

### Sicherheit & Härtung
- **PAT-Argv-Leak eliminiert & Git-Core zentralisiert (`internal/gitops`, `internal/gitforge`)**: GitHub-/GitLab-PATs werden ausschließlich über host-gescoped `GIT_CONFIG_COUNT`-Umgebungsvariablen übergeben; zentralisierter Git-Core mit Per-Repo-Locking, `LimitedBuffer` und `git status --porcelain=v2 -z`.
- **Server- & EventBus-Härtung (`internal/server`, `internal/bus`)**: Strikte Origin-/CORS-Allowlist, Loopback-CSRF-Prüfung, WebSocket-CSWSH-Schutz (`CheckOrigin`), Per-IP-Auth-Rate-Limiting, globales 10-MiB-`MaxBytesReader`-Limit, HTTP-Server-Timeouts und race-sicherer EventBus.
- **Backend-Sicherheitshärtung**: Untracked-Dateien im Pre-Commit-Secret-Scanner, striktes MCP-Workspace-Confinement, Self-SSRF-/IMDS-Schutz in API-Studio/Browser/MCP, SSH-`known_hosts`/TOFU-Pinning & Allowlist-Härtung, Fail-Closed-SHA256-Prüfung im Updater und sicheres `--kubeconfig`-Handling.

### Verbesserungen & Fehlerbehebungen
- **Frontend-Refactoring**: Behebung des 6-Sekunden-Workspace-Resets, Modularisierung von Git Studio (`/git-client`) mit Virtual Scroll sowie bereinigte Navigation.

---

## [v1.13.0] - 2026-12-02

### Neue Funktionen
- **Vollständiger Git-Client (`/git-client`, `zenit-ops git` & 4 MCP-Tools — 68 Tools gesamt)**:
  - Komplettes Klonen inkl. visuellem Ordner-Browser (`/api/fs/browse`), `--branch`, `--depth`, `--recurse-submodules`, SSH→PAT-HTTPS-Fallback und `git init` mit `.gitignore`-Vorlagen.
  - Split-View Staging/Unstaging/Discard, Unified-Diff-Viewer, Commit/Amend & Commit+Push, durchsuchbare Commit-Historie & Diff-Inspektor, Cherry-Pick/Revert/Reset, Branch-Management, Merge/Rebase & Konfliktlösung, Stash-Manager, Remotes & Submodules.
  - Neue CLI `zenit-ops git` und MCP-Tools `zenit_git_clone`, `zenit_git_changes`, `zenit_git_history`, `zenit_git_branch_stash`.

### Fehlerbehebungen
- Deterministische Tag-Sortierung bei zeitgleichen Tags nach absteigender SemVer-Version (`-v:refname`).

---

## [v1.12.0] - 2026-12-02

### Neue Funktionen
- **Token-authentifiziertes Git Pull/Push/Fetch & End-to-End Release-Publishing (`/git-forge`, `/releases`, `zenit-ops forge` & 3 neue MCP-Tools)**:
  - Token-Sync (`fetch`, `pull`, `push`, Branches, Tags inkl. SSH→PAT-HTTPS-Fallback, Rebase/Autostash & Upstream-Tracking) direkt über konfigurierte GitHub-/GitLab-Instanzen.
  - SemVer-Versionsvorschläge aus Conventional Commits, Changelog-Generator mit Compare-Links, atomares `CHANGELOG.md`-Auto-Update und 1-Klick-Release-Publishing für GitHub & GitLab Releases.
  - Neue MCP-Tools: `zenit_forge_git_sync`, `zenit_forge_changelog`, `zenit_forge_release_publish`.

---

## [v1.11.0] - 2026-12-02

### Neue Funktionen
- **Komplette GitHub- & GitLab-Integration inkl. Custom Instances (`/git-forge`, `zenit-ops forge` & 6 neue MCP-Tools)**:
  - Pure-Go API-Clients für GitHub.com, GitHub Enterprise Server (`/api/v3`), GitLab.com und Self-Hosted GitLab (`/api/v4`) inkl. Nested Subgroups, optionalem Self-Signed TLS und maskierter `0600`-PAT-Speicherung (`~/.zenit-ops/forges.json`).
  - Einheitliches DevOps-Cockpit für Instanzen, Auto-Remote-Detection, Issues (inkl. „Mit KI lösen“), Pull-/Merge-Requests (inkl. Linked PRs/MRs), CI/CD-Pipelines & Logs (inkl. „Mit KI debuggen“) sowie Remote-Repo-Suche & 1-Klick-Klonen.
  - Neue MCP-Tools: `zenit_forge_instances`, `zenit_forge_issues`, `zenit_forge_prs`, `zenit_forge_pipelines`, `zenit_forge_releases`, `zenit_forge_repos`.

---

## [v1.10.0] - 2026-12-02

### Neue Funktionen
- **Subagent- & Organisator-Agent-Architektur v2 (`v1.10.0`, 55 MCP-Tools)**:
  - Deklarative `.agent/agents/*.md`-Personas mit YAML-Frontmatter, gefilterten `.agent/rules/*.md`-Regeln und strikten Read-Only-Guardrails.
  - Parallele Verzeichnis-Lanes nach `(workspaceID, path)`, On-Demand Subagent-Spawner, Hybrid-Organisator (`AutoPlan` mit Zero-LLM Graph-Vorplanung), DAG-Fan-In-Barrieren, Run-Blackboard, Read-Only-Verifier/SPOC-Synthese, Static Diff-Review-Gate, Tier-Routing & hierarchisches Span-Tracing.
  - Neue MCP-Tools: `zenit_agents_list`, `zenit_subagent_spawn`, `zenit_subagent_status`, `zenit_subagent_result`, `zenit_subagent_cancel`, `zenit_pipeline_start`.
- **Resilience & Live-Observability Updates (`v1.10.1–v1.10.5`)**:
  - Intelligente Sibling-Repo-Pfadauflösung (`v1.10.1`), Aktivitäts-/Stall-`IdleWatchdog` statt starrer Wall-Clock-Timeouts (`v1.10.2`), nahtloses Fortsetzen fehlgeschlagener/abgebrochener Pipeline-Läufe über Neustarts hinweg (`v1.10.3`), Echtzeit-Live-Observability-Panel mit Worktree-Monitor (`v1.10.4`) sowie Auto-Healing `postHook` inkl. `node_modules`-Symlinking, transient Retry, `SkipFailedHook` & Panic-Recovery (`v1.10.5`).

---

## [v1.9.0] - 2026-12-02

### Neue Funktionen
- **Herstellerunabhängiger `.agent/`- & `.agentignore`-Standard (`v1.9.0`, 49 MCP-Tools)**:
  - Vereinheitlichtes, vendor-neutrales Layout (`.agent/rules/`, `.agent/agents/`, `.agent/mcp.json`, `.agent/arch-rules.json`, `.agent/memory.md`, `.agent/HANDOFF.md`, `.agentignore`) mit generischem `IsProtectedPath`-Schutz.
  - Automatische, 100 % nicht-destruktive Startup-Migration von `.agents/`/`.agentsignore` (plus optionaler Read-Only-Import von `.claude/`/`CLAUDE.md`) sowie 1-Klick-Migrations-UI in `/env-setup`, CLI `zenit-ops migrate-agent` und MCP-Tool `zenit_migrate_agent`.
  - Bebilderter Multi-Repo-Quickstart-Guide ([docs/MULTI_REPO_QUICKSTART.md](docs/MULTI_REPO_QUICKSTART.md)) mit 6 Live-Screenshots.

---

[v1.14.0]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.13.1...v1.14.0
[v1.13.1]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.13.0...v1.13.1
[v1.13.0]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.12.0...v1.13.0
[v1.12.0]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.11.0...v1.12.0
[v1.11.0]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.10.5...v1.11.0
[v1.10.0]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.9.0...v1.10.0
[v1.9.0]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.8.0...v1.9.0
