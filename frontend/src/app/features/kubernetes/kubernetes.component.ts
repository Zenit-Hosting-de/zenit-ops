import { HttpClient } from '@angular/common/http';
import {
  ChangeDetectionStrategy,
  Component,
  OnInit,
  computed,
  effect,
  inject,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZCheckbox,
  ZDialog,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZNum,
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
import {
  DeepK8sPodInfo,
  DeepK8sPodLogs,
  DevOpsDeepApiService,
  K8sDeploymentInfo,
  K8sExecResult,
  K8sIngressInfo,
  K8sNodeInfo,
  K8sServiceInfo,
  K8sWorkloadList,
} from '../../core/devops-deep-api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import { K8sOverview, LayerConfig, SSHHost, Workspace } from '../../core/models';

type K8sViewTab = 'pods' | 'workloads' | 'nodes' | 'console';
type K8sResourceKind = 'pod' | 'deployment' | 'service' | 'ingress';
type K8sInspectorMode = 'describe' | 'yaml';

interface K8sInspectorTarget {
  kind: K8sResourceKind;
  namespace: string;
  name: string;
}

const INSPECTOR_MODE_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'describe', label: 'Describe' },
  { value: 'yaml', label: 'YAML' },
];

@Component({
  selector: 'app-kubernetes',
  imports: [
    FormsModule,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZCheckbox,
    ZEmptyState,
    ZField,
    ZInput,
    ZSelect,
    ZSegment,
    ZTableContainer,
    ZTable,
    ZNum,
    ZAlert,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    '(document:keydown.escape)': 'onEscapeKey()',
  },
  styles: `
    .k8s-control-bar {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3) var(--space-4);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .k8s-control-bar__status {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .k8s-control-bar__row {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-end;
      justify-content: flex-start;
      gap: var(--space-3);
    }

    .k8s-control-field {
      min-width: 180px;
      flex: 1 1 200px;
      max-width: 300px;
    }

    .k8s-control-bar__actions {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      margin-left: auto;
    }

    .k8s-toolbar {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-end;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .k8s-scale-controls {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
    }

    .k8s-scale-val {
      min-width: 48px;
      text-align: center;
    }

    .k8s-drawer-backdrop {
      position: fixed;
      inset: 0;
      z-index: var(--z-overlay);
      background: var(--scrim);
      display: flex;
      justify-content: flex-end;
    }

    .k8s-drawer {
      width: min(760px, 94vw);
      height: 100%;
      background: var(--surface);
      border-left: 1px solid var(--border);
      display: flex;
      flex-direction: column;
      min-width: 0;
      box-shadow: var(--shadow-overlay);
    }

    .k8s-drawer__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-4);
      border-bottom: 1px solid var(--border);
      background: var(--surface-raised);
    }

    .k8s-drawer__bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-3) var(--space-4);
      border-bottom: 1px solid var(--border);
    }

    .k8s-drawer__body {
      flex: 1 1 auto;
      overflow-y: auto;
      padding: var(--space-4);
      display: grid;
      gap: var(--space-3);
      align-content: start;
    }

    .k8s-drawer__pre {
      margin: 0;
      max-height: none;
      white-space: pre-wrap;
      word-break: break-word;
    }

    .k8s-log-checks {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-3);
      padding-bottom: var(--space-1);
    }

    .k8s-pod-containers {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-1);
      margin-top: var(--space-1);
    }

    .k8s-console-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .k8s-console-input {
      flex: 1 1 320px;
      min-width: 220px;
      font-family: var(--font-mono);
    }

    .k8s-ns-create-row {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-end;
      gap: var(--space-2);
      padding: var(--space-3);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      background: var(--surface-raised);
    }

    .k8s-guardrail-grid {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
      gap: var(--space-3);
      padding: var(--space-3);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      background: var(--surface-raised);
    }
  `,
  template: `
    <div class="ops-page">
      <z-page-header
        title="Kubernetes &amp; Workloads"
        sub="Kontext-Wechsler, Pods &amp; Crash-Logs (--previous), Deployments (Rollout Restart &amp; Scale), Services, Ingresses &amp; Describe/YAML-Inspektor"
      >
        <button
          zBtn="secondary"
          size="sm"
          type="button"
          [loading]="isRefreshing()"
          (click)="refreshAll()"
        >
          @if (!isRefreshing()) {
            <z-icon name="refresh" size="sm" />
          }
          Aktualisieren
        </button>
      </z-page-header>

      @if (overview(); as ov) {
        <!-- Kompakte Cluster- & Kontext-Steuerleiste -->
        <section class="k8s-control-bar" aria-label="Cluster- und Kontext-Steuerleiste">
          <div class="k8s-control-bar__status">
            @if (ov.transport === 'ssh' && ov.sshHostId) {
              <z-badge status="info" [dot]="true">SSH: {{ ov.sshHostName || ov.sshHostId }}</z-badge>
            } @else {
              <z-badge status="neutral" [dot]="true">Transport: Lokal</z-badge>
            }
            @if (ov.kubeconfigFound) {
              <z-badge status="success" [dot]="true">kubeconfig</z-badge>
            } @else {
              <z-badge status="warning" [dot]="true">keine kubeconfig</z-badge>
            }
            @if (ov.kubectlAvailable) {
              <z-badge status="success" [dot]="true">kubectl</z-badge>
              @if (ov.kubectlVersion) {
                <span class="caption z-subtle z-mono">{{ ov.kubectlVersion }}</span>
              }
            } @else {
              <z-badge status="neutral" [dot]="true">kubectl nicht im PATH</z-badge>
            }
            @if (ov.kubeconfigPath) {
              <span class="caption z-muted z-mono">{{ ov.kubeconfigPath }}</span>
            }
            @if (switchingTransport()) {
              <z-badge status="info" [dot]="true">Wechsle Transport…</z-badge>
            }
            @if (switchingContext(); as swCtx) {
              <z-badge status="info" [dot]="true">Wechsle zu {{ swCtx }}…</z-badge>
            }
          </div>

          <div class="k8s-control-bar__row">
            <div class="k8s-control-field">
              <z-field label="Transport" for="k8s-transport-select">
                <z-select size="sm">
                  <select
                    id="k8s-transport-select"
                    name="k8sTransport"
                    [disabled]="switchingTransport()"
                    [ngModel]="selectedSSHHostId()"
                    (ngModelChange)="switchTransport($event)"
                  >
                    <option value="">Lokal (lokales kubectl)</option>
                    @for (h of sshHosts(); track h.id) {
                      <option [value]="h.id">SSH · {{ h.name }} ({{ h.user }}@{{ h.host }})</option>
                    }
                  </select>
                </z-select>
              </z-field>
            </div>

            @if (ov.kubectlAvailable && ov.contexts.length > 0) {
              <div class="k8s-control-field">
                <z-field label="Kontext" for="k8s-ctx-switcher">
                  <z-select size="sm">
                    <select
                      id="k8s-ctx-switcher"
                      name="k8sContext"
                      [disabled]="!!switchingContext()"
                      [ngModel]="selectedContext()"
                      (ngModelChange)="switchContext($event)"
                    >
                      @for (ctx of ov.contexts; track ctx.name) {
                        <option [value]="ctx.name">
                          {{ ctx.name }}{{ ctx.current ? ' (aktiv)' : '' }} — {{ ctx.cluster }}
                        </option>
                      }
                    </select>
                  </z-select>
                </z-field>
              </div>
            }

            @if (ov.kubectlAvailable && (selectedContext() || ov.transport === 'ssh')) {
              <div class="k8s-control-field">
                <z-field label="Namespace" for="k8s-ns">
                  <z-select size="sm">
                    <select
                      id="k8s-ns"
                      [ngModel]="selectedNamespace()"
                      (ngModelChange)="onNamespaceChange($event)"
                    >
                      <option value="_all">Alle Namespaces</option>
                      @for (ns of namespaces(); track ns) {
                        <option [value]="ns">{{ ns }}</option>
                      }
                    </select>
                  </z-select>
                </z-field>
              </div>
            }

            <div class="k8s-control-bar__actions">
              @if (ov.kubectlAvailable && (selectedContext() || ov.transport === 'ssh')) {
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  (click)="toggleCreateNamespace()"
                >
                  <z-icon name="add" size="sm" />
                  Namespace
                </button>
              }
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                [attr.aria-expanded]="showContextsTable()"
                (click)="toggleContextsTable()"
              >
                <z-icon [name]="showContextsTable() ? 'expand_less' : 'expand_more'" size="sm" />
                Cluster &amp; Kontexte ({{ ov.contexts.length }})
              </button>
            </div>
          </div>

          @if (showCreateNamespace()) {
            <div class="k8s-ns-create-row">
              <div style="flex: 1 1 240px; min-width: 180px;">
                <z-field label="Neuer Namespace (DNS-1123, z. B. sandbox oder dev-test)" for="k8s-new-ns">
                  <input
                    zInput
                    id="k8s-new-ns"
                    type="text"
                    placeholder="z. B. sandbox oder dev-test"
                    [ngModel]="newNamespaceName()"
                    (ngModelChange)="newNamespaceName.set($event)"
                    (keydown.enter)="createNamespace()"
                  />
                </z-field>
              </div>
              <button
                zBtn="primary"
                size="sm"
                type="button"
                [loading]="creatingNamespace()"
                [disabled]="!newNamespaceName().trim()"
                (click)="createNamespace()"
              >
                Anlegen &amp; auswählen
              </button>
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                (click)="showCreateNamespace.set(false)"
              >
                Abbrechen
              </button>
            </div>
          }
        </section>

        @if (ov.error) {
          <z-alert status="danger" title="Fehler beim Lesen der kubeconfig">
            {{ ov.error }}
          </z-alert>
        }

        <!-- Collapsible Available Contexts Table -->
        @if (showContextsTable()) {
          <z-panel title="Verfügbare Cluster &amp; Kontexte" headingLevel="2">
            <z-table-container ariaLabel="Kubernetes Kontexte">
              <table zTable>
                <thead>
                  <tr>
                    <th>Kontext</th>
                    <th>Cluster</th>
                    <th>API-Server</th>
                    <th>Standard-Namespace</th>
                    <th>Status</th>
                    <th>Aktion</th>
                  </tr>
                </thead>
                <tbody>
                  @if (ov.contexts.length === 0) {
                    <tr>
                      <td colspan="6" class="z-muted">Keine Kontexte in ~/.kube/config vorhanden.</td>
                    </tr>
                  } @else {
                    @for (ctx of ov.contexts; track ctx.name) {
                      <tr>
                        <td class="z-mono">{{ ctx.name }}</td>
                        <td class="z-mono">{{ ctx.cluster }}</td>
                        <td class="z-mono caption">{{ ctx.server || '—' }}</td>
                        <td class="z-mono">{{ ctx.namespace || 'default' }}</td>
                        <td>
                          @if (ctx.name === selectedContext() || ctx.current) {
                            <z-badge status="info" [dot]="true">Aktiv</z-badge>
                          } @else {
                            <z-badge status="neutral">Bereit</z-badge>
                          }
                        </td>
                        <td>
                          @if (ctx.name === selectedContext()) {
                            <span class="caption z-muted">Aktiver Kontext</span>
                          } @else {
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              [disabled]="!ov.kubectlAvailable || !!switchingContext()"
                              [loading]="switchingContext() === ctx.name"
                              (click)="switchContext(ctx.name)"
                            >
                              Kontext wechseln
                            </button>
                          }
                        </td>
                      </tr>
                    }
                  }
                </tbody>
              </table>
            </z-table-container>
          </z-panel>
        }

        @if (ov.kubectlAvailable && !selectedContext() && ov.transport !== 'ssh') {
          <z-alert status="info" title="Kein Cluster-Kontext aktiv">
            Wähle oben einen lokalen Kontext oder einen SSH-Transport aus, um Cluster-Ressourcen zu laden.
          </z-alert>
        }

        <!-- Cluster Resources: Pods, Workloads, Nodes & kubectl Konsole -->
        @if (ov.kubectlAvailable && (selectedContext() || ov.transport === 'ssh')) {
          <z-panel
            [title]="'Cluster-Ressourcen — ' + (ov.transport === 'ssh' ? ('SSH: ' + (ov.sshHostName || ov.sshHostId)) : ('Kontext ' + selectedContext()))"
            headingLevel="2"
          >
            <div class="z-stack">
              <div class="k8s-toolbar">
                <z-segment
                  ariaLabel="Kubernetes Ressourcen-Ansicht"
                  [options]="viewTabOptions()"
                  [value]="activeView()"
                  (valueChange)="onViewChange($event)"
                />
              </div>

              @if (podError()) {
                <z-alert status="warning" title="Cluster-Abfrage fehlgeschlagen">
                  {{ podError() }}
                </z-alert>
              }

              <!-- VIEW 1: PODS -->
              @if (activeView() === 'pods') {
                <z-table-container ariaLabel="Kubernetes Pods">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Pod</th>
                        <th>Namespace</th>
                        <th>Status</th>
                        <th zNum>Ready</th>
                        <th zNum>Restarts</th>
                        <th>Node</th>
                        <th>Aktionen</th>
                      </tr>
                    </thead>
                    <tbody>
                      @if (pods().length === 0) {
                        <tr>
                          <td colspan="7" class="z-muted">
                            {{ loadingResources() ? 'Lade Pods…' : (podError() ? 'Keine Pods verfügbar (siehe Hinweis oben).' : 'Keine Pods gefunden.') }}
                          </td>
                        </tr>
                      } @else {
                        @for (pod of pods(); track pod.namespace + '/' + pod.name) {
                          <tr>
                            <td>
                              <div class="z-mono">{{ pod.name }}</div>
                              @if ((pod.containers?.length ?? 0) > 1) {
                                <div class="k8s-pod-containers">
                                  @for (c of pod.containers ?? []; track c) {
                                    <z-badge status="neutral">{{ c }}</z-badge>
                                  }
                                </div>
                              }
                            </td>
                            <td class="z-mono">{{ pod.namespace }}</td>
                            <td>
                              <z-badge [status]="podPhaseStatus(pod.phase)" [dot]="true">
                                {{ pod.phase || 'Unknown' }}
                              </z-badge>
                            </td>
                            <td zNum>{{ pod.ready }}</td>
                            <td zNum>
                              @if (pod.restarts > 0) {
                                <z-badge [status]="pod.restarts >= 3 ? 'danger' : 'warning'">
                                  {{ pod.restarts }}
                                </z-badge>
                              } @else {
                                <span>0</span>
                              }
                            </td>
                            <td class="z-mono caption">{{ pod.node || '—' }}</td>
                            <td>
                              <div class="z-cluster">
                                <button
                                  zBtn="secondary"
                                  size="sm"
                                  type="button"
                                  [loading]="loadingLogs() && isSamePod(selectedPod(), pod)"
                                  (click)="selectPodForLogs(pod)"
                                >
                                  Logs
                                </button>
                                <button
                                  zBtn="ghost"
                                  size="sm"
                                  type="button"
                                  (click)="openInspector('pod', pod.namespace, pod.name, 'describe')"
                                >
                                  Describe
                                </button>
                                <button
                                  zBtn="ghost"
                                  size="sm"
                                  type="button"
                                  (click)="openInspector('pod', pod.namespace, pod.name, 'yaml')"
                                >
                                  YAML
                                </button>
                                <button
                                  zBtn="danger"
                                  size="sm"
                                  type="button"
                                  title="Pod löschen, damit der Controller ihn neu startet"
                                  [loading]="deletingPodKey() === podKey(pod)"
                                  [disabled]="deletingPodKey() === podKey(pod)"
                                  (click)="deletePod(pod)"
                                >
                                  @if (deletingPodKey() !== podKey(pod)) {
                                    <z-icon name="restart_alt" size="sm" />
                                  }
                                  Neu starten
                                </button>
                              </div>
                            </td>
                          </tr>
                        }
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }

              <!-- VIEW 2: WORKLOADS (DEPLOYMENTS, SERVICES, INGRESSES) -->
              @if (activeView() === 'workloads') {
                @if (workloadError()) {
                  <z-alert status="warning" title="Workloads konnten nicht geladen werden">
                    {{ workloadError() }}
                  </z-alert>
                }

                <div class="z-stack">
                  <!-- Deployments -->
                  <div class="z-stack" style="gap: var(--space-2);">
                    <div class="z-cluster">
                      <span class="title-sm">Deployments</span>
                      <z-badge status="info">{{ deployments().length }}</z-badge>
                    </div>

                    <z-table-container ariaLabel="Kubernetes Deployments">
                      <table zTable>
                        <thead>
                          <tr>
                            <th>Deployment</th>
                            <th>Namespace</th>
                            <th>Replicas (Ready / Desired)</th>
                            <th zNum>Updated</th>
                            <th zNum>Available</th>
                            <th>Aktionen</th>
                          </tr>
                        </thead>
                        <tbody>
                          @if (deployments().length === 0) {
                            <tr>
                              <td colspan="6" class="z-muted">
                                {{ loadingResources() ? 'Lade Deployments…' : (workloadError() ? 'Keine Deployments verfügbar (siehe Hinweis oben).' : 'Keine Deployments gefunden.') }}
                              </td>
                            </tr>
                          } @else {
                            @for (dep of deployments(); track dep.namespace + '/' + dep.name) {
                              @let depId = resourceKey(dep.namespace, dep.name);
                              <tr>
                                <td class="z-mono">{{ dep.name }}</td>
                                <td class="z-mono">{{ dep.namespace }}</td>
                                <td>
                                  <div class="k8s-scale-controls">
                                    <button
                                      zBtn="secondary"
                                      size="sm"
                                      type="button"
                                      aria-label="Replicas verringern"
                                      [disabled]="dep.desired <= 0 || scalingDepKey() === depId"
                                      (click)="scaleDeployment(dep, dep.desired - 1)"
                                    >
                                      −
                                    </button>
                                    <span class="k8s-scale-val z-mono">
                                      <z-badge [status]="deploymentStatus(dep)" [dot]="true">
                                        {{ dep.ready }}/{{ dep.desired }}
                                      </z-badge>
                                    </span>
                                    <button
                                      zBtn="secondary"
                                      size="sm"
                                      type="button"
                                      aria-label="Replicas erhöhen"
                                      [disabled]="scalingDepKey() === depId"
                                      (click)="scaleDeployment(dep, dep.desired + 1)"
                                    >
                                      +
                                    </button>
                                  </div>
                                </td>
                                <td zNum>{{ dep.updated }}</td>
                                <td zNum>{{ dep.available }}</td>
                                <td>
                                  <div class="z-cluster">
                                    <button
                                      zBtn="secondary"
                                      size="sm"
                                      type="button"
                                      [loading]="restartingDepKey() === depId"
                                      [disabled]="restartingDepKey() === depId"
                                      (click)="rolloutRestart(dep)"
                                    >
                                      @if (restartingDepKey() !== depId) {
                                        <z-icon name="restart_alt" size="sm" />
                                      }
                                      Rollout Restart
                                    </button>
                                    <button
                                      zBtn="ghost"
                                      size="sm"
                                      type="button"
                                      (click)="openInspector('deployment', dep.namespace, dep.name, 'describe')"
                                    >
                                      Describe
                                    </button>
                                    <button
                                      zBtn="ghost"
                                      size="sm"
                                      type="button"
                                      (click)="openInspector('deployment', dep.namespace, dep.name, 'yaml')"
                                    >
                                      YAML
                                    </button>
                                  </div>
                                </td>
                              </tr>
                            }
                          }
                        </tbody>
                      </table>
                    </z-table-container>
                  </div>

                  <!-- Services -->
                  <div class="z-stack" style="gap: var(--space-2);">
                    <div class="z-cluster">
                      <span class="title-sm">Services</span>
                      <z-badge status="info">{{ services().length }}</z-badge>
                    </div>

                    <z-table-container ariaLabel="Kubernetes Services">
                      <table zTable>
                        <thead>
                          <tr>
                            <th>Service</th>
                            <th>Namespace</th>
                            <th>Typ</th>
                            <th>Cluster-IP</th>
                            <th>External-IP</th>
                            <th>Ports</th>
                            <th>Inspektor</th>
                          </tr>
                        </thead>
                        <tbody>
                          @if (services().length === 0) {
                            <tr>
                              <td colspan="7" class="z-muted">Keine Services gefunden.</td>
                            </tr>
                          } @else {
                            @for (svc of services(); track svc.namespace + '/' + svc.name) {
                              <tr>
                                <td class="z-mono">{{ svc.name }}</td>
                                <td class="z-mono">{{ svc.namespace }}</td>
                                <td>
                                  <z-badge status="neutral">{{ svc.type || 'ClusterIP' }}</z-badge>
                                </td>
                                <td class="z-mono caption">{{ svc.clusterIP || '—' }}</td>
                                <td class="z-mono caption">{{ svc.externalIP || '—' }}</td>
                                <td class="z-mono caption">{{ (svc.ports ?? []).join(', ') || '—' }}</td>
                                <td>
                                  <div class="z-cluster">
                                    <button
                                      zBtn="ghost"
                                      size="sm"
                                      type="button"
                                      (click)="openInspector('service', svc.namespace, svc.name, 'describe')"
                                    >
                                      Describe
                                    </button>
                                    <button
                                      zBtn="ghost"
                                      size="sm"
                                      type="button"
                                      (click)="openInspector('service', svc.namespace, svc.name, 'yaml')"
                                    >
                                      YAML
                                    </button>
                                  </div>
                                </td>
                              </tr>
                            }
                          }
                        </tbody>
                      </table>
                    </z-table-container>
                  </div>

                  <!-- Ingresses -->
                  <div class="z-stack" style="gap: var(--space-2);">
                    <div class="z-cluster">
                      <span class="title-sm">Ingresses</span>
                      <z-badge status="info">{{ ingresses().length }}</z-badge>
                    </div>

                    <z-table-container ariaLabel="Kubernetes Ingresses">
                      <table zTable>
                        <thead>
                          <tr>
                            <th>Ingress</th>
                            <th>Namespace</th>
                            <th>Class</th>
                            <th>Hosts</th>
                            <th>Addresses</th>
                            <th>Inspektor</th>
                          </tr>
                        </thead>
                        <tbody>
                          @if (ingresses().length === 0) {
                            <tr>
                              <td colspan="6" class="z-muted">Keine Ingresses gefunden.</td>
                            </tr>
                          } @else {
                            @for (ing of ingresses(); track ing.namespace + '/' + ing.name) {
                              <tr>
                                <td class="z-mono">{{ ing.name }}</td>
                                <td class="z-mono">{{ ing.namespace }}</td>
                                <td class="z-mono caption">{{ ing.className || '—' }}</td>
                                <td class="z-mono caption">{{ (ing.hosts ?? []).join(', ') || '—' }}</td>
                                <td class="z-mono caption">{{ (ing.addresses ?? []).join(', ') || '—' }}</td>
                                <td>
                                  <div class="z-cluster">
                                    <button
                                      zBtn="ghost"
                                      size="sm"
                                      type="button"
                                      (click)="openInspector('ingress', ing.namespace, ing.name, 'describe')"
                                    >
                                      Describe
                                    </button>
                                    <button
                                      zBtn="ghost"
                                      size="sm"
                                      type="button"
                                      (click)="openInspector('ingress', ing.namespace, ing.name, 'yaml')"
                                    >
                                      YAML
                                    </button>
                                  </div>
                                </td>
                              </tr>
                            }
                          }
                        </tbody>
                      </table>
                    </z-table-container>
                  </div>
                </div>
              }

              <!-- VIEW 3: NODES -->
              @if (activeView() === 'nodes') {
                <z-table-container ariaLabel="Kubernetes Cluster Nodes">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Node</th>
                        <th>Status</th>
                        <th>Rollen</th>
                        <th>Version</th>
                        <th>Internal IP</th>
                        <th>OS / Runtime</th>
                      </tr>
                    </thead>
                    <tbody>
                      @if (nodes().length === 0) {
                        <tr>
                          <td colspan="6" class="z-muted">
                            {{ loadingResources() ? 'Lade Nodes…' : (podError() ? 'Keine Nodes verfügbar (siehe Hinweis oben).' : 'Keine Nodes gefunden.') }}
                          </td>
                        </tr>
                      } @else {
                        @for (node of nodes(); track node.name) {
                          <tr>
                            <td class="z-mono">{{ node.name }}</td>
                            <td>
                              <z-badge [status]="node.status === 'Ready' ? 'success' : 'danger'" [dot]="true">
                                {{ node.status }}
                              </z-badge>
                            </td>
                            <td>
                              <div class="z-cluster">
                                @for (r of node.roles; track r) {
                                  <z-badge [status]="r === 'control-plane' ? 'info' : 'neutral'">{{ r }}</z-badge>
                                }
                              </div>
                            </td>
                            <td class="z-mono">{{ node.version || '—' }}</td>
                            <td class="z-mono">{{ node.internalIP || '—' }}</td>
                            <td class="caption z-muted">
                              {{ node.osImage || '—' }}
                              @if (node.runtime) {
                                · <span class="z-mono">{{ node.runtime }}</span>
                              }
                            </td>
                          </tr>
                        }
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }

              <!-- VIEW 4: INTERACTIVE KUBECTL KONSOLE -->
              @if (activeView() === 'console') {
                <div class="z-stack" style="gap: var(--space-3);">
                  <div class="k8s-guardrail-grid">
                    <z-field
                      label="Test-Namespace (für Smoke-Presets &amp; + Namespace erstellen)"
                      for="k8s-test-ns"
                    >
                      <input
                        zInput
                        id="k8s-test-ns"
                        type="text"
                        [mono]="true"
                        placeholder="z. B. sandbox oder dev-test"
                        [ngModel]="testNamespace()"
                        (ngModelChange)="onTestNamespaceChange($event)"
                      />
                    </z-field>
                    <z-field
                      label="Geschützte Namespaces (kommagetrennt, für Guardrails)"
                      for="k8s-protected-ns"
                      hint="Frei erweiterbar, z. B. um prod, postgres."
                    >
                      <input
                        zInput
                        id="k8s-protected-ns"
                        type="text"
                        [mono]="true"
                        placeholder="kube-system, kube-public, kube-node-lease, default, ingress-nginx, cert-manager"
                        [ngModel]="protectedNamespacesText()"
                        (ngModelChange)="protectedNamespacesText.set($event)"
                      />
                    </z-field>
                  </div>

                  <div class="z-cluster">
                    <span class="caption z-muted">Schnellbefehle zum Testen:</span>
                    <button zBtn="ghost" size="sm" type="button" (click)="runConsolePreset('get nodes -o wide')">
                      get nodes
                    </button>
                    <button zBtn="ghost" size="sm" type="button" (click)="runConsolePreset('get pods -n ' + effectiveTestNamespace() + ' -o wide')">
                      get pods ({{ effectiveTestNamespace() }})
                    </button>
                    <button zBtn="ghost" size="sm" type="button" (click)="runConsolePreset('get all -n ' + effectiveTestNamespace())">
                      get all ({{ effectiveTestNamespace() }})
                    </button>
                    <button zBtn="ghost" size="sm" type="button" (click)="runConsolePreset('get events -n ' + effectiveTestNamespace() + ' --sort-by=.lastTimestamp')">
                      events ({{ effectiveTestNamespace() }})
                    </button>
                    <button zBtn="secondary" size="sm" type="button" (click)="runConsolePreset('run test-nginx --image=nginx:alpine --port=80 -n ' + configuredTestNamespace())">
                      Test-Pod starten (nginx)
                    </button>
                    <button zBtn="secondary" size="sm" type="button" (click)="runConsolePreset('create deployment smoke-test --image=nginx:alpine --replicas=2 -n ' + configuredTestNamespace())">
                      Test-Deployment (2×)
                    </button>
                    <button zBtn="ghost" size="sm" type="button" (click)="runConsolePreset('rollout status deployment/smoke-test -n ' + configuredTestNamespace() + ' --timeout=15s')">
                      Rollout-Status
                    </button>
                    <button zBtn="ghost" size="sm" type="button" (click)="runConsolePreset('delete deployment,service,pod --all -n ' + configuredTestNamespace())">
                      Test-NS aufräumen
                    </button>
                  </div>

                  <div class="k8s-console-bar">
                    <span class="z-mono caption z-muted">kubectl</span>
                    <input
                      zInput
                      class="k8s-console-input"
                      type="text"
                      [placeholder]="'z. B. get pods -n ' + configuredTestNamespace() + ' -o wide'"
                      [ngModel]="consoleCommand()"
                      (ngModelChange)="consoleCommand.set($event)"
                      (keydown.enter)="runConsoleCommand()"
                    />
                    <button
                      zBtn="primary"
                      size="sm"
                      type="button"
                      [loading]="runningConsole()"
                      [disabled]="!consoleCommand().trim()"
                      (click)="runConsoleCommand()"
                    >
                      Ausführen
                    </button>
                  </div>

                  <p class="caption z-muted" style="margin: 0;">
                    Sicherheits-Guardrails aktiv: Secrets sowie mutierende Befehle auf geschützte Namespaces (<code>{{ protectedNamespacesList().join(', ') || 'kube-system, default' }}</code>) sind blockiert. Test-Namespace: <code>{{ configuredTestNamespace() }}</code>.
                  </p>

                  @if (consoleResult(); as res) {
                    <div class="z-stack" style="gap: var(--space-2);">
                      <div class="z-cluster">
                        <z-badge [status]="res.ok ? 'success' : 'danger'" [dot]="true">
                          {{ res.ok ? 'OK' : 'Fehler' }}
                        </z-badge>
                        <z-badge status="info">
                          {{ res.transport === 'ssh' ? ('SSH: ' + (res.sshHostName || res.sshHostId)) : 'Lokal' }}
                        </z-badge>
                        <span class="caption z-mono z-muted">{{ res.durationMs }} ms</span>
                        <span class="caption z-mono z-subtle">kubectl {{ (res.args ?? []).join(' ') }}</span>
                      </div>
                      @if (res.error) {
                        <z-alert status="danger" title="kubectl Fehler">
                          {{ res.error }}
                        </z-alert>
                      }
                      @if (res.output) {
                        <pre class="ops-code-box mono-sm">{{ res.output }}</pre>
                      }
                    </div>
                  }

                  @if (consoleHistory().length > 0) {
                    <div class="z-cluster">
                      <span class="caption z-muted">Verlauf:</span>
                      @for (cmd of consoleHistory(); track cmd) {
                        <button zBtn="ghost" size="sm" type="button" (click)="runConsolePreset(cmd)">
                          <span class="z-mono">{{ cmd }}</span>
                        </button>
                      }
                    </div>
                  }
                </div>
              }
            </div>
          </z-panel>
        }

        <!-- Pod Logs & Events Panel -->
        @if (selectedPod(); as pod) {
          <z-panel [title]="'Pod-Logs & Events — ' + pod.namespace + '/' + pod.name" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              <z-badge [status]="podPhaseStatus(pod.phase)" [dot]="true">{{ pod.phase }}</z-badge>
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                (click)="openInspector('pod', pod.namespace, pod.name, 'describe')"
              >
                Describe
              </button>
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                (click)="openInspector('pod', pod.namespace, pod.name, 'yaml')"
              >
                YAML
              </button>
              <button
                zBtn="danger"
                size="sm"
                type="button"
                [loading]="deletingPodKey() === podKey(pod)"
                [disabled]="deletingPodKey() === podKey(pod)"
                (click)="deletePod(pod)"
              >
                @if (deletingPodKey() !== podKey(pod)) {
                  <z-icon name="restart_alt" size="sm" />
                }
                Pod neu starten (Delete)
              </button>
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [loading]="loadingLogs()"
                (click)="loadPodLogs(pod)"
              >
                Logs aktualisieren
              </button>
              <button zBtn="ghost" size="sm" type="button" (click)="closePodLogs()">Schließen</button>
            </div>

            <div class="z-stack">
              <div class="ops-form-row">
                <z-field label="Container-Auswahl" for="k8s-container">
                  <z-select size="sm">
                    <select
                      id="k8s-container"
                      [ngModel]="selectedContainer()"
                      (ngModelChange)="onContainerChange($event)"
                    >
                      <option value="">Alle Container (--all-containers)</option>
                      @for (c of pod.containers ?? []; track c) {
                        <option [value]="c">{{ c }}</option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Zeilen (Tail)" for="k8s-tail">
                  <z-select size="sm">
                    <select id="k8s-tail" [ngModel]="logTail()" (ngModelChange)="onTailChange($event)">
                      <option [ngValue]="50">50 Zeilen</option>
                      <option [ngValue]="150">150 Zeilen</option>
                      <option [ngValue]="300">300 Zeilen</option>
                      <option [ngValue]="500">500 Zeilen</option>
                      <option [ngValue]="1000">1000 Zeilen</option>
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Ziel-Workspace für KI-Debugging" for="k8s-debug-ws">
                  <z-select size="sm">
                    <select
                      id="k8s-debug-ws"
                      [ngModel]="debugWorkspaceId()"
                      (ngModelChange)="onDebugWorkspaceChange($event)"
                    >
                      @if (state.workspaces().length === 0) {
                        <option value="">Kein Workspace registriert</option>
                      }
                      @for (ws of state.workspaces(); track ws.id) {
                        <option [value]="ws.id">{{ ws.name }} ({{ ws.group }})</option>
                      }
                    </select>
                  </z-select>
                </z-field>

                @if (debugWorkspaceLayers().length > 0) {
                  <z-field label="Ebene / Repo (optional)" for="k8s-debug-layer">
                    <z-select size="sm">
                      <select
                        id="k8s-debug-layer"
                        [ngModel]="debugLayerId()"
                        (ngModelChange)="debugLayerId.set($event)"
                      >
                        <option value="">Gesamter Workspace</option>
                        @for (layer of debugWorkspaceLayers(); track layer.id) {
                          <option [value]="layer.id">{{ layer.name }} ({{ layer.role || layer.id }})</option>
                        }
                      </select>
                    </z-select>
                  </z-field>
                }
              </div>

              <div class="k8s-toolbar">
                <div class="k8s-log-checks">
                  <z-checkbox
                    [checked]="logPrevious()"
                    (checkedChange)="onPreviousChange($event)"
                  >
                    --previous (Crash-Logs des vorherigen Containers)
                  </z-checkbox>
                </div>

                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="startingDebug()"
                  [disabled]="!debugWorkspaceId()"
                  (click)="debugSelectedPod()"
                >
                  @if (!startingDebug()) {
                    <z-icon name="bug_report" size="sm" />
                  }
                  Mit KI debuggen
                </button>
              </div>

              @if (logError()) {
                <z-alert status="warning" title="Pod-Logs konnten nicht geladen werden">
                  {{ logError() }}
                </z-alert>
              }

              @if (podLogs(); as diag) {
                <div class="z-stack">
                  <div>
                    <div class="caption z-muted">Pod-Events ({{ diag.namespace }}/{{ diag.pod }})</div>
                    <pre class="ops-pipe-log mono-sm">{{ diag.events || 'Keine Kubernetes-Events für diesen Pod gefunden.' }}</pre>
                  </div>

                  <div>
                    <div class="z-cluster" style="margin-bottom: var(--space-1);">
                      <span class="caption z-muted">
                        Container-Logs (letzte {{ logTail() }} Zeilen)
                      </span>
                      @if (diag.container || selectedContainer()) {
                        <z-badge status="info">
                          Container: {{ diag.container || selectedContainer() }}
                        </z-badge>
                      }
                      @if (diag.previous || logPrevious()) {
                        <z-badge status="warning">--previous (Crash-Logs)</z-badge>
                      }
                    </div>
                    <pre class="ops-code-box mono-sm">{{ diag.logs || 'Keine Log-Ausgabe vorhanden.' }}</pre>
                  </div>
                </div>
              }
            </div>
          </z-panel>
        }
      }

      <!-- Describe / YAML Slide-Over Inspector Drawer -->
      @if (inspectorTarget(); as target) {
        <div
          class="k8s-drawer-backdrop"
          role="dialog"
          aria-modal="true"
          [attr.aria-label]="'Kubernetes Inspektor ' + target.kind + ' ' + target.name"
          (click)="closeInspector()"
        >
          <aside class="k8s-drawer" (click)="$event.stopPropagation()">
            <div class="k8s-drawer__head">
              <div class="z-stack" style="gap: var(--space-1);">
                <div class="z-cluster">
                  <z-badge status="info">{{ resourceKindLabel(target.kind) }}</z-badge>
                  <span class="title-sm z-mono">{{ target.namespace }}/{{ target.name }}</span>
                </div>
                <span class="caption z-mono z-muted">Kontext: {{ selectedContext() }}</span>
              </div>

              <button zBtn="ghost" size="sm" type="button" (click)="closeInspector()">
                <z-icon name="close" size="sm" />
                Schließen
              </button>
            </div>

            <div class="k8s-drawer__bar">
              <z-segment
                ariaLabel="Inspektor-Ansicht"
                [options]="inspectorModeOptions"
                [value]="inspectorMode()"
                (valueChange)="onInspectorModeChange($event)"
              />

              <div class="z-cluster">
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [loading]="inspectorLoading()"
                  (click)="loadInspectorContent()"
                >
                  @if (!inspectorLoading()) {
                    <z-icon name="refresh" size="sm" />
                  }
                  Aktualisieren
                </button>
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  [disabled]="!inspectorContent()"
                  (click)="copyInspectorContent()"
                >
                  <z-icon name="content_copy" size="sm" />
                  Kopieren
                </button>
              </div>
            </div>

            <div class="k8s-drawer__body">
              @if (inspectorLoading()) {
                <p class="body-sm z-muted" style="margin: 0;">
                  Lade {{ inspectorMode() === 'yaml' ? 'YAML-Manifest' : 'kubectl describe' }}…
                </p>
              } @else if (inspectorError()) {
                <z-alert status="danger" title="Inspektor-Abfrage fehlgeschlagen">
                  {{ inspectorError() }}
                </z-alert>
              } @else if (inspectorContent()) {
                <pre class="ops-code-box mono-sm k8s-drawer__pre">{{ inspectorContent() }}</pre>
              } @else {
                <z-empty-state title="Keine Ausgabe">
                  Für diese Ressource wurde keine Ausgabe zurückgegeben.
                </z-empty-state>
              }
            </div>
          </aside>
        </div>
      }
    </div>
  `,
})
export class KubernetesComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly api = inject(ApiService);
  private readonly deepApi = inject(DevOpsDeepApiService);
  readonly state = inject(WorkstationStateService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  private readonly router = inject(Router);

  readonly inspectorModeOptions = INSPECTOR_MODE_OPTIONS;

  // Cluster & context state
  readonly overview = signal<K8sOverview | null>(null);
  readonly loadingOverview = signal<boolean>(false);
  readonly showContextsTable = signal<boolean>(false);
  readonly sshHosts = signal<SSHHost[]>([]);
  readonly selectedSSHHostId = signal<string>('');
  readonly switchingTransport = signal<boolean>(false);
  readonly selectedContext = signal<string>('');
  readonly switchingContext = signal<string>('');
  readonly namespaces = signal<string[]>([]);
  readonly selectedNamespace = signal<string>('_all');
  readonly activeView = signal<K8sViewTab>('pods');
  readonly loadingResources = signal<boolean>(false);
  readonly isRefreshing = computed<boolean>(() => this.loadingOverview() || this.loadingResources());

  // Namespace creation & guardrail config state
  readonly testNamespace = signal<string>('sandbox');
  readonly protectedNamespacesText = signal<string>(
    'kube-system, kube-public, kube-node-lease, default, ingress-nginx, cert-manager',
  );
  readonly showCreateNamespace = signal<boolean>(false);
  readonly newNamespaceName = signal<string>('sandbox');
  readonly creatingNamespace = signal<boolean>(false);

  // Nodes & Interactive kubectl Console state
  readonly nodes = signal<K8sNodeInfo[]>([]);
  readonly consoleCommand = signal<string>('get pods -n sandbox -o wide');
  readonly runningConsole = signal<boolean>(false);
  readonly consoleResult = signal<K8sExecResult | null>(null);
  readonly consoleHistory = signal<string[]>([]);

  // Pods & Workloads state
  readonly pods = signal<DeepK8sPodInfo[]>([]);
  readonly podError = signal<string>('');
  readonly workloads = signal<K8sWorkloadList | null>(null);
  readonly workloadError = signal<string>('');
  readonly deletingPodKey = signal<string>('');
  readonly restartingDepKey = signal<string>('');
  readonly scalingDepKey = signal<string>('');

  // Pod Logs & AI Debug state
  readonly selectedPod = signal<DeepK8sPodInfo | null>(null);
  readonly selectedContainer = signal<string>('');
  readonly logPrevious = signal<boolean>(false);
  readonly podLogs = signal<DeepK8sPodLogs | null>(null);
  readonly logTail = signal<number>(150);
  readonly loadingLogs = signal<boolean>(false);
  readonly logError = signal<string>('');

  readonly debugWorkspaceId = signal<string>('');
  readonly debugLayerId = signal<string>('');
  readonly startingDebug = signal<boolean>(false);

  // Describe / YAML Inspector Drawer state
  readonly inspectorTarget = signal<K8sInspectorTarget | null>(null);
  readonly inspectorMode = signal<K8sInspectorMode>('describe');
  readonly inspectorLoading = signal<boolean>(false);
  readonly inspectorContent = signal<string>('');
  readonly inspectorError = signal<string>('');

  // Stale-request sequence counters
  private contextSeq = 0;
  private nsDataSeq = 0;
  private logsSeq = 0;
  private inspectorSeq = 0;

  readonly deployments = computed<K8sDeploymentInfo[]>(() => this.workloads()?.deployments ?? []);
  readonly services = computed<K8sServiceInfo[]>(() => this.workloads()?.services ?? []);
  readonly ingresses = computed<K8sIngressInfo[]>(() => this.workloads()?.ingresses ?? []);

  readonly totalWorkloadsCount = computed<number>(
    () => this.deployments().length + this.services().length + this.ingresses().length,
  );

  readonly viewTabOptions = computed<readonly ZSegmentOption[]>(() => [
    { value: 'pods', label: `Pods (${this.pods().length})` },
    { value: 'workloads', label: `Workloads (${this.totalWorkloadsCount()})` },
    { value: 'nodes', label: `Nodes (${this.nodes().length})` },
    { value: 'console', label: 'kubectl Konsole' },
  ]);

  readonly configuredTestNamespace = computed<string>(
    () => this.testNamespace().trim().toLowerCase() || 'sandbox',
  );

  readonly protectedNamespacesList = computed<string[]>(() =>
    this.protectedNamespacesText()
      .split(',')
      .map((s) => s.trim())
      .filter((s) => s.length > 0),
  );

  readonly effectiveTestNamespace = computed<string>(() => {
    const ns = this.selectedNamespace();
    if (ns && ns !== '_all') return ns;
    const configured = this.configuredTestNamespace();
    return this.namespaces().includes(configured) ? configured : 'default';
  });

  readonly debugWorkspace = computed<Workspace | null>(() => {
    const id = this.debugWorkspaceId();
    const list = this.state.workspaces();
    return list.find((w) => w.id === id) ?? null;
  });

  readonly debugWorkspaceLayers = computed<LayerConfig[]>(() => {
    return this.debugWorkspace()?.layers ?? [];
  });

  constructor() {
    effect(() => {
      const selected = this.state.selectedWorkspace();
      const currentId = this.debugWorkspaceId();
      const all = this.state.workspaces();
      if (!currentId && selected) {
        this.debugWorkspaceId.set(selected.id);
      } else if (currentId && !all.some((w) => w.id === currentId)) {
        this.debugWorkspaceId.set(selected?.id ?? '');
        this.debugLayerId.set('');
      }
    });
  }

  ngOnInit(): void {
    void this.loadSSHHosts();
    void this.loadOverview();
  }

  private async loadSSHHosts(): Promise<void> {
    try {
      const res = await this.api.listSSHHosts();
      this.sshHosts.set(res.hosts ?? []);
    } catch {
      // optional
    }
  }

  toggleContextsTable(): void {
    this.showContextsTable.update((v) => !v);
  }

  async refreshAll(): Promise<void> {
    await this.loadOverview();
  }

  private isBadRequestError(err: unknown): boolean {
    return typeof err === 'object' && err !== null && (err as { status?: number }).status === 400;
  }

  async switchTransport(sshHostId: string): Promise<void> {
    const target = (sshHostId ?? '').trim();
    const seq = ++this.contextSeq;
    this.switchingTransport.set(true);
    this.podError.set('');
    this.workloadError.set('');
    this.closePodLogs();
    this.closeInspector();

    try {
      const res = await this.deepApi.setK8sTransport(target);
      if (seq !== this.contextSeq) return;
      this.selectedSSHHostId.set(res.sshHostId ?? '');
      if (res.overview) {
        this.overview.set(res.overview);
      }
      const ov = res.overview ?? this.overview();
      const label = target ? `SSH: ${ov?.sshHostName || target}` : 'Lokal (kubectl)';
      this.toast.success(`Kubernetes-Transport gewechselt: ${label}`);
      if (ov?.kubectlAvailable && (ov.currentContext || ov.contexts?.[0]?.name || ov.transport === 'ssh')) {
        const ctx = ov.currentContext || ov.contexts?.[0]?.name || '';
        await this.loadContextResources(ctx, seq);
      } else {
        this.selectedContext.set('');
        this.namespaces.set([]);
        this.pods.set([]);
        this.nodes.set([]);
        this.workloads.set(null);
        this.loadingResources.set(false);
      }
    } catch (err: unknown) {
      if (seq !== this.contextSeq) return;
      this.loadingResources.set(false);
      this.toast.error(extractError(err, 'SSH-Transport konnte nicht gewechselt werden.'));
    } finally {
      if (seq === this.contextSeq) {
        this.switchingTransport.set(false);
      }
    }
  }

  onTestNamespaceChange(value: string): void {
    this.testNamespace.set(value);
    const trimmed = value.trim().toLowerCase();
    if (trimmed) {
      this.newNamespaceName.set(trimmed);
    }
  }

  toggleCreateNamespace(): void {
    this.showCreateNamespace.update((v) => {
      const next = !v;
      if (next) {
        this.newNamespaceName.set(this.configuredTestNamespace());
      }
      return next;
    });
  }

  async createNamespace(): Promise<void> {
    const name = this.newNamespaceName().trim().toLowerCase();
    if (!name) return;
    this.creatingNamespace.set(true);
    try {
      const res = await this.deepApi.createK8sNamespace(name, { purpose: 'testing' });
      if (res.namespaces?.length) {
        this.namespaces.set(res.namespaces);
      } else if (!this.namespaces().includes(res.name)) {
        this.namespaces.update((list) => [...list, res.name].sort());
      }
      this.selectedNamespace.set(res.name);
      this.showCreateNamespace.set(false);
      this.toast.success(`Namespace „${res.name}“ bereit & ausgewählt.`);
      await this.refreshNamespaceData();
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Namespace „${name}“ konnte nicht angelegt werden.`));
    } finally {
      this.creatingNamespace.set(false);
    }
  }

  runConsolePreset(command: string): void {
    this.consoleCommand.set(command);
    void this.runConsoleCommand();
  }

  async runConsoleCommand(): Promise<void> {
    const cmd = this.consoleCommand().trim();
    if (!cmd) return;
    this.runningConsole.set(true);
    try {
      const ns = this.effectiveTestNamespace();
      const sshHostId = this.selectedSSHHostId().trim();
      const protectedNamespaces = this.protectedNamespacesList();
      const res = await firstValueFrom(
        this.http.post<K8sExecResult>('/api/k8s/exec', {
          command: cmd,
          ...(ns ? { namespace: ns } : {}),
          ...(sshHostId ? { sshHostId } : {}),
          ...(protectedNamespaces.length > 0 ? { protectedNamespaces } : {}),
        }),
      );
      this.consoleResult.set(res);
      this.consoleHistory.update((hist) => [cmd, ...hist.filter((c) => c !== cmd)].slice(0, 8));
      if (res.ok && /\b(create|delete|run|scale|apply|rollout)\b/i.test(cmd)) {
        void this.refreshNamespaceData();
      }
    } catch (err: unknown) {
      const msg = extractError(err, 'kubectl-Ausführung fehlgeschlagen.');
      this.consoleResult.set({
        command: cmd,
        transport: this.selectedSSHHostId() ? 'ssh' : 'local',
        sshHostId: this.selectedSSHHostId() || undefined,
        ok: false,
        output: '',
        error: msg,
        durationMs: 0,
      });
      this.toast.error(msg);
    } finally {
      this.runningConsole.set(false);
    }
  }

  onEscapeKey(): void {
    if (this.inspectorTarget()) {
      this.closeInspector();
    }
  }

  async loadOverview(): Promise<void> {
    const seq = ++this.contextSeq;
    this.loadingOverview.set(true);
    try {
      const ov = await this.api.getK8sOverview();
      if (seq !== this.contextSeq) return;
      this.overview.set(ov);
      this.selectedSSHHostId.set(ov.sshHostId ?? '');
      const targetCtx = ov.currentContext || ov.contexts?.[0]?.name || '';
      if (ov.kubectlAvailable && (targetCtx || ov.transport === 'ssh')) {
        await this.loadContextResources(targetCtx, seq);
      } else {
        this.selectedContext.set('');
        this.namespaces.set([]);
        this.pods.set([]);
        this.nodes.set([]);
        this.workloads.set(null);
        this.podError.set('');
        this.workloadError.set('');
        this.loadingResources.set(false);
      }
    } catch (err: unknown) {
      if (seq !== this.contextSeq) return;
      this.loadingResources.set(false);
      this.toast.error(extractError(err, 'Kubernetes-Übersicht konnte nicht geladen werden.'));
    } finally {
      if (seq === this.contextSeq) {
        this.loadingOverview.set(false);
      }
    }
  }

  async switchContext(ctxName: string): Promise<void> {
    const trimmed = (ctxName ?? '').trim();
    if (!trimmed) return;

    const seq = ++this.contextSeq;
    this.switchingContext.set(trimmed);
    this.podError.set('');
    this.workloadError.set('');
    this.closePodLogs();
    this.closeInspector();

    try {
      const res = await this.deepApi.switchContext(trimmed);
      if (seq !== this.contextSeq) return;

      const nextCtx = res.currentContext || res.context || trimmed;
      if (res.overview) {
        this.overview.set(res.overview);
      } else {
        try {
          const freshOv = await this.api.getK8sOverview();
          if (seq !== this.contextSeq) return;
          this.overview.set(freshOv);
        } catch {
          // keep current overview
        }
      }

      this.selectedNamespace.set('_all');
      this.toast.success(`Kubernetes-Kontext gewechselt: ${nextCtx}`);
      await this.loadContextResources(nextCtx, seq);
    } catch (err: unknown) {
      if (seq !== this.contextSeq) return;
      const msg = extractError(err, `Kontext-Wechsel zu „${trimmed}“ fehlgeschlagen.`);
      this.podError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.contextSeq) {
        this.switchingContext.set('');
      }
    }
  }

  private async loadContextResources(ctxName: string, seq: number): Promise<void> {
    this.selectedContext.set(ctxName);
    this.podError.set('');
    this.workloadError.set('');
    this.closePodLogs();
    this.closeInspector();
    this.loadingResources.set(true);

    try {
      const nsRes = await this.api.getK8sNamespaces(ctxName);
      if (seq !== this.contextSeq) return;
      const list = nsRes.namespaces ?? [];
      this.namespaces.set(list);
      const curNs = this.selectedNamespace();
      if (curNs !== '_all' && !list.includes(curNs)) {
        this.selectedNamespace.set('_all');
      }
    } catch (err: unknown) {
      if (seq !== this.contextSeq) return;
      this.namespaces.set([]);
      const msg = extractError(
        err,
        'Cluster oder Kontext nicht erreichbar — bitte Kontext oder SSH-Transport prüfen.',
      );
      this.podError.set(msg);
      if (this.isBadRequestError(err)) {
        this.pods.set([]);
        this.nodes.set([]);
        this.workloads.set(null);
        this.workloadError.set(msg);
        this.loadingResources.set(false);
        return;
      }
    }

    if (seq !== this.contextSeq) {
      this.loadingResources.set(false);
      return;
    }
    await this.refreshNamespaceData();
  }

  onViewChange(value: string): void {
    if (value === 'pods' || value === 'workloads' || value === 'nodes' || value === 'console') {
      this.activeView.set(value);
    }
  }

  onNamespaceChange(ns: string): void {
    this.selectedNamespace.set(ns);
    void this.refreshNamespaceData();
  }

  async refreshNamespaceData(): Promise<void> {
    const ctx = this.selectedContext();
    const isSSH = this.overview()?.transport === 'ssh';
    if (!ctx && !isSSH) {
      this.loadingResources.set(false);
      return;
    }

    const ns = this.selectedNamespace();
    const seq = ++this.nsDataSeq;
    const ctxEpoch = this.contextSeq;

    this.loadingResources.set(true);
    this.podError.set('');
    this.workloadError.set('');

    try {
      const [podsOutcome, workloadsOutcome, nodesOutcome] = await Promise.allSettled([
        this.api.getK8sPods(ctx, ns),
        this.deepApi.listWorkloads(ctx, ns),
        this.deepApi.listK8sNodes(ctx),
      ]);

      if (seq !== this.nsDataSeq || ctxEpoch !== this.contextSeq) return;

      if (nodesOutcome.status === 'fulfilled') {
        this.nodes.set(nodesOutcome.value.nodes ?? []);
      } else {
        this.nodes.set([]);
      }

      if (podsOutcome.status === 'fulfilled') {
        const list = (podsOutcome.value.pods ?? []) as DeepK8sPodInfo[];
        this.pods.set(list);
        const curPod = this.selectedPod();
        if (curPod) {
          const refreshed = list.find(
            (p) => p.name === curPod.name && p.namespace === curPod.namespace,
          );
          if (refreshed) {
            this.selectedPod.set(refreshed);
          }
        }
      } else {
        this.pods.set([]);
        this.podError.set(
          extractError(
            podsOutcome.reason,
            'Pods konnten nicht geladen werden — bitte Kontext oder SSH-Transport prüfen.',
          ),
        );
      }

      if (workloadsOutcome.status === 'fulfilled') {
        this.workloads.set(workloadsOutcome.value);
      } else {
        this.workloads.set({
          namespace: ns,
          deployments: [],
          services: [],
          ingresses: [],
        });
        this.workloadError.set(
          extractError(
            workloadsOutcome.reason,
            'Workloads konnten nicht geladen werden — bitte Kontext oder SSH-Transport prüfen.',
          ),
        );
      }
    } finally {
      if (seq === this.nsDataSeq) {
        this.loadingResources.set(false);
      }
    }
  }

  // --- Pod Logs & Pod Actions ---

  selectPodForLogs(pod: DeepK8sPodInfo): void {
    const switchingPod = !this.isSamePod(this.selectedPod(), pod);
    this.selectedPod.set(pod);
    if (switchingPod) {
      this.selectedContainer.set('');
      this.logPrevious.set(false);
    }
    void this.loadPodLogs(pod);
  }

  async loadPodLogs(pod: DeepK8sPodInfo): Promise<void> {
    const ctx = this.selectedContext();
    const seq = ++this.logsSeq;
    const ctxEpoch = this.contextSeq;
    this.selectedPod.set(pod);
    this.loadingLogs.set(true);
    this.logError.set('');

    try {
      const diag = await this.deepApi.getPodLogsOptions(pod.namespace, pod.name, {
        context: ctx,
        container: this.selectedContainer() || undefined,
        previous: this.logPrevious(),
        tail: this.logTail(),
      });
      if (seq !== this.logsSeq || ctxEpoch !== this.contextSeq) return;
      this.podLogs.set(diag);
    } catch (err: unknown) {
      if (seq !== this.logsSeq || ctxEpoch !== this.contextSeq) return;
      this.podLogs.set(null);
      const msg = extractError(err, 'Pod-Logs konnten nicht geladen werden.');
      this.logError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.logsSeq && ctxEpoch === this.contextSeq) {
        this.loadingLogs.set(false);
      }
    }
  }

  onContainerChange(container: string): void {
    this.selectedContainer.set((container ?? '').trim());
    const pod = this.selectedPod();
    if (pod) {
      void this.loadPodLogs(pod);
    }
  }

  onPreviousChange(previous: boolean): void {
    this.logPrevious.set(Boolean(previous));
    const pod = this.selectedPod();
    if (pod) {
      void this.loadPodLogs(pod);
    }
  }

  onTailChange(tail: number): void {
    this.logTail.set(Number(tail) || 150);
    const pod = this.selectedPod();
    if (pod) {
      void this.loadPodLogs(pod);
    }
  }

  async deletePod(pod: DeepK8sPodInfo): Promise<void> {
    const key = this.podKey(pod);
    if (this.deletingPodKey()) return;
    if (
      !(await this.confirmK8sAction(
        `Pod „${pod.name}“ löschen?`,
        `Pod „${pod.namespace}/${pod.name}“ wird gelöscht. Gehört er zu einem Controller, startet dieser ihn neu.`,
        'Pod löschen',
      ))
    ) {
      return;
    }

    this.deletingPodKey.set(key);
    try {
      await this.deepApi.deletePod(pod.namespace, pod.name, this.selectedContext());
      this.toast.success(
        `Pod „${pod.namespace}/${pod.name}“ gelöscht — Controller startet ihn neu.`,
      );
      if (this.isSamePod(this.selectedPod(), pod)) {
        this.closePodLogs();
      }
      await this.refreshNamespaceData();
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Pod „${pod.name}“ konnte nicht gelöscht werden.`),
      );
    } finally {
      this.deletingPodKey.set('');
    }
  }

  // --- Deployment Rollout Restart & Scale ---

  async rolloutRestart(dep: K8sDeploymentInfo): Promise<void> {
    const key = this.resourceKey(dep.namespace, dep.name);
    if (this.restartingDepKey()) return;
    if (
      !(await this.confirmK8sAction(
        `Rollout Restart für „${dep.name}“?`,
        `Alle Pods von Deployment „${dep.namespace}/${dep.name}“ werden schrittweise neu gestartet.`,
        'Neu starten',
        false,
      ))
    ) {
      return;
    }

    this.restartingDepKey.set(key);
    try {
      await this.deepApi.rolloutRestart(dep.namespace, dep.name, this.selectedContext());
      this.toast.success(`Rollout Restart für Deployment „${dep.namespace}/${dep.name}“ ausgelöst.`);
      await this.refreshNamespaceData();
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Rollout Restart für „${dep.name}“ fehlgeschlagen.`),
      );
    } finally {
      this.restartingDepKey.set('');
    }
  }

  async scaleDeployment(dep: K8sDeploymentInfo, targetReplicas: number): Promise<void> {
    const replicas = Math.max(0, Math.floor(targetReplicas));
    const key = this.resourceKey(dep.namespace, dep.name);
    if (this.scalingDepKey()) return;
    if (
      replicas === 0 &&
      !(await this.confirmK8sAction(
        `Deployment „${dep.name}“ auf 0 skalieren?`,
        `Deployment „${dep.namespace}/${dep.name}“ wird auf 0 Replicas skaliert — alle Pods werden beendet und der Dienst ist nicht mehr erreichbar.`,
        'Auf 0 skalieren',
      ))
    ) {
      return;
    }

    this.scalingDepKey.set(key);
    try {
      await this.deepApi.scaleDeployment(dep.namespace, dep.name, replicas, this.selectedContext());
      this.toast.success(
        `Deployment „${dep.namespace}/${dep.name}“ auf ${replicas} Replica(s) skaliert.`,
      );
      await this.refreshNamespaceData();
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Skalierung für „${dep.name}“ fehlgeschlagen.`),
      );
    } finally {
      this.scalingDepKey.set('');
    }
  }

  private confirmK8sAction(
    title: string,
    body: string,
    confirmLabel: string,
    danger = true,
  ): Promise<boolean> {
    const ctx = this.selectedContext() || 'Standard-Kontext';
    return firstValueFrom(
      this.dialog.confirm({
        title,
        body: `${body} Kontext: „${ctx}“.`,
        confirmLabel,
        cancelLabel: 'Abbrechen',
        danger,
      }),
    );
  }

  // --- Describe / YAML Inspector Drawer ---

  openInspector(
    kind: K8sResourceKind,
    namespace: string,
    name: string,
    mode: K8sInspectorMode = 'describe',
  ): void {
    this.inspectorTarget.set({ kind, namespace, name });
    this.inspectorMode.set(mode);
    void this.loadInspectorContent();
  }

  onInspectorModeChange(mode: string): void {
    if (mode === 'describe' || mode === 'yaml') {
      this.inspectorMode.set(mode);
      void this.loadInspectorContent();
    }
  }

  async loadInspectorContent(): Promise<void> {
    const target = this.inspectorTarget();
    if (!target) return;

    const seq = ++this.inspectorSeq;
    const ctx = this.selectedContext();
    const mode = this.inspectorMode();

    this.inspectorLoading.set(true);
    this.inspectorError.set('');
    this.inspectorContent.set('');

    try {
      if (mode === 'yaml') {
        const res = await this.deepApi.getResourceYAML(
          target.kind,
          target.namespace,
          target.name,
          ctx,
        );
        if (seq !== this.inspectorSeq) return;
        this.inspectorContent.set(res.yaml || res.output || '');
      } else {
        const res = await this.deepApi.describeResource(
          target.kind,
          target.namespace,
          target.name,
          ctx,
        );
        if (seq !== this.inspectorSeq) return;
        this.inspectorContent.set(res.describe || res.output || '');
      }
    } catch (err: unknown) {
      if (seq !== this.inspectorSeq) return;
      this.inspectorError.set(
        extractError(err, `${mode === 'yaml' ? 'YAML' : 'Describe'} konnte nicht geladen werden.`),
      );
    } finally {
      if (seq === this.inspectorSeq) {
        this.inspectorLoading.set(false);
      }
    }
  }

  closeInspector(): void {
    this.inspectorSeq += 1;
    this.inspectorTarget.set(null);
    this.inspectorLoading.set(false);
    this.inspectorContent.set('');
    this.inspectorError.set('');
  }

  async copyInspectorContent(): Promise<void> {
    const text = this.inspectorContent();
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      this.toast.success(
        `${this.inspectorMode() === 'yaml' ? 'YAML' : 'Describe-Ausgabe'} in die Zwischenablage kopiert.`,
      );
    } catch {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  // --- AI Debug & Helpers ---

  onDebugWorkspaceChange(wsId: string): void {
    this.debugWorkspaceId.set(wsId);
    this.debugLayerId.set('');
  }

  closePodLogs(): void {
    this.logsSeq += 1;
    this.selectedPod.set(null);
    this.selectedContainer.set('');
    this.logPrevious.set(false);
    this.podLogs.set(null);
    this.logError.set('');
    this.loadingLogs.set(false);
  }

  async debugSelectedPod(): Promise<void> {
    const pod = this.selectedPod();
    const wsId = this.debugWorkspaceId();
    if (!pod || !wsId) {
      this.toast.error('Bitte einen Pod und einen Ziel-Workspace auswählen.');
      return;
    }

    this.startingDebug.set(true);
    try {
      await this.api.debugK8sPod({
        context: this.selectedContext(),
        namespace: pod.namespace,
        pod: pod.name,
        workspaceId: wsId,
        layerId: this.debugLayerId() || undefined,
        tail: this.logTail(),
      });
      this.state.selectWorkspace(wsId);
      await this.state.refreshWorkspaces();
      this.toast.success(`KI-Debugging für Pod „${pod.name}“ gestartet.`);
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'KI-Debugging konnte nicht gestartet werden.'));
    } finally {
      this.startingDebug.set(false);
    }
  }

  podKey(pod: DeepK8sPodInfo): string {
    return `${pod.namespace}/${pod.name}`;
  }

  resourceKey(namespace: string, name: string): string {
    return `${namespace}/${name}`;
  }

  isSamePod(a: DeepK8sPodInfo | null, b: DeepK8sPodInfo): boolean {
    return !!a && a.namespace === b.namespace && a.name === b.name;
  }

  resourceKindLabel(kind: K8sResourceKind): string {
    switch (kind) {
      case 'pod':
        return 'Pod';
      case 'deployment':
        return 'Deployment';
      case 'service':
        return 'Service';
      case 'ingress':
        return 'Ingress';
    }
  }

  deploymentStatus(dep: K8sDeploymentInfo): ZBadgeStatus {
    if (dep.desired === 0) return 'neutral';
    if (dep.ready >= dep.desired) return 'success';
    if (dep.ready > 0) return 'warning';
    return 'danger';
  }

  podPhaseStatus(phase: string): ZBadgeStatus {
    const raw = (phase ?? '').trim();
    const lower = raw.toLowerCase();
    if (!raw) return 'neutral';

    if (lower === 'running' || lower === 'succeeded' || lower === 'completed') {
      return 'success';
    }

    if (
      lower.includes('crashloopbackoff') ||
      lower.includes('oomkilled') ||
      lower.includes('imagepullbackoff') ||
      lower.includes('errimagepull') ||
      lower.includes('createcontainerconfigerror') ||
      lower.includes('createcontainererror') ||
      lower.includes('invalidimagename') ||
      lower.includes('runcontainererror') ||
      lower.includes('exitcode') ||
      lower.includes('error') ||
      lower.includes('failed') ||
      lower.includes('evicted') ||
      lower.includes('nodelost') ||
      lower === 'unknown'
    ) {
      return 'danger';
    }

    if (
      lower === 'pending' ||
      lower === 'terminating' ||
      lower.includes('creating') ||
      lower.includes('initializing') ||
      lower.startsWith('init:')
    ) {
      return 'warning';
    }

    return 'danger';
  }
}
