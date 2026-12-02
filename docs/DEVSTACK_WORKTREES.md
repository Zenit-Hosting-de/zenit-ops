# Closed-Loop DevStack, Git Worktrees, EnvVault & Live MCP Prober Guide (`v1.14.0`)

**Zenit Ops `v1.14.0`** schließt die Lücke zwischen lokaler Entwicklungsumgebung, paralleler KI-Agenten-Ausführung und MCP-Verifikation. Entwickler und KI-Agenten greifen über dieselbe Oberfläche, den generischen **`.agent/`-Standard** und über **75 native MCP-Tools** (inkl. 5 MCP-Resources) auf laufende Services (mit `.env`-Injektion, Auto-Restart & `DependsOn`), Docker-Container (`exec`/`inspect`/`stats`/`rm` & Compose), Multi-Layer-`.env`-Dateien, isolierte Git Worktrees (mit Branch-Diffs, Merge-Strategien & Lock/Unlock) und Live-MCP-Health-Checks zu.

```text
  ┌─────────────────────────────────────────────────────────────────────────────┐
  │                       ZENIT OPS v1.14.0 CLOSED LOOP                         │
  │                                                                             │
  │  1. /worktrees          → Branch-Diffs, Merge-Strategien & Lock/Unlock      │
  │  2. /services           → .env-Injektion, Auto-Restart, DependsOn & Docker  │
  │  3. /services (EnvVault)→ Multi-Layer, Git-Tracked-Schutz & Sync-Example    │
  │  4. /env-setup          → .agent/ Auto-Migration, MCP Prober & 75-Tool Play │
  │  5. /mission-control    → 1-Klick KI-Debug bei Service-Fehlern & Agent-Runs │
  └─────────────────────────────────────────────────────────────────────────────┘
```

> **Sicherheits- & Geheimnisschutz (`.env`, `.git/`):** Alle Module (`devstack`, `dockerops`, `envvault`, `worktree`, `mcp-probe`) folgen dem generischen `.agent/`-Standard, schützen sensible System- und Geheimnispfade (`.env`, `.git/`) und geben echte Secrets niemals ungeschützt im Klartext aus.

---

## 1. Closed-Loop DevStack (`/services`)

Die Route **`/services`** bündelt die komplette lokale Laufzeitumgebung eines Workspaces — inklusive Multi-Repo-Layern und Monorepo-Strukturen — in einer zentralen Steuerzentrale (`internal/devstack`).

### Automatische Service-Erkennung (Auto-Discovery inkl. Bun & Monorepos)
Zenit Ops scannt das Repository (und alle konfigurierten Layer) ohne manuelle Vorarbeit auf startbare Entwicklungsdienste (`ServiceSpec`):
- **Frontend & JS/TS-Runtimes**: Angular (`ng serve` / `npm start`), Vite, Next.js, React, Vue, Svelte — erkennt automatisch `npm`, `pnpm`, `yarn` sowie **Bun (`bun.lock` / `bun.lockb` → `bun run ...`)** (inkl. Standard-Ports wie `4200`, `3000`, `5173`).
- **Backend & Python-Umgebungen**: Go (`go run ./...`), Node/TypeScript (`npm run dev` / `bun run dev`), Python (`uvicorn`, `fastapi`, `flask`, `manage.py` — bevorzugt automatisch projektlokale `.venv`/`venv`, danach **`uv`** via `uv.lock`/`[tool.uv]` und **`poetry`** via `poetry.lock`/`[tool.poetry]`), Rust (`cargo run`), `Makefile`-Dev-Targets.
- **Monorepo-Discovery (`v1.14.0`)**: Durchsucht automatisch Monorepo-Unterordner wie `apps/*` und `services/*` für Node/Frontend-, Go-, Python- und Rust-Dienste.
- **Datenbanken & Worker**: Begleitdienste, Background-Worker sowie jederzeit frei anlegbare **Custom-Services** (`POST /api/workspaces/{id}/services`).

Jeder erkannte Dienst zeigt Kategorie (`frontend`, `backend`, `database`, `worker`, `custom`), Arbeitsverzeichnis, Befehl, Fundstelle (`evidence`), Port und optionale Health-URL.

