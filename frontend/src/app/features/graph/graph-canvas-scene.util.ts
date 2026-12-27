import type { ZBadgeStatus } from 'zenit-ui';
import type { CodeGraphSummary, GraphEdge, GraphNode } from '../../core/models';
import { formatDecimal3 } from './graph-ui.util';

export type NodeKindFilter = 'all' | 'file' | 'package' | 'route' | 'doc' | 'schema';

export type EdgeRelationFilter =
  | 'all'
  | 'IMPORTS'
  | 'CALLS'
  | 'REFERENCES'
  | 'ROUTES_TO'
  | 'TESTS'
  | 'INJECTS'
  | 'CO_CHANGES_WITH';

export interface CanvasClusterHalo {
  name: string;
  cx: number;
  cy: number;
  r: number;
  labelX: number;
  labelY: number;
  colorVar: string;
  count: number;
}

export interface CanvasNodeItem {
  node: GraphNode;
  x: number;
  y: number;
  r: number;
  shortLabel: string;
  colorVar: string;
  isGodNode: boolean;
  isSelected: boolean;
  isSeed: boolean;
  isHighlighted: boolean;
}

export interface CanvasEdgeItem {
  key: string;
  from: string;
  to: string;
  relation: GraphEdge['relation'];
  confidence: GraphEdge['confidence'];
  weight: number;
  pathD: string;
  strokeVar: string;
  strokeWidth: number;
  strokeOpacity: number;
  dashed: boolean;
}

export interface CanvasSceneModel {
  clusters: CanvasClusterHalo[];
  nodes: CanvasNodeItem[];
  edges: CanvasEdgeItem[];
  neighborsById: Map<string, Set<string>>;
  legendSubsystems: { name: string; colorVar: string }[];
  totalMatchingNodes: number;
  totalMatchingEdges: number;
}

export interface CanvasHighlightState {
  hoveredId: string;
  activeFocusId: string;
  hasEmphasis: boolean;
  connectedIds: Set<string>;
}

export interface CanvasSceneOptions {
  kindFilter: NodeKindFilter;
  relationFilter: EdgeRelationFilter;
  nodeLimit: number;
  selectedNodeId: string | null;
  seedIds: ReadonlySet<string>;
  highlightedIds: ReadonlySet<string>;
  focusMode: boolean;
}

export const BASE_WIDTH = 960;
export const BASE_HEIGHT = 480;
export const MIN_ZOOM = 0.4;
export const MAX_ZOOM = 2.8;
export const MAX_RENDERED_EDGES = 260;

export const SUBSYSTEM_COLORS: readonly string[] = [
  'var(--chart-1)',
  'var(--chart-2)',
  'var(--chart-3)',
  'var(--chart-4)',
  'var(--accent)',
  'var(--info)',
];

export const NODE_KIND_OPTIONS: readonly { value: NodeKindFilter; label: string }[] = [
  { value: 'all', label: 'Alle Typen' },
  { value: 'file', label: 'Dateien (file)' },
  { value: 'package', label: 'Pakete (package)' },
  { value: 'route', label: 'Routen (route)' },
  { value: 'doc', label: 'Dokumente (doc)' },
  { value: 'schema', label: 'Schemas (schema)' },
];

export const EDGE_RELATION_OPTIONS: readonly { value: EdgeRelationFilter; label: string }[] = [
  { value: 'all', label: 'Alle Kanten' },
  { value: 'IMPORTS', label: 'IMPORTS' },
  { value: 'CALLS', label: 'CALLS' },
  { value: 'REFERENCES', label: 'REFERENCES' },
  { value: 'ROUTES_TO', label: 'ROUTES_TO' },
  { value: 'TESTS', label: 'TESTS' },
  { value: 'INJECTS', label: 'INJECTS' },
  { value: 'CO_CHANGES_WITH', label: 'CO_CHANGES_WITH' },
];

export const NODE_LIMIT_OPTIONS: readonly number[] = [40, 80, 140];

export function clamp(val: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, val));
}

export function hasFocusAnchor(
  selectedNodeId: string | null | undefined,
  seedIds: ReadonlySet<string>,
  highlightedIds: ReadonlySet<string>,
): boolean {
  return Boolean(selectedNodeId) || seedIds.size > 0 || highlightedIds.size > 0;
}

