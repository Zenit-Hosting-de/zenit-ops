import type { ZBadgeStatus, ZSegmentOption } from 'zenit-ui';
import type {
  APICallerInfo,
  APIConnectionSummary,
  APIEndpointConnection,
  APIGroupSummary,
} from '../../core/graph-intel-api.service';
import { formatInt } from './graph-ui.util';

export type APIStatusFilter =
  | 'all'
  | 'problems'
  | 'method_mismatch'
  | 'broken_call'
  | 'unused_route'
  | 'matched';

export type APIScopeMode = 'single' | 'federated';

export type FlowNodeKind = 'frontend' | 'endpoint' | 'backend';

export interface FlowHoverTarget {
  kind: FlowNodeKind;
  id: string;
}

export interface FlowFrontendNode {
  id: string;
  file: string;
  shortLabel: string;
  layer?: string;
  callCount: number;
  hasProblem: boolean;
  x: number;
  y: number;
  w: number;
  h: number;
  cy: number;
}

export interface FlowEndpointNode {
  id: string;
  endpoint: APIEndpointConnection;
  shortPath: string;
  verbColor: string;
  statusColor: string;
  hasMismatch: boolean;
  x: number;
  y: number;
  w: number;
  h: number;
  cy: number;
}

export interface FlowBackendNode {
  id: string;
  file: string;
  line?: number;
  handler: string;
  shortTitle: string;
  shortSubtitle: string;
  layer?: string;
  endpointCount: number;
  hasProblem: boolean;
  x: number;
  y: number;
  w: number;
  h: number;
  cy: number;
}

export interface FlowEdge {
  key: string;
  tier: 'fe-ep' | 'ep-be';
  fromId: string;
  toId: string;
  endpointId: string;
  pathD: string;
  stroke: string;
  dashed: boolean;
  label: string;
}

export interface FlowDiagramModel {
  width: number;
  height: number;
  frontends: FlowFrontendNode[];
  endpoints: FlowEndpointNode[];
  backends: FlowBackendNode[];
  edges: FlowEdge[];
  endpointToFrontends: Map<string, Set<string>>;
  endpointToBackend: Map<string, string>;
  frontendToEndpoints: Map<string, Set<string>>;
  backendToEndpoints: Map<string, Set<string>>;
}

export interface FlowHighlightState {
  active: boolean;
  focusKind: 'none' | FlowNodeKind;
  focusId: string;
  frontends: Set<string>;
  endpoints: Set<string>;
  backends: Set<string>;
  edgeKeys: Set<string>;
}

export const MAX_DIAGRAM_ENDPOINTS = 40;
export const SVG_WIDTH = 1080;
export const COL1_X = 20;
export const COL1_W = 268;
export const COL2_X = 364;
export const COL2_W = 352;
export const COL3_X = 792;
export const COL3_W = 268;
export const HEADER_H = 44;

export const SCOPE_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'single', label: 'Aktuelles Repo / Layer' },
  { value: 'federated', label: 'Federated Cross-Repo' },
];

export const STATUS_FILTER_OPTIONS: readonly { value: APIStatusFilter; label: string }[] = [
  { value: 'all', label: 'Alle Status' },
  { value: 'problems', label: 'Nur Probleme (Mismatches & Defekte)' },
  { value: 'method_mismatch', label: 'Method-Mismatch' },
  { value: 'broken_call', label: 'Defekte Aufrufe' },
  { value: 'unused_route', label: 'Ungenutzte Routen' },
  { value: 'matched', label: 'Verbunden (OK)' },
];

export function isAPIStatusFilter(value: string): value is APIStatusFilter {
  return (
    value === 'all' ||
    value === 'problems' ||
    value === 'method_mismatch' ||
    value === 'broken_call' ||
    value === 'unused_route' ||
    value === 'matched'
  );
}

export function isEndpointProblem(ep: APIEndpointConnection): boolean {
  return (
    ep.status === 'method_mismatch' ||
    ep.status === 'broken_call' ||
    (ep.mismatchDetails ?? []).length > 0
  );
}

