# KI-Umgebungs-Architekt & Smart MCP-Provisioner Guide (`v1.1.0`)

Der **KI-Umgebungs-Architekt (`/env-setup` & `zenit-ops init-ai`)** verwandelt jedes beliebige Repository — ob Single-Repo oder Multi-Repo-Solution — in wenigen Sekunden in eine maßgeschneiderte, produktionsreife AI-Entwicklungsumgebung.

Statt MCP-Server, Stack-Regeln, Subagent-Rollen, Code-Graph und Langzeit-Speicher manuell zusammenzustückeln, kombiniert Zenit Ops `v1.1.0` einen **2-stufigen Workflow**:

1. **Stufe 1 — Deterministisches Auto-Setup (sofort, 0 LLM-Calls, reproduzierbar):** Tiefes Stack-Fingerprinting, kuratierte MCP-Server-Auswahl aus 12 geprüften Servern (+ eigene Custom-MCPs), sicheres Multi-Client-Merging für bis zu 7 AI-Clients ohne Überschreiben, Stack-Regeln, Subagents, Code Knowledge Graph und initiale Langzeit-Speicher-ADRs.
2. **Stufe 2 — Autonomer `env-architect`-Agent (`gemini-4-neon`, optionales KI-Deep-Tuning):** Prüft das reale Repository inklusive Code-Graph und verfeinert `AGENTS.md`, `CONTRACTS.md`, Stack-Regeln, Subagent-Prompts, Architektur-ADRs und Multi-Repo-Layer gezielt auf dein konkretes Projektziel.

> **Strikte Schutzgarantie:** Zu keinem Zeitpunkt — weder in Stufe 1, noch beim Multi-Client-Merging, noch durch den autonomen `env-architect`-Agenten — werden `.claude/`-Verzeichnisse oder `CLAUDE.md`-Dateien verändert oder überschrieben (`config.IsProtectedClaudePath`).

---

## Überblick: Der 2-stufige `/env-setup`-Workflow

```text
  [Projekt / Multi-Repo Workspace + optionaler projectHint & Stack-Overrides]
                                      │
                                      ▼
  ┌───────────────────────────────────────────────────────────────────────────┐
  │ STUFE 1: Deterministisches Auto-Setup (0 LLM-Calls, Dry-Run-fähig)        │
  │ 1. Deep Stack Fingerprinting (Sprachen, Frameworks, DBs, DevOps, Testing) │
  │ 2. Automatische MCP-Empfehlung (12 kuratierte Server + eigene Custom-MCPs)│
  │ 3. Vorschau (PlannedFiles) & nicht-destruktives Multi-Client-Merging      │
  │ 4. Stack-Regeln, Subagents, AGENTS.md, Code-Graph & Memory-ADRs erzeugen  │
  └───────────────────────────────────┬───────────────────────────────────────┘
                                      │ optional: „Mit KI-Architekt verfeinern“
                                      ▼
  ┌───────────────────────────────────────────────────────────────────────────┐
  │ STUFE 2: Autonomer `env-architect`-Agent (Standard: gemini-4-neon / high) │
  │ • Liest reales Repo, Code-Graph, git-Historie & Stufe-1-Artefakte         │
  │ • Schärft Architektur-Kontext, Regeln, Subagent-Rollen & Contracts        │
  │ • Ergänzt projektspezifische ADRs & Gotchas im Langzeit-Speicher          │
  │ • Nutzt die 19 nativen MCP-Tools inkl. zenit_env_analyze & env_status     │
  └───────────────────────────────────────────────────────────────────────────┘
```

In der WebUI erreichst du den Assistenten jederzeit über die Navigation unter **KI-Umgebungs-Architekt (`/env-setup`)** oder per Command-Palette (`Ctrl+K`). Im Terminal steht derselbe Motor über `zenit-ops init-ai` bereit.

---

## 1. Deep Stack Fingerprinting

Bevor auch nur eine Konfigurationsdatei geschrieben wird, erstellt `internal/envarch` einen detaillierten **Stack-Fingerprint** (`ProjectProfile`) für den gesamten Workspace — bei Multi-Repo-Solutions zusätzlich einzeln pro Repository/Layer (`LayerProfile`).

