import { describe, expect, it } from 'vitest';
import { Goal } from '../../core/autopilot.models';
import { BusEvent, LayerConfig, TaskAssistDraft } from '../../core/models';
import {
  CATEGORY_FILTER_CHIPS,
  CATEGORY_OPTIONS,
  ExtendedProjectTask,
  KANBAN_COLUMNS,
  PRIORITY_FILTER_CHIPS,
  TaskFilterState,
  applyAssistDraft,
  buildTaskUpdatePayload,
  categoryBadgeStatus,
  categoryLabel,
  createEmptyCreateDraft,
  createEmptyEditDraft,
  extractErrorMessage,
  filterTasks,
  forgeIssueLabel,
  formatHeaderSub,
  groupTasksByColumn,
  hasActiveTaskFilters,
  hasTriageInfo,
  inferForgeProvider,
  isTerminalOrTaskEvent,
  layerLabel,
  normalizeTaskPriority,
  normalizeTaskStatus,
  prBadgeLabel,
  priorityBadgeStatus,
  priorityCardClass,
  priorityLabel,
  resetCreateDraftAfterSubmit,
  resetCreateDraftOnWorkspaceChange,
  resolveGoalLabel,
  safeExternalUrl,
  splitCSV,
  taskToEditDraft,
  triageBadgeStatus,
  triageStatusLabel,
} from './tasks-ui.util';

function makeTask(overrides: Partial<ExtendedProjectTask> = {}): ExtendedProjectTask {
  return {
    id: 'task-1',
    workspaceId: 'ws-1',
    title: 'Fix login redirect',
    description: 'Redirect fails after token refresh',
    category: 'bug',
    status: 'backlog',
    priority: 'medium',
    tags: ['auth'],
    createdAt: '2026-12-20T10:00:00.000Z',
    updatedAt: '2026-12-21T10:00:00.000Z',
    ...overrides,
  };
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'backend',
    name: 'Backend API',
    path: '/repo/backend',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 3,
    ...overrides,
  };
}

function makeGoal(overrides: Partial<Goal> = {}): Goal {
  return {
    id: 'goal-1234567890',
    workspaceId: 'ws-1',
    title: 'Ship self-improvement studio',
    description: 'Deliver the studio',
    status: 'active',
    priority: 'high',
    createdAt: '2026-12-20T10:00:00.000Z',
    updatedAt: '2026-12-21T10:00:00.000Z',
    ...overrides,
  };
}

function makeEvent(overrides: Partial<BusEvent> = {}): BusEvent {
  return {
    id: 'ev-1',
    timestamp: '2026-12-27T10:00:00.000Z',
    workspaceId: 'ws-1',
    provider: 'codex',
    agentName: 'worker',
    type: 'stdout',
    message: 'ok',
    ...overrides,
  };
}

const DEFAULT_FILTERS: TaskFilterState = {
  searchQuery: '',
  categoryFilter: 'all',
  priorityFilter: 'all',
  layerFilter: '',
};

describe('tasks-ui.util constants', () => {
  it('defines four kanban columns in workflow order', () => {
    expect(KANBAN_COLUMNS.map((c) => c.status)).toEqual([
      'backlog',
      'in_progress',
      'review',
      'done',
    ]);
  });

  it('includes an "all" chip at the start of category and priority filter chips', () => {
    expect(CATEGORY_FILTER_CHIPS[0]).toEqual({ value: 'all', label: 'Alle' });
    expect(CATEGORY_FILTER_CHIPS.length).toBe(CATEGORY_OPTIONS.length + 1);
    expect(PRIORITY_FILTER_CHIPS[0]).toEqual({ value: 'all', label: 'Alle' });
  });
});

