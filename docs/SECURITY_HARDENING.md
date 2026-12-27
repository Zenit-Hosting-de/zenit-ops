# Security Hardening & Schutzmechanismen

Dieses Dokument beschreibt die Sicherheitsarchitektur und Härtungsmaßnahmen in **Zenit Ops** — einschließlich der gemeinsamen Core-Pakete (`internal/fsutil`, `internal/netguard`, `internal/secretvault`), der Schutzleitplanken für Datenbank-/Kubernetes-/Webhook-Zugriffe, der HTTP-/WebSocket-/SSH-Absicherung, des SPA-Cachings sowie der automatisierten Prüf-Suiten.

---

## 1. Gemeinsame Core-Pakete

### `internal/fsutil` (`internal/fsutil/fsutil.go`)
- **Atomare Dateischreibvorgänge:** `WriteFileAtomic`, `WriteFileAtomicNoSync`, `WriteFileAtomicWithDir` und `WriteFileAtomicWithDirNoSync` schreiben Daten in eine temporäre Datei im Zielverzeichnis (`.<name>.*.tmp`), rufen optional `Sync()` auf, schließen die Datei und ersetzen das Ziel atomar per `os.Rename`.
- **Private-First-Dateirechte:** Der Default-Modus ist `0o600` (bei Elternverzeichnissen `0o700` für private Dateirechte, sonst `0o755`). Bei privaten Rechten (`perm&0o077 == 0`) wird `tmp.Chmod(perm)` **vor** dem Schreiben des Inhalts ausgeführt, sodass sensible Daten zu keinem Zeitpunkt mit offenen Standardrechten auf der Platte liegen.
- **Sicheres Shell-Quoting:** `ShellQuote` kapselt Argumente POSIX-konform in einfachen Anführungszeichen (`'...'` mit Escaping für eingebettete `'`), genutzt u. a. von `internal/environments/db.go` und `internal/k8s/ssh_transport.go`.

### `internal/netguard` (`internal/netguard/netguard.go`)
Zentrale SSRF-Verteidigung für ausgehende HTTP-Aufrufe (genutzt u. a. von `internal/apistudio/runner.go`, `internal/browser/url_guard.go`, `internal/environments/health.go`, `internal/gitforge/http_client.go`, `internal/scheduler/events.go`, `internal/scheduler/executors.go`, `internal/server/automation_review_handlers.go` und `internal/server/v13_handlers.go`):
- **`URLPolicy`:** Konfiguriert ausgehende Ziele deklarativ über `LocalOnly`, `AllowLoopback`, `BlockSelf` und `BlockMetadata`.
- **Metadata- & Obfuskationsschutz:** Blockiert Cloud-Metadata-Hostnamen (`metadata.google.internal`, `*.metadata.google.internal`, `metadata.goog`, `metadata`, `metadata.internal`, `metadata.azure.internal`, `instance-data`), Link-Local-/IMDS-Präfixe (`169.254.0.0/16`, `fe80::/10`, `fd00:ec2::254/128`, `100.100.100.200/32`), unspezifizierte Adressen (`0.0.0.0`, `::`) sowie nicht-kanonische numerische IPv4-Literale (`ParseObfuscatedIPv4` für dezimal, hexadezimal, oktal und 1–3-teilige `inet_aton`-Schreibweisen).
- **DNS-Rebinding-Schutz (IP-Pinning):** `NewHardenedTransport` deaktiviert Proxys (`Proxy: nil`), löst DNS über `net.DefaultResolver.LookupIPAddr` auf, validiert **jede** aufgelöste IP (inkl. Unmapping von IPv4-mapped IPv6 und Zone-Stripping) gegen die `URLPolicy` und baut die TCP-Verbindung direkt zur geprüften IP auf.
- **Redirect-Härtung & Header-Stripping:** `NewHardenedHTTPClient` begrenzt Redirects (Standard: `10`), prüft jedes Redirect-Ziel erneut via `ValidateOutboundURL` und entfernt `Authorization`, `Proxy-Authorization`, `Cookie` sowie `X-API-Key` bei Cross-Host-Redirects oder `https → http`-Downgrades (`IsCrossHostOrDowngrade`).
- **Self-SSRF-Registry:** `RegisterSelfListenAddr` (beim Serverstart in `cmd/zenit-ops/main.go` aufgerufen), `ClearSelfListenAddrs`, `IsSelfTarget`, `IsSelfPort` und `IsSelfHostPort` verhindern, dass ausgehende Requests die eigene Zenit-Ops-HTTP-API aufrufen (Fallback-Port `3333`, überschrieben durch `ZENIT_OPS_PORT`, `ZENIT_OPS_URL` oder registrierte Adressen).