### `.env`-Injektion, Auto-Restart, `DependsOn` & Port-Radar (`v1.14.0`)
- **Automatische `.env`-Injektion (`buildCommandEnv`)**: Lädt `.env`- und `.env.local`-Dateien automatisch beim Service-Start mit klarer, deduplizierter Präzedenz:  
  `spec.Env > workDir/.env.local > workDir/.env > wsPath/.env.local > wsPath/.env > os.Environ()`
- **Auto-Restart-Policies (`restartPolicy` & `maxRestarts`)**: Unterstützt **`never`** (Standard), **`on-failure`** und **`always`** mit exponentiellem Backoff (`computeRestartBackoff`) und Live-`restartCount`-Anzeige pro Service.
- **Topologische Start-Reihenfolge (`dependsOn`)**: Bei **Alle starten** (`POST /api/workspaces/{id}/services/start-all`) ordnet Zenit Ops alle aktiven Dienste per **Kahn-Algorithmus** (`topoSortSpecs`, mit deterministischem Zyklus-Fallback) und wartet vor abhängigen Diensten kurz auf deren Readiness (`waitForServiceReady`), sodass z. B. Datenbanken und Backend sauber vor dem Frontend starten.
- **Sauberes Prozessgruppen-Management**: Gestartete Prozesse laufen in isolierten OS-Prozessgruppen (`proc_unix.go` / `proc_windows.go`), sodass beim Stoppen auch Kindprozesse (z. B. `npm`/`bun` → `ng` → `esbuild`) rückstandsfrei beendet werden.
- **Health-Check & Port-Radar**: Überwacht laufende PIDs, HTTP-Health-Status inkl. Latenz (`healthLatencyMs`), belegte Ports (`portInUse`) und warnt sofort bei **Port-Konflikten** (`portConflict`), bevor ein Dienst unbemerkt fehlschlägt.

### Live Logs & 1-Klick KI-Debug
- **Strukturierte Log-Ausgabe**: Erfasst `stdout`, `stderr` und Systemmeldungen mit Zeitstempel und Log-Level (`info`, `warn`, `error`) sowie Live-Fehler- und Warnungszählern pro Service.
- **1-Klick KI-Debug**: Tritt ein Crash (`crashed`) oder Laufzeitfehler auf, übergibt **„Mit KI debuggen“** (`POST /api/workspaces/{id}/services/{serviceId}/ai-debug`) den Service-Kontext, Exit-Code und die relevanten Fehlerlogs direkt an einen Coding-Agenten in `/mission-control` — inklusive direktem Rückweg zur Live-Prüfung.

---

## 2. Docker & Compose Quick-Ops (`v1.14.0`)

Direkt in `/services` (gestützt durch `internal/dockerops`) stehen umfassende Container- und Compose-Operationen mit OOM-sicherer Output-Begrenzung (`limitedBuffer`) bereit:

- **Daemon- & Compose-Check**: Erkennt automatisch, ob der Docker-Daemon erreichbar ist, ob **Docker Compose v2** (`docker compose`) verfügbar ist sowie Client-/Server-Version und laufende Container.
- **Erweiterte Container-Steuerung & Diagnose**:
  - **Lifecycle**: 1-Klick **Start**, **Stop**, **Restart**, **Live-Logs** (`tail`) sowie **`rm`** (`RemoveContainer`, inkl. optionalem `force`).
  - **Container-Exec (`POST /api/workspaces/{id}/docker/containers/{containerId}/exec`)**: Führt nicht-interaktive, sicherheitsvalidierte Kommandos (`validateExecCommand`) begrenzt direkt im Container aus.
  - **Container-Inspect (`GET /api/workspaces/{id}/docker/containers/{containerId}/inspect`)**: Strukturierte Metadaten zu Image, Status, Health, Restart-Count, Command, Mounts, Ports, Netzwerken und Umgebungsvariablen — sensible Env-Keys werden automatisch geschwärzt (`isSensitiveInspectEnv`).
  - **Container-Stats (`GET /api/workspaces/{id}/docker/containers/{containerId}/stats`)**: Momentaufnahme via `docker stats --no-stream` für CPU %, RAM-Nutzung/%, Netz-I/O, Block-I/O und PIDs.
