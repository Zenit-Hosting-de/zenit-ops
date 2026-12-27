import {
  ChangeDetectionStrategy,
  Component,
  OnDestroy,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZBadge,
  ZButton,
  ZDialog,
  ZEmptyAction,
  ZEmptyState,
  ZIcon,
  ZMetric,
  ZMetrics,
  ZPageHeader,
  ZSegment,
  ZSegmentOption,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import {
  DeepCreateServiceRequest,
  DevOpsDeepApiService,
  DockerComposeAction,
  DockerContainerInspect,
  DockerContainerStats,
} from '../../core/devops-deep-api.service';
import {
  ComposeStackInfo,
  DockerActionResult,
  DockerContainerInfo,
  DockerOverview,
  EnvVarEntry,
  EnvVaultReport,
  EnvVaultSyncResult,
  ServiceLogLine,
  ServiceRuntime,
  WorkspaceServicesSnapshot,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { copyToClipboard } from '../../core/utils/clipboard.util';
import { extractError } from '../../core/utils/error.util';
import { ServicesDevstackTabComponent } from './services-devstack-tab.component';
import { ServicesDockerTabComponent } from './services-docker-tab.component';
import { ServicesEnvHygieneTabComponent } from './services-env-hygiene-tab.component';
import {
  CustomServiceFormDraft,
  DockerContainerAction,
  DockerContainerBusyAction,
  DockerDetailTab,
  EnvStatusFilter,
  EnvVarEditorDraft,
  LogClearedMarker,
  ServiceBusyAction,
  ServiceControlAction,
  ServicesHubTab,
  buildClearLogsMarker,
  clampPercent,
  createClosedEnvEditorDraft,
  createInitialCustomServiceDraft,
  envVarRowKey,
  extractDockerActionResult,
  formatLogsForCopy,
  formatNumberDe,
  formatTimeDe,
  isDockerDetailTab,
  isServiceActive,
  isServicesHubTab,
  parseCsv,
  pickEnvFileForEntry,
  resolveLayerIdForEntry,
  tokenizeCommand,
} from './services-ui.util';

@Component({
  selector: 'app-services',
  imports: [
    RouterLink,
    ZPageHeader,
    ZMetrics,
    ZMetric,
    ZBadge,
    ZButton,
    ZSegment,
    ZEmptyState,
    ZEmptyAction,
    ZIcon,
    ServicesDevstackTabComponent,
    ServicesDockerTabComponent,
    ServicesEnvHygieneTabComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './services.component.html',
  styleUrl: './services.component.css',
})
export class ServicesComponent implements OnDestroy {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly deepApi = inject(DevOpsDeepApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  private readonly router = inject(Router);

  readonly formatNum = formatNumberDe;
  readonly formatTime = formatTimeDe;
  readonly clampPercent = clampPercent;

  // Navigation
  readonly activeTab = signal<ServicesHubTab>('services');
  readonly lastUpdatedAt = signal<string>('');
  readonly refreshingAll = signal<boolean>(false);

  // Tab 1: Services & Live Logs
  readonly servicesSnapshot = signal<WorkspaceServicesSnapshot | null>(null);
  readonly loadingServices = signal<boolean>(false);
  readonly servicesError = signal<string>('');
  readonly controllingAll = signal<boolean>(false);
  readonly controllingAllAction = signal<'start-all' | 'stop-all' | ''>('');
  readonly busyServiceId = signal<string>('');
  readonly busyServiceAction = signal<ServiceBusyAction>('');
  readonly debuggingServiceId = signal<string>('');

  readonly selectedServiceId = signal<string>('');
  readonly serviceLogs = signal<ServiceLogLine[]>([]);
  readonly loadingLogs = signal<boolean>(false);
  readonly logSearchQuery = signal<string>('');
  readonly logErrorsOnly = signal<boolean>(false);
  readonly autoRefreshLogs = signal<boolean>(true);
  readonly logClearedMarker = signal<LogClearedMarker | null>(null);
  readonly logResetNonce = signal<number>(0);

  readonly customFormDraft = signal<CustomServiceFormDraft>(createInitialCustomServiceDraft());
  readonly creatingService = signal<boolean>(false);

  // Tab 2: Docker & Compose
  readonly dockerOverview = signal<DockerOverview | null>(null);
  readonly loadingDocker = signal<boolean>(false);
  readonly dockerError = signal<string>('');
  readonly busyStackPath = signal<string>('');
  readonly busyStackAction = signal<DockerComposeAction | ''>('');
  readonly busyContainerId = signal<string>('');
  readonly busyContainerAction = signal<DockerContainerBusyAction>('');
  readonly dockerRemoveForce = signal<boolean>(false);
  readonly lastDockerAction = signal<DockerActionResult | null>(null);
  readonly selectedContainer = signal<DockerContainerInfo | null>(null);
  readonly dockerDetailTab = signal<DockerDetailTab>('logs');
  readonly containerLogs = signal<string>('');
  readonly loadingContainerLogs = signal<boolean>(false);
  readonly dockerLogTail = signal<number>(120);
  readonly containerInspect = signal<DockerContainerInspect | null>(null);
  readonly loadingContainerInspect = signal<boolean>(false);
  readonly containerInspectError = signal<string>('');
  readonly containerStats = signal<DockerContainerStats | null>(null);
  readonly loadingContainerStats = signal<boolean>(false);
  readonly containerStatsError = signal<string>('');
  readonly dockerExecCommand = signal<string>('ls -la');
  readonly runningContainerExec = signal<boolean>(false);
  readonly dockerExecError = signal<string>('');
  readonly dockerExecResult = signal<DockerActionResult | null>(null);

  // Tab 3: .env & Secret Hygiene
  readonly envReport = signal<EnvVaultReport | null>(null);
  readonly loadingEnv = signal<boolean>(false);
  readonly envError = signal<string>('');
  readonly syncingEnv = signal<boolean>(false);
  readonly syncingEnvExample = signal<boolean>(false);
  readonly lastEnvSync = signal<EnvVaultSyncResult | null>(null);
  readonly envSearchQuery = signal<string>('');
  readonly envStatusFilter = signal<EnvStatusFilter>('all');
  readonly selectedEnvLayerId = signal<string>('');
  readonly envFilterBySelectedLayer = signal<boolean>(false);
  readonly deletingEnvVarKey = signal<string>('');
  readonly envEditorDraft = signal<EnvVarEditorDraft>(createClosedEnvEditorDraft());
  readonly savingEnvVar = signal<boolean>(false);

  private workspaceEpoch = 0;
  private logPollTimer: ReturnType<typeof setInterval> | null = null;
  private pollInFlight = false;
  private servicesLoadInFlight = false;
  private logsLoadInFlight = false;
  private lastWorkspaceId: string | null = null;

  private readonly onVisibilityChange = (): void => {
    if (typeof document !== 'undefined' && !document.hidden) {
      if (this.autoRefreshLogs() && this.activeTab() === 'services' && this.selectedServiceId()) {
        void this.runPollTick();
      }
    }
  };

  // Computed KPIs & Collections
  readonly workspaceLayers = computed(() => this.state.selectedWorkspace()?.layers ?? []);
  readonly serviceList = computed<ServiceRuntime[]>(() => this.servicesSnapshot()?.services ?? []);
  readonly runningServicesCount = computed<number>(() => this.servicesSnapshot()?.runningCount ?? 0);
  readonly healthyServicesCount = computed<number>(() => this.servicesSnapshot()?.healthyCount ?? 0);
  readonly totalServiceErrors = computed<number>(() => this.servicesSnapshot()?.errorCount ?? 0);
  readonly portConflictCount = computed<number>(
    () => this.serviceList().filter((s) => s.portConflict).length,
  );
  readonly secretFindingsCount = computed<number>(
    () => (this.envReport()?.secretFindings ?? []).length,
  );

  readonly runningServicesSub = computed<string>(() => {
    const total = this.serviceList().length;
    const errs = this.totalServiceErrors();
    const base = `von ${this.formatNum(total)} erkannten Services`;
    return errs > 0 ? `${base} · ${this.formatNum(errs)} Fehler` : base;
  });

  readonly healthyServicesPercent = computed<number | null>(() => {
    const running = this.runningServicesCount();
    if (running <= 0) return null;
    return this.clampPercent(Math.round((this.healthyServicesCount() / running) * 100));
  });

  readonly healthyServicesSub = computed<string>(() => {
    const running = this.runningServicesCount();
    if (running <= 0) return 'Noch keine laufenden Services';
    return `${this.formatNum(this.healthyServicesCount())} von ${this.formatNum(running)} laufend gesund`;
  });

  readonly dockerKpiValue = computed<string>(() => {
    const dock = this.dockerOverview();
    if (!dock) return '—';
    if (!dock.status.available) return 'N/A';
    return `${this.formatNum(dock.status.runningCount)} / ${this.formatNum(dock.status.totalCount)}`;
  });

  readonly dockerKpiSub = computed<string>(() => {
    const dock = this.dockerOverview();
    if (!dock) return 'Status wird geprüft…';
    if (!dock.status.available) return 'Docker nicht verfügbar';
    const stacks = (dock.stacks ?? []).length;
    return `${this.formatNum(stacks)} Compose-Stack${stacks === 1 ? '' : 's'}${dock.status.composeV2 ? ' · V2' : ''}`;
  });

  readonly envKpiSub = computed<string>(() => {
    const rep = this.envReport();
    if (!rep) return 'Scan ausstehend…';
    const leaks = (rep.secretFindings ?? []).length;
    return `${this.formatNum(rep.missingCount)} fehlend · ${this.formatNum(leaks)} Secret-Leak${leaks === 1 ? '' : 's'}`;
  });

  readonly mainTabOptions = computed<readonly ZSegmentOption[]>(() => {
    const svcCount = this.serviceList().length;
    const dock = this.dockerOverview();
    const dockLabel = dock?.status.available
      ? `Docker & Compose (${dock.status.runningCount}/${dock.status.totalCount})`
      : 'Docker & Compose';
    const envScore = this.envReport()?.healthScore;
    const envLabel = envScore != null ? `.env & Secret Hygiene (${envScore})` : '.env & Secret Hygiene';

    return [
      { value: 'services', label: `Lokale Services & DevStack (${svcCount})` },
      { value: 'docker', label: dockLabel },
      { value: 'env', label: envLabel },
    ];
  });

  constructor() {
    if (typeof document !== 'undefined') {
      document.addEventListener('visibilitychange', this.onVisibilityChange);
    }

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      untracked(() => {
        this.stopLogPolling();
        this.workspaceEpoch++;
        this.servicesSnapshot.set(null);
        this.servicesError.set('');
        this.selectedServiceId.set('');
        this.serviceLogs.set([]);
        this.logClearedMarker.set(null);
        this.logResetNonce.update((n) => n + 1);
        this.logSearchQuery.set('');
        this.logErrorsOnly.set(false);

        this.dockerOverview.set(null);
        this.dockerError.set('');
        this.lastDockerAction.set(null);
        this.resetContainerDetailState();

        this.envReport.set(null);
        this.envError.set('');
        this.lastEnvSync.set(null);
        this.selectedEnvLayerId.set('');
        this.envFilterBySelectedLayer.set(false);
        this.envEditorDraft.set(createClosedEnvEditorDraft());

        if (wsId) {
          void this.refreshAll();
        }
      });
    });
  }

  ngOnDestroy(): void {
    this.stopLogPolling();
    if (typeof document !== 'undefined') {
      document.removeEventListener('visibilitychange', this.onVisibilityChange);
    }
  }

  // --- Global Actions ---

  onTabChange(value: string): void {
    if (!isServicesHubTab(value)) return;
    this.activeTab.set(value);
    if (value === 'services') {
      this.syncLogPolling();
    } else {
      this.stopLogPolling();
    }
  }

  async refreshAll(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.refreshingAll.set(true);
    try {
      await Promise.all([
        this.loadServices(true),
        this.loadDocker(true),
        this.loadEnvReport(true),
      ]);
      this.lastUpdatedAt.set(new Date().toISOString());
    } finally {
      this.refreshingAll.set(false);
    }
  }

  async copyText(text: string, label: string): Promise<void> {
    if (!text) return;
    const copied = await copyToClipboard(text);
    if (copied) {
      this.toast.success(`${label} in die Zwischenablage kopiert.`);
    } else {
      this.toast.error('Konnte nicht in die Zwischenablage kopieren.');
    }
  }

  // --- Tab 1: Local Services & DevStack ---

  async loadServices(silent = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    if (silent && this.servicesLoadInFlight) return;

    const epoch = this.workspaceEpoch;
    this.servicesLoadInFlight = true;
    if (!silent) {
      this.loadingServices.set(true);
    }
    this.servicesError.set('');

    try {
      const snap = await this.api.listServices(ws.id);
      if (epoch !== this.workspaceEpoch) return;

      this.servicesSnapshot.set(snap);
      this.lastUpdatedAt.set(new Date().toISOString());

      const list = snap.services ?? [];
      const currentId = this.selectedServiceId();
      if (currentId && !list.some((s) => s.spec.id === currentId)) {
        this.selectedServiceId.set('');
        this.serviceLogs.set([]);
        this.stopLogPolling();
      } else if (!currentId && list.length > 0) {
        const preferred = list.find((s) => isServiceActive(s)) ?? list[0];
        this.selectedServiceId.set(preferred.spec.id);
        void this.loadServiceLogs(preferred.spec.id, true);
        this.syncLogPolling();
      }
    } catch (err: unknown) {
      if (epoch !== this.workspaceEpoch) return;
      const msg = extractError(err, 'Lokale Services konnten nicht geladen werden.');
      this.servicesError.set(msg);
      if (!silent) {
        this.toast.error(msg);
      }
    } finally {
      this.servicesLoadInFlight = false;
      if (!silent && epoch === this.workspaceEpoch) {
        this.loadingServices.set(false);
      }
    }
  }

  async controlAll(action: 'start-all' | 'stop-all'): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.controllingAll.set(true);
    this.controllingAllAction.set(action);
    try {
      const snap = await this.api.controlAllServices(ws.id, action);
      this.servicesSnapshot.set(snap);
      this.lastUpdatedAt.set(new Date().toISOString());
      this.toast.success(
        action === 'start-all'
          ? `Alle Services gestartet (${snap.runningCount} aktiv).`
          : 'Alle laufenden Services wurden gestoppt.',
      );
      const selId = this.selectedServiceId();
      if (selId) {
        void this.loadServiceLogs(selId, true);
      }
    } catch (err: unknown) {
      this.toast.error(
        extractError(
          err,
          action === 'start-all'
            ? 'Services konnten nicht gestartet werden.'
            : 'Services konnten nicht gestoppt werden.',
        ),
      );
    } finally {
      this.controllingAll.set(false);
      this.controllingAllAction.set('');
    }
  }

  async controlService(svc: ServiceRuntime, action: ServiceControlAction): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.busyServiceId.set(svc.spec.id);
    this.busyServiceAction.set(action);
    try {
      await this.api.controlService(ws.id, svc.spec.id, action);
      const verb =
        action === 'start' ? 'gestartet' : action === 'stop' ? 'gestoppt' : 'neu gestartet';
      this.toast.success(`Service „${svc.spec.name}“ ${verb}.`);
      await this.loadServices(true);
      if (action !== 'stop') {
        this.selectedServiceId.set(svc.spec.id);
        this.syncLogPolling();
      }
      if (this.selectedServiceId() === svc.spec.id) {
        await this.loadServiceLogs(svc.spec.id, true);
      }
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Aktion „${action}“ für „${svc.spec.name}“ fehlgeschlagen.`),
      );
    } finally {
      this.busyServiceId.set('');
      this.busyServiceAction.set('');
    }
  }

  async deleteCustomService(svc: ServiceRuntime): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || svc.spec.autoDiscovered) return;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Service „${svc.spec.name}“ löschen?`,
        body: `Die benutzerdefinierte Service-Definition (${svc.spec.command}) wird dauerhaft aus diesem Workspace entfernt.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.busyServiceId.set(svc.spec.id);
    this.busyServiceAction.set('delete');
    try {
      await this.api.deleteService(ws.id, svc.spec.id);
      this.toast.success(`Benutzerdefinierter Service „${svc.spec.name}“ gelöscht.`);
      if (this.selectedServiceId() === svc.spec.id) {
        this.selectedServiceId.set('');
        this.serviceLogs.set([]);
        this.logClearedMarker.set(null);
        this.stopLogPolling();
      }
      await this.loadServices(true);
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Service „${svc.spec.name}“ konnte nicht gelöscht werden.`));
    } finally {
      this.busyServiceId.set('');
      this.busyServiceAction.set('');
    }
  }

  selectServiceLogs(svc: ServiceRuntime): void {
    this.selectedServiceId.set(svc.spec.id);
    this.logClearedMarker.set(null);
    this.logResetNonce.update((n) => n + 1);
    void this.loadServiceLogs(svc.spec.id, false);
    this.syncLogPolling();
  }

  async loadServiceLogs(serviceId: string, silent = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !serviceId) return;
    if (silent && this.logsLoadInFlight) return;

    const epoch = this.workspaceEpoch;
    this.logsLoadInFlight = true;
    if (!silent) {
      this.loadingLogs.set(true);
      this.logClearedMarker.set(null);
    }
    try {
      const res = await this.api.getServiceLogs(ws.id, serviceId, 250);
      if (epoch !== this.workspaceEpoch || this.selectedServiceId() !== serviceId) return;
      this.serviceLogs.set(res.lines ?? []);
    } catch (err: unknown) {
      if (!silent) {
        this.toast.error(extractError(err, 'Service-Logs konnten nicht geladen werden.'));
      }
    } finally {
      this.logsLoadInFlight = false;
      if (!silent && epoch === this.workspaceEpoch) {
        this.loadingLogs.set(false);
      }
    }
  }

  onAutoRefreshToggle(enabled: boolean): void {
    this.autoRefreshLogs.set(enabled);
    this.syncLogPolling();
  }

  copyServiceLogs(lines: readonly ServiceLogLine[]): void {
    if (lines.length === 0) return;
    void this.copyText(formatLogsForCopy(lines), 'Service-Logs');
  }

  clearServiceLogs(): void {
    const marker = buildClearLogsMarker(this.serviceLogs());
    if (marker) {
      this.logClearedMarker.set(marker);
    }
    this.toast.show('Log-Ansicht geleert.');
  }

  async debugWithAI(svc: ServiceRuntime, focus?: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.debuggingServiceId.set(svc.spec.id);
    try {
      const res = await this.api.debugServiceWithAI(ws.id, svc.spec.id, {
        focus: focus?.trim() || undefined,
      });
      this.toast.success(
        `KI-Debugger für „${svc.spec.name}“ in Mission Control gestartet (${res.job.provider}${res.job.model ? ' · ' + res.job.model : ''}).`,
      );
      void this.state.refreshWorkspaces();
      void this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `KI-Debugger für „${svc.spec.name}“ konnte nicht gestartet werden.`),
      );
    } finally {
      this.debuggingServiceId.set('');
    }
  }

  async submitCustomService(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const draft = this.customFormDraft();
    const name = draft.name.trim();
    const command = draft.command.trim();
    if (!name || !command) {
      this.toast.warning('Bitte mindestens Service-Name und Start-Befehl angeben.');
      return;
    }

    const rawPort = String(draft.port ?? '').trim();
    let port: number | undefined;
    if (rawPort) {
      const parsed = Number.parseInt(rawPort, 10);
      if (!Number.isFinite(parsed) || parsed < 1 || parsed > 65535) {
        this.toast.warning('Bitte einen gültigen Port zwischen 1 und 65535 angeben.');
        return;
      }
      port = parsed;
    }

    const rawMaxRestarts = String(draft.maxRestarts ?? '').trim();
    let maxRestarts: number | undefined;
    if (rawMaxRestarts !== '') {
      const parsedMax = Number.parseInt(rawMaxRestarts, 10);
      if (!Number.isFinite(parsedMax) || parsedMax < 0 || parsedMax > 100) {
        this.toast.warning('Max. Neustarts muss zwischen 0 und 100 liegen.');
        return;
      }
      maxRestarts = parsedMax;
    }

    const dependsOn = parseCsv(draft.dependsOn);
    const payload: DeepCreateServiceRequest = {
      name,
      category: draft.category || 'custom',
      command,
      port,
      healthUrl: draft.healthUrl.trim() || undefined,
      workingDir: draft.workingDir.trim() || undefined,
      restartPolicy: draft.restartPolicy,
      maxRestarts,
      dependsOn: dependsOn.length > 0 ? dependsOn : undefined,
    };

    this.creatingService.set(true);
    try {
      const res = await this.deepApi.createService(ws.id, payload);
      this.toast.success(`Service „${res.service.spec.name}“ erfolgreich angelegt.`);
      this.resetCustomServiceForm();
      await this.loadServices(true);
      this.selectedServiceId.set(res.service.spec.id);
      this.syncLogPolling();
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, 'Benutzerdefinierter Service konnte nicht angelegt werden.'),
      );
    } finally {
      this.creatingService.set(false);
    }
  }

  resetCustomServiceForm(): void {
    this.customFormDraft.set(createInitialCustomServiceDraft());
  }

  private async runPollTick(): Promise<void> {
    if (typeof document !== 'undefined' && document.hidden) return;
    if (this.pollInFlight) return;

    const selId = this.selectedServiceId();
    if (!selId || !this.state.selectedWorkspace() || this.activeTab() !== 'services') {
      this.stopLogPolling();
      return;
    }

    this.pollInFlight = true;
    try {
      await Promise.allSettled([
        this.loadServiceLogs(selId, true),
        this.loadServices(true),
      ]);
    } finally {
      this.pollInFlight = false;
    }
  }

  private syncLogPolling(): void {
    this.stopLogPolling();
    if (!this.autoRefreshLogs() || this.activeTab() !== 'services' || !this.selectedServiceId()) {
      return;
    }
    this.logPollTimer = setInterval(() => {
      void this.runPollTick();
    }, 2500);
  }

  private stopLogPolling(): void {
    if (this.logPollTimer) {
      clearInterval(this.logPollTimer);
      this.logPollTimer = null;
    }
  }

  // --- Tab 2: Docker & Compose ---

  async loadDocker(silent = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const epoch = this.workspaceEpoch;
    if (!silent) {
      this.loadingDocker.set(true);
    }
    this.dockerError.set('');

    try {
      const overview = await this.api.getDockerOverview(ws.id);
      if (epoch !== this.workspaceEpoch) return;
      this.dockerOverview.set(overview);

      const sel = this.selectedContainer();
      if (sel) {
        const updated = (overview.containers ?? []).find((c) => c.id === sel.id) ?? null;
        this.selectedContainer.set(updated);
      }
    } catch (err: unknown) {
      if (epoch !== this.workspaceEpoch) return;
      const msg = extractError(err, 'Docker-Status konnte nicht abgerufen werden.');
      this.dockerError.set(msg);
      if (!silent) {
        this.toast.error(msg);
      }
    } finally {
      if (!silent && epoch === this.workspaceEpoch) {
        this.loadingDocker.set(false);
      }
    }
  }

  async runComposeAction(stack: ComposeStackInfo, action: DockerComposeAction): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.busyStackPath.set(stack.filePath);
    this.busyStackAction.set(action);
    try {
      const res = await this.deepApi.composeAction(ws.id, {
        filePath: stack.filePath,
        action,
      });
      this.lastDockerAction.set(res);
      if (res.ok) {
        const label = action === 'down_volumes' ? 'DOWN (-v)' : action.toUpperCase();
        this.toast.success(`Compose-Stack „${stack.name}“: ${label} erfolgreich.`);
      } else {
        this.toast.warning(res.message || `Compose-Aktion „${action}“ meldete Fehler.`);
      }
      await this.loadDocker(true);
    } catch (err: unknown) {
      const result = extractDockerActionResult(err);
      if (result) {
        this.lastDockerAction.set(result);
      }
      this.toast.error(extractError(err, `Compose-Aktion „${action}“ fehlgeschlagen.`));
    } finally {
      this.busyStackPath.set('');
      this.busyStackAction.set('');
    }
  }

  async controlContainer(
    container: DockerContainerInfo,
    action: DockerContainerAction,
  ): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.busyContainerId.set(container.id);
    this.busyContainerAction.set(action);
    try {
      const res = await this.api.controlDockerContainer(ws.id, container.id, action);
      this.lastDockerAction.set(res);
      if (res.ok) {
        const verb =
          action === 'start' ? 'gestartet' : action === 'stop' ? 'gestoppt' : 'neu gestartet';
        this.toast.success(`Container „${container.name}“ ${verb}.`);
      } else {
        this.toast.warning(res.message || `Container-Aktion „${action}“ fehlgeschlagen.`);
      }
      await this.loadDocker(true);
      if (this.selectedContainer()?.id === container.id) {
        await this.loadContainerLogs(container);
      }
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Container „${container.name}“: ${action} fehlgeschlagen.`),
      );
    } finally {
      this.busyContainerId.set('');
      this.busyContainerAction.set('');
    }
  }

  async removeDockerContainer(container: DockerContainerInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const force = this.dockerRemoveForce();
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Docker-Container „${container.name}“ entfernen?`,
        body: `Der Container (${container.image}) wird per docker rm${force ? ' -f (erzwungen)' : ''} dauerhaft gelöscht.`,
        confirmLabel: 'Entfernen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.busyContainerId.set(container.id);
    this.busyContainerAction.set('rm');
    try {
      const res = await this.deepApi.removeContainer(ws.id, container.id, force);
      this.lastDockerAction.set(res);
      if (this.selectedContainer()?.id === container.id) {
        this.resetContainerDetailState();
      }
      this.toast.success(`Container „${container.name}“ entfernt${force ? ' (Force)' : ''}.`);
      await this.loadDocker(true);
    } catch (err: unknown) {
      const result = extractDockerActionResult(err);
      if (result) {
        this.lastDockerAction.set(result);
      }
      this.toast.error(
        extractError(
          err,
          `Container „${container.name}“ konnte nicht entfernt werden (evtl. Force (-f) aktivieren).`,
        ),
      );
    } finally {
      this.busyContainerId.set('');
      this.busyContainerAction.set('');
    }
  }

  openContainerDetail(container: DockerContainerInfo, tab: DockerDetailTab): void {
    const switchingContainer = this.selectedContainer()?.id !== container.id;
    this.selectedContainer.set(container);
    this.dockerDetailTab.set(tab);
    if (switchingContainer) {
      this.clearContainerInspectorPayloads();
    }
    if (tab === 'logs') {
      void this.loadContainerLogs(container);
    } else if (tab === 'inspect') {
      void this.loadContainerInspect(container);
    } else if (tab === 'stats') {
      void this.loadContainerStats(container);
    }
  }

  onDockerDetailTabChange(value: string): void {
    if (!isDockerDetailTab(value)) return;
    this.dockerDetailTab.set(value);
    const active = this.selectedContainer();
    if (!active) return;
    if (value === 'logs' && !this.containerLogs()) {
      void this.loadContainerLogs(active);
    } else if (value === 'inspect' && !this.containerInspect()) {
      void this.loadContainerInspect(active);
    } else if (value === 'stats' && !this.containerStats()) {
      void this.loadContainerStats(active);
    }
  }

  resetContainerDetailState(): void {
    this.selectedContainer.set(null);
    this.clearContainerInspectorPayloads();
  }

  onDockerTailChange(tail: number): void {
    this.dockerLogTail.set(Number(tail) || 120);
    const active = this.selectedContainer();
    if (active) {
      void this.loadContainerLogs(active);
    }
  }

  async loadContainerLogs(container: DockerContainerInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const epoch = this.workspaceEpoch;
    this.loadingContainerLogs.set(true);
    try {
      const res = await this.api.getDockerContainerLogs(ws.id, container.id, this.dockerLogTail());
      if (epoch === this.workspaceEpoch && this.selectedContainer()?.id === container.id) {
        this.containerLogs.set(res.logs ?? '');
      }
    } catch (err: unknown) {
      if (epoch === this.workspaceEpoch) {
        this.toast.error(
          extractError(err, `Logs für Container „${container.name}“ konnten nicht geladen werden.`),
        );
      }
    } finally {
      if (epoch === this.workspaceEpoch) {
        this.loadingContainerLogs.set(false);
      }
    }
  }

  async loadContainerInspect(container: DockerContainerInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const epoch = this.workspaceEpoch;
    this.loadingContainerInspect.set(true);
    this.containerInspectError.set('');
    try {
      const info = await this.deepApi.inspectContainer(ws.id, container.id);
      if (epoch === this.workspaceEpoch && this.selectedContainer()?.id === container.id) {
        this.containerInspect.set(info);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Container „${container.name}“ konnte nicht inspiziert werden.`);
      if (epoch === this.workspaceEpoch && this.selectedContainer()?.id === container.id) {
        this.containerInspectError.set(msg);
      }
      if (epoch === this.workspaceEpoch) {
        this.toast.error(msg);
      }
    } finally {
      if (epoch === this.workspaceEpoch) {
        this.loadingContainerInspect.set(false);
      }
    }
  }

  async loadContainerStats(container: DockerContainerInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const epoch = this.workspaceEpoch;
    this.loadingContainerStats.set(true);
    this.containerStatsError.set('');
    try {
      const stats = await this.deepApi.containerStats(ws.id, container.id);
      if (epoch === this.workspaceEpoch && this.selectedContainer()?.id === container.id) {
        this.containerStats.set(stats);
      }
    } catch (err: unknown) {
      const msg = extractError(
        err,
        `Stats für Container „${container.name}“ konnten nicht geladen werden.`,
      );
      if (epoch === this.workspaceEpoch && this.selectedContainer()?.id === container.id) {
        this.containerStatsError.set(msg);
      }
      if (epoch === this.workspaceEpoch) {
        this.toast.error(msg);
      }
    } finally {
      if (epoch === this.workspaceEpoch) {
        this.loadingContainerStats.set(false);
      }
    }
  }

  async runContainerExec(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const container = this.selectedContainer();
    if (!ws || !container || this.runningContainerExec()) return;

    const argv = tokenizeCommand(this.dockerExecCommand());
    if (argv.length === 0) {
      this.toast.warning('Bitte gib einen Befehl für docker exec ein.');
      return;
    }

    const epoch = this.workspaceEpoch;
    this.runningContainerExec.set(true);
    this.dockerExecError.set('');
    try {
      const res = await this.deepApi.execContainer(ws.id, container.id, argv);
      if (epoch === this.workspaceEpoch && this.selectedContainer()?.id === container.id) {
        this.dockerExecResult.set(res);
      }
      if (res.ok) {
        this.toast.success(`Befehl in „${container.name}“ ausgeführt.`);
      } else {
        this.toast.warning(res.message || 'Container-Exec meldete einen Fehler.');
      }
    } catch (err: unknown) {
      const result = extractDockerActionResult(err);
      if (result && epoch === this.workspaceEpoch && this.selectedContainer()?.id === container.id) {
        this.dockerExecResult.set(result);
      }
      const msg = extractError(err, 'Container-Exec fehlgeschlagen.');
      if (epoch === this.workspaceEpoch) {
        this.dockerExecError.set(msg);
        this.toast.error(msg);
      }
    } finally {
      if (epoch === this.workspaceEpoch) {
        this.runningContainerExec.set(false);
      }
    }
  }

  private clearContainerInspectorPayloads(): void {
    this.containerLogs.set('');
    this.containerInspect.set(null);
    this.containerInspectError.set('');
    this.containerStats.set(null);
    this.containerStatsError.set('');
    this.dockerExecResult.set(null);
    this.dockerExecError.set('');
  }

  // --- Tab 3: .env & Secret Hygiene ---

  async loadEnvReport(silent = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const epoch = this.workspaceEpoch;
    if (!silent) {
      this.loadingEnv.set(true);
    }
    this.envError.set('');

    try {
      const report = await this.api.scanEnvVault(ws.id);
      if (epoch !== this.workspaceEpoch) return;
      this.envReport.set(report);
    } catch (err: unknown) {
      if (epoch !== this.workspaceEpoch) return;
      const msg = extractError(err, '.env-Hygiene-Bericht konnte nicht erstellt werden.');
      this.envError.set(msg);
      if (!silent) {
        this.toast.error(msg);
      }
    } finally {
      if (!silent && epoch === this.workspaceEpoch) {
        this.loadingEnv.set(false);
      }
    }
  }

  async syncMissingEnvKeys(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const layerId = this.selectedEnvLayerId().trim() || undefined;
    this.syncingEnv.set(true);
    try {
      const res = await this.deepApi.syncEnvLayer(ws.id, layerId, { ensureGitIgnore: true });
      this.lastEnvSync.set(res);
      this.toast.success(
        res.message ||
          `${(res.addedKeys ?? []).length} fehlende Keys in ${res.targetFile} ergänzt.`,
      );
      await this.loadEnvReport(true);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Fehlende Keys konnten nicht in .env ergänzt werden.'));
    } finally {
      this.syncingEnv.set(false);
    }
  }

  async syncEnvToExample(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const layerId = this.selectedEnvLayerId().trim() || undefined;
    this.syncingEnvExample.set(true);
    try {
      const res = await this.deepApi.syncToExample(ws.id, layerId);
      if (res.report) {
        this.envReport.set(res.report);
      } else {
        await this.loadEnvReport(true);
      }
      if (res.result) {
        this.lastEnvSync.set(res.result);
      }
      this.toast.success(
        res.message ||
          `.env.example aktualisiert (${(res.addedKeys ?? []).length} neue Keys ohne Werte).`,
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, '.env.example konnte nicht aktualisiert werden.'));
    } finally {
      this.syncingEnvExample.set(false);
    }
  }

  openEnvVarEditor(entry: EnvVarEntry): void {
    this.envEditorDraft.set({
      open: true,
      isCustomKey: false,
      key: entry.key,
      value: '',
      targetFile: pickEnvFileForEntry(entry),
      layerId: resolveLayerIdForEntry(entry, this.workspaceLayers(), this.selectedEnvLayerId()),
      forceSecret: entry.isSecret,
    });
  }

  openNewEnvVarEditor(): void {
    this.envEditorDraft.set({
      open: true,
      isCustomKey: true,
      key: '',
      value: '',
      targetFile: '',
      layerId: this.selectedEnvLayerId(),
      forceSecret: false,
    });
  }

  cancelEnvVarEditor(): void {
    this.envEditorDraft.set(createClosedEnvEditorDraft());
  }

  async saveEnvVar(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const draft = this.envEditorDraft();
    const key = draft.key.trim();
    const value = draft.value;
    const targetFile = draft.targetFile.trim() || undefined;
    const layerId = draft.layerId.trim() || undefined;

    if (!key) {
      this.toast.warning('Bitte einen gültigen Variablen-Key angeben.');
      return;
    }

    this.savingEnvVar.set(true);
    try {
      const res = await this.deepApi.setEnvLayer(ws.id, {
        layerId,
        key,
        value,
        targetFile,
      });
      this.envEditorDraft.set(createClosedEnvEditorDraft());
      this.toast.success(
        `Variable „${res.key}“ lokal in ${res.targetFile}${res.layerId ? ' (' + res.layerId + ')' : ''} gespeichert (Wert maskiert).`,
      );
      await this.loadEnvReport(true);
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Variable „${key}“ konnte nicht gespeichert werden.`));
    } finally {
      this.savingEnvVar.set(false);
    }
  }

  async deleteEnvVariable(v: EnvVarEntry): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const rowKey = envVarRowKey(v);
    const fileName = pickEnvFileForEntry(v) || '.env';
    const layerId =
      resolveLayerIdForEntry(v, this.workspaceLayers(), this.selectedEnvLayerId()) || undefined;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Umgebungsvariable „${v.key}“ löschen?`,
        body: `Der Eintrag ${v.key} wird dauerhaft aus ${fileName}${layerId ? ' (' + layerId + ')' : ''} entfernt.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.deletingEnvVarKey.set(rowKey);
    try {
      const res = await this.deepApi.deleteEnvVar(ws.id, {
        layerId,
        fileName,
        key: v.key,
      });
      if (res.report) {
        this.envReport.set(res.report);
      } else {
        await this.loadEnvReport(true);
      }
      this.toast.success(
        `Variable „${res.key}“ aus ${res.fileName}${res.layerId ? ' (' + res.layerId + ')' : ''} gelöscht.`,
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Variable „${v.key}“ konnte nicht gelöscht werden.`));
    } finally {
      this.deletingEnvVarKey.set('');
    }
  }
}
