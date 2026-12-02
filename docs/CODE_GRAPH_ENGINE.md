# Code Knowledge Graph Engine v5+ Architektur-Guide (`v1.14.0`)

Mit der vollständig lokal laufenden **Code Knowledge Graph Engine (`internal/codegraph`)** bietet **Zenit Ops (`v1.14.0`)** neben der **Autonomous Background Pipeline**, dem token-budgetierten **Agent Brief** und voller Integration in den generischen **`.agent/`- & `.agentignore`-Standard** jetzt auch den **API-Verbindungen-Explorer (`/graph?tab=api`)**, **Cross-Workspace Multi-Projekt-Graphen (`/graph?tab=multi-project`)**, tiefgehende **Go/TypeScript/Python/Rust-Parser-Upgrades** sowie einen **~4× schnelleren Multi-Core-Similarity- & Clone-Scanner** (**0 LLM-Calls**, keine Python- oder externen Abhängigkeiten). Auf Basis des inkrementell gecachten v2-/v3-/v4-/v5-Fundaments (AST-/Multi-Language-Analyse, Git-Historien-Intelligenz, PageRank, Tarjan SCC, Blast-Radius, Smart Context Packer mit **70–90 % Token-Ersparnis**, emergente Communities mit Modularity $Q$, deklarative Architektur-Guardrails in `.agent/arch-rules.json`, zeitlicher Verlauf/Drift in `.zenit-graph/history.jsonl`, K-Hop Subgraph- & Mermaid/DOT/Markdown-Export, Hot `GraphIndex` `<0,1 ms`, GQL-Lite inkl. 8 Presets, Frontend↔Backend API Contract Drift Radar, Zero-LLM 5-Phasen-Planer, Multi-Path Call-Chain Tracer, Semantische Code-Ähnlichkeit & Clone-Radar, In-Memory Git-Ref Architektur-Diff, Symbol-Level Refactor-Vorschau, Graph-to-Memory Auto-Learning, Live Performance Benchmark & Federated Multi-Repo) orchestriert die **Autonomous Background Pipeline** bei jedem Background-Sweep vollautomatisch: **Auto-Duplicate Clone Alerts**, **Auto-History-Snapshots** (`.zenit-graph/history.jsonl`), **Auto-Refresh von `.zenit-graph/agent-brief.md`** (~500–800 Tokens Sofort-Onboarding für AI-Agenten) und **automatisches idempotentes Graph-to-Memory LTM-Learning** (`source: "codegraph-auto"` nach `.agent/memory.md`). Der native MCP-Server bietet in `v1.14.0` **75 Live-Tools** (**27 Code-Graph-Tools** inkl. `zenit_graph_api_connections` & `zenit_graph_federated`).

```text
  ┌─────────────────────────────────────────────────────────────────────────────────┐
  │                    ZENIT OPS v1.14.0 — CODE GRAPH ENGINE v5+                    │
  │                                                                                 │
  │  1. Multi-Core Parser   → Go/TS/Py/Rust Deep-AST + SHA-256/mtime Cache v3       │
  │  2. Deep Call-Graph     → CALLS, IMPORTS, INJECTS (Angular DI), USES_TYPE, TEST │
  │  3. Hot GraphIndex      → Persistent <0,1 ms Index + Startup Pre-Warm (bgCtx)   │
  │  4. Graph Analytics     → PageRank, Tarjan SCC Zyklen, Ca/Ce/I, Orphans, A–F    │
  │  5. Git-Intelligenz     → Churn × PageRank Hotspots & Co-Change Coupling        │
  │  6. Impact & Packer     → Blast-Radius / Git-Diff Impact & Smart Context Packer │
  │  7. Communities & Guard → LPAm Modularity Q, Misplaced Files & .agent/arch-rules│
  │  8. History & Export    → .zenit-graph/history.jsonl Drift · K-Hop · Mermaid/DOT│
  │  9. GQL & API-Connect   → GQL-Lite (µs, 8 Presets) & 3-Tier API-Flow/Drift      │
  │ 10. Multi-Projekt Graph → Cross-Workspace Matrix, Unified Health & Cross-Impact │
  │ 11. Planner & Chains    → Zero-LLM 5-Phasen-Planer & Multi-Path Call-Chains     │
  │ 12. 4x Similarity & Diff→ Multi-Core TF-IDF+5-Gramm & In-Memory Git Arch Diff   │
  │ 13. Autonomous Pipeline → Auto-Clones, Auto-History, agent-brief.md & Auto-LTM  │
  │ 14. Interfaces          → /graph UI (9 Tabs) · 27 Graph MCPs (75 ges.) · 16 CLIs│
  └─────────────────────────────────────────────────────────────────────────────────┘
```

> **Generischer `.agent/`-Standard & Sicherheits-/Geheimnisschutz (`.env`, `.git/`):** Die gesamte Graph Engine (Parser, inkrementeller Cache, Background Watcher, Startup Pre-Warm, Autonomous Background Pipeline inkl. Auto-Duplicate-Alerts, Auto-History, Auto-`agent-brief.md` & Auto-LTM-Learning, GQL-Lite, API-Verbindungen-Explorer, Multi-Projekt-Graph, Contract-Drift-Radar, Task-Planer, Call-Chain-Tracer, Semantic Similarity & Clone-Radar, In-Memory Git-Ref Architektur-Diff, Symbol-Refactor-Preview, Graph-to-Memory Auto-Learning, Live Performance Benchmark, Agent Brief, Context Packer, Community-Detector, Architektur-Guardrails, History-Tracker, Diagramm-Exporter, Federated Builder, REST-API, MCP-Tools und CLI) respektiert `.agentignore` sowie den Schutz sensibler System- & Geheimnispfade (`.env`, `.git/`). Eigene Artefakte landen ausschließlich in `.zenit-graph/` (`graph.json`, `GRAPH_REPORT.md`, `cache.json`, `history.jsonl`, `intel_digest.json`, `agent-brief.md`) sowie unter `.agent/` (`.agent/arch-rules.json`, `.agent/memory.md`).

---

## 1. Multi-Core Parallel Incremental Parser & SHA-256/mtime Cache

Der Parser (`internal/codegraph/parser.go`, `cache.go`) skaliert automatisch über alle verfügbaren CPU-Kerne (`workersUsed`) und vermeidet redundantes Neu-Parsen unveränderter Dateien durch einen zweistufigen, atomar geschriebenen Parse-Cache unter **`.zenit-graph/cache.json`** (Schema-Version **`3`** ab `v1.14.0`):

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

### Multi-Language Parser-Upgrades (`v1.14.0`)
In `v1.14.0` wurden alle vier Hauptsprach-Parser sowie die Import-/Call-Auflösung (`parser.go`, `graph.go`, `callgraph.go`) deutlich vertieft:
- **Go (Multi-Modul & Typ-Auflösung)**: Entdeckt neben dem Root-`go.mod` auch `go.work`-`use`-Direktiven und verschachtelte `go.mod`-Module. Analysiert Receiver-, Parameter-, Struct-Field-, Konstruktor- (`NewServer()`), Multi-Value- und Generic-Typen (`unwrapGoGenericExpr`), löst Cross-File-Struct-Feld-Aufrufe (`s.store.ListOrders()`) über zusammengeführte Paket-Import-Aliase auf und verbindet Routen-Registrierungen direkt mit den Handler-Dateien.
- **TypeScript / JavaScript (`tsconfig.json` & Backend-Routen)**: Liest `tsconfig.json` / `jsconfig.json` rekursiv inkl. `extends`, JSONC-Kommentar-/Trailing-Comma-Stripping, `compilerOptions.paths` und `baseUrl` (tiefste verschachtelte Config gewinnt). Erkennt Backend-HTTP-Routen für **NestJS** (`@Controller` + `@Get`/`@Post`/`@Put`/`@Patch`/`@Delete`/`@Options`/`@Head`/`@All`), **Express**, **Fastify** (inkl. `fastify.route({ method, url, handler })` & `router.route().get().post()`) und **Hono** sowie Non-`/api/`-Frontend-Aufrufe (`/v1/`, `/v2/`, `/graphql`, `/auth/`, `/ws`, `/health`).
- **Python**: Unterstützt mehrzeilige `from pkg import (...)`-Blöcke, relative Imports mit Parent-Modul-Fallback (`pkg.py` / `pkg/__init__.py`), typische `src/`-Projektlayouts sowie automatische Handler-Zuordnung für FastAPI- und Flask-Routen-Dekoratoren.
- **Rust**: Löst gruppierte `use a::b::{X, Y as Z, self}`-Imports auf (unter Ausblendung von `std`/`core`/`alloc`), unterstützt Rust-2018-`super::`-Semantik (`foo.rs` vs. `foo/mod.rs`) und löst Cargo-Workspace-Cross-Crate-Imports (`crates/<crate>/src/...`) auf.
- **UTF-8-sichere Binärdatei-Erkennung**: Vermeidet Fehlklassifizierungen von Quellcodedateien mit Umlauten oder Multi-Byte-UTF-8-Zeichen an der 8-KB-Stichprobengrenze.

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
2. **Striktes Token-Budget (`500–32.000` Tokens, Standard `4.000`)**: Füllt das Kontext-Bündel gierig nach Relevanz-Dichte, bis `maxTokens` oder `maxFiles` (Standard `12`) erreicht ist — unter strikter Aussparung geschützter Pfade (`.env`, `.git/`) und `.agentignore`-Einträge.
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

## 9. Emergente Community-Detection & Misplaced File Detector (`v1.5.0`)

Während Ordner- und Paketstrukturen die *geplante* Architektur abbilden, deckt **`DetectCommunities`** (`internal/codegraph/communities.go`) die *tatsächlich gewachsene* Architektur direkt aus dem Abhängigkeitsgraphen auf:

