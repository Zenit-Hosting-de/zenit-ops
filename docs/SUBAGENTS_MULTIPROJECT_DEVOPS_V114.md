# Subagent-Studio, Multi-Projekt-Graph, UI-Redesign & DevOps-Tiefe (`v1.14.0`)

Dieser Entwickler-Guide dokumentiert alle großen Neuerungen von **Zenit Ops `v1.14.0`**: vom konfigurierbaren **Subagent-Studio (`/agents`) mit 12 kuratierten Spezialisten und 20-fach parallelem Audit-Swarm** über den **API-Verbindungen-Explorer (`/graph?tab=api`)** und **Cross-Workspace Multi-Projekt-Graphen (`/graph?tab=multi-project`)** bis hin zum **4-Gruppen-UI-Redesign mit WebSocket/SSE-Fallback & Notification-Center** sowie der umfassenden **DevOps-, Git-, Forge-, Scheduler-, K8s-, SSH- und Stabilitäts-Härtung**.

```text
  ┌──────────────────────────────────────────────────────────────────────────────────┐
  │                       ZENIT OPS v1.14.0 — ARCHITECTURE MAP                       │
  │                                                                                  │
  │  1. /agents               → Subagent-Studio · 12 Spezialisten · 20x Audit-Swarm  │
  │  2. /graph?tab=api        → 3-Tier API-Flow · Method- & Query-Param-Drift-Radar  │
  │  3. /graph?tab=multi-proj → Cross-Workspace Graph · Matrix · Cross-Repo Impact   │
  │  4. App-Shell & Realtime  → 4-Gruppen-Sidebar · WS→SSE-Fallback · Inbox-Drawer   │
  │  5. DevOps & Hardening    → Git Hunks/3-Way · Forge Reviews · Cron · 75 MCPs     │
  └──────────────────────────────────────────────────────────────────────────────────┘
```

> **Sicherheits- & Geheimnisschutz (`.env`, `.git/`):** Sämtliche neuen Module in `v1.14.0` folgen dem herstellerneutralen `.agent/`-Standard (`config.IsProtectedPath`), erzwingen Symlink-Confinement innerhalb der Workspace-Grenzen und verhindern konsequent das Auslesen, Committen oder Exportieren sensibler Dateien (`.env`, `.git/`, `.access_token`, Private Keys).

---

## Teil 1: Subagent-Studio (`/agents`) & 12 konfigurierbare Spezialisten

Mit **`/agents`** erhält Zenit Ops ein eigenständiges **Subagent-Studio** (`internal/config/subagent_catalog.go`, `internal/config/subagents.go`, `internal/runner/subagent_manager.go`). Statt generischer Einzel-Prompts lassen sich spezialisierte KI-Personas deklarativ als Markdown-Dateien mit YAML-Frontmatter unter **`.agent/agents/<id>.md`** verwalten, im visuellen Editor anpassen, einzeln starten oder als **paralleler Multi-Spezialisten-Swarm** ausführen.

### 1.1 Alle 12 kuratierten Built-in-Spezialisten im Überblick

Über `GET /api/subagents/catalog`, `zenit-ops agents catalog` oder den Tab **„Spezialisten-Katalog“** in `/agents` stehen **12 einsatzfertige Spezialisten** in 9 Kategorien bereit (`recommended`-Selektor installiert die 8 empfohlenen Kern-Spezialisten, `all`/`*` installiert alle 12):

| ID | Titel | Kategorie | Tier | Zugriff (`access`) | Worktree | Standard-Modell (`effort`) | Empfohlen | Schwerpunkt |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `security-auditor` | Sicherheits-Auditor | `security` | `verifier` | `read-only` | `false` | `gemini-4-neon` (`high`) | Ja | OWASP Top 10, Secret-Scans, Auth/CORS/CSRF/SSRF, Injection, Pfadsicherheit |
| `code-quality` | Code-Qualität & Wartbarkeit | `quality` | `reviewer` | `read-only` | `false` | `gemini-4-hydrogen` (`high`) | Ja | Komplexitäts-Hotspots, Clones/Duplikate, Zyklen, Dead Code, Error-Handling |
| `performance-analyst` | Performance & Skalierung | `performance` | `reviewer` | `read-only` | `false` | `gemini-4-hydrogen` (`high`) | Ja | CPU-/Memory-Hotspots, N+1-Queries, Lock-Contention, Bundle-/Render-Perf |
| `ui-ux-reviewer` | UI/UX, Design-System & A11y | `ui` | `reviewer` | `read-only` | `false` | `gemini-4-hydrogen` (`high`) | Ja | Informationsarchitektur, Design-Tokens (`var(--...)`), WCAG A11y, States |
| `api-architect` | API-Verbindungen & Contracts | `api` | `planner` | `read-only` | `false` | `gemini-4-neon` (`high`) | Ja | Frontend↔Backend API-Drift, HTTP-Methoden, Query-/DTO-Schemas, `CONTRACTS.md` |
| `test-engineer` | Test- & Qualitäts-Ingenieur | `testing` | `builder` | `worktree-write` | `true` | `gemini-4-hydrogen` (`high`) | Ja | Unit-, Integrations-, Race- (`-race`) & E2E-Tests, Edge-Cases, Flaky-Fixes |
| `devops-sre` | DevOps, Docker, K8s & Resilience | `devops` | `builder` | `worktree-write` | `true` | `gemini-4-hydrogen` (`high`) | Nein | Dockerfiles, K8s-Manifeste, EnvVault, CI/CD, Graceful Shutdown, Observability |
| `refactoring-specialist` | Refactoring & Modularisierung | `quality` | `builder` | `worktree-write` | `true` | `gemini-4-hydrogen` (`high`) | Nein | Monolith-Zerlegung, Clone-Abbau, Zyklus-Auflösung (Behavior-Preserving) |
| `backend-engineer` | Backend-Entwickler | `engineering` | `builder` | `worktree-write` | `true` | `gemini-4-hydrogen` (`high`) | Ja | Go/Node/Python/Rust-APIs, atomare Stores, Concurrency, Input-Validierung |
| `frontend-engineer` | Frontend-Entwickler | `engineering` | `builder` | `worktree-write` | `true` | `gemini-4-hydrogen` (`high`) | Ja | Angular/React/TypeScript-UI, Signal-State, Design-Tokens, barrierefreie Flows |
| `qa-browser-tester` | Autonomer Browser-QA-Tester | `testing` | `verifier` | `read-only` | `false` | `gemini-4-neon` (`high`) | Nein | Live-CDP-E2E-Prüfung, Console-/Network-Checks, visuelle Integrität & A11y |
| `architect` | System- & Multi-Repo-Architekt | `architecture` | `planner` | `read-only` | `false` | `gemini-4-neon` (`high`) | Nein | Cross-Repo-Architektur, Code-Graph-Analyse, ADRs & phasenweise Migration |

