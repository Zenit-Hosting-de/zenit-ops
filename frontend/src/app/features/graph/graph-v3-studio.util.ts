import type { ZAlertStatus, ZBadgeStatus, ZSegmentOption } from 'zenit-ui';
import { formatInt } from './graph-ui.util';

export type StudioSubView = 'guard' | 'communities' | 'history' | 'export';
export type RuleKindOption =
  | 'forbid_edge'
  | 'max_cycles'
  | 'max_fan_out'
  | 'max_complexity'
  | 'require_tests';
export type RuleSeverityOption = 'critical' | 'warning' | 'info';
export type SubgraphDirection = 'both' | 'callers' | 'callees';
export type ExportFormat = 'mermaid' | 'dot' | 'markdown';
export type ExportClusterBy = 'subsystem' | 'community' | 'none';

export interface GraphHighlightPayload {
  seeds: string[];
  affected: string[];
}

export const STUDIO_VIEW_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'guard', label: 'Architektur-Guardrails' },
  { value: 'communities', label: 'Communities & Fehlplatzierung' },
  { value: 'history', label: 'Verlauf & Drift' },
  { value: 'export', label: 'Subgraph & Export' },
];

export const SUBGRAPH_HOPS_OPTIONS: readonly number[] = [1, 2, 3, 4];
export const EXPORT_MAX_NODES_OPTIONS: readonly number[] = [30, 50, 80];

export function isStudioSubView(value: string): value is StudioSubView {
  return value === 'guard' || value === 'communities' || value === 'history' || value === 'export';
}

export function isRuleKindOption(value: string): value is RuleKindOption {
  return (
    value === 'forbid_edge' ||
    value === 'max_cycles' ||
    value === 'max_fan_out' ||
    value === 'max_complexity' ||
    value === 'require_tests'
  );
}

export function isRuleSeverityOption(value: string): value is RuleSeverityOption {
  return value === 'critical' || value === 'warning' || value === 'info';
}

export function isSubgraphDirection(value: string): value is SubgraphDirection {
  return value === 'both' || value === 'callers' || value === 'callees';
}

export function isExportFormat(value: string): value is ExportFormat {
  return value === 'mermaid' || value === 'dot' || value === 'markdown';
}

export function isExportClusterBy(value: string): value is ExportClusterBy {
  return value === 'subsystem' || value === 'community' || value === 'none';
}

export function defaultThresholdForRuleKind(kind: RuleKindOption): number | undefined {
  switch (kind) {
    case 'max_cycles':
      return 0;
    case 'max_fan_out':
      return 15;
    case 'max_complexity':
      return 25;
    case 'require_tests':
      return 1;
    case 'forbid_edge':
      return undefined;
  }
}

export function buildArchRuleId(name: string): string {
  const slug = name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 32);
  return `${slug || 'rule'}-${Date.now().toString(36).slice(-4)}`;
}

export function ruleKindLabel(kind: string): string {
  switch (kind) {
    case 'forbid_edge':
      return 'Kante verbieten';
    case 'max_cycles':
      return 'Max. Zyklen';
    case 'max_fan_out':
      return 'Max. Fan-Out';
    case 'max_complexity':
      return 'Max. Komplexität';
    case 'require_tests':
      return 'Tests erforderlich';
    default:
      return kind;
  }
}

export function modularityBadgeStatus(q: number): ZBadgeStatus {
  if (q >= 0.4) return 'success';
  if (q >= 0.2) return 'info';
  if (q > 0) return 'warning';
  return 'danger';
}

export function trendAlertStatus(trend: string): ZAlertStatus {
  if (trend === 'improving') return 'success';
  if (trend === 'degrading') return 'danger';
  return 'info';
}

export function trendLabel(trend: string): string {
  switch (trend) {
    case 'improving':
      return 'Verbessernd';
    case 'degrading':
      return 'Verschlechternd';
    default:
      return 'Stabil';
  }
}

export function trendIcon(trend: string): string {
  switch (trend) {
    case 'improving':
      return 'trending_up';
    case 'degrading':
      return 'trending_down';
    default:
      return 'trending_flat';
  }
}

export function deltaStatus(delta: number, higherIsBetter: boolean): ZBadgeStatus {
  if (delta === 0) return 'neutral';
  const good = higherIsBetter ? delta > 0 : delta < 0;
  return good ? 'success' : 'danger';
}

export function formatSigned(delta: number): string {
  if (!Number.isFinite(delta) || delta === 0) return '0';
  const rounded = Math.round(delta);
  if (rounded === 0) return '0';
  return rounded > 0 ? `+${formatInt(rounded)}` : formatInt(rounded);
}

export function shortSha(sha?: string | null): string {
  if (!sha) return '—';
  return sha.length > 7 ? sha.slice(0, 7) : sha;
}

export function ratioAsPercent(value: number | undefined | null): number {
  if (value === undefined || value === null || !Number.isFinite(value)) return 0;
  return value <= 1 ? value * 100 : value;
}

export function exportExtension(format: string): string {
  switch (format) {
    case 'dot':
      return '.dot';
    case 'markdown':
      return '.md';
    default:
      return '.mmd';
  }
}

export function exportMimeType(format: string): string {
  return format === 'markdown' ? 'text/markdown;charset=utf-8' : 'text/plain;charset=utf-8';
}