- **Weighted Label Propagation (modularity-guided LPAm)**: Gruppiert Code-, Datei-, Paket- und Routen-Knoten deterministisch (sortierte Knotenreihenfolge, bis zu `25` Iterationen) anhand gewichteter Kanten in emergente `GraphCommunity`-Cluster — inklusive `dominantSubsystem`, `nodeCount`, `internalEdges`, `externalEdges`, **Kohäsion (`cohesion`)** und `topNodes`.
- **Newman-Girvan Modularity $Q$ (`-0.5` bis `1.0`)**: Objektive Kennzahl dafür, wie sauber die Codebasis in lose gekoppelte Module zerfällt ($Q \ge 0{,}45$ = stark modularisiert, $Q \ge 0{,}25$ = solide Cluster-Struktur, $Q \le 0$ = hohe Querkopplung).
- **Bridge Nodes (`bridgeNodes`)**: Identifiziert bis zu `12` strukturelle Brückenknoten, die Verbindungen zwischen mehreren Communities vermitteln — ideale Ansatzpunkte für saubere Interfaces oder Entkopplung.
- **Misplaced File Detector (`misplacedFiles`)**: Meldet Dateien, deren aktuelles Verzeichnis/Subsystem (`currentSubsystem`) vom dominanten Subsystem der Community abweicht, in der mindestens **`65 %`** ihrer Abhängigkeiten liegen (`externalAffinity >= 0.65`, mind. `2` Kanten) — inklusive konkretem `suggestedSubsystem` und nachvollziehbarer Begründung.

---

## 10. Deklarative Architektur-Guardrails & CI `--strict` Gate (`v1.5.0`)

Mit **`internal/codegraph/arch_guard.go`** prüft Zenit Ops verbindliche Architektur-Grenzen und Qualitäts-Schwellenwerte deterministisch gegen den Code Knowledge Graph — lokal in `/graph`, per MCP-Tool (`zenit_graph_arch_check`) und als CI-Gate per CLI (`zenit-ops graph-guard --strict`):

- **Regelquelle (`.agent/arch-rules.json` vs. Smart-Defaults)**: Regeln werden im Schema-Version-`1`-JSON unter **`.agent/arch-rules.json`** gespeichert (sensible Pfade wie `.env` & `.git/` bleiben strikt geschützt). Fehlt die Datei, greift automatisch **`DefaultArchRules(g)`** mit projektspezifischen Smart-Defaults (u. a. `no-circular-deps`, `max-file-fan-out`, `max-file-complexity` sowie erkannte Layer-Grenzen wie `internal/config/** → internal/server/**` oder `frontend/src/app/core/** → frontend/src/app/features/**`).
- **5 deklarative Regel-Typen (`kind`)**:

| Regel-Typ (`kind`) | Funktion | Typische Parameter |
| --- | --- | --- |
| `forbid_edge` | Verbietet strukturelle Kanten (`IMPORTS`, `CALLS`, `INJECTS`, `USES_TYPE`, `REFERENCES` oder gefilterte `relations`) zwischen Quell- und Ziel-Muster | `fromPattern`, `toPattern`, optional `relations` |
| `max_cycles` | Begrenzt zirkuläre Abhängigkeiten (Tarjan SCC) im Graph | `threshold` (z. B. `0`) |
| `max_fan_out` | Begrenzt den maximalen ausgehenden Fan-Out pro Datei | `threshold` (Standard `35`), optional `fromPattern` |
| `max_complexity` | Begrenzt die zyklomatische Komplexität einzelner Dateien | `threshold` (Standard `80`), optional `fromPattern` |
| `require_tests` | Fordert eine erkannte `TESTS`-Kante für passende Produktionsmodule | `fromPattern` (Scope-Muster) |

- **Compliance-Bewertung & CI-Gate**: `EvaluateArchRules` liefert `complianceScore` (`0–100`), Note (`A–F`), `passed` (`true` bei `0` kritischen Verstößen), `criticalCount`, `warningCount` sowie konkrete `ArchViolation`-Einträge (`from`, `to`, `relation`, `message`, `suggestion`). Mit **`zenit-ops graph-guard --strict`** bricht eine CI-Pipeline automatisch mit **Exit-Code `1`** ab, sobald ein kritischer Regelverstoß vorliegt; **`--init`** erzeugt `.agent/arch-rules.json` aus den Smart-Defaults.

---

## 11. Zeitlicher Architektur-Verlauf & Drift-Diff (`v1.5.0`)

`internal/codegraph/history.go` macht Architektur-Qualität über die Zeit messbar und warnt frühzeitig vor schleichendem Architektur-Drift:

- **Leichtgewichtige JSONL-Checkpoints (`.zenit-graph/history.jsonl`)**: Jeder `GraphHistoryPoint` protokolliert Zeitstempel, Git-`headSha` (8-stellig) & `branch`, `fileCount`, `nodeCount`, `edgeCount`, `subsystemCount`, `healthScore`/`healthGrade`, `cycleCount`, `orphanCount`, `hotspotCount`, `testCoverageHint`, `modularity`, `violationCount`, `buildMs`, `cacheHitRate` sowie die `topHubIds` (Ringpuffer bis max. `100` Checkpoints, thread-sicher pro Repo).
- **Automatische Erfassung**: Checkpoints werden automatisch bei `Engine.Rebuild`, `Engine.PreWarmWorkspaces`, `GET /api/workspaces/{id}/graph/history`, `zenit_graph_history` sowie `zenit-ops graph-history` geschrieben.
- **Drift-Diff (`GraphHistoryDelta`)**: Vergleicht den aktuellen Stand mit der Baseline und berechnet `healthDelta`, `cyclesDelta`, `filesDelta`, `nodesDelta`, `edgesDelta`, `orphansDelta`, `violationsDelta`, neu entstandene Architektur-Hubs (`newHubs`) sowie den Gesamttrend (**`improving`**, **`stable`** oder **`degrading`**).

---

## 12. K-Hop Subgraph-Extraktor & Diagramm-Export (`v1.5.0`)

### K-Hop Subgraph-Extraktor (`internal/codegraph/subgraph.go`)
`ExtractSubgraph` extrahiert per Level-by-Level-BFS eine fokussierte K-Hop-Umgebung rund um einen oder mehrere Startknoten (`seeds`):
- **Richtungen (`direction`)**: `both` (Standard), `callers` (nur eingehende Aufrufer/Nutzer) oder `callees` (nur ausgehende Abhängigkeiten).
- **Grenzen & Filter**: Konfigurierbare Hop-Tiefe (`maxHops` `1–4`, Standard `2`), Knoten-Deckel (`maxNodes` `5–120`, Standard `40`, priorisiert nach PageRank/Grad) und optionaler `relations`-Filter.
- **Sofort verwertbare Struktur**: Berechnet `entryPoints` (Knoten ohne interne Vorgänger), `leafNodes` (Knoten ohne interne Nachfolger) und generiert direkt ein eingebettetes **`mermaid`**-Diagramm samt deutscher Zusammenfassung.

### Diagramm- & Digest-Export (`internal/codegraph/export.go`)
`ExportGraph` rendert den gesamten Code Knowledge Graph, ein einzelnes Subsystem (`subsystem`) oder eine fokussierte K-Hop-Umgebung (`focus`) in drei Formaten:
- **`mermaid`**: Sauberes `flowchart LR` mit optionalen `subgraph`-Clustern — direkt einbettbar in GitHub, GitLab, Notion oder PR-Beschreibungen.
- **`dot`**: Standardkonformes **Graphviz DOT** (`digraph ZenitCodeGraph`) für SVG/PNG-Rendering in Dokumentations-Pipelines.
- **`markdown`**: Kompakter, KI-fertiger **Markdown Architecture Digest** inkl. Kennzahlen, Top-Hubs, emergenten Communities und Schlüsselkanten.
- **Cluster-Modi (`clusterBy`)**: `subsystem` (Standard), `community` (emergente LPAm-Cluster) oder `none`.

---

## 13. Persistent Hot `GraphIndex` (<0,1 ms Queries) & Startup Pre-Warm (`v1.5.0`)

In `internal/codegraph/engine_bg.go` eliminiert Graph Engine v3 Kaltstart-Latenzen und wiederholtes Index-Aufbauen vollständig:

- **Persistent Hot `GraphIndex` (`Engine.GetIndexed`)**: Speichert den gebauten `*GraphIndex` pro `(*Engine, canonicalRoot)` in einem lock-freien `sync.Map`-Cache (`engineIndexCache`) und validiert Cache-Hits über Graph-Instanz, `GeneratedAt`, `NodeCount` und `EdgeCount`. Alle wiederholten Abfragen (`SearchBM25`, `LookupSymbol`, `ShortestPath`, `ExtractSubgraph`) laufen dadurch in **< 0,1 ms** ohne Re-Indexing — bei jedem `Rebuild` wird der Index automatisch frisch aufgebaut.
- **Background Startup Pre-Warm (`Engine.PreWarmWorkspaces`)**: Beim Start von `zenit-ops` läuft `go graphEngine.PreWarmWorkspaces(bgCtx)` automatisch im Hintergrund (respektiert `ctx`-Abbruch), lädt und indiziert alle aktiven Workspaces & Multi-Repo-Layer via `GetIndexed`, sichert pro Repo einen initialen History-Checkpoint in `.zenit-graph/history.jsonl` und publiziert eine kompakte Zusammenfassung (Anzahl Repos, Knoten, Kanten, Dauer in `ms`) auf den Zenit Event-Bus.

---

## 14. GQL-Lite Structured Graph Query Language (`v1.6.0`)

Mit **`ExecuteGQL`** (`internal/codegraph/gql.go`) bietet Graph Engine v4 eine kompakte, strukturierte Abfragesprache direkt über den speicherresidenten Hot `GraphIndex` — ausgeführt in **Mikrosekunden (`durationUs`, µs)** ganz ohne externe Datenbank oder LLM-Aufruf:

### Syntax, Operatoren & Sortierung
Jede GQL-Abfrage kombiniert beliebig viele Leerzeichen-getrennte Filterterme per logischem **UND** (Negation über führendes `!`):

