import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import type { ElementRef } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZBadge, ZButton, ZIcon, ZSelect } from 'zenit-ui';
import type { CodeGraphSummary, GraphNode } from '../../core/models';
import { formatDecimal3, formatInt } from './graph-ui.util';
import {
  BASE_HEIGHT,
  BASE_WIDTH,
  EDGE_RELATION_OPTIONS,
  MAX_ZOOM,
  MIN_ZOOM,
  NODE_KIND_OPTIONS,
  NODE_LIMIT_OPTIONS,
  buildCanvasScene,
  clamp,
  computeActiveHighlight,
  computeViewBox,
  hasFocusAnchor,
  isCanvasEdgeActive,
  isCanvasEdgeDimmed,
  isCanvasNodeDimmed,
  kindBadgeStatus,
  nodeAriaSummary,
  shouldShowNodeLabel,
  topSymbolsForNode,
} from './graph-canvas-scene.util';
import type {
  CanvasEdgeItem,
  CanvasHighlightState,
  CanvasNodeItem,
  CanvasSceneModel,
  EdgeRelationFilter,
  NodeKindFilter,
} from './graph-canvas-scene.util';

@Component({
  selector: 'app-graph-canvas',
  imports: [FormsModule, ZButton, ZBadge, ZSelect, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-canvas.component.html',
  styleUrl: './graph-canvas.component.css',
})
export class GraphCanvasComponent {
  readonly graph = input<CodeGraphSummary | null>(null);
  readonly selectedNodeId = input<string | null>(null);
  readonly highlightedNodeIds = input<string[]>([]);
  readonly seedNodeIds = input<string[]>([]);

  readonly nodeSelected = output<GraphNode>();

  readonly svgEl = viewChild<ElementRef<SVGSVGElement>>('svgEl');

  readonly nodeKindOptions = NODE_KIND_OPTIONS;
  readonly edgeRelationOptions = EDGE_RELATION_OPTIONS;
  readonly nodeLimitOptions = NODE_LIMIT_OPTIONS;
  readonly minZoom = MIN_ZOOM;
  readonly maxZoom = MAX_ZOOM;

  readonly kindFilter = signal<NodeKindFilter>('all');
  readonly relationFilter = signal<EdgeRelationFilter>('all');
  readonly nodeLimit = signal<number>(80);
  readonly focusMode = signal<boolean>(false);

  readonly zoom = signal<number>(1);
  readonly panX = signal<number>(0);
  readonly panY = signal<number>(0);
  readonly isPanning = signal<boolean>(false);
  readonly hoveredNodeId = signal<string | null>(null);

  private activePointerId: number | null = null;
  private dragStartX = 0;
  private dragStartY = 0;
  private dragOriginPanX = 0;
  private dragOriginPanY = 0;
  private dragMoved = false;

  readonly seedSet = computed(() => new Set(this.seedNodeIds().filter(Boolean)));
  readonly highlightedSet = computed(() => new Set(this.highlightedNodeIds().filter(Boolean)));

  readonly canUseFocusMode = computed(() =>
    hasFocusAnchor(this.selectedNodeId(), this.seedSet(), this.highlightedSet()),
  );

  readonly viewBox = computed(() => computeViewBox(this.zoom(), this.panX(), this.panY()));

  readonly zoomPercentLabel = computed(() => `${Math.round(this.zoom() * 100)}\u00a0%`);

  readonly nodeById = computed(() => {
    const map = new Map<string, GraphNode>();
    for (const node of this.graph()?.nodes ?? []) {
      map.set(node.id, node);
    }
    return map;
  });

  readonly inspectedTooltipNode = computed<GraphNode | null>(() => {
    const map = this.nodeById();
    const hovered = this.hoveredNodeId();
    if (hovered && map.has(hovered)) {
      return map.get(hovered)!;
    }
    const selected = this.selectedNodeId();
    if (selected && map.has(selected)) {
      return map.get(selected)!;
    }
    return null;
  });

  readonly scene = computed<CanvasSceneModel>(() =>
    buildCanvasScene(this.graph(), {
      kindFilter: this.kindFilter(),
      relationFilter: this.relationFilter(),
      nodeLimit: this.nodeLimit(),
      selectedNodeId: this.selectedNodeId(),
      seedIds: this.seedSet(),
      highlightedIds: this.highlightedSet(),
      focusMode: this.focusMode(),
    }),
  );

  /**
   * Lightweight visual highlight state separated from geometric layout (scene).
   * Reading hoveredNodeId() only here avoids re-running cluster trigonometry and Bezier path
   * computations on every mouseenter/mouseleave event (smooth 60 FPS hover).
   */
  readonly activeHighlight = computed<CanvasHighlightState>(() =>
    computeActiveHighlight(
      this.scene(),
      this.hoveredNodeId(),
      this.selectedNodeId(),
      this.seedSet(),
      this.highlightedSet(),
    ),
  );

  readonly nodeAriaSummary = nodeAriaSummary;
  readonly topSymbolsFor = topSymbolsForNode;
  readonly kindBadgeStatus = kindBadgeStatus;
  readonly formatPageRank = formatDecimal3;
  readonly formatInt = formatInt;

  constructor() {
    effect(() => {
      if (!this.canUseFocusMode()) {
        untracked(() => {
          if (this.focusMode()) {
            this.focusMode.set(false);
          }
        });
      }
    });
  }

  onNodeLimitChange(value: number | string): void {
    const num = Number(value);
    if (Number.isFinite(num) && num > 0) {
      this.nodeLimit.set(num);
    }
  }

  toggleFocusMode(): void {
    if (!this.canUseFocusMode()) return;
    this.focusMode.update((v) => !v);
  }

  zoomIn(): void {
    this.zoom.update((z) => clamp(Number((z + 0.25).toFixed(2)), MIN_ZOOM, MAX_ZOOM));
  }

  zoomOut(): void {
    this.zoom.update((z) => clamp(Number((z - 0.25).toFixed(2)), MIN_ZOOM, MAX_ZOOM));
  }

  resetView(): void {
    this.zoom.set(1);
    this.panX.set(0);
    this.panY.set(0);
  }

  onSvgWheel(event: WheelEvent): void {
    event.preventDefault();
    const factor = event.deltaY < 0 ? 1.12 : 0.89;
    const prevZoom = this.zoom();
    const nextZoom = clamp(Number((prevZoom * factor).toFixed(3)), MIN_ZOOM, MAX_ZOOM);
    if (nextZoom === prevZoom) return;

    const svg = this.svgEl()?.nativeElement;
    if (svg) {
      const rect = svg.getBoundingClientRect();
      if (rect.width > 0 && rect.height > 0) {
        const relX = (event.clientX - rect.left) / rect.width - 0.5;
        const relY = (event.clientY - rect.top) / rect.height - 0.5;
        const prevW = BASE_WIDTH / prevZoom;
        const prevH = BASE_HEIGHT / prevZoom;
        const nextW = BASE_WIDTH / nextZoom;
        const nextH = BASE_HEIGHT / nextZoom;
        this.panX.update((px) => clamp(px + relX * (prevW - nextW), -BASE_WIDTH, BASE_WIDTH));
        this.panY.update((py) => clamp(py + relY * (prevH - nextH), -BASE_HEIGHT, BASE_HEIGHT));
      }
    }
    this.zoom.set(nextZoom);
  }

  onPointerDown(event: PointerEvent): void {
    if (event.button !== 0) return;
    this.activePointerId = event.pointerId;
    this.dragStartX = event.clientX;
    this.dragStartY = event.clientY;
    this.dragOriginPanX = this.panX();
    this.dragOriginPanY = this.panY();
    this.dragMoved = false;
    this.isPanning.set(true);
  }

  onPointerMove(event: PointerEvent): void {
    if (this.activePointerId !== event.pointerId) return;
    const dx = event.clientX - this.dragStartX;
    const dy = event.clientY - this.dragStartY;
    if (!this.dragMoved && Math.hypot(dx, dy) < 4) return;
    this.dragMoved = true;

    const svg = this.svgEl()?.nativeElement;
    if (!svg) return;
    const rect = svg.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;

    const scaleX = BASE_WIDTH / this.zoom() / rect.width;
    const scaleY = BASE_HEIGHT / this.zoom() / rect.height;
    this.panX.set(clamp(this.dragOriginPanX - dx * scaleX, -BASE_WIDTH, BASE_WIDTH));
    this.panY.set(clamp(this.dragOriginPanY - dy * scaleY, -BASE_HEIGHT, BASE_HEIGHT));
  }

  onPointerUp(event: PointerEvent): void {
    if (this.activePointerId !== event.pointerId) return;
    this.activePointerId = null;
    this.isPanning.set(false);
  }

  onPointerLeave(): void {
    if (this.activePointerId !== null) {
      this.activePointerId = null;
      this.isPanning.set(false);
    }
  }

  onNodeClick(event: MouseEvent, node: GraphNode): void {
    event.stopPropagation();
    if (this.dragMoved) {
      this.dragMoved = false;
      return;
    }
    this.selectNode(node);
  }

  selectNode(node: GraphNode): void {
    this.nodeSelected.emit(node);
  }

  onNodeMouseLeave(nodeId: string): void {
    if (this.hoveredNodeId() === nodeId) {
      this.hoveredNodeId.set(null);
    }
  }

  isNodeHovered(nodeId: string): boolean {
    return this.activeHighlight().hoveredId === nodeId;
  }

  isNodeDimmed(item: CanvasNodeItem): boolean {
    return isCanvasNodeDimmed(item, this.activeHighlight());
  }

  isEdgeActive(edge: CanvasEdgeItem): boolean {
    return isCanvasEdgeActive(edge, this.activeHighlight());
  }

  isEdgeDimmed(edge: CanvasEdgeItem): boolean {
    return isCanvasEdgeDimmed(edge, this.activeHighlight());
  }

  shouldShowLabel(item: CanvasNodeItem): boolean {
    return shouldShowNodeLabel(
      item,
      this.activeHighlight(),
      this.zoom(),
      this.scene().nodes.length,
    );
  }
}
