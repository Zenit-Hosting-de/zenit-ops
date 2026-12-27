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
  ZSkeleton,
} from 'zenit-ui';
import { AgentBriefReport } from '../../core/models';
import {
  COMPACT_NAV_TILES,
  QuickNavTile,
  formatNumber,
  readinessBadgeStatus,
} from './cockpit-ui.util';

@Component({
  selector: 'app-cockpit-intelligence',
  imports: [
    RouterLink,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZIcon,
    ZEmptyState,
    ZEmptyAction,
    ZSkeleton,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './cockpit-intelligence.component.html',
  styleUrl: './cockpit-intelligence.component.css',
})
export class CockpitIntelligenceComponent {
  readonly agentBrief = input<AgentBriefReport | null>(null);
  readonly loadingBrief = input<boolean>(false);
  readonly buildingGraph = input<boolean>(false);
  readonly briefError = input<string>('');
  readonly briefCopied = input<boolean>(false);
  readonly showAgentBrief = input<boolean>(false);
  readonly agentBriefSummary = input<string>('');
  readonly workspacesCount = input<number>(0);
  readonly compactNavTiles = input<readonly QuickNavTile[]>(COMPACT_NAV_TILES);

  readonly toggleBrief = output<void>();
  readonly copyBrief = output<void>();
  readonly refreshBrief = output<void>();
  readonly buildGraph = output<void>();

  readonly formatNumber = formatNumber;
  readonly readinessBadgeStatus = readinessBadgeStatus;
}
