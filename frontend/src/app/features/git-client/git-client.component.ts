import {
  ChangeDetectionStrategy,
  Component,
  OnInit,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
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
import { GitSyncResult, GitSyncStatus } from '../../core/forge-sync.models';
import { DetectedForgeRepo, ForgeInstance } from '../../core/forge.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import { WorkingTreeStatus } from '../../core/git-client.models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import { GitBranchesPanelComponent } from './git-branches-panel.component';
import { GitChangesPanelComponent } from './git-changes-panel.component';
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
  styles: `
    .git-hub-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .git-tab-body {
      display: grid;
      gap: var(--space-4);
      padding-top: var(--space-4);
      min-width: 0;
    }
  `,
  template: `
    <div class="ops-page">
      <z-page-header
        title="Git Studio"
        sub="Zentraler Git-Hub: Staging, Diff, Commits, Historie, Branches, Merge/Rebase, Konflikte, Stashes, Remotes &amp; Klonen"
      >
        @if (layerOptions().length > 0) {
          <z-select>
            <select
              aria-label="Multi-Repo Layer auswählen"
              [ngModel]="selectedLayerId()"
              (ngModelChange)="onLayerChange($event)"
            >
              @for (opt of layerOptions(); track opt.id) {
                <option [value]="opt.id">{{ opt.label }}</option>
              }
            </select>
          </z-select>
        }

        @if (state.selectedWorkspace()) {
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="fetching()"
            [disabled]="busySync() || !isGitRepoReady()"
            (click)="runFetch()"
          >
            <z-icon name="cloud_download" size="sm" />
            Fetch
          </button>

          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="pulling()"
            [disabled]="busySync() || !isGitRepoReady()"
            (click)="runPull()"
          >
            <z-icon name="download" size="sm" />
            Pull
          </button>

          <button
            zBtn="primary"
            size="sm"
            type="button"
            [loading]="pushing()"
            [disabled]="busySync() || !isGitRepoReady()"
            (click)="runPush()"
          >
            <z-icon name="upload" size="sm" />
            Push
          </button>
        }

        <button
          zBtn="secondary"
          size="sm"
          type="button"
          [loading]="refreshing() || loadingStatus()"
          (click)="refreshAll()"
        >
          <z-icon name="refresh" size="sm" />
          Neu laden
        </button>
      </z-page-header>

      <nav class="git-hub-bar" aria-label="Git-Verwandte Bereiche">
        <span class="caption z-muted">Schnellzugriff Git-Ökosystem</span>
        <div class="z-cluster">
          <a zBtn="ghost" size="sm" routerLink="/worktrees">
            <z-icon name="fork_right" size="sm" />
            Worktrees
          </a>
          <a zBtn="ghost" size="sm" routerLink="/git-forge">
            <z-icon name="hub" size="sm" />
            GitHub &amp; GitLab
          </a>
          <a zBtn="ghost" size="sm" routerLink="/releases">
            <z-icon name="new_releases" size="sm" />
            Releases
          </a>
          <a zBtn="ghost" size="sm" routerLink="/repos">
            <z-icon name="folder_copy" size="sm" />
            Workspaces &amp; Repos
          </a>
        </div>
      </nav>

      @if (state.selectedWorkspace(); as ws) {
        <app-git-status-bar
          [workspaceName]="ws.name"
          [status]="status()"
          [loadingStatus]="loadingStatus()"
          [statusError]="statusError()"
          [detected]="activeDetected()"
          [syncStatus]="syncStatus()"
          [lastSyncResult]="lastSyncResult()"
          (retryStatus)="loadStatus()"
          (dismissSyncResult)="lastSyncResult.set(null)"
        />

        @if (hasConflictOrOp()) {
          <app-git-conflict-banner
            [workspaceId]="ws.id"
            [layerId]="selectedLayerId()"
            [layerLabel]="activeLayerLabel()"
            [status]="status()"
            (mutated)="refreshAll()"
            (inspectFile)="onInspectConflictFile($event)"
          />
        }
      }

      <z-tab-group ariaLabel="Git Studio Bereiche" [value]="activeTab()" (valueChange)="onTabChange($event)">
        <z-tab-panel value="changes" label="Änderungen &amp; Commit">
          @if (activeTab() === 'changes') {
            <div class="git-tab-body">
              @if (!state.selectedWorkspace()) {
                <z-empty-state title="Kein Workspace ausgewählt">
                  Klone direkt ein Repository im Tab „Klonen &amp; Neues Repo“ oder wähle links einen bestehenden Workspace aus.
                  <button zBtn="primary" type="button" zEmptyAction (click)="onTabChange('clone')">
                    Repository klonen / erstellen
                  </button>
                </z-empty-state>
              } @else if (status() && !status()!.isGitRepo) {
                <z-alert status="warning" title="Kein initialisiertes Git-Repository" icon="warning">
                  Der aktuelle Pfad ({{ status()!.repoPath }}) ist kein Git-Repository. Du kannst im Tab „Klonen &amp; Neues Repo“ ein neues Repository initialisieren oder klonen.
                  <button zAlertAction zBtn="secondary" size="sm" type="button" (click)="onTabChange('clone')">
                    Zum Klonen-Tab
                  </button>
                </z-alert>
              } @else {
                <app-git-changes-panel
                  [workspaceId]="state.selectedWorkspaceIdResolved()"
                  [layerId]="selectedLayerId()"
                  [status]="status()"
                  [detectedInstanceId]="activeDetected()?.instanceId ?? ''"
                  [useTokenHttps]="useTokenHttps()"
                  [inspectPathRequest]="inspectPathRequest()"
                  (useTokenHttpsChange)="useTokenHttps.set($event)"
                  (pushResultReceived)="lastSyncResult.set($event)"
                  (statusChanged)="refreshWorkspaceContext()"
                />
              }
            </div>
          }
        </z-tab-panel>

        <z-tab-panel value="history" label="Historie &amp; Commits">
          @if (activeTab() === 'history') {
            <div class="git-tab-body">
              @if (state.selectedWorkspace(); as ws) {
                <app-git-history-panel
                  [workspaceId]="ws.id"
                  [layerId]="selectedLayerId()"
                  (mutated)="refreshAll()"
                />
              } @else {
                <z-empty-state title="Kein Workspace ausgewählt">
                  Wähle links einen Workspace aus oder klone ein Repository, um Commit-Historie, Diffs, Cherry-Pick, Revert und Reset zu nutzen.
                  <button zBtn="primary" type="button" zEmptyAction (click)="onTabChange('clone')">Repository klonen</button>
                </z-empty-state>
              }
            </div>
          }
        </z-tab-panel>

        <z-tab-panel value="branches" label="Branches, Merge &amp; Stashes">
          @if (activeTab() === 'branches') {
            <div class="git-tab-body">
              @if (state.selectedWorkspace(); as ws) {
                <app-git-branches-panel
                  [workspaceId]="ws.id"
                  [layerId]="selectedLayerId()"
                  [instances]="instances()"
                  (mutated)="refreshAll()"
                />
                <app-git-stash-panel
                  [workspaceId]="ws.id"
                  [layerId]="selectedLayerId()"
                  (mutated)="refreshAll()"
                />
              } @else {
                <z-empty-state title="Kein Workspace ausgewählt">
                  Wähle links einen Workspace aus oder klone ein Repository, um Branches zu wechseln, zu mergen, zu rebasen und Stashes zu verwalten.
                  <button zBtn="primary" type="button" zEmptyAction (click)="onTabChange('clone')">Repository klonen</button>
                </z-empty-state>
              }
            </div>
          }
        </z-tab-panel>

        <z-tab-panel value="clone" label="Klonen &amp; Neues Repo">
          @if (activeTab() === 'clone') {
            <div class="git-tab-body">
              <app-git-clone-panel [instances]="instances()" (cloned)="onCloned($event)" />
            </div>
          }
        </z-tab-panel>

        <z-tab-panel value="remotes" label="Remotes, Submodules &amp; Tags">
          @if (activeTab() === 'remotes') {
            <div class="git-tab-body">
              @if (state.selectedWorkspace(); as ws) {
                <app-git-remotes-panel
                  [workspaceId]="ws.id"
                  [layerId]="selectedLayerId()"
                  (mutated)="refreshAll()"
                />
                <app-git-tags-panel
                  [workspaceId]="ws.id"
                  [layerId]="selectedLayerId()"
                  [instances]="instances()"
                  (mutated)="refreshAll()"
                />
              } @else {
                <z-empty-state title="Kein Workspace ausgewählt">
                  Wähle links einen Workspace aus oder klone ein Repository, um Remotes, Submodules und Tags zu verwalten.
                  <button zBtn="primary" type="button" zEmptyAction (click)="onTabChange('clone')">Repository klonen</button>
                </z-empty-state>
              }
            </div>
          }
        </z-tab-panel>
      </z-tab-group>
    </div>
  `,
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

  readonly layerOptions = computed<Array<{ id: string; label: string }>>(() => {
    const ws = this.state.selectedWorkspace();
    if (ws?.layers && ws.layers.length > 0) {
      return ws.layers.map((layer) => ({
        id: layer.id,
        label: layer.role ? `${layer.name} (${layer.role})` : layer.name,
      }));
    }
    const detected = this.detectedRepos();
    if (detected.length > 1) {
      return detected.map((d) => ({
        id: d.layerId ?? '',
        label: d.layerName || d.layerId || d.fullPath || d.repoPath,
      }));
    }
    return [];
  });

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
    try {
      const res = await this.syncApi.getSyncStatus(workspaceId, { layerId: layerId || undefined });
      if (this.state.selectedWorkspaceIdResolved() !== workspaceId) return;
      this.syncStatus.set(res);
    } catch {
      if (this.state.selectedWorkspaceIdResolved() !== workspaceId) return;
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
    const label = op === 'fetch' ? 'Fetch' : op === 'pull' ? 'Pull' : 'Push';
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
