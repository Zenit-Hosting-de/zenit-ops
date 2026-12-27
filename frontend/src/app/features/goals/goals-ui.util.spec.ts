import { describe, expect, it } from 'vitest';
import { Goal } from '../../core/autopilot.models';
import { BusEvent, LayerConfig, ProjectTask } from '../../core/models';
import {
  DEFAULT_AUTOPILOT_CONFIG,
  GOAL_STATUS_FILTER_CHIPS,
  categoryBadgeStatus,
  categoryLabel,
  computeGoalProgress,
  countGoalsForFilter,
  createDefaultGoalDraft,
  createDefaultInlineTicketDraft,
  filterGoalsByStatus,
  formatBulkImportSummary,
  formatConfigSummary,
  formatHeaderSub,
  formatProtectedBranches,
  goalStatusBadge,
  goalStatusLabel,
  isRelevantGoalEvent,
  layerLabel,
  parseBulkTicketLines,
  parseProtectedBranches,
  prBadgeLabel,
  priorityBadgeStatus,
  priorityLabel,
  resolveTaskLabel,
  safeExternalUrl,
  sortExecutionOrder,
  taskStatusBadge,
  taskStatusLabel,
  tasksForGoal,
  triageBadgeStatus,
  triageStatusLabel,
} from './goals-ui.util';

function makeGoal(overrides: Partial<Goal> = {}): Goal {
  return {
    id: 'goal-1',
    workspaceId: 'ws-1',
    title: 'Billing v2',
    status: 'draft',
    priority: 'high',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    ...overrides,
  };
}

function makeTask(overrides: Partial<ProjectTask> = {}): ProjectTask {
  return {
    id: 'task-1',
    workspaceId: 'ws-1',
    title: 'API Route',
    description: '',
    status: 'backlog',
    priority: 'medium',
    tags: [],
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    ...overrides,
  };
}

const LAYERS: LayerConfig[] = [
  {
    id: 'lay-be',
    name: 'Backend API',
    role: 'backend',
    path: 'api',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 1,
  },
  {
    id: 'lay-fe',
    name: 'Web Frontend',
    role: 'frontend',
    path: 'web',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 1,
  },
];

