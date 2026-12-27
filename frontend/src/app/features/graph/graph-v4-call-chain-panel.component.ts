import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
} from 'zenit-ui';
import type { CallChainPath, CallChainReport, GraphNode } from '../../core/models';
import { formatInt, shortPath } from './graph-ui.util';
import {
  CALL_CHAIN_MAX_PATHS_OPTIONS,
  type CopyRequestPayload,
  type DownloadRequestPayload,
  edgeForStep,
} from './graph-v4-intel.util';

@Component({
  selector: 'app-graph-v4-call-chain-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZSelect,
    ZAlert,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-v4-call-chain-panel.component.html',
  styleUrl: './graph-v4-call-chain-panel.component.css',
})
export class GraphV4CallChainPanelComponent {
  readonly callChainFrom = input.required<string>();
  readonly callChainTo = input.required<string>();
  readonly callChainMaxPaths = input.required<number>();
  readonly tracingCallChain = input.required<boolean>();
  readonly callChainError = input.required<string>();
  readonly callChainReport = input<CallChainReport | null>(null);
  readonly quickNodeSuggestions = input.required<GraphNode[]>();

  readonly callChainFromChange = output<string>();
  readonly callChainToChange = output<string>();
  readonly callChainMaxPathsChange = output<number | string>();
  readonly endpointPicked = output<string>();
  readonly swapRequested = output<void>();
  readonly runRequested = output<void>();
  readonly highlightAllRequested = output<CallChainReport>();
  readonly highlightSingleRequested = output<CallChainPath>();
  readonly clearHighlightsRequested = output<void>();
  readonly copyRequested = output<CopyRequestPayload>();
  readonly downloadRequested = output<DownloadRequestPayload>();
  readonly inspectNode = output<string>();

  readonly callChainMaxPathsOptions = CALL_CHAIN_MAX_PATHS_OPTIONS;
  readonly formatInt = formatInt;
  readonly shortPath = shortPath;
  readonly edgeForStep = edgeForStep;
}
