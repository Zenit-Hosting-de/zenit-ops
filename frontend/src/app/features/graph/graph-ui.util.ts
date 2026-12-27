import type { ZAlertStatus, ZBadgeStatus } from 'zenit-ui';

export { copyToClipboard } from '../../core/utils/clipboard.util';
export { extractError } from '../../core/utils/error.util';

/** Preset token budgets for graph agent brief generation. */
export const BRIEF_TOKEN_OPTIONS = [500, 800, 1400, 2400] as const;

const INT_FMT = new Intl.NumberFormat('de-DE', {
  maximumFractionDigits: 0,
});

const DEC1_FIXED_FMT = new Intl.NumberFormat('de-DE', {
  minimumFractionDigits: 1,
  maximumFractionDigits: 1,
});

const DEC1_OPT_FMT = new Intl.NumberFormat('de-DE', {
  minimumFractionDigits: 0,
  maximumFractionDigits: 1,
});

const DEC2_FMT = new Intl.NumberFormat('de-DE', {
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
});

const DEC3_FMT = new Intl.NumberFormat('de-DE', {
  minimumFractionDigits: 3,
  maximumFractionDigits: 3,
});

const TIMESTAMP_FMT = new Intl.DateTimeFormat('de-DE', {
  day: '2-digit',
  month: '2-digit',
  year: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
});

export function formatInt(value: number | undefined | null): string {
  if (value === undefined || value === null || !Number.isFinite(value)) return '0';
  const rounded = Math.round(value);
  return INT_FMT.format(rounded === 0 ? 0 : rounded);
}

export function clampPercent(value: number | undefined | null): number {
  if (value === undefined || value === null || !Number.isFinite(value)) return 0;
  return Math.max(0, Math.min(100, value));
}

export function formatTimestamp(iso?: string | null): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return TIMESTAMP_FMT.format(d);
}

export function formatDecimal1(value: number | undefined | null): string {
  if (value === undefined || value === null || !Number.isFinite(value)) return '0,0';
  return DEC1_FIXED_FMT.format(value === 0 ? 0 : value);
}

export function formatDecimal2(value: number | undefined | null): string {
  if (value === undefined || value === null || !Number.isFinite(value)) return '0,00';
  return DEC2_FMT.format(value === 0 ? 0 : value);
}

export function formatDecimal3(value: number | undefined | null): string {
  if (value === undefined || value === null || !Number.isFinite(value)) return '0,000';
  return DEC3_FMT.format(value === 0 ? 0 : value);
}

export function formatPercent(value: number | undefined | null): string {
  if (value === undefined || value === null || !Number.isFinite(value)) return '0';
  return DEC1_OPT_FMT.format(value === 0 ? 0 : value);
}

export function formatRatioPercent(value: number | undefined | null): string {
  if (value === undefined || value === null || !Number.isFinite(value)) return '0';
  const pct = value <= 1 ? value * 100 : value;
  return DEC1_OPT_FMT.format(pct === 0 ? 0 : pct);
}

export function shortPath(id?: string | null): string {
  if (!id) return '—';
  const parts = id.split('/');
  return parts.length > 2 ? `…/${parts.slice(-2).join('/')}` : id;
}

export function formatFileLine(file?: string | null, line?: number | null): string {
  if (!file) return '—';
  return line !== undefined && line !== null && Number.isFinite(line) && line > 0
    ? `${file}:${line}`
    : file;
}

export function parseCsvList(raw: string | undefined | null): string[] {
  if (!raw) return [];
  return raw
    .split(/[\n,;]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

/**
 * Triggers a browser file download for text content when DOM and Blob/URL APIs
 * are available. Returns `true` when the download click was dispatched.
 */
export function downloadTextFile(
  content: string,
  filename: string,
  mimeType = 'text/plain;charset=utf-8',
): boolean {
  if (
    !content ||
    typeof document === 'undefined' ||
    typeof document.createElement !== 'function' ||
    typeof Blob === 'undefined' ||
    typeof URL === 'undefined' ||
    typeof URL.createObjectURL !== 'function'
  ) {
    return false;
  }

  let url: string | undefined;
  let anchor: HTMLAnchorElement | undefined;
  try {
    const blob = new Blob([content], { type: mimeType });
    url = URL.createObjectURL(blob);
    anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = filename;
    if (document.body && typeof document.body.appendChild === 'function') {
      document.body.appendChild(anchor);
    }
    anchor.click();
    return true;
  } catch {
    return false;
  } finally {
    if (anchor?.parentNode && typeof anchor.parentNode.removeChild === 'function') {
      anchor.parentNode.removeChild(anchor);
    }
    if (url && typeof URL.revokeObjectURL === 'function') {
      URL.revokeObjectURL(url);
    }
  }
}

export function healthBadgeStatus(score: number): ZBadgeStatus {
  if (score >= 80) return 'success';
  if (score >= 60) return 'info';
  if (score >= 40) return 'warning';
  return 'danger';
}

export function riskBadgeStatus(risk?: string | null): ZBadgeStatus {
  const r = (risk ?? '').trim().toLowerCase();
  if (r === 'critical' || r === 'high') return 'danger';
  if (r === 'medium') return 'warning';
  if (r === 'low') return 'success';
  return 'neutral';
}

export function riskLabel(risk?: string | null): string {
  const raw = (risk ?? '').trim();
  switch (raw.toLowerCase()) {
    case 'critical':
      return 'Kritisch';
    case 'high':
      return 'Hoch';
    case 'medium':
      return 'Mittel';
    case 'low':
      return 'Niedrig';
    default:
      return raw || 'Unbekannt';
  }
}

export function riskAlertStatus(risk?: string | null): ZAlertStatus {
  const r = (risk ?? '').trim().toLowerCase();
  if (r === 'critical' || r === 'high') return 'danger';
  if (r === 'medium') return 'warning';
  if (r === 'low') return 'success';
  return 'info';
}

export function gradeBadgeStatus(grade?: string | null): ZBadgeStatus {
  const g = (grade ?? '').trim().toUpperCase();
  if (g === 'A' || g === 'A+' || g === 'B') return 'success';
  if (g === 'C') return 'info';
  if (g === 'D') return 'warning';
  if (g === 'E' || g === 'F') return 'danger';
  return 'neutral';
}

export function severityBadgeStatus(sev?: string | null): ZBadgeStatus {
  const s = (sev ?? '').trim().toLowerCase();
  if (s === 'critical') return 'danger';
  if (s === 'warning') return 'warning';
  return 'info';
}

export function severityLabel(sev?: string | null): string {
  const raw = (sev ?? '').trim();
  switch (raw.toLowerCase()) {
    case 'critical':
      return 'Kritisch';
    case 'warning':
      return 'Warnung';
    case 'info':
      return 'Info';
    default:
      return raw || 'Info';
  }
}

export function modularityQualityLabel(q: number): string {
  if (q >= 0.45) return 'Stark modularisiert';
  if (q >= 0.25) return 'Solide Cluster-Struktur';
  if (q > 0) return 'Leichte Vermischung';
  return 'Hohe Kopplung';
}
