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
import { extractError } from '../../core/utils/error.util';
import { GitForgeReleaseStudioComponent } from '../git-forge/git-forge-release-studio.component';
import {
  ReleaseLayerOption,
  buildReleaseLayerOptions,
  parseReleaseQueryParams,
  resolveActiveDetectedRepo,
  resolveDetectedLayerId,
  resolveInitialLayerId,
} from './releases-ui.util';

@Component({
  selector: 'app-releases',
  standalone: true,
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
  templateUrl: './releases.component.html',
  styleUrl: './releases.component.css',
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

  readonly layerOptions = computed<ReleaseLayerOption[]>(() =>
    buildReleaseLayerOptions(this.state.selectedWorkspace()?.layers, this.detectedRepos()),
  );

  readonly activeDetected = computed<DetectedForgeRepo | null>(() =>
    resolveActiveDetectedRepo(this.detectedRepos(), this.selectedLayerId()),
  );

  private instancesLoaded = false;
  private lastWorkspaceId = '';

  constructor() {
    const queryParams = parseReleaseQueryParams((name) =>
      this.route.snapshot.queryParamMap.get(name),
    );
    if (queryParams.layerId) {
      this.requestedLayerId = queryParams.layerId;
      this.selectedLayerId.set(queryParams.layerId);
    }
    if (queryParams.tag) {
      this.initialTag.set(queryParams.tag);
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
      this.selectedLayerId.set(resolveInitialLayerId(ws?.layers, this.requestedLayerId));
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
      this.toast.error(extractError(err, 'Forge-Instanzen konnten nicht geladen werden.'));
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
      const nextLayer = resolveDetectedLayerId(repos, currentLayer);
      if (nextLayer !== currentLayer) {
        this.selectedLayerId.set(nextLayer);
      }
    } catch (err: unknown) {
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.toast.error(extractError(err, 'Forge-Erkennung für den Workspace fehlgeschlagen.'));
    }
  }
}
