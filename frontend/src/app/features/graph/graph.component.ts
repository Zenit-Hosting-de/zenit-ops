import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import {
  ZAlert,
  ZAlertAction,
  ZAlertStatus,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZCheckbox,
  ZDisclosure,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSegmentOption,
  ZSelect,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  CodeGraphSummary,
  ContextPressure,
  GraphEdge,
  GraphNode,
  GraphNodeExplain,
  GraphPathResult,
  GraphQueryResult,
  HandoffRecord,
  LayerConfig,
  ModelOption,
  ProviderStatus,
  RepoAuditResult,
  RepoOptimizeResult,
  RepoReadinessCheck,
} from '../../core/models';

type GraphHubTab = 'graph' | 'optimizer' | 'handoff';

interface SvgClusterHalo {
  name: string;
  cx: number;
  cy: number;
  r: number;
  labelX: number;
  labelY: number;
  colorVar: string;
  count: number;
}

interface SvgGraphNode {
  node: GraphNode;
  x: number;
  y: number;
  r: number;
  shortLabel: string;
  colorVar: string;
  isGodNode: boolean;
}

interface SvgGraphEdge {
  key: string;
  from: string;
  to: string;
  relation: GraphEdge['relation'];
  confidence: GraphEdge['confidence'];
  pathD: string;
}

interface SvgGraphModel {
  clusters: SvgClusterHalo[];
  nodes: SvgGraphNode[];
  edges: SvgGraphEdge[];
  legendSubsystems: { name: string; colorVar: string }[];
}

const TAB_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'graph', label: 'Code Knowledge Graph' },
  { value: 'optimizer', label: 'Optimales AI-Repo-Setup' },
  { value: 'handoff', label: 'Context-Guard & Handoff' },
];

const SUBSYSTEM_COLORS: readonly string[] = [
  'var(--chart-1)',
  'var(--chart-2)',
  'var(--chart-3)',
  'var(--chart-4)',
  'var(--accent)',
  'var(--info)',
];

const SVG_WIDTH = 820;
const SVG_HEIGHT = 380;

