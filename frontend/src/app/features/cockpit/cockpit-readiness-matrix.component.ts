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
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import {
  LayerAuditEntry,
  WorkspaceAuditReport,
  WorkspaceOptimizeReport,
} from '../../core/models';
import {
  clampPercent,
  formatHours,
  formatNumber,
  readinessBadgeStatus,
} from './cockpit-ui.util';

@Component({
  selector: 'app-cockpit-readiness-matrix',
  imports: [
    RouterLink,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZIcon,
    ZEmptyState,
    ZEmptyAction,
    ZTableContainer,
    ZTable,
    ZSkeleton,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './cockpit-readiness-matrix.component.html',
  styleUrl: './cockpit-readiness-matrix.component.css',
})
export class CockpitReadinessMatrixComponent {
  readonly auditAll = input<WorkspaceAuditReport | null>(null);
  readonly loadingDashboard = input<boolean>(false);
  readonly optimizingAll = input<boolean>(false);
  readonly optimizingLayerId = input<string>('');
  readonly lastOptimizeResult = input<WorkspaceOptimizeReport | null>(null);

  readonly optimizeAll = output<void>();
  readonly optimizeLayer = output<LayerAuditEntry>();

  readonly clampPercent = clampPercent;
  readonly formatHours = formatHours;
  readonly formatNumber = formatNumber;
  readonly readinessBadgeStatus = readinessBadgeStatus;
}
