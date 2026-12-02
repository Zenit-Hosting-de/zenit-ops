# KI-Umgebungs-Architekt, `.agent/`-Standard & Auto-Migration Guide (`v1.9.0`)

Der **KI-Umgebungs-Architekt (`/env-setup` & `zenit-ops init-ai`)** verwandelt jedes beliebige Repository — ob Single-Repo oder Multi-Repo-Solution — in wenigen Sekunden in eine maßgeschneiderte, produktionsreife AI-Entwicklungsumgebung nach dem **herstellerunabhängigen `.agent/`- & `.agentignore`-Standard**.

Statt MCP-Server, Stack-Regeln, Subagent-Rollen, Code-Graph und Langzeit-Speicher manuell zusammenzustückeln, kombiniert Zenit Ops `v1.9.0` eine **automatische Migration bestehender Legacy-Konfigurationen** mit einem **2-stufigen Workflow**:

0. **Automatische & 1-Klick-Migration auf `.agent/` (`v1.9.0`):** Migriert bestehende `.agents/`-Ordner und `.agentsignore` (sowie optional read-only Legacy-Regeln/MCPs aus `.claude/` / `CLAUDE.md`) automatisch beim Server-Start oder gezielt per `/env-setup`, `zenit-ops migrate-agent` oder `zenit_migrate_agent` nicht-destruktiv in den kanonischen `.agent/`-Standard.
1. **Stufe 1 — Deterministisches Auto-Setup (sofort, 0 LLM-Calls, reproduzierbar):** Tiefes Stack-Fingerprinting, kuratierte MCP-Server-Auswahl aus 12 geprüften Servern (+ eigene Custom-MCPs), sicheres Multi-Client-Merging für bis zu 7 AI-Clients ohne Überschreiben, Stack-Regeln in `.agent/rules/`, Subagents in `.agent/agents/`, Code Knowledge Graph und initiale Langzeit-Speicher-ADRs.
2. **Stufe 2 — Autonomer `env-architect`-Agent (`gemini-4-neon`, optionales KI-Deep-Tuning):** Prüft das reale Repository inklusive Code-Graph und verfeinert `AGENTS.md`, `CONTRACTS.md`, Stack-Regeln, Subagent-Prompts, Architektur-ADRs und Multi-Repo-Layer gezielt auf dein konkretes Projektziel.

> **Sicherheits- & Geheimnisschutz (`.env`, `.git/`):** Zu keinem Zeitpunkt — weder bei der Auto-Migration, noch in Stufe 1, noch beim Multi-Client-Merging oder durch den autonomen `env-architect`-Agenten — werden sensible System- oder Geheimnispfade (`.env`, `.git/`) überschrieben. Bestehende Zieldateien unter `.agent/` bleiben bei Migrationen unberührt, und optionale Legacy-Dateien (`.claude/`, `CLAUDE.md`) werden ausschließlich **read-only** importiert und niemals verändert oder gelöscht.

---

## Überblick: Auto-Migration & 2-stufiger `/env-setup`-Workflow

```text
  [Projekt / Multi-Repo Workspace + optionaler projectHint & Stack-Overrides]
                                      │
                                      ▼
  ┌───────────────────────────────────────────────────────────────────────────┐
  │ AUTO-MIGRATION (Startup & 1-Klick in /env-setup · zenit-ops migrate-agent)│
  │ • .agents/ → .agent/  &  .agentsignore → .agentignore (nicht-destruktiv)  │
  │ • Optionaler Read-Only-Import von Legacy-Regeln/MCPs nach .agent/         │
  │ • Bestehende Zieldateien werden NIEMALS überschrieben                     │
  └───────────────────────────────────┬───────────────────────────────────────┘
                                      ▼
  ┌───────────────────────────────────────────────────────────────────────────┐
  │ STUFE 1: Deterministisches Auto-Setup (0 LLM-Calls, Dry-Run-fähig)        │
  │ 1. Deep Stack Fingerprinting (Sprachen, Frameworks, DBs, DevOps, Testing) │
  │ 2. Automatische MCP-Empfehlung (12 kuratierte Server + eigene Custom-MCPs)│
  │ 3. Vorschau (PlannedFiles) & nicht-destruktives Multi-Client-Merging      │
  │ 4. .agent/rules/, .agent/agents/, AGENTS.md, Code-Graph & Memory-ADRs     │
  └───────────────────────────────────┬───────────────────────────────────────┘
                                      │ optional: „Mit KI-Architekt verfeinern“
                                      ▼
  ┌───────────────────────────────────────────────────────────────────────────┐
  │ STUFE 2: Autonomer `env-architect`-Agent (Standard: gemini-4-neon / high) │
  │ • Liest reales Repo, Code-Graph, git-Historie & Stufe-1-Artefakte         │
  │ • Schärft Architektur-Kontext, Regeln, Subagent-Rollen & Contracts        │
  │ • Ergänzt projektspezifische ADRs & Gotchas im Langzeit-Speicher          │
  │ • Nutzt die 49 nativen MCP-Tools inkl. zenit_env_analyze & migrate_agent  │
  └───────────────────────────────────────────────────────────────────────────┘
```

