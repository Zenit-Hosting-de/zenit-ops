import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  signal,
} from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import {
  ZButton,
  ZIcon,
  ZPanel,
  ZToast,
} from 'zenit-ui';
import { ForgeApiService } from '../../core/forge-api.service';
import type {
  DetectedForgeRepo,
  ForgeCIJob,
  ForgeCIJobLog,
  ForgeCIPipeline,
  ForgeCloneResult,
  ForgeInstance,
  ForgeRemoteRepo,
} from '../../core/forge.models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import {
  ForgeCiLogViewerComponent,
  type ForgeSelectedJobMeta,
} from './forge-ci-log-viewer.component';
import { ForgeCiPipelinesComponent } from './forge-ci-pipelines.component';
import { ForgeCiReposPanelComponent } from './forge-ci-repos-panel.component';

@Component({
  selector: 'app-git-forge-ci-repos',
  standalone: true,
  imports: [
    RouterLink,
    ZPanel,
    ZButton,
    ZIcon,
    ForgeCiPipelinesComponent,
    ForgeCiLogViewerComponent,
    ForgeCiReposPanelComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-forge-ci-repos.component.html',
  styleUrl: './git-forge-ci-repos.component.css',
})
export class GitForgeCiReposComponent {
  readonly mode = input<'ci' | 'repos-releases'>('ci');
  readonly workspaceId = input<string>('');
  readonly layerId = input<string>('');
  readonly instances = input<ForgeInstance[]>([]);
  readonly detected = input<DetectedForgeRepo | null>(null);

  private readonly forgeApi = inject(ForgeApiService);
  private readonly state = inject(WorkstationStateService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  // CI Pipelines state
  readonly pipelines = signal<ForgeCIPipeline[]>([]);
  readonly loadingPipelines = signal<boolean>(false);
  readonly pipelineError = signal<string>('');
  readonly selectedLogPipeline = signal<ForgeCIPipeline | null>(null);
  readonly pipelineLog = signal<string>('');
  readonly loadingLogId = signal<string>('');
  readonly selectedJobMeta = signal<ForgeSelectedJobMeta | null>(null);
  readonly selectedJobLog = signal<ForgeCIJobLog | null>(null);
  readonly loadingJobLogId = signal<string>('');
  readonly jobLogError = signal<string>('');
  readonly retryingId = signal<string>('');
  readonly cancelingId = signal<string>('');
  readonly debuggingId = signal<string>('');

  // Remote Repositories & Clone state
  readonly selectedInstanceId = signal<string>('');
  readonly repoSearch = signal<string>('');
  readonly remoteRepos = signal<ForgeRemoteRepo[]>([]);
  readonly loadingRepos = signal<boolean>(false);
  readonly reposLoadedOnce = signal<boolean>(false);
  readonly reposError = signal<string>('');

  readonly cloneUrl = signal<string>('');
  readonly cloneTargetDir = signal<string>('');
  readonly cloneFolderName = signal<string>('');
  readonly addAsWorkspace = signal<boolean>(true);
  readonly cloning = signal<boolean>(false);
  readonly lastCloneResult = signal<ForgeCloneResult | null>(null);

  readonly canClone = computed<boolean>(() => {
    return (
      Boolean(this.selectedInstanceId()) &&
      Boolean(this.cloneUrl().trim()) &&
      Boolean(this.cloneTargetDir().trim()) &&
      !this.cloning()
    );
  });

  private pipelinesReqSeq = 0;
  private jobLogReqSeq = 0;

  constructor() {
    // Auto-select default or first available Forge instance
    effect(() => {
      const list = this.instances();
      const current = this.selectedInstanceId();
      if (list.length === 0) {
        if (current) {
          this.selectedInstanceId.set('');
        }
        return;
      }
      if (!current || !list.some((inst) => inst.id === current)) {
        const preferred = list.find((inst) => inst.isDefault) ?? list[0];
        this.selectedInstanceId.set(preferred.id);
      }
    });

    // Auto-load CI pipelines whenever mode, workspaceId, or layerId changes
    effect(() => {
      const currentMode = this.mode();
      const wsId = this.workspaceId();
      const lid = this.layerId();

      if (currentMode === 'ci') {
        this.selectedLogPipeline.set(null);
        this.pipelineLog.set('');
        this.closeJobLog();
        if (wsId) {
          void this.loadPipelines(wsId, lid);
        } else {
          this.pipelines.set([]);
          this.pipelineError.set('');
        }
      }
    });
  }

  async loadPipelines(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.pipelinesReqSeq;
    this.loadingPipelines.set(true);
    this.pipelineError.set('');
    try {
      const res = await this.forgeApi.listPipelines(wsId, {
        layerId: lid || undefined,
        limit: 25,
      });
      if (seq !== this.pipelinesReqSeq) return;
      this.pipelines.set(res.pipelines ?? []);
    } catch (err: unknown) {
      if (seq !== this.pipelinesReqSeq) return;
      this.pipelines.set([]);
      this.pipelineError.set(extractError(err, 'CI-Pipelines konnten nicht abgerufen werden.'));
    } finally {
      if (seq === this.pipelinesReqSeq) {
        this.loadingPipelines.set(false);
      }
    }
  }

  async loadPipelineLogs(pipeline: ForgeCIPipeline): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.loadingLogId.set(pipeline.id);
    try {
      const res = await this.forgeApi.getPipelineLogs(wsId, pipeline.id, {
        layerId: this.layerId() || undefined,
      });
      this.selectedLogPipeline.set(pipeline);
      this.pipelineLog.set(res.log ?? '');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Pipeline-Logs konnten nicht geladen werden.'));
    } finally {
      this.loadingLogId.set('');
    }
  }

  closePipelineLogs(): void {
    this.selectedLogPipeline.set(null);
    this.pipelineLog.set('');
  }

  async loadJobLog(pipeline: ForgeCIPipeline, job: ForgeCIJob): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || !job.id) return;
    const seq = ++this.jobLogReqSeq;
    this.selectedJobMeta.set({ pipeline, job });
    this.loadingJobLogId.set(job.id);
    this.jobLogError.set('');
    this.selectedJobLog.set(null);
    try {
      const res = await this.forgeApi.getJobLog(wsId, job.id, {
        layerId: this.layerId() || undefined,
      });
      if (seq !== this.jobLogReqSeq) return;
      this.selectedJobLog.set(res);
    } catch (err: unknown) {
      if (seq !== this.jobLogReqSeq) return;
      const msg = extractError(err, `Job-Log für „${job.name}“ konnte nicht geladen werden.`);
      this.jobLogError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.jobLogReqSeq) {
        this.loadingJobLogId.set('');
      }
    }
  }

  closeJobLog(): void {
    this.jobLogReqSeq++;
    this.selectedJobMeta.set(null);
    this.selectedJobLog.set(null);
    this.loadingJobLogId.set('');
    this.jobLogError.set('');
  }

  async copyLogText(text: string, label: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(text);
      this.toast.success(`${label} in die Zwischenablage kopiert.`);
    } catch {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  async retryPipeline(pipeline: ForgeCIPipeline): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.retryingId.set(pipeline.id);
    try {
      await this.forgeApi.retryPipeline(wsId, pipeline.id, {
        layerId: this.layerId() || undefined,
      });
      this.toast.success(`Pipeline ${pipeline.id} wurde erneut gestartet.`);
      await this.loadPipelines();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Pipeline-Retry fehlgeschlagen.'));
    } finally {
      this.retryingId.set('');
    }
  }

  async cancelPipeline(pipeline: ForgeCIPipeline): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.cancelingId.set(pipeline.id);
    try {
      await this.forgeApi.cancelPipeline(wsId, pipeline.id, {
        layerId: this.layerId() || undefined,
      });
      this.toast.success(`Pipeline ${pipeline.id} abgebrochen.`);
      await this.loadPipelines();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Pipeline konnte nicht abgebrochen werden.'));
    } finally {
      this.cancelingId.set('');
    }
  }

  async debugPipelineWithAI(pipeline: ForgeCIPipeline): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.debuggingId.set(pipeline.id);
    try {
      await this.forgeApi.debugPipeline(wsId, pipeline.id, {
        layerId: this.layerId() || undefined,
      });
      this.toast.success(
        `KI-Debugging für Pipeline ${pipeline.id} gestartet — Weiterleitung zu Mission Control.`,
      );
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'KI-Debugging konnte nicht gestartet werden.'));
    } finally {
      this.debuggingId.set('');
    }
  }

  onInstanceChange(instanceId: string): void {
    this.selectedInstanceId.set(instanceId);
    this.reposError.set('');
  }

  async loadInstanceRepos(): Promise<void> {
    const forgeId = this.selectedInstanceId();
    if (!forgeId) {
      this.toast.warning('Bitte zuerst eine Git-Forge-Instanz auswählen.');
      return;
    }
    this.loadingRepos.set(true);
    this.reposError.set('');
    try {
      const res = await this.forgeApi.listInstanceRepos(forgeId, this.repoSearch().trim(), 40);
      this.remoteRepos.set(res.repos ?? []);
      this.reposLoadedOnce.set(true);
    } catch (err: unknown) {
      this.remoteRepos.set([]);
      this.reposError.set(
        extractError(err, 'Remote-Repositories konnten nicht geladen werden.'),
      );
    } finally {
      this.loadingRepos.set(false);
    }
  }

  selectRepoForClone(repo: ForgeRemoteRepo): void {
    this.cloneUrl.set(repo.cloneUrl);
    this.cloneFolderName.set(repo.name);
    this.lastCloneResult.set(null);
    this.toast.info(
      `Repository „${repo.fullPath}“ für das Klonen übernommen. Zielverzeichnis prüfen und klonen.`,
    );
  }

  async cloneSelectedRepo(): Promise<void> {
    const forgeId = this.selectedInstanceId();
    const url = this.cloneUrl().trim();
    const targetDir = this.cloneTargetDir().trim();
    const folderName = this.cloneFolderName().trim();

    if (!forgeId || !url || !targetDir) {
      this.toast.warning('Instanz, Clone-URL und Zielverzeichnis sind erforderlich.');
      return;
    }

    this.cloning.set(true);
    this.lastCloneResult.set(null);
    try {
      const res = await this.forgeApi.cloneRepo(forgeId, {
        cloneUrl: url,
        targetDir,
        folderName: folderName || undefined,
        addWorkspace: this.addAsWorkspace(),
        workspaceName: folderName || undefined,
      });
      this.lastCloneResult.set(res.clone);
      await this.state.refreshWorkspaces();
      this.toast.success(`Repository erfolgreich geklont nach ${res.clone.repoPath}`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Repository konnte nicht geklont werden.'));
    } finally {
      this.cloning.set(false);
    }
  }
}
