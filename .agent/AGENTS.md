# AGENTS.md — Zenit Ops Self-Development & Architecture Harness

Dieses Dokument definiert Architektur, Grenzen und den geschlossenen Self-Improvement-Vertrag für KI-Agenten und Entwickler, die **Zenit Ops (`zenit-ops`) direkt innerhalb von Zenit Ops** weiterentwickeln.

---

## 1. Architektur-Überblick (Go 1.24 + Angular 22 + `zenit-ui`)

Zenit Ops wird als **Single-Binary** kompiliert (`cmd/zenit-ops`), die das Angular-Production-Build via `//go:embed` aus `internal/webui/dist` ausliefert.

| Bereich | Pfad | Verantwortung |
| --- | --- | --- |
| Entrypoint & CLI-Dispatch | `cmd/zenit-ops/main.go`, `internal/cli/` | Server-/Daemon-Start, CLI-Subcommands, Exit-Codes |
| HTTP/WS/SSE API & Auth | `internal/server/`, `internal/bus/` | REST-Handler, Loopback/LAN-Auth, CORS/CSRF, WebSocket & SSE-Replay |
| AI-Provider & Runner | `internal/providers/`, `internal/runner/`, `internal/pipeline/`, `internal/repochats/` | CLI-Adapter (`agy`, `claude`, `codex`, `gemini`), Worktree-Lanes, Subagent-Swarm, Pipelines, Repo-Chats |
| Code-Intelligenz & Wissen | `internal/codegraph/`, `internal/codeindex/`, `internal/memory/`, `internal/handoff/`, `internal/tasks/` | Incremental Parser, Hot `GraphIndex`, API-Contracts, Lockfile-Stores |
| DevOps, Browser & Qualität | `internal/devstack/`, `internal/browser/`, `internal/quality/`, `internal/apistudio/`, `internal/gitops/`, `internal/gitforge/`, `internal/envvault/`, `internal/worktree/` | Service-Manager, CDP-Browser-QA, Quality-Gate, API-Studio, Git/Forge, EnvVault |
| Konfiguration & Harness | `internal/config/`, `internal/envarch/`, `internal/mcp/` | Atomare `config.json`, `.agent/`-Standard, Subagents, 77 MCP-Tools + Prompts |
| Embedded Frontend | `frontend/src/app/`, `internal/webui/` | Angular 22 Standalone-Komponenten mit **Signals** (`signal`, `computed`, `effect`), `@zenit-hosting/zenit-ui` Design-System |

### Wichtige Invarianten
- **Strict `zenit-ui` CSS-Regeln:** In `frontend/src/styles.css` und `frontend/src/app/` sind ausschließlich semantische `zenit-ui`-Tokens (`var(--...)`) erlaubt — **niemals** Hex-Farben, `rgb()`/`hsl()`, Gradients, `backdrop-filter`, `text-shadow`, `!important` oder `@angular/material` (siehe `.agent/rules/01-zenit-ui-tokens.md`).
- **Angular 22 Konventionen:** Standalone Components, `ChangeDetectionStrategy.OnPush`, Signals (`signal`/`computed`/`effect`) statt unnötiger RxJS-Boilerplate, typsichere API-Contracts in `frontend/src/app/core/`.
- **Go 1.24 Konventionen:** Keine Data Races (`go test -count=1 -race ./...`), atomare Datei-Writes (Temp-File + Rename), Kontext-Abbruch (`context.Context`), Schutz sensibler Pfade (`config.IsProtectedPath`), Secret-Redaction in Logs/Errors.
- **Embed-Synchronität:** Jede Frontend-Änderung muss vor dem Single-Binary-Build bzw. Self-Promote nach `internal/webui/dist/` eingebettet werden.

---

## 2. Isolierte Self-Development-Umgebung (Zero-Conflict zu `:3333`)

Wenn deine produktive Zenit-Ops-Instanz auf **`:3333`** (`~/.zenit-ops/`) läuft, entwickelst und testest du Änderungen **immer isoliert** auf **`:3334`** (Backend) und **`:4200`** (Angular Live-Reload-Proxy → `:3334`) mit getrenntem Datenverzeichnis `.zenit-dev-home/`:

| Komponente | Port / Pfad | Start via `/services` oder Terminal |
| --- | --- | --- |
| Produktiv-Instanz (unberührt) | `http://127.0.0.1:3333` (`~/.zenit-ops/`) | Laufender Haupt-Daemon |
| Dev-Backend (isoliert) | `http://127.0.0.1:3334` (`ZENIT_OPS_HOME=.zenit-dev-home`) | `.agent/services.json` (`zenit-dev-backend`) oder `./scripts/self-dev.sh` |
| Dev-Frontend (Live-Reload) | `http://127.0.0.1:4200` (Proxy → `:3334`) | `.agent/services.json` (`zenit-dev-frontend`) oder `cd frontend && npm run start:dev` |

- Beende oder überschreibe **niemals** die laufende `:3333`-Instanz manuell ohne vollständige Verifikation — nutze ausschließlich `./scripts/self-promote.sh`!

---

## 3. Verifikations- & Promote-Vertrag

Vor jedem Abschluss einer Aufgabe müssen alle Compiler-, Test- und optionalen Browser-Prüfungen grün sein:

1. **Vollständige Compiler- & CI-Verifikation (6 Gates):**
   - Im Terminal: `./scripts/self-verify.sh` (oder `make verify` bzw. `zenit-ops quality --strict`; nur CSS-Check via `make css-audit`)
   - Mit Live-Browser-E2E-Prüfung (startet temporäre Binary & prüft `/cockpit` & `/chats`): `./scripts/self-verify.sh --browser` (oder `make verify-browser`)
   - In Zenit Ops WebUI: **Quality-Gate** in `/cockpit` oder `/repos` (lädt `.agent/quality.json` im `override`-Modus) sowie **Browser-Szenarien** in `/browser` (lädt `.agent/browser-scenarios.json`).
2. **Sicheres Self-Promote auf `:3333` (mit automatischem Healthcheck & Rollback):**
   - `./scripts/self-promote.sh` (oder `make promote`)
   - Führt zuerst `self-verify.sh` aus, baut das Single-Binary inkl. eingebettetem Frontend, sichert die aktive Binary als `*.prev`, tauscht atomar aus, startet den Daemon neu, prüft `/api/health` und rollt bei Fehlschlag automatisch auf `*.prev` zurück.

---

## 4. Aktive Regeln & Spezialisten-Subagents (`.agent/`)

- **Regeln (`.agent/rules/`):**
  - `01-zenit-ui-tokens.md` — Verbindliche CSS- & `zenit-ui`-Token-Audit-Regeln (exakter CI-Regex).
  - `02-self-improvement-loop.md` — Verbindliches 5-Schritte-Closed-Loop-Protokoll für autonome Änderungen.
- **Konfigurationen (`.agent/`):**
  - `quality.json` — Alle 6 CI-/Compiler-Checks (CSS-Audit, `ngc`, Angular Build+Embed, `go vet`, `go test -race`, Single-Binary-Build).
  - `services.json` — Isolierte Dev-Services (`:3334` + `:4200`) mit `ZENIT_OPS_HOME=.zenit-dev-home`.
  - `browser-scenarios.json` — 3 fertige E2E-Browser-Szenarien (`zenit-smoke-cockpit`, `zenit-repo-chats-e2e`, `zenit-core-routes-walkthrough`).
  - `mcp.json` — Portabler MCP-Server-Eintrag (`zenit-ops mcp`, 77 Live-Tools + Prompts).
- **Spezialisten-Subagents (`.agent/agents/`):**
  - `self-improver.md` — Autonomer End-to-End Self-Improvement-Agent (Analyse → Code → Compiler/Tests → Browser-QA → Safe Promote).
  - `qa-browser-tester.md` — Live-Browser-QA & Visual/A11y-Tester für `:4200`/`:3334`.
  - `backend-engineer.md`, `frontend-engineer.md`, `code-quality.md`, `security-auditor.md`, `ui-ux-reviewer.md`, `architect.md`.