export function matchesApiFilter(
  ep: APIEndpointConnection,
  group: string,
  status: APIStatusFilter,
  normalizedQuery: string,
): boolean {
  if (group && ep.group !== group) return false;
  if (status === 'problems' && !isEndpointProblem(ep)) return false;
  if (status !== 'all' && status !== 'problems' && ep.status !== status) return false;

  if (!normalizedQuery) return true;

  const hayParts = [
    ep.method,
    ep.path,
    ep.normPath,
    ep.group,
    ep.status,
    ep.backendLayer ?? '',
    ep.backendFile ?? '',
    ep.backendHandler ?? '',
    ...(ep.backendQueryParams ?? []),
    ...(ep.mismatchDetails ?? []),
  ];

  for (const caller of ep.frontendCallers ?? []) {
    hayParts.push(
      caller.file,
      caller.layer ?? '',
      caller.method ?? '',
      caller.rawUrl ?? '',
      caller.responseType ?? '',
      caller.requestType ?? '',
      caller.note ?? '',
      ...(caller.queryParams ?? []),
    );
  }

  return hayParts.join(' ').toLowerCase().includes(normalizedQuery);
}

export function isQueryParamMismatched(ep: APIEndpointConnection, param: string): boolean {
  const backendParams = ep.backendQueryParams ?? [];
  if (backendParams.length === 0) return false;
  return !backendParams.includes(param);
}

export function problemBannerTitle(sum: APIConnectionSummary): string {
  const parts: string[] = [];
  if (sum.methodMismatchCount > 0) {
    parts.push(
      `${formatInt(sum.methodMismatchCount)} HTTP-Methoden-Konflikt${sum.methodMismatchCount === 1 ? '' : 'e'}`,
    );
  }
  if (sum.brokenCallCount > 0) {
    parts.push(
      `${formatInt(sum.brokenCallCount)} defekte${sum.brokenCallCount === 1 ? 'r' : ''} Frontend-Aufruf${sum.brokenCallCount === 1 ? '' : 'e'}`,
    );
  }
  return `API-Contract-Probleme erkannt: ${parts.join(' · ')}`;
}

export function groupTooltip(grp: APIGroupSummary): string {
  return `${grp.group}: ${grp.totalEndpoints} Endpoints (${grp.matchedCount} OK, ${grp.methodMismatchCount} Method-Mismatch, ${grp.brokenCallCount} defekt, ${grp.unusedRouteCount} ungenutzt)`;
}

export function groupStatusLabel(grp: APIGroupSummary): string {
  if (grp.brokenCallCount > 0 || grp.methodMismatchCount > 0) return 'Probleme';
  if (grp.unusedRouteCount > 0 && grp.matchedCount === 0) return 'Ungenutzt';
  return 'Verbunden';
}

export function callerKey(caller: APICallerInfo, idx: number): string {
  return `${caller.layer ?? ''}:${caller.file}:${caller.line ?? 0}:${caller.method ?? ''}:${idx}`;
}

export function verbPillClass(method?: string): string {
  const m = (method ?? '').toUpperCase();
  if (m === 'GET') return 'gac-verb-pill gac-verb-pill--get';
  if (m === 'POST') return 'gac-verb-pill gac-verb-pill--post';
  if (m === 'PUT') return 'gac-verb-pill gac-verb-pill--put';
  if (m === 'PATCH') return 'gac-verb-pill gac-verb-pill--patch';
  if (m === 'DELETE') return 'gac-verb-pill gac-verb-pill--delete';
  return 'gac-verb-pill gac-verb-pill--other';
}

export function endpointStatusBadge(status: string): ZBadgeStatus {
  switch (status) {
    case 'matched':
      return 'success';
    case 'method_mismatch':
      return 'warning';
    case 'broken_call':
      return 'danger';
    case 'unused_route':
      return 'neutral';
    default:
      return 'neutral';
  }
}

export function statusLabel(status: string): string {
  switch (status) {
    case 'matched':
      return 'Verbunden';
    case 'method_mismatch':
      return 'Method-Mismatch';
    case 'broken_call':
      return 'Defekter Aufruf';
    case 'unused_route':
      return 'Ungenutzte Route';
    default:
      return status || 'Unbekannt';
  }
}

export function statusShortLabel(status: string): string {
  switch (status) {
    case 'matched':
      return 'OK';
    case 'method_mismatch':
      return 'Mismatch';
    case 'broken_call':
      return 'Defekt';
    case 'unused_route':
      return 'Ungenutzt';
    default:
      return status || '—';
  }
}

export function verbColor(method?: string): string {
  const m = (method ?? '').toUpperCase();
  if (m === 'GET') return 'var(--info)';
  if (m === 'POST') return 'var(--success)';
  if (m === 'PUT' || m === 'PATCH') return 'var(--warning)';
  if (m === 'DELETE') return 'var(--danger)';
  return 'var(--text-subtle)';
}

