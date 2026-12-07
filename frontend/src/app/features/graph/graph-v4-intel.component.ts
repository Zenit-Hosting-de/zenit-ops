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
  ZAlertAction,
  ZBadge,
  ZBadgeStatus,
  ZButton,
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
  BackgroundAlert,
  BackgroundIntelReport,
  CallChainPath,
  CallChainReport,
  CodeGraphSummary,
  ContractDriftReport,
  ContractLink,
  GQLPreset,
  GQLResult,
  GraphEdge,
  GraphNode,
  TaskExecutionPlan,
} from '../../core/models';
import {
  ExtendedContractDriftReport,
  ExtendedContractLink,
} from '../../core/graph-intel-api.service';

type IntelSubView = 'gql' | 'contracts' | 'planner' | 'intel';

const DEFAULT_GQL_QUERY = 'kind:file !has:TESTS degree:>4 sort:pagerank limit:20';

const INTEL_VIEW_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'gql', label: 'GQL-Abfrage' },
  { value: 'contracts', label: 'API-Contract-Drift' },
  { value: 'planner', label: 'KI-Aufgaben-Planer' },
  { value: 'intel', label: 'Background-Intel & Call-Chains' },
];

const PLAN_MAX_STEPS_OPTIONS: readonly number[] = [8, 12, 16, 25];
const CALL_CHAIN_MAX_PATHS_OPTIONS: readonly number[] = [1, 2, 3, 4, 5];

