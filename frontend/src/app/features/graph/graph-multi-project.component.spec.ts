import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type {
  APIConnectionMap,
  MultiProjectCrossLink,
  MultiProjectGraphSummary,
  ProjectDependencyLink,
} from '../../core/graph-intel-api.service';
import type {
  CodeGraphSummary,
  GraphAnalytics,
  GraphEdge,
  GraphImpactReport,
  GraphNode,
  LayerConfig,
  Workspace,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { GraphMultiProjectComponent } from './graph-multi-project.component';

interface MockToast {
  readonly info: ReturnType<typeof vi.fn<ZToast['info']>>;
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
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

function makeNode(overrides: Partial<GraphNode> = {}): GraphNode {
  const id = overrides.id ?? 'backend::internal/server/users.go';
  return {
    id,
    label: id,
    kind: 'file',
    subsystem: 'server',
    inDegree: 1,
    outDegree: 1,
    degree: 2,
    pageRank: 0.25,
    ...overrides,
  };
}

function makeEdge(overrides: Partial<GraphEdge> = {}): GraphEdge {
  return {
    from: 'frontend::src/users.service.ts',
    to: 'backend::route:GET:/api/users',
    relation: 'ROUTES_TO',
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

function makeGraphSummary(overrides: Partial<CodeGraphSummary> = {}): CodeGraphSummary {
  const layerId = overrides.layerId ?? 'backend';
  const layerName = overrides.layerName ?? 'Backend API';
  return {
    rootPath: `/repos/${layerId}`,
    layerId,
    layerName,
    generatedAt: '2026-12-27T12:00:00Z',
    fileCount: 12,
    nodeCount: 24,
    edgeCount: 36,
    subsystemCount: 2,
    languages: { Go: 12 },
    subsystems: [],
    godNodes: [],
    nodes: [],
    edges: [],
    estimatedTokenSavings: '80%',
    analytics: makeAnalytics(),
    ...overrides,
  };
}

function makeCrossLink(overrides: Partial<MultiProjectCrossLink> = {}): MultiProjectCrossLink {
  return {
    fromLayer: 'frontend',
    fromNode: 'frontend::src/users.service.ts',
    toLayer: 'backend',
    toNode: 'backend::route:GET:/api/users',
    relation: 'ROUTES_TO',
    ...overrides,
  };
}

function makeMatrixLink(overrides: Partial<ProjectDependencyLink> = {}): ProjectDependencyLink {
  return {
    fromLayer: 'frontend',
    fromName: 'Frontend Web',
    toLayer: 'backend',
    toName: 'Backend API',
    totalLinks: 3,
    apiLinkCount: 2,
    importLinkCount: 1,
    contractCount: 0,
    sampleEndpoints: ['GET /api/users'],
    samplePackages: ['@zenit/ui-kit'],
    ...overrides,
  };
}

function makeApiConnections(overrides: Partial<APIConnectionMap> = {}): APIConnectionMap {
  return {
    summary: {
      totalEndpoints: 2,
      totalBackendRoutes: 2,
      totalFrontendCalls: 2,
      matchedCount: 1,
      methodMismatchCount: 1,
      brokenCallCount: 0,
      unusedRouteCount: 0,
      crossRepoConnections: 3,
      coveragePercent: 85,
      healthGrade: 'B',
      groups: [
        {
          group: 'users',
          totalEndpoints: 1,
          matchedCount: 0,
          methodMismatchCount: 1,
          brokenCallCount: 0,
          unusedRouteCount: 0,
          callerCount: 1,
        },
        {
          group: 'health',
          totalEndpoints: 1,
          matchedCount: 1,
          methodMismatchCount: 0,
          brokenCallCount: 0,
          unusedRouteCount: 0,
          callerCount: 1,
        },
      ],
      summary: '1/2 Endpunkte fehlerfrei verbunden.',
    },
    endpoints: [
      {
        id: 'ep-users',
        method: 'PATCH',
        path: '/api/users',
        normPath: '/api/users',
        group: 'users',
        status: 'method_mismatch',
        backendLayer: 'backend',
        backendFile: 'internal/server/users.go',
        backendLine: 42,
        backendHandler: 'handleUpdateUser',
        frontendCallers: [
          {
            layer: 'frontend',
            file: 'src/users.service.ts',
            line: 19,
            method: 'POST',
            rawUrl: '/api/users',
            status: 'method_mismatch',
          },
        ],
        mismatchDetails: ['HTTP-Verb Konflikt: POST vs. PATCH'],
        graphNodeId: 'backend::internal/server/users.go',
      },
      {
        id: 'ep-health',
        method: 'GET',
        path: '/api/health',
        normPath: '/api/health',
        group: 'health',
        status: 'matched',
        backendLayer: 'backend',
        backendFile: 'internal/server/health.go',
        backendLine: 15,
        backendHandler: 'handleHealth',
        frontendCallers: [
          {
            layer: 'frontend',
            file: 'src/health.service.ts',
            line: 10,
            method: 'GET',
            rawUrl: '/api/health',
            status: 'matched',
          },
        ],
        mismatchDetails: [],
        graphNodeId: 'backend::internal/server/health.go',
      },
    ],
    graphNodes: [],
    graphEdges: [],
    ...overrides,
  };
}

function makeRichMultiGraph(
  overrides: Partial<MultiProjectGraphSummary> = {},
): MultiProjectGraphSummary {
  const frontendUserService = makeNode({
    id: 'frontend::src/users.service.ts',
    label: 'users.service.ts',
    kind: 'file',
    file: 'src/users.service.ts',
    subsystem: 'users',
    inDegree: 0,
    outDegree: 2,
    degree: 2,
    pageRank: 0.25,
  });
  const backendRoute = makeNode({
    id: 'backend::route:GET:/api/users',
    label: 'GET /api/users',
    kind: 'route',
    subsystem: 'api',
    inDegree: 1,
    outDegree: 1,
    degree: 2,
    pageRank: 0.4,
  });
  const backendUsersHandler = makeNode({
    id: 'backend::internal/server/users.go',
    label: 'users.go',
    kind: 'file',
    file: 'internal/server/users.go',
    subsystem: 'server',
    inDegree: 1,
    outDegree: 1,
    degree: 2,
    pageRank: 0.35,
  });
  const backendHelper = makeNode({
    id: 'backend::internal/server/helper.go',
    label: 'helper.go',
    kind: 'file',
    file: 'internal/server/helper.go',
    subsystem: 'server',
    inDegree: 1,
    outDegree: 0,
    degree: 1,
    pageRank: 0.1,
  });
  const sharedPackage = makeNode({
    id: 'shared::pkg/ui-kit',
    label: 'ui-kit',
    kind: 'package',
    subsystem: 'packages',
    inDegree: 1,
    outDegree: 0,
    degree: 1,
    pageRank: 0.2,
  });
  const sharedSchema = makeNode({
    id: 'shared::schemas/user.schema.ts',
    label: 'user.schema.ts',
    kind: 'schema',
    file: 'schemas/user.schema.ts',
    subsystem: 'contracts',
    inDegree: 1,
    outDegree: 0,
    degree: 1,
    pageRank: 0.3,
  });
  const frontendLocalUtil = makeNode({
    id: 'frontend::src/local.util.ts',
    label: 'local.util.ts',
    kind: 'file',
    file: 'src/local.util.ts',
    subsystem: 'util',
    inDegree: 0,
    outDegree: 0,
    degree: 0,
    pageRank: 0.05,
  });

  const nodes: GraphNode[] = [
    frontendUserService,
    backendRoute,
    backendUsersHandler,
    backendHelper,
    sharedPackage,
    sharedSchema,
    frontendLocalUtil,
  ];

  const edges: GraphEdge[] = [
    makeEdge({
      from: frontendUserService.id,
      to: backendRoute.id,
      relation: 'ROUTES_TO',
      confidence: 'EXTRACTED',
    }),
    makeEdge({
      from: frontendUserService.id,
      to: sharedPackage.id,
      relation: 'IMPORTS',
      confidence: 'EXTRACTED',
    }),
    makeEdge({
      from: backendUsersHandler.id,
      to: sharedSchema.id,
      relation: 'REFERENCES',
      confidence: 'INFERRED',
    }),
    makeEdge({
      from: backendUsersHandler.id,
      to: backendHelper.id,
      relation: 'CALLS',
      confidence: 'EXTRACTED',
    }),
  ];

  const crossLayerLinks: MultiProjectCrossLink[] = [
    makeCrossLink({
      fromLayer: 'frontend',
      fromNode: frontendUserService.id,
      toLayer: 'backend',
      toNode: backendRoute.id,
      relation: 'ROUTES_TO',
      route: '/api/users',
    }),
    makeCrossLink({
      fromLayer: 'frontend',
      fromNode: frontendUserService.id,
      toLayer: 'shared',
      toNode: sharedPackage.id,
      relation: 'IMPORTS',
      package: '@zenit/ui-kit',
    }),
    makeCrossLink({
      fromLayer: 'backend',
      fromNode: backendUsersHandler.id,
      toLayer: 'shared',
      toNode: sharedSchema.id,
      relation: 'REFERENCES',
    }),
  ];

  const projectMatrix: ProjectDependencyLink[] = [
    makeMatrixLink({
      fromLayer: 'frontend',
      fromName: 'Frontend Web',
      toLayer: 'backend',
      toName: 'Backend API',
      totalLinks: 3,
      apiLinkCount: 2,
      importLinkCount: 1,
      contractCount: 0,
      sampleEndpoints: ['GET /api/users'],
      samplePackages: ['@zenit/ui-kit'],
    }),
    makeMatrixLink({
      fromLayer: 'frontend',
      fromName: 'Frontend Web',
      toLayer: 'shared',
      toName: 'Shared Contracts',
      totalLinks: 1,
      apiLinkCount: 0,
      importLinkCount: 1,
      contractCount: 0,
      sampleEndpoints: [],
      samplePackages: ['@zenit/ui-kit'],
    }),
    makeMatrixLink({
      fromLayer: 'backend',
      fromName: 'Backend API',
      toLayer: 'shared',
      toName: 'Shared Contracts',
      totalLinks: 10,
      apiLinkCount: 0,
      importLinkCount: 0,
      contractCount: 10,
      sampleEndpoints: [],
      samplePackages: [],
    }),
  ];

  const layers: CodeGraphSummary[] = [
    makeGraphSummary({
      layerId: 'frontend',
      layerName: 'Frontend Web',
      fileCount: 8,
      nodeCount: 2,
      edgeCount: 2,
      languages: { TypeScript: 8 },
      analytics: makeAnalytics({ healthScore: 91, healthGrade: 'A', cycleCount: 0 }),
    }),
    makeGraphSummary({
      layerId: 'backend',
      layerName: 'Backend API',
      fileCount: 14,
      nodeCount: 3,
      edgeCount: 2,
      languages: { Go: 14 },
      analytics: makeAnalytics({ healthScore: 78, healthGrade: 'B', cycleCount: 1 }),
    }),
    makeGraphSummary({
      layerId: 'shared',
      layerName: 'Shared Contracts',
      fileCount: 4,
      nodeCount: 2,
      edgeCount: 0,
      languages: { TypeScript: 4 },
      analytics: makeAnalytics({ healthScore: 95, healthGrade: 'A', cycleCount: 0 }),
    }),
  ];

  const unified = makeGraphSummary({
    layerId: 'unified',
    layerName: 'Unified',
    fileCount: 26,
    nodeCount: nodes.length,
    edgeCount: edges.length,
    godNodes: [backendUsersHandler],
    nodes,
    edges,
    analytics: makeAnalytics({ healthScore: 84, healthGrade: 'B', cycleCount: 0 }),
  });

  return {
    workspaceId: 'ws-1',
    workspaceName: 'Zenit Platform',
    workspaceIds: ['ws-1', 'ws-2'],
    generatedAt: '2026-12-27T12:00:00Z',
    layerCount: 3,
    totalFiles: 26,
    totalNodes: nodes.length,
    totalEdges: edges.length,
    crossLayerLinks,
    projectMatrix,
    apiConnections: makeApiConnections(),
    layers,
    unified,
    ...overrides,
  };
}

function makeImpactReport(overrides: Partial<GraphImpactReport> = {}): GraphImpactReport {
  const seedNode = makeNode({
    id: 'backend::internal/server/users.go',
    label: 'users.go',
    file: 'internal/server/users.go',
  });
  const backendHelper = makeNode({
    id: 'backend::internal/server/helper.go',
    label: 'helper.go',
    file: 'internal/server/helper.go',
  });
  const frontendCaller = makeNode({
    id: 'frontend::src/users.service.ts',
    label: 'users.service.ts',
    file: 'src/users.service.ts',
  });
  const frontendLocal = makeNode({
    id: 'frontend::src/local.util.ts',
    label: 'local.util.ts',
    file: 'src/local.util.ts',
  });
  const sharedSchema = makeNode({
    id: 'shared::schemas/user.schema.ts',
    label: 'user.schema.ts',
    kind: 'schema',
    file: 'schemas/user.schema.ts',
  });

  return {
    targets: ['GET /api/users'],
    resolvedSeeds: [seedNode],
    maxHops: 4,
    riskLevel: 'high',
    riskScore: 72,
    directCount: 2,
    transitiveCount: 2,
    affectedNodes: [
      {
        node: sharedSchema,
        distance: 2,
        via: 'REFERENCES',
        impactKind: 'transitive',
        score: 0.5,
      },
      {
        node: frontendLocal,
        distance: 2,
        via: 'IMPORTS',
        impactKind: 'transitive',
        score: 0.3,
      },
      {
        node: frontendCaller,
        distance: 1,
        via: 'ROUTES_TO',
        impactKind: 'direct',
        score: 0.9,
      },
      {
        node: backendHelper,
        distance: 1,
        via: 'CALLS',
        impactKind: 'direct',
        score: 0.85,
      },
    ],
    affectedRoutes: [
      makeNode({
        id: 'backend::route:GET:/api/users',
        label: 'GET /api/users',
        kind: 'route',
      }),
    ],
    affectedTests: [
      makeNode({
        id: 'backend::internal/server/users_test.go',
        label: 'users_test.go',
        file: 'internal/server/users_test.go',
      }),
    ],
    coChangeFiles: [],
    affectedSubsystems: ['server', 'users', 'contracts'],
    summary: 'Änderung betrifft 3 Projekte inklusive Frontend-API-Aufrufen.',
    recommendedCommands: ['go test ./internal/server/...'],
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

function findButtonByText(root: ParentNode, label: string): HTMLButtonElement {
  const match = Array.from(root.querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
    (btn.textContent ?? '').includes(label),
  );
  if (!match) {
    throw new Error(`Button containing "${label}" not found`);
  }
  return match;
}

describe('GraphMultiProjectComponent', () => {
  let fixture: ComponentFixture<GraphMultiProjectComponent> | undefined;
  let component: GraphMultiProjectComponent;
  let state: WorkstationStateService;
  let httpMock: HttpTestingController;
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

  const createFixture = (): ComponentFixture<GraphMultiProjectComponent> => {
    fixture = TestBed.createComponent(GraphMultiProjectComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
    return fixture;
  };

  const mountWithWorkspaces = async (
    workspaces: Workspace[],
    graph: MultiProjectGraphSummary = makeRichMultiGraph(),
    activeWorkspaceId?: string,
  ): Promise<ComponentFixture<GraphMultiProjectComponent>> => {
    state.workspaces.set(workspaces);
    if (workspaces.length > 0) {
      state.selectedWorkspaceId.set(workspaces[0].id);
    }

    const created = TestBed.createComponent(GraphMultiProjectComponent);
    component = created.componentInstance;
    fixture = created;
    if (activeWorkspaceId !== undefined) {
      created.componentRef.setInput('activeWorkspaceId', activeWorkspaceId);
    }
    created.detectChanges();

    const req = httpMock.expectOne('/api/graph/multi-project');
    expect(req.request.method).toBe('POST');
    req.flush(graph);

    await flushMicrotasks();
    created.detectChanges();
    return created;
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
      imports: [GraphMultiProjectComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ZToast, useValue: mockToast },
      ],
    }).compileComponents();

    state = TestBed.inject(WorkstationStateService);
    httpMock = TestBed.inject(HttpTestingController);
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

    vi.restoreAllMocks();
    localStorage.clear();
  });

  describe('component creation and loading multi-project data', () => {
    it('renders empty state without HTTP requests when no workspaces exist', async () => {
      createFixture();

      expect(component).toBeTruthy();
      expect(component.multiGraph()).toBeNull();
      expect(component.loadingGraph()).toBe(false);
      expect(component.selectedWorkspaceIds()).toEqual([]);
      expect(component.activeSolutionLayerCount()).toBe(0);
      expect(component.unifiedCycleLabel()).toBe('Architektur-Analyse');
      expect(component.apiSummarySubLabel()).toBe('Keine API-Routen');
      expect(normalizedText(getRoot())).toContain('Keine Workspaces registriert');

      component.connectAllWorkspaces();
      await component.loadActiveSolutionLayers();
      await component.analyzeSelectedWorkspaces();

      expect(mockToast.warning).toHaveBeenCalledWith('Bitte wähle mindestens einen Workspace aus.');
      httpMock.expectNone('/api/graph/multi-project');
    });

    it('auto-selects all registered workspaces, shows loading message, and renders KPI metrics', async () => {
      const ws1 = makeWorkspace({
        id: 'ws-1',
        name: 'Frontend App',
        group: 'web',
        layers: [makeLayer({ id: 'web', name: 'Web' }), makeLayer({ id: 'bff', name: 'BFF' })],
      });
      const ws2 = makeWorkspace({
        id: 'ws-2',
        name: 'Core API',
        group: 'api',
      });
      state.workspaces.set([ws1, ws2]);
      state.selectedWorkspaceId.set(ws1.id);

      const created = createFixture();
      expect(component.selectedWorkspaceIds()).toEqual(['ws-1', 'ws-2']);
      expect(component.loadingGraph()).toBe(true);
      expect(component.activeSolutionLayerCount()).toBe(2);
      expect(normalizedText(getRoot())).toContain('Multi-Projekt-Graph wird aufgebaut…');

      const req = httpMock.expectOne('/api/graph/multi-project');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ workspaceIds: ['ws-1', 'ws-2'] });

      const summary = makeRichMultiGraph();
      req.flush(summary);
      await flushMicrotasks();
      created.detectChanges();

      expect(component.loadingGraph()).toBe(false);
      expect(component.graphError()).toBe('');
      expect(component.multiGraph()).toEqual(summary);
      expect(component.crossLinkBreakdownLabel()).toBe('2 API · 2 Imports · 10 Contracts');
      expect(component.unifiedCycleLabel()).toBe('Keine Zyklen erkannt');
      expect(component.apiSummarySubLabel()).toBe('Note B · 3 Cross-Repo');
      expect(mockToast.success).toHaveBeenCalledWith(
        'Multi-Projekt-Graph analysiert: 3 Projekte/Layer · 7 Knoten · 3 Cross-Links',
      );

      const text = normalizedText(getRoot());
      expect(text).toContain('Unified Multi-Projekt-Übersicht — Zenit Platform');
      expect(text).toContain('Unified Health: 84/100 (Note B)');
      expect(text).toContain('API-Coverage: 85 % (Note B)');
      expect(text).toContain('2 API · 2 Imports · 10 Contracts');
      expect(getRoot().querySelectorAll('article.gmp-layer-card').length).toBe(3);
    });

    it('uses single activeWorkspaceId input and formats non-zero cycle labels', async () => {
      const ws = makeWorkspace({ id: 'ws-solo', name: 'Solo Repo' });
      const graphWithCycles = makeRichMultiGraph({
        workspaceId: 'ws-solo',
        apiConnections: undefined,
        unified: makeGraphSummary({
          layerId: 'unified',
          layerName: 'Unified',
          analytics: makeAnalytics({ healthScore: 52, healthGrade: 'D', cycleCount: 2 }),
        }),
      });

      await mountWithWorkspaces([ws], graphWithCycles, 'ws-solo');

      expect(component.selectedWorkspaceIds()).toEqual(['ws-solo']);
      expect(component.activeSolutionLayerCount()).toBe(1);
      expect(component.unifiedCycleLabel()).toBe('2 Zyklus/Zyklen erkannt');
      expect(component.apiSummarySubLabel()).toBe('Keine API-Routen');
    });

    it('toggles workspace chips, prunes removed workspaces, and reconnects all', async () => {
      const ws1 = makeWorkspace({ id: 'ws-1', name: 'Web' });
      const ws2 = makeWorkspace({ id: 'ws-2', name: 'API' });
      const created = await mountWithWorkspaces([ws1, ws2]);

      const chips = Array.from(
        getRoot().querySelectorAll<HTMLButtonElement>(
          '[role="group"][aria-label="Workspaces für Multi-Projekt-Graph"] button.gmp-ws-chip',
        ),
      );
      expect(chips.length).toBe(2);
      expect(chips[0].getAttribute('aria-pressed')).toBe('true');

      chips[0].click();
      created.detectChanges();
      expect(component.selectedWorkspaceIds()).toEqual(['ws-2']);
      expect(chips[0].getAttribute('aria-pressed')).toBe('false');
      expect(chips[0].classList.contains('gmp-ws-chip--selected')).toBe(false);

      state.workspaces.set([ws1]);
      created.detectChanges();
      expect(component.selectedWorkspaceIds()).toEqual([]);

      findButtonByText(getRoot(), 'Alle Workspaces verbinden').click();
      const reconnectReq = httpMock.expectOne('/api/graph/multi-project');
      expect(reconnectReq.request.body).toEqual({ workspaceIds: ['ws-1'] });
      reconnectReq.flush(makeRichMultiGraph());
      await flushMicrotasks();
      created.detectChanges();

      expect(component.selectedWorkspaceIds()).toEqual(['ws-1']);
      expect(component.mode()).toBe('multi');
    });

    it('loads active solution layers, resets prior analysis sub-state, and encodes workspace ID', async () => {
      const ws1 = makeWorkspace({ id: 'ws-1', name: 'Primary' });
      const ws2 = makeWorkspace({
        id: 'ws/layer two',
        name: 'Monorepo',
        layers: [makeLayer({ id: 'api', name: 'API' }), makeLayer({ id: 'ui', name: 'UI' })],
      });
      const created = await mountWithWorkspaces([ws1, ws2], makeRichMultiGraph(), ws2.id);

      component.expandedPairs.set(new Set(['frontend=>backend']));
      component.visibleLayers.set(new Set(['frontend']));
      component.selectedCanvasNode.set(makeNode({ id: 'frontend::src/users.service.ts' }));
      component.impactReport.set(makeImpactReport());
      component.impactError.set('vorheriger fehler');
      component.impactSeedIds.set(['backend::internal/server/users.go']);
      component.impactAffectedIds.set(['frontend::src/users.service.ts']);

      findButtonByText(getRoot(), 'Aktive Solution-Layer (2)').click();

      const req = httpMock.expectOne('/api/workspaces/ws%2Flayer%20two/graph/federated');
      expect(req.request.method).toBe('GET');
      req.flush(makeRichMultiGraph({ workspaceId: ws2.id, layerCount: 2 }));
      await flushMicrotasks();
      created.detectChanges();

      expect(component.mode()).toBe('solution-layers');
      expect(component.selectedWorkspaceIds()).toEqual([ws2.id]);
      expect(component.expandedPairs().size).toBe(0);
      expect(component.visibleLayers().size).toBe(0);
      expect(component.selectedCanvasNode()).toBeNull();
      expect(component.impactReport()).toBeNull();
      expect(component.impactError()).toBe('');
      expect(component.impactSeedIds()).toEqual([]);
      expect(component.impactAffectedIds()).toEqual([]);
      expect(mockToast.success).toHaveBeenCalledWith('Solution-Layer geladen: 2 Layer · 3 Cross-Links');
    });

    it('surfaces load errors and ignores stale out-of-order graph responses', async () => {
      const ws = makeWorkspace({ id: 'ws-1', name: 'Zenit' });
      const created = await mountWithWorkspaces([ws]);

      const firstLoad = component.analyzeSelectedWorkspaces(['ws-1']);
      const secondLoad = component.analyzeSelectedWorkspaces(['ws-1']);

      const reqs = httpMock.match('/api/graph/multi-project');
      expect(reqs.length).toBe(2);

      const freshGraph = makeRichMultiGraph({ workspaceName: 'Aktueller Graph' });
      reqs[1].flush(freshGraph);
      await secondLoad;

      const staleGraph = makeRichMultiGraph({ workspaceName: 'Veralteter Graph' });
      reqs[0].flush(staleGraph);
      await firstLoad;
      created.detectChanges();

      expect(component.multiGraph()?.workspaceName).toBe('Aktueller Graph');

      const failingLoad = component.loadActiveSolutionLayers();
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/graph/federated');
      failReq.flush(
        { error: 'Graph-Engine offline' },
        { status: 500, statusText: 'Server Error' },
      );
      await failingLoad;
      created.detectChanges();

      expect(component.loadingGraph()).toBe(false);
      expect(component.graphError()).toBe('Graph-Engine offline');
      expect(mockToast.error).toHaveBeenCalledWith('Graph-Engine offline');
      expect(normalizedText(getRoot())).toContain('Multi-Projekt-Graph konnte nicht erstellt werden');
      expect(normalizedText(getRoot())).toContain('Graph-Engine offline');
    });
  });

  describe('matrix cell toggles and relationship links', () => {
    it('renders warm/hot matrix cells, toggles pair details, and collapses again', async () => {
      const created = await mountWithWorkspaces([makeWorkspace()]);

      expect(component.matrixCell('frontend', 'backend')?.totalLinks).toBe(3);
      expect(component.matrixCell('backend', 'frontend')).toBeNull();
      expect(component.linksForPair('frontend', 'backend').length).toBe(1);

      const cellButtons = Array.from(
        getRoot().querySelectorAll<HTMLButtonElement>('table.gmp-matrix-table button.gmp-matrix-cell-btn'),
      );
      expect(cellButtons.length).toBe(3);
      expect(cellButtons[0].classList.contains('gmp-matrix-cell-btn--warm')).toBe(true);
      expect(cellButtons[1].classList.contains('gmp-matrix-cell-btn--warm')).toBe(false);
      expect(cellButtons[1].classList.contains('gmp-matrix-cell-btn--hot')).toBe(false);
      expect(cellButtons[2].classList.contains('gmp-matrix-cell-btn--hot')).toBe(true);

      expect(cellButtons[0].getAttribute('aria-expanded')).toBe('false');
      expect(getRoot().querySelector('#gmp-pair-links-0')).toBeNull();

      cellButtons[0].click();
      created.detectChanges();

      expect(component.expandedPairs().has('frontend=>backend')).toBe(true);
      expect(cellButtons[0].getAttribute('aria-expanded')).toBe('true');
      expect(cellButtons[0].getAttribute('aria-controls')).toBe('gmp-pair-links-0');

      const details = getRoot().querySelector('#gmp-pair-links-0');
      expect(details).not.toBeNull();
      expect(normalizedText(details)).toContain('src/users.service.ts → route:GET:/api/users');
      expect(normalizedText(details)).toContain('/api/users');

      cellButtons[0].click();
      created.detectChanges();

      expect(component.expandedPairs().has('frontend=>backend')).toBe(false);
      expect(cellButtons[0].getAttribute('aria-expanded')).toBe('false');
      expect(getRoot().querySelector('#gmp-pair-links-0')).toBeNull();
    });

    it('toggles details from relationship card and triggers impact simulation from endpoint pill', async () => {
      const created = await mountWithWorkspaces([makeWorkspace()]);

      const detailsBtn = getRoot().querySelector<HTMLButtonElement>(
        'button[aria-label="Details anzeigen: Frontend Web nach Backend API (3)"]',
      );
      expect(detailsBtn).not.toBeNull();
      detailsBtn?.click();
      created.detectChanges();

      expect(component.expandedPairs().has('frontend=>backend')).toBe(true);

      const pill = getRoot().querySelector<HTMLButtonElement>(
        'app-graph-mp-matrix button.gmp-endpoint-pill[aria-label="Blast-Radius simulieren für GET /api/users"]',
      );
      expect(pill).not.toBeNull();
      pill?.click();

      const impactReq = httpMock.expectOne('/api/graph/multi-project/impact');
      expect(impactReq.request.method).toBe('POST');
      expect(impactReq.request.body).toEqual({
        workspaceIds: ['ws-1'],
        target: 'GET /api/users',
        maxDepth: 4,
      });
      impactReq.flush(makeImpactReport());
      await flushMicrotasks();
      created.detectChanges();

      expect(component.impactTargetInput).toBe('GET /api/users');
      expect(component.impactReport()?.riskLevel).toBe('high');
    });
  });

  describe('layer, edge relation, and cross-project filters', () => {
    it('filters unified graph by project layers, resets with Alle chip, and ignores empty IDs', async () => {
      const created = await mountWithWorkspaces([makeWorkspace()]);

      expect(component.filteredUnifiedGraph()?.nodeCount).toBe(7);
      expect(component.filteredUnifiedGraph()?.edgeCount).toBe(4);

      component.toggleCanvasLayer('');
      expect(component.visibleLayers().size).toBe(0);

      const layerGroup = getRoot().querySelector(
        '[role="group"][aria-label="Projekte im Canvas filtern"]',
      );
      expect(layerGroup).not.toBeNull();
      const layerButtons = Array.from(
        layerGroup!.querySelectorAll<HTMLButtonElement>('button.gmp-filter-chip'),
      );
      expect(layerButtons.length).toBe(4);
      expect(layerButtons[0].getAttribute('aria-pressed')).toBe('true');

      // Toggle Frontend Web and Backend API
      layerButtons[1].click();
      layerButtons[2].click();
      created.detectChanges();

      expect(component.isCanvasLayerActive('frontend')).toBe(true);
      expect(component.isCanvasLayerActive('backend')).toBe(true);
      expect(component.isCanvasLayerActive('shared')).toBe(false);
      expect(layerButtons[0].getAttribute('aria-pressed')).toBe('false');
      expect(layerButtons[1].classList.contains('gmp-filter-chip--active')).toBe(true);
      expect(component.filteredUnifiedGraph()?.nodeCount).toBe(5);
      expect(component.filteredUnifiedGraph()?.edgeCount).toBe(2);
      expect(normalizedText(getRoot())).toContain('5 Knoten · 2 Kanten');

      // Reset to all layers
      layerButtons[0].click();
      created.detectChanges();

      expect(component.visibleLayers().size).toBe(0);
      expect(layerButtons[0].getAttribute('aria-pressed')).toBe('true');
      expect(component.filteredUnifiedGraph()?.nodeCount).toBe(7);
      expect(component.filteredUnifiedGraph()?.edgeCount).toBe(4);
    });

    it('filters edges across all relation filter chips', async () => {
      const created = await mountWithWorkspaces([makeWorkspace()]);

      const relGroup = getRoot().querySelector(
        '[role="group"][aria-label="Kanten-Relationen filtern"]',
      );
      expect(relGroup).not.toBeNull();
      const relButtons = Array.from(
        relGroup!.querySelectorAll<HTMLButtonElement>('button.gmp-filter-chip'),
      );
      expect(relButtons.length).toBe(5);

      const expectedRelations: ReadonlyArray<{ index: number; relation: GraphEdge['relation'] }> = [
        { index: 1, relation: 'ROUTES_TO' },
        { index: 2, relation: 'IMPORTS' },
        { index: 3, relation: 'REFERENCES' },
        { index: 4, relation: 'CALLS' },
      ];

      for (const entry of expectedRelations) {
        relButtons[entry.index].click();
        created.detectChanges();

        expect(relButtons[entry.index].getAttribute('aria-pressed')).toBe('true');
        const filtered = component.filteredUnifiedGraph();
        expect(filtered?.edgeCount).toBe(1);
        expect(filtered?.edges[0].relation).toBe(entry.relation);
      }

      relButtons[0].click();
      created.detectChanges();
      expect(component.edgeFilter()).toBe('all');
      expect(component.filteredUnifiedGraph()?.edgeCount).toBe(4);
    });

    it('keeps only cross-project edges and preserves highlighted impact nodes when enabled', async () => {
      const created = await mountWithWorkspaces([makeWorkspace()]);

      const checkbox = getRoot().querySelector<HTMLInputElement>('z-checkbox input[type="checkbox"]');
      expect(checkbox).not.toBeNull();

      checkbox!.checked = true;
      checkbox!.dispatchEvent(new Event('change'));
      created.detectChanges();

      expect(component.crossProjectEdgesOnly()).toBe(true);
      const crossOnly = component.filteredUnifiedGraph();
      expect(crossOnly?.edgeCount).toBe(3);
      expect(crossOnly?.nodeCount).toBe(5);
      expect(crossOnly?.edges.some((e) => e.relation === 'CALLS')).toBe(false);

      // Impact highlights keep otherwise unconnected nodes visible
      component.impactAffectedIds.set(['frontend::src/local.util.ts']);
      created.detectChanges();

      expect(component.filteredUnifiedGraph()?.nodeCount).toBe(6);
      expect(
        component.filteredUnifiedGraph()?.nodes.some((n) => n.id === 'frontend::src/local.util.ts'),
      ).toBe(true);

      checkbox!.checked = false;
      checkbox!.dispatchEvent(new Event('change'));
      created.detectChanges();
      expect(component.crossProjectEdgesOnly()).toBe(false);
      expect(component.filteredUnifiedGraph()?.nodeCount).toBe(7);
      expect(component.filteredUnifiedGraph()?.edgeCount).toBe(4);
    });

    it('shows selected canvas node bar, runs simulation from it, and closes cleanly', async () => {
      const created = await mountWithWorkspaces([makeWorkspace()]);

      const nodeEl = getRoot().querySelector<SVGGElement>(
        'g.gc-node[aria-label="Knoten auswählen: users.go (server)"]',
      );
      expect(nodeEl).not.toBeNull();
      nodeEl?.dispatchEvent(new MouseEvent('click', { bubbles: true }));
      created.detectChanges();

      expect(component.selectedCanvasNode()?.id).toBe('backend::internal/server/users.go');
      expect(component.impactTargetInput).toBe('backend::internal/server/users.go');

      const bar = getRoot().querySelector('[role="region"][aria-label="Ausgewählter Knoten"]');
      expect(bar).not.toBeNull();
      expect(normalizedText(bar)).toContain('backend');
      expect(normalizedText(bar)).toContain('internal/server/users.go');

      findButtonByText(bar!, 'Blast-Radius simulieren').click();
      const impactReq = httpMock.expectOne('/api/graph/multi-project/impact');
      expect(impactReq.request.body).toEqual({
        workspaceIds: ['ws-1'],
        target: 'backend::internal/server/users.go',
        maxDepth: 4,
      });
      impactReq.flush(makeImpactReport());
      await flushMicrotasks();
      created.detectChanges();

      findButtonByText(bar!, 'Schließen').click();
      created.detectChanges();
      expect(component.selectedCanvasNode()).toBeNull();
      expect(getRoot().querySelector('[role="region"][aria-label="Ausgewählter Knoten"]')).toBeNull();
    });
  });

  describe('blast-radius impact simulation', () => {
    it('validates empty target input without sending HTTP requests', async () => {
      const created = await mountWithWorkspaces([makeWorkspace()]);
      component.impactTargetInput = '   ';

      await component.runImpactSimulation();
      created.detectChanges();

      expect(component.impactError()).toBe(
        'Bitte gib eine Datei, ein Symbol oder eine HTTP-Route als Ziel ein.',
      );
      expect(normalizedText(getRoot())).toContain('Blast-Radius-Simulation fehlgeschlagen');
      httpMock.expectNone('/api/graph/multi-project/impact');
    });

    it('simulates multi-project blast radius, groups affected nodes, highlights canvas, and clears highlights', async () => {
      const created = await mountWithWorkspaces([makeWorkspace()]);

      component.onImpactDepthChange('5');
      expect(component.impactMaxDepth()).toBe(5);
      component.onImpactDepthChange(0);
      component.onImpactDepthChange(7);
      component.onImpactDepthChange('invalid');
      expect(component.impactMaxDepth()).toBe(5);

      component.impactTargetInput = '  GET /api/users  ';
      const simPromise = component.runImpactSimulation();

      const req = httpMock.expectOne('/api/graph/multi-project/impact');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        workspaceIds: ['ws-1'],
        target: 'GET /api/users',
        maxDepth: 5,
      });

      const report = makeImpactReport();
      req.flush(report);
      await simPromise;
      created.detectChanges();

      expect(component.simulatingImpact()).toBe(false);
      expect(component.impactReport()).toEqual(report);
      expect(component.impactSeedIds()).toEqual(['backend::internal/server/users.go']);
      expect(component.impactAffectedIds()).toEqual([
        'shared::schemas/user.schema.ts',
        'frontend::src/local.util.ts',
        'frontend::src/users.service.ts',
        'backend::internal/server/helper.go',
      ]);
      expect(component.crossProjectRippleCount()).toBe(2);

      const groups = component.impactProjectGroups();
      expect(groups.map((g) => g.layerId)).toEqual(['backend', 'frontend', 'shared']);
      expect(groups[0].isSeedProject).toBe(true);
      expect(groups[0].layerName).toBe('Backend API');
      expect(groups[1].isSeedProject).toBe(false);
      expect(groups[1].items.map((item) => item.node.id)).toEqual([
        'frontend::src/users.service.ts',
        'frontend::src/local.util.ts',
      ]);

      expect(mockToast.success).toHaveBeenCalledWith(
        'Blast-Radius berechnet: 4 Knoten betroffen · Risiko Hoch',
      );
      expect(normalizedText(getRoot())).toContain('Blast-Radius aktiv: 1 Seeds · 4 betroffen');

      findButtonByText(getRoot(), 'Markierung leeren').click();
      created.detectChanges();
      expect(component.impactSeedIds()).toEqual([]);
      expect(component.impactAffectedIds()).toEqual([]);
    });

    it('sends workspaceId payload when running simulation in solution-layers mode', async () => {
      const ws = makeWorkspace({
        id: 'ws-sol',
        layers: [makeLayer({ id: 'api', name: 'API' }), makeLayer({ id: 'web', name: 'Web' })],
      });
      const created = await mountWithWorkspaces([ws]);

      const loadPromise = component.loadActiveSolutionLayers();
      const fedReq = httpMock.expectOne('/api/workspaces/ws-sol/graph/federated');
      fedReq.flush(makeRichMultiGraph({ workspaceId: 'ws-sol' }));
      await loadPromise;
      created.detectChanges();

      const quickPill = getRoot().querySelector<HTMLButtonElement>(
        '[role="group"][aria-label="Schnellauswahl für Blast-Radius-Ziele"] button.gmp-endpoint-pill',
      );
      expect(quickPill).not.toBeNull();
      quickPill?.click();

      const req = httpMock.expectOne('/api/graph/multi-project/impact');
      expect(req.request.body).toEqual({
        workspaceId: 'ws-sol',
        target: 'GET /api/users',
        maxDepth: 4,
      });
      req.flush(makeImpactReport({ riskLevel: 'low', riskScore: 20 }));
      await flushMicrotasks();
      created.detectChanges();

      expect(component.impactReport()?.riskLevel).toBe('low');
    });

    it('handles impact simulation errors and ignores stale responses', async () => {
      const created = await mountWithWorkspaces([makeWorkspace()]);

      component.impactTargetInput = 'GET /api/users';
      const firstSim = component.runImpactSimulation();
      const secondSim = component.runImpactSimulation();

      const reqs = httpMock.match('/api/graph/multi-project/impact');
      expect(reqs.length).toBe(2);

      reqs[1].flush(makeImpactReport({ summary: 'Aktuelles Ergebnis' }));
      await secondSim;
      reqs[0].flush(makeImpactReport({ summary: 'Veraltetes Ergebnis' }));
      await firstSim;
      created.detectChanges();

      expect(component.impactReport()?.summary).toBe('Aktuelles Ergebnis');

      const failingSim = component.runImpactSimulation();
      const failReq = httpMock.expectOne('/api/graph/multi-project/impact');
      failReq.flush(
        { error: 'Impact-Analyse fehlgeschlagen' },
        { status: 500, statusText: 'Server Error' },
      );
      await failingSim;
      created.detectChanges();

      expect(component.simulatingImpact()).toBe(false);
      expect(component.impactError()).toBe('Impact-Analyse fehlgeschlagen');
      expect(mockToast.error).toHaveBeenCalledWith('Impact-Analyse fehlgeschlagen');
    });

    it('caps quickImpactPills at 6 and copies recommended verification commands', async () => {
      const manyEndpoints = Array.from({ length: 8 }, (_, idx) => ({
        id: `ep-${idx}`,
        method: 'GET',
        path: `/api/resource-${idx}`,
        normPath: `/api/resource-${idx}`,
        group: 'resources',
        status: 'matched',
        backendLayer: 'backend',
        frontendCallers: [],
        mismatchDetails: [],
      }));
      const baseApi = makeApiConnections();
      const created = await mountWithWorkspaces(
        [makeWorkspace()],
        makeRichMultiGraph({
          apiConnections: {
            ...baseApi,
            endpoints: manyEndpoints,
          },
        }),
      );

      expect(component.impactTargetSuggestions().length).toBe(10);
      expect(component.quickImpactPills().length).toBe(6);

      const simPromise = component.runImpactSimulation.bind(component);
      component.impactTargetInput = 'GET /api/resource-0';
      const p = simPromise();
      const req = httpMock.expectOne('/api/graph/multi-project/impact');
      req.flush(makeImpactReport());
      await p;
      created.detectChanges();

      const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined);
      Object.defineProperty(navigator, 'clipboard', {
        value: { writeText },
        configurable: true,
      });
      Object.defineProperty(document, 'execCommand', {
        value: vi.fn<() => boolean>(() => false),
        configurable: true,
        writable: true,
      });

      const copyBtn = getRoot().querySelector<HTMLButtonElement>(
        'button[aria-label="Prüf-Befehl kopieren: go test ./internal/server/..."]',
      );
      expect(copyBtn).not.toBeNull();
      copyBtn?.click();
      await flushMicrotasks();

      expect(writeText).toHaveBeenCalledWith('go test ./internal/server/...');
      expect(mockToast.success).toHaveBeenCalledWith('Befehl in die Zwischenablage kopiert');

      writeText.mockRejectedValueOnce(new Error('denied'));
      copyBtn?.click();
      await flushMicrotasks();

      expect(mockToast.error).toHaveBeenCalledWith('Befehl konnte nicht kopiert werden.');
    });
  });

  describe('embedded API map and inspectNode output', () => {
    it('expands embedded API map without extra HTTP calls and emits inspectNode on inspection', async () => {
      const created = await mountWithWorkspaces([makeWorkspace()], makeRichMultiGraph(), 'ws-1');
      const emitted: string[] = [];
      const sub = component.inspectNode.subscribe((nodeId) => emitted.push(nodeId));

      try {
        expect(component.showEmbeddedApiMap()).toBe(false);
        expect(getRoot().querySelector('#gmp-embedded-api-map')).toBeNull();

        const toggleBtn = findButtonByText(getRoot(), 'Cross-Projekt API-Map öffnen');
        expect(toggleBtn.getAttribute('aria-expanded')).toBe('false');
        toggleBtn.click();
        created.detectChanges();

        expect(component.showEmbeddedApiMap()).toBe(true);
        expect(toggleBtn.getAttribute('aria-expanded')).toBe('true');
        expect(toggleBtn.getAttribute('aria-controls')).toBe('gmp-embedded-api-map');
        expect(getRoot().querySelector('#gmp-embedded-api-map')).not.toBeNull();

        const inspectBtn = findButtonByText(
          getRoot().querySelector('app-graph-api-endpoint-inspector')!,
          'Im Graph',
        );
        inspectBtn.click();
        created.detectChanges();

        expect(component.impactTargetInput).toBe('internal/server/users.go');
        expect(emitted).toEqual(['internal/server/users.go']);

        // Empty node ID is ignored without emitting or clearing impactTargetInput
        component.onApiMapNodeSelected('');
        expect(component.impactTargetInput).toBe('internal/server/users.go');
        expect(emitted).toEqual(['internal/server/users.go']);

        findButtonByText(getRoot(), 'API-Map ausblenden').click();
        created.detectChanges();
        expect(component.showEmbeddedApiMap()).toBe(false);
        expect(getRoot().querySelector('#gmp-embedded-api-map')).toBeNull();
      } finally {
        sub.unsubscribe();
      }
    });
  });
});
