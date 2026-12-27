import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';
import { ZBadge, ZButton, ZIcon, ZPanel, ZPanelActions } from 'zenit-ui';
import { SPECIALIST_AUDITS, SpecialistShortcut } from './cockpit-ui.util';

@Component({
  selector: 'app-cockpit-specialists',
  imports: [RouterLink, ZPanel, ZPanelActions, ZBadge, ZButton, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './cockpit-specialists.component.html',
  styleUrl: './cockpit-specialists.component.css',
})
export class CockpitSpecialistsComponent {
  readonly specialists = input<readonly SpecialistShortcut[]>(SPECIALIST_AUDITS);
  readonly launchingSpecialistId = input<string>('');

  readonly launchSpecialist = output<SpecialistShortcut>();
}