describe('goals-ui.util', () => {
  describe('draft factories and constants', () => {
    it('returns default goal and inline ticket drafts', () => {
      const goalDraft = createDefaultGoalDraft();
      expect(goalDraft.priority).toBe('high');
      expect(goalDraft.autoDecompose).toBe('instant');
      expect(goalDraft.autoStart).toBe(true);
      expect(goalDraft.autoCreatePRs).toBe(true);
      expect(goalDraft.autoMergeToDevelop).toBe(false);
      expect(goalDraft.autoMergeTargetBranch).toBe('develop');

      const ticketDraft = createDefaultInlineTicketDraft();
      expect(ticketDraft).toEqual({
        title: '',
        category: 'task',
        targetLayer: '',
        dependsOn: '',
        autoTriage: false,
      });

      expect(GOAL_STATUS_FILTER_CHIPS.map((c) => c.value)).toEqual([
        'all',
        'active',
        'draft',
        'paused',
        'completed',
      ]);
    });
  });

  describe('isRelevantGoalEvent', () => {
    it('matches task, handoff, error, and data flags', () => {
      const base: Omit<BusEvent, 'type'> = {
        id: 'ev-1',
        workspaceId: 'ws-1',
        timestamp: '2026-01-01T00:00:00Z',
        provider: 'codex',
        agentName: 'autopilot',
        message: 'update',
      };
      expect(isRelevantGoalEvent({ ...base, type: 'task' })).toBe(true);
      expect(isRelevantGoalEvent({ ...base, type: 'handoff' })).toBe(true);
      expect(isRelevantGoalEvent({ ...base, type: 'error' })).toBe(true);
      expect(isRelevantGoalEvent({ ...base, type: 'stdout', data: { pipelineRun: {} } })).toBe(true);
      expect(isRelevantGoalEvent({ ...base, type: 'stdout', data: { autopilot: {} } })).toBe(true);
      expect(isRelevantGoalEvent({ ...base, type: 'stdout', data: { goal: {} } })).toBe(true);
      expect(isRelevantGoalEvent({ ...base, type: 'stdout', data: { other: true } })).toBe(false);
    });
  });

  describe('protected branches helpers', () => {
    it('formats and parses comma-separated protected branches', () => {
      expect(formatProtectedBranches(undefined)).toBe('');
      expect(formatProtectedBranches(['main', 'release/*'])).toBe('main, release/*');
      expect(parseProtectedBranches(' main, , master ,release/* ')).toEqual([
        'main',
        'master',
        'release/*',
      ]);
      expect(parseProtectedBranches('  ,  ')).toEqual([]);
    });
  });

  describe('parseBulkTicketLines and formatBulkImportSummary', () => {
    it('parses lines with layer prefixes matching id, name, role, or raw token', () => {
      const raw = [
        '- [lay-be] Auth fix',
        '* [Web Frontend] Filter bar',
        '• [backend] Retry queue',
        '[custom] Custom layer task',
        '[backend]   ',
        '   ',
        'Update documentation',
      ].join('\n');

      expect(parseBulkTicketLines(raw, LAYERS)).toEqual([
        { title: 'Auth fix', targetLayer: 'lay-be' },
        { title: 'Filter bar', targetLayer: 'lay-fe' },
        { title: 'Retry queue', targetLayer: 'lay-be' },
        { title: 'Custom layer task', targetLayer: 'custom' },
        { title: 'Update documentation' },
      ]);
    });

    it('formats bulk import summary counts', () => {
      expect(formatBulkImportSummary(0)).toContain('optional [layer] Prefix');
      expect(formatBulkImportSummary(1)).toBe('1 Ticket bereit zum Anlegen');
      expect(formatBulkImportSummary(4)).toBe('4 Tickets bereit zum Anlegen');
    });
  });

  describe('header and config summaries', () => {
    it('formats config summary with and without auto-merge', () => {
      expect(formatConfigSummary(DEFAULT_AUTOPILOT_CONFIG)).toBe(
        'Max 1 parallel · Worktrees · Verifier (1 Fix-Loops) · Auto-PRs',
      );
      expect(
        formatConfigSummary({
          ...DEFAULT_AUTOPILOT_CONFIG,
          maxConcurrentPipelines: 3,
          useWorktrees: false,
          enableVerifier: false,
          autoPRDraft: true,
          autoMergeToDevelop: true,
          autoMergeTargetBranch: 'staging',
        }),
      ).toBe('Max 3 parallel · Kein Worktree · Ohne Verifier · Auto-Draft-PRs · Auto-Merge → staging');
      expect(
        formatConfigSummary({
          ...DEFAULT_AUTOPILOT_CONFIG,
          autoCreatePRs: false,
          autoMergeToDevelop: true,
          autoMergeTargetBranch: '   ',
        }),
      ).toBe(
        'Max 1 parallel · Worktrees · Verifier (1 Fix-Loops) · Keine Auto-PRs · Auto-Merge → develop',
      );
    });

    it('formats header subtitle with and without workspace', () => {
      expect(formatHeaderSub(undefined, false, 0, 0)).toContain('High-Level Ziele');
      expect(formatHeaderSub('Zenit', true, 2, 5)).toBe(
        'Zenit · Autopilot AN · 2 aktive Goals · 5 wartende Tickets',
      );
      expect(formatHeaderSub('Zenit', false, 0, 1)).toBe(
        'Zenit · Autopilot AUS · 0 aktive Goals · 1 wartende Tickets',
      );
    });
  });

  describe('filtering and counting goals', () => {
    const goals: Goal[] = [
      makeGoal({ id: 'g1', status: 'active' }),
      makeGoal({ id: 'g2', status: 'draft' }),
      makeGoal({ id: 'g3', status: 'active' }),
      makeGoal({ id: 'g4', status: 'completed' }),
    ];

    it('filters and counts by status', () => {
      expect(filterGoalsByStatus(goals, 'all')).toHaveLength(4);
      expect(filterGoalsByStatus(goals, 'active').map((g) => g.id)).toEqual(['g1', 'g3']);
      expect(filterGoalsByStatus(goals, 'paused')).toEqual([]);
      expect(countGoalsForFilter(goals, 'all')).toBe(4);
      expect(countGoalsForFilter(goals, 'active')).toBe(2);
      expect(countGoalsForFilter(goals, 'draft')).toBe(1);
      expect(countGoalsForFilter(goals, 'paused')).toBe(0);
    });
  });

  describe('sortExecutionOrder and tasksForGoal', () => {
    it('sorts tasks topologically by dependsOn while staying safe on cycles', () => {
      const t1 = makeTask({ id: 't1', createdAt: '2026-01-01T01:00:00Z', dependsOn: ['t3'] });
      const t2 = makeTask({ id: 't2', createdAt: '2026-01-01T02:00:00Z', dependsOn: ['t1'] });
      const t3 = makeTask({ id: 't3', createdAt: '2026-01-01T03:00:00Z' });
      expect(sortExecutionOrder([t1, t2, t3]).map((t) => t.id)).toEqual(['t3', 't1', 't2']);

      const c1 = makeTask({ id: 'c1', createdAt: '2026-01-01T01:00:00Z', dependsOn: ['c2'] });
      const c2 = makeTask({ id: 'c2', createdAt: '2026-01-01T02:00:00Z', dependsOn: ['c1'] });
      expect(sortExecutionOrder([c1, c2])).toHaveLength(2);
      expect(sortExecutionOrder([t3]).map((t) => t.id)).toEqual(['t3']);
    });

    it('prefers matching tasks from allTasks and falls back to goal.tasks', () => {
      const linked = makeTask({ id: 'a', goalId: 'goal-1' });
      const embedded = makeTask({ id: 'b', goalId: 'goal-1' });
      const goalWithEmbedded = makeGoal({ id: 'goal-1', tasks: [embedded] });

      expect(tasksForGoal(goalWithEmbedded, [linked]).map((t) => t.id)).toEqual(['a']);
      expect(tasksForGoal(goalWithEmbedded, []).map((t) => t.id)).toEqual(['b']);
    });
  });

  describe('computeGoalProgress', () => {
    it('computes progress from tasks when present and falls back to goal.progress', () => {
      const tasks: ProjectTask[] = [
        makeTask({ id: '1', status: 'done' }),
        makeTask({ id: '2', status: 'in_progress' }),
        makeTask({ id: '3', status: 'review' }),
        makeTask({ id: '4', status: 'backlog' }),
      ];
      expect(computeGoalProgress(makeGoal(), tasks)).toEqual({
        done: 1,
        total: 4,
        inProgress: 1,
        percent: 25,
      });

      expect(
        computeGoalProgress(
          makeGoal({
            progress: {
              totalTasks: 5,
              completedTasks: 3,
              inProgressTasks: 1,
              reviewTasks: 0,
              backlogTasks: 1,
              percent: 60,
            },
          }),
          [],
        ),
      ).toEqual({
        done: 3,
        total: 5,
        inProgress: 1,
        percent: 60,
      });

      expect(computeGoalProgress(makeGoal(), [])).toEqual({
        done: 0,
        total: 0,
        inProgress: 0,
        percent: 0,
      });
    });
  });

  describe('label and badge mappers', () => {
    it('maps goal, task, category, triage, and priority statuses', () => {
      expect(goalStatusLabel('active')).toBe('Aktiv');
      expect(goalStatusBadge('active')).toBe('info');
      expect(goalStatusBadge('completed')).toBe('success');
      expect(goalStatusBadge('paused')).toBe('warning');
      expect(goalStatusBadge('failed')).toBe('danger');
      expect(goalStatusBadge('draft')).toBe('neutral');

      expect(categoryLabel('bug')).toBe('Bug');
      expect(categoryLabel('custom')).toBe('custom');
      expect(categoryBadgeStatus('bug')).toBe('danger');
      expect(categoryBadgeStatus('incident')).toBe('danger');
      expect(categoryBadgeStatus('feature')).toBe('info');
      expect(categoryBadgeStatus('support')).toBe('warning');
      expect(categoryBadgeStatus('task')).toBe('neutral');

      expect(triageStatusLabel('running')).toBe('KI prüft…');
      expect(triageStatusLabel('done')).toBe('KI-Befund bereit');
      expect(triageStatusLabel('failed')).toBe('Triage-Fehler');
      expect(triageStatusLabel('pending')).toBe('Triage ausstehend');
      expect(triageStatusLabel(undefined)).toBe('');
      expect(triageBadgeStatus('running')).toBe('info');
      expect(triageBadgeStatus('done')).toBe('success');
      expect(triageBadgeStatus('failed')).toBe('danger');
      expect(triageBadgeStatus('pending')).toBe('neutral');

      expect(taskStatusLabel('in_progress')).toBe('In Arbeit');
      expect(taskStatusBadge('done')).toBe('success');
      expect(taskStatusBadge('in_progress')).toBe('info');
      expect(taskStatusBadge('review')).toBe('warning');
      expect(taskStatusBadge('backlog')).toBe('neutral');

      expect(priorityLabel('critical')).toBe('Kritisch');
      expect(priorityBadgeStatus('critical')).toBe('danger');
      expect(priorityBadgeStatus('high')).toBe('warning');
      expect(priorityBadgeStatus('medium')).toBe('info');
      expect(priorityBadgeStatus('low')).toBe('neutral');
    });

    it('resolves layer labels and dependency task labels', () => {
      expect(layerLabel(undefined, LAYERS)).toBe('Gesamt-Projekt');
      expect(layerLabel('lay-be', LAYERS)).toBe('Backend API');
      expect(layerLabel('missing', LAYERS)).toBe('missing');

      const longTask = makeTask({
        id: 'task-long-id-value',
        title: 'A very long task title exceeding limit',
      });
      expect(resolveTaskLabel('task-long-id-value', [longTask])).toBe(
        'A very long task title ex…',
      );
      expect(resolveTaskLabel('abcdef123456', [longTask])).toBe('abcdef12');
    });
  });

  describe('external URL and PR badge helpers', () => {
    it('allows only http and https external URLs', () => {
      expect(safeExternalUrl('https://github.com/org/repo/pull/12')).toBe(
        'https://github.com/org/repo/pull/12',
      );
      expect(safeExternalUrl('  http://example.local/pr/7  ')).toBe('http://example.local/pr/7');
      expect(safeExternalUrl('javascript:alert(1)')).toBeNull();
      expect(safeExternalUrl('/relative/path')).toBeNull();
      expect(safeExternalUrl(undefined)).toBeNull();
    });

    it('formats GitHub PR and GitLab MR badge labels', () => {
      expect(prBadgeLabel('https://github.com/org/repo/pull/42', 0)).toBe('PR #42');
      expect(prBadgeLabel('https://gitlab.example/org/repo/-/merge_requests/19', 0)).toBe('MR !19');
      expect(prBadgeLabel('https://example.com/changes', 1)).toBe('PR #2');
    });
  });
});
