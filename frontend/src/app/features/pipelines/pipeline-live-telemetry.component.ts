import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
} from '@angular/core';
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
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import {
  BusEvent,
  LiveLayerSnapshot,
  PipelineArtifactItem,
  PipelineArtifactsResponse,
  PipelineLiveSnapshot,
  PipelineRun,
} from '../../core/models';
import {
  LiveEventTypeFilter,
  artifactKey,
  computeLiveRunCost,
  computeLiveRunDurationSec,
  computeLiveRunTotalTokens,
  computeTotalRunToolCalls,
  eventLayerId,
  formatArtifactContent,
  formatBytes,
  formatCostUsd,
  formatDuration,
  formatTime,
  formatTokens,
  layerBadgeStatus,
  liveEventBadgeStatus,
  liveEventLabel,
  phaseBadgeStatus,
  phaseLabel,
  runBadgeStatus,
} from './pipeline-format.util';

@Component({
  selector: 'app-pipeline-live-telemetry',
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZDisclosure,
    ZIcon,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './pipeline-live-telemetry.component.html',
  styleUrl: './pipeline-live-telemetry.component.css',
})
export class PipelineLiveTelemetryComponent {
  readonly run = input.required<PipelineRun>();
  readonly wsConnected = input<boolean>(false);
  readonly liveSnapshot = input<PipelineLiveSnapshot | null>(null);
  readonly liveLayers = input<LiveLayerSnapshot[]>([]);
  readonly totalLiveChangedFiles = input<number>(0);
  readonly liveFeedEvents = input<BusEvent[]>([]);
  readonly filteredLiveEvents = input<BusEvent[]>([]);
  readonly liveOutputTailLines = input<string[]>([]);
  readonly loadingLive = input<boolean>(false);
  readonly liveLayerFilter = input<string>('');
  readonly liveTypeFilter = input<LiveEventTypeFilter>('all');
  readonly nowTick = input<number>(0);

  readonly artifactsOpen = input<boolean>(false);
  readonly loadingArtifacts = input<boolean>(false);
  readonly artifactsError = input<string>('');
  readonly pipelineArtifacts = input<PipelineArtifactsResponse | null>(null);
  readonly expandedArtifactKeys = input<Record<string, boolean>>({});

  readonly liveLayerFilterChange = output<string>();
  readonly liveTypeFilterChange = output<LiveEventTypeFilter>();
  readonly refreshLive = output<void>();
  readonly artifactsOpenChange = output<{ open: boolean; runId: string }>();
  readonly loadArtifacts = output<string>();
  readonly toggleArtifact = output<PipelineArtifactItem>();

  readonly runDurationSec = computed(() =>
    computeLiveRunDurationSec(this.liveSnapshot(), this.run(), this.nowTick()),
  );
  readonly runToolCalls = computed(() =>
    computeTotalRunToolCalls(this.liveSnapshot(), this.run()),
  );
  readonly runTotalTokens = computed(() =>
    computeLiveRunTotalTokens(this.liveSnapshot(), this.run()),
  );
  readonly runCost = computed(() =>
    computeLiveRunCost(this.liveSnapshot(), this.run()),
  );

  readonly runBadgeStatus = runBadgeStatus;
  readonly layerBadgeStatus = layerBadgeStatus;
  readonly phaseLabel = phaseLabel;
  readonly phaseBadgeStatus = phaseBadgeStatus;
  readonly eventLayerId = eventLayerId;
  readonly liveEventLabel = liveEventLabel;
  readonly liveEventBadgeStatus = liveEventBadgeStatus;
  readonly formatDuration = formatDuration;
  readonly formatTime = formatTime;
  readonly formatTokens = formatTokens;
  readonly formatCostUsd = formatCostUsd;
  readonly formatBytes = formatBytes;
  readonly formatArtifactContent = formatArtifactContent;

  isArtifactExpanded(art: PipelineArtifactItem): boolean {
    return Boolean(this.expandedArtifactKeys()[artifactKey(art)]);
  }
}
