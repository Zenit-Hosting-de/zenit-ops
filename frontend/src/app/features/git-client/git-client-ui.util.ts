import type { ZBadgeStatus } from 'zenit-ui';
import type { GitSyncResult, GitSyncStatus } from '../../core/forge-sync.models';
import type { DetectedForgeRepo, ForgeProvider } from '../../core/forge.models';
import type {
  CommitFileStat,
  CommitLogEntry,
  ConflictDetail,
  DeleteBranchResponse,
  GitFileChange,
  LocalBranchInfo,
  WorkingTreeStatus,
} from '../../core/git-client.models';
import type { DiffFinding, Workspace } from '../../core/models';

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

export type DiffLineKind = 'add' | 'del' | 'hunk' | 'meta' | 'ctx';
export type DiffHunkActionMode = 'none' | 'unstaged' | 'staged';

export interface DiffLine {
  index: number;
  text: string;
  kind: DiffLineKind;
}

export interface DiffHunkEvent {
  hunkIndex: number;
  patch: string;
}

export interface DiffMetaBlock {
  kind: 'meta';
  key: string;
  lines: DiffLine[];
}

export interface DiffHunkBlock {
  kind: 'hunk';
  key: string;
  hunkIndex: number;
  headerLine: DiffLine;
  bodyLines: DiffLine[];
  patch: string;
  canApply: boolean;
}

export type DiffRenderBlock = DiffMetaBlock | DiffHunkBlock;

export type ConflictSource = 'base' | 'ours' | 'theirs' | 'both' | 'working';

export interface LayerOption {
  id: string;
  label: string;
}

export interface LogFilterState {
  query: string;
  file: string;
  branch: string;
  author: string;
  limit: number;
}

export const CONVENTIONAL_PREFIXES = ['feat:', 'fix:', 'refactor:', 'docs:', 'chore:', 'test:'] as const;
export const CONVENTIONAL_PREFIX_RE = /^(feat|fix|refactor|docs|chore|test)(\([^)]*\))?(!)?:\s*/i;

const DIFF_FILE_HEADER_PREFIXES: readonly string[] = [
  'diff --git',
  'index ',
  '--- ',
  '+++ ',
  'new file mode',
  'deleted file mode',
  'old mode',
  'new mode',
  'rename from',
  'rename to',
  'copy from',
  'copy to',
  'similarity index',
  'dissimilarity index',
];

const CONFLICT_MARKER_RE = /^(<<<<<<<|=======|>>>>>>>)/m;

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

export function isFileHeaderLine(text: string): boolean {
  return DIFF_FILE_HEADER_PREFIXES.some((prefix) => text.startsWith(prefix));
}

export function classifyDiffLine(text: string): DiffLineKind {
  if (text.startsWith('@@')) {
    return 'hunk';
  }
  if (isFileHeaderLine(text)) {
    return 'meta';
  }
  if (text.startsWith('+')) {
    return 'add';
  }
  if (text.startsWith('-')) {
    return 'del';
  }
  return 'ctx';
}

export function parseDiffLines(raw: string): DiffLine[] {
  if (!raw || !raw.trim()) return [];
  const rawLines = raw.replace(/\r\n/g, '\n').split('\n');
  if (rawLines.length > 0 && rawLines[rawLines.length - 1] === '') {
    rawLines.pop();
  }
  return rawLines.map((text, idx) => ({
    index: idx + 1,
    text,
    kind: classifyDiffLine(text),
  }));
}

export function computeDiffStats(lines: readonly DiffLine[]): { additions: number; deletions: number } {
  let additions = 0;
  let deletions = 0;
  for (const line of lines) {
    if (line.kind === 'add') additions++;
    else if (line.kind === 'del') deletions++;
  }
  return { additions, deletions };
}

