import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  effect,
  input,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZIcon,
  ZSelect,
} from 'zenit-ui';
import { CodeGraphSummary, GraphEdge, GraphNode } from '../../core/models';

type NodeKindFilter = 'all' | 'file' | 'package' | 'route' | 'doc' | 'schema';
type EdgeRelationFilter =
  | 'all'
  | 'IMPORTS'
  | 'CALLS'
  | 'REFERENCES'
  | 'ROUTES_TO'
  | 'TESTS'
  | 'INJECTS'
  | 'CO_CHANGES_WITH';

interface CanvasClusterHalo {
  name: string;
  cx: number;
  cy: number;
  r: number;
  labelX: number;
  labelY: number;
  colorVar: string;
  count: number;
}

interface CanvasNodeItem {
  node: GraphNode;
  x: number;
  y: number;
  r: number;
  shortLabel: string;
  colorVar: string;
  isGodNode: boolean;
  isSelected: boolean;
  isSeed: boolean;
  isHighlighted: boolean;
}

interface CanvasEdgeItem {
  key: string;
  from: string;
  to: string;
  relation: GraphEdge['relation'];
  confidence: GraphEdge['confidence'];
  weight: number;
  pathD: string;
  strokeVar: string;
  strokeWidth: number;
  strokeOpacity: number;
  dashed: boolean;
}

interface CanvasSceneModel {
  clusters: CanvasClusterHalo[];
  nodes: CanvasNodeItem[];
  edges: CanvasEdgeItem[];
  neighborsById: Map<string, Set<string>>;
  legendSubsystems: { name: string; colorVar: string }[];
  totalMatchingNodes: number;
  totalMatchingEdges: number;
}

interface CanvasHighlightState {
  hoveredId: string;
  activeFocusId: string;
  hasEmphasis: boolean;
  connectedIds: Set<string>;
}

const BASE_WIDTH = 960;
const BASE_HEIGHT = 480;
const MIN_ZOOM = 0.4;
const MAX_ZOOM = 2.8;
const MAX_RENDERED_EDGES = 260;

const SUBSYSTEM_COLORS: readonly string[] = [
  'var(--chart-1)',
  'var(--chart-2)',
  'var(--chart-3)',
  'var(--chart-4)',
  'var(--accent)',
  'var(--info)',
];

const NODE_KIND_OPTIONS: readonly { value: NodeKindFilter; label: string }[] = [
  { value: 'all', label: 'Alle Typen' },
  { value: 'file', label: 'Dateien (file)' },
  { value: 'package', label: 'Pakete (package)' },
  { value: 'route', label: 'Routen (route)' },
  { value: 'doc', label: 'Dokumente (doc)' },
  { value: 'schema', label: 'Schemas (schema)' },
];

const EDGE_RELATION_OPTIONS: readonly { value: EdgeRelationFilter; label: string }[] = [
  { value: 'all', label: 'Alle Kanten' },
  { value: 'IMPORTS', label: 'IMPORTS' },
  { value: 'CALLS', label: 'CALLS' },
  { value: 'REFERENCES', label: 'REFERENCES' },
  { value: 'ROUTES_TO', label: 'ROUTES_TO' },
  { value: 'TESTS', label: 'TESTS' },
  { value: 'INJECTS', label: 'INJECTS' },
  { value: 'CO_CHANGES_WITH', label: 'CO_CHANGES_WITH' },
];

const NODE_LIMIT_OPTIONS: readonly number[] = [40, 80, 140];

