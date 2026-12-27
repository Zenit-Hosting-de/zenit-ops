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
  ZIcon,
} from 'zenit-ui';
import type {
  ForgeCIJob,
  ForgeCIJobLog,
  ForgeCIPipeline,
} from '../../core/forge.models';
import {
  formatPipelineStatus,
  isRunningStatus,
  pipelineBadgeStatus,
} from './git-forge-ui.util';

export interface ForgeSelectedJobMeta {
  pipeline: ForgeCIPipeline;
  job: ForgeCIJob;
}

export interface ForgeCopyLogPayload {
  text: string;
  label: string;
}

@Component({
  selector: 'app-forge-ci-log-viewer',
  standalone: true,
  imports: [ZAlert, ZBadge, ZButton, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './forge-ci-log-viewer.component.html',
  styleUrl: './forge-ci-log-viewer.component.css',
})
export class ForgeCiLogViewerComponent {
  readonly selectedJobMeta = input<ForgeSelectedJobMeta | null>(null);
  readonly selectedJobLog = input<ForgeCIJobLog | null>(null);
  readonly loadingJobLogId = input<string>('');
  readonly jobLogError = input<string>('');
  readonly selectedLogPipeline = input<ForgeCIPipeline | null>(null);
  readonly pipelineLog = input<string>('');

  readonly reloadJobLog = output<ForgeSelectedJobMeta>();
  readonly copyLog = output<ForgeCopyLogPayload>();
  readonly closeJobLog = output<void>();
  readonly closePipelineLogs = output<void>();

  readonly isRunningStatus = isRunningStatus;
  readonly pipelineBadgeStatus = pipelineBadgeStatus;
  readonly formatPipelineStatus = formatPipelineStatus;
}
