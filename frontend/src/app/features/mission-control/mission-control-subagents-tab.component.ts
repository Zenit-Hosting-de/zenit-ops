import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import {
  ZBadge,
  ZButton,
  ZCheckbox,
  ZIcon,
  ZInput,
  ZSelect,
} from 'zenit-ui';
import { AgentFile, SubagentRun, SubagentSpec } from '../../core/models';
import {
  MAX_SUBAGENT_RUNS_VISIBLE,
  jobStatusBadge,
  stripMdExtension,
} from './mission-control-ui.util';

@Component({
  selector: 'app-mission-control-subagents-tab',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZIcon,
    ZInput,
    ZSelect,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './mission-control-subagents-tab.component.html',
  styleUrl: './mission-control-subagents-tab.component.css',
})
export class MissionControlSubagentsTabComponent {
  readonly subagents = input.required<readonly AgentFile[]>();
  readonly subagentRuns = input.required<readonly SubagentRun[]>();
  readonly selectedAgentName = input.required<string>();
  readonly selectedAgentContent = input.required<string>();
  readonly selectedAgentSpec = input<SubagentSpec | null>(null);
  readonly newAgentName = input.required<string>();
  readonly subagentSpawnPrompt = input.required<string>();
  readonly subagentUseWorktree = input.required<boolean>();
  readonly spawningSubagent = input.required<boolean>();

  readonly selectAgent = output<string>();
  readonly newAgentNameChange = output<string>();
  readonly createSubagent = output<void>();
  readonly subagentSpawnPromptChange = output<string>();
  readonly subagentUseWorktreeChange = output<boolean>();
  readonly spawnSelectedSubagent = output<void>();
  readonly refreshSubagentRuns = output<void>();
  readonly cancelSubagentRun = output<string>();
  readonly selectedAgentContentChange = output<string>();
  readonly saveSubagent = output<void>();

  readonly visibleSubagentRuns = computed<readonly SubagentRun[]>(() =>
    this.subagentRuns().slice(0, MAX_SUBAGENT_RUNS_VISIBLE),
  );

  readonly jobStatusBadge = jobStatusBadge;
  readonly stripMdExtension = stripMdExtension;

  onSubagentEditorKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
      event.preventDefault();
      this.saveSubagent.emit();
    }
  }
}