@Component({
  selector: 'app-graph',
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZSelect,
    ZSegment,
    ZCheckbox,
    ZAlert,
    ZAlertAction,
    ZEmptyState,
    ZEmptyAction,
    ZMetrics,
    ZMetric,
    ZDisclosure,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gh-status-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .gh-status-bar__left {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-3);
      min-width: 0;
    }

    .gh-status-bar__right {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .gh-layer-select {
      min-width: calc(var(--space-9) * 2.2);
    }

    .gh-tab-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .gh-svg-wrap {
      width: 100%;
      overflow-x: auto;
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      padding: var(--space-2);
    }

    .gh-svg {
      display: block;
      width: 100%;
      height: auto;
      min-width: 620px;
      user-select: none;
    }

    .gh-svg-node {
      cursor: pointer;
    }

    .gh-svg-node:focus {
      outline: none;
    }

    .gh-svg-legend {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding-top: var(--space-2);
    }

    .gh-legend-items {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-3);
    }

    .gh-legend-item {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      color: var(--text-muted);
    }

    .gh-legend-dot {
      display: inline-block;
      width: var(--space-2);
      height: var(--space-2);
      border-radius: var(--radius-full);
      flex-shrink: 0;
    }

    .gh-chip-list {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-2);
    }

    .gh-node-chip {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-1) var(--space-2);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text);
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease;
      max-width: 100%;
    }

    .gh-node-chip:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .gh-node-chip--active {
      border-color: var(--accent);
      background: var(--accent-subtle);
    }

    .gh-edge-list {
      display: grid;
      gap: var(--space-2);
      max-height: calc(var(--space-9) * 3);
      overflow-y: auto;
    }

    .gh-edge-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .gh-path-chain {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .gh-path-hop {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      color: var(--text-muted);
    }

    .gh-hub-list {
      display: grid;
      gap: var(--space-2);
    }

    .gh-hub-item {
      display: grid;
      gap: var(--space-2);
      width: 100%;
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      color: var(--text);
      text-align: left;
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .gh-hub-item:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .gh-hub-item--selected {
      border-color: var(--accent);
      background: var(--accent-subtle);
    }

    .gh-hub-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .gh-subsystem-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 720px) {
      .gh-subsystem-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .gh-subsystem-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .gh-progress-track {
      height: var(--space-2);
      width: 100%;
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-full);
      overflow: hidden;
    }

    .gh-progress-fill {
      height: 100%;
      border-radius: var(--radius-full);
      background: var(--info);
      transition: width 200ms ease, background-color 150ms ease;
    }

    .gh-progress-fill--success {
      background: var(--success);
    }

    .gh-progress-fill--warning {
      background: var(--warning);
    }

    .gh-progress-fill--danger {
      background: var(--danger);
    }

    .gh-progress-fill--accent {
      background: var(--accent);
    }

    .gh-score-hero {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-4);
    }

    .gh-score-figure {
      display: flex;
      align-items: baseline;
      gap: var(--space-3);
    }

    .gh-check-row {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-md);
    }

    .gh-check-row--passed {
      border-left-color: var(--success);
    }

    .gh-check-row--failed {
      border-left-color: var(--warning);
    }

    .gh-check-main {
      display: grid;
      gap: var(--space-1);
      flex: 1 1 260px;
      min-width: 0;
    }

    .gh-opt-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 900px) {
      .gh-opt-grid {
        grid-template-columns: repeat(3, minmax(0, 1fr));
      }
    }

    .gh-opt-bucket {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: start;
    }

    .gh-opt-list {
      margin: 0;
      padding-left: var(--space-4);
      display: grid;
      gap: var(--space-1);
      color: var(--text-muted);
    }

    .gh-handoff-card {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .gh-handoff-head {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .gh-handoff-foot {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .gh-steps-list {
      margin: 0;
      padding-left: var(--space-4);
      display: grid;
      gap: var(--space-1);
      color: var(--text);
    }

    .gh-muted-line {
      margin: 0;
      color: var(--text-muted);
      white-space: pre-wrap;
      word-break: break-word;
    }

    .gh-inspector-panel {
      border-left: 3px solid var(--accent);
    }

    .gh-wrap-code {
      white-space: pre-wrap;
      word-break: break-word;
    }
  `,
  template: `
    <div class="ops-page">
      <z-page-header
        title="Code Knowledge Graph &amp; Handoff Hub"
        [sub]="headerSubtitle()"
      >
        @if (state.selectedWorkspace()) {
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="buildingGraph()"
            (click)="buildGraph()"
          >
            <z-icon name="account_tree" size="sm" />
            Graph neu bauen
          </button>
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="optimizing()"
            (click)="runOptimizeRepo()"
          >
            <z-icon name="auto_fix_high" size="sm" />
            Repo optimal einrichten
          </button>
          <button
            zBtn="primary"
            size="sm"
            type="button"
            [loading]="creatingHandoff()"
            (click)="jumpOrCreateHandoff()"
          >
            <z-icon name="sync_alt" size="sm" />
            Handoff erstellen
          </button>
        }
      </z-page-header>

      @if (!state.selectedWorkspace()) {
        <z-empty-state title="Kein Projekt ausgewählt">
          Wähle links ein Projekt aus oder starte den Einrichtungs-Assistenten, um den Code Knowledge Graph, das AI-Repo-Setup und das Context-Guard Handoff-System zu nutzen.
          <a zBtn="primary" routerLink="/setup" zEmptyAction>Projekt einrichten</a>
        </z-empty-state>
      } @else {
        @let ws = state.selectedWorkspace()!;

        <!-- Context-Guard Status Bar & Workspace/Layer Switcher -->
        <section class="gh-status-bar" aria-label="Statusleiste für Workspace, AI-Readiness und Kontext-Druck">
          <div class="gh-status-bar__left">
            <div class="z-cluster">
              <z-icon name="folder_special" size="sm" />
              <span class="title-sm">{{ ws.name }}</span>
            </div>

            @if (layers().length > 0) {
              <div class="gh-layer-select">
                <z-select size="sm">
                  <select
                    aria-label="Repo oder Layer auswählen"
                    [ngModel]="selectedLayer()"
                    (ngModelChange)="onLayerChange($event)"
                  >
                    <option value="">Alle / Root-Repo ({{ ws.name }})</option>
                    @for (layer of layers(); track layer.id) {
                      <option [value]="layer.id">
                        {{ layer.name }}{{ layer.role ? ' (' + layer.role + ')' : '' }}
                      </option>
                    }
                  </select>
                </z-select>
              </div>
            } @else {
              <span class="caption z-mono z-muted">{{ ws.path }}</span>
            }
          </div>

          <div class="gh-status-bar__right">
            @if (audit(); as a) {
              <z-badge [status]="readinessBadgeStatus(a.score)" [dot]="true">
                AI-Readiness: {{ a.score }}&nbsp;% (Note {{ a.grade }})
              </z-badge>
            } @else if (loadingAudit()) {
              <z-badge status="neutral">Audit lädt…</z-badge>
            }

            @if (pressure(); as p) {
              <z-badge [status]="pressureBadgeStatus(p.level)" [dot]="true">
                Kontext: {{ formatPercent(p.percentUsed) }}&nbsp;% · {{ pressureLevelLabel(p.level) }}
              </z-badge>
            } @else if (loadingPressure()) {
              <z-badge status="neutral">Kontext prüft…</z-badge>
            }

            <button
              zBtn="ghost"
              size="sm"
              type="button"
              [loading]="refreshingAll()"
              (click)="refreshActiveWorkspace()"
            >
              <z-icon name="refresh" size="sm" />
              Aktualisieren
            </button>
          </div>
        </section>

        @if (pressure()?.recommendHandoff && activeTab() !== 'handoff') {
          <z-alert
            [status]="pressureAlertStatus(pressure()!.level)"
            title="Kontext-Fenster stark ausgelastet — frisches Handoff empfohlen"
            icon="warning"
          >
            {{ pressure()!.message }} ({{ formatPercent(pressure()!.percentUsed) }}&nbsp;% von {{ formatNumber(pressure()!.contextWindow) }} Tokens belegt).
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              zAlertAction
              (click)="setActiveTab('handoff')"
            >
              Zum Handoff-Hub
            </button>
          </z-alert>
        }

        <!-- Segmented Tab Navigation -->
        <div class="gh-tab-bar">
          <z-segment
            ariaLabel="Code Graph, Repo-Setup und Handoff Bereiche"
            [options]="tabOptions"
            [value]="activeTab()"
            (valueChange)="onSegmentChange($event)"
          />
          @if (graph(); as g) {
            <span class="caption z-muted">
              Graph-Stand: {{ formatTimestamp(g.generatedAt) }}
            </span>
          }
        </div>

        <!-- ================================================================= -->
        <!-- TAB 1: CODE KNOWLEDGE GRAPH (GRAPHIFY-STIL)                        -->
        <!-- ================================================================= -->
        @if (activeTab() === 'graph') {
          <div class="z-stack">
            @if (graphError(); as gErr) {
              <z-alert status="danger" title="Code Knowledge Graph konnte nicht geladen werden" icon="error">
                {{ gErr }}
              </z-alert>
            }

            @if (!graph() && !loadingGraph()) {
              <z-panel title="Code Knowledge Graph noch nicht erstellt">
                <z-empty-state title="Kein Knowledge Graph vorhanden">
                  Erstelle jetzt den strukturellen Code Knowledge Graph für {{ activeScopeLabel() }}, um Architektur-Hubs, Abhängigkeiten, Pfad-Tracer und kompakte AI-Kontext-Snippets zu nutzen.
                  <button
                    zBtn="primary"
                    type="button"
                    zEmptyAction
                    [loading]="buildingGraph()"
                    (click)="buildGraph()"
                  >
                    Graph jetzt bauen
                  </button>
                </z-empty-state>
              </z-panel>
            } @else if (graph(); as g) {
              <!-- Stats Row -->
              <z-panel title="Graph-Übersicht &amp; Token-Effizienz" headingLevel="2">
                <div class="z-cluster" zPanelActions>
                  @for (lang of languageEntries(); track lang.name) {
                    <z-badge status="neutral">{{ lang.name }}: {{ formatNumber(lang.count) }}</z-badge>
                  }
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="buildingGraph()"
                    (click)="buildGraph()"
                  >
                    <z-icon name="refresh" size="sm" />
                    Neu indizieren
                  </button>
                </div>

                <z-metrics>
                  <z-metric label="Dateien" [value]="formatNumber(g.fileCount)" />
                  <z-metric label="Knoten (Nodes)" [value]="formatNumber(g.nodeCount)" />
                  <z-metric label="Beziehungen (Edges)" [value]="formatNumber(g.edgeCount)" />
                  <z-metric label="Subsysteme" [value]="formatNumber(g.subsystemCount)" />
                  <z-metric
                    label="Geschätzte Token-Ersparnis"
                    [value]="g.estimatedTokenSavings || '—'"
                    sub="durch kompakte Graph-Abfragen"
                  />
                </z-metrics>
              </z-panel>

              <!-- Interactive SVG Cluster / Radial Hub Map -->
              <z-panel title="Interaktive Architektur-Karte (Top Hubs &amp; Subsystem-Cluster)" headingLevel="2">
                <div class="z-cluster" zPanelActions>
                  <z-badge status="info">{{ svgGraph().nodes.length }} Top-Knoten sichtbar</z-badge>
                  <z-badge status="neutral">{{ svgGraph().edges.length }} Kanten</z-badge>
                  @if (selectedNodeId()) {
                    <button zBtn="ghost" size="sm" type="button" (click)="closeInspector()">
                      Auswahl aufheben
                    </button>
                  }
                </div>

                @if (svgGraph().nodes.length === 0) {
                  <p class="body-sm z-muted" style="margin: 0;">
                    Keine Knoten zum Visualisieren vorhanden. Baue den Graph neu, nachdem Code-Dateien vorhanden sind.
                  </p>
                } @else {
                  <div class="gh-svg-wrap">
                    <svg
                      class="gh-svg"
                      viewBox="0 0 820 380"
                      role="img"
                      aria-label="Interaktive Subsystem-Cluster und Hub-Visualisierung des Code Knowledge Graphs"
                    >
                      <!-- Subsystem Cluster Halos -->
                      @for (cluster of svgGraph().clusters; track cluster.name) {
                        <g>
                          <circle
                            [attr.cx]="cluster.cx"
                            [attr.cy]="cluster.cy"
                            [attr.r]="cluster.r"
                            fill="var(--surface-raised)"
                            fill-opacity="0.55"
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
                      @for (edge of svgGraph().edges; track edge.key) {
                        @let isConnected =
                          selectedNodeId() !== '' &&
                          (edge.from === selectedNodeId() || edge.to === selectedNodeId());
                        <path
                          [attr.d]="edge.pathD"
                          fill="none"
                          [attr.stroke]="isConnected ? 'var(--accent)' : 'var(--border-control)'"
                          [attr.stroke-width]="isConnected ? 2 : 1.1"
                          [attr.stroke-opacity]="isConnected ? 0.95 : 0.45"
                          [attr.stroke-dasharray]="edge.confidence === 'INFERRED' ? '4 3' : null"
                        >
                          <title>{{ edge.from }} —[{{ edge.relation }} · {{ edge.confidence }}]→ {{ edge.to }}</title>
                        </path>
                      }

                      <!-- Graph Nodes -->
                      @for (item of svgGraph().nodes; track item.node.id) {
                        @let isSelected = selectedNodeId() === item.node.id;
                        <g
                          class="gh-svg-node"
                          role="button"
                          tabindex="0"
                          [attr.aria-label]="'Knoten inspizieren: ' + item.node.label + ' (' + item.node.subsystem + ')'"
                          (click)="explainNode(item.node.id)"
                          (keydown.enter)="explainNode(item.node.id)"
                          (keydown.space)="$event.preventDefault(); explainNode(item.node.id)"
                        >
                          <title>{{ item.node.label }} · Subsystem: {{ item.node.subsystem }} · Grad: {{ item.node.degree }} (In {{ item.node.inDegree }} / Out {{ item.node.outDegree }})</title>

                          @if (isSelected) {
                            <circle
                              [attr.cx]="item.x"
                              [attr.cy]="item.y"
                              [attr.r]="item.r + 6"
                              fill="var(--accent-subtle)"
                              stroke="var(--focus)"
                              stroke-width="2"
                            />
                          } @else if (item.isGodNode) {
                            <circle
                              [attr.cx]="item.x"
                              [attr.cy]="item.y"
                              [attr.r]="item.r + 3.5"
                              fill="none"
                              stroke="var(--accent)"
                              stroke-width="1.5"
                              stroke-opacity="0.7"
                            />
                          }

                          <circle
                            [attr.cx]="item.x"
                            [attr.cy]="item.y"
                            [attr.r]="item.r"
                            [attr.fill]="isSelected ? 'var(--accent)' : item.colorVar"
                            stroke="var(--bg)"
                            stroke-width="1.5"
                          />

                          <text
                            [attr.x]="item.x"
                            [attr.y]="item.y + item.r + 13"
                            text-anchor="middle"
                            [attr.fill]="isSelected ? 'var(--text)' : 'var(--text-muted)'"
                            font-family="var(--font-mono)"
                            font-size="10"
                          >
                            {{ item.shortLabel }}
                          </text>
                        </g>
                      }
                    </svg>
                  </div>

                  <div class="gh-svg-legend caption">
                    <div class="gh-legend-items">
                      @for (sub of svgGraph().legendSubsystems; track sub.name) {
                        <span class="gh-legend-item">
                          <span class="gh-legend-dot" [style.background]="sub.colorVar"></span>
                          {{ sub.name }}
                        </span>
                      }
                      <span class="gh-legend-item">· Doppelring = God Node (Architektur-Hub)</span>
                      <span class="gh-legend-item">· Gestrichelt = INFERRED</span>
                    </div>
                    <span class="z-subtle">Klicke auf einen Knoten für den Inline-Node-Inspector</span>
                  </div>
                }
              </z-panel>

              <!-- Inline Node-Inspector -->
              @if (loadingExplain() || explainedNode() || explainError()) {
                <z-panel
                  class="gh-inspector-panel"
                  [title]="explainedNode() ? 'Node-Inspector — ' + explainedNode()!.node.label : 'Node-Inspector'"
                  headingLevel="2"
                >
                  <div class="z-cluster" zPanelActions>
                    @if (explainedNode(); as ex) {
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        (click)="setPathFromNode(ex.node.id)"
                      >
                        Als Pfad-Start
                      </button>
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        (click)="setPathToNode(ex.node.id)"
                      >
                        Als Pfad-Ziel
                      </button>
                    }
                    <button zBtn="ghost" size="sm" type="button" (click)="closeInspector()">
                      Schließen
                    </button>
                  </div>

                  @if (loadingExplain()) {
                    <p class="body-sm z-muted" style="margin: 0;">Lade Knoten-Details und Abhängigkeiten…</p>
                  } @else if (explainError(); as exErr) {
                    <z-alert status="danger" title="Knoten konnte nicht inspiziert werden">
                      {{ exErr }}
                    </z-alert>
                  } @else if (explainedNode(); as ex) {
                    <div class="z-stack">
                      <div class="z-cluster">
                        <z-badge status="info">{{ ex.node.kind }}</z-badge>
                        <z-badge status="neutral">Subsystem: {{ ex.node.subsystem }}</z-badge>
                        @if (ex.node.language) {
                          <z-badge status="neutral">{{ ex.node.language }}</z-badge>
                        }
                        <z-badge status="success">Grad: {{ ex.node.degree }} (In {{ ex.node.inDegree }} / Out {{ ex.node.outDegree }})</z-badge>
                        @if (ex.node.file) {
                          <span class="caption z-mono z-muted">
                            {{ ex.node.file }}{{ ex.node.line ? ':' + ex.node.line : '' }}
                          </span>
                        }
                      </div>

                      @if (ex.node.symbols && ex.node.symbols.length > 0) {
                        <div class="z-stack" style="gap: var(--space-1);">
                          <span class="caption z-muted">Exportierte Symbole ({{ ex.node.symbols.length }})</span>
                          <div class="gh-chip-list">
                            @for (sym of ex.node.symbols.slice(0, 20); track sym) {
                              <z-badge status="neutral">{{ sym }}</z-badge>
                            }
                          </div>
                        </div>
                      }

                      <div class="ops-grid-equal">
                        <div class="z-stack" style="gap: var(--space-2);">
                          <span class="title-sm">Eingehende Aufrufer / Imports ({{ ex.incoming.length }})</span>
                          @if (ex.incoming.length === 0) {
                            <p class="body-sm z-muted" style="margin: 0;">Keine eingehenden Beziehungen erfasst.</p>
                          } @else {
                            <div class="gh-edge-list">
                              @for (edge of ex.incoming; track edgeKey(edge, $index)) {
                                <div class="gh-edge-row">
                                  <button
                                    type="button"
                                    class="gh-node-chip mono-sm"
                                    (click)="explainNode(edge.from)"
                                  >
                                    {{ shortNodeId(edge.from) }}
                                  </button>
                                  <div class="z-cluster">
                                    <z-badge status="neutral">{{ edge.relation }}</z-badge>
                                    <z-badge [status]="confidenceBadgeStatus(edge.confidence)">
                                      {{ edge.confidence }}
                                    </z-badge>
                                  </div>
                                </div>
                              }
                            </div>
                          }
                        </div>

                        <div class="z-stack" style="gap: var(--space-2);">
                          <span class="title-sm">Ausgehende Abhängigkeiten ({{ ex.outgoing.length }})</span>
                          @if (ex.outgoing.length === 0) {
                            <p class="body-sm z-muted" style="margin: 0;">Keine ausgehenden Beziehungen erfasst.</p>
                          } @else {
                            <div class="gh-edge-list">
                              @for (edge of ex.outgoing; track edgeKey(edge, $index)) {
                                <div class="gh-edge-row">
                                  <button
                                    type="button"
                                    class="gh-node-chip mono-sm"
                                    (click)="explainNode(edge.to)"
                                  >
                                    {{ shortNodeId(edge.to) }}
                                  </button>
                                  <div class="z-cluster">
                                    <z-badge status="neutral">{{ edge.relation }}</z-badge>
                                    <z-badge [status]="confidenceBadgeStatus(edge.confidence)">
                                      {{ edge.confidence }}
                                    </z-badge>
                                  </div>
                                </div>
                              }
                            </div>
                          }
                        </div>
                      </div>

                      @if (ex.neighbors.length > 0) {
                        <div class="z-stack" style="gap: var(--space-2);">
                          <span class="title-sm">Direkte Nachbar-Knoten ({{ ex.neighbors.length }})</span>
                          <div class="gh-chip-list">
                            @for (nb of ex.neighbors; track nb.id) {
                              <button
                                type="button"
                                class="gh-node-chip mono-sm"
                                (click)="explainNode(nb.id)"
                              >
                                <span>{{ nb.label }}</span>
                                <span class="caption z-subtle">{{ nb.subsystem }}</span>
                              </button>
                            }
                          </div>
                        </div>
                      }
                    </div>
                  }
                </z-panel>
              }

              <!-- Graph Query & Pfad-Tracer Side-by-Side -->
              <div class="ops-grid-equal">
                <!-- Left: Graph-Abfrage -->
                <z-panel title="Graph-Abfrage (Symbol, Datei, Route oder Konzept)" headingLevel="2">
                  <form class="z-stack" (ngSubmit)="runGraphQuery()">
                    <z-field
                      label="Suchbegriff im Knowledge Graph"
                      for="gh-query-input"
                    >
                      <div class="ops-inline-input">
                        <input
                          zInput
                          id="gh-query-input"
                          name="graphQuery"
                          [mono]="true"
                          [(ngModel)]="graphQueryInput"
                          placeholder="z. B. AuthService, /api/workspaces, Pipeline, handler"
                        />
                        <button
                          zBtn="primary"
                          size="sm"
                          type="submit"
                          [loading]="queryingGraph()"
                        >
                          <z-icon name="search" size="sm" />
                          Abfragen
                        </button>
                      </div>
                    </z-field>
                  </form>

                  @if (queryError(); as qErr) {
                    <div style="margin-top: var(--space-3);">
                      <z-alert status="danger" title="Graph-Abfrage fehlgeschlagen">{{ qErr }}</z-alert>
                    </div>
                  }

                  @if (queryResult(); as qr) {
                    <div class="z-stack" style="margin-top: var(--space-4);">
                      <div class="z-cluster">
                        <z-badge status="info">{{ qr.matchedNodes.length }} Treffer-Knoten</z-badge>
                        <z-badge status="neutral">{{ qr.relatedEdges.length }} Beziehungen</z-badge>
                      </div>

                      @if (qr.matchedNodes.length === 0) {
                        <p class="body-sm z-muted" style="margin: 0;">
                          Keine passenden Knoten für „{{ qr.query }}“ gefunden.
                        </p>
                      } @else {
                        <div class="z-stack" style="gap: var(--space-2);">
                          <span class="caption z-muted">Gefundene Knoten (Klick öffnet Inspector)</span>
                          <div class="gh-chip-list">
                            @for (node of qr.matchedNodes; track node.id) {
                              <button
                                type="button"
                                class="gh-node-chip mono-sm"
                                [class.gh-node-chip--active]="selectedNodeId() === node.id"
                                (click)="explainNode(node.id)"
                              >
                                <span>{{ node.label }}</span>
                                <span class="caption z-subtle">({{ node.degree }})</span>
                              </button>
                            }
                          </div>
                        </div>
                      }

                      @if (qr.relatedEdges.length > 0) {
                        <div class="z-stack" style="gap: var(--space-2);">
                          <span class="caption z-muted">Verknüpfte Kanten</span>
                          <div class="gh-edge-list">
                            @for (edge of qr.relatedEdges.slice(0, 20); track edgeKey(edge, $index)) {
                              <div class="gh-edge-row caption">
                                <span class="z-mono">{{ shortNodeId(edge.from) }} → {{ shortNodeId(edge.to) }}</span>
                                <div class="z-cluster">
                                  <z-badge status="neutral">{{ edge.relation }}</z-badge>
                                  <z-badge [status]="confidenceBadgeStatus(edge.confidence)">
                                    {{ edge.confidence }}
                                  </z-badge>
                                </div>
                              </div>
                            }
                          </div>
                        </div>
                      }

                      @if (qr.contextSnippet) {
                        <div class="z-stack" style="gap: var(--space-2);">
                          <div class="gh-hub-head">
                            <span class="title-sm">Kompaktes AI-Kontext-Snippet</span>
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              (click)="copyText(qr.contextSnippet, 'AI-Kontext-Snippet')"
                            >
                              <z-icon name="content_copy" size="sm" />
                              Kopieren
                            </button>
                          </div>
                          <pre class="ops-code-box mono-sm gh-wrap-code">{{ qr.contextSnippet }}</pre>
                        </div>
                      }
                    </div>
                  }
                </z-panel>

                <!-- Right: Pfad-Tracer (A -> B) -->
                <z-panel title="Pfad-Tracer (A → B)" headingLevel="2">
                  <datalist id="gh-node-suggestions">
                    @for (n of g.nodes.slice(0, 160); track n.id) {
                      <option [value]="n.id">{{ n.label }} ({{ n.subsystem }})</option>
                    }
                  </datalist>

                  <form class="z-stack" (ngSubmit)="runPathTrace()">
                    <div class="ops-form-row">
                      <z-field label="Start-Knoten (A)" for="gh-path-from">
                        <input
                          zInput
                          id="gh-path-from"
                          name="pathFrom"
                          list="gh-node-suggestions"
                          [mono]="true"
                          [(ngModel)]="pathFromInput"
                          placeholder="Knoten-ID oder Dateiname"
                        />
                      </z-field>

                      <z-field label="Ziel-Knoten (B)" for="gh-path-to">
                        <input
                          zInput
                          id="gh-path-to"
                          name="pathTo"
                          list="gh-node-suggestions"
                          [mono]="true"
                          [(ngModel)]="pathToInput"
                          placeholder="Ziel-Knoten oder Symbol"
                        />
                      </z-field>
                    </div>

                    <div class="z-cluster">
                      <button
                        zBtn="primary"
                        size="sm"
                        type="submit"
                        [loading]="tracingPath()"
                      >
                        <z-icon name="route" size="sm" />
                        Pfad verfolgen
                      </button>
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        (click)="swapPathEndpoints()"
                      >
                        <z-icon name="swap_horiz" size="sm" />
                        Tauschen
                      </button>
                    </div>
                  </form>

                  @if (pathError(); as pErr) {
                    <div style="margin-top: var(--space-3);">
                      <z-alert status="danger" title="Pfad-Analyse fehlgeschlagen">{{ pErr }}</z-alert>
                    </div>
                  }

                  @if (pathResult(); as pr) {
                    <div class="z-stack" style="margin-top: var(--space-4);">
                      <div class="z-cluster">
                        @if (pr.found) {
                          <z-badge status="success" [dot]="true">Pfad gefunden</z-badge>
                          <z-badge status="info">{{ pr.hops }} {{ pr.hops === 1 ? 'Hop' : 'Hops' }}</z-badge>
                        } @else {
                          <z-badge status="warning" [dot]="true">Kein direkter Pfad</z-badge>
                        }
                      </div>

                      @if (pr.found && pr.nodes.length > 0) {
                        <div class="gh-path-chain">
                          @for (node of pr.nodes; track node.id; let idx = $index) {
                            <button
                              type="button"
                              class="gh-node-chip mono-sm"
                              [class.gh-node-chip--active]="selectedNodeId() === node.id"
                              (click)="explainNode(node.id)"
                            >
                              <span>{{ node.label }}</span>
                              <span class="caption z-subtle">{{ node.subsystem }}</span>
                            </button>

                            @if (idx < pr.edges.length) {
                              <span class="gh-path-hop caption">
                                <span>→</span>
                                <z-badge status="neutral">{{ pr.edges[idx].relation }}</z-badge>
                                <z-badge [status]="confidenceBadgeStatus(pr.edges[idx].confidence)">
                                  {{ pr.edges[idx].confidence }}
                                </z-badge>
                                <span>→</span>
                              </span>
                            }
                          }
                        </div>
                      } @else if (!pr.found) {
                        <p class="body-sm z-muted" style="margin: 0;">
                          Zwischen „{{ pr.from }}“ und „{{ pr.to }}“ existiert im aktuellen Graph keine Verbindung.
                        </p>
                      }
                    </div>
                  }
                </z-panel>
              </div>

              <!-- God Nodes (Architecture Hubs) & Subsystems -->
              <div class="ops-grid-2">
                <z-panel title="God Nodes (Architektur-Hubs)" headingLevel="2">
                  <div class="z-cluster" zPanelActions>
                    <z-badge status="info">{{ g.godNodes.length }} Hubs</z-badge>
                  </div>

                  @if (g.godNodes.length === 0) {
                    <p class="body-sm z-muted" style="margin: 0;">
                      Keine zentralen Architektur-Hubs erkannt.
                    </p>
                  } @else {
                    <div class="gh-hub-list">
                      @for (hub of g.godNodes; track hub.id) {
                        <button
                          type="button"
                          class="gh-hub-item"
                          [class.gh-hub-item--selected]="selectedNodeId() === hub.id"
                          (click)="explainNode(hub.id)"
                        >
                          <div class="gh-hub-head">
                            <span class="title-sm z-mono">{{ hub.label }}</span>
                            <div class="z-cluster">
                              <z-badge status="info">{{ hub.subsystem }}</z-badge>
                              <z-badge status="neutral">Grad {{ hub.degree }}</z-badge>
                              <z-badge status="success">In {{ hub.inDegree }}</z-badge>
                              <z-badge status="neutral">Out {{ hub.outDegree }}</z-badge>
                            </div>
                          </div>

                          @if (hub.file) {
                            <span class="caption z-mono z-muted">{{ hub.file }}</span>
                          }

                          @if (hub.symbols && hub.symbols.length > 0) {
                            <div class="gh-chip-list">
                              @for (sym of hub.symbols.slice(0, 6); track sym) {
                                <z-badge status="neutral">{{ sym }}</z-badge>
                              }
                            </div>
                          }
                        </button>
                      }
                    </div>
                  }
                </z-panel>

                <z-panel title="Subsysteme &amp; Modul-Cluster" headingLevel="2">
                  <div class="z-cluster" zPanelActions>
                    <z-badge status="neutral">{{ g.subsystems.length }} Bereiche</z-badge>
                  </div>

                  @if (g.subsystems.length === 0) {
                    <p class="body-sm z-muted" style="margin: 0;">
                      Keine Subsysteme gefunden.
                    </p>
                  } @else {
                    <div class="gh-subsystem-grid">
                      @for (sub of g.subsystems; track sub.name) {
                        <article class="gh-subsystem-card">
                          <div class="gh-hub-head">
                            <span class="title-sm">{{ sub.name }}</span>
                            <div class="z-cluster">
                              <z-badge status="neutral">{{ sub.nodeCount }} Knoten</z-badge>
                              <z-badge status="neutral">{{ sub.edgeCount }} Kanten</z-badge>
                            </div>
                          </div>

                          @if (sub.topNodes && sub.topNodes.length > 0) {
                            <div class="gh-chip-list">
                              @for (topId of sub.topNodes; track topId) {
                                <button
                                  type="button"
                                  class="gh-node-chip caption z-mono"
                                  [class.gh-node-chip--active]="selectedNodeId() === topId"
                                  (click)="explainNode(topId)"
                                >
                                  {{ shortNodeId(topId) }}
                                </button>
                              }
                            </div>
                          }
                        </article>
                      }
                    </div>
                  }
                </z-panel>
              </div>
            }
          </div>
        }

        <!-- ================================================================= -->
        <!-- TAB 2: OPTIMALES AI-REPO-SETUP                                     -->
        <!-- ================================================================= -->
        @if (activeTab() === 'optimizer') {
          <div class="z-stack">
            @if (auditError(); as aErr) {
              <z-alert status="danger" title="Repo-Audit fehlgeschlagen" icon="error">
                {{ aErr }}
              </z-alert>
            }

            @if (audit(); as a) {
              <!-- Readiness Score Card -->
              <z-panel title="AI-Readiness Score &amp; Graph-Engine" headingLevel="2">
                <div class="z-cluster" zPanelActions>
                  @if (a.graphifyInstalled) {
                    <z-badge status="success" [dot]="true">graphify CLI erkannt</z-badge>
                  } @else {
                    <z-badge status="info" [dot]="true">Integrierter Go-Graph aktiv (kein Python nötig)</z-badge>
                  }
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    [loading]="loadingAudit()"
                    (click)="loadAudit()"
                  >
                    <z-icon name="refresh" size="sm" />
                    Neu prüfen
                  </button>
                </div>

                <div class="z-stack">
                  <div class="gh-score-hero">
                    <div class="gh-score-figure">
                      <span class="display-lg">{{ a.score }}&nbsp;%</span>
                      <z-badge [status]="readinessBadgeStatus(a.score)" [dot]="true">
                        Note {{ a.grade }}
                      </z-badge>
                    </div>

                    <div class="z-cluster caption z-muted">
                      <span class="z-mono">{{ a.repoPath }}</span>
                      @if (a.graphExists) {
                        <z-badge status="success">
                          Graph aktiv{{ a.graphAgeHours !== undefined ? ' · vor ' + formatHours(a.graphAgeHours) : '' }}
                        </z-badge>
                      } @else {
                        <z-badge status="warning">Graph noch nicht gebaut</z-badge>
                      }
                    </div>
                  </div>

                  <div
                    class="gh-progress-track"
                    role="progressbar"
                    aria-label="AI-Readiness Score"
                    aria-valuemin="0"
                    aria-valuemax="100"
                    [attr.aria-valuenow]="clampPercent(a.score)"
                  >
                    <div
                      class="gh-progress-fill"
                      [class.gh-progress-fill--success]="a.score >= 80"
                      [class.gh-progress-fill--warning]="a.score >= 50 && a.score < 80"
                      [class.gh-progress-fill--danger]="a.score < 50"
                      [style.width.%]="clampPercent(a.score)"
                    ></div>
                  </div>

                  @if (a.recommendations && a.recommendations.length > 0) {
                    <div class="z-stack" style="gap: var(--space-1);">
                      <span class="title-sm">Empfohlene Optimierungen</span>
                      <ul class="gh-steps-list body-sm">
                        @for (rec of a.recommendations; track rec) {
                          <li>{{ rec }}</li>
                        }
                      </ul>
                    </div>
                  }
                </div>
              </z-panel>

              <!-- 1-Click Optimizer Controls -->
              <z-panel title="1-Klick AI-Repo-Optimierung" headingLevel="2">
                <div class="z-stack">
                  <z-alert status="info" title="Sicher &amp; nicht-destruktiv" icon="verified_user">
                    Fehlende Dateien (.agentsignore, Handoff-Struktur, Contracts-/Agents-Map, Knowledge Graph) werden sauber ergänzt.
                    <strong>.claude/ und CLAUDE.md bleiben zu 100&nbsp;% geschützt</strong> und werden niemals überschrieben.
                  </z-alert>

                  <div class="gh-hub-head">
                    <z-checkbox
                      [checked]="installGitHook()"
                      (checkedChange)="installGitHook.set($event)"
                    >
                      Git post-commit Hook für Graph-Aktualisierung einrichten
                    </z-checkbox>

                    <button
                      zBtn="primary"
                      type="button"
                      [loading]="optimizing()"
                      (click)="runOptimizeRepo()"
                    >
                      <z-icon name="auto_fix_high" size="sm" />
                      1-Klick: Repo jetzt optimal einrichten
                    </button>
                  </div>
                </div>
              </z-panel>

              @if (optimizeResult(); as opt) {
                <z-panel title="Ergebnis der letzten Optimierung" headingLevel="2">
                  <div class="z-stack">
                    <z-alert status="success" [title]="opt.message || 'Repository erfolgreich optimiert'" icon="check_circle">
                      Zielpfad: {{ opt.repoPath }} · Neuer AI-Readiness Score: {{ opt.audit.score }}&nbsp;% (Note {{ opt.audit.grade }}).
                    </z-alert>

                    <div class="gh-opt-grid">
                      <div class="gh-opt-bucket">
                        <div class="gh-hub-head">
                          <span class="title-sm">Neu erstellt</span>
                          <z-badge status="success">{{ opt.created.length }}</z-badge>
                        </div>
                        @if (opt.created.length === 0) {
                          <span class="caption z-muted">Keine neuen Dateien erstellt.</span>
                        } @else {
                          <ul class="gh-opt-list caption z-mono">
                            @for (item of opt.created; track item) {
                              <li>{{ item }}</li>
                            }
                          </ul>
                        }
                      </div>

                      <div class="gh-opt-bucket">
                        <div class="gh-hub-head">
                          <span class="title-sm">Aktualisiert</span>
                          <z-badge status="info">{{ opt.updated.length }}</z-badge>
                        </div>
                        @if (opt.updated.length === 0) {
                          <span class="caption z-muted">Keine Dateien aktualisiert.</span>
                        } @else {
                          <ul class="gh-opt-list caption z-mono">
                            @for (item of opt.updated; track item) {
                              <li>{{ item }}</li>
                            }
                          </ul>
                        }
                      </div>

                      <div class="gh-opt-bucket">
                        <div class="gh-hub-head">
                          <span class="title-sm">Übersprungen / Geschützt</span>
                          <z-badge status="neutral">{{ opt.skipped.length }}</z-badge>
                        </div>
                        @if (opt.skipped.length === 0) {
                          <span class="caption z-muted">Keine übersprungenen Einträge.</span>
                        } @else {
                          <ul class="gh-opt-list caption z-mono">
                            @for (item of opt.skipped; track item) {
                              <li>{{ item }}</li>
                            }
                          </ul>
                        }
                      </div>
                    </div>
                  </div>
                </z-panel>
              }

              <!-- Checklist of all audit.checks -->
              <z-panel title="AI-Readiness Checkliste" headingLevel="2">
                <div class="z-cluster" zPanelActions>
                  <z-badge status="success">{{ passedChecksCount() }} bestanden</z-badge>
                  <z-badge status="neutral">{{ a.checks.length }} gesamt</z-badge>
                </div>

                <div class="z-stack" style="gap: var(--space-2);">
                  @for (chk of a.checks; track chk.id) {
                    <div
                      class="gh-check-row"
                      [class.gh-check-row--passed]="chk.passed"
                      [class.gh-check-row--failed]="!chk.passed"
                    >
                      <div class="gh-check-main">
                        <div class="z-cluster">
                          <span class="title-sm">{{ chk.title }}</span>
                          <z-badge status="neutral">{{ checkCategoryLabel(chk.category) }}</z-badge>
                        </div>
                        <span class="body-sm z-muted">{{ chk.detail }}</span>
                        @if (chk.filePath) {
                          <span class="caption z-mono z-subtle">{{ chk.filePath }}</span>
                        }
                      </div>

                      <div class="z-cluster">
                        <z-badge status="neutral">+{{ chk.weight }}&nbsp;Pkt.</z-badge>
                        <z-badge [status]="chk.passed ? 'success' : 'warning'" [dot]="true">
                          {{ chk.passed ? 'Bestanden' : 'Fehlt' }}
                        </z-badge>
                      </div>
                    </div>
                  }
                </div>
              </z-panel>
            } @else if (loadingAudit()) {
              <z-panel title="AI-Readiness Audit">
                <p class="body-sm z-muted" style="margin: 0;">Prüfe Repository-Konfiguration…</p>
              </z-panel>
            }
          </div>
        }

        <!-- ================================================================= -->
        <!-- TAB 3: CONTEXT-GUARD & HANDOFF-SYSTEM ("HANDOUT")                  -->
        <!-- ================================================================= -->
        @if (activeTab() === 'handoff') {
          <div class="z-stack">
            <!-- Live Context-Pressure Monitor -->
            <z-panel title="Live Context-Pressure Monitor" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-select size="sm">
                  <select
                    aria-label="Modellfenster für Kontext-Berechnung"
                    [ngModel]="pressureModel()"
                    (ngModelChange)="onPressureModelChange($event)"
                  >
                    <option value="">Aktives Modell-Fenster (Auto)</option>
                    @for (m of allKnownModels(); track m.id) {
                      <option [value]="m.id">{{ m.label }}</option>
                    }
                  </select>
                </z-select>

                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  [loading]="loadingPressure()"
                  (click)="loadPressure()"
                >
                  <z-icon name="refresh" size="sm" />
                  Prüfen
                </button>
              </div>

              @if (pressureError(); as prErr) {
                <z-alert status="danger" title="Kontext-Status konnte nicht geladen werden">
                  {{ prErr }}
                </z-alert>
              } @else if (pressure(); as p) {
                <div class="z-stack">
                  @if (p.recommendHandoff) {
                    <z-alert
                      [status]="pressureAlertStatus(p.level)"
                      title="Handoff empfohlen — starte eine frische, komprimierte Session"
                      icon="warning"
                    >
                      {{ p.message }} Erstelle unten ein kompaktes Handout und setze nahtlos mit frischem Kontext-Fenster fort.
                      <button
                        zBtn="primary"
                        size="sm"
                        type="button"
                        zAlertAction
                        [loading]="creatingHandoff()"
                        (click)="createHandoff('context_threshold')"
                      >
                        Sofort-Handoff erstellen
                      </button>
                    </z-alert>
                  }

                  <z-metrics>
                    <z-metric
                      label="Kontext-Auslastung"
                      [value]="formatPercent(p.percentUsed)"
                      unit="%"
                      [percent]="p.percentUsed"
                      [sub]="pressureLevelLabel(p.level) + ' · ' + formatNumber(p.estimatedTokens) + ' / ' + formatNumber(p.contextWindow) + ' Tokens'"
                    />
                    <z-metric
                      label="Modell-Fenster"
                      [value]="p.model || 'Standard'"
                      [sub]="formatNumber(p.contextWindow) + ' Tokens Kapazität'"
                    />
                    <z-metric
                      label="Aktuelle Jobs"
                      [value]="formatNumber(p.recentJobCount)"
                      [sub]="p.lastHandoffAt ? 'Letztes Handoff: ' + formatTimestamp(p.lastHandoffAt) : 'Noch kein Handoff gespeichert'"
                    />
                  </z-metrics>

                  <div class="z-stack" style="gap: var(--space-1);">
                    <div class="gh-hub-head">
                      <span class="caption z-muted">{{ p.message }}</span>
                      <z-badge [status]="pressureBadgeStatus(p.level)" [dot]="true">
                        {{ pressureLevelLabel(p.level) }} ({{ formatPercent(p.percentUsed) }}&nbsp;%)
                      </z-badge>
                    </div>
                    <div
                      class="gh-progress-track"
                      role="progressbar"
                      aria-label="Kontext-Auslastung in Prozent"
                      aria-valuemin="0"
                      aria-valuemax="100"
                      [attr.aria-valuenow]="clampPercent(p.percentUsed)"
                    >
                      <div
                        class="gh-progress-fill"
                        [class.gh-progress-fill--success]="p.level === 'healthy'"
                        [class.gh-progress-fill--warning]="p.level === 'warning'"
                        [class.gh-progress-fill--danger]="p.level === 'critical'"
                        [style.width.%]="clampPercent(p.percentUsed)"
                      ></div>
                    </div>
                  </div>
                </div>
              } @else {
                <p class="body-sm z-muted" style="margin: 0;">Lade Kontext-Auslastung…</p>
              }
            </z-panel>

            <!-- Neues Handoff / Handout erstellen -->
            <z-panel title="Neues Handoff / Handout erstellen" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-badge status="info">Bereich: {{ activeScopeLabel() }}</z-badge>
              </div>

              <form class="z-stack" (ngSubmit)="createHandoff()">
                <z-field
                  label="Optionaler Titel"
                  for="gh-handoff-title"
                >
                  <input
                    zInput
                    id="gh-handoff-title"
                    name="handoffTitle"
                    [(ngModel)]="handoffTitle"
                    placeholder="z. B. Auth-Refactor abgeschlossen — bereit für Integrationstests"
                  />
                </z-field>

                <div class="ops-grid-equal">
                  <z-field
                    label="Zusammenfassung / aktueller Fokus"
                    for="gh-handoff-summary"
                  >
                    <textarea
                      zInput
                      id="gh-handoff-summary"
                      name="handoffSummary"
                      rows="4"
                      [(ngModel)]="handoffSummary"
                      placeholder="Was wurde erreicht, welche Entscheidungen stehen fest und worauf liegt der aktuelle Fokus?"
                    ></textarea>
                  </z-field>

                  <z-field
                    label="Nächste Schritte (eine Aufgabe pro Zeile)"
                    for="gh-handoff-steps"
                  >
                    <textarea
                      zInput
                      id="gh-handoff-steps"
                      name="handoffNextSteps"
                      rows="4"
                      [(ngModel)]="handoffNextStepsText"
                      placeholder="1. Unit-Tests für Graph-Query ergänzen&#10;2. Frontend-Build prüfen&#10;3. PR erstellen"
                    ></textarea>
                  </z-field>
                </div>

                <div class="z-cluster">
                  <button
                    zBtn="primary"
                    type="submit"
                    [loading]="creatingHandoff()"
                  >
                    <z-icon name="compress" size="sm" />
                    Kontext komprimieren &amp; Handoff speichern
                  </button>
                  @if (handoffTitle || handoffSummary || handoffNextStepsText) {
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="resetHandoffForm()"
                    >
                      Eingaben leeren
                    </button>
                  }
                </div>
              </form>
            </z-panel>

            <!-- Handoff-Historie & 1-Klick Fortsetzen -->
            <z-panel title="Handoff-Historie &amp; 1-Klick Fortsetzen" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-badge status="neutral">{{ handoffs().length }} gespeichert</z-badge>
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  [loading]="loadingHandoffs()"
                  (click)="loadHandoffs()"
                >
                  <z-icon name="refresh" size="sm" />
                  Aktualisieren
                </button>
              </div>

              <div class="z-stack">
                <!-- Quick Provider / Model Choice for Resume -->
                <div class="ops-form-row">
                  <z-field label="Provider für frische Session (optional)" for="gh-resume-provider">
                    <z-select size="sm">
                      <select
                        id="gh-resume-provider"
                        name="resumeProvider"
                        [ngModel]="resumeProvider()"
                        (ngModelChange)="onResumeProviderChange($event)"
                      >
                        <option value="">Standard-Provider ({{ ws.defaultProvider || state.activeProvider() }})</option>
                        @for (prov of availableProviders(); track prov.id) {
                          <option [value]="prov.id">
                            {{ prov.name }}{{ prov.found ? '' : ' (nicht gefunden)' }}
                          </option>
                        }
                      </select>
                    </z-select>
                  </z-field>

                  <z-field label="Modell für frische Session (optional)" for="gh-resume-model">
                    <z-select size="sm">
                      <select
                        id="gh-resume-model"
                        name="resumeModel"
                        [ngModel]="resumeModel()"
                        (ngModelChange)="resumeModel.set($event)"
                      >
                        <option value="">Provider-Standardmodell</option>
                        @for (m of resumeModelOptions(); track m.id) {
                          <option [value]="m.id">{{ m.label }}</option>
                        }
                      </select>
                    </z-select>
                  </z-field>
                </div>

                @if (handoffError(); as hErr) {
                  <z-alert status="danger" title="Handoffs konnten nicht geladen werden">
                    {{ hErr }}
                  </z-alert>
                }

                @if (handoffs().length === 0 && !loadingHandoffs()) {
                  <z-empty-state title="Noch keine Handoffs gespeichert">
                    Speichere oben dein erstes kompaktes Handout, um lange Agent-Sessions sauber und token-sparend fortzusetzen.
                  </z-empty-state>
                } @else {
                  @for (h of handoffs(); track h.id) {
                    <article class="gh-handoff-card">
                      <div class="gh-handoff-head">
                        <div class="z-stack" style="gap: var(--space-1);">
                          <span class="title-sm">{{ h.title || 'Unbenanntes Handoff' }}</span>
                          <span class="caption z-muted">
                            Erstellt: {{ formatTimestamp(h.createdAt) }}
                          </span>
                        </div>

                        <div class="z-cluster">
                          <z-badge [status]="triggerBadgeStatus(h.trigger)">
                            {{ triggerLabel(h.trigger) }}
                          </z-badge>
                          @if (h.branch) {
                            <z-badge status="neutral">{{ h.branch }}</z-badge>
                          }
                          @if (h.layerId) {
                            <z-badge status="info">{{ h.layerId }}</z-badge>
                          }
                          <z-badge status="neutral">
                            {{ formatNumber(h.tokenEstimate) }}&nbsp;Tokens
                          </z-badge>
                          <z-badge status="success" [dot]="true">
                            ~{{ formatNumber(h.savedTokensEstimate) }}&nbsp;Tokens eingespart
                          </z-badge>
                        </div>
                      </div>

                      @if (h.summary) {
                        <p class="body-sm gh-muted-line">{{ h.summary }}</p>
                      }

                      @if (h.changedFiles && h.changedFiles.length > 0) {
                        <div class="z-stack" style="gap: var(--space-1);">
                          <span class="caption z-muted">Geänderte Dateien ({{ h.changedFiles.length }})</span>
                          <div class="gh-chip-list">
                            @for (file of h.changedFiles.slice(0, 12); track file) {
                              <z-badge status="neutral">{{ file }}</z-badge>
                            }
                            @if (h.changedFiles.length > 12) {
                              <z-badge status="neutral">+{{ h.changedFiles.length - 12 }} weitere</z-badge>
                            }
                          </div>
                        </div>
                      }

                      @if (h.nextSteps && h.nextSteps.length > 0) {
                        <div class="z-stack" style="gap: var(--space-1);">
                          <span class="caption z-muted">Nächste Schritte</span>
                          <ul class="gh-steps-list body-sm">
                            @for (step of h.nextSteps; track step) {
                              <li>{{ step }}</li>
                            }
                          </ul>
                        </div>
                      }

                      @if (h.graphHighlights && h.graphHighlights.length > 0) {
                        <div class="z-stack" style="gap: var(--space-1);">
                          <span class="caption z-muted">Graph-Highlights</span>
                          <div class="gh-chip-list">
                            @for (hl of h.graphHighlights.slice(0, 8); track hl) {
                              <z-badge status="info">{{ hl }}</z-badge>
                            }
                          </div>
                        </div>
                      }

                      @if (h.markdown) {
                        <z-disclosure title="Markdown-Vorschau anzeigen" [summary]="formatNumber(h.tokenEstimate) + '\u00a0Tokens'">
                          <div class="z-stack" style="padding-top: var(--space-2);">
                            <div class="z-cluster">
                              <button
                                zBtn="ghost"
                                size="sm"
                                type="button"
                                (click)="copyText(h.markdown, 'Handoff-Markdown')"
                              >
                                <z-icon name="content_copy" size="sm" />
                                Markdown kopieren
                              </button>
                              @if (h.resumePrompt) {
                                <button
                                  zBtn="ghost"
                                  size="sm"
                                  type="button"
                                  (click)="copyText(h.resumePrompt, 'Resume-Prompt')"
                                >
                                  <z-icon name="content_copy" size="sm" />
                                  Resume-Prompt kopieren
                                </button>
                              }
                            </div>
                            <pre class="ops-code-box mono-sm gh-wrap-code">{{ h.markdown }}</pre>
                          </div>
                        </z-disclosure>
                      }

                      <div class="gh-handoff-foot">
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [loading]="deletingHandoffId() === h.id"
                          (click)="deleteHandoff(h)"
                        >
                          <z-icon name="delete_outline" size="sm" />
                          Löschen
                        </button>

                        <button
                          zBtn="primary"
                          size="sm"
                          type="button"
                          [loading]="resumingHandoffId() === h.id"
                          (click)="resumeHandoff(h)"
                        >
                          <z-icon name="play_arrow" size="sm" />
                          Frische Session mit Handoff starten
                        </button>
                      </div>
                    </article>
                  }
                }
              </div>
            </z-panel>
          </div>
        }
      }
    </div>
  `,
})
export class GraphComponent {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);
  readonly state = inject(WorkstationStateService);

  readonly tabOptions = TAB_OPTIONS;
  readonly activeTab = signal<GraphHubTab>('graph');
  readonly selectedLayer = signal<string>('');
  readonly refreshingAll = signal(false);

  // Tab 1: Code Knowledge Graph
  readonly graph = signal<CodeGraphSummary | null>(null);
  readonly loadingGraph = signal(false);
  readonly buildingGraph = signal(false);
  readonly graphError = signal('');

  graphQueryInput = '';
  readonly queryingGraph = signal(false);
  readonly queryResult = signal<GraphQueryResult | null>(null);
  readonly queryError = signal('');

  pathFromInput = '';
  pathToInput = '';
  readonly tracingPath = signal(false);
  readonly pathResult = signal<GraphPathResult | null>(null);
  readonly pathError = signal('');

  readonly selectedNodeId = signal('');
  readonly loadingExplain = signal(false);
  readonly explainedNode = signal<GraphNodeExplain | null>(null);
  readonly explainError = signal('');

  // Tab 2: Optimales AI-Repo-Setup
  readonly audit = signal<RepoAuditResult | null>(null);
  readonly loadingAudit = signal(false);
  readonly auditError = signal('');
  readonly installGitHook = signal(true);
  readonly optimizing = signal(false);
  readonly optimizeResult = signal<RepoOptimizeResult | null>(null);

  // Tab 3: Context-Guard & Handoff-System
  readonly pressureModel = signal('');
  readonly pressure = signal<ContextPressure | null>(null);
  readonly loadingPressure = signal(false);
  readonly pressureError = signal('');

  handoffTitle = '';
  handoffSummary = '';
  handoffNextStepsText = '';
  readonly creatingHandoff = signal(false);
  readonly handoffs = signal<HandoffRecord[]>([]);
  readonly loadingHandoffs = signal(false);
  readonly handoffError = signal('');
  readonly deletingHandoffId = signal('');
  readonly resumingHandoffId = signal('');

  readonly resumeProvider = signal('');
  readonly resumeModel = signal('');

  private lastWorkspaceId = '';
  private loadEpoch = 0;

  private readonly numberFmt = new Intl.NumberFormat('de-DE');
  private readonly decimalFmt = new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 0,
    maximumFractionDigits: 1,
  });

  readonly layers = computed<LayerConfig[]>(() => this.state.selectedWorkspace()?.layers ?? []);

  readonly activeScopeLabel = computed<string>(() => {
    const ws = this.state.selectedWorkspace();
    if (!ws) return '';
    const layerId = this.selectedLayer();
    if (!layerId) return ws.name;
    const match = (ws.layers ?? []).find((l) => l.id === layerId);
    return match ? `${ws.name} / ${match.name}` : `${ws.name} / ${layerId}`;
  });

  readonly headerSubtitle = computed<string>(() => {
    const ws = this.state.selectedWorkspace();
    if (!ws) {
      return 'Architektur-Graph, AI-Repo-Readiness & Context-Guard Handoff-System';
    }
    return `Architektur-Graph, AI-Repo-Setup & Context-Guard Handoffs für ${this.activeScopeLabel()}`;
  });

  readonly languageEntries = computed<{ name: string; count: number }[]>(() => {
    const langs = this.graph()?.languages;
    if (!langs) return [];
    return Object.entries(langs)
      .map(([name, count]) => ({ name, count }))
      .sort((a, b) => b.count - a.count)
      .slice(0, 6);
  });

  readonly passedChecksCount = computed<number>(() => {
    const checks = this.audit()?.checks ?? [];
    return checks.filter((c) => c.passed).length;
  });

  readonly availableProviders = computed<ProviderStatus[]>(() => this.state.providers());

  readonly allKnownModels = computed<ModelOption[]>(() => {
    const seen = new Set<string>();
    const result: ModelOption[] = [];
    for (const p of this.state.providers()) {
      for (const m of p.models ?? []) {
        if (!seen.has(m.id)) {
          seen.add(m.id);
          result.push(m);
        }
      }
    }
    return result;
  });

  readonly resumeModelOptions = computed<ModelOption[]>(() => {
    const selectedProv =
      this.resumeProvider() ||
      this.state.selectedWorkspace()?.defaultProvider ||
      this.state.activeProvider();
    const match = this.state.providers().find((p) => p.id === selectedProv);
    return match?.models ?? this.allKnownModels();
  });

  readonly svgGraph = computed<SvgGraphModel>(() => this.computeSvgGraph(this.graph()));

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const wsId = ws?.id ?? '';
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;

      untracked(() => {
        this.selectedLayer.set('');
        this.resetGraphSubViews();
        this.optimizeResult.set(null);
        this.pressureModel.set('');
        this.resumeProvider.set('');
        this.resumeModel.set('');
        this.resetHandoffForm();

        if (!ws) {
          this.graph.set(null);
          this.audit.set(null);
          this.pressure.set(null);
          this.handoffs.set([]);
          return;
        }
        void this.refreshActiveWorkspace();
      });
    });
  }

  onSegmentChange(value: string): void {
    if (value === 'graph' || value === 'optimizer' || value === 'handoff') {
      this.setActiveTab(value);
    }
  }

  setActiveTab(tab: GraphHubTab): void {
    this.activeTab.set(tab);
  }

  onLayerChange(layerId: string): void {
    this.selectedLayer.set(layerId);
    this.resetGraphSubViews();
    this.optimizeResult.set(null);
    void Promise.all([this.loadGraph(), this.loadAudit()]);
  }

  onPressureModelChange(model: string): void {
    this.pressureModel.set(model);
    void this.loadPressure();
  }

  onResumeProviderChange(providerId: string): void {
    this.resumeProvider.set(providerId);
    this.resumeModel.set('');
  }

  async refreshActiveWorkspace(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.refreshingAll.set(true);
    try {
      await Promise.all([
        this.loadGraph(),
        this.loadAudit(),
        this.loadPressure(),
        this.loadHandoffs(),
      ]);
    } finally {
      this.refreshingAll.set(false);
    }
  }

  // --- Tab 1: Graph Loading, Building, Query, Path, Explain ---

  async loadGraph(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const epoch = ++this.loadEpoch;
    const layer = this.selectedLayer();

    this.loadingGraph.set(true);
    this.graphError.set('');
    try {
      const res = await this.api.getCodeGraph(ws.id, layer);
      if (epoch !== this.loadEpoch) return;
      this.graph.set(res && res.nodeCount > 0 ? res : res ?? null);
    } catch (err: unknown) {
      if (epoch !== this.loadEpoch) return;
      if (this.isNotFoundError(err)) {
        this.graph.set(null);
      } else {
        this.graph.set(null);
        this.graphError.set(this.extractError(err, 'Graph konnte nicht geladen werden.'));
      }
    } finally {
      if (epoch === this.loadEpoch) {
        this.loadingGraph.set(false);
      }
    }
  }

  async buildGraph(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const layer = this.selectedLayer();

    this.buildingGraph.set(true);
    this.graphError.set('');
    try {
      const res = await this.api.buildCodeGraph(ws.id, layer);
      this.graph.set(res);
      this.resetGraphSubViews();
      this.toast.success(
        `Knowledge Graph gebaut (${this.formatNumber(res.nodeCount)} Knoten, ${this.formatNumber(res.edgeCount)} Kanten)`,
      );
      void this.loadAudit();
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Knowledge Graph konnte nicht gebaut werden.');
      this.graphError.set(msg);
      this.toast.error(msg);
    } finally {
      this.buildingGraph.set(false);
    }
  }

  async runGraphQuery(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const q = this.graphQueryInput.trim();
    if (!ws) return;
    if (!q) {
      this.toast.warning('Bitte einen Suchbegriff für die Graph-Abfrage eingeben.');
      return;
    }

    this.queryingGraph.set(true);
    this.queryError.set('');
    try {
      const res = await this.api.queryCodeGraph(ws.id, q, this.selectedLayer());
      this.queryResult.set(res);
    } catch (err: unknown) {
      this.queryError.set(this.extractError(err, 'Graph-Abfrage fehlgeschlagen.'));
    } finally {
      this.queryingGraph.set(false);
    }
  }

  async runPathTrace(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const from = this.pathFromInput.trim();
    const to = this.pathToInput.trim();
    if (!ws) return;
    if (!from || !to) {
      this.toast.warning('Bitte sowohl Start-Knoten als auch Ziel-Knoten angeben.');
      return;
    }

    this.tracingPath.set(true);
    this.pathError.set('');
    try {
      const res = await this.api.traceCodeGraphPath(ws.id, from, to, this.selectedLayer());
      this.pathResult.set(res);
    } catch (err: unknown) {
      this.pathError.set(this.extractError(err, 'Pfad-Verfolgung fehlgeschlagen.'));
    } finally {
      this.tracingPath.set(false);
    }
  }

  swapPathEndpoints(): void {
    const prevFrom = this.pathFromInput;
    this.pathFromInput = this.pathToInput;
    this.pathToInput = prevFrom;
  }

  setPathFromNode(nodeId: string): void {
    this.pathFromInput = nodeId;
    this.toast.info(`Pfad-Start auf „${this.shortNodeId(nodeId)}“ gesetzt`);
  }

  setPathToNode(nodeId: string): void {
    this.pathToInput = nodeId;
    this.toast.info(`Pfad-Ziel auf „${this.shortNodeId(nodeId)}“ gesetzt`);
  }

  async explainNode(nodeId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !nodeId) return;

    this.selectedNodeId.set(nodeId);
    this.loadingExplain.set(true);
    this.explainError.set('');
    try {
      const res = await this.api.explainCodeGraphNode(ws.id, nodeId, this.selectedLayer());
      this.explainedNode.set(res);
    } catch (err: unknown) {
      this.explainedNode.set(null);
      this.explainError.set(this.extractError(err, 'Knoten-Details konnten nicht geladen werden.'));
    } finally {
      this.loadingExplain.set(false);
    }
  }

  closeInspector(): void {
    this.selectedNodeId.set('');
    this.explainedNode.set(null);
    this.explainError.set('');
  }

  // --- Tab 2: Repo Audit & 1-Click Optimizer ---

  async loadAudit(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingAudit.set(true);
    this.auditError.set('');
    try {
      const res = await this.api.auditRepoReadiness(ws.id, this.selectedLayer());
      this.audit.set(res);
    } catch (err: unknown) {
      this.auditError.set(this.extractError(err, 'AI-Readiness Audit konnte nicht geladen werden.'));
    } finally {
      this.loadingAudit.set(false);
    }
  }

  async runOptimizeRepo(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.optimizing.set(true);
    this.auditError.set('');
    try {
      const res = await this.api.optimizeRepo(ws.id, {
        layer: this.selectedLayer() || undefined,
        installGitHook: this.installGitHook(),
        rebuildGraph: true,
      });
      this.optimizeResult.set(res);
      if (res.audit) {
        this.audit.set(res.audit);
      }
      if (res.graph) {
        this.graph.set(res.graph);
      }
      this.toast.success(
        `Repository optimiert · AI-Readiness: ${res.audit.score} % (Note ${res.audit.grade})`,
      );
      this.activeTab.set('optimizer');
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Repository-Optimierung fehlgeschlagen.');
      this.auditError.set(msg);
      this.toast.error(msg);
    } finally {
      this.optimizing.set(false);
    }
  }

  // --- Tab 3: Context-Guard & Handoff-System ---

  async loadPressure(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingPressure.set(true);
    this.pressureError.set('');
    try {
      const res = await this.api.getContextPressure(ws.id, this.pressureModel());
      this.pressure.set(res);
    } catch (err: unknown) {
      this.pressureError.set(this.extractError(err, 'Kontext-Auslastung konnte nicht geladen werden.'));
    } finally {
      this.loadingPressure.set(false);
    }
  }

  async loadHandoffs(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingHandoffs.set(true);
    this.handoffError.set('');
    try {
      const res = await this.api.listHandoffs(ws.id);
      this.handoffs.set(res.handoffs ?? []);
    } catch (err: unknown) {
      this.handoffError.set(this.extractError(err, 'Handoffs konnten nicht geladen werden.'));
    } finally {
      this.loadingHandoffs.set(false);
    }
  }

  jumpOrCreateHandoff(): void {
    if (this.activeTab() !== 'handoff') {
      this.activeTab.set('handoff');
      return;
    }
    void this.createHandoff();
  }

  async createHandoff(
    explicitTrigger?: 'manual' | 'context_threshold' | 'pipeline_checkpoint',
  ): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const nextSteps = this.handoffNextStepsText
      .split('\n')
      .map((line) => line.replace(/^[-*\d.)\s]+/, '').trim())
      .filter((line) => line.length > 0);

    const trigger =
      explicitTrigger ?? (this.pressure()?.recommendHandoff ? 'context_threshold' : 'manual');

    this.creatingHandoff.set(true);
    this.handoffError.set('');
    try {
      const res = await this.api.createHandoff(ws.id, {
        layerId: this.selectedLayer() || undefined,
        title: this.handoffTitle.trim() || undefined,
        summary: this.handoffSummary.trim() || undefined,
        nextSteps: nextSteps.length > 0 ? nextSteps : undefined,
        trigger,
      });
      this.handoffs.update((list) => [res.handoff, ...list.filter((item) => item.id !== res.handoff.id)]);
      this.resetHandoffForm();
      this.toast.success(
        `Handoff gespeichert (~${this.formatNumber(res.handoff.savedTokensEstimate)} Tokens eingespart)`,
      );
      void this.loadPressure();
      void this.loadAudit();
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Handoff konnte nicht erstellt werden.');
      this.handoffError.set(msg);
      this.toast.error(msg);
    } finally {
      this.creatingHandoff.set(false);
    }
  }

  async deleteHandoff(handoff: HandoffRecord): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.deletingHandoffId.set(handoff.id);
    try {
      await this.api.deleteHandoff(ws.id, handoff.id);
      this.handoffs.update((list) => list.filter((item) => item.id !== handoff.id));
      this.toast.success('Handoff gelöscht');
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Handoff konnte nicht gelöscht werden.'));
    } finally {
      this.deletingHandoffId.set('');
    }
  }

  async resumeHandoff(handoff: HandoffRecord): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.resumingHandoffId.set(handoff.id);
    try {
      const res = await this.api.resumeFromHandoff(ws.id, handoff.id, {
        provider: this.resumeProvider() || undefined,
        model: this.resumeModel() || undefined,
        layerId: handoff.layerId || this.selectedLayer() || undefined,
      });
      this.toast.success(
        `Frische Session mit Handoff „${res.handoff.title || handoff.title}“ gestartet`,
      );
      void this.state.refreshWorkspaces();
      void this.loadPressure();
      await this.router.navigateByUrl('/mission-control');
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Session konnte nicht aus dem Handoff gestartet werden.'));
    } finally {
      this.resumingHandoffId.set('');
    }
  }

  resetHandoffForm(): void {
    this.handoffTitle = '';
    this.handoffSummary = '';
    this.handoffNextStepsText = '';
  }

  async copyText(text: string, label: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(text);
      this.toast.success(`${label} in die Zwischenablage kopiert`);
    } catch {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  // --- Visual Layout for Interactive SVG Cluster / Radial Hub Map ---

  private computeSvgGraph(summary: CodeGraphSummary | null): SvgGraphModel {
    if (!summary || !summary.nodes || summary.nodes.length === 0) {
      return { clusters: [], nodes: [], edges: [], legendSubsystems: [] };
    }

    const MAX_VISIBLE = 24;
    const godIds = new Set((summary.godNodes ?? []).map((n) => n.id));
    const chosenMap = new Map<string, GraphNode>();

    for (const gn of summary.godNodes ?? []) {
      if (chosenMap.size < MAX_VISIBLE) {
        chosenMap.set(gn.id, gn);
      }
    }

    const sortedByDegree = [...summary.nodes].sort((a, b) => b.degree - a.degree);
    for (const node of sortedByDegree) {
      if (chosenMap.size >= MAX_VISIBLE) break;
      if (!chosenMap.has(node.id)) {
        chosenMap.set(node.id, node);
      }
    }

    const chosen = Array.from(chosenMap.values());
    const bySubsystem = new Map<string, GraphNode[]>();
    for (const node of chosen) {
      const sub = node.subsystem || 'core';
      const bucket = bySubsystem.get(sub) ?? [];
      bucket.push(node);
      bySubsystem.set(sub, bucket);
    }

    const subsystemEntries = Array.from(bySubsystem.entries()).sort(
      (a, b) => b[1].length - a[1].length,
    );

    const subsystemColorMap = new Map<string, string>();
    const legendSubsystems: { name: string; colorVar: string }[] = [];
    subsystemEntries.forEach(([name], idx) => {
      const colorVar = SUBSYSTEM_COLORS[idx % SUBSYSTEM_COLORS.length];
      subsystemColorMap.set(name, colorVar);
      legendSubsystems.push({ name, colorVar });
    });

    const maxDegree = Math.max(1, ...chosen.map((n) => n.degree));
    const centerX = SVG_WIDTH / 2;
    const centerY = SVG_HEIGHT / 2;

    const clusters: SvgClusterHalo[] = [];
    const positionedNodes: SvgGraphNode[] = [];
    const posById = new Map<string, { x: number; y: number }>();

    if (subsystemEntries.length === 1) {
      const [subName, members] = subsystemEntries[0];
      const colorVar = subsystemColorMap.get(subName) ?? SUBSYSTEM_COLORS[0];
      const sortedMembers = [...members].sort((a, b) => b.degree - a.degree);

      clusters.push({
        name: subName,
        cx: centerX,
        cy: centerY,
        r: 145,
        labelX: centerX,
        labelY: 26,
        colorVar,
        count: sortedMembers.length,
      });

      sortedMembers.forEach((node, idx) => {
        let x = centerX;
        let y = centerY;
        if (idx > 0) {
          const ringIndex = idx <= 8 ? 0 : 1;
          const ringTotal = ringIndex === 0 ? Math.min(8, sortedMembers.length - 1) : sortedMembers.length - 9;
          const posInRing = ringIndex === 0 ? idx - 1 : idx - 9;
          const angle = (2 * Math.PI * posInRing) / Math.max(1, ringTotal) - Math.PI / 2;
          const rx = ringIndex === 0 ? 140 : 270;
          const ry = ringIndex === 0 ? 78 : 132;
          x = this.clamp(centerX + rx * Math.cos(angle), 58, SVG_WIDTH - 58);
          y = this.clamp(centerY + ry * Math.sin(angle), 42, SVG_HEIGHT - 38);
        }
        const r = this.nodeRadius(node.degree, maxDegree, godIds.has(node.id));
        posById.set(node.id, { x, y });
        positionedNodes.push({
          node,
          x,
          y,
          r,
          shortLabel: this.truncateLabel(node.label, 18),
          colorVar,
          isGodNode: godIds.has(node.id),
        });
      });
    } else {
      const clusterCount = subsystemEntries.length;
      const orbitRx = clusterCount <= 3 ? 235 : 275;
      const orbitRy = clusterCount <= 3 ? 96 : 112;

      subsystemEntries.forEach(([subName, members], cIdx) => {
        const colorVar = subsystemColorMap.get(subName) ?? SUBSYSTEM_COLORS[0];
        const cAngle = (2 * Math.PI * cIdx) / clusterCount - Math.PI / 2;
        const cx = this.clamp(centerX + orbitRx * Math.cos(cAngle), 110, SVG_WIDTH - 110);
        const cy = this.clamp(centerY + orbitRy * Math.sin(cAngle), 74, SVG_HEIGHT - 74);
        const sortedMembers = [...members].sort((a, b) => b.degree - a.degree);
        const haloR = sortedMembers.length <= 2 ? 52 : sortedMembers.length <= 5 ? 68 : 82;

        clusters.push({
          name: subName,
          cx,
          cy,
          r: haloR,
          labelX: cx,
          labelY: this.clamp(cy - haloR - 6, 18, SVG_HEIGHT - 12),
          colorVar,
          count: sortedMembers.length,
        });

        sortedMembers.forEach((node, mIdx) => {
          let x = cx;
          let y = cy;
          if (sortedMembers.length > 1) {
            if (mIdx === 0 && sortedMembers.length >= 4) {
              x = cx;
              y = cy;
            } else {
              const ringCount = sortedMembers.length >= 4 ? sortedMembers.length - 1 : sortedMembers.length;
              const ringIdx = sortedMembers.length >= 4 ? mIdx - 1 : mIdx;
              const mAngle = (2 * Math.PI * ringIdx) / Math.max(1, ringCount) + cAngle;
              const dist = Math.min(haloR - 18, sortedMembers.length <= 2 ? 26 : 44);
              x = this.clamp(cx + dist * Math.cos(mAngle), 56, SVG_WIDTH - 56);
              y = this.clamp(cy + dist * Math.sin(mAngle), 38, SVG_HEIGHT - 36);
            }
          }
          const r = this.nodeRadius(node.degree, maxDegree, godIds.has(node.id));
          posById.set(node.id, { x, y });
          positionedNodes.push({
            node,
            x,
            y,
            r,
            shortLabel: this.truncateLabel(node.label, 16),
            colorVar,
            isGodNode: godIds.has(node.id),
          });
        });
      });
    }

    const svgEdges: SvgGraphEdge[] = [];
    const seenEdges = new Set<string>();
    for (const edge of summary.edges ?? []) {
      const fromPos = posById.get(edge.from);
      const toPos = posById.get(edge.to);
      if (!fromPos || !toPos || edge.from === edge.to) continue;
      const key = `${edge.from}->${edge.to}:${edge.relation}`;
      if (seenEdges.has(key)) continue;
      seenEdges.add(key);

      const midX = (fromPos.x + toPos.x) / 2;
      const midY = (fromPos.y + toPos.y) / 2;
      const ctrlX = midX + (centerX - midX) * 0.16;
      const ctrlY = midY + (centerY - midY) * 0.16;
      const pathD = `M ${fromPos.x.toFixed(1)} ${fromPos.y.toFixed(1)} Q ${ctrlX.toFixed(1)} ${ctrlY.toFixed(1)} ${toPos.x.toFixed(1)} ${toPos.y.toFixed(1)}`;

      svgEdges.push({
        key,
        from: edge.from,
        to: edge.to,
        relation: edge.relation,
        confidence: edge.confidence,
        pathD,
      });
      if (svgEdges.length >= 90) break;
    }

    return {
      clusters,
      nodes: positionedNodes,
      edges: svgEdges,
      legendSubsystems,
    };
  }

  // --- Formatting & Status Helpers ---

  readinessBadgeStatus(score: number): ZBadgeStatus {
    if (score >= 80) return 'success';
    if (score >= 60) return 'info';
    if (score >= 40) return 'warning';
    return 'danger';
  }

  pressureBadgeStatus(level: ContextPressure['level']): ZBadgeStatus {
    if (level === 'healthy') return 'success';
    if (level === 'warning') return 'warning';
    return 'danger';
  }

  pressureAlertStatus(level: ContextPressure['level']): ZAlertStatus {
    return level === 'critical' ? 'danger' : 'warning';
  }

  pressureLevelLabel(level: ContextPressure['level']): string {
    if (level === 'healthy') return 'Gesund';
    if (level === 'warning') return 'Erhöht';
    return 'Kritisch';
  }

  confidenceBadgeStatus(conf: GraphEdge['confidence']): ZBadgeStatus {
    return conf === 'EXTRACTED' ? 'success' : 'warning';
  }

  checkCategoryLabel(cat: RepoReadinessCheck['category']): string {
    switch (cat) {
      case 'graph':
        return 'Knowledge Graph';
      case 'handoff':
        return 'Handoff-System';
      case 'ignore':
        return '.agentsignore';
      case 'contracts':
        return 'Contracts & Map';
      case 'hooks':
        return 'Git Hook';
      default:
        return cat;
    }
  }

  triggerBadgeStatus(trigger: HandoffRecord['trigger']): ZBadgeStatus {
    if (trigger === 'context_threshold') return 'warning';
    if (trigger === 'pipeline_checkpoint') return 'info';
    return 'neutral';
  }

  triggerLabel(trigger: HandoffRecord['trigger']): string {
    if (trigger === 'context_threshold') return 'Kontext-Limit';
    if (trigger === 'pipeline_checkpoint') return 'Pipeline-Checkpoint';
    return 'Manuell';
  }

  edgeKey(edge: GraphEdge, idx: number): string {
    return `${edge.from}-${edge.to}-${edge.relation}-${idx}`;
  }

  shortNodeId(id: string): string {
    const parts = id.split('/');
    return parts.length > 2 ? `…/${parts.slice(-2).join('/')}` : id;
  }

  formatNumber(value: number | undefined | null): string {
    if (value === undefined || value === null || Number.isNaN(value)) return '0';
    return this.numberFmt.format(Math.round(value));
  }

  formatPercent(value: number | undefined | null): string {
    if (value === undefined || value === null || Number.isNaN(value)) return '0';
    return this.decimalFmt.format(value);
  }

  formatHours(hours: number): string {
    if (hours < 1) {
      const mins = Math.max(1, Math.round(hours * 60));
      return `${mins}\u00a0Min.`;
    }
    return `${this.decimalFmt.format(hours)}\u00a0Std.`;
  }

  formatTimestamp(iso?: string): string {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return d.toLocaleString('de-DE', {
      day: '2-digit',
      month: '2-digit',
      year: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    });
  }

  clampPercent(value: number): number {
    return Math.max(0, Math.min(100, Number.isFinite(value) ? value : 0));
  }

  private resetGraphSubViews(): void {
    this.queryResult.set(null);
    this.queryError.set('');
    this.pathResult.set(null);
    this.pathError.set('');
    this.selectedNodeId.set('');
    this.explainedNode.set(null);
    this.explainError.set('');
  }

  private nodeRadius(degree: number, maxDegree: number, isGodNode: boolean): number {
    const ratio = Math.min(1, degree / Math.max(1, maxDegree));
    const base = 7 + ratio * 9;
    return Math.round(isGodNode ? Math.max(base, 12) : base);
  }

  private truncateLabel(label: string, maxLen: number): string {
    const cleaned = label.split('/').pop() || label;
    if (cleaned.length <= maxLen) return cleaned;
    return `${cleaned.slice(0, maxLen - 1)}…`;
  }

  private clamp(val: number, min: number, max: number): number {
    return Math.max(min, Math.min(max, val));
  }

  private isNotFoundError(err: unknown): boolean {
    if (typeof err === 'object' && err !== null && 'status' in err) {
      return (err as { status?: number }).status === 404;
    }
    return false;
  }

  private extractError(err: unknown, fallback: string): string {
    if (typeof err === 'object' && err !== null) {
      const e = err as { error?: { error?: string; message?: string } | string; message?: string };
      if (typeof e.error === 'string' && e.error.trim()) return e.error.trim();
      if (typeof e.error === 'object' && e.error !== null) {
        if (typeof e.error.error === 'string' && e.error.error.trim()) return e.error.error.trim();
        if (typeof e.error.message === 'string' && e.error.message.trim()) return e.error.message.trim();
      }
      if (typeof e.message === 'string' && e.message.trim()) return e.message.trim();
    }
    return fallback;
  }
}
