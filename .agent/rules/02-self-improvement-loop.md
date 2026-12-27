# Regel 02 — Closed-Loop Self-Improvement-Protokoll (5 Schritte)

Jede Weiterentwicklung von **Zenit Ops** — ob im In-App **`/self-dev` Studio**, durch den autonomen Subagenten (`self-improver`), via `zenit-ops self-improve`, in einer Pipeline oder im Repo-Chat — folgt strikt diesem geschlossenen 5-Schritte-Protokoll. Keine Abkürzungen, kein ungeprüfter Promote auf `:3333`.

---

## Schritt 1: Analyse via CodeGraph, Contracts & Self-Status (Zero-Guessing)
- Verschaffe dir zuerst gezielten Überblick ohne überflüssige Vollscans:
  - Prüfe bei Bedarf den aktuellen Umgebungs-, Toolchain- und Harness-Status via `zenit_self_status` (MCP), `zenit-ops self-status` (CLI) oder im **`/self-dev` Studio**.
  - Nutze `zenit_graph_brief`, `zenit_graph_context_pack`, `zenit_graph_impact` und `zenit_graph_api_connections` (oder `zenit_graph_contracts`), um betroffene Go-Pakete, Angular-Komponenten, API-Contracts und Tests präzise einzugrenzen.
  - Lies relevante Einträge im Langzeit-Speicher (`zenit_memory_search`) und das letzte Handoff (`zenit_handoff_latest`).
  - Prüfe bestehende Konventionen im Zielpaket vor der ersten Code-Änderung.

## Schritt 2: Minimal-invasive Implementierung (Backend & Frontend sauber getrennt)
- **Go-Backend (`internal/`, `cmd/`):**
  - Keine Data Races, saubere Mutex-/Lockfile-Nutzung, atomare Datei-Writes, strikte Pfad-/Input-Validierung (`config.IsProtectedPath`), keine Secret-Leaks.
  - Ergänze deterministische Unit- und Race-Tests (`*_test.go`) direkt im geänderten Paket.
- **Angular-Frontend (`frontend/src/app/`):**
  - Standalone Components mit `ChangeDetectionStrategy.OnPush` und Signals.
  - Strikte Einhaltung von `.agent/rules/01-zenit-ui-tokens.md` (nur `zenit-ui`-Komponenten & semantische Tokens).
  - Vollständige Loading-, Empty-, Error- und Success-Zustände sowie Tastatur-Bedienbarkeit.

## Schritt 3: Compiler-, Lint- & `-race`-Test-Gate (6 `self-verify`-Gates / 7 `quality.json`-Checks, plattformübergreifend)
- Führe **alle Gates** vollständig aus — plattformübergreifend (Linux, macOS, Windows, ohne Bash) über **`zenit-ops self-verify`**, **`zenit_self_verify`** (MCP) oder im **`/self-dev` Studio** (alternativ `.agent/quality.json` bzw. `./scripts/self-verify.sh` / `make verify`):
  1. **CSS & `zenit-ui` Token Audit** (exakter CI-Regex inkl. `::ng-deep` & Pseudo-Tokens, 0 Treffer — auch einzeln via `zenit-ops self-verify --css-only`)
  2. **Angular Typecheck (`ngc`)**: `cd frontend && npx ngc -p tsconfig.app.json --noEmit`
  3. **Angular Unit Tests (Vitest)**: `cd frontend && npm test` (`.agent/quality.json` & `./scripts/self-verify.sh`)
  4. **Angular Production Build & Embed**: `npm run build` + Sync nach `internal/webui/dist/`
  5. **Go Vet**: `go vet ./...`
  6. **Go Tests (`-race`)**: `go test -count=1 -race ./...`
  7. **Single-Binary Compiler Check**: `go build -trimpath -ldflags="-s -w" ... && version && doctor --json`
- Bei Fehlern: Root-Cause beheben (niemals Tests deaktivieren oder Checks umgehen) und erneut verifizieren, bis alle Gates grün sind.

## Schritt 4: Live-Browser-QA auf isoliertem Dev-Stack (`:4200` → `:3334`)
- Teste UI- und API-Änderungen **niemals blind** — verifiziere gegen den isolierten Dev-Stack (`ZENIT_OPS_HOME=.zenit-dev-home`, Backend `:3334`, Frontend `:4200`):
  - Starte die Services über das **`/self-dev` Studio**, `/services` (`.agent/services.json`: `zenit-dev-backend` + `zenit-dev-frontend`) oder `./scripts/self-dev.sh` (`make dev`).
  - Führe die 4 Repo-Szenarien aus `.agent/browser-scenarios.json` (`zenit-smoke-cockpit`, `zenit-repo-chats-e2e`, `zenit-core-routes-walkthrough`, `zenit-self-dev-studio`), **`zenit-ops self-verify --browser`**, **`zenit_self_verify`** (mit Browser-QA), `./scripts/self-verify.sh --browser` (`make verify-browser`) oder `zenit_browser_test` / `zenit_browser_audit` aus.
  - Akzeptanzkriterium: **0 Console-Errors**, **0 HTTP-4xx/5xx-Netzwerkfehler**, erwartete DOM-Selektoren sichtbar, kein horizontaler Overflow.

## Schritt 5: Sicheres Self-Promote auf `:3333` (mit Healthcheck & Auto-Rollback)
- Erst wenn Schritt 3 **und** (bei UI/API-Änderungen) Schritt 4 vollständig bestanden sind:
  - Nutze für die Aktivierung das **`/self-dev` Studio**, **`zenit-ops self-promote`** (plattformübergreifend; Rollback via `zenit-ops self-promote --rollback`), **`zenit_self_promote`** (MCP) oder `./scripts/self-promote.sh` (`make promote`) — oder überlasse den Promote-Schritt explizit dem Nutzer, wenn du in einem isolierten Worktree arbeitest.
  - Der Promote-Flow baut das verifizierte Single-Binary inkl. Embedded UI, prüft Pre-Swap-Health, sichert die vorherige Binary als `*.prev`, ersetzt sie atomar, startet die Produktiv-Instanz neu und prüft `/api/health`. Schlägt der Healthcheck fehl, wird automatisch `*.prev` wiederhergestellt.
  - Dokumentiere wichtige Architektur-Erkenntnisse optional über `zenit_memory_save` und fasse geänderte Dateien sowie alle Verifikationsergebnisse kompakt zusammen.
