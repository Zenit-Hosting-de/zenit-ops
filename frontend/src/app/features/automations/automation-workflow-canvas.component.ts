import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZBadge, ZBadgeStatus, ZButton, ZIcon, ZSelect } from 'zenit-ui';
import {
  ExtendedScheduledTask,
  TEST_EVENT_OPTIONS,
  WorkflowChainView,
  statusBadgeStatus,
  statusLabel,
  triggerEventLabel,
} from './automations-ui.util';

@Component({
  selector: 'app-automation-workflow-canvas',
  standalone: true,
  imports: [FormsModule, ZBadge, ZButton, ZIcon, ZSelect],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './automation-workflow-canvas.component.html',
  styleUrl: './automation-workflow-canvas.component.css',
})
export class AutomationWorkflowCanvasComponent {
  readonly eventDrivenCount = input<number>(0);
  readonly workflowChains = input.required<readonly WorkflowChainView[]>();
  readonly testEventName = input<string>('deploy.succeeded');
  readonly triggeringEvent = input<boolean>(false);
  readonly runningId = input<string>('');

  readonly testEventNameChange = output<string>();
  readonly triggerTestEvent = output<void>();
  readonly runChain = output<ExtendedScheduledTask>();

  readonly testEventOptions = TEST_EVENT_OPTIONS;

  getTriggerEventLabel(ev?: string): string {
    return triggerEventLabel(ev);
  }

  getStatusBadgeStatus(status: ExtendedScheduledTask['lastStatus']): ZBadgeStatus {
    return statusBadgeStatus(status);
  }

  getStatusLabel(status: ExtendedScheduledTask['lastStatus']): string {
    return statusLabel(status);
  }
}
