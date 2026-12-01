# Code Knowledge Graph Engine v2 Architektur-Guide (`v1.4.0`)

Mit **`v1.4.0`** führt **Zenit Ops** die **Code Knowledge Graph Engine v2** (`internal/codegraph`) ein: eine vollständig lokal laufende, multi-core-parallele und inkrementell gecachte Architektur- und Code-Intelligenz-Engine (**0 LLM-Calls**, keine Python- oder externen Abhängigkeiten). Sie verbindet statische AST-/Multi-Language-Analyse, Git-Historien-Intelligenz, Graphentheorie (PageRank, Tarjan SCC, Robert C. Martin Kopplungsmetriken), Blast-Radius-Simulation, token-budgetiertes **Smart Context Packing (70–90 % Token-Ersparnis)**, einen **Live Background Graph Watcher Daemon** sowie **Federated Multi-Repo Graphen**. Gleichzeitig wächst der native MCP-Server von **27 auf 33 Live-Tools** (+6 neue Graph-v2-Tools).

```text
  ┌─────────────────────────────────────────────────────────────────────────────────┐
  │                    ZENIT OPS v1.4.0 — CODE GRAPH ENGINE v2                      │
  │                                                                                 │
  │  1. Multi-Core Parser   → Parallel Worker-Pool + SHA-256/mtime Cache (.json)    │
  │  2. Deep Call-Graph     → CALLS, IMPORTS, INJECTS (Angular DI), USES_TYPE, TEST │
  │  3. In-Memory Index     → Sub-ms Inverted Index, BM25 + PageRank Hybrid Search  │
  │  4. Graph Analytics     → PageRank, Tarjan SCC Zyklen, Ca/Ce/I, Orphans, A–F    │
  │  5. Git-Intelligenz     → Churn × PageRank Hotspots & Co-Change Coupling        │
  │  6. Impact & Packer     → Blast-Radius / Git-Diff Impact & Smart Context Packer │
  │  7. Live Daemon & Multi → Engine.StartWatcher (EventBus SSE) & Federated Graph  │
  │  8. Interfaces          → /graph UI · 10 Graph MCP-Tools (33 gesamt) · 4 CLIs   │
  └─────────────────────────────────────────────────────────────────────────────────┘
```

> **Strikte Schutzgarantie:** Die gesamte Graph Engine v2 (Parser, inkrementeller Cache, Background Watcher, Context Packer, Federated Builder, REST-API, MCP-Tools und CLI) respektiert `config.IsProtectedClaudePath` strikt. Bestehende **`.claude/`-Verzeichnisse und `CLAUDE.md`-Dateien** werden niemals gelesen, indiziert oder verändert. Eigene Artefakte landen ausschließlich in `.zenit-graph/` (`graph.json`, `GRAPH_REPORT.md`, `cache.json`).

---

## 1. Multi-Core Parallel Incremental Parser & SHA-256/mtime Cache

Der Parser (`internal/codegraph/parser.go`, `cache.go`) skaliert automatisch über alle verfügbaren CPU-Kerne (`workersUsed`) und vermeidet redundantes Neu-Parsen unveränderter Dateien durch einen zweistufigen, atomar geschriebenen Parse-Cache unter **`.zenit-graph/cache.json`** (Schema-Version `2`):

1. **Fast-Path (`size` + `modTimeUnixNano`)**: Stimmen Dateigröße und Änderungszeitstempel mit dem gespeicherten `cachedFileEntry` überein, wird das geparste Dateimodell direkt aus dem Cache übernommen — ohne Datei-I/O oder Re-Parsing.
2. **Content-Hash-Fallback (`SHA-256`)**: Ändert sich `mtime` (z. B. nach `git checkout` oder Rebase), prüft die Engine den SHA-256-Hash des Dateiinhalts. Bei identischem Inhalt zählt die Datei weiterhin als Cache-Hit.
3. **Resilienz & Atomarität**: Fehlende, korrupte oder veraltete Cache-Dateien führen automatisch und fehlerfrei zu einem sauberen Full-Rebuild. Schreibvorgänge erfolgen atomar.

