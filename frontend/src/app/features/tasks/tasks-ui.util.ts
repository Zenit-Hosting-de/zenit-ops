import { ZBadgeStatus } from 'zenit-ui';
import { Goal } from '../../core/autopilot.models';
import {
  BusEvent,
  LayerConfig,
  ProjectTask,
  TaskAssistDraft,
  TaskCategory,
  TaskPriority,
  TaskStatus,
  TaskTriageStatus,
} from '../../core/models';

export interface ExtendedProjectTask extends ProjectTask {
  jobId?: string;
  subagentRunId?: string;
  branch?: string;
  worktreePath?: string;
  forgeIssueUrl?: string;
  forgeProvider?: string;
}

export interface TaskUpdatePayload {
  title?: string;
  description?: string;
  category?: string;
  source?: string;
  autoTriage?: boolean;
  status?: TaskStatus;
  priority?: TaskPriority;
  targetLayer?: string;
  tags?: string[];
  branch?: string;
  forgeIssueUrl?: string;
  forgeProvider?: string;
}

export interface KanbanColumn {
  status: TaskStatus;
  label: string;
  badgeStatus: ZBadgeStatus;
}

export type PriorityFilterValue = 'all' | TaskPriority;
export type CategoryFilterValue = 'all' | TaskCategory;

export interface PriorityFilterChip {
  value: PriorityFilterValue;
  label: string;
}

export interface CategoryOption {
  value: TaskCategory;
  label: string;
}

export interface CategoryFilterChip {
  value: CategoryFilterValue;
  label: string;
}

export interface TaskFilterState {
  searchQuery: string;
  categoryFilter: CategoryFilterValue;
  priorityFilter: PriorityFilterValue;
  layerFilter: string;
}

export interface TaskCreateDraft {
  assistInput: string;
  title: string;
  description: string;
  category: TaskCategory | string;
  autoTriage: boolean;
  priority: TaskPriority;
  targetLayer: string;
  tagsText: string;
  goalId: string;
  dependsOn: string;
}

export interface TaskEditDraft {
  title: string;
  description: string;
  category: TaskCategory | string;
  autoTriage: boolean;
  priority: TaskPriority;
  status: TaskStatus;
  targetLayer: string;
  tagsText: string;
  branch: string;
  forgeIssueUrl: string;
}

export const KANBAN_COLUMNS: readonly KanbanColumn[] = [
  { status: 'backlog', label: 'Backlog', badgeStatus: 'neutral' },
  { status: 'in_progress', label: 'In Arbeit', badgeStatus: 'info' },
  { status: 'review', label: 'Review', badgeStatus: 'warning' },
  { status: 'done', label: 'Erledigt', badgeStatus: 'success' },
];

export const CATEGORY_OPTIONS: readonly CategoryOption[] = [
  { value: 'task', label: 'Aufgabe' },
  { value: 'bug', label: 'Bug' },
  { value: 'incident', label: 'Incident' },
  { value: 'feature', label: 'Feature' },
  { value: 'chore', label: 'Chore' },
  { value: 'support', label: 'Support' },
];

export const CATEGORY_FILTER_CHIPS: readonly CategoryFilterChip[] = [
  { value: 'all', label: 'Alle' },
  ...CATEGORY_OPTIONS,
];

export const CATEGORY_LABELS: Record<string, string> = {
  task: 'Aufgabe',
  bug: 'Bug',
  incident: 'Incident',
  feature: 'Feature',
  chore: 'Chore',
  support: 'Support',
};

export const PRIORITY_FILTER_CHIPS: readonly PriorityFilterChip[] = [
  { value: 'all', label: 'Alle' },
  { value: 'critical', label: 'Kritisch' },
  { value: 'high', label: 'Hoch' },
  { value: 'medium', label: 'Mittel' },
  { value: 'low', label: 'Niedrig' },
];

export const PRIORITY_LABELS: Record<TaskPriority, string> = {
  critical: 'Kritisch',
  high: 'Hoch',
  medium: 'Mittel',
  low: 'Niedrig',
};

