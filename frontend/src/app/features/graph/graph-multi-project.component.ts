import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZCheckbox,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { WorkstationStateService } from '../../core/stream.service';
import {
  CodeGraphSummary,
  GraphEdge,
  GraphImpactReport,
  GraphNode,
  ImpactedNode,
  Workspace,
} from '../../core/models';
import {
  GraphIntelApiService,
  MultiProjectCrossLink,
  MultiProjectGraphSummary,
  ProjectDependencyLink,
} from '../../core/graph-intel-api.service';
import { GraphCanvasComponent } from './graph-canvas.component';
import { GraphApiConnectionsComponent } from './graph-api-connections.component';

type MultiEdgeFilter = 'all' | 'CALLS_API' | 'IMPORTS' | 'SHARES_CONTRACT' | 'CALLS';

interface EdgeFilterChip {
  readonly value: MultiEdgeFilter;
  readonly label: string;
}

interface ImpactProjectGroup {
  layerId: string;
  layerName: string;
  isSeedProject: boolean;
  items: ImpactedNode[];
}

const EDGE_FILTER_CHIPS: readonly EdgeFilterChip[] = [
  { value: 'all', label: 'Alle Relationen' },
  { value: 'CALLS_API', label: 'CALLS_API (Routen)' },
  { value: 'IMPORTS', label: 'IMPORTS (Pakete)' },
  { value: 'SHARES_CONTRACT', label: 'SHARES_CONTRACT' },
  { value: 'CALLS', label: 'CALLS' },
];

const IMPACT_DEPTH_OPTIONS: readonly number[] = [1, 2, 3, 4, 5, 6];

