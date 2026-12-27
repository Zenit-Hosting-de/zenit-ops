import {
  ChangeDetectionStrategy,
  Component,
  input,
  output,
} from '@angular/core';
import {
  ZAlert,
  ZBadge,
  ZEmptyState,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import { SelfDevRun, SelfDevStatus } from '../../core/selfdev.models';
import {
  browserAvgScoreLabel,
  formatDuration,
  formatStepRatio,
  formatTimestamp,
  runKindLabel,
  runStatusBadge,
  runStatusLabel,
} from './self-dev-ui.util';

@Component({
  selector: 'app-self-dev-history-tab',
  standalone: true,
  imports: [
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZAlert,
    ZEmptyState,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './self-dev-history-tab.component.html',
  styleUrl: './self-dev-history-tab.component.css',
})
export class SelfDevHistoryTabComponent {
  readonly status = input.required<SelfDevStatus>();
  readonly runs = input.required<SelfDevRun[]>();
  readonly selectedRunId = input<string | null>(null);

  readonly selectRun = output<SelfDevRun>();

  readonly runKindLabel = runKindLabel;
  readonly runStatusBadge = runStatusBadge;
  readonly runStatusLabel = runStatusLabel;
  readonly formatTimestamp = formatTimestamp;
  readonly formatStepRatio = formatStepRatio;
  readonly formatDuration = formatDuration;
  readonly browserAvgScoreLabel = browserAvgScoreLabel;
}
