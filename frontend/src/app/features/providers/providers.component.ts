import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  OnInit,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { FormsModule } from '@angular/forms';
import { firstValueFrom } from 'rxjs';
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
  ZTheme,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  DaemonLogsResponse,
  DoctorReport,
  MCPInfo,
  ProviderStatus,
  UpdateApplyResult,
} from '../../core/models';
import { ProvidersAgentsPanelComponent } from './providers-agents-panel.component';
import { ProvidersDaemonPanelComponent } from './providers-daemon-panel.component';
import { ProvidersDoctorPanelComponent } from './providers-doctor-panel.component';
import { ProvidersMcpPanelComponent } from './providers-mcp-panel.component';
import { ProvidersThemePanelComponent } from './providers-theme-panel.component';
import {
  ACCENT_OPTIONS,
  CLI_QUICK_SNIPPETS,
  CliSnippet,
  DoctorCategoryGroup,
  ExtendedDaemonStatus,
  MCP_CLIENTS,
  SCHEME_OPTIONS,
  accentLabel,
  buildDaemonSpecs,
  buildDoctorGroups,
  buildSystemSpecs,
  countDiscoveredModels,
  daemonModeLabel,
  daemonStatusBadgeStatus,
  daemonStatusBadgeText,
  doctorStatusBadge,
  doctorStatusLabel,
  extractApiErrorMessage,
  extractDaemonLogLineCount,
  formatDaemonLogsSummary,
  formatDoctorTimestamp,
  formatThemeStatusSummary,
  isBackgroundDaemonRunning,
  isDefaultTheme,
  isModelDiscovered,
  mcpCategoryLabel,
  mcpCategoryStatus,
  modelTierLabel,
  modelTierStatus,
  resolveMcpSnippet,
  resolveNextMcpTabIndex,
  schemeLabel,
  splitWhitespaceTokens,
} from './providers-ui.util';

@Component({
  selector: 'app-providers',
  standalone: true,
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
    ProvidersDoctorPanelComponent,
    ProvidersThemePanelComponent,
    ProvidersMcpPanelComponent,
    ProvidersAgentsPanelComponent,
    ProvidersDaemonPanelComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './providers.component.html',
  styleUrl: './providers.component.css',
})
export class ProvidersComponent implements OnInit {
  readonly state = inject(WorkstationStateService);
  readonly theme = inject(ZTheme);
  private readonly api = inject(ApiService);
  private readonly http = inject(HttpClient);
  private readonly toast = inject(ZToast);

  readonly schemeOptions = SCHEME_OPTIONS;
  readonly accentOptions = ACCENT_OPTIONS;
  readonly cliSnippets = CLI_QUICK_SNIPPETS;

  readonly doctorReport = signal<DoctorReport | null>(null);
  readonly loadingDoctor = signal<boolean>(false);
  readonly doctorError = signal<string>('');
  readonly copiedCliId = signal<string | null>(null);

  readonly mcpClients = MCP_CLIENTS;
  readonly mcpInfo = signal<MCPInfo | null>(null);
  readonly loadingMcp = signal<boolean>(false);
  readonly selectedMcpClient = signal<string>('antigravity');
  readonly copiedMcpSnippet = signal<boolean>(false);

  readonly scanning = signal(false);
  readonly switchingDefault = signal(false);
  readonly savingCustom = signal(false);
  readonly checkingUpdate = signal(false);
  readonly applyingUpdate = signal(false);
  readonly togglingAutostart = signal(false);
  readonly daemonStatus = signal<ExtendedDaemonStatus | null>(null);
  readonly daemonLogsOpen = signal(false);
  readonly daemonLogs = signal('');
  readonly daemonLogsLineCount = signal(0);
  readonly daemonLogsPath = signal('');
  readonly daemonLogsLoaded = signal(false);
  readonly loadingDaemonLogs = signal(false);
  readonly daemonLogsError = signal('');
  readonly updateApplied = signal(false);
  readonly updateApplyResult = signal<UpdateApplyResult | null>(null);
  readonly promptArgsLabel = 'Argumente (nutze {{prompt}} als Platzhalter)';
  readonly promptPlaceholder = '--message {{prompt}}';

  private doctorLoadSeq = 0;
  private mcpLoadSeq = 0;
  private daemonLogsSeq = 0;
  private mcpCopyTimer: ReturnType<typeof setTimeout> | null = null;
  private cliCopyTimer: ReturnType<typeof setTimeout> | null = null;

  readonly doctorGroups = computed<DoctorCategoryGroup[]>(() =>
    buildDoctorGroups(this.doctorReport()),
  );

  readonly isDefaultTheme = computed<boolean>(() =>
    isDefaultTheme(this.theme.scheme(), this.theme.accent()),
  );

  readonly themeStatusSummary = computed<string>(() =>
    formatThemeStatusSummary(
      this.theme.scheme(),
      this.theme.resolvedScheme(),
      this.theme.accent(),
      this.accentOptions,
    ),
  );

