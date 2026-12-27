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
  ZTable,
  ZTableContainer,
  ZToggle,
} from 'zenit-ui';
import type { ArchGuardReport, ArchRule, ArchViolation } from '../../core/models';
import {
  formatInt,
  formatTimestamp,
  severityBadgeStatus,
  severityLabel,
  shortPath,
} from './graph-ui.util';
import {
  ruleKindLabel,
  type RuleKindOption,
  type RuleSeverityOption,
} from './graph-v3-studio.util';

@Component({
  selector: 'app-graph-v3-guard-panel',
  standalone: true,
  imports: [
    FormsModule,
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
    ZTable,
    ZTableContainer,
    ZToggle,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-v3-guard-panel.component.html',
  styleUrl: './graph-v3-guard-panel.component.css',
})
export class GraphV3GuardPanelComponent {
  private static nextInstanceId = 0;

  readonly idPrefix = `gv3-guard-${++GraphV3GuardPanelComponent.nextInstanceId}`;

  readonly guardReport = input<ArchGuardReport | null>(null);
  readonly loadingGuard = input<boolean>(false);
  readonly savingRules = input<boolean>(false);
  readonly guardError = input<string>('');
  readonly editableRules = input<readonly ArchRule[]>([]);
  readonly rulesDirty = input<boolean>(false);

  readonly newRuleName = input<string>('');
  readonly newRuleKind = input<RuleKindOption>('forbid_edge');
  readonly newRuleSeverity = input<RuleSeverityOption>('warning');
  readonly newRuleFromPattern = input<string>('');
  readonly newRuleToPattern = input<string>('');
  readonly newRuleThreshold = input<number | null>(0);

  readonly newRuleNameChange = output<string>();
  readonly newRuleKindChange = output<string>();
  readonly newRuleSeverityChange = output<string>();
  readonly newRuleFromPatternChange = output<string>();
  readonly newRuleToPatternChange = output<string>();
  readonly newRuleThresholdChange = output<number | null>();

  readonly addRuleRequest = output<void>();
  readonly resetRules = output<void>();
  readonly saveRules = output<void>();
  readonly toggleRule = output<{ ruleId: string; enabled: boolean }>();
  readonly deleteRuleRequest = output<string>();
  readonly highlightViolation = output<ArchViolation>();
  readonly highlightAllViolations = output<ArchViolation[]>();
  readonly inspectNode = output<string>();

  readonly formatInt = formatInt;
  readonly formatTimestamp = formatTimestamp;
  readonly severityBadgeStatus = severityBadgeStatus;
  readonly severityLabel = severityLabel;
  readonly shortPath = shortPath;
  readonly ruleKindLabel = ruleKindLabel;

  onThresholdChange(value: number | string | null): void {
    if (value === null || value === '') {
      this.newRuleThresholdChange.emit(null);
      return;
    }
    const parsed = Number(value);
    this.newRuleThresholdChange.emit(Number.isFinite(parsed) ? parsed : null);
  }
}
