import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZPageHeader,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import {
  APIEnvironment,
  DeepAPIExecuteRequest,
  DeepAPIStudioState,
  DeepSavedAPIRequest,
  DevOpsDeepApiService,
} from '../../core/devops-deep-api.service';
import {
  APIAssertionSpec,
  APIExecuteResponse,
  APIHistoryEntry,
  DiscoveredRoute,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { copyToClipboard } from '../../core/utils/clipboard.util';
import { extractError } from '../../core/utils/error.util';
import { ApiStudioEnvironmentsPanelComponent } from './api-studio-environments-panel.component';
import { ApiStudioExplorerPanelComponent } from './api-studio-explorer-panel.component';
import { ApiStudioRequestBuilderComponent } from './api-studio-request-builder.component';
import { ApiStudioResponsePanelComponent } from './api-studio-response-panel.component';
import {
  ActiveRouteSource,
  ApiStudioAuthFieldChange,
  ApiStudioAuthState,
  AssertionPreset,
  AssertionRow,
  AssertionRowUpdate,
  DEFAULT_TIMEOUT_MS,
  EnvVarRow,
  EnvVarRowUpdate,
  EnvVarSecretUpdate,
  ExplorerTab,
  HISTORY_SNAPSHOT_LIMIT,
  HeaderPreset,
  HeaderRow,
  HeaderRowUpdate,
  HistoryRequestSnapshot,
  HttpMethod,
  LaunchedDebugJob,
  RequestConfigTab,
  applyEnvVarRowUpdate,
  authStateFromConfig,
  buildAiDebugFocusParts,
  buildAuthConfig,
  buildEnvironmentVarDisplays,
  buildExplorerTabOptions,
  buildRequestTabOptions,
  canPrettyPrintBody,
  clampTimeoutMs,
  collectAssertionSpecs,
  collectEnvVariables,
  collectHeadersMap,
  defaultAuthState,
  deriveDefaultRequestName,
  filterRoutes,
  filterSavedRequests,
  formatApiStudioNum,
  formatResponseBody,
  getAssertionMeta,
  isSecretEnvEntry,
  joinBaseAndPath,
  methodSupportsBody,
  normalizeMethod,
  sortResponseHeaders,
  toValidAuthType,
  toValidHttpMethod,
} from './api-studio-ui.util';

@Component({
  selector: 'app-api-studio',
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZMetrics,
    ZMetric,
    ZBadge,
    ZButton,
    ZAlert,
    ZEmptyState,
    ZEmptyAction,
    ZField,
    ZInput,
    ZIcon,
    ApiStudioEnvironmentsPanelComponent,
    ApiStudioExplorerPanelComponent,
    ApiStudioRequestBuilderComponent,
    ApiStudioResponsePanelComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './api-studio.component.html',
  styleUrl: './api-studio.component.css',
})
export class ApiStudioComponent {
  private readonly api = inject(ApiService);
  private readonly deepApi = inject(DevOpsDeepApiService);
  private readonly toast = inject(ZToast);
  readonly state = inject(WorkstationStateService);

  // Workspace studio state
  readonly loadingState = signal(false);
  readonly stateError = signal('');
  readonly studioState = signal<DeepAPIStudioState | null>(null);
  readonly baseUrl = signal('');

  // Environments ({{var}}) state
  readonly environments = signal<APIEnvironment[]>([]);
  readonly activeEnvironmentId = signal('');
  readonly envEditorOpen = signal(false);
  readonly envEditorId = signal('');
  readonly envEditorName = signal('');
  readonly envEditorRows = signal<EnvVarRow[]>([]);
  readonly savingEnv = signal(false);
  readonly deletingEnvId = signal('');

  // Explorer sidebar state
  readonly explorerTab = signal<ExplorerTab>('routes');
  readonly routeSearch = signal('');
  readonly routeMethodFilter = signal('ALL');
  readonly savedSearch = signal('');
  readonly deletingSavedId = signal('');

  // Request builder state
  readonly activeSavedId = signal('');
  readonly activeRouteSource = signal<ActiveRouteSource | null>(null);
  readonly method = signal<HttpMethod>('GET');
  readonly requestUrl = signal('');
  readonly requestName = signal('');
  readonly requestGroup = signal('');
  readonly timeoutMs = signal(DEFAULT_TIMEOUT_MS);
  readonly auth = signal<ApiStudioAuthState>(defaultAuthState());
  readonly followRedirects = signal(true);
  readonly requestTab = signal<RequestConfigTab>('headers');
  readonly headerRows = signal<HeaderRow[]>([
    { id: 1, key: 'Accept', value: 'application/json' },
  ]);
  readonly requestBody = signal('');
  readonly assertionRows = signal<AssertionRow[]>([
    { id: 1, type: 'status_2xx', target: '', expected: '' },
  ]);

  // Execution & response state
  readonly sending = signal(false);
  readonly savingRequest = signal(false);
  readonly exportingCurl = signal(false);
  readonly lastResponse = signal<APIExecuteResponse | null>(null);
  readonly prettyPrintResponse = signal(true);

  // AI Debug state
  readonly aiDebugFocus = signal('');
  readonly debuggingWithAI = signal(false);
  readonly launchedDebugJob = signal<LaunchedDebugJob | null>(null);

  readonly formatNum = formatApiStudioNum;

  private workspaceEpoch = 0;
  private nextHeaderId = 2;
  private nextAssertionId = 2;
  private nextEnvVarId = 1;
  private readonly secretKeysByEnv = new Map<string, Set<string>>();
  private readonly historySnapshots = new Map<string, Map<string, HistoryRequestSnapshot>>();
  private readonly historySnapshotVersion = signal(0);
  private lastWorkspaceId: string | null = null;

  // Derived data
  readonly routes = computed<DiscoveredRoute[]>(() => this.studioState()?.routes ?? []);
  readonly savedRequests = computed<DeepSavedAPIRequest[]>(() => this.studioState()?.saved ?? []);
  readonly historyEntries = computed<APIHistoryEntry[]>(() => this.studioState()?.history ?? []);

  readonly historySnapshotIds = computed<ReadonlySet<string>>(() => {
    this.historySnapshotVersion();
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId) return new Set<string>();
    const map = this.historySnapshots.get(wsId);
    return map ? new Set<string>(map.keys()) : new Set<string>();
  });

  readonly activeEnvironment = computed<APIEnvironment | null>(() => {
    const id = this.activeEnvironmentId();
    if (!id) return null;
    return this.environments().find((e) => e.id === id) ?? null;
  });

  readonly activeEnvironmentVars = computed(() => {
    const env = this.activeEnvironment();
    if (!env) return [];
    return buildEnvironmentVarDisplays(env, this.secretKeysByEnv.get(env.id));
  });

  readonly detectedFrameworks = computed<string[]>(() => {
    const unique = new Set<string>();
    for (const r of this.routes()) {
      if (r.framework) unique.add(r.framework);
    }
    return Array.from(unique);
  });

  readonly explorerTabOptions = computed(() =>
    buildExplorerTabOptions(
      this.routes().length,
      this.savedRequests().length,
      this.historyEntries().length,
    ),
  );

  readonly activeHeadersCount = computed(
    () => this.headerRows().filter((h) => h.key.trim().length > 0).length,
  );

  readonly requestTabOptions = computed(() =>
    buildRequestTabOptions(
      this.activeHeadersCount(),
      this.requestBody().trim().length > 0,
      this.assertionRows().length,
    ),
  );

  readonly filteredRoutes = computed<DiscoveredRoute[]>(() =>
    filterRoutes(this.routes(), this.routeSearch(), this.routeMethodFilter()),
  );

  readonly filteredSavedRequests = computed<DeepSavedAPIRequest[]>(() =>
    filterSavedRequests(this.savedRequests(), this.savedSearch()),
  );

  readonly methodSupportsBody = computed(() => methodSupportsBody(this.method()));

  readonly canSendRequest = computed(
    () => !this.sending() && this.requestUrl().trim().length > 0,
  );

  readonly baseUrlHintText = computed(() => {
    const hint = this.studioState()?.baseUrlHint;
    if (hint) {
      return `Erkannter Vorschlag: ${hint}`;
    }
    return 'Wird beim Klick auf eine entdeckte Route vor den Pfad gesetzt.';
  });

  readonly routesKpiSub = computed(() => {
    const fws = this.detectedFrameworks();
    if (fws.length > 0) {
      return fws.slice(0, 2).join(' · ') + (fws.length > 2 ? ` (+${fws.length - 2})` : '');
    }
    return 'Statisch aus Code & OpenAPI';
  });

  readonly historyKpiSub = computed(() => {
    const entries = this.historyEntries();
    if (entries.length === 0) return 'Noch keine Ausführungen';
    const okCount = entries.filter((e) => !e.error && e.allPassed).length;
    return `${okCount} von ${entries.length} erfolgreich`;
  });

  readonly lastLatencyValue = computed(() => {
    const res = this.lastResponse();
    if (res) return this.formatNum(res.latencyMs);
    const latest = this.historyEntries()[0];
    if (latest) return this.formatNum(latest.latencyMs);
    return '—';
  });

  readonly lastLatencyUnit = computed(() =>
    this.lastResponse() || this.historyEntries().length > 0 ? 'ms' : '',
  );

  readonly lastStatusSub = computed(() => {
    const res = this.lastResponse();
    if (res) {
      if (res.error) return 'Netzwerk- oder Timeout-Fehler';
      return `HTTP ${res.statusCode} ${res.statusText || ''}`.trim();
    }
    const latest = this.historyEntries()[0];
    if (latest) {
      return latest.statusCode > 0
        ? `Letzter Lauf: HTTP ${latest.statusCode}`
        : 'Letzter Lauf: Fehler';
    }
    return 'Noch kein Request gesendet';
  });

  readonly passedAssertionsCount = computed(() => {
    const res = this.lastResponse();
    if (!res) return 0;
    return (res.assertions ?? []).filter((a) => a.passed).length;
  });

  readonly shouldHighlightDebugCta = computed(() => {
    const res = this.lastResponse();
    if (!res) return false;
    return Boolean(res.error) || res.statusCode === 0 || res.statusCode >= 400 || !res.allPassed;
  });

  readonly aiDebugContextHint = computed(() => {
    const src = this.activeRouteSource();
    if (src) {
      return `Übergibt Methode, URL, Status, Response-Body sowie Quellcode-Position ${src.file}:${src.line} an Mission Control.`;
    }
    return 'Übergibt Methode, URL, Status-Code und Response-Body an einen autonomen Debug-Agenten in Mission Control.';
  });

  readonly responseHeadersList = computed(() =>
    sortResponseHeaders(this.lastResponse()?.headers),
  );

  readonly canPrettyPrintResponse = computed(() => canPrettyPrintBody(this.lastResponse()));

  readonly formattedResponseBody = computed(() =>
    formatResponseBody(this.lastResponse(), this.prettyPrintResponse()),
  );

  constructor() {
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      untracked(() => {
        this.workspaceEpoch += 1;
        this.resetForWorkspaceChange();
        if (wsId) {
          void this.loadStudioState();
        }
      });
    });
  }

  private resetForWorkspaceChange(): void {
    this.studioState.set(null);
    this.stateError.set('');
    this.baseUrl.set('');
    this.environments.set([]);
    this.activeEnvironmentId.set('');
    this.closeEnvEditor();
    this.routeSearch.set('');
    this.routeMethodFilter.set('ALL');
    this.savedSearch.set('');
    this.activeSavedId.set('');
    this.activeRouteSource.set(null);
    this.method.set('GET');
    this.requestUrl.set('');
    this.requestName.set('');
    this.requestGroup.set('');
    this.auth.set(defaultAuthState());
    this.followRedirects.set(true);
    this.requestBody.set('');
    this.headerRows.set([{ id: this.nextHeaderId++, key: 'Accept', value: 'application/json' }]);
    this.assertionRows.set([{ id: this.nextAssertionId++, type: 'status_2xx', target: '', expected: '' }]);
    this.lastResponse.set(null);
    this.aiDebugFocus.set('');
    this.launchedDebugJob.set(null);
  }

  async loadStudioState(silent = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const epoch = this.workspaceEpoch;
    if (!silent) {
      this.loadingState.set(true);
    }
    this.stateError.set('');

    try {
      const data = await this.deepApi.getAPIStudioState(ws.id);
      if (epoch !== this.workspaceEpoch) return;
      this.studioState.set(data);

      let envs = data.environments;
      if (!Array.isArray(envs)) {
        try {
          const envRes = await this.deepApi.listEnvironments(ws.id);
          if (epoch !== this.workspaceEpoch) return;
          envs = envRes.environments ?? [];
        } catch {
          envs = [];
        }
      }
      this.environments.set(envs);
      const currentEnvId = this.activeEnvironmentId();
      if (currentEnvId && !envs.some((e) => e.id === currentEnvId)) {
        this.activeEnvironmentId.set('');
      }

      const hint = (data.baseUrlHint ?? '').trim();
      if (!this.baseUrl().trim() && hint) {
        this.baseUrl.set(hint);
      }
      if (!this.requestUrl().trim() && hint) {
        const firstRoute = (data.routes ?? [])[0];
        if (firstRoute) {
          this.requestUrl.set(joinBaseAndPath(hint, firstRoute.path));
        } else {
          this.requestUrl.set(hint);
        }
      }
    } catch (err: unknown) {
      if (epoch !== this.workspaceEpoch) return;
      const msg = extractError(err, 'API-Studio-Status konnte nicht geladen werden.');
      this.stateError.set(msg);
      if (!silent) {
        this.toast.error(msg);
      }
    } finally {
      if (!silent && epoch === this.workspaceEpoch) {
        this.loadingState.set(false);
      }
    }
  }

  // --- Environments ({{var}}) Management ---

  onActiveEnvironmentChange(envId: string): void {
    this.activeEnvironmentId.set((envId ?? '').trim());
  }

  openNewEnvEditor(): void {
    this.envEditorId.set('');
    this.envEditorName.set('');
    this.envEditorRows.set([
      { id: this.nextEnvVarId++, key: 'baseUrl', value: this.baseUrl().trim() || '', isSecret: false },
      { id: this.nextEnvVarId++, key: 'token', value: '', isSecret: true },
    ]);
    this.envEditorOpen.set(true);
  }

  openEditEnvEditor(env: APIEnvironment): void {
    this.envEditorId.set(env.id);
    this.envEditorName.set(env.name);
    const entries = Object.entries(env.variables ?? {}).sort(([a], [b]) => a.localeCompare(b));
    if (entries.length > 0) {
      this.envEditorRows.set(
        entries.map(([key, value]) => ({
          id: this.nextEnvVarId++,
          key,
          value,
          isSecret: isSecretEnvEntry(this.secretKeysByEnv.get(env.id), key, value),
        })),
      );
    } else {
      this.envEditorRows.set([{ id: this.nextEnvVarId++, key: '', value: '', isSecret: false }]);
    }
    this.envEditorOpen.set(true);
  }

  closeEnvEditor(): void {
    this.envEditorOpen.set(false);
    this.envEditorId.set('');
    this.envEditorName.set('');
    this.envEditorRows.set([]);
  }

  addEnvVarRow(): void {
    this.envEditorRows.update((rows) => [
      ...rows,
      { id: this.nextEnvVarId++, key: '', value: '', isSecret: false },
    ]);
  }

  updateEnvVarRow(event: EnvVarRowUpdate): void {
    this.envEditorRows.update((rows) =>
      applyEnvVarRowUpdate(rows, event.id, event.field, event.value),
    );
  }

  updateEnvVarSecret(event: EnvVarSecretUpdate): void {
    this.envEditorRows.update((rows) =>
      rows.map((r) => (r.id === event.id ? { ...r, isSecret: Boolean(event.checked) } : r)),
    );
  }

  removeEnvVarRow(id: number): void {
    this.envEditorRows.update((rows) => rows.filter((r) => r.id !== id));
  }

  async saveEnvEditor(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const name = this.envEditorName().trim();
    if (!ws || !name || this.savingEnv()) return;

    const { variables, secretKeys } = collectEnvVariables(this.envEditorRows());

    const epoch = this.workspaceEpoch;
    this.savingEnv.set(true);
    try {
      const res = await this.deepApi.saveEnvironment(ws.id, {
        id: this.envEditorId() || undefined,
        name,
        variables,
      });
      if (epoch !== this.workspaceEpoch) return;

      const saved = res.environment;
      this.secretKeysByEnv.set(saved.id, secretKeys);

      const listRes = await this.deepApi.listEnvironments(ws.id);
      if (epoch !== this.workspaceEpoch) return;
      this.environments.set(listRes.environments ?? []);
      this.activeEnvironmentId.set(saved.id);
      this.closeEnvEditor();
      this.toast.success(`Umgebung „${saved.name}“ gespeichert.`);
    } catch (err: unknown) {
      if (epoch !== this.workspaceEpoch) return;
      this.toast.error(extractError(err, 'Umgebung konnte nicht gespeichert werden.'));
    } finally {
      if (epoch === this.workspaceEpoch) {
        this.savingEnv.set(false);
      }
    }
  }

  async deleteActiveEnvironment(env: APIEnvironment): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.deletingEnvId()) return;

    const epoch = this.workspaceEpoch;
    this.deletingEnvId.set(env.id);
    try {
      await this.deepApi.deleteEnvironment(ws.id, env.id);
      if (epoch !== this.workspaceEpoch) return;
      this.secretKeysByEnv.delete(env.id);
      if (this.activeEnvironmentId() === env.id) {
        this.activeEnvironmentId.set('');
      }
      if (this.envEditorId() === env.id) {
        this.closeEnvEditor();
      }
      const listRes = await this.deepApi.listEnvironments(ws.id);
      if (epoch !== this.workspaceEpoch) return;
      this.environments.set(listRes.environments ?? []);
      this.toast.success(`Umgebung „${env.name}“ entfernt.`);
    } catch (err: unknown) {
      if (epoch !== this.workspaceEpoch) return;
      this.toast.error(extractError(err, `Umgebung „${env.name}“ konnte nicht gelöscht werden.`));
    } finally {
      if (epoch === this.workspaceEpoch) {
        this.deletingEnvId.set('');
      }
    }
  }

  // --- Auth-Helper ---

  onAuthTypeChange(raw: string): void {
    const type = toValidAuthType(raw);
    this.auth.update((current) => ({
      ...current,
      type,
      headerName:
        type === 'api_key' && !current.headerName.trim() ? 'X-API-Key' : current.headerName,
    }));
  }

  onAuthFieldChange(event: ApiStudioAuthFieldChange): void {
    this.auth.update((current) => ({
      ...current,
      [event.field]: event.value,
    }));
  }

  // --- Base URL, Tabs, Selection & Builder ---

  resetBaseUrlToHint(): void {
    const hint = this.studioState()?.baseUrlHint?.trim();
    if (!hint) return;
    this.baseUrl.set(hint);
    const src = this.activeRouteSource();
    if (src) {
      this.requestUrl.set(joinBaseAndPath(hint, src.path));
    }
  }

  onExplorerTabChange(value: string): void {
    if (value === 'routes' || value === 'saved' || value === 'history') {
      this.explorerTab.set(value);
    }
  }

  onRequestTabChange(value: string): void {
    if (value === 'headers' || value === 'body' || value === 'assertions') {
      this.requestTab.set(value);
    }
  }

  onMethodChange(value: string): void {
    this.method.set(toValidHttpMethod(value));
  }

  onTimeoutChange(value: unknown): void {
    const clamped = clampTimeoutMs(value);
    if (clamped !== null) {
      this.timeoutMs.set(clamped);
    }
  }

  selectDiscoveredRoute(route: DiscoveredRoute): void {
    const resolvedMethod = toValidHttpMethod(route.method);
    const effectiveBase = this.baseUrl().trim() || this.studioState()?.baseUrlHint?.trim() || '';
    const fullUrl = joinBaseAndPath(effectiveBase, route.path);

    this.activeSavedId.set('');
    this.activeRouteSource.set({
      id: route.id,
      file: route.file,
      line: route.line,
      framework: route.framework,
      handler: route.handler,
      path: route.path,
    });
    this.method.set(resolvedMethod);
    this.requestUrl.set(fullUrl);
    this.requestName.set(`${resolvedMethod} ${route.path}`);

    if (resolvedMethod === 'POST' || resolvedMethod === 'PUT' || resolvedMethod === 'PATCH') {
      this.ensureHeader('Content-Type', 'application/json');
      if (!this.requestBody().trim()) {
        this.requestBody.set('{\n  \n}');
      }
      this.requestTab.set('body');
    }
  }

  loadSavedRequest(req: DeepSavedAPIRequest): void {
    this.activeSavedId.set(req.id);
    this.activeRouteSource.set(null);
    this.method.set(toValidHttpMethod(req.method));
    this.requestUrl.set(req.url ?? '');
    this.requestName.set(req.name ?? '');
    this.requestGroup.set(req.group ?? '');
    this.requestBody.set(req.body ?? '');
    this.activeEnvironmentId.set(req.environmentId ?? '');
    this.auth.set(authStateFromConfig(req.auth));
    this.followRedirects.set(req.followRedirects !== false);

    const hdrEntries = Object.entries(req.headers ?? {});
    if (hdrEntries.length > 0) {
      this.headerRows.set(
        hdrEntries.map(([key, value]) => ({
          id: this.nextHeaderId++,
          key,
          value,
        })),
      );
    } else {
      this.headerRows.set([]);
    }

    const savedAssertions = req.assertions ?? [];
    this.assertionRows.set(
      savedAssertions.map((a) => ({
        id: this.nextAssertionId++,
        type: a.type || 'status_2xx',
        target: a.target ?? '',
        expected: a.expected ?? '',
      })),
    );

    this.toast.success(`Request „${req.name}“ in den Builder geladen.`);
  }

  loadHistoryEntry(entry: APIHistoryEntry): void {
    this.activeSavedId.set('');
    this.activeRouteSource.set(null);

    const wsId = this.state.selectedWorkspaceIdResolved();
    const snapshot = wsId ? this.historySnapshots.get(wsId)?.get(entry.id) : undefined;
    const extendedEntry = entry as APIHistoryEntry & {
      headers?: Record<string, string>;
      body?: string;
      assertions?: APIAssertionSpec[];
      auth?: DeepSavedAPIRequest['auth'];
      environmentId?: string;
      followRedirects?: boolean;
    };

    if (snapshot) {
      this.method.set(snapshot.method);
      this.requestUrl.set(snapshot.url);
      this.requestName.set(snapshot.name);
      this.requestGroup.set(snapshot.group);
      this.requestBody.set(snapshot.body);
      this.timeoutMs.set(snapshot.timeoutMs);
      this.activeEnvironmentId.set(snapshot.environmentId);
      this.auth.set(authStateFromConfig(snapshot.auth));
      this.followRedirects.set(snapshot.followRedirects);

      this.headerRows.set(
        Object.entries(snapshot.headers ?? {}).map(([key, value]) => ({
          id: this.nextHeaderId++,
          key,
          value,
        })),
      );

      this.assertionRows.set(
        (snapshot.assertions ?? []).map((a) => ({
          id: this.nextAssertionId++,
          type: a.type || 'status_2xx',
          target: a.target ?? '',
          expected: a.expected ?? '',
        })),
      );

      this.toast.success(
        `Verlaufseintrag (${normalizeMethod(entry.method)}) inkl. Headern, Body, Auth & Assertions wiederhergestellt.`,
      );
      return;
    }

    // Fallback for history entries from prior sessions: restore any available fields without wiping current builder config.
    this.method.set(toValidHttpMethod(entry.method));
    this.requestUrl.set(entry.url ?? '');
    if (extendedEntry.headers) {
      this.headerRows.set(
        Object.entries(extendedEntry.headers).map(([key, value]) => ({
          id: this.nextHeaderId++,
          key,
          value,
        })),
      );
    }
    if (extendedEntry.body !== undefined) {
      this.requestBody.set(extendedEntry.body);
    }
    if (extendedEntry.assertions) {
      this.assertionRows.set(
        extendedEntry.assertions.map((a) => ({
          id: this.nextAssertionId++,
          type: a.type || 'status_2xx',
          target: a.target ?? '',
          expected: a.expected ?? '',
        })),
      );
    }
    if (extendedEntry.auth) {
      this.auth.set(authStateFromConfig(extendedEntry.auth));
    }
    if (extendedEntry.environmentId !== undefined) {
      this.activeEnvironmentId.set(extendedEntry.environmentId);
    }
    if (extendedEntry.followRedirects !== undefined) {
      this.followRedirects.set(extendedEntry.followRedirects);
    }

    this.toast.success(
      `Verlaufseintrag (${normalizeMethod(entry.method)}) geladen (aktuelle Header/Auth/Assertions beibehalten).`,
    );
  }

  resetBuilder(): void {
    this.activeSavedId.set('');
    this.activeRouteSource.set(null);
    this.method.set('GET');
    this.requestUrl.set(this.baseUrl().trim() || this.studioState()?.baseUrlHint?.trim() || '');
    this.requestName.set('');
    this.requestGroup.set('');
    this.auth.set(defaultAuthState());
    this.followRedirects.set(true);
    this.requestBody.set('');
    this.headerRows.set([{ id: this.nextHeaderId++, key: 'Accept', value: 'application/json' }]);
    this.assertionRows.set([{ id: this.nextAssertionId++, type: 'status_2xx', target: '', expected: '' }]);
    this.lastResponse.set(null);
    this.aiDebugFocus.set('');
  }

  // --- Headers Editor ---

  addHeaderRow(): void {
    this.headerRows.update((rows) => [...rows, { id: this.nextHeaderId++, key: '', value: '' }]);
  }

  updateHeaderRow(event: HeaderRowUpdate): void {
    this.headerRows.update((rows) =>
      rows.map((r) => (r.id === event.id ? { ...r, [event.field]: event.value } : r)),
    );
  }

  removeHeaderRow(id: number): void {
    this.headerRows.update((rows) => rows.filter((r) => r.id !== id));
  }

  applyHeaderPreset(preset: HeaderPreset): void {
    this.ensureHeader(preset.key, preset.value);
    this.requestTab.set('headers');
  }

  private ensureHeader(key: string, value: string): void {
    const lower = key.toLowerCase();
    const existing = this.headerRows().find((r) => r.key.trim().toLowerCase() === lower);
    if (existing) {
      if (!existing.value.trim()) {
        this.updateHeaderRow({ id: existing.id, field: 'value', value });
      }
      return;
    }
    this.headerRows.update((rows) => [...rows, { id: this.nextHeaderId++, key, value }]);
  }

  // --- JSON Body Helpers ---

  formatJsonBody(): void {
    const raw = this.requestBody().trim();
    if (!raw) return;
    try {
      const parsed: unknown = JSON.parse(raw);
      this.requestBody.set(JSON.stringify(parsed, null, 2));
      this.ensureHeader('Content-Type', 'application/json');
      this.toast.success('JSON erfolgreich formatiert.');
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : 'Ungültiges JSON-Format.';
      this.toast.error(`JSON konnte nicht formatiert werden: ${msg}`);
    }
  }

  minifyJsonBody(): void {
    const raw = this.requestBody().trim();
    if (!raw) return;
    try {
      const parsed: unknown = JSON.parse(raw);
      this.requestBody.set(JSON.stringify(parsed));
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : 'Ungültiges JSON-Format.';
      this.toast.error(`JSON ungültig: ${msg}`);
    }
  }

  // --- Assertions Editor ---

  addAssertionRow(): void {
    this.assertionRows.update((rows) => [
      ...rows,
      { id: this.nextAssertionId++, type: 'status_eq', target: '', expected: '200' },
    ]);
  }

  addAssertionPreset(preset: AssertionPreset): void {
    this.assertionRows.update((rows) => [
      ...rows,
      {
        id: this.nextAssertionId++,
        type: preset.type,
        target: preset.target ?? '',
        expected: preset.expected ?? '',
      },
    ]);
  }

  updateAssertionRow(event: AssertionRowUpdate): void {
    this.assertionRows.update((rows) =>
      rows.map((r) => {
        if (r.id !== event.id) return r;
        if (event.field === 'type') {
          return { ...r, type: getAssertionMeta(event.value).value };
        }
        return { ...r, [event.field]: event.value };
      }),
    );
  }

  removeAssertionRow(id: number): void {
    this.assertionRows.update((rows) => rows.filter((r) => r.id !== id));
  }

  // --- Execute / Export cURL / Save / Delete / AI Debug ---

  private buildExecutePayload(saveToHistory: boolean): DeepAPIExecuteRequest {
    const url = this.requestUrl().trim();
    return {
      name: this.requestName().trim() || undefined,
      method: this.method(),
      url,
      headers: collectHeadersMap(this.headerRows()),
      body: this.methodSupportsBody() ? this.requestBody() : undefined,
      timeoutMs: this.timeoutMs(),
      assertions: collectAssertionSpecs(this.assertionRows()),
      saveToHistory,
      environmentId: this.activeEnvironmentId() || undefined,
      auth: buildAuthConfig(this.auth()),
      followRedirects: this.followRedirects(),
    };
  }

  private captureCurrentSnapshot(): HistoryRequestSnapshot {
    const authConfig = buildAuthConfig(this.auth());
    return {
      method: this.method(),
      url: this.requestUrl().trim(),
      name: this.requestName(),
      group: this.requestGroup(),
      headers: { ...collectHeadersMap(this.headerRows()) },
      body: this.requestBody(),
      assertions: collectAssertionSpecs(this.assertionRows()).map((a) => ({ ...a })),
      auth: authConfig ? { ...authConfig } : { type: 'none' },
      environmentId: this.activeEnvironmentId(),
      followRedirects: this.followRedirects(),
      timeoutMs: this.timeoutMs(),
    };
  }

  private storeHistorySnapshot(
    wsId: string,
    entryId: string,
    snapshot: HistoryRequestSnapshot,
  ): void {
    if (!wsId || !entryId) return;
    let wsMap = this.historySnapshots.get(wsId);
    if (!wsMap) {
      wsMap = new Map<string, HistoryRequestSnapshot>();
      this.historySnapshots.set(wsId, wsMap);
    }
    wsMap.set(entryId, snapshot);
    if (wsMap.size > HISTORY_SNAPSHOT_LIMIT) {
      const oldestKey = wsMap.keys().next().value;
      if (oldestKey) wsMap.delete(oldestKey);
    }
    this.historySnapshotVersion.update((v) => v + 1);
  }

  async sendRequest(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const url = this.requestUrl().trim();
    if (!ws || !url || this.sending()) return;

    const payload = this.buildExecutePayload(true);
    const snapshot = this.captureCurrentSnapshot();

    const epoch = this.workspaceEpoch;
    this.sending.set(true);
    try {
      const res = await this.deepApi.executeAPIRequest(ws.id, payload);
      if (epoch !== this.workspaceEpoch) return;
      if (res.id) {
        this.storeHistorySnapshot(ws.id, res.id, snapshot);
      }
      this.lastResponse.set(res);
      this.prettyPrintResponse.set(res.isJson);

      if (res.error) {
        this.toast.warning(`Request fehlgeschlagen: ${res.error}`);
      } else if ((res.assertions ?? []).length > 0 && !res.allPassed) {
        this.toast.warning(
          `HTTP ${res.statusCode} (${res.latencyMs} ms) — nicht alle Assertions bestanden.`,
        );
      } else {
        this.toast.success(`HTTP ${res.statusCode} in ${res.latencyMs} ms empfangen.`);
      }

      void this.loadStudioState(true);
    } catch (err: unknown) {
      if (epoch !== this.workspaceEpoch) return;
      this.toast.error(extractError(err, 'HTTP-Request konnte nicht ausgeführt werden.'));
    } finally {
      if (epoch === this.workspaceEpoch) {
        this.sending.set(false);
      }
    }
  }

  async copyAsCurl(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const url = this.requestUrl().trim();
    if (!ws || !url || this.exportingCurl()) return;

    this.exportingCurl.set(true);
    try {
      const res = await this.deepApi.exportCurl(ws.id, this.buildExecutePayload(false));
      if (!res.curl) {
        this.toast.warning('Kein cURL-Befehl erzeugt.');
        return;
      }
      await this.copyText(res.curl, 'cURL-Befehl');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'cURL-Export fehlgeschlagen.'));
    } finally {
      this.exportingCurl.set(false);
    }
  }

  async saveCurrentRequest(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const url = this.requestUrl().trim();
    if (!ws || !url || this.savingRequest()) return;

    const computedName = this.requestName().trim() || deriveDefaultRequestName(this.method(), url);
    const payload: Partial<DeepSavedAPIRequest> = {
      id: this.activeSavedId() || undefined,
      name: computedName,
      group: this.requestGroup().trim() || undefined,
      method: this.method(),
      url,
      headers: collectHeadersMap(this.headerRows()),
      body: this.requestBody() || undefined,
      assertions: collectAssertionSpecs(this.assertionRows()),
      environmentId: this.activeEnvironmentId() || undefined,
      auth: buildAuthConfig(this.auth()),
      followRedirects: this.followRedirects(),
    };

    this.savingRequest.set(true);
    try {
      const res = await this.deepApi.saveAPIRequest(ws.id, payload);
      this.activeSavedId.set(res.request.id);
      this.requestName.set(res.request.name);
      this.toast.success(`Request „${res.request.name}“ gespeichert.`);
      await this.loadStudioState(true);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Request konnte nicht gespeichert werden.'));
    } finally {
      this.savingRequest.set(false);
    }
  }

  async deleteSavedRequest(req: DeepSavedAPIRequest): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.deletingSavedId.set(req.id);
    try {
      await this.api.deleteSavedAPIRequest(ws.id, req.id);
      if (this.activeSavedId() === req.id) {
        this.activeSavedId.set('');
      }
      this.toast.success(`Gespeicherter Request „${req.name}“ entfernt.`);
      await this.loadStudioState(true);
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Request „${req.name}“ konnte nicht gelöscht werden.`));
    } finally {
      this.deletingSavedId.set('');
    }
  }

  async debugResponseWithAI(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const res = this.lastResponse();
    if (!ws || !res || this.debuggingWithAI()) return;

    const src = this.activeRouteSource();
    const focusParts = buildAiDebugFocusParts(this.aiDebugFocus(), res);

    this.debuggingWithAI.set(true);
    try {
      const result = await this.api.debugAPIResponseWithAI(ws.id, {
        method: res.method || this.method(),
        url: res.url || this.requestUrl().trim(),
        statusCode: res.statusCode,
        responseBody: res.body || res.error || '',
        routeFile: src?.file || undefined,
        routeLine: src?.line || undefined,
        focus: focusParts.length > 0 ? focusParts.join('\n\n') : undefined,
      });

      this.launchedDebugJob.set({
        job: result.job,
        method: res.method || this.method(),
        url: res.url || this.requestUrl().trim(),
        statusCode: res.statusCode,
      });

      this.toast.success(
        `KI-Debugger für ${res.method || this.method()} gestartet (${result.job.provider}${result.job.model ? ' · ' + result.job.model : ''}).`,
      );
      void this.state.refreshWorkspaces();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'KI-Debugger konnte nicht gestartet werden.'));
    } finally {
      this.debuggingWithAI.set(false);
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
}
