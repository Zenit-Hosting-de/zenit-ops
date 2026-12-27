import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZEmptyState,
  ZIcon,
  ZMetric,
  ZMetrics,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import type {
  GraphCommunity,
  GraphCommunityReport,
  GraphNode,
  MisplacedFile,
} from '../../core/models';
import {
  clampPercent,
  formatDecimal3,
  formatInt,
  formatRatioPercent,
  modularityQualityLabel,
  shortPath,
} from './graph-ui.util';
import { modularityBadgeStatus, ratioAsPercent } from './graph-v3-studio.util';

@Component({
  selector: 'app-graph-v3-communities-panel',
  standalone: true,
  imports: [
    ZAlert,
    ZBadge,
    ZButton,
    ZEmptyState,
    ZIcon,
    ZMetric,
    ZMetrics,
    ZPanel,
    ZPanelActions,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-v3-communities-panel.component.html',
  styleUrl: './graph-v3-communities-panel.component.css',
})
export class GraphV3CommunitiesPanelComponent {
  readonly communityReport = input<GraphCommunityReport | null>(null);
  readonly loadingCommunities = input<boolean>(false);
  readonly communityError = input<string>('');

  readonly clearHighlights = output<void>();
  readonly highlightCommunity = output<GraphCommunity>();
  readonly highlightMisplaced = output<MisplacedFile>();
  readonly highlightBridgeNodes = output<GraphNode[]>();
  readonly inspectNode = output<string>();

  readonly clampPercent = clampPercent;
  readonly formatDecimal3 = formatDecimal3;
  readonly formatInt = formatInt;
  readonly formatRatioPercent = formatRatioPercent;
  readonly modularityBadgeStatus = modularityBadgeStatus;
  readonly modularityQualityLabel = modularityQualityLabel;
  readonly ratioAsPercent = ratioAsPercent;
  readonly shortPath = shortPath;
}
