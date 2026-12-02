import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { ZEmptyState, ZPanel } from 'zenit-ui';
import { ForgeInstance } from '../../core/forge.models';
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
  styles: `
    .ghc-stack {
      display: grid;
      gap: var(--space-4);
      min-width: 0;
    }
  `,
  template: `
    <div class="ghc-stack">
      @if (!workspaceId()) {
        <z-panel title="Kein Workspace ausgewählt">
          <z-empty-state title="Workspace wählen">
            Bitte wähle links einen Workspace aus, um Git-Historie, Branches, Stashes, Remotes und Tags zu verwalten.
          </z-empty-state>
        </z-panel>
      } @else {
        @switch (mode()) {
          @case ('history') {
            <app-git-history-panel
              [workspaceId]="workspaceId()"
              [layerId]="layerId()"
              (mutated)="mutated.emit()"
            />
          }
          @case ('branches-stash') {
            <app-git-branches-panel
              [workspaceId]="workspaceId()"
              [layerId]="layerId()"
              [instances]="instances()"
              (mutated)="mutated.emit()"
            />
            <app-git-stash-panel
              [workspaceId]="workspaceId()"
              [layerId]="layerId()"
              (mutated)="mutated.emit()"
            />
          }
          @case ('remotes-tags') {
            <app-git-remotes-panel
              [workspaceId]="workspaceId()"
              [layerId]="layerId()"
              (mutated)="mutated.emit()"
            />
            <app-git-tags-panel
              [workspaceId]="workspaceId()"
              [layerId]="layerId()"
              [instances]="instances()"
              (mutated)="mutated.emit()"
            />
          }
        }
      }
    </div>
  `,
})
export class GitHistoryBranchesComponent {
  readonly mode = input<GitHistoryBranchesMode>('history');
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly instances = input<ForgeInstance[]>([]);
  readonly mutated = output<void>();
}
