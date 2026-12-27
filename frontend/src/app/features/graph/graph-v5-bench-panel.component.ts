import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZEmptyState,
  ZIcon,
  ZMetric,
  ZMetrics,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import type { AgentBriefResponse } from '../../core/graph-intel-api.service';
import type { GraphBenchmarkReport, MemorySyncReport } from '../../core/models';
import {
  BRIEF_TOKEN_OPTIONS,
  clampPercent,
  formatDecimal1,
  formatDecimal2,
  formatInt,
  formatTimestamp,
} from './graph-ui.util';
import {
  type CopyTextRequest,
  benchmarkGradeStatus,
  formatUsAsMs,
  latencyUsLabel,
  latencyUsStatus,
  memoryActionLabel,
  memoryActionStatus,
  normalizeCacheHitRate,
} from './graph-v5-lab.util';

interface LatencyCard {
  readonly key: string;
  readonly label: string;
  readonly valueUs: number;
  readonly desc: string;
}

@Component({
  selector: 'app-graph-v5-bench-panel',
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZSelect,
    ZAlert,
    ZEmptyState,
    ZMetrics,
    ZMetric,
    ZIcon,
    ZTableContainer,
    ZTable,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-v5-bench-panel.component.html',
  styleUrl: './graph-v5-bench-panel.component.css',
})
export class GraphV5BenchPanelComponent {
  readonly briefMaxTokens = input.required<number>();
  readonly loadingBrief = input.required<boolean>();
  readonly writingBrief = input.required<boolean>();
  readonly briefError = input.required<string>();
  readonly agentBrief = input.required<AgentBriefResponse | null>();

  readonly syncingMemory = input.required<boolean>();
  readonly memorySyncError = input.required<string>();
  readonly memorySyncReport = input.required<MemorySyncReport | null>();

  readonly runningBenchmark = input.required<boolean>();
  readonly benchmarkError = input.required<string>();
  readonly benchmarkReport = input.required<GraphBenchmarkReport | null>();

  readonly briefMaxTokensChange = output<number | string>();
  readonly loadBrief = output<boolean>();
  readonly copyRequested = output<CopyTextRequest>();
  readonly runMemorySync = output<void>();
  readonly runBenchmark = output<void>();

  readonly briefTokenOptions = BRIEF_TOKEN_OPTIONS;

  readonly latencyCards = computed<readonly LatencyCard[]>(() => {
    const rep = this.benchmarkReport();
    if (!rep) return [];
    return [
      { key: 'index', label: 'Index', valueUs: rep.indexBuildUs, desc: 'In-Memory-Index' },
      { key: 'bm25', label: 'BM25', valueUs: rep.bm25SearchUs, desc: 'Volltext-Ranking' },
      { key: 'gql', label: 'GQL', valueUs: rep.gqlQueryUs, desc: 'Graph Query Engine' },
      {
        key: 'impact',
        label: 'Impact BFS',
        valueUs: rep.impactBFSUs,
        desc: 'Blast-Radius-Traversal',
      },
      {
        key: 'pack',
        label: 'Context Pack',
        valueUs: rep.contextPackUs,
        desc: 'KI-Kontext-Bündelung',
      },
    ];
  });

  readonly benchmarkGradeStatus = benchmarkGradeStatus;
  readonly clampPercent = clampPercent;
  readonly formatDecimal1 = formatDecimal1;
  readonly formatDecimal2 = formatDecimal2;
  readonly formatInt = formatInt;
  readonly formatTimestamp = formatTimestamp;
  readonly formatUsAsMs = formatUsAsMs;
  readonly latencyUsLabel = latencyUsLabel;
  readonly latencyUsStatus = latencyUsStatus;
  readonly memoryActionLabel = memoryActionLabel;
  readonly memoryActionStatus = memoryActionStatus;
  readonly normalizeCacheHitRate = normalizeCacheHitRate;
}
