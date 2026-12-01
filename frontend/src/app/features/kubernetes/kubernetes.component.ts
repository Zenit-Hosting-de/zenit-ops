import { ChangeDetectionStrategy, Component, OnInit, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZField,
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
import { K8sOverview, K8sPodInfo } from '../../core/models';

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
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <z-page-header
      title="Kubernetes (Read-Only)"
      sub="Automatische Erkennung von ~/.kube/config Kontexten, Clustern, Namespaces und Pod-Status via kubectl"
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
                  </tr>
                </thead>
                <tbody>
                  @if (pods().length === 0) {
                    <tr>
                      <td colspan="6" class="z-muted">Keine Pods gefunden.</td>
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
                      </tr>
                    }
                  }
                </tbody>
              </table>
            </z-table-container>
          </div>
        </z-panel>
      }
    }
  `,
})
export class KubernetesComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  readonly overview = signal<K8sOverview | null>(null);
  readonly selectedContext = signal<string>('');
  readonly namespaces = signal<string[]>([]);
  readonly selectedNamespace = signal<string>('_all');
  readonly pods = signal<K8sPodInfo[]>([]);
  readonly podError = signal<string>('');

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
