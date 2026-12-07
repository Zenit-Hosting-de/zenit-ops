import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  OnDestroy,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZAlertAction,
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
  ZMetric,
  ZMetrics,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSegmentOption,
  ZSelect,
  ZSkeleton,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import {
  DeepCreateServiceRequest,
  DeepServiceRuntime,
  DevOpsDeepApiService,
  DockerComposeAction,
  DockerContainerInspect,
  DockerContainerStats,
  ServiceRestartPolicy,
} from '../../core/devops-deep-api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import {
  ComposeStackInfo,
  DockerActionResult,
  DockerContainerInfo,
  DockerOverview,
  EnvVaultReport,
  EnvVaultSyncResult,
  EnvVarEntry,
  PortInfo,
  ServiceLogLine,
  ServiceRuntime,
  WorkspaceServicesSnapshot,
} from '../../core/models';

type ServicesHubTab = 'services' | 'docker' | 'env';
type EnvStatusFilter = 'all' | 'present' | 'missing' | 'empty' | 'process_only' | 'extra';
type DockerDetailTab = 'logs' | 'inspect' | 'stats' | 'exec';

const SERVICE_CATEGORIES: readonly { value: string; label: string }[] = [
  { value: 'frontend', label: 'Frontend' },
  { value: 'backend', label: 'Backend' },
  { value: 'database', label: 'Datenbank' },
  { value: 'worker', label: 'Worker' },
  { value: 'custom', label: 'Benutzerdefiniert' },
];

const RESTART_POLICY_OPTIONS: readonly { value: ServiceRestartPolicy; label: string }[] = [
  { value: 'never', label: 'Nie (never)' },
  { value: 'on-failure', label: 'Bei Fehler (on-failure)' },
  { value: 'always', label: 'Immer (always)' },
];

const ENV_STATUS_OPTIONS: readonly { value: EnvStatusFilter; label: string }[] = [
  { value: 'all', label: 'Alle Status' },
  { value: 'missing', label: 'Fehlend' },
  { value: 'empty', label: 'Leer' },
  { value: 'present', label: 'Vorhanden' },
  { value: 'process_only', label: 'Nur Prozess' },
  { value: 'extra', label: 'Extra' },
];

const DOCKER_LOG_TAIL_OPTIONS: readonly number[] = [80, 120, 250, 500];

const DOCKER_EXEC_PRESETS: readonly string[] = ['ls -la', 'env', 'ps aux', 'df -h'];

const SECRET_KEY_PATTERN = /(secret|token|password|passwd|pwd|api[_-]?key|private[_-]?key|auth|dsn|credential|jwt|signing|webhook|cert)/i;

