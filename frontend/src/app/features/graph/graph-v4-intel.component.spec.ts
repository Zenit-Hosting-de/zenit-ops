import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type {
  ExtendedContractDriftReport,
  ExtendedContractLink,
} from '../../core/graph-intel-api.service';
import type {
  BackgroundAlert,
  BackgroundIntelReport,
  CallChainPath,
  CallChainReport,
  CodeGraphSummary,
  GQLPreset,
  GQLResult,
  GraphEdge,
  GraphNode,
  TaskExecutionPlan,
  TaskPlanStep,
} from '../../core/models';
import { GraphV4IntelComponent } from './graph-v4-intel.component';
import { DEFAULT_GQL_QUERY } from './graph-v4-intel.util';
import type { GraphHighlightPayload } from './graph-v4-intel.util';

interface MockToast {
  readonly info: ReturnType<typeof vi.fn<ZToast['info']>>;
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

function makeNode(overrides: Partial<GraphNode> = {}): GraphNode {
  const id = overrides.id ?? 'file:internal/server/server.go';
  return {
    id,
    label: overrides.label ?? id,
    kind: 'file',
    subsystem: 'server',
    inDegree: 2,
    outDegree: 3,
    degree: 5,
    pageRank: 0.425,
    complexity: 12,
    commitCount: 8,
    ...overrides,
  };
}

function makeEdge(overrides: Partial<GraphEdge> = {}): GraphEdge {
  return {
    from: 'file:internal/server/server.go',
    to: 'route:GET:/api/health',
    relation: 'ROUTES_TO',
    confidence: 'EXTRACTED',
    ...overrides,
  };
}

function makeGraph(overrides: Partial<CodeGraphSummary> = {}): CodeGraphSummary {
  const hub = makeNode({ id: 'file:hub-1.go' });
  return {
    rootPath: '/repos/zenit-ops',
    generatedAt: '2026-12-27T12:00:00Z',
    fileCount: 12,
    nodeCount: 24,
    edgeCount: 38,
    subsystemCount: 3,
    languages: { Go: 12 },
    subsystems: [{ name: 'server', nodeCount: 10, edgeCount: 14, topNodes: [hub.id] }],
    godNodes: [hub],
    nodes: [hub],
    edges: [makeEdge()],
    estimatedTokenSavings: '80%',
    ...overrides,
  };
}

function makeGqlPreset(overrides: Partial<GQLPreset> = {}): GQLPreset {
  return {
    id: 'preset-untested',
    name: 'Ungetestete Hotspots',
    query: 'kind:file !has:TESTS degree:>5',
    description: 'Dateien mit hoher Kopplung ohne Tests',
    category: 'quality',
    ...overrides,
  };
}

function makeGqlResult(overrides: Partial<GQLResult> = {}): GQLResult {
  const node = makeNode();
  return {
    query: DEFAULT_GQL_QUERY,
    parsedTerms: ['kind:file', '!has:TESTS', 'degree:>4'],
    sortBy: 'pagerank',
    totalMatch: 1,
    durationUs: 185,
    nodes: [node],
    edges: [makeEdge()],
    summary: '1 Treffer gefunden',
    ...overrides,
  };
}

function makeContractLink(overrides: Partial<ExtendedContractLink> = {}): ExtendedContractLink {
  return {
    status: 'matched',
    method: 'GET',
    route: '/api/health',
    frontendFile: 'frontend/src/app/core/api.service.ts',
    backendRoute: '/api/health',
    backendFile: 'internal/server/health.go',
    backendLine: 28,
    handler: 'handleHealth',
    detail: 'Route stimmt überein',
    ...overrides,
  };
}

function makeContractReport(
  overrides: Partial<ExtendedContractDriftReport> = {},
): ExtendedContractDriftReport {
  return {
    totalBackendRoutes: 10,
    totalFrontendCalls: 9,
    matchedCount: 8,
    brokenCallCount: 1,
    unusedRouteCount: 1,
    coveragePercent: 80,
    healthGrade: 'B',
    methodMismatchCount: 1,
    methodMismatches: [
      makeContractLink({
        status: 'method_mismatch',
        method: 'POST',
        backendMethod: 'PUT',
        route: '/api/settings',
        frontendFile: 'frontend/src/app/core/settings.service.ts',
        backendFile: 'internal/server/settings.go',
      }),
    ],
    brokenCalls: [
      makeContractLink({
        status: 'broken_frontend_call',
        method: 'DELETE',
        route: '/api/legacy',
        frontendFile: 'frontend/src/app/core/legacy.service.ts',
        backendFile: undefined,
      }),
    ],
    unusedRoutes: [
      makeContractLink({
        status: 'unused_backend_route',
        method: 'GET',
        route: '/api/internal/debug',
        frontendFile: undefined,
        backendFile: 'internal/server/debug.go',
      }),
    ],
    matchedContracts: [
      makeContractLink(),
      makeContractLink({
        method: 'POST',
        route: '/api/users',
        backendRoute: '/api/users',
        frontendFile: 'frontend/src/app/features/users/users.service.ts',
        backendFile: 'internal/users/handler.go',
        handler: 'createUserHandler',
        detail: 'Benutzer anlegen',
      }),
    ],
    summary: '80% Contract-Abdeckung',
    ...overrides,
  };
}

function makePlanStep(overrides: Partial<TaskPlanStep> = {}): TaskPlanStep {
  return {
    order: 1,
    phase: 'backend_api',
    nodeId: 'file:internal/server/routes.go',
    file: 'internal/server/routes.go',
    subsystem: 'server',
    action: 'Route registrieren',
    reason: 'Neuer Endpunkt für Export',
    risk: 'medium',
    keySymbols: ['registerRoutes'],
    ...overrides,
  };
}

function makeTaskPlan(overrides: Partial<TaskExecutionPlan> = {}): TaskExecutionPlan {
  return {
    task: 'Export-Endpunkt ergänzen',
    riskLevel: 'high',
    riskScore: 72,
    estimatedFiles: 3,
    steps: [
      makePlanStep(),
      makePlanStep({
        order: 2,
        phase: 'frontend_ui',
        nodeId: '',
        file: 'frontend/src/app/features/export.component.ts',
        subsystem: 'frontend',
      }),
    ],
    affectedRoutes: ['route:GET:/api/export'],
    affectedTests: ['file:internal/server/routes_test.go'],
    coChangeChecklist: ['file:internal/server/routes.go', 'file:docs/API.md'],
    recommendedCommands: ['go test ./internal/server/...'],
    planMarkdown: '# Umsetzungsplan\n- Route registrieren',
    summary: '2 Schritte geplant',
    ...overrides,
  };
}

function makeAlert(overrides: Partial<BackgroundAlert> = {}): BackgroundAlert {
  return {
    id: 'alert-cycle-1',
    severity: 'warning',
    category: 'cycle',
    title: 'Abhängigkeitszyklus erkannt',
    detail: 'Zyklus zwischen server und runner',
    nodes: ['file:internal/server/server.go', 'file:internal/runner/runner.go'],
    detectedAt: '2026-12-27T11:55:00Z',
    ...overrides,
  };
}

function makeBgIntelReport(
  overrides: Partial<BackgroundIntelReport> = {},
): BackgroundIntelReport {
  return {
    rootPath: '/repos/zenit-ops',
    updatedAt: '2026-12-27T12:00:00Z',
    sweepDurationMs: 245,
    totalSweeps: 4,
    healthScore: 86,
    healthGrade: 'A',
    modularity: 0.58,
    guardCompliance: 95,
    contractCoverage: 88,
    untestedHotspots: [makeNode({ id: 'file:internal/hot.go' })],
    alerts: [makeAlert()],
    summary: 'Architektur stabil',
    ...overrides,
  };
}

function makeCallChainPath(overrides: Partial<CallChainPath> = {}): CallChainPath {
  const n1 = makeNode({ id: 'file:a.go', label: 'a.go' });
  const n2 = makeNode({ id: 'file:b.go', label: 'b.go' });
  const n3 = makeNode({ id: 'file:c.go', label: 'c.go' });
  return {
    hops: 2,
    directed: true,
    nodes: [n1, n2, n3],
    edges: [
      makeEdge({ from: n1.id, to: n2.id, relation: 'CALLS' }),
      makeEdge({ from: n2.id, to: n3.id, relation: 'CALLS' }),
    ],
    summary: 'a.go -> b.go -> c.go',
    ...overrides,
  };
}

function makeCallChainReport(overrides: Partial<CallChainReport> = {}): CallChainReport {
  const fromNode = makeNode({ id: 'file:a.go', label: 'a.go' });
  const toNode = makeNode({ id: 'file:c.go', label: 'c.go' });
  return {
    from: fromNode.id,
    to: toNode.id,
    fromNode,
    toNode,
    found: true,
    pathCount: 1,
    paths: [makeCallChainPath()],
    mermaid: 'flowchart LR\n  A-->B-->C',
    summary: '1 Pfad gefunden',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('GraphV4IntelComponent', () => {
  let fixture: ComponentFixture<GraphV4IntelComponent> | undefined;
  let component: GraphV4IntelComponent;
  let httpMock: HttpTestingController;
  let toastMock: MockToast;

  const getRoot = (): HTMLElement => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return fixture.nativeElement as HTMLElement;
  };

  const getSegmentButtons = (): HTMLButtonElement[] =>
    Array.from(getRoot().querySelectorAll<HTMLButtonElement>('z-segment button'));

  const createComponentFixture = (): ComponentFixture<GraphV4IntelComponent> => {
    fixture = TestBed.createComponent(GraphV4IntelComponent);
    component = fixture.componentInstance;
    return fixture;
  };

  const mountAndLoadGql = async (
    opts: {
      workspaceId?: string;
      layerId?: string;
      graph?: CodeGraphSummary | null;
      result?: GQLResult;
      presets?: GQLPreset[];
    } = {},
  ): Promise<ComponentFixture<GraphV4IntelComponent>> => {
    const wsId = opts.workspaceId ?? 'ws-1';
    const created = createComponentFixture();
    created.componentRef.setInput('workspaceId', wsId);
    if (opts.layerId !== undefined) {
      created.componentRef.setInput('layerId', opts.layerId);
    }
    if (opts.graph !== undefined) {
      created.componentRef.setInput('graph', opts.graph);
    }
    created.detectChanges();

    const req = httpMock.expectOne(`/api/workspaces/${wsId}/graph/gql`);
    expect(req.request.method).toBe('POST');
    req.flush({
      result: opts.result ?? makeGqlResult(),
      presets: opts.presets ?? [makeGqlPreset()],
    });

    await flushMicrotasks();
    created.detectChanges();
    return created;
  };

  const switchToViewAndFlush = async (
    view: 'contracts' | 'planner' | 'intel',
    opts: {
      wsId?: string;
      layer?: string;
      contractReport?: ExtendedContractDriftReport;
      intelReport?: BackgroundIntelReport;
    } = {},
  ): Promise<void> => {
    const wsId = opts.wsId ?? 'ws-1';
    const qs = opts.layer ? `?layer=${encodeURIComponent(opts.layer)}` : '';

    component.onViewChange(view);
    fixture?.detectChanges();

    if (view === 'contracts') {
      const req = httpMock.expectOne(`/api/workspaces/${wsId}/graph/contracts${qs}`);
      expect(req.request.method).toBe('GET');
      req.flush(opts.contractReport ?? makeContractReport());
      await flushMicrotasks();
      fixture?.detectChanges();
    } else if (view === 'intel') {
      const req = httpMock.expectOne(`/api/workspaces/${wsId}/graph/intel${qs}`);
      expect(req.request.method).toBe('GET');
      req.flush(opts.intelReport ?? makeBgIntelReport());
      await flushMicrotasks();
      fixture?.detectChanges();
    }
  };

  beforeEach(async () => {
    toastMock = {
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 1),
      warning: vi.fn<ZToast['warning']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [GraphV4IntelComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = undefined;
    httpMock.verify();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  describe('creation, context resets, and derived signals', () => {
    it('creates the component and skips HTTP requests when workspaceId is empty', () => {
      const created = createComponentFixture();
      created.componentRef.setInput('workspaceId', '');
      created.detectChanges();

      expect(component).toBeTruthy();
      expect(component.activeView()).toBe('gql');
      expect(component.gqlQuery()).toBe(DEFAULT_GQL_QUERY);
      expect(component.quickNodeSuggestions()).toEqual([]);
      expect(getRoot().querySelector('app-graph-v4-gql-panel')).not.toBeNull();

      component.refreshActiveView();
      httpMock.expectNone((req) => req.url.includes('/graph/'));
    });

    it('loads default GQL query silently on mount with optional layerId', async () => {
      const created = createComponentFixture();
      created.componentRef.setInput('workspaceId', 'ws-42');
      created.componentRef.setInput('layerId', 'backend');
      created.detectChanges();

      expect(component.loadingGql()).toBe(true);
      expect(component.isActiveViewLoading()).toBe(true);

      const req = httpMock.expectOne('/api/workspaces/ws-42/graph/gql');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ query: DEFAULT_GQL_QUERY, layer: 'backend' });
      req.flush({
        result: makeGqlResult(),
        presets: [makeGqlPreset()],
      });

      await flushMicrotasks();
      created.detectChanges();

      expect(component.loadingGql()).toBe(false);
      expect(component.gqlError()).toBe('');
      expect(component.gqlResult()?.totalMatch).toBe(1);
      expect(component.gqlPresets()).toHaveLength(1);
      expect(toastMock.success).not.toHaveBeenCalled();
    });

    it('derives quickNodeSuggestions from godNodes first and falls back to nodes capped at 6', async () => {
      const godNodes = Array.from({ length: 8 }, (_, idx) =>
        makeNode({ id: `file:god-${idx + 1}.go` }),
      );
      const created = await mountAndLoadGql({
        graph: makeGraph({ godNodes, nodes: [makeNode({ id: 'file:fallback.go' })] }),
      });

      expect(component.quickNodeSuggestions().map((n) => n.id)).toEqual([
        'file:god-1.go',
        'file:god-2.go',
        'file:god-3.go',
        'file:god-4.go',
        'file:god-5.go',
        'file:god-6.go',
      ]);

      const plainNodes = Array.from({ length: 7 }, (_, idx) =>
        makeNode({ id: `file:node-${idx + 1}.go` }),
      );
      created.componentRef.setInput('graph', makeGraph({ godNodes: [], nodes: plainNodes }));
      created.detectChanges();

      expect(component.quickNodeSuggestions()).toHaveLength(6);
      expect(component.quickNodeSuggestions()[0].id).toBe('file:node-1.go');
    });

    it('resets all reports and errors when workspaceId or layerId changes', async () => {
      const created = await mountAndLoadGql({ workspaceId: 'ws-1', layerId: '' });
      component.contractReport.set(makeContractReport());
      component.taskPlan.set(makeTaskPlan());
      component.bgIntelReport.set(makeBgIntelReport());
      component.callChainReport.set(makeCallChainReport());
      component.gqlError.set('old gql error');
      component.contractError.set('old contract error');
      component.planError.set('old plan error');
      component.intelError.set('old intel error');
      component.callChainError.set('old chain error');

      created.componentRef.setInput('layerId', 'frontend');
      created.detectChanges();

      expect(component.gqlResult()).toBeNull();
      expect(component.gqlPresets()).toEqual([]);
      expect(component.contractReport()).toBeNull();
      expect(component.taskPlan()).toBeNull();
      expect(component.bgIntelReport()).toBeNull();
      expect(component.callChainReport()).toBeNull();
      expect(component.gqlError()).toBe('');
      expect(component.contractError()).toBe('');
      expect(component.planError()).toBe('');
      expect(component.intelError()).toBe('');
      expect(component.callChainError()).toBe('');

      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/gql');
      expect(req.request.body).toEqual({ query: DEFAULT_GQL_QUERY, layer: 'frontend' });
      req.flush({ result: makeGqlResult(), presets: [] });

      await flushMicrotasks();
      created.detectChanges();

      expect(component.gqlResult()?.totalMatch).toBe(1);
    });

    it('records initial graph stamp without refetch and reloads affected caches on rebuild', async () => {
      const created = await mountAndLoadGql({ graph: null });
      component.contractReport.set(makeContractReport());
      component.bgIntelReport.set(makeBgIntelReport());
      component.taskPlan.set(makeTaskPlan());
      component.callChainReport.set(makeCallChainReport());

      created.componentRef.setInput('graph', makeGraph({ generatedAt: '2026-12-27T12:00:00Z' }));
      created.detectChanges();
      httpMock.expectNone('/api/workspaces/ws-1/graph/gql');

      created.componentRef.setInput('graph', makeGraph({ generatedAt: '2026-12-27T12:05:00Z' }));
      created.detectChanges();

      expect(component.gqlResult()).toBeNull();
      expect(component.contractReport()).toBeNull();
      expect(component.bgIntelReport()).toBeNull();
      expect(component.taskPlan()).not.toBeNull();
      expect(component.callChainReport()).not.toBeNull();
      expect(component.gqlPresets()).toHaveLength(1);

      const rebuildReq = httpMock.expectOne('/api/workspaces/ws-1/graph/gql');
      rebuildReq.flush({ result: makeGqlResult({ totalMatch: 3 }), presets: [] });

      await flushMicrotasks();
      created.detectChanges();

      expect(component.gqlResult()?.totalMatch).toBe(3);
    });
  });

  describe('sub-view switching and refresh', () => {
    it('switches across all four sub-views via segment buttons and caches loaded views', async () => {
      await mountAndLoadGql();

      const buttons = getSegmentButtons();
      expect(buttons).toHaveLength(4);
      expect(buttons[0].getAttribute('aria-pressed')).toBe('true');
      expect(getRoot().querySelector('app-graph-v4-gql-panel')).not.toBeNull();

      buttons[1].click();
      fixture?.detectChanges();
      expect(component.activeView()).toBe('contracts');
      expect(buttons[1].getAttribute('aria-pressed')).toBe('true');
      expect(getRoot().querySelector('app-graph-v4-contracts-panel')).not.toBeNull();

      const contractsReq = httpMock.expectOne('/api/workspaces/ws-1/graph/contracts');
      contractsReq.flush(makeContractReport());
      await flushMicrotasks();
      fixture?.detectChanges();

      buttons[2].click();
      fixture?.detectChanges();
      expect(component.activeView()).toBe('planner');
      expect(getRoot().querySelector('app-graph-v4-planner-panel')).not.toBeNull();
      httpMock.expectNone((req) => req.url.includes('/graph/'));

      buttons[3].click();
      fixture?.detectChanges();
      expect(component.activeView()).toBe('intel');
      expect(getRoot().querySelector('app-graph-v4-bg-intel-panel')).not.toBeNull();
      expect(getRoot().querySelector('app-graph-v4-call-chain-panel')).not.toBeNull();

      const intelReq = httpMock.expectOne('/api/workspaces/ws-1/graph/intel');
      intelReq.flush(makeBgIntelReport());
      await flushMicrotasks();
      fixture?.detectChanges();

      // Returning to already-loaded views reuses cached state.
      buttons[0].click();
      fixture?.detectChanges();
      buttons[1].click();
      fixture?.detectChanges();
      buttons[3].click();
      fixture?.detectChanges();
      httpMock.expectNone((req) => req.url.includes('/graph/'));
    });

    it('ignores unsupported view identifiers in onViewChange', async () => {
      await mountAndLoadGql();

      component.onViewChange('planner');
      expect(component.activeView()).toBe('planner');

      component.onViewChange('invalid-view');
      expect(component.activeView()).toBe('planner');
    });

    it('tracks isActiveViewLoading for each sub-view and refreshes active view on demand', async () => {
      await mountAndLoadGql();

      component.loadingGql.set(true);
      expect(component.isActiveViewLoading()).toBe(true);
      component.loadingGql.set(false);
      expect(component.isActiveViewLoading()).toBe(false);

      await switchToViewAndFlush('contracts');
      component.loadingContracts.set(true);
      expect(component.isActiveViewLoading()).toBe(true);
      component.loadingContracts.set(false);

      component.refreshActiveView();
      const refreshContracts = httpMock.expectOne('/api/workspaces/ws-1/graph/contracts');
      refreshContracts.flush(makeContractReport({ coveragePercent: 92 }));
      await flushMicrotasks();
      expect(component.contractReport()?.coveragePercent).toBe(92);

      component.onViewChange('planner');
      fixture?.detectChanges();
      component.planningTask.set(true);
      expect(component.isActiveViewLoading()).toBe(true);
      component.planningTask.set(false);

      await switchToViewAndFlush('intel');
      component.tracingCallChain.set(true);
      expect(component.isActiveViewLoading()).toBe(true);
      component.tracingCallChain.set(false);
      expect(component.isActiveViewLoading()).toBe(false);
    });
  });

  describe('GQL query flow', () => {
    it('executes trimmed query, falls back to default when blank, preserves presets, and toasts', async () => {
      const preset = makeGqlPreset();
      await mountAndLoadGql({ presets: [preset] });

      component.gqlQuery.set('   ');
      const blankRun = component.runGQL();
      const defaultReq = httpMock.expectOne('/api/workspaces/ws-1/graph/gql');
      expect(defaultReq.request.body.query).toBe(DEFAULT_GQL_QUERY);
      expect(defaultReq.request.body.layer).toBeUndefined();
      defaultReq.flush({
        result: makeGqlResult({ totalMatch: 5, durationUs: 90 }),
        presets: [],
      });
      await blankRun;

      expect(component.gqlQuery()).toBe(DEFAULT_GQL_QUERY);
      expect(component.gqlPresets()).toEqual([preset]);
      expect(toastMock.success).toHaveBeenCalledWith('GQL: 5 Treffer in 90 µs');

      toastMock.success.mockClear();
      component.applyGqlPreset(preset);
      const presetReq = httpMock.expectOne('/api/workspaces/ws-1/graph/gql');
      expect(presetReq.request.body.query).toBe(preset.query);
      presetReq.flush({
        result: makeGqlResult({ query: preset.query, error: 'Unbekannter Filter' }),
        presets: [preset],
      });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(toastMock.success).not.toHaveBeenCalled();
      expect(getRoot().textContent).toContain('GQL-Auswertungsfehler');
      expect(getRoot().textContent).toContain('Unbekannter Filter');

      component.resetGqlQuery();
      const resetReq = httpMock.expectOne('/api/workspaces/ws-1/graph/gql');
      expect(resetReq.request.body.query).toBe(DEFAULT_GQL_QUERY);
      resetReq.flush({ result: makeGqlResult({ totalMatch: 2, durationUs: 40 }), presets: [] });
      await flushMicrotasks();

      expect(component.gqlQuery()).toBe(DEFAULT_GQL_QUERY);
      expect(toastMock.success).toHaveBeenCalledWith('GQL: 2 Treffer in 40 µs');
    });

    it('handles silent and non-silent GQL errors properly', async () => {
      const created = createComponentFixture();
      created.componentRef.setInput('workspaceId', 'ws-1');
      created.detectChanges();

      const initialReq = httpMock.expectOne('/api/workspaces/ws-1/graph/gql');
      initialReq.flush({ error: 'GQL offline' }, { status: 503, statusText: 'Service Unavailable' });
      await flushMicrotasks();
      created.detectChanges();

      expect(component.loadingGql()).toBe(false);
      expect(component.gqlError()).toBe('GQL offline');
      expect(toastMock.error).not.toHaveBeenCalled();
      expect(getRoot().textContent).toContain('GQL-Abfrage fehlgeschlagen');
      expect(getRoot().textContent).toContain('GQL offline');

      const manualRun = component.runGQL('kind:route');
      const manualReq = httpMock.expectOne('/api/workspaces/ws-1/graph/gql');
      manualReq.flush({ error: 'Syntaxfehler' }, { status: 400, statusText: 'Bad Request' });
      await manualRun;
      created.detectChanges();

      expect(component.gqlError()).toBe('Syntaxfehler');
      expect(toastMock.error).toHaveBeenCalledWith('Syntaxfehler');
    });

    it('ignores stale GQL responses and errors when a newer query is in flight', async () => {
      await mountAndLoadGql();

      const firstRun = component.runGQL('kind:file');
      const firstReq = httpMock.expectOne('/api/workspaces/ws-1/graph/gql');

      const secondRun = component.runGQL('kind:route');
      const secondReq = httpMock.expectOne('/api/workspaces/ws-1/graph/gql');

      secondReq.flush({
        result: makeGqlResult({ query: 'kind:route', totalMatch: 7 }),
        presets: [],
      });
      await secondRun;

      firstReq.flush({ error: 'Veralteter Fehler' }, { status: 500, statusText: 'Server Error' });
      await firstRun;

      expect(component.gqlError()).toBe('');
      expect(component.gqlResult()?.query).toBe('kind:route');
      expect(component.gqlResult()?.totalMatch).toBe(7);
      expect(component.loadingGql()).toBe(false);
    });
  });

  describe('API contract drift', () => {
    it('loads contract report with encoded layer param, renders badges, and filters matches', async () => {
      await mountAndLoadGql({ layerId: 'api/v1 core' });

      await switchToViewAndFlush('contracts', {
        layer: 'api/v1 core',
        contractReport: makeContractReport(),
      });

      const statusText = getRoot().textContent ?? '';
      expect(statusText).toContain('Contracts: B (80 %)');
      expect(statusText).toContain('1 Method-Mismatch');
      expect(component.filteredMatchedContracts()).toHaveLength(2);

      component.contractSearch.set('createUserHandler');
      expect(component.filteredMatchedContracts()).toHaveLength(1);
      expect(component.filteredMatchedContracts()[0].route).toBe('/api/users');

      component.contractSearch.set('benutzer anlegen');
      expect(component.filteredMatchedContracts()).toHaveLength(1);

      component.contractSearch.set('non-existent');
      expect(component.filteredMatchedContracts()).toHaveLength(0);

      component.contractSearch.set('   ');
      expect(component.filteredMatchedContracts()).toHaveLength(2);
    });

    it('surfaces contract drift load errors and ignores stale responses', async () => {
      await mountAndLoadGql();

      component.onViewChange('contracts');
      fixture?.detectChanges();

      const firstReq = httpMock.expectOne('/api/workspaces/ws-1/graph/contracts');
      firstReq.flush({ error: 'Contract-Analyse fehlgeschlagen' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loadingContracts()).toBe(false);
      expect(component.contractError()).toBe('Contract-Analyse fehlgeschlagen');
      expect(getRoot().textContent).toContain('API-Contract-Drift konnte nicht geladen werden');
      expect(getRoot().textContent).toContain('Contract-Analyse fehlgeschlagen');

      const staleLoad = component.loadContractDrift('ws-1', '');
      const staleReq = httpMock.expectOne('/api/workspaces/ws-1/graph/contracts');
      const freshLoad = component.loadContractDrift('ws-1', '');
      const freshReq = httpMock.expectOne('/api/workspaces/ws-1/graph/contracts');

      freshReq.flush(makeContractReport({ healthGrade: 'A', coveragePercent: 98, methodMismatchCount: 0, methodMismatches: [] }));
      await freshLoad;

      staleReq.flush(makeContractReport({ healthGrade: 'F', coveragePercent: 10 }));
      await staleLoad;

      expect(component.contractError()).toBe('');
      expect(component.contractReport()?.healthGrade).toBe('A');
      expect(component.contractReport()?.coveragePercent).toBe(98);
    });
  });

  describe('AI task planner', () => {
    it('validates empty task/focus input, manages maxSteps, and deduplicates focus files', async () => {
      await mountAndLoadGql();
      await switchToViewAndFlush('planner');

      await component.runTaskPlanner();
      httpMock.expectNone('/api/workspaces/ws-1/graph/plan');
      expect(component.planError()).toBe(
        'Bitte gib eine Ticket-/Aufgabenbeschreibung oder mindestens eine Fokus-Datei an.',
      );

      component.onPlanMaxStepsChange(25);
      expect(component.planMaxSteps()).toBe(25);
      component.onPlanMaxStepsChange(0);
      component.onPlanMaxStepsChange(-3);
      component.onPlanMaxStepsChange('invalid');
      expect(component.planMaxSteps()).toBe(25);

      component.appendPlanFocusFile('file:a.go');
      component.appendPlanFocusFile('file:a.go');
      component.appendPlanFocusFile('file:b.go');
      expect(component.planFocusFiles()).toBe('file:a.go, file:b.go');
    });

    it('submits planner request with fallback task text, handles success and error states', async () => {
      await mountAndLoadGql({ layerId: 'backend' });
      await switchToViewAndFlush('planner', { layer: 'backend' });

      component.planFocusFiles.set('file:internal/api.go');
      component.planMaxSteps.set(16);

      const planPromise = component.runTaskPlanner();
      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/plan');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        task: 'Änderungen rund um file:internal/api.go',
        focusFiles: ['file:internal/api.go'],
        maxSteps: 16,
        layer: 'backend',
      });
      req.flush(makeTaskPlan());
      await planPromise;
      fixture?.detectChanges();

      expect(component.planningTask()).toBe(false);
      expect(component.planError()).toBe('');
      expect(component.taskPlan()?.steps).toHaveLength(2);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Umsetzungsplan berechnet: 2 Schritte · Risiko Hoch',
      );
      expect(getRoot().textContent).toContain('Berechneter Umsetzungsplan');

      component.planTask.set('Fehlerfall testen');
      const errPromise = component.runTaskPlanner();
      const errReq = httpMock.expectOne('/api/workspaces/ws-1/graph/plan');
      errReq.flush({ error: 'Planer überlastet' }, { status: 503, statusText: 'Service Unavailable' });
      await errPromise;
      fixture?.detectChanges();

      expect(component.planningTask()).toBe(false);
      expect(component.planError()).toBe('Planer überlastet');
      expect(toastMock.error).toHaveBeenCalledWith('Planer überlastet');
      expect(getRoot().textContent).toContain('Umsetzungsplan konnte nicht berechnet werden');
    });
  });

  describe('background intel and call-chain tracer', () => {
    it('loads background intel silently, runs deep sweep with toasts, and handles errors', async () => {
      await mountAndLoadGql();
      await switchToViewAndFlush('intel');

      expect(component.bgIntelReport()?.healthGrade).toBe('A');
      expect(toastMock.success).not.toHaveBeenCalled();
      expect(getRoot().textContent).toContain('Intel: A (1 Alerts)');

      component.triggerDeepSweep();
      const sweepReq = httpMock.expectOne('/api/workspaces/ws-1/graph/intel?refresh=true');
      expect(sweepReq.request.method).toBe('GET');
      sweepReq.flush(makeBgIntelReport({ sweepDurationMs: 310, healthGrade: 'B' }));
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.bgIntelReport()?.healthGrade).toBe('B');
      expect(toastMock.success).toHaveBeenCalledWith('Deep-Sweep abgeschlossen (310 ms): Note B');

      component.triggerDeepSweep();
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/graph/intel?refresh=true');
      failReq.flush({ error: 'Sweep abgebrochen' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loadingIntel()).toBe(false);
      expect(component.intelError()).toBe('Sweep abgebrochen');
      expect(toastMock.error).toHaveBeenCalledWith('Sweep abgebrochen');
      expect(getRoot().textContent).toContain('Hintergrund-Intelligenz konnte nicht geladen werden');

      // Silent load error updates intelError without raising a toast.
      toastMock.error.mockClear();
      const silentErrPromise = component.loadBackgroundIntel('ws-1', '', false);
      const silentFailReq = httpMock.expectOne('/api/workspaces/ws-1/graph/intel');
      silentFailReq.flush({ error: 'Cache leer' }, { status: 404, statusText: 'Not Found' });
      await silentErrPromise;

      expect(component.intelError()).toBe('Cache leer');
      expect(toastMock.error).not.toHaveBeenCalled();
    });

    it('validates endpoints, picks/swaps nodes, clamps maxPaths, and traces call-chains', async () => {
      await mountAndLoadGql();
      await switchToViewAndFlush('intel');

      await component.runCallChainTrace();
      httpMock.expectNone('/api/workspaces/ws-1/graph/callchain');
      expect(component.callChainError()).toBe(
        'Bitte gib sowohl einen Start-Knoten (from) als auch einen Ziel-Knoten (to) an.',
      );

      component.onCallChainMaxPathsChange(5);
      expect(component.callChainMaxPaths()).toBe(5);
      component.onCallChainMaxPathsChange(0);
      component.onCallChainMaxPathsChange(6);
      component.onCallChainMaxPathsChange('nan');
      expect(component.callChainMaxPaths()).toBe(5);

      component.pickCallChainEndpoint('file:start.go');
      component.pickCallChainEndpoint('file:end.go');
      component.pickCallChainEndpoint('file:start.go');
      expect(component.callChainFrom()).toBe('file:start.go');
      expect(component.callChainTo()).toBe('file:end.go');

      component.swapCallChainEndpoints();
      expect(component.callChainFrom()).toBe('file:end.go');
      expect(component.callChainTo()).toBe('file:start.go');

      const foundPromise = component.runCallChainTrace();
      const foundReq = httpMock.expectOne('/api/workspaces/ws-1/graph/callchain');
      expect(foundReq.request.method).toBe('POST');
      expect(foundReq.request.body).toEqual({
        from: 'file:end.go',
        to: 'file:start.go',
        maxPaths: 5,
        layer: undefined,
      });
      foundReq.flush(makeCallChainReport({ found: true, pathCount: 2 }));
      await foundPromise;
      fixture?.detectChanges();

      expect(component.tracingCallChain()).toBe(false);
      expect(component.callChainError()).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith('2 Call-Chain-Pfade gefunden');

      toastMock.success.mockClear();
      const notFoundPromise = component.runCallChainTrace();
      const notFoundReq = httpMock.expectOne('/api/workspaces/ws-1/graph/callchain');
      notFoundReq.flush(makeCallChainReport({ found: false, pathCount: 0, paths: [] }));
      await notFoundPromise;
      fixture?.detectChanges();

      expect(toastMock.success).not.toHaveBeenCalled();
      expect(getRoot().textContent).toContain('Keine Call-Chain zwischen Start und Ziel gefunden');

      const errPromise = component.runCallChainTrace();
      const errReq = httpMock.expectOne('/api/workspaces/ws-1/graph/callchain');
      errReq.flush({ error: 'Timeout bei Pfadsuche' }, { status: 504, statusText: 'Gateway Timeout' });
      await errPromise;
      fixture?.detectChanges();

      expect(component.tracingCallChain()).toBe(false);
      expect(component.callChainError()).toBe('Timeout bei Pfadsuche');
      expect(toastMock.error).toHaveBeenCalledWith('Timeout bei Pfadsuche');
      expect(getRoot().textContent).toContain('Call-Chain-Analyse fehlgeschlagen');
    });

    it('ignores stale call-chain responses when superseded by a newer trace', async () => {
      await mountAndLoadGql();
      await switchToViewAndFlush('intel');

      component.callChainFrom.set('file:a.go');
      component.callChainTo.set('file:b.go');

      const first = component.runCallChainTrace();
      const firstReq = httpMock.expectOne('/api/workspaces/ws-1/graph/callchain');

      component.callChainTo.set('file:c.go');
      const second = component.runCallChainTrace();
      const secondReq = httpMock.expectOne('/api/workspaces/ws-1/graph/callchain');

      secondReq.flush(makeCallChainReport({ to: 'file:c.go', pathCount: 3 }));
      await second;

      firstReq.flush({ error: 'Veralteter Trace' }, { status: 500, statusText: 'Server Error' });
      await first;

      expect(component.callChainError()).toBe('');
      expect(component.callChainReport()?.pathCount).toBe(3);
      expect(component.tracingCallChain()).toBe(false);
    });
  });

  describe('highlight, inspect, clipboard, and download outputs', () => {
    it('emits highlightNodes payloads accurately across GQL, contracts, planner, intel, and call-chains', async () => {
      await mountAndLoadGql();
      const highlights: GraphHighlightPayload[] = [];
      component.highlightNodes.subscribe((payload) => highlights.push(payload));

      component.highlightGqlMatches(makeGqlResult({ nodes: [] }));
      component.highlightGqlMatches(
        makeGqlResult({ nodes: [makeNode({ id: 'n1' }), makeNode({ id: 'n2' })] }),
      );
      expect(highlights.at(-1)).toEqual({ seeds: ['n1', 'n2'], affected: [] });

      component.highlightMethodMismatchNodes(makeContractReport({ methodMismatches: [] }));
      component.highlightMethodMismatchNodes(
        makeContractReport({
          methodMismatches: [
            makeContractLink({
              frontendFile: 'fe-a.ts',
              backendFile: 'be-a.go',
            }),
            makeContractLink({
              frontendFile: 'be-a.go',
              backendFile: undefined,
              route: '/api/x',
            }),
          ],
        }),
      );
      expect(highlights.at(-1)).toEqual({
        seeds: ['fe-a.ts', 'be-a.go'],
        affected: ['/api/x'],
      });

      component.highlightBrokenContractNodes(makeContractReport({ brokenCalls: [] }));
      component.highlightBrokenContractNodes(
        makeContractReport({
          brokenCalls: [
            makeContractLink({ frontendFile: 'fe-1.ts', route: '/r1' }),
            makeContractLink({ frontendFile: undefined, route: '/r2' }),
            makeContractLink({ frontendFile: 'fe-1.ts', route: '/r1' }),
          ],
        }),
      );
      expect(highlights.at(-1)).toEqual({ seeds: ['fe-1.ts', '/r2'], affected: [] });

      component.highlightPlanNodes(
        makeTaskPlan({
          steps: [],
          affectedRoutes: [],
          affectedTests: [],
          coChangeChecklist: [],
        }),
      );
      component.highlightPlanNodes(makeTaskPlan());
      expect(highlights.at(-1)).toEqual({
        seeds: ['file:internal/server/routes.go', 'frontend/src/app/features/export.component.ts'],
        affected: [
          'route:GET:/api/export',
          'file:internal/server/routes_test.go',
          'file:docs/API.md',
        ],
      });

      component.highlightAlertNodes(makeAlert({ nodes: [] }));
      component.highlightAlertNodes(makeAlert());
      expect(highlights.at(-1)).toEqual({
        seeds: ['file:internal/server/server.go', 'file:internal/runner/runner.go'],
        affected: [],
      });

      component.highlightUntestedHotspots(makeBgIntelReport({ untestedHotspots: [] }));
      component.highlightUntestedHotspots(makeBgIntelReport());
      expect(highlights.at(-1)).toEqual({ seeds: ['file:internal/hot.go'], affected: [] });

      component.highlightSingleCallChain(makeCallChainPath({ nodes: [] }));
      component.highlightSingleCallChain(
        makeCallChainPath({ nodes: [makeNode({ id: 'solo' })] }),
      );
      expect(highlights.at(-1)).toEqual({ seeds: ['solo'], affected: [] });

      component.highlightSingleCallChain(makeCallChainPath());
      expect(highlights.at(-1)).toEqual({
        seeds: ['file:a.go', 'file:c.go'],
        affected: ['file:b.go'],
      });

      component.highlightAllCallChains(
        makeCallChainReport({ fromNode: undefined, toNode: undefined, paths: [] }),
      );
      component.highlightAllCallChains(
        makeCallChainReport({
          pathCount: 2,
          paths: [
            makeCallChainPath(),
            makeCallChainPath({
              nodes: [
                makeNode({ id: 'file:a.go' }),
                makeNode({ id: 'file:d.go' }),
                makeNode({ id: 'file:c.go' }),
              ],
            }),
          ],
        }),
      );
      expect(highlights.at(-1)).toEqual({
        seeds: ['file:a.go', 'file:c.go'],
        affected: ['file:b.go', 'file:d.go'],
      });

      component.clearHighlights();
      expect(highlights.at(-1)).toEqual({ seeds: [], affected: [] });
      expect(highlights).toHaveLength(10);
    });

    it('emits inspectNode from direct calls and GQL table row clicks while ignoring empty IDs', async () => {
      await mountAndLoadGql({
        result: makeGqlResult({
          nodes: [makeNode({ id: 'file:internal/server/server.go' })],
        }),
      });

      const inspected: string[] = [];
      component.inspectNode.subscribe((nodeId) => inspected.push(nodeId));

      component.onInspectNode('');
      expect(inspected).toEqual([]);

      const row = getRoot().querySelector<HTMLTableRowElement>('tr.gv4-click-row');
      expect(row).not.toBeNull();
      row?.click();

      expect(inspected).toEqual(['file:internal/server/server.go']);
    });

    it('copies text with toast feedback and downloads text files cleanly', async () => {
      await mountAndLoadGql();

      const originalDescriptor = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
      const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined);
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: { writeText },
      });

      try {
        await component.copyText('', 'Leer');
        expect(writeText).not.toHaveBeenCalled();

        await component.copyText('plan-markdown', 'Umsetzungsplan');
        expect(writeText).toHaveBeenCalledWith('plan-markdown');
        expect(toastMock.success).toHaveBeenCalledWith(
          'Umsetzungsplan in die Zwischenablage kopiert',
        );

        writeText.mockRejectedValueOnce(new Error('denied'));
        await component.copyText('blocked', 'Befehl');
        expect(toastMock.error).toHaveBeenCalledWith('Befehl konnte nicht kopiert werden.');
      } finally {
        if (originalDescriptor) {
          Object.defineProperty(navigator, 'clipboard', originalDescriptor);
        } else {
          Reflect.deleteProperty(navigator, 'clipboard');
        }
      }

      toastMock.success.mockClear();
      const createObjectURL = vi.fn<(blob: Blob) => string>(() => 'blob:graph-v4');
      const revokeObjectURL = vi.fn<(url: string) => void>();
      vi.stubGlobal('URL', { createObjectURL, revokeObjectURL });

      const anchor = document.createElement('a');
      const clickSpy = vi.spyOn(anchor, 'click').mockImplementation(() => undefined);
      vi.spyOn(document, 'createElement').mockReturnValue(anchor);

      component.downloadText('', 'empty.md', 'text/markdown;charset=utf-8');
      expect(createObjectURL).not.toHaveBeenCalled();
      expect(toastMock.success).not.toHaveBeenCalled();

      component.downloadText('graph LR', 'chain.mmd', 'text/plain;charset=utf-8');
      expect(createObjectURL).toHaveBeenCalledTimes(1);
      expect(clickSpy).toHaveBeenCalledTimes(1);
      expect(revokeObjectURL).toHaveBeenCalledWith('blob:graph-v4');
      expect(toastMock.success).toHaveBeenCalledWith('Datei chain.mmd heruntergeladen');
    });
  });
});
