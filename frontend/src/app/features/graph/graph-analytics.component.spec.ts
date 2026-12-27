import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type {
  ArchitectureFinding,
  CoChangePair,
  CodeGraphSummary,
  DependencyCycle,
  GitHotspot,
  GraphAnalytics,
  GraphContextPackResult,
  GraphImpactReport,
  GraphNode,
  GraphSymbolDef,
  GraphSymbolLookupResult,
  ImpactedNode,
  Job,
  OrphanCandidate,
  PackedFileExcerpt,
  SubsystemMetric,
  WorkspaceRuntimeState,
} from '../../core/models';
import { ApiService } from '../../core/api.service';
import { GraphAnalyticsComponent } from './graph-analytics.component';
import type { GraphHighlightPayload } from './graph-analytics-ui.util';

interface MockToast {
  readonly info: ReturnType<typeof vi.fn<ZToast['info']>>;
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

function makeNode(overrides: Partial<GraphNode> = {}): GraphNode {
  const id = overrides.id ?? 'internal/server/server.go';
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

function makeSymbolDef(overrides: Partial<GraphSymbolDef> = {}): GraphSymbolDef {
  return {
    name: 'BuildCodeGraph',
    kind: 'func',
    file: 'internal/codegraph/builder.go',
    line: 42,
    receiver: '*Builder',
    exported: true,
    complexity: 6,
    signature: 'func (b *Builder) BuildCodeGraph(ctx context.Context) (*Graph, error)',
    ...overrides,
  };
}

function makeGraph(overrides: Partial<CodeGraphSummary> = {}): CodeGraphSummary {
  const hub = makeNode({
    id: 'internal/server/server.go',
    symbols: ['StartServer', 'RegisterRoutes'],
    symbolDefs: [makeSymbolDef({ name: 'BuildCodeGraph' })],
  });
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
    edges: [],
    estimatedTokenSavings: '80%',
    ...overrides,
  };
}

function makeCycle(overrides: Partial<DependencyCycle> = {}): DependencyCycle {
  return {
    id: 'CYC-1',
    length: 3,
    severity: 'high',
    nodes: ['internal/server/a.go', 'internal/runner/b.go', 'internal/bus/c.go'],
    summary: 'Import-Zyklus zwischen server, runner und bus',
    ...overrides,
  };
}

function makeSubsystem(overrides: Partial<SubsystemMetric> = {}): SubsystemMetric {
  return {
    name: 'server',
    nodeCount: 18,
    internalEdges: 24,
    afferentCoupling: 5,
    efferentCoupling: 3,
    instability: 0.38,
    cohesion: 0.625,
    avgPageRank: 0.21,
    topHub: 'internal/server/router.go',
    ...overrides,
  };
}

function makeOrphan(overrides: Partial<OrphanCandidate> = {}): OrphanCandidate {
  return {
    nodeId: 'internal/legacy/old.go',
    file: 'internal/legacy/old.go',
    language: 'Go',
    subsystem: 'legacy',
    outDegree: 1,
    reason: 'Keine eingehenden Import- oder Aufruf-Kanten',
    ...overrides,
  };
}

function makeHotspot(overrides: Partial<GitHotspot> = {}): GitHotspot {
  return {
    nodeId: 'internal/server/server.go',
    file: 'internal/server/server.go',
    subsystem: 'server',
    commitCount: 42,
    authorCount: 4,
    pageRank: 0.425,
    degree: 19,
    hotspotScore: 88.5,
    riskLevel: 'high',
    lastChanged: '2026-12-27T10:00:00Z',
    ...overrides,
  };
}

function makeCoChange(overrides: Partial<CoChangePair> = {}): CoChangePair {
  return {
    fileA: 'internal/server/routes.go',
    fileB: 'frontend/src/app/core/api.service.ts',
    coCommits: 14,
    confidence: 0.75,
    hasCodeEdge: false,
    ...overrides,
  };
}

function makeFinding(overrides: Partial<ArchitectureFinding> = {}): ArchitectureFinding {
  return {
    severity: 'critical',
    category: 'cycle',
    title: 'Zyklus im Kernmodul',
    detail: 'Entkopple server und runner über ein Interface.',
    nodes: ['internal/server/a.go', 'internal/runner/b.go'],
    ...overrides,
  };
}

function makeAnalytics(overrides: Partial<GraphAnalytics> = {}): GraphAnalytics {
  return {
    healthScore: 78,
    healthGrade: 'B',
    cycleCount: 1,
    cycles: [makeCycle()],
    subsystems: [
      makeSubsystem(),
      makeSubsystem({
        name: 'utils',
        nodeCount: 4,
        afferentCoupling: 7,
        efferentCoupling: 0,
        instability: 0.12,
        cohesion: 0.9,
        topHub: undefined,
      }),
    ],
    orphans: [
      makeOrphan(),
      makeOrphan({
        nodeId: 'scripts/unused.sh',
        file: '',
        language: '',
        subsystem: 'scripts',
        outDegree: 0,
        reason: 'Nicht referenziert',
      }),
    ],
    topPageRank: [makeNode()],
    hotspots: [makeHotspot()],
    coChanges: [
      makeCoChange(),
      makeCoChange({
        fileA: 'internal/config/config.go',
        fileB: 'internal/server/config_handler.go',
        coCommits: 9,
        confidence: 0.5,
        hasCodeEdge: true,
      }),
    ],
    findings: [
      makeFinding(),
      makeFinding({
        severity: 'info',
        category: 'god_node',
        title: 'Großer Hub-Knoten',
        detail: 'Erwäge eine Aufteilung nach Domäne.',
        nodes: [],
      }),
    ],
    testCoverageHint: 72.5,
    computedAt: '2026-12-27T12:00:00Z',
    ...overrides,
  };
}

function makeEmptyAnalytics(overrides: Partial<GraphAnalytics> = {}): GraphAnalytics {
  return {
    healthScore: 95,
    healthGrade: '',
    cycleCount: 0,
    cycles: [],
    subsystems: [],
    orphans: [],
    topPageRank: [],
    hotspots: [],
    coChanges: [],
    findings: [],
    testCoverageHint: 0,
    computedAt: '2026-12-27T12:00:00Z',
    ...overrides,
  };
}

function makeImpactedNode(overrides: Partial<ImpactedNode> = {}): ImpactedNode {
  return {
    node: makeNode({ id: 'internal/server/handler.go', file: 'internal/server/handler.go' }),
    distance: 1,
    via: 'internal/server/router.go',
    impactKind: 'direct',
    score: 91.5,
    ...overrides,
  };
}

function makeImpactReport(overrides: Partial<GraphImpactReport> = {}): GraphImpactReport {
  const seed = makeNode({ id: 'internal/server/server.go' });
  const route = makeNode({
    id: 'route:GET:/api/health',
    label: 'GET /api/health',
    kind: 'route',
    subsystem: 'api',
  });
  const testNode = makeNode({
    id: 'internal/server/server_test.go',
    file: 'internal/server/server_test.go',
    subsystem: 'server',
    degree: 6,
  });
  return {
    targets: ['internal/server/server.go'],
    resolvedSeeds: [seed],
    maxHops: 3,
    riskLevel: 'high',
    riskScore: 76,
    directCount: 2,
    transitiveCount: 5,
    affectedNodes: [
      makeImpactedNode(),
      makeImpactedNode({
        node: testNode,
        distance: 2,
        via: 'internal/server/handler.go',
        impactKind: 'test',
        score: 48,
      }),
    ],
    affectedRoutes: [route],
    affectedTests: [testNode],
    coChangeFiles: ['frontend/src/app/core/api.service.ts'],
    affectedSubsystems: ['server', 'api'],
    summary: 'Änderungen betreffen Kern-Router und Health-Endpunkt.',
    recommendedCommands: ['go test ./internal/server/...', 'cd frontend && npm test'],
    ...overrides,
  };
}

function makePackedFile(overrides: Partial<PackedFileExcerpt> = {}): PackedFileExcerpt {
  return {
    nodeId: 'internal/codegraph/impact.go',
    file: 'internal/codegraph/impact.go',
    kind: 'file',
    subsystem: 'codegraph',
    relevanceScore: 94.5,
    reason: 'Implementiert Blast-Radius-Berechnung',
    estimatedTokens: 1200,
    symbols: ['AnalyzeImpact', 'ScoreNode'],
    excerpt: 'func AnalyzeImpact() {}',
    ...overrides,
  };
}

function makeContextPackResult(
  overrides: Partial<GraphContextPackResult> = {},
): GraphContextPackResult {
  return {
    task: 'Impact-Analyse erweitern',
    tokenBudget: 4000,
    estimatedTokens: 1600,
    fullRepoTokens: 8000,
    savingsPercent: 80,
    files: [
      makePackedFile(),
      makePackedFile({
        nodeId: 'internal/codegraph/impact_test.go',
        file: 'internal/codegraph/impact_test.go',
        relevanceScore: 72,
        reason: 'Testabdeckung für Impact',
        estimatedTokens: 400,
        symbols: ['TestAnalyzeImpact'],
        excerpt: undefined,
      }),
    ],
    relatedRoutes: ['POST /api/workspaces/:id/graph/impact'],
    relatedTests: ['internal/codegraph/impact_test.go'],
    coChangeWarnings: ['docs/GRAPH.md'],
    promptMarkdown: '# Kontext\n- internal/codegraph/impact.go',
    ...overrides,
  };
}

function makeSymbolLookupResult(
  overrides: Partial<GraphSymbolLookupResult> = {},
): GraphSymbolLookupResult {
  const owner = makeNode({ id: 'internal/codegraph/builder.go' });
  const caller = makeNode({ id: 'internal/server/graph_handler.go' });
  const callee = makeNode({ id: 'internal/codegraph/parser.go' });
  const testNode = makeNode({ id: 'internal/codegraph/builder_test.go' });
  return {
    query: 'BuildCodeGraph',
    found: true,
    matches: [makeSymbolDef()],
    ownerNodes: [owner],
    callers: [caller],
    callees: [callee],
    tests: [testNode],
    ...overrides,
  };
}

function makeJob(overrides: Partial<Job> = {}): Job {
  return {
    id: 'job-ref-101',
    workspaceId: 'ws-1',
    workspacePath: '/repos/zenit-ops',
    provider: 'claude',
    agentName: 'self-improver',
    mode: 'edit',
    prompt: 'Architektur refactoren',
    status: 'QUEUED',
    createdAt: '2026-12-27T12:00:00Z',
    ...overrides,
  };
}

function makeRuntimeState(overrides: Partial<WorkspaceRuntimeState> = {}): WorkspaceRuntimeState {
  return {
    workspaceId: 'ws-1',
    status: 'RUNNING',
    queue: [],
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

function requireElement<T extends Element>(root: ParentNode, selector: string): T {
  const el = root.querySelector<T>(selector);
  if (!el) {
    throw new Error(`Expected element matching "${selector}"`);
  }
  return el;
}

function findButtonContaining(root: ParentNode, text: string): HTMLButtonElement {
  const match = Array.from(root.querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
    (btn.textContent ?? '').includes(text),
  );
  if (!match) {
    throw new Error(`Expected button containing "${text}"`);
  }
  return match;
}

function findPanelByTitle(root: ParentNode, title: string): HTMLElement {
  const match = Array.from(root.querySelectorAll<HTMLElement>('z-panel')).find((panel) => {
    const heading = panel.querySelector('h2, h3');
    return (heading?.textContent ?? '').includes(title);
  });
  if (!match) {
    throw new Error(`Expected z-panel with heading containing "${title}"`);
  }
  return match;
}

describe('GraphAnalyticsComponent', () => {
  let fixture: ComponentFixture<GraphAnalyticsComponent> | undefined;
  let component: GraphAnalyticsComponent;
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

  const createComponentFixture = (): ComponentFixture<GraphAnalyticsComponent> => {
    fixture = TestBed.createComponent(GraphAnalyticsComponent);
    component = fixture.componentInstance;
    return fixture;
  };

  const mountAndLoadAnalytics = async (
    opts: {
      workspaceId?: string;
      layerId?: string;
      graph?: CodeGraphSummary | null;
      analytics?: GraphAnalytics;
    } = {},
  ): Promise<ComponentFixture<GraphAnalyticsComponent>> => {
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

    const req = httpMock.expectOne(`/api/workspaces/${wsId}/graph/analytics${qs}`);
    expect(req.request.method).toBe('GET');
    req.flush(opts.analytics ?? makeAnalytics());

    await flushMicrotasks();
    created.detectChanges();
    return created;
  };

  beforeEach(async () => {
    toastMock = {
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 1),
      warning: vi.fn<ZToast['warning']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [GraphAnalyticsComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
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

  describe('creation, empty/loading/error states, and derived signals', () => {
    it('renders empty state and skips HTTP requests when workspaceId is empty', async () => {
      const created = createComponentFixture();
      created.componentRef.setInput('workspaceId', '');
      created.detectChanges();

      expect(component).toBeTruthy();
      expect(component.activeView()).toBe('architecture');
      expect(component.effectiveAnalytics()).toBeNull();
      expect(component.quickTargetSuggestions()).toEqual([]);
      expect(component.quickSymbolSuggestions()).toEqual([]);

      const text = getRoot().textContent ?? '';
      expect(text).toContain('Architektur-Analyse noch nicht verfügbar');
      expect(text).toContain('Keine Analytics-Daten vorhanden');
      expect(getRoot().querySelector('app-graph-analytics-architecture')).not.toBeNull();

      await component.loadAnalytics();
      await component.triggerAIRefactor('cycle');
      await component.runImpactAnalysis(false);
      await component.runContextPack();
      await component.runSymbolLookup();
      httpMock.expectNone((req) => req.url.includes('/graph/'));
    });

    it('loads analytics on mount with encoded layerId and tracks loading state', async () => {
      const created = createComponentFixture();
      created.componentRef.setInput('workspaceId', 'ws-42');
      created.componentRef.setInput('layerId', 'api/v2 core');
      created.detectChanges();

      expect(component.loadingAnalytics()).toBe(true);
      expect(component.analyticsError()).toBe('');

      const req = httpMock.expectOne(
        '/api/workspaces/ws-42/graph/analytics?layer=api%2Fv2%20core',
      );
      expect(req.request.method).toBe('GET');
      req.flush(makeAnalytics({ healthGrade: 'A', healthScore: 91 }));

      await flushMicrotasks();
      created.detectChanges();

      expect(component.loadingAnalytics()).toBe(false);
      expect(component.effectiveAnalytics()?.healthGrade).toBe('A');
      expect(getRoot().textContent).toContain('Architektur: A (91/100)');
    });

    it('falls back to embedded graph analytics when API fails and syncs late embedded analytics safely', async () => {
      const embedded = makeAnalytics({ healthGrade: 'C', healthScore: 64 });
      const created = createComponentFixture();
      created.componentRef.setInput('workspaceId', 'ws-1');
      created.componentRef.setInput('graph', makeGraph({ analytics: embedded }));
      created.detectChanges();

      expect(component.effectiveAnalytics()).toEqual(embedded);

      const failReq = httpMock.expectOne('/api/workspaces/ws-1/graph/analytics');
      failReq.flush({ error: 'API offline' }, { status: 503, statusText: 'Service Unavailable' });
      await flushMicrotasks();
      created.detectChanges();

      expect(component.loadingAnalytics()).toBe(false);
      expect(component.analyticsError()).toBe('');
      expect(component.effectiveAnalytics()).toEqual(embedded);

      // Simulate late embedded analytics arriving while fetchedAnalytics is null.
      component.fetchedAnalytics.set(null);
      const lateEmbedded = makeAnalytics({ healthGrade: 'B', healthScore: 81 });
      created.componentRef.setInput('graph', makeGraph({ analytics: lateEmbedded }));
      created.detectChanges();
      expect(component.fetchedAnalytics()).toEqual(lateEmbedded);

      // Once fetchedAnalytics is populated, another graph.analytics update does not overwrite it.
      const newerEmbedded = makeAnalytics({ healthGrade: 'D', healthScore: 45 });
      created.componentRef.setInput('graph', makeGraph({ analytics: newerEmbedded }));
      created.detectChanges();
      expect(component.fetchedAnalytics()).toEqual(lateEmbedded);
    });

    it('sets analyticsError and renders danger alert when load fails without embedded fallback', async () => {
      const created = createComponentFixture();
      created.componentRef.setInput('workspaceId', 'ws-1');
      created.detectChanges();

      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/analytics');
      req.flush({ error: 'Analytics-Engine überlastet' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      created.detectChanges();

      expect(component.loadingAnalytics()).toBe(false);
      expect(component.analyticsError()).toBe('Analytics-Engine überlastet');
      const text = getRoot().textContent ?? '';
      expect(text).toContain('Architektur-Analyse konnte nicht geladen werden');
      expect(text).toContain('Analytics-Engine überlastet');

      // Empty error payload uses the German fallback message.
      vi.spyOn(TestBed.inject(ApiService), 'getGraphAnalytics').mockRejectedValueOnce({});
      await component.loadAnalytics('ws-1', '');
      created.detectChanges();

      expect(component.analyticsError()).toBe('Graph-Analytics konnten nicht geladen werden.');
    });

    it('ignores stale analytics responses and errors when superseded by a newer request', async () => {
      await mountAndLoadAnalytics();

      const staleLoad = component.loadAnalytics('ws-1', 'old');
      const staleReq = httpMock.expectOne('/api/workspaces/ws-1/graph/analytics?layer=old');

      const freshLoad = component.loadAnalytics('ws-1', 'new');
      const freshReq = httpMock.expectOne('/api/workspaces/ws-1/graph/analytics?layer=new');

      expect(component.loadingAnalytics()).toBe(true);

      freshReq.flush(makeAnalytics({ healthGrade: 'A', healthScore: 93 }));
      await freshLoad;
      expect(component.loadingAnalytics()).toBe(false);

      staleReq.flush({ error: 'Veralteter Fehler' }, { status: 500, statusText: 'Server Error' });
      await staleLoad;

      expect(component.analyticsError()).toBe('');
      expect(component.effectiveAnalytics()?.healthGrade).toBe('A');
      expect(component.effectiveAnalytics()?.healthScore).toBe(93);
    });

    it('resets view state and reloads analytics when workspaceId or layerId changes', async () => {
      const created = await mountAndLoadAnalytics({ workspaceId: 'ws-1', layerId: '' });

      component.refactorJobId.set('job-old');
      component.impactReport.set(makeImpactReport());
      component.impactError.set('old impact error');
      component.packResult.set(makeContextPackResult());
      component.packError.set('old pack error');
      component.symbolResult.set(makeSymbolLookupResult());
      component.symbolError.set('old symbol error');

      created.componentRef.setInput('layerId', 'frontend');
      created.detectChanges();

      expect(component.refactorJobId()).toBe('');
      expect(component.impactReport()).toBeNull();
      expect(component.impactError()).toBe('');
      expect(component.packResult()).toBeNull();
      expect(component.packError()).toBe('');
      expect(component.symbolResult()).toBeNull();
      expect(component.symbolError()).toBe('');

      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/analytics?layer=frontend');
      req.flush(makeAnalytics({ healthGrade: 'A', healthScore: 88 }));
      await flushMicrotasks();
      created.detectChanges();

      expect(component.effectiveAnalytics()?.healthScore).toBe(88);
    });

    it('derives quickTargetSuggestions and quickSymbolSuggestions with deduplication and caps', async () => {
      const godNodes = Array.from({ length: 8 }, (_, idx) =>
        makeNode({
          id: `internal/god-${idx + 1}.go`,
          symbols: idx === 0 ? ['Alpha', ' Alpha ', 'Beta'] : [`Sym${idx + 1}`],
          symbolDefs: idx === 0 ? [makeSymbolDef({ name: 'Beta' }), makeSymbolDef({ name: 'Gamma' })] : [],
        }),
      );
      const created = await mountAndLoadAnalytics({
        graph: makeGraph({ godNodes, nodes: [makeNode({ id: 'internal/fallback.go' })] }),
      });

      expect(component.quickTargetSuggestions().map((n) => n.id)).toEqual([
        'internal/god-1.go',
        'internal/god-2.go',
        'internal/god-3.go',
        'internal/god-4.go',
        'internal/god-5.go',
        'internal/god-6.go',
      ]);
      expect(component.quickSymbolSuggestions()).toEqual([
        'Alpha',
        'Beta',
        'Gamma',
        'Sym2',
        'Sym3',
        'Sym4',
        'Sym5',
        'Sym6',
      ]);

      const plainNodes = Array.from({ length: 7 }, (_, idx) =>
        makeNode({
          id: `internal/plain-${idx + 1}.go`,
          symbols: [],
          symbolDefs: [makeSymbolDef({ name: `  Def${idx + 1}  ` })],
        }),
      );
      created.componentRef.setInput('graph', makeGraph({ godNodes: [], nodes: plainNodes }));
      created.detectChanges();

      expect(component.quickTargetSuggestions()).toHaveLength(6);
      expect(component.quickTargetSuggestions()[0].id).toBe('internal/plain-1.go');
      expect(component.quickSymbolSuggestions()).toEqual([
        'Def1',
        'Def2',
        'Def3',
        'Def4',
        'Def5',
        'Def6',
        'Def7',
      ]);
    });
  });

  describe('sub-view navigation and architecture analytics', () => {
    it('switches sub-views via z-segment, ignores invalid view IDs, and refreshes analytics', async () => {
      await mountAndLoadAnalytics();

      const buttons = getSegmentButtons();
      expect(buttons).toHaveLength(3);
      expect(buttons[0].getAttribute('aria-pressed')).toBe('true');
      expect(getRoot().querySelector('app-graph-analytics-architecture')).not.toBeNull();

      buttons[1].click();
      fixture?.detectChanges();
      expect(component.activeView()).toBe('impact');
      expect(buttons[1].getAttribute('aria-pressed')).toBe('true');
      expect(getRoot().querySelector('app-graph-analytics-impact')).not.toBeNull();

      buttons[2].click();
      fixture?.detectChanges();
      expect(component.activeView()).toBe('context');
      expect(buttons[2].getAttribute('aria-pressed')).toBe('true');
      expect(getRoot().querySelector('app-graph-analytics-context')).not.toBeNull();

      component.onViewChange('unknown-tab');
      expect(component.activeView()).toBe('context');

      buttons[0].click();
      fixture?.detectChanges();
      expect(component.activeView()).toBe('architecture');

      const refreshBtn = findButtonContaining(getRoot(), 'Analyse aktualisieren');
      refreshBtn.click();
      const refreshReq = httpMock.expectOne('/api/workspaces/ws-1/graph/analytics');
      refreshReq.flush(makeAnalytics({ healthGrade: 'A', healthScore: 90 }));
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.effectiveAnalytics()?.healthScore).toBe(90);
      expect(getRoot().textContent).toContain('Architektur: A (90/100)');
    });

    it('renders empty architecture subsections and dash fallback when healthGrade is blank', async () => {
      await mountAndLoadAnalytics({ analytics: makeEmptyAnalytics() });

      const text = getRoot().textContent ?? '';
      expect(text).toContain('Keine zirkulären Abhängigkeiten erkannt');
      expect(text).toContain('Keine kritischen Architektur-Findings');
      expect(text).toContain('Keine Git-Hotspots erkannt');
      expect(text).toContain('Keine signifikanten Co-Change-Paare');
      expect(text).toContain('Keine verwaisten Dateien entdeckt');
      expect(text).toContain('Keine Subsystem-Metriken berechnet');
      expect(text).toContain('0 Zyklen');
      expect(text).toContain('0 Hinweise');
      expect(text).toContain('0 Hotspots');
      expect(text).toContain('0 Paare');
      expect(text).toContain('0 Kandidaten');
      expect(text).toContain('0 Subsysteme');

      const metrics = Array.from(getRoot().querySelectorAll('z-metric'));
      expect(metrics).toHaveLength(5);
      expect(metrics[0].textContent).toContain('—');
      expect(metrics[0].textContent).toContain('95 / 100 Punkte');
    });

    it('renders metrics, tables, coupling badges, orphans, and subsystem metrics accurately', async () => {
      await mountAndLoadAnalytics();

      const text = getRoot().textContent ?? '';
      expect(text).toContain('Architektur: B (78/100)');
      expect(text).toContain('72,5');
      expect(text).toContain('CYC-1');
      expect(text).toContain('3 Knoten · high');
      expect(text).toContain('1 versteckte Kopplungen');
      expect(text).toContain('Konfidenz: 75\u00a0%');
      expect(text).toContain('Versteckte Kopplung');
      expect(text).toContain('Code-Kante aktiv');
      expect(text).toContain('internal/legacy/old.go');
      expect(text).toContain('scripts/unused.sh');

      // z-table-container does not mirror ariaLabel onto host DOM; inspect caption inside tables.
      const tableCaptions = Array.from(getRoot().querySelectorAll('z-table-container table caption')).map(
        (el) => (el.textContent ?? '').trim(),
      );
      expect(tableCaptions).toEqual([
        'Danger-Hotspots nach Git Churn und PageRank',
        'Subsystem-Stabilität und Kopplung',
      ]);

      const hotspotPanel = findPanelByTitle(getRoot(), 'Git Churn × PageRank Danger-Hotspots');
      expect(hotspotPanel.textContent).toContain('internal/server/server.go');
      expect(hotspotPanel.textContent).toContain('42');
      expect(hotspotPanel.textContent).toContain('0,425');
      expect(hotspotPanel.textContent).toContain('88,5');
      expect(hotspotPanel.textContent).toContain('Hoch');

      const subsystemPanel = findPanelByTitle(getRoot(), 'Subsystem-Stabilität');
      expect(subsystemPanel.textContent).toContain('0,38');
      expect(subsystemPanel.textContent).toContain('62,5\u00a0%');
      expect(subsystemPanel.textContent).toContain('…/server/router.go');
      expect(subsystemPanel.textContent).toContain('0,12');
      expect(subsystemPanel.textContent).toContain('90\u00a0%');
      expect(subsystemPanel.textContent).toContain('—');
    });

    it('triggers AI refactoring with optional focus/layer, shows mission control alert, and handles errors', async () => {
      await mountAndLoadAnalytics({ layerId: 'backend' });

      const refactorBtn = findButtonContaining(getRoot(), 'Architektur mit KI refactoren');
      refactorBtn.click();
      expect(component.refactoringAI()).toBe(true);

      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/ai-refactor');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ focus: undefined, layer: 'backend' });
      req.flush({ job: makeJob({ id: 'job-arch-7' }), runtime: makeRuntimeState() });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.refactoringAI()).toBe(false);
      expect(component.refactorJobId()).toBe('job-arch-7');
      expect(toastMock.success).toHaveBeenCalledWith(
        'KI-Architektur-Refactoring gestartet (Job job-arch-7) — Fortschritt im Mission Control.',
      );
      expect(getRoot().textContent).toContain('job-arch-7');
      const mcLink = requireElement<HTMLAnchorElement>(getRoot(), 'a[href="/mission-control"]');
      expect(mcLink.textContent).toContain('Im Mission Control verfolgen');

      const findingFixBtn = findButtonContaining(getRoot(), 'Fix: Zyklus im Kernmodul');
      findingFixBtn.click();

      const errReq = httpMock.expectOne('/api/workspaces/ws-1/graph/ai-refactor');
      expect(errReq.request.body).toEqual({
        focus: 'Zyklus im Kernmodul: Entkopple server und runner über ein Interface.',
        layer: 'backend',
      });
      errReq.flush({ error: 'Runner belegt' }, { status: 409, statusText: 'Conflict' });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.refactoringAI()).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('Runner belegt');
    });

    it('emits highlightNodes and inspectNode from architecture cards, tables, and direct guards', async () => {
      await mountAndLoadAnalytics();

      const highlights: GraphHighlightPayload[] = [];
      const inspected: string[] = [];
      component.highlightNodes.subscribe((payload) => highlights.push(payload));
      component.inspectNode.subscribe((nodeId) => inspected.push(nodeId));

      // Guard clauses skip empty inputs.
      component.highlightCycle(makeCycle({ nodes: [] }));
      component.highlightFinding(makeFinding({ nodes: [] }));
      component.onInspectNode('');
      expect(highlights).toEqual([]);
      expect(inspected).toEqual([]);

      const cyclePanel = findPanelByTitle(getRoot(), 'Tarjan Zirkuläre Abhängigkeiten');
      requireElement<HTMLButtonElement>(cyclePanel, 'button.ga-card-trigger').click();
      expect(highlights.at(-1)).toEqual({
        seeds: ['internal/server/a.go'],
        affected: ['internal/server/a.go', 'internal/runner/b.go', 'internal/bus/c.go'],
      });
      expect(toastMock.info).toHaveBeenCalledWith('Zyklus CYC-1 (3 Knoten) im Graph hervorgehoben');

      requireElement<HTMLButtonElement>(cyclePanel, 'button.ga-chip-btn').click();
      expect(inspected.at(-1)).toBe('internal/server/a.go');

      const findingsPanel = findPanelByTitle(getRoot(), 'Architektur-Findings');
      findButtonContaining(findingsPanel, 'Im Graph: Zyklus im Kernmodul').click();
      expect(highlights.at(-1)).toEqual({
        seeds: ['internal/server/a.go'],
        affected: ['internal/server/a.go', 'internal/runner/b.go'],
      });

      const hotspotPanel = findPanelByTitle(getRoot(), 'Git Churn × PageRank Danger-Hotspots');
      findButtonContaining(hotspotPanel, 'Fokus: internal/server/server.go').click();
      expect(highlights.at(-1)).toEqual({
        seeds: ['internal/server/server.go'],
        affected: [],
      });
      expect(inspected.at(-1)).toBe('internal/server/server.go');

      const coChangePanel = findPanelByTitle(getRoot(), 'Temporale Kopplung');
      requireElement<HTMLButtonElement>(coChangePanel, 'button.ga-card-trigger').click();
      expect(highlights.at(-1)).toEqual({
        seeds: ['internal/server/routes.go', 'frontend/src/app/core/api.service.ts'],
        affected: [],
      });
      expect(toastMock.info).toHaveBeenCalledWith('Co-Change-Paar im Graph hervorgehoben');

      const coChangeChips = coChangePanel.querySelectorAll<HTMLButtonElement>('button.ga-chip-btn');
      coChangeChips[1].click();
      expect(inspected.at(-1)).toBe('frontend/src/app/core/api.service.ts');

      const orphanPanel = findPanelByTitle(getRoot(), 'Verwaiste Kandidaten');
      requireElement<HTMLButtonElement>(orphanPanel, 'button.ga-link-btn').click();
      expect(inspected.at(-1)).toBe('internal/legacy/old.go');

      const subsystemPanel = findPanelByTitle(getRoot(), 'Subsystem-Stabilität');
      requireElement<HTMLButtonElement>(subsystemPanel, 'button.ga-link-btn').click();
      expect(inspected.at(-1)).toBe('internal/server/router.go');
    });
  });

  describe('blast-radius and impact simulator', () => {
    it('validates targets, clamps maxHops, deduplicates quick-select targets, and handles NgModel DOM events', async () => {
      await mountAndLoadAnalytics({ graph: makeGraph() });
      component.onViewChange('impact');
      fixture?.detectChanges();
      await fixture?.whenStable();

      await component.runImpactAnalysis(false);
      httpMock.expectNone('/api/workspaces/ws-1/graph/impact');
      expect(toastMock.warning).toHaveBeenCalledWith(
        'Bitte mindestens ein Ziel angeben oder „Aktuellen Git-Diff prüfen“ nutzen.',
      );

      component.onMaxHopsChange(5);
      expect(component.impactMaxHops()).toBe(5);
      component.onMaxHopsChange(0);
      component.onMaxHopsChange(6);
      component.onMaxHopsChange('invalid');
      expect(component.impactMaxHops()).toBe(5);

      component.appendImpactTarget('internal/a.go');
      component.appendImpactTarget('internal/a.go');
      component.appendImpactTarget('internal/b.go');
      expect(component.impactTargetsInput()).toBe('internal/a.go, internal/b.go');

      const targetsInput = requireElement<HTMLInputElement>(getRoot(), '#ga-impact-targets');
      targetsInput.value = 'internal/server/server.go';
      targetsInput.dispatchEvent(new Event('input'));
      await fixture?.whenStable();
      fixture?.detectChanges();

      expect(component.impactTargetsInput()).toBe('internal/server/server.go');

      const hopsSelect = requireElement<HTMLSelectElement>(getRoot(), '#ga-impact-max-hops');
      hopsSelect.selectedIndex = 1;
      hopsSelect.dispatchEvent(new Event('change'));
      await fixture?.whenStable();
      fixture?.detectChanges();

      expect(component.impactMaxHops()).toBe(2);

      targetsInput.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));
      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/impact');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        targets: ['internal/server/server.go'],
        useGitDiff: false,
        maxHops: 2,
        layer: undefined,
      });
      req.flush(makeImpactReport({ maxHops: 2 }));
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.impactReport()?.maxHops).toBe(2);
    });

    it('runs target and git-diff analyses, emits highlights/inspect/copy, caps table at 60 rows, and handles errors', async () => {
      await mountAndLoadAnalytics({ layerId: 'backend' });
      component.onViewChange('impact');
      fixture?.detectChanges();
      await fixture?.whenStable();

      const highlights: GraphHighlightPayload[] = [];
      const inspected: string[] = [];
      component.highlightNodes.subscribe((payload) => highlights.push(payload));
      component.inspectNode.subscribe((nodeId) => inspected.push(nodeId));

      const manyAffected = Array.from({ length: 65 }, (_, idx) =>
        makeImpactedNode({
          node: makeNode({ id: `internal/pkg/file-${idx + 1}.go`, file: `internal/pkg/file-${idx + 1}.go` }),
          distance: 1,
          impactKind: idx === 0 ? 'direct' : 'transitive',
          score: 50,
        }),
      );

      // Git-Diff mode omits targets even when targetsInput is empty.
      const gitDiffBtn = findButtonContaining(getRoot(), 'Aktuellen Git-Diff prüfen');
      gitDiffBtn.click();

      const diffReq = httpMock.expectOne('/api/workspaces/ws-1/graph/impact');
      expect(diffReq.request.body).toEqual({
        targets: undefined,
        useGitDiff: true,
        maxHops: 3,
        layer: 'backend',
      });
      diffReq.flush(makeImpactReport({ affectedNodes: manyAffected }));
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.runningImpact()).toBe(false);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Impact analysiert: 2 direkt, 5 transitiv · Risiko Hoch',
      );
      expect(highlights.at(-1)?.seeds).toEqual(['internal/server/server.go']);
      expect(highlights.at(-1)?.affected).toContain('route:GET:/api/health');
      expect(highlights.at(-1)?.affected).toContain('internal/server/server_test.go');

      const text = getRoot().textContent ?? '';
      expect(text).toContain('Risiko: Hoch (76/100)');
      expect(text).toContain('Betroffene Knoten der Blast-Radius-Analyse');
      expect(text).toContain('65 Knoten');

      const tableRows = getRoot().querySelectorAll('z-table-container table tbody tr');
      expect(tableRows).toHaveLength(60);

      // Clicking inspect controls and clear highlights emits expected payloads.
      const routesPanel = findPanelByTitle(getRoot(), 'Betroffene Routen');
      requireElement<HTMLButtonElement>(routesPanel, 'button.ga-card').click();
      expect(inspected.at(-1)).toBe('route:GET:/api/health');

      const testsPanel = findPanelByTitle(getRoot(), 'Betroffene Tests');
      requireElement<HTMLButtonElement>(testsPanel, 'button.ga-card').click();
      expect(inspected.at(-1)).toBe('internal/server/server_test.go');

      const coChangePanel = findPanelByTitle(getRoot(), 'Co-Change-Warnungen');
      requireElement<HTMLButtonElement>(coChangePanel, 'button.ga-chip-btn').click();
      expect(inspected.at(-1)).toBe('frontend/src/app/core/api.service.ts');

      const clearBtn = findButtonContaining(getRoot(), 'Graph-Markierung leeren');
      clearBtn.click();
      expect(highlights.at(-1)).toEqual({ seeds: [], affected: [] });

      // Copy command button works via clipboard.
      const originalDescriptor = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
      const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined);
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: { writeText },
      });
      try {
        findButtonContaining(getRoot(), 'Alle kopieren').click();
        await flushMicrotasks();
        expect(writeText).toHaveBeenCalledWith('go test ./internal/server/...\ncd frontend && npm test');
        expect(toastMock.success).toHaveBeenCalledWith(
          'Alle Test-Kommandos in die Zwischenablage kopiert',
        );
      } finally {
        if (originalDescriptor) {
          Object.defineProperty(navigator, 'clipboard', originalDescriptor);
        } else {
          Reflect.deleteProperty(navigator, 'clipboard');
        }
      }

