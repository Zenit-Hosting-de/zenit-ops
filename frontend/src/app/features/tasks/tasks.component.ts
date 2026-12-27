import { CdkDragDrop } from '@angular/cdk/drag-drop';
import { HttpClient } from '@angular/common/http';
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
import { firstValueFrom } from 'rxjs';
import {
  ZBadge,
  ZButton,
  ZDialog,
  ZEmptyAction,
  ZEmptyState,
  ZIcon,
  ZPageHeader,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { AutopilotApiService } from '../../core/autopilot-api.service';
import { Goal } from '../../core/autopilot.models';
import { LayerConfig, TaskStatus } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { TaskCreatePanelComponent } from './task-create-panel.component';
import { TaskEditPanelComponent } from './task-edit-panel.component';
import { TaskFilterBarComponent } from './task-filter-bar.component';
import { TaskKanbanBoardComponent } from './task-kanban-board.component';
import {
  CATEGORY_FILTER_CHIPS,
  CATEGORY_OPTIONS,
  CategoryFilterValue,
  ExtendedProjectTask,
  KANBAN_COLUMNS,
  PRIORITY_FILTER_CHIPS,
  PriorityFilterValue,
  TaskCreateDraft,
  TaskEditDraft,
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
  isTerminalOrTaskEvent,
  layerLabel,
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

@Component({
  selector: 'app-tasks',
  standalone: true,
  imports: [
    RouterLink,
    ZPageHeader,
    ZButton,
    ZBadge,
    ZEmptyState,
    ZEmptyAction,
    ZIcon,
    ZToggle,
    TaskCreatePanelComponent,
    TaskEditPanelComponent,
    TaskFilterBarComponent,
    TaskKanbanBoardComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './tasks.component.html',
  styleUrl: './tasks.component.css',
})
export class TasksComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly autopilotApi = inject(AutopilotApiService);
  private readonly http = inject(HttpClient);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);

  readonly columns = KANBAN_COLUMNS;
  readonly categoryOptions = CATEGORY_OPTIONS;
  readonly categoryFilterChips = CATEGORY_FILTER_CHIPS;
  readonly priorityFilterChips = PRIORITY_FILTER_CHIPS;

  readonly hasTriageInfo = hasTriageInfo;
  readonly categoryLabel = categoryLabel;
  readonly categoryBadgeStatus = categoryBadgeStatus;
  readonly triageStatusLabel = triageStatusLabel;
  readonly triageBadgeStatus = triageBadgeStatus;
  readonly priorityLabel = priorityLabel;
  readonly priorityBadgeStatus = priorityBadgeStatus;
  readonly priorityCardClass = priorityCardClass;
  readonly layerLabel = layerLabel;
  readonly safeExternalUrl = safeExternalUrl;
  readonly forgeIssueLabel = forgeIssueLabel;
  readonly prBadgeLabel = prBadgeLabel;

  private readonly workspaceId = computed(() => this.state.selectedWorkspaceIdResolved());

  readonly currentLayers = computed<LayerConfig[]>(
    () => this.state.selectedWorkspace()?.layers ?? [],
  );

  readonly tasks = signal<ExtendedProjectTask[]>([]);
  readonly goals = signal<Goal[]>([]);
  readonly autopilotEnabled = signal(false);
  readonly autopilotActiveRuns = signal(0);
  readonly autopilotQueuedTasks = signal(0);
  readonly togglingAutopilot = signal(false);
  readonly loading = signal(false);
  readonly creating = signal(false);
  readonly assisting = signal(false);
  readonly busyTaskId = signal<string>('');
  readonly launchingTaskId = signal<string>('');
  readonly launchMode = signal<'pipeline' | 'agent' | ''>('');
  readonly triagingTaskId = signal<string>('');
  readonly fixingTaskId = signal<string>('');

  // Collapsible create form, AI assist & board filter state
  readonly createFormOpen = signal(false);
  readonly createDraft = signal<TaskCreateDraft>(createEmptyCreateDraft());
  readonly assistHints = signal<string[]>([]);
  readonly assistAffectedFiles = signal<string[]>([]);
  readonly searchQuery = signal('');
  readonly categoryFilter = signal<CategoryFilterValue>('all');
  readonly priorityFilter = signal<PriorityFilterValue>('all');
  readonly layerFilter = signal('');

  // Full Task Edit mode state
  readonly editingTaskId = signal<string>('');
  readonly editDraft = signal<TaskEditDraft>(createEmptyEditDraft());
  readonly savingEdit = signal(false);
  readonly editingTask = computed<ExtendedProjectTask | null>(() => {
    const id = this.editingTaskId();
    if (!id) return null;
    return this.tasks().find((t) => t.id === id) ?? null;
  });

  readonly inProgressCount = computed(
    () => this.tasks().filter((t) => t.status === 'in_progress').length,
  );

  readonly hasActiveFilters = computed<boolean>(() =>
    hasActiveTaskFilters({
      searchQuery: this.searchQuery(),
      categoryFilter: this.categoryFilter(),
      priorityFilter: this.priorityFilter(),
      layerFilter: this.layerFilter(),
    }),
  );

  readonly filteredTasks = computed<ExtendedProjectTask[]>(() =>
    filterTasks(
      this.tasks(),
      {
        searchQuery: this.searchQuery(),
        categoryFilter: this.categoryFilter(),
        priorityFilter: this.priorityFilter(),
        layerFilter: this.layerFilter(),
      },
      this.currentLayers(),
    ),
  );

  readonly columnsTasks = computed<Record<TaskStatus, ExtendedProjectTask[]>>(() =>
    groupTasksByColumn(this.filteredTasks()),
  );

  readonly headerSub = computed(() =>
    formatHeaderSub(this.state.selectedWorkspace()?.name, this.tasks()),
  );

  private loadSeq = 0;
  private lastWorkspaceId: string | null = null;
  private lastEventWorkspaceId = '';
  private lastSeenEventId = '';
  private eventReloadTimer: ReturnType<typeof setTimeout> | null = null;
  private scrollTimer: ReturnType<typeof setTimeout> | null = null;

  constructor() {
    this.destroyRef.onDestroy(() => {
      this.cancelEventReloadTimer();
      this.cancelScrollTimer();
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
      if (!latest || latest.id === this.lastSeenEventId) {
        return;
      }
      const prevIdx = this.lastSeenEventId
        ? events.findIndex((e) => e.id === this.lastSeenEventId)
        : -1;
      const fresh = prevIdx >= 0 ? events.slice(prevIdx + 1) : [latest];
      this.lastSeenEventId = latest.id;

      if (fresh.some((ev) => isTerminalOrTaskEvent(ev))) {
        untracked(() => {
          this.scheduleEventReload(wsId);
        });
      }
    });
  }

  toggleCreateForm(): void {
    const next = !this.createFormOpen();
    this.createFormOpen.set(next);
    if (next) {
      this.cancelScrollTimer();
      this.scrollTimer = setTimeout(() => {
        this.scrollTimer = null;
        document
          .getElementById('task-create-panel')
          ?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
      }, 0);
    }
  }

  async generateAssistDraft(): Promise<void> {
    const wsId = this.workspaceId();
    const current = this.createDraft();
    const rawInput = current.assistInput.trim();
    if (!wsId || !rawInput || this.assisting()) return;

    this.assisting.set(true);
    try {
      const res = await this.api.assistTask(wsId, {
        rawInput,
        category: current.category !== 'task' ? current.category : undefined,
      });
      const draft = res?.draft;
      if (draft) {
        this.createDraft.update((prev) => applyAssistDraft(prev, draft));
        this.assistHints.set(draft.hints ?? []);
        this.assistAffectedFiles.set(draft.affectedFiles ?? []);
        this.toast.success('Vorschlag generiert — Felder können vor dem Anlegen angepasst werden.');
      }
    } catch (err: unknown) {
      this.toast.error(extractErrorMessage(err, 'Vorschlag konnte nicht generiert werden.'));
    } finally {
      this.assisting.set(false);
    }
  }

  goalLabel(goalId: string): string {
    return resolveGoalLabel(goalId, this.goals());
  }

  async toggleAutopilot(enabled: boolean): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.togglingAutopilot()) return;
    this.togglingAutopilot.set(true);
    try {
      const res = await this.autopilotApi.updateAutopilot(wsId, { enabled });
      this.autopilotEnabled.set(Boolean(res.autopilot?.enabled));
      this.toast.success(
        res.autopilot?.enabled ? 'Autopilot aktiviert.' : 'Autopilot pausiert.',
      );
    } catch {
      this.toast.error('Autopilot-Status konnte nicht geändert werden.');
    } finally {
      this.togglingAutopilot.set(false);
    }
  }

  clearFilters(): void {
    this.searchQuery.set('');
    this.categoryFilter.set('all');
    this.priorityFilter.set('all');
    this.layerFilter.set('');
  }

  onTextareaSubmit(ev: KeyboardEvent, action: 'create' | 'edit'): void {
    if (ev.key !== 'Enter' || !(ev.ctrlKey || ev.metaKey)) return;
    ev.preventDefault();
    if (action === 'create') {
      if (!this.creating()) void this.createTask();
    } else {
      if (!this.savingEdit()) void this.saveEdit();
    }
  }

  onTaskDrop(event: CdkDragDrop<TaskStatus, TaskStatus, ExtendedProjectTask>): void {
    const task = event.item.data;
    const targetStatus = event.container.data;
    if (!task || !targetStatus || task.status === targetStatus) return;
    void this.moveTask(task, targetStatus);
  }

  private patchEditDraft(patch: Partial<TaskEditDraft>): void {
    this.editDraft.update((prev) => ({ ...prev, ...patch }));
  }

  private onWorkspaceChanged(wsId: string): void {
    this.cancelEventReloadTimer();
    this.createDraft.update((prev) => resetCreateDraftOnWorkspaceChange(prev));
    this.assistHints.set([]);
    this.assistAffectedFiles.set([]);
    this.createFormOpen.set(false);
    this.clearFilters();
    this.editingTaskId.set('');
    if (!wsId) {
      this.loadSeq++;
      this.tasks.set([]);
      this.goals.set([]);
      this.autopilotEnabled.set(false);
      this.autopilotActiveRuns.set(0);
      this.autopilotQueuedTasks.set(0);
      this.loading.set(false);
      return;
    }
    void this.loadTasks(wsId);
  }

  private cancelEventReloadTimer(): void {
    if (this.eventReloadTimer !== null) {
      clearTimeout(this.eventReloadTimer);
      this.eventReloadTimer = null;
    }
  }

  private cancelScrollTimer(): void {
    if (this.scrollTimer !== null) {
      clearTimeout(this.scrollTimer);
      this.scrollTimer = null;
    }
  }

  private scheduleEventReload(wsId: string): void {
    this.cancelEventReloadTimer();
    this.eventReloadTimer = setTimeout(() => {
      this.eventReloadTimer = null;
      if (this.workspaceId() === wsId) {
        void this.loadTasks(wsId, true);
      }
    }, 450);
  }

  async loadTasks(explicitWorkspaceId?: string, silent = false): Promise<void> {
    const wsId = explicitWorkspaceId ?? this.workspaceId();
    if (!wsId) return;
    const seq = ++this.loadSeq;
    if (!silent) {
      this.loading.set(true);
    }
    try {
      const [res, apSnap] = await Promise.all([
        firstValueFrom(
          this.http.get<{ tasks: ExtendedProjectTask[] }>(
            `/api/workspaces/${encodeURIComponent(wsId)}/tasks`,
          ),
        ),
        this.autopilotApi.getAutopilot(wsId).catch(() => null),
      ]);
      if (seq !== this.loadSeq) return;
      this.tasks.set(res.tasks ?? []);
      if (apSnap) {
        this.autopilotEnabled.set(Boolean(apSnap.autopilot?.enabled));
        this.autopilotActiveRuns.set(apSnap.activeRuns ?? 0);
        this.autopilotQueuedTasks.set(apSnap.queuedTasks ?? 0);
        this.goals.set(apSnap.goals ?? []);
      }
    } catch {
      if (seq !== this.loadSeq) return;
      if (!silent) {
        this.toast.error('Tasks konnten nicht geladen werden.');
      }
    } finally {
      if (seq === this.loadSeq && !silent) {
        this.loading.set(false);
      }
    }
  }

  async createTask(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.creating()) return;
    const draft = this.createDraft();
    const title = draft.title.trim();
    if (!title) {
      this.toast.error('Bitte einen Titel angeben.');
      return;
    }

    this.creating.set(true);
    try {
      const created = (await this.api.createTask(wsId, {
        title,
        description: draft.description.trim() || undefined,
        category: draft.category || 'task',
        autoTriage: draft.autoTriage,
        priority: draft.priority,
        status: 'backlog',
        targetLayer: draft.targetLayer || undefined,
        tags: splitCSV(draft.tagsText),
        goalId: draft.goalId || undefined,
        dependsOn: draft.dependsOn ? [draft.dependsOn] : undefined,
      })) as ExtendedProjectTask;
      this.tasks.update((list) => [created, ...list]);
      this.createDraft.update((prev) => resetCreateDraftAfterSubmit(prev));
      this.assistHints.set([]);
      this.assistAffectedFiles.set([]);
      this.createFormOpen.set(false);
      this.toast.success(
        created.autoTriage
          ? `Ticket „${created.title}“ angelegt — KI-Auto-Triage gestartet.`
          : `Ticket „${created.title}“ im Backlog angelegt.`,
      );
    } catch (err: unknown) {
      this.toast.error(extractErrorMessage(err, 'Ticket konnte nicht angelegt werden.'));
    } finally {
      this.creating.set(false);
    }
  }

  startEdit(task: ExtendedProjectTask): void {
    this.editingTaskId.set(task.id);
    this.editDraft.set(taskToEditDraft(task));
    this.cancelScrollTimer();
    this.scrollTimer = setTimeout(() => {
      this.scrollTimer = null;
      document
        .getElementById('task-edit-panel')
        ?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    }, 0);
  }

  cancelEdit(): void {
    this.editingTaskId.set('');
  }

  async saveEdit(): Promise<void> {
    const wsId = this.workspaceId();
    const current = this.editingTask();
    if (!wsId || !current || this.savingEdit()) return;

    const draft = this.editDraft();
    const title = draft.title.trim();
    if (!title) {
      this.toast.error('Bitte einen Titel angeben.');
      return;
    }

    const forgeIssueUrl = draft.forgeIssueUrl.trim();
    if (forgeIssueUrl && !safeExternalUrl(forgeIssueUrl)) {
      this.toast.error('Der Forge-Issue-Link muss mit http:// oder https:// beginnen.');
      return;
    }

    const payload = buildTaskUpdatePayload(draft, current.forgeProvider);

    this.savingEdit.set(true);
    try {
      const updated = (await this.api.updateTask(wsId, current.id, payload)) as ExtendedProjectTask;
      this.tasks.update((list) => list.map((item) => (item.id === updated.id ? updated : item)));
      this.editingTaskId.set('');
      this.toast.success(`Ticket „${updated.title}“ gespeichert.`);
    } catch (err: unknown) {
      this.toast.error(extractErrorMessage(err, 'Ticket konnte nicht gespeichert werden.'));
    } finally {
      this.savingEdit.set(false);
    }
  }

  async toggleTaskAutoTriage(task: ExtendedProjectTask, enabled: boolean): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.busyTaskId() === task.id) return;

    const previous = Boolean(task.autoTriage);
    this.busyTaskId.set(task.id);
    this.tasks.update((list) =>
      list.map((item) => (item.id === task.id ? { ...item, autoTriage: enabled } : item)),
    );
    if (this.editingTaskId() === task.id) {
      this.patchEditDraft({ autoTriage: enabled });
    }

    try {
      const updated = (await this.api.updateTask(wsId, task.id, {
        autoTriage: enabled,
      })) as ExtendedProjectTask;
      this.tasks.update((list) => list.map((item) => (item.id === updated.id ? updated : item)));
      if (this.editingTaskId() === updated.id) {
        this.patchEditDraft({ autoTriage: Boolean(updated.autoTriage) });
      }
      this.toast.success(
        enabled
          ? `Auto-Triage für „${updated.title}“ aktiviert.`
          : `Auto-Triage für „${updated.title}“ deaktiviert.`,
      );
    } catch (err: unknown) {
      this.tasks.update((list) =>
        list.map((item) => (item.id === task.id ? { ...item, autoTriage: previous } : item)),
      );
      if (this.editingTaskId() === task.id) {
        this.patchEditDraft({ autoTriage: previous });
      }
      this.toast.error(
        extractErrorMessage(err, 'Auto-Triage konnte nicht aktualisiert werden.'),
      );
    } finally {
      this.busyTaskId.set('');
    }
  }

  async triageTask(task: ExtendedProjectTask): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.busyTaskId() === task.id) return;

    this.busyTaskId.set(task.id);
    this.triagingTaskId.set(task.id);
    try {
      const res = await this.api.triageTask(wsId, task.id);
      if (res.task) {
        const updated = res.task as ExtendedProjectTask;
        this.tasks.update((list) => list.map((item) => (item.id === updated.id ? updated : item)));
      }
      this.toast.success(`KI-Prüfung für „${task.title}“ gestartet.`);
    } catch (err: unknown) {
      this.toast.error(
        extractErrorMessage(err, 'KI-Prüfung konnte nicht gestartet werden.'),
      );
    } finally {
      this.busyTaskId.set('');
      this.triagingTaskId.set('');
    }
  }

  async fixTask(task: ExtendedProjectTask): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.busyTaskId() === task.id) return;

    this.busyTaskId.set(task.id);
    this.fixingTaskId.set(task.id);
    try {
      const res = await this.api.fixTask(wsId, task.id, {
        useWorktrees: true,
        enableVerifier: true,
      });
      if (res.task) {
        const updated = res.task as ExtendedProjectTask;
        this.tasks.update((list) => list.map((item) => (item.id === updated.id ? updated : item)));
        if (this.editingTaskId() === updated.id) {
          this.patchEditDraft({ status: updated.status });
        }
      }
      if (res.run) {
        this.state.upsertPipelineRun(res.run);
        this.toast.success(`Fix-Pipeline für „${task.title}“ gestartet.`);
        void this.router.navigate(['/pipelines'], { queryParams: { runId: res.run.id } });
      } else {
        this.toast.success(`Fix für „${task.title}“ gestartet.`);
      }
    } catch (err: unknown) {
      this.toast.error(
        extractErrorMessage(err, 'Fix-Pipeline konnte nicht gestartet werden.'),
      );
    } finally {
      this.busyTaskId.set('');
      this.fixingTaskId.set('');
    }
  }

  async moveTask(task: ExtendedProjectTask, status: TaskStatus): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || task.status === status || this.busyTaskId() === task.id) return;

    const previousStatus = task.status;
    this.busyTaskId.set(task.id);
    this.tasks.update((list) =>
      list.map((item) => (item.id === task.id ? { ...item, status } : item)),
    );
    if (this.editingTaskId() === task.id) {
      this.patchEditDraft({ status });
    }

    try {
      const updated = (await this.api.updateTask(wsId, task.id, { status })) as ExtendedProjectTask;
      this.tasks.update((list) => list.map((item) => (item.id === updated.id ? updated : item)));
      if (this.editingTaskId() === updated.id) {
        this.patchEditDraft({ status: updated.status });
      }
    } catch {
      this.tasks.update((list) =>
        list.map((item) => (item.id === task.id ? { ...item, status: previousStatus } : item)),
      );
      if (this.editingTaskId() === task.id) {
        this.patchEditDraft({ status: previousStatus });
      }
      this.toast.error('Task-Status konnte nicht aktualisiert werden.');
    } finally {
      this.busyTaskId.set('');
    }
  }

  async launchTask(task: ExtendedProjectTask, mode: 'pipeline' | 'agent'): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.busyTaskId.set(task.id);
    this.launchingTaskId.set(task.id);
    this.launchMode.set(mode);
    try {
      const res = await this.api.launchTask(wsId, task.id, {
        mode,
        layerId: task.targetLayer || undefined,
        useWorktrees: mode === 'pipeline' ? true : undefined,
      });
      if (res.task) {
        const updatedTask = res.task as ExtendedProjectTask;
        this.tasks.update((list) =>
          list.map((item) => (item.id === updatedTask.id ? updatedTask : item)),
        );
        if (this.editingTaskId() === updatedTask.id) {
          this.patchEditDraft({ status: updatedTask.status });
        }
      }
      if (res.run) {
        this.state.upsertPipelineRun(res.run);
        this.toast.success(`Pipeline für „${task.title}“ gestartet.`, {
          actionLabel: 'Pipeline öffnen',
          action: () => {
            void this.router.navigate(['/pipelines']);
          },
        });
      } else {
        void this.state.refreshWorkspaces();
        this.toast.success(`Task „${task.title}“ an Agent übergeben.`, {
          actionLabel: 'Mission Control',
          action: () => {
            void this.router.navigate(['/mission-control']);
          },
        });
      }
    } catch (err: unknown) {
      this.toast.error(
        extractErrorMessage(
          err,
          mode === 'pipeline'
            ? 'Pipeline konnte für diesen Task nicht gestartet werden.'
            : 'Task konnte nicht an den Agenten gesendet werden.',
        ),
      );
    } finally {
      this.busyTaskId.set('');
      this.launchingTaskId.set('');
      this.launchMode.set('');
    }
  }

  async deleteTask(task: ExtendedProjectTask): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.busyTaskId() === task.id) return;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: 'Task löschen?',
        body: `Der Task „${task.title}“ wird dauerhaft aus dem Board entfernt. Diese Aktion lässt sich nicht rückgängig machen.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.busyTaskId.set(task.id);
    try {
      await this.api.deleteTask(wsId, task.id);
      this.tasks.update((list) => list.filter((item) => item.id !== task.id));
      if (this.editingTaskId() === task.id) {
        this.editingTaskId.set('');
      }
      this.toast.show(`Task „${task.title}“ gelöscht.`);
    } catch {
      this.toast.error('Task konnte nicht gelöscht werden.');
    } finally {
      this.busyTaskId.set('');
    }
  }

  tasksForColumn(status: TaskStatus): ExtendedProjectTask[] {
    return this.columnsTasks()[status];
  }
}