In der WebUI erreichst du den Assistenten jederzeit über die Navigation unter **KI-Umgebungs-Architekt (`/env-setup`)** oder per Command-Palette (`Ctrl+K`). Im Terminal stehen `zenit-ops init-ai` und `zenit-ops migrate-agent` bereit.

---

## 0. Generischer `.agent/`-Standard & Automatische Migration (`v1.9.0`)

Mit `v1.9.0` vereinheitlicht Zenit Ops alle projektlokalen Agent-Artefakte auf das herstellerunabhängige **`.agent/`-** und **`.agentignore`-Layout**:

- **`.agent/rules/*.md`** — Stack-Regeln, Workspace-Policies (`10-zenit-ops-policies.md`) & importierte Projekt-Anweisungen (`05-imported-instructions.md`)
- **`.agent/agents/*.md`** — Spezialisierte Subagent-Rollen (`angular-engineer`, `backend-engineer`, `qa-browser-tester`, `code-reviewer`)
- **`.agent/mcp.json`** — Projektlokale MCP-Server-Konfiguration
- **`.agent/arch-rules.json`** — Deklarative Architektur-Guardrails der Code Graph Engine
- **`.agent/memory.md`** — Spiegel des strukturierten Langzeit-Speichers (ADRs, Konventionen, Gotchas)
- **`.agent/HANDOFF.md`** — Kompaktes Session-Handoff für den Context-Guard
- **`.agentignore`** — Ausschlussliste für AI-Kontext- & Graph-Scans

### Automatische Migration beim Start (`Store.MigrateAllWorkspaces`)
Beim Hochfahren von `zenit-ops` prüft `Store.MigrateAllWorkspaces()` (`internal/config/agent_migrate.go`) alle registrierten Workspaces und Multi-Repo-Layer per schnellem Stat-Check (`EnsureAgentDirMigrated`) und migriert gefundene Legacy-Strukturen automatisch und idempotent:
1. **`.agents/` → `.agent/`**: Verschiebt Dateien sauber ins `.agent/`-Verzeichnis, schreibt interne Pfadreferenzen (`.agents/` → `.agent/`, `.agentsignore` → `.agentignore`) in `.md`/`.json`-Dateien um und entfernt anschließend leere Legacy-Verzeichnisse. Existiert eine Zieldatei bereits mit abweichendem Inhalt, wird sie **niemals überschrieben** (`skipped`).
2. **`.agentsignore` → `.agentignore`**: Führt bestehende Ausschlussmuster nicht-destruktiv in `.agentignore` zusammen und bereinigt veraltete Standard-Einträge.
3. **Optionaler Read-Only-Import (`includeClaude: true`)**: Importiert vorhandene `CLAUDE.md` (→ `.agent/rules/05-imported-instructions.md`), `.claude/agents/*.md`, `.claude/rules/*.md` sowie fehlende `mcpServers` aus `.claude/settings.json` nach `.agent/mcp.json`, ohne `.claude/` oder `CLAUDE.md` jemals zu verändern oder zu löschen.

### 1-Klick-Migrations-UI in `/env-setup` & Terminal-CLI (`zenit-ops migrate-agent`)
Direkt im Kopfbereich von **`/env-setup`** zeigt das Panel **„Generischer `.agent/`-Standard & Auto-Migration“** den Status des Workspaces (`hasAgentDir`, `needsAgentMigration`) und bietet zwei Aktionen:
- **Dry-Run prüfen**: Zeigt vorab ohne Dateisystem-Änderung alle migrierten, zusammengeführten, importierten, bereinigten und übersprungenen Dateien an.
- **Jetzt auf `.agent/` migrieren**: Führt die Migration sofort aus, aktualisiert die Workspace-Liste und startet automatisch eine frische Analyse.

