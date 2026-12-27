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
  ZDisclosure,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZSpinner,
} from 'zenit-ui';
import { SelfDevRun } from '../../core/selfdev.models';
import {
  browserAvgScoreLabel,
  effectiveAgentOutput,
  formatDuration,
  formatLogTail,
  formatStepRatio,
  formatTimestamp,
  gradeBadgeStatus,
  isAgentStepRunning,
  lineCountLabel,
  logTailLineCount,
  phaseBadgeStatus,
  phaseLabel,
  runPanelTitle,
  runStatusBadge,
  runStatusLabel,
  shortId,
  shouldShowAgentStream,
  stepStatusIcon,
  stepStatusIconClass,
  stepTrackKey,
} from './self-dev-ui.util';

export interface CopyRequestEvent {
  text: string;
  successMessage: string;
}

@Component({
  selector: 'app-self-dev-run-panel',
  standalone: true,
  imports: [
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZIcon,
    ZAlert,
    ZDisclosure,
    ZSpinner,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './self-dev-run-panel.component.html',
  styleUrl: './self-dev-run-panel.component.css',
})
export class SelfDevRunPanelComponent {
  readonly run = input.required<SelfDevRun>();
  readonly prodPort = input.required<number>();
  readonly activeRunId = input<string | null>(null);
  readonly loadingRunDetail = input.required<boolean>();
  readonly cancelingRun = input.required<boolean>();
  readonly startingPromote = input.required<boolean>();
  readonly isAnyRunActive = input.required<boolean>();
  readonly liveAgentStreamByRun = input.required<Record<string, string>>();

  readonly focusActiveRun = output<void>();
  readonly cancelRun = output<string>();
  readonly promoteReadyRun = output<void>();
  readonly copyRequested = output<CopyRequestEvent>();

  readonly runPanelTitle = runPanelTitle;
  readonly runStatusBadge = runStatusBadge;
  readonly runStatusLabel = runStatusLabel;
  readonly shortId = shortId;
  readonly formatStepRatio = formatStepRatio;
  readonly formatDuration = formatDuration;
  readonly formatTimestamp = formatTimestamp;
  readonly stepTrackKey = stepTrackKey;
  readonly stepStatusIcon = stepStatusIcon;
  readonly stepStatusIconClass = stepStatusIconClass;
  readonly phaseBadgeStatus = phaseBadgeStatus;
  readonly phaseLabel = phaseLabel;
  readonly lineCountLabel = lineCountLabel;
  readonly shouldShowAgentStream = shouldShowAgentStream;
  readonly isAgentStepRunning = isAgentStepRunning;
  readonly effectiveAgentOutput = effectiveAgentOutput;
  readonly browserAvgScoreLabel = browserAvgScoreLabel;
  readonly gradeBadgeStatus = gradeBadgeStatus;
  readonly logTailLineCount = logTailLineCount;
  readonly formatLogTail = formatLogTail;

  emitCopy(text: string, successMessage: string): void {
    this.copyRequested.emit({ text, successMessage });
  }
}
