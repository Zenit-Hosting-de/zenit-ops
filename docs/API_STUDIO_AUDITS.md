# API Endpoint Studio, Browser A11y/Perf Audits & Team-Blueprints Guide (`v1.9.0`)

Mit dem **API Endpoint Studio (`/api-studio`)**, **Lighthouse-inspirierten Accessibility-, Performance- & DOM-Hygiene-Audits (`/browser`)** und **100 % secret-freien Team-Blueprints (`/cockpit`)** schließt **Zenit Ops** den Closed-Loop-Qualitätszyklus zwischen Backend, Frontend und Team-Onboarding — vollständig integriert in den **49-Tool MCP-Server (`zenit-ops mcp`)** und den generischen **`.agent/`-Standard**.

```text
  ┌─────────────────────────────────────────────────────────────────────────────┐
  │                        ZENIT OPS v1.9.0 QUALITY LOOP                        │
  │                                                                             │
  │  1. /api-studio         → Auto-Route-Discovery, HTTP-Runner & 6 Assertions  │
  │  2. /browser (Audit)    → A11y-, Perf- & DOM-Hygiene-Score (A–F) + Selektor │
  │  3. /mission-control    → 1-Klick KI-Debug (API) & KI-Fix (Browser-Audit)   │
  │  4. /cockpit (Blueprint)→ 100 % secret-freier JSON-Export, Dry-Run & Import │
  │  5. zenit-ops mcp       → 49 native MCP-Tools (inkl. API- & Audit-Tools)    │
  └─────────────────────────────────────────────────────────────────────────────┘
```

> **Sicherheits- & Geheimnisschutz (`.env`, `.git/`):** Sowohl `internal/apistudio` als auch `internal/snapshot` und `internal/browser` halten strikte Secret-Hygiene ein — sensible HTTP-Header und Zugangsdaten werden vor dem Speichern oder Exportieren automatisch entfernt bzw. als `[REDACTED]` geschwärzt, und sensible System-/Geheimnispfade (`.env`, `.git/`) bleiben jederzeit geschützt.

---

## 1. API Endpoint Studio (`/api-studio`)

Das **API Endpoint Studio** (`internal/apistudio`) ersetzt den ständigen Wechsel zwischen Code-Editor, Postman/Bruno und KI-Chat. Es erkennt Backend-Routen direkt aus dem Quellcode deines Workspaces (inklusive aller Multi-Repo-Layer), führt echte HTTP-Requests lokal aus, wertet Assertions aus und übergibt fehlerhafte Antworten per 1 Klick inklusive Fundstelle an einen KI-Agenten.

### Automatische Route-Erkennung (Auto-Route-Discovery)
Ohne manuelle Konfiguration scannt `DiscoverRoutes` alle verknüpften Repositories statisch (0 LLM-Calls) und extrahiert Methode, Pfad, Handler, Datei und Zeilennummer (`DiscoveredRoute`) für folgende Frameworks & Formate:

| Stack / Format | Erkannte Frameworks & Muster |
| --- | --- |
| **Go** | `net/http` (`HandleFunc`, `Handle`, Go 1.22+ Method-Patterns), **Gin**, **Echo**, **Chi** |
| **Node.js / TypeScript** | **Express** (`app.get`, `router.post`, …), **NestJS** (`@Controller`, `@Get`, `@Post`, `@Put`, `@Patch`, `@Delete`) |
| **Python** | **FastAPI** (`@app.get`, `@router.post`, …), **Flask** (`@app.route`, `@bp.get`, …) |
| **Spezifikationen** | **OpenAPI / Swagger** (`openapi.yaml`, `openapi.json`, `swagger.json`) |

### Live-HTTP-Runner & 6 Assertion-Typen
Jede entdeckte Route (oder jede beliebige URL) lässt sich mit einem Klick in den Live-HTTP-Runner laden (`POST /api/workspaces/{id}/api-studio/execute`). Gemessen werden Statuscode, Latenz (`latencyMs`), Antwortgröße (`sizeBytes`), Header und formatierter JSON-/Text-Body.

Für wiederholbare Endpoint-Checks unterstützt das API Studio **6 deklarative Assertion-Typen**:

| Assertion-Typ | Ziel (`target`) | Erwartung (`expected`) | Prüfung |
| --- | --- | --- | --- |
| `status_eq` | — | z. B. `200`, `201`, `404` | Exakter HTTP-Statuscode |
| `status_2xx` | — | — | Erfolgreicher HTTP-Status (`200–299`) |
| `body_contains` | — | Teilstring | Antwort-Body enthält den erwarteten Text |
| `json_field_eq` | JSON-Dot-Path (z. B. `user.role` oder `data.0.id`) | Erwarteter Wert | JSON-Feld entspricht exakt dem Sollwert |
| `latency_lt_ms` | — | Schwellwert in ms (z. B. `250`) | Antwortzeit liegt unter dem Limit |
| `header_exists` | Header-Name (z. B. `content-type`) | optionaler Teilwert | HTTP-Response-Header ist vorhanden |

### Secret-Redaction in Collections & Historie
- **Persistenz pro Workspace**: Gespeicherte Requests (Collections) und die letzten **50 Ausführungen** (Historie) liegen unter `~/.zenit-ops/apistudio/<workspace-id>.json`.
- **Automatische Schwärzung**: Sensible Header wie `Authorization`, `Cookie`, `Set-Cookie`, `X-Api-Key`, `X-Auth-Token` oder weitere Key-/Token-/Secret-Header werden beim Speichern und in der Historie automatisch auf `[REDACTED]` gesetzt, sodass keine Klartext-Credentials auf der Platte oder in Team-Blueprints landen.

### 1-Klick KI-Debug für fehlerhafte API-Antworten
Schlägt ein Endpoint mit `4xx`/`5xx`, unerwartetem Body oder fehlgeschlagenen Assertions fehl, startet **„Mit KI debuggen“** (`POST /api/workspaces/{id}/api-studio/ai-debug`) einen gezielten Agenten-Lauf in `/mission-control`. Übergeben werden HTTP-Methode, URL, Statuscode, Response-Body sowie die statisch erkannte **Handler-Datei und Zeilennummer (`routeFile:routeLine`)** — damit der Agent den Fehler direkt an der exakten Code-Stelle analysieren und beheben kann.

---

## 2. Browser Accessibility, Performance & DOM-Hygiene Audits (`/browser`)

Unter **`/browser` → Tab „A11y & Perf Audit“** (`internal/browser/audit.go`) prüft Zenit Ops jede lokale Web-App oder die aktuell geöffnete Headless-Chromium-Seite auf Barrierefreiheit, Ladezeit-Metriken und DOM-Sauberkeit — ohne externe Lighthouse-Installation.

### Scoring-Modell (`0–100` & Note `A–F`)
Ein Klick auf **„A11y & Perf Audit starten“** (`POST /api/browser/audit`) liefert einen strukturierten `BrowserPageAuditReport` mit vier Scores und einer Gesamtnote:

- **`overallScore` (`0–100`) & `grade` (`A`–`F`)**: Gewichtete Gesamtbewertung aus Barrierefreiheit, Performance und DOM-Hygiene.
- **`a11yScore` (`0–100`)**: Prüft u. a. `<html lang>`, fehlende `alt`-Attribute bei Bildern (`missingAltImages`), unbeschriftete Formularfelder & Buttons (`unlabeledControls`), `<main>`-Landmark sowie konsistente Überschriften-Hierarchie (`h1Count`, übersprungene Heading-Ebenen).
- **`perfScore` (`0–100`)**: Misst reale Navigations-Metriken über `window.performance`: **TTFB** (`ttfbMs`), **DOMContentLoaded** (`domContentLoadedMs`), **Load-Zeit** (`loadTimeMs`), Ressourcen-Anzahl (`resourceCount`) sowie DOM-Größe (`domNodeCount`).
- **`hygieneScore` (`0–100`)**: Bewertet `<meta name="viewport">`, doppelte HTML-IDs (`duplicateIdCount`), DOM-Komplexität sowie aufgezeichnete Console- (`consoleErrors`) und Netzwerk-Fehler (`networkErrors`).

