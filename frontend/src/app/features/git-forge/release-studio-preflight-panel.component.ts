import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZIcon,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import type {
  AIReleasePlanResult,
  ReleasePreflightResult,
} from '../../core/forge-sync.models';
import {
  preflightCheckStatus,
  preflightVerdictStatus,
} from './git-forge-ui.util';

@Component({
  selector: 'app-release-studio-preflight-panel',
  standalone: true,
  imports: [ZAlert, ZBadge, ZButton, ZIcon, ZPanel, ZPanelActions],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './release-studio-preflight-panel.component.html',
  styleUrl: './release-studio-preflight-panel.component.css',
})
export class ReleaseStudioPreflightPanelComponent {
  readonly preflightResult = input<ReleasePreflightResult | null>(null);
  readonly preflightError = input<string>('');
  readonly runningPreflight = input<boolean>(false);
  readonly aiPlanResult = input<AIReleasePlanResult | null>(null);
  readonly launchingAIPlan = input<boolean>(false);

  readonly runPreflight = output<void>();
  readonly launchAIPlan = output<void>();

  readonly preflightCheckStatus = preflightCheckStatus;
  readonly preflightVerdictStatus = preflightVerdictStatus;
}
