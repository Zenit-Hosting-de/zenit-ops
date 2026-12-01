# Code Knowledge Graph Engine v3 Architektur-Guide (`v1.5.0`)

Mit **`v1.5.0`** hebt **Zenit Ops** die vollständig lokal laufende **Code Knowledge Graph Engine (`internal/codegraph`)** auf **Version v3** (**0 LLM-Calls**, keine Python- oder externen Abhängigkeiten). Auf Basis des multi-core-parallelen, inkrementell gecachten v2-Fundaments (AST-/Multi-Language-Analyse, Git-Historien-Intelligenz, PageRank, Tarjan SCC, Blast-Radius, Smart Context Packer mit **70–90 % Token-Ersparnis**, Live Background Watcher & Federated Multi-Repo) ergänzt **Graph Engine v3** emergente **Community-Detection (Modularity $Q$ & Misplaced-File-Erkennung)**, deklarative **Architektur-Guardrails (`.agents/arch-rules.json` + CI `--strict` Gate)**, **zeitlichen Architektur-Verlauf & Drift-Diff (`.zenit-graph/history.jsonl`)**, einen **K-Hop Subgraph-Extraktor & Mermaid/DOT/Markdown-Export** sowie einen persistenten **Hot `GraphIndex` (<0,1 ms Queries) mit Background Startup Pre-Warm**. Der native MCP-Server wächst damit auf **38 Live-Tools** (**15 Code-Graph-Tools**: 4 Core + 6 v2 + 5 neue v3-Tools).

```text
  ┌─────────────────────────────────────────────────────────────────────────────────┐
  │                    ZENIT OPS v1.5.0 — CODE GRAPH ENGINE v3                      │
  │                                                                                 │
  │  1. Multi-Core Parser   → Parallel Worker-Pool + SHA-256/mtime Cache (.json)    │
  │  2. Deep Call-Graph     → CALLS, IMPORTS, INJECTS (Angular DI), USES_TYPE, TEST │
  │  3. Hot GraphIndex      → Persistent <0,1 ms Index + Startup Pre-Warm (bgCtx)   │
  │  4. Graph Analytics     → PageRank, Tarjan SCC Zyklen, Ca/Ce/I, Orphans, A–F    │
  │  5. Git-Intelligenz     → Churn × PageRank Hotspots & Co-Change Coupling        │
  │  6. Impact & Packer     → Blast-Radius / Git-Diff Impact & Smart Context Packer │
  │  7. Communities & Guard → LPAm Modularity Q, Misplaced Files & .agents/arch-rules│
  │  8. History & Export    → .zenit-graph/history.jsonl Drift · K-Hop · Mermaid/DOT│
  │  9. Live Daemon & Multi → Engine.StartWatcher (EventBus SSE) & Federated Graph  │
  │ 10. Interfaces          → /graph UI (5 Tabs) · 15 Graph MCPs (38 ges.) · 7 CLIs │
  └─────────────────────────────────────────────────────────────────────────────────┘
```

> **Strikte Schutzgarantie:** Die gesamte Graph Engine v3 (Parser, inkrementeller Cache, Background Watcher, Startup Pre-Warm, Context Packer, Community-Detector, Architektur-Guardrails, History-Tracker, Diagramm-Exporter, Federated Builder, REST-API, MCP-Tools und CLI) respektiert `config.IsProtectedClaudePath` strikt. Bestehende **`.claude/`-Verzeichnisse und `CLAUDE.md`-Dateien** werden niemals gelesen, indiziert oder verändert. Eigene Artefakte landen ausschließlich in `.zenit-graph/` (`graph.json`, `GRAPH_REPORT.md`, `cache.json`, `history.jsonl`) sowie optional `.agents/arch-rules.json`.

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

## 9. Emergente Community-Detection & Misplaced File Detector (`v1.5.0`)

Während Ordner- und Paketstrukturen die *geplante* Architektur abbilden, deckt **`DetectCommunities`** (`internal/codegraph/communities.go`) die *tatsächlich gewachsene* Architektur direkt aus dem Abhängigkeitsgraphen auf:

- **Weighted Label Propagation (modularity-guided LPAm)**: Gruppiert Code-, Datei-, Paket- und Routen-Knoten deterministisch (sortierte Knotenreihenfolge, bis zu `25` Iterationen) anhand gewichteter Kanten in emergente `GraphCommunity`-Cluster — inklusive `dominantSubsystem`, `nodeCount`, `internalEdges`, `externalEdges`, **Kohäsion (`cohesion`)** und `topNodes`.
- **Newman-Girvan Modularity $Q$ (`-0.5` bis `1.0`)**: Objektive Kennzahl dafür, wie sauber die Codebasis in lose gekoppelte Module zerfällt ($Q \ge 0{,}45$ = stark modularisiert, $Q \ge 0{,}25$ = solide Cluster-Struktur, $Q \le 0$ = hohe Querkopplung).
- **Bridge Nodes (`bridgeNodes`)**: Identifiziert bis zu `12` strukturelle Brückenknoten, die Verbindungen zwischen mehreren Communities vermitteln — ideale Ansatzpunkte für saubere Interfaces oder Entkopplung.
- **Misplaced File Detector (`misplacedFiles`)**: Meldet Dateien, deren aktuelles Verzeichnis/Subsystem (`currentSubsystem`) vom dominanten Subsystem der Community abweicht, in der mindestens **`65 %`** ihrer Abhängigkeiten liegen (`externalAffinity >= 0.65`, mind. `2` Kanten) — inklusive konkretem `suggestedSubsystem` und nachvollziehbarer Begründung.

---

## 10. Deklarative Architektur-Guardrails & CI `--strict` Gate (`v1.5.0`)

Mit **`internal/codegraph/arch_guard.go`** prüft Zenit Ops verbindliche Architektur-Grenzen und Qualitäts-Schwellenwerte deterministisch gegen den Code Knowledge Graph — lokal in `/graph`, per MCP-Tool (`zenit_graph_arch_check`) und als CI-Gate per CLI (`zenit-ops graph-guard --strict`):

- **Regelquelle (`.agents/arch-rules.json` vs. Smart-Defaults)**: Regeln werden im Schema-Version-`1`-JSON unter **`.agents/arch-rules.json`** gespeichert (`.claude/` bleibt strikt gesperrt). Fehlt die Datei, greift automatisch **`DefaultArchRules(g)`** mit projektspezifischen Smart-Defaults (u. a. `no-circular-deps`, `max-file-fan-out`, `max-file-complexity` sowie erkannte Layer-Grenzen wie `internal/config/** → internal/server/**` oder `frontend/src/app/core/** → frontend/src/app/features/**`).
- **5 deklarative Regel-Typen (`kind`)**:

| Regel-Typ (`kind`) | Funktion | Typische Parameter |
| --- | --- | --- |
| `forbid_edge` | Verbietet strukturelle Kanten (`IMPORTS`, `CALLS`, `INJECTS`, `USES_TYPE`, `REFERENCES` oder gefilterte `relations`) zwischen Quell- und Ziel-Muster | `fromPattern`, `toPattern`, optional `relations` |
| `max_cycles` | Begrenzt zirkuläre Abhängigkeiten (Tarjan SCC) im Graph | `threshold` (z. B. `0`) |
| `max_fan_out` | Begrenzt den maximalen ausgehenden Fan-Out pro Datei | `threshold` (Standard `35`), optional `fromPattern` |
| `max_complexity` | Begrenzt die zyklomatische Komplexität einzelner Dateien | `threshold` (Standard `80`), optional `fromPattern` |
| `require_tests` | Fordert eine erkannte `TESTS`-Kante für passende Produktionsmodule | `fromPattern` (Scope-Muster) |

