import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { ZBadge, ZButton, ZPanel, ZPanelActions } from 'zenit-ui';
import { Workspace } from '../../core/models';
import { modelBadgeStatus, runtimeBadgeStatus } from './mission-control-ui.util';

@Component({
  selector: 'app-mission-control-queue-panel',
  standalone: true,
  imports: [ZPanel, ZPanelActions, ZBadge, ZButton],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './mission-control-queue-panel.component.html',
  styleUrl: './mission-control-queue-panel.component.css',
})
export class MissionControlQueuePanelComponent {
  readonly runtime = input.required<Workspace['runtime']>();

  readonly stopKill = output<boolean>();
  readonly cancelQueued = output<string>();

  readonly modelBadgeStatus = modelBadgeStatus;
  readonly runtimeBadgeStatus = runtimeBadgeStatus;
}
