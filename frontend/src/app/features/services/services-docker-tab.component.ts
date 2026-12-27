import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSelect,
  ZSkeleton,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import type {
  DockerComposeAction,
  DockerContainerInspect,
  DockerContainerStats,
} from '../../core/devops-deep-api.service';
import type {
  ComposeStackInfo,
  DockerActionResult,
  DockerContainerInfo,
  DockerOverview,
} from '../../core/models';
import {
  DOCKER_DETAIL_TAB_OPTIONS,
  DOCKER_EXEC_PRESETS,
  DOCKER_LOG_TAIL_OPTIONS,
  DockerContainerAction,
  DockerContainerBusyAction,
  DockerDetailTab,
  containerStateBadge,
  containerStateLabel,
  formatInspectJson,
  isContainerRunning,
} from './services-ui.util';

@Component({
  selector: 'app-services-docker-tab',
  imports: [
    FormsModule,
    ZAlert,
    ZAlertAction,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZMetric,
    ZMetrics,
    ZPanel,
    ZPanelActions,
    ZSegment,
    ZSelect,
    ZSkeleton,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './services-docker-tab.component.html',
  styleUrl: './services-docker-tab.component.css',
})
export class ServicesDockerTabComponent {
  readonly overview = input<DockerOverview | null>(null);
  readonly loading = input<boolean>(false);
  readonly error = input<string>('');
  readonly busyStackPath = input<string>('');
  readonly busyStackAction = input<DockerComposeAction | ''>('');
  readonly busyContainerId = input<string>('');
  readonly busyContainerAction = input<DockerContainerBusyAction>('');
  readonly dockerRemoveForce = input<boolean>(false);
  readonly lastAction = input<DockerActionResult | null>(null);

  readonly selectedContainer = input<DockerContainerInfo | null>(null);
  readonly detailTab = input<DockerDetailTab>('logs');
  readonly containerLogs = input<string>('');
  readonly loadingContainerLogs = input<boolean>(false);
  readonly dockerLogTail = input<number>(120);
  readonly containerInspect = input<DockerContainerInspect | null>(null);
  readonly loadingContainerInspect = input<boolean>(false);
  readonly containerInspectError = input<string>('');
  readonly containerStats = input<DockerContainerStats | null>(null);
  readonly loadingContainerStats = input<boolean>(false);
  readonly containerStatsError = input<string>('');
  readonly dockerExecCommand = input<string>('ls -la');
  readonly runningContainerExec = input<boolean>(false);
  readonly dockerExecError = input<string>('');
  readonly dockerExecResult = input<DockerActionResult | null>(null);

  readonly reloadDocker = output<void>();
  readonly composeAction = output<{ stack: ComposeStackInfo; action: DockerComposeAction }>();
  readonly clearLastAction = output<void>();
  readonly copyContent = output<{ text: string; label: string }>();
  readonly dockerRemoveForceChange = output<boolean>();
  readonly controlContainer = output<{
    container: DockerContainerInfo;
    action: DockerContainerAction;
  }>();
  readonly removeContainer = output<DockerContainerInfo>();
  readonly openContainerDetail = output<{ container: DockerContainerInfo; tab: DockerDetailTab }>();
  readonly closeContainerDetail = output<void>();
  readonly detailTabChange = output<string>();
  readonly dockerLogTailChange = output<number>();
  readonly reloadContainerLogs = output<DockerContainerInfo>();
  readonly reloadContainerInspect = output<DockerContainerInfo>();
  readonly reloadContainerStats = output<DockerContainerInfo>();
  readonly dockerExecCommandChange = output<string>();
  readonly runContainerExec = output<void>();

  readonly dockerTailOptions = DOCKER_LOG_TAIL_OPTIONS;
  readonly dockerExecPresets = DOCKER_EXEC_PRESETS;
  readonly dockerDetailTabOptions = DOCKER_DETAIL_TAB_OPTIONS;

  readonly isContainerRunning = isContainerRunning;
  readonly containerStateBadge = containerStateBadge;
  readonly containerStateLabel = containerStateLabel;
  readonly formatInspectJson = formatInspectJson;

  readonly inspectEnvEntries = computed<{ key: string; value: string }[]>(() => {
    const envMap = this.containerInspect()?.env;
    if (!envMap) return [];
    return Object.entries(envMap)
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([key, value]) => ({ key, value }));
  });

  onTailChange(tail: number): void {
    this.dockerLogTailChange.emit(Number(tail) || 120);
  }
}