  readonly daemonLogsSummary = computed<string>(() =>
    formatDaemonLogsSummary({
      loading: this.loadingDaemonLogs(),
      error: this.daemonLogsError(),
      loaded: this.daemonLogsLoaded(),
      lineCount: this.daemonLogsLineCount(),
    }),
  );

  readonly selectedMcpSnippet = computed<string>(() =>
    resolveMcpSnippet(this.mcpInfo(), this.selectedMcpClient(), this.mcpClients),
  );

  readonly antigravityProvider = computed<ProviderStatus | null>(
    () => this.state.providers().find((p) => p.id === 'antigravity') ?? null,
  );

  readonly antigravityLiveModelCount = computed<number>(() =>
    countDiscoveredModels(this.antigravityProvider()),
  );

  readonly doctorStatusBadge = doctorStatusBadge;
  readonly doctorStatusLabel = doctorStatusLabel;
  readonly formatDoctorTimestamp = formatDoctorTimestamp;
  readonly schemeLabel = schemeLabel;
  readonly mcpCategoryLabel = mcpCategoryLabel;
  readonly mcpCategoryStatus = mcpCategoryStatus;
  readonly modelTierStatus = modelTierStatus;
  readonly modelTierLabel = modelTierLabel;
  readonly isModelDiscovered = isModelDiscovered;
  readonly isBackgroundDaemonRunning = isBackgroundDaemonRunning;
  readonly daemonModeLabel = daemonModeLabel;
  readonly daemonStatusBadgeStatus = daemonStatusBadgeStatus;
  readonly daemonStatusBadgeText = daemonStatusBadgeText;
  readonly daemonSpecs = buildDaemonSpecs;

  customLabel = 'Custom CLI';
  customCommand = '';
  customFlags = '';
  customArgs = '{{prompt}}';

  private readonly destroyRef = inject(DestroyRef);
  private lastWorkspaceId: string | null = null;

