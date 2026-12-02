# Closed-Loop DevStack, Git Worktrees, EnvVault & Live MCP Prober Guide (`v1.9.0`)

**Zenit Ops** schließt die Lücke zwischen lokaler Entwicklungsumgebung, paralleler KI-Agenten-Ausführung und MCP-Verifikation. Entwickler und KI-Agenten greifen über dieselbe Oberfläche, den generischen **`.agent/`-Standard** und über **49 native MCP-Tools** auf laufende Services, Docker-Stacks, `.env`-Dateien, isolierte Git Worktrees und Live-MCP-Health-Checks zu.

```text
  ┌─────────────────────────────────────────────────────────────────────────────┐
  │                        ZENIT OPS v1.9.0 CLOSED LOOP                         │
  │                                                                             │
  │  1. /worktrees          → Isolierte Git-Sandbox pro Feature / Agent-Lauf    │
  │  2. /services           → Auto-Discovery DevStack, Port-Radar & Docker Ops  │
  │  3. /services (EnvVault)→ .env-Abgleich, Masking, .gitignore & Secret-Radar │
  │  4. /env-setup          → .agent/ Auto-Migration, MCP Prober & 49-Tool Play │
  │  5. /mission-control    → 1-Klick KI-Debug bei Service-Fehlern & Agent-Runs │
  └─────────────────────────────────────────────────────────────────────────────┘
```

> **Sicherheits- & Geheimnisschutz (`.env`, `.git/`):** Alle Module (`devstack`, `dockerops`, `envvault`, `worktree`, `mcp-probe`) folgen dem generischen `.agent/`-Standard, schützen sensible System- und Geheimnispfade (`.env`, `.git/`) und geben echte Secrets niemals ungeschützt im Klartext aus.

---

## 1. Closed-Loop DevStack (`/services`)

Die neue Route **`/services`** bündelt die komplette lokale Laufzeitumgebung eines Workspaces — inklusive Multi-Repo-Layern — in einer zentralen Steuerzentrale (`internal/devstack`).

### Automatische Service-Erkennung (Auto-Discovery)
Zenit Ops scannt das Repository (und alle konfigurierten Layer) ohne manuelle Vorarbeit auf startbare Entwicklungsdienste (`ServiceSpec`):
- **Frontend**: Angular (`ng serve` / `npm start`), Vite, Next.js, React, Vue, Svelte (inkl. erkannter Standard-Ports wie `4200`, `3000`, `5173`).
- **Backend**: Go (`go run ./...`), Node/TypeScript (`npm run dev`), Python (`uvicorn`, `fastapi`, `flask`, `manage.py`), Rust (`cargo run`), `Makefile`-Dev-Targets.
- **Datenbanken & Worker**: Begleitdienste, Background-Worker sowie jederzeit frei anlegbare **Custom-Services** (`POST /api/workspaces/{id}/services`).

Jeder erkannte Dienst zeigt Kategorie (`frontend`, `backend`, `database`, `worker`, `custom`), Arbeitsverzeichnis, Befehl, Fundstelle (`evidence`), Port und optionale Health-URL.

### Process Manager & Port-Radar
- **Lifecycle-Steuerung**: Einzelne Dienste per Klick **Starten**, **Stoppen** oder **Neu starten** — oder den kompletten Stack mit **Alle starten** / **Alle stoppen** hoch- und herunterfahren.
- **Sauberes Prozessgruppen-Management**: Gestartete Prozesse laufen in isolierten OS-Prozessgruppen (`proc_unix.go` / `proc_windows.go`), sodass beim Stoppen auch Kindprozesse (z. B. `npm` → `ng` → `esbuild`) rückstandsfrei beendet werden.
- **Health-Check & Port-Radar**: Überwacht laufende PIDs, HTTP-Health-Status inkl. Latenz (`healthLatencyMs`), belegte Ports (`portInUse`) und warnt sofort bei **Port-Konflikten** (`portConflict`), bevor ein Dienst unbemerkt fehlschlägt.

