import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZNum,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import type { GraphImpactReport, GraphNode } from '../../core/models';
import {
  formatInt,
  formatPercent,
  riskAlertStatus,
  riskBadgeStatus,
  riskLabel,
  shortPath,
} from './graph-ui.util';
import {
  MAX_HOPS_OPTIONS,
  impactKindBadgeStatus,
  impactKindLabel,
} from './graph-analytics-ui.util';

@Component({
  selector: 'app-graph-analytics-impact',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZSelect,
    ZAlert,
    ZMetrics,
    ZMetric,
    ZIcon,
    ZTableContainer,
    ZTable,
    ZNum,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-analytics-impact.component.html',
  styleUrl: './graph-analytics-impact.component.css',
})
export class GraphAnalyticsImpactComponent {
  readonly targetsInput = input<string>('');
  readonly maxHops = input<number>(3);
  readonly running = input<boolean>(false);
  readonly error = input<string>('');
  readonly report = input<GraphImpactReport | null>(null);
  readonly quickTargetSuggestions = input<readonly GraphNode[]>([]);

  readonly targetsInputChange = output<string>();
  readonly maxHopsChange = output<number | string>();
  readonly appendTarget = output<string>();
  readonly runAnalysis = output<boolean>();
  readonly emitHighlights = output<GraphImpactReport>();
  readonly clearHighlights = output<void>();
  readonly inspectNode = output<string>();
  readonly copyText = output<{ text: string; label: string }>();

  protected readonly maxHopsOptions = MAX_HOPS_OPTIONS;
  protected readonly formatInt = formatInt;
  protected readonly formatPercent = formatPercent;
  protected readonly riskAlertStatus = riskAlertStatus;
  protected readonly riskBadgeStatus = riskBadgeStatus;
  protected readonly riskLabel = riskLabel;
  protected readonly shortPath = shortPath;
  protected readonly impactKindBadgeStatus = impactKindBadgeStatus;
  protected readonly impactKindLabel = impactKindLabel;
}
