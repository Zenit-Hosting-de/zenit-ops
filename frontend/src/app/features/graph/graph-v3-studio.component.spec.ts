import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type {
  ArchGuardReport,
  ArchRule,
  ArchViolation,
  CodeGraphSummary,
  GraphCommunity,
  GraphCommunityReport,
  GraphEdge,
  GraphExportResult,
  GraphHistoryDelta,
  GraphHistoryPoint,
  GraphHistoryReport,
  GraphNode,
  GraphSubgraphResult,
  MisplacedFile,
} from '../../core/models';
import { GraphV3StudioComponent } from './graph-v3-studio.component';
import type { GraphHighlightPayload } from './graph-v3-studio.util';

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
    subsystems: [
      { name: 'server', nodeCount: 10, edgeCount: 14, topNodes: [hub.id] },
      { name: 'graph', nodeCount: 8, edgeCount: 12, topNodes: ['file:internal/graph/index.go'] },
    ],
    godNodes: [hub],
    nodes: [hub],
    edges: [makeEdge()],
    estimatedTokenSavings: '80%',
    ...overrides,
  };
}

function makeArchRule(overrides: Partial<ArchRule> = {}): ArchRule {
  return {
    id: 'no-ui-db',
    name: 'Keine UI-zu-DB-Importe',
    description: 'Frontend darf nicht direkt auf DB-Packages zugreifen',
    kind: 'forbid_edge',
    severity: 'critical',
    fromPattern: 'frontend/**',
    toPattern: 'internal/db/**',
    relations: ['IMPORTS'],
    enabled: true,
    ...overrides,
  };
}

function makeArchViolation(overrides: Partial<ArchViolation> = {}): ArchViolation {
  return {
    ruleId: 'no-ui-db',
    ruleName: 'Keine UI-zu-DB-Importe',
    severity: 'critical',
    from: 'frontend/src/app/core/legacy.ts',
    to: 'internal/db/store.go',
    relation: 'IMPORTS',
    message: 'Unerlaubte Abhängigkeit erkannt',
    suggestion: 'REST-API-Service dazwischenschalten',
    ...overrides,
  };
}

function makeArchGuardReport(overrides: Partial<ArchGuardReport> = {}): ArchGuardReport {
  return {
    source: 'project_file',
    configPath: '.agent/arch-rules.json',
    complianceScore: 84,
    grade: 'B',
    passed: false,
    totalRules: 2,
    passedRules: 1,
    failedRules: 1,
    criticalCount: 1,
    warningCount: 0,
    rules: [
      makeArchRule(),
      makeArchRule({
        id: 'max-cycles-default',
        name: 'Maximal 0 Zyklen',
        description: undefined,
        kind: 'max_cycles',
        severity: 'warning',
        fromPattern: 'internal/**',
        toPattern: undefined,
        relations: undefined,
        threshold: 0,
        enabled: false,
      }),
    ],
    violations: [makeArchViolation()],
    summary: '1 Verstoß in 2 aktiven Regeln',
    checkedAt: '2026-12-27T12:00:00Z',
    ...overrides,
  };
}

function makeCommunity(overrides: Partial<GraphCommunity> = {}): GraphCommunity {
  return {
    id: 'comm-1',
    label: 'Server-Core',
    dominantSubsystem: 'server',
    nodeCount: 9,
    internalEdges: 16,
    externalEdges: 3,
    cohesion: 0.78,
    topNodes: [
      'internal/server/router.go',
      'internal/server/auth.go',
      'internal/server/health.go',
      'internal/server/ws.go',
    ],
    bridgeNodes: ['internal/server/bridge.go', 'internal/server/router.go'],
    subsystems: ['server', 'bus'],
    ...overrides,
  };
}

function makeMisplacedFile(overrides: Partial<MisplacedFile> = {}): MisplacedFile {
  return {
    nodeId: 'file:internal/misc/graph_helper.go',
    file: 'internal/misc/graph_helper.go',
    currentSubsystem: 'misc',
    suggestedSubsystem: 'graph',
    communityId: 'comm-1',
    externalAffinity: 0.82,
    reason: 'Teilt 82 % seiner Kanten mit dem Subsystem graph',
    ...overrides,
  };
}

function makeCommunityReport(overrides: Partial<GraphCommunityReport> = {}): GraphCommunityReport {
  return {
    modularity: 0.456,
    communityCount: 1,
    communities: [makeCommunity()],
    bridgeNodes: [
      makeNode({
        id: 'file:internal/server/bridge.go',
        file: 'internal/server/bridge.go',
        subsystem: 'server',
        degree: 14,
        inDegree: 6,
        outDegree: 8,
      }),
    ],
    misplacedFiles: [makeMisplacedFile()],
    summary: 'Klare Trennung zwischen API- und Graph-Clustern',
    ...overrides,
  };
}

function makeHistoryPoint(overrides: Partial<GraphHistoryPoint> = {}): GraphHistoryPoint {
  return {
    timestamp: '2026-12-27T10:00:00Z',
    headSha: 'abc1234def5678',
    branch: 'main',
    fileCount: 20,
    nodeCount: 50,
    edgeCount: 80,
    subsystemCount: 4,
    healthScore: 82,
    healthGrade: 'B',
    cycleCount: 1,
    orphanCount: 2,
    hotspotCount: 3,
    testCoverageHint: 0.65,
    modularity: 0.42,
    violationCount: 1,
    buildMs: 140,
    cacheHitRate: 0.75,
    topHubIds: ['hub-a.go', 'hub-b.go', 'hub-c.go', 'hub-d.go'],
    ...overrides,
  };
}

function makeHistoryDelta(overrides: Partial<GraphHistoryDelta> = {}): GraphHistoryDelta {
  return {
    hasBaseline: true,
    fromSha: '1111111aaaaaaa',
    toSha: '2222222bbbbbbb',
    filesDelta: 3,
    nodesDelta: 10,
    edgesDelta: 15,
    healthDelta: 6,
    cyclesDelta: -1,
    orphansDelta: 0,
    violationsDelta: -1,
    newHubs: ['internal/graph/hot.go', 'internal/server/dispatch.go'],
    trend: 'improving',
    summary: 'Architektur verbessert sich kontinuierlich',
    ...overrides,
  };
}

