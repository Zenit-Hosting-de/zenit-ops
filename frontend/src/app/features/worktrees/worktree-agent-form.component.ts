import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZButton, ZField, ZIcon, ZInput, ZSelect } from 'zenit-ui';
import type { ModelOption, ProviderStatus, WorktreeInfo } from '../../core/models';
import { AGENT_EFFORT_OPTIONS, WorktreeAgentFormState } from './worktrees-ui.util';

@Component({
  selector: 'app-worktree-agent-form',
  standalone: true,
  imports: [FormsModule, ZButton, ZField, ZIcon, ZInput, ZSelect],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './worktree-agent-form.component.html',
  styleUrl: './worktree-agent-form.component.css',
})
export class WorktreeAgentFormComponent {
  readonly worktree = input.required<WorktreeInfo>();
  readonly form = input.required<WorktreeAgentFormState>();
  readonly defaultProviderLabel = input.required<string>();
  readonly availableProviders = input.required<readonly ProviderStatus[]>();
  readonly availableModels = input.required<readonly ModelOption[]>();
  readonly launching = input.required<boolean>();

  readonly promptChange = output<string>();
  readonly providerChange = output<string>();
  readonly modelChange = output<string>();
  readonly effortChange = output<string>();
  readonly launch = output<void>();
  readonly closeForm = output<void>();

  readonly effortOptions = AGENT_EFFORT_OPTIONS;
  readonly canLaunch = computed<boolean>(() => this.form().prompt.trim().length > 0);
}
