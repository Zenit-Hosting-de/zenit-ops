import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import type { OnInit } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import {
  ZAlert,
  ZAlertAction,
  ZButton,
  ZEmptyAction,
  ZEmptyState,
  ZIcon,
  ZPageHeader,
  ZSelect,
  ZTabGroup,
  ZTabPanel,
  ZToast,
} from 'zenit-ui';
import { ForgeApiService } from '../../core/forge-api.service';
import { ForgeSyncApiService } from '../../core/forge-sync-api.service';
import type { GitSyncResult, GitSyncStatus } from '../../core/forge-sync.models';
import type { DetectedForgeRepo, ForgeInstance } from '../../core/forge.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import type { WorkingTreeStatus } from '../../core/git-client.models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import { GitBranchesPanelComponent } from './git-branches-panel.component';
import { GitChangesPanelComponent } from './git-changes-panel.component';
import type { LayerOption } from './git-client-ui.util';
import { buildLayerOptions, syncOpLabel } from './git-client-ui.util';
import { GitClonePanelComponent } from './git-clone-panel.component';
import { GitConflictBannerComponent } from './git-conflict-banner.component';
import { GitHistoryPanelComponent } from './git-history-panel.component';
import { GitRemotesPanelComponent } from './git-remotes-panel.component';
import { GitStashPanelComponent } from './git-stash-panel.component';
import { GitStatusBarComponent } from './git-status-bar.component';
import { GitTagsPanelComponent } from './git-tags-panel.component';

@Component({
  selector: 'app-git-client',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZAlert,
    ZAlertAction,
    ZButton,
    ZEmptyAction,
    ZEmptyState,
    ZIcon,
    ZPageHeader,
    ZSelect,
    ZTabGroup,
    ZTabPanel,
    GitBranchesPanelComponent,
    GitChangesPanelComponent,
    GitClonePanelComponent,
    GitConflictBannerComponent,
    GitHistoryPanelComponent,
    GitRemotesPanelComponent,
    GitStashPanelComponent,
    GitStatusBarComponent,
    GitTagsPanelComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-client.component.html',
  styleUrl: './git-client.component.css',
})
export class GitClientComponent implements OnInit {
  readonly state = inject(WorkstationStateService);
  private readonly gitApi = inject(GitClientApiService);
  private readonly forgeApi = inject(ForgeApiService);
  private readonly syncApi = inject(ForgeSyncApiService);
  private readonly toast = inject(ZToast);

  readonly activeTab = signal<string>(this.state.selectedWorkspace() ? 'changes' : 'clone');
  readonly selectedLayerId = signal<string>('');
  readonly refreshing = signal<boolean>(false);
  readonly useTokenHttps = signal<boolean>(true);
  readonly inspectPathRequest = signal<{ path: string; seq: number } | null>(null);

  readonly instances = signal<ForgeInstance[]>([]);
  readonly detectedRepos = signal<DetectedForgeRepo[]>([]);
  readonly syncStatus = signal<GitSyncStatus | null>(null);
  readonly lastSyncResult = signal<GitSyncResult | null>(null);
  readonly fetching = signal<boolean>(false);
  readonly pulling = signal<boolean>(false);
  readonly pushing = signal<boolean>(false);

  readonly status = signal<WorkingTreeStatus | null>(null);
  readonly loadingStatus = signal<boolean>(false);
  readonly statusError = signal<string>('');

  readonly layerOptions = computed<LayerOption[]>(() =>
    buildLayerOptions(this.state.selectedWorkspace(), this.detectedRepos()),
  );

  readonly activeLayerLabel = computed<string>(() => {
    const lid = this.selectedLayerId();
    return this.layerOptions().find((l) => l.id === lid)?.label ?? '';
  });

  readonly activeDetected = computed<DetectedForgeRepo | null>(() => {
    const list = this.detectedRepos();
    if (list.length === 0) return null;
    const lid = this.selectedLayerId();
    return lid ? list.find((item) => item.layerId === lid) ?? list[0] : list[0];
  });

  readonly isGitRepoReady = computed<boolean>(() => {
    const st = this.status();
    return st ? st.isGitRepo : true;
  });

  readonly busySync = computed<boolean>(() => this.fetching() || this.pulling() || this.pushing());

  readonly hasConflictOrOp = computed<boolean>(() => {
    const st = this.status();
    return Boolean(st && (st.inProgressOp || (st.conflicted && st.conflicted.length > 0)));
  });

  private lastWorkspaceId = '';
  private userPickedTab = false;
  private statusSeq = 0;
  private syncStatusSeq = 0;
  private inspectSeq = 0;