export const PRIORITY_RANK: Record<TaskPriority, number> = {
  critical: 0,
  high: 1,
  medium: 2,
  low: 3,
};

const VALID_PRIORITIES: ReadonlySet<string> = new Set(['low', 'medium', 'high', 'critical']);
const VALID_STATUSES: ReadonlySet<string> = new Set(['backlog', 'in_progress', 'review', 'done']);

export function createEmptyCreateDraft(): TaskCreateDraft {
  return {
    assistInput: '',
    title: '',
    description: '',
    category: 'task',
    autoTriage: false,
    priority: 'medium',
    targetLayer: '',
    tagsText: '',
    goalId: '',
    dependsOn: '',
  };
}

export function resetCreateDraftAfterSubmit(current: TaskCreateDraft): TaskCreateDraft {
  return {
    ...current,
    assistInput: '',
    title: '',
    description: '',
    category: 'task',
    autoTriage: false,
    tagsText: '',
    goalId: '',
    dependsOn: '',
  };
}

export function resetCreateDraftOnWorkspaceChange(current: TaskCreateDraft): TaskCreateDraft {
  return {
    ...current,
    assistInput: '',
    targetLayer: '',
    goalId: '',
    dependsOn: '',
  };
}

export function applyAssistDraft(
  current: TaskCreateDraft,
  draft: TaskAssistDraft,
): TaskCreateDraft {
  return {
    ...current,
    title: draft.title ? draft.title : current.title,
    description: draft.description ? draft.description : current.description,
    category: draft.category ? draft.category : current.category,
    priority: draft.priority ? draft.priority : current.priority,
    targetLayer: draft.targetLayer !== undefined ? draft.targetLayer : current.targetLayer,
    tagsText: draft.tags && draft.tags.length > 0 ? draft.tags.join(', ') : current.tagsText,
    autoTriage: Boolean(draft.autoTriage),
  };
}

export function createEmptyEditDraft(): TaskEditDraft {
  return {
    title: '',
    description: '',
    category: 'task',
    autoTriage: false,
    priority: 'medium',
    status: 'backlog',
    targetLayer: '',
    tagsText: '',
    branch: '',
    forgeIssueUrl: '',
  };
}

export function taskToEditDraft(task: ExtendedProjectTask): TaskEditDraft {
  return {
    title: task.title,
    description: task.description ?? '',
    category: task.category || 'task',
    autoTriage: Boolean(task.autoTriage),
    priority: task.priority,
    status: task.status,
    targetLayer: task.targetLayer ?? '',
    tagsText: (task.tags ?? []).join(', '),
    branch: task.branch ?? '',
    forgeIssueUrl: task.forgeIssueUrl ?? '',
  };
}

export function buildTaskUpdatePayload(
  draft: TaskEditDraft,
  currentForgeProvider?: string,
): TaskUpdatePayload {
  const forgeIssueUrl = draft.forgeIssueUrl.trim();
  return {
    title: draft.title.trim(),
    description: draft.description.trim(),
    category: draft.category || 'task',
    autoTriage: draft.autoTriage,
    status: draft.status,
    priority: draft.priority,
    targetLayer: draft.targetLayer,
    tags: splitCSV(draft.tagsText),
    branch: draft.branch.trim(),
    forgeIssueUrl,
    forgeProvider: inferForgeProvider(forgeIssueUrl, currentForgeProvider),
  };
}

export function normalizeTaskPriority(raw: string, fallback: TaskPriority = 'medium'): TaskPriority {
  return VALID_PRIORITIES.has(raw) ? (raw as TaskPriority) : fallback;
}

export function normalizeTaskStatus(raw: string, fallback: TaskStatus = 'backlog'): TaskStatus {
  return VALID_STATUSES.has(raw) ? (raw as TaskStatus) : fallback;
}

export function hasActiveTaskFilters(filters: TaskFilterState): boolean {
  return (
    filters.searchQuery.trim().length > 0 ||
    filters.categoryFilter !== 'all' ||
    filters.priorityFilter !== 'all' ||
    filters.layerFilter.length > 0
  );
}

