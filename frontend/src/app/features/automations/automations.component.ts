import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZBadgeStatus,
  ZButton,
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
import { WorkstationStateService } from '../../core/stream.service';
import {
  AutomationKind,
  AutomationRunLog,
  ModelOption,
  ScheduledTask,
} from '../../core/models';

interface AutomationPreset {
  id: string;
  name: string;
  description: string;
  icon: string;
  badge: string;
  badgeStatus: ZBadgeStatus;
  kind: AutomationKind;
  intervalMinutes: number;
  provider?: string;
  model?: string;
  effort?: string;
  prompt?: string;
}

interface IntervalOption {
  value: string;
  label: string;
}

const AUTOMATION_PRESETS: readonly AutomationPreset[] = [
  {
    id: 'graph-refresh-hourly',
    name: 'Stündlicher Graph-Refresh',
    description:
      'Baut den Code Knowledge Graph stündlich neu auf, damit Agenten stets präzisen, kompakten Kontext nutzen.',
    icon: 'account_tree',
    badge: 'alle 60 Min',
    badgeStatus: 'info',
    kind: 'graph_refresh',
    intervalMinutes: 60,
  },
  {
    id: 'quality-gate-2h',
    name: 'Qualitäts-Gate alle 2 Std.',
    description:
      'Führt Tests und Builds über alle verknüpften Repositories hinweg automatisch aus und meldet Regressionen frühzeitig.',
    icon: 'fact_check',
    badge: 'alle 120 Min',
    badgeStatus: 'success',
    kind: 'quality_gate',
    intervalMinutes: 120,
  },
  {
    id: 'safety-handoff-30m',
    name: 'Kontext-Wächter Sicherheits-Handoff',
    description:
      'Überwacht alle 30 Minuten den Kontext-Druck und erzeugt bei Bedarf automatisch ein frisches .agents/HANDOFF.md.',
    icon: 'compress',
    badge: 'alle 30 Min',
    badgeStatus: 'warning',
    kind: 'safety_handoff',
    intervalMinutes: 30,
  },
  {
    id: 'daily-todo-security-hydrogen',
    name: 'Täglicher TODO- & Security-Check (Hydrogen)',
    description:
      'Prüft täglich kritische TODO-/FIXME-Kommentare sowie potenzielle Sicherheitsrisiken mit Antigravity Hydrogen.',
    icon: 'security',
    badge: 'alle 1440 Min · Hydrogen',
    badgeStatus: 'info',
    kind: 'custom_prompt',
    intervalMinutes: 1440,
    provider: 'antigravity',
    model: 'gemini-4-hydrogen',
    effort: 'medium',
    prompt:
      'Analysiere das Projekt auf kritische TODO-, FIXME- und BUG-Kommentare sowie potenzielle Sicherheitsrisiken (z. B. offene Secrets, fehlende Eingabevalidierung, unsichere Defaults oder Berechtigungsfehler). Erstelle eine kompakte, priorisierte Zusammenfassung auf Deutsch mit Dateipfaden und konkreten Empfehlungen.',
  },
];

const INTERVAL_OPTIONS: readonly IntervalOption[] = [
  { value: '15', label: 'Alle 15 Minuten' },
  { value: '30', label: 'Alle 30 Minuten' },
  { value: '60', label: 'Alle 60 Minuten (stündlich)' },
  { value: '120', label: 'Alle 120 Minuten (alle 2 Std.)' },
  { value: '360', label: 'Alle 360 Minuten (alle 6 Std.)' },
  { value: '1440', label: 'Alle 1440 Minuten (täglich)' },
  { value: 'custom', label: 'Benutzerdefiniert (Minuten frei eingeben)' },
];

const ANTIGRAVITY_FALLBACK_MODELS: readonly ModelOption[] = [
  { id: 'gemini-4-hydrogen', label: 'Gemini 4 Hydrogen', tier: 'Fast 4x' },
  { id: 'gemini-4-neon', label: 'Gemini 4 Neon', tier: 'Planner' },
];