export function computeViewBox(zoom: number, panX: number, panY: number): string {
  const safeZoom = zoom > 0 && Number.isFinite(zoom) ? zoom : 1;
  const vbW = BASE_WIDTH / safeZoom;
  const vbH = BASE_HEIGHT / safeZoom;
  const vbX = (BASE_WIDTH - vbW) / 2 + panX;
  const vbY = (BASE_HEIGHT - vbH) / 2 + panY;
  return `${vbX.toFixed(1)} ${vbY.toFixed(1)} ${vbW.toFixed(1)} ${vbH.toFixed(1)}`;
}

export function pinPriority(
  id: string,
  selectedId: string,
  seeds: ReadonlySet<string>,
  highlighted: ReadonlySet<string>,
): number {
  if (id === selectedId) return 3;
  if (seeds.has(id)) return 2;
  if (highlighted.has(id)) return 1;
  return 0;
}

export function computeNodeRadius(rank: number, maxRank: number, isGodNode: boolean): number {
  const ratio = Math.sqrt(Math.max(0, Math.min(1, rank / Math.max(0.0001, maxRank))));
  const base = 6.5 + ratio * 10.5;
  return Number((isGodNode ? Math.max(base, 13) : base).toFixed(1));
}

export function truncateCanvasLabel(label: string, maxLen: number): string {
  const cleaned = label.split('/').pop() || label;
  if (cleaned.length <= maxLen) return cleaned;
  return `${cleaned.slice(0, maxLen - 1)}…`;
}

export function placeNodeInCluster(
  cx: number,
  cy: number,
  haloR: number,
  idx: number,
  total: number,
  clusterIndex: number,
): { x: number; y: number } {
  if (total <= 1) {
    return { x: cx, y: cy };
  }
  if (idx === 0 && total >= 4) {
    return { x: cx, y: cy };
  }

  const offsetAngle = clusterIndex * 0.55;
  const rem = total >= 4 ? total - 1 : total;
  const remIdx = total >= 4 ? idx - 1 : idx;

  if (rem <= 10) {
    const angle = (2 * Math.PI * remIdx) / Math.max(1, rem) + offsetAngle;
    const radius = Math.min(haloR - 14, total <= 3 ? 28 : haloR * 0.68);
    return {
      x: clamp(cx + radius * Math.cos(angle), 36, BASE_WIDTH - 36),
      y: clamp(cy + radius * Math.sin(angle), 34, BASE_HEIGHT - 30),
    };
  }

  // Two concentric rings for larger clusters so 80-140 nodes remain readable
  const innerCap = Math.min(10, Math.ceil(rem * 0.42));
  if (remIdx < innerCap) {
    const angle = (2 * Math.PI * remIdx) / innerCap + offsetAngle;
    const radius = Math.max(22, haloR * 0.44);
    return {
      x: clamp(cx + radius * Math.cos(angle), 36, BASE_WIDTH - 36),
      y: clamp(cy + radius * Math.sin(angle), 34, BASE_HEIGHT - 30),
    };
  }

  const outerCount = Math.max(1, rem - innerCap);
  const outerIdx = remIdx - innerCap;
  const angle = (2 * Math.PI * outerIdx) / outerCount + offsetAngle + 0.25;
  const radius = Math.max(36, haloR * 0.82);
  return {
    x: clamp(cx + radius * Math.cos(angle), 36, BASE_WIDTH - 36),
    y: clamp(cy + radius * Math.sin(angle), 34, BASE_HEIGHT - 30),
  };
}