export function filterTasks(
  tasks: readonly ExtendedProjectTask[],
  filters: TaskFilterState,
  layers: readonly LayerConfig[],
): ExtendedProjectTask[] {
  const q = filters.searchQuery.trim().toLowerCase();
  const cat = filters.categoryFilter;
  const prio = filters.priorityFilter;
  const layer = filters.layerFilter;

  return tasks.filter((task) => {
    if (cat !== 'all') {
      const taskCat = (task.category || 'task').toLowerCase();
      if (taskCat !== cat) return false;
    }
    if (prio !== 'all' && task.priority !== prio) {
      return false;
    }
    if (layer === '__root__') {
      if (task.targetLayer) return false;
    } else if (layer && task.targetLayer !== layer) {
      return false;
    }
    if (q) {
      const layerName = layerLabel(task.targetLayer, layers).toLowerCase();
      const haystack = [
        task.title,
        task.description ?? '',
        task.category ?? 'task',
        categoryLabel(task.category),
        task.triageSummary ?? '',
        task.triageRootCause ?? '',
        task.triageFixPlan ?? '',
        task.branch ?? '',
        task.targetLayer ?? '',
        layerName,
        ...(task.tags ?? []),
      ]
        .join(' ')
        .toLowerCase();
      if (!haystack.includes(q)) return false;
    }
    return true;
  });
}

export function groupTasksByColumn(
  tasks: readonly ExtendedProjectTask[],
): Record<TaskStatus, ExtendedProjectTask[]> {
  const grouped: Record<TaskStatus, ExtendedProjectTask[]> = {
    backlog: [],
    in_progress: [],
    review: [],
    done: [],
  };
  for (const task of tasks) {
    const bucket = grouped[task.status] ?? grouped.backlog;
    bucket.push(task);
  }
  const compare = (a: ExtendedProjectTask, b: ExtendedProjectTask): number => {
    const rankDiff = (PRIORITY_RANK[a.priority] ?? 9) - (PRIORITY_RANK[b.priority] ?? 9);
    if (rankDiff !== 0) return rankDiff;
    return (b.updatedAt || b.createdAt).localeCompare(a.updatedAt || a.createdAt);
  };
  grouped.backlog.sort(compare);
  grouped.in_progress.sort(compare);
  grouped.review.sort(compare);
  grouped.done.sort(compare);
  return grouped;
}

export function formatHeaderSub(
  workspaceName: string | undefined,
  tasks: readonly ExtendedProjectTask[],
): string {
  if (!workspaceName) {
    return 'Vereinheitlichte Aufgaben & Tickets mit KI-Erstell-Hilfe, Auto-Triage und 1-Klick-Fix';
  }
  const total = tasks.length;
  const active = tasks.filter((t) => t.status === 'in_progress').length;
  const done = tasks.filter((t) => t.status === 'done').length;
  return `${workspaceName} (${total} Tickets · ${active} in Arbeit · ${done} erledigt)`;
}

export function resolveGoalLabel(goalId: string, goals: readonly Goal[]): string {
  const found = goals.find((g) => g.id === goalId);
  if (!found) return goalId.slice(0, 8);
  return found.title.length > 26 ? `${found.title.slice(0, 25)}…` : found.title;
}

export function isTerminalOrTaskEvent(ev: BusEvent): boolean {
  const pipelineRun = ev.data?.['pipelineRun'] as { status?: string } | undefined;
  if (pipelineRun?.status) {
    const st = pipelineRun.status.toUpperCase();
    if (st === 'DONE' || st === 'FAILED' || st === 'ABORTED') {
      return true;
    }
  }
  if (ev.type === 'handoff' || ev.type === 'error') {
    return true;
  }
  if (ev.type === 'task') {
    if (ev.agentName === 'tasks' || ev.data?.['task']) {
      return true;
    }
    const status = String(ev.data?.['status'] ?? '').toUpperCase();
    if (
      status === 'DONE' ||
      status === 'COMPLETED' ||
      status === 'FAILED' ||
      status === 'CANCELED' ||
      status === 'ABORTED'
    ) {
      return true;
    }
  }
  return false;
}