Jeder Build liefert transparente Laufzeit- und Cache-Metriken im Objekt `BuildStats`:

| Feld (`BuildStats`) | Bedeutung |
| --- | --- |
| `durationMs` | Gesamtdauer des Graph-Builds in Millisekunden |
| `incremental` | `true`, wenn der inkrementelle Parse-Cache genutzt wurde |
| `cacheHits` / `cacheMisses` | Anzahl wiederverwendeter bzw. neu geparster Dateien |
| `cacheHitRate` | Cache-Trefferquote in Prozent (`0–100 %`) |
| `workersUsed` | Anzahl paralleler Parser-Worker-Goroutines |
| `gitIntelMs` / `analyticsMs` | Separate Laufzeiten für Git-Intelligenz & Graphentheorie-Analytics |
| `engineVersion` | Kennung der Graph-Engine-Version (`v2`) |

### Feingranulare Symbol-Extraktion (`SymbolDef`)
Für Go (vollständiges `go/ast`-Parsing), TypeScript/Angular, JavaScript, Python, Rust, SQL/Schemas, Routen und Dokumentation extrahiert der Parser exakte Symbol-Definitionen (`SymbolDef`) mit:
- **`name`**, **`kind`** (`func`, `method`, `struct`, `interface`, `class`, `component`, `service`, `route`, `table`, `const`, `type`),
- **`file`** & **`line`** (exakte Zeilennummer für Jump-to-Definition & KI-Prompts),
- **`receiver`** (z. B. Go-Methoden-Receiver), **`exported`**, **`complexity`** (zyklomatische Komplexität) und **`signature`**.

---

## 2. Deep Call-Graph, Angular DI, Typ-Referenzen & Test-Mapping

In `internal/codegraph/callgraph.go` verknüpft Engine v2 die geparsten Dateien über echte symbol- und import-basierte Kanten statt reiner Dateinamen-Heuristiken. Jede Kante trägt eine Relation (`relation`), ein Konfidenz-Label (`EXTRACTED` für statisch belegte AST-/Import-Kanten oder `INFERRED` für abgeleitete Beziehungen) sowie ein optionales Gewicht (`weight`):

| Relation | Beschreibung & Erkennung |
| --- | --- |
| `IMPORTS` | Modul-, Paket- und relative Datei-Imports über Go, TypeScript/JS, Python & Rust |
| `CALLS` | Cross-File Funktions- und Methodenaufrufe aufgelöst über Import-Aliase, Paket-Namen und eindeutige Symbol-Eigentümer |
| `INJECTS` | **Angular Dependency Injection**: erkennt `inject(MyService)` sowie Constructor-DI und verknüpft Komponenten/Services mit den injizierten Providern |
| `USES_TYPE` | Typ-, Interface-, Struct- und Model-Referenzen zwischen Dateien |
| `TESTS` | Automatisches **Test-Mapping** (`*_test.go`, `*.spec.ts`, `*.test.ts`, `test_*.py`) verknüpft Testdateien direkt mit den getesteten Produktionsmodulen |
| `ROUTES_TO` | Verbindet erkannte HTTP-/Frontend-Routen (`route`-Knoten) mit ihren Handler-Dateien |
| `DEFINES` | Verknüpft Module mit definierten Symbolen oder Schemas |
| `DOCUMENTS` | Verknüpft Markdown-/Architektur-Dokumentation (`doc`-Knoten) mit referenzierten Code-Modulen |
| `REFERENCES` | Allgemeine Konfigurations-, Schema- oder Cross-File-Referenzen |
| `CO_CHANGES_WITH` | Temporale Kopplung aus der Git-Historie (Dateien, die systematisch gemeinsam committet werden) |

---

## 3. Sub-ms In-Memory Inverted Index & BM25 + PageRank Hybrid Search