> **Smart-Model-Defaults:** Tiefenanalyse-, Architektur-, API-Contract- und Verifikations-Spezialisten (`security-auditor`, `api-architect`, `qa-browser-tester`, `architect`) nutzen standardmäßig **`gemini-4-neon` (`high`)**; schnelle Review- und Umsetzungs-Spezialisten (`code-quality`, `performance-analyst`, `ui-ux-reviewer`, `test-engineer`, `devops-sre`, `refactoring-specialist`, `backend-engineer`, `frontend-engineer`) nutzen **`gemini-4-hydrogen` (`high`)** mit aktivierter Retry-Eskalation (`escalate_on_retry: true`). Alle Defaults lassen sich im Studio-Editor oder direkt im YAML-Frontmatter pro Projekt überschreiben.

---

### 1.2 YAML-Frontmatter-Schema (`.agent/agents/<id>.md`)

Jede Subagent-Persona liegt versionierbar unter **`.agent/agents/<id>.md`** und bleibt zu älteren Markdown-Dateien ohne Frontmatter 100 % abwärtskompatibel (`ParseSubagentMarkdown` / `RenderSubagentMarkdown`). Schreibvorgänge erfolgen atomar (`writeFileAtomic`, Mode `0644`):

```markdown
---
id: security-auditor
title: Sicherheits-Auditor (Security Analysis)
description: Tiefgehende Sicherheitsanalyse für OWASP Top 10, Secrets, Auth/CORS/CSRF/SSRF.
category: security
icon: shield
tags:
  - security
  - owasp
  - audit
default_prompt: Führe eine vollständige Sicherheitsanalyse durch und liefere priorisierte Findings.
tier: verifier
access: read-only
worktree: false
provider: antigravity
model: gemini-4-neon
effort: high
rules:
  - 00-single-point-of-contact.md
allowed_mcp_tools:
  - zenit_graph_query
  - zenit_graph_callchain
  - zenit_graph_diff_impact
  - zenit_api_routes
  - zenit_env_check
max_tokens: 120000
timeout_sec: 480
escalate_on_retry: false
---
# Sicherheits-Auditor (Security Analysis)

Du bist ein spezialisierter Application-Security-Auditor im strikten Read-Only-Modus.
...
```

| Feld (YAML) | JSON-Feld | Erlaubte Werte / Bedeutung |
| --- | --- | --- |
| `id` | `id` | Normalisierte Slug-ID (`[a-z0-9-_]`), entspricht `<id>.md` |
| `title` / `description` | `title` / `description` | Anzeigetitel & Kurzbeschreibung im Studio und Katalog |
| `category` | `category` | `security`, `quality`, `performance`, `ui`, `api`, `testing`, `devops`, `architecture`, `engineering` |
| `icon` / `tags` | `icon` / `tags` | Material-Icon-Name & Such-Tags |
| `default_prompt` | `defaultPrompt` | Standard-Auftrag für 1-Klick-Start und Parallel-Swarm |
| `tier` | `tier` | `orchestrator`, `planner`, `builder`, `fast`, `reviewer`, `verifier` |
| `access` | `access` | `read-only` (keine Dateiänderungen), `workspace-write` (direkt im Workspace), `worktree-write` (erzwingt isolierten Git Worktree) |
| `worktree` | `worktree` | Explizites `true`/`false` für isolierte Git-Worktree-Ausführung |
| `provider` / `model` / `effort` | `provider` / `model` / `effort` | Optionales Provider-/Modell-Routing (`low`, `medium`, `high`, `xhigh`) |
| `rules` | `rules` | Aus `.agent/rules/*.md` zu injizierende Regeldateien (`00-*`-Regeln werden stets eingebunden) |
| `allowed_mcp_tools` | `allowedMcpTools` | Kuratierte MCP-Tool-Empfehlung/Grenze für die Persona |
| `max_tokens` / `timeout_sec` | `maxTokens` / `timeoutSec` | Token-Budget und Ausführungs-Timeout in Sekunden |
| `escalate_on_retry` | `escalateOnRetry` | Eskaliert bei Retry automatisch auf ein tieferes Modell |

---

### 1.3 Paralleler Audit-Swarm (bis zu 20 Subagents) & Worktree Diff/Merge/Cleanup

Im Tab **„Parallel-Swarm & Läufe“** in `/agents` lassen sich mehrere Spezialisten gleichzeitig auf einen Workspace (oder gezielten Multi-Repo-Layer) ansetzen:

