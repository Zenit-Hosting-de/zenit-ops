import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';
import {
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZDisclosure,
  ZIcon,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import { DoctorReport } from '../../core/models';
import {
  CLI_COMMANDS,
  CliCommandItem,
  DAILY_LOOP_STEPS,
  DailyLoopStep,
} from './cockpit-ui.util';

@Component({
  selector: 'app-cockpit-diagnostics',
  imports: [RouterLink, ZBadge, ZButton, ZDisclosure, ZIcon, ZPanel, ZPanelActions],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './cockpit-diagnostics.component.html',
  styleUrl: './cockpit-diagnostics.component.css',
})
export class CockpitDiagnosticsComponent {
  readonly badgeStatus = input<ZBadgeStatus>('neutral');
  readonly headerSummary = input<string>('Diagnose: Bereit');
  readonly collapsedSummary = input<string>('');
  readonly runningQuality = input<boolean>(false);
  readonly showDiagnostics = input<boolean>(false);
  readonly doctorReport = input<DoctorReport | null>(null);
  readonly doctorPillStatus = input<ZBadgeStatus>('neutral');
  readonly doctorPillLabel = input<string>('System');
  readonly cliDisclosureOpen = input<boolean>(false);
  readonly copiedCommand = input<string>('');
  readonly dailyLoopSteps = input<readonly DailyLoopStep[]>(DAILY_LOOP_STEPS);
  readonly cliCommands = input<readonly CliCommandItem[]>(CLI_COMMANDS);

  readonly runQualityChecks = output<void>();
  readonly toggleDiagnostics = output<void>();
  readonly cliDisclosureOpenChange = output<boolean>();
  readonly copyCliCommand = output<string>();
}
