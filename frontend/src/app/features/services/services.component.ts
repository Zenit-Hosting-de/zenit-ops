import {
  ChangeDetectionStrategy,
  Component,
  OnDestroy,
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
  ZAlertAction,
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
  ZMetric,
  ZMetrics,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSegmentOption,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  ComposeStackInfo,
  CreateServiceRequest,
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

const SERVICE_CATEGORIES: readonly { value: string; label: string }[] = [
  { value: 'frontend', label: 'Frontend' },
  { value: 'backend', label: 'Backend' },
  { value: 'database', label: 'Datenbank' },
  { value: 'worker', label: 'Worker' },
  { value: 'custom', label: 'Benutzerdefiniert' },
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
      gap: var(--space-3);
      padding: var(--space-4);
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
                <p class="body-sm svc-muted-p">Erkenne lokale Services und prüfe Ports…</p>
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
                    {{ filteredServiceLogs().length }} / {{ serviceLogs().length }} Zeilen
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

                  @if (filteredServiceLogs().length === 0) {
                    <div class="svc-log-console">
                      <p class="body-sm svc-muted-p">
                        @if (serviceLogs().length === 0) {
                          Noch keine Log-Ausgaben für „{{ sel.spec.name }}“ vorhanden. Starte den Service, um Live-Logs zu sehen.
                        } @else {
                          Keine Log-Zeilen entsprechen dem aktuellen Such- oder Fehler-Filter.
                        }
                      </p>
                    </div>
                  } @else {
                    <div class="svc-log-console" role="log" aria-live="polite" aria-label="Service-Log-Ausgabe">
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
                summary="Command, Port &amp; Health-Check"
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
                  </div>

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
                                    [zBtn]="selectedContainer()?.id === c.id ? 'primary' : 'secondary'"
                                    size="sm"
                                    type="button"
                                    (click)="openContainerLogs(c)"
                                  >
                                    Logs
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

                <!-- Inline Container Log Viewer -->
                @if (selectedContainer(); as activeContainer) {
                  <z-panel title="Container-Logs" headingLevel="2">
                    <div class="z-cluster" zPanelActions>
                      <z-badge status="info">{{ activeContainer.name }}</z-badge>
                      <z-select>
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

                    @if (loadingContainerLogs() && !containerLogs()) {
                      <p class="body-sm svc-muted-p">Lade Container-Logs…</p>
                    } @else {
                      <pre class="ops-code-box mono-sm">{{ containerLogs() || '(Keine Container-Logs vorhanden)' }}</pre>
                    }
                  </z-panel>
                }
              }
            } @else if (loadingDocker()) {
              <z-panel title="Docker &amp; Compose wird geprüft">
                <p class="body-sm svc-muted-p">Prüfe Docker-Verfügbarkeit, Container und Compose-Stacks…</p>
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

            <!-- .claude/ Protection Notice -->
            <z-alert
              status="info"
              icon="verified_user"
              title=".claude/-Schutz &amp; lokale Maskierung aktiv"
            >
              @if (envReport()?.claudeProtected !== false) {
                Bestehende <code class="mono-sm">.claude/</code>-Verzeichnisse und Agent-Konfigurationen bleiben strikt unangetastet. Alle Umgebungsvariablen werden in der Oberfläche zu 100&nbsp;% maskiert angezeigt und niemals im Klartext protokolliert.
              } @else {
                Alle Umgebungsvariablen werden zu 100&nbsp;% maskiert angezeigt und lokal in die projektbezogene <code class="mono-sm">.env</code>-Datei geschrieben.
              }
            </z-alert>

            @if (loadingEnv() && !envReport()) {
              <z-panel title=".env &amp; Secret-Scan läuft">
                <p class="body-sm svc-muted-p">Scanne .env-Dateien, .gitignore-Regeln und getrackte Dateien nach Secret-Leaks…</p>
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
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [loading]="syncingEnv()"
                    (click)="syncMissingEnvKeys()"
                  >
                    <z-icon name="sync" size="sm" />
                    Fehlende Keys in .env ergänzen
                  </button>
                </div>

                <div class="z-stack">
                  <div class="svc-env-summary">
                    <div class="z-cluster">
                      <z-badge [status]="hygieneScoreBadge(report.healthScore)" [dot]="true">
                        Hygiene Score: {{ report.healthScore }} / 100
                      </z-badge>
                      <z-badge [status]="report.gitIgnoreSafe ? 'success' : 'danger'" [dot]="true">
                        {{ report.gitIgnoreSafe ? '.gitignore schützt .env' : '.env nicht sicher in .gitignore!' }}
                      </z-badge>
                      @if (report.claudeProtected) {
                        <z-badge status="info" [dot]="true">.claude/ geschützt</z-badge>
                      }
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
              <z-panel title="Umgebungsvariablen (100&nbsp;% maskiert)" headingLevel="2">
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
                          hint="Standard: .env im Workspace-Root"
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
                            <th>Aktion</th>
                          </tr>
                        </thead>
                        <tbody>
                          @for (v of filteredEnvVars(); track v.key + '-' + (v.layerName || '') + '-' + v.repoPath) {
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
                                <button
                                  zBtn="secondary"
                                  size="sm"
                                  type="button"
                                  (click)="openEnvVarEditor(v)"
                                >
                                  <z-icon name="vpn_key" size="sm" />
                                  Lokal setzen
                                </button>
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
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  readonly serviceCategories = SERVICE_CATEGORIES;
  readonly envStatusOptions = ENV_STATUS_OPTIONS;
  readonly dockerTailOptions = DOCKER_LOG_TAIL_OPTIONS;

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

  // Custom Service Form
  readonly newSvcName = signal<string>('');
  readonly newSvcCategory = signal<string>('custom');
  readonly newSvcCommand = signal<string>('');
  readonly newSvcPort = signal<string>('');
  readonly newSvcHealthUrl = signal<string>('');
  readonly newSvcWorkingDir = signal<string>('');
  readonly creatingService = signal<boolean>(false);

  // Tab 2: Docker & Compose
  readonly dockerOverview = signal<DockerOverview | null>(null);
  readonly loadingDocker = signal<boolean>(false);
  readonly dockerError = signal<string>('');
  readonly busyStackPath = signal<string>('');
  readonly busyStackAction = signal<'up' | 'down' | 'restart' | ''>('');
  readonly busyContainerId = signal<string>('');
  readonly busyContainerAction = signal<'start' | 'stop' | 'restart' | ''>('');
  readonly lastDockerAction = signal<DockerActionResult | null>(null);
  readonly selectedContainer = signal<DockerContainerInfo | null>(null);
  readonly containerLogs = signal<string>('');
  readonly loadingContainerLogs = signal<boolean>(false);
  readonly dockerLogTail = signal<number>(120);

  // Tab 3: .env & Secret Hygiene
  readonly envReport = signal<EnvVaultReport | null>(null);
  readonly loadingEnv = signal<boolean>(false);
  readonly envError = signal<string>('');
  readonly syncingEnv = signal<boolean>(false);
  readonly lastEnvSync = signal<EnvVaultSyncResult | null>(null);
  readonly envSearchQuery = signal<string>('');
  readonly envStatusFilter = signal<EnvStatusFilter>('all');

  // Inline "Lokal setzen" Form
  readonly editingEnvVar = signal<boolean>(false);
  readonly editingEnvIsCustomKey = signal<boolean>(false);
  readonly editEnvKey = signal<string>('');
  readonly editEnvValue = signal<string>('');
  readonly editEnvTargetFile = signal<string>('');
  readonly editEnvForceSecret = signal<boolean>(false);
  readonly savingEnvVar = signal<boolean>(false);

  private workspaceEpoch = 0;
  private logPollTimer: ReturnType<typeof setInterval> | null = null;
  private readonly numberFmt = new Intl.NumberFormat('de-DE');

  // Computed KPIs & Collections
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

  readonly filteredServiceLogs = computed<ServiceLogLine[]>(() => {
    const lines = this.serviceLogs();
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

    return vars.filter((v) => {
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

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      untracked(() => {
        this.stopLogPolling();
        this.workspaceEpoch++;
        this.servicesSnapshot.set(null);
        this.servicesError.set('');
        this.selectedServiceId.set('');
        this.serviceLogs.set([]);
        this.logSearchQuery.set('');
        this.logErrorsOnly.set(false);

        this.dockerOverview.set(null);
        this.dockerError.set('');
        this.lastDockerAction.set(null);
        this.selectedContainer.set(null);
        this.containerLogs.set('');

        this.envReport.set(null);
        this.envError.set('');
        this.lastEnvSync.set(null);
        this.editingEnvVar.set(false);
        this.editEnvValue.set('');

        if (ws) {
          void this.refreshAll();
        }
      });
    });
  }

  ngOnDestroy(): void {
    this.stopLogPolling();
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

    const epoch = this.workspaceEpoch;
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
      const msg = this.extractError(err, 'Lokale Services konnten nicht geladen werden.');
      this.servicesError.set(msg);
      if (!silent) {
        this.toast.error(msg);
      }
    } finally {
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
        this.extractError(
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
      this.toast.error(this.extractError(err, `Aktion „${action}“ für „${svc.spec.name}“ fehlgeschlagen.`));
    } finally {
      this.busyServiceId.set('');
      this.busyServiceAction.set('');
    }
  }

  async deleteCustomService(svc: ServiceRuntime): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || svc.spec.autoDiscovered) return;

    this.busyServiceId.set(svc.spec.id);
    this.busyServiceAction.set('delete');
    try {
      await this.api.deleteService(ws.id, svc.spec.id);
      this.toast.success(`Benutzerdefinierter Service „${svc.spec.name}“ gelöscht.`);
      if (this.selectedServiceId() === svc.spec.id) {
        this.selectedServiceId.set('');
        this.serviceLogs.set([]);
        this.stopLogPolling();
      }
      await this.loadServices(true);
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, `Service „${svc.spec.name}“ konnte nicht gelöscht werden.`));
    } finally {
      this.busyServiceId.set('');
      this.busyServiceAction.set('');
    }
  }

  selectServiceLogs(svc: ServiceRuntime): void {
    this.selectedServiceId.set(svc.spec.id);
    void this.loadServiceLogs(svc.spec.id, false);
    this.syncLogPolling();
  }

  async loadServiceLogs(serviceId: string, silent = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !serviceId) return;

    const epoch = this.workspaceEpoch;
    if (!silent) {
      this.loadingLogs.set(true);
    }
    try {
      const res = await this.api.getServiceLogs(ws.id, serviceId, 250);
      if (epoch !== this.workspaceEpoch || this.selectedServiceId() !== serviceId) return;
      this.serviceLogs.set(res.lines ?? []);
    } catch (err: unknown) {
      if (!silent) {
        this.toast.error(this.extractError(err, 'Service-Logs konnten nicht geladen werden.'));
      }
    } finally {
      if (!silent && epoch === this.workspaceEpoch) {
        this.loadingLogs.set(false);
      }
    }
  }

  onAutoRefreshToggle(enabled: boolean): void {
    this.autoRefreshLogs.set(enabled);
    this.syncLogPolling();
  }

  private syncLogPolling(): void {
    this.stopLogPolling();
    if (!this.autoRefreshLogs() || this.activeTab() !== 'services' || !this.selectedServiceId()) {
      return;
    }
    this.logPollTimer = setInterval(() => {
      const selId = this.selectedServiceId();
      if (!selId || !this.state.selectedWorkspace() || this.activeTab() !== 'services') {
        this.stopLogPolling();
        return;
      }
      void this.loadServiceLogs(selId, true);
      void this.loadServices(true);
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
      this.toast.error(this.extractError(err, `KI-Debugger für „${svc.spec.name}“ konnte nicht gestartet werden.`));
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

    const payload: CreateServiceRequest = {
      name,
      category: this.newSvcCategory() || 'custom',
      command,
      port,
      healthUrl: this.newSvcHealthUrl().trim() || undefined,
      workingDir: this.newSvcWorkingDir().trim() || undefined,
    };

    this.creatingService.set(true);
    try {
      const res = await this.api.createService(ws.id, payload);
      this.toast.success(`Service „${res.service.spec.name}“ erfolgreich angelegt.`);
      this.resetCustomServiceForm();
      await this.loadServices(true);
      this.selectedServiceId.set(res.service.spec.id);
      this.syncLogPolling();
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Benutzerdefinierter Service konnte nicht angelegt werden.'));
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
      const msg = this.extractError(err, 'Docker-Status konnte nicht abgerufen werden.');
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

  async runComposeAction(stack: ComposeStackInfo, action: 'up' | 'down' | 'restart'): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.busyStackPath.set(stack.filePath);
    this.busyStackAction.set(action);
    try {
      const res = await this.api.controlComposeStack(ws.id, {
        filePath: stack.filePath,
        action,
      });
      this.lastDockerAction.set(res);
      if (res.ok) {
        this.toast.success(`Compose-Stack „${stack.name}“: ${action.toUpperCase()} erfolgreich.`);
      } else {
        this.toast.warning(res.message || `Compose-Aktion „${action}“ meldete Fehler.`);
      }
      await this.loadDocker(true);
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, `Compose-Aktion „${action}“ fehlgeschlagen.`));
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
      this.toast.error(this.extractError(err, `Container „${container.name}“: ${action} fehlgeschlagen.`));
    } finally {
      this.busyContainerId.set('');
      this.busyContainerAction.set('');
    }
  }

  openContainerLogs(container: DockerContainerInfo): void {
    this.selectedContainer.set(container);
    this.containerLogs.set('');
    void this.loadContainerLogs(container);
  }

  closeContainerLogs(): void {
    this.selectedContainer.set(null);
    this.containerLogs.set('');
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
      this.toast.error(this.extractError(err, `Logs für Container „${container.name}“ konnten nicht geladen werden.`));
    } finally {
      this.loadingContainerLogs.set(false);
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
      const msg = this.extractError(err, '.env-Hygiene-Bericht konnte nicht erstellt werden.');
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

    this.syncingEnv.set(true);
    try {
      const res = await this.api.syncEnvVault(ws.id, { ensureGitIgnore: true });
      this.lastEnvSync.set(res);
      this.toast.success(
        res.message ||
          `${(res.addedKeys ?? []).length} fehlende Keys in ${res.targetFile} ergänzt.`,
      );
      await this.loadEnvReport(true);
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Fehlende Keys konnten nicht in .env ergänzt werden.'));
    } finally {
      this.syncingEnv.set(false);
    }
  }

  openEnvVarEditor(entry: EnvVarEntry): void {
    this.editingEnvVar.set(true);
    this.editingEnvIsCustomKey.set(false);
    this.editEnvKey.set(entry.key);
    this.editEnvValue.set('');
    this.editEnvForceSecret.set(entry.isSecret);
    this.editEnvTargetFile.set('');
  }

  openNewEnvVarEditor(): void {
    this.editingEnvVar.set(true);
    this.editingEnvIsCustomKey.set(true);
    this.editEnvKey.set('');
    this.editEnvValue.set('');
    this.editEnvForceSecret.set(false);
    this.editEnvTargetFile.set('');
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
  }

  async saveEnvVar(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const key = this.editEnvKey().trim();
    const value = this.editEnvValue();
    const targetFile = this.editEnvTargetFile().trim() || undefined;

    if (!key) {
      this.toast.warning('Bitte einen gültigen Variablen-Key angeben.');
      return;
    }

    this.savingEnvVar.set(true);
    try {
      const res = await this.api.setEnvVaultVariable(ws.id, {
        key,
        value,
        targetFile,
      });
      this.editEnvValue.set('');
      this.editingEnvVar.set(false);
      this.toast.success(`Variable „${res.key}“ lokal in ${res.targetFile} gespeichert (Wert maskiert).`);
      await this.loadEnvReport(true);
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, `Variable „${key}“ konnte nicht gespeichert werden.`));
    } finally {
      this.savingEnvVar.set(false);
    }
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

  private extractError(err: unknown, fallback: string): string {
    if (typeof err === 'object' && err !== null) {
      const record = err as Record<string, unknown>;
      const nested = record['error'];
      if (typeof nested === 'object' && nested !== null) {
        const msg =
          (nested as Record<string, unknown>)['error'] ??
          (nested as Record<string, unknown>)['message'];
        if (typeof msg === 'string' && msg.trim()) return msg;
      }
      if (typeof nested === 'string' && nested.trim()) return nested;
      if (typeof record['message'] === 'string' && record['message'].trim()) {
        return record['message'];
      }
    }
    return fallback;
  }
}
