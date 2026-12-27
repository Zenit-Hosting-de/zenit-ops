import {
  ChangeDetectionStrategy,
  Component,
  input,
  output,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZButton,
  ZDisclosure,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import {
  DetectedTech,
  EnvArchAnalyzeResult,
  EnvStackPreset,
  LayerProfile,
  Workspace,
} from '../../core/models';
import {
  confidenceBadgeStatus,
  confidenceLabel,
  formatTimestampDe,
  techCategoryLabel,
} from './env-setup-ui.util';

@Component({
  selector: 'app-env-setup-stack-step',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZIcon,
    ZButton,
    ZField,
    ZInput,
    ZDisclosure,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './env-setup-stack-step.component.html',
  styleUrl: './env-setup-stack-step.component.css',
})
export class EnvSetupStackStepComponent {
  readonly workspace = input.required<Workspace>();
  readonly analyzeResult = input.required<EnvArchAnalyzeResult>();
  readonly detectedTechs = input.required<readonly DetectedTech[]>();
  readonly profileLayers = input.required<readonly LayerProfile[]>();
  readonly stackPresets = input.required<readonly EnvStackPreset[]>();
  readonly selectedStacks = input.required<readonly string[]>();
  readonly projectHint = input.required<string>();
  readonly devServerUrl = input.required<string>();
  readonly analyzing = input.required<boolean>();

  readonly projectHintChange = output<string>();
  readonly devServerUrlChange = output<string>();
  readonly stackToggle = output<string>();
  readonly stacksClear = output<void>();
  readonly reanalyze = output<void>();
  readonly clearHintAndReanalyze = output<void>();

  readonly techCategoryLabel = techCategoryLabel;
  readonly confidenceBadgeStatus = confidenceBadgeStatus;
  readonly confidenceLabel = confidenceLabel;
  readonly formatTimestamp = formatTimestampDe;

  isStackSelected(stackId: string): boolean {
    return this.selectedStacks().includes(stackId);
  }
}
