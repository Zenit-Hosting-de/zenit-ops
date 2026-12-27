import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { ZEmptyState, ZPanel } from 'zenit-ui';
import type { ForgeInstance } from '../../core/forge.models';
import { GitBranchesPanelComponent } from './git-branches-panel.component';
import { GitHistoryPanelComponent } from './git-history-panel.component';
import { GitRemotesPanelComponent } from './git-remotes-panel.component';
import { GitStashPanelComponent } from './git-stash-panel.component';
import { GitTagsPanelComponent } from './git-tags-panel.component';

export type GitHistoryBranchesMode = 'history' | 'branches-stash' | 'remotes-tags';

@Component({
  selector: 'app-git-history-branches',
  standalone: true,
  imports: [
    ZEmptyState,
    ZPanel,
    GitHistoryPanelComponent,
    GitBranchesPanelComponent,
    GitStashPanelComponent,
    GitRemotesPanelComponent,
    GitTagsPanelComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-history-branches.component.html',
  styleUrl: './git-history-branches.component.css',
})
export class GitHistoryBranchesComponent {
  readonly mode = input<GitHistoryBranchesMode>('history');
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly instances = input<ForgeInstance[]>([]);
  readonly mutated = output<void>();
}
