# Regel 02 — Closed-Loop Self-Improvement-Protokoll (5 Schritte)

Jede Weiterentwicklung von **Zenit Ops** — ob durch einen autonomen Subagenten (`self-improver`), eine Pipeline oder im Repo-Chat — folgt strikt diesem geschlossenen 5-Schritte-Protokoll. Keine Abkürzungen, kein ungeprüfter Promote auf `:3333`.

---

## Schritt 1: Analyse via CodeGraph & Contracts (Zero-Guessing)
- Verschaffe dir zuerst gezielten Überblick ohne überflüssige Vollscans:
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

## Schritt 3: Compiler-, Lint- & `-race`-Test-Gate (6 Checks)
- Führe **alle 6 Gates** aus `.agent/quality.json` bzw. `./scripts/self-verify.sh` (`make verify`) vollständig aus:
  1. **CSS & `zenit-ui` Token Audit** (exakter CI-Regex, 0 Treffer)
  2. **Angular Typecheck (`ngc`)**: `cd frontend && npx ngc -p tsconfig.app.json --noEmit`
  3. **Angular Production Build & Embed**: `npm run build` + Sync nach `internal/webui/dist/`
  4. **Go Vet**: `go vet ./...`
  5. **Go Tests (`-race`)**: `go test -count=1 -race ./...`
  6. **Single-Binary Compiler Check**: `go build -trimpath -ldflags="-s -w" ... && version`
- Bei Fehlern: Root-Cause beheben (niemals Tests deaktivieren oder Checks umgehen) und erneut verifizieren, bis alle 6 Gates grün sind.

## Schritt 4: Live-Browser-QA auf isoliertem Dev-Stack (`:4200` → `:3334`)
- Teste UI- und API-Änderungen **niemals blind** — verifiziere gegen den isolierten Dev-Stack (`ZENIT_OPS_HOME=.zenit-dev-home`, Backend `:3334`, Frontend `:4200`):
  - Starte die Services über `/services` (`.agent/services.json`: `zenit-dev-backend` + `zenit-dev-frontend`) oder `./scripts/self-dev.sh` (`make dev`).
  - Führe die Repo-Szenarien aus `.agent/browser-scenarios.json` (`zenit-smoke-cockpit`, `zenit-repo-chats-e2e`, `zenit-core-routes-walkthrough`) bzw. `./scripts/self-verify.sh --browser` (`make verify-browser`) oder `zenit_browser_test` / `zenit_browser_audit` aus.
  - Akzeptanzkriterium: **0 Console-Errors**, **0 HTTP-4xx/5xx-Netzwerkfehler**, erwartete DOM-Selektoren sichtbar, kein horizontaler Overflow.

## Schritt 5: Sicheres Self-Promote auf `:3333` (mit Healthcheck & Auto-Rollback)
- Erst wenn Schritt 3 **und** (bei UI/API-Änderungen) Schritt 4 vollständig bestanden sind:
  - Führe `./scripts/self-promote.sh` (`make promote`) aus — oder überlasse den Promote-Schritt explizit dem Nutzer, wenn du in einem isolierten Worktree arbeitest.
  - `self-promote.sh` baut das verifizierte Single-Binary inkl. Embedded UI, sichert die vorherige Binary als `*.prev`, ersetzt sie atomar, startet die Produktiv-Instanz neu und prüft `/api/health`. Schlägt der Healthcheck fehl, stellt das Skript automatisch `*.prev` wieder her.
  - Dokumentiere wichtige Architektur-Erkenntnisse optional über `zenit_memory_save` und fasse geänderte Dateien sowie alle Verifikationsergebnisse kompakt zusammen.
