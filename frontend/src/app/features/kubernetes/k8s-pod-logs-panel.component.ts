import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZField,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZSelect,
} from 'zenit-ui';
import type { DeepK8sPodInfo, DeepK8sPodLogs } from '../../core/devops-deep-api.service';
import type { LayerConfig, Workspace } from '../../core/models';
import { K8sInspectorOpenEvent, podKey, podPhaseStatus } from './kubernetes-ui.util';

@Component({
  selector: 'app-k8s-pod-logs-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZField,
    ZIcon,
    ZPanel,
    ZPanelActions,
    ZSelect,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './k8s-pod-logs-panel.component.html',
  styleUrl: './k8s-pod-logs-panel.component.css',
})
export class K8sPodLogsPanelComponent {
  readonly pod = input.required<DeepK8sPodInfo>();
  readonly selectedContainer = input.required<string>();
  readonly logTail = input.required<number>();
  readonly logPrevious = input.required<boolean>();
  readonly loadingLogs = input.required<boolean>();
  readonly logError = input.required<string>();
  readonly podLogs = input<DeepK8sPodLogs | null>(null);
  readonly deletingPodKey = input.required<string>();
  readonly workspaces = input.required<Workspace[]>();
  readonly debugWorkspaceId = input.required<string>();
  readonly debugLayerId = input.required<string>();
  readonly debugWorkspaceLayers = input.required<LayerConfig[]>();
  readonly startingDebug = input.required<boolean>();

  readonly inspect = output<K8sInspectorOpenEvent>();
  readonly deletePod = output<DeepK8sPodInfo>();
  readonly refreshLogs = output<DeepK8sPodInfo>();
  readonly close = output<void>();
  readonly containerChange = output<string>();
  readonly tailChange = output<number>();
  readonly previousChange = output<boolean>();
  readonly debugWorkspaceChange = output<string>();
  readonly debugLayerChange = output<string>();
  readonly debugPod = output<void>();

  readonly podKey = podKey;
  readonly podPhaseStatus = podPhaseStatus;

  inspectPod(mode: 'describe' | 'yaml'): void {
    const activePod = this.pod();
    this.inspect.emit({
      kind: 'pod',
      namespace: activePod.namespace,
      name: activePod.name,
      mode,
    });
  }

  onTailSelect(value: number | string): void {
    this.tailChange.emit(Number(value) || 150);
  }
}
