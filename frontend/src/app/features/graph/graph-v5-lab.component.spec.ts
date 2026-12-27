import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { type AgentBriefResponse, GraphIntelApiService } from '../../core/graph-intel-api.service';
import type {
  ArchDiffFileDelta,
  DuplicatePair,
  DuplicateReport,
  GitArchDiffReport,
  GraphBenchmarkReport,
  GraphNode,
  MemorySyncItem,
  MemorySyncReport,
  SimilarFileMatch,
  SimilarityReport,
  SymbolOccurrence,
  SymbolRefactorPreview,
} from '../../core/models';
import { GraphV5LabComponent } from './graph-v5-lab.component';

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

function makeSimilarMatch(overrides: Partial<SimilarFileMatch> = {}): SimilarFileMatch {
  return {
    file: 'internal/codegraph/query.go',
    subsystem: 'codegraph',
    language: 'Go',
    similarity: 0.82,
    similarityPct: 82,
    sharedTokens: ['buildGraph', 'nodeMap', 'edgeList'],
    sharedShingles: 18,
    lineCount: 240,
    reason: 'Gemeinsame Traversierungs- und Ranking-Logik',
    ...overrides,
  };
}

function makeSimilarityReport(overrides: Partial<SimilarityReport> = {}): SimilarityReport {
  return {
    targetFile: 'internal/codegraph/index.go',
    analyzedFiles: 42,
    durationMs: 38,
    matches: [makeSimilarMatch()],
    summary: '1 sehr ähnliche Datei gefunden',
    ...overrides,
  };
}

function makeDuplicatePair(overrides: Partial<DuplicatePair> = {}): DuplicatePair {
  return {
    fileA: 'internal/alpha/handler.go',
    fileB: 'internal/beta/handler.go',
    subsystemA: 'alpha',
    subsystemB: 'beta',
    similarity: 0.78,
    similarityPct: 78,
    sharedShingles: 24,
    sharedTokens: ['writeJSON', 'decodePayload', 'statusError'],
    severity: 'high',
    suggestion: 'Gemeinsame Handler-Hilfsfunktion extrahieren',
    ...overrides,
  };
}

function makeDuplicateReport(overrides: Partial<DuplicateReport> = {}): DuplicateReport {
  return {
    minSimilarity: 0.55,
    analyzedFiles: 48,
    duplicateCount: 2,
    durationMs: 95,
    pairs: [
      makeDuplicatePair(),
      makeDuplicatePair({
        fileA: 'internal/gamma/util.go',
        fileB: 'internal/delta/util.go',
        subsystemA: 'gamma',
        subsystemB: 'delta',
        similarity: 0.61,
        similarityPct: 61,
        severity: 'medium',
      }),
    ],
    summary: '2 Clone-Paare erkannt',
    ...overrides,
  };
}

function makeFileDelta(overrides: Partial<ArchDiffFileDelta> = {}): ArchDiffFileDelta {
  return {
    file: 'internal/server/routes.go',
    status: 'modified',
    subsystem: 'server',
    complexityBefore: 10,
    complexityAfter: 14,
    complexityDelta: 4,
    addedSymbols: ['RegisterV5Routes'],
    removedSymbols: ['RegisterLegacyRoutes'],
    addedImports: ['internal/codegraph/similarity'],
    removedImports: [],
    pageRank: 0.312,
    ...overrides,
  };
}

function makeGitDiffReport(overrides: Partial<GitArchDiffReport> = {}): GitArchDiffReport {
  return {
    baseRef: 'HEAD~1',
    headRef: 'HEAD',
    baseCommit: 'abc1234567890',
    headCommit: 'def9876543210',
    changedFiles: 3,
    addedFiles: 1,
    modifiedFiles: 2,
    deletedFiles: 0,
    addedSymbols: 5,
    removedSymbols: 1,
    addedEdges: 7,
    removedEdges: 2,
    complexityDelta: 4,
    newCycles: 0,
    resolvedCycles: 1,
    newRoutes: ['GET /api/v5/similar'],
    removedRoutes: ['GET /api/legacy/old'],
    riskLevel: 'high',
    riskScore: 76,
    fileDeltas: [makeFileDelta()],
    summary: 'Moderate strukturelle Erweiterung',
    ...overrides,
  };
}

function makeOccurrence(overrides: Partial<SymbolOccurrence> = {}): SymbolOccurrence {
  return {
    file: 'internal/codegraph/builder.go',
    line: 42,
    column: 6,
    snippet: 'func BuildCodeGraph(root string) error {',
    isDefinition: true,
    isTest: false,
    previewLine: 'func BuildWorkspaceGraph(root string) error {',
    ...overrides,
  };
}

function makeRefactorPreview(
  overrides: Partial<SymbolRefactorPreview> = {},
): SymbolRefactorPreview {
  return {
    symbol: 'BuildCodeGraph',
    newName: 'BuildWorkspaceGraph',
    kind: 'function',
    definedIn: 'internal/codegraph/builder.go',
    definedLine: 42,
    subsystem: 'codegraph',
    totalReferences: 4,
    affectedFiles: 2,
    affectedTestFiles: 1,
    riskLevel: 'medium',
    riskScore: 54,
    nameConflict: false,
    occurrences: [
      makeOccurrence(),
      makeOccurrence({
        file: 'internal/codegraph/builder_test.go',
        line: 18,
        column: 2,
        snippet: 'err := BuildCodeGraph(tmp)',
        isDefinition: false,
        isTest: true,
        previewLine: 'err := BuildWorkspaceGraph(tmp)',
      }),
    ],
    blastRadiusFiles: ['internal/server/graph.go'],
    recommendedTests: ['internal/codegraph/builder_test.go'],
    summary: 'Sauber umbenennbar',
    ...overrides,
  };
}

function makeAgentBrief(overrides: Partial<AgentBriefResponse> = {}): AgentBriefResponse {
  return {
    rootPath: '/repos/zenit-ops',
    generatedAt: '2026-12-27T12:00:00Z',
    totalFiles: 85,
    totalNodes: 240,
    totalEdges: 510,
    healthScore: 88,
    healthGrade: 'A',
    modularity: 0.62,
    contractCoverage: 91,
    cycleCount: 1,
    estimatedTokens: 1200,
    topGodNodes: ['internal/server/server.go'],
    keySubsystems: ['server', 'codegraph'],
    activeWarnings: ['1 Zyklus im Subsystem server'],
    briefMarkdown: '# Zenit Ops Brief\n- Health A',
    summary: 'Kompaktes Briefing erstellt',
    ...overrides,
  };
}

