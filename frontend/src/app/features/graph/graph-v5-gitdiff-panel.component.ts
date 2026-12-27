import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZNum,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import type { GitArchDiffReport } from '../../core/models';
import {
  clampPercent,
  formatDecimal3,
  formatInt,
  riskBadgeStatus,
  riskLabel,
  shortPath,
} from './graph-ui.util';
import {
  GIT_REF_PRESETS,
  complexityDeltaStatus,
  diffFileStatus,
  diffFileStatusLabel,
  formatSignedInt,
} from './graph-v5-lab.util';

@Component({
  selector: 'app-graph-v5-gitdiff-panel',
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZAlert,
    ZEmptyState,
    ZMetrics,
    ZMetric,
    ZIcon,
    ZTableContainer,
    ZTable,
    ZNum,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-v5-gitdiff-panel.component.html',
  styleUrl: './graph-v5-gitdiff-panel.component.css',
})
export class GraphV5GitdiffPanelComponent {
  readonly gitBaseRefInput = input.required<string>();
  readonly loadingGitDiff = input.required<boolean>();
  readonly gitDiffError = input.required<string>();
  readonly gitDiffReport = input.required<GitArchDiffReport | null>();

  readonly gitBaseRefInputChange = output<string>();
  readonly applyPreset = output<string>();
  readonly runDiff = output<void>();
  readonly nodeSelected = output<string>();

  readonly gitRefPresets = GIT_REF_PRESETS;

  readonly clampPercent = clampPercent;
  readonly complexityDeltaStatus = complexityDeltaStatus;
  readonly diffFileStatus = diffFileStatus;
  readonly diffFileStatusLabel = diffFileStatusLabel;
  readonly formatDecimal3 = formatDecimal3;
  readonly formatInt = formatInt;
  readonly formatSignedInt = formatSignedInt;
  readonly riskBadgeStatus = riskBadgeStatus;
  readonly riskLabel = riskLabel;
  readonly shortPath = shortPath;
}
