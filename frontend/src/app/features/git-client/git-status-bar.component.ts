import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { ZAlert, ZAlertAction, ZBadge, ZButton, ZIcon } from 'zenit-ui';
import type { ZBadgeStatus } from 'zenit-ui';
import type { GitSyncResult, GitSyncStatus } from '../../core/forge-sync.models';
import type { DetectedForgeRepo } from '../../core/forge.models';
import type { WorkingTreeStatus } from '../../core/git-client.models';
import {
  authUsedLabel,
  providerBadgeStatus,
  providerLabel,
  shortSha,
  syncResultTitle,
  tokenAuthBadgeStatus,
  tokenAuthLabel,
} from './git-client-ui.util';

@Component({
  selector: 'app-git-status-bar',
  standalone: true,
  imports: [ZAlert, ZAlertAction, ZBadge, ZButton, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-status-bar.component.html',
  styleUrl: './git-status-bar.component.css',
})
export class GitStatusBarComponent {
  readonly workspaceName = input<string>('');
  readonly status = input<WorkingTreeStatus | null>(null);
  readonly loadingStatus = input<boolean>(false);
  readonly statusError = input<string>('');
  readonly detected = input<DetectedForgeRepo | null>(null);
  readonly syncStatus = input<GitSyncStatus | null>(null);
  readonly lastSyncResult = input<GitSyncResult | null>(null);

  readonly retryStatus = output<void>();
  readonly dismissSyncResult = output<void>();

  readonly shortShaFn = shortSha;
  readonly providerLabel = providerLabel;
  readonly providerBadgeStatus = providerBadgeStatus;
  readonly syncResultTitle = syncResultTitle;
  readonly authUsedLabel = authUsedLabel;

  readonly tokenAuthLabel = computed<string>(() =>
    tokenAuthLabel(this.syncStatus(), this.detected()),
  );

  readonly tokenAuthBadgeStatus = computed<ZBadgeStatus>(() =>
    tokenAuthBadgeStatus(this.syncStatus(), this.detected()),
  );
}
