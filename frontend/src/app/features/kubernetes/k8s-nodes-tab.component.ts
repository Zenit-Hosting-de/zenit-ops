import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { ZBadge, ZTable, ZTableContainer } from 'zenit-ui';
import type { K8sNodeInfo } from '../../core/devops-deep-api.service';

@Component({
  selector: 'app-k8s-nodes-tab',
  standalone: true,
  imports: [ZBadge, ZTable, ZTableContainer],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './k8s-nodes-tab.component.html',
  styleUrl: './k8s-nodes-tab.component.css',
})
export class K8sNodesTabComponent {
  readonly nodes = input.required<K8sNodeInfo[]>();
  readonly loadingResources = input.required<boolean>();
  readonly podError = input.required<string>();
}