### Automatisch erkannte Technologien & Stack-Presets

| Kategorie | Erkannte Technologien / Presets | Typische Erkennungsmerkmale (`evidence`) |
| --- | --- | --- |
| **Frontend & UI** | **Angular**, **Angular + `@zenit-hosting/zenit-ui` (`zenit-ui`)**, **React**, **Next.js**, **Vue**, **Svelte** | `angular.json`, `package.json`-Dependencies (`@angular/core`, `@zenit-hosting/zenit-ui`, `react`, `next`, `vue`, `svelte`), Vite-/TS-Konfigurationen |
| **Backend & Systems** | **Go**, **Node.js / TypeScript**, **Python** (FastAPI, Django, Flask), **Rust** | `go.mod`, `tsconfig.json` / `package.json`, `pyproject.toml` / `requirements.txt`, `Cargo.toml` |
| **Datenbanken & Cache** | **PostgreSQL (`postgres`)**, **SQLite (`sqlite`)**, **MongoDB (`mongo`)**, **Redis (`redis`)** | Treiber in `go.mod`/`package.json`/`pyproject.toml`, `docker-compose.yml`, Prisma-/Migrations-Dateien, `.env.example` |
| **DevOps & Git** | **Docker / Docker Compose**, **Kubernetes**, **GitHub** | `Dockerfile`, `docker-compose*.yml`, K8s-Manifeste/Helm/Kustomize, `.github/` & GitHub-Remote |
| **Testing & Browser-QA** | **Playwright**, Jest/Vitest, Go Test, Pytest | `playwright.config.*`, `@playwright/test`, Test-Skripte & Testdateien |

### Konfidenz, Build-/Dev-Metadaten & eigene Projekt-Hinweise

Jede erkannte Technologie wird als `DetectedTech` mit exakter Version, Fundstelle (`evidence`) und Konfidenzstufe (`high`, `medium` oder `user_override`) ausgewiesen. Zusätzlich ermittelt Zenit Ops pro Layer automatisch:
- `packageManager` (`npm`, `pnpm`, `yarn`, `go`, `cargo`, `uv`/`pip`),
- `devServerUrl` (z. B. `http://localhost:4200` für Angular, `http://localhost:3000` für Next.js/Node, `http://127.0.0.1:3333` für Go),
- `buildCommand` und `testCommand` (direkt nutzbar für Quality-Gates und Pipeline-Post-Hooks).

**Eigene Projekt-Hinweise & Stack-Overrides:**
Manche Architekturentscheidungen stehen noch nicht im Code (z. B. bei einem frischen Greenfield-Projekt). Über folgende Felder im Analyse-Schritt (`AnalyzeRequest`) kannst du den Fingerprint gezielt steuern:
- **`projectHint`** (Freitext): z. B. *„Angular 22 Frontend mit zenit-ui und Go REST-API auf PostgreSQL mit Playwright E2E-Tests“* — wird beim Fingerprinting, in `AGENTS.md`, in den Regeln und vom autonomen `env-architect`-Agenten berücksichtigt.
- **`selectedStacks`** (Explizite Stack-Preset-IDs): z. B. `["angular-zenit", "go", "postgres", "playwright"]` (verfügbare Haupt-Presets: `angular`, `angular-zenit`, `react`, `nextjs`, `vue`, `svelte`, `go`, `node-ts`, `python`, `rust` sowie DB-/DevOps-/Testing-IDs) — überschreibt oder ergänzt die Auto-Erkennung mit Konfidenz `user_override`.
- **`devServerUrl`**: Eigene lokale Dev-URL für Browser-QA und Playwright-Konfiguration.

---

## 2. Automatische MCP-Server-Auswahl (12 kuratierte Server + Custom-MCPs)

Auf Basis des `ProjectProfile` wählt Zenit Ops aus einem **kuratierten Katalog von 12 MCP-Servern** automatisch die exakt passenden Server aus und begründet jede Empfehlung (`reason`). Du kannst jeden Server in `/env-setup` einzeln an- oder abwählen und vor dem Schreiben über die **Live-Vorschau** prüfen.

### Vollständige Tabelle der 12 kuratierten MCP-Server

