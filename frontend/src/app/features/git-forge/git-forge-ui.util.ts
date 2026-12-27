import type { ZBadgeStatus } from 'zenit-ui';
import type {
  ForgeBranchesResponse,
  GitSyncStatus,
  ReleasePreflightCheck,
  ReleaseStepStatus,
  VersionBumpOptions,
} from '../../core/forge-sync.models';
import type {
  ForgePRReviewEvent,
  ForgeProvider,
  ForgePullRequest,
} from '../../core/forge.models';

export { shortSha } from '../git-client/git-client-ui.util';

// ---- Shared ----

export function providerLabel(provider?: ForgeProvider | null): string {
  if (provider === 'github') return 'GitHub';
  if (provider === 'gitlab') return 'GitLab';
  return 'Git Forge';
}

export function providerBadgeStatus(provider?: ForgeProvider | null): ZBadgeStatus {
  if (provider === 'github') return 'info';
  if (provider === 'gitlab') return 'warning';
  return 'neutral';
}

export function formatForgeDate(iso?: string): string {
  if (!iso || !iso.trim()) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return new Intl.DateTimeFormat('de-DE', {
    dateStyle: 'short',
    timeStyle: 'short',
  }).format(d);
}

export function hostFromUrl(url?: string): string {
  if (!url) return '';
  try {
    return new URL(url).host;
  } catch {
    return url;
  }
}

export function truncateText(text: string, maxLen: number): string {
  const trimmed = (text ?? '').trim();
  if (maxLen <= 0) return '';
  if (trimmed.length <= maxLen) return trimmed;
  return `${trimmed.slice(0, maxLen).trimEnd()}…`;
}

export function authUsedLabel(authUsed?: string): string {
  switch (authUsed) {
    case 'pat-https':
      return 'PAT über HTTPS';
    case 'pat-https-override':
      return 'PAT-HTTPS (Override)';
    case 'ssh':
      return 'SSH';
    case 'anonymous':
      return 'Anonym';
    default:
      return authUsed || 'Unbekannt';
  }
}

// ---- PR / Issue / Instance ----

export type ForgeStateFilter = 'open' | 'closed' | 'all';
export type MergeMethod = 'merge' | 'squash' | 'rebase';

export function prPrefix(pr: Pick<ForgePullRequest, 'provider'>): string {
  return pr.provider === 'gitlab' ? '!' : '#';
}

export function prStateBadgeStatus(state: string): ZBadgeStatus {
  const s = (state || '').toLowerCase().trim();
  if (s === 'open') return 'success';
  if (s === 'merged') return 'info';
  return 'neutral';
}

export function mergeableBadgeStatus(mergeable?: string): ZBadgeStatus {
  const v = (mergeable || '').toLowerCase().trim();
  if (v === 'mergeable' || v === 'clean' || v === 'true' || v === 'can_be_merged') {
    return 'success';
  }
  if (
    v === 'conflicting' ||
    v === 'conflict' ||
    v === 'dirty' ||
    v === 'false' ||
    v === 'cannot_be_merged' ||
    v === 'blocked'
  ) {
    return 'danger';
  }
  if (v === 'checking' || v === 'unchecked' || v === 'unknown' || v === 'unstable') {
    return 'warning';
  }
  return 'neutral';
}

export function mergeableLabel(mergeable?: string): string {
  const v = (mergeable || '').toLowerCase().trim();
  if (v === 'mergeable' || v === 'clean' || v === 'true' || v === 'can_be_merged') {
    return 'Mergebar';
  }
  if (
    v === 'conflicting' ||
    v === 'conflict' ||
    v === 'dirty' ||
    v === 'false' ||
    v === 'cannot_be_merged'
  ) {
    return 'Konflikte';
  }
  if (v === 'checking' || v === 'unchecked') {
    return 'Prüfung…';
  }
  return mergeable || 'Unbekannt';
}

export function prFileStatusBadge(status: string): ZBadgeStatus {
  const s = (status || '').toLowerCase().trim();
  if (s === 'added' || s === 'a') return 'success';
  if (s === 'removed' || s === 'deleted' || s === 'd') return 'danger';
  if (s === 'renamed' || s === 'r') return 'warning';
  return 'info';
}

export function prReviewEventLabel(event: ForgePRReviewEvent): string {
  if (event === 'APPROVE') return 'Approve';
  if (event === 'REQUEST_CHANGES') return 'Request Changes';
  return 'Comment';
}

export function filterLabel(filter: ForgeStateFilter): string {
  if (filter === 'open') return 'Offen';
  if (filter === 'closed') return 'Geschlossen';
  return 'Alle';
}

export function authSourceLabel(source: string): string {
  if (source === 'pat') return 'Personal Access Token';
  if (source === 'gh-cli') return 'gh CLI';
  if (source === 'env') return 'Umgebungsvariable';
  if (source === 'anonymous') return 'Anonym';
  return source;
}

