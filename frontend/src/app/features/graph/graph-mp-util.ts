import type {
  CodeGraphSummary,
  GraphEdge,
  GraphImpactReport,
  GraphNode,
  ImpactedNode,
} from '../../core/models';
import type {
  MultiProjectCrossLink,
  MultiProjectGraphSummary,
} from '../../core/graph-intel-api.service';

export type MultiEdgeFilter =
  | 'all'
  | 'CALLS_API'
  | 'IMPORTS'
  | 'SHARES_CONTRACT'
  | 'CALLS';

export interface EdgeFilterChip {
  readonly value: MultiEdgeFilter;
  readonly label: string;
}

export interface ImpactProjectGroup {
  layerId: string;
  layerName: string;
  isSeedProject: boolean;
  items: ImpactedNode[];
}

export interface ImpactSuggestion {
  value: string;
  label: string;
}

export const EDGE_FILTER_CHIPS: readonly EdgeFilterChip[] = [
  { value: 'all', label: 'Alle Relationen' },
  { value: 'CALLS_API', label: 'CALLS_API (Routen)' },
  { value: 'IMPORTS', label: 'IMPORTS (Pakete)' },
  { value: 'SHARES_CONTRACT', label: 'SHARES_CONTRACT' },
  { value: 'CALLS', label: 'CALLS' },
];

export const IMPACT_DEPTH_OPTIONS: readonly number[] = [1, 2, 3, 4, 5, 6];

export function extractLayerPrefix(nodeId: string): string {
  const idx = nodeId.indexOf('::');
  return idx > 0 ? nodeId.slice(0, idx) : '';
}

export function stripLayerPrefix(nodeId: string): string {
  const idx = nodeId.indexOf('::');
  return idx > 0 ? nodeId.slice(idx + 2) : nodeId;
}

export function pairKey(fromLayer: string, toLayer: string): string {
  return `${fromLayer}=>${toLayer}`;
}

/**
 * Builds a filtered view of `fed.unified` for `<app-graph-canvas>` based on
 * selected project chips, edge relation filter (`CALLS_API`, `IMPORTS`,
 * `SHARES_CONTRACT`, `CALLS`), and cross-project-only toggle.
 */
export function filterUnifiedGraph(
  fed: MultiProjectGraphSummary | null,
  layerFilter: ReadonlySet<string>,
  relFilter: MultiEdgeFilter,
  crossOnly: boolean,
  impactSeedIds: readonly string[],
  impactAffectedIds: readonly string[],
): CodeGraphSummary | null {
  const unified = fed?.unified;
  if (!fed || !unified) return null;

  const nodeById = new Map<string, GraphNode>();
  for (const n of unified.nodes ?? []) {
    nodeById.set(n.id, n);
  }

  const crossMetaByEdge = new Map<string, MultiProjectCrossLink>();
  for (const cl of fed.crossLayerLinks ?? []) {
    crossMetaByEdge.set(`${cl.fromNode}->${cl.toNode}`, cl);
  }

  const nodes = (unified.nodes ?? []).filter((n) => {
    if (layerFilter.size === 0) return true;
    const lid = extractLayerPrefix(n.id);
    return !lid || layerFilter.has(lid);
  });
  const allowedIds = new Set(nodes.map((n) => n.id));

  const matchesRelation = (e: GraphEdge): boolean => {
    if (relFilter === 'all') return true;
    const toNode = nodeById.get(e.to);
    const fromNode = nodeById.get(e.from);
    const cl = crossMetaByEdge.get(`${e.from}->${e.to}`);
    const relation: string = e.relation;

    if (relFilter === 'CALLS_API') {
      return (
        Boolean(cl?.route) ||
        toNode?.kind === 'route' ||
        fromNode?.kind === 'route' ||
        relation === 'ROUTES_TO' ||
        relation === 'CALLS_API'
      );
    }
    if (relFilter === 'IMPORTS') {
      return relation === 'IMPORTS' || Boolean(cl?.package);
    }
    if (relFilter === 'SHARES_CONTRACT') {
      const isContractCross = Boolean(cl && !cl.route && !cl.package);
      return (
        isContractCross ||
        toNode?.kind === 'schema' ||
        fromNode?.kind === 'schema' ||
        relation === 'REFERENCES' ||
        relation === 'SHARES_CONTRACT'
      );
    }
    if (relFilter === 'CALLS') {
      return relation === 'CALLS';
    }
    return true;
  };

  const edges = (unified.edges ?? []).filter((e) => {
    if (!allowedIds.has(e.from) || !allowedIds.has(e.to)) return false;
    if (crossOnly) {
      const lFrom = extractLayerPrefix(e.from);
      const lTo = extractLayerPrefix(e.to);
      if (!lFrom || !lTo || lFrom === lTo) return false;
    }
    return matchesRelation(e);
  });

  // If crossOnly is active, prioritize keeping connected nodes visible
  let finalNodes = nodes;
  if (crossOnly && edges.length > 0) {
    const connected = new Set<string>();
    for (const e of edges) {
      connected.add(e.from);
      connected.add(e.to);
    }
    for (const id of impactSeedIds) connected.add(id);
    for (const id of impactAffectedIds) connected.add(id);
    finalNodes = nodes.filter((n) => connected.has(n.id));
  }

  return {
    ...unified,
    nodes: finalNodes,
    edges,
    nodeCount: finalNodes.length,
    edgeCount: edges.length,
  };
}

