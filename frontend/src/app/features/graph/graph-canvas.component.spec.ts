import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { CodeGraphSummary, GraphEdge, GraphNode } from '../../core/models';
import { MAX_ZOOM, MIN_ZOOM } from './graph-canvas-scene.util';
import { GraphCanvasComponent } from './graph-canvas.component';

function makeNode(overrides: Partial<GraphNode> & Pick<GraphNode, 'id'>): GraphNode {
  return {
    label: overrides.id,
    kind: 'file',
    subsystem: 'core',
    inDegree: 1,
    outDegree: 1,
    degree: 2,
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

function makeGraph(
  nodes: GraphNode[],
  edges: GraphEdge[] = [],
  godNodes: GraphNode[] = [],
): CodeGraphSummary {
  return {
    rootPath: '/repo',
    generatedAt: '2026-12-27T12:00:00Z',
    fileCount: nodes.length,
    nodeCount: nodes.length,
    edgeCount: edges.length,
    subsystemCount: new Set(nodes.map((n) => n.subsystem || 'root')).size,
    languages: {},
    subsystems: [],
    godNodes,
    nodes,
    edges,
    estimatedTokenSavings: '0%',
  };
}

function makeRect(width = 960, height = 480): DOMRect {
  return {
    x: 0,
    y: 0,
    top: 0,
    left: 0,
    right: width,
    bottom: height,
    width,
    height,
    toJSON: (): Record<string, never> => ({}),
  };
}

function buildSampleGraph(): CodeGraphSummary {
  const alpha = makeNode({
    id: 'src/core/alpha.ts',
    label: 'alpha.ts',
    kind: 'file',
    subsystem: 'core',
    language: 'typescript',
    pageRank: 0.42,
    inDegree: 1,
    outDegree: 2,
    degree: 3,
    commitCount: 12,
    complexity: 7,
    symbols: ['AlphaService', 'runAlpha', 'resetAlpha'],
  });
  const routes = makeNode({
    id: 'src/api/routes.go',
    label: 'routes.go',
    kind: 'route',
    subsystem: 'api',
    language: 'go',
    pageRank: 0.25,
    inDegree: 1,
    outDegree: 1,
    degree: 2,
    commitCount: 5,
    complexity: 3,
  });
  const schema = makeNode({
    id: 'db/schema.sql',
    label: 'schema.sql',
    kind: 'schema',
    subsystem: 'data',
    language: 'sql',
    pageRank: 0.1,
    inDegree: 1,
    outDegree: 0,
    degree: 1,
    commitCount: 2,
    complexity: 1,
  });
  const edges: GraphEdge[] = [
    makeEdge(alpha.id, routes.id, { relation: 'ROUTES_TO', confidence: 'EXTRACTED' }),
    makeEdge(routes.id, schema.id, { relation: 'REFERENCES', confidence: 'INFERRED' }),
  ];
  return makeGraph([alpha, routes, schema], edges, [alpha]);
}

describe('GraphCanvasComponent', () => {
  let activeFixture: ComponentFixture<GraphCanvasComponent> | null = null;
  let fixture: ComponentFixture<GraphCanvasComponent>;
  let component: GraphCanvasComponent;

  function host(): HTMLElement {
    return fixture.nativeElement as HTMLElement;
  }

  function svgEl(): SVGSVGElement | null {
    return host().querySelector<SVGSVGElement>('svg[role="group"]');
  }

  function emptyStateEl(): HTMLElement | null {
    return host().querySelector<HTMLElement>('.gc-empty[role="status"]');
  }

  function nodeGroups(): SVGGElement[] {
    const svg = svgEl();
    if (!svg) return [];
    return Array.from(svg.querySelectorAll<SVGGElement>('g.gc-node[role="button"]'));
  }

  function edgePaths(): SVGPathElement[] {
    const svg = svgEl();
    if (!svg) return [];
    return Array.from(svg.querySelectorAll<SVGPathElement>('path.gc-edge'));
  }

  function findNodeGroup(labelPart: string): SVGGElement {
    const found = nodeGroups().find((el) => el.getAttribute('aria-label')?.includes(labelPart));
    if (!found) {
      throw new Error(`Expected node group with aria-label containing "${labelPart}"`);
    }
    return found;
  }

  function findButtonByText(text: string): HTMLButtonElement {
    const btn = Array.from(host().querySelectorAll<HTMLButtonElement>('button')).find((el) =>
      el.textContent?.includes(text),
    );
    if (!btn) {
      throw new Error(`Expected button containing "${text}"`);
    }
    return btn;
  }

  function findButtonByAriaLabel(label: string): HTMLButtonElement {
    const btn = host().querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`);
    if (!btn) {
      throw new Error(`Expected button with aria-label="${label}"`);
    }
    return btn;
  }

  function findSelectByAriaLabel(label: string): HTMLSelectElement {
    const select = host().querySelector<HTMLSelectElement>(`select[aria-label="${label}"]`);
    if (!select) {
      throw new Error(`Expected select with aria-label="${label}"`);
    }
    return select;
  }

  function zoomReadout(): string {
    return host().querySelector('.gc-zoom-readout')?.textContent?.trim() ?? '';
  }

  function setGraph(
    graph: CodeGraphSummary | null,
    extras?: {
      selectedNodeId?: string | null;
      highlightedNodeIds?: string[];
      seedNodeIds?: string[];
    },
  ): void {
    fixture.componentRef.setInput('graph', graph);
    if (extras?.selectedNodeId !== undefined) {
      fixture.componentRef.setInput('selectedNodeId', extras.selectedNodeId);
    }
    if (extras?.highlightedNodeIds !== undefined) {
      fixture.componentRef.setInput('highlightedNodeIds', extras.highlightedNodeIds);
    }
    if (extras?.seedNodeIds !== undefined) {
      fixture.componentRef.setInput('seedNodeIds', extras.seedNodeIds);
    }
    fixture.detectChanges();
  }

  async function selectOptionValue(select: HTMLSelectElement, value: string): Promise<void> {
    await fixture.whenStable();
    select.value = value;
    select.dispatchEvent(new Event('change'));
    fixture.detectChanges();
  }

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [GraphCanvasComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(GraphCanvasComponent);
    activeFixture = fixture;
    component = fixture.componentInstance;
    fixture.detectChanges();
  });

  afterEach(() => {
    if (activeFixture) {
      activeFixture.destroy();
      activeFixture = null;
    }
    vi.restoreAllMocks();
    TestBed.resetTestingModule();
  });

  describe('empty state', () => {
    it('renders role="status" empty state when graph is null', () => {
      const empty = emptyStateEl();
      expect(empty).not.toBeNull();
      expect(empty?.textContent).toContain('Keine Knoten für die aktuellen Filter sichtbar');
      expect(svgEl()).toBeNull();
      expect(host().textContent).toContain('0 / 0 Knoten');
      expect(host().textContent).toContain('0 Kanten');
      expect(host().querySelector('ul[aria-label="Subsystem-Legende"]')).toBeNull();
      expect(host().querySelector('ul[aria-label="Knotenstatus-Legende"]')).not.toBeNull();
    });

    it('renders role="status" empty state when graph contains no nodes', () => {
      setGraph(makeGraph([]));
      expect(emptyStateEl()).not.toBeNull();
      expect(svgEl()).toBeNull();
      expect(findButtonByText('Nur Nachbarschaft').disabled).toBe(true);
    });

    it('shows empty state after kind filter excludes all rendered nodes', async () => {
      setGraph(makeGraph([makeNode({ id: 'src/a.ts', label: 'a.ts', kind: 'file' })]));
      expect(svgEl()).not.toBeNull();
      expect(emptyStateEl()).toBeNull();

      await selectOptionValue(findSelectByAriaLabel('Knoten-Typ filtern'), 'doc');

      expect(component.kindFilter()).toBe('doc');
      expect(svgEl()).toBeNull();
      expect(emptyStateEl()).not.toBeNull();
      expect(host().textContent).toContain('0 / 0 Knoten');
    });
  });

  describe('SVG rendering', () => {
    it('renders clusters, edges, nodes, counts, and legend inside role="group" SVG', () => {
      setGraph(buildSampleGraph());

      const svg = svgEl();
      expect(svg).not.toBeNull();
      expect(svg?.getAttribute('viewBox')).toBe('0.0 0.0 960.0 480.0');
      expect(svg?.getAttribute('aria-label')).toContain('Interaktiver Code Knowledge Graph');
      expect(emptyStateEl()).toBeNull();

      const edges = edgePaths();
      expect(edges).toHaveLength(2);
      const routesEdge = edges.find((el) =>
        el.querySelector('title')?.textContent?.includes('ROUTES_TO'),
      );
      const inferredEdge = edges.find((el) =>
        el.querySelector('title')?.textContent?.includes('REFERENCES'),
      );
      expect(routesEdge?.getAttribute('d')).toMatch(/^M .+ Q .+ .+$/);
      expect(routesEdge?.getAttribute('stroke')).toBe('var(--info)');
      expect(routesEdge?.getAttribute('stroke-dasharray')).toBeNull();
      expect(inferredEdge?.getAttribute('stroke-dasharray')).toBe('4 3');

      const nodes = nodeGroups();
      expect(nodes).toHaveLength(3);
      for (const node of nodes) {
        expect(node.getAttribute('tabindex')).toBe('0');
        expect(node.getAttribute('aria-pressed')).toBe('false');
      }

      const alphaNode = findNodeGroup('alpha.ts');
      expect(alphaNode.getAttribute('aria-label')).toBe('Knoten auswählen: alpha.ts (core)');
      expect(alphaNode.querySelector('title')?.textContent).toContain('PageRank: 0,420');
      expect(alphaNode.querySelector('circle[stroke="var(--chart-4)"]')).not.toBeNull();
      expect(alphaNode.querySelector('text.gc-node-label')?.textContent?.trim()).toBe('alpha.ts');

      expect(svg?.textContent).toContain('core (1)');
      expect(svg?.textContent).toContain('api (1)');
      expect(svg?.textContent).toContain('data (1)');

      expect(host().textContent).toContain('3 / 3 Knoten');
      expect(host().textContent).toContain('2 Kanten');

      const subLegend = host().querySelector('ul[aria-label="Subsystem-Legende"]');
      expect(subLegend?.querySelectorAll('li')).toHaveLength(3);
      expect(subLegend?.textContent).toContain('core');
      expect(subLegend?.textContent).toContain('api');
      expect(subLegend?.textContent).toContain('data');
    });

    it('renders seed and highlighted rings and tooltip metadata on hover and selection', () => {
      const graph = buildSampleGraph();
      setGraph(graph, {
        selectedNodeId: 'src/core/alpha.ts',
        seedNodeIds: ['src/api/routes.go'],
        highlightedNodeIds: ['db/schema.sql'],
      });

      const alphaNode = findNodeGroup('alpha.ts');
      const routesNode = findNodeGroup('routes.go');
      const schemaNode = findNodeGroup('schema.sql');

      expect(alphaNode.getAttribute('aria-pressed')).toBe('true');
      expect(alphaNode.querySelector('circle[stroke="var(--accent)"]')).not.toBeNull();
      expect(routesNode.getAttribute('aria-pressed')).toBe('false');
      expect(routesNode.querySelector('circle[stroke="var(--danger)"]')).not.toBeNull();
      expect(schemaNode.querySelector('circle[stroke="var(--warning)"]')).not.toBeNull();

      const tooltipSelected = host().querySelector('.gc-tooltip-bar');
      expect(tooltipSelected?.classList.contains('gc-tooltip-bar--active')).toBe(true);
      expect(tooltipSelected?.textContent).toContain('Ausgewählter Knoten');
      expect(tooltipSelected?.textContent).toContain('0,420');
      expect(tooltipSelected?.textContent).toContain('typescript');
      expect(tooltipSelected?.textContent).toContain('AlphaService');

      routesNode.dispatchEvent(new MouseEvent('mouseenter'));
      fixture.detectChanges();
      const tooltipHovered = host().querySelector('.gc-tooltip-bar');
      expect(tooltipHovered?.classList.contains('gc-tooltip-bar--seed')).toBe(true);
      expect(tooltipHovered?.textContent).toContain('Hover-Vorschau');
      expect(tooltipHovered?.textContent).toContain('Seed-Knoten');
      expect(schemaNode.classList.contains('gc-node--dimmed')).toBe(false);

      routesNode.dispatchEvent(new MouseEvent('mouseleave'));
      fixture.detectChanges();
      expect(host().querySelector('.gc-tooltip-bar')?.textContent).toContain(
        'Ausgewählter Knoten',
      );
    });
  });

  describe('zoom, pan, and filter controls', () => {
    it('zooms in, zooms out, clamps at MIN_ZOOM/MAX_ZOOM, and resets view', () => {
      setGraph(buildSampleGraph());
      const zoomInBtn = findButtonByAriaLabel('Hineinzoomen');
      const zoomOutBtn = findButtonByAriaLabel('Herauszoomen');
      const resetBtn = findButtonByText('Reset');

      expect(zoomReadout()).toBe('100\u00a0%');
      expect(zoomInBtn.disabled).toBe(false);
      expect(zoomOutBtn.disabled).toBe(false);

      zoomInBtn.click();
      fixture.detectChanges();
      expect(component.zoom()).toBe(1.25);
      expect(zoomReadout()).toBe('125\u00a0%');
      expect(svgEl()?.getAttribute('viewBox')).toBe('96.0 48.0 768.0 384.0');

      for (let i = 0; i < 8; i += 1) {
        zoomInBtn.click();
      }
      fixture.detectChanges();
      expect(component.zoom()).toBe(MAX_ZOOM);
      expect(zoomReadout()).toBe('280\u00a0%');
      expect(zoomInBtn.disabled).toBe(true);

      resetBtn.click();
      fixture.detectChanges();
      expect(component.zoom()).toBe(1);
      expect(component.panX()).toBe(0);
      expect(component.panY()).toBe(0);
      expect(zoomReadout()).toBe('100\u00a0%');
      expect(svgEl()?.getAttribute('viewBox')).toBe('0.0 0.0 960.0 480.0');

      for (let i = 0; i < 4; i += 1) {
        zoomOutBtn.click();
      }
      fixture.detectChanges();
      expect(component.zoom()).toBe(MIN_ZOOM);
      expect(zoomReadout()).toBe('40\u00a0%');
      expect(zoomOutBtn.disabled).toBe(true);
    });

    it('handles wheel zoom with cursor-anchored pan and pointer drag panning', () => {
      setGraph(buildSampleGraph());
      const svg = svgEl()!;
      vi.spyOn(svg, 'getBoundingClientRect').mockReturnValue(makeRect(960, 480));

      const wheelIn = new WheelEvent('wheel', {
        deltaY: -120,
        clientX: 720,
        clientY: 360,
        cancelable: true,
      });
      svg.dispatchEvent(wheelIn);
      fixture.detectChanges();

      expect(wheelIn.defaultPrevented).toBe(true);
      expect(component.zoom()).toBe(1.12);
      expect(component.panX()).toBeGreaterThan(0);
      expect(component.panY()).toBeGreaterThan(0);

      findButtonByText('Reset').click();
      fixture.detectChanges();

      // Non-primary button should not enter panning state
      svg.dispatchEvent(new PointerEvent('pointerdown', { button: 2, pointerId: 1 }));
      fixture.detectChanges();
      expect(component.isPanning()).toBe(false);

      // Drag pan updates panX/panY and suppresses the following node click
      const emitted: GraphNode[] = [];
      component.nodeSelected.subscribe((node) => emitted.push(node));

      svg.dispatchEvent(
        new PointerEvent('pointerdown', { button: 0, pointerId: 7, clientX: 100, clientY: 100 }),
      );
      fixture.detectChanges();
      expect(component.isPanning()).toBe(true);
      expect(svg.classList.contains('gc-svg--panning')).toBe(true);

      svg.dispatchEvent(
        new PointerEvent('pointermove', { pointerId: 7, clientX: 196, clientY: 148 }),
      );
      svg.dispatchEvent(new PointerEvent('pointerup', { pointerId: 7 }));
      fixture.detectChanges();

      expect(component.isPanning()).toBe(false);
      expect(component.panX()).toBe(-96);
      expect(component.panY()).toBe(-48);
      expect(svg.getAttribute('viewBox')).toBe('-96.0 -48.0 960.0 480.0');

      const alphaNode = findNodeGroup('alpha.ts');
      alphaNode.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }));
      expect(emitted).toHaveLength(0);

      alphaNode.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }));
      expect(emitted.map((n) => n.id)).toEqual(['src/core/alpha.ts']);

      // Pointer leave cleanly ends an active drag
      svg.dispatchEvent(
        new PointerEvent('pointerdown', { button: 0, pointerId: 9, clientX: 10, clientY: 10 }),
      );
      expect(component.isPanning()).toBe(true);
      svg.dispatchEvent(new PointerEvent('pointerleave'));
      expect(component.isPanning()).toBe(false);
    });

    it('filters nodes by kind, edges by relation, and caps node count via nodeLimit select', async () => {
      const manyNodes = Array.from({ length: 45 }, (_, idx) =>
        makeNode({
          id: `src/f${idx}.ts`,
          label: `f${idx}.ts`,
          kind: idx === 0 ? 'route' : 'file',
          degree: 45 - idx,
        }),
      );
      const manyEdges = [
        makeEdge('src/f0.ts', 'src/f1.ts', { relation: 'ROUTES_TO' }),
        makeEdge('src/f1.ts', 'src/f2.ts', { relation: 'TESTS' }),
      ];
      setGraph(makeGraph(manyNodes, manyEdges));

      expect(nodeGroups()).toHaveLength(45);
      expect(edgePaths()).toHaveLength(2);
      expect(host().textContent).toContain('45 / 45 Knoten');

      const limitSelect = findSelectByAriaLabel('Maximale Knoten-Anzahl');
      const opt40 = Array.from(limitSelect.options).find(
        (opt) => opt.textContent?.trim() === '40 Knoten',
      );
      expect(opt40).toBeDefined();
      await selectOptionValue(limitSelect, opt40!.value);
      expect(component.nodeLimit()).toBe(40);
      expect(nodeGroups()).toHaveLength(40);
      expect(host().textContent).toContain('40 / 45 Knoten');

      component.onNodeLimitChange(0);
      component.onNodeLimitChange('invalid');
      expect(component.nodeLimit()).toBe(40);

      await selectOptionValue(findSelectByAriaLabel('Kanten-Relation filtern'), 'TESTS');
      expect(component.relationFilter()).toBe('TESTS');
      expect(edgePaths()).toHaveLength(1);
      expect(host().textContent).toContain('1 Kanten');

      await selectOptionValue(findSelectByAriaLabel('Knoten-Typ filtern'), 'route');
      expect(component.kindFilter()).toBe('route');
      expect(nodeGroups()).toHaveLength(1);
      expect(findNodeGroup('f0.ts')).toBeDefined();
      expect(edgePaths()).toHaveLength(0);
    });

    it('keeps pinned selected node visible under kind filter and manages focus mode lifecycle', async () => {
      setGraph(buildSampleGraph());
      const focusBtn = findButtonByText('Nur Nachbarschaft');
      expect(focusBtn.disabled).toBe(true);
      expect(focusBtn.getAttribute('aria-pressed')).toBe('false');

      // Calling toggleFocusMode directly without anchor is a no-op
      component.toggleFocusMode();
      expect(component.focusMode()).toBe(false);

      // Anchor on schema.sql (connected only to routes.go via REFERENCES)
      fixture.componentRef.setInput('selectedNodeId', 'db/schema.sql');
      fixture.detectChanges();
      expect(focusBtn.disabled).toBe(false);

      focusBtn.click();
      fixture.detectChanges();
      expect(component.focusMode()).toBe(true);
      expect(focusBtn.getAttribute('aria-pressed')).toBe('true');
      expect(nodeGroups()).toHaveLength(2);
      expect(findNodeGroup('schema.sql').getAttribute('aria-pressed')).toBe('true');
      expect(findNodeGroup('routes.go').getAttribute('aria-pressed')).toBe('false');

      // Kind filter preserves the pinned selected node
      await selectOptionValue(findSelectByAriaLabel('Knoten-Typ filtern'), 'route');
      expect(nodeGroups()).toHaveLength(2);

      // Removing the focus anchor resets focusMode automatically via effect()
      fixture.componentRef.setInput('selectedNodeId', null);
      fixture.detectChanges();
      expect(component.focusMode()).toBe(false);
      expect(focusBtn.disabled).toBe(true);
      expect(focusBtn.getAttribute('aria-pressed')).toBe('false');
    });
  });

  describe('node selection interactions', () => {
    it('emits nodeSelected on click, stops propagation, and reflects aria-pressed updates', () => {
      const graph = buildSampleGraph();
      setGraph(graph);

      const emitted: GraphNode[] = [];
      component.nodeSelected.subscribe((node) => emitted.push(node));

      const parentClickSpy = vi.fn<() => void>();
      svgEl()?.addEventListener('click', parentClickSpy);

      const routesNode = findNodeGroup('routes.go');
      const clickEvent = new MouseEvent('click', { bubbles: true, cancelable: true });
      routesNode.dispatchEvent(clickEvent);

      expect(parentClickSpy).not.toHaveBeenCalled();
      expect(emitted).toHaveLength(1);
      expect(emitted[0].id).toBe('src/api/routes.go');

      fixture.componentRef.setInput('selectedNodeId', emitted[0].id);
      fixture.detectChanges();

      expect(findNodeGroup('routes.go').getAttribute('aria-pressed')).toBe('true');
      expect(findNodeGroup('alpha.ts').getAttribute('aria-pressed')).toBe('false');
      expect(findNodeGroup('schema.sql').getAttribute('aria-pressed')).toBe('false');
    });

    it('emits nodeSelected on Space keyup (preventing default on keydown) and Enter keydown', () => {
      setGraph(buildSampleGraph());

      const emitted: GraphNode[] = [];
      component.nodeSelected.subscribe((node) => emitted.push(node));

      const alphaNode = findNodeGroup('alpha.ts');
      const spaceDown = new KeyboardEvent('keydown', { key: ' ', cancelable: true });
      alphaNode.dispatchEvent(spaceDown);
      expect(spaceDown.defaultPrevented).toBe(true);
      expect(emitted).toHaveLength(0);

      const spaceUp = new KeyboardEvent('keyup', { key: ' ', cancelable: true });
      alphaNode.dispatchEvent(spaceUp);
      fixture.detectChanges();

      expect(emitted).toHaveLength(1);
      expect(emitted[0].id).toBe('src/core/alpha.ts');

      fixture.componentRef.setInput('selectedNodeId', emitted[0].id);
      fixture.detectChanges();
      expect(findNodeGroup('alpha.ts').getAttribute('aria-pressed')).toBe('true');

      const schemaNode = findNodeGroup('schema.sql');
      schemaNode.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', cancelable: true }));
      expect(emitted).toHaveLength(2);
      expect(emitted[1].id).toBe('db/schema.sql');
    });
  });
});
