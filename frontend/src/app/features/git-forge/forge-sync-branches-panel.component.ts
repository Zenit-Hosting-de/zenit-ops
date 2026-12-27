import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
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
  ZPanelActions,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import { branchOriginLabel, shortSha } from './git-forge-ui.util';
import type { BranchRow } from './git-forge-ui.util';

@Component({
  selector: 'app-forge-sync-branches-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './forge-sync-branches-panel.component.html',
  styleUrl: './forge-sync-branches-panel.component.css',
})
export class ForgeSyncBranchesPanelComponent {
  readonly activeBranchName = input<string>('');
  readonly loadingBranches = input<boolean>(false);
  readonly branchesError = input<string>('');
  readonly branchRows = input<BranchRow[]>([]);
  readonly switchingBranch = input<string>('');
  readonly newBranchName = input<string>('');
  readonly startPoint = input<string>('');
  readonly creatingBranch = input<boolean>(false);
  readonly canCreateBranch = input<boolean>(false);

  readonly refreshBranches = output<void>();
  readonly newBranchNameChange = output<string>();
  readonly startPointChange = output<string>();
  readonly createBranch = output<void>();
  readonly switchBranch = output<string>();

  readonly branchOriginLabel = branchOriginLabel;
  readonly shortSha = shortSha;
}
