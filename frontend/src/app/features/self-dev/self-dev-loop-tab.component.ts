import {
  ChangeDetectionStrategy,
  Component,
  input,
  output,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZButton,
  ZCheckbox,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
} from 'zenit-ui';
import { ModelOption, ProviderStatus } from '../../core/models';
import { SelfDevStatus } from '../../core/selfdev.models';
import {
  MAX_ITERATION_CHOICES,
  TASK_PRESETS,
  TaskPreset,
  changedFilesCount,
} from './self-dev-ui.util';

@Component({
  selector: 'app-self-dev-loop-tab',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZIcon,
    ZInput,
    ZField,
    ZSelect,
    ZCheckbox,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './self-dev-loop-tab.component.html',
  styleUrl: './self-dev-loop-tab.component.css',
})
export class SelfDevLoopTabComponent {
  readonly status = input.required<SelfDevStatus>();
  readonly availableProviders = input.required<ProviderStatus[]>();
  readonly defaultProviderLabel = input.required<string>();
  readonly selectedProviderModels = input.required<ModelOption[]>();
  readonly loopTask = input.required<string>();
  readonly selectedPresetId = input.required<string>();
  readonly loopProvider = input.required<string>();
  readonly loopModel = input.required<string>();
  readonly loopMaxIterations = input.required<number>();
  readonly loopFastVerify = input.required<boolean>();
  readonly loopWithBrowser = input.required<boolean>();
  readonly loopAutoPromote = input.required<boolean>();
  readonly startingAutoLoop = input.required<boolean>();
  readonly canStartAutoLoop = input.required<boolean>();
  readonly isAnyRunActive = input.required<boolean>();
  readonly cancelingRun = input.required<boolean>();
  readonly submitHint = input.required<string>();

  readonly presetApplied = output<TaskPreset>();
  readonly loopTaskChange = output<string>();
  readonly loopProviderChange = output<string>();
  readonly loopModelChange = output<string>();
  readonly loopMaxIterationsChange = output<unknown>();
  readonly loopFastVerifyChange = output<boolean>();
  readonly loopWithBrowserChange = output<boolean>();
  readonly loopAutoPromoteChange = output<boolean>();
  readonly startLoop = output<void>();
  readonly cancelRun = output<void>();

  readonly taskPresets = TASK_PRESETS;
  readonly maxIterationChoices = MAX_ITERATION_CHOICES;
  readonly changedFilesCount = changedFilesCount;

  onTaskKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
      event.preventDefault();
      if (this.canStartAutoLoop()) {
        this.startLoop.emit();
      }
    }
  }
}