Für Millisekunden-Antwortzeiten baut `BuildIndex` (`internal/codegraph/index.go`) einen speicherresidenten `GraphIndex` über alle Knoten, Kanten und Symbol-Definitionen auf:

- **Code-bewusster Tokenizer (`SplitCodeTokens`)**: Zerlegt Bezeichner intelligent an `camelCase`, `PascalCase`, `snake_case`, `kebab-case`, Pfadtrennern (`/`, `.`) und Sonderzeichen — damit findet z. B. eine Suche nach `auth token` zuverlässig `ValidateAuthToken` in `internal/server/auth.go`.
- **BM25 + PageRank Hybrid Ranking (`SearchBM25`)**: Kombiniert klassisches **BM25-Term-Scoring** (TF-IDF mit Längennormalisierung) mit einem **Identifier-Match-Boost** (exakte Datei-, Symbol- oder Routentreffer) und der **PageRank-Autorität** des Knotens. Zentrale Architektur-Hubs ranken bei mehrdeutigen Anfragen automatisch höher als Randdateien.
- **Exaktes Symbol-Lookup (`LookupSymbol`)**: Liefert für jeden Symbolnamen sofort alle Definitionen (`file:line`, Signatur, Export-Status), Eigentümer-Dateien (`ownerNodes`), eingehende Aufrufer (`callers`), ausgehende Aufrufe (`callees`) und zugehörige Test-Dateien (`tests`).
- **Pfad-Tracer (`ShortestPath`)**: Berechnet den kürzesten Abhängigkeits-Pfad `A → B` per BFS (primär gerichtet, bei Bedarf ungerichtet) inklusive aller Zwischenknoten und Kanten-Relationen.

---

## 4. Graph-Theoretische Architektur-Analytics (`GraphAnalytics`)

Das Modul `internal/codegraph/analytics.go` verwandelt den Code-Graphen in handlungsfähige Architektur-Metriken — ohne ein einziges LLM-Token zu verbrauchen:

### 4.1 PageRank-Zentralität (`ComputePageRank`)
Iterativer PageRank (Damping-Faktor `0.85`) bewertet nicht nur die reine Kantenanzahl (`degree`), sondern die **strukturelle Wichtigkeit** jedes Knotens: Ein Modul, das von vielen zentralen Hubs importiert oder aufgerufen wird, erhält einen hohen `pageRank`-Wert und wird im Canvas entsprechend skaliert.

### 4.2 Tarjan SCC Zirkuläre Abhängigkeiten (`DetectCycles`)
Mittels **Tarjans Algorithmus für stark zusammenhängende Komponenten (SCC)** erkennt Zenit Ops zuverlässig alle zirkulären Abhängigkeitsketten (`DependencyCycle`) über mehrere Dateien hinweg — inklusive Zykluslänge, beteiligter Knoten, kompakter Zusammenfassung und Schweregrad (`high` / `medium`).

### 4.3 Robert C. Martin Subsystem-Kopplung & Instabilität (`ComputeSubsystemMetrics`)
Für jedes erkannte Subsystem berechnet Engine v2 klassische Architektur-Metriken:
- **`Ca` (`afferentCoupling`)**: Eingehende Abhängigkeiten aus *anderen* Subsystemen (Verantwortung).
- **`Ce` (`efferentCoupling`)**: Ausgehende Abhängigkeiten in *andere* Subsysteme (Fremdabhängigkeit).
- **Instabilität $I = \frac{C_e}{C_a + C_e}$** (`0.00` = maximal stabil, `1.00` = maximal instabil).
- **Kohäsion (`cohesion`)**: Verhältnis interner Kanten zu allen Kanten des Subsystems (`internal / (internal + external)`).
- **`avgPageRank`** & **`topHub`**: Durchschnittliche Zentralität und wichtigster Knoten des Subsystems.