### Selektor-Findings & 1-Klick KI-Fix
Jeder Befund (`BrowserAuditFinding`) enthält:
- **Schweregrad-Badge**: `critical` (Kritisch), `warning` (Warnung) oder `info` (Hinweis),
- **Kategorie-Badge**: `a11y`, `performance`, `seo` oder `hygiene`,
- **Titel, Detailbeschreibung & Anzahl betroffener Elemente** (`count`),
- **Exakten CSS-Selektor** (bevorzugt `#id`, `[data-testid=...]`, `[aria-label=...]` oder eindeutiger Strukturpfad) — per 1 Klick kopierbar oder direkt in den **Live-Browser** übernehmbar.

Über den Button **„Audit-Probleme mit KI beheben“** (`POST /api/workspaces/{id}/browser/audit-fix`) wird der gesamte Audit-Bericht mitsamt aller Selektoren und einem optionalen Fokus-Hinweis an einen Coding-Agenten in `/mission-control` übergeben, der die Probleme direkt im Quellcode korrigiert.

---

## 3. 100 % Secret-freie Team-Blueprints (`/cockpit`)

Im **Projekt-Cockpit (`/cockpit`)** ermöglicht das Panel **„Team-Blueprint (Export & Import)“** (`internal/snapshot`) den sauberen Austausch von Workspace-Konfigurationen im Team, für Onboarding oder als wiederherstellbares Setup-Backup im Schema `zenit-ops-blueprint/v1`.

### Was enthalten ist — und was garantiert draußen bleibt
| Im Team-Blueprint enthalten | Strikt ausgeschlossen / geschwärzt (`redactedNotes`) |
| --- | --- |
| Workspace-Policies & Custom-Regeln (`policy`, `.agent/`-kompatibel) | API-Keys, Bearer-Tokens, Cookies & Passwörter |
| Gepinnte Langzeit-Speicher-ADRs (`pinnedMemory`) | `.env`-Dateien, Secrets & lokale Umgebungsvariablen |
| Custom-DevStack-Services (`customServices`, ohne Secret-Env) | SSH-Private-Keys, Hosts & LAN-Access-Tokens |
| Gespeicherte API-Studio-Requests (`savedRequests`, Header geschwärzt) | Maschinenabhängige absolute Pfade (Layer werden als `relativePath` gespeichert) |
| Multi-Repo-Layer-Struktur (`layers` mit Rollen, Provider/Modell-Routing) | Lokale `.git/`-Daten & nicht-portable Client-Secrets |

### Export, Dry-Run (Vorschau) & Selektiver Import
1. **Export (`GET /api/workspaces/{id}/snapshot/export`)**: Klicke auf **„Blueprint exportieren (JSON)“** — Zenit Ops lädt automatisch `<workspace>-blueprint.json` herunter, zeigt alle automatisch geschwärzten Punkte (`redactedNotes`) an und bietet eine kopierbare JSON-Vorschau.
2. **Selektiver Import (`POST /api/workspaces/{id}/snapshot/import`)**: Lade eine `.json`-Datei über den Dateiwähler oder füge das JSON direkt ein und steuere per Checkboxen gezielt, welche Bestandteile übernommen werden sollen:
   - **Policies** (`importPolicy`)
   - **Memory-ADRs** (`importMemory`)
   - **Services** (`importServices`)
   - **API-Requests** (`importApiRequests`)
3. **Risikofreier Trockenlauf (`dryRun: true`)**: Klicke zuerst auf **„Trockenlauf (Vorschau)“**, um vorab im `ImportResult` zu sehen, wie viele ADRs, Services, API-Requests und Policies neu übernommen oder übersprungen würden — und wende die Änderungen anschließend per **„Jetzt importieren“** (`dryRun: false`) an.

---

## 4. API- & Audit-MCP-Tools (Teil der 49 Live-Tools in `v1.9.0`)

`zenit-ops mcp` stellt insgesamt **49 native MCP-Tools** über JSON-RPC 2.0 (Stdio) bereit — nutzbar in Antigravity, Claude Code, Codex, Gemini CLI, Cursor sowie live im **MCP Tool-Playground** unter `/env-setup`.

### API-Studio & Audit MCP-Tools im Überblick