describe('draft helpers', () => {
  it('applies non-empty AI assist draft fields while preserving existing defaults', () => {
    const initial = {
      ...createEmptyCreateDraft(),
      title: 'Old title',
      targetLayer: 'frontend',
      tagsText: 'existing',
      priority: 'low' as const,
    };
    const assist: TaskAssistDraft = {
      title: 'Generated title',
      description: 'Generated description',
      category: 'incident',
      priority: 'critical',
      targetLayer: 'backend',
      tags: ['api', 'urgent'],
      autoTriage: true,
    };

    const next = applyAssistDraft(initial, assist);
    expect(next.title).toBe('Generated title');
    expect(next.description).toBe('Generated description');
    expect(next.category).toBe('incident');
    expect(next.priority).toBe('critical');
    expect(next.targetLayer).toBe('backend');
    expect(next.tagsText).toBe('api, urgent');
    expect(next.autoTriage).toBe(true);
  });

  it('resets create draft cleanly after submit while retaining priority and layer', () => {
    const draft = {
      ...createEmptyCreateDraft(),
      assistInput: 'raw error',
      title: 'Ticket',
      description: 'Details',
      category: 'bug',
      autoTriage: true,
      priority: 'high' as const,
      targetLayer: 'backend',
      tagsText: 'a, b',
      goalId: 'g-1',
      dependsOn: 't-1',
    };
    const reset = resetCreateDraftAfterSubmit(draft);
    expect(reset.assistInput).toBe('');
    expect(reset.title).toBe('');
    expect(reset.description).toBe('');
    expect(reset.category).toBe('task');
    expect(reset.autoTriage).toBe(false);
    expect(reset.tagsText).toBe('');
    expect(reset.goalId).toBe('');
    expect(reset.dependsOn).toBe('');
    expect(reset.priority).toBe('high');
    expect(reset.targetLayer).toBe('backend');
  });

  it('clears workspace-scoped fields on workspace change without dropping text fields', () => {
    const draft = {
      ...createEmptyCreateDraft(),
      assistInput: 'stacktrace',
      title: 'Keep title',
      targetLayer: 'backend',
      goalId: 'g-1',
      dependsOn: 't-1',
    };
    const reset = resetCreateDraftOnWorkspaceChange(draft);
    expect(reset.assistInput).toBe('');
    expect(reset.targetLayer).toBe('');
    expect(reset.goalId).toBe('');
    expect(reset.dependsOn).toBe('');
    expect(reset.title).toBe('Keep title');
  });

  it('converts task to edit draft and builds trimmed update payload with inferred provider', () => {
    const task = makeTask({
      tags: ['auth', 'oauth'],
      branch: 'feat/auth',
      forgeIssueUrl: 'https://github.com/org/repo/issues/42',
    });
    const edit = taskToEditDraft(task);
    expect(edit.tagsText).toBe('auth, oauth');
    expect(edit.branch).toBe('feat/auth');

    const payload = buildTaskUpdatePayload(
      {
        ...createEmptyEditDraft(),
        ...edit,
        title: '  Updated title  ',
        description: '  Desc  ',
        tagsText: ' api , , auth ',
        branch: '  fix/login  ',
        forgeIssueUrl: '  https://gitlab.example.com/org/repo/-/issues/7  ',
      },
      'github',
    );
    expect(payload.title).toBe('Updated title');
    expect(payload.description).toBe('Desc');
    expect(payload.tags).toEqual(['api', 'auth']);
    expect(payload.branch).toBe('fix/login');
    expect(payload.forgeProvider).toBe('gitlab');
  });

  it('normalizes priority and status safely with fallbacks', () => {
    expect(normalizeTaskPriority('critical')).toBe('critical');
    expect(normalizeTaskPriority('invalid', 'high')).toBe('high');
    expect(normalizeTaskStatus('review')).toBe('review');
    expect(normalizeTaskStatus('unknown', 'backlog')).toBe('backlog');
  });
});

