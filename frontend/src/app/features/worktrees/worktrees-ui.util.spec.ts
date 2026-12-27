import { HttpErrorResponse } from '@angular/common/http';
import { describe, expect, it } from 'vitest';
import type { LayerConfig, ProviderStatus } from '../../core/models';
import {
  AGENT_EFFORT_OPTIONS,
  MERGE_STRATEGY_OPTIONS,
  WorktreeMergeResultExtended,
  activeAgentModelsForProvider,
  buildWorktreeCreatePayload,
  buildWorktreeDiffQuery,
  copyableDiffText,
  createDefaultMergeConfig,
  defaultBranchPlaceholder,
  effectiveBranchPreview,
  extractCreatedWorktreePr,
  extractWorktreeMergeConflict,
  formatWorktreeNumber,
  formatWorktreeTimestamp,
  getMergeConfigForPath,
  isWorktreeDirty,
  isWorktreeMergeStrategy,
  mergeAlertIcon,
  mergeAlertStatus,
  mergeAlertTitle,
  removeRecordKey,
  selectedLayerLabel,
  shortSha,
  slugifyWorktreeName,
} from './worktrees-ui.util';

describe('worktrees-ui.util', () => {
  it('defines expected merge strategy and agent effort options', () => {
    expect(MERGE_STRATEGY_OPTIONS.map((o) => o.value)).toEqual(['no-ff', 'squash', 'ff-only']);
    expect(AGENT_EFFORT_OPTIONS.map((o) => o.value)).toEqual(['', 'low', 'medium', 'high']);
  });

  it('creates independent default merge config objects and reads per-path overrides', () => {
    const first = createDefaultMergeConfig();
    const second = createDefaultMergeConfig();
    expect(first).toEqual({
      strategy: 'no-ff',
      deleteAfterMerge: false,
      deleteBranch: false,
    });
    expect(first).not.toBe(second);

    const custom = { strategy: 'squash' as const, deleteAfterMerge: true, deleteBranch: false };
    const map = { '/repo/wt-a': custom };
    expect(getMergeConfigForPath(map, '/repo/wt-a')).toBe(custom);
    expect(getMergeConfigForPath(map, '/repo/wt-b')).toEqual(first);
  });

  it('validates merge strategies and dirty state accurately', () => {
    expect(isWorktreeMergeStrategy('no-ff')).toBe(true);
    expect(isWorktreeMergeStrategy('squash')).toBe(true);
    expect(isWorktreeMergeStrategy('ff-only')).toBe(true);
    expect(isWorktreeMergeStrategy('rebase')).toBe(false);
    expect(isWorktreeMergeStrategy('')).toBe(false);

    expect(isWorktreeDirty({ dirtyCount: 0, untracked: 0 })).toBe(false);
    expect(isWorktreeDirty({ dirtyCount: 1, untracked: 0 })).toBe(true);
    expect(isWorktreeDirty({ dirtyCount: 0, untracked: 2 })).toBe(true);
  });

  it('slugifies names and derives branch placeholders and previews', () => {
    expect(slugifyWorktreeName('  Feature Auth!!  ')).toBe('feature-auth');
    expect(slugifyWorktreeName('feat/login_v2')).toBe('feat/login_v2');
    expect(slugifyWorktreeName('---')).toBe('');

    expect(defaultBranchPlaceholder('')).toBe('agent/feature-auth');
    expect(defaultBranchPlaceholder('OAuth2 Login')).toBe('agent/oauth2-login');

    expect(effectiveBranchPreview('OAuth2 Login', '')).toBe('agent/oauth2-login');
    expect(effectiveBranchPreview('OAuth2 Login', '  custom/branch ')).toBe('custom/branch');
    expect(effectiveBranchPreview('   ', '   ')).toBe('');
  });

  it('resolves selected layer label and active provider models', () => {
    const layers: LayerConfig[] = [
      {
        id: 'backend',
        name: 'Backend API',
        path: 'backend',
        role: 'api',
        triggers: [],
        canRequest: [],
        requireApproval: false,
        maxHops: 2,
      },
      {
        id: 'web',
        name: 'Web App',
        path: 'frontend',
        role: 'ui',
        triggers: [],
        canRequest: [],
        requireApproval: false,
        maxHops: 2,
      },
    ];
    expect(selectedLayerLabel(layers, '')).toBe('Workspace-Root');
    expect(selectedLayerLabel(layers, 'web')).toBe('Layer: Web App');
    expect(selectedLayerLabel(layers, 'missing')).toBe('missing');

    const providers: ProviderStatus[] = [
      {
        id: 'claude',
        name: 'Claude',
        binary: 'claude',
        found: true,
        flags: [],
        models: [{ id: 'sonnet', label: 'Sonnet' }],
      },
      {
        id: 'codex',
        name: 'Codex',
        binary: 'codex',
        found: true,
        flags: [],
        models: [{ id: 'o3', label: 'o3' }],
      },
    ];
    expect(activeAgentModelsForProvider(providers, 'codex', 'claude', 'claude')).toEqual([
      { id: 'o3', label: 'o3' },
    ]);
    expect(activeAgentModelsForProvider(providers, '', 'claude', 'codex')).toEqual([
      { id: 'sonnet', label: 'Sonnet' },
    ]);
    expect(activeAgentModelsForProvider(providers, '', '', 'codex')).toEqual([
      { id: 'o3', label: 'o3' },
    ]);
    expect(activeAgentModelsForProvider(providers, 'unknown', 'unknown', 'unknown')).toEqual([]);
  });

  it('formats SHAs, numbers, and timestamps safely', () => {
    expect(shortSha()).toBe('—');
    expect(shortSha('')).toBe('—');
    expect(shortSha('abc1234')).toBe('abc1234');
    expect(shortSha('abc1234567890')).toBe('abc1234');

    expect(formatWorktreeNumber(1234)).toBe(new Intl.NumberFormat('de-DE').format(1234));
    expect(formatWorktreeNumber(Number.NaN)).toBe('0');
    expect(formatWorktreeNumber(Number.POSITIVE_INFINITY)).toBe('0');

    expect(formatWorktreeTimestamp()).toBe('—');
    expect(formatWorktreeTimestamp('not-a-date')).toBe('not-a-date');
    const formatted = formatWorktreeTimestamp('2026-06-15T14:30:00Z');
    expect(formatted).toContain('2026');
  });

  it('builds diff query strings and create payloads preserving optional semantics', () => {
    expect(buildWorktreeDiffQuery('/tmp/wt a')).toBe('path=%2Ftmp%2Fwt+a');
    expect(buildWorktreeDiffQuery('/tmp/wt', '  api  ')).toBe('path=%2Ftmp%2Fwt&layerId=api');

    expect(
      buildWorktreeCreatePayload(
        { name: '  feat-1 ', branch: '  ', baseRef: '  ', existing: false },
        'api',
      ),
    ).toEqual({
      name: 'feat-1',
      branch: undefined,
      baseRef: 'HEAD',
      existing: false,
      layerId: 'api',
    });

    expect(
      buildWorktreeCreatePayload(
        { name: 'feat-2', branch: 'feat/existing', baseRef: 'develop', existing: true },
        '',
      ),
    ).toEqual({
      name: 'feat-2',
      branch: 'feat/existing',
      baseRef: undefined,
      existing: true,
      layerId: undefined,
    });
  });

  it('extracts merge conflicts from HttpErrorResponse payloads and ignores non-conflict errors', () => {
    expect(extractWorktreeMergeConflict(new Error('boom'), 'feat/a', 'no-ff')).toBeNull();

    const serverErr = new HttpErrorResponse({
      status: 500,
      error: { error: 'Internal failure' },
    });
    expect(extractWorktreeMergeConflict(serverErr, 'feat/a', 'no-ff')).toBeNull();

    const conflictErr = new HttpErrorResponse({
      status: 409,
      error: {
        error: 'Merge-Konflikt in app.ts',
        result: {
          sourceBranch: 'feat/auth',
          targetBranch: 'main',
          strategy: 'squash',
          commitSha: 'deadbeef',
          output: 'CONFLICT (content): Merge conflict in app.ts',
          message: 'Konflikt erkannt',
        },
      },
    });
    expect(extractWorktreeMergeConflict(conflictErr, 'fallback', 'no-ff')).toEqual({
      merged: false,
      sourceBranch: 'feat/auth',
      targetBranch: 'main',
      strategy: 'squash',
      commitSha: 'deadbeef',
      output: 'CONFLICT (content): Merge conflict in app.ts',
      message: 'Konflikt erkannt',
      isConflict: true,
      errorDetail: 'Merge-Konflikt in app.ts',
    });

    const textConflictErr = new HttpErrorResponse({
      status: 422,
      error: 'Automatic merge conflict detected',
    });
    expect(extractWorktreeMergeConflict(textConflictErr, 'feat/b', 'ff-only')).toEqual({
      merged: false,
      sourceBranch: 'feat/b',
      targetBranch: 'main',
      strategy: 'ff-only',
      commitSha: undefined,
      output: '',
      message: 'Automatic merge conflict detected',
      isConflict: true,
      errorDetail: 'Automatic merge conflict detected',
    });
  });

  it('normalizes created PR responses, merge alert presentation, diff copy text, and record key removal', () => {
    expect(
      extractCreatedWorktreePr(
        { pr: { title: ' feat: login ', url: ' https://git.example/pr/1 ', draft: true } },
        { path: '/wt/login', branch: 'agent/login' },
        'Fallback',
        false,
      ),
    ).toEqual({
      worktreePath: '/wt/login',
      branch: 'agent/login',
      title: 'feat: login',
      url: 'https://git.example/pr/1',
      draft: true,
    });

    expect(
      extractCreatedWorktreePr(
        { url: 'https://git.example/pr/2' },
        { path: '/wt/detached', branch: '' },
        'Fallback title',
        true,
      ),
    ).toEqual({
      worktreePath: '/wt/detached',
      branch: '/wt/detached',
      title: 'Fallback title',
      url: 'https://git.example/pr/2',
      draft: true,
    });

    const conflict: WorktreeMergeResultExtended = {
      merged: false,
      sourceBranch: 'a',
      targetBranch: 'main',
      output: '',
      message: '',
      isConflict: true,
    };
    const merged: WorktreeMergeResultExtended = {
      merged: true,
      sourceBranch: 'a',
      targetBranch: 'main',
      output: '',
      message: '',
    };
    const pending: WorktreeMergeResultExtended = {
      merged: false,
      sourceBranch: 'a',
      targetBranch: 'main',
      output: '',
      message: '',
    };

    expect(mergeAlertStatus(conflict)).toBe('danger');
    expect(mergeAlertIcon(conflict)).toBe('error');
    expect(mergeAlertTitle(conflict)).toBe('Merge-Konflikt (HTTP 409) — Konflikt manuell lösen');

    expect(mergeAlertStatus(merged)).toBe('success');
    expect(mergeAlertIcon(merged)).toBe('merge');
    expect(mergeAlertTitle(merged)).toBe('Merge erfolgreich');

    expect(mergeAlertStatus(pending)).toBe('warning');
    expect(mergeAlertIcon(pending)).toBe('warning');
    expect(mergeAlertTitle(pending)).toBe('Merge-Hinweis');

    expect(copyableDiffText({ diff: 'diff --git', stat: '1 file' })).toBe('diff --git');
    expect(copyableDiffText({ diff: '', stat: '1 file' })).toBe('1 file');
    expect(copyableDiffText({ diff: '', stat: '' })).toBe('');

    const source = { a: 1, b: 2 };
    expect(removeRecordKey(source, 'a')).toEqual({ b: 2 });
    expect(source).toEqual({ a: 1, b: 2 });
    expect(removeRecordKey(source, 'missing')).toBe(source);
  });
});