### `internal/secretvault` (`internal/secretvault/vault.go`)
- **AES-256-GCM at rest:** `Vault.Encrypt` erzeugt verschlüsselte Werte im Format `enc:v1:<base64(nonce || ciphertext)>` mit 32-Byte-Masterschlüssel in `<dataDir>/keys/.vault.key` (lazy erzeugt erst beim Verschlüsseln nicht-leerer Eingaben; Verzeichnis `0o700`, Schlüsseldatei atomar mit `0o600`).
- **Abwärtskompatible Klartext-Lesepfade:** `Vault.Decrypt` gibt leere Strings und Legacy-Werte ohne `enc:v1:`-Präfix unverändert zurück, ohne die Schlüsseldatei anzulegen. Verschlüsselte Werte mit Präfix schlagen bei fehlendem Key oder ungültigem Ciphertext explizit fehl.
- **SSH-Passphrase-Kompatibilität:** `EncryptRaw` / `DecryptRaw` verwenden das unpräfigierte `base64(nonce || ciphertext)`-Format für 1:1-Kompatibilität mit den bestehenden SSH-Passphrase-Tresoren in `internal/sshclient/`. `parseKey` akzeptiert sowohl Base64-kodierte als auch rohe 32-Byte-Schlüssel.
- **Einsatzorte:** `internal/environments/store.go` (DB- & Credential-Passwörter), `internal/webhooks/store.go` (Webhook-Secrets), `internal/gitforge/store.go` (Forge-Tokens) und `internal/sshclient/` (Passphrases).

---

## 2. PostgreSQL Explorer Hardening (`internal/environments/db.go`)

- **Sichere `psql`-Aufrufe:** Sowohl lokal als auch über SSH/`kubectl exec` wird `psql -X --no-psqlrc -v ON_ERROR_STOP=1 -A -F '\t' -P footer=off ... -c <query>` verwendet (kein Laden von `.psqlrc`). Remote-Queries werden Base64-kodiert übertragen und erst im Zielkontext über `base64 -d` in `"$SQL"` dekodiert.
- **SQL-Lexer (`stripSQLCommentsAndLiterals`):** Entfernt `--`-Kommentare, verschachtelte `/* ... */`-Blockkommentare, `'...'`, doppelte Bezeichner `"..."`, Dollar-Quotes `$tag$...$tag$` sowie PostgreSQL-Spezialliterale **`E'...'`/`e'...'`** (inkl. Backslash-Escapes) und **`U&'...'`/`u&'...'`** (Unicode-Escapes) kontextsensitiv (`isPrecededBySQLIdentChar`), sodass Keyword-, Backslash- und Semikolon-Scans nicht umgangen werden können.
- **Backslash- & Multi-Statement-Block:** Jeder Backslash außerhalb von Literalen/Kommentaren wird abgelehnt (blockiert u. a. `\!`, `\gexec`, `\copy`, `\o`, `\i`, `\w`, `\setenv`). Einzig alleinstehende einzeilige Read-Only-Meta-Kommandos `\d`, `\dt`, `\d+`, `\dt+` mit sicherem Argumentmuster (`^[A-Za-z0-9_.*"?-]+$`) sind erlaubt. Mehrere durch `;` verkettete Statements werden blockiert (höchstens ein abschließendes `;`).
- **Read-Only-Durchsetzung (Defense in Depth):** Aktiv sobald `env.Database.ReadOnly`, `env.Kind == KindProd` oder `env.Protected` gesetzt ist:
  - Erlaubte Start-Keywords: `SELECT`, `WITH`, `EXPLAIN`, `SHOW`, `TABLE` (sowie `\d`, `\dt`, `\d+`, `\dt+`).
  - Blockierte Keywords (16): `INSERT`, `UPDATE`, `DELETE`, `DROP`, `ALTER`, `TRUNCATE`, `CREATE`, `GRANT`, `REVOKE`, `COPY`, `MERGE`, `VACUUM`, `REINDEX`, `CLUSTER`, `CALL`, `DO`.
  - Blockierte PostgreSQL-Funktionen (17): `PG_READ_FILE`, `PG_READ_BINARY_FILE`, `PG_LS_DIR`, `PG_STAT_FILE`, `PG_WRITE_FILE`, `PG_TERMINATE_BACKEND`, `PG_CANCEL_BACKEND`, `PG_RELOAD_CONF`, `PG_ROTATE_LOGFILE`, `LO_IMPORT`, `LO_EXPORT`, `LO_UNLINK`, `DBLINK`, `DBLINK_EXEC`, `SETVAL`, `NEXTVAL`, `SET_CONFIG`.
  - Serverseitig zusätzlich durch **`PGOPTIONS=-c default_transaction_read_only=on`** abgesichert.