describe('filtering and column grouping', () => {
  const layers = [makeLayer({ id: 'api', name: 'API Gateway' })];
  const tasks = [
    makeTask({
      id: '1',
      title: 'Auth bug',
      category: 'bug',
      priority: 'critical',
      status: 'backlog',
      targetLayer: 'api',
      tags: ['jwt'],
      updatedAt: '2026-12-22T10:00:00.000Z',
    }),
    makeTask({
      id: '2',
      title: 'Docs cleanup',
      category: 'chore',
      priority: 'low',
      status: 'backlog',
      targetLayer: undefined,
      tags: ['docs'],
      updatedAt: '2026-12-25T10:00:00.000Z',
    }),
    makeTask({
      id: '3',
      title: 'Board polish',
      category: 'feature',
      priority: 'high',
      status: 'in_progress',
      triageSummary: 'Missing empty state spacing',
      updatedAt: '2026-12-24T10:00:00.000Z',
    }),
    makeTask({
      id: '4',
      title: 'Auth follow-up',
      category: 'bug',
      priority: 'critical',
      status: 'backlog',
      targetLayer: 'api',
      updatedAt: '2026-12-26T10:00:00.000Z',
    }),
  ];

  it('detects active filters accurately', () => {
    expect(hasActiveTaskFilters(DEFAULT_FILTERS)).toBe(false);
    expect(hasActiveTaskFilters({ ...DEFAULT_FILTERS, searchQuery: '  ' })).toBe(false);
    expect(hasActiveTaskFilters({ ...DEFAULT_FILTERS, searchQuery: 'auth' })).toBe(true);
    expect(hasActiveTaskFilters({ ...DEFAULT_FILTERS, categoryFilter: 'bug' })).toBe(true);
    expect(hasActiveTaskFilters({ ...DEFAULT_FILTERS, priorityFilter: 'high' })).toBe(true);
    expect(hasActiveTaskFilters({ ...DEFAULT_FILTERS, layerFilter: '__root__' })).toBe(true);
  });

  it('filters by category, priority, root layer, layer id, and search across layer/triage/tag', () => {
    expect(
      filterTasks(tasks, { ...DEFAULT_FILTERS, categoryFilter: 'bug' }, layers).map((t) => t.id),
    ).toEqual(['1', '4']);
    expect(
      filterTasks(tasks, { ...DEFAULT_FILTERS, priorityFilter: 'high' }, layers).map((t) => t.id),
    ).toEqual(['3']);
    expect(
      filterTasks(tasks, { ...DEFAULT_FILTERS, layerFilter: '__root__' }, layers).map((t) => t.id),
    ).toEqual(['2', '3']);
    expect(
      filterTasks(tasks, { ...DEFAULT_FILTERS, searchQuery: 'gateway' }, layers).map((t) => t.id),
    ).toEqual(['1', '4']);
    expect(
      filterTasks(tasks, { ...DEFAULT_FILTERS, searchQuery: 'empty state' }, layers).map(
        (t) => t.id,
      ),
    ).toEqual(['3']);
    expect(
      filterTasks(tasks, { ...DEFAULT_FILTERS, searchQuery: 'jwt' }, layers).map((t) => t.id),
    ).toEqual(['1']);
  });

  it('groups tasks by column and sorts by priority rank then updatedAt descending', () => {
    const grouped = groupTasksByColumn(tasks);
    expect(grouped.backlog.map((t) => t.id)).toEqual(['4', '1', '2']);
    expect(grouped.in_progress.map((t) => t.id)).toEqual(['3']);
    expect(grouped.review).toEqual([]);
    expect(grouped.done).toEqual([]);
  });
});

describe('header, goal, event, and triage helpers', () => {
  it('formats header subtitle with counts or default copy', () => {
    expect(formatHeaderSub(undefined, [])).toContain('Vereinheitlichte Aufgaben & Tickets');
    expect(
      formatHeaderSub('Zenit Ops', [
        makeTask({ status: 'in_progress' }),
        makeTask({ id: '2', status: 'done' }),
        makeTask({ id: '3', status: 'backlog' }),
      ]),
    ).toBe('Zenit Ops (3 Tickets · 1 in Arbeit · 1 erledigt)');
  });

  it('resolves short, truncated, and fallback goal labels', () => {
    const goals = [
      makeGoal({ id: 'g-short', title: 'Short Goal' }),
      makeGoal({ id: 'g-long', title: 'A very long goal title exceeding twenty-six chars' }),
    ];
    expect(resolveGoalLabel('g-short', goals)).toBe('Short Goal');
    expect(resolveGoalLabel('g-long', goals)).toBe('A very long goal title ex…');
    expect(resolveGoalLabel('missing-goal-id', goals)).toBe('missing-');
  });

  it('identifies terminal and task bus events', () => {
    expect(isTerminalOrTaskEvent(makeEvent({ type: 'stdout' }))).toBe(false);
    expect(isTerminalOrTaskEvent(makeEvent({ type: 'handoff' }))).toBe(true);
    expect(isTerminalOrTaskEvent(makeEvent({ type: 'error' }))).toBe(true);
    expect(
      isTerminalOrTaskEvent(makeEvent({ data: { pipelineRun: { status: 'done' } } })),
    ).toBe(true);
    expect(
      isTerminalOrTaskEvent(makeEvent({ data: { pipelineRun: { status: 'RUNNING' } } })),
    ).toBe(false);
    expect(isTerminalOrTaskEvent(makeEvent({ type: 'task', agentName: 'tasks' }))).toBe(true);
    expect(
      isTerminalOrTaskEvent(makeEvent({ type: 'task', data: { status: 'COMPLETED' } })),
    ).toBe(true);
    expect(
      isTerminalOrTaskEvent(makeEvent({ type: 'task', data: { status: 'RUNNING' } })),
    ).toBe(false);
  });

  it('detects whether a task has triage information', () => {
    expect(hasTriageInfo(makeTask())).toBe(false);
    expect(hasTriageInfo(makeTask({ triageSummary: 'Found issue' }))).toBe(true);
    expect(hasTriageInfo(makeTask({ triageAffectedFiles: ['a.ts'] }))).toBe(true);
    expect(hasTriageInfo(makeTask({ triageAffectedFiles: [] }))).toBe(false);
  });
});