- **Skalierbare Parallelität (`defaultMaxParallelSubagents = 8`, max. `20`)**: Der `Runner` reserviert Concurrency-Slots atomar *vor* der Worktree-Erstellung (`reservedSubagents`), sodass parallele `SpawnSubagent`-Aufrufe das konfigurierte Limit niemals überschreiten.
- **1-Klick Swarm-Presets**:
  - **Voll-Audit**: `security-auditor` + `code-quality` + `performance-analyst` + `ui-ux-reviewer` + `api-architect` (5 Read-Only-Spezialisten parallel ohne Dateikonflikte).
  - **Qualität & Tests**: `code-quality` + `test-engineer` + `refactoring-specialist`.
  - **Alle installierten Subagents** oder individuelle Mehrfachauswahl (bis zu 20 parallel).
- **Automatisches Post-Run Diff-Review**: Jeder abgeschlossene Schreib-Subagent durchläuft automatisch das statische Diff-Review (`reviewSafe`, `reviewFindings`).
- **Isolierter Worktree-Lifecycle (`Diff → Merge → Cleanup`)**:
  - Schreibende Subagents (`worktree-write` oder `useWorktree: true`) laufen in einem eigenen Git-Worktree unter `<dataDir>/worktrees/subagents/<runId>` auf Branch `subagent/<runId>-<specId>` (mit automatischem Pruning alter Worktrees > 24 h / max. 8 behalten).
  - **Diff prüfen (`GET .../runs/{runId}/diff`)**: Zeigt committete und uncommittete Änderungen (`changedFiles`, `diffStat`, `diff`) samt statischen Review-Findings.
  - **Kontrolliert mergen (`POST .../runs/{runId}/merge`)**: Unterstützt die Strategien **`no-ff`** (Standard), **`squash`** und **`ff-only`**, committet bei Bedarf uncommittete Worktree-Änderungen sauber (`autoCommit`) und meldet Commit-SHA oder Konflikte ohne den Haupt-Branch zu korrumpieren.
  - **Worktree aufräumen (`POST .../runs/{runId}/cleanup`)**: Entfernt das temporäre Subagent-Worktree sauber vom Dateisystem.

---

### 1.4 Subagent REST-API, CLI & MCP-Steuerung

#### REST-API
| Methode & Pfad | Funktion |
| --- | --- |
| `GET /api/subagents/catalog` | Liefert alle 12 Built-in-Spezialisten-Vorlagen (`templates`) und Kategorien (`categories`) |
| `GET /api/workspaces/{id}/agents` | Listet alle installierten `.agent/agents/*.md`-Personas (inkl. geparster `SubagentSpec`) |
| `POST /api/workspaces/{id}/agents/install` | Installiert einzelne Vorlagen (`templateId`), Listen (`templateIds`) oder Bundles (`"recommended"`, `"all"`) mit optionalem `overwrite` & `layerId` |
| `PUT /api/workspaces/{id}/agents/{name}/spec` | Validiert und speichert eine strukturierte `SubagentSpec` atomar als YAML-Frontmatter + Markdown |
| `DELETE /api/workspaces/{id}/agents/{name}` | Entfernt eine Subagent-Definition sicher aus `.agent/agents/` |
| `POST /api/workspaces/{id}/subagents/spawn` | Startet einen Subagent-Lauf (`subagent`, `prompt`, `layerId`, `useWorktree`, `keepWorktree`, `wait`, Modell-Overrides) |
| `GET /api/workspaces/{id}/subagents/runs` | Listet aktive & abgeschlossene Subagent-Läufe inkl. Runtime-Status |
| `GET /api/workspaces/{id}/subagents/runs/{runId}` | Detailstatus, Output, `changedFiles` & `reviewFindings` eines Laufs |
| `POST /api/workspaces/{id}/subagents/runs/{runId}/cancel` | Bricht einen laufenden Subagent-Job sauber ab |
| `GET /api/workspaces/{id}/subagents/runs/{runId}/diff` | Lädt `SubagentWorktreeDiff` für ein isoliertes Subagent-Worktree |
| `POST /api/workspaces/{id}/subagents/runs/{runId}/merge` | Mergt den Subagent-Branch (`{ "strategy": "no-ff" \| "squash" \| "ff-only" }`) |
| `POST /api/workspaces/{id}/subagents/runs/{runId}/cleanup` | Entfernt das isolierte Subagent-Worktree nach Abschluss |

#### CLI (`zenit-ops agents`)
```bash
# Alle 12 Built-in-Spezialisten (oder nach Kategorie / Empfehlungen gefiltert) anzeigen
zenit-ops agents catalog
zenit-ops agents catalog --category security --json
zenit-ops agents catalog --recommended

# Spezialisten in .agent/agents/ installieren (einzeln, Bundle oder alle 12)
zenit-ops agents install recommended --path /pfad/zum/projekt
zenit-ops agents install security-auditor api-architect --path /pfad/zum/projekt --overwrite
zenit-ops agents install all --path /pfad/zum/projekt

# Installierte Subagents auflisten oder entfernen
zenit-ops agents list /pfad/zum/projekt --json
zenit-ops agents delete devops-sre --path /pfad/zum/projekt
```

#### MCP (`zenit_subagents_manage` & Orchestrierungs-Tools)
Externe AI-Agenten verwalten und starten Spezialisten direkt über das neue MCP-Tool **`zenit_subagents_manage`** (`action`: `list` | `catalog` | `install`; `save`, `delete` und Überschreiben sind über MCP gesperrt und nur in der WebUI/CLI möglich) im Zusammenspiel mit den 6 bestehenden Orchestrierungs-Tools (`zenit_agents_list`, `zenit_subagent_spawn`, `zenit_subagent_status`, `zenit_subagent_result`, `zenit_subagent_cancel`, `zenit_pipeline_start`):

```json
{
  "name": "zenit_subagents_manage",
  "arguments": {
    "action": "install",
    "templateIds": ["security-auditor", "api-architect", "code-quality"],
    "overwrite": false
  }
}
```

---

## Teil 2: API-Verbindungen-Explorer (`/graph?tab=api`) & Multi-Projekt-Graph (`/graph?tab=multi-project`)