export function buildCanvasScene(
  summary: CodeGraphSummary | null,
  options: CanvasSceneOptions,
): CanvasSceneModel {
  if (!summary || !summary.nodes || summary.nodes.length === 0) {
    return {
      clusters: [],
      nodes: [],
      edges: [],
      neighborsById: new Map(),
      legendSubsystems: [],
      totalMatchingNodes: 0,
      totalMatchingEdges: 0,
    };
  }

  const kind = options.kindFilter;
  const relation = options.relationFilter;
  const limit = options.nodeLimit;
  const selectedId = options.selectedNodeId || '';
  const seeds = options.seedIds;
  const highlighted = options.highlightedIds;
  const isFocus = options.focusMode && hasFocusAnchor(selectedId, seeds, highlighted);
  const godIds = new Set((summary.godNodes ?? []).map((g) => g.id));

  const allEdges = summary.edges ?? [];
  const relationFilteredEdges =
    relation === 'all' ? allEdges : allEdges.filter((e) => e.relation === relation);

  let allowedByFocus: Set<string> | null = null;
  if (isFocus) {
    allowedByFocus = new Set<string>();
    const anchorIds = new Set<string>();
    if (selectedId) {
      anchorIds.add(selectedId);
    } else {
      seeds.forEach((id) => anchorIds.add(id));
      highlighted.forEach((id) => anchorIds.add(id));
    }
    anchorIds.forEach((id) => allowedByFocus!.add(id));
    for (const e of relationFilteredEdges) {
      if (anchorIds.has(e.from)) allowedByFocus.add(e.to);
      if (anchorIds.has(e.to)) allowedByFocus.add(e.from);
    }
  }

  const pinnedIds = new Set<string>();
  if (selectedId) pinnedIds.add(selectedId);
  seeds.forEach((id) => pinnedIds.add(id));
  highlighted.forEach((id) => pinnedIds.add(id));

  const matchingNodes = summary.nodes.filter((n) => {
    if (allowedByFocus && !allowedByFocus.has(n.id)) return false;
    if (kind !== 'all' && n.kind !== kind && !pinnedIds.has(n.id)) return false;
    return true;
  });

  const hasPageRank = matchingNodes.some((n) => (n.pageRank ?? 0) > 0);
  const rankValue = (n: GraphNode): number => (hasPageRank ? (n.pageRank ?? 0) : n.degree);

  const sortedNodes = [...matchingNodes].sort((a, b) => {
    const pinDiff =
      pinPriority(b.id, selectedId, seeds, highlighted) -
      pinPriority(a.id, selectedId, seeds, highlighted);
    if (pinDiff !== 0) return pinDiff;
    const rDiff = rankValue(b) - rankValue(a);
    if (rDiff !== 0) return rDiff;
    if (b.degree !== a.degree) return b.degree - a.degree;
    return a.id.localeCompare(b.id);
  });

  const visibleNodes = sortedNodes.slice(0, limit);
  const maxRank = Math.max(0.0001, ...visibleNodes.map((n) => rankValue(n)));

  // Group visible nodes by subsystem
  const bySubsystem = new Map<string, GraphNode[]>();
  for (const node of visibleNodes) {
    const sub = node.subsystem || 'root';
    const bucket = bySubsystem.get(sub);
    if (bucket) {
      bucket.push(node);
    } else {
      bySubsystem.set(sub, [node]);
    }
  }

  const subsystemEntries = [...bySubsystem.entries()].sort((a, b) => b[1].length - a[1].length);
  const clusterCount = subsystemEntries.length;
  const centerX = BASE_WIDTH / 2;
  const centerY = BASE_HEIGHT / 2;

  const clusters: CanvasClusterHalo[] = [];
  const legendSubsystems: { name: string; colorVar: string }[] = [];
  const posById = new Map<string, { x: number; y: number }>();
  const positionedNodes: CanvasNodeItem[] = [];
  const hasEmphasisSet = seeds.size > 0 || highlighted.size > 0;

  subsystemEntries.forEach(([subName, members], cIdx) => {
    const colorVar = SUBSYSTEM_COLORS[cIdx % SUBSYSTEM_COLORS.length];
    legendSubsystems.push({ name: subName, colorVar });

    const sortedMembers = [...members].sort((a, b) => rankValue(b) - rankValue(a));
    const count = sortedMembers.length;

    let cx = centerX;
    let cy = centerY;
    let haloR = Math.min(185, 56 + Math.sqrt(count) * 26);

    if (clusterCount > 1) {
      const angle = (2 * Math.PI * cIdx) / clusterCount - Math.PI / 2;
      const orbitX = clusterCount <= 3 ? 255 : clusterCount <= 6 ? 305 : 345;
      const orbitY = clusterCount <= 3 ? 115 : clusterCount <= 6 ? 148 : 162;
      cx = clamp(centerX + orbitX * Math.cos(angle), 95, BASE_WIDTH - 95);
      cy = clamp(centerY + orbitY * Math.sin(angle), 74, BASE_HEIGHT - 68);
      haloR = clamp(38 + Math.sqrt(count) * 19, 44, clusterCount <= 4 ? 128 : 96);
    }

    clusters.push({
      name: subName,
      cx,
      cy,
      r: haloR,
      labelX: cx,
      labelY: clamp(cy - haloR - 7, 16, BASE_HEIGHT - 12),
      colorVar,
      count,
    });

    sortedMembers.forEach((node, mIdx) => {
      const { x, y } = placeNodeInCluster(cx, cy, haloR, mIdx, count, cIdx);
      const r = computeNodeRadius(rankValue(node), maxRank, godIds.has(node.id));
      posById.set(node.id, { x, y });

      positionedNodes.push({
        node,
        x,
        y,
        r,
        shortLabel: truncateCanvasLabel(node.label || node.id, 18),
        colorVar,
        isGodNode: godIds.has(node.id),
        isSelected: selectedId === node.id,
        isSeed: seeds.has(node.id),
        isHighlighted: highlighted.has(node.id),
      });
    });
  });

  // Build visible edges & fast O(1) adjacency lookup for hover highlighting
  const candidateEdges: GraphEdge[] = [];
  const seenEdgeKeys = new Set<string>();
  const neighborsById = new Map<string, Set<string>>();
  const linkNeighbors = (a: string, b: string) => {
    let setA = neighborsById.get(a);
    if (!setA) {
      setA = new Set<string>();
      neighborsById.set(a, setA);
    }
    setA.add(b);
  };

  for (const edge of relationFilteredEdges) {
    if (edge.from === edge.to) continue;
    if (!posById.has(edge.from) || !posById.has(edge.to)) continue;
    const key = `${edge.from}->${edge.to}:${edge.relation}`;
    if (seenEdgeKeys.has(key)) continue;
    seenEdgeKeys.add(key);
    candidateEdges.push(edge);
    linkNeighbors(edge.from, edge.to);
    linkNeighbors(edge.to, edge.from);
  }

  const edgePriority = (e: GraphEdge): number => {
    let p = e.weight ?? 1;
    if (selectedId && (e.from === selectedId || e.to === selectedId)) p += 200;
    if (seeds.has(e.from) || seeds.has(e.to)) p += 150;
    if (highlighted.has(e.from) && highlighted.has(e.to)) p += 120;
    else if (highlighted.has(e.from) || highlighted.has(e.to)) p += 60;
    if (e.relation === 'ROUTES_TO' || e.relation === 'CO_CHANGES_WITH') p += 10;
    return p;
  };

  candidateEdges.sort((a, b) => edgePriority(b) - edgePriority(a));

  const svgEdges: CanvasEdgeItem[] = [];
  for (const edge of candidateEdges.slice(0, MAX_RENDERED_EDGES)) {
    const fromPos = posById.get(edge.from)!;
    const toPos = posById.get(edge.to)!;
    const midX = (fromPos.x + toPos.x) / 2;
    const midY = (fromPos.y + toPos.y) / 2;
    const ctrlX = midX + (centerX - midX) * 0.14;
    const ctrlY = midY + (centerY - midY) * 0.14;
    const pathD = `M ${fromPos.x.toFixed(1)} ${fromPos.y.toFixed(1)} Q ${ctrlX.toFixed(1)} ${ctrlY.toFixed(1)} ${toPos.x.toFixed(1)} ${toPos.y.toFixed(1)}`;

    const isSeedEdge = seeds.has(edge.from) || seeds.has(edge.to);
    const isImpactEdge =
      (seeds.has(edge.from) || highlighted.has(edge.from)) &&
      (seeds.has(edge.to) || highlighted.has(edge.to));

    let strokeVar = 'var(--border-control)';
    let strokeWidth = 1.1;
    let strokeOpacity = hasEmphasisSet ? 0.18 : 0.42;

    if (isSeedEdge && isImpactEdge) {
      strokeVar = 'var(--danger)';
      strokeWidth = 2;
      strokeOpacity = 0.9;
    } else if (isImpactEdge) {
      strokeVar = 'var(--warning)';
      strokeWidth = 1.8;
      strokeOpacity = 0.85;
    } else if (edge.relation === 'CO_CHANGES_WITH') {
      strokeVar = 'var(--chart-4)';
      strokeOpacity = hasEmphasisSet ? 0.2 : 0.55;
    } else if (edge.relation === 'TESTS') {
      strokeVar = 'var(--success)';
      strokeOpacity = hasEmphasisSet ? 0.2 : 0.5;
    } else if (edge.relation === 'CALLS' || edge.relation === 'ROUTES_TO') {
      strokeVar = 'var(--info)';
      strokeOpacity = hasEmphasisSet ? 0.2 : 0.5;
    }

    svgEdges.push({
      key: `${edge.from}->${edge.to}:${edge.relation}`,
      from: edge.from,
      to: edge.to,
      relation: edge.relation,
      confidence: edge.confidence,
      weight: edge.weight ?? 1,
      pathD,
      strokeVar,
      strokeWidth,
      strokeOpacity,
      dashed: edge.confidence === 'INFERRED' || edge.relation === 'CO_CHANGES_WITH',
    });
  }

  return {
    clusters,
    nodes: positionedNodes,
    edges: svgEdges,
    neighborsById,
    legendSubsystems,
    totalMatchingNodes: matchingNodes.length,
    totalMatchingEdges: candidateEdges.length,
  };
}

