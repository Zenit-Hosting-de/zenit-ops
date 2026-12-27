import { ZBadgeStatus } from 'zenit-ui';
import {
  AutopilotConfig,
  Goal,
  GoalDecomposeMode,
  GoalStatus,
} from '../../core/autopilot.models';
import {
  BusEvent,
  LayerConfig,
  ProjectTask,
  TaskCategory,
  TaskPriority,
  TaskStatus,
  TaskTriageStatus,
} from '../../core/models';

export const DEFAULT_AUTOPILOT_CONFIG: AutopilotConfig = {
  enabled: false,
  maxConcurrentPipelines: 1,
  autoCreatePRs: true,
  autoPRDraft: false,
  autoMergeToDevelop: false,
  autoMergeTargetBranch: 'develop',
  protectedBranches: [],
  useWorktrees: true,
  enableVerifier: true,
  maxVerifierFixLoops: 1,
  autoPlan: true,
  pauseOnFailure: false,
};

export const GOAL_STATUS_LABELS: Record<GoalStatus, string> = {
  draft: 'Entwurf',
  active: 'Aktiv',
  paused: 'Pausiert',
  completed: 'Abgeschlossen',
  failed: 'Fehlgeschlagen',
};

export const TASK_STATUS_LABELS: Record<TaskStatus, string> = {
  backlog: 'Backlog',
  in_progress: 'In Arbeit',
  review: 'Review',
  done: 'Erledigt',
};

export const PRIORITY_LABELS: Record<TaskPriority, string> = {
  critical: 'Kritisch',
  high: 'Hoch',
  medium: 'Mittel',
  low: 'Niedrig',
};

export const GOAL_TICKET_CATEGORY_OPTIONS: readonly { value: TaskCategory; label: string }[] = [
  { value: 'task', label: 'Aufgabe' },
  { value: 'bug', label: 'Bug' },
  { value: 'feature', label: 'Feature' },
  { value: 'incident', label: 'Incident' },
  { value: 'chore', label: 'Chore' },
];

export const CATEGORY_LABELS: Record<string, string> = {
  task: 'Aufgabe',
  bug: 'Bug',
  incident: 'Incident',
  feature: 'Feature',
  chore: 'Chore',
  support: 'Support',
};

export type GoalStatusFilterValue = 'all' | 'active' | 'draft' | 'paused' | 'completed';

export interface GoalStatusFilterChip {
  value: GoalStatusFilterValue;
  label: string;
}

export interface ParsedBulkTicket {
  title: string;
  targetLayer?: string;
}

export interface GoalProgressSummary {
  done: number;
  total: number;
  inProgress: number;
  percent: number;
}

export interface GoalCreateDraft {
  title: string;
  description: string;
  priority: TaskPriority;
  targetReleaseTag: string;
  autoDecompose: GoalDecomposeMode;
  autoStart: boolean;
  autoCreatePRs: boolean;
  autoMergeToDevelop: boolean;
  autoMergeTargetBranch: string;
  protectedBranches: string;
}

export interface InlineTicketDraft {
  title: string;
  category: TaskCategory;
  targetLayer: string;
  dependsOn: string;
  autoTriage: boolean;
}

export const GOAL_STATUS_FILTER_CHIPS: readonly GoalStatusFilterChip[] = [
  { value: 'all', label: 'Alle' },
  { value: 'active', label: 'Aktiv' },
  { value: 'draft', label: 'Entwurf' },
  { value: 'paused', label: 'Pausiert' },
  { value: 'completed', label: 'Abgeschlossen' },
];

export function createDefaultGoalDraft(): GoalCreateDraft {
  return {
    title: '',
    description: '',
    priority: 'high',
    targetReleaseTag: '',
    autoDecompose: 'instant',
    autoStart: true,
    autoCreatePRs: true,
    autoMergeToDevelop: false,
    autoMergeTargetBranch: 'develop',
    protectedBranches: '',
  };
}