      // Error handling surfaces alert and toast.
      const errPromise = component.runImpactAnalysis(true);
      const errReq = httpMock.expectOne('/api/workspaces/ws-1/graph/impact');
      errReq.flush({ error: 'Git-Diff leer' }, { status: 400, statusText: 'Bad Request' });
      await errPromise;
      fixture?.detectChanges();

      expect(component.runningImpact()).toBe(false);
      expect(component.impactError()).toBe('Git-Diff leer');
      expect(toastMock.error).toHaveBeenCalledWith('Git-Diff leer');
      expect(getRoot().textContent).toContain('Impact-Analyse fehlgeschlagen');
    });

    it('renders empty impact subsections when report arrays are empty', async () => {
      await mountAndLoadAnalytics();
      component.onViewChange('impact');
      component.impactReport.set(
        makeImpactReport({
          affectedNodes: [],
          affectedRoutes: [],
          affectedTests: [],
          coChangeFiles: [],
          recommendedCommands: ['go test ./...'],
          summary: '',
          resolvedSeeds: [],
          affectedSubsystems: [],
        }),
      );
      fixture?.detectChanges();

      const text = getRoot().textContent ?? '';
      expect(text).toContain('Keine betroffenen API- oder UI-Routen im Radius.');
      expect(text).toContain('Keine direkt verknüpften Test-Dateien im Blast-Radius gefunden.');
      expect(text).toContain('Keine zusätzlichen temporären Co-Change-Warnungen.');
      expect(text).not.toContain('Alle kopieren');
      expect(getRoot().querySelector('z-table-container')).toBeNull();
    });
  });

  describe('smart context packer and symbol lookup', () => {
    it('validates blank task, updates token budget/checkboxes via DOM, packs context, and handles errors', async () => {
      await mountAndLoadAnalytics({ layerId: 'core' });
      component.onViewChange('context');
      fixture?.detectChanges();
      await fixture?.whenStable();

      const highlights: GraphHighlightPayload[] = [];
      component.highlightNodes.subscribe((payload) => highlights.push(payload));

      // Guard clauses.
      await component.runContextPack();
      httpMock.expectNone('/api/workspaces/ws-1/graph/context-pack');
      expect(toastMock.warning).toHaveBeenCalledWith(
        'Bitte eine Aufgabenbeschreibung für den Context Packer eingeben.',
      );

      component.highlightPackedFiles(makeContextPackResult({ files: [] }));
      expect(highlights).toEqual([]);

      component.onTokenBudgetChange(8000);
      expect(component.packTokenBudget()).toBe(8000);
      component.onTokenBudgetChange(0);
      component.onTokenBudgetChange(-500);
      component.onTokenBudgetChange('nan');
      expect(component.packTokenBudget()).toBe(8000);

      const taskEl = requireElement<HTMLTextAreaElement>(getRoot(), '#ga-context-task');
      taskEl.value = '  Impact-Analyse erweitern  ';
      taskEl.dispatchEvent(new Event('input'));

      const focusEl = requireElement<HTMLInputElement>(getRoot(), '#ga-context-focus');
      focusEl.value = 'internal/codegraph/impact.go, internal/server/graph.go';
      focusEl.dispatchEvent(new Event('input'));

      const budgetEl = requireElement<HTMLSelectElement>(getRoot(), '#ga-context-budget');
      budgetEl.selectedIndex = 3;
      budgetEl.dispatchEvent(new Event('change'));

      const checkboxes = Array.from(
        getRoot().querySelectorAll<HTMLInputElement>('z-checkbox input[type="checkbox"]'),
      );
      expect(checkboxes).toHaveLength(2);
      checkboxes[0].checked = false;
      checkboxes[0].dispatchEvent(new Event('change'));
      checkboxes[1].checked = false;
      checkboxes[1].dispatchEvent(new Event('change'));

      await fixture?.whenStable();
      fixture?.detectChanges();

      const packBtn = findButtonContaining(getRoot(), 'Kontext optimal packen');
      packBtn.click();

      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/context-pack');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        task: 'Impact-Analyse erweitern',
        focusFiles: ['internal/codegraph/impact.go', 'internal/server/graph.go'],
        maxTokens: 16000,
        includeSnippets: false,
        includeTests: false,
        layer: 'core',
      });
      req.flush(
        makeContextPackResult({
          files: [
            makePackedFile({ nodeId: 'f1' }),
            makePackedFile({ nodeId: 'f2' }),
            makePackedFile({ nodeId: 'f3' }),
            makePackedFile({ nodeId: 'f4' }),
          ],
          estimatedTokens: 1600,
          savingsPercent: 80,
        }),
      );
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.packingContext()).toBe(false);
      expect(highlights.at(-1)).toEqual({
        seeds: ['f1', 'f2', 'f3'],
        affected: ['f1', 'f2', 'f3', 'f4'],
      });
      expect(toastMock.success).toHaveBeenCalledWith(
        '4 Dateien gepackt (1.600\u00a0Tokens · 80\u00a0% Ersparnis)',
      );

      const text = getRoot().textContent ?? '';
      expect(text).toContain('Ersparnis: 80\u00a0%');
      expect(text).toContain('Temporale Co-Change-Hinweise');
      expect(text).toContain('docs/GRAPH.md');
      expect(text).toContain('1.200\u00a0Tokens');
      expect(text).toContain('Code-Auszug anzeigen');
      expect(text).toContain('Generiertes Prompt-Markdown anzeigen');

      // Error handling.
      const errRun = component.runContextPack();
      const errReq = httpMock.expectOne('/api/workspaces/ws-1/graph/context-pack');
      errReq.flush({ error: 'Token-Budget überschritten' }, { status: 422, statusText: 'Unprocessable' });
      await errRun;
      fixture?.detectChanges();

      expect(component.packingContext()).toBe(false);
      expect(component.packError()).toBe('Token-Budget überschritten');
      expect(toastMock.error).toHaveBeenCalledWith('Token-Budget überschritten');
      expect(getRoot().textContent).toContain('Context-Packer fehlgeschlagen');
    });

    it('validates symbol lookup, executes quick/DOM lookup, handles found/not-found/error states, and emits outputs', async () => {
      await mountAndLoadAnalytics({
        layerId: 'backend',
        graph: makeGraph(),
      });
      component.onViewChange('context');
      fixture?.detectChanges();
      await fixture?.whenStable();

      const highlights: GraphHighlightPayload[] = [];
      const inspected: string[] = [];
      component.highlightNodes.subscribe((payload) => highlights.push(payload));
      component.inspectNode.subscribe((nodeId) => inspected.push(nodeId));

      await component.runSymbolLookup();
      httpMock.expectNone((req) => req.url.includes('/graph/symbol'));
      expect(toastMock.warning).toHaveBeenCalledWith('Bitte einen Symbolnamen eingeben.');

      // Quick symbol chip triggers lookup.
      const symbolPanel = findPanelByTitle(getRoot(), '1-Klick Symbol-Suche');
      findButtonContaining(symbolPanel, 'BuildCodeGraph').click();

      const foundReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/symbol?q=BuildCodeGraph&layer=backend',
      );
      expect(foundReq.request.method).toBe('GET');
      foundReq.flush(makeSymbolLookupResult());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.lookingUpSymbol()).toBe(false);
      expect(highlights.at(-1)).toEqual({
        seeds: ['internal/codegraph/builder.go'],
        affected: [
          'internal/server/graph_handler.go',
          'internal/codegraph/parser.go',
          'internal/codegraph/builder_test.go',
        ],
      });

      const panelText = symbolPanel.textContent ?? '';
      expect(panelText).toContain('1 Definitionen');
      expect(panelText).toContain('1 Callers');
      expect(panelText).toContain('1 Callees');
      expect(panelText).toContain('1 Tests');
      expect(panelText).toContain('exported');
      expect(panelText).toContain('*Builder');
      expect(panelText).toContain('internal/codegraph/builder.go:42');

      findButtonContaining(symbolPanel, 'internal/codegraph/builder.go:42').click();
      expect(inspected.at(-1)).toBe('internal/codegraph/builder.go');

      // DOM NgModel update + Enter triggers not-found lookup without emitting highlight.
      const highlightCountBeforeNotFound = highlights.length;
      const lookupInput = requireElement<HTMLInputElement>(symbolPanel, '#ga-symbol-lookup');
      lookupInput.value = 'MissingSymbol';
      lookupInput.dispatchEvent(new Event('input'));
      await fixture?.whenStable();
      fixture?.detectChanges();

      lookupInput.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));
      const notFoundReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/symbol?q=MissingSymbol&layer=backend',
      );
      notFoundReq.flush(
        makeSymbolLookupResult({
          query: 'MissingSymbol',
          found: false,
          matches: [],
          ownerNodes: [],
          callers: [],
          callees: [],
          tests: [],
        }),
      );
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(highlights).toHaveLength(highlightCountBeforeNotFound);
      expect(symbolPanel.textContent).toContain('Kein passendes Symbol gefunden');
      expect(symbolPanel.textContent).toContain('MissingSymbol');

      // Error state.
      const errRun = component.runSymbolLookup();
      const errReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/symbol?q=MissingSymbol&layer=backend',
      );
      errReq.flush({ error: 'Symbol-Index nicht bereit' }, { status: 503, statusText: 'Service Unavailable' });
      await errRun;
      fixture?.detectChanges();

      expect(component.lookingUpSymbol()).toBe(false);
      expect(component.symbolError()).toBe('Symbol-Index nicht bereit');
      expect(toastMock.error).toHaveBeenCalledWith('Symbol-Index nicht bereit');
      expect(symbolPanel.textContent).toContain('Symbol-Suche fehlgeschlagen');
    });
  });

  describe('clipboard copy helper', () => {
    it('ignores empty text and reports success or failure toasts via navigator.clipboard', async () => {
      await mountAndLoadAnalytics();

      const originalDescriptor = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
      const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined);
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: { writeText },
      });

      try {
        await component.copyText('', 'Leer');
        expect(writeText).not.toHaveBeenCalled();

        component.onCopyText({ text: '# Prompt', label: 'Prompt-Markdown' });
        await flushMicrotasks();
        expect(writeText).toHaveBeenCalledWith('# Prompt');
        expect(toastMock.success).toHaveBeenCalledWith(
          'Prompt-Markdown in die Zwischenablage kopiert',
        );

        writeText.mockRejectedValueOnce(new Error('denied'));
        await component.copyText('blocked', 'Test-Kommando');
        expect(toastMock.error).toHaveBeenCalledWith('Test-Kommando konnte nicht kopiert werden.');
      } finally {
        if (originalDescriptor) {
          Object.defineProperty(navigator, 'clipboard', originalDescriptor);
        } else {
          Reflect.deleteProperty(navigator, 'clipboard');
        }
      }
    });
  });
});
