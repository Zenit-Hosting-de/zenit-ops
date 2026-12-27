import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZButton,
  ZCheckbox,
  ZDisclosure,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZSelect,
} from 'zenit-ui';
import { LayerConfig, ProviderStatus } from '../../core/models';
import {
  SolutionTopology,
  WIZARD_STACK_CHIPS,
  WizardStackChip,
} from './onboarding-ui.util';

@Component({
  selector: 'app-wizard-topology-step',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZButton,
    ZBadge,
    ZCheckbox,
    ZDisclosure,
    ZField,
    ZInput,
    ZSelect,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './wizard-topology-step.component.html',
  styleUrl: './wizard-topology-step.component.css',
})
export class WizardTopologyStepComponent {
  readonly wizardMode = input.required<string>();
  readonly projectName = input.required<string>();
  readonly projectGroup = input.required<string>();
  readonly selectedProvider = input.required<string>();
  readonly providers = input.required<readonly ProviderStatus[]>();
  readonly solutionTopology = input.required<SolutionTopology>();
  readonly allowFrontendToUILib = input.required<boolean>();
  readonly triggerOnlyOnAPI = input.required<boolean>();
  readonly computedLayers = input.required<readonly LayerConfig[]>();
  readonly autoTargetClientLabels = input.required<string>();
  readonly advancedOpen = input.required<boolean>();
  readonly runHarness = input.required<boolean>();
  readonly autoOptimizeRepos = input.required<boolean>();
  readonly installRecommendedSubagents = input.required<boolean>();
  readonly useWorktrees = input.required<boolean>();
  readonly autoProvisionAIEnv = input.required<boolean>();
  readonly launchAIArchitect = input.required<boolean>();
  readonly selectedWizardStacks = input.required<readonly string[]>();
  readonly projectHint = input.required<string>();
  readonly submitting = input.required<boolean>();

  readonly projectNameChange = output<string>();
  readonly projectGroupChange = output<string>();
  readonly selectedProviderChange = output<string>();
  readonly solutionTopologyChange = output<SolutionTopology>();
  readonly allowFrontendToUILibChange = output<boolean>();
  readonly triggerOnlyOnAPIChange = output<boolean>();
  readonly advancedOpenChange = output<boolean>();
  readonly runHarnessChange = output<boolean>();
  readonly autoOptimizeReposChange = output<boolean>();
  readonly installRecommendedSubagentsChange = output<boolean>();
  readonly useWorktreesChange = output<boolean>();
  readonly autoProvisionAIEnvChange = output<boolean>();
  readonly launchAIArchitectChange = output<boolean>();
  readonly toggleStack = output<string>();
  readonly clearStacks = output<void>();
  readonly projectHintChange = output<string>();
  readonly back = output<void>();
  readonly finishNow = output<void>();
  readonly next = output<void>();

  readonly wizardStackChips: readonly WizardStackChip[] = WIZARD_STACK_CHIPS;

  isStackSelected(stackId: string): boolean {
    return this.selectedWizardStacks().includes(stackId);
  }
}
