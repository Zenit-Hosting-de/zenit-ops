import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  OnDestroy,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { CdkMenuTrigger } from '@angular/cdk/menu';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZDialog,
  ZDisclosure,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTabGroup,
  ZTabPanel,
  ZToast,
  ZToggle,
  Z_MENU,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { AutopilotApiService } from '../../core/autopilot-api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import {
  BusEvent,
  DirEntry,
  LayerConfig,
  LayerExecution,
  LinkedPRsResult,
  LiveLayerSnapshot,
  OrchestratorPlan,
  PipelineArtifactItem,
  PipelineArtifactsResponse,
  PipelineDeployLayerResult,
  PipelineDeployResponse,
  PipelineLiveSnapshot,
  PipelineMergeResponse,
  PipelineReview,
  PipelineRun,
  ProviderStatus,
  RunCostSummary,
  ScheduledTask,
  SSHGroup,
  SSHHost,
  SteuererHubView,
  Workspace,
} from '../../core/models';
import { PipelineAttentionBannersComponent } from './pipeline-attention-banners.component';
import { PipelineConfigTabComponent } from './pipeline-config-tab.component';
import { PipelineLiveTelemetryComponent } from './pipeline-live-telemetry.component';
import {
  PipelineDeployActionEvent,
  PipelineReviewTabComponent,
} from './pipeline-review-tab.component';
import { PipelineSteuererHubComponent } from './pipeline-steuerer-hub.component';
import { PipelinePrReviewTabComponent } from './pr-review-tab.component';
import {
  LiveEventTypeFilter,
  RunLayerStats,
  RunWorktreeChangesSummary,
  artifactKey,
  buildLiveLayersList,
  canResumeRun,
  computeLayerTokensTooltip,
  computeLiveElapsedSec,
  computeLiveIdleSec,
  computeLiveLayerActivityMsg,
  computeLiveLayerChangedCount,
  computeLiveLayerCost,
  computeLiveLayerEventCount,
  computeLiveLayerPhase,
  computeLiveLayerTokens,
  computeLiveLayerToolCount,
  computeLiveRunCost,
  computeLiveRunCostSummary,
  computeLiveRunDurationSec,
  computeLiveRunTotalTokens,
  computeRunWorktreeChanges,
  connectorSymbol,
  eventBelongsToRun,
  eventLayerId,
  failedLayersCount,
  filterConfiguredDeployLayers,
  formatCostUsd,
  formatDuration,
  formatModelEffort,
  formatSec,
  formatTokens,
  hasPartialSuccess,
  isLongSubtaskPrompt,
  isRunActive,
  isVerifierChangesRequested,
  layerBadgeStatus,
  modelBadgeStatus,
  nodeClass,
  phaseBadgeStatus,
  phaseLabel,
  roundPct,
  runAutoMergeTarget,
  runBadgeStatus,
  runLayerStats,
  runReviewFindings,
  verifierBadgeStatus,
} from './pipeline-format.util';
import {
  PIPELINE_PRESET_DEFINITIONS,
  PipelinePresetKind,
  ResolvedPresetPaths,
  applyAutoDetectedPaths,
  buildPresetByKind,
  buildQuickWorkerUpdate,
  resolvePresetPathsFromEntries,
} from './pipeline-presets.util';

