# Antigravity, 75-Tool MCP-Server & Browser-QA Guide (`v1.14.0`)

Dieser Entwickler-Guide zeigt Schritt für Schritt, wie du in **Zenit Ops `v1.14.0`**:
1. **Google Antigravity (`agy`)** mit **Gemini 4 Neon + Hydrogen Smart Routing** und den **4-/5-Agenten-Pipelines** einrichtest,
2. externe AI-Clients (**Antigravity, Claude Code, Codex, Gemini CLI & Cursor**) an den nativen **75-Tool MCP-Server (`zenit-ops mcp`)** (erweitert von 68 auf **75 Live-Tools**, inkl. **5 MCP-Resources**, **Concurrent Stdio** bis 16 parallele Calls und nativen **Screenshot Image Blocks**) sowie den generischen **`.agent/`-Standard** anbindest, und
3. **persistente E2E-Browser-Szenarien** (16 Aktionen + HTTP-4xx/5xx-Response-Bodies) sowie den autonomen **Browser-QA-Test-Agenten (`qa-browser`)** lokal gegen Angular-, React- oder Go-Web-Apps ausführst.

---

## 1. Google Antigravity (`agy`) mit Gemini 4 Neon + Hydrogen einrichten

### Schritt 1: Umgebung & CLI prüfen
Prüfe zuerst im Terminal, ob `agy` im `PATH` liegt und von Zenit Ops erkannt wird:

```bash
zenit-ops doctor
agy models
```

Zenit Ops startet beim Hochfahren (und bei Refresh in `/providers`) automatisch `agy models`, erkennt deine lokal freigeschalteten Modelle live und führt sie mit kuratierten Metadaten zusammen:

| Modell-ID | Rolle / Tier | Effort-Flag (`--effort`) | Typischer Einsatz |
| --- | --- | --- | --- |
| `gemini-4-neon` | `planner` | unterstützt (`low`/`medium`/`high`) | Architektur, Planung, API-Contracts, Backend, `ui-lib` & Browser-QA |
| `gemini-4-neon-xhigh` | `deep` | im Slug enthalten *(kein `--effort`)* | Maximale Reasoning-Tiefe für komplexe Bugs, Reviews & Retry-Eskalation |
| `gemini-4-hydrogen` | `fast` | unterstützt (`low`/`medium`/`high`) | Schnelle Ausführung & Implementation (~4× sparsamer im Quota) |
| `gemini-4-hydrogen-high` | `fast` | im Slug enthalten *(kein `--effort`)* | Schnelle Ausführung mit erhöhtem Reasoning für UI & Worker |
| `gemini-4-carbon` | `deep` | unterstützt | Schwergewicht für tiefes System- & Codebase-Reasoning |

> **Hinweis zu Effort-Flags:** Bei Suffix-Modellen (`-xhigh`, `-high`, `-medium`, `-low`) lässt Zenit Ops `--effort` beim `agy -p`-Aufruf automatisch weg, damit keine doppelten Effort-Parameter entstehen.

### Schritt 2: Antigravity als Standard-Provider aktivieren
1. Öffne Zenit Ops (`http://127.0.0.1:3333`) und wechsle zu **Provider & Setup (`/providers`)** oder wähle oben in der Top-Bar **„Antigravity (agy)“**.
2. Prüfe im Panel **„Antigravity Orchestrator (Gemini 4 Neon + Hydrogen)“**, dass `agy` als verfügbar angezeigt wird und die Live-Modellliste geladen ist.
3. In **Mission Control (`/mission-control`)** stehen dir zusätzlich Schnell-Presets für `gemini-4-neon (high)` und `gemini-4-hydrogen (high)` sowie 1-Klick-Eskalation fehlgeschlagener Jobs auf `gemini-4-neon (high)` zur Verfügung.

### Schritt 3: Wie Smart Routing & Auto-Retry-Eskalation funktionieren
Wenn für einen Pipeline-Layer der Provider `antigravity` aktiv ist (oder als Workspace-Standard gilt), wählt `ResolveExecutionModel` automatisch das optimale Modell:

- **Planner-/Architektur-/QA-Rollen** (`backend`, `ui-lib`, `architect`, `api`, `infra`, `qa-browser`, `qa`, `e2e`)  
  → Startet mit **`gemini-4-neon` (`high`)**  
  → Eskaliert bei Retry (`retryCount > 0`) automatisch auf **`gemini-4-neon-xhigh`**
- **Execution-Rollen** (`frontend`, `daemon`, `worker`, `service`, `cli`, `docs`, `tests`)  
  → Startet mit **`gemini-4-hydrogen` (`high`)** (~4× quota-effizienter)  
  → Eskaliert bei Retry (`retryCount > 0`) automatisch auf **`gemini-4-neon` (`high`)**
- **Explizite Konfiguration:** Ein individuell gesetztes `model` / `retryModel` im Layer hat immer Vorrang.

