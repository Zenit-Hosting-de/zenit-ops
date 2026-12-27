import type { ZBadgeStatus, ZSegmentOption } from 'zenit-ui';
import { formatDecimal2, formatFileLine, formatInt } from './graph-ui.util';

export type LabSubView = 'similarity' | 'gitdiff' | 'refactor' | 'bench';

export interface ThresholdOption {
  readonly value: number;
  readonly label: string;
}

export interface CopyTextRequest {
  readonly text: string;
  readonly label: string;
}

export const LAB_VIEW_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'similarity', label: 'Ähnlichkeit & Clone-Radar' },
  { value: 'gitdiff', label: 'Git-Ref Architektur-Diff' },
  { value: 'refactor', label: 'Symbol-Refactor-Vorschau' },
  { value: 'bench', label: 'Agent-Brief, Memory & Bench' },
];

export const DUPLICATE_THRESHOLD_OPTIONS: readonly ThresholdOption[] = [
  { value: 0.45, label: '45 % — Breite Erkennung' },
  { value: 0.55, label: '55 % — Ausgewogen' },
  { value: 0.65, label: '65 % — Präzise Clones' },
  { value: 0.75, label: '75 % — Strikte Duplikate' },
];

export const SIMILAR_LIMIT_OPTIONS: readonly number[] = [5, 10, 20, 30];

export const GIT_REF_PRESETS: readonly string[] = ['HEAD~1', 'HEAD~5', 'HEAD', 'main'];

export function similarityBadgeStatus(pct: number): ZBadgeStatus {
  if (pct >= 75) return 'danger';
  if (pct >= 55) return 'warning';
  if (pct >= 35) return 'info';
  return 'success';
}

export function diffFileStatus(status: string): ZBadgeStatus {
  switch ((status ?? '').toLowerCase()) {
    case 'added':
      return 'success';
    case 'modified':
      return 'info';
    case 'deleted':
      return 'danger';
    default:
      return 'neutral';
  }
}

export function diffFileStatusLabel(status: string): string {
  switch ((status ?? '').toLowerCase()) {
    case 'added':
      return 'Hinzugefügt';
    case 'modified':
      return 'Geändert';
    case 'deleted':
      return 'Gelöscht';
    default:
      return status || 'Geändert';
  }
}

export function complexityDeltaStatus(delta: number): ZBadgeStatus {
  if (delta >= 10) return 'danger';
  if (delta > 0) return 'warning';
  if (delta < 0) return 'success';
  return 'neutral';
}

export function memoryActionStatus(action: string): ZBadgeStatus {
  switch ((action ?? '').toLowerCase()) {
    case 'created':
      return 'success';
    case 'updated':
      return 'info';
    case 'unchanged':
      return 'neutral';
    default:
      return 'neutral';
  }
}

export function memoryActionLabel(action: string): string {
  switch ((action ?? '').toLowerCase()) {
    case 'created':
      return 'Erstellt';
    case 'updated':
      return 'Aktualisiert';
    case 'unchanged':
      return 'Unverändert';
    default:
      return action || 'Synchronisiert';
  }
}

export function benchmarkGradeStatus(grade?: string): ZBadgeStatus {
  const g = (grade ?? '').trim().toUpperCase();
  if (g === 'S' || g === 'A' || g === 'A+') return 'success';
  if (g === 'B') return 'info';
  if (g === 'C') return 'warning';
  if (g === 'D' || g === 'E' || g === 'F') return 'danger';
  return 'neutral';
}

export function latencyUsStatus(us: number): ZBadgeStatus {
  if (!Number.isFinite(us)) return 'neutral';
  if (us < 1000) return 'success';
  if (us < 5000) return 'info';
  if (us < 25000) return 'warning';
  return 'danger';
}

export function latencyUsLabel(us: number): string {
  if (!Number.isFinite(us)) return '—';
  if (us < 1000) return 'Sub-ms';
  if (us < 5000) return 'Schnell';
  if (us < 25000) return 'Moderat';
  return 'Hoch';
}

export function normalizeCacheHitRate(value: number | undefined | null): number {
  if (value === undefined || value === null || !Number.isFinite(value)) return 0;
  if (value > 0 && value <= 1) return value * 100;
  return Math.max(0, Math.min(100, value));
}

export function formatUsAsMs(us: number | undefined | null): string {
  if (us === undefined || us === null || !Number.isFinite(us)) return '0,00 ms';
  return `${formatDecimal2(us / 1000)} ms`;
}

export function formatFileLineCol(
  file?: string | null,
  line?: number | null,
  col?: number | null,
): string {
  if (!file) return '—';
  if (
    line !== undefined &&
    line !== null &&
    Number.isFinite(line) &&
    line > 0 &&
    col !== undefined &&
    col !== null &&
    Number.isFinite(col) &&
    col > 0
  ) {
    return `${file}:${line}:${col}`;
  }
  return formatFileLine(file, line);
}

export function formatSignedInt(value: number | undefined | null): string {
  if (value === undefined || value === null || !Number.isFinite(value)) return '0';
  const rounded = Math.round(value);
  return rounded > 0 ? `+${formatInt(rounded)}` : formatInt(rounded);
}
