import { ZBadgeStatus } from 'zenit-ui';

export type ResetMode = 'soft' | 'mixed' | 'hard';

export interface RefBadge {
  label: string;
  status: ZBadgeStatus;
}

export interface ActionFeedback {
  title: string;
  ok: boolean;
  output?: string;
  error?: string;
}

export function shortSha(sha?: string): string {
  if (!sha) return '';
  return sha.length > 7 ? sha.slice(0, 7) : sha;
}

export function parseRefBadges(refs?: string[]): RefBadge[] {
  if (!refs || refs.length === 0) return [];
  return refs
    .map((raw) => raw.trim())
    .filter(Boolean)
    .map((label) => {
      if (label.startsWith('HEAD ->') || label === 'HEAD') {
        return { label, status: 'success' as ZBadgeStatus };
      }
      if (label.startsWith('tag:')) {
        return { label, status: 'warning' as ZBadgeStatus };
      }
      if (label.includes('/')) {
        return { label, status: 'neutral' as ZBadgeStatus };
      }
      return { label, status: 'info' as ZBadgeStatus };
    });
}

export function fileStatusBadge(status: string): ZBadgeStatus {
  switch (status.toUpperCase()) {
    case 'A':
      return 'success';
    case 'D':
    case 'U':
      return 'danger';
    case 'R':
    case 'C':
      return 'warning';
    case '?':
    case 'M':
    default:
      return 'info';
  }
}

export function resetModeDescription(mode: ResetMode): string {
  switch (mode) {
    case 'soft':
      return 'Soft-Reset setzt nur den Branch-Zeiger (HEAD) zurück. Alle Änderungen bleiben gestaged im Index erhalten.';
    case 'mixed':
      return 'Mixed-Reset setzt HEAD und den Index zurück. Änderungen bleiben ungestaged im Arbeitsverzeichnis erhalten.';
    case 'hard':
      return 'Achtung: Hard-Reset verwirft alle lokalen und gestagten Änderungen unwiderruflich und setzt das Arbeitsverzeichnis hart auf diesen Commit zurück.';
  }
}

export function trackStatusBadge(trackStatus: string): ZBadgeStatus {
  const lower = trackStatus.toLowerCase();
  if (lower.includes('gone')) return 'danger';
  if (lower.includes('behind')) return 'warning';
  if (lower.includes('ahead')) return 'info';
  return 'neutral';
}

export function submoduleStatusBadge(status: string): ZBadgeStatus {
  switch (status) {
    case 'clean':
      return 'success';
    case 'uninitialized':
      return 'warning';
    case 'conflict':
      return 'danger';
    case 'modified':
    default:
      return 'info';
  }
}

export function submoduleStatusLabel(status: string): string {
  switch (status) {
    case 'clean':
      return 'Sauber';
    case 'uninitialized':
      return 'Nicht initialisiert';
    case 'modified':
      return 'Geändert';
    case 'conflict':
      return 'Konflikt';
    default:
      return status || 'Unbekannt';
  }
}

export function stripRemotePrefix(name: string): string {
  const slashIdx = name.indexOf('/');
  return slashIdx > 0 ? name.slice(slashIdx + 1) : name;
}

export function extractRemoteName(name: string): string | undefined {
  const slashIdx = name.indexOf('/');
  return slashIdx > 0 ? name.slice(0, slashIdx) : undefined;
}
