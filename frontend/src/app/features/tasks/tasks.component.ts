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
import {
  BusEvent,
  LayerConfig,
  ProjectTask,
  TaskCategory,
  TaskPriority,
  TaskStatus,
  TaskTriageStatus,
} from '../../core/models';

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

interface KanbanColumn {
  status: TaskStatus;
  label: string;
  badgeStatus: ZBadgeStatus;
}

type PriorityFilterValue = 'all' | TaskPriority;
type CategoryFilterValue = 'all' | TaskCategory;

interface PriorityFilterChip {
  value: PriorityFilterValue;
  label: string;
}

interface CategoryOption {
  value: TaskCategory;
  label: string;
}

interface CategoryFilterChip {
  value: CategoryFilterValue;
  label: string;
}

const KANBAN_COLUMNS: readonly KanbanColumn[] = [
  { status: 'backlog', label: 'Backlog', badgeStatus: 'neutral' },
  { status: 'in_progress', label: 'In Arbeit', badgeStatus: 'info' },
  { status: 'review', label: 'Review', badgeStatus: 'warning' },
  { status: 'done', label: 'Erledigt', badgeStatus: 'success' },
];

const CATEGORY_OPTIONS: readonly CategoryOption[] = [
  { value: 'task', label: 'Aufgabe' },
  { value: 'bug', label: 'Bug' },
  { value: 'incident', label: 'Incident' },
  { value: 'feature', label: 'Feature' },
  { value: 'chore', label: 'Chore' },
  { value: 'support', label: 'Support' },
];

const CATEGORY_FILTER_CHIPS: readonly CategoryFilterChip[] = [
  { value: 'all', label: 'Alle' },
  ...CATEGORY_OPTIONS,
];

