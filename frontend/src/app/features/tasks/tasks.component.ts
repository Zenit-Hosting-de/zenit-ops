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
import { HttpClient } from '@angular/common/http';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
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
import { BusEvent, LayerConfig, ProjectTask, TaskPriority, TaskStatus } from '../../core/models';

interface ExtendedProjectTask extends ProjectTask {
  jobId?: string;
  subagentRunId?: string;
  branch?: string;
  worktreePath?: string;
  forgeIssueUrl?: string;
  forgeProvider?: string;
}

interface TaskUpdatePayload {
  title?: string;
  description?: string;
  status?: TaskStatus;
  priority?: TaskPriority;
  targetLayer?: string;
  tags?: string[];
  branch?: string;
  forgeIssueUrl?: string;
  forgeProvider?: string;
}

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

      .task-card--editing {
        border-color: var(--info);
        box-shadow: 0 0 0 1px var(--info);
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

      .task-badge-link {
        display: inline-flex;
        text-decoration: none;
      }

      .task-badge-link:hover {
        opacity: 0.86;
      }

      .task-edit-actions {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
        padding-top: var(--space-2);
        border-top: 1px solid var(--border);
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

      <!-- Full Task Edit Panel -->
      @if (editingTask(); as editTask) {
        <z-panel id="task-edit-panel" [title]="'Task bearbeiten — ' + editTask.title">
          <div class="z-cluster" zPanelActions>
            <z-badge status="info">Bearbeitungsmodus</z-badge>
            <button zBtn="ghost" size="sm" type="button" (click)="cancelEdit()">
              <z-icon name="close" size="sm" />
              Abbrechen
            </button>
          </div>

          <form class="z-stack" (ngSubmit)="saveEdit()">
            <div class="ops-form-row">
              <z-field label="Titel" for="edit-task-title">
                <input
                  zInput
                  id="edit-task-title"
                  name="editTitle"
                  [(ngModel)]="editTitle"
                  required
                  placeholder="Task-Titel"
                />
              </z-field>

              <z-field label="Status" for="edit-task-status">
                <z-select>
                  <select id="edit-task-status" name="editStatus" [(ngModel)]="editStatus">
                    <option value="backlog">Backlog</option>
                    <option value="in_progress">In Arbeit</option>
                    <option value="review">Review</option>
                    <option value="done">Erledigt</option>
                  </select>
                </z-select>
              </z-field>

              <z-field label="Priorität" for="edit-task-priority">
                <z-select>
                  <select id="edit-task-priority" name="editPriority" [(ngModel)]="editPriority">
                    <option value="low">Niedrig</option>
                    <option value="medium">Mittel</option>
                    <option value="high">Hoch</option>
                    <option value="critical">Kritisch</option>
                  </select>
                </z-select>
              </z-field>

              <z-field label="Ziel-Layer" for="edit-task-layer">
                <z-select>
                  <select id="edit-task-layer" name="editTargetLayer" [(ngModel)]="editTargetLayer">
                    <option value="">Gesamt-Projekt</option>
                    @for (layer of layers; track layer.id) {
                      <option [value]="layer.id">
                        {{ layer.name }}{{ layer.role ? ' (' + layer.role + ')' : '' }}
                      </option>
                    }
                  </select>
                </z-select>
              </z-field>
            </div>

            <div class="ops-form-row">
              <z-field label="Tags (kommagetrennt)" for="edit-task-tags">
                <input
                  zInput
                  id="edit-task-tags"
                  name="editTags"
                  [(ngModel)]="editTagsText"
                  placeholder="api, frontend, sprint"
                />
              </z-field>

              <z-field label="Branch (optional)" for="edit-task-branch">
                <input
                  zInput
                  [mono]="true"
                  id="edit-task-branch"
                  name="editBranch"
                  [(ngModel)]="editBranch"
                  placeholder="z. B. feat/task-editor"
                />
              </z-field>

              <z-field label="Forge-Issue-Link (GitHub / GitLab)" for="edit-task-forge-url">
                <input
                  zInput
                  [mono]="true"
                  id="edit-task-forge-url"
                  name="editForgeIssueUrl"
                  [(ngModel)]="editForgeIssueUrl"
                  placeholder="https://github.com/org/repo/issues/42"
                />
              </z-field>
            </div>

            <z-field label="Beschreibung / Akzeptanzkriterien" for="edit-task-desc">
              <textarea
                zInput
                id="edit-task-desc"
                name="editDescription"
                rows="3"
                [(ngModel)]="editDescription"
                placeholder="Spezifikation, Akzeptanzkriterien oder Notizen..."
              ></textarea>
            </z-field>

            <div class="task-edit-actions">
              <button zBtn="primary" size="sm" type="submit" [loading]="savingEdit()">
                <z-icon name="save" size="sm" />
                Änderungen speichern
              </button>
              <button zBtn="ghost" size="sm" type="button" [disabled]="savingEdit()" (click)="cancelEdit()">
                Abbrechen
              </button>
            </div>
          </form>
        </z-panel>
      }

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
                  <article
                    [class]="priorityCardClass(task.priority)"
                    [class.task-card--editing]="editingTaskId() === task.id"
                  >
                    <div class="task-card__head">
                      <span class="title-sm task-card__title">{{ task.title }}</span>
                      <z-badge [status]="priorityBadgeStatus(task.priority)">
                        {{ priorityLabel(task.priority) }}
                      </z-badge>
                    </div>

                    @if (task.description) {
                      <p class="caption z-muted task-card__desc">{{ task.description }}</p>
                    }

                    <!-- Metadata: Target Layer, Branch, Forge Issue, Tags -->
                    <div class="task-card__section">
                      <z-badge [status]="task.targetLayer ? 'info' : 'neutral'">
                        {{ layerLabel(task.targetLayer, layers) }}
                      </z-badge>

                      @if (task.branch) {
                        <z-badge status="neutral">
                          <span class="z-mono">{{ task.branch }}</span>
                        </z-badge>
                      }

                      @if (safeExternalUrl(task.forgeIssueUrl); as issueUrl) {
                        <a
                          class="task-badge-link"
                          [href]="issueUrl"
                          target="_blank"
                          rel="noopener noreferrer"
                        >
                          <z-badge status="info">{{ forgeIssueLabel(task) }} ↗</z-badge>
                        </a>
                      } @else if (task.githubIssue) {
                        <z-badge status="neutral">Issue #{{ task.githubIssue }}</z-badge>
                      }

                      @for (tag of task.tags; track tag) {
                        <z-badge status="neutral">{{ tag }}</z-badge>
                      }
                    </div>

                    <!-- Linked Execution Badges: Job, Pipeline Run, PR URLs -->
                    @if (task.jobId || task.pipelineRunId || (task.prUrls && task.prUrls.length > 0)) {
                      <div class="task-card__section">
                        @if (task.jobId) {
                          <a class="task-badge-link" routerLink="/mission-control">
                            <z-badge status="info">
                              <span class="z-mono">Job {{ task.jobId.slice(0, 8) }} ↗</span>
                            </z-badge>
                          </a>
                        }
                        @if (task.pipelineRunId) {
                          <a class="task-badge-link" routerLink="/pipelines">
                            <z-badge status="info">
                              <span class="z-mono">Pipeline {{ task.pipelineRunId.slice(0, 8) }} ↗</span>
                            </z-badge>
                          </a>
                        }
                        @if (task.prUrls && task.prUrls.length > 0) {
                          @for (prUrl of task.prUrls; track prUrl; let prIdx = $index) {
                            @if (safeExternalUrl(prUrl); as safePrUrl) {
                              <a
                                class="task-badge-link"
                                [href]="safePrUrl"
                                target="_blank"
                                rel="noopener noreferrer"
                              >
                                <z-badge status="success">{{ prBadgeLabel(safePrUrl, prIdx) }} ↗</z-badge>
                              </a>
                            }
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

                    <!-- Edit, Launch & Delete Actions -->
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
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        [disabled]="busyTaskId() === task.id"
                        (click)="startEdit(task)"
                      >
                        <z-icon name="edit" size="sm" />
                        Bearbeiten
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
  private readonly http = inject(HttpClient);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);

  readonly columns = KANBAN_COLUMNS;

  private readonly workspaceId = computed(() => this.state.selectedWorkspaceIdResolved());

  readonly tasks = signal<ExtendedProjectTask[]>([]);
  readonly loading = signal(false);
  readonly creating = signal(false);
  readonly busyTaskId = signal<string>('');
  readonly launchingTaskId = signal<string>('');
  readonly launchMode = signal<'pipeline' | 'agent' | ''>('');

  // Full Task Edit mode state
  readonly editingTaskId = signal<string>('');
  readonly savingEdit = signal(false);
  readonly editingTask = computed<ExtendedProjectTask | null>(() => {
    const id = this.editingTaskId();
    if (!id) return null;
    return this.tasks().find((t) => t.id === id) ?? null;
  });

  editTitle = '';
  editDescription = '';
  editPriority: TaskPriority = 'medium';
  editStatus: TaskStatus = 'backlog';
  editTargetLayer = '';
  editTagsText = '';
  editBranch = '';
  editForgeIssueUrl = '';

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
      if (!latest || latest.id === this.lastSeenEventId) {
        return;
      }
      const prevIdx = this.lastSeenEventId
        ? events.findIndex((e) => e.id === this.lastSeenEventId)
        : -1;
      const fresh = prevIdx >= 0 ? events.slice(prevIdx + 1) : [latest];
      this.lastSeenEventId = latest.id;

      if (fresh.some((ev) => this.isTerminalOrTaskEvent(ev))) {
        untracked(() => {
          this.scheduleEventReload(wsId);
        });
      }
    });
  }

  private onWorkspaceChanged(wsId: string): void {
    this.cancelEventReloadTimer();
    this.newTargetLayer = '';
    this.editingTaskId.set('');
    if (!wsId) {
      this.loadSeq++;
      this.tasks.set([]);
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

  private scheduleEventReload(wsId: string): void {
    this.cancelEventReloadTimer();
    this.eventReloadTimer = setTimeout(() => {
      this.eventReloadTimer = null;
      if (this.workspaceId() === wsId) {
        void this.loadTasks(wsId, true);
      }
    }, 450);
  }

  private isTerminalOrTaskEvent(ev: BusEvent): boolean {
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

  async loadTasks(explicitWorkspaceId?: string, silent = false): Promise<void> {
    const wsId = explicitWorkspaceId ?? this.workspaceId();
    if (!wsId) return;
    const seq = ++this.loadSeq;
    if (!silent) {
      this.loading.set(true);
    }
    try {
      const res = await firstValueFrom(
        this.http.get<{ tasks: ExtendedProjectTask[] }>(
          `/api/workspaces/${encodeURIComponent(wsId)}/tasks`,
        ),
      );
      if (seq !== this.loadSeq) return;
      this.tasks.set(res.tasks ?? []);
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
    if (!wsId) return;
    const title = this.newTitle.trim();
    if (!title) {
      this.toast.error('Bitte einen Task-Titel angeben.');
      return;
    }

    this.creating.set(true);
    try {
      const created = (await this.api.createTask(wsId, {
        title,
        description: this.newDescription.trim() || undefined,
        priority: this.newPriority,
        status: 'backlog',
        targetLayer: this.newTargetLayer || undefined,
        tags: this.splitCSV(this.newTagsText),
      })) as ExtendedProjectTask;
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

  startEdit(task: ExtendedProjectTask): void {
    this.editingTaskId.set(task.id);
    this.editTitle = task.title;
    this.editDescription = task.description ?? '';
    this.editPriority = task.priority;
    this.editStatus = task.status;
    this.editTargetLayer = task.targetLayer ?? '';
    this.editTagsText = (task.tags ?? []).join(', ');
    this.editBranch = task.branch ?? '';
    this.editForgeIssueUrl = task.forgeIssueUrl ?? '';
    setTimeout(() => {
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

    const title = this.editTitle.trim();
    if (!title) {
      this.toast.error('Bitte einen Task-Titel angeben.');
      return;
    }

    const forgeIssueUrl = this.editForgeIssueUrl.trim();
    if (forgeIssueUrl && !this.safeExternalUrl(forgeIssueUrl)) {
      this.toast.error('Der Forge-Issue-Link muss mit http:// oder https:// beginnen.');
      return;
    }

    const payload: TaskUpdatePayload = {
      title,
      description: this.editDescription.trim(),
      status: this.editStatus,
      priority: this.editPriority,
      targetLayer: this.editTargetLayer,
      tags: this.splitCSV(this.editTagsText),
      branch: this.editBranch.trim(),
      forgeIssueUrl,
      forgeProvider: this.inferForgeProvider(forgeIssueUrl, current.forgeProvider),
    };

    this.savingEdit.set(true);
    try {
      const updated = await firstValueFrom(
        this.http.put<ExtendedProjectTask>(
          `/api/workspaces/${encodeURIComponent(wsId)}/tasks/${encodeURIComponent(current.id)}`,
          payload,
        ),
      );
      this.tasks.update((list) => list.map((item) => (item.id === updated.id ? updated : item)));
      this.editingTaskId.set('');
      this.toast.success(`Task „${updated.title}“ gespeichert.`);
    } catch (err: unknown) {
      this.toast.error(this.extractErrorMessage(err, 'Task konnte nicht gespeichert werden.'));
    } finally {
      this.savingEdit.set(false);
    }
  }

  async moveTask(task: ExtendedProjectTask, status: TaskStatus): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || task.status === status) return;
    this.busyTaskId.set(task.id);
    try {
      const updated = (await this.api.updateTask(wsId, task.id, { status })) as ExtendedProjectTask;
      this.tasks.update((list) => list.map((item) => (item.id === updated.id ? updated : item)));
      if (this.editingTaskId() === updated.id) {
        this.editStatus = updated.status;
      }
    } catch {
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
          this.editStatus = updatedTask.status;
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

  async deleteTask(task: ExtendedProjectTask): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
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

  safeExternalUrl(raw?: string): string {
    const trimmed = (raw ?? '').trim();
    return /^https?:\/\//i.test(trimmed) ? trimmed : '';
  }

  forgeIssueLabel(task: ExtendedProjectTask): string {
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

  prBadgeLabel(url: string, index: number): string {
    const match = url.match(/\/(?:pull|merge_requests)\/(\d+)/i);
    if (match?.[1]) {
      return url.includes('merge_requests') ? `MR !${match[1]}` : `PR #${match[1]}`;
    }
    return `PR ${index + 1}`;
  }

  private inferForgeProvider(url: string, fallback?: string): string {
    if (!url) return '';
    if (/github\.com/i.test(url)) return 'github';
    if (/gitlab/i.test(url)) return 'gitlab';
    return fallback ?? '';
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