### 4.4 Orphan-Erkennung & Architecture Health Grade (`A–F`)
- **`DetectOrphans`**: Identifiziert potenziell verwaiste Code-Dateien ohne eingehende Referenzen, filtert dabei aber automatisch bekannte Entrypoints (`main.go`, `index.ts`, `app.routes.ts`, Configs) und Testdateien heraus.
- **Test-Verknüpfung (`testCoverageHint`)**: Prozentualer Anteil der Produktionsdateien mit einer erkannten `TESTS`-Kante.
- **Architecture Health Score (`0–100`) & Note (`A–F`)**: Gewichtete Gesamtbewertung aus Zyklenfreiheit, Hotspot-Belastung, Kopplung, Orphans und Test-Verknüpfung — ergänzt um priorisierte `ArchitectureFinding`-Hinweise (`critical`, `warning`, `info`) und **1-Klick „Architektur mit KI refactoren“** (`POST /api/workspaces/{id}/graph/ai-refactor`).

---

## 5. Git-Intelligenz: Danger-Hotspots & Temporale Kopplung

In `internal/codegraph/git_intel.go` reichert Engine v2 den statischen Code-Graphen mit der lokalen Git-Historie an:

- **Git Churn × PageRank Danger-Hotspots (`GitHotspot`)**: Kombiniert Änderungshäufigkeit (`commitCount`), Autorenanzahl (`authorCount`) und Architektur-Zentralität (`pageRank`, `degree`) zu einem normalisierten **`hotspotScore` (`0–100`)** mit Risikostufe (`critical`, `high`, `medium`). Dateien, die gleichzeitig **häufig geändert** werden *und* **zentral im Abhängigkeitsgraphen** stehen, sind die größten Bug- und Regressions-Risiken.
- **Temporale Co-Change-Kopplung (`CoChangePair` / `CO_CHANGES_WITH`)**: Erkennt Dateipaare, die überdurchschnittlich oft gemeinsam im selben Git-Commit verändert werden (`coCommits`, `confidence` `0.0–1.0`). Besonders wertvoll ist das Flag **`hasCodeEdge: false`**: Es markiert **versteckte Kopplungen** (z. B. Frontend-DTO ↔ Backend-Handler oder Config ↔ Pipeline), die im statischen Import-Graphen gar nicht sichtbar wären.

---

## 6. Blast-Radius & Live Git-Diff Impact-Analyse

`internal/codegraph/impact.go` beantwortet vor jedem Refactoring und vor jedem Commit die Frage: *„Was geht kaputt, wenn ich diese Datei oder dieses Symbol ändere?“*

- **Ziel-basierte Impact-Analyse (`AnalyzeImpact`)**: Startet an einem oder mehreren Zielen (Dateien, Knoten-IDs, Symbole oder Routen) und traversiert rückwärts durch eingehende Abhängigkeiten (`IMPORTS`, `CALLS`, `INJECTS`, `USES_TYPE`, `ROUTES_TO`, `TESTS`, `CO_CHANGES_WITH`) bis zur konfigurierbaren Hop-Tiefe (`maxHops` `1–5`, Standard `3`).
- **Live Pre-Commit Git-Diff Impact (`AnalyzeGitDiffImpact`)**: Liest automatisch `git status --porcelain` (staged, unstaged & untracked Änderungen) aus und berechnet den gesamten Blast-Radius deiner aktuellen Arbeitskopie.
- **Strukturierter `ImpactReport`**:
  - **`riskScore` (`0–100`) & `riskLevel`** (`low`, `medium`, `high`, `critical`),
  - **`directCount`** (Hop 1) vs. **`transitiveCount`** (Hop 2+),
  - **`affectedNodes`** (klassifiziert nach `direct`, `transitive`, `route`, `test`, `co_change`),
  - **`affectedRoutes`** (betroffene API-/UI-Endpunkte), **`affectedTests`** (direkt relevante Tests), **`coChangeFiles`** (vergessene Co-Change-Partner) & **`affectedSubsystems`**,
  - **`recommendedCommands`**: Sofort ausführbare, zielgerichtete Verifikationsbefehle (z. B. exakte `go test ./internal/...` oder `npm test` Kommandos).

