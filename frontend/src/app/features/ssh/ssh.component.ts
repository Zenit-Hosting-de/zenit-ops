import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  OnDestroy,
  OnInit,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZDialog,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTabGroup,
  ZTabPanel,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { AuthService } from '../../core/auth.service';
import { DeepSSHHost, DevOpsDeepApiService } from '../../core/devops-deep-api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  DiscoveredSSHKey,
  SSHExecResult,
  SSHGroup,
  SSHHost,
  SSHKey,
} from '../../core/models';

const MAX_TERMINAL_CHARS = 150_000;
const MAX_TERMINAL_LINES = 2_000;
const MAX_CMD_HISTORY = 100;
const ANSI_CSI_PATTERN = new RegExp('\\u001b\\[[0-9;?]*[A-Za-z]', 'g');
const ANSI_OSC_PATTERN = new RegExp('\\u001b\\][^\\u0007\\u001b]*(?:\\u0007|\\u001b\\\\)', 'g');

@Component({
  selector: 'app-ssh',
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZTabGroup,
    ZTabPanel,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZCheckbox,
    ZField,
    ZInput,
    ZSelect,
    ZTableContainer,
    ZTable,
    ZAlert,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <z-page-header
      title="SSH-Center, Key-Vault &amp; Agent-Gruppen"
      sub="Zentrale Verwaltung für Key-only SSH-Hosts, Ed25519 Key-Vault (0600), SSH-Gruppen mit Zugriffs-Policies und WebSocket-Terminal"
    >
      <button zBtn="secondary" size="sm" [loading]="loadingAll()" (click)="loadAll()">
        <z-icon name="refresh" size="sm" />
        Aktualisieren
      </button>
    </z-page-header>

    <z-tab-group ariaLabel="SSH-Center Bereiche" [(value)]="activeTab">
      <!-- ================================================================= -->
      <!-- TAB 1: HOSTS & TERMINAL                                           -->
      <!-- ================================================================= -->
      <z-tab-panel value="hosts" label="Hosts &amp; Terminal">
        <div class="z-stack" style="padding-top: var(--space-4);">
          <z-alert status="info" title="Nur SSH-Key-Authentifizierung (Key-only)">
            Zenit Ops speichert niemals Passwörter im Klartext. Wähle einen Key aus dem Key-Vault, erbe den Standard-Key
            über eine SSH-Gruppe oder gib einen lokalen Key-Pfad an (z. B. <span class="z-mono">~/.ssh/id_ed25519</span>).
          </z-alert>

          @if (lockedKeys().length > 0) {
            <z-alert status="warning" title="Passphrase-geschützte SSH-Keys sind gesperrt">
              <div class="z-cluster" style="justify-content: space-between; width: 100%;">
                <span>
                  Gesperrte Keys:
                  @for (lk of lockedKeys(); track lk.id; let last = $last) {
                    <strong class="z-mono">{{ lk.name }}</strong>{{ last ? '' : ', ' }}
                  }
                  — bitte im Key-Vault per Passphrase entsperren (optional verschlüsselt im Vault speichern), damit SSH &amp; Kubernetes-over-SSH funktionieren.
                </span>
                <button zBtn="primary" size="sm" type="button" (click)="jumpToUnlockKey(lockedKeys()[0])">
                  <z-icon name="lock_open" size="sm" />
                  Key entsperren
                </button>
              </div>
            </z-alert>
          }

          <z-panel [title]="editingHostId() ? 'SSH-Host bearbeiten' : 'Neuen SSH-Host anlegen'">
            @if (editingHostId()) {
              <button zBtn="ghost" size="sm" zPanelActions type="button" (click)="cancelEditHost()">
                Abbrechen
              </button>
            }
            <form class="z-stack" (ngSubmit)="saveHost()">
              <div class="ops-form-row">
                <z-field label="Anzeigename" for="ssh-name">
                  <input zInput id="ssh-name" name="name" [(ngModel)]="hostName" placeholder="Prod Node 01" />
                </z-field>
                <z-field label="Host / IP" for="ssh-host">
                  <input zInput id="ssh-host" name="host" [mono]="true" [(ngModel)]="hostAddress" placeholder="10.0.10.5" />
                </z-field>
                <z-field label="Port" for="ssh-port">
                  <input zInput id="ssh-port" name="port" type="number" [mono]="true" [(ngModel)]="hostPort" />
                </z-field>
                <z-field label="Benutzer" for="ssh-user">
                  <input zInput id="ssh-user" name="user" [mono]="true" [(ngModel)]="hostUser" placeholder="deploy" />
                </z-field>
              </div>

              <div class="ops-form-row">
                <z-field label="Key aus Key-Vault (optional)" for="ssh-key-id">
                  <z-select>
                    <select id="ssh-key-id" name="hostKeyId" [(ngModel)]="hostKeyId">
                      <option value="">Kein Vault-Key (Gruppen-Key oder Pfad nutzen)</option>
                      @for (k of keys(); track k.id) {
                        <option [value]="k.id">{{ k.name }} ({{ k.algorithm }})</option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Fallback SSH-Key-Pfad" for="ssh-key-path">
                  <input
                    zInput
                    id="ssh-key-path"
                    name="keyPath"
                    [mono]="true"
                    [(ngModel)]="hostKeyPath"
                    placeholder="~/.ssh/id_ed25519"
                  />
                </z-field>

                <z-field label="Beschreibung (optional)" for="ssh-desc">
                  <input
                    zInput
                    id="ssh-desc"
                    name="hostDescription"
                    [(ngModel)]="hostDescription"
                    placeholder="z. B. EU-West Game Daemon"
                  />
                </z-field>
              </div>

              @if (groups().length > 0) {
                <div class="z-stack" style="gap: var(--space-2);">
                  <span class="caption z-muted">SSH-Gruppen zuweisen</span>
                  <div class="z-cluster">
                    @for (g of groups(); track g.id) {
                      <z-checkbox
                        [checked]="hostGroupIds().includes(g.id)"
                        (checkedChange)="toggleHostGroup(g.id, $event)"
                        [ariaLabel]="'Gruppe ' + g.name"
                      >
                        {{ g.name }}
                      </z-checkbox>
                    }
                  </div>
                </div>
              }

              <div class="z-cluster">
                <button zBtn="primary" type="submit" [loading]="savingHost()">
                  <z-icon [name]="editingHostId() ? 'save' : 'add'" size="sm" />
                  {{ editingHostId() ? 'Host aktualisieren' : 'Host speichern' }}
                </button>
                @if (editingHostId()) {
                  <button zBtn="secondary" type="button" (click)="cancelEditHost()">Abbrechen</button>
                }
              </div>
            </form>
          </z-panel>

          @if (lastHostTest(); as res) {
            <z-panel [title]="'Verbindungstest — ' + (res.hostName || res.hostId)">
              <div class="z-cluster" zPanelActions>
                <z-badge [status]="res.ok ? 'success' : 'danger'" [dot]="true">
                  {{ res.ok ? 'Erfolgreich' : 'Fehlgeschlagen' }}
                </z-badge>
                <z-badge status="neutral">{{ res.latencyMs }} ms</z-badge>
                <button zBtn="ghost" size="sm" (click)="lastHostTest.set(null)">Schließen</button>
              </div>
              <div class="z-stack">
                <div class="caption z-muted">
                  Ziel: <span class="z-mono">{{ res.address }}</span> · Befehl: <span class="z-mono">{{ res.command }}</span>
                </div>
                @if (res.error) {
                  <z-alert status="danger" title="Verbindungsfehler">{{ res.error }}</z-alert>
                }
                @if (res.output) {
                  <pre class="ops-code-box mono-sm">{{ res.output }}</pre>
                }
              </div>
            </z-panel>
          }

          <z-panel [title]="'Gespeicherte Hosts (' + hosts().length + ')'">
            <div class="z-cluster" zPanelActions>
              @if (fleetSummary(); as fs) {
                <z-badge [status]="fs.online === fs.total ? 'success' : (fs.online > 0 ? 'warning' : 'danger')" [dot]="true">
                  {{ fs.online }}/{{ fs.total }} Online
                </z-badge>
              }
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [loading]="testingFleet()"
                [disabled]="hosts().length === 0 || testingFleet()"
                (click)="testAllHosts()"
              >
                <z-icon name="network_check" size="sm" />
                Alle Hosts testen
              </button>
            </div>
            <z-table-container ariaLabel="SSH Hosts">
              <table zTable>
                <thead>
                  <tr>
                    <th>Name</th>
                    <th>Verbindung</th>
                    <th>Aktiver SSH-Key</th>
                    <th>Gruppen</th>
                    <th>Aktionen</th>
                  </tr>
                </thead>
                <tbody>
                  @if (hosts().length === 0) {
                    <tr>
                      <td colspan="5" class="z-muted">Noch keine SSH-Hosts gespeichert.</td>
                    </tr>
                  } @else {
                    @for (h of hosts(); track h.id) {
                      <tr>
                        <td>
                          <div class="z-cluster">
                            <div class="title-sm">{{ h.name }}</div>
                            @if (hostHealth()[h.id]; as health) {
                              <z-badge
                                [status]="health.ok ? 'success' : 'danger'"
                                [dot]="true"
                                [title]="health.error || ('Online (' + health.latencyMs + ' ms)')"
                              >
                                {{ health.ok ? ('Online · ' + health.latencyMs + ' ms') : 'Offline' }}
                              </z-badge>
                            }
                          </div>
                          @if (h.description) {
                            <div class="caption z-muted">{{ h.description }}</div>
                          }
                          @if (hostKeyFingerprint(h); as fp) {
                            <div class="caption z-mono z-subtle" [title]="'Gepinnter Host-Key: ' + fp">
                              Host-Key: {{ fp }}
                            </div>
                          }
                        </td>
                        <td class="z-mono">{{ h.user }}&#64;{{ h.host }}:{{ h.port }}</td>
                        <td class="z-mono caption">{{ resolveHostKeyLabel(h) }}</td>
                        <td>
                          <div class="z-cluster">
                            @if (!h.groupIds || h.groupIds.length === 0) {
                              <span class="caption z-muted">—</span>
                            } @else {
                              @for (gid of h.groupIds; track gid) {
                                <z-badge status="info">{{ groupNameById(gid) }}</z-badge>
                              }
                            }
                          </div>
                        </td>
                        <td>
                          <div class="z-cluster">
                            <button
                              zBtn="secondary"
                              size="sm"
                              [loading]="testingHostId() === h.id"
                              (click)="testHost(h)"
                            >
                              <z-icon name="network_check" size="sm" />
                              Test
                            </button>
                            <button
                              zBtn="primary"
                              size="sm"
                              [disabled]="!!readOnlyGroupOf(h)"
                              [title]="readOnlyGroupOf(h) ? readOnlyTerminalHint : ''"
                              (click)="connectTerminal(h)"
                            >
                              Terminal öffnen
                            </button>
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              title="Kubernetes-Ansicht mit kubectl über diesen SSH-Host öffnen"
                              [loading]="openingK8sHostId() === h.id"
                              (click)="openInKubernetes(h)"
                            >
                              Kubernetes (SSH)
                            </button>
                            <button
                              zBtn="secondary"
                              size="sm"
                              title="Gepinnten SSH Host-Key entfernen (Re-Pin für neu aufgesetzte Server)"
                              [loading]="resettingHostKeyId() === h.id"
                              [disabled]="resettingHostKeyId() === h.id"
                              (click)="resetHostKey(h)"
                            >
                              <z-icon name="key_off" size="sm" />
                              Host-Key zurücksetzen (Re-Pin)
                            </button>
                            <button zBtn="ghost" size="sm" (click)="startEditHost(h)">
                              Bearbeiten
                            </button>
                            <button zBtn="danger" size="sm" (click)="deleteHost(h)">
                              Entfernen
                            </button>
                          </div>
                        </td>
                      </tr>
                    }
                  }
                </tbody>
              </table>
            </z-table-container>
          </z-panel>

          @if (activeHost(); as ah) {
            <z-panel [title]="'WebSocket-Terminal — ' + ah.name + ' (' + ah.user + '@' + ah.host + ')'">
              <div class="z-cluster" zPanelActions>
                <z-badge [status]="connected() ? 'success' : 'neutral'" [dot]="true">
                  {{ connected() ? 'Verbunden' : 'Getrennt' }}
                </z-badge>
                <z-badge status="neutral">{{ terminalCols() }}×{{ terminalRows() }}</z-badge>
                @if (terminalExitCode() !== null) {
                  <z-badge [status]="terminalExitCode() === 0 ? 'info' : 'danger'">
                    Exit {{ terminalExitCode() }}
                  </z-badge>
                }
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [disabled]="!connected()"
                  (click)="sendCtrlC()"
                  title="Laufenden Befehl unterbrechen (SIGINT / Ctrl+C)"
                >
                  Ctrl+C
                </button>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [disabled]="!connected()"
                  (click)="sendCtrlD()"
                  title="End-of-File senden / Shell beenden (EOF / Ctrl+D)"
                >
                  Ctrl+D
                </button>
                <button
                  [zBtn]="terminalAutoScroll() ? 'secondary' : 'ghost'"
                  size="sm"
                  type="button"
                  [attr.aria-pressed]="terminalAutoScroll()"
                  (click)="toggleTerminalAutoScroll()"
                  title="Automatisches Mitscrollen zur neuesten Terminal-Ausgabe umschalten"
                >
                  <z-icon name="vertical_align_bottom" size="sm" />
                  {{ terminalAutoScroll() ? 'Auto-Scroll' : 'Auto-Scroll pausiert' }}
                </button>
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  [disabled]="!terminalOutput()"
                  (click)="copyToClipboard(terminalOutput(), 'Terminal-Ausgabe')"
                >
                  <z-icon name="content_copy" size="sm" />
                  Kopieren
                </button>
                <button zBtn="ghost" size="sm" type="button" (click)="clearTerminalOutput()">
                  Clear
                </button>
                <button zBtn="danger" size="sm" type="button" (click)="disconnectTerminal()">
                  Trennen
                </button>
              </div>

              @if (terminalExitMessage(); as exitMsg) {
                <div style="margin-bottom: var(--space-3);">
                  <z-alert
                    [status]="terminalExitCode() === 0 ? 'info' : 'warning'"
                    [title]="'Sitzung beendet (Exit-Code ' + terminalExitCode() + ')'"
                  >
                    {{ exitMsg }}
                  </z-alert>
                </div>
              }

              <div class="ops-terminal">
                <pre #terminalOut class="ops-terminal__out mono-sm" (scroll)="onTerminalScroll()">{{ terminalOutput() }}</pre>
                <form class="ops-inline-input" (ngSubmit)="sendCommand()">
                  <input
                    zInput
                    [mono]="true"
                    name="cmdInput"
                    [(ngModel)]="cmdInput"
                    [disabled]="!connected()"
                    (keydown)="onTerminalInputKeydown($event)"
                    placeholder="Befehl eingeben und Enter drücken (↑/↓ Verlauf)..."
                  />
                  <button zBtn="primary" size="sm" type="submit" [disabled]="!connected()">Senden</button>
                </form>
              </div>
            </z-panel>
          }
        </div>
      </z-tab-panel>

      <!-- ================================================================= -->
      <!-- TAB 2: SSH-KEYS (VAULT)                                           -->
      <!-- ================================================================= -->
      <z-tab-panel value="keys" label="SSH-Keys (Vault)">
        <div class="z-stack" style="padding-top: var(--space-4);">
          <z-alert status="info" title="Sicherer Key-Vault (0600, AES-256-GCM Passphrase-Vault)">
            Verwaltete Private Keys werden mit <span class="z-mono">0600</span>-Rechten lokal unter
            <span class="z-mono">~/.zenit-ops/keys/</span> abgelegt. Optionale Key-Passphrases werden getrennt mit
            <span class="z-mono">AES-256-GCM</span> verschlüsselt gespeichert und niemals im Klartext in JSON-Dateien
            oder über die API ausgeliefert.
          </z-alert>

          <div class="ops-grid-equal">
            <!-- 1-Click Ed25519 Generator -->
            <z-panel title="Ed25519 Key generieren (1-Klick)">
              <form class="z-stack" (ngSubmit)="generateKey()">
                <div class="ops-form-row">
                  <z-field label="Key-Name" for="gen-key-name">
                    <input
                      zInput
                      id="gen-key-name"
                      name="genKeyName"
                      [(ngModel)]="genKeyName"
                      placeholder="z. B. Service Deploy Key"
                    />
                  </z-field>
                  <z-field label="Kommentar (optional)" for="gen-key-comment">
                    <input
                      zInput
                      id="gen-key-comment"
                      name="genKeyComment"
                      [mono]="true"
                      [(ngModel)]="genKeyComment"
                      placeholder="zenit-ops:daemon"
                    />
                  </z-field>
                </div>
                <z-field label="Passphrase (optional)" for="gen-key-passphrase">
                  <input
                    zInput
                    id="gen-key-passphrase"
                    name="genKeyPassphrase"
                    type="password"
                    autocomplete="new-password"
                    [(ngModel)]="genKeyPassphrase"
                    placeholder="Leer lassen für unverschlüsselten Key…"
                  />
                </z-field>
                @if (genKeyPassphrase) {
                  <label class="z-cluster" style="cursor: pointer;">
                    <input
                      type="checkbox"
                      name="genKeySavePassphrase"
                      [(ngModel)]="genKeySavePassphrase"
                    />
                    <span class="body-sm">Passphrase verschlüsselt im Vault speichern (Auto-Entsperrung nach Neustart)</span>
                  </label>
                }
                <div>
                  <button zBtn="primary" type="submit" [loading]="generatingKey()">
                    <z-icon name="vpn_key" size="sm" />
                    Ed25519 Key generieren
                  </button>
                </div>
              </form>

              @if (lastGeneratedKey(); as gk) {
                <hr class="ops-divider" style="margin-block: var(--space-4);" />
                <div class="z-stack" style="gap: var(--space-2);">
                  <div class="z-cluster">
                    <z-badge status="success" [dot]="true">Key erstellt: {{ gk.name }}</z-badge>
                    <z-badge status="neutral">{{ gk.fingerprint }}</z-badge>
                  </div>
                  <span class="caption z-muted">
                    Public Key für <span class="z-mono">~/.ssh/authorized_keys</span> auf dem Zielserver:
                  </span>
                  <pre class="ops-code-box mono-sm">{{ gk.publicKey }}</pre>
                  <div class="z-cluster">
                    <button zBtn="primary" size="sm" type="button" (click)="copyToClipboard(gk.publicKey, 'Public Key')">
                      <z-icon name="content_copy" size="sm" />
                      Public Key kopieren
                    </button>
                    <button zBtn="ghost" size="sm" type="button" (click)="lastGeneratedKey.set(null)">
                      Ausblenden
                    </button>
                  </div>
                </div>
              }
            </z-panel>

            <!-- Import Private Key (PEM or Path) -->
            <z-panel title="Private Key importieren (PEM oder Pfad)">
              <form class="z-stack" (ngSubmit)="importKey()">
                <div class="ops-form-row">
                  <z-field label="Key-Name" for="imp-key-name">
                    <input
                      zInput
                      id="imp-key-name"
                      name="importKeyName"
                      [(ngModel)]="importKeyName"
                      placeholder="z. B. Bestehender Prod-Key"
                    />
                  </z-field>
                  <z-field label="Lokaler Dateipfad (optional)" for="imp-key-path">
                    <input
                      zInput
                      id="imp-key-path"
                      name="importKeyPath"
                      [mono]="true"
                      [(ngModel)]="importKeyPath"
                      placeholder="~/.ssh/id_ed25519"
                    />
                  </z-field>
                </div>

                <z-field
                  label="Oder OpenSSH/PEM Private-Key-Inhalt (optional mit Passphrase, wird mit 0600 im Vault gespeichert)"
                  for="imp-key-pem"
                >
                  <textarea
                    zInput
                    id="imp-key-pem"
                    name="importKeyPem"
                    class="ops-editor"
                    [(ngModel)]="importKeyPem"
                    placeholder="-----BEGIN OPENSSH PRIVATE KEY-----&#10;..."
                  ></textarea>
                </z-field>

                <z-field label="Passphrase (optional, für verschlüsselte SSH-Keys)" for="imp-key-passphrase">
                  <input
                    zInput
                    id="imp-key-passphrase"
                    name="importKeyPassphrase"
                    type="password"
                    autocomplete="off"
                    [(ngModel)]="importKeyPassphrase"
                    placeholder="Passphrase eingeben, falls der Key geschützt ist…"
                  />
                </z-field>

                @if (importKeyPassphrase) {
                  <label class="z-cluster" style="cursor: pointer;">
                    <input
                      type="checkbox"
                      name="importKeySavePassphrase"
                      [(ngModel)]="importKeySavePassphrase"
                    />
                    <span class="body-sm">Passphrase verschlüsselt im Vault speichern (Auto-Entsperrung nach Neustart)</span>
                  </label>
                }

                <div>
                  <button zBtn="primary" type="submit" [loading]="importingKey()">
                    <z-icon name="upload" size="sm" />
                    Private Key importieren
                  </button>
                </div>
              </form>
            </z-panel>
          </div>

          <!-- Discover Local ~/.ssh Keys -->
          <z-panel title="Lokale ~/.ssh Keys scannen">
            <button
              zBtn="secondary"
              size="sm"
              zPanelActions
              [loading]="discoveringKeys()"
              (click)="discoverKeys()"
            >
              <z-icon name="search" size="sm" />
              Lokale ~/.ssh Keys scannen
            </button>

            @if (discoveredKeys().length === 0) {
              <p class="caption z-muted" style="margin: 0;">
                Klicke auf „Lokale ~/.ssh Keys scannen“, um vorhandene Schlüssel aus <span class="z-mono">~/.ssh</span>
                zu finden und per 1-Klick im Key-Vault zu registrieren.
              </p>
            } @else {
              <z-table-container ariaLabel="Entdeckte lokale SSH-Keys">
                <table zTable>
                  <thead>
                    <tr>
                      <th>Datei</th>
                      <th>Algorithmus</th>
                      <th>Fingerprint</th>
                      <th>Status</th>
                      <th>Aktion</th>
                    </tr>
                  </thead>
                  <tbody>
                    @for (dk of discoveredKeys(); track dk.privateKeyPath) {
                      <tr>
                        <td>
                          <div class="title-sm">{{ dk.name }}</div>
                          <div class="caption z-mono z-muted">{{ dk.privateKeyPath }}</div>
                        </td>
                        <td class="z-mono">{{ dk.algorithm || '—' }}</td>
                        <td class="z-mono caption">{{ dk.fingerprint || '—' }}</td>
                        <td>
                          @if (dk.encrypted) {
                            <z-badge status="warning">Passphrase-geschützt</z-badge>
                          } @else if (isKeyPathRegistered(dk.privateKeyPath)) {
                            <z-badge status="neutral">Registriert</z-badge>
                          } @else {
                            <z-badge status="success" [dot]="true">Bereit</z-badge>
                          }
                        </td>
                        <td>
                          <button
                            zBtn="primary"
                            size="sm"
                            [disabled]="isKeyPathRegistered(dk.privateKeyPath)"
                            [loading]="registeringKeyPath() === dk.privateKeyPath"
                            (click)="registerDiscoveredKey(dk)"
                          >
                            {{ dk.encrypted ? 'Mit Passphrase registrieren' : 'Registrieren' }}
                          </button>
                        </td>
                      </tr>
                    }
                  </tbody>
                </table>
              </z-table-container>
            }
          </z-panel>

          <!-- Vault Keys Table -->
          <z-panel [title]="'Key-Vault (' + keys().length + ')'">
            <z-table-container ariaLabel="Registrierte SSH-Keys">
              <table zTable>
                <thead>
                  <tr>
                    <th>Name</th>
                    <th>Algorithmus</th>
                    <th>Verwendet auf Servern</th>
                    <th>Fingerprint</th>
                    <th>Aktionen</th>
                  </tr>
                </thead>
                <tbody>
                  @if (keys().length === 0) {
                    <tr>
                      <td colspan="5" class="z-muted">
                        Noch keine SSH-Keys im Vault. Generiere einen neuen Ed25519-Key, füge deinen Private Key oben ein oder scanne <span class="z-mono">~/.ssh</span>.
                      </td>
                    </tr>
                  } @else {
                    @for (k of keys(); track k.id) {
                      <tr>
                        <td>
                          <div class="z-cluster">
                            <span class="title-sm">{{ k.name }}</span>
                            <z-badge [status]="k.managed ? 'info' : 'neutral'">
                              {{ k.managed ? 'Vault (0600)' : 'Extern' }}
                            </z-badge>
                            @if (k.hasSavedPassphrase && k.unlocked) {
                              <z-badge status="success">Passphrase gespeichert</z-badge>
                            } @else if (k.unlocked) {
                              <z-badge status="success">Entsperrt (RAM)</z-badge>
                            } @else if (k.hasSavedPassphrase) {
                              <z-badge status="warning">Gespeichert (gesperrt)</z-badge>
                            } @else if (k.encrypted) {
                              <z-badge status="warning">Passphrase nötig</z-badge>
                            }
                          </div>
                        </td>
                        <td class="z-mono">{{ k.algorithm }}</td>
                        <td>
                          @let usedHosts = hostsUsingKey(k.id);
                          @if (usedHosts.length === 0) {
                            <span class="caption z-muted">Noch keinem Server zugewiesen</span>
                          } @else {
                            <div class="z-cluster">
                              @for (uh of usedHosts; track uh.id) {
                                <z-badge status="success">{{ uh.name }}</z-badge>
                              }
                            </div>
                          }
                        </td>
                        <td class="z-mono caption">{{ k.fingerprint }}</td>
                        <td>
                          <div class="z-cluster">
                            @if (k.unlocked) {
                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                (click)="lockKey(k)"
                              >
                                Sperren
                              </button>
                              @if (k.encrypted && !k.hasSavedPassphrase) {
                                <button
                                  zBtn="secondary"
                                  size="sm"
                                  type="button"
                                  (click)="toggleUnlockKey(k)"
                                >
                                  Passphrase speichern
                                </button>
                              }
                            } @else if (k.encrypted) {
                              <button
                                zBtn="primary"
                                size="sm"
                                type="button"
                                (click)="toggleUnlockKey(k)"
                              >
                                Entsperren (Passphrase)
                              </button>
                            }
                            @if (k.hasSavedPassphrase) {
                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                (click)="deleteSavedPassphrase(k)"
                              >
                                Passphrase entfernen
                              </button>
                            }
                            <button
                              zBtn="primary"
                              size="sm"
                              type="button"
                              (click)="toggleAssignKey(k)"
                            >
                              Servern zuweisen
                            </button>
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              (click)="newHostWithKey(k)"
                            >
                              + Server
                            </button>
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              (click)="copyToClipboard(k.publicKey, 'Public Key (' + k.name + ')')"
                            >
                              <z-icon name="content_copy" size="sm" />
                              Public Key
                            </button>
                            <button zBtn="danger" size="sm" type="button" (click)="deleteKey(k)">Löschen</button>
                          </div>
                        </td>
                      </tr>
                      @if (unlockingKeyId() === k.id) {
                        <tr>
                          <td colspan="5">
                            <form
                              class="z-stack"
                              style="padding: var(--space-3); background: var(--surface-raised); border-radius: var(--radius-md); border: 1px solid var(--border); gap: var(--space-2);"
                              (ngSubmit)="submitUnlockKey(k)"
                            >
                              <div class="z-cluster" style="flex-wrap: wrap;">
                                <span class="title-sm">Passphrase für Key „{{ k.name }}“:</span>
                                <input
                                  zInput
                                  type="password"
                                  name="unlockPassphrase"
                                  autocomplete="off"
                                  [(ngModel)]="unlockPassphrase"
                                  placeholder="SSH-Key Passphrase eingeben…"
                                  style="min-width: 260px;"
                                />
                                <button
                                  zBtn="primary"
                                  size="sm"
                                  type="submit"
                                  [disabled]="unlockingKey() || !unlockPassphrase"
                                >
                                  {{ unlockingKey() ? 'Prüfe…' : (unlockRememberPassphrase ? 'Entsperren & speichern' : 'Nur im RAM entsperren') }}
                                </button>
                                <button zBtn="ghost" size="sm" type="button" (click)="unlockingKeyId.set(null)">
                                  Abbrechen
                                </button>
                              </div>
                              <label class="z-cluster" style="cursor: pointer;">
                                <input
                                  type="checkbox"
                                  name="unlockRememberPassphrase"
                                  [(ngModel)]="unlockRememberPassphrase"
                                />
                                <span class="caption z-muted">
                                  Passphrase verschlüsselt (AES-256-GCM) im lokalen Vault speichern — Key wird nach Neustart automatisch entsperrt
                                </span>
                              </label>
                            </form>
                          </td>
                        </tr>
                      }
                      @if (assigningKeyId() === k.id) {
                        <tr>
                          <td colspan="5">
                            <div class="z-stack" style="padding: var(--space-3); background: var(--surface-subtle, var(--surface-raised)); border-radius: var(--radius-md); border: 1px solid var(--border);">
                              <div class="z-cluster" style="justify-content: space-between;">
                                <span class="title-sm">Key „{{ k.name }}“ mehreren Servern zuweisen</span>
                                <div class="z-cluster">
                                  <button zBtn="ghost" size="sm" type="button" (click)="selectAllHostsForAssign()">
                                    Alle auswählen
                                  </button>
                                  <button zBtn="ghost" size="sm" type="button" (click)="assigningKeyId.set(null)">
                                    Schließen
                                  </button>
                                </div>
                              </div>
                              @if (hosts().length === 0) {
                                <div class="z-cluster">
                                  <span class="body-sm z-muted">Noch keine SSH-Server angelegt.</span>
                                  <button zBtn="primary" size="sm" type="button" (click)="newHostWithKey(k)">
                                    Ersten Server mit diesem Key anlegen
                                  </button>
                                </div>
                              } @else {
                                <div class="z-cluster" style="flex-wrap: wrap; gap: var(--space-3);">
                                  @for (h of hosts(); track h.id) {
                                    <label class="z-cluster" style="cursor: pointer; padding: 4px 10px; border: 1px solid var(--border); border-radius: var(--radius-sm);">
                                      <input
                                        type="checkbox"
                                        [checked]="assignHostSelection().includes(h.id)"
                                        (change)="toggleAssignHost(h.id, $any($event.target).checked)"
                                      />
                                      <span class="body-sm"><strong>{{ h.name }}</strong> ({{ h.user }}&#64;{{ h.host }})</span>
                                    </label>
                                  }
                                </div>
                                <div class="z-cluster">
                                  <button
                                    zBtn="primary"
                                    size="sm"
                                    type="button"
                                    [disabled]="assigningKey() || assignHostSelection().length === 0"
                                    (click)="submitAssignKey(k)"
                                  >
                                    {{ assigningKey() ? 'Wird zugewiesen…' : 'Key auf ' + assignHostSelection().length + ' Server(n) setzen' }}
                                  </button>
                                </div>
                              }
                            </div>
                          </td>
                        </tr>
                      }
                    }
                  }
                </tbody>
              </table>
            </z-table-container>
          </z-panel>
        </div>
      </z-tab-panel>

      <!-- ================================================================= -->
      <!-- TAB 3: SSH-GRUPPEN & AGENT-ZUGRIFF                                -->
      <!-- ================================================================= -->
      <z-tab-panel value="groups" label="SSH-Gruppen &amp; Agent-Zugriff">
        <div class="z-stack" style="padding-top: var(--space-4);">
          <!-- Create / Edit SSH Group Form -->
          <z-panel [title]="editingGroupId() ? 'SSH-Gruppe bearbeiten' : 'Neue SSH-Gruppe erstellen'">
            @if (editingGroupId()) {
              <button zBtn="ghost" size="sm" zPanelActions type="button" (click)="cancelEditGroup()">
                Abbrechen
              </button>
            }
            <form class="z-stack" (ngSubmit)="saveGroup()">
              <div class="ops-form-row">
                <z-field label="Gruppenname" for="grp-name">
                  <input
                    zInput
                    id="grp-name"
                    name="groupName"
                    [(ngModel)]="groupName"
                    placeholder="z. B. Daemon-Nodes Prod"
                  />
                </z-field>

                <z-field label="Beschreibung (optional)" for="grp-desc">
                  <input
                    zInput
                    id="grp-desc"
                    name="groupDescription"
                    [(ngModel)]="groupDescription"
                    placeholder="z. B. Produktive Game-Server Nodes"
                  />
                </z-field>

                <z-field label="Standard-Key (Vault)" for="grp-key">
                  <z-select>
                    <select id="grp-key" name="groupDefaultKeyId" [(ngModel)]="groupDefaultKeyId">
                      <option value="">Kein Standard-Key</option>
                      @for (k of keys(); track k.id) {
                        <option [value]="k.id">{{ k.name }} ({{ k.algorithm }})</option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Zugriffsmodus" for="grp-mode">
                  <z-select>
                    <select id="grp-mode" name="groupAccessMode" [(ngModel)]="groupAccessMode">
                      <option value="read-only">read-only (Diagnose / sicher)</option>
                      <option value="read-write">read-write (Deploy / Restart erlaubt)</option>
                    </select>
                  </z-select>
                </z-field>
              </div>

              <div class="ops-form-row">
                <z-field
                  label="Erlaubte Befehl-Präfixe (CSV, optional — leer = alle gemäß Modus)"
                  for="grp-allowed"
                >
                  <input
                    zInput
                    id="grp-allowed"
                    name="groupAllowedCsv"
                    [mono]="true"
                    [(ngModel)]="groupAllowedCsv"
                    placeholder="uname, uptime, journalctl, docker ps"
                  />
                </z-field>

                <z-field label="Verbotene Befehle / Muster (CSV, optional)" for="grp-blocked">
                  <input
                    zInput
                    id="grp-blocked"
                    name="groupBlockedCsv"
                    [mono]="true"
                    [(ngModel)]="groupBlockedCsv"
                    placeholder="reboot, shutdown, drop database"
                  />
                </z-field>
              </div>

              <div class="z-stack" style="gap: var(--space-2);">
                <span class="caption z-muted">Zugehörige SSH-Hosts</span>
                @if (hosts().length === 0) {
                  <span class="caption z-muted">
                    Noch keine Hosts angelegt. Erstelle zuerst Hosts im Tab „Hosts &amp; Terminal“.
                  </span>
                } @else {
                  <div class="ops-check-list">
                    @for (h of hosts(); track h.id) {
                      <div class="ops-check-row">
                        <z-checkbox
                          [checked]="groupHostIds().includes(h.id)"
                          (checkedChange)="toggleGroupHost(h.id, $event)"
                          [ariaLabel]="'Host ' + h.name"
                        >
                          {{ h.name }}
                        </z-checkbox>
                        <span class="z-mono caption z-muted">{{ h.user }}&#64;{{ h.host }}:{{ h.port }}</span>
                      </div>
                    }
                  </div>
                }
              </div>

              <div class="z-cluster">
                <button zBtn="primary" type="submit" [loading]="savingGroup()">
                  <z-icon [name]="editingGroupId() ? 'save' : 'add'" size="sm" />
                  {{ editingGroupId() ? 'Gruppe speichern' : 'SSH-Gruppe anlegen' }}
                </button>
                @if (editingGroupId()) {
                  <button zBtn="secondary" type="button" (click)="cancelEditGroup()">Abbrechen</button>
                }
              </div>
            </form>
          </z-panel>

          <!-- SSH Groups Table -->
          <z-panel [title]="'SSH-Gruppen (' + groups().length + ')'">
            <z-table-container ariaLabel="SSH-Gruppen">
              <table zTable>
                <thead>
                  <tr>
                    <th>Gruppe</th>
                    <th>Hosts</th>
                    <th>Modus</th>
                    <th>Zugewiesene Agent-Layer</th>
                    <th>Aktionen</th>
                  </tr>
                </thead>
                <tbody>
                  @if (groups().length === 0) {
                    <tr>
                      <td colspan="5" class="z-muted">Noch keine SSH-Gruppen konfiguriert.</td>
                    </tr>
                  } @else {
                    @for (g of groups(); track g.id) {
                      <tr>
                        <td>
                          <div class="title-sm">{{ g.name }}</div>
                          @if (g.description) {
                            <div class="caption z-muted">{{ g.description }}</div>
                          }
                          @if (g.defaultKeyId) {
                            <div class="caption z-mono z-muted">Key: {{ keyNameById(g.defaultKeyId) }}</div>
                          }
                        </td>
                        <td>
                          <z-badge status="neutral">{{ g.hostIds.length }} Host(s)</z-badge>
                        </td>
                        <td>
                          <z-badge [status]="g.accessMode === 'read-only' ? 'success' : 'warning'" [dot]="true">
                            {{ g.accessMode }}
                          </z-badge>
                        </td>
                        <td>
                          <div class="z-cluster">
                            @if (groupAssignmentsMap()[g.id]?.length) {
                              @for (label of groupAssignmentsMap()[g.id]; track label) {
                                <z-badge status="info">{{ label }}</z-badge>
                              }
                            } @else {
                              <span class="caption z-muted">Kein Agent zugewiesen</span>
                            }
                          </div>
                        </td>
                        <td>
                          <div class="z-cluster">
                            <button zBtn="secondary" size="sm" (click)="startEditGroup(g)">Bearbeiten</button>
                            <button zBtn="primary" size="sm" (click)="selectGroupForTester(g)">
                              <z-icon name="terminal" size="sm" />
                              Befehl testen
                            </button>
                            <button zBtn="danger" size="sm" (click)="deleteGroup(g)">Löschen</button>
                          </div>
                        </td>
                      </tr>
                    }
                  }
                </tbody>
              </table>
            </z-table-container>
          </z-panel>

          <!-- Parallel Multi-Host Command Tester -->
          <z-panel title="Paralleler Multi-Host Befehlstester">
            @if (selectedTestGroup(); as tg) {
              <z-badge [status]="tg.accessMode === 'read-only' ? 'success' : 'warning'" zPanelActions>
                {{ tg.name }} · {{ tg.accessMode }}
              </z-badge>
            }
            <form class="z-stack" (ngSubmit)="runGroupCommand()">
              <div class="ops-form-row">
                <z-field label="Ziel-SSH-Gruppe" for="exec-group">
                  <z-select>
                    <select
                      id="exec-group"
                      name="testGroupId"
                      [ngModel]="testGroupId()"
                      (ngModelChange)="onTestGroupChange($event)"
                    >
                      <option value="">-- Gruppe wählen --</option>
                      @for (g of groups(); track g.id) {
                        <option [value]="g.id">{{ g.name }} ({{ g.hostIds.length }} Hosts · {{ g.accessMode }})</option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Host-Filter (optional)" for="exec-host">
                  <z-select>
                    <select id="exec-host" name="testHostFilter" [(ngModel)]="testHostFilter">
                      <option value="">Alle Hosts der Gruppe (parallel)</option>
                      @for (hid of selectedTestGroup()?.hostIds ?? []; track hid) {
                        <option [value]="hid">{{ hostNameById(hid) }}</option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <z-field label="SSH-Befehl" for="exec-cmd">
                  <input
                    zInput
                    id="exec-cmd"
                    name="testCommand"
                    [mono]="true"
                    [(ngModel)]="testCommand"
                    placeholder="uptime"
                  />
                </z-field>
              </div>

              <div class="z-cluster">
                <button
                  zBtn="primary"
                  type="submit"
                  [disabled]="!testGroupId()"
                  [loading]="execRunning()"
                >
                  <z-icon name="play_arrow" size="sm" />
                  Parallel ausführen
                </button>
                <button zBtn="ghost" size="sm" type="button" (click)="testCommand = 'uptime'">uptime</button>
                <button zBtn="ghost" size="sm" type="button" (click)="testCommand = 'uname -a'">uname -a</button>
                <button zBtn="ghost" size="sm" type="button" (click)="testCommand = 'df -h'">df -h</button>
              </div>
            </form>

            @if (execError()) {
              <div style="padding-top: var(--space-3);">
                <z-alert status="danger" title="Ausführung abgelehnt / fehlgeschlagen">{{ execError() }}</z-alert>
              </div>
            }

            @if (execResults().length > 0) {
              <div class="z-stack" style="padding-top: var(--space-4);">
                @for (r of execResults(); track r.hostId) {
                  <div class="z-stack" style="gap: var(--space-2); padding: var(--space-3); border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--surface-raised);">
                    <div class="z-cluster">
                      <span class="title-sm">{{ r.hostName || r.hostId }}</span>
                      <span class="z-mono caption z-muted">{{ r.address }}</span>
                      <z-badge [status]="r.ok ? 'success' : 'danger'" [dot]="true">
                        {{ r.ok ? 'OK' : 'Fehler' }}
                      </z-badge>
                      <z-badge status="neutral">{{ r.latencyMs }} ms</z-badge>
                    </div>
                    @if (r.error) {
                      <div class="caption" style="color: var(--danger);">{{ r.error }}</div>
                    }
                    @if (r.output) {
                      <pre class="ops-code-box mono-sm">{{ r.output }}</pre>
                    }
                  </div>
                }
              </div>
            }
          </z-panel>

          <!-- Quick Agent Access Assignment for Selected Workspace -->
          <z-panel
            [title]="
              state.selectedWorkspace()
                ? 'Schnell-Freigabe für Workspace: ' + state.selectedWorkspace()!.name
                : 'Agent-Zugriff für aktuelles Projekt'
            "
          >
            <a zBtn="secondary" size="sm" zPanelActions routerLink="/pipelines">
              <z-icon name="account_tree" size="sm" />
              Per-Layer Zuweisung (/pipelines)
            </a>

            @if (state.selectedWorkspace(); as ws) {
              <div class="z-stack">
                <p class="caption z-muted" style="margin: 0;">
                  Lege fest, auf welche SSH-Gruppen direkte Agent-Sessions im Workspace
                  <strong>{{ ws.name }}</strong> zugreifen dürfen. Für strikte Layer-Isolation (z. B. nur
                  <span class="z-mono">daemon</span> oder <span class="z-mono">backend</span>) konfiguriere die
                  SSH-Gruppen pro Ebene in <a routerLink="/pipelines">/pipelines</a>.
                </p>

                @if (groups().length === 0) {
                  <p class="caption z-muted" style="margin: 0;">
                    Erstelle zuerst eine SSH-Gruppe oben, um Agent-Freigaben zu vergeben.
                  </p>
                } @else {
                  <div class="ops-check-list">
                    @for (g of groups(); track g.id) {
                      <div class="ops-check-row">
                        <z-checkbox
                          [checked]="wsSelectedGroupIds().includes(g.id)"
                          (checkedChange)="toggleWorkspaceGroup(g.id, $event)"
                          [ariaLabel]="'Workspace-Freigabe ' + g.name"
                        >
                          {{ g.name }}
                        </z-checkbox>
                        <div class="z-cluster">
                          <z-badge [status]="g.accessMode === 'read-only' ? 'success' : 'warning'">
                            {{ g.accessMode }}
                          </z-badge>
                          <z-badge status="neutral">{{ g.hostIds.length }} Hosts</z-badge>
                        </div>
                      </div>
                    }
                  </div>

                  <div class="z-cluster">
                    <button
                      zBtn="primary"
                      size="sm"
                      [loading]="savingWsGroups()"
                      (click)="saveWorkspaceGroups()"
                    >
                      <z-icon name="save" size="sm" />
                      Workspace-SSH-Freigaben speichern
                    </button>
                    <a zBtn="ghost" size="sm" routerLink="/pipelines">
                      Layer-spezifische SSH-Gruppen (daemon / backend) in Pipelines verwalten
                    </a>
                  </div>
                }

                @if (ws.layers && ws.layers.length > 0) {
                  <hr class="ops-divider" />
                  <div class="z-stack" style="gap: var(--space-2);">
                    <span class="caption z-muted">Aktive Layer-Freigaben in {{ ws.name }}:</span>
                    <div class="z-cluster">
                      @for (layer of ws.layers; track layer.id) {
                        <z-badge [status]="layer.sshGroups && layer.sshGroups.length > 0 ? 'info' : 'neutral'">
                          {{ layer.name }}:
                          {{
                            layer.sshGroups && layer.sshGroups.length > 0
                              ? formatGroupNames(layer.sshGroups)
                              : 'keine Layer-Gruppen'
                          }}
                        </z-badge>
                      }
                    </div>
                  </div>
                }
              </div>
            } @else {
              <p class="caption z-muted" style="margin: 0;">
                Kein Workspace ausgewählt. Wähle in der Seitenleiste ein Projekt aus oder öffne
                <a routerLink="/pipelines">/pipelines</a>, um SSH-Gruppen zuzuweisen.
              </p>
            }
          </z-panel>
        </div>
      </z-tab-panel>
    </z-tab-group>
  `,
})
export class SshComponent implements OnInit, OnDestroy {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly deepApi = inject(DevOpsDeepApiService);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);

  private readonly terminalOutRef = viewChild<ElementRef<HTMLPreElement>>('terminalOut');

  readonly activeTab = signal<string>('hosts');
  readonly loadingAll = signal<boolean>(false);

  // Core data signals
  readonly hosts = signal<SSHHost[]>([]);
  readonly keys = signal<SSHKey[]>([]);
  readonly discoveredKeys = signal<DiscoveredSSHKey[]>([]);
  readonly groups = signal<SSHGroup[]>([]);

  // Tab 1: Host form, Test & Terminal
  readonly editingHostId = signal<string | null>(null);
  readonly savingHost = signal<boolean>(false);
  readonly testingHostId = signal<string | null>(null);
  readonly testingFleet = signal<boolean>(false);
  readonly openingK8sHostId = signal<string | null>(null);
  readonly hostHealth = signal<Record<string, SSHExecResult>>({});
  readonly resettingHostKeyId = signal<string | null>(null);
  readonly lastHostTest = signal<SSHExecResult | null>(null);

  readonly lockedKeys = computed<SSHKey[]>(() =>
    this.keys().filter((k) => k.encrypted && !k.unlocked),
  );

  readonly fleetSummary = computed<{ online: number; total: number } | null>(() => {
    const map = this.hostHealth();
    const keys = Object.keys(map);
    if (keys.length === 0) return null;
    const online = keys.filter((id) => map[id]?.ok).length;
    return { online, total: keys.length };
  });
  readonly hostGroupIds = signal<string[]>([]);
  hostName = '';
  hostAddress = '';
  hostPort = 22;
  hostUser = 'root';
  hostKeyId = '';
  hostKeyPath = '~/.ssh/id_ed25519';
  hostDescription = '';

  readonly activeHost = signal<SSHHost | null>(null);
  readonly connected = signal<boolean>(false);
  readonly terminalOutput = signal<string>('');
  readonly terminalAutoScroll = signal<boolean>(true);
  readonly terminalCols = signal<number>(120);
  readonly terminalRows = signal<number>(32);
  readonly terminalExitCode = signal<number | null>(null);
  readonly terminalExitMessage = signal<string>('');
  cmdInput = '';
  private commandHistory: string[] = [];
  private historyIndex = -1;
  private historyDraft = '';
  private terminalProgrammaticScroll = false;
  private socket: WebSocket | null = null;
  private resizeObserver: ResizeObserver | null = null;
  private resizeTimer: ReturnType<typeof setTimeout> | null = null;
  private lastSentCols = 0;
  private lastSentRows = 0;
  private readonly onWindowResize = (): void => {
    this.scheduleTerminalResize();
  };

  // Tab 2: Key Vault
  readonly assigningKeyId = signal<string | null>(null);
  readonly assignHostSelection = signal<string[]>([]);
  readonly assigningKey = signal(false);
  readonly unlockingKeyId = signal<string | null>(null);
  readonly unlockingKey = signal(false);
  unlockPassphrase = '';
  unlockRememberPassphrase = true;
  readonly generatingKey = signal<boolean>(false);
  readonly lastGeneratedKey = signal<SSHKey | null>(null);
  readonly discoveringKeys = signal<boolean>(false);
  readonly registeringKeyPath = signal<string | null>(null);
  readonly importingKey = signal<boolean>(false);
  genKeyName = '';
  genKeyComment = '';
  genKeyPassphrase = '';
  genKeySavePassphrase = true;
  importKeyName = '';
  importKeyPath = '';
  importKeyPem = '';
  importKeyPassphrase = '';
  importKeySavePassphrase = true;

  // Tab 3: SSH Groups, Multi-Host Tester & Workspace Assignment
  readonly editingGroupId = signal<string | null>(null);
  readonly savingGroup = signal<boolean>(false);
  readonly groupHostIds = signal<string[]>([]);
  groupName = '';
  groupDescription = '';
  groupDefaultKeyId = '';
  groupAccessMode: 'read-only' | 'read-write' = 'read-only';
  groupAllowedCsv = '';
  groupBlockedCsv = '';

  readonly testGroupId = signal<string>('');
  testHostFilter = '';
  testCommand = 'uptime';
  readonly execRunning = signal<boolean>(false);
  readonly execError = signal<string>('');
  readonly execResults = signal<SSHExecResult[]>([]);

  readonly wsSelectedGroupIds = signal<string[]>([]);
  readonly savingWsGroups = signal<boolean>(false);

  readonly selectedTestGroup = computed<SSHGroup | null>(() => {
    const id = this.testGroupId();
    if (!id) return null;
    return this.groups().find((g) => g.id === id) ?? null;
  });

  // Computes which workspaces & agent layers reference each SSH group ID
  readonly groupAssignmentsMap = computed<Record<string, string[]>>(() => {
    const map: Record<string, string[]> = {};
    const add = (gid: string, label: string) => {
      if (!map[gid]) map[gid] = [];
      if (!map[gid].includes(label)) map[gid].push(label);
    };
    for (const ws of this.state.workspaces()) {
      for (const gid of ws.sshGroups ?? []) {
        add(gid, `${ws.name} (Workspace)`);
      }
      for (const layer of ws.layers ?? []) {
        for (const gid of layer.sshGroups ?? []) {
          add(gid, `${ws.name} / ${layer.name || layer.id}`);
        }
      }
    }
    return map;
  });

  private lastWorkspaceId: string | null = null;

  constructor() {
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      const ws = untracked(() => this.state.selectedWorkspace());
      this.wsSelectedGroupIds.set([...(ws?.sshGroups ?? [])]);
    });
  }

  ngOnInit(): void {
    void this.loadAll();
  }

  ngOnDestroy(): void {
    this.disconnectTerminal();
  }

  async loadAll(): Promise<void> {
    this.loadingAll.set(true);
    try {
      const [hRes, kRes, gRes] = await Promise.all([
        this.api.listSSHHosts(),
        this.api.listSSHKeys(),
        this.api.listSSHGroups(),
      ]);
      this.hosts.set(hRes.hosts ?? []);
      this.keys.set(kRes.keys ?? []);
      const grps = gRes.groups ?? [];
      this.groups.set(grps);

      // Keep tester selection valid or auto-select first group
      const curTest = this.testGroupId();
      if (curTest && !grps.some((g) => g.id === curTest)) {
        this.testGroupId.set(grps[0]?.id ?? '');
        this.testHostFilter = '';
      } else if (!curTest && grps.length > 0) {
        this.testGroupId.set(grps[0].id);
      }
    } catch {
      this.toast.error('SSH-Daten konnten nicht geladen werden.');
    } finally {
      this.loadingAll.set(false);
    }
  }

  // --- Helpers ---

  keyNameById(keyId: string): string {
    return this.keys().find((k) => k.id === keyId)?.name ?? keyId;
  }

  groupNameById(groupId: string): string {
    return this.groups().find((g) => g.id === groupId)?.name ?? groupId;
  }

  hostNameById(hostId: string): string {
    const h = this.hosts().find((x) => x.id === hostId);
    return h ? `${h.name} (${h.user}@${h.host}:${h.port})` : hostId;
  }

  formatGroupNames(groupIds: string[]): string {
    return groupIds.map((id) => this.groupNameById(id)).join(', ');
  }

  resolveHostKeyLabel(h: SSHHost): string {
    if (h.keyId) {
      const k = this.keys().find((x) => x.id === h.keyId);
      if (k) return `${k.name} (Vault)`;
    }
    for (const gid of h.groupIds ?? []) {
      const g = this.groups().find((x) => x.id === gid);
      if (g?.defaultKeyId) {
        const k = this.keys().find((x) => x.id === g.defaultKeyId);
        if (k) return `${k.name} (Gruppe ${g.name})`;
      }
    }
    return h.keyPath || '~/.ssh/id_ed25519';
  }

  isKeyPathRegistered(path: string): boolean {
    return this.keys().some((k) => k.privateKeyPath === path);
  }

  async copyToClipboard(text: string, label: string): Promise<void> {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      this.toast.success(`${label} in die Zwischenablage kopiert.`);
    } catch {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  // --- Tab 1: Hosts & Terminal ---

  toggleHostGroup(groupId: string, checked: boolean): void {
    this.hostGroupIds.update((prev) =>
      checked ? (prev.includes(groupId) ? prev : [...prev, groupId]) : prev.filter((id) => id !== groupId),
    );
  }

  startEditHost(h: SSHHost): void {
    this.editingHostId.set(h.id);
    this.hostName = h.name;
    this.hostAddress = h.host;
    this.hostPort = h.port;
    this.hostUser = h.user;
    this.hostKeyId = h.keyId ?? '';
    this.hostKeyPath = h.keyPath || '~/.ssh/id_ed25519';
    this.hostDescription = h.description ?? '';
    this.hostGroupIds.set([...(h.groupIds ?? [])]);
  }

  cancelEditHost(): void {
    this.editingHostId.set(null);
    this.hostName = '';
    this.hostAddress = '';
    this.hostPort = 22;
    this.hostUser = 'root';
    this.hostKeyId = '';
    this.hostKeyPath = '~/.ssh/id_ed25519';
    this.hostDescription = '';
    this.hostGroupIds.set([]);
  }

  async saveHost(): Promise<void> {
    if (!this.hostName.trim() || !this.hostAddress.trim() || !this.hostUser.trim()) {
      this.toast.error('Name, Host und Benutzer sind Pflichtfelder.');
      return;
    }
    this.savingHost.set(true);
    try {
      const payload = {
        name: this.hostName.trim(),
        host: this.hostAddress.trim(),
        port: Number(this.hostPort) || 22,
        user: this.hostUser.trim(),
        keyId: this.hostKeyId.trim(),
        keyPath: this.hostKeyPath.trim() || '~/.ssh/id_ed25519',
        groupIds: this.hostGroupIds(),
        description: this.hostDescription.trim(),
      };
      const editId = this.editingHostId();
      if (editId) {
        await this.api.updateSSHHost(editId, payload);
        this.toast.success('SSH-Host aktualisiert.');
      } else {
        await this.api.addSSHHost(payload);
        this.toast.success('SSH-Host gespeichert.');
      }
      this.cancelEditHost();
      await this.loadAll();
    } catch (err) {
      this.toast.error(this.extractErr(err, 'Host konnte nicht gespeichert werden.'));
    } finally {
      this.savingHost.set(false);
    }
  }

  async testHost(h: SSHHost): Promise<void> {
    this.testingHostId.set(h.id);
    try {
      const res = await this.api.testSSHHost(h.id);
      this.lastHostTest.set(res);
      this.hostHealth.update((m) => ({ ...m, [h.id]: res }));
      if (res.ok) {
        this.toast.success(`Verbindung zu „${h.name}“ OK (${res.latencyMs} ms).`);
      } else {
        this.toast.error(`Test für „${h.name}“ fehlgeschlagen: ${res.error || 'Unbekannter Fehler'}`);
      }
    } catch (err) {
      this.toast.error(this.extractErr(err, `Test für „${h.name}“ fehlgeschlagen.`));
    } finally {
      this.testingHostId.set(null);
    }
  }

  async testAllHosts(): Promise<void> {
    const list = this.hosts();
    if (list.length === 0) return;
    this.testingFleet.set(true);
    try {
      const results = await Promise.allSettled(
        list.map(async (h) => ({ id: h.id, res: await this.api.testSSHHost(h.id) })),
      );
      const next: Record<string, SSHExecResult> = { ...this.hostHealth() };
      let okCount = 0;
      for (const r of results) {
        if (r.status === 'fulfilled') {
          next[r.value.id] = r.value.res;
          if (r.value.res.ok) okCount++;
        }
      }
      this.hostHealth.set(next);
      if (okCount === list.length) {
        this.toast.success(`Fleet-Check: Alle ${okCount}/${list.length} Server online.`);
      } else {
        this.toast.warning(`Fleet-Check: ${okCount}/${list.length} Server online.`);
      }
    } finally {
      this.testingFleet.set(false);
    }
  }

  jumpToUnlockKey(k: SSHKey): void {
    this.activeTab.set('keys');
    this.unlockingKeyId.set(k.id);
    this.unlockPassphrase = '';
    this.unlockRememberPassphrase = true;
  }

  async openInKubernetes(h: SSHHost): Promise<void> {
    this.openingK8sHostId.set(h.id);
    try {
      await this.deepApi.setK8sTransport(h.id);
      this.toast.success(`Kubernetes-Transport auf SSH (${h.name}) gesetzt.`);
      void this.router.navigate(['/kubernetes']);
    } catch (err) {
      this.toast.error(this.extractErr(err, `Kubernetes-Transport für „${h.name}“ fehlgeschlagen.`));
    } finally {
      this.openingK8sHostId.set(null);
    }
  }

  hostKeyFingerprint(h: SSHHost): string {
    return ((h as DeepSSHHost).hostKeyFingerprint ?? '').trim();
  }

  async resetHostKey(h: SSHHost): Promise<void> {
    if (this.resettingHostKeyId()) return;
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Host-Key für „${h.name}“ zurücksetzen?`,
        body: `Der gepinnte Host-Key von ${h.user}@${h.host}:${h.port} wird entfernt. Beim nächsten Verbindungsaufbau wird jeder vom Server präsentierte Key ungeprüft neu gepinnt.`,
        confirmLabel: 'Zurücksetzen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;
    this.resettingHostKeyId.set(h.id);
    try {
      await this.deepApi.resetHostKey(h.id);
      this.toast.success(
        `Gepinnter Host-Key für „${h.name}“ zurückgesetzt — beim nächsten Verbindungsaufbau wird der Server neu gepinnt.`,
      );
      await this.loadAll();
    } catch (err) {
      this.toast.error(
        this.extractErr(err, `Host-Key für „${h.name}“ konnte nicht zurückgesetzt werden.`),
      );
    } finally {
      this.resettingHostKeyId.set(null);
    }
  }

  async deleteHost(h: SSHHost): Promise<void> {
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `SSH-Host „${h.name}“ entfernen?`,
        body: `Die Verbindung ${h.user}@${h.host}:${h.port} sowie der zugehörige Host-Eintrag werden dauerhaft entfernt. Aktive Terminal-Sitzungen werden dabei getrennt.`,
        confirmLabel: 'Entfernen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    if (this.activeHost()?.id === h.id) {
      this.disconnectTerminal();
      this.activeHost.set(null);
    }
    if (this.editingHostId() === h.id) {
      this.cancelEditHost();
    }
    try {
      await this.api.deleteSSHHost(h.id);
      await this.loadAll();
      this.toast.show(`SSH-Host „${h.name}“ entfernt.`);
    } catch {
      this.toast.error('Entfernen fehlgeschlagen.');
    }
  }

  readonly readOnlyTerminalHint = 'Host gehört zu einer Read-only-Gruppe: kein interaktives Terminal';

  /** Mirrors the server: any group mode other than read-write blocks the interactive terminal. */
  readOnlyGroupOf(h: SSHHost): SSHGroup | null {
    return this.groups().find((g) => g.accessMode !== 'read-write' && g.hostIds.includes(h.id)) ?? null;
  }

  connectTerminal(h: SSHHost): void {
    if (this.readOnlyGroupOf(h)) {
      this.toast.error(this.readOnlyTerminalHint);
      return;
    }
    this.disconnectTerminal();
    this.activeHost.set(h);
    this.terminalExitCode.set(null);
    this.terminalExitMessage.set('');
    this.terminalAutoScroll.set(true);
    this.commandHistory = [];
    this.historyIndex = -1;
    this.historyDraft = '';
    this.terminalOutput.set(`# Öffne WebSocket zu /api/ssh/${h.id}/ws ...\n`);

    const initialSize = this.measureTerminalSize();
    this.terminalCols.set(initialSize.cols);
    this.terminalRows.set(initialSize.rows);

    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const params = new URLSearchParams({
      cols: String(initialSize.cols),
      rows: String(initialSize.rows),
    });
    const tok = this.auth.token();
    if (tok) {
      params.set('token', tok);
    }
    const url = `${proto}//${window.location.host}/api/ssh/${encodeURIComponent(h.id)}/ws?${params.toString()}`;
    const ws = new WebSocket(url);
    this.socket = ws;

    let receivedExitFrame = false;

    ws.onopen = () => {
      if (this.socket !== ws) return;
      this.connected.set(true);
      this.lastSentCols = 0;
      this.lastSentRows = 0;
      // Measure after Angular renders the terminal container, then observe container resizes.
      requestAnimationFrame(() => {
        if (this.socket !== ws) return;
        this.sendTerminalResize(true);
        this.startTerminalResizeObserver();
      });
    };

    ws.onmessage = (evt) => {
      if (this.socket !== ws) return;
      try {
        const msg = JSON.parse(evt.data) as {
          type: string;
          data?: string;
          exitCode?: number;
        };
        if (msg.type === 'output') {
          this.appendTerminalOutput(msg.data ?? '');
        } else if (msg.type === 'status') {
          this.appendTerminalOutput(`[status] ${msg.data ?? ''}\n`);
        } else if (msg.type === 'error') {
          this.appendTerminalOutput(`[error] ${msg.data ?? ''}\n`);
        } else if (msg.type === 'exit') {
          receivedExitFrame = true;
          const code = typeof msg.exitCode === 'number' && Number.isFinite(msg.exitCode)
            ? msg.exitCode
            : 0;
          const statusMsg =
            (msg.data ?? '').trim() || `SSH-Sitzung beendet (Exit-Code ${code})`;
          this.terminalExitCode.set(code);
          this.terminalExitMessage.set(statusMsg);
          this.connected.set(false);
          this.stopTerminalResizeObserver();
          this.appendTerminalOutput(`\n[exit ${code}] ${statusMsg}\n`);
          if (code === 0) {
            this.toast.show(statusMsg);
          } else {
            this.toast.error(statusMsg);
          }
        }
      } catch {
        this.appendTerminalOutput(String(evt.data));
      }
    };

    ws.onerror = () => {
      if (this.socket !== ws) return;
      this.appendTerminalOutput('\n[error] WebSocket-Verbindungsfehler aufgetreten.\n');
    };

    ws.onclose = async (evt) => {
      if (this.socket !== ws) return;
      const wasOpen = this.connected();
      this.stopTerminalResizeObserver();
      this.connected.set(false);
      this.socket = null;
      if (receivedExitFrame) return;
      let reason = '[Verbindung geschlossen]';
      if (evt.code === 1009) {
        reason = '[Eingabe zu groß: einzelne Eingaben über 1 MiB werden abgelehnt — Verbindung getrennt]';
      } else if (!wasOpen) {
        // A refused upgrade (HTTP 403) is invisible to the WebSocket API; infer it from fresh group modes.
        try {
          this.groups.set((await this.api.listSSHGroups()).groups ?? []);
        } catch {
          // keep the known groups
        }
        if (this.socket !== null || this.activeHost()?.id !== h.id) return;
        reason = this.readOnlyGroupOf(h)
          ? `[${this.readOnlyTerminalHint}]`
          : '[Verbindung konnte nicht aufgebaut werden — Host, Schlüssel und Server-Log prüfen]';
      } else if (evt.reason) {
        reason = `[Verbindung geschlossen: ${evt.reason}]`;
      }
      this.appendTerminalOutput(`\n${reason}\n`);
    };
  }

  onTerminalInputKeydown(event: KeyboardEvent): void {
    if (event.key === 'ArrowUp') {
      if (this.commandHistory.length === 0) return;
      event.preventDefault();
      if (this.historyIndex === -1) {
        this.historyDraft = this.cmdInput;
        this.historyIndex = this.commandHistory.length - 1;
      } else if (this.historyIndex > 0) {
        this.historyIndex--;
      }
      this.cmdInput = this.commandHistory[this.historyIndex];
    } else if (event.key === 'ArrowDown') {
      if (this.historyIndex === -1) return;
      event.preventDefault();
      if (this.historyIndex < this.commandHistory.length - 1) {
        this.historyIndex++;
        this.cmdInput = this.commandHistory[this.historyIndex];
      } else {
        this.historyIndex = -1;
        this.cmdInput = this.historyDraft;
      }
    }
  }

  sendCommand(): void {
    if (!this.socket || !this.connected() || this.socket.readyState !== WebSocket.OPEN) return;
    const raw = this.cmdInput;
    const trimmed = raw.trim();
    if (trimmed && this.commandHistory[this.commandHistory.length - 1] !== trimmed) {
      this.commandHistory.push(trimmed);
      if (this.commandHistory.length > MAX_CMD_HISTORY) {
        this.commandHistory = this.commandHistory.slice(this.commandHistory.length - MAX_CMD_HISTORY);
      }
    }
    this.historyIndex = -1;
    this.historyDraft = '';
    this.socket.send(JSON.stringify({ type: 'input', data: raw + '\n' }));
    this.cmdInput = '';
    this.terminalAutoScroll.set(true);
    this.scrollTerminalToBottom(true);
  }

  sendCtrlC(): void {
    this.sendControlSequence('\x03', 'Ctrl+C');
  }

  sendCtrlD(): void {
    this.sendControlSequence('\x04', 'Ctrl+D');
  }

  private sendControlSequence(seq: string, label: string): void {
    if (!this.socket || !this.connected() || this.socket.readyState !== WebSocket.OPEN) return;
    this.socket.send(JSON.stringify({ type: 'input', data: seq }));
    this.terminalAutoScroll.set(true);
    this.scrollTerminalToBottom(true);
    this.toast.show(`${label} an SSH-Sitzung gesendet.`);
  }

  toggleTerminalAutoScroll(): void {
    const next = !this.terminalAutoScroll();
    this.terminalAutoScroll.set(next);
    if (next) {
      this.scrollTerminalToBottom(true);
    }
  }

  onTerminalScroll(): void {
    const el = this.terminalOutRef()?.nativeElement;
    if (!el || this.terminalProgrammaticScroll) return;
    const distanceToBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    const nearBottom = distanceToBottom <= 24;
    if (!nearBottom && this.terminalAutoScroll()) {
      this.terminalAutoScroll.set(false);
    } else if (nearBottom && !this.terminalAutoScroll()) {
      this.terminalAutoScroll.set(true);
    }
  }

  clearTerminalOutput(): void {
    this.terminalOutput.set('');
  }

  disconnectTerminal(): void {
    this.stopTerminalResizeObserver();
    const prev = this.socket;
    this.socket = null;
    if (prev) {
      prev.onopen = null;
      prev.onmessage = null;
      prev.onerror = null;
      prev.onclose = null;
      try {
        prev.close();
      } catch {
        // ignore close errors on already-closed sockets
      }
    }
    this.connected.set(false);
  }

  private sanitizeTerminalChunk(chunk: string): string {
    return chunk
      .replace(ANSI_OSC_PATTERN, '')
      .replace(ANSI_CSI_PATTERN, '')
      .replace(/\r\n/g, '\n');
  }

  private appendTerminalOutput(chunk: string): void {
    if (!chunk) return;
    const clean = this.sanitizeTerminalChunk(chunk);
    if (!clean) return;
    this.terminalOutput.update((prev) => this.capTerminalScrollback(prev + clean));
    if (this.terminalAutoScroll()) {
      this.scrollTerminalToBottom();
    }
  }

  private capTerminalScrollback(text: string): string {
    let out = text;
    let truncated = false;

    if (out.length > MAX_TERMINAL_CHARS) {
      out = out.slice(out.length - MAX_TERMINAL_CHARS);
      const firstNewline = out.indexOf('\n');
      if (firstNewline >= 0 && firstNewline < 512) {
        out = out.slice(firstNewline + 1);
      }
      truncated = true;
    }

    const lines = out.split('\n');
    if (lines.length > MAX_TERMINAL_LINES) {
      out = lines.slice(lines.length - MAX_TERMINAL_LINES).join('\n');
      truncated = true;
    }

    if (truncated && !out.startsWith('[… ältere Ausgabe gekürzt …]')) {
      out = `[… ältere Ausgabe gekürzt (Limit: ${MAX_TERMINAL_LINES} Zeilen / 150 KB) …]\n${out}`;
    }
    return out;
  }

  private scrollTerminalToBottom(force = false): void {
    if (!force && !this.terminalAutoScroll()) return;
    requestAnimationFrame(() => {
      const el = this.terminalOutRef()?.nativeElement;
      if (!el) return;
      this.terminalProgrammaticScroll = true;
      el.scrollTop = el.scrollHeight;
      requestAnimationFrame(() => {
        this.terminalProgrammaticScroll = false;
      });
    });
  }

  private measureTerminalSize(): { cols: number; rows: number } {
    const el = this.terminalOutRef()?.nativeElement;
    if (!el || el.clientWidth <= 0 || el.clientHeight <= 0) {
      return { cols: 120, rows: 32 };
    }
    const style = window.getComputedStyle(el);
    const padX =
      (Number.parseFloat(style.paddingLeft) || 0) + (Number.parseFloat(style.paddingRight) || 0);
    const padY =
      (Number.parseFloat(style.paddingTop) || 0) + (Number.parseFloat(style.paddingBottom) || 0);
    const fontSize = Number.parseFloat(style.fontSize) || 13;
    const rawLineHeight = Number.parseFloat(style.lineHeight);
    const lineHeight = Number.isFinite(rawLineHeight) && rawLineHeight > 0
      ? rawLineHeight
      : fontSize * 1.45;
    const charWidth = fontSize * 0.62;

    const innerW = Math.max(240, el.clientWidth - padX);
    const innerH = Math.max(160, el.clientHeight - padY);
    const cols = Math.min(240, Math.max(40, Math.floor(innerW / charWidth)));
    const rows = Math.min(100, Math.max(12, Math.floor(innerH / lineHeight)));
    return { cols, rows };
  }

  private sendTerminalResize(force = false): void {
    const ws = this.socket;
    if (!ws || ws.readyState !== WebSocket.OPEN) return;

    const { cols, rows } = this.measureTerminalSize();
    this.terminalCols.set(cols);
    this.terminalRows.set(rows);
    if (!force && cols === this.lastSentCols && rows === this.lastSentRows) {
      return;
    }
    this.lastSentCols = cols;
    this.lastSentRows = rows;
    try {
      ws.send(JSON.stringify({ type: 'resize', cols, rows }));
    } catch {
      // ignore transient resize send failures
    }
  }

  private scheduleTerminalResize(): void {
    if (this.resizeTimer) {
      clearTimeout(this.resizeTimer);
    }
    this.resizeTimer = setTimeout(() => {
      this.resizeTimer = null;
      this.sendTerminalResize(false);
    }, 120);
  }

  private startTerminalResizeObserver(): void {
    this.stopTerminalResizeObserver();
    window.addEventListener('resize', this.onWindowResize);
    const el = this.terminalOutRef()?.nativeElement;
    if (el && typeof ResizeObserver !== 'undefined') {
      this.resizeObserver = new ResizeObserver(() => {
        this.scheduleTerminalResize();
      });
      this.resizeObserver.observe(el);
    }
  }

  private stopTerminalResizeObserver(): void {
    if (this.resizeTimer) {
      clearTimeout(this.resizeTimer);
      this.resizeTimer = null;
    }
    if (this.resizeObserver) {
      this.resizeObserver.disconnect();
      this.resizeObserver = null;
    }
    window.removeEventListener('resize', this.onWindowResize);
  }

  // --- Tab 2: SSH Key Vault ---

  async generateKey(): Promise<void> {
    if (!this.genKeyName.trim()) {
      this.toast.error('Bitte gib einen Namen für den neuen SSH-Key an.');
      return;
    }
    this.generatingKey.set(true);
    try {
      const created = await this.api.generateSSHKey(
        this.genKeyName.trim(),
        this.genKeyComment.trim(),
        this.genKeyPassphrase,
        this.genKeySavePassphrase,
      );
      this.lastGeneratedKey.set(created);
      this.genKeyName = '';
      this.genKeyComment = '';
      this.genKeyPassphrase = '';
      this.genKeySavePassphrase = true;
      await this.loadAll();
      const suffix = created.hasSavedPassphrase
        ? ' (Passphrase verschlüsselt gespeichert)'
        : created.encrypted
          ? ' (Passphrase im RAM entsperrt)'
          : ' (0600)';
      this.toast.success(`Ed25519 Key „${created.name}“ erstellt${suffix}.`);
    } catch (err) {
      this.toast.error(this.extractErr(err, 'Key-Generierung fehlgeschlagen.'));
    } finally {
      this.generatingKey.set(false);
    }
  }

  async discoverKeys(): Promise<void> {
    this.discoveringKeys.set(true);
    try {
      const res = await this.api.discoverSSHKeys();
      const found = res.keys ?? [];
      this.discoveredKeys.set(found);
      this.toast.show(`${found.length} lokale(r) Key(s) in ~/.ssh gefunden.`);
    } catch {
      this.toast.error('Lokale ~/.ssh Keys konnten nicht gescannt werden.');
    } finally {
      this.discoveringKeys.set(false);
    }
  }

  async registerDiscoveredKey(dk: DiscoveredSSHKey): Promise<void> {
    if (dk.encrypted && !dk.publicKey) {
      this.importKeyName = dk.name;
      this.importKeyPath = dk.privateKeyPath;
      this.importKeyPem = '';
      this.importKeyPassphrase = '';
      this.importKeySavePassphrase = true;
      this.toast.show(`Pfad für „${dk.name}“ übernommen — bitte Passphrase im Import-Formular eingeben.`);
      return;
    }
    this.registeringKeyPath.set(dk.privateKeyPath);
    try {
      const created = await this.api.importSSHKey({
        name: dk.name,
        privateKeyPath: dk.privateKeyPath,
      });
      await this.loadAll();
      if (dk.encrypted) {
        this.unlockingKeyId.set(created.id);
        this.unlockPassphrase = '';
        this.unlockRememberPassphrase = true;
        this.toast.success(`Key „${created.name}“ registriert — Passphrase jetzt eingeben & optional speichern.`);
      } else {
        this.toast.success(`Key „${created.name}“ im Vault registriert.`);
      }
    } catch (err) {
      this.toast.error(this.extractErr(err, 'Key konnte nicht registriert werden.'));
    } finally {
      this.registeringKeyPath.set(null);
    }
  }

  async importKey(): Promise<void> {
    const name = this.importKeyName.trim();
    const pem = this.importKeyPem.trim();
    const path = this.importKeyPath.trim();
    const passphrase = this.importKeyPassphrase;
    const savePassphrase = this.importKeySavePassphrase;
    if (!name) {
      this.toast.error('Bitte gib einen Key-Namen an.');
      return;
    }
    if (!pem && !path) {
      this.toast.error('Gib entweder einen lokalen Dateipfad oder einen PEM Private Key an.');
      return;
    }
    this.importingKey.set(true);
    try {
      const created = await this.api.importSSHKey({
        name,
        privateKey: pem || undefined,
        privateKeyPath: pem ? undefined : path,
        passphrase: passphrase || undefined,
        savePassphrase: passphrase ? savePassphrase : false,
      });
      this.importKeyName = '';
      this.importKeyPath = '';
      this.importKeyPem = '';
      this.importKeyPassphrase = '';
      this.importKeySavePassphrase = true;
      await this.loadAll();
      const suffix = created.hasSavedPassphrase
        ? ' (Passphrase verschlüsselt gespeichert)'
        : created.unlocked
          ? ' (im RAM entsperrt)'
          : '';
      this.toast.success(`SSH-Key „${created.name}“ importiert${suffix}.`);
    } catch (err) {
      this.toast.error(this.extractErr(err, 'Key-Import fehlgeschlagen.'));
    } finally {
      this.importingKey.set(false);
    }
  }

  toggleUnlockKey(k: SSHKey): void {
    if (this.unlockingKeyId() === k.id) {
      this.unlockingKeyId.set(null);
      this.unlockPassphrase = '';
      return;
    }
    this.unlockingKeyId.set(k.id);
    this.unlockPassphrase = '';
    this.unlockRememberPassphrase = true;
  }

  async submitUnlockKey(k: SSHKey): Promise<void> {
    if (!this.unlockPassphrase) return;
    this.unlockingKey.set(true);
    try {
      const res = await this.api.unlockSSHKey(k.id, this.unlockPassphrase, this.unlockRememberPassphrase);
      this.unlockPassphrase = '';
      this.unlockingKeyId.set(null);
      await this.loadAll();
      if (res.hasSavedPassphrase) {
        this.toast.success(`SSH-Key „${k.name}“ entsperrt und Passphrase verschlüsselt gespeichert.`);
      } else {
        this.toast.show(`SSH-Key „${k.name}“ im Arbeitsspeicher entsperrt.`);
      }
    } catch (err) {
      this.toast.error(this.extractErr(err, 'Passphrase ungültig.'));
    } finally {
      this.unlockingKey.set(false);
    }
  }

  async lockKey(k: SSHKey): Promise<void> {
    try {
      await this.api.lockSSHKey(k.id);
      await this.loadAll();
      this.toast.show(`SSH-Key „${k.name}“ im RAM gesperrt.`);
    } catch (err) {
      this.toast.error(this.extractErr(err, 'Key konnte nicht gesperrt werden.'));
    }
  }

  async deleteSavedPassphrase(k: SSHKey): Promise<void> {
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Gespeicherte Passphrase für „${k.name}“ löschen?`,
        body: 'Die verschlüsselt gespeicherte Passphrase wird entfernt und der Key gesperrt. Zum Entsperren muss die Passphrase danach erneut eingegeben werden.',
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;
    try {
      await this.api.deleteSSHKeyPassphrase(k.id);
      await this.loadAll();
      this.toast.show(`Gespeicherte Passphrase für „${k.name}“ gelöscht und Key gesperrt.`);
    } catch (err) {
      this.toast.error(this.extractErr(err, 'Gespeicherte Passphrase konnte nicht gelöscht werden.'));
    }
  }

  hostsUsingKey(keyId: string): SSHHost[] {
    return this.hosts().filter((h) => h.keyId === keyId);
  }

  toggleAssignKey(k: SSHKey): void {
    if (this.assigningKeyId() === k.id) {
      this.assigningKeyId.set(null);
      return;
    }
    this.assigningKeyId.set(k.id);
    this.assignHostSelection.set(this.hostsUsingKey(k.id).map((h) => h.id));
  }

  toggleAssignHost(hostId: string, checked: boolean): void {
    const cur = this.assignHostSelection();
    if (checked) {
      if (!cur.includes(hostId)) this.assignHostSelection.set([...cur, hostId]);
    } else {
      this.assignHostSelection.set(cur.filter((id) => id !== hostId));
    }
  }

  selectAllHostsForAssign(): void {
    this.assignHostSelection.set(this.hosts().map((h) => h.id));
  }

  async submitAssignKey(k: SSHKey): Promise<void> {
    const ids = this.assignHostSelection();
    if (ids.length === 0) return;
    this.assigningKey.set(true);
    try {
      const res = await this.api.assignSSHKeyToHosts(k.id, ids);
      await this.loadAll();
      this.assigningKeyId.set(null);
      this.toast.show(`SSH-Key „${k.name}“ auf ${res.count} Server(n) zugewiesen.`);
    } catch (err) {
      this.toast.error(this.extractErr(err, 'Key-Zuweisung fehlgeschlagen.'));
    } finally {
      this.assigningKey.set(false);
    }
  }

  newHostWithKey(k: SSHKey): void {
    this.editingHostId.set(null);
    this.hostKeyId = k.id;
    this.hostKeyPath = '';
    this.activeTab.set('hosts');
    this.toast.show(`Neuer Server nutzt SSH-Key „${k.name}“.`);
  }

  async deleteKey(k: SSHKey): Promise<void> {
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `SSH-Key „${k.name}“ löschen?`,
        body: k.managed
          ? `Der verwaltete Private Key (${k.algorithm}) wird unwiderruflich aus dem Key-Vault entfernt. Hosts oder Gruppen, die diesen Key nutzen, verlieren den Zugriff.`
          : `Der Verweis auf den externen SSH-Key (${k.privateKeyPath}) wird aus dem Key-Vault entfernt. Die lokale Schlüsseldatei bleibt unverändert.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    try {
      await this.api.deleteSSHKey(k.id);
      if (this.lastGeneratedKey()?.id === k.id) {
        this.lastGeneratedKey.set(null);
      }
      await this.loadAll();
      this.toast.show(`SSH-Key „${k.name}“ gelöscht.`);
    } catch {
      this.toast.error('SSH-Key konnte nicht gelöscht werden.');
    }
  }

  // --- Tab 3: SSH Groups & Multi-Host Exec ---

  toggleGroupHost(hostId: string, checked: boolean): void {
    this.groupHostIds.update((prev) =>
      checked ? (prev.includes(hostId) ? prev : [...prev, hostId]) : prev.filter((id) => id !== hostId),
    );
  }

  startEditGroup(g: SSHGroup): void {
    this.editingGroupId.set(g.id);
    this.groupName = g.name;
    this.groupDescription = g.description ?? '';
    this.groupDefaultKeyId = g.defaultKeyId ?? '';
    this.groupAccessMode = g.accessMode === 'read-write' ? 'read-write' : 'read-only';
    this.groupHostIds.set([...(g.hostIds ?? [])]);
    this.groupAllowedCsv = (g.allowedCommands ?? []).join(', ');
    this.groupBlockedCsv = (g.blockedCommands ?? []).join(', ');
  }

  cancelEditGroup(): void {
    this.editingGroupId.set(null);
    this.groupName = '';
    this.groupDescription = '';
    this.groupDefaultKeyId = '';
    this.groupAccessMode = 'read-only';
    this.groupHostIds.set([]);
    this.groupAllowedCsv = '';
    this.groupBlockedCsv = '';
  }

  async saveGroup(): Promise<void> {
    if (!this.groupName.trim()) {
      this.toast.error('Bitte gib einen Gruppennamen an.');
      return;
    }
    this.savingGroup.set(true);
    try {
      const saved = await this.api.saveSSHGroup({
        id: this.editingGroupId() ?? undefined,
        name: this.groupName.trim(),
        description: this.groupDescription.trim(),
        defaultKeyId: this.groupDefaultKeyId.trim() || undefined,
        hostIds: this.groupHostIds(),
        accessMode: this.groupAccessMode,
        allowedCommands: this.parseCsv(this.groupAllowedCsv),
        blockedCommands: this.parseCsv(this.groupBlockedCsv),
      });
      this.cancelEditGroup();
      await this.loadAll();
      this.toast.success(`SSH-Gruppe „${saved.name}“ gespeichert.`);
    } catch (err) {
      this.toast.error(this.extractErr(err, 'SSH-Gruppe konnte nicht gespeichert werden.'));
    } finally {
      this.savingGroup.set(false);
    }
  }

  async deleteGroup(g: SSHGroup): Promise<void> {
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `SSH-Gruppe „${g.name}“ löschen?`,
        body: `Die Gruppe (${g.hostIds.length} Host(s), Modus: ${g.accessMode}) und ihre Befehls-Policies werden dauerhaft gelöscht. Bestehende Hosts bleiben erhalten.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    if (this.editingGroupId() === g.id) {
      this.cancelEditGroup();
    }
    try {
      await this.api.deleteSSHGroup(g.id);
      await this.loadAll();
      this.toast.show(`SSH-Gruppe „${g.name}“ gelöscht.`);
    } catch {
      this.toast.error('SSH-Gruppe konnte nicht gelöscht werden.');
    }
  }

  selectGroupForTester(g: SSHGroup): void {
    this.testGroupId.set(g.id);
    this.testHostFilter = '';
    this.execError.set('');
    this.execResults.set([]);
    this.toast.show(`Gruppe „${g.name}“ für den Befehlstester ausgewählt.`);
  }

  onTestGroupChange(groupId: string): void {
    this.testGroupId.set(groupId);
    this.testHostFilter = '';
    this.execError.set('');
    this.execResults.set([]);
  }

  async runGroupCommand(): Promise<void> {
    const gid = this.testGroupId();
    const cmd = this.testCommand.trim();
    if (!gid) {
      this.toast.error('Bitte wähle zuerst eine SSH-Gruppe aus.');
      return;
    }
    if (!cmd) {
      this.toast.error('Bitte gib einen Befehl ein.');
      return;
    }
    const grp = this.selectedTestGroup();
    // read-only groups are restricted server-side; read-write runs anything on every host
    if (grp?.accessMode === 'read-write') {
      const filter = this.testHostFilter;
      const confirmed = await firstValueFrom(
        this.dialog.confirm({
          title: `Befehl auf „${grp.name}“ ausführen?`,
          body: `„${cmd}“ wird ${filter ? `auf ${this.hostNameById(filter)}` : `parallel auf allen ${grp.hostIds.length} Host(s)`} der read-write-Gruppe ausgeführt.`,
          confirmLabel: 'Ausführen',
          cancelLabel: 'Abbrechen',
          danger: true,
        }),
      );
      if (!confirmed || this.testGroupId() !== gid) return;
    }
    this.execRunning.set(true);
    this.execError.set('');
    this.execResults.set([]);
    try {
      const res = await this.api.execSSHGroup(gid, cmd, this.testHostFilter);
      if (this.testGroupId() !== gid) return;
      const list = res.results ?? [];
      this.execResults.set(list);
      const okCount = list.filter((r) => r.ok).length;
      if (list.length === 0) {
        this.toast.show('Diese SSH-Gruppe enthält noch keine Hosts.');
      } else if (okCount === list.length) {
        this.toast.success(`Befehl auf ${okCount}/${list.length} Hosts erfolgreich ausgeführt.`);
      } else {
        this.toast.show(`Ausführung abgeschlossen: ${okCount}/${list.length} Hosts OK.`);
      }
    } catch (err) {
      const msg = this.extractErr(err, 'Gruppen-Befehl fehlgeschlagen.');
      this.execError.set(msg);
      this.toast.error(msg);
    } finally {
      this.execRunning.set(false);
    }
  }

  // --- Workspace SSH Group Assignment ---

  toggleWorkspaceGroup(groupId: string, checked: boolean): void {
    this.wsSelectedGroupIds.update((prev) =>
      checked ? (prev.includes(groupId) ? prev : [...prev, groupId]) : prev.filter((id) => id !== groupId),
    );
  }

  async saveWorkspaceGroups(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.savingWsGroups.set(true);
    try {
      await this.api.setWorkspaceSSHGroups(ws.id, this.wsSelectedGroupIds());
      await this.state.refreshWorkspaces();
      this.toast.success(`SSH-Freigaben für „${ws.name}“ gespeichert.`);
    } catch (err) {
      this.toast.error(this.extractErr(err, 'Workspace-Freigaben konnten nicht gespeichert werden.'));
    } finally {
      this.savingWsGroups.set(false);
    }
  }

  private parseCsv(raw: string): string[] {
    return raw
      .split(',')
      .map((s) => s.trim())
      .filter((s) => s.length > 0);
  }

  private extractErr(err: unknown, fallback: string): string {
    const e = err as { error?: { error?: string }; message?: string };
    return e?.error?.error || e?.message || fallback;
  }
}
