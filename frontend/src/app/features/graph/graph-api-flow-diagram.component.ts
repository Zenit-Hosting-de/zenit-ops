import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  signal,
} from '@angular/core';
import {
  ZBadge,
  ZButton,
  ZEmptyState,
  ZIcon,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import type { APIEndpointConnection } from '../../core/graph-intel-api.service';
import {
  COL1_W,
  COL1_X,
  COL2_W,
  COL2_X,
  COL3_W,
  COL3_X,
  MAX_DIAGRAM_ENDPOINTS,
  buildFlowDiagram,
  computeFlowHighlight,
  statusLabel,
} from './graph-api-connections.util';
import type {
  FlowDiagramModel,
  FlowHighlightState,
  FlowHoverTarget,
  FlowNodeKind,
} from './graph-api-connections.util';
import { formatFileLine, formatInt } from './graph-ui.util';

@Component({
  selector: 'app-graph-api-flow-diagram',
  imports: [ZPanel, ZPanelActions, ZButton, ZBadge, ZEmptyState, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-api-flow-diagram.component.html',
  styleUrl: './graph-api-flow-diagram.component.css',
})
export class GraphApiFlowDiagramComponent {
  readonly endpoints = input.required<APIEndpointConnection[]>();
  readonly filteredCount = input<number>(0);
  readonly allEndpointsCount = input<number>(0);
  readonly selectedEndpointId = input<string>('');
  readonly diagramPage = input<number>(0);
  readonly totalDiagramPages = input<number>(1);
  readonly diagramRangeLabel = input<string>('0');

  readonly selectEndpoint = output<APIEndpointConnection>();
  readonly prevPage = output<void>();
  readonly nextPage = output<void>();

  readonly maxDiagramEndpoints = MAX_DIAGRAM_ENDPOINTS;
  readonly col1X = COL1_X;
  readonly col1W = COL1_W;
  readonly col2X = COL2_X;
  readonly col2W = COL2_W;
  readonly col3X = COL3_X;
  readonly col3W = COL3_W;

  readonly hoveredFlow = signal<FlowHoverTarget | null>(null);

  readonly flowDiagram = computed<FlowDiagramModel>(() => buildFlowDiagram(this.endpoints()));

  readonly flowHighlight = computed<FlowHighlightState>(() =>
    computeFlowHighlight(this.flowDiagram(), this.hoveredFlow(), this.selectedEndpointId()),
  );

  readonly formatInt = formatInt;
  readonly formatFileLine = formatFileLine;
  readonly statusLabel = statusLabel;

  setFlowHover(kind: FlowNodeKind, id: string): void {
    this.hoveredFlow.set({ kind, id });
  }

  clearFlowHover(): void {
    if (this.hoveredFlow() !== null) {
      this.hoveredFlow.set(null);
    }
  }

  onClickFrontendNode(feId: string): void {
    const eps = this.flowDiagram().frontendToEndpoints.get(feId);
    if (!eps || eps.size === 0) return;
    const firstId = Array.from(eps)[0];
    const match = this.endpoints().find((e) => e.id === firstId);
    if (match) {
      this.selectEndpoint.emit(match);
    }
  }

  onClickBackendNode(beId: string): void {
    const eps = this.flowDiagram().backendToEndpoints.get(beId);
    if (!eps || eps.size === 0) return;
    const firstId = Array.from(eps)[0];
    const match = this.endpoints().find((e) => e.id === firstId);
    if (match) {
      this.selectEndpoint.emit(match);
    }
  }

  isFlowNodeActive(kind: FlowNodeKind, id: string): boolean {
    const hl = this.flowHighlight();
    if (!hl.active) return false;
    if (kind === 'frontend') return hl.frontends.has(id);
    if (kind === 'endpoint') return hl.endpoints.has(id);
    return hl.backends.has(id);
  }

  isFlowNodeDimmed(kind: FlowNodeKind, id: string): boolean {
    const hl = this.flowHighlight();
    if (!hl.active) return false;
    return !this.isFlowNodeActive(kind, id);
  }

  isFlowEdgeActive(edgeKey: string): boolean {
    const hl = this.flowHighlight();
    return hl.active && hl.edgeKeys.has(edgeKey);
  }

  isFlowEdgeDimmed(edgeKey: string): boolean {
    const hl = this.flowHighlight();
    return hl.active && !hl.edgeKeys.has(edgeKey);
  }
}
