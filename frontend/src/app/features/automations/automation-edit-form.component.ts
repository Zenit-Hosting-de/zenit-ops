import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZSelect,
  ZToggle,
} from 'zenit-ui';
import {
  AgentFile,
  ModelOption,
  ProjectScript,
  ProviderStatus,
  Workspace,
} from '../../core/models';
import {
  AutomationDraft,
  AutomationPatchPayload,
  CRON_PRESETS,
  EFFORT_OPTIONS,
  ExtendedAutomationKind,
  ExtendedScheduledTask,
  INTERVAL_OPTIONS,
  PROVIDER_OPTIONS,
  buildPatchPayload,
  formatModelOption,
  hasScriptInList,
  hasSubagentInList,
  intervalToPresetAndCustom,
  kindBadgeStatus,
  kindLabel,
  modelsForProvider,
  promptFieldLabel,
  subagentId,
  subagentLabel,
  validateAutomationDraft,
} from './automations-ui.util';
import { AutomationCronFieldComponent } from './automation-cron-field.component';
import { AutomationWorkflowFieldsComponent } from './automation-workflow-fields.component';

@Component({
  selector: 'app-automation-edit-form',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZField,
    ZIcon,
    ZInput,
    ZSelect,
    ZToggle,
    AutomationCronFieldComponent,
    AutomationWorkflowFieldsComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './automation-edit-form.component.html',
  styleUrl: './automation-edit-form.component.css',
})
export class AutomationEditFormComponent {
  readonly task = input.required<ExtendedScheduledTask>();
  readonly workspace = input.required<Workspace>();
  readonly schedules = input.required<readonly ExtendedScheduledTask[]>();
  readonly projectScripts = input.required<readonly ProjectScript[]>();
  readonly subagents = input.required<readonly AgentFile[]>();
  readonly providers = input.required<readonly ProviderStatus[]>();
  readonly activeProvider = input<string>('');
  readonly saving = input<boolean>(false);
  readonly editError = input<string>('');
  readonly testingWebhook = input<boolean>(false);

  readonly save = output<AutomationPatchPayload>();
  readonly cancelEdit = output<void>();
  readonly validationError = output<string>();
  readonly testWebhook = output<{ url: string; name: string }>();

  readonly intervalOptions = INTERVAL_OPTIONS;
  readonly cronPresets = CRON_PRESETS;
  readonly providerOptions = PROVIDER_OPTIONS;
  readonly effortOptions = EFFORT_OPTIONS;

  readonly editName = signal<string>('');
  readonly editIntervalPreset = signal<string>('60');
  readonly editCustomInterval = signal<number>(60);
  readonly editCronExpr = signal<string>('');
  readonly editTimeoutMinutes = signal<string | number | null>('');
  readonly editLayerId = signal<string>('');
  readonly editPrompt = signal<string>('');
  readonly editScriptId = signal<string>('');
  readonly editSubagent = signal<string>('');
  readonly editProvider = signal<string>('');
  readonly editModel = signal<string>('');
  readonly editEffort = signal<string>('');
  readonly editTriggerEvent = signal<string>('');
  readonly editOnSuccessTaskId = signal<string>('');
  readonly editOnFailureTaskId = signal<string>('');
  readonly editNotifyWebhookUrl = signal<string>('');
  readonly editNotifyOn = signal<string>('error');
  readonly editEnabled = signal<boolean>(true);

  private initializedTaskId: string | null = null;
  private lastTaskEnabled: boolean | null = null;

  readonly effectiveProvider = computed<string>(() => {
    const selected = this.editProvider().trim();
    if (selected) return selected;
    return this.workspace().defaultProvider || this.activeProvider() || '';
  });

  readonly availableModels = computed<ModelOption[]>(() =>
    modelsForProvider(this.effectiveProvider(), this.providers()),
  );

  readonly hasSelectedModelInList = computed<boolean>(() => {
    const id = this.editModel().trim();
    return !id || this.availableModels().some((m) => m.id === id);
  });