@Component({
  selector: 'app-graph-canvas',
  imports: [FormsModule, ZButton, ZBadge, ZSelect, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gc-shell {
      display: grid;
      gap: var(--space-3);
      min-width: 0;
    }

    .gc-toolbar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .gc-toolbar__group {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      min-width: 0;
    }

    .gc-select {
      min-width: calc(var(--space-9) * 1.45);
    }

    .gc-select--compact {
      min-width: calc(var(--space-9) * 1.05);
    }

    .gc-zoom-readout {
      min-width: calc(var(--space-6) + var(--space-4));
      text-align: center;
      color: var(--text-muted);
    }

    .gc-viewport {
      position: relative;
      width: 100%;
      overflow: hidden;
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      touch-action: none;
    }

    .gc-svg {
      display: block;
      width: 100%;
      height: auto;
      min-height: calc(var(--space-9) * 3.8);
      max-height: calc(var(--space-9) * 5.6);
      user-select: none;
      cursor: grab;
    }

    .gc-svg--panning {
      cursor: grabbing;
    }

    .gc-edge {
      transition: stroke-opacity 90ms ease, stroke-width 90ms ease;
    }

    .gc-svg .gc-edge--active {
      stroke: var(--accent);
      stroke-width: 2.3;
      stroke-opacity: 0.96;
    }

    .gc-svg .gc-edge--dimmed {
      stroke-opacity: 0.14;
    }

    .gc-node {
      cursor: pointer;
      transition: opacity 90ms ease;
    }

    .gc-node--dimmed {
      opacity: 0.28;
    }

    .gc-node:focus:not(:focus-visible) {
      outline: none;
    }

    .gc-node:focus-visible {
      outline: 2px solid var(--focus);
      outline-offset: 2px;
    }

    .gc-node-label {
      pointer-events: none;
    }

    .gc-empty {
      display: grid;
      place-items: center;
      min-height: calc(var(--space-9) * 2.4);
      padding: var(--space-5);
      text-align: center;
      color: var(--text-muted);
    }

    .gc-tooltip-bar {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .gc-tooltip-bar--active {
      border-left-color: var(--accent);
    }

    .gc-tooltip-bar--seed {
      border-left-color: var(--danger);
    }

    .gc-tooltip-bar--highlighted {
      border-left-color: var(--warning);
    }

    .gc-tooltip-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .gc-tooltip-id {
      color: var(--text);
      word-break: break-all;
    }

    .gc-tooltip-stats {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-3);
      color: var(--text-muted);
    }

    .gc-tooltip-symbols {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-1);
    }

    .gc-legend {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .gc-legend-list {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-3);
    }

    .gc-legend-item {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      color: var(--text-muted);
    }

    .gc-dot {
      display: inline-block;
      width: var(--space-2);
      height: var(--space-2);
      border-radius: var(--radius-full);
      flex-shrink: 0;
    }

    .gc-ring-dot {
      display: inline-block;
      width: var(--space-2);
      height: var(--space-2);
      border-radius: var(--radius-full);
      border: 2px solid var(--border-control);
      flex-shrink: 0;
    }

    .gc-ring-dot--seed {
      border-color: var(--danger);
    }

    .gc-ring-dot--highlight {
      border-color: var(--warning);
    }

    .gc-ring-dot--selected {
      border-color: var(--accent);
    }

    .gc-ring-dot--god {
      border-color: var(--chart-4);
    }
  `,
  template: `
    <div class="gc-shell">
      <!-- Filter & Zoom Toolbar -->
      <div class="gc-toolbar" role="toolbar" aria-label="Graph-Filter und Zoom-Steuerung">
        <div class="gc-toolbar__group">
          <div class="gc-select">
            <z-select size="sm">
              <select
                aria-label="Knoten-Typ filtern"
                [ngModel]="kindFilter()"
                (ngModelChange)="kindFilter.set($event)"
              >
                @for (opt of nodeKindOptions; track opt.value) {
                  <option [value]="opt.value">{{ opt.label }}</option>
                }
              </select>
            </z-select>
          </div>

          <div class="gc-select">
            <z-select size="sm">
              <select
                aria-label="Kanten-Relation filtern"
                [ngModel]="relationFilter()"
                (ngModelChange)="relationFilter.set($event)"
              >
                @for (opt of edgeRelationOptions; track opt.value) {
                  <option [value]="opt.value">{{ opt.label }}</option>
                }
              </select>
            </z-select>
          </div>

          <div class="gc-select--compact">
            <z-select size="sm">
              <select
                aria-label="Maximale Knoten-Anzahl"
                [ngModel]="nodeLimit()"
                (ngModelChange)="onNodeLimitChange($event)"
              >
                @for (lim of nodeLimitOptions; track lim) {
                  <option [ngValue]="lim">{{ lim }} Knoten</option>
                }
              </select>
            </z-select>
          </div>

          <button
            [zBtn]="focusMode() ? 'primary' : 'secondary'"
            size="sm"
            type="button"
            [disabled]="!canUseFocusMode()"
            [attr.aria-pressed]="focusMode()"
            (click)="toggleFocusMode()"
          >
            <z-icon name="center_focus_strong" size="sm" />
            Nur Nachbarschaft
          </button>
        </div>

        <div class="gc-toolbar__group">
          <z-badge status="info">
            {{ scene().nodes.length }} / {{ scene().totalMatchingNodes }} Knoten
          </z-badge>
          <z-badge status="neutral">
            {{ scene().edges.length }} Kanten
          </z-badge>

          <button
            zBtn="secondary"
            size="sm"
            type="button"
            aria-label="Herauszoomen"
            [disabled]="zoom() <= minZoom"
            (click)="zoomOut()"
          >
            <z-icon name="remove" size="sm" />
          </button>

          <span class="mono-sm gc-zoom-readout">{{ zoomPercentLabel() }}</span>

          <button
            zBtn="secondary"
            size="sm"
            type="button"
            aria-label="Hineinzoomen"
            [disabled]="zoom() >= maxZoom"
            (click)="zoomIn()"
          >
            <z-icon name="add" size="sm" />
          </button>

          <button
            zBtn="ghost"
            size="sm"
            type="button"
            (click)="resetView()"
          >
            <z-icon name="restart_alt" size="sm" />
            Reset
          </button>
        </div>
      </div>

      <!-- Interactive SVG Viewport -->
      <div class="gc-viewport">
        @if (scene().nodes.length === 0) {
          <div class="gc-empty">
            <div class="z-stack">
              <span class="title-sm">Keine Knoten für die aktuellen Filter sichtbar</span>
              <span class="body-sm z-muted">
                Passe Typ-Filter, Kanten-Relation oder Fokus-Modus an, um Knoten im Code Knowledge Graph anzuzeigen.
              </span>
            </div>
          </div>
        } @else {
          <svg
            #svgEl
            class="gc-svg"
            [class.gc-svg--panning]="isPanning()"
            [attr.viewBox]="viewBox()"
            role="img"
            aria-label="Interaktiver Code Knowledge Graph mit Zoom, Pan, Subsystem-Clustern und PageRank-Gewichtung"
            (wheel)="onSvgWheel($event)"
            (pointerdown)="onPointerDown($event)"
            (pointermove)="onPointerMove($event)"
            (pointerup)="onPointerUp($event)"
            (pointercancel)="onPointerUp($event)"
            (pointerleave)="onPointerLeave()"
          >
            <!-- Subsystem Cluster Halos -->
            @for (cluster of scene().clusters; track cluster.name) {
              <g>
                <circle
                  [attr.cx]="cluster.cx"
                  [attr.cy]="cluster.cy"
                  [attr.r]="cluster.r"
                  fill="var(--surface)"
                  fill-opacity="0.7"
                  stroke="var(--border)"
                  stroke-width="1"
                  stroke-dasharray="4 4"
                />
                <text
                  [attr.x]="cluster.labelX"
                  [attr.y]="cluster.labelY"
                  text-anchor="middle"
                  fill="var(--text-subtle)"
                  font-family="var(--font-mono)"
                  font-size="11"
                >
                  {{ cluster.name }} ({{ cluster.count }})
                </text>
              </g>
            }

            <!-- Graph Edges -->
            @for (edge of scene().edges; track edge.key) {
              <path
                class="gc-edge"
                [class.gc-edge--active]="isEdgeActive(edge)"
                [class.gc-edge--dimmed]="isEdgeDimmed(edge)"
                [attr.d]="edge.pathD"
                fill="none"
                [attr.stroke]="edge.strokeVar"
                [attr.stroke-width]="edge.strokeWidth"
                [attr.stroke-opacity]="edge.strokeOpacity"
                [attr.stroke-dasharray]="edge.dashed ? '4 3' : null"
              >
                <title>{{ edge.from }} —[{{ edge.relation }} · {{ edge.confidence }}]→ {{ edge.to }}</title>
              </path>
            }

            <!-- Graph Nodes -->
            @for (item of scene().nodes; track item.node.id) {
              <g
                class="gc-node"
                [class.gc-node--dimmed]="isNodeDimmed(item)"
                role="button"
                tabindex="0"
                [attr.aria-label]="'Knoten auswählen: ' + item.node.label + ' (' + item.node.subsystem + ')'"
                (mouseenter)="hoveredNodeId.set(item.node.id)"
                (mouseleave)="onNodeMouseLeave(item.node.id)"
                (click)="onNodeClick($event, item.node)"
                (keydown.enter)="selectNode(item.node)"
                (keydown.space)="$event.preventDefault(); selectNode(item.node)"
              >
                <title>{{ nodeAriaSummary(item.node) }}</title>

                <!-- God Node Halo -->
                @if (item.isGodNode && !item.isSeed && !item.isSelected) {
                  <circle
                    [attr.cx]="item.x"
                    [attr.cy]="item.y"
                    [attr.r]="item.r + 4"
                    fill="none"
                    stroke="var(--chart-4)"
                    stroke-width="1.5"
                    stroke-dasharray="3 2"
                  />
                }

                <!-- Highlighted / Impacted Ring -->
                @if (item.isHighlighted && !item.isSeed) {
                  <circle
                    [attr.cx]="item.x"
                    [attr.cy]="item.y"
                    [attr.r]="item.r + 5.5"
                    fill="var(--warning)"
                    fill-opacity="0.16"
                    stroke="var(--warning)"
                    stroke-width="2"
                  />
                }

                <!-- Seed Node Ring -->
                @if (item.isSeed) {
                  <circle
                    [attr.cx]="item.x"
                    [attr.cy]="item.y"
                    [attr.r]="item.r + 6.5"
                    fill="var(--danger)"
                    fill-opacity="0.2"
                    stroke="var(--danger)"
                    stroke-width="2.4"
                  />
                }

                <!-- Hovered Node Lightweight Ring -->
                @if (isNodeHovered(item.node.id) && !item.isSelected) {
                  <circle
                    [attr.cx]="item.x"
                    [attr.cy]="item.y"
                    [attr.r]="item.r + 7.5"
                    fill="none"
                    stroke="var(--accent)"
                    stroke-width="1.8"
                    stroke-opacity="0.85"
                  />
                }

                <!-- Selected Node Focus Ring -->
                @if (item.isSelected) {
                  <circle
                    [attr.cx]="item.x"
                    [attr.cy]="item.y"
                    [attr.r]="item.r + 8.5"
                    fill="none"
                    stroke="var(--accent)"
                    stroke-width="2.2"
                  />
                }

                <!-- Core Node Circle -->
                <circle
                  [attr.cx]="item.x"
                  [attr.cy]="item.y"
                  [attr.r]="item.r"
                  [attr.fill]="item.isSeed ? 'var(--danger)' : item.colorVar"
                  [attr.stroke]="item.isSelected || isNodeHovered(item.node.id) ? 'var(--focus)' : 'var(--bg)'"
                  [attr.stroke-width]="item.isSelected || isNodeHovered(item.node.id) ? 2 : 1.5"
                />

                <!-- Node Label -->
                @if (shouldShowLabel(item)) {
                  <text
                    class="gc-node-label"
                    [attr.x]="item.x"
                    [attr.y]="item.y + item.r + 12"
                    text-anchor="middle"
                    [attr.fill]="item.isSelected || item.isSeed || item.isHighlighted || isNodeHovered(item.node.id) ? 'var(--text)' : 'var(--text-muted)'"
                    font-family="var(--font-mono)"
                    [attr.font-size]="item.isSelected || item.isSeed || isNodeHovered(item.node.id) ? 10.5 : 9.5"
                    [attr.font-weight]="item.isSelected || item.isSeed || item.isGodNode || isNodeHovered(item.node.id) ? 600 : 400"
                  >
                    {{ item.shortLabel }}
                  </text>
                }
              </g>
            }
          </svg>
        }
      </div>

      <!-- Hover / Selected Node Tooltip Bar -->
      @if (inspectedTooltipNode(); as node) {
        <div
          class="gc-tooltip-bar"
          [class.gc-tooltip-bar--active]="selectedNodeId() === node.id"
          [class.gc-tooltip-bar--seed]="seedSet().has(node.id)"
          [class.gc-tooltip-bar--highlighted]="highlightedSet().has(node.id) && !seedSet().has(node.id)"
        >
          <div class="gc-tooltip-head">
            <div class="z-cluster">
              <span class="mono-sm gc-tooltip-id">{{ node.id }}</span>
              <z-badge [status]="kindBadgeStatus(node.kind)">{{ node.kind }}</z-badge>
              <z-badge status="neutral">{{ node.subsystem || 'root' }}</z-badge>
              @if (seedSet().has(node.id)) {
                <z-badge status="danger">Seed-Knoten</z-badge>
              } @else if (highlightedSet().has(node.id)) {
                <z-badge status="warning">Betroffen / Pfad</z-badge>
              }
            </div>
            <span class="caption z-muted">
              {{ hoveredNodeId() === node.id ? 'Hover-Vorschau' : 'Ausgewählter Knoten' }}
            </span>
          </div>

          <div class="gc-tooltip-stats caption">
            <span>
              PageRank: <strong class="z-mono">{{ formatPageRank(node.pageRank) }}</strong>
            </span>
            <span>
              Grad: <strong class="z-mono">{{ node.degree }}</strong>
              (In {{ node.inDegree }} / Out {{ node.outDegree }})
            </span>
            <span>
              Commits: <strong class="z-mono">{{ formatInt(node.commitCount) }}</strong>
            </span>
            <span>
              Komplexität: <strong class="z-mono">{{ formatInt(node.complexity) }}</strong>
            </span>
            @if (node.language) {
              <span>
                Sprache: <strong class="z-mono">{{ node.language }}</strong>
              </span>
            }
          </div>

          @if (topSymbolsFor(node).length > 0) {
            <div class="gc-tooltip-symbols">
              <span class="caption z-muted">Top-Symbole:</span>
              @for (sym of topSymbolsFor(node); track sym) {
                <z-badge status="neutral">{{ sym }}</z-badge>
              }
            </div>
          }
        </div>
      } @else {
        <div class="gc-tooltip-bar">
          <span class="caption z-muted">
            Tipp: Mausrad zum Zoomen, Hintergrund ziehen zum Verschieben, Knoten bewegen oder anklicken für PageRank-, Commit- und Symbol-Details.
          </span>
        </div>
      }

      <!-- Legend -->
      <div class="gc-legend">
        <div class="gc-legend-list caption">
          @for (sub of scene().legendSubsystems; track sub.name) {
            <span class="gc-legend-item">
              <span class="gc-dot" [style.background]="sub.colorVar"></span>
              <span class="z-mono">{{ sub.name }}</span>
            </span>
          }
        </div>

        <div class="gc-legend-list caption">
          <span class="gc-legend-item">
            <span class="gc-ring-dot gc-ring-dot--god"></span>
            God-Node
          </span>
          <span class="gc-legend-item">
            <span class="gc-ring-dot gc-ring-dot--selected"></span>
            Auswahl
          </span>
          <span class="gc-legend-item">
            <span class="gc-ring-dot gc-ring-dot--seed"></span>
            Seed
          </span>
          <span class="gc-legend-item">
            <span class="gc-ring-dot gc-ring-dot--highlight"></span>
            Impact / Pfad
          </span>
        </div>
      </div>
    </div>
  `,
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

  private readonly intFmt = new Intl.NumberFormat('de-DE');
  private readonly rankFmt = new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 3,
    maximumFractionDigits: 3,
  });

  readonly seedSet = computed(() => new Set(this.seedNodeIds().filter(Boolean)));
  readonly highlightedSet = computed(() => new Set(this.highlightedNodeIds().filter(Boolean)));

  readonly canUseFocusMode = computed(() => {
    return (
      Boolean(this.selectedNodeId()) ||
      this.seedSet().size > 0 ||
      this.highlightedSet().size > 0
    );
  });

  readonly viewBox = computed(() => {
    const z = this.zoom();
    const vbW = BASE_WIDTH / z;
    const vbH = BASE_HEIGHT / z;
    const vbX = (BASE_WIDTH - vbW) / 2 + this.panX();
    const vbY = (BASE_HEIGHT - vbH) / 2 + this.panY();
    return `${vbX.toFixed(1)} ${vbY.toFixed(1)} ${vbW.toFixed(1)} ${vbH.toFixed(1)}`;
  });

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

  readonly scene = computed<CanvasSceneModel>(() => this.buildScene());

  /**
   * Lightweight visual highlight state separated from geometric layout (scene).
   * Reading hoveredNodeId() only here avoids re-running cluster trigonometry and Bezier path
   * computations on every mouseenter/mouseleave event (smooth 60 FPS hover).
   */
  readonly activeHighlight = computed<CanvasHighlightState>(() => {
    const hoveredId = this.hoveredNodeId() || '';
    const selectedId = this.selectedNodeId() || '';
    const activeFocusId = hoveredId || selectedId;
    const seeds = this.seedSet();
    const highlighted = this.highlightedSet();
    const hasEmphasis = Boolean(activeFocusId) || seeds.size > 0 || highlighted.size > 0;
    const connectedIds = new Set<string>();

    if (activeFocusId) {
      connectedIds.add(activeFocusId);
      const neighbors = this.scene().neighborsById.get(activeFocusId);
      if (neighbors) {
        for (const nId of neighbors) {
          connectedIds.add(nId);
        }
      }
    }

    return {
      hoveredId,
      activeFocusId,
      hasEmphasis,
      connectedIds,
    };
  });

  constructor() {
    effect(() => {
      if (!this.canUseFocusMode() && this.focusMode()) {
        this.focusMode.set(false);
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
    this.zoom.update((z) => this.clamp(Number((z + 0.25).toFixed(2)), MIN_ZOOM, MAX_ZOOM));
  }

  zoomOut(): void {
    this.zoom.update((z) => this.clamp(Number((z - 0.25).toFixed(2)), MIN_ZOOM, MAX_ZOOM));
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
    const nextZoom = this.clamp(Number((prevZoom * factor).toFixed(3)), MIN_ZOOM, MAX_ZOOM);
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
        this.panX.update((px) => this.clamp(px + relX * (prevW - nextW), -BASE_WIDTH, BASE_WIDTH));
        this.panY.update((py) => this.clamp(py + relY * (prevH - nextH), -BASE_HEIGHT, BASE_HEIGHT));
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

    const scaleX = (BASE_WIDTH / this.zoom()) / rect.width;
    const scaleY = (BASE_HEIGHT / this.zoom()) / rect.height;
    this.panX.set(this.clamp(this.dragOriginPanX - dx * scaleX, -BASE_WIDTH, BASE_WIDTH));
    this.panY.set(this.clamp(this.dragOriginPanY - dy * scaleY, -BASE_HEIGHT, BASE_HEIGHT));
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
    const hl = this.activeHighlight();
    if (hl.activeFocusId) {
      return !hl.connectedIds.has(item.node.id) && !item.isSeed && !item.isHighlighted;
    }
    return hl.hasEmphasis && !item.isSeed && !item.isHighlighted;
  }

  isEdgeActive(edge: CanvasEdgeItem): boolean {
    const focus = this.activeHighlight().activeFocusId;
    return Boolean(focus) && (edge.from === focus || edge.to === focus);
  }

  isEdgeDimmed(edge: CanvasEdgeItem): boolean {
    const hl = this.activeHighlight();
    if (!hl.activeFocusId) return false;
    return edge.from !== hl.activeFocusId && edge.to !== hl.activeFocusId;
  }

  shouldShowLabel(item: CanvasNodeItem): boolean {
    if (item.isSelected || item.isSeed || item.isHighlighted || item.isGodNode) {
      return true;
    }
    if (this.activeHighlight().hoveredId === item.node.id) {
      return true;
    }
    if (this.zoom() >= 1.25) {
      return true;
    }
    return this.scene().nodes.length <= 45;
  }

  nodeAriaSummary(node: GraphNode): string {
    const rank = this.formatPageRank(node.pageRank);
    return `${node.id} · Typ: ${node.kind} · Subsystem: ${node.subsystem || 'root'} · PageRank: ${rank} · Grad: ${node.degree} (In ${node.inDegree} / Out ${node.outDegree})`;
  }

  topSymbolsFor(node: GraphNode): string[] {
    if (node.symbols && node.symbols.length > 0) {
      return node.symbols.slice(0, 6);
    }
    if (node.symbolDefs && node.symbolDefs.length > 0) {
      return node.symbolDefs.slice(0, 6).map((s) => `${s.name}:${s.line}`);
    }
    return [];
  }

  kindBadgeStatus(kind: GraphNode['kind']): ZBadgeStatus {
    switch (kind) {
      case 'route':
        return 'info';
      case 'package':
        return 'success';
      case 'schema':
        return 'warning';
      case 'doc':
        return 'neutral';
      default:
        return 'neutral';
    }
  }

  formatPageRank(value?: number): string {
    if (value === undefined || value === null || !Number.isFinite(value)) return '0,000';
    return this.rankFmt.format(value);
  }

  formatInt(value?: number): string {
    if (value === undefined || value === null || !Number.isFinite(value)) return '0';
    return this.intFmt.format(Math.round(value));
  }

  private buildScene(): CanvasSceneModel {
    const summary = this.graph();
    if (!summary || !summary.nodes || summary.nodes.length === 0) {
      return {
        clusters: [],
        nodes: [],
        edges: [],
        neighborsById: new Map(),
        legendSubsystems: [],
        totalMatchingNodes: 0,
        totalMatchingEdges: 0,
      };
    }

    const kind = this.kindFilter();
    const relation = this.relationFilter();
    const limit = this.nodeLimit();
    const selectedId = this.selectedNodeId() || '';
    const seeds = this.seedSet();
    const highlighted = this.highlightedSet();
    const isFocus = this.focusMode() && this.canUseFocusMode();
    const godIds = new Set((summary.godNodes ?? []).map((g) => g.id));

    const allEdges = summary.edges ?? [];
    const relationFilteredEdges =
      relation === 'all' ? allEdges : allEdges.filter((e) => e.relation === relation);

    let allowedByFocus: Set<string> | null = null;
    if (isFocus) {
      allowedByFocus = new Set<string>();
      const anchorIds = new Set<string>();
      if (selectedId) {
        anchorIds.add(selectedId);
      } else {
        seeds.forEach((id) => anchorIds.add(id));
        highlighted.forEach((id) => anchorIds.add(id));
      }
      anchorIds.forEach((id) => allowedByFocus!.add(id));
      for (const e of relationFilteredEdges) {
        if (anchorIds.has(e.from)) allowedByFocus.add(e.to);
        if (anchorIds.has(e.to)) allowedByFocus.add(e.from);
      }
    }

    const pinnedIds = new Set<string>();
    if (selectedId) pinnedIds.add(selectedId);
    seeds.forEach((id) => pinnedIds.add(id));
    highlighted.forEach((id) => pinnedIds.add(id));

    const matchingNodes = summary.nodes.filter((n) => {
      if (allowedByFocus && !allowedByFocus.has(n.id)) return false;
      if (kind !== 'all' && n.kind !== kind && !pinnedIds.has(n.id)) return false;
      return true;
    });

    const hasPageRank = matchingNodes.some((n) => (n.pageRank ?? 0) > 0);
    const rankValue = (n: GraphNode): number => (hasPageRank ? (n.pageRank ?? 0) : n.degree);

    const sortedNodes = [...matchingNodes].sort((a, b) => {
      const pinDiff = this.pinPriority(b.id, selectedId, seeds, highlighted) -
        this.pinPriority(a.id, selectedId, seeds, highlighted);
      if (pinDiff !== 0) return pinDiff;
      const rDiff = rankValue(b) - rankValue(a);
      if (rDiff !== 0) return rDiff;
      if (b.degree !== a.degree) return b.degree - a.degree;
      return a.id.localeCompare(b.id);
    });

    const visibleNodes = sortedNodes.slice(0, limit);
    const maxRank = Math.max(0.0001, ...visibleNodes.map((n) => rankValue(n)));

    // Group visible nodes by subsystem
    const bySubsystem = new Map<string, GraphNode[]>();
    for (const node of visibleNodes) {
      const sub = node.subsystem || 'root';
      const bucket = bySubsystem.get(sub);
      if (bucket) {
        bucket.push(node);
      } else {
        bySubsystem.set(sub, [node]);
      }
    }

    const subsystemEntries = [...bySubsystem.entries()].sort((a, b) => b[1].length - a[1].length);
    const clusterCount = subsystemEntries.length;
    const centerX = BASE_WIDTH / 2;
    const centerY = BASE_HEIGHT / 2;

    const clusters: CanvasClusterHalo[] = [];
    const legendSubsystems: { name: string; colorVar: string }[] = [];
    const posById = new Map<string, { x: number; y: number }>();
    const positionedNodes: CanvasNodeItem[] = [];
    const hasEmphasisSet = seeds.size > 0 || highlighted.size > 0;

    subsystemEntries.forEach(([subName, members], cIdx) => {
      const colorVar = SUBSYSTEM_COLORS[cIdx % SUBSYSTEM_COLORS.length];
      legendSubsystems.push({ name: subName, colorVar });

      const sortedMembers = [...members].sort((a, b) => rankValue(b) - rankValue(a));
      const count = sortedMembers.length;

      let cx = centerX;
      let cy = centerY;
      let haloR = Math.min(185, 56 + Math.sqrt(count) * 26);

      if (clusterCount > 1) {
        const angle = (2 * Math.PI * cIdx) / clusterCount - Math.PI / 2;
        const orbitX = clusterCount <= 3 ? 255 : clusterCount <= 6 ? 305 : 345;
        const orbitY = clusterCount <= 3 ? 115 : clusterCount <= 6 ? 148 : 162;
        cx = this.clamp(centerX + orbitX * Math.cos(angle), 95, BASE_WIDTH - 95);
        cy = this.clamp(centerY + orbitY * Math.sin(angle), 74, BASE_HEIGHT - 68);
        haloR = this.clamp(38 + Math.sqrt(count) * 19, 44, clusterCount <= 4 ? 128 : 96);
      }

      clusters.push({
        name: subName,
        cx,
        cy,
        r: haloR,
        labelX: cx,
        labelY: this.clamp(cy - haloR - 7, 16, BASE_HEIGHT - 12),
        colorVar,
        count,
      });

      sortedMembers.forEach((node, mIdx) => {
        const { x, y } = this.placeNodeInCluster(cx, cy, haloR, mIdx, count, cIdx);
        const r = this.computeNodeRadius(rankValue(node), maxRank, godIds.has(node.id));
        posById.set(node.id, { x, y });

        positionedNodes.push({
          node,
          x,
          y,
          r,
          shortLabel: this.truncateLabel(node.label || node.id, 18),
          colorVar,
          isGodNode: godIds.has(node.id),
          isSelected: selectedId === node.id,
          isSeed: seeds.has(node.id),
          isHighlighted: highlighted.has(node.id),
        });
      });
    });

    // Build visible edges & fast O(1) adjacency lookup for hover highlighting
    const candidateEdges: GraphEdge[] = [];
    const seenEdgeKeys = new Set<string>();
    const neighborsById = new Map<string, Set<string>>();
    const linkNeighbors = (a: string, b: string) => {
      let setA = neighborsById.get(a);
      if (!setA) {
        setA = new Set<string>();
        neighborsById.set(a, setA);
      }
      setA.add(b);
    };

    for (const edge of relationFilteredEdges) {
      if (edge.from === edge.to) continue;
      if (!posById.has(edge.from) || !posById.has(edge.to)) continue;
      const key = `${edge.from}->${edge.to}:${edge.relation}`;
      if (seenEdgeKeys.has(key)) continue;
      seenEdgeKeys.add(key);
      candidateEdges.push(edge);
      linkNeighbors(edge.from, edge.to);
      linkNeighbors(edge.to, edge.from);
    }

    const edgePriority = (e: GraphEdge): number => {
      let p = e.weight ?? 1;
      if (selectedId && (e.from === selectedId || e.to === selectedId)) p += 200;
      if (seeds.has(e.from) || seeds.has(e.to)) p += 150;
      if (highlighted.has(e.from) && highlighted.has(e.to)) p += 120;
      else if (highlighted.has(e.from) || highlighted.has(e.to)) p += 60;
      if (e.relation === 'ROUTES_TO' || e.relation === 'CO_CHANGES_WITH') p += 10;
      return p;
    };

    candidateEdges.sort((a, b) => edgePriority(b) - edgePriority(a));

    const svgEdges: CanvasEdgeItem[] = [];
    for (const edge of candidateEdges.slice(0, MAX_RENDERED_EDGES)) {
      const fromPos = posById.get(edge.from)!;
      const toPos = posById.get(edge.to)!;
      const midX = (fromPos.x + toPos.x) / 2;
      const midY = (fromPos.y + toPos.y) / 2;
      const ctrlX = midX + (centerX - midX) * 0.14;
      const ctrlY = midY + (centerY - midY) * 0.14;
      const pathD = `M ${fromPos.x.toFixed(1)} ${fromPos.y.toFixed(1)} Q ${ctrlX.toFixed(1)} ${ctrlY.toFixed(1)} ${toPos.x.toFixed(1)} ${toPos.y.toFixed(1)}`;

      const isSeedEdge = seeds.has(edge.from) || seeds.has(edge.to);
      const isImpactEdge =
        (seeds.has(edge.from) || highlighted.has(edge.from)) &&
        (seeds.has(edge.to) || highlighted.has(edge.to));

      let strokeVar = 'var(--border-control)';
      let strokeWidth = 1.1;
      let strokeOpacity = hasEmphasisSet ? 0.18 : 0.42;

      if (isSeedEdge && isImpactEdge) {
        strokeVar = 'var(--danger)';
        strokeWidth = 2;
        strokeOpacity = 0.9;
      } else if (isImpactEdge) {
        strokeVar = 'var(--warning)';
        strokeWidth = 1.8;
        strokeOpacity = 0.85;
      } else if (edge.relation === 'CO_CHANGES_WITH') {
        strokeVar = 'var(--chart-4)';
        strokeOpacity = hasEmphasisSet ? 0.2 : 0.55;
      } else if (edge.relation === 'TESTS') {
        strokeVar = 'var(--success)';
        strokeOpacity = hasEmphasisSet ? 0.2 : 0.5;
      } else if (edge.relation === 'CALLS' || edge.relation === 'ROUTES_TO') {
        strokeVar = 'var(--info)';
        strokeOpacity = hasEmphasisSet ? 0.2 : 0.5;
      }

      svgEdges.push({
        key: `${edge.from}->${edge.to}:${edge.relation}`,
        from: edge.from,
        to: edge.to,
        relation: edge.relation,
        confidence: edge.confidence,
        weight: edge.weight ?? 1,
        pathD,
        strokeVar,
        strokeWidth,
        strokeOpacity,
        dashed: edge.confidence === 'INFERRED' || edge.relation === 'CO_CHANGES_WITH',
      });
    }

    return {
      clusters,
      nodes: positionedNodes,
      edges: svgEdges,
      neighborsById,
      legendSubsystems,
      totalMatchingNodes: matchingNodes.length,
      totalMatchingEdges: candidateEdges.length,
    };
  }

  private placeNodeInCluster(
    cx: number,
    cy: number,
    haloR: number,
    idx: number,
    total: number,
    clusterIndex: number,
  ): { x: number; y: number } {
    if (total <= 1) {
      return { x: cx, y: cy };
    }
    if (idx === 0 && total >= 4) {
      return { x: cx, y: cy };
    }

    const offsetAngle = clusterIndex * 0.55;
    const rem = total >= 4 ? total - 1 : total;
    const remIdx = total >= 4 ? idx - 1 : idx;

    if (rem <= 10) {
      const angle = (2 * Math.PI * remIdx) / Math.max(1, rem) + offsetAngle;
      const radius = Math.min(haloR - 14, total <= 3 ? 28 : haloR * 0.68);
      return {
        x: this.clamp(cx + radius * Math.cos(angle), 36, BASE_WIDTH - 36),
        y: this.clamp(cy + radius * Math.sin(angle), 34, BASE_HEIGHT - 30),
      };
    }

    // Two concentric rings for larger clusters so 80-140 nodes remain readable
    const innerCap = Math.min(10, Math.ceil(rem * 0.42));
    if (remIdx < innerCap) {
      const angle = (2 * Math.PI * remIdx) / innerCap + offsetAngle;
      const radius = Math.max(22, haloR * 0.44);
      return {
        x: this.clamp(cx + radius * Math.cos(angle), 36, BASE_WIDTH - 36),
        y: this.clamp(cy + radius * Math.sin(angle), 34, BASE_HEIGHT - 30),
      };
    }

    const outerCount = Math.max(1, rem - innerCap);
    const outerIdx = remIdx - innerCap;
    const angle = (2 * Math.PI * outerIdx) / outerCount + offsetAngle + 0.25;
    const radius = Math.max(36, haloR * 0.82);
    return {
      x: this.clamp(cx + radius * Math.cos(angle), 36, BASE_WIDTH - 36),
      y: this.clamp(cy + radius * Math.sin(angle), 34, BASE_HEIGHT - 30),
    };
  }

  private pinPriority(
    id: string,
    selectedId: string,
    seeds: Set<string>,
    highlighted: Set<string>,
  ): number {
    if (id === selectedId) return 3;
    if (seeds.has(id)) return 2;
    if (highlighted.has(id)) return 1;
    return 0;
  }

  private computeNodeRadius(rank: number, maxRank: number, isGodNode: boolean): number {
    const ratio = Math.sqrt(Math.max(0, Math.min(1, rank / Math.max(0.0001, maxRank))));
    const base = 6.5 + ratio * 10.5;
    return Number((isGodNode ? Math.max(base, 13) : base).toFixed(1));
  }

  private truncateLabel(label: string, maxLen: number): string {
    const cleaned = label.split('/').pop() || label;
    if (cleaned.length <= maxLen) return cleaned;
    return `${cleaned.slice(0, maxLen - 1)}…`;
  }

  private clamp(val: number, min: number, max: number): number {
    return Math.max(min, Math.min(max, val));
  }
}