export function statusSvgColor(status: string): string {
  switch (status) {
    case 'matched':
      return 'var(--success)';
    case 'method_mismatch':
      return 'var(--warning)';
    case 'broken_call':
      return 'var(--danger)';
    default:
      return 'var(--text-subtle)';
  }
}

export function baseName(pathStr: string): string {
  const clean = pathStr.trim();
  if (!clean) return '';
  const idx = clean.lastIndexOf('/');
  return idx >= 0 ? clean.slice(idx + 1) : clean;
}

export function truncateText(text: string, maxLen: number): string {
  if (text.length <= maxLen) return text;
  return `${text.slice(0, maxLen - 1)}…`;
}

/**
 * Pure geometric 3-tier SVG flow layout decoupled from hover state so hover stays smooth.
 */
export function buildFlowDiagram(eps: APIEndpointConnection[]): FlowDiagramModel {
  const endpointToFrontends = new Map<string, Set<string>>();
  const endpointToBackend = new Map<string, string>();
  const frontendToEndpoints = new Map<string, Set<string>>();
  const backendToEndpoints = new Map<string, Set<string>>();

  if (eps.length === 0) {
    return {
      width: SVG_WIDTH,
      height: 180,
      frontends: [],
      endpoints: [],
      backends: [],
      edges: [],
      endpointToFrontends,
      endpointToBackend,
      frontendToEndpoints,
      backendToEndpoints,
    };
  }

  const feAcc = new Map<
    string,
    { file: string; layer?: string; callCount: number; hasProblem: boolean; order: number }
  >();
  const beAcc = new Map<
    string,
    {
      file: string;
      line?: number;
      handler: string;
      layer?: string;
      endpointCount: number;
      hasProblem: boolean;
      order: number;
    }
  >();

  let feOrder = 0;
  let beOrder = 0;

  for (const ep of eps) {
    const epFeSet = new Set<string>();
    endpointToFrontends.set(ep.id, epFeSet);
    const epProblem = isEndpointProblem(ep);

    for (const caller of ep.frontendCallers ?? []) {
      if (!caller.file) continue;
      const feId = `${caller.layer ?? ''}::${caller.file}`;
      epFeSet.add(feId);
      let feSet = frontendToEndpoints.get(feId);
      if (!feSet) {
        feSet = new Set<string>();
        frontendToEndpoints.set(feId, feSet);
      }
      feSet.add(ep.id);

      const existing = feAcc.get(feId);
      const callerProb =
        caller.status === 'method_mismatch' ||
        caller.status === 'broken_call' ||
        Boolean(caller.note);
      if (existing) {
        existing.callCount++;
        if (callerProb) existing.hasProblem = true;
      } else {
        feAcc.set(feId, {
          file: caller.file,
          layer: caller.layer,
          callCount: 1,
          hasProblem: callerProb,
          order: feOrder++,
        });
      }
    }

    if (ep.backendFile || ep.backendHandler) {
      const beFile = ep.backendFile || '';
      const beHandler = ep.backendHandler || '';
      const beId = `${ep.backendLayer ?? ''}::${beFile}::${beHandler}`;
      endpointToBackend.set(ep.id, beId);
      let beSet = backendToEndpoints.get(beId);
      if (!beSet) {
        beSet = new Set<string>();
        backendToEndpoints.set(beId, beSet);
      }
      beSet.add(ep.id);

      const existing = beAcc.get(beId);
      if (existing) {
        existing.endpointCount++;
        if (epProblem) existing.hasProblem = true;
      } else {
        beAcc.set(beId, {
          file: beFile,
          line: ep.backendLine,
          handler: beHandler,
          layer: ep.backendLayer,
          endpointCount: 1,
          hasProblem: epProblem,
          order: beOrder++,
        });
      }
    }
  }

  const epCardH = 40;
  const epGap = 8;
  const sideCardH = 42;
  const sideGap = 10;

  const feList = [...feAcc.entries()].sort((a, b) => a[1].order - b[1].order);
  const beList = [...beAcc.entries()].sort((a, b) => a[1].order - b[1].order);

  const col1TotalH = feList.length * sideCardH + Math.max(0, feList.length - 1) * sideGap;
  const col2TotalH = eps.length * epCardH + Math.max(0, eps.length - 1) * epGap;
  const col3TotalH = beList.length * sideCardH + Math.max(0, beList.length - 1) * sideGap;
  const contentH = Math.max(120, col1TotalH, col2TotalH, col3TotalH);
  const height = HEADER_H + contentH + 24;

  const col1StartY = HEADER_H + Math.max(0, (contentH - col1TotalH) / 2);
  const col2StartY = HEADER_H + Math.max(0, (contentH - col2TotalH) / 2);
  const col3StartY = HEADER_H + Math.max(0, (contentH - col3TotalH) / 2);

  const fePos = new Map<string, FlowFrontendNode>();
  const frontends: FlowFrontendNode[] = feList.map(([id, info], idx) => {
    const y = col1StartY + idx * (sideCardH + sideGap);
    const node: FlowFrontendNode = {
      id,
      file: info.file,
      shortLabel: truncateText(baseName(info.file), 30),
      layer: info.layer,
      callCount: info.callCount,
      hasProblem: info.hasProblem,
      x: COL1_X,
      y,
      w: COL1_W,
      h: sideCardH,
      cy: y + sideCardH / 2,
    };
    fePos.set(id, node);
    return node;
  });

  const epPos = new Map<string, FlowEndpointNode>();
  const endpoints: FlowEndpointNode[] = eps.map((ep, idx) => {
    const y = col2StartY + idx * (epCardH + epGap);
    const node: FlowEndpointNode = {
      id: ep.id,
      endpoint: ep,
      shortPath: truncateText(ep.normPath || ep.path, 35),
      verbColor: verbColor(ep.method),
      statusColor: statusSvgColor(ep.status),
      hasMismatch: isEndpointProblem(ep),
      x: COL2_X,
      y,
      w: COL2_W,
      h: epCardH,
      cy: y + epCardH / 2,
    };
    epPos.set(ep.id, node);
    return node;
  });

  const bePos = new Map<string, FlowBackendNode>();
  const backends: FlowBackendNode[] = beList.map(([id, info], idx) => {
    const y = col3StartY + idx * (sideCardH + sideGap);
    const title = info.handler || baseName(info.file) || 'Backend Handler';
    const subBase = info.file ? baseName(info.file) + (info.line ? `:${info.line}` : '') : '';
    const subPrefix = info.layer ? `${info.layer} · ` : '';
    const node: FlowBackendNode = {
      id,
      file: info.file,
      line: info.line,
      handler: info.handler,
      shortTitle: truncateText(title, 30),
      shortSubtitle: truncateText(`${subPrefix}${subBase || `${info.endpointCount} Routen`}`, 34),
      layer: info.layer,
      endpointCount: info.endpointCount,
      hasProblem: info.hasProblem,
      x: COL3_X,
      y,
      w: COL3_W,
      h: sideCardH,
      cy: y + sideCardH / 2,
    };
    bePos.set(id, node);
    return node;
  });

  const edges: FlowEdge[] = [];
  const seenEdgeKeys = new Set<string>();

  for (const ep of eps) {
    const epNode = epPos.get(ep.id);
    if (!epNode) continue;

    for (const caller of ep.frontendCallers ?? []) {
      if (!caller.file) continue;
      const feId = `${caller.layer ?? ''}::${caller.file}`;
      const feNode = fePos.get(feId);
      if (!feNode) continue;

      const key = `fe:${feId}->${ep.id}`;
      if (seenEdgeKeys.has(key)) continue;
      seenEdgeKeys.add(key);

      const x1 = feNode.x + feNode.w;
      const y1 = feNode.cy;
      const x2 = epNode.x;
      const y2 = epNode.cy;
      const mx = (x1 + x2) / 2;
      const pathD = `M ${x1.toFixed(1)} ${y1.toFixed(1)} C ${mx.toFixed(1)} ${y1.toFixed(1)}, ${mx.toFixed(1)} ${y2.toFixed(1)}, ${x2.toFixed(1)} ${y2.toFixed(1)}`;

      let stroke = 'var(--info)';
      let dashed = false;
      if (caller.status === 'broken_call') {
        stroke = 'var(--danger)';
        dashed = true;
      } else if (caller.status === 'method_mismatch' || Boolean(caller.note)) {
        stroke = 'var(--warning)';
        dashed = true;
      } else {
        stroke = 'var(--success)';
      }

      edges.push({
        key,
        tier: 'fe-ep',
        fromId: feId,
        toId: ep.id,
        endpointId: ep.id,
        pathD,
        stroke,
        dashed,
        label: `${caller.file} —[${caller.method || ep.method}]→ ${ep.path}`,
      });
    }

    const beId = endpointToBackend.get(ep.id);
    if (beId) {
      const beNode = bePos.get(beId);
      if (beNode) {
        const key = `be:${ep.id}->${beId}`;
        if (!seenEdgeKeys.has(key)) {
          seenEdgeKeys.add(key);
          const x1 = epNode.x + epNode.w;
          const y1 = epNode.cy;
          const x2 = beNode.x;
          const y2 = beNode.cy;
          const mx = (x1 + x2) / 2;
          const pathD = `M ${x1.toFixed(1)} ${y1.toFixed(1)} C ${mx.toFixed(1)} ${y1.toFixed(1)}, ${mx.toFixed(1)} ${y2.toFixed(1)}, ${x2.toFixed(1)} ${y2.toFixed(1)}`;

          let stroke = 'var(--border-control)';
          let dashed = false;
          if (ep.status === 'matched') {
            stroke = 'var(--success)';
          } else if (ep.status === 'method_mismatch') {
            stroke = 'var(--warning)';
            dashed = true;
          } else if (ep.status === 'unused_route') {
            stroke = 'var(--text-subtle)';
            dashed = true;
          }

          edges.push({
            key,
            tier: 'ep-be',
            fromId: ep.id,
            toId: beId,
            endpointId: ep.id,
            pathD,
            stroke,
            dashed,
            label: `${ep.method} ${ep.path} —[HANDLED_BY]→ ${beNode.handler || beNode.file}`,
          });
        }
      }
    }
  }

  return {
    width: SVG_WIDTH,
    height,
    frontends,
    endpoints,
    backends,
    edges,
    endpointToFrontends,
    endpointToBackend,
    frontendToEndpoints,
    backendToEndpoints,
  };
}