- **Compliance-Bewertung & CI-Gate**: `EvaluateArchRules` liefert `complianceScore` (`0–100`), Note (`A–F`), `passed` (`true` bei `0` kritischen Verstößen), `criticalCount`, `warningCount` sowie konkrete `ArchViolation`-Einträge (`from`, `to`, `relation`, `message`, `suggestion`). Mit **`zenit-ops graph-guard --strict`** bricht eine CI-Pipeline automatisch mit **Exit-Code `1`** ab, sobald ein kritischer Regelverstoß vorliegt; **`--init`** erzeugt `.agents/arch-rules.json` aus den Smart-Defaults.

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

## 14. WebUI (`/graph`) im Überblick (5 Tabs)

Die Oberfläche unter **`/graph`** bündelt alle Engine-v2- und Engine-v3-Funktionen in **5 aufgeräumten Tabs**:

1. **Code Knowledge Graph**:
   - **Live-Watcher & Build-Stats Strip**: Zeigt Live-Status (`Live-Watcher aktiv` / `Pausiert`), Cache-Hit-Rate (`%`), letzte Build-Dauer (`ms` + `Inkrementell`-Hinweis), Architektur-Note (`A–F`), **Watcher An/Aus**, **Jetzt synchronisieren** und bei Multi-Repo-Workspaces den **Federated Multi-Repo Drawer** (inkl. Cross-Layer Links & Unified-Canvas-Umschalter).
   - **Interaktiver Graph Canvas (`<app-graph-canvas>`)**: Zoom (Mausrad & Buttons `40 %–280 %`), Pan (Ziehen), Typ- & Kanten-Filter (`IMPORTS`, `CALLS`, `ROUTES_TO`, `TESTS`, `INJECTS`, `CO_CHANGES_WITH`), Knoten-Limit (`40`/`80`/`140`), **„Nur Nachbarschaft“**-Fokusmodus, PageRank-skalierte Knoten, God-Node-/Seed-/Impact-/Pfad-Markierungen und Live-Hover-Tooltip.
   - **Inline Node-Inspector, Graph-Abfrage, Pfad-Tracer (`A → B`), God Nodes & Subsystem-Cluster**.
2. **Architektur, Impact & Packer (`<app-graph-analytics>`)**:
   - **Architektur & Hotspots**: Health-Note `A–F`, Tarjan-Zyklen, Architektur-Findings inkl. **1-Klick „Mit KI refactoren“**, Git Churn × PageRank Danger-Hotspots, Temporale Co-Change-Kopplung, Orphans und Robert-C.-Martin-Subsystem-Tabelle.
   - **Blast-Radius & Impact**: Ziel-basierter Simulator + **1-Klick „Aktuellen Git-Diff prüfen“**, Risiko-Bewertung, betroffene Routen/Tests/Co-Changes, kopierbare Test-Befehle und direkte Canvas-Synchronisation.
   - **Smart Context Packer & Symbol-Lookup**: Token-Budget-Auswahl (`1.500`–`16.000` Tokens), Token-Ersparnis-Anzeige, kopierbares Prompt-Markdown sowie exakte Symbol-Suche mit `file:line`, Callers, Callees und Tests.
3. **Guardrails, Communities & Export (`<app-graph-v3-studio>` — neu in `v1.5.0`)**:
   - **Architektur-Guardrails**: Compliance-Note (`A–F`, `0–100`), Regelquelle (`.agents/arch-rules.json` vs. Smart-Defaults), Verstöße-Tabelle mit **„Im Graph zeigen“** & direktem Knoten-Sprung, Inline-Regel-Editor für alle 5 Regel-Typen + 1-Klick Speichern in `.agents/arch-rules.json`.
   - **Communities & Fehlplatzierung**: Modularity-$Q$-Score, emergente Cluster-Karten mit Kohäsions-Meter, Bridge-Nodes und Misplaced-File-Tabelle inkl. Umzugs-Empfehlung (`suggestedSubsystem`) und Canvas-Highlight.
   - **Verlauf & Drift**: Chronologisches Health-Trend-Balkendiagramm aus `.zenit-graph/history.jsonl`, Drift-Delta-Badges (`Health`, `Zyklen`, `Knoten`, `Kanten`, `Neue Hubs`) und Checkpoint-Tabelle.
   - **Subgraph & Export**: K-Hop Subgraph-Extraktor (`both`/`callers`/`callees`, `1–4` Hops, direkte Canvas-Markierung) sowie Diagramm-Exporter (**Mermaid**, **Graphviz DOT**, **Markdown Digest**) mit Cluster-Wahl, Kopieren & Datei-Download (`.mmd`, `.dot`, `.md`).