```bash
# Sicherer Trockenlauf (keine Dateien werden verändert)
zenit-ops migrate-agent /pfad/zum/repo --dry-run

# Migration auf .agent/ & .agentignore ausführen
zenit-ops migrate-agent /pfad/zum/repo

# Optional: ohne Legacy-.claude/-Import oder Legacy-Ordner behalten
zenit-ops migrate-agent /pfad/zum/repo --no-claude --keep-legacy --json
```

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
| **`zenit-ops`** | **Zenit Ops Core (49 Live-Tools)**<br>`zenit-ops mcp --workspace <pfad>` | `core` | **Immer aktiv** (`selectedByDefault`) | Native Go-Single-Binary (0 externe Laufzeiten): 25 Code-Graph-, 2 Memory-, 1 Handoff-, 2 Task-Board-, 9 Browser-QA/Audit-, 5 DevStack/Worktree/EnvVault-, 2 API-Studio- & **3 EnvArch-/Migrations-Tools** (`zenit_env_analyze`, `zenit_env_status`, `zenit_migrate_agent`). |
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

Moderne Teams arbeiten parallel mit verschiedenen AI-Clients — etwa **Google Antigravity**, **Cursor**, **VS Code**, **Gemini CLI**, **OpenAI Codex CLI** und projektlokalen `.agent/`- oder `.mcp.json`-Konfigurationen. Zenit Ops kann bis zu **7 Client-Ziele** gleichzeitig versorgen.

### Alle 7 unterstützten Client-Ziele (`MCPClientTarget`)

| Client-ID | Bezeichnung | Scope | Konfigurationspfad | Format | Standard (`safeDefault`) |
| --- | --- | --- | --- | --- | --- |
| **`agent`** *(Alias `agents`)* | Generischer `.agent/`-Standard (Projekt) | `workspace` | `.agent/mcp.json` | JSON | **Ja** (standardmäßig aktiv) |
| **`cursor`** | Cursor IDE (Projekt) | `workspace` | `.cursor/mcp.json` | JSON | **Ja** (projektlokal, sicherer Standard) |
| **`vscode`** | Visual Studio Code (Projekt) | `workspace` | `.vscode/mcp.json` | JSON | Optional auswählbar |
| **`project_mcp`** | Projekt-Root `.mcp.json` | `workspace` | `.mcp.json` | JSON | Optional auswählbar |
| **`antigravity`** | Google Antigravity (Benutzer) | `user` | `~/.gemini/antigravity/mcp_config.json` | JSON | Optional auswählbar |
| **`gemini_cli`** | Gemini CLI (Benutzer) | `user` | `~/.gemini/settings.json` | JSON | Optional auswählbar |
| **`codex`** | OpenAI Codex CLI (Benutzer) | `user` | `~/.codex/config.toml` | TOML | Optional auswählbar |

### Warum beim Mergen nichts verloren geht

1. **Kein blindes Überschreiben:** Existiert eine Konfigurationsdatei bereits (`exists: true`), parst Zenit Ops den bestehenden Inhalt und führt einen gezielten Key-Level-Merge durch:
   - In **JSON-Dateien** (`.agent/mcp.json`, `.cursor/mcp.json`, `.mcp.json`, `~/.gemini/antigravity/mcp_config.json`, `~/.gemini/settings.json`) bleiben alle anderen Top-Level-Einstellungen (z. B. Themes, Modell-Defaults oder Auth-Einstellungen in `settings.json`) sowie alle anderen, bereits konfigurierten MCP-Server unangetastet. In `.vscode/mcp.json` wird das VS-Code-Format (`servers`) korrekt beibehalten.
   - In **TOML-Dateien** (`~/.codex/config.toml`) werden ausschließlich die Tabellen `[mcp_servers.<id>]` der ausgewählten Server aktualisiert oder ergänzt; alle übrigen Codex-Einstellungen und eigenen MCP-Blöcke bleiben erhalten.
2. **Transparenz durch `PlannedFile`-Vorschau & `--dry-run`:** Vor jeder Änderung listet Zenit Ops jede betroffene Datei mit exakter Aktion auf:
   - `create` — neue Datei wird angelegt,
   - `merge` — bestehende Datei wird nicht-destruktiv zusammengeführt,
   - `update` — Zenit-eigenes Artefakt wird aktualisiert,
   - `skip` — bestehende Datei bleibt unverändert (z. B. benutzerdefinierte Dateien oder geschützte Pfade).