export function computeActiveHighlight(
  scene: CanvasSceneModel,
  hoveredNodeId: string | null,
  selectedNodeId: string | null,
  seedSet: ReadonlySet<string>,
  highlightedSet: ReadonlySet<string>,
): CanvasHighlightState {
  const hoveredId = hoveredNodeId || '';
  const selectedId = selectedNodeId || '';
  const activeFocusId = hoveredId || selectedId;
  const hasEmphasis = Boolean(activeFocusId) || seedSet.size > 0 || highlightedSet.size > 0;
  const connectedIds = new Set<string>();

  if (activeFocusId) {
    connectedIds.add(activeFocusId);
    const neighbors = scene.neighborsById.get(activeFocusId);
    if (neighbors) {
      for (const nId of neighbors) {
        connectedIds.add(nId);
      }
    }
  }

  return {
    hoveredId,
    activeFocusId,
    hasEmphasis,
    connectedIds,
  };
}

export function isCanvasNodeDimmed(
  item: CanvasNodeItem,
  highlight: CanvasHighlightState,
): boolean {
  if (highlight.activeFocusId) {
    return (
      !highlight.connectedIds.has(item.node.id) &&
      !item.isSeed &&
      !item.isHighlighted
    );
  }
  return highlight.hasEmphasis && !item.isSeed && !item.isHighlighted;
}