In `v1.14.0` wächst der Code-Graph-Hub `/graph` auf **9 Tabs** an und macht End-to-End-API-Verträge sowie Abhängigkeiten über beliebige Projekte hinweg visuell und deterministisch (0 LLM-Calls) erfahrbar.

### 2.1 API-Verbindungen-Explorer (`/graph?tab=api`) & 3-Tier-SVG-Flow

Die Engine (`internal/codegraph/api_connections.go`) analysiert sowohl einzelne Repositories (`AnalyzeAPIConnections`) als auch föderierte Multi-Repo-/Multi-Layer-Projekte (`AnalyzeFederatedAPIConnections`) und visualisiert sie in **`<app-graph-api-connections>`** als interaktives **3-Tier-SVG-Flow-Diagramm**:

```text
  ┌────────────────────────┐      ┌────────────────────────────────┐      ┌────────────────────────┐
  │  Spalte 1: Frontend    │      │   Spalte 2: API-Endpunkte      │      │  Spalte 3: Backend     │
  │  Services / Aufrufer   │ ───▶ │   [GET|POST|PUT|DELETE] /api/… │ ───▶ │  Handler (Datei:Zeile) │
  │  (Layer + Call-Count)  │      │   Status: OK/MISMATCH/BROKEN   │      │  Query-Params & Layer  │
  └────────────────────────┘      └────────────────────────────────┘      └────────────────────────┘
```

- **Interaktives Fokus-Highlighting**: Hover oder Klick auf einen Frontend-Service, einen API-Endpunkt oder einen Backend-Handler hebt exakt die verbundene 3-Tier-Kette über farbige Bézier-Kurven hervor (grün = `matched`, bernstein/gestrichelt = `method_mismatch`, rot = `broken_call`).
- **Scope- & Filterleiste**: Umschalter zwischen **Aktuelles Repo / Layer** (`single`) und **Federated Cross-Repo** (`federated`), Domain-Gruppen-Filter (z. B. `/api/workspaces`, `/api/v1/orders`), Freitextsuche und Status-Filter (`all`, `problems`, `method_mismatch`, `broken_call`, `unused_route`, `matched`).
- **HTTP-Methoden-Mismatch-Erkennung (`method_mismatch`)**:
  - Erkennt zuverlässig, wenn das Frontend eine existierende Backend-Route mit einer falschen HTTP-Methode aufruft (z. B. Frontend sendet `PUT /api/orders/:id`, Backend definiert nur `PATCH /api/orders/:id`).
  - **Intelligente Koexistenz**: Hat dieselbe Backend-Route sowohl gültige Aufrufer als auch einen abweichenden Verb-Aufruf, erzeugt Zenit Ops zusätzlich einen virtuellen `method_mismatch`-Eintrag, damit sowohl der funktionierende Contract als auch der fehlerhafte Aufruf sichtbar bleiben.
- **Statische Query-Parameter-Mismatch-Erkennung**:
  - Extrahiert Backend-Query-Parameter statisch aus Go (`Query().Get/Has`, `FormValue`, Gin/Echo `Query`/`QueryParam`/`DefaultQuery`), JS/TS (`req.query.*`, Destructuring, NestJS `@Query(...)`, Hono `c.req.query(...)`) und Python (`request.args.get`, `request.query_params.get`, FastAPI `Query(...)`).
  - Vergleicht sie mit den vom Frontend übergebenen Query-Parametern (z. B. `?search=` im Frontend vs. `q` im Backend) und dokumentiert Abweichungen direkt in `mismatchDetails` und am `APICallerInfo.note`.
- **Coverage & Note (`A–F`)**: Berechnet `coveragePercent`, `healthGrade`, `crossRepoConnections` und liefert zusätzlich den fertigen 3-Tier-Subgraph (`graphNodes`, `graphEdges`) für Canvas- und MCP-Integration.

### 2.2 Cross-Workspace Multi-Projekt-Graph (`/graph?tab=multi-project`)

Mit **`internal/codegraph/multi_project.go`** und **`<app-graph-multi-project>`** sprengt der Code Knowledge Graph die Grenzen eines einzelnen Workspaces:

- **Beliebige Workspaces kombinieren (`POST /api/graph/multi-project`)**:
  - Wähle in der UI per Multi-Select-Chips beliebige registrierte Workspaces (Single-Repo oder Multi-Layer) — auch unabhängige Repositories wie `backend-api`, `customer-portal`, `admin-ui` und `shared-sdk`.
  - `BuildMultiWorkspaceGraph` führt alle Teilgraphen kollisionsfrei mit **`<layerID>::<nodeID>`**-Namespacing in einem `Unified`-Gesamtgraph zusammen und berechnet **Unified PageRank**, **God Nodes**, **Architektur-Health (`A–F`)**, **Tarjan-Zyklen** sowie **Cross-Project API-Connections**.
- **Spezifische Cross-Layer-Link-Erkennung (`CALLS_API`, `IMPORTS`, `SHARES_CONTRACT`, `CALLS`)**:
  - Ordnet Cross-Repo-API-Aufrufe direkt den jeweiligen Backend-Routen anderer Projekte zu.
  - Löst **Go-Module** (inkl. verschachtelter `go.mod` / `go.work`) und **NPM-/TypeScript-Pakete** gezielt bis auf Subpath-, benannte Symbol- (`import { OrderButton } from '@acme/ui'`) oder `package.json`-Entrypoint-Dateien auf.
- **Project Dependency Matrix (`ProjectMatrix`)**:
  - Tabellarische und visuelle Projekt-zu-Projekt-Matrix (`From → To`) mit Gesamtzahl der Kopplungen (`totalLinks`), aufgeschlüsselt nach **API-Links** (`apiLinkCount`), **Paket-Imports** (`importLinkCount`) und **Shared Contracts** (`contractCount`) inklusive Beispiel-Endpunkten (`sampleEndpoints`) und Beispiel-Paketen (`samplePackages`).
