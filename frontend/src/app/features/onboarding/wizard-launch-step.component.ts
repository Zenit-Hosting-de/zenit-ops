import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZAlert, ZBadge, ZButton, ZField, ZIcon, ZInput, ZPanel } from 'zenit-ui';
import {
  SessionTemplate,
  SolutionTopology,
  WizardFinishAction,
} from './onboarding-ui.util';

@Component({
  selector: 'app-wizard-launch-step',
  standalone: true,
  imports: [FormsModule, ZPanel, ZButton, ZBadge, ZField, ZInput, ZAlert, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './wizard-launch-step.component.html',
  styleUrl: './wizard-launch-step.component.css',
})
export class WizardLaunchStepComponent {
  readonly wizardMode = input.required<string>();
  readonly solutionTopology = input.required<SolutionTopology>();
  readonly existingWorkspaceId = input.required<string>();
  readonly hasAnyAvailableProvider = input.required<boolean>();
  readonly templates = input.required<readonly SessionTemplate[]>();
  readonly selectedTemplateId = input.required<string>();
  readonly sessionPrompt = input.required<string>();
  readonly submitting = input.required<boolean>();

  readonly pickTemplate = output<SessionTemplate>();
  readonly sessionPromptChange = output<string>();
  readonly backToTopology = output<void>();
  readonly changeExistingWorkspace = output<void>();
  readonly finish = output<WizardFinishAction>();
}
