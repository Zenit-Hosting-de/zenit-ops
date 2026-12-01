# Zenit Ops (`zenit-ops`)

**Zenit Ops** ist die zentrale Open-Source **DevOps- & Multi-Agent-Workstation** aus dem **Zenit-Hosting**-Ökosystem: eine eigenständige, als Single-Binary (`//go:embed`) kompilierte Go-Desktop-App (rahmenloses App-Fenster + installierbare PWA) und netzwerkfähige Remote-WebUI (`0.0.0.0:3333`).

Sie orchestriert lokale Git-Repositories, steuert CLI-Coding-Agenten (**Antigravity**, **Claude Code**, **Codex CLI**, **Gemini CLI** & Custom CLIs) über einen typisierten Go-Event-Bus, überwacht Live-Telemetrie & Budgets und bietet erweiterbare Infrastruktur-Module für **Release-Planung**, **Kubernetes** und **SSH**.

---

## Architektur

```text
+-----------------------------------------------------------------------+
|  Angular 22 + @zenit-hosting/zenit-ui (Dark Mode, Standalone, PWA)    |
|  Mission Control | Pipelines | Telemetrie | Repos | Releases | K8s    |
+----------------------------------+------------------------------------+
                                   | REST / WebSocket / SSE (Token-Auth)
                                   v
+-----------------------------------------------------------------------+
|  Go Single Binary (cmd/zenit-ops + //go:embed internal/webui/dist)    |
|  - internal/server/     Auth-Middleware, REST, WS/SSE, App-Launcher   |
|  - internal/bus/        Typisierter Event-Bus + JSONL-Persistenz      |
|  - internal/runner/     Per-Workspace Mutex-Lock, Queue & Kill-Switch |
|  - internal/pipeline/   Multi-Layer-Orchestrierung & Approval-Gates   |
|  - internal/providers/  AgentProvider (agy, claude, codex, gemini)    |
|  - internal/telemetry/  Token-/Kosten-Parser, Budget-Wächter, CPU/RAM |
|  - internal/config/     ~/.zenit-ops/config.json & 1-Klick Harness    |
|  - internal/gitops/     Branch, Status, Diff, WIP-Commit, Pull/Push   |
|  - internal/releases/   Tags, Changelog-Draft, Checklisten, KI-Refine |
|  - internal/k8s/        Read-only ~/.kube/config & kubectl Inspector  |
|  - internal/sshclient/  Key-only hosts.json & WebSocket-PTY-Endpunkt  |
+-----------------------------------------------------------------------+
```

### Leitplanken & Schutzmechanismen
- **Harter Claude-Schutz:** Das 1-Klick Harness-Setup legt `.agents/rules/`, `.agents/agents/`, `AGENTS.md`, `CONTRACTS.md`, `HANDOFF.md`, `state/`, `.gitignore`, `.geminiignore` und `.agentignore` an — bestehende `.claude/`-Ordner, `CLAUDE.md`, Skripte und Produktivcode werden **niemals** überschrieben oder gelöscht.
- **Single-Point-of-Contact (SPOC):** Subagents kommunizieren niemals direkt mit dem Nutzer; alle Aufträge, Tool-Calls und Rückfragen laufen strukturiert über den Master-Orchestrator und den zentralen Go-Event-Bus.
- **Mutex-Lock & Kill-Switch:** Pro Workspace läuft maximal ein schreibender Master-Prozess gleichzeitig; weitere Aufträge landen in einer sichtbaren Warteschlange. `POST /api/workspaces/{id}/stop` beendet zuverlässig die gesamte Prozessgruppe unter Linux, macOS und Windows.

---

## Screenshots (Platzhalter)

| Mission Control & Live-Comms-Stream | Telemetrie & Budget-Wächter |
| --- | --- |
| `docs/screenshots/mission-control.png` _(Platzhalter)_ | `docs/screenshots/telemetry.png` _(Platzhalter)_ |

| Repos, 1-Klick Harness & Git-Diff | Releases, Kubernetes & SSH |
| --- | --- |
| `docs/screenshots/repos-git.png` _(Platzhalter)_ | `docs/screenshots/devops-modules.png` _(Platzhalter)_ |

---

## Installation & Updates (ohne Go/Node lokal)

Fertige Single-Binaries (Windows, macOS, Linux inkl. SHA256-Prüfsummen) werden automatisch über **GitHub Actions** bei jedem Release-Tag (`v*`) gebaut und veröffentlicht.

### 1-Zeilen-Installation

**Windows (PowerShell):**
```powershell
irm https://raw.githubusercontent.com/Zenit-Hosting-de/zenit-ops/main/install.ps1 | iex
```

**macOS / Linux:**
```bash
curl -fsSL https://raw.githubusercontent.com/Zenit-Hosting-de/zenit-ops/main/install.sh | bash
```

