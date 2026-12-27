import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZEmptyState,
  ZIcon,
  ZMetric,
  ZMetrics,
  ZNum,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import type { BackgroundAlert, BackgroundIntelReport } from '../../core/models';
import {
  clampPercent,
  formatDecimal3,
  formatInt,
  formatTimestamp,
  modularityQualityLabel,
  severityBadgeStatus,
  severityLabel,
  shortPath,
} from './graph-ui.util';
import { alertCategoryLabel } from './graph-v4-intel.util';

@Component({
  selector: 'app-graph-v4-bg-intel-panel',
  standalone: true,
  imports: [
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZAlert,
    ZEmptyState,
    ZMetrics,
    ZMetric,
    ZIcon,
    ZTableContainer,
    ZTable,
    ZNum,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-v4-bg-intel-panel.component.html',
  styleUrl: './graph-v4-bg-intel-panel.component.css',
})
export class GraphV4BgIntelPanelComponent {
  readonly loadingIntel = input.required<boolean>();
  readonly intelError = input.required<string>();
  readonly bgIntelReport = input<BackgroundIntelReport | null>(null);

  readonly deepSweepRequested = output<void>();
  readonly highlightAlertRequested = output<BackgroundAlert>();
  readonly highlightHotspotsRequested = output<BackgroundIntelReport>();
  readonly inspectNode = output<string>();

  readonly formatInt = formatInt;
  readonly formatDecimal3 = formatDecimal3;
  readonly formatTimestamp = formatTimestamp;
  readonly shortPath = shortPath;
  readonly clampPercent = clampPercent;
  readonly modularityQualityLabel = modularityQualityLabel;
  readonly severityBadgeStatus = severityBadgeStatus;
  readonly severityLabel = severityLabel;
  readonly alertCategoryLabel = alertCategoryLabel;
}
