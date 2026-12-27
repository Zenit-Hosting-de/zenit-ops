import { HttpClient } from '@angular/common/http';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZMetric,
  ZMetrics,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import type {
  Job,
  LayerConfig,
  ModelOption,
  ProviderStatus,
  WorktreeInfo,
  WorktreeListResponse,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { copyToClipboard } from '../../core/utils/clipboard.util';
import { extractError } from '../../core/utils/error.util';
import { WorktreeCardComponent } from './worktree-card.component';
import { WorktreeCreatePanelComponent } from './worktree-create-panel.component';
import { WorktreeDiffPanelComponent } from './worktree-diff-panel.component';
import {
  CreatedWorktreePR,
  LaunchedWorktreeJob,
  WorktreeAgentFormState,
  WorktreeDiffExtended,
  WorktreeMergeFormState,
  WorktreeMergeResultExtended,
  WorktreeMergeStrategy,
  WorktreePRResponse,
  WorktreePrFormState,
  activeAgentModelsForProvider,
  buildWorktreeCreatePayload,
  buildWorktreeDiffQuery,
  defaultBranchPlaceholder,
  effectiveBranchPreview,
  extractCreatedWorktreePr,
  extractWorktreeMergeConflict,
  formatWorktreeNumber,
  formatWorktreeTimestamp,
  getMergeConfigForPath,
  mergeAlertIcon,
  mergeAlertStatus,
  mergeAlertTitle,
  removeRecordKey,
  selectedLayerLabel,
  shortSha,
} from './worktrees-ui.util';

@Component({
  selector: 'app-worktrees',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZSelect,
    ZAlert,
    ZEmptyState,
    ZEmptyAction,
    ZMetrics,
    ZMetric,
    ZIcon,
    WorktreeCreatePanelComponent,
    WorktreeDiffPanelComponent,
    WorktreeCardComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './worktrees.component.html',
  styleUrl: './worktrees.component.css',
})
export class WorktreesComponent {
  private readonly api = inject(ApiService);
  private readonly http = inject(HttpClient);
  private readonly toast = inject(ZToast);
  readonly state = inject(WorkstationStateService);

  // State signals
  readonly loading = signal(false);
  readonly pruning = signal(false);
  readonly creating = signal(false);
  readonly errorMessage = signal('');

  readonly selectedLayerId = signal('');
  readonly listResponse = signal<WorktreeListResponse | null>(null);

  // Create form signals
  readonly createName = signal('');
  readonly createBranch = signal('');
  readonly createBaseRef = signal('HEAD');
  readonly createExisting = signal(false);

  // Diff viewer state
  readonly loadingDiff = signal(false);
  readonly loadingDiffPath = signal('');
  readonly activeDiff = signal<WorktreeDiffExtended | null>(null);

  // Per-worktree actions state
  readonly mergingBranch = signal('');
  readonly lastMergeResult = signal<WorktreeMergeResultExtended | null>(null);
  readonly mergeConfigMap = signal<Record<string, WorktreeMergeFormState>>({});
  readonly lockingPath = signal('');
  readonly removingPath = signal('');
  readonly forceRemoveMap = signal<Record<string, boolean>>({});
  readonly removeDeleteBranchMap = signal<Record<string, boolean>>({});

  // Inline agent launcher state
  readonly agentFormPath = signal('');
  readonly agentPrompt = signal('');
  readonly agentProvider = signal('');
  readonly agentModel = signal('');
  readonly agentEffort = signal('');
  readonly launchingAgentPath = signal('');
  readonly launchedJob = signal<LaunchedWorktreeJob | null>(null);

  // Inline PR / MR creation state
  readonly prFormPath = signal('');
  readonly prTitle = signal('');
  readonly prBody = signal('');
  readonly prDraft = signal(false);
  readonly creatingPrPath = signal('');
  readonly prError = signal('');
  readonly createdPrs = signal<Record<string, CreatedWorktreePR>>({});

  private lastWorkspaceId = '';
  private loadEpoch = 0;

  readonly mergeAlertStatus = mergeAlertStatus;
  readonly mergeAlertIcon = mergeAlertIcon;
  readonly mergeAlertTitle = mergeAlertTitle;

  // Computed signals
  readonly workspaceLayers = computed<LayerConfig[]>(
    () => this.state.selectedWorkspace()?.layers ?? [],
  );

  readonly worktrees = computed<WorktreeInfo[]>(() => this.listResponse()?.worktrees ?? []);
  readonly repoPath = computed<string>(() => this.listResponse()?.repoPath ?? '');
  readonly managedCount = computed<number>(() => this.listResponse()?.managedCount ?? 0);
  readonly dirtyWorktreeCount = computed<number>(() => this.listResponse()?.dirtyCount ?? 0);

  readonly selectedLayerLabel = computed<string>(() =>
    selectedLayerLabel(this.workspaceLayers(), this.selectedLayerId()),
  );

  readonly defaultBranchPlaceholder = computed<string>(() =>
    defaultBranchPlaceholder(this.createName()),
  );

  readonly effectiveBranchPreview = computed<string>(() =>
    effectiveBranchPreview(this.createName(), this.createBranch()),
  );

  readonly canCreateWorktree = computed<boolean>(() => {
    if (this.creating()) return false;
    return this.createName().trim().length > 0;
  });

  readonly defaultProviderLabel = computed<string>(
    () => this.state.selectedWorkspace()?.defaultProvider || this.state.activeProvider(),
  );

  readonly availableProviders = computed<ProviderStatus[]>(() => this.state.providers());

  readonly activeAgentModels = computed<ModelOption[]>(() =>
    activeAgentModelsForProvider(
      this.state.providers(),
      this.agentProvider(),
      this.state.selectedWorkspace()?.defaultProvider,
      this.state.activeProvider(),
    ),
  );

  readonly agentFormState = computed<WorktreeAgentFormState>(() => ({
    prompt: this.agentPrompt(),
    provider: this.agentProvider(),
    model: this.agentModel(),
    effort: this.agentEffort(),
  }));

  readonly prFormState = computed<WorktreePrFormState>(() => ({
    title: this.prTitle(),
    body: this.prBody(),
    draft: this.prDraft(),
  }));

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const wsId = ws?.id ?? '';
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;

      untracked(() => {
        this.selectedLayerId.set(ws?.layers?.[0]?.id ?? '');
        this.listResponse.set(null);
        this.errorMessage.set('');
        this.activeDiff.set(null);
        this.lastMergeResult.set(null);
        this.launchedJob.set(null);
        this.agentFormPath.set('');
        this.agentPrompt.set('');
        this.agentEffort.set('');
        this.prFormPath.set('');
        this.prTitle.set('');
        this.prBody.set('');
        this.prDraft.set(false);
        this.prError.set('');
        this.createdPrs.set({});
        this.mergeConfigMap.set({});
        this.forceRemoveMap.set({});
        this.removeDeleteBranchMap.set({});

        if (ws) {
          void this.loadWorktrees();
        }
      });
    });
  }

  onLayerChange(layerId: string): void {
    this.selectedLayerId.set(layerId);
    this.activeDiff.set(null);
    this.lastMergeResult.set(null);
    this.agentFormPath.set('');
    this.closePrForm();
    this.createdPrs.set({});
    void this.loadWorktrees();
  }

  async loadWorktrees(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const epoch = ++this.loadEpoch;
    this.loading.set(true);
    this.errorMessage.set('');

    try {
      const res = await this.api.listWorktrees(ws.id, this.selectedLayerId());
      if (epoch !== this.loadEpoch) return;
      this.listResponse.set(res);
    } catch (err: unknown) {
      if (epoch !== this.loadEpoch) return;
      const msg = extractError(err, 'Worktrees konnten nicht geladen werden.');
      this.errorMessage.set(msg);
      this.toast.error(msg);
    } finally {
      if (epoch === this.loadEpoch) {
        this.loading.set(false);
      }
    }
  }

  async createWorktree(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const name = this.createName().trim();
    if (!ws || !name) return;

    this.creating.set(true);
    this.errorMessage.set('');

    try {
      const payload = buildWorktreeCreatePayload(
        {
          name: this.createName(),
          branch: this.createBranch(),
          baseRef: this.createBaseRef(),
          existing: this.createExisting(),
        },
        this.selectedLayerId(),
      );
      const res = await this.api.createWorktree(ws.id, payload);
      this.toast.success(`Worktree „${res.worktree.branch || name}“ angelegt.`);
      this.createName.set('');
      this.createBranch.set('');
      this.createBaseRef.set('HEAD');
      this.createExisting.set(false);
      await this.loadWorktrees();
    } catch (err: unknown) {
      const msg = extractError(err, 'Worktree konnte nicht erstellt werden.');
      this.errorMessage.set(msg);
      this.toast.error(msg);
    } finally {
      this.creating.set(false);
    }
  }

  async pruneWorktrees(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.pruning.set(true);
    try {
      const res = await this.api.pruneWorktrees(ws.id, this.selectedLayerId());
      const detail = res.output?.trim();
      this.toast.success(detail ? `Prune ausgeführt: ${detail}` : 'Verwaiste Worktree-Verweise bereinigt.');
      await this.loadWorktrees();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Worktree-Prune fehlgeschlagen.'));
    } finally {
      this.pruning.set(false);
    }
  }

  async openDiff(wt: WorktreeInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingDiff.set(true);
    this.loadingDiffPath.set(wt.path);
    try {
      const query = buildWorktreeDiffQuery(wt.path, this.selectedLayerId());
      const diff = await firstValueFrom(
        this.http.get<WorktreeDiffExtended>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/worktrees/diff?${query}`,
        ),
      );
      this.activeDiff.set(diff);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Worktree-Diff konnte nicht geladen werden.'));
    } finally {
      this.loadingDiff.set(false);
      this.loadingDiffPath.set('');
    }
  }

  closeDiff(): void {
    this.activeDiff.set(null);
  }

  toggleAgentForm(wt: WorktreeInfo): void {
    if (this.agentFormPath() === wt.path) {
      this.closeAgentForm();
      return;
    }
    this.agentFormPath.set(wt.path);
    this.agentPrompt.set('');
  }

  closeAgentForm(): void {
    this.agentFormPath.set('');
    this.agentPrompt.set('');
  }

  togglePrForm(wt: WorktreeInfo): void {
    if (this.prFormPath() === wt.path) {
      this.closePrForm();
      return;
    }
    this.prFormPath.set(wt.path);
    this.prTitle.set((wt.lastCommitMsg || wt.branch || '').trim());
    this.prBody.set('');
    this.prDraft.set(false);
    this.prError.set('');
  }

  closePrForm(): void {
    this.prFormPath.set('');
    this.prTitle.set('');
    this.prBody.set('');
    this.prDraft.set(false);
    this.prError.set('');
  }

  dismissCreatedPr(path: string): void {
    this.createdPrs.update((prev) => removeRecordKey(prev, path));
  }

  async createWorktreePr(wt: WorktreeInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const title = this.prTitle().trim();
    if (!ws || wt.isMain || !title || this.creatingPrPath()) return;

    this.creatingPrPath.set(wt.path);
    this.prError.set('');
    try {
      const res = await firstValueFrom(
        this.http.post<WorktreePRResponse>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/worktrees/pr`,
          {
            worktreePath: wt.path,
            layerId: this.selectedLayerId().trim() || undefined,
            title,
            body: this.prBody().trim(),
            draft: this.prDraft(),
          },
        ),
      );
      const created = extractCreatedWorktreePr(res, wt, title, this.prDraft());
      this.createdPrs.update((prev) => ({ ...prev, [wt.path]: created }));
      this.toast.success(
        created.draft
          ? `Draft PR / MR „${created.title}“ erstellt.`
          : `PR / MR „${created.title}“ erstellt.`,
      );
      this.closePrForm();
    } catch (err: unknown) {
      const msg = extractError(err, 'PR / MR konnte nicht erstellt werden.');
      this.prError.set(msg);
      this.toast.error(msg);
    } finally {
      this.creatingPrPath.set('');
    }
  }

  onAgentProviderChange(providerId: string): void {
    this.agentProvider.set(providerId);
    this.agentModel.set('');
  }

  async launchAgent(wt: WorktreeInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const prompt = this.agentPrompt().trim();
    if (!ws || !prompt) return;

    this.launchingAgentPath.set(wt.path);
    try {
      const res = await firstValueFrom(
        this.http.post<{ job: Job; worktreePath?: string; branch?: string }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/worktrees/launch-agent`,
          {
            worktreePath: wt.path,
            branch: wt.branch,
            prompt,
            provider: this.agentProvider().trim() || undefined,
            model: this.agentModel().trim() || undefined,
            effort: this.agentEffort().trim() || undefined,
            layerId: this.selectedLayerId().trim() || undefined,
          },
        ),
      );
      this.launchedJob.set({
        job: res.job,
        worktreePath: wt.path,
        branch: wt.branch || 'Detached HEAD',
      });
      this.toast.success(`Agent-Job ${res.job.id} im Worktree gestartet.`);
      this.closeAgentForm();
      void this.state.refreshWorkspaces();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Agent konnte im Worktree nicht gestartet werden.'));
    } finally {
      this.launchingAgentPath.set('');
    }
  }

  getMergeConfig(path: string): WorktreeMergeFormState {
    return getMergeConfigForPath(this.mergeConfigMap(), path);
  }

  setMergeStrategy(path: string, strategy: WorktreeMergeStrategy): void {
    const prev = this.getMergeConfig(path);
    this.mergeConfigMap.update((map) => ({
      ...map,
      [path]: { ...prev, strategy },
    }));
  }

  setMergeDeleteAfter(path: string, deleteAfterMerge: boolean): void {
    const prev = this.getMergeConfig(path);
    this.mergeConfigMap.update((map) => ({
      ...map,
      [path]: { ...prev, deleteAfterMerge },
    }));
  }

  setMergeDeleteBranch(path: string, deleteBranch: boolean): void {
    const prev = this.getMergeConfig(path);
    this.mergeConfigMap.update((map) => ({
      ...map,
      [path]: { ...prev, deleteBranch },
    }));
  }

  async mergeWorktree(wt: WorktreeInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || wt.isMain || !wt.branch) return;

    const cfg = this.getMergeConfig(wt.path);
    this.mergingBranch.set(wt.branch);
    try {
      const res = await firstValueFrom(
        this.http.post<WorktreeMergeResultExtended>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/worktrees/merge`,
          {
            branch: wt.branch,
            layerId: this.selectedLayerId().trim() || undefined,
            strategy: cfg.strategy,
            deleteAfterMerge: cfg.deleteAfterMerge,
            deleteBranch: cfg.deleteBranch,
          },
        ),
      );
      this.lastMergeResult.set(res);
      if (res.merged) {
        if (res.worktreeDeleted && this.activeDiff()?.path === wt.path) {
          this.activeDiff.set(null);
        }
        this.toast.success(res.message || `Branch „${res.sourceBranch}“ in „${res.targetBranch}“ gemergt.`);
      } else {
        this.toast.warning(res.message || 'Merge konnte nicht automatisch abgeschlossen werden.');
      }
      await this.loadWorktrees();
    } catch (err: unknown) {
      const conflictInfo = extractWorktreeMergeConflict(err, wt.branch, cfg.strategy);
      if (conflictInfo) {
        this.lastMergeResult.set(conflictInfo);
        this.toast.error(
          conflictInfo.errorDetail || `Merge-Konflikt beim Mergen von „${wt.branch}“.`,
        );
      } else {
        this.toast.error(extractError(err, `Merge für Branch „${wt.branch}“ fehlgeschlagen.`));
      }
      await this.loadWorktrees();
    } finally {
      this.mergingBranch.set('');
    }
  }

  async toggleWorktreeLock(wt: WorktreeInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || wt.isMain) return;

    const action = wt.locked ? 'unlock' : 'lock';
    this.lockingPath.set(wt.path);
    try {
      const payload = wt.locked
        ? {
            path: wt.path,
            layerId: this.selectedLayerId().trim() || undefined,
          }
        : {
            path: wt.path,
            reason: 'In Zenit Ops gesperrt',
            layerId: this.selectedLayerId().trim() || undefined,
          };

      await firstValueFrom(
        this.http.post<{ locked: boolean; path: string }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/worktrees/${action}`,
          payload,
        ),
      );
      this.toast.success(
        wt.locked
          ? `Worktree „${wt.branch || wt.path}“ entsperrt.`
          : `Worktree „${wt.branch || wt.path}“ gesperrt.`,
      );
      await this.loadWorktrees();
    } catch (err: unknown) {
      this.toast.error(
        extractError(
          err,
          wt.locked ? 'Worktree konnte nicht entsperrt werden.' : 'Worktree konnte nicht gesperrt werden.',
        ),
      );
    } finally {
      this.lockingPath.set('');
    }
  }

  isForceRemove(path: string): boolean {
    return !!this.forceRemoveMap()[path];
  }

  setForceRemove(path: string, checked: boolean): void {
    this.forceRemoveMap.update((prev) => ({ ...prev, [path]: checked }));
  }

  isRemoveDeleteBranch(path: string): boolean {
    return !!this.removeDeleteBranchMap()[path];
  }

  setRemoveDeleteBranch(path: string, checked: boolean): void {
    this.removeDeleteBranchMap.update((prev) => ({ ...prev, [path]: checked }));
  }

  async removeWorktree(wt: WorktreeInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || wt.isMain) return;

    const force = this.isForceRemove(wt.path);
    const deleteBranch = !wt.isDetached && Boolean(wt.branch) && this.isRemoveDeleteBranch(wt.path);
    this.removingPath.set(wt.path);
    try {
      const res = await firstValueFrom(
        this.http.post<{ removed: string; branchDeleted?: boolean }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/worktrees/remove`,
          {
            path: wt.path,
            force,
            deleteBranch,
            layerId: this.selectedLayerId().trim() || undefined,
          },
        ),
      );
      if (this.activeDiff()?.path === wt.path) {
        this.activeDiff.set(null);
      }
      if (this.agentFormPath() === wt.path) {
        this.closeAgentForm();
      }
      if (this.prFormPath() === wt.path) {
        this.closePrForm();
      }
      this.dismissCreatedPr(wt.path);
      this.toast.success(
        res.branchDeleted
          ? `Worktree „${wt.branch || wt.path}“ inklusive Branch entfernt.`
          : `Worktree „${wt.branch || wt.path}“ entfernt.`,
      );
      await this.loadWorktrees();
    } catch (err: unknown) {
      this.toast.error(
        extractError(
          err,
          'Worktree konnte nicht entfernt werden (bei ungespeicherten Änderungen ggf. Force aktivieren).',
        ),
      );
    } finally {
      this.removingPath.set('');
    }
  }

  shortSha(sha?: string): string {
    return shortSha(sha);
  }

  formatNumber(value: number): string {
    return formatWorktreeNumber(value);
  }

  formatTimestamp(iso?: string): string {
    return formatWorktreeTimestamp(iso);
  }

  async copyText(text: string, label: string): Promise<void> {
    const copied = await copyToClipboard(text);
    if (copied) {
      this.toast.success(`${label} in die Zwischenablage kopiert.`);
    } else {
      this.toast.error('Konnte nicht in die Zwischenablage kopieren.');
    }
  }
}