| Kategorie | Filter / Operatoren | Beispiele |
| --- | --- | --- |
| **Metadaten** | `kind:`, `language:`/`lang:`, `subsystem:`/`sub:` (CSV & Wildcards `*`) | `kind:file lang:go,ts subsystem:internal/*` |
| **Numerische Metriken** | `degree:`, `indegree:`/`in_degree:`, `outdegree:`/`out_degree:`, `complexity:`, `commits:`/`churn:`, `pagerank:` mit `=`, `!=`, `>`, `>=`, `<`, `<=` | `degree:>4 complexity:>=35 commits:>3 pagerank:>0.02` |
| **Relationen & Nachbarschaft** | `has:<REL>`, `!has:<REL>`, `calls:<target>`, `called_by:<target>`, `imports:<target>`, `imported_by:<target>`, `co_changes_with:<target>` | `!has:TESTS`, `kind:route !called_by:*`, `imports:config` |
| **Graph-Intelligenz-Flags** | `cycle:true\|false`, `orphan:true\|false`, `test:true\|false`, `hotspot:critical\|high\|medium` | `cycle:true`, `orphan:true`, `hotspot:critical` |
| **Sortierung & Limit** | `sort:pagerank\|degree\|indegree\|outdegree\|complexity\|churn\|name`, `limit:<1–150>` (Standard `30`), plus Freitext-Terme | `sort:pagerank limit:20` |

### 8 Kuratierte Schnell-Presets (`DefaultGQLPresets`)
- **`untested-hotspots`** (`quality`): `kind:file !has:TESTS degree:>4 sort:pagerank limit:20` — zentrale ungetestete Dateien
- **`unused-routes`** (`security`): `kind:route !called_by:* limit:30` — Backend-Routen ohne erkannten Frontend-Aufruf
- **`complex-files`** (`quality`): `kind:file complexity:>35 sort:complexity limit:20` — Komplexitäts-Ausreißer
- **`top-pagerank`** (`navigation`): `kind:file sort:pagerank limit:15` — wichtigste PageRank-Hubs
- **`cycle-nodes`** (`architecture`): `cycle:true sort:degree limit:30` — Knoten in Tarjan-SCC-Zyklen
- **`churn-hotspots`** (`quality`): `commits:>3 degree:>5 sort:churn limit:20` — High-Churn × High-Degree Risikodateien
- **`orphans`** (`architecture`): `orphan:true sort:outdegree limit:30` — potenziell verwaiste Dateien
- **`api-callers`** (`navigation`): `has:CALLS kind:file sort:outdegree limit:25` — stark vernetzte Aufrufer-Module

Das Ergebnis (`GQLResult`) liefert neben `nodes`, `totalMatch`, `parsedTerms`, `sortBy` und `durationUs` auch alle **induzierten Kanten (`edges`)** zwischen den Treffern für direkte Canvas-Visualisierung.

---

## 15. Frontend↔Backend API Contract Drift Radar (`v1.6.0`)

`AnalyzeContractDrift` (`internal/codegraph/contract_drift.go`) verhindert stumm brechende Full-Stack-APIs deterministisch aus dem Code Knowledge Graph:

- **Statische Vollabdeckung**: Extrahiert Backend-HTTP-Routen (`route`-Knoten inkl. HTTP-Methode, Pfadparametern und Handler-Datei/Zeile) und gleicht sie gegen alle Frontend-TS/JS-API-Aufrufe (`http.*`, `axios.*`, `api.*`, `fetch('/api/...')`, Template-Literals mit `${...}`) ab — geschützte System-/Geheimnispfade (`.env`, `.git/`) und `.agentignore`-Einträge werden strikt ignoriert.
- **Präzise Drift-Klassifikation (`ContractDriftReport`)**:
  - **`brokenCalls` (`broken_frontend_call`)**: Defekte Frontend-API-Aufrufe, für die kein passender Backend-Handler existiert (häufigste Ursache für 404/405-Regressionen).
  - **`unusedRoutes` (`unused_backend_route`)**: Erkannte Backend-Routen ohne referenzierenden Frontend-Aufruf (Dead-API-Kandidaten oder reine CLI-/Webhook-Endpunkte).
  - **`matchedContracts` (`matched`)**: Verifizierte 1:1-Zuordnungen (`Frontend-Datei` ↔ `Methode + Route` ↔ `Backend-Datei:Zeile + Handler`).
- **Contract Coverage & Health Grade**: Berechnet **`coveragePercent` (`0–100 %`)** sowie **`healthGrade` (`A–F`)** und unterstützt per `zenit-ops graph-contracts --strict` den direkten Einsatz als CI-Gate (Exit-Code `1` bei defekten Frontend-Aufrufen).

---

## 16. Zero-LLM Graph-Powered Implementation & Test Planner (`v1.6.0`)

`PlanTaskFromGraph` (`internal/codegraph/task_planner.go`) erzeugt vor dem ersten Prompt oder Code-Edit einen deterministischen, **abhängigkeitsgeordneten Ausführungs- und Testplan** — mit **0 LLM-Calls**:

- **Kombinierte Graph-Signale**: Verbindet `PackContext` (BM25 + PageRank + Symbol-Relevanz + `focusFiles`) mit `AnalyzeImpact` (Blast-Radius, Hotspots, God Nodes & Co-Change-Kopplung) und ordnet die gewählten Schritte (`maxSteps` `3–20`, Standard `10`) topologisch über **5 feste Implementierungsphasen**:
  1. **`types_contracts`** — Typen, Modelle, Schemas & API-Contracts
  2. **`backend_domain`** — Kernlogik, Services & Engine-Pakete
  3. **`backend_api`** — HTTP-Handler, Router & MCP-/CLI-Schnittstellen
  4. **`frontend_ui`** — Frontend-Services, Komponenten & State
  5. **`verification`** — Unit-/Integrationstests & abschließende Verifikation
- **Handlungsfähiger Output (`TaskExecutionPlan`)**: Jeder `TaskPlanStep` enthält `order`, `phase`, `file`, `subsystem`, `action`, `reason`, Risikoeinstufung (`low` / `medium` / `high`) und `keySymbols`. Ergänzt wird der Plan durch Gesamt-`riskScore`/`riskLevel`, `affectedRoutes`, `affectedTests`, eine **`coChangeChecklist`** (Dateien, die historisch mitgeändert werden), sofort ausführbare **`recommendedCommands`** sowie fertiges **`planMarkdown`** zum direkten Einfügen in Prompts oder Tickets.

---

## 17. Multi-Path Call-Chain Tracer (`v1.6.0`)

`TraceCallChains` (`internal/codegraph/callchain.go`) erweitert die einfache Kürzeste-Pfad-Suche um echte **Multi-Path-Aufrufketten-Analyse** zwischen beliebigen Dateien, Symbolen, Paketen oder Routen:

- **Bis zu 5 distinkte zyklenfreie Pfade**: Findet bis zu `maxPaths` (`1–5`, Standard `3`) alternative, zyklenfreie Pfade bis `maxHops` (`1–10`, Standard `6`) über den Hot `GraphIndex`.
- **Struktur-Priorisierung mit Fallback**: Bevorzugt gerichtete Strukturkanten in der Prioritätsreihenfolge `CALLS` → `ROUTES_TO` → `INJECTS` → `IMPORTS` → `USES_TYPE` → `REFERENCES` → `DEFINES`; existiert kein rein gerichteter Pfad, fällt der Tracer automatisch auf ungerichtete Architektur-Verbindungen zurück (`directed: false`).
- **Mermaid & Canvas-Integration**: Liefert pro Pfad alle Zwischenknoten, Kanten-Relationen und eine kompakte Zusammenfassung sowie ein direkt kopier- und herunterladbares **Mermaid-Flowchart (`flowchart LR`, `.mmd`)**.

---

## 18. Autonomous Background Pipeline & Graph Intelligence Sweep Daemon

In `internal/codegraph/bg_intel.go` arbeitet die Graph Engine proaktiv im Hintergrund, sodass Architektur-Probleme, Clone-Risiken, Drift-Verläufe, Agent-Orientierung und Langzeit-Speicher bereits aktuell sind, bevor ein Agent oder Entwickler danach fragt:

- **Leerlauf-freier Background-Loop (`Engine.StartBackgroundIntelLoop`)**: Läuft als abbrechbare Background-Goroutine im Server (Standard-Intervall `60 s`) über alle aktiven Workspaces & Layer aus `collectWatchTargets()`. Ein Sweep wird nur ausgelöst, wenn sich der Graph-Zeitstempel (`GeneratedAt`) seit dem letzten Durchlauf geändert hat — **0 % verschwendete CPU im Leerlauf**.
- **Einheitlicher Intel-Digest (`.zenit-graph/intel_digest.json`)**: `Engine.RunBackgroundIntelSweep` bündelt Architektur-Health (`A–F`), Community-Modularity $Q$, Guardrail-Compliance (`%`), API-Contract-Coverage (`%`), History-Drift der letzten Checkpoints und bis zu `10` **ungetestete zentrale Hotspots (`untestedHotspots`)** im Arbeitsspeicher (**O(1)-Lookup** via `Engine.GetBackgroundIntel`) und persistiert das Ergebnis atomar nach **`.zenit-graph/intel_digest.json`** (mit Schutz sensibler System-/Geheimnispfade).
- **Proaktive Alerts (`BackgroundAlert`)**: Meldet automatisch priorisierte Warnungen (`critical`, `warning`, `info`) für die Kategorien **`cycle`**, **`contract_drift`**, **`untested_hotspot`**, **`guardrail`**, **`health_drop`** und **`duplicate_clone`** — kritische Alerts werden zusätzlich live auf den Zenit Event-Bus publiziert.
- **4-stufige Autonomous Background Pipeline**: Bei jedem ausgelösten Background-Sweep automatisiert die Engine zusätzlich vier zentrale Hygiene- & Agent-Onboarding-Schritte (allesamt mit **0 LLM-Calls**):
  1. **Auto-Duplicate Clone Alerts**: Führt den pure-Go Duplikat-/Clone-Scanner (`DetectDuplicates`) im Sweep aus und erzeugt automatisch proaktive Clone-Alerts bei neu erkannten Near-Duplicate-/Copy-Paste-Paaren.
  2. **Auto-History-Snapshots**: Schreibt automatisch einen konsistenten Architektur-Checkpoint in **`.zenit-graph/history.jsonl`**, damit Drift-Trends und Health-Regressionen lückenlos über die Zeit verfolgt werden.
  3. **Auto-Refresh von `.zenit-graph/agent-brief.md`**: Generiert und aktualisiert atomar den kompakten, token-budgetierten Agent-Orientierungs-Brief (~500–800 Tokens), sodass jeder neue KI-Agent beim Start sofort aktuelle Architektur-Fakten vorfindet.
  4. **Automatisches idempotentes Graph-to-Memory LTM-Learning**: Synchronisiert strukturelle Erkenntnisse (God Nodes, Subsystem-Kopplung, API-Contracts, Hotspots/Testlücken, Zyklen & Guardrails) vollautomatisch und **100 % idempotent** (`source: "codegraph-auto"`) in den Workspace-Langzeit-Speicher (`internal/memory/Store` + `.agent/memory.md`).

