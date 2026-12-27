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
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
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
  AUTOMATION_KIND_OPTIONS,
  AutomationCreatePayload,
  AutomationDraft,
  CRON_PRESETS,
  EFFORT_OPTIONS,
  ExtendedAutomationKind,
  ExtendedScheduledTask,
  INTERVAL_OPTIONS,
  PROVIDER_OPTIONS,
  buildCreatePayload,
  formatModelOption,
  hasScriptInList,
  hasSubagentInList,
  kindLabel,
  modelsForProvider,
  subagentId,
  subagentLabel,
  validateAutomationDraft,
} from './automations-ui.util';
import { AutomationCronFieldComponent } from './automation-cron-field.component';
import { AutomationWorkflowFieldsComponent } from './automation-workflow-fields.component';

@Component({
  selector: 'app-automation-create-form',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZAlert,
    ZField,
    ZInput,
    ZSelect,
    ZToggle,
    ZButton,
    ZIcon,
    AutomationCronFieldComponent,
    AutomationWorkflowFieldsComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './automation-create-form.component.html',
  styleUrl: './automation-create-form.component.css',
})
export class AutomationCreateFormComponent {
  readonly workspace = input.required<Workspace>();
  readonly schedules = input.required<readonly ExtendedScheduledTask[]>();
  readonly projectScripts = input.required<readonly ProjectScript[]>();
  readonly subagents = input.required<readonly AgentFile[]>();
  readonly providers = input.required<readonly ProviderStatus[]>();
  readonly activeProvider = input<string>('');
  readonly creating = input<boolean>(false);
  readonly formError = input<string>('');
  readonly testingWebhook = input<boolean>(false);
  readonly resetToken = input<number>(0);

  readonly create = output<AutomationCreatePayload>();
  readonly validationError = output<string>();
  readonly testWebhook = output<{ url: string; name: string }>();

  readonly kindOptions = AUTOMATION_KIND_OPTIONS;
  readonly intervalOptions = INTERVAL_OPTIONS;
  readonly cronPresets = CRON_PRESETS;
  readonly providerOptions = PROVIDER_OPTIONS;
  readonly effortOptions = EFFORT_OPTIONS;

  readonly formName = signal<string>('');
  readonly formKind = signal<ExtendedAutomationKind>('graph_refresh');
  readonly formIntervalPreset = signal<string>('60');
  readonly formCustomInterval = signal<number>(45);
  readonly formCronExpr = signal<string>('');
  readonly formTimeoutMinutes = signal<string | number | null>('');
  readonly formLayerId = signal<string>('');
  readonly formPrompt = signal<string>('');
  readonly formScriptId = signal<string>('');
  readonly formSubagent = signal<string>('');
  readonly formProvider = signal<string>('');
  readonly formModel = signal<string>('');
  readonly formEffort = signal<string>('');
  readonly formTriggerEvent = signal<string>('');
  readonly formOnSuccessTaskId = signal<string>('');
  readonly formOnFailureTaskId = signal<string>('');
  readonly formNotifyWebhookUrl = signal<string>('');
  readonly formNotifyOn = signal<string>('error');
  readonly formEnabled = signal<boolean>(true);

  private lastWorkspaceId: string | null = null;
  private lastResetToken = 0;

  readonly effectiveProvider = computed<string>(() => {
    const selected = this.formProvider().trim();
    if (selected) return selected;
    return this.workspace().defaultProvider || this.activeProvider() || '';
  });

  readonly availableModels = computed<ModelOption[]>(() =>
    modelsForProvider(this.effectiveProvider(), this.providers()),
  );

  readonly hasSelectedModelInList = computed<boolean>(() => {
    const id = this.formModel().trim();
    return !id || this.availableModels().some((m) => m.id === id);
  });

  constructor() {
    effect(() => {
      const wsId = this.workspace().id;
      if (this.lastWorkspaceId !== null && wsId !== this.lastWorkspaceId) {
        untracked(() => {
          this.formLayerId.set('');
          this.formScriptId.set('');
          this.formSubagent.set('');
        });
      }
      this.lastWorkspaceId = wsId;
    });

    effect(() => {
      const token = this.resetToken();
      if (token === this.lastResetToken) return;
      this.lastResetToken = token;
      untracked(() => {
        this.resetAfterCreate();
      });
    });
  }

  onKindChange(kind: ExtendedAutomationKind): void {
    this.formKind.set(kind);
    this.validationError.emit('');
  }

  onProviderChange(provider: string): void {
    this.formProvider.set(provider);
    const models = this.availableModels();
    if (this.formModel() && models.length > 0 && !models.some((m) => m.id === this.formModel())) {
      this.formModel.set('');
    }
  }

  onSubmit(): void {
    if (this.creating()) return;
    const draft = this.currentDraft();
    const kind = this.formKind();
    const err = validateAutomationDraft(kind, draft);
    if (err) {
      this.validationError.emit(err);
      return;
    }
    this.validationError.emit('');
    this.create.emit(buildCreatePayload(kind, draft));
  }

  getKindLabel(kind: ExtendedAutomationKind): string {
    return kindLabel(kind);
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

  private currentDraft(): AutomationDraft {
    return {
      name: this.formName(),
      intervalPreset: this.formIntervalPreset(),
      customInterval: this.formCustomInterval(),
      cronExpr: this.formCronExpr(),
      timeoutMinutes: this.formTimeoutMinutes(),
      layerId: this.formLayerId(),
      prompt: this.formPrompt(),
      scriptId: this.formScriptId(),
      subagent: this.formSubagent(),
      provider: this.formProvider(),
      model: this.formModel(),
      effort: this.formEffort(),
      triggerEvent: this.formTriggerEvent(),
      onSuccessTaskId: this.formOnSuccessTaskId(),
      onFailureTaskId: this.formOnFailureTaskId(),
      notifyWebhookUrl: this.formNotifyWebhookUrl(),
      notifyOn: this.formNotifyOn(),
      enabled: this.formEnabled(),
    };
  }

  private resetAfterCreate(): void {
    this.formName.set('');
    this.formPrompt.set('');
    this.formCronExpr.set('');
    this.formTimeoutMinutes.set('');
    this.formScriptId.set('');
    this.formSubagent.set('');
    this.formTriggerEvent.set('');
    this.formOnSuccessTaskId.set('');
    this.formOnFailureTaskId.set('');
    this.formNotifyWebhookUrl.set('');
    this.formNotifyOn.set('error');
  }
}
