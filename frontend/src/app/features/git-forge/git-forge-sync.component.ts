import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  signal,
} from '@angular/core';
import { ZToast } from 'zenit-ui';
import { ForgeSyncApiService } from '../../core/forge-sync-api.service';
import type {
  ForgeBranchesResponse,
  GitSyncResult,
  GitSyncStatus,
  TagResult,
} from '../../core/forge-sync.models';
import type { DetectedForgeRepo, ForgeInstance } from '../../core/forge.models';
import { extractError } from '../../core/utils/error.util';
import { ForgeSyncBranchesPanelComponent } from './forge-sync-branches-panel.component';
import { ForgeSyncOperationsPanelComponent } from './forge-sync-operations-panel.component';
import { ForgeSyncStatusPanelComponent } from './forge-sync-status-panel.component';
import { ForgeSyncTagsPanelComponent } from './forge-sync-tags-panel.component';
import { buildBranchRows, providerLabel } from './git-forge-ui.util';
import type { BranchRow } from './git-forge-ui.util';

@Component({
  selector: 'app-git-forge-sync',
  standalone: true,
  imports: [
    ForgeSyncStatusPanelComponent,
    ForgeSyncOperationsPanelComponent,
    ForgeSyncBranchesPanelComponent,
    ForgeSyncTagsPanelComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-forge-sync.component.html',
  styleUrl: './git-forge-sync.component.css',
})
export class GitForgeSyncComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly instances = input<ForgeInstance[]>([]);
  readonly detected = input<DetectedForgeRepo | null>(null);

  private readonly syncApi = inject(ForgeSyncApiService);
  private readonly toast = inject(ZToast);

  // Sync status & auth state
  readonly syncStatus = signal<GitSyncStatus | null>(null);
  readonly loadingStatus = signal<boolean>(false);
  readonly statusError = signal<string>('');
  readonly selectedInstanceId = signal<string>('');
  readonly useTokenHttps = signal<boolean>(false);

  // Fetch & Pull options
  readonly pullRebase = signal<boolean>(false);
  readonly pullAutostash = signal<boolean>(false);
  readonly fetchPrune = signal<boolean>(true);
  readonly fetching = signal<boolean>(false);
  readonly pulling = signal<boolean>(false);

  // Commit & Push options
  readonly commitMessage = signal<string>('');
  readonly pushSetUpstream = signal<boolean>(false);
  readonly pushTags = signal<boolean>(false);
  readonly pushForceWithLease = signal<boolean>(false);
  readonly pushing = signal<boolean>(false);

  // Live sync output
  readonly lastResult = signal<GitSyncResult | null>(null);

  // Branches state
  readonly branchesResponse = signal<ForgeBranchesResponse | null>(null);
  readonly loadingBranches = signal<boolean>(false);
  readonly branchesError = signal<string>('');
  readonly switchingBranch = signal<string>('');
  readonly newBranchName = signal<string>('');
  readonly startPoint = signal<string>('');
  readonly creatingBranch = signal<boolean>(false);

  // Tags state
  readonly tagName = signal<string>('');
  readonly tagMessage = signal<string>('');
  readonly tagAnnotated = signal<boolean>(true);
  readonly tagPush = signal<boolean>(true);
  readonly creatingTag = signal<boolean>(false);
  readonly lastTagResult = signal<TagResult | null>(null);

  readonly isGitRepoReady = computed<boolean>(() => {
    const st = this.syncStatus();
    return st ? st.isGitRepo : true;
  });

  readonly busySync = computed<boolean>(() => {
    return this.fetching() || this.pulling() || this.pushing();
  });

  readonly activeBranchName = computed<string>(() => {
    return this.branchesResponse()?.currentBranch || this.syncStatus()?.branch || '';
  });

  readonly localTags = computed<string[]>(() => {
    return this.syncStatus()?.localTags ?? [];
  });

  readonly effectiveFullPath = computed<string>(() => {
    return this.syncStatus()?.fullPath || this.detected()?.fullPath || '';
  });

  readonly effectiveProviderLabel = computed<string>(() => {
    return providerLabel(this.syncStatus()?.provider || this.detected()?.provider);
  });

  readonly commitMessageHint = computed<string>(() => {
    const st = this.syncStatus();
    if (st && (!st.clean || st.dirtyCount > 0)) {
      return `${st.dirtyCount} lokale Änderung(en) erkannt — mit Commit-Nachricht werden sie vor dem Push gestaged und committet.`;
    }
    return 'Leer lassen, um nur bereits erstellte Commits zu pushen.';
  });

  readonly canCreateBranch = computed<boolean>(() => {
    return (
      Boolean(this.workspaceId()) &&
      Boolean(this.newBranchName().trim()) &&
      !this.creatingBranch() &&
      !this.switchingBranch()
    );
  });

  readonly canCreateTag = computed<boolean>(() => {
    return (
      Boolean(this.workspaceId()) &&
      Boolean(this.tagName().trim()) &&
      !this.creatingTag()
    );
  });

  readonly branchRows = computed<BranchRow[]>(() => {
    return buildBranchRows(
      this.branchesResponse(),
      this.syncStatus(),
      this.activeBranchName(),
    );
  });

  private statusReqSeq = 0;
  private branchesReqSeq = 0;
  private lastContextKey = '';

  constructor() {
    // Keep instance override valid if configured instances change
    effect(() => {
      const list = this.instances();
      const selected = this.selectedInstanceId();
      if (selected && !list.some((inst) => inst.id === selected)) {
        this.selectedInstanceId.set('');
      }
    });

    // Auto-load sync status and branches whenever workspace, layer, or instance override changes
    effect(() => {
      const wsId = this.workspaceId();
      const lid = this.layerId();
      const instId = this.selectedInstanceId();

      const contextKey = `${wsId}::${lid}`;
      if (contextKey !== this.lastContextKey) {
        this.lastContextKey = contextKey;
        this.lastResult.set(null);
        this.lastTagResult.set(null);
      }

      if (!wsId) {
        this.syncStatus.set(null);
        this.statusError.set('');
        this.branchesResponse.set(null);
        this.branchesError.set('');
        return;
      }

      void this.loadSyncStatus(wsId, lid, instId);
      void this.loadBranches(wsId, lid, instId);
    });
  }

  onInstanceOverrideChange(instanceId: string): void {
    this.selectedInstanceId.set(instanceId);
  }

  async refreshAll(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    const lid = this.layerId();
    const instId = this.selectedInstanceId();
    await Promise.all([
      this.loadSyncStatus(wsId, lid, instId),
      this.loadBranches(wsId, lid, instId),
    ]);
  }

  async loadSyncStatus(
    wsId = this.workspaceId(),
    lid = this.layerId(),
    instId = this.selectedInstanceId(),
  ): Promise<void> {
    if (!wsId) return;
    const seq = ++this.statusReqSeq;
    this.loadingStatus.set(true);
    this.statusError.set('');
    try {
      const status = await this.syncApi.getSyncStatus(wsId, {
        layerId: lid || undefined,
        instanceId: instId || undefined,
      });
      if (seq !== this.statusReqSeq) return;
      this.syncStatus.set(status);
    } catch (err: unknown) {
      if (seq !== this.statusReqSeq) return;
      this.statusError.set(
        extractError(err, 'Git-Sync-Status konnte nicht abgerufen werden.'),
      );
    } finally {
      if (seq === this.statusReqSeq) {
        this.loadingStatus.set(false);
      }
    }
  }

  async loadBranches(
    wsId = this.workspaceId(),
    lid = this.layerId(),
    instId = this.selectedInstanceId(),
  ): Promise<void> {
    if (!wsId) return;
    const seq = ++this.branchesReqSeq;
    this.loadingBranches.set(true);
    this.branchesError.set('');
    try {
      const res = await this.syncApi.listBranches(wsId, {
        layerId: lid || undefined,
        instanceId: instId || undefined,
        limit: 100,
      });
      if (seq !== this.branchesReqSeq) return;
      this.branchesResponse.set(res);
    } catch (err: unknown) {
      if (seq !== this.branchesReqSeq) return;
      this.branchesResponse.set(null);
      this.branchesError.set(
        extractError(err, 'Remote-Branches konnten nicht abgerufen werden.'),
      );
    } finally {
      if (seq === this.branchesReqSeq) {
        this.loadingBranches.set(false);
      }
    }
  }

  async runFetch(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.busySync()) return;

    this.fetching.set(true);
    try {
      const res = await this.syncApi.fetch(wsId, {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        prune: this.fetchPrune(),
        tags: true,
        useTokenHttps: this.useTokenHttps(),
      });
      this.lastResult.set(res);
      if (res.ok) {
        this.toast.success('Fetch (inkl. Tags) erfolgreich abgeschlossen.');
      } else {
        this.toast.error(res.error || 'Fetch fehlgeschlagen.');
      }
      await this.refreshAll();
    } catch (err: unknown) {
      const msg = extractError(err, 'Fetch konnte nicht ausgeführt werden.');
      this.lastResult.set({ ok: false, operation: 'fetch', error: msg });
      this.toast.error(msg);
    } finally {
      this.fetching.set(false);
    }
  }

  async runPull(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.busySync()) return;

    this.pulling.set(true);
    try {
      const res = await this.syncApi.pull(wsId, {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        rebase: this.pullRebase(),
        autostash: this.pullAutostash(),
        useTokenHttps: this.useTokenHttps(),
      });
      this.lastResult.set(res);
      if (res.ok) {
        this.toast.success('Pull erfolgreich abgeschlossen.');
      } else {
        this.toast.error(res.error || 'Pull fehlgeschlagen.');
      }
      await this.refreshAll();
    } catch (err: unknown) {
      const msg = extractError(err, 'Pull konnte nicht ausgeführt werden.');
      this.lastResult.set({ ok: false, operation: 'pull', error: msg });
      this.toast.error(msg);
    } finally {
      this.pulling.set(false);
    }
  }

  async runPush(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.busySync()) return;

    const msgText = this.commitMessage().trim();
    this.pushing.set(true);
    try {
      const res = await this.syncApi.push(wsId, {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        commitMessage: msgText || undefined,
        setUpstream: this.pushSetUpstream(),
        pushTags: this.pushTags(),
        forceWithLease: this.pushForceWithLease(),
        useTokenHttps: this.useTokenHttps(),
      });
      this.lastResult.set(res);
      if (res.ok) {
        this.commitMessage.set('');
        this.toast.success('Push erfolgreich abgeschlossen.');
      } else {
        this.toast.error(res.error || 'Push fehlgeschlagen.');
      }
      await this.refreshAll();
    } catch (err: unknown) {
      const msg = extractError(err, 'Push konnte nicht ausgeführt werden.');
      this.lastResult.set({ ok: false, operation: 'push', error: msg });
      this.toast.error(msg);
    } finally {
      this.pushing.set(false);
    }
  }

  async switchToBranch(branch: string): Promise<void> {
    const wsId = this.workspaceId();
    const target = branch.trim();
    if (!wsId || !target || this.switchingBranch() || this.creatingBranch()) return;

    this.switchingBranch.set(target);
    try {
      const res = await this.syncApi.switchBranch(wsId, {
        layerId: this.layerId() || undefined,
        branch: target,
        create: false,
      });
      this.lastResult.set(res);
      if (res.ok) {
        this.toast.success(`Auf Branch „${target}“ gewechselt.`);
      } else {
        this.toast.error(res.error || `Wechsel zu Branch „${target}“ fehlgeschlagen.`);
      }
      await this.refreshAll();
    } catch (err: unknown) {
      const msg = extractError(err, `Wechsel zu Branch „${target}“ fehlgeschlagen.`);
      this.lastResult.set({ ok: false, operation: 'switch_branch', branch: target, error: msg });
      this.toast.error(msg);
    } finally {
      this.switchingBranch.set('');
    }
  }

  async createAndSwitchBranch(): Promise<void> {
    const wsId = this.workspaceId();
    const branch = this.newBranchName().trim();
    const start = this.startPoint().trim();
    if (!wsId || !branch) {
      this.toast.warning('Bitte einen gültigen Branch-Namen angeben.');
      return;
    }

    this.creatingBranch.set(true);
    try {
      const res = await this.syncApi.switchBranch(wsId, {
        layerId: this.layerId() || undefined,
        branch,
        create: true,
        startPoint: start || undefined,
      });
      this.lastResult.set(res);
      if (res.ok) {
        this.newBranchName.set('');
        this.startPoint.set('');
        this.toast.success(`Branch „${branch}“ erstellt und ausgecheckt.`);
      } else {
        this.toast.error(res.error || `Branch „${branch}“ konnte nicht erstellt werden.`);
      }
      await this.refreshAll();
    } catch (err: unknown) {
      const msg = extractError(err, `Branch „${branch}“ konnte nicht erstellt werden.`);
      this.lastResult.set({ ok: false, operation: 'switch_branch', branch, error: msg });
      this.toast.error(msg);
    } finally {
      this.creatingBranch.set(false);
    }
  }

  async runCreateTag(): Promise<void> {
    const wsId = this.workspaceId();
    const name = this.tagName().trim();
    const message = this.tagMessage().trim();
    if (!wsId || !name) {
      this.toast.warning('Bitte einen Tag-Namen angeben.');
      return;
    }

    this.creatingTag.set(true);
    try {
      const res = await this.syncApi.createTag(wsId, {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        tagName: name,
        message: message || undefined,
        annotated: this.tagAnnotated(),
        push: this.tagPush(),
        useTokenHttps: this.useTokenHttps(),
      });
      this.lastTagResult.set(res);
      if (res.ok) {
        this.tagName.set('');
        this.tagMessage.set('');
        this.toast.success(
          res.pushed
            ? `Tag „${res.tagName}“ erstellt und gepusht.`
            : `Tag „${res.tagName}“ lokal erstellt.`,
        );
      } else {
        this.toast.error(res.error || `Tag „${name}“ konnte nicht erstellt werden.`);
      }
      await this.loadSyncStatus();
    } catch (err: unknown) {
      const msg = extractError(err, `Tag „${name}“ konnte nicht erstellt werden.`);
      this.lastTagResult.set({
        ok: false,
        tagName: name,
        annotated: this.tagAnnotated(),
        pushed: false,
        error: msg,
      });
      this.toast.error(msg);
    } finally {
      this.creatingTag.set(false);
    }
  }

  clearLastResult(): void {
    this.lastResult.set(null);
  }
}
