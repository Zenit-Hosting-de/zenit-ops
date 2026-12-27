import { describe, expect, it } from 'vitest';
import type { GitSyncResult, GitSyncStatus } from '../../core/forge-sync.models';
import type { DetectedForgeRepo } from '../../core/forge.models';
import type {
  CommitFileStat,
  CommitLogEntry,
  ConflictDetail,
  GitFileChange,
  LocalBranchInfo,
  WorkingTreeStatus,
} from '../../core/git-client.models';
import type { DiffFinding, Workspace } from '../../core/models';
import {
  CONVENTIONAL_PREFIXES,
  CONVENTIONAL_PREFIX_RE,
  authUsedLabel,
  buildConflictResolutionPrompt,
  buildDiffBlocks,
  buildLayerOptions,
  canSkipOp,
  classifyDiffLine,
  combineDeleteFeedback,
  combineUnstagedAndUntracked,
  computeDiffStats,
  conflictBannerTitle,
  detectConventionalPrefix,
  extractRemoteName,
  fileStatusBadge,
  filterAndSortBranches,
  filterFileChanges,
  findingBadgeStatus,
  formatCountTitle,
  hasActiveLogFilters,
  hasConflictMarkers,
  isFileHeaderLine,
  mergeConflictBoth,
  mergeUniqueCommits,
  opLabel,
  parseDiffLines,
  parseLogLimit,
  parseRefBadges,
  providerBadgeStatus,
  providerLabel,
  resetModeDescription,
  resolveConflictSourceText,
  shortSha,
  stripRemotePrefix,
  subjectCounterTitle,
  submoduleStatusBadge,
  submoduleStatusLabel,
  sumCommitFileStats,
  syncOpLabel,
  syncResultTitle,
  toggleConventionalPrefix,
  tokenAuthBadgeStatus,
  tokenAuthLabel,
  trackStatusBadge,
  truncateText,
} from './git-client-ui.util';
import * as legacyUtils from './git-ui.utils';

function makeFileChange(overrides: Partial<GitFileChange> & Pick<GitFileChange, 'path'>): GitFileChange {
  return {
    indexStatus: ' ',
    worktreeStatus: 'M',
    staged: false,
    unstaged: true,
    untracked: false,
    conflicted: false,
    ...overrides,
  };
}

function makeStatus(overrides: Partial<WorkingTreeStatus> = {}): WorkingTreeStatus {
  return {
    repoPath: '/repo/zenit-ops',
    isGitRepo: true,
    branch: 'main',
    ahead: 0,
    behind: 0,
    clean: false,
    staged: [],
    unstaged: [],
    untracked: [],
    conflicted: [],
    files: [],
    ...overrides,
  };
}

function makeSyncStatus(overrides: Partial<GitSyncStatus> = {}): GitSyncStatus {
  return {
    repoPath: '/repo/zenit-ops',
    isGitRepo: true,
    branch: 'main',
    ahead: 0,
    behind: 0,
    clean: true,
    dirtyCount: 0,
    detected: true,
    hasToken: false,
    localBranches: ['main'],
    localTags: [],
    ...overrides,
  };
}

