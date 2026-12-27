import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { ZBadge, ZButton, ZIcon, ZNum, ZTable, ZTableContainer } from 'zenit-ui';
import type { DeepK8sPodInfo } from '../../core/devops-deep-api.service';
import {
  K8sInspectorOpenEvent,
  isSamePod,
  podKey,
  podPhaseStatus,
} from './kubernetes-ui.util';

@Component({
  selector: 'app-k8s-pods-tab',
  standalone: true,
  imports: [ZBadge, ZButton, ZIcon, ZNum, ZTable, ZTableContainer],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './k8s-pods-tab.component.html',
  styleUrl: './k8s-pods-tab.component.css',
})
export class K8sPodsTabComponent {
  readonly pods = input.required<DeepK8sPodInfo[]>();
  readonly loadingResources = input.required<boolean>();
  readonly podError = input.required<string>();
  readonly loadingLogs = input.required<boolean>();
  readonly selectedPod = input<DeepK8sPodInfo | null>(null);
  readonly deletingPodKey = input.required<string>();

  readonly viewLogs = output<DeepK8sPodInfo>();
  readonly inspect = output<K8sInspectorOpenEvent>();
  readonly deletePod = output<DeepK8sPodInfo>();

  readonly podKey = podKey;
  readonly isSamePod = isSamePod;
  readonly podPhaseStatus = podPhaseStatus;

  inspectPod(pod: DeepK8sPodInfo, mode: 'describe' | 'yaml'): void {
    this.inspect.emit({
      kind: 'pod',
      namespace: pod.namespace,
      name: pod.name,
      mode,
    });
  }
}
