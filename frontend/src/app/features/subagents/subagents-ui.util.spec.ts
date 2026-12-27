import { describe, expect, it } from 'vitest';
import {
  SubagentAgentFile,
  SubagentRunRecord,
  SubagentTemplate,
} from '../../core/subagents-api.service';
import { BusEvent } from '../../core/models';
import {
  MAX_PARALLEL_SWARM,
  accessBadgeStatus,
  buildInstalledIdSet,
  buildSwarmCandidates,
  defaultSwarmLaunchConfig,
  editorDraftToSpec,
  emptySpec,
  filterCatalogTemplates,
  filterInstalledAgents,
  filterRuns,
  findAgentById,
  formatDuration,
  formatModelEffort,
  formatTime,
  hasActiveWorktree,
  isActiveRunStatus,
  isSubagentLifecycleEvent,
  mergeUniqueStrings,
  modelBadgeStatus,
  nextDuplicateId,
  normalizeMergeStrategy,
  normalizeSlug,
  parseCommaList,
  parseDiffLines,
  runCardClass,
  runElapsedSec,
  runStatusBadge,
  specToEditorDraft,
  stripMd,
  truncateText,
} from './subagents-ui.util';

function makeRun(overrides: Partial<SubagentRunRecord> = {}): SubagentRunRecord {
  return {
    id: 'run-1',
    jobId: 'job-1',
    workspaceId: 'ws-1',
    spanId: 'span-1',
    subagentId: 'security-auditor',
    repoPath: '/repo',
    workDir: '/repo',
    provider: 'antigravity',
    prompt: 'Audit auth',
    status: 'COMPLETED',
    createdAt: '2026-12-27T10:00:00.000Z',
    runtimeSec: 12,
    ...overrides,
  };
}

function makeTemplate(overrides: Partial<SubagentTemplate> = {}): SubagentTemplate {
  return {
    id: 'security-auditor',
    title: 'Sicherheits-Auditor',
    description: 'Prüft OWASP und AppSec',
    category: 'security',
    icon: 'shield',
    tags: ['security', 'owasp'],
    spec: {
      id: 'security-auditor',
      title: 'Sicherheits-Auditor',
      description: 'Prüft OWASP und AppSec',
      category: 'security',
      icon: 'shield',
      access: 'read-only',
      model: 'gemini-4-hydrogen',
      effort: 'high',
      defaultPrompt: 'Audit starten',
    },
    ...overrides,
  };
}

function makeAgent(overrides: Partial<SubagentAgentFile> = {}): SubagentAgentFile {
  return {
    name: 'security-auditor.md',
    path: '.agent/agents/security-auditor.md',
    content: '# Security Auditor',
    spec: {
      id: 'security-auditor',
      title: 'Custom Security Auditor',
      description: 'Workspace override',
      category: 'security',
      icon: 'shield',
      tags: ['appsec'],
      access: 'worktree-write',
      worktree: true,
      model: 'gemini-4-neon',
      effort: 'high',
      defaultPrompt: 'Custom prompt',
    },
    ...overrides,
  };
}

function makeEvent(overrides: Partial<BusEvent> = {}): BusEvent {
  return {
    id: 'ev-1',
    timestamp: '2026-12-27T10:00:00.000Z',
    workspaceId: 'ws-1',
    provider: 'antigravity',
    agentName: 'orchestrator',
    type: 'stdout',
    message: '',
    ...overrides,
  };
}

