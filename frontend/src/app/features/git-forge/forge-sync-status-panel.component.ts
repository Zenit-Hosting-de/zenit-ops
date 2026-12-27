import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZEmptyState,
  ZField,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZSelect,
} from 'zenit-ui';
import type { GitSyncStatus } from '../../core/forge-sync.models';
import type { ForgeInstance } from '../../core/forge.models';
import { authModeBadgeStatus, authModeLabel } from './git-forge-ui.util';

@Component({
  selector: 'app-forge-sync-status-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZEmptyState,
    ZField,
    ZIcon,
    ZPanel,
    ZPanelActions,
    ZSelect,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './forge-sync-status-panel.component.html',
  styleUrl: './forge-sync-status-panel.component.css',
})
export class ForgeSyncStatusPanelComponent {
  readonly workspaceId = input.required<string>();
  readonly instances = input<ForgeInstance[]>([]);
  readonly syncStatus = input<GitSyncStatus | null>(null);
  readonly loading = input<boolean>(false);
  readonly statusError = input<string>('');
  readonly effectiveFullPath = input<string>('');
  readonly effectiveProviderLabel = input<string>('Git Forge');
  readonly selectedInstanceId = input<string>('');
  readonly useTokenHttps = input<boolean>(false);

  readonly refresh = output<void>();
  readonly instanceOverrideChange = output<string>();
  readonly useTokenHttpsChange = output<boolean>();

  readonly authModeBadgeStatus = authModeBadgeStatus;
  readonly authModeLabel = authModeLabel;
}