  constructor() {
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      untracked(() => {
        if (!this.userPickedTab) {
          this.activeTab.set(wsId ? 'changes' : 'clone');
        } else if (!wsId && this.activeTab() !== 'clone') {
          this.activeTab.set('clone');
        }

        if (wsId === this.lastWorkspaceId) return;
        this.lastWorkspaceId = wsId;
        const ws = this.state.selectedWorkspace();
        const firstLayer = ws?.layers?.[0]?.id ?? '';
        this.selectedLayerId.set(firstLayer);
        this.status.set(null);
        this.statusError.set('');
        this.detectedRepos.set([]);
        this.syncStatus.set(null);
        this.lastSyncResult.set(null);

        if (wsId) {
          void this.loadWorkspaceContext(wsId, firstLayer);
        }
      });
    });
  }

  ngOnInit(): void {
    void this.loadInstances();
  }

  onTabChange(tab: string): void {
    this.userPickedTab = true;
    this.activeTab.set(tab);
  }

  onLayerChange(layerId: string): void {
    this.selectedLayerId.set(layerId);
    this.lastSyncResult.set(null);
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (wsId) {
      void this.loadStatus(wsId, layerId);
      void this.loadSyncStatus(wsId, layerId);
    }
  }

  onInspectConflictFile(path: string): void {
    this.userPickedTab = true;
    this.activeTab.set('changes');
    this.inspectPathRequest.set({ path, seq: ++this.inspectSeq });
  }

  async onCloned(workspaceId?: string): Promise<void> {
    await this.state.refreshWorkspaces();
    if (workspaceId) this.state.selectWorkspace(workspaceId);
    await this.refreshAll();
    if (this.state.selectedWorkspace()) {
      this.userPickedTab = true;
      this.activeTab.set('changes');
    }
  }

  async refreshAll(): Promise<void> {
    this.refreshing.set(true);
    try {
      await this.loadInstances();
      await this.refreshWorkspaceContext();
    } finally {
      this.refreshing.set(false);
    }
  }

  async refreshWorkspaceContext(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (wsId) await this.loadWorkspaceContext(wsId, this.selectedLayerId());
  }

  private async loadWorkspaceContext(workspaceId: string, layerId: string): Promise<void> {
    await Promise.all([
      this.loadStatus(workspaceId, layerId),
      this.detectWorkspace(workspaceId),
      this.loadSyncStatus(workspaceId, layerId),
    ]);
  }

  async loadInstances(): Promise<void> {
    try {
      const res = await this.forgeApi.listInstances();
      this.instances.set(res.instances ?? []);
    } catch {
      // Non-fatal
    }
  }

  private async detectWorkspace(workspaceId: string): Promise<void> {
    try {
      const res = await this.forgeApi.detectWorkspace(workspaceId);
      if (this.state.selectedWorkspaceIdResolved() !== workspaceId) return;
      this.detectedRepos.set(res.repos ?? []);
    } catch {
      if (this.state.selectedWorkspaceIdResolved() !== workspaceId) return;
      this.detectedRepos.set([]);
    }
  }

  private async loadSyncStatus(
    workspaceId = this.state.selectedWorkspaceIdResolved(),
    layerId = this.selectedLayerId(),
  ): Promise<void> {
    if (!workspaceId) return;
    const seq = ++this.syncStatusSeq;
    try {
      const res = await this.syncApi.getSyncStatus(workspaceId, { layerId: layerId || undefined });
      if (
        seq !== this.syncStatusSeq ||
        this.state.selectedWorkspaceIdResolved() !== workspaceId ||
        this.selectedLayerId() !== layerId
      ) {
        return;
      }
      this.syncStatus.set(res);
    } catch {
      if (
        seq !== this.syncStatusSeq ||
        this.state.selectedWorkspaceIdResolved() !== workspaceId ||
        this.selectedLayerId() !== layerId
      ) {
        return;
      }
      this.syncStatus.set(null);
    }
  }

  async loadStatus(
    workspaceId = this.state.selectedWorkspaceIdResolved(),
    layerId = this.selectedLayerId(),
  ): Promise<void> {
    if (!workspaceId) return;
    const seq = ++this.statusSeq;
    this.loadingStatus.set(true);
    this.statusError.set('');
    try {
      const st = await this.gitApi.getStatus(workspaceId, layerId || undefined);
      if (seq !== this.statusSeq) return;
      this.status.set({
        ...st,
        staged: st.staged ?? [],
        unstaged: st.unstaged ?? [],
        untracked: st.untracked ?? [],
        conflicted: st.conflicted ?? [],
        files: st.files ?? [],
      });
    } catch (err: unknown) {
      if (seq !== this.statusSeq) return;
      this.statusError.set(extractError(err, 'Git-Status konnte nicht abgerufen werden.'));
    } finally {
      if (seq === this.statusSeq) this.loadingStatus.set(false);
    }
  }

  async runFetch(): Promise<void> {
    await this.runSyncOp('fetch', this.fetching, (wsId) =>
      this.syncApi.fetch(wsId, {
        layerId: this.selectedLayerId() || undefined,
        instanceId: this.activeDetected()?.instanceId || undefined,
        prune: true,
        tags: true,
        useTokenHttps: this.useTokenHttps(),
      }),
    );
  }

  async runPull(): Promise<void> {
    await this.runSyncOp('pull', this.pulling, (wsId) =>
      this.syncApi.pull(wsId, {
        layerId: this.selectedLayerId() || undefined,
        instanceId: this.activeDetected()?.instanceId || undefined,
        useTokenHttps: this.useTokenHttps(),
      }),
    );
  }

  async runPush(): Promise<void> {
    await this.runSyncOp('push', this.pushing, (wsId) =>
      this.syncApi.push(wsId, {
        layerId: this.selectedLayerId() || undefined,
        instanceId: this.activeDetected()?.instanceId || undefined,
        setUpstream: !this.status()?.upstream,
        useTokenHttps: this.useTokenHttps(),
      }),
    );
  }

  private async runSyncOp(
    op: 'fetch' | 'pull' | 'push',
    busySignal: ReturnType<typeof signal<boolean>>,
    exec: (wsId: string) => Promise<GitSyncResult>,
  ): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.busySync()) return;
    const label = syncOpLabel(op);
    busySignal.set(true);
    try {
      const res = await exec(wsId);
      this.lastSyncResult.set(res);
      if (res.ok) this.toast.success(`${label} erfolgreich abgeschlossen.`);
      else this.toast.error(res.error || `${label} fehlgeschlagen.`);
      await this.loadWorkspaceContext(wsId, this.selectedLayerId());
    } catch (err: unknown) {
      const msg = extractError(err, `${label} konnte nicht ausgeführt werden.`);
      this.lastSyncResult.set({ ok: false, operation: op, error: msg });
      this.toast.error(msg);
    } finally {
      busySignal.set(false);
    }
  }
}