function makeHistoryReport(overrides: Partial<GraphHistoryReport> = {}): GraphHistoryReport {
  const older = makeHistoryPoint({
    timestamp: '2026-12-26T09:00:00Z',
    headSha: '1111111aaaaaaa',
    healthScore: 76,
    healthGrade: 'C',
    cycleCount: 2,
    cacheHitRate: undefined,
  });
  const newer = makeHistoryPoint({
    timestamp: '2026-12-27T11:30:00Z',
    headSha: '2222222bbbbbbb',
    healthScore: 82,
    healthGrade: 'B',
    cycleCount: 1,
    cacheHitRate: 0.75,
  });
  return {
    // Deliberately unsorted to verify chronological and newest-first computed signals.
    points: [newer, older],
    latest: newer,
    delta: makeHistoryDelta(),
    ...overrides,
  };
}

function makeSubgraphResult(overrides: Partial<GraphSubgraphResult> = {}): GraphSubgraphResult {
  const seed = makeNode({ id: 'file:internal/server/server.go' });
  const leaf = makeNode({ id: 'file:internal/store/db.go' });
  return {
    seeds: [seed],
    direction: 'both',
    maxHops: 2,
    nodes: [seed, leaf],
    edges: [makeEdge({ from: seed.id, to: leaf.id, relation: 'CALLS' })],
    entryPoints: [seed.id],
    leafNodes: [leaf.id],
    mermaid: 'flowchart LR\n  server-->db',
    summary: '2 Knoten um server.go extrahiert',
    ...overrides,
  };
}