export function buildDiffBlocks(parsedLines: readonly DiffLine[]): DiffRenderBlock[] {
  if (parsedLines.length === 0) return [];

  const result: DiffRenderBlock[] = [];
  let currentFileHeaders: string[] = [];
  let currentMetaLines: DiffLine[] = [];
  let currentHunk: {
    hunkIndex: number;
    headerLine: DiffLine;
    bodyLines: DiffLine[];
    fileHeaders: string[];
  } | null = null;
  let inHeader = true;
  let metaSeq = 0;
  let hunkSeq = 0;

  const flushMeta = (): void => {
    if (currentMetaLines.length > 0) {
      result.push({
        kind: 'meta',
        key: `meta-${metaSeq++}`,
        lines: currentMetaLines,
      });
      currentMetaLines = [];
    }
  };

  const flushHunk = (): void => {
    if (!currentHunk) return;
    const headers = currentHunk.fileHeaders;
    const hasOld = headers.some((l) => l.startsWith('--- '));
    const hasNew = headers.some((l) => l.startsWith('+++ '));
    const canApply = hasOld && hasNew;
    const patch = canApply
      ? [
          ...headers,
          currentHunk.headerLine.text,
          ...currentHunk.bodyLines.map((l) => l.text),
        ].join('\n') + '\n'
      : '';
    result.push({
      kind: 'hunk',
      key: `hunk-${currentHunk.hunkIndex}-${currentHunk.headerLine.index}`,
      hunkIndex: currentHunk.hunkIndex,
      headerLine: currentHunk.headerLine,
      bodyLines: currentHunk.bodyLines,
      patch,
      canApply,
    });
    currentHunk = null;
  };

  for (const line of parsedLines) {
    if (line.text.startsWith('diff --git ')) {
      flushHunk();
      flushMeta();
      currentFileHeaders = [line.text];
      currentMetaLines.push(line);
      inHeader = true;
      continue;
    }

    if (line.kind === 'hunk') {
      flushHunk();
      flushMeta();
      inHeader = false;
      currentHunk = {
        hunkIndex: hunkSeq++,
        headerLine: line,
        bodyLines: [],
        fileHeaders: [...currentFileHeaders],
      };
      continue;
    }

    if (inHeader) {
      if (isFileHeaderLine(line.text)) {
        currentFileHeaders.push(line.text);
      }
      currentMetaLines.push(line);
    } else if (currentHunk) {
      currentHunk.bodyLines.push(line);
    } else {
      currentMetaLines.push(line);
    }
  }

  flushHunk();
  flushMeta();
  return result;
}

export function hasConflictMarkers(content: string): boolean {
  return CONFLICT_MARKER_RE.test(content);
}

export function canSkipOp(op?: string): boolean {
  return op === 'rebase' || op === 'cherry-pick';
}

export function mergeConflictBoth(ours: string, theirs: string): string {
  const joiner = ours && !ours.endsWith('\n') ? '\n' : '';
  return `${ours}${joiner}${theirs}`;
}

export function resolveConflictSourceText(detail: ConflictDetail, source: ConflictSource): string {
  switch (source) {
    case 'base':
      return detail.base ?? '';
    case 'ours':
      return detail.ours ?? '';
    case 'theirs':
      return detail.theirs ?? '';
    case 'both':
      return mergeConflictBoth(detail.ours ?? '', detail.theirs ?? '');
    case 'working':
      return detail.working ?? detail.current ?? '';
  }
}

export function opLabel(op: string): string {
  switch (op) {
    case 'merge':
      return 'Merge';
    case 'rebase':
      return 'Rebase';
    case 'cherry-pick':
      return 'Cherry-Pick';
    case 'revert':
      return 'Revert';
    default:
      return op || 'Git-Operation';
  }
}

export function conflictBannerTitle(st: WorkingTreeStatus): string {
  if (st.inProgressOp) {
    return `${opLabel(st.inProgressOp)} unterbrochen — Konflikte lösen oder Vorgang abbrechen`;
  }
  return 'Dateikonflikte im Arbeitsverzeichnis erkannt';
}

export function buildConflictResolutionPrompt(
  filePath: string,
  status: WorkingTreeStatus | null | undefined,
  layerLabel = '',
): string {
  const opText = status?.inProgressOp ? opLabel(status.inProgressOp) : 'Git-Merge';
  const allConflicted = (status?.conflicted ?? []).map((c) => c.path);
  const layerLine = layerLabel ? `\nLayer: ${layerLabel}` : '';
  const repoLine = status?.repoPath ? `\nRepository-Pfad: ${status.repoPath}` : '';
  const otherList =
    allConflicted.length > 1
      ? `\nAlle aktuellen Konfliktdateien:\n- ${allConflicted.join('\n- ')}`
      : '';

  return (
    `Löse den aktiven ${opText}-Konflikt in Datei "${filePath}".${repoLine}${layerLine}\n` +
    `Aktiver Branch: ${status?.branch || 'unbekannt'}${otherList}\n\n` +
    `Aufgabe:\n` +
    `1. Lies die Datei "${filePath}" inklusive aller Konfliktmarker (<<<<<<<, =======, >>>>>>>) und prüfe den umgebenden Kontext.\n` +
    `2. Führe beide Seiten inhaltlich sauber und korrekt zusammen, ohne Funktionalität oder Formatierung zu beschädigen.\n` +
    `3. Stelle sicher, dass keine Konfliktmarker verbleiben, führe passende lokale Checks/Tests aus und markiere die Datei mit "git add" als gelöst.`
  );
}

