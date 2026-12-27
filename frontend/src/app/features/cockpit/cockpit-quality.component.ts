import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZDisclosure,
  ZEmptyAction,
  ZEmptyState,
  ZIcon,
} from 'zenit-ui';
import { QualityCheckResult, QualityReport } from '../../core/models';
import { formatDurationSec, formatTimestamp } from './cockpit-ui.util';

@Component({
  selector: 'app-cockpit-quality',
  imports: [
    ZAlert,
    ZAlertAction,
    ZBadge,
    ZButton,
    ZDisclosure,
    ZEmptyAction,
    ZEmptyState,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './cockpit-quality.component.html',
  styleUrl: './cockpit-quality.component.css',
})
export class CockpitQualityComponent {
  readonly qualityReport = input<QualityReport | null>(null);
  readonly qualityError = input<string>('');
  readonly runningQuality = input<boolean>(false);
  readonly autofixingCheckId = input<string>('');
  readonly open = input<boolean>(false);
  readonly expandedChecks = input<Record<string, boolean>>({});
  readonly summary = input<string>('');

  readonly openChange = output<boolean>();
  readonly runQualityChecks = output<void>();
  readonly autofixCheck = output<QualityCheckResult>();
  readonly checkOutputOpenChange = output<{ checkId: string; open: boolean }>();

  readonly formatDurationSec = formatDurationSec;
  readonly formatTimestamp = formatTimestamp;

  isCheckOpen(check: QualityCheckResult): boolean {
    return Boolean(this.expandedChecks()[check.id]);
  }
}
