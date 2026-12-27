import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZSelect,
} from 'zenit-ui';
import { LayerConfig } from '../../core/models';
import { DevPowerPrompt } from './code-explorer-ui.util';

@Component({
  selector: 'app-code-explorer-prompts-tab',
  imports: [
    FormsModule,
    ZBadge,
    ZButton,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZSelect,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './code-explorer-prompts-tab.component.html',
  styleUrl: './code-explorer-prompts-tab.component.css',
  host: { class: 'z-stack' },
})
export class CodeExplorerPromptsTabComponent {
  readonly workspaceName = input.required<string>();
  readonly layers = input.required<readonly LayerConfig[]>();
  readonly powerPrompts = input.required<readonly DevPowerPrompt[]>();
  readonly promptTarget = input.required<string>();
  readonly pipelineStartLayer = input.required<string>();
  readonly promptFocus = input.required<string>();
  readonly targetLabel = input.required<string>();
  readonly runningPromptId = input.required<string>();

  readonly promptTargetChange = output<string>();
  readonly pipelineStartLayerChange = output<string>();
  readonly promptFocusChange = output<string>();
  readonly runPowerPrompt = output<DevPowerPrompt>();
}