---

## 7. Token-Budgeted Smart Context Packer (70–90 % Token-Ersparnis)

Das größte Problem bei KI-Coding-Agenten in mittleren bis großen Repositories ist Kontext-Aufblähung. Der **Smart Context Packer** (`internal/codegraph/context_packer.go`, Funktion `PackContext`) löst dieses Problem deterministisch über den Code Knowledge Graph:

1. **Multi-Signal-Relevanz-Ranking**: Bewertet jede Datei im Graph anhand von Task-Schlüsselwörtern (Smart-Tokenizer + BM25), expliziten `focusFiles`, Graph-Nachbarschaft (1–2 Hops), PageRank-Autorität, Symbol-Treffern und Co-Change-Verbindungen.
2. **Striktes Token-Budget (`500–32.000` Tokens, Standard `4.000`)**: Füllt das Kontext-Bündel gierig nach Relevanz-Dichte, bis `maxTokens` oder `maxFiles` (Standard `12`) erreicht ist — unter strikter Aussparung geschützter `.claude/`-Pfade.
3. **Smart-Excerpts statt kompletter Dateien**: Bei `includeSnippets: true` extrahiert der Packer gezielt die relevantesten Deklarationen und Zeilenbereiche rund um passende `SymbolDef`-Treffer statt blinder Volltexte. Optional schließt `includeTests: true` direkt verknüpfte Testdateien ein.
4. **Messbare Ersparnis & Fertiges Prompt-Markdown**: Das Ergebnis (`ContextPackResult`) vergleicht `estimatedTokens` mit `fullRepoTokens`, berechnet `savingsPercent` (typisch **70–90 % Token-Ersparnis**), listet `relatedRoutes`, `relatedTests` und `coChangeWarnings` auf und liefert ein sofort kopier- oder injizierbares **`promptMarkdown`**.

---

## 8. Live Background Graph Watcher Daemon & Federated Multi-Repo Graph

### Live Background Graph Watcher (`internal/codegraph/engine.go`, `watcher.go`)
Die thread-sichere **`codegraph.Engine`** hält aktive Graphen heiß im Arbeitsspeicher (**Hot In-Memory Cache**) und verhindert durch **Single-Flight-Koaleszierung** doppelte parallele Builds desselben Repositories:

- **Plattformübergreifender Watcher (`Engine.StartWatcher`)**: Läuft als leichtgewichtige Background-Goroutine im Server (Standard-Intervall `6 s`), überwacht alle konfigurierten Workspaces & Multi-Repo-Layer per schnellem Verzeichnis-Fingerprint (`FileCount`, `XorHash`, `SumHash`) — ganz ohne fragiles OS-spezifisches `inotify`-Limit.
- **Automatisches Inkrementelles Neu-Bauen & EventBus SSE**: Erkennt der Watcher geänderte Quellcodedateien, startet er automatisch einen inkrementellen `Rebuild` (dank `.zenit-graph/cache.json` typischerweise im niedrigen Millisekundenbereich), aktualisiert `.zenit-graph/graph.json` + `GRAPH_REPORT.md` und publiziert Live-Events auf den Zenit Event-Bus.
- **Steuerbar in Echtzeit**: Über die Statusleiste in `/graph` oder die REST-API lässt sich der Watcher jederzeit **pausieren / aktivieren** (`POST /api/graph/watcher/toggle`) sowie per **„Jetzt synchronisieren“** (`POST /api/workspaces/{id}/graph/watcher/sync`) sofort auslösen.

### Federated Multi-Repo Graph (`internal/codegraph/federated.go`)
Für **Multi-Repo Solutions** (z. B. `Backend + Frontend + UI-Lib + Daemon`) aggregiert `BuildFederatedGraph` die Einzelgraphen aller Layer in einer `FederatedGraphSummary`:

