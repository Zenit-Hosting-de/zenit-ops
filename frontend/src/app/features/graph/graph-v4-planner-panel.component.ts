import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZDisclosure,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZPanel,
  ZPanelActions,
  ZSelect,
} from 'zenit-ui';
import type { GraphNode, TaskExecutionPlan } from '../../core/models';
import {
  clampPercent,
  formatInt,
  riskBadgeStatus,
  riskLabel,
  shortPath,
} from './graph-ui.util';
import {
  type CopyRequestPayload,
  type DownloadRequestPayload,
  PLAN_MAX_STEPS_OPTIONS,
  phaseBadgeStatus,
  phaseLabel,
} from './graph-v4-intel.util';

@Component({
  selector: 'app-graph-v4-planner-panel',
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
    ZDisclosure,
    ZEmptyState,
    ZMetrics,
    ZMetric,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-v4-planner-panel.component.html',
  styleUrl: './graph-v4-planner-panel.component.css',
})
export class GraphV4PlannerPanelComponent {
  readonly planTask = input.required<string>();
  readonly planFocusFiles = input.required<string>();
  readonly planMaxSteps = input.required<number>();
  readonly planningTask = input.required<boolean>();
  readonly planError = input.required<string>();
  readonly taskPlan = input<TaskExecutionPlan | null>(null);
  readonly quickNodeSuggestions = input.required<GraphNode[]>();

  readonly planTaskChange = output<string>();
  readonly planFocusFilesChange = output<string>();
  readonly planMaxStepsChange = output<number | string>();
  readonly focusFileAppended = output<string>();
  readonly runRequested = output<void>();
  readonly highlightPlanRequested = output<TaskExecutionPlan>();
  readonly copyRequested = output<CopyRequestPayload>();
  readonly downloadRequested = output<DownloadRequestPayload>();
  readonly inspectNode = output<string>();

  readonly planMaxStepsOptions = PLAN_MAX_STEPS_OPTIONS;
  readonly formatInt = formatInt;
  readonly shortPath = shortPath;
  readonly clampPercent = clampPercent;
  readonly riskBadgeStatus = riskBadgeStatus;
  readonly riskLabel = riskLabel;
  readonly phaseBadgeStatus = phaseBadgeStatus;
  readonly phaseLabel = phaseLabel;
}
