import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZIcon,
  ZSelect,
} from 'zenit-ui';
import type { ModelOption, ProviderStatus, WorktreeInfo } from '../../core/models';
import { WorktreeAgentFormComponent } from './worktree-agent-form.component';
import { WorktreePrFormComponent } from './worktree-pr-form.component';
import {
  CreatedWorktreePR,
  MERGE_STRATEGY_OPTIONS,
  WorktreeAgentFormState,
  WorktreeMergeFormState,
  WorktreeMergeStrategy,
  WorktreePrFormState,
  formatWorktreeTimestamp,
  isWorktreeDirty,
  isWorktreeMergeStrategy,
  shortSha,
} from './worktrees-ui.util';

@Component({
  selector: 'app-worktree-card',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZIcon,
    ZSelect,
    WorktreeAgentFormComponent,
    WorktreePrFormComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './worktree-card.component.html',
  styleUrl: './worktree-card.component.css',
})
export class WorktreeCardComponent {
  readonly worktree = input.required<WorktreeInfo>();
  readonly mergeConfig = input.required<WorktreeMergeFormState>();
  readonly agentOpen = input.required<boolean>();
  readonly agentForm = input.required<WorktreeAgentFormState>();
  readonly defaultProviderLabel = input.required<string>();
  readonly availableProviders = input.required<readonly ProviderStatus[]>();
  readonly availableModels = input.required<readonly ModelOption[]>();
  readonly launchingAgent = input.required<boolean>();
  readonly prOpen = input.required<boolean>();
  readonly prForm = input.required<WorktreePrFormState>();
  readonly creatingPr = input.required<boolean>();
  readonly prError = input.required<string>();
  readonly createdPr = input<CreatedWorktreePR | null>(null);
  readonly loadingDiff = input.required<boolean>();
  readonly merging = input.required<boolean>();
  readonly locking = input.required<boolean>();
  readonly lockDisabled = input.required<boolean>();
  readonly removing = input.required<boolean>();
  readonly forceRemove = input.required<boolean>();
  readonly removeDeleteBranch = input.required<boolean>();

  readonly copyPath = output<void>();
  readonly openDiff = output<void>();
  readonly toggleAgentForm = output<void>();
  readonly closeAgentForm = output<void>();
  readonly agentPromptChange = output<string>();
  readonly agentProviderChange = output<string>();
  readonly agentModelChange = output<string>();
  readonly agentEffortChange = output<string>();
  readonly launchAgent = output<void>();
  readonly togglePrForm = output<void>();
  readonly closePrForm = output<void>();
  readonly prTitleChange = output<string>();
  readonly prBodyChange = output<string>();
  readonly prDraftChange = output<boolean>();
  readonly createPr = output<void>();
  readonly dismissCreatedPr = output<void>();
  readonly mergeStrategyChange = output<WorktreeMergeStrategy>();
  readonly mergeDeleteAfterChange = output<boolean>();
  readonly mergeDeleteBranchChange = output<boolean>();
  readonly mergeWorktree = output<void>();
  readonly toggleLock = output<void>();
  readonly forceRemoveChange = output<boolean>();
  readonly removeDeleteBranchChange = output<boolean>();
  readonly removeWorktree = output<void>();

  readonly mergeStrategyOptions = MERGE_STRATEGY_OPTIONS;
  readonly shortSha = shortSha;
  readonly formatTimestamp = formatWorktreeTimestamp;

  readonly isDirty = computed<boolean>(() => isWorktreeDirty(this.worktree()));

  onMergeStrategyChange(value: string): void {
    if (isWorktreeMergeStrategy(value)) {
      this.mergeStrategyChange.emit(value);
    }
  }
}
