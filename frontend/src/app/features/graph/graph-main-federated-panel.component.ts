import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZIcon,
  ZMetric,
  ZMetrics,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import type { FederatedGraphSummary } from '../../core/models';
import { formatInt, shortPath } from './graph-ui.util';

@Component({
  selector: 'app-graph-main-federated-panel',
  standalone: true,
  imports: [ZPanel, ZPanelActions, ZButton, ZBadge, ZAlert, ZMetrics, ZMetric, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-main-federated-panel.component.html',
  styleUrl: './graph-main-federated-panel.component.css',
})
export class GraphMainFederatedPanelComponent {
  readonly federatedGraph = input<FederatedGraphSummary | null>(null);
  readonly loading = input<boolean>(false);
  readonly error = input<string>('');
  readonly useUnifiedCanvas = input<boolean>(false);
  readonly selectedLayer = input<string>('');

  readonly toggleUnifiedCanvas = output<void>();
  readonly refresh = output<void>();
  readonly closePanel = output<void>();
  readonly focusLayer = output<string>();

  readonly formatNumber = formatInt;
  readonly shortNodeId = shortPath;

  crossLinkKey(
    link: FederatedGraphSummary['crossLayerLinks'][number],
    idx: number,
  ): string {
    return `${link.fromLayer}:${link.fromNode}->${link.toLayer}:${link.toNode}:${link.relation}:${idx}`;
  }
}
