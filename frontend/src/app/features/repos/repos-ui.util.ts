import type { ZBadgeStatus } from 'zenit-ui';
import type { DiffFinding, DiffReviewReport, ProjectScript } from '../../core/models';

export type DiffReviewScope = 'working' | 'staged';

export interface ExtendedDiffReviewReport extends DiffReviewReport {
  scope?: string;
}

export function diffScopeLabel(scope?: string): string {
  return scope === 'staged' ? 'Nur Gestaged (--cached)' : 'Arbeitsverzeichnis';
}

export function normalizeDiffReviewReport(
  report: ExtendedDiffReviewReport,
  fallbackScope: DiffReviewScope,
): ExtendedDiffReviewReport {
  return {
    ...report,
    scope: report.scope || fallbackScope,
    findings: report.findings ?? [],
  };
}

export function extractGitActionOutput(err: unknown): string | undefined {
  if (!err || typeof err !== 'object') return undefined;
  const body = (err as { error?: unknown }).error;
  if (!body || typeof body !== 'object') return undefined;
  const output = (body as { output?: unknown }).output;
  return typeof output === 'string' && output.length > 0 ? output : undefined;
}

export function findingSeverityStatus(severity: DiffFinding['severity']): ZBadgeStatus {
  if (severity === 'critical') return 'danger';
  if (severity === 'warning') return 'warning';
  return 'info';
}

export function findingSeverityLabel(severity: DiffFinding['severity']): string {
  if (severity === 'critical') return 'Kritisch';
  if (severity === 'warning') return 'Warnung';
  return 'Hinweis';
}

export function findingCategoryStatus(category: DiffFinding['category']): ZBadgeStatus {
  if (category === 'secret' || category === 'protection') return 'danger';
  if (category === 'debug' || category === 'large_file') return 'warning';
  return 'info';
}

export function findingCategoryLabel(category: DiffFinding['category']): string {
  switch (category) {
    case 'secret':
      return 'Secret';
    case 'protection':
      return 'Pfad-Schutz';
    case 'debug':
      return 'Debug';
    case 'large_file':
      return 'Große Datei';
    case 'quality':
      return 'Qualität';
  }
}

export function scriptSourceBadgeStatus(source: ProjectScript['source']): ZBadgeStatus {
  switch (source) {
    case 'npm':
    case 'go':
    case 'docker':
      return 'info';
    case 'cargo':
    case 'hook':
      return 'warning';
    case 'python':
      return 'success';
    case 'make':
      return 'neutral';
  }
}

export function formatDuration(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) {
    return '0,00\u00a0s';
  }
  return `${seconds.toFixed(2).replace('.', ',')}\u00a0s`;
}
