import {
  ChangeDetectionStrategy,
  Component,
  OnInit,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZBadge,
  ZButton,
  ZDialog,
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
import type {
  DetectedForgeRepo,
  ForgeConnectionTestResult,
  ForgeInstance,
  ForgeProvider,
} from '../../core/forge.models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import { GitForgeCiReposComponent } from './git-forge-ci-repos.component';
import {
  type ForgeInstanceFormDraft,
  GitForgeInstancesTabComponent,
  defaultForgeInstanceFormDraft,
} from './git-forge-instances-tab.component';
import { GitForgeIssuesTabComponent } from './git-forge-issues-tab.component';
import { GitForgePrsTabComponent } from './git-forge-prs-tab.component';
import { GitForgeReleaseStudioComponent } from './git-forge-release-studio.component';
import { GitForgeSyncComponent } from './git-forge-sync.component';
import { hostFromUrl, providerBadgeStatus, providerLabel } from './git-forge-ui.util';

@Component({
  selector: 'app-git-forge',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZButton,
    ZBadge,
    ZIcon,
    ZSelect,
    ZTabGroup,
    ZTabPanel,
    ZEmptyState,
    ZEmptyAction,
    GitForgeInstancesTabComponent,
    GitForgePrsTabComponent,
    GitForgeIssuesTabComponent,
    GitForgeCiReposComponent,
    GitForgeSyncComponent,
    GitForgeReleaseStudioComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-forge.component.html',
  styleUrl: './git-forge.component.css',
})
export class GitForgeComponent implements OnInit {
  readonly state = inject(WorkstationStateService);
  private readonly forgeApi = inject(ForgeApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);

  private readonly prsTab = viewChild(GitForgePrsTabComponent);
  private readonly issuesTab = viewChild(GitForgeIssuesTabComponent);

  readonly activeTab = signal<string>('instances');
  readonly refreshing = signal<boolean>(false);

  // Instances state
  readonly instances = signal<ForgeInstance[]>([]);
  readonly loadingInstances = signal<boolean>(false);
  readonly savingInstance = signal<boolean>(false);
  readonly testingInstanceId = signal<string | null>(null);
  readonly deletingInstanceId = signal<string | null>(null);
  readonly lastTestResult = signal<ForgeConnectionTestResult | null>(null);
  readonly editingInstanceId = signal<string | null>(null);
  readonly instanceForm = signal<ForgeInstanceFormDraft>(defaultForgeInstanceFormDraft());

  // Workspace/Layer auto-detection state
  readonly detectedRepos = signal<DetectedForgeRepo[]>([]);
  readonly detectingWorkspace = signal<boolean>(false);
  readonly selectedLayerId = signal<string>('');

  readonly providerLabel = providerLabel;
  readonly providerBadgeStatus = providerBadgeStatus;
  readonly hostFromUrl = hostFromUrl;

  readonly layerOptions = computed<Array<{ id: string; label: string }>>(() => {
    const ws = this.state.selectedWorkspace();
    const detected = this.detectedRepos();
    if (ws?.layers && ws.layers.length > 0) {
      return ws.layers.map((layer) => ({
        id: layer.id,
        label: layer.role ? `${layer.name} (${layer.role})` : layer.name,
      }));
    }
    if (detected.length > 1) {
      return detected.map((d) => ({
        id: d.layerId ?? '',
        label: d.layerName || d.layerId || d.fullPath || d.repoPath,
      }));
    }
    return [];
  });

  readonly activeDetected = computed<DetectedForgeRepo | null>(() => {
    const list = this.detectedRepos();
    if (list.length === 0) return null;
    const layerId = this.selectedLayerId();
    return layerId ? (list.find((item) => item.layerId === layerId) ?? list[0]) : list[0];
  });

  private lastWorkspaceId = '';

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const wsId = ws?.id ?? '';
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      untracked(() => {
        this.selectedLayerId.set(ws?.layers?.[0]?.id ?? '');
        this.detectedRepos.set([]);
        this.prsTab()?.resetForWorkspaceChange();
        this.issuesTab()?.resetForWorkspaceChange();
        if (wsId) void this.detectWorkspace(wsId);
      });
    });
  }

  ngOnInit(): void {
    void this.loadInstances();
  }

  async refreshAll(): Promise<void> {
    this.refreshing.set(true);
    try {
      await this.loadInstances();
      const ws = this.state.selectedWorkspace();
      if (ws) {
        await this.detectWorkspace(ws.id, false);
        const layerId = this.selectedLayerId();
        if (this.activeTab() === 'prs') await this.prsTab()?.loadPRs(ws.id, layerId);
        else if (this.activeTab() === 'issues') await this.issuesTab()?.loadIssues(ws.id, layerId);
      }
    } finally {
      this.refreshing.set(false);
    }
  }

  onTabChange(tab: string): void {
    this.activeTab.set(tab);
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const layerId = this.selectedLayerId();
    if (tab === 'prs') void this.prsTab()?.loadPRs(ws.id, layerId);
    else if (tab === 'issues') void this.issuesTab()?.loadIssues(ws.id, layerId);
  }

  onLayerChange(layerId: string): void {
    this.selectedLayerId.set(layerId);
    this.prsTab()?.resetForLayerChange();
    this.issuesTab()?.resetForLayerChange();
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    if (this.activeTab() === 'prs') void this.prsTab()?.loadPRs(ws.id, layerId);
    else if (this.activeTab() === 'issues') void this.issuesTab()?.loadIssues(ws.id, layerId);
  }

  // ---- Instances ----

  async loadInstances(): Promise<void> {
    this.loadingInstances.set(true);
    try {
      const res = await this.forgeApi.listInstances();
      this.instances.set(res.instances ?? []);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Forge-Instanzen konnten nicht geladen werden.'));
    } finally {
      this.loadingInstances.set(false);
    }
  }

  patchInstanceForm(update: Partial<ForgeInstanceFormDraft>): void {
    this.instanceForm.update((prev) => ({ ...prev, ...update }));
  }

  onProviderChange(provider: ForgeProvider): void {
    const prev = this.instanceForm().provider;
    const patch: Partial<ForgeInstanceFormDraft> = { provider };
    if (!this.editingInstanceId()) {
      const currentUrl = this.instanceForm().baseUrl.trim();
      if (
        !currentUrl ||
        (prev === 'github' && currentUrl === 'https://github.com') ||
        (prev === 'gitlab' && currentUrl === 'https://gitlab.com')
      ) {
        patch.baseUrl = provider === 'gitlab' ? 'https://gitlab.com' : 'https://github.com';
      }
    }
    this.patchInstanceForm(patch);
  }

  startEditInstance(inst: ForgeInstance): void {
    this.editingInstanceId.set(inst.id);
    this.instanceForm.set({
      provider: inst.provider,
      name: inst.name,
      baseUrl: inst.baseUrl,
      apiBaseUrl: inst.apiBaseUrl ?? '',
      token: '',
      defaultNamespace: inst.defaultNamespace ?? '',
      insecureSkipVerify: Boolean(inst.insecureSkipVerify),
      isDefault: Boolean(inst.isDefault),
    });
  }

  resetInstanceForm(): void {
    this.editingInstanceId.set(null);
    this.instanceForm.set(defaultForgeInstanceFormDraft());
  }

  async saveInstance(): Promise<void> {
    const form = this.instanceForm();
    const name = form.name.trim();
    const baseUrl = form.baseUrl.trim();
    if (!name || !baseUrl) {
      this.toast.warning('Bitte mindestens Name und Base URL angeben.');
      return;
    }

    const payload: Partial<ForgeInstance> = {
      name,
      provider: form.provider,
      baseUrl,
      apiBaseUrl: form.apiBaseUrl.trim() || undefined,
      defaultNamespace: form.defaultNamespace.trim() || undefined,
      insecureSkipVerify: form.insecureSkipVerify,
      isDefault: form.isDefault,
    };
    const rawToken = form.token.trim();
    if (rawToken) payload.token = rawToken;

    const editId = this.editingInstanceId();
    this.savingInstance.set(true);
    try {
      if (editId) {
        await this.forgeApi.updateInstance(editId, payload);
        this.toast.success(`Instanz „${name}“ aktualisiert.`);
      } else {
        await this.forgeApi.addInstance(payload);
        this.toast.success(`Instanz „${name}“ hinzugefügt.`);
      }
      this.resetInstanceForm();
      await this.loadInstances();
      const ws = this.state.selectedWorkspace();
      if (ws) await this.detectWorkspace(ws.id);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Instanz konnte nicht gespeichert werden.'));
    } finally {
      this.savingInstance.set(false);
    }
  }

  async testInstance(inst: ForgeInstance): Promise<void> {
    this.testingInstanceId.set(inst.id);
    try {
      const result = await this.forgeApi.testInstance(inst.id);
      this.lastTestResult.set(result);
      if (result.ok) {
        this.toast.success(
          `Verbindung zu „${inst.name}“ erfolgreich (${result.latencyMs}\u00a0ms).`,
        );
        await this.loadInstances();
      } else {
        this.toast.error(result.error || `Verbindungstest für „${inst.name}“ fehlgeschlagen.`);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Verbindungstest fehlgeschlagen.'));
    } finally {
      this.testingInstanceId.set(null);
    }
  }

  async deleteInstance(inst: ForgeInstance): Promise<void> {
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Forge-Instanz „${inst.name}“ löschen?`,
        body: `Die konfigurierte ${providerLabel(inst.provider)}-Instanz (${inst.baseUrl}) inklusive gespeichertem Access Token wird dauerhaft entfernt.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.deletingInstanceId.set(inst.id);
    try {
      await this.forgeApi.deleteInstance(inst.id);
      if (this.editingInstanceId() === inst.id) this.resetInstanceForm();
      if (this.lastTestResult()?.instanceId === inst.id) this.lastTestResult.set(null);
      this.toast.success(`Instanz „${inst.name}“ gelöscht.`);
      await this.loadInstances();
      const ws = this.state.selectedWorkspace();
      if (ws) await this.detectWorkspace(ws.id);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Instanz konnte nicht gelöscht werden.'));
    } finally {
      this.deletingInstanceId.set(null);
    }
  }

  // ---- Workspace Detection ----

  async detectWorkspace(workspaceId: string, reloadActiveTab = true): Promise<void> {
    if (!workspaceId) return;
    this.detectingWorkspace.set(true);
    try {
      const res = await this.forgeApi.detectWorkspace(workspaceId);
      if (this.state.selectedWorkspace()?.id !== workspaceId) return;
      const repos = res.repos ?? [];
      this.detectedRepos.set(repos);

      let layerId = this.selectedLayerId();
      if (
        repos.length > 0 &&
        (!layerId || !repos.some((r) => (r.layerId ?? '') === layerId))
      ) {
        layerId = repos[0].layerId ?? '';
        this.selectedLayerId.set(layerId);
      }

      if (reloadActiveTab) {
        if (this.activeTab() === 'prs') void this.prsTab()?.loadPRs(workspaceId, layerId);
        else if (this.activeTab() === 'issues') void this.issuesTab()?.loadIssues(workspaceId, layerId);
      }
    } catch (err: unknown) {
      if (this.state.selectedWorkspace()?.id !== workspaceId) return;
      this.toast.error(extractError(err, 'Workspace-Erkennung fehlgeschlagen.'));
    } finally {
      if (this.state.selectedWorkspace()?.id === workspaceId) {
        this.detectingWorkspace.set(false);
      }
    }
  }
}
