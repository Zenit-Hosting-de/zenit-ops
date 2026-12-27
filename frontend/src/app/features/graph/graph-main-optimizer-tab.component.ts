import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZIcon,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import type {
  RepoAuditResult,
  RepoOptimizeResult,
  RepoReadinessCheck,
} from '../../core/models';
import { clampPercent, formatPercent, healthBadgeStatus } from './graph-ui.util';

@Component({
  selector: 'app-graph-main-optimizer-tab',
  standalone: true,
  imports: [ZPanel, ZPanelActions, ZButton, ZBadge, ZCheckbox, ZAlert, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-main-optimizer-tab.component.html',
  styleUrl: './graph-main-optimizer-tab.component.css',
})
export class GraphMainOptimizerTabComponent {
  readonly audit = input<RepoAuditResult | null>(null);
  readonly loadingAudit = input<boolean>(false);
  readonly auditError = input<string>('');
  readonly installGitHook = input<boolean>(true);
  readonly optimizing = input<boolean>(false);
  readonly optimizeResult = input<RepoOptimizeResult | null>(null);
  readonly passedChecksCount = input<number>(0);

  readonly reloadAudit = output<void>();
  readonly installGitHookChange = output<boolean>();
  readonly optimizeRepo = output<void>();

  readonly readinessBadgeStatus = healthBadgeStatus;
  readonly clampPercent = clampPercent;

  formatHours(hours: number): string {
    if (hours < 1) {
      const mins = Math.max(1, Math.round(hours * 60));
      return `${mins}\u00a0Min.`;
    }
    return `${formatPercent(hours)}\u00a0Std.`;
  }

  checkCategoryLabel(cat: RepoReadinessCheck['category']): string {
    switch (cat) {
      case 'graph':
        return 'Knowledge Graph';
      case 'handoff':
        return 'Handoff-System';
      case 'ignore':
        return '.agentignore';
      case 'contracts':
        return 'Contracts & Map';
      case 'hooks':
        return 'Git Hook';
      default:
        return cat;
    }
  }
}