| MCP-Server-ID | Name & Paket / Befehl | Kategorie | Automatische Trigger | Hinweise & optionale Env-Variablen |
| --- | --- | --- | --- | --- |
| **`zenit-ops`** | **Zenit Ops Core (19 Live-Tools)**<br>`zenit-ops mcp --workspace <pfad>` | `core` | **Immer aktiv** (`selectedByDefault`) | Native Go-Single-Binary (0 externe Laufzeiten): 4 Code-Graph-, 2 Memory-, 1 Handoff-, 2 Task-Board-, 8 Browser-QA- & **2 EnvArch-Tools** (`zenit_env_analyze`, `zenit_env_status`). |
| **`angular-cli`** | **Angular CLI MCP (`@angular/cli mcp`)**<br>`npx -y @angular/cli mcp` | `frontend` | `angular`, `angular-zenit` | Offizieller Angular-MCP-Server für Best Practices, Workspace-Kontext, Standalone/Signals-Dokumentation & Projekt-Inspektion. Benötigt Node.js (`requiresNode`). |
| **`context7`** | **Context7 Docs**<br>`npx -y @upstash/context7-mcp` | `docs` | `angular`, `react`, `nextjs`, `vue`, `svelte`, `go`, `node-ts`, `python`, `rust`, `typescript` | Liefert versionsgenaue, aktuelle Library- und Framework-Dokumentation direkt in den Agenten-Kontext (verhindert veraltete API-Halluzinationen). |
| **`playwright`** | **Playwright Browser**<br>`npx -y @playwright/mcp@latest` | `browser` | `playwright`, `frontend`, `angular`, `react`, `nextjs`, `vue`, `svelte` | Ergänzt den eingebauten Zenit-CDP-Browser um vollständige Playwright-E2E-Automation und Accessibility-Tree-Inspektion. |
| **`github`** | **GitHub**<br>`npx -y @modelcontextprotocol/server-github` | `git` | `github` (`hasGitHub`) | Zugriff auf Issues, Pull Requests, Reviews & Repository-Suche. Benötigt `GITHUB_PERSONAL_ACCESS_TOKEN`. |
| **`postgres`** | **PostgreSQL**<br>`npx -y @modelcontextprotocol/server-postgres ${DATABASE_URL}` | `database` | `postgres`, `postgresql`, `prisma`, `drizzle`, `typeorm` | Read-only Schema-Inspektion und SQL-Abfragen für Backend-Agenten. Benötigt `DATABASE_URL`. |
| **`sqlite`** | **SQLite**<br>`npx -y @modelcontextprotocol/server-sqlite --db-path ./data.db` | `database` | `sqlite` | Lokale Datenbank-Inspektion und Query-Prüfung für `.db`/`.sqlite`-Dateien. |
| **`docker`** | **Docker**<br>`npx -y @docker/mcp-server` | `devops` | `docker`, `docker-compose` (`hasDocker`) | Inspektion laufender Container, Logs, Images und Compose-Stacks. |
| **`kubernetes`** | **Kubernetes**<br>`npx -y mcp-server-kubernetes` | `devops` | `kubernetes`, `k8s`, `helm` (`hasKubernetes`) | Cluster-, Pod-, Deployment- und Log-Zugriff auf Basis der lokalen `~/.kube/config`. |
| **`sequential-thinking`** | **Sequential Thinking**<br>`npx -y @modelcontextprotocol/server-sequential-thinking` | `reasoning` | `multi-repo`, `fullstack`, `architecture` | Strukturiertes mehrstufiges Architektur- & Debugging-Reasoning. |
| **`fetch`** | **Web & API Fetch**<br>`npx -y @modelcontextprotocol/server-fetch` | `docs` | `api`, `backend`, `docs` | Ruft OpenAPI-Specs, API-Endpunkte und Web-Dokumentation strukturiert ab. |
| **`filesystem`** | **Filesystem**<br>`npx -y @modelcontextprotocol/server-filesystem <pfad>` | `core` | Optional für Clients ohne eigene Datei-Tools | Sandbox-Dateisystem-Zugriff strikt begrenzt auf den jeweiligen Workspace-Pfad. |