- **Cross-Projekt Blast-Radius Simulation (`POST /api/graph/multi-project/impact`)**:
  - `SimulateFederatedImpact` simuliert die Auswirkung einer Änderung an einer Datei, einem Symbol oder einer HTTP-Route (z. B. `GET /api/orders` oder `backend::internal/orders/handler.go`) über alle ausgewählten Projekte hinweg (Tiefe `1–5`, Standard `4`).
  - Ergänzt fehlende Cross-Project-API-Kanten automatisch in einem flachen Arbeitsgraphen, hebt den `riskScore` bei projektübergreifenden Auswirkungen an (Cross-Project-Bonus bis `+20` Punkte) und gruppiert betroffene Knoten nach Quell- vs. Fremdprojekt (`affectedSubsystems`, betroffene Routen & Tests).

### 2.3 REST-API, CLI & MCP für API-Verbindungen & Multi-Projekt-Graphen

| Schnittstelle | Endpunkt / Befehl / Tool | Beschreibung |
| --- | --- | --- |
| **REST** | `GET /api/workspaces/{id}/graph/api-connections?layer=...&federated=true` | Endpunkt-für-Endpunkt API-Connection-Map + 3-Tier-Flow-Subgraph |
| **REST** | `POST /api/graph/multi-project` (`{ "workspaceIds": [...] }`) | Kombiniert ausgewählte (oder alle) Workspaces zu einem `FederatedGraphSummary` inkl. `projectMatrix` & `apiConnections` |
| **REST** | `POST /api/graph/multi-project/impact` (`{ "workspaceIds": [...], "target": "...", "maxDepth": 4 }`) | Cross-Projekt Blast-Radius Simulation (`ImpactReport`) |
| **CLI** | `zenit-ops graph-api [pfad] [--federated] [--workspaces id1,id2] [--strict] [--refresh] [--json]` | Terminal- & CI-Gate-Analyse (`--strict` → Exit-Code `1` bei `broken_call` oder `method_mismatch`) |
| **CLI** | `zenit-ops graph-federated [pfad] [--workspaces id1,id2] [--impact <ziel>] [--hops 4] [--json]` | Multi-Projekt-Graph, Project Dependency Matrix & Cross-Projekt-Impact im Terminal |
| **MCP** | `zenit_graph_api_connections` (`path`, `federated`, `group`, `statusFilter`) | Liefert API-Connection-Summary, gefilterte Endpunkte & 3-Tier-Subgraph an AI-Agenten |
| **MCP** | `zenit_graph_federated` (`workspaceIds`, `allWorkspaces`, `impactTarget`, `maxDepth`) | Föderierter Multi-Projekt-Graph, Matrix, Unified-Health & optionale Impact-Simulation |

```bash
# CI-Gate: Bricht ab, sobald ein Frontend-API-Call defekt ist oder eine falsche HTTP-Methode nutzt
zenit-ops graph-api /pfad/zum/projekt --federated --strict

# Cross-Workspace Multi-Projekt-Graph mit Blast-Radius für eine geänderte Backend-Route
zenit-ops graph-federated --workspaces backend-api,frontend-web,shared-ui --impact "GET /api/orders" --hops 4
```

---

## Teil 3: UI-Redesign, Echtzeit-Architektur & In-App-Notification-Center

Die Angular-Oberfläche wurde in `v1.14.0` für große Multi-Repo-Setups und den stabilen Dauerbetrieb (lokal und im LAN) spürbar aufgeräumt und gehärtet:

### 3.1 4-Gruppen-Collapsible-Sidebar & Dynamische Topbar
- **4 einklappbare Navigationsgruppen** (`frontend/src/app/app.ts`, `app.html`):
  1. **Steuerzentrale**: Projekt-Cockpit (`/cockpit`), Mission Control (`/mission-control`), Subagent-Studio (`/agents`, mit Live-Counter laufender Subagents), Pipelines (`/pipelines`, mit Active-Badge), Task-Board (`/tasks`), Automationen (`/automations`).
  2. **Architektur & Wissen**: Code-Graph (`/graph`), Langzeit-Speicher (`/memory`), Code-Suche (`/code`), Regeln & Policies (`/rules`), AI-Umgebung (`/env-setup`), Telemetrie (`/telemetry`).
  3. **Git & Releases**: Git Studio (`/git-client`), GitHub & GitLab (`/git-forge`), Worktrees (`/worktrees`), Releases (`/releases`), Workspaces (`/repos`, mit Workspace-Zähler).
  4. **DevOps & Infrastruktur**: Services, Docker & `.env` (`/services`), API-Studio (`/api-studio`), Browser & QA (`/browser`), Kubernetes (`/kubernetes`), SSH (`/ssh`), Provider & System (`/providers`).
- **Persistenter Zustand**: Einklapp-Zustände bleiben in `localStorage` (`zenit.sidebar.collapsedGroups`) erhalten; eine zugeklappte Gruppe mit aktiver Route zeigt einen dezenten Indikator-Punkt.
- **Topbar Workspace- & dynamischer Provider-Switcher**:
  - Direkter Workspace-Wechsel aus jeder Ansicht heraus.
  - Der **Provider-Switcher** baut sich vollständig dynamisch aus der Live-Provider-Erkennung auf (inkl. `✓`/`✗`-Verfügbarkeitsmarkierung und benutzerdefiniertem Custom-CLI-Label) — kein starrer Provider-Dropdown mehr.
  - Kompakter Live-Streifen für Tages-Tokens, Tageskosten und Wochenbudget-Fortschrittsbalken.