describe('badge, label, URL, and parsing helpers', () => {
  it('maps categories, triage statuses, and priorities to labels and badge statuses', () => {
    expect(categoryLabel('bug')).toBe('Bug');
    expect(categoryLabel('custom')).toBe('custom');
    expect(categoryLabel(undefined)).toBe('Aufgabe');
    expect(categoryBadgeStatus('incident')).toBe('danger');
    expect(categoryBadgeStatus('feature')).toBe('info');
    expect(categoryBadgeStatus('support')).toBe('warning');
    expect(categoryBadgeStatus('chore')).toBe('neutral');

    expect(triageStatusLabel('running')).toBe('KI prüft…');
    expect(triageStatusLabel('done')).toBe('KI-Befund bereit');
    expect(triageStatusLabel('failed')).toBe('Triage-Fehler');
    expect(triageStatusLabel('pending')).toBe('Triage ausstehend');
    expect(triageStatusLabel('')).toBe('');
    expect(triageBadgeStatus('done')).toBe('success');
    expect(triageBadgeStatus('failed')).toBe('danger');
    expect(triageBadgeStatus('running')).toBe('info');
    expect(triageBadgeStatus('pending')).toBe('neutral');

    expect(priorityLabel('critical')).toBe('Kritisch');
    expect(priorityBadgeStatus('critical')).toBe('danger');
    expect(priorityBadgeStatus('high')).toBe('warning');
    expect(priorityBadgeStatus('medium')).toBe('info');
    expect(priorityBadgeStatus('low')).toBe('neutral');
    expect(priorityCardClass('high')).toBe('task-card task-card--high');
  });

  it('resolves layer labels and safe external URLs', () => {
    const layers = [makeLayer({ id: 'fe', name: 'Frontend' })];
    expect(layerLabel(undefined, layers)).toBe('Gesamt-Projekt');
    expect(layerLabel('fe', layers)).toBe('Frontend');
    expect(layerLabel('other', layers)).toBe('other');

    expect(safeExternalUrl('https://github.com/org/repo')).toBe('https://github.com/org/repo');
    expect(safeExternalUrl('  http://example.com  ')).toBe('http://example.com');
    expect(safeExternalUrl('javascript:alert(1)')).toBe('');
    expect(safeExternalUrl('')).toBe('');
  });

  it('formats forge issue labels, PR badges, and infers providers', () => {
    expect(
      forgeIssueLabel(makeTask({ forgeIssueUrl: 'https://github.com/org/repo/issues/42' })),
    ).toBe('GitHub #42');
    expect(
      forgeIssueLabel(
        makeTask({ forgeIssueUrl: 'https://gitlab.example.com/a/b/-/work_items/9' }),
      ),
    ).toBe('GitLab #9');
    expect(forgeIssueLabel(makeTask({ githubIssue: 12 }))).toBe('Forge Issue #12');

    expect(prBadgeLabel('https://github.com/org/repo/pull/77', 0)).toBe('PR #77');
    expect(prBadgeLabel('https://gitlab.example.com/org/repo/-/merge_requests/15', 0)).toBe(
      'MR !15',
    );
    expect(prBadgeLabel('https://example.com/custom', 1)).toBe('PR 2');

    expect(inferForgeProvider('')).toBe('');
    expect(inferForgeProvider('https://github.com/a/b')).toBe('github');
    expect(inferForgeProvider('https://gitlab.company.de/a/b')).toBe('gitlab');
    expect(inferForgeProvider('https://forge.example.com/a/b', 'gitea')).toBe('gitea');
  });

  it('splits CSV tags and extracts nested API error messages', () => {
    expect(splitCSV(' api, , frontend , auth ')).toEqual(['api', 'frontend', 'auth']);
    expect(extractErrorMessage({ error: { error: 'Boom' } }, 'Fallback')).toBe('Boom');
    expect(extractErrorMessage(new Error('nope'), 'Fallback')).toBe('Fallback');
  });
});