> **Lokale Verfügbarkeitsprüfung:** Zenit Ops prüft für Node-basierte Server (`requiresNode`), ob `node`/`npx` bzw. lokale Binaries vorhanden sind (`installedLocally`) und markiert fehlende Umgebungsvariablen (`requiredEnv`, z. B. `GITHUB_PERSONAL_ACCESS_TOKEN` oder `DATABASE_URL`) deutlich als Platzhalter — echte Secrets werden niemals erraten oder ins Git geschrieben.

### Eigene Custom-MCP-Server (`customMcps`)

Neben den 12 kuratierten Servern kannst du in `/env-setup` (oder per API über `ApplyRequest.customMcps`) beliebig viele eigene MCP-Server ergänzen — sowohl über **`stdio`** (`command`, `args`, `env`) als auch über **`http`** (`url`):

```json
{
  "id": "internal-openapi",
  "name": "Internal OpenAPI MCP",
  "category": "custom",
  "transport": "stdio",
  "command": "npx",
  "args": ["-y", "@mein-team/openapi-mcp", "--spec", "./openapi.yaml"],
  "env": {
    "API_BASE_URL": "http://localhost:8080"
  }
}
```

Custom-MCPs durchlaufen exakt denselben sicheren Multi-Client-Merger und erscheinen identisch in der Live-Vorschau.

---

## 3. Sicheres Multi-Client-Merging ohne Überschreiben

Moderne Teams arbeiten parallel mit verschiedenen AI-Clients — etwa **Google Antigravity**, **Cursor**, **VS Code**, **Gemini CLI**, **OpenAI Codex CLI** und projektlokalen `.agents/`- oder `.mcp.json`-Konfigurationen. Zenit Ops kann bis zu **7 Client-Ziele** gleichzeitig versorgen.

### Alle 7 unterstützten Client-Ziele (`MCPClientTarget`)

| Client-ID | Bezeichnung | Scope | Konfigurationspfad | Format | Standard (`safeDefault`) |
| --- | --- | --- | --- | --- | --- |
| **`agents`** | Zenit Agents (Projekt) | `workspace` | `.agents/mcp.json` | JSON | **Ja** (standardmäßig aktiv) |
| **`cursor`** | Cursor IDE (Projekt) | `workspace` | `.cursor/mcp.json` | JSON | **Ja** (projektlokal, sicherer Standard) |
| **`vscode`** | Visual Studio Code (Projekt) | `workspace` | `.vscode/mcp.json` | JSON | Optional auswählbar |
| **`project_mcp`** | Projekt-Root `.mcp.json` | `workspace` | `.mcp.json` | JSON | Optional auswählbar |
| **`antigravity`** | Google Antigravity (Benutzer) | `user` | `~/.gemini/antigravity/mcp_config.json` | JSON | Optional auswählbar |
| **`gemini_cli`** | Gemini CLI (Benutzer) | `user` | `~/.gemini/settings.json` | JSON | Optional auswählbar |
| **`codex`** | OpenAI Codex CLI (Benutzer) | `user` | `~/.codex/config.toml` | TOML | Optional auswählbar |

### Warum beim Mergen nichts verloren geht

1. **Kein blindes Überschreiben:** Existiert eine Konfigurationsdatei bereits (`exists: true`), parst Zenit Ops den bestehenden Inhalt und führt einen gezielten Key-Level-Merge durch:
   - In **JSON-Dateien** (`.agents/mcp.json`, `.cursor/mcp.json`, `.mcp.json`, `~/.gemini/antigravity/mcp_config.json`, `~/.gemini/settings.json`) bleiben alle anderen Top-Level-Einstellungen (z. B. Themes, Modell-Defaults oder Auth-Einstellungen in `settings.json`) sowie alle anderen, bereits konfigurierten MCP-Server unangetastet. In `.vscode/mcp.json` wird das VS-Code-Format (`servers`) korrekt beibehalten.
   - In **TOML-Dateien** (`~/.codex/config.toml`) werden ausschließlich die Tabellen `[mcp_servers.<id>]` der ausgewählten Server aktualisiert oder ergänzt; alle übrigen Codex-Einstellungen und eigenen MCP-Blöcke bleiben erhalten.