function makeCommit(hash: string, overrides: Partial<CommitLogEntry> = {}): CommitLogEntry {
  return {
    hash,
    short: hash.slice(0, 7),
    parents: [],
    author: 'Ada',
    date: '2026-12-27T10:00:00Z',
    relativeDate: '2 hours ago',
    subject: `commit ${hash}`,
    refs: [],
    ...overrides,
  };
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  return {
    id: 'ws-1',
    name: 'Zenit Ops',
    path: '/repo/zenit-ops',
    group: 'core',
    defaultProvider: 'codex',
    createdAt: '2026-12-27T10:00:00Z',
    hasHarness: true,
    hasClaudeDir: false,
    runtime: {
      workspaceId: 'ws-1',
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

describe('git-client-ui.util', () => {
  describe('migrated git-ui.utils helpers and re-export compatibility', () => {
    it('re-exports migrated functions from git-ui.utils', () => {
      expect(legacyUtils.shortSha).toBe(shortSha);
      expect(legacyUtils.parseRefBadges).toBe(parseRefBadges);
      expect(legacyUtils.fileStatusBadge).toBe(fileStatusBadge);
      expect(legacyUtils.resetModeDescription).toBe(resetModeDescription);
      expect(legacyUtils.trackStatusBadge).toBe(trackStatusBadge);
      expect(legacyUtils.submoduleStatusBadge).toBe(submoduleStatusBadge);
      expect(legacyUtils.submoduleStatusLabel).toBe(submoduleStatusLabel);
      expect(legacyUtils.stripRemotePrefix).toBe(stripRemotePrefix);
      expect(legacyUtils.extractRemoteName).toBe(extractRemoteName);
    });

    it('shortens commit SHAs safely', () => {
      expect(shortSha()).toBe('');
      expect(shortSha('')).toBe('');
      expect(shortSha('abc123')).toBe('abc123');
      expect(shortSha('abc1234')).toBe('abc1234');
      expect(shortSha('abc1234def567890')).toBe('abc1234');
    });

    it('parses git ref badges with trimming and empty filtering', () => {
      expect(parseRefBadges()).toEqual([]);
      expect(parseRefBadges([])).toEqual([]);
      expect(
        parseRefBadges([' HEAD -> main ', 'HEAD', 'tag: v1.2.3', 'origin/main', 'feature-branch', '   ']),
      ).toEqual([
        { label: 'HEAD -> main', status: 'success' },
        { label: 'HEAD', status: 'success' },
        { label: 'tag: v1.2.3', status: 'warning' },
        { label: 'origin/main', status: 'neutral' },
        { label: 'feature-branch', status: 'info' },
      ]);
    });

    it('maps file, track, and submodule statuses and labels', () => {
      expect(fileStatusBadge('a')).toBe('success');
      expect(fileStatusBadge('D')).toBe('danger');
      expect(fileStatusBadge('u')).toBe('danger');
      expect(fileStatusBadge('R')).toBe('warning');
      expect(fileStatusBadge('c')).toBe('warning');
      expect(fileStatusBadge('?')).toBe('info');
      expect(fileStatusBadge('M')).toBe('info');
      expect(fileStatusBadge('X')).toBe('info');

      expect(trackStatusBadge('ahead 2, gone')).toBe('danger');
      expect(trackStatusBadge('behind 3')).toBe('warning');
      expect(trackStatusBadge('ahead 1')).toBe('info');
      expect(trackStatusBadge('up to date')).toBe('neutral');

      expect(submoduleStatusBadge('clean')).toBe('success');
      expect(submoduleStatusBadge('uninitialized')).toBe('warning');
      expect(submoduleStatusBadge('conflict')).toBe('danger');
      expect(submoduleStatusBadge('modified')).toBe('info');
      expect(submoduleStatusBadge('other')).toBe('info');

      expect(submoduleStatusLabel('clean')).toBe('Sauber');
      expect(submoduleStatusLabel('uninitialized')).toBe('Nicht initialisiert');
      expect(submoduleStatusLabel('modified')).toBe('Geändert');
      expect(submoduleStatusLabel('conflict')).toBe('Konflikt');
      expect(submoduleStatusLabel('custom')).toBe('custom');
      expect(submoduleStatusLabel('')).toBe('Unbekannt');
    });

    it('describes reset modes and extracts/strips remote prefixes', () => {
      expect(resetModeDescription('soft')).toContain('Soft-Reset');
      expect(resetModeDescription('mixed')).toContain('Mixed-Reset');
      expect(resetModeDescription('hard')).toContain('Hard-Reset');

      expect(stripRemotePrefix('origin/feature/x')).toBe('feature/x');
      expect(stripRemotePrefix('main')).toBe('main');
      expect(stripRemotePrefix('/leading')).toBe('/leading');

      expect(extractRemoteName('origin/feature/x')).toBe('origin');
      expect(extractRemoteName('main')).toBeUndefined();
      expect(extractRemoteName('/leading')).toBeUndefined();
    });
  });

  describe('diff parsing, classification, stats, and block building', () => {
    it('identifies file header lines and classifies diff lines', () => {
      const headers = [
        'diff --git a/foo.ts b/foo.ts',
        'index 1111111..2222222 100644',
        '--- a/foo.ts',
        '+++ b/foo.ts',
        'new file mode 100644',
        'deleted file mode 100644',
        'old mode 100644',
        'new mode 100755',
        'rename from old.ts',
        'rename to new.ts',
        'copy from src.ts',
        'copy to dst.ts',
        'similarity index 95%',
        'dissimilarity index 12%',
      ];
      for (const line of headers) {
        expect(isFileHeaderLine(line)).toBe(true);
        expect(classifyDiffLine(line)).toBe('meta');
      }

      expect(isFileHeaderLine('@@ -1,3 +1,4 @@')).toBe(false);
      expect(classifyDiffLine('@@ -1,3 +1,4 @@')).toBe('hunk');
      expect(classifyDiffLine('+added line')).toBe('add');
      expect(classifyDiffLine('-removed line')).toBe('del');
      expect(classifyDiffLine(' context line')).toBe('ctx');
      expect(classifyDiffLine('')).toBe('ctx');
    });

    it('parses CRLF diffs, drops single trailing newline, and computes stats', () => {
      expect(parseDiffLines('')).toEqual([]);
      expect(parseDiffLines('   \n\t  ')).toEqual([]);

      const raw = 'diff --git a/a.ts b/a.ts\r\n--- a/a.ts\r\n+++ b/a.ts\r\n@@ -1,2 +1,2 @@\r\n-old\r\n+new\r\n ctx\r\n';
      const lines = parseDiffLines(raw);
      expect(lines).toHaveLength(7);
      expect(lines[0]).toEqual({ index: 1, text: 'diff --git a/a.ts b/a.ts', kind: 'meta' });
      expect(lines[4]).toEqual({ index: 5, text: '-old', kind: 'del' });
      expect(lines[5]).toEqual({ index: 6, text: '+new', kind: 'add' });
      expect(lines[6]).toEqual({ index: 7, text: ' ctx', kind: 'ctx' });
      expect(computeDiffStats(lines)).toEqual({ additions: 1, deletions: 1 });
    });

    it('builds meta and hunk blocks with applicable patches', () => {
      expect(buildDiffBlocks([])).toEqual([]);

      const diff = [
        'diff --git a/a.ts b/a.ts',
        'index 1111111..2222222 100644',
        '--- a/a.ts',
        '+++ b/a.ts',
        '@@ -1,2 +1,2 @@',
        '-a',
        '+b',
        '@@ -10,1 +10,1 @@',
        '-c',
        '+d',
        'diff --git a/bin.dat b/bin.dat',
        'Binary files a/bin.dat and b/bin.dat differ',
        '@@ -0,0 +1,1 @@',
        '+incomplete',
      ].join('\n');

      const blocks = buildDiffBlocks(parseDiffLines(diff));
      expect(blocks).toHaveLength(5);
      expect(blocks[0].kind).toBe('meta');
      expect(blocks[1].kind).toBe('hunk');
      expect(blocks[2].kind).toBe('hunk');
      expect(blocks[3].kind).toBe('meta');
      expect(blocks[4].kind).toBe('hunk');

      if (blocks[1].kind === 'hunk') {
        expect(blocks[1].hunkIndex).toBe(0);
        expect(blocks[1].canApply).toBe(true);
        expect(blocks[1].patch).toBe(
          'diff --git a/a.ts b/a.ts\nindex 1111111..2222222 100644\n--- a/a.ts\n+++ b/a.ts\n@@ -1,2 +1,2 @@\n-a\n+b\n',
        );
      }

      if (blocks[2].kind === 'hunk') {
        expect(blocks[2].hunkIndex).toBe(1);
        expect(blocks[2].canApply).toBe(true);
        expect(blocks[2].bodyLines.map((l) => l.text)).toEqual(['-c', '+d']);
      }

      if (blocks[4].kind === 'hunk') {
        expect(blocks[4].hunkIndex).toBe(2);
        expect(blocks[4].canApply).toBe(false);
        expect(blocks[4].patch).toBe('');
      }
    });

    it('keeps trailing non-header lines after a file header without hunks in meta block', () => {
      const blocks = buildDiffBlocks(parseDiffLines('custom header note\nplain line'));
      expect(blocks).toHaveLength(1);
      expect(blocks[0].kind).toBe('meta');
      if (blocks[0].kind === 'meta') {
        expect(blocks[0].lines).toHaveLength(2);
      }
    });
  });

  describe('conflict helpers', () => {
    it('detects conflict markers and skippable operations', () => {
      expect(hasConflictMarkers('clean file')).toBe(false);
      expect(hasConflictMarkers('prefix <<<<<<< mid')).toBe(false);
      expect(hasConflictMarkers('a\n<<<<<<< HEAD\nb')).toBe(true);
      expect(hasConflictMarkers('=======\n')).toBe(true);
      expect(hasConflictMarkers('>>>>>>> branch')).toBe(true);

      expect(canSkipOp('rebase')).toBe(true);
      expect(canSkipOp('cherry-pick')).toBe(true);
      expect(canSkipOp('merge')).toBe(false);
      expect(canSkipOp('revert')).toBe(false);
      expect(canSkipOp(undefined)).toBe(false);
    });

    it('merges and resolves conflict source texts', () => {
      expect(mergeConflictBoth('ours', 'theirs')).toBe('ours\ntheirs');
      expect(mergeConflictBoth('ours\n', 'theirs')).toBe('ours\ntheirs');
      expect(mergeConflictBoth('', 'theirs')).toBe('theirs');

      const detail: ConflictDetail = {
        path: 'src/app.ts',
        base: 'base-code',
        ours: 'ours-code',
        theirs: 'theirs-code',
        working: 'working-code',
        current: 'current-fallback',
        hasBase: true,
        hasOurs: true,
        hasTheirs: true,
      };

      expect(resolveConflictSourceText(detail, 'base')).toBe('base-code');
      expect(resolveConflictSourceText(detail, 'ours')).toBe('ours-code');
      expect(resolveConflictSourceText(detail, 'theirs')).toBe('theirs-code');
      expect(resolveConflictSourceText(detail, 'both')).toBe('ours-code\ntheirs-code');
      expect(resolveConflictSourceText(detail, 'working')).toBe('working-code');
      expect(
        resolveConflictSourceText(
          { ...detail, working: undefined as unknown as string },
          'working',
        ),
      ).toBe('current-fallback');
    });

    it('formats operation labels, banner titles, and AI prompts', () => {
      expect(opLabel('merge')).toBe('Merge');
      expect(opLabel('rebase')).toBe('Rebase');
      expect(opLabel('cherry-pick')).toBe('Cherry-Pick');
      expect(opLabel('revert')).toBe('Revert');
      expect(opLabel('bisect')).toBe('bisect');
      expect(opLabel('')).toBe('Git-Operation');

      expect(conflictBannerTitle(makeStatus({ inProgressOp: 'rebase' }))).toBe(
        'Rebase unterbrochen — Konflikte lösen oder Vorgang abbrechen',
      );
      expect(conflictBannerTitle(makeStatus())).toBe('Dateikonflikte im Arbeitsverzeichnis erkannt');

      const promptWithAll = buildConflictResolutionPrompt(
        'src/a.ts',
        makeStatus({
          inProgressOp: 'rebase',
          branch: 'feat/x',
          repoPath: '/repo/app',
          conflicted: [
            makeFileChange({ path: 'src/a.ts', conflicted: true }),
            makeFileChange({ path: 'src/b.ts', conflicted: true }),
          ],
        }),
        'frontend',
      );
      expect(promptWithAll).toContain('Rebase-Konflikt in Datei "src/a.ts"');
      expect(promptWithAll).toContain('Repository-Pfad: /repo/app');
      expect(promptWithAll).toContain('Layer: frontend');
      expect(promptWithAll).toContain('Aktiver Branch: feat/x');
      expect(promptWithAll).toContain('- src/a.ts\n- src/b.ts');

      const promptMinimal = buildConflictResolutionPrompt('README.md', null);
      expect(promptMinimal).toContain('Git-Merge-Konflikt in Datei "README.md"');
      expect(promptMinimal).toContain('Aktiver Branch: unbekannt');
      expect(promptMinimal).not.toContain('Layer:');
      expect(promptMinimal).not.toContain('Alle aktuellen Konfliktdateien');
    });
  });

  describe('commit composer helpers', () => {
    it('exposes conventional prefixes and regex', () => {
      expect(CONVENTIONAL_PREFIXES).toEqual(['feat:', 'fix:', 'refactor:', 'docs:', 'chore:', 'test:']);
      expect(CONVENTIONAL_PREFIX_RE.test('feat(ui)!: add button')).toBe(true);
      expect(CONVENTIONAL_PREFIX_RE.test('random: nope')).toBe(false);
    });

    it('returns subject counter titles across thresholds', () => {
      expect(subjectCounterTitle(50)).toContain('max. 50–72');
      expect(subjectCounterTitle(51)).toContain('Richtlänge von 50');
      expect(subjectCounterTitle(72)).toContain('Richtlänge von 50');
      expect(subjectCounterTitle(73)).toContain('Maximallänge von 72');
    });

    it('detects and toggles conventional prefixes preserving scopes and bangs', () => {
      expect(detectConventionalPrefix('FEAT(api)!: update')).toBe('feat:');
      expect(detectConventionalPrefix('plain message')).toBe('');

      expect(toggleConventionalPrefix('', 'feat:')).toBe('feat: ');
      expect(toggleConventionalPrefix('  add modal', 'fix:')).toBe('fix: add modal');
      expect(toggleConventionalPrefix('feat: add modal', 'feat:')).toBe('add modal');
      expect(toggleConventionalPrefix('feat(ui)!: add modal', 'refactor:')).toBe(
        'refactor(ui)!: add modal',
      );
      expect(toggleConventionalPrefix('FIX(core): bug', 'fix:')).toBe('bug');
    });

    it('maps diff findings to badge statuses', () => {
      const base: DiffFinding = {
        severity: 'info',
        category: 'quality',
        repo: 'app',
        file: 'index.ts',
        message: 'note',
      };
      expect(findingBadgeStatus({ ...base, severity: 'critical' })).toBe('danger');
      expect(findingBadgeStatus({ ...base, severity: 'warning' })).toBe('warning');
      expect(findingBadgeStatus({ ...base, severity: 'info' })).toBe('info');
    });
  });

  describe('status and sync helpers', () => {
    it('computes token auth label and badge status', () => {
      expect(tokenAuthLabel(makeSyncStatus({ authMode: 'pat-https' }), null)).toBe('Token-Auth aktiv');
      expect(tokenAuthBadgeStatus(makeSyncStatus({ authMode: 'pat-https' }), null)).toBe('success');

      expect(tokenAuthLabel(makeSyncStatus({ authMode: 'pat-https-fallback' }), null)).toBe(
        'Token-HTTPS bereit',
      );
      expect(tokenAuthBadgeStatus(makeSyncStatus({ authMode: 'pat-https-fallback' }), null)).toBe('info');

      const detectedWithAuth: DetectedForgeRepo = {
        repoPath: '/repo',
        detected: true,
        hasAuth: true,
      };
      expect(tokenAuthLabel(makeSyncStatus({ hasToken: false }), detectedWithAuth)).toBe('Token-Auth aktiv');
      expect(tokenAuthBadgeStatus(makeSyncStatus({ hasToken: false }), detectedWithAuth)).toBe('success');

      expect(tokenAuthLabel(makeSyncStatus({ authMode: 'ssh' }), null)).toBe('SSH-Auth');
      expect(tokenAuthBadgeStatus(makeSyncStatus({ authMode: 'ssh' }), null)).toBe('info');

      expect(tokenAuthLabel(null, null)).toBe('Kein Token');
      expect(tokenAuthBadgeStatus(null, null)).toBe('warning');
    });

    it('maps provider, sync operation, sync result title, and auth used labels', () => {
      expect(providerLabel('gitlab')).toBe('GitLab');
      expect(providerLabel('github')).toBe('GitHub');
      expect(providerBadgeStatus('gitlab')).toBe('warning');
      expect(providerBadgeStatus('github')).toBe('info');

      expect(syncOpLabel('fetch')).toBe('Fetch');
      expect(syncOpLabel('pull')).toBe('Pull');
      expect(syncOpLabel('push')).toBe('Push');
      expect(syncOpLabel('clone')).toBe('clone');
      expect(syncOpLabel('')).toBe('Git-Sync');

      const okRes: GitSyncResult = { ok: true, operation: 'push' };
      const errRes: GitSyncResult = { ok: false, operation: 'pull' };
      expect(syncResultTitle(okRes)).toBe('Push erfolgreich');
      expect(syncResultTitle(errRes)).toBe('Pull fehlgeschlagen');

      expect(authUsedLabel('pat-https')).toBe('PAT (HTTPS)');
      expect(authUsedLabel('pat-https-override')).toBe('PAT-HTTPS Override');
      expect(authUsedLabel('ssh')).toBe('SSH');
      expect(authUsedLabel('anonymous')).toBe('Anonym');
      expect(authUsedLabel('custom')).toBe('custom');
    });

    it('builds layer options from workspace layers or multiple detected repos', () => {
      const wsWithLayers = makeWorkspace({
        layers: [
          { id: 'fe', name: 'Frontend', path: '/fe', role: 'ui', triggers: [], canRequest: [], requireApproval: false, maxHops: 2 },
          { id: 'be', name: 'Backend', path: '/be', triggers: [], canRequest: [], requireApproval: false, maxHops: 2 },
        ],
      });
      expect(buildLayerOptions(wsWithLayers, [])).toEqual([
        { id: 'fe', label: 'Frontend (ui)' },
        { id: 'be', label: 'Backend' },
      ]);

      const detected: DetectedForgeRepo[] = [
        { repoPath: '/a', detected: true, hasAuth: true, layerId: 'l1', layerName: 'API' },
        { repoPath: '/b', detected: true, hasAuth: false, fullPath: 'org/web' },
      ];
      expect(buildLayerOptions(makeWorkspace({ layers: [] }), detected)).toEqual([
        { id: 'l1', label: 'API' },
        { id: '', label: 'org/web' },
      ]);
      expect(buildLayerOptions(null, [detected[0]])).toEqual([]);
    });
  });

  describe('changes, branches, history, clone, and inspector helpers', () => {
    it('combines unstaged and untracked files uniquely and filters by path or oldPath', () => {
      expect(combineUnstagedAndUntracked(null)).toEqual([]);

      const shared = makeFileChange({ path: 'src/a.ts' });
      const renamed = makeFileChange({ path: 'src/new.ts', oldPath: 'src/legacy.ts' });
      const untracked = makeFileChange({ path: 'src/new-file.ts', untracked: true, unstaged: false });

      const combined = combineUnstagedAndUntracked(
        makeStatus({
          unstaged: [shared, renamed],
          untracked: [makeFileChange({ path: 'src/a.ts', untracked: true }), untracked],
        }),
      );
      expect(combined.map((f) => f.path)).toEqual(['src/a.ts', 'src/new.ts', 'src/new-file.ts']);

      expect(filterFileChanges(combined, '')).toEqual(combined);
      expect(filterFileChanges(combined, '  LEGACY ')).toEqual([renamed]);
      expect(filterFileChanges(combined, 'new-file')).toEqual([untracked]);

      expect(formatCountTitle('Staged', 2, 5, true)).toBe('Staged (2 / 5)');
      expect(formatCountTitle('Staged', 5, 5, false)).toBe('Staged (5)');
    });

    it('filters and sorts branches with current first, then local, then remote', () => {
      const branches: LocalBranchInfo[] = [
        { name: 'origin/main', fullRef: 'refs/remotes/origin/main', remote: true, current: false },
        { name: 'zeta', fullRef: 'refs/heads/zeta', remote: false, current: false, commitSubject: 'Fix Login' },
        { name: 'alpha', fullRef: 'refs/heads/alpha', remote: false, current: true },
        { name: 'beta', fullRef: 'refs/heads/beta', remote: false, current: false, upstream: 'origin/beta' },
      ];

      expect(filterAndSortBranches(branches, '', true).map((b) => b.name)).toEqual([
        'alpha',
        'beta',
        'zeta',
        'origin/main',
      ]);
      expect(filterAndSortBranches(branches, '', false).map((b) => b.name)).toEqual([
        'alpha',
        'beta',
        'zeta',
      ]);
      expect(filterAndSortBranches(branches, 'login', true).map((b) => b.name)).toEqual(['zeta']);
      expect(filterAndSortBranches(branches, 'origin/beta', true).map((b) => b.name)).toEqual(['beta']);
    });

    it('merges unique commits, parses log limit, detects active filters, and truncates text', () => {
      const c1 = makeCommit('1111111');
      const c2 = makeCommit('2222222');
      const c3 = makeCommit('3333333');
      expect(mergeUniqueCommits([c1, c2], [c2, c3]).map((c) => c.hash)).toEqual([
        '1111111',
        '2222222',
        '3333333',
      ]);

      expect(parseLogLimit(120)).toBe(120);
      expect(parseLogLimit('30')).toBe(30);
      expect(parseLogLimit(0)).toBe(60);
      expect(parseLogLimit(-5)).toBe(60);
      expect(parseLogLimit('abc')).toBe(60);
      expect(parseLogLimit(Number.POSITIVE_INFINITY, 100)).toBe(100);

      expect(hasActiveLogFilters({ query: '  ', file: '', branch: '', author: '', limit: 60 })).toBe(false);
      expect(hasActiveLogFilters({ query: 'fix', file: '', branch: '', author: '', limit: 60 })).toBe(true);
      expect(hasActiveLogFilters({ query: '', file: 'a.ts', branch: '', author: '', limit: 60 })).toBe(true);
      expect(hasActiveLogFilters({ query: '', file: '', branch: '--all', author: '', limit: 60 })).toBe(true);
      expect(hasActiveLogFilters({ query: '', file: '', branch: '', author: 'Ada', limit: 60 })).toBe(true);
      expect(hasActiveLogFilters({ query: '', file: '', branch: '', author: '', limit: 120 })).toBe(true);

      expect(truncateText('  short text  ', 20)).toBe('short text');
      expect(truncateText('  hello world again  ', 11)).toBe('hello world…');
      expect(truncateText('hello   world', 7)).toBe('hello…');
    });

    it('sums commit file stats and combines local/remote delete feedback', () => {
      const files: CommitFileStat[] = [
        { path: 'a.ts', status: 'M', additions: 10, deletions: 2 },
        { path: 'b.ts', status: 'A', additions: 5, deletions: 0 },
      ];
      expect(sumCommitFileStats(null)).toEqual({ additions: 0, deletions: 0 });
      expect(sumCommitFileStats(files)).toEqual({ additions: 15, deletions: 2 });

      expect(
        combineDeleteFeedback('feat/x', {
          local: { success: true, output: 'local deleted' },
          remote: { ok: true, operation: 'delete-branch', output: 'remote deleted' },
        }),
      ).toEqual({
        title: 'Branch „feat/x“ löschen',
        ok: true,
        output: 'local deleted\nremote deleted',
        error: undefined,
      });

      expect(
        combineDeleteFeedback('feat/y', {
          local: { success: true, output: 'local ok' },
          remote: { ok: false, operation: 'delete-branch', error: 'remote failed' },
        }),
      ).toEqual({
        title: 'Branch „feat/y“ löschen',
        ok: false,
        output: 'local ok',
        error: 'remote failed',
      });
    });
  });
});
