import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZDisclosure,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZSelect,
} from 'zenit-ui';
import type { AgentBriefResponse } from '../../core/graph-intel-api.service';
import {
  BRIEF_TOKEN_OPTIONS,
  formatDecimal2,
  formatInt,
  healthBadgeStatus,
} from './graph-ui.util';

@Component({
  selector: 'app-graph-main-agent-brief',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZSelect,
    ZAlert,
    ZDisclosure,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-main-agent-brief.component.html',
  styleUrl: './graph-main-agent-brief.component.css',
})
export class GraphMainAgentBriefComponent {
  readonly workspaceId = input.required<string>();
  readonly agentBrief = input<AgentBriefResponse | null>(null);
  readonly loading = input<boolean>(false);
  readonly writing = input<boolean>(false);
  readonly error = input<string>('');
  readonly briefOpen = input<boolean>(false);
  readonly briefMaxTokens = input<number>(800);
  readonly summaryLabel = input.required<string>();

  readonly refreshBrief = output<void>();
  readonly writeBrief = output<void>();
  readonly copyBrief = output<string>();
  readonly briefOpenChange = output<boolean>();
  readonly briefMaxTokensChange = output<number | string>();

  readonly briefTokenOptions = BRIEF_TOKEN_OPTIONS;
  readonly formatNumber = formatInt;
  readonly formatDecimal2 = formatDecimal2;
  readonly healthBadgeStatus = healthBadgeStatus;
}