### 3.2 URL- & `localStorage`-State ohne 6-Sekunden-Reset
- **Deep-Linking & F5-Stabilität**: Der aktive Workspace synchronisiert bidirektional zwischen `?ws=<workspaceId>` in der URL und `localStorage` (`zenit.selectedWorkspaceId`). Unter-Ansichten wie `/graph?tab=api` oder `/graph?tab=multi-project` halten ihren Tab-Status über `?tab=...` auch nach einem Reload bei.
- **Kein 6s-Polling-Reset mehr**: `WorkstationStateService.selectedWorkspace` nutzt strukturelle Gleichheitsprüfung (`workspacesStructurallyEqual`), sodass der 6-Sekunden-Status-Refresh keine unnötigen Signal-Emissionen oder Formular-/Scroll-Resets in aktiven Komponenten auslöst.

### 3.3 WebSocket-Stabilität & automatischer SSE-Fallback
In `frontend/src/app/core/stream.service.ts` bleibt der Live-Event-Stream auch hinter restriktiven Firmen-Proxies oder bei kurzzeitigen Netzwerkunterbrechungen zuverlässig verbunden:
- **Exponentieller Reconnect-Backoff**: `[2s, 4s, 8s, 16s, 30s]` statt Reconnect-Stürmen.
- **Automatischer SSE-Fallback**: Nach **3 aufeinanderfolgenden WebSocket-Fehlern** (`WS_FAILURES_BEFORE_SSE = 3`) schaltet die UI automatisch von `GET /api/events/ws` auf **Server-Sent Events (`GET /api/events/stream`, `EventSource`)** um (`streamMode: 'ws' | 'sse' | 'disconnected'`) und versucht periodisch ein Upgrade zurück auf WebSocket.
- **Ressourcenschonend**: Pausiert das Hintergrund-Polling automatisch via `visibilitychange`, sobald der Browser-Tab inaktiv ist, und debounced Event-getriebene Refreshes auf `500 ms`.

### 3.4 In-App-Notification-Center (LAN-HTTP-sicher)
Der neue **Notification-Drawer** (`frontend/src/app/core/notification-drawer.component.ts` & `notifications.service.ts`) ersetzt die Abhängigkeit von der browserseitigen `Notification`-API (die über unverschlüsseltes LAN-HTTP oft gesperrt ist):
- **100 % LAN-HTTP-fähig**: Alle Pipeline-, Subagent-, Agent-Job-, Service- und Automations-Ereignisse landen sofort in der persistenten In-App-Inbox (`localStorage`), begleitet von Toasts und einem Unread-Badge in der Topbar — ganz ohne HTTPS- oder Browser-Berechtigungszwang.
- **6 Filter-Tabs**: `Alle`, `Ungelesen`, `Pipelines`, `Agenten`, `Services`, `Fehler` — inklusive „Alle als gelesen markieren“, Einzel-Dismiss und **1-Klick-Deep-Link** direkt in die zugehörige Ansicht/den Workspace.
- **Optionale Desktop-Notifications**: Wenn der Browser in einem sicheren Kontext (`localhost` / HTTPS) läuft und die Berechtigung erteilt wurde, werden Desktop-Benachrichtigungen optional zusätzlich ausgelöst.

---

## Teil 4: DevOps-Tiefe & Stabilitäts-Upgrades

### 4.1 Git Studio (`/git-client`)
- **Hunk-Level Staging, Unstaging & Discard**: Einzelne Unified-Diff-Hunks direkt per Stdin über `git apply --cached --unidiff-zero` bzw. `--reverse` stagen, unstagen oder verwerfen (`POST .../git/client/stage-patch`, `unstage-patch`, `discard-patch`).
- **3-Way-Konflikteditor**: `GET .../git/client/conflict/detail` extrahiert die echten Git-Index-Stages `:1:` (Base), `:2:` (Ours) und `:3:` (Theirs) samt explizitem Hinweis auf die umgekehrte Ours/Theirs-Semantik während eines `git rebase`; `POST .../git/client/conflict/save` speichert die aufgelöste Datei sicher innerhalb des Repos und stagt sie optional direkt.
- **Git Blame & Datei-Historie**: Zeilenweises Blame (`GET .../git/client/blame`) und Datei-Inhalt an beliebigen Commits (`GET .../git/client/file-at-commit`).
- **Integrierter Pre-Commit Security- & Diff-Scan**: Direkt im Commit-Composer prüft **„Security & Diff-Scan“** den gestagten Diff auf Secret-Leaks, geschützte Pfade, Debug-Reste und große Binärdateien (zusätzlich per CLI `zenit-ops review --scope staged --strict` & MCP `zenit_diff_review`).
- **Virtuelles Scrolling & sauberes Discard**: Modularisiertes Git Studio mit virtuellem Scrolling für große Diffs; `DiscardFiles` behandelt neu gestagte Dateien, Unborn-HEADs und Konflikte sauber ohne `MERGE_HEAD` zu zerstören.

### 4.2 GitHub & GitLab Forge (`/git-forge`)
- **Vollständiger PR/MR-Review-Workflow**: Detailansicht (`GET .../forge/prs/{number}`), geänderte Dateien & begrenzte Unified Patches (`.../files`), chronologische allgemeine & Inline-Kommentare (`.../comments`) sowie formale Reviews (`POST .../forge/prs/{number}/review` mit `APPROVE`, `REQUEST_CHANGES`, `COMMENT` + Inline-Kommentaren) — einheitlich für GitHub, GitHub Enterprise, GitLab und Self-Hosted GitLab.
- **Issue-Management & 1-Klick Issue → Task-Board**: Issues öffnen/schließen (`POST .../forge/issues/{number}/state`) und per **„→ Task-Board“** direkt als Kanban-Aufgabe im aktiven Workspace anlegen.
- **Per-Job-CI-Logs & Pipeline-Abbruch**: Einzelne CI-Job-Logs abrufen (`GET .../forge/pipelines/jobs/{jobId}/log`), laufende Pipelines abbrechen (`POST .../forge/pipelines/{pipelineId}/cancel`) und faires Log-Budget bei mehreren fehlgeschlagenen Jobs (bis `16 KB` für einen einzelnen Job; `6 KB`/Job bzw. `24 KB` gesamt bei mehreren Jobs, damit spätere Jobs frühere Fehler nicht abschneiden).
- **CLI-Härtung**: `zenit-ops forge add --token-env <VAR>` vermeidet Klartext-Tokens in Shell-Historie und Prozesslisten.

