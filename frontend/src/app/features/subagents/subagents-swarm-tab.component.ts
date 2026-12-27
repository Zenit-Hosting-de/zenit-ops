import { ChangeDetectionStrategy, Component, computed, input, linkedSignal, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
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
} from 'zenit-ui';
import {
  SubagentMergeResult,
  SubagentMergeStrategy,
  SubagentRunRecord,
  SubagentWorktreeDiff,
} from '../../core/subagents-api.service';
import { SubagentWorktreeDiffComponent } from './subagent-worktree-diff.component';
import {
  MAX_PARALLEL_SWARM,
  RunFilter,
  SwarmCandidate,
  SwarmLaunchConfig,
  SwarmPresetId,
  accessBadgeStatus,
  filterRuns,
  formatDuration,
  formatModelEffort,
  formatTime,
  hasActiveWorktree,
  isActiveRunStatus,
  modelBadgeStatus,
  runCardClass,
  runElapsedSec,
  runStatusBadge,
  truncateText,
} from './subagents-ui.util';

@Component({
  selector: 'app-subagents-swarm-tab',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZCheckbox,
    ZField,
    ZInput,
    ZSelect,
    ZAlert,
    ZEmptyState,
    ZIcon,
    SubagentWorktreeDiffComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './subagents-swarm-tab.component.html',
  styleUrl: './subagents-swarm-tab.component.css',
})
export class SubagentsSwarmTabComponent {
  readonly workspaceAgentsCount = input.required<number>();
  readonly swarmCandidates = input.required<readonly SwarmCandidate[]>();
  readonly selectedSwarmIds = input.required<readonly string[]>();
  readonly swarmConfig = input.required<SwarmLaunchConfig>();
  readonly launchingSwarm = input.required<boolean>();

  readonly runs = input.required<readonly SubagentRunRecord[]>();
  readonly loadingRuns = input.required<boolean>();
  readonly runFilter = input.required<RunFilter>();
  readonly cancelingRunId = input.required<string>();
  readonly loadingDiffRunId = input.required<string>();
  readonly mergingRunId = input.required<string>();
  readonly cleaningRunId = input.required<string>();
  readonly activeDiff = input<SubagentWorktreeDiff | null>(null);
  readonly mergeStrategies = input.required<Record<string, SubagentMergeStrategy>>();
  readonly mergeResults = input.required<Record<string, SubagentMergeResult>>();
  readonly expandedOutputs = input.required<ReadonlySet<string>>();
  readonly nowTick = input.required<number>();

  readonly selectPreset = output<SwarmPresetId>();
  readonly clearSelection = output<void>();
  readonly toggleSelection = output<{ id: string; checked: boolean }>();
  readonly swarmConfigChange = output<SwarmLaunchConfig>();
  readonly launchSwarm = output<void>();

  readonly refreshRuns = output<boolean>();
  readonly runFilterChange = output<RunFilter>();
  readonly cancelRun = output<string>();
  readonly openWorktreeDiff = output<string>();
  readonly closeDiffPanel = output<void>();
  readonly mergeStrategyChange = output<{ runId: string; strategy: string }>();
  readonly mergeWorktree = output<string>();
  readonly cleanupWorktree = output<string>();
  readonly toggleOutputExpanded = output<string>();

  readonly maxParallelSwarm = MAX_PARALLEL_SWARM;

  readonly activeRunsCount = computed<number>(
    () => this.runs().filter((r) => isActiveRunStatus(r.status)).length,
  );

  readonly completedRunsCount = computed<number>(
    () => this.runs().filter((r) => r.status === 'COMPLETED').length,
  );

  readonly failedRunsCount = computed<number>(
    () => this.runs().filter((r) => r.status === 'FAILED' || r.status === 'CANCELED').length,
  );

  readonly worktreeRunsCount = computed<number>(
    () => this.runs().filter((r) => hasActiveWorktree(r)).length,
  );

  readonly hasActiveRuns = computed<boolean>(() => this.activeRunsCount() > 0);

  readonly filteredRuns = computed<SubagentRunRecord[]>(() =>
    filterRuns(this.runs(), this.runFilter()),
  );

  readonly isActiveRunStatus = isActiveRunStatus;
  readonly hasActiveWorktree = hasActiveWorktree;
  readonly accessBadgeStatus = accessBadgeStatus;
  readonly modelBadgeStatus = modelBadgeStatus;
  readonly formatModelEffort = formatModelEffort;
  readonly runStatusBadge = runStatusBadge;
  readonly runCardClass = runCardClass;
  readonly runElapsedSec = runElapsedSec;
  readonly formatDuration = formatDuration;
  readonly formatTime = formatTime;
  readonly truncateText = truncateText;

  private readonly localSwarmConfig = linkedSignal(() => this.swarmConfig());

  patchSwarmConfig(patch: Partial<SwarmLaunchConfig>): void {
    const next = { ...this.localSwarmConfig(), ...patch };
    this.localSwarmConfig.set(next);
    this.swarmConfigChange.emit(next);
  }

  applySwarmModelPreset(provider: string, model: string, effort: string): void {
    this.patchSwarmConfig({ provider, model, effort });
  }

  getMergeStrategy(runId: string): SubagentMergeStrategy {
    return this.mergeStrategies()[runId] ?? 'no-ff';
  }

  onSwarmPromptKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
      event.preventDefault();
      if (!this.launchingSwarm() && this.selectedSwarmIds().length > 0) {
        this.launchSwarm.emit();
      }
    }
  }
}