3. **Sichere Voreinstellung:** Standardmäßig sind ausschließlich die projektlokalen, gefahrlosen Zielpfade `.agent/mcp.json` (`agent`) und `.cursor/mcp.json` (`cursor`) vorselektiert (`safeDefault: true`). Globale User-Konfigurationen (`antigravity`, `gemini_cli`, `codex`) sowie `.vscode/mcp.json` und `.mcp.json` werden erst nach expliziter Auswahl in UI oder CLI beschrieben.

### Sicherheits- & Geheimnisschutz (`.env`, `.git/`)
- Jede geplante Schreiboperation prüft sensible System- und Geheimnispfade (`.env`, `.git/`) und verhindert versehentliches Überschreiben.
- Bestehende Benutzerdateien werden im Merge-/Migrations-Modus niemals überschrieben (`skip`), und optionale Alt-Konfigurationen (`.claude/`, `CLAUDE.md`) werden ausschließlich lesend importiert.

---

## 4. Maßgeschneiderter Kontext & Autonomer `env-architect`-Agent

MCP-Server allein machen noch keine starke AI-Umgebung — entscheidend ist das Zusammenspiel aus **präzisem Projektkontext**, **klaren Leitplanken**, **spezialisierten Subagents**, **Architektur-Graph** und **Langzeit-Speicher**.

### Was Stufe 1 deterministisch im Projekt anlegt

| Baustein | Zielpfad(e) | Zweck & Nutzen |
| --- | --- | --- |
| **Stack-Regeln** | `.agent/rules/*.md` | Kompakte, verbindliche Leitplanken passend zum erkannten Stack (z. B. Angular Standalone/Signals + `@zenit-hosting/zenit-ui` Konventionen, Go Idioms & Error-Handling, SQL/Migrations-Sicherheit, Test-Pflichten) plus optionales Policy-Preset (`applyPolicyPreset`). |
| **Spezialisierte Subagents** | `.agent/agents/*.md` | Rollenspezifische Agenten-Profile, passend zu den erkannten Layern:<br>• **`angular-engineer`** — Angular-22-/TypeScript- & `zenit-ui`-Komponenten, Signals, Routing & Styling<br>• **`backend-engineer`** — API-Design, Geschäftslogik, Datenbank-Zugriffe, Tests & Contracts<br>• **`qa-browser-tester`** — E2E-Browser-Checks über CDP/Playwright, Konsolen-/Netzwerkfehler-Prüfung & Re-Verifikation<br>• **`code-reviewer`** — Diff-Prüfung, Sicherheits-/Secret-Checks, Architektur- & Contract-Konformität |
| **Kontext & Ignore-Dateien** | `AGENTS.md`, `CONTRACTS.md`, `.gitignore`, `.geminiignore`, `.agentignore` | Kompakte Einstiegs-Landkarte für alle Agenten (Stack-Übersicht, Build-/Test-Befehle, Dev-URL, MCP-Hinweise) sowie Ignore-Listen, damit `node_modules`, Build-Artefakte und `.zenit-graph/`-Caches das Kontextfenster nicht verschwenden. |
| **Code Knowledge Graph** | `.zenit-graph/graph.json`, `.zenit-graph/GRAPH_REPORT.md` (+ optional `.git/hooks/post-commit`) | Lokaler, kostenloser Architektur-Scan (~0,2 s, 0 LLM-Calls) über `buildCodeGraph: true`. Identifiziert God Nodes, Subsysteme und Abhängigkeiten; mit `installGitHook: true` aktualisiert sich der Graph nach jedem Commit automatisch. |
| **Langzeit-Speicher-ADRs** | `~/.zenit-ops/memory/<workspace-id>.json` & `.agent/memory.md` | Mit `seedMemory: true` legt Zenit Ops initiale Architektur-Entscheidungen (ADRs), Stack-Konventionen und Dev-/Build-Hinweise im persistenten Langzeit-Speicher ab — sofort abrufbar über `zenit_memory_search`. |

Nach Abschluss von Stufe 1 berechnet Zenit Ops automatisch den neuen **AI-Readiness-Score (`0–100 %`, Note `A–F`)** sowie die Anzahl der erzeugten Graph-Knoten, Kanten und Memory-Einträge.

### Stufe 2: Der autonome `env-architect`-Agent (`gemini-4-neon`)

Sobald die deterministische Grundlage steht (oder direkt als kombinierter 1-Klick-Lauf über **„Stufe 1 + Autonomer KI-Architekt starten“** in `/env-setup`), übernimmt der autonome **`env-architect`-Agent**:

1. **Standard-Konfiguration:** Läuft standardmäßig über **Google Antigravity (`agy`)** auf **`gemini-4-neon`** (`effort: "high"`) — lässt sich aber in `/env-setup` oder im `AISetupRequest` auf jeden anderen konfigurierten Provider/Modell umschalten.
2. **Echte Codebase-Analyse:** Der Agent liest den erzeugten Code Knowledge Graph (`zenit_graph_report`, `zenit_graph_query`), prüft die vorhandenen Dateien, Build-Skripte, API-Routen und die Git-Struktur und wertet das frei formulierte Projektziel (`goal`) aus.
3. **Gezielte Verfeinerung statt Boilerplate:**
   - Präzisiert `AGENTS.md` und `CONTRACTS.md` mit den realen Modul-Grenzen, Endpunkten und Konventionen des Projekts.
   - Schärft die Stack-Regeln in `.agent/rules/` und die Rollen-Prompts der Subagents (`angular-engineer`, `backend-engineer`, `qa-browser-tester`, `code-reviewer`) anhand echter Dateipfade und Test-Kommandos.
   - Speichert entdeckte Architektur-Muster und Fallstricke als strukturierte ADRs/Gotchas via `zenit_memory_save`.
   - Schlägt bei Multi-Repo-Projekten passende Pipeline-Layer (`recommendedLayers`) vor.
4. **Volle Kontrolle:** Der Lauf erscheint als normaler, jederzeit über den Kill-Switch stoppbarer Job in **Mission Control (`/mission-control`)** inkl. Live-Event-Stream, Token-Attribution und aktivem Pfad- & Geheimnisschutz.

---

## 5. Terminal-CLI (`zenit-ops init-ai` & `zenit-ops migrate-agent`)

Der deterministische KI-Umgebungs-Architekt und die `.agent/`-Migration lassen sich vollständig ohne Browser direkt im Terminal, in Onboarding-Skripten oder beim Anlegen neuer Repositories ausführen.

### Syntax & Flags

```bash
zenit-ops init-ai [pfad] [--stack angular,go] [--clients agent,cursor,antigravity] [--dry-run]
zenit-ops migrate-agent [pfad] [--dry-run] [--no-claude] [--keep-legacy] [--json]
```

| Argument / Flag | Beschreibung | Beispiel |
| --- | --- | --- |
| `[pfad]` | Ziel-Repository oder Workspace-Verzeichnis (Standard: aktuelles Verzeichnis `.`). | `zenit-ops init-ai ./mein-projekt` |
| `--stack <liste>` | Kommagetrennte Stack-Presets als explizite Ergänzung/Override zur Auto-Erkennung. | `--stack angular-zenit,go,postgres` |
| `--clients <liste>` | Kommagetrennte MCP-Client-Ziele für den nicht-destruktiven Merge (`agent`, `cursor`, `vscode`, `project_mcp`, `antigravity`, `gemini_cli`, `codex`). | `--clients agent,cursor,antigravity` |
| `--dry-run` | Führt Analyse / Planung / Migration als Vorschau aus, **schreibt aber nichts auf die Festplatte**. | `--dry-run` |
| `--no-claude` | (`migrate-agent`) Überspringt den optionalen Read-Only-Import aus `.claude/` / `CLAUDE.md`. | `--no-claude` |
| `--keep-legacy` | (`migrate-agent`) Behält die bisherigen `.agents/`-Dateien nach dem Kopieren zusätzlich bei. | `--keep-legacy` |

### Praxis-Beispiele

```bash
# 1. Bestehendes Projekt nicht-destruktiv auf .agent/ & .agentignore migrieren
zenit-ops migrate-agent /pfad/zum/projekt --dry-run
zenit-ops migrate-agent /pfad/zum/projekt

# 2. Sicherer Trockenlauf (Dry-Run) im aktuellen Repository
zenit-ops init-ai . --dry-run

# 3. Angular + Go Fullstack-Projekt für .agent/, Cursor und Antigravity einrichten
zenit-ops init-ai /pfad/zum/projekt \
  --stack angular,go \
  --clients agent,cursor,antigravity

# 4. Bestehendes Multi-Client-Setup für VS Code, Gemini CLI und Codex CLI ergänzen
zenit-ops init-ai /pfad/zum/projekt \
  --clients agent,vscode,gemini_cli,codex

# 5. Anschließend System & MCP-Anbindung prüfen
zenit-ops doctor
```

---

## 6. REST-API & MCP-Tools (`49 Live-Tools` gesamt)

