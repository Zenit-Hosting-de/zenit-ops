import { describe, expect, it } from 'vitest';
import type { CodeGraphSummary, GraphEdge, GraphNode } from '../../core/models';
import {
  BASE_HEIGHT,
  BASE_WIDTH,
  EDGE_RELATION_OPTIONS,
  MAX_RENDERED_EDGES,
  MAX_ZOOM,
  MIN_ZOOM,
  NODE_KIND_OPTIONS,
  NODE_LIMIT_OPTIONS,
  SUBSYSTEM_COLORS,
  buildCanvasScene,
  clamp,
  computeActiveHighlight,
  computeNodeRadius,
  computeViewBox,
  hasFocusAnchor,
  isCanvasEdgeActive,
  isCanvasEdgeDimmed,
  isCanvasNodeDimmed,
  kindBadgeStatus,
  nodeAriaSummary,
  pinPriority,
  placeNodeInCluster,
  shouldShowNodeLabel,
  topSymbolsForNode,
  truncateCanvasLabel,
} from './graph-canvas-scene.util';
import type { CanvasSceneOptions } from './graph-canvas-scene.util';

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

function makeOptions(overrides: Partial<CanvasSceneOptions> = {}): CanvasSceneOptions {
  return {
    kindFilter: 'all',
    relationFilter: 'all',
    nodeLimit: 80,
    selectedNodeId: null,
    seedIds: new Set<string>(),
    highlightedIds: new Set<string>(),
    focusMode: false,
    ...overrides,
  };
}

