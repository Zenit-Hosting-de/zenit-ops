import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZButton, ZField, ZInput } from 'zenit-ui';
import { CronPreset } from './automations-ui.util';

@Component({
  selector: 'app-automation-cron-field',
  standalone: true,
  imports: [FormsModule, ZField, ZInput, ZButton],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './automation-cron-field.component.html',
  styleUrl: './automation-cron-field.component.css',
})
export class AutomationCronFieldComponent {
  readonly inputId = input.required<string>();
  readonly inputName = input.required<string>();
  readonly label = input.required<string>();
  readonly hint = input<string>('');
  readonly value = input<string>('');
  readonly cronPresets = input.required<readonly CronPreset[]>();

  readonly valueChange = output<string>();
}