export function subjectCounterTitle(len: number): string {
  if (len > 72) return 'Empfohlene Maximallänge von 72 Zeichen überschritten.';
  if (len > 50) return 'Empfohlene Richtlänge von 50 Zeichen überschritten.';
  return 'Zeichenanzahl des Commit-Betreffs (Empfehlung: max. 50–72 Zeichen).';
}

export function detectConventionalPrefix(subject: string): string {
  const match = subject.match(CONVENTIONAL_PREFIX_RE);
  return match ? `${match[1].toLowerCase()}:` : '';
}

export function toggleConventionalPrefix(current: string, prefix: string): string {
  const nextType = prefix.replace(/:$/, '');
  const match = current.match(CONVENTIONAL_PREFIX_RE);
  if (match) {
    const currentType = match[1].toLowerCase();
    const scope = match[2] ?? '';
    const bang = match[3] ?? '';
    const rest = current.slice(match[0].length);
    if (currentType === nextType.toLowerCase()) {
      return rest;
    }
    return `${nextType}${scope}${bang}: ${rest}`;
  }
  const trimmedStart = current.trimStart();
  return trimmedStart ? `${nextType}: ${trimmedStart}` : `${nextType}: `;
}

export function findingBadgeStatus(finding: DiffFinding): ZBadgeStatus {
  if (finding.severity === 'critical') return 'danger';
  if (finding.severity === 'warning') return 'warning';
  return 'info';
}

export function tokenAuthLabel(
  syncStatus: GitSyncStatus | null | undefined,
  detected?: DetectedForgeRepo | null,
): string {
  if (syncStatus?.authMode === 'pat-https') return 'Token-Auth aktiv';
  if (syncStatus?.authMode === 'pat-https-fallback') return 'Token-HTTPS bereit';
  if (syncStatus?.hasToken || detected?.hasAuth) return 'Token-Auth aktiv';
  if (syncStatus?.authMode === 'ssh') return 'SSH-Auth';
  return 'Kein Token';
}

export function tokenAuthBadgeStatus(
  syncStatus: GitSyncStatus | null | undefined,
  detected?: DetectedForgeRepo | null,
): ZBadgeStatus {
  if (syncStatus?.authMode === 'pat-https' || syncStatus?.hasToken || detected?.hasAuth) {
    return 'success';
  }
  if (syncStatus?.authMode === 'pat-https-fallback' || syncStatus?.authMode === 'ssh') {
    return 'info';
  }
  return 'warning';
}

export function providerLabel(provider: ForgeProvider): string {
  return provider === 'gitlab' ? 'GitLab' : 'GitHub';
}

export function providerBadgeStatus(provider: ForgeProvider): ZBadgeStatus {
  return provider === 'gitlab' ? 'warning' : 'info';
}

export function syncOpLabel(op: string): string {
  switch (op) {
    case 'fetch':
      return 'Fetch';
    case 'pull':
      return 'Pull';
    case 'push':
      return 'Push';
    default:
      return op || 'Git-Sync';
  }
}

export function syncResultTitle(res: GitSyncResult): string {
  const opName = syncOpLabel(res.operation);
  return res.ok ? `${opName} erfolgreich` : `${opName} fehlgeschlagen`;
}

export function authUsedLabel(authUsed: string): string {
  switch (authUsed) {
    case 'pat-https':
      return 'PAT (HTTPS)';
    case 'pat-https-override':
      return 'PAT-HTTPS Override';
    case 'ssh':
      return 'SSH';
    case 'anonymous':
      return 'Anonym';
    default:
      return authUsed;
  }
}