/**
 * Lightweight visual highlight lookup separating hover/focus/selection from layout math.
 */
export function computeFlowHighlight(
  diagram: FlowDiagramModel,
  hover: FlowHoverTarget | null,
  selectedId: string,
): FlowHighlightState {
  const frontends = new Set<string>();
  const endpoints = new Set<string>();
  const backends = new Set<string>();
  const edgeKeys = new Set<string>();

  let focusKind: FlowHighlightState['focusKind'] = 'none';
  let focusId = '';

  if (hover) {
    focusKind = hover.kind;
    focusId = hover.id;
  } else if (selectedId && diagram.endpoints.some((e) => e.id === selectedId)) {
    focusKind = 'endpoint';
    focusId = selectedId;
  }

  if (focusKind === 'none') {
    return { active: false, focusKind, focusId, frontends, endpoints, backends, edgeKeys };
  }

  if (focusKind === 'endpoint') {
    endpoints.add(focusId);
    const fes = diagram.endpointToFrontends.get(focusId);
    if (fes) fes.forEach((id) => frontends.add(id));
    const be = diagram.endpointToBackend.get(focusId);
    if (be) backends.add(be);
  } else if (focusKind === 'frontend') {
    frontends.add(focusId);
    const eps = diagram.frontendToEndpoints.get(focusId);
    if (eps) {
      for (const epId of eps) {
        endpoints.add(epId);
        const be = diagram.endpointToBackend.get(epId);
        if (be) backends.add(be);
      }
    }
  } else if (focusKind === 'backend') {
    backends.add(focusId);
    const eps = diagram.backendToEndpoints.get(focusId);
    if (eps) {
      for (const epId of eps) {
        endpoints.add(epId);
        const fes = diagram.endpointToFrontends.get(epId);
        if (fes) fes.forEach((id) => frontends.add(id));
      }
    }
  }

  for (const edge of diagram.edges) {
    if (focusKind === 'endpoint') {
      if (edge.endpointId === focusId) edgeKeys.add(edge.key);
    } else if (focusKind === 'frontend') {
      if (
        (edge.tier === 'fe-ep' && edge.fromId === focusId) ||
        (edge.tier === 'ep-be' && endpoints.has(edge.endpointId))
      ) {
        edgeKeys.add(edge.key);
      }
    } else if (focusKind === 'backend') {
      if (
        (edge.tier === 'ep-be' && edge.toId === focusId) ||
        (edge.tier === 'fe-ep' && endpoints.has(edge.endpointId))
      ) {
        edgeKeys.add(edge.key);
      }
    }
  }

  return { active: true, focusKind, focusId, frontends, endpoints, backends, edgeKeys };
}