### Live Logs & 1-Klick KI-Debug
- **Strukturierte Log-Ausgabe**: Erfasst `stdout`, `stderr` und Systemmeldungen mit Zeitstempel und Log-Level (`info`, `warn`, `error`) sowie Live-Fehler- und Warnungszählern pro Service.
- **1-Klick KI-Debug**: Tritt ein Crash (`crashed`) oder Laufzeitfehler auf, übergibt **„Mit KI debuggen“** (`POST /api/workspaces/{id}/services/{serviceId}/ai-debug`) den Service-Kontext, Exit-Code und die relevanten Fehlerlogs direkt an einen Coding-Agenten in `/mission-control` — inklusive direktem Rückweg zur Live-Prüfung.

---

## 2. Docker & Compose Quick-Ops

Direkt in `/services` (gestützt durch `internal/dockerops`) stehen kompakte Schnellaktionen für lokale Container und Compose-Stacks bereit:

- **Daemon- & Compose-Check**: Erkennt automatisch, ob der Docker-Daemon erreichbar ist, ob **Docker Compose v2** (`docker compose`) verfügbar ist sowie Client-/Server-Version und laufende Container.
- **Container-Steuerung**: Zeigt laufende und gestoppte Container inklusive Image, Status, Ports und Compose-Projekt mit 1-Klick **Start**, **Stop**, **Restart** und **Live-Logs** (`tail`).
- **Compose-Stack-Discovery**: Findet `docker-compose.yml`, `docker-compose.yaml`, `compose.yml` und `compose.yaml` im Workspace und allen Layern und bietet direkte Quick-Ops für **`up`**, **`down`**, **`restart`** und **`ps`**.

---

## 3. `.env` & Secret Hygiene (EnvVault & `zenit-ops env-check`)

Fehlende Umgebungsvariablen, aus Versehen committete `.env`-Dateien und geleakte API-Keys gehören zu den häufigsten Stolperfallen bei KI-gestützter Entwicklung. **`internal/envvault`** sorgt für Transparenz bei strikter Geheimhaltung:

### Kernfunktionen
- **Striktes Secret-Masking**: Sensible Schlüssel (z. B. `*_SECRET`, `*_KEY`, `*_TOKEN`, `*_PASSWORD`, `DATABASE_URL`) werden automatisch erkannt (`isSecret`) und ausschließlich maskiert (`maskedValue`, z. B. `sk-••••9f2a`) dargestellt.
- **Soll-/Ist-Abgleich gegen Vorlagen**: Vergleicht `.env.example`, `.env.template` und `.env.sample` mit den lokalen `.env`- / `.env.local`-Dateien und klassifiziert jede Variable als `present`, `missing`, `empty`, `process_only` oder `extra`.
- **`.gitignore`-Guard**: Prüft automatisch, ob alle realen `.env`-Dateien durch `.gitignore` abgedeckt (`gitIgnoreSafe`) und nicht im Git-Index getrackt (`isTracked`) sind.
- **Secret Leak Radar**: Scannt Projektdateien gezielt auf versehentlich hinterlegte Tokens, Private Keys und Zugangsdaten und listet Treffer (`secretFindings`) mit Datei, Zeilennummer, Regelname und Schweregrad (`high` / `medium`).
- **1-Klick Sync & Health-Score**: Berechnet einen **Env-Health-Score (0–100 %)**, legt fehlende Schlüssel aus `.env.example` nicht-destruktiv in `.env` an (`syncEnvVault`, inkl. optionalem `.gitignore`-Eintrag) und erlaubt das sichere Setzen einzelner Werte.

### Terminal-Check (`zenit-ops env-check`)
```bash
# Env-Hygiene, fehlende Keys, .gitignore-Status und Secret Leak Radar prüfen
zenit-ops env-check /pfad/zum/repo

# Im aktuellen Verzeichnis ausführen
zenit-ops env-check
```

---

