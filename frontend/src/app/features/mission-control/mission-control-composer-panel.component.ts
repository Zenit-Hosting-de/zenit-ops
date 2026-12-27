import {
  ChangeDetectionStrategy,
  Component,
  computed,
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
  ZSelect,
} from 'zenit-ui';
import {
  ContextBreakdown,
  ModelOption,
  WorkflowTemplate,
  Workspace,
} from '../../core/models';
import {
  AntigravityPresetEvent,
  ContextOptionKey,
  ContextOptionToggleEvent,
  QUICK_PROMPT_PRESETS,
  QuickPromptEvent,
  formatModelOption,
} from './mission-control-ui.util';

@Component({
  selector: 'app-mission-control-composer-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZButton,
    ZBadge,
    ZCheckbox,
    ZField,
    ZInput,
    ZSelect,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './mission-control-composer-panel.component.html',
  styleUrl: './mission-control-composer-panel.component.css',
})
export class MissionControlComposerPanelComponent {
  readonly workspace = input.required<Workspace>();
  readonly targetLayerId = input.required<string>();
  readonly selectedProvider = input.required<string>();
  readonly effectiveProvider = input.required<string>();
  readonly chatMode = input.required<string>();
  readonly selectedModel = input.required<string>();
  readonly selectedEffort = input.required<string>();
  readonly availableModels = input.required<readonly ModelOption[]>();
  readonly effortDisabled = input.required<boolean>();
  readonly workflowTemplates = input.required<readonly WorkflowTemplate[]>();
  readonly chatPrompt = input.required<string>();
  readonly ctxPolicies = input.required<boolean>();
  readonly ctxMemory = input.required<boolean>();
  readonly ctxGraph = input.required<boolean>();
  readonly ctxSSH = input.required<boolean>();
  readonly contextPreview = input<ContextBreakdown | null>(null);
  readonly loadingPreview = input.required<boolean>();
  readonly sending = input.required<boolean>();

  readonly targetLayerChange = output<string>();
  readonly providerChange = output<string>();
  readonly chatModeChange = output<string>();
  readonly modelChange = output<string>();
  readonly effortChange = output<string>();
  readonly antigravityPresetApply = output<AntigravityPresetEvent>();
  readonly quickPromptApply = output<QuickPromptEvent>();
  readonly workflowTemplateApply = output<WorkflowTemplate>();
  readonly chatPromptChange = output<string>();
  readonly contextOptionToggle = output<ContextOptionToggleEvent>();
  readonly previewContext = output<void>();
  readonly submitChat = output<void>();
  readonly startPipeline = output<void>();
  readonly clearComposer = output<void>();

  readonly quickPromptPresets = QUICK_PROMPT_PRESETS;
  readonly formatModelOption = formatModelOption;

  readonly hasSelectedModelInList = computed<boolean>(() => {
    const id = this.selectedModel();
    return !id || this.availableModels().some((m) => m.id === id);
  });

  emitContextToggle(key: ContextOptionKey, checked: boolean): void {
    this.contextOptionToggle.emit({ key, checked });
  }

  onPromptKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
      event.preventDefault();
      if (!this.sending() && this.chatPrompt().trim()) {
        this.submitChat.emit();
      }
    }
  }
}