- **Tiefere Compose-Stack-Discovery & 8 Aktionen**:
  - Scannt Workspace-Root, alle Layer und deren Unterordner bis **Tiefe 2** (z. B. `deploy/`, `docker/`, `infra/`) nach `docker-compose.yml`, `compose.yml` sowie Override-/Env-Varianten (`docker-compose.*.yml`, `compose.*.yml`) unter striktem Workspace-Confinement.
  - Unterstützt alle **8 Compose-Aktionen** (`POST /api/workspaces/{id}/docker/compose`): **`up`**, **`down`**, **`down_volumes`**, **`restart`**, **`ps`**, **`build`**, **`pull`** und **`logs`**.

---

## 3. `.env` & Secret Hygiene (EnvVault & `zenit-ops env-check`)

Fehlende Umgebungsvariablen, aus Versehen committete `.env`-Dateien und geleakte API-Keys gehören zu den häufigsten Stolperfallen bei KI-gestützter Entwicklung. **`internal/envvault`** sorgt in `v1.14.0` über alle Repository-Layer hinweg für Transparenz bei strikter Geheimhaltung:

### Kernfunktionen & `v1.14.0`-Upgrades
- **Multi-Layer-Unterstützung & Datei-Priorität**: Prüft Workspace-Root und alle konfigurierten Layer (`layerName`), speichert streng maskierte Werte je Datei (`fileValues`) und priorisiert lokale Dateien deterministisch (`.env.local > .env > .env.*`).
- **Striktes Secret-Masking**: Sensible Schlüssel (z. B. `*_SECRET`, `*_KEY`, `*_TOKEN`, `*_PASSWORD`, `DATABASE_URL`) werden automatisch erkannt (`isSecret`) und ausschließlich maskiert (`maskedValue`, z. B. `sk-••••9f2a`) dargestellt.
- **Soll-/Ist-Abgleich gegen Vorlagen**: Vergleicht `.env.example`, `.env.template`, `.env.sample` und `.env.dist` (plus Docker-Compose- & MCP-Anforderungen) mit den lokalen `.env*`-Dateien und klassifiziert jede Variable als `present`, `missing`, `empty`, `process_only` oder `extra`.
- **`.gitignore`-Guard & Git-Tracked-Schreibschutz (`v1.14.0`)**: Prüft per `git ls-files`, ob reale `.env`-Dateien ungetrackt (`isTracked`) und durch `.gitignore` geschützt (`gitIgnoreSafe`) sind — **`SyncMissing` und `SetVariable` verweigern das Schreiben von Secrets in bereits Git-getrackte Dateien** und schreiben ausschließlich atomar mit `0600`-Dateirechten.
- **Variable sicher entfernen (`DELETE /api/workspaces/{id}/env/var`)**: Entfernt gezielt einzelne Schlüssel (inkl. mehrzeiliger gequoteter Definitionen) aus einer lokalen `.env*`-Datei unter Erhalt aller Kommentare, Formatierungen und `0600`-Berechtigungen.
- **Sicherer Sync nach `.env.example` (`POST /api/workspaces/{id}/env/sync-example`)**: Überträgt neue Schlüsselnamen aus lokalen `.env*`-Dateien in `.env.example` — **ausschließlich mit leeren Platzhalterwerten**, sodass niemals echte Secrets oder lokale Werte in die Vorlage gelangen.
- **Secret Leak Radar**: Scannt Git-getrackte Projektdateien auf versehentlich hinterlegte Tokens, Private Keys und Zugangsdaten und listet redigierte Treffer (`secretFindings`) mit Datei, Zeilennummer, Regelname und Schweregrad (`high` / `medium`).
- **1-Klick Sync & Health-Score**: Berechnet einen **Env-Health-Score (0–100 %)**, ergänzt fehlende Schlüssel nicht-destruktiv in `.env` (`POST /api/workspaces/{id}/env/sync`, inkl. optionalem `.gitignore`-Eintrag) und erlaubt das sichere Setzen einzelner Werte (`POST /api/workspaces/{id}/env/set`).

### Terminal-Check (`zenit-ops env-check`)
```bash
# Env-Hygiene, fehlende Keys, .gitignore-Status und Secret Leak Radar prüfen
zenit-ops env-check /pfad/zum/repo

# Fehlende Keys aus .env.example sicher in lokale .env übernehmen
zenit-ops env-check /pfad/zum/repo --sync

# Als CI-Gate (Exit-Code 1 bei Secret-Leaks oder ungeschützten .env-Dateien) + JSON-Output
zenit-ops env-check /pfad/zum/repo --strict --json
```