function makeMemorySyncItem(overrides: Partial<MemorySyncItem> = {}): MemorySyncItem {
  return {
    type: 'architecture',
    title: 'CodeGraph Similarity Radar',
    action: 'created',
    tags: ['codegraph', 'v5'],
    ...overrides,
  };
}

function makeMemorySyncReport(overrides: Partial<MemorySyncReport> = {}): MemorySyncReport {
  return {
    workspaceId: 'ws-1',
    syncedAt: '2026-12-27T12:15:00Z',
    created: 2,
    updated: 1,
    unchanged: 4,
    items: [
      makeMemorySyncItem(),
      makeMemorySyncItem({
        title: 'API Contract Coverage',
        action: 'updated',
        tags: ['contracts'],
      }),
      makeMemorySyncItem({
        title: 'Core Invariants',
        action: 'unchanged',
        tags: ['core'],
      }),
    ],
    summary: 'Architekturwissen aktualisiert',
    ...overrides,
  };
}

function makeBenchmarkReport(
  overrides: Partial<GraphBenchmarkReport> = {},
): GraphBenchmarkReport {
  return {
    rootPath: '/repos/zenit-ops',
    measuredAt: '2026-12-27T12:30:00Z',
    totalFiles: 120,
    totalNodes: 350,
    totalEdges: 720,
    coldBuildMs: 42.5,
    warmBuildMs: 9.4,
    speedupFactor: 4.5,
    cacheHitRate: 0.86,
    indexBuildUs: 650,
    bm25SearchUs: 320,
    gqlQueryUs: 1450,
    impactBFSUs: 2100,
    contextPackUs: 6400,
    similarityMs: 14.2,
    memoryAllocKB: 2048,
    grade: 'S',
    summary: 'Hervorragende Cache-Beschleunigung',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

function findButtonByText(root: HTMLElement, text: string): HTMLButtonElement {
  const match = Array.from(root.querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
    (btn.textContent ?? '').includes(text),
  );
  if (!match) {
    throw new Error(`Button containing "${text}" not found`);
  }
  return match;
}

describe('GraphV5LabComponent', () => {
  let fixture: ComponentFixture<GraphV5LabComponent> | undefined;
  let component: GraphV5LabComponent;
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

  const mountComponent = (
    opts: {
      workspaceId?: string;
      layer?: string;
      selectedNode?: GraphNode | null;
    } = {},
  ): ComponentFixture<GraphV5LabComponent> => {
    fixture = TestBed.createComponent(GraphV5LabComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('workspaceId', opts.workspaceId ?? 'ws-1');
    if (opts.layer !== undefined) {
      fixture.componentRef.setInput('layer', opts.layer);
    }
    if (opts.selectedNode !== undefined) {
      fixture.componentRef.setInput('selectedNode', opts.selectedNode);
    }
    fixture.detectChanges();
    return fixture;
  };

  const setInputValue = async (selector: string, value: string): Promise<HTMLInputElement> => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    await fixture.whenStable();
    const inputEl = getRoot().querySelector<HTMLInputElement>(selector);
    if (!inputEl) {
      throw new Error(`Input "${selector}" not found`);
    }
    inputEl.value = value;
    inputEl.dispatchEvent(new Event('input'));
    fixture.detectChanges();
    await fixture.whenStable();
    return inputEl;
  };

  const selectOptionAt = async (selector: string, index: number): Promise<HTMLSelectElement> => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    await fixture.whenStable();
    const selectEl = getRoot().querySelector<HTMLSelectElement>(selector);
    if (!selectEl) {
      throw new Error(`Select "${selector}" not found`);
    }
    const opt = selectEl.options[index];
    if (!opt) {
      throw new Error(`Option index ${index} not found on "${selector}"`);
    }
    selectEl.value = opt.value;
    selectEl.dispatchEvent(new Event('change'));
    fixture.detectChanges();
    await fixture.whenStable();
    return selectEl;
  };

  beforeEach(async () => {
    toastMock = {
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 1),
      warning: vi.fn<ZToast['warning']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [GraphV5LabComponent],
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

  describe('creation, navigation, context resets, and derived signals', () => {
    it('creates with default state, renders similarity empty states, and skips HTTP when workspaceId is empty', async () => {
      mountComponent({ workspaceId: '' });

      expect(component).toBeTruthy();
      expect(component.activeView()).toBe('similarity');
      expect(component.similarLimit()).toBe(10);
      expect(component.minSimilarity()).toBe(0.55);
      expect(component.gitBaseRefInput()).toBe('HEAD~1');
      expect(component.briefMaxTokens()).toBe(800);
      expect(component.selectedNodeFile()).toBe('');
      expect(component.selectedNodeSymbols()).toEqual([]);
      expect(component.topSimilarityPct()).toBe(0);
      expect(component.highSeverityDuplicateCount()).toBe(0);
      expect(getRoot().querySelector('app-graph-v5-similarity-panel')).not.toBeNull();
      expect(getRoot().textContent).toContain('Bereit für semantische Ähnlichkeitssuche');
      expect(getRoot().textContent).toContain('Clone-Radar bereit');

      await component.runSimilaritySearch();
      await component.runDuplicateScan();
      await component.runGitArchDiff();
      await component.runRefactorPreview();
      await component.loadAgentBrief(false);
      await component.loadAgentBrief(true);
      await component.runMemorySync();
      await component.runBenchmark();

      httpMock.expectNone((req) => req.url.includes('/graph/'));
      expect(component.similarityError()).toBe('');
      expect(component.refactorError()).toBe('');
    });

    it('switches across all four sub-views via segment buttons and ignores invalid views', () => {
      mountComponent();

      const buttons = getSegmentButtons();
      expect(buttons).toHaveLength(4);
      expect(buttons[0].getAttribute('aria-pressed')).toBe('true');
      expect(getRoot().querySelector('app-graph-v5-similarity-panel')).not.toBeNull();

      buttons[1].click();
      fixture?.detectChanges();
      expect(component.activeView()).toBe('gitdiff');
      expect(buttons[1].getAttribute('aria-pressed')).toBe('true');
      expect(getRoot().querySelector('app-graph-v5-gitdiff-panel')).not.toBeNull();
      expect(getRoot().textContent).toContain('Git-Architektur-Diff bereit');

      buttons[2].click();
      fixture?.detectChanges();
      expect(component.activeView()).toBe('refactor');
      expect(getRoot().querySelector('app-graph-v5-refactor-panel')).not.toBeNull();
      expect(getRoot().textContent).toContain('Symbol-Refactor-Vorschau bereit');

      buttons[3].click();
      fixture?.detectChanges();
      expect(component.activeView()).toBe('bench');
      expect(getRoot().querySelector('app-graph-v5-bench-panel')).not.toBeNull();
      expect(getRoot().textContent).toContain('Zero-LLM Agent-Brief bereit');
      expect(getRoot().textContent).toContain('Noch keine Graph-to-Memory Synchronisation gestartet');
      expect(getRoot().textContent).toContain('Live-Benchmark bereit');

      component.onViewChange('unknown-view');
      expect(component.activeView()).toBe('bench');
    });

    it('derives selectedNodeFile and deduplicated capped selectedNodeSymbols', () => {
      const created = mountComponent({ selectedNode: null });
      expect(component.selectedNodeFile()).toBe('');
      expect(component.selectedNodeSymbols()).toEqual([]);

      created.componentRef.setInput(
        'selectedNode',
        makeNode({ id: 'file:fallback.go', file: '  internal/server/server.go  ', kind: 'symbol' }),
      );
      created.detectChanges();
      expect(component.selectedNodeFile()).toBe('internal/server/server.go');
      expect(getRoot().textContent).toContain('Fokus: …/server/server.go');

      created.componentRef.setInput(
        'selectedNode',
        makeNode({ id: '  docs/guide.md  ', file: '   ', kind: 'doc' }),
      );
      created.detectChanges();
      expect(component.selectedNodeFile()).toBe('docs/guide.md');

      created.componentRef.setInput(
        'selectedNode',
        makeNode({ id: 'route:GET:/api/health', file: undefined, kind: 'route' }),
      );
      created.detectChanges();
      expect(component.selectedNodeFile()).toBe('');

      const manyDefs = Array.from({ length: 14 }, (_, idx) => ({
        name: `Sym${idx + 1}`,
        kind: 'func',
        file: 'internal/a.go',
        line: idx + 1,
        exported: true,
      }));
      created.componentRef.setInput(
        'selectedNode',
        makeNode({
          id: 'sym:root',
          label: ' PrimarySym ',
          kind: 'symbol',
          symbols: ['PrimarySym', '  ', 'ExtraSym', 'Sym1'],
          symbolDefs: manyDefs,
        }),
      );
      created.detectChanges();
      expect(component.selectedNodeSymbols()).toEqual([
        'PrimarySym',
        'ExtraSym',
        'Sym1',
        'Sym2',
        'Sym3',
        'Sym4',
        'Sym5',
        'Sym6',
        'Sym7',
        'Sym8',
        'Sym9',
        'Sym10',
      ]);
      expect(component.selectedNodeSymbols()).toHaveLength(12);
    });

    it('auto-fills target file and first symbol only when selectedNode id changes', () => {
      const created = mountComponent({
        selectedNode: makeNode({
          id: 'file:a.go',
          file: 'internal/a.go',
          symbols: ['AlphaFn'],
        }),
      });

      expect(component.similarTargetInput()).toBe('internal/a.go');
      expect(component.refactorSymbolInput()).toBe('AlphaFn');

      component.similarTargetInput.set('manual/target.go');
      component.refactorSymbolInput.set('ManualSym');

      // Same node ID does not overwrite user edits.
      created.componentRef.setInput(
        'selectedNode',
        makeNode({
          id: 'file:a.go',
          file: 'internal/changed-same-id.go',
          symbols: ['OtherFn'],
        }),
      );
      created.detectChanges();
      expect(component.similarTargetInput()).toBe('manual/target.go');
      expect(component.refactorSymbolInput()).toBe('ManualSym');

      // New node lacking file/symbols leaves existing inputs intact.
      created.componentRef.setInput(
        'selectedNode',
        makeNode({ id: 'route:GET:/api/x', kind: 'route', file: undefined, symbols: [] }),
      );
      created.detectChanges();
      expect(component.similarTargetInput()).toBe('manual/target.go');
      expect(component.refactorSymbolInput()).toBe('ManualSym');

      // New node with file and symbol updates both inputs.
      created.componentRef.setInput(
        'selectedNode',
        makeNode({ id: 'file:b.go', file: 'internal/b.go', symbols: ['BetaFn'] }),
      );
      created.detectChanges();
      expect(component.similarTargetInput()).toBe('internal/b.go');
      expect(component.refactorSymbolInput()).toBe('BetaFn');
    });

    it('resets all seven reports and errors when workspaceId or layer changes', () => {
      const created = mountComponent({ workspaceId: 'ws-1', layer: 'backend' });
      component.similarityReport.set(makeSimilarityReport());
      component.similarityError.set('sim err');
      component.duplicateReport.set(makeDuplicateReport());
      component.duplicateError.set('dup err');
      component.gitDiffReport.set(makeGitDiffReport());
      component.gitDiffError.set('diff err');
      component.refactorPreview.set(makeRefactorPreview());
      component.refactorError.set('ref err');
      component.agentBrief.set(makeAgentBrief());
      component.briefError.set('brief err');
      component.memorySyncReport.set(makeMemorySyncReport());
      component.memorySyncError.set('mem err');
      component.benchmarkReport.set(makeBenchmarkReport());
      component.benchmarkError.set('bench err');

      created.componentRef.setInput('layer', 'frontend');
      created.detectChanges();

      expect(component.similarityReport()).toBeNull();
      expect(component.similarityError()).toBe('');
      expect(component.duplicateReport()).toBeNull();
      expect(component.duplicateError()).toBe('');
      expect(component.gitDiffReport()).toBeNull();
      expect(component.gitDiffError()).toBe('');
      expect(component.refactorPreview()).toBeNull();
      expect(component.refactorError()).toBe('');
      expect(component.agentBrief()).toBeNull();
      expect(component.briefError()).toBe('');
      expect(component.memorySyncReport()).toBeNull();
      expect(component.memorySyncError()).toBe('');
      expect(component.benchmarkReport()).toBeNull();
      expect(component.benchmarkError()).toBe('');

      component.similarityReport.set(makeSimilarityReport());
      created.componentRef.setInput('workspaceId', 'ws-2');
      created.detectChanges();
      expect(component.similarityReport()).toBeNull();
    });

    it('renders header summary badges and filters trimmed nodeSelected emissions', () => {
      mountComponent();
      const emitted: string[] = [];
      component.nodeSelected.subscribe((id) => emitted.push(id));

      component.onSelectNode('   ');
      component.onSelectNode('  internal/server/server.go  ');
      expect(emitted).toEqual(['internal/server/server.go']);

      component.duplicateReport.set(makeDuplicateReport({ duplicateCount: 0, pairs: [] }));
      component.gitDiffReport.set(makeGitDiffReport({ riskLevel: 'low' }));
      component.benchmarkReport.set(makeBenchmarkReport({ grade: '' }));
      fixture?.detectChanges();

      const text = getRoot().textContent ?? '';
      expect(text).toContain('0 Clones');
      expect(text).toContain('Diff-Risiko: Niedrig');
      expect(text).toContain('Benchmark: Note —');

      component.duplicateReport.set(makeDuplicateReport({ duplicateCount: 3 }));
      component.gitDiffReport.set(makeGitDiffReport({ riskLevel: 'high' }));
      component.benchmarkReport.set(makeBenchmarkReport({ grade: 'S' }));
      fixture?.detectChanges();

      const updatedText = getRoot().textContent ?? '';
      expect(updatedText).toContain('3 Clones');
      expect(updatedText).toContain('Diff-Risiko: Hoch');
      expect(updatedText).toContain('Benchmark: Note S');
    });

    it('computes topSimilarityPct and highSeverityDuplicateCount across edge cases', () => {
      mountComponent();
      expect(component.topSimilarityPct()).toBe(0);
      expect(component.highSeverityDuplicateCount()).toBe(0);

      component.similarityReport.set(makeSimilarityReport({ matches: [] }));
      expect(component.topSimilarityPct()).toBe(0);

      component.similarityReport.set(
        makeSimilarityReport({
          matches: [
            makeSimilarMatch({ file: 'a.go', similarityPct: 48 }),
            makeSimilarMatch({ file: 'b.go', similarityPct: 91 }),
            makeSimilarMatch({ file: 'c.go', similarityPct: 0 }),
          ],
        }),
      );
      expect(component.topSimilarityPct()).toBe(91);

      component.duplicateReport.set(
        makeDuplicateReport({
          pairs: [
            makeDuplicatePair({ fileA: 'a1.go', severity: 'high' }),
            makeDuplicatePair({ fileA: 'a2.go', severity: 'medium' }),
            makeDuplicatePair({ fileA: 'a3.go', severity: 'high' }),
            makeDuplicatePair({ fileA: 'a4.go', severity: 'low' }),
          ],
        }),
      );
      expect(component.highSeverityDuplicateCount()).toBe(2);
    });
  });

  describe('similarity search and duplicate clone radar', () => {
    it('validates empty target, guards limit input, searches via DOM, pivots, and emits nodeSelected', async () => {
      mountComponent({
        workspaceId: 'ws-1',
        layer: 'backend',
        selectedNode: null,
      });

      const emitted: string[] = [];
      component.nodeSelected.subscribe((id) => emitted.push(id));

      await component.runSimilaritySearch();
      fixture?.detectChanges();
      httpMock.expectNone((req) => req.url.includes('/graph/similar'));
      expect(component.similarityError()).toBe(
        'Bitte gib eine Zieldatei an oder wähle einen Datei-Knoten im Graph aus.',
      );
      expect(getRoot().textContent).toContain('Ähnlichkeitssuche fehlgeschlagen');

      component.onSimilarLimitChange(20);
      expect(component.similarLimit()).toBe(20);
      component.onSimilarLimitChange('15');
      expect(component.similarLimit()).toBe(15);
      component.onSimilarLimitChange(0);
      component.onSimilarLimitChange(-5);
      component.onSimilarLimitChange('bad');
      expect(component.similarLimit()).toBe(15);

      await selectOptionAt('#gv5-similar-limit', 2);
      expect(component.similarLimit()).toBe(20);

      const inputEl = await setInputValue('#gv5-similar-target', '  internal/codegraph/index.go  ');
      inputEl.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));
      fixture?.detectChanges();

      expect(component.loadingSimilar()).toBe(true);
      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/similar?file=internal%2Fcodegraph%2Findex.go&limit=20&layer=backend',
      );
      expect(req.request.method).toBe('GET');

      const tokens = Array.from({ length: 16 }, (_, idx) => `tok${idx + 1}`);
      req.flush(
        makeSimilarityReport({
          matches: [makeSimilarMatch({ sharedTokens: tokens })],
          durationMs: 44,
        }),
      );
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loadingSimilar()).toBe(false);
      expect(component.similarityError()).toBe('');
      expect(component.similarTargetInput()).toBe('internal/codegraph/index.go');
      expect(toastMock.success).toHaveBeenCalledWith(
        'Ähnlichkeitssuche abgeschlossen: 1 Treffer (44 ms)',
      );
      expect(getRoot().textContent).toContain('+2 weitere');

      const inspectBtn = findButtonByText(getRoot(), 'Im Graph prüfen');
      inspectBtn.click();
      expect(emitted).toEqual(['internal/codegraph/query.go']);

      // Pivot triggers a new similarity search for the clicked match file.
      const pivotBtn = findButtonByText(getRoot(), 'Als Ziel');
      pivotBtn.click();
      fixture?.detectChanges();

      const pivotReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/similar?file=internal%2Fcodegraph%2Fquery.go&limit=20&layer=backend',
      );
      pivotReq.flush(makeSimilarityReport({ targetFile: 'internal/codegraph/query.go', matches: [] }));
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.similarTargetInput()).toBe('internal/codegraph/query.go');
      expect(getRoot().textContent).toContain('Keine semantisch ähnlichen Dateien gefunden');
    });

    it('applies selectedNodeFile fallback and handles apply button visibility', async () => {
      mountComponent({
        selectedNode: makeNode({ id: 'file:a.go', file: 'internal/alpha.go' }),
      });

      component.similarTargetInput.set('internal/other.go');
      fixture?.detectChanges();

      const applyBtn = findButtonByText(getRoot(), 'Aus Auswahl übernehmen');
      applyBtn.click();
      fixture?.detectChanges();
      expect(component.similarTargetInput()).toBe('internal/alpha.go');

      // Empty input falls back to selectedNodeFile on search.
      component.similarTargetInput.set('   ');
      const searchPromise = component.runSimilaritySearch();
      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/similar?file=internal%2Falpha.go&limit=10',
      );
      req.flush(makeSimilarityReport({ targetFile: 'internal/alpha.go', matches: [] }));
      await searchPromise;
      expect(component.similarTargetInput()).toBe('internal/alpha.go');
    });

    it('handles similarity errors and ignores stale responses', async () => {
      mountComponent();
      component.similarTargetInput.set('internal/a.go');

      const errPromise = component.runSimilaritySearch();
      const errReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/similar?file=internal%2Fa.go&limit=10',
      );
      errReq.flush({ error: 'Similarity offline' }, { status: 500, statusText: 'Server Error' });
      await errPromise;
      fixture?.detectChanges();

      expect(component.loadingSimilar()).toBe(false);
      expect(component.similarityError()).toBe('Similarity offline');
      expect(toastMock.error).toHaveBeenCalledWith('Similarity offline');

      toastMock.error.mockClear();
      vi.spyOn(TestBed.inject(ApiService), 'findSimilarGraphFiles').mockRejectedValueOnce({});
      await component.runSimilaritySearch();
      fixture?.detectChanges();
      expect(component.similarityError()).toBe('Ähnliche Dateien konnten nicht ermittelt werden.');
      expect(toastMock.error).toHaveBeenCalledWith(
        'Ähnliche Dateien konnten nicht ermittelt werden.',
      );

      // Sequence guard: stale error must not overwrite newer result.
      toastMock.error.mockClear();
      const staleRun = component.runSimilaritySearch();
      const staleReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/similar?file=internal%2Fa.go&limit=10',
      );
      component.similarTargetInput.set('internal/b.go');
      const freshRun = component.runSimilaritySearch();
      const freshReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/similar?file=internal%2Fb.go&limit=10',
      );

      freshReq.flush(makeSimilarityReport({ targetFile: 'internal/b.go' }));
      await freshRun;

      staleReq.flush({ error: 'Veralteter Fehler' }, { status: 502, statusText: 'Bad Gateway' });
      await staleRun;

      expect(component.similarityError()).toBe('');
      expect(component.similarityReport()?.targetFile).toBe('internal/b.go');
      expect(component.loadingSimilar()).toBe(false);
      expect(toastMock.error).not.toHaveBeenCalled();
    });

    it('validates minSimilarity bounds, scans duplicates via DOM, handles empty/error/stale states', async () => {
      mountComponent({ workspaceId: 'ws-1', layer: 'api' });

      const emitted: string[] = [];
      component.nodeSelected.subscribe((id) => emitted.push(id));

      component.onMinSimilarityChange(0.55);
      expect(component.minSimilarity()).toBe(0.55);
      component.onMinSimilarityChange('0.65');
      expect(component.minSimilarity()).toBe(0.65);
      component.onMinSimilarityChange(0);
      component.onMinSimilarityChange(-0.1);
      component.onMinSimilarityChange(1.01);
      component.onMinSimilarityChange('invalid');
      expect(component.minSimilarity()).toBe(0.65);

      await selectOptionAt('#gv5-min-similarity', 3);
      expect(component.minSimilarity()).toBe(0.75);

      const scanBtn = findButtonByText(getRoot(), 'Duplikate / Clones scannen');
      scanBtn.click();
      fixture?.detectChanges();

      expect(component.loadingDuplicates()).toBe(true);
      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/duplicates?minSimilarity=0.75&limit=25&layer=api',
      );
      expect(req.request.method).toBe('GET');

      const sharedTokens = Array.from({ length: 14 }, (_, idx) => `dupTok${idx + 1}`);
      req.flush(
        makeDuplicateReport({
          minSimilarity: 0.75,
          duplicateCount: 1,
          durationMs: 120,
          pairs: [makeDuplicatePair({ sharedTokens })],
        }),
      );
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loadingDuplicates()).toBe(false);
      expect(component.duplicateError()).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith('Clone-Radar abgeschlossen: 1 Paare in 120 ms');
      expect(getRoot().textContent).toContain('+2 weitere');
      expect(getRoot().textContent).toContain('Gemeinsame Handler-Hilfsfunktion extrahieren');

      const fileABtn = findButtonByText(getRoot(), 'internal/alpha/handler.go');
      const fileBBtn = findButtonByText(getRoot(), 'internal/beta/handler.go');
      fileABtn.click();
      fileBBtn.click();
      expect(emitted).toEqual(['internal/alpha/handler.go', 'internal/beta/handler.go']);

      // Empty pairs state and error + stale guard.
      const staleScan = component.runDuplicateScan();
      const staleReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/duplicates?minSimilarity=0.75&limit=25&layer=api',
      );
      const freshScan = component.runDuplicateScan();
      const freshReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/duplicates?minSimilarity=0.75&limit=25&layer=api',
      );

      freshReq.flush(makeDuplicateReport({ minSimilarity: 0.75, duplicateCount: 0, pairs: [] }));
      await freshScan;
      fixture?.detectChanges();

      staleReq.flush({ error: 'Alt' }, { status: 500, statusText: 'Server Error' });
      await staleScan;

      expect(component.duplicateError()).toBe('');
      expect(component.duplicateReport()?.duplicateCount).toBe(0);
      expect(getRoot().textContent).toContain('Keine Near-Duplicates oberhalb des Schwellenwerts');

      const failScan = component.runDuplicateScan();
      const failReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/duplicates?minSimilarity=0.75&limit=25&layer=api',
      );
      failReq.flush({ error: 'Scan-Fehler' }, { status: 503, statusText: 'Service Unavailable' });
      await failScan;
      fixture?.detectChanges();

      expect(component.duplicateError()).toBe('Scan-Fehler');
      expect(toastMock.error).toHaveBeenCalledWith('Scan-Fehler');
      expect(getRoot().textContent).toContain('Clone-Scan fehlgeschlagen');
    });
  });

  describe('git-ref architectural diff', () => {
    it('runs git diff via DOM input, presets, blank default fallback, and table selection without duplicate emits', async () => {
      mountComponent({ workspaceId: 'ws-1', layer: 'backend' });
      component.onViewChange('gitdiff');
      fixture?.detectChanges();

      const emitted: string[] = [];
      component.nodeSelected.subscribe((id) => emitted.push(id));

      const inputEl = await setInputValue('#gv5-git-base-ref', '   ');
      inputEl.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));
      fixture?.detectChanges();

      expect(component.loadingGitDiff()).toBe(true);
      const defaultReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/git-diff?base=HEAD%7E1&layer=backend',
      );
      expect(defaultReq.request.method).toBe('GET');
      defaultReq.flush(
        makeGitDiffReport({
          newCycles: 2,
          changedFiles: 3,
          riskLevel: 'high',
        }),
      );
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loadingGitDiff()).toBe(false);
      expect(component.gitBaseRefInput()).toBe('HEAD~1');
      expect(toastMock.success).toHaveBeenCalledWith(
        'Architektur-Diff (HEAD~1): 3 Dateien · Risiko Hoch',
      );
      const text = getRoot().textContent ?? '';
      expect(text).toContain('abc1234');
      expect(text).toContain('def9876');
      expect(text).toContain('Neue Abhängigkeitszyklen eingeführt');
      expect(text).toContain('GET /api/v5/similar');
      expect(text).toContain('GET /api/legacy/old');

      const row = getRoot().querySelector<HTMLTableRowElement>('tr.gv5-click-row');
      expect(row).not.toBeNull();
      row?.click();
      expect(emitted).toEqual([]);

      const fileBtn = row?.querySelector<HTMLButtonElement>('button.gv5-link-btn');
      expect(fileBtn).not.toBeNull();
      fileBtn?.click();
      expect(emitted).toEqual(['internal/server/routes.go']);

      const rowBtn = findButtonByText(getRoot(), 'Prüfen');
      rowBtn.click();
      expect(emitted).toEqual(['internal/server/routes.go', 'internal/server/routes.go']);

      // Preset chip applies ref and triggers immediate diff request.
      const presetBtn = findButtonByText(getRoot(), 'HEAD~5');
      presetBtn.click();
      fixture?.detectChanges();

      const presetReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/git-diff?base=HEAD%7E5&layer=backend',
      );
      presetReq.flush(makeGitDiffReport({ baseRef: 'HEAD~5', fileDeltas: [], newCycles: 0 }));
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.gitBaseRefInput()).toBe('HEAD~5');
      expect(getRoot().textContent).toContain('Keine strukturellen Datei-Deltas gefunden');
    });

    it('handles git diff errors, fallback messages, and stale responses', async () => {
      mountComponent();
      component.onViewChange('gitdiff');
      fixture?.detectChanges();

      const errRun = component.runGitArchDiff('main');
      const errReq = httpMock.expectOne('/api/workspaces/ws-1/graph/git-diff?base=main');
      errReq.flush({ error: 'Git-Ref unbekannt' }, { status: 400, statusText: 'Bad Request' });
      await errRun;
      fixture?.detectChanges();

      expect(component.loadingGitDiff()).toBe(false);
      expect(component.gitDiffError()).toBe('Git-Ref unbekannt');
      expect(getRoot().textContent).toContain('Git-Architektur-Diff fehlgeschlagen');
      expect(toastMock.error).toHaveBeenCalledWith('Git-Ref unbekannt');

      toastMock.error.mockClear();
      vi.spyOn(TestBed.inject(ApiService), 'getGraphGitArchDiff').mockRejectedValueOnce({});
      await component.runGitArchDiff('main');
      fixture?.detectChanges();
      expect(component.gitDiffError()).toBe(
        'Git-Architektur-Diff gegen main konnte nicht berechnet werden.',
      );
      expect(toastMock.error).toHaveBeenCalledWith(
        'Git-Architektur-Diff gegen main konnte nicht berechnet werden.',
      );

      toastMock.error.mockClear();
      const staleRun = component.runGitArchDiff('HEAD~3');
      const staleReq = httpMock.expectOne('/api/workspaces/ws-1/graph/git-diff?base=HEAD%7E3');
      const freshRun = component.runGitArchDiff('HEAD~2');
      const freshReq = httpMock.expectOne('/api/workspaces/ws-1/graph/git-diff?base=HEAD%7E2');

      freshReq.flush(makeGitDiffReport({ baseRef: 'HEAD~2', changedFiles: 9 }));
      await freshRun;

      staleReq.flush({ error: 'Alt' }, { status: 500, statusText: 'Server Error' });
      await staleRun;

      expect(component.gitDiffError()).toBe('');
      expect(component.gitDiffReport()?.baseRef).toBe('HEAD~2');
      expect(component.gitDiffReport()?.changedFiles).toBe(9);
      expect(toastMock.error).not.toHaveBeenCalled();
    });
  });

  describe('symbol refactor preview', () => {
    it('validates empty symbol, picks chips, runs dry-run preview via DOM, and clears preview', async () => {
      mountComponent({
        workspaceId: 'ws-1',
        layer: 'core',
        selectedNode: makeNode({
          id: 'file:builder.go',
          file: 'internal/codegraph/builder.go',
          symbols: ['BuildCodeGraph', 'HelperSym'],
        }),
      });
      component.onViewChange('refactor');
      fixture?.detectChanges();

      const emitted: string[] = [];
      component.nodeSelected.subscribe((id) => emitted.push(id));

      component.refactorSymbolInput.set('   ');
      await component.runRefactorPreview();
      httpMock.expectNone('/api/workspaces/ws-1/graph/refactor-preview');
      expect(component.refactorError()).toBe(
        'Bitte gib einen Symbol-Namen ein oder wähle ein Symbol aus dem aktiven Knoten.',
      );

      const chipBtn = findButtonByText(getRoot(), 'HelperSym');
      chipBtn.click();
      expect(component.refactorSymbolInput()).toBe('HelperSym');

      await setInputValue('#gv5-refactor-symbol', '  BuildCodeGraph  ');
      await setInputValue('#gv5-refactor-new-name', '  BuildWorkspaceGraph  ');
      const runBtn = findButtonByText(getRoot(), 'Referenzen & Risiko prüfen');
      runBtn.click();
      fixture?.detectChanges();

      expect(component.loadingRefactor()).toBe(true);
      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/refactor-preview');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        symbol: 'BuildCodeGraph',
        newName: 'BuildWorkspaceGraph',
        layer: 'core',
      });
      req.flush(makeRefactorPreview());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loadingRefactor()).toBe(false);
      expect(component.refactorError()).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith(
        'Refactor-Vorschau: 4 Referenzen in 2 Dateien',
      );
      const text = getRoot().textContent ?? '';
      expect(text).toContain('Dry-Run: BuildCodeGraph → BuildWorkspaceGraph');
      expect(text).toContain('Vorschau (BuildWorkspaceGraph)');
      expect(text).toContain('DEF');
      expect(text).toContain('TEST');

      const testChip = getRoot().querySelector<HTMLButtonElement>(
        'button[aria-label="Im Graph untersuchen: internal/codegraph/builder_test.go"]',
      );
      const blastChip = getRoot().querySelector<HTMLButtonElement>(
        'button[aria-label="Im Graph untersuchen: internal/server/graph.go"]',
      );
      expect(testChip).not.toBeNull();
      expect(blastChip).not.toBeNull();
      testChip?.click();
      blastChip?.click();
      expect(emitted).toEqual(['internal/codegraph/builder_test.go', 'internal/server/graph.go']);

      const resetBtn = findButtonByText(getRoot(), 'Zurücksetzen');
      resetBtn.click();
      fixture?.detectChanges();
      expect(component.refactorPreview()).toBeNull();
      expect(component.refactorError()).toBe('');
    });

    it('reports name conflicts via toast.error, handles empty occurrences/errors, and guards stale requests', async () => {
      mountComponent({ workspaceId: 'ws-1', layer: '' });
      component.onViewChange('refactor');
      fixture?.detectChanges();

      component.refactorSymbolInput.set('OldFn');
      component.refactorNewNameInput.set('ExistingFn');

      const conflictRun = component.runRefactorPreview();
      const conflictReq = httpMock.expectOne('/api/workspaces/ws-1/graph/refactor-preview');
      expect(conflictReq.request.body).toEqual({
        symbol: 'OldFn',
        newName: 'ExistingFn',
        layer: undefined,
      });
      conflictReq.flush(
        makeRefactorPreview({
          symbol: 'OldFn',
          newName: '',
          definedIn: '',
          nameConflict: true,
          conflictDetail: undefined,
          occurrences: [],
        }),
      );
      await conflictRun;
      fixture?.detectChanges();

      expect(toastMock.success).not.toHaveBeenCalled();
      expect(toastMock.error).toHaveBeenCalledWith(
        'Namenskonflikt erkannt beim Umbenennen von OldFn → ExistingFn',
      );
      const text = getRoot().textContent ?? '';
      expect(text).toContain('Namenskonflikt erkannt!');
      expect(text).toContain('Nicht eindeutig aufgelöst');
      expect(text).toContain('Keine Fundstellen für dieses Symbol');

      component.refactorNewNameInput.set('');
      const staleRun = component.runRefactorPreview();
      const staleReq = httpMock.expectOne('/api/workspaces/ws-1/graph/refactor-preview');
      component.refactorSymbolInput.set('FreshFn');
      const freshRun = component.runRefactorPreview();
      const freshReq = httpMock.expectOne('/api/workspaces/ws-1/graph/refactor-preview');
      expect(freshReq.request.body).toEqual({
        symbol: 'FreshFn',
        newName: undefined,
        layer: undefined,
      });

      freshReq.flush(makeRefactorPreview({ symbol: 'FreshFn', nameConflict: false }));
      await freshRun;

      staleReq.flush({ error: 'Alt' }, { status: 500, statusText: 'Server Error' });
      await staleRun;

      expect(component.refactorError()).toBe('');
      expect(component.refactorPreview()?.symbol).toBe('FreshFn');

      const failRun = component.runRefactorPreview();
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/graph/refactor-preview');
      failReq.flush({ error: 'Parser-Fehler' }, { status: 500, statusText: 'Server Error' });
      await failRun;
      fixture?.detectChanges();

      expect(component.refactorError()).toBe('Parser-Fehler');
      expect(getRoot().textContent).toContain('Refactor-Analyse fehlgeschlagen');

      vi.spyOn(TestBed.inject(ApiService), 'previewGraphSymbolRefactor').mockRejectedValueOnce({});
      await component.runRefactorPreview();
      expect(component.refactorError()).toBe(
        'Symbol-Refactor-Vorschau konnte nicht berechnet werden.',
      );
    });
  });

  describe('agent brief, clipboard copy, memory sync, and benchmark', () => {
    it('loads and writes agent brief with token validation, error handling, and stale-response guard', async () => {
      mountComponent({ workspaceId: 'ws/1', layer: 'frontend' });
      component.onViewChange('bench');
      fixture?.detectChanges();

      component.onBriefMaxTokensChange(250);
      expect(component.briefMaxTokens()).toBe(250);
      component.onBriefMaxTokensChange('1400');
      expect(component.briefMaxTokens()).toBe(1400);
      component.onBriefMaxTokensChange(249);
      component.onBriefMaxTokensChange(0);
      component.onBriefMaxTokensChange('invalid');
      expect(component.briefMaxTokens()).toBe(1400);

      await selectOptionAt('select[aria-label="Token-Budget für Agent Brief"]', 3);
      expect(component.briefMaxTokens()).toBe(2400);

      const loadBtn = findButtonByText(getRoot(), 'Briefing laden');
      loadBtn.click();
      fixture?.detectChanges();

      expect(component.loadingBrief()).toBe(true);
      expect(component.writingBrief()).toBe(false);
      const loadReq = httpMock.expectOne(
        '/api/workspaces/ws%2F1/graph/brief?layer=frontend&maxTokens=2400',
      );
      expect(loadReq.request.method).toBe('GET');
      loadReq.flush(makeAgentBrief());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loadingBrief()).toBe(false);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Agent-Brief geladen (~1.200 Tokens · Health A)',
      );
      expect(getRoot().textContent).toContain('1 Zyklus im Subsystem server');
      expect(getRoot().textContent).toContain('# Zenit Ops Brief');

      const writeBtn = findButtonByText(getRoot(), 'In .zenit-graph/agent-brief.md schreiben');
      writeBtn.click();
      fixture?.detectChanges();

      expect(component.writingBrief()).toBe(true);
      const writeReq = httpMock.expectOne(
        '/api/workspaces/ws%2F1/graph/brief?layer=frontend&maxTokens=2400&write=true',
      );
      writeReq.flush(makeAgentBrief({ writtenPath: '.zenit-graph/agent-brief.md' }));
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.writingBrief()).toBe(false);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Agent-Brief geschrieben: .zenit-graph/agent-brief.md',
      );
      expect(getRoot().textContent).toContain('Agent-Brief erfolgreich gespeichert');

      // Stale read error must not clear an active write request or overwrite brief state.
      toastMock.error.mockClear();
      const staleLoad = component.loadAgentBrief(false);
      const staleReq = httpMock.expectOne(
        '/api/workspaces/ws%2F1/graph/brief?layer=frontend&maxTokens=2400',
      );
      const freshWrite = component.loadAgentBrief(true);
      const freshReq = httpMock.expectOne(
        '/api/workspaces/ws%2F1/graph/brief?layer=frontend&maxTokens=2400&write=true',
      );

      staleReq.flush({ error: 'Alt' }, { status: 500, statusText: 'Server Error' });
      await staleLoad;
      expect(component.writingBrief()).toBe(true);
      expect(toastMock.error).not.toHaveBeenCalled();

      freshReq.flush(makeAgentBrief({ writtenPath: undefined }));
      await freshWrite;

      expect(component.loadingBrief()).toBe(false);
      expect(component.writingBrief()).toBe(false);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Agent-Brief in .zenit-graph/agent-brief.md gespeichert',
      );

      const failLoad = component.loadAgentBrief(false);
      const failReq = httpMock.expectOne(
        '/api/workspaces/ws%2F1/graph/brief?layer=frontend&maxTokens=2400',
      );
      failReq.flush(
        { error: 'Brief-Service offline' },
        { status: 503, statusText: 'Service Unavailable' },
      );
      await failLoad;
      fixture?.detectChanges();

      expect(component.briefError()).toBe('Brief-Service offline');
      expect(getRoot().textContent).toContain('Agent-Brief konnte nicht erzeugt werden');

      vi.spyOn(TestBed.inject(GraphIntelApiService), 'getAgentBrief').mockRejectedValueOnce({});
      await component.loadAgentBrief(false);
      expect(component.briefError()).toBe('Agent-Brief konnte nicht geladen werden.');
    });

    it('copies agent brief markdown and reports clipboard success and failure deterministically', async () => {
      mountComponent();
      component.onViewChange('bench');
      component.agentBrief.set(makeAgentBrief());
      fixture?.detectChanges();

      const origClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
      const origExecCommand = Object.getOwnPropertyDescriptor(document, 'execCommand');
      const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined);
      const execCommand = vi.fn<() => boolean>(() => false);

      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: { writeText },
      });
      Object.defineProperty(document, 'execCommand', {
        configurable: true,
        value: execCommand,
      });

      try {
        await component.copyText('', 'Leer');
        expect(writeText).not.toHaveBeenCalled();

        const copyBtn = findButtonByText(getRoot(), 'Kopieren');
        copyBtn.click();
        await flushMicrotasks();

        expect(writeText).toHaveBeenCalledWith('# Zenit Ops Brief\n- Health A');
        expect(toastMock.success).toHaveBeenCalledWith(
          'Agent-Brief Markdown in die Zwischenablage kopiert',
        );

        writeText.mockRejectedValueOnce(new Error('denied'));
        await component.copyText('blocked', 'Briefing');
        expect(toastMock.error).toHaveBeenCalledWith('Briefing konnte nicht kopiert werden.');
      } finally {
        if (origClipboard) {
          Object.defineProperty(navigator, 'clipboard', origClipboard);
        } else {
          Reflect.deleteProperty(navigator, 'clipboard');
        }
        if (origExecCommand) {
          Object.defineProperty(document, 'execCommand', origExecCommand);
        } else {
          Reflect.deleteProperty(document, 'execCommand');
        }
      }
    });

    it('runs memory sync via DOM, handles empty/error/stale states', async () => {
      mountComponent({ workspaceId: 'ws-1', layer: 'backend' });
      component.onViewChange('bench');
      fixture?.detectChanges();

      const syncBtn = findButtonByText(getRoot(), 'Graph-Wissen in Langzeitgedächtnis synchronisieren');
      syncBtn.click();
      fixture?.detectChanges();

      expect(component.syncingMemory()).toBe(true);
      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/memory-sync');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ layer: 'backend' });
      req.flush(makeMemorySyncReport());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.syncingMemory()).toBe(false);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Memory-Sync abgeschlossen: +2 neu, 1 aktualisiert',
      );
      const text = getRoot().textContent ?? '';
      expect(text).toContain('CodeGraph Similarity Radar');
      expect(text).toContain('Erstellt');
      expect(text).toContain('Aktualisiert');
      expect(text).toContain('Unverändert');

      const staleRun = component.runMemorySync();
      const staleReq = httpMock.expectOne('/api/workspaces/ws-1/graph/memory-sync');
      const freshRun = component.runMemorySync();
      const freshReq = httpMock.expectOne('/api/workspaces/ws-1/graph/memory-sync');

      freshReq.flush(makeMemorySyncReport({ created: 0, updated: 0, unchanged: 0, items: [] }));
      await freshRun;
      fixture?.detectChanges();

      staleReq.flush({ error: 'Alt' }, { status: 500, statusText: 'Server Error' });
      await staleRun;

      expect(component.memorySyncError()).toBe('');
      expect(getRoot().textContent).toContain('Keine LTM-Einträge zurückgegeben');

      const failRun = component.runMemorySync();
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/graph/memory-sync');
      failReq.flush(
        { error: 'Memory-Store gesperrt' },
        { status: 500, statusText: 'Server Error' },
      );
      await failRun;
      fixture?.detectChanges();

      expect(component.memorySyncError()).toBe('Memory-Store gesperrt');
      expect(getRoot().textContent).toContain('Memory-Synchronisation fehlgeschlagen');

      vi.spyOn(TestBed.inject(ApiService), 'syncGraphToMemory').mockRejectedValueOnce({});
      await component.runMemorySync();
      expect(component.memorySyncError()).toBe(
        'Graph-Wissen konnte nicht mit dem Langzeitgedächtnis synchronisiert werden.',
      );
    });

    it('runs live benchmark via DOM, renders latency cards, handles errors and stale responses', async () => {
      mountComponent({ workspaceId: 'ws-1', layer: '' });
      component.onViewChange('bench');
      fixture?.detectChanges();

      const benchBtn = findButtonByText(getRoot(), 'Live-Benchmark starten');
      benchBtn.click();
      fixture?.detectChanges();

      expect(component.runningBenchmark()).toBe(true);
      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/benchmark');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ layer: undefined });
      req.flush(makeBenchmarkReport());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.runningBenchmark()).toBe(false);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Benchmark abgeschlossen: Note S · Speedup 4,5x',
      );
      const text = getRoot().textContent ?? '';
      expect(text).toContain('Index');
      expect(text).toContain('BM25');
      expect(text).toContain('GQL');
      expect(text).toContain('Impact BFS');
      expect(text).toContain('Context Pack');
      expect(text).toContain('Sub-ms');

      const staleRun = component.runBenchmark();
      const staleReq = httpMock.expectOne('/api/workspaces/ws-1/graph/benchmark');
      const freshRun = component.runBenchmark();
      const freshReq = httpMock.expectOne('/api/workspaces/ws-1/graph/benchmark');

      freshReq.flush(makeBenchmarkReport({ grade: '', speedupFactor: 2.1 }));
      await freshRun;

      staleReq.flush({ error: 'Alt' }, { status: 500, statusText: 'Server Error' });
      await staleRun;

      expect(component.benchmarkError()).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith(
        'Benchmark abgeschlossen: Note — · Speedup 2,1x',
      );

      const failRun = component.runBenchmark();
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/graph/benchmark');
      failReq.flush(
        { error: 'Benchmark abgebrochen' },
        { status: 500, statusText: 'Server Error' },
      );
      await failRun;
      fixture?.detectChanges();

      expect(component.benchmarkError()).toBe('Benchmark abgebrochen');
      expect(toastMock.error).toHaveBeenCalledWith('Benchmark abgebrochen');
      expect(getRoot().textContent).toContain('Benchmark fehlgeschlagen');

      toastMock.error.mockClear();
      vi.spyOn(TestBed.inject(ApiService), 'runGraphBenchmark').mockRejectedValueOnce({});
      await component.runBenchmark();
      expect(component.benchmarkError()).toBe('Live-Benchmark konnte nicht ausgeführt werden.');
      expect(toastMock.error).toHaveBeenCalledWith(
        'Live-Benchmark konnte nicht ausgeführt werden.',
      );
    });
  });
});