export function createDefaultInlineTicketDraft(): InlineTicketDraft {
  return {
    title: '',
    category: 'task',
    targetLayer: '',
    dependsOn: '',
    autoTriage: false,
  };
}

export function isRelevantGoalEvent(ev: BusEvent): boolean {
  if (ev.type === 'task' || ev.type === 'handoff' || ev.type === 'error') {
    return true;
  }
  if (ev.data?.['pipelineRun'] || ev.data?.['autopilot'] || ev.data?.['goal']) {
    return true;
  }
  return false;
}

export function formatProtectedBranches(list?: readonly string[]): string {
  return (list ?? []).join(', ');
}

export function parseProtectedBranches(raw: string): string[] {
  return raw
    .split(',')
    .map((item) => item.trim())
    .filter((item) => item.length > 0);
}

export function parseBulkTicketLines(
  raw: string,
  layers: readonly LayerConfig[],
): ParsedBulkTicket[] {
  const result: ParsedBulkTicket[] = [];
  for (const rawLine of raw.split(/\r?\n/)) {
    const cleaned = rawLine.trim().replace(/^[-*•]\s+/, '').trim();
    if (!cleaned) continue;

    const prefixMatch = cleaned.match(/^\[([^\]]+)\]\s*(.*)$/);
    if (prefixMatch) {
      const layerToken = prefixMatch[1].trim();
      const title = prefixMatch[2].trim();
      if (!title) continue;
      const lower = layerToken.toLowerCase();
      const matchedLayer = layers.find(
        (l) =>
          l.id.toLowerCase() === lower ||
          l.name.toLowerCase() === lower ||
          (l.role && l.role.toLowerCase() === lower),
      );
      result.push({
        title,
        targetLayer: matchedLayer?.id ?? (layerToken || undefined),
      });
    } else {
      result.push({ title: cleaned });
    }
  }
  return result;
}

export function formatBulkImportSummary(count: number): string {
  if (count === 0) {
    return 'Mehrere Zeilen einfügen · optional [layer] Prefix';
  }
  return count === 1 ? '1 Ticket bereit zum Anlegen' : `${count} Tickets bereit zum Anlegen`;
}

export function formatConfigSummary(cfg: AutopilotConfig): string {
  const parts: string[] = [
    `Max ${cfg.maxConcurrentPipelines || 1} parallel`,
    cfg.useWorktrees ? 'Worktrees' : 'Kein Worktree',
    cfg.enableVerifier ? `Verifier (${cfg.maxVerifierFixLoops ?? 0} Fix-Loops)` : 'Ohne Verifier',
    cfg.autoCreatePRs ? (cfg.autoPRDraft ? 'Auto-Draft-PRs' : 'Auto-PRs') : 'Keine Auto-PRs',
  ];
  if (cfg.autoMergeToDevelop) {
    parts.push(`Auto-Merge → ${cfg.autoMergeTargetBranch?.trim() || 'develop'}`);
  }
  return parts.join(' · ');
}

export function formatHeaderSub(
  workspaceName: string | undefined,
  autopilotEnabled: boolean,
  activeGoalsCount: number,
  queuedTasks: number,
): string {
  if (!workspaceName) {
    return 'High-Level Ziele in Multi-Repo-Tickets zerlegen und per Autopilot automatisch ausführen lassen';
  }
  const mode = autopilotEnabled ? 'Autopilot AN' : 'Autopilot AUS';
  return `${workspaceName} · ${mode} · ${activeGoalsCount} aktive Goals · ${queuedTasks} wartende Tickets`;
}

export function filterGoalsByStatus(
  goals: readonly Goal[],
  filter: GoalStatusFilterValue,
): Goal[] {
  if (filter === 'all') return [...goals];
  return goals.filter((g) => g.status === filter);
}

export function countGoalsForFilter(
  goals: readonly Goal[],
  filter: GoalStatusFilterValue,
): number {
  if (filter === 'all') return goals.length;
  return goals.filter((g) => g.status === filter).length;
}