@Component({
  selector: 'app-automations',
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZEmptyState,
    ZEmptyAction,
    ZField,
    ZInput,
    ZSelect,
    ZToggle,
    ZIcon,
    ZAlert,
    ZAlertAction,
    ZDisclosure,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .auto-preset-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: repeat(auto-fit, minmax(250px, 1fr));
    }

    .auto-preset-card {
      display: grid;
      grid-template-rows: auto 1fr auto;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      transition: background-color 120ms ease, border-color 120ms ease;
      min-width: 0;
    }

    .auto-preset-card:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .auto-preset-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .auto-preset-icon {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: var(--control-sm);
      height: var(--control-sm);
      border-radius: var(--radius-sm);
      background: var(--surface);
      border: 1px solid var(--border);
      color: var(--text);
      flex-shrink: 0;
    }

    .auto-preset-body {
      display: grid;
      gap: var(--space-1);
      align-content: start;
    }

    .auto-preset-title {
      margin: 0;
    }

    .auto-preset-desc {
      margin: 0;
      color: var(--text-muted);
    }

    .auto-preset-actions {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .auto-form-actions {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .auto-toggle-wrap {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
    }

    .auto-list {
      display: grid;
      gap: var(--space-3);
    }

    .auto-card {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .auto-card--ok {
      border-left-color: var(--success);
    }

    .auto-card--error {
      border-left-color: var(--danger);
    }

    .auto-card--running {
      border-left-color: var(--info);
    }

    .auto-card--paused {
      opacity: 0.84;
    }

    .auto-card__head {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .auto-card__title-group {
      display: grid;
      gap: var(--space-2);
      min-width: 0;
      flex: 1 1 280px;
    }

    .auto-card__controls {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      flex-shrink: 0;
    }

    .auto-meta-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-4);
      color: var(--text-muted);
    }

    .auto-meta-item {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
    }

    .auto-summary-box {
      padding: var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text);
      white-space: pre-wrap;
      word-break: break-word;
      margin: 0;
    }

    .auto-summary-box--error {
      background: var(--danger-subtle);
      border-color: var(--danger);
    }

    .auto-prompt-box {
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text-muted);
      margin: 0;
      white-space: pre-wrap;
      word-break: break-word;
    }

    .auto-history-list {
      display: grid;
      gap: var(--space-2);
      padding-top: var(--space-2);
    }

    .auto-history-row {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-2) var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-left: 3px solid var(--success);
      border-radius: var(--radius-sm);
    }

    .auto-history-row--error {
      border-left-color: var(--danger);
      background: var(--danger-subtle);
    }

    .auto-history-row__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .auto-history-summary {
      margin: 0;
      white-space: pre-wrap;
      word-break: break-word;
      color: var(--text);
    }

    .auto-muted-p {
      margin: 0;
      color: var(--text-muted);
    }

    .auto-ai-section {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }
  `,
  template: `
    <div class="ops-page">
      <z-page-header
        title="Automationen &amp; Zeitpläne"
        sub="Hintergrund-Jobs für Code-Graph-Updates, Cross-Repo-Qualitäts-Checks, Sicherheits-Handoffs &amp; wiederkehrende KI-Prüfungen"
      >
        <button
          zBtn="ghost"
          size="sm"
          type="button"
          [loading]="loading()"
          (click)="refresh()"
        >
          <z-icon name="refresh" size="sm" />
          Aktualisieren
        </button>
      </z-page-header>

      @if (!state.selectedWorkspace()) {
        <z-panel title="Kein Projekt ausgewählt" headingLevel="2">
          <z-empty-state title="Wähle zuerst ein Projekt aus">
            Um Hintergrund-Automationen und Zeitpläne einzurichten, wähle links ein Projekt oder lege ein neues Projekt im Assistenten an.
            <a zBtn="primary" routerLink="/setup" zEmptyAction>
              <z-icon name="rocket_launch" size="sm" />
              Projekt einrichten
            </a>
          </z-empty-state>
        </z-panel>
      } @else {
        @let ws = state.selectedWorkspace()!;

        @if (loadError(); as err) {
          <z-alert status="danger" title="Automationen konnten nicht geladen werden" icon="error">
            {{ err }}
            <button zBtn="secondary" size="sm" type="button" zAlertAction (click)="refresh()">
              Erneut laden
            </button>
          </z-alert>
        }

        <!-- 1. 1-Klick Vorlagen („Schnell aktivieren“) -->
        <z-panel title="1-Klick Vorlagen („Schnell aktivieren“)" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            <z-badge status="neutral">4 Vorlagen · {{ ws.name }}</z-badge>
          </div>

          <div class="auto-preset-grid">
            @for (preset of presets; track preset.id) {
              <article class="auto-preset-card">
                <div class="auto-preset-head">
                  <span class="auto-preset-icon" aria-hidden="true">
                    <z-icon [name]="preset.icon" size="sm" />
                  </span>
                  <z-badge [status]="preset.badgeStatus">{{ preset.badge }}</z-badge>
                </div>

                <div class="auto-preset-body">
                  <h3 class="title-sm auto-preset-title">{{ preset.name }}</h3>
                  <p class="body-sm auto-preset-desc">{{ preset.description }}</p>
                </div>

                <div class="auto-preset-actions">
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [loading]="creatingPresetId() === preset.id"
                    [disabled]="creatingPresetId() !== ''"
                    (click)="activatePreset(preset)"
                  >
                    <z-icon name="bolt" size="sm" />
                    Schnell aktivieren
                  </button>
                  @if (isPresetInstalled(preset)) {
                    <z-badge status="success" [dot]="true">Aktiviert</z-badge>
                  }
                </div>
              </article>
            }
          </div>
        </z-panel>

        <!-- 2. Eigene Automation erstellen -->
        <z-panel title="Eigene Automation erstellen" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            <z-badge status="info">{{ kindLabel(formKind()) }}</z-badge>
          </div>

          <form class="z-stack" (ngSubmit)="createCustomAutomation()">
            @if (formError(); as fErr) {
              <z-alert status="danger" title="Eingabe prüfen" icon="error">
                {{ fErr }}
              </z-alert>
            }

            <div class="ops-form-row">
              <z-field label="Name der Automation" for="auto-name">
                <input
                  zInput
                  id="auto-name"
                  name="autoName"
                  [ngModel]="formName()"
                  (ngModelChange)="formName.set($event)"
                  placeholder="z. B. Nächtlicher AI-Readiness-Audit"
                  required
                />
              </z-field>

              <z-field label="Typ" for="auto-kind">
                <z-select>
                  <select
                    id="auto-kind"
                    name="autoKind"
                    [ngModel]="formKind()"
                    (ngModelChange)="onKindChange($event)"
                  >
                    <option value="graph_refresh">Code-Graph-Refresh (graph_refresh)</option>
                    <option value="quality_gate">Qualitäts-Gate (quality_gate)</option>
                    <option value="repo_audit">Repo-Readiness-Audit (repo_audit)</option>
                    <option value="safety_handoff">Sicherheits-Handoff (safety_handoff)</option>
                    <option value="custom_prompt">Eigener KI-Prompt (custom_prompt)</option>
                  </select>
                </z-select>
              </z-field>

              <z-field label="Intervall (Minuten)" for="auto-interval">
                <z-select>
                  <select
                    id="auto-interval"
                    name="autoIntervalPreset"
                    [ngModel]="formIntervalPreset()"
                    (ngModelChange)="formIntervalPreset.set($event)"
                  >
                    @for (opt of intervalOptions; track opt.value) {
                      <option [value]="opt.value">{{ opt.label }}</option>
                    }
                  </select>
                </z-select>
              </z-field>

              @if (formIntervalPreset() === 'custom') {
                <z-field
                  label="Freies Intervall (Min.)"
                  for="auto-interval-custom"
                  hint="Mindestens 1 Minute"
                >
                  <input
                    zInput
                    mono
                    type="number"
                    min="1"
                    max="43200"
                    id="auto-interval-custom"
                    name="autoCustomInterval"
                    [ngModel]="formCustomInterval()"
                    (ngModelChange)="formCustomInterval.set(+$event)"
                  />
                </z-field>
              }

              @if ((ws.layers?.length ?? 0) > 0) {
                <z-field label="Ziel-Ebene / Repo (optional)" for="auto-layer">
                  <z-select>
                    <select
                      id="auto-layer"
                      name="autoLayer"
                      [ngModel]="formLayerId()"
                      (ngModelChange)="formLayerId.set($event)"
                    >
                      <option value="">Gesamt-Projekt ({{ ws.name }})</option>
                      @for (layer of ws.layers!; track layer.id) {
                        <option [value]="layer.id">
                          {{ layer.name }} ({{ layer.role || layer.id }})
                        </option>
                      }
                    </select>
                  </z-select>
                </z-field>
              }
            </div>

            @if (formKind() === 'custom_prompt') {
              <div class="auto-ai-section">
                <z-field
                  label="KI-Prompt"
                  for="auto-prompt"
                  hint="Wird in jedem geplanten Lauf automatisch im ausgewählten Projekt bzw. Layer ausgeführt."
                >
                  <textarea
                    zInput
                    id="auto-prompt"
                    name="autoPrompt"
                    rows="3"
                    [ngModel]="formPrompt()"
                    (ngModelChange)="formPrompt.set($event)"
                    placeholder="z. B. Prüfe offene TODOs, veraltete Abhängigkeiten und Sicherheitsrisiken und fasse kritische Funde kurz zusammen."
                  ></textarea>
                </z-field>

                <div class="ops-form-row">
                  <z-field label="Provider (optional)" for="auto-provider">
                    <z-select>
                      <select
                        id="auto-provider"
                        name="autoProvider"
                        [ngModel]="formProvider()"
                        (ngModelChange)="onProviderChange($event)"
                      >
                        <option value="">Provider: Standard ({{ ws.defaultProvider || 'Auto' }})</option>
                        <option value="antigravity">Antigravity (agy)</option>
                        <option value="claude-code">Claude Code (claude)</option>
                        <option value="codex">Codex CLI (codex)</option>
                        <option value="gemini-cli">Gemini CLI (gemini)</option>
                        <option value="custom">Custom CLI</option>
                      </select>
                    </z-select>
                  </z-field>

                  <z-field label="Modell (optional)" for="auto-model">
                    @if (availableModels().length > 0) {
                      <z-select>
                        <select
                          id="auto-model"
                          name="autoModel"
                          [ngModel]="formModel()"
                          (ngModelChange)="formModel.set($event)"
                        >
                          <option value="">Modell: Auto</option>
                          @if (!hasSelectedModelInList()) {
                            <option [value]="formModel()">{{ formModel() }}</option>
                          }
                          @for (m of availableModels(); track m.id) {
                            <option [value]="m.id">{{ formatModelOption(m) }}</option>
                          }
                        </select>
                      </z-select>
                    } @else {
                      <input
                        zInput
                        mono
                        id="auto-model"
                        name="autoModel"
                        [ngModel]="formModel()"
                        (ngModelChange)="formModel.set($event)"
                        placeholder="z. B. gemini-4-hydrogen"
                      />
                    }
                  </z-field>

                  <z-field label="Effort (optional)" for="auto-effort">
                    <z-select>
                      <select
                        id="auto-effort"
                        name="autoEffort"
                        [ngModel]="formEffort()"
                        (ngModelChange)="formEffort.set($event)"
                      >
                        <option value="">Effort: Auto</option>
                        <option value="low">Low</option>
                        <option value="medium">Medium</option>
                        <option value="high">High</option>
                        <option value="xhigh">XHigh</option>
                      </select>
                    </z-select>
                  </z-field>
                </div>
              </div>
            }

            <div class="auto-form-actions">
              <div class="auto-toggle-wrap">
                <z-toggle
                  [checked]="formEnabled()"
                  (checkedChange)="formEnabled.set($event)"
                  ariaLabel="Automation direkt nach dem Erstellen aktivieren"
                />
                <span class="body-sm z-muted">
                  {{ formEnabled() ? 'Direkt aktiviert' : 'Pausiert anlegen' }}
                </span>
              </div>

              <button
                zBtn="primary"
                size="sm"
                type="submit"
                [loading]="creatingCustom()"
                [disabled]="creatingCustom()"
              >
                <z-icon name="add_circle" size="sm" />
                Automation erstellen
              </button>
            </div>
          </form>
        </z-panel>

        <!-- 3. Aktive & geplante Automationen -->
        <z-panel title="Aktive &amp; geplante Automationen" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            <z-badge [status]="enabledCount() > 0 ? 'success' : 'neutral'" [dot]="true">
              {{ enabledCount() }} aktiv
            </z-badge>
            <z-badge status="neutral">{{ schedules().length }} gesamt</z-badge>
          </div>

          @if (schedules().length === 0) {
            <z-empty-state title="Noch keine Automationen eingerichtet">
              Nutze eine der 1-Klick Vorlagen oben oder erstelle deinen eigenen Zeitplan für Graph-Updates, Qualitäts-Gates, Sicherheits-Handoffs oder KI-Prüfungen.
              <button
                zBtn="primary"
                type="button"
                zEmptyAction
                [loading]="creatingPresetId() === presets[0].id"
                (click)="activatePreset(presets[0])"
              >
                <z-icon name="bolt" size="sm" />
                Stündlichen Graph-Refresh aktivieren
              </button>
            </z-empty-state>
          } @else {
            <div class="auto-list">
              @for (task of schedules(); track task.id) {
                <article
                  class="auto-card"
                  [class.auto-card--ok]="task.lastStatus === 'ok'"
                  [class.auto-card--error]="task.lastStatus === 'error'"
                  [class.auto-card--running]="task.lastStatus === 'running'"
                  [class.auto-card--paused]="!task.enabled"
                >
                  <div class="auto-card__head">
                    <div class="auto-card__title-group">
                      <div class="z-cluster">
                        <span class="title-sm">{{ task.name }}</span>
                        <z-badge [status]="kindBadgeStatus(task.kind)">
                          {{ kindLabel(task.kind) }}
                        </z-badge>
                        <z-badge status="neutral">
                          alle {{ task.intervalMinutes }} Min
                        </z-badge>
                        <z-badge [status]="statusBadgeStatus(task.lastStatus)" [dot]="true">
                          {{ statusLabel(task.lastStatus) }}
                        </z-badge>
                        @if (task.layerId) {
                          <z-badge status="neutral">
                            Ebene: {{ layerDisplayName(task.layerId) }}
                          </z-badge>
                        }
                        @if (task.kind === 'custom_prompt' && (task.provider || task.model || task.effort)) {
                          <z-badge status="info">
                            {{ formatAiBadge(task) }}
                          </z-badge>
                        }
                      </div>

                      <div class="auto-meta-row caption">
                        <span class="auto-meta-item z-mono">
                          <z-icon name="repeat" size="sm" />
                          {{ task.runCount }}× ausgeführt
                        </span>
                        <span class="auto-meta-item z-mono">
                          <z-icon name="history" size="sm" />
                          Letzter Lauf: {{ formatTimestamp(task.lastRunAt) }}
                        </span>
                        <span class="auto-meta-item z-mono">
                          <z-icon name="schedule" size="sm" />
                          Nächster Lauf: {{ task.enabled ? formatTimestamp(task.nextRunAt) : 'Pausiert' }}
                        </span>
                      </div>
                    </div>

                    <div class="auto-card__controls">
                      <div class="auto-toggle-wrap">
                        <z-toggle
                          [checked]="task.enabled"
                          [disabled]="togglingId() === task.id"
                          (checkedChange)="toggleTaskEnabled(task, $event)"
                          [ariaLabel]="'Automation ' + task.name + ' aktivieren oder pausieren'"
                        />
                        <span class="caption z-muted">
                          {{ task.enabled ? 'Aktiv' : 'Pausiert' }}
                        </span>
                      </div>

                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        [loading]="runningId() === task.id"
                        [disabled]="runningId() === task.id || task.lastStatus === 'running'"
                        (click)="runNow(task)"
                      >
                        <z-icon name="play_arrow" size="sm" />
                        Jetzt ausführen
                      </button>

                      <button
                        zBtn="danger"
                        size="sm"
                        type="button"
                        [loading]="deletingId() === task.id"
                        [disabled]="deletingId() === task.id"
                        (click)="deleteTask(task)"
                      >
                        <z-icon name="delete_outline" size="sm" />
                        Löschen
                      </button>
                    </div>
                  </div>

                  @if (task.lastSummary) {
                    <p
                      class="auto-summary-box body-sm"
                      [class.auto-summary-box--error]="task.lastStatus === 'error'"
                    >
                      {{ task.lastSummary }}
                    </p>
                  }

                  @if (task.kind === 'custom_prompt' && task.prompt) {
                    <p class="auto-prompt-box caption">
                      <strong>Prompt:</strong> {{ task.prompt }}
                    </p>
                  }

                  <z-disclosure
                    [title]="'Verlauf (' + (task.history?.length ?? 0) + ')'"
                    [summary]="historySummary(task)"
                    [open]="isHistoryOpen(task.id)"
                    (openChange)="setHistoryOpen(task.id, $event)"
                  >
                    @let logs = recentHistory(task);
                    @if (logs.length === 0) {
                      <p class="body-sm auto-muted-p" style="padding-top: var(--space-2);">
                        Noch keine Ausführungen protokolliert.
                      </p>
                    } @else {
                      <div class="auto-history-list">
                        @for (entry of logs; track entry.timestamp + ':' + $index) {
                          <div
                            class="auto-history-row"
                            [class.auto-history-row--error]="!entry.ok"
                          >
                            <div class="auto-history-row__head">
                              <div class="z-cluster">
                                <z-badge [status]="entry.ok ? 'success' : 'danger'" [dot]="true">
                                  {{ entry.ok ? 'OK' : 'Fehler' }}
                                </z-badge>
                                <span class="caption z-mono z-muted">
                                  {{ formatTimestamp(entry.timestamp) }}
                                </span>
                              </div>
                              <span class="caption z-mono z-subtle">
                                {{ formatDurationSec(entry.durationSec) }}
                              </span>
                            </div>
                            <p class="auto-history-summary body-sm">
                              {{ entry.summary || '(Keine Zusammenfassung)' }}
                            </p>
                          </div>
                        }
                      </div>
                    }
                  </z-disclosure>
                </article>
              }
            </div>
          }
        </z-panel>
      }
    </div>
  `,
})
export class AutomationsComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  readonly presets = AUTOMATION_PRESETS;
  readonly intervalOptions = INTERVAL_OPTIONS;

  readonly schedules = signal<ScheduledTask[]>([]);
  readonly loading = signal<boolean>(false);
  readonly loadError = signal<string>('');

  readonly creatingPresetId = signal<string>('');
  readonly creatingCustom = signal<boolean>(false);
  readonly togglingId = signal<string>('');
  readonly runningId = signal<string>('');
  readonly deletingId = signal<string>('');
  readonly expandedHistory = signal<Record<string, boolean>>({});

  // Custom form state
  readonly formName = signal<string>('');
  readonly formKind = signal<AutomationKind>('graph_refresh');
  readonly formIntervalPreset = signal<string>('60');
  readonly formCustomInterval = signal<number>(45);
  readonly formLayerId = signal<string>('');
  readonly formPrompt = signal<string>('');
  readonly formProvider = signal<string>('');
  readonly formModel = signal<string>('');
  readonly formEffort = signal<string>('');
  readonly formEnabled = signal<boolean>(true);
  readonly formError = signal<string>('');

  private readonly decimalFmt = new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 0,
    maximumFractionDigits: 1,
  });

  private loadSeq = 0;

  readonly enabledCount = computed<number>(
    () => this.schedules().filter((s) => s.enabled).length,
  );

  readonly effectiveProvider = computed<string>(() => {
    const selected = this.formProvider().trim();
    if (selected) return selected;
    return this.state.selectedWorkspace()?.defaultProvider || this.state.activeProvider() || '';
  });

  readonly availableModels = computed<ModelOption[]>(() => {
    const provId = this.effectiveProvider();
    if (!provId) return [];
    const provider = this.state.providers().find((p) => p.id === provId);
    if (provider?.models && provider.models.length > 0) {
      return provider.models;
    }
    if (provId === 'antigravity') {
      return [...ANTIGRAVITY_FALLBACK_MODELS];
    }
    return [];
  });

  readonly hasSelectedModelInList = computed<boolean>(() => {
    const id = this.formModel().trim();
    return !id || this.availableModels().some((m) => m.id === id);
  });

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const wsId = ws?.id ?? '';
      untracked(() => {
        this.onWorkspaceChanged(wsId);
      });
    });
  }

  private onWorkspaceChanged(wsId: string): void {
    this.loadError.set('');
    this.formError.set('');
    this.formLayerId.set('');
    this.expandedHistory.set({});

    if (!wsId) {
      this.schedules.set([]);
      return;
    }

    void this.loadSchedules(wsId);
  }

  async refresh(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    await this.loadSchedules(ws.id);
  }

  private async loadSchedules(workspaceId: string): Promise<void> {
    const seq = ++this.loadSeq;
    this.loading.set(true);
    this.loadError.set('');
    try {
      const res = await this.api.listAutomations(workspaceId);
      if (seq !== this.loadSeq) return;
      this.schedules.set(res.schedules ?? []);
    } catch (err: unknown) {
      if (seq !== this.loadSeq) return;
      this.loadError.set(
        this.extractError(err, 'Automationen konnten nicht geladen werden.'),
      );
    } finally {
      if (seq === this.loadSeq) {
        this.loading.set(false);
      }
    }
  }

  isPresetInstalled(preset: AutomationPreset): boolean {
    return this.schedules().some(
      (s) => s.kind === preset.kind && s.name === preset.name,
    );
  }

  async activatePreset(preset: AutomationPreset): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.creatingPresetId()) return;

    this.creatingPresetId.set(preset.id);
    try {
      const res = await this.api.createAutomation(ws.id, {
        name: preset.name,
        kind: preset.kind,
        intervalMinutes: preset.intervalMinutes,
        enabled: true,
        provider: preset.provider,
        model: preset.model,
        effort: preset.effort,
        prompt: preset.prompt,
      });
      this.upsertSchedule(res.schedule);
      this.toast.success(`Automation „${res.schedule.name}“ aktiviert.`);
    } catch (err: unknown) {
      this.toast.error(
        this.extractError(err, `Vorlage „${preset.name}“ konnte nicht erstellt werden.`),
      );
    } finally {
      this.creatingPresetId.set('');
    }
  }

  onKindChange(kind: AutomationKind): void {
    this.formKind.set(kind);
    this.formError.set('');
  }

  onProviderChange(provider: string): void {
    this.formProvider.set(provider);
    const models = this.availableModels();
    if (this.formModel() && models.length > 0 && !models.some((m) => m.id === this.formModel())) {
      this.formModel.set('');
    }
  }

  async createCustomAutomation(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.creatingCustom()) return;

    const name = this.formName().trim();
    if (!name) {
      this.formError.set('Bitte gib einen Namen für die Automation ein.');
      return;
    }

    const intervalMinutes =
      this.formIntervalPreset() === 'custom'
        ? Math.floor(Number(this.formCustomInterval()))
        : Number(this.formIntervalPreset());

    if (!Number.isFinite(intervalMinutes) || intervalMinutes < 1) {
      this.formError.set('Das Intervall muss mindestens 1 Minute betragen.');
      return;
    }

    const kind = this.formKind();
    const prompt = this.formPrompt().trim();
    if (kind === 'custom_prompt' && !prompt) {
      this.formError.set('Für den Typ „Eigener KI-Prompt“ ist ein Prompt erforderlich.');
      return;
    }

    this.formError.set('');
    this.creatingCustom.set(true);
    try {
      const payload: {
        name: string;
        kind: AutomationKind;
        intervalMinutes: number;
        enabled?: boolean;
        layerId?: string;
        prompt?: string;
        provider?: string;
        model?: string;
        effort?: string;
      } = {
        name,
        kind,
        intervalMinutes,
        enabled: this.formEnabled(),
      };

      const layerId = this.formLayerId().trim();
      if (layerId) {
        payload.layerId = layerId;
      }

      if (kind === 'custom_prompt') {
        payload.prompt = prompt;
        const provider = this.formProvider().trim();
        const model = this.formModel().trim();
        const effort = this.formEffort().trim();
        if (provider) payload.provider = provider;
        if (model) payload.model = model;
        if (effort) payload.effort = effort;
      }

      const res = await this.api.createAutomation(ws.id, payload);
      this.upsertSchedule(res.schedule);
      this.formName.set('');
      this.formPrompt.set('');
      this.toast.success(`Automation „${res.schedule.name}“ erstellt.`);
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Automation konnte nicht erstellt werden.');
      this.formError.set(msg);
      this.toast.error(msg);
    } finally {
      this.creatingCustom.set(false);
    }
  }

  async toggleTaskEnabled(task: ScheduledTask, enabled: boolean): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.togglingId() === task.id) return;

    this.togglingId.set(task.id);
    try {
      const res = await this.api.updateAutomation(ws.id, task.id, { enabled });
      this.upsertSchedule(res.schedule);
      this.toast.success(
        `Automation „${res.schedule.name}“ ${res.schedule.enabled ? 'aktiviert' : 'pausiert'}.`,
      );
    } catch (err: unknown) {
      this.toast.error(
        this.extractError(err, `Status von „${task.name}“ konnte nicht geändert werden.`),
      );
    } finally {
      this.togglingId.set('');
    }
  }

  async runNow(task: ScheduledTask): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.runningId() === task.id) return;

    this.runningId.set(task.id);
    try {
      const res = await this.api.runAutomationNow(ws.id, task.id);
      this.upsertSchedule(res.schedule);
      if (res.schedule.lastStatus === 'error') {
        this.toast.error(
          `Ausführung von „${res.schedule.name}“ fehlgeschlagen.`,
        );
      } else {
        this.toast.success(`Automation „${res.schedule.name}“ wurde gestartet bzw. ausgeführt.`);
      }
    } catch (err: unknown) {
      this.toast.error(
        this.extractError(err, `„${task.name}“ konnte nicht sofort ausgeführt werden.`),
      );
    } finally {
      this.runningId.set('');
    }
  }

  async deleteTask(task: ScheduledTask): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.deletingId() === task.id) return;

    this.deletingId.set(task.id);
    try {
      await this.api.deleteAutomation(ws.id, task.id);
      this.schedules.update((list) => list.filter((item) => item.id !== task.id));
      this.toast.success(`Automation „${task.name}“ gelöscht.`);
    } catch (err: unknown) {
      this.toast.error(
        this.extractError(err, `Automation „${task.name}“ konnte nicht gelöscht werden.`),
      );
    } finally {
      this.deletingId.set('');
    }
  }

  isHistoryOpen(taskId: string): boolean {
    return Boolean(this.expandedHistory()[taskId]);
  }

  setHistoryOpen(taskId: string, open: boolean): void {
    this.expandedHistory.update((prev) => ({ ...prev, [taskId]: open }));
  }

  recentHistory(task: ScheduledTask): AutomationRunLog[] {
    const list = task.history ?? [];
    if (list.length <= 1) return list;
    return [...list].sort(
      (a, b) => new Date(b.timestamp).getTime() - new Date(a.timestamp).getTime(),
    );
  }

  historySummary(task: ScheduledTask): string {
    const logs = this.recentHistory(task);
    if (logs.length === 0) return 'Keine Läufe protokolliert';
    const latest = logs[0];
    return `Letzter Eintrag: ${latest.ok ? 'OK' : 'Fehler'} · ${this.formatTimestamp(latest.timestamp)}`;
  }

  kindLabel(kind: AutomationKind): string {
    switch (kind) {
      case 'graph_refresh':
        return 'Graph-Refresh';
      case 'quality_gate':
        return 'Qualitäts-Gate';
      case 'repo_audit':
        return 'Repo-Audit';
      case 'safety_handoff':
        return 'Sicherheits-Handoff';
      case 'custom_prompt':
        return 'KI-Prompt';
    }
  }

  kindBadgeStatus(kind: AutomationKind): ZBadgeStatus {
    switch (kind) {
      case 'graph_refresh':
        return 'info';
      case 'quality_gate':
        return 'success';
      case 'repo_audit':
        return 'neutral';
      case 'safety_handoff':
        return 'warning';
      case 'custom_prompt':
        return 'info';
    }
  }

  statusBadgeStatus(status: ScheduledTask['lastStatus']): ZBadgeStatus {
    if (status === 'ok') return 'success';
    if (status === 'error') return 'danger';
    if (status === 'running') return 'info';
    return 'neutral';
  }

  statusLabel(status: ScheduledTask['lastStatus']): string {
    if (status === 'ok') return 'OK';
    if (status === 'error') return 'Fehler';
    if (status === 'running') return 'Läuft';
    return 'Ausstehend';
  }

  layerDisplayName(layerId: string): string {
    const ws = this.state.selectedWorkspace();
    const found = ws?.layers?.find((l) => l.id === layerId);
    return found ? found.name : layerId;
  }

  formatAiBadge(task: ScheduledTask): string {
    const parts: string[] = [];
    if (task.provider) parts.push(task.provider);
    if (task.model) parts.push(task.model);
    if (task.effort) parts.push(task.effort);
    return parts.join(' · ');
  }

  formatModelOption(m: ModelOption): string {
    return m.tier ? `${m.label} (${m.tier})` : m.label;
  }

  formatDurationSec(seconds: number | undefined | null): string {
    if (seconds === undefined || seconds === null || !Number.isFinite(seconds) || seconds < 0) {
      return '0\u00a0s';
    }
    if (seconds < 60) {
      return `${this.decimalFmt.format(seconds)}\u00a0s`;
    }
    const mins = Math.floor(seconds / 60);
    const rem = Math.round(seconds % 60);
    return rem > 0 ? `${mins}\u00a0m\u00a0${rem}\u00a0s` : `${mins}\u00a0m`;
  }

  formatTimestamp(ts: string | undefined | null): string {
    if (!ts) return '—';
    const d = new Date(ts);
    if (Number.isNaN(d.getTime())) return ts;
    return d.toLocaleString('de-DE', {
      day: '2-digit',
      month: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    });
  }

  private upsertSchedule(schedule: ScheduledTask): void {
    this.schedules.update((list) => {
      const idx = list.findIndex((item) => item.id === schedule.id);
      if (idx >= 0) {
        return list.map((item, i) => (i === idx ? schedule : item));
      }
      return [schedule, ...list];
    });
  }

  private extractError(err: unknown, fallback: string): string {
    if (typeof err === 'object' && err !== null) {
      const e = err as { error?: { error?: string; message?: string } | string; message?: string };
      if (typeof e.error === 'string' && e.error.trim()) return e.error.trim();
      if (typeof e.error === 'object' && e.error !== null) {
        if (typeof e.error.error === 'string' && e.error.error.trim()) return e.error.error.trim();
        if (typeof e.error.message === 'string' && e.error.message.trim()) return e.error.message.trim();
      }
      if (typeof e.message === 'string' && e.message.trim()) return e.message.trim();
    }
    return fallback;
  }
}
