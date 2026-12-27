import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZDisclosure,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import type {
  MultiRepoReleaseLayerPlan,
  MultiRepoReleasePlan,
} from '../../core/autopilot.models';
import { bumpTypeBadgeStatus } from './git-forge-ui.util';

@Component({
  selector: 'app-release-studio-multi-repo-matrix',
  standalone: true,
  imports: [
    ZAlert,
    ZBadge,
    ZButton,
    ZDisclosure,
    ZIcon,
    ZPanel,
    ZPanelActions,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './release-studio-multi-repo-matrix.component.html',
  styleUrl: './release-studio-multi-repo-matrix.component.css',
})
export class ReleaseStudioMultiRepoMatrixComponent {
  readonly multiPlan = input<MultiRepoReleasePlan | null>(null);
  readonly multiPlanError = input<string>('');
  readonly loadingMultiPlan = input<boolean>(false);
  readonly open = input<boolean>(false);

  readonly analyze = output<void>();
  readonly openChange = output<boolean>();

  readonly bumpTypeBadgeStatus = bumpTypeBadgeStatus;

  readonly multiMatrixSummary = computed<string>(() => {
    const mp = this.multiPlan();
    if (!mp) return 'Noch nicht analysiert';
    const readyCount = mp.layers.filter((l: MultiRepoReleaseLayerPlan) => l.ready).length;
    return `${readyCount}/${mp.layers.length} Repos bereit`;
  });
}
