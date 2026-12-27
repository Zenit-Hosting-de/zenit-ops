import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZDisclosure,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZPanel,
  ZPanelActions,
  ZSelect,
} from 'zenit-ui';
import type { GraphContextPackResult, GraphSymbolLookupResult } from '../../core/models';
import { formatInt, formatPercent, shortPath } from './graph-ui.util';
import { TOKEN_BUDGET_OPTIONS, budgetUtilization } from './graph-analytics-ui.util';

@Component({
  selector: 'app-graph-analytics-context',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZSelect,
    ZCheckbox,
    ZAlert,
    ZMetrics,
    ZMetric,
    ZDisclosure,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-analytics-context.component.html',
  styleUrl: './graph-analytics-context.component.css',
})
export class GraphAnalyticsContextComponent {
  readonly taskInput = input<string>('');
  readonly focusFilesInput = input<string>('');
  readonly tokenBudget = input<number>(4000);
  readonly includeSnippets = input<boolean>(true);
  readonly includeTests = input<boolean>(true);
  readonly packing = input<boolean>(false);
  readonly packError = input<string>('');
  readonly packResult = input<GraphContextPackResult | null>(null);

  readonly symbolQueryInput = input<string>('');
  readonly lookingUpSymbol = input<boolean>(false);
  readonly symbolError = input<string>('');
  readonly symbolResult = input<GraphSymbolLookupResult | null>(null);
  readonly quickSymbolSuggestions = input<readonly string[]>([]);

  readonly taskInputChange = output<string>();
  readonly focusFilesInputChange = output<string>();
  readonly tokenBudgetChange = output<number | string>();
  readonly includeSnippetsChange = output<boolean>();
  readonly includeTestsChange = output<boolean>();
  readonly runPack = output<void>();
  readonly highlightPackedFiles = output<GraphContextPackResult>();

  readonly symbolQueryInputChange = output<string>();
  readonly runSymbolLookup = output<void>();
  readonly quickLookupSymbol = output<string>();
  readonly highlightSymbolResult = output<GraphSymbolLookupResult>();

  readonly inspectNode = output<string>();
  readonly copyText = output<{ text: string; label: string }>();

  protected readonly tokenBudgetOptions = TOKEN_BUDGET_OPTIONS;
  protected readonly budgetUtilization = budgetUtilization;
  protected readonly formatInt = formatInt;
  protected readonly formatPercent = formatPercent;
  protected readonly shortPath = shortPath;
}
