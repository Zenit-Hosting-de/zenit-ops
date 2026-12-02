# API Endpoint Studio, Browser A11y/Perf Audits & Team-Blueprints Guide (`v1.14.0`)

Mit dem **API Endpoint Studio (`/api-studio`)** (inkl. **`{{var}}`-Environments**, **Auth Helpers**, **10 Assertions**, **Redirect-Toggle** & **cURL-Export**), **Lighthouse-inspirierten Accessibility-, Performance- & DOM-Hygiene-Audits sowie persistenten E2E-Szenarien (`/browser`)** und **100 % secret-freien Team-Blueprints mit Layers- & Metadaten-Round-Trip (`/cockpit`)** schließt **Zenit Ops `v1.14.0`** den Closed-Loop-Qualitätszyklus zwischen Backend, Frontend und Team-Onboarding — vollständig integriert in den **75-Tool MCP-Server (`zenit-ops mcp`)** und den generischen **`.agent/`-Standard**.

```text
  ┌─────────────────────────────────────────────────────────────────────────────┐
  │                        ZENIT OPS v1.14.0 QUALITY LOOP                       │
  │                                                                             │
  │  1. /api-studio         → Route-Discovery, {{var}} Envs, Auth, 10 Asserts   │
  │  2. /browser (QA/Audit) → Persistente E2E (16 Steps), HTTP-Bodies & A11y    │
  │  3. /mission-control    → 1-Klick KI-Debug (API) & KI-Fix (Browser-Audit)   │
  │  4. /cockpit (Blueprint)→ Secret-freier Export, Layers-Round-Trip & Dry-Run │
  │  5. zenit-ops mcp       → 75 native MCP-Tools + 5 Resources & Image Blocks  │
  └─────────────────────────────────────────────────────────────────────────────┘
```

> **Sicherheits- & Geheimnisschutz (`.env`, `.git/`):** Sowohl `internal/apistudio` als auch `internal/snapshot` und `internal/browser` halten strikte Secret-Hygiene ein — sensible HTTP-Header, Auth-Secrets, Environment-Secret-Werte und Zugangsdaten werden vor dem Speichern, Auflisten oder Exportieren automatisch entfernt bzw. als `[REDACTED]` geschwärzt, und sensible System-/Geheimnispfade (`.env`, `.git/`) bleiben jederzeit geschützt.

---

## 1. API Endpoint Studio (`/api-studio`)

Das **API Endpoint Studio** (`internal/apistudio`) ersetzt den ständigen Wechsel zwischen Code-Editor, Postman/Bruno und KI-Chat. Es erkennt Backend-Routen direkt aus dem Quellcode deines Workspaces (inklusive aller Multi-Repo-Layer), unterstützt benannte **`{{var}}`-Environments** und **Auth-Helpers**, führt echte HTTP-Requests lokal aus, wertet bis zu **10 Assertion-Typen** aus, exportiert saubere **cURL-Kommandos** und übergibt fehlerhafte Antworten per 1 Klick inklusive Fundstelle an einen KI-Agenten.

### Automatische Route-Erkennung (Auto-Route-Discovery)
Ohne manuelle Konfiguration scannt `DiscoverRoutes` alle verknüpften Repositories statisch (0 LLM-Calls) und extrahiert Methode, Pfad, Handler, Datei und Zeilennummer (`DiscoveredRoute`) für folgende Frameworks & Formate:

| Stack / Format | Erkannte Frameworks & Muster |
| --- | --- |
| **Go** | `net/http` (`HandleFunc`, `Handle`, Go 1.22+ Method-Patterns), **Gin**, **Echo**, **Chi** |
| **Node.js / TypeScript** | **Express** (`app.get`, `router.post`, …), **NestJS** (`@Controller`, `@Get`, `@Post`, `@Put`, `@Patch`, `@Delete`) |
| **Python** | **FastAPI** (`@app.get`, `@router.post`, …), **Flask** (`@app.route`, `@bp.get`, …) |
| **Spezifikationen** | **OpenAPI / Swagger** (`openapi.yaml`, `openapi.json`, `swagger.json`) |