- **Passwort-Übergabe ohne Kommandozeilen-Leak:** Im SSH-Remote-Modus und in `kubectl exec` wird ein temporäres **`PGPASSFILE`** unter `umask 077` mit `mktemp` und `trap 'rm -f "$PGPASS"' EXIT` erstellt (`escapePgpassField`; bei `kubectl exec -i` über `stdin` befüllt) — kein `PGPASSWORD` auf der Kommandozeile. Im lokalen `psql`-Subprozess wird `PGPASSWORD` ausschließlich über `cmd.Env` übergeben. `BuildAgentContextBlock` gibt niemals rohe Datenbankpasswörter aus.

---

## 3. Kubernetes Console Guardrails (`internal/k8s/ssh_transport.go`)

- **Shell-Sicherheit über SSH:** Jedes Argument für `kubectl` wird über `fsutil.ShellQuote` einzeln quotiert.
- **`--raw`-Block:** `--raw` und `--raw=*` werden generell abgelehnt.
- **Secret-Schutz (`argReferencesSecret`):** Jedes Positions- und Flag-Argument (auch nach `--`) wird auf `secret`/`secrets` (inkl. Ressource/Name-Schreibweisen wie `secret/<name>`, API-Gruppen-Suffixen `secret.v1`, Kommalisten, `=`-Werten) sowie Pfadsegmente (`/(?:secrets?)(?:$|[/?#.,;=&])`) geprüft und blockiert.
- **Strikte Namespace-Auswertung:** Unterstützt `-n <ns>`, `--namespace <ns>`, `--namespace=<ns>`, `-n=<ns>`, direkt angehängtes **`-n<val>`** sowie `-A` / `--all-namespaces` / `--all-namespaces=true`.
- **Interaktive Hänger blockiert:** `edit`, `proxy`, `port-forward` und `attach` werden abgewiesen.
- **Geschützte mutierende Verben:** `delete`, `drain`, `cordon`, `uncordon`, `taint`, `replace`, `patch`, `edit`, `apply`, `scale`, `rollout`, `set`, `create`, `run`, `expose`, `annotate`, `label`, **`exec`**, **`cp`**, **`debug`** und **`autoscale`** sind blockiert:
  - bei `-A` / `--all-namespaces`,
  - bei leerem/implizitem Namespace,
  - sowie auf `DefaultProtectedNamespaces` (`kube-system`, `kube-public`, `kube-node-lease`, `default`, `ingress-nginx`, `cert-manager`) und zusätzlich konfigurierten geschützten Namespaces.
- **`delete`-Mehrfachargument-Prüfung:** Prüft zusätzlich `ns/<name>`, `namespace/<name>`, `namespaces/<name>`, Kommalisten und getrennte Multi-Args (`kubectl delete ns <name>`) gegen die geschützten Namespaces. `CreateNamespaceWithProtected` erzwingt zudem DNS-1123-Namen und blockiert geschützte Namespaces.

