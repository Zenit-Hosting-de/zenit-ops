import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZButton, ZField, ZIcon, ZInput, ZSelect } from 'zenit-ui';
import {
  ExtendedAutomationKind,
  ExtendedScheduledTask,
  NOTIFY_ON_OPTIONS,
  TRIGGER_EVENT_OPTIONS,
  kindLabel,
} from './automations-ui.util';

@Component({
  selector: 'app-automation-workflow-fields',
  standalone: true,
  imports: [FormsModule, ZField, ZInput, ZSelect, ZButton, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './automation-workflow-fields.component.html',
  styleUrl: './automation-workflow-fields.component.css',
})
export class AutomationWorkflowFieldsComponent {
  readonly mode = input<'create' | 'edit'>('create');
  readonly taskId = input<string>('');
  readonly schedules = input.required<readonly ExtendedScheduledTask[]>();
  readonly excludeTaskId = input<string>('');
  readonly triggerEvent = input<string>('');
  readonly onSuccessTaskId = input<string>('');
  readonly onFailureTaskId = input<string>('');
  readonly notifyWebhookUrl = input<string>('');
  readonly notifyOn = input<string>('error');
  readonly taskNameForWebhook = input<string>('');
  readonly testingWebhook = input<boolean>(false);

  readonly triggerEventChange = output<string>();
  readonly onSuccessTaskIdChange = output<string>();
  readonly onFailureTaskIdChange = output<string>();
  readonly notifyWebhookUrlChange = output<string>();
  readonly notifyOnChange = output<string>();
  readonly testWebhook = output<{ url: string; name: string }>();

  readonly triggerEventOptions = TRIGGER_EVENT_OPTIONS;
  readonly notifyOnOptions = NOTIFY_ON_OPTIONS;

  readonly targetSchedules = computed<readonly ExtendedScheduledTask[]>(() => {
    const exclude = this.excludeTaskId().trim();
    const all = this.schedules();
    return exclude ? all.filter((t) => t.id !== exclude) : all;
  });

  readonly triggerId = computed<string>(() =>
    this.mode() === 'edit' ? `edit-trigger-${this.taskId()}` : 'auto-trigger-event',
  );
  readonly onSuccessId = computed<string>(() =>
    this.mode() === 'edit' ? `edit-on-success-${this.taskId()}` : 'auto-on-success',
  );
  readonly onFailureId = computed<string>(() =>
    this.mode() === 'edit' ? `edit-on-failure-${this.taskId()}` : 'auto-on-failure',
  );
  readonly notifyUrlId = computed<string>(() =>
    this.mode() === 'edit' ? `edit-notify-url-${this.taskId()}` : 'auto-notify-url',
  );
  readonly notifyOnId = computed<string>(() =>
    this.mode() === 'edit' ? `edit-notify-on-${this.taskId()}` : 'auto-notify-on',
  );

  readonly triggerName = computed<string>(() =>
    this.mode() === 'edit' ? 'editTriggerEvent' : 'autoTriggerEvent',
  );
  readonly onSuccessName = computed<string>(() =>
    this.mode() === 'edit' ? 'editOnSuccess' : 'autoOnSuccess',
  );
  readonly onFailureName = computed<string>(() =>
    this.mode() === 'edit' ? 'editOnFailure' : 'autoOnFailure',
  );
  readonly notifyUrlName = computed<string>(() =>
    this.mode() === 'edit' ? 'editNotifyWebhookUrl' : 'autoNotifyWebhookUrl',
  );
  readonly notifyOnName = computed<string>(() =>
    this.mode() === 'edit' ? 'editNotifyOn' : 'autoNotifyOn',
  );

  getKindLabel(kind: ExtendedAutomationKind): string {
    return kindLabel(kind);
  }

  onTestWebhook(): void {
    this.testWebhook.emit({
      url: this.notifyWebhookUrl(),
      name: this.taskNameForWebhook(),
    });
  }
}
