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
  ZPanel,
  ZPanelActions,
  ZSelect,
} from 'zenit-ui';
import type { DuplicateReport, SimilarityReport } from '../../core/models';
import { clampPercent, formatInt, riskBadgeStatus, riskLabel, shortPath } from './graph-ui.util';
import {
  DUPLICATE_THRESHOLD_OPTIONS,
  SIMILAR_LIMIT_OPTIONS,
  similarityBadgeStatus,
} from './graph-v5-lab.util';

@Component({
  selector: 'app-graph-v5-similarity-panel',
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZSelect,
    ZAlert,
    ZEmptyState,
    ZMetrics,
    ZMetric,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-v5-similarity-panel.component.html',
  styleUrl: './graph-v5-similarity-panel.component.css',
})
export class GraphV5SimilarityPanelComponent {
  readonly selectedNodeFile = input.required<string>();
  readonly similarTargetInput = input.required<string>();
  readonly similarLimit = input.required<number>();
  readonly loadingSimilar = input.required<boolean>();
  readonly similarityError = input.required<string>();
  readonly similarityReport = input.required<SimilarityReport | null>();
  readonly topSimilarityPct = input.required<number>();

  readonly minSimilarity = input.required<number>();
  readonly loadingDuplicates = input.required<boolean>();
  readonly duplicateError = input.required<string>();
  readonly duplicateReport = input.required<DuplicateReport | null>();
  readonly highSeverityDuplicateCount = input.required<number>();

  readonly similarTargetInputChange = output<string>();
  readonly similarLimitChange = output<number | string>();
  readonly searchSimilar = output<void>();
  readonly applySelectedNode = output<void>();
  readonly pivotTarget = output<string>();
  readonly minSimilarityChange = output<number | string>();
  readonly scanDuplicates = output<void>();
  readonly nodeSelected = output<string>();

  readonly similarLimitOptions = SIMILAR_LIMIT_OPTIONS;
  readonly duplicateThresholdOptions = DUPLICATE_THRESHOLD_OPTIONS;

  readonly clampPercent = clampPercent;
  readonly formatInt = formatInt;
  readonly riskBadgeStatus = riskBadgeStatus;
  readonly riskLabel = riskLabel;
  readonly shortPath = shortPath;
  readonly similarityBadgeStatus = similarityBadgeStatus;
}