---

## 4. Eingehende & Ausgehende Webhooks

### Eingehend (`POST /api/workspaces/{id}/webhooks/{provider}` — `internal/server/webhook_handlers.go`, `internal/webhooks/`)
- **Pflicht-Secret (`403`):** Sowohl deaktivierte Webhooks (`!cfg.Enabled`) als auch fehlendes Secret (`strings.TrimSpace(cfg.Secret) == ""`) werden mit `403 Forbidden` abgewiesen.
- **Per-IP-Rate-Limit (`429`):** Token-Bucket-Limiter (`60 Req/min`, Burst `20`, max. `4096` Einträge, `10 min` TTL) auf Basis von `clientRateLimitKey(r)` liefert `429 Too Many Requests` inkl. `Retry-After`.
- **Konstantzeit-Signaturprüfung:** GitHub `X-Hub-Signature-256` (HMAC-SHA256 via `hmac.Equal`) und GitLab `X-Gitlab-Token` (`subtle.ConstantTimeCompare`); ungültige Signaturen liefern `401 Unauthorized`.
- **Delivery-ID-Deduplizierung:** Prüft `X-GitHub-Delivery` bzw. `X-Gitlab-Event-UUID` (Fallback: `X-Gitlab-Webhook-UUID`) gegen die gespeicherten Deliveries (`store.HasDeliveryID`, bis zu `MaxDeliveries = 50`).
- **Verschlüsselt at rest & maskiert:** `webhooks.Store` verschlüsselt das Secret per `secretvault` (`enc:v1:`) in `<dataDir>/webhooks/<wsID>.json` (`0600`, atomar via `fsutil`). API-Antworten geben ausschließlich `••••••••` (`RedactedSecretMask`) zurück.
- **Verdrahtetes `AutoReviewOnPR`:** Bei PR-Events (`opened`, `reopened`, `synchronize`) wird asynchron `pipeEngine.ReviewForgePR` gestartet (5 min Timeout, In-Flight-Sperre pro `<wsID>:<prNumber>`, Bus-Events für Ergebnis/Fehler; sauberer Skip, wenn Git Forge nicht konfiguriert ist). Bei Issue-Events benachrichtigt `AutoCreateTaskOnIssue` zusätzlich `Autopilot.NotifyWorkspace`.

### Ausgehend (`internal/server/automation_review_handlers.go`, `internal/scheduler/events.go`, `internal/scheduler/executors.go`)
- Test-Webhooks und geplante Automation-Webhooks nutzen **`netguard`** mit:
  ```go
  netguard.URLPolicy{
      AllowLoopback: true,
      BlockSelf:     true,
      BlockMetadata: true,
  }
  ```
  Damit bleiben lokale Automatisierungsziele (z. B. lokales n8n) erreichbar, während Zenit Ops' eigene API, Cloud-Metadata/IMDS, DNS-Rebinding und Cross-Host-Auth-Header-Leaks zuverlässig blockiert werden.

---

## 5. Auth, Stream-Tickets, Security Headers, WebSocket & SSH

### Auth & Rate-Limiting (`internal/server/auth.go`, `internal/server/daemon_handlers.go`)
- **`GET /api/auth/status`:** Unterliegt für Nicht-Loopback-Zugriffe dem Rate-Limiter (`429`), zählt aber **nur nicht-leere ungültige Tokens** als Fehlversuch. Leere Initial-Aufrufe beim Laden der Seite sperren keinen Client aus.
- **Trusted-Proxy-IP-Key (`clientRateLimitKey`):** Wertet `X-Real-IP` bzw. das erste IP-Element aus `X-Forwarded-For` ausschließlich dann aus, wenn der TCP-Peer Loopback ist oder `ZENIT_TRUST_PROXY` aktiviert wurde (`1`/`true`/`yes`/`on`). Andernfalls gilt strikt `r.RemoteAddr`.
- **Backoff-Limiter:** 5 Fehlversuche → exponentieller Backoff (`15 s` bis max. `5 min`), `15 min` Eintrag-TTL, Obergrenze `4096` getrackte IPs.
- **Einmal-Stream-Tickets (`POST /api/auth/stream-ticket`):** Stellt über einen geschützten API-Endpunkt kryptografisch zufällige 32-Byte-Tickets (`RawURLEncoding`, **30 s TTL**, max. `256` aktive Tickets) aus. `ConsumeStreamTicket` löscht jedes Ticket atomar bei erster Nutzung auf `/api/events/ws`, `/api/events/stream` und `/api/ssh/.../ws`, sodass der Master-Token nicht in Stream-URLs erscheinen muss.