---

## 19. Semantische Code-Ähnlichkeit & Clone-Radar (`v1.7.0`, **4× Speedup in `v1.14.0`**)

Mit **`internal/codegraph/similarity.go`** (`FindSimilarFiles`, `DetectDuplicates`) erkennt Graph Engine v5 semantisch verwandte Module und Copy-Paste-/Near-Duplicate-Code-Clones vollständig in **pure Go** — mit **0 LLM-Calls** und ohne externe Embeddings oder Python-Abhängigkeiten:

- **~4× schneller durch Multi-Core-Vorverarbeitung & sprachbewusstes Comment-Stripping (`v1.14.0`)**:
  - **Paralleler Worker-Pool (`GOMAXPROCS`)**: Dateilesen, Zeilenzählen und Kommentar-Entfernung laufen parallel über alle CPU-Kerne (`buildSimilarityCorpus`), bevor die deterministische Feature-Extraktion startet.
  - **Sprachbewusstes Comment-Stripping (`similarityStripCommentsForLang`)**: `#`-Kommentare werden gezielt nur für Python, Shell, YAML und TOML entfernt — dadurch werden JS/TS-Private-Fields (`this.#field`), Rust-Attribute (`#[derive(...)]`) und C/C++-Präprozessor-Direktiven (`#include`) niemals fälschlich als Kommentar abgeschnitten.
- **Hybrides TF-IDF + 5-Gramm FNV-1a Token-Shingling**:
  - Zerlegt jede Quelldatei (bis `512 KB`, unter Beachtung von `.agentignore` & geschützten Pfaden) per Code-bewusstem Tokenizer (camelCase-/snake_case-Split, gefilterte Sprach-Stoppwörter) in normalisierte Token-Sequenzen.
  - Berechnet sowohl **TF-IDF-Kosinus-Ähnlichkeit** (semantische/lexikalische Verwandtschaft) als auch **5-Gramm FNV-1a Token-Shingle-Jaccard-Ähnlichkeit** (strukturelle Code-Abfolgen & Copy-Paste-Blöcke).
- **Inverted-Index Upper-Bound Pruning**: Beim Workspace-weiten Clone-Scan (`DetectDuplicates`) baut die Engine einen invertierten Index über die **Top-20-IDF-Tokens** pro Datei (Posting-Listen gedeckelt auf `128` Dokumente) sowie 5-Gramm-Shingles und verwirft chancenlose Dateipaare über obere Schranken, bevor exakte Paar-Scores berechnet werden.
- **Zwei Modi für Analyse & Hygiene**:
  - **`FindSimilarFiles`**: Liefert für eine Zieldatei die Top-N nächsten Nachbarn (`SimilarFileMatch`: `similarityPct`, `sharedShingles`, `sharedTokens`, `lineCount`, `subsystem`, `reason`) — ideal zum Auffinden bestehender Patterns vor dem Schreiben neuen Codes.
  - **`DetectDuplicates`**: Scannt alle nicht-trivialen Dateien (`>= 15` Zeilen, `>= 20` Tokens) oberhalb eines konfigurierbaren Schwellenwerts (`minSimilarity`, Standard `0.50`) und meldet priorisierte `DuplicatePair`-Funde (`severity`: `high` / `medium` / `low`) inklusive konkreter Refactoring-Empfehlung (`suggestion`).

---

## 20. Git-Ref Architektur-Diff (`v1.7.0`)

`ComputeGitArchDiff` (`internal/codegraph/git_diff_arch.go`) vergleicht den aktuellen Workspace auf Architekturebene gegen **jede beliebige Git-Referenz** (`HEAD~1`, `HEAD~5`, `main`, Release-Tags wie `v1.8.0` oder Commit-SHAs) — **100 % in-memory und ohne Working-Tree-Checkout**:

- **Zero-Touch In-Memory-Vergleich (`git show <ref>:<file>`)**: Liest historische Dateistände direkt aus der Git-Objektdatenbank (`git show <ref>:<file>`), parst sie mit demselben AST-/Multi-Language-Parser im Arbeitsspeicher und fasst die Arbeitskopie niemals an (inkl. strikter Ref-Validierung und Pfadschutz).
- **Strukturelle Datei-Deltas (`ArchDiffFileDelta`)**: Meldet für jede hinzugefügte, geänderte oder gelöschte Datei (`added` / `modified` / `deleted`) exakte **Symbol-Deltas** (`addedSymbols`, `removedSymbols`), **Import-Deltas** (`addedImports`, `removedImports`), **Komplexitäts-Deltas** (`complexityBefore` → `complexityAfter`, `complexityDelta`) sowie den PageRank des Moduls.
- **Architektur- & Risiko-Aggregation (`GitArchDiffReport`)**: Zählt **`newCycles`** vs. **`resolvedCycles`** (Tarjan SCC), **`newRoutes`** vs. **`removedRoutes`** (API-Contract-Änderungen), **`addedEdges`** / **`removedEdges`** sowie einen gewichteten **`riskScore` (`0–100`) & `riskLevel`** (`low` / `medium` / `high`).

---

## 21. Symbol-Level Refactor-Vorschau (`v1.7.0`)

`PreviewSymbolRefactor` (`internal/codegraph/refactor_preview.go`) liefert vor dem Umbenennen oder Umbauen eines Symbols (Funktion, Methode, Struct, Interface, Klasse, Typ oder Komponente) eine vollständige, **schreibfreie Sicherheits- und Auswirkungsanalyse**:

- **Exakte Word-Boundary-Referenzkarte (`SymbolOccurrence`)**: Findet die exakte Symbol-Definition (`definedIn:definedLine`, `kind`, `subsystem`) sowie bis zu `250` ganze-Wort-Referenzen im gesamten Repository — jeweils mit `file`, `line`, `column`, Code-`snippet`, `isDefinition`- und `isTest`-Kennzeichnung (unter Beachtung von `.agentignore` & geschützten Pfaden).
- **Automatischer Namenskonflikt-Detektor**: Bei Angabe eines gewünschten Zielnamens (`newName`) prüft die Engine sofort gegen bestehende Symbol-Definitionen im Code-Graph und warnt per **`nameConflict: true`** samt `conflictDetail` vor Kollisionen oder Shadowing.
- **Dry-Run Preview, Blast-Radius & empfohlene Tests**: Erzeugt zeilenweise **`previewLine`**-Vorschauen (Vorher ↔ Nachher ohne eine einzige Datei zu ändern), bewertet das Refactoring-Risiko (`riskScore` `0–100`, `riskLevel`), listet alle betroffenen **`blastRadiusFiles`** und empfiehlt direkt passende **`recommendedTests`**.

---

## 22. Autonomes Graph-to-Memory Auto-Learning (`v1.7.0`)

Mit **`SyncGraphToMemory`** (`internal/codegraph/memory_sync.go`) schließt Graph Engine v5 die Lücke zwischen Code-Graph-Intelligenz und dem persistenten **Langzeit-Speicher (`internal/memory/Store`)**:

- **Deterministische Architektur-Destillation (0 LLM-Calls)**: Verdichtet den aktuellen Code Knowledge Graph in bis zu **5 strukturierte, menschen- und KI-lesbare Memory-Einträge** (inkl. automatischem Mirror nach `.agent/memory.md`):
  1. **`[Graph] Architektur-Überblick & God-Nodes`**
  2. **`[Graph] Subsystem-Struktur & Kopplung`**
  3. **`[Graph] API-Contract-Status (Frontend <-> Backend)`**
  4. **`[Graph] Hotspots & Testlücken`**
  5. **`[Graph] Zirkuläre Abhängigkeiten & Guardrails`**
- **100 % idempotente Upserts (`source: "codegraph-auto"`)**: Jeder synchronisierte Eintrag trägt die Herkunftsmarkierung **`source: "codegraph-auto"`**. Wiederholte Sync-Läufe aktualisieren nur wirklich veränderte Einträge (`updated`), überspringen unveränderte (`unchanged`) und legen fehlende neu an (`created`) — ohne Duplikate zu erzeugen und ohne manuell gepflegte Team-ADRs anzutasten.

---

## 23. Live Graph Engine Performance Benchmark (`v1.7.0`)

`BenchmarkEngine` (`internal/codegraph/bench.go`) misst die reale End-to-End-Performance der Code Knowledge Graph Engine live auf dem aktiven Workspace — **ohne bestehenden `.zenit-graph/cache.json` zu korrumpieren oder zu löschen**:

- **Cold vs. Warm Incremental Build**: Misst einen vollständigen Cold-Build (`coldBuildMs`) gegen einen inkrementellen Warm-Cache-Build (`warmBuildMs`) und berechnet daraus **`speedupFactor`** (z. B. `4.8×`) sowie **`cacheHitRate`** (`%`).
- **Sub-Millisekunden-µs-Latenzen & Speicher**: Protokolliert präzise Mikrosekunden-Latenzen (`µs`) für **`indexBuildUs`**, **`bm25SearchUs`** (5-fach gemittelt), **`gqlQueryUs`** (5-fach gemittelt), **`impactBFSUs`** und **`contextPackUs`**, dazu **`similarityMs`** und den Go-Heap-Verbrauch **`memoryAllocKB`**.
- **Transparente Performance-Note (`S–C`)**:
  - **`S`**: Warm-Build ≤ `80 ms`, GQL ≤ `2.000 µs` und BM25 ≤ `2.000 µs`
  - **`A`**: Warm-Build ≤ `250 ms` und GQL ≤ `5.000 µs`
  - **`B`**: Warm-Build ≤ `800 ms`
  - **`C`**: Warm-Build > `800 ms`

---

## 24. Token-Budgeted Agent Brief (`.zenit-graph/agent-brief.md`)

Mit **`GenerateAgentBrief`** & **`WriteAgentBriefFile`** (`internal/codegraph/agent_brief.go`) destilliert Zenit Ops den gesamten Code Knowledge Graph mit **0 LLM-Calls** in ein ultrakompaktes Markdown-Orientierungs-Briefing für den sofortigen Einstieg von KI-Coding-Agenten:

- **Konfigurierbares Token-Budget (`250–4.000` Tokens, Standard `800`)**: Kompakt genug (~500–800 Tokens), um direkt in jeden System-/Task-Prompt geladen zu werden, ohne das Kontextfenster zu belasten.
- **Vollständige Architektur-Essenz (`AgentBriefReport`)**: Enthält Umfang (`totalFiles`, `totalNodes`, `totalEdges`), Architektur-Gesundheit (`healthScore`/`healthGrade`), Modularity $Q$, Zyklenzahl, API-Contract-Coverage (`%`), Guardrail-Compliance, **Top-6 God Nodes** (inkl. PageRank, Grad & Subsystem), **wichtigste Subsysteme** (`Ca`/`Ce`/`I` & Top-Hub), **aktive Architektur-Warnungen** (Zyklen, defekte API-Calls, Guardrail-Verstöße, ungetestete Hotspots) sowie empfohlene Graph-MCP-Tools (`zenit_graph_context_pack`, `zenit_graph_plan`, `zenit_graph_impact`, `zenit_graph_refactor_preview`).
- **Atomare Persistierung & Auto-Refresh**: Optional per `--write` (CLI), `?write=true` (REST), `write: true` (MCP) sowie vollautomatisch in jedem Durchlauf der **Autonomous Background Pipeline** atomar nach **`.zenit-graph/agent-brief.md`** geschrieben — geschützte System-/Geheimnispfade (`.env`, `.git/`) werden strikt mit `403 Forbidden` / `ErrProtectedPath` abgewiesen.

---

## 25. API-Verbindungen-Explorer & 3-Tier-SVG-Flow (`v1.14.0`)

Mit **`internal/codegraph/api_connections.go`** (`AnalyzeAPIConnections`, `AnalyzeFederatedAPIConnections`) geht Zenit Ops über einfache Route-Listen hinaus und kartiert Endpunkt-für-Endpunkt alle Frontend↔Backend-Verbindungen (einzeln oder föderiert über mehrere Repositories/Layer):

- **3-Tier-Flow-Subgraph (`APIConnectionMap`)**: Verknüpft **Spalte 1 (Frontend-Services/Aufrufer)** → **Spalte 2 (API-Endpunkte inkl. HTTP-Verb & Status)** → **Spalte 3 (Backend-Handler inkl. `file:line` & Layer)** mit fertigen `graphNodes`/`graphEdges` für das interaktive 3-Tier-SVG-Flow-Diagramm unter **`/graph?tab=api`** (`<app-graph-api-connections>`).
- **HTTP-Methoden-Mismatch-Erkennung (`method_mismatch`)**: Meldet exakt, wenn das Frontend eine existierende Route mit falschem HTTP-Verb aufruft (z. B. `PUT` statt `PATCH`) — inklusive virtueller Mismatch-Einträge, falls dieselbe Route parallel auch gültige Aufrufer besitzt.
- **Statische Query-Parameter-Prüfung**: Vergleicht die vom Frontend gesendeten Query-Parameter gegen statisch erkannte Backend-Zugriffe (`Query().Get/Has`, `FormValue`, Gin/Echo `Query`/`QueryParam`/`DefaultQuery`, JS/TS `req.query.*`, Destructuring, NestJS `@Query(...)`, Hono `c.req.query(...)`, Python `request.args.get` / FastAPI `Query(...)`) und dokumentiert Konflikte direkt in `mismatchDetails`.
- **Domain-Gruppen, Coverage & Note (`A–F`)**: Gruppiert Endpunkte automatisch nach API-Präfix (z. B. `/api/workspaces`, `/api/v1/orders`), zählt `matched`, `method_mismatch`, `broken_call`, `unused_route` sowie `crossRepoConnections` und dient per `zenit-ops graph-api --strict` als CI-Gate (Exit-Code `1` bei defekten Calls oder Method-Mismatches).

---

## 26. Cross-Workspace Multi-Projekt-Graph & Cross-Projekt Blast-Radius (`v1.14.0`)

Mit **`internal/codegraph/multi_project.go`** (`BuildMultiWorkspaceGraph`, `SimulateFederatedImpact`) und dem erweiterten **`internal/codegraph/federated.go`** verbindet Zenit Ops beliebige registrierte Workspaces (Single-Repo oder Multi-Layer) zu einem gemeinsamen Gesamtgraphen unter **`/graph?tab=multi-project`** (`<app-graph-multi-project>`):

- **Kollisionsfreies Cross-Workspace-Namespacing (`<layerID>::<nodeID>`)**: Führt beliebig viele ausgewählte Workspaces in einem `Unified`-Graph zusammen und berechnet **Unified PageRank**, **God Nodes**, **Architektur-Health (`A–F`)**, **Tarjan-Zyklen** sowie **Cross-Project API-Connections**.
- **Präzise Cross-Layer-Links**: Verknüpft Projekte über **`CALLS_API`**, **`IMPORTS`** (Go-Module inkl. `go.work`/verschachtelter `go.mod` sowie NPM/TS-Pakete mit Subpath-, Named-Symbol- und `package.json`-Entrypoint-Auflösung), **`SHARES_CONTRACT`** und **`CALLS`**.
- **Project Dependency Matrix (`ProjectMatrix`)**: Zeigt alle gerichteten Projekt-zu-Projekt-Abhängigkeiten (`fromLayer → toLayer`) inkl. `totalLinks`, `apiLinkCount`, `importLinkCount`, `contractCount`, `sampleEndpoints` und `samplePackages`.
- **Cross-Projekt Blast-Radius (`SimulateFederatedImpact`)**: Simuliert die Auswirkungen einer Änderung an einer Datei, einem Symbol oder einer HTTP-Route über Repository-Grenzen hinweg (Tiefe `1–5`, Standard `4`), reichert fehlende API-Kanten im Arbeitsgraphen automatisch an und vergibt bei Fremdprojekt-Treffern einen Cross-Project-Risiko-Bonus (bis `+20` Punkte).

---

## 27. WebUI (`/graph`) im Überblick (9 Tabs inkl. Deep-Links)

Die Oberfläche unter **`/graph`** bündelt alle Funktionen der Graph Engine v2–v5+ (`v1.14.0`) in **9 aufgeräumten Tabs** — jeder Tab ist direkt per `?tab=<id>`-URL-Parameter verlinkbar und bleibt bei F5 erhalten:

1. **Code Knowledge Graph (`?tab=graph`)**:
   - **Live-Watcher & Build-Stats Strip**: Zeigt Live-Status (`Live-Watcher aktiv` / `Pausiert`), Cache-Hit-Rate (`%`), letzte Build-Dauer (`ms` + `Inkrementell`-Hinweis), Architektur-Note (`A–F`), **Watcher An/Aus**, **Jetzt synchronisieren** und bei Multi-Repo-Workspaces den **Federated Multi-Repo Drawer** (inkl. Cross-Layer Links & Unified-Canvas-Umschalter).
   - **Interaktiver Graph Canvas (`<app-graph-canvas>`)**: Zoom (Mausrad & Buttons `40 %–280 %`), Pan (Ziehen), Typ- & Kanten-Filter (`IMPORTS`, `CALLS`, `ROUTES_TO`, `TESTS`, `INJECTS`, `CO_CHANGES_WITH`), Knoten-Limit (`40`/`80`/`140`), **„Nur Nachbarschaft“**-Fokusmodus, PageRank-skalierte Knoten, God-Node-/Seed-/Impact-/Pfad-Markierungen und Live-Hover-Tooltip.
   - **Inline Node-Inspector, Graph-Abfrage, Pfad-Tracer (`A → B`), God Nodes & Subsystem-Cluster**.
2. **API-Verbindungen (`?tab=api`, `<app-graph-api-connections>` — `v1.14.0`)**:
   - **Interaktives 3-Tier-SVG-Flow-Diagramm**: Frontend-Services → API-Endpunkte → Backend-Handler mit Bézier-Kanten, Hover-/Klick-Fokus-Highlighting, Scope-Umschalter (`Aktuelles Repo / Layer` vs. `Federated Cross-Repo`), Domain-Gruppen- & Status-Filtern sowie Method-/Query-Param-Mismatch-Diagnose.
3. **Multi-Projekt-Graph (`?tab=multi-project`, `<app-graph-multi-project>` — `v1.14.0`)**:
   - **Cross-Workspace-Auswahl**, **Project Dependency Matrix**, **Unified-Canvas** mit Kantenfiltern (`CALLS_API`, `IMPORTS`, `SHARES_CONTRACT`, `CALLS`), eingebettete Cross-Project-API-Verbindungen und **Cross-Projekt Blast-Radius Simulator**.