### REST-API-Endpunkte (`internal/envarch` & `internal/config`)

Alle Endpunkte sind über den normalen Zenit-Ops-HTTP-Server erreichbar (lokal unter `http://127.0.0.1:3333` ohne Token; im LAN per `Authorization: Bearer <token>`):

| Methode & Pfad | Funktion |
| --- | --- |
| `POST /api/workspaces/{id}/agent/migrate` | **(`v1.9.0`)** Führt die nicht-destruktive Migration (`.agents/` → `.agent/`, `.agentsignore` → `.agentignore`, optionaler Read-Only-Import) aus (`dryRun`, `includeClaude`, `removeEmptyLegacy`) und liefert `AgentMigrationResult`. |
| `GET /api/envarch/catalog` | Liefert alle kuratierten Stack-Presets (`stacks`) und alle 12 MCP-Server-Definitionen (`mcpServers`). |
| `POST /api/workspaces/{id}/envarch/analyze` | Führt das Deep Stack Fingerprinting aus und liefert `ProjectProfile`, `recommendedMcps`, `availableClients`, `plannedFiles`, `recommendedRules`, `recommendedAgents` und `recommendedLayers`. |
| `POST /api/workspaces/{id}/envarch/mcp-preview` | Berechnet eine Live-Vorschau (`files`, `mcps`) der gemergten MCP-Konfigurationsdateien für die aktuell gewählten Server, Custom-MCPs und Ziel-Clients — ohne zu schreiben. |
| `POST /api/workspaces/{id}/envarch/apply` | Führt Stufe 1 deterministisch aus (unterstützt `dryRun: true`, `buildCodeGraph`, `installGitHook`, `seedMemory`, `applyPolicyPreset`, `customMcps`) und liefert `ApplyResult` inkl. Readiness-Score. |
| `POST /api/workspaces/{id}/envarch/ai-setup` | Führt Stufe 1 aus und startet anschließend Stufe 2: den autonomen `env-architect`-Agenten (Standard: `gemini-4-neon`, `high`) als verfolgbaren Workspace-Job. |

### EnvArch- & Migrations-Tools im nativen 49-Tool MCP-Server (`zenit-ops mcp`)

Mit `v1.9.0` wächst der native MCP-Server auf **49 Live-Tools**. Externe AI-Clients (Antigravity, Claude Code, Cursor, Gemini CLI, Codex) können die Umgebung inspizieren und direkt auf `.agent/` migrieren:

| Tool-Name | Kategorie | Funktion |
| --- | --- | --- |
| **`zenit_env_analyze`** | KI-Umgebungs-Architekt | Analysiert den aktuellen Workspace (Deep Stack Fingerprinting, erkannte Frameworks/DBs/DevOps, empfohlene MCP-Server, Stack-Regeln & Subagents) als strukturierten Bericht — rein lesend, ohne Dateien zu verändern. |
| **`zenit_env_status`** | KI-Umgebungs-Architekt | Prüft den aktuellen Einrichtungsstand des Workspaces: vorhandene Client-MCP-Konfigurationen, `.agent/`-Artefakte, Code-Graph-Status und AI-Readiness-Score. |
| **`zenit_migrate_agent`** | **Auto-Migration (`v1.9.0`)** | Migriert Legacy-Dateien (`.agents/` → `.agent/`, `.agentsignore` → `.agentignore`, optionaler Read-Only-Import) nicht-destruktiv in den generischen `.agent/`-Standard (`dryRun`, `includeClaude`, `removeEmptyLegacy`). |

Die vollständige Übersicht aller 49 MCP-Tools findest du im [Code Knowledge Graph Engine Guide](CODE_GRAPH_ENGINE.md) und im [Antigravity, MCP-Server & Browser-QA Guide](ANTIGRAVITY_MCP_BROWSER.md).

---

## Weiterführende Links

- **[README (Gesamtübersicht & CLI-Referenz)](../README.md)**
- **[Code Knowledge Graph Engine v5+ Architektur-Guide (`v1.9.0`)](CODE_GRAPH_ENGINE.md)** — Alle 25 Code-Graph-Tools & Gesamtübersicht der 49 MCP-Tools.
- **[Antigravity, MCP-Server & Browser-QA Guide](ANTIGRAVITY_MCP_BROWSER.md)** — Gemini 4 Neon + Hydrogen Smart Routing, 4-/5-Agenten-Pipelines, 49-Tool MCP-Anbindung & autonomer `qa-browser`-Agent.