export function buildLayerOptions(
  workspace: Workspace | null | undefined,
  detectedRepos: readonly DetectedForgeRepo[],
): LayerOption[] {
  if (workspace?.layers && workspace.layers.length > 0) {
    return workspace.layers.map((layer) => ({
      id: layer.id,
      label: layer.role ? `${layer.name} (${layer.role})` : layer.name,
    }));
  }
  if (detectedRepos.length > 1) {
    return detectedRepos.map((d) => ({
      id: d.layerId ?? '',
      label: d.layerName || d.layerId || d.fullPath || d.repoPath,
    }));
  }
  return [];
}

export function combineUnstagedAndUntracked(
  status: WorkingTreeStatus | null | undefined,
): GitFileChange[] {
  if (!status) return [];
  const seen = new Set<string>();
  const combined: GitFileChange[] = [];
  for (const item of [...(status.unstaged ?? []), ...(status.untracked ?? [])]) {
    if (!seen.has(item.path)) {
      seen.add(item.path);
      combined.push(item);
    }
  }
  return combined;
}

export function filterFileChanges(
  files: readonly GitFileChange[],
  query: string,
): GitFileChange[] {
  const q = query.trim().toLowerCase();
  if (!q) return [...files];
  return files.filter(
    (f) => f.path.toLowerCase().includes(q) || (f.oldPath ?? '').toLowerCase().includes(q),
  );
}

export function formatCountTitle(
  label: string,
  shown: number,
  total: number,
  filtered: boolean,
): string {
  return filtered ? `${label} (${shown} / ${total})` : `${label} (${total})`;
}

export function filterAndSortBranches(
  branches: readonly LocalBranchInfo[],
  query: string,
  showRemote: boolean,
): LocalBranchInfo[] {
  const q = query.trim().toLowerCase();
  return branches
    .filter((b) => (showRemote ? true : !b.remote))
    .filter((b) => {
      if (!q) return true;
      return (
        b.name.toLowerCase().includes(q) ||
        (b.upstream ?? '').toLowerCase().includes(q) ||
        (b.commitSubject ?? '').toLowerCase().includes(q)
      );
    })
    .sort((a, b) => {
      if (a.current !== b.current) return a.current ? -1 : 1;
      if (a.remote !== b.remote) return a.remote ? 1 : -1;
      return a.name.localeCompare(b.name);
    });
}

export function mergeUniqueCommits(
  prev: readonly CommitLogEntry[],
  batch: readonly CommitLogEntry[],
): CommitLogEntry[] {
  const seen = new Set(prev.map((c) => c.hash));
  const merged = [...prev];
  for (const item of batch) {
    if (!seen.has(item.hash)) {
      seen.add(item.hash);
      merged.push(item);
    }
  }
  return merged;
}

export function parseLogLimit(limit: number | string, fallback = 60): number {
  const parsed = Number(limit);
  return Number.isFinite(parsed) && parsed > 0 ? parsed : fallback;
}

export function hasActiveLogFilters(filters: LogFilterState, defaultLimit = 60): boolean {
  return (
    Boolean(filters.query.trim()) ||
    Boolean(filters.file.trim()) ||
    Boolean(filters.branch) ||
    Boolean(filters.author.trim()) ||
    filters.limit !== defaultLimit
  );
}

export function truncateText(text: string, maxLen: number): string {
  const trimmed = text.trim();
  if (trimmed.length <= maxLen) return trimmed;
  return `${trimmed.slice(0, maxLen).trimEnd()}…`;
}

export function sumCommitFileStats(
  files: readonly CommitFileStat[] | null | undefined,
): { additions: number; deletions: number } {
  let additions = 0;
  let deletions = 0;
  for (const file of files ?? []) {
    additions += file.additions || 0;
    deletions += file.deletions || 0;
  }
  return { additions, deletions };
}

export function combineDeleteFeedback(
  branchName: string,
  res: DeleteBranchResponse,
): ActionFeedback {
  const overallOk = (res.local?.success ?? true) && (res.remote ? res.remote.ok : true);
  const outputs = [res.local?.output, res.remote?.output].filter(Boolean).join('\n');
  const errors = [res.local?.error, res.remote?.error].filter(Boolean).join('\n');
  return {
    title: `Branch „${branchName}“ löschen`,
    ok: overallOk,
    output: outputs || undefined,
    error: errors || undefined,
  };
}
