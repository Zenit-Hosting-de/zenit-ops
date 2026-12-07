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
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZDialog,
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
import { extractError } from '../../core/utils/error.util';
import {
  AgentFile,
  AutomationKind,
  AutomationRunLog,
  BusEvent,
  ModelOption,
  ProjectScript,
  ScheduledTask,
  WebhookConfig,
  WebhookDelivery,
} from '../../core/models';

type ExtendedAutomationKind = AutomationKind | 'pipeline' | 'script' | 'webhook' | 'ssh_check' | 'deploy';

interface ExtendedScheduledTask extends Omit<ScheduledTask, 'kind'> {
  kind: ExtendedAutomationKind;
  cronExpr?: string;
  timeoutMinutes?: number;
  scriptId?: string;
  subagent?: string;
}

interface AutomationCreatePayload {
  name: string;
  kind: ExtendedAutomationKind;
  intervalMinutes: number;
  cronExpr?: string;
  timeoutMinutes?: number;
  enabled?: boolean;
  layerId?: string;
  prompt?: string;
  scriptId?: string;
  subagent?: string;
  provider?: string;
  model?: string;
  effort?: string;
  triggerEvent?: string;
  onSuccessTaskId?: string;
  onFailureTaskId?: string;
  notifyWebhookUrl?: string;
  notifyOn?: string;
}

interface AutomationPatchPayload {
  name?: string;
  intervalMinutes?: number;
  cronExpr?: string;
  timeoutMinutes?: number;
  enabled?: boolean;
  layerId?: string;
  prompt?: string;
  scriptId?: string;
  subagent?: string;
  provider?: string;
  model?: string;
  effort?: string;
  triggerEvent?: string;
  onSuccessTaskId?: string;
  onFailureTaskId?: string;
  notifyWebhookUrl?: string;
  notifyOn?: string;
}

interface WorkflowChainView {
  root: ExtendedScheduledTask;
  steps: ExtendedScheduledTask[];
  failureTargets: string[];
  hasWebhookAlert: boolean;
}

interface AutomationPreset {
  id: string;
  name: string;
  description: string;
  icon: string;
  badge: string;
  badgeStatus: ZBadgeStatus;
  kind: ExtendedAutomationKind;
  intervalMinutes: number;
  provider?: string;
  model?: string;
  effort?: string;
  prompt?: string;
  triggerEvent?: string;
}

interface IntervalOption {
  value: string;
  label: string;
}

interface CronPreset {
  label: string;
  expr: string;
}

