import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { ZAlert, ZBadge, ZButton, ZPanel, ZPanelActions } from 'zenit-ui';
import type { ZBadgeStatus } from 'zenit-ui';
import type { GraphEdge, GraphNodeExplain } from '../../core/models';
import { formatFileLine, shortPath } from './graph-ui.util';

@Component({
  selector: 'app-graph-main-node-inspector',
  standalone: true,
  imports: [ZPanel, ZPanelActions, ZButton, ZBadge, ZAlert],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-main-node-inspector.component.html',
  styleUrl: './graph-main-node-inspector.component.css',
})
export class GraphMainNodeInspectorComponent {
  readonly loading = input<boolean>(false);
  readonly explainedNode = input<GraphNodeExplain | null>(null);
  readonly error = input<string>('');

  readonly setPathFrom = output<string>();
  readonly setPathTo = output<string>();
  readonly inspectNode = output<string>();
  readonly closePanel = output<void>();

  readonly shortNodeId = shortPath;
  readonly formatFileLine = formatFileLine;

  edgeKey(edge: GraphEdge, idx: number): string {
    return `${edge.from}-${edge.to}-${edge.relation}-${idx}`;
  }

  confidenceBadgeStatus(conf: GraphEdge['confidence']): ZBadgeStatus {
    return conf === 'EXTRACTED' ? 'success' : 'warning';
  }
}