### 4.3 Task-Board ↔ Pipeline/PR Auto-Sync
- **Automatische Status- & PR-Synchronisierung** (`internal/tasks/store.go`, `internal/pipeline/engine.go`, `internal/runner/runner.go`):
  - Über entkoppelte Lifecycle-Callbacks (`SetRunLifecycleCallback`, `SetJobLifecycleCallback`) aktualisiert Zenit Ops verknüpfte Kanban-Tasks automatisch bei Statuswechseln (`UpdateByPipelineRun`, `UpdateByJobID`) — z. B. bei Pipeline-Abschluss (`DONE`), Fehlschlag (`FAILED`), Blockade (`BLOCKED`/`AWAITING_APPROVAL`) oder PR-Erstellung (neu erstellte PR-URLs werden automatisch am Task angehängt).
- **Prozessübergreifende Store-Sicherheit**: Lesezugriffe prüfen Dateimetadaten (`mtime`/`size`) und laden Änderungen anderer Prozesse (z. B. Daemon ↔ `zenit-ops mcp`) automatisch nach; Schreibzugriffe nutzen atomare Advisory-Lockfiles (`O_CREATE|O_EXCL`) mit automatischer Stale-Lock-Wiederherstellung.

### 4.4 Echter 5-Feld-Cron-Scheduler (`/automations`)
- **Pure-Go Cron-Engine (`internal/scheduler/cron.go`)**: Unterstützt Standard-5-Feld-Cron-Ausdrücke (`minute hour dom mon dow`, Vixie-Semantik), Wildcards (`*`), Steps (`*/n`, `a-b/n`), Ranges (`a-b`), Listen (`1,5,10-15`), Monats-/Wochentagsnamen (`jan–dec`, `sun–sat`) sowie die Makros `@hourly`, `@daily`, `@midnight`, `@weekly`, `@monthly`.
- **Kalender-Validierung & Missed-Run-Coalescing**: Unmögliche Daten (z. B. `0 0 31 2 *`) werden bereits beim Speichern abgelehnt; nach einem Daemon-Neustart werden verpasste Läufe sauber in die Zukunft geschoben statt einen Ausführungs-Sturm auszulösen.
- **Asynchrone Dispatch-Engine**: Fällige Aufgaben werden nicht-blockierend mit atomarem Per-Task-Guard (`running[taskID]`) gestartet und unterstützen jetzt auch **Multi-Layer-Pipelines** (`PipelineStarter`) und **Projekt-Skripte** (`ScriptRunner`).

### 4.5 DevStack, Docker, EnvVault, API-Studio, Browser, Kubernetes & SSH Upgrades
- **DevStack, Docker, EnvVault & Worktrees**: `.env`/`.env.local`-Injektion, Auto-Restart-Policies (`never`/`on-failure`/`always`), topologischer `DependsOn`-Start, Bun/uv/Poetry/Monorepo-Discovery, Docker `exec`/`inspect`/`stats`/`rm` & 8 Compose-Aktionen, EnvVault Multi-Layer/Git-Tracked-Schutz/Delete/Sync-Example sowie Worktree Branch-Diffs, Merge-Strategien & Lock/Unlock — vollständig dokumentiert in [docs/DEVSTACK_WORKTREES.md](DEVSTACK_WORKTREES.md).
- **API-Studio, Browser & Snapshots**: `{{var}}`-Environments, Auth Helpers, 10 Assertions, `followRedirects`, cURL-Export, persistente Browser-E2E-Szenarien (16 Aktionen + HTTP-4xx/5xx-Response-Bodies) und Team-Blueprint Layer-/Metadaten-Round-Trip — vollständig dokumentiert in [docs/API_STUDIO_AUDITS.md](API_STUDIO_AUDITS.md) und [docs/ANTIGRAVITY_MCP_BROWSER.md](ANTIGRAVITY_MCP_BROWSER.md).
- **Kubernetes (`/kubernetes`, `internal/k8s/k8s.go`)**:
  - Multi-File-`KUBECONFIG`-Merging nach K8s-Regeln und direkter Context-Wechsel (`POST /api/k8s/context`).
  - Vollständige Workload-Übersicht (`GET /api/k8s/workloads` — Deployments, Services, Ingresses), `GET /api/k8s/describe`, `GET /api/k8s/yaml` (blockiert `Secret`-Objekte strikt gegen unbeabsichtigte Exfiltration!), `POST /api/k8s/rollout-restart`, `POST /api/k8s/scale` und `POST /api/k8s/pods/delete`.
  - Präzise Pod-Status-Auflösung (`Terminating`, Init-Container-Fehler, `CrashLoopBackOff`, `ImagePullBackOff`, `OOMKilled`), Container-Targeting (`-c`) & `--previous`-Logs, Event-Sortier-Fallback sowie OOM-sicherer `limitedBuffer`.
- **SSH (`/ssh`, `internal/sshclient/`)**:
  - Schlüsselbasierte Authentifizierung mit **`SSH_AUTH_SOCK` (`ssh-agent`)**-Fallback (inkl. Priorisierung passender `.pub`-Dateien), **`POST /api/ssh/hosts/{hostId}/reset-host-key`** zum kontrollierten TOFU-Re-Pinning nach Server-Neuinstallationen, UTF-8-Multi-Byte-Chunk-Buffering im WebSocket-Terminal, periodische SSH-Keepalives & initiales PTY-Sizing.
  - Gehärtete Agent-SSH-Gruppen-Policy: Word-Boundary-Präfixprüfung (`ps` matcht nicht mehr `psql`, `ls` nicht mehr `lsof`) und Token-basierte Read-Only-Prüfung (entpackt `env`/`nohup`/`nice`/`timeout`-Wrapper ohne False Positives auf Dateinamen wie `cat /etc/passwd`).