4. **Optimales AI-Repo-Setup**: AI-Readiness-Audit (`0–100 %`), Checkliste & 1-Klick nicht-destruktive Repo-Optimierung.
5. **Context-Guard & Handoff**: Live-Kontext-Druck-Monitor, Handoff-Erstellung & 1-Klick-Fortsetzen in frischer Session.

---

## 15. Alle 15 Code-Graph MCP-Tools (38 Live-MCP-Tools gesamt)

Über `zenit-ops mcp` stehen externen AI-Agenten (**Antigravity, Claude Code, Codex, Gemini CLI, Cursor**) alle **15 Code-Graph-Tools** (4 Core + 6 Engine v2 + 5 neue Engine-v3-Tools) als native JSON-RPC-2.0-Tools zur Verfügung:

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

### 5 Neue Engine-v3-Tools (`v1.5.0`)
| MCP-Tool | Zweck | Parameter |
| --- | --- | --- |
| `zenit_graph_subgraph` | Fokussierte K-Hop Subgraph-Extraktion (`both`/`callers`/`callees`) inkl. Entrypoints, Leaves & Mermaid-Diagramm | `seeds` (`string[]`, erforderlich), `direction` (`both`\|`callers`\|`callees`), `maxHops` (`1–4`), `maxNodes` (`5–120`), `relations` (`string[]`) |
| `zenit_graph_arch_check` | Prüft deklarative Architektur-Guardrails (`.agents/arch-rules.json` oder Smart-Defaults) inkl. Compliance-Score, Note `A–F` & Verstößen | `includeRules` (`bool`, optional) |
| `zenit_graph_communities` | Emergente Community-Detection (LPAm), Newman-Girvan Modularity $Q$, Bridge-Nodes & Misplaced-File-Erkennung | *(keine)* |
| `zenit_graph_history` | Protokolliert aktuellen Checkpoint in `.zenit-graph/history.jsonl` und liefert chronologischen Verlauf + Drift-Delta (`improving`/`stable`/`degrading`) | `limit` (`int`, optional, Standard `30`) |
| `zenit_graph_export` | Exportiert Gesamtgraph, Subsystem oder K-Hop-Fokus als Mermaid, Graphviz DOT oder Markdown Architecture Digest | `format` (`mermaid`\|`dot`\|`markdown`), `focus`, `subsystem`, `maxHops`, `maxNodes`, `clusterBy` (`subsystem`\|`community`\|`none`), `relations` |

### Gesamtübersicht aller 38 nativen MCP-Tools (`v1.5.0`)
- **Code Knowledge Graph (15)**: `zenit_graph_query`, `zenit_graph_path`, `zenit_graph_explain`, `zenit_graph_report`, `zenit_graph_impact`, `zenit_graph_diff_impact`, `zenit_graph_context_pack`, `zenit_graph_analytics`, `zenit_graph_symbol`, `zenit_graph_hotspots`, **`zenit_graph_subgraph`**, **`zenit_graph_arch_check`**, **`zenit_graph_communities`**, **`zenit_graph_history`**, **`zenit_graph_export`**
- **Browser, E2E-QA & Audits (9)**: `zenit_browser_navigate`, `zenit_browser_dom`, `zenit_browser_click`, `zenit_browser_type`, `zenit_browser_eval`, `zenit_browser_screenshot`, `zenit_browser_console`, `zenit_browser_test`, `zenit_browser_audit`
- **DevStack, Worktrees & EnvVault (5)**: `zenit_service_list`, `zenit_service_logs`, `zenit_worktree_list`, `zenit_worktree_create`, `zenit_env_check`
- **API Endpoint Studio (2)**: `zenit_api_routes`, `zenit_api_request`
- **KI-Umgebungs-Architekt (2)**: `zenit_env_analyze`, `zenit_env_status`
- **Langzeit-Speicher (2)**: `zenit_memory_search`, `zenit_memory_save`
- **Task-Board (2)**: `zenit_tasks_list`, `zenit_task_update`
- **Handoff & Context-Guard (1)**: `zenit_handoff_latest`

