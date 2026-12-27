import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  output,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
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
  ZTable,
  ZTableContainer,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import {
  DeployProfile,
  LayerConfig,
  ModelOption,
  ProviderStatus,
  SSHGroup,
  SSHHost,
} from '../../core/models';
import {
  DeployModeOption,
  formatModelEffort,
  getFallbackModelsForProvider,
  modelBadgeStatus,
  splitCSV,
  sshGroupNames,
} from './pipeline-format.util';
import {
  PIPELINE_PRESET_DEFINITIONS,
  PipelinePresetKind,
  buildDeployProfilePreset,
} from './pipeline-presets.util';

@Component({
  selector: 'app-pipeline-config-tab',
  imports: [
    FormsModule,
    RouterLink,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZTable,
    ZTableContainer,
    ZToggle,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './pipeline-config-tab.component.html',
  styleUrl: './pipeline-config-tab.component.css',
})
export class PipelineConfigTabComponent {
  private readonly toast = inject(ZToast);

  readonly layers = input.required<LayerConfig[]>();
  readonly providers = input<ProviderStatus[]>([]);
  readonly defaultProvider = input<string>('');
  readonly sshGroups = input<SSHGroup[]>([]);
  readonly sshHosts = input<SSHHost[]>([]);
  readonly savingLayers = input<boolean>(false);

  readonly autoDetectPaths = output<void>();
  readonly addQuickWorker = output<void>();
  readonly saveLayers = output<void>();
  readonly applyPreset = output<PipelinePresetKind>();
  readonly upsertLayer = output<LayerConfig>();
  readonly removeLayer = output<number>();

  readonly presetOptions = Object.values(PIPELINE_PRESET_DEFINITIONS);

  readonly editingExisting = signal<boolean>(false);
  readonly formId = signal<string>('');
  readonly formSSHGroups = signal<string[]>([]);
  readonly formDeployProfiles = signal<DeployProfile[]>([]);

  formName = '';
  formRole = '';
  formRolePrompt = '';
  formAccess = '';
  formAgentProfile = '';
  formDependsOn: string[] = [];
  formPath = '.';
  formProvider = '';
  formModel = '';
  formEffort = '';
  formRetryModel = '';
  formPostHook = '';
  formContractFile = 'CONTRACTS.md';
  formWatchPatterns = '';
  formTriggerOnlyOnContractChange = false;
  formUseWorktree = true;
  formTriggers = '';
  formCanRequest = '';
  formRequireApproval = false;
  formAutoBranchPrefix = 'feat/agent-';
  formTargetBranch = '';
  formAutoMergeWhenGreen = true;
  formDeployMode: DeployModeOption = '';
  formDeployEnvironment = 'dev';
  formDeployTarget = '';
  formDeployPreCommand = '';
  formDeployCommand = '';
  formDeployHealthCheckUrl = '';
  formDeployRollbackCommand = '';
  formDeployAfterMerge = false;
  formAutoDeploy = false;
  formAutoCleanupAfterDeploy = false;
  formMaxHops = 2;

  readonly availableDependsOnLayers = computed<LayerConfig[]>(() => {
    const currentId = this.formId().trim();
    return this.layers().filter(
      (l) => l.id !== currentId && (l.role ?? '').toLowerCase() !== 'orchestrator',
    );
  });

  readonly modelBadgeStatus = modelBadgeStatus;
  readonly formatModelEffort = formatModelEffort;

  modelsForProvider(providerId?: string): ModelOption[] {
    const effectiveId = providerId?.trim() || this.defaultProvider() || '';
    const match = this.providers().find((p) => p.id === effectiveId);
    if (match?.models && match.models.length > 0) {
      return match.models;
    }
    return getFallbackModelsForProvider(effectiveId);
  }

  hasPresetModel(providerId: string, modelId: string): boolean {
    const target = modelId.trim();
    if (!target) return true;
    return this.modelsForProvider(providerId).some((m) => m.id === target);
  }

  sshGroupLabel(ids: string[]): string {
    return sshGroupNames(ids, this.sshGroups());
  }

  toggleFormSSHGroup(groupId: string, checked: boolean): void {
    this.formSSHGroups.update((list) => {
      if (checked) {
        return list.includes(groupId) ? list : [...list, groupId];
      }
      return list.filter((id) => id !== groupId);
    });
  }

  toggleFormDependsOn(layerId: string, checked: boolean): void {
    if (checked) {
      if (!this.formDependsOn.includes(layerId)) {
        this.formDependsOn = [...this.formDependsOn, layerId];
      }
    } else {
      this.formDependsOn = this.formDependsOn.filter((id) => id !== layerId);
    }
  }

  addDeployProfilePreset(kind: 'prod-ci' | 'prod-tag' | 'webhook'): void {
    this.formDeployProfiles.update((list) => [...list, buildDeployProfilePreset(kind)]);
  }

  updateDeployProfile(index: number, patch: Partial<DeployProfile>): void {
    this.formDeployProfiles.update((list) =>
      list.map((item, i) => (i === index ? { ...item, ...patch } : item)),
    );
  }

  removeDeployProfile(index: number): void {
    this.formDeployProfiles.update((list) => list.filter((_, i) => i !== index));
  }

  applyDeployPreset(preset: 'gitlab-ci' | 'ssh-dev' | 'manual'): void {
    if (preset === 'gitlab-ci') {
      this.formDeployMode = 'gitlab-ci';
      this.formTargetBranch = this.formTargetBranch || 'develop';
      this.formDeployEnvironment = 'dev';
      this.formAutoMergeWhenGreen = true;
      this.formAutoDeploy = true;
      this.formDeployAfterMerge = false;
    } else if (preset === 'ssh-dev') {
      this.formDeployMode = 'ssh';
      this.formTargetBranch = this.formTargetBranch || 'main';
      this.formDeployEnvironment = 'dev';
      if (!this.formDeployTarget) {
        const devHost = this.sshHosts().find((h) => h.name.toLowerCase().includes('dev'));
        this.formDeployTarget = devHost?.name || 'dev';
      }
      if (!this.formDeployCommand) {
        this.formDeployCommand =
          'cd /opt/zenitd && git fetch && git checkout {{targetBranch}} && git pull && systemctl restart zenitd';
      }
      if (!this.formDeployHealthCheckUrl) {
        this.formDeployHealthCheckUrl = 'ssh:systemctl is-active zenitd';
      }
      if (!this.formDeployRollbackCommand) {
        this.formDeployRollbackCommand =
          'mv -f /usr/local/bin/zenitd.prev /usr/local/bin/zenitd && systemctl restart zenitd';
      }
      this.formAutoMergeWhenGreen = true;
      this.formDeployAfterMerge = true;
      this.formAutoDeploy = true;
    } else {
      this.formDeployMode = '';
      this.formAutoDeploy = false;
      this.formDeployAfterMerge = false;
      this.formAutoMergeWhenGreen = true;
    }
  }

  appendDeployVar(varName: string): void {
    const token = `{{${varName}}}`;
    this.formDeployCommand = this.formDeployCommand ? `${this.formDeployCommand} ${token}` : token;
  }

  editLayer(l: LayerConfig): void {
    this.editingExisting.set(true);
    this.formId.set(l.id);
    this.formName = l.name;
    this.formRole = l.role ?? '';
    this.formRolePrompt = l.rolePrompt ?? '';
    this.formAccess = l.access ?? '';
    this.formAgentProfile = l.agentProfile ?? '';
    this.formDependsOn = [...(l.dependsOn ?? [])];
    this.formPath = l.path;
    this.formProvider = l.provider ?? '';
    this.formModel = l.model ?? '';
    this.formEffort = l.effort ?? '';
    this.formRetryModel = l.retryModel ?? '';
    this.formPostHook = l.postHook ?? '';
    this.formContractFile = l.contractFile ?? '';
    this.formWatchPatterns = (l.watchPatterns ?? []).join(', ');
    this.formTriggerOnlyOnContractChange = Boolean(l.triggerOnlyOnContractChange);
    this.formUseWorktree = l.useWorktree !== false;
    this.formSSHGroups.set([...(l.sshGroups ?? [])]);
    this.formTriggers = (l.triggers ?? []).join(', ');
    this.formCanRequest = (l.canRequest ?? []).join(', ');
    this.formRequireApproval = l.requireApproval;
    this.formAutoBranchPrefix = l.autoBranchPrefix ?? '';
    this.formTargetBranch = l.targetBranch ?? '';
    this.formAutoMergeWhenGreen = l.autoMergeWhenGreen !== false;
    this.formDeployMode = l.deployMode ?? '';
    this.formDeployEnvironment = l.deployEnvironment ?? 'dev';
    this.formDeployTarget = l.deployTarget ?? '';
    this.formDeployPreCommand = l.deployPreCommand ?? '';
    this.formDeployCommand = l.deployCommand ?? '';
    this.formDeployHealthCheckUrl = l.deployHealthCheckUrl ?? '';
    this.formDeployRollbackCommand = l.deployRollbackCommand ?? '';
    this.formDeployAfterMerge = Boolean(l.deployAfterMerge);
    this.formAutoDeploy = Boolean(l.autoDeploy);
    this.formAutoCleanupAfterDeploy = Boolean(l.autoCleanupAfterDeploy);
    this.formDeployProfiles.set((l.deployProfiles ?? []).map((p) => ({ ...p })));
    this.formMaxHops = l.maxHops || 2;
  }

  onLayerRemoved(removedId: string): void {
    if (this.formId().trim() === removedId) {
      this.resetForm();
      return;
    }
    this.formDependsOn = this.formDependsOn.filter((id) => id !== removedId);
    this.formTriggers = splitCSV(this.formTriggers)
      .filter((id) => id !== removedId)
      .join(', ');
    this.formCanRequest = splitCSV(this.formCanRequest)
      .filter((id) => id !== removedId)
      .join(', ');
  }

  upsertLayerFromForm(): void {
    const id = this.formId().trim();
    if (!id) {
      this.toast.error('Bitte eine eindeutige Layer-ID angeben.');
      return;
    }
    const role = this.formRole.trim();
    let access = this.formAccess.trim();
    if (!access && role === 'orchestrator') {
      access = 'read-only';
    }
    const cfg: LayerConfig = {
      id,
      name: this.formName.trim() || id,
      role,
      rolePrompt: this.formRolePrompt.trim(),
      agentProfile: this.formAgentProfile.trim() || undefined,
      access: access || undefined,
      path: this.formPath.trim() || '.',
      provider: this.formProvider.trim(),
      model: this.formModel.trim(),
      effort: this.formEffort.trim(),
      retryModel: this.formRetryModel.trim(),
      postHook: this.formPostHook.trim(),
      contractFile: this.formContractFile.trim(),
      watchPatterns: splitCSV(this.formWatchPatterns),
      triggerOnlyOnContractChange: this.formTriggerOnlyOnContractChange,
      useWorktree: access === 'read-only' ? false : this.formUseWorktree,
      sshGroups: [...this.formSSHGroups()],
      triggers: splitCSV(this.formTriggers),
      dependsOn: this.formDependsOn.length > 0 ? [...this.formDependsOn] : undefined,
      canRequest: splitCSV(this.formCanRequest),
      requireApproval: this.formRequireApproval,
      autoBranchPrefix: this.formAutoBranchPrefix.trim(),
      targetBranch: this.formTargetBranch.trim() || undefined,
      autoMergeWhenGreen: this.formAutoMergeWhenGreen,
      deployMode: this.formDeployMode || undefined,
      deployEnvironment:
        this.formDeployMode === 'ssh' || this.formDeployMode === 'gitlab-ci'
          ? this.formDeployEnvironment.trim() || 'dev'
          : undefined,
      deployTarget:
        this.formDeployMode === 'ssh' || this.formDeployMode === 'webhook'
          ? this.formDeployTarget.trim() || undefined
          : undefined,
      deployPreCommand:
        this.formDeployMode === 'ssh' ? this.formDeployPreCommand.trim() || undefined : undefined,
      deployCommand:
        this.formDeployMode === 'ssh' ? this.formDeployCommand.trim() || undefined : undefined,
      deployHealthCheckUrl:
        this.formDeployMode === 'ssh'
          ? this.formDeployHealthCheckUrl.trim() || undefined
          : undefined,
      deployRollbackCommand:
        this.formDeployMode === 'ssh'
          ? this.formDeployRollbackCommand.trim() || undefined
          : undefined,
      deployAfterMerge: this.formDeployMode === 'ssh' ? this.formDeployAfterMerge : false,
      autoDeploy:
        this.formDeployMode === 'ssh' || this.formDeployMode === 'gitlab-ci'
          ? this.formAutoDeploy
          : false,
      autoCleanupAfterDeploy:
        this.formDeployMode === 'ssh' || this.formDeployMode === 'gitlab-ci'
          ? this.formAutoCleanupAfterDeploy
          : false,
      deployProfiles:
        this.formDeployProfiles().length > 0
          ? this.formDeployProfiles().map((p) => ({
              ...p,
              environment: (p.environment ?? '').trim() || 'prod',
              targetBranch: (p.targetBranch ?? '').trim() || undefined,
              target: (p.target ?? '').trim() || undefined,
              command: (p.command ?? '').trim() || undefined,
            }))
          : undefined,
      maxHops: Number(this.formMaxHops) || 2,
    };

    this.resetForm();
    this.upsertLayer.emit(cfg);
  }

  resetForm(): void {
    this.editingExisting.set(false);
    this.formId.set('');
    this.formName = '';
    this.formRole = '';
    this.formRolePrompt = '';
    this.formAccess = '';
    this.formAgentProfile = '';
    this.formDependsOn = [];
    this.formPath = '.';
    this.formProvider = '';
    this.formModel = '';
    this.formEffort = '';
    this.formRetryModel = '';
    this.formPostHook = '';
    this.formContractFile = 'CONTRACTS.md';
    this.formWatchPatterns = '';
    this.formTriggerOnlyOnContractChange = false;
    this.formUseWorktree = true;
    this.formSSHGroups.set([]);
    this.formTriggers = '';
    this.formCanRequest = '';
    this.formRequireApproval = false;
    this.formAutoBranchPrefix = 'feat/agent-';
    this.formTargetBranch = '';
    this.formAutoMergeWhenGreen = true;
    this.formDeployMode = '';
    this.formDeployEnvironment = 'dev';
    this.formDeployTarget = '';
    this.formDeployPreCommand = '';
    this.formDeployCommand = '';
    this.formDeployHealthCheckUrl = '';
    this.formDeployRollbackCommand = '';
    this.formDeployAfterMerge = false;
    this.formAutoDeploy = false;
    this.formAutoCleanupAfterDeploy = false;
    this.formDeployProfiles.set([]);
    this.formMaxHops = 2;
  }
}