describe('graph-canvas-scene.util', () => {
  describe('constants and low-level geometry helpers', () => {
    it('exports expected canvas constants and option lists', () => {
      expect(BASE_WIDTH).toBe(960);
      expect(BASE_HEIGHT).toBe(480);
      expect(MIN_ZOOM).toBe(0.4);
      expect(MAX_ZOOM).toBe(2.8);
      expect(MAX_RENDERED_EDGES).toBe(260);
      expect(SUBSYSTEM_COLORS).toHaveLength(6);
      expect(NODE_KIND_OPTIONS.map((o) => o.value)).toEqual([
        'all',
        'file',
        'package',
        'route',
        'doc',
        'schema',
      ]);
      expect(EDGE_RELATION_OPTIONS.map((o) => o.value)).toEqual([
        'all',
        'IMPORTS',
        'CALLS',
        'REFERENCES',
        'ROUTES_TO',
        'TESTS',
        'INJECTS',
        'CO_CHANGES_WITH',
      ]);
      expect(NODE_LIMIT_OPTIONS).toEqual([40, 80, 140]);
    });

    it('clamps values to [min, max]', () => {
      expect(clamp(-5, 0, 10)).toBe(0);
      expect(clamp(5, 0, 10)).toBe(5);
      expect(clamp(15, 0, 10)).toBe(10);
    });

    it('detects focus anchors across selection, seeds, and highlights', () => {
      expect(hasFocusAnchor(null, new Set(), new Set())).toBe(false);
      expect(hasFocusAnchor('', new Set(), new Set())).toBe(false);
      expect(hasFocusAnchor('node-a', new Set(), new Set())).toBe(true);
      expect(hasFocusAnchor(null, new Set(['seed']), new Set())).toBe(true);
      expect(hasFocusAnchor(null, new Set(), new Set(['hl']))).toBe(true);
    });

    it('computes SVG viewBox strings and guards invalid zoom values', () => {
      expect(computeViewBox(1, 0, 0)).toBe('0.0 0.0 960.0 480.0');
      expect(computeViewBox(2, 10, -20)).toBe('250.0 100.0 480.0 240.0');
      expect(computeViewBox(0, 0, 0)).toBe('0.0 0.0 960.0 480.0');
      expect(computeViewBox(Number.NaN, 0, 0)).toBe('0.0 0.0 960.0 480.0');
    });

    it('computes pin priority order: selected > seed > highlighted > none', () => {
      const seeds = new Set(['s']);
      const hl = new Set(['h', 's']);
      expect(pinPriority('sel', 'sel', seeds, hl)).toBe(3);
      expect(pinPriority('s', 'sel', seeds, hl)).toBe(2);
      expect(pinPriority('h', 'sel', seeds, hl)).toBe(1);
      expect(pinPriority('other', 'sel', seeds, hl)).toBe(0);
    });

    it('computes node radius with god-node minimum floor and safe zero maxRank', () => {
      expect(computeNodeRadius(0, 0, false)).toBe(6.5);
      expect(computeNodeRadius(1, 1, false)).toBe(17);
      expect(computeNodeRadius(0, 1, true)).toBe(13);
      expect(computeNodeRadius(1, 1, true)).toBe(17);
    });

    it('truncates basenames to maxLen with ellipsis', () => {
      expect(truncateCanvasLabel('src/app/graph.ts', 18)).toBe('graph.ts');
      expect(truncateCanvasLabel('src/app/very-long-component-name.ts', 12)).toBe(
        'very-long-c…',
      );
      expect(truncateCanvasLabel('trailing/', 18)).toBe('trailing/');
    });

    it('places nodes at cluster center, single ring, or two concentric rings within bounds', () => {
      expect(placeNodeInCluster(480, 240, 90, 0, 1, 0)).toEqual({ x: 480, y: 240 });
      expect(placeNodeInCluster(480, 240, 90, 0, 4, 0)).toEqual({ x: 480, y: 240 });

      const ringPos = placeNodeInCluster(480, 240, 90, 1, 4, 0);
      expect(ringPos.x).toBeGreaterThanOrEqual(36);
      expect(ringPos.x).toBeLessThanOrEqual(BASE_WIDTH - 36);
      expect(ringPos.y).toBeGreaterThanOrEqual(34);
      expect(ringPos.y).toBeLessThanOrEqual(BASE_HEIGHT - 30);

      // Large cluster with rem > 10 uses inner + outer concentric rings
      const innerPos = placeNodeInCluster(480, 240, 120, 1, 16, 1);
      const outerPos = placeNodeInCluster(480, 240, 120, 15, 16, 1);
      const innerDist = Math.hypot(innerPos.x - 480, innerPos.y - 240);
      const outerDist = Math.hypot(outerPos.x - 480, outerPos.y - 240);
      expect(outerDist).toBeGreaterThan(innerDist);

      // Clamps near viewport boundaries
      const clampedPos = placeNodeInCluster(0, 0, 100, 0, 2, 0);
      expect(clampedPos.x).toBeGreaterThanOrEqual(36);
      expect(clampedPos.y).toBeGreaterThanOrEqual(34);
    });
  });

  describe('buildCanvasScene', () => {
    it('returns an empty scene when graph is null or has no nodes', () => {
      const nullScene = buildCanvasScene(null, makeOptions());
      expect(nullScene.nodes).toEqual([]);
      expect(nullScene.edges).toEqual([]);
      expect(nullScene.clusters).toEqual([]);
      expect(nullScene.legendSubsystems).toEqual([]);
      expect(nullScene.neighborsById.size).toBe(0);
      expect(nullScene.totalMatchingNodes).toBe(0);
      expect(nullScene.totalMatchingEdges).toBe(0);

      const emptyScene = buildCanvasScene(makeGraph([]), makeOptions());
      expect(emptyScene.nodes).toEqual([]);
      expect(emptyScene.totalMatchingNodes).toBe(0);
    });

    it('groups nodes by subsystem (defaulting empty to root) and sorts clusters by size desc', () => {
      const nodes = [
        makeNode({ id: 'a', subsystem: 'api', pageRank: 0.4 }),
        makeNode({ id: 'b', subsystem: 'api', pageRank: 0.3 }),
        makeNode({ id: 'c', subsystem: 'ui', pageRank: 0.2 }),
        makeNode({ id: 'd', subsystem: '', pageRank: 0.1 }),
      ];
      const scene = buildCanvasScene(makeGraph(nodes, [], [nodes[0]]), makeOptions());

      expect(scene.clusters.map((c) => `${c.name}:${c.count}`)).toEqual([
        'api:2',
        'ui:1',
        'root:1',
      ]);
      expect(scene.legendSubsystems.map((s) => s.name)).toEqual(['api', 'ui', 'root']);
      expect(scene.legendSubsystems[0].colorVar).toBe(SUBSYSTEM_COLORS[0]);
      expect(scene.nodes.find((n) => n.node.id === 'a')?.isGodNode).toBe(true);
      expect(scene.nodes.find((n) => n.node.id === 'b')?.isGodNode).toBe(false);
    });

    it('handles > 6 subsystem clusters by wrapping SUBSYSTEM_COLORS and expanding orbits', () => {
      const nodes = Array.from({ length: 7 }, (_, i) =>
        makeNode({ id: `n${i}`, subsystem: `sub-${i}`, degree: 7 - i }),
      );
      const scene = buildCanvasScene(makeGraph(nodes), makeOptions());
      expect(scene.clusters).toHaveLength(7);
      expect(scene.legendSubsystems[6].colorVar).toBe(SUBSYSTEM_COLORS[0]);
      for (const c of scene.clusters) {
        expect(c.cx).toBeGreaterThanOrEqual(95);
        expect(c.cx).toBeLessThanOrEqual(BASE_WIDTH - 95);
        expect(c.cy).toBeGreaterThanOrEqual(74);
        expect(c.cy).toBeLessThanOrEqual(BASE_HEIGHT - 68);
      }
    });

    it('filters by kind while keeping pinned selected, seed, and highlighted nodes visible', () => {
      const nodes = [
        makeNode({ id: 'route-1', kind: 'route' }),
        makeNode({ id: 'file-sel', kind: 'file' }),
        makeNode({ id: 'file-seed', kind: 'file' }),
        makeNode({ id: 'file-hl', kind: 'file' }),
        makeNode({ id: 'file-hidden', kind: 'file' }),
      ];
      const scene = buildCanvasScene(
        makeGraph(nodes),
        makeOptions({
          kindFilter: 'route',
          selectedNodeId: 'file-sel',
          seedIds: new Set(['file-seed']),
          highlightedIds: new Set(['file-hl']),
        }),
      );

      const ids = scene.nodes.map((n) => n.node.id).sort();
      expect(ids).toEqual(['file-hl', 'file-seed', 'file-sel', 'route-1']);
      expect(scene.totalMatchingNodes).toBe(4);
    });

    it('applies focus mode neighborhood filtering respecting relationFilter and anchor fallback', () => {
      const nodes = [
        makeNode({ id: 'a' }),
        makeNode({ id: 'b' }),
        makeNode({ id: 'c' }),
        makeNode({ id: 'd' }),
      ];
      const edges = [
        makeEdge('a', 'b', { relation: 'IMPORTS' }),
        makeEdge('a', 'c', { relation: 'TESTS' }),
        makeEdge('c', 'd', { relation: 'IMPORTS' }),
      ];

      // Focus anchored on selectedNodeId with relationFilter IMPORTS
      const selectedFocus = buildCanvasScene(
        makeGraph(nodes, edges),
        makeOptions({
          focusMode: true,
          selectedNodeId: 'a',
          relationFilter: 'IMPORTS',
        }),
      );
      expect(selectedFocus.nodes.map((n) => n.node.id).sort()).toEqual(['a', 'b']);

      // Focus falls back to seedIds / highlightedIds when nothing is selected
      const seedFocus = buildCanvasScene(
        makeGraph(nodes, edges),
        makeOptions({
          focusMode: true,
          seedIds: new Set(['c']),
        }),
      );
      expect(seedFocus.nodes.map((n) => n.node.id).sort()).toEqual(['a', 'c', 'd']);

      // Focus without any anchor shows all nodes
      const noAnchorFocus = buildCanvasScene(
        makeGraph(nodes, edges),
        makeOptions({ focusMode: true }),
      );
      expect(noAnchorFocus.nodes).toHaveLength(4);
    });

    it('prioritizes pinned nodes under nodeLimit and falls back to degree then id sorting', () => {
      const nodes = [
        makeNode({ id: 'z', degree: 10 }),
        makeNode({ id: 'a', degree: 10 }),
        makeNode({ id: 'low-sel', degree: 1 }),
        makeNode({ id: 'low-seed', degree: 1 }),
      ];
      const scene = buildCanvasScene(
        makeGraph(nodes),
        makeOptions({
          nodeLimit: 3,
          selectedNodeId: 'low-sel',
          seedIds: new Set(['low-seed']),
        }),
      );

      expect(scene.totalMatchingNodes).toBe(4);
      expect(scene.nodes.map((n) => n.node.id).sort()).toEqual(['a', 'low-seed', 'low-sel']);
    });

    it('deduplicates edges, drops self-loops and missing endpoints, styles relations, and caps at MAX_RENDERED_EDGES', () => {
      const nodes = [
        makeNode({ id: 'seed' }),
        makeNode({ id: 'hl1' }),
        makeNode({ id: 'hl2' }),
        makeNode({ id: 'other' }),
      ];
      const edges = [
        makeEdge('seed', 'seed', { relation: 'IMPORTS' }), // self-loop skipped
        makeEdge('seed', 'missing', { relation: 'IMPORTS' }), // missing endpoint skipped
        makeEdge('seed', 'hl1', { relation: 'IMPORTS' }),
        makeEdge('seed', 'hl1', { relation: 'IMPORTS' }), // duplicate skipped
        makeEdge('hl1', 'hl2', { relation: 'CALLS', confidence: 'INFERRED' }),
        makeEdge('other', 'hl2', { relation: 'CO_CHANGES_WITH' }),
        makeEdge('other', 'hl1', { relation: 'TESTS' }),
        makeEdge('other', 'seed', { relation: 'ROUTES_TO' }),
      ];

      const scene = buildCanvasScene(
        makeGraph(nodes, edges),
        makeOptions({
          seedIds: new Set(['seed']),
          highlightedIds: new Set(['hl1', 'hl2']),
        }),
      );

      expect(scene.totalMatchingEdges).toBe(5);
      expect(scene.edges).toHaveLength(5);

      const byKey = new Map(scene.edges.map((e) => [e.key, e]));
      expect(byKey.get('seed->hl1:IMPORTS')?.strokeVar).toBe('var(--danger)');
      expect(byKey.get('hl1->hl2:CALLS')?.strokeVar).toBe('var(--warning)');
      expect(byKey.get('hl1->hl2:CALLS')?.dashed).toBe(true);
      expect(byKey.get('other->hl2:CO_CHANGES_WITH')?.strokeVar).toBe('var(--chart-4)');
      expect(byKey.get('other->hl2:CO_CHANGES_WITH')?.dashed).toBe(true);
      expect(byKey.get('other->hl1:TESTS')?.strokeVar).toBe('var(--success)');
      expect(byKey.get('other->seed:ROUTES_TO')?.strokeVar).toBe('var(--info)');
      expect(byKey.get('seed->hl1:IMPORTS')?.pathD).toMatch(/^M .+ Q .+ .+$/);

      // Verify bidirectional adjacency lookup
      expect(scene.neighborsById.get('seed')?.has('hl1')).toBe(true);
      expect(scene.neighborsById.get('hl1')?.has('seed')).toBe(true);

      // Verify MAX_RENDERED_EDGES cap
      const manyNodes = Array.from({ length: 30 }, (_, i) => makeNode({ id: `m${i}` }));
      const manyEdges: GraphEdge[] = [];
      for (let i = 0; i < manyNodes.length; i += 1) {
        for (let j = i + 1; j < manyNodes.length; j += 1) {
          manyEdges.push(makeEdge(manyNodes[i].id, manyNodes[j].id));
        }
      }
      const cappedScene = buildCanvasScene(makeGraph(manyNodes, manyEdges), makeOptions());
      expect(cappedScene.totalMatchingEdges).toBe(manyEdges.length);
      expect(cappedScene.edges).toHaveLength(MAX_RENDERED_EDGES);
    });
  });

  describe('highlight, dimming, and label visibility helpers', () => {
    it('computes activeHighlight with hover taking precedence over selection', () => {
      const nodes = [makeNode({ id: 'a' }), makeNode({ id: 'b' }), makeNode({ id: 'c' })];
      const edges = [makeEdge('a', 'b')];
      const scene = buildCanvasScene(makeGraph(nodes, edges), makeOptions());

      const hl = computeActiveHighlight(scene, 'a', 'c', new Set(), new Set());
      expect(hl.hoveredId).toBe('a');
      expect(hl.activeFocusId).toBe('a');
      expect(hl.hasEmphasis).toBe(true);
      expect([...hl.connectedIds].sort()).toEqual(['a', 'b']);

      const itemA = scene.nodes.find((n) => n.node.id === 'a')!;
      const itemB = scene.nodes.find((n) => n.node.id === 'b')!;
      const itemC = scene.nodes.find((n) => n.node.id === 'c')!;
      expect(isCanvasNodeDimmed(itemA, hl)).toBe(false);
      expect(isCanvasNodeDimmed(itemB, hl)).toBe(false);
      expect(isCanvasNodeDimmed(itemC, hl)).toBe(true);

      const edge = scene.edges[0];
      expect(isCanvasEdgeActive(edge, hl)).toBe(true);
      expect(isCanvasEdgeDimmed(edge, hl)).toBe(false);

      const hlC = computeActiveHighlight(scene, null, 'c', new Set(), new Set());
      expect(isCanvasEdgeActive(edge, hlC)).toBe(false);
      expect(isCanvasEdgeDimmed(edge, hlC)).toBe(true);

      // Without focusId, emphasis from seeds dims non-seed/non-highlighted nodes but not edges
      const seedHl = computeActiveHighlight(scene, null, null, new Set(['a']), new Set());
      expect(isCanvasEdgeDimmed(edge, seedHl)).toBe(false);
      expect(isCanvasNodeDimmed(itemC, seedHl)).toBe(true);
    });

    it('determines label visibility based on flags, hover, zoom, and node count', () => {
      const scene = buildCanvasScene(makeGraph([makeNode({ id: 'n' })]), makeOptions());
      const baseItem = scene.nodes[0];
      const emptyHl = computeActiveHighlight(scene, null, null, new Set(), new Set());

      expect(shouldShowNodeLabel(baseItem, emptyHl, 1, 80)).toBe(false);
      expect(shouldShowNodeLabel(baseItem, emptyHl, 1, 45)).toBe(true);
      expect(shouldShowNodeLabel(baseItem, emptyHl, 1.25, 80)).toBe(true);

      const hoverHl = computeActiveHighlight(scene, 'n', null, new Set(), new Set());
      expect(shouldShowNodeLabel(baseItem, hoverHl, 1, 80)).toBe(true);
      expect(shouldShowNodeLabel({ ...baseItem, isGodNode: true }, emptyHl, 1, 80)).toBe(true);
      expect(shouldShowNodeLabel({ ...baseItem, isSeed: true }, emptyHl, 1, 80)).toBe(true);
      expect(shouldShowNodeLabel({ ...baseItem, isSelected: true }, emptyHl, 1, 80)).toBe(true);
      expect(shouldShowNodeLabel({ ...baseItem, isHighlighted: true }, emptyHl, 1, 80)).toBe(
        true,
      );
    });
  });

  describe('ARIA summary, top symbols, and kind badge helpers', () => {
    it('formats ARIA summary using de-DE 3-decimal PageRank and root fallback', () => {
      const summary = nodeAriaSummary(
        makeNode({
          id: 'pkg/main.go',
          kind: 'file',
          subsystem: '',
          pageRank: 0.1236,
          degree: 5,
          inDegree: 2,
          outDegree: 3,
        }),
      );
      expect(summary).toBe(
        'pkg/main.go · Typ: file · Subsystem: root · PageRank: 0,124 · Grad: 5 (In 2 / Out 3)',
      );
    });

    it('extracts up to 6 top symbols from symbols or symbolDefs', () => {
      expect(
        topSymbolsForNode(
          makeNode({
            id: 'a',
            symbols: ['s1', 's2', 's3', 's4', 's5', 's6', 's7'],
          }),
        ),
      ).toEqual(['s1', 's2', 's3', 's4', 's5', 's6']);

      expect(
        topSymbolsForNode(
          makeNode({
            id: 'b',
            symbolDefs: Array.from({ length: 7 }, (_, i) => ({
              name: `fn${i}`,
              kind: 'function',
              file: 'b.ts',
              line: i + 1,
              exported: true,
            })),
          }),
        ),
      ).toEqual(['fn0:1', 'fn1:2', 'fn2:3', 'fn3:4', 'fn4:5', 'fn5:6']);

      expect(topSymbolsForNode(makeNode({ id: 'c' }))).toEqual([]);
    });

    it('maps node kinds to zenit-ui badge statuses', () => {
      expect(kindBadgeStatus('route')).toBe('info');
      expect(kindBadgeStatus('package')).toBe('success');
      expect(kindBadgeStatus('schema')).toBe('warning');
      expect(kindBadgeStatus('doc')).toBe('neutral');
      expect(kindBadgeStatus('file')).toBe('neutral');
      expect(kindBadgeStatus('symbol')).toBe('neutral');
    });
  });
});
