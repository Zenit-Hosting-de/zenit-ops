import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  model,
  output,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZDisclosure,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZToggle,
} from 'zenit-ui';
import {
  LayerConfig,
  LayerExecution,
  LinkedPRsResult,
  LiveLayerSnapshot,
  PipelineDeployLayerResult,
  PipelineDeployResponse,
  PipelineLiveSnapshot,
  PipelineMergeResponse,
  PipelineReview,
  PipelineRun,
  ScheduledTask,
} from '../../core/models';
import {
  computeLiveLayerCost,
  computeLiveRunCost,
  computeRunWorktreeChanges,
  deployDurationLabel,
  deployStatusLabel,
  formatCostUsd,
  hasMergeErrors,
  hasPartialSuccess,
  isRunActive,
  layerBadgeStatus,
  prLinkLabel,
  runBadgeStatus,
  runLayerStats,
} from './pipeline-format.util';

export interface PipelineDeployActionEvent {
  runId: string;
  layerIds?: string[];
  dryRun?: boolean;
  skipWaitForMerge?: boolean;
  asyncMode?: boolean;
  environment?: string;
}

@Component({
  selector: 'app-pipeline-review-tab',
  imports: [
    FormsModule,
    RouterLink,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZDisclosure,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZToggle,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './pipeline-review-tab.component.html',
  styleUrl: './pipeline-review-tab.component.css',
})
export class PipelineReviewTabComponent {
  readonly run = input<PipelineRun | null>(null);
  readonly layers = input<LayerConfig[]>([]);
  readonly configuredDeployLayers = input<LayerConfig[]>([]);
  readonly reviewData = input<PipelineReview | null>(null);
  readonly selectedPRLayerIds = input<string[]>([]);
  readonly lastPRResults = input<LinkedPRsResult | null>(null);
  readonly lastMergeResult = input<PipelineMergeResponse | null>(null);
  readonly lastDeployResult = input<PipelineDeployResponse | null>(null);
  readonly liveSnapshot = input<PipelineLiveSnapshot | null>(null);
  readonly liveLayers = input<LiveLayerSnapshot[]>([]);
  readonly eventAutomations = input<ScheduledTask[]>([]);

  readonly loadingReview = input<boolean>(false);
  readonly mergingWorktrees = input<boolean>(false);
  readonly cleaningWorktrees = input<boolean>(false);
  readonly previewingPRs = input<boolean>(false);
  readonly creatingPRs = input<boolean>(false);
  readonly deployingRun = input<boolean>(false);
  readonly selectedDeployEnv = input<string>('dev');

  readonly prTitlePrefix = model<string>('');
  readonly prDraft = model<boolean>(false);
  readonly prAutoMergeWhenGreen = model<boolean>(true);
  readonly prodReleaseTag = model<string>('');

  readonly reloadReview = output<string>();
  readonly mergeWorktrees = output<string>();
  readonly cleanupWorktrees = output<string>();
  readonly selectDonePRLayers = output<void>();
  readonly selectAllPRLayers = output<void>();
  readonly clearPRLayers = output<void>();
  readonly togglePRLayer = output<{ layerId: string; checked: boolean }>();
  readonly previewPRs = output<string>();
  readonly createPRs = output<string>();
  readonly deployEnvChange = output<string>();
  readonly deployRun = output<PipelineDeployActionEvent>();
  readonly prodRelease = output<{ runId: string; dryRun: boolean }>();

  readonly revStats = computed(() => {
    const r = this.run();
    return r ? runLayerStats(r, this.layers()) : null;
  });

  readonly revWt = computed(() => {
    const r = this.run();
    if (!r) return null;
    return computeRunWorktreeChanges(r, this.reviewData(), r.id, this.liveLayers());
  });

  readonly partialSuccess = computed(() => {
    const r = this.run();
    return r ? hasPartialSuccess(r, this.layers()) : false;
  });

  readonly runCost = computed(() => {
    const r = this.run();
    return r ? computeLiveRunCost(this.liveSnapshot(), r) : 0;
  });

  readonly hasConfiguredDeployLayers = computed(() => this.configuredDeployLayers().length > 0);

  readonly doneChangedReviewLayersCount = computed(() => {
    const rev = this.reviewData();
    const r = this.run();
    if (!rev || !r) return 0;
    return (rev.layers ?? []).filter(
      (lr) => lr.hasChanges && r.layers?.[lr.layerId]?.status === 'DONE',
    ).length;
  });

  readonly canCreateOrPreviewPRs = computed(() => {
    const rev = this.reviewData();
    const r = this.run();
    if (!rev || !r || rev.runId !== r.id) {
      return true;
    }
    return this.selectedPRLayerIds().length > 0;
  });

  readonly prActionTargetCount = computed(() => {
    const rev = this.reviewData();
    const r = this.run();
    if (rev && r && rev.runId === r.id) {
      return this.selectedPRLayerIds().length;
    }
    return rev?.changedRepos ?? 0;
  });

  readonly primaryProdLayerId = computed(() => {
    const list = this.configuredDeployLayers();
    const withProd = list.find((l) =>
      (l.deployProfiles ?? []).some((p) => (p.environment || '').toLowerCase() === 'prod'),
    );
    if (withProd) return withProd.id;
    const sshLayer = list.find((l) => l.deployMode === 'ssh');
    return sshLayer?.id ?? list[0]?.id ?? '';
  });

  readonly isRunActive = isRunActive;
  readonly runBadgeStatus = runBadgeStatus;
  readonly layerBadgeStatus = layerBadgeStatus;
  readonly formatCostUsd = formatCostUsd;
  readonly prLinkLabel = prLinkLabel;
  readonly deployStatusLabel = deployStatusLabel;
  readonly deployDurationLabel = deployDurationLabel;
  readonly hasMergeErrors = hasMergeErrors;

  isPRLayerSelected(layerId: string): boolean {
    return this.selectedPRLayerIds().includes(layerId);
  }

  liveLayerCost(runId: string, layerId: string, exec?: LayerExecution | null): number {
    return computeLiveLayerCost(this.liveSnapshot(), runId, layerId, exec);
  }

  deployResultForLayer(
    r: PipelineRun,
    layerId: string,
    env = 'dev',
  ): PipelineDeployLayerResult | null {
    const wanted = env.toLowerCase();
    const matchesEnv = (res: PipelineDeployLayerResult) =>
      res.layerId === layerId && (res.environment ?? 'dev').toLowerCase() === wanted;
    const live = this.lastDeployResult();
    if (live && live.runId === r.id) {
      const hit = live.results.find(matchesEnv);
      if (hit) return hit;
    }
    const persisted =
      (r as PipelineRun & { deployResults?: PipelineDeployLayerResult[] }).deployResults ?? [];
    return persisted.find(matchesEnv) ?? null;
  }

  hasDeployedEnv(r: PipelineRun, env: string): boolean {
    const target = env.toLowerCase();
    const persisted =
      (r as PipelineRun & { deployResults?: PipelineDeployLayerResult[] }).deployResults ?? [];
    const live = this.lastDeployResult();
    const all = live && live.runId === r.id ? [...live.results, ...persisted] : persisted;
    return all.some(
      (res) =>
        (res.environment ?? 'dev').toLowerCase() === target &&
        (res.status === 'deployed' || res.status === 'ci_triggered'),
    );
  }
}