| MCP-Tool | Zweck | Typische Parameter |
| --- | --- | --- |
| `zenit_api_routes` | Entdeckt alle HTTP-Routen im Workspace statisch (Go, Gin, Echo, Chi, Express, NestJS, FastAPI, Flask, OpenAPI) inklusive Datei & Zeilennummer. | `workspace_id` (optional), `method` (optional), `filter` (optional) |
| `zenit_api_request` | Führt einen Live-HTTP-Request gegen einen lokalen oder externen Endpoint aus, prüft optionale Assertions und liefert Status, Latenz, Header & Body. | `method`, `url`, `headers` (optional), `body` (optional), `assertions` (optional) |
| `zenit_browser_audit` | Führt ein vollständiges A11y-, Performance- & DOM-Hygiene-Audit im Headless-Chromium aus und liefert Scores (`0–100`), Note (`A–F`), Metriken und CSS-Selektor-Findings. | `url` (optional; leer = aktuell geöffnete Browser-Seite) |

### Alle 49 nativen MCP-Tools nach Kategorie (`v1.9.0`)
- **Code Knowledge Graph (25)**: `zenit_graph_query`, `zenit_graph_path`, `zenit_graph_explain`, `zenit_graph_report`, `zenit_graph_impact`, `zenit_graph_diff_impact`, `zenit_graph_context_pack`, `zenit_graph_analytics`, `zenit_graph_symbol`, `zenit_graph_hotspots`, `zenit_graph_subgraph`, `zenit_graph_arch_check`, `zenit_graph_communities`, `zenit_graph_history`, `zenit_graph_export`, `zenit_graph_gql`, `zenit_graph_contracts`, `zenit_graph_plan`, `zenit_graph_alerts`, `zenit_graph_callchain`, `zenit_graph_similar`, `zenit_graph_git_diff`, `zenit_graph_refactor_preview`, `zenit_graph_benchmark`, `zenit_graph_brief`
- **Langzeit-Speicher (2)**: `zenit_memory_search`, `zenit_memory_save`
- **Handoff & Context-Guard (1)**: `zenit_handoff_latest`
- **Kanban Task-Board (2)**: `zenit_tasks_list`, `zenit_task_update`
- **Headless-Browser, E2E-QA & Audits (9)**: `zenit_browser_navigate`, `zenit_browser_dom`, `zenit_browser_click`, `zenit_browser_type`, `zenit_browser_eval`, `zenit_browser_screenshot`, `zenit_browser_console`, `zenit_browser_test`, **`zenit_browser_audit`**
- **KI-Umgebungs-Architekt & `.agent/`-Migration (3)**: `zenit_env_analyze`, `zenit_env_status`, **`zenit_migrate_agent`**
- **DevStack, Worktrees & EnvVault (5)**: `zenit_service_list`, `zenit_service_logs`, `zenit_worktree_list`, `zenit_worktree_create`, `zenit_env_check`
- **API Endpoint Studio (2)**: **`zenit_api_routes`**, **`zenit_api_request`**

---

## 5. REST-API-Endpunkte

| Methode & Pfad | Funktion |
| --- | --- |
| `GET /api/workspaces/{id}/api-studio/state` | Liefert entdeckte Routen, Base-URL-Hinweis, gespeicherte Requests & Historie |
| `POST /api/workspaces/{id}/api-studio/execute` | Führt einen Live-HTTP-Request inkl. Assertions aus |
| `POST /api/workspaces/{id}/api-studio/saved` | Speichert oder aktualisiert einen API-Request (Header-Redaction aktiv) |
| `DELETE /api/workspaces/{id}/api-studio/saved/{reqId}` | Entfernt einen gespeicherten API-Request |
| `POST /api/workspaces/{id}/api-studio/ai-debug` | Übergibt fehlgeschlagenen Endpoint inkl. Handler-Fundstelle an KI-Debug |
| `POST /api/browser/audit` | Startet das A11y-, Performance- & DOM-Hygiene-Audit im Headless-Browser |
| `POST /api/workspaces/{id}/browser/audit-fix` | Übergibt Audit-Report & Selektoren zur 1-Klick-KI-Behebung |
| `GET /api/workspaces/{id}/snapshot/export` | Exportiert ein 100 % secret-freies Team-Blueprint (`zenit-ops-blueprint/v1`) |
| `POST /api/workspaces/{id}/snapshot/import` | Prüft (`dryRun: true`) oder importiert ein Team-Blueprint selektiv |