4. **Architektur & Impact (`?tab=analytics`, `<app-graph-analytics>`)**:
   - **Architektur & Hotspots**: Health-Note `A–F`, Tarjan-Zyklen, Architektur-Findings inkl. **1-Klick „Mit KI refactoren“**, Git Churn × PageRank Danger-Hotspots, Temporale Co-Change-Kopplung, Orphans und Robert-C.-Martin-Subsystem-Tabelle.
   - **Blast-Radius & Impact**: Ziel-basierter Simulator + **1-Klick „Aktuellen Git-Diff prüfen“**, Risiko-Bewertung, betroffene Routen/Tests/Co-Changes, kopierbare Test-Befehle und direkte Canvas-Synchronisation.
   - **Smart Context Packer & Symbol-Lookup**: Token-Budget-Auswahl (`1.500`–`16.000` Tokens), Token-Ersparnis-Anzeige, kopierbares Prompt-Markdown sowie exakte Symbol-Suche mit `file:line`, Callers, Callees und Tests.
5. **Guardrails & Export (`?tab=guardrails`, `<app-graph-v3-studio>`)**:
   - **Architektur-Guardrails**: Compliance-Note (`A–F`, `0–100`), Regelquelle (`.agent/arch-rules.json` vs. Smart-Defaults), Verstöße-Tabelle mit **„Im Graph zeigen“** & direktem Knoten-Sprung, Inline-Regel-Editor für alle 5 Regel-Typen + 1-Klick Speichern in `.agent/arch-rules.json`.
   - **Communities & Fehlplatzierung**: Modularity-$Q$-Score, emergente Cluster-Karten mit Kohäsions-Meter, Bridge-Nodes und Misplaced-File-Tabelle inkl. Umzugs-Empfehlung (`suggestedSubsystem`) und Canvas-Highlight.
   - **Verlauf & Drift**: Chronologisches Health-Trend-Balkendiagramm aus `.zenit-graph/history.jsonl`, Drift-Delta-Badges (`Health`, `Zyklen`, `Knoten`, `Kanten`, `Neue Hubs`) und Checkpoint-Tabelle.
   - **Subgraph & Export**: K-Hop Subgraph-Extraktor (`both`/`callers`/`callees`, `1–4` Hops, direkte Canvas-Markierung) sowie Diagramm-Exporter (**Mermaid**, **Graphviz DOT**, **Markdown Digest**) mit Cluster-Wahl, Kopieren & Datei-Download (`.mmd`, `.dot`, `.md`).
6. **GQL & Planer (`?tab=intel`, `<app-graph-v4-intel>`)**:
   - **GQL-Abfrage**: Strukturierte GQL-Lite-Eingabezeile, alle **8 kuratierten Backend-Presets**, Mikrosekunden-Latenz-Badge (`µs`), geparste Terme, Ergebnistabelle mit Klick-Inspektion und synchronisierter Canvas-Markierung (`gh-highlight-bar`).
   - **API-Contract-Drift**: Contract-Note (`A–F`), Abdeckung (`%`), hervorgehobene Tabelle defekter Frontend-API-Calls mit **„Im Graph zeigen“**, aufklappbare ungenutzte Backend-Routen und durchsuchbare Matched-Contracts-Matrix.
   - **KI-Aufgaben-Planer**: Zero-LLM 5-Phasen-Ausführungsplan mit Risiko-Bewertung, Co-Change-Checkliste, kopierbaren Verifikationsbefehlen und Plan-Markdown-Export.
   - **Background-Intel & Call-Chains**: Kontinuierlicher Background-Intel-Digest (`.zenit-graph/intel_digest.json`, proaktive Alerts inkl. Auto-Clone-Alerts, ungetestete Hotspots, Sofort-Sweep) sowie **Multi-Path Call-Chain Tracer** (1–5 Pfade, Pfad-Flow-Visualisierung, Canvas-Highlight & `.mmd`-Mermaid-Export).
7. **Diff, Clones & Bench (`?tab=lab`, `<app-graph-v5-lab>`)**:
   - **Ähnlichkeit & Clone-Radar (4× schneller)**: Semantische Dateisuche (Auto-Fokus aus ausgewähltem Graph-Knoten, Ähnlichkeits-Meter, gemeinsame Tokens & Shingles, 1-Klick-Sprung in den Graph) sowie Workspace-weiter Duplikat-/Clone-Scanner mit konfigurierbarem Schwellenwert (`45 %–75 %`).
   - **Git-Ref Architektur-Diff**: Schnell-Presets (`HEAD~1`, `HEAD~5`, `HEAD`, `main`) + beliebige Git-Refs/Tags, Symbol-/Komplexitäts-/Zyklus-/Routen-Deltas und Risiko-Score ohne Working-Tree-Änderung.
   - **Symbol-Refactor-Vorschau**: Word-Boundary-Referenzkarte, Namenskonflikt-Alarm, zeilenweise Vorher-/Nachher-Dry-Run-Snippets, Blast-Radius-Dateien & empfohlene Tests.
   - **Memory-Sync & Benchmark**: 1-Klick idempotentes Graph-to-Memory Auto-Learning (`codegraph-auto`) sowie Live Performance Benchmark mit Cold- vs. Warm-Build, Speedup, µs-Latenz-Karten und Note `S–C`.
8. **AI-Repo-Setup (`?tab=optimizer`)**: AI-Readiness-Audit (`0–100 %`), Checkliste & 1-Klick nicht-destruktive Repo-Optimierung nach dem generischen `.agent/`- & `.agentignore`-Standard.
9. **Context & Handoff (`?tab=handoff`)**: Live-Kontext-Druck-Monitor, Handoff-Erstellung (`.agent/HANDOFF.md`) & 1-Klick-Fortsetzen in frischer Session.

---

## 28. Alle 27 Code-Graph MCP-Tools (75 Live-MCP-Tools gesamt in `v1.14.0`)

Über `zenit-ops mcp` stehen externen AI-Agenten (**Antigravity, Claude Code, Codex, Gemini CLI, Cursor**) alle **27 Code-Graph-Tools** (4 Core + 6 Engine v2 + 5 Engine v3 + 5 Engine v4 + 4 Engine v5 + 1 Agent Brief + **2 `v1.14.0` API-/Multi-Projekt-Tools**) als native JSON-RPC-2.0-Tools zur Verfügung:

### 4 Core-Graph-Tools
| MCP-Tool | Zweck | Parameter |
| --- | --- | --- |
| `zenit_graph_query` | Sub-ms BM25 + PageRank Hybrid-Suche im Knowledge Graph inkl. kompaktem AI-Kontext-Snippet | `query` (erforderlich) |
| `zenit_graph_path` | Kürzester Abhängigkeits-Pfad (`A → B`) inkl. Kanten-Relationen & Konfidenz | `from`, `to` (erforderlich) |
| `zenit_graph_explain` | Vollständige Nachbarschaft (eingehend, ausgehend, Nachbarn, Symbole) eines Knotens | `node` (erforderlich) |
| `zenit_graph_report` | Strukturierter Architektur-Überblick (God Nodes, Subsysteme, Sprachen, Token-Ersparnis) | `rebuild` (optional) |

### 6 Engine-v2-Tools (`v1.4.0`)
| MCP-Tool | Zweck | Parameter |
| --- | --- | --- |
| `zenit_graph_impact` | Blast-Radius für Änderungen an Dateien, Symbolen oder Routen inkl. Risiko-Score, Tests & empfohlenen Befehlen | `targets` (`string[]`, erforderlich), `maxHops` (`1–5`, optional) |
| `zenit_graph_diff_impact` | Live Pre-Commit Blast-Radius aller uncommitteten Git-Änderungen im Workspace | `maxHops` (`1–5`, optional) |
| `zenit_graph_context_pack` | Token-budgetiertes, graph-geranktes Kontext-Bündel inkl. Ersparnis (`%`) & Prompt-Markdown | `task` (erforderlich), `focusFiles`, `maxTokens` (`500–32000`), `maxFiles` (`1–40`), `includeSnippets`, `includeTests` |
| `zenit_graph_analytics` | Architektur-Gesundheit (`A–F`, `0–100`), Tarjan-Zyklen, Top-PageRank-Hubs, Subsystem-Kopplung, Findings & Orphans | `includeOrphans` (`bool`, optional) |
| `zenit_graph_symbol` | Exakte Symbol-Definitionen (`file:line`, Kind, Signatur) inkl. Owner-Knoten, Callers, Callees & Tests | `symbol` (erforderlich) |
| `zenit_graph_hotspots` | Git Churn × PageRank Danger-Hotspots und temporale Co-Change-Paare aus der lokalen Git-Historie | `limit` (`int`, optional) |

### 5 Engine-v3-Tools (`v1.5.0`)
| MCP-Tool | Zweck | Parameter |
| --- | --- | --- |
| `zenit_graph_subgraph` | Fokussierte K-Hop Subgraph-Extraktion (`both`/`callers`/`callees`) inkl. Entrypoints, Leaves & Mermaid-Diagramm | `seeds` (`string[]`, erforderlich), `direction` (`both`\|`callers`\|`callees`), `maxHops` (`1–4`), `maxNodes` (`5–120`), `relations` (`string[]`) |
| `zenit_graph_arch_check` | Prüft deklarative Architektur-Guardrails (`.agent/arch-rules.json` oder Smart-Defaults) inkl. Compliance-Score, Note `A–F` & Verstößen | `includeRules` (`bool`, optional) |
| `zenit_graph_communities` | Emergente Community-Detection (LPAm), Newman-Girvan Modularity $Q$, Bridge-Nodes & Misplaced-File-Erkennung | *(keine)* |
| `zenit_graph_history` | Protokolliert aktuellen Checkpoint in `.zenit-graph/history.jsonl` und liefert chronologischen Verlauf + Drift-Delta (`improving`/`stable`/`degrading`) | `limit` (`int`, optional, Standard `30`) |
| `zenit_graph_export` | Exportiert Gesamtgraph, Subsystem oder K-Hop-Fokus als Mermaid, Graphviz DOT oder Markdown Architecture Digest | `format` (`mermaid`\|`dot`\|`markdown`), `focus`, `subsystem`, `maxHops`, `maxNodes`, `clusterBy` (`subsystem`\|`community`\|`none`), `relations` |

