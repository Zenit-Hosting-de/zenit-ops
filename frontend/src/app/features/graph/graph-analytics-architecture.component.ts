import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZEmptyState,
  ZIcon,
  ZMetric,
  ZMetrics,
  ZNum,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import type {
  ArchitectureFinding,
  CoChangePair,
  DependencyCycle,
  GitHotspot,
  GraphAnalytics,
  OrphanCandidate,
  SubsystemMetric,
} from '../../core/models';
import {
  formatDecimal2,
  formatDecimal3,
  formatInt,
  formatPercent,
  formatRatioPercent,
  formatTimestamp,
  riskBadgeStatus,
  riskLabel,
  severityBadgeStatus,
  shortPath,
} from './graph-ui.util';
import { findingCategoryLabel, instabilityBadgeStatus } from './graph-analytics-ui.util';

@Component({
  selector: 'app-graph-analytics-architecture',
  standalone: true,
  imports: [
    RouterLink,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZAlert,
    ZAlertAction,
    ZEmptyState,
    ZMetrics,
    ZMetric,
    ZIcon,
    ZTableContainer,
    ZTable,
    ZNum,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-analytics-architecture.component.html',
  styleUrl: './graph-analytics-architecture.component.css',
})
export class GraphAnalyticsArchitectureComponent {
  readonly analytics = input<GraphAnalytics | null>(null);
  readonly loading = input<boolean>(false);
  readonly error = input<string>('');
  readonly refactoringAI = input<boolean>(false);
  readonly refactorJobId = input<string>('');

  readonly refactorRequest = output<string | undefined>();
  readonly highlightCycle = output<DependencyCycle>();
  readonly highlightHotspot = output<GitHotspot>();
  readonly highlightCoChange = output<CoChangePair>();
  readonly highlightFinding = output<ArchitectureFinding>();
  readonly inspectNode = output<string>();

  readonly cycles = computed<DependencyCycle[]>(() => this.analytics()?.cycles ?? []);
  readonly hotspots = computed<GitHotspot[]>(() => this.analytics()?.hotspots ?? []);
  readonly coChanges = computed<CoChangePair[]>(() => this.analytics()?.coChanges ?? []);
  readonly subsystems = computed<SubsystemMetric[]>(() => this.analytics()?.subsystems ?? []);
  readonly orphans = computed<OrphanCandidate[]>(() => this.analytics()?.orphans ?? []);
  readonly findings = computed<ArchitectureFinding[]>(() => this.analytics()?.findings ?? []);

  readonly hiddenCouplingCount = computed<number>(() => {
    return this.coChanges().filter((c) => !c.hasCodeEdge).length;
  });

  protected readonly formatDecimal2 = formatDecimal2;
  protected readonly formatDecimal3 = formatDecimal3;
  protected readonly formatInt = formatInt;
  protected readonly formatPercent = formatPercent;
  protected readonly formatRatioPercent = formatRatioPercent;
  protected readonly formatTimestamp = formatTimestamp;
  protected readonly riskBadgeStatus = riskBadgeStatus;
  protected readonly riskLabel = riskLabel;
  protected readonly severityBadgeStatus = severityBadgeStatus;
  protected readonly shortPath = shortPath;
  protected readonly findingCategoryLabel = findingCategoryLabel;
  protected readonly instabilityBadgeStatus = instabilityBadgeStatus;
}