### Direkte Updates (SHA256-verifiziert)
- **In der WebUI:** Sobald ein neues GitHub Release erscheint, zeigt die Top-Bar ein Update-Badge; unter **Provider & Setup → Updates & Versionen** lässt sich das Update per 1-Klick installieren.
- **Per CLI:**
  ```bash
  zenit-ops --check-update
  zenit-ops --update
  ```

### Neues Release automatisch bauen
```bash
git tag v0.2.0
git push origin v0.2.0
```
GitHub Actions (`.github/workflows/release.yml`) baut dann automatisch das Angular-Frontend (`zenit-ui`), führt `go test -race ./...` aus, cross-kompiliert alle 5 Plattform-Binaries inkl. `checksums.txt` und erstellt das GitHub Release.

---

## Selbst bauen (Entwicklung)

### Voraussetzungen
- **Go 1.24+**
- **Node.js 22+** & **npm**

### Build (Single Binary inkl. Angular + `zenit-ui`)

**macOS / Linux:**
```bash
chmod +x build.sh
./build.sh
```

**Windows (PowerShell):**
```powershell
.\build.ps1
```

**Oder per `make`:**
```bash
make build
```

### Starten, Hintergrund-Daemon & Autostart

```bash
# Standard: Bindet auf 0.0.0.0:3333 und öffnet das rahmenlose Desktop-App-Fenster
# Lokal unter http://127.0.0.1:3333 ist KEIN Zugangscode erforderlich!
zenit-ops

# Im Hintergrund als Daemon starten & verwalten (Logs in ~/.zenit-ops/daemon.log)
zenit-ops --daemon
zenit-ops --daemon-status
zenit-ops --stop-daemon

# Automatischer Hintergrund-Start beim System-Login (Windows / macOS / Linux)
# Auch per 1-Klick in der WebUI unter „Provider & Setup → Hintergrund-Daemon & Autostart“
zenit-ops --install-autostart
zenit-ops --uninstall-autostart

# Optional: eigener Port oder Zugangscode fürs LAN überschreiben
ZENIT_OPS_TOKEN=MEINCODE zenit-ops --port 3333 --headless
```

Lokal unter `127.0.0.1` startet Zenit Ops direkt ohne Login-Screen und bietet über **„Projekt & Session starten“** einen geführten 3-Schritte-Assistenten (inkl. automatischem Git-Repo-Scanner, Ordner-Browser, Claude-Schutz und Session-Vorlagen). Über das LAN-Netzwerk (`http://<LAN-IP>:3333`) bleibt der 8-stellige Zugangscode aus `~/.zenit-ops/.access_token` zwingend erforderlich.

---

## Persistente Dateien (`~/.zenit-ops/`)

| Datei / Ordner | Zweck |
| --- | --- |
| `~/.zenit-ops/.access_token` | 8-stelliger Zugangscode (Dateirechte `0600`) |
| `~/.zenit-ops/config.json` | Workspaces, Standard-Provider, Custom-CLI & Budgets |
| `~/.zenit-ops/usage.json` | Erfasste Token- & Kosten-Metriken (exakt & geschätzt) |
| `~/.zenit-ops/logs/<workspace-id>.jsonl` | Persistente Event-Bus-Protokolle pro Workspace |
| `~/.zenit-ops/releases.json` | Persistente Release-Checklisten pro Workspace |
| `~/.zenit-ops/hosts.json` | SSH-Host-Profile (ausschließlich Key-Pfade, niemals Passwörter) |

---

## Sicherheits-Hinweis für den LAN-Betrieb

`zenit-ops` bindet standardmäßig auf `0.0.0.0:3333`, damit du bequem von Notebook, Tablet oder Smartphone (als installierte PWA) im lokalen Netzwerk darauf zugreifen kannst:
- Alle API-Endpunkte, WebSocket-Streams und SSH-Terminal-Sessions sind durch den 8-stelligen Zugangscode (`Authorization: Bearer <token>` bzw. `?token=`) geschützt.
- **Kein ungeschütztes Internet-Exposure:** Exponiere Port `3333` niemals direkt ins öffentliche Internet. Nutze für Remote-Zugriff außerhalb des LAN zwingend ein VPN (z. B. WireGuard / Tailscale) oder einen TLS-terminierenden Reverse-Proxy.
- **Keine Klartext-Passwörter:** Das SSH-Modul speichert ausschließlich lokale SSH-Key-Pfade (`~/.ssh/id_ed25519` etc.) und akzeptiert keine Passwörter.
- Setze bei Bedarf `--host 127.0.0.1`, wenn die Workstation ausschließlich lokal erreichbar sein soll.

---

## Lizenz

MIT — siehe [LICENSE](LICENSE).  
Verwendet [`@zenit-hosting/zenit-ui`](https://github.com/KianHelmrich12/zenit-ui) unter MIT-Lizenz.
