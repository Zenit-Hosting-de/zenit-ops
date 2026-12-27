import {
  ChangeDetectionStrategy,
  Component,
  input,
  output,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZDisclosure,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZPanel,
  ZSelect,
} from 'zenit-ui';
import {
  EnvArchApplyResult,
  ModelOption,
  ProviderStatus,
  Workspace,
} from '../../core/models';
import {
  EFFORT_OPTIONS,
  fileActionBadgeStatus,
  fileActionLabel,
  formatNumberDe,
} from './env-setup-ui.util';

@Component({
  selector: 'app-env-setup-execute-step',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZField,
    ZInput,
    ZSelect,
    ZBadge,
    ZButton,
    ZIcon,
    ZAlert,
    ZMetrics,
    ZMetric,
    ZDisclosure,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './env-setup-execute-step.component.html',
  styleUrl: './env-setup-execute-step.component.css',
})
export class EnvSetupExecuteStepComponent {
  readonly workspace = input.required<Workspace>();
  readonly activeProviderFallback = input.required<string>();
  readonly availableProviders = input.required<readonly ProviderStatus[]>();
  readonly activeModelOptions = input.required<readonly ModelOption[]>();
  readonly aiGoal = input.required<string>();
  readonly aiProvider = input.required<string>();
  readonly aiModel = input.required<string>();
  readonly aiEffort = input.required<string>();
  readonly analyzing = input.required<boolean>();
  readonly applying = input.required<boolean>();
  readonly launchingAI = input.required<boolean>();
  readonly applyError = input.required<string>();
  readonly applyResult = input<EnvArchApplyResult | null>(null);

  readonly aiGoalChange = output<string>();
  readonly aiProviderChange = output<string>();
  readonly aiModelChange = output<string>();
  readonly aiEffortChange = output<string>();
  readonly applySetup = output<void>();
  readonly launchAIArchitect = output<void>();

  readonly effortOptions = EFFORT_OPTIONS;
  readonly fileActionBadgeStatus = fileActionBadgeStatus;
  readonly fileActionLabel = fileActionLabel;
  readonly formatNumber = formatNumberDe;
}
