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
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZCheckbox,
  ZDialog,
  ZDisclosure,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZInputGroup,
  ZMetric,
  ZMetrics,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSegmentOption,
  ZSelect,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import {
  APIAuthConfig,
  APIAuthType,
  APIEnvironment,
  DeepAPIExecuteRequest,
  DeepAPIStudioState,
  DeepSavedAPIRequest,
  DevOpsDeepApiService,
} from '../../core/devops-deep-api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import {
  APIAssertionSpec,
  APIExecuteResponse,
  APIHistoryEntry,
  DiscoveredRoute,
  Job,
} from '../../core/models';

type ExplorerTab = 'routes' | 'saved' | 'history';
type RequestConfigTab = 'headers' | 'body' | 'assertions';
type HttpMethod = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE' | 'HEAD' | 'OPTIONS';

interface HeaderRow {
  id: number;
  key: string;
  value: string;
}

interface EnvVarRow {
  id: number;
  key: string;
  value: string;
  isSecret: boolean;
}

interface HistoryRequestSnapshot {
  method: HttpMethod;
  url: string;
  name: string;
  group: string;
  headers: Record<string, string>;
  body: string;
  assertions: APIAssertionSpec[];
  auth: APIAuthConfig;
  environmentId: string;
  followRedirects: boolean;
  timeoutMs: number;
}

interface AssertionRow {
  id: number;
  type: APIAssertionSpec['type'];
  target: string;
  expected: string;
}

interface ActiveRouteSource {
  id: string;
  file: string;
  line: number;
  framework: string;
  handler?: string;
  path: string;
}

interface AssertionTypeMeta {
  value: APIAssertionSpec['type'];
  label: string;
  needsTarget: boolean;
  targetLabel: string;
  targetPlaceholder: string;
  needsExpected: boolean;
  expectedLabel: string;
  expectedPlaceholder: string;
  hint: string;
}

const HTTP_METHODS: readonly HttpMethod[] = [
  'GET',
  'POST',
  'PUT',
  'PATCH',
  'DELETE',
  'HEAD',
  'OPTIONS',
];

const AUTH_TYPE_OPTIONS: readonly { value: APIAuthType; label: string }[] = [
  { value: 'none', label: 'Kein Auth' },
  { value: 'bearer', label: 'Bearer Token' },
  { value: 'basic', label: 'Basic Auth' },
  { value: 'api_key', label: 'API Key' },
];

const ENV_SECRET_KEY_RE = /(token|secret|key|pass|pwd|auth|credential|dsn|database_url|private|cookie|jwt|cert|webhook)/i;

const ROUTE_METHOD_FILTERS: readonly { value: string; label: string }[] = [
  { value: 'ALL', label: 'Alle Methoden' },
  { value: 'GET', label: 'GET' },
  { value: 'POST', label: 'POST' },
  { value: 'PUT', label: 'PUT' },
  { value: 'PATCH', label: 'PATCH' },
  { value: 'DELETE', label: 'DELETE' },
  { value: 'ANY', label: 'ANY' },
];

const ASSERTION_TYPES: readonly AssertionTypeMeta[] = [
  {
    value: 'status_2xx',
    label: 'Status ist 2xx (Erfolg)',
    needsTarget: false,
    targetLabel: '',
    targetPlaceholder: '',
    needsExpected: false,
    expectedLabel: '',
    expectedPlaceholder: '',
    hint: 'Prüft, ob der HTTP-Statuscode im Bereich 200 bis 299 liegt.',
  },
  {
    value: 'status_eq',
    label: 'Status-Code gleich',
    needsTarget: false,
    targetLabel: '',
    targetPlaceholder: '',
    needsExpected: true,
    expectedLabel: 'Erwarteter Status',
    expectedPlaceholder: 'z. B. 200',
    hint: 'Vergleicht den exakten HTTP-Statuscode.',
  },
  {
    value: 'body_contains',
    label: 'Body enthält Text',
    needsTarget: false,
    targetLabel: '',
    targetPlaceholder: '',
    needsExpected: true,
    expectedLabel: 'Gesuchter Text',
    expectedPlaceholder: 'z. B. "status":"ok"',
    hint: 'Prüft, ob der Response-Body die Zeichenkette enthält.',
  },
  {
    value: 'json_field_eq',
    label: 'JSON-Feld gleich',
    needsTarget: true,
    targetLabel: 'JSON-Pfad',
    targetPlaceholder: 'z. B. data.status oder items.0.id',
    needsExpected: true,
    expectedLabel: 'Erwarteter Wert',
    expectedPlaceholder: 'z. B. active',
    hint: 'Liest einen Punkt-Pfad im JSON-Body und vergleicht ihn als Text.',
  },
  {
    value: 'latency_lt_ms',
    label: 'Latenz unter (ms)',
    needsTarget: false,
    targetLabel: '',
    targetPlaceholder: '',
    needsExpected: true,
    expectedLabel: 'Max. Latenz (ms)',
    expectedPlaceholder: 'z. B. 500',
    hint: 'Prüft, ob die Antwortzeit unter dem Schwellwert in ms bleibt.',
  },
  {
    value: 'header_exists',
    label: 'Response-Header vorhanden',
    needsTarget: true,
    targetLabel: 'Header-Name',
    targetPlaceholder: 'z. B. Content-Type',
    needsExpected: false,
    expectedLabel: '',
    expectedPlaceholder: '',
    hint: 'Prüft case-insensitiv, ob der Header in der Antwort existiert.',
  },
];