2. **Transparenz durch `PlannedFile`-Vorschau & `--dry-run`:** Vor jeder Änderung listet Zenit Ops jede betroffene Datei mit exakter Aktion auf:
   - `create` — neue Datei wird angelegt,
   - `merge` — bestehende Datei wird nicht-destruktiv zusammengeführt,
   - `update` — Zenit-eigenes Artefakt wird aktualisiert,
   - `skip` — bestehende Datei bleibt unverändert (z. B. benutzerdefinierte Dateien oder geschützte Pfade).
3. **Sichere Voreinstellung:** Standardmäßig sind ausschließlich die projektlokalen, gefahrlosen Zielpfade `.agents/mcp.json` (`agents`) und `.cursor/mcp.json` (`cursor`) vorselektiert (`safeDefault: true`). Globale User-Konfigurationen (`antigravity`, `gemini_cli`, `codex`) sowie `.vscode/mcp.json` und `.mcp.json` werden erst nach expliziter Auswahl in UI oder CLI beschrieben.

### Strikter `.claude/`- und `CLAUDE.md`-Schutz

Zenit Ops respektiert bestehende Claude-Code-Konfigurationen ausnahmslos:
- Jede geplante Schreiboperation wird gegen `config.IsProtectedClaudePath` geprüft.
- Weder `.claude/` noch `CLAUDE.md` (in keinem Verzeichnis oder Sub-Layer) werden erstellt, gemergt, geändert oder gelöscht.
- In `/env-setup` bestätigt `claudeProtectedMsg` diesen Schutz jederzeit sichtbar, und geschützte Pfade werden im Plan als `protected: true` / `skip` markiert.

---

## 4. Maßgeschneiderter Kontext & Autonomer `env-architect`-Agent

MCP-Server allein machen noch keine starke AI-Umgebung — entscheidend ist das Zusammenspiel aus **präzisem Projektkontext**, **klaren Leitplanken**, **spezialisierten Subagents**, **Architektur-Graph** und **Langzeit-Speicher**.

### Was Stufe 1 deterministisch im Projekt anlegt

| Baustein | Zielpfad(e) | Zweck & Nutzen |
| --- | --- | --- |
| **Stack-Regeln** | `.agents/rules/*.md` | Kompakte, verbindliche Leitplanken passend zum erkannten Stack (z. B. Angular Standalone/Signals + `@zenit-hosting/zenit-ui` Konventionen, Go Idioms & Error-Handling, SQL/Migrations-Sicherheit, Test-Pflichten) plus optionales Policy-Preset (`applyPolicyPreset`). |
| **Spezialisierte Subagents** | `.agents/agents/*.md` | Rollenspezifische Agenten-Profile, passend zu den erkannten Layern:<br>• **`angular-engineer`** — Angular-22-/TypeScript- & `zenit-ui`-Komponenten, Signals, Routing & Styling<br>• **`backend-engineer`** — API-Design, Geschäftslogik, Datenbank-Zugriffe, Tests & Contracts<br>• **`qa-browser-tester`** — E2E-Browser-Checks über CDP/Playwright, Konsolen-/Netzwerkfehler-Prüfung & Re-Verifikation<br>• **`code-reviewer`** — Diff-Prüfung, Sicherheits-/Secret-Checks, Architektur- & Contract-Konformität |
| **Kontext & Ignore-Dateien** | `AGENTS.md`, `CONTRACTS.md`, `.gitignore`, `.geminiignore`, `.agentignore` | Kompakte Einstiegs-Landkarte für alle Agenten (Stack-Übersicht, Build-/Test-Befehle, Dev-URL, MCP-Hinweise) sowie Ignore-Listen, damit `node_modules`, Build-Artefakte und `.zenit-graph/`-Caches das Kontextfenster nicht verschwenden. |
| **Code Knowledge Graph** | `.zenit-graph/graph.json`, `.zenit-graph/GRAPH_REPORT.md` (+ optional `.git/hooks/post-commit`) | Lokaler, kostenloser Architektur-Scan (~0,2 s, 0 LLM-Calls) über `buildCodeGraph: true`. Identifiziert God Nodes, Subsysteme und Abhängigkeiten; mit `installGitHook: true` aktualisiert sich der Graph nach jedem Commit automatisch. |
| **Langzeit-Speicher-ADRs** | `~/.zenit-ops/memory/<workspace-id>.json` & `.agents/memory.md` | Mit `seedMemory: true` legt Zenit Ops initiale Architektur-Entscheidungen (ADRs), Stack-Konventionen und Dev-/Build-Hinweise im persistenten Langzeit-Speicher ab — sofort abrufbar über `zenit_memory_search`. |

