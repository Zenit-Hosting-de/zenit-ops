import { ChangeDetectionStrategy, Component, OnInit, computed, effect, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZField,
  ZIcon,
  ZNum,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { K8sOverview, K8sPodInfo, K8sPodLogs, LayerConfig, Workspace } from '../../core/models';

@Component({
  selector: 'app-kubernetes',
  imports: [
    FormsModule,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZSelect,
    ZTableContainer,
    ZTable,
    ZNum,
    ZAlert,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <z-page-header
      title="Kubernetes (Read-Only)"
      sub="Automatische Erkennung von ~/.kube/config Kontexten, Clustern, Namespaces, Pod-Logs, Events und KI-Debugging via kubectl"
    >
      <button zBtn="secondary" size="sm" (click)="loadOverview()">Neu erkennen</button>
    </z-page-header>

    @if (overview(); as ov) {
      <z-panel title="Kubeconfig & kubectl Status">
        <div class="z-cluster">
          <span class="caption z-muted z-mono">{{ ov.kubeconfigPath }}</span>
          @if (ov.kubeconfigFound) {
            <z-badge status="success" [dot]="true">kubeconfig erkannt</z-badge>
          } @else {
            <z-badge status="warning" [dot]="true">keine kubeconfig gefunden</z-badge>
          }
          @if (ov.kubectlAvailable) {
            <z-badge status="success" [dot]="true">kubectl verfügbar</z-badge>
            @if (ov.kubectlVersion) {
              <span class="caption z-subtle z-mono">{{ ov.kubectlVersion }}</span>
            }
          } @else {
            <z-badge status="neutral" [dot]="true">kubectl nicht im PATH</z-badge>
          }
        </div>
      </z-panel>

      @if (ov.error) {
        <z-alert status="danger" title="Fehler beim Lesen der kubeconfig">
          {{ ov.error }}
        </z-alert>
      }

      <z-panel title="Verfügbare Cluster & Kontexte">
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
                      @if (ctx.current) {
                        <z-badge status="info" [dot]="true">Aktiv</z-badge>
                      } @else {
                        <z-badge status="neutral">Bereit</z-badge>
                      }
                    </td>
                    <td>
                      <button
                        zBtn="secondary"
                        size="sm"
                        [disabled]="!ov.kubectlAvailable"
                        (click)="selectContext(ctx.name)"
                      >
                        Pods laden
                      </button>
                    </td>
                  </tr>
                }
              }
            </tbody>
          </table>
        </z-table-container>
      </z-panel>

      @if (ov.kubectlAvailable && selectedContext()) {
        <z-panel [title]="'Pods — Kontext ' + selectedContext()">
          <button zBtn="secondary" size="sm" zPanelActions (click)="loadPods()">Pods aktualisieren</button>
          <div class="z-stack">
            <div class="ops-form-row">
              <z-field label="Namespace" for="k8s-ns">
                <z-select>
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

            @if (podError()) {
              <z-alert status="warning" title="kubectl Abfrage fehlgeschlagen">
                {{ podError() }}
              </z-alert>
            }

            <z-table-container ariaLabel="Kubernetes Pods">
              <table zTable>
                <thead>
                  <tr>
                    <th>Pod</th>
                    <th>Namespace</th>
                    <th>Phase</th>
                    <th zNum>Ready</th>
                    <th zNum>Restarts</th>
                    <th>Node</th>
                    <th>Aktionen</th>
                  </tr>
                </thead>
                <tbody>
                  @if (pods().length === 0) {
                    <tr>
                      <td colspan="7" class="z-muted">Keine Pods gefunden.</td>
                    </tr>
                  } @else {
                    @for (pod of pods(); track pod.namespace + '/' + pod.name) {
                      <tr>
                        <td class="z-mono">{{ pod.name }}</td>
                        <td class="z-mono">{{ pod.namespace }}</td>
                        <td>
                          <z-badge [status]="podPhaseStatus(pod.phase)" [dot]="true">{{ pod.phase }}</z-badge>
                        </td>
                        <td zNum>{{ pod.ready }}</td>
                        <td zNum>{{ pod.restarts }}</td>
                        <td class="z-mono caption">{{ pod.node || '—' }}</td>
                        <td>
                          <button
                            zBtn="secondary"
                            size="sm"
                            [loading]="loadingLogs() && selectedPod()?.name === pod.name && selectedPod()?.namespace === pod.namespace"
                            (click)="loadPodLogs(pod)"
                          >
                            Logs
                          </button>
                        </td>
                      </tr>
                    }
                  }
                </tbody>
              </table>
            </z-table-container>
          </div>
        </z-panel>
      }

      @if (selectedPod(); as pod) {
        <z-panel [title]="'Pod-Logs & Events — ' + pod.namespace + '/' + pod.name">
          <div class="z-cluster" zPanelActions>
            <button zBtn="secondary" size="sm" [loading]="loadingLogs()" (click)="loadPodLogs(pod)">
              Logs aktualisieren
            </button>
            <button zBtn="ghost" size="sm" (click)="closePodLogs()">Schließen</button>
          </div>

          <div class="z-stack">
            <div class="ops-form-row">
              <z-field label="Zeilen (Tail)" for="k8s-tail">
                <z-select>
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
                <z-select>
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
                  <z-select>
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

              <div>
                <button
                  zBtn="primary"
                  [loading]="startingDebug()"
                  [disabled]="!debugWorkspaceId()"
                  (click)="debugSelectedPod()"
                >
                  <z-icon name="bug_report" size="sm" />
                  Mit KI debuggen
                </button>
              </div>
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
                  <div class="caption z-muted">Container-Logs (letzte {{ logTail() }} Zeilen)</div>
                  <pre class="ops-code-box mono-sm">{{ diag.logs || 'Keine Log-Ausgabe vorhanden.' }}</pre>
                </div>
              </div>
            }
          </div>
        </z-panel>
      }
    }
  `,
})
export class KubernetesComponent implements OnInit {
  private readonly api = inject(ApiService);
  readonly state = inject(WorkstationStateService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  readonly overview = signal<K8sOverview | null>(null);
  readonly selectedContext = signal<string>('');
  readonly namespaces = signal<string[]>([]);
  readonly selectedNamespace = signal<string>('_all');
  readonly pods = signal<K8sPodInfo[]>([]);
  readonly podError = signal<string>('');

  readonly selectedPod = signal<K8sPodInfo | null>(null);
  readonly podLogs = signal<K8sPodLogs | null>(null);
  readonly logTail = signal<number>(150);
  readonly loadingLogs = signal<boolean>(false);
  readonly logError = signal<string>('');

  readonly debugWorkspaceId = signal<string>('');
  readonly debugLayerId = signal<string>('');
  readonly startingDebug = signal<boolean>(false);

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
    void this.loadOverview();
  }

  async loadOverview(): Promise<void> {
    try {
      const ov = await this.api.getK8sOverview();
      this.overview.set(ov);
      if (ov.kubectlAvailable && ov.currentContext) {
        await this.selectContext(ov.currentContext);
      }
    } catch {
      this.toast.error('Kubernetes-Übersicht konnte nicht geladen werden.');
    }
  }

  async selectContext(ctxName: string): Promise<void> {
    this.selectedContext.set(ctxName);
    this.podError.set('');
    this.closePodLogs();
    try {
      const nsRes = await this.api.getK8sNamespaces(ctxName);
      this.namespaces.set(nsRes.namespaces ?? []);
    } catch (err: unknown) {
      this.namespaces.set([]);
      this.podError.set((err as { error?: { error?: string } })?.error?.error ?? 'Namespaces nicht erreichbar.');
    }
    await this.loadPods();
  }

  onNamespaceChange(ns: string): void {
    this.selectedNamespace.set(ns);
    void this.loadPods();
  }

  async loadPods(): Promise<void> {
    const ctx = this.selectedContext();
    if (!ctx) return;
    this.podError.set('');
    try {
      const res = await this.api.getK8sPods(ctx, this.selectedNamespace());
      this.pods.set(res.pods ?? []);
    } catch (err: unknown) {
      this.pods.set([]);
      this.podError.set((err as { error?: { error?: string } })?.error?.error ?? 'Pods konnten nicht geladen werden.');
    }
  }

  async loadPodLogs(pod: K8sPodInfo): Promise<void> {
    const ctx = this.selectedContext();
    this.selectedPod.set(pod);
    this.loadingLogs.set(true);
    this.logError.set('');
    try {
      const diag = await this.api.getK8sPodLogs(ctx, pod.namespace, pod.name, this.logTail());
      this.podLogs.set(diag);
    } catch (err: unknown) {
      this.podLogs.set(null);
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Pod-Logs konnten nicht geladen werden.';
      this.logError.set(msg);
      this.toast.error(msg);
    } finally {
      this.loadingLogs.set(false);
    }
  }

  onTailChange(tail: number): void {
    this.logTail.set(Number(tail) || 150);
    const pod = this.selectedPod();
    if (pod) {
      void this.loadPodLogs(pod);
    }
  }

  onDebugWorkspaceChange(wsId: string): void {
    this.debugWorkspaceId.set(wsId);
    this.debugLayerId.set('');
  }

  closePodLogs(): void {
    this.selectedPod.set(null);
    this.podLogs.set(null);
    this.logError.set('');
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
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'KI-Debugging konnte nicht gestartet werden.';
      this.toast.error(msg);
    } finally {
      this.startingDebug.set(false);
    }
  }

  podPhaseStatus(phase: string): ZBadgeStatus {
    switch (phase) {
      case 'Running':
      case 'Succeeded':
        return 'success';
      case 'Pending':
        return 'warning';
      default:
        return 'danger';
    }
  }
}