export function parseLabelsCsv(raw: string): string[] {
  return (raw || '')
    .split(',')
    .map((item) => item.trim())
    .filter((item) => item.length > 0);
}

// ---- Release Studio ----

export type BumpChoiceKey = 'recommended' | 'patch' | 'minor' | 'major' | 'prerelease' | 'custom';

export interface BumpOptionButton {
  key: Exclude<BumpChoiceKey, 'custom'>;
  label: string;
  version: string;
  bumpParam: string;
}

export interface ReleasePipelineStepFlags {
  writeChangelogFile: boolean;
  commitChangelog: boolean;
  pushBranch: boolean;
  createTag: boolean;
  pushTag: boolean;
  publishForgeRelease: boolean;
}

export function buildBumpButtons(opts?: VersionBumpOptions | null): BumpOptionButton[] {
  if (!opts) return [];
  const raw: BumpOptionButton[] = [
    { key: 'recommended', label: 'Empfohlen', version: opts.recommended, bumpParam: '' },
    { key: 'patch', label: 'Patch', version: opts.patch, bumpParam: 'patch' },
    { key: 'minor', label: 'Minor', version: opts.minor, bumpParam: 'minor' },
    { key: 'major', label: 'Major', version: opts.major, bumpParam: 'major' },
    { key: 'prerelease', label: 'Pre-Release', version: opts.prerelease, bumpParam: 'prerelease' },
  ];
  const seen = new Set<string>();
  return raw.filter((item) => {
    const v = (item.version || '').trim();
    if (!v || seen.has(v)) {
      return false;
    }
    seen.add(v);
    return true;
  });
}

export function countEnabledPipelineSteps(flags: ReleasePipelineStepFlags): number {
  let count = 0;
  if (flags.writeChangelogFile) count++;
  if (flags.writeChangelogFile && flags.commitChangelog) count++;
  if (flags.pushBranch) count++;
  if (flags.createTag) count++;
  if (flags.pushTag) count++;
  if (flags.publishForgeRelease) count++;
  return count;
}

export function bumpTypeBadgeStatus(bumpType: string): ZBadgeStatus {
  switch ((bumpType || '').toLowerCase()) {
    case 'major':
      return 'danger';
    case 'minor':
      return 'info';
    case 'patch':
      return 'success';
    default:
      return 'neutral';
  }
}

export function preflightCheckStatus(check: Pick<ReleasePreflightCheck, 'status'>): ZBadgeStatus {
  const s = (check.status || '').toLowerCase();
  if (s === 'pass' || s === 'ok' || s === 'success') return 'success';
  if (s === 'warn' || s === 'warning') return 'warning';
  if (s === 'fail' || s === 'failed' || s === 'error') return 'danger';
  return 'neutral';
}

export function preflightVerdictStatus(verdict: string): ZBadgeStatus {
  const v = (verdict || '').toUpperCase();
  if (v === 'READY' || v === 'PASS' || v === 'OK') return 'success';
  if (v === 'WARN' || v === 'WARNING') return 'warning';
  if (v === 'BLOCKED' || v === 'FAIL' || v === 'FAILED') return 'danger';
  return 'neutral';
}

export function stepBadgeStatus(step: Pick<ReleaseStepStatus, 'status'>): ZBadgeStatus {
  switch (step.status) {
    case 'ok':
      return 'success';
    case 'failed':
      return 'danger';
    default:
      return 'neutral';
  }
}

export function stepStatusLabel(status: string): string {
  switch (status) {
    case 'ok':
      return 'Erfolgreich';
    case 'skipped':
      return 'Übersprungen';
    case 'failed':
      return 'Fehlgeschlagen';
    default:
      return status || 'Unbekannt';
  }
}

export function stepLabel(step: string): string {
  switch (step) {
    case 'changelog':
      return 'CHANGELOG.md aktualisieren';
    case 'commit':
      return 'CHANGELOG.md committen';
    case 'push_branch':
      return 'Branch zum Remote pushen';
    case 'create_tag':
      return 'Annotierten Git-Tag erstellen';
    case 'push_tag':
      return 'Git-Tag zum Remote pushen';
    case 'forge_release':
      return 'GitHub / GitLab Release';
    default:
      return step;
  }
}

export function buildReleaseTitle(
  workspaceName?: string,
  repoName?: string,
  version?: string,
  layerName?: string,
): string {
  const base = repoName?.trim() || layerName?.trim() || workspaceName?.trim() || '';
  const ver = (version || '').trim();
  if (base && ver) return `${base} ${ver}`;
  return ver || base;
}

export function looksLikePrerelease(tag: string): boolean {
  return /-(alpha|beta|rc|pre|next|dev)/i.test(tag);
}

// ---- Sync ----

export interface BranchRow {
  name: string;
  isCurrent: boolean;
  isLocal: boolean;
  isRemote: boolean;
  isDefault: boolean;
  protected: boolean;
  commitSha?: string;
}