### 5 Engine-v4-Tools (`v1.6.0`)
| MCP-Tool | Zweck | Parameter |
| --- | --- | --- |
| `zenit_graph_gql` | Führt strukturierte GQL-Lite-Abfragen in Mikrosekunden aus inkl. Trefferknoten, induzierter Kanten & allen 8 kuratierten Presets | `query` (`string`, optional — leer liefert Top-PageRank-Knoten + Presets) |
| `zenit_graph_contracts` | Frontend↔Backend API Contract Drift Radar (defekte Frontend-Aufrufe, ungenutzte Backend-Routen, gematchte Contracts, Coverage `%` & Note `A–F`) | *(keine)* |
| `zenit_graph_plan` | Zero-LLM abhängigkeitsgeordneter 5-Phasen-Implementierungs- & Testplan inkl. Risiko-Score, Co-Change-Checkliste, Befehlen & `planMarkdown` | `task` (erforderlich), `focusFiles` (`string[]`, optional), `maxSteps` (`3–20`, Standard `10`) |
| `zenit_graph_alerts` | Führt einen vereinheitlichten Background-Intel-Sweep aus und liefert proaktive Architektur-Alerts (inkl. Clone-Alerts), ungetestete Hotspots sowie Health-, Guard- & Contract-Scores | `refresh` (`bool`, optional, Standard `false`) |
| `zenit_graph_callchain` | Verfolgt bis zu `5` distinkte kürzeste/alternative Call-Chains zwischen zwei Dateien, Symbolen oder Routen inkl. Mermaid-Diagramm | `from`, `to` (erforderlich), `maxPaths` (`1–5`, Standard `3`), `maxHops` (`1–10`, Standard `6`) |

### 4 Engine-v5-Tools (`v1.7.0`) + Agent Brief (`v1.8.0`) + 2 Multi-Projekt/API-Tools (`v1.14.0`)
| MCP-Tool | Zweck | Parameter |
| --- | --- | --- |
| `zenit_graph_similar` | Semantische Code-Ähnlichkeit (TF-IDF + 5-Gramm FNV-1a Token-Shingles, 4× Multi-Core) für eine Zieldatei **oder** Repository-weiter Near-Duplicate-/Clone-Scan | `file` (`string`, optional), `duplicates` (`bool`, optional), `min_similarity` (`0.0–1.0`, Standard `0.50`), `limit` (`int`, Standard `15`) |
| `zenit_graph_git_diff` | Struktureller In-Memory Git-Architektur-Diff gegen eine beliebige Git-Referenz (Symbole, Komplexität, Zyklen, API-Routen & Risiko-Score ohne Checkout) | `base_ref` (`string`, optional, Standard `HEAD~1`) |
| `zenit_graph_refactor_preview` | Repository-weite Word-Boundary-Referenzkarte, Namenskonflikt-Detektor, Dry-Run-Umbenennungsvorschau, Blast-Radius & empfohlene Tests | `symbol` (`string`, erforderlich), `new_name` (`string`, optional) |
| `zenit_graph_benchmark` | Live End-to-End Performance-Benchmark (Cold- vs. Warm-Build-ms, Speedup, Cache-Hit-Rate, µs-Abfragelatenzen, Heap-KB & Note `S–C`) | *(keine)* |
| `zenit_graph_brief` | Erzeugt den kompakten, token-budgetierten Agent-Orientierungs-Brief (0 LLM-Calls) inkl. Health, God Nodes, Subsystemen & Warnungen und schreibt optional `.zenit-graph/agent-brief.md` | `max_tokens` (`int`, optional, `250–4000`, Standard `800`), `write` (`bool`, optional, Standard `false`) |
| **`zenit_graph_api_connections`** | **(`v1.14.0`)** Endpunkt-für-Endpunkt API-Verbindungsanalyse (Method-/Query-Param-Mismatches, defekte Aufrufe, ungenutzte Routen & 3-Tier-Flow-Subgraph), einzeln oder föderiert | `path` (optional), `federated` (`bool`), `group` (optional), `statusFilter` (`matched`\|`method_mismatch`\|`broken_call`\|`unused_route`) |
| **`zenit_graph_federated`** | **(`v1.14.0`)** Föderierter Multi-Layer- oder Cross-Workspace-Code-Graph inkl. Project Dependency Matrix, Cross-Layer-Links, Unified-Health & Cross-Projekt Blast-Radius | `workspaceIds` (`string[]`), `allWorkspaces` (`bool`), `impactTarget` (optional), `maxDepth` (`1–5`, Standard `4`) |

### Gesamtübersicht aller 75 nativen MCP-Tools (`v1.14.0`)
- **Code Knowledge Graph (27)**: `zenit_graph_query`, `zenit_graph_path`, `zenit_graph_explain`, `zenit_graph_report`, `zenit_graph_impact`, `zenit_graph_diff_impact`, `zenit_graph_context_pack`, `zenit_graph_analytics`, `zenit_graph_symbol`, `zenit_graph_hotspots`, `zenit_graph_subgraph`, `zenit_graph_arch_check`, `zenit_graph_communities`, `zenit_graph_history`, `zenit_graph_export`, `zenit_graph_gql`, `zenit_graph_contracts`, `zenit_graph_plan`, `zenit_graph_alerts`, `zenit_graph_callchain`, `zenit_graph_similar`, `zenit_graph_git_diff`, `zenit_graph_refactor_preview`, `zenit_graph_benchmark`, `zenit_graph_brief`, **`zenit_graph_api_connections`**, **`zenit_graph_federated`**
- **Orchestrierung & Subagents (7)**: `zenit_agents_list`, `zenit_subagent_spawn`, `zenit_subagent_status`, `zenit_subagent_result`, `zenit_subagent_cancel`, `zenit_pipeline_start`, **`zenit_subagents_manage`**
- **Browser, E2E-QA & Audits (9)**: `zenit_browser_navigate`, `zenit_browser_dom`, `zenit_browser_click`, `zenit_browser_type`, `zenit_browser_eval`, `zenit_browser_screenshot`, `zenit_browser_console`, `zenit_browser_test`, `zenit_browser_audit`
- **GitHub & GitLab Forge & Releases (9)**: `zenit_forge_instances`, `zenit_forge_issues`, `zenit_forge_prs`, `zenit_forge_pipelines`, `zenit_forge_releases`, `zenit_forge_repos`, `zenit_forge_git_sync`, `zenit_forge_changelog`, `zenit_forge_release_publish`
- **Git Studio / Git Client (4)**: `zenit_git_clone`, `zenit_git_changes`, `zenit_git_history`, `zenit_git_branch_stash`
- **DevStack, Worktrees & EnvVault (6)**: `zenit_service_list`, `zenit_service_logs`, `zenit_worktree_list`, `zenit_worktree_create`, **`zenit_worktree_manage`**, `zenit_env_check`
- **Qualität, Diff-Review & Code-Suche (3)**: **`zenit_quality_run`**, **`zenit_diff_review`**, **`zenit_code_search`**
- **KI-Umgebungs-Architekt & `.agent/`-Migration (3)**: `zenit_env_analyze`, `zenit_env_status`, `zenit_migrate_agent`
- **API Endpoint Studio (2)**: `zenit_api_routes`, `zenit_api_request`
- **Langzeit-Speicher, Handoff & Task-Board (5)**: `zenit_memory_search`, `zenit_memory_save`, `zenit_handoff_latest`, `zenit_tasks_list`, `zenit_task_update`

---

## 29. REST-API-Referenz (Graph Engine v2–v5+ & `v1.14.0`)

