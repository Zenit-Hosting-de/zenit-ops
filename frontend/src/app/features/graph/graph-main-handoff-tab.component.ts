import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZDisclosure,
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
import type { ZAlertStatus, ZBadgeStatus } from 'zenit-ui';
import type {
  ContextPressure,
  HandoffRecord,
  ModelOption,
  ProviderStatus,
} from '../../core/models';
import {
  clampPercent,
  formatInt,
  formatPercent,
  formatTimestamp,
} from './graph-ui.util';

@Component({
  selector: 'app-graph-main-handoff-tab',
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
    ZAlert,
    ZAlertAction,
    ZEmptyState,
    ZMetrics,
    ZMetric,
    ZDisclosure,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-main-handoff-tab.component.html',
  styleUrl: './graph-main-handoff-tab.component.css',
})
export class GraphMainHandoffTabComponent {
  readonly scopeLabel = input.required<string>();
  readonly defaultProviderLabel = input.required<string>();
  readonly pressureModel = input<string>('');
  readonly pressure = input<ContextPressure | null>(null);
  readonly loadingPressure = input<boolean>(false);
  readonly pressureError = input<string>('');
  readonly allKnownModels = input<readonly ModelOption[]>([]);

  readonly handoffTitle = input<string>('');
  readonly handoffSummary = input<string>('');
  readonly handoffNextStepsText = input<string>('');
  readonly creatingHandoff = input<boolean>(false);
  readonly handoffs = input<readonly HandoffRecord[]>([]);
  readonly loadingHandoffs = input<boolean>(false);
  readonly handoffError = input<string>('');
  readonly deletingHandoffId = input<string>('');
  readonly resumingHandoffId = input<string>('');

  readonly resumeProvider = input<string>('');
  readonly resumeModel = input<string>('');
  readonly availableProviders = input<readonly ProviderStatus[]>([]);
  readonly resumeModelOptions = input<readonly ModelOption[]>([]);

  readonly pressureModelChange = output<string>();
  readonly reloadPressure = output<void>();
  readonly createHandoff = output<void>();
  readonly createThresholdHandoff = output<void>();
  readonly handoffTitleChange = output<string>();
  readonly handoffSummaryChange = output<string>();
  readonly handoffNextStepsTextChange = output<string>();
  readonly resetHandoffForm = output<void>();
  readonly reloadHandoffs = output<void>();
  readonly resumeProviderChange = output<string>();
  readonly resumeModelChange = output<string>();
  readonly copyText = output<{ text: string; label: string }>();
  readonly deleteHandoff = output<HandoffRecord>();
  readonly resumeHandoff = output<HandoffRecord>();

  readonly formatNumber = formatInt;
  readonly formatPercent = formatPercent;
  readonly formatTimestamp = formatTimestamp;
  readonly clampPercent = clampPercent;

  pressureBadgeStatus(level: ContextPressure['level']): ZBadgeStatus {
    if (level === 'healthy') return 'success';
    if (level === 'warning') return 'warning';
    return 'danger';
  }

  pressureAlertStatus(level: ContextPressure['level']): ZAlertStatus {
    return level === 'critical' ? 'danger' : 'warning';
  }

  pressureLevelLabel(level: ContextPressure['level']): string {
    if (level === 'healthy') return 'Gesund';
    if (level === 'warning') return 'Erhöht';
    return 'Kritisch';
  }

  triggerBadgeStatus(trigger: HandoffRecord['trigger']): ZBadgeStatus {
    if (trigger === 'context_threshold') return 'warning';
    if (trigger === 'pipeline_checkpoint') return 'info';
    return 'neutral';
  }

  triggerLabel(trigger: HandoffRecord['trigger']): string {
    if (trigger === 'context_threshold') return 'Kontext-Limit';
    if (trigger === 'pipeline_checkpoint') return 'Pipeline-Checkpoint';
    return 'Manuell';
  }
}