### Schritt 4: Das 4-Agenten-Preset anwenden (`Backend → Frontend + Daemon ↔ UI-Lib`)
1. Lege unter **Projekt & Session starten (`/setup`)** ein Multi-Repo-Projekt an (oder öffne ein bestehendes Projekt).
2. Wechsle zu **Pipelines & Ebenen (`/pipelines`)** und klicke oben auf **„Antigravity Neon + Hydrogen (Multi-Repo 4 Agenten)“**.
3. Passe bei Bedarf die Repository-Pfade der 4 vorkonfigurierten Layer an:

| Layer-ID | Rolle | Provider & Start-Modell | Retry-Eskalation | Zusammenspiel & Schutz |
| --- | --- | --- | --- | --- |
| `backend` | `backend` | `antigravity` / `gemini-4-neon` (`high`) | `gemini-4-neon-xhigh` | Post-Hook `go test ./...`, isolierter Worktree, triggert `frontend` & `daemon` parallel nur bei Contract-Änderung (`CONTRACTS.md`, `watchPatterns`) |
| `frontend` | `frontend` | `antigravity` / `gemini-4-hydrogen` (`high`) | `gemini-4-neon` | Post-Hook `npm run build`, isolierter Worktree, darf via `NEEDS_UPSTREAM` Komponenten bei `ui-lib` anfordern |
| `ui-lib` | `ui-lib` | `antigravity` / `gemini-4-neon` (`high`) | `gemini-4-neon-xhigh` | Post-Hook `npm run build:lib`, isolierter Worktree, **`requireApproval: true`** (menschliche Freigabe vor Upstream-Änderung) |
| `daemon` | `daemon` | `antigravity` / `gemini-4-hydrogen` (`high`) | `gemini-4-neon` | Post-Hook `go test ./...`, isolierter Worktree, läuft parallel zu `frontend`, darf `backend` anfragen |

### Schritt 5: Das 5-Agenten-Preset inkl. Browser-QA-Test-Agent (`qa-browser`)
Für ein vollständiges **5-Agenten-Setup** (`Backend → Frontend + Daemon ↔ UI-Lib`, gefolgt von `Frontend → Browser QA-Agent`) bietet Zenit Ops zwei Wege:

**Option A — 1-Klick 5-Agenten-Preset in `/pipelines`:**
1. Klicke in **Pipelines & Ebenen (`/pipelines`)** auf **„5 Agenten inkl. Browser QA-Test-Agent“**.
2. Zenit Ops ergänzt das 4-Agenten-Preset automatisch um den 5. Layer `qa-browser` und verdrahtet `frontend` → `triggers: ["qa-browser"]`:
   - **ID / Rolle:** `qa-browser` / `qa-browser` (*Browser QA-Test-Agent (E2E / CDP)*)
   - **Provider & Modell:** `antigravity` / `gemini-4-neon` (`high`), Retry-Eskalation auf `gemini-4-neon-xhigh`
   - **Pfad & Isolation:** Frontend-Repo (z. B. `../frontend`), isolierter Git Worktree (`useWorktree: true`)
   - **Rückkopplung:** Prüft die laufende UI End-to-End über `zenit_browser_navigate`, `zenit_browser_dom`, `zenit_browser_test` und `zenit_browser_console` und meldet reproduzierbare UI-Fehler über `canRequest: ["frontend"]` (`STATUS: NEEDS_UPSTREAM`) direkt zurück an den Frontend-Agenten.