- **Automatische Cross-Layer Links (`CrossLayerLink`)**: Analysiert Frontend-/Client-Layer nach HTTP-Aufrufen, die auf erkannte Backend-Routen treffen, sowie nach Paket-Imports zwischen Layern (z. B. Angular-App → `@zenit-hosting/zenit-ui`) und dokumentiert jede Brücke als `fromLayer:fromNode → toLayer:toNode` (inkl. `relation` und optionaler `route`).
- **Unified Graph**: Bündelt auf Wunsch alle Layer mit Namespacing (`<layerId>:<nodeId>`) in einem einheitlichen `unified`-Gesamtgraph, der direkt im interaktiven Canvas unter `/graph` erkundet werden kann.

---

## 9. WebUI (`/graph`) im Überblick

Die Oberfläche unter **`/graph`** bündelt alle Engine-v2-Funktionen in 4 aufgeräumten Tabs:

1. **Code Knowledge Graph**:
   - **Live-Watcher & Build-Stats Strip**: Zeigt Live-Status (`Live-Watcher aktiv` / `Pausiert`), Cache-Hit-Rate (`%`), letzte Build-Dauer (`ms` + `Inkrementell`-Hinweis), Architektur-Note (`A–F`), **Watcher An/Aus**, **Jetzt synchronisieren** und bei Multi-Repo-Workspaces den **Federated Multi-Repo Drawer** (inkl. Cross-Layer Links & Unified-Canvas-Umschalter).
   - **Interaktiver Graph Canvas (`<app-graph-canvas>`)**: Zoom (Mausrad & Buttons `40 %–280 %`), Pan (Ziehen), Typ- & Kanten-Filter (`IMPORTS`, `CALLS`, `ROUTES_TO`, `TESTS`, `INJECTS`, `CO_CHANGES_WITH`), Knoten-Limit (`40`/`80`/`140`), **„Nur Nachbarschaft“**-Fokusmodus, PageRank-skalierte Knoten, God-Node-/Seed-/Impact-/Pfad-Markierungen und Live-Hover-Tooltip.
   - **Inline Node-Inspector, Graph-Abfrage, Pfad-Tracer (`A → B`), God Nodes & Subsystem-Cluster**.
2. **Architektur, Impact & Packer (`<app-graph-analytics>`)**:
   - **Architektur & Hotspots**: Health-Note `A–F`, Tarjan-Zyklen, Architektur-Findings inkl. **1-Klick „Mit KI refactoren“**, Git Churn × PageRank Danger-Hotspots, Temporale Co-Change-Kopplung, Orphans und Robert-C.-Martin-Subsystem-Tabelle.
   - **Blast-Radius & Impact**: Ziel-basierter Simulator + **1-Klick „Aktuellen Git-Diff prüfen“**, Risiko-Bewertung, betroffene Routen/Tests/Co-Changes, kopierbare Test-Befehle und direkte Canvas-Synchronisation.
   - **Smart Context Packer & Symbol-Lookup**: Token-Budget-Auswahl (`1.500`–`16.000` Tokens), Token-Ersparnis-Anzeige, kopierbares Prompt-Markdown sowie exakte Symbol-Suche mit `file:line`, Callers, Callees und Tests.
3. **Optimales AI-Repo-Setup**: AI-Readiness-Audit (`0–100 %`), Checkliste & 1-Klick nicht-destruktive Repo-Optimierung.
4. **Context-Guard & Handoff**: Live-Kontext-Druck-Monitor, Handoff-Erstellung & 1-Klick-Fortsetzen in frischer Session.

---

## 10. Alle 10 Graph MCP-Tools (33 Live-MCP-Tools gesamt)

Über `zenit-ops mcp` stehen externen AI-Agenten (**Antigravity, Claude Code, Codex, Gemini CLI, Cursor**) alle **10 Code-Graph-Tools** (4 Core + 6 neue Engine-v2-Tools) als native JSON-RPC-2.0-Tools zur Verfügung:

### 4 Core-Graph-Tools
| MCP-Tool | Zweck | Parameter |
| --- | --- | --- |
| `zenit_graph_query` | Sub-ms BM25 + PageRank Hybrid-Suche im Knowledge Graph inkl. kompaktem AI-Kontext-Snippet | `query` (erforderlich) |
| `zenit_graph_path` | Kürzester Abhängigkeits-Pfad (`A → B`) inkl. Kanten-Relationen & Konfidenz | `from`, `to` (erforderlich) |
| `zenit_graph_explain` | Vollständige Nachbarschaft (eingehend, ausgehend, Nachbarn, Symbole) eines Knotens | `node` (erforderlich) |
| `zenit_graph_report` | Strukturierter Architektur-Überblick (God Nodes, Subsysteme, Sprachen, Token-Ersparnis) | `rebuild` (optional) |

### 6 Neue Engine-v2-Tools (`v1.4.0`)
| MCP-Tool | Zweck | Parameter |
| --- | --- | --- |
| `zenit_graph_impact` | Blast-Radius für Änderungen an Dateien, Symbolen oder Routen inkl. Risiko-Score, Tests & empfohlenen Befehlen | `targets` (`string[]`, erforderlich), `maxHops` (`1–5`, optional) |
| `zenit_graph_diff_impact` | Live Pre-Commit Blast-Radius aller uncommitteten Git-Änderungen im Workspace | `maxHops` (`1–5`, optional) |
| `zenit_graph_context_pack` | Token-budgetiertes, graph-geranktes Kontext-Bündel inkl. Ersparnis (`%`) & Prompt-Markdown | `task` (erforderlich), `focusFiles`, `maxTokens` (`500–32000`), `maxFiles` (`1–40`), `includeSnippets`, `includeTests` |
| `zenit_graph_analytics` | Architektur-Gesundheit (`A–F`, `0–100`), Tarjan-Zyklen, Top-PageRank-Hubs, Subsystem-Kopplung, Findings & Orphans | `includeOrphans` (`bool`, optional) |
| `zenit_graph_symbol` | Exakte Symbol-Definitionen (`file:line`, Kind, Signatur) inkl. Owner-Knoten, Callers, Callees & Tests | `symbol` (erforderlich) |
| `zenit_graph_hotspots` | Git Churn × PageRank Danger-Hotspots und temporale Co-Change-Paare aus der lokalen Git-Historie | `limit` (`int`, optional) |

### Gesamtübersicht aller 33 nativen MCP-Tools (`v1.4.0`)
- **Code Knowledge Graph (10)**: `zenit_graph_query`, `zenit_graph_path`, `zenit_graph_explain`, `zenit_graph_report`, **`zenit_graph_impact`**, **`zenit_graph_diff_impact`**, **`zenit_graph_context_pack`**, **`zenit_graph_analytics`**, **`zenit_graph_symbol`**, **`zenit_graph_hotspots`**
- **Browser, E2E-QA & Audits (9)**: `zenit_browser_navigate`, `zenit_browser_dom`, `zenit_browser_click`, `zenit_browser_type`, `zenit_browser_eval`, `zenit_browser_screenshot`, `zenit_browser_console`, `zenit_browser_test`, `zenit_browser_audit`
- **DevStack, Worktrees & EnvVault (5)**: `zenit_service_list`, `zenit_service_logs`, `zenit_worktree_list`, `zenit_worktree_create`, `zenit_env_check`
- **API Endpoint Studio (2)**: `zenit_api_routes`, `zenit_api_request`
- **KI-Umgebungs-Architekt (2)**: `zenit_env_analyze`, `zenit_env_status`
- **Langzeit-Speicher (2)**: `zenit_memory_search`, `zenit_memory_save`
- **Task-Board (2)**: `zenit_tasks_list`, `zenit_task_update`
- **Handoff & Context-Guard (1)**: `zenit_handoff_latest`