Nach Abschluss von Stufe 1 berechnet Zenit Ops automatisch den neuen **AI-Readiness-Score (`0–100 %`, Note `A–F`)** sowie die Anzahl der erzeugten Graph-Knoten, Kanten und Memory-Einträge.

### Stufe 2: Der autonome `env-architect`-Agent (`gemini-4-neon`)

Sobald die deterministische Grundlage steht (oder direkt als kombinierter 1-Klick-Lauf über **„Stufe 1 + Autonomer KI-Architekt starten“** in `/env-setup`), übernimmt der autonome **`env-architect`-Agent**:

1. **Standard-Konfiguration:** Läuft standardmäßig über **Google Antigravity (`agy`)** auf **`gemini-4-neon`** (`effort: "high"`) — lässt sich aber in `/env-setup` oder im `AISetupRequest` auf jeden anderen konfigurierten Provider/Modell umschalten.
2. **Echte Codebase-Analyse:** Der Agent liest den erzeugten Code Knowledge Graph (`zenit_graph_report`, `zenit_graph_query`), prüft die vorhandenen Dateien, Build-Skripte, API-Routen und die Git-Struktur und wertet das frei formulierte Projektziel (`goal`) aus.
3. **Gezielte Verfeinerung statt Boilerplate:**
   - Präzisiert `AGENTS.md` und `CONTRACTS.md` mit den realen Modul-Grenzen, Endpunkten und Konventionen des Projekts.
   - Schärft die Stack-Regeln in `.agents/rules/` und die Rollen-Prompts der Subagents (`angular-engineer`, `backend-engineer`, `qa-browser-tester`, `code-reviewer`) anhand echter Dateipfade und Test-Kommandos.
   - Speichert entdeckte Architektur-Muster und Fallstricke als strukturierte ADRs/Gotchas via `zenit_memory_save`.
   - Schlägt bei Multi-Repo-Projekten passende Pipeline-Layer (`recommendedLayers`) vor.
4. **Volle Kontrolle:** Der Lauf erscheint als normaler, jederzeit über den Kill-Switch stoppbarer Job in **Mission Control (`/mission-control`)** inkl. Live-Event-Stream, Token-Attribution und striktem `.claude/`-Schutz.

---

## 5. Terminal-CLI (`zenit-ops init-ai`)

Der deterministische KI-Umgebungs-Architekt lässt sich vollständig ohne Browser direkt im Terminal, in Onboarding-Skripten oder beim Anlegen neuer Repositories ausführen.

### Syntax & Flags

```bash
zenit-ops init-ai [pfad] [--stack angular,go] [--clients agents,cursor,antigravity] [--dry-run]
```

| Argument / Flag | Beschreibung | Beispiel |
| --- | --- | --- |
| `[pfad]` | Ziel-Repository oder Workspace-Verzeichnis (Standard: aktuelles Verzeichnis `.`). | `zenit-ops init-ai ./mein-projekt` |
| `--stack <liste>` | Kommagetrennte Stack-Presets als explizite Ergänzung/Override zur Auto-Erkennung. | `--stack angular-zenit,go,postgres` |
| `--clients <liste>` | Kommagetrennte MCP-Client-Ziele für den nicht-destruktiven Merge (`agents`, `cursor`, `vscode`, `project_mcp`, `antigravity`, `gemini_cli`, `codex`). | `--clients agents,cursor,antigravity` |
| `--dry-run` | Führt Analyse und Planung vollständig aus, zeigt alle geplanten Dateien (`create`/`merge`/`update`/`skip`) und MCP-Server an, **schreibt aber nichts auf die Festplatte**. | `--dry-run` |

### Praxis-Beispiele