---

## 16. REST-API-Referenz (Graph Engine v2 & v3)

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
| `GET /api/workspaces/{id}/graph/federated` | Aggregierter Federated Multi-Repo Graph inkl. `crossLayerLinks` & `unified`-Graph |
| `POST /api/workspaces/{id}/graph/ai-refactor` | Startet einen KI-Refactoring-Job in `/mission-control` auf Basis der Architektur-Findings |
| `GET /api/workspaces/{id}/graph/communities` | **(v3)** Emergente Communities (LPAm), Modularity $Q$, Bridge-Nodes & Misplaced Files (`?layer=...`) |
| `GET /api/workspaces/{id}/graph/arch-guard` | **(v3)** Bewertet Architektur-Guardrails aus `.agents/arch-rules.json` oder Smart-Defaults (`?layer=...`) |
| `PUT /api/workspaces/{id}/graph/arch-guard/rules` | **(v3)** Validiert & speichert Regeln in `.agents/arch-rules.json` und liefert den aktualisierten Guard-Report zurück |
| `GET /api/workspaces/{id}/graph/history?limit=30` | **(v3)** Zeichnet aktuellen Checkpoint auf und liefert chronologischen Verlauf inkl. Drift-Delta (`?layer=...`) |
| `POST /api/workspaces/{id}/graph/subgraph` | **(v3)** K-Hop Subgraph-Extraktion über Hot `GraphIndex` (`seeds`, `direction`, `maxHops`, `maxNodes`, `relations`, `layer`) |
| `POST /api/workspaces/{id}/graph/export` | **(v3)** Diagramm-/Digest-Export (`format`: `mermaid`\|`dot`\|`markdown`, `focus`, `subsystem`, `maxHops`, `maxNodes`, `clusterBy`, `layer`) |
| `GET /api/graph/watcher/status` | Live-Status des Background Graph Watchers (Repos, Auto-Builds, Cache-Hit-Rate, Laufzeit) |
| `POST /api/graph/watcher/toggle` | Aktiviert oder pausiert den Background Graph Watcher (`{ "enabled": true\|false }`) |
| `POST /api/workspaces/{id}/graph/watcher/sync` | Löst sofort eine inkrementelle Synchronisation des Workspace-Graphen aus |

---

## 17. CLI-Referenz (`graph`, `graph-impact`, `graph-health`, `graph-pack`, `graph-guard`, `graph-export`, `graph-history`)

Alle Kernfunktionen der Graph Engine v2 & v3 stehen direkt im Terminal, in CI-Pipelines und für Git-Hooks bereit:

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

# 5. (v3) Deklarative Architektur-Guardrails initialisieren & als CI-Gate prüfen
zenit-ops graph-guard /pfad/zum/repo --init       # schreibt Smart-Defaults nach .agents/arch-rules.json
zenit-ops graph-guard /pfad/zum/repo --strict     # Exit-Code 1 bei kritischen Verstößen (ideal für CI)

# 6. (v3) Diagramme & Architecture Digest pipe-fähig exportieren (Mermaid, DOT, Markdown)
zenit-ops graph-export /pfad/zum/repo --format mermaid --cluster community --max-nodes 50 > arch.mmd
zenit-ops graph-export /pfad/zum/repo --format dot --focus internal/server/server.go --hops 2 > server.dot
zenit-ops graph-export /pfad/zum/repo --format markdown --subsystem internal/codegraph > DIGEST.md

# 7. (v3) Zeitlichen Architektur-Verlauf & Drift-Delta im Terminal prüfen
zenit-ops graph-history /pfad/zum/repo --limit 20
```
