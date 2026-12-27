import {
  ChangeDetectionStrategy,
  Component,
  input,
  output,
} from '@angular/core';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZEmptyState,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import type {
  DetectedForgeRepo,
  ForgeCIPipeline,
} from '../../core/forge.models';
import type { ForgeSelectedJobMeta } from './forge-ci-log-viewer.component';
import {
  formatForgeDate,
  formatPipelineStatus,
  isCancelableStatus,
  isRunningStatus,
  pipelineBadgeStatus,
  shortSha,
} from './git-forge-ui.util';

@Component({
  selector: 'app-forge-ci-pipelines',
  standalone: true,
  imports: [
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZIcon,
    ZTable,
    ZTableContainer,
    ZAlert,
    ZEmptyState,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './forge-ci-pipelines.component.html',
  styleUrl: './forge-ci-pipelines.component.css',
})
export class ForgeCiPipelinesComponent {
  readonly workspaceId = input<string>('');
  readonly detected = input<DetectedForgeRepo | null>(null);
  readonly pipelines = input<ForgeCIPipeline[]>([]);
  readonly loadingPipelines = input<boolean>(false);
  readonly pipelineError = input<string>('');
  readonly loadingLogId = input<string>('');
  readonly selectedJobId = input<string | null>(null);
  readonly loadingJobLogId = input<string>('');
  readonly retryingId = input<string>('');
  readonly cancelingId = input<string>('');
  readonly debuggingId = input<string>('');

  readonly refreshPipelines = output<void>();
  readonly openJobLog = output<ForgeSelectedJobMeta>();
  readonly openPipelineLogs = output<ForgeCIPipeline>();
  readonly cancelPipeline = output<ForgeCIPipeline>();
  readonly retryPipeline = output<ForgeCIPipeline>();
  readonly debugPipeline = output<ForgeCIPipeline>();

  readonly isRunningStatus = isRunningStatus;
  readonly isCancelableStatus = isCancelableStatus;
  readonly pipelineBadgeStatus = pipelineBadgeStatus;
  readonly formatPipelineStatus = formatPipelineStatus;
  readonly shortSha = shortSha;
  readonly formatDate = formatForgeDate;
}