```bash
# 1. Sicherer Trockenlauf (Dry-Run) im aktuellen Repository
zenit-ops init-ai . --dry-run

# 2. Angular + Go Fullstack-Projekt für Agents, Cursor und Antigravity einrichten
zenit-ops init-ai /pfad/zum/projekt \
  --stack angular,go \
  --clients agents,cursor,antigravity

# 3. Bestehendes Multi-Client-Setup für VS Code, Gemini CLI und Codex CLI ergänzen
zenit-ops init-ai /pfad/zum/projekt \
  --clients agents,vscode,gemini_cli,codex

# 4. Anschließend System & MCP-Anbindung prüfen
zenit-ops doctor
```

---

## 6. REST-API & Neue MCP-Tools (`19 Live-Tools`)

### REST-API-Endpunkte (`internal/envarch`)

Alle Endpunkte sind über den normalen Zenit-Ops-HTTP-Server erreichbar (lokal unter `http://127.0.0.1:3333` ohne Token; im LAN per `Authorization: Bearer <token>`):

| Methode & Pfad | Funktion |
| --- | --- |
| `GET /api/envarch/catalog` | Liefert alle kuratierten Stack-Presets (`stacks`) und alle 12 MCP-Server-Definitionen (`mcpServers`). |
| `POST /api/workspaces/{id}/envarch/analyze` | Führt das Deep Stack Fingerprinting aus und liefert `ProjectProfile`, `recommendedMcps`, `availableClients`, `plannedFiles`, `recommendedRules`, `recommendedAgents`, `recommendedLayers` und `claudeProtectedMsg`. |
| `POST /api/workspaces/{id}/envarch/mcp-preview` | Berechnet eine Live-Vorschau (`files`, `mcps`) der gemergten MCP-Konfigurationsdateien für die aktuell gewählten Server, Custom-MCPs und Ziel-Clients — ohne zu schreiben. |
| `POST /api/workspaces/{id}/envarch/apply` | Führt Stufe 1 deterministisch aus (unterstützt `dryRun: true`, `buildCodeGraph`, `installGitHook`, `seedMemory`, `applyPolicyPreset`, `customMcps`) und liefert `ApplyResult` inkl. Readiness-Score. |
| `POST /api/workspaces/{id}/envarch/ai-setup` | Führt Stufe 1 aus und startet anschließend Stufe 2: den autonomen `env-architect`-Agenten (Standard: `gemini-4-neon`, `high`) als verfolgbaren Workspace-Job. |

### Neue MCP-Tools im nativen 19-Tool MCP-Server (`zenit-ops mcp`)

Mit `v1.1.0` wächst der native MCP-Server von 17 auf **19 Live-Tools**. Externe AI-Clients (Antigravity, Claude Code, Cursor, Gemini CLI, Codex) können die Umgebung damit auch direkt selbst inspizieren:

| Tool-Name | Kategorie | Funktion |
| --- | --- | --- |
| **`zenit_env_analyze`** | KI-Umgebungs-Architekt | Analysiert den aktuellen Workspace (Deep Stack Fingerprinting, erkannte Frameworks/DBs/DevOps, empfohlene MCP-Server, Stack-Regeln & Subagents) als strukturierten Bericht — rein lesend, ohne Dateien zu verändern. |
| **`zenit_env_status`** | KI-Umgebungs-Architekt | Prüft den aktuellen Einrichtungsstand des Workspaces: vorhandene Client-MCP-Konfigurationen, `.agents/`-Artefakte, Code-Graph-Status, AI-Readiness-Score und `.claude/`-Schutzstatus. |

Die vollständige Referenz der übrigen 17 MCP-Tools (Code-Graph, Langzeit-Speicher, Handoff, Task-Board & 8 Live-Browser-QA-Tools) findest du im [Antigravity, MCP-Server & Browser-QA Guide](ANTIGRAVITY_MCP_BROWSER.md).

---

## Weiterführende Links

- **[README (Gesamtübersicht & CLI-Referenz)](../README.md)**
- **[Antigravity, MCP-Server & Browser-QA Guide](ANTIGRAVITY_MCP_BROWSER.md)** — Gemini 4 Neon + Hydrogen Smart Routing, 4-/5-Agenten-Pipelines, 19-Tool MCP-Anbindung & autonomer `qa-browser`-Agent.
