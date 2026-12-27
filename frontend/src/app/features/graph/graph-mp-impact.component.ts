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
  ZPanel,
  ZPanelActions,
  ZSelect,
} from 'zenit-ui';
import type { GraphImpactReport } from '../../core/models';
import {
  clampPercent,
  formatInt,
  riskAlertStatus,
  riskBadgeStatus,
  riskLabel,
} from './graph-ui.util';
import {
  IMPACT_DEPTH_OPTIONS,
  stripLayerPrefix,
  type ImpactProjectGroup,
  type ImpactSuggestion,
} from './graph-mp-util';

@Component({
  selector: 'app-graph-mp-impact',
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZField,
    ZInput,
    ZSelect,
    ZAlert,
    ZMetrics,
    ZMetric,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-mp-impact.component.html',
  styleUrl: './graph-mp-impact.component.css',
})
export class GraphMpImpactComponent {
  readonly impactTarget = input<string>('');
  readonly impactMaxDepth = input<number>(4);
  readonly simulatingImpact = input<boolean>(false);
  readonly impactError = input<string>('');
  readonly impactReport = input<GraphImpactReport | null>(null);
  readonly impactTargetSuggestions = input<readonly ImpactSuggestion[]>([]);
  readonly quickImpactPills = input<readonly ImpactSuggestion[]>([]);
  readonly impactProjectGroups = input<readonly ImpactProjectGroup[]>([]);
  readonly crossProjectRippleCount = input<number>(0);

  readonly impactTargetChange = output<string>();
  readonly impactMaxDepthChange = output<number | string>();
  readonly runSimulation = output<void>();
  readonly simulateTarget = output<string>();
  readonly highlightOnCanvas = output<GraphImpactReport>();
  readonly copyCommand = output<string>();

  readonly impactDepthOptions = IMPACT_DEPTH_OPTIONS;
  readonly stripLayerPrefix = stripLayerPrefix;
  readonly formatInt = formatInt;
  readonly clampPercent = clampPercent;
  readonly riskBadgeStatus = riskBadgeStatus;
  readonly riskAlertStatus = riskAlertStatus;
  readonly riskLabel = riskLabel;

  onTargetChange(value: string): void {
    this.impactTargetChange.emit(value);
  }

  onDepthChange(value: number | string): void {
    this.impactMaxDepthChange.emit(value);
  }
}
