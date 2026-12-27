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
  ZNum,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import type { GQLPreset, GQLResult } from '../../core/models';
import { formatDecimal3, formatInt } from './graph-ui.util';
import {
  nodeKindStatus,
  presetCategoryLabel,
  presetCategoryStatus,
} from './graph-v4-intel.util';

@Component({
  selector: 'app-graph-v4-gql-panel',
  standalone: true,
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
    ZIcon,
    ZTableContainer,
    ZTable,
    ZNum,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-v4-gql-panel.component.html',
  styleUrl: './graph-v4-gql-panel.component.css',
})
export class GraphV4GqlPanelComponent {
  readonly gqlQuery = input.required<string>();
  readonly loadingGql = input.required<boolean>();
  readonly gqlError = input.required<string>();
  readonly gqlPresets = input.required<GQLPreset[]>();
  readonly gqlResult = input<GQLResult | null>(null);

  readonly gqlQueryChange = output<string>();
  readonly runRequested = output<void>();
  readonly resetRequested = output<void>();
  readonly presetApplied = output<GQLPreset>();
  readonly highlightMatchesRequested = output<GQLResult>();
  readonly clearHighlightsRequested = output<void>();
  readonly inspectNode = output<string>();

  readonly formatInt = formatInt;
  readonly formatDecimal3 = formatDecimal3;
  readonly presetCategoryStatus = presetCategoryStatus;
  readonly presetCategoryLabel = presetCategoryLabel;
  readonly nodeKindStatus = nodeKindStatus;

  isPresetActive(preset: GQLPreset): boolean {
    return this.gqlQuery().trim() === preset.query.trim();
  }
}
