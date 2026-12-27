import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';
import { ZBadge, ZButton, ZEmptyAction, ZEmptyState, ZIcon, ZPanel } from 'zenit-ui';
import { DetectedSolutionGroup } from '../../core/models';

@Component({
  selector: 'app-cockpit-welcome',
  imports: [RouterLink, ZPanel, ZBadge, ZButton, ZIcon, ZEmptyState, ZEmptyAction],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './cockpit-welcome.component.html',
  styleUrl: './cockpit-welcome.component.css',
})
export class CockpitWelcomeComponent {
  readonly welcomeGroups = input<DetectedSolutionGroup[]>([]);
  readonly expressSettingUp = input<string>('');

  readonly quickSetupGroup = output<DetectedSolutionGroup>();
}