export function buildBranchRows(
  branchesResponse: ForgeBranchesResponse | null | undefined,
  syncStatus: Pick<GitSyncStatus, 'localBranches'> | null | undefined,
  activeBranch: string,
): BranchRow[] {
  const localList = branchesResponse?.localBranches ?? syncStatus?.localBranches ?? [];
  const remoteList = branchesResponse?.remoteBranches ?? [];

  const rowMap = new Map<string, BranchRow>();

  for (const name of localList) {
    if (!name) continue;
    rowMap.set(name, {
      name,
      isCurrent: name === activeBranch,
      isLocal: true,
      isRemote: false,
      isDefault: false,
      protected: false,
    });
  }

  for (const rb of remoteList) {
    if (!rb.name) continue;
    const existing = rowMap.get(rb.name);
    if (existing) {
      existing.isRemote = true;
      existing.isDefault = Boolean(rb.default);
      existing.protected = Boolean(rb.protected);
      existing.commitSha = rb.commitSha || existing.commitSha;
    } else {
      rowMap.set(rb.name, {
        name: rb.name,
        isCurrent: rb.name === activeBranch,
        isLocal: false,
        isRemote: true,
        isDefault: Boolean(rb.default),
        protected: Boolean(rb.protected),
        commitSha: rb.commitSha,
      });
    }
  }

  return Array.from(rowMap.values()).sort((a, b) => {
    if (a.isCurrent !== b.isCurrent) return a.isCurrent ? -1 : 1;
    if (a.isDefault !== b.isDefault) return a.isDefault ? -1 : 1;
    if (a.isLocal !== b.isLocal) return a.isLocal ? -1 : 1;
    return a.name.localeCompare(b.name);
  });
}

export function authModeLabel(mode?: string): string {
  switch (mode) {
    case 'pat-https':
      return 'PAT über HTTPS aktiv';
    case 'pat-https-fallback':
      return 'PAT-HTTPS Fallback bereit';
    case 'ssh':
      return 'SSH';
    case 'anonymous':
    default:
      return 'Anonym';
  }
}

export function authModeBadgeStatus(mode?: string): ZBadgeStatus {
  switch (mode) {
    case 'pat-https':
      return 'success';
    case 'pat-https-fallback':
      return 'info';
    case 'ssh':
      return 'neutral';
    case 'anonymous':
    default:
      return 'warning';
  }
}

export function authUsedBadgeStatus(authUsed?: string): ZBadgeStatus {
  switch (authUsed) {
    case 'pat-https':
    case 'pat-https-override':
      return 'success';
    case 'ssh':
      return 'info';
    case 'anonymous':
      return 'warning';
    default:
      return 'neutral';
  }
}

export function operationLabel(op: string): string {
  switch (op) {
    case 'fetch':
      return 'Fetch';
    case 'pull':
      return 'Pull';
    case 'push':
      return 'Push';
    case 'switch_branch':
      return 'Branch-Wechsel';
    default:
      return op || 'Git-Aktion';
  }
}

export function branchOriginLabel(row: Pick<BranchRow, 'isLocal' | 'isRemote'>): string {
  if (row.isLocal && row.isRemote) return 'Lokal & Remote';
  if (row.isLocal) return 'Lokal';
  return 'Remote';
}

// ---- CI ----

export function isRunningStatus(status: string): boolean {
  const s = (status || '').toLowerCase();
  return s === 'running' || s === 'in_progress' || s === 'active';
}

export function isCancelableStatus(status: string): boolean {
  const s = (status || '').toLowerCase();
  return (
    s === 'running' ||
    s === 'in_progress' ||
    s === 'active' ||
    s === 'pending' ||
    s === 'queued' ||
    s === 'waiting' ||
    s === 'created' ||
    s === 'preparing'
  );
}

export function pipelineBadgeStatus(status: string, conclusion?: string): ZBadgeStatus {
  const s = (status || '').toLowerCase();
  const c = (conclusion || '').toLowerCase();

  if (isRunningStatus(s)) {
    return 'info';
  }
  if (s === 'success' || s === 'passed' || (s === 'completed' && c === 'success')) {
    return 'success';
  }
  if (
    s === 'failed' ||
    s === 'failure' ||
    s === 'error' ||
    c === 'failure' ||
    c === 'timed_out' ||
    c === 'failed'
  ) {
    return 'danger';
  }
  if (
    s === 'pending' ||
    s === 'queued' ||
    s === 'waiting' ||
    s === 'manual' ||
    s === 'canceled' ||
    s === 'cancelled' ||
    c === 'cancelled' ||
    c === 'canceled' ||
    c === 'action_required'
  ) {
    return 'warning';
  }
  return 'neutral';
}

export function formatPipelineStatus(status: string, conclusion?: string): string {
  const s = (status || '').trim();
  const c = (conclusion || '').trim();
  if (!s) return 'unbekannt';
  if (c && c.toLowerCase() !== s.toLowerCase()) {
    return `${s} (${c})`;
  }
  return s;
}