@Component({
  selector: 'app-api-studio',
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZMetrics,
    ZMetric,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZSegment,
    ZAlert,
    ZEmptyState,
    ZEmptyAction,
    ZField,
    ZInput,
    ZInputGroup,
    ZSelect,
    ZDisclosure,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .api-context-bar {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-items: end;
    }

    @media (min-width: 900px) {
      .api-context-bar {
        grid-template-columns: minmax(0, 1fr) minmax(280px, 440px);
      }
    }

    .api-context-meta {
      display: grid;
      gap: var(--space-2);
      min-width: 0;
    }

    .api-base-url-row {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-end;
      gap: var(--space-2);
    }

    .api-base-url-field {
      flex: 1 1 220px;
      min-width: 0;
    }

    .api-env-toolbar {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-end;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .api-env-select-wrap {
      flex: 1 1 240px;
      max-width: 380px;
      min-width: 0;
    }

    .api-env-chips {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .api-env-chip {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      padding: var(--space-1) var(--space-2);
      border-radius: var(--radius-sm);
      border: 1px solid var(--border);
      background: var(--surface-raised);
      color: var(--text);
      cursor: pointer;
      max-width: 100%;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .api-env-chip:hover {
      background: var(--surface-hover);
      border-color: var(--accent);
    }

    .api-env-editor {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-md);
    }

    .api-env-var-row {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr);
      align-items: center;
    }

    @media (min-width: 680px) {
      .api-env-var-row {
        grid-template-columns: minmax(0, 0.85fr) minmax(0, 1.3fr) auto auto;
      }
    }

    .api-auth-box {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .api-auth-top {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-end;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .api-auth-type-wrap {
      flex: 0 1 240px;
      min-width: 190px;
    }

    .api-auth-fields {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
      align-items: end;
    }

    .api-workspace-grid {
      display: grid;
      gap: var(--space-5);
      grid-template-columns: minmax(0, 1fr);
      align-items: start;
    }

    @media (min-width: 1120px) {
      .api-workspace-grid {
        grid-template-columns: minmax(300px, 390px) minmax(0, 1fr);
      }
    }

    .api-main-col {
      display: grid;
      gap: var(--space-5);
      min-width: 0;
    }

    .api-explorer-filters {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 520px) {
      .api-explorer-filters {
        grid-template-columns: minmax(0, 1fr) 150px;
      }
    }

    .api-explorer-list {
      display: grid;
      gap: var(--space-2);
      max-height: calc(var(--space-9) * 6.4);
      overflow-y: auto;
      padding-right: var(--space-1);
    }

    .api-item-card {
      display: grid;
      gap: var(--space-2);
      width: 100%;
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-md);
      color: var(--text);
      text-align: left;
      cursor: pointer;
      min-width: 0;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .api-item-card:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .api-item-card--selected {
      background: var(--accent-subtle);
      border-color: var(--accent);
      border-left-color: var(--accent);
    }

    .api-item-card--success {
      border-left-color: var(--success);
    }

    .api-item-card--warning {
      border-left-color: var(--warning);
    }

    .api-item-card--danger {
      border-left-color: var(--danger);
    }

    .api-item-card--info {
      border-left-color: var(--info);
    }

    .api-saved-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-md);
      min-width: 0;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .api-saved-card--selected {
      background: var(--accent-subtle);
      border-color: var(--accent);
      border-left-color: var(--accent);
    }

    .api-row-between {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .api-path-text {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      min-width: 0;
      color: var(--text);
    }

    .api-source-line {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      color: var(--text-subtle);
    }

    .api-url-bar {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 720px) {
      .api-url-bar {
        grid-template-columns: 128px minmax(0, 1fr) auto auto;
      }
    }

    .api-save-meta-row {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    @media (min-width: 720px) {
      .api-save-meta-row {
        grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr) 140px;
      }
    }

    .api-source-banner {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--info-subtle);
      border: 1px solid var(--border);
      border-left: 3px solid var(--info);
      border-radius: var(--radius-sm);
    }

    .api-kv-list {
      display: grid;
      gap: var(--space-2);
    }

    .api-kv-row {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr);
      align-items: center;
    }

    @media (min-width: 640px) {
      .api-kv-row {
        grid-template-columns: minmax(0, 0.9fr) minmax(0, 1.3fr) auto;
      }
    }

    .api-assertion-row {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .api-assertion-grid {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 720px) {
      .api-assertion-grid {
        grid-template-columns: minmax(190px, 230px) minmax(0, 1fr) minmax(0, 1fr) auto;
      }
    }

    .api-response-summary {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .api-assertion-result-list {
      display: grid;
      gap: var(--space-2);
    }

    .api-assertion-result {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-sm);
    }

    .api-assertion-result--pass {
      border-left-color: var(--success);
      background: var(--success-subtle);
    }

    .api-assertion-result--fail {
      border-left-color: var(--danger);
      background: var(--danger-subtle);
    }

    .api-debug-bar {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-md);
    }

    .api-debug-row {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 720px) {
      .api-debug-row {
        grid-template-columns: minmax(0, 1fr) auto;
      }
    }

    .api-headers-list {
      display: grid;
      gap: var(--space-1);
      padding-top: var(--space-3);
    }

    .api-header-kv {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(140px, 240px) minmax(0, 1fr);
      padding: var(--space-1) var(--space-2);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      word-break: break-word;
    }

    .api-response-pre {
      white-space: pre-wrap;
      word-break: break-word;
    }

    .api-muted-p {
      margin: 0;
      color: var(--text-muted);
    }

    .api-truncate {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      max-width: 100%;
    }
  `,
  template: `
    <div class="ops-page">
      <z-page-header
        title="API-Studio &amp; Endpoint-Tester"
        sub="Auto-Route-Discovery, Live-HTTP-Client, automatisierte Assertions &amp; 1-Klick KI-Debugger"
      >
        @if (state.selectedWorkspace()) {
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="loadingState()"
            (click)="loadStudioState()"
          >
            <z-icon name="refresh" size="sm" />
            Aktualisieren
          </button>
        }
      </z-page-header>

      @if (!state.selectedWorkspace()) {
        <z-empty-state title="Kein Projekt ausgewählt">
          Wähle links ein Projekt aus oder richte zuerst einen Workspace ein, um automatisch erkannte API-Routen zu testen, Requests zu speichern und Fehler direkt an einen KI-Debugger zu übergeben.
          <a zBtn="primary" routerLink="/setup" zEmptyAction>Projekt einrichten</a>
        </z-empty-state>
      } @else {
        @let ws = state.selectedWorkspace()!;

        <!-- Workspace Context & Base-URL Bar -->
        <section class="api-context-bar" aria-label="Workspace-Kontext und Basis-URL">
          <div class="api-context-meta">
            <div class="z-cluster">
              <z-badge status="info" [dot]="true">Workspace: {{ ws.name }}</z-badge>
              @if (detectedFrameworks().length > 0) {
                @for (fw of detectedFrameworks().slice(0, 3); track fw) {
                  <z-badge status="neutral">{{ fw }}</z-badge>
                }
              }
            </div>
            <span class="caption z-mono z-subtle api-truncate" [title]="ws.path">{{ ws.path }}</span>
          </div>

          <div class="api-base-url-row">
            <div class="api-base-url-field">
              <z-field
                label="Basis-URL (für entdeckte Routen)"
                for="api-base-url"
                [hint]="baseUrlHintText()"
              >
                <input
                  zInput
                  size="sm"
                  mono
                  id="api-base-url"
                  name="baseUrl"
                  [ngModel]="baseUrl()"
                  (ngModelChange)="baseUrl.set($event)"
                  placeholder="http://localhost:8080"
                />
              </z-field>
            </div>
            @if (studioState()?.baseUrlHint && baseUrl() !== studioState()?.baseUrlHint) {
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                (click)="resetBaseUrlToHint()"
              >
                <z-icon name="restart_alt" size="sm" />
                Vorschlag
              </button>
            }
          </div>
        </section>

        <!-- Summary KPI Strip -->
        <z-metrics>
          <z-metric
            label="Entdeckte Routen"
            [value]="formatNum(routes().length)"
            [sub]="routesKpiSub()"
          />
          <z-metric
            label="Gespeicherte Requests"
            [value]="formatNum(savedRequests().length)"
            sub="Wiederverwendbare Collection"
          />
          <z-metric
            label="Verlauf"
            [value]="formatNum(historyEntries().length)"
            [sub]="historyKpiSub()"
          />
          <z-metric
            label="Letzte Latenz / Status"
            [value]="lastLatencyValue()"
            [unit]="lastLatencyUnit()"
            [sub]="lastStatusSub()"
          />
        </z-metrics>

        @if (stateError(); as err) {
          <z-alert status="danger" icon="error" title="API-Studio konnte nicht geladen werden">
            {{ err }}
          </z-alert>
        }

        @if (launchedDebugJob(); as debugJob) {
          <z-alert
            status="success"
            icon="rocket_launch"
            title="KI-Debugger in Mission Control gestartet"
          >
            <div class="z-stack" style="gap: var(--space-2);">
              <span>
                Job <span class="z-mono">{{ debugJob.job.id }}</span> analysiert
                <span class="z-mono">{{ debugJob.method }} {{ debugJob.url }}</span>
                (HTTP {{ debugJob.statusCode || 'Fehler' }}) auf
                <span class="z-mono">{{ debugJob.job.provider }}{{ debugJob.job.model ? ' · ' + debugJob.job.model : '' }}</span>.
              </span>
              <div class="z-cluster">
                <a zBtn="primary" size="sm" routerLink="/mission-control">
                  <z-icon name="terminal" size="sm" />
                  In Mission Control öffnen
                </a>
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  (click)="launchedDebugJob.set(null)"
                >
                  Hinweis schließen
                </button>
              </div>
            </div>
          </z-alert>
        }

        <!-- Environments ({{var}}) Panel -->
        <z-panel [title]="envPanelTitle" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            @if (activeEnvironment(); as env) {
              <z-badge status="info" [dot]="true">
                Aktiv: {{ env.name }} ({{ objectKeysCount(env.variables) }})
              </z-badge>
            } @else {
              <z-badge status="neutral">Keine Umgebung aktiv</z-badge>
            }
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              (click)="openNewEnvEditor()"
            >
              <z-icon name="add" size="sm" />
              Neue Umgebung
            </button>
          </div>

          <div class="z-stack">
            <div class="api-env-toolbar">
              <div class="api-env-select-wrap">
                <z-field
                  label="Aktive Umgebung"
                  for="api-active-env-select"
                  [hint]="envSyntaxHint"
                >
                  <z-select size="sm">
                    <select
                      id="api-active-env-select"
                      name="activeEnvironmentId"
                      [ngModel]="activeEnvironmentId()"
                      (ngModelChange)="onActiveEnvironmentChange($event)"
                    >
                      <option value="">Keine Umgebung</option>
                      @for (env of environments(); track env.id) {
                        <option [value]="env.id">
                          {{ env.name }} ({{ objectKeysCount(env.variables) }} Vars)
                        </option>
                      }
                    </select>
                  </z-select>
                </z-field>
              </div>

              @if (activeEnvironment(); as env) {
                <div class="z-cluster">
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="openEditEnvEditor(env)"
                  >
                    <z-icon name="edit" size="sm" />
                    Bearbeiten
                  </button>
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    [loading]="deletingEnvId() === env.id"
                    [disabled]="deletingEnvId() === env.id"
                    (click)="deleteActiveEnvironment(env)"
                  >
                    <z-icon name="delete" size="sm" />
                    Löschen
                  </button>
                </div>
              }
            </div>

            @if (activeEnvironmentVars().length > 0) {
              <div class="api-env-chips" role="group" aria-label="Variablen der aktiven Umgebung">
                <span class="caption z-muted">Variablen (Klick kopiert Platzhalter):</span>
                @for (v of activeEnvironmentVars(); track v.key) {
                  <button
                    type="button"
                    class="api-env-chip mono-sm"
                    [title]="v.isSecret ? 'Secret-Wert maskiert' : v.value"
                    (click)="copyText(formatVarPlaceholder(v.key), 'Platzhalter ' + formatVarPlaceholder(v.key))"
                  >
                    @if (v.isSecret) {
                      <z-icon name="lock" size="sm" />
                    }
                    <span>{{ formatVarPlaceholder(v.key) }}</span>
                    <span class="caption z-subtle">= {{ v.displayValue }}</span>
                  </button>
                }
              </div>
            } @else if (environments().length === 0 && !envEditorOpen()) {
              <p class="body-sm api-muted-p">
                Noch keine Umgebungen angelegt. Lege z.&nbsp;B. „Lokal“ oder „Staging“ mit Variablen wie
                <span class="z-mono">{{ formatVarPlaceholder('baseUrl') }}</span> und
                <span class="z-mono">{{ formatVarPlaceholder('token') }}</span> an — Secrets bleiben maskiert und werden erst beim Ausführen serverseitig aufgelöst.
              </p>
            }

            @if (envEditorOpen()) {
              <div class="api-env-editor">
                <div class="api-row-between">
                  <span class="title-sm">
                    {{ envEditorId() ? 'Umgebung bearbeiten' : 'Neue Umgebung anlegen' }}
                  </span>
                  <div class="z-cluster">
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      (click)="addEnvVarRow()"
                    >
                      <z-icon name="add" size="sm" />
                      Variable
                    </button>
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="closeEnvEditor()"
                    >
                      Abbrechen
                    </button>
                    <button
                      zBtn="primary"
                      size="sm"
                      type="button"
                      [loading]="savingEnv()"
                      [disabled]="!envEditorName().trim() || savingEnv()"
                      (click)="saveEnvEditor()"
                    >
                      <z-icon name="save" size="sm" />
                      Speichern
                    </button>
                  </div>
                </div>

                <z-field
                  label="Umgebungsname"
                  for="api-env-editor-name"
                  hint="z. B. Lokal, Staging, Produktion"
                >
                  <input
                    zInput
                    size="sm"
                    id="api-env-editor-name"
                    name="envEditorName"
                    [ngModel]="envEditorName()"
                    (ngModelChange)="envEditorName.set($event)"
                    placeholder="Staging"
                  />
                </z-field>

                <div class="api-kv-list">
                  @for (row of envEditorRows(); track row.id) {
                    <div class="api-env-var-row">
                      <input
                        zInput
                        size="sm"
                        mono
                        [attr.aria-label]="'Variablenname Zeile ' + row.id"
                        [ngModel]="row.key"
                        (ngModelChange)="updateEnvVarRow(row.id, 'key', $event)"
                        placeholder="Schlüssel (z. B. token, baseUrl)"
                      />
                      <input
                        zInput
                        size="sm"
                        mono
                        [type]="row.isSecret ? 'password' : 'text'"
                        autocomplete="off"
                        [attr.aria-label]="'Variablenwert Zeile ' + row.id"
                        [ngModel]="row.value"
                        (ngModelChange)="updateEnvVarRow(row.id, 'value', $event)"
                        [placeholder]="row.isSecret ? 'Secret (bleibt maskiert)' : 'Wert'"
                      />
                      <z-checkbox
                        [checked]="row.isSecret"
                        (checkedChange)="updateEnvVarSecret(row.id, $event)"
                      >
                        Secret
                      </z-checkbox>
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        aria-label="Variable entfernen"
                        (click)="removeEnvVarRow(row.id)"
                      >
                        <z-icon name="delete" size="sm" />
                      </button>
                    </div>
                  }
                </div>

                <span class="caption z-subtle">
                  Hinweis: Bestehende maskierte Secret-Werte bleiben beim Speichern erhalten, solange sie unverändert bleiben.
                  Nutze <span class="z-mono">{{ bearerTokenTemplate }}</span> im Authorization-Header oder Auth-Helper, damit gespeicherte Requests jederzeit wiederholbar bleiben.
                </span>
              </div>
            }
          </div>
        </z-panel>

        <!-- Two-Column Studio Workspace -->
        <div class="api-workspace-grid">
          <!-- =============================================================== -->
          <!-- LEFT SIDEBAR: ROUTE EXPLORER / SAVED / HISTORY                  -->
          <!-- =============================================================== -->
          <z-panel title="Endpoint-Explorer" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                [loading]="loadingState()"
                (click)="loadStudioState()"
              >
                <z-icon name="radar" size="sm" />
                Scannen
              </button>
            </div>

            <div class="z-stack">
              <z-segment
                ariaLabel="Endpoint-Explorer Bereiche"
                [options]="explorerTabOptions()"
                [value]="explorerTab()"
                (valueChange)="onExplorerTabChange($event)"
              />

              <!-- TAB 1: AUTO-DISCOVERED ROUTES -->
              @if (explorerTab() === 'routes') {
                <div class="api-explorer-filters">
                  <z-input-group icon="search">
                    <input
                      zInput
                      size="sm"
                      type="search"
                      aria-label="Routen durchsuchen"
                      [ngModel]="routeSearch()"
                      (ngModelChange)="routeSearch.set($event)"
                      placeholder="Pfad, Datei, Handler…"
                    />
                  </z-input-group>

                  <z-select size="sm">
                    <select
                      aria-label="Nach HTTP-Methode filtern"
                      [ngModel]="routeMethodFilter()"
                      (ngModelChange)="routeMethodFilter.set($event)"
                    >
                      @for (opt of routeMethodFilters; track opt.value) {
                        <option [value]="opt.value">{{ opt.label }}</option>
                      }
                    </select>
                  </z-select>
                </div>

                @if (loadingState() && routes().length === 0) {
                  <p class="body-sm api-muted-p">Scanne Quellcode &amp; OpenAPI-Spezifikationen nach Endpunkten…</p>
                } @else if (filteredRoutes().length === 0) {
                  <z-empty-state
                    [title]="routes().length === 0 ? 'Keine Routen entdeckt' : 'Keine passenden Routen'"
                  >
                    @if (routes().length === 0) {
                      Im Workspace wurden keine statisch erkennbaren HTTP-Routen gefunden. Du kannst trotzdem rechts jede beliebige URL testen.
                    } @else {
                      Passe Suchbegriff oder Methoden-Filter an, um alle {{ routes().length }} entdeckten Routen zu sehen.
                    }
                  </z-empty-state>
                } @else {
                  <div class="api-explorer-list" role="list" aria-label="Entdeckte API-Routen">
                    @for (route of filteredRoutes(); track route.id) {
                      @let isSelected = activeRouteSource()?.id === route.id;
                      <button
                        type="button"
                        role="listitem"
                        class="api-item-card"
                        [class.api-item-card--selected]="isSelected"
                        [class.api-item-card--info]="!isSelected && normalizeMethod(route.method) === 'GET'"
                        [class.api-item-card--success]="!isSelected && normalizeMethod(route.method) === 'POST'"
                        [class.api-item-card--warning]="!isSelected && (normalizeMethod(route.method) === 'PUT' || normalizeMethod(route.method) === 'PATCH')"
                        [class.api-item-card--danger]="!isSelected && normalizeMethod(route.method) === 'DELETE'"
                        (click)="selectDiscoveredRoute(route)"
                      >
                        <div class="api-row-between">
                          <div class="z-cluster">
                            <z-badge [status]="methodBadgeStatus(route.method)">
                              {{ normalizeMethod(route.method) }}
                            </z-badge>
                            <z-badge status="neutral">{{ route.framework }}</z-badge>
                            @if (route.layerName) {
                              <z-badge status="neutral">{{ route.layerName }}</z-badge>
                            }
                          </div>
                        </div>

                        <span class="mono-sm api-path-text" [title]="route.path">
                          {{ route.path }}
                        </span>

                        <div class="api-row-between">
                          <span
                            class="caption z-mono api-source-line"
                            [title]="route.file + ':' + route.line"
                          >
                            {{ route.file }}:{{ route.line }}
                          </span>
                          @if (route.handler) {
                            <span class="caption z-muted api-truncate">{{ route.handler }}</span>
                          }
                        </div>
                      </button>
                    }
                  </div>
                }
              }

              <!-- TAB 2: SAVED REQUESTS -->
              @if (explorerTab() === 'saved') {
                @if (savedRequests().length > 3) {
                  <z-input-group icon="search">
                    <input
                      zInput
                      size="sm"
                      type="search"
                      aria-label="Gespeicherte Requests durchsuchen"
                      [ngModel]="savedSearch()"
                      (ngModelChange)="savedSearch.set($event)"
                      placeholder="Name, URL oder Gruppe…"
                    />
                  </z-input-group>
                }

                @if (filteredSavedRequests().length === 0) {
                  <z-empty-state
                    [title]="savedRequests().length === 0 ? 'Noch keine gespeicherten Requests' : 'Keine Treffer'"
                  >
                    @if (savedRequests().length === 0) {
                      Konfiguriere rechts einen Request inkl. Headern &amp; Assertions und klicke auf „Speichern“, um ihn als wiederverwendbare Vorlage abzulegen.
                    } @else {
                      Kein gespeicherter Request passt zum aktuellen Suchbegriff.
                    }
                  </z-empty-state>
                } @else {
                  <div class="api-explorer-list" role="list" aria-label="Gespeicherte API-Requests">
                    @for (req of filteredSavedRequests(); track req.id) {
                      @let isSelected = activeSavedId() === req.id;
                      <div
                        role="listitem"
                        class="api-saved-card"
                        [class.api-saved-card--selected]="isSelected"
                      >
                        <div class="api-row-between">
                          <div class="z-cluster">
                            <z-badge [status]="methodBadgeStatus(req.method)">
                              {{ normalizeMethod(req.method) }}
                            </z-badge>
                            <span class="title-sm api-truncate">{{ req.name }}</span>
                          </div>
                          @if (req.group) {
                            <z-badge status="neutral">{{ req.group }}</z-badge>
                          }
                        </div>

                        <span class="caption z-mono z-muted api-path-text" [title]="req.url">
                          {{ req.url }}
                        </span>

                        <div class="api-row-between">
                          <div class="z-cluster">
                            @if ((req.assertions ?? []).length > 0) {
                              <z-badge status="info">
                                {{ (req.assertions ?? []).length }} Assertion{{ (req.assertions ?? []).length === 1 ? '' : 's' }}
                              </z-badge>
                            }
                            @if (req.auth?.type && req.auth?.type !== 'none') {
                              <z-badge status="neutral">{{ authLabel(req.auth?.type) }}</z-badge>
                            }
                            @if (req.environmentId && environmentNameById(req.environmentId); as envName) {
                              <z-badge status="neutral">Env: {{ envName }}</z-badge>
                            }
                            @if (req.updatedAt) {
                              <span class="caption z-subtle">{{ formatTime(req.updatedAt) }}</span>
                            }
                          </div>

                          <div class="z-cluster">
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              (click)="loadSavedRequest(req)"
                            >
                              <z-icon name="upload" size="sm" />
                              Laden
                            </button>
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              aria-label="Gespeicherten Request löschen"
                              [loading]="deletingSavedId() === req.id"
                              [disabled]="deletingSavedId() === req.id"
                              (click)="deleteSavedRequest(req)"
                            >
                              <z-icon name="delete" size="sm" />
                            </button>
                          </div>
                        </div>
                      </div>
                    }
                  </div>
                }
              }

              <!-- TAB 3: EXECUTION HISTORY -->
              @if (explorerTab() === 'history') {
                @if (historyEntries().length === 0) {
                  <z-empty-state title="Noch kein Ausführungsverlauf">
                    Sende rechts deinen ersten HTTP-Request, um Status-Codes, Latenzen und Assertion-Ergebnisse hier nachzuverfolgen.
                  </z-empty-state>
                } @else {
                  <div class="api-explorer-list" role="list" aria-label="Verlauf ausgeführter API-Requests">
                    @for (entry of historyEntries(); track entry.id) {
                      <button
                        type="button"
                        role="listitem"
                        class="api-item-card"
                        [class.api-item-card--success]="!entry.error && entry.statusCode >= 200 && entry.statusCode < 300 && entry.allPassed"
                        [class.api-item-card--warning]="!entry.error && entry.statusCode >= 400 && entry.statusCode < 500"
                        [class.api-item-card--danger]="!!entry.error || entry.statusCode >= 500 || entry.statusCode === 0 || !entry.allPassed"
                        (click)="loadHistoryEntry(entry)"
                      >
                        <div class="api-row-between">
                          <div class="z-cluster">
                            <z-badge [status]="methodBadgeStatus(entry.method)">
                              {{ normalizeMethod(entry.method) }}
                            </z-badge>
                            <z-badge [status]="httpStatusBadge(entry.statusCode, entry.error)">
                              {{ entry.statusCode > 0 ? entry.statusCode : 'Fehler' }}
                            </z-badge>
                          </div>

                          <div class="z-cluster">
                            @if (hasHistorySnapshot(entry.id)) {
                              <z-badge status="info">Vollständig</z-badge>
                            }
                            <z-badge [status]="entry.allPassed && !entry.error ? 'success' : 'danger'">
                              {{ entry.allPassed && !entry.error ? 'OK' : 'Fehlgeschlagen' }}
                            </z-badge>
                          </div>
                        </div>

                        <span class="mono-sm api-path-text" [title]="entry.url">
                          {{ entry.url }}
                        </span>

                        <div class="api-row-between">
                          <span class="caption z-mono z-muted">{{ formatNum(entry.latencyMs) }}&nbsp;ms</span>
                          <span class="caption z-subtle">{{ formatTime(entry.timestamp) }}</span>
                        </div>
                      </button>
                    }
                  </div>
                }
              }
            </div>
          </z-panel>

          <!-- =============================================================== -->
          <!-- RIGHT MAIN PANE: REQUEST BUILDER & LIVE RESPONSE VIEWER         -->
          <!-- =============================================================== -->
          <div class="api-main-col">
            <!-- REQUEST BUILDER PANEL -->
            <z-panel title="Request Builder" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                @if (activeSavedId()) {
                  <z-badge status="info" [dot]="true">Gespeichert</z-badge>
                }
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [loading]="exportingCurl()"
                  [disabled]="!requestUrl().trim() || exportingCurl()"
                  (click)="copyAsCurl()"
                >
                  <z-icon name="terminal" size="sm" />
                  Als cURL kopieren
                </button>
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  (click)="resetBuilder()"
                >
                  <z-icon name="add" size="sm" />
                  Neuer Request
                </button>
              </div>

              <div class="z-stack">
                <!-- Linked discovered route source banner -->
                @if (activeRouteSource(); as src) {
                  <div class="api-source-banner">
                    <div class="z-cluster">
                      <z-icon name="code" size="sm" />
                      <span class="caption">Entdeckte Quelle:</span>
                      <span class="mono-sm">{{ src.file }}:{{ src.line }}</span>
                      @if (src.handler) {
                        <z-badge status="neutral">{{ src.handler }}</z-badge>
                      }
                      <z-badge status="info">{{ src.framework }}</z-badge>
                    </div>
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      aria-label="Quellcode-Verknüpfung entfernen"
                      (click)="activeRouteSource.set(null)"
                    >
                      <z-icon name="close" size="sm" />
                    </button>
                  </div>
                }

                <!-- Primary Method + URL + Send + Save Bar -->
                <div class="api-url-bar">
                  <z-field label="Methode" for="api-req-method">
                    <z-select>
                      <select
                        id="api-req-method"
                        name="requestMethod"
                        [ngModel]="method()"
                        (ngModelChange)="onMethodChange($event)"
                      >
                        @for (m of httpMethods; track m) {
                          <option [value]="m">{{ m }}</option>
                        }
                      </select>
                    </z-select>
                  </z-field>

                  <z-field label="Ziel-URL" for="api-req-url">
                    <input
                      zInput
                      mono
                      id="api-req-url"
                      name="requestUrl"
                      [ngModel]="requestUrl()"
                      (ngModelChange)="requestUrl.set($event)"
                      (keydown.enter)="sendRequest()"
                      placeholder="http://localhost:8080/api/health"
                    />
                  </z-field>

                  <button
                    zBtn="primary"
                    type="button"
                    [loading]="sending()"
                    [disabled]="!canSendRequest()"
                    (click)="sendRequest()"
                  >
                    <z-icon name="send" size="sm" />
                    Senden
                  </button>

                  <button
                    zBtn="secondary"
                    type="button"
                    [loading]="savingRequest()"
                    [disabled]="!canSendRequest()"
                    (click)="saveCurrentRequest()"
                  >
                    <z-icon name="bookmark_add" size="sm" />
                    Speichern
                  </button>
                </div>

                <!-- Optional Request Name, Group & Timeout Row -->
                <div class="api-save-meta-row">
                  <z-field
                    label="Request-Name (optional)"
                    for="api-req-name"
                    hint="Für Collection &amp; Verlauf (sonst automatisch aus Methode + Pfad)."
                  >
                    <input
                      zInput
                      size="sm"
                      id="api-req-name"
                      name="requestName"
                      [ngModel]="requestName()"
                      (ngModelChange)="requestName.set($event)"
                      placeholder="z. B. Health-Check oder Benutzer anlegen"
                    />
                  </z-field>

                  <z-field
                    label="Gruppe (optional)"
                    for="api-req-group"
                    hint="z. B. Auth, Billing, Admin"
                  >
                    <input
                      zInput
                      size="sm"
                      id="api-req-group"
                      name="requestGroup"
                      [ngModel]="requestGroup()"
                      (ngModelChange)="requestGroup.set($event)"
                      placeholder="Allgemein"
                    />
                  </z-field>

                  <z-field
                    label="Timeout (ms)"
                    for="api-req-timeout"
                    hint="Standard: 15.000 ms"
                  >
                    <input
                      zInput
                      size="sm"
                      mono
                      type="number"
                      min="500"
                      max="120000"
                      step="500"
                      id="api-req-timeout"
                      name="requestTimeoutMs"
                      [ngModel]="timeoutMs()"
                      (ngModelChange)="onTimeoutChange($event)"
                    />
                  </z-field>
                </div>

                <!-- Auth-Helper & Redirect Options -->
                <div class="api-auth-box">
                  <div class="api-auth-top">
                    <div class="api-auth-type-wrap">
                      <z-field label="Auth-Helper" for="api-auth-type">
                        <z-select size="sm">
                          <select
                            id="api-auth-type"
                            name="authType"
                            [ngModel]="authType()"
                            (ngModelChange)="onAuthTypeChange($event)"
                          >
                            @for (opt of authTypeOptions; track opt.value) {
                              <option [value]="opt.value">{{ opt.label }}</option>
                            }
                          </select>
                        </z-select>
                      </z-field>
                    </div>

                    <div class="z-cluster">
                      <z-checkbox
                        [checked]="followRedirects()"
                        (checkedChange)="followRedirects.set($event)"
                      >
                        Redirects folgen
                      </z-checkbox>
                      @if (activeEnvironment(); as env) {
                        <z-badge status="info">Env: {{ env.name }}</z-badge>
                      }
                    </div>
                  </div>

                  @if (authType() === 'bearer') {
                    <div class="api-auth-fields">
                      <z-field
                        label="Bearer Token"
                        for="api-auth-token"
                        [hint]="authVarHint"
                      >
                        <input
                          zInput
                          size="sm"
                          mono
                          [type]="isTemplateRef(authToken()) ? 'text' : 'password'"
                          autocomplete="off"
                          id="api-auth-token"
                          name="authToken"
                          [ngModel]="authToken()"
                          (ngModelChange)="authToken.set($event)"
                          [placeholder]="formatVarPlaceholder('token')"
                        />
                      </z-field>
                    </div>
                  }

                  @if (authType() === 'basic') {
                    <div class="api-auth-fields">
                      <z-field label="Benutzername" for="api-auth-username">
                        <input
                          zInput
                          size="sm"
                          mono
                          id="api-auth-username"
                          name="authUsername"
                          [ngModel]="authUsername()"
                          (ngModelChange)="authUsername.set($event)"
                          [placeholder]="formatVarPlaceholder('username')"
                        />
                      </z-field>
                      <z-field label="Passwort" for="api-auth-password">
                        <input
                          zInput
                          size="sm"
                          mono
                          [type]="isTemplateRef(authPassword()) ? 'text' : 'password'"
                          autocomplete="off"
                          id="api-auth-password"
                          name="authPassword"
                          [ngModel]="authPassword()"
                          (ngModelChange)="authPassword.set($event)"
                          [placeholder]="formatVarPlaceholder('password')"
                        />
                      </z-field>
                    </div>
                  }

                  @if (authType() === 'api_key') {
                    <div class="api-auth-fields">
                      <z-field label="Header-Name" for="api-auth-header">
                        <input
                          zInput
                          size="sm"
                          mono
                          id="api-auth-header"
                          name="authHeaderName"
                          [ngModel]="authHeaderName()"
                          (ngModelChange)="authHeaderName.set($event)"
                          placeholder="X-API-Key"
                        />
                      </z-field>
                      <z-field label="API-Key Wert" for="api-auth-value">
                        <input
                          zInput
                          size="sm"
                          mono
                          [type]="isTemplateRef(authApiKeyValue()) ? 'text' : 'password'"
                          autocomplete="off"
                          id="api-auth-value"
                          name="authApiKeyValue"
                          [ngModel]="authApiKeyValue()"
                          (ngModelChange)="authApiKeyValue.set($event)"
                          [placeholder]="formatVarPlaceholder('apiKey')"
                        />
                      </z-field>
                    </div>
                  }
                </div>

                <!-- Request Sub-Tabs: Headers / JSON Body / Assertions -->
                <div class="api-row-between">
                  <z-segment
                    ariaLabel="Request-Konfiguration"
                    [options]="requestTabOptions()"
                    [value]="requestTab()"
                    (valueChange)="onRequestTabChange($event)"
                  />

                  @if (requestTab() === 'headers') {
                    <div class="z-cluster">
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        (click)="applyHeaderPreset('Content-Type', 'application/json')"
                      >
                        + JSON-Header
                      </button>
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        (click)="applyHeaderPreset('Authorization', bearerTokenTemplate)"
                      >
                        + Bearer Auth
                      </button>
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        (click)="addHeaderRow()"
                      >
                        <z-icon name="add" size="sm" />
                        Header
                      </button>
                    </div>
                  }

                  @if (requestTab() === 'body') {
                    <div class="z-cluster">
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        [disabled]="!requestBody().trim()"
                        (click)="formatJsonBody()"
                      >
                        <z-icon name="data_object" size="sm" />
                        JSON formatieren
                      </button>
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        [disabled]="!requestBody().trim()"
                        (click)="minifyJsonBody()"
                      >
                        Minimieren
                      </button>
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        [disabled]="!requestBody()"
                        (click)="requestBody.set('')"
                      >
                        Leeren
                      </button>
                    </div>
                  }

                  @if (requestTab() === 'assertions') {
                    <div class="z-cluster">
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        (click)="addAssertionPreset('status_2xx')"
                      >
                        + Status 2xx
                      </button>
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        (click)="addAssertionPreset('latency_lt_ms', '', '500')"
                      >
                        + &lt; 500&nbsp;ms
                      </button>
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        (click)="addAssertionRow()"
                      >
                        <z-icon name="add" size="sm" />
                        Assertion
                      </button>
                    </div>
                  }
                </div>

                <!-- SUB-TAB: HEADERS -->
                @if (requestTab() === 'headers') {
                  @if (headerRows().length === 0) {
                    <p class="body-sm api-muted-p">
                      Noch keine Request-Header definiert. Nutze „+ Header“ oder einen Schnell-Preset wie JSON-Header oder Bearer Auth.
                    </p>
                  } @else {
                    <div class="api-kv-list">
                      @for (row of headerRows(); track row.id) {
                        <div class="api-kv-row">
                          <input
                            zInput
                            size="sm"
                            mono
                            [attr.aria-label]="'Header-Name Zeile ' + row.id"
                            [ngModel]="row.key"
                            (ngModelChange)="updateHeaderRow(row.id, 'key', $event)"
                            placeholder="Header-Name (z. B. Accept)"
                          />
                          <input
                            zInput
                            size="sm"
                            mono
                            [attr.aria-label]="'Header-Wert Zeile ' + row.id"
                            [ngModel]="row.value"
                            (ngModelChange)="updateHeaderRow(row.id, 'value', $event)"
                            placeholder="Wert (z. B. application/json)"
                          />
                          <button
                            zBtn="ghost"
                            size="sm"
                            type="button"
                            aria-label="Header entfernen"
                            (click)="removeHeaderRow(row.id)"
                          >
                            <z-icon name="delete" size="sm" />
                          </button>
                        </div>
                      }
                    </div>
                  }
                }

                <!-- SUB-TAB: JSON BODY -->
                @if (requestTab() === 'body') {
                  @if (!methodSupportsBody()) {
                    <z-alert status="info" icon="info" title="Body bei {{ method() }}-Requests">
                      HTTP-{{ method() }}-Requests senden in der Regel keinen Request-Body. Für JSON-Payloads wechsle auf POST, PUT oder PATCH.
                    </z-alert>
                  }

                  <z-field
                    label="Request-Body (JSON / Text)"
                    for="api-req-body"
                    hint="Tipp: Mit „JSON formatieren“ wird das JSON validiert und sauber eingerückt."
                  >
                    <textarea
                      zInput
                      mono
                      id="api-req-body"
                      class="ops-editor"
                      rows="8"
                      [ngModel]="requestBody()"
                      (ngModelChange)="requestBody.set($event)"
                      placeholder='{"key": "value"}'
                    ></textarea>
                  </z-field>
                }

                <!-- SUB-TAB: AUTOMATED ASSERTIONS -->
                @if (requestTab() === 'assertions') {
                  @if (assertionRows().length === 0) {
                    <p class="body-sm api-muted-p">
                      Füge automatisierte Assertions hinzu, um Status-Codes, JSON-Felder, Header oder Antwortzeiten bei jedem Request automatisch zu prüfen.
                    </p>
                  } @else {
                    <div class="api-kv-list">
                      @for (row of assertionRows(); track row.id) {
                        @let meta = getAssertionMeta(row.type);
                        <div class="api-assertion-row">
                          <div class="api-assertion-grid">
                            <z-field label="Prüfungstyp" [for]="'api-assert-type-' + row.id">
                              <z-select size="sm">
                                <select
                                  [id]="'api-assert-type-' + row.id"
                                  [ngModel]="row.type"
                                  (ngModelChange)="updateAssertionRow(row.id, 'type', $event)"
                                >
                                  @for (aType of assertionTypes; track aType.value) {
                                    <option [value]="aType.value">{{ aType.label }}</option>
                                  }
                                </select>
                              </z-select>
                            </z-field>

                            @if (meta.needsTarget) {
                              <z-field [label]="meta.targetLabel" [for]="'api-assert-target-' + row.id">
                                <input
                                  zInput
                                  size="sm"
                                  mono
                                  [id]="'api-assert-target-' + row.id"
                                  [ngModel]="row.target"
                                  (ngModelChange)="updateAssertionRow(row.id, 'target', $event)"
                                  [placeholder]="meta.targetPlaceholder"
                                />
                              </z-field>
                            } @else {
                              <div>
                                <span class="caption z-subtle">{{ meta.hint }}</span>
                              </div>
                            }

                            @if (meta.needsExpected) {
                              <z-field [label]="meta.expectedLabel" [for]="'api-assert-expected-' + row.id">
                                <input
                                  zInput
                                  size="sm"
                                  mono
                                  [id]="'api-assert-expected-' + row.id"
                                  [ngModel]="row.expected"
                                  (ngModelChange)="updateAssertionRow(row.id, 'expected', $event)"
                                  [placeholder]="meta.expectedPlaceholder"
                                />
                              </z-field>
                            } @else {
                              <div></div>
                            }

                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              aria-label="Assertion entfernen"
                              (click)="removeAssertionRow(row.id)"
                            >
                              <z-icon name="delete" size="sm" />
                            </button>
                          </div>
                        </div>
                      }
                    </div>
                  }
                }
              </div>
            </z-panel>

            <!-- LIVE RESPONSE PANEL -->
            <z-panel title="Live-Response &amp; KI-Debugger" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                @if (lastResponse(); as res) {
                  <span class="caption z-subtle">{{ formatTime(res.timestamp) }}</span>
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    (click)="copyText(formattedResponseBody(), 'Response-Body')"
                  >
                    <z-icon name="content_copy" size="sm" />
                    Body kopieren
                  </button>
                }
              </div>

              @if (sending()) {
                <p class="body-sm api-muted-p">
                  Sende <span class="z-mono">{{ method() }} {{ requestUrl() }}</span>…
                </p>
              } @else if (!lastResponse()) {
                <z-empty-state title="Noch keine Antwort empfangen">
                  Wähle links eine entdeckte Route oder gib oben eine URL ein und klicke auf „Senden“, um Status, Latenz, Assertions und Response-Body live zu prüfen.
                </z-empty-state>
              } @else {
                @let res = lastResponse()!;
                <div class="z-stack">
                  <!-- Response Status & Metrics Summary -->
                  <div class="api-response-summary">
                    <div class="z-cluster">
                      <z-badge [status]="httpStatusBadge(res.statusCode, res.error)" [dot]="true">
                        {{ responseStatusLabel(res) }}
                      </z-badge>
                      <z-badge status="neutral">
                        {{ formatNum(res.latencyMs) }}&nbsp;ms
                      </z-badge>
                      <z-badge status="neutral">
                        {{ formatBytes(res.sizeBytes) }}
                      </z-badge>
                      @if (res.isJson) {
                        <z-badge status="info">JSON</z-badge>
                      }
                      @if (res.bodyTruncated) {
                        <z-badge status="warning">Body gekürzt</z-badge>
                      }
                      @if ((res.assertions ?? []).length > 0) {
                        <z-badge [status]="res.allPassed ? 'success' : 'danger'" [dot]="true">
                          {{ passedAssertionsCount() }} / {{ (res.assertions ?? []).length }} Assertions bestanden
                        </z-badge>
                      }
                    </div>

                    <button
                      [zBtn]="shouldHighlightDebugCta() ? 'primary' : 'secondary'"
                      size="sm"
                      type="button"
                      [loading]="debuggingWithAI()"
                      [disabled]="debuggingWithAI()"
                      (click)="debugResponseWithAI()"
                    >
                      <z-icon name="auto_awesome" size="sm" />
                      Mit KI debuggen
                    </button>
                  </div>

                  @if (res.error) {
                    <z-alert status="danger" icon="error" title="HTTP-Ausführung fehlgeschlagen">
                      {{ res.error }}
                    </z-alert>
                  }

                  <!-- Optional AI Debug Focus Input + Context Preview -->
                  <div class="api-debug-bar">
                    <div class="api-debug-row">
                      <z-field
                        label="KI-Debugger Fokus (optional)"
                        for="api-ai-focus"
                        [hint]="aiDebugContextHint()"
                      >
                        <input
                          zInput
                          size="sm"
                          id="api-ai-focus"
                          name="aiDebugFocus"
                          [ngModel]="aiDebugFocus()"
                          (ngModelChange)="aiDebugFocus.set($event)"
                          placeholder="z. B. Prüfe Validierung und Datenbank-Query für diesen Endpoint"
                        />
                      </z-field>

                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        [loading]="debuggingWithAI()"
                        [disabled]="debuggingWithAI()"
                        (click)="debugResponseWithAI()"
                      >
                        <z-icon name="smart_toy" size="sm" />
                        An Mission Control senden
                      </button>
                    </div>
                  </div>

                  <!-- Assertion Results -->
                  @if ((res.assertions ?? []).length > 0) {
                    <div class="z-stack" style="gap: var(--space-2);">
                      <div class="api-row-between">
                        <span class="title-sm">Assertion-Ergebnisse</span>
                        <z-badge [status]="res.allPassed ? 'success' : 'danger'">
                          {{ res.allPassed ? 'Alle bestanden' : 'Abweichungen erkannt' }}
                        </z-badge>
                      </div>

                      <div class="api-assertion-result-list">
                        @for (a of res.assertions; track $index) {
                          <div
                            class="api-assertion-result"
                            [class.api-assertion-result--pass]="a.passed"
                            [class.api-assertion-result--fail]="!a.passed"
                          >
                            <div class="api-row-between">
                              <div class="z-cluster">
                                <z-icon
                                  [name]="a.passed ? 'check_circle' : 'cancel'"
                                  size="sm"
                                />
                                <span class="title-sm">{{ formatAssertionSpecLabel(a.spec) }}</span>
                              </div>
                              <z-badge [status]="a.passed ? 'success' : 'danger'">
                                {{ a.passed ? 'Bestanden' : 'Fehlgeschlagen' }}
                              </z-badge>
                            </div>

                            <div class="z-cluster">
                              @if (a.spec.expected) {
                                <span class="caption z-mono">
                                  Erwartet: {{ a.spec.expected }}
                                </span>
                              }
                              @if (a.actual) {
                                <span class="caption z-mono z-muted">
                                  Tatsächlich: {{ a.actual }}
                                </span>
                              }
                            </div>

                            @if (a.message) {
                              <span class="caption z-muted">{{ a.message }}</span>
                            }
                          </div>
                        }
                      </div>
                    </div>
                  }

                  <!-- Formatted Response Body -->
                  <div class="z-stack" style="gap: var(--space-2);">
                    <div class="api-row-between">
                      <span class="title-sm">Response-Body</span>
                      <div class="z-cluster">
                        @if (canPrettyPrintResponse()) {
                          <button
                            zBtn="ghost"
                            size="sm"
                            type="button"
                            (click)="prettyPrintResponse.set(!prettyPrintResponse())"
                          >
                            <z-icon name="data_object" size="sm" />
                            {{ prettyPrintResponse() ? 'Rohansicht' : 'JSON formatieren' }}
                          </button>
                        }
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [disabled]="!res.body"
                          (click)="copyText(formattedResponseBody(), 'Response-Body')"
                        >
                          <z-icon name="content_copy" size="sm" />
                          Kopieren
                        </button>
                      </div>
                    </div>

                    @if (res.body) {
                      <pre class="ops-code-box mono-sm api-response-pre">{{ formattedResponseBody() }}</pre>
                    } @else {
                      <p class="body-sm api-muted-p">(Leerer Response-Body)</p>
                    }
                  </div>

                  <!-- Collapsible Response Headers -->
                  <z-disclosure
                    title="Response-Header"
                    [summary]="responseHeadersList().length + ' Header'"
                  >
                    @if (responseHeadersList().length === 0) {
                      <p class="body-sm api-muted-p" style="padding-top: var(--space-2);">
                        Keine Response-Header empfangen.
                      </p>
                    } @else {
                      <div class="api-headers-list">
                        @for (hdr of responseHeadersList(); track hdr.key) {
                          <div class="api-header-kv mono-sm">
                            <span class="z-subtle">{{ hdr.key }}</span>
                            <span>{{ hdr.value }}</span>
                          </div>
                        }
                      </div>
                    }
                  </z-disclosure>
                </div>
              }
            </z-panel>
          </div>
        </div>
      }
    </div>
  `,
})
export class ApiStudioComponent {
  private readonly api = inject(ApiService);
  private readonly deepApi = inject(DevOpsDeepApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  readonly state = inject(WorkstationStateService);

  readonly httpMethods = HTTP_METHODS;
  readonly authTypeOptions = AUTH_TYPE_OPTIONS;
  readonly routeMethodFilters = ROUTE_METHOD_FILTERS;
  readonly assertionTypes = ASSERTION_TYPES;
  readonly envPanelTitle = 'Umgebungen ({{var}})';
  readonly envSyntaxHint = 'Nutze {{var}} in URL, Headern, Auth & Body — Secrets bleiben maskiert.';
  readonly authVarHint = 'Unterstützt {{var}}-Platzhalter aus der aktiven Umgebung (z. B. {{token}}).';
  readonly bearerTokenTemplate = 'Bearer {{token}}';

  // Workspace studio state
  readonly loadingState = signal(false);
  readonly stateError = signal('');
  readonly studioState = signal<DeepAPIStudioState | null>(null);
  readonly baseUrl = signal('');

  // Environments ({{var}}) state
  readonly environments = signal<APIEnvironment[]>([]);
  readonly activeEnvironmentId = signal('');
  readonly envEditorOpen = signal(false);
  readonly envEditorId = signal('');
  readonly envEditorName = signal('');
  readonly envEditorRows = signal<EnvVarRow[]>([]);
  readonly savingEnv = signal(false);
  readonly deletingEnvId = signal('');

  // Explorer sidebar state
  readonly explorerTab = signal<ExplorerTab>('routes');
  readonly routeSearch = signal('');
  readonly routeMethodFilter = signal('ALL');
  readonly savedSearch = signal('');
  readonly deletingSavedId = signal('');

  // Request builder state
  readonly activeSavedId = signal('');
  readonly activeRouteSource = signal<ActiveRouteSource | null>(null);
  readonly method = signal<HttpMethod>('GET');
  readonly requestUrl = signal('');
  readonly requestName = signal('');
  readonly requestGroup = signal('');
  readonly timeoutMs = signal(15000);
  readonly authType = signal<APIAuthType>('none');
  readonly authToken = signal('');
  readonly authUsername = signal('');
  readonly authPassword = signal('');
  readonly authHeaderName = signal('X-API-Key');
  readonly authApiKeyValue = signal('');
  readonly followRedirects = signal(true);
  readonly requestTab = signal<RequestConfigTab>('headers');
  readonly headerRows = signal<HeaderRow[]>([
    { id: 1, key: 'Accept', value: 'application/json' },
  ]);
  readonly requestBody = signal('');
  readonly assertionRows = signal<AssertionRow[]>([
    { id: 1, type: 'status_2xx', target: '', expected: '' },
  ]);

  // Execution & response state
  readonly sending = signal(false);
  readonly savingRequest = signal(false);
  readonly exportingCurl = signal(false);
  readonly lastResponse = signal<APIExecuteResponse | null>(null);
  readonly prettyPrintResponse = signal(true);

  // AI Debug state
  readonly aiDebugFocus = signal('');
  readonly debuggingWithAI = signal(false);
  readonly launchedDebugJob = signal<{
    job: Job;
    method: string;
    url: string;
    statusCode: number;
  } | null>(null);

  private workspaceEpoch = 0;
  private nextHeaderId = 2;
  private nextAssertionId = 2;
  private nextEnvVarId = 1;
  private readonly numberFmt = new Intl.NumberFormat('de-DE');
  private readonly secretKeysByEnv = new Map<string, Set<string>>();
  private readonly historySnapshots = new Map<string, Map<string, HistoryRequestSnapshot>>();
  private readonly historySnapshotVersion = signal(0);

  // Derived data
  readonly routes = computed<DiscoveredRoute[]>(() => this.studioState()?.routes ?? []);
  readonly savedRequests = computed<DeepSavedAPIRequest[]>(() => this.studioState()?.saved ?? []);
  readonly historyEntries = computed<APIHistoryEntry[]>(() => this.studioState()?.history ?? []);

  readonly activeEnvironment = computed<APIEnvironment | null>(() => {
    const id = this.activeEnvironmentId();
    if (!id) return null;
    return this.environments().find((e) => e.id === id) ?? null;
  });

  readonly activeEnvironmentVars = computed<
    { key: string; value: string; displayValue: string; isSecret: boolean }[]
  >(() => {
    const env = this.activeEnvironment();
    if (!env || !env.variables) return [];
    return Object.entries(env.variables)
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([key, value]) => {
        const isSecret = this.isSecretEnvEntry(env.id, key, value);
        const displayValue = isSecret
          ? this.looksMasked(value)
            ? value
            : '••••'
          : value.length > 32
            ? value.slice(0, 32) + '…'
            : value;
        return { key, value, displayValue, isSecret };
      });
  });

  readonly detectedFrameworks = computed<string[]>(() => {
    const unique = new Set<string>();
    for (const r of this.routes()) {
      if (r.framework) unique.add(r.framework);
    }
    return Array.from(unique);
  });

  readonly explorerTabOptions = computed<readonly ZSegmentOption[]>(() => [
    { value: 'routes', label: `Routen (${this.routes().length})` },
    { value: 'saved', label: `Gespeichert (${this.savedRequests().length})` },
    { value: 'history', label: `Verlauf (${this.historyEntries().length})` },
  ]);

  readonly activeHeadersCount = computed(
    () => this.headerRows().filter((h) => h.key.trim().length > 0).length,
  );

  readonly requestTabOptions = computed<readonly ZSegmentOption[]>(() => [
    { value: 'headers', label: `Header (${this.activeHeadersCount()})` },
    { value: 'body', label: this.requestBody().trim() ? 'Body •' : 'Body' },
    { value: 'assertions', label: `Assertions (${this.assertionRows().length})` },
  ]);

  readonly filteredRoutes = computed<DiscoveredRoute[]>(() => {
    const query = this.routeSearch().trim().toLowerCase();
    const methodFilter = this.routeMethodFilter();
    return this.routes().filter((route) => {
      if (methodFilter !== 'ALL' && this.normalizeMethod(route.method) !== methodFilter) {
        return false;
      }
      if (!query) return true;
      const hay = `${route.method} ${route.path} ${route.framework} ${route.file} ${route.handler ?? ''} ${route.layerName ?? ''} ${route.description ?? ''}`.toLowerCase();
      return hay.includes(query);
    });
  });

  readonly filteredSavedRequests = computed<DeepSavedAPIRequest[]>(() => {
    const query = this.savedSearch().trim().toLowerCase();
    if (!query) return this.savedRequests();
    return this.savedRequests().filter((req) => {
      const hay = `${req.name} ${req.method} ${req.url} ${req.group ?? ''}`.toLowerCase();
      return hay.includes(query);
    });
  });

  readonly methodSupportsBody = computed(() => {
    const m = this.method();
    return m === 'POST' || m === 'PUT' || m === 'PATCH' || m === 'DELETE';
  });

  readonly canSendRequest = computed(
    () => !this.sending() && this.requestUrl().trim().length > 0,
  );

  readonly baseUrlHintText = computed(() => {
    const hint = this.studioState()?.baseUrlHint;
    if (hint) {
      return `Erkannter Vorschlag: ${hint}`;
    }
    return 'Wird beim Klick auf eine entdeckte Route vor den Pfad gesetzt.';
  });

  readonly routesKpiSub = computed(() => {
    const fws = this.detectedFrameworks();
    if (fws.length > 0) {
      return fws.slice(0, 2).join(' · ') + (fws.length > 2 ? ` (+${fws.length - 2})` : '');
    }
    return 'Statisch aus Code & OpenAPI';
  });

  readonly historyKpiSub = computed(() => {
    const entries = this.historyEntries();
    if (entries.length === 0) return 'Noch keine Ausführungen';
    const okCount = entries.filter((e) => !e.error && e.allPassed).length;
    return `${okCount} von ${entries.length} erfolgreich`;
  });

  readonly lastLatencyValue = computed(() => {
    const res = this.lastResponse();
    if (res) return this.formatNum(res.latencyMs);
    const latest = this.historyEntries()[0];
    if (latest) return this.formatNum(latest.latencyMs);
    return '—';
  });

  readonly lastLatencyUnit = computed(() => {
    if (this.lastResponse() || this.historyEntries().length > 0) return 'ms';
    return '';
  });

  readonly lastStatusSub = computed(() => {
    const res = this.lastResponse();
    if (res) {
      if (res.error) return 'Netzwerk- oder Timeout-Fehler';
      return `HTTP ${res.statusCode} ${res.statusText || ''}`.trim();
    }
    const latest = this.historyEntries()[0];
    if (latest) {
      return latest.statusCode > 0
        ? `Letzter Lauf: HTTP ${latest.statusCode}`
        : 'Letzter Lauf: Fehler';
    }
    return 'Noch kein Request gesendet';
  });

  readonly passedAssertionsCount = computed(() => {
    const res = this.lastResponse();
    if (!res) return 0;
    return (res.assertions ?? []).filter((a) => a.passed).length;
  });

  readonly shouldHighlightDebugCta = computed(() => {
    const res = this.lastResponse();
    if (!res) return false;
    return Boolean(res.error) || res.statusCode === 0 || res.statusCode >= 400 || !res.allPassed;
  });

  readonly aiDebugContextHint = computed(() => {
    const src = this.activeRouteSource();
    if (src) {
      return `Übergibt Methode, URL, Status, Response-Body sowie Quellcode-Position ${src.file}:${src.line} an Mission Control.`;
    }
    return 'Übergibt Methode, URL, Status-Code und Response-Body an einen autonomen Debug-Agenten in Mission Control.';
  });

  readonly responseHeadersList = computed<{ key: string; value: string }[]>(() => {
    const hdrs = this.lastResponse()?.headers;
    if (!hdrs) return [];
    return Object.entries(hdrs)
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([key, value]) => ({ key, value }));
  });

  readonly canPrettyPrintResponse = computed(() => {
    const res = this.lastResponse();
    if (!res || !res.body) return false;
    if (res.isJson) return true;
    const trimmed = res.body.trim();
    return (
      (trimmed.startsWith('{') && trimmed.endsWith('}')) ||
      (trimmed.startsWith('[') && trimmed.endsWith(']'))
    );
  });

  readonly formattedResponseBody = computed(() => {
    const res = this.lastResponse();
    if (!res?.body) return '';
    if (!this.prettyPrintResponse()) return res.body;
    if (!this.canPrettyPrintResponse()) return res.body;
    try {
      return JSON.stringify(JSON.parse(res.body), null, 2);
    } catch {
      return res.body;
    }
  });

  private lastWorkspaceId: string | null = null;

  constructor() {
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      untracked(() => {
        this.workspaceEpoch += 1;
        this.resetForWorkspaceChange();
        if (wsId) {
          void this.loadStudioState();
        }
      });
    });
  }

  private resetForWorkspaceChange(): void {
    this.studioState.set(null);
    this.stateError.set('');
    this.baseUrl.set('');
    this.environments.set([]);
    this.activeEnvironmentId.set('');
    this.closeEnvEditor();
    this.routeSearch.set('');
    this.routeMethodFilter.set('ALL');
    this.savedSearch.set('');
    this.activeSavedId.set('');
    this.activeRouteSource.set(null);
    this.method.set('GET');
    this.requestUrl.set('');
    this.requestName.set('');
    this.requestGroup.set('');
    this.resetAuthState();
    this.followRedirects.set(true);
    this.requestBody.set('');
    this.headerRows.set([{ id: this.nextHeaderId++, key: 'Accept', value: 'application/json' }]);
    this.assertionRows.set([{ id: this.nextAssertionId++, type: 'status_2xx', target: '', expected: '' }]);
    this.lastResponse.set(null);
    this.aiDebugFocus.set('');
    this.launchedDebugJob.set(null);
  }

  private resetAuthState(): void {
    this.authType.set('none');
    this.authToken.set('');
    this.authUsername.set('');
    this.authPassword.set('');
    this.authHeaderName.set('X-API-Key');
    this.authApiKeyValue.set('');
  }

  async loadStudioState(silent = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const epoch = this.workspaceEpoch;
    if (!silent) {
      this.loadingState.set(true);
    }
    this.stateError.set('');

    try {
      const data = await this.deepApi.getAPIStudioState(ws.id);
      if (epoch !== this.workspaceEpoch) return;
      this.studioState.set(data);

      let envs = data.environments;
      if (!Array.isArray(envs)) {
        try {
          const envRes = await this.deepApi.listEnvironments(ws.id);
          if (epoch !== this.workspaceEpoch) return;
          envs = envRes.environments ?? [];
        } catch {
          envs = [];
        }
      }
      this.environments.set(envs);
      const currentEnvId = this.activeEnvironmentId();
      if (currentEnvId && !envs.some((e) => e.id === currentEnvId)) {
        this.activeEnvironmentId.set('');
      }

      const hint = (data.baseUrlHint ?? '').trim();
      if (!this.baseUrl().trim() && hint) {
        this.baseUrl.set(hint);
      }
      if (!this.requestUrl().trim() && hint) {
        const firstRoute = (data.routes ?? [])[0];
        if (firstRoute) {
          this.requestUrl.set(this.joinBaseAndPath(hint, firstRoute.path));
        } else {
          this.requestUrl.set(hint);
        }
      }
    } catch (err: unknown) {
      if (epoch !== this.workspaceEpoch) return;
      const msg = extractError(err, 'API-Studio-Status konnte nicht geladen werden.');
      this.stateError.set(msg);
      if (!silent) {
        this.toast.error(msg);
      }
    } finally {
      if (!silent && epoch === this.workspaceEpoch) {
        this.loadingState.set(false);
      }
    }
  }

  // --- Environments ({{var}}) Management ---

  onActiveEnvironmentChange(envId: string): void {
    this.activeEnvironmentId.set((envId ?? '').trim());
  }

  openNewEnvEditor(): void {
    this.envEditorId.set('');
    this.envEditorName.set('');
    this.envEditorRows.set([
      { id: this.nextEnvVarId++, key: 'baseUrl', value: this.baseUrl().trim() || '', isSecret: false },
      { id: this.nextEnvVarId++, key: 'token', value: '', isSecret: true },
    ]);
    this.envEditorOpen.set(true);
  }

  openEditEnvEditor(env: APIEnvironment): void {
    this.envEditorId.set(env.id);
    this.envEditorName.set(env.name);
    const entries = Object.entries(env.variables ?? {}).sort(([a], [b]) => a.localeCompare(b));
    if (entries.length > 0) {
      this.envEditorRows.set(
        entries.map(([key, value]) => ({
          id: this.nextEnvVarId++,
          key,
          value,
          isSecret: this.isSecretEnvEntry(env.id, key, value),
        })),
      );
    } else {
      this.envEditorRows.set([{ id: this.nextEnvVarId++, key: '', value: '', isSecret: false }]);
    }
    this.envEditorOpen.set(true);
  }

  closeEnvEditor(): void {
    this.envEditorOpen.set(false);
    this.envEditorId.set('');
    this.envEditorName.set('');
    this.envEditorRows.set([]);
  }

  addEnvVarRow(): void {
    this.envEditorRows.update((rows) => [
      ...rows,
      { id: this.nextEnvVarId++, key: '', value: '', isSecret: false },
    ]);
  }

  updateEnvVarRow(id: number, field: 'key' | 'value', val: string): void {
    this.envEditorRows.update((rows) =>
      rows.map((r) => {
        if (r.id !== id) return r;
        if (field === 'key') {
          const autoSecret = !r.isSecret && ENV_SECRET_KEY_RE.test(val.trim());
          return { ...r, key: val, isSecret: r.isSecret || autoSecret };
        }
        return { ...r, value: val };
      }),
    );
  }

  updateEnvVarSecret(id: number, checked: boolean): void {
    this.envEditorRows.update((rows) =>
      rows.map((r) => (r.id === id ? { ...r, isSecret: Boolean(checked) } : r)),
    );
  }

  removeEnvVarRow(id: number): void {
    this.envEditorRows.update((rows) => rows.filter((r) => r.id !== id));
  }

  async saveEnvEditor(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const name = this.envEditorName().trim();
    if (!ws || !name || this.savingEnv()) return;

    const variables: Record<string, string> = {};
    const secretKeys = new Set<string>();
    for (const row of this.envEditorRows()) {
      const k = row.key.trim();
      if (!k) continue;
      variables[k] = row.value;
      if (row.isSecret) {
        secretKeys.add(k);
      }
    }

    const epoch = this.workspaceEpoch;
    this.savingEnv.set(true);
    try {
      const res = await this.deepApi.saveEnvironment(ws.id, {
        id: this.envEditorId() || undefined,
        name,
        variables,
      });
      if (epoch !== this.workspaceEpoch) return;

      const saved = res.environment;
      this.secretKeysByEnv.set(saved.id, secretKeys);

      const listRes = await this.deepApi.listEnvironments(ws.id);
      if (epoch !== this.workspaceEpoch) return;
      this.environments.set(listRes.environments ?? []);
      this.activeEnvironmentId.set(saved.id);
      this.closeEnvEditor();
      this.toast.success(`Umgebung „${saved.name}“ gespeichert.`);
    } catch (err: unknown) {
      if (epoch !== this.workspaceEpoch) return;
      this.toast.error(extractError(err, 'Umgebung konnte nicht gespeichert werden.'));
    } finally {
      if (epoch === this.workspaceEpoch) {
        this.savingEnv.set(false);
      }
    }
  }

  async deleteActiveEnvironment(env: APIEnvironment): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.deletingEnvId()) return;

    const epoch = this.workspaceEpoch;
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Umgebung „${env.name}“ löschen?`,
        body: `Die Umgebung mit ${this.objectKeysCount(env.variables)} Variablen (inkl. gespeicherter Secrets) wird dauerhaft entfernt.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed || epoch !== this.workspaceEpoch || this.deletingEnvId()) return;

    this.deletingEnvId.set(env.id);
    try {
      await this.deepApi.deleteEnvironment(ws.id, env.id);
      if (epoch !== this.workspaceEpoch) return;
      this.secretKeysByEnv.delete(env.id);
      if (this.activeEnvironmentId() === env.id) {
        this.activeEnvironmentId.set('');
      }
      if (this.envEditorId() === env.id) {
        this.closeEnvEditor();
      }
      const listRes = await this.deepApi.listEnvironments(ws.id);
      if (epoch !== this.workspaceEpoch) return;
      this.environments.set(listRes.environments ?? []);
      this.toast.success(`Umgebung „${env.name}“ entfernt.`);
    } catch (err: unknown) {
      if (epoch !== this.workspaceEpoch) return;
      this.toast.error(extractError(err, `Umgebung „${env.name}“ konnte nicht gelöscht werden.`));
    } finally {
      if (epoch === this.workspaceEpoch) {
        this.deletingEnvId.set('');
      }
    }
  }

  private looksMasked(value: string): boolean {
    const v = (value ?? '').trim();
    return v === '[REDACTED]' || v.includes('••••') || v.includes('***');
  }

  private isSecretEnvEntry(envId: string, key: string, value: string): boolean {
    if (this.secretKeysByEnv.get(envId)?.has(key)) return true;
    if (this.looksMasked(value)) return true;
    return ENV_SECRET_KEY_RE.test(key);
  }

  formatVarPlaceholder(key: string): string {
    return '{{' + key + '}}';
  }

  objectKeysCount(obj?: Record<string, string>): number {
    return obj ? Object.keys(obj).length : 0;
  }

  environmentNameById(envId?: string): string {
    if (!envId) return '';
    return this.environments().find((e) => e.id === envId)?.name ?? '';
  }

  // --- Auth-Helper ---

  onAuthTypeChange(raw: string): void {
    const normalized = this.toValidAuthType(raw);
    this.authType.set(normalized);
    if (normalized === 'api_key' && !this.authHeaderName().trim()) {
      this.authHeaderName.set('X-API-Key');
    }
  }

  private toValidAuthType(raw?: string): APIAuthType {
    switch ((raw ?? '').trim().toLowerCase()) {
      case 'bearer':
        return 'bearer';
      case 'basic':
        return 'basic';
      case 'api_key':
        return 'api_key';
      default:
        return 'none';
    }
  }

  authLabel(raw?: string): string {
    const found = AUTH_TYPE_OPTIONS.find((o) => o.value === this.toValidAuthType(raw));
    return found ? found.label : 'Kein Auth';
  }

  isTemplateRef(value: string): boolean {
    return /\{\{\s*[A-Za-z_][A-Za-z0-9_.-]*\s*\}\}/.test(value ?? '');
  }

  private collectAuthConfig(): APIAuthConfig | undefined {
    const type = this.authType();
    if (type === 'none') return undefined;
    if (type === 'bearer') {
      return { type: 'bearer', token: this.authToken() };
    }
    if (type === 'basic') {
      return {
        type: 'basic',
        username: this.authUsername(),
        password: this.authPassword(),
      };
    }
    return {
      type: 'api_key',
      headerName: this.authHeaderName().trim() || 'X-API-Key',
      value: this.authApiKeyValue(),
    };
  }

  private applyAuthConfig(auth?: APIAuthConfig): void {
    const type = this.toValidAuthType(auth?.type);
    this.authType.set(type);
    this.authToken.set(type === 'bearer' ? (auth?.token ?? '') : '');
    this.authUsername.set(type === 'basic' ? (auth?.username ?? '') : '');
    this.authPassword.set(type === 'basic' ? (auth?.password ?? '') : '');
    this.authHeaderName.set(
      type === 'api_key' ? (auth?.headerName?.trim() || 'X-API-Key') : 'X-API-Key',
    );
    this.authApiKeyValue.set(type === 'api_key' ? (auth?.value ?? '') : '');
  }

  resetBaseUrlToHint(): void {
    const hint = this.studioState()?.baseUrlHint?.trim();
    if (!hint) return;
    this.baseUrl.set(hint);
    const src = this.activeRouteSource();
    if (src) {
      this.requestUrl.set(this.joinBaseAndPath(hint, src.path));
    }
  }

  onExplorerTabChange(value: string): void {
    if (value === 'routes' || value === 'saved' || value === 'history') {
      this.explorerTab.set(value);
    }
  }

  onRequestTabChange(value: string): void {
    if (value === 'headers' || value === 'body' || value === 'assertions') {
      this.requestTab.set(value);
    }
  }

  onMethodChange(value: string): void {
    const normalized = this.toValidHttpMethod(value);
    this.method.set(normalized);
  }

  onTimeoutChange(value: unknown): void {
    const parsed = Number(value);
    if (Number.isFinite(parsed) && parsed > 0) {
      this.timeoutMs.set(Math.min(120000, Math.max(500, Math.round(parsed))));
    }
  }

  selectDiscoveredRoute(route: DiscoveredRoute): void {
    const resolvedMethod = this.toValidHttpMethod(route.method);
    const effectiveBase = this.baseUrl().trim() || this.studioState()?.baseUrlHint?.trim() || '';
    const fullUrl = this.joinBaseAndPath(effectiveBase, route.path);

    this.activeSavedId.set('');
    this.activeRouteSource.set({
      id: route.id,
      file: route.file,
      line: route.line,
      framework: route.framework,
      handler: route.handler,
      path: route.path,
    });
    this.method.set(resolvedMethod);
    this.requestUrl.set(fullUrl);
    this.requestName.set(`${resolvedMethod} ${route.path}`);

    if (resolvedMethod === 'POST' || resolvedMethod === 'PUT' || resolvedMethod === 'PATCH') {
      this.ensureHeader('Content-Type', 'application/json');
      if (!this.requestBody().trim()) {
        this.requestBody.set('{\n  \n}');
      }
      this.requestTab.set('body');
    }
  }

  loadSavedRequest(req: DeepSavedAPIRequest): void {
    this.activeSavedId.set(req.id);
    this.activeRouteSource.set(null);
    this.method.set(this.toValidHttpMethod(req.method));
    this.requestUrl.set(req.url ?? '');
    this.requestName.set(req.name ?? '');
    this.requestGroup.set(req.group ?? '');
    this.requestBody.set(req.body ?? '');
    this.activeEnvironmentId.set(req.environmentId ?? '');
    this.applyAuthConfig(req.auth);
    this.followRedirects.set(req.followRedirects !== false);

    const hdrEntries = Object.entries(req.headers ?? {});
    if (hdrEntries.length > 0) {
      this.headerRows.set(
        hdrEntries.map(([key, value]) => ({
          id: this.nextHeaderId++,
          key,
          value,
        })),
      );
    } else {
      this.headerRows.set([]);
    }

    const savedAssertions = req.assertions ?? [];
    this.assertionRows.set(
      savedAssertions.map((a) => ({
        id: this.nextAssertionId++,
        type: a.type || 'status_2xx',
        target: a.target ?? '',
        expected: a.expected ?? '',
      })),
    );

    this.toast.success(`Request „${req.name}“ in den Builder geladen.`);
  }

  hasHistorySnapshot(entryId: string): boolean {
    this.historySnapshotVersion();
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || !entryId) return false;
    return this.historySnapshots.get(wsId)?.has(entryId) ?? false;
  }

  loadHistoryEntry(entry: APIHistoryEntry): void {
    this.activeSavedId.set('');
    this.activeRouteSource.set(null);

    const wsId = this.state.selectedWorkspaceIdResolved();
    const snapshot = wsId ? this.historySnapshots.get(wsId)?.get(entry.id) : undefined;
    const extendedEntry = entry as APIHistoryEntry & {
      headers?: Record<string, string>;
      body?: string;
      assertions?: APIAssertionSpec[];
      auth?: APIAuthConfig;
      environmentId?: string;
      followRedirects?: boolean;
    };

    if (snapshot) {
      this.method.set(snapshot.method);
      this.requestUrl.set(snapshot.url);
      this.requestName.set(snapshot.name);
      this.requestGroup.set(snapshot.group);
      this.requestBody.set(snapshot.body);
      this.timeoutMs.set(snapshot.timeoutMs);
      this.activeEnvironmentId.set(snapshot.environmentId);
      this.applyAuthConfig(snapshot.auth);
      this.followRedirects.set(snapshot.followRedirects);

      const hdrEntries = Object.entries(snapshot.headers ?? {});
      this.headerRows.set(
        hdrEntries.map(([key, value]) => ({
          id: this.nextHeaderId++,
          key,
          value,
        })),
      );

      this.assertionRows.set(
        (snapshot.assertions ?? []).map((a) => ({
          id: this.nextAssertionId++,
          type: a.type || 'status_2xx',
          target: a.target ?? '',
          expected: a.expected ?? '',
        })),
      );

      this.toast.success(
        `Verlaufseintrag (${this.normalizeMethod(entry.method)}) inkl. Headern, Body, Auth & Assertions wiederhergestellt.`,
      );
      return;
    }

    // Fallback for history entries from prior sessions: restore any available fields without wiping current builder config.
    this.method.set(this.toValidHttpMethod(entry.method));
    this.requestUrl.set(entry.url ?? '');
    if (extendedEntry.headers) {
      this.headerRows.set(
        Object.entries(extendedEntry.headers).map(([key, value]) => ({
          id: this.nextHeaderId++,
          key,
          value,
        })),
      );
    }
    if (extendedEntry.body !== undefined) {
      this.requestBody.set(extendedEntry.body);
    }
    if (extendedEntry.assertions) {
      this.assertionRows.set(
        extendedEntry.assertions.map((a) => ({
          id: this.nextAssertionId++,
          type: a.type || 'status_2xx',
          target: a.target ?? '',
          expected: a.expected ?? '',
        })),
      );
    }
    if (extendedEntry.auth) {
      this.applyAuthConfig(extendedEntry.auth);
    }
    if (extendedEntry.environmentId !== undefined) {
      this.activeEnvironmentId.set(extendedEntry.environmentId);
    }
    if (extendedEntry.followRedirects !== undefined) {
      this.followRedirects.set(extendedEntry.followRedirects);
    }

    this.toast.success(
      `Verlaufseintrag (${this.normalizeMethod(entry.method)}) geladen (aktuelle Header/Auth/Assertions beibehalten).`,
    );
  }

  resetBuilder(): void {
    this.activeSavedId.set('');
    this.activeRouteSource.set(null);
    this.method.set('GET');
    this.requestUrl.set(this.baseUrl().trim() || this.studioState()?.baseUrlHint?.trim() || '');
    this.requestName.set('');
    this.requestGroup.set('');
    this.resetAuthState();
    this.followRedirects.set(true);
    this.requestBody.set('');
    this.headerRows.set([{ id: this.nextHeaderId++, key: 'Accept', value: 'application/json' }]);
    this.assertionRows.set([{ id: this.nextAssertionId++, type: 'status_2xx', target: '', expected: '' }]);
    this.lastResponse.set(null);
    this.aiDebugFocus.set('');
  }

  // --- Headers Editor ---

  addHeaderRow(): void {
    this.headerRows.update((rows) => [...rows, { id: this.nextHeaderId++, key: '', value: '' }]);
  }

  updateHeaderRow(id: number, field: 'key' | 'value', val: string): void {
    this.headerRows.update((rows) =>
      rows.map((r) => (r.id === id ? { ...r, [field]: val } : r)),
    );
  }

  removeHeaderRow(id: number): void {
    this.headerRows.update((rows) => rows.filter((r) => r.id !== id));
  }

  applyHeaderPreset(key: string, value: string): void {
    this.ensureHeader(key, value);
    this.requestTab.set('headers');
  }

  private ensureHeader(key: string, value: string): void {
    const lower = key.toLowerCase();
    const existing = this.headerRows().find((r) => r.key.trim().toLowerCase() === lower);
    if (existing) {
      if (!existing.value.trim()) {
        this.updateHeaderRow(existing.id, 'value', value);
      }
      return;
    }
    this.headerRows.update((rows) => [...rows, { id: this.nextHeaderId++, key, value }]);
  }

  // --- JSON Body Helpers ---

  formatJsonBody(): void {
    const raw = this.requestBody().trim();
    if (!raw) return;
    try {
      const parsed = JSON.parse(raw);
      this.requestBody.set(JSON.stringify(parsed, null, 2));
      this.ensureHeader('Content-Type', 'application/json');
      this.toast.success('JSON erfolgreich formatiert.');
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : 'Ungültiges JSON-Format.';
      this.toast.error(`JSON konnte nicht formatiert werden: ${msg}`);
    }
  }

  minifyJsonBody(): void {
    const raw = this.requestBody().trim();
    if (!raw) return;
    try {
      const parsed = JSON.parse(raw);
      this.requestBody.set(JSON.stringify(parsed));
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : 'Ungültiges JSON-Format.';
      this.toast.error(`JSON ungültig: ${msg}`);
    }
  }

  // --- Assertions Editor ---

  addAssertionRow(): void {
    this.assertionRows.update((rows) => [
      ...rows,
      { id: this.nextAssertionId++, type: 'status_eq', target: '', expected: '200' },
    ]);
  }

  addAssertionPreset(
    type: APIAssertionSpec['type'],
    target = '',
    expected = '',
  ): void {
    this.assertionRows.update((rows) => [
      ...rows,
      { id: this.nextAssertionId++, type, target, expected },
    ]);
  }

  updateAssertionRow(
    id: number,
    field: 'type' | 'target' | 'expected',
    value: string,
  ): void {
    this.assertionRows.update((rows) =>
      rows.map((r) => (r.id === id ? { ...r, [field]: value } : r)),
    );
  }

  removeAssertionRow(id: number): void {
    this.assertionRows.update((rows) => rows.filter((r) => r.id !== id));
  }

  getAssertionMeta(type: string): AssertionTypeMeta {
    return (
      ASSERTION_TYPES.find((a) => a.value === type) ?? ASSERTION_TYPES[0]
    );
  }

  // --- Execute / Export cURL / Save / Delete / AI Debug ---

  private collectHeaders(): Record<string, string> {
    const result: Record<string, string> = {};
    for (const row of this.headerRows()) {
      const key = row.key.trim();
      if (key) {
        result[key] = row.value;
      }
    }
    return result;
  }

  private collectAssertions(): APIAssertionSpec[] {
    return this.assertionRows().map((row) => {
      const meta = this.getAssertionMeta(row.type);
      const spec: APIAssertionSpec = { type: row.type };
      if (meta.needsTarget && row.target.trim()) {
        spec.target = row.target.trim();
      }
      if (meta.needsExpected && row.expected.trim()) {
        spec.expected = row.expected.trim();
      }
      return spec;
    });
  }

  private buildExecutePayload(saveToHistory: boolean): DeepAPIExecuteRequest {
    const url = this.requestUrl().trim();
    return {
      name: this.requestName().trim() || undefined,
      method: this.method(),
      url,
      headers: this.collectHeaders(),
      body: this.methodSupportsBody() ? this.requestBody() : undefined,
      timeoutMs: this.timeoutMs(),
      assertions: this.collectAssertions(),
      saveToHistory,
      environmentId: this.activeEnvironmentId() || undefined,
      auth: this.collectAuthConfig(),
      followRedirects: this.followRedirects(),
    };
  }

  private captureCurrentSnapshot(): HistoryRequestSnapshot {
    const auth = this.collectAuthConfig();
    return {
      method: this.method(),
      url: this.requestUrl().trim(),
      name: this.requestName(),
      group: this.requestGroup(),
      headers: { ...this.collectHeaders() },
      body: this.requestBody(),
      assertions: this.collectAssertions().map((a) => ({ ...a })),
      auth: auth ? { ...auth } : { type: 'none' },
      environmentId: this.activeEnvironmentId(),
      followRedirects: this.followRedirects(),
      timeoutMs: this.timeoutMs(),
    };
  }

  private storeHistorySnapshot(wsId: string, entryId: string, snapshot: HistoryRequestSnapshot): void {
    if (!wsId || !entryId) return;
    let wsMap = this.historySnapshots.get(wsId);
    if (!wsMap) {
      wsMap = new Map<string, HistoryRequestSnapshot>();
      this.historySnapshots.set(wsId, wsMap);
    }
    wsMap.set(entryId, snapshot);
    // Bound snapshot cache per workspace to recent 100 entries.
    if (wsMap.size > 100) {
      const oldestKey = wsMap.keys().next().value;
      if (oldestKey) wsMap.delete(oldestKey);
    }
    this.historySnapshotVersion.update((v) => v + 1);
  }

  async sendRequest(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const url = this.requestUrl().trim();
    if (!ws || !url || this.sending()) return;

    const payload = this.buildExecutePayload(true);
    const snapshot = this.captureCurrentSnapshot();

    const epoch = this.workspaceEpoch;
    this.sending.set(true);
    try {
      const res = await this.deepApi.executeAPIRequest(ws.id, payload);
      if (epoch !== this.workspaceEpoch) return;
      if (res.id) {
        this.storeHistorySnapshot(ws.id, res.id, snapshot);
      }
      this.lastResponse.set(res);
      this.prettyPrintResponse.set(res.isJson);

      if (res.error) {
        this.toast.warning(`Request fehlgeschlagen: ${res.error}`);
      } else if ((res.assertions ?? []).length > 0 && !res.allPassed) {
        this.toast.warning(
          `HTTP ${res.statusCode} (${res.latencyMs} ms) — nicht alle Assertions bestanden.`,
        );
      } else {
        this.toast.success(`HTTP ${res.statusCode} in ${res.latencyMs} ms empfangen.`);
      }

      void this.loadStudioState(true);
    } catch (err: unknown) {
      if (epoch !== this.workspaceEpoch) return;
      this.toast.error(extractError(err, 'HTTP-Request konnte nicht ausgeführt werden.'));
    } finally {
      if (epoch === this.workspaceEpoch) {
        this.sending.set(false);
      }
    }
  }

  async copyAsCurl(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const url = this.requestUrl().trim();
    if (!ws || !url || this.exportingCurl()) return;

    this.exportingCurl.set(true);
    try {
      const res = await this.deepApi.exportCurl(ws.id, this.buildExecutePayload(false));
      if (!res.curl) {
        this.toast.warning('Kein cURL-Befehl erzeugt.');
        return;
      }
      await this.copyText(res.curl, 'cURL-Befehl');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'cURL-Export fehlgeschlagen.'));
    } finally {
      this.exportingCurl.set(false);
    }
  }

  async saveCurrentRequest(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const url = this.requestUrl().trim();
    if (!ws || !url || this.savingRequest()) return;

    const computedName = this.requestName().trim() || this.deriveDefaultRequestName(this.method(), url);
    const payload: Partial<DeepSavedAPIRequest> = {
      id: this.activeSavedId() || undefined,
      name: computedName,
      group: this.requestGroup().trim() || undefined,
      method: this.method(),
      url,
      headers: this.collectHeaders(),
      body: this.requestBody() || undefined,
      assertions: this.collectAssertions(),
      environmentId: this.activeEnvironmentId() || undefined,
      auth: this.collectAuthConfig(),
      followRedirects: this.followRedirects(),
    };

    const epoch = this.workspaceEpoch;
    this.savingRequest.set(true);
    try {
      const res = await this.deepApi.saveAPIRequest(ws.id, payload);
      if (epoch !== this.workspaceEpoch) return;
      this.activeSavedId.set(res.request.id);
      this.requestName.set(res.request.name);
      this.toast.success(`Request „${res.request.name}“ gespeichert.`);
      await this.loadStudioState(true);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Request konnte nicht gespeichert werden.'));
    } finally {
      this.savingRequest.set(false);
    }
  }

  async deleteSavedRequest(req: DeepSavedAPIRequest): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.deletingSavedId()) return;

    const epoch = this.workspaceEpoch;
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Request „${req.name}“ löschen?`,
        body: `Der gespeicherte Request (${this.normalizeMethod(req.method)} ${req.url}) wird dauerhaft entfernt.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed || epoch !== this.workspaceEpoch || this.deletingSavedId()) return;

    this.deletingSavedId.set(req.id);
    try {
      await this.api.deleteSavedAPIRequest(ws.id, req.id);
      if (epoch !== this.workspaceEpoch) return;
      if (this.activeSavedId() === req.id) {
        this.activeSavedId.set('');
      }
      this.toast.success(`Gespeicherter Request „${req.name}“ entfernt.`);
      await this.loadStudioState(true);
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Request „${req.name}“ konnte nicht gelöscht werden.`));
    } finally {
      this.deletingSavedId.set('');
    }
  }

  async debugResponseWithAI(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const res = this.lastResponse();
    if (!ws || !res || this.debuggingWithAI()) return;

    const src = this.activeRouteSource();
    const focusParts: string[] = [];
    const manualFocus = this.aiDebugFocus().trim();
    if (manualFocus) {
      focusParts.push(manualFocus);
    }

    const failedAssertions = (res.assertions ?? []).filter((a) => !a.passed);
    if (failedAssertions.length > 0) {
      const summary = failedAssertions
        .map((a) => `- ${this.formatAssertionSpecLabel(a.spec)}: ${a.message || a.actual}`)
        .join('\n');
      focusParts.push(`Fehlgeschlagene Assertions:\n${summary}`);
    }
    if (res.error) {
      focusParts.push(`Netzwerk-/Laufzeitfehler: ${res.error}`);
    }

    const epoch = this.workspaceEpoch;
    this.debuggingWithAI.set(true);
    try {
      const result = await this.api.debugAPIResponseWithAI(ws.id, {
        method: res.method || this.method(),
        url: res.url || this.requestUrl().trim(),
        statusCode: res.statusCode,
        responseBody: res.body || res.error || '',
        routeFile: src?.file || undefined,
        routeLine: src?.line || undefined,
        focus: focusParts.length > 0 ? focusParts.join('\n\n') : undefined,
      });
      if (epoch !== this.workspaceEpoch) return;

      this.launchedDebugJob.set({
        job: result.job,
        method: res.method || this.method(),
        url: res.url || this.requestUrl().trim(),
        statusCode: res.statusCode,
      });

      this.toast.success(
        `KI-Debugger für ${res.method || this.method()} gestartet (${result.job.provider}${result.job.model ? ' · ' + result.job.model : ''}).`,
      );
      void this.state.refreshWorkspaces();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'KI-Debugger konnte nicht gestartet werden.'));
    } finally {
      this.debuggingWithAI.set(false);
    }
  }

  // --- Display & Formatting Helpers ---

  normalizeMethod(method: string): string {
    return (method || 'GET').trim().toUpperCase();
  }

  private toValidHttpMethod(raw: string): HttpMethod {
    const upper = this.normalizeMethod(raw);
    if ((HTTP_METHODS as readonly string[]).includes(upper)) {
      return upper as HttpMethod;
    }
    return 'GET';
  }

  methodBadgeStatus(method: string): ZBadgeStatus {
    switch (this.normalizeMethod(method)) {
      case 'GET':
      case 'HEAD':
      case 'OPTIONS':
        return 'info';
      case 'POST':
        return 'success';
      case 'PUT':
      case 'PATCH':
        return 'warning';
      case 'DELETE':
        return 'danger';
      default:
        return 'neutral';
    }
  }

  httpStatusBadge(statusCode: number, error?: string): ZBadgeStatus {
    if (error || statusCode <= 0 || statusCode >= 500) return 'danger';
    if (statusCode >= 400) return 'warning';
    if (statusCode >= 300) return 'info';
    if (statusCode >= 200) return 'success';
    return 'neutral';
  }

  responseStatusLabel(res: APIExecuteResponse): string {
    if (res.error && res.statusCode <= 0) {
      return 'Fehler';
    }
    return res.statusText ? `${res.statusCode} ${res.statusText}` : `HTTP ${res.statusCode}`;
  }

  formatAssertionSpecLabel(spec: APIAssertionSpec): string {
    const meta = this.getAssertionMeta(spec.type);
    if (spec.target && spec.expected) {
      return `${meta.label}: ${spec.target} = ${spec.expected}`;
    }
    if (spec.target) {
      return `${meta.label}: ${spec.target}`;
    }
    if (spec.expected) {
      return `${meta.label}: ${spec.expected}`;
    }
    return meta.label;
  }

  formatNum(value: number): string {
    return this.numberFmt.format(Number.isFinite(value) ? value : 0);
  }

  formatBytes(bytes: number): string {
    if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1).replace('.', ',')} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(2).replace('.', ',')} MB`;
  }

  formatTime(iso?: string): string {
    if (!iso) return '—';
    const dt = new Date(iso);
    if (Number.isNaN(dt.getTime())) return iso;
    return dt.toLocaleTimeString('de-DE', {
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    });
  }

  private joinBaseAndPath(base: string, path: string): string {
    const trimmedPath = (path ?? '').trim();
    if (/^https?:\/\//i.test(trimmedPath)) {
      return trimmedPath;
    }
    const trimmedBase = (base ?? '').trim().replace(/\/+$/, '');
    if (!trimmedBase) {
      return trimmedPath;
    }
    if (!trimmedPath) {
      return trimmedBase;
    }
    return trimmedPath.startsWith('/')
      ? `${trimmedBase}${trimmedPath}`
      : `${trimmedBase}/${trimmedPath}`;
  }

  private deriveDefaultRequestName(method: string, url: string): string {
    try {
      const parsed = new URL(url);
      return `${method} ${parsed.pathname || '/'}`;
    } catch {
      return `${method} ${url.slice(0, 48)}`;
    }
  }

  async copyText(text: string, label: string): Promise<void> {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      this.toast.success(`${label} in die Zwischenablage kopiert.`);
    } catch {
      this.toast.error('Konnte nicht in die Zwischenablage kopieren.');
    }
  }

}
