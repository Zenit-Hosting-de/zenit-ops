import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZAlertAction,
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
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import type {
  ExtendedContractDriftReport,
  ExtendedContractLink,
} from '../../core/graph-intel-api.service';
import type { ContractDriftReport } from '../../core/models';
import {
  clampPercent,
  formatFileLine,
  formatInt,
  gradeBadgeStatus,
} from './graph-ui.util';
import { httpMethodStatus, methodMismatchCount } from './graph-v4-intel.util';

@Component({
  selector: 'app-graph-v4-contracts-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZAlert,
    ZAlertAction,
    ZDisclosure,
    ZEmptyState,
    ZMetrics,
    ZMetric,
    ZIcon,
    ZTableContainer,
    ZTable,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-v4-contracts-panel.component.html',
  styleUrl: './graph-v4-contracts-panel.component.css',
})
export class GraphV4ContractsPanelComponent {
  readonly loadingContracts = input.required<boolean>();
  readonly contractError = input.required<string>();
  readonly contractReport = input<ExtendedContractDriftReport | null>(null);
  readonly contractSearch = input.required<string>();
  readonly filteredMatchedContracts = input.required<ExtendedContractLink[]>();
  readonly unusedRoutesOpen = input.required<boolean>();

  readonly contractSearchChange = output<string>();
  readonly unusedRoutesOpenChange = output<boolean>();
  readonly highlightMethodMismatches = output<ExtendedContractDriftReport>();
  readonly highlightBrokenCalls = output<ContractDriftReport>();
  readonly inspectNode = output<string>();

  readonly formatInt = formatInt;
  readonly formatFileLine = formatFileLine;
  readonly clampPercent = clampPercent;
  readonly gradeBadgeStatus = gradeBadgeStatus;
  readonly httpMethodStatus = httpMethodStatus;
  readonly methodMismatchCount = methodMismatchCount;
}
