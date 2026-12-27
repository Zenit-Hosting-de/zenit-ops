import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { computed, signal } from '@angular/core';
import type { Signal, WritableSignal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type {
  APIEnvironment,
  DeepAPIStudioState,
  DeepSavedAPIRequest,
} from '../../core/devops-deep-api.service';
import type {
  APIExecuteResponse,
  APIHistoryEntry,
  DiscoveredRoute,
  Workspace,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { DEFAULT_TIMEOUT_MS, MAX_TIMEOUT_MS, MIN_TIMEOUT_MS } from './api-studio-ui.util';
import { ApiStudioComponent } from './api-studio.component';

interface MockToast {
  readonly info: ReturnType<typeof vi.fn<(text: string) => number>>;
  readonly success: ReturnType<typeof vi.fn<(text: string) => number>>;
  readonly warning: ReturnType<typeof vi.fn<(text: string) => number>>;
  readonly error: ReturnType<typeof vi.fn<(text: string) => number>>;
}

interface MockWorkstationState {
  readonly selectedWorkspace: WritableSignal<Workspace | null>;
  readonly selectedWorkspaceIdResolved: Signal<string>;
  readonly refreshWorkspaces: ReturnType<typeof vi.fn<() => Promise<void>>>;
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: '/repo/zenit-ops',
    group: 'platform',
    defaultProvider: 'claude-code',
    createdAt: '2026-12-01T00:00:00Z',
    hasHarness: true,
    hasClaudeDir: true,
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeRoute(overrides: Partial<DiscoveredRoute> = {}): DiscoveredRoute {
  return {
    id: 'route-health',
    method: 'GET',
    path: '/api/health',
    framework: 'Go net/http',
    handler: 'handleHealth',
    file: 'internal/server/health.go',
    line: 24,
    ...overrides,
  };
}

function makeSavedRequest(overrides: Partial<DeepSavedAPIRequest> = {}): DeepSavedAPIRequest {
  return {
    id: 'saved-1',
    name: 'Health Check',
    group: 'Core',
    method: 'GET',
    url: 'http://localhost:8080/api/health',
    headers: { Accept: 'application/json', 'X-Trace': '1' },
    assertions: [{ type: 'status_eq', expected: '200' }],
    environmentId: 'env-local',
    auth: { type: 'bearer', token: '{{token}}' },
    followRedirects: false,
    updatedAt: '2026-12-27T10:00:00Z',
    ...overrides,
  };
}

function makeHistoryEntry(overrides: Partial<APIHistoryEntry> = {}): APIHistoryEntry {
  return {
    id: 'hist-1',
    timestamp: '2026-12-27T10:05:00Z',
    method: 'GET',
    url: 'http://localhost:8080/api/health',
    statusCode: 200,
    latencyMs: 42,
    allPassed: true,
    ...overrides,
  };
}

function makeEnvironment(overrides: Partial<APIEnvironment> = {}): APIEnvironment {
  return {
    id: 'env-local',
    name: 'Local',
    variables: {
      baseUrl: 'http://localhost:8080',
      token: 'secret-value',
    },
    updatedAt: '2026-12-27T09:00:00Z',
    ...overrides,
  };
}

function makeStudioState(overrides: Partial<DeepAPIStudioState> = {}): DeepAPIStudioState {
  return {
    workspaceId: 'ws-1',
    baseUrlHint: 'http://localhost:8080',
    routes: [
      makeRoute(),
      makeRoute({
        id: 'route-users',
        method: 'POST',
        path: '/api/users',
        framework: 'Express',
        handler: 'createUser',
        file: 'src/routes/users.ts',
        line: 51,
      }),
    ],
    saved: [makeSavedRequest()],
    history: [
      makeHistoryEntry(),
      makeHistoryEntry({
        id: 'hist-2',
        method: 'POST',
        url: 'http://localhost:8080/api/users',
        statusCode: 500,
        latencyMs: 120,
        allPassed: false,
        error: 'Internal Server Error',
      }),
    ],
    environments: [makeEnvironment()],
    ...overrides,
  };
}

function makeExecuteResponse(overrides: Partial<APIExecuteResponse> = {}): APIExecuteResponse {
  return {
    id: 'hist-exec-1',
    timestamp: '2026-12-27T10:15:00Z',
    method: 'GET',
    url: 'http://localhost:8080/api/health',
    statusCode: 200,
    statusText: 'OK',
    latencyMs: 37,
    sizeBytes: 18,
    headers: {
      'X-Request-Id': 'req-1',
      'Content-Type': 'application/json',
    },
    body: '{"ok":true,"n":1}',
    bodyTruncated: false,
    isJson: true,
    assertions: [
      {
        spec: { type: 'status_2xx' },
        passed: true,
        actual: '200',
        message: 'Status is 2xx',
      },
    ],
    allPassed: true,
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('ApiStudioComponent', () => {
  let fixture: ComponentFixture<ApiStudioComponent>;
  let component: ApiStudioComponent;
  let httpMock: HttpTestingController;
  let toastMock: MockToast;
  let stateMock: MockWorkstationState;

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    (fixture.nativeElement as HTMLElement).querySelector<T>(selector);

  async function initWithWorkspace(
    workspace: Workspace = makeWorkspace(),
    studioState: DeepAPIStudioState = makeStudioState({ workspaceId: workspace.id }),
  ): Promise<void> {
    stateMock.selectedWorkspace.set(workspace);
    fixture.detectChanges();

    const stateReq = httpMock.expectOne(
      `/api/workspaces/${encodeURIComponent(workspace.id)}/api-studio/state`,
    );
    expect(stateReq.request.method).toBe('GET');
    stateReq.flush(studioState);

    await flushMicrotasks();
    fixture.detectChanges();
  }

  beforeEach(async () => {
    toastMock = {
      info: vi.fn<(text: string) => number>(() => 1),
      success: vi.fn<(text: string) => number>(() => 1),
      warning: vi.fn<(text: string) => number>(() => 1),
      error: vi.fn<(text: string) => number>(() => 1),
    };

    const selectedWorkspace = signal<Workspace | null>(null);
    stateMock = {
      selectedWorkspace,
      selectedWorkspaceIdResolved: computed<string>(() => selectedWorkspace()?.id ?? ''),
      refreshWorkspaces: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
    };

    await TestBed.configureTestingModule({
      imports: [ApiStudioComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ZToast, useValue: toastMock },
        { provide: WorkstationStateService, useValue: stateMock },
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(ApiStudioComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    httpMock.verify();
    vi.restoreAllMocks();
  });

  describe('creation and workspace loading', () => {
    it('renders empty state and skips API calls when no workspace is selected', () => {
      fixture.detectChanges();

      expect(component).toBeTruthy();
      expect(getEl('z-page-header')).not.toBeNull();
      expect(getEl('z-empty-state')?.textContent).toContain('Kein Projekt ausgewählt');
      expect(getEl('.api-context-bar')).toBeNull();
      expect(component.routes()).toEqual([]);
      expect(component.savedRequests()).toEqual([]);
      expect(component.historyEntries()).toEqual([]);
      httpMock.expectNone('/api/workspaces/ws-1/api-studio/state');
    });

    it('loads studio state for the selected workspace and seeds baseUrl and requestUrl', async () => {
      await initWithWorkspace();

      expect(getEl('.api-context-bar')?.textContent).toContain('Zenit Ops');
      expect(getEl('app-api-studio-explorer-panel')).not.toBeNull();
      expect(getEl('app-api-studio-request-builder')).not.toBeNull();
      expect(getEl('app-api-studio-response-panel')).not.toBeNull();
      expect(component.loadingState()).toBe(false);
      expect(component.stateError()).toBe('');
      expect(component.baseUrl()).toBe('http://localhost:8080');
      expect(component.requestUrl()).toBe('http://localhost:8080/api/health');
      expect(component.routes()).toHaveLength(2);
      expect(component.savedRequests()).toHaveLength(1);
      expect(component.historyEntries()).toHaveLength(2);
      expect(component.environments()).toHaveLength(1);
    });

    it('captures state load failures into stateError and shows an error toast', async () => {
      stateMock.selectedWorkspace.set(makeWorkspace());
      fixture.detectChanges();

      const req = httpMock.expectOne('/api/workspaces/ws-1/api-studio/state');
      req.flush(
        { error: 'Scanner nicht erreichbar' },
        { status: 500, statusText: 'Internal Server Error' },
      );
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loadingState()).toBe(false);
      expect(component.stateError()).toBe('Scanner nicht erreichbar');
      expect(toastMock.error).toHaveBeenCalledWith('Scanner nicht erreichbar');
      expect(getEl('z-alert')?.textContent).toContain('Scanner nicht erreichbar');
    });

    it('resets builder state and reloads when switching workspaces', async () => {
      await initWithWorkspace();
      component.requestName.set('Temporärer Request');
      component.requestBody.set('{"draft":true}');
      component.activeEnvironmentId.set('env-local');

      stateMock.selectedWorkspace.set(makeWorkspace({ id: 'ws-2', name: 'Billing API' }));
      fixture.detectChanges();

      expect(component.requestName()).toBe('');
      expect(component.requestBody()).toBe('');
      expect(component.activeEnvironmentId()).toBe('');

      const req = httpMock.expectOne('/api/workspaces/ws-2/api-studio/state');
      req.flush(
        makeStudioState({
          workspaceId: 'ws-2',
          baseUrlHint: 'http://localhost:9090',
          routes: [],
          saved: [],
          history: [],
          environments: [],
        }),
      );
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getEl('.api-context-bar')?.textContent).toContain('Billing API');
      expect(component.baseUrl()).toBe('http://localhost:9090');
      expect(component.requestUrl()).toBe('http://localhost:9090');
    });
  });

  describe('request builder state', () => {
    beforeEach(async () => {
      await initWithWorkspace();
    });

    it('populates builder fields when selecting GET and POST discovered routes', () => {
      const getRoute = component.routes()[0];
      component.selectDiscoveredRoute(getRoute);

      expect(component.activeSavedId()).toBe('');
      expect(component.method()).toBe('GET');
      expect(component.requestUrl()).toBe('http://localhost:8080/api/health');
      expect(component.requestName()).toBe('GET /api/health');
      expect(component.activeRouteSource()).toEqual({
        id: getRoute.id,
        file: getRoute.file,
        line: getRoute.line,
        framework: getRoute.framework,
        handler: getRoute.handler,
        path: getRoute.path,
      });
      expect(component.requestTab()).toBe('headers');

      const postRoute = component.routes()[1];
      component.selectDiscoveredRoute(postRoute);

      expect(component.method()).toBe('POST');
      expect(component.requestUrl()).toBe('http://localhost:8080/api/users');
      expect(component.requestName()).toBe('POST /api/users');
      expect(component.requestBody()).toBe('{\n  \n}');
      expect(component.requestTab()).toBe('body');
      expect(
        component.headerRows().some(
          (row) => row.key === 'Content-Type' && row.value === 'application/json',
        ),
      ).toBe(true);
    });

    it('updates method, clamped timeout, auth helper state, and base URL reset', () => {
      component.onMethodChange('patch');
      expect(component.method()).toBe('PATCH');
      component.onMethodChange('INVALID');
      expect(component.method()).toBe('GET');

      component.onTimeoutChange(10);
      expect(component.timeoutMs()).toBe(MIN_TIMEOUT_MS);
      component.onTimeoutChange(999999);
      expect(component.timeoutMs()).toBe(MAX_TIMEOUT_MS);
      component.onTimeoutChange('not-a-number');
      expect(component.timeoutMs()).toBe(MAX_TIMEOUT_MS);
      component.onTimeoutChange(DEFAULT_TIMEOUT_MS);
      expect(component.timeoutMs()).toBe(DEFAULT_TIMEOUT_MS);

      component.onAuthFieldChange({ field: 'headerName', value: '   ' });
      component.onAuthTypeChange('api_key');
      expect(component.auth().type).toBe('api_key');
      expect(component.auth().headerName).toBe('X-API-Key');

      component.onAuthFieldChange({ field: 'apiKeyValue', value: '{{apiKey}}' });
      expect(component.auth().apiKeyValue).toBe('{{apiKey}}');

      component.selectDiscoveredRoute(component.routes()[0]);
      component.baseUrl.set('https://staging.example.com');
      component.resetBaseUrlToHint();
      expect(component.baseUrl()).toBe('http://localhost:8080');
      expect(component.requestUrl()).toBe('http://localhost:8080/api/health');
    });

    it('manages header rows, presets, JSON body formatting, and assertions', () => {
      const initialHeaderId = component.headerRows()[0].id;
      component.updateHeaderRow({ id: initialHeaderId, field: 'value', value: 'text/plain' });
      expect(component.headerRows()[0].value).toBe('text/plain');

      component.addHeaderRow();
      const addedHeaderId = component.headerRows()[1].id;
      component.updateHeaderRow({ id: addedHeaderId, field: 'key', value: 'X-Custom' });
      component.updateHeaderRow({ id: addedHeaderId, field: 'value', value: 'abc' });
      expect(component.activeHeadersCount()).toBe(2);

      component.removeHeaderRow(addedHeaderId);
      expect(component.activeHeadersCount()).toBe(1);

      component.requestTab.set('body');
      component.applyHeaderPreset({ key: 'Content-Type', value: 'application/json' });
      expect(component.requestTab()).toBe('headers');
      expect(component.headerRows().some((row) => row.key === 'Content-Type')).toBe(true);

      component.requestBody.set('{"a":1,"b":2}');
      component.formatJsonBody();
      expect(component.requestBody()).toBe('{\n  "a": 1,\n  "b": 2\n}');
      expect(toastMock.success).toHaveBeenCalledWith('JSON erfolgreich formatiert.');

      component.minifyJsonBody();
      expect(component.requestBody()).toBe('{"a":1,"b":2}');

      component.requestBody.set('{broken');
      component.formatJsonBody();
      component.minifyJsonBody();
      expect(toastMock.error).toHaveBeenCalledTimes(2);

      component.addAssertionRow();
      component.addAssertionPreset({ type: 'latency_lt_ms', expected: '500' });
      expect(component.assertionRows()).toHaveLength(3);

      const secondAssertionId = component.assertionRows()[1].id;
      component.updateAssertionRow({ id: secondAssertionId, field: 'type', value: 'header_exists' });
      component.updateAssertionRow({ id: secondAssertionId, field: 'target', value: 'Content-Type' });
      expect(component.assertionRows()[1].type).toBe('header_exists');
      expect(component.assertionRows()[1].target).toBe('Content-Type');

      component.removeAssertionRow(secondAssertionId);
      expect(component.assertionRows()).toHaveLength(2);
    });

    it('loads a saved request and resets builder back to defaults', () => {
      const saved = component.savedRequests()[0];
      component.loadSavedRequest(saved);

      expect(component.activeSavedId()).toBe('saved-1');
      expect(component.activeRouteSource()).toBeNull();
      expect(component.requestName()).toBe('Health Check');
      expect(component.requestGroup()).toBe('Core');
      expect(component.activeEnvironmentId()).toBe('env-local');
      expect(component.auth().type).toBe('bearer');
      expect(component.auth().token).toBe('{{token}}');
      expect(component.followRedirects()).toBe(false);
      expect(component.headerRows()).toHaveLength(2);
      expect(component.assertionRows()).toHaveLength(1);
      expect(toastMock.success).toHaveBeenCalled();

      component.aiDebugFocus.set('Check timeout');
      component.lastResponse.set(makeExecuteResponse());
      component.resetBuilder();

      expect(component.activeSavedId()).toBe('');
      expect(component.method()).toBe('GET');
      expect(component.requestUrl()).toBe('http://localhost:8080');
      expect(component.requestName()).toBe('');
      expect(component.requestGroup()).toBe('');
      expect(component.auth().type).toBe('none');
      expect(component.followRedirects()).toBe(true);
      expect(component.requestBody()).toBe('');
      expect(component.lastResponse()).toBeNull();
      expect(component.aiDebugFocus()).toBe('');
      expect(component.headerRows()).toHaveLength(1);
      expect(component.assertionRows()).toHaveLength(1);
    });

    it('stores and restores a full request snapshot after executing a request', async () => {
      component.onMethodChange('POST');
      component.requestUrl.set('http://localhost:8080/api/users');
      component.requestName.set('Create User');
      component.requestGroup.set('Users');
      component.requestBody.set('{"name":"Ada"}');
      component.onAuthTypeChange('bearer');
      component.onAuthFieldChange({ field: 'token', value: '{{token}}' });
      component.activeEnvironmentId.set('env-local');
      component.followRedirects.set(false);

      const sendPromise = component.sendRequest();
      const execReq = httpMock.expectOne('/api/workspaces/ws-1/api-studio/execute');
      expect(execReq.request.method).toBe('POST');
      expect(execReq.request.body).toMatchObject({
        name: 'Create User',
        method: 'POST',
        url: 'http://localhost:8080/api/users',
        body: '{"name":"Ada"}',
        environmentId: 'env-local',
        followRedirects: false,
        saveToHistory: true,
      });

      execReq.flush(
        makeExecuteResponse({
          id: 'hist-new',
          method: 'POST',
          url: 'http://localhost:8080/api/users',
          statusCode: 201,
          statusText: 'Created',
        }),
      );
      await flushMicrotasks();

      const refreshReq = httpMock.expectOne('/api/workspaces/ws-1/api-studio/state');
      refreshReq.flush(
        makeStudioState({
          history: [
            makeHistoryEntry({
              id: 'hist-new',
              method: 'POST',
              url: 'http://localhost:8080/api/users',
              statusCode: 201,
              latencyMs: 37,
              allPassed: true,
            }),
          ],
        }),
      );
      await sendPromise;
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.sending()).toBe(false);
      expect(component.prettyPrintResponse()).toBe(true);
      expect(component.historySnapshotIds().has('hist-new')).toBe(true);

      component.resetBuilder();
      component.loadHistoryEntry(component.historyEntries()[0]);

      expect(component.method()).toBe('POST');
      expect(component.requestName()).toBe('Create User');
      expect(component.requestGroup()).toBe('Users');
      expect(component.requestBody()).toBe('{"name":"Ada"}');
      expect(component.activeEnvironmentId()).toBe('env-local');
      expect(component.auth().token).toBe('{{token}}');
      expect(component.followRedirects()).toBe(false);
    });
  });

  describe('panel switching', () => {
    beforeEach(async () => {
      await initWithWorkspace();
    });

    it('switches explorer tabs and ignores unsupported tab values', () => {
      expect(component.explorerTab()).toBe('routes');
      expect(getEl('[aria-label="Entdeckte API-Routen"]')).not.toBeNull();

      component.onExplorerTabChange('saved');
      fixture.detectChanges();
      expect(component.explorerTab()).toBe('saved');
      expect(getEl('[aria-label="Gespeicherte API-Requests"]')).not.toBeNull();
      expect(getEl('[aria-label="Entdeckte API-Routen"]')).toBeNull();

      component.onExplorerTabChange('history');
      fixture.detectChanges();
      expect(component.explorerTab()).toBe('history');
      expect(getEl('[aria-label="Verlauf ausgeführter API-Requests"]')).not.toBeNull();

      component.onExplorerTabChange('invalid-tab');
      expect(component.explorerTab()).toBe('history');
    });

    it('switches request configuration tabs and ignores unsupported tab values', () => {
      expect(component.requestTab()).toBe('headers');
      expect(getEl('app-api-studio-request-builder')?.textContent).toContain('+ JSON-Header');

      component.onRequestTabChange('body');
      fixture.detectChanges();
      expect(component.requestTab()).toBe('body');
      expect(getEl('app-api-studio-request-builder')?.textContent).toContain('JSON formatieren');

      component.onRequestTabChange('assertions');
      fixture.detectChanges();
      expect(component.requestTab()).toBe('assertions');
      expect(getEl('app-api-studio-request-builder')?.textContent).toContain('+ Status 2xx');

      component.onRequestTabChange('unknown');
      expect(component.requestTab()).toBe('assertions');
    });

    it('opens, edits, updates, and closes the environment editor panel', () => {
      expect(component.envEditorOpen()).toBe(false);

      component.openNewEnvEditor();
      expect(component.envEditorOpen()).toBe(true);
      expect(component.envEditorId()).toBe('');
      expect(component.envEditorRows()).toHaveLength(2);
      expect(component.envEditorRows()[0].key).toBe('baseUrl');
      expect(component.envEditorRows()[0].value).toBe('http://localhost:8080');
      expect(component.envEditorRows()[1].isSecret).toBe(true);

      component.addEnvVarRow();
      const addedId = component.envEditorRows()[2].id;
      component.updateEnvVarRow({ id: addedId, field: 'key', value: 'api_key' });
      expect(component.envEditorRows()[2].isSecret).toBe(true);
      component.updateEnvVarSecret({ id: addedId, checked: false });
      expect(component.envEditorRows()[2].isSecret).toBe(false);
      component.removeEnvVarRow(addedId);
      expect(component.envEditorRows()).toHaveLength(2);

      component.openEditEnvEditor(component.environments()[0]);
      expect(component.envEditorId()).toBe('env-local');
      expect(component.envEditorName()).toBe('Local');
      expect(component.envEditorRows().map((r) => r.key)).toEqual(['baseUrl', 'token']);

      component.closeEnvEditor();
      expect(component.envEditorOpen()).toBe(false);
      expect(component.envEditorId()).toBe('');
      expect(component.envEditorName()).toBe('');
      expect(component.envEditorRows()).toEqual([]);
    });
  });

  describe('computed signals', () => {
    beforeEach(async () => {
      await initWithWorkspace();
    });

    it('derives explorer filters, tab options, frameworks, and KPI summaries', () => {
      expect(component.detectedFrameworks()).toEqual(['Go net/http', 'Express']);
      expect(component.routesKpiSub()).toBe('Go net/http · Express');
      expect(component.historyKpiSub()).toBe('1 von 2 erfolgreich');
      expect(component.baseUrlHintText()).toBe('Erkannter Vorschlag: http://localhost:8080');
      expect(component.explorerTabOptions()).toEqual([
        { value: 'routes', label: 'Routen (2)' },
        { value: 'saved', label: 'Gespeichert (1)' },
        { value: 'history', label: 'Verlauf (2)' },
      ]);

      component.studioState.update((current) =>
        current
          ? {
              ...current,
              routes: [
                ...current.routes,
                makeRoute({
                  id: 'route-3',
                  path: '/api/orders',
                  framework: 'FastAPI',
                  handler: 'listOrders',
                  file: 'api/orders.py',
                }),
              ],
            }
          : current,
      );
      expect(component.routesKpiSub()).toBe('Go net/http · Express (+1)');

      component.routeMethodFilter.set('POST');
      expect(component.filteredRoutes()).toHaveLength(1);
      expect(component.filteredRoutes()[0].path).toBe('/api/users');

      component.routeMethodFilter.set('ALL');
      component.routeSearch.set('health');
      expect(component.filteredRoutes()).toHaveLength(1);
      expect(component.filteredRoutes()[0].path).toBe('/api/health');

      component.savedSearch.set('nomatch');
      expect(component.filteredSavedRequests()).toHaveLength(0);
      component.savedSearch.set('core');
      expect(component.filteredSavedRequests()).toHaveLength(1);
    });

    it('derives active environment variables, method capability, sendability, and request tabs', () => {
      expect(component.activeEnvironment()).toBeNull();
      expect(component.activeEnvironmentVars()).toEqual([]);

      component.onActiveEnvironmentChange('env-local');
      expect(component.activeEnvironment()?.name).toBe('Local');
      expect(component.activeEnvironmentVars()).toEqual([
        {
          key: 'baseUrl',
          value: 'http://localhost:8080',
          displayValue: 'http://localhost:8080',
          isSecret: false,
        },
        {
          key: 'token',
          value: 'secret-value',
          displayValue: '••••',
          isSecret: true,
        },
      ]);

      expect(component.methodSupportsBody()).toBe(false);
      component.onMethodChange('POST');
      expect(component.methodSupportsBody()).toBe(true);

      expect(component.canSendRequest()).toBe(true);
      component.sending.set(true);
      expect(component.canSendRequest()).toBe(false);
      component.sending.set(false);
      component.requestUrl.set('   ');
      expect(component.canSendRequest()).toBe(false);

      component.requestBody.set('{"hello":"world"}');
      expect(component.requestTabOptions()).toEqual([
        { value: 'headers', label: 'Header (1)' },
        { value: 'body', label: 'Body •' },
        { value: 'assertions', label: 'Assertions (1)' },
      ]);
    });

    it('derives response latency, status, headers, formatting, assertions, and AI debug hints', () => {
      expect(component.lastLatencyValue()).toBe('42');
      expect(component.lastLatencyUnit()).toBe('ms');
      expect(component.lastStatusSub()).toBe('Letzter Lauf: HTTP 200');
      expect(component.shouldHighlightDebugCta()).toBe(false);
      expect(component.aiDebugContextHint()).toContain('Mission Control');

      component.selectDiscoveredRoute(component.routes()[0]);
      expect(component.aiDebugContextHint()).toContain('internal/server/health.go:24');

      component.lastResponse.set(makeExecuteResponse());
      expect(component.lastLatencyValue()).toBe('37');
      expect(component.lastStatusSub()).toBe('HTTP 200 OK');
      expect(component.passedAssertionsCount()).toBe(1);
      expect(component.shouldHighlightDebugCta()).toBe(false);
      expect(component.canPrettyPrintResponse()).toBe(true);
      expect(component.formattedResponseBody()).toBe('{\n  "ok": true,\n  "n": 1\n}');
      expect(component.responseHeadersList()).toEqual([
        { key: 'Content-Type', value: 'application/json' },
        { key: 'X-Request-Id', value: 'req-1' },
      ]);

      component.prettyPrintResponse.set(false);
      expect(component.formattedResponseBody()).toBe('{"ok":true,"n":1}');

      component.lastResponse.set(
        makeExecuteResponse({ statusCode: 500, statusText: 'Internal Server Error', allPassed: false }),
      );
      expect(component.shouldHighlightDebugCta()).toBe(true);

      component.lastResponse.set(
        makeExecuteResponse({ statusCode: 0, error: 'Connection refused', allPassed: false }),
      );
      expect(component.lastStatusSub()).toBe('Netzwerk- oder Timeout-Fehler');
      expect(component.shouldHighlightDebugCta()).toBe(true);

      component.lastResponse.set(null);
      component.studioState.update((current) =>
        current ? { ...current, baseUrlHint: '', history: [] } : current,
      );
      expect(component.lastLatencyValue()).toBe('—');
      expect(component.lastLatencyUnit()).toBe('');
      expect(component.lastStatusSub()).toBe('Noch kein Request gesendet');
      expect(component.historyKpiSub()).toBe('Noch keine Ausführungen');
      expect(component.baseUrlHintText()).toBe(
        'Wird beim Klick auf eine entdeckte Route vor den Pfad gesetzt.',
      );
    });
  });
});
