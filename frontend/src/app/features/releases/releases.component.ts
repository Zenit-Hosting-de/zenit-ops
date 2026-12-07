import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, RouterLink } from '@angular/router';
import {
  ZButton,
  ZEmptyAction,
  ZEmptyState,
  ZIcon,
  ZPageHeader,
  ZSelect,
  ZToast,
} from 'zenit-ui';
import { ForgeApiService } from '../../core/forge-api.service';
import { DetectedForgeRepo, ForgeInstance } from '../../core/forge.models';
import { WorkstationStateService } from '../../core/stream.service';
import { GitForgeReleaseStudioComponent } from '../git-forge/git-forge-release-studio.component';

@Component({
  selector: 'app-releases',
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZButton,
    ZIcon,
    ZSelect,
    ZEmptyState,
    ZEmptyAction,
    GitForgeReleaseStudioComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="ops-page">
      <z-page-header
        title="Release-Planung &amp; Publishing"
        sub="Git-Tags, SemVer-Vorschläge, Conventional-Commits-Changelog, CHANGELOG.md &amp; 1-Klick GitHub-/GitLab-Release mit Token-Push"
      >
        @if (layerOptions().length > 0) {
          <z-select>
            <select
              aria-label="Layer auswählen"
              [ngModel]="selectedLayerId()"
              (ngModelChange)="onLayerChange($event)"
            >
              @for (opt of layerOptions(); track opt.id) {
                <option [value]="opt.id">{{ opt.label }}</option>
              }
            </select>
          </z-select>
        }

        <a zBtn="secondary" size="sm" routerLink="/pipelines">
          <z-icon name="account_tree" size="sm" />
          Pipelines &amp; Deploy
        </a>
        <a zBtn="secondary" size="sm" routerLink="/git-forge">
          <z-icon name="hub" size="sm" />
          GitHub &amp; GitLab
        </a>
      </z-page-header>

      @if (state.selectedWorkspace(); as ws) {
        <app-git-forge-release-studio
          [workspaceId]="ws.id"
          [layerId]="selectedLayerId()"
          [initialTag]="initialTag()"
          [instances]="instances()"
          [detected]="activeDetected()"
        />
      } @else {
        <z-empty-state title="Kein Workspace gewählt">
          Wähle in der Seitenleiste ein Git-Repository aus, um Git-Tags, SemVer-Vorschläge,
          Changelog-Entwürfe und GitHub-/GitLab-Releases zu verwalten.
          <div class="z-cluster" zEmptyAction>
            <a zBtn="primary" routerLink="/repos">Repos verwalten</a>
            <a zBtn="secondary" routerLink="/git-forge">
              <z-icon name="hub" size="sm" />
              GitHub &amp; GitLab
            </a>
          </div>
        </z-empty-state>
      }
    </div>
  `,
})
export class ReleasesComponent {
  readonly state = inject(WorkstationStateService);
  private readonly route = inject(ActivatedRoute);
  private readonly forgeApi = inject(ForgeApiService);
  private readonly toast = inject(ZToast);

  readonly instances = signal<ForgeInstance[]>([]);
  readonly detectedRepos = signal<DetectedForgeRepo[]>([]);
  readonly selectedLayerId = signal<string>('');
  readonly initialTag = signal<string>('');
  private requestedLayerId = '';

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
    if (layerId) {
      return list.find((item) => item.layerId === layerId) ?? list[0];
    }
    return list[0];
  });

  private instancesLoaded = false;
  private lastWorkspaceId = '';

  constructor() {
    const qLayer = (this.route.snapshot.queryParamMap.get('layerId') ?? '').trim();
    const qTag = (this.route.snapshot.queryParamMap.get('tag') ?? '').trim();
    if (qLayer) {
      this.requestedLayerId = qLayer;
      this.selectedLayerId.set(qLayer);
    }
    if (qTag) {
      this.initialTag.set(qTag);
    }

    effect(() => {
      if (!this.instancesLoaded) {
        this.instancesLoaded = true;
        void this.loadInstances();
      }

      const ws = this.state.selectedWorkspace();
      const wsId = ws?.id ?? '';
      if (wsId === this.lastWorkspaceId) {
        return;
      }
      this.lastWorkspaceId = wsId;
      const requested = this.requestedLayerId;
      const hasRequested = !!requested && !!ws?.layers?.some((l) => l.id === requested);
      this.selectedLayerId.set(hasRequested ? requested : (ws?.layers?.[0]?.id ?? ''));
      this.detectedRepos.set([]);

      if (wsId) {
        void this.detectWorkspace(wsId);
      }
    });
  }

  onLayerChange(layerId: string): void {
    this.selectedLayerId.set(layerId);
  }

  private async loadInstances(): Promise<void> {
    try {
      const res = await this.forgeApi.listInstances();
      this.instances.set(res.instances ?? []);
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Forge-Instanzen konnten nicht geladen werden.'));
    }
  }

  private async detectWorkspace(workspaceId: string): Promise<void> {
    if (!workspaceId) return;
    try {
      const res = await this.forgeApi.detectWorkspace(workspaceId);
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      const repos = res.repos ?? [];
      this.detectedRepos.set(repos);

      const currentLayer = this.selectedLayerId();
      if (
        repos.length > 0 &&
        (!currentLayer || !repos.some((r) => (r.layerId ?? '') === currentLayer))
      ) {
        this.selectedLayerId.set(repos[0].layerId ?? '');
      }
    } catch (err: unknown) {
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.toast.error(this.extractError(err, 'Forge-Erkennung für den Workspace fehlgeschlagen.'));
    }
  }

  private extractError(err: unknown, fallback: string): string {
    const record = err as { error?: { error?: string; message?: string }; message?: string } | null;
    return record?.error?.error || record?.error?.message || record?.message || fallback;
  }
}
