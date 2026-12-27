import { ChangeDetectionStrategy, Component, computed, input, linkedSignal, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZSkeleton,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import type {
  EnvVarEntry,
  EnvVaultReport,
  EnvVaultSyncResult,
  LayerConfig,
} from '../../core/models';
import {
  ENV_STATUS_OPTIONS,
  EnvStatusFilter,
  EnvVarEditorDraft,
  canDeleteEnvVar,
  envStatusBadge,
  envStatusLabel,
  envVarRowKey,
  filterEnvVars,
  hygieneScoreBadge,
  isEnvStatusFilter,
  isSecretEnvKey,
} from './services-ui.util';

@Component({
  selector: 'app-services-env-hygiene-tab',
  imports: [
    FormsModule,
    ZAlert,
    ZAlertAction,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZSkeleton,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './services-env-hygiene-tab.component.html',
  styleUrl: './services-env-hygiene-tab.component.css',
})
export class ServicesEnvHygieneTabComponent {
  readonly workspaceName = input.required<string>();
  readonly workspaceLayers = input<readonly LayerConfig[]>([]);
  readonly report = input<EnvVaultReport | null>(null);
  readonly loading = input<boolean>(false);
  readonly error = input<string>('');
  readonly syncingEnv = input<boolean>(false);
  readonly syncingEnvExample = input<boolean>(false);
  readonly lastEnvSync = input<EnvVaultSyncResult | null>(null);

  readonly envSearchQuery = input<string>('');
  readonly envStatusFilter = input<EnvStatusFilter>('all');
  readonly selectedEnvLayerId = input<string>('');
  readonly envFilterBySelectedLayer = input<boolean>(false);
  readonly deletingEnvVarKey = input<string>('');

  readonly editorDraft = input.required<EnvVarEditorDraft>();
  readonly savingEnvVar = input<boolean>(false);

  readonly reloadEnv = output<void>();
  readonly syncMissingKeys = output<void>();
  readonly syncToExample = output<void>();
  readonly selectedEnvLayerIdChange = output<string>();
  readonly envFilterBySelectedLayerChange = output<boolean>();
  readonly envSearchQueryChange = output<string>();
  readonly envStatusFilterChange = output<EnvStatusFilter>();

  readonly openNewEditor = output<void>();
  readonly openEntryEditor = output<EnvVarEntry>();
  readonly cancelEditor = output<void>();
  readonly editorDraftChange = output<EnvVarEditorDraft>();
  readonly saveEditor = output<void>();
  readonly deleteVar = output<EnvVarEntry>();

  readonly envStatusOptions = ENV_STATUS_OPTIONS;

  readonly hygieneScoreBadge = hygieneScoreBadge;
  readonly envStatusBadge = envStatusBadge;
  readonly envStatusLabel = envStatusLabel;
  readonly envVarRowKey = envVarRowKey;
  readonly canDeleteEnvVar = canDeleteEnvVar;

  readonly selectedEnvLayerLabel = computed<string>(() => {
    const lid = this.selectedEnvLayerId();
    if (!lid) {
      return `Workspace-Root (${this.workspaceName() || '.'})`;
    }
    const layer = this.workspaceLayers().find((l) => l.id === lid);
    return layer ? `${layer.name}${layer.role ? ' (' + layer.role + ')' : ''}` : lid;
  });

  readonly filteredEnvVars = computed<EnvVarEntry[]>(() =>
    filterEnvVars(this.report()?.variables ?? [], {
      query: this.envSearchQuery(),
      statusFilter: this.envStatusFilter(),
      filterByLayer: this.envFilterBySelectedLayer(),
      selectedLayerId: this.selectedEnvLayerId(),
      layers: this.workspaceLayers(),
    }),
  );

  readonly isEditKeySecret = computed<boolean>(() => {
    const draft = this.editorDraft();
    return isSecretEnvKey(draft.key, draft.forceSecret);
  });

  private readonly localEditorDraft = linkedSignal(() => this.editorDraft());

  updateEditorDraft(patch: Partial<EnvVarEditorDraft>): void {
    const next = { ...this.localEditorDraft(), ...patch };
    this.localEditorDraft.set(next);
    this.editorDraftChange.emit(next);
  }

  onStatusFilterChange(value: string): void {
    if (isEnvStatusFilter(value)) {
      this.envStatusFilterChange.emit(value);
    }
  }

  resetFilters(): void {
    this.envSearchQueryChange.emit('');
    this.envStatusFilterChange.emit('all');
  }
}