  constructor() {
    this.destroyRef.onDestroy(() => {
      if (this.mcpCopyTimer) {
        clearTimeout(this.mcpCopyTimer);
        this.mcpCopyTimer = null;
      }
      if (this.cliCopyTimer) {
        clearTimeout(this.cliCopyTimer);
        this.cliCopyTimer = null;
      }
    });

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      untracked(() => {
        void this.loadMcpInfo(wsId);
      });
    });
  }

  async ngOnInit(): Promise<void> {
    await Promise.all([
      this.runSystemDoctor(false),
      this.state.refreshProviders(),
      this.loadDaemon(),
      this.loadMcpInfo(this.state.selectedWorkspaceId()),
    ]);
    const info = this.state.systemInfo();
    if (info?.customProvider) {
      this.customLabel = info.customProvider.label || 'Custom CLI';
      this.customCommand = info.customProvider.command || '';
      this.customFlags = (info.customProvider.nonInteractiveFlags ?? []).join(' ');
      this.customArgs = (info.customProvider.args ?? []).join(' ');
    }
  }

  async runSystemDoctor(notify = false): Promise<void> {
    const seq = ++this.doctorLoadSeq;
    this.loadingDoctor.set(true);
    this.doctorError.set('');
    try {
      const report = await this.api.getSystemDoctor();
      if (seq !== this.doctorLoadSeq) return;
      this.doctorReport.set(report);
      if (notify) {
        const s = report.summary;
        const msg = `System-Doctor: ${s.pass} OK, ${s.warn} Hinweise, ${s.fail} Fehler.`;
        if (s.fail > 0) {
          this.toast.show(msg, { status: 'warning' });
        } else {
          this.toast.success(msg);
        }
      }
    } catch (err: unknown) {
      if (seq !== this.doctorLoadSeq) return;
      const msg = extractApiErrorMessage(err, 'System-Doctor konnte nicht ausgeführt werden.');
      this.doctorError.set(msg);
      if (notify) {
        this.toast.error(msg);
      }
    } finally {
      if (seq === this.doctorLoadSeq) {
        this.loadingDoctor.set(false);
      }
    }
  }

  selectScheme(scheme: string): void {
    this.theme.setScheme(scheme);
  }

  selectAccent(accentId: string): void {
    this.theme.setAccent(accentId);
  }

  resetTheme(): void {
    this.theme.reset();
    this.toast.show('Design auf Standard (Dunkel · Rot) zurückgesetzt.');
  }

  accentLabel(accentId: string): string {
    return accentLabel(accentId, this.accentOptions);
  }

  async copyCliSnippet(item: CliSnippet): Promise<void> {
    try {
      await navigator.clipboard.writeText(item.command);
      this.copiedCliId.set(item.id);
      if (this.cliCopyTimer) {
        clearTimeout(this.cliCopyTimer);
      }
      this.cliCopyTimer = setTimeout(() => {
        this.copiedCliId.set(null);
      }, 2000);
      this.toast.success(`Befehl „${item.label}“ kopiert.`);
    } catch {
      this.toast.error('Befehl konnte nicht in die Zwischenablage kopiert werden.');
    }
  }

  async loadMcpInfo(workspaceId = this.state.selectedWorkspaceId()): Promise<void> {
    const seq = ++this.mcpLoadSeq;
    this.loadingMcp.set(true);
    try {
      const info = await this.api.getMCPInfo(workspaceId);
      if (seq !== this.mcpLoadSeq) return;
      this.mcpInfo.set(info);
    } catch {
      if (seq !== this.mcpLoadSeq) return;
      this.mcpInfo.set(null);
    } finally {
      if (seq === this.mcpLoadSeq) {
        this.loadingMcp.set(false);
      }
    }
  }

  selectMcpClient(clientId: string): void {
    this.selectedMcpClient.set(clientId);
    this.copiedMcpSnippet.set(false);
  }

  onMcpTabKeydown(event: KeyboardEvent, index: number): void {
    const nextIdx = resolveNextMcpTabIndex(event.key, index, this.mcpClients.length);
    if (nextIdx === null) return;
    event.preventDefault();
    const nextClient = this.mcpClients[nextIdx];
    this.selectMcpClient(nextClient.id);
    queueMicrotask(() => {
      const el = document.getElementById(`mcp-tab-${nextClient.id}`);
      el?.focus();
    });
  }

  async copyMcpSnippet(): Promise<void> {
    const snippet = this.selectedMcpSnippet();
    if (!snippet) return;
    const clientLabel =
      this.mcpClients.find((c) => c.id === this.selectedMcpClient())?.label ??
      this.selectedMcpClient();
    try {
      await navigator.clipboard.writeText(snippet);
      this.copiedMcpSnippet.set(true);
      if (this.mcpCopyTimer) {
        clearTimeout(this.mcpCopyTimer);
      }
      this.mcpCopyTimer = setTimeout(() => {
        this.copiedMcpSnippet.set(false);
      }, 2000);
      this.toast.success(`MCP-Konfiguration für ${clientLabel} kopiert.`);
    } catch {
      this.toast.error('Konfiguration konnte nicht in die Zwischenablage kopiert werden.');
    }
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
      const st = await firstValueFrom(this.http.get<ExtendedDaemonStatus>('/api/system/daemon'));
      this.daemonStatus.set(st);
    } catch {
      // ignore
    }
  }

  onDaemonLogsToggle(open: boolean): void {
    this.daemonLogsOpen.set(open);
    if (open && !this.loadingDaemonLogs()) {
      void this.loadDaemonLogs();
    }
  }

  async loadDaemonLogs(): Promise<void> {
    const seq = ++this.daemonLogsSeq;
    this.loadingDaemonLogs.set(true);
    this.daemonLogsError.set('');
    try {
      const res = await firstValueFrom(
        this.http.get<DaemonLogsResponse>('/api/system/daemon/logs?tail=200'),
      );
      if (seq !== this.daemonLogsSeq) return;
      const logsText = res.logs ?? '';
      this.daemonLogs.set(logsText);
      this.daemonLogsLineCount.set(extractDaemonLogLineCount(res));
      this.daemonLogsPath.set(res.logPath ?? '');
      this.daemonLogsLoaded.set(true);
    } catch (err: unknown) {
      if (seq !== this.daemonLogsSeq) return;
      this.daemonLogsError.set(
        extractApiErrorMessage(err, 'Daemon-Logs konnten nicht geladen werden.'),
      );
    } finally {
      if (seq === this.daemonLogsSeq) {
        this.loadingDaemonLogs.set(false);
      }
    }
  }

  async toggleAutostart(enable: boolean): Promise<void> {
    this.togglingAutostart.set(true);
    try {
      const res = enable ? await this.api.enableAutostart() : await this.api.disableAutostart();
      this.daemonStatus.set(res.status as ExtendedDaemonStatus);
      this.toast.success(res.message);
    } catch (err: unknown) {
      this.toast.error(extractApiErrorMessage(err, 'Autostart-Änderung fehlgeschlagen.'));
    } finally {
      this.togglingAutostart.set(false);
    }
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
      if (res && !res.updateAvailable && !res.error) {
        this.updateApplied.set(false);
        this.updateApplyResult.set(null);
      }
      if (res?.updateAvailable) {
        if (this.updateApplied()) {
          this.toast.show('Update bereits installiert — bitte Zenit Ops neu starten.', {
            status: 'info',
          });
        } else {
          this.toast.show(`Neues Release v${res.latestVersion} verfügbar.`, { status: 'info' });
        }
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
      this.updateApplyResult.set(res);
      this.updateApplied.set(true);
      this.toast.success(
        res.message || 'Update installiert — Neustart von Zenit Ops erforderlich.',
      );
    } catch (err: unknown) {
      this.toast.error(extractApiErrorMessage(err, 'Update fehlgeschlagen.'));
    } finally {
      this.applyingUpdate.set(false);
    }
  }

  systemSpecs(): ZSpecItem[] {
    return buildSystemSpecs(this.state.systemInfo());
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
        nonInteractiveFlags: splitWhitespaceTokens(this.customFlags),
        args: splitWhitespaceTokens(this.customArgs),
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
