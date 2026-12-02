# Multi-Repo Quickstart-Guide: Backend, Frontend, `zenitdaemon` & `zenit-ui` (`v1.9.0`)

Diese Schritt-für-Schritt-Anleitung zeigt dir mit echten Screenshots aus **Zenit Ops `v1.9.0`**, wie du ein zusammenhängendes 4-Repository-Projekt (**Backend**, **Frontend**, **`zenitdaemon`** und **`zenit-ui`**) nach dem generischen **`.agent/`-Standard** einrichtest, Altlasten (`.agents/` / `.claude/`) automatisch migrierst und deinen ersten Auftrag startest.

---

## Überblick: Wie deine 4 Repos zusammenspielen

```mermaid
flowchart LR
    BE["zenit-backend (Backend / API)"] -->|API-Diff: parallel| FE["zenit-frontend (Web-App)"]
    BE -->|API-Diff: parallel| DM["zenitdaemon (Node-Agent)"]
    FE -.->|Freigabe-Workflow| UI["zenit-ui (UI-Library)"]
```

- **Isolierte `git worktrees`:** Jeder Agent arbeitet in einem eigenen Worktree unter `~/.zenit-ops/worktrees/` — dein lokaler Editor bleibt jederzeit sauber.
- **Smart-Trigger:** Ändert das Backend nur interne Logik ohne API-Änderung, werden Frontend und `zenitdaemon` automatisch übersprungen (spart Tokens).
- **Freigabe-Gate für `zenit-ui`:** Nur das Frontend darf neue Shared-Komponenten anfordern; der `zenit-ui`-Agent startet erst nach deiner 1-Klick-Freigabe.
- **Herstellerneutraler `.agent/`-Standard:** Alle Regeln, Subagents, MCP-Server, Memory- und Handoff-Dateien liegen einheitlich unter **`.agent/`** und **`.agentignore`**. Sensible Dateien (`.env`, `.git/`, `.access_token`, private Keys) sind über `IsProtectedPath` geschützt.

---

## Schritt 0: Zenit Ops `v1.9.0` aktualisieren & starten

```bash
# Bestehende Installation aktualisieren
zenit-ops update

# Oder neu installieren (Linux / macOS)
curl -fsSL https://raw.githubusercontent.com/Zenit-Hosting-de/zenit-ops/main/install.sh | bash

# Zenit Ops starten (migriert registrierte Workspaces automatisch auf .agent/)
zenit-ops --port 3333
```

> Prüfe beim ersten Start unter **`/providers`**, ob deine gewünschten AI-CLI-Provider (z. B. Antigravity, Codex, Claude Code, Gemini CLI) erkannt wurden, und lege deinen Standard-Provider fest.

---

## Schritt 1: Alle 4 Repos als Multi-Repo-Projekt anlegen (`/setup`)

Öffne **`/setup`** (*Projekt & Session starten*) und wähle den Modus **Multi-Repo Projekt (Backend + Frontend + Daemon/Worker + UI-Lib)**.

1. Wähle deine 4 lokalen Git-Repositories über die automatische Erkennung oder den **Ordner-Browser** aus (`+ Hinzufügen`).
2. Weise jedem Repository seine exakte Rolle (und optional einen eigenen AI-Provider) zu:

| Repository | Rolle im Wizard | Aufgabe in der Orchestrierung |
| :--- | :--- | :--- |
| `zenit-backend` | **`Backend (API / Control Plane)`** | Führt API-, Datenmodell- und Business-Logik-Änderungen aus; triggert Downstream-Repos |
| `zenit-frontend` | **`Frontend (Web-App)`** | Reagiert **parallel** auf Backend-API-Diffs; darf `zenit-ui`-Komponenten anfordern |
| `zenitdaemon` | **`Daemon (Node-Agent)`** | Reagiert **parallel** auf Backend-API-/Protokoll-Änderungen |
| `zenit-ui` | **`UI-Library (zenit-ui, Freigabe)`** | Isolierte Shared-Library — wird nur nach expliziter Freigabe bearbeitet |

![Schritt 1: Multi-Repo Auswahl im Setup-Wizard](./images/quickstart/01-setup-wizard-repos.png)

3. Klicke auf **Weiter zu Schritt 2: Abhängigkeiten prüfen**.

---

## Schritt 2: Abhängigkeits-Graph, `.agent/`-Harness & Worktrees bestätigen

In **Schritt 2** verdrahtet Zenit Ops automatisch den vollständigen Abhängigkeits-Graphen für alle 4 Repositories:

- **`zenit-backend`** → *Triggert parallel bei API-Änderung:* `zenit-frontend`, `zenitdaemon`
- **`zenit-frontend`** → *Darf anfordern:* `zenit-ui`, `zenit-backend`
- **`zenit-ui`** → *Freigabe nötig* (isolierte Shared-Ebene)
- **`zenitdaemon`** → *Darf anfordern:* `zenit-backend`

![Schritt 2: Automatisch verdrahteter Abhängigkeits-Graph und Schutz-Check](./images/quickstart/02-setup-wizard-architecture.png)

Lasse alle 4 empfohlenen Checkboxen aktiviert:
- **1-Klick Harness in allen beteiligten Repos anlegen** (`AGENTS.md`, `HANDOFF.md`, `CONTRACTS.md`, `.agent/`)
- **Code Knowledge Graph & optimales AI-Repo-Setup direkt mit einrichten** (`.zenit-graph/`, `.agentignore`, `.agent/memory.md`)
- **Isolierte `git worktrees` + echte Parallelität pro Repo**
- **Smart-Trigger** (Downstream nur bei echten API-/Contract-Änderungen)

Klicke anschließend auf **Projekt anlegen & einrichten**.

---

## Schritt 3: `.agent/`-Migration, Stack-Erkennung & MCP-Server (`/env-setup`)

Öffne **`/env-setup`** (*KI-Umgebung & MCPs*):

1. **Automatische Migration auf `.agent/`:** Falls ein Repo noch ein älteres `.agents/`-Verzeichnis, `.agentsignore` oder `.claude/`/`CLAUDE.md` enthält, zeigt das obere Panel automatisch **`Migration verfügbar`** an.
   - Klicke auf **Dry-Run prüfen**, um alle geplanten Verschiebungen und Imports vorab zu prüfen (ohne Dateien zu ändern).
   - Klicke auf **Jetzt auf `.agent/` migrieren**, um alle 4 Ebenen sauber und nicht-destruktiv auf **`.agent/`** umzustellen.
2. **Stack-Erkennung & 49 MCP-Tools:** Zenit Ops erkennt den Multi-Repo-Stack (z. B. `Angular 21 + Go Backend (Multi-Repo)` inkl. `@zenit-hosting/zenit-ui`) und schreibt passende Regeln, Subagents sowie `.agent/mcp.json` (inkl. `zenit-ops` mit **49 Live-Tools**).
3. Klicke auf **Sofort einrichten** (deterministisch, ohne Token-Verbrauch) oder **KI-Architekt starten (Autonom)** für maßgeschneiderte Detail-Regeln.

![Schritt 3: Generischer .agent/-Standard, Dry-Run-Migration und Stack-Erkennung](./images/quickstart/03-env-setup-agent-migration.png)

Alternativ direkt über die CLI für alle 4 Repos:
```bash
zenit-ops migrate-agent /pfad/zu/zenit-backend
zenit-ops migrate-agent /pfad/zu/zenit-frontend
zenit-ops migrate-agent /pfad/zu/zenitdaemon
zenit-ops migrate-agent /pfad/zu/zenit-ui

# MCP-Server & 49 Tools live testen
zenit-ops mcp-probe /pfad/zu/zenit-backend
```

---

## Schritt 4: Code Knowledge Graph & Cross-Repo-Contracts prüfen (`/graph`)

Öffne **`/graph`** (*Graph, Setup & Handoff*):

- Der **Live-Watcher** überwacht automatisch alle 4 Repos im Hintergrund, baut inkrementell im Millisekunden-Bereich neu und erzeugt automatisch das kompakte Onboarding-Briefing `.zenit-graph/agent-brief.md`.
- Klicke auf **Federated Multi-Repo (4)**, um die kombinierte Architektur über Backend, Frontend, `zenitdaemon` und `zenit-ui` hinweg zu analysieren.
- Im Tab **GQL, Contracts & Planer** kannst du vor dem ersten Auftrag sofort prüfen, ob alle Frontend-API-Aufrufe zu deinen Backend-Routen passen (**API-Contract-Drift-Radar**).

![Schritt 4: Code Knowledge Graph Hub mit Live-Watcher und Federated Multi-Repo](./images/quickstart/04-code-graph-hub.png)

---

## Schritt 5: Den initialen Auftrag vergeben

Für den Start haben sich **zwei aufeinanderfolgende Aufträge** bewährt:

### 5A. Initialer Onboarding-Auftrag (Bestandsaufnahme ohne Code-Edits) — `/mission-control`

Öffne **`/mission-control`**, wähle als Ziel **Gesamt-Projekt (`Zenit-Hosting`)** und starte als erste Runde eine saubere Bestandsaufnahme, damit `CONTRACTS.md`, `HANDOFF.md` und `.agent/memory.md` mit echtem Projekt-Wissen gefüllt werden:

```text
Führe eine vollständige Erstaufnahme dieses Multi-Repo-Projekts (zenit-backend, zenit-frontend, zenitdaemon, zenit-ui) durch:
1. Nutze zuerst die MCP-Tools `zenit_graph_brief`, `zenit_graph_contracts` und `zenit_graph_health`.
2. Dokumentiere die aktuellen API-Verträge zwischen Backend, Frontend und zenitdaemon sowie die wichtigsten zenit-ui-Komponenten-Grenzen in CONTRACTS.md.
3. Prüfe den Build- und Test-Status je Repo und liste offene Architektur-Risiken, fehlende Tests oder API-Contract-Abweichungen priorisiert auf.
4. Nimm noch KEINE produktiven Code-Änderungen vor — schreibe die Ergebnisse strukturiert in HANDOFF.md und melde eine kompakte Übersicht zurück.
```

![Schritt 5A: Initialer Onboarding-Auftrag im Mission Control](./images/quickstart/05-mission-control-initial-order.png)

Klicke auf **Runde starten** — der Master-Orchestrator arbeitet den Auftrag ab und dokumentiert alles sauber in `CONTRACTS.md` und `HANDOFF.md`.

---

### 5B. Erster End-to-End-Feature-Auftrag über alle 4 Repos — `/pipelines`

Sobald deine Verträge stehen, startest du echte Multi-Repo-Features unter **`/pipelines`** (*Pipelines & Ebenen*):

1. Wähle als **Start-Ebene** `zenit-backend (backend)`.
2. Achte darauf, dass **Isolierte `git worktrees` (Editor bleibt sauber)** aktiviert ist.
3. Trage dein Feature-Ticket ein — Beispiel:

```text
Implementiere GET /api/nodes/{id}/metrics inkl. Unit-Tests im Backend, Host-Metrik-Übermittlung im zenitdaemon und Node-Dashboard-Anzeige im Frontend mit @zenit-hosting/zenit-ui.
Falls eine neue generische Komponente benötigt wird, fordere sie über den zenit-ui-Freigabe-Workflow an statt Inline-Workarounds zu bauen.
Nutze vor den Edits `zenit_graph_plan` und `zenit_graph_context_pack` und verifiziere alle Builds & Tests.
```

4. Klicke auf **Pipeline starten**:
   - **`zenit-backend`** implementiert den Endpunkt + Unit-Tests im eigenen Worktree.
   - Nach erfolgreichem Backend-Abschluss starten **`zenit-frontend`** und **`zenitdaemon` automatisch parallel** mit dem kompakten API-Diff.
   - Fordert das Frontend eine Erweiterung in **`zenit-ui`** an, pausiert der Schritt sauber bis zu deiner **1-Klick-Freigabe**.

![Schritt 5B: Multi-Layer-Pipeline über Backend, Frontend, zenitdaemon und zenit-ui](./images/quickstart/06-pipelines-multi-layer.png)

---

## Schritt 6: Review, Browser-QA & Verknüpfte Pull Requests

Nach Abschluss der Pipeline:
1. Öffne unter **`/pipelines` → Cross-Repo Review & PRs** das gesammelte Diff-Review über alle 4 Worktrees.
2. Optional: Prüfe das laufende Frontend unter **`/browser`** (inkl. A11y-/Perf-Audit & QA-Agent) und deine neuen Backend-Routen unter **`/api-studio`**.
3. Klicke auf **Verknüpfte PRs erstellen** (erzeugt koordinierte Pull Requests über alle geänderten Repos) und anschließend auf **Worktrees aufräumen**.

---

## CLI-Spickzettel für den Alltag

```bash
# 1. Bestehende Repos automatisch auf .agent/ migrieren (Dry-Run zuerst möglich)
zenit-ops migrate-agent /pfad/zum/repo --dry-run
zenit-ops migrate-agent /pfad/zum/repo

# 2. Stack + MCP + .agent/ komplett per CLI einrichten
zenit-ops init-ai /pfad/zum/repo

# 3. MCP-Server & 49 Tools prüfen
zenit-ops mcp-probe /pfad/zum/repo

# 4. Graph-Checks vor & nach größeren Features
zenit-ops graph-brief /pfad/zum/repo         # Kompaktes Briefing (~600 Tokens)
zenit-ops graph-contracts /pfad/zum/repo     # Frontend <-> Backend API-Abgleich
zenit-ops graph-guard /pfad/zum/repo --strict # Architektur-Guardrails für CI
zenit-ops graph-diff /pfad/zum/repo --base main # Struktureller Architektur-Diff
zenit-ops graph-bench /pfad/zum/repo         # Live Performance-Scorecard
```