---

## 11. REST-API-Referenz (Graph Engine v2)

| Methode & Pfad | Funktion |
| --- | --- |
| `GET /api/workspaces/{id}/graph` | Lädt (oder baut) den aktuellen Knowledge Graph inkl. `buildStats` & `analytics` (`?layer=...`) |
| `POST /api/workspaces/{id}/graph/build` | Erzwingt einen inkrementellen Graph-Rebuild und aktualisiert `.zenit-graph/` |
| `GET /api/workspaces/{id}/graph/query?q=...` | BM25 + PageRank Hybrid-Abfrage inkl. kompaktem AI-Kontext-Snippet |
| `GET /api/workspaces/{id}/graph/path?from=...&to=...` | Kürzester Abhängigkeits-Pfad zwischen zwei Knoten |
| `GET /api/workspaces/{id}/graph/explain?node=...` | Detaillierte eingehende/ausgehende Kanten & Nachbarn eines Knotens |
| `GET /api/workspaces/{id}/graph/analytics` | Vollständige `GraphAnalytics` (Note `A–F`, Zyklen, Hotspots, Co-Changes, Subsysteme, Orphans) |
| `POST /api/workspaces/{id}/graph/impact` | Blast-Radius-Analyse (`targets` oder `useGitDiff: true`, `maxHops`, optional `layer`) |
| `POST /api/workspaces/{id}/graph/context-pack` | Token-budgetiertes Smart Context Packing (`task`, `focusFiles`, `maxTokens`, `includeSnippets`, `includeTests`) |
| `GET /api/workspaces/{id}/graph/symbol?q=...` | Exaktes Symbol-Lookup inkl. Definitionen, Callers, Callees & Tests |
| `GET /api/workspaces/{id}/graph/federated` | Aggregierter Federated Multi-Repo Graph inkl. `crossLayerLinks` & `unified`-Graph |
| `POST /api/workspaces/{id}/graph/ai-refactor` | Startet einen KI-Refactoring-Job in `/mission-control` auf Basis der Architektur-Findings |
| `GET /api/graph/watcher/status` | Live-Status des Background Graph Watchers (Repos, Auto-Builds, Cache-Hit-Rate, Laufzeit) |
| `POST /api/graph/watcher/toggle` | Aktiviert oder pausiert den Background Graph Watcher (`{ "enabled": true\|false }`) |
| `POST /api/workspaces/{id}/graph/watcher/sync` | Löst sofort eine inkrementelle Synchronisation des Workspace-Graphen aus |

---

## 12. CLI-Referenz (`graph`, `graph-impact`, `graph-health`, `graph-pack`)

Alle Kernfunktionen der Graph Engine v2 stehen direkt im Terminal, in CI-Pipelines und für Git-Hooks bereit:

```bash
# 1. Knowledge Graph lokal bauen / aktualisieren (inkrementell via .zenit-graph/cache.json)
zenit-ops graph /pfad/zum/repo
zenit-ops graph /pfad/zum/repo --quiet            # ideal für .git/hooks/post-commit

# 2. Blast-Radius für gezielte Dateien/Symbole oder den aktuellen Git-Diff prüfen
zenit-ops graph-impact /pfad/zum/repo --target internal/server/auth.go --hops 3
zenit-ops graph-impact /pfad/zum/repo --diff --hops 3

# 3. Architektur-Gesundheit (Note A–F, Tarjan-Zyklen, Hotspots, Co-Changes, Kopplung, Orphans)
zenit-ops graph-health /pfad/zum/repo
zenit-ops graph-health /pfad/zum/repo --refresh

# 4. Token-budgetiertes Kontext-Bündel für einen KI-Prompt packen (70–90 % Ersparnis)
zenit-ops graph-pack /pfad/zum/repo \
  --task "Refactor Auth Middleware für Multi-Repo Tokens" \
  --tokens 4000 \
  --snippets \
  --tests
```