@Component({
  selector: 'app-graph-multi-project',
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZCheckbox,
    ZField,
    ZInput,
    ZSelect,
    ZAlert,
    ZEmptyState,
    ZMetrics,
    ZMetric,
    ZIcon,
    ZTableContainer,
    ZTable,
    GraphCanvasComponent,
    GraphApiConnectionsComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gmp-shell {
      display: grid;
      gap: var(--space-4);
      min-width: 0;
    }

    .gmp-row-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .gmp-muted-p {
      margin: 0;
      color: var(--text-muted);
      word-break: break-word;
    }

    .gmp-ws-grid {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-2);
    }

    .gmp-ws-chip {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      color: var(--text);
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .gmp-ws-chip:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .gmp-ws-chip--selected {
      background: var(--accent-subtle);
      border-color: var(--accent);
      color: var(--accent-text);
      font-weight: 600;
    }

    .gmp-ws-check {
      width: 16px;
      height: 16px;
      border-radius: var(--radius-sm);
      border: 1px solid var(--border-control);
      display: inline-flex;
      align-items: center;
      justify-content: center;
      font-size: 11px;
      background: var(--bg);
      color: var(--on-accent);
      flex-shrink: 0;
    }

    .gmp-ws-chip--selected .gmp-ws-check {
      background: var(--accent);
      border-color: var(--accent);
    }

    .gmp-layer-strip {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
    }

    .gmp-layer-card {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--info);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .gmp-matrix-table th,
    .gmp-matrix-table td {
      text-align: center;
      vertical-align: middle;
    }

    .gmp-matrix-table th:first-child,
    .gmp-matrix-table td:first-child {
      text-align: left;
    }

    .gmp-matrix-cell-btn {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      min-width: 44px;
      padding: 4px 10px;
      border-radius: var(--radius-sm);
      border: 1px solid var(--border);
      background: var(--surface-raised);
      color: var(--text);
      font-family: var(--font-mono);
      font-weight: 600;
      cursor: pointer;
      transition: background-color 110ms ease, border-color 110ms ease;
    }

    .gmp-matrix-cell-btn:hover {
      border-color: var(--accent);
      background: var(--accent-subtle);
    }

    .gmp-matrix-cell-btn--warm {
      background: var(--info-subtle);
      border-color: var(--info);
      color: var(--info);
    }

    .gmp-matrix-cell-btn--hot {
      background: var(--accent-subtle);
      border-color: var(--accent);
      color: var(--accent-text);
    }

    .gmp-matrix-cards {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 900px) {
      .gmp-matrix-cards {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .gmp-rel-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-md);
      align-content: start;
      min-width: 0;
    }

    .gmp-rel-card--expanded {
      border-color: var(--accent);
    }

    .gmp-chip-list {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .gmp-filter-chip {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      padding: var(--space-1) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-full);
      color: var(--text);
      cursor: pointer;
      transition: background-color 110ms ease, border-color 110ms ease;
    }

    .gmp-filter-chip:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .gmp-filter-chip--active {
      background: var(--accent-subtle);
      border-color: var(--accent);
      color: var(--accent-text);
      font-weight: 600;
    }

    .gmp-endpoint-pill {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      padding: 3px 8px;
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text);
      font-family: var(--font-mono);
      font-size: 11px;
      cursor: pointer;
      max-width: 100%;
      word-break: break-all;
      transition: border-color 110ms ease, background-color 110ms ease;
    }

    .gmp-endpoint-pill:hover {
      border-color: var(--accent);
      background: var(--accent-subtle);
    }

    .gmp-link-list {
      display: grid;
      gap: var(--space-1);
      max-height: 220px;
      overflow-y: auto;
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .gmp-link-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-1) var(--space-2);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .gmp-canvas-controls {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .gmp-selected-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--accent-subtle);
      border: 1px solid var(--accent);
      border-radius: var(--radius-sm);
    }

    .gmp-impact-form {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 820px) {
      .gmp-impact-form {
        grid-template-columns: minmax(0, 1fr) 150px auto;
      }
    }

    .gmp-impact-groups {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 900px) {
      .gmp-impact-groups {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .gmp-impact-group-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--warning);
      border-radius: var(--radius-md);
      align-content: start;
      min-width: 0;
    }

    .gmp-impact-group-card--seed {
      border-left-color: var(--danger);
    }

    .gmp-impact-group-card--ripple {
      border-left-color: var(--accent);
    }

    .gmp-impact-node-list {
      display: grid;
      gap: var(--space-1);
      max-height: 260px;
      overflow-y: auto;
    }

    .gmp-impact-node-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-1) var(--space-2);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .gmp-cmd-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .gmp-break {
      word-break: break-word;
    }
  `,
  template: `
    <div class="gmp-shell">
      <!-- 1. Workspace / Project Picker -->
      <z-panel title="Multi-Projekt-Auswahl &amp; Cross-Repo Föderation" headingLevel="2">
        <div class="z-cluster" zPanelActions>
          <z-badge status="info">
            {{ selectedWorkspaceIds().length }} / {{ workspaces().length }} Workspaces gewählt
          </z-badge>
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [disabled]="workspaces().length === 0 || loadingGraph()"
            (click)="connectAllWorkspaces()"
          >
            <z-icon name="select_all" size="sm" />
            Alle Workspaces verbinden
          </button>
          @if (activeWorkspace()) {
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              [disabled]="loadingGraph()"
              (click)="loadActiveSolutionLayers()"
            >
              <z-icon name="layers" size="sm" />
              Aktive Solution-Layer ({{ activeSolutionLayerCount() }})
            </button>
          }
          <button
            zBtn="primary"
            size="sm"
            type="button"
            [loading]="loadingGraph()"
            [disabled]="selectedWorkspaceIds().length === 0"
            (click)="analyzeSelectedWorkspaces()"
          >
            <z-icon name="hub" size="sm" />
            Multi-Projekt-Graph analysieren
          </button>
        </div>

        <div class="z-stack">
          @if (workspaces().length === 0) {
            <z-empty-state title="Keine Workspaces registriert">
              Füge zuerst mindestens ein Projekt hinzu, um Multi-Projekt-Graphen und Cross-Repo-Abhängigkeiten zu analysieren.
            </z-empty-state>
          } @else {
            <span class="caption z-muted">
              Wähle beliebige Projekte oder Repos aus, um ihre Code Knowledge Graphen zu vereinigen, Cross-Repo-API-Verbindungen, Paket-Imports und gemeinsame Contracts aufzudecken und projektübergreifenden Blast-Radius zu simulieren.
            </span>

            <div class="gmp-ws-grid" role="group" aria-label="Workspaces für Multi-Projekt-Graph">
              @for (ws of workspaces(); track ws.id) {
                <button
                  type="button"
                  class="gmp-ws-chip body-sm"
                  [class.gmp-ws-chip--selected]="isWorkspaceSelected(ws.id)"
                  [attr.aria-pressed]="isWorkspaceSelected(ws.id)"
                  (click)="toggleWorkspace(ws.id)"
                >
                  <span class="gmp-ws-check" aria-hidden="true">
                    {{ isWorkspaceSelected(ws.id) ? '✓' : '' }}
                  </span>
                  <span>{{ ws.name }}</span>
                  @if (ws.group) {
                    <z-badge status="neutral">{{ ws.group }}</z-badge>
                  }
                  @if ((ws.layers ?? []).length > 0) {
                    <z-badge status="info">{{ (ws.layers ?? []).length }} Layer</z-badge>
                  }
                </button>
              }
            </div>
          }

          @if (graphError(); as err) {
            <z-alert status="danger" title="Multi-Projekt-Graph konnte nicht erstellt werden" icon="error">
              {{ err }}
            </z-alert>
          }
        </div>
      </z-panel>

      @if (loadingGraph() && !multiGraph()) {
        <z-panel title="Multi-Projekt-Graph wird aufgebaut…" headingLevel="2">
          <p class="body-sm gmp-muted-p">
            Lade und vereinige Graphen, berechne einheitlichen PageRank, Architektur-Metriken, Projekt-Matrix und Cross-Projekt-API-Verbindungen…
          </p>
        </z-panel>
      } @else if (multiGraph(); as fed) {
        <!-- 2. Unified KPI Strip -->
        <z-panel [title]="'Unified Multi-Projekt-Übersicht — ' + fed.workspaceName" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            @if (unifiedHealth(); as h) {
              <z-badge [status]="healthBadgeStatus(h.score)" [dot]="true">
                Unified Health: {{ h.score }}/100 (Note {{ h.grade }})
              </z-badge>
            }
            @if (fed.apiConnections?.summary; as apiSum) {
              <z-badge [status]="gradeBadgeStatus(apiSum.healthGrade)" [dot]="true">
                API-Coverage: {{ formatInt(apiSum.coveragePercent) }}&nbsp;% (Note {{ apiSum.healthGrade }})
              </z-badge>
            }
            <span class="caption z-muted">Stand: {{ formatTimestamp(fed.generatedAt) }}</span>
          </div>

          <div class="z-stack">
            <z-metrics>
              <z-metric
                label="Projekte / Layer"
                [value]="formatInt(fed.layerCount)"
                [sub]="formatInt(fed.totalFiles) + ' Dateien gesamt'"
              />
              <z-metric
                label="Knoten gesamt"
                [value]="formatInt(fed.totalNodes)"
                sub="Namespaced Unified Graph"
              />
              <z-metric
                label="Kanten gesamt"
                [value]="formatInt(fed.totalEdges)"
                sub="Intra- &amp; Cross-Projekt"
              />
              <z-metric
                label="Cross-Project-Links"
                [value]="formatInt((fed.crossLayerLinks ?? []).length)"
                [sub]="crossLinkBreakdownLabel()"
              />
              <z-metric
                label="Unified Health"
                [value]="unifiedHealth() ? unifiedHealth()!.grade + ' (' + formatInt(unifiedHealth()!.score) + ')' : '—'"
                [percent]="unifiedHealth() ? clampPercent(unifiedHealth()!.score) : undefined"
                [sub]="unifiedCycleLabel()"
              />
              <z-metric
                label="API-Coverage"
                [value]="fed.apiConnections ? formatInt(fed.apiConnections.summary.coveragePercent) : '—'"
                [unit]="fed.apiConnections ? '%' : ''"
                [percent]="fed.apiConnections ? clampPercent(fed.apiConnections.summary.coveragePercent) : null"
                [sub]="apiSummarySubLabel()"
              />
            </z-metrics>

            <!-- Included Layers / Projects Overview -->
            @if (layerGraphs().length > 0) {
              <div class="gmp-layer-strip">
                @for (lg of layerGraphs(); track lg.layerId || lg.rootPath) {
                  <article class="gmp-layer-card">
                    <div class="gmp-row-head">
                      <span class="title-sm gmp-break">{{ lg.layerName || lg.layerId }}</span>
                      @if (lg.analytics) {
                        <z-badge [status]="healthBadgeStatus(lg.analytics.healthScore)">
                          {{ lg.analytics.healthGrade }} · {{ lg.analytics.healthScore }}
                        </z-badge>
                      }
                    </div>
                    <span class="caption z-mono z-muted">{{ lg.layerId || 'root' }}</span>
                    <div class="z-cluster caption z-muted">
                      <span>{{ formatInt(lg.fileCount) }} Dateien</span>
                      <span>·</span>
                      <span>{{ formatInt(lg.nodeCount) }} Knoten</span>
                      <span>·</span>
                      <span>{{ formatInt(lg.edgeCount) }} Kanten</span>
                    </div>
                  </article>
                }
              </div>
            }
          </div>
        </z-panel>

        <!-- 3. Interactive Project Dependency Matrix -->
        <z-panel title="Projekt-Abhängigkeits-Matrix (Cross-Repo Links)" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            <z-badge status="info">
              {{ formatInt(projectMatrix().length) }} gerichtete Projekt-Beziehungen
            </z-badge>
            <z-badge status="neutral">
              {{ formatInt((fed.crossLayerLinks ?? []).length) }} Brücken gesamt
            </z-badge>
          </div>

          @if (projectMatrix().length === 0) {
            <z-empty-state title="Keine projektübergreifenden Abhängigkeiten erkannt">
              @if (fed.layerCount < 2) {
                Wähle oben mindestens zwei Workspaces oder ein Multi-Layer-Projekt aus, um Cross-Projekt-Beziehungen zu sehen.
              } @else {
                Zwischen den ausgewählten Projekten wurden keine direkten HTTP-API-Aufrufe, gemeinsamen Paket-Imports oder Contract-Verknüpfungen erkannt.
              }
            </z-empty-state>
          } @else {
            <div class="z-stack">
              <!-- Compact N x N Heat Matrix Grid (for 2..8 projects) -->
              @if (layerGraphs().length >= 2 && layerGraphs().length <= 8) {
                <z-table-container ariaLabel="Projekt-Abhängigkeits-Matrix Tabelle">
                  <table zTable class="gmp-matrix-table">
                    <thead>
                      <tr>
                        <th scope="col">Quelle → Ziel</th>
                        @for (col of layerGraphs(); track col.layerId || col.rootPath) {
                          <th scope="col" class="mono-sm">{{ col.layerName || col.layerId }}</th>
                        }
                      </tr>
                    </thead>
                    <tbody>
                      @for (row of layerGraphs(); track row.layerId || row.rootPath) {
                        <tr>
                          <td class="mono-sm" style="font-weight: 600;">
                            {{ row.layerName || row.layerId }}
                          </td>
                          @for (col of layerGraphs(); track col.layerId || col.rootPath) {
                            <td>
                              @if ((row.layerId || '') === (col.layerId || '')) {
                                <span class="caption z-subtle">—</span>
                              } @else if (matrixCell(row.layerId || '', col.layerId || ''); as cell) {
                                <button
                                  type="button"
                                  class="gmp-matrix-cell-btn"
                                  [class.gmp-matrix-cell-btn--warm]="cell.totalLinks >= 3 && cell.totalLinks < 10"
                                  [class.gmp-matrix-cell-btn--hot]="cell.totalLinks >= 10"
                                  [title]="cell.fromName + ' → ' + cell.toName + ': ' + cell.apiLinkCount + ' API, ' + cell.importLinkCount + ' Imports, ' + cell.contractCount + ' Contracts'"
                                  (click)="toggleMatrixPair(pairKey(cell.fromLayer, cell.toLayer))"
                                >
                                  {{ cell.totalLinks }}
                                </button>
                              } @else {
                                <span class="caption z-subtle">0</span>
                              }
                            </td>
                          }
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }

              <!-- Detailed Interactive Relationship Cards -->
              <div class="gmp-matrix-cards">
                @for (rel of projectMatrix(); track pairKey(rel.fromLayer, rel.toLayer)) {
                  @let key = pairKey(rel.fromLayer, rel.toLayer);
                  @let isOpen = expandedPairs().has(key);
                  <article
                    class="gmp-rel-card"
                    [class.gmp-rel-card--expanded]="isOpen"
                  >
                    <div class="gmp-row-head">
                      <div class="z-cluster">
                        <z-badge status="info">{{ rel.fromName }}</z-badge>
                        <span class="z-muted">→</span>
                        <z-badge status="success">{{ rel.toName }}</z-badge>
                      </div>
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        (click)="toggleMatrixPair(key)"
                      >
                        <z-icon [name]="isOpen ? 'expand_less' : 'expand_more'" size="sm" />
                        {{ isOpen ? 'Weniger' : 'Details (' + rel.totalLinks + ')' }}
                      </button>
                    </div>

                    <div class="z-cluster">
                      <z-badge [status]="rel.apiLinkCount > 0 ? 'info' : 'neutral'">
                        API-Links: {{ formatInt(rel.apiLinkCount) }}
                      </z-badge>
                      <z-badge [status]="rel.importLinkCount > 0 ? 'success' : 'neutral'">
                        Imports: {{ formatInt(rel.importLinkCount) }}
                      </z-badge>
                      <z-badge [status]="rel.contractCount > 0 ? 'warning' : 'neutral'">
                        Contracts: {{ formatInt(rel.contractCount) }}
                      </z-badge>
                    </div>

                    @if ((rel.sampleEndpoints ?? []).length > 0) {
                      <div class="z-stack" style="gap: var(--space-1);">
                        <span class="caption z-muted">
                          Verbindende API-Endpoints (Klick übernimmt als Blast-Radius-Ziel):
                        </span>
                        <div class="gmp-chip-list">
                          @for (ep of rel.sampleEndpoints ?? []; track ep) {
                            <button
                              type="button"
                              class="gmp-endpoint-pill"
                              (click)="setImpactTargetAndSimulate(ep)"
                            >
                              <z-icon name="bolt" size="sm" />
                              {{ ep }}
                            </button>
                          }
                        </div>
                      </div>
                    }

                    @if ((rel.samplePackages ?? []).length > 0) {
                      <div class="z-stack" style="gap: var(--space-1);">
                        <span class="caption z-muted">Geteilte Pakete / Module:</span>
                        <div class="gmp-chip-list">
                          @for (pkg of rel.samplePackages ?? []; track pkg) {
                            <z-badge status="neutral">{{ pkg }}</z-badge>
                          }
                        </div>
                      </div>
                    }

                    @if (isOpen) {
                      @let pairLinks = linksForPair(rel.fromLayer, rel.toLayer);
                      <div class="gmp-link-list">
                        @for (cl of pairLinks; track cl.fromNode + '->' + cl.toNode + ':' + cl.relation + ':' + $index) {
                          <div class="gmp-link-row caption">
                            <span class="z-mono gmp-break">
                              {{ stripLayerPrefix(cl.fromNode) }} → {{ stripLayerPrefix(cl.toNode) }}
                            </span>
                            <div class="z-cluster">
                              <z-badge status="neutral">{{ cl.relation }}</z-badge>
                              @if (cl.route) {
                                <z-badge status="info">{{ cl.route }}</z-badge>
                              }
                              @if (cl.package) {
                                <z-badge status="success">{{ cl.package }}</z-badge>
                              }
                            </div>
                          </div>
                        }
                      </div>
                    }
                  </article>
                }
              </div>
            </div>
          }
        </z-panel>

        <!-- 4. Unified Interactive Graph Canvas -->
        @if (fed.unified) {
          <z-panel title="Unified Multi-Projekt Graph-Canvas" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              @if (impactSeedIds().length > 0 || impactAffectedIds().length > 0) {
                <z-badge status="warning" [dot]="true">
                  Blast-Radius aktiv: {{ impactSeedIds().length }} Seeds · {{ impactAffectedIds().length }} betroffen
                </z-badge>
                <button zBtn="ghost" size="sm" type="button" (click)="clearImpactHighlights()">
                  Markierung leeren
                </button>
              }
              <z-badge status="neutral">
                {{ formatInt(filteredUnifiedGraph()?.nodeCount ?? 0) }} Knoten · {{ formatInt(filteredUnifiedGraph()?.edgeCount ?? 0) }} Kanten
              </z-badge>
            </div>

            <div class="z-stack">
              <!-- Project & Edge Relation Filter Bar -->
              <div class="gmp-canvas-controls">
                <div class="gmp-row-head">
                  <div class="gmp-chip-list" role="group" aria-label="Projekte im Canvas filtern">
                    <span class="caption z-muted">Projekte:</span>
                    <button
                      type="button"
                      class="gmp-filter-chip caption"
                      [class.gmp-filter-chip--active]="visibleLayers().size === 0"
                      (click)="resetCanvasLayerFilter()"
                    >
                      Alle ({{ layerGraphs().length }})
                    </button>
                    @for (lg of layerGraphs(); track lg.layerId || lg.rootPath) {
                      <button
                        type="button"
                        class="gmp-filter-chip caption"
                        [class.gmp-filter-chip--active]="isCanvasLayerActive(lg.layerId || '')"
                        (click)="toggleCanvasLayer(lg.layerId || '')"
                      >
                        {{ lg.layerName || lg.layerId }}
                      </button>
                    }
                  </div>

                  <z-checkbox
                    [checked]="crossProjectEdgesOnly()"
                    (checkedChange)="crossProjectEdgesOnly.set($event)"
                  >
                    Nur Cross-Projekt-Kanten
                  </z-checkbox>
                </div>

                <div class="gmp-chip-list" role="group" aria-label="Kanten-Relationen filtern">
                  <span class="caption z-muted">Relation:</span>
                  @for (chip of edgeFilterChips; track chip.value) {
                    <button
                      type="button"
                      class="gmp-filter-chip caption"
                      [class.gmp-filter-chip--active]="edgeFilter() === chip.value"
                      (click)="edgeFilter.set(chip.value)"
                    >
                      {{ chip.label }}
                    </button>
                  }
                </div>
              </div>

              @if (selectedCanvasNode(); as selNode) {
                <div class="gmp-selected-bar">
                  <div class="z-cluster">
                    <z-badge status="info">{{ extractLayerPrefix(selNode.id) || 'unified' }}</z-badge>
                    <span class="mono-sm gmp-break">{{ stripLayerPrefix(selNode.id) }}</span>
                    <z-badge status="neutral">{{ selNode.kind }}</z-badge>
                    <span class="caption z-muted">Grad {{ selNode.degree }}</span>
                  </div>
                  <div class="z-cluster">
                    <button
                      zBtn="primary"
                      size="sm"
                      type="button"
                      (click)="setImpactTargetAndSimulate(selNode.id)"
                    >
                      <z-icon name="bolt" size="sm" />
                      Blast-Radius simulieren
                    </button>
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="selectedCanvasNode.set(null)"
                    >
                      Schließen
                    </button>
                  </div>
                </div>
              }

              <app-graph-canvas
                [graph]="filteredUnifiedGraph()"
                [selectedNodeId]="selectedCanvasNode()?.id ?? null"
                [seedNodeIds]="impactSeedIds()"
                [highlightedNodeIds]="impactAffectedIds()"
                (nodeSelected)="onCanvasNodeSelected($event)"
              />
            </div>
          </z-panel>
        }

        <!-- 5. Embedded Cross-Project API Map Preview -->
        @if (fed.apiConnections; as crossApi) {
          <z-panel title="Cross-Projekt API-Verbindungen (Vorschau)" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              <z-badge [status]="gradeBadgeStatus(crossApi.summary.healthGrade)" [dot]="true">
                Note {{ crossApi.summary.healthGrade }} · {{ formatInt(crossApi.summary.coveragePercent) }}&nbsp;%
              </z-badge>
              <z-badge status="info">
                {{ formatInt(crossApi.summary.totalEndpoints) }} Endpoints · {{ formatInt(crossApi.summary.crossRepoConnections) }} Cross-Repo
              </z-badge>
              @if (crossApi.summary.methodMismatchCount > 0) {
                <z-badge status="danger">
                  {{ formatInt(crossApi.summary.methodMismatchCount) }} Method-Mismatches
                </z-badge>
              }
              <button
                [zBtn]="showEmbeddedApiMap() ? 'primary' : 'secondary'"
                size="sm"
                type="button"
                (click)="showEmbeddedApiMap.update(v => !v)"
              >
                <z-icon [name]="showEmbeddedApiMap() ? 'visibility_off' : 'visibility'" size="sm" />
                {{ showEmbeddedApiMap() ? 'API-Map ausblenden' : 'Cross-Projekt API-Map öffnen' }}
              </button>
            </div>

            @if (showEmbeddedApiMap()) {
              <app-graph-api-connections
                [workspaceId]="activeWorkspaceId()"
                [embeddedData]="crossApi"
                (inspectNode)="onApiMapNodeSelected($event)"
              />
            } @else {
              <p class="body-sm gmp-muted-p">
                {{ crossApi.summary.summary }} Klicke rechts auf „Cross-Projekt API-Map öffnen“, um das interaktive 3-Tier API-Flussdiagramm über alle ausgewählten Projekte anzuzeigen.
              </p>
            }
          </z-panel>
        }

        <!-- 6. Cross-Project Blast Radius Simulator -->
        <z-panel title="Cross-Projekt Blast-Radius Simulator" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            @if (impactReport(); as imp) {
              <z-badge [status]="riskBadgeStatus(imp.riskLevel)" [dot]="true">
                Risiko: {{ riskLabel(imp.riskLevel) }} ({{ formatInt(imp.riskScore) }}/100)
              </z-badge>
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                (click)="highlightImpactOnCanvas(imp)"
              >
                <z-icon name="center_focus_strong" size="sm" />
                Im Unified-Graph markieren
              </button>
            }
          </div>

          <div class="z-stack">
            <datalist id="gmp-impact-suggestions">
              @for (s of impactTargetSuggestions(); track s.value) {
                <option [value]="s.value">{{ s.label }}</option>
              }
            </datalist>

            <div class="gmp-impact-form">
              <z-field label="Ziel-Knoten, Datei, Symbol oder HTTP-Route">
                <input
                  zInput
                  type="text"
                  name="multiImpactTarget"
                  class="mono-sm"
                  list="gmp-impact-suggestions"
                  placeholder="z. B. GET /api/workspaces/{id}/graph oder backend::internal/server/server.go"
                  [(ngModel)]="impactTargetInput"
                  (keydown.enter)="runImpactSimulation()"
                />
              </z-field>

              <z-field label="Max. Hops">
                <z-select size="sm">
                  <select
                    aria-label="Maximale Hop-Tiefe für Blast-Radius"
                    [ngModel]="impactMaxDepth()"
                    (ngModelChange)="onImpactDepthChange($event)"
                  >
                    @for (d of impactDepthOptions; track d) {
                      <option [ngValue]="d">{{ d }} {{ d === 1 ? 'Hop' : 'Hops' }}</option>
                    }
                  </select>
                </z-select>
              </z-field>

              <button
                zBtn="primary"
                size="sm"
                type="button"
                [loading]="simulatingImpact()"
                (click)="runImpactSimulation()"
              >
                <z-icon name="bolt" size="sm" />
                Blast-Radius simulieren
              </button>
            </div>

            @if (quickImpactPills().length > 0) {
              <div class="gmp-chip-list">
                <span class="caption z-muted">Schnellauswahl (API-Routen &amp; zentrale Hubs):</span>
                @for (pill of quickImpactPills(); track pill.value) {
                  <button
                    type="button"
                    class="gmp-endpoint-pill"
                    (click)="setImpactTargetAndSimulate(pill.value)"
                  >
                    {{ pill.label }}
                  </button>
                }
              </div>
            }

            @if (impactError(); as iErr) {
              <z-alert status="danger" title="Blast-Radius-Simulation fehlgeschlagen" icon="error">
                {{ iErr }}
              </z-alert>
            }

            @if (impactReport(); as imp) {
              <div class="z-stack">
                <z-metrics>
                  <z-metric
                    label="Risiko-Score"
                    [value]="formatInt(imp.riskScore)"
                    unit="/100"
                    [percent]="clampPercent(imp.riskScore)"
                    [sub]="'Stufe: ' + riskLabel(imp.riskLevel)"
                  />
                  <z-metric
                    label="Betroffene Projekte"
                    [value]="formatInt(impactProjectGroups().length)"
                    [sub]="crossProjectRippleCount() + ' externe Folge-Projekte'"
                  />
                  <z-metric
                    label="Direkt betroffen"
                    [value]="formatInt(imp.directCount)"
                    [sub]="formatInt(imp.transitiveCount) + ' transitiv betroffen'"
                  />
                  <z-metric
                    label="Betroffene Routen"
                    [value]="formatInt((imp.affectedRoutes ?? []).length)"
                    [sub]="formatInt((imp.affectedTests ?? []).length) + ' relevante Tests'"
                  />
                </z-metrics>

                @if (imp.summary) {
                  <z-alert
                    [status]="riskAlertStatus(imp.riskLevel)"
                    [title]="'Cross-Projekt Impact-Ergebnis (' + riskLabel(imp.riskLevel) + ')'"
                    icon="analytics"
                  >
                    {{ imp.summary }}
                  </z-alert>
                }

                <!-- Affected Files Grouped by Project / Layer -->
                @if (impactProjectGroups().length > 0) {
                  <div class="z-stack" style="gap: var(--space-2);">
                    <span class="title-sm">
                      Betroffene Dateien nach Projekt / Layer ({{ formatInt((imp.affectedNodes ?? []).length) }})
                    </span>
                    <div class="gmp-impact-groups">
                      @for (grp of impactProjectGroups(); track grp.layerId) {
                        <article
                          class="gmp-impact-group-card"
                          [class.gmp-impact-group-card--seed]="grp.isSeedProject"
                          [class.gmp-impact-group-card--ripple]="!grp.isSeedProject"
                        >
                          <div class="gmp-row-head">
                            <div class="z-cluster">
                              <span class="title-sm">{{ grp.layerName }}</span>
                              <z-badge [status]="grp.isSeedProject ? 'danger' : 'warning'">
                                {{ grp.isSeedProject ? 'Ausgangs-Projekt' : 'Cross-Projekt-Ripple' }}
                              </z-badge>
                            </div>
                            <z-badge status="neutral">{{ grp.items.length }} Knoten</z-badge>
                          </div>

                          <div class="gmp-impact-node-list">
                            @for (item of grp.items; track item.node.id + ':' + item.distance) {
                              <div class="gmp-impact-node-row caption">
                                <div class="z-stack" style="gap: 2px; min-width: 0;">
                                  <span class="mono-sm gmp-break">
                                    {{ stripLayerPrefix(item.node.file || item.node.id) }}
                                  </span>
                                  @if (item.via) {
                                    <span class="caption z-muted">via {{ item.via }}</span>
                                  }
                                </div>
                                <div class="z-cluster">
                                  <z-badge [status]="item.distance <= 1 ? 'danger' : 'warning'">
                                    Hop {{ item.distance }}
                                  </z-badge>
                                  <z-badge status="neutral">{{ item.impactKind }}</z-badge>
                                </div>
                              </div>
                            }
                          </div>
                        </article>
                      }
                    </div>
                  </div>
                }

                <!-- Recommended Verification Tests & Commands -->
                @if ((imp.affectedTests ?? []).length > 0 || (imp.recommendedCommands ?? []).length > 0) {
                  <div class="ops-grid-equal">
                    @if ((imp.affectedTests ?? []).length > 0) {
                      <div class="z-stack" style="gap: var(--space-2);">
                        <span class="title-sm">
                          Empfohlene Verifikations-Tests ({{ (imp.affectedTests ?? []).length }})
                        </span>
                        <div class="gmp-chip-list">
                          @for (t of imp.affectedTests ?? []; track t.id) {
                            <z-badge status="success">{{ stripLayerPrefix(t.file || t.id) }}</z-badge>
                          }
                        </div>
                      </div>
                    }

                    @if ((imp.recommendedCommands ?? []).length > 0) {
                      <div class="z-stack" style="gap: var(--space-2);">
                        <span class="title-sm">Empfohlene Prüf-Befehle</span>
                        @for (cmd of imp.recommendedCommands ?? []; track cmd) {
                          <div class="gmp-cmd-row">
                            <span class="mono-sm gmp-break">{{ cmd }}</span>
                            <button
                              zBtn="ghost"
                              size="sm"
                              [iconOnly]="true"
                              type="button"
                              title="Prüf-Befehl kopieren"
                              aria-label="Prüf-Befehl kopieren"
                              (click)="copyText(cmd, 'Befehl')"
                            >
                              <z-icon name="content_copy" size="sm" />
                            </button>
                          </div>
                        }
                      </div>
                    }
                  </div>
                }
              </div>
            }
          </div>
        </z-panel>
      }
    </div>
  `,
})
export class GraphMultiProjectComponent {
  readonly state = inject(WorkstationStateService);
  private readonly intelApi = inject(GraphIntelApiService);
  private readonly toast = inject(ZToast);

  // --- Inputs & Outputs ---
  readonly activeWorkspaceId = input<string>('');
  readonly inspectNode = output<string>();

  // --- Constants ---
  readonly edgeFilterChips = EDGE_FILTER_CHIPS;
  readonly impactDepthOptions = IMPACT_DEPTH_OPTIONS;

  // --- Selection & Data State ---
  readonly selectedWorkspaceIds = signal<string[]>([]);
  readonly mode = signal<'multi' | 'solution-layers'>('multi');
  readonly loadingGraph = signal(false);
  readonly graphError = signal('');
  readonly multiGraph = signal<MultiProjectGraphSummary | null>(null);

  // --- Matrix, Canvas & Embedded API Preview State ---
  readonly expandedPairs = signal<Set<string>>(new Set());
  readonly visibleLayers = signal<Set<string>>(new Set()); // empty = all layers visible
  readonly edgeFilter = signal<MultiEdgeFilter>('all');
  readonly crossProjectEdgesOnly = signal<boolean>(false);
  readonly selectedCanvasNode = signal<GraphNode | null>(null);
  readonly showEmbeddedApiMap = signal<boolean>(false);

  // --- Blast Radius Simulator State ---
  impactTargetInput = '';
  readonly impactMaxDepth = signal<number>(4);
  readonly simulatingImpact = signal<boolean>(false);
  readonly impactError = signal<string>('');
  readonly impactReport = signal<GraphImpactReport | null>(null);
  readonly impactSeedIds = signal<string[]>([]);
  readonly impactAffectedIds = signal<string[]>([]);

  private graphSeq = 0;
  private impactSeq = 0;
  private initialized = false;
  private readonly intFmt = new Intl.NumberFormat('de-DE', { maximumFractionDigits: 0 });

  readonly workspaces = computed<Workspace[]>(() => this.state.workspaces());

  readonly activeWorkspace = computed<Workspace | null>(() => {
    const id = this.activeWorkspaceId() || this.state.selectedWorkspaceIdResolved();
    return this.workspaces().find((w) => w.id === id) ?? this.state.selectedWorkspace();
  });

  readonly activeSolutionLayerCount = computed<number>(() => {
    const ws = this.activeWorkspace();
    if (!ws) return 0;
    return (ws.layers ?? []).length > 0 ? ws.layers!.length : 1;
  });

  readonly layerGraphs = computed<CodeGraphSummary[]>(() => {
    const fed = this.multiGraph();
    if (!fed) return [];
    return fed.layers ?? fed.layerGraphs ?? [];
  });

  readonly projectMatrix = computed<ProjectDependencyLink[]>(() => {
    return this.multiGraph()?.projectMatrix ?? [];
  });

  readonly matrixLookup = computed<Map<string, ProjectDependencyLink>>(() => {
    const map = new Map<string, ProjectDependencyLink>();
    for (const link of this.projectMatrix()) {
      map.set(this.pairKey(link.fromLayer, link.toLayer), link);
    }
    return map;
  });

  readonly layerNameById = computed<Map<string, string>>(() => {
    const map = new Map<string, string>();
    for (const lg of this.layerGraphs()) {
      const id = lg.layerId || '';
      if (id) {
        map.set(id, lg.layerName || id);
      }
    }
    return map;
  });

  readonly unifiedHealth = computed<{ score: number; grade: string; cycles: number } | null>(() => {
    const a = this.multiGraph()?.unified?.analytics;
    if (!a) return null;
    return {
      score: a.healthScore,
      grade: a.healthGrade || '—',
      cycles: a.cycleCount ?? 0,
    };
  });

  /**
   * Builds a filtered view of `fed.unified` for `<app-graph-canvas>` based on selected project chips,
   * edge relation filter (`CALLS_API`, `IMPORTS`, `SHARES_CONTRACT`, `CALLS`), and cross-project-only toggle.
   */
  readonly filteredUnifiedGraph = computed<CodeGraphSummary | null>(() => {
    const fed = this.multiGraph();
    const unified = fed?.unified;
    if (!fed || !unified) return null;

    const layerFilter = this.visibleLayers();
    const relFilter = this.edgeFilter();
    const crossOnly = this.crossProjectEdgesOnly();

    const nodeById = new Map<string, GraphNode>();
    for (const n of unified.nodes ?? []) {
      nodeById.set(n.id, n);
    }

    const crossMetaByEdge = new Map<string, MultiProjectCrossLink>();
    for (const cl of fed.crossLayerLinks ?? []) {
      crossMetaByEdge.set(`${cl.fromNode}->${cl.toNode}`, cl);
    }

    const nodes = (unified.nodes ?? []).filter((n) => {
      if (layerFilter.size === 0) return true;
      const lid = this.extractLayerPrefix(n.id);
      return !lid || layerFilter.has(lid);
    });
    const allowedIds = new Set(nodes.map((n) => n.id));

    const matchesRelation = (e: GraphEdge): boolean => {
      if (relFilter === 'all') return true;
      const toNode = nodeById.get(e.to);
      const fromNode = nodeById.get(e.from);
      const cl = crossMetaByEdge.get(`${e.from}->${e.to}`);

      if (relFilter === 'CALLS_API') {
        return (
          Boolean(cl?.route) ||
          toNode?.kind === 'route' ||
          fromNode?.kind === 'route' ||
          e.relation === 'ROUTES_TO' ||
          (e.relation as string) === 'CALLS_API'
        );
      }
      if (relFilter === 'IMPORTS') {
        return e.relation === 'IMPORTS' || Boolean(cl?.package);
      }
      if (relFilter === 'SHARES_CONTRACT') {
        const isContractCross = Boolean(cl && !cl.route && !cl.package);
        return (
          isContractCross ||
          toNode?.kind === 'schema' ||
          fromNode?.kind === 'schema' ||
          e.relation === 'REFERENCES' ||
          (e.relation as string) === 'SHARES_CONTRACT'
        );
      }
      if (relFilter === 'CALLS') {
        return e.relation === 'CALLS';
      }
      return true;
    };

    const edges = (unified.edges ?? []).filter((e) => {
      if (!allowedIds.has(e.from) || !allowedIds.has(e.to)) return false;
      if (crossOnly) {
        const lFrom = this.extractLayerPrefix(e.from);
        const lTo = this.extractLayerPrefix(e.to);
        if (!lFrom || !lTo || lFrom === lTo) return false;
      }
      return matchesRelation(e);
    });

    // If crossOnly or specific relation filter is active, prioritize keeping connected nodes visible
    let finalNodes = nodes;
    if (crossOnly && edges.length > 0) {
      const connected = new Set<string>();
      for (const e of edges) {
        connected.add(e.from);
        connected.add(e.to);
      }
      for (const id of this.impactSeedIds()) connected.add(id);
      for (const id of this.impactAffectedIds()) connected.add(id);
      finalNodes = nodes.filter((n) => connected.has(n.id));
    }

    return {
      ...unified,
      nodes: finalNodes,
      edges,
      nodeCount: finalNodes.length,
      edgeCount: edges.length,
    };
  });

  readonly impactTargetSuggestions = computed<{ value: string; label: string }[]>(() => {
    const fed = this.multiGraph();
    if (!fed) return [];
    const seen = new Set<string>();
    const out: { value: string; label: string }[] = [];
    const push = (value: string, label: string) => {
      if (!value || seen.has(value)) return;
      seen.add(value);
      out.push({ value, label });
    };

    for (const rel of fed.projectMatrix ?? []) {
      for (const ep of rel.sampleEndpoints ?? []) {
        push(ep, `${ep} (${rel.fromName} → ${rel.toName})`);
      }
    }
    for (const ep of (fed.apiConnections?.endpoints ?? []).slice(0, 40)) {
      const label = `${ep.method || 'GET'} ${ep.path}`;
      push(label, `${label} [${ep.backendLayer || ep.group}]`);
    }
    for (const hub of (fed.unified?.godNodes ?? []).slice(0, 20)) {
      push(hub.id, `${this.stripLayerPrefix(hub.id)} (${this.extractLayerPrefix(hub.id) || hub.subsystem})`);
    }
    return out.slice(0, 80);
  });

  readonly quickImpactPills = computed<{ value: string; label: string }[]>(() => {
    return this.impactTargetSuggestions().slice(0, 6);
  });

  readonly impactProjectGroups = computed<ImpactProjectGroup[]>(() => {
    const rep = this.impactReport();
    if (!rep) return [];

    const seedLayers = new Set<string>();
    for (const seed of rep.resolvedSeeds ?? []) {
      const lid = this.extractLayerPrefix(seed.id);
      if (lid) seedLayers.add(lid);
    }

    const byLayer = new Map<string, ImpactedNode[]>();
    for (const item of rep.affectedNodes ?? []) {
      const lid = this.extractLayerPrefix(item.node.id) || 'workspace';
      const list = byLayer.get(lid);
      if (list) {
        list.push(item);
      } else {
        byLayer.set(lid, [item]);
      }
    }

    const nameMap = this.layerNameById();
    const groups: ImpactProjectGroup[] = [];
    for (const [layerId, items] of byLayer.entries()) {
      items.sort((a, b) => a.distance - b.distance || b.score - a.score);
      groups.push({
        layerId,
        layerName: nameMap.get(layerId) ?? layerId,
        isSeedProject: seedLayers.has(layerId),
        items,
      });
    }

    groups.sort((a, b) => {
      if (a.isSeedProject !== b.isSeedProject) return a.isSeedProject ? -1 : 1;
      return b.items.length - a.items.length;
    });
    return groups;
  });

  readonly crossProjectRippleCount = computed<number>(() => {
    return this.impactProjectGroups().filter((g) => !g.isSeedProject).length;
  });

  constructor() {
    effect(() => {
      const list = this.workspaces();
      const activeId = this.activeWorkspaceId() || this.state.selectedWorkspaceIdResolved();

      untracked(() => {
        if (list.length === 0) return;

        // Prune removed workspace IDs from selection
        const validIds = new Set(list.map((w) => w.id));
        const curr = this.selectedWorkspaceIds().filter((id) => validIds.has(id));

        if (!this.initialized) {
          this.initialized = true;
          const initialIds =
            list.length > 1
              ? list.map((w) => w.id)
              : activeId && validIds.has(activeId)
                ? [activeId]
                : [list[0].id];
          this.selectedWorkspaceIds.set(initialIds);
          void this.analyzeSelectedWorkspaces(initialIds);
          return;
        }

        if (curr.length !== this.selectedWorkspaceIds().length) {
          this.selectedWorkspaceIds.set(curr);
        }
      });
    });
  }

  isWorkspaceSelected(id: string): boolean {
    return this.selectedWorkspaceIds().includes(id);
  }

  toggleWorkspace(id: string): void {
    this.selectedWorkspaceIds.update((prev) =>
      prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id],
    );
  }

  connectAllWorkspaces(): void {
    const allIds = this.workspaces().map((w) => w.id);
    if (allIds.length === 0) return;
    this.selectedWorkspaceIds.set(allIds);
    this.mode.set('multi');
    void this.analyzeSelectedWorkspaces(allIds);
  }

  async loadActiveSolutionLayers(): Promise<void> {
    const ws = this.activeWorkspace();
    if (!ws) return;
    this.selectedWorkspaceIds.set([ws.id]);
    this.mode.set('solution-layers');

    const seq = ++this.graphSeq;
    this.loadingGraph.set(true);
    this.graphError.set('');
    this.resetAnalysisSubState();
    try {
      const res = await this.intelApi.getFederatedGraph(ws.id);
      if (seq !== this.graphSeq) return;
      this.multiGraph.set(res);
      this.toast.success(
        `Solution-Layer geladen: ${this.formatInt(res.layerCount)} Layer · ${this.formatInt((res.crossLayerLinks ?? []).length)} Cross-Links`,
      );
    } catch (err: unknown) {
      if (seq !== this.graphSeq) return;
      const msg = this.extractError(err, 'Solution-Layer konnten nicht geladen werden.');
      this.graphError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.graphSeq) {
        this.loadingGraph.set(false);
      }
    }
  }

  async analyzeSelectedWorkspaces(idsOverride?: string[]): Promise<void> {
    const ids = idsOverride ?? this.selectedWorkspaceIds();
    if (ids.length === 0) {
      this.toast.warning('Bitte wähle mindestens einen Workspace aus.');
      return;
    }

    this.mode.set('multi');
    const seq = ++this.graphSeq;
    this.loadingGraph.set(true);
    this.graphError.set('');
    this.resetAnalysisSubState();
    try {
      const res = await this.intelApi.buildMultiProjectGraph(ids);
      if (seq !== this.graphSeq) return;
      this.multiGraph.set(res);
      this.toast.success(
        `Multi-Projekt-Graph analysiert: ${this.formatInt(res.layerCount)} Projekte/Layer · ${this.formatInt(res.totalNodes)} Knoten · ${this.formatInt((res.crossLayerLinks ?? []).length)} Cross-Links`,
      );
    } catch (err: unknown) {
      if (seq !== this.graphSeq) return;
      const msg = this.extractError(err, 'Multi-Projekt-Graph konnte nicht analysiert werden.');
      this.graphError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.graphSeq) {
        this.loadingGraph.set(false);
      }
    }
  }

  // --- Matrix Helpers ---

  pairKey(fromLayer: string, toLayer: string): string {
    return `${fromLayer}=>${toLayer}`;
  }

  matrixCell(fromLayer: string, toLayer: string): ProjectDependencyLink | null {
    return this.matrixLookup().get(this.pairKey(fromLayer, toLayer)) ?? null;
  }

  toggleMatrixPair(key: string): void {
    this.expandedPairs.update((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  }

  linksForPair(fromLayer: string, toLayer: string): MultiProjectCrossLink[] {
    return (this.multiGraph()?.crossLayerLinks ?? []).filter(
      (l) => l.fromLayer === fromLayer && l.toLayer === toLayer,
    );
  }

  // --- Canvas Filter & Selection ---

  isCanvasLayerActive(layerId: string): boolean {
    const set = this.visibleLayers();
    return set.size > 0 && set.has(layerId);
  }

  toggleCanvasLayer(layerId: string): void {
    if (!layerId) return;
    this.visibleLayers.update((prev) => {
      const next = new Set(prev);
      if (next.has(layerId)) next.delete(layerId);
      else next.add(layerId);
      return next;
    });
  }

  resetCanvasLayerFilter(): void {
    this.visibleLayers.set(new Set());
  }

  onCanvasNodeSelected(node: GraphNode): void {
    this.selectedCanvasNode.set(node);
    this.impactTargetInput = node.id;
  }

  onApiMapNodeSelected(nodeId: string): void {
    if (!nodeId) return;
    this.impactTargetInput = nodeId;
    this.inspectNode.emit(nodeId);
  }

  // --- Cross-Project Blast Radius Simulator ---

  onImpactDepthChange(val: number | string): void {
    const n = Number(val);
    if (Number.isFinite(n) && n >= 1 && n <= 6) {
      this.impactMaxDepth.set(n);
    }
  }

  setImpactTargetAndSimulate(target: string): void {
    this.impactTargetInput = target;
    void this.runImpactSimulation();
  }

  async runImpactSimulation(): Promise<void> {
    const target = this.impactTargetInput.trim();
    if (!target) {
      this.impactError.set('Bitte gib eine Datei, ein Symbol oder eine HTTP-Route als Ziel ein.');
      return;
    }

    const seq = ++this.impactSeq;
    this.simulatingImpact.set(true);
    this.impactError.set('');
    try {
      const ws = this.activeWorkspace();
      const payload =
        this.mode() === 'solution-layers' && ws
          ? {
              workspaceId: ws.id,
              target,
              maxDepth: this.impactMaxDepth(),
            }
          : {
              workspaceIds:
                this.selectedWorkspaceIds().length > 0 ? this.selectedWorkspaceIds() : undefined,
              target,
              maxDepth: this.impactMaxDepth(),
            };

      const rep = await this.intelApi.simulateMultiProjectImpact(payload);
      if (seq !== this.impactSeq) return;
      this.impactReport.set(rep);
      this.highlightImpactOnCanvas(rep);
      this.toast.success(
        `Blast-Radius berechnet: ${this.formatInt((rep.affectedNodes ?? []).length)} Knoten betroffen · Risiko ${this.riskLabel(rep.riskLevel)}`,
      );
    } catch (err: unknown) {
      if (seq !== this.impactSeq) return;
      const msg = this.extractError(err, 'Cross-Projekt Blast-Radius konnte nicht berechnet werden.');
      this.impactError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.impactSeq) {
        this.simulatingImpact.set(false);
      }
    }
  }

  highlightImpactOnCanvas(rep: GraphImpactReport): void {
    const seeds = (rep.resolvedSeeds ?? []).map((n) => n.id).filter(Boolean);
    const affected = (rep.affectedNodes ?? []).map((item) => item.node.id).filter(Boolean);
    this.impactSeedIds.set(seeds);
    this.impactAffectedIds.set(affected);
  }

  clearImpactHighlights(): void {
    this.impactSeedIds.set([]);
    this.impactAffectedIds.set([]);
  }

  async copyText(text: string, label: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(text);
      this.toast.success(`${label} in die Zwischenablage kopiert`);
    } catch {
      this.toast.error(`${label} konnte nicht kopiert werden.`);
    }
  }

  // --- Formatting & Status Helpers ---

  crossLinkBreakdownLabel(): string {
    const matrix = this.projectMatrix();
    let api = 0;
    let imp = 0;
    let contract = 0;
    for (const m of matrix) {
      api += m.apiLinkCount ?? 0;
      imp += m.importLinkCount ?? 0;
      contract += m.contractCount ?? 0;
    }
    return `${this.formatInt(api)} API · ${this.formatInt(imp)} Imports · ${this.formatInt(contract)} Contracts`;
  }

  unifiedCycleLabel(): string {
    const h = this.unifiedHealth();
    if (!h) return 'Architektur-Analyse';
    return h.cycles === 0
      ? 'Keine Zyklen erkannt'
      : `${this.formatInt(h.cycles)} Zyklus/Zyklen erkannt`;
  }

  apiSummarySubLabel(): string {
    const s = this.multiGraph()?.apiConnections?.summary;
    if (!s) return 'Keine API-Routen';
    return `Note ${s.healthGrade || '—'} · ${this.formatInt(s.crossRepoConnections)} Cross-Repo`;
  }

  extractLayerPrefix(nodeId: string): string {
    const idx = nodeId.indexOf('::');
    return idx > 0 ? nodeId.slice(0, idx) : '';
  }

  stripLayerPrefix(nodeId: string): string {
    const idx = nodeId.indexOf('::');
    return idx > 0 ? nodeId.slice(idx + 2) : nodeId;
  }

  healthBadgeStatus(score: number): ZBadgeStatus {
    if (score >= 80) return 'success';
    if (score >= 60) return 'info';
    if (score >= 40) return 'warning';
    return 'danger';
  }

  gradeBadgeStatus(grade?: string): ZBadgeStatus {
    const g = (grade ?? '').trim().toUpperCase();
    if (g === 'A' || g === 'A+' || g === 'B') return 'success';
    if (g === 'C') return 'info';
    if (g === 'D') return 'warning';
    if (g === 'E' || g === 'F') return 'danger';
    return 'neutral';
  }

  riskBadgeStatus(risk: string): ZBadgeStatus {
    const r = (risk ?? '').toLowerCase();
    if (r === 'critical' || r === 'high') return 'danger';
    if (r === 'medium') return 'warning';
    if (r === 'low') return 'success';
    return 'neutral';
  }

  riskAlertStatus(risk: string): 'danger' | 'warning' | 'info' | 'success' {
    const r = (risk ?? '').toLowerCase();
    if (r === 'critical' || r === 'high') return 'danger';
    if (r === 'medium') return 'warning';
    return 'info';
  }

  riskLabel(risk: string): string {
    switch ((risk ?? '').toLowerCase()) {
      case 'critical':
        return 'Kritisch';
      case 'high':
        return 'Hoch';
      case 'medium':
        return 'Mittel';
      case 'low':
        return 'Niedrig';
      default:
        return risk || 'Unbekannt';
    }
  }

  clampPercent(value: number | undefined | null): number {
    if (value === undefined || value === null || !Number.isFinite(value)) return 0;
    return Math.max(0, Math.min(100, value));
  }

  formatInt(value: number | undefined | null): string {
    if (value === undefined || value === null || !Number.isFinite(value)) return '0';
    return this.intFmt.format(Math.round(value));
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

  private resetAnalysisSubState(): void {
    this.expandedPairs.set(new Set());
    this.visibleLayers.set(new Set());
    this.selectedCanvasNode.set(null);
    this.impactSeq++; // drop a blast-radius result still in flight for the previous graph
    this.simulatingImpact.set(false);
    this.impactReport.set(null);
    this.impactError.set('');
    this.clearImpactHighlights();
  }

  private extractError(err: unknown, fallback: string): string {
    if (typeof err === 'object' && err !== null) {
      const e = err as { error?: { error?: string; message?: string } | string; message?: string };
      if (typeof e.error === 'string' && e.error.trim()) return e.error.trim();
      if (typeof e.error === 'object' && e.error !== null) {
        if (typeof e.error.error === 'string' && e.error.error.trim()) return e.error.error.trim();
        if (typeof e.error.message === 'string' && e.error.message.trim()) {
          return e.error.message.trim();
        }
      }
      if (typeof e.message === 'string' && e.message.trim()) return e.message.trim();
    }
    return fallback;
  }
}