@Component({
  selector: 'app-graph-v4-intel',
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZSelect,
    ZSegment,
    ZAlert,
    ZAlertAction,
    ZDisclosure,
    ZEmptyState,
    ZMetrics,
    ZMetric,
    ZIcon,
    ZTableContainer,
    ZTable,
    ZNum,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gv4-shell {
      display: grid;
      gap: var(--space-4);
      min-width: 0;
    }

    .gv4-nav-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .gv4-row-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .gv4-muted-p {
      margin: 0;
      color: var(--text-muted);
      word-break: break-word;
    }

    .gv4-query-bar {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 820px) {
      .gv4-query-bar {
        grid-template-columns: minmax(0, 1fr) auto;
      }
    }

    .gv4-preset-grid {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-2);
    }

    .gv4-preset-chip {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      color: var(--text);
      text-align: left;
      cursor: pointer;
      max-width: 100%;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .gv4-preset-chip:hover {
      background: var(--surface-hover);
      border-color: var(--accent);
    }

    .gv4-preset-chip--active {
      background: var(--accent-subtle);
      border-color: var(--accent);
    }

    .gv4-preset-chip__name {
      font-weight: 600;
    }

    .gv4-chip-list {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .gv4-chip-btn {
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
      word-break: break-word;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .gv4-chip-btn:hover {
      background: var(--surface-hover);
      border-color: var(--accent);
    }

    .gv4-term-pill {
      display: inline-flex;
      align-items: center;
      padding: var(--space-1) var(--space-2);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text-muted);
    }

    .gv4-link-btn {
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

    .gv4-link-btn:hover {
      color: var(--accent-text);
    }

    .gv4-click-row {
      cursor: pointer;
      transition: background-color 120ms ease;
    }

    .gv4-click-row:hover {
      background: var(--surface-hover);
    }

    .gv4-danger-box {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--danger);
      border-left: 3px solid var(--danger);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .gv4-warning-box {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--warning);
      border-left: 3px solid var(--warning);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .gv4-list {
      display: grid;
      gap: var(--space-3);
      min-width: 0;
    }

    .gv4-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .gv4-card--accent {
      border-left-color: var(--accent);
    }

    .gv4-card--info {
      border-left-color: var(--info);
    }

    .gv4-card--success {
      border-left-color: var(--success);
    }

    .gv4-card--warning {
      border-left-color: var(--warning);
    }

    .gv4-card--danger {
      border-left-color: var(--danger);
    }

    .gv4-cmd-row {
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

    .gv4-cmd-code {
      word-break: break-all;
      color: var(--text);
    }

    .gv4-chain-flow {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .gv4-chain-edge {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      color: var(--text-muted);
    }

    .gv4-code-pre {
      margin: 0;
      padding: var(--space-4);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      overflow: auto;
      max-height: calc(var(--space-9) * 5);
      white-space: pre;
      color: var(--text);
    }

    .gv4-search-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-end;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .gv4-search-field {
      flex: 1 1 260px;
      min-width: 0;
    }

    .gv4-cell-stack {
      display: grid;
      gap: var(--space-1);
      min-width: 0;
    }

    .gv4-mono-break {
      word-break: break-word;
    }
  `,
  template: `
    <div class="gv4-shell">
      <!-- Top v4 Intelligence Sub-View Navigation -->
      <div class="gv4-nav-bar">
        <z-segment
          ariaLabel="Graph-Engine v4 Intelligence Bereiche"
          [options]="intelViewOptions"
          [value]="activeView()"
          (valueChange)="onViewChange($event)"
        />

        <div class="z-cluster">
          @if (contractReport(); as cr) {
            <z-badge [status]="gradeBadgeStatus(cr.healthGrade)" [dot]="true">
              Contracts: {{ cr.healthGrade || '—' }} ({{ formatInt(cr.coveragePercent) }} %)
            </z-badge>
            @if (methodMismatchCount(cr) > 0) {
              <z-badge status="danger" [dot]="true">
                {{ formatInt(methodMismatchCount(cr)) }} Method-Mismatch{{ methodMismatchCount(cr) === 1 ? '' : 'es' }}
              </z-badge>
            }
          }
          @if (bgIntelReport(); as bi) {
            <z-badge [status]="healthBadgeStatus(bi.healthScore)" [dot]="true">
              Intel: {{ bi.healthGrade || '—' }} ({{ (bi.alerts ?? []).length }} Alerts)
            </z-badge>
          }
          <button
            zBtn="ghost"
            size="sm"
            type="button"
            [loading]="isActiveViewLoading()"
            (click)="refreshActiveView()"
          >
            <z-icon name="refresh" size="sm" />
            Aktualisieren
          </button>
        </div>
      </div>

      <!-- ================================================================= -->
      <!-- VIEW 1: GQL-ABFRAGE (STRUCTURED GRAPH QUERY LANGUAGE)             -->
      <!-- ================================================================= -->
      @if (activeView() === 'gql') {
        <div class="z-stack">
          <z-panel title="GQL-Abfrage (Graph Query Language)" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              @if (gqlResult(); as res) {
                <z-badge status="info">{{ formatInt(res.durationUs) }} µs</z-badge>
                <z-badge [status]="res.totalMatch > 0 ? 'success' : 'neutral'">
                  {{ formatInt(res.totalMatch) }} Treffer
                </z-badge>
              }
            </div>

            <div class="z-stack">
              <div class="gv4-query-bar">
                <z-field label="Strukturierte GQL-Abfrage">
                  <input
                    zInput
                    type="text"
                    name="gqlQuery"
                    class="mono-sm"
                    placeholder="kind:file !has:TESTS degree:>4 sort:pagerank limit:20"
                    [(ngModel)]="gqlQueryInput"
                    (keydown.enter)="runGQL()"
                  />
                </z-field>

                <div class="z-cluster">
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [loading]="loadingGql()"
                    (click)="runGQL()"
                  >
                    <z-icon name="play_arrow" size="sm" />
                    Ausführen
                  </button>
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    [disabled]="loadingGql()"
                    (click)="resetGqlQuery()"
                  >
                    Standard
                  </button>
                </div>
              </div>

              <span class="caption z-muted">
                Filter: <span class="mono-sm">kind:</span>, <span class="mono-sm">subsystem:</span>,
                <span class="mono-sm">lang:</span>, <span class="mono-sm">has:TESTS</span>,
                <span class="mono-sm">!has:TESTS</span>, <span class="mono-sm">degree:&gt;N</span>,
                <span class="mono-sm">pagerank:&gt;N</span>, <span class="mono-sm">complexity:&gt;N</span>,
                <span class="mono-sm">commits:&gt;N</span>, <span class="mono-sm">sort:</span>,
                <span class="mono-sm">limit:</span>
              </span>

              <!-- 8 Backend GQL Presets -->
              @if (gqlPresets().length > 0) {
                <div class="z-stack">
                  <span class="caption z-muted">
                    Schnell-Presets ({{ gqlPresets().length }} Abfragen aus dem Backend):
                  </span>
                  <div class="gv4-preset-grid">
                    @for (preset of gqlPresets(); track preset.id) {
                      <button
                        type="button"
                        class="gv4-preset-chip"
                        [class.gv4-preset-chip--active]="isPresetActive(preset)"
                        [title]="preset.description + ' — ' + preset.query"
                        (click)="applyGqlPreset(preset)"
                      >
                        <z-badge [status]="presetCategoryStatus(preset.category)">
                          {{ presetCategoryLabel(preset.category) }}
                        </z-badge>
                        <span class="body-sm gv4-preset-chip__name">{{ preset.name }}</span>
                      </button>
                    }
                  </div>
                </div>
              }

              @if (gqlError(); as err) {
                <z-alert status="danger" title="GQL-Abfrage fehlgeschlagen" icon="error">
                  {{ err }}
                </z-alert>
              }

              @if (gqlResult(); as res) {
                @if (res.error) {
                  <z-alert status="danger" title="GQL-Auswertungsfehler" icon="error">
                    {{ res.error }}
                  </z-alert>
                }

                <div class="gv4-row-head">
                  <div class="z-cluster">
                    <z-badge status="info">{{ formatInt(res.durationUs) }} µs</z-badge>
                    <z-badge status="neutral">{{ formatInt(res.totalMatch) }} Treffer gesamt</z-badge>
                    <z-badge status="neutral">{{ (res.nodes ?? []).length }} angezeigt</z-badge>
                    @if (res.sortBy) {
                      <z-badge status="neutral">Sortiert: {{ res.sortBy }}</z-badge>
                    }
                  </div>

                  <div class="z-cluster">
                    @if ((res.nodes ?? []).length > 0) {
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        (click)="highlightGqlMatches(res)"
                      >
                        <z-icon name="center_focus_strong" size="sm" />
                        Treffer im Graph zeigen
                      </button>
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        (click)="clearHighlights()"
                      >
                        Markierung leeren
                      </button>
                    }
                  </div>
                </div>

                @if ((res.parsedTerms ?? []).length > 0) {
                  <div class="gv4-chip-list">
                    <span class="caption z-muted">Geparste Terme:</span>
                    @for (term of res.parsedTerms ?? []; track term + $index) {
                      <span class="gv4-term-pill mono-sm">{{ term }}</span>
                    }
                  </div>
                }

                @if (res.summary) {
                  <p class="body-sm gv4-muted-p">{{ res.summary }}</p>
                }

                @if ((res.nodes ?? []).length === 0) {
                  <z-empty-state title="Keine passenden Knoten gefunden">
                    Passe die GQL-Filterkriterien an oder wähle eines der Presets oben aus.
                  </z-empty-state>
                } @else {
                  <z-table-container ariaLabel="GQL-Abfrageergebnisse">
                    <table zTable>
                      <thead>
                        <tr>
                          <th scope="col">Node ID</th>
                          <th scope="col">Kind</th>
                          <th scope="col">Subsystem</th>
                          <th scope="col" zNum>PageRank</th>
                          <th scope="col" zNum>Degree</th>
                          <th scope="col" zNum>Complexity</th>
                          <th scope="col" zNum>Commits</th>
                        </tr>
                      </thead>
                      <tbody>
                        @for (node of res.nodes ?? []; track node.id) {
                          <tr
                            class="gv4-click-row"
                            tabindex="0"
                            (click)="onInspectNode(node.id)"
                            (keydown.enter)="onInspectNode(node.id)"
                            (keydown.space)="$event.preventDefault(); onInspectNode(node.id)"
                          >
                            <td>
                              <div class="gv4-cell-stack">
                                <span class="mono-sm gv4-mono-break">{{ node.id }}</span>
                                @if (node.label && node.label !== node.id) {
                                  <span class="caption z-muted">{{ node.label }}</span>
                                }
                              </div>
                            </td>
                            <td>
                              <z-badge [status]="nodeKindStatus(node.kind)">{{ node.kind }}</z-badge>
                            </td>
                            <td>
                              <z-badge status="neutral">{{ node.subsystem || '—' }}</z-badge>
                            </td>
                            <td zNum>{{ formatDecimal3(node.pageRank) }}</td>
                            <td zNum>
                              {{ formatInt(node.degree) }}
                              <span class="caption z-muted">({{ node.inDegree }}/{{ node.outDegree }})</span>
                            </td>
                            <td zNum>{{ formatInt(node.complexity) }}</td>
                            <td zNum>{{ formatInt(node.commitCount) }}</td>
                          </tr>
                        }
                      </tbody>
                    </table>
                  </z-table-container>
                }
              } @else if (!loadingGql()) {
                <z-empty-state title="Bereit für strukturierte Graph-Abfragen">
                  Führe eine GQL-Abfrage aus oder klicke auf ein Preset, um Knoten nach Grad, PageRank, Komplexität, Commits oder fehlenden Tests zu filtern.
                </z-empty-state>
              }
            </div>
          </z-panel>
        </div>
      }

      <!-- ================================================================= -->
      <!-- VIEW 2: API-CONTRACT-DRIFT                                        -->
      <!-- ================================================================= -->
      @if (activeView() === 'contracts') {
        <div class="z-stack">
          @if (contractError(); as err) {
            <z-alert status="danger" title="API-Contract-Drift konnte nicht geladen werden" icon="error">
              {{ err }}
            </z-alert>
          }

          @if (!contractReport() && !loadingContracts()) {
            <z-panel title="API-Contract-Drift" headingLevel="2">
              <z-empty-state title="Noch kein Contract-Drift-Bericht geladen">
                Prüfe die Übereinstimmung zwischen Frontend-API-Aufrufen und Backend-Routen direkt aus dem Code Knowledge Graph.
              </z-empty-state>
            </z-panel>
          } @else if (contractReport(); as rep) {
            <!-- KPI Strip -->
            <z-panel title="Frontend ↔ Backend Contract-Status" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-badge [status]="gradeBadgeStatus(rep.healthGrade)" [dot]="true">
                  Note {{ rep.healthGrade || '—' }}
                </z-badge>
                @if (methodMismatchCount(rep) > 0) {
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="highlightMethodMismatchNodes(rep)"
                  >
                    <z-icon name="warning" size="sm" />
                    Methoden-Konflikte im Graph zeigen
                  </button>
                }
                @if ((rep.brokenCalls ?? []).length > 0) {
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="highlightBrokenContractNodes(rep)"
                  >
                    <z-icon name="center_focus_strong" size="sm" />
                    Defekte Dateien im Graph zeigen
                  </button>
                }
              </div>

              <div class="z-stack">
                <z-metrics>
                  <z-metric
                    label="Contract-Note"
                    [value]="rep.healthGrade || '—'"
                    [sub]="formatInt(rep.totalBackendRoutes) + ' Routen · ' + formatInt(rep.totalFrontendCalls) + ' Calls'"
                  />
                  <z-metric
                    label="Abdeckung"
                    [value]="formatInt(rep.coveragePercent)"
                    unit="%"
                    [percent]="clampPercent(rep.coveragePercent)"
                    [sub]="formatInt(rep.matchedCount) + ' zugeordnete Contracts'"
                  />
                  <z-metric
                    label="Methoden-Konflikte"
                    [value]="formatInt(methodMismatchCount(rep))"
                    sub="Abweichendes HTTP-Verb"
                  />
                  <z-metric
                    label="Defekte Frontend-Aufrufe"
                    [value]="formatInt(rep.brokenCallCount)"
                    sub="Ohne passende Backend-Route"
                  />
                  <z-metric
                    label="Ungenutzte Backend-Routen"
                    [value]="formatInt(rep.unusedRouteCount)"
                    sub="Ohne Frontend-Aufruf"
                  />
                  <z-metric
                    label="Zugeordnete Contracts"
                    [value]="formatInt(rep.matchedCount)"
                    sub="Verifiziert im Graph"
                  />
                </z-metrics>

                @if (rep.summary) {
                  <p class="body-sm gv4-muted-p">{{ rep.summary }}</p>
                }
              </div>
            </z-panel>

            <!-- HTTP Method Mismatches Alert + Table -->
            @if ((rep.methodMismatches ?? []).length > 0) {
              <div class="gv4-warning-box">
                <z-alert
                  status="danger"
                  [title]="formatInt(methodMismatchCount(rep)) + ' HTTP-Methoden-Konflikt(e) zwischen Frontend und Backend'"
                  icon="warning"
                >
                  Der Pfad existiert im Backend, aber das Frontend verwendet ein anderes HTTP-Verb (z. B. POST statt PUT/PATCH oder DELETE).
                  <button
                    zAlertAction
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="highlightMethodMismatchNodes(rep)"
                  >
                    Im Graph zeigen
                  </button>
                </z-alert>

                <z-table-container ariaLabel="HTTP-Methoden-Konflikte">
                  <table zTable>
                    <thead>
                      <tr>
                        <th scope="col">Frontend-Datei</th>
                        <th scope="col">Route</th>
                        <th scope="col">Frontend → Backend Verb</th>
                        <th scope="col">Backend-Handler</th>
                        <th scope="col">Hinweis</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (item of rep.methodMismatches ?? []; track (item.frontendFile || '') + item.route + (item.method || '') + $index) {
                        <tr>
                          <td>
                            @if (item.frontendFile) {
                              <button
                                type="button"
                                class="gv4-link-btn mono-sm"
                                (click)="onInspectNode(item.frontendFile)"
                              >
                                {{ formatFileLine(item.frontendFile, item.frontendLine) }}
                              </button>
                            } @else {
                              <span class="caption z-muted">—</span>
                            }
                          </td>
                          <td>
                            <span class="mono-sm gv4-mono-break">{{ item.route }}</span>
                          </td>
                          <td>
                            <div class="z-cluster">
                              <z-badge status="danger">{{ item.method || 'ANY' }}</z-badge>
                              <span class="caption z-muted">≠</span>
                              <z-badge status="success">{{ item.backendMethod || '—' }}</z-badge>
                            </div>
                          </td>
                          <td>
                            <div class="gv4-cell-stack">
                              @if (item.backendFile) {
                                <button
                                  type="button"
                                  class="gv4-link-btn mono-sm"
                                  (click)="onInspectNode(item.backendFile)"
                                >
                                  {{ formatFileLine(item.backendFile, item.backendLine) }}
                                </button>
                              } @else {
                                <span class="caption z-muted">—</span>
                              }
                              @if (item.handler) {
                                <span class="caption z-muted mono-sm">{{ item.handler }}</span>
                              }
                            </div>
                          </td>
                          <td>
                            <span class="body-sm z-muted">{{ item.detail || 'HTTP-Methode weicht vom Backend ab' }}</span>
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              </div>
            }

            <!-- Broken Frontend Calls Alert + Table -->
            @if ((rep.brokenCalls ?? []).length > 0) {
              <div class="gv4-danger-box">
                <z-alert
                  status="danger"
                  [title]="formatInt(rep.brokenCallCount) + ' defekte Frontend-API-Aufrufe ohne Backend-Route'"
                  icon="error"
                >
                  Diese Frontend-Aufrufe zeigen auf Endpunkte, die aktuell keinem erkannten Backend-Handler zugeordnet werden konnten.
                  <button
                    zAlertAction
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="highlightBrokenContractNodes(rep)"
                  >
                    Im Graph zeigen
                  </button>
                </z-alert>

                <z-table-container ariaLabel="Defekte Frontend-API-Aufrufe">
                  <table zTable>
                    <thead>
                      <tr>
                        <th scope="col">Frontend-Datei</th>
                        <th scope="col">Aufgerufene Route</th>
                        <th scope="col">Methode</th>
                        <th scope="col">Hinweis</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (item of rep.brokenCalls ?? []; track (item.frontendFile || '') + item.route + $index) {
                        <tr>
                          <td>
                            @if (item.frontendFile) {
                              <button
                                type="button"
                                class="gv4-link-btn mono-sm"
                                (click)="onInspectNode(item.frontendFile)"
                              >
                                {{ formatFileLine(item.frontendFile, item.frontendLine) }}
                              </button>
                            } @else {
                              <span class="caption z-muted">—</span>
                            }
                          </td>
                          <td>
                            <span class="mono-sm gv4-mono-break">{{ item.route }}</span>
                          </td>
                          <td>
                            <z-badge status="danger">{{ item.method || 'ANY' }}</z-badge>
                          </td>
                          <td>
                            <span class="body-sm z-muted">{{ item.detail || 'Keine übereinstimmende Backend-Route gefunden' }}</span>
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              </div>
            } @else if (methodMismatchCount(rep) === 0) {
              <z-alert status="success" title="Keine defekten Frontend-API-Aufrufe oder Methoden-Konflikte erkannt" icon="check_circle">
                Alle erkannten Frontend-API-Calls passen inkl. HTTP-Methode auf gültige Backend-Routen.
              </z-alert>
            }

            <!-- Collapsible Unused Backend Routes -->
            <z-panel title="Ungenutzte Backend-Routen" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-badge [status]="rep.unusedRouteCount > 0 ? 'warning' : 'success'">
                  {{ formatInt(rep.unusedRouteCount) }} Routen
                </z-badge>
              </div>

              @if ((rep.unusedRoutes ?? []).length === 0) {
                <span class="body-sm z-muted">
                  Alle erkannten Backend-Routen werden vom Frontend referenziert.
                </span>
              } @else {
                <z-disclosure
                  title="Ungenutzte Backend-Routen anzeigen"
                  [summary]="formatInt((rep.unusedRoutes ?? []).length) + ' Routen ohne erkannten Frontend-Call'"
                  [(open)]="unusedRoutesOpen"
                >
                  <z-table-container ariaLabel="Ungenutzte Backend-Routen">
                    <table zTable>
                      <thead>
                        <tr>
                          <th scope="col">Methode</th>
                          <th scope="col">Backend-Route</th>
                          <th scope="col">Backend-Datei</th>
                          <th scope="col">Handler</th>
                        </tr>
                      </thead>
                      <tbody>
                        @for (item of rep.unusedRoutes ?? []; track (item.method || '') + item.route + $index) {
                          <tr>
                            <td>
                              <z-badge status="warning">{{ item.method || 'ANY' }}</z-badge>
                            </td>
                            <td>
                              <span class="mono-sm gv4-mono-break">{{ item.backendRoute || item.route }}</span>
                            </td>
                            <td>
                              @if (item.backendFile) {
                                <button
                                  type="button"
                                  class="gv4-link-btn mono-sm"
                                  (click)="onInspectNode(item.backendFile)"
                                >
                                  {{ formatFileLine(item.backendFile, item.backendLine) }}
                                </button>
                              } @else {
                                <span class="caption z-muted">—</span>
                              }
                            </td>
                            <td>
                              <span class="mono-sm z-muted">{{ item.handler || item.detail || '—' }}</span>
                            </td>
                          </tr>
                        }
                      </tbody>
                    </table>
                  </z-table-container>
                </z-disclosure>
              }
            </z-panel>

            <!-- Searchable Matched Contracts Matrix -->
            <z-panel title="Zugeordnete API-Contracts (Matrix)" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-badge status="success">
                  {{ formatInt(filteredMatchedContracts().length) }} / {{ formatInt((rep.matchedContracts ?? []).length) }} Contracts
                </z-badge>
              </div>

              <div class="z-stack">
                <div class="gv4-search-bar">
                  <div class="gv4-search-field">
                    <z-field label="Contracts durchsuchen (Datei, Methode, Route, Handler)">
                      <input
                        zInput
                        type="text"
                        name="contractSearch"
                        placeholder="z. B. /api/workspaces, GET, api.service.ts …"
                        [ngModel]="contractSearch()"
                        (ngModelChange)="contractSearch.set($event)"
                      />
                    </z-field>
                  </div>

                  @if (contractSearch().trim()) {
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="contractSearch.set('')"
                    >
                      Filter leeren
                    </button>
                  }
                </div>

                @if (filteredMatchedContracts().length === 0) {
                  <z-empty-state title="Keine passenden Contracts gefunden">
                    @if ((rep.matchedContracts ?? []).length === 0) {
                      Im aktuellen Graph wurden noch keine zugeordneten Frontend↔Backend-Contracts erkannt.
                    } @else {
                      Kein Eintrag entspricht dem Suchbegriff „{{ contractSearch() }}“.
                    }
                  </z-empty-state>
                } @else {
                  <z-table-container ariaLabel="Zugeordnete API-Contracts">
                    <table zTable>
                      <thead>
                        <tr>
                          <th scope="col">Frontend-Datei</th>
                          <th scope="col">API-Contract</th>
                          <th scope="col">Backend-Handler</th>
                        </tr>
                      </thead>
                      <tbody>
                        @for (item of filteredMatchedContracts(); track (item.frontendFile || '') + item.route + (item.backendFile || '') + $index) {
                          <tr>
                            <td>
                              @if (item.frontendFile) {
                                <button
                                  type="button"
                                  class="gv4-link-btn mono-sm"
                                  (click)="onInspectNode(item.frontendFile)"
                                >
                                  {{ item.frontendFile }}
                                </button>
                              } @else {
                                <span class="caption z-muted">—</span>
                              }
                            </td>
                            <td>
                              <div class="z-cluster">
                                <z-badge [status]="httpMethodStatus(item.method)">
                                  {{ item.method || 'ANY' }}
                                </z-badge>
                                <span class="mono-sm gv4-mono-break">{{ item.route }}</span>
                              </div>
                            </td>
                            <td>
                              <div class="gv4-cell-stack">
                                @if (item.backendFile) {
                                  <button
                                    type="button"
                                    class="gv4-link-btn mono-sm"
                                    (click)="onInspectNode(item.backendFile)"
                                  >
                                    {{ formatFileLine(item.backendFile, item.backendLine) }}
                                  </button>
                                } @else {
                                  <span class="caption z-muted">—</span>
                                }
                                @if (item.handler) {
                                  <span class="caption z-muted mono-sm">{{ item.handler }}</span>
                                }
                              </div>
                            </td>
                          </tr>
                        }
                      </tbody>
                    </table>
                  </z-table-container>
                }
              </div>
            </z-panel>
          }
        </div>
      }

      <!-- ================================================================= -->
      <!-- VIEW 3: KI-AUFGABEN-PLANER (ZERO-LLM GRAPH EXECUTION PLANNER)     -->
      <!-- ================================================================= -->
      @if (activeView() === 'planner') {
        <div class="z-stack">
          <z-panel title="KI-Aufgaben-Planer (Deterministisch aus Graph)" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              <z-badge status="info">0 LLM-Calls</z-badge>
            </div>

            <div class="z-stack">
              <z-field label="Ticket- oder Aufgabenbeschreibung">
                <textarea
                  zInput
                  rows="3"
                  name="plannerTask"
                  placeholder="z. B. Neuen Endpunkt für Contract-Drift-Auswertung im Backend ergänzen, API-Service im Frontend erweitern und Unit-Tests hinzufügen"
                  [(ngModel)]="planTaskInput"
                ></textarea>
              </z-field>

              <div class="ops-form-row">
                <z-field label="Optionale Fokus-Dateien (komma- oder zeilengetrennt)">
                  <input
                    zInput
                    type="text"
                    name="plannerFocusFiles"
                    placeholder="z. B. internal/codegraph/v4_types.go, frontend/src/app/core/api.service.ts"
                    [(ngModel)]="planFocusFilesInput"
                    (keydown.enter)="runTaskPlanner()"
                  />
                </z-field>

                <z-field label="Max. Umsetzungsschritte">
                  <z-select>
                    <select
                      aria-label="Maximale Anzahl Umsetzungsschritte"
                      [ngModel]="planMaxSteps()"
                      (ngModelChange)="onPlanMaxStepsChange($event)"
                    >
                      @for (opt of planMaxStepsOptions; track opt) {
                        <option [ngValue]="opt">{{ opt }} Schritte</option>
                      }
                    </select>
                  </z-select>
                </z-field>
              </div>

              @if (quickNodeSuggestions().length > 0) {
                <div class="gv4-chip-list">
                  <span class="caption z-muted">Schnell-Fokus aus Graph-Hubs:</span>
                  @for (hub of quickNodeSuggestions(); track hub.id) {
                    <button
                      type="button"
                      class="gv4-chip-btn mono-sm"
                      (click)="appendPlanFocusFile(hub.id)"
                    >
                      + {{ shortPath(hub.id) }}
                    </button>
                  }
                </div>
              }

              <div class="z-cluster">
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="planningTask()"
                  (click)="runTaskPlanner()"
                >
                  <z-icon name="account_tree" size="sm" />
                  Umsetzungsplan aus Graph berechnen
                </button>
                @if (taskPlan(); as plan) {
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="copyText(plan.planMarkdown, 'Umsetzungsplan (Markdown)')"
                  >
                    <z-icon name="content_copy" size="sm" />
                    Kopieren
                  </button>
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="highlightPlanNodes(plan)"
                  >
                    <z-icon name="center_focus_strong" size="sm" />
                    Im Graph markieren
                  </button>
                }
              </div>

              @if (planError(); as err) {
                <z-alert status="danger" title="Umsetzungsplan konnte nicht berechnet werden" icon="error">
                  {{ err }}
                </z-alert>
              }
            </div>
          </z-panel>

          @if (taskPlan(); as plan) {
            <!-- Plan Summary & KPIs -->
            <z-panel title="Berechneter Umsetzungsplan" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-badge [status]="riskBadgeStatus(plan.riskLevel)" [dot]="true">
                  Risiko: {{ riskLabel(plan.riskLevel) }} ({{ formatInt(plan.riskScore) }}/100)
                </z-badge>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  (click)="copyText(plan.planMarkdown, 'Umsetzungsplan (Markdown)')"
                >
                  <z-icon name="content_copy" size="sm" />
                  Kopieren
                </button>
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  (click)="downloadText(plan.planMarkdown, 'graph-task-plan.md', 'text/markdown;charset=utf-8')"
                >
                  <z-icon name="download" size="sm" />
                  .md
                </button>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  (click)="highlightPlanNodes(plan)"
                >
                  <z-icon name="center_focus_strong" size="sm" />
                  Im Graph markieren
                </button>
              </div>

              <div class="z-stack">
                <z-metrics>
                  <z-metric
                    label="Risiko-Stufe"
                    [value]="riskLabel(plan.riskLevel)"
                    [sub]="'Score ' + formatInt(plan.riskScore) + ' / 100'"
                  />
                  <z-metric
                    label="Risiko-Score"
                    [value]="formatInt(plan.riskScore)"
                    unit="/ 100"
                    [percent]="clampPercent(plan.riskScore)"
                    [sub]="riskLabel(plan.riskLevel)"
                  />
                  <z-metric
                    label="Geschätzte Dateien"
                    [value]="formatInt(plan.estimatedFiles)"
                    [sub]="formatInt((plan.steps ?? []).length) + ' geordnete Schritte'"
                  />
                  <z-metric
                    label="Routen & Tests"
                    [value]="formatInt((plan.affectedRoutes ?? []).length) + ' / ' + formatInt((plan.affectedTests ?? []).length)"
                    sub="Betroffene Routen · Tests"
                  />
                </z-metrics>

                @if (plan.summary) {
                  <p class="body-sm gv4-muted-p">{{ plan.summary }}</p>
                }

                <!-- Dependency-ordered Steps -->
                @if ((plan.steps ?? []).length === 0) {
                  <z-empty-state title="Keine konkreten Schritte abgeleitet">
                    Formuliere die Aufgabe etwas spezifischer oder gib 1–2 Fokus-Dateien an.
                  </z-empty-state>
                } @else {
                  <div class="gv4-list">
                    @for (step of plan.steps ?? []; track step.order + '-' + step.nodeId) {
                      <div
                        class="gv4-card"
                        [class.gv4-card--accent]="step.phase === 'types_contracts'"
                        [class.gv4-card--info]="step.phase === 'backend_domain'"
                        [class.gv4-card--warning]="step.phase === 'backend_api'"
                        [class.gv4-card--success]="step.phase === 'frontend_ui'"
                      >
                        <div class="gv4-row-head">
                          <div class="z-cluster">
                            <z-badge status="neutral">Schritt {{ step.order }}</z-badge>
                            <z-badge [status]="phaseBadgeStatus(step.phase)">
                              {{ phaseLabel(step.phase) }}
                            </z-badge>
                            <z-badge [status]="riskBadgeStatus(step.risk)">
                              Risiko: {{ riskLabel(step.risk) }}
                            </z-badge>
                            @if (step.subsystem) {
                              <z-badge status="neutral">{{ step.subsystem }}</z-badge>
                            }
                          </div>

                          <button
                            type="button"
                            class="gv4-link-btn mono-sm"
                            (click)="onInspectNode(step.nodeId || step.file)"
                          >
                            <z-icon name="open_in_new" size="sm" />
                            {{ step.file || step.nodeId }}
                          </button>
                        </div>

                        <div class="body-sm">
                          <strong>{{ step.action }}</strong>
                        </div>
                        @if (step.reason) {
                          <p class="caption gv4-muted-p">{{ step.reason }}</p>
                        }

                        @if ((step.keySymbols ?? []).length > 0) {
                          <div class="gv4-chip-list">
                            <span class="caption z-muted">Schlüssel-Symbole:</span>
                            @for (sym of step.keySymbols ?? []; track sym) {
                              <span class="gv4-term-pill mono-sm">{{ sym }}</span>
                            }
                          </div>
                        }
                      </div>
                    }
                  </div>
                }

                <!-- Affected Routes, Tests, Co-Change Checklist & Recommended Commands -->
                <div class="ops-grid-equal">
                  <div class="gv4-card gv4-card--info">
                    <div class="gv4-row-head">
                      <span class="title-sm">Betroffene Routen</span>
                      <z-badge status="info">{{ (plan.affectedRoutes ?? []).length }}</z-badge>
                    </div>
                    @if ((plan.affectedRoutes ?? []).length === 0) {
                      <span class="caption z-muted">Keine API-Routen direkt betroffen.</span>
                    } @else {
                      <div class="gv4-chip-list">
                        @for (route of plan.affectedRoutes ?? []; track route) {
                          <button
                            type="button"
                            class="gv4-chip-btn mono-sm"
                            (click)="onInspectNode(route)"
                          >
                            {{ route }}
                          </button>
                        }
                      </div>
                    }
                  </div>

                  <div class="gv4-card gv4-card--success">
                    <div class="gv4-row-head">
                      <span class="title-sm">Betroffene Tests</span>
                      <z-badge status="success">{{ (plan.affectedTests ?? []).length }}</z-badge>
                    </div>
                    @if ((plan.affectedTests ?? []).length === 0) {
                      <span class="caption z-muted">Keine verknüpften Test-Dateien im Graph gefunden.</span>
                    } @else {
                      <div class="gv4-chip-list">
                        @for (testFile of plan.affectedTests ?? []; track testFile) {
                          <button
                            type="button"
                            class="gv4-chip-btn mono-sm"
                            (click)="onInspectNode(testFile)"
                          >
                            {{ shortPath(testFile) }}
                          </button>
                        }
                      </div>
                    }
                  </div>

                  <div class="gv4-card gv4-card--warning">
                    <div class="gv4-row-head">
                      <span class="title-sm">Co-Change-Checkliste</span>
                      <z-badge status="warning">{{ (plan.coChangeChecklist ?? []).length }}</z-badge>
                    </div>
                    @if ((plan.coChangeChecklist ?? []).length === 0) {
                      <span class="caption z-muted">Keine häufig gemeinsam geänderten Dateien erkannt.</span>
                    } @else {
                      <div class="gv4-chip-list">
                        @for (coFile of plan.coChangeChecklist ?? []; track coFile) {
                          <button
                            type="button"
                            class="gv4-chip-btn mono-sm"
                            (click)="onInspectNode(coFile)"
                          >
                            {{ shortPath(coFile) }}
                          </button>
                        }
                      </div>
                    }
                  </div>

                  <div class="gv4-card gv4-card--accent">
                    <div class="gv4-row-head">
                      <span class="title-sm">Empfohlene Befehle</span>
                      <z-badge status="neutral">{{ (plan.recommendedCommands ?? []).length }}</z-badge>
                    </div>
                    @if ((plan.recommendedCommands ?? []).length === 0) {
                      <span class="caption z-muted">Keine spezifischen Verifikationsbefehle hinterlegt.</span>
                    } @else {
                      <div class="z-stack">
                        @for (cmd of plan.recommendedCommands ?? []; track cmd) {
                          <div class="gv4-cmd-row">
                            <code class="mono-sm gv4-cmd-code">{{ cmd }}</code>
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="copyText(cmd, 'Befehl')"
                            >
                              <z-icon name="content_copy" size="sm" />
                              Kopieren
                            </button>
                          </div>
                        }
                      </div>
                    }
                  </div>
                </div>

                @if (plan.planMarkdown) {
                  <z-disclosure
                    title="Markdown-Plan anzeigen"
                    summary="Kopierfertiger Ausführungsplan für Agenten oder Tickets"
                  >
                    <div class="z-stack">
                      <div class="gv4-row-head">
                        <span class="caption z-muted">Direkt nutzbar als Agent-Prompt oder Issue-Checkliste</span>
                        <button
                          zBtn="secondary"
                          size="sm"
                          type="button"
                          (click)="copyText(plan.planMarkdown, 'Markdown-Plan')"
                        >
                          <z-icon name="content_copy" size="sm" />
                          Kopieren
                        </button>
                      </div>
                      <pre class="mono-sm gv4-code-pre">{{ plan.planMarkdown }}</pre>
                    </div>
                  </z-disclosure>
                }
              </div>
            </z-panel>
          }
        </div>
      }

      <!-- ================================================================= -->
      <!-- VIEW 4: BACKGROUND-INTELLIGENZ & MULTI-PATH CALL-CHAIN TRACER     -->
      <!-- ================================================================= -->
      @if (activeView() === 'intel') {
        <div class="z-stack">
          <!-- Part A: Proactive Background Intelligence -->
          <z-panel title="Proaktive Hintergrund-Intelligenz" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              @if (bgIntelReport(); as rep) {
                <span class="caption z-muted">
                  Stand: {{ formatTimestamp(rep.updatedAt) }}
                </span>
              }
              <button
                zBtn="primary"
                size="sm"
                type="button"
                [loading]="loadingIntel()"
                (click)="triggerDeepSweep()"
              >
                <z-icon name="radar" size="sm" />
                Deep-Sweep jetzt
              </button>
            </div>

            <div class="z-stack">
              @if (intelError(); as err) {
                <z-alert status="danger" title="Hintergrund-Intelligenz konnte nicht geladen werden" icon="error">
                  {{ err }}
                </z-alert>
              }

              @if (!bgIntelReport() && !loadingIntel()) {
                <z-empty-state title="Noch kein Background-Sweep vorhanden">
                  Starte einen Deep-Sweep, um proaktive Architektur-Alerts, Contract-Abdeckung, Guard-Compliance und ungetestete Hotspots zu analysieren.
                </z-empty-state>
              } @else if (bgIntelReport(); as rep) {
                <z-metrics>
                  <z-metric
                    label="Architektur-Note"
                    [value]="rep.healthGrade || '—'"
                    [sub]="'Health-Score ' + formatInt(rep.healthScore) + ' / 100'"
                  />
                  <z-metric
                    label="Modularität"
                    [value]="formatDecimal3(rep.modularity)"
                    [sub]="modularityQualityLabel(rep.modularity)"
                  />
                  <z-metric
                    label="Guard-Compliance"
                    [value]="formatInt(rep.guardCompliance)"
                    unit="%"
                    [percent]="clampPercent(rep.guardCompliance)"
                    sub="Architektur-Regeln"
                  />
                  <z-metric
                    label="Contract-Abdeckung"
                    [value]="formatInt(rep.contractCoverage)"
                    unit="%"
                    [percent]="clampPercent(rep.contractCoverage)"
                    sub="Frontend ↔ Backend"
                  />
                  <z-metric
                    label="Background-Sweeps"
                    [value]="formatInt(rep.totalSweeps)"
                    [sub]="'Sweep-Dauer: ' + formatInt(rep.sweepDurationMs) + ' ms'"
                  />
                </z-metrics>

                @if (rep.summary) {
                  <p class="body-sm gv4-muted-p">{{ rep.summary }}</p>
                }

                <!-- Proactive Alerts -->
                <div class="z-stack">
                  <div class="gv4-row-head">
                    <span class="title-sm">Proaktive Architektur-Alerts</span>
                    <z-badge [status]="(rep.alerts ?? []).length > 0 ? 'warning' : 'success'">
                      {{ formatInt((rep.alerts ?? []).length) }} Meldungen
                    </z-badge>
                  </div>

                  @if ((rep.alerts ?? []).length === 0) {
                    <z-alert status="success" title="Keine aktiven Hintergrund-Warnungen" icon="check_circle">
                      Der letzte Deep-Sweep hat keine kritischen Architektur-Abweichungen gemeldet.
                    </z-alert>
                  } @else {
                    <div class="gv4-list">
                      @for (alert of rep.alerts ?? []; track alert.id) {
                        <div
                          class="gv4-card"
                          [class.gv4-card--danger]="alert.severity === 'critical'"
                          [class.gv4-card--warning]="alert.severity === 'warning'"
                          [class.gv4-card--info]="alert.severity !== 'critical' && alert.severity !== 'warning'"
                        >
                          <div class="gv4-row-head">
                            <div class="z-cluster">
                              <z-badge [status]="severityBadgeStatus(alert.severity)" [dot]="true">
                                {{ severityLabel(alert.severity) }}
                              </z-badge>
                              <z-badge status="neutral">{{ alertCategoryLabel(alert.category) }}</z-badge>
                              <span class="title-sm">{{ alert.title }}</span>
                            </div>

                            <div class="z-cluster">
                              <span class="caption z-muted">{{ formatTimestamp(alert.detectedAt) }}</span>
                              @if ((alert.nodes ?? []).length > 0) {
                                <button
                                  zBtn="secondary"
                                  size="sm"
                                  type="button"
                                  (click)="highlightAlertNodes(alert)"
                                >
                                  <z-icon name="center_focus_strong" size="sm" />
                                  Im Graph zeigen
                                </button>
                              }
                            </div>
                          </div>

                          @if (alert.detail) {
                            <p class="body-sm gv4-muted-p">{{ alert.detail }}</p>
                          }

                          @if ((alert.nodes ?? []).length > 0) {
                            <div class="gv4-chip-list">
                              @for (nodeId of alert.nodes ?? []; track nodeId) {
                                <button
                                  type="button"
                                  class="gv4-chip-btn mono-sm"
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
                </div>

                <!-- Untested Hotspots -->
                <div class="z-stack">
                  <div class="gv4-row-head">
                    <div class="z-cluster">
                      <span class="title-sm">Ungetestete Hotspots</span>
                      <z-badge [status]="(rep.untestedHotspots ?? []).length > 0 ? 'warning' : 'success'">
                        {{ formatInt((rep.untestedHotspots ?? []).length) }} Dateien
                      </z-badge>
                    </div>

                    @if ((rep.untestedHotspots ?? []).length > 0) {
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        (click)="highlightUntestedHotspots(rep)"
                      >
                        <z-icon name="center_focus_strong" size="sm" />
                        Hotspots im Graph zeigen
                      </button>
                    }
                  </div>

                  @if ((rep.untestedHotspots ?? []).length === 0) {
                    <span class="body-sm z-muted">
                      Keine ungetesteten Hochrisiko-Hotspots im aktuellen Sweep erkannt.
                    </span>
                  } @else {
                    <z-table-container ariaLabel="Ungetestete Hotspots">
                      <table zTable>
                        <thead>
                          <tr>
                            <th scope="col">Knoten / Datei</th>
                            <th scope="col">Subsystem</th>
                            <th scope="col" zNum>Degree</th>
                            <th scope="col" zNum>PageRank</th>
                            <th scope="col" zNum>Complexity</th>
                            <th scope="col" zNum>Commits</th>
                          </tr>
                        </thead>
                        <tbody>
                          @for (node of rep.untestedHotspots ?? []; track node.id) {
                            <tr
                              class="gv4-click-row"
                              tabindex="0"
                              (click)="onInspectNode(node.id)"
                              (keydown.enter)="onInspectNode(node.id)"
                              (keydown.space)="$event.preventDefault(); onInspectNode(node.id)"
                            >
                              <td>
                                <span class="mono-sm gv4-mono-break">{{ node.id }}</span>
                              </td>
                              <td>
                                <z-badge status="neutral">{{ node.subsystem || '—' }}</z-badge>
                              </td>
                              <td zNum>{{ formatInt(node.degree) }}</td>
                              <td zNum>{{ formatDecimal3(node.pageRank) }}</td>
                              <td zNum>{{ formatInt(node.complexity) }}</td>
                              <td zNum>{{ formatInt(node.commitCount) }}</td>
                            </tr>
                          }
                        </tbody>
                      </table>
                    </z-table-container>
                  }
                </div>
              }
            </div>
          </z-panel>

          <!-- Part B: Multi-Path Call-Chain Tracer -->
          <z-panel title="Multi-Path Call-Chain Tracer" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              @if (callChainReport(); as cc) {
                @if (cc.found) {
                  <z-badge status="success">{{ formatInt(cc.pathCount) }} Pfade gefunden</z-badge>
                }
              }
            </div>

            <div class="z-stack">
              <div class="ops-form-row">
                <z-field label="Start-Knoten (from)">
                  <input
                    zInput
                    type="text"
                    name="callChainFrom"
                    class="mono-sm"
                    placeholder="z. B. frontend/src/app/core/api.service.ts"
                    [(ngModel)]="callChainFromInput"
                    (keydown.enter)="runCallChainTrace()"
                  />
                </z-field>

                <z-field label="Ziel-Knoten (to)">
                  <input
                    zInput
                    type="text"
                    name="callChainTo"
                    class="mono-sm"
                    placeholder="z. B. internal/codegraph/graph.go"
                    [(ngModel)]="callChainToInput"
                    (keydown.enter)="runCallChainTrace()"
                  />
                </z-field>

                <z-field label="Max. Pfade (1–5)">
                  <z-select>
                    <select
                      aria-label="Maximale Anzahl Call-Chain-Pfade"
                      [ngModel]="callChainMaxPaths()"
                      (ngModelChange)="onCallChainMaxPathsChange($event)"
                    >
                      @for (opt of callChainMaxPathsOptions; track opt) {
                        <option [ngValue]="opt">{{ opt }} {{ opt === 1 ? 'Pfad' : 'Pfade' }}</option>
                      }
                    </select>
                  </z-select>
                </z-field>
              </div>

              @if (quickNodeSuggestions().length > 0) {
                <div class="gv4-chip-list">
                  <span class="caption z-muted">Schnellauswahl (füllt Start, dann Ziel):</span>
                  @for (hub of quickNodeSuggestions(); track hub.id) {
                    <button
                      type="button"
                      class="gv4-chip-btn mono-sm"
                      (click)="pickCallChainEndpoint(hub.id)"
                    >
                      {{ shortPath(hub.id) }}
                    </button>
                  }
                </div>
              }

              <div class="z-cluster">
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="tracingCallChain()"
                  (click)="runCallChainTrace()"
                >
                  <z-icon name="timeline" size="sm" />
                  Call-Chains verfolgen
                </button>
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  [disabled]="!callChainFromInput.trim() && !callChainToInput.trim()"
                  (click)="swapCallChainEndpoints()"
                >
                  <z-icon name="swap_horiz" size="sm" />
                  Start ↔ Ziel tauschen
                </button>
              </div>

              @if (callChainError(); as err) {
                <z-alert status="danger" title="Call-Chain-Analyse fehlgeschlagen" icon="error">
                  {{ err }}
                </z-alert>
              }

              @if (callChainReport(); as cc) {
                @if (!cc.found || (cc.paths ?? []).length === 0) {
                  <z-alert status="warning" title="Keine Call-Chain zwischen Start und Ziel gefunden" icon="info">
                    {{ cc.summary || 'Zwischen den gewählten Knoten existiert im aktuellen Graph kein Verbindungspfad.' }}
                  </z-alert>
                } @else {
                  <div class="z-stack">
                    <div class="gv4-row-head">
                      <div class="z-cluster">
                        <z-badge status="success">{{ formatInt(cc.pathCount) }} Pfade</z-badge>
                        @if (cc.fromNode) {
                          <span class="caption mono-sm">{{ shortPath(cc.fromNode.id) }}</span>
                        }
                        <span class="caption z-muted">→</span>
                        @if (cc.toNode) {
                          <span class="caption mono-sm">{{ shortPath(cc.toNode.id) }}</span>
                        }
                      </div>

                      <div class="z-cluster">
                        <button
                          zBtn="secondary"
                          size="sm"
                          type="button"
                          (click)="highlightAllCallChains(cc)"
                        >
                          <z-icon name="center_focus_strong" size="sm" />
                          Alle Pfade im Graph markieren
                        </button>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          (click)="clearHighlights()"
                        >
                          Markierung leeren
                        </button>
                      </div>
                    </div>

                    @if (cc.summary) {
                      <p class="body-sm gv4-muted-p">{{ cc.summary }}</p>
                    }

                    <!-- Up to 5 distinct step-by-step dependency/call paths -->
                    <div class="gv4-list">
                      @for (path of cc.paths ?? []; track $index) {
                        <div
                          class="gv4-card"
                          [class.gv4-card--success]="path.directed"
                          [class.gv4-card--info]="!path.directed"
                        >
                          <div class="gv4-row-head">
                            <div class="z-cluster">
                              <z-badge status="neutral">Pfad {{ $index + 1 }}</z-badge>
                              <z-badge status="info">{{ formatInt(path.hops) }} Hops</z-badge>
                              <z-badge [status]="path.directed ? 'success' : 'warning'">
                                {{ path.directed ? 'Gerichteter Aufrufpfad' : 'Architektur-Verbindung' }}
                              </z-badge>
                            </div>

                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              (click)="highlightSingleCallChain(path)"
                            >
                              <z-icon name="center_focus_strong" size="sm" />
                              Im Graph zeigen
                            </button>
                          </div>

                          <div class="gv4-chain-flow">
                            @for (node of path.nodes ?? []; track node.id + '-' + $index) {
                              <button
                                type="button"
                                class="gv4-chip-btn mono-sm"
                                [title]="node.id + ' (' + node.kind + ')'"
                                (click)="onInspectNode(node.id)"
                              >
                                {{ shortPath(node.id) }}
                              </button>

                              @if ($index < (path.nodes ?? []).length - 1) {
                                <span class="gv4-chain-edge caption">
                                  <span>→</span>
                                  @if (edgeForStep(path, $index); as edge) {
                                    <z-badge status="neutral">{{ edge.relation }}</z-badge>
                                  }
                                </span>
                              }
                            }
                          </div>

                          @if (path.summary) {
                            <p class="caption gv4-muted-p">{{ path.summary }}</p>
                          }
                        </div>
                      }
                    </div>

                    <!-- Copyable Mermaid Diagram -->
                    @if (cc.mermaid) {
                      <div class="z-stack">
                        <div class="gv4-row-head">
                          <span class="title-sm">Call-Chain Mermaid-Diagramm</span>
                          <div class="z-cluster">
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              (click)="copyText(cc.mermaid, 'Call-Chain Mermaid-Diagramm')"
                            >
                              <z-icon name="content_copy" size="sm" />
                              Kopieren
                            </button>
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="downloadText(cc.mermaid, 'graph-callchain.mmd', 'text/plain;charset=utf-8')"
                            >
                              <z-icon name="download" size="sm" />
                              Herunterladen (.mmd)
                            </button>
                          </div>
                        </div>
                        <pre class="mono-sm gv4-code-pre">{{ cc.mermaid }}</pre>
                      </div>
                    }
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
export class GraphV4IntelComponent {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  private readonly intFmt = new Intl.NumberFormat('de-DE', { maximumFractionDigits: 0 });
  private readonly dec3Fmt = new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 3,
    maximumFractionDigits: 3,
  });

  // --- Component Contract ---
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly graph = input<CodeGraphSummary | null>(null);

  readonly highlightNodes = output<{ seeds: string[]; affected: string[] }>();
  readonly inspectNode = output<string>();

  // --- Navigation ---
  readonly intelViewOptions = INTEL_VIEW_OPTIONS;
  readonly planMaxStepsOptions = PLAN_MAX_STEPS_OPTIONS;
  readonly callChainMaxPathsOptions = CALL_CHAIN_MAX_PATHS_OPTIONS;
  readonly activeView = signal<IntelSubView>('gql');

  // --- View 1: GQL Query ---
  gqlQueryInput = DEFAULT_GQL_QUERY;
  readonly loadingGql = signal(false);
  readonly gqlError = signal('');
  readonly gqlPresets = signal<GQLPreset[]>([]);
  readonly gqlResult = signal<GQLResult | null>(null);

  // --- View 2: API Contract Drift ---
  readonly loadingContracts = signal(false);
  readonly contractError = signal('');
  readonly contractReport = signal<ExtendedContractDriftReport | null>(null);
  readonly contractSearch = signal('');
  unusedRoutesOpen = false;

  // --- View 3: AI Task Planner ---
  planTaskInput = '';
  planFocusFilesInput = '';
  readonly planMaxSteps = signal(12);
  readonly planningTask = signal(false);
  readonly planError = signal('');
  readonly taskPlan = signal<TaskExecutionPlan | null>(null);

  // --- View 4: Background Intel & Multi-Path Call-Chains ---
  readonly loadingIntel = signal(false);
  readonly intelError = signal('');
  readonly bgIntelReport = signal<BackgroundIntelReport | null>(null);

  callChainFromInput = '';
  callChainToInput = '';
  readonly callChainMaxPaths = signal(3);
  readonly tracingCallChain = signal(false);
  readonly callChainError = signal('');
  readonly callChainReport = signal<CallChainReport | null>(null);

  // --- Request Sequence Guards ---
  private gqlSeq = 0;
  private contractsSeq = 0;
  private planSeq = 0;
  private intelSeq = 0;
  private callChainSeq = 0;
  private lastContextKey = '';
  private lastGraphStamp = '';

  // --- Derived State ---
  readonly isActiveViewLoading = computed(() => {
    switch (this.activeView()) {
      case 'gql':
        return this.loadingGql();
      case 'contracts':
        return this.loadingContracts();
      case 'planner':
        return this.planningTask();
      case 'intel':
        return this.loadingIntel() || this.tracingCallChain();
    }
  });

  readonly quickNodeSuggestions = computed<GraphNode[]>(() => {
    const g = this.graph();
    if (!g) return [];
    const hubs = g.godNodes ?? [];
    if (hubs.length > 0) return hubs.slice(0, 6);
    return (g.nodes ?? []).slice(0, 6);
  });

  readonly filteredMatchedContracts = computed<ExtendedContractLink[]>(() => {
    const list = this.contractReport()?.matchedContracts ?? [];
    const q = this.contractSearch().trim().toLowerCase();
    if (!q) return list;
    return list.filter((item) => {
      const hay = [
        item.frontendFile ?? '',
        item.method ?? '',
        item.route ?? '',
        item.backendRoute ?? '',
        item.backendFile ?? '',
        item.handler ?? '',
        item.detail ?? '',
      ]
        .join(' ')
        .toLowerCase();
      return hay.includes(q);
    });
  });

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const layer = this.layerId();
      const view = this.activeView();
      const graphStamp = this.graph()?.generatedAt ?? '';

      untracked(() => {
        if (!wsId) return;
        const ctxKey = `${wsId}::${layer}`;
        const contextChanged = ctxKey !== this.lastContextKey;
        const graphRebuilt = Boolean(graphStamp && this.lastGraphStamp && graphStamp !== this.lastGraphStamp);

        if (contextChanged) {
          this.lastContextKey = ctxKey;
          this.lastGraphStamp = graphStamp;
          // Drop planner/call-chain results still in flight for the previous workspace/layer.
          this.planSeq++;
          this.callChainSeq++;
          this.planningTask.set(false);
          this.tracingCallChain.set(false);
          this.gqlResult.set(null);
          this.gqlPresets.set([]);
          this.contractReport.set(null);
          this.taskPlan.set(null);
          this.bgIntelReport.set(null);
          this.callChainReport.set(null);
          this.gqlError.set('');
          this.contractError.set('');
          this.planError.set('');
          this.intelError.set('');
          this.callChainError.set('');
          void this.ensureViewLoaded(view, wsId, layer, true);
          return;
        }

        if (graphRebuilt) {
          this.lastGraphStamp = graphStamp;
          this.gqlResult.set(null);
          this.contractReport.set(null);
          this.bgIntelReport.set(null);
          void this.ensureViewLoaded(view, wsId, layer, true);
          return;
        }

        if (graphStamp && !this.lastGraphStamp) {
          this.lastGraphStamp = graphStamp;
        }

        void this.ensureViewLoaded(view, wsId, layer, false);
      });
    });
  }

  onViewChange(value: string): void {
    if (value === 'gql' || value === 'contracts' || value === 'planner' || value === 'intel') {
      this.activeView.set(value);
    }
  }

  refreshActiveView(): void {
    const wsId = this.workspaceId();
    if (!wsId) return;
    void this.ensureViewLoaded(this.activeView(), wsId, this.layerId(), true);
  }

  private async ensureViewLoaded(
    view: IntelSubView,
    wsId: string,
    layer: string,
    force: boolean,
  ): Promise<void> {
    if (view === 'gql' && (force || !this.gqlResult())) {
      await this.runGQL(this.gqlQueryInput.trim() || DEFAULT_GQL_QUERY, wsId, layer, true);
    } else if (view === 'contracts' && (force || !this.contractReport())) {
      await this.loadContractDrift(wsId, layer);
    } else if (view === 'intel' && (force || !this.bgIntelReport())) {
      await this.loadBackgroundIntel(wsId, layer, false);
    }
  }

  // --- View 1: GQL Query ---

  async runGQL(
    queryOverride?: string,
    wsId = this.workspaceId(),
    layer = this.layerId(),
    silent = false,
  ): Promise<void> {
    if (!wsId) return;
    const query = (queryOverride ?? this.gqlQueryInput).trim() || DEFAULT_GQL_QUERY;
    this.gqlQueryInput = query;

    const seq = ++this.gqlSeq;
    this.loadingGql.set(true);
    this.gqlError.set('');
    try {
      const resp = await this.api.runGraphGQL(wsId, {
        query,
        layer: layer || undefined,
      });
      if (seq !== this.gqlSeq) return;
      this.gqlResult.set(resp.result);
      if ((resp.presets ?? []).length > 0) {
        this.gqlPresets.set(resp.presets);
      }
      if (!silent && !resp.result.error) {
        this.toast.success(
          `GQL: ${this.formatInt(resp.result.totalMatch)} Treffer in ${this.formatInt(resp.result.durationUs)} µs`,
        );
      }
    } catch (err: unknown) {
      if (seq !== this.gqlSeq) return;
      const msg = this.extractError(err, 'GQL-Abfrage konnte nicht ausgeführt werden.');
      this.gqlError.set(msg);
      if (!silent) {
        this.toast.error(msg);
      }
    } finally {
      if (seq === this.gqlSeq) {
        this.loadingGql.set(false);
      }
    }
  }

  applyGqlPreset(preset: GQLPreset): void {
    this.gqlQueryInput = preset.query;
    void this.runGQL(preset.query);
  }

  resetGqlQuery(): void {
    this.gqlQueryInput = DEFAULT_GQL_QUERY;
    void this.runGQL(DEFAULT_GQL_QUERY);
  }

  isPresetActive(preset: GQLPreset): boolean {
    return this.gqlQueryInput.trim() === preset.query.trim();
  }

  highlightGqlMatches(res: GQLResult): void {
    const seeds = (res.nodes ?? []).map((n) => n.id).filter(Boolean);
    if (seeds.length === 0) return;
    this.highlightNodes.emit({ seeds, affected: [] });
    this.toast.success(`${this.formatInt(seeds.length)} GQL-Treffer im Graph hervorgehoben`);
  }

  // --- View 2: API Contract Drift ---

  async loadContractDrift(wsId = this.workspaceId(), layer = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.contractsSeq;
    this.loadingContracts.set(true);
    this.contractError.set('');
    try {
      const rep = (await this.api.getGraphContractDrift(wsId, layer)) as ExtendedContractDriftReport;
      if (seq !== this.contractsSeq) return;
      this.contractReport.set(rep);
    } catch (err: unknown) {
      if (seq !== this.contractsSeq) return;
      this.contractError.set(
        this.extractError(err, 'API-Contract-Drift konnte nicht geladen werden.'),
      );
    } finally {
      if (seq === this.contractsSeq) {
        this.loadingContracts.set(false);
      }
    }
  }

  methodMismatchCount(rep: ExtendedContractDriftReport | null | undefined): number {
    if (!rep) return 0;
    if (typeof rep.methodMismatchCount === 'number') {
      return rep.methodMismatchCount;
    }
    return (rep.methodMismatches ?? []).length;
  }

  highlightMethodMismatchNodes(rep: ExtendedContractDriftReport): void {
    const seeds = new Set<string>();
    const affected = new Set<string>();
    for (const item of rep.methodMismatches ?? []) {
      if (item.frontendFile) seeds.add(item.frontendFile);
      if (item.backendFile) affected.add(item.backendFile);
      else if (item.route) affected.add(item.route);
    }
    const seedList = Array.from(seeds);
    const affectedList = Array.from(affected).filter((id) => !seeds.has(id));
    if (seedList.length === 0 && affectedList.length === 0) return;
    this.highlightNodes.emit({ seeds: seedList, affected: affectedList });
    this.toast.success(
      `${this.formatInt(seedList.length + affectedList.length)} Knoten mit HTTP-Methoden-Konflikt im Graph markiert`,
    );
  }

  highlightBrokenContractNodes(rep: ContractDriftReport): void {
    const seeds = Array.from(
      new Set(
        (rep.brokenCalls ?? [])
          .map((item) => item.frontendFile || item.route)
          .filter((v): v is string => Boolean(v)),
      ),
    );
    if (seeds.length === 0) return;
    this.highlightNodes.emit({ seeds, affected: [] });
    this.toast.success(`${this.formatInt(seeds.length)} betroffene Contract-Knoten im Graph markiert`);
  }

  // --- View 3: AI Task Planner ---

  onPlanMaxStepsChange(value: number | string): void {
    const n = Number(value);
    if (Number.isFinite(n) && n > 0) {
      this.planMaxSteps.set(n);
    }
  }

  appendPlanFocusFile(nodeId: string): void {
    const current = this.parseList(this.planFocusFilesInput);
    if (current.includes(nodeId)) return;
    current.push(nodeId);
    this.planFocusFilesInput = current.join(', ');
  }

  async runTaskPlanner(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const task = this.planTaskInput.trim();
    const focusFiles = this.parseList(this.planFocusFilesInput);
    if (!task && focusFiles.length === 0) {
      this.planError.set('Bitte gib eine Ticket-/Aufgabenbeschreibung oder mindestens eine Fokus-Datei an.');
      return;
    }

    const seq = ++this.planSeq;
    this.planningTask.set(true);
    this.planError.set('');
    try {
      const plan = await this.api.planTaskFromGraph(wsId, {
        task: task || `Änderungen rund um ${focusFiles.join(', ')}`,
        focusFiles: focusFiles.length > 0 ? focusFiles : undefined,
        maxSteps: this.planMaxSteps(),
        layer: this.layerId() || undefined,
      });
      if (seq !== this.planSeq) return;
      this.taskPlan.set(plan);
      this.toast.success(
        `Umsetzungsplan berechnet: ${(plan.steps ?? []).length} Schritte · Risiko ${this.riskLabel(plan.riskLevel)}`,
      );
    } catch (err: unknown) {
      if (seq !== this.planSeq) return;
      const msg = this.extractError(err, 'Umsetzungsplan konnte nicht berechnet werden.');
      this.planError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.planSeq) {
        this.planningTask.set(false);
      }
    }
  }

  highlightPlanNodes(plan: TaskExecutionPlan): void {
    const seeds = Array.from(
      new Set(
        (plan.steps ?? [])
          .map((s) => s.nodeId || s.file)
          .filter(Boolean),
      ),
    );
    const affected = Array.from(
      new Set([
        ...(plan.affectedRoutes ?? []),
        ...(plan.affectedTests ?? []),
        ...(plan.coChangeChecklist ?? []),
      ].filter((id) => Boolean(id) && !seeds.includes(id))),
    );
    if (seeds.length === 0 && affected.length === 0) return;
    this.highlightNodes.emit({ seeds, affected });
    this.toast.success(
      `Plan im Graph markiert: ${this.formatInt(seeds.length)} Schritte · ${this.formatInt(affected.length)} Folge-Knoten`,
    );
  }

  // --- View 4A: Background Intelligence ---

  async loadBackgroundIntel(
    wsId = this.workspaceId(),
    layer = this.layerId(),
    refresh = false,
  ): Promise<void> {
    if (!wsId) return;
    const seq = ++this.intelSeq;
    this.loadingIntel.set(true);
    this.intelError.set('');
    try {
      const rep = await this.api.getGraphBackgroundIntel(wsId, layer, refresh);
      if (seq !== this.intelSeq) return;
      this.bgIntelReport.set(rep);
      if (refresh) {
        this.toast.success(
          `Deep-Sweep abgeschlossen (${this.formatInt(rep.sweepDurationMs)} ms): Note ${rep.healthGrade || '—'}`,
        );
      }
    } catch (err: unknown) {
      if (seq !== this.intelSeq) return;
      const msg = this.extractError(err, 'Hintergrund-Intelligenz konnte nicht geladen werden.');
      this.intelError.set(msg);
      if (refresh) {
        this.toast.error(msg);
      }
    } finally {
      if (seq === this.intelSeq) {
        this.loadingIntel.set(false);
      }
    }
  }

  triggerDeepSweep(): void {
    void this.loadBackgroundIntel(this.workspaceId(), this.layerId(), true);
  }

  highlightAlertNodes(alert: BackgroundAlert): void {
    const seeds = (alert.nodes ?? []).filter(Boolean);
    if (seeds.length === 0) return;
    this.highlightNodes.emit({ seeds, affected: [] });
    this.toast.success(`Alert-Knoten (${this.formatInt(seeds.length)}) im Graph hervorgehoben`);
  }

  highlightUntestedHotspots(rep: BackgroundIntelReport): void {
    const seeds = (rep.untestedHotspots ?? []).map((n) => n.id).filter(Boolean);
    if (seeds.length === 0) return;
    this.highlightNodes.emit({ seeds, affected: [] });
    this.toast.success(`${this.formatInt(seeds.length)} ungetestete Hotspots im Graph markiert`);
  }

  // --- View 4B: Multi-Path Call-Chain Tracer ---

  onCallChainMaxPathsChange(value: number | string): void {
    const n = Number(value);
    if (Number.isFinite(n) && n >= 1 && n <= 5) {
      this.callChainMaxPaths.set(n);
    }
  }

  pickCallChainEndpoint(nodeId: string): void {
    if (!this.callChainFromInput.trim()) {
      this.callChainFromInput = nodeId;
    } else if (!this.callChainToInput.trim() || this.callChainFromInput.trim() !== nodeId) {
      this.callChainToInput = nodeId;
    }
  }

  swapCallChainEndpoints(): void {
    const prevFrom = this.callChainFromInput;
    this.callChainFromInput = this.callChainToInput;
    this.callChainToInput = prevFrom;
  }

  async runCallChainTrace(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const from = this.callChainFromInput.trim();
    const to = this.callChainToInput.trim();
    if (!from || !to) {
      this.callChainError.set('Bitte gib sowohl einen Start-Knoten (from) als auch einen Ziel-Knoten (to) an.');
      return;
    }

    const seq = ++this.callChainSeq;
    this.tracingCallChain.set(true);
    this.callChainError.set('');
    try {
      const rep = await this.api.traceGraphCallChain(wsId, {
        from,
        to,
        maxPaths: this.callChainMaxPaths(),
        layer: this.layerId() || undefined,
      });
      if (seq !== this.callChainSeq) return;
      this.callChainReport.set(rep);
      if (rep.found) {
        this.toast.success(`${this.formatInt(rep.pathCount)} Call-Chain-Pfade gefunden`);
      }
    } catch (err: unknown) {
      if (seq !== this.callChainSeq) return;
      const msg = this.extractError(err, 'Call-Chain konnte nicht berechnet werden.');
      this.callChainError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.callChainSeq) {
        this.tracingCallChain.set(false);
      }
    }
  }

  edgeForStep(path: CallChainPath, stepIndex: number): GraphEdge | null {
    const nodes = path.nodes ?? [];
    const edges = path.edges ?? [];
    const a = nodes[stepIndex]?.id;
    const b = nodes[stepIndex + 1]?.id;
    if (!a || !b) return null;
    const direct = edges.find(
      (e) => (e.from === a && e.to === b) || (e.from === b && e.to === a),
    );
    return direct ?? edges[stepIndex] ?? null;
  }

  highlightSingleCallChain(path: CallChainPath): void {
    const ids = (path.nodes ?? []).map((n) => n.id).filter(Boolean);
    if (ids.length === 0) return;
    const seeds = ids.length >= 2 ? [ids[0], ids[ids.length - 1]] : [ids[0]];
    const affected = ids.filter((id) => !seeds.includes(id));
    this.highlightNodes.emit({ seeds, affected });
    this.toast.success(`Call-Chain (${this.formatInt(ids.length)} Knoten) im Graph markiert`);
  }

  highlightAllCallChains(report: CallChainReport): void {
    const seeds: string[] = [];
    if (report.fromNode?.id) seeds.push(report.fromNode.id);
    if (report.toNode?.id && !seeds.includes(report.toNode.id)) seeds.push(report.toNode.id);

    const affectedSet = new Set<string>();
    for (const p of report.paths ?? []) {
      for (const n of p.nodes ?? []) {
        if (n.id && !seeds.includes(n.id)) {
          affectedSet.add(n.id);
        }
      }
    }
    const affected = Array.from(affectedSet);
    if (seeds.length === 0 && affected.length === 0) return;
    this.highlightNodes.emit({ seeds, affected });
    this.toast.success(
      `Alle ${this.formatInt(report.pathCount)} Pfade im Graph hervorgehoben`,
    );
  }

  // --- Shared Actions ---

  onInspectNode(nodeId: string): void {
    if (!nodeId) return;
    this.inspectNode.emit(nodeId);
  }

  clearHighlights(): void {
    this.highlightNodes.emit({ seeds: [], affected: [] });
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

  downloadText(content: string, filename: string, mimeType: string): void {
    if (!content) return;
    const blob = new Blob([content], { type: mimeType });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = filename;
    a.click();
    URL.revokeObjectURL(url);
    this.toast.success(`Datei ${filename} heruntergeladen`);
  }

  // --- Formatting & Status Helpers ---

  presetCategoryStatus(category: string): ZBadgeStatus {
    switch (category) {
      case 'security':
        return 'danger';
      case 'quality':
        return 'warning';
      case 'architecture':
        return 'info';
      default:
        return 'neutral';
    }
  }

  presetCategoryLabel(category: string): string {
    switch (category) {
      case 'quality':
        return 'Qualität';
      case 'architecture':
        return 'Architektur';
      case 'security':
        return 'Sicherheit';
      case 'navigation':
        return 'Navigation';
      default:
        return category || 'Preset';
    }
  }

  nodeKindStatus(kind: string): ZBadgeStatus {
    switch (kind) {
      case 'route':
        return 'info';
      case 'schema':
        return 'warning';
      case 'package':
        return 'success';
      default:
        return 'neutral';
    }
  }

  httpMethodStatus(method?: string): ZBadgeStatus {
    const m = (method ?? '').toUpperCase();
    if (m === 'DELETE') return 'danger';
    if (m === 'POST' || m === 'PUT' || m === 'PATCH') return 'warning';
    if (m === 'GET') return 'success';
    return 'info';
  }

  gradeBadgeStatus(grade?: string): ZBadgeStatus {
    const g = (grade ?? '').trim().toUpperCase();
    if (g === 'A' || g === 'A+' || g === 'B') return 'success';
    if (g === 'C') return 'info';
    if (g === 'D') return 'warning';
    if (g === 'E' || g === 'F') return 'danger';
    return 'neutral';
  }

  healthBadgeStatus(score: number): ZBadgeStatus {
    if (score >= 80) return 'success';
    if (score >= 60) return 'info';
    if (score >= 40) return 'warning';
    return 'danger';
  }

  riskBadgeStatus(risk: string): ZBadgeStatus {
    const r = (risk ?? '').toLowerCase();
    if (r === 'critical' || r === 'high') return 'danger';
    if (r === 'medium') return 'warning';
    if (r === 'low') return 'success';
    return 'neutral';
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

  phaseBadgeStatus(phase: string): ZBadgeStatus {
    switch (phase) {
      case 'types_contracts':
        return 'info';
      case 'backend_domain':
        return 'info';
      case 'backend_api':
        return 'warning';
      case 'frontend_ui':
        return 'success';
      case 'verification':
        return 'neutral';
      default:
        return 'neutral';
    }
  }

  phaseLabel(phase: string): string {
    switch (phase) {
      case 'types_contracts':
        return 'Typen & Contracts';
      case 'backend_domain':
        return 'Backend-Domain';
      case 'backend_api':
        return 'Backend-API';
      case 'frontend_ui':
        return 'Frontend-UI';
      case 'verification':
        return 'Verifikation';
      default:
        return phase || 'Schritt';
    }
  }

  severityBadgeStatus(sev: string): ZBadgeStatus {
    if (sev === 'critical') return 'danger';
    if (sev === 'warning') return 'warning';
    return 'info';
  }

  severityLabel(sev: string): string {
    switch (sev) {
      case 'critical':
        return 'Kritisch';
      case 'warning':
        return 'Warnung';
      case 'info':
        return 'Info';
      default:
        return sev || 'Info';
    }
  }

  alertCategoryLabel(category: string): string {
    switch (category) {
      case 'cycle':
        return 'Zyklus';
      case 'contract_drift':
        return 'Contract-Drift';
      case 'untested_hotspot':
        return 'Ungetesteter Hotspot';
      case 'guardrail':
        return 'Guardrail';
      case 'health_drop':
        return 'Health-Abfall';
      default:
        return category || 'Hinweis';
    }
  }

  modularityQualityLabel(q: number): string {
    if (q >= 0.45) return 'Stark modularisiert';
    if (q >= 0.25) return 'Solide Cluster-Struktur';
    if (q > 0) return 'Leichte Vermischung';
    return 'Hohe Kopplung';
  }

  formatFileLine(file?: string, line?: number): string {
    if (!file) return '—';
    return line && line > 0 ? `${file}:${line}` : file;
  }

  shortPath(id: string): string {
    if (!id) return '—';
    const parts = id.split('/');
    return parts.length > 2 ? `…/${parts.slice(-2).join('/')}` : id;
  }

  clampPercent(value: number | undefined | null): number {
    if (value === undefined || value === null || !Number.isFinite(value)) return 0;
    return Math.max(0, Math.min(100, value));
  }

  formatInt(value: number | undefined | null): string {
    if (value === undefined || value === null || !Number.isFinite(value)) return '0';
    return this.intFmt.format(Math.round(value));
  }

  formatDecimal3(value: number | undefined | null): string {
    if (value === undefined || value === null || !Number.isFinite(value)) return '0,000';
    return this.dec3Fmt.format(value);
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

  private parseList(raw: string): string[] {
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
