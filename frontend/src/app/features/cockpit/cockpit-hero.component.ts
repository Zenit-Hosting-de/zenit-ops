import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZIcon,
  ZMetric,
  ZMetrics,
} from 'zenit-ui';
import {
  ContextPressure,
  HandoffRecord,
  PipelineRun,
  Workspace,
  WorkspaceAuditReport,
} from '../../core/models';
import { SelfDevStatus } from '../../core/selfdev.models';
import {
  SetupGap,
  clampPercent,
  formatNumber,
  formatPercent,
  formatReadinessAlertTitle,
  isSelfDevStackRunning,
  pressureAlertStatus,
  readinessAlertStatus,
  selfDevStackBadgeLabel,
  selfDevStackBadgeStatus,
  selfDevVersionBadge,
} from './cockpit-ui.util';

@Component({
  selector: 'app-cockpit-hero',
  imports: [RouterLink, ZAlert, ZAlertAction, ZBadge, ZButton, ZIcon, ZMetrics, ZMetric],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './cockpit-hero.component.html',
  styleUrl: './cockpit-hero.component.css',
})
export class CockpitHeroComponent {
  readonly workspace = input.required<Workspace>();
  readonly setupGaps = input<SetupGap[]>([]);
  readonly dismissedSetupStrip = input<boolean>(false);
  readonly autoCompletingSetup = input<boolean>(false);
  readonly needsSteuererHubHint = input<boolean>(false);

  readonly selfDevStatus = input<SelfDevStatus | null>(null);
  readonly startingSelfDevStack = input<boolean>(false);
  readonly startingSelfDevVerify = input<boolean>(false);

  readonly auditAll = input<WorkspaceAuditReport | null>(null);
  readonly pressure = input<ContextPressure | null>(null);
  readonly openTasksCount = input<number>(0);
  readonly readinessSub = input<string>('');
  readonly pressureSub = input<string>('');
  readonly tasksSub = input<string>('');

  readonly activeRunningPipelines = input<PipelineRun[]>([]);
  readonly auditError = input<string>('');
  readonly showReadinessBanner = input<boolean>(false);
  readonly optimizingAll = input<boolean>(false);
  readonly creatingHandoff = input<boolean>(false);
  readonly lastHandoff = input<HandoffRecord | null>(null);

  readonly autoCompleteSetup = output<void>();
  readonly dismissSetupStrip = output<void>();
  readonly startSelfDevStack = output<void>();
  readonly startSelfDevVerify = output<void>();
  readonly refresh = output<void>();
  readonly optimizeAll = output<void>();
  readonly quickHandoff = output<void>();

  readonly clampPercent = clampPercent;
  readonly formatNumber = formatNumber;
  readonly formatPercent = formatPercent;
  readonly formatReadinessAlertTitle = formatReadinessAlertTitle;
  readonly isSelfDevStackRunning = isSelfDevStackRunning;
  readonly pressureAlertStatus = pressureAlertStatus;
  readonly readinessAlertStatus = readinessAlertStatus;
  readonly selfDevStackBadgeLabel = selfDevStackBadgeLabel;
  readonly selfDevStackBadgeStatus = selfDevStackBadgeStatus;
  readonly selfDevVersionBadge = selfDevVersionBadge;
}
