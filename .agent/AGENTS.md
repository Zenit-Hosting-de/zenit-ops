# AGENTS.md — Zenit Ops Self-Development & Architecture Harness

Dieses Dokument definiert Architektur, Grenzen und den geschlossenen Self-Improvement-Vertrag für KI-Agenten und Entwickler, die **Zenit Ops (`zenit-ops`) direkt innerhalb von Zenit Ops** weiterentwickeln.

---

## 1. Architektur-Überblick (Go 1.24 + Angular 22 + `zenit-ui`)

Zenit Ops wird als **Single-Binary** kompiliert (`cmd/zenit-ops`), die das Angular-Production-Build via `//go:embed` aus `internal/webui/dist` ausliefert.

| Bereich | Pfad | Verantwortung |
| --- | --- | --- |
| Entrypoint & CLI-Dispatch | `cmd/zenit-ops/main.go`, `internal/cli/` | Server-/Daemon-Start, CLI-Subcommands, Exit-Codes |
| HTTP/WS/SSE API & Auth | `internal/server/`, `internal/bus/`, `internal/webhooks/` | REST-Handler, Loopback/LAN-Auth, Stream-Tickets, Security-Headers, Gzip, CORS/CSRF, Webhooks, WebSocket & SSE-Replay |
| Sicherheits-Core | `internal/fsutil/`, `internal/netguard/`, `internal/secretvault/` | Atomare Datei-Writes (`0600`) & `ShellQuote`, SSRF-/DNS-Rebinding-/Redirect-Schutz (`URLPolicy`), AES-256-GCM `enc:v1:`-Vault |
| AI-Provider & Runner | `internal/providers/`, `internal/runner/`, `internal/pipeline/`, `internal/repochats/` | CLI-Adapter (`agy`, `claude`, `codex`, `gemini`), Worktree-Lanes, Subagent-Swarm, Pipelines, Repo-Chats |
| Code-Intelligenz & Wissen | `internal/codegraph/`, `internal/codeindex/`, `internal/memory/`, `internal/handoff/`, `internal/tasks/` | Incremental Parser, Hot `GraphIndex`, API-Contracts, Lockfile-Stores |
| DevOps, Browser & Qualität | `internal/devstack/`, `internal/browser/`, `internal/quality/`, `internal/apistudio/`, `internal/gitops/`, `internal/gitforge/`, `internal/envvault/`, `internal/worktree/`, `internal/environments/`, `internal/k8s/` | Service-Manager, CDP-Browser-QA, Quality-Gate, API-Studio, Git/Forge, EnvVault, gehärtete Environments/DB & K8s-over-SSH |
| Self-Development Studio | `internal/selfdev/`, `frontend/src/app/features/self-dev/` | In-App `/self-dev` Studio, Pure-Go 6-Gate-Verifier, Auto-Improve-Loop, atomarer Self-Promote & Rollback |
| Konfiguration & Harness | `internal/config/`, `internal/envarch/`, `internal/mcp/` | Atomare `config.json`, `.agent/`-Standard, Subagents, **96 MCP-Tools** (`zenit_self_status`, `zenit_self_verify`, `zenit_self_promote`, …) + Prompts |
| Embedded Frontend | `frontend/src/app/`, `internal/webui/` | Angular 22 Standalone-Komponenten mit **Signals** (`signal`, `computed`, `effect`), `@zenit-hosting/zenit-ui` Design-System, Vitest (`npm test`) |

### Wichtige Invarianten
- **Strict `zenit-ui` CSS-Regeln:** In `frontend/src/styles.css` und `frontend/src/app/` sind ausschließlich semantische `zenit-ui`-Tokens (`var(--...)`) erlaubt — **niemals** Hex-Farben, `rgb()`/`hsl()`, Gradients, `backdrop-filter`, `text-shadow`, `!important` oder `@angular/material` (siehe `.agent/rules/01-zenit-ui-tokens.md`).
- **Angular 22 Konventionen:** Standalone Components, `ChangeDetectionStrategy.OnPush`, Signals (`signal`/`computed`/`effect`) statt unnötiger RxJS-Boilerplate, typsichere API-Contracts in `frontend/src/app/core/`.
- **Go 1.24 Konventionen:** Keine Data Races (`go test -count=1 -race ./...`), atomare Datei-Writes (Temp-File + Rename), Kontext-Abbruch (`context.Context`), Schutz sensibler Pfade (`config.IsProtectedPath`), Secret-Redaction in Logs/Errors.
- **Embed-Synchronität:** Jede Frontend-Änderung muss vor dem Single-Binary-Build bzw. Self-Promote nach `internal/webui/dist/` eingebettet werden.

---

## 2. Isolierte Self-Development-Umgebung (Zero-Conflict zu `:3333`)

Wenn deine produktive Zenit-Ops-Instanz auf **`:3333`** (`~/.zenit-ops/`) läuft, entwickelst und testest du Änderungen **immer isoliert** auf **`:3334`** (Backend) und **`:4200`** (Angular Live-Reload-Proxy → `:3334`) mit getrenntem Datenverzeichnis `.zenit-dev-home/`:

| Komponente | Port / Pfad | Start via `/self-dev`, `/services` oder Terminal |
| --- | --- | --- |
| Produktiv-Instanz (unberührt) | `http://127.0.0.1:3333` (`~/.zenit-ops/`) | Laufender Haupt-Daemon |
| Dev-Backend (isoliert) | `http://127.0.0.1:3334` (`ZENIT_OPS_HOME=.zenit-dev-home`) | `/self-dev` Studio, `.agent/services.json` (`zenit-dev-backend`) oder `./scripts/self-dev.sh` |
| Dev-Frontend (Live-Reload) | `http://127.0.0.1:4200` (Proxy → `:3334`) | `/self-dev` Studio, `.agent/services.json` (`zenit-dev-frontend`) oder `cd frontend && npm run start:dev` |