export function hasTriageInfo(task: ExtendedProjectTask): boolean {
  return Boolean(
    task.triageSummary ||
      task.triageRootCause ||
      task.triageFixPlan ||
      task.triageError ||
      (task.triageAffectedFiles && task.triageAffectedFiles.length > 0),
  );
}

export function categoryLabel(category?: string): string {
  const key = (category || 'task').toLowerCase();
  return CATEGORY_LABELS[key] ?? category ?? 'Aufgabe';
}

export function categoryBadgeStatus(category?: string): ZBadgeStatus {
  switch ((category || 'task').toLowerCase()) {
    case 'bug':
    case 'incident':
      return 'danger';
    case 'feature':
      return 'info';
    case 'support':
      return 'warning';
    case 'chore':
    case 'task':
    default:
      return 'neutral';
  }
}

export function triageStatusLabel(status?: TaskTriageStatus): string {
  switch (status) {
    case 'running':
      return 'KI prüft…';
    case 'done':
      return 'KI-Befund bereit';
    case 'failed':
      return 'Triage-Fehler';
    case 'pending':
      return 'Triage ausstehend';
    default:
      return '';
  }
}

export function triageBadgeStatus(status?: TaskTriageStatus): ZBadgeStatus {
  switch (status) {
    case 'running':
      return 'info';
    case 'done':
      return 'success';
    case 'failed':
      return 'danger';
    case 'pending':
    default:
      return 'neutral';
  }
}

export function priorityLabel(priority: TaskPriority): string {
  return PRIORITY_LABELS[priority] ?? priority;
}

export function priorityBadgeStatus(priority: TaskPriority): ZBadgeStatus {
  switch (priority) {
    case 'critical':
      return 'danger';
    case 'high':
      return 'warning';
    case 'medium':
      return 'info';
    case 'low':
    default:
      return 'neutral';
  }
}

export function priorityCardClass(priority: TaskPriority): string {
  return `task-card task-card--${priority}`;
}

export function layerLabel(
  targetLayer: string | undefined,
  layers: readonly LayerConfig[],
): string {
  if (!targetLayer) return 'Gesamt-Projekt';
  const found = layers.find((l) => l.id === targetLayer);
  return found ? found.name : targetLayer;
}

export function safeExternalUrl(raw?: string): string {
  const trimmed = (raw ?? '').trim();
  return /^https?:\/\//i.test(trimmed) ? trimmed : '';
}

export function forgeIssueLabel(task: ExtendedProjectTask): string {
  const url = (task.forgeIssueUrl ?? '').trim();
  const provider = (task.forgeProvider ?? '').toLowerCase();
  const numMatch = url.match(/\/(?:issues|work_items)\/(\d+)/i);
  const issueNum = numMatch?.[1] ?? (task.githubIssue ? String(task.githubIssue) : '');
  let prefix = 'Forge Issue';
  if (provider === 'github' || /github\.com/i.test(url)) {
    prefix = 'GitHub';
  } else if (provider === 'gitlab' || /gitlab/i.test(url)) {
    prefix = 'GitLab';
  }
  return issueNum ? `${prefix} #${issueNum}` : prefix;
}

export function prBadgeLabel(url: string, index: number): string {
  const match = url.match(/\/(?:pull|merge_requests)\/(\d+)/i);
  if (match?.[1]) {
    return url.includes('merge_requests') ? `MR !${match[1]}` : `PR #${match[1]}`;
  }
  return `PR ${index + 1}`;
}

export function inferForgeProvider(url: string, fallback?: string): string {
  if (!url) return '';
  if (/github\.com/i.test(url)) return 'github';
  if (/gitlab/i.test(url)) return 'gitlab';
  return fallback ?? '';
}

export function splitCSV(raw: string): string[] {
  return raw
    .split(',')
    .map((s) => s.trim())
    .filter((s) => s.length > 0);
}

export function extractErrorMessage(err: unknown, fallback: string): string {
  const msg = (err as { error?: { error?: string } })?.error?.error;
  return msg || fallback;
}
