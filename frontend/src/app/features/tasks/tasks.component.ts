import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import {
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { LayerConfig, ProjectTask, TaskPriority, TaskStatus } from '../../core/models';

interface KanbanColumn {
  status: TaskStatus;
  label: string;
  badgeStatus: ZBadgeStatus;
}

const KANBAN_COLUMNS: readonly KanbanColumn[] = [
  { status: 'backlog', label: 'Backlog', badgeStatus: 'neutral' },
  { status: 'in_progress', label: 'In Arbeit', badgeStatus: 'info' },
  { status: 'review', label: 'Review', badgeStatus: 'warning' },
  { status: 'done', label: 'Erledigt', badgeStatus: 'success' },
];

const PRIORITY_LABELS: Record<TaskPriority, string> = {
  critical: 'Kritisch',
  high: 'Hoch',
  medium: 'Mittel',
  low: 'Niedrig',
};

const PRIORITY_RANK: Record<TaskPriority, number> = {
  critical: 0,
  high: 1,
  medium: 2,
  low: 3,
};

@Component({
  selector: 'app-tasks',
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZSelect,
    ZEmptyState,
    ZEmptyAction,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    `
      .task-board {
        display: grid;
        gap: var(--space-3);
        grid-template-columns: minmax(0, 1fr);
        align-items: start;
      }

      @media (min-width: 760px) {
        .task-board {
          grid-template-columns: repeat(2, minmax(0, 1fr));
        }
      }

      @media (min-width: 1200px) {
        .task-board {
          grid-template-columns: repeat(4, minmax(0, 1fr));
        }
      }

      .task-col {
        display: grid;
        gap: var(--space-3);
        padding: var(--space-3);
        background: var(--surface);
        border: 1px solid var(--border);
        border-radius: var(--radius-md);
        min-width: 0;
      }

      .task-col__head {
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
        padding-bottom: var(--space-2);
        border-bottom: 1px solid var(--border);
      }

      .task-col__list {
        display: grid;
        gap: var(--space-3);
        min-width: 0;
      }

      .task-card {
        display: grid;
        gap: var(--space-2);
        padding: var(--space-3);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        border-left: 3px solid var(--border-control);
        border-radius: var(--radius-sm);
        min-width: 0;
      }

      .task-card--critical {
        border-left-color: var(--danger);
      }

      .task-card--high {
        border-left-color: var(--warning);
      }

      .task-card--medium {
        border-left-color: var(--info);
      }

      .task-card--low {
        border-left-color: var(--border-control);
      }

      .task-card__head {
        display: flex;
        align-items: flex-start;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .task-card__title {
        word-break: break-word;
      }

      .task-card__desc {
        margin: 0;
        white-space: pre-wrap;
        word-break: break-word;
      }

      .task-card__section {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-1);
      }

      .task-card__actions {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
        padding-top: var(--space-2);
        border-top: 1px solid var(--border);
      }

      .task-run-link {
        color: var(--info);
        text-decoration: none;
      }

      .task-run-link:hover {
        text-decoration: underline;
      }
    `,
  ],
  template: `
    <z-page-header
      title="Task-Board &amp; Sprint-Queue"
      [sub]="headerSub()"
    >
      @if (state.selectedWorkspace()) {
        <button zBtn="ghost" size="sm" type="button" [loading]="loading()" (click)="loadTasks()">
          <z-icon name="refresh" size="sm" />
          Board aktualisieren
        </button>
      }
    </z-page-header>

    @if (!state.selectedWorkspace()) {
      <z-empty-state title="Kein Projekt ausgewählt">
        Wähle links ein Projekt aus oder richte ein neues Multi-Repo-Projekt ein, um Tasks im Kanban-Board zu planen und per 1-Klick an Agenten oder Pipelines zu übergeben.
        <a zBtn="primary" routerLink="/setup" zEmptyAction>Projekt einrichten</a>
      </z-empty-state>
    } @else {
      @let ws = state.selectedWorkspace()!;
      @let layers = ws.layers ?? [];

      <!-- Quick-Add Task Panel -->
      <z-panel title="Schnell-Task anlegen">
        <div class="z-cluster" zPanelActions>
          <z-badge status="neutral">{{ tasks().length }} Tasks gesamt</z-badge>
          @if (inProgressCount() > 0) {
            <z-badge status="info" [dot]="true">{{ inProgressCount() }} in Arbeit</z-badge>
          }
        </div>

        <form class="z-stack" (ngSubmit)="createTask()">
          <div class="ops-form-row">
            <z-field label="Titel" for="task-title">
              <input
                zInput
                id="task-title"
                name="newTitle"
                [(ngModel)]="newTitle"
                placeholder="z. B. Snapshot-Endpunkt im Backend & Frontend umsetzen"
              />
            </z-field>

            <z-field label="Priorität" for="task-priority">
              <z-select>
                <select id="task-priority" name="newPriority" [(ngModel)]="newPriority">
                  <option value="low">Niedrig</option>
                  <option value="medium">Mittel</option>
                  <option value="high">Hoch</option>
                  <option value="critical">Kritisch</option>
                </select>
              </z-select>
            </z-field>

            <z-field label="Ziel-Layer" for="task-layer">
              <z-select>
                <select id="task-layer" name="newTargetLayer" [(ngModel)]="newTargetLayer">
                  <option value="">Gesamt-Projekt</option>
                  @for (layer of layers; track layer.id) {
                    <option [value]="layer.id">
                      {{ layer.name }}{{ layer.role ? ' (' + layer.role + ')' : '' }}
                    </option>
                  }
                </select>
              </z-select>
            </z-field>

            <z-field label="Tags (kommagetrennt)" for="task-tags">
              <input
                zInput
                id="task-tags"
                name="newTags"
                [(ngModel)]="newTagsText"
                placeholder="api, frontend, sprint"
              />
            </z-field>
          </div>

          <z-field label="Beschreibung / Akzeptanzkriterien" for="task-desc">
            <textarea
              zInput
              id="task-desc"
              name="newDescription"
              rows="2"
              [(ngModel)]="newDescription"
              placeholder="Kurze Spezifikation — wird beim 1-Klick Start direkt als Prompt an Pipeline oder Agent übergeben..."
            ></textarea>
          </z-field>

          <div>
            <button zBtn="primary" size="sm" type="submit" [loading]="creating()">
              <z-icon name="add" size="sm" />
              Task anlegen
            </button>
          </div>
        </form>
      </z-panel>

      <!-- 4-Column Responsive Kanban Board -->
      <section class="task-board" aria-label="Kanban Task-Board">
        @for (col of columns; track col.status) {
          @let colTasks = tasksForColumn(col.status);
          <div class="task-col">
            <div class="task-col__head">
              <span class="title-sm">{{ col.label }}</span>
              <z-badge [status]="col.badgeStatus">{{ colTasks.length }}</z-badge>
            </div>

            @if (colTasks.length === 0) {
              <p class="caption z-subtle" style="margin: 0;">
                Keine Tasks in „{{ col.label }}“.
              </p>
            } @else {
              <div class="task-col__list">
                @for (task of colTasks; track task.id) {
                  <article class="task-card" [class]="priorityCardClass(task.priority)">
                    <div class="task-card__head">
                      <span class="title-sm task-card__title">{{ task.title }}</span>
                      <z-badge [status]="priorityBadgeStatus(task.priority)">
                        {{ priorityLabel(task.priority) }}
                      </z-badge>
                    </div>

                    @if (task.description) {
                      <p class="caption z-muted task-card__desc">{{ task.description }}</p>
                    }

                    <!-- Metadata: Target Layer, Tags, GitHub Issue, Pipeline Run Link -->
                    <div class="task-card__section">
                      <z-badge [status]="task.targetLayer ? 'info' : 'neutral'">
                        {{ layerLabel(task.targetLayer, layers) }}
                      </z-badge>

                      @if (task.githubIssue) {
                        <z-badge status="neutral">Issue #{{ task.githubIssue }}</z-badge>
                      }

                      @for (tag of task.tags; track tag) {
                        <z-badge status="neutral">{{ tag }}</z-badge>
                      }
                    </div>

                    @if (task.pipelineRunId || (task.prUrls && task.prUrls.length > 0)) {
                      <div class="task-card__section caption z-mono">
                        @if (task.pipelineRunId) {
                          <a class="task-run-link" routerLink="/pipelines">
                            Pipeline {{ task.pipelineRunId.slice(0, 8) }} ↗
                          </a>
                        }
                        @if (task.prUrls && task.prUrls.length > 0) {
                          @for (prUrl of task.prUrls; track prUrl; let prIdx = $index) {
                            <a
                              class="task-run-link"
                              [href]="prUrl"
                              target="_blank"
                              rel="noopener noreferrer"
                            >
                              PR {{ prIdx + 1 }} ↗
                            </a>
                          }
                        }
                      </div>
                    }

                    <!-- Quick Status Move Buttons -->
                    <div class="task-card__section">
                      @if (task.status === 'backlog') {
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [disabled]="busyTaskId() === task.id"
                          (click)="moveTask(task, 'in_progress')"
                        >
                          → In Arbeit
                        </button>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [disabled]="busyTaskId() === task.id"
                          (click)="moveTask(task, 'done')"
                        >
                          ✓ Erledigt
                        </button>
                      } @else if (task.status === 'in_progress') {
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [disabled]="busyTaskId() === task.id"
                          (click)="moveTask(task, 'backlog')"
                        >
                          ← Backlog
                        </button>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [disabled]="busyTaskId() === task.id"
                          (click)="moveTask(task, 'review')"
                        >
                          → Review
                        </button>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [disabled]="busyTaskId() === task.id"
                          (click)="moveTask(task, 'done')"
                        >
                          ✓ Erledigt
                        </button>
                      } @else if (task.status === 'review') {
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [disabled]="busyTaskId() === task.id"
                          (click)="moveTask(task, 'in_progress')"
                        >
                          ← In Arbeit
                        </button>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [disabled]="busyTaskId() === task.id"
                          (click)="moveTask(task, 'done')"
                        >
                          ✓ Erledigt
                        </button>
                      } @else {
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [disabled]="busyTaskId() === task.id"
                          (click)="moveTask(task, 'review')"
                        >
                          ← Review
                        </button>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [disabled]="busyTaskId() === task.id"
                          (click)="moveTask(task, 'backlog')"
                        >
                          ↺ Backlog
                        </button>
                      }
                    </div>

                    <!-- Launch & Delete Actions -->
                    <div class="task-card__actions">
                      @if (layers.length > 0) {
                        <button
                          zBtn="primary"
                          size="sm"
                          type="button"
                          [loading]="launchingTaskId() === task.id && launchMode() === 'pipeline'"
                          [disabled]="busyTaskId() === task.id"
                          (click)="launchTask(task, 'pipeline')"
                        >
                          <z-icon name="play_arrow" size="sm" />
                          Pipeline starten
                        </button>
                      }

                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        [loading]="launchingTaskId() === task.id && launchMode() === 'agent'"
                        [disabled]="busyTaskId() === task.id"
                        (click)="launchTask(task, 'agent')"
                      >
                        <z-icon name="send" size="sm" />
                        An Agent senden
                      </button>

                      <button
                        zBtn="danger"
                        size="sm"
                        type="button"
                        [disabled]="busyTaskId() === task.id"
                        (click)="deleteTask(task)"
                      >
                        <z-icon name="delete" size="sm" />
                        Löschen
                      </button>
                    </div>
                  </article>
                }
              </div>
            }
          </div>
        }
      </section>
    }
  `,
})
export class TasksComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  readonly columns = KANBAN_COLUMNS;

  private readonly workspaceId = computed(() => this.state.selectedWorkspace()?.id ?? '');

  readonly tasks = signal<ProjectTask[]>([]);
  readonly loading = signal(false);
  readonly creating = signal(false);
  readonly busyTaskId = signal<string>('');
  readonly launchingTaskId = signal<string>('');
  readonly launchMode = signal<'pipeline' | 'agent' | ''>('');

  readonly inProgressCount = computed(
    () => this.tasks().filter((t) => t.status === 'in_progress').length,
  );

  readonly headerSub = computed(() => {
    const ws = this.state.selectedWorkspace();
    if (!ws) {
      return 'Persistentes Projekt-Kanban mit 1-Klick-Übergabe an Multi-Repo-Pipelines oder einzelne Agenten';
    }
    const total = this.tasks().length;
    const active = this.inProgressCount();
    const done = this.tasks().filter((t) => t.status === 'done').length;
    return `Sprint-Queue für ${ws.name} (${total} Tasks · ${active} in Arbeit · ${done} erledigt)`;
  });

  // Quick-Add form state
  newTitle = '';
  newDescription = '';
  newPriority: TaskPriority = 'medium';
  newTargetLayer = '';
  newTagsText = '';

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      if (!wsId) {
        this.tasks.set([]);
        return;
      }
      this.newTargetLayer = '';
      void this.loadTasks(wsId);
    });
  }

  async loadTasks(explicitWorkspaceId?: string): Promise<void> {
    const wsId = explicitWorkspaceId ?? this.workspaceId();
    if (!wsId) return;
    this.loading.set(true);
    try {
      const res = await this.api.listTasks(wsId);
      this.tasks.set(res.tasks ?? []);
    } catch {
      this.toast.error('Tasks konnten nicht geladen werden.');
    } finally {
      this.loading.set(false);
    }
  }

  async createTask(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    const title = this.newTitle.trim();
    if (!title) {
      this.toast.error('Bitte einen Task-Titel angeben.');
      return;
    }

    this.creating.set(true);
    try {
      const created = await this.api.createTask(wsId, {
        title,
        description: this.newDescription.trim() || undefined,
        priority: this.newPriority,
        status: 'backlog',
        targetLayer: this.newTargetLayer || undefined,
        tags: this.splitCSV(this.newTagsText),
      });
      this.tasks.update((list) => [created, ...list]);
      this.newTitle = '';
      this.newDescription = '';
      this.newTagsText = '';
      this.toast.success(`Task „${created.title}“ im Backlog angelegt.`);
    } catch (err: unknown) {
      this.toast.error(this.extractErrorMessage(err, 'Task konnte nicht angelegt werden.'));
    } finally {
      this.creating.set(false);
    }
  }

  async moveTask(task: ProjectTask, status: TaskStatus): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || task.status === status) return;
    this.busyTaskId.set(task.id);
    try {
      const updated = await this.api.updateTask(wsId, task.id, { status });
      this.tasks.update((list) => list.map((item) => (item.id === updated.id ? updated : item)));
    } catch {
      this.toast.error('Task-Status konnte nicht aktualisiert werden.');
    } finally {
      this.busyTaskId.set('');
    }
  }

  async launchTask(task: ProjectTask, mode: 'pipeline' | 'agent'): Promise<void> {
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
        this.tasks.update((list) =>
          list.map((item) => (item.id === res.task.id ? res.task : item)),
        );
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
        this.extractErrorMessage(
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

  async deleteTask(task: ProjectTask): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.busyTaskId.set(task.id);
    try {
      await this.api.deleteTask(wsId, task.id);
      this.tasks.update((list) => list.filter((item) => item.id !== task.id));
      this.toast.show(`Task „${task.title}“ gelöscht.`);
    } catch {
      this.toast.error('Task konnte nicht gelöscht werden.');
    } finally {
      this.busyTaskId.set('');
    }
  }

  tasksForColumn(status: TaskStatus): ProjectTask[] {
    return this.tasks()
      .filter((t) => t.status === status)
      .sort((a, b) => {
        const rankDiff = (PRIORITY_RANK[a.priority] ?? 9) - (PRIORITY_RANK[b.priority] ?? 9);
        if (rankDiff !== 0) return rankDiff;
        return (b.updatedAt || b.createdAt).localeCompare(a.updatedAt || a.createdAt);
      });
  }

  priorityLabel(priority: TaskPriority): string {
    return PRIORITY_LABELS[priority] ?? priority;
  }

  priorityBadgeStatus(priority: TaskPriority): ZBadgeStatus {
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

  priorityCardClass(priority: TaskPriority): string {
    return `task-card task-card--${priority}`;
  }

  layerLabel(targetLayer: string | undefined, layers: LayerConfig[]): string {
    if (!targetLayer) return 'Gesamt-Projekt';
    const found = layers.find((l) => l.id === targetLayer);
    return found ? found.name : targetLayer;
  }

  private splitCSV(raw: string): string[] {
    return raw
      .split(',')
      .map((s) => s.trim())
      .filter((s) => s.length > 0);
  }

  private extractErrorMessage(err: unknown, fallback: string): string {
    const msg = (err as { error?: { error?: string } })?.error?.error;
    return msg || fallback;
  }
}