### `{{var}}`-Environments, Auth-Helpers, Redirect-Toggle & cURL-Export (`v1.14.0`)
- **Benannte `{{var}}`-Environments (`APIEnvironment`)**: Lege pro Workspace beliebig viele Umgebungen an (z. B. `Local`, `Staging`, `CI`) und nutze Platzhalter wie `{{baseUrl}}/api/orders`, `Bearer {{apiToken}}` oder `{{tenantId}}` in URL, Query-Parametern, Headern, Auth-Feldern und Request-Body (`GET/POST/PUT/DELETE /api/workspaces/{id}/api-studio/environments`).
  - **Sichere Secret-Auflösung**: Sensible Variablenwerte werden beim Auflisten und Speichern strikt maskiert und ausschließlich zur Laufzeit innerhalb von `Execute` aufgelöst (`Store.ResolveEnvironmentVariables`). In gespeicherten Requests bleiben `{{var}}`-Referenzen unverändert erhalten, sodass Collections beliebig oft und über Umgebungen hinweg wiederverwendbar bleiben.
- **Strukturierte Auth-Helpers (`APIAuthConfig`)**: Statt Header manuell zusammenzubauen, bietet das Studio 4 direkte Auth-Modi (alle mit `{{var}}`-Support):
  - `none` — keine Authentifizierung
  - `bearer` — automatischer `Authorization: Bearer <token>`-Header
  - `basic` — Base64-kodierte HTTP Basic Auth (`username` + `password`)
  - `api_key` — frei konfigurierbarer Header-Name (`headerName`, Standard `X-API-Key`) mit `value`
- **Redirect-Toggle (`followRedirects`)**: Steuert pro Request (`true` Standard / `false`), ob HTTP-`3xx`-Weiterleitungen automatisch verfolgt oder als rohe Redirect-Antwort (inkl. `Location`-Header) inspiziert werden sollen.
- **1-Klick cURL-Export (`POST /api/workspaces/{id}/api-studio/export-curl`)**: Generiert ein sauber gequotetes `curl`-Kommando inklusive Methode, Query-Parametern, Auth-/Custom-Headern, Body und Redirect-Flag (`-L`) direkt zum Teilen im Team oder für Terminal-Reproduktionen.

### Live-HTTP-Runner & 10 Assertion-Typen
Jede entdeckte Route (oder jede beliebige URL) lässt sich mit einem Klick in den Live-HTTP-Runner laden (`POST /api/workspaces/{id}/api-studio/execute`). Gemessen werden Statuscode, Latenz (`latencyMs`), Antwortgröße (`sizeBytes`), Header und formatierter JSON-/Text-Body.

Für wiederholbare Endpoint-Checks unterstützt das API Studio in `v1.14.0` **10 deklarative Assertion-Typen**:

| Assertion-Typ | Ziel (`target`) | Erwartung (`expected`) | Prüfung |
| --- | --- | --- | --- |
| `status_eq` | — | z. B. `200`, `201`, `404` | Exakter HTTP-Statuscode |
| `status_2xx` | — | — | Erfolgreicher HTTP-Status (`200–299`) |
| `body_contains` | — | Teilstring | Antwort-Body enthält den erwarteten Text |
| `body_not_contains` | — | Teilstring | **(`v1.14.0`)** Antwort-Body enthält den unerwünschten Text *nicht* |
| `json_field_eq` | JSON-Dot-Path (z. B. `user.role`, `data.0.id`) | Erwarteter Wert | JSON-Feld entspricht exakt dem Sollwert |
| `json_field_exists` | JSON-Dot-Path (z. B. `data.items`) | — | **(`v1.14.0`)** JSON-Feld existiert in der Antwort |
| `regex_match` | — | Regulärer Ausdruck | **(`v1.14.0`)** Antwort-Body passt auf das Regex-Muster |
| `latency_lt_ms` | — | Schwellwert in ms (z. B. `250`) | Antwortzeit liegt unter dem Limit |
| `header_exists` | Header-Name (z. B. `content-type`) | optionaler Teilwert | HTTP-Response-Header ist vorhanden |
| `header_eq` | Header-Name (z. B. `cache-control`) | Exakter Sollwert | **(`v1.14.0`)** HTTP-Response-Header entspricht exakt dem Sollwert |

### Secret-Redaction in Collections & Historie
- **Persistenz pro Workspace**: Gespeicherte Requests (Collections), Environments und die letzten **50 Ausführungen** (Historie) liegen unter `~/.zenit-ops/apistudio/<workspace-id>.json`.
- **Automatische Schwärzung**: Sensible Klartext-Header (`Authorization`, `Cookie`, `Set-Cookie`, `X-Api-Key`, `X-Auth-Token` u. a.) und rohe Auth-Felder werden beim Speichern und in der Historie automatisch auf `[REDACTED]` gesetzt — `{{var}}`-Template-Referenzen bleiben dabei voll funktionsfähig erhalten.

