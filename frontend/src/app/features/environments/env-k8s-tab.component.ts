import {
  ChangeDetectionStrategy,
  Component,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import { EnvironmentsApiService } from '../../core/environments-api.service';
import {
  EnvPodLogsResult,
  Environment,
  EnvironmentK8sSnapshot,
} from '../../core/environments.models';
import { extractError } from '../../core/utils/error.util';
import { podPhaseStatus } from './environments-ui.util';

@Component({
  selector: 'app-env-k8s-tab',
  standalone: true,
  imports: [
    RouterLink,
    ZAlert,
    ZBadge,
    ZButton,
    ZIcon,
    ZPanel,
    ZPanelActions,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './env-k8s-tab.component.html',
  styleUrl: './env-k8s-tab.component.css',
})
export class EnvK8sTabComponent {
  private readonly api = inject(EnvironmentsApiService);

  readonly workspaceId = input.required<string>();
  readonly selectedEnv = input<Environment | null>(null);
  readonly isCreatingNew = input.required<boolean>();
  readonly resetToken = input<number>(0);

  readonly errorChange = output<string | null>();

  readonly loadingK8s = signal<boolean>(false);
  readonly k8sSnapshot = signal<EnvironmentK8sSnapshot | null>(null);
  readonly selectedPodLogName = signal<string | null>(null);
  readonly loadingPodLogs = signal<boolean>(false);
  readonly podLogs = signal<EnvPodLogsResult | null>(null);
  readonly podLogsError = signal<string | null>(null);

  readonly podPhaseStatus = podPhaseStatus;

  private snapshotReqSeq = 0;
  private podLogsReqSeq = 0;

  constructor() {
    effect(() => {
      this.resetToken();
      untracked(() => {
        this.snapshotReqSeq++;
        this.loadingK8s.set(false);
        this.k8sSnapshot.set(null);
        this.closePodLogs();
      });
    });
  }

  async loadK8sSnapshot(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    const seq = ++this.snapshotReqSeq;
    this.loadingK8s.set(true);
    this.errorChange.emit(null);
    try {
      const snap = await this.api.getEnvironmentK8s(wsId, env.id);
      if (seq !== this.snapshotReqSeq || this.selectedEnv()?.id !== env.id) return;
      this.k8sSnapshot.set({
        namespace: snap.namespace ?? env.kubeNamespace ?? '',
        kubeContext: snap.kubeContext ?? env.kubeContext ?? '',
        pods: snap.pods ?? [],
        deployments: snap.deployments ?? [],
        services: snap.services ?? [],
        ingresses: snap.ingresses ?? [],
        error: snap.error,
      });
    } catch (err: unknown) {
      if (seq === this.snapshotReqSeq && this.selectedEnv()?.id === env.id) {
        this.errorChange.emit(extractError(err));
      }
    } finally {
      if (seq === this.snapshotReqSeq) {
        this.loadingK8s.set(false);
      }
    }
  }

  async loadPodLogs(podName: string, tail = 120): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env || !podName) return;

    const seq = ++this.podLogsReqSeq;
    this.selectedPodLogName.set(podName);
    this.loadingPodLogs.set(true);
    this.podLogsError.set(null);
    try {
      const res = await this.api.getK8sPodLogs(wsId, env.id, podName, tail);
      if (
        seq === this.podLogsReqSeq &&
        this.selectedEnv()?.id === env.id &&
        this.selectedPodLogName() === podName
      ) {
        this.podLogs.set(res);
      }
    } catch (err: unknown) {
      if (
        seq === this.podLogsReqSeq &&
        this.selectedEnv()?.id === env.id &&
        this.selectedPodLogName() === podName
      ) {
        this.podLogsError.set(extractError(err));
      }
    } finally {
      if (seq === this.podLogsReqSeq) {
        this.loadingPodLogs.set(false);
      }
    }
  }

  closePodLogs(): void {
    this.podLogsReqSeq++;
    this.selectedPodLogName.set(null);
    this.podLogs.set(null);
    this.podLogsError.set(null);
    this.loadingPodLogs.set(false);
  }
}
