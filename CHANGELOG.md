# Changelog

Alle nennenswerten Änderungen an **Zenit Ops (`zenit-ops`)** werden in dieser Datei dokumentiert.

Das Format basiert auf [Keep a Changelog](https://keepachangelog.com/de/1.1.0/), und dieses Projekt folgt [Semantic Versioning](https://semver.org/lang/de/).

---

## [Unveröffentlicht]

### Sicherheit
- **Host-Prüfung gegen DNS-Rebinding**: Anfragen mit fremdem `Host`-Header werden mit 403 abgewiesen. Erlaubt sind Loopback-Namen, lokale Interface-IPs, `LocalURL`/`LANURL`, der Rechnername sowie Namen aus **`ZENIT_ALLOWED_HOSTS`** (kommagetrennt, z. B. für Reverse-Proxy- oder Tailscale-Namen). Token-freier Zugriff gilt nur noch bei Loopback-Peer **und** Loopback-`Host`.
- **Zugangscode**: `?token=` wird nur noch auf den Stream-Routen (`/api/events/ws`, `/api/events/stream`, `/api/ssh/{id}/ws`) akzeptiert; `ZENIT_OPS_TOKEN` wird nicht mehr an Agenten-CLIs vererbt.
- **Webhooks** lassen sich nur mit Secret aktivieren; Zustellungen ohne Secret werden mit 401 abgelehnt.
- **Forge-Token** gehen nur an den zur Instanz passenden Host (`api.<host>` erlaubt); bei Hostwechsel wird das gespeicherte Token verworfen.
- **Read-only wird durchgesetzt**: Antigravity- und Gemini-Läufe (kein `--dangerously-skip-permissions`, keine Flag-artigen Modellnamen), SSH-Read-only-Gruppen (auch bei direktem Host-Exec, kubectl über SSH; kein interaktives Terminal), DB-Abfragen (keine psql-Backslash-Befehle, `default_transaction_read_only`).
- **Kubernetes**: Geschützte Namespaces gelten auch für Neustart, Skalieren und Pod-Löschen (in `default` nur, wenn ausdrücklich geschützt); Änderungen werden abgelehnt, wenn der gewählte Kontext nicht der aktive ist. Die kubectl-Konsole lässt nur eingebaute Befehle zu und verweigert u. a. Plugins, `cp`, `kustomize`, `drain`, `taint`, `certificate`, `edit`, `proxy`, `port-forward`, `config view`/`set*`, `create token`, Secret-Zugriffe, `--raw`, `--server`, `--token`, `--as*`, `--kubeconfig`, Datei-Ausgabeformate (`-o …-file=`), `--from-file`, `-v` ab 8 sowie Änderungen ohne expliziten, ungeschützten Namespace. Wert-Flags vor einem mit `-` beginnenden Wert müssen als `--flag=wert` geschrieben werden (z. B. `--tail=-1`).
- **MCP-Tools** können Schutzregeln nicht mehr lockern: kein Überschreiben von Personas, kein Hochstufen der Zugriffsstufe, keine Selbst-Freigabe von Approval-Gates, kein Auto-Merge-Override, kein Force-Push. `zenit_self_promote` ist nur aktiv, wenn im Datenverzeichnis die Datei **`allow-mcp-self-promote`** liegt. Die MCP-Probe führt Befehle aus `.agent/mcp.json` erst nach Bestätigung aus (CLI: `--yes`).
- **Browser-Automation**: Jede Anfrage des gesteuerten Chrome läuft durch den SSRF-Schutz (eigene Admin-API, Cloud-Metadata); Chrome startet mit Sandbox (abschaltbar per **`ZENIT_BROWSER_NO_SANDBOX=1`**, automatisch als root); Seiten-Downloads sind deaktiviert.
- **Git**: Pfade werden wörtlich behandelt (`GIT_LITERAL_PATHSPECS`), Refs und Remotes validiert und mit `--` abgetrennt; der Konflikt-Editor erreicht `.git/` nicht mehr; Klon- und Init-Ziele sind eingegrenzt.
- **Symlinks und Zugangsdaten**: `.agent/`-Dateien, Harness-Dokumente, Graph-Artefakte und die KI-Umgebungs-Einrichtung folgen keinen Symlinks aus dem Workspace heraus; `.git-credentials`, `.netrc`, `.aws`, `.kube`, `.gnupg` u. a. sind als geschützte Pfade nicht lesbar.
- **Secrets** werden vollständig maskiert (EnvVault, API-Studio, Env-Werte eigener Provider); DB-Passwörter stehen nicht mehr in Kommandozeilen.
- **Release-Workflow**: Tag-Eingabe wird validiert, bestehende Release-Assets werden nicht überschrieben.
- **Webhooks**: Wiederholte Zustellungen (gleicher signierter Inhalt oder gleiche Delivery-ID) werden erkannt und nur einmal verarbeitet.
- **Budgets**: Übergroße, negative oder ungültige Token- und Kostenwerte aus CLI-Ausgaben können Budgets nicht mehr aushebeln; gleichzeitig startende Läufe werden gegen das Limit gezählt (jeder Start der letzten zwei Minuten pauschal mit 1 %).
- **Analysierte Repositories**: Größen- und Symlink-Prüfungen beim Lesen von Manifesten und Konfigurationsdateien; Obergrenzen für Graph-Abfragen (GQL: 512 Byte, 32 Terme) und Analysen; der Post-Commit-Hook führt kein im Repo versioniertes Skript mehr aus.
- **Schreibende Routen** (`export`, `graph/brief?write=true`, `graph/history`, `graph/intel?refresh=true`, `forge/releases/plan?fetchTags=true`) sind jetzt `POST`; die `GET`-Formen lesen nur noch.
- **Health-Checks** auf den eigenen Zenit-Ops-Port werden auch nach Weiterleitungen gesperrt (Prüfung beim Verbindungsaufbau).
- **Claude-Adapter**: Tool-Ergebnisse werden nicht mehr als Rohinhalt (z. B. gelesene Dateien) weitergereicht, nur noch mit ihrer Größe.

### Geändert
- **Auto-Deploy** läuft nur für Profile mit `autoDeploy` und ohne Freigabepflicht (`prod` nie automatisch); SSH-Deploy-Ziele müssen exakt benannt sein.
- **Verifier**: Fehler oder fehlendes Urteil ergeben `UNVERIFIED` und blockieren Auto-Merge, Auto-PR und Auto-Deploy.
- **Read-only-Auto-Revert** sichert betroffene Dateien vorher nach `<Datenverzeichnis>/readonly-reverts/` (14 Tage); Worktree-Aufräumen sichert offene Änderungen per WIP-Commit, `keepWorktree` wird beachtet.
- **Autopilot** parkt Tasks nach ausgeschöpften Retries, statt sie endlos neu zu starten; Event-Automationen feuern nicht mehr per Timer; `pipeline.completed` wird ausgelöst (nicht für Pipeline-Automationen).
- **CLI**: Flag-Parsing über die Go-Standardbibliothek. Fehlermeldungen bei falschen Flags sind die von `flag`; `--` beendet die Flags; Bool-Werte nur `true`/`false`/`1`/`0`; Positionspfad und Pfad-Flag gleichzeitig ist ein Fehler.
- **Oberfläche**: Rückfragen vor zerstörerischen Aktionen; Speichern ist nach fehlgeschlagenem Laden gesperrt; Daten eines anderen Workspace werden nach einem Wechsel verworfen.
- **Laufzustand** wird außerhalb der Engine-Sperre und mit fsync geschrieben.
- **Start aus der Oberfläche** gilt als Freigabe einer Start-Ebene mit Freigabepflicht; Starts über API, MCP oder CLI warten weiterhin auf die Freigabe.
- **Auto-Merge-Ergebnis** (`autoMergeStatus`, `autoMergeError`, `autoPrError`) wird am Lauf gespeichert und in der Pipeline-Ansicht angezeigt. Der Autopilot setzt Tasks erst nach tatsächlichem Merge auf Done; bleibt das Ergebnis nach einem Neustart 15 Minuten offen, geht der Task zur manuellen Prüfung auf Review.
- **Kosten**: Wiederholungen nach vorübergehenden Fehlern (z. B. 429) wechseln nicht mehr auf ein teureres Modell; der Verifier hält das Kostenlimit pro Lauf ein; Retry kann das Limit anheben („Retry mit höherem Kostenlimit“, der neue Wert muss über dem bisherigen liegen). Budget-Sperren zeigen kein Antwortfeld mehr.
- **Verifier-Fix-Loop**: Hat der Fix nichts geändert, wird das bisherige Urteil übernommen statt erneut geprüft; der Fixer erhält die vorherigen Befunde.
- **Fehlerursache** steht in `lastError` und im Fehlerbanner; Auto-Heal und Fixer bekommen das Ende der Ausgabe und das Ergebnis der vorherigen Ebene.
- **Neustart**: An einem Freigabe-Gate geparkte Läufe bleiben erhalten; während Verifier oder Synthese unterbrochene Läufe lassen sich fortsetzen.
- **Webhooks**: Konfiguration und Zustellprotokoll in den Automationen; wiederholte Zustellungen erscheinen im Protokoll als `duplicate`.
- **Pipeline-Ansicht**: Abbrechen und Ablehnen mit Rückfrage; die Laufauswahl gruppiert Läufe, die eine Aktion brauchen.
- **Startbanner** zeigt bei Bindung an Loopback keine LAN-URL mehr an.

### Behoben
- Engine-Deadlock beim Retry nach Layer-Änderung, verlorene `.agent/rules` in Worktree-Layern, hängende Hooks bei überlangen Ausgabezeilen, Blueprint-Import mit Feldverlust, `daemon stop` auf fremde Prozesse, Speichern des eigenen Providers löschte dessen API-Keys, Out-of-Memory durch Geräte-Symlinks im analysierten Repo.
- Ein fehlschlagender Post-Hook einer Nachbar-Ebene oder ein veralteter abgebrochener Worker beendet den Lauf nicht mehr, solange andere Ebenen noch laufen.
- Ablehnen einer Freigabe lässt die anfragende, fertige Ebene auf `DONE`; übersprungene Ebenen nennen den Grund; wiederverwendete Worktrees behalten ihren Basis-Branch; bei losgelöstem HEAD wird der Worktree auf den Commit gepinnt.
- Pipeline-Merge, Auto-Merge sowie Subagent-Merge, -Squash und -Cherry-Pick funktionieren ohne konfigurierte Git-Identität; unversionierte Dateien im Ziel blockieren den Subagent-Merge nicht mehr; `git_sync` meldet beim Checkout eines vorhandenen lokalen Branches den echten Fehler.
- Ein erneuter Task-Start löscht den alten `lastError`; im Agent-Modus gestartete Tasks wechseln nach Abschluss auf Review statt dauerhaft „In Arbeit“ zu bleiben.

### Bekannte Grenzen
- Die kubectl-Konsole filtert auf Kommandozeilen-Ebene. Das hält Versehen und bekannte Umgehungen auf, ist aber keine vollständige Grenze: Cluster-weite Objekte (Nodes, CRDs, ClusterRoleBindings), privilegierte Pods und Manifeste aus Dateien oder URLs lassen sich so nicht zuverlässig eingrenzen. Für eine harte Grenze die Konsole mit einer auf Namespaces beschränkten kubeconfig (RBAC) betreiben.
- Agenten laufen als derselbe Betriebssystem-Nutzer wie Zenit Ops und können die Admin-API über Loopback direkt aufrufen. Read-only und die MCP-Sperren schützen vor Versehen und einfacher Fehlleitung, sind aber keine harte Grenze gegen einen böswilligen Agenten; dafür ist eine Sandbox auf Betriebssystem-Ebene nötig.

---

## [v1.21.0] - 2026-12-04

### Neue Funktion: Vereinheitlichte Aufgaben & Tickets mit KI-Erstell-Hilfe, Auto-Triage & 1-Klick-Fix
- **Unified Aufgaben & Tickets (`/tasks` „Aufgaben & Tickets“ & `/goals`, `internal/tasks/`)**:
  - Jede Aufgabe ist zugleich ein Ticket mit konfigurierbarer **Kategorie** (`task`, `bug`, `incident`, `feature`, `chore`, `support`), `source` und **`autoTriage`** („KI automatisch prüfen lassen“).
- **KI-Erstell-Hilfe (`POST /api/workspaces/{id}/tasks/assist`)**:
  - Wandelt Rohtext, Fehlermeldungen oder Ideen deterministisch (inkl. CodeGraph-Kontext) in einen editierbaren Entwurf um (Titel, Beschreibung, Kategorie, Priorität, Ziel-Layer, Tags, betroffene Dateien, Auto-Triage-Empfehlung).
- **Automatische KI-Triage (`POST /api/workspaces/{id}/tasks/{taskId}/triage` & automatisch bei Eingang)**:
  - Prüft eingehende Tickets mit aktiviertem `autoTriage` automatisch non-destruktiv (Read-Only + CodeGraph-Fallback) und speichert **Ist-Zustand** (`triageSummary`), **Ursache** (`triageRootCause`), **Fix-Vorschlag** (`triageFixPlan`) und **betroffene Dateien** (`triageAffectedFiles`).
- **1-Klick-Fix (`POST /api/workspaces/{id}/tasks/{taskId}/fix`)**:
  - Startet direkt per Klick auf **`Fix starten`** eine fokussierte Fix-Pipeline inkl. Triage-Kontext, isoliertem Worktree, Verifier und konfiguriertem Auto-Merge.

---

## [v1.20.0] - 2026-12-04

### Neue Funktionen
- **Goals & Autopilot (`/goals`, `internal/autopilot/`)**:
  - Zielbasierte Multi-Repo-Orchestrierung mit abhängigkeitsgeordneten Tasks, paralleler Ausführung, automatischem Retry, Verifier-Fix-Loops und Budget-Auto-Recovery (`CanResumeBudgetBlocked`).
  - **Konfigurierbarer Auto-Merge nach Verifier-PASS**: Frei konfigurierbarer `autoMergeTargetBranch` (Standard `develop`) und konfigurierbare `protectedBranches` (Standard `main, master, prod, production, release/*, hotfix/*` inkl. `prefix/*`-Globs), Erkennung bereits committeter Worktrees (`commitsAheadOfBranch`) sowie persistierte Auto-Merge-History auf jedem `PipelineRun`.
- **Environments & DB Studio (`/environments`, `internal/environments/`, `internal/sshclient/tunnel.go`)**:
  - Verwaltung von Prod-/Staging-/Dev-Umgebungen mit Health-Checks, Kubernetes-Anbindung (Lazy-Load), Browser-Test-Credentials, Knowledge-Base und sicherer PostgreSQL-Abfragekonsole (inkl. SSH-Tunnel- & K8s-over-SSH-Transport und Produktions-Schreibschutz).
- **Kubernetes-over-SSH & konfigurierbare Guardrails (`/kubernetes`, `internal/k8s/ssh_transport.go`, `internal/mcp/k8s_tools.go`)**:
  - Remote-`kubectl` über SSH-Hosts, Auto-Discovery von `~/.kube/*.config`, Nodes-Tab, abgesicherte `kubectl`-Konsole mit frei konfigurierbaren `protectedNamespaces` und Test-Namespace sowie 3 neue MCP-Tools (`zenit_k8s_nodes`, `zenit_k8s_exec`, `zenit_k8s_create_namespace`).
- **Webhooks & Event-Trigger (`internal/webhooks/`, `internal/server/webhook_handlers.go`)**:
  - Eingehende GitHub-/GitLab-Webhooks & Event-Trigger für automatische Pipelines.

### Verbesserungen & Bugfixes
- **Provider, Live-Logs & Telemetrie (`internal/providers/adapters.go`, `internal/pipeline/`, `internal/telemetry/`)**:
  - `AntigravityAdapter`: `--output-format stream-json` + `--dangerously-skip-permissions` Turbo-Mode (opt-out über `ZENIT_AGY_NO_TURBO=1` / `--sandbox`), Zeilenpufferung für `text_delta`, deduplizierte Tool-Step-Statuszeilen für `/live` sowie kumulative `liveUsage`-Previews ohne Doppelzählung im `Telemetry Tracker`.
  - `RunCostSummary` summiert `totalCostUsd`, `totalTokensIn` und `totalTokensOut`; `computeRunDurationSec` schließt stundenlange `BLOCKED`/`AWAITING_APPROVAL`-Wartezeiten bei Resumes aus; `CacheReadTokens` werden im Budget-Token-Limit-Zähler nicht mehr fälschlich gegen das Token-Limit gezählt.
  - Robuster Steuerer-JSON-Plan-Parser (`parseHubDispatchPlan`), Diff-gescopte Go-Post-Hooks (`hook_heal.go`), gehärtete Diff-Review-Secret-Erkennung (`internal/reviewer/`) und Autopilot-Schutz gegen Abort-Retry-Loops & Orphan-Pipelines.
- **SSH-Client (`internal/sshclient/sshclient.go`)**: Explizite `HostKeyAlgorithms`-Priorisierung für gepinnte Host-Keys + paralleler Flotten-Health-Check & RAM-Key-Unlock-Banner auf `/ssh`.
- **UI-Dichte & Produkt-Neutralität (`frontend/src/`, `internal/`, `docs/`)**:
  - Einzeilige 41-px-Topbar, kompakte Sidebar-CTA, eingeklappte Erstellungs-/Diagnose-Blöcke auf `/cockpit`, `/goals`, `/pipelines`, `/kubernetes` und `/environments` sowie vollständige Entfernung projektspezifischer Hardcodings.

---

## [v1.19.0] - 2026-12-03

### Neue Funktion: Vollständige In-App Self-Improvement-Integration (WebUI Studio, Cross-Platform Go-Engine, Autonomer Compile→Fix-Loop, CLI & 80 MCP-Tools)
- **Neues In-App Self-Improvement Studio (`/self-dev`, Sidebar *Steuerzentrale*, `Ctrl+K` & Shortcut `g i`)**:
  - **Automatische Self-Hosting-Erkennung (`internal/selfdev/detect.go`)**: Erkennt geclonte `zenit-ops`-Workspaces automatisch (inkl. kompaktem **„Zenit Ops Self-Hosting erkannt“-Banner** direkt im `/cockpit` mit 1-Klick-Start für Dev-Stack & 6-Gate-Verify) und zeigt Live-Status von Git-Branch/Dirty, Go/Node/npm/`node_modules`/Chrome-Toolchain, `.agent/`-Harness, isoliertem Dev-Stack (`:3334`/`:4200`), Produktiv-Daemon (`:3333`) sowie Ziel-Binary & `*.prev`-Backup.
  - **Autonomer Closed-Loop Self-Improve-Runner (`internal/selfdev/autoloop.go`)**: Aufgabe eingeben (`Ctrl+Enter` oder Preset-Chips), Provider/Modell & Max-Auto-Fix-Runden (`1–5`) wählen — Zenit Ops implementiert die Änderung, führt alle Compiler-/CSS-/Test- & optionalen Browser-E2E-Gates aus, füttert bei Fehlern exakte `datei:zeile`-Compiler-/Test-/Browser-Fehler über die native CLI-Session (`--resume`/`--conversation`) zurück in die nächste Auto-Fix-Runde, prüft final immer mit `-race` und meldet bei 100 % Grün **`READY_TO_PROMOTE`** (inkl. Live-Stepper, Streaming-Konsole, globaler Attention-Bar & optionalem Auto-Promote).
  - **1-Klick Dev-Stack, Compiler-Verify & Safe Self-Promote mit Rollback**: Startet/stoppt `zenit-dev-backend` (`:3334`) & `zenit-dev-frontend` (`:4200`) per 1 Klick, führt Voll-Verifikation, `+ Browser-E2E`, Schnell-Verify oder reinen CSS-Token-Audit mit Echtzeit-EventBus-Fortschritt aus und bietet `ZDialog.confirm`-geschütztes **Safe Self-Promote** (inkl. Pre-Swap Ephemeral-`/api/health`-Boot-Check & `*.prev`-Backup) sowie **1-Klick-Rollback auf `*.prev`**.
- **Plattformübergreifende Go-Core-Engine (`internal/selfdev/` — Linux, macOS & Windows ohne Bash-Pflicht)**:
  - **Pure-Go CSS & `zenit-ui` Token Audit (`css_audit.go`)**: Exakte 1:1-CI-Parität ohne `grep`, inklusive Zeilen- & Regel-Diagnostik.
  - **Pure-Go Frontend-Embed & Cross-Platform Verifier (`verify.go`)**: `npx ngc`, `npm run build`, plattformübergreifende Kopie nach `internal/webui/dist/`, `go vet`, `go test -count=1 -race`, Single-Binary-Smoke-Check (`version` + `doctor --json`) und Live-Headless-Chromium-Audits auf `/cockpit`, `/chats` & `/self-dev`.
  - **Atomares Self-Promote & Auto-Rollback (`promote.go`)**: Pre-Swap-Healthcheck auf temporärem Port, atomares `*.prev`-Backup, Daemon-Neustart mit `/api/health`-Prüfung und automatischem Rollback bei Fehlschlag sowie persistente Run-Historie (`~/.zenit-ops/selfdev/<wsId>.json`).
- **10 neue REST-API-Endpoints, 4 Go-CLI-Subcommands & 3 neue MCP-Tools (80 Live-Tools)**:
  - **REST API (`internal/server/selfdev_handlers.go`)**: `GET /status`, `POST /devstack/{start,stop}`, `POST /verify`, `POST /auto-improve`, `POST /promote`, `POST /rollback`, `GET /runs`, `GET /runs/{runId}`, `POST /runs/{runId}/cancel` unter `/api/workspaces/{id}/self-dev/*`.
  - **Cross-Platform CLI (`internal/cli/selfdev_commands.go`)**: `zenit-ops self-status`, `zenit-ops self-verify`, `zenit-ops self-promote [--rollback]` und `zenit-ops self-improve "<aufgabe>"` inkl. Bash/Zsh/Fish/PowerShell-Completion & `--json`.
  - **3 neue native MCP-Tools (`internal/mcp/selfdev_tools.go` — 80 Live-Tools gesamt)**: **`zenit_self_status`**, **`zenit_self_verify`** und **`zenit_self_promote`** (mit sicherem `noRestart: true`-Standard für Agenten) — direkt freigeschaltet in `.agent/agents/self-improver.md` & `.agent/browser-scenarios.json` (`zenit-self-dev-studio` + 8-Routen-Walkthrough).

---

## [v1.18.0] - 2026-12-03

### Neue Funktion: Turnkey Self-Improvement Harness — Zenit Ops direkt in Zenit Ops weiterentwickeln
- **Repo-Bundled DevStack Services (`.agent/services.json`, `internal/devstack/discover.go`)**:
  - `DiscoverServices` liest jetzt deklarative Projekt-Services direkt aus `<repo>/.agent/services.json` (`mode: "override"` oder `"merge"`, automatische Auflösung relativer `workingDir`- und `ZENIT_OPS_HOME`-Pfade, deterministische IDs & `dependsOn`).
  - Vorkonfiguriert für konfliktfreie Self-Development-Sessions neben laufender `:3333`-Instanz: **`zenit-dev-backend`** (`:3334` mit isoliertem `ZENIT_OPS_HOME=.zenit-dev-home`) und **`zenit-dev-frontend`** (`:4200 → :3334` Live-Reload via `npm run start:dev`).
- **Repo-Bundled Browser-E2E-Szenarien (`.agent/browser-scenarios.json`, `internal/browser/testrunner.go`, `internal/server/browser_handlers.go`)**:
  - `ListScenariosForWorkspace` kombiniert benutzerdefinierte Workspace-Szenarien automatisch mit versionierten Repo-Szenarien aus `.agent/browser-scenarios.json` (User-Szenarien behalten Vorrang bei doppelter ID; unterstützt sowohl `{"scenarios": [...]}` als auch rohe Arrays).
  - Enthält 3 sofort ausführbare E2E-Szenarien in `/browser`: **`zenit-smoke-cockpit`** (`.ops-shell` & `.ops-topbar`, 0 Console-/Network-Errors + Screenshot), **`zenit-repo-chats-e2e`** (`/chats` + nicht-leerer `main#inhalt`) und **`zenit-core-routes-walkthrough`** (alle 7 Kernrouten `/cockpit`, `/chats`, `/pipelines`, `/tasks`, `/graph`, `/services`, `/providers`).
- **Turnkey `.agent/` Self-Improvement-Harness & Spezialisten-Subagents**:
  - **`.agentignore`**: Blendet Build-Artefakte, Caches, Lockfiles und `.zenit-dev-home/` token-sparend für Agenten und CodeGraph aus.
  - **`.agent/quality.json` (`mode: "override"`)**: Alle 6 exakten CI- & Compiler-Gates auf 1 Klick in `/cockpit` oder `zenit-ops quality --strict` — CSS & `zenit-ui` Token Audit, Angular Typecheck (`ngc`), Angular Production Build & `internal/webui/dist`-Embed, `go vet ./...`, `go test -count=1 -race ./...` und Single-Binary-Compiler-Check.
  - **`.agent/mcp.json`**, **`.agent/AGENTS.md`** & **`.agent/rules/`**: Portabler 77-Tool-MCP-Eintrag (`zenit-ops mcp`), Architektur-/Self-Dev-Handbuch sowie verbindliche Regeln (`01-zenit-ui-tokens.md` mit exaktem CI-Regex & semantischen Tokens, `02-self-improvement-loop.md` mit 5-Schritte-Closed-Loop-Protokoll).
  - **8 fertige Spezialisten-Subagents (`.agent/agents/*.md`)**: Neuer autonomer **`self-improver`** (CodeGraph → Implementierung → 6-Gate-Compiler/Tests → Live-Browser-QA auf `:4200`/`:3334` → Safe Promote), vorkonfigurierter **`qa-browser-tester`** (`:4200`/`:3334`) sowie `backend-engineer`, `frontend-engineer`, `code-quality`, `security-auditor`, `ui-ux-reviewer` und `architect`.
- **Isolierter Angular-Proxy, Self-Dev-/Verify-/Promote-Skripte & Makefile-Targets**:
  - **`frontend/proxy.dev.json`** & neue `package.json`-Skripte (`start:dev` auf `:4200 → :3334`, `typecheck` via `ngc --noEmit`).
  - **`scripts/self-dev.sh`** (`make dev`): Startet isoliertes Go-Dev-Backend (`:3334`, `.zenit-dev-home`) + Angular Live-Reload (`:4200`) ohne Konflikt mit `:3333`.
  - **`scripts/self-verify.sh`** (`make verify`, `make verify-browser`, `make css-audit`): Vollständiges lokales 1:1-CI- & Compiler-Gate inkl. `--fast`, `--css-only`, `--skip-tests` sowie `--browser` (Live-Headless-Audit gegen temporäre Binary).
  - **`scripts/self-promote.sh`** (`make promote`): Verifiziert, baut und tauscht die lokale `zenit-ops`-Binary atomar aus (`*.prev`-Backup), startet den Daemon neu, prüft `/api/health` und führt bei Fehlschlag ein **automatisches Rollback auf `*.prev`** aus.

---

## [v1.17.0] - 2026-12-03

### Neue Funktion: Automatische Fragen- & Antwort-Extraktion in Repo-Chats (`/chats`)
- **Strukturierte CLI-Tool- & Markdown-Extraktion (0 LLM-Calls, Deutsch & Englisch)**:
  - **Tool-Calls (`internal/providers/adapters.go`)**: Extrahiert strukturierte Rückfragen & Auswahloptionen direkt aus `AskUserQuestion` (Claude Code), `ask_question` (Antigravity CLI) sowie `ask_user` / `request_user_input` (Codex / Gemini) inkl. `header`, `multiSelect` und Option-Beschreibungen.
  - **Deterministischer Markdown-Extraktor (`internal/repochats/questions.go`)**: Erkennt offene Rückfragen in normalen KI-Antworten zuverlässig (Codeblöcke, URLs, SQL-`?` und Ternary-Operatoren werden sauber ignoriert) inkl. nummerierter (`1.`), buchstabierter (`A)`), Bullet- (`-`), Inline- (`(JWT / Session-Cookie)`) Optionen, `(Empfohlen)`/`(Recommended)`-Kennzeichnung, Mehrfachauswahl-Hinweisen sowie Ja/Nein-Entscheidungsfragen.
- **Interaktive Fragen- & Antworten-UI (`/chats`, Sidebar & Attention-Bar)**:
  - **Gebündeltes „Offene Rückfragen aus deinen Repos“-Panel** direkt oben auf `/chats`: Zeigt alle offenen Rückfragen über sämtliche Repos hinweg auf einen Blick mit klickbaren Antwort-Karten, **`Empfohlene wählen`**-Schnellauswahl, Freitext-Antwort (`Enter` sendet sofort) und **Batch-Absenden** (`POST /api/workspaces/{id}/repo-chats/answer-batch`) über mehrere Repos gleichzeitig.
  - **Inline-Rückfragen direkt in jedem Repo-Chat** (synchronisiert mit dem oberen Panel) inkl. persistenter Historie (`Beantwortet · …`), Live-EventBus-Updates (`kind: "questions"`) sowie globalem Zähler in Sidebar & Attention-Bar, sobald ein Repo auf deine Antwort wartet.

---

## [v1.16.0] - 2026-12-03

### Neue Funktion: Persistente Multi-Repo-Chats (`/chats`) & 1-Klick „Im Terminal fortsetzen“
- **Eigene „Repo-Chats“-Ansicht (`/chats`, Sidebar unter *Steuerzentrale*, `Ctrl+K` & Shortcut `g r`)**:
  - Öffnet automatisch **1 normalen, persistenten Chat pro Repository** im Workspace (z. B. `Zenit Backend`, `Zenit Frontend`, `Zenit Daemon`, `zenit-ui` + optional `Steuerer`).
  - **Broadcast-Eingabe an mehrere Repos gleichzeitig**: Wähle beliebige Repos per Chips aus (Standard: alle Code-Repos, per 1 Klick umschaltbar auf „Alle inkl. Steuerer“), schreibe **eine** Nachricht (`Ctrl+Enter`) und Zenit Ops schreibt sie direkt & parallel in jeden ausgewählten Repo-Chat — ohne Pipeline-Boilerplate.
  - **Split-Ansicht & Fokus-Modus**: Beobachte alle Repo-Chats gleichzeitig nebeneinander im 2-Spalten-Split-Grid mit Live-Streaming (Text-Deltas & Tool-Call-Pills) oder wechsle in den Vollbild-Fokus-Modus — jeder Repo-Chat hat sein eigenes direktes Antwortfeld für normale Rückfragen.
- **Echte native CLI-Session-Fortsetzung über alle 4 Provider (`internal/providers/adapters.go`, `internal/repochats/`)**:
  - Erfasst automatisch native Session-/Konversations-IDs aus dem Live-Stream (`claude` `session_id` → `--resume`, `agy` `conversation_id` inkl. `agy --output-format stream-json`-Parser → `--conversation`, `codex` `thread_id` → `codex exec resume`, `gemini` `session_id` → `--resume`), persistiert jeden Chat atomar in `~/.zenit-ops/repochats/<workspaceId>.json` und fällt bei älteren CLIs oder Provider-Wechsel nahtlos auf kompakten Verlaufskontext zurück.
- **1-Klick „Im Terminal fortsetzen“ & „Alle im Terminal öffnen“ (`POST /api/workspaces/{id}/repo-chats/{layerId}/open-terminal`)**:
  - Startet den lokalen Terminal-Emulator (Linux `ghostty`/`kitty`/`alacritty`/`wezterm`/`konsole`/`gnome-terminal`/`xfce4-terminal`/`xterm`, macOS `Terminal.app`, Windows `wt.exe`/`cmd.exe`) direkt im jeweiligen Repo-Ordner mit dem exakten Resume-Befehl (z. B. `cd '/pfad/backend' && claude --resume <id>` oder `agy --conversation <id>`) — auf Headless-/Remote-Servern wird der fertige Befehl automatisch kopiert und direkt zum Einfügen angezeigt.

---

## [v1.15.1] - 2026-12-03

### Kritische Bugfixes (Prompt-Übergabe & Live-Status)
- **Claude Code & Antigravity CLI Prompt-Übergabe repariert (`internal/providers/adapters.go`, `provider.go`)**:
  - Behob den kritischen Regressions-Bug seit `v1.14.0`, bei dem Prompts > 6 KB (u. a. alle Pipeline-Prompts mit Kontext) per `claude -p -` bzw. `agy -p -` aufgerufen wurden — beide CLIs interpretieren `-` nach `-p` als **wörtlichen 1-Zeichen-Prompt `"-"`** statt Stdin (*„Hi! It looks like your message only contained `-`“*).
  - **Claude Code (`claude`)**: Nutzt bei Stdin-Übergabe sowie bei Prompts mit führendem `-` jetzt korrekt `claude -p --output-format stream-json --verbose …` **ohne** `-`-Argument und übergibt den vollständigen Prompt sauber über `stdin`.
  - **Antigravity CLI (`agy`)**: Übergibt normale & Pipeline-Prompts bis 64 KiB (Unix) / 16 KiB (Windows) direkt per `-p <prompt>` (bzw. `--prompt=<prompt>` bei führendem `-`) und lässt `-p` bei noch größeren Stdin-Prompts vollständig weg — niemals `-p -`.
- **Live-Worktree-Status nach Pipeline-Abschluss (`/pipelines`)**:
  - `Worktree-Status & Dateien (Live)` aktualisiert sich jetzt sofort bei jedem Status- oder Layer-Übergang (z. B. `RUNNING` → `DONE` / `FAILED` / `AWAITING_APPROVAL`), sodass abgeschlossene Ebenen rechts nicht mehr auf `RUNNING` stehen bleiben.

---

## [v1.15.0] - 2026-12-03

### Globale UI-Shell, Quick-Launcher & Tastatur-Ergonomie
- **Universelles Quick-Launch-Modal (`Ctrl+J` / `Cmd+J`)**: Startet von jeder Route aus ohne Seitenwechsel eine Multi-Repo-Pipeline, einen direkten Agent-Prompt oder eine neue Aufgabe im Task-Board (inkl. gespeicherter Vorlagen).
- **Aufgewertete Befehlspalette (`Ctrl+K` / `Cmd+K`)**: Integriert die neue serverseitige Live-Suche (`GET /api/search`), zuletzt besuchte Ziele (**MRU / Recents**) sowie 1-Klick-Quick-Actions (u. a. System-Doctor, Farbschema-Wechsel, Schnellstart).
- **Konfliktfreie Tastaturnavigation & Layout-Ergonomie**:
  - Neue `g <Taste>`-Navigations-Chords (`g c` Cockpit, `g m` Mission Control, `g p` Pipelines, `g a` Subagent-Studio, `g t` Tasks, `g g` Git Studio, `g k` Graph, `g s` Services, `g e` KI-Umgebung, `g d` Provider & System-Doctor), `/` für sofortigen Fokus auf das aktive Seiten-Suchfeld, `Ctrl+B` für die einklappbare Desktop-Sidebar und `?` für das Shortcut-Overlay.
  - **Globale Attention-Bar**: Meldet aktive Pipeline-Blocker (`AWAITING_APPROVAL` und `BLOCKED`) permanent über alle Ansichten hinweg mit direktem Sprung zur betroffenen Ebene.
  - **Klickbare Topbar-Status- & Budget-Pills**, **Live-Toasts mit „Öffnen“-Aktion**, **dynamische Browser-Tab-Titel** pro Ansicht/Status, **`ZTheme`-Unterstützung** (`Dunkel`, `Hell`, `Hoher Kontrast`, `System` & 8 Akzentfarben) sowie behobener **900–959px-Breakpoint** im responsiven Shell-Layout.

### Pipelines & Steuerer-Hub Observability (`/pipelines`)
- **Per-Layer Token-, Kosten- & Phasen-Observability**: Jede Ebene zeigt Live-Token-Verbrauch, Kosten (`costUsd`), aktuelle Ausführungsphase und Laufzeit an — gebündelt in einer strukturierten **`CostSummary`** pro Pipeline-Lauf.
- **Visuelle `SteuererHubView`**: Stellt den Hub-and-Spoke-Zustand, die persistierte **Mediations-Warteschlange** (`pendingUpstreamQueue`) und eventuelle JSON-Plan-**Parse-Warnungen** transparent dar.
- **Paralleles `/live`-Probing & gezielte Steuerung**: Deutlich schnellere Live-Snapshots durch paralleles Probing aller aktiven Worktrees/Layer sowie gezielte Freigabe einzelner wartender Layer per **`layerId`**.
- **Granulare Recovery-, Merge- & PR-Workflows**: Neue 1-Klick-Aktionen für **„Nur Hook wiederholen“**, **„Nur diesen Layer wiederholen“**, **„Alle fehlgeschlagenen wiederholen“**, **„Klonen“**, **„Lokal mergen“** sowie **„PR-Vorschau (Dry-Run)“** inkl. Rückverlinkung auf erstellte PRs/MRs.
- **Schutz vor versehentlichem Überschreiben**: Layer-Presets verlangen vor dem Ersetzen bestehender Layer-Konfigurationen eine explizite **`ZDialog.confirm`**-Bestätigung.

### Alltags-DX über alle Module
- **Cockpit (`/cockpit`)**: Neuer **Inline Quick-Action Composer** direkt auf der Startseite und interaktive **System-Doctor-Pill** mit Statusübersicht.
- **Provider, System-Doctor & Theme Studio (`/providers`)**:
  - Neues interaktives **System-Doctor-Diagnosepanel** (`GET /api/system/doctor`) mit Summary-Badges (`OK` / `Hinweise` / `Fehler`), Kategorie-Gruppierung (`Toolchain`, `AI-CLIs`, `Git & Forge`, `Daemon`, `Workspaces`), Versions-/Detailanzeige, konkreten **`fixHint`**-Handlungsempfehlungen bei Warnungen/Fehlern und `<z-skeleton>`-Ladezuständen.
  - Eingebautes **Design & Theme Studio (`ZTheme`)** für **Farbschema** (`Dunkel`, `Hell`, `Hoher Kontrast`, `System` via `<z-segment>`) und alle **8 Akzentfarben** (`Rot`, `Blau`, `Grün`, `Violett`, `Indigo`, `Orange`, `Rosé`, `Schwarz`).
  - Aufklappbare **CLI-Kurzreferenz & Shell-Completion-Snippets** (`status`, `quickstart`, `doctor --json`, `completion bash|zsh|fish`) mit 1-Klick-Kopieren.
- **Task-Board (`/tasks`)**: Schnelles **1-Zeilen Quick-Add**, Live-Suche & Filterung sowie flüssiges **Drag-and-Drop** zwischen Spalten (`@angular/cdk/drag-drop`).
- **Git Studio (`/git-client`)**: Dateifilter, Tastatur-Navigation durch geänderte Dateien, **Conventional-Commit-Chips**, Commit-Titel-Zeichenzähler und schnelles Committen per **`Ctrl+Enter`**.
- **Mission Control (`/mission-control`)**: Intelligentes **Live Auto-Scroll** im Event-Stream sowie **1-Klick Job-Wiederholung** auf Basis des unveränderten `RawPrompt`.
- **Code Knowledge Graph (`/graph`)**: Aufgeräumte Tab-Navigation ohne überladenes Segment-Steuerelement.
- **SSH-Terminal (`/ssh`) & Services (`/services`)**: Befehls-Historie (`↑`/`↓`), `Ctrl+C`/`Ctrl+D`-Steuerung und saubere ANSI-Bereinigung im SSH-Terminal; intelligentes Live-Log Auto-Scroll und `<z-skeleton>`-Platzhalter in `/services`.
- **Einheitliche Shortcuts & Sicherheitsabfragen**: **`Ctrl+S` / `Cmd+S`** zum Speichern in allen Editoren (Regeln, Memory, Subagents, Konfigurationen) sowie **`ZDialog.confirm`** vor allen destruktiven Löschaktionen.

### Backend, CLI, System Doctor & MCP (`77 Tools` + `Prompts`)
- **Neue REST-APIs & DX-Persistenz**:
  - **`GET /api/search`**: Schnelle globale Suche über Workspaces, Tasks, Memory, Pipelines, Subagents und Code.
  - **`GET /api/system/doctor`** & gemeinsames Paket **`internal/doctor`**: Einheitliche parallele Systemdiagnose (Toolchain, AI-CLIs, Forge, Daemon, Workspaces) für WebUI und CLI.
  - **`DXStore`** (`/api/templates`, `/api/user/favorites`, `/api/user/recents`): Persistente Prompt-/Pipeline-Vorlagen, Favoriten und MRU-Verlauf.
  - **`POST /api/workspaces/{id}/jobs/{jobId}/rerun`**: Wiederholt abgeschlossene oder fehlgeschlagene Agent-Jobs direkt mit dem ursprünglichen `RawPrompt`.
- **Gehärtetes SSE-Event-Streaming (`internal/bus`, `internal/server`)**: Unterstützung für `id:`-Sequenzen, `retry:`-Direktive, `X-Accel-Buffering: no` für Reverse-Proxys, lückenloses **`Last-Event-ID`-Replay** sowie serverseitige Stream-Filter (`workspace`, `run`, `layer`, `types`, `exclude`).
- **Neue CLI-Subcommands**: `zenit-ops status`, `zenit-ops quickstart`, `zenit-ops completion bash|zsh|fish|powershell`, `zenit-ops watch`, `zenit-ops daemon`, `zenit-ops version` sowie maschinenlesbares `zenit-ops doctor --json`.
- **MCP-Server (`77 Live-Tools` + `Prompts`)**:
  - Neue native **MCP Prompts** (`prompts/list` und `prompts/get` inkl. Platzhalter-Substitution für gespeicherte und eingebaute Vorlagen).
  - 2 neue Tools: **`zenit_pipeline_status`** (Live-Status & Läufe) und **`zenit_global_search`** (globale Workspace-/Projekt-Suche) — insgesamt **77 Live-Tools**.
  - **Dynamische Daemon-Port-Erkennung**: CLI- und MCP-Clients erkennen benutzerdefinierte Daemon-Ports automatisch aus `~/.zenit-ops/daemon.json`.

### Fehlerbehebungen
- **Workspace-Delete `Abort`-Argumentreihenfolge**: Korrigiert vertauschte Argumente beim Abbrechen aktiver Pipeline-Läufe während des Workspace-Löschens.
- **`selectTaskPipelineLayer` Steuerer-Hub-Priorität**: Bevorzugt bei Steuerer-Hub-Workspaces zuverlässig den `steuerer`-Orchestrator-Layer statt eines beliebigen Spoke-Layers.
- **`RawPrompt`-Erhalt**: Bewahrt den originalen Benutzer-Prompt unverfälscht getrennt vom angereicherten Kontext-Prompt für saubere Anzeige und 1-Klick-Replays.
- **Atomares Speichern von `config.json`**: Schreibt Konfigurationsänderungen über eine temporäre Datei mit atomarem Rename, um Datenverlust bei parallelen Schreibvorgängen oder Abstürzen zu verhindern.

---

## [v1.14.2] - 2026-12-03

### Verbesserte Einrichtung & 1-Klick-Express-Onboarding (`/setup`, `/cockpit`)
- **Automatische Multi-Repo-Ordner-Erkennung (`GET /api/fs/scan-repos`)**:
  - Gruppiert lokale Git-Repositories automatisch nach gemeinsamen Elternordnern (`solutionGroups`, z. B. `/home/kianh/Hosting` mit `backend`, `frontend`, `zenitd`, `zenit-ui`) und erkennt passende Rollen (`suggestedRole` inkl. `zenitd` → `daemon`, `zenit-ui` → `ui-lib`) automatisch.
  - **1-Klick-Express-Setup** direkt auf der Startseite (`/cockpit`) und ganz oben im Projekt-Assistenten (`/setup`): Ein einziger Klick auf **„Sofort einrichten (Steuerer-Hub)“** richtet `steuerer` + alle erkannten Repos, `.agent/` Harness, Code Knowledge Graph, Auto-MCP für alle installierten AI-CLIs (`Antigravity`, `Cursor`, `Codex`, `Gemini CLI`, `.agent/`) sowie empfohlene Spezialisten-Subagents komplett ein.
- **Ordner-Batch-Import & Suche im Assistenten (`/setup`)**:
  - Neuer Button **„+ Alle X Git-Repos hier übernehmen“** im Ordner-Browser (Pfad einfügen + `Enter` → alle Repos auf einmal hinzufügen) sowie Live-Suchfilter für erkannte Repositories.
  - **Klare Topologie-Wahl in Schritt 2**: Visuelle 2-Karten-Auswahl (**Steuerer-Hub** als Standard mit optionaler Ausnahme `frontend ↔ zenit-ui` vs. **Direkte Kette**), direkte **„Jetzt komplett einrichten“**-Abkürzung ohne Schritt 3 und übersichtlich eingeklappte Experten-Optionen (`<z-disclosure>`).
  - **2× schnellere parallele Provisionierung + Live-Fortschrittsanzeige**: CodeGraph/AI-Readiness und Auto-MCP laufen parallel mit Live-Status-Checkliste; beim anschließenden Start startet die Pipeline direkt auf `steuerer`.
- **Smart Setup-Readiness-Leiste im Cockpit (`/cockpit`)**:
  - Zeigt bei bestehenden Projekten automatisch fehlende Einrichtungsbausteine (`.agent/`, AI-Readiness, Steuerer-Hub) mit **„1-Klick Komplett-Setup“** und blendet sich automatisch aus, sobald alles vollständig eingerichtet ist.
- **Hub-sicheres Multi-Repo-Backend (`AddSolutionWorkspace`, `handleCreateSolution`, `OptimizeWorkspace`)**:
  - Wählt bei Steuerer-Hub-Lösungen automatisch das erste konkrete Repository (bevorzugt `backend`) als primären Workspace-Pfad `ws.Path`, unterstützt atomare Installation empfohlener Subagents (`installRecommendedSubagents`) und spart Read-Only-Hub-Ordner bei Harness-, Audit- und Graph-Optimierung sauber aus.

---

## [v1.14.1] - 2026-12-03

### Neue Funktionen
- **Steuerer-Hub (Strikte Hub-and-Spoke Multi-Repo-Orchestrierung in `/pipelines`)**:
  - Neuer erstklassiger **`orchestrator`-Hub-Layer (`steuerer`)**: Arbeitet strikt **Read-Only** im gemeinsamen Elternverzeichnis aller angebundenen Repositories (z. B. `/home/kianh/Hosting`), erhält automatisch die Zero-LLM-CodeGraph-Analyse, die **Multi-Projekt-Abhängigkeitsmatrix** sowie **Cross-Repo-API-Verbindungen**, zerlegt das Ticket dynamisch per JSON-Verteilungsplan und startet nur die relevanten Repos parallel in isolierten Worktrees (irrelevante Repos werden automatisch als `SKIPPED` markiert).
  - **Strikte Repo-Isolation mit expliziter Ausnahme**: Im 1-Klick-Preset **„Steuerer-Hub (Steuerer → 4 isolierte Repos)“** kommunizieren `backend`, `daemon` (`zenitd`) und `zenit-ui` **niemals direkt untereinander**, sondern vermitteln jeden Cross-Repo-Bedarf ausschließlich über `TARGET_LAYER: steuerer` (`canRequest: ["steuerer"]`); einzige explizit freigegebene Direktverbindung ist **`frontend ↔ zenit-ui`** (`canRequest: ["zenit-ui", "steuerer"]`).
  - **Konkurrenz-sichere Hub-Vermittlungswarteschlange (`pendingUpstreamQueue`)**: Parallele `NEEDS_UPSTREAM`-Anfragen mehrerer Spokes an denselben Steuerer (oder an einen gerade aktiven Spoke) werden deterministisch per FIFO-Queue nacheinander abgearbeitet, ohne Antworten zu überschreiben oder zu vertauschen.
  - **Fan-Out-Approval-Gate**: Geschützte Shared-Library-Ebenen wie `zenit-ui` (`requireApproval: true`) pausieren auch bei direkter Beauftragung durch den Steuerer sauber im Status `AWAITING_APPROVAL`, während parallele Geschwister-Repos weiterlaufen.
  - **Federated-Graph- & Review-Ausschluss für Read-Only-Hubs**: Read-Only-`orchestrator`-Hub-Layer werden im Föderierten Multi-Projekt-Graph (`BuildFederatedGraph`), im `BuildGraphPrePlan`, im Diff-Gate sowie bei `ReviewRun` / `CreateLinkedPRs` sauber ausgespart, damit das übergeordnete Verzeichnis nicht doppelt indiziert wird.

### Verbesserungen & UI-Fixes (`/pipelines`)
- **1-Klick-Preset „Steuerer-Hub (Steuerer → 4 isolierte Repos)“** inkl. automatischer `zenitd`- & Elternverzeichnis-Erkennung und automatischer Auswahl von `steuerer` als Start-Ebene.
- **Layer-Konfigurator aufgeräumt**: Doppelte Preset-Buttons im Panel-Header entfernt, Tabellen-Spalten (`Pfad`, `postHook`, `Aktion`) gegen rechtes Abschneiden von *Bearbeiten*/*Löschen* gehärtet, `Hub / Steuerer`- & `Read-Only`-Badges ergänzt, `orchestrator`-Rolle und `access`-Selector (`read-only` / `worktree-write` / `workspace-write`) im Editor hinzugefügt sowie `.ops-form-row` oben ausgerichtet (`align-items: start`).

---

## [v1.14.0] - 2026-12-02

### Neue Funktionen
- **Subagent-Studio (`/agents`, `/subagents` Redirect & `zenit-ops agents`)**:
  - 12 kuratierte Built-in-Spezialisten in 9 Kategorien (`security-auditor`, `code-quality`, `performance-analyst`, `ui-ux-reviewer`, `api-architect`, `test-engineer`, `devops-sre`, `refactoring-specialist`, `backend-engineer`, `frontend-engineer`, `qa-browser-tester`, `architect`) mit 1-Klick-Katalog-Installation (`all`, `recommended` oder einzeln) nach `.agent/agents/*.md`.
  - Visueller YAML-Frontmatter- & Markdown-Persona-Editor inkl. Tool-Scoping (`allowedMcpTools`), Regel-Bindung, Provider-/Modell-Wahl und Zugriffsmodus (`read-only`, `workspace-write`, `worktree-write`).
  - **Parallel-Swarm-Launcher**: Bis zu **20 parallele Subagents** pro Workspace (Standardlimit auf **8** erhöht, konfigurierbar `1–20`) mit atomaren Concurrency-Slots, isolierten Worktrees, Diff-Inspektion und 1-Klick-Merge.
- **API-Verbindungen-Explorer (`/graph?tab=api` & `zenit-ops graph-api`)**:
  - Endpunkt-für-Endpunkt-Analyse aller Frontend↔Backend-HTTP-Verbindungen inkl. Methoden-Mismatches, Query-Parameter-Drift, Request-/Response-Typ-Inferenz, Domain-Gruppierung, interaktivem **3-Tier-Flow-Subgraph**, föderiertem Cross-Repo-Modus (`--federated`) und CI-Gate (`--strict`).
- **Multi-Projekt-Graph (`/graph?tab=multi-project` & `zenit-ops graph-federated`)**:
  - Föderierter Multi-Layer- & Multi-Workspace-Code-Graph über beliebig viele registrierte Workspaces (`--workspaces id1,id2`) inkl. Projekt-Abhängigkeitsmatrix, Cross-Project-API-/Import-Links, Unified-Health-Bewertung und **Cross-Projekt Blast-Radius-Simulation** (`--impact <target>`).
- **7 neue MCP-Tools (75 Live-Tools gesamt) & MCP-Protokoll-Upgrades**:
  - Neue Tools: `zenit_graph_api_connections`, `zenit_graph_federated`, `zenit_subagents_manage`, `zenit_quality_run`, `zenit_diff_review`, `zenit_code_search`, `zenit_worktree_manage`.
  - **Concurrent `ServeStdio`** (bis zu 16 parallele Tool-Calls mit Mutex-serialisierten `stdout`-Writes) und In-Flight-Stornierung über **`notifications/cancelled`**.
  - **5 native MCP Resources** (`resources/list`, `resources/read`): `zenit://workspace/agents-md`, `zenit://workspace/agent-brief`, `zenit://workspace/handoff`, `zenit://workspace/memory` und `zenit://workspace/contracts`.
  - **Native Image Content Blocks** (`type: "image"`, `mimeType: "image/png"`) für Browser-Screenshots statt aufgeblähter Base64-Data-URLs im Text-Payload.
- **6 neue CLI-Subcommands & erweiterte CI-Flags**:
  - Neu: `zenit-ops graph-api`, `zenit-ops graph-federated`, `zenit-ops agents <list|catalog|install|delete>`, `zenit-ops quality`, `zenit-ops review`, `zenit-ops search`.
  - Erweitert: `env-check --strict --json`, `audit --min-score <N> --strict --json`, `worktree diff|merge|remove` (inkl. `--strategy no-ff|squash|ff-only`, `--delete-after-merge`, `--delete-branch`, `--force-dirty`), `forge add --token-env <VAR>`.
- **Tiefe DevOps-, Git-, Forge-, Browser- & Qualitäts-Integration**:
  - **Kubernetes (`/kubernetes`)**: Multi-Kubeconfig, Context-Switch, Workloads-Ansicht, `describe`, YAML-Inspektor, erweiterte Pod-Logs (`container`, `previous`, `tail`), `rollout restart`, `scale` und Pod-Löschen.
  - **Docker, DevStack & EnvVault (`/services`)**: Container `exec`, Secret-redigiertes `inspect`, Live-`stats`, `rm`, Compose-Discovery (Tiefe 2 + Override-Dateien), Monorepo-Backend-Subdir-Discovery, EnvVault Per-Layer-CRUD (inkl. Multiline-Werten, Löschen & `sync-example`).
  - **API-Studio & Browser-QA (`/api-studio`, `/browser`)**: Persistente API-Environments (`{{VAR}}`-Interpolation, Auth-Profile, `.env`-Fallback & Secret-Maskierung), **cURL-Export**, persistente benutzerdefinierte Browser-E2E-Szenarien (`~/.zenit-ops/browser-scenarios/<ws>.json`), erweiterte CDP-Aktionen (`press_key`, `hover`, `select_option`, `assert_url`, `assert_not_visible`) und HTTP-Fehler-Body-Capture.
  - **Git Studio & GitHub/GitLab Forge (`/git-client`, `/git-forge`)**: Hunk-/Patch-Staging & -Discard, 3-Wege-Konflikteditor, `git blame` & Datei-Inspektion pro Commit (`FileAtCommit`), PR-/MR-File-Diffs, Kommentare & Review-Submission, Issue-Status-Toggle, einzelne CI-Job-Logs & Pipeline-Abbruch.
  - **Cron-Scheduler, `.agent/quality.json` & Daily Rollups**: 5-Feld-Cron-Parser (`/automations`), benutzerdefinierte Quality-Gate-Konfiguration in `.agent/quality.json` (Merge/Override + `pnpm`/`yarn`/`bun`/`uv`/`poetry`- & Monorepo-Erkennung), Diff-Review-Scopes (`working`, `staged`, `range:<refA>..<refB>`) mit Inline-Ignore sowie dauerhafte Daily-Telemetry-Rollups (`~/.zenit-ops/usage_rollups.json`) und Daemon-Metadaten (`~/.zenit-ops/daemon.json`).

### Verbesserungen (UI, Graph & Performance)
- **UI-Redesign mit einklappbarer 4-Gruppen-Sidebar**: Alle 24 Angular-Routen neu strukturiert in *Steuerzentrale*, *Architektur & Wissen*, *Git & Releases* und *DevOps & Infrastruktur* (`localStorage`-Persistenz, Active-Route-Indikator & Live-Zähler).
- **Topbar-Switcher & In-App-Notification-Center**: Schneller Workspace- & AI-Provider-Wechsel in der Topbar, neuer Benachrichtigungs-Drawer (`NotificationDrawerComponent`) mit Ungelesen-Badge & Filterung sowie überarbeitete Command-Palette (`Ctrl+K`) und Tastenkürzel-Hilfe (`Shift+?`).
- **Automatisches WebSocket → SSE-Fallback**: `StreamService` schaltet nach 3 fehlgeschlagenen WebSocket-Verbindungsversuchen nahtlos auf Server-Sent Events (SSE) um (`Live · SSE`).
- **CodeGraph-Parser-Upgrades**: Rekursive `tsconfig.json`-Auflösung (`baseUrl`, `paths`, `extends`, JSONC), `go.work`- & Multi-Module-Go-Erkennung, Go-Generics- & Struct-Field-Typinferenz sowie Router-Präfix-Erkennung für Gin/Echo/Chi.
- **EventBus & Storage-Effizienz**: 5-MiB-JSONL-Log-Rotation (`.1`-Backup) mit deduplizierter Disk+Memory-Historie, Screenshot-Auto-Pruning auf die neuesten 100 PNGs, Strip großer Base64-Screenshots aus persistierten Browser-Testläufen und konstanter Speicherverbrauch im Script-Runner (`boundedTailBuffer`).
- **Team-Blueprints**: Round-Trip für Workspace-Metadaten (`group`, `description`, `defaultProvider`), opt-in Multi-Repo-Layer-Topologie-Import und deduplizierter, redigierter API-Request-Import.

### Fehlerbehebungen & Stabilität
- **Pipeline- & Orchestrator-Härtung**: Behebung von Deadlocks bei Diamond-Contract-Skips und `dependsOn`-only Fan-In-Kindern, Korrektur von `activeCount`-Leaks bei Mid-Loop-`MaxHops`-Abbruch, Erkennung unerfüllbarer Upstream-Abhängigkeiten, saubere `AbortDuringPlanning`/`AbortAllActive`-Behandlung, Durchsetzung von Mid-Run-`MaxCostUSD`-Limits, Verifier-`CHANGES_REQUESTED`-Blockade inkl. Kostenzählung, Persistenz-Round-Trip paralleler Fan-Out-Approvals sowie Process-Group-Isolation für Hooks, Quality-Gate & Skripte (Unix & Windows).
- **Runner- & Subagent-Stabilität**: Korrigiertes Job-Pruning (~200 letzte Jobs erhalten), race-freies Subagent-Cancel mit sofortigem Worktree-Cleanup, Erhalt committeter Subagent-Diffs für Review/Merge, Read-Only-Schutz bei Auto-Handoff & korrekte Modell-Kontextfenster-Auflösung sowie UTF-8-sichere Output-Kürzung.
- **Git-, Forge-, Release- & Updater-Korrekturen**: Korrigierte Rebase-Ours/Theirs-Seitenzuordnung, Delete/Modify-Konflikt-Fallback, sauberes Verwerfen neu gestagter/konfliktbehafteter Dateien, Self-Hosted-GitLab-Subpath-Remote-Parsing, faire Per-Job-Budgets bei abgelaufenen/großen CI-Logs, atomare `CHANGELOG.md`-/`releases.json`-Writes, `BREAKING CHANGE:`-Erkennung in Commit-Bodies, vollständiger SemVer-2.0.0-Präzedenzvergleich im Self-Updater sowie verbesserte LAN-Interface-Auswahl und Headless-Linux-Erkennung im Launcher.
- **Browser-A11y-Audit**: Versteckte DOM-Elemente werden korrekt übersprungen und `placeholder`-Attribute nicht mehr fälschlich als gültiger Accessible Name gewertet.

### Sicherheit
- **TLS-Reverse-Proxy-Support (`X-Forwarded-Proto` & `ZENIT_TRUST_PROXY`)**: Origin-/CORS- & Loopback-CSRF-Prüfungen werten `X-Forwarded-Proto` für Loopback-Proxys (`127.0.0.1`/`::1`) und explizit freigeschaltete Proxys (`ZENIT_TRUST_PROXY=true`) aus, verhindern HTTPS→HTTP-Downgrades und blockieren unvertraute Proxys sowie fremde Origins weiterhin strikt.
- **`safeGitSubcmd`-Redaction & `--token-env`**: Alle Git-Fehler- und Befehlslabels werden zentral über `safeGitSubcmd` von eingebetteten PATs/Secrets bereinigt; Forge-PATs lassen sich zusätzlich rein über Umgebungsvariablen (`--token-env <VAR>`) ohne Speicherung in `forges.json` nutzen.
- **EnvVault `git ls-files`-Schutz**: Schreiboperationen in EnvVault verweigern Dateien, die via `git ls-files --error-unmatch` bereits in Git getrackt werden; `sync-example` schreibt ausschließlich Schlüsselnamen ohne Secret-Werte.
- **Multi-Prozess-Lockfile-Stores**: Langzeit-Speicher (`internal/memory`) und Kanban-Task-Board (`internal/tasks`) sichern Dateizugriffe per atomarem Cross-Process-Lockfile (`O_CREATE|O_EXCL`, `*.json.lock`, Stale-Lock-Recovery & Reload-Before-Mutate) gegen parallele Überschreibungen zwischen Daemon und MCP-CLI.
- **SSH-Härtung (`SSH_AUTH_SOCK` & Host-Key-Reset)**: Passphrase-geschützte Keys werden sicher über den laufenden `ssh-agent` (`SSH_AUTH_SOCK`) unterstützt; ein expliziter **Host-Key-Reset** (`POST /api/ssh/hosts/{id}/reset-host-key`) ermöglicht kontrolliertes Re-Pinning nach Server-Neuaufsetzen ohne unsichere Host-Key-Deaktivierung.
- **Erweiterter Secret- & Diff-Gate-Schutz**: Pipeline-Diff-Gate prüft nun auch committete Änderungen im Worktree gegen Secret-Muster; API-Studio strippt Auth-Header bei Cross-Host-/Protokoll-Downgrade-Redirects und maskiert sensitive Environment-Variablen sowie Docker-`inspect`-Env-Werte.

---

## [v1.13.1] - 2026-12-02

### Sicherheit & Härtung
- **PAT-Argv-Leak eliminiert & Git-Core zentralisiert (`internal/gitops`, `internal/gitforge`)**: GitHub-/GitLab-PATs werden ausschließlich über host-gescoped `GIT_CONFIG_COUNT`-Umgebungsvariablen übergeben; zentralisierter Git-Core mit Per-Repo-Locking, `LimitedBuffer` und `git status --porcelain=v2 -z`.
- **Server- & EventBus-Härtung (`internal/server`, `internal/bus`)**: Strikte Origin-/CORS-Allowlist, Loopback-CSRF-Prüfung, WebSocket-CSWSH-Schutz (`CheckOrigin`), Per-IP-Auth-Rate-Limiting, globales 10-MiB-`MaxBytesReader`-Limit, HTTP-Server-Timeouts und race-sicherer EventBus.
- **Backend-Sicherheitshärtung**: Untracked-Dateien im Pre-Commit-Secret-Scanner, striktes MCP-Workspace-Confinement, Self-SSRF-/IMDS-Schutz in API-Studio/Browser/MCP, SSH-`known_hosts`/TOFU-Pinning & Allowlist-Härtung, Fail-Closed-SHA256-Prüfung im Updater und sicheres `--kubeconfig`-Handling.

### Verbesserungen & Fehlerbehebungen
- **Frontend-Refactoring**: Behebung des 6-Sekunden-Workspace-Resets, Modularisierung von Git Studio (`/git-client`) mit Virtual Scroll sowie bereinigte Navigation.

---

## [v1.13.0] - 2026-12-02

### Neue Funktionen
- **Vollständiger Git-Client (`/git-client`, `zenit-ops git` & 4 MCP-Tools — 68 Tools gesamt)**:
  - Komplettes Klonen inkl. visuellem Ordner-Browser (`/api/fs/browse`), `--branch`, `--depth`, `--recurse-submodules`, SSH→PAT-HTTPS-Fallback und `git init` mit `.gitignore`-Vorlagen.
  - Split-View Staging/Unstaging/Discard, Unified-Diff-Viewer, Commit/Amend & Commit+Push, durchsuchbare Commit-Historie & Diff-Inspektor, Cherry-Pick/Revert/Reset, Branch-Management, Merge/Rebase & Konfliktlösung, Stash-Manager, Remotes & Submodules.
  - Neue CLI `zenit-ops git` und MCP-Tools `zenit_git_clone`, `zenit_git_changes`, `zenit_git_history`, `zenit_git_branch_stash`.

### Fehlerbehebungen
- Deterministische Tag-Sortierung bei zeitgleichen Tags nach absteigender SemVer-Version (`-v:refname`).

---

## [v1.12.0] - 2026-12-02

### Neue Funktionen
- **Token-authentifiziertes Git Pull/Push/Fetch & End-to-End Release-Publishing (`/git-forge`, `/releases`, `zenit-ops forge` & 3 neue MCP-Tools)**:
  - Token-Sync (`fetch`, `pull`, `push`, Branches, Tags inkl. SSH→PAT-HTTPS-Fallback, Rebase/Autostash & Upstream-Tracking) direkt über konfigurierte GitHub-/GitLab-Instanzen.
  - SemVer-Versionsvorschläge aus Conventional Commits, Changelog-Generator mit Compare-Links, atomares `CHANGELOG.md`-Auto-Update und 1-Klick-Release-Publishing für GitHub & GitLab Releases.
  - Neue MCP-Tools: `zenit_forge_git_sync`, `zenit_forge_changelog`, `zenit_forge_release_publish`.

---

## [v1.11.0] - 2026-12-02

### Neue Funktionen
- **Komplette GitHub- & GitLab-Integration inkl. Custom Instances (`/git-forge`, `zenit-ops forge` & 6 neue MCP-Tools)**:
  - Pure-Go API-Clients für GitHub.com, GitHub Enterprise Server (`/api/v3`), GitLab.com und Self-Hosted GitLab (`/api/v4`) inkl. Nested Subgroups, optionalem Self-Signed TLS und maskierter `0600`-PAT-Speicherung (`~/.zenit-ops/forges.json`).
  - Einheitliches DevOps-Cockpit für Instanzen, Auto-Remote-Detection, Issues (inkl. „Mit KI lösen“), Pull-/Merge-Requests (inkl. Linked PRs/MRs), CI/CD-Pipelines & Logs (inkl. „Mit KI debuggen“) sowie Remote-Repo-Suche & 1-Klick-Klonen.
  - Neue MCP-Tools: `zenit_forge_instances`, `zenit_forge_issues`, `zenit_forge_prs`, `zenit_forge_pipelines`, `zenit_forge_releases`, `zenit_forge_repos`.

---

## [v1.10.0] - 2026-12-02

### Neue Funktionen
- **Subagent- & Organisator-Agent-Architektur v2 (`v1.10.0`, 55 MCP-Tools)**:
  - Deklarative `.agent/agents/*.md`-Personas mit YAML-Frontmatter, gefilterten `.agent/rules/*.md`-Regeln und strikten Read-Only-Guardrails.
  - Parallele Verzeichnis-Lanes nach `(workspaceID, path)`, On-Demand Subagent-Spawner, Hybrid-Organisator (`AutoPlan` mit Zero-LLM Graph-Vorplanung), DAG-Fan-In-Barrieren, Run-Blackboard, Read-Only-Verifier/SPOC-Synthese, Static Diff-Review-Gate, Tier-Routing & hierarchisches Span-Tracing.
  - Neue MCP-Tools: `zenit_agents_list`, `zenit_subagent_spawn`, `zenit_subagent_status`, `zenit_subagent_result`, `zenit_subagent_cancel`, `zenit_pipeline_start`.
- **Resilience & Live-Observability Updates (`v1.10.1–v1.10.5`)**:
  - Intelligente Sibling-Repo-Pfadauflösung (`v1.10.1`), Aktivitäts-/Stall-`IdleWatchdog` statt starrer Wall-Clock-Timeouts (`v1.10.2`), nahtloses Fortsetzen fehlgeschlagener/abgebrochener Pipeline-Läufe über Neustarts hinweg (`v1.10.3`), Echtzeit-Live-Observability-Panel mit Worktree-Monitor (`v1.10.4`) sowie Auto-Healing `postHook` inkl. `node_modules`-Symlinking, transient Retry, `SkipFailedHook` & Panic-Recovery (`v1.10.5`).

---

## [v1.9.0] - 2026-12-02

### Neue Funktionen
- **Herstellerunabhängiger `.agent/`- & `.agentignore`-Standard (`v1.9.0`, 49 MCP-Tools)**:
  - Vereinheitlichtes, vendor-neutrales Layout (`.agent/rules/`, `.agent/agents/`, `.agent/mcp.json`, `.agent/arch-rules.json`, `.agent/memory.md`, `.agent/HANDOFF.md`, `.agentignore`) mit generischem `IsProtectedPath`-Schutz.
  - Automatische, 100 % nicht-destruktive Startup-Migration von `.agents/`/`.agentsignore` (plus optionaler Read-Only-Import von `.claude/`/`CLAUDE.md`) sowie 1-Klick-Migrations-UI in `/env-setup`, CLI `zenit-ops migrate-agent` und MCP-Tool `zenit_migrate_agent`.
  - Bebilderter Multi-Repo-Quickstart-Guide ([docs/MULTI_REPO_QUICKSTART.md](docs/MULTI_REPO_QUICKSTART.md)) mit 6 Live-Screenshots.

---

[v1.15.0]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.14.2...v1.15.0
[v1.14.2]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.14.1...v1.14.2
[v1.14.1]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.14.0...v1.14.1
[v1.14.0]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.13.1...v1.14.0
[v1.13.1]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.13.0...v1.13.1
[v1.13.0]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.12.0...v1.13.0
[v1.12.0]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.11.0...v1.12.0
[v1.11.0]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.10.5...v1.11.0
[v1.10.0]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.9.0...v1.10.0
[v1.9.0]: https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.8.0...v1.9.0
