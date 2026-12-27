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
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToggle,
} from 'zenit-ui';
import type {
  ForgeCloneResult,
  ForgeInstance,
  ForgeRemoteRepo,
} from '../../core/forge.models';
import { truncateText } from './git-forge-ui.util';

@Component({
  selector: 'app-forge-ci-repos-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZButton,
    ZBadge,
    ZIcon,
    ZField,
    ZInput,
    ZSelect,
    ZToggle,
    ZTable,
    ZTableContainer,
    ZAlert,
    ZEmptyState,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './forge-ci-repos-panel.component.html',
  styleUrl: './forge-ci-repos-panel.component.css',
})
export class ForgeCiReposPanelComponent {
  readonly instances = input<ForgeInstance[]>([]);
  readonly selectedInstanceId = input<string>('');
  readonly repoSearch = input<string>('');
  readonly remoteRepos = input<ForgeRemoteRepo[]>([]);
  readonly loadingRepos = input<boolean>(false);
  readonly reposLoadedOnce = input<boolean>(false);
  readonly reposError = input<string>('');
  readonly cloneUrl = input<string>('');
  readonly cloneTargetDir = input<string>('');
  readonly cloneFolderName = input<string>('');
  readonly addAsWorkspace = input<boolean>(true);
  readonly cloning = input<boolean>(false);
  readonly canClone = input<boolean>(false);
  readonly lastCloneResult = input<ForgeCloneResult | null>(null);

  readonly instanceChange = output<string>();
  readonly repoSearchChange = output<string>();
  readonly loadRepos = output<void>();
  readonly selectRepo = output<ForgeRemoteRepo>();
  readonly cloneUrlChange = output<string>();
  readonly cloneTargetDirChange = output<string>();
  readonly cloneFolderNameChange = output<string>();
  readonly addAsWorkspaceChange = output<boolean>();
  readonly cloneSubmit = output<void>();

  readonly truncate = truncateText;
}