**Option B — On-Demand als dedizierter `qa-browser`-Agent (`/browser`):**
- Starte den Agenten nach einem Pipeline-Lauf (oder jederzeit direkt) unter **Browser & QA-Agent (`/browser`) → Tab „Autonomer Browser-Test-Agent (qa-browser)“**. Details dazu folgen in [Abschnitt 4](#4-e2e-browser-tests--autonomer-browser-qa-test-agent-qa-browser).

---

## 2. Nativen 75-Tool MCP-Server (`zenit-ops mcp`) verbinden

Zenit Ops bringt einen nativen **MCP JSON-RPC 2.0 Stdio-Server** (Protokollversion `2024-11-05`) direkt in der Single-Binary mit. Er benötigt weder Node.js noch Python zur Laufzeit und verbindet externe Coding-Agenten direkt mit:
- dem lokalen **Code Knowledge Graph** (`.zenit-graph/`, **27 Tools** inkl. API-Connections & Multi-Projekt-Graph),
- **Subagent-Orchestrierung & Spezialisten-Katalog** (**7 Tools** inkl. `zenit_subagents_manage`),
- **GitHub & GitLab Forge + Git Studio** (**13 Tools**),
- **Quality-Gate, Diff-Review & Pure-Go Code-Suche** (**3 Tools**),
- **DevStack, Worktrees, EnvVault & API Studio** (**8 Tools** inkl. `zenit_worktree_manage`),
- **Langzeit-Speicher, Handoffs, Task-Board & `.agent/`-Architekt** (**8 Tools**),
- **5 nativen MCP-Resources (`zenit://workspace/*`)** via `resources/list` & `resources/read`, sowie
- dem eingebauten **Headless-CDP-Browser** (**9 Tools** inkl. inline PNG-Image-Blocks, A11y/Perf Audits, Lazy-Start & automatischem Cleanup beim Beenden).

### Konfigurations-Snippets automatisch erzeugen
Statt Pfade manuell abzutippen, erzeugt Zenit Ops fertige Snippets mit exakt aufgelöstem Binary- und Workspace-Pfad:

```bash
# Alle 5 Clients auf einmal ausgeben
zenit-ops mcp-config /pfad/zum/projekt

# Oder gezielt für einen Client:
zenit-ops mcp-config /pfad/zum/projekt --client antigravity
zenit-ops mcp-config /pfad/zum/projekt --client claude-code
zenit-ops mcp-config /pfad/zum/projekt --client codex
zenit-ops mcp-config /pfad/zum/projekt --client gemini-cli
zenit-ops mcp-config /pfad/zum/projekt --client cursor
```

Die gleichen Copy-Paste-Snippets findest du auch in der WebUI unter **Provider & Setup (`/providers`)**.

### Client-Konfigurationen (Copy-Paste)

Ersetze `/pfad/zu/zenit-ops` (falls `zenit-ops` im `PATH` liegt, genügt `"zenit-ops"`) und `/pfad/zum/projekt` durch deine lokalen Pfade.

#### 1. Google Antigravity
In der MCP-Konfiguration von Antigravity eintragen:

```json
{
  "mcpServers": {
    "zenit-ops": {
      "command": "zenit-ops",
      "args": [
        "mcp",
        "--workspace",
        "/pfad/zum/projekt"
      ]
    }
  }
}
```

#### 2. Claude Code
Direkt per CLI registrieren:

```bash
claude mcp add zenit-ops -- zenit-ops mcp --workspace /pfad/zum/projekt
```

Oder projektlokal als `.mcp.json` im Repository-Root:

```json
{
  "mcpServers": {
    "zenit-ops": {
      "command": "zenit-ops",
      "args": [
        "mcp",
        "--workspace",
        "/pfad/zum/projekt"
      ]
    }
  }
}
```

#### 3. OpenAI Codex CLI
In `~/.codex/config.toml` hinzufügen:

```toml
[mcp_servers.zenit-ops]
command = "zenit-ops"
args = ["mcp", "--workspace", "/pfad/zum/projekt"]
```

#### 4. Gemini CLI
In `~/.gemini/settings.json` (bzw. `.gemini/settings.json` im Projekt):

```json
{
  "mcpServers": {
    "zenit-ops": {
      "command": "zenit-ops",
      "args": [
        "mcp",
        "--workspace",
        "/pfad/zum/projekt"
      ]
    }
  }
}
```

#### 5. Cursor
In `.cursor/mcp.json` (projektlokal) oder `~/.cursor/mcp.json` (global):

```json
{
  "mcpServers": {
    "zenit-ops": {
      "command": "zenit-ops",
      "args": [
        "mcp",
        "--workspace",
        "/pfad/zum/projekt"
      ]
    }
  }
}
```

> **Optionales Flag `--workspace-id`:** Wenn du einen spezifischen Zenit-Ops-Workspace explizit adressieren möchtest, kannst du zusätzlich `"--workspace-id", "<workspace-id>"` an `args` anhängen. Standardmäßig ordnet Zenit Ops den Workspace automatisch anhand des `--workspace`-Pfads zu.

---

## 3. Kern-Referenz der MCP-Tools, Resources & Concurrent Stdio (75 Live-Tools in `v1.14.0`)

`zenit-ops mcp` stellt in `v1.14.0` insgesamt **75 native MCP-Tools** bereit (`internal/mcp/server.go`, erweitert von 68 auf **75 Live-Tools**) sowie **5 MCP-Resources**, **Concurrent Stdio** und **native Screenshot-Image-Blocks**. Vollständige Detailreferenzen zu Code-Graph, Subagent-Studio, Env-Architekt, DevStack und Worktrees findest du ergänzend in [docs/SUBAGENTS_MULTIPROJECT_DEVOPS_V114.md](SUBAGENTS_MULTIPROJECT_DEVOPS_V114.md), [docs/CODE_GRAPH_ENGINE.md](CODE_GRAPH_ENGINE.md), [docs/AI_ENVIRONMENT_ARCHITECT.md](AI_ENVIRONMENT_ARCHITECT.md) und [docs/DEVSTACK_WORKTREES.md](DEVSTACK_WORKTREES.md).

### Die 7 neuen MCP-Tools in `v1.14.0` (68 → 75 Live-Tools)

| Tool-Name | Kategorie | Parameter *(Pflicht **fett**)* | Funktion |
| --- | --- | --- | --- |
| `zenit_graph_api_connections` | Code-Graph | `path`, `federated` *(bool)*, `group`, `statusFilter` *(`matched` \| `method_mismatch` \| `broken_call` \| `unused_route`)* | Analysiert Frontend↔Backend API-Verbindungen Endpunkt-für-Endpunkt (Methoden-/Query-Param-Mismatches, defekte Aufrufe, ungenutzte Routen & 3-Tier-Flow-Subgraph) einzeln oder föderiert. |
| `zenit_graph_federated` | Code-Graph | `workspaceIds` *(string[])*, `allWorkspaces` *(bool)*, `impactTarget`, `maxDepth` *(1–5, Std. 4)* | Baut einen föderierten Multi-Layer- oder Cross-Workspace-Code-Graph inkl. Project Dependency Matrix, Cross-Layer-Links, Unified-Health & optionaler Cross-Projekt-Blast-Radius-Simulation. |
| `zenit_subagents_manage` | Orchestrierung | `action` *(`list` \| `catalog` \| `install` \| `save` \| `delete`)*, `category`, `templateId`/`templateIds`, `overwrite`, `id`, `spec`/Top-Level-Felder | Listet konfigurierbare Spezialisten-Subagents in `.agent/agents/*.md` und installiert die 12 kuratierten Built-in-Vorlagen. `save`, `delete` und `install` mit `overwrite` sind über MCP gesperrt (Bearbeitung in der WebUI). |
| `zenit_quality_run` | Qualität & Review | `layerId`, `path`, `detectOnly` *(bool)* | Führt automatisch erkannte und benutzerdefinierte Quality-Gate-Checks (Go vet/test, npm/pnpm/yarn/bun build/lint/test, pytest/ruff, cargo test, `.agent/quality.json`) aus und liefert strukturiertes JSON. |
| `zenit_diff_review` | Qualität & Review | `scope` *(`working` \| `staged` \| `range:A..B`)*, `layerId`, `path` | Statischer Pre-Commit-Sicherheits- & Diff-Review-Scan auf Secret-Leaks, geschützte Pfade, Debug-Reste und große/binäre Dateien. |
| `zenit_code_search` | Code-Suche | `query`, `regex`, `caseSensitive`, `pathGlob`, `contextLines` *(0–10)*, `limit`, `todos` *(bool)*, `layerId`, `path` | Schnelle Pure-Go-Volltext-, Regex- und Glob-Suche über alle Workspace-Repositories (inkl. `.gitignore`/`.agentignore`- & Secret-Schutz) sowie TODO/FIXME/HACK/BUG-Scanner (`todos: true`). |
| `zenit_worktree_manage` | Git-Worktrees | **`action`** *(`diff` \| `merge` \| `remove` \| `prune` \| `lock` \| `unlock`)*, `worktreePath`/`name`/`branch`, `baseRef`, `strategy` *(`no-ff` \| `squash` \| `ff-only`)*, `forceDirtySource`, `deleteAfterMerge`, `deleteBranch`, `commitMessage`, `force`, `reason` | Vollständiger Git-Worktree-Lifecycle inkl. Branch-Diffs, Merge-Strategien, automatischer Bereinigung und Lock/Unlock-Schutz. |

### Native MCP Resources (`resources/list` & `resources/read`, `v1.14.0`)

Neben `tools` meldet der Server beim Handshake (`initialize`) nun auch die Capability **`resources`**. Kompatible MCP-Clients können Kern-Kontextdokumente des Workspaces direkt über `resources/list` entdecken und per `resources/read` (mit striktem Symlink- & Protected-Path-Confinement) abrufen:

| Resource-URI | Name | Quelle & Inhalt (`text/markdown`) |
| --- | --- | --- |
| `zenit://workspace/agents-md` | `AGENTS.md` | Agenten-Betriebsanweisungen (`AGENTS.md` / `.agent/AGENTS.md`) |
| `zenit://workspace/agent-brief` | `Agent Architecture Brief` | Token-budgetierter Architektur-Brief (`.zenit-graph/agent-brief.md` oder dynamisch aus dem Code Knowledge Graph erzeugt) |
| `zenit://workspace/handoff` | `Session Handoff` | Aktuellstes Session-Handoff (`.agent/HANDOFF.md` oder Handoff-Store) |
| `zenit://workspace/memory` | `Long-Term Workspace Memory` | Kuratierte ADRs, Konventionen, Gotchas & Contracts (`.agent/memory.md` oder Memory-Store) |
| `zenit://workspace/contracts` | `CONTRACTS.md` | API- und Architektur-Verträge (`CONTRACTS.md` / `.agent/CONTRACTS.md`) |

### Concurrent Stdio, Request-Cancellation & gecachte Graph-Engine (`v1.14.0`)
- **Parallele Ausführung (`maxConcurrentMCPCalls = 16`)**: `ServeStdio` führt `tools/call`-, `resources/list`- und `resources/read`-Anfragen parallel in einem begrenzten Goroutine-Pool aus — zeitintensive Aufrufe (z. B. Browser-Tests oder Graph-Builds) blockieren schnelle parallele Abfragen nicht mehr.
- **Thread-sichere `stdout`-Serialisierung**: Alle JSON-RPC-Antworten werden über einen Schreib-Mutex atomar zeilenweise serialisiert (bis `4 MiB` Zeilenpuffer).
- **Kooperativer Abbruch (`notifications/cancelled`)**: Empfängt der Server eine MCP-`notifications/cancelled`-Nachricht für eine laufende `requestId`, bricht er den zugehörigen `context.Context` sofort sauber ab.
- **Persistenter Graph-Engine-Cache**: Der MCP-Server hält eine thread-sichere `*codegraph.Engine`-Instanz heiß im Speicher und gibt sowohl Engine als auch den Headless-Browser bei `Close()` sauber frei.

### Code-Graph Core (4 von 27 Graph-Tools)

| Tool-Name | Parameter *(Pflicht **fett**)* | Funktion |
| --- | --- | --- |
| `zenit_graph_query` | **`query`** *(string)*, `maxNodes` *(integer, Standard: 20)* | Durchsucht den lokalen Code Knowledge Graph nach Dateien, Symbolen, Routen oder Subsystemen inkl. 1-Hop-Nachbarschaft. |
| `zenit_graph_path` | **`from`** *(string)*, **`to`** *(string)* | Verfolgt den kürzesten Abhängigkeits- oder Aufrufpfad zwischen zwei Knoten im Code Knowledge Graph. |
| `zenit_graph_explain` | **`node`** *(string)* | Erklärt einen Knoten (Datei, Symbol, Paket oder Route) mit eingehenden und ausgehenden Kanten sowie Nachbarn. |
| `zenit_graph_report` | `refresh` *(boolean, optional)* | Liefert die Architektur-Übersicht des Repositories mit God Nodes, Subsystemen, Sprachen und Kennzahlen (`refresh: true` erzwingt einen frischen Scan). |

### Langzeit-Speicher, Handoff, `.agent/`-Migration & Task-Board (6 Tools)

| Tool-Name | Parameter *(Pflicht **fett**)* | Funktion |
| --- | --- | --- |
| `zenit_memory_search` | `query` *(string)*, `type` *(`adr` \| `convention` \| `gotcha` \| `api_contract` \| `infra` \| `snippet`)* | Durchsucht den strukturierten Langzeit-Speicher des Workspaces per Volltext-, Tag- und Typ-Filter. |
| `zenit_memory_save` | **`type`** *(enum)*, **`title`** *(string)*, **`content`** *(string)*, `tags` *(string[])*, `pinned` *(boolean)* | Speichert eine neue Entscheidung (ADR), Konvention, Gotcha oder API-Contract dauerhaft und synchronisiert `.agent/memory.md`. |
| `zenit_handoff_latest` | *(keine)* | Liefert das aktuellste kompakte Session-Handoff des Workspaces als Markdown (`.agent/HANDOFF.md`) für einen nahtlosen Kontext-Einstieg. |
| `zenit_migrate_agent` | `dryRun` *(boolean)*, `includeClaude` *(boolean)*, `removeEmptyLegacy` *(boolean)* | Migriert bestehende `.agents/`-Ordner & `.agentsignore` (sowie optional read-only Alt-Konfigurationen) nicht-destruktiv in den generischen `.agent/`-Standard. |
| `zenit_tasks_list` | `status` *(`backlog` \| `in_progress` \| `review` \| `done`)* | Listet Aufgaben aus dem Kanban-Task-Board des Workspaces (optional nach Status gefiltert). |
| `zenit_task_update` | **`taskId`** *(string)*, `status` *(`backlog` \| `in_progress` \| `review` \| `done`)*, `priority` *(`low` \| `medium` \| `high` \| `critical`)* | Aktualisiert Status und/oder Priorität einer bestehenden Kanban-Aufgabe. |

### Browser, E2E-QA & Audits (9 Tools — inkl. inline Screenshot Image Blocks)

| Tool-Name | Parameter *(Pflicht **fett**)* | Funktion |
| --- | --- | --- |
| `zenit_browser_navigate` | **`url`** *(http/https)*, `viewportWidth` *(int ≥ 100)*, `viewportHeight` *(int ≥ 100)* | Öffnet eine URL im eingebauten Headless-Browser (optional mit Viewport-Größe) und liefert URL, Titel, HTTP-Status, Fehlerzähler und Ladezeit. |
| `zenit_browser_dom` | `maxChars` *(integer, Standard: 4000)* | Erstellt einen kompakten DOM-Snapshot der aktuellen Seite mit Überschriften, interaktiven Elementen (Tag, Text, Selektor, Placeholder/Aria-Label) und Textvorschau. |
| `zenit_browser_click` | **`selector`** *(string)* | Klickt ein sichtbares Element per CSS-Selektor oder sichtbarem Text-Label und liefert eine Beschreibung des geklickten Elements. |
| `zenit_browser_type` | **`selector`** *(string)*, **`text`** *(string)*, `clear` *(boolean, Standard: true)* | Gibt Text in ein Eingabefeld (CSS-Selektor, Placeholder, Aria-Label, Name oder Label) ein und löst `input`-/`change`-Events aus. |
| `zenit_browser_eval` | **`expression`** *(string)* | Wertet einen JavaScript-Ausdruck im Seitenkontext aus (inkl. Promise-Await) und gibt das Ergebnis als JSON zurück. |
| `zenit_browser_screenshot` | `fullPage` *(boolean, Standard: false)* | **(`v1.14.0` Image Blocks)** Erstellt einen PNG-Screenshot, speichert ihn unter `~/.zenit-ops/screenshots/` (automatisches Pruning auf max. 100 Screenshots) und liefert sowohl einen JSON-Metadaten-`text`-Block (`path`, `bytes`, `url`, `title`, Viewport) **als auch einen nativen MCP-`image`-Content-Block (`mimeType: "image/png"`, Base64)** direkt für multimodale Vision-Agenten. |
| `zenit_browser_console` | *(keine)* | Liefert alle erfassten Live-Browser-Konsolenmeldungen (inkl. JS-Exceptions) sowie HTTP-4xx/5xx- und Netzwerkfehler **inkl. gekappter HTTP-Response-Bodies (bis 4 KB UTF-8-sicher)**. |
| `zenit_browser_test` | **`url`** *(http/https)*, `name` *(string)*, `preset` *(`smoke` \| `responsive` \| `ui`)*, `steps` *(TestStep[])* | Führt ein deklaratives E2E-Szenario (Preset oder beliebige der 16 unterstützten Schritt-Aktionen) aus und liefert einen strukturierten Pass/Fail-Bericht inkl. Multi-Page-Fehlerlogs, HTTP-Response-Bodies und Screenshot-Pfaden. |
| `zenit_browser_audit` | `url` *(optional)* | Führt ein vollständiges A11y-, Performance- & DOM-Hygiene-Audit im Headless-Browser aus (Scores `0–100`, Note `A–F`, CSS-Selektoren). |

### Alle 75 nativen MCP-Tools nach Kategorie (`v1.14.0`)
- **Code Knowledge Graph (27)**: `zenit_graph_query`, `zenit_graph_path`, `zenit_graph_explain`, `zenit_graph_report`, `zenit_graph_impact`, `zenit_graph_diff_impact`, `zenit_graph_context_pack`, `zenit_graph_analytics`, `zenit_graph_symbol`, `zenit_graph_hotspots`, `zenit_graph_subgraph`, `zenit_graph_arch_check`, `zenit_graph_communities`, `zenit_graph_history`, `zenit_graph_export`, `zenit_graph_gql`, `zenit_graph_contracts`, `zenit_graph_plan`, `zenit_graph_alerts`, `zenit_graph_callchain`, `zenit_graph_similar`, `zenit_graph_git_diff`, `zenit_graph_refactor_preview`, `zenit_graph_benchmark`, `zenit_graph_brief`, **`zenit_graph_api_connections`**, **`zenit_graph_federated`**
- **Orchestrierung & Subagents (7)**: `zenit_agents_list`, `zenit_subagent_spawn`, `zenit_subagent_status`, `zenit_subagent_result`, `zenit_subagent_cancel`, `zenit_pipeline_start`, **`zenit_subagents_manage`**
- **Browser, E2E-QA & Audits (9)**: `zenit_browser_navigate`, `zenit_browser_dom`, `zenit_browser_click`, `zenit_browser_type`, `zenit_browser_eval`, `zenit_browser_screenshot`, `zenit_browser_console`, `zenit_browser_test`, `zenit_browser_audit`
- **GitHub & GitLab Forge & Releases (9)**: `zenit_forge_instances`, `zenit_forge_issues`, `zenit_forge_prs`, `zenit_forge_pipelines`, `zenit_forge_releases`, `zenit_forge_repos`, `zenit_forge_git_sync`, `zenit_forge_changelog`, `zenit_forge_release_publish`
- **Git Studio / Git Client (4)**: `zenit_git_clone`, `zenit_git_changes`, `zenit_git_history`, `zenit_git_branch_stash`
- **DevStack, Worktrees & EnvVault (6)**: `zenit_service_list`, `zenit_service_logs`, `zenit_worktree_list`, `zenit_worktree_create`, **`zenit_worktree_manage`**, `zenit_env_check`
- **Qualität, Diff-Review & Code-Suche (3)**: **`zenit_quality_run`**, **`zenit_diff_review`**, **`zenit_code_search`**
- **KI-Umgebungs-Architekt & `.agent/`-Migration (3)**: `zenit_env_analyze`, `zenit_env_status`, `zenit_migrate_agent`
- **API Endpoint Studio (2)**: `zenit_api_routes`, `zenit_api_request`
- **Langzeit-Speicher, Handoff & Task-Board (5)**: `zenit_memory_search`, `zenit_memory_save`, `zenit_handoff_latest`, `zenit_tasks_list`, `zenit_task_update`

---

## 4. E2E-Browser-Tests & Autonomer Browser-QA-Test-Agent (`qa-browser`)

### Schritt 1: Headless-Browser prüfen
Zenit Ops sucht automatisch nach einer lokal installierten Chromium-Engine (`google-chrome`, `google-chrome-stable`, `chromium`, `chromium-browser`, `microsoft-edge`, `brave` bzw. Standard-Installationspfade unter Linux, macOS und Windows).

Falls dein Browser an einem benutzerdefinierten Pfad liegt, setze vor dem Start die Umgebungsvariable `ZENIT_BROWSER_BIN`:

```bash
export ZENIT_BROWSER_BIN=/usr/bin/chromium
zenit-ops
```

Den aktuellen Erkennungsstatus siehst du sofort oben unter **Browser & QA-Agent (`/browser`)** (oder per `GET /api/browser/status`).

### Schritt 2: Lokale Web-App starten
Starte deine zu testende Anwendung wie gewohnt lokal (oder über den integrierten **DevStack** unter `/services` bzw. den **Projekt-Skript-Runner** unter `/repos`):

```bash
# Beispiel Angular
npm start                 # -> http://127.0.0.1:4200

# Beispiel React / Vite
npm run dev               # -> http://127.0.0.1:5173

# Beispiel Go Web-App
go run ./cmd/server       # -> http://127.0.0.1:8080
```

### Schritt 3: Interaktive Prüfung, persistente E2E-Szenarien & HTTP-Response-Bodies (`v1.14.0`)

#### Option A — Direkt in der WebUI (`/browser`)
1. **Tab „Live-Browser & Inspector“**: Öffne deine lokale URL, wechsle Viewports (Desktop `1440×900`, Mobile `390×844` etc.), inspiziere interaktive DOM-Elemente per Klick, führe Klicks/Eingaben/JS-Eval aus und prüfe Konsolen- sowie Netzwerkfehler (inkl. HTTP-4xx/5xx-Response-Body-Vorschau) live neben dem Screenshot.
2. **Tab „E2E-Tests & Szenarien“**:
   - Starte eines der **3 integrierten Presets** per 1-Klick:
     - **`smoke` (`smoke-zero-error`)** — *Smoke-Test & Zero-Error Audit*: lädt die Ziel-URL, prüft auf nicht-leeres DOM, 0 Konsolenfehler, 0 HTTP-4xx/5xx-Fehler + Screenshot.
     - **`responsive` (`responsive-desktop-mobile`)** — *Responsive Check*: prüft Desktop (`1440×900`) und Mobile (`390×844`) auf horizontalen Overflow (`scrollWidth <= innerWidth + 4`) und Konsolenfehler inkl. Screenshots beider Viewports.
     - **`ui` (`interactive-ui-health`)** — *Interaktiver UI-Health-Check*: prüft sichtbare Überschriften, interaktive Bedienelemente, Konsolen- und Netzwerkfreiheit + Screenshot.
   - **Persistente Custom-Szenarien (`v1.14.0`)**: Speichere, bearbeite und lösche eigene wiederverwendbare E2E-Szenarien dauerhaft pro Workspace unter `~/.zenit-ops/browser-scenarios/<workspace-id>.json` (`0600` atomar, REST: `GET/POST/DELETE /api/workspaces/{id}/browser/scenarios`).
   - **Alle 16 unterstützten Schritt-Aktionen (`v1.14.0`, +5 neu)**:
     - Navigation & Interaktion: `navigate`, `wait`, `click`, `type`, **`press_key`** (z. B. `Enter`, `Escape`, `Tab`, `Control+a`, `Shift+Tab`, `Meta+k`), **`hover`** (CSS `:hover` / `mouseenter`), **`select_option`** (`<select>` nach Value oder Label), `eval`, `viewport`, `screenshot`.
     - Assertions: `assert_text`, `assert_selector`, **`assert_url`** (URL-/Muster-Prüfung mit Timeout), **`assert_not_visible`** (prüft Verschwinden von Modals/Loadern/Fehlern), `assert_no_console_errors`, `assert_no_network_errors`.
3. **Multi-Page-Fehlerakkumulation & HTTP-4xx/5xx-Response-Bodies (`v1.14.0`)**:
   - Konsolen- und Netzwerkfehler werden nur zu Beginn eines Szenarios geleert, sodass mehrseitige Flows (`navigate` → Login → Dashboard) Fehler über **alle** besuchten Seiten hinweg vollständig erfassen (serialisiert über `runMu` gegen gleichzeitige Zugriffe).
   - Bei jedem fehlgeschlagenen HTTP-Request (`4xx`/`5xx`) lädt die CDP-Engine automatisch via `Network.getResponseBody` textuelle Antwort-Bodies (JSON, Text, HTML, XML — UTF-8-sicher auf **4 KB** begrenzt) und hängt sie als `responseBody` direkt an den `NetworkError`-Eintrag.
   - Bei einem fehlgeschlagenen Schritt speichert Zenit Ops automatisch einen Fehler-Screenshot, protokolliert den Lauf unter `~/.zenit-ops/browser-tests/<workspace-id>.json` (bis zu 30 Läufe, ohne Base64-Bloat auf Platte) und bietet einen **1-Klick-Button**, um alle Fehler inkl. Response-Bodies direkt an den autonomen `qa-browser`-Agenten zu übergeben.

#### Option B — Per MCP direkt aus Antigravity / Claude Code / Codex / Cursor
Sobald `zenit-ops mcp` verbunden ist, kann dein Agent E2E-Tests direkt selbst auslösen — z. B. mit einem Preset:

```json
{
  "name": "zenit_browser_test",
  "arguments": {
    "url": "http://127.0.0.1:4200",
    "preset": "responsive"
  }
}
```

Oder mit benutzerdefinierten E2E-Schritten inkl. der neuen `v1.14.0`-Aktionen (`press_key`, `hover`, `select_option`, `assert_url`, `assert_not_visible`):

```json
{
  "name": "zenit_browser_test",
  "arguments": {
    "url": "http://127.0.0.1:4200",
    "name": "Login, Filter & Dashboard Flow",
    "steps": [
      { "action": "viewport", "value": "1440x900" },
      { "action": "navigate", "target": "http://127.0.0.1:4200/login" },
      { "action": "type", "target": "input[name='email']", "value": "dev@example.com" },
      { "action": "type", "target": "input[name='password']", "value": "secret-dev-pw" },
      { "action": "press_key", "target": "input[name='password']", "value": "Enter" },
      { "action": "assert_url", "value": "/dashboard", "timeoutMs": 3000 },
      { "action": "assert_not_visible", "target": ".loading-spinner" },
      { "action": "select_option", "target": "#plan-select", "value": "pro" },
      { "action": "hover", "target": "#info-tooltip-btn" },
      { "action": "assert_selector", "target": "main h1" },
      { "action": "assert_no_console_errors" },
      { "action": "assert_no_network_errors" },
      { "action": "screenshot", "value": "full" }
    ]
  }
}
```

### Schritt 4: Autonomen Browser-QA-Test-Agenten (`qa-browser`) starten
Der autonome `qa-browser`-Agent kombiniert Live-Browser-Inspektion mit direktem Code-Zugriff im Workspace (**Closed-Loop: Testen → Fixen → Verifizieren**):

1. Öffne **Browser & QA-Agent (`/browser`) → Tab „Autonomer Browser-Test-Agent (qa-browser)“**.
2. Trage die **Ziel-URL** deiner laufenden Web-App ein (z. B. `http://127.0.0.1:4200` oder `http://127.0.0.1:5173`).
3. Bei Multi-Repo-Projekten kannst du optional den **Ziel-Layer** eingrenzen (z. B. `frontend`), damit der Agent gezielt im Frontend-Repository arbeitet.
4. Wähle einen **Schnell-Fokus-Chip** oder beschreibe konkrete Flows/Bugs im Feld **Test-Fokus & Auftrag**. *(Wenn du aus einem fehlgeschlagenen E2E-Test hierher wechselst, werden fehlgeschlagene Schritte, Console-, Netzwerkfehler und HTTP-Response-Bodies automatisch vorausgefüllt.)*
5. Wähle Provider & Modell — bei **Antigravity** nutzt Zenit Ops standardmäßig **`gemini-4-neon` (`high`)** für hohe Analyse- und Debugging-Qualität.
6. Optional bleibt **„Vorab Smoke-Test ausführen“** (`runSmokeFirst: true`) aktiv: Zenit Ops fährt zuerst den `smoke`-Check gegen deine URL und übergibt das Ergebnis direkt als Kontext an `qa-browser`.
7. Klicke auf Start — Zenit Ops startet den Agenten (`POST /api/workspaces/{id}/browser/qa-agent`, Modus `verifier`, Agent `qa-browser`) und öffnet den Live-Stream in **Mission Control (`/mission-control`)**.

Der Agent arbeitet dann eigenständig die 5 QA-Phasen durch:
1. Initialer Audit (Seite laden, DOM-Snapshot, Konsolen- & Netzwerkfehler inkl. Response-Bodies prüfen)
2. Interaktive User-Flows (Navigation, Buttons, Formulare, Tastatur-, Hover- & Select-Zustandsübergänge)
3. Responsive- & Layout-Prüfung (Desktop `1440×900` & Mobile `390×844` auf Overflow und Lesbarkeit)
4. Ursachenanalyse & minimalinvasiver Fix direkt im Quellcode des Workspaces
5. Live-Re-Verifikation im Browser, bis alle Checks grün sind

---

## 5. Kurzes Troubleshooting

| Problem | Lösung |
| --- | --- |
| *„no Chrome/Chromium/Edge browser binary found“* | Installiere Chrome/Chromium/Edge oder setze `ZENIT_BROWSER_BIN=/pfad/zu/chromium` vor dem Start von `zenit-ops`. |
| MCP-Client findet `zenit-ops` nicht | Führe `zenit-ops mcp-config /pfad/zum/projekt` aus — das Snippet trägt automatisch den absoluten Pfad der laufenden `zenit-ops`-Binary ein. |
| `zenit_browser_test` meldet Fehler wegen `preset` + `steps` | Gib bei `zenit_browser_test` **entweder** `preset` (`smoke` / `responsive` / `ui`) **oder** benutzerdefinierte `steps` an, nicht beides gleichzeitig. |
| Keine Verbindung zur lokalen Web-App | Stelle sicher, dass der Dev-Server auf `127.0.0.1` / `localhost` läuft und die URL mit `http://` oder `https://` beginnt. |
| Wo liegen Agent-Artefakte & wie funktioniert die Migration? | Alle Artefakte liegen herstellerunabhängig unter `.agent/`, `.agentignore` und `.zenit-graph/`. Ältere `.agents/`-Ordner werden beim Start oder per `zenit-ops migrate-agent` nicht-destruktiv migriert; `.env` und `.git/` bleiben geschützt. |