  constructor() {
    effect(() => {
      const task = this.task();
      untracked(() => {
        if (this.initializedTaskId !== task.id) {
          this.initializedTaskId = task.id;
          this.lastTaskEnabled = task.enabled;
          this.seedFromTask(task);
          return;
        }
        if (this.lastTaskEnabled !== task.enabled) {
          this.lastTaskEnabled = task.enabled;
          this.editEnabled.set(task.enabled);
        }
      });
    });
  }

  onProviderChange(provider: string): void {
    this.editProvider.set(provider);
    const models = this.availableModels();
    if (this.editModel() && models.length > 0 && !models.some((m) => m.id === this.editModel())) {
      this.editModel.set('');
    }
  }

  onSubmit(): void {
    if (this.saving()) return;
    const task = this.task();
    const draft = this.currentDraft();
    const err = validateAutomationDraft(task.kind, draft);
    if (err) {
      this.validationError.emit(err);
      return;
    }
    this.validationError.emit('');
    this.save.emit(buildPatchPayload(task, draft));
  }

  getKindLabel(kind: ExtendedAutomationKind): string {
    return kindLabel(kind);
  }

  getKindBadgeStatus(kind: ExtendedAutomationKind): ZBadgeStatus {
    return kindBadgeStatus(kind);
  }

  getPromptLabel(kind: ExtendedAutomationKind): string {
    return promptFieldLabel(kind);
  }

  getModelOptionLabel(m: ModelOption): string {
    return formatModelOption(m);
  }

  getSubagentId(agent: AgentFile): string {
    return subagentId(agent);
  }

  getSubagentLabel(agent: AgentFile): string {
    return subagentLabel(agent);
  }

  isSubagentInList(value: string): boolean {
    return hasSubagentInList(value, this.subagents());
  }

  isScriptInList(scriptId: string): boolean {
    return hasScriptInList(scriptId, this.projectScripts());
  }

  private seedFromTask(task: ExtendedScheduledTask): void {
    const { preset, custom } = intervalToPresetAndCustom(task.intervalMinutes);
    this.editName.set(task.name);
    this.editIntervalPreset.set(preset);
    this.editCustomInterval.set(custom);
    this.editCronExpr.set(task.cronExpr ?? '');
    this.editTimeoutMinutes.set(task.timeoutMinutes && task.timeoutMinutes > 0 ? task.timeoutMinutes : '');
    this.editLayerId.set(task.layerId ?? '');
    this.editPrompt.set(task.prompt ?? '');
    this.editScriptId.set(task.scriptId ?? '');
    this.editSubagent.set(task.subagent ?? '');
    this.editProvider.set(task.provider ?? '');
    this.editModel.set(task.model ?? '');
    this.editEffort.set(task.effort ?? '');
    this.editTriggerEvent.set(task.triggerEvent ?? '');
    this.editOnSuccessTaskId.set(task.onSuccessTaskId ?? '');
    this.editOnFailureTaskId.set(task.onFailureTaskId ?? '');
    this.editNotifyWebhookUrl.set(task.notifyWebhookUrl ?? '');
    this.editNotifyOn.set(task.notifyOn || 'error');
    this.editEnabled.set(task.enabled);
  }

  private currentDraft(): AutomationDraft {
    return {
      name: this.editName(),
      intervalPreset: this.editIntervalPreset(),
      customInterval: this.editCustomInterval(),
      cronExpr: this.editCronExpr(),
      timeoutMinutes: this.editTimeoutMinutes(),
      layerId: this.editLayerId(),
      prompt: this.editPrompt(),
      scriptId: this.editScriptId(),
      subagent: this.editSubagent(),
      provider: this.editProvider(),
      model: this.editModel(),
      effort: this.editEffort(),
      triggerEvent: this.editTriggerEvent(),
      onSuccessTaskId: this.editOnSuccessTaskId(),
      onFailureTaskId: this.editOnFailureTaskId(),
      notifyWebhookUrl: this.editNotifyWebhookUrl(),
      notifyOn: this.editNotifyOn(),
      enabled: this.editEnabled(),
    };
  }
}