const CATEGORY_LABELS: Record<string, string> = {
  task: 'Aufgabe',
  bug: 'Bug',
  incident: 'Incident',
  feature: 'Feature',
  chore: 'Chore',
  support: 'Support',
};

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

      .task-assist-box {
        display: grid;
        gap: var(--space-2);
        padding: var(--space-3);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        border-left: 3px solid var(--accent);
        border-radius: var(--radius-sm);
      }

      .task-assist-box__head {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .task-assist-box__hints {
        display: grid;
        gap: var(--space-1);
        padding-top: var(--space-2);
        border-top: 1px solid var(--border);
      }

      .task-triage-toggle {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-3);
        padding: var(--space-2) var(--space-3);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        border-radius: var(--radius-sm);
      }

      .task-triage-toggle__text {
        display: grid;
        gap: 2px;
        min-width: 0;
      }

      .task-triage-box {
        display: grid;
        gap: var(--space-2);
        padding: var(--space-2) var(--space-3);
        background: var(--surface);
        border: 1px solid var(--border);
        border-left: 3px solid var(--info);
        border-radius: var(--radius-sm);
        min-width: 0;
      }

      .task-triage-box--done {
        border-left-color: var(--success);
      }

      .task-triage-box--failed {
        border-left-color: var(--danger);
        background: var(--danger-subtle);
      }

      .task-triage-box__row {
        display: grid;
        gap: 2px;
        min-width: 0;
      }

      .task-triage-box__text {
        margin: 0;
        white-space: pre-wrap;
        word-break: break-word;
      }

      .task-triage-box__files {
        display: flex;
        flex-wrap: wrap;
        gap: var(--space-1);
      }

      .task-card__triage-switch {
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
        padding: var(--space-1) var(--space-2);
        background: var(--surface);
        border: 1px solid var(--border);
        border-radius: var(--radius-sm);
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
      title="Aufgaben &amp; Tickets"
      [sub]="headerSub()"
    >
      @if (state.selectedWorkspace()) {
        <button
          zBtn="primary"
          size="sm"
          type="button"
          [attr.aria-expanded]="createFormOpen()"
          (click)="toggleCreateForm()"
        >
          <z-icon [name]="createFormOpen() ? 'close' : 'add'" size="sm" />
          {{ createFormOpen() ? 'Erstell-Hilfe schließen' : 'Neue Aufgabe / Ticket' }}
        </button>
        <button zBtn="ghost" size="sm" type="button" [loading]="loading()" (click)="loadTasks()">
          <z-icon name="refresh" size="sm" />
          Aktualisieren
        </button>
      }
    </z-page-header>

    @if (!state.selectedWorkspace()) {
      <z-empty-state title="Kein Projekt ausgewählt">
        Wähle links ein Projekt aus oder richte ein neues Multi-Repo-Projekt ein, um Aufgaben &amp; Tickets zu verwalten, per KI prüfen zu lassen und per 1-Klick zu fixen.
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

      <!-- Collapsible Create & AI-Assist Panel -->
      @if (createFormOpen()) {
        <z-panel id="task-create-panel" title="Neue Aufgabe / Ticket erstellen" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            <button zBtn="ghost" size="sm" type="button" (click)="createFormOpen.set(false)">
              <z-icon name="close" size="sm" />
              Schließen
            </button>
          </div>

          <div class="z-stack">
            <!-- KI-Erstell-Hilfe -->
            <div class="task-assist-box">
              <div class="task-assist-box__head">
                <div class="z-cluster">
                  <z-icon name="auto_awesome" size="sm" />
                  <span class="title-sm">KI-Erstell-Hilfe</span>
                  <span class="caption z-muted">
                    Freitext, Fehlermeldung oder Idee einfügen — alle Felder werden editierbar vorausgefüllt.
                  </span>
                </div>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [loading]="assisting()"
                  [disabled]="assisting() || !assistInput.trim()"
                  (click)="generateAssistDraft()"
                >
                  <z-icon name="auto_awesome" size="sm" />
                  Vorschlag generieren
                </button>
              </div>

              <textarea
                zInput
                id="task-assist-input"
                name="assistInput"
                rows="2"
                [(ngModel)]="assistInput"
                placeholder="z. B. Fehlermeldung, Stacktrace, Bug-Beobachtung oder Feature-Idee einfügen…"
              ></textarea>

              @if (assistHints().length > 0 || assistAffectedFiles().length > 0) {
                <div class="task-assist-box__hints">
                  @if (assistHints().length > 0) {
                    <div class="caption z-muted">
                      <strong>Hinweise:</strong> {{ assistHints().join(' · ') }}
                    </div>
                  }
                  @if (assistAffectedFiles().length > 0) {
                    <div class="task-triage-box__files">
                      @for (file of assistAffectedFiles(); track file) {
                        <z-badge status="neutral"><span class="z-mono">{{ file }}</span></z-badge>
                      }
                    </div>
                  }
                </div>
              }
            </div>

            <!-- Main Create Form -->
            <form class="z-stack" (ngSubmit)="createTask()" aria-label="Neue Aufgabe oder Ticket anlegen">
              <div class="ops-form-row">
                <z-field label="Titel" for="task-title">
                  <input
                    zInput
                    size="sm"
                    id="task-title"
                    name="newTitle"
                    required
                    [(ngModel)]="newTitle"
                    placeholder="Kurzer, präziser Titel für Aufgabe oder Ticket…"
                  />
                </z-field>

                <z-field label="Kategorie" for="task-category">
                  <z-select size="sm">
                    <select id="task-category" name="newCategory" [(ngModel)]="newCategory">
                      @for (cat of categoryOptions; track cat.value) {
                        <option [value]="cat.value">{{ cat.label }}</option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Priorität" for="task-priority">
                  <z-select size="sm">
                    <select id="task-priority" name="newPriority" [(ngModel)]="newPriority">
                      <option value="low">Niedrig</option>
                      <option value="medium">Mittel</option>
                      <option value="high">Hoch</option>
                      <option value="critical">Kritisch</option>
                    </select>
                  </z-select>
                </z-field>
              </div>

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
                    placeholder="api, frontend, auth"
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
                  rows="3"
                  [(ngModel)]="newDescription"
                  (keydown)="onTextareaSubmit($event, 'create')"
                  placeholder="Spezifikation, Reproduktionsschritte oder Akzeptanzkriterien…"
                ></textarea>
              </z-field>

              <div class="task-triage-toggle">
                <div class="task-triage-toggle__text">
                  <span class="body-sm"><strong>KI automatisch prüfen lassen (Auto-Triage)</strong></span>
                  <span class="caption z-muted">
                    Prüft bei Eingang automatisch Ist-Zustand, Ursache &amp; Fix-Vorschlag
                  </span>
                </div>
                <z-toggle
                  [checked]="newAutoTriage"
                  ariaLabel="KI automatisch prüfen lassen (Auto-Triage)"
                  (checkedChange)="newAutoTriage = $event"
                />
              </div>

              <div class="task-edit-actions">
                <button zBtn="primary" size="sm" type="submit" [loading]="creating()">
                  <z-icon name="add" size="sm" />
                  Aufgabe / Ticket anlegen
                </button>
                <button zBtn="ghost" size="sm" type="button" [disabled]="creating()" (click)="createFormOpen.set(false)">
                  Abbrechen
                </button>
              </div>
            </form>
          </div>
        </z-panel>
      }

      <!-- Full Ticket Edit & Triage Detail Panel -->
      @if (editingTask(); as editTask) {
        <z-panel id="task-edit-panel" [title]="'Ticket bearbeiten — ' + editTask.title">
          <div class="z-cluster" zPanelActions>
            <z-badge [status]="categoryBadgeStatus(editTask.category)">
              {{ categoryLabel(editTask.category) }}
            </z-badge>
            @if (editTask.triageStatus) {
              <z-badge
                [status]="triageBadgeStatus(editTask.triageStatus)"
                [dot]="editTask.triageStatus === 'running'"
              >
                {{ triageStatusLabel(editTask.triageStatus) }}
              </z-badge>
            }
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              [loading]="triagingTaskId() === editTask.id || editTask.triageStatus === 'running'"
              [disabled]="busyTaskId() === editTask.id"
              (click)="triageTask(editTask)"
            >
              <z-icon name="psychology" size="sm" />
              KI prüfen
            </button>
            <button
              zBtn="primary"
              size="sm"
              type="button"
              [loading]="fixingTaskId() === editTask.id"
              [disabled]="busyTaskId() === editTask.id"
              (click)="fixTask(editTask)"
            >
              <z-icon name="build" size="sm" />
              Fix starten
            </button>
            <button zBtn="ghost" size="sm" type="button" (click)="cancelEdit()">
              <z-icon name="close" size="sm" />
              Abbrechen
            </button>
          </div>

          <div class="z-stack">
            @if (hasTriageInfo(editTask)) {
              <div
                class="task-triage-box"
                [class.task-triage-box--done]="editTask.triageStatus === 'done'"
                [class.task-triage-box--failed]="editTask.triageStatus === 'failed'"
              >
                <div class="z-cluster">
                  <z-icon name="psychology" size="sm" />
                  <span class="title-sm">KI-Triage-Befund</span>
                  @if (editTask.triageStatus) {
                    <z-badge
                      [status]="triageBadgeStatus(editTask.triageStatus)"
                      [dot]="editTask.triageStatus === 'running'"
                    >
                      {{ triageStatusLabel(editTask.triageStatus) }}
                    </z-badge>
                  }
                </div>

                @if (editTask.triageError) {
                  <div class="task-triage-box__row">
                    <span class="caption"><strong>Fehler:</strong></span>
                    <p class="caption task-triage-box__text">{{ editTask.triageError }}</p>
                  </div>
                }
                @if (editTask.triageSummary) {
                  <div class="task-triage-box__row">
                    <span class="caption"><strong>Ist-Zustand:</strong></span>
                    <p class="body-sm task-triage-box__text">{{ editTask.triageSummary }}</p>
                  </div>
                }
                @if (editTask.triageRootCause) {
                  <div class="task-triage-box__row">
                    <span class="caption"><strong>Ursache:</strong></span>
                    <p class="body-sm task-triage-box__text">{{ editTask.triageRootCause }}</p>
                  </div>
                }
                @if (editTask.triageFixPlan) {
                  <div class="task-triage-box__row">
                    <span class="caption"><strong>Fix-Vorschlag:</strong></span>
                    <p class="body-sm task-triage-box__text">{{ editTask.triageFixPlan }}</p>
                  </div>
                }
                @if (editTask.triageAffectedFiles && editTask.triageAffectedFiles.length > 0) {
                  <div class="task-triage-box__row">
                    <span class="caption"><strong>Betroffene Dateien:</strong></span>
                    <div class="task-triage-box__files">
                      @for (file of editTask.triageAffectedFiles; track file) {
                        <z-badge status="neutral"><span class="z-mono">{{ file }}</span></z-badge>
                      }
                    </div>
                  </div>
                }
              </div>
            }

            <form class="z-stack" (ngSubmit)="saveEdit()">
              <div class="ops-form-row">
                <z-field label="Titel" for="edit-task-title">
                  <input
                    zInput
                    id="edit-task-title"
                    name="editTitle"
                    [(ngModel)]="editTitle"
                    required
                    placeholder="Ticket-Titel"
                  />
                </z-field>

                <z-field label="Kategorie" for="edit-task-category">
                  <z-select>
                    <select id="edit-task-category" name="editCategory" [(ngModel)]="editCategory">
                      @for (cat of categoryOptions; track cat.value) {
                        <option [value]="cat.value">{{ cat.label }}</option>
                      }
                    </select>
                  </z-select>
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

              <div class="task-triage-toggle">
                <div class="task-triage-toggle__text">
                  <span class="body-sm"><strong>KI automatisch prüfen lassen (Auto-Triage)</strong></span>
                  <span class="caption z-muted">
                    Prüft bei Änderungen oder Eingang automatisch Ist-Zustand, Ursache &amp; Fix-Vorschlag
                  </span>
                </div>
                <z-toggle
                  [checked]="editAutoTriage"
                  ariaLabel="Auto-Triage für dieses Ticket umschalten"
                  (checkedChange)="editAutoTriage = $event"
                />
              </div>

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
          </div>
        </z-panel>
      }

      <!-- Live Search, Category, Priority & Layer Filter Bar -->
      <div class="task-filter-bar" role="search" aria-label="Aufgaben und Tickets filtern">
        <div class="task-filter-bar__search">
          <z-input-group icon="search">
            <input
              zInput
              size="sm"
              type="search"
              data-page-search
              aria-label="Aufgaben und Tickets durchsuchen"
              placeholder="Suchen (Titel, Beschreibung, Befund, Tag, Branch)…"
              [ngModel]="searchQuery()"
              (ngModelChange)="searchQuery.set($event)"
              (keydown.escape)="searchQuery.set('')"
            />
          </z-input-group>
        </div>

        <div class="task-filter-bar__chips" role="group" aria-label="Kategoriefilter">
          @for (chip of categoryFilterChips; track chip.value) {
            <button
              type="button"
              class="task-chip caption"
              [class.task-chip--active]="categoryFilter() === chip.value"
              [attr.aria-pressed]="categoryFilter() === chip.value"
              (click)="categoryFilter.set(chip.value)"
            >
              {{ chip.label }}
            </button>
          }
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
              {{ filteredTasks().length }} / {{ tasks().length }} Tickets
            } @else {
              {{ tasks().length }} Tickets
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
      <section class="task-board" cdkDropListGroup aria-label="Aufgaben und Tickets Board">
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
                    Keine passenden Tickets in „{{ col.label }}“.
                  } @else {
                    Keine Tickets in „{{ col.label }}“ — Karte hier ablegen.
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

                    @if (isParked(task)) {
                      <div class="task-card__section" [title]="task.lastError">
                        <z-badge status="danger" [dot]="true">
                          {{ task.lastError!.startsWith('Pipeline manuell abgebrochen') ? 'Geparkt nach Abbruch' : 'Geparkt nach Fehlversuchen' }}
                        </z-badge>
                        <span class="caption z-muted">Kein Auto-Retry — „← Backlog“ reiht neu ein.</span>
                      </div>
                      <p class="caption task-card__desc">{{ task.lastError }}</p>
                    }

                    <!-- Metadata: Category, Triage Status, Target Layer, Goal, Dependencies, Branch, Forge Issue, Tags -->
                    <div class="task-card__section">
                      <z-badge [status]="categoryBadgeStatus(task.category)">
                        {{ categoryLabel(task.category) }}
                      </z-badge>

                      @if (task.triageStatus) {
                        <z-badge
                          [status]="triageBadgeStatus(task.triageStatus)"
                          [dot]="task.triageStatus === 'running'"
                        >
                          {{ triageStatusLabel(task.triageStatus) }}
                        </z-badge>
                      }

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

                    <!-- Compact Triage Findings on Card -->
                    @if (hasTriageInfo(task)) {
                      <div
                        class="task-triage-box"
                        [class.task-triage-box--done]="task.triageStatus === 'done'"
                        [class.task-triage-box--failed]="task.triageStatus === 'failed'"
                      >
                        @if (task.triageError) {
                          <p class="caption task-triage-box__text">
                            <strong>Triage-Fehler:</strong> {{ task.triageError }}
                          </p>
                        }
                        @if (task.triageSummary) {
                          <div class="task-triage-box__row">
                            <span class="caption"><strong>Ist-Zustand:</strong> {{ task.triageSummary }}</span>
                          </div>
                        }
                        @if (task.triageRootCause) {
                          <div class="task-triage-box__row">
                            <span class="caption z-muted"><strong>Ursache:</strong> {{ task.triageRootCause }}</span>
                          </div>
                        }
                        @if (task.triageFixPlan) {
                          <div class="task-triage-box__row">
                            <span class="caption z-muted"><strong>Fix-Vorschlag:</strong> {{ task.triageFixPlan }}</span>
                          </div>
                        }
                        @if (task.triageAffectedFiles && task.triageAffectedFiles.length > 0) {
                          <div class="task-triage-box__files">
                            @for (file of task.triageAffectedFiles.slice(0, 3); track file) {
                              <z-badge status="neutral"><span class="z-mono">{{ file }}</span></z-badge>
                            }
                            @if (task.triageAffectedFiles.length > 3) {
                              <z-badge status="neutral">+{{ task.triageAffectedFiles.length - 3 }} Dateien</z-badge>
                            }
                          </div>
                        }
                      </div>
                    }

                    <!-- Inline Auto-Triage Switch per Ticket -->
                    <div class="task-card__triage-switch">
                      <span class="caption z-muted">Auto-Triage</span>
                      <z-toggle
                        [checked]="!!task.autoTriage"
                        [disabled]="busyTaskId() === task.id"
                        [ariaLabel]="'Auto-Triage für ' + task.title"
                        (checkedChange)="toggleTaskAutoTriage(task, $event)"
                      />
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
                          <a
                            class="task-badge-link"
                            routerLink="/pipelines"
                            [queryParams]="{ runId: task.pipelineRunId }"
                          >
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

                    <!-- Fix, Triage, Agent, Edit & Delete Actions -->
                    <div class="task-card__actions">
                      <button
                        zBtn="primary"
                        size="sm"
                        type="button"
                        [loading]="fixingTaskId() === task.id"
                        [disabled]="busyTaskId() === task.id"
                        (click)="fixTask(task)"
                      >
                        <z-icon name="build" size="sm" />
                        Fix starten
                      </button>

                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        [loading]="triagingTaskId() === task.id || task.triageStatus === 'running'"
                        [disabled]="busyTaskId() === task.id"
                        (click)="triageTask(task)"
                      >
                        <z-icon name="psychology" size="sm" />
                        KI prüfen
                      </button>

                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        [loading]="launchingTaskId() === task.id && launchMode() === 'agent'"
                        [disabled]="busyTaskId() === task.id"
                        (click)="launchTask(task, 'agent')"
                      >
                        <z-icon name="send" size="sm" />
                        Agent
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
  readonly categoryOptions = CATEGORY_OPTIONS;
  readonly categoryFilterChips = CATEGORY_FILTER_CHIPS;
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
  readonly assisting = signal(false);
  readonly busyTaskId = signal<string>('');
  readonly launchingTaskId = signal<string>('');
  readonly launchMode = signal<'pipeline' | 'agent' | ''>('');
  readonly triagingTaskId = signal<string>('');
  readonly fixingTaskId = signal<string>('');

  // Collapsible create form, AI assist & board filter state
  readonly createFormOpen = signal(false);
  readonly assistHints = signal<string[]>([]);
  readonly assistAffectedFiles = signal<string[]>([]);
  readonly searchQuery = signal('');
  readonly categoryFilter = signal<CategoryFilterValue>('all');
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
  editCategory: TaskCategory | string = 'task';
  editAutoTriage = false;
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
      this.categoryFilter() !== 'all' ||
      this.priorityFilter() !== 'all' ||
      this.layerFilter().length > 0,
  );

  readonly filteredTasks = computed<ExtendedProjectTask[]>(() => {
    const q = this.searchQuery().trim().toLowerCase();
    const cat = this.categoryFilter();
    const prio = this.priorityFilter();
    const layer = this.layerFilter();
    const layers = this.state.selectedWorkspace()?.layers ?? [];

    return this.tasks().filter((task) => {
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
        const layerName = this.layerLabel(task.targetLayer, layers).toLowerCase();
        const haystack = [
          task.title,
          task.description ?? '',
          task.category ?? 'task',
          this.categoryLabel(task.category),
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
      return 'Vereinheitlichte Aufgaben & Tickets mit KI-Erstell-Hilfe, Auto-Triage und 1-Klick-Fix';
    }
    const total = this.tasks().length;
    const active = this.inProgressCount();
    const done = this.tasks().filter((t) => t.status === 'done').length;
    return `${ws.name} (${total} Tickets · ${active} in Arbeit · ${done} erledigt)`;
  });

  // Create & AI-Assist form state
  assistInput = '';
  newTitle = '';
  newDescription = '';
  newCategory: TaskCategory | string = 'task';
  newAutoTriage = false;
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

  toggleCreateForm(): void {
    const next = !this.createFormOpen();
    this.createFormOpen.set(next);
    if (next) {
      setTimeout(() => {
        document
          .getElementById('task-create-panel')
          ?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
      }, 0);
    }
  }

  async generateAssistDraft(): Promise<void> {
    const wsId = this.workspaceId();
    const rawInput = this.assistInput.trim();
    if (!wsId || !rawInput || this.assisting()) return;

    this.assisting.set(true);
    try {
      const res = await this.api.assistTask(wsId, {
        rawInput,
        category: this.newCategory !== 'task' ? this.newCategory : undefined,
      });
      const draft = res?.draft;
      if (draft && this.workspaceId() === wsId) {
        if (draft.title) this.newTitle = draft.title;
        if (draft.description) this.newDescription = draft.description;
        if (draft.category) this.newCategory = draft.category;
        if (draft.priority) this.newPriority = draft.priority;
        if (draft.targetLayer !== undefined) this.newTargetLayer = draft.targetLayer;
        if (draft.tags && draft.tags.length > 0) this.newTagsText = draft.tags.join(', ');
        this.newAutoTriage = Boolean(draft.autoTriage);
        this.assistHints.set(draft.hints ?? []);
        this.assistAffectedFiles.set(draft.affectedFiles ?? []);
        this.toast.success('Vorschlag generiert — Felder können vor dem Anlegen angepasst werden.');
      }
    } catch (err: unknown) {
      this.toast.error(this.extractErrorMessage(err, 'Vorschlag konnte nicht generiert werden.'));
    } finally {
      this.assisting.set(false);
    }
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
      if (this.workspaceId() !== wsId) return;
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

  private onWorkspaceChanged(wsId: string): void {
    this.cancelEventReloadTimer();
    this.newTargetLayer = '';
    this.newGoalId = '';
    this.newDependsOn = '';
    this.assistInput = '';
    this.assistHints.set([]);
    this.assistAffectedFiles.set([]);
    this.createFormOpen.set(false);
    this.clearFilters();
    this.editingTaskId.set('');
    // Never leave the previous workspace's board actionable (or shown) under the new one.
    this.tasks.set([]);
    this.goals.set([]);
    if (!wsId) {
      this.loadSeq++;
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
    // A silent reload that supersedes a visible one must take over its loading flag, or it sticks.
    silent = silent && !this.loading();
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
      this.toast.error('Bitte einen Titel angeben.');
      return;
    }

    this.creating.set(true);
    try {
      const created = (await this.api.createTask(wsId, {
        title,
        description: this.newDescription.trim() || undefined,
        category: this.newCategory || 'task',
        autoTriage: this.newAutoTriage,
        priority: this.newPriority,
        status: 'backlog',
        targetLayer: this.newTargetLayer || undefined,
        tags: this.splitCSV(this.newTagsText),
        goalId: this.newGoalId || undefined,
        dependsOn: this.newDependsOn ? [this.newDependsOn] : undefined,
      })) as ExtendedProjectTask;
      this.tasks.update((list) => [created, ...list]);
      this.assistInput = '';
      this.assistHints.set([]);
      this.assistAffectedFiles.set([]);
      this.newTitle = '';
      this.newDescription = '';
      this.newCategory = 'task';
      this.newAutoTriage = false;
      this.newTagsText = '';
      this.newGoalId = '';
      this.newDependsOn = '';
      this.createFormOpen.set(false);
      this.toast.success(
        created.autoTriage
          ? `Ticket „${created.title}“ angelegt — KI-Auto-Triage gestartet.`
          : `Ticket „${created.title}“ im Backlog angelegt.`,
      );
    } catch (err: unknown) {
      this.toast.error(this.extractErrorMessage(err, 'Ticket konnte nicht angelegt werden.'));
    } finally {
      this.creating.set(false);
    }
  }

  startEdit(task: ExtendedProjectTask): void {
    this.editingTaskId.set(task.id);
    this.editTitle = task.title;
    this.editDescription = task.description ?? '';
    this.editCategory = task.category || 'task';
    this.editAutoTriage = Boolean(task.autoTriage);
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
      this.toast.error('Bitte einen Titel angeben.');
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
      category: this.editCategory || 'task',
      autoTriage: this.editAutoTriage,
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
      const updated = (await this.api.updateTask(wsId, current.id, payload)) as ExtendedProjectTask;
      this.tasks.update((list) => list.map((item) => (item.id === updated.id ? updated : item)));
      this.editingTaskId.set('');
      this.toast.success(`Ticket „${updated.title}“ gespeichert.`);
    } catch (err: unknown) {
      this.toast.error(this.extractErrorMessage(err, 'Ticket konnte nicht gespeichert werden.'));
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
      this.editAutoTriage = enabled;
    }

    try {
      const updated = (await this.api.updateTask(wsId, task.id, {
        autoTriage: enabled,
      })) as ExtendedProjectTask;
      this.tasks.update((list) => list.map((item) => (item.id === updated.id ? updated : item)));
      if (this.editingTaskId() === updated.id) {
        this.editAutoTriage = Boolean(updated.autoTriage);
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
        this.editAutoTriage = previous;
      }
      this.toast.error(
        this.extractErrorMessage(err, 'Auto-Triage konnte nicht aktualisiert werden.'),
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
        this.extractErrorMessage(err, 'KI-Prüfung konnte nicht gestartet werden.'),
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
          this.editStatus = updated.status;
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
        this.extractErrorMessage(err, 'Fix-Pipeline konnte nicht gestartet werden.'),
      );
    } finally {
      this.busyTaskId.set('');
      this.fixingTaskId.set('');
    }
  }

  /** Autopilot parks a task after exhausted retries or a manual abort as in_progress + lastError and never retries it. */
  isParked(task: ExtendedProjectTask): boolean {
    return task.status === 'in_progress' && !!task.lastError?.trim();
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

  hasTriageInfo(task: ExtendedProjectTask): boolean {
    return Boolean(
      task.triageSummary ||
        task.triageRootCause ||
        task.triageFixPlan ||
        task.triageError ||
        (task.triageAffectedFiles && task.triageAffectedFiles.length > 0),
    );
  }

  categoryLabel(category?: string): string {
    const key = (category || 'task').toLowerCase();
    return CATEGORY_LABELS[key] ?? category ?? 'Aufgabe';
  }

  categoryBadgeStatus(category?: string): ZBadgeStatus {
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

  triageStatusLabel(status?: TaskTriageStatus): string {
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

  triageBadgeStatus(status?: TaskTriageStatus): ZBadgeStatus {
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