---

## 4. Parallele Git Worktree Sandboxes (`/worktrees` & `zenit-ops worktree`)

Wenn mehrere KI-Agenten gleichzeitig an Features, Bugfixes oder Refactorings arbeiten, führt ein gemeinsames Arbeitsverzeichnis schnell zu Merge-Konflikten oder einem verschmutzten `main`-Branch. **`/worktrees`** (`internal/worktree`) macht native Git Worktrees zu erstklassigen Agenten-Sandboxes.

### Workflow & `v1.14.0`-Upgrades in `/worktrees`
1. **Multi-Repo-Layer wählen**: Bei Multi-Repo-Solutions wählst du oben gezielt das Ziel-Repository (Workspace-Root oder einzelnen Layer).
2. **Neues Worktree anlegen**:
   - **Name / Slug** (z. B. `feature-auth`)
   - **Branch** (optional, Standard `agent/<name>`)
   - **Base-Ref** (Standard `HEAD`)
   - Optionaler Toggle **„Bestehenden Branch auschecken“** für bereits existierende Branches.
3. **Status-Übersicht pro Worktree**: Jede Karte zeigt Branch, Kurz-SHA, vollständigen Pfad (mit Kopier-Button), letzte Commit-Nachricht sowie Badges für `Main`, `Managed`, `Detached`, `Gesperrt`, `Prunable`, `Dirty`/`Untracked` und `Ahead`/`Behind`.
4. **Erweiterte Aktionen direkt am Worktree (`v1.14.0`)**:
   - **Vollständiger Branch-Diff (`DiffAgainst`)**: Zeigt in einem einheitlichen, duplikatfreien Diff sowohl alle committeten Branch-Änderungen gegen den Basis-Branch (`<baseRef>...HEAD`, inkl. `commitCount` & `baseBranch`), sämtliche gestagten/ungestagten Änderungen **als auch** synthetisierte Unified-Diff-Vorschauen für ungetrackte Dateien (`GET /api/workspaces/{id}/worktrees/diff`).
   - **Agent starten**: Öffnet ein Inline-Formular (Prompt + optional Provider/Modell) und startet einen isolierten Agenten-Job direkt in diesem Worktree — mit direktem Link zu `/mission-control`.
   - **In Main mergen mit Strategien & Auto-Cleanup**: Unterstützt die Strategien **`no-ff`** (Standard), **`squash`** und **`ff-only`**, prüft sowohl Main- als auch Quell-Worktree auf uncommittete Änderungen (`forceDirtySource`-Option), bereinigt Konflikte automatisch ohne halben Merge-Zustand und unterstützt optionale **`deleteAfterMerge`**, **`deleteBranch`** sowie benutzerdefinierte **`commitMessage`** (`POST /api/workspaces/{id}/worktrees/merge`).
   - **Lock & Unlock (`v1.14.0`)**: Sperrt wichtige Worktrees mit optionalem Grund (`POST /api/workspaces/{id}/worktrees/lock`) gegen versehentliches Prune oder Entfernen und hebt die Sperre bei Bedarf wieder auf (`POST /api/workspaces/{id}/worktrees/unlock`).
   - **Entfernen & Prune**: Entfernt abgeschlossene Worktrees (Main-Worktree & Aliase/Symlinks sind geschützt; optionales `force`- und `deleteBranch`-Flag) und bereinigt verwaiste Referenzen per **Prune**.

### Terminal-Steuerung (`zenit-ops worktree`)
```bash
# Alle Worktrees im Repository auflisten
zenit-ops worktree list /pfad/zum/repo

# Neues isoliertes Worktree mit Branch agent/feature-auth anlegen
zenit-ops worktree create feature-auth --repo /pfad/zum/repo

# Vollständigen Branch- + Working-Tree-Diff eines Worktrees prüfen
zenit-ops worktree diff /pfad/zum/worktree --repo /pfad/zum/repo

# Branch per Squash-Strategie mergen und Worktree + Branch danach aufräumen
zenit-ops worktree merge agent/feature-auth --strategy squash --delete-after-merge --delete-branch --repo /pfad/zum/repo

# Verwaiste Worktree-Metadaten bereinigen oder Worktree (inkl. Branch) entfernen
zenit-ops worktree prune /pfad/zum/repo
zenit-ops worktree remove /pfad/zum/worktree --delete-branch --repo /pfad/zum/repo
```