### 1-Klick KI-Debug für fehlerhafte API-Antworten
Schlägt ein Endpoint mit `4xx`/`5xx`, unerwartetem Body oder fehlgeschlagenen Assertions fehl, startet **„Mit KI debuggen“** (`POST /api/workspaces/{id}/api-studio/ai-debug`) einen gezielten Agenten-Lauf in `/mission-control`. Übergeben werden HTTP-Methode, URL, Statuscode, Response-Body sowie die statisch erkannte **Handler-Datei und Zeilennummer (`routeFile:routeLine`)** — damit der Agent den Fehler direkt an der exakten Code-Stelle analysieren und beheben kann.

---

## 2. Browser Accessibility, Performance, DOM-Hygiene Audits & Persistente E2E-Szenarien (`/browser`)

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

### Persistente E2E-Szenarien & HTTP-4xx/5xx-Response-Bodies (`v1.14.0`)
- **Dauerhafte E2E-Szenario-Bibliothek**: Benutzerdefinierte E2E-Flows werden pro Workspace atomar (`0600`) unter `~/.zenit-ops/browser-scenarios/<workspace-id>.json` gespeichert (`GET/POST/DELETE /api/workspaces/{id}/browser/scenarios`) und sind jederzeit im Tab **„E2E-Tests & Szenarien“** erneut ausführbar.
- **16 E2E-Step-Aktionen**: Ergänzend zu `navigate`, `wait`, `click`, `type`, `assert_text`, `assert_selector`, `assert_no_console_errors`, `assert_no_network_errors`, `screenshot`, `eval` und `viewport` stehen neu **`press_key`** (inkl. Modifikatoren wie `Control+a` / `Shift+Tab`), **`hover`**, **`select_option`**, **`assert_url`** und **`assert_not_visible`** bereit.
- **Automatische HTTP-Response-Bodies bei Fehlern**: Bei fehlgeschlagenen HTTP-Antworten (`4xx`/`5xx`) erfasst die CDP-Engine automatisch textuelle Response-Bodies (JSON/Text/HTML, UTF-8-sicher auf **4 KB** begrenzt) über `Network.getResponseBody` und sammelt Fehler über mehrseitige Flows hinweg (serialisiert per `runMu`).

---

## 3. 100 % Secret-freie Team-Blueprints & Layers Round-Trip (`/cockpit`)

Im **Projekt-Cockpit (`/cockpit`)** ermöglicht das Panel **„Team-Blueprint (Export & Import)“** (`internal/snapshot`) den sauberen Austausch von Workspace-Konfigurationen im Team, für Onboarding oder als wiederherstellbares Setup-Backup im Schema `zenit-ops-blueprint/v1`.

### Was enthalten ist — und was garantiert draußen bleibt
| Im Team-Blueprint enthalten | Strikt ausgeschlossen / geschwärzt (`redactedNotes`) |
| --- | --- |
| Workspace-Policies, Metadaten (`group`, `description`, `defaultProvider`) & Custom-Regeln (`policy`, `.agent/`-kompatibel) | API-Keys, Bearer-Tokens, Cookies, Passwörter & JWTs (`eyJ...`) |
| Gepinnte Langzeit-Speicher-ADRs (`pinnedMemory`) | `.env`-Dateien, Secrets & lokale Umgebungsvariablen (`env: null`) |
| Custom-DevStack-Services (`customServices`, ohne Secret-Env) | GitHub (`ghp_`), GitLab (`glpat-`), Slack (`xox*`), OpenAI/Stripe (`sk-`/`rk-`), AWS (`AKIA`), GCP (`AIza`), DB-Zugangsdaten & URL-Query-Secrets |
| Gespeicherte API-Studio-Requests (`savedRequests`, Header/Auth geschwärzt, `{{var}}` erhalten) | SSH-Private-Keys, Hosts & LAN-Access-Tokens |
| Vollständige Multi-Repo-Layer-Topologie (`layers` inkl. `relativePath`, `role`, Provider/Modell/Effort, `defaultBranch`, `postHook`, `contractFile`, `triggers`, `useWorktree`) | Maschinenabhängige absolute Pfade & geschützte `.git/`-/`.env`-Dateien |