export function buildImpactTargetSuggestions(
  fed: MultiProjectGraphSummary | null,
): ImpactSuggestion[] {
  if (!fed) return [];
  const seen = new Set<string>();
  const out: ImpactSuggestion[] = [];
  const push = (value: string, label: string): void => {
    if (!value || seen.has(value)) return;
    seen.add(value);
    out.push({ value, label });
  };

  for (const rel of fed.projectMatrix ?? []) {
    for (const ep of rel.sampleEndpoints ?? []) {
      push(ep, `${ep} (${rel.fromName} → ${rel.toName})`);
    }
  }
  for (const ep of (fed.apiConnections?.endpoints ?? []).slice(0, 40)) {
    const label = `${ep.method || 'GET'} ${ep.path}`;
    push(label, `${label} [${ep.backendLayer || ep.group}]`);
  }
  for (const hub of (fed.unified?.godNodes ?? []).slice(0, 20)) {
    push(
      hub.id,
      `${stripLayerPrefix(hub.id)} (${extractLayerPrefix(hub.id) || hub.subsystem})`,
    );
  }
  return out.slice(0, 80);
}

export function buildImpactProjectGroups(
  rep: GraphImpactReport | null,
  layerNameById: ReadonlyMap<string, string>,
): ImpactProjectGroup[] {
  if (!rep) return [];

  const seedLayers = new Set<string>();
  for (const seed of rep.resolvedSeeds ?? []) {
    const lid = extractLayerPrefix(seed.id);
    if (lid) seedLayers.add(lid);
  }

  const byLayer = new Map<string, ImpactedNode[]>();
  for (const item of rep.affectedNodes ?? []) {
    const lid = extractLayerPrefix(item.node.id) || 'workspace';
    const list = byLayer.get(lid);
    if (list) {
      list.push(item);
    } else {
      byLayer.set(lid, [item]);
    }
  }

  const groups: ImpactProjectGroup[] = [];
  for (const [layerId, items] of byLayer.entries()) {
    const sorted = [...items].sort(
      (a, b) => a.distance - b.distance || b.score - a.score,
    );
    groups.push({
      layerId,
      layerName: layerNameById.get(layerId) ?? layerId,
      isSeedProject: seedLayers.has(layerId),
      items: sorted,
    });
  }

  groups.sort((a, b) => {
    if (a.isSeedProject !== b.isSeedProject) return a.isSeedProject ? -1 : 1;
    return b.items.length - a.items.length;
  });
  return groups;
}