### HTTP Security Headers & Panic-Recovery (`internal/server/server.go`)
- Auf jeder Antwort:
  - `X-Content-Type-Options: nosniff`
  - `X-Frame-Options: SAMEORIGIN`
  - `Vary: Origin`
  - `Referrer-Policy: no-referrer`
  - `Permissions-Policy: camera=(), microphone=(), geolocation=(), payment=()`
  - `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self' ws: wss:; worker-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'self'; form-action 'self'`
- Bedingt bei TLS oder vertrauenswürdigem Reverse-Proxy mit `X-Forwarded-Proto: https`:
  - `Strict-Transport-Security: max-age=31536000; includeSubDomains`
- Auf allen `/api/`-Routen:
  - `Cache-Control: no-store`
- **`trackedResponseWriter`:** Protokolliert `wroteHeader` über `WriteHeader`, `Write`, `Flush` und `Hijack` (inkl. `Unwrap`). Bei einem HTTP-Panic schreibt die Recovery-Middleware nur dann ein JSON-`500`, wenn noch keine Header bzw. Streaming-Frames gesendet wurden.

### WebSocket, SSE & SSH (`internal/server/streams_handlers.go`, `internal/sshclient/sshclient.go`)
- **Event-WebSocket (`/api/events/ws`):** Strikter `CheckOrigin`-Abgleich gegen die Origin-Allowlist, `conn.SetReadLimit(64 * 1024)`, Write-Deadlines (`10 s` für Events, `5 s` für Pings) sowie `Last-Event-ID`-Replay (auch via `lastEventId`/`sinceId`) mit Subscribe-before-Replay-Deduplizierung.
- **Event-SSE (`/api/events/stream`):** `Last-Event-ID`-Replay mit Deduplizierung, `retry: 3000` und `X-Accel-Buffering: no`.
- **SSH-PTY-WebSocket (`/api/ssh/.../ws`):** In `server.New` über `deps.SSH.SetOriginChecker(s.checkWebSocketOrigin)` mit der strikten Origin-Allowlist verdrahtet, `conn.SetReadLimit(256 * 1024)` und `10 s` Write-Deadline.

---

## 6. SPA-Caching & Gzip-Middleware

- **Embedded SPA Cache-Header (`internal/webui/embed.go`):**
  - `/` , `/index.html` und SPA-Fallback-Routen: `Cache-Control: no-cache, must-revalidate` (sofortige Updates nach Releases/Self-Promote).
  - `sw.js` (`Service-Worker-Allowed: /`) und `manifest.webmanifest`: `Cache-Control: no-cache`.
  - Gehashte Asset-Chunks (`-[A-Za-z0-9_-]{8,}\.(js|css|woff2?|svg|png|webp)$`): `Cache-Control: public, max-age=31536000, immutable`.
- **Service Worker (`frontend/public/sw.js`):** Cache-Version **`zenit-ops-shell-v2`**; alte Cache-Stände werden bei `activate` bereinigt. `/api/`-Requests und Nicht-`GET`-Aufrufe werden niemals gecacht.
- **Gzip-Middleware (`internal/server/gzip.go`):** Gepoolte `gzip.BestSpeed`-Writer (`sync.Pool`), `Vary: Accept-Encoding`, verzögerte Komprimierungsentscheidung bis zum ersten nicht-leeren `Write` (inkl. `DetectContentType`). Umgeht explizit `/api/events/stream`, `/api/events/ws`, `*/ws`, `Upgrade`, `Range`, `HEAD` sowie bereits komprimierte/binäre Content-Types (`text/event-stream`, `image/*`, `video/*`, `audio/*`, `font/woff2`, `application/octet-stream`, `application/zip`, `application/gzip`).

