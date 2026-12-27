import type { ZBadgeStatus, ZSegmentOption } from 'zenit-ui';
import type {
  CodeGraphSummary,
  GraphContextPackResult,
  GraphNode,
} from '../../core/models';

export type AnalyticsSubView = 'architecture' | 'impact' | 'context';

export interface GraphHighlightPayload {
  seeds: string[];
  affected: string[];
}

export const SUB_VIEW_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'architecture', label: 'Architektur & Hotspots' },
  { value: 'impact', label: 'Blast-Radius & Impact' },
  { value: 'context', label: 'Smart Context Packer' },
];

export const MAX_HOPS_OPTIONS: readonly number[] = [1, 2, 3, 4, 5];
export const TOKEN_BUDGET_OPTIONS: readonly number[] = [1500, 4000, 8000, 16000];

export function budgetUtilization(res: GraphContextPackResult): number {
  if (!res.tokenBudget || res.tokenBudget <= 0) return 0;
  return Math.min(100, (res.estimatedTokens / res.tokenBudget) * 100);
}

export function findingCategoryLabel(cat: string): string {
  switch (cat) {
    case 'cycle':
      return 'Zyklus';
    case 'hotspot':
      return 'Hotspot';
    case 'coupling':
      return 'Kopplung';
    case 'orphan':
      return 'Verwaist';
    case 'god_node':
      return 'God-Node';
    default:
      return cat;
  }
}

export function instabilityBadgeStatus(instability: number): ZBadgeStatus {
  if (instability >= 0.8) return 'warning';
  if (instability <= 0.25) return 'success';
  return 'info';
}

export function impactKindBadgeStatus(kind: string): ZBadgeStatus {
  switch (kind) {
    case 'direct':
      return 'danger';
    case 'route':
      return 'info';
    case 'test':
      return 'success';
    case 'co_change':
      return 'warning';
    default:
      return 'neutral';
  }
}

export function impactKindLabel(kind: string): string {
  switch (kind) {
    case 'direct':
      return 'Direkt';
    case 'transitive':
      return 'Transitiv';
    case 'test':
      return 'Test';
    case 'route':
      return 'Route';
    case 'co_change':
      return 'Co-Change';
    default:
      return kind;
  }
}

export function extractQuickTargetSuggestions(graph: CodeGraphSummary | null): GraphNode[] {
  if (!graph) return [];
  const source = (graph.godNodes && graph.godNodes.length > 0 ? graph.godNodes : graph.nodes) ?? [];
  return source.slice(0, 6);
}

export function extractQuickSymbolSuggestions(graph: CodeGraphSummary | null): string[] {
  if (!graph) return [];
  const out: string[] = [];
  const seen = new Set<string>();
  const candidates = [...(graph.godNodes ?? []), ...(graph.nodes ?? []).slice(0, 20)];
  for (const node of candidates) {
    for (const sym of node.symbols ?? []) {
      const clean = sym.trim();
      if (!clean || seen.has(clean)) continue;
      seen.add(clean);
      out.push(clean);
      if (out.length >= 8) return out;
    }
    for (const def of node.symbolDefs ?? []) {
      const clean = def.name.trim();
      if (!clean || seen.has(clean)) continue;
      seen.add(clean);
      out.push(clean);
      if (out.length >= 8) return out;
    }
  }
  return out;
}