### 4.6 Zentrale P0-Stabilitäts- & Sicherheits-Fixes
- **Multi-Layer-Pipeline-Engine (`internal/pipeline/`)**:
  - Diamond-DAG-Fan-In-Fix & Skip-Propagierung (`propagateSkippedLayerLocked`) sowie Deadlock-Schutz, damit Pipelines bei übersprungenen Teilzweigen niemals im Zustand `RUNNING` hängen bleiben.
  - Atomare `MaxHops`-Vorabprüfung vor Inkrementierung von `activeCount` (kein Zähler-Leak bei Zyklus-Abbruch), parallele `ApproveLayer`-Freigabe ohne Überschreiben paralleler Pending-Approvals und `AbortAllActive()` für sauberen Daemon-Shutdown (`SIGINT`/`SIGTERM`).
  - Deterministisches Zero-LLM Post-Run Static Diff-Review-Gate über committete (`baseRef...HEAD`), uncommittete und ungetrackte Änderungen.
- **EventBus & Persistenz (`internal/bus/bus.go`)**: Race-sicheres Pub/Sub, automatische **5-MiB JSONL-Log-Rotation** mit `.1`-Backup und duplikatfreies Zusammenführen von Disk- und In-Memory-Historie.
- **Server- & Auth-Härtung (`internal/server/auth.go`)**: Strikte CORS-/CSRF-Allowlist, WebSocket-CSWSH-Schutz, Rate-Limiting, `MaxBytes`-Request-Limits sowie Loopback-geprüfte `X-Forwarded-Proto`/`X-Forwarded-Host`-Auswertung für TLS-terminierende Reverse Proxies.
- **IdleWatchdog & Prozessgruppen (`internal/providers/watchdog.go`, `quality`, `scripts`, `pipeline`)**: Worktree-`.git`-Pointer-Unterstützung (`gitdir:`), BFS-Verzeichnis-Sampling ohne Symlink-Escape oder Starvation großer Geschwisterordner sowie sauberes OS-Prozessgruppen-Cleanup auf Unix & Windows.
- **MCP-Sicherheit, Code-Suche & Updater**: Symlink-Auflösung gegen Protected-Path-Bypass in `internal/mcp/server.go`, Pure-Go Cross-Repo-Code-Suche (`zenit-ops search`, `zenit_code_search`), Quality-Gate-CLI/MCP (`zenit-ops quality`, `zenit_quality_run`), Diff-Review-CLI/MCP (`zenit-ops review`, `zenit_diff_review`), SemVer-2.0.0-konformer Versionsvergleich in `internal/updater/updater.go` und Daemon-Log-Endpunkt (`GET /api/system/daemon/logs`).

### 4.7 Steuerer-Hub: Hub-and-Spoke Multi-Repo-Orchestrierung (`/pipelines`, `v1.14.1`)
- **Zentraler Read-Only-Steuerer (`role: orchestrator`, `access: read-only`)**: Das 1-Klick-Preset **„Steuerer-Hub (Steuerer → 4 isolierte Repos)“** richtet `steuerer` im gemeinsamen Elternverzeichnis aller Repositories (z. B. `~/projects`) ein und speist automatisch die Zero-LLM-CodeGraph-Analyse, Multi-Projekt-Abhängigkeitsmatrix und Cross-Repo-API-Verbindungen in seinen Prompt ein.
- **Dynamische selektive Verteilung**: Nach Read-Only-Analyse gibt der Steuerer einen JSON-Verteilungsplan (`subtaskPrompt`, `acceptanceCriteria`, `dependsOn`, `skip`, `skipReason`) aus. Irrelevante Repos werden sauber übersprungen (`SKIPPED`), relevante Repos starten parallel in eigenen isolierten Git Worktrees.
- **Strikte Repo-Isolation mit expliziter Ausnahme**: `backend`, `daemon` und `ui-lib` dürfen **niemals direkt untereinander kommunizieren** (`canRequest: ["steuerer"]`). Einzige explizit freigegebene Direktverbindung ist **`frontend ↔ ui-lib`** (`canRequest: ["ui-lib", "steuerer"]`). Jede andere Cross-Repo-Abstimmung wird konkurrenz-sicher über die FIFO-Vermittlungswarteschlange (`pendingUpstreamQueue`) des Steuerers geroutet.

---

## Weiterführende Dokumentation

- **[Code Knowledge Graph Engine Guide (`v1.14.0`)](CODE_GRAPH_ENGINE.md)** — API-Connections, Multi-Projekt-Graph, Parser- & 4×-Similarity-Upgrades, 27 Graph-MCPs & 16 Graph-CLIs.
- **[Antigravity, 75-Tool MCP-Server & Browser-QA Guide (`v1.14.0`)](ANTIGRAVITY_MCP_BROWSER.md)** — Alle 75 MCP-Tools, 5 MCP-Resources, Concurrent Stdio, Screenshot Image Blocks & Browser-E2E-Szenarien.
- **[API Endpoint Studio, Browser Audits & Team-Blueprints (`v1.14.0`)](API_STUDIO_AUDITS.md)** — `{{var}}`-Environments, Auth Helpers, Redirect-Toggle, cURL-Export & Blueprint Layers-Round-Trip.
- **[Closed-Loop DevStack, Docker, EnvVault & Git Worktrees (`v1.14.0`)](DEVSTACK_WORKTREES.md)** — `.env`-Injektion, Auto-Restart, `DependsOn`, Docker `exec`/`inspect`/`stats`/`rm` & Worktree-Strategien.