### Export, Dry-Run (Vorschau) & Selektiver Import (inkl. Layers Round-Trip in `v1.14.0`)
1. **Export (`GET /api/workspaces/{id}/snapshot/export`)**: Klicke auf **„Blueprint exportieren (JSON)“** — Zenit Ops lädt automatisch `<workspace>-blueprint.json` herunter, zeigt alle automatisch geschwärzten Punkte (`redactedNotes`) an und bietet eine kopierbare JSON-Vorschau.
2. **Selektiver Import (`POST /api/workspaces/{id}/snapshot/import`)**: Lade eine `.json`-Datei über den Dateiwähler oder füge das JSON direkt ein und steuere per Checkboxen gezielt, welche Bestandteile übernommen werden sollen:
   - **Policies** (`importPolicy`)
   - **Multi-Repo-Layer-Topologie** (`importLayers`, **neu in `v1.14.0`**, opt-in abwärtskompatibel — stellt Layer inkl. `relativePath`, Rollen, Routing, `postHook`, `contractFile`, `triggers` & `useWorktree` wieder her)
   - **Workspace-Metadaten** (`importMetadata`, **neu in `v1.14.0`** — `group`, `description`, `defaultProvider`)
   - **Memory-ADRs** (`importMemory`)
   - **Services** (`importServices`)
   - **API-Requests** (`importApiRequests`)
3. **Risikofreier Trockenlauf (`dryRun: true`)**: Klicke zuerst auf **„Trockenlauf (Vorschau)“**, um vorab im `ImportResult` zu sehen, wie viele Layer (`layersImported`), Metadaten (`metadataUpdated`), ADRs, Services, API-Requests (`requestsAdded` / `requestsSkipped`) und Policies übernommen oder übersprungen würden — und wende die Änderungen anschließend per **„Jetzt importieren“** (`dryRun: false`) an.

---

## 4. API- & Audit-MCP-Tools (Teil der 75 Live-Tools in `v1.14.0`)

`zenit-ops mcp` stellt insgesamt **75 native MCP-Tools** (sowie 5 MCP-Resources `zenit://workspace/*` und inline PNG-Image-Blocks) über JSON-RPC 2.0 (Concurrent Stdio) bereit — nutzbar in Antigravity, Claude Code, Codex, Gemini CLI, Cursor sowie live im **MCP Tool-Playground** unter `/env-setup`.

### API-Studio & Audit MCP-Tools im Überblick

| MCP-Tool | Zweck | Typische Parameter |
| --- | --- | --- |
| `zenit_api_routes` | Entdeckt alle HTTP-Routen im Workspace statisch (Go, Gin, Echo, Chi, Express, NestJS, FastAPI, Flask, OpenAPI) inklusive Datei & Zeilennummer. | `workspace_id` (optional), `method` (optional), `filter` (optional) |
| `zenit_api_request` | Führt einen Live-HTTP-Request gegen einen lokalen oder externen Endpoint aus, prüft optionale Assertions und liefert Status, Latenz, Header & Body. | `method`, `url`, `headers` (optional), `body` (optional), `assertions` (optional) |
| `zenit_browser_audit` | Führt ein vollständiges A11y-, Performance- & DOM-Hygiene-Audit im Headless-Chromium aus und liefert Scores (`0–100`), Note (`A–F`), Metriken und CSS-Selektor-Findings. | `url` (optional; leer = aktuell geöffnete Browser-Seite) |

### Alle 75 nativen MCP-Tools nach Kategorie (`v1.14.0`)
- **Code Knowledge Graph (27)**: `zenit_graph_query`, `zenit_graph_path`, `zenit_graph_explain`, `zenit_graph_report`, `zenit_graph_impact`, `zenit_graph_diff_impact`, `zenit_graph_context_pack`, `zenit_graph_analytics`, `zenit_graph_symbol`, `zenit_graph_hotspots`, `zenit_graph_subgraph`, `zenit_graph_arch_check`, `zenit_graph_communities`, `zenit_graph_history`, `zenit_graph_export`, `zenit_graph_gql`, `zenit_graph_contracts`, `zenit_graph_plan`, `zenit_graph_alerts`, `zenit_graph_callchain`, `zenit_graph_similar`, `zenit_graph_git_diff`, `zenit_graph_refactor_preview`, `zenit_graph_benchmark`, `zenit_graph_brief`, **`zenit_graph_api_connections`**, **`zenit_graph_federated`**
- **Orchestrierung & Subagents (7)**: `zenit_agents_list`, `zenit_subagent_spawn`, `zenit_subagent_status`, `zenit_subagent_result`, `zenit_subagent_cancel`, `zenit_pipeline_start`, **`zenit_subagents_manage`**
- **Headless-Browser, E2E-QA & Audits (9)**: `zenit_browser_navigate`, `zenit_browser_dom`, `zenit_browser_click`, `zenit_browser_type`, `zenit_browser_eval`, `zenit_browser_screenshot`, `zenit_browser_console`, `zenit_browser_test`, **`zenit_browser_audit`**
- **GitHub & GitLab Forge & Releases (9)**: `zenit_forge_instances`, `zenit_forge_issues`, `zenit_forge_prs`, `zenit_forge_pipelines`, `zenit_forge_releases`, `zenit_forge_repos`, `zenit_forge_git_sync`, `zenit_forge_changelog`, `zenit_forge_release_publish`
- **Git Studio / Git Client (4)**: `zenit_git_clone`, `zenit_git_changes`, `zenit_git_history`, `zenit_git_branch_stash`
- **DevStack, Worktrees & EnvVault (6)**: `zenit_service_list`, `zenit_service_logs`, `zenit_worktree_list`, `zenit_worktree_create`, **`zenit_worktree_manage`**, `zenit_env_check`
- **Qualität, Diff-Review & Code-Suche (3)**: **`zenit_quality_run`**, **`zenit_diff_review`**, **`zenit_code_search`**
- **KI-Umgebungs-Architekt & `.agent/`-Migration (3)**: `zenit_env_analyze`, `zenit_env_status`, `zenit_migrate_agent`
- **API Endpoint Studio (2)**: **`zenit_api_routes`**, **`zenit_api_request`**
- **Langzeit-Speicher, Handoff & Task-Board (5)**: `zenit_memory_search`, `zenit_memory_save`, `zenit_handoff_latest`, `zenit_tasks_list`, `zenit_task_update`

