import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSpecItem,
  ZSpecList,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { DaemonStatus, ModelOption, ProviderStatus, UpdateApplyResult } from '../../core/models';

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
    ZSpecList,
    ZAlert,
    ZAlertAction,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .ops-agy-routing-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 820px) {
      .ops-agy-routing-grid {
        grid-template-columns: repeat(3, minmax(0, 1fr));
      }
    }

    .ops-agy-tier-box {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: start;
    }

    .ops-provider-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 960px) {
      .ops-provider-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .ops-provider-card {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: start;
    }

    .ops-provider-card--active {
      border-color: var(--info);
    }

    .ops-provider-card__head {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .ops-provider-models {
      display: grid;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .ops-model-row {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .ops-model-row__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .ops-text-reset {
      margin: 0;
    }
  `,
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

    <!-- Dedicated Antigravity Orchestrator Control Panel -->
    <z-panel title="Antigravity Orchestrator (Gemini 4 Neon + Hydrogen)">
      <div class="z-cluster" zPanelActions>
        <button zBtn="secondary" size="sm" [loading]="scanning()" (click)="rescan()">
          <z-icon name="refresh" size="sm" />
          Modelle neu scannen
        </button>
        @if (antigravityProvider(); as agy) {
          @if (state.activeProvider() === 'antigravity') {
            <z-badge status="success" [dot]="true">Standard-Provider aktiv</z-badge>
          } @else if (agy.found) {
            <button zBtn="primary" size="sm" [loading]="switchingDefault()" (click)="setAntigravityDefault()">
              <z-icon name="bolt" size="sm" />
              Antigravity als Standard setzen
            </button>
          } @else {
            <z-badge status="neutral" [dot]="true">agy nicht installiert</z-badge>
          }
        }
      </div>

      <div class="z-stack">
        @if (antigravityProvider(); as agy) {
          <div class="z-cluster">
            <z-badge [status]="agy.found ? 'success' : 'neutral'" [dot]="true">
              {{ agy.found ? 'CLI bereit (agy)' : 'CLI nicht im PATH gefunden' }}
            </z-badge>
            @if (agy.version) {
              <z-badge status="neutral">{{ agy.version }}</z-badge>
            }
            @if (agy.models && agy.models.length > 0) {
              <z-badge status="info">{{ agy.models.length }} Modelle verfügbar</z-badge>
            }
            @if (antigravityLiveModelCount() > 0) {
              <z-badge status="success" [dot]="true">{{ antigravityLiveModelCount() }} via agy models Live erkannt</z-badge>
            }
          </div>
        }

        <p class="body-sm z-muted ops-text-reset">
          Zenit Ops steuert lokale Antigravity-Sessions non-interaktiv über
          <span class="z-mono">agy -p</span> und liest verfügbare Modell-Slugs automatisch per Live-Discovery
          (<span class="z-mono">agy models</span>) aus. Im Multi-Agent-Workflow greift das automatische
          <strong>Neon + Hydrogen Rollen-Routing</strong>:
        </p>

        <div class="ops-agy-routing-grid">
          <div class="ops-agy-tier-box">
            <div class="z-cluster">
              <z-badge status="info">Planner</z-badge>
              <span class="title-sm">Gemini 4 Neon</span>
            </div>
            <div class="caption z-mono z-subtle">gemini-4-neon</div>
            <p class="caption z-muted ops-text-reset">
              Für Architektur, Backend-APIs, <span class="z-mono">CONTRACTS.md</span> und
              <span class="z-mono">zenit-ui</span> Design-System-Komponenten.
            </p>
          </div>

          <div class="ops-agy-tier-box">
            <div class="z-cluster">
              <z-badge status="success">Fast · 4x Quota</z-badge>
              <span class="title-sm">Gemini 4 Hydrogen</span>
            </div>
            <div class="caption z-mono z-subtle">gemini-4-hydrogen</div>
            <p class="caption z-muted ops-text-reset">
              ~4× günstiger im Quota — ideal für parallele Frontend-, Daemon- und Worker-Agenten.
            </p>
          </div>

          <div class="ops-agy-tier-box">
            <div class="z-cluster">
              <z-badge status="warning">Deep · Eskalation</z-badge>
              <span class="title-sm">Auto-Retry-Eskalation</span>
            </div>
            <div class="caption z-mono z-subtle">gemini-4-neon / gemini-4-neon-xhigh</div>
            <p class="caption z-muted ops-text-reset">
              Bei fehlgeschlagenen Hooks oder Retries eskaliert Hydrogen automatisch auf Neon
              (und Neon bei Bedarf auf <span class="z-mono">xhigh</span>).
            </p>
          </div>
        </div>
      </div>
    </z-panel>

    <!-- Discovered CLI Providers & Models -->
    <z-panel title="Erkannte CLI-Agenten &amp; Modelle">
      <div class="z-cluster" zPanelActions>
        <button zBtn="ghost" size="sm" [loading]="scanning()" (click)="rescan()">
          <z-icon name="refresh" size="sm" />
          Modelle neu scannen
        </button>
      </div>

      <div class="z-stack">
        <div class="ops-provider-grid">
          @for (p of state.providers(); track p.id) {
            <article class="ops-provider-card" [class.ops-provider-card--active]="state.activeProvider() === p.id">
              <div class="ops-provider-card__head">
                <div>
                  <div class="z-cluster">
                    <span class="title-sm">{{ p.name }}</span>
                    @if (p.found) {
                      <z-badge status="success" [dot]="true">Verfügbar</z-badge>
                    } @else {
                      <z-badge status="neutral" [dot]="true">Nicht gefunden</z-badge>
                    }
                    @if (state.activeProvider() === p.id) {
                      <z-badge status="info">Aktiv</z-badge>
                    }
                  </div>
                  <div class="caption z-mono z-subtle">
                    {{ p.binary || '—' }}
                    @if (p.version) {
                      · {{ p.version }}
                    }
                  </div>
                </div>

                @if (state.activeProvider() !== p.id) {
                  <button zBtn="ghost" size="sm" (click)="selectDefaultProvider(p.id)">
                    Auswählen
                  </button>
                }
              </div>

              @if (p.error && !p.found) {
                <p class="caption z-muted ops-text-reset">{{ p.error }}</p>
              }

              @if (p.flags && p.flags.length > 0) {
                <div class="caption z-mono z-subtle">
                  Flags: {{ p.flags.slice(0, 6).join(' ') }}
                </div>
              }

              @if (p.models && p.models.length > 0) {
                <div class="ops-provider-models">
                  <div class="caption z-muted">Verfügbare Modelle ({{ p.models.length }})</div>
                  @for (m of p.models; track m.id) {
                    <div class="ops-model-row">
                      <div class="ops-model-row__head">
                        <div class="z-cluster">
                          <span class="body-sm">{{ m.label }}</span>
                          <span class="caption z-mono z-subtle">{{ m.id }}</span>
                        </div>
                        <div class="z-cluster">
                          @if (m.tier) {
                            <z-badge [status]="modelTierStatus(m.tier)">{{ modelTierLabel(m.tier) }}</z-badge>
                          }
                          @if (isModelDiscovered(m)) {
                            <z-badge status="success" [dot]="true">Live</z-badge>
                          }
                        </div>
                      </div>
                      @if (m.description) {
                        <p class="caption z-muted ops-text-reset">{{ m.description }}</p>
                      }
                    </div>
                  }
                </div>
              }
            </article>
          }
        </div>

        <p class="caption z-muted ops-text-reset">
          Schnell-Installation fehlender CLIs:
          <strong>Antigravity:</strong> <span class="z-mono">agy</span> ·
          <strong>Claude Code:</strong> <span class="z-mono">npm i -g &#64;anthropic-ai/claude-code</span> ·
          <strong>Codex CLI:</strong> <span class="z-mono">npm i -g &#64;openai/codex</span> ·
          <strong>Gemini CLI:</strong> <span class="z-mono">npm i -g &#64;google/gemini-cli</span>
        </p>
      </div>
    </z-panel>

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

          <p class="caption z-muted ops-text-reset">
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
            <p class="caption z-muted ops-text-reset">{{ st.error }}</p>
          }
          @if (st.releaseNotes) {
            <pre class="ops-pipe-log mono-sm">{{ st.releaseNotes }}</pre>
          }
        } @else {
          <p class="body-sm z-muted ops-text-reset">
            Klicke auf „Auf Updates prüfen“, um GitHub Releases nach einer neueren Version zu durchsuchen. Per CLI ist dies jederzeit auch mit <span class="z-mono">zenit-ops --update</span> möglich.
          </p>
        }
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
  readonly switchingDefault = signal(false);
  readonly savingCustom = signal(false);
  readonly checkingUpdate = signal(false);
  readonly applyingUpdate = signal(false);
  readonly togglingAutostart = signal(false);
  readonly daemonStatus = signal<DaemonStatus | null>(null);
  readonly updateApplied = signal<UpdateApplyResult | null>(null);
  readonly promptArgsLabel = 'Argumente (nutze {{prompt}} als Platzhalter)';
  readonly promptPlaceholder = '--message {{prompt}}';

  readonly antigravityProvider = computed<ProviderStatus | null>(
    () => this.state.providers().find((p) => p.id === 'antigravity') ?? null,
  );

  readonly antigravityLiveModelCount = computed<number>(() => {
    const agy = this.antigravityProvider();
    if (!agy?.models) return 0;
    return agy.models.filter((m) => this.isModelDiscovered(m)).length;
  });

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

  modelTierStatus(tier?: string): ZBadgeStatus {
    switch ((tier ?? '').toLowerCase()) {
      case 'planner':
        return 'info';
      case 'fast':
        return 'success';
      case 'deep':
        return 'warning';
      case 'orchestrator':
        return 'info';
      case 'standard':
      default:
        return 'neutral';
    }
  }

  modelTierLabel(tier?: string): string {
    switch ((tier ?? '').toLowerCase()) {
      case 'planner':
        return 'Planner';
      case 'fast':
        return 'Fast · 4x Quota';
      case 'deep':
        return 'Deep';
      case 'orchestrator':
        return 'Orchestrator';
      case 'standard':
        return 'Standard';
      default:
        return tier || 'Standard';
    }
  }

  isModelDiscovered(m: ModelOption): boolean {
    return Boolean((m as ModelOption & { discovered?: boolean }).discovered);
  }

  async setAntigravityDefault(): Promise<void> {
    this.switchingDefault.set(true);
    try {
      await this.state.switchProvider('antigravity');
      this.toast.success('Antigravity (agy) als Standard-Provider gesetzt.');
    } finally {
      this.switchingDefault.set(false);
    }
  }

  async selectDefaultProvider(providerId: string): Promise<void> {
    await this.state.switchProvider(providerId);
    this.toast.success(`Standard-Provider auf „${providerId}“ umgestellt.`);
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
      this.toast.success('Provider & Modelle neu gescannt.');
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
