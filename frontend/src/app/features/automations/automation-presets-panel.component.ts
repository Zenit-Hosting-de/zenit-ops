import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { ZBadge, ZButton, ZIcon, ZPanel, ZPanelActions } from 'zenit-ui';
import {
  AutomationPreset,
  ExtendedScheduledTask,
  isPresetInstalled,
} from './automations-ui.util';

@Component({
  selector: 'app-automation-presets-panel',
  standalone: true,
  imports: [ZPanel, ZPanelActions, ZBadge, ZButton, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './automation-presets-panel.component.html',
  styleUrl: './automation-presets-panel.component.css',
})
export class AutomationPresetsPanelComponent {
  readonly presets = input.required<readonly AutomationPreset[]>();
  readonly workspaceName = input.required<string>();
  readonly schedules = input.required<readonly ExtendedScheduledTask[]>();
  readonly creatingPresetId = input<string>('');

  readonly activate = output<AutomationPreset>();

  isInstalled(preset: AutomationPreset): boolean {
    return isPresetInstalled(this.schedules(), preset);
  }
}