| Methode & Pfad | Funktion |
| --- | --- |
| `GET /api/workspaces/{id}/graph` | Lädt (oder baut) den aktuellen Knowledge Graph inkl. `buildStats` & `analytics` (`?layer=...`) |
| `POST /api/workspaces/{id}/graph/build` | Erzwingt einen inkrementellen Graph-Rebuild, aktualisiert `.zenit-graph/` & schreibt einen History-Checkpoint |
| `GET /api/workspaces/{id}/graph/query?q=...` | BM25 + PageRank Hybrid-Abfrage über Hot `GraphIndex` inkl. kompaktem AI-Kontext-Snippet |
| `GET /api/workspaces/{id}/graph/path?from=...&to=...` | Kürzester Abhängigkeits-Pfad zwischen zwei Knoten |
| `GET /api/workspaces/{id}/graph/explain?node=...` | Detaillierte eingehende/ausgehende Kanten & Nachbarn eines Knotens |
| `GET /api/workspaces/{id}/graph/analytics` | Vollständige `GraphAnalytics` (Note `A–F`, Zyklen, Hotspots, Co-Changes, Subsysteme, Orphans) |
| `POST /api/workspaces/{id}/graph/impact` | Blast-Radius-Analyse (`targets` oder `useGitDiff: true`, `maxHops`, optional `layer`) |
| `POST /api/workspaces/{id}/graph/context-pack` | Token-budgetiertes Smart Context Packing (`task`, `focusFiles`, `maxTokens`, `includeSnippets`, `includeTests`) |
| `GET /api/workspaces/{id}/graph/symbol?q=...` | Exaktes Symbol-Lookup inkl. Definitionen, Callers, Callees & Tests |
| `GET /api/workspaces/{id}/graph/federated` | Aggregierter Federated Multi-Repo Graph inkl. `crossLayerLinks`, `projectMatrix`, `apiConnections` & `unified`-Graph |
| `GET /api/workspaces/{id}/graph/api-connections` | **(`v1.14.0`)** Endpunkt-für-Endpunkt API-Connection-Map & 3-Tier-SVG-Subgraph (`?layer=...` oder `?federated=true`) |
| `POST /api/graph/multi-project` | **(`v1.14.0`)** Kombiniert beliebige registrierte Workspaces (`{ "workspaceIds": [...] }`) zu einem Cross-Workspace Multi-Projekt-Graph inkl. Matrix & Unified-Health |
| `POST /api/graph/multi-project/impact` | **(`v1.14.0`)** Cross-Projekt Blast-Radius Simulation (`{ "workspaceIds": [...], "target": "...", "maxDepth": 4 }`) |
| `POST /api/workspaces/{id}/graph/ai-refactor` | Startet einen KI-Refactoring-Job in `/mission-control` auf Basis der Architektur-Findings |
| `GET /api/workspaces/{id}/graph/communities` | **(v3)** Emergente Communities (LPAm), Modularity $Q$, Bridge-Nodes & Misplaced Files (`?layer=...`) |
| `GET /api/workspaces/{id}/graph/arch-guard` | **(v3)** Bewertet Architektur-Guardrails aus `.agent/arch-rules.json` oder Smart-Defaults (`?layer=...`) |
| `PUT /api/workspaces/{id}/graph/arch-guard/rules` | **(v3)** Validiert & speichert Regeln in `.agent/arch-rules.json` und liefert den aktualisierten Guard-Report zurück |
| `GET /api/workspaces/{id}/graph/history?limit=30` | **(v3)** Zeichnet aktuellen Checkpoint auf und liefert chronologischen Verlauf inkl. Drift-Delta (`?layer=...`) |
| `POST /api/workspaces/{id}/graph/subgraph` | **(v3)** K-Hop Subgraph-Extraktion über Hot `GraphIndex` (`seeds`, `direction`, `maxHops`, `maxNodes`, `relations`, `layer`) |
| `POST /api/workspaces/{id}/graph/export` | **(v3)** Diagramm-/Digest-Export (`format`: `mermaid`\|`dot`\|`markdown`, `focus`, `subsystem`, `maxHops`, `maxNodes`, `clusterBy`, `layer`) |
| `POST /api/workspaces/{id}/graph/gql` | **(v4)** Strukturierte GQL-Lite-Abfrage über Hot `GraphIndex` (`query`, optional `layer`) inkl. `result` (`durationUs`) & `presets` |
| `GET /api/workspaces/{id}/graph/contracts` | **(v4)** Frontend↔Backend API Contract Drift Radar (`brokenCalls`, `unusedRoutes`, `matchedContracts`, `coveragePercent`, `healthGrade`, `?layer=...`) |
| `POST /api/workspaces/{id}/graph/plan` | **(v4)** Zero-LLM 5-Phasen-Implementierungs- & Testplan (`task`, `focusFiles`, `maxSteps`, optional `layer`) |
| `POST /api/workspaces/{id}/graph/callchain` | **(v4)** Multi-Path Call-Chain Tracer (`from`, `to`, `maxPaths`, `maxHops`, optional `layer`) inkl. Mermaid |
| `GET /api/workspaces/{id}/graph/intel` | **(v4+)** Liefert den Background-Intel-Digest aus dem Cache oder erzwingt einen frischen Autonomous-Pipeline-Sweep (`?refresh=true&layer=...`) |
| `GET /api/workspaces/{id}/graph/similar?file=...&limit=10` | **(v5+)** Semantische & strukturelle Datei-Ähnlichkeit (Multi-Core TF-IDF + 5-Gramm FNV-1a Token-Shingles, `?layer=...`) |
| `GET /api/workspaces/{id}/graph/duplicates?minSimilarity=0.50&limit=25` | **(v5+)** Workspace-weiter Duplikat- & Clone-Radar mit 4× Multi-Core-Pre-Processing & Inverted-Index Pruning (`?layer=...`) |
| `GET /api/workspaces/{id}/graph/git-diff?base=HEAD~1` | **(v5)** In-Memory Git-Ref Architektur-Diff (`git show <ref>:<file>`) mit Symbol-, Komplexitäts-, Zyklus- & Routen-Deltas (`?layer=...`) |
| `POST /api/workspaces/{id}/graph/refactor-preview` | **(v5)** Symbol-Level Refactor-Vorschau (`symbol`, optional `newName`, `layer`) inkl. Word-Boundary-Referenzen, Namenskonflikt-Prüfung & Dry-Run |
| `POST /api/workspaces/{id}/graph/memory-sync` | **(v5)** Idempotentes Graph-to-Memory Auto-Learning in `internal/memory/Store` (`source: "codegraph-auto"`, Mirror `.agent/memory.md`, optional `layer`) |
| `POST /api/workspaces/{id}/graph/benchmark` | **(v5)** Live End-to-End Graph Engine Benchmark (Cold vs. Warm Build, Speedup, µs-Latenzen, Heap-KB & Note `S–C`, optional `layer`) |
| `GET /api/workspaces/{id}/graph/brief?maxTokens=800&write=true` | Erzeugt den kompakten `AgentBriefReport` (`?maxTokens=800`, `?write=true\|1\|yes` schreibt `.zenit-graph/agent-brief.md`, `?layer=...`, `403 Forbidden` bei geschützten Pfaden) |
| `POST /api/workspaces/{id}/agent/migrate` | Migriert `.agents/` → `.agent/` & `.agentsignore` → `.agentignore` inkl. optionalem Dry-Run & Read-Only-Import |
| `GET /api/graph/watcher/status` | Live-Status des Background Graph Watchers (Repos, Auto-Builds, Cache-Hit-Rate, Laufzeit) |
| `POST /api/graph/watcher/toggle` | Aktiviert oder pausiert den Background Graph Watcher (`{ "enabled": true\|false }`) |
| `POST /api/workspaces/{id}/graph/watcher/sync` | Löst sofort eine inkrementelle Synchronisation des Workspace-Graphen aus |

---

## 30. CLI-Referenz (16 Graph-Kommandos + `migrate-agent`)

Alle Kernfunktionen der Graph Engine stehen direkt im Terminal, in CI-Pipelines und für Git-Hooks bereit:

```bash
# 1. Knowledge Graph lokal bauen / aktualisieren (inkrementell via .zenit-graph/cache.json v3)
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

# 5. (v3) Deklarative Architektur-Guardrails initialisieren & als CI-Gate prüfen
zenit-ops graph-guard /pfad/zum/repo --init       # schreibt Smart-Defaults nach .agent/arch-rules.json
zenit-ops graph-guard /pfad/zum/repo --strict     # Exit-Code 1 bei kritischen Verstößen (ideal für CI)

# 6. (v3) Diagramme & Architecture Digest pipe-fähig exportieren (Mermaid, DOT, Markdown)
zenit-ops graph-export /pfad/zum/repo --format mermaid --cluster community --max-nodes 50 > arch.mmd
zenit-ops graph-export /pfad/zum/repo --format dot --focus internal/server/server.go --hops 2 > server.dot
zenit-ops graph-export /pfad/zum/repo --format markdown --subsystem internal/codegraph > DIGEST.md

# 7. (v3) Zeitlichen Architektur-Verlauf & Drift-Delta im Terminal prüfen
zenit-ops graph-history /pfad/zum/repo --limit 20

# 8. (v4) Strukturierte GQL-Lite-Abfrage in Mikrosekunden & alle 8 Presets anzeigen
zenit-ops graph-query /pfad/zum/repo "kind:file !has:TESTS degree:>4 sort:pagerank limit:20"
zenit-ops graph-query /pfad/zum/repo --presets

# 9. (v4) Frontend↔Backend API Contract Drift prüfen (mit --strict als CI-Gate)
zenit-ops graph-contracts /pfad/zum/repo
zenit-ops graph-contracts /pfad/zum/repo --strict # Exit-Code 1 bei defekten Frontend-API-Aufrufen

# 10. (v1.14.0) Tiefe API-Connections & Method-/Query-Param-Drift prüfen (einzeln, föderiert oder Cross-Workspace)
zenit-ops graph-api /pfad/zum/repo --federated --strict
zenit-ops graph-api --workspaces backend-api,frontend-web --json

# 11. (v1.14.0) Cross-Workspace Multi-Projekt-Graph, Project Dependency Matrix & Cross-Projekt Blast-Radius
zenit-ops graph-federated /pfad/zum/repo
zenit-ops graph-federated --workspaces backend-api,frontend-web,shared-ui --impact "GET /api/orders" --hops 4 --json

# 12. (v4) Zero-LLM 5-Phasen-Implementierungs- & Testplan direkt aus dem Graph erzeugen
zenit-ops graph-plan /pfad/zum/repo \
  --task "OAuth2 PKCE Login und Token-Refresh einführen" \
  --focus internal/server/auth.go \
  --steps 12

# 13. (v5 / v1.14.0 4x) Semantische Datei-Ähnlichkeit & Workspace-weiten Clone-Radar ausführen (0 LLM-Calls)
zenit-ops graph-similar /pfad/zum/repo --file internal/codegraph/gql.go --limit 10
zenit-ops graph-similar /pfad/zum/repo --duplicates --min 0.55 --limit 20 --json

# 14. (v5) In-Memory Git-Ref Architektur-Diff gegen beliebige Git-Referenz ohne Checkout
zenit-ops graph-diff /pfad/zum/repo --base HEAD~1
zenit-ops graph-diff /pfad/zum/repo --base main --json

# 15. (v5) Live End-to-End Performance-Benchmark der Graph Engine (Cold vs. Warm, µs, Note S–C)
zenit-ops graph-bench /pfad/zum/repo
zenit-ops graph-bench /pfad/zum/repo --json

# 16. Token-budgetierten Agent-Brief erzeugen & optional nach .zenit-graph/agent-brief.md schreiben
zenit-ops graph-brief /pfad/zum/repo --tokens 800 --write
zenit-ops graph-brief /pfad/zum/repo --tokens 600 --json

# 17. Legacy .agents/ & .agentsignore nicht-destruktiv auf .agent/ & .agentignore migrieren
zenit-ops migrate-agent /pfad/zum/repo --dry-run
zenit-ops migrate-agent /pfad/zum/repo
```