describe('subagents-ui.util', () => {
  it('normalizes slugs and strips .md suffix', () => {
    expect(normalizeSlug('  Security Auditor.MD ')).toBe('security-auditor');
    expect(normalizeSlug('---my_agent!!01---')).toBe('my_agent-01');
    expect(normalizeSlug('')).toBe('');
    expect(stripMd('reviewer.MD')).toBe('reviewer');
    expect(stripMd('reviewer')).toBe('reviewer');
  });

  it('converts emptySpec to editor draft and back while enforcing read-only worktree invariant', () => {
    const draft = specToEditorDraft(emptySpec());
    expect(draft.access).toBe('read-only');
    expect(draft.worktree).toBe(false);
    expect(draft.timeoutSec).toBe(420);
    expect(draft.maxTokens).toBe(100000);

    const builtReadOnly = editorDraftToSpec({
      ...draft,
      id: '',
      title: '  My Reviewer  ',
      tagsInput: 'alpha,  beta , , gamma',
      worktree: true,
      access: 'read-only',
      timeoutSec: '',
      maxTokens: '50000',
    });
    expect(builtReadOnly.id).toBe('my-reviewer');
    expect(builtReadOnly.name).toBe('my-reviewer.md');
    expect(builtReadOnly.title).toBe('My Reviewer');
    expect(builtReadOnly.tags).toEqual(['alpha', 'beta', 'gamma']);
    expect(builtReadOnly.worktree).toBe(false);
    expect(builtReadOnly.timeoutSec).toBe(420);
    expect(builtReadOnly.maxTokens).toBe(50000);

    const builtWorktree = editorDraftToSpec({
      ...draft,
      id: 'builder-1',
      access: 'worktree-write',
      worktree: true,
      maxTokens: '',
    });
    expect(builtWorktree.worktree).toBe(true);
    expect(builtWorktree.maxTokens).toBe(0);
  });

  it('provides expected default swarm launch config', () => {
    const cfg = defaultSwarmLaunchConfig();
    expect(cfg).toEqual({
      provider: 'antigravity',
      model: 'gemini-4-hydrogen',
      effort: 'high',
      prompt: '',
      keepWorktree: true,
    });
    expect(MAX_PARALLEL_SWARM).toBe(32);
  });

  it('parses comma lists, merges unique strings, and picks next duplicate id', () => {
    expect(parseCommaList(' a , b,, c ')).toEqual(['a', 'b', 'c']);
    expect(mergeUniqueStrings(['a', 'b'], [' b ', 'c', ''])).toEqual(['a', 'b', 'c']);

    const installed = new Set(['agent-copy', 'agent-copy-2']);
    expect(nextDuplicateId('agent', installed)).toBe('agent-copy-3');
    expect(nextDuplicateId('', new Set())).toBe('custom-subagent-copy');
  });

  it('normalizes merge strategies with safe fallback', () => {
    expect(normalizeMergeStrategy('squash')).toBe('squash');
    expect(normalizeMergeStrategy('ff-only')).toBe('ff-only');
    expect(normalizeMergeStrategy('cherry-pick')).toBe('cherry-pick');
    expect(normalizeMergeStrategy('merge')).toBe('merge');
    expect(normalizeMergeStrategy('unknown')).toBe('no-ff');
  });

  it('parses unified diff lines with proper kinds and trims trailing empty line', () => {
    expect(parseDiffLines('')).toEqual([]);
    expect(parseDiffLines('   \n')).toEqual([]);

    const diff = [
      'diff --git a/a.ts b/a.ts',
      'index 111..222 100644',
      '--- a/a.ts',
      '+++ b/a.ts',
      '@@ -1,2 +1,2 @@',
      ' const keep = true;',
      '-const oldVal = 1;',
      '+const newVal = 2;',
      '',
    ].join('\r\n');

    const lines = parseDiffLines(diff);
    expect(lines).toHaveLength(8);
    expect(lines.map((l) => l.kind)).toEqual([
      'meta',
      'meta',
      'meta',
      'meta',
      'hunk',
      'ctx',
      'del',
      'add',
    ]);
    expect(lines[0].index).toBe(1);
    expect(lines[7].text).toBe('+const newVal = 2;');
  });

  it('filters catalog templates, installed agents, and runs accurately', () => {
    const templates = [
      makeTemplate(),
      makeTemplate({
        id: 'perf-analyst',
        title: 'Performance Analyst',
        category: 'performance',
        tags: ['latency'],
      }),
    ];
    expect(filterCatalogTemplates(templates, 'all', '')).toHaveLength(2);
    expect(filterCatalogTemplates(templates, 'security', '')).toHaveLength(1);
    expect(filterCatalogTemplates(templates, 'all', 'latency')[0].id).toBe('perf-analyst');

    const agents = [
      makeAgent(),
      makeAgent({
        name: 'custom-helper.md',
        spec: undefined,
      }),
    ];
    expect(filterInstalledAgents(agents, 'appsec')).toHaveLength(1);
    expect(filterInstalledAgents(agents, 'custom-helper')).toHaveLength(1);
    expect(buildInstalledIdSet(agents)).toEqual(new Set(['security-auditor', 'custom-helper']));
    expect(findAgentById(agents, 'SECURITY-AUDITOR.md')?.name).toBe('security-auditor.md');
    expect(findAgentById(agents, '')).toBeUndefined();

    const runs = [
      makeRun({ id: 'r-run', status: 'RUNNING', usingWorktree: true, worktreeCleaned: false }),
      makeRun({ id: 'r-done', status: 'COMPLETED', usingWorktree: true, worktreeCleaned: true }),
      makeRun({ id: 'r-fail', status: 'FAILED' }),
      makeRun({ id: 'r-cancel', status: 'CANCELED' }),
    ];
    expect(filterRuns(runs, 'all')).toHaveLength(4);
    expect(filterRuns(runs, 'active').map((r) => r.id)).toEqual(['r-run']);
    expect(filterRuns(runs, 'completed').map((r) => r.id)).toEqual(['r-done']);
    expect(filterRuns(runs, 'failed').map((r) => r.id)).toEqual(['r-fail', 'r-cancel']);
    expect(filterRuns(runs, 'worktree').map((r) => r.id)).toEqual(['r-run']);
    expect(isActiveRunStatus('QUEUED')).toBe(true);
    expect(hasActiveWorktree(runs[0])).toBe(true);
    expect(hasActiveWorktree(runs[1])).toBe(false);
  });

  it('builds swarm candidates preferring installed workspace agents over catalog templates', () => {
    const candidates = buildSwarmCandidates(
      [makeAgent()],
      [
        makeTemplate(),
        makeTemplate({
          id: 'api-architect',
          title: 'API Architect',
          category: 'api',
        }),
      ],
    );
    expect(candidates).toHaveLength(2);
    expect(candidates[0].id).toBe('security-auditor');
    expect(candidates[0].installed).toBe(true);
    expect(candidates[0].title).toBe('Custom Security Auditor');
    expect(candidates[0].worktree).toBe(true);
    expect(candidates[1].id).toBe('api-architect');
    expect(candidates[1].installed).toBe(false);
  });

  it('detects subagent lifecycle bus events', () => {
    expect(isSubagentLifecycleEvent(makeEvent({ type: 'task' }))).toBe(true);
    expect(isSubagentLifecycleEvent(makeEvent({ type: 'error' }))).toBe(true);
    expect(isSubagentLifecycleEvent(makeEvent({ type: 'handoff' }))).toBe(false);
    expect(
      isSubagentLifecycleEvent(makeEvent({ type: 'handoff', agentName: 'subagent:sec' })),
    ).toBe(true);
    expect(isSubagentLifecycleEvent(makeEvent({ type: 'handoff', subagent: 'sec' }))).toBe(true);
    expect(isSubagentLifecycleEvent(makeEvent({ type: 'stdout', subagent: 'sec' }))).toBe(false);
  });

  it('maps badges, classes, durations, timestamps, and truncation', () => {
    expect(accessBadgeStatus('read-only')).toBe('warning');
    expect(accessBadgeStatus('worktree-write')).toBe('success');
    expect(accessBadgeStatus('workspace-write')).toBe('info');
    expect(accessBadgeStatus('custom')).toBe('neutral');

    expect(modelBadgeStatus('gemini-4-hydrogen')).toBe('success');
    expect(modelBadgeStatus('gemini-4-neon')).toBe('info');
    expect(modelBadgeStatus('claude-opus-4-6')).toBe('warning');
    expect(modelBadgeStatus('other-model')).toBe('neutral');

    expect(formatModelEffort('gemini-4-hydrogen', 'high')).toBe('gemini-4-hydrogen · high');
    expect(formatModelEffort('gemini-4-hydrogen')).toBe('gemini-4-hydrogen');
    expect(formatModelEffort('', 'low')).toBe('Auto · low');
    expect(formatModelEffort()).toBe('Auto');

    expect(runStatusBadge('COMPLETED')).toBe('success');
    expect(runStatusBadge('FAILED')).toBe('danger');
    expect(runStatusBadge('CANCELED')).toBe('warning');
    expect(runStatusBadge('RUNNING')).toBe('info');

    expect(runCardClass('QUEUED')).toBe('sa-run-card--running');
    expect(runCardClass('COMPLETED')).toBe('sa-run-card--completed');
    expect(runCardClass('FAILED')).toBe('sa-run-card--failed');
    expect(runCardClass('CANCELED')).toBe('sa-run-card--canceled');

    const activeRun = makeRun({ status: 'RUNNING', startedAt: '2026-12-27T10:00:00.000Z' });
    const now = new Date('2026-12-27T10:01:05.000Z').getTime();
    expect(runElapsedSec(activeRun, now)).toBe(65);
    expect(runElapsedSec(makeRun({ runtimeSec: 9 }), now)).toBe(9);

    expect(formatDuration(0)).toBe('0\u00a0s');
    expect(formatDuration(45)).toBe('45\u00a0s');
    expect(formatDuration(120)).toBe('2\u00a0m');
    expect(formatDuration(125)).toBe('2\u00a0m\u00a05\u00a0s');

    expect(formatTime('')).toBe('—');
    expect(formatTime('not-a-date')).toBe('not-a-date');
    expect(formatTime('2026-12-27T10:00:00.000Z').length).toBeGreaterThan(0);

    expect(truncateText('  short text  ', 20)).toBe('short text');
    expect(truncateText('abcdef', 4)).toBe('abcd…');
  });
});
