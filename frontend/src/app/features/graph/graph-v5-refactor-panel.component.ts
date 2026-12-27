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
} from 'zenit-ui';
import type { SymbolRefactorPreview } from '../../core/models';
import {
  clampPercent,
  formatFileLine,
  formatInt,
  riskBadgeStatus,
  riskLabel,
} from './graph-ui.util';
import { formatFileLineCol } from './graph-v5-lab.util';

@Component({
  selector: 'app-graph-v5-refactor-panel',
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
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-v5-refactor-panel.component.html',
  styleUrl: './graph-v5-refactor-panel.component.css',
})
export class GraphV5RefactorPanelComponent {
  readonly refactorSymbolInput = input.required<string>();
  readonly refactorNewNameInput = input.required<string>();
  readonly selectedNodeSymbols = input.required<string[]>();
  readonly loadingRefactor = input.required<boolean>();
  readonly refactorError = input.required<string>();
  readonly refactorPreview = input.required<SymbolRefactorPreview | null>();

  readonly refactorSymbolInputChange = output<string>();
  readonly refactorNewNameInputChange = output<string>();
  readonly pickSymbol = output<string>();
  readonly runPreview = output<void>();
  readonly clearPreview = output<void>();
  readonly nodeSelected = output<string>();

  readonly clampPercent = clampPercent;
  readonly formatFileLine = formatFileLine;
  readonly formatFileLineCol = formatFileLineCol;
  readonly formatInt = formatInt;
  readonly riskBadgeStatus = riskBadgeStatus;
  readonly riskLabel = riskLabel;
}