@Component({
  selector: 'app-services',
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
    ZSegment,
    ZAlert,
    ZAlertAction,
    ZEmptyState,
    ZEmptyAction,
    ZField,
    ZInput,
    ZSelect,
    ZCheckbox,
    ZDisclosure,
    ZSkeleton,
    ZTableContainer,
    ZTable,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .svc-context-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .svc-context-group {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      min-width: 0;
    }

    .svc-tab-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .svc-port-strip {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .svc-port-pill {
      display: inline-flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-1) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text);
      min-width: 0;
    }

    .svc-port-pill--active {
      border-color: var(--success);
      background: var(--success-subtle);
    }

    .svc-port-pill--external {
      border-color: var(--warning);
      background: var(--warning-subtle);
    }

    .svc-list {
      display: grid;
      gap: var(--space-3);
    }

    .svc-card {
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

    .svc-card--selected {
      border-color: var(--accent);
      background: var(--accent-subtle);
    }

    .svc-card--healthy {
      border-left-color: var(--success);
    }

    .svc-card--running {
      border-left-color: var(--info);
    }

    .svc-card--crashed {
      border-left-color: var(--danger);
    }

    .svc-card--conflict {
      border-left-color: var(--warning);
    }

    .svc-card-head {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .svc-card-meta {
      display: grid;
      gap: var(--space-2);
      min-width: 0;
      flex: 1 1 300px;
    }

    .svc-card-actions {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .svc-cmd-box {
      margin: 0;
      padding: var(--space-2) var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text);
      overflow-x: auto;
      white-space: pre-wrap;
      word-break: break-all;
    }

    .svc-error-line {
      padding: var(--space-2) var(--space-3);
      background: var(--danger-subtle);
      border: 1px solid var(--border);
      border-left: 3px solid var(--danger);
      border-radius: var(--radius-sm);
      color: var(--text);
      word-break: break-word;
    }

    .svc-log-toolbar {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: center;
    }

    @media (min-width: 860px) {
      .svc-log-toolbar {
        grid-template-columns: minmax(0, 1fr) auto auto auto;
      }
    }

    .svc-log-console {
      display: grid;
      gap: var(--space-1);
      max-height: calc(var(--space-9) * 4.8);
      overflow-y: auto;
      padding: var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .svc-log-row {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-sm);
      min-width: 0;
    }

    .svc-log-row--error {
      border-left-color: var(--danger);
      background: var(--danger-subtle);
    }

    .svc-log-row--warn {
      border-left-color: var(--warning);
      background: var(--warning-subtle);
    }

    .svc-log-row--system {
      border-left-color: var(--info);
      background: var(--info-subtle);
    }

    .svc-log-row__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .svc-log-text {
      margin: 0;
      white-space: pre-wrap;
      word-break: break-word;
      color: var(--text);
    }

    .svc-form-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 760px) {
      .svc-form-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    @media (min-width: 1120px) {
      .svc-form-grid {
        grid-template-columns: repeat(3, minmax(0, 1fr));
      }
    }

    .svc-stack-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 920px) {
      .svc-stack-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .svc-stack-card {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: space-between;
      min-width: 0;
    }

    .svc-row-between {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .svc-env-summary {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .svc-env-files {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-2);
    }

    .svc-env-file-chip {
      display: inline-flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-1) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .svc-env-file-chip--danger {
      border-color: var(--danger);
      background: var(--danger-subtle);
    }

    .svc-leak-panel {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--danger-subtle);
      border: 1px solid var(--danger);
      border-radius: var(--radius-md);
    }

    .svc-leak-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-left: 3px solid var(--danger);
      border-radius: var(--radius-sm);
    }

    .svc-env-editor {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--accent);
      border-radius: var(--radius-md);
    }

    .svc-env-filter-bar {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 760px) {
      .svc-env-filter-bar {
        grid-template-columns: minmax(0, 1.4fr) minmax(180px, 240px) auto;
      }
    }

    .svc-recommendations {
      display: grid;
      gap: var(--space-1);
      margin: 0;
      padding-left: var(--space-4);
      color: var(--text-muted);
    }

    .svc-truncate {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      max-width: 100%;
    }

    .svc-muted-p {
      margin: 0;
      color: var(--text-muted);
    }

    .svc-inspect-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 820px) {
      .svc-inspect-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .svc-inspect-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      align-content: start;
      min-width: 0;
    }

    .svc-kv-list {
      display: grid;
      gap: var(--space-1);
      max-height: calc(var(--space-9) * 3.5);
      overflow-y: auto;
    }

    .svc-kv-item {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(120px, 210px) minmax(0, 1fr);
      padding: var(--space-1) var(--space-2);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      word-break: break-word;
    }

    .svc-exec-bar {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 680px) {
      .svc-exec-bar {
        grid-template-columns: minmax(0, 1fr) auto;
      }
    }

    .svc-layer-bar {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-items: end;
    }

    @media (min-width: 760px) {
      .svc-layer-bar {
        grid-template-columns: minmax(220px, 340px) minmax(0, 1fr);
      }
    }

    .svc-dep-chip {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      padding: 2px var(--space-2);
      border-radius: var(--radius-sm);
      border: 1px solid var(--border);
      background: var(--surface-raised);
      color: var(--text-muted);
      cursor: pointer;
    }

    .svc-dep-chip:hover {
      background: var(--surface-hover);
      color: var(--text);
    }
  `,
  template: `
    <div class="ops-page">
      <z-page-header
        title="Services, Docker &amp; .env Hygiene"
        sub="Lokaler DevStack, Port-Radar, Live-Logs mit KI-Debugger, Docker Compose Quick-Ops &amp; maskierte Secret-Hygiene"
      >
        @if (state.selectedWorkspace()) {
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="refreshingAll()"
            (click)="refreshAll()"
          >
            <z-icon name="refresh" size="sm" />
            Aktualisieren
          </button>
          <button
            zBtn="primary"
            size="sm"
            type="button"
            [disabled]="controllingAll() || serviceList().length === 0"
            [loading]="controllingAllAction() === 'start-all'"
            (click)="controlAll('start-all')"
          >
            <z-icon name="play_arrow" size="sm" />
            Alle starten
          </button>
          <button
            zBtn="danger"
            size="sm"
            type="button"
            [disabled]="controllingAll() || runningServicesCount() === 0"
            [loading]="controllingAllAction() === 'stop-all'"
            (click)="controlAll('stop-all')"
          >
            <z-icon name="stop" size="sm" />
            Alle stoppen
          </button>
        }
      </z-page-header>

      @if (!state.selectedWorkspace()) {
        <z-empty-state title="Kein Projekt ausgewählt">
          Wähle links ein Projekt aus oder richte zuerst einen Workspace ein, um lokale Services, Docker-Stacks und die .env-Hygiene zentral zu steuern.
          <a zBtn="primary" routerLink="/setup" zEmptyAction>Projekt einrichten</a>
        </z-empty-state>
      } @else {
        @let ws = state.selectedWorkspace()!;

        <!-- Workspace Context Bar -->
        <section class="svc-context-bar" aria-label="Workspace-Kontext und Schnellstatus">
          <div class="svc-context-group">
            <z-badge status="info" [dot]="true">Workspace: {{ ws.name }}</z-badge>
            <span class="caption z-mono z-subtle svc-truncate" [title]="ws.path">{{ ws.path }}</span>
          </div>

          <div class="svc-context-group">
            @if (portConflictCount() > 0) {
              <z-badge status="warning" [dot]="true">
                {{ portConflictCount() }} Port-Konflikt{{ portConflictCount() === 1 ? '' : 'e' }}
              </z-badge>
            }
            @if (totalServiceErrors() > 0) {
              <z-badge status="danger" [dot]="true">
                {{ totalServiceErrors() }} Log-Fehler
              </z-badge>
            }
            @if (secretFindingsCount() > 0) {
              <z-badge status="danger" [dot]="true">
                {{ secretFindingsCount() }} Secret-Leak{{ secretFindingsCount() === 1 ? '' : 's' }}
              </z-badge>
            }
            @if (autoRefreshLogs() && selectedServiceId()) {
              <z-badge status="success" [dot]="true">Live-Polling aktiv (2,5&nbsp;s)</z-badge>
            }
          </div>
        </section>

        <!-- KPI Summary Strip -->
        <z-metrics>
          <z-metric
            label="Laufende Services"
            [value]="formatNum(runningServicesCount())"
            [sub]="runningServicesSub()"
          />
          <z-metric
            label="Gesunde Services"
            [value]="formatNum(healthyServicesCount())"
            [percent]="healthyServicesPercent()"
            [sub]="healthyServicesSub()"
          />
          <z-metric
            label="Docker Container"
            [value]="dockerKpiValue()"
            [sub]="dockerKpiSub()"
          />
          <z-metric
            label=".env Hygiene Score"
            [value]="envReport() ? formatNum(envReport()!.healthScore) : '—'"
            [unit]="envReport() ? '/ 100' : ''"
            [percent]="envReport() ? clampPercent(envReport()!.healthScore) : null"
            [sub]="envKpiSub()"
          />
        </z-metrics>

        <!-- 3 Main Tabs -->
        <div class="svc-tab-row">
          <z-segment
            ariaLabel="Services, Docker und .env Bereiche"
            [options]="mainTabOptions()"
            [value]="activeTab()"
            (valueChange)="onTabChange($event)"
          />
          @if (lastUpdatedAt()) {
            <span class="caption z-muted">Stand: {{ formatTime(lastUpdatedAt()) }}</span>
          }
        </div>

        <!-- ================================================================= -->
        <!-- TAB 1: LOKALE SERVICES & DEVSTACK                                 -->
        <!-- ================================================================= -->
        @if (activeTab() === 'services') {
          <div class="z-stack">
            @if (servicesError(); as sErr) {
              <z-alert status="danger" icon="error" title="Services konnten nicht geladen werden">
                {{ sErr }}
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  zAlertAction
                  [loading]="loadingServices()"
                  (click)="loadServices()"
                >
                  Erneut laden
                </button>
              </z-alert>
            }

            <!-- Port-Radar Strip -->
            <z-panel title="Port-Radar" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-badge status="neutral">{{ trackedPorts().length }} Ports überwacht</z-badge>
                @if (portConflictCount() > 0) {
                  <z-badge status="warning" [dot]="true">Konflikt erkannt</z-badge>
                }
              </div>

              @if (trackedPorts().length === 0) {
                <p class="body-sm svc-muted-p">
                  Aktuell sind keine Ports für diesen Workspace hinterlegt. Füge unten einen eigenen Service mit Port hinzu oder starte erkannte DevStack-Services.
                </p>
              } @else {
                <div class="svc-port-strip" role="list" aria-label="Überwachte Ports">
                  @for (p of trackedPorts(); track p.port + '-' + (p.serviceId || '')) {
                    <div
                      class="svc-port-pill"
                      role="listitem"
                      [class.svc-port-pill--active]="p.inUse && p.managed"
                      [class.svc-port-pill--external]="p.inUse && !p.managed"
                    >
                      <span class="mono-sm">:{{ p.port }}</span>
                      @if (p.serviceName) {
                        <span class="caption">{{ p.serviceName }}</span>
                      }
                      <z-badge [status]="portBadgeStatus(p)" [dot]="p.inUse">
                        {{ portStatusLabel(p) }}
                      </z-badge>
                    </div>
                  }
                </div>
              }
            </z-panel>

            <!-- Local Services List -->
            <z-panel title="Lokale Services &amp; DevStack" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-badge status="info" [dot]="runningServicesCount() > 0">
                  {{ runningServicesCount() }} / {{ serviceList().length }} aktiv
                </z-badge>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [loading]="loadingServices()"
                  (click)="loadServices()"
                >
                  <z-icon name="refresh" size="sm" />
                  Neu laden
                </button>
              </div>

              @if (loadingServices() && !servicesSnapshot()) {
                <div class="z-stack" role="status" aria-busy="true" aria-label="Lokale Services werden geladen">
                  <z-skeleton width="45%" />
                  <z-skeleton width="85%" />
                  <z-skeleton width="68%" />
                </div>
              } @else if (serviceList().length === 0) {
                <z-empty-state title="Keine Services erkannt">
                  Für diesen Workspace wurden noch keine Start-Skripte oder Custom-Services gefunden. Lege unten einfach einen eigenen Dev-Service an.
                </z-empty-state>
              } @else {
                <div class="svc-list">
                  @for (svc of serviceList(); track svc.spec.id) {
                    @let isSelected = selectedServiceId() === svc.spec.id;
                    @let isBusy = busyServiceId() === svc.spec.id;
                    @let isRunning = isServiceActive(svc);
                    <article
                      class="svc-card"
                      [class.svc-card--selected]="isSelected"
                      [class.svc-card--healthy]="svc.status === 'healthy' || svc.healthOk"
                      [class.svc-card--running]="svc.status === 'running' || svc.status === 'starting'"
                      [class.svc-card--crashed]="svc.status === 'crashed'"
                      [class.svc-card--conflict]="svc.portConflict"
                    >
                      <div class="svc-card-head">
                        <div class="svc-card-meta">
                          <div class="z-cluster">
                            <span class="title-sm">{{ svc.spec.name }}</span>
                            <z-badge [status]="serviceStatusBadge(svc.status)" [dot]="true">
                              {{ serviceStatusLabel(svc.status) }}
                            </z-badge>
                            <z-badge status="neutral">
                              {{ categoryLabel(svc.spec.category) }}
                            </z-badge>
                            <z-badge [status]="svc.spec.autoDiscovered ? 'info' : 'neutral'">
                              {{ svc.spec.autoDiscovered ? 'Auto-erkannt' : 'Benutzerdefiniert' }}
                            </z-badge>

                            @if (svc.spec.port) {
                              <z-badge [status]="svc.portConflict ? 'warning' : svc.portInUse ? 'success' : 'neutral'">
                                Port :{{ svc.spec.port }}
                              </z-badge>
                            }
                            @if (svc.portConflict) {
                              <z-badge status="warning" [dot]="true">Port-Konflikt</z-badge>
                            }
                            @if (svc.healthOk) {
                              <z-badge status="success" [dot]="true">
                                Gesund{{ svc.healthLatencyMs != null ? ' · ' + svc.healthLatencyMs + '\u00a0ms' : '' }}
                              </z-badge>
                            }
                            @if (svc.pid && isRunning) {
                              <z-badge status="neutral">PID {{ svc.pid }}</z-badge>
                            }
                            @if (serviceRestartCount(svc) > 0) {
                              <z-badge status="warning" [dot]="true">
                                Restarts: {{ serviceRestartCount(svc) }}
                              </z-badge>
                            }
                            @if (serviceRestartPolicy(svc) && serviceRestartPolicy(svc) !== 'never') {
                              <z-badge status="info">
                                Auto-Restart: {{ serviceRestartPolicy(svc) }}{{ serviceMaxRestarts(svc) > 0 ? ' (max ' + serviceMaxRestarts(svc) + ')' : '' }}
                              </z-badge>
                            }
                            @if (svc.errorCount > 0) {
                              <z-badge status="danger">{{ svc.errorCount }} Fehler</z-badge>
                            }
                            @if (svc.warnCount > 0) {
                              <z-badge status="warning">{{ svc.warnCount }} Warnungen</z-badge>
                            }
                          </div>

                          <pre class="svc-cmd-box mono-sm">{{ svc.spec.command }}</pre>

                          <div class="z-cluster">
                            @if (svc.spec.workingDir) {
                              <span class="caption z-mono z-subtle" [title]="svc.spec.workingDir">
                                Verzeichnis: {{ svc.spec.workingDir }}
                              </span>
                            }
                            @if (svc.spec.healthUrl) {
                              <span class="caption z-mono z-muted">
                                Health: {{ svc.spec.healthUrl }}
                              </span>
                            }
                            @if (serviceDependsOn(svc).length > 0) {
                              <span class="caption z-mono z-muted">
                                DependsOn: {{ serviceDependsOn(svc).join(', ') }}
                              </span>
                            }
                            @if (svc.spec.evidence) {
                              <span class="caption z-subtle">Quelle: {{ svc.spec.evidence }}</span>
                            }
                            @if (svc.logCount > 0) {
                              <span class="caption z-muted">{{ svc.logCount }} Log-Zeilen</span>
                            }
                          </div>

                          @if (svc.lastError) {
                            <div class="svc-error-line mono-sm">
                              <strong>Letzter Fehler{{ svc.exitCode != null ? ' (Exit ' + svc.exitCode + ')' : '' }}:</strong>
                              {{ svc.lastError }}
                            </div>
                          }
                        </div>

                        <div class="svc-card-actions">
                          @if (!isRunning) {
                            <button
                              zBtn="primary"
                              size="sm"
                              type="button"
                              [disabled]="isBusy"
                              [loading]="isBusy && busyServiceAction() === 'start'"
                              (click)="controlService(svc, 'start')"
                            >
                              <z-icon name="play_arrow" size="sm" />
                              Start
                            </button>
                          } @else {
                            <button
                              zBtn="danger"
                              size="sm"
                              type="button"
                              [disabled]="isBusy"
                              [loading]="isBusy && busyServiceAction() === 'stop'"
                              (click)="controlService(svc, 'stop')"
                            >
                              <z-icon name="stop" size="sm" />
                              Stop
                            </button>
                          }

                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            [disabled]="isBusy"
                            [loading]="isBusy && busyServiceAction() === 'restart'"
                            (click)="controlService(svc, 'restart')"
                          >
                            <z-icon name="restart_alt" size="sm" />
                            Restart
                          </button>

                          <button
                            [zBtn]="isSelected ? 'primary' : 'secondary'"
                            size="sm"
                            type="button"
                            (click)="selectServiceLogs(svc)"
                          >
                            <z-icon name="terminal" size="sm" />
                            Logs anzeigen
                          </button>

                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            [disabled]="debuggingServiceId() === svc.spec.id"
                            [loading]="debuggingServiceId() === svc.spec.id"
                            (click)="debugWithAI(svc)"
                          >
                            <z-icon name="auto_awesome" size="sm" />
                            Mit KI debuggen
                          </button>

                          @if (!svc.spec.autoDiscovered) {
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              aria-label="Benutzerdefinierten Service löschen"
                              [disabled]="isBusy"
                              [loading]="isBusy && busyServiceAction() === 'delete'"
                              (click)="deleteCustomService(svc)"
                            >
                              <z-icon name="delete" size="sm" />
                              Löschen
                            </button>
                          }
                        </div>
                      </div>
                    </article>
                  }
                </div>
              }
            </z-panel>

            <!-- Live Log Console Panel -->
            <z-panel title="Live-Log-Konsole" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                @if (selectedService(); as sel) {
                  <z-badge status="info">{{ sel.spec.name }}</z-badge>
                  <z-badge [status]="serviceStatusBadge(sel.status)" [dot]="true">
                    {{ serviceStatusLabel(sel.status) }}
                  </z-badge>
                  <z-badge status="neutral">
                    {{ filteredServiceLogs().length }} / {{ visibleServiceLogs().length }} Zeilen
                  </z-badge>
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [disabled]="debuggingServiceId() === sel.spec.id"
                    [loading]="debuggingServiceId() === sel.spec.id"
                    (click)="sendErrorsToAI(sel)"
                  >
                    <z-icon name="bug_report" size="sm" />
                    Fehler an KI senden
                  </button>
                }
              </div>

              @if (!selectedService()) {
                <z-empty-state title="Kein Service für Logs ausgewählt">
                  Klicke oben bei einem Service auf „Logs anzeigen“, um stdout/stderr live zu verfolgen, Fehler zu filtern oder Logs direkt an den KI-Debugger zu übergeben.
                </z-empty-state>
              } @else {
                @let sel = selectedService()!;
                <div class="z-stack">
                  <div class="svc-log-toolbar">
                    <z-field label="Logs durchsuchen">
                      <input
                        zInput
                        type="search"
                        placeholder="Nach Fehlertext, Route oder Stacktrace filtern…"
                        [ngModel]="logSearchQuery()"
                        (ngModelChange)="logSearchQuery.set($event)"
                      />
                    </z-field>

                    <z-checkbox
                      [checked]="logErrorsOnly()"
                      (checkedChange)="logErrorsOnly.set($event)"
                    >
                      Nur Fehler &amp; Warnungen
                    </z-checkbox>

                    <z-checkbox
                      [checked]="autoRefreshLogs()"
                      (checkedChange)="onAutoRefreshToggle($event)"
                    >
                      Auto-Refresh (2,5&nbsp;s)
                    </z-checkbox>

                    <z-checkbox
                      [checked]="logAutoScroll()"
                      (checkedChange)="onLogAutoScrollToggle($event)"
                    >
                      Live folgen
                    </z-checkbox>
                  </div>

                  <div class="svc-row-between">
                    <div class="z-cluster">
                      @if (logAutoScroll()) {
                        <z-badge status="success" [dot]="true">Live folgen aktiv</z-badge>
                      } @else {
                        <z-badge status="warning" [dot]="true">Auto-Scroll pausiert</z-badge>
                      }
                    </div>

                    <div class="z-cluster">
                      <button
                        [zBtn]="!logAtBottom() || !logAutoScroll() ? 'secondary' : 'ghost'"
                        size="sm"
                        type="button"
                        [disabled]="filteredServiceLogs().length === 0"
                        (click)="scrollLogsToBottom(true)"
                      >
                        <z-icon name="vertical_align_bottom" size="sm" />
                        Zum Ende
                      </button>
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        [disabled]="filteredServiceLogs().length === 0"
                        (click)="copyServiceLogs()"
                      >
                        <z-icon name="content_copy" size="sm" />
                        Kopieren
                      </button>
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        [disabled]="visibleServiceLogs().length === 0"
                        (click)="clearServiceLogs()"
                      >
                        <z-icon name="delete_sweep" size="sm" />
                        Leeren
                      </button>
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        [loading]="loadingLogs()"
                        (click)="loadServiceLogs(sel.spec.id, false)"
                      >
                        <z-icon name="refresh" size="sm" />
                        Logs aktualisieren
                      </button>
                    </div>
                  </div>

                  @if (loadingLogs() && visibleServiceLogs().length === 0) {
                    <div
                      class="svc-log-console"
                      role="status"
                      aria-busy="true"
                      aria-label="Service-Logs werden geladen"
                    >
                      <z-skeleton width="70%" />
                      <z-skeleton width="92%" />
                      <z-skeleton width="58%" />
                      <z-skeleton width="84%" />
                    </div>
                  } @else if (filteredServiceLogs().length === 0) {
                    <div class="svc-log-console">
                      <p class="body-sm svc-muted-p">
                        @if (visibleServiceLogs().length === 0) {
                          Noch keine Log-Ausgaben für „{{ sel.spec.name }}“ vorhanden. Starte den Service oder klicke auf „Logs aktualisieren“, um Live-Logs zu sehen.
                        } @else {
                          Keine Log-Zeilen entsprechen dem aktuellen Such- oder Fehler-Filter.
                        }
                      </p>
                    </div>
                  } @else {
                    <div
                      #logConsole
                      class="svc-log-console"
                      role="log"
                      aria-live="polite"
                      aria-label="Service-Log-Ausgabe"
                      (scroll)="onLogConsoleScroll()"
                    >
                      @for (line of filteredServiceLogs(); track $index) {
                        <div
                          class="svc-log-row"
                          [class.svc-log-row--error]="line.level === 'error' || line.stream === 'stderr'"
                          [class.svc-log-row--warn]="line.level === 'warn'"
                          [class.svc-log-row--system]="line.stream === 'system'"
                        >
                          <div class="svc-log-row__head">
                            <div class="z-cluster">
                              <z-badge [status]="logStreamBadge(line.stream)">
                                {{ line.stream || 'stdout' }}
                              </z-badge>
                              <z-badge [status]="logLevelBadge(line.level)">
                                {{ logLevelLabel(line.level) }}
                              </z-badge>
                            </div>
                            <span class="caption z-mono z-muted">{{ formatTime(line.timestamp) }}</span>
                          </div>
                          <p class="svc-log-text mono-sm">{{ line.text }}</p>
                        </div>
                      }
                    </div>
                  }
                </div>
              }
            </z-panel>

            <!-- Collapsible Custom Service Form -->
            <z-panel title="Eigenen Service registrieren" headingLevel="2">
              <z-disclosure
                title="Formular für benutzerdefinierten Service öffnen"
                summary="Command, Port, Health-Check &amp; Restart-Policy"
              >
                <div class="z-stack" style="padding-top: var(--space-3);">
                  <div class="svc-form-grid">
                    <z-field label="Service-Name" for="svc-new-name">
                      <input
                        zInput
                        id="svc-new-name"
                        name="newServiceName"
                        placeholder="z. B. API-Gateway oder Angular Dev"
                        [ngModel]="newSvcName()"
                        (ngModelChange)="newSvcName.set($event)"
                      />
                    </z-field>

                    <z-field label="Kategorie" for="svc-new-category">
                      <z-select>
                        <select
                          id="svc-new-category"
                          name="newServiceCategory"
                          aria-label="Service-Kategorie auswählen"
                          [ngModel]="newSvcCategory()"
                          (ngModelChange)="newSvcCategory.set($event)"
                        >
                          @for (cat of serviceCategories; track cat.value) {
                            <option [value]="cat.value">{{ cat.label }}</option>
                          }
                        </select>
                      </z-select>
                    </z-field>

                    <z-field label="Start-Befehl" for="svc-new-command">
                      <input
                        zInput
                        id="svc-new-command"
                        name="newServiceCommand"
                        placeholder="z. B. npm run dev"
                        [ngModel]="newSvcCommand()"
                        (ngModelChange)="newSvcCommand.set($event)"
                      />
                    </z-field>

                    <z-field label="Port (optional)" for="svc-new-port">
                      <input
                        zInput
                        id="svc-new-port"
                        name="newServicePort"
                        type="number"
                        min="1"
                        max="65535"
                        placeholder="z. B. 4200"
                        [ngModel]="newSvcPort()"
                        (ngModelChange)="newSvcPort.set($event)"
                      />
                    </z-field>

                    <z-field label="Health-URL (optional)" for="svc-new-health">
                      <input
                        zInput
                        id="svc-new-health"
                        name="newServiceHealth"
                        type="url"
                        placeholder="z. B. http://127.0.0.1:4200/health"
                        [ngModel]="newSvcHealthUrl()"
                        (ngModelChange)="newSvcHealthUrl.set($event)"
                      />
                    </z-field>

                    <z-field
                      label="Arbeitsverzeichnis (optional)"
                      for="svc-new-workdir"
                      hint="Leer lassen für Workspace-Root"
                    >
                      <input
                        zInput
                        id="svc-new-workdir"
                        name="newServiceWorkDir"
                        [placeholder]="ws.path"
                        [ngModel]="newSvcWorkingDir()"
                        (ngModelChange)="newSvcWorkingDir.set($event)"
                      />
                    </z-field>

                    <z-field label="Restart-Policy" for="svc-new-restart-policy">
                      <z-select>
                        <select
                          id="svc-new-restart-policy"
                          name="newServiceRestartPolicy"
                          aria-label="Restart-Policy auswählen"
                          [ngModel]="newSvcRestartPolicy()"
                          (ngModelChange)="onRestartPolicyChange($event)"
                        >
                          @for (opt of restartPolicyOptions; track opt.value) {
                            <option [value]="opt.value">{{ opt.label }}</option>
                          }
                        </select>
                      </z-select>
                    </z-field>

                    <z-field
                      label="Max. Neustarts (MaxRestarts)"
                      for="svc-new-max-restarts"
                      hint="0 = Standard/unbegrenzt (bei on-failure / always)"
                    >
                      <input
                        zInput
                        id="svc-new-max-restarts"
                        name="newServiceMaxRestarts"
                        type="number"
                        min="0"
                        max="100"
                        placeholder="z. B. 3"
                        [ngModel]="newSvcMaxRestarts()"
                        (ngModelChange)="newSvcMaxRestarts.set($event)"
                      />
                    </z-field>

                    <z-field
                      label="Abhängigkeiten (DependsOn, CSV)"
                      for="svc-new-depends-on"
                      hint="Service-IDs, die zuerst gestartet werden (kommagetrennt)"
                    >
                      <input
                        zInput
                        mono
                        id="svc-new-depends-on"
                        name="newServiceDependsOn"
                        placeholder="z. B. db, redis"
                        [ngModel]="newSvcDependsOn()"
                        (ngModelChange)="newSvcDependsOn.set($event)"
                      />
                    </z-field>
                  </div>

                  @if (serviceList().length > 0) {
                    <div class="z-cluster">
                      <span class="caption z-muted">Vorhandene Services als Abhängigkeit hinzufügen:</span>
                      @for (existing of serviceList(); track existing.spec.id) {
                        <button
                          type="button"
                          class="svc-dep-chip caption z-mono"
                          (click)="appendDependsOn(existing.spec.id)"
                        >
                          + {{ existing.spec.id }}
                        </button>
                      }
                    </div>
                  }

                  <div class="z-cluster">
                    <button
                      zBtn="primary"
                      size="sm"
                      type="button"
                      [disabled]="creatingService() || !newSvcName().trim() || !newSvcCommand().trim()"
                      [loading]="creatingService()"
                      (click)="submitCustomService()"
                    >
                      <z-icon name="add" size="sm" />
                      Service anlegen
                    </button>
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      [disabled]="creatingService()"
                      (click)="resetCustomServiceForm()"
                    >
                      Zurücksetzen
                    </button>
                  </div>
                </div>
              </z-disclosure>
            </z-panel>
          </div>
        }

        <!-- ================================================================= -->
        <!-- TAB 2: DOCKER & COMPOSE                                           -->
        <!-- ================================================================= -->
        @if (activeTab() === 'docker') {
          <div class="z-stack">
            @if (dockerError(); as dErr) {
              <z-alert status="danger" icon="error" title="Docker-Übersicht konnte nicht geladen werden">
                {{ dErr }}
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  zAlertAction
                  [loading]="loadingDocker()"
                  (click)="loadDocker()"
                >
                  Erneut prüfen
                </button>
              </z-alert>
            }

            @if (dockerOverview(); as dock) {
              <!-- Graceful Unavailable State -->
              @if (!dock.status.available) {
                <z-alert
                  status="info"
                  icon="info"
                  title="Docker ist auf diesem System derzeit nicht verfügbar"
                >
                  {{ dock.status.message || 'Docker Daemon oder Docker CLI wurden nicht gefunden oder sind aktuell nicht gestartet. Starte Docker Desktop bzw. den Docker-Dienst, um Container und Compose-Stacks direkt aus Zenit Ops zu verwalten.' }}
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    zAlertAction
                    [loading]="loadingDocker()"
                    (click)="loadDocker()"
                  >
                    Erneut prüfen
                  </button>
                </z-alert>
              } @else {
                <!-- Docker Runtime Info Bar -->
                <div class="svc-context-bar">
                  <div class="svc-context-group">
                    <z-badge status="success" [dot]="true">Docker bereit</z-badge>
                    <z-badge [status]="dock.status.composeV2 ? 'info' : 'warning'">
                      {{ dock.status.composeV2 ? 'Compose V2 verfügbar' : 'Compose V2 nicht erkannt' }}
                    </z-badge>
                    @if (dock.status.clientVersion) {
                      <z-badge status="neutral">Client {{ dock.status.clientVersion }}</z-badge>
                    }
                    @if (dock.status.serverVersion) {
                      <z-badge status="neutral">Engine {{ dock.status.serverVersion }}</z-badge>
                    }
                  </div>
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="loadingDocker()"
                    (click)="loadDocker()"
                  >
                    <z-icon name="refresh" size="sm" />
                    Docker aktualisieren
                  </button>
                </div>
              }

              <!-- Discovered Docker Compose Stacks -->
              <z-panel title="Erkannte Docker Compose Stacks" headingLevel="2">
                <div class="z-cluster" zPanelActions>
                  <z-badge status="neutral">{{ (dock.stacks ?? []).length }} Stacks</z-badge>
                </div>

                @if ((dock.stacks ?? []).length === 0) {
                  <z-empty-state title="Keine Compose-Dateien im Workspace gefunden">
                    Es wurden keine <code class="mono-sm">docker-compose.yml</code>- oder <code class="mono-sm">compose.yml</code>-Dateien in diesem Workspace entdeckt.
                  </z-empty-state>
                } @else {
                  <div class="svc-stack-grid">
                    @for (stack of dock.stacks ?? []; track stack.id || stack.filePath) {
                      @let stackBusy = busyStackPath() === stack.filePath;
                      <article class="svc-stack-card">
                        <div class="z-stack" style="gap: var(--space-2);">
                          <div class="svc-row-between">
                            <div class="z-cluster">
                              <z-icon name="layers" size="sm" />
                              <span class="title-sm">{{ stack.name }}</span>
                              @if (stack.layerName) {
                                <z-badge status="info">{{ stack.layerName }}</z-badge>
                              }
                            </div>
                            <z-badge [status]="stack.runningHint > 0 ? 'success' : 'neutral'" [dot]="stack.runningHint > 0">
                              {{ stack.runningHint > 0 ? stack.runningHint + ' aktiv' : 'Inaktiv' }}
                            </z-badge>
                          </div>

                          <span class="caption z-mono z-subtle" [title]="stack.filePath">{{ stack.filePath }}</span>

                          @if ((stack.services ?? []).length > 0) {
                            <div class="z-cluster">
                              <span class="caption z-muted">Services:</span>
                              @for (sName of stack.services ?? []; track sName) {
                                <z-badge status="neutral">{{ sName }}</z-badge>
                              }
                            </div>
                          }
                        </div>

                        <div class="z-cluster">
                          <button
                            zBtn="primary"
                            size="sm"
                            type="button"
                            [disabled]="!dock.status.available || stackBusy"
                            [loading]="stackBusy && busyStackAction() === 'up'"
                            (click)="runComposeAction(stack, 'up')"
                          >
                            <z-icon name="play_arrow" size="sm" />
                            Up
                          </button>
                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            [disabled]="!dock.status.available || stackBusy"
                            [loading]="stackBusy && busyStackAction() === 'restart'"
                            (click)="runComposeAction(stack, 'restart')"
                          >
                            <z-icon name="restart_alt" size="sm" />
                            Restart
                          </button>
                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            [disabled]="!dock.status.available || stackBusy"
                            [loading]="stackBusy && busyStackAction() === 'build'"
                            (click)="runComposeAction(stack, 'build')"
                          >
                            <z-icon name="build" size="sm" />
                            Build
                          </button>
                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            [disabled]="!dock.status.available || stackBusy"
                            [loading]="stackBusy && busyStackAction() === 'pull'"
                            (click)="runComposeAction(stack, 'pull')"
                          >
                            <z-icon name="download" size="sm" />
                            Pull
                          </button>
                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            [disabled]="!dock.status.available || stackBusy"
                            [loading]="stackBusy && busyStackAction() === 'logs'"
                            (click)="runComposeAction(stack, 'logs')"
                          >
                            <z-icon name="terminal" size="sm" />
                            Logs
                          </button>
                          <button
                            zBtn="danger"
                            size="sm"
                            type="button"
                            [disabled]="!dock.status.available || stackBusy"
                            [loading]="stackBusy && busyStackAction() === 'down'"
                            (click)="runComposeAction(stack, 'down')"
                          >
                            <z-icon name="stop" size="sm" />
                            Down
                          </button>
                          <button
                            zBtn="danger"
                            size="sm"
                            type="button"
                            title="Stack stoppen und zugehörige Volumes entfernen (docker compose down -v)"
                            [disabled]="!dock.status.available || stackBusy"
                            [loading]="stackBusy && busyStackAction() === 'down_volumes'"
                            (click)="runComposeAction(stack, 'down_volumes')"
                          >
                            <z-icon name="delete_sweep" size="sm" />
                            Down (-v)
                          </button>
                        </div>
                      </article>
                    }
                  </div>
                }
              </z-panel>

              <!-- Compose / Docker Command Output Viewer -->
              @if (lastDockerAction(); as actionRes) {
                <z-panel title="Docker-Befehlsausgabe" headingLevel="2">
                  <div class="z-cluster" zPanelActions>
                    <z-badge [status]="actionRes.ok ? 'success' : 'danger'" [dot]="true">
                      {{ actionRes.ok ? 'Erfolgreich' : 'Fehlgeschlagen' }}
                    </z-badge>
                    <z-badge status="neutral">{{ actionRes.action }} · {{ actionRes.target }}</z-badge>
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="copyText(actionRes.output || actionRes.message || '', 'Docker-Ausgabe')"
                    >
                      <z-icon name="content_copy" size="sm" />
                      Kopieren
                    </button>
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="lastDockerAction.set(null)"
                    >
                      <z-icon name="close" size="sm" />
                      Schließen
                    </button>
                  </div>

                  <div class="z-stack" style="gap: var(--space-2);">
                    @if (actionRes.message) {
                      <p class="body-sm svc-muted-p">{{ actionRes.message }}</p>
                    }
                    <pre class="ops-code-box mono-sm">{{ actionRes.output || '(Keine Konsolenausgabe)' }}</pre>
                  </div>
                </z-panel>
              }

              <!-- Container Table -->
              @if (dock.status.available) {
                <z-panel title="Docker Container" headingLevel="2">
                  <div class="z-cluster" zPanelActions>
                    <z-checkbox
                      [checked]="dockerRemoveForce()"
                      (checkedChange)="dockerRemoveForce.set($event)"
                    >
                      Force (-f) bei Entfernen
                    </z-checkbox>
                    <z-badge status="success" [dot]="dock.status.runningCount > 0">
                      {{ dock.status.runningCount }} laufend
                    </z-badge>
                    <z-badge status="neutral">{{ dock.status.totalCount }} gesamt</z-badge>
                  </div>

                  @if ((dock.containers ?? []).length === 0) {
                    <z-empty-state title="Keine Docker Container vorhanden">
                      Starte oben einen Compose-Stack mit „Up“ oder erstelle einen Container, um ihn hier direkt zu steuern und Logs zu inspizieren.
                    </z-empty-state>
                  } @else {
                    <z-table-container ariaLabel="Docker Container Tabelle">
                      <table zTable>
                        <thead>
                          <tr>
                            <th>Name</th>
                            <th>Image</th>
                            <th>Status</th>
                            <th>Ports</th>
                            <th>Aktionen</th>
                          </tr>
                        </thead>
                        <tbody>
                          @for (c of dock.containers ?? []; track c.id) {
                            @let cBusy = busyContainerId() === c.id;
                            @let cRunning = isContainerRunning(c);
                            @let cSelected = selectedContainer()?.id === c.id;
                            <tr>
                              <td>
                                <div class="z-stack" style="gap: var(--space-1);">
                                  <span class="title-sm">{{ c.name }}</span>
                                  @if (c.project || c.service) {
                                    <span class="caption z-muted">
                                      {{ c.project || '' }}{{ c.project && c.service ? ' / ' : '' }}{{ c.service || '' }}
                                    </span>
                                  }
                                </div>
                              </td>
                              <td class="mono-sm z-muted">{{ c.image }}</td>
                              <td>
                                <div class="z-stack" style="gap: var(--space-1);">
                                  <z-badge [status]="containerStateBadge(c.state)" [dot]="true">
                                    {{ containerStateLabel(c.state) }}
                                  </z-badge>
                                  @if (c.status) {
                                    <span class="caption z-muted">{{ c.status }}</span>
                                  }
                                </div>
                              </td>
                              <td class="mono-sm z-muted">{{ c.ports || '—' }}</td>
                              <td>
                                <div class="z-cluster">
                                  @if (!cRunning) {
                                    <button
                                      zBtn="primary"
                                      size="sm"
                                      type="button"
                                      [disabled]="cBusy"
                                      [loading]="cBusy && busyContainerAction() === 'start'"
                                      (click)="controlContainer(c, 'start')"
                                    >
                                      Start
                                    </button>
                                  } @else {
                                    <button
                                      zBtn="danger"
                                      size="sm"
                                      type="button"
                                      [disabled]="cBusy"
                                      [loading]="cBusy && busyContainerAction() === 'stop'"
                                      (click)="controlContainer(c, 'stop')"
                                    >
                                      Stop
                                    </button>
                                  }
                                  <button
                                    zBtn="secondary"
                                    size="sm"
                                    type="button"
                                    [disabled]="cBusy"
                                    [loading]="cBusy && busyContainerAction() === 'restart'"
                                    (click)="controlContainer(c, 'restart')"
                                  >
                                    Restart
                                  </button>
                                  <button
                                    [zBtn]="cSelected && dockerDetailTab() === 'logs' ? 'primary' : 'secondary'"
                                    size="sm"
                                    type="button"
                                    (click)="openContainerDetail(c, 'logs')"
                                  >
                                    Logs
                                  </button>
                                  <button
                                    [zBtn]="cSelected && dockerDetailTab() === 'inspect' ? 'primary' : 'secondary'"
                                    size="sm"
                                    type="button"
                                    (click)="openContainerDetail(c, 'inspect')"
                                  >
                                    Inspect
                                  </button>
                                  <button
                                    [zBtn]="cSelected && dockerDetailTab() === 'stats' ? 'primary' : 'secondary'"
                                    size="sm"
                                    type="button"
                                    (click)="openContainerDetail(c, 'stats')"
                                  >
                                    Stats
                                  </button>
                                  <button
                                    [zBtn]="cSelected && dockerDetailTab() === 'exec' ? 'primary' : 'secondary'"
                                    size="sm"
                                    type="button"
                                    [disabled]="!cRunning"
                                    (click)="openContainerDetail(c, 'exec')"
                                  >
                                    Exec
                                  </button>
                                  <button
                                    zBtn="danger"
                                    size="sm"
                                    type="button"
                                    title="Container entfernen (docker rm)"
                                    [disabled]="cBusy"
                                    [loading]="cBusy && busyContainerAction() === 'rm'"
                                    (click)="removeDockerContainer(c)"
                                  >
                                    <z-icon name="delete" size="sm" />
                                    Entfernen (rm)
                                  </button>
                                </div>
                              </td>
                            </tr>
                          }
                        </tbody>
                      </table>
                    </z-table-container>
                  }
                </z-panel>

                <!-- Inline Container Inspector (Logs / Inspect / Stats / Exec) -->
                @if (selectedContainer(); as activeContainer) {
                  <z-panel [title]="'Container-Inspektor — ' + activeContainer.name" headingLevel="2">
                    <div class="z-cluster" zPanelActions>
                      <z-badge [status]="containerStateBadge(activeContainer.state)" [dot]="true">
                        {{ containerStateLabel(activeContainer.state) }}
                      </z-badge>
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        (click)="closeContainerLogs()"
                      >
                        <z-icon name="close" size="sm" />
                        Schließen
                      </button>
                    </div>

                    <div class="z-stack">
                      <div class="svc-row-between">
                        <z-segment
                          ariaLabel="Container-Inspektor Ansicht"
                          [options]="dockerDetailTabOptions"
                          [value]="dockerDetailTab()"
                          (valueChange)="onDockerDetailTabChange($event)"
                        />

                        @if (dockerDetailTab() === 'logs') {
                          <div class="z-cluster">
                            <z-select size="sm">
                              <select
                                aria-label="Anzahl der Log-Zeilen wählen"
                                [ngModel]="dockerLogTail()"
                                (ngModelChange)="onDockerTailChange($event)"
                              >
                                @for (t of dockerTailOptions; track t) {
                                  <option [ngValue]="t">Letzte {{ t }} Zeilen</option>
                                }
                              </select>
                            </z-select>
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              [loading]="loadingContainerLogs()"
                              (click)="loadContainerLogs(activeContainer)"
                            >
                              <z-icon name="refresh" size="sm" />
                              Aktualisieren
                            </button>
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="copyText(containerLogs(), 'Container-Logs')"
                            >
                              <z-icon name="content_copy" size="sm" />
                              Kopieren
                            </button>
                          </div>
                        }

                        @if (dockerDetailTab() === 'inspect') {
                          <div class="z-cluster">
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              [loading]="loadingContainerInspect()"
                              (click)="loadContainerInspect(activeContainer)"
                            >
                              <z-icon name="refresh" size="sm" />
                              Neu inspizieren
                            </button>
                            @if (containerInspect(); as ins) {
                              <button
                                zBtn="ghost"
                                size="sm"
                                type="button"
                                (click)="copyText(formatInspectJson(ins), 'Container-Inspect JSON')"
                              >
                                <z-icon name="content_copy" size="sm" />
                                JSON kopieren
                              </button>
                            }
                          </div>
                        }

                        @if (dockerDetailTab() === 'stats') {
                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            [loading]="loadingContainerStats()"
                            (click)="loadContainerStats(activeContainer)"
                          >
                            <z-icon name="refresh" size="sm" />
                            Stats aktualisieren
                          </button>
                        }
                      </div>

                      <!-- Sub-tab 1: Container Logs -->
                      @if (dockerDetailTab() === 'logs') {
                        @if (loadingContainerLogs() && !containerLogs()) {
                          <div class="z-stack" role="status" aria-busy="true" aria-label="Container-Logs werden geladen">
                            <z-skeleton width="75%" />
                            <z-skeleton width="92%" />
                            <z-skeleton width="64%" />
                          </div>
                        } @else {
                          <pre class="ops-code-box mono-sm">{{ containerLogs() || '(Keine Container-Logs vorhanden)' }}</pre>
                        }
                      }

                      <!-- Sub-tab 2: Container Inspect (secrets redacted) -->
                      @if (dockerDetailTab() === 'inspect') {
                        @if (loadingContainerInspect() && !containerInspect()) {
                          <div class="z-stack" role="status" aria-busy="true" aria-label="Container-Metadaten werden geladen">
                            <z-skeleton width="50%" />
                            <z-skeleton width="85%" />
                            <z-skeleton width="70%" />
                          </div>
                        } @else if (containerInspectError(); as insErr) {
                          <z-alert status="danger" icon="error" title="Inspect fehlgeschlagen">
                            {{ insErr }}
                          </z-alert>
                        } @else if (containerInspect(); as ins) {
                          <div class="z-stack">
                            <div class="z-cluster">
                              <z-badge status="info">{{ ins.image }}</z-badge>
                              <z-badge [status]="containerStateBadge(ins.state)" [dot]="true">{{ ins.state }}</z-badge>
                              @if (ins.health) {
                                <z-badge [status]="ins.health === 'healthy' ? 'success' : 'warning'">
                                  Health: {{ ins.health }}
                                </z-badge>
                              }
                              <z-badge status="neutral">Restarts: {{ ins.restartCount }}</z-badge>
                              @if (ins.workingDir) {
                                <span class="caption z-mono z-muted">WorkDir: {{ ins.workingDir }}</span>
                              }
                            </div>

                            @if ((ins.command ?? []).length > 0) {
                              <pre class="svc-cmd-box mono-sm">{{ (ins.command ?? []).join(' ') }}</pre>
                            }

                            <div class="svc-inspect-grid">
                              <div class="svc-inspect-card">
                                <span class="title-sm">Netzwerke &amp; Ports</span>
                                <div class="z-cluster">
                                  @for (net of ins.networks ?? []; track net) {
                                    <z-badge status="info">{{ net }}</z-badge>
                                  }
                                  @if ((ins.networks ?? []).length === 0) {
                                    <span class="caption z-muted">Keine Netzwerke</span>
                                  }
                                </div>
                                @if ((ins.ports ?? []).length > 0) {
                                  <div class="svc-kv-list">
                                    @for (pt of ins.ports; track pt.containerPort + '-' + (pt.hostPort || '')) {
                                      <div class="svc-kv-item mono-sm">
                                        <span class="z-subtle">{{ pt.containerPort }}</span>
                                        <span>{{ pt.hostIp || '0.0.0.0' }}:{{ pt.hostPort || '—' }}</span>
                                      </div>
                                    }
                                  </div>
                                }
                              </div>

                              <div class="svc-inspect-card">
                                <span class="title-sm">Mounts &amp; Volumes ({{ (ins.mounts ?? []).length }})</span>
                                @if ((ins.mounts ?? []).length === 0) {
                                  <span class="caption z-muted">Keine Mounts vorhanden.</span>
                                } @else {
                                  <div class="svc-kv-list">
                                    @for (m of ins.mounts; track m.source + '->' + m.destination) {
                                      <div class="svc-kv-item mono-sm">
                                        <span class="z-subtle">{{ m.type }} ({{ m.rw ? 'rw' : 'ro' }})</span>
                                        <span>{{ m.source }} → {{ m.destination }}</span>
                                      </div>
                                    }
                                  </div>
                                }
                              </div>
                            </div>

                            <div class="svc-inspect-card">
                              <div class="svc-row-between">
                                <span class="title-sm">Umgebungsvariablen (Secrets automatisch redigiert)</span>
                                <z-badge status="neutral">{{ inspectEnvEntries().length }} Einträge</z-badge>
                              </div>
                              @if (inspectEnvEntries().length === 0) {
                                <span class="caption z-muted">Keine Env-Variablen gesetzt.</span>
                              } @else {
                                <div class="svc-kv-list">
                                  @for (kv of inspectEnvEntries(); track kv.key) {
                                    <div class="svc-kv-item mono-sm">
                                      <span class="z-subtle">{{ kv.key }}</span>
                                      <span>{{ kv.value }}</span>
                                    </div>
                                  }
                                </div>
                              }
                            </div>
                          </div>
                        }
                      }

                      <!-- Sub-tab 3: Container Stats (CPU/RAM) -->
                      @if (dockerDetailTab() === 'stats') {
                        @if (loadingContainerStats() && !containerStats()) {
                          <div class="z-stack" role="status" aria-busy="true" aria-label="Container-Stats werden geladen">
                            <z-skeleton width="40%" />
                            <z-skeleton width="80%" />
                          </div>
                        } @else if (containerStatsError(); as stErr) {
                          <z-alert status="danger" icon="error" title="Container-Stats fehlgeschlagen">
                            {{ stErr }}
                          </z-alert>
                        } @else if (containerStats(); as st) {
                          <z-metrics>
                            <z-metric
                              label="CPU-Auslastung"
                              [value]="st.cpuPerc || '0%'"
                              sub="Aktueller Snapshot"
                            />
                            <z-metric
                              label="RAM-Nutzung"
                              [value]="st.memPerc || '0%'"
                              [sub]="st.memUsage || '—'"
                            />
                            <z-metric
                              label="Netzwerk I/O"
                              [value]="st.netIO || '—'"
                              sub="Empfangen / Gesendet"
                            />
                            <z-metric
                              label="Block I/O · PIDs"
                              [value]="st.pids || '0'"
                              unit="PIDs"
                              [sub]="st.blockIO || '—'"
                            />
                          </z-metrics>
                        }
                      }

                      <!-- Sub-tab 4: Container Exec (Command Runner) -->
                      @if (dockerDetailTab() === 'exec') {
                        <div class="z-stack">
                          <div class="svc-exec-bar">
                            <z-field
                              label="Befehl im Container ausführen (nicht-interaktiv)"
                              for="svc-docker-exec-cmd"
                              hint="Beispiel: ls -la /app oder printenv (reine interaktive Shells wie sh/bash werden sicher blockiert)"
                            >
                              <input
                                zInput
                                mono
                                id="svc-docker-exec-cmd"
                                name="dockerExecCommand"
                                placeholder="z. B. ls -la"
                                [ngModel]="dockerExecCommand()"
                                (ngModelChange)="dockerExecCommand.set($event)"
                                (keydown.enter)="runContainerExec()"
                              />
                            </z-field>
                            <button
                              zBtn="primary"
                              type="button"
                              [disabled]="runningContainerExec() || !dockerExecCommand().trim() || !isContainerRunning(activeContainer)"
                              [loading]="runningContainerExec()"
                              (click)="runContainerExec()"
                            >
                              <z-icon name="terminal" size="sm" />
                              Ausführen
                            </button>
                          </div>

                          <div class="z-cluster">
                            <span class="caption z-muted">Schnellbefehle:</span>
                            @for (preset of dockerExecPresets; track preset) {
                              <button
                                type="button"
                                class="svc-dep-chip caption z-mono"
                                (click)="dockerExecCommand.set(preset)"
                              >
                                {{ preset }}
                              </button>
                            }
                          </div>

                          @if (dockerExecError(); as exErr) {
                            <z-alert status="danger" icon="error" title="Exec fehlgeschlagen">
                              {{ exErr }}
                            </z-alert>
                          }

                          @if (dockerExecResult(); as exRes) {
                            <div class="z-stack" style="gap: var(--space-2);">
                              <div class="svc-row-between">
                                <div class="z-cluster">
                                  <z-badge [status]="exRes.ok ? 'success' : 'danger'" [dot]="true">
                                    {{ exRes.ok ? 'Erfolgreich' : 'Fehler' }}
                                  </z-badge>
                                  @if (exRes.message) {
                                    <span class="caption z-muted">{{ exRes.message }}</span>
                                  }
                                </div>
                                <button
                                  zBtn="ghost"
                                  size="sm"
                                  type="button"
                                  (click)="copyText(exRes.output || '', 'Exec-Ausgabe')"
                                >
                                  <z-icon name="content_copy" size="sm" />
                                  Kopieren
                                </button>
                              </div>
                              <pre class="ops-code-box mono-sm">{{ exRes.output || '(Keine Ausgabe)' }}</pre>
                            </div>
                          }
                        </div>
                      }
                    </div>
                  </z-panel>
                }
              }
            } @else if (loadingDocker()) {
              <z-panel title="Docker &amp; Compose wird geprüft">
                <div class="z-stack" role="status" aria-busy="true" aria-label="Docker-Übersicht wird geladen">
                  <z-skeleton width="45%" />
                  <z-skeleton width="85%" />
                  <z-skeleton width="65%" />
                </div>
              </z-panel>
            }
          </div>
        }

        <!-- ================================================================= -->
        <!-- TAB 3: .env & SECRET HYGIENE                                      -->
        <!-- ================================================================= -->
        @if (activeTab() === 'env') {
          <div class="z-stack">
            @if (envError(); as eErr) {
              <z-alert status="danger" icon="error" title=".env-Analyse fehlgeschlagen">
                {{ eErr }}
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  zAlertAction
                  [loading]="loadingEnv()"
                  (click)="loadEnvReport()"
                >
                  Erneut scannen
                </button>
              </z-alert>
            }

            <!-- Security & Secrets Protection Notice -->
            <z-alert
              status="info"
              icon="verified_user"
              title="Sicherheits- &amp; Geheimnisschutz (.env, .git/) · Lokale Maskierung aktiv"
            >
              Sensible System- &amp; Geheimnispfade (<code class="mono-sm">.env</code>, <code class="mono-sm">.git/</code>) sowie die generische <code class="mono-sm">.agent/</code>-Struktur bleiben strikt geschützt. Secret-Werte werden in der Oberfläche vollständig maskiert und niemals im Klartext protokolliert; unkritische Werte erscheinen gekürzt als Vorschau.
            </z-alert>

            @if (loadingEnv() && !envReport()) {
              <z-panel title=".env &amp; Secret-Scan läuft">
                <div class="z-stack" role="status" aria-busy="true" aria-label=".env-Scan läuft">
                  <z-skeleton width="55%" />
                  <z-skeleton width="90%" />
                  <z-skeleton width="70%" />
                </div>
              </z-panel>
            } @else if (envReport(); as report) {
              <!-- Hygiene Status Header & 1-Click Sync -->
              <z-panel title=".env Hygiene-Status &amp; Schnell-Synchronisation" headingLevel="2">
                <div class="z-cluster" zPanelActions>
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="loadingEnv()"
                    (click)="loadEnvReport()"
                  >
                    <z-icon name="refresh" size="sm" />
                    Neu scannen
                  </button>
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    title="Schreibt lokale .env-Keys ohne Werte sicher nach .env.example"
                    [loading]="syncingEnvExample()"
                    [disabled]="syncingEnv()"
                    (click)="syncEnvToExample()"
                  >
                    <z-icon name="description" size="sm" />
                    .env.example aktualisieren (Keys ohne Werte)
                  </button>
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [loading]="syncingEnv()"
                    [disabled]="syncingEnvExample()"
                    (click)="syncMissingEnvKeys()"
                  >
                    <z-icon name="sync" size="sm" />
                    Fehlende Keys in .env ergänzen
                  </button>
                </div>

                <div class="z-stack">
                  @if (workspaceLayers().length > 0) {
                    <div class="svc-layer-bar">
                      <z-field
                        label="Ziel-Layer für Sync / Set / Delete (Multi-Repo)"
                        for="svc-env-layer"
                        hint="Bestimmt, in welchem Repo-Verzeichnis .env &amp; .env.example aktualisiert werden."
                      >
                        <z-select size="sm">
                          <select
                            id="svc-env-layer"
                            name="selectedEnvLayerId"
                            aria-label="Ziel-Layer für EnvVault auswählen"
                            [ngModel]="selectedEnvLayerId()"
                            (ngModelChange)="selectedEnvLayerId.set($event)"
                          >
                            <option value="">Workspace-Root ({{ ws.name }})</option>
                            @for (layer of workspaceLayers(); track layer.id) {
                              <option [value]="layer.id">
                                {{ layer.name }}{{ layer.role ? ' (' + layer.role + ')' : '' }}
                              </option>
                            }
                          </select>
                        </z-select>
                      </z-field>

                      <div class="z-cluster">
                        <z-badge status="info" [dot]="true">
                          Aktives Ziel: {{ selectedEnvLayerLabel() }}
                        </z-badge>
                        <z-checkbox
                          [checked]="envFilterBySelectedLayer()"
                          (checkedChange)="envFilterBySelectedLayer.set($event)"
                        >
                          Tabelle auf ausgewählten Layer filtern
                        </z-checkbox>
                      </div>
                    </div>
                  }

                  <div class="svc-env-summary">
                    <div class="z-cluster">
                      <z-badge [status]="hygieneScoreBadge(report.healthScore)" [dot]="true">
                        Hygiene Score: {{ report.healthScore }} / 100
                      </z-badge>
                      <z-badge [status]="report.gitIgnoreSafe ? 'success' : 'danger'" [dot]="true">
                        {{ report.gitIgnoreSafe ? '.gitignore schützt .env' : '.env nicht sicher in .gitignore!' }}
                      </z-badge>
                      <z-badge status="info" [dot]="true">.agent/ Standard</z-badge>
                      <z-badge status="success">{{ report.presentCount }} vorhanden</z-badge>
                      @if (report.missingCount > 0) {
                        <z-badge status="danger">{{ report.missingCount }} fehlend</z-badge>
                      }
                      @if (report.emptyCount > 0) {
                        <z-badge status="warning">{{ report.emptyCount }} leer</z-badge>
                      }
                    </div>

                    @if (report.repoPath) {
                      <span class="caption z-mono z-subtle">{{ report.repoPath }}</span>
                    }
                  </div>

                  @if (lastEnvSync(); as syncRes) {
                    <z-alert
                      status="success"
                      icon="check_circle"
                      [title]="syncRes.message || '.env-Synchronisation abgeschlossen'"
                    >
                      Zieldatei: <code class="mono-sm">{{ syncRes.targetFile }}</code> ·
                      {{ (syncRes.addedKeys ?? []).length }} Keys ergänzt,
                      {{ (syncRes.skippedKeys ?? []).length }} übersprungen{{ syncRes.gitIgnoreUpdated ? ' · .gitignore automatisch abgesichert' : '' }}.
                    </z-alert>
                  }

                  @if ((report.files ?? []).length > 0) {
                    <div class="z-stack" style="gap: var(--space-2);">
                      <span class="title-sm">Erkannte .env-Dateien</span>
                      <div class="svc-env-files">
                        @for (f of report.files ?? []; track f.relPath + '-' + f.repoPath) {
                          <div
                            class="svc-env-file-chip"
                            [class.svc-env-file-chip--danger]="f.isTracked && !f.isExample"
                          >
                            <span class="mono-sm">{{ f.relPath }}</span>
                            <z-badge status="neutral">{{ f.keyCount }} Keys</z-badge>
                            @if (f.isExample) {
                              <z-badge status="info">Vorlage</z-badge>
                            } @else if (f.isTracked) {
                              <z-badge status="danger" [dot]="true">Git-getrackt!</z-badge>
                            } @else if (f.isGitIgnored) {
                              <z-badge status="success">Ignoriert</z-badge>
                            } @else {
                              <z-badge status="warning">Ungeschützt</z-badge>
                            }
                          </div>
                        }
                      </div>
                    </div>
                  }

                  @if ((report.recommendations ?? []).length > 0) {
                    <div class="z-stack" style="gap: var(--space-1);">
                      <span class="title-sm">Empfehlungen</span>
                      <ul class="svc-recommendations body-sm">
                        @for (rec of report.recommendations ?? []; track $index) {
                          <li>{{ rec }}</li>
                        }
                      </ul>
                    </div>
                  }
                </div>
              </z-panel>

              <!-- Secret-Leak-Radar -->
              <z-panel title="Secret-Leak-Radar" headingLevel="2">
                <div class="z-cluster" zPanelActions>
                  <z-badge
                    [status]="(report.secretFindings ?? []).length > 0 ? 'danger' : 'success'"
                    [dot]="true"
                  >
                    {{ (report.secretFindings ?? []).length }} Fund{{ (report.secretFindings ?? []).length === 1 ? '' : 'e' }}
                  </z-badge>
                </div>

                @if ((report.secretFindings ?? []).length === 0) {
                  <z-alert
                    status="success"
                    icon="verified_user"
                    title="Keine geleakten Secrets in getrackten Dateien gefunden"
                  >
                    Alle überprüften Git-getrackten Dateien sind frei von erkannten API-Keys, Tokens und privaten Schlüsseln.
                  </z-alert>
                } @else {
                  <div class="svc-leak-panel" role="alert">
                    <div class="z-cluster">
                      <z-icon name="warning" size="sm" />
                      <span class="title-sm">
                        Achtung: {{ (report.secretFindings ?? []).length }} potenzielle Secret-Leaks in getrackten Dateien erkannt!
                      </span>
                    </div>

                    <div class="z-stack" style="gap: var(--space-2);">
                      @for (finding of report.secretFindings ?? []; track finding.file + ':' + finding.line + ':' + finding.rule) {
                        <article class="svc-leak-card">
                          <div class="svc-row-between">
                            <div class="z-cluster">
                              <z-badge [status]="finding.severity === 'high' ? 'danger' : 'warning'" [dot]="true">
                                {{ finding.severity === 'high' ? 'Hoch' : finding.severity }}
                              </z-badge>
                              <span class="title-sm">{{ finding.rule }}</span>
                            </div>
                            <span class="mono-sm z-muted">{{ finding.file }}:{{ finding.line }}</span>
                          </div>
                          <pre class="svc-cmd-box mono-sm">{{ finding.snippet }}</pre>
                        </article>
                      }
                    </div>
                  </div>
                }
              </z-panel>

              <!-- Environment Variables Table (100% masked) + Inline Local Setter -->
              <z-panel title="Umgebungsvariablen (Secrets maskiert)" headingLevel="2">
                <div class="z-cluster" zPanelActions>
                  <z-badge status="neutral">
                    {{ filteredEnvVars().length }} / {{ (report.variables ?? []).length }} Variablen
                  </z-badge>
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="openNewEnvVarEditor()"
                  >
                    <z-icon name="vpn_key" size="sm" />
                    Variable lokal setzen
                  </button>
                </div>

                <div class="z-stack">
                  <!-- Inline "Lokal setzen" Form -->
                  @if (editingEnvVar()) {
                    <div class="svc-env-editor" aria-label="Umgebungsvariable lokal setzen">
                      <div class="svc-row-between">
                        <div class="z-cluster">
                          <z-icon name="lock" size="sm" />
                          <span class="title-sm">
                            {{ editingEnvIsCustomKey() ? 'Neue Umgebungsvariable lokal setzen' : 'Wert lokal setzen für ' + editEnvKey() }}
                          </span>
                          @if (isEditKeySecret()) {
                            <z-badge status="warning" [dot]="true">Secret (maskierte Eingabe)</z-badge>
                          }
                        </div>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          (click)="cancelEnvVarEditor()"
                        >
                          <z-icon name="close" size="sm" />
                          Abbrechen
                        </button>
                      </div>

                      <div class="svc-form-grid">
                        <z-field label="Variablen-Key" for="svc-env-key">
                          <input
                            zInput
                            id="svc-env-key"
                            name="editEnvKey"
                            autocomplete="off"
                            [readonly]="!editingEnvIsCustomKey()"
                            placeholder="z. B. DATABASE_URL"
                            [ngModel]="editEnvKey()"
                            (ngModelChange)="onEditEnvKeyChange($event)"
                          />
                        </z-field>

                        <z-field
                          label="Neuer lokaler Wert"
                          for="svc-env-value"
                          hint="Wird ausschließlich in die lokale .env geschrieben und niemals im Klartext geloggt."
                        >
                          <input
                            zInput
                            id="svc-env-value"
                            name="editEnvValue"
                            autocomplete="new-password"
                            [type]="isEditKeySecret() ? 'password' : 'text'"
                            placeholder="Wert eingeben…"
                            [ngModel]="editEnvValue()"
                            (ngModelChange)="editEnvValue.set($event)"
                            (keydown.enter)="saveEnvVar()"
                          />
                        </z-field>

                        <z-field
                          label="Zieldatei (optional)"
                          for="svc-env-target"
                          hint="Standard: .env im gewählten Layer/Root"
                        >
                          <input
                            zInput
                            id="svc-env-target"
                            name="editEnvTargetFile"
                            placeholder=".env"
                            [ngModel]="editEnvTargetFile()"
                            (ngModelChange)="editEnvTargetFile.set($event)"
                          />
                        </z-field>

                        @if (workspaceLayers().length > 0) {
                          <z-field label="Ziel-Layer (Multi-Repo)" for="svc-env-edit-layer">
                            <z-select size="sm">
                              <select
                                id="svc-env-edit-layer"
                                name="editEnvLayerId"
                                aria-label="Ziel-Layer zum Speichern auswählen"
                                [ngModel]="editEnvLayerId()"
                                (ngModelChange)="editEnvLayerId.set($event)"
                              >
                                <option value="">Workspace-Root ({{ ws.name }})</option>
                                @for (layer of workspaceLayers(); track layer.id) {
                                  <option [value]="layer.id">
                                    {{ layer.name }}{{ layer.role ? ' (' + layer.role + ')' : '' }}
                                  </option>
                                }
                              </select>
                            </z-select>
                          </z-field>
                        }
                      </div>

                      <div class="z-cluster">
                        <button
                          zBtn="primary"
                          size="sm"
                          type="button"
                          [disabled]="savingEnvVar() || !editEnvKey().trim()"
                          [loading]="savingEnvVar()"
                          (click)="saveEnvVar()"
                        >
                          <z-icon name="lock" size="sm" />
                          Lokal speichern
                        </button>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [disabled]="savingEnvVar()"
                          (click)="cancelEnvVarEditor()"
                        >
                          Abbrechen
                        </button>
                      </div>
                    </div>
                  }

                  <!-- Filter Controls -->
                  <div class="svc-env-filter-bar">
                    <z-field label="Variablen suchen">
                      <input
                        zInput
                        type="search"
                        placeholder="Nach Key, Quelle oder Datei filtern…"
                        [ngModel]="envSearchQuery()"
                        (ngModelChange)="envSearchQuery.set($event)"
                      />
                    </z-field>

                    <z-field label="Status filtern">
                      <z-select>
                        <select
                          aria-label="Variablen nach Status filtern"
                          [ngModel]="envStatusFilter()"
                          (ngModelChange)="envStatusFilter.set($event)"
                        >
                          @for (opt of envStatusOptions; track opt.value) {
                            <option [value]="opt.value">{{ opt.label }}</option>
                          }
                        </select>
                      </z-select>
                    </z-field>

                    @if (envSearchQuery().trim() || envStatusFilter() !== 'all') {
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        (click)="envSearchQuery.set(''); envStatusFilter.set('all')"
                      >
                        Filter zurücksetzen
                      </button>
                    }
                  </div>

                  @if (filteredEnvVars().length === 0) {
                    <z-empty-state title="Keine Umgebungsvariablen gefunden">
                      @if ((report.variables ?? []).length === 0) {
                        Im Workspace wurden noch keine .env-Keys oder Prozessvariablen erkannt.
                      } @else {
                        Keine Einträge entsprechen dem aktuellen Such- oder Status-Filter.
                      }
                    </z-empty-state>
                  } @else {
                    <z-table-container ariaLabel="Maskierte Umgebungsvariablen">
                      <table zTable>
                        <thead>
                          <tr>
                            <th>Key</th>
                            <th>Status</th>
                            <th>Maskierter Wert</th>
                            <th>Quellen</th>
                            <th>Aktionen</th>
                          </tr>
                        </thead>
                        <tbody>
                          @for (v of filteredEnvVars(); track v.key + '-' + (v.layerName || '') + '-' + v.repoPath) {
                            @let delKeyId = envVarRowKey(v);
                            <tr>
                              <td>
                                <div class="z-stack" style="gap: var(--space-1);">
                                  <div class="z-cluster">
                                    <span class="mono-sm">{{ v.key }}</span>
                                    @if (v.isSecret) {
                                      <z-badge status="warning">Secret</z-badge>
                                    }
                                    @if (v.layerName) {
                                      <z-badge status="info">{{ v.layerName }}</z-badge>
                                    }
                                  </div>
                                  @if (v.defaultHint) {
                                    <span class="caption z-subtle">Hinweis: {{ v.defaultHint }}</span>
                                  }
                                </div>
                              </td>
                              <td>
                                <z-badge [status]="envStatusBadge(v.status)" [dot]="true">
                                  {{ envStatusLabel(v.status) }}
                                </z-badge>
                              </td>
                              <td class="mono-sm z-muted">
                                {{ v.maskedValue || '—' }}
                              </td>
                              <td>
                                <div class="z-cluster">
                                  @for (src of v.sources ?? []; track src) {
                                    <z-badge status="neutral">{{ src }}</z-badge>
                                  }
                                  @for (def of v.definedIn ?? []; track def) {
                                    <span class="caption z-mono z-subtle">{{ def }}</span>
                                  }
                                </div>
                              </td>
                              <td>
                                <div class="z-cluster">
                                  <button
                                    zBtn="secondary"
                                    size="sm"
                                    type="button"
                                    (click)="openEnvVarEditor(v)"
                                  >
                                    <z-icon name="vpn_key" size="sm" />
                                    Lokal setzen
                                  </button>
                                  <button
                                    zBtn="danger"
                                    size="sm"
                                    type="button"
                                    title="Variable aus lokaler .env-Datei entfernen"
                                    [disabled]="!canDeleteEnvVar(v) || deletingEnvVarKey() === delKeyId"
                                    [loading]="deletingEnvVarKey() === delKeyId"
                                    (click)="deleteEnvVariable(v)"
                                  >
                                    <z-icon name="delete" size="sm" />
                                    Variable löschen
                                  </button>
                                </div>
                              </td>
                            </tr>
                          }
                        </tbody>
                      </table>
                    </z-table-container>
                  }
                </div>
              </z-panel>
            }
          </div>
        }
      }
    </div>
  `,
})
export class ServicesComponent implements OnDestroy {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly deepApi = inject(DevOpsDeepApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  private readonly router = inject(Router);

  private readonly logConsoleRef = viewChild<ElementRef<HTMLDivElement>>('logConsole');

  readonly serviceCategories = SERVICE_CATEGORIES;
  readonly restartPolicyOptions = RESTART_POLICY_OPTIONS;
  readonly envStatusOptions = ENV_STATUS_OPTIONS;
  readonly dockerTailOptions = DOCKER_LOG_TAIL_OPTIONS;
  readonly dockerExecPresets = DOCKER_EXEC_PRESETS;
  readonly dockerDetailTabOptions: readonly ZSegmentOption[] = [
    { value: 'logs', label: 'Logs' },
    { value: 'inspect', label: 'Inspect' },
    { value: 'stats', label: 'Stats (CPU/RAM)' },
    { value: 'exec', label: 'Exec (Befehl)' },
  ];

  // Navigation
  readonly activeTab = signal<ServicesHubTab>('services');
  readonly lastUpdatedAt = signal<string>('');
  readonly refreshingAll = signal<boolean>(false);

  // Tab 1: Services & Live Logs
  readonly servicesSnapshot = signal<WorkspaceServicesSnapshot | null>(null);
  readonly loadingServices = signal<boolean>(false);
  readonly servicesError = signal<string>('');
  readonly controllingAll = signal<boolean>(false);
  readonly controllingAllAction = signal<'start-all' | 'stop-all' | ''>('');
  readonly busyServiceId = signal<string>('');
  readonly busyServiceAction = signal<'start' | 'stop' | 'restart' | 'delete' | ''>('');
  readonly debuggingServiceId = signal<string>('');

  readonly selectedServiceId = signal<string>('');
  readonly serviceLogs = signal<ServiceLogLine[]>([]);
  readonly loadingLogs = signal<boolean>(false);
  readonly logSearchQuery = signal<string>('');
  readonly logErrorsOnly = signal<boolean>(false);
  readonly autoRefreshLogs = signal<boolean>(true);
  readonly logAutoScroll = signal<boolean>(true);
  readonly logAtBottom = signal<boolean>(true);
  private readonly logClearedMarker = signal<{ ts: string; skipSameTs: number } | null>(null);
  private logProgrammaticScroll = false;

  // Custom Service Form
  readonly newSvcName = signal<string>('');
  readonly newSvcCategory = signal<string>('custom');
  readonly newSvcCommand = signal<string>('');
  readonly newSvcPort = signal<string>('');
  readonly newSvcHealthUrl = signal<string>('');
  readonly newSvcWorkingDir = signal<string>('');
  readonly newSvcRestartPolicy = signal<ServiceRestartPolicy>('never');
  readonly newSvcMaxRestarts = signal<string>('3');
  readonly newSvcDependsOn = signal<string>('');
  readonly creatingService = signal<boolean>(false);

  // Tab 2: Docker & Compose
  readonly dockerOverview = signal<DockerOverview | null>(null);
  readonly loadingDocker = signal<boolean>(false);
  readonly dockerError = signal<string>('');
  readonly busyStackPath = signal<string>('');
  readonly busyStackAction = signal<DockerComposeAction | ''>('');
  readonly busyContainerId = signal<string>('');
  readonly busyContainerAction = signal<'start' | 'stop' | 'restart' | 'rm' | ''>('');
  readonly dockerRemoveForce = signal<boolean>(false);
  readonly lastDockerAction = signal<DockerActionResult | null>(null);
  readonly selectedContainer = signal<DockerContainerInfo | null>(null);
  readonly dockerDetailTab = signal<DockerDetailTab>('logs');
  readonly containerLogs = signal<string>('');
  readonly loadingContainerLogs = signal<boolean>(false);
  readonly dockerLogTail = signal<number>(120);
  readonly containerInspect = signal<DockerContainerInspect | null>(null);
  readonly loadingContainerInspect = signal<boolean>(false);
  readonly containerInspectError = signal<string>('');
  readonly containerStats = signal<DockerContainerStats | null>(null);
  readonly loadingContainerStats = signal<boolean>(false);
  readonly containerStatsError = signal<string>('');
  readonly dockerExecCommand = signal<string>('ls -la');
  readonly runningContainerExec = signal<boolean>(false);
  readonly dockerExecError = signal<string>('');
  readonly dockerExecResult = signal<DockerActionResult | null>(null);

  // Tab 3: .env & Secret Hygiene
  readonly envReport = signal<EnvVaultReport | null>(null);
  readonly loadingEnv = signal<boolean>(false);
  readonly envError = signal<string>('');
  readonly syncingEnv = signal<boolean>(false);
  readonly syncingEnvExample = signal<boolean>(false);
  readonly lastEnvSync = signal<EnvVaultSyncResult | null>(null);
  readonly envSearchQuery = signal<string>('');
  readonly envStatusFilter = signal<EnvStatusFilter>('all');
  readonly selectedEnvLayerId = signal<string>('');
  readonly envFilterBySelectedLayer = signal<boolean>(false);
  readonly deletingEnvVarKey = signal<string>('');

  // Inline "Lokal setzen" Form
  readonly editingEnvVar = signal<boolean>(false);
  readonly editingEnvIsCustomKey = signal<boolean>(false);
  readonly editEnvKey = signal<string>('');
  readonly editEnvValue = signal<string>('');
  readonly editEnvTargetFile = signal<string>('');
  readonly editEnvLayerId = signal<string>('');
  readonly editEnvForceSecret = signal<boolean>(false);
  readonly savingEnvVar = signal<boolean>(false);

  private workspaceEpoch = 0;
  private logPollTimer: ReturnType<typeof setInterval> | null = null;
  private pollInFlight = false;
  private servicesLoadInFlight = false;
  private logsLoadInFlight = false;
  private readonly numberFmt = new Intl.NumberFormat('de-DE');

  private readonly onVisibilityChange = (): void => {
    if (typeof document !== 'undefined' && !document.hidden) {
      if (this.autoRefreshLogs() && this.activeTab() === 'services' && this.selectedServiceId()) {
        void this.runPollTick();
      }
    }
  };

  // Computed KPIs & Collections
  readonly workspaceLayers = computed(() => this.state.selectedWorkspace()?.layers ?? []);
  readonly serviceList = computed<ServiceRuntime[]>(() => this.servicesSnapshot()?.services ?? []);
  readonly trackedPorts = computed<PortInfo[]>(() => this.servicesSnapshot()?.ports ?? []);

  readonly runningServicesCount = computed<number>(() => this.servicesSnapshot()?.runningCount ?? 0);
  readonly healthyServicesCount = computed<number>(() => this.servicesSnapshot()?.healthyCount ?? 0);
  readonly totalServiceErrors = computed<number>(() => this.servicesSnapshot()?.errorCount ?? 0);

  readonly portConflictCount = computed<number>(() =>
    this.serviceList().filter((s) => s.portConflict).length,
  );

  readonly secretFindingsCount = computed<number>(
    () => (this.envReport()?.secretFindings ?? []).length,
  );

  readonly runningServicesSub = computed<string>(() => {
    const total = this.serviceList().length;
    const errs = this.totalServiceErrors();
    const base = `von ${this.formatNum(total)} erkannten Services`;
    return errs > 0 ? `${base} · ${this.formatNum(errs)} Fehler` : base;
  });

  readonly healthyServicesPercent = computed<number | null>(() => {
    const running = this.runningServicesCount();
    if (running <= 0) return null;
    return this.clampPercent(Math.round((this.healthyServicesCount() / running) * 100));
  });

  readonly healthyServicesSub = computed<string>(() => {
    const running = this.runningServicesCount();
    if (running <= 0) return 'Noch keine laufenden Services';
    return `${this.formatNum(this.healthyServicesCount())} von ${this.formatNum(running)} laufend gesund`;
  });

  readonly dockerKpiValue = computed<string>(() => {
    const dock = this.dockerOverview();
    if (!dock) return '—';
    if (!dock.status.available) return 'N/A';
    return `${this.formatNum(dock.status.runningCount)} / ${this.formatNum(dock.status.totalCount)}`;
  });

  readonly dockerKpiSub = computed<string>(() => {
    const dock = this.dockerOverview();
    if (!dock) return 'Status wird geprüft…';
    if (!dock.status.available) return 'Docker nicht verfügbar';
    const stacks = (dock.stacks ?? []).length;
    return `${this.formatNum(stacks)} Compose-Stack${stacks === 1 ? '' : 's'}${dock.status.composeV2 ? ' · V2' : ''}`;
  });

  readonly envKpiSub = computed<string>(() => {
    const rep = this.envReport();
    if (!rep) return 'Scan ausstehend…';
    const leaks = (rep.secretFindings ?? []).length;
    return `${this.formatNum(rep.missingCount)} fehlend · ${this.formatNum(leaks)} Secret-Leak${leaks === 1 ? '' : 's'}`;
  });

  readonly mainTabOptions = computed<readonly ZSegmentOption[]>(() => {
    const svcCount = this.serviceList().length;
    const dock = this.dockerOverview();
    const dockLabel = dock?.status.available
      ? `Docker & Compose (${dock.status.runningCount}/${dock.status.totalCount})`
      : 'Docker & Compose';
    const envScore = this.envReport()?.healthScore;
    const envLabel = envScore != null ? `.env & Secret Hygiene (${envScore})` : '.env & Secret Hygiene';

    return [
      { value: 'services', label: `Lokale Services & DevStack (${svcCount})` },
      { value: 'docker', label: dockLabel },
      { value: 'env', label: envLabel },
    ];
  });

  readonly selectedService = computed<ServiceRuntime | null>(() => {
    const id = this.selectedServiceId();
    if (!id) return null;
    return this.serviceList().find((s) => s.spec.id === id) ?? null;
  });

  readonly inspectEnvEntries = computed<{ key: string; value: string }[]>(() => {
    const envMap = this.containerInspect()?.env;
    if (!envMap) return [];
    return Object.entries(envMap)
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([key, value]) => ({ key, value }));
  });

  readonly selectedEnvLayerLabel = computed<string>(() => {
    const lid = this.selectedEnvLayerId();
    if (!lid) {
      return `Workspace-Root (${this.state.selectedWorkspace()?.name ?? '.'})`;
    }
    const layer = this.workspaceLayers().find((l) => l.id === lid);
    return layer ? `${layer.name}${layer.role ? ' (' + layer.role + ')' : ''}` : lid;
  });

  readonly visibleServiceLogs = computed<ServiceLogLine[]>(() => {
    const lines = this.serviceLogs();
    const marker = this.logClearedMarker();
    if (!marker) return lines;

    const markerMs = Date.parse(marker.ts);
    let skippedSameTs = 0;
    const out: ServiceLogLine[] = [];
    for (const line of lines) {
      const lineMs = Date.parse(line.timestamp);
      const cmp =
        Number.isFinite(lineMs) && Number.isFinite(markerMs)
          ? lineMs - markerMs
          : line.timestamp.localeCompare(marker.ts);
      if (cmp < 0) continue;
      if (cmp === 0 && skippedSameTs < marker.skipSameTs) {
        skippedSameTs++;
        continue;
      }
      out.push(line);
    }
    return out;
  });

  readonly filteredServiceLogs = computed<ServiceLogLine[]>(() => {
    const lines = this.visibleServiceLogs();
    const query = this.logSearchQuery().trim().toLowerCase();
    const errorsOnly = this.logErrorsOnly();

    return lines.filter((line) => {
      if (errorsOnly) {
        const isErrOrWarn =
          line.level === 'error' ||
          line.level === 'warn' ||
          line.stream === 'stderr';
        if (!isErrOrWarn) return false;
      }
      if (!query) return true;
      return (
        line.text.toLowerCase().includes(query) ||
        line.stream.toLowerCase().includes(query) ||
        line.level.toLowerCase().includes(query)
      );
    });
  });

  readonly filteredEnvVars = computed<EnvVarEntry[]>(() => {
    const vars = this.envReport()?.variables ?? [];
    const query = this.envSearchQuery().trim().toLowerCase();
    const statusFilter = this.envStatusFilter();
    const filterByLayer = this.envFilterBySelectedLayer();
    const selectedLayerId = this.selectedEnvLayerId();
    const selectedLayer = selectedLayerId
      ? this.workspaceLayers().find((l) => l.id === selectedLayerId)
      : null;

    return vars.filter((v) => {
      if (filterByLayer && this.workspaceLayers().length > 0) {
        if (!selectedLayerId) {
          if (v.layerName && v.layerName.trim() !== '') return false;
        } else if (selectedLayer) {
          const entryLayer = (v.layerName ?? '').trim().toLowerCase();
          if (
            entryLayer !== selectedLayer.name.trim().toLowerCase() &&
            entryLayer !== selectedLayer.id.trim().toLowerCase()
          ) {
            return false;
          }
        }
      }
      if (statusFilter !== 'all' && v.status !== statusFilter) return false;
      if (!query) return true;
      if (v.key.toLowerCase().includes(query)) return true;
      if ((v.layerName ?? '').toLowerCase().includes(query)) return true;
      if ((v.sources ?? []).some((s) => s.toLowerCase().includes(query))) return true;
      if ((v.definedIn ?? []).some((d) => d.toLowerCase().includes(query))) return true;
      return false;
    });
  });

  readonly isEditKeySecret = computed<boolean>(() => {
    if (this.editEnvForceSecret()) return true;
    const key = this.editEnvKey().trim();
    return SECRET_KEY_PATTERN.test(key);
  });

  private lastWorkspaceId: string | null = null;

  constructor() {
    if (typeof document !== 'undefined') {
      document.addEventListener('visibilitychange', this.onVisibilityChange);
    }

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      untracked(() => {
        this.stopLogPolling();
        this.workspaceEpoch++;
        this.servicesSnapshot.set(null);
        this.servicesError.set('');
        this.selectedServiceId.set('');
        this.serviceLogs.set([]);
        this.logClearedMarker.set(null);
        this.logAutoScroll.set(true);
        this.logAtBottom.set(true);
        this.logSearchQuery.set('');
        this.logErrorsOnly.set(false);

        this.dockerOverview.set(null);
        this.dockerError.set('');
        this.lastDockerAction.set(null);
        this.selectedContainer.set(null);
        this.containerLogs.set('');
        this.containerInspect.set(null);
        this.containerInspectError.set('');
        this.containerStats.set(null);
        this.containerStatsError.set('');
        this.dockerExecResult.set(null);
        this.dockerExecError.set('');

        this.envReport.set(null);
        this.envError.set('');
        this.lastEnvSync.set(null);
        this.selectedEnvLayerId.set('');
        this.envFilterBySelectedLayer.set(false);
        this.editingEnvVar.set(false);
        this.editEnvValue.set('');
        this.editEnvLayerId.set('');

        if (wsId) {
          void this.refreshAll();
        }
      });
    });

    effect(() => {
      const count = this.filteredServiceLogs().length;
      const shouldFollow = this.logAutoScroll();
      if (count > 0 && shouldFollow) {
        untracked(() => this.scrollLogsToBottom(false));
      }
    });
  }

  ngOnDestroy(): void {
    this.stopLogPolling();
    if (typeof document !== 'undefined') {
      document.removeEventListener('visibilitychange', this.onVisibilityChange);
    }
  }

  // --- Global Actions ---

  onTabChange(value: string): void {
    if (value === 'services' || value === 'docker' || value === 'env') {
      this.activeTab.set(value);
      if (value === 'services') {
        this.syncLogPolling();
      } else {
        this.stopLogPolling();
      }
    }
  }

  async refreshAll(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.refreshingAll.set(true);
    try {
      await Promise.all([
        this.loadServices(true),
        this.loadDocker(true),
        this.loadEnvReport(true),
      ]);
      this.lastUpdatedAt.set(new Date().toISOString());
    } finally {
      this.refreshingAll.set(false);
    }
  }

  // --- Tab 1: Local Services & DevStack ---

  async loadServices(silent = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    if (silent && this.servicesLoadInFlight) return;

    const epoch = this.workspaceEpoch;
    this.servicesLoadInFlight = true;
    if (!silent) {
      this.loadingServices.set(true);
    }
    this.servicesError.set('');

    try {
      const snap = await this.api.listServices(ws.id);
      if (epoch !== this.workspaceEpoch) return;

      this.servicesSnapshot.set(snap);
      this.lastUpdatedAt.set(new Date().toISOString());

      const list = snap.services ?? [];
      const currentId = this.selectedServiceId();
      if (currentId && !list.some((s) => s.spec.id === currentId)) {
        this.selectedServiceId.set('');
        this.serviceLogs.set([]);
        this.stopLogPolling();
      } else if (!currentId && list.length > 0) {
        const preferred = list.find((s) => this.isServiceActive(s)) ?? list[0];
        this.selectedServiceId.set(preferred.spec.id);
        void this.loadServiceLogs(preferred.spec.id, true);
        this.syncLogPolling();
      }
    } catch (err: unknown) {
      if (epoch !== this.workspaceEpoch) return;
      const msg = extractError(err, 'Lokale Services konnten nicht geladen werden.');
      this.servicesError.set(msg);
      if (!silent) {
        this.toast.error(msg);
      }
    } finally {
      this.servicesLoadInFlight = false;
      if (!silent && epoch === this.workspaceEpoch) {
        this.loadingServices.set(false);
      }
    }
  }

  async controlAll(action: 'start-all' | 'stop-all'): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.controllingAll.set(true);
    this.controllingAllAction.set(action);
    try {
      const snap = await this.api.controlAllServices(ws.id, action);
      this.servicesSnapshot.set(snap);
      this.lastUpdatedAt.set(new Date().toISOString());
      this.toast.success(
        action === 'start-all'
          ? `Alle Services gestartet (${snap.runningCount} aktiv).`
          : 'Alle laufenden Services wurden gestoppt.',
      );
      const selId = this.selectedServiceId();
      if (selId) {
        void this.loadServiceLogs(selId, true);
      }
    } catch (err: unknown) {
      this.toast.error(
        extractError(
          err,
          action === 'start-all'
            ? 'Services konnten nicht gestartet werden.'
            : 'Services konnten nicht gestoppt werden.',
        ),
      );
    } finally {
      this.controllingAll.set(false);
      this.controllingAllAction.set('');
    }
  }

  async controlService(svc: ServiceRuntime, action: 'start' | 'stop' | 'restart'): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.busyServiceId.set(svc.spec.id);
    this.busyServiceAction.set(action);
    try {
      await this.api.controlService(ws.id, svc.spec.id, action);
      const verb = action === 'start' ? 'gestartet' : action === 'stop' ? 'gestoppt' : 'neu gestartet';
      this.toast.success(`Service „${svc.spec.name}“ ${verb}.`);
      await this.loadServices(true);
      if (action !== 'stop') {
        this.selectedServiceId.set(svc.spec.id);
        this.syncLogPolling();
      }
      if (this.selectedServiceId() === svc.spec.id) {
        await this.loadServiceLogs(svc.spec.id, true);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Aktion „${action}“ für „${svc.spec.name}“ fehlgeschlagen.`));
    } finally {
      this.busyServiceId.set('');
      this.busyServiceAction.set('');
    }
  }

  async deleteCustomService(svc: ServiceRuntime): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || svc.spec.autoDiscovered) return;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Service „${svc.spec.name}“ löschen?`,
        body: `Die benutzerdefinierte Service-Definition (${svc.spec.command}) wird dauerhaft aus diesem Workspace entfernt.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.busyServiceId.set(svc.spec.id);
    this.busyServiceAction.set('delete');
    try {
      await this.api.deleteService(ws.id, svc.spec.id);
      this.toast.success(`Benutzerdefinierter Service „${svc.spec.name}“ gelöscht.`);
      if (this.selectedServiceId() === svc.spec.id) {
        this.selectedServiceId.set('');
        this.serviceLogs.set([]);
        this.logClearedMarker.set(null);
        this.stopLogPolling();
      }
      await this.loadServices(true);
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Service „${svc.spec.name}“ konnte nicht gelöscht werden.`));
    } finally {
      this.busyServiceId.set('');
      this.busyServiceAction.set('');
    }
  }

  selectServiceLogs(svc: ServiceRuntime): void {
    this.selectedServiceId.set(svc.spec.id);
    this.logClearedMarker.set(null);
    this.logAutoScroll.set(true);
    this.logAtBottom.set(true);
    void this.loadServiceLogs(svc.spec.id, false);
    this.syncLogPolling();
  }

  async loadServiceLogs(serviceId: string, silent = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !serviceId) return;
    if (silent && this.logsLoadInFlight) return;

    const epoch = this.workspaceEpoch;
    this.logsLoadInFlight = true;
    if (!silent) {
      this.loadingLogs.set(true);
      this.logClearedMarker.set(null);
    }
    try {
      const res = await this.api.getServiceLogs(ws.id, serviceId, 250);
      if (epoch !== this.workspaceEpoch || this.selectedServiceId() !== serviceId) return;
      this.serviceLogs.set(res.lines ?? []);
    } catch (err: unknown) {
      if (!silent) {
        this.toast.error(extractError(err, 'Service-Logs konnten nicht geladen werden.'));
      }
    } finally {
      this.logsLoadInFlight = false;
      if (!silent && epoch === this.workspaceEpoch) {
        this.loadingLogs.set(false);
      }
    }
  }

  onAutoRefreshToggle(enabled: boolean): void {
    this.autoRefreshLogs.set(enabled);
    this.syncLogPolling();
  }

  onLogAutoScrollToggle(enabled: boolean): void {
    this.logAutoScroll.set(enabled);
    if (enabled) {
      this.scrollLogsToBottom(false);
    }
  }

  onLogConsoleScroll(): void {
    const el = this.logConsoleRef()?.nativeElement;
    if (!el || this.logProgrammaticScroll) return;
    const distanceToBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    const nearBottom = distanceToBottom <= 28;
    this.logAtBottom.set(nearBottom);
    if (!nearBottom && this.logAutoScroll()) {
      this.logAutoScroll.set(false);
    }
  }

  scrollLogsToBottom(enableFollow = false): void {
    if (enableFollow) {
      this.logAutoScroll.set(true);
    }
    requestAnimationFrame(() => {
      const el = this.logConsoleRef()?.nativeElement;
      if (!el) return;
      this.logProgrammaticScroll = true;
      el.scrollTop = el.scrollHeight;
      this.logAtBottom.set(true);
      requestAnimationFrame(() => {
        this.logProgrammaticScroll = false;
      });
    });
  }

  copyServiceLogs(): void {
    const lines = this.filteredServiceLogs();
    if (lines.length === 0) return;
    const formatted = lines
      .map(
        (line) =>
          `[${this.formatTime(line.timestamp)}] [${line.stream || 'stdout'}] [${this.logLevelLabel(line.level)}] ${line.text}`,
      )
      .join('\n');
    void this.copyText(formatted, 'Service-Logs');
  }

  clearServiceLogs(): void {
    const lines = this.serviceLogs();
    if (lines.length > 0) {
      const lastTs = lines[lines.length - 1].timestamp;
      let sameCount = 0;
      for (const line of lines) {
        if (line.timestamp === lastTs) {
          sameCount++;
        }
      }
      this.logClearedMarker.set({ ts: lastTs, skipSameTs: sameCount });
    }
    this.logAtBottom.set(true);
    this.toast.show('Log-Ansicht geleert.');
  }

  private async runPollTick(): Promise<void> {
    if (typeof document !== 'undefined' && document.hidden) return;
    if (this.pollInFlight) return;

    const selId = this.selectedServiceId();
    if (!selId || !this.state.selectedWorkspace() || this.activeTab() !== 'services') {
      this.stopLogPolling();
      return;
    }

    this.pollInFlight = true;
    try {
      await Promise.allSettled([
        this.loadServiceLogs(selId, true),
        this.loadServices(true),
      ]);
    } finally {
      this.pollInFlight = false;
    }
  }

  private syncLogPolling(): void {
    this.stopLogPolling();
    if (!this.autoRefreshLogs() || this.activeTab() !== 'services' || !this.selectedServiceId()) {
      return;
    }
    this.logPollTimer = setInterval(() => {
      void this.runPollTick();
    }, 2500);
  }

  private stopLogPolling(): void {
    if (this.logPollTimer) {
      clearInterval(this.logPollTimer);
      this.logPollTimer = null;
    }
  }

  async debugWithAI(svc: ServiceRuntime, focus?: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.debuggingServiceId.set(svc.spec.id);
    try {
      const res = await this.api.debugServiceWithAI(ws.id, svc.spec.id, {
        focus: focus?.trim() || undefined,
      });
      this.toast.success(
        `KI-Debugger für „${svc.spec.name}“ in Mission Control gestartet (${res.job.provider}${res.job.model ? ' · ' + res.job.model : ''}).`,
      );
      void this.state.refreshWorkspaces();
      void this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      this.toast.error(extractError(err, `KI-Debugger für „${svc.spec.name}“ konnte nicht gestartet werden.`));
    } finally {
      this.debuggingServiceId.set('');
    }
  }

  async sendErrorsToAI(svc: ServiceRuntime): Promise<void> {
    const recentErrors = this.serviceLogs()
      .filter((l) => l.level === 'error' || l.stream === 'stderr')
      .slice(-10)
      .map((l) => l.text)
      .join('\n');

    const query = this.logSearchQuery().trim();
    const parts: string[] = [
      `Analysiere die aktuellen Fehler im Service „${svc.spec.name}“ (${svc.spec.command}), behebe die Ursache im Code und verifiziere den Fix.`,
    ];
    if (query) {
      parts.push(`Aktiver Log-Filter: "${query}"`);
    }
    if (recentErrors) {
      parts.push(`Letzte Fehlerzeilen:\n${recentErrors}`);
    }
    await this.debugWithAI(svc, parts.join('\n\n'));
  }

  onRestartPolicyChange(val: string): void {
    if (val === 'never' || val === 'on-failure' || val === 'always') {
      this.newSvcRestartPolicy.set(val);
    }
  }

  appendDependsOn(serviceId: string): void {
    const existing = this.parseCsv(this.newSvcDependsOn());
    if (!existing.includes(serviceId)) {
      this.newSvcDependsOn.set([...existing, serviceId].join(', '));
    }
  }

  async submitCustomService(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const name = this.newSvcName().trim();
    const command = this.newSvcCommand().trim();
    if (!name || !command) {
      this.toast.warning('Bitte mindestens Service-Name und Start-Befehl angeben.');
      return;
    }

    const rawPort = String(this.newSvcPort() ?? '').trim();
    let port: number | undefined;
    if (rawPort) {
      const parsed = Number.parseInt(rawPort, 10);
      if (!Number.isFinite(parsed) || parsed < 1 || parsed > 65535) {
        this.toast.warning('Bitte einen gültigen Port zwischen 1 und 65535 angeben.');
        return;
      }
      port = parsed;
    }

    const rawMaxRestarts = String(this.newSvcMaxRestarts() ?? '').trim();
    let maxRestarts: number | undefined;
    if (rawMaxRestarts !== '') {
      const parsedMax = Number.parseInt(rawMaxRestarts, 10);
      if (!Number.isFinite(parsedMax) || parsedMax < 0 || parsedMax > 100) {
        this.toast.warning('Max. Neustarts muss zwischen 0 und 100 liegen.');
        return;
      }
      maxRestarts = parsedMax;
    }

    const dependsOn = this.parseCsv(this.newSvcDependsOn());

    const payload: DeepCreateServiceRequest = {
      name,
      category: this.newSvcCategory() || 'custom',
      command,
      port,
      healthUrl: this.newSvcHealthUrl().trim() || undefined,
      workingDir: this.newSvcWorkingDir().trim() || undefined,
      restartPolicy: this.newSvcRestartPolicy(),
      maxRestarts,
      dependsOn: dependsOn.length > 0 ? dependsOn : undefined,
    };

    this.creatingService.set(true);
    try {
      const res = await this.deepApi.createService(ws.id, payload);
      this.toast.success(`Service „${res.service.spec.name}“ erfolgreich angelegt.`);
      this.resetCustomServiceForm();
      await this.loadServices(true);
      this.selectedServiceId.set(res.service.spec.id);
      this.syncLogPolling();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Benutzerdefinierter Service konnte nicht angelegt werden.'));
    } finally {
      this.creatingService.set(false);
    }
  }

  resetCustomServiceForm(): void {
    this.newSvcName.set('');
    this.newSvcCategory.set('custom');
    this.newSvcCommand.set('');
    this.newSvcPort.set('');
    this.newSvcHealthUrl.set('');
    this.newSvcWorkingDir.set('');
    this.newSvcRestartPolicy.set('never');
    this.newSvcMaxRestarts.set('3');
    this.newSvcDependsOn.set('');
  }

  serviceRestartCount(svc: ServiceRuntime): number {
    return (svc as DeepServiceRuntime).restartCount ?? 0;
  }

  serviceRestartPolicy(svc: ServiceRuntime): string {
    return ((svc as DeepServiceRuntime).spec.restartPolicy ?? '').trim();
  }

  serviceMaxRestarts(svc: ServiceRuntime): number {
    return (svc as DeepServiceRuntime).spec.maxRestarts ?? 0;
  }

  serviceDependsOn(svc: ServiceRuntime): string[] {
    return (svc as DeepServiceRuntime).spec.dependsOn ?? [];
  }

  // --- Tab 2: Docker & Compose ---

  async loadDocker(silent = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const epoch = this.workspaceEpoch;
    if (!silent) {
      this.loadingDocker.set(true);
    }
    this.dockerError.set('');

    try {
      const overview = await this.api.getDockerOverview(ws.id);
      if (epoch !== this.workspaceEpoch) return;
      this.dockerOverview.set(overview);

      const sel = this.selectedContainer();
      if (sel) {
        const updated = (overview.containers ?? []).find((c) => c.id === sel.id) ?? null;
        this.selectedContainer.set(updated);
      }
    } catch (err: unknown) {
      if (epoch !== this.workspaceEpoch) return;
      const msg = extractError(err, 'Docker-Status konnte nicht abgerufen werden.');
      this.dockerError.set(msg);
      if (!silent) {
        this.toast.error(msg);
      }
    } finally {
      if (!silent && epoch === this.workspaceEpoch) {
        this.loadingDocker.set(false);
      }
    }
  }

  async runComposeAction(stack: ComposeStackInfo, action: DockerComposeAction): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    if (action === 'down' || action === 'down_volumes') {
      const withVolumes = action === 'down_volumes';
      const confirmed = await firstValueFrom(
        this.dialog.confirm({
          title: `Compose-Stack „${stack.name}“ herunterfahren?`,
          body: withVolumes
            ? `docker compose down -v stoppt und entfernt alle Container des Stacks und löscht dessen benannte Volumes. Die Daten darin gehen unwiderruflich verloren.`
            : `docker compose down stoppt und entfernt alle Container und Netzwerke des Stacks. Volumes bleiben erhalten.`,
          confirmLabel: withVolumes ? 'Down + Volumes löschen' : 'Herunterfahren',
          cancelLabel: 'Abbrechen',
          danger: withVolumes,
        }),
      );
      if (!confirmed) return;
    }

    this.busyStackPath.set(stack.filePath);
    this.busyStackAction.set(action);
    try {
      const res = await this.deepApi.composeAction(ws.id, {
        filePath: stack.filePath,
        action,
      });
      this.lastDockerAction.set(res);
      if (res.ok) {
        const label = action === 'down_volumes' ? 'DOWN (-v)' : action.toUpperCase();
        this.toast.success(`Compose-Stack „${stack.name}“: ${label} erfolgreich.`);
      } else {
        this.toast.warning(res.message || `Compose-Aktion „${action}“ meldete Fehler.`);
      }
      await this.loadDocker(true);
    } catch (err: unknown) {
      const errObj = err as { error?: { result?: DockerActionResult } };
      if (errObj?.error?.result) {
        this.lastDockerAction.set(errObj.error.result);
      }
      this.toast.error(extractError(err, `Compose-Aktion „${action}“ fehlgeschlagen.`));
    } finally {
      this.busyStackPath.set('');
      this.busyStackAction.set('');
    }
  }

  async controlContainer(
    container: DockerContainerInfo,
    action: 'start' | 'stop' | 'restart',
  ): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.busyContainerId.set(container.id);
    this.busyContainerAction.set(action);
    try {
      const res = await this.api.controlDockerContainer(ws.id, container.id, action);
      this.lastDockerAction.set(res);
      if (res.ok) {
        const verb = action === 'start' ? 'gestartet' : action === 'stop' ? 'gestoppt' : 'neu gestartet';
        this.toast.success(`Container „${container.name}“ ${verb}.`);
      } else {
        this.toast.warning(res.message || `Container-Aktion „${action}“ fehlgeschlagen.`);
      }
      await this.loadDocker(true);
      if (this.selectedContainer()?.id === container.id) {
        await this.loadContainerLogs(container);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Container „${container.name}“: ${action} fehlgeschlagen.`));
    } finally {
      this.busyContainerId.set('');
      this.busyContainerAction.set('');
    }
  }

  async removeDockerContainer(container: DockerContainerInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const force = this.dockerRemoveForce();
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Docker-Container „${container.name}“ entfernen?`,
        body: `Der Container (${container.image}) wird per docker rm${force ? ' -f (erzwungen)' : ''} dauerhaft gelöscht.`,
        confirmLabel: 'Entfernen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.busyContainerId.set(container.id);
    this.busyContainerAction.set('rm');
    try {
      const res = await this.deepApi.removeContainer(ws.id, container.id, force);
      this.lastDockerAction.set(res);
      if (this.selectedContainer()?.id === container.id) {
        this.closeContainerLogs();
      }
      this.toast.success(
        `Container „${container.name}“ entfernt${force ? ' (Force)' : ''}.`,
      );
      await this.loadDocker(true);
    } catch (err: unknown) {
      const errObj = err as { error?: { result?: DockerActionResult } };
      if (errObj?.error?.result) {
        this.lastDockerAction.set(errObj.error.result);
      }
      this.toast.error(
        extractError(
          err,
          `Container „${container.name}“ konnte nicht entfernt werden (evtl. Force (-f) aktivieren).`,
        ),
      );
    } finally {
      this.busyContainerId.set('');
      this.busyContainerAction.set('');
    }
  }

  openContainerDetail(container: DockerContainerInfo, tab: DockerDetailTab): void {
    const switchingContainer = this.selectedContainer()?.id !== container.id;
    this.selectedContainer.set(container);
    this.dockerDetailTab.set(tab);
    if (switchingContainer) {
      this.containerLogs.set('');
      this.containerInspect.set(null);
      this.containerInspectError.set('');
      this.containerStats.set(null);
      this.containerStatsError.set('');
      this.dockerExecResult.set(null);
      this.dockerExecError.set('');
    }
    if (tab === 'logs') {
      void this.loadContainerLogs(container);
    } else if (tab === 'inspect') {
      void this.loadContainerInspect(container);
    } else if (tab === 'stats') {
      void this.loadContainerStats(container);
    }
  }

  onDockerDetailTabChange(value: string): void {
    if (value !== 'logs' && value !== 'inspect' && value !== 'stats' && value !== 'exec') return;
    this.dockerDetailTab.set(value);
    const active = this.selectedContainer();
    if (!active) return;
    if (value === 'logs' && !this.containerLogs()) {
      void this.loadContainerLogs(active);
    } else if (value === 'inspect' && !this.containerInspect()) {
      void this.loadContainerInspect(active);
    } else if (value === 'stats' && !this.containerStats()) {
      void this.loadContainerStats(active);
    }
  }

  closeContainerLogs(): void {
    this.selectedContainer.set(null);
    this.containerLogs.set('');
    this.containerInspect.set(null);
    this.containerInspectError.set('');
    this.containerStats.set(null);
    this.containerStatsError.set('');
    this.dockerExecResult.set(null);
    this.dockerExecError.set('');
  }

  onDockerTailChange(tail: number): void {
    this.dockerLogTail.set(Number(tail) || 120);
    const active = this.selectedContainer();
    if (active) {
      void this.loadContainerLogs(active);
    }
  }

  async loadContainerLogs(container: DockerContainerInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingContainerLogs.set(true);
    try {
      const res = await this.api.getDockerContainerLogs(ws.id, container.id, this.dockerLogTail());
      if (this.selectedContainer()?.id === container.id) {
        this.containerLogs.set(res.logs ?? '');
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Logs für Container „${container.name}“ konnten nicht geladen werden.`));
    } finally {
      this.loadingContainerLogs.set(false);
    }
  }

  async loadContainerInspect(container: DockerContainerInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingContainerInspect.set(true);
    this.containerInspectError.set('');
    try {
      const info = await this.deepApi.inspectContainer(ws.id, container.id);
      if (this.selectedContainer()?.id === container.id) {
        this.containerInspect.set(info);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Container „${container.name}“ konnte nicht inspiziert werden.`);
      if (this.selectedContainer()?.id === container.id) {
        this.containerInspectError.set(msg);
      }
      this.toast.error(msg);
    } finally {
      this.loadingContainerInspect.set(false);
    }
  }

  async loadContainerStats(container: DockerContainerInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingContainerStats.set(true);
    this.containerStatsError.set('');
    try {
      const stats = await this.deepApi.containerStats(ws.id, container.id);
      if (this.selectedContainer()?.id === container.id) {
        this.containerStats.set(stats);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Stats für Container „${container.name}“ konnten nicht geladen werden.`);
      if (this.selectedContainer()?.id === container.id) {
        this.containerStatsError.set(msg);
      }
      this.toast.error(msg);
    } finally {
      this.loadingContainerStats.set(false);
    }
  }

  async runContainerExec(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const container = this.selectedContainer();
    if (!ws || !container || this.runningContainerExec()) return;

    const argv = this.tokenizeCommand(this.dockerExecCommand());
    if (argv.length === 0) {
      this.toast.warning('Bitte gib einen Befehl für docker exec ein.');
      return;
    }

    this.runningContainerExec.set(true);
    this.dockerExecError.set('');
    try {
      const res = await this.deepApi.execContainer(ws.id, container.id, argv);
      if (this.selectedContainer()?.id === container.id) {
        this.dockerExecResult.set(res);
      }
      if (res.ok) {
        this.toast.success(`Befehl in „${container.name}“ ausgeführt.`);
      } else {
        this.toast.warning(res.message || 'Container-Exec meldete einen Fehler.');
      }
    } catch (err: unknown) {
      const errObj = err as { error?: { result?: DockerActionResult } };
      if (errObj?.error?.result && this.selectedContainer()?.id === container.id) {
        this.dockerExecResult.set(errObj.error.result);
      }
      const msg = extractError(err, 'Container-Exec fehlgeschlagen.');
      this.dockerExecError.set(msg);
      this.toast.error(msg);
    } finally {
      this.runningContainerExec.set(false);
    }
  }

  formatInspectJson(ins: DockerContainerInspect): string {
    try {
      return JSON.stringify(ins, null, 2);
    } catch {
      return '';
    }
  }

  // --- Tab 3: .env & Secret Hygiene ---

  async loadEnvReport(silent = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const epoch = this.workspaceEpoch;
    if (!silent) {
      this.loadingEnv.set(true);
    }
    this.envError.set('');

    try {
      const report = await this.api.scanEnvVault(ws.id);
      if (epoch !== this.workspaceEpoch) return;
      this.envReport.set(report);
    } catch (err: unknown) {
      if (epoch !== this.workspaceEpoch) return;
      const msg = extractError(err, '.env-Hygiene-Bericht konnte nicht erstellt werden.');
      this.envError.set(msg);
      if (!silent) {
        this.toast.error(msg);
      }
    } finally {
      if (!silent && epoch === this.workspaceEpoch) {
        this.loadingEnv.set(false);
      }
    }
  }

  async syncMissingEnvKeys(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const layerId = this.selectedEnvLayerId().trim() || undefined;
    this.syncingEnv.set(true);
    try {
      const res = await this.deepApi.syncEnvLayer(ws.id, layerId, { ensureGitIgnore: true });
      this.lastEnvSync.set(res);
      this.toast.success(
        res.message ||
          `${(res.addedKeys ?? []).length} fehlende Keys in ${res.targetFile} ergänzt.`,
      );
      await this.loadEnvReport(true);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Fehlende Keys konnten nicht in .env ergänzt werden.'));
    } finally {
      this.syncingEnv.set(false);
    }
  }

  async syncEnvToExample(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const layerId = this.selectedEnvLayerId().trim() || undefined;
    this.syncingEnvExample.set(true);
    try {
      const res = await this.deepApi.syncToExample(ws.id, layerId);
      if (res.report) {
        this.envReport.set(res.report);
      } else {
        await this.loadEnvReport(true);
      }
      if (res.result) {
        this.lastEnvSync.set(res.result);
      }
      this.toast.success(
        res.message ||
          `.env.example aktualisiert (${(res.addedKeys ?? []).length} neue Keys ohne Werte).`,
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, '.env.example konnte nicht aktualisiert werden.'));
    } finally {
      this.syncingEnvExample.set(false);
    }
  }

  openEnvVarEditor(entry: EnvVarEntry): void {
    this.editingEnvVar.set(true);
    this.editingEnvIsCustomKey.set(false);
    this.editEnvKey.set(entry.key);
    this.editEnvValue.set('');
    this.editEnvForceSecret.set(entry.isSecret);
    this.editEnvTargetFile.set(this.pickEnvFileForEntry(entry));
    this.editEnvLayerId.set(this.resolveLayerIdForEntry(entry));
  }

  openNewEnvVarEditor(): void {
    this.editingEnvVar.set(true);
    this.editingEnvIsCustomKey.set(true);
    this.editEnvKey.set('');
    this.editEnvValue.set('');
    this.editEnvForceSecret.set(false);
    this.editEnvTargetFile.set('');
    this.editEnvLayerId.set(this.selectedEnvLayerId());
  }

  onEditEnvKeyChange(value: string): void {
    this.editEnvKey.set(value);
  }

  cancelEnvVarEditor(): void {
    this.editingEnvVar.set(false);
    this.editEnvKey.set('');
    this.editEnvValue.set('');
    this.editEnvForceSecret.set(false);
    this.editEnvTargetFile.set('');
    this.editEnvLayerId.set('');
  }

  async saveEnvVar(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const key = this.editEnvKey().trim();
    const value = this.editEnvValue();
    const targetFile = this.editEnvTargetFile().trim() || undefined;
    const layerId = this.editEnvLayerId().trim() || undefined;

    if (!key) {
      this.toast.warning('Bitte einen gültigen Variablen-Key angeben.');
      return;
    }

    this.savingEnvVar.set(true);
    try {
      const res = await this.deepApi.setEnvLayer(ws.id, {
        layerId,
        key,
        value,
        targetFile,
      });
      this.editEnvValue.set('');
      this.editingEnvVar.set(false);
      this.toast.success(
        `Variable „${res.key}“ lokal in ${res.targetFile}${res.layerId ? ' (' + res.layerId + ')' : ''} gespeichert (Wert maskiert).`,
      );
      await this.loadEnvReport(true);
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Variable „${key}“ konnte nicht gespeichert werden.`));
    } finally {
      this.savingEnvVar.set(false);
    }
  }

  envVarRowKey(v: EnvVarEntry): string {
    return `${v.key}::${v.layerName ?? ''}::${v.repoPath ?? ''}`;
  }

  canDeleteEnvVar(v: EnvVarEntry): boolean {
    if (v.status === 'missing' || v.status === 'process_only') return false;
    return this.pickEnvFileForEntry(v) !== '';
  }

  async deleteEnvVariable(v: EnvVarEntry): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const rowKey = this.envVarRowKey(v);
    const fileName = this.pickEnvFileForEntry(v) || '.env';
    const layerId = this.resolveLayerIdForEntry(v) || undefined;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Umgebungsvariable „${v.key}“ löschen?`,
        body: `Der Eintrag ${v.key} wird dauerhaft aus ${fileName}${layerId ? ' (' + layerId + ')' : ''} entfernt.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.deletingEnvVarKey.set(rowKey);
    try {
      const res = await this.deepApi.deleteEnvVar(ws.id, {
        layerId,
        fileName,
        key: v.key,
      });
      if (res.report) {
        this.envReport.set(res.report);
      } else {
        await this.loadEnvReport(true);
      }
      this.toast.success(
        `Variable „${res.key}“ aus ${res.fileName}${res.layerId ? ' (' + res.layerId + ')' : ''} gelöscht.`,
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Variable „${v.key}“ konnte nicht gelöscht werden.`));
    } finally {
      this.deletingEnvVarKey.set('');
    }
  }

  private resolveLayerIdForEntry(entry: EnvVarEntry): string {
    const layers = this.workspaceLayers();
    if (layers.length === 0) return '';
    const name = (entry.layerName ?? '').trim().toLowerCase();
    if (name) {
      const byName = layers.find(
        (l) => l.name.trim().toLowerCase() === name || l.id.trim().toLowerCase() === name,
      );
      if (byName) return byName.id;
    }
    return this.selectedEnvLayerId();
  }

  private pickEnvFileForEntry(entry: EnvVarEntry): string {
    for (const def of entry.definedIn ?? []) {
      const trimmed = def.trim();
      if (!trimmed || trimmed === 'process') continue;
      const lower = trimmed.toLowerCase();
      if (lower.endsWith('.example') || lower.endsWith('.sample') || lower.endsWith('.template')) {
        continue;
      }
      return trimmed;
    }
    return entry.status === 'present' || entry.status === 'empty' || entry.status === 'extra'
      ? '.env'
      : '';
  }

  private parseCsv(raw: string): string[] {
    return raw
      .split(',')
      .map((s) => s.trim())
      .filter((s) => s.length > 0);
  }

  private tokenizeCommand(raw: string): string[] {
    const out: string[] = [];
    const re = /"([^"]*)"|'([^']*)'|(\S+)/g;
    let match: RegExpExecArray | null;
    while ((match = re.exec(raw)) !== null) {
      const token = match[1] ?? match[2] ?? match[3] ?? '';
      if (token.length > 0) {
        out.push(token);
      }
    }
    return out;
  }

  // --- Display & Formatting Helpers ---

  isServiceActive(svc: ServiceRuntime): boolean {
    return svc.status === 'running' || svc.status === 'healthy' || svc.status === 'starting';
  }

  serviceStatusBadge(status: string): ZBadgeStatus {
    switch (status) {
      case 'healthy':
        return 'success';
      case 'running':
      case 'starting':
        return 'info';
      case 'crashed':
        return 'danger';
      default:
        return 'neutral';
    }
  }

  serviceStatusLabel(status: string): string {
    switch (status) {
      case 'healthy':
        return 'Gesund';
      case 'running':
        return 'Läuft';
      case 'starting':
        return 'Startet…';
      case 'crashed':
        return 'Abgestürzt';
      case 'stopped':
        return 'Gestoppt';
      default:
        return status || 'Unbekannt';
    }
  }

  categoryLabel(category: string): string {
    switch (category) {
      case 'frontend':
        return 'Frontend';
      case 'backend':
        return 'Backend';
      case 'database':
        return 'Datenbank';
      case 'worker':
        return 'Worker';
      case 'custom':
        return 'Benutzerdefiniert';
      default:
        return category || 'Service';
    }
  }

  portBadgeStatus(p: PortInfo): ZBadgeStatus {
    if (!p.inUse) return 'neutral';
    return p.managed ? 'success' : 'warning';
  }

  portStatusLabel(p: PortInfo): string {
    if (!p.inUse) return 'Frei';
    return p.managed ? 'Belegt' : 'Extern belegt';
  }

  logStreamBadge(stream: string): ZBadgeStatus {
    if (stream === 'stderr') return 'danger';
    if (stream === 'system') return 'info';
    return 'neutral';
  }

  logLevelBadge(level: string): ZBadgeStatus {
    if (level === 'error') return 'danger';
    if (level === 'warn') return 'warning';
    return 'neutral';
  }

  logLevelLabel(level: string): string {
    if (level === 'error') return 'ERROR';
    if (level === 'warn') return 'WARN';
    return 'INFO';
  }

  isContainerRunning(c: DockerContainerInfo): boolean {
    return (c.state ?? '').toLowerCase() === 'running';
  }

  containerStateBadge(state: string): ZBadgeStatus {
    const normalized = (state ?? '').toLowerCase();
    if (normalized === 'running') return 'success';
    if (normalized === 'restarting' || normalized === 'paused') return 'warning';
    if (normalized === 'dead' || normalized === 'exited') return 'danger';
    return 'neutral';
  }

  containerStateLabel(state: string): string {
    const normalized = (state ?? '').toLowerCase();
    switch (normalized) {
      case 'running':
        return 'Läuft';
      case 'exited':
        return 'Beendet';
      case 'paused':
        return 'Pausiert';
      case 'restarting':
        return 'Neustart';
      case 'created':
        return 'Erstellt';
      case 'dead':
        return 'Defekt';
      default:
        return state || 'Unbekannt';
    }
  }

  hygieneScoreBadge(score: number): ZBadgeStatus {
    if (score >= 80) return 'success';
    if (score >= 50) return 'warning';
    return 'danger';
  }

  envStatusBadge(status: string): ZBadgeStatus {
    switch (status) {
      case 'present':
        return 'success';
      case 'missing':
        return 'danger';
      case 'empty':
        return 'warning';
      case 'process_only':
        return 'info';
      default:
        return 'neutral';
    }
  }

  envStatusLabel(status: string): string {
    switch (status) {
      case 'present':
        return 'Vorhanden';
      case 'missing':
        return 'Fehlend';
      case 'empty':
        return 'Leer';
      case 'process_only':
        return 'Nur Prozess';
      case 'extra':
        return 'Extra';
      default:
        return status || 'Unbekannt';
    }
  }

  clampPercent(value: number): number {
    if (!Number.isFinite(value)) return 0;
    return Math.max(0, Math.min(100, value));
  }

  formatNum(value: number): string {
    return this.numberFmt.format(Number.isFinite(value) ? value : 0);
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