export function sortExecutionOrder(tasks: readonly ProjectTask[]): ProjectTask[] {
  if (tasks.length <= 1) return [...tasks];
  const byId = new Map(tasks.map((t) => [t.id, t]));
  const visited = new Set<string>();
  const result: ProjectTask[] = [];

  const visit = (t: ProjectTask, stack: Set<string>): void => {
    if (visited.has(t.id)) return;
    if (stack.has(t.id)) return;
    stack.add(t.id);
    for (const depId of t.dependsOn ?? []) {
      const dep = byId.get(depId);
      if (dep) visit(dep, stack);
    }
    stack.delete(t.id);
    visited.add(t.id);
    result.push(t);
  };

  const sortedBase = [...tasks].sort((a, b) => a.createdAt.localeCompare(b.createdAt));
  for (const t of sortedBase) {
    visit(t, new Set<string>());
  }
  return result;
}

export function tasksForGoal(goal: Goal, allTasks: readonly ProjectTask[]): ProjectTask[] {
  const fromAll = allTasks.filter((t) => t.goalId === goal.id);
  const list = fromAll.length > 0 ? fromAll : (goal.tasks ?? []);
  return sortExecutionOrder(list);
}

export function computeGoalProgress(
  goal: Goal,
  tasks: readonly ProjectTask[],
): GoalProgressSummary {
  if (tasks.length > 0) {
    const total = tasks.length;
    const done = tasks.filter((t) => t.status === 'done').length;
    const inProgress = tasks.filter((t) => t.status === 'in_progress').length;
    const percent = Math.round((done / total) * 100);
    return { done, total, inProgress, percent };
  }
  const p = goal.progress;
  if (p) {
    const total = p.totalTasks ?? 0;
    const done = p.completedTasks ?? 0;
    const percent = total > 0 ? Math.round(p.percent ?? (done / total) * 100) : 0;
    return { done, total, inProgress: p.inProgressTasks ?? 0, percent };
  }
  return { done: 0, total: 0, inProgress: 0, percent: 0 };
}

export function goalStatusLabel(status: GoalStatus): string {
  return GOAL_STATUS_LABELS[status] ?? status;
}

export function goalStatusBadge(status: GoalStatus): ZBadgeStatus {
  switch (status) {
    case 'active':
      return 'info';
    case 'completed':
      return 'success';
    case 'paused':
      return 'warning';
    case 'failed':
      return 'danger';
    default:
      return 'neutral';
  }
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

export function taskStatusLabel(status: TaskStatus): string {
  return TASK_STATUS_LABELS[status] ?? status;
}

export function taskStatusBadge(status: TaskStatus): ZBadgeStatus {
  switch (status) {
    case 'done':
      return 'success';
    case 'in_progress':
      return 'info';
    case 'review':
      return 'warning';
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
    default:
      return 'neutral';
  }
}

export function layerLabel(layerId: string | undefined, layers: readonly LayerConfig[]): string {
  if (!layerId) return 'Gesamt-Projekt';
  const found = layers.find((l) => l.id === layerId);
  return found ? found.name : layerId;
}

export function resolveTaskLabel(depId: string, tasks: readonly ProjectTask[]): string {
  const found = tasks.find((t) => t.id === depId);
  if (!found) return depId.slice(0, 8);
  return found.title.length > 26 ? `${found.title.slice(0, 25)}…` : found.title;
}

export function safeExternalUrl(url: string | undefined): string | null {
  if (!url) return null;
  const trimmed = url.trim();
  if (/^https?:\/\//i.test(trimmed)) return trimmed;
  return null;
}

export function prBadgeLabel(url: string, idx: number): string {
  const match = url.match(/\/(?:pull|merge_requests)\/(\d+)/i);
  if (match) {
    return url.includes('merge_requests') ? `MR !${match[1]}` : `PR #${match[1]}`;
  }
  return `PR #${idx + 1}`;
}
