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
import { RouterLink } from '@angular/router';
import {
  ZAlert,
  ZAlertAction,
  ZAlertStatus,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZCheckbox,
  ZDisclosure,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZNum,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSegmentOption,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import {
  ArchitectureFinding,
  CoChangePair,
  CodeGraphSummary,
  DependencyCycle,
  GitHotspot,
  GraphAnalytics,
  GraphContextPackResult,
  GraphImpactReport,
  GraphNode,
  GraphSymbolLookupResult,
  OrphanCandidate,
  SubsystemMetric,
} from '../../core/models';

type AnalyticsSubView = 'architecture' | 'impact' | 'context';

const SUB_VIEW_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'architecture', label: 'Architektur & Hotspots' },
  { value: 'impact', label: 'Blast-Radius & Impact' },
  { value: 'context', label: 'Smart Context Packer' },
];

const MAX_HOPS_OPTIONS: readonly number[] = [1, 2, 3, 4, 5];
const TOKEN_BUDGET_OPTIONS: readonly number[] = [1500, 4000, 8000, 16000];

@Component({
  selector: 'app-graph-analytics',
  imports: [
    FormsModule,
    RouterLink,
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
    ZMetrics,
    ZMetric,
    ZDisclosure,
    ZIcon,
    ZTableContainer,
    ZTable,
    ZNum,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .ga-shell {
      display: grid;
      gap: var(--space-4);
      min-width: 0;
    }

    .ga-nav-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .ga-list {
      display: grid;
      gap: var(--space-2);
    }

    .ga-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .ga-card--clickable {
      width: 100%;
      color: var(--text);
      text-align: left;
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .ga-card--clickable:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .ga-card--danger {
      border-left-color: var(--danger);
    }

    .ga-card--warning {
      border-left-color: var(--warning);
    }

    .ga-card--info {
      border-left-color: var(--info);
    }

    .ga-card--success {
      border-left-color: var(--success);
    }

    .ga-card--accent {
      border-left-color: var(--accent);
    }

    .ga-row-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .ga-chip-list {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .ga-chip-btn {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      padding: var(--space-1) var(--space-2);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text);
      cursor: pointer;
      max-width: 100%;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .ga-chip-btn:hover {
      background: var(--surface-hover);
      border-color: var(--accent);
    }

    .ga-link-btn {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      padding: 0;
      border: 0;
      background: transparent;
      color: var(--text);
      text-align: left;
      cursor: pointer;
      word-break: break-word;
    }

    .ga-link-btn:hover {
      color: var(--accent-text);
    }

    .ga-chain {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-1);
    }

    .ga-cmd-row {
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

    .ga-cmd-text {
      color: var(--text);
      word-break: break-all;
      flex: 1 1 220px;
    }

    .ga-check-group {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-4);
    }

    .ga-check-label {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
      cursor: pointer;
      color: var(--text);
    }

    .ga-wrap-code {
      white-space: pre-wrap;
      word-break: break-word;
    }

    .ga-muted-p {
      margin: 0;
      color: var(--text-muted);
      word-break: break-word;
    }

    .ga-scroll-list {
      display: grid;
      gap: var(--space-2);
      max-height: calc(var(--space-9) * 3.8);
      overflow-y: auto;
    }

    .ga-symbol-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 900px) {
      .ga-symbol-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .ga-symbol-col {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: start;
      min-width: 0;
    }
  `,
  template: `
    <div class="ga-shell">
      <!-- Sub-View Navigation -->
      <div class="ga-nav-bar">
        <z-segment
          ariaLabel="Graph-Engine v2 Analyse-Bereiche"
          [options]="subViewOptions"
          [value]="activeView()"
          (valueChange)="onViewChange($event)"
        />

        <div class="z-cluster">
          @if (effectiveAnalytics(); as a) {
            <z-badge [status]="healthBadgeStatus(a.healthScore)" [dot]="true">
              Architektur: {{ a.healthGrade }} ({{ a.healthScore }}/100)
            </z-badge>
          }
          <button
            zBtn="ghost"
            size="sm"
            type="button"
            [loading]="loadingAnalytics()"
            (click)="loadAnalytics()"
          >
            <z-icon name="refresh" size="sm" />
            Analyse aktualisieren
          </button>
        </div>
      </div>

      <!-- ================================================================= -->
      <!-- VIEW 1: ARCHITEKTUR-ANALYSE & HOTSPOTS                            -->
      <!-- ================================================================= -->
      @if (activeView() === 'architecture') {
        <div class="z-stack">
          @if (analyticsError(); as err) {
            <z-alert status="danger" title="Architektur-Analyse konnte nicht geladen werden" icon="error">
              {{ err }}
            </z-alert>
          }

          @if (refactorJobId(); as jobId) {
            <z-alert
              status="success"
              title="KI-Architektur-Refactoring wurde gestartet"
              icon="auto_fix_high"
            >
              Job <span class="z-mono">{{ jobId }}</span> bearbeitet die Architektur-Findings im Hintergrund.
              <a
                zBtn="secondary"
                size="sm"
                routerLink="/mission-control"
                zAlertAction
              >
                Im Mission Control verfolgen
              </a>
            </z-alert>
          }

          @if (!effectiveAnalytics() && !loadingAnalytics()) {
            <z-panel title="Architektur-Analyse noch nicht verfügbar" headingLevel="2">
              <z-empty-state title="Keine Analytics-Daten vorhanden">
                Lade die Architektur-Analyse oder baue den Code Knowledge Graph neu, um Zyklen, Danger-Hotspots, Kopplungsmetriken und Orphan-Kandidaten zu sehen.
              </z-empty-state>
            </z-panel>
          } @else if (effectiveAnalytics(); as a) {
            <!-- KPI Strip -->
            <z-panel title="Architektur-Gesundheit &amp; Kennzahlen" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <span class="caption z-muted">
                  Stand: {{ formatTimestamp(a.computedAt) }}
                </span>
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="refactoringAI()"
                  (click)="triggerAIRefactor()"
                >
                  <z-icon name="auto_fix_high" size="sm" />
                  Architektur mit KI refactoren
                </button>
              </div>

              <z-metrics>
                <z-metric
                  label="Architektur-Note"
                  [value]="a.healthGrade || '—'"
                  [sub]="a.healthScore + ' / 100 Punkte'"
                  [percent]="a.healthScore"
                />
                <z-metric
                  label="Zirkuläre Abhängigkeiten"
                  [value]="formatInt(a.cycleCount)"
                  sub="Tarjan SCC-Zyklen"
                />
                <z-metric
                  label="Test-Verknüpfung"
                  [value]="formatPercent(a.testCoverageHint)"
                  unit="%"
                  sub="Dateien mit Test-Kante"
                  [percent]="a.testCoverageHint"
                />
                <z-metric
                  label="Danger-Hotspots"
                  [value]="formatInt(hotspots().length)"
                  sub="Git Churn × PageRank"
                />
                <z-metric
                  label="Verwaiste Dateien"
                  [value]="formatInt(orphans().length)"
                  sub="Orphan-Kandidaten"
                />
              </z-metrics>
            </z-panel>

            <!-- Tarjan Circular Dependencies & Architecture Findings -->
            <div class="ops-grid-equal">
              <!-- Tarjan Cycles -->
              <z-panel title="Tarjan Zirkuläre Abhängigkeiten" headingLevel="3">
                <div class="z-cluster" zPanelActions>
                  <z-badge [status]="cycles().length > 0 ? 'danger' : 'success'">
                    {{ cycles().length }} Zyklen
                  </z-badge>
                </div>

                @if (cycles().length === 0) {
                  <z-alert status="success" title="Keine zirkulären Abhängigkeiten erkannt" icon="check_circle">
                    Der Import- und Aufrufgraph ist frei von stark zusammenhängenden Zyklen.
                  </z-alert>
                } @else {
                  <div class="ga-scroll-list">
                    @for (cycle of cycles(); track cycle.id) {
                      <div
                        class="ga-card ga-card--clickable"
                        [class.ga-card--danger]="cycle.severity === 'high'"
                        [class.ga-card--warning]="cycle.severity !== 'high'"
                        role="button"
                        tabindex="0"
                        (click)="highlightCycle(cycle)"
                        (keydown.enter)="highlightCycle(cycle)"
                        (keydown.space)="$event.preventDefault(); highlightCycle(cycle)"
                      >
                        <div class="ga-row-head">
                          <div class="z-cluster">
                            <span class="title-sm z-mono">{{ cycle.id }}</span>
                            <z-badge [status]="cycle.severity === 'high' ? 'danger' : 'warning'">
                              {{ cycle.length }} Knoten · {{ cycle.severity }}
                            </z-badge>
                          </div>
                          <span class="caption z-muted">Klick markiert im Graph</span>
                        </div>

                        @if (cycle.summary) {
                          <p class="body-sm ga-muted-p">{{ cycle.summary }}</p>
                        }

                        <div class="ga-chain">
                          @for (nodeId of cycle.nodes; track nodeId; let last = $last) {
                            <button
                              type="button"
                              class="ga-chip-btn mono-sm"
                              (click)="$event.stopPropagation(); onInspectNode(nodeId)"
                            >
                              {{ shortPath(nodeId) }}
                            </button>
                            @if (!last) {
                              <span class="caption z-muted">→</span>
                            }
                          }
                        </div>
                      </div>
                    }
                  </div>
                }
              </z-panel>

              <!-- Architecture Findings -->
              <z-panel title="Architektur-Findings &amp; Empfehlungen" headingLevel="3">
                <div class="z-cluster" zPanelActions>
                  <z-badge [status]="findings().length > 0 ? 'warning' : 'success'">
                    {{ findings().length }} Hinweise
                  </z-badge>
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="refactoringAI()"
                    (click)="triggerAIRefactor()"
                  >
                    <z-icon name="auto_fix_high" size="sm" />
                    Mit KI refactoren
                  </button>
                </div>

                @if (findings().length === 0) {
                  <z-alert status="success" title="Keine kritischen Architektur-Findings" icon="verified">
                    Alle strukturellen Prüfungen liegen im gesunden Bereich.
                  </z-alert>
                } @else {
                  <div class="ga-scroll-list">
                    @for (f of findings(); track f.title + '-' + $index) {
                      <div
                        class="ga-card"
                        [class.ga-card--danger]="f.severity === 'critical'"
                        [class.ga-card--warning]="f.severity === 'warning'"
                        [class.ga-card--info]="f.severity !== 'critical' && f.severity !== 'warning'"
                      >
                        <div class="ga-row-head">
                          <div class="z-cluster">
                            <z-badge [status]="severityBadgeStatus(f.severity)">{{ f.severity }}</z-badge>
                            <z-badge status="neutral">{{ findingCategoryLabel(f.category) }}</z-badge>
                          </div>
                          <div class="z-cluster">
                            @if (f.nodes && f.nodes.length > 0) {
                              <button
                                zBtn="ghost"
                                size="sm"
                                type="button"
                                (click)="highlightFinding(f)"
                              >
                                <z-icon name="visibility" size="sm" />
                                Im Graph
                              </button>
                            }
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              [loading]="refactoringAI()"
                              (click)="triggerAIRefactor(f.title + ': ' + f.detail)"
                            >
                              <z-icon name="auto_fix_high" size="sm" />
                              Fix
                            </button>
                          </div>
                        </div>

                        <span class="title-sm">{{ f.title }}</span>
                        <p class="body-sm ga-muted-p">{{ f.detail }}</p>

                        @if (f.nodes && f.nodes.length > 0) {
                          <div class="ga-chip-list">
                            @for (nodeId of f.nodes.slice(0, 6); track nodeId) {
                              <button
                                type="button"
                                class="ga-chip-btn mono-sm"
                                (click)="onInspectNode(nodeId)"
                              >
                                {{ shortPath(nodeId) }}
                              </button>
                            }
                          </div>
                        }
                      </div>
                    }
                  </div>
                }
              </z-panel>
            </div>

            <!-- Git Churn x PageRank Danger-Hotspots -->
            <z-panel title="Git Churn × PageRank Danger-Hotspots" headingLevel="3">
              <div class="z-cluster" zPanelActions>
                <z-badge status="neutral">{{ hotspots().length }} Hotspots</z-badge>
              </div>

              @if (hotspots().length === 0) {
                <p class="body-sm ga-muted-p">
                  Keine Git-Hotspots erkannt. Stelle sicher, dass Git-Historie im Repository vorhanden ist.
                </p>
              } @else {
                <z-table-container ariaLabel="Danger-Hotspots nach Git Churn und PageRank">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Datei</th>
                        <th zNum>Commits</th>
                        <th zNum>Autoren</th>
                        <th zNum>PageRank</th>
                        <th zNum>Hotspot-Score</th>
                        <th>Risiko</th>
                        <th>Aktion</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (h of hotspots(); track h.nodeId) {
                        <tr>
                          <td>
                            <button
                              type="button"
                              class="ga-link-btn mono-sm"
                              (click)="onInspectNode(h.nodeId)"
                            >
                              {{ h.file || h.nodeId }}
                            </button>
                            <div class="caption z-muted">{{ h.subsystem }}</div>
                          </td>
                          <td zNum>{{ formatInt(h.commitCount) }}</td>
                          <td zNum>{{ formatInt(h.authorCount) }}</td>
                          <td zNum>{{ formatDecimal3(h.pageRank) }}</td>
                          <td zNum>{{ formatPercent(h.hotspotScore) }}</td>
                          <td>
                            <z-badge [status]="riskBadgeStatus(h.riskLevel)">
                              {{ riskLabel(h.riskLevel) }}
                            </z-badge>
                          </td>
                          <td>
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="highlightHotspot(h)"
                            >
                              <z-icon name="my_location" size="sm" />
                              Fokus
                            </button>
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }
            </z-panel>

            <!-- Temporal Coupling (CO_CHANGES_WITH) & Orphans -->
            <div class="ops-grid-equal">
              <!-- Temporal Coupling -->
              <z-panel title="Temporale Kopplung (CO_CHANGES_WITH)" headingLevel="3">
                <div class="z-cluster" zPanelActions>
                  <z-badge status="neutral">{{ coChanges().length }} Paare</z-badge>
                  @if (hiddenCouplingCount() > 0) {
                    <z-badge status="warning">
                      {{ hiddenCouplingCount() }} versteckte Kopplungen
                    </z-badge>
                  }
                </div>

                @if (coChanges().length === 0) {
                  <p class="body-sm ga-muted-p">
                    Keine signifikanten Co-Change-Paare in der Git-Historie gefunden.
                  </p>
                } @else {
                  <div class="ga-scroll-list">
                    @for (pair of coChanges(); track pair.fileA + '|' + pair.fileB) {
                      <div
                        class="ga-card ga-card--clickable"
                        [class.ga-card--warning]="!pair.hasCodeEdge"
                        role="button"
                        tabindex="0"
                        (click)="highlightCoChange(pair)"
                        (keydown.enter)="highlightCoChange(pair)"
                        (keydown.space)="$event.preventDefault(); highlightCoChange(pair)"
                      >
                        <div class="ga-row-head">
                          <div class="z-cluster">
                            <z-badge status="info">{{ formatInt(pair.coCommits) }} Co-Commits</z-badge>
                            <z-badge status="neutral">
                              Konfidenz: {{ formatConfidence(pair.confidence) }}&nbsp;%
                            </z-badge>
                          </div>
                          @if (!pair.hasCodeEdge) {
                            <z-badge status="warning" [dot]="true">Versteckte Kopplung</z-badge>
                          } @else {
                            <z-badge status="success">Code-Kante aktiv</z-badge>
                          }
                        </div>

                        <div class="ga-chain">
                          <button
                            type="button"
                            class="ga-chip-btn mono-sm"
                            (click)="$event.stopPropagation(); onInspectNode(pair.fileA)"
                          >
                            {{ shortPath(pair.fileA) }}
                          </button>
                          <span class="caption z-muted">⇄</span>
                          <button
                            type="button"
                            class="ga-chip-btn mono-sm"
                            (click)="$event.stopPropagation(); onInspectNode(pair.fileB)"
                          >
                            {{ shortPath(pair.fileB) }}
                          </button>
                        </div>
                      </div>
                    }
                  </div>
                }
              </z-panel>

              <!-- Orphan Candidates -->
              <z-panel title="Verwaiste Kandidaten (Orphans)" headingLevel="3">
                <div class="z-cluster" zPanelActions>
                  <z-badge [status]="orphans().length > 0 ? 'warning' : 'success'">
                    {{ orphans().length }} Kandidaten
                  </z-badge>
                </div>

                @if (orphans().length === 0) {
                  <z-alert status="success" title="Keine verwaisten Dateien entdeckt" icon="check_circle">
                    Alle relevanten Dateien sind im Abhängigkeitsgraphen eingebunden.
                  </z-alert>
                } @else {
                  <div class="ga-scroll-list">
                    @for (o of orphans(); track o.nodeId) {
                      <div class="ga-card">
                        <div class="ga-row-head">
                          <button
                            type="button"
                            class="ga-link-btn mono-sm"
                            (click)="onInspectNode(o.nodeId)"
                          >
                            {{ o.file || o.nodeId }}
                          </button>
                          <div class="z-cluster">
                            <z-badge status="neutral">{{ o.subsystem }}</z-badge>
                            @if (o.language) {
                              <z-badge status="info">{{ o.language }}</z-badge>
                            }
                          </div>
                        </div>
                        <div class="ga-row-head caption z-muted">
                          <span>{{ o.reason }}</span>
                          <span class="z-mono">Out-Grad: {{ o.outDegree }}</span>
                        </div>
                      </div>
                    }
                  </div>
                }
              </z-panel>
            </div>

            <!-- Subsystem Stability & Coupling Table -->
            <z-panel title="Subsystem-Stabilität &amp; Kopplung (Robert C. Martin Metriken)" headingLevel="3">
              <div class="z-cluster" zPanelActions>
                <z-badge status="neutral">{{ subsystems().length }} Subsysteme</z-badge>
              </div>

              @if (subsystems().length === 0) {
                <p class="body-sm ga-muted-p">Keine Subsystem-Metriken berechnet.</p>
              } @else {
                <z-table-container ariaLabel="Subsystem-Stabilität und Kopplung">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Subsystem</th>
                        <th zNum>Ca (Eingehend)</th>
                        <th zNum>Ce (Ausgehend)</th>
                        <th zNum>Instabilität</th>
                        <th zNum>Kohäsion</th>
                        <th>Top-Hub</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (sub of subsystems(); track sub.name) {
                        <tr>
                          <td>
                            <span class="title-sm z-mono">{{ sub.name }}</span>
                            <div class="caption z-muted">{{ formatInt(sub.nodeCount) }} Knoten</div>
                          </td>
                          <td zNum>{{ formatInt(sub.afferentCoupling) }}</td>
                          <td zNum>{{ formatInt(sub.efferentCoupling) }}</td>
                          <td zNum>
                            <z-badge [status]="instabilityBadgeStatus(sub.instability)">
                              {{ formatDecimal2(sub.instability) }}
                            </z-badge>
                          </td>
                          <td zNum>{{ formatRatioPercent(sub.cohesion) }}&nbsp;%</td>
                          <td>
                            @if (sub.topHub) {
                              <button
                                type="button"
                                class="ga-link-btn mono-sm"
                                (click)="onInspectNode(sub.topHub)"
                              >
                                {{ shortPath(sub.topHub) }}
                              </button>
                            } @else {
                              <span class="caption z-muted">—</span>
                            }
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }
            </z-panel>
          }
        </div>
      }

      <!-- ================================================================= -->
      <!-- VIEW 2: BLAST-RADIUS & IMPACT SIMULATOR                           -->
      <!-- ================================================================= -->
      @if (activeView() === 'impact') {
        <div class="z-stack">
          <z-panel title="Blast-Radius &amp; Change-Impact Simulator" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              @if (impactReport()) {
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  (click)="clearHighlights()"
                >
                  <z-icon name="layers_clear" size="sm" />
                  Graph-Markierung leeren
                </button>
              }
            </div>

            <div class="z-stack">
              <div class="ops-form-row">
                <z-field label="Ziele (Dateien, Symbole oder Routen — kommagetrennt)">
                  <input
                    zInput
                    type="text"
                    name="impactTargets"
                    placeholder="z. B. internal/api/server.go, AuthService, /api/workspaces"
                    [(ngModel)]="impactTargetsInput"
                    (keydown.enter)="runImpactAnalysis(false)"
                  />
                </z-field>

                <z-field label="Maximale Tiefe (Hops)">
                  <z-select>
                    <select
                      aria-label="Maximale Hop-Tiefe"
                      [ngModel]="impactMaxHops()"
                      (ngModelChange)="onMaxHopsChange($event)"
                    >
                      @for (hop of maxHopsOptions; track hop) {
                        <option [ngValue]="hop">{{ hop }} {{ hop === 1 ? 'Hop' : 'Hops' }}</option>
                      }
                    </select>
                  </z-select>
                </z-field>
              </div>

              @if (quickTargetSuggestions().length > 0) {
                <div class="ga-chip-list">
                  <span class="caption z-muted">Schnellauswahl (Top-Hubs):</span>
                  @for (node of quickTargetSuggestions(); track node.id) {
                    <button
                      type="button"
                      class="ga-chip-btn mono-sm"
                      (click)="appendImpactTarget(node.id)"
                    >
                      + {{ shortPath(node.id) }}
                    </button>
                  }
                </div>
              }

              <div class="z-cluster">
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="runningImpact()"
                  (click)="runImpactAnalysis(false)"
                >
                  <z-icon name="radar" size="sm" />
                  Impact analysieren
                </button>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [loading]="runningImpact()"
                  (click)="runImpactAnalysis(true)"
                >
                  <z-icon name="difference" size="sm" />
                  Aktuellen Git-Diff prüfen
                </button>
              </div>

              @if (impactError(); as err) {
                <z-alert status="danger" title="Impact-Analyse fehlgeschlagen" icon="error">
                  {{ err }}
                </z-alert>
              }
            </div>
          </z-panel>

          @if (impactReport(); as rep) {
            <!-- Impact KPI Strip -->
            <z-panel title="Blast-Radius Ergebnis" headingLevel="3">
              <div class="z-cluster" zPanelActions>
                <z-badge [status]="riskBadgeStatus(rep.riskLevel)" [dot]="true">
                  Risiko: {{ riskLabel(rep.riskLevel) }} ({{ rep.riskScore }}/100)
                </z-badge>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  (click)="emitImpactHighlights(rep)"
                >
                  <z-icon name="hub" size="sm" />
                  Auf Graph hervorheben
                </button>
              </div>

              <div class="z-stack">
                <z-metrics>
                  <z-metric
                    label="Risiko-Score"
                    [value]="formatInt(rep.riskScore)"
                    unit="/ 100"
                    [sub]="'Stufe: ' + riskLabel(rep.riskLevel)"
                    [percent]="rep.riskScore"
                  />
                  <z-metric
                    label="Direkt betroffen"
                    [value]="formatInt(rep.directCount)"
                    sub="Abstand 1 Hop"
                  />
                  <z-metric
                    label="Transitiv betroffen"
                    [value]="formatInt(rep.transitiveCount)"
                    [sub]="'Bis ' + rep.maxHops + ' Hops'"
                  />
                  <z-metric
                    label="Betroffene Routen"
                    [value]="formatInt((rep.affectedRoutes ?? []).length)"
                    sub="API / UI Endpunkte"
                  />
                  <z-metric
                    label="Betroffene Tests"
                    [value]="formatInt((rep.affectedTests ?? []).length)"
                    sub="Verknüpfte Test-Dateien"
                  />
                </z-metrics>

                @if (rep.summary) {
                  <z-alert [status]="riskAlertStatus(rep.riskLevel)" title="Zusammenfassung" icon="analytics">
                    {{ rep.summary }}
                  </z-alert>
                }

                @if ((rep.resolvedSeeds ?? []).length > 0) {
                  <div class="ga-chip-list">
                    <span class="caption z-muted">Aufgelöste Seed-Knoten:</span>
                    @for (seed of rep.resolvedSeeds ?? []; track seed.id) {
                      <button
                        type="button"
                        class="ga-chip-btn mono-sm"
                        (click)="onInspectNode(seed.id)"
                      >
                        <z-badge status="danger">Seed</z-badge>
                        {{ shortPath(seed.id) }}
                      </button>
                    }
                  </div>
                }

                @if ((rep.affectedSubsystems ?? []).length > 0) {
                  <div class="ga-chip-list">
                    <span class="caption z-muted">Betroffene Subsysteme:</span>
                    @for (sub of rep.affectedSubsystems ?? []; track sub) {
                      <z-badge status="neutral">{{ sub }}</z-badge>
                    }
                  </div>
                }
              </div>
            </z-panel>

            <!-- Affected Routes & Affected Tests -->
            <div class="ops-grid-equal">
              <z-panel title="Betroffene Routen" headingLevel="3">
                <z-badge zPanelActions [status]="(rep.affectedRoutes ?? []).length > 0 ? 'warning' : 'neutral'">
                  {{ (rep.affectedRoutes ?? []).length }}
                </z-badge>

                @if ((rep.affectedRoutes ?? []).length === 0) {
                  <p class="body-sm ga-muted-p">Keine betroffenen API- oder UI-Routen im Radius.</p>
                } @else {
                  <div class="ga-scroll-list">
                    @for (route of rep.affectedRoutes ?? []; track route.id) {
                      <button
                        type="button"
                        class="ga-card ga-card--clickable ga-card--info"
                        (click)="onInspectNode(route.id)"
                      >
                        <div class="ga-row-head">
                          <span class="mono-sm">{{ route.label || route.id }}</span>
                          <z-badge status="info">{{ route.subsystem }}</z-badge>
                        </div>
                        <span class="caption z-mono z-muted">{{ route.id }}</span>
                      </button>
                    }
                  </div>
                }
              </z-panel>

              <z-panel title="Betroffene Tests (Klick zum Inspizieren)" headingLevel="3">
                <z-badge zPanelActions [status]="(rep.affectedTests ?? []).length > 0 ? 'success' : 'neutral'">
                  {{ (rep.affectedTests ?? []).length }}
                </z-badge>

                @if ((rep.affectedTests ?? []).length === 0) {
                  <p class="body-sm ga-muted-p">Keine direkt verknüpften Test-Dateien im Blast-Radius gefunden.</p>
                } @else {
                  <div class="ga-scroll-list">
                    @for (testNode of rep.affectedTests ?? []; track testNode.id) {
                      <button
                        type="button"
                        class="ga-card ga-card--clickable ga-card--success"
                        (click)="onInspectNode(testNode.id)"
                      >
                        <div class="ga-row-head">
                          <span class="mono-sm">{{ testNode.file || testNode.label || testNode.id }}</span>
                          <z-badge status="success">Test</z-badge>
                        </div>
                        <span class="caption z-muted">{{ testNode.subsystem }} · Grad {{ testNode.degree }}</span>
                      </button>
                    }
                  </div>
                }
              </z-panel>
            </div>

            <!-- Co-Change Warnings & Recommended Test Commands -->
            <div class="ops-grid-equal">
              <z-panel title="Co-Change-Warnungen" headingLevel="3">
                <z-badge zPanelActions [status]="(rep.coChangeFiles ?? []).length > 0 ? 'warning' : 'neutral'">
                  {{ (rep.coChangeFiles ?? []).length }}
                </z-badge>

                @if ((rep.coChangeFiles ?? []).length === 0) {
                  <p class="body-sm ga-muted-p">Keine zusätzlichen temporären Co-Change-Warnungen.</p>
                } @else {
                  <div class="z-stack">
                    <p class="caption z-muted" style="margin: 0;">
                      Diese Dateien wurden in der Git-Historie häufig zusammen mit den Ziel-Dateien geändert:
                    </p>
                    <div class="ga-chip-list">
                      @for (file of rep.coChangeFiles ?? []; track file) {
                        <button
                          type="button"
                          class="ga-chip-btn mono-sm"
                          (click)="onInspectNode(file)"
                        >
                          <z-icon name="warning" size="sm" />
                          {{ file }}
                        </button>
                      }
                    </div>
                  </div>
                }
              </z-panel>

              <z-panel title="Empfohlene Test-Kommandos" headingLevel="3">
                @if ((rep.recommendedCommands ?? []).length > 1) {
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    zPanelActions
                    (click)="copyText((rep.recommendedCommands ?? []).join('\n'), 'Alle Test-Kommandos')"
                  >
                    <z-icon name="content_copy" size="sm" />
                    Alle kopieren
                  </button>
                }

                @if ((rep.recommendedCommands ?? []).length === 0) {
                  <p class="body-sm ga-muted-p">Keine spezifischen Test-Kommandos abgeleitet.</p>
                } @else {
                  <div class="ga-list">
                    @for (cmd of rep.recommendedCommands ?? []; track cmd) {
                      <div class="ga-cmd-row">
                        <code class="mono-sm ga-cmd-text">{{ cmd }}</code>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          (click)="copyText(cmd, 'Test-Kommando')"
                        >
                          <z-icon name="content_copy" size="sm" />
                          Kopieren
                        </button>
                      </div>
                    }
                  </div>
                }
              </z-panel>
            </div>

            <!-- Detailed Affected Nodes Table -->
            @if ((rep.affectedNodes ?? []).length > 0) {
              <z-panel title="Betroffene Knoten im Detail" headingLevel="3">
                <z-badge zPanelActions status="neutral">{{ (rep.affectedNodes ?? []).length }} Knoten</z-badge>
                <z-table-container ariaLabel="Betroffene Knoten der Blast-Radius-Analyse">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Knoten</th>
                        <th>Art</th>
                        <th zNum>Hops</th>
                        <th>Via</th>
                        <th zNum>Score</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (item of (rep.affectedNodes ?? []).slice(0, 60); track item.node.id + '-' + item.distance) {
                        <tr>
                          <td>
                            <button
                              type="button"
                              class="ga-link-btn mono-sm"
                              (click)="onInspectNode(item.node.id)"
                            >
                              {{ item.node.file || item.node.id }}
                            </button>
                          </td>
                          <td>
                            <z-badge [status]="impactKindBadgeStatus(item.impactKind)">
                              {{ impactKindLabel(item.impactKind) }}
                            </z-badge>
                          </td>
                          <td zNum>{{ item.distance }}</td>
                          <td class="mono-sm z-muted">{{ shortPath(item.via) }}</td>
                          <td zNum>{{ formatPercent(item.score) }}</td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              </z-panel>
            }
          }
        </div>
      }

      <!-- ================================================================= -->
      <!-- VIEW 3: SMART CONTEXT PACKER LAB & SYMBOL LOOKUP                  -->
      <!-- ================================================================= -->
      @if (activeView() === 'context') {
        <div class="z-stack">
          <!-- Context Packer Form -->
          <z-panel title="Smart Context Packer Lab" headingLevel="2">
            <div class="z-stack">
              <z-field label="Aufgabenbeschreibung (Task für den KI-Agenten)">
                <textarea
                  zInput
                  rows="3"
                  name="contextPackTask"
                  placeholder="z. B. Graph-Impact-Endpunkt um Co-Change-Gewichtung erweitern und Unit-Tests ergänzen"
                  [(ngModel)]="packTaskInput"
                ></textarea>
              </z-field>

              <div class="ops-form-row">
                <z-field label="Optionale Fokus-Dateien (kommagetrennt)">
                  <input
                    zInput
                    type="text"
                    name="contextPackFocus"
                    placeholder="z. B. internal/graph/impact.go, frontend/src/app/core/api.service.ts"
                    [(ngModel)]="packFocusFilesInput"
                  />
                </z-field>

                <z-field label="Token-Budget">
                  <z-select>
                    <select
                      aria-label="Token-Budget auswählen"
                      [ngModel]="packTokenBudget()"
                      (ngModelChange)="onTokenBudgetChange($event)"
                    >
                      @for (budget of tokenBudgetOptions; track budget) {
                        <option [ngValue]="budget">{{ formatInt(budget) }} Tokens</option>
                      }
                    </select>
                  </z-select>
                </z-field>
              </div>

              <div class="ga-check-group">
                <label class="ga-check-label body-sm">
                  <z-checkbox
                    [checked]="packIncludeSnippets()"
                    (checkedChange)="packIncludeSnippets.set($event)"
                    ariaLabel="Code-Auszüge einbetten"
                  />
                  <span>Code-Auszüge einbetten</span>
                </label>

                <label class="ga-check-label body-sm">
                  <z-checkbox
                    [checked]="packIncludeTests()"
                    (checkedChange)="packIncludeTests.set($event)"
                    ariaLabel="Tests einbeziehen"
                  />
                  <span>Tests einbeziehen</span>
                </label>
              </div>

              <div class="z-cluster">
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="packingContext()"
                  (click)="runContextPack()"
                >
                  <z-icon name="inventory_2" size="sm" />
                  Kontext optimal packen
                </button>

                @if (packResult(); as pr) {
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="copyText(pr.promptMarkdown, 'Prompt-Markdown')"
                  >
                    <z-icon name="content_copy" size="sm" />
                    Prompt-Markdown kopieren
                  </button>
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    (click)="highlightPackedFiles(pr)"
                  >
                    <z-icon name="hub" size="sm" />
                    Im Graph markieren
                  </button>
                }
              </div>

              @if (packError(); as err) {
                <z-alert status="danger" title="Context-Packer fehlgeschlagen" icon="error">
                  {{ err }}
                </z-alert>
              }
            </div>
          </z-panel>

          @if (packResult(); as pr) {
            <!-- Token Savings KPI Strip -->
            <z-panel title="Gepacktes Kontext-Budget &amp; Ersparnis" headingLevel="3">
              <div class="z-cluster" zPanelActions>
                <z-badge status="success" [dot]="true">
                  Ersparnis: {{ formatPercent(pr.savingsPercent) }}&nbsp;%
                </z-badge>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  (click)="copyText(pr.promptMarkdown, 'Prompt-Markdown')"
                >
                  <z-icon name="content_copy" size="sm" />
                  Prompt kopieren
                </button>
              </div>

              <div class="z-stack">
                <z-metrics>
                  <z-metric
                    label="Token-Budget"
                    [value]="formatInt(pr.tokenBudget)"
                    unit="Tokens"
                  />
                  <z-metric
                    label="Gepackte Tokens"
                    [value]="formatInt(pr.estimatedTokens)"
                    unit="Tokens"
                    [sub]="formatPercent(budgetUtilization(pr)) + '\u00a0% vom Budget'"
                    [percent]="budgetUtilization(pr)"
                  />
                  <z-metric
                    label="Vollständiges Repo"
                    [value]="formatInt(pr.fullRepoTokens)"
                    unit="Tokens"
                  />
                  <z-metric
                    label="Token-Ersparnis"
                    [value]="formatPercent(pr.savingsPercent)"
                    unit="%"
                    sub="gegenüber Voll-Repo"
                    [percent]="pr.savingsPercent"
                  />
                </z-metrics>

                @if ((pr.coChangeWarnings ?? []).length > 0) {
                  <z-alert status="warning" title="Temporale Co-Change-Hinweise" icon="warning">
                    Folgende Dateien ändern sich historisch oft mit:
                    <span class="z-mono">{{ (pr.coChangeWarnings ?? []).join(', ') }}</span>
                  </z-alert>
                }

                @if ((pr.relatedRoutes ?? []).length > 0 || (pr.relatedTests ?? []).length > 0) {
                  <div class="ga-chip-list">
                    @for (route of pr.relatedRoutes ?? []; track route) {
                      <z-badge status="info">Route: {{ route }}</z-badge>
                    }
                    @for (testFile of pr.relatedTests ?? []; track testFile) {
                      <z-badge status="success">Test: {{ shortPath(testFile) }}</z-badge>
                    }
                  </div>
                }

                <!-- Ranked Packed Files -->
                <div class="ga-list">
                  @for (f of pr.files ?? []; track f.nodeId; let idx = $index) {
                    <div class="ga-card ga-card--accent">
                      <div class="ga-row-head">
                        <div class="z-cluster">
                          <z-badge status="info">Rang {{ idx + 1 }}</z-badge>
                          <button
                            type="button"
                            class="ga-link-btn mono-sm"
                            (click)="onInspectNode(f.nodeId)"
                          >
                            {{ f.file || f.nodeId }}
                          </button>
                        </div>

                        <div class="z-cluster">
                          <z-badge status="neutral">{{ f.kind }}</z-badge>
                          <z-badge status="neutral">{{ f.subsystem }}</z-badge>
                          <z-badge status="success">
                            Relevanz: {{ formatPercent(f.relevanceScore) }}
                          </z-badge>
                          <z-badge status="info">
                            {{ formatInt(f.estimatedTokens) }}&nbsp;Tokens
                          </z-badge>
                        </div>
                      </div>

                      <p class="body-sm ga-muted-p">{{ f.reason }}</p>

                      @if (f.symbols && f.symbols.length > 0) {
                        <div class="ga-chip-list">
                          @for (sym of f.symbols.slice(0, 8); track sym) {
                            <button
                              type="button"
                              class="ga-chip-btn mono-sm"
                              (click)="quickLookupSymbol(sym)"
                            >
                              {{ sym }}
                            </button>
                          }
                        </div>
                      }

                      @if (f.excerpt) {
                        <z-disclosure
                          title="Code-Auszug anzeigen"
                          [summary]="formatInt(f.estimatedTokens) + '\u00a0Tokens'"
                        >
                          <pre class="ops-code-box mono-sm ga-wrap-code" style="margin-top: var(--space-2);">{{ f.excerpt }}</pre>
                        </z-disclosure>
                      }
                    </div>
                  }
                </div>

                @if (pr.promptMarkdown) {
                  <z-disclosure
                    title="Generiertes Prompt-Markdown anzeigen"
                    [summary]="formatInt(pr.estimatedTokens) + '\u00a0Tokens'"
                  >
                    <div class="z-stack" style="padding-top: var(--space-2);">
                      <div class="z-cluster">
                        <button
                          zBtn="secondary"
                          size="sm"
                          type="button"
                          (click)="copyText(pr.promptMarkdown, 'Prompt-Markdown')"
                        >
                          <z-icon name="content_copy" size="sm" />
                          Markdown kopieren
                        </button>
                      </div>
                      <pre class="ops-code-box mono-sm ga-wrap-code">{{ pr.promptMarkdown }}</pre>
                    </div>
                  </z-disclosure>
                }
              </div>
            </z-panel>
          }

          <!-- 1-Click Symbol Lookup Panel -->
          <z-panel title="1-Klick Symbol-Suche (Definition, Callers, Callees &amp; Tests)" headingLevel="2">
            <div class="z-stack">
              <div class="ops-inline-input">
                <input
                  zInput
                  type="text"
                  name="symbolLookupQuery"
                  aria-label="Symbolname suchen"
                  placeholder="Symbolname eingeben, z. B. BuildCodeGraph, ApiService, AnalyzeImpact"
                  [(ngModel)]="symbolQueryInput"
                  (keydown.enter)="runSymbolLookup()"
                />
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="lookingUpSymbol()"
                  (click)="runSymbolLookup()"
                >
                  <z-icon name="manage_search" size="sm" />
                  Symbol suchen
                </button>
              </div>

              @if (quickSymbolSuggestions().length > 0) {
                <div class="ga-chip-list">
                  <span class="caption z-muted">1-Klick Top-Symbole:</span>
                  @for (sym of quickSymbolSuggestions(); track sym) {
                    <button
                      type="button"
                      class="ga-chip-btn mono-sm"
                      (click)="quickLookupSymbol(sym)"
                    >
                      {{ sym }}
                    </button>
                  }
                </div>
              }

              @if (symbolError(); as err) {
                <z-alert status="danger" title="Symbol-Suche fehlgeschlagen" icon="error">
                  {{ err }}
                </z-alert>
              }

              @if (symbolResult(); as sr) {
                @if (!sr.found && (sr.matches ?? []).length === 0) {
                  <z-alert status="neutral" title="Kein passendes Symbol gefunden" icon="search_off">
                    Für „{{ sr.query }}“ wurden keine Definitionen im aktuellen Graph gefunden.
                  </z-alert>
                } @else {
                  <div class="z-stack">
                    <div class="ga-row-head">
                      <div class="z-cluster">
                        <z-badge status="success">{{ (sr.matches ?? []).length }} Definitionen</z-badge>
                        <z-badge status="info">{{ (sr.callers ?? []).length }} Callers</z-badge>
                        <z-badge status="neutral">{{ (sr.callees ?? []).length }} Callees</z-badge>
                        <z-badge status="success">{{ (sr.tests ?? []).length }} Tests</z-badge>
                      </div>
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        (click)="highlightSymbolResult(sr)"
                      >
                        <z-icon name="hub" size="sm" />
                        Auf Graph markieren
                      </button>
                    </div>

                    <!-- Exact file:line definitions -->
                    <div class="ga-list">
                      @for (m of sr.matches ?? []; track m.file + ':' + m.line + ':' + m.name) {
                        <div class="ga-card ga-card--accent">
                          <div class="ga-row-head">
                            <div class="z-cluster">
                              <span class="title-sm z-mono">{{ m.name }}</span>
                              <z-badge status="info">{{ m.kind }}</z-badge>
                              @if (m.exported) {
                                <z-badge status="success">exported</z-badge>
                              }
                              @if (m.receiver) {
                                <z-badge status="neutral">{{ m.receiver }}</z-badge>
                              }
                            </div>
                            <button
                              type="button"
                              class="ga-chip-btn mono-sm"
                              (click)="onInspectNode(m.file)"
                            >
                              {{ m.file }}:{{ m.line }}
                            </button>
                          </div>
                          @if (m.signature) {
                            <code class="mono-sm z-muted ga-wrap-code">{{ m.signature }}</code>
                          }
                        </div>
                      }
                    </div>

                    <!-- Callers / Callees / Owners / Tests -->
                    <div class="ga-symbol-grid">
                      <div class="ga-symbol-col">
                        <span class="title-sm">Callers ({{ (sr.callers ?? []).length }})</span>
                        @if ((sr.callers ?? []).length === 0) {
                          <span class="caption z-muted">Keine eingehenden Aufrufer erfasst.</span>
                        } @else {
                          <div class="ga-chip-list">
                            @for (c of sr.callers ?? []; track c.id) {
                              <button
                                type="button"
                                class="ga-chip-btn mono-sm"
                                (click)="onInspectNode(c.id)"
                              >
                                {{ shortPath(c.id) }}
                              </button>
                            }
                          </div>
                        }
                      </div>

                      <div class="ga-symbol-col">
                        <span class="title-sm">Callees ({{ (sr.callees ?? []).length }})</span>
                        @if ((sr.callees ?? []).length === 0) {
                          <span class="caption z-muted">Keine ausgehenden Aufrufe erfasst.</span>
                        } @else {
                          <div class="ga-chip-list">
                            @for (c of sr.callees ?? []; track c.id) {
                              <button
                                type="button"
                                class="ga-chip-btn mono-sm"
                                (click)="onInspectNode(c.id)"
                              >
                                {{ shortPath(c.id) }}
                              </button>
                            }
                          </div>
                        }
                      </div>

                      <div class="ga-symbol-col">
                        <span class="title-sm">Eigentümer-Knoten ({{ (sr.ownerNodes ?? []).length }})</span>
                        @if ((sr.ownerNodes ?? []).length === 0) {
                          <span class="caption z-muted">Keine Eigentümer-Dateien zugeordnet.</span>
                        } @else {
                          <div class="ga-chip-list">
                            @for (o of sr.ownerNodes ?? []; track o.id) {
                              <button
                                type="button"
                                class="ga-chip-btn mono-sm"
                                (click)="onInspectNode(o.id)"
                              >
                                {{ shortPath(o.id) }}
                              </button>
                            }
                          </div>
                        }
                      </div>

                      <div class="ga-symbol-col">
                        <span class="title-sm">Verknüpfte Tests ({{ (sr.tests ?? []).length }})</span>
                        @if ((sr.tests ?? []).length === 0) {
                          <span class="caption z-muted">Keine verknüpften Test-Dateien gefunden.</span>
                        } @else {
                          <div class="ga-chip-list">
                            @for (t of sr.tests ?? []; track t.id) {
                              <button
                                type="button"
                                class="ga-chip-btn mono-sm"
                                (click)="onInspectNode(t.id)"
                              >
                                {{ shortPath(t.id) }}
                              </button>
                            }
                          </div>
                        }
                      </div>
                    </div>
                  </div>
                }
              }
            </div>
          </z-panel>
        </div>
      }
    </div>
  `,
})
export class GraphAnalyticsComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly graph = input<CodeGraphSummary | null>(null);

  readonly highlightNodes = output<{ seeds: string[]; affected: string[] }>();
  readonly inspectNode = output<string>();

  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  readonly subViewOptions = SUB_VIEW_OPTIONS;
  readonly maxHopsOptions = MAX_HOPS_OPTIONS;
  readonly tokenBudgetOptions = TOKEN_BUDGET_OPTIONS;

  readonly activeView = signal<AnalyticsSubView>('architecture');

  // View 1: Architecture Analytics state
  readonly fetchedAnalytics = signal<GraphAnalytics | null>(null);
  readonly loadingAnalytics = signal<boolean>(false);
  readonly analyticsError = signal<string>('');
  readonly refactoringAI = signal<boolean>(false);
  readonly refactorJobId = signal<string>('');

  // View 2: Impact Simulator state
  impactTargetsInput = '';
  readonly impactMaxHops = signal<number>(3);
  readonly runningImpact = signal<boolean>(false);
  readonly impactError = signal<string>('');
  readonly impactReport = signal<GraphImpactReport | null>(null);

  // View 3: Smart Context Packer & Symbol Lookup state
  packTaskInput = '';
  packFocusFilesInput = '';
  readonly packTokenBudget = signal<number>(4000);
  readonly packIncludeSnippets = signal<boolean>(true);
  readonly packIncludeTests = signal<boolean>(true);
  readonly packingContext = signal<boolean>(false);
  readonly packError = signal<string>('');
  readonly packResult = signal<GraphContextPackResult | null>(null);

  symbolQueryInput = '';
  readonly lookingUpSymbol = signal<boolean>(false);
  readonly symbolError = signal<string>('');
  readonly symbolResult = signal<GraphSymbolLookupResult | null>(null);

  private analyticsRequestSeq = 0;

  private readonly intFmt = new Intl.NumberFormat('de-DE');
  private readonly dec1Fmt = new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 0,
    maximumFractionDigits: 1,
  });
  private readonly dec2Fmt = new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
  private readonly dec3Fmt = new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 3,
    maximumFractionDigits: 3,
  });

  readonly effectiveAnalytics = computed<GraphAnalytics | null>(() => {
    return this.fetchedAnalytics() ?? this.graph()?.analytics ?? null;
  });

  readonly cycles = computed<DependencyCycle[]>(() => this.effectiveAnalytics()?.cycles ?? []);
  readonly hotspots = computed<GitHotspot[]>(() => this.effectiveAnalytics()?.hotspots ?? []);
  readonly coChanges = computed<CoChangePair[]>(() => this.effectiveAnalytics()?.coChanges ?? []);
  readonly subsystems = computed<SubsystemMetric[]>(() => this.effectiveAnalytics()?.subsystems ?? []);
  readonly orphans = computed<OrphanCandidate[]>(() => this.effectiveAnalytics()?.orphans ?? []);
  readonly findings = computed<ArchitectureFinding[]>(() => this.effectiveAnalytics()?.findings ?? []);

  readonly hiddenCouplingCount = computed(() => {
    return this.coChanges().filter((c) => !c.hasCodeEdge).length;
  });

  readonly quickTargetSuggestions = computed<GraphNode[]>(() => {
    const g = this.graph();
    if (!g) return [];
    const source = (g.godNodes && g.godNodes.length > 0 ? g.godNodes : g.nodes) ?? [];
    return source.slice(0, 6);
  });

  readonly quickSymbolSuggestions = computed<string[]>(() => {
    const g = this.graph();
    if (!g) return [];
    const out: string[] = [];
    const seen = new Set<string>();
    const candidates = [...(g.godNodes ?? []), ...(g.nodes ?? []).slice(0, 20)];
    for (const node of candidates) {
      for (const sym of node.symbols ?? []) {
        const clean = sym.trim();
        if (!clean || seen.has(clean)) continue;
        seen.add(clean);
        out.push(clean);
        if (out.length >= 8) return out;
      }
      for (const def of node.symbolDefs ?? []) {
        const clean = def.name.trim();
        if (!clean || seen.has(clean)) continue;
        seen.add(clean);
        out.push(clean);
        if (out.length >= 8) return out;
      }
    }
    return out;
  });

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const layer = this.layerId();
      untracked(() => {
        this.refactorJobId.set('');
        this.impactReport.set(null);
        this.impactError.set('');
        this.packResult.set(null);
        this.packError.set('');
        this.symbolResult.set(null);
        this.symbolError.set('');
        const embedded = this.graph()?.analytics ?? null;
        this.fetchedAnalytics.set(embedded);
        if (wsId) {
          void this.loadAnalytics(wsId, layer);
        }
      });
    });

    effect(() => {
      const embedded = this.graph()?.analytics ?? null;
      if (embedded) {
        untracked(() => {
          if (!this.fetchedAnalytics()) {
            this.fetchedAnalytics.set(embedded);
          }
        });
      }
    });
  }

  onViewChange(value: string): void {
    if (value === 'architecture' || value === 'impact' || value === 'context') {
      this.activeView.set(value);
    }
  }

  onMaxHopsChange(value: number | string): void {
    const num = Number(value);
    if (Number.isFinite(num) && num >= 1 && num <= 5) {
      this.impactMaxHops.set(num);
    }
  }

  onTokenBudgetChange(value: number | string): void {
    const num = Number(value);
    if (Number.isFinite(num) && num > 0) {
      this.packTokenBudget.set(num);
    }
  }

  // --- View 1: Architecture Analytics & AI Refactor ---

  async loadAnalytics(
    wsId = this.workspaceId(),
    layer = this.layerId(),
  ): Promise<void> {
    if (!wsId) return;
    const reqId = ++this.analyticsRequestSeq;
    this.loadingAnalytics.set(true);
    this.analyticsError.set('');
    try {
      const res = await this.api.getGraphAnalytics(wsId, layer);
      if (reqId !== this.analyticsRequestSeq) return;
      this.fetchedAnalytics.set(res);
    } catch (err: unknown) {
      if (reqId !== this.analyticsRequestSeq) return;
      if (!this.graph()?.analytics) {
        this.analyticsError.set(
          this.extractError(err, 'Graph-Analytics konnten nicht geladen werden.'),
        );
      }
    } finally {
      if (reqId === this.analyticsRequestSeq) {
        this.loadingAnalytics.set(false);
      }
    }
  }

  async triggerAIRefactor(focus?: string): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.refactoringAI.set(true);
    try {
      const res = await this.api.refactorGraphFindingsWithAI(wsId, {
        focus: focus || undefined,
        layer: this.layerId() || undefined,
      });
      if (wsId === this.workspaceId()) this.refactorJobId.set(res.job.id);
      this.toast.success(
        `KI-Architektur-Refactoring gestartet (Job ${res.job.id}) — Fortschritt im Mission Control.`,
      );
    } catch (err: unknown) {
      this.toast.error(
        this.extractError(err, 'KI-Architektur-Refactoring konnte nicht gestartet werden.'),
      );
    } finally {
      this.refactoringAI.set(false);
    }
  }

  highlightCycle(cycle: DependencyCycle): void {
    const nodes = cycle.nodes ?? [];
    if (nodes.length === 0) return;
    this.highlightNodes.emit({
      seeds: [nodes[0]],
      affected: nodes,
    });
    this.toast.info(`Zyklus ${cycle.id} (${nodes.length} Knoten) im Graph hervorgehoben`);
  }

  highlightHotspot(hotspot: GitHotspot): void {
    this.highlightNodes.emit({
      seeds: [hotspot.nodeId],
      affected: [],
    });
    this.inspectNode.emit(hotspot.nodeId);
  }

  highlightCoChange(pair: CoChangePair): void {
    this.highlightNodes.emit({
      seeds: [pair.fileA, pair.fileB],
      affected: [],
    });
    this.toast.info(`Co-Change-Paar im Graph hervorgehoben`);
  }

  highlightFinding(finding: ArchitectureFinding): void {
    const nodes = finding.nodes ?? [];
    if (nodes.length === 0) return;
    this.highlightNodes.emit({
      seeds: [nodes[0]],
      affected: nodes,
    });
  }

  onInspectNode(nodeId: string): void {
    if (!nodeId) return;
    this.inspectNode.emit(nodeId);
  }

  clearHighlights(): void {
    this.highlightNodes.emit({ seeds: [], affected: [] });
  }

  // --- View 2: Blast-Radius & Impact Simulator ---

  appendImpactTarget(target: string): void {
    const existing = this.parseCsv(this.impactTargetsInput);
    if (!existing.includes(target)) {
      existing.push(target);
      this.impactTargetsInput = existing.join(', ');
    }
  }

  async runImpactAnalysis(useGitDiff: boolean): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const targets = this.parseCsv(this.impactTargetsInput);
    if (!useGitDiff && targets.length === 0) {
      this.toast.warning('Bitte mindestens ein Ziel angeben oder „Aktuellen Git-Diff prüfen“ nutzen.');
      return;
    }

    this.runningImpact.set(true);
    this.impactError.set('');
    try {
      const report = await this.api.analyzeGraphImpact(wsId, {
        targets: useGitDiff ? undefined : targets,
        useGitDiff,
        maxHops: this.impactMaxHops(),
        layer: this.layerId() || undefined,
      });
      if (wsId !== this.workspaceId()) return;
      this.impactReport.set(report);
      this.emitImpactHighlights(report);
      this.toast.success(
        `Impact analysiert: ${report.directCount} direkt, ${report.transitiveCount} transitiv · Risiko ${this.riskLabel(report.riskLevel)}`,
      );
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Blast-Radius-Analyse fehlgeschlagen.');
      this.impactError.set(msg);
      this.toast.error(msg);
    } finally {
      this.runningImpact.set(false);
    }
  }

  emitImpactHighlights(report: GraphImpactReport): void {
    const seeds = (report.resolvedSeeds ?? []).map((n) => n.id);
    const affected = [
      ...(report.affectedNodes ?? []).map((item) => item.node.id),
      ...(report.affectedRoutes ?? []).map((r) => r.id),
      ...(report.affectedTests ?? []).map((t) => t.id),
    ];
    this.highlightNodes.emit({
      seeds,
      affected: Array.from(new Set(affected)),
    });
  }

  // --- View 3: Smart Context Packer & Symbol Lookup ---

  async runContextPack(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const task = this.packTaskInput.trim();
    if (!task) {
      this.toast.warning('Bitte eine Aufgabenbeschreibung für den Context Packer eingeben.');
      return;
    }

    const focusFiles = this.parseCsv(this.packFocusFilesInput);

    this.packingContext.set(true);
    this.packError.set('');
    try {
      const res = await this.api.packGraphContext(wsId, {
        task,
        focusFiles: focusFiles.length > 0 ? focusFiles : undefined,
        maxTokens: this.packTokenBudget(),
        includeSnippets: this.packIncludeSnippets(),
        includeTests: this.packIncludeTests(),
        layer: this.layerId() || undefined,
      });
      if (wsId !== this.workspaceId()) return;
      this.packResult.set(res);
      this.highlightPackedFiles(res);
      this.toast.success(
        `${(res.files ?? []).length} Dateien gepackt (${this.formatInt(res.estimatedTokens)}\u00a0Tokens · ${this.formatPercent(res.savingsPercent)}\u00a0% Ersparnis)`,
      );
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Smart Context Packer fehlgeschlagen.');
      this.packError.set(msg);
      this.toast.error(msg);
    } finally {
      this.packingContext.set(false);
    }
  }

  highlightPackedFiles(res: GraphContextPackResult): void {
    const ids = (res.files ?? []).map((f) => f.nodeId).filter(Boolean);
    if (ids.length === 0) return;
    this.highlightNodes.emit({
      seeds: ids.slice(0, 3),
      affected: ids,
    });
  }

  quickLookupSymbol(sym: string): void {
    this.symbolQueryInput = sym;
    void this.runSymbolLookup();
  }

  async runSymbolLookup(): Promise<void> {
    const wsId = this.workspaceId();
    const query = this.symbolQueryInput.trim();
    if (!wsId) return;
    if (!query) {
      this.toast.warning('Bitte einen Symbolnamen eingeben.');
      return;
    }

    this.lookingUpSymbol.set(true);
    this.symbolError.set('');
    try {
      const res = await this.api.lookupGraphSymbol(wsId, query, this.layerId());
      if (wsId !== this.workspaceId()) return;
      this.symbolResult.set(res);
      if (res.found) {
        this.highlightSymbolResult(res);
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Symbol-Suche fehlgeschlagen.');
      this.symbolError.set(msg);
      this.toast.error(msg);
    } finally {
      this.lookingUpSymbol.set(false);
    }
  }

  highlightSymbolResult(res: GraphSymbolLookupResult): void {
    const seeds = (res.ownerNodes ?? []).map((n) => n.id);
    const affected = [
      ...(res.callers ?? []).map((n) => n.id),
      ...(res.callees ?? []).map((n) => n.id),
      ...(res.tests ?? []).map((n) => n.id),
    ];
    this.highlightNodes.emit({
      seeds,
      affected: Array.from(new Set(affected)),
    });
  }

  async copyText(text: string, label: string): Promise<void> {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      this.toast.success(`${label} in die Zwischenablage kopiert`);
    } catch {
      this.toast.error(`${label} konnte nicht kopiert werden.`);
    }
  }

  // --- Formatting & Status Helpers ---

  budgetUtilization(res: GraphContextPackResult): number {
    if (!res.tokenBudget || res.tokenBudget <= 0) return 0;
    return Math.min(100, (res.estimatedTokens / res.tokenBudget) * 100);
  }

  healthBadgeStatus(score: number): ZBadgeStatus {
    if (score >= 80) return 'success';
    if (score >= 60) return 'info';
    if (score >= 40) return 'warning';
    return 'danger';
  }

  riskBadgeStatus(level: string): ZBadgeStatus {
    switch (level) {
      case 'critical':
        return 'danger';
      case 'high':
        return 'warning';
      case 'medium':
        return 'info';
      case 'low':
        return 'success';
      default:
        return 'neutral';
    }
  }

  riskAlertStatus(level: string): ZAlertStatus {
    if (level === 'critical') return 'danger';
    if (level === 'high') return 'warning';
    if (level === 'low') return 'success';
    return 'info';
  }

  riskLabel(level: string): string {
    switch (level) {
      case 'critical':
        return 'Kritisch';
      case 'high':
        return 'Hoch';
      case 'medium':
        return 'Mittel';
      case 'low':
        return 'Niedrig';
      default:
        return level || 'Unbekannt';
    }
  }

  severityBadgeStatus(sev: string): ZBadgeStatus {
    if (sev === 'critical') return 'danger';
    if (sev === 'warning') return 'warning';
    return 'info';
  }

  findingCategoryLabel(cat: string): string {
    switch (cat) {
      case 'cycle':
        return 'Zyklus';
      case 'hotspot':
        return 'Hotspot';
      case 'coupling':
        return 'Kopplung';
      case 'orphan':
        return 'Verwaist';
      case 'god_node':
        return 'God-Node';
      default:
        return cat;
    }
  }

  instabilityBadgeStatus(instability: number): ZBadgeStatus {
    if (instability >= 0.8) return 'warning';
    if (instability <= 0.25) return 'success';
    return 'info';
  }

  impactKindBadgeStatus(kind: string): ZBadgeStatus {
    switch (kind) {
      case 'direct':
        return 'danger';
      case 'route':
        return 'info';
      case 'test':
        return 'success';
      case 'co_change':
        return 'warning';
      default:
        return 'neutral';
    }
  }

  impactKindLabel(kind: string): string {
    switch (kind) {
      case 'direct':
        return 'Direkt';
      case 'transitive':
        return 'Transitiv';
      case 'test':
        return 'Test';
      case 'route':
        return 'Route';
      case 'co_change':
        return 'Co-Change';
      default:
        return kind;
    }
  }

  shortPath(id: string): string {
    if (!id) return '—';
    const parts = id.split('/');
    return parts.length > 2 ? `…/${parts.slice(-2).join('/')}` : id;
  }

  formatInt(value: number | undefined | null): string {
    if (value === undefined || value === null || !Number.isFinite(value)) return '0';
    return this.intFmt.format(Math.round(value));
  }

  formatPercent(value: number | undefined | null): string {
    if (value === undefined || value === null || !Number.isFinite(value)) return '0';
    return this.dec1Fmt.format(value);
  }

  formatDecimal2(value: number | undefined | null): string {
    if (value === undefined || value === null || !Number.isFinite(value)) return '0,00';
    return this.dec2Fmt.format(value);
  }

  formatDecimal3(value: number | undefined | null): string {
    if (value === undefined || value === null || !Number.isFinite(value)) return '0,000';
    return this.dec3Fmt.format(value);
  }

  formatConfidence(value: number | undefined | null): string {
    if (value === undefined || value === null || !Number.isFinite(value)) return '0';
    const pct = value <= 1 ? value * 100 : value;
    return this.dec1Fmt.format(pct);
  }

  formatRatioPercent(value: number | undefined | null): string {
    if (value === undefined || value === null || !Number.isFinite(value)) return '0';
    const pct = value <= 1 ? value * 100 : value;
    return this.dec1Fmt.format(pct);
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

  private parseCsv(raw: string): string[] {
    return raw
      .split(/[\n,;]+/)
      .map((s) => s.trim())
      .filter(Boolean);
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