function makeExportResult(overrides: Partial<GraphExportResult> = {}): GraphExportResult {
  return {
    format: 'mermaid',
    nodeCount: 12,
    edgeCount: 18,
    content: 'flowchart TD\n  A-->B',
    truncated: false,
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('GraphV3StudioComponent', () => {
  let fixture: ComponentFixture<GraphV3StudioComponent> | undefined;
  let component: GraphV3StudioComponent;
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

  const findButtonByText = (snippet: string): HTMLButtonElement | undefined =>
    Array.from(getRoot().querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
      btn.textContent?.includes(snippet),
    );

  const createComponentFixture = (): ComponentFixture<GraphV3StudioComponent> => {
    fixture = TestBed.createComponent(GraphV3StudioComponent);
    component = fixture.componentInstance;
    return fixture;
  };

  const mountAndLoadGuard = async (
    opts: {
      workspaceId?: string;
      layerId?: string;
      graph?: CodeGraphSummary | null;
      guardReport?: ArchGuardReport;
    } = {},
  ): Promise<ComponentFixture<GraphV3StudioComponent>> => {
    const wsId = opts.workspaceId ?? 'ws-1';
    const layer = opts.layerId ?? '';
    const qs = layer ? `?layer=${encodeURIComponent(layer)}` : '';

    const created = createComponentFixture();
    created.componentRef.setInput('workspaceId', wsId);
    if (opts.layerId !== undefined) {
      created.componentRef.setInput('layerId', opts.layerId);
    }
    if (opts.graph !== undefined) {
      created.componentRef.setInput('graph', opts.graph);
    }
    created.detectChanges();

    const req = httpMock.expectOne(`/api/workspaces/${wsId}/graph/arch-guard${qs}`);
    expect(req.request.method).toBe('GET');
    req.flush(opts.guardReport ?? makeArchGuardReport());

    await flushMicrotasks();
    created.detectChanges();
    return created;
  };

  const switchToViewAndFlush = async (
    view: 'communities' | 'history' | 'export',
    opts: {
      wsId?: string;
      layer?: string;
      communityReport?: GraphCommunityReport;
      historyReport?: GraphHistoryReport;
    } = {},
  ): Promise<void> => {
    const wsId = opts.wsId ?? 'ws-1';
    const qs = opts.layer ? `?layer=${encodeURIComponent(opts.layer)}` : '';

    component.onViewChange(view);
    fixture?.detectChanges();

    if (view === 'communities') {
      const req = httpMock.expectOne(`/api/workspaces/${wsId}/graph/communities${qs}`);
      expect(req.request.method).toBe('GET');
      req.flush(opts.communityReport ?? makeCommunityReport());
      await flushMicrotasks();
      fixture?.detectChanges();
    } else if (view === 'history') {
      const params = new URLSearchParams({ limit: '30' });
      if (opts.layer) params.set('layer', opts.layer);
      const req = httpMock.expectOne(
        `/api/workspaces/${wsId}/graph/history?${params.toString()}`,
      );
      expect(req.request.method).toBe('GET');
      req.flush(opts.historyReport ?? makeHistoryReport());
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
      imports: [GraphV3StudioComponent],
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
      expect(component.activeView()).toBe('guard');
      expect(component.quickSeedSuggestions()).toEqual([]);
      expect(component.availableSubsystems()).toEqual([]);
      expect(component.historyChronological()).toEqual([]);
      expect(component.historyNewestFirst()).toEqual([]);
      expect(getRoot().querySelector('app-graph-v3-guard-panel')).not.toBeNull();
      expect(getRoot().textContent).toContain('Noch kein Guardrail-Bericht geladen');

      component.refreshActiveView();
      httpMock.expectNone((req) => req.url.includes('/graph/'));
    });

    it('loads architecture guardrails on mount with encoded layerId and clones rules', async () => {
      const rule = makeArchRule();
      const report = makeArchGuardReport({
        source: 'smart_defaults',
        grade: '',
        complianceScore: 100,
        passed: true,
        violations: [],
        rules: [rule],
      });
      const created = createComponentFixture();
      created.componentRef.setInput('workspaceId', 'ws-42');
      created.componentRef.setInput('layerId', 'api/v1 core');
      created.detectChanges();

      expect(component.loadingGuard()).toBe(true);
      expect(component.isActiveViewLoading()).toBe(true);

      const req = httpMock.expectOne('/api/workspaces/ws-42/graph/arch-guard?layer=api%2Fv1%20core');
      expect(req.request.method).toBe('GET');
      req.flush(report);

      await flushMicrotasks();
      created.detectChanges();

      expect(component.loadingGuard()).toBe(false);
      expect(component.guardError()).toBe('');
      expect(component.rulesDirty()).toBe(false);
      expect(component.editableRules()).toEqual([rule]);
      expect(component.editableRules()[0]).not.toBe(rule);

      const text = getRoot().textContent ?? '';
      expect(text).toContain('Guardrails: — (100/100)');
      expect(text).toContain('Smart-Defaults (automatisch)');
      expect(text).toContain('Alle Architektur-Guardrails bestanden');
    });

    it('derives quickSeedSuggestions capped at 6 and filters empty availableSubsystems', async () => {
      const godNodes = Array.from({ length: 8 }, (_, idx) =>
        makeNode({ id: `file:god-${idx + 1}.go` }),
      );
      const created = await mountAndLoadGuard({
        graph: makeGraph({
          godNodes,
          nodes: [makeNode({ id: 'file:fallback.go' })],
          subsystems: [
            { name: 'api', nodeCount: 4, edgeCount: 6, topNodes: [] },
            { name: '', nodeCount: 1, edgeCount: 0, topNodes: [] },
            { name: 'graph', nodeCount: 5, edgeCount: 8, topNodes: [] },
          ],
        }),
      });

      expect(component.quickSeedSuggestions().map((n) => n.id)).toEqual([
        'file:god-1.go',
        'file:god-2.go',
        'file:god-3.go',
        'file:god-4.go',
        'file:god-5.go',
        'file:god-6.go',
      ]);
      expect(component.availableSubsystems()).toEqual(['api', 'graph']);

      const plainNodes = Array.from({ length: 7 }, (_, idx) =>
        makeNode({ id: `file:node-${idx + 1}.go` }),
      );
      created.componentRef.setInput(
        'graph',
        makeGraph({ godNodes: [], nodes: plainNodes, subsystems: [] }),
      );
      created.detectChanges();

      expect(component.quickSeedSuggestions()).toHaveLength(6);
      expect(component.quickSeedSuggestions()[0].id).toBe('file:node-1.go');
      expect(component.availableSubsystems()).toEqual([]);

      created.componentRef.setInput('graph', null);
      created.detectChanges();
      expect(component.quickSeedSuggestions()).toEqual([]);
      expect(component.availableSubsystems()).toEqual([]);
    });

    it('resets all reports, rules, and errors when workspaceId or layerId changes', async () => {
      const created = await mountAndLoadGuard({ workspaceId: 'ws-1', layerId: '' });
      component.rulesDirty.set(true);
      component.communityReport.set(makeCommunityReport());
      component.historyReport.set(makeHistoryReport());
      component.subgraphResult.set(makeSubgraphResult());
      component.exportResult.set(makeExportResult());
      component.guardError.set('old guard error');
      component.communityError.set('old community error');
      component.historyError.set('old history error');
      component.subgraphError.set('old subgraph error');
      component.exportError.set('old export error');

      created.componentRef.setInput('layerId', 'frontend');
      created.detectChanges();

      expect(component.guardReport()).toBeNull();
      expect(component.editableRules()).toEqual([]);
      expect(component.rulesDirty()).toBe(false);
      expect(component.communityReport()).toBeNull();
      expect(component.historyReport()).toBeNull();
      expect(component.subgraphResult()).toBeNull();
      expect(component.exportResult()).toBeNull();
      expect(component.guardError()).toBe('');
      expect(component.communityError()).toBe('');
      expect(component.historyError()).toBe('');
      expect(component.subgraphError()).toBe('');
      expect(component.exportError()).toBe('');

      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/arch-guard?layer=frontend');
      req.flush(makeArchGuardReport({ complianceScore: 95, grade: 'A', passed: true }));

      await flushMicrotasks();
      created.detectChanges();

      expect(component.guardReport()?.complianceScore).toBe(95);
    });

    it('records initial graph stamp without refetch and reloads analysis caches on rebuild', async () => {
      const created = await mountAndLoadGuard({ graph: null });
      component.communityReport.set(makeCommunityReport());
      component.historyReport.set(makeHistoryReport());
      component.subgraphResult.set(makeSubgraphResult());
      component.exportResult.set(makeExportResult());

      created.componentRef.setInput('graph', makeGraph({ generatedAt: '2026-12-27T12:00:00Z' }));
      created.detectChanges();
      httpMock.expectNone('/api/workspaces/ws-1/graph/arch-guard');

      created.componentRef.setInput('graph', makeGraph({ generatedAt: '2026-12-27T12:05:00Z' }));
      created.detectChanges();

      expect(component.guardReport()).toBeNull();
      expect(component.communityReport()).toBeNull();
      expect(component.historyReport()).toBeNull();
      expect(component.subgraphResult()).not.toBeNull();
      expect(component.exportResult()).not.toBeNull();

      const rebuildReq = httpMock.expectOne('/api/workspaces/ws-1/graph/arch-guard');
      rebuildReq.flush(makeArchGuardReport({ complianceScore: 91, grade: 'A', passed: true }));

      await flushMicrotasks();
      created.detectChanges();

      expect(component.guardReport()?.complianceScore).toBe(91);
    });
  });

  describe('sub-view navigation, loading state, and refresh', () => {
    it('switches across all four sub-views via segment buttons and caches loaded views', async () => {
      await mountAndLoadGuard();

      const buttons = getSegmentButtons();
      expect(buttons).toHaveLength(4);
      expect(buttons[0].getAttribute('aria-pressed')).toBe('true');
      expect(getRoot().querySelector('app-graph-v3-guard-panel')).not.toBeNull();

      buttons[1].click();
      fixture?.detectChanges();
      expect(component.activeView()).toBe('communities');
      expect(buttons[1].getAttribute('aria-pressed')).toBe('true');
      expect(getRoot().querySelector('app-graph-v3-communities-panel')).not.toBeNull();

      const commReq = httpMock.expectOne('/api/workspaces/ws-1/graph/communities');
      commReq.flush(makeCommunityReport({ modularity: 0.456 }));
      await flushMicrotasks();
      fixture?.detectChanges();
      expect(getRoot().textContent).toContain('Q = 0,456');

      buttons[2].click();
      fixture?.detectChanges();
      expect(component.activeView()).toBe('history');
      expect(getRoot().querySelector('app-graph-v3-history-panel')).not.toBeNull();

      const histReq = httpMock.expectOne('/api/workspaces/ws-1/graph/history?limit=30');
      histReq.flush(makeHistoryReport());
      await flushMicrotasks();
      fixture?.detectChanges();

      buttons[3].click();
      fixture?.detectChanges();
      expect(component.activeView()).toBe('export');
      expect(getRoot().querySelector('app-graph-v3-export-panel')).not.toBeNull();
      httpMock.expectNone((req) => req.url.includes('/graph/'));

      // Returning to already-loaded views reuses cached reports without issuing HTTP calls.
      buttons[0].click();
      fixture?.detectChanges();
      buttons[1].click();
      fixture?.detectChanges();
      buttons[2].click();
      fixture?.detectChanges();
      httpMock.expectNone((req) => req.url.includes('/graph/'));
    });

    it('ignores unsupported view identifiers in onViewChange', async () => {
      await mountAndLoadGuard();

      component.onViewChange('export');
      expect(component.activeView()).toBe('export');

      component.onViewChange('unknown-tab');
      expect(component.activeView()).toBe('export');
    });

    it('tracks isActiveViewLoading per sub-view and refreshes active view via button click', async () => {
      await mountAndLoadGuard();

      component.savingRules.set(true);
      expect(component.isActiveViewLoading()).toBe(true);
      component.savingRules.set(false);
      expect(component.isActiveViewLoading()).toBe(false);

      await switchToViewAndFlush('communities');
      component.loadingCommunities.set(true);
      expect(component.isActiveViewLoading()).toBe(true);
      component.loadingCommunities.set(false);

      const refreshBtn = findButtonByText('Aktualisieren');
      expect(refreshBtn).toBeDefined();
      refreshBtn?.click();

      const refreshReq = httpMock.expectOne('/api/workspaces/ws-1/graph/communities');
      refreshReq.flush(makeCommunityReport({ modularity: 0.612 }));
      await flushMicrotasks();
      expect(component.communityReport()?.modularity).toBe(0.612);

      await switchToViewAndFlush('history');
      component.loadingHistory.set(true);
      expect(component.isActiveViewLoading()).toBe(true);
      component.loadingHistory.set(false);

      component.onViewChange('export');
      fixture?.detectChanges();
      component.extractingSubgraph.set(true);
      expect(component.isActiveViewLoading()).toBe(true);
      component.extractingSubgraph.set(false);
      component.exportingDiagram.set(true);
      expect(component.isActiveViewLoading()).toBe(true);
      component.exportingDiagram.set(false);
      expect(component.isActiveViewLoading()).toBe(false);
    });
  });

  describe('architecture guardrails (view 1)', () => {
    it('surfaces load errors, ignores empty workspaceId, and discards stale guard responses', async () => {
      const created = createComponentFixture();
      created.componentRef.setInput('workspaceId', 'ws-1');
      created.detectChanges();

      const initialReq = httpMock.expectOne('/api/workspaces/ws-1/graph/arch-guard');
      initialReq.flush(
        { error: 'Guardrails offline' },
        { status: 503, statusText: 'Service Unavailable' },
      );
      await flushMicrotasks();
      created.detectChanges();

      expect(component.loadingGuard()).toBe(false);
      expect(component.guardError()).toBe('Guardrails offline');
      expect(getRoot().textContent).toContain('Architektur-Guardrails konnten nicht geladen werden');
      expect(getRoot().textContent).toContain('Guardrails offline');

      await component.loadArchGuard('', '');
      httpMock.expectNone('/api/workspaces//graph/arch-guard');

      const staleLoad = component.loadArchGuard('ws-1', '');
      const staleReq = httpMock.expectOne('/api/workspaces/ws-1/graph/arch-guard');

      const freshLoad = component.loadArchGuard('ws-1', '');
      const freshReq = httpMock.expectOne('/api/workspaces/ws-1/graph/arch-guard');

      freshReq.flush(makeArchGuardReport({ grade: 'A', complianceScore: 98, passed: true }));
      await freshLoad;

      staleReq.flush({ error: 'Veralteter Fehler' }, { status: 500, statusText: 'Server Error' });
      await staleLoad;

      expect(component.guardError()).toBe('');
      expect(component.guardReport()?.grade).toBe('A');
      expect(component.guardReport()?.complianceScore).toBe(98);
      expect(component.loadingGuard()).toBe(false);
    });

    it('validates new rules, applies default thresholds, and ignores invalid options', async () => {
      vi.spyOn(Date, 'now').mockReturnValue(1700000000000);
      await mountAndLoadGuard();

      component.addRule();
      expect(toastMock.warning).toHaveBeenCalledWith('Bitte einen Regelnamen eingeben.');
      expect(component.rulesDirty()).toBe(false);

      component.newRuleName.set('UI sperren');
      component.newRuleFromPattern.set('frontend/**');
      component.addRule();
      expect(toastMock.warning).toHaveBeenCalledWith(
        'Für „forbid_edge“ werden sowohl Quell-Muster (fromPattern) als auch Ziel-Muster (toPattern) benötigt.',
      );

      component.newRuleToPattern.set('internal/repo/**');
      component.onNewRuleSeverityChange('critical');
      component.onNewRuleSeverityChange('invalid-severity');
      expect(component.newRuleSeverity()).toBe('critical');

      component.addRule();
      const addedEdgeRule = component.editableRules().at(-1);
      expect(addedEdgeRule).toEqual({
        id: `ui-sperren-${(1700000000000).toString(36).slice(-4)}`,
        name: 'UI sperren',
        kind: 'forbid_edge',
        severity: 'critical',
        fromPattern: 'frontend/**',
        toPattern: 'internal/repo/**',
        threshold: undefined,
        enabled: true,
      });
      expect(component.rulesDirty()).toBe(true);
      expect(component.newRuleName()).toBe('');
      expect(component.newRuleFromPattern()).toBe('');
      expect(component.newRuleToPattern()).toBe('');
      expect(toastMock.info).toHaveBeenCalledWith(
        'Regel „UI sperren“ hinzugefügt — bitte speichern, um sie anzuwenden.',
      );

      component.onNewRuleKindChange('max_cycles');
      expect(component.newRuleThreshold()).toBe(0);
      component.onNewRuleKindChange('max_fan_out');
      expect(component.newRuleThreshold()).toBe(15);
      component.onNewRuleKindChange('max_complexity');
      expect(component.newRuleThreshold()).toBe(25);
      component.onNewRuleKindChange('require_tests');
      expect(component.newRuleThreshold()).toBe(1);
      component.onNewRuleKindChange('invalid-kind');
      expect(component.newRuleKind()).toBe('require_tests');
      component.onNewRuleKindChange('forbid_edge');
      expect(component.newRuleKind()).toBe('forbid_edge');
      expect(component.newRuleThreshold()).toBe(1);

      component.onNewRuleKindChange('max_fan_out');
      component.newRuleName.set('Fan-Out Limit');
      component.newRuleThreshold.set(null);
      component.addRule();
      const addedMetricRule = component.editableRules().at(-1);
      expect(addedMetricRule?.kind).toBe('max_fan_out');
      expect(addedMetricRule?.toPattern).toBeUndefined();
      expect(addedMetricRule?.threshold).toBe(0);
    });

    it('submits the new-rule form, toggles/deletes rules, and discards unsaved edits via DOM', async () => {
      vi.spyOn(Date, 'now').mockReturnValue(1700000000123);
      await mountAndLoadGuard();
      await fixture?.whenStable();

      const nameInput = getRoot().querySelector<HTMLInputElement>('input[name="newRuleName"]');
      const kindSelect = getRoot().querySelector<HTMLSelectElement>('select[name="newRuleKind"]');
      const sevSelect = getRoot().querySelector<HTMLSelectElement>(
        'select[name="newRuleSeverity"]',
      );
      const fromInput = getRoot().querySelector<HTMLInputElement>(
        'input[name="newRuleFromPattern"]',
      );
      const toInput = getRoot().querySelector<HTMLInputElement>('input[name="newRuleToPattern"]');
      const thresholdInput = getRoot().querySelector<HTMLInputElement>(
        'input[name="newRuleThreshold"]',
      );

      expect(nameInput).not.toBeNull();
      expect(kindSelect).not.toBeNull();
      expect(sevSelect).not.toBeNull();
      expect(fromInput).not.toBeNull();
      expect(toInput?.disabled).toBe(false);
      expect(thresholdInput?.disabled).toBe(true);

      if (kindSelect) {
        kindSelect.value = 'max_complexity';
        kindSelect.dispatchEvent(new Event('change'));
      }
      if (sevSelect) {
        sevSelect.value = 'info';
        sevSelect.dispatchEvent(new Event('change'));
      }
      fixture?.detectChanges();
      await fixture?.whenStable();

      expect(component.newRuleKind()).toBe('max_complexity');
      expect(component.newRuleSeverity()).toBe('info');
      expect(component.newRuleThreshold()).toBe(25);
      expect(toInput?.disabled).toBe(true);
      expect(thresholdInput?.disabled).toBe(false);

      if (nameInput) {
        nameInput.value = 'Komplexitätslimit';
        nameInput.dispatchEvent(new Event('input'));
      }
      if (fromInput) {
        fromInput.value = 'internal/graph/**';
        fromInput.dispatchEvent(new Event('input'));
      }
      fixture?.detectChanges();
      await fixture?.whenStable();

      const submitBtn = findButtonByText('Regel zur Liste hinzufügen');
      expect(submitBtn).toBeDefined();
      submitBtn?.click();
      fixture?.detectChanges();
      await fixture?.whenStable();

      expect(component.editableRules()).toHaveLength(3);
      expect(component.rulesDirty()).toBe(true);
      expect(getRoot().textContent).toContain('Ungespeicherte Änderungen');

      const toggleInput = getRoot().querySelector<HTMLInputElement>(
        'z-toggle input[role="switch"]',
      );
      expect(toggleInput).not.toBeNull();
      toggleInput?.click();
      fixture?.detectChanges();
      expect(component.editableRules()[0].enabled).toBe(false);

      const deleteBtn = findButtonByText('Löschen');
      expect(deleteBtn).toBeDefined();
      deleteBtn?.click();
      fixture?.detectChanges();
      expect(component.editableRules()).toHaveLength(2);

      const resetBtn = findButtonByText('Verwerfen');
      expect(resetBtn).toBeDefined();
      resetBtn?.click();
      fixture?.detectChanges();

      expect(component.rulesDirty()).toBe(false);
      expect(component.editableRules()).toHaveLength(2);
      expect(component.editableRules()[0].enabled).toBe(true);

      component.guardReport.set(null);
      component.rulesDirty.set(true);
      component.resetEditableRules();
      expect(component.rulesDirty()).toBe(true);
    });

    it('saves edited rules via PUT and handles success and failure states', async () => {
      await mountAndLoadGuard({ layerId: 'backend' });
      component.toggleRuleEnabled('no-ui-db', false);
      expect(component.rulesDirty()).toBe(true);

      const savePromise = component.saveArchRules();
      const saveReq = httpMock.expectOne('/api/workspaces/ws-1/graph/arch-guard/rules');
      expect(saveReq.request.method).toBe('PUT');
      expect(saveReq.request.body).toEqual({
        rules: component.editableRules(),
        layer: 'backend',
      });
      saveReq.flush(
        makeArchGuardReport({
          grade: 'A',
          complianceScore: 96,
          passed: true,
          violations: [],
          rules: [makeArchRule({ enabled: false })],
        }),
      );
      await savePromise;
      fixture?.detectChanges();

      expect(component.savingRules()).toBe(false);
      expect(component.rulesDirty()).toBe(false);
      expect(component.guardReport()?.grade).toBe('A');
      expect(toastMock.success).toHaveBeenCalledWith(
        'Regeln in .agent/arch-rules.json gespeichert · Compliance A (96/100)',
      );

      const failPromise = component.saveArchRules();
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/graph/arch-guard/rules');
      failReq.flush({ error: 'Datei schreibgeschützt' }, { status: 403, statusText: 'Forbidden' });
      await failPromise;
      fixture?.detectChanges();

      expect(component.savingRules()).toBe(false);
      expect(component.guardError()).toBe('Datei schreibgeschützt');
      expect(toastMock.error).toHaveBeenCalledWith('Datei schreibgeschützt');

      fixture?.componentRef.setInput('workspaceId', '');
      await component.saveArchRules();
      httpMock.expectNone('/api/workspaces//graph/arch-guard/rules');
    });

    it('renders violations table and emits highlight and inspect events', async () => {
      await mountAndLoadGuard({
        guardReport: makeArchGuardReport({
          violations: [
            makeArchViolation(),
            makeArchViolation({
              ruleId: 'max-cycles',
              ruleName: 'Zykluslimit',
              from: 'internal/a.go',
              to: undefined,
              relation: undefined,
            }),
          ],
        }),
      });

      expect(getRoot().querySelector('z-table-container table')).not.toBeNull();
      expect(getRoot().querySelector('caption')?.textContent).toContain(
        'Architektur-Regelverstöße',
      );

      const highlights: GraphHighlightPayload[] = [];
      const inspected: string[] = [];
      component.highlightNodes.subscribe((p) => highlights.push(p));
      component.inspectNode.subscribe((id) => inspected.push(id));

      const linkBtn = getRoot().querySelector<HTMLButtonElement>('button.gv3-link-btn');
      expect(linkBtn).not.toBeNull();
      linkBtn?.click();
      expect(inspected).toEqual(['frontend/src/app/core/legacy.ts']);

      const showOneBtn = findButtonByText('Im Graph zeigen');
      expect(showOneBtn).toBeDefined();
      showOneBtn?.click();
      expect(highlights.at(-1)).toEqual({
        seeds: ['frontend/src/app/core/legacy.ts'],
        affected: ['frontend/src/app/core/legacy.ts', 'internal/db/store.go'],
      });
      expect(toastMock.info).toHaveBeenCalledWith(
        'Verstoß „Keine UI-zu-DB-Importe“ im Graph hervorgehoben',
      );

      const showAllBtn = findButtonByText('Alle im Graph zeigen');
      expect(showAllBtn).toBeDefined();
      showAllBtn?.click();
      expect(highlights.at(-1)).toEqual({
        seeds: ['frontend/src/app/core/legacy.ts', 'internal/a.go'],
        affected: ['frontend/src/app/core/legacy.ts', 'internal/db/store.go', 'internal/a.go'],
      });
      expect(toastMock.info).toHaveBeenCalledWith('3 betroffene Knoten im Graph hervorgehoben');

      const countBeforeEmpty = highlights.length;
      component.highlightAllViolations([
        makeArchViolation({ from: '', to: undefined }),
      ]);
      expect(highlights).toHaveLength(countBeforeEmpty);
    });
  });

  describe('communities and misplaced files (view 2)', () => {
    it('renders community data, handles empty sub-lists, and emits highlight/inspect payloads', async () => {
      await mountAndLoadGuard();
      await switchToViewAndFlush('communities');

      const text = getRoot().textContent ?? '';
      expect(text).toContain('Modularität Q: 0,456');
      expect(text).toContain('Server-Core');
      expect(text).toContain('internal/misc/graph_helper.go');

      const highlights: GraphHighlightPayload[] = [];
      const inspected: string[] = [];
      component.highlightNodes.subscribe((p) => highlights.push(p));
      component.inspectNode.subscribe((id) => inspected.push(id));

      const commBtn = getRoot().querySelector<HTMLButtonElement>('button.gv3-card-primary-btn');
      commBtn?.click();
      expect(highlights.at(-1)).toEqual({
        seeds: [
          'internal/server/router.go',
          'internal/server/auth.go',
          'internal/server/health.go',
        ],
        affected: [
          'internal/server/router.go',
          'internal/server/auth.go',
          'internal/server/health.go',
          'internal/server/ws.go',
          'internal/server/bridge.go',
        ],
      });
      expect(toastMock.info).toHaveBeenCalledWith('Community „Server-Core“ im Graph hervorgehoben');

      component.highlightCommunity(makeCommunity({ topNodes: [], bridgeNodes: [] }));
      expect(highlights).toHaveLength(1);

      const bridgeBtn = findButtonByText('Alle markieren');
      bridgeBtn?.click();
      expect(highlights.at(-1)).toEqual({
        seeds: ['file:internal/server/bridge.go'],
        affected: ['file:internal/server/bridge.go'],
      });
      component.highlightBridgeNodes([]);
      expect(highlights).toHaveLength(2);

      component.highlightMisplaced(makeMisplacedFile({ nodeId: '' }));
      expect(highlights).toHaveLength(2);
      expect(inspected).toHaveLength(0);

      const showMisplacedBtn = findButtonByText('Im Graph zeigen');
      showMisplacedBtn?.click();
      expect(highlights.at(-1)).toEqual({
        seeds: ['file:internal/misc/graph_helper.go'],
        affected: ['file:internal/misc/graph_helper.go'],
      });
      expect(inspected).toEqual(['file:internal/misc/graph_helper.go']);

      const clearBtn = findButtonByText('Markierung zurücksetzen');
      clearBtn?.click();
      expect(highlights.at(-1)).toEqual({ seeds: [], affected: [] });

      component.communityReport.set(
        makeCommunityReport({ communities: [], misplacedFiles: [], bridgeNodes: [] }),
      );
      fixture?.detectChanges();
      const emptyText = getRoot().textContent ?? '';
      expect(emptyText).toContain('Keine Communities gefunden');
      expect(emptyText).toContain('Keine fehlplatzierten Dateien erkannt');
      expect(emptyText).toContain('Keine ausgeprägten Cluster-Brücken-Knoten vorhanden.');
    });

    it('surfaces community errors, skips empty workspaceId, and ignores stale responses', async () => {
      await mountAndLoadGuard();

      component.onViewChange('communities');
      fixture?.detectChanges();
      expect(component.loadingCommunities()).toBe(true);
      fixture?.detectChanges();
      expect(getRoot().textContent).not.toContain('Noch keine Community-Daten geladen');

      const firstReq = httpMock.expectOne('/api/workspaces/ws-1/graph/communities');
      firstReq.flush(
        { error: 'Cluster-Engine ausgefallen' },
        { status: 500, statusText: 'Server Error' },
      );
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loadingCommunities()).toBe(false);
      expect(component.communityError()).toBe('Cluster-Engine ausgefallen');
      expect(getRoot().textContent).toContain('Community-Analyse konnte nicht geladen werden');
      expect(getRoot().textContent).toContain('Cluster-Engine ausgefallen');
      expect(getRoot().textContent).toContain('Noch keine Community-Daten geladen');

      await component.loadCommunities('', '');
      httpMock.expectNone('/api/workspaces//graph/communities');

      const stale = component.loadCommunities('ws-1', '');
      const staleReq = httpMock.expectOne('/api/workspaces/ws-1/graph/communities');
      const fresh = component.loadCommunities('ws-1', '');
      const freshReq = httpMock.expectOne('/api/workspaces/ws-1/graph/communities');

      freshReq.flush(makeCommunityReport({ modularity: 0.512 }));
      await fresh;
      staleReq.flush({ error: 'Veralteter Cluster-Fehler' }, { status: 500, statusText: 'Error' });
      await stale;

      expect(component.communityError()).toBe('');
      expect(component.communityReport()?.modularity).toBe(0.512);
      expect(component.loadingCommunities()).toBe(false);
    });
  });

  describe('history and architecture drift (view 3)', () => {
    it('loads history with layer param, sorts points accurately, and handles checkpoint selection', async () => {
      await mountAndLoadGuard({ layerId: 'core' });
      await switchToViewAndFlush('history', { layer: 'core' });

      expect(component.selectedCheckpointTs()).toBe('2026-12-27T11:30:00Z');
      expect(component.historyChronological().map((p) => p.headSha)).toEqual([
        '1111111aaaaaaa',
        '2222222bbbbbbb',
      ]);
      expect(component.historyNewestFirst().map((p) => p.headSha)).toEqual([
        '2222222bbbbbbb',
        '1111111aaaaaaa',
      ]);
      // Underlying report order must remain untouched.
      expect(component.historyReport()?.points[0].headSha).toBe('2222222bbbbbbb');

      const text = getRoot().textContent ?? '';
      expect(text).toContain('Architektur-Trend: Verbessernd');
      expect(text).toContain('1111111');
      expect(text).toContain('2222222');
      expect(text).toContain('Verstöße -1');
      expect(getRoot().querySelector('z-table-container table')).not.toBeNull();
      expect(getRoot().querySelector('caption')?.textContent).toContain(
        'Historische Graph-Checkpoints',
      );

      const highlights: GraphHighlightPayload[] = [];
      const inspected: string[] = [];
      component.highlightNodes.subscribe((p) => highlights.push(p));
      component.inspectNode.subscribe((id) => inspected.push(id));

      const trendBtns = Array.from(getRoot().querySelectorAll<HTMLButtonElement>('button.gv3-trend-col'));
      expect(trendBtns).toHaveLength(2);
      expect(trendBtns[1].getAttribute('aria-pressed')).toBe('true');

      trendBtns[0].click();
      fixture?.detectChanges();
      expect(component.selectedCheckpointTs()).toBe('2026-12-26T09:00:00Z');
      expect(highlights.at(-1)).toEqual({
        seeds: ['hub-a.go', 'hub-b.go', 'hub-c.go'],
        affected: ['hub-a.go', 'hub-b.go', 'hub-c.go', 'hub-d.go'],
      });

      const countBeforeEmpty = highlights.length;
      component.selectCheckpoint(makeHistoryPoint({ timestamp: '2026-12-25T08:00:00Z', topHubIds: [] }));
      expect(component.selectedCheckpointTs()).toBe('2026-12-25T08:00:00Z');
      expect(highlights).toHaveLength(countBeforeEmpty);

      const hubsBtn = findButtonByText('Im Graph zeigen');
      hubsBtn?.click();
      expect(highlights.at(-1)).toEqual({
        seeds: ['internal/graph/hot.go', 'internal/server/dispatch.go'],
        affected: ['internal/graph/hot.go', 'internal/server/dispatch.go'],
      });
      component.highlightNewHubs([]);
      expect(highlights).toHaveLength(countBeforeEmpty + 1);

      const hubChip = getRoot().querySelector<HTMLButtonElement>('button.gv3-chip-btn');
      hubChip?.click();
      expect(inspected).toEqual(['internal/graph/hot.go']);

      component.historyReport.set(
        makeHistoryReport({
          points: [],
          latest: undefined,
          delta: makeHistoryDelta({ violationsDelta: 0, newHubs: [] }),
        }),
      );
      fixture?.detectChanges();
      const emptyText = getRoot().textContent ?? '';
      expect(emptyText).toContain('Noch keine historischen Checkpoints vorhanden');
      expect(emptyText).not.toContain('Verstöße 0');
    });

    it('surfaces history load errors, skips empty workspaceId, and ignores stale responses', async () => {
      await mountAndLoadGuard();

      component.onViewChange('history');
      fixture?.detectChanges();
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/graph/history?limit=30');
      failReq.flush({ error: 'Verlauf gesperrt' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loadingHistory()).toBe(false);
      expect(component.historyError()).toBe('Verlauf gesperrt');
      expect(getRoot().textContent).toContain('Verlaufsdaten konnten nicht geladen werden');
      expect(getRoot().textContent).toContain('Verlauf gesperrt');
      expect(getRoot().textContent).toContain('Noch keine Verlaufsdaten geladen');

      await component.loadHistory('', '');
      httpMock.expectNone((req) => req.url.includes('/graph/history'));

      const stale = component.loadHistory('ws-1', '');
      const staleReq = httpMock.expectOne('/api/workspaces/ws-1/graph/history?limit=30');
      const fresh = component.loadHistory('ws-1', '');
      const freshReq = httpMock.expectOne('/api/workspaces/ws-1/graph/history?limit=30');

      const freshPt = makeHistoryPoint({ timestamp: '2026-12-27T13:00:00Z', healthScore: 93 });
      freshReq.flush(makeHistoryReport({ points: [freshPt], latest: freshPt }));
      await fresh;

      staleReq.flush({ error: 'Veralteter Verlaufsfehler' }, { status: 500, statusText: 'Error' });
      await stale;

      expect(component.historyError()).toBe('');
      expect(component.selectedCheckpointTs()).toBe('2026-12-27T13:00:00Z');
      expect(component.historyReport()?.latest?.healthScore).toBe(93);
      expect(component.loadingHistory()).toBe(false);
    });
  });

  describe('k-hop subgraph and diagram export (view 4)', () => {
    it('validates subgraph inputs, appends deduplicated seeds via chips, and extracts via form', async () => {
      await mountAndLoadGuard({ layerId: 'backend', graph: makeGraph() });
      await switchToViewAndFlush('export', { layer: 'backend' });
      await fixture?.whenStable();

      await component.runSubgraphExtract();
      httpMock.expectNone('/api/workspaces/ws-1/graph/subgraph');
      expect(toastMock.warning).toHaveBeenCalledWith('Bitte mindestens einen Seed-Knoten eingeben.');

      component.onSubgraphDirectionChange('callers');
      component.onSubgraphDirectionChange('sideways');
      expect(component.subgraphDirection()).toBe('callers');

      component.onSubgraphHopsChange(4);
      component.onSubgraphHopsChange(0);
      component.onSubgraphHopsChange(5);
      component.onSubgraphHopsChange('nan');
      expect(component.subgraphHops()).toBe(4);

      const chipBtn = getRoot().querySelector<HTMLButtonElement>('button.gv3-chip-btn');
      expect(chipBtn).not.toBeNull();
      chipBtn?.click();
      chipBtn?.click();
      component.appendSubgraphSeed('file:internal/graph/index.go');
      expect(component.subgraphSeedsInput()).toBe('file:hub-1.go, file:internal/graph/index.go');

      const highlights: GraphHighlightPayload[] = [];
      const inspected: string[] = [];
      component.highlightNodes.subscribe((p) => highlights.push(p));
      component.inspectNode.subscribe((id) => inspected.push(id));

      fixture?.detectChanges();
      await fixture?.whenStable();

      const seedsInput = getRoot().querySelector<HTMLInputElement>('input[name="subgraphSeeds"]');
      expect(seedsInput).not.toBeNull();
      seedsInput?.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));

      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/subgraph');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        seeds: ['file:hub-1.go', 'file:internal/graph/index.go'],
        direction: 'callers',
        maxHops: 4,
        layer: 'backend',
      });
      req.flush(makeSubgraphResult());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.extractingSubgraph()).toBe(false);
      expect(component.subgraphError()).toBe('');
      expect(highlights.at(-1)).toEqual({
        seeds: ['file:internal/server/server.go'],
        affected: ['file:internal/server/server.go', 'file:internal/store/db.go'],
      });
      expect(toastMock.success).toHaveBeenCalledWith('Subgraph extrahiert: 2 Knoten · 1 Kanten');
      expect(getRoot().textContent).toContain('Subgraph Mermaid-Diagramm');

      const countBeforeEmpty = highlights.length;
      component.emitSubgraphHighlights(makeSubgraphResult({ seeds: [], nodes: [] }));
      expect(highlights).toHaveLength(countBeforeEmpty);

      component.onInspectNode('file:internal/store/db.go');
      expect(inspected).toEqual(['file:internal/store/db.go']);

      const failPromise = component.runSubgraphExtract();
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/graph/subgraph');
      failReq.flush({ error: 'Seed nicht gefunden' }, { status: 404, statusText: 'Not Found' });
      await failPromise;
      fixture?.detectChanges();

      expect(component.extractingSubgraph()).toBe(false);
      expect(component.subgraphError()).toBe('Seed nicht gefunden');
      expect(toastMock.error).toHaveBeenCalledWith('Seed nicht gefunden');
      expect(getRoot().textContent).toContain('Subgraph-Extraktion fehlgeschlagen');

      fixture?.componentRef.setInput('workspaceId', '');
      await component.runSubgraphExtract();
      httpMock.expectNone('/api/workspaces//graph/subgraph');
    });

    it('exports diagrams with subsystem select/input modes, handles truncation and errors', async () => {
      await mountAndLoadGuard({ graph: makeGraph({ subsystems: [] }) });
      await switchToViewAndFlush('export');
      await fixture?.whenStable();

      expect(getRoot().querySelector('input[name="exportSubsystemInput"]')).not.toBeNull();
      expect(getRoot().querySelector('select[name="exportSubsystem"]')).toBeNull();

      fixture?.componentRef.setInput('graph', makeGraph());
      fixture?.detectChanges();
      await fixture?.whenStable();

      expect(getRoot().querySelector('select[name="exportSubsystem"]')).not.toBeNull();

      component.onExportFormatChange('dot');
      component.onExportFormatChange('svg');
      expect(component.exportFormat()).toBe('dot');

      component.onExportClusterByChange('community');
      component.onExportClusterByChange('invalid');
      expect(component.exportClusterBy()).toBe('community');

      component.onExportMaxNodesChange(80);
      component.onExportMaxNodesChange(0);
      component.onExportMaxNodesChange(-10);
      component.onExportMaxNodesChange('bad');
      expect(component.exportMaxNodes()).toBe(80);

      component.exportFocusInput.set('  internal/server/server.go  ');
      component.exportSubsystem.set('server');

      const exportBtn = findButtonByText('Diagramm generieren');
      expect(exportBtn).toBeDefined();
      exportBtn?.click();

      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/export');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        format: 'dot',
        focus: 'internal/server/server.go',
        subsystem: 'server',
        clusterBy: 'community',
        maxNodes: 80,
        layer: undefined,
      });
      req.flush(makeExportResult({ format: 'dot', nodeCount: 80, edgeCount: 120, truncated: true }));
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.exportingDiagram()).toBe(false);
      expect(component.exportError()).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith(
        'Diagramm (DOT) generiert: 80 Knoten · 120 Kanten',
      );
      expect(getRoot().textContent).toContain('Auf Limit gekürzt');

      const failPromise = component.runDiagramExport();
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/graph/export');
      failReq.flush({ error: 'Export-Timeout' }, { status: 504, statusText: 'Gateway Timeout' });
      await failPromise;
      fixture?.detectChanges();

      expect(component.exportingDiagram()).toBe(false);
      expect(component.exportError()).toBe('Export-Timeout');
      expect(toastMock.error).toHaveBeenCalledWith('Export-Timeout');
      expect(getRoot().textContent).toContain('Diagramm-Export fehlgeschlagen');

      fixture?.componentRef.setInput('workspaceId', '');
      await component.runDiagramExport();
      httpMock.expectNone('/api/workspaces//graph/export');
    });
  });

  describe('inspect, clipboard, and download actions', () => {
    it('ignores empty inspectNode IDs, copies text with feedback, and downloads diagram files', async () => {
      await mountAndLoadGuard();

      const inspected: string[] = [];
      component.inspectNode.subscribe((id) => inspected.push(id));
      component.onInspectNode('');
      component.onInspectNode('file:a.go');
      expect(inspected).toEqual(['file:a.go']);

      const originalDescriptor = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
      const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined);
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: { writeText },
      });

      try {
        await component.copyText('', 'Leer');
        expect(writeText).not.toHaveBeenCalled();

        await component.copyText('flowchart LR\nA-->B', 'Diagramm');
        expect(writeText).toHaveBeenCalledWith('flowchart LR\nA-->B');
        expect(toastMock.success).toHaveBeenCalledWith('Diagramm in die Zwischenablage kopiert');

        writeText.mockRejectedValueOnce(new Error('denied'));
        await component.copyText('blocked', 'Diagramm');
        expect(toastMock.error).toHaveBeenCalledWith('Diagramm konnte nicht kopiert werden.');
      } finally {
        if (originalDescriptor) {
          Object.defineProperty(navigator, 'clipboard', originalDescriptor);
        } else {
          Reflect.deleteProperty(navigator, 'clipboard');
        }
      }

      toastMock.success.mockClear();
      const createObjectURL = vi.fn<(blob: Blob) => string>(() => 'blob:graph-v3');
      const revokeObjectURL = vi.fn<(url: string) => void>();
      vi.stubGlobal('URL', { createObjectURL, revokeObjectURL });

      const anchor = document.createElement('a');
      const clickSpy = vi.spyOn(anchor, 'click').mockImplementation(() => undefined);
      vi.spyOn(document, 'createElement').mockReturnValue(anchor);

      component.downloadText('', 'empty.mmd', 'text/plain;charset=utf-8');
      expect(createObjectURL).not.toHaveBeenCalled();
      expect(toastMock.success).not.toHaveBeenCalled();

      component.downloadExportedDiagram(makeExportResult({ format: 'mermaid' }));
      expect(anchor.download).toBe('code-graph.mmd');
      expect(toastMock.success).toHaveBeenCalledWith('Datei code-graph.mmd heruntergeladen');

      component.downloadExportedDiagram(makeExportResult({ format: 'dot' }));
      expect(anchor.download).toBe('code-graph.dot');

      component.downloadExportedDiagram(makeExportResult({ format: 'markdown' }));
      expect(anchor.download).toBe('code-graph.md');
      const lastBlob = createObjectURL.mock.calls.at(-1)?.[0];
      expect(lastBlob?.type).toBe('text/markdown;charset=utf-8');

      expect(clickSpy).toHaveBeenCalledTimes(3);
      expect(revokeObjectURL).toHaveBeenCalledTimes(3);
      expect(revokeObjectURL).toHaveBeenCalledWith('blob:graph-v3');
    });
  });
});