@Component({
  selector: 'app-pipelines',
  imports: [
    FormsModule,
    RouterLink,
    CdkMenuTrigger,
    Z_MENU,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZCheckbox,
    ZDisclosure,
    ZField,
    ZInput,
    ZSelect,
    ZToggle,
    ZAlert,
    ZEmptyState,
    ZTabGroup,
    ZTabPanel,
    ZIcon,
    PipelineAttentionBannersComponent,
    PipelineSteuererHubComponent,
    PipelineLiveTelemetryComponent,
    PipelineReviewTabComponent,
    PipelinePrReviewTabComponent,
    PipelineConfigTabComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './pipelines.component.html',
  styleUrl: './pipelines.component.css',
})
export class PipelinesComponent implements OnDestroy {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly autopilotApi = inject(AutopilotApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  private readonly destroyRef = inject(DestroyRef);
  private readonly configTab = viewChild(PipelineConfigTabComponent);

  activeTab = 'live';
  readonly layers = signal<LayerConfig[]>([]);
  readonly providers = signal<ProviderStatus[]>([]);
  readonly sshGroups = signal<SSHGroup[]>([]);
  readonly sshHosts = signal<SSHHost[]>([]);
  readonly selectedRunId = signal<string>('');
  readonly showStartForm = signal<boolean>(false);
  readonly showResumeForm = signal<boolean>(false);
  readonly expandedSubtaskLayers = signal<Record<string, boolean>>({});
  readonly starting = signal<boolean>(false);
  readonly acting = signal<boolean>(false);
  readonly savingLayers = signal<boolean>(false);
  readonly loadingReview = signal<boolean>(false);
  readonly previewingPRs = signal<boolean>(false);
  readonly creatingPRs = signal<boolean>(false);
  readonly mergingWorktrees = signal<boolean>(false);
  readonly deployingRun = signal<boolean>(false);
  readonly cleaningWorktrees = signal<boolean>(false);
  readonly reviewData = signal<PipelineReview | null>(null);
  readonly selectedPRLayerIds = signal<string[]>([]);
  readonly prSelectionCustomized = signal<boolean>(false);
  readonly lastPRResults = signal<LinkedPRsResult | null>(null);
  readonly lastMergeResult = signal<PipelineMergeResponse | null>(null);
  readonly lastDeployResult = signal<PipelineDeployResponse | null>(null);

  // Live observability state
  readonly liveSnapshot = signal<PipelineLiveSnapshot | null>(null);
  readonly loadingLive = signal<boolean>(false);
  readonly liveLayerFilter = signal<string>('');
  readonly liveTypeFilter = signal<LiveEventTypeFilter>('all');
  readonly nowTick = signal<number>(Date.now());
  private liveClockTimer: ReturnType<typeof setInterval> | null = null;
  private livePollTimer: ReturnType<typeof setInterval> | null = null;
  private deployPollTimer: ReturnType<typeof setInterval> | null = null;

  startLayer = '';
  ticketPrompt = '';
  autoRetry = true;
  useWorktrees = true;
  autoPlan = true;
  enableVerifier = true;
  strictOutcome = false;
  autoCreatePRs = true;
  autoPRDraft = false;
  autoMergeToDevelop = false;
  autoMergeTargetBranch = 'develop';
  protectedBranchesText = 'main, master, prod, production, release/*, hotfix/*';
  maxVerifierFixLoops = 1;

  // Pipeline Artifacts inspector state
  readonly artifactsOpen = signal<boolean>(false);
  readonly loadingArtifacts = signal<boolean>(false);
  readonly artifactsError = signal<string>('');
  readonly pipelineArtifacts = signal<PipelineArtifactsResponse | null>(null);
  readonly expandedArtifactKeys = signal<Record<string, boolean>>({});
  private artifactsRunId = '';

  readonly prePlanning = signal(false);
  readonly prePlanPreview = signal<OrchestratorPlan | null>(null);
  readonly humanAnswerDrafts = signal<Record<string, string>>({});
  readonly continuationNote = signal<string>('');
  readonly prTitlePrefix = signal<string>('');
  readonly prDraft = signal<boolean>(false);
  readonly prAutoMergeWhenGreen = signal<boolean>(true);
  readonly selectedDeployEnv = signal<string>('dev');
  readonly eventAutomations = signal<ScheduledTask[]>([]);
  readonly prodReleaseTag = signal<string>('');

  readonly configuredDeployLayers = computed<LayerConfig[]>(() =>
    filterConfiguredDeployLayers(this.layers()),
  );

  readonly resolvedProviders = computed<ProviderStatus[]>(() =>
    this.providers().length > 0 ? this.providers() : this.state.providers(),
  );

  readonly defaultProviderId = computed<string>(
    () =>
      this.state.selectedWorkspace()?.defaultProvider || this.state.activeProvider() || '',
  );

  readonly hubLayer = computed<LayerConfig | null>(() => {
    return (
      this.layers().find((l) => {
        const r = (l.role ?? '').toLowerCase();
        return r === 'orchestrator' || r === 'hub' || r === 'controller' || r === 'master';
      }) ?? null
    );
  });

  readonly activeRun = computed<PipelineRun | null>(() => {
    const runs = this.state.activePipelineRuns();
    if (!runs.length) return null;
    const id = this.selectedRunId();
    return runs.find((r) => r.id === id) ?? runs[0];
  });

  readonly isStartFormOpen = computed<boolean>(
    () => this.showStartForm() || this.state.activePipelineRuns().length === 0,
  );

  readonly activeHubView = computed<SteuererHubView | null>(() => {
    const run = this.activeRun();
    if (!run) return null;
    const snap = this.liveSnapshot();
    if (snap && snap.runId === run.id && snap.hubView) {
      return snap.hubView;
    }
    return run.hubView ?? null;
  });

  readonly maxHopsPreview = computed<number>(() => {
    const list = this.layers();
    if (!list.length) return 2;
    return list[0].maxHops || 2;
  });

  readonly liveLayersList = computed<LiveLayerSnapshot[]>(() =>
    buildLiveLayersList(this.liveSnapshot(), this.activeRun(), this.nowTick()),
  );

  readonly totalLiveChangedFiles = computed<number>(() =>
    this.liveLayersList().reduce((acc, l) => acc + (l.changedFiles?.length ?? 0), 0),
  );

  readonly liveOutputTailLines = computed<string[]>(() => {
    const filterLayer = this.liveLayerFilter();
    const layers = this.liveLayersList();
    const lines: string[] = [];
    for (const ll of layers) {
      if (filterLayer && ll.layerId !== filterLayer) continue;
      for (const line of ll.outputTail ?? []) {
        lines.push(`[${ll.layerId}] ${line}`);
      }
    }
    return lines.slice(-60);
  });

  readonly liveFeedEvents = computed<BusEvent[]>(() => {
    const run = this.activeRun();
    if (!run) return [];
    const byId = new Map<string, BusEvent>();

    const snap = this.liveSnapshot();
    if (snap && snap.runId === run.id) {
      for (const ev of snap.recentEvents ?? []) {
        if (ev?.id) byId.set(ev.id, ev);
      }
    }

    for (const ev of this.state.activeEvents()) {
      if (!ev?.id) continue;
      if (eventBelongsToRun(ev, run.id)) {
        byId.set(ev.id, ev);
      }
    }

    return Array.from(byId.values())
      .sort((a, b) => new Date(b.timestamp).getTime() - new Date(a.timestamp).getTime())
      .slice(0, 200);
  });

  readonly filteredLiveEvents = computed<BusEvent[]>(() => {
    const layerFilter = this.liveLayerFilter();
    const typeFilter = this.liveTypeFilter();
    return this.liveFeedEvents().filter((ev) => {
      if (layerFilter && eventLayerId(ev) !== layerFilter) {
        return false;
      }
      switch (typeFilter) {
        case 'tools':
          return ev.type === 'tool_call' || Boolean(ev.data?.['toolName']);
        case 'output':
          return ev.type === 'chat' || ev.type === 'stdout';
        case 'files':
          return Boolean(ev.data?.['liveFiles']) || Boolean(ev.data?.['changedFiles']);
        case 'errors':
          return ev.type === 'error' || ev.type === 'stderr';
        case 'metrics':
          return ev.type === 'metric' || Boolean(ev.data?.['liveHeartbeat']);
        default:
          return true;
      }
    });
  });

  // Template helper bindings from pure utility module
  readonly runAutoMergeTarget = runAutoMergeTarget;
  readonly isLongSubtaskPrompt = isLongSubtaskPrompt;
  readonly formatDuration = formatDuration;
  readonly formatTokens = formatTokens;
  readonly formatCostUsd = formatCostUsd;
  readonly roundPct = roundPct;
  readonly phaseLabel = phaseLabel;
  readonly phaseBadgeStatus = phaseBadgeStatus;
  readonly modelBadgeStatus = modelBadgeStatus;
  readonly formatModelEffort = formatModelEffort;
  readonly connectorSymbol = connectorSymbol;
  readonly isRunActive = isRunActive;
  readonly canResumeRun = canResumeRun;
  readonly isVerifierChangesRequested = isVerifierChangesRequested;
  readonly verifierBadgeStatus = verifierBadgeStatus;
  readonly runReviewFindings = runReviewFindings;
  readonly failedLayersCount = failedLayersCount;
  readonly nodeClass = nodeClass;
  readonly layerBadgeStatus = layerBadgeStatus;
  readonly runBadgeStatus = runBadgeStatus;
  readonly formatSec = formatSec;

  private lastWorkspaceId: string | null = null;
  private lastLiveRunKey = '';
  private livePollInFlight = false;
  private liveSnapshotSeq = 0;
  private workspaceDataSeq = 0;
  private artifactsSeq = 0;
  private reviewSeq = 0;
  private readonly pendingTimeouts = new Set<ReturnType<typeof setTimeout>>();
  private visibilityListenerAttached = false;

  private readonly onVisibilityChange = (): void => {
    if (typeof document === 'undefined') return;
    if (document.hidden) {
      this.stopLiveTimers();
    } else {
      this.nowTick.set(Date.now());
      this.startLiveTimers();
      const ws = this.state.selectedWorkspace();
      const run = this.activeRun();
      if (ws && run && run.status === 'RUNNING' && !this.livePollInFlight) {
        void this.loadLiveSnapshot(ws.id, run.id, false);
      }
    }
  };

  constructor() {
    this.destroyRef.onDestroy(() => {
      for (const id of this.pendingTimeouts) {
        clearTimeout(id);
      }
      this.pendingTimeouts.clear();
    });

    void this.loadProviders();
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      untracked(() => {
        if (wsId === this.lastWorkspaceId) return;
        this.lastWorkspaceId = wsId;
        this.showStartForm.set(false);
        this.showResumeForm.set(false);
        this.expandedSubtaskLayers.set({});
        this.lastPRResults.set(null);
        this.lastMergeResult.set(null);
        this.selectedPRLayerIds.set([]);
        this.prSelectionCustomized.set(false);
        this.workspaceDataSeq++;
        this.artifactsSeq++;
        this.reviewSeq++;
        this.loadingArtifacts.set(false);
        this.loadingReview.set(false);
        if (wsId) {
          void this.loadWorkspacePipelineData(wsId);
          void this.loadEventAutomations(wsId);
        } else {
          this.layers.set([]);
          this.eventAutomations.set([]);
          this.reviewData.set(null);
          this.liveSnapshot.set(null);
        }
      });
    });

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      const run = this.activeRun();
      untracked(() => {
        const layerSig = run
          ? Object.entries(run.layers ?? {})
              .map(([id, le]) => `${id}:${le.status}:${le.hookStatus ?? ''}:${le.finishedAt ?? ''}`)
              .sort()
              .join(',')
          : '';
        const runKey = wsId && run ? `${wsId}:${run.id}:${run.status}:${layerSig}` : '';
        if (runKey === this.lastLiveRunKey) return;
        const isStatusTransition =
          Boolean(wsId && run) && this.lastLiveRunKey.startsWith(`${wsId}:${run!.id}:`);
        this.lastLiveRunKey = runKey;
        if (wsId && run) {
          void this.loadLiveSnapshot(wsId, run.id, false, isStatusTransition);
        } else {
          this.liveSnapshot.set(null);
        }
      });
    });

    if (typeof document !== 'undefined') {
      document.addEventListener('visibilitychange', this.onVisibilityChange);
      this.visibilityListenerAttached = true;
    }
    if (typeof document === 'undefined' || !document.hidden) {
      this.startLiveTimers();
    }
  }

  private scheduleTimeout(fn: () => void, ms: number): void {
    const id = setTimeout(() => {
      this.pendingTimeouts.delete(id);
      fn();
    }, ms);
    this.pendingTimeouts.add(id);
  }

  private startLiveTimers(): void {
    if (typeof document !== 'undefined' && document.hidden) return;
    if (!this.liveClockTimer) {
      this.liveClockTimer = setInterval(() => {
        if (typeof document !== 'undefined' && document.hidden) return;
        if (this.activeRun()?.status === 'RUNNING') {
          this.nowTick.set(Date.now());
        }
      }, 1000);
    }

    if (!this.livePollTimer) {
      this.livePollTimer = setInterval(() => {
        if (typeof document !== 'undefined' && document.hidden) return;
        if (this.livePollInFlight) return;
        const ws = this.state.selectedWorkspace();
        const run = this.activeRun();
        if (ws && run && run.status === 'RUNNING') {
          void this.loadLiveSnapshot(ws.id, run.id, false);
        }
      }, 4000);
    }
  }

  private stopLiveTimers(): void {
    if (this.liveClockTimer) {
      clearInterval(this.liveClockTimer);
      this.liveClockTimer = null;
    }
    if (this.livePollTimer) {
      clearInterval(this.livePollTimer);
      this.livePollTimer = null;
    }
  }

  ngOnDestroy(): void {
    this.stopLiveTimers();
    this.stopDeployPhasePolling();
    if (this.visibilityListenerAttached && typeof document !== 'undefined') {
      document.removeEventListener('visibilitychange', this.onVisibilityChange);
      this.visibilityListenerAttached = false;
    }
  }

  toggleStartForm(): void {
    if (this.state.activePipelineRuns().length === 0) {
      this.showStartForm.set(true);
      return;
    }
    this.showStartForm.update((open) => !open);
  }

  toggleResumeForm(): void {
    this.showResumeForm.update((open) => !open);
  }

  isSubtaskExpanded(layerId: string): boolean {
    return Boolean(this.expandedSubtaskLayers()[layerId]);
  }

  toggleSubtaskExpanded(layerId: string): void {
    this.expandedSubtaskLayers.update((prev) => ({
      ...prev,
      [layerId]: !prev[layerId],
    }));
  }

  isDuplicatePlanRationale(planRationale: string | undefined): boolean {
    const hubRationale = this.activeHubView()?.planRationale?.trim();
    const candidate = planRationale?.trim();
    if (!hubRationale || !candidate) return false;
    return hubRationale === candidate;
  }

  shouldHideOrganisatorPlan(run: PipelineRun | null | undefined): boolean {
    if (!run?.plan) return false;
    const hubRationale = this.activeHubView()?.planRationale?.trim();
    if (!hubRationale) return false;
    const planRationale = run.plan.rationale?.trim();
    return !planRationale || planRationale === hubRationale;
  }

  // Metric & state wrappers bound to liveSnapshot/nowTick signals
  liveElapsedSec(layerId: string, exec?: LayerExecution | null): number {
    return computeLiveElapsedSec(this.liveSnapshot(), this.nowTick(), layerId, exec);
  }

  liveIdleSec(layerId: string, exec?: LayerExecution | null): number {
    return computeLiveIdleSec(this.liveSnapshot(), this.nowTick(), layerId, exec);
  }

  liveLayerEventCount(layerId: string, exec?: LayerExecution | null): number {
    return computeLiveLayerEventCount(this.liveSnapshot(), layerId, exec);
  }

  liveLayerToolCount(layerId: string, exec?: LayerExecution | null): number {
    return computeLiveLayerToolCount(this.liveSnapshot(), layerId, exec);
  }

  liveLayerChangedCount(layerId: string, exec?: LayerExecution | null): number {
    return computeLiveLayerChangedCount(this.liveSnapshot(), layerId, exec);
  }

  liveLayerActivityMsg(layerId: string, exec?: LayerExecution | null): string {
    return computeLiveLayerActivityMsg(this.liveSnapshot(), layerId, exec);
  }

  liveLayerPhase(layerId: string, exec?: LayerExecution | null): string {
    const run = this.activeRun();
    return computeLiveLayerPhase(this.liveSnapshot(), run?.id ?? '', layerId, exec);
  }

  liveLayerTokens(layerId: string, exec?: LayerExecution | null): number {
    const run = this.activeRun();
    return computeLiveLayerTokens(this.liveSnapshot(), run?.id ?? '', layerId, exec);
  }

  layerTokensTooltip(layerId: string, exec?: LayerExecution | null): string {
    const run = this.activeRun();
    return computeLayerTokensTooltip(this.liveSnapshot(), run?.id ?? '', layerId, exec);
  }

  liveLayerCost(layerId: string, exec?: LayerExecution | null): number {
    const run = this.activeRun();
    return computeLiveLayerCost(this.liveSnapshot(), run?.id ?? '', layerId, exec);
  }

  liveRunDurationSec(run: PipelineRun): number {
    return computeLiveRunDurationSec(this.liveSnapshot(), run, this.nowTick());
  }

  liveRunTotalTokens(run: PipelineRun): number {
    return computeLiveRunTotalTokens(this.liveSnapshot(), run);
  }

  liveRunCostSummary(run: PipelineRun): RunCostSummary | null {
    return computeLiveRunCostSummary(this.liveSnapshot(), run);
  }

  liveRunCost(run: PipelineRun): number {
    return computeLiveRunCost(this.liveSnapshot(), run);
  }

  runLayerStats(run: PipelineRun): RunLayerStats {
    return runLayerStats(run, this.layers());
  }

  hasPartialSuccess(run: PipelineRun): boolean {
    return hasPartialSuccess(run, this.layers());
  }

  runWorktreeChanges(run: PipelineRun): RunWorktreeChangesSummary {
    return computeRunWorktreeChanges(
      run,
      this.reviewData(),
      this.activeRun()?.id ?? null,
      this.liveLayersList(),
    );
  }

  layerExec(layerId: string): LayerExecution | null {
    const run = this.activeRun();
    if (!run?.layers) return null;
    return run.layers[layerId] ?? null;
  }

  async loadLiveSnapshot(
    workspaceId: string,
    runId: string,
    showSpinner = false,
    force = false,
  ): Promise<void> {
    if (!workspaceId || !runId) return;
    if (!showSpinner && !force && this.livePollInFlight) return;
    const seq = ++this.liveSnapshotSeq;
    this.livePollInFlight = true;
    if (showSpinner) this.loadingLive.set(true);
    try {
      const snap = await this.api.getPipelineLive(workspaceId, runId);
      if (seq === this.liveSnapshotSeq && this.activeRun()?.id === runId) {
        this.liveSnapshot.set(snap);
      }
    } catch {
      // keep previous snapshot on transient errors
    } finally {
      if (seq === this.liveSnapshotSeq) {
        this.livePollInFlight = false;
      }
      if (showSpinner) this.loadingLive.set(false);
    }
  }

  async refreshLiveNow(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const run = this.activeRun();
    if (!ws || !run) return;
    this.nowTick.set(Date.now());
    await this.loadLiveSnapshot(ws.id, run.id, true);
  }

  async loadProviders(): Promise<void> {
    try {
      const res = await this.api.getProviders();
      this.providers.set(res.providers ?? []);
    } catch {
      const cached = this.state.providers();
      if (cached.length > 0) {
        this.providers.set(cached);
      }
    }
  }

  async loadWorkspacePipelineData(workspaceId: string): Promise<void> {
    const seq = ++this.workspaceDataSeq;
    try {
      const [layerRes, sshRes, hostRes] = await Promise.all([
        this.api.getLayers(workspaceId),
        this.api.listSSHGroups().catch(() => ({ groups: [] as SSHGroup[] })),
        this.api.listSSHHosts().catch(() => ({ hosts: [] as SSHHost[] })),
        this.state.loadPipelineRuns(workspaceId),
        this.providers().length === 0 ? this.loadProviders() : Promise.resolve(),
      ]);
      if (seq !== this.workspaceDataSeq || this.state.selectedWorkspaceIdResolved() !== workspaceId) {
        return;
      }
      this.sshGroups.set(sshRes.groups ?? []);
      this.sshHosts.set(hostRes.hosts ?? []);
      const list = layerRes.layers ?? [];
      this.layers.set(list);
      if (list.length > 0 && !list.some((l) => l.id === this.startLayer)) {
        const hub = list.find((l) => (l.role ?? '').toLowerCase() === 'orchestrator');
        this.startLayer = hub ? hub.id : list[0].id;
      }
    } catch {
      if (seq === this.workspaceDataSeq && this.state.selectedWorkspaceIdResolved() === workspaceId) {
        this.layers.set([]);
      }
    }
  }

  onTabChange(tab: string): void {
    this.activeTab = tab;
    if (tab === 'review') {
      const run = this.activeRun();
      if (run) {
        void this.loadReview(run.id);
      }
    }
  }

  onSelectRun(runId: string): void {
    this.selectedRunId.set(runId);
    this.showResumeForm.set(false);
    this.expandedSubtaskLayers.set({});
    this.lastPRResults.set(null);
    this.lastMergeResult.set(null);
    this.selectedPRLayerIds.set([]);
    this.prSelectionCustomized.set(false);
    this.pipelineArtifacts.set(null);
    this.artifactsError.set('');
    this.expandedArtifactKeys.set({});
    this.artifactsRunId = '';
    this.artifactsSeq++;
    this.reviewSeq++;
    this.loadingArtifacts.set(false);
    this.loadingReview.set(false);
    if (this.artifactsOpen() && runId) {
      void this.loadPipelineArtifacts(runId);
    }
    if (this.activeTab === 'review' && runId) {
      void this.loadReview(runId);
    }
  }

  onArtifactsDisclosureChange(open: boolean, runId: string): void {
    this.artifactsOpen.set(open);
    if (open && runId && (this.artifactsRunId !== runId || !this.pipelineArtifacts())) {
      void this.loadPipelineArtifacts(runId);
    }
  }

  async loadPipelineArtifacts(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !runId) return;
    const wsId = ws.id;
    const seq = ++this.artifactsSeq;
    this.loadingArtifacts.set(true);
    this.artifactsError.set('');
    try {
      const res = await this.api.getPipelineArtifacts(wsId, runId);
      if (
        seq !== this.artifactsSeq ||
        this.state.selectedWorkspaceIdResolved() !== wsId ||
        this.activeRun()?.id !== runId
      ) {
        return;
      }
      this.artifactsRunId = runId;
      this.pipelineArtifacts.set(res);
    } catch (err: unknown) {
      if (
        seq === this.artifactsSeq &&
        this.state.selectedWorkspaceIdResolved() === wsId &&
        this.activeRun()?.id === runId
      ) {
        this.artifactsError.set(
          extractError(err, 'Pipeline-Artefakte konnten nicht geladen werden.'),
        );
      }
    } finally {
      if (seq === this.artifactsSeq) {
        this.loadingArtifacts.set(false);
      }
    }
  }

  toggleArtifactContent(art: PipelineArtifactItem): void {
    const key = artifactKey(art);
    this.expandedArtifactKeys.update((map) => ({ ...map, [key]: !map[key] }));
  }

  openReviewTab(): void {
    this.activeTab = 'review';
    const run = this.activeRun();
    if (run) {
      void this.loadReview(run.id);
    }
  }

  openReviewForDoneLayers(run: PipelineRun): void {
    this.selectedRunId.set(run.id);
    this.prSelectionCustomized.set(false);
    this.activeTab = 'review';
    void this.loadReview(run.id, true);
  }

  private syncDefaultPRLayerSelection(rev: PipelineReview, forceReset = false): void {
    const changedLayers = (rev.layers ?? []).filter((lr) => lr.hasChanges);
    const changedSet = new Set(changedLayers.map((lr) => lr.layerId));

    if (!forceReset && this.prSelectionCustomized()) {
      this.selectedPRLayerIds.update((ids) => ids.filter((id) => changedSet.has(id)));
      return;
    }

    const run = this.activeRun();
    const doneChangedIds = changedLayers
      .filter((lr) => run?.layers?.[lr.layerId]?.status === 'DONE')
      .map((lr) => lr.layerId);

    if (doneChangedIds.length > 0) {
      this.selectedPRLayerIds.set(doneChangedIds);
    } else {
      this.selectedPRLayerIds.set(changedLayers.map((lr) => lr.layerId));
    }
  }

  togglePRLayerSelection(layerId: string, checked: boolean): void {
    this.prSelectionCustomized.set(true);
    this.selectedPRLayerIds.update((list) => {
      if (checked) {
        return list.includes(layerId) ? list : [...list, layerId];
      }
      return list.filter((id) => id !== layerId);
    });
  }

  selectDoneChangedLayers(): void {
    const rev = this.reviewData();
    const run = this.activeRun();
    if (!rev || !run) return;
    this.prSelectionCustomized.set(true);
    const ids = (rev.layers ?? [])
      .filter((lr) => lr.hasChanges && run.layers?.[lr.layerId]?.status === 'DONE')
      .map((lr) => lr.layerId);
    this.selectedPRLayerIds.set(ids);
  }

  selectAllChangedLayers(): void {
    const rev = this.reviewData();
    if (!rev) return;
    this.prSelectionCustomized.set(true);
    const ids = (rev.layers ?? []).filter((lr) => lr.hasChanges).map((lr) => lr.layerId);
    this.selectedPRLayerIds.set(ids);
  }

  clearPRLayerSelection(): void {
    this.prSelectionCustomized.set(true);
    this.selectedPRLayerIds.set([]);
  }

  onTicketSubmitShortcut(event: Event): void {
    event.preventDefault();
    if (this.starting()) return;
    void this.startPipeline();
  }

  async previewPrePlan(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    if (!this.ticketPrompt.trim()) {
      this.toast.error('Bitte zuerst ein Ticket / eine Aufgabenbeschreibung eingeben.');
      return;
    }
    this.prePlanning.set(true);
    try {
      const res = await this.api.prePlanPipeline(ws.id, this.ticketPrompt.trim());
      this.prePlanPreview.set(res.plan);
      this.toast.success(`Zero-LLM Pre-Plan erstellt (Risiko: ${res.plan.riskLevel || 'low'}).`);
    } catch {
      this.toast.error('Pre-Plan konnte nicht berechnet werden.');
    } finally {
      this.prePlanning.set(false);
    }
  }

  async startPipeline(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    if (!this.ticketPrompt.trim()) {
      this.toast.error('Bitte ein Ticket / eine Aufgabenbeschreibung eingeben.');
      return;
    }
    this.starting.set(true);
    try {
      const protectedBranches = this.protectedBranchesText
        .split(',')
        .map((b) => b.trim())
        .filter((b) => b.length > 0);
      const startPayload = {
        startLayer: this.startLayer || this.layers()[0]?.id || '',
        ticket: this.ticketPrompt.trim(),
        autoRetry: this.autoRetry,
        useWorktrees: this.useWorktrees,
        autoPlan: this.autoPlan,
        enableVerifier: this.enableVerifier,
        strictOutcome: this.strictOutcome,
        autoCreatePRs: this.autoCreatePRs,
        autoPRDraft: this.autoCreatePRs ? this.autoPRDraft : undefined,
        autoMergeToDevelop: this.autoMergeToDevelop,
        autoMergeTargetBranch: this.autoMergeToDevelop
          ? this.autoMergeTargetBranch.trim() || 'develop'
          : undefined,
        protectedBranches:
          this.autoMergeToDevelop && protectedBranches.length > 0 ? protectedBranches : undefined,
        maxVerifierFixLoops: this.maxVerifierFixLoops,
      };
      const res = await this.api.startPipeline(
        ws.id,
        startPayload as Parameters<ApiService['startPipeline']>[1],
      );
      this.state.upsertPipelineRun(res.run);
      this.selectedRunId.set(res.run.id);
      this.showStartForm.set(false);
      this.showResumeForm.set(false);
      this.expandedSubtaskLayers.set({});
      this.lastPRResults.set(null);
      this.lastMergeResult.set(null);
      this.selectedPRLayerIds.set([]);
      this.prSelectionCustomized.set(false);
      this.prePlanPreview.set(null);
      this.toast.success(
        `Pipeline ${res.run.id} gestartet${this.useWorktrees ? ' (isolierte Worktrees)' : ''}.`,
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Pipeline konnte nicht gestartet werden.'));
    } finally {
      this.starting.set(false);
    }
  }

  setHumanAnswerDraft(layerId: string, value: string): void {
    const key = layerId || '__default__';
    this.humanAnswerDrafts.update((prev) => ({ ...prev, [key]: value }));
  }

  async decideApproval(runId: string, approved: boolean, layerId = ''): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.approvePipeline(ws.id, runId, approved, '', layerId);
      this.state.upsertPipelineRun(res.run);
      const targetSuffix = layerId ? ` (${layerId})` : '';
      this.toast.show(
        approved
          ? `Freigabe${targetSuffix} erteilt — Upstream-Session startet.`
          : `Upstream-Anforderung${targetSuffix} abgelehnt.`,
        { status: approved ? 'success' : 'warning' },
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Freigabe-Aktion fehlgeschlagen.'));
    } finally {
      this.acting.set(false);
    }
  }

  async submitHumanAnswer(runId: string, layerId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const key = layerId || '__default__';
    const answerText = (this.humanAnswerDrafts()[key] ?? '').trim();
    if (!answerText) {
      this.toast.error('Bitte eine Antwort für den blockierten Agenten eingeben.');
      return;
    }
    this.acting.set(true);
    try {
      const res = await this.api.respondPipeline(ws.id, runId, layerId, answerText);
      this.state.upsertPipelineRun(res.run);
      this.humanAnswerDrafts.update((prev) => {
        const next = { ...prev };
        delete next[key];
        return next;
      });
      this.toast.success(`Antwort für ${layerId || 'Agent'} gesendet — Ebene läuft nahtlos weiter.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Antwort konnte nicht übermittelt werden.'));
    } finally {
      this.acting.set(false);
    }
  }

  async skipHook(runId: string, layerId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.skipPipelineHook(ws.id, runId, layerId);
      this.state.upsertPipelineRun(res.run);
      this.toast.success(`postHook auf ${layerId || 'Ebene'} übersprungen — Pipeline läuft weiter.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Überspringen fehlgeschlagen.'));
    } finally {
      this.acting.set(false);
    }
  }

  async continueRun(runId: string, layerId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.retryPipeline(
        ws.id,
        runId,
        layerId,
        this.continuationNote().trim(),
      );
      this.state.upsertPipelineRun(res.run);
      this.continuationNote.set('');
      this.showResumeForm.set(false);
      this.toast.success(
        `Lauf ${runId} auf Ebene ${layerId || res.run.startLayer} direkt fortgesetzt (Worktree & Antworten übernommen).`,
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Fortsetzen des Laufs fehlgeschlagen.'));
    } finally {
      this.acting.set(false);
    }
  }

  async retryLayer(runId: string, layerId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.retryPipeline(
        ws.id,
        runId,
        layerId,
        this.continuationNote().trim(),
      );
      this.state.upsertPipelineRun(res.run);
      this.continuationNote.set('');
      this.toast.success(`Ebene ${layerId} im bestehenden Lauf fortgesetzt.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Fortsetzen fehlgeschlagen.'));
    } finally {
      this.acting.set(false);
    }
  }

  async retryLayerOnly(runId: string, layerId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.retryPipeline(
        ws.id,
        runId,
        layerId,
        this.continuationNote().trim(),
        { layerOnly: true },
      );
      this.state.upsertPipelineRun(res.run);
      this.continuationNote.set('');
      this.toast.success(`Nur Ebene ${layerId} wird isoliert wiederholt (ohne Downstream).`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Isolierter Layer-Retry fehlgeschlagen.'));
    } finally {
      this.acting.set(false);
    }
  }

  async retryLayerHook(runId: string, layerId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.retryPipelineHook(ws.id, runId, layerId);
      this.state.upsertPipelineRun(res.run);
      this.toast.success(`postHook auf ${layerId || 'Ebene'} erneut gestartet (0 LLM-Tokens).`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Hook-Wiederholung fehlgeschlagen.'));
    } finally {
      this.acting.set(false);
    }
  }

  async retryAllFailed(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.retryPipeline(ws.id, runId, '', this.continuationNote().trim(), {
        allFailed: true,
      });
      this.state.upsertPipelineRun(res.run);
      this.continuationNote.set('');
      this.showResumeForm.set(false);
      this.toast.success(`Alle fehlgeschlagenen Ebenen in Lauf ${runId} werden erneut ausgeführt.`);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, 'Wiederholen aller fehlgeschlagenen Ebenen fehlgeschlagen.'),
      );
    } finally {
      this.acting.set(false);
    }
  }

  async cloneRun(run: PipelineRun): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.clonePipeline(ws.id, run.id);
      this.state.upsertPipelineRun(res.run);
      this.selectedRunId.set(res.run.id);
      this.showStartForm.set(false);
      this.showResumeForm.set(false);
      this.expandedSubtaskLayers.set({});
      this.lastPRResults.set(null);
      this.lastMergeResult.set(null);
      this.selectedPRLayerIds.set([]);
      this.prSelectionCustomized.set(false);
      this.toast.success(`Lauf ${run.id} geklont → neuer Lauf ${res.run.id} gestartet.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Klonen des Laufs fehlgeschlagen.'));
    } finally {
      this.acting.set(false);
    }
  }

  async deleteRun(run: PipelineRun): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || isRunActive(run)) return;
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Pipeline-Lauf „${run.id}“ löschen?`,
        body: `Der abgeschlossene Lauf (${run.status}) sowie seine gespeicherten Verlaufs- und Blackboard-Daten werden dauerhaft entfernt. Lokale Git-Branches und Commits bleiben unverändert.`,
        confirmLabel: 'Lauf löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.acting.set(true);
    try {
      await this.api.deletePipelineRun(ws.id, run.id);
      if (this.liveSnapshot()?.runId === run.id) {
        this.liveSnapshot.set(null);
      }
      if (this.reviewData()?.runId === run.id) {
        this.reviewData.set(null);
        this.selectedPRLayerIds.set([]);
        this.prSelectionCustomized.set(false);
      }
      if (this.lastPRResults()?.runId === run.id) {
        this.lastPRResults.set(null);
      }
      if (this.lastMergeResult()?.runId === run.id) {
        this.lastMergeResult.set(null);
      }
      await this.state.loadPipelineRuns(ws.id);
      const remaining = this.state.activePipelineRuns();
      this.selectedRunId.set(remaining[0]?.id ?? '');
      this.toast.success(`Pipeline-Lauf „${run.id}“ gelöscht.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Löschen des Laufs fehlgeschlagen.'));
    } finally {
      this.acting.set(false);
    }
  }

  async resumeRun(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const resumed = await this.autopilotApi.resumePipeline(ws.id, runId);
      this.state.upsertPipelineRun(resumed);
      this.selectedRunId.set(resumed.id);
      this.showResumeForm.set(false);
      void this.loadLiveSnapshot(ws.id, resumed.id, true);
      this.toast.success(`Pipeline ${resumed.id} wird fortgesetzt.`);
    } catch {
      this.toast.error('Pipeline konnte nicht fortgesetzt werden.');
    } finally {
      this.acting.set(false);
    }
  }

  async abortRun(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.abortPipeline(ws.id, runId);
      this.state.upsertPipelineRun(res.run);
      this.toast.show(`Pipeline ${runId} abgebrochen.`, { status: 'warning' });
    } catch {
      this.toast.error('Abbruch fehlgeschlagen.');
    } finally {
      this.acting.set(false);
    }
  }

  async loadReview(runId: string, resetSelection = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const wsId = ws.id;
    const seq = ++this.reviewSeq;
    this.loadingReview.set(true);
    try {
      const prevRunId = this.reviewData()?.runId;
      const rev = await this.api.getPipelineReview(wsId, runId);
      if (
        seq !== this.reviewSeq ||
        this.state.selectedWorkspaceIdResolved() !== wsId ||
        this.activeRun()?.id !== runId
      ) {
        return;
      }
      this.reviewData.set(rev);
      this.syncDefaultPRLayerSelection(rev, resetSelection || prevRunId !== runId);
    } catch {
      if (
        seq === this.reviewSeq &&
        this.state.selectedWorkspaceIdResolved() === wsId &&
        this.activeRun()?.id === runId
      ) {
        this.toast.error('Cross-Repo-Diffs konnten nicht geladen werden.');
      }
    } finally {
      if (seq === this.reviewSeq) {
        this.loadingReview.set(false);
      }
    }
  }

  private resolveSelectedPRLayerIds(runId: string): string[] | null {
    const rev = this.reviewData();
    if (rev && rev.runId === runId) {
      const selected = this.selectedPRLayerIds();
      if (selected.length === 0) {
        this.toast.error('Bitte mindestens einen geänderten Layer für PRs/MRs auswählen.');
        return null;
      }
      return selected;
    }
    return [];
  }

  async previewLinkedPRs(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const selectedIds = this.resolveSelectedPRLayerIds(runId);
    if (selectedIds === null) return;
    this.previewingPRs.set(true);
    try {
      const res = await this.api.createLinkedPRs(ws.id, runId, {
        titlePrefix: this.prTitlePrefix().trim(),
        draft: this.prDraft(),
        layerIds: selectedIds.length > 0 ? selectedIds : undefined,
        dryRun: true,
      });
      this.lastPRResults.set(res);
      const count = res.preview?.length ?? res.results.filter((r) => !r.error && !r.skipped).length;
      this.toast.info(
        `PR-Vorschau (Dry-Run): ${count} Pull Request(s) geplant — noch nichts gepusht.`,
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'PR-Vorschau fehlgeschlagen.'));
    } finally {
      this.previewingPRs.set(false);
    }
  }

  async createLinkedPRs(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const selectedIds = this.resolveSelectedPRLayerIds(runId);
    if (selectedIds === null) return;
    this.creatingPRs.set(true);
    try {
      const res = await this.api.createLinkedPRs(ws.id, runId, {
        titlePrefix: this.prTitlePrefix().trim(),
        draft: this.prDraft(),
        autoMergeWhenGreen: this.prAutoMergeWhenGreen(),
        layerIds: selectedIds.length > 0 ? selectedIds : undefined,
      });
      this.lastPRResults.set(res);
      await this.loadReview(runId);
      await this.state.loadPipelineRuns(ws.id);
      const okCount = res.results.filter((r) => !r.error && !r.skipped).length;
      this.toast.success(
        `${okCount} verknüpfte PR/MR(s) verarbeitet${this.prAutoMergeWhenGreen() && !this.prDraft() ? ' (Auto-Merge aktiv)' : ''}.`,
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'PR-Erstellung fehlgeschlagen.'));
    } finally {
      this.creatingPRs.set(false);
    }
  }

  handleDeployAction(event: PipelineDeployActionEvent): void {
    void this.deployPipelineRun(
      event.runId,
      event.layerIds,
      event.dryRun ?? false,
      event.skipWaitForMerge ?? false,
      event.asyncMode ?? false,
      event.environment,
    );
  }

  private startDeployPhasePolling(workspaceId: string, runId: string): void {
    this.stopDeployPhasePolling();
    let ticks = 0;
    this.deployPollTimer = setInterval(async () => {
      ticks++;
      await this.state.loadPipelineRuns(workspaceId);
      const run = this.state.activePipelineRuns().find((r) => r.id === runId) as
        | (PipelineRun & { deployResults?: PipelineDeployLayerResult[] })
        | undefined;
      const stillRunning = (run?.deployResults ?? []).some((d) => d.status === 'running');
      if (!stillRunning || ticks >= 180) {
        this.stopDeployPhasePolling();
      }
    }, 4000);
  }

  private stopDeployPhasePolling(): void {
    if (this.deployPollTimer !== null) {
      clearInterval(this.deployPollTimer);
      this.deployPollTimer = null;
    }
  }

  private async loadEventAutomations(workspaceId: string): Promise<void> {
    try {
      const res = await this.api.listAutomations(workspaceId);
      const list = (res.schedules ?? []).filter(
        (t) => t.enabled && !!(t.triggerEvent || '').trim(),
      );
      if (this.lastWorkspaceId === workspaceId) {
        this.eventAutomations.set(list);
      }
    } catch {
      if (this.lastWorkspaceId === workspaceId) {
        this.eventAutomations.set([]);
      }
    }
  }

  async triggerProdRelease(runId: string, dryRun = false): Promise<void> {
    const tag = this.prodReleaseTag().trim();
    if (!dryRun) {
      const confirmed = await firstValueFrom(
        this.dialog.confirm({
          title: `Prod-Release auslösen${tag ? ` (${tag})` : ''}?`,
          body: `Erstellt Prod-Release-MRs (develop → main mit Auto-Merge) für GitLab-CI-Ebenen sowie ${tag ? `Release-Tag „${tag}“` : 'einen Release-Tag'} bzw. konfigurierte Prod-Profile für alle abgeschlossenen Ebenen.`,
          confirmLabel: 'Prod-Release starten',
          cancelLabel: 'Abbrechen',
          danger: false,
        }),
      );
      if (!confirmed) return;
    }
    this.selectedDeployEnv.set('prod');
    await this.deployPipelineRun(runId, undefined, dryRun, false, false, 'prod', tag || undefined);
  }

  async deployPipelineRun(
    runId: string,
    layerIds?: string[],
    dryRun = false,
    skipWaitForMerge = false,
    asyncMode = false,
    environment?: string,
    releaseTag?: string,
  ): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.deployingRun.set(true);
    try {
      const res = await this.api.deployPipelineRun(ws.id, runId, {
        layerIds,
        environment,
        releaseTag,
        dryRun,
        skipWaitForMerge,
        async: asyncMode,
      });
      if (res.async && res.accepted) {
        this.lastDeployResult.set(null);
        this.toast.info(
          'Deploy im Hintergrund gestartet — Live-Status erscheint direkt in der Release-Karte.',
        );
        this.scheduleTimeout(() => void this.state.loadPipelineRuns(ws.id), 1200);
        this.startDeployPhasePolling(ws.id, runId);
        return;
      }
      this.lastDeployResult.set(res);
      if (!dryRun) {
        await this.state.loadPipelineRuns(ws.id);
      }
      if (res.results.length === 0) {
        this.toast.info('Keine abgeschlossenen Ebenen mit konfiguriertem Deploy-Modus gefunden.');
      } else if (dryRun) {
        this.toast.info(`Deploy Dry-Run für ${res.results.length} Ebene(n) abgeschlossen.`);
      } else if (res.allOk) {
        this.toast.success(`Deploy für ${res.results.length} Ebene(n) erfolgreich ausgeführt.`);
      } else {
        this.toast.show('Deploy mit Fehlern abgeschlossen — Details in den Release-Karten.', {
          status: 'warning',
        });
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Deploy fehlgeschlagen.'));
    } finally {
      this.deployingRun.set(false);
    }
  }

  async mergeWorktreesLocally(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const changedRepos = this.reviewData()?.changedRepos ?? 0;
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: 'Worktree-Branches lokal mergen?',
        body: `Alle geänderten Layer-Branches${changedRepos > 0 ? ` (${changedRepos} Repos)` : ''} dieses Laufs werden per --no-ff lokal in ihren jeweiligen Basis-Branch gemerged. Uncommittete Änderungen im Worktree werden vorab committet; die Worktrees bleiben erhalten.`,
        confirmLabel: 'Lokal mergen',
        cancelLabel: 'Abbrechen',
        danger: false,
      }),
    );
    if (!confirmed) return;

    this.mergingWorktrees.set(true);
    try {
      const res = await this.api.mergePipelineWorktrees(ws.id, runId, 'no-ff', false);
      this.lastMergeResult.set(res);
      const mergedRepos = (res.results ?? []).filter((r) => r.merged);
      const failedRepos = (res.results ?? []).filter((r) => Boolean(r.error));
      const mergedNames = mergedRepos.map((r) => r.layerName || r.layerId).join(', ');
      if (failedRepos.length > 0) {
        this.toast.show(
          `Lokal gemerged: ${mergedRepos.length} Repo(s)${mergedNames ? ` (${mergedNames})` : ''} · ${failedRepos.length} Fehler.`,
          { status: 'warning' },
        );
      } else if (mergedRepos.length > 0) {
        this.toast.success(`Lokal gemerged (${mergedRepos.length} Repo(s)): ${mergedNames}`);
      } else {
        this.toast.info(res.summary || 'Keine geänderten Branches zum Mergen vorhanden.');
      }
      await this.loadReview(runId);
      await this.state.loadPipelineRuns(ws.id);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Lokaler Merge fehlgeschlagen.'));
    } finally {
      this.mergingWorktrees.set(false);
    }
  }

  async cleanupWorktrees(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.cleaningWorktrees.set(true);
    try {
      const res = await this.api.cleanupPipelineWorktrees(ws.id, runId);
      this.toast.success(`${res.removed} isolierte Worktree(s) aufgeräumt.`);
      await this.loadReview(runId);
      await this.state.loadPipelineRuns(ws.id);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Aufräumen fehlgeschlagen.'));
    } finally {
      this.cleaningWorktrees.set(false);
    }
  }

  private async confirmPresetOverwrite(presetLabel: string): Promise<boolean> {
    const current = this.layers();
    if (current.length === 0) return true;
    const names = current.map((l) => l.name || l.id).join(', ');
    return firstValueFrom(
      this.dialog.confirm({
        title: 'Layer-Konfiguration überschreiben?',
        body: `Das Preset „${presetLabel}“ überschreibt alle ${current.length} bestehenden Layer (${names}). Existierende Repository-Pfade werden nach Rolle möglichst übernommen.`,
        confirmLabel: 'Preset anwenden',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
  }

  private async resolvePresetPaths(ws: Workspace): Promise<ResolvedPresetPaths> {
    const dirEntries: DirEntry[] = [];
    const seenPaths = new Set<string>();
    const addEntry = (e: DirEntry) => {
      if (!e?.path || seenPaths.has(e.path)) return;
      seenPaths.add(e.path);
      dirEntries.push(e);
    };

    try {
      const wsBrowse = await this.api.browseDirectory(ws.path);
      for (const d of wsBrowse.directories ?? []) addEntry(d);
      if (wsBrowse.parentPath) {
        const parentBrowse = await this.api.browseDirectory(wsBrowse.parentPath);
        for (const d of parentBrowse.directories ?? []) addEntry(d);
      }
    } catch {
      // Fallback gracefully if directory browsing is unavailable
    }

    for (const other of this.state.workspaces()) {
      if (!other.path) continue;
      addEntry({
        name: other.name,
        path: other.path,
        isGitRepo: true,
        hasHarness: false,
        hasClaudeDir: false,
        techStack: [],
        registered: true,
      });
    }

    return resolvePresetPathsFromEntries(ws, this.layers(), dirEntries);
  }

  async autoDetectLayerPaths(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const current = this.layers();
    if (current.length === 0) {
      this.toast.info('Noch keine Layer konfiguriert — wähle zuerst ein Preset.');
      return;
    }
    const resolved = await this.resolvePresetPaths(ws);
    const { layers, updatedCount } = applyAutoDetectedPaths(current, resolved);
    this.layers.set(layers);
    await this.saveLayers();
    if (updatedCount > 0) {
      this.toast.success(`${updatedCount} Layer-Pfad(e) automatisch erkannt und gespeichert.`);
    } else {
      this.toast.info('Layer-Pfade wurden geprüft und gespeichert.');
    }
  }

  async applyPreset(kind: PipelinePresetKind): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const def = PIPELINE_PRESET_DEFINITIONS[kind];
    if (!(await this.confirmPresetOverwrite(def.label))) return;
    const paths = await this.resolvePresetPaths(ws);
    this.layers.set(buildPresetByKind(kind, paths));
    this.startLayer = def.startLayer;
    await this.saveLayers();
    if (def.successMessage) {
      this.toast.success(def.successMessage);
    }
  }

  async addQuickWorker(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const { layers, worker, targetName } = buildQuickWorkerUpdate(this.layers(), this.hubLayer());
    this.layers.set(layers);
    this.activeTab = 'config';
    const currentConfigTab = this.configTab();
    if (currentConfigTab) {
      currentConfigTab.editLayer(worker);
    } else {
      this.scheduleTimeout(() => this.configTab()?.editLayer(worker), 0);
    }
    await this.saveLayers();
    this.toast.success(
      `Worker „${worker.id}“ hinzugefügt & an ${targetName} verdrahtet (Pfad bitte anpassen).`,
    );
  }

  onUpsertLayer(cfg: LayerConfig): void {
    this.layers.update((list) => {
      const idx = list.findIndex((item) => item.id === cfg.id);
      if (idx >= 0) {
        return list.map((item, i) => (i === idx ? cfg : item));
      }
      return [...list, cfg];
    });
    if (!this.startLayer) {
      this.startLayer = cfg.id;
    }
    void this.saveLayers();
  }

  async removeLayer(index: number): Promise<void> {
    const target = this.layers()[index];
    if (!target) return;
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Ebene „${target.name || target.id}“ löschen?`,
        body: `Die Layer-Konfiguration für „${target.id}“ (${target.path || '.'}) wird aus diesem Workspace entfernt und direkt gespeichert. Lokale Dateien und Repositories bleiben unverändert.`,
        confirmLabel: 'Ebene löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;
    this.layers.update((list) =>
      list
        .filter((_, i) => i !== index)
        .map((layer) => ({
          ...layer,
          triggers: (layer.triggers ?? []).filter((id) => id !== target.id),
          canRequest: (layer.canRequest ?? []).filter((id) => id !== target.id),
          dependsOn: (layer.dependsOn ?? []).filter((id) => id !== target.id),
        })),
    );
    this.configTab()?.onLayerRemoved(target.id);
    if (this.startLayer === target.id) {
      this.startLayer = this.layers()[0]?.id ?? '';
    }
    await this.saveLayers();
  }

  async saveLayers(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.savingLayers.set(true);
    try {
      const res = await this.api.setLayers(ws.id, this.layers());
      this.layers.set(res.layers ?? []);
      await this.state.refreshWorkspaces();
      this.toast.success('Layer-Konfiguration gespeichert.');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Speichern fehlgeschlagen.'));
    } finally {
      this.savingLayers.set(false);
    }
  }
}
