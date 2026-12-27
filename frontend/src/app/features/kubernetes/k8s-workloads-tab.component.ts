import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { ZAlert, ZBadge, ZButton, ZIcon, ZNum, ZTable, ZTableContainer } from 'zenit-ui';
import type {
  K8sDeploymentInfo,
  K8sIngressInfo,
  K8sServiceInfo,
} from '../../core/devops-deep-api.service';
import {
  K8sInspectorOpenEvent,
  K8sResourceKind,
  K8sScaleDeploymentEvent,
  deploymentStatus,
  resourceKey,
} from './kubernetes-ui.util';

@Component({
  selector: 'app-k8s-workloads-tab',
  standalone: true,
  imports: [ZAlert, ZBadge, ZButton, ZIcon, ZNum, ZTable, ZTableContainer],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './k8s-workloads-tab.component.html',
  styleUrl: './k8s-workloads-tab.component.css',
})
export class K8sWorkloadsTabComponent {
  readonly deployments = input.required<K8sDeploymentInfo[]>();
  readonly services = input.required<K8sServiceInfo[]>();
  readonly ingresses = input.required<K8sIngressInfo[]>();
  readonly loadingResources = input.required<boolean>();
  readonly workloadError = input.required<string>();
  readonly scalingDepKey = input.required<string>();
  readonly restartingDepKey = input.required<string>();

  readonly scale = output<K8sScaleDeploymentEvent>();
  readonly rolloutRestart = output<K8sDeploymentInfo>();
  readonly inspect = output<K8sInspectorOpenEvent>();

  readonly resourceKey = resourceKey;
  readonly deploymentStatus = deploymentStatus;

  inspectResource(
    kind: K8sResourceKind,
    namespace: string,
    name: string,
    mode: 'describe' | 'yaml',
  ): void {
    this.inspect.emit({ kind, namespace, name, mode });
  }
}