---

## 5. Live MCP Server Health Prober, Tool-Playground & MCP-Tools (75 Tools gesamt in `v1.14.0`)

Konfigurierte MCP-Server sind nur dann hilfreich, wenn sie tatsächlich starten, sauber über JSON-RPC 2.0 antworten und ihre Tools korrekt melden. Deshalb bietet **`/env-setup`** (sowie die CLI) Live-Verifikation und interaktives Tool-Testing.

### Live MCP Server Health Prober (`/env-setup` & `zenit-ops mcp-probe`)
Ein Klick auf **„Konfigurierte MCP-Server live testen“** (oder `zenit-ops mcp-probe` im Terminal) prüft alle im Workspace konfigurierten MCP-Server real:
- Startet den jeweiligen `stdio`-MCP-Server kurz an,
- führt den offiziellen **MCP JSON-RPC 2.0 Handshake (`initialize`)** sowie **`tools/list`** aus,
- misst die exakte Antwortzeit (**`latencyMs`** in Millisekunden),
- liest **`protocolVersion`**, **`serverName`**, **`serverVersion`** sowie Anzahl und vollständige Liste aller entdeckten Tools aus und meldet klare Fehlermeldungen bei Start- oder Handshake-Problemen.

```bash
# Alle konfigurierten MCP-Server eines Projekts live per JSON-RPC testen
zenit-ops mcp-probe /pfad/zum/repo
```

### Interaktiver MCP Tool-Playground (`/env-setup`)
Direkt unter dem Health Prober bietet `/env-setup` einen interaktiven **MCP Tool-Playground** für alle **75 nativen Zenit Ops MCP-Tools (`v1.14.0`)**:
- Dropdown mit allen 75 Tools (inkl. Kategorie & Beschreibung),
- JSON-Argument-Editor mit sinnvollen, tool-spezifischen Standardwerten (z. B. `{"query": "server"}` für `zenit_graph_query`, `{"action": "diff", "worktreePath": "..."}` für `zenit_worktree_manage` oder `{}` für Status-Tools),
- Live-Ausführung gegen den aktiven Workspace (`POST /api/workspaces/{id}/mcp/call`),
- Formatierte JSON-Ausgabe inkl. Status-Badge, Ausführungsdauer (`durationMs`) und 1-Klick-Kopierfunktion.

### Alle 75 nativen MCP-Tools (`zenit-ops mcp` — `v1.14.0`)

