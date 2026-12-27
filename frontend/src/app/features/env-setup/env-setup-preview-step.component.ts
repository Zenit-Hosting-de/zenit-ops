import {
  ChangeDetectionStrategy,
  Component,
  input,
  output,
} from '@angular/core';
import {
  ZBadge,
  ZButton,
  ZCheckbox,
  ZDisclosure,
  ZIcon,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import { PlannedFile } from '../../core/models';
import {
  fileActionBadgeStatus,
  fileActionLabel,
  previewLineSummary,
} from './env-setup-ui.util';

@Component({
  selector: 'app-env-setup-preview-step',
  standalone: true,
  imports: [
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZCheckbox,
    ZDisclosure,
    ZButton,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './env-setup-preview-step.component.html',
  styleUrl: './env-setup-preview-step.component.css',
})
export class EnvSetupPreviewStepComponent {
  readonly buildCodeGraph = input.required<boolean>();
  readonly seedMemory = input.required<boolean>();
  readonly applyPolicyPreset = input.required<boolean>();
  readonly installGitHook = input.required<boolean>();
  readonly recommendedRules = input.required<readonly string[]>();
  readonly recommendedAgents = input.required<readonly string[]>();
  readonly allPreviewFiles = input.required<readonly PlannedFile[]>();

  readonly buildCodeGraphChange = output<boolean>();
  readonly seedMemoryChange = output<boolean>();
  readonly applyPolicyPresetChange = output<boolean>();
  readonly installGitHookChange = output<boolean>();
  readonly copyPreview = output<{ text: string; label: string }>();

  readonly fileActionBadgeStatus = fileActionBadgeStatus;
  readonly fileActionLabel = fileActionLabel;
  readonly previewLineSummary = previewLineSummary;
}
