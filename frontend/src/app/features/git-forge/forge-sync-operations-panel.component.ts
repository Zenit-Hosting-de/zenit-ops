import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
} from 'zenit-ui';
import type { GitSyncResult } from '../../core/forge-sync.models';
import {
  authUsedBadgeStatus,
  authUsedLabel,
  operationLabel,
  shortSha,
} from './git-forge-ui.util';

@Component({
  selector: 'app-forge-sync-operations-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './forge-sync-operations-panel.component.html',
  styleUrl: './forge-sync-operations-panel.component.css',
})
export class ForgeSyncOperationsPanelComponent {
  readonly pullRebase = input<boolean>(false);
  readonly pullAutostash = input<boolean>(false);
  readonly fetchPrune = input<boolean>(true);
  readonly fetching = input<boolean>(false);
  readonly pulling = input<boolean>(false);
  readonly commitMessage = input<string>('');
  readonly commitMessageHint = input<string>('');
  readonly pushSetUpstream = input<boolean>(false);
  readonly pushTags = input<boolean>(false);
  readonly pushForceWithLease = input<boolean>(false);
  readonly pushing = input<boolean>(false);
  readonly busySync = input<boolean>(false);
  readonly lastResult = input<GitSyncResult | null>(null);

  readonly pullRebaseChange = output<boolean>();
  readonly pullAutostashChange = output<boolean>();
  readonly fetchPruneChange = output<boolean>();
  readonly fetchAction = output<void>();
  readonly pullAction = output<void>();
  readonly commitMessageChange = output<string>();
  readonly pushSetUpstreamChange = output<boolean>();
  readonly pushTagsChange = output<boolean>();
  readonly pushForceWithLeaseChange = output<boolean>();
  readonly pushAction = output<void>();
  readonly clearLastResult = output<void>();

  readonly authUsedBadgeStatus = authUsedBadgeStatus;
  readonly authUsedLabel = authUsedLabel;
  readonly operationLabel = operationLabel;
  readonly shortSha = shortSha;
}