| Kategorie | Tool-Namen | Beschreibung |
| --- | --- | --- |
| **DevStack (2)** | `zenit_service_list`, `zenit_service_logs` | Listet erkannte/benutzerdefinierte Services inkl. PID/Port/Health und ruft strukturierte Daemon-/Datei-Logs & Health-Checks ab |
| **Worktrees (3)** | `zenit_worktree_list`, `zenit_worktree_create`, **`zenit_worktree_manage`** | Listet & erstellt Git Worktrees und steuert `diff`, `merge` (`no-ff`/`squash`/`ff-only`), `remove`, `prune`, `lock` & `unlock` (`v1.14.0`) |
| **EnvVault (1)** | `zenit_env_check` | Prüft `.env`-Vollständigkeit, `.gitignore`-Sicherheit, Health-Score und Secret Leak Radar (strikt maskiert) |
| **Code Knowledge Graph (27)** | `zenit_graph_query`, `zenit_graph_path`, `zenit_graph_explain`, `zenit_graph_report`, `zenit_graph_impact`, `zenit_graph_diff_impact`, `zenit_graph_context_pack`, `zenit_graph_analytics`, `zenit_graph_symbol`, `zenit_graph_hotspots`, `zenit_graph_subgraph`, `zenit_graph_arch_check`, `zenit_graph_communities`, `zenit_graph_history`, `zenit_graph_export`, `zenit_graph_gql`, `zenit_graph_contracts`, `zenit_graph_plan`, `zenit_graph_alerts`, `zenit_graph_callchain`, `zenit_graph_similar`, `zenit_graph_git_diff`, `zenit_graph_refactor_preview`, `zenit_graph_benchmark`, `zenit_graph_brief`, **`zenit_graph_api_connections`**, **`zenit_graph_federated`** | Lokale Graph-Intelligenz, API-Connections-Explorer, Multi-Projekt-Graph, Guardrails, GQL-Lite, Planer, 4× Clone-Radar & Agent Brief |
| **Orchestrierung & Subagents (7)** | `zenit_agents_list`, `zenit_subagent_spawn`, `zenit_subagent_status`, `zenit_subagent_result`, `zenit_subagent_cancel`, `zenit_pipeline_start`, **`zenit_subagents_manage`** | Spezialisten-Katalog (12 Built-ins), Subagent-Lifecycle & Multi-Layer-Pipelines |
| **Browser-QA & Audits (9)** | `zenit_browser_navigate`, `zenit_browser_dom`, `zenit_browser_click`, `zenit_browser_type`, `zenit_browser_eval`, `zenit_browser_screenshot`, `zenit_browser_console`, `zenit_browser_test`, `zenit_browser_audit` | Headless-CDP-Steuerung (inkl. inline PNG-Image-Blocks), E2E-Tests (16 Aktionen) & A11y-/Perf-Audits |
| **GitHub & GitLab Forge (9)** | `zenit_forge_instances`, `zenit_forge_issues`, `zenit_forge_prs`, `zenit_forge_pipelines`, `zenit_forge_releases`, `zenit_forge_repos`, `zenit_forge_git_sync`, `zenit_forge_changelog`, `zenit_forge_release_publish` | Issues, PRs/MRs, CI-Pipelines, Token-Git-Sync, Changelogs & Release-Publishing |
| **Git Studio / Git Client (4)** | `zenit_git_clone`, `zenit_git_changes`, `zenit_git_history`, `zenit_git_branch_stash` | Clone, Status/Staging/Commits, Log/Blame, Branches & Stashes |
| **Qualität, Review & Suche (3)** | **`zenit_quality_run`**, **`zenit_diff_review`**, **`zenit_code_search`** | Automatische Quality-Gates, statischer Pre-Commit-Sicherheits-Scan & Pure-Go Cross-Repo-Code-Suche (`v1.14.0`) |
| **Env-Architekt & `.agent/`-Migration (3)** | `zenit_env_analyze`, `zenit_env_status`, `zenit_migrate_agent` | Deep Stack Fingerprinting, `.agent/`-Readiness-Status sowie nicht-destruktive Auto-Migration nach `.agent/` |
| **API Studio (2)** | `zenit_api_routes`, `zenit_api_request` | Statische Route-Discovery und Live-HTTP-Runner mit Assertions |
| **Memory, Handoff & Tasks (5)** | `zenit_memory_search`, `zenit_memory_save`, `zenit_handoff_latest`, `zenit_tasks_list`, `zenit_task_update` | Langzeit-Speicher (`.agent/memory.md`), Session-Handoffs (`.agent/HANDOFF.md`) und Kanban-Task-Board |

---

## Weiterführende Dokumentation

- **[Subagent-Studio, Multi-Projekt-Graph, UI-Redesign & DevOps-Tiefe (`v1.14.0`)](SUBAGENTS_MULTIPROJECT_DEVOPS_V114.md)** — 12 Spezialisten-Subagents, 20× Audit-Swarm, API-Verbindungen-Explorer, Multi-Projekt-Graph, Git Studio, GitForge, Cron-Scheduler, K8s & SSH.
- **[KI-Umgebungs-Architekt, `.agent/`-Standard & Auto-Migration Guide](AI_ENVIRONMENT_ARCHITECT.md)** — Generischer `.agent/`-Standard, Auto-Migration (`migrate-agent`), Deep Stack Fingerprinting, 12-Server-MCP-Katalog, 7-Client-Merger & autonomer `env-architect`.
- **[Code Knowledge Graph Engine v5+ Architektur-Guide (`v1.14.0`)](CODE_GRAPH_ENGINE.md)** — Vollständige Referenz aller 27 Graph-Tools, 75 MCP-Tools & 16 Graph-CLIs.
- **[Antigravity, 75-Tool MCP-Server & Browser-QA Guide (`v1.14.0`)](ANTIGRAVITY_MCP_BROWSER.md)** — Gemini 4 Neon + Hydrogen Smart Routing, MCP Resources, Concurrent Stdio & Headless-CDP-Browser-QA.
