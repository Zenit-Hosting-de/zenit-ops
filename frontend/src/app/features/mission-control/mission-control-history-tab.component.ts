import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { ZBadge, ZButton, ZIcon } from 'zenit-ui';
import { Job } from '../../core/models';
import {
  formatCostUsd,
  formatDateTime,
  formatJobDuration,
  formatTokens,
  jobStatusBadge,
  jobSummary,
  modelBadgeStatus,
} from './mission-control-ui.util';

@Component({
  selector: 'app-mission-control-history-tab',
  standalone: true,
  imports: [ZBadge, ZButton, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './mission-control-history-tab.component.html',
  styleUrl: './mission-control-history-tab.component.css',
})
export class MissionControlHistoryTabComponent {
  readonly jobs = input.required<readonly Job[]>();
  readonly loading = input.required<boolean>();
  readonly rerunningJobId = input.required<string>();

  readonly refresh = output<void>();
  readonly rerunJob = output<Job>();
  readonly escalateJob = output<Job>();
  readonly replayJob = output<Job>();

  readonly jobStatusBadge = jobStatusBadge;
  readonly modelBadgeStatus = modelBadgeStatus;
  readonly jobSummary = jobSummary;
  readonly formatDateTime = formatDateTime;
  readonly formatJobDuration = formatJobDuration;
  readonly formatTokens = formatTokens;
  readonly formatCostUsd = formatCostUsd;
}
