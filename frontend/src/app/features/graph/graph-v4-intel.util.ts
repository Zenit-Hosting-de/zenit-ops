import type { ZBadgeStatus, ZSegmentOption } from 'zenit-ui';
import type { ExtendedContractDriftReport } from '../../core/graph-intel-api.service';
import type { CallChainPath, GraphEdge } from '../../core/models';

export type IntelSubView = 'gql' | 'contracts' | 'planner' | 'intel';

export const DEFAULT_GQL_QUERY = 'kind:file !has:TESTS degree:>4 sort:pagerank limit:20';

export const INTEL_VIEW_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'gql', label: 'GQL-Abfrage' },
  { value: 'contracts', label: 'API-Contract-Drift' },
  { value: 'planner', label: 'KI-Aufgaben-Planer' },
  { value: 'intel', label: 'Background-Intel & Call-Chains' },
];

export const PLAN_MAX_STEPS_OPTIONS: readonly number[] = [8, 12, 16, 25];
export const CALL_CHAIN_MAX_PATHS_OPTIONS: readonly number[] = [1, 2, 3, 4, 5];

export interface GraphHighlightPayload {
  seeds: string[];
  affected: string[];
}

export interface CopyRequestPayload {
  text: string;
  label: string;
}

export interface DownloadRequestPayload {
  content: string;
  filename: string;
  mimeType: string;
}

export function methodMismatchCount(rep: ExtendedContractDriftReport | null | undefined): number {
  if (!rep) return 0;
  if (typeof rep.methodMismatchCount === 'number') {
    return rep.methodMismatchCount;
  }
  return (rep.methodMismatches ?? []).length;
}

export function edgeForStep(path: CallChainPath, stepIndex: number): GraphEdge | null {
  const nodes = path.nodes ?? [];
  const edges = path.edges ?? [];
  const a = nodes[stepIndex]?.id;
  const b = nodes[stepIndex + 1]?.id;
  if (!a || !b) return null;
  const direct = edges.find((e) => (e.from === a && e.to === b) || (e.from === b && e.to === a));
  return direct ?? edges[stepIndex] ?? null;
}

export function presetCategoryStatus(category: string): ZBadgeStatus {
  switch (category) {
    case 'security':
      return 'danger';
    case 'quality':
      return 'warning';
    case 'architecture':
      return 'info';
    default:
      return 'neutral';
  }
}

export function presetCategoryLabel(category: string): string {
  switch (category) {
    case 'quality':
      return 'Qualität';
    case 'architecture':
      return 'Architektur';
    case 'security':
      return 'Sicherheit';
    case 'navigation':
      return 'Navigation';
    default:
      return category || 'Preset';
  }
}

export function nodeKindStatus(kind: string): ZBadgeStatus {
  switch (kind) {
    case 'route':
      return 'info';
    case 'schema':
      return 'warning';
    case 'package':
      return 'success';
    default:
      return 'neutral';
  }
}

export function httpMethodStatus(method?: string): ZBadgeStatus {
  const m = (method ?? '').toUpperCase();
  if (m === 'DELETE') return 'danger';
  if (m === 'POST' || m === 'PUT' || m === 'PATCH') return 'warning';
  if (m === 'GET') return 'success';
  return 'info';
}

export function phaseBadgeStatus(phase: string): ZBadgeStatus {
  switch (phase) {
    case 'types_contracts':
      return 'info';
    case 'backend_domain':
      return 'info';
    case 'backend_api':
      return 'warning';
    case 'frontend_ui':
      return 'success';
    case 'verification':
      return 'neutral';
    default:
      return 'neutral';
  }
}

export function phaseLabel(phase: string): string {
  switch (phase) {
    case 'types_contracts':
      return 'Typen & Contracts';
    case 'backend_domain':
      return 'Backend-Domain';
    case 'backend_api':
      return 'Backend-API';
    case 'frontend_ui':
      return 'Frontend-UI';
    case 'verification':
      return 'Verifikation';
    default:
      return phase || 'Schritt';
  }
}

export function alertCategoryLabel(category: string): string {
  switch (category) {
    case 'cycle':
      return 'Zyklus';
    case 'contract_drift':
      return 'Contract-Drift';
    case 'untested_hotspot':
      return 'Ungetesteter Hotspot';
    case 'guardrail':
      return 'Guardrail';
    case 'health_drop':
      return 'Health-Abfall';
    default:
      return category || 'Hinweis';
  }
}