---

## 7. Frontend Vitest-Suite & striktes CSS-Audit

- **Unit-Tests (`frontend/package.json`):** `cd frontend && npm test` führt `ng test --watch=false` mit **Vitest** (`^4.1.12`) und `jsdom` aus — aktuell **134 Spec-Dateien / 2.304 Tests** (`0` Fehler, `0` `NG0xxx`-Warnungen).
- **Pure-Go CSS- & `zenit-ui`-Token-Audit (`internal/selfdev/css_audit.go`):** Prüft `frontend/src/styles.css` und alle `.ts`-, `.html`-, `.css`- und `.scss`-Dateien unter `frontend/src/app/` (inklusive **`.spec.ts`**) gegen die verbotenen Muster inkl. `::ng-deep` und definierte `zenit-ui`-Tokens (identisch in `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `.agent/quality.json` und `scripts/self-verify.sh`).
- **Eingebettetes Produktions-Bundle (`internal/webui/dist/`):** `58` Dateien (`4.7M`), Initial Bundle `802.82 kB` raw / `181.18 kB` transfer, `16` Font-Dateien (`640K`, Latin-only + Material Icons).

---

## 8. Ergänzende Härtung (Wave 5)

- **Fail-Closed Stream-Tickets (Frontend):** `stream.service.ts` (`/api/events/ws`, `/api/events/stream`) und `ssh-terminal-panel.component.ts` (`/api/ssh/:id/ws`) fallen bei Ticket-Fehlern niemals auf `?token=<master_token>` zurück; `authInterceptor` nutzt exaktes Path-Matching auf `AUTH_BYPASS_PATHS`.
- **EventBus Secret-Redaction (`internal/bus/redact.go`):** `Bus.Publish` redigiert Tokens, API-Keys, PEM-Blöcke und URL-Credentials vor Persistenz (`logs/<ws>.jsonl`) und SSE-/WS-Broadcast.
- **Erweiterte SSRF- & Auth-Härtung:** `internal/gitforge/` (`netguard.NewHardenedTransport` + Redirect-Stripping + URL-Redaction in `ParseRemoteURL`), `internal/browser/url_guard.go` (`netguard`-Delegation + Fail-Closed-DNS-Prüfung + `errBodyWG`-Shutdown-Synchronisation), `internal/server/v13_handlers.go` (Zone-Stripping/NAT64 via `netguard`) sowie SHA-256 `subtle.ConstantTimeCompare` in `internal/server/auth.go`.
- **Symlink-, TOCTOU- & Guardrail-Schutz:** `internal/gitops/` (`IsRegular` + `os.OpenInRoot` in `chgSynthesizeUntrackedDiff`, symlink-aufgelöstes `InitRepository`), `internal/envvault/` (`EvalSymlinks` vor `IsProtectedPath`, `fsutil.ReadFileInRoot`, `os.OpenRoot`), `internal/config/` (`resolveValidatedDir` + `fsutil.SafeJoinUnder` + `Sync()`), `internal/memory/` (Token + `os.SameFile` Stale-Lock-Bereinigung), `internal/k8s/ssh_transport.go` (`ns --all`/`-l`/`--selector`-Block & geschützte `kubectl cp`-Pfade), `internal/sshclient/groups.go` (`env -S`, Interpreter, Transfer-Tools & GNU-`sed` `e`/`w` im Read-Only-Modus) sowie begrenzte `psql`-Puffer in `internal/environments/db.go`.

---

## Weiterführende Dokumente

- [README.md](../README.md) — Gesamtüberblick, CLI-Referenz & LAN-Betrieb
- [.agent/AGENTS.md](../.agent/AGENTS.md) — Self-Development- & Architektur-Harness
- [.agent/rules/01-zenit-ui-tokens.md](../.agent/rules/01-zenit-ui-tokens.md) — Verbindliche CSS- & Token-Audit-Regeln