export function isCanvasEdgeActive(
  edge: CanvasEdgeItem,
  highlight: CanvasHighlightState,
): boolean {
  const focus = highlight.activeFocusId;
  return Boolean(focus) && (edge.from === focus || edge.to === focus);
}

export function isCanvasEdgeDimmed(
  edge: CanvasEdgeItem,
  highlight: CanvasHighlightState,
): boolean {
  if (!highlight.activeFocusId) return false;
  return edge.from !== highlight.activeFocusId && edge.to !== highlight.activeFocusId;
}

export function shouldShowNodeLabel(
  item: CanvasNodeItem,
  highlight: CanvasHighlightState,
  zoom: number,
  nodeCount: number,
): boolean {
  if (item.isSelected || item.isSeed || item.isHighlighted || item.isGodNode) {
    return true;
  }
  if (highlight.hoveredId === item.node.id) {
    return true;
  }
  if (zoom >= 1.25) {
    return true;
  }
  return nodeCount <= 45;
}

export function nodeAriaSummary(node: GraphNode): string {
  const rank = formatDecimal3(node.pageRank);
  return `${node.id} · Typ: ${node.kind} · Subsystem: ${node.subsystem || 'root'} · PageRank: ${rank} · Grad: ${node.degree} (In ${node.inDegree} / Out ${node.outDegree})`;
}

export function topSymbolsForNode(node: GraphNode): string[] {
  if (node.symbols && node.symbols.length > 0) {
    return node.symbols.slice(0, 6);
  }
  if (node.symbolDefs && node.symbolDefs.length > 0) {
    return node.symbolDefs.slice(0, 6).map((s) => `${s.name}:${s.line}`);
  }
  return [];
}

export function kindBadgeStatus(kind: GraphNode['kind']): ZBadgeStatus {
  switch (kind) {
    case 'route':
      return 'info';
    case 'package':
      return 'success';
    case 'schema':
      return 'warning';
    case 'doc':
      return 'neutral';
    default:
      return 'neutral';
  }
}
