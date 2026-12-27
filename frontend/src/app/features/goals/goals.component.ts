import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZEmptyAction,
  ZEmptyState,
  ZIcon,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { AutopilotApiService } from '../../core/autopilot-api.service';
import { AutopilotConfig, Goal } from '../../core/autopilot.models';
import { ProjectTask, TaskPriority } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import { AutopilotBannerComponent } from './autopilot-banner.component';
import { GoalCardComponent } from './goal-card.component';
import { GoalIntakePanelComponent } from './goal-intake-panel.component';
import {
  DEFAULT_AUTOPILOT_CONFIG,
  GOAL_STATUS_FILTER_CHIPS,
  GoalCreateDraft,
  GoalStatusFilterValue,
  InlineTicketDraft,
  countGoalsForFilter,
  createDefaultGoalDraft,
  createDefaultInlineTicketDraft,
  filterGoalsByStatus,
  formatHeaderSub,
  isRelevantGoalEvent,
  parseBulkTicketLines,
  parseProtectedBranches,
  tasksForGoal as getTasksForGoal,
} from './goals-ui.util';

@Component({
  selector: 'app-goals',
  standalone: true,
  imports: [
    RouterLink,
    ZAlert,
    ZBadge,
    ZButton,
    ZEmptyAction,
    ZEmptyState,
    ZIcon,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    AutopilotBannerComponent,
    GoalIntakePanelComponent,
    GoalCardComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './goals.component.html',
  styleUrl: './goals.component.css',
})
export class GoalsComponent {
  readonly state = inject(WorkstationStateService);
  private readonly autopilotApi = inject(AutopilotApiService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);

  readonly goalStatusFilterChips = GOAL_STATUS_FILTER_CHIPS;

  private readonly workspaceId = computed(() => this.state.selectedWorkspaceIdResolved());

  readonly loading = signal(false);
  readonly loadError = signal('');
  readonly savingConfig = signal(false);
  readonly ticking = signal(false);
  readonly creatingGoal = signal(false);
  readonly showCreateGoal = signal(false);
  readonly showAutopilotConfig = signal(false);
  readonly busyGoalId = signal('');
  readonly statusFilter = signal<GoalStatusFilterValue>('all');
  readonly confirmDeleteGoalId = signal('');

  // Bulk Ticket Intake state
  readonly bulkTicketsText = signal('');
  readonly bulkGoalId = signal('');
  readonly bulkPriority = signal<TaskPriority>('medium');
  readonly importingBulk = signal(false);

  readonly autopilot = signal<AutopilotConfig>({ ...DEFAULT_AUTOPILOT_CONFIG });
  readonly goals = signal<Goal[]>([]);
  readonly allTasks = signal<ProjectTask[]>([]);
  readonly activeRuns = signal(0);
  readonly queuedTasks = signal(0);
  readonly lastTickMessage = signal('');

  // New Goal intake draft
  readonly goalDraft = signal<GoalCreateDraft>(createDefaultGoalDraft());

  // Inline "+ Ticket hinzufügen" state
  readonly addingTicketGoalId = signal('');
  readonly savingInlineTicket = signal(false);
  readonly triagingTaskId = signal('');
  readonly fixingTaskId = signal('');
  readonly inlineTicketDraft = signal<InlineTicketDraft>(createDefaultInlineTicketDraft());

  readonly activeGoalsCount = computed(
    () => this.goals().filter((g) => g.status === 'active').length,
  );

  readonly isCreateGoalOpen = computed(
    () => this.showCreateGoal() || (!this.loading() && this.goals().length === 0),
  );

  readonly filteredGoals = computed<Goal[]>(() =>
    filterGoalsByStatus(this.goals(), this.statusFilter()),
  );

  readonly lastActionMessage = computed(
    () => this.lastTickMessage() || this.autopilot().lastAction || '',
  );

  readonly headerSub = computed(() =>
    formatHeaderSub(
      this.state.selectedWorkspace()?.name,
      this.autopilot().enabled,
      this.activeGoalsCount(),
      this.queuedTasks(),
    ),
  );

  private loadSeq = 0;
  private lastWorkspaceId: string | null = null;
  private lastEventWorkspaceId = '';
  private lastSeenEventId = '';
  private eventReloadTimer: ReturnType<typeof setTimeout> | null = null;

  constructor() {
    this.destroyRef.onDestroy(() => {
      this.cancelEventReloadTimer();
    });

    effect(() => {
      const wsId = this.workspaceId();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      untracked(() => {
        this.onWorkspaceChanged(wsId);
      });
    });

    effect(() => {
      const wsId = this.workspaceId();
      const events = this.state.activeEvents();
      if (!wsId) {
        this.lastEventWorkspaceId = '';
        this.lastSeenEventId = '';
        return;
      }
      const latest = events.length > 0 ? events[events.length - 1] : null;
      if (wsId !== this.lastEventWorkspaceId) {
        this.lastEventWorkspaceId = wsId;
        this.lastSeenEventId = latest?.id ?? '';
        return;
      }
      if (!latest || latest.id === this.lastSeenEventId) return;
      const prevIdx = this.lastSeenEventId
        ? events.findIndex((e) => e.id === this.lastSeenEventId)
        : -1;
      const fresh = prevIdx >= 0 ? events.slice(prevIdx + 1) : [latest];
      this.lastSeenEventId = latest.id;

      if (fresh.some((ev) => isRelevantGoalEvent(ev))) {
        untracked(() => {
          this.scheduleEventReload(wsId);
        });
      }
    });
  }

  toggleCreateGoal(): void {
    if (this.goals().length === 0) {
      this.showCreateGoal.set(true);
      return;
    }
    this.showCreateGoal.update((open) => !open);
  }

  patchGoalDraft(patch: Partial<GoalCreateDraft>): void {
    this.goalDraft.update((draft) => ({ ...draft, ...patch }));
  }

  patchInlineTicketDraft(patch: Partial<InlineTicketDraft>): void {
    this.inlineTicketDraft.update((draft) => ({ ...draft, ...patch }));
  }

  private onWorkspaceChanged(wsId: string): void {
    this.cancelEventReloadTimer();
    this.showCreateGoal.set(false);
    this.showAutopilotConfig.set(false);
    this.addingTicketGoalId.set('');
    this.confirmDeleteGoalId.set('');
    this.statusFilter.set('all');
    this.bulkTicketsText.set('');
    this.bulkGoalId.set('');
    this.loadError.set('');
    this.lastTickMessage.set('');
    if (!wsId) {
      this.loadSeq++;
      this.goals.set([]);
      this.allTasks.set([]);
      this.activeRuns.set(0);
      this.queuedTasks.set(0);
      this.autopilot.set({ ...DEFAULT_AUTOPILOT_CONFIG });
      return;
    }
    void this.loadAll(wsId);
  }

  private cancelEventReloadTimer(): void {
    if (this.eventReloadTimer !== null) {
      clearTimeout(this.eventReloadTimer);
      this.eventReloadTimer = null;
    }
  }

  private scheduleEventReload(wsId: string): void {
    this.cancelEventReloadTimer();
    this.eventReloadTimer = setTimeout(() => {
      this.eventReloadTimer = null;
      if (this.workspaceId() === wsId) {
        void this.loadAll(wsId, true);
      }
    }, 550);
  }

  async loadAll(explicitWorkspaceId?: string, silent = false): Promise<void> {
    const wsId = explicitWorkspaceId ?? this.workspaceId();
    if (!wsId) return;
    const seq = ++this.loadSeq;
    if (!silent) {
      this.loading.set(true);
      this.loadError.set('');
    }
    try {
      const [snapshot, tasksRes] = await Promise.all([
        this.autopilotApi.getAutopilot(wsId),
        this.api.listTasks(wsId).catch(() => ({ tasks: [] as ProjectTask[] })),
      ]);
      if (seq !== this.loadSeq) return;
      this.autopilot.set({ ...DEFAULT_AUTOPILOT_CONFIG, ...(snapshot.autopilot ?? {}) });
      this.goals.set(snapshot.goals ?? []);
      this.activeRuns.set(snapshot.activeRuns ?? 0);
      this.queuedTasks.set(snapshot.queuedTasks ?? 0);
      this.allTasks.set(tasksRes.tasks ?? []);
    } catch (err) {
      if (seq !== this.loadSeq) return;
      if (!silent) {
        this.loadError.set(extractError(err, 'Autopilot-Status konnte nicht geladen werden.'));
      }
    } finally {
      if (seq === this.loadSeq && !silent) {
        this.loading.set(false);
      }
    }
  }

  async toggleAutopilot(enabled: boolean): Promise<void> {
    await this.updateAutopilotPatch({ enabled });
  }

  async updateAutopilotPatch(patch: Partial<AutopilotConfig>): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.savingConfig()) return;
    this.savingConfig.set(true);
    try {
      const res = await this.autopilotApi.updateAutopilot(wsId, patch);
      this.autopilot.set({ ...DEFAULT_AUTOPILOT_CONFIG, ...(res.autopilot ?? {}) });
      if (patch.enabled !== undefined) {
        this.toast.success(patch.enabled ? 'Autopilot aktiviert.' : 'Autopilot pausiert.');
      } else {
        this.toast.success('Autopilot-Konfiguration gespeichert.');
      }
    } catch (err) {
      this.toast.error(extractError(err, 'Autopilot-Konfiguration konnte nicht gespeichert werden.'));
    } finally {
      this.savingConfig.set(false);
    }
  }

  async runTick(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.ticking()) return;
    this.ticking.set(true);
    try {
      const res = await this.autopilotApi.tickAutopilot(wsId);
      this.activeRuns.set(res.activeRuns ?? this.activeRuns());
      this.queuedTasks.set(res.queuedTasks ?? this.queuedTasks());
      this.lastTickMessage.set(res.message || 'Tick ausgeführt.');
      if ((res.started?.length ?? 0) > 0) {
        this.toast.success(
          res.message || `${res.started.length} Pipeline(s) vom Autopilot gestartet.`,
        );
      } else {
        this.toast.show(res.message || 'Tick abgeschlossen — keine neuen Läufe gestartet.', {
          status: 'info',
        });
      }
      await this.loadAll(wsId, true);
    } catch (err) {
      this.toast.error(extractError(err, 'Autopilot-Tick fehlgeschlagen.'));
    } finally {
      this.ticking.set(false);
    }
  }

  async createGoal(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.creatingGoal()) return;
    const draft = this.goalDraft();
    const title = draft.title.trim();
    if (!title) {
      this.toast.error('Bitte einen Goal-Titel angeben.');
      return;
    }

    this.creatingGoal.set(true);
    try {
      const cfg = this.autopilot();
      const res = await this.autopilotApi.createGoal(wsId, {
        title,
        description: draft.description.trim() || undefined,
        priority: draft.priority,
        targetReleaseTag: draft.targetReleaseTag.trim() || undefined,
        autoDecompose: draft.autoDecompose,
        autoStart: draft.autoStart,
        autoCreatePRs: draft.autoCreatePRs,
        autoPRDraft: cfg.autoPRDraft,
        autoMergeToDevelop: draft.autoMergeToDevelop,
        autoMergeTargetBranch:
          draft.autoMergeTargetBranch.trim() || cfg.autoMergeTargetBranch || 'develop',
        protectedBranches: draft.protectedBranches.trim()
          ? parseProtectedBranches(draft.protectedBranches)
          : cfg.protectedBranches,
        useWorktrees: cfg.useWorktrees,
        enableVerifier: cfg.enableVerifier,
        maxVerifierFixLoops: cfg.maxVerifierFixLoops,
        autoPlan: cfg.autoPlan,
        stopOnFailure: cfg.pauseOnFailure,
      });

      this.goalDraft.update((prev) => ({
        ...prev,
        title: '',
        description: '',
        targetReleaseTag: '',
      }));
      this.showCreateGoal.set(false);

      const createdCount = res.tasks?.length ?? 0;
      if (res.decomposeJobId) {
        this.toast.success(
          `Goal „${res.goal.title}“ erstellt — KI-Planer-Job (${res.decomposeJobId.slice(0, 8)}) gestartet.`,
        );
      } else if (createdCount > 0) {
        this.toast.success(
          `Goal „${res.goal.title}“ mit ${createdCount} Multi-Repo-Tickets erstellt.`,
        );
      } else {
        this.toast.success(`Goal „${res.goal.title}“ erstellt.`);
      }

      await this.loadAll(wsId, true);
    } catch (err) {
      this.toast.error(extractError(err, 'Goal konnte nicht erstellt werden.'));
    } finally {
      this.creatingGoal.set(false);
    }
  }

  async startGoal(goal: Goal): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.busyGoalId()) return;
    this.busyGoalId.set(goal.id);
    try {
      const res = await this.autopilotApi.startGoal(wsId, goal.id);
      if (res.tick?.message) {
        this.lastTickMessage.set(res.tick.message);
      }
      this.toast.success(`Goal „${goal.title}“ gestartet.`);
      await this.loadAll(wsId, true);
    } catch (err) {
      this.toast.error(extractError(err, 'Goal konnte nicht gestartet werden.'));
    } finally {
      this.busyGoalId.set('');
    }
  }

  async pauseGoal(goal: Goal): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.busyGoalId()) return;
    this.busyGoalId.set(goal.id);
    try {
      await this.autopilotApi.pauseGoal(wsId, goal.id);
      this.toast.show(`Goal „${goal.title}“ pausiert.`, { status: 'warning' });
      await this.loadAll(wsId, true);
    } catch (err) {
      this.toast.error(extractError(err, 'Goal konnte nicht pausiert werden.'));
    } finally {
      this.busyGoalId.set('');
    }
  }

  async decomposeGoal(goal: Goal): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.busyGoalId()) return;
    this.busyGoalId.set(goal.id);
    try {
      const res = await this.autopilotApi.decomposeGoal(wsId, goal.id, 'instant');
      const count = res.tasks?.length ?? 0;
      this.toast.success(
        count > 0
          ? `Goal „${goal.title}“ in ${count} Tickets zerlegt.`
          : `Zerlegung für „${goal.title}“ abgeschlossen.`,
      );
      await this.loadAll(wsId, true);
    } catch (err) {
      this.toast.error(extractError(err, 'Goal konnte nicht zerlegt werden.'));
    } finally {
      this.busyGoalId.set('');
    }
  }

  goalCountForFilter(filter: GoalStatusFilterValue): number {
    return countGoalsForFilter(this.goals(), filter);
  }

  requestDeleteGoal(goal: Goal): void {
    if (this.busyGoalId()) return;
    if (this.confirmDeleteGoalId() === goal.id) {
      this.confirmDeleteGoalId.set('');
      return;
    }
    this.confirmDeleteGoalId.set(goal.id);
  }

  cancelDeleteGoal(): void {
    this.confirmDeleteGoalId.set('');
  }

  async confirmDeleteGoal(goal: Goal, deleteTasks: boolean): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.busyGoalId()) return;

    this.busyGoalId.set(goal.id);
    try {
      await this.autopilotApi.deleteGoal(wsId, goal.id, deleteTasks);
      this.confirmDeleteGoalId.set('');
      this.toast.show(
        deleteTasks
          ? `Goal „${goal.title}“ inkl. verknüpfter Tickets gelöscht.`
          : `Goal „${goal.title}“ gelöscht (Tickets im Task-Board erhalten).`,
        { status: 'warning' },
      );
      await this.loadAll(wsId, true);
    } catch (err) {
      this.toast.error(extractError(err, 'Goal konnte nicht gelöscht werden.'));
    } finally {
      this.busyGoalId.set('');
    }
  }

  async importBulkTickets(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.importingBulk()) return;
    const layers = this.state.selectedWorkspace()?.layers ?? [];
    const entries = parseBulkTicketLines(this.bulkTicketsText(), layers);
    if (entries.length === 0) {
      this.toast.error('Bitte mindestens eine Ticket-Zeile eingeben.');
      return;
    }

    const goalId = this.bulkGoalId() || undefined;
    const targetGoal = goalId ? this.goals().find((g) => g.id === goalId) : undefined;
    const priority = this.bulkPriority();

    this.importingBulk.set(true);
    let createdCount = 0;
    const failedLines: string[] = [];

    try {
      for (const entry of entries) {
        try {
          await this.api.createTask(wsId, {
            title: entry.title,
            priority,
            status: 'backlog',
            targetLayer: entry.targetLayer,
            goalId,
            releaseTag: targetGoal?.targetReleaseTag || undefined,
          });
          createdCount++;
        } catch {
          failedLines.push(entry.targetLayer ? `[${entry.targetLayer}] ${entry.title}` : entry.title);
        }
      }

      if (failedLines.length === 0) {
        this.bulkTicketsText.set('');
        this.toast.success(
          createdCount === 1
            ? '1 Ticket erfolgreich angelegt.'
            : `${createdCount} Tickets erfolgreich angelegt.`,
        );
      } else if (createdCount > 0) {
        this.bulkTicketsText.set(failedLines.join('\n'));
        this.toast.show(
          `${createdCount} Ticket(s) angelegt, ${failedLines.length} fehlgeschlagen.`,
          { status: 'warning' },
        );
      } else {
        this.toast.error('Tickets konnten nicht angelegt werden.');
      }

      if (createdCount > 0) {
        await this.loadAll(wsId, true);
      }
    } finally {
      this.importingBulk.set(false);
    }
  }

  toggleInlineTicketForm(goalId: string): void {
    if (this.addingTicketGoalId() === goalId) {
      this.cancelInlineTicketForm();
      return;
    }
    this.addingTicketGoalId.set(goalId);
    this.inlineTicketDraft.set(createDefaultInlineTicketDraft());
  }

  cancelInlineTicketForm(): void {
    this.addingTicketGoalId.set('');
    this.inlineTicketDraft.set(createDefaultInlineTicketDraft());
  }

  async submitInlineTicket(goal: Goal): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.savingInlineTicket()) return;
    const draft = this.inlineTicketDraft();
    const title = draft.title.trim();
    if (!title) {
      this.toast.error('Bitte einen Ticket-Titel angeben.');
      return;
    }

    this.savingInlineTicket.set(true);
    try {
      await this.api.createTask(wsId, {
        title,
        category: draft.category || 'task',
        autoTriage: draft.autoTriage,
        priority: goal.priority || 'medium',
        status: 'backlog',
        targetLayer: draft.targetLayer || undefined,
        goalId: goal.id,
        dependsOn: draft.dependsOn ? [draft.dependsOn] : undefined,
        releaseTag: goal.targetReleaseTag || undefined,
      });
      this.toast.success(`Ticket „${title}“ zu Goal hinzugefügt.`);
      this.cancelInlineTicketForm();
      await this.loadAll(wsId, true);
    } catch (err) {
      this.toast.error(extractError(err, 'Ticket konnte nicht hinzugefügt werden.'));
    } finally {
      this.savingInlineTicket.set(false);
    }
  }

  async triageGoalTask(task: ProjectTask): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.triagingTaskId() === task.id || this.fixingTaskId() === task.id) return;

    this.triagingTaskId.set(task.id);
    try {
      const res = await this.api.triageTask(wsId, task.id);
      if (res.task) {
        this.allTasks.update((list) => list.map((t) => (t.id === res.task.id ? res.task : t)));
      }
      this.toast.success(`KI-Prüfung für „${task.title}“ gestartet.`);
    } catch (err) {
      this.toast.error(extractError(err, 'KI-Prüfung konnte nicht gestartet werden.'));
    } finally {
      this.triagingTaskId.set('');
    }
  }

  async fixGoalTask(task: ProjectTask): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.fixingTaskId() === task.id || this.triagingTaskId() === task.id) return;

    this.fixingTaskId.set(task.id);
    try {
      const cfg = this.autopilot();
      const res = await this.api.fixTask(wsId, task.id, {
        useWorktrees: cfg.useWorktrees,
        autoMergeToDevelop: cfg.autoMergeToDevelop,
        enableVerifier: cfg.enableVerifier,
      });
      if (res.task) {
        this.allTasks.update((list) => list.map((t) => (t.id === res.task.id ? res.task : t)));
      }
      if (res.run) {
        this.state.upsertPipelineRun(res.run);
        this.toast.success(`Fix-Pipeline für „${task.title}“ gestartet.`);
        void this.router.navigate(['/pipelines'], { queryParams: { runId: res.run.id } });
      } else {
        this.toast.success(`Fix für „${task.title}“ gestartet.`);
      }
    } catch (err) {
      this.toast.error(extractError(err, 'Fix-Pipeline konnte nicht gestartet werden.'));
    } finally {
      this.fixingTaskId.set('');
    }
  }

  tasksForGoal(goal: Goal): ProjectTask[] {
    return getTasksForGoal(goal, this.allTasks());
  }
}
