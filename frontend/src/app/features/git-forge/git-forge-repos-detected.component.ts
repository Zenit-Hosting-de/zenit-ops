import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';
import {
  ZBadge,
  ZButton,
  ZEmptyAction,
  ZEmptyState,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import type { DetectedForgeRepo } from '../../core/forge.models';
import { providerBadgeStatus, providerLabel } from './git-forge-ui.util';

@Component({
  selector: 'app-git-forge-repos-detected',
  standalone: true,
  imports: [
    RouterLink,
    ZBadge,
    ZButton,
    ZEmptyAction,
    ZEmptyState,
    ZIcon,
    ZPanel,
    ZPanelActions,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-forge-repos-detected.component.html',
  styleUrl: './git-forge-repos-detected.component.css',
})
export class GitForgeReposDetectedComponent {
  readonly workspaceId = input<string>('');
  readonly detectedRepos = input.required<readonly DetectedForgeRepo[]>();
  readonly detectingWorkspace = input.required<boolean>();
  readonly activeDetected = input<DetectedForgeRepo | null>(null);

  readonly redetect = output<string>();
  readonly selectLayer = output<string>();

  readonly providerLabel = providerLabel;
  readonly providerBadgeStatus = providerBadgeStatus;

  isLayerActive(det: DetectedForgeRepo): boolean {
    const active = this.activeDetected();
    if (!active) return false;
    if (det.layerId || active.layerId) {
      return (det.layerId ?? '') === (active.layerId ?? '');
    }
    return det.repoPath === active.repoPath;
  }
}
