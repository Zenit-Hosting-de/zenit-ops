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
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZCheckbox,
  ZDisclosure,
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
  ZToggle,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { AutopilotApiService } from '../../core/autopilot-api.service';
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
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';

const DEFAULT_AUTOPILOT_CONFIG: AutopilotConfig = {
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

const GOAL_STATUS_LABELS: Record<GoalStatus, string> = {
  draft: 'Entwurf',
  active: 'Aktiv',
  paused: 'Pausiert',
  completed: 'Abgeschlossen',
  failed: 'Fehlgeschlagen',
};

const TASK_STATUS_LABELS: Record<TaskStatus, string> = {
  backlog: 'Backlog',
  in_progress: 'In Arbeit',
  review: 'Review',
  done: 'Erledigt',
};

const PRIORITY_LABELS: Record<TaskPriority, string> = {
  critical: 'Kritisch',
  high: 'Hoch',
  medium: 'Mittel',
  low: 'Niedrig',
};

const GOAL_TICKET_CATEGORY_OPTIONS: readonly { value: TaskCategory; label: string }[] = [
  { value: 'task', label: 'Aufgabe' },
  { value: 'bug', label: 'Bug' },
  { value: 'feature', label: 'Feature' },
  { value: 'incident', label: 'Incident' },
  { value: 'chore', label: 'Chore' },
];

const CATEGORY_LABELS: Record<string, string> = {
  task: 'Aufgabe',
  bug: 'Bug',
  incident: 'Incident',
  feature: 'Feature',
  chore: 'Chore',
  support: 'Support',
};

type GoalStatusFilterValue = 'all' | 'active' | 'draft' | 'paused' | 'completed';

interface GoalStatusFilterChip {
  value: GoalStatusFilterValue;
  label: string;
}

interface ParsedBulkTicket {
  title: string;
  targetLayer?: string;
}

const GOAL_STATUS_FILTER_CHIPS: readonly GoalStatusFilterChip[] = [
  { value: 'all', label: 'Alle' },
  { value: 'active', label: 'Aktiv' },
  { value: 'draft', label: 'Entwurf' },
  { value: 'paused', label: 'Pausiert' },
  { value: 'completed', label: 'Abgeschlossen' },
];

@Component({
  selector: 'app-goals',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZDisclosure,
    ZEmptyAction,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZToggle,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host {
      display: grid;
      gap: var(--space-4);
      min-width: 0;
    }

    .ap-banner {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface);
      border: 1px solid var(--border);
      border-left: 4px solid var(--border-control);
      border-radius: var(--radius-md);
    }

    .ap-banner--enabled {
      border-left-color: var(--success);
      background: color-mix(in srgb, var(--success) 4%, var(--surface));
    }

    .ap-banner__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .ap-banner__master {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-3);
    }

    .ap-stats-grid {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
    }

    .ap-stat-card {
      display: grid;
      align-content: start;
      gap: var(--space-1);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      min-width: 0;
    }

    .ap-stat-card__value {
      font-size: 1.25rem;
      font-weight: 600;
      line-height: 1.2;
      color: var(--text);
    }

    .ap-stat-card__clamp {
      display: -webkit-box;
      -webkit-line-clamp: 2;
      -webkit-box-orient: vertical;
      overflow: hidden;
      word-break: break-word;
      line-height: 1.35;
    }

    .ap-config-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .ap-config-bar__summary {
      display: flex;
      flex-wrap: wrap;
      align-items: baseline;
      gap: var(--space-2);
      min-width: 0;
    }

    .ap-config-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
      padding-top: var(--space-1);
    }

    .ap-toggle-card {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .ap-toggle-card__text {
      display: grid;
      gap: 2px;
      min-width: 0;
    }

    .goal-form {
      display: grid;
      gap: var(--space-3);
    }

    .goal-form__grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 760px) {
      .goal-form__grid {
        grid-template-columns: repeat(3, minmax(0, 1fr));
      }
    }

    .goal-form__checks {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-4);
    }

    .goal-list {
      display: grid;
      gap: var(--space-4);
    }

    .goal-card {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .goal-card--active {
      border-color: color-mix(in srgb, var(--accent) 45%, var(--border));
    }

    .goal-card__head {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .goal-card__title-block {
      display: grid;
      gap: var(--space-1);
      min-width: 0;
      flex: 1 1 280px;
    }

    .goal-card__desc {
      margin: 0;
      white-space: pre-wrap;
      word-break: break-word;
    }

    .goal-progress {
      display: grid;
      gap: var(--space-1);
    }

    .goal-progress__meta {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .goal-progress__bar {
      height: 8px;
      width: 100%;
      border-radius: var(--radius-full);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      overflow: hidden;
    }

    .goal-progress__fill {
      height: 100%;
      background: var(--accent);
      border-radius: var(--radius-full);
      transition: width 220ms ease;
    }

    .goal-progress__fill--done {
      background: var(--success);
    }

    .goal-inline-ticket {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .goal-ticket-list {
      display: grid;
      gap: var(--space-2);
    }

    .goal-ticket-row {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-sm);
      min-width: 0;
    }

    .goal-ticket-row--in_progress {
      border-left-color: var(--accent);
    }

    .goal-ticket-row--done {
      border-left-color: var(--success);
    }

    .goal-ticket-row--review {
      border-left-color: var(--warning);
    }

    .goal-ticket-row__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .goal-ticket-row__index {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      min-width: 22px;
      height: 22px;
      padding: 0 6px;
      border-radius: var(--radius-full);
      background: var(--surface);
      border: 1px solid var(--border);
      font-size: 0.75rem;
    }

    .goal-badge-link {
      text-decoration: none;
    }

    .goal-badge-link:hover {
      opacity: 0.9;
    }

    .goal-ticket-error {
      padding: var(--space-2);
      border-radius: var(--radius-sm);
      background: color-mix(in srgb, var(--danger) 10%, var(--surface));
      border: 1px solid color-mix(in srgb, var(--danger) 35%, var(--border));
      color: var(--danger);
      word-break: break-word;
    }

    .goal-filter-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-1);
      margin-bottom: var(--space-3);
    }

    .goal-chip {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      padding: var(--space-1) var(--space-2);
      border: 1px solid var(--border);
      border-radius: var(--radius-full);
      background: var(--surface-raised);
      color: var(--text-muted);
      font-family: var(--font-body);
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease, color 120ms ease;
    }

    .goal-chip:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
      color: var(--text);
    }

    .goal-chip--active {
      background: var(--accent-subtle);
      border-color: var(--accent);
      color: var(--text);
    }

    .goal-delete-confirm {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      border-radius: var(--radius-sm);
      background: color-mix(in srgb, var(--danger) 8%, var(--surface-raised));
      border: 1px solid color-mix(in srgb, var(--danger) 35%, var(--border));
    }

    .goal-bulk-section {
      margin-top: var(--space-3);
      padding-top: var(--space-3);
      border-top: 1px solid var(--border);
    }

    .goal-bulk-form {
      display: grid;
      gap: var(--space-3);
      padding-top: var(--space-2);
    }

    .goal-bulk-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 760px) {
      .goal-bulk-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }
  `,
  template: `
    <z-page-header
      title="Goals &amp; Autopilot"
      [sub]="headerSub()"
    >
      @if (state.selectedWorkspace()) {
        <button
          zBtn="primary"
          size="sm"
          type="button"
          [attr.aria-expanded]="isCreateGoalOpen()"
          (click)="toggleCreateGoal()"
        >
          <z-icon [name]="isCreateGoalOpen() && goals().length > 0 ? 'close' : 'add'" size="sm" />
          {{ isCreateGoalOpen() && goals().length > 0 ? 'Formular schließen' : 'Neues Goal' }}
        </button>
        <a zBtn="ghost" size="sm" routerLink="/tasks">
          <z-icon name="view_kanban" size="sm" />
          Aufgaben &amp; Tickets
        </a>
        <a zBtn="ghost" size="sm" routerLink="/pipelines">
          <z-icon name="alt_route" size="sm" />
          Pipelines
        </a>
        <button zBtn="secondary" size="sm" type="button" [loading]="loading()" (click)="loadAll()">
          <z-icon name="refresh" size="sm" />
          Aktualisieren
        </button>
      }
    </z-page-header>

    @if (!state.selectedWorkspace()) {
      <z-empty-state title="Kein Workspace ausgewählt">
        Wähle links einen Workspace aus oder richte ein Multi-Repo-Projekt ein, um Goals anzulegen und den Autopilot zu steuern.
        <a zBtn="primary" routerLink="/setup" zEmptyAction>Projekt einrichten</a>
      </z-empty-state>
    } @else {
      @let ws = state.selectedWorkspace()!;
      @let layers = ws.layers ?? [];

      @if (loadError()) {
        <z-alert status="danger" title="Autopilot-Daten konnten nicht geladen werden" icon="error">
          {{ loadError() }}
        </z-alert>
      }

      <!-- 1. Autopilot Control Banner -->
      <section
        class="ap-banner"
        [class.ap-banner--enabled]="autopilot().enabled"
        aria-label="Autopilot-Steuerung"
      >
        <div class="ap-banner__head">
          <div class="ap-banner__master">
            <z-toggle
              [checked]="autopilot().enabled"
              [disabled]="savingConfig()"
              ariaLabel="Autopilot aktivieren oder pausieren"
              (checkedChange)="toggleAutopilot($event)"
            />
            <div class="z-stack" style="gap: 2px;">
              <div class="z-cluster">
                <span class="heading-3">
                  Autopilot {{ autopilot().enabled ? 'AN' : 'AUS' }}
                </span>
                <z-badge [status]="autopilot().enabled ? 'success' : 'neutral'" [dot]="true">
                  {{ autopilot().enabled ? 'Aktiv · automatische Ausführung' : 'Pausiert · manueller Betrieb' }}
                </z-badge>
              </div>
              <span class="caption z-muted">
                Arbeitet aktive Goals und bereite Tickets automatisch in Multi-Repo-Pipelines ab.
              </span>
            </div>
          </div>

          <div class="z-cluster">
            <button
              zBtn="primary"
              size="sm"
              type="button"
              [loading]="ticking()"
              (click)="runTick()"
            >
              <z-icon name="bolt" size="sm" />
              Jetzt prüfen (Tick)
            </button>
          </div>
        </div>

        <div class="ap-stats-grid">
          <div class="ap-stat-card">
            <span class="caption z-muted">Aktive Pipelines</span>
            <span class="ap-stat-card__value z-mono">
              {{ activeRuns() }} / {{ autopilot().maxConcurrentPipelines || 1 }}
            </span>
          </div>
          <div class="ap-stat-card">
            <span class="caption z-muted">Wartende Tickets</span>
            <span class="ap-stat-card__value z-mono">{{ queuedTasks() }}</span>
          </div>
          <div class="ap-stat-card">
            <span class="caption z-muted">Aktive Goals</span>
            <span class="ap-stat-card__value z-mono">
              {{ activeGoalsCount() }} / {{ goals().length }}
            </span>
          </div>
          <div class="ap-stat-card">
            <span class="caption z-muted">Letzte Aktion</span>
            <span
              class="body-sm ap-stat-card__clamp"
              [title]="lastActionMessage() || 'Noch kein Tick ausgeführt'"
            >
              {{ lastActionMessage() || 'Noch kein Tick ausgeführt' }}
            </span>
          </div>
        </div>

        <div class="ap-config-bar">
          <div class="ap-config-bar__summary">
            <span class="caption"><strong>Autopilot-Konfiguration</strong></span>
            <span class="caption z-muted">{{ configSummary() }}</span>
          </div>
          <button
            zBtn="ghost"
            size="sm"
            type="button"
            [attr.aria-expanded]="showAutopilotConfig()"
            (click)="showAutopilotConfig.set(!showAutopilotConfig())"
          >
            <z-icon [name]="showAutopilotConfig() ? 'expand_less' : 'expand_more'" size="sm" />
            {{ showAutopilotConfig() ? 'Konfiguration ausblenden' : 'Konfiguration einblenden' }}
          </button>
        </div>

        @if (showAutopilotConfig()) {
          <div class="ap-config-grid">
            <z-field label="Max. parallele Pipelines (1–10)" for="ap-max-concurrent">
              <z-select size="sm">
                <select
                  id="ap-max-concurrent"
                  name="maxConcurrentPipelines"
                  [ngModel]="autopilot().maxConcurrentPipelines"
                  [disabled]="savingConfig()"
                  (ngModelChange)="updateAutopilotPatch({ maxConcurrentPipelines: +$event })"
                >
                  <option [ngValue]="1">1 Pipeline gleichzeitig</option>
                  <option [ngValue]="2">2 Pipelines gleichzeitig</option>
                  <option [ngValue]="3">3 Pipelines gleichzeitig</option>
                  <option [ngValue]="4">4 Pipelines gleichzeitig</option>
                  <option [ngValue]="5">5 Pipelines gleichzeitig</option>
                  <option [ngValue]="6">6 Pipelines gleichzeitig</option>
                  <option [ngValue]="8">8 Pipelines gleichzeitig</option>
                  <option [ngValue]="10">10 Pipelines gleichzeitig</option>
                </select>
              </z-select>
            </z-field>

            <z-field label="Verifier-Fix-Loops" for="ap-fix-loops">
              <z-select size="sm">
                <select
                  id="ap-fix-loops"
                  name="maxVerifierFixLoops"
                  [ngModel]="autopilot().maxVerifierFixLoops"
                  [disabled]="savingConfig()"
                  (ngModelChange)="updateAutopilotPatch({ maxVerifierFixLoops: +$event })"
                >
                  <option [ngValue]="0">0 (Kein Auto-Fix)</option>
                  <option [ngValue]="1">1 Fix-Loop</option>
                  <option [ngValue]="2">2 Fix-Loops</option>
                  <option [ngValue]="3">3 Fix-Loops</option>
                </select>
              </z-select>
            </z-field>

            <div class="ap-toggle-card">
              <div class="ap-toggle-card__text">
                <span class="body-sm"><strong>Auto-PRs / MRs</strong></span>
                <span class="caption z-muted">Erstellt nach Erfolg automatisch PRs/MRs</span>
              </div>
              <z-toggle
                [checked]="autopilot().autoCreatePRs"
                [disabled]="savingConfig()"
                ariaLabel="Auto-PRs/MRs aktivieren"
                (checkedChange)="updateAutopilotPatch({ autoCreatePRs: $event })"
              />
            </div>

            <div class="ap-toggle-card">
              <div class="ap-toggle-card__text">
                <span class="body-sm"><strong>Als Draft</strong></span>
                <span class="caption z-muted">Auto-PRs/MRs als Entwurf anlegen</span>
              </div>
              <z-toggle
                [checked]="autopilot().autoPRDraft"
                [disabled]="savingConfig() || !autopilot().autoCreatePRs"
                ariaLabel="Auto-PRs als Draft erstellen"
                (checkedChange)="updateAutopilotPatch({ autoPRDraft: $event })"
              />
            </div>

            <div class="ap-toggle-card">
              <div class="ap-toggle-card__text">
                <span class="body-sm"><strong>Auto-Merge nach Verifier-PASS</strong></span>
                <span class="caption z-muted">Nach Verifier-PASS automatisch in den Ziel-Branch mergen</span>
              </div>
              <z-toggle
                [checked]="!!autopilot().autoMergeToDevelop"
                [disabled]="savingConfig()"
                ariaLabel="Auto-Merge nach Verifier-PASS aktivieren"
                (checkedChange)="updateAutopilotPatch({ autoMergeToDevelop: $event })"
              />
            </div>

            <z-field label="Ziel-Branch" for="ap-auto-merge-target">
              <input
                zInput
                [mono]="true"
                id="ap-auto-merge-target"
                name="autoMergeTargetBranch"
                [value]="autopilot().autoMergeTargetBranch || 'develop'"
                [disabled]="savingConfig()"
                placeholder="z. B. develop"
                (change)="updateAutoMergeTarget($event)"
              />
            </z-field>

            <z-field label="Geschützte Branches (kommagetrennt)" for="ap-protected-branches">
              <input
                zInput
                [mono]="true"
                id="ap-protected-branches"
                name="protectedBranches"
                [value]="formatProtectedBranches(autopilot().protectedBranches)"
                [disabled]="savingConfig()"
                placeholder="main, master, prod, production, release/*, hotfix/*"
                (change)="updateProtectedBranches($event)"
              />
            </z-field>

            <div class="ap-toggle-card">
              <div class="ap-toggle-card__text">
                <span class="body-sm"><strong>Isolierte Worktrees</strong></span>
                <span class="caption z-muted">Jede Pipeline arbeitet in eigenem Worktree</span>
              </div>
              <z-toggle
                [checked]="autopilot().useWorktrees"
                [disabled]="savingConfig()"
                ariaLabel="Isolierte Worktrees aktivieren"
                (checkedChange)="updateAutopilotPatch({ useWorktrees: $event })"
              />
            </div>

            <div class="ap-toggle-card">
              <div class="ap-toggle-card__text">
                <span class="body-sm"><strong>Verifier-Gate</strong></span>
                <span class="caption z-muted">Automatische Qualitätsprüfung vor Abschluss</span>
              </div>
              <z-toggle
                [checked]="autopilot().enableVerifier"
                [disabled]="savingConfig()"
                ariaLabel="Verifier-Gate aktivieren"
                (checkedChange)="updateAutopilotPatch({ enableVerifier: $event })"
              />
            </div>

            <div class="ap-toggle-card">
              <div class="ap-toggle-card__text">
                <span class="body-sm"><strong>Organisator-Planer</strong></span>
                <span class="caption z-muted">Automatische Cross-Repo-Zerlegung je Pipeline</span>
              </div>
              <z-toggle
                [checked]="autopilot().autoPlan"
                [disabled]="savingConfig()"
                ariaLabel="Organisator-Planer aktivieren"
                (checkedChange)="updateAutopilotPatch({ autoPlan: $event })"
              />
            </div>

            <div class="ap-toggle-card">
              <div class="ap-toggle-card__text">
                <span class="body-sm"><strong>Bei Fehler pausieren</strong></span>
                <span class="caption z-muted">Stoppt weitere Läufe bei fehlgeschlagener Pipeline</span>
              </div>
              <z-toggle
                [checked]="autopilot().pauseOnFailure"
                [disabled]="savingConfig()"
                ariaLabel="Bei Fehler pausieren"
                (checkedChange)="updateAutopilotPatch({ pauseOnFailure: $event })"
              />
            </div>
          </div>
        }
      </section>

      <!-- 2. Goal & Ticket Intake Card (collapsible; auto-open when no goals exist) -->
      @if (isCreateGoalOpen()) {
        <z-panel title="Neues Goal anlegen &amp; zerlegen" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            <z-badge status="info">
              {{ layers.length || 1 }} {{ (layers.length || 1) === 1 ? 'Repo' : 'Repos' }} im Workspace
            </z-badge>
            @if (goals().length > 0) {
              <button zBtn="ghost" size="sm" type="button" (click)="showCreateGoal.set(false)">
                <z-icon name="close" size="sm" />
                Schließen
              </button>
            }
          </div>

        <form class="goal-form" (ngSubmit)="createGoal()">
          <z-field label="Titel" for="goal-title">
            <input
              zInput
              id="goal-title"
              name="goalTitle"
              [(ngModel)]="newTitle"
              required
              placeholder="z. B. Multi-Tenant Billing v2 über UI-Lib, Backend &amp; Frontend umsetzen"
            />
          </z-field>

          <z-field
            label="Zielbeschreibung / Akzeptanzkriterien"
            for="goal-description"
            hint="Je klarer die Akzeptanzkriterien, desto präziser die Multi-Repo-Zerlegung."
          >
            <textarea
              zInput
              id="goal-description"
              name="goalDescription"
              rows="2"
              [(ngModel)]="newDescription"
              placeholder="Beschreibe gewünschte API-Endpunkte, UI-Komponenten, Tests und Abnahmekriterien…"
            ></textarea>
          </z-field>

          <div class="goal-form__grid">
            <z-field label="Priorität" for="goal-priority">
              <z-select>
                <select id="goal-priority" name="goalPriority" [(ngModel)]="newPriority">
                  <option value="critical">Kritisch</option>
                  <option value="high">Hoch</option>
                  <option value="medium">Mittel</option>
                  <option value="low">Niedrig</option>
                </select>
              </z-select>
            </z-field>

            <z-field label="Ziel-Release-Tag (optional)" for="goal-release-tag">
              <input
                zInput
                [mono]="true"
                id="goal-release-tag"
                name="goalReleaseTag"
                [(ngModel)]="newTargetReleaseTag"
                placeholder="z. B. v2.4.0"
              />
            </z-field>

            <z-field label="Multi-Repo-Zerlegung" for="goal-decompose">
              <z-select>
                <select id="goal-decompose" name="goalDecompose" [(ngModel)]="newAutoDecompose">
                  <option value="instant">Sofort in Multi-Repo-Tickets zerlegen</option>
                  <option value="ai">KI-Planer</option>
                  <option value="none">Nur Goal anlegen</option>
                </select>
              </z-select>
            </z-field>
          </div>

          <div class="goal-form__checks">
            <z-checkbox [(checked)]="newAutoStart">
              Sofort starten (Autopilot)
            </z-checkbox>
            <z-checkbox [(checked)]="newAutoCreatePRs">
              Auto-PRs/MRs erstellen
            </z-checkbox>
            <z-checkbox [(checked)]="newAutoMergeToDevelop">
              Auto-Merge nach Verifier-PASS
            </z-checkbox>
          </div>

          @if (newAutoMergeToDevelop) {
            <div class="goal-bulk-grid">
              <z-field label="Ziel-Branch" for="goal-auto-merge-target">
                <input
                  zInput
                  [mono]="true"
                  id="goal-auto-merge-target"
                  name="goalAutoMergeTargetBranch"
                  [(ngModel)]="newAutoMergeTargetBranch"
                  placeholder="z. B. develop"
                />
              </z-field>

              <z-field label="Geschützte Branches (kommagetrennt)" for="goal-protected-branches">
                <input
                  zInput
                  [mono]="true"
                  id="goal-protected-branches"
                  name="goalProtectedBranches"
                  [(ngModel)]="newProtectedBranches"
                  placeholder="main, master, prod, production, release/*, hotfix/*"
                />
              </z-field>
            </div>
          }

          <div class="z-cluster">
            <button zBtn="primary" type="submit" [loading]="creatingGoal()">
              <z-icon name="rocket_launch" size="sm" />
              {{ newAutoStart ? 'Goal erstellen &amp; starten' : 'Goal erstellen' }}
            </button>
          </div>
        </form>

        <div class="goal-bulk-section">
          <z-disclosure
            title="Schnell-Import (mehrere Tickets)"
            [summary]="bulkImportSummary()"
          >
            <form class="goal-bulk-form" (ngSubmit)="importBulkTickets()">
              <z-field
                label="Tickets (eine Zeile pro Ticket)"
                for="bulk-tickets-input"
                hint="Optionaler Layer-Prefix in eckigen Klammern, z. B. [backend] Fix auth timeout"
              >
                <textarea
                  zInput
                  [mono]="true"
                  id="bulk-tickets-input"
                  name="bulkTicketsText"
                  rows="4"
                  [ngModel]="bulkTicketsText()"
                  (ngModelChange)="bulkTicketsText.set($event)"
                  placeholder="[backend] Fix auth timeout&#10;[frontend] Filter-Leiste für Goals ergänzen&#10;Dokumentation aktualisieren"
                ></textarea>
              </z-field>

              <div class="goal-bulk-grid">
                <z-field label="Ziel-Goal" for="bulk-tickets-goal">
                  <z-select size="sm">
                    <select
                      id="bulk-tickets-goal"
                      name="bulkGoalId"
                      [ngModel]="bulkGoalId()"
                      (ngModelChange)="bulkGoalId.set($event)"
                    >
                      <option value="">Kein Goal (Standalone Backlog)</option>
                      @for (goal of goals(); track goal.id) {
                        <option [value]="goal.id">{{ goal.title }}</option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Priorität" for="bulk-tickets-priority">
                  <z-select size="sm">
                    <select
                      id="bulk-tickets-priority"
                      name="bulkPriority"
                      [ngModel]="bulkPriority()"
                      (ngModelChange)="bulkPriority.set($event)"
                    >
                      <option value="critical">Kritisch</option>
                      <option value="high">Hoch</option>
                      <option value="medium">Mittel</option>
                      <option value="low">Niedrig</option>
                    </select>
                  </z-select>
                </z-field>
              </div>

              <div class="z-cluster">
                <button
                  zBtn="primary"
                  size="sm"
                  type="submit"
                  [loading]="importingBulk()"
                  [disabled]="importingBulk() || parsedBulkLines().length === 0"
                >
                  <z-icon name="playlist_add" size="sm" />
                  Alle Tickets anlegen
                  @if (parsedBulkLines().length > 0) {
                    ({{ parsedBulkLines().length }})
                  }
                </button>
                @if (bulkTicketsText().trim().length > 0) {
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    [disabled]="importingBulk()"
                    (click)="bulkTicketsText.set('')"
                  >
                    Leeren
                  </button>
                }
              </div>
            </form>
          </z-disclosure>
        </div>
      </z-panel>
      }

      <!-- 3. Goals List & Live Execution Tracker -->
      <z-panel title="Goals &amp; Live-Ausführung" headingLevel="2">
        <div class="z-cluster" zPanelActions>
          <z-badge status="neutral">
            @if (statusFilter() !== 'all') {
              {{ filteredGoals().length }} / {{ goals().length }} Goals
            } @else {
              {{ goals().length }} Goals
            }
          </z-badge>
          @if (activeGoalsCount() > 0) {
            <z-badge status="success" [dot]="true">{{ activeGoalsCount() }} aktiv</z-badge>
          }
        </div>

        @if (goals().length === 0) {
          <z-empty-state title="Noch keine Goals angelegt">
            Erstelle oben ein neues Goal, um es automatisch in Multi-Repo-Tickets zu zerlegen und vom Autopilot abarbeiten zu lassen.
          </z-empty-state>
        } @else {
          <!-- Goal Status Filter Bar -->
          <div class="goal-filter-bar" role="group" aria-label="Goals nach Status filtern">
            @for (chip of goalStatusFilterChips; track chip.value) {
              <button
                type="button"
                class="goal-chip caption"
                [class.goal-chip--active]="statusFilter() === chip.value"
                [attr.aria-pressed]="statusFilter() === chip.value"
                (click)="statusFilter.set(chip.value)"
              >
                <span>{{ chip.label }}</span>
                <span class="z-mono z-muted">{{ goalCountForFilter(chip.value) }}</span>
              </button>
            }
          </div>

          @if (filteredGoals().length === 0) {
            <z-empty-state title="Keine passenden Goals">
              Für den ausgewählten Statusfilter sind aktuell keine Goals vorhanden.
              <button zBtn="secondary" size="sm" type="button" zEmptyAction (click)="statusFilter.set('all')">
                Alle Goals anzeigen
              </button>
            </z-empty-state>
          } @else {
            <div class="goal-list">
              @for (goal of filteredGoals(); track goal.id) {
                @let linkedTasks = tasksForGoal(goal);
                @let prog = computeGoalProgress(goal, linkedTasks);
                @let busy = busyGoalId() === goal.id;

                <article
                  class="goal-card"
                  [class.goal-card--active]="goal.status === 'active'"
                >
                  <div class="goal-card__head">
                    <div class="goal-card__title-block">
                      <div class="z-cluster">
                        <span class="heading-3">{{ goal.title }}</span>
                        <z-badge [status]="goalStatusBadge(goal.status)" [dot]="goal.status === 'active'">
                          {{ goalStatusLabel(goal.status) }}
                        </z-badge>
                        <z-badge [status]="priorityBadgeStatus(goal.priority)">
                          {{ priorityLabel(goal.priority) }}
                        </z-badge>
                        @if (goal.targetReleaseTag) {
                          <z-badge status="info">
                            <span class="z-mono">{{ goal.targetReleaseTag }}</span>
                          </z-badge>
                        }
                      </div>

                      @if (goal.description) {
                        <p class="body-sm z-muted goal-card__desc">{{ goal.description }}</p>
                      }
                    </div>

                    <div class="z-cluster">
                      @if (goal.status !== 'active' && goal.status !== 'completed') {
                        <button
                          zBtn="primary"
                          size="sm"
                          type="button"
                          [loading]="busy"
                          (click)="startGoal(goal)"
                        >
                          <z-icon name="play_arrow" size="sm" />
                          Starten
                        </button>
                      }
                      @if (goal.status === 'active') {
                        <button
                          zBtn="secondary"
                          size="sm"
                          type="button"
                          [loading]="busy"
                          (click)="pauseGoal(goal)"
                        >
                          <z-icon name="pause" size="sm" />
                          Pausieren
                        </button>
                      }
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        [loading]="busy"
                        (click)="decomposeGoal(goal)"
                      >
                        <z-icon name="account_tree" size="sm" />
                        In Tickets zerlegen
                      </button>
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        [disabled]="busy"
                        (click)="toggleInlineTicketForm(goal.id)"
                      >
                        <z-icon name="add" size="sm" />
                        Ticket hinzufügen
                      </button>
                      <button
                        zBtn="danger"
                        size="sm"
                        type="button"
                        [disabled]="busy"
                        (click)="requestDeleteGoal(goal)"
                      >
                        <z-icon name="delete" size="sm" />
                        Löschen
                      </button>
                    </div>
                  </div>

                  <!-- Inline Goal Delete Confirmation -->
                  @if (confirmDeleteGoalId() === goal.id) {
                    <div class="goal-delete-confirm" role="alert">
                      <span class="body-sm">
                        <strong>Goal löschen:</strong>
                        @if (linkedTasks.length > 0) {
                          Sollen die {{ linkedTasks.length }} verknüpften Tickets im Task-Board erhalten bleiben oder mitgelöscht werden?
                        } @else {
                          Wie soll das Goal „{{ goal.title }}“ gelöscht werden?
                        }
                      </span>
                      <div class="z-cluster">
                        <button
                          zBtn="secondary"
                          size="sm"
                          type="button"
                          [loading]="busy"
                          (click)="confirmDeleteGoal(goal, false)"
                        >
                          Nur Goal löschen
                        </button>
                        <button
                          zBtn="danger"
                          size="sm"
                          type="button"
                          [loading]="busy"
                          (click)="confirmDeleteGoal(goal, true)"
                        >
                          Goal + alle Tickets löschen
                        </button>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [disabled]="busy"
                          (click)="cancelDeleteGoal()"
                        >
                          Abbrechen
                        </button>
                      </div>
                    </div>
                  }

                <!-- Visual Progress Bar -->
                <div class="goal-progress">
                  <div class="goal-progress__meta caption">
                    <span>
                      <strong>{{ prog.done }} / {{ prog.total }} Tickets</strong> · {{ prog.percent }}%
                    </span>
                    <span class="z-muted">
                      @if (prog.inProgress > 0) {
                        {{ prog.inProgress }} in Arbeit
                      } @else if (prog.total === 0) {
                        Noch keine Tickets verknüpft
                      } @else if (prog.done === prog.total) {
                        Alle Tickets abgeschlossen
                      } @else {
                        Bereit für Autopilot
                      }
                    </span>
                  </div>
                  <div
                    class="goal-progress__bar"
                    role="progressbar"
                    [attr.aria-valuenow]="prog.percent"
                    aria-valuemin="0"
                    aria-valuemax="100"
                    [attr.aria-label]="'Fortschritt für ' + goal.title"
                  >
                    <div
                      class="goal-progress__fill"
                      [class.goal-progress__fill--done]="prog.total > 0 && prog.done === prog.total"
                      [style.width.%]="prog.percent"
                    ></div>
                  </div>
                </div>

                <!-- Inline "+ Ticket hinzufügen" Form -->
                @if (addingTicketGoalId() === goal.id) {
                  <form class="goal-inline-ticket" (ngSubmit)="submitInlineTicket(goal)">
                    <div class="goal-form__grid">
                      <z-field label="Ticket-Titel" [for]="'inline-ticket-title-' + goal.id">
                        <input
                          zInput
                          size="sm"
                          [id]="'inline-ticket-title-' + goal.id"
                          name="inlineTicketTitle"
                          [(ngModel)]="inlineTicketTitle"
                          required
                          placeholder="z. B. Billing-Endpoints in API ergänzen"
                        />
                      </z-field>

                      <z-field label="Kategorie" [for]="'inline-ticket-category-' + goal.id">
                        <z-select size="sm">
                          <select
                            [id]="'inline-ticket-category-' + goal.id"
                            name="inlineTicketCategory"
                            [(ngModel)]="inlineTicketCategory"
                          >
                            @for (cat of goalTicketCategories; track cat.value) {
                              <option [value]="cat.value">{{ cat.label }}</option>
                            }
                          </select>
                        </z-select>
                      </z-field>

                      <z-field label="Ziel-Layer" [for]="'inline-ticket-layer-' + goal.id">
                        <z-select size="sm">
                          <select
                            [id]="'inline-ticket-layer-' + goal.id"
                            name="inlineTicketLayer"
                            [(ngModel)]="inlineTicketLayer"
                          >
                            <option value="">Gesamt-Projekt</option>
                            @for (layer of layers; track layer.id) {
                              <option [value]="layer.id">
                                {{ layer.name }}{{ layer.role ? ' (' + layer.role + ')' : '' }}
                              </option>
                            }
                          </select>
                        </z-select>
                      </z-field>

                      <z-field label="Abhängigkeit (optional)" [for]="'inline-ticket-dep-' + goal.id">
                        <z-select size="sm">
                          <select
                            [id]="'inline-ticket-dep-' + goal.id"
                            name="inlineTicketDependsOn"
                            [(ngModel)]="inlineTicketDependsOn"
                          >
                            <option value="">Keine Abhängigkeit</option>
                            @for (existing of linkedTasks; track existing.id) {
                              <option [value]="existing.id">
                                {{ existing.title }}
                              </option>
                            }
                          </select>
                        </z-select>
                      </z-field>
                    </div>

                    <div class="z-cluster">
                      <z-checkbox [(checked)]="inlineTicketAutoTriage">
                        KI-Triage
                      </z-checkbox>
                      <button zBtn="primary" size="sm" type="submit" [loading]="savingInlineTicket()">
                        <z-icon name="add" size="sm" />
                        Ticket speichern
                      </button>
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        [disabled]="savingInlineTicket()"
                        (click)="cancelInlineTicketForm()"
                      >
                        Abbrechen
                      </button>
                    </div>
                  </form>
                }

                <!-- Linked Tickets in Execution Order -->
                @if (linkedTasks.length > 0) {
                  <div class="goal-ticket-list">
                    @for (task of linkedTasks; track task.id; let idx = $index) {
                      <div
                        class="goal-ticket-row"
                        [class.goal-ticket-row--in_progress]="task.status === 'in_progress'"
                        [class.goal-ticket-row--review]="task.status === 'review'"
                        [class.goal-ticket-row--done]="task.status === 'done'"
                      >
                        <div class="goal-ticket-row__head">
                          <div class="z-cluster">
                            <span class="goal-ticket-row__index z-mono">{{ idx + 1 }}</span>
                            <span class="title-sm">{{ task.title }}</span>
                            <z-badge [status]="categoryBadgeStatus(task.category)">
                              {{ categoryLabel(task.category) }}
                            </z-badge>
                            <z-badge [status]="taskStatusBadge(task.status)" [dot]="task.status === 'in_progress'">
                              {{ taskStatusLabel(task.status) }}
                            </z-badge>
                            <z-badge [status]="priorityBadgeStatus(task.priority)">
                              {{ priorityLabel(task.priority) }}
                            </z-badge>
                            <z-badge [status]="task.targetLayer ? 'info' : 'neutral'">
                              {{ layerLabel(task.targetLayer, layers) }}
                            </z-badge>
                            @if (task.triageStatus) {
                              <z-badge
                                [status]="triageBadgeStatus(task.triageStatus)"
                                [dot]="task.triageStatus === 'running'"
                              >
                                {{ triageStatusLabel(task.triageStatus) }}
                              </z-badge>
                            }
                          </div>

                          <div class="z-cluster">
                            @if (task.dependsOn && task.dependsOn.length > 0) {
                              @for (depId of task.dependsOn; track depId) {
                                <z-badge status="neutral">
                                  ↳ {{ resolveTaskLabel(depId, linkedTasks) }}
                                </z-badge>
                              }
                            }

                            @if (task.pipelineRunId) {
                              <a
                                class="goal-badge-link"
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
                                @if (safeExternalUrl(prUrl); as safeUrl) {
                                  <a
                                    class="goal-badge-link"
                                    [href]="safeUrl"
                                    target="_blank"
                                    rel="noopener noreferrer"
                                  >
                                    <z-badge status="success">{{ prBadgeLabel(safeUrl, prIdx) }} ↗</z-badge>
                                  </a>
                                }
                              }
                            }

                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              [loading]="triagingTaskId() === task.id || task.triageStatus === 'running'"
                              [disabled]="triagingTaskId() === task.id || fixingTaskId() === task.id"
                              (click)="triageGoalTask(task)"
                            >
                              <z-icon name="psychology" size="sm" />
                              KI prüfen
                            </button>

                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              [loading]="fixingTaskId() === task.id"
                              [disabled]="triagingTaskId() === task.id || fixingTaskId() === task.id"
                              (click)="fixGoalTask(task)"
                            >
                              <z-icon name="build" size="sm" />
                              Fix
                            </button>
                          </div>
                        </div>

                        @if (task.triageSummary) {
                          <div class="caption z-muted">
                            <strong>KI-Befund:</strong> {{ task.triageSummary }}
                          </div>
                        }

                        @if (task.triageError) {
                          <div class="goal-ticket-error caption">
                            <strong>Triage-Fehler:</strong> {{ task.triageError }}
                          </div>
                        }

                        @if (task.lastError) {
                          <div class="goal-ticket-error caption">
                            <strong>Letzter Fehler:</strong> {{ task.lastError }}
                          </div>
                        }
                      </div>
                    }
                  </div>
                }
              </article>
            }
          </div>
          }
        }
      </z-panel>
    }
  `,
})
export class GoalsComponent {
  readonly state = inject(WorkstationStateService);
  private readonly autopilotApi = inject(AutopilotApiService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);

  readonly goalStatusFilterChips = GOAL_STATUS_FILTER_CHIPS;
  readonly goalTicketCategories = GOAL_TICKET_CATEGORY_OPTIONS;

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

  // New Goal intake form
  newTitle = '';
  newDescription = '';
  newPriority: TaskPriority = 'high';
  newTargetReleaseTag = '';
  newAutoDecompose: GoalDecomposeMode = 'instant';
  newAutoStart = true;
  newAutoCreatePRs = true;
  newAutoMergeToDevelop = false;
  newAutoMergeTargetBranch = 'develop';
  newProtectedBranches = '';

  // Inline "+ Ticket hinzufügen" form
  readonly addingTicketGoalId = signal('');
  readonly savingInlineTicket = signal(false);
  readonly triagingTaskId = signal('');
  readonly fixingTaskId = signal('');
  inlineTicketTitle = '';
  inlineTicketCategory: TaskCategory = 'task';
  inlineTicketLayer = '';
  inlineTicketDependsOn = '';
  inlineTicketAutoTriage = false;

  readonly activeGoalsCount = computed(
    () => this.goals().filter((g) => g.status === 'active').length,
  );

  readonly isCreateGoalOpen = computed(
    () => this.showCreateGoal() || (!this.loading() && this.goals().length === 0),
  );

  toggleCreateGoal(): void {
    if (this.goals().length === 0) {
      this.showCreateGoal.set(true);
      return;
    }
    this.showCreateGoal.update((open) => !open);
  }

  readonly filteredGoals = computed<Goal[]>(() => {
    const filter = this.statusFilter();
    const list = this.goals();
    if (filter === 'all') return list;
    return list.filter((g) => g.status === filter);
  });

  readonly parsedBulkLines = computed<ParsedBulkTicket[]>(() => {
    const layers = this.state.selectedWorkspace()?.layers ?? [];
    return this.parseBulkTicketLines(this.bulkTicketsText(), layers);
  });

  readonly bulkImportSummary = computed(() => {
    const count = this.parsedBulkLines().length;
    if (count === 0) {
      return 'Mehrere Zeilen einfügen · optional [layer] Prefix';
    }
    return count === 1 ? '1 Ticket bereit zum Anlegen' : `${count} Tickets bereit zum Anlegen`;
  });

  readonly lastActionMessage = computed(
    () => this.lastTickMessage() || this.autopilot().lastAction || '',
  );

  readonly headerSub = computed(() => {
    const ws = this.state.selectedWorkspace();
    if (!ws) {
      return 'High-Level Ziele in Multi-Repo-Tickets zerlegen und per Autopilot automatisch ausführen lassen';
    }
    const mode = this.autopilot().enabled ? 'Autopilot AN' : 'Autopilot AUS';
    return `${ws.name} · ${mode} · ${this.activeGoalsCount()} aktive Goals · ${this.queuedTasks()} wartende Tickets`;
  });

  readonly configSummary = computed(() => {
    const cfg = this.autopilot();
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
  });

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

      if (fresh.some((ev) => this.isRelevantEvent(ev))) {
        untracked(() => {
          this.scheduleEventReload(wsId);
        });
      }
    });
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
    // Never show (or create goals from) the previous workspace's autopilot config under the new one.
    this.goals.set([]);
    this.allTasks.set([]);
    this.activeRuns.set(0);
    this.queuedTasks.set(0);
    this.autopilot.set({ ...DEFAULT_AUTOPILOT_CONFIG });
    if (!wsId) {
      this.loadSeq++;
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

  private isRelevantEvent(ev: BusEvent): boolean {
    if (ev.type === 'task' || ev.type === 'handoff' || ev.type === 'error') {
      return true;
    }
    if (ev.data?.['pipelineRun'] || ev.data?.['autopilot'] || ev.data?.['goal']) {
      return true;
    }
    return false;
  }

  async loadAll(explicitWorkspaceId?: string, silent = false): Promise<void> {
    const wsId = explicitWorkspaceId ?? this.workspaceId();
    if (!wsId) return;
    const seq = ++this.loadSeq;
    // Superseding a visible load: take over its loading/error state, or `loading` would stick (and block createGoal).
    silent = silent && !this.loading();
    if (!silent) {
      this.loading.set(true);
      this.loadError.set('');
    }
    try {
      const [snapshot, tasksRes] = await Promise.all([
        this.autopilotApi.getAutopilot(wsId),
        this.api.listTasks(wsId).catch(() => ({ tasks: [] as ProjectTask[] })),
      ]);
      if (seq !== this.loadSeq || this.workspaceId() !== wsId) return;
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

  formatProtectedBranches(list?: string[]): string {
    return (list ?? []).join(', ');
  }

  parseProtectedBranches(raw: string): string[] {
    return raw
      .split(',')
      .map((item) => item.trim())
      .filter((item) => item.length > 0);
  }

  updateAutoMergeTarget(event: Event): void {
    const value = (event.target as HTMLInputElement | null)?.value?.trim() || 'develop';
    void this.updateAutopilotPatch({ autoMergeTargetBranch: value });
  }

  updateProtectedBranches(event: Event): void {
    const raw = (event.target as HTMLInputElement | null)?.value ?? '';
    void this.updateAutopilotPatch({ protectedBranches: this.parseProtectedBranches(raw) });
  }

  async updateAutopilotPatch(patch: Partial<AutopilotConfig>): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.savingConfig()) return;
    this.savingConfig.set(true);
    try {
      const res = await this.autopilotApi.updateAutopilot(wsId, patch);
      if (this.workspaceId() !== wsId) return;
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
    const title = this.newTitle.trim();
    if (!title) {
      this.toast.error('Bitte einen Goal-Titel angeben.');
      return;
    }
    if (this.loadError() || this.loading()) {
      // The goal payload copies the autopilot config; before a successful load it would pin defaults.
      this.toast.error('Autopilot-Konfiguration nicht geladen — bitte zuerst neu laden.');
      return;
    }

    this.creatingGoal.set(true);
    try {
      const cfg = this.autopilot();
      const res = await this.autopilotApi.createGoal(wsId, {
        title,
        description: this.newDescription.trim() || undefined,
        priority: this.newPriority,
        targetReleaseTag: this.newTargetReleaseTag.trim() || undefined,
        autoDecompose: this.newAutoDecompose,
        autoStart: this.newAutoStart,
        autoCreatePRs: this.newAutoCreatePRs,
        autoPRDraft: cfg.autoPRDraft,
        autoMergeToDevelop: this.newAutoMergeToDevelop,
        autoMergeTargetBranch:
          this.newAutoMergeTargetBranch.trim() || cfg.autoMergeTargetBranch || 'develop',
        protectedBranches: this.newProtectedBranches.trim()
          ? this.parseProtectedBranches(this.newProtectedBranches)
          : cfg.protectedBranches,
        useWorktrees: cfg.useWorktrees,
        enableVerifier: cfg.enableVerifier,
        maxVerifierFixLoops: cfg.maxVerifierFixLoops,
        autoPlan: cfg.autoPlan,
        stopOnFailure: cfg.pauseOnFailure,
      });

      this.newTitle = '';
      this.newDescription = '';
      this.newTargetReleaseTag = '';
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
    const list = this.goals();
    if (filter === 'all') return list.length;
    return list.filter((g) => g.status === filter).length;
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
    const entries = this.parsedBulkLines();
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

  private parseBulkTicketLines(raw: string, layers: LayerConfig[]): ParsedBulkTicket[] {
    const result: ParsedBulkTicket[] = [];
    for (const rawLine of raw.split(/\r?\n/)) {
      const cleaned = rawLine.trim().replace(/^[-*•]\s+/, '').trim();
      if (!cleaned) continue;

      const prefixMatch = cleaned.match(/^\[([^\]]+)\]\s*(.+)$/);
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

  toggleInlineTicketForm(goalId: string): void {
    if (this.addingTicketGoalId() === goalId) {
      this.cancelInlineTicketForm();
      return;
    }
    this.addingTicketGoalId.set(goalId);
    this.inlineTicketTitle = '';
    this.inlineTicketCategory = 'task';
    this.inlineTicketLayer = '';
    this.inlineTicketDependsOn = '';
    this.inlineTicketAutoTriage = false;
  }

  cancelInlineTicketForm(): void {
    this.addingTicketGoalId.set('');
    this.inlineTicketTitle = '';
    this.inlineTicketCategory = 'task';
    this.inlineTicketLayer = '';
    this.inlineTicketDependsOn = '';
    this.inlineTicketAutoTriage = false;
  }

  async submitInlineTicket(goal: Goal): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.savingInlineTicket()) return;
    const title = this.inlineTicketTitle.trim();
    if (!title) {
      this.toast.error('Bitte einen Ticket-Titel angeben.');
      return;
    }

    this.savingInlineTicket.set(true);
    try {
      await this.api.createTask(wsId, {
        title,
        category: this.inlineTicketCategory || 'task',
        autoTriage: this.inlineTicketAutoTriage,
        priority: goal.priority || 'medium',
        status: 'backlog',
        targetLayer: this.inlineTicketLayer || undefined,
        goalId: goal.id,
        dependsOn: this.inlineTicketDependsOn ? [this.inlineTicketDependsOn] : undefined,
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
    const fromAll = this.allTasks().filter((t) => t.goalId === goal.id);
    const list = fromAll.length > 0 ? fromAll : (goal.tasks ?? []);
    return this.sortExecutionOrder(list);
  }

  private sortExecutionOrder(tasks: ProjectTask[]): ProjectTask[] {
    if (tasks.length <= 1) return tasks;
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

  computeGoalProgress(
    goal: Goal,
    tasks: ProjectTask[],
  ): { done: number; total: number; inProgress: number; percent: number } {
    if (tasks.length > 0) {
      const total = tasks.length;
      const done = tasks.filter((t) => t.status === 'done').length;
      const inProgress = tasks.filter((t) => t.status === 'in_progress').length;
      const percent = Math.round((done / total) * 100);
      return { done, total, inProgress, percent };
    }
    const p = goal.progress;
    if (p) {
      const total = p.total ?? 0;
      const done = p.done ?? 0;
      const percent = total > 0 ? Math.round(p.percent ?? (done / total) * 100) : 0;
      return { done, total, inProgress: p.inProgress ?? 0, percent };
    }
    return { done: 0, total: 0, inProgress: 0, percent: 0 };
  }

  goalStatusLabel(status: GoalStatus): string {
    return GOAL_STATUS_LABELS[status] ?? status;
  }

  goalStatusBadge(status: GoalStatus): ZBadgeStatus {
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

  taskStatusLabel(status: TaskStatus): string {
    return TASK_STATUS_LABELS[status] ?? status;
  }

  taskStatusBadge(status: TaskStatus): ZBadgeStatus {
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
      default:
        return 'neutral';
    }
  }

  layerLabel(layerId: string | undefined, layers: LayerConfig[]): string {
    if (!layerId) return 'Gesamt-Projekt';
    const found = layers.find((l) => l.id === layerId);
    return found ? found.name : layerId;
  }

  resolveTaskLabel(depId: string, tasks: ProjectTask[]): string {
    const found = tasks.find((t) => t.id === depId);
    if (!found) return depId.slice(0, 8);
    return found.title.length > 26 ? `${found.title.slice(0, 25)}…` : found.title;
  }

  safeExternalUrl(url: string | undefined): string | null {
    if (!url) return null;
    const trimmed = url.trim();
    if (/^https?:\/\//i.test(trimmed)) return trimmed;
    return null;
  }

  prBadgeLabel(url: string, idx: number): string {
    const match = url.match(/\/(?:pull|merge_requests)\/(\d+)/i);
    if (match) {
      return url.includes('merge_requests') ? `MR !${match[1]}` : `PR #${match[1]}`;
    }
    return `PR #${idx + 1}`;
  }
}
