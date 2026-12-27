import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZEmptyState,
  ZIcon,
  ZNum,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import type { GraphHistoryPoint, GraphHistoryReport } from '../../core/models';
import {
  clampPercent,
  formatInt,
  formatRatioPercent,
  formatTimestamp,
  healthBadgeStatus,
  shortPath,
} from './graph-ui.util';
import {
  deltaStatus,
  formatSigned,
  shortSha,
  trendAlertStatus,
  trendIcon,
  trendLabel,
} from './graph-v3-studio.util';

@Component({
  selector: 'app-graph-v3-history-panel',
  standalone: true,
  imports: [
    ZAlert,
    ZBadge,
    ZButton,
    ZEmptyState,
    ZIcon,
    ZNum,
    ZPanel,
    ZPanelActions,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-v3-history-panel.component.html',
  styleUrl: './graph-v3-history-panel.component.css',
})
export class GraphV3HistoryPanelComponent {
  readonly historyReport = input<GraphHistoryReport | null>(null);
  readonly loadingHistory = input<boolean>(false);
  readonly historyError = input<string>('');
  readonly historyChronological = input<readonly GraphHistoryPoint[]>([]);
  readonly historyNewestFirst = input<readonly GraphHistoryPoint[]>([]);
  readonly selectedCheckpointTs = input<string>('');

  readonly selectCheckpoint = output<GraphHistoryPoint>();
  readonly highlightNewHubs = output<string[]>();
  readonly inspectNode = output<string>();

  readonly clampPercent = clampPercent;
  readonly formatInt = formatInt;
  readonly formatRatioPercent = formatRatioPercent;
  readonly formatTimestamp = formatTimestamp;
  readonly healthBadgeStatus = healthBadgeStatus;
  readonly shortPath = shortPath;
  readonly deltaStatus = deltaStatus;
  readonly formatSigned = formatSigned;
  readonly shortSha = shortSha;
  readonly trendAlertStatus = trendAlertStatus;
  readonly trendIcon = trendIcon;
  readonly trendLabel = trendLabel;

  checkpointAriaLabel(pt: GraphHistoryPoint): string {
    return `${formatTimestamp(pt.timestamp)}, Commit ${shortSha(pt.headSha)}, Score ${pt.healthScore} von 100, ${formatInt(pt.cycleCount)} Zyklen`;
  }
}
