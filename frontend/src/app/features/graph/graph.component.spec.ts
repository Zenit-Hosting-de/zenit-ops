import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { ActivatedRoute, Router, provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type {
  APIConnectionMap,
  AgentBriefResponse,
  MultiProjectGraphSummary,
} from '../../core/graph-intel-api.service';
import type {
  ArchGuardReport,
  BusEvent,
  CodeGraphSummary,
  ContextPressure,
  FederatedGraphSummary,
  GQLPreset,
  GQLResult,
  GraphAnalytics,
  GraphEdge,
  GraphNode,
  GraphNodeExplain,
  GraphPathResult,
  GraphQueryResult,
  GraphWatcherStatus,
  HandoffRecord,
  Job,
  LayerConfig,
  ModelOption,
  ProviderStatus,
  RepoAuditResult,
  RepoOptimizeResult,
  Workspace,
  WorkspaceRuntimeState,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { DEFAULT_GQL_QUERY } from './graph-v4-intel.util';
import { GraphComponent } from './graph.component';

interface MockToast {
  readonly info: ReturnType<typeof vi.fn<ZToast['info']>>;
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

interface InitialFlushOptions {
  readonly graph?: CodeGraphSummary | null;
  readonly graphStatus?: number;
  readonly graphError?: string;
  readonly watcher?: GraphWatcherStatus;
  readonly watcherStatus?: number;
  readonly audit?: RepoAuditResult;
  readonly pressure?: ContextPressure;
  readonly handoffs?: HandoffRecord[];
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'backend',
    name: 'Backend API',
    role: 'backend',
    path: 'services/api',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 3,
    ...overrides,
  };
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: `/repos/${id}`,
    group: 'platform',
    defaultProvider: 'claude',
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

function makeNode(overrides: Partial<GraphNode> & Pick<GraphNode, 'id'>): GraphNode {
  return {
    label: overrides.id,
    kind: 'file',
    subsystem: 'core',
    inDegree: 1,
    outDegree: 1,
    degree: 2,
    pageRank: 0.25,
    ...overrides,
  };
}

function makeEdge(
  from: string,
  to: string,
  overrides: Partial<GraphEdge> = {},
): GraphEdge {
  return {
    from,
    to,
    relation: 'IMPORTS',
    confidence: 'EXTRACTED',
    ...overrides,
  };
}

function makeAnalytics(overrides: Partial<GraphAnalytics> = {}): GraphAnalytics {
  return {
    healthScore: 88,
    healthGrade: 'A',
    cycleCount: 0,
    cycles: [],
    subsystems: [],
    orphans: [],
    topPageRank: [],
    hotspots: [],
    coChanges: [],
    findings: [],
    testCoverageHint: 76,
    computedAt: '2026-12-27T12:00:00Z',
    ...overrides,
  };
}

function makeGraph(overrides: Partial<CodeGraphSummary> = {}): CodeGraphSummary {
  const alpha = makeNode({
    id: 'internal/server/server.go',
    label: 'server.go',
    kind: 'file',
    language: 'go',
    file: 'internal/server/server.go',
    line: 12,
    subsystem: 'server',
    inDegree: 4,
    outDegree: 3,
    degree: 7,
    symbols: ['NewServer', 'Start'],
  });
  const beta = makeNode({
    id: 'frontend/src/app/core/api.service.ts',
    label: 'api.service.ts',
    kind: 'file',
    language: 'typescript',
    file: 'frontend/src/app/core/api.service.ts',
    line: 20,
    subsystem: 'core',
    inDegree: 2,
    outDegree: 1,
    degree: 3,
    symbols: ['ApiService'],
  });
  const edge = makeEdge(beta.id, alpha.id, {
    relation: 'ROUTES_TO',
    confidence: 'EXTRACTED',
  });
  return {
    rootPath: '/repos/ws-1',
    generatedAt: '2026-12-27T12:00:00Z',
    fileCount: 2,
    nodeCount: 2,
    edgeCount: 1,
    subsystemCount: 2,
    languages: { go: 10, typescript: 8 },
    subsystems: [
      {
        name: 'server',
        nodeCount: 1,
        edgeCount: 1,
        topNodes: [alpha.id],
      },
      {
        name: 'core',
        nodeCount: 1,
        edgeCount: 1,
        topNodes: [beta.id],
      },
    ],
    godNodes: [alpha],
    nodes: [alpha, beta],
    edges: [edge],
    estimatedTokenSavings: '84%',
    buildStats: {
      durationMs: 42,
      incremental: true,
      cacheHits: 8,
      cacheMisses: 2,
      cacheHitRate: 80,
      workersUsed: 4,
      engineVersion: 'v2',
    },
    analytics: makeAnalytics(),
    ...overrides,
  };
}

function makeWatcherStatus(overrides: Partial<GraphWatcherStatus> = {}): GraphWatcherStatus {
  return {
    running: true,
    enabled: true,
    watchedRepos: 2,
    pollIntervalSec: 5,
    totalAutoBuilds: 7,
    lastRebuildMs: 55,
    cacheHitRate: 72,
    ...overrides,
  };
}

function makeAudit(overrides: Partial<RepoAuditResult> = {}): RepoAuditResult {
  return {
    workspaceId: 'ws-1',
    repoPath: '/repos/ws-1',
    score: 85,
    grade: 'A',
    checks: [
      {
        id: 'chk-graph',
        title: 'Knowledge Graph vorhanden',
        category: 'graph',
        passed: true,
        weight: 50,
        detail: 'Graph ist aktuell.',
      },
      {
        id: 'chk-hook',
        title: 'Git-Hook installiert',
        category: 'hooks',
        passed: false,
        weight: 50,
        detail: 'Post-commit Hook fehlt.',
      },
    ],
    graphifyInstalled: false,
    graphExists: true,
    graphAgeHours: 0.5,
    recommendations: ['Post-commit Hook aktivieren'],
    ...overrides,
  };
}

function makePressure(overrides: Partial<ContextPressure> = {}): ContextPressure {
  return {
    workspaceId: 'ws-1',
    model: 'claude-sonnet-4',
    contextWindow: 200000,
    estimatedTokens: 60000,
    percentUsed: 30,
    level: 'healthy',
    recommendHandoff: false,
    message: 'Kontext-Fenster im grünen Bereich.',
    recentJobCount: 3,
    ...overrides,
  };
}

function makeHandoff(overrides: Partial<HandoffRecord> = {}): HandoffRecord {
  return {
    id: 'ho-1',
    workspaceId: 'ws-1',
    title: 'Auth Refactor Stand',
    trigger: 'manual',
    branch: 'main',
    summary: 'Auth-Flow auf neue Tickets umgestellt.',
    changedFiles: ['internal/server/auth.go'],
    openTasks: ['Tests erweitern'],
    keyDecisions: ['HttpOnly Cookies beibehalten'],
    graphHighlights: ['server.go'],
    nextSteps: ['Unit-Tests ausführen'],
    resumePrompt: 'Setze den Auth-Refactor fort.',
    markdown: '## Handoff\nAuth-Refactor abgeschlossen.',
    tokenEstimate: 320,
    savedTokensEstimate: 45000,
    createdAt: '2026-12-27T11:00:00Z',
    ...overrides,
  };
}

function makeExplain(overrides: Partial<GraphNodeExplain> = {}): GraphNodeExplain {
  const node = makeNode({
    id: 'internal/server/server.go',
    label: 'server.go',
    kind: 'file',
    language: 'go',
    file: 'internal/server/server.go',
    line: 12,
    subsystem: 'server',
    inDegree: 1,
    outDegree: 1,
    degree: 2,
    symbols: ['NewServer', 'Start'],
  });
  const caller = makeNode({
    id: 'cmd/zenit-ops/main.go',
    label: 'main.go',
    subsystem: 'cli',
  });
  const target = makeNode({
    id: 'internal/config/config.go',
    label: 'config.go',
    subsystem: 'config',
  });
  return {
    node,
    incoming: [makeEdge(caller.id, node.id, { relation: 'CALLS', confidence: 'EXTRACTED' })],
    outgoing: [makeEdge(node.id, target.id, { relation: 'IMPORTS', confidence: 'INFERRED' })],
    neighbors: [caller, target],
    ...overrides,
  };
}

function makeAgentBrief(overrides: Partial<AgentBriefResponse> = {}): AgentBriefResponse {
  return {
    rootPath: '/repos/ws-1',
    generatedAt: '2026-12-27T12:05:00Z',
    totalFiles: 2,
    totalNodes: 2,
    totalEdges: 1,
    healthScore: 90,
    healthGrade: 'A',
    modularity: 0.48,
    contractCoverage: 95,
    cycleCount: 0,
    estimatedTokens: 640,
    topGodNodes: ['internal/server/server.go'],
    keySubsystems: ['server', 'core'],
    activeWarnings: ['1 Warnung offen'],
    briefMarkdown: '## Agent Brief\nKompakte Übersicht.',
    summary: 'Gesunde Architektur.',
    ...overrides,
  };
}

function makeFederatedGraph(
  overrides: Partial<FederatedGraphSummary> = {},
): FederatedGraphSummary {
  const unified = makeGraph({
    nodeCount: 4,
    edgeCount: 3,
    rootPath: 'federated://ws-1',
  });
  return {
    workspaceId: 'ws-1',
    workspaceName: 'Zenit Ops',
    generatedAt: '2026-12-27T12:10:00Z',
    layerCount: 2,
    totalFiles: 4,
    totalNodes: 4,
    totalEdges: 3,
    crossLayerLinks: [
      {
        fromLayer: 'frontend',
        fromNode: 'frontend/src/app/core/api.service.ts',
        toLayer: 'backend',
        toNode: 'internal/server/server.go',
        relation: 'ROUTES_TO',
        route: '/api/health',
      },
    ],
    layers: [
      makeGraph({ layerId: 'backend', layerName: 'Backend API' }),
      makeGraph({ layerId: 'frontend', layerName: 'Frontend App' }),
    ],
    unified,
    ...overrides,
  };
}

function makeApiConnectionMap(): APIConnectionMap {
  return {
    summary: {
      totalEndpoints: 0,
      totalBackendRoutes: 0,
      totalFrontendCalls: 0,
      matchedCount: 0,
      methodMismatchCount: 0,
      brokenCallCount: 0,
      unusedRouteCount: 0,
      crossRepoConnections: 0,
      coveragePercent: 100,
      healthGrade: 'A',
      groups: [],
      summary: 'Keine API-Endpunkte erkannt.',
    },
    endpoints: [],
    graphNodes: [],
    graphEdges: [],
  };
}

function makeMultiProjectSummary(workspaceId = 'ws-1'): MultiProjectGraphSummary {
  return {
    workspaceId,
    workspaceName: 'Zenit Ops',
    generatedAt: '2026-12-27T12:00:00Z',
    layerCount: 1,
    totalFiles: 2,
    totalNodes: 2,
    totalEdges: 1,
    crossLayerLinks: [],
    projectMatrix: [],
    layers: [makeGraph()],
  };
}

function makeArchGuardReport(): ArchGuardReport {
  return {
    source: 'smart_defaults',
    configPath: '.agent/arch-rules.json',
    complianceScore: 100,
    grade: 'A',
    passed: true,
    totalRules: 0,
    passedRules: 0,
    failedRules: 0,
    criticalCount: 0,
    warningCount: 0,
    rules: [],
    violations: [],
    summary: 'Alle Regeln erfüllt.',
    checkedAt: '2026-12-27T12:00:00Z',
  };
}

function makeGqlResponse(): { result: GQLResult; presets: GQLPreset[] } {
  return {
    result: {
      query: DEFAULT_GQL_QUERY,
      parsedTerms: ['kind:file'],
      sortBy: 'pagerank',
      totalMatch: 0,
      durationUs: 120,
      nodes: [],
      edges: [],
      summary: '0 Treffer',
    },
    presets: [],
  };
}

function makeProvider(
  id: string,
  name: string,
  models: ModelOption[],
  found = true,
): ProviderStatus {
  return {
    id,
    name,
    binary: id,
    found,
    flags: [],
    models,
  };
}

function makeBusEvent(overrides: Partial<BusEvent> = {}): BusEvent {
  return {
    id: 'ev-1',
    timestamp: '2026-12-27T12:01:00Z',
    workspaceId: 'ws-1',
    provider: 'claude',
    agentName: 'graph-watcher',
    type: 'metric',
    message: 'Code-Graph aktualisiert',
    data: { rebuildMs: 38, graphRebuilt: true },
    ...overrides,
  };
}

function makeJob(overrides: Partial<Job> = {}): Job {
  return {
    id: 'job-1',
    workspaceId: 'ws-1',
    workspacePath: '/repos/ws-1',
    provider: 'claude',
    agentName: 'orchestrator',
    mode: 'auto',
    prompt: 'Continue work',
    status: 'QUEUED',
    createdAt: '2026-12-27T12:15:00Z',
    ...overrides,
  };
}

function makeRuntime(workspaceId = 'ws-1'): WorkspaceRuntimeState {
  return {
    workspaceId,
    status: 'RUNNING',
    queue: [],
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('GraphComponent', () => {
  let fixture: ComponentFixture<GraphComponent> | undefined;
  let component: GraphComponent;
  let state: WorkstationStateService;
  let httpMock: HttpTestingController;
  let router: Router;
  let route: ActivatedRoute;
  let mockToast: MockToast;
  let originalClipboard: PropertyDescriptor | undefined;
  let originalExecCommand: PropertyDescriptor | undefined;

  const getRoot = (): HTMLElement => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return fixture.nativeElement as HTMLElement;
  };

  const normalizedText = (el: Element | null | undefined): string =>
    (el?.textContent ?? '').replace(/\u00a0/g, ' ').replace(/\s+/g, ' ').trim();

  const findButtonContaining = (label: string): HTMLButtonElement => {
    const btn = Array.from(getRoot().querySelectorAll<HTMLButtonElement>('button')).find((el) =>
      normalizedText(el).includes(label),
    );
    if (!btn) {
      throw new Error(`Button containing "${label}" not found`);
    }
    return btn;
  };

  const getGroupButtons = (): HTMLButtonElement[] =>
    Array.from(getRoot().querySelectorAll<HTMLButtonElement>('z-segment button'));

  const getSubTabButtons = (): HTMLButtonElement[] =>
    Array.from(getRoot().querySelectorAll<HTMLButtonElement>('[role="tablist"] button[role="tab"]'));

  const flushInitialRequests = (
    workspaceId: string,
    opts: InitialFlushOptions = {},
  ): void => {
    const graphReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/graph`);
    expect(graphReq.request.method).toBe('GET');
    if (opts.graphStatus && opts.graphStatus >= 400) {
      graphReq.flush(
        { error: opts.graphError ?? 'Graph-Fehler' },
        { status: opts.graphStatus, statusText: 'Error' },
      );
    } else {
      graphReq.flush(opts.graph === undefined ? makeGraph() : opts.graph);
    }

    const watcherReq = httpMock.expectOne('/api/graph/watcher/status');
    expect(watcherReq.request.method).toBe('GET');
    if (opts.watcherStatus && opts.watcherStatus >= 400) {
      watcherReq.flush({ error: 'Offline' }, { status: opts.watcherStatus, statusText: 'Error' });
    } else {
      watcherReq.flush(opts.watcher ?? makeWatcherStatus());
    }

    const auditReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/repo/audit`);
    expect(auditReq.request.method).toBe('GET');
    auditReq.flush(opts.audit ?? makeAudit({ workspaceId }));

    const pressureReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/context/pressure`);
    expect(pressureReq.request.method).toBe('GET');
    pressureReq.flush(opts.pressure ?? makePressure({ workspaceId }));

    const handoffsReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/handoffs`);
    expect(handoffsReq.request.method).toBe('GET');
    handoffsReq.flush({ handoffs: opts.handoffs ?? [] });
  };

  const mountWithWorkspace = async (
    workspace: Workspace = makeWorkspace(),
    opts: InitialFlushOptions = {},
    extraWorkspaces: Workspace[] = [],
  ): Promise<void> => {
    state.workspaces.set([workspace, ...extraWorkspaces]);
    state.selectedWorkspaceId.set(workspace.id);
    fixture = TestBed.createComponent(GraphComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();

    flushInitialRequests(workspace.id, opts);
    await flushMicrotasks();
    fixture.detectChanges();
  };

  const setInputValue = (selector: string, value: string): HTMLInputElement => {
    const input = getRoot().querySelector<HTMLInputElement>(selector);
    if (!input) {
      throw new Error(`Input "${selector}" not found`);
    }
    input.value = value;
    input.dispatchEvent(new Event('input', { bubbles: true }));
    return input;
  };

  beforeEach(async () => {
    localStorage.clear();
    originalClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
    originalExecCommand = Object.getOwnPropertyDescriptor(document, 'execCommand');

    mockToast = {
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 1),
      warning: vi.fn<ZToast['warning']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [GraphComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ZToast, useValue: mockToast },
      ],
    }).compileComponents();

    state = TestBed.inject(WorkstationStateService);
    httpMock = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
    route = TestBed.inject(ActivatedRoute);
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = undefined;
    httpMock.verify();

    if (originalClipboard) {
      Object.defineProperty(navigator, 'clipboard', originalClipboard);
    } else {
      Object.defineProperty(navigator, 'clipboard', {
        value: undefined,
        configurable: true,
      });
    }

    if (originalExecCommand) {
      Object.defineProperty(document, 'execCommand', originalExecCommand);
    } else {
      Reflect.deleteProperty(document, 'execCommand');
    }

    vi.useRealTimers();
    vi.restoreAllMocks();
    localStorage.clear();
  });

  describe('empty / no-workspace state', () => {
    it('renders empty state without HTTP requests when no workspace is selected', () => {
      fixture = TestBed.createComponent(GraphComponent);
      component = fixture.componentInstance;
      fixture.detectChanges();

      expect(component.state.selectedWorkspace()).toBeNull();
      expect(component.activeScopeLabel()).toBe('');
      expect(component.headerSubtitle()).toBe(
        'Code Knowledge Graph, API-Verbindungen, Multi-Projekt-Analyse, Guardrails, GQL & Handoffs',
      );
      expect(getRoot().querySelector('z-empty-state')).not.toBeNull();
      expect(normalizedText(getRoot())).toContain('Kein Projekt ausgewählt');
      const setupLink = getRoot().querySelector<HTMLAnchorElement>('a[href="/setup"]');
      expect(setupLink).not.toBeNull();
      expect(normalizedText(setupLink)).toContain('Projekt einrichten');
      expect(getRoot().querySelector('app-graph-canvas')).toBeNull();
      httpMock.expectNone((req) => req.url.startsWith('/api/'));
    });

    it('clears loaded workspace state when selected workspace is removed', async () => {
      await mountWithWorkspace(makeWorkspace());
      expect(component.graph()).not.toBeNull();
      expect(component.audit()).not.toBeNull();

      state.workspaces.set([]);
      fixture?.detectChanges();

      expect(component.graph()).toBeNull();
      expect(component.audit()).toBeNull();
      expect(component.pressure()).toBeNull();
      expect(component.handoffs()).toEqual([]);
      expect(component.selectedLayer()).toBe('');
      expect(component.liveSyncState()).toBe('idle');
      expect(component.federatedOpen()).toBe(false);
      expect(normalizedText(getRoot())).toContain('Kein Projekt ausgewählt');
    });
  });

  describe('graph load, build, error, layer, and workspace transitions', () => {
    it('loads initial workspace data and renders overview metrics, canvas, watcher badges, hubs, and subsystems', async () => {
      const pressure = makePressure({
        level: 'critical',
        percentUsed: 92.4,
        recommendHandoff: true,
        message: 'Kontext fast voll.',
      });
      await mountWithWorkspace(makeWorkspace(), { pressure });

      expect(component.loadingGraph()).toBe(false);
      expect(component.graphError()).toBe('');
      expect(component.isWatcherActive()).toBe(true);
      expect(component.displayCacheHitRate()).toBe(80);
      expect(component.displayBuildDurationMs()).toBe(42);
      expect(getRoot().querySelector('app-graph-canvas')).not.toBeNull();

      const text = normalizedText(getRoot());
      expect(text).toContain('Zenit Ops');
      expect(text).toContain('Live-Watcher aktiv');
      expect(text).toContain('Cache-Hit: 80 %');
      expect(text).toContain('Build: 42 ms · Inkrementell');
      expect(text).toContain('Architektur: A (88/100)');
      expect(text).toContain('2 Repos überwacht · 7 Auto-Builds');
      expect(text).toContain('AI-Readiness: 85 % (Note A)');
      expect(text).toContain('Kontext: 92,4 % · Kritisch');
      expect(text).toContain('Kontext-Fenster stark ausgelastet');
      expect(text).toContain('go: 10');
      expect(text).toContain('typescript: 8');
      expect(text).toContain('84%');
      expect(text).toContain('server.go');
      expect(text).toContain('Subsysteme & Modul-Cluster');

      const alert = getRoot().querySelector('z-alert[role="alert"]');
      expect(alert).not.toBeNull();
    });

    it('treats HTTP 404 on loadGraph as an empty graph without showing an error alert', async () => {
      await mountWithWorkspace(makeWorkspace(), {
        graphStatus: 404,
        graphError: 'Not found',
      });

      expect(component.graph()).toBeNull();
      expect(component.graphError()).toBe('');
      expect(component.loadingGraph()).toBe(false);
      expect(getRoot().querySelector('z-alert[role="alert"]')).toBeNull();
      expect(normalizedText(getRoot())).toContain('Kein Knowledge Graph vorhanden');
      expect(normalizedText(getRoot())).toContain('Graph jetzt bauen');
    });

    it('shows danger alert on non-404 load failure and recovers when buildGraph succeeds', async () => {
      await mountWithWorkspace(makeWorkspace(), {
        graphStatus: 500,
        graphError: 'Parser abgestürzt',
      });

      expect(component.graph()).toBeNull();
      expect(component.graphError()).toBe('Parser abgestürzt');
      expect(normalizedText(getRoot())).toContain('Code Knowledge Graph konnte nicht geladen werden');
      expect(normalizedText(getRoot())).toContain('Parser abgestürzt');

      const initialRevision = component.graphRevision();
      findButtonContaining('Graph neu bauen').click();
      fixture?.detectChanges();

      const buildReq = httpMock.expectOne('/api/workspaces/ws-1/graph/build');
      expect(buildReq.request.method).toBe('POST');
      expect(buildReq.request.body).toEqual({ layer: '' });
      const builtGraph = makeGraph({ nodeCount: 12, edgeCount: 19 });
      buildReq.flush(builtGraph);
      await flushMicrotasks();

      const auditReq = httpMock.expectOne('/api/workspaces/ws-1/repo/audit');
      auditReq.flush(makeAudit({ score: 96, grade: 'A' }));
      const watcherReq = httpMock.expectOne('/api/graph/watcher/status');
      watcherReq.flush(makeWatcherStatus());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.graph()).toEqual(builtGraph);
      expect(component.graphError()).toBe('');
      expect(component.graphRevision()).toBe(initialRevision + 1);
      expect(mockToast.success).toHaveBeenCalledWith(
        'Knowledge Graph gebaut (12 Knoten, 19 Kanten)',
      );
      expect(getRoot().querySelector('app-graph-canvas')).not.toBeNull();
    });

    it('surfaces buildGraph error in alert and toast without crashing', async () => {
      await mountWithWorkspace(makeWorkspace());

      findButtonContaining('Neu indizieren').click();
      fixture?.detectChanges();

      const buildReq = httpMock.expectOne('/api/workspaces/ws-1/graph/build');
      buildReq.flush(
        { error: 'Build fehlgeschlagen' },
        { status: 500, statusText: 'Server Error' },
      );
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.buildingGraph()).toBe(false);
      expect(component.graphError()).toBe('Build fehlgeschlagen');
      expect(mockToast.error).toHaveBeenCalledWith('Build fehlgeschlagen');
    });

    it('ignores stale loadGraph response when a newer layer load finishes first', async () => {
      const ws = makeWorkspace({
        layers: [
          makeLayer({ id: 'backend', name: 'Backend' }),
          makeLayer({ id: 'frontend', name: 'Frontend', role: 'frontend', path: 'frontend' }),
        ],
      });
      await mountWithWorkspace(ws);

      const firstLoad = component.loadGraph();
      const staleReq = httpMock.expectOne('/api/workspaces/ws-1/graph');

      await fixture?.whenStable();
      const layerSelect = getRoot().querySelector<HTMLSelectElement>(
        'select[aria-label="Repo oder Layer auswählen"]',
      );
      if (!layerSelect) {
        throw new Error('Layer select not found');
      }
      layerSelect.value = 'frontend';
      layerSelect.dispatchEvent(new Event('change'));
      fixture?.detectChanges();

      const latestGraphReq = httpMock.expectOne('/api/workspaces/ws-1/graph?layer=frontend');
      const latestAuditReq = httpMock.expectOne('/api/workspaces/ws-1/repo/audit?layer=frontend');
      const frontendGraph = makeGraph({ layerId: 'frontend', nodeCount: 99 });
      latestGraphReq.flush(frontendGraph);
      latestAuditReq.flush(makeAudit({ layerId: 'frontend', score: 91 }));
      await flushMicrotasks();

      staleReq.flush({ error: 'Alter Fehler' }, { status: 500, statusText: 'Error' });
      await firstLoad;
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.selectedLayer()).toBe('frontend');
      expect(component.activeScopeLabel()).toBe('Zenit Ops / Frontend');
      expect(component.graph()).toEqual(frontendGraph);
      expect(component.graphError()).toBe('');
    });

    it('reloads all endpoints and resets sub-views when workspace changes', async () => {
      const ws1 = makeWorkspace({ id: 'ws-1', name: 'Alpha Repo' });
      const ws2 = makeWorkspace({ id: 'ws-2', name: 'Beta Repo' });
      await mountWithWorkspace(ws1, {}, [ws2]);

      component.selectedNodeId.set('internal/server/server.go');
      component.queryError.set('alt');

      state.selectedWorkspaceId.set('ws-2');
      fixture?.detectChanges();

      flushInitialRequests('ws-2', {
        graph: makeGraph({ rootPath: '/repos/ws-2', nodeCount: 5 }),
      });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.selectedNodeId()).toBe('');
      expect(component.queryError()).toBe('');
      expect(component.graph()?.rootPath).toBe('/repos/ws-2');
      expect(normalizedText(getRoot())).toContain('Beta Repo');
    });
  });

  describe('watcher, live events, and federated panel', () => {
    it('toggles watcher, handles sync, and displays watcher warning alerts', async () => {
      await mountWithWorkspace(makeWorkspace(), {
        watcher: makeWatcherStatus({ enabled: true, running: true, lastError: 'FS-Limit erreicht' }),
      });

      expect(normalizedText(getRoot())).toContain('Live-Watcher Hinweis');
      expect(normalizedText(getRoot())).toContain('FS-Limit erreicht');

      findButtonContaining('Watcher Aus').click();
      fixture?.detectChanges();
      const toggleReq = httpMock.expectOne('/api/graph/watcher/toggle');
      expect(toggleReq.request.method).toBe('POST');
      expect(toggleReq.request.body).toEqual({ enabled: false });
      toggleReq.flush(makeWatcherStatus({ enabled: false, running: false }));
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.isWatcherActive()).toBe(false);
      expect(mockToast.success).toHaveBeenCalledWith('Live-Background-Watcher pausiert');

      findButtonContaining('Jetzt synchronisieren').click();
      fixture?.detectChanges();
      const syncReq = httpMock.expectOne('/api/workspaces/ws-1/graph/watcher/sync');
      expect(syncReq.request.method).toBe('POST');
      syncReq.flush({
        status: makeWatcherStatus({ enabled: true, running: true }),
        graph: makeGraph({
          buildStats: {
            durationMs: 18,
            incremental: true,
            cacheHits: 9,
            cacheMisses: 1,
            cacheHitRate: 90,
            workersUsed: 4,
            engineVersion: 'v2',
          },
        }),
      });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.isWatcherActive()).toBe(true);
      expect(mockToast.success).toHaveBeenCalledWith(
        'Graph erfolgreich synchronisiert (18 ms · Cache-Hit 90 %)',
      );
    });

    it('debounces live watcher bus events into a single graph and watcher refresh', async () => {
      vi.useFakeTimers();
      state.eventsByWorkspace.set({
        'ws-1': [makeBusEvent({ id: 'seed-ev' })],
      });
      await mountWithWorkspace(makeWorkspace());
      expect(component.liveSyncState()).toBe('idle');
      const startRevision = component.graphRevision();

      state.eventsByWorkspace.set({
        'ws-1': [makeBusEvent({ id: 'seed-ev' }), makeBusEvent({ id: 'live-ev-2' })],
      });
      fixture?.detectChanges();

      expect(component.liveSyncState()).toBe('pending');
      expect(normalizedText(getRoot())).toContain('Live-Update empfangen');

      await vi.advanceTimersByTimeAsync(850);
      const graphReq = httpMock.expectOne('/api/workspaces/ws-1/graph');
      graphReq.flush(makeGraph({ generatedAt: '2026-12-27T12:02:00Z' }));
      const watcherReq = httpMock.expectOne('/api/graph/watcher/status');
      watcherReq.flush(makeWatcherStatus());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.liveSyncState()).toBe('synced');
      expect(component.graphRevision()).toBe(startRevision + 1);
      expect(normalizedText(getRoot())).toContain('Live synchronisiert');

      await vi.advanceTimersByTimeAsync(6000);
      fixture?.detectChanges();
      expect(component.liveSyncState()).toBe('idle');
    });

    it('opens federated panel for multi-layer workspaces, toggles unified canvas, and focuses a layer', async () => {
      const ws = makeWorkspace({
        layers: [
          makeLayer({ id: 'backend', name: 'Backend API' }),
          makeLayer({ id: 'frontend', name: 'Frontend App', role: 'frontend', path: 'frontend' }),
        ],
      });
      await mountWithWorkspace(ws);

      findButtonContaining('Solution-Layer (2)').click();
      fixture?.detectChanges();

      const fedReq = httpMock.expectOne('/api/workspaces/ws-1/graph/federated');
      expect(fedReq.request.method).toBe('GET');
      const fed = makeFederatedGraph();
      fedReq.flush(fed);
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.federatedOpen()).toBe(true);
      expect(getRoot().querySelector('app-graph-main-federated-panel')).not.toBeNull();
      expect(normalizedText(getRoot())).toContain('Federated Multi-Repo Graph');

      findButtonContaining('Im Canvas anzeigen').click();
      fixture?.detectChanges();
      expect(component.useUnifiedCanvas()).toBe(true);
      expect(component.activeCanvasGraph()).toEqual(fed.unified);
      expect(normalizedText(getRoot())).toContain('Federated Unified');

      component.focusFederatedLayer('backend');
      fixture?.detectChanges();
      const layerGraphReq = httpMock.expectOne('/api/workspaces/ws-1/graph?layer=backend');
      const layerAuditReq = httpMock.expectOne('/api/workspaces/ws-1/repo/audit?layer=backend');
      layerGraphReq.flush(makeGraph({ layerId: 'backend' }));
      layerAuditReq.flush(makeAudit({ layerId: 'backend' }));
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.useUnifiedCanvas()).toBe(false);
      expect(component.selectedLayer()).toBe('backend');

      component.closeFederatedView();
      fixture?.detectChanges();
      expect(component.federatedOpen()).toBe(false);
      expect(getRoot().querySelector('app-graph-main-federated-panel')).toBeNull();
    });
  });

  describe('tab switching, query-param deep links, and keyboard navigation', () => {
    it('switches across primary groups and sub-tabs while flushing every mounted child request', async () => {
      const navigateSpy = vi.spyOn(router, 'navigate').mockResolvedValue(true);
      await mountWithWorkspace(makeWorkspace());

      const groups = getGroupButtons();
      expect(groups.length).toBe(4);

      // Switch to API sub-tab inside explore
      const exploreTabs = getSubTabButtons();
      expect(exploreTabs.length).toBe(3);
      exploreTabs[1].click();
      fixture?.detectChanges();

      expect(component.activeTab()).toBe('api');
      expect(navigateSpy).toHaveBeenCalledWith([], {
        relativeTo: route,
        queryParams: { tab: 'api' },
        queryParamsHandling: 'merge',
        replaceUrl: true,
      });
      const apiReq = httpMock.expectOne('/api/workspaces/ws-1/graph/api-connections');
      apiReq.flush(makeApiConnectionMap());
      await flushMicrotasks();
      fixture?.detectChanges();
      expect(getRoot().querySelector('app-graph-api-connections')).not.toBeNull();

      // Switch to Multi-Projekt sub-tab
      exploreTabs[2].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('multi-project');
      const mpReq = httpMock.expectOne('/api/graph/multi-project');
      expect(mpReq.request.method).toBe('POST');
      expect(mpReq.request.body).toEqual({ workspaceIds: ['ws-1'] });
      mpReq.flush(makeMultiProjectSummary('ws-1'));
      await flushMicrotasks();
      fixture?.detectChanges();
      expect(getRoot().querySelector('app-graph-multi-project')).not.toBeNull();

      // Switch to Analyse group -> mounts analytics
      groups[1].click();
      fixture?.detectChanges();
      expect(component.activeGroup()).toBe('analyze');
      expect(component.activeTab()).toBe('analytics');
      const analyticsReq = httpMock.expectOne('/api/workspaces/ws-1/graph/analytics');
      analyticsReq.flush(makeAnalytics());
      await flushMicrotasks();
      fixture?.detectChanges();
      expect(getRoot().querySelector('app-graph-analytics')).not.toBeNull();

      // Switch to Guardrails sub-tab -> mounts v3 studio
      const analyzeTabs = getSubTabButtons();
      expect(analyzeTabs.length).toBe(4);
      analyzeTabs[1].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('guardrails');
      const guardReq = httpMock.expectOne('/api/workspaces/ws-1/graph/arch-guard');
      guardReq.flush(makeArchGuardReport());
      await flushMicrotasks();
      fixture?.detectChanges();
      expect(getRoot().querySelector('app-graph-v3-studio')).not.toBeNull();

      // Switch to Intel sub-tab -> mounts v4 intel
      analyzeTabs[2].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('intel');
      const gqlReq = httpMock.expectOne('/api/workspaces/ws-1/graph/gql');
      expect(gqlReq.request.method).toBe('POST');
      gqlReq.flush(makeGqlResponse());
      await flushMicrotasks();
      fixture?.detectChanges();
      expect(getRoot().querySelector('app-graph-v4-intel')).not.toBeNull();

      // Switch to Lab sub-tab -> no eager HTTP request
      analyzeTabs[3].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('lab');
      expect(getRoot().querySelector('app-graph-v5-lab')).not.toBeNull();

      // Switch to Optimizer and Handoff groups
      groups[2].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('optimizer');
      expect(getRoot().querySelector('app-graph-main-optimizer-tab')).not.toBeNull();

      groups[3].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('handoff');
      expect(getRoot().querySelector('app-graph-main-handoff-tab')).not.toBeNull();

      // Returning to explore restores remembered last sub-tab ('multi-project')
      groups[0].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('multi-project');
      const mpReqAgain = httpMock.expectOne('/api/graph/multi-project');
      mpReqAgain.flush(makeMultiProjectSummary('ws-1'));
      await flushMicrotasks();
      fixture?.detectChanges();

      // Returning to analyze restores remembered last sub-tab ('lab')
      groups[1].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('lab');
    });

    it('supports keyboard navigation across sub-tabs and ignores unrelated keys', async () => {
      vi.spyOn(router, 'navigate').mockResolvedValue(true);
      await mountWithWorkspace(makeWorkspace());

      const tabs = getSubTabButtons();
      tabs[0].dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true }));
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('api');
      httpMock.expectOne('/api/workspaces/ws-1/graph/api-connections').flush(makeApiConnectionMap());
      await flushMicrotasks();

      const afterRight = getSubTabButtons();
      afterRight[1].dispatchEvent(new KeyboardEvent('keydown', { key: 'End', bubbles: true }));
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('multi-project');
      httpMock.expectOne('/api/graph/multi-project').flush(makeMultiProjectSummary('ws-1'));
      await flushMicrotasks();

      const afterEnd = getSubTabButtons();
      afterEnd[2].dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true }));
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('api');
      httpMock.expectOne('/api/workspaces/ws-1/graph/api-connections').flush(makeApiConnectionMap());
      await flushMicrotasks();

      const afterLeft = getSubTabButtons();
      afterLeft[1].dispatchEvent(new KeyboardEvent('keydown', { key: 'Home', bubbles: true }));
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('graph');

      const afterHome = getSubTabButtons();
      afterHome[0].dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('graph');
    });

    it('initializes activeTab from deep-link query param aliases', async () => {
      vi.spyOn(route.snapshot.queryParamMap, 'get').mockReturnValue('v3');
      await mountWithWorkspace(makeWorkspace());

      expect(component.activeTab()).toBe('guardrails');
      expect(component.activeGroup()).toBe('analyze');
      const guardReq = httpMock.expectOne('/api/workspaces/ws-1/graph/arch-guard');
      guardReq.flush(makeArchGuardReport());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(getRoot().querySelector('app-graph-v3-studio')).not.toBeNull();
    });

    it('navigates to handoff tab from pressure alert button and hides banner there', async () => {
      vi.spyOn(router, 'navigate').mockResolvedValue(true);
      await mountWithWorkspace(makeWorkspace(), {
        pressure: makePressure({ level: 'warning', percentUsed: 82, recommendHandoff: true }),
      });

      expect(normalizedText(getRoot())).toContain('Zum Handoff-Hub');
      findButtonContaining('Zum Handoff-Hub').click();
      fixture?.detectChanges();

      expect(component.activeTab()).toBe('handoff');
      expect(normalizedText(getRoot())).not.toContain('Kontext-Fenster stark ausgelastet');
    });
  });

  describe('graph query, path tracing, node selection, and inspector', () => {
    it('submits graph query form, guards empty input, renders results, and opens inspector from chip', async () => {
      await mountWithWorkspace(makeWorkspace());
      await fixture?.whenStable();

      // Empty query triggers warning toast without HTTP call
      findButtonContaining('Abfragen').click();
      expect(mockToast.warning).toHaveBeenCalledWith(
        'Bitte einen Suchbegriff für die Graph-Abfrage eingeben.',
      );
      httpMock.expectNone((req) => req.url.includes('/graph/query'));

      setInputValue('#gh-query-input', 'server');
      fixture?.detectChanges();
      findButtonContaining('Abfragen').click();
      fixture?.detectChanges();

      const queryReq = httpMock.expectOne('/api/workspaces/ws-1/graph/query?q=server');
      expect(queryReq.request.method).toBe('GET');
      const result: GraphQueryResult = {
        query: 'server',
        matchedNodes: [
          makeNode({ id: 'internal/server/server.go', label: 'server.go', degree: 7 }),
        ],
        relatedEdges: [
          makeEdge('frontend/src/app/core/api.service.ts', 'internal/server/server.go', {
            relation: 'ROUTES_TO',
            confidence: 'INFERRED',
          }),
        ],
        contextSnippet: 'node server.go -> routes',
      };
      queryReq.flush(result);
      await flushMicrotasks();
      fixture?.detectChanges();

      const text = normalizedText(getRoot());
      expect(text).toContain('1 Treffer-Knoten');
      expect(text).toContain('1 Beziehungen');
      expect(text).toContain('server.go');
      expect(text).toContain('(7)');
      expect(text).toContain('node server.go -> routes');

      // Clicking matched chip loads node inspector
      const chip = Array.from(getRoot().querySelectorAll<HTMLButtonElement>('button.gh-node-chip')).find(
        (btn) => normalizedText(btn).includes('server.go'),
      );
      if (!chip) {
        throw new Error('Matched node chip not found');
      }
      chip.click();
      fixture?.detectChanges();

      const explainReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/explain?node=internal%2Fserver%2Fserver.go',
      );
      explainReq.flush(makeExplain());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.selectedNodeId()).toBe('internal/server/server.go');
      expect(getRoot().querySelector('app-graph-main-node-inspector')).not.toBeNull();
      expect(normalizedText(getRoot())).toContain('Node-Inspector — server.go');
      expect(normalizedText(getRoot())).toContain('main.go');
      expect(normalizedText(getRoot())).toContain('config.go');
    });

    it('traces path, swaps endpoints, handles missing path, and highlights canvas nodes', async () => {
      await mountWithWorkspace(makeWorkspace());
      await fixture?.whenStable();

      findButtonContaining('Pfad verfolgen').click();
      expect(mockToast.warning).toHaveBeenCalledWith(
        'Bitte sowohl Start-Knoten als auch Ziel-Knoten angeben.',
      );

      setInputValue('#gh-path-from', 'api.service.ts');
      setInputValue('#gh-path-to', 'server.go');
      fixture?.detectChanges();

      findButtonContaining('Tauschen').click();
      fixture?.detectChanges();
      expect(component.pathFromInput).toBe('server.go');
      expect(component.pathToInput).toBe('api.service.ts');

      findButtonContaining('Pfad verfolgen').click();
      fixture?.detectChanges();

      const pathReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/path?from=server.go&to=api.service.ts',
      );
      const foundPath: GraphPathResult = {
        from: 'server.go',
        to: 'api.service.ts',
        found: true,
        hops: 1,
        nodes: [
          makeNode({ id: 'node-a', label: 'server.go', subsystem: 'server' }),
          makeNode({ id: 'node-b', label: 'api.service.ts', subsystem: 'core' }),
        ],
        edges: [makeEdge('node-a', 'node-b', { relation: 'ROUTES_TO', confidence: 'EXTRACTED' })],
      };
      pathReq.flush(foundPath);
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.highlightSource()).toBe('path');
      expect(component.effectiveSeedNodeIds()).toEqual(['node-a', 'node-b']);
      expect(component.effectiveHighlightedNodeIds()).toEqual(['node-a', 'node-b']);
      expect(component.hasCanvasHighlights()).toBe(true);
      expect(component.highlightSourceLabel()).toBe('Pfad-Tracer');
      expect(normalizedText(getRoot())).toContain('Pfad gefunden');
      expect(normalizedText(getRoot())).toContain('1 Hop');

      findButtonContaining('Markierung leeren').click();
      fixture?.detectChanges();
      expect(component.hasCanvasHighlights()).toBe(false);
      expect(component.highlightSource()).toBeNull();

      findButtonContaining('Pfad verfolgen').click();
      fixture?.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/graph/path?from=server.go&to=api.service.ts')
        .flush({
          from: 'server.go',
          to: 'api.service.ts',
          found: false,
          hops: 0,
          nodes: [],
          edges: [],
        });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.hasCanvasHighlights()).toBe(false);
      expect(normalizedText(getRoot())).toContain('Kein direkter Pfad');
    });

    it('handles inspector actions, explain errors, closing, and cross-tab inspect events', async () => {
      vi.spyOn(router, 'navigate').mockResolvedValue(true);
      await mountWithWorkspace(makeWorkspace());

      // Selecting via canvas handler
      component.onSelectNode(makeNode({ id: 'internal/server/server.go', label: 'server.go' }));
      fixture?.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/graph/explain?node=internal%2Fserver%2Fserver.go')
        .flush(makeExplain());
      await flushMicrotasks();
      fixture?.detectChanges();

      findButtonContaining('Als Pfad-Start').click();
      expect(component.pathFromInput).toBe('internal/server/server.go');
      expect(mockToast.info).toHaveBeenCalledWith(
        'Pfad-Start auf „…/server/server.go“ gesetzt',
      );

      findButtonContaining('Als Pfad-Ziel').click();
      expect(component.pathToInput).toBe('internal/server/server.go');
      expect(mockToast.info).toHaveBeenCalledWith(
        'Pfad-Ziel auf „…/server/server.go“ gesetzt',
      );

      findButtonContaining('Schließen').click();
      fixture?.detectChanges();
      expect(component.selectedNodeId()).toBe('');
      expect(component.explainedNode()).toBeNull();
      expect(getRoot().querySelector('app-graph-main-node-inspector')).toBeNull();

      // Explain error path
      component.onAnalyticsHighlight({ seeds: ['s-1'], affected: ['a-1', 'a-2'] });
      component.setActiveTab('analytics');
      fixture?.detectChanges();
      httpMock.expectOne('/api/workspaces/ws-1/graph/analytics').flush(makeAnalytics());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.highlightSource()).toBe('analytics');
      expect(component.highlightTabHint()).toContain('Blast-Radius');
      expect(normalizedText(getRoot())).toContain('1 Seeds · 2 Knoten im Canvas markiert');

      component.onAnalyticsInspectNode('broken-node');
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('graph');
      httpMock
        .expectOne('/api/workspaces/ws-1/graph/explain?node=broken-node')
        .flush({ error: 'Knoten fehlt' }, { status: 404, statusText: 'Not Found' });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.explainError()).toBe('Knoten fehlt');
      expect(normalizedText(getRoot())).toContain('Knoten konnte nicht inspiziert werden');
    });
  });

  describe('agent brief, optimizer, handoffs, and clipboard', () => {
    it('loads, updates budget, writes, and reports errors for Agent Brief', async () => {
      await mountWithWorkspace(makeWorkspace());
      expect(component.agentBriefSummaryLabel()).toBe('~800 Tokens Budget · Zero-LLM Orientierung');

      component.onBriefOpenChange(true);
      fixture?.detectChanges();

      const briefReq = httpMock.expectOne('/api/workspaces/ws-1/graph/brief?maxTokens=800');
      expect(briefReq.request.method).toBe('GET');
      briefReq.flush(makeAgentBrief());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.agentBriefSummaryLabel()).toBe('~640 Tokens · Note A · 1 Hinweise');

      component.onBriefMaxTokensChange(1400);
      fixture?.detectChanges();
      const budgetReq = httpMock.expectOne('/api/workspaces/ws-1/graph/brief?maxTokens=1400');
      budgetReq.flush(makeAgentBrief({ estimatedTokens: 1120 }));
      await flushMicrotasks();
      fixture?.detectChanges();
      expect(component.briefMaxTokens()).toBe(1400);

      const writePromise = component.loadAgentBrief(true, true);
      const writeReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/brief?maxTokens=1400&write=true',
      );
      writeReq.flush(makeAgentBrief({ writtenPath: '.zenit-graph/agent-brief.md' }));
      await writePromise;
      fixture?.detectChanges();

      expect(mockToast.success).toHaveBeenCalledWith(
        'Agent-Brief gespeichert: .zenit-graph/agent-brief.md',
      );

      const failPromise = component.loadAgentBrief(false, true);
      httpMock
        .expectOne('/api/workspaces/ws-1/graph/brief?maxTokens=1400')
        .flush({ error: 'Brief fehlgeschlagen' }, { status: 500, statusText: 'Server Error' });
      await failPromise;
      fixture?.detectChanges();

      expect(component.briefError()).toBe('Brief fehlgeschlagen');
      expect(mockToast.error).toHaveBeenCalledWith('Brief fehlgeschlagen');
    });

    it('runs repo optimizer, updates audit and graph, and switches to optimizer tab', async () => {
      vi.spyOn(router, 'navigate').mockResolvedValue(true);
      await mountWithWorkspace(makeWorkspace());

      findButtonContaining('Repo optimal einrichten').click();
      fixture?.detectChanges();

      const optReq = httpMock.expectOne('/api/workspaces/ws-1/repo/optimize');
      expect(optReq.request.method).toBe('POST');
      expect(optReq.request.body).toEqual({
        layer: undefined,
        installGitHook: true,
        rebuildGraph: true,
      });
      const result: RepoOptimizeResult = {
        repoPath: '/repos/ws-1',
        created: ['.agentignore'],
        updated: [],
        skipped: [],
        graph: makeGraph({ nodeCount: 15 }),
        audit: makeAudit({ score: 100, grade: 'A' }),
        message: 'Optimierung abgeschlossen',
      };
      optReq.flush(result);
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.activeTab()).toBe('optimizer');
      expect(component.optimizeResult()).toEqual(result);
      expect(component.audit()?.score).toBe(100);
      expect(component.graph()?.nodeCount).toBe(15);
      expect(mockToast.success).toHaveBeenCalledWith(
        'Repository optimiert · AI-Readiness: 100 % (Note A)',
      );
    });

    it('creates, deletes, and resumes handoffs and reloads pressure on model change', async () => {
      const navigateSpy = vi.spyOn(router, 'navigate').mockResolvedValue(true);
      const navigateByUrlSpy = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
      const existing = makeHandoff({ id: 'ho-old', title: 'Alter Stand' });
      await mountWithWorkspace(makeWorkspace(), {
        pressure: makePressure({ recommendHandoff: true, level: 'warning', percentUsed: 80 }),
        handoffs: [existing],
      });

      // Header button navigates to handoff tab first
      component.jumpOrCreateHandoff();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('handoff');
      expect(navigateSpy).toHaveBeenCalled();

      // Model change reloads pressure
      component.onPressureModelChange('claude-opus-4');
      const pReq = httpMock.expectOne(
        '/api/workspaces/ws-1/context/pressure?model=claude-opus-4',
      );
      pReq.flush(makePressure({ model: 'claude-opus-4', recommendHandoff: true }));
      await flushMicrotasks();
      fixture?.detectChanges();

      // Create handoff parses bullet/number prefixes and triggers context_threshold
      await fixture?.whenStable();
      setInputValue('#gh-handoff-title', 'Release Prep');
      component.handoffSummary.set('Fast fertig');
      component.handoffNextStepsText.set('- Tests prüfen\n2. Build starten\n\n* Tag setzen');
      fixture?.detectChanges();

      component.jumpOrCreateHandoff();
      const createReq = httpMock.expectOne('/api/workspaces/ws-1/handoffs');
      expect(createReq.request.method).toBe('POST');
      expect(createReq.request.body).toEqual({
        layerId: undefined,
        title: 'Release Prep',
        summary: 'Fast fertig',
        nextSteps: ['Tests prüfen', 'Build starten', 'Tag setzen'],
        trigger: 'context_threshold',
      });
      const created = makeHandoff({ id: 'ho-new', title: 'Release Prep' });
      createReq.flush({ handoff: created });
      await flushMicrotasks();

      httpMock
        .expectOne('/api/workspaces/ws-1/context/pressure?model=claude-opus-4')
        .flush(makePressure({ model: 'claude-opus-4', percentUsed: 15, recommendHandoff: false }));
      httpMock.expectOne('/api/workspaces/ws-1/repo/audit').flush(makeAudit());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.handoffs().map((h) => h.id)).toEqual(['ho-new', 'ho-old']);
      expect(component.handoffTitle()).toBe('');
      expect(component.handoffSummary()).toBe('');
      expect(component.handoffNextStepsText()).toBe('');

      // Delete existing handoff
      const deletePromise = component.deleteHandoff(existing);
      const delReq = httpMock.expectOne('/api/workspaces/ws-1/handoffs/ho-old');
      expect(delReq.request.method).toBe('DELETE');
      delReq.flush({ deleted: 'ho-old' });
      await deletePromise;
      expect(component.handoffs().map((h) => h.id)).toEqual(['ho-new']);
      expect(mockToast.success).toHaveBeenCalledWith('Handoff gelöscht');

      // Resume handoff refreshes workspaces + pressure and navigates to /mission-control
      const refreshWsSpy = vi.spyOn(state, 'refreshWorkspaces').mockResolvedValue();
      component.onResumeProviderChange('codex');
      component.resumeModel.set('gpt-5');
      const resumePromise = component.resumeHandoff(created);
      const resumeReq = httpMock.expectOne('/api/workspaces/ws-1/handoffs/ho-new/resume');
      expect(resumeReq.request.method).toBe('POST');
      expect(resumeReq.request.body).toEqual({
        provider: 'codex',
        model: 'gpt-5',
        layerId: undefined,
      });
      resumeReq.flush({
        job: makeJob(),
        handoff: created,
        runtime: makeRuntime('ws-1'),
      });
      await flushMicrotasks();

      httpMock
        .expectOne('/api/workspaces/ws-1/context/pressure?model=claude-opus-4')
        .flush(makePressure({ percentUsed: 10 }));
      await resumePromise;

      expect(refreshWsSpy).toHaveBeenCalledTimes(1);
      expect(navigateByUrlSpy).toHaveBeenCalledWith('/mission-control');
      expect(mockToast.success).toHaveBeenCalledWith(
        'Frische Session mit Handoff „Release Prep“ gestartet',
      );
    });

    it('copies text via clipboard API and notifies success or failure', async () => {
      const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined);
      Object.defineProperty(navigator, 'clipboard', {
        value: { writeText },
        configurable: true,
      });
      await mountWithWorkspace(makeWorkspace());

      await component.copyText('hello graph', 'Snippet');
      expect(writeText).toHaveBeenCalledWith('hello graph');
      expect(mockToast.success).toHaveBeenCalledWith('Snippet in die Zwischenablage kopiert');

      writeText.mockRejectedValueOnce(new Error('denied'));
      Object.defineProperty(document, 'execCommand', {
        value: vi.fn<() => boolean>(() => false),
        configurable: true,
      });
      await component.copyText('blocked', 'Snippet');
      expect(mockToast.error).toHaveBeenCalledWith(
        'Kopieren in die Zwischenablage fehlgeschlagen.',
      );
    });
  });

  describe('computed signals and helper methods', () => {
    it('derives languageEntries, passedChecksCount, selectedNode, seed deduplication, and model options', async () => {
      const modelShared: ModelOption = { id: 'shared-1', label: 'Shared 1' };
      const modelClaude: ModelOption = { id: 'claude-4', label: 'Claude 4' };
      const modelCodex: ModelOption = { id: 'codex-5', label: 'Codex 5' };
      state.providers.set([
        makeProvider('claude', 'Claude', [modelClaude, modelShared]),
        makeProvider('codex', 'Codex', [modelCodex, modelShared]),
      ]);
      state.activeProvider.set('codex');

      await mountWithWorkspace(makeWorkspace({ defaultProvider: 'claude' }), {
        graph: makeGraph({
          languages: {
            go: 40,
            typescript: 30,
            css: 12,
            html: 10,
            json: 8,
            yaml: 5,
            sql: 2,
          },
          buildStats: undefined,
        }),
        watcher: makeWatcherStatus({ cacheHitRate: 64, lastRebuildMs: 77 }),
      });

      expect(component.displayCacheHitRate()).toBe(64);
      expect(component.displayBuildDurationMs()).toBe(77);
      expect(component.passedChecksCount()).toBe(1);
      expect(component.languageEntries()).toEqual([
        { name: 'go', count: 40 },
        { name: 'typescript', count: 30 },
        { name: 'css', count: 12 },
        { name: 'html', count: 10 },
        { name: 'json', count: 8 },
        { name: 'yaml', count: 5 },
      ]);
      expect(component.allKnownModels().map((m) => m.id)).toEqual([
        'claude-4',
        'shared-1',
        'codex-5',
      ]);
      expect(component.resumeModelOptions().map((m) => m.id)).toEqual([
        'claude-4',
        'shared-1',
      ]);

      component.onResumeProviderChange('codex');
      expect(component.resumeModelOptions().map((m) => m.id)).toEqual([
        'codex-5',
        'shared-1',
      ]);

      component.onResumeProviderChange('unknown-provider');
      expect(component.resumeModelOptions().map((m) => m.id)).toEqual([
        'claude-4',
        'shared-1',
        'codex-5',
      ]);

      // selectedNode falls back to matching by id or file when explainedNode is null
      component.selectedNodeId.set('frontend/src/app/core/api.service.ts');
      expect(component.selectedNode()?.label).toBe('api.service.ts');

      // Single-node path deduplicates seed id
      component.highlightSource.set('path');
      component.pathResult.set({
        from: 'a',
        to: 'a',
        found: true,
        hops: 0,
        nodes: [makeNode({ id: 'solo', label: 'solo.go' })],
        edges: [],
      });
      expect(component.effectiveSeedNodeIds()).toEqual(['solo']);
      expect(component.effectiveHighlightedNodeIds()).toEqual(['solo']);

      expect(component.graphRevisionStamp()).toBe(
        `${component.graph()?.generatedAt ?? ''}::${component.graphRevision()}`,
      );
    });

    it('maps badge statuses, alert statuses, labels, and edge keys deterministically', () => {
      fixture = TestBed.createComponent(GraphComponent);
      component = fixture.componentInstance;

      expect(component.cacheHitBadgeStatus(70)).toBe('success');
      expect(component.cacheHitBadgeStatus(30)).toBe('info');
      expect(component.cacheHitBadgeStatus(29)).toBe('neutral');

      expect(component.pressureBadgeStatus('healthy')).toBe('success');
      expect(component.pressureBadgeStatus('warning')).toBe('warning');
      expect(component.pressureBadgeStatus('critical')).toBe('danger');

      expect(component.pressureAlertStatus('warning')).toBe('warning');
      expect(component.pressureAlertStatus('critical')).toBe('danger');

      expect(component.pressureLevelLabel('healthy')).toBe('Gesund');
      expect(component.pressureLevelLabel('warning')).toBe('Erhöht');
      expect(component.pressureLevelLabel('critical')).toBe('Kritisch');

      expect(component.confidenceBadgeStatus('EXTRACTED')).toBe('success');
      expect(component.confidenceBadgeStatus('INFERRED')).toBe('warning');

      expect(
        component.edgeKey(makeEdge('a.ts', 'b.ts', { relation: 'CALLS' }), 3),
      ).toBe('a.ts-b.ts-CALLS-3');
    });
  });
});