## 4. Parallele Git Worktree Sandboxes (`/worktrees` & `zenit-ops worktree`)

Wenn mehrere KI-Agenten gleichzeitig an Features, Bugfixes oder Refactorings arbeiten, führt ein gemeinsames Arbeitsverzeichnis schnell zu Merge-Konflikten oder einem verschmutzten `main`-Branch. **`/worktrees`** (`internal/worktree`) macht native Git Worktrees zu erstklassigen Agenten-Sandboxes.

### Workflow in `/worktrees`
1. **Multi-Repo-Layer wählen**: Bei Multi-Repo-Solutions wählst du oben gezielt das Ziel-Repository (Workspace-Root oder einzelnen Layer).
2. **Neues Worktree anlegen**:
   - **Name / Slug** (z. B. `feature-auth`)
   - **Branch** (optional, Standard `agent/<name>`)
   - **Base-Ref** (Standard `HEAD`)
   - Optionaler Toggle **„Bestehenden Branch auschecken“** für bereits existierende Branches.
3. **Status-Übersicht pro Worktree**: Jede Karte zeigt Branch, Kurz-SHA, vollständigen Pfad (mit Kopier-Button), letzte Commit-Nachricht sowie Badges für `Main`, `Managed`, `Detached`, `Gesperrt`, `Prunable`, `Dirty`/`Untracked` und `Ahead`/`Behind`.
4. **Aktionen direkt am Worktree**:
   - **Diff ansehen**: Lädt geänderte Dateien, `git diff --stat` und den vollständigen monospaced Diff (inkl. Kopierfunktion).
   - **Agent starten**: Öffnet ein Inline-Formular (Prompt + optional Provider/Modell) und startet einen isolierten Agenten-Job direkt in diesem Worktree — mit direktem Link zu `/mission-control`.
   - **In Main mergen**: Führt fertige Feature-/Agent-Branches kontrolliert in den Haupt-Branch zusammen (nur für Nicht-Main-Branches verfügbar) und zeigt das Merge-Ergebnis inkl. Commit-SHA.
   - **Entfernen & Prune**: Entfernt abgeschlossene Worktrees (Main-Worktree ist geschützt; optionales `Force`-Flag für Worktrees mit ungespeicherten Änderungen) und bereinigt verwaiste Referenzen per **Prune**.

### Terminal-Steuerung (`zenit-ops worktree`)
```bash
# Alle Worktrees im Repository auflisten
zenit-ops worktree list /pfad/zum/repo

# Neues isoliertes Worktree mit Branch agent/feature-auth anlegen
zenit-ops worktree create feature-auth --repo /pfad/zum/repo

# Verwaiste Worktree-Metadaten bereinigen
zenit-ops worktree prune /pfad/zum/repo

# Worktree entfernen
zenit-ops worktree remove /pfad/zum/worktree --repo /pfad/zum/repo
```

---

## 5. Live MCP Server Health Prober, Tool-Playground & DevStack-/Worktree-MCP-Tools (49 Tools gesamt)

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
Direkt unter dem Health Prober bietet `/env-setup` einen interaktiven **MCP Tool-Playground** für alle **49 nativen Zenit Ops MCP-Tools (`v1.9.0`)**:
- Dropdown mit allen 49 Tools (inkl. Kategorie & Beschreibung),
- JSON-Argument-Editor mit sinnvollen, tool-spezifischen Standardwerten (z. B. `{"query": "server"}` für `zenit_graph_query`, `{"dryRun": true, "includeClaude": true}` für `zenit_migrate_agent` oder `{}` für Status-Tools),
- Live-Ausführung gegen den aktiven Workspace (`POST /api/workspaces/{id}/mcp/call`),
- Formatierte JSON-Ausgabe inkl. Status-Badge, Ausführungsdauer (`durationMs`) und 1-Klick-Kopierfunktion.

### DevStack-, Worktree-, EnvVault- & Core-MCP-Tools (`zenit-ops mcp` — 49 Live-Tools gesamt)