const CRON_PRESETS: readonly CronPreset[] = [
  { label: 'Stündlich (0 * * * *)', expr: '0 * * * *' },
  { label: 'Werktags 09:00 (0 9 * * 1-5)', expr: '0 9 * * 1-5' },
  { label: 'Alle 30 Min (*/30 * * * *)', expr: '*/30 * * * *' },
  { label: 'Täglich 02:00 (0 2 * * *)', expr: '0 2 * * *' },
];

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
      'Überwacht alle 30 Minuten den Kontext-Druck und erzeugt bei Bedarf automatisch ein frisches .agent/HANDOFF.md.',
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
  {
    id: 'ssh-health-zenitd-dev',
    name: 'SSH Health-Check (zenitd-dev)',
    description:
      'Prüft alle 15 Minuten per SSH auf zenitd-dev, ob der zenitd-Daemon aktiv läuft (systemctl is-active zenitd).',
    icon: 'monitor_heart',
    badge: 'alle 15 Min · SSH',
    badgeStatus: 'warning',
    kind: 'ssh_check',
    intervalMinutes: 15,
    prompt: 'zenitd-dev | systemctl is-active zenitd',
  },
  {
    id: 'auto-dev-deploy-after-pipeline',
    name: 'Auto-Dev-Deploy nach Pipeline',
    description:
      'Startet nach jedem Pipeline-Abschluss automatisch den Dev-Deploy (Standard: dev:dry-run — im Editor auf „dev“ für Live-Deploy umstellbar).',
    icon: 'rocket_launch',
    badge: 'Event: Pipeline → Dev',
    badgeStatus: 'info',
    kind: 'deploy',
    intervalMinutes: 60,
    triggerEvent: 'pipeline.completed',
    prompt: 'dev:dry-run',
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

    .auto-cron-block {
      display: grid;
      gap: var(--space-2);
    }

    .auto-cron-presets {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-1);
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

    .auto-card--editing {
      border-color: var(--info);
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

    .auto-edit-box {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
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

    .auto-flow-chain {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-sm);
    }

    .auto-flow-arrow {
      color: var(--text-muted);
      font-family: var(--font-mono);
    }

    .auto-event-sim {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3);
      margin-bottom: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-md);
    }

    .auto-event-sim__controls {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .auto-canvas {
      display: grid;
      gap: var(--space-2);
      margin-bottom: var(--space-3);
      padding: var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .auto-canvas-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .auto-canvas-nodes {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      min-width: 0;
      flex: 1 1 320px;
    }

    .auto-canvas-node {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-1) var(--space-2);
      background: var(--surface);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-sm);
      max-width: 100%;
    }

    .auto-canvas-node--trigger {
      border-left-color: var(--accent);
    }

    .auto-canvas-node--ok {
      border-left-color: var(--success);
    }

    .auto-canvas-node--error {
      border-left-color: var(--danger);
    }

    .auto-canvas-node--running {
      border-left-color: var(--info);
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
            <z-badge status="neutral">{{ presets.length }} Vorlagen · {{ ws.name }}</z-badge>
          </div>

          <div class="auto-preset-grid">
            @for (preset of presets; track preset.id) {
              @let installed = isPresetInstalled(preset);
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
                    [zBtn]="installed ? 'secondary' : 'primary'"
                    size="sm"
                    type="button"
                    [loading]="creatingPresetId() === preset.id"
                    [disabled]="creatingPresetId() !== ''"
                    (click)="activatePreset(preset)"
                  >
                    <z-icon [name]="installed ? 'add' : 'bolt'" size="sm" />
                    {{ installed ? 'Erneut anlegen' : 'Schnell aktivieren' }}
                  </button>
                  @if (installed) {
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
                  placeholder="z. B. zenitd-dev Health-Check"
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
                    <option value="pipeline">Multi-Repo Pipeline (pipeline)</option>
                    <option value="script">Projekt-Skript (script)</option>
                    <option value="webhook">Webhook POST / n8n (webhook)</option>
                    <option value="ssh_check">SSH Health-Check (ssh_check)</option>
                    <option value="deploy">Auto-Deploy / Release (deploy)</option>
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
                  hint="5 bis 10080 Minuten"
                >
                  <input
                    zInput
                    mono
                    type="number"
                    min="5"
                    max="10080"
                    id="auto-interval-custom"
                    name="autoCustomInterval"
                    [ngModel]="formCustomInterval()"
                    (ngModelChange)="formCustomInterval.set(+$event)"
                  />
                </z-field>
              }

              <z-field
                label="Timeout (Min., optional)"
                for="auto-timeout"
                hint="1–180 Min. (Standard: 15)"
              >
                <input
                  zInput
                  mono
                  type="number"
                  min="1"
                  max="180"
                  id="auto-timeout"
                  name="autoTimeoutMinutes"
                  [ngModel]="formTimeoutMinutes()"
                  (ngModelChange)="formTimeoutMinutes.set($event)"
                  placeholder="15"
                />
              </z-field>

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

            <!-- Cron-Ausdruck + Preset-Pills -->
            <div class="auto-cron-block">
              <div class="ops-form-row">
                <z-field
                  label="Cron-Ausdruck (optional — überschreibt Intervall, 5 Felder UTC)"
                  for="auto-cron"
                  hint="Format: Minute Stunde Tag Monat Wochentag (z. B. 0 9 * * 1-5)"
                >
                  <div class="ops-inline-input">
                    <input
                      zInput
                      mono
                      id="auto-cron"
                      name="autoCronExpr"
                      [ngModel]="formCronExpr()"
                      (ngModelChange)="formCronExpr.set($event)"
                      placeholder="Leer = Intervall verwenden · z. B. 0 9 * * 1-5"
                    />
                    @if (formCronExpr().trim()) {
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        (click)="formCronExpr.set('')"
                      >
                        Leeren
                      </button>
                    }
                  </div>
                </z-field>
              </div>

              <div class="auto-cron-presets" role="group" aria-label="Cron-Vorlagen">
                <span class="caption z-muted">Schnellauswahl:</span>
                @for (cp of cronPresets; track cp.expr) {
                  <button
                    [zBtn]="formCronExpr().trim() === cp.expr ? 'primary' : 'secondary'"
                    size="sm"
                    type="button"
                    (click)="formCronExpr.set(cp.expr)"
                  >
                    {{ cp.label }}
                  </button>
                }
              </div>
            </div>

            @if (formKind() === 'deploy') {
              <z-field
                label="Deploy-Umgebung &amp; Modus"
                for="auto-deploy-spec"
                hint="z. B. dev, dev:dry-run, staging, prod:dry-run oder prod | v1.0.0 — nutzt den letzten abgeschlossenen Pipeline-Lauf."
              >
                <input
                  zInput
                  mono
                  id="auto-deploy-spec"
                  name="autoDeploySpec"
                  [ngModel]="formPrompt()"
                  (ngModelChange)="formPrompt.set($event)"
                  placeholder="dev:dry-run"
                />
              </z-field>
            }

            @if (formKind() === 'webhook') {
              <z-field
                label="Webhook-URL (HTTP POST JSON)"
                for="auto-webhook-url"
                hint="Empfängt ein JSON-Event (taskId, taskName, workspaceId, layerId, timestamp) — ideal für n8n, Slack oder Coolify."
              >
                <input
                  zInput
                  id="auto-webhook-url"
                  name="autoWebhookUrl"
                  [mono]="true"
                  [ngModel]="formPrompt()"
                  (ngModelChange)="formPrompt.set($event)"
                  placeholder="https://n8n.example.com/webhook/zenit-ops"
                />
              </z-field>
            }

            @if (formKind() === 'ssh_check') {
              <z-field
                label="SSH-Ziel &amp; Befehl (<Host oder Gruppe> | <Befehl>)"
                for="auto-ssh-check"
                hint="Führt einen regelmäßigen Health-Check per SSH auf einem Host/einer Gruppe aus /ssh aus."
              >
                <input
                  zInput
                  id="auto-ssh-check"
                  name="autoSshCheck"
                  [mono]="true"
                  [ngModel]="formPrompt()"
                  (ngModelChange)="formPrompt.set($event)"
                  placeholder="zenitd-dev | systemctl is-active zenitd"
                />
              </z-field>
            }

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

                  <z-field label="Subagent (optional)" for="auto-subagent">
                    @if (subagents().length > 0) {
                      <z-select>
                        <select
                          id="auto-subagent"
                          name="autoSubagent"
                          [ngModel]="formSubagent()"
                          (ngModelChange)="formSubagent.set($event)"
                        >
                          <option value="">Standard-Agent (kein Subagent)</option>
                          @if (formSubagent().trim() && !hasSubagentInList(formSubagent())) {
                            <option [value]="formSubagent()">{{ formSubagent() }}</option>
                          }
                          @for (ag of subagents(); track subagentId(ag)) {
                            <option [value]="subagentId(ag)">{{ subagentLabel(ag) }}</option>
                          }
                        </select>
                      </z-select>
                    } @else {
                      <input
                        zInput
                        mono
                        id="auto-subagent"
                        name="autoSubagent"
                        [ngModel]="formSubagent()"
                        (ngModelChange)="formSubagent.set($event)"
                        placeholder="z. B. verifier oder security-auditor"
                      />
                    }
                  </z-field>
                </div>
              </div>
            }

            @if (formKind() === 'pipeline') {
              <div class="auto-ai-section">
                <z-field
                  label="Multi-Repo Pipeline Ticket / Prompt"
                  for="auto-pipe-prompt"
                  hint="Startet eine vollständige Multi-Repo-Pipeline mit diesem Auftrag (Start-Ebene über „Ziel-Ebene“ oben steuerbar)."
                >
                  <textarea
                    zInput
                    id="auto-pipe-prompt"
                    name="autoPipelinePrompt"
                    rows="3"
                    [ngModel]="formPrompt()"
                    (ngModelChange)="formPrompt.set($event)"
                    placeholder="z. B. Synchronisiere API-Contracts, führe Cross-Repo-Tests aus und prüfe offene Sicherheitsfunde."
                  ></textarea>
                </z-field>

                <div class="ops-form-row">
                  <z-field label="Verifier-Subagent (optional)" for="auto-pipe-subagent">
                    @if (subagents().length > 0) {
                      <z-select>
                        <select
                          id="auto-pipe-subagent"
                          name="autoPipeSubagent"
                          [ngModel]="formSubagent()"
                          (ngModelChange)="formSubagent.set($event)"
                        >
                          <option value="">Standard-Verifier</option>
                          @if (formSubagent().trim() && !hasSubagentInList(formSubagent())) {
                            <option [value]="formSubagent()">{{ formSubagent() }}</option>
                          }
                          @for (ag of subagents(); track subagentId(ag)) {
                            <option [value]="subagentId(ag)">{{ subagentLabel(ag) }}</option>
                          }
                        </select>
                      </z-select>
                    } @else {
                      <input
                        zInput
                        mono
                        id="auto-pipe-subagent"
                        name="autoPipeSubagent"
                        [ngModel]="formSubagent()"
                        (ngModelChange)="formSubagent.set($event)"
                        placeholder="z. B. verifier"
                      />
                    }
                  </z-field>
                </div>
              </div>
            }

            @if (formKind() === 'script') {
              <div class="auto-ai-section">
                <div class="ops-form-row">
                  <z-field
                    label="Projekt-Skript (erforderlich)"
                    for="auto-script-id"
                    hint="Wählt ein automatisch erkanntes Projekt-Skript (npm, make, go, cargo, python, docker, hook)."
                  >
                    @if (projectScripts().length > 0) {
                      <z-select>
                        <select
                          id="auto-script-id"
                          name="autoScriptId"
                          [ngModel]="formScriptId()"
                          (ngModelChange)="formScriptId.set($event)"
                        >
                          <option value="">— Skript auswählen —</option>
                          @if (formScriptId().trim() && !hasScriptInList(formScriptId())) {
                            <option [value]="formScriptId()">{{ formScriptId() }}</option>
                          }
                          @for (sc of projectScripts(); track sc.id) {
                            <option [value]="sc.id">
                              {{ sc.layerName }} · {{ sc.name }} ({{ sc.source }}) — {{ sc.command }}
                            </option>
                          }
                        </select>
                      </z-select>
                    } @else {
                      <input
                        zInput
                        mono
                        id="auto-script-id"
                        name="autoScriptId"
                        [ngModel]="formScriptId()"
                        (ngModelChange)="formScriptId.set($event)"
                        placeholder="Skript-ID aus Repos &amp; Projekt-Skripte"
                      />
                    }
                  </z-field>
                </div>
              </div>
            }

            <!-- n8n Workflow-Trigger, Verkettung & Alert-Webhook -->
            <div class="auto-ai-section">
              <div class="z-cluster">
                <z-icon name="hub" size="sm" />
                <span class="title-sm">Workflow-Trigger, Verkettung &amp; Alert-Webhook (n8n-Stil)</span>
              </div>
              <div class="ops-form-row">
                <z-field label="Auslöser (Trigger)" for="auto-trigger-event">
                  <z-select>
                    <select
                      id="auto-trigger-event"
                      name="autoTriggerEvent"
                      [ngModel]="formTriggerEvent()"
                      (ngModelChange)="formTriggerEvent.set($event)"
                    >
                      <option value="">Zeitplan / Cron (Standard)</option>
                      <option value="pipeline.completed">Event: Pipeline abgeschlossen (pipeline.completed)</option>
                      <option value="deploy.succeeded">Event: Deploy erfolgreich (deploy.succeeded)</option>
                      <option value="deploy.failed">Event: Deploy fehlgeschlagen (deploy.failed)</option>
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Bei Erfolg weiter zu (On Success)" for="auto-on-success">
                  <z-select>
                    <select
                      id="auto-on-success"
                      name="autoOnSuccess"
                      [ngModel]="formOnSuccessTaskId()"
                      (ngModelChange)="formOnSuccessTaskId.set($event)"
                    >
                      <option value="">— Kein Folge-Schritt —</option>
                      @for (t of schedules(); track t.id) {
                        <option [value]="t.id">{{ t.name }} ({{ kindLabel(t.kind) }})</option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Bei Fehler weiter zu (On Failure)" for="auto-on-failure">
                  <z-select>
                    <select
                      id="auto-on-failure"
                      name="autoOnFailure"
                      [ngModel]="formOnFailureTaskId()"
                      (ngModelChange)="formOnFailureTaskId.set($event)"
                    >
                      <option value="">— Kein Fehler-Handler —</option>
                      @for (t of schedules(); track t.id) {
                        <option [value]="t.id">{{ t.name }} ({{ kindLabel(t.kind) }})</option>
                      }
                    </select>
                  </z-select>
                </z-field>
              </div>

              <div class="ops-form-row">
                <z-field
                  label="Alert-Webhook URL (optional · Discord / Slack / n8n)"
                  for="auto-notify-url"
                >
                  <div class="ops-inline-input">
                    <input
                      zInput
                      mono
                      id="auto-notify-url"
                      name="autoNotifyWebhookUrl"
                      [ngModel]="formNotifyWebhookUrl()"
                      (ngModelChange)="formNotifyWebhookUrl.set($event)"
                      placeholder="https://discord.com/api/webhooks/... oder n8n-Webhook"
                    />
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [loading]="testingWebhook()"
                      [disabled]="!formNotifyWebhookUrl().trim() || testingWebhook()"
                      (click)="testWebhookUrl(formNotifyWebhookUrl(), formName())"
                    >
                      <z-icon name="send" size="sm" />
                      Testen
                    </button>
                  </div>
                </z-field>

                <z-field label="Webhook-Benachrichtigung bei" for="auto-notify-on">
                  <z-select>
                    <select
                      id="auto-notify-on"
                      name="autoNotifyOn"
                      [ngModel]="formNotifyOn()"
                      (ngModelChange)="formNotifyOn.set($event)"
                    >
                      <option value="error">Nur bei Fehler (Standard)</option>
                      <option value="always">Immer (Erfolg &amp; Fehler)</option>
                      <option value="success">Nur bei Erfolg</option>
                    </select>
                  </z-select>
                </z-field>
              </div>
            </div>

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
            @if (eventDrivenCount() > 0) {
              <z-badge status="warning">{{ eventDrivenCount() }} Event-Trigger</z-badge>
            }
            <z-badge status="neutral">{{ schedules().length }} gesamt</z-badge>
          </div>

          @if (eventDrivenCount() > 0) {
            <div class="auto-event-sim" aria-label="Event-Trigger Simulator">
              <div class="z-cluster">
                <z-icon name="bolt" size="sm" />
                <span class="title-sm">Event-Trigger testen (n8n-Simulator)</span>
                <span class="caption z-muted">
                  Löst alle aktivierten Automationen für das gewählte Event inkl. Folge-Ketten aus.
                </span>
              </div>
              <div class="auto-event-sim__controls">
                <z-select>
                  <select
                    aria-label="Test-Event auswählen"
                    [ngModel]="testEventName()"
                    (ngModelChange)="testEventName.set($event)"
                  >
                    <option value="deploy.succeeded">deploy.succeeded (Deploy OK)</option>
                    <option value="deploy.failed">deploy.failed (Deploy Fehler)</option>
                    <option value="pipeline.completed">pipeline.completed (Pipeline fertig)</option>
                  </select>
                </z-select>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [loading]="triggeringEvent()"
                  (click)="triggerTestEvent()"
                >
                  <z-icon name="play_arrow" size="sm" />
                  Test-Event auslösen
                </button>
              </div>
            </div>
          }

          @if (workflowChains().length > 0) {
            <div class="auto-canvas" aria-label="Visuelle Workflow-Ketten">
              <div class="z-cluster" style="justify-content: space-between;">
                <div class="z-cluster">
                  <z-icon name="account_tree" size="sm" />
                  <span class="title-sm">Visuelle Workflow-Ketten ({{ workflowChains().length }})</span>
                </div>
                <span class="caption z-muted">Automatisch aufgelöste Event- &amp; On-Success-Flows</span>
              </div>

              @for (chain of workflowChains(); track chain.root.id) {
                <div class="auto-canvas-row">
                  <div class="auto-canvas-nodes">
                    <div class="auto-canvas-node auto-canvas-node--trigger">
                      <z-icon [name]="chain.root.triggerEvent ? 'bolt' : 'schedule'" size="sm" />
                      <span class="caption z-mono">
                        {{ chain.root.triggerEvent ? triggerEventLabel(chain.root.triggerEvent) : (chain.root.cronExpr || ('alle ' + chain.root.intervalMinutes + 'm')) }}
                      </span>
                    </div>

                    @for (step of chain.steps; track step.id) {
                      <span class="auto-flow-arrow" aria-hidden="true">→</span>
                      <div
                        class="auto-canvas-node"
                        [class.auto-canvas-node--ok]="step.lastStatus === 'ok'"
                        [class.auto-canvas-node--error]="step.lastStatus === 'error'"
                        [class.auto-canvas-node--running]="step.lastStatus === 'running'"
                      >
                        <span class="body-sm">{{ step.name }}</span>
                        <z-badge [status]="statusBadgeStatus(step.lastStatus)" [dot]="true">
                          {{ statusLabel(step.lastStatus) }}
                        </z-badge>
                      </div>
                    }

                    @for (failName of chain.failureTargets; track failName) {
                      <z-badge status="danger">Fehler → {{ failName }}</z-badge>
                    }
                    @if (chain.hasWebhookAlert) {
                      <z-badge status="info">Webhook-Alert</z-badge>
                    }
                  </div>

                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    [loading]="runningId() === chain.root.id"
                    [disabled]="runningId() === chain.root.id || chain.root.lastStatus === 'running'"
                    (click)="runNow(chain.root)"
                  >
                    <z-icon name="play_arrow" size="sm" />
                    Flow starten
                  </button>
                </div>
              }
            </div>
          }

          @if (schedules().length === 0) {
            <z-empty-state title="Noch keine Automationen eingerichtet">
              Nutze eine der 1-Klick Vorlagen oben oder erstelle deinen eigenen Zeitplan für Graph-Updates, Qualitäts-Gates, Sicherheits-Handoffs, Pipelines, Projekt-Skripte oder KI-Prüfungen.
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
                  [class.auto-card--editing]="editingId() === task.id"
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
                        @if (task.cronExpr) {
                          <z-badge status="info">
                            <span class="z-mono">Cron: {{ task.cronExpr }}</span>
                          </z-badge>
                        } @else {
                          <z-badge status="neutral">
                            alle {{ task.intervalMinutes }} Min
                          </z-badge>
                        }
                        @if (task.timeoutMinutes && task.timeoutMinutes > 0) {
                          <z-badge status="neutral">
                            Timeout: {{ task.timeoutMinutes }} Min
                          </z-badge>
                        }
                        <z-badge [status]="statusBadgeStatus(task.lastStatus)" [dot]="true">
                          {{ statusLabel(task.lastStatus) }}
                        </z-badge>
                        @if (task.layerId) {
                          <z-badge status="neutral">
                            Ebene: {{ layerDisplayName(task.layerId) }}
                          </z-badge>
                        }
                        @if (task.scriptId) {
                          <z-badge status="success">
                            Skript: {{ scriptDisplayName(task.scriptId) }}
                          </z-badge>
                        }
                        @if (task.subagent) {
                          <z-badge status="info">
                            Subagent: {{ task.subagent }}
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
                          Nächster Lauf:
                          {{
                            task.triggerEvent
                              ? 'Event-basiert (' + triggerEventLabel(task.triggerEvent) + ')'
                              : task.enabled
                                ? formatTimestamp(task.nextRunAt)
                                : 'Pausiert'
                          }}
                        </span>
                      </div>

                      @if (task.triggerEvent || task.onSuccessTaskId || task.onFailureTaskId || task.notifyWebhookUrl) {
                        <div class="auto-flow-chain" aria-label="Workflow-Verkettung">
                          <z-badge [status]="task.triggerEvent ? 'warning' : 'neutral'">
                            Trigger: {{ task.triggerEvent ? triggerEventLabel(task.triggerEvent) : (task.cronExpr || ('alle ' + task.intervalMinutes + 'm')) }}
                          </z-badge>
                          <span class="auto-flow-arrow" aria-hidden="true">→</span>
                          <z-badge [status]="kindBadgeStatus(task.kind)">
                            {{ kindLabel(task.kind) }}
                          </z-badge>
                          @if (task.onSuccessTaskId) {
                            <span class="auto-flow-arrow" aria-hidden="true">→</span>
                            <z-badge status="success">
                              OK → {{ taskNameById(task.onSuccessTaskId) }}
                            </z-badge>
                          }
                          @if (task.onFailureTaskId) {
                            <span class="auto-flow-arrow" aria-hidden="true">→</span>
                            <z-badge status="danger">
                              Fehler → {{ taskNameById(task.onFailureTaskId) }}
                            </z-badge>
                          }
                          @if (task.notifyWebhookUrl) {
                            <span class="auto-flow-arrow" aria-hidden="true">→</span>
                            <z-badge status="info">
                              Webhook ({{ task.notifyOn || 'error' }})
                            </z-badge>
                          }
                        </div>
                      }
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
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        (click)="editingId() === task.id ? cancelEdit() : startEdit(task)"
                      >
                        <z-icon [name]="editingId() === task.id ? 'close' : 'edit'" size="sm" />
                        {{ editingId() === task.id ? 'Schließen' : 'Bearbeiten' }}
                      </button>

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

                  <!-- Inline Full Automation Editor -->
                  @if (editingId() === task.id) {
                    <form class="auto-edit-box" (ngSubmit)="saveEdit(task)">
                      <div class="z-cluster">
                        <span class="title-sm">Automation bearbeiten</span>
                        <z-badge [status]="kindBadgeStatus(task.kind)">{{ kindLabel(task.kind) }}</z-badge>
                      </div>

                      @if (editError(); as eErr) {
                        <z-alert status="danger" title="Eingabe prüfen" icon="error">
                          {{ eErr }}
                        </z-alert>
                      }

                      <div class="ops-form-row">
                        <z-field label="Name" [for]="'edit-name-' + task.id">
                          <input
                            zInput
                            [id]="'edit-name-' + task.id"
                            name="editName"
                            [ngModel]="editName()"
                            (ngModelChange)="editName.set($event)"
                            required
                          />
                        </z-field>

                        <z-field label="Intervall (Minuten)" [for]="'edit-interval-' + task.id">
                          <z-select>
                            <select
                              [id]="'edit-interval-' + task.id"
                              name="editIntervalPreset"
                              [ngModel]="editIntervalPreset()"
                              (ngModelChange)="editIntervalPreset.set($event)"
                            >
                              @for (opt of intervalOptions; track opt.value) {
                                <option [value]="opt.value">{{ opt.label }}</option>
                              }
                            </select>
                          </z-select>
                        </z-field>

                        @if (editIntervalPreset() === 'custom') {
                          <z-field
                            label="Freies Intervall (Min.)"
                            [for]="'edit-interval-custom-' + task.id"
                            hint="5 bis 10080 Minuten"
                          >
                            <input
                              zInput
                              mono
                              type="number"
                              min="5"
                              max="10080"
                              [id]="'edit-interval-custom-' + task.id"
                              name="editCustomInterval"
                              [ngModel]="editCustomInterval()"
                              (ngModelChange)="editCustomInterval.set(+$event)"
                            />
                          </z-field>
                        }

                        <z-field
                          label="Timeout (Min.)"
                          [for]="'edit-timeout-' + task.id"
                          hint="1–180 Min."
                        >
                          <input
                            zInput
                            mono
                            type="number"
                            min="1"
                            max="180"
                            [id]="'edit-timeout-' + task.id"
                            name="editTimeoutMinutes"
                            [ngModel]="editTimeoutMinutes()"
                            (ngModelChange)="editTimeoutMinutes.set($event)"
                            placeholder="15"
                          />
                        </z-field>

                        @if ((ws.layers?.length ?? 0) > 0) {
                          <z-field label="Ziel-Ebene / Repo" [for]="'edit-layer-' + task.id">
                            <z-select>
                              <select
                                [id]="'edit-layer-' + task.id"
                                name="editLayerId"
                                [ngModel]="editLayerId()"
                                (ngModelChange)="editLayerId.set($event)"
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

                      <div class="auto-cron-block">
                        <z-field
                          label="Cron-Ausdruck (optional — überschreibt Intervall)"
                          [for]="'edit-cron-' + task.id"
                        >
                          <div class="ops-inline-input">
                            <input
                              zInput
                              mono
                              [id]="'edit-cron-' + task.id"
                              name="editCronExpr"
                              [ngModel]="editCronExpr()"
                              (ngModelChange)="editCronExpr.set($event)"
                              placeholder="Leer = Intervall verwenden · z. B. 0 9 * * 1-5"
                            />
                            @if (editCronExpr().trim()) {
                              <button
                                zBtn="ghost"
                                size="sm"
                                type="button"
                                (click)="editCronExpr.set('')"
                              >
                                Leeren
                              </button>
                            }
                          </div>
                        </z-field>

                        <div class="auto-cron-presets" role="group" aria-label="Cron-Vorlagen">
                          <span class="caption z-muted">Schnellauswahl:</span>
                          @for (cp of cronPresets; track cp.expr) {
                            <button
                              [zBtn]="editCronExpr().trim() === cp.expr ? 'primary' : 'secondary'"
                              size="sm"
                              type="button"
                              (click)="editCronExpr.set(cp.expr)"
                            >
                              {{ cp.label }}
                            </button>
                          }
                        </div>
                      </div>

                      @if (task.kind === 'custom_prompt' || task.kind === 'pipeline' || task.kind === 'webhook' || task.kind === 'ssh_check' || task.kind === 'deploy') {
                        <z-field
                          [label]="
                            task.kind === 'pipeline'
                              ? 'Multi-Repo Pipeline Ticket / Prompt'
                              : task.kind === 'webhook'
                                ? 'Webhook URL (HTTP POST)'
                                : task.kind === 'ssh_check'
                                  ? 'SSH Host &amp; Befehl (host | command)'
                                  : task.kind === 'deploy'
                                    ? 'Deploy-Umgebung &amp; Modus (z. B. dev, dev:dry-run, prod:dry-run)'
                                    : 'KI-Prompt'
                          "
                          [for]="'edit-prompt-' + task.id"
                        >
                          <textarea
                            zInput
                            [id]="'edit-prompt-' + task.id"
                            name="editPrompt"
                            rows="3"
                            [ngModel]="editPrompt()"
                            (ngModelChange)="editPrompt.set($event)"
                          ></textarea>
                        </z-field>
                      }

                      @if (task.kind === 'script') {
                        <z-field label="Projekt-Skript" [for]="'edit-script-' + task.id">
                          @if (projectScripts().length > 0) {
                            <z-select>
                              <select
                                [id]="'edit-script-' + task.id"
                                name="editScriptId"
                                [ngModel]="editScriptId()"
                                (ngModelChange)="editScriptId.set($event)"
                              >
                                <option value="">— Skript auswählen —</option>
                                @if (editScriptId().trim() && !hasScriptInList(editScriptId())) {
                                  <option [value]="editScriptId()">{{ editScriptId() }}</option>
                                }
                                @for (sc of projectScripts(); track sc.id) {
                                  <option [value]="sc.id">
                                    {{ sc.layerName }} · {{ sc.name }} ({{ sc.source }}) — {{ sc.command }}
                                  </option>
                                }
                              </select>
                            </z-select>
                          } @else {
                            <input
                              zInput
                              mono
                              [id]="'edit-script-' + task.id"
                              name="editScriptId"
                              [ngModel]="editScriptId()"
                              (ngModelChange)="editScriptId.set($event)"
                              placeholder="Skript-ID"
                            />
                          }
                        </z-field>
                      }

                      @if (task.kind === 'custom_prompt' || task.kind === 'pipeline') {
                        <div class="ops-form-row">
                          @if (task.kind === 'custom_prompt') {
                            <z-field label="Provider (optional)" [for]="'edit-provider-' + task.id">
                              <z-select>
                                <select
                                  [id]="'edit-provider-' + task.id"
                                  name="editProvider"
                                  [ngModel]="editProvider()"
                                  (ngModelChange)="onEditProviderChange($event)"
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

                            <z-field label="Modell (optional)" [for]="'edit-model-' + task.id">
                              @if (editAvailableModels().length > 0) {
                                <z-select>
                                  <select
                                    [id]="'edit-model-' + task.id"
                                    name="editModel"
                                    [ngModel]="editModel()"
                                    (ngModelChange)="editModel.set($event)"
                                  >
                                    <option value="">Modell: Auto</option>
                                    @if (!editHasSelectedModelInList()) {
                                      <option [value]="editModel()">{{ editModel() }}</option>
                                    }
                                    @for (m of editAvailableModels(); track m.id) {
                                      <option [value]="m.id">{{ formatModelOption(m) }}</option>
                                    }
                                  </select>
                                </z-select>
                              } @else {
                                <input
                                  zInput
                                  mono
                                  [id]="'edit-model-' + task.id"
                                  name="editModel"
                                  [ngModel]="editModel()"
                                  (ngModelChange)="editModel.set($event)"
                                  placeholder="z. B. gemini-4-hydrogen"
                                />
                              }
                            </z-field>

                            <z-field label="Effort (optional)" [for]="'edit-effort-' + task.id">
                              <z-select>
                                <select
                                  [id]="'edit-effort-' + task.id"
                                  name="editEffort"
                                  [ngModel]="editEffort()"
                                  (ngModelChange)="editEffort.set($event)"
                                >
                                  <option value="">Effort: Auto</option>
                                  <option value="low">Low</option>
                                  <option value="medium">Medium</option>
                                  <option value="high">High</option>
                                  <option value="xhigh">XHigh</option>
                                </select>
                              </z-select>
                            </z-field>
                          }

                          <z-field
                            [label]="task.kind === 'pipeline' ? 'Verifier-Subagent (optional)' : 'Subagent (optional)'"
                            [for]="'edit-subagent-' + task.id"
                          >
                            @if (subagents().length > 0) {
                              <z-select>
                                <select
                                  [id]="'edit-subagent-' + task.id"
                                  name="editSubagent"
                                  [ngModel]="editSubagent()"
                                  (ngModelChange)="editSubagent.set($event)"
                                >
                                  <option value="">Standard-Agent (kein Subagent)</option>
                                  @if (editSubagent().trim() && !hasSubagentInList(editSubagent())) {
                                    <option [value]="editSubagent()">{{ editSubagent() }}</option>
                                  }
                                  @for (ag of subagents(); track subagentId(ag)) {
                                    <option [value]="subagentId(ag)">{{ subagentLabel(ag) }}</option>
                                  }
                                </select>
                              </z-select>
                            } @else {
                              <input
                                zInput
                                mono
                                [id]="'edit-subagent-' + task.id"
                                name="editSubagent"
                                [ngModel]="editSubagent()"
                                (ngModelChange)="editSubagent.set($event)"
                                placeholder="z. B. verifier"
                              />
                            }
                          </z-field>
                        </div>
                      }

                      <!-- n8n Workflow-Trigger, Verkettung & Alert-Webhook (Edit) -->
                      <div class="auto-ai-section">
                        <div class="z-cluster">
                          <z-icon name="hub" size="sm" />
                          <span class="title-sm">Workflow-Trigger, Verkettung &amp; Alert-Webhook (n8n-Stil)</span>
                        </div>
                        <div class="ops-form-row">
                          <z-field label="Auslöser (Trigger)" [for]="'edit-trigger-' + task.id">
                            <z-select>
                              <select
                                [id]="'edit-trigger-' + task.id"
                                name="editTriggerEvent"
                                [ngModel]="editTriggerEvent()"
                                (ngModelChange)="editTriggerEvent.set($event)"
                              >
                                <option value="">Zeitplan / Cron (Standard)</option>
                                <option value="pipeline.completed">Event: Pipeline abgeschlossen (pipeline.completed)</option>
                                <option value="deploy.succeeded">Event: Deploy erfolgreich (deploy.succeeded)</option>
                                <option value="deploy.failed">Event: Deploy fehlgeschlagen (deploy.failed)</option>
                              </select>
                            </z-select>
                          </z-field>

                          <z-field label="Bei Erfolg weiter zu (On Success)" [for]="'edit-on-success-' + task.id">
                            <z-select>
                              <select
                                [id]="'edit-on-success-' + task.id"
                                name="editOnSuccess"
                                [ngModel]="editOnSuccessTaskId()"
                                (ngModelChange)="editOnSuccessTaskId.set($event)"
                              >
                                <option value="">— Kein Folge-Schritt —</option>
                                @for (t of schedules(); track t.id) {
                                  @if (t.id !== task.id) {
                                    <option [value]="t.id">{{ t.name }} ({{ kindLabel(t.kind) }})</option>
                                  }
                                }
                              </select>
                            </z-select>
                          </z-field>

                          <z-field label="Bei Fehler weiter zu (On Failure)" [for]="'edit-on-failure-' + task.id">
                            <z-select>
                              <select
                                [id]="'edit-on-failure-' + task.id"
                                name="editOnFailure"
                                [ngModel]="editOnFailureTaskId()"
                                (ngModelChange)="editOnFailureTaskId.set($event)"
                              >
                                <option value="">— Kein Fehler-Handler —</option>
                                @for (t of schedules(); track t.id) {
                                  @if (t.id !== task.id) {
                                    <option [value]="t.id">{{ t.name }} ({{ kindLabel(t.kind) }})</option>
                                  }
                                }
                              </select>
                            </z-select>
                          </z-field>
                        </div>

                        <div class="ops-form-row">
                          <z-field
                            label="Alert-Webhook URL (optional · Discord / Slack / n8n)"
                            [for]="'edit-notify-url-' + task.id"
                          >
                            <div class="ops-inline-input">
                              <input
                                zInput
                                mono
                                [id]="'edit-notify-url-' + task.id"
                                name="editNotifyWebhookUrl"
                                [ngModel]="editNotifyWebhookUrl()"
                                (ngModelChange)="editNotifyWebhookUrl.set($event)"
                                placeholder="https://discord.com/api/webhooks/... oder n8n-Webhook"
                              />
                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                [loading]="testingWebhook()"
                                [disabled]="!editNotifyWebhookUrl().trim() || testingWebhook()"
                                (click)="testWebhookUrl(editNotifyWebhookUrl(), editName() || task.name)"
                              >
                                <z-icon name="send" size="sm" />
                                Testen
                              </button>
                            </div>
                          </z-field>

                          <z-field label="Webhook-Benachrichtigung bei" [for]="'edit-notify-on-' + task.id">
                            <z-select>
                              <select
                                [id]="'edit-notify-on-' + task.id"
                                name="editNotifyOn"
                                [ngModel]="editNotifyOn()"
                                (ngModelChange)="editNotifyOn.set($event)"
                              >
                                <option value="error">Nur bei Fehler (Standard)</option>
                                <option value="always">Immer (Erfolg &amp; Fehler)</option>
                                <option value="success">Nur bei Erfolg</option>
                              </select>
                            </z-select>
                          </z-field>
                        </div>
                      </div>

                      <div class="auto-form-actions">
                        <div class="auto-toggle-wrap">
                          <z-toggle
                            [checked]="editEnabled()"
                            (checkedChange)="editEnabled.set($event)"
                            [ariaLabel]="'Automation ' + task.name + ' aktivieren'"
                          />
                          <span class="body-sm z-muted">
                            {{ editEnabled() ? 'Aktiviert' : 'Pausiert' }}
                          </span>
                        </div>

                        <div class="z-cluster">
                          <button
                            zBtn="ghost"
                            size="sm"
                            type="button"
                            [disabled]="savingEdit()"
                            (click)="cancelEdit()"
                          >
                            Abbrechen
                          </button>
                          <button
                            zBtn="primary"
                            size="sm"
                            type="submit"
                            [loading]="savingEdit()"
                            [disabled]="savingEdit()"
                          >
                            <z-icon name="save" size="sm" />
                            Änderungen speichern
                          </button>
                        </div>
                      </div>
                    </form>
                  }

                  @if (task.lastSummary) {
                    <p
                      class="auto-summary-box body-sm"
                      [class.auto-summary-box--error]="task.lastStatus === 'error'"
                    >
                      {{ task.lastSummary }}
                    </p>
                  }

                  @if ((task.kind === 'custom_prompt' || task.kind === 'pipeline') && task.prompt) {
                    <p class="auto-prompt-box caption">
                      <strong>{{ task.kind === 'pipeline' ? 'Pipeline-Ticket:' : 'Prompt:' }}</strong> {{ task.prompt }}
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

        <!-- 4. Eingehende Webhooks -->
        @if (webhookConfig(); as wh) {
          <z-panel title="Eingehende Webhooks" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              <z-badge [status]="wh.enabled ? 'success' : 'neutral'" [dot]="true">
                {{ wh.enabled ? 'Aktiv' : 'Deaktiviert' }}
              </z-badge>
              <z-badge [status]="wh.hasSecret ? 'success' : 'warning'">
                {{ wh.hasSecret ? 'Secret gesetzt' : 'Kein Secret' }}
              </z-badge>
            </div>
            <div class="z-cluster">
              <z-badge [status]="wh.autoCreateTaskOnIssue ? 'info' : 'neutral'">
                Issue → Task{{ wh.issueLabelFilter ? ' (' + wh.issueLabelFilter + ')' : '' }}
              </z-badge>
              <z-badge [status]="wh.autoReviewOnPR ? 'info' : 'neutral'">PR-Review</z-badge>
              <z-badge [status]="wh.autoAlertOnCIFailure ? 'info' : 'neutral'">CI-Alarm</z-badge>
            </div>
            @if (webhookDeliveries().length === 0) {
              <p class="body-sm auto-muted-p" style="padding-top: var(--space-2);">
                Noch keine Zustellungen empfangen.
              </p>
            } @else {
              <div class="auto-history-list">
                @for (d of webhookDeliveries(); track d.id) {
                  <div class="auto-history-row" [class.auto-history-row--error]="d.status === 'rejected'">
                    <div class="auto-history-row__head">
                      <div class="z-cluster">
                        <z-badge [status]="d.status === 'processed' ? 'success' : d.status === 'rejected' ? 'danger' : 'neutral'">
                          {{ d.actionTaken || d.status }}
                        </z-badge>
                        @if ((d.count ?? 0) > 1) {
                          <z-badge status="neutral">×{{ d.count }}</z-badge>
                        }
                        <span class="caption z-mono z-muted">{{ d.provider }} · {{ d.eventType }}</span>
                      </div>
                      <span class="caption z-mono z-subtle">{{ formatTimestamp(d.receivedAt) }}</span>
                    </div>
                    <p class="auto-history-summary body-sm">{{ d.summary }}</p>
                  </div>
                }
              </div>
            }
          </z-panel>
        }
      }
    </div>
  `,
})
export class AutomationsComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly http = inject(HttpClient);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  private readonly destroyRef = inject(DestroyRef);

  readonly presets = AUTOMATION_PRESETS;
  readonly intervalOptions = INTERVAL_OPTIONS;
  readonly cronPresets = CRON_PRESETS;

  readonly schedules = signal<ExtendedScheduledTask[]>([]);
  readonly loading = signal<boolean>(false);
  readonly loadError = signal<string>('');

  readonly projectScripts = signal<ProjectScript[]>([]);
  readonly subagents = signal<AgentFile[]>([]);

  readonly creatingPresetId = signal<string>('');
  readonly creatingCustom = signal<boolean>(false);
  readonly togglingId = signal<string>('');
  readonly runningId = signal<string>('');
  readonly deletingId = signal<string>('');
  readonly testEventName = signal<string>('deploy.succeeded');
  readonly triggeringEvent = signal<boolean>(false);
  readonly testingWebhook = signal<boolean>(false);
  readonly expandedHistory = signal<Record<string, boolean>>({});
  readonly webhookConfig = signal<WebhookConfig | null>(null);
  readonly webhookDeliveries = signal<WebhookDelivery[]>([]);

  // Custom Create form state
  readonly formName = signal<string>('');
  readonly formKind = signal<ExtendedAutomationKind>('graph_refresh');
  readonly formIntervalPreset = signal<string>('60');
  readonly formCustomInterval = signal<number>(45);
  readonly formCronExpr = signal<string>('');
  readonly formTimeoutMinutes = signal<string | number | null>('');
  readonly formLayerId = signal<string>('');
  readonly formPrompt = signal<string>('');
  readonly formScriptId = signal<string>('');
  readonly formSubagent = signal<string>('');
  readonly formProvider = signal<string>('');
  readonly formModel = signal<string>('');
  readonly formEffort = signal<string>('');
  readonly formTriggerEvent = signal<string>('');
  readonly formOnSuccessTaskId = signal<string>('');
  readonly formOnFailureTaskId = signal<string>('');
  readonly formNotifyWebhookUrl = signal<string>('');
  readonly formNotifyOn = signal<string>('error');
  readonly formEnabled = signal<boolean>(true);
  readonly formError = signal<string>('');

  // Inline Edit form state
  readonly editingId = signal<string>('');
  readonly savingEdit = signal<boolean>(false);
  readonly editError = signal<string>('');
  readonly editName = signal<string>('');
  readonly editIntervalPreset = signal<string>('60');
  readonly editCustomInterval = signal<number>(60);
  readonly editCronExpr = signal<string>('');
  readonly editTimeoutMinutes = signal<string | number | null>('');
  readonly editLayerId = signal<string>('');
  readonly editPrompt = signal<string>('');
  readonly editScriptId = signal<string>('');
  readonly editSubagent = signal<string>('');
  readonly editProvider = signal<string>('');
  readonly editModel = signal<string>('');
  readonly editEffort = signal<string>('');
  readonly editTriggerEvent = signal<string>('');
  readonly editOnSuccessTaskId = signal<string>('');
  readonly editOnFailureTaskId = signal<string>('');
  readonly editNotifyWebhookUrl = signal<string>('');
  readonly editNotifyOn = signal<string>('error');
  readonly editEnabled = signal<boolean>(true);

  private readonly decimalFmt = new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 0,
    maximumFractionDigits: 1,
  });

  private loadSeq = 0;
  private auxLoadSeq = 0;
  private lastWorkspaceId: string | null = null;
  private lastEventWorkspaceId = '';
  private lastSeenEventId = '';
  private eventReloadTimer: ReturnType<typeof setTimeout> | null = null;

  readonly enabledCount = computed<number>(
    () => this.schedules().filter((s) => s.enabled).length,
  );

  readonly eventDrivenCount = computed<number>(
    () => this.schedules().filter((s) => !!(s.triggerEvent || '').trim()).length,
  );

  readonly workflowChains = computed<WorkflowChainView[]>(() => {
    const all = this.schedules();
    const byId = new Map<string, ExtendedScheduledTask>();
    for (const t of all) {
      byId.set(t.id, t);
    }

    const chains: WorkflowChainView[] = [];
    for (const root of all) {
      const isInteresting =
        !!(root.triggerEvent || '').trim() ||
        !!(root.onSuccessTaskId || '').trim() ||
        !!(root.onFailureTaskId || '').trim() ||
        !!(root.notifyWebhookUrl || '').trim();
      if (!isInteresting) continue;

      const steps: ExtendedScheduledTask[] = [];
      const visited = new Set<string>();
      const failureTargets: string[] = [];
      let hasWebhookAlert = false;
      let cur: ExtendedScheduledTask | undefined = root;
      while (cur && !visited.has(cur.id) && steps.length < 5) {
        visited.add(cur.id);
        steps.push(cur);
        if ((cur.notifyWebhookUrl || '').trim()) {
          hasWebhookAlert = true;
        }
        const failId = (cur.onFailureTaskId || '').trim();
        if (failId) {
          const failTask = byId.get(failId);
          failureTargets.push(failTask ? failTask.name : failId);
        }
        const nextId = (cur.onSuccessTaskId || '').trim();
        cur = nextId ? byId.get(nextId) : undefined;
      }

      chains.push({ root, steps, failureTargets, hasWebhookAlert });
    }
    return chains;
  });

  readonly effectiveProvider = computed<string>(() => {
    const selected = this.formProvider().trim();
    if (selected) return selected;
    return this.state.selectedWorkspace()?.defaultProvider || this.state.activeProvider() || '';
  });

  readonly availableModels = computed<ModelOption[]>(() =>
    this.modelsForProvider(this.effectiveProvider()),
  );

  readonly hasSelectedModelInList = computed<boolean>(() => {
    const id = this.formModel().trim();
    return !id || this.availableModels().some((m) => m.id === id);
  });

  readonly editEffectiveProvider = computed<string>(() => {
    const selected = this.editProvider().trim();
    if (selected) return selected;
    return this.state.selectedWorkspace()?.defaultProvider || this.state.activeProvider() || '';
  });

  readonly editAvailableModels = computed<ModelOption[]>(() =>
    this.modelsForProvider(this.editEffectiveProvider()),
  );

  readonly editHasSelectedModelInList = computed<boolean>(() => {
    const id = this.editModel().trim();
    return !id || this.editAvailableModels().some((m) => m.id === id);
  });

  constructor() {
    this.destroyRef.onDestroy(() => {
      this.cancelEventReloadTimer();
    });

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      untracked(() => {
        this.onWorkspaceChanged(wsId);
      });
    });

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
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

      if (fresh.some((ev) => this.isSchedulerEvent(ev))) {
        untracked(() => {
          this.scheduleEventReload(wsId);
        });
      }
    });
  }

  private modelsForProvider(provId: string): ModelOption[] {
    if (!provId) return [];
    const provider = this.state.providers().find((p) => p.id === provId);
    if (provider?.models && provider.models.length > 0) {
      return provider.models;
    }
    if (provId === 'antigravity') {
      return [...ANTIGRAVITY_FALLBACK_MODELS];
    }
    return [];
  }

  private onWorkspaceChanged(wsId: string): void {
    this.cancelEventReloadTimer();
    this.loadError.set('');
    this.formError.set('');
    this.editError.set('');
    this.editingId.set('');
    this.formLayerId.set('');
    this.formScriptId.set('');
    this.formSubagent.set('');
    this.expandedHistory.set({});
    this.schedules.set([]);
    this.projectScripts.set([]);
    this.subagents.set([]);
    this.webhookConfig.set(null);
    this.webhookDeliveries.set([]);

    if (!wsId) {
      this.loadSeq++;
      this.auxLoadSeq++;
      return;
    }

    void this.loadSchedules(wsId);
    void this.loadWorkspaceOptions(wsId);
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
      if (this.state.selectedWorkspaceIdResolved() === wsId) {
        void this.loadSchedules(wsId, true);
      }
    }, 350);
  }

  private isSchedulerEvent(ev: BusEvent): boolean {
    if (ev.agentName === 'scheduler') {
      return true;
    }
    if (ev.agentName?.startsWith('automation:')) {
      return ev.type === 'task' || ev.type === 'handoff' || ev.type === 'error';
    }
    return false;
  }

  async refresh(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    await Promise.all([this.loadSchedules(ws.id), this.loadWorkspaceOptions(ws.id)]);
  }

  private async loadWorkspaceOptions(workspaceId: string): Promise<void> {
    const seq = ++this.auxLoadSeq;
    const [scriptsRes, agentsRes, webhookRes] = await Promise.allSettled([
      this.api.listProjectScripts(workspaceId),
      this.api.listSubagents(workspaceId),
      this.api.getWebhookConfig(workspaceId),
    ]);
    if (seq !== this.auxLoadSeq) return;
    if (webhookRes.status === 'fulfilled') {
      this.webhookConfig.set(webhookRes.value.config);
      this.webhookDeliveries.set((webhookRes.value.deliveries ?? []).slice(0, 20));
    } else {
      this.webhookConfig.set(null);
      this.webhookDeliveries.set([]);
    }
    if (scriptsRes.status === 'fulfilled') {
      this.projectScripts.set(scriptsRes.value.scripts ?? []);
    } else {
      this.projectScripts.set([]);
    }
    if (agentsRes.status === 'fulfilled') {
      this.subagents.set(agentsRes.value.agents ?? []);
    } else {
      this.subagents.set([]);
    }
  }

  private async loadSchedules(workspaceId: string, silent = false): Promise<void> {
    const seq = ++this.loadSeq;
    // A silent reload that supersedes a visible one must take over its loading flag, or it sticks.
    silent = silent && !this.loading();
    if (!silent) {
      this.loading.set(true);
      this.loadError.set('');
    }
    try {
      const res = await firstValueFrom(
        this.http.get<{ schedules: ExtendedScheduledTask[] }>(
          `/api/workspaces/${encodeURIComponent(workspaceId)}/automations`,
        ),
      );
      if (seq !== this.loadSeq) return;
      this.schedules.set(res.schedules ?? []);
    } catch (err: unknown) {
      if (seq !== this.loadSeq) return;
      if (!silent) {
        this.loadError.set(
          extractError(err, 'Automationen konnten nicht geladen werden.'),
        );
      }
    } finally {
      if (seq === this.loadSeq && !silent) {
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
      const res = await firstValueFrom(
        this.http.post<{ schedule: ExtendedScheduledTask }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/automations`,
          {
            name: preset.name,
            kind: preset.kind,
            intervalMinutes: preset.intervalMinutes,
            enabled: true,
            provider: preset.provider,
            model: preset.model,
            effort: preset.effort,
            prompt: preset.prompt,
            triggerEvent: preset.triggerEvent,
          } satisfies AutomationCreatePayload,
        ),
      );
      this.upsertSchedule(res.schedule, ws.id);
      this.toast.success(`Automation „${res.schedule.name}“ aktiviert.`);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Vorlage „${preset.name}“ konnte nicht erstellt werden.`),
      );
    } finally {
      this.creatingPresetId.set('');
    }
  }

  onKindChange(kind: ExtendedAutomationKind): void {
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

  onEditProviderChange(provider: string): void {
    this.editProvider.set(provider);
    const models = this.editAvailableModels();
    if (this.editModel() && models.length > 0 && !models.some((m) => m.id === this.editModel())) {
      this.editModel.set('');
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

    const cronExpr = this.formCronExpr().trim();
    const intervalMinutes =
      this.formIntervalPreset() === 'custom'
        ? Math.floor(Number(this.formCustomInterval()))
        : Number(this.formIntervalPreset());

    if (!cronExpr && (!Number.isFinite(intervalMinutes) || intervalMinutes < 5)) {
      this.formError.set('Das Intervall muss mindestens 5 Minuten betragen (oder gib einen Cron-Ausdruck an).');
      return;
    }

    const timeoutCheck = this.parseOptionalTimeout(this.formTimeoutMinutes());
    if (timeoutCheck.error) {
      this.formError.set(timeoutCheck.error);
      return;
    }

    const kind = this.formKind();
    const prompt = this.formPrompt().trim();
    const scriptId = this.formScriptId().trim();

    if (kind === 'custom_prompt' && !prompt) {
      this.formError.set('Für den Typ „Eigener KI-Prompt“ ist ein Prompt erforderlich.');
      return;
    }
    if (kind === 'pipeline' && !prompt) {
      this.formError.set('Für den Typ „Multi-Repo Pipeline“ ist ein Ticket / Prompt erforderlich.');
      return;
    }
    if (kind === 'script' && !scriptId) {
      this.formError.set('Für den Typ „Projekt-Skript“ muss ein Skript ausgewählt oder angegeben werden.');
      return;
    }

    this.formError.set('');
    this.creatingCustom.set(true);
    try {
      const payload: AutomationCreatePayload = {
        name,
        kind,
        intervalMinutes: Number.isFinite(intervalMinutes) && intervalMinutes >= 5 ? intervalMinutes : 60,
        enabled: this.formEnabled(),
      };

      if (cronExpr) {
        payload.cronExpr = cronExpr;
      }
      if (timeoutCheck.value !== undefined) {
        payload.timeoutMinutes = timeoutCheck.value;
      }

      const layerId = this.formLayerId().trim();
      if (layerId) {
        payload.layerId = layerId;
      }

      if (kind === 'custom_prompt') {
        payload.prompt = prompt;
        const provider = this.formProvider().trim();
        const model = this.formModel().trim();
        const effort = this.formEffort().trim();
        const subagent = this.formSubagent().trim();
        if (provider) payload.provider = provider;
        if (model) payload.model = model;
        if (effort) payload.effort = effort;
        if (subagent) payload.subagent = subagent;
      } else if (kind === 'pipeline') {
        payload.prompt = prompt;
        const subagent = this.formSubagent().trim();
        if (subagent) payload.subagent = subagent;
      } else if (kind === 'script') {
        payload.scriptId = scriptId;
      } else if (kind === 'webhook' || kind === 'ssh_check' || kind === 'deploy') {
        if (prompt) payload.prompt = prompt;
      }

      const triggerEvent = this.formTriggerEvent().trim();
      const onSuccessTaskId = this.formOnSuccessTaskId().trim();
      const onFailureTaskId = this.formOnFailureTaskId().trim();
      const notifyWebhookUrl = this.formNotifyWebhookUrl().trim();
      const notifyOn = this.formNotifyOn().trim();
      if (triggerEvent) payload.triggerEvent = triggerEvent;
      if (onSuccessTaskId) payload.onSuccessTaskId = onSuccessTaskId;
      if (onFailureTaskId) payload.onFailureTaskId = onFailureTaskId;
      if (notifyWebhookUrl) {
        payload.notifyWebhookUrl = notifyWebhookUrl;
        if (notifyOn) payload.notifyOn = notifyOn;
      }

      const res = await firstValueFrom(
        this.http.post<{ schedule: ExtendedScheduledTask }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/automations`,
          payload,
        ),
      );
      this.upsertSchedule(res.schedule, ws.id);
      this.formName.set('');
      this.formPrompt.set('');
      this.formCronExpr.set('');
      this.formTimeoutMinutes.set('');
      this.formScriptId.set('');
      this.formSubagent.set('');
      this.formTriggerEvent.set('');
      this.formOnSuccessTaskId.set('');
      this.formOnFailureTaskId.set('');
      this.formNotifyWebhookUrl.set('');
      this.formNotifyOn.set('error');
      this.toast.success(`Automation „${res.schedule.name}“ erstellt.`);
    } catch (err: unknown) {
      const msg = extractError(err, 'Automation konnte nicht erstellt werden.');
      this.formError.set(msg);
      this.toast.error(msg);
    } finally {
      this.creatingCustom.set(false);
    }
  }

  startEdit(task: ExtendedScheduledTask): void {
    this.editingId.set(task.id);
    this.editError.set('');
    this.editName.set(task.name);

    const intervalStr = String(task.intervalMinutes || 60);
    if (this.intervalOptions.some((o) => o.value === intervalStr)) {
      this.editIntervalPreset.set(intervalStr);
      this.editCustomInterval.set(task.intervalMinutes || 60);
    } else {
      this.editIntervalPreset.set('custom');
      this.editCustomInterval.set(task.intervalMinutes || 60);
    }

    this.editCronExpr.set(task.cronExpr ?? '');
    this.editTimeoutMinutes.set(task.timeoutMinutes && task.timeoutMinutes > 0 ? task.timeoutMinutes : '');
    this.editLayerId.set(task.layerId ?? '');
    this.editPrompt.set(task.prompt ?? '');
    this.editScriptId.set(task.scriptId ?? '');
    this.editSubagent.set(task.subagent ?? '');
    this.editProvider.set(task.provider ?? '');
    this.editModel.set(task.model ?? '');
    this.editEffort.set(task.effort ?? '');
    this.editTriggerEvent.set(task.triggerEvent ?? '');
    this.editOnSuccessTaskId.set(task.onSuccessTaskId ?? '');
    this.editOnFailureTaskId.set(task.onFailureTaskId ?? '');
    this.editNotifyWebhookUrl.set(task.notifyWebhookUrl ?? '');
    this.editNotifyOn.set(task.notifyOn || 'error');
    this.editEnabled.set(task.enabled);
  }

  cancelEdit(): void {
    this.editingId.set('');
    this.editError.set('');
  }

  async saveEdit(task: ExtendedScheduledTask): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.savingEdit()) return;

    const name = this.editName().trim();
    if (!name) {
      this.editError.set('Bitte gib einen Namen für die Automation ein.');
      return;
    }

    const cronExpr = this.editCronExpr().trim();
    const intervalMinutes =
      this.editIntervalPreset() === 'custom'
        ? Math.floor(Number(this.editCustomInterval()))
        : Number(this.editIntervalPreset());

    if (!cronExpr && (!Number.isFinite(intervalMinutes) || intervalMinutes < 5)) {
      this.editError.set('Das Intervall muss mindestens 5 Minuten betragen (oder gib einen Cron-Ausdruck an).');
      return;
    }

    const timeoutCheck = this.parseOptionalTimeout(this.editTimeoutMinutes());
    if (timeoutCheck.error) {
      this.editError.set(timeoutCheck.error);
      return;
    }

    const prompt = this.editPrompt().trim();
    const scriptId = this.editScriptId().trim();

    if (task.kind === 'custom_prompt' && !prompt) {
      this.editError.set('Für den Typ „Eigener KI-Prompt“ ist ein Prompt erforderlich.');
      return;
    }
    if (task.kind === 'pipeline' && !prompt) {
      this.editError.set('Für den Typ „Multi-Repo Pipeline“ ist ein Ticket / Prompt erforderlich.');
      return;
    }
    if (task.kind === 'script' && !scriptId) {
      this.editError.set('Für den Typ „Projekt-Skript“ muss ein Skript ausgewählt oder angegeben werden.');
      return;
    }

    const patch: AutomationPatchPayload = {
      name,
      intervalMinutes:
        Number.isFinite(intervalMinutes) && intervalMinutes >= 5
          ? intervalMinutes
          : task.intervalMinutes || 60,
      cronExpr,
      timeoutMinutes: timeoutCheck.value ?? 0,
      enabled: this.editEnabled(),
      layerId: this.editLayerId().trim(),
      prompt,
      scriptId,
      subagent: this.editSubagent().trim(),
      provider: this.editProvider().trim(),
      model: this.editModel().trim(),
      effort: this.editEffort().trim(),
      triggerEvent: this.editTriggerEvent().trim(),
      onSuccessTaskId: this.editOnSuccessTaskId().trim(),
      onFailureTaskId: this.editOnFailureTaskId().trim(),
      notifyWebhookUrl: this.editNotifyWebhookUrl().trim(),
      notifyOn: this.editNotifyOn().trim(),
    };

    this.editError.set('');
    this.savingEdit.set(true);
    try {
      const res = await firstValueFrom(
        this.http.put<{ schedule: ExtendedScheduledTask }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/automations/${encodeURIComponent(task.id)}`,
          patch,
        ),
      );
      this.upsertSchedule(res.schedule, ws.id);
      this.editingId.set('');
      this.toast.success(`Automation „${res.schedule.name}“ gespeichert.`);
    } catch (err: unknown) {
      const msg = extractError(err, 'Automation konnte nicht gespeichert werden.');
      this.editError.set(msg);
      this.toast.error(msg);
    } finally {
      this.savingEdit.set(false);
    }
  }

  async toggleTaskEnabled(task: ExtendedScheduledTask, enabled: boolean): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.togglingId() === task.id) return;

    this.togglingId.set(task.id);
    try {
      const res = await firstValueFrom(
        this.http.put<{ schedule: ExtendedScheduledTask }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/automations/${encodeURIComponent(task.id)}`,
          { enabled } satisfies AutomationPatchPayload,
        ),
      );
      this.upsertSchedule(res.schedule, ws.id);
      if (this.editingId() === res.schedule.id) {
        this.editEnabled.set(res.schedule.enabled);
      }
      this.toast.success(
        `Automation „${res.schedule.name}“ ${res.schedule.enabled ? 'aktiviert' : 'pausiert'}.`,
      );
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Status von „${task.name}“ konnte nicht geändert werden.`),
      );
    } finally {
      this.togglingId.set('');
    }
  }

  async runNow(task: ExtendedScheduledTask): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.runningId() === task.id) return;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Automation „${task.name}“ jetzt ausführen?`,
        body: `Die Automation (${this.kindLabel(task.kind)}) wird sofort außerhalb ihres Zeitplans gestartet, inklusive verketteter Folge-Automationen und Webhook-Benachrichtigungen.`,
        confirmLabel: 'Jetzt ausführen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed || this.runningId() === task.id) return;

    this.runningId.set(task.id);
    try {
      const res = await firstValueFrom(
        this.http.post<{ schedule: ExtendedScheduledTask }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/automations/${encodeURIComponent(task.id)}/run`,
          {},
        ),
      );
      this.upsertSchedule(res.schedule, ws.id);
      if (res.schedule.lastStatus === 'error') {
        this.toast.error(
          `Ausführung von „${res.schedule.name}“ fehlgeschlagen.`,
        );
      } else {
        this.toast.success(`Automation „${res.schedule.name}“ wurde gestartet bzw. ausgeführt.`);
      }
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `„${task.name}“ konnte nicht sofort ausgeführt werden.`),
      );
    } finally {
      this.runningId.set('');
    }
  }

  async deleteTask(task: ExtendedScheduledTask): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.deletingId() === task.id) return;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Automation „${task.name}“ löschen?`,
        body: `Die geplante Automation (${this.kindLabel(task.kind)}) sowie ihr lokaler Ausführungs-Verlauf werden dauerhaft gelöscht.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.deletingId.set(task.id);
    try {
      await this.api.deleteAutomation(ws.id, task.id);
      this.schedules.update((list) => list.filter((item) => item.id !== task.id));
      if (this.editingId() === task.id) {
        this.cancelEdit();
      }
      this.toast.success(`Automation „${task.name}“ gelöscht.`);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Automation „${task.name}“ konnte nicht gelöscht werden.`),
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

  recentHistory(task: ExtendedScheduledTask): AutomationRunLog[] {
    const list = task.history ?? [];
    if (list.length <= 1) return list;
    return [...list].sort(
      (a, b) => new Date(b.timestamp).getTime() - new Date(a.timestamp).getTime(),
    );
  }

  historySummary(task: ExtendedScheduledTask): string {
    const logs = this.recentHistory(task);
    if (logs.length === 0) return 'Keine Läufe protokolliert';
    const latest = logs[0];
    return `Letzter Eintrag: ${latest.ok ? 'OK' : 'Fehler'} · ${this.formatTimestamp(latest.timestamp)}`;
  }

  kindLabel(kind: ExtendedAutomationKind): string {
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
      case 'pipeline':
        return 'Multi-Repo Pipeline';
      case 'script':
        return 'Projekt-Skript';
      case 'webhook':
        return 'Webhook / n8n';
      case 'ssh_check':
        return 'SSH Health-Check';
      case 'deploy':
        return 'Auto-Deploy';
    }
  }

  kindBadgeStatus(kind: ExtendedAutomationKind): ZBadgeStatus {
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
      case 'pipeline':
        return 'info';
      case 'script':
        return 'success';
      case 'webhook':
        return 'info';
      case 'ssh_check':
        return 'warning';
      case 'deploy':
        return 'warning';
    }
  }

  statusBadgeStatus(status: ExtendedScheduledTask['lastStatus']): ZBadgeStatus {
    if (status === 'ok') return 'success';
    if (status === 'error') return 'danger';
    if (status === 'running') return 'info';
    return 'neutral';
  }

  statusLabel(status: ExtendedScheduledTask['lastStatus']): string {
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

  scriptDisplayName(scriptId: string): string {
    const found = this.projectScripts().find((s) => s.id === scriptId);
    return found ? `${found.layerName} · ${found.name}` : scriptId;
  }

  hasScriptInList(scriptId: string): boolean {
    const trimmed = scriptId.trim();
    return this.projectScripts().some((s) => s.id === trimmed);
  }

  subagentId(agent: AgentFile): string {
    return agent.spec?.id || agent.name.replace(/\.md$/i, '');
  }

  subagentLabel(agent: AgentFile): string {
    const id = this.subagentId(agent);
    const title = agent.spec?.title || agent.spec?.name;
    return title && title !== id ? `${title} (${id})` : id;
  }

  hasSubagentInList(value: string): boolean {
    const trimmed = value.trim();
    return this.subagents().some((a) => this.subagentId(a) === trimmed);
  }

  formatAiBadge(task: ExtendedScheduledTask): string {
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

  async testWebhookUrl(url: string, taskName?: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const trimmed = (url || '').trim();
    if (!ws || !trimmed || this.testingWebhook()) return;

    this.testingWebhook.set(true);
    try {
      const res = await firstValueFrom(
        this.http.post<{ ok: boolean; statusCode?: number; durationMs?: number; error?: string }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/automations/test-webhook`,
          { url: trimmed, name: (taskName || '').trim() },
        ),
      );
      if (res.ok) {
        this.toast.success(
          `Webhook-Test erfolgreich (HTTP ${res.statusCode ?? 200}, ${res.durationMs ?? 0} ms).`,
        );
      } else {
        this.toast.error(
          res.error
            ? `Webhook-Test fehlgeschlagen: ${res.error}`
            : `Webhook antwortete mit HTTP ${res.statusCode ?? 'Fehler'}.`,
        );
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Webhook-Test fehlgeschlagen.'));
    } finally {
      this.testingWebhook.set(false);
    }
  }

  async triggerTestEvent(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const ev = this.testEventName().trim();
    if (!ws || !ev || this.triggeringEvent()) return;

    this.triggeringEvent.set(true);
    try {
      const res = await firstValueFrom(
        this.http.post<{ event: string; dispatched: number }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/automations/trigger`,
          { event: ev },
        ),
      );
      if (res.dispatched > 0) {
        this.toast.success(
          `Event „${res.event}“ ausgelöst — ${res.dispatched} Automation(en) gestartet.`,
        );
        setTimeout(() => {
          if (this.state.selectedWorkspaceIdResolved() === ws.id) {
            void this.loadSchedules(ws.id, true);
          }
        }, 1200);
      } else {
        this.toast.info(
          `Event „${res.event}“ ausgelöst — keine aktive Automation abonniert dieses Event.`,
        );
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Test-Event konnte nicht ausgelöst werden.'));
    } finally {
      this.triggeringEvent.set(false);
    }
  }

  triggerEventLabel(ev?: string): string {
    switch ((ev || '').trim()) {
      case 'pipeline.completed':
        return 'Pipeline fertig';
      case 'deploy.succeeded':
        return 'Deploy OK';
      case 'deploy.failed':
        return 'Deploy Fehler';
      default:
        return ev || 'Zeitplan';
    }
  }

  taskNameById(taskId?: string): string {
    const id = (taskId || '').trim();
    if (!id) return '–';
    const found = this.schedules().find((s) => s.id === id);
    return found ? found.name : id;
  }

  private parseOptionalTimeout(raw: string | number | null): { value?: number; error?: string } {
    if (raw === null || raw === undefined) return {};
    const str = String(raw).trim();
    if (!str) return {};
    const parsed = Math.floor(Number(str));
    if (!Number.isFinite(parsed) || parsed < 1 || parsed > 180) {
      return { error: 'Timeout muss zwischen 1 und 180 Minuten liegen.' };
    }
    return { value: parsed };
  }

  private upsertSchedule(schedule: ExtendedScheduledTask, workspaceId: string): void {
    if (this.state.selectedWorkspaceIdResolved() !== workspaceId) return;
    this.schedules.update((list) => {
      const idx = list.findIndex((item) => item.id === schedule.id);
      if (idx >= 0) {
        return list.map((item, i) => (i === idx ? schedule : item));
      }
      return [schedule, ...list];
    });
  }
}
