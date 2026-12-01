import { ChangeDetectionStrategy, Component, OnInit, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSpecItem,
  ZSpecList,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { DaemonStatus, UpdateApplyResult } from '../../core/models';

@Component({
  selector: 'app-providers',
  imports: [
    FormsModule,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZTableContainer,
    ZTable,
    ZSpecList,
    ZAlert,
    ZAlertAction,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <z-page-header
      title="Provider-Discovery, Daemon &amp; Setup"
      sub="Hintergrund-Daemon &amp; OS-Autostart, Self-Updates, LAN-Pairing und lokale AI-CLIs"
    >
      <button zBtn="primary" size="sm" [loading]="scanning()" (click)="rescan()">
        <z-icon name="refresh" size="sm" />
        PATH neu scannen
      </button>
    </z-page-header>

    <!-- Background Daemon & Autostart -->
    <z-panel title="Hintergrund-Daemon &amp; Autostart">
      <div class="z-cluster" zPanelActions>
        <button zBtn="ghost" size="sm" (click)="loadDaemon()">Status prüfen</button>
        @if (daemonStatus()?.autostartEnabled) {
          <button zBtn="danger" size="sm" [loading]="togglingAutostart()" (click)="toggleAutostart(false)">
            Autostart deaktivieren
          </button>
        } @else {
          <button zBtn="primary" size="sm" [loading]="togglingAutostart()" (click)="toggleAutostart(true)">
            <z-icon name="power_settings_new" size="sm" />
            Autostart aktivieren
          </button>
        }
      </div>

      @if (daemonStatus(); as d) {
        <div class="z-stack">
          <div class="z-cluster">
            <z-badge [status]="d.running ? 'success' : 'neutral'" [dot]="true">
              {{ d.running ? 'Läuft (PID ' + d.pid + ')' : 'Aktive Vordergrund-Instanz' }}
            </z-badge>
            <z-badge [status]="d.autostartEnabled ? 'success' : 'neutral'" [dot]="true">
              Autostart: {{ d.autostartEnabled ? 'Aktiv' : 'Aus' }}
            </z-badge>
            <span class="caption z-muted">{{ d.autostartMethod }}</span>
          </div>

          <z-spec-list [items]="daemonSpecs(d)" />

          <p class="caption z-muted" style="margin: 0;">
            CLI-Steuerung im Hintergrund:
            <span class="z-mono">zenit-ops --daemon</span> ·
            <span class="z-mono">zenit-ops --stop-daemon</span> ·
            <span class="z-mono">zenit-ops --install-autostart</span>
          </p>
        </div>
      }
    </z-panel>

    <!-- Updates & Releases -->
    <z-panel title="Updates &amp; Versionen (GitHub Releases)">
      <div class="z-cluster" zPanelActions>
        <button zBtn="secondary" size="sm" [loading]="checkingUpdate()" (click)="checkUpdates()">
          <z-icon name="sync" size="sm" />
          Auf Updates prüfen
        </button>
        @if (state.updateStatus()?.updateAvailable) {
          <button zBtn="primary" size="sm" [loading]="applyingUpdate()" (click)="installUpdate()">
            <z-icon name="system_update_alt" size="sm" />
            Update v{{ state.updateStatus()!.latestVersion }} jetzt installieren
          </button>
        }
      </div>

      <div class="z-stack">
        @if (updateApplied(); as res) {
          <z-alert status="success" [title]="'Update auf v' + res.installedVersion + ' installiert'">
            {{ res.message }} (SHA256: <span class="z-mono">{{ res.sha256.slice(0, 16) }}…</span>)
          </z-alert>
        }

        @if (state.updateStatus(); as st) {
          <div class="z-cluster">
            <span class="body-sm">Installiert: <strong class="z-mono">v{{ st.currentVersion }}</strong></span>
            @if (st.latestVersion) {
              <span class="body-sm z-muted">Neueste Version: <strong class="z-mono">v{{ st.latestVersion }}</strong></span>
            }
            @if (st.updateAvailable) {
              <z-badge status="warning" [dot]="true">Update verfügbar</z-badge>
            } @else if (!st.error) {
              <z-badge status="success" [dot]="true">Aktuell</z-badge>
            }
            @if (st.releaseUrl) {
              <a [href]="st.releaseUrl" target="_blank" rel="noopener noreferrer" class="body-sm">GitHub Release öffnen</a>
            }
          </div>
          @if (st.error) {
            <p class="caption z-muted" style="margin: 0;">{{ st.error }}</p>
          }
          @if (st.releaseNotes) {
            <pre class="ops-pipe-log mono-sm">{{ st.releaseNotes }}</pre>
          }
        } @else {
          <p class="body-sm z-muted" style="margin: 0;">
            Klicke auf „Auf Updates prüfen“, um GitHub Releases nach einer neueren Version zu durchsuchen. Per CLI ist dies jederzeit auch mit <span class="z-mono">zenit-ops --update</span> möglich.
          </p>
        }
      </div>
    </z-panel>

    <!-- Discovered CLI Providers -->
    <z-panel title="Erkannte CLI-Agenten">
      <div class="z-stack">
        <z-table-container ariaLabel="CLI Provider Status">
          <table zTable>
            <thead>
              <tr>
                <th>Provider</th>
                <th>Binary</th>
                <th>Status</th>
                <th>Version</th>
                <th>Erkannte Flags</th>
                <th>Standard</th>
              </tr>
            </thead>
            <tbody>
              @for (p of state.providers(); track p.id) {
                <tr>
                  <td class="title-sm">{{ p.name }}</td>
                  <td class="z-mono">{{ p.binary || '—' }}</td>
                  <td>
                    @if (p.found) {
                      <z-badge status="success" [dot]="true">Verfügbar</z-badge>
                    } @else {
                      <z-badge status="neutral" [dot]="true">Nicht gefunden</z-badge>
                    }
                  </td>
                  <td class="z-mono caption">{{ p.version || p.error || '—' }}</td>
                  <td class="z-mono caption">{{ p.flags.slice(0, 6).join(' ') || '—' }}</td>
                  <td>
                    @if (state.activeProvider() === p.id) {
                      <z-badge status="info">Aktiv</z-badge>
                    } @else {
                      <button zBtn="ghost" size="sm" (click)="state.switchProvider(p.id)">Auswählen</button>
                    }
                  </td>
                </tr>
              }
            </tbody>
          </table>
        </z-table-container>

        <p class="caption z-muted" style="margin: 0;">
          Schnell-Installation fehlender CLIs:
          <strong>Claude Code:</strong> <span class="z-mono">npm i -g &#64;anthropic-ai/claude-code</span> ·
          <strong>Codex CLI:</strong> <span class="z-mono">npm i -g &#64;openai/codex</span> ·
          <strong>Gemini CLI:</strong> <span class="z-mono">npm i -g &#64;google/gemini-cli</span>
        </p>
      </div>
    </z-panel>

    <div class="ops-grid-equal">
      <z-panel title="Custom CLI-Provider konfigurieren">
        <form class="z-stack" (ngSubmit)="saveCustom()">
          <z-field label="Anzeigename" for="cp-label">
            <input zInput id="cp-label" name="label" [(ngModel)]="customLabel" placeholder="Mein Lokaler Agent" />
          </z-field>
          <z-field label="CLI-Befehl (Binary)" for="cp-cmd">
            <input zInput id="cp-cmd" name="command" [mono]="true" [(ngModel)]="customCommand" placeholder="z. B. aider oder my-agent" />
          </z-field>
          <z-field label="Non-Interactive Flags (Leerzeichen-getrennt)" for="cp-flags">
            <input zInput id="cp-flags" name="flags" [mono]="true" [(ngModel)]="customFlags" placeholder="--yes --no-stream" />
          </z-field>
          <z-field [label]="promptArgsLabel" for="cp-args">
            <input zInput id="cp-args" name="args" [mono]="true" [(ngModel)]="customArgs" [placeholder]="promptPlaceholder" />
          </z-field>
          <div>
            <button zBtn="primary" type="submit" [loading]="savingCustom()">Custom-Provider speichern</button>
          </div>
        </form>
      </z-panel>

      <z-panel title="Netzwerk, LAN-Zugriff &amp; Persistenz">
        <button zBtn="ghost" size="sm" zPanelActions (click)="state.refreshSystemInfo()">Aktualisieren</button>
        <div class="z-stack">
          @if (state.systemInfo()?.lanAccessToken; as lanCode) {
            <z-alert status="info" title="Lokal ohne Code — LAN-Code für Handy &amp; Tablet">
              Lokal (<span class="z-mono">127.0.0.1</span>) brauchst du keinen Code. Über das LAN (<span class="z-mono">{{ state.systemInfo()!.lanUrl }}</span>) lautet dein Zugangscode:
              <strong class="z-mono">{{ lanCode }}</strong>
              <button zBtn="secondary" size="sm" zAlertAction (click)="copyLanCode(lanCode)">Code kopieren</button>
            </z-alert>
          }
          <z-spec-list [items]="systemSpecs()" />
        </div>
      </z-panel>
    </div>
  `,
})
export class ProvidersComponent implements OnInit {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  readonly scanning = signal(false);
  readonly savingCustom = signal(false);
  readonly checkingUpdate = signal(false);
  readonly applyingUpdate = signal(false);
  readonly togglingAutostart = signal(false);
  readonly daemonStatus = signal<DaemonStatus | null>(null);
  readonly updateApplied = signal<UpdateApplyResult | null>(null);
  readonly promptArgsLabel = 'Argumente (nutze {{prompt}} als Platzhalter)';
  readonly promptPlaceholder = '--message {{prompt}}';

  customLabel = 'Custom CLI';
  customCommand = '';
  customFlags = '';
  customArgs = '{{prompt}}';

  async ngOnInit(): Promise<void> {
    await Promise.all([this.state.refreshProviders(), this.loadDaemon()]);
    const info = this.state.systemInfo();
    if (info?.customProvider) {
      this.customLabel = info.customProvider.label || 'Custom CLI';
      this.customCommand = info.customProvider.command || '';
      this.customFlags = (info.customProvider.nonInteractiveFlags ?? []).join(' ');
      this.customArgs = (info.customProvider.args ?? []).join(' ');
    }
  }

  async loadDaemon(): Promise<void> {
    try {
      const st = await this.api.getDaemonStatus();
      this.daemonStatus.set(st);
    } catch {
      // ignore
    }
  }

  async toggleAutostart(enable: boolean): Promise<void> {
    this.togglingAutostart.set(true);
    try {
      const res = enable ? await this.api.enableAutostart() : await this.api.disableAutostart();
      this.daemonStatus.set(res.status);
      this.toast.success(res.message);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Autostart-Änderung fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.togglingAutostart.set(false);
    }
  }

  daemonSpecs(d: DaemonStatus): ZSpecItem[] {
    return [
      { term: 'Betriebssystem', value: d.os, mono: true },
      { term: 'Autostart-Datei', value: d.autostartPath, mono: true },
      { term: 'Daemon-Log', value: d.logPath, mono: true },
    ];
  }

  async copyLanCode(code: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(code);
      this.toast.success('LAN-Zugangscode kopiert.');
    } catch {
      this.toast.show(`LAN-Code: ${code}`);
    }
  }

  async checkUpdates(): Promise<void> {
    this.checkingUpdate.set(true);
    try {
      const res = await this.state.refreshUpdateStatus();
      if (res?.updateAvailable) {
        this.toast.show(`Neues Release v${res.latestVersion} verfügbar.`, { status: 'info' });
      } else if (res?.error) {
        this.toast.show(res.error);
      } else {
        this.toast.success('Zenit Ops ist auf dem neuesten Stand.');
      }
    } finally {
      this.checkingUpdate.set(false);
    }
  }

  async installUpdate(): Promise<void> {
    this.applyingUpdate.set(true);
    try {
      const res = await this.api.applyUpdate();
      this.updateApplied.set(res);
      await this.state.refreshUpdateStatus();
      this.toast.success(res.message);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Update fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.applyingUpdate.set(false);
    }
  }

  systemSpecs(): ZSpecItem[] {
    const info = this.state.systemInfo();
    if (!info) return [];
    return [
      { term: 'Version', value: info.version, mono: true },
      { term: 'Lokal (ohne Code)', value: info.localUrl, mono: true },
      { term: 'LAN-URL (mit Code)', value: info.lanUrl, mono: true },
      { term: 'Datenverzeichnis', value: info.dataDir, mono: true },
      { term: 'Token-Datei', value: info.tokenPath || 'ZENIT_OPS_TOKEN (Env)', mono: true },
    ];
  }

  async rescan(): Promise<void> {
    this.scanning.set(true);
    try {
      const res = await this.api.discoverProviders();
      this.state.providers.set(res.providers ?? []);
      this.toast.success('Provider Auto-Discovery abgeschlossen.');
    } catch {
      this.toast.error('Auto-Discovery fehlgeschlagen.');
    } finally {
      this.scanning.set(false);
    }
  }

  async saveCustom(): Promise<void> {
    this.savingCustom.set(true);
    try {
      const res = await this.api.setCustomProvider({
        label: this.customLabel.trim() || 'Custom CLI',
        command: this.customCommand.trim(),
        nonInteractiveFlags: this.customFlags.trim() ? this.customFlags.trim().split(/\s+/) : [],
        args: this.customArgs.trim() ? this.customArgs.trim().split(/\s+/) : [],
      });
      this.state.providers.set(res.providers ?? []);
      await this.state.refreshSystemInfo();
      this.toast.success('Custom CLI-Provider gespeichert und geprüft.');
    } catch {
      this.toast.error('Custom-Provider konnte nicht gespeichert werden.');
    } finally {
      this.savingCustom.set(false);
    }
  }
}
