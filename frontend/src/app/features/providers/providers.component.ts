import { ChangeDetectionStrategy, Component, OnInit, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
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
import { UpdateApplyResult } from '../../core/models';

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
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <z-page-header
      title="Provider-Discovery & System-Setup"
      sub="Automatische Erkennung lokaler AI-CLIs im PATH, Custom-Provider-Konfiguration, LAN-Zugriff und Self-Updates"
    >
      <button zBtn="primary" size="sm" [loading]="scanning()" (click)="rescan()">
        <z-icon name="refresh" size="sm" />
        PATH neu scannen
      </button>
    </z-page-header>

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

    <z-panel title="Erkannte CLI-Agenten">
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
        <z-spec-list [items]="systemSpecs()" />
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
  readonly updateApplied = signal<UpdateApplyResult | null>(null);
  readonly promptArgsLabel = 'Argumente (nutze {{prompt}} als Platzhalter)';
  readonly promptPlaceholder = '--message {{prompt}}';

  customLabel = 'Custom CLI';
  customCommand = '';
  customFlags = '';
  customArgs = '{{prompt}}';

  async ngOnInit(): Promise<void> {
    await this.state.refreshProviders();
    const info = this.state.systemInfo();
    if (info?.customProvider) {
      this.customLabel = info.customProvider.label || 'Custom CLI';
      this.customCommand = info.customProvider.command || '';
      this.customFlags = (info.customProvider.nonInteractiveFlags ?? []).join(' ');
      this.customArgs = (info.customProvider.args ?? []).join(' ');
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
      { term: 'Lokale URL', value: info.localUrl, mono: true },
      { term: 'LAN-URL (0.0.0.0)', value: info.lanUrl, mono: true },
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
