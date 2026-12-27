import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZButton,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZTabGroup,
  ZTabPanel,
} from 'zenit-ui';
import { AgentFile, Job, SubagentRun, SubagentSpec } from '../../core/models';
import { HarnessDocName, HarnessDocSaveEvent } from './mission-control-ui.util';
import { MissionControlHistoryTabComponent } from './mission-control-history-tab.component';
import { MissionControlSubagentsTabComponent } from './mission-control-subagents-tab.component';

@Component({
  selector: 'app-mission-control-harness-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZInput,
    ZTabGroup,
    ZTabPanel,
    MissionControlSubagentsTabComponent,
    MissionControlHistoryTabComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './mission-control-harness-panel.component.html',
  styleUrl: './mission-control-harness-panel.component.css',
})
export class MissionControlHarnessPanelComponent {
  readonly activeDocTab = input.required<string>();
  readonly handoffContent = input.required<string>();
  readonly contractsContent = input.required<string>();
  readonly subagents = input.required<readonly AgentFile[]>();
  readonly subagentRuns = input.required<readonly SubagentRun[]>();
  readonly selectedAgentName = input.required<string>();
  readonly selectedAgentContent = input.required<string>();
  readonly selectedAgentSpec = input<SubagentSpec | null>(null);
  readonly newAgentName = input.required<string>();
  readonly subagentSpawnPrompt = input.required<string>();
  readonly subagentUseWorktree = input.required<boolean>();
  readonly spawningSubagent = input.required<boolean>();
  readonly jobHistory = input.required<readonly Job[]>();
  readonly loadingJobHistory = input.required<boolean>();
  readonly rerunningJobId = input.required<string>();

  readonly activeDocTabChange = output<string>();
  readonly reloadDocs = output<void>();
  readonly handoffContentChange = output<string>();
  readonly contractsContentChange = output<string>();
  readonly saveDoc = output<HarnessDocSaveEvent>();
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
  readonly refreshJobHistory = output<void>();
  readonly rerunJob = output<Job>();
  readonly escalateJob = output<Job>();
  readonly replayJob = output<Job>();

  onDocEditorKeydown(event: KeyboardEvent, name: HarnessDocName): void {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
      event.preventDefault();
      const content = name === 'HANDOFF.md' ? this.handoffContent() : this.contractsContent();
      this.saveDoc.emit({ name, content });
    }
  }
}