---

## 5. REST-API-Endpunkte

| Methode & Pfad | Funktion |
| --- | --- |
| `GET /api/workspaces/{id}/api-studio/state` | Liefert entdeckte Routen, Base-URL-Hinweis, gespeicherte Requests, Environments & Historie |
| `POST /api/workspaces/{id}/api-studio/execute` | Führt einen Live-HTTP-Request inkl. `{{var}}`-Auflösung, Auth-Helper, `followRedirects` & Assertions aus |
| `POST /api/workspaces/{id}/api-studio/saved` | Speichert oder aktualisiert einen API-Request (Header-/Auth-Redaction aktiv, `{{var}}` bleibt erhalten) |
| `DELETE /api/workspaces/{id}/api-studio/saved/{requestId}` | Entfernt einen gespeicherten API-Request |
| `GET /api/workspaces/{id}/api-studio/environments` | **(`v1.14.0`)** Listet alle benannten `{{var}}`-Environments (Secrets maskiert) |
| `POST /api/workspaces/{id}/api-studio/environments` | **(`v1.14.0`)** Erstellt ein neues `{{var}}`-Environment |
| `PUT /api/workspaces/{id}/api-studio/environments/{envId}` | **(`v1.14.0`)** Aktualisiert ein bestehendes `{{var}}`-Environment |
| `DELETE /api/workspaces/{id}/api-studio/environments/{envId}` | **(`v1.14.0`)** Entfernt ein `{{var}}`-Environment |
| `POST /api/workspaces/{id}/api-studio/export-curl` | **(`v1.14.0`)** Exportiert einen konfigurierten Request als reproduzierbares `curl`-Kommando |
| `POST /api/workspaces/{id}/api-studio/ai-debug` | Übergibt fehlgeschlagenen Endpoint inkl. Handler-Fundstelle an KI-Debug |
| `GET /api/workspaces/{id}/browser/scenarios` | **(`v1.14.0`)** Listet alle persistent gespeicherten Custom-E2E-Szenarien des Workspaces |
| `POST /api/workspaces/{id}/browser/scenarios` | **(`v1.14.0`)** Speichert oder aktualisiert ein Custom-E2E-Szenario (`0600` atomar) |
| `DELETE /api/workspaces/{id}/browser/scenarios/{scenarioId}` | **(`v1.14.0`)** Löscht ein gespeichertes Custom-E2E-Szenario |
| `POST /api/browser/audit` | Startet das A11y-, Performance- & DOM-Hygiene-Audit im Headless-Browser |
| `POST /api/workspaces/{id}/browser/audit-fix` | Übergibt Audit-Report & Selektoren zur 1-Klick-KI-Behebung |
| `GET /api/workspaces/{id}/snapshot/export` | Exportiert ein 100 % secret-freies Team-Blueprint (`zenit-ops-blueprint/v1`, inkl. vollständiger Layer-Topologie) |
| `POST /api/workspaces/{id}/snapshot/import` | Prüft (`dryRun: true`) oder importiert ein Team-Blueprint selektiv (inkl. `importLayers` & `importMetadata`) |