- Beende oder überschreibe **niemals** die laufende `:3333`-Instanz manuell ohne vollständige Verifikation — nutze ausschließlich das **`/self-dev` Self-Improvement Studio**, `zenit-ops self-promote`, `zenit_self_promote` (MCP) oder `./scripts/self-promote.sh`!

---

## 3. Verifikations- & Promote-Vertrag (WebUI, Cross-Platform CLI & MCP)

Vor jedem Abschluss einer Aufgabe müssen alle Compiler-, Test- und optionalen Browser-Prüfungen grün sein:

1. **Umgebungs- & Harness-Status prüfen:**
   - WebUI: **`/self-dev` Self-Improvement Studio** (Live-Diagnose von Repo, Toolchain, Harness, Dev-Stack, Produktiv-Daemon & `*.prev`-Backup)
   - Cross-Platform CLI (Linux, macOS, Windows — ohne Bash): `zenit-ops self-status [--strict] [--json]`
   - MCP: `zenit_self_status`
2. **Vollständige Compiler- & CI-Verifikation (6 `self-verify`-Gates / 7 `quality.json`-Checks inkl. Vitest):**
   - Cross-Platform CLI: `zenit-ops self-verify [--fast] [--css-only] [--skip-tests] [--browser] [--browser-url <url>]`
   - Autonomer KI-Loop (Implementieren → 6-Gate-Verify → Auto-Fix): `zenit-ops self-improve "<aufgabe>" [--max-iterations 3] [--fast] [--browser] [--auto-promote]` oder direkt im **`/self-dev` Studio**
   - MCP: `zenit_self_verify`
   - Shell-Fallback: `./scripts/self-verify.sh` (oder `make verify` bzw. `zenit-ops quality --strict`; mit Browser: `./scripts/self-verify.sh --browser` / `make verify-browser`; nur CSS-Check via `make css-audit`)
   - In Zenit Ops WebUI: **`/self-dev` Studio**, **Quality-Gate** in `/cockpit` oder `/repos` (lädt `.agent/quality.json` im `override`-Modus) sowie **Browser-Szenarien** in `/browser` (lädt `.agent/browser-scenarios.json`).
3. **Sicheres Self-Promote auf `:3333` (mit automatischem Healthcheck & Rollback):**
   - Cross-Platform CLI: `zenit-ops self-promote [--target <bin>] [--port 3333] [--no-restart]` (Rollback: `zenit-ops self-promote --rollback`)
   - WebUI & MCP: **`/self-dev` Studio** (1-Klick Promote & Rollback), `zenit_self_promote` (MCP) oder `./scripts/self-promote.sh` (`make promote`)
   - Führt zuerst die Verifikation aus, baut das Single-Binary inkl. eingebettetem Frontend, prüft Pre-Swap-Health, sichert die aktive Binary als `*.prev`, tauscht atomar aus, startet den Daemon neu, prüft `/api/health` und rollt bei Fehlschlag automatisch auf `*.prev` zurück.

---

## 4. Aktive Regeln & Spezialisten-Subagents (`.agent/`)

- **Regeln (`.agent/rules/`):**
  - `01-zenit-ui-tokens.md` — Verbindliche CSS- & `zenit-ui`-Token-Audit-Regeln (exakter CI-Regex).
  - `02-self-improvement-loop.md` — Verbindliches 5-Schritte-Closed-Loop-Protokoll für autonome Änderungen.
- **Konfigurationen (`.agent/`):**
  - `quality.json` — Alle 7 CI-/Compiler-Checks (CSS-Audit inkl. `::ng-deep` & Pseudo-Tokens, `ngc`, Vitest, Angular Build+Embed, `go vet`, `go test -race`, Single-Binary-Build).
  - `services.json` — Isolierte Dev-Services (`:3334` + `:4200`) mit `ZENIT_OPS_HOME=.zenit-dev-home`.
  - `browser-scenarios.json` — 4 fertige E2E-Browser-Szenarien (`zenit-smoke-cockpit`, `zenit-repo-chats-e2e`, `zenit-core-routes-walkthrough`, `zenit-self-dev-studio`).
  - `mcp.json` — Portabler MCP-Server-Eintrag (`zenit-ops mcp`, **96 Live-Tools** inkl. `zenit_self_status`, `zenit_self_verify`, `zenit_self_promote` + Prompts).
- **Frontend Unit-Tests (Vitest):** `cd frontend && npm test` (`ng test --watch=false`, **134 Spec-Dateien / 2.304 Tests**; 0 `NG0xxx`-Warnungen; das strikte CSS-Audit prüft auch `.spec.ts`).
- **Sicherheit & Härtung:** Siehe [docs/SECURITY_HARDENING.md](../docs/SECURITY_HARDENING.md) (`internal/fsutil`, `internal/netguard`, `internal/secretvault`, PostgreSQL-/K8s-Guardrails, Webhooks, Auth/Stream-Tickets, Security-Headers, Gzip & SPA-Caching).
- **Spezialisten-Subagents (`.agent/agents/`):**
  - `self-improver.md` — Autonomer End-to-End Self-Improvement-Agent (Analyse → Code → Compiler/Tests → Browser-QA → Safe Promote).
  - `qa-browser-tester.md` — Live-Browser-QA & Visual/A11y-Tester für `:4200`/`:3334`.
  - `backend-engineer.md`, `frontend-engineer.md`, `code-quality.md`, `security-auditor.md`, `ui-ux-reviewer.md`, `architect.md`.
