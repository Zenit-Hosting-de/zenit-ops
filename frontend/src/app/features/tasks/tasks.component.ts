import {
  CdkDrag,
  CdkDragDrop,
  CdkDragPlaceholder,
  CdkDropList,
  CdkDropListGroup,
} from '@angular/cdk/drag-drop';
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
  ZDialog,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZInputGroup,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { AutopilotApiService } from '../../core/autopilot-api.service';
import { Goal } from '../../core/autopilot.models';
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

type PriorityFilterValue = 'all' | TaskPriority;

interface PriorityFilterChip {
  value: PriorityFilterValue;
  label: string;
}

const KANBAN_COLUMNS: readonly KanbanColumn[] = [
  { status: 'backlog', label: 'Backlog', badgeStatus: 'neutral' },
  { status: 'in_progress', label: 'In Arbeit', badgeStatus: 'info' },
  { status: 'review', label: 'Review', badgeStatus: 'warning' },
  { status: 'done', label: 'Erledigt', badgeStatus: 'success' },
];

const PRIORITY_FILTER_CHIPS: readonly PriorityFilterChip[] = [
  { value: 'all', label: 'Alle' },
  { value: 'critical', label: 'Kritisch' },
  { value: 'high', label: 'Hoch' },
  { value: 'medium', label: 'Mittel' },
  { value: 'low', label: 'Niedrig' },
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
    CdkDrag,
    CdkDragPlaceholder,
    CdkDropList,
    CdkDropListGroup,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZInputGroup,
    ZSelect,
    ZEmptyState,
    ZEmptyAction,
    ZIcon,
    ZToggle,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [
    `
      :host {
        display: grid;
        gap: var(--space-4);
        min-width: 0;
      }

      .task-quick-add {
        display: grid;
        gap: var(--space-3);
        padding: var(--space-3);
        background: var(--surface);
        border: 1px solid var(--border);
        border-radius: var(--radius-md);
      }

      .task-autopilot-bar {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-3);
        padding: var(--space-2) var(--space-3);
        background: var(--surface);
        border: 1px solid var(--border);
        border-left: 3px solid var(--border-control);
        border-radius: var(--radius-md);
      }

      .task-autopilot-bar--active {
        border-left-color: var(--success);
        background: color-mix(in srgb, var(--success) 4%, var(--surface));
      }

      .task-quick-add__row {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
      }

      .task-quick-add__title {
        flex: 1 1 260px;
        min-width: 0;
      }

      .task-quick-add__priority {
        flex: 0 0 132px;
      }

      .task-quick-add__details {
        display: grid;
        gap: var(--space-3);
        padding-top: var(--space-3);
        border-top: 1px solid var(--border);
      }

      .task-quick-add__dot {
        display: inline-block;
        width: 6px;
        height: 6px;
        border-radius: var(--radius-full);
        background: var(--accent);
      }

      .task-filter-bar {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
        padding: var(--space-2) var(--space-3);
        background: var(--surface);
        border: 1px solid var(--border);
        border-radius: var(--radius-md);
      }

      .task-filter-bar__search {
        flex: 1 1 220px;
        min-width: 0;
      }

      .task-filter-bar__chips {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-1);
      }

      .task-chip {
        display: inline-flex;
        align-items: center;
        padding: var(--space-1) var(--space-2);
        border: 1px solid var(--border);
        border-radius: var(--radius-full);
        background: var(--surface-raised);
        color: var(--text-muted);
        font-family: var(--font-body);
        cursor: pointer;
        transition: background-color 120ms ease, border-color 120ms ease, color 120ms ease;
      }

      .task-chip:hover {
        background: var(--surface-hover);
        border-color: var(--border-control);
        color: var(--text);
      }

      .task-chip--active {
        background: var(--accent-subtle);
        border-color: var(--accent);
        color: var(--text);
      }

      .task-filter-bar__layer {
        flex: 0 1 180px;
        min-width: 140px;
      }

      .task-filter-bar__meta {
        display: inline-flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
        margin-left: auto;
      }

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
        min-height: var(--space-7);
        border-radius: var(--radius-sm);
        transition: background-color 120ms ease, outline-color 120ms ease;
      }

      .task-col__list.cdk-drop-list-receiving {
        background: var(--accent-subtle);
        outline: 1px dashed var(--accent);
        outline-offset: 2px;
      }

      .task-col__empty {
        margin: 0;
        padding: var(--space-3);
        border: 1px dashed var(--border);
        border-radius: var(--radius-sm);
        color: var(--text-subtle);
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
        cursor: grab;
        box-sizing: border-box;
      }

      .task-card:active {
        cursor: grabbing;
      }

      .task-card.cdk-drag-preview {
        background: var(--surface-raised);
        border-color: var(--accent);
        outline: 2px solid var(--accent-subtle);
        cursor: grabbing;
      }

      .task-card.cdk-drag-animating {
        transition: transform 180ms cubic-bezier(0, 0, 0.2, 1);
      }

      .task-card-placeholder {
        min-height: var(--space-7);
        border: 1px dashed var(--accent);
        border-radius: var(--radius-sm);
        background: var(--accent-subtle);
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

      .task-card__title-wrap {
        display: flex;
        align-items: flex-start;
        gap: var(--space-1);
        min-width: 0;
      }

      .task-card__grip {
        color: var(--text-subtle);
        flex-shrink: 0;
        margin-top: 2px;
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

      <!-- Compact Autopilot Status Bar -->
      <section
        class="task-autopilot-bar"
        [class.task-autopilot-bar--active]="autopilotEnabled()"
        aria-label="Autopilot-Status"
      >
        <div class="z-cluster">
          <z-toggle
            [checked]="autopilotEnabled()"
            [disabled]="togglingAutopilot()"
            ariaLabel="Autopilot umschalten"
            (checkedChange)="toggleAutopilot($event)"
          />
          <z-badge [status]="autopilotEnabled() ? 'success' : 'neutral'" [dot]="true">
            Autopilot {{ autopilotEnabled() ? 'AN' : 'AUS' }}
          </z-badge>
          <span class="caption z-muted">
            @if (autopilotEnabled()) {
              {{ autopilotActiveRuns() }} aktive Pipeline(s) · {{ autopilotQueuedTasks() }} wartend · {{ goals().length }} Goals
            } @else {
              Manueller Modus · {{ goals().length }} Goals hinterlegt
            }
          </span>
        </div>
        <a zBtn="secondary" size="sm" routerLink="/goals">
          <z-icon name="rocket_launch" size="sm" />
          Goals &amp; Autopilot öffnen
        </a>
      </section>

      <!-- Compact 1-Line Inline Quick-Add Bar -->
      <form class="task-quick-add" (ngSubmit)="createTask()" aria-label="Schnell-Task anlegen">
        <div class="task-quick-add__row">
          <div class="task-quick-add__title">
            <input
              zInput
              size="sm"
              id="task-title"
              name="newTitle"
              aria-label="Task-Titel"
              [(ngModel)]="newTitle"
              placeholder="Schnell-Task hinzufügen… (Enter zum Erstellen)"
            />
          </div>

          <div class="task-quick-add__priority">
            <z-select size="sm">
              <select id="task-priority" name="newPriority" aria-label="Priorität" [(ngModel)]="newPriority">
                <option value="low">Niedrig</option>
                <option value="medium">Mittel</option>
                <option value="high">Hoch</option>
                <option value="critical">Kritisch</option>
              </select>
            </z-select>
          </div>

          <button
            zBtn="ghost"
            size="sm"
            type="button"
            [attr.aria-expanded]="quickAddExpanded()"
            (click)="quickAddExpanded.set(!quickAddExpanded())"
          >
            <z-icon [name]="quickAddExpanded() ? 'expand_less' : 'expand_more'" size="sm" />
            Details
            @if (!quickAddExpanded() && hasQuickAddDetails()) {
              <span class="task-quick-add__dot" aria-hidden="true"></span>
            }
          </button>

          <button zBtn="primary" size="sm" type="submit" [loading]="creating()">
            <z-icon name="add" size="sm" />
            Hinzufügen
          </button>
        </div>

        @if (quickAddExpanded()) {
          <div class="task-quick-add__details">
            <div class="ops-form-row">
              <z-field label="Ziel-Layer" for="task-layer">
                <z-select size="sm">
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
                  size="sm"
                  id="task-tags"
                  name="newTags"
                  [(ngModel)]="newTagsText"
                  placeholder="api, frontend, sprint"
                />
              </z-field>

              <z-field label="Goal (optional)" for="task-goal">
                <z-select size="sm">
                  <select id="task-goal" name="newGoalId" [(ngModel)]="newGoalId">
                    <option value="">Kein Goal</option>
                    @for (goal of goals(); track goal.id) {
                      <option [value]="goal.id">{{ goal.title }}</option>
                    }
                  </select>
                </z-select>
              </z-field>

              <z-field label="Abhängigkeit (optional)" for="task-depends-on">
                <z-select size="sm">
                  <select id="task-depends-on" name="newDependsOn" [(ngModel)]="newDependsOn">
                    <option value="">Keine Abhängigkeit</option>
                    @for (existing of tasks(); track existing.id) {
                      <option [value]="existing.id">{{ existing.title }}</option>
                    }
                  </select>
                </z-select>
              </z-field>
            </div>

            <z-field
              label="Beschreibung / Akzeptanzkriterien"
              for="task-desc"
              hint="Strg+Enter / Cmd+Enter zum sofortigen Erstellen"
            >
              <textarea
                zInput
                id="task-desc"
                name="newDescription"
                rows="2"
                [(ngModel)]="newDescription"
                (keydown)="onTextareaSubmit($event, 'create')"
                placeholder="Kurze Spezifikation — wird beim 1-Klick Start direkt als Prompt an Pipeline oder Agent übergeben..."
              ></textarea>
            </z-field>
          </div>
        }
      </form>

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

            <z-field
              label="Beschreibung / Akzeptanzkriterien"
              for="edit-task-desc"
              hint="Strg+Enter / Cmd+Enter zum Speichern"
            >
              <textarea
                zInput
                id="edit-task-desc"
                name="editDescription"
                rows="3"
                [(ngModel)]="editDescription"
                (keydown)="onTextareaSubmit($event, 'edit')"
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

      <!-- Live Search, Priority & Layer Filter Bar -->
      <div class="task-filter-bar" role="search" aria-label="Tasks filtern">
        <div class="task-filter-bar__search">
          <z-input-group icon="search">
            <input
              zInput
              size="sm"
              type="search"
              data-page-search
              aria-label="Tasks durchsuchen"
              placeholder="Tasks suchen (Titel, Beschreibung, Tag, Branch)…"
              [ngModel]="searchQuery()"
              (ngModelChange)="searchQuery.set($event)"
              (keydown.escape)="searchQuery.set('')"
            />
          </z-input-group>
        </div>

        <div class="task-filter-bar__chips" role="group" aria-label="Prioritätsfilter">
          @for (chip of priorityFilterChips; track chip.value) {
            <button
              type="button"
              class="task-chip caption"
              [class.task-chip--active]="priorityFilter() === chip.value"
              [attr.aria-pressed]="priorityFilter() === chip.value"
              (click)="priorityFilter.set(chip.value)"
            >
              {{ chip.label }}
            </button>
          }
        </div>

        @if (layers.length > 0) {
          <div class="task-filter-bar__layer">
            <z-select size="sm">
              <select
                aria-label="Nach Ziel-Layer filtern"
                [ngModel]="layerFilter()"
                (ngModelChange)="layerFilter.set($event)"
              >
                <option value="">Alle Layer</option>
                <option value="__root__">Gesamt-Projekt</option>
                @for (layer of layers; track layer.id) {
                  <option [value]="layer.id">
                    {{ layer.name }}{{ layer.role ? ' (' + layer.role + ')' : '' }}
                  </option>
                }
              </select>
            </z-select>
          </div>
        }

        <div class="task-filter-bar__meta">
          <z-badge [status]="hasActiveFilters() ? 'info' : 'neutral'">
            @if (hasActiveFilters()) {
              {{ filteredTasks().length }} / {{ tasks().length }} Tasks
            } @else {
              {{ tasks().length }} Tasks
            }
          </z-badge>
          @if (inProgressCount() > 0) {
            <z-badge status="info" [dot]="true">{{ inProgressCount() }} in Arbeit</z-badge>
          }
          @if (hasActiveFilters()) {
            <button zBtn="ghost" size="sm" type="button" (click)="clearFilters()">
              <z-icon name="close" size="sm" />
              Filter zurücksetzen
            </button>
          }
        </div>
      </div>

      <!-- 4-Column Responsive Kanban Board with Drag-and-Drop -->
      <section class="task-board" cdkDropListGroup aria-label="Kanban Task-Board">
        @for (col of columns; track col.status) {
          @let colTasks = columnsTasks()[col.status];
          <div class="task-col">
            <div class="task-col__head">
              <span class="title-sm">{{ col.label }}</span>
              <z-badge [status]="col.badgeStatus">{{ colTasks.length }}</z-badge>
            </div>

            <div
              class="task-col__list"
              cdkDropList
              [cdkDropListData]="col.status"
              (cdkDropListDropped)="onTaskDrop($event)"
            >
              @if (colTasks.length === 0) {
                <p class="caption task-col__empty">
                  @if (hasActiveFilters()) {
                    Keine passenden Tasks in „{{ col.label }}“.
                  } @else {
                    Keine Tasks in „{{ col.label }}“ — Karte hier ablegen.
                  }
                </p>
              } @else {
                @for (task of colTasks; track task.id) {
                  <article
                    cdkDrag
                    [cdkDragData]="task"
                    [cdkDragDisabled]="busyTaskId() === task.id"
                    [class]="priorityCardClass(task.priority)"
                    [class.task-card--editing]="editingTaskId() === task.id"
                  >
                    <ng-template cdkDragPlaceholder>
                      <div class="task-card-placeholder"></div>
                    </ng-template>

                    <div class="task-card__head">
                      <div class="task-card__title-wrap">
                        <z-icon name="drag_indicator" size="sm" class="task-card__grip" aria-hidden="true" />
                        <span class="title-sm task-card__title">{{ task.title }}</span>
                      </div>
                      <z-badge [status]="priorityBadgeStatus(task.priority)">
                        {{ priorityLabel(task.priority) }}
                      </z-badge>
                    </div>

                    @if (task.description) {
                      <p class="caption z-muted task-card__desc">{{ task.description }}</p>
                    }

                    <!-- Metadata: Target Layer, Goal, Dependencies, Branch, Forge Issue, Tags -->
                    <div class="task-card__section">
                      <z-badge [status]="task.targetLayer ? 'info' : 'neutral'">
                        {{ layerLabel(task.targetLayer, layers) }}
                      </z-badge>

                      @if (task.goalId) {
                        <a class="task-badge-link" routerLink="/goals">
                          <z-badge status="info">
                            Goal: {{ goalLabel(task.goalId) }}
                          </z-badge>
                        </a>
                      }

                      @if (task.dependsOn && task.dependsOn.length > 0) {
                        <z-badge status="warning">
                          {{ task.dependsOn.length }} {{ task.dependsOn.length === 1 ? 'Abhängigkeit' : 'Abhängigkeiten' }}
                        </z-badge>
                      }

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
              }
            </div>
          </div>
        }
      </section>
    }
  `,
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
  readonly priorityFilterChips = PRIORITY_FILTER_CHIPS;

  private readonly workspaceId = computed(() => this.state.selectedWorkspaceIdResolved());

  readonly tasks = signal<ExtendedProjectTask[]>([]);
  readonly goals = signal<Goal[]>([]);
  readonly autopilotEnabled = signal(false);
  readonly autopilotActiveRuns = signal(0);
  readonly autopilotQueuedTasks = signal(0);
  readonly togglingAutopilot = signal(false);
  readonly loading = signal(false);
  readonly creating = signal(false);
  readonly busyTaskId = signal<string>('');
  readonly launchingTaskId = signal<string>('');
  readonly launchMode = signal<'pipeline' | 'agent' | ''>('');

  // Quick-Add expandable details & board filter state
  readonly quickAddExpanded = signal(false);
  readonly searchQuery = signal('');
  readonly priorityFilter = signal<PriorityFilterValue>('all');
  readonly layerFilter = signal('');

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

  readonly hasActiveFilters = computed<boolean>(
    () =>
      this.searchQuery().trim().length > 0 ||
      this.priorityFilter() !== 'all' ||
      this.layerFilter().length > 0,
  );

  readonly filteredTasks = computed<ExtendedProjectTask[]>(() => {
    const q = this.searchQuery().trim().toLowerCase();
    const prio = this.priorityFilter();
    const layer = this.layerFilter();
    const layers = this.state.selectedWorkspace()?.layers ?? [];

    return this.tasks().filter((task) => {
      if (prio !== 'all' && task.priority !== prio) {
        return false;
      }
      if (layer === '__root__') {
        if (task.targetLayer) return false;
      } else if (layer && task.targetLayer !== layer) {
        return false;
      }
      if (q) {
        const layerName = this.layerLabel(task.targetLayer, layers).toLowerCase();
        const haystack = [
          task.title,
          task.description ?? '',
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
  });

  readonly columnsTasks = computed<Record<TaskStatus, ExtendedProjectTask[]>>(() => {
    const grouped: Record<TaskStatus, ExtendedProjectTask[]> = {
      backlog: [],
      in_progress: [],
      review: [],
      done: [],
    };
    for (const task of this.filteredTasks()) {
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
  });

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
  newGoalId = '';
  newDependsOn = '';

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

  hasQuickAddDetails(): boolean {
    return Boolean(
      this.newDescription.trim() ||
        this.newTargetLayer ||
        this.newTagsText.trim() ||
        this.newGoalId ||
        this.newDependsOn,
    );
  }

  goalLabel(goalId: string): string {
    const found = this.goals().find((g) => g.id === goalId);
    if (!found) return goalId.slice(0, 8);
    return found.title.length > 26 ? `${found.title.slice(0, 25)}…` : found.title;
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

  private onWorkspaceChanged(wsId: string): void {
    this.cancelEventReloadTimer();
    this.newTargetLayer = '';
    this.newGoalId = '';
    this.newDependsOn = '';
    this.quickAddExpanded.set(false);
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
        goalId: this.newGoalId || undefined,
        dependsOn: this.newDependsOn ? [this.newDependsOn] : undefined,
      })) as ExtendedProjectTask;
      this.tasks.update((list) => [created, ...list]);
      this.newTitle = '';
      this.newDescription = '';
      this.newTagsText = '';
      this.newGoalId = '';
      this.newDependsOn = '';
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
    if (!wsId || task.status === status || this.busyTaskId() === task.id) return;

    const previousStatus = task.status;
    this.busyTaskId.set(task.id);
    this.tasks.update((list) =>
      list.map((item) => (item.id === task.id ? { ...item, status } : item)),
    );
    if (this.editingTaskId() === task.id) {
      this.editStatus = status;
    }

    try {
      const updated = (await this.api.updateTask(wsId, task.id, { status })) as ExtendedProjectTask;
      this.tasks.update((list) => list.map((item) => (item.id === updated.id ? updated : item)));
      if (this.editingTaskId() === updated.id) {
        this.editStatus = updated.status;
      }
    } catch {
      this.tasks.update((list) =>
        list.map((item) => (item.id === task.id ? { ...item, status: previousStatus } : item)),
      );
      if (this.editingTaskId() === task.id) {
        this.editStatus = previousStatus;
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