| Kategorie | Tool-Namen | Beschreibung |
| --- | --- | --- |
| **DevStack (2)** | `zenit_service_list`, `zenit_service_logs` | Listet erkannte/benutzerdefinierte Services inkl. PID/Port/Health und ruft strukturierte `stdout`/`stderr`-Logs ab |
| **Worktrees (2)** | `zenit_worktree_list`, `zenit_worktree_create` | Listet Git Worktrees inkl. Branch/Dirty/Ahead-Status und legt isolierte Agent-Worktrees an |
| **EnvVault (1)** | `zenit_env_check` | Prüft `.env`-Vollständigkeit, `.gitignore`-Sicherheit, Health-Score und Secret Leak Radar (strikt maskiert) |
| **Env-Architekt & `.agent/`-Migration (3)** | `zenit_env_analyze`, `zenit_env_status`, **`zenit_migrate_agent`** | Deep Stack Fingerprinting, `.agent/`-Readiness-Status sowie nicht-destruktive Auto-Migration nach `.agent/` (`v1.9.0`) |
| **Code Knowledge Graph (25)** | `zenit_graph_query`, `zenit_graph_path`, `zenit_graph_explain`, `zenit_graph_report`, `zenit_graph_impact`, `zenit_graph_diff_impact`, `zenit_graph_context_pack`, `zenit_graph_analytics`, `zenit_graph_symbol`, `zenit_graph_hotspots`, `zenit_graph_subgraph`, `zenit_graph_arch_check`, `zenit_graph_communities`, `zenit_graph_history`, `zenit_graph_export`, `zenit_graph_gql`, `zenit_graph_contracts`, `zenit_graph_plan`, `zenit_graph_alerts`, `zenit_graph_callchain`, `zenit_graph_similar`, `zenit_graph_git_diff`, `zenit_graph_refactor_preview`, `zenit_graph_benchmark`, `zenit_graph_brief` | Vollständige lokale Graph-Intelligenz, Guardrails (`.agent/arch-rules.json`), GQL-Lite, Contract-Drift, Planer, Clone-Radar & Agent Brief |
| **Browser-QA & Audits (9)** | `zenit_browser_navigate`, `zenit_browser_dom`, `zenit_browser_click`, `zenit_browser_type`, `zenit_browser_eval`, `zenit_browser_screenshot`, `zenit_browser_console`, `zenit_browser_test`, `zenit_browser_audit` | Headless-CDP-Steuerung, E2E-Tests und A11y-/Perf-Audits |
| **API Studio (2)** | `zenit_api_routes`, `zenit_api_request` | Statische Route-Discovery und Live-HTTP-Runner mit Assertions |
| **Memory, Handoff & Tasks (5)** | `zenit_memory_search`, `zenit_memory_save`, `zenit_handoff_latest`, `zenit_tasks_list`, `zenit_task_update` | Langzeit-Speicher (`.agent/memory.md`), Session-Handoffs (`.agent/HANDOFF.md`) und Kanban-Task-Board |

---

## Weiterführende Dokumentation

- **[KI-Umgebungs-Architekt, `.agent/`-Standard & Auto-Migration Guide (`v1.9.0`)](AI_ENVIRONMENT_ARCHITECT.md)** — Generischer `.agent/`-Standard, Auto-Migration (`migrate-agent`), Deep Stack Fingerprinting, 12-Server-MCP-Katalog, 7-Client-Merger & autonomer `env-architect`.
- **[Code Knowledge Graph Engine v5+ Architektur-Guide (`v1.9.0`)](CODE_GRAPH_ENGINE.md)** — Vollständige Referenz aller 25 Graph-Tools, 49 MCP-Tools & 14 Graph-CLIs.
- **[Antigravity, MCP-Server & Browser-QA Guide](ANTIGRAVITY_MCP_BROWSER.md)** — Gemini 4 Neon + Hydrogen Smart Routing, Multi-Repo-Pipelines und Headless-CDP-Browser-QA.
