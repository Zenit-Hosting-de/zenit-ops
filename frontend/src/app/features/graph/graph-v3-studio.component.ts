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
  ZAlertStatus,
  ZBadge,
  ZBadgeStatus,
  ZButton,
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
  ZToggle,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import {
  ArchGuardReport,
  ArchRule,
  ArchViolation,
  CodeGraphSummary,
  GraphCommunity,
  GraphCommunityReport,
  GraphExportResult,
  GraphHistoryPoint,
  GraphHistoryReport,
  GraphNode,
  GraphSubgraphResult,
  MisplacedFile,
} from '../../core/models';

type StudioSubView = 'guard' | 'communities' | 'history' | 'export';
type RuleKindOption = 'forbid_edge' | 'max_cycles' | 'max_fan_out' | 'max_complexity' | 'require_tests';
type RuleSeverityOption = 'critical' | 'warning' | 'info';
type SubgraphDirection = 'both' | 'callers' | 'callees';
type ExportFormat = 'mermaid' | 'dot' | 'markdown';
type ExportClusterBy = 'subsystem' | 'community' | 'none';

const STUDIO_VIEW_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'guard', label: 'Architektur-Guardrails' },
  { value: 'communities', label: 'Communities & Fehlplatzierung' },
  { value: 'history', label: 'Verlauf & Drift' },
  { value: 'export', label: 'Subgraph & Export' },
];

const SUBGRAPH_HOPS_OPTIONS: readonly number[] = [1, 2, 3, 4];
const EXPORT_MAX_NODES_OPTIONS: readonly number[] = [30, 50, 80];

@Component({
  selector: 'app-graph-v3-studio',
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
    ZToggle,
    ZAlert,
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
    .gv3-shell {
      display: grid;
      gap: var(--space-4);
      min-width: 0;
    }

    .gv3-nav-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .gv3-list {
      display: grid;
      gap: var(--space-2);
    }

    .gv3-scroll-list {
      display: grid;
      gap: var(--space-2);
      max-height: calc(var(--space-9) * 4.2);
      overflow-y: auto;
    }

    .gv3-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .gv3-card--clickable {
      width: 100%;
      color: var(--text);
      text-align: left;
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .gv3-card--clickable:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .gv3-card--accent {
      border-left-color: var(--accent);
    }

    .gv3-card--success {
      border-left-color: var(--success);
    }

    .gv3-card--warning {
      border-left-color: var(--warning);
    }

    .gv3-card--danger {
      border-left-color: var(--danger);
    }

    .gv3-card--info {
      border-left-color: var(--info);
    }

    .gv3-card--disabled {
      opacity: 0.65;
    }

    .gv3-row-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .gv3-chip-list {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .gv3-chip-btn {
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

    .gv3-chip-btn:hover {
      background: var(--surface-hover);
      border-color: var(--accent);
    }

    .gv3-link-btn {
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

    .gv3-link-btn:hover {
      color: var(--accent-text);
    }

    .gv3-muted-p {
      margin: 0;
      color: var(--text-muted);
      word-break: break-word;
    }

    .gv3-rule-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 900px) {
      .gv3-rule-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .gv3-rule-row {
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
      min-width: 0;
    }

    .gv3-rule-row--critical {
      border-left-color: var(--danger);
    }

    .gv3-rule-row--warning {
      border-left-color: var(--warning);
    }

    .gv3-rule-row--info {
      border-left-color: var(--info);
    }

    .gv3-rule-main {
      display: grid;
      gap: var(--space-1);
      flex: 1 1 280px;
      min-width: 0;
    }

    .gv3-rule-actions {
      display: flex;
      align-items: center;
      gap: var(--space-3);
      flex-shrink: 0;
    }

    .gv3-meter-wrap {
      display: flex;
      align-items: center;
      gap: var(--space-2);
      min-width: 110px;
    }

    .gv3-meter {
      flex: 1 1 64px;
      height: var(--space-2);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-full);
      overflow: hidden;
    }

    .gv3-meter__fill {
      height: 100%;
      border-radius: var(--radius-full);
      background: var(--info);
      transition: width 160ms ease;
    }

    .gv3-meter__fill--success {
      background: var(--success);
    }

    .gv3-meter__fill--warning {
      background: var(--warning);
    }

    .gv3-meter__fill--danger {
      background: var(--danger);
    }

    .gv3-meter__fill--accent {
      background: var(--accent);
    }

    .gv3-trend-chart {
      display: flex;
      align-items: flex-end;
      gap: var(--space-2);
      padding: var(--space-4) var(--space-3) var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      overflow-x: auto;
      min-height: calc(var(--space-9) * 2.2);
    }

    .gv3-trend-col {
      display: grid;
      grid-template-rows: auto 1fr auto;
      justify-items: center;
      gap: var(--space-1);
      flex: 1 0 42px;
      max-width: 72px;
      padding: var(--space-1);
      border: 1px solid transparent;
      border-radius: var(--radius-sm);
      background: transparent;
      color: var(--text);
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .gv3-trend-col:hover {
      background: var(--surface-hover);
      border-color: var(--border);
    }

    .gv3-trend-col--selected {
      background: var(--accent-subtle);
      border-color: var(--accent);
    }

    .gv3-trend-track {
      display: flex;
      align-items: flex-end;
      justify-content: center;
      width: 100%;
      height: calc(var(--space-9) * 1.4);
      padding: 2px;
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      overflow: hidden;
    }

    .gv3-trend-bar {
      width: 100%;
      min-height: 4px;
      border-radius: var(--radius-sm);
      background: var(--chart-1);
      transition: height 160ms ease;
    }

    .gv3-trend-bar--success {
      background: var(--success);
    }

    .gv3-trend-bar--info {
      background: var(--info);
    }

    .gv3-trend-bar--warning {
      background: var(--warning);
    }

    .gv3-trend-bar--danger {
      background: var(--danger);
    }

    .gv3-delta-strip {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      margin-top: var(--space-2);
    }

    .gv3-export-pre {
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

    .gv3-source-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .gv3-comm-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 900px) {
      .gv3-comm-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .gv3-violation-msg {
      display: grid;
      gap: var(--space-1);
      min-width: 220px;
    }
  `,
  template: `
    <div class="gv3-shell">
      <!-- Top Studio Sub-View Navigation -->
      <div class="gv3-nav-bar">
        <z-segment
          ariaLabel="Graph-Engine v3 Studio Bereiche"
          [options]="studioViewOptions"
          [value]="activeView()"
          (valueChange)="onViewChange($event)"
        />

        <div class="z-cluster">
          @if (guardReport(); as gr) {
            <z-badge [status]="gr.passed ? 'success' : 'danger'" [dot]="true">
              Guardrails: {{ gr.grade || '—' }} ({{ gr.complianceScore }}/100)
            </z-badge>
          }
          @if (communityReport(); as cr) {
            <z-badge [status]="modularityBadgeStatus(cr.modularity)">
              Q = {{ formatDecimal3(cr.modularity) }}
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
      <!-- VIEW 1: ARCHITEKTUR-GUARDRAILS                                    -->
      <!-- ================================================================= -->
      @if (activeView() === 'guard') {
        <div class="z-stack">
          @if (guardError(); as err) {
            <z-alert status="danger" title="Architektur-Guardrails konnten nicht geladen werden" icon="error">
              {{ err }}
            </z-alert>
          }

          @if (!guardReport() && !loadingGuard()) {
            <z-panel title="Architektur-Guardrails" headingLevel="2">
              <z-empty-state title="Noch kein Guardrail-Bericht geladen">
                Prüfe Architektur-Regeln gegen den Code Knowledge Graph, um verbotene Kanten, Zyklus-Limits, Fan-Out-Grenzen und fehlende Tests sofort aufzudecken.
              </z-empty-state>
            </z-panel>
          } @else if (guardReport(); as rep) {
            <!-- KPI Strip & Persistence Bar -->
            <z-panel title="Architektur-Compliance &amp; Regelquelle" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <span class="caption z-muted">
                  Geprüft: {{ formatTimestamp(rep.checkedAt) }}
                </span>
                @if (rulesDirty()) {
                  <z-badge status="warning" [dot]="true">Ungespeicherte Änderungen</z-badge>
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    [disabled]="savingRules()"
                    (click)="resetEditableRules()"
                  >
                    Verwerfen
                  </button>
                }
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="savingRules()"
                  (click)="saveArchRules()"
                >
                  <z-icon name="save" size="sm" />
                  Regeln in .agent/arch-rules.json speichern
                </button>
              </div>

              <div class="z-stack">
                <z-metrics>
                  <z-metric
                    label="Compliance-Note"
                    [value]="rep.grade || '—'"
                    [sub]="rep.complianceScore + ' / 100 Punkte'"
                    [percent]="rep.complianceScore"
                  />
                  <z-metric
                    label="Status"
                    [value]="rep.passed ? 'Bestanden' : 'Verstöße'"
                    [sub]="formatInt((rep.violations ?? []).length) + ' aktive Verstöße'"
                  />
                  <z-metric
                    label="Regeln"
                    [value]="formatInt(rep.passedRules) + ' / ' + formatInt(rep.totalRules)"
                    [sub]="formatInt(rep.failedRules) + ' fehlgeschlagen'"
                    [percent]="rep.totalRules > 0 ? (rep.passedRules / rep.totalRules) * 100 : 100"
                  />
                  <z-metric
                    label="Kritisch / Warnungen"
                    [value]="formatInt(rep.criticalCount) + ' / ' + formatInt(rep.warningCount)"
                    sub="Kritisch · Warnungen"
                  />
                </z-metrics>

                <div class="gv3-source-bar">
                  <div class="z-cluster">
                    <z-badge [status]="rep.source === 'project_file' ? 'success' : 'info'" [dot]="true">
                      {{ rep.source === 'project_file' ? 'Projektdatei (.agent/arch-rules.json)' : 'Smart-Defaults (automatisch)' }}
                    </z-badge>
                    @if (rep.configPath) {
                      <span class="mono-sm z-muted">{{ rep.configPath }}</span>
                    }
                  </div>
                  @if (rep.summary) {
                    <span class="body-sm z-muted">{{ rep.summary }}</span>
                  }
                </div>
              </div>
            </z-panel>

            <!-- Violations Table -->
            <z-panel title="Verstöße-Tabelle" headingLevel="3">
              <div class="z-cluster" zPanelActions>
                <z-badge [status]="(rep.violations ?? []).length === 0 ? 'success' : 'danger'">
                  {{ (rep.violations ?? []).length }} Verstöße
                </z-badge>
                @if ((rep.violations ?? []).length > 0) {
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    (click)="highlightAllViolations(rep.violations ?? [])"
                  >
                    <z-icon name="hub" size="sm" />
                    Alle im Graph zeigen
                  </button>
                }
              </div>

              @if ((rep.violations ?? []).length === 0) {
                <z-alert status="success" title="Alle Architektur-Guardrails bestanden" icon="verified">
                  Es wurden keine Regelverstöße im aktuellen Code Knowledge Graph erkannt.
                </z-alert>
              } @else {
                <z-table-container ariaLabel="Tabelle der Architektur-Regelverstöße">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Schweregrad</th>
                        <th>Regel</th>
                        <th>Von → Nach</th>
                        <th>Relation</th>
                        <th>Meldung &amp; Empfehlung</th>
                        <th>Aktion</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (v of rep.violations ?? []; track v.ruleId + '-' + v.from + '-' + (v.to ?? '') + '-' + $index) {
                        <tr>
                          <td>
                            <z-badge [status]="severityBadgeStatus(v.severity)">
                              {{ severityLabel(v.severity) }}
                            </z-badge>
                          </td>
                          <td>
                            <div class="gv3-violation-msg">
                              <span class="title-sm">{{ v.ruleName }}</span>
                              <span class="caption z-mono z-muted">{{ v.ruleId }}</span>
                            </div>
                          </td>
                          <td>
                            <div class="gv3-chip-list">
                              <button
                                type="button"
                                class="gv3-link-btn mono-sm"
                                (click)="onInspectNode(v.from)"
                              >
                                {{ shortPath(v.from) }}
                              </button>
                              @if (v.to) {
                                <span class="caption z-muted">→</span>
                                <button
                                  type="button"
                                  class="gv3-link-btn mono-sm"
                                  (click)="onInspectNode(v.to)"
                                >
                                  {{ shortPath(v.to) }}
                                </button>
                              }
                            </div>
                          </td>
                          <td>
                            @if (v.relation) {
                              <z-badge status="neutral">{{ v.relation }}</z-badge>
                            } @else {
                              <span class="caption z-muted">—</span>
                            }
                          </td>
                          <td>
                            <div class="gv3-violation-msg">
                              <span class="body-sm">{{ v.message }}</span>
                              @if (v.suggestion) {
                                <span class="caption z-muted">Tipp: {{ v.suggestion }}</span>
                              }
                            </div>
                          </td>
                          <td>
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              (click)="highlightViolation(v)"
                            >
                              <z-icon name="my_location" size="sm" />
                              Im Graph zeigen
                            </button>
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }
            </z-panel>

            <!-- Inline Add New Rule Form -->
            <z-panel title="Neue Regel hinzufügen" headingLevel="3">
              <div class="z-stack">
                <div class="ops-form-row">
                  <z-field label="Regelname">
                    <input
                      zInput
                      type="text"
                      name="newRuleName"
                      placeholder="z. B. Keine UI-zu-Datenbank-Importe"
                      [(ngModel)]="newRuleName"
                    />
                  </z-field>

                  <z-field label="Regeltyp (Kind)">
                    <z-select>
                      <select
                        aria-label="Regeltyp"
                        [ngModel]="newRuleKind()"
                        (ngModelChange)="onNewRuleKindChange($event)"
                      >
                        <option value="forbid_edge">Kante verbieten (forbid_edge)</option>
                        <option value="max_cycles">Max. Zyklen (max_cycles)</option>
                        <option value="max_fan_out">Max. Fan-Out (max_fan_out)</option>
                        <option value="max_complexity">Max. Komplexität (max_complexity)</option>
                        <option value="require_tests">Tests erforderlich (require_tests)</option>
                      </select>
                    </z-select>
                  </z-field>

                  <z-field label="Schweregrad">
                    <z-select>
                      <select
                        aria-label="Schweregrad der neuen Regel"
                        [ngModel]="newRuleSeverity()"
                        (ngModelChange)="onNewRuleSeverityChange($event)"
                      >
                        <option value="critical">Kritisch (critical)</option>
                        <option value="warning">Warnung (warning)</option>
                        <option value="info">Info (info)</option>
                      </select>
                    </z-select>
                  </z-field>
                </div>

                <div class="ops-form-row">
                  <z-field [label]="newRuleKind() === 'forbid_edge' ? 'Quell-Muster (fromPattern)' : 'Ziel-Muster / Scope (fromPattern, optional)'">
                    <input
                      zInput
                      type="text"
                      name="newRuleFromPattern"
                      placeholder="z. B. frontend/** oder internal/api/**"
                      [(ngModel)]="newRuleFromPattern"
                    />
                  </z-field>

                  <z-field label="Ziel-Muster (toPattern, für forbid_edge)">
                    <input
                      zInput
                      type="text"
                      name="newRuleToPattern"
                      placeholder="z. B. internal/db/** oder internal/store/**"
                      [disabled]="newRuleKind() !== 'forbid_edge'"
                      [(ngModel)]="newRuleToPattern"
                    />
                  </z-field>

                  <z-field label="Schwellenwert (threshold)">
                    <input
                      zInput
                      type="number"
                      name="newRuleThreshold"
                      min="0"
                      placeholder="z. B. 0, 15, 25"
                      [disabled]="newRuleKind() === 'forbid_edge'"
                      [(ngModel)]="newRuleThreshold"
                    />
                  </z-field>
                </div>

                <div class="z-cluster">
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="addRule()"
                  >
                    <z-icon name="add" size="sm" />
                    Regel zur Liste hinzufügen
                  </button>
                  <span class="caption z-muted">
                    Nach Änderungen auf „Regeln in .agent/arch-rules.json speichern“ klicken, um dauerhaft zu übernehmen und neu zu prüfen.
                  </span>
                </div>
              </div>
            </z-panel>

            <!-- Active & Editable Rules List -->
            <z-panel title="Konfigurierte Architektur-Regeln" headingLevel="3">
              <div class="z-cluster" zPanelActions>
                <z-badge status="neutral">{{ editableRules().length }} Regeln</z-badge>
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="savingRules()"
                  (click)="saveArchRules()"
                >
                  <z-icon name="save" size="sm" />
                  Speichern &amp; prüfen
                </button>
              </div>

              @if (editableRules().length === 0) {
                <z-empty-state title="Keine Regeln konfiguriert">
                  Füge oben eine neue Architektur-Regel hinzu und speichere sie in .agent/arch-rules.json.
                </z-empty-state>
              } @else {
                <div class="gv3-list">
                  @for (rule of editableRules(); track rule.id + '-' + $index) {
                    <div
                      class="gv3-rule-row"
                      [class.gv3-rule-row--critical]="rule.severity === 'critical'"
                      [class.gv3-rule-row--warning]="rule.severity === 'warning'"
                      [class.gv3-rule-row--info]="rule.severity !== 'critical' && rule.severity !== 'warning'"
                      [class.gv3-card--disabled]="!rule.enabled"
                    >
                      <div class="gv3-rule-main">
                        <div class="z-cluster">
                          <span class="title-sm">{{ rule.name }}</span>
                          <z-badge [status]="severityBadgeStatus(rule.severity)">
                            {{ severityLabel(rule.severity) }}
                          </z-badge>
                          <z-badge status="neutral">{{ ruleKindLabel(rule.kind) }}</z-badge>
                          <span class="caption z-mono z-muted">{{ rule.id }}</span>
                        </div>

                        @if (rule.description) {
                          <p class="body-sm gv3-muted-p">{{ rule.description }}</p>
                        }

                        <div class="gv3-chip-list">
                          @if (rule.fromPattern) {
                            <span class="caption z-mono z-muted">
                              Von: {{ rule.fromPattern }}
                            </span>
                          }
                          @if (rule.toPattern) {
                            <span class="caption z-mono z-muted">
                              → Nach: {{ rule.toPattern }}
                            </span>
                          }
                          @if (rule.threshold !== undefined && rule.threshold !== null && rule.kind !== 'forbid_edge') {
                            <z-badge status="info">Limit: {{ rule.threshold }}</z-badge>
                          }
                          @if ((rule.relations ?? []).length > 0) {
                            <span class="caption z-muted">
                              Relationen: {{ (rule.relations ?? []).join(', ') }}
                            </span>
                          }
                        </div>
                      </div>

                      <div class="gv3-rule-actions">
                        <z-toggle
                          [checked]="rule.enabled"
                          [ariaLabel]="'Regel ' + rule.name + ' aktivieren oder deaktivieren'"
                          (checkedChange)="toggleRuleEnabled(rule.id, $event)"
                        />
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          (click)="deleteRule(rule.id)"
                        >
                          <z-icon name="delete_outline" size="sm" />
                          Löschen
                        </button>
                      </div>
                    </div>
                  }
                </div>
              }
            </z-panel>
          }
        </div>
      }

      <!-- ================================================================= -->
      <!-- VIEW 2: COMMUNITIES & FEHLPLATZIERTE DATEIEN                      -->
      <!-- ================================================================= -->
      @if (activeView() === 'communities') {
        <div class="z-stack">
          @if (communityError(); as err) {
            <z-alert status="danger" title="Community-Analyse konnte nicht geladen werden" icon="error">
              {{ err }}
            </z-alert>
          }

          @if (!communityReport() && !loadingCommunities()) {
            <z-panel title="Communities &amp; Fehlplatzierte Dateien" headingLevel="2">
              <z-empty-state title="Noch keine Community-Daten geladen">
                Erkenne natürliche Code-Cluster über den Abhängigkeitsgraph, prüfe die Modularität Q und finde Dateien mit starker Fremd-Affinität.
              </z-empty-state>
            </z-panel>
          } @else if (communityReport(); as rep) {
            <!-- Community KPIs -->
            <z-panel title="Modularität &amp; Cluster-Übersicht" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-badge [status]="modularityBadgeStatus(rep.modularity)" [dot]="true">
                  Modularität Q: {{ formatDecimal3(rep.modularity) }}
                </z-badge>
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  (click)="clearHighlights()"
                >
                  Markierung zurücksetzen
                </button>
              </div>

              <div class="z-stack">
                <z-metrics>
                  <z-metric
                    label="Modularität Q"
                    [value]="formatDecimal3(rep.modularity)"
                    [sub]="modularityQualityLabel(rep.modularity)"
                    [percent]="clampPercent(rep.modularity * 100)"
                  />
                  <z-metric
                    label="Communities"
                    [value]="formatInt(rep.communityCount)"
                    sub="Erkannte Code-Cluster"
                  />
                  <z-metric
                    label="Brücken-Knoten"
                    [value]="formatInt((rep.bridgeNodes ?? []).length)"
                    sub="Cluster-übergreifende Hubs"
                  />
                  <z-metric
                    label="Fehlplatzierte Dateien"
                    [value]="formatInt((rep.misplacedFiles ?? []).length)"
                    sub="Kandidaten für Umzug"
                  />
                </z-metrics>

                @if (rep.summary) {
                  <z-alert status="info" title="Cluster-Bewertung" icon="hub">
                    {{ rep.summary }}
                  </z-alert>
                }
              </div>
            </z-panel>

            <!-- Community Cards -->
            <z-panel title="Erkannte Communities (Klick markiert im Graph)" headingLevel="3">
              <z-badge zPanelActions status="neutral">{{ (rep.communities ?? []).length }} Cluster</z-badge>

              @if ((rep.communities ?? []).length === 0) {
                <z-empty-state title="Keine Communities gefunden">
                  Der Graph enthält zu wenige Kanten für eine Community-Clusterung.
                </z-empty-state>
              } @else {
                <div class="gv3-comm-grid">
                  @for (comm of rep.communities ?? []; track comm.id) {
                    <div
                      class="gv3-card gv3-card--clickable gv3-card--accent"
                      role="button"
                      tabindex="0"
                      (click)="highlightCommunity(comm)"
                      (keydown.enter)="highlightCommunity(comm)"
                      (keydown.space)="$event.preventDefault(); highlightCommunity(comm)"
                    >
                      <div class="gv3-row-head">
                        <div class="z-cluster">
                          <span class="title-sm">{{ comm.label || comm.id }}</span>
                          <z-badge status="info">{{ comm.dominantSubsystem || 'Unbekannt' }}</z-badge>
                        </div>
                        <span class="caption z-muted">
                          {{ formatInt(comm.nodeCount) }} Knoten · Kohäsion {{ formatRatioPercent(comm.cohesion) }}&nbsp;%
                        </span>
                      </div>

                      <div class="gv3-meter-wrap">
                        <span class="caption z-muted">Kohäsion</span>
                        <div class="gv3-meter">
                          <div
                            class="gv3-meter__fill"
                            [class.gv3-meter__fill--success]="ratioAsPercent(comm.cohesion) >= 65"
                            [class.gv3-meter__fill--warning]="ratioAsPercent(comm.cohesion) < 40"
                            [style.width.%]="clampPercent(ratioAsPercent(comm.cohesion))"
                          ></div>
                        </div>
                        <span class="caption z-mono">
                          {{ formatInt(comm.internalEdges) }} intern / {{ formatInt(comm.externalEdges) }} extern
                        </span>
                      </div>

                      @if ((comm.topNodes ?? []).length > 0) {
                        <div class="gv3-chip-list">
                          <span class="caption z-muted">Top-Knoten:</span>
                          @for (nodeId of (comm.topNodes ?? []).slice(0, 5); track nodeId) {
                            <button
                              type="button"
                              class="gv3-chip-btn mono-sm"
                              (click)="$event.stopPropagation(); onInspectNode(nodeId)"
                            >
                              {{ shortPath(nodeId) }}
                            </button>
                          }
                        </div>
                      }

                      @if ((comm.bridgeNodes ?? []).length > 0) {
                        <div class="gv3-chip-list">
                          <span class="caption z-muted">Brücken:</span>
                          @for (bridgeId of (comm.bridgeNodes ?? []).slice(0, 4); track bridgeId) {
                            <button
                              type="button"
                              class="gv3-chip-btn mono-sm"
                              (click)="$event.stopPropagation(); onInspectNode(bridgeId)"
                            >
                              <z-badge status="warning">Bridge</z-badge>
                              {{ shortPath(bridgeId) }}
                            </button>
                          }
                        </div>
                      }
                    </div>
                  }
                </div>
              }
            </z-panel>

            <!-- Misplaced Files & Bridge Nodes -->
            <div class="ops-grid-equal">
              <!-- Misplaced Files -->
              <z-panel title="Fehlplatzierte Dateien (MisplacedFiles)" headingLevel="3">
                <z-badge
                  zPanelActions
                  [status]="(rep.misplacedFiles ?? []).length > 0 ? 'warning' : 'success'"
                >
                  {{ (rep.misplacedFiles ?? []).length }} Kandidaten
                </z-badge>

                @if ((rep.misplacedFiles ?? []).length === 0) {
                  <z-alert status="success" title="Keine fehlplatzierten Dateien erkannt" icon="check_circle">
                    Alle Dateien liegen strukturell passend zu ihren stärksten Abhängigkeiten.
                  </z-alert>
                } @else {
                  <div class="gv3-scroll-list">
                    @for (mf of rep.misplacedFiles ?? []; track mf.nodeId + '-' + $index) {
                      <div class="gv3-card gv3-card--warning">
                        <div class="gv3-row-head">
                          <button
                            type="button"
                            class="gv3-link-btn mono-sm"
                            (click)="onInspectNode(mf.nodeId)"
                          >
                            {{ mf.file || mf.nodeId }}
                          </button>
                          <z-badge status="warning">
                            Fremd-Affinität {{ formatRatioPercent(mf.externalAffinity) }}&nbsp;%
                          </z-badge>
                        </div>

                        <div class="gv3-row-head">
                          <div class="z-cluster">
                            <z-badge status="neutral">{{ mf.currentSubsystem }}</z-badge>
                            <span class="caption z-muted">→</span>
                            <z-badge status="info">{{ mf.suggestedSubsystem }}</z-badge>
                          </div>
                          <button
                            zBtn="ghost"
                            size="sm"
                            type="button"
                            (click)="highlightMisplaced(mf)"
                          >
                            <z-icon name="my_location" size="sm" />
                            Im Graph zeigen
                          </button>
                        </div>

                        @if (mf.reason) {
                          <p class="body-sm gv3-muted-p">{{ mf.reason }}</p>
                        }
                      </div>
                    }
                  </div>
                }
              </z-panel>

              <!-- Bridge Nodes -->
              <z-panel title="Globale Brücken-Knoten" headingLevel="3">
                <div class="z-cluster" zPanelActions>
                  <z-badge status="info">{{ (rep.bridgeNodes ?? []).length }}</z-badge>
                  @if ((rep.bridgeNodes ?? []).length > 0) {
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="highlightBridgeNodes(rep.bridgeNodes ?? [])"
                    >
                      <z-icon name="hub" size="sm" />
                      Alle markieren
                    </button>
                  }
                </div>

                @if ((rep.bridgeNodes ?? []).length === 0) {
                  <p class="body-sm gv3-muted-p">
                    Keine ausgeprägten Cluster-Brücken-Knoten vorhanden.
                  </p>
                } @else {
                  <div class="gv3-scroll-list">
                    @for (bn of rep.bridgeNodes ?? []; track bn.id) {
                      <button
                        type="button"
                        class="gv3-card gv3-card--clickable gv3-card--info"
                        (click)="onInspectNode(bn.id)"
                      >
                        <div class="gv3-row-head">
                          <span class="mono-sm">{{ bn.file || bn.label || bn.id }}</span>
                          <z-badge status="neutral">{{ bn.subsystem }}</z-badge>
                        </div>
                        <span class="caption z-muted">
                          Grad {{ formatInt(bn.degree) }} (In {{ formatInt(bn.inDegree) }} · Out {{ formatInt(bn.outDegree) }})
                        </span>
                      </button>
                    }
                  </div>
                }
              </z-panel>
            </div>
          }
        </div>
      }

      <!-- ================================================================= -->
      <!-- VIEW 3: VERLAUF & ARCHITEKTUR-DRIFT                               -->
      <!-- ================================================================= -->
      @if (activeView() === 'history') {
        <div class="z-stack">
          @if (historyError(); as err) {
            <z-alert status="danger" title="Verlaufsdaten konnten nicht geladen werden" icon="error">
              {{ err }}
            </z-alert>
          }

          @if (!historyReport() && !loadingHistory()) {
            <z-panel title="Verlauf &amp; Architektur-Drift" headingLevel="2">
              <z-empty-state title="Noch keine Verlaufsdaten geladen">
                Verfolge Architektur-Note, Zyklen, Knotenwachstum und neue Hubs über mehrere Graph-Checkpoints hinweg.
              </z-empty-state>
            </z-panel>
          } @else if (historyReport(); as rep) {
            <!-- Delta Summary Banner -->
            <z-alert
              [status]="trendAlertStatus(rep.delta.trend)"
              [title]="'Architektur-Trend: ' + trendLabel(rep.delta.trend)"
              [icon]="trendIcon(rep.delta.trend)"
            >
              <div>
                {{ rep.delta.summary || (rep.delta.hasBaseline ? 'Vergleich seit dem vorherigen Checkpoint.' : 'Erster Checkpoint erfasst — weitere Builds zeigen Architektur-Drift.') }}
                @if (rep.delta.fromSha || rep.delta.toSha) {
                  <span class="mono-sm">
                    ({{ shortSha(rep.delta.fromSha) }} → {{ shortSha(rep.delta.toSha) }})
                  </span>
                }
              </div>

              <div class="gv3-delta-strip">
                <z-badge [status]="deltaStatus(rep.delta.healthDelta, true)">
                  Health {{ formatSigned(rep.delta.healthDelta) }}
                </z-badge>
                <z-badge [status]="deltaStatus(rep.delta.cyclesDelta, false)">
                  Zyklen {{ formatSigned(rep.delta.cyclesDelta) }}
                </z-badge>
                <z-badge status="neutral">
                  Knoten {{ formatSigned(rep.delta.nodesDelta) }}
                </z-badge>
                <z-badge status="neutral">
                  Kanten {{ formatSigned(rep.delta.edgesDelta) }}
                </z-badge>
                @if (rep.delta.violationsDelta !== 0) {
                  <z-badge [status]="deltaStatus(rep.delta.violationsDelta, false)">
                    Verstöße {{ formatSigned(rep.delta.violationsDelta) }}
                  </z-badge>
                }
              </div>
            </z-alert>

            <!-- New Hubs (if any) -->
            @if ((rep.delta.newHubs ?? []).length > 0) {
              <z-panel title="Neu entstandene Architektur-Hubs" headingLevel="3">
                <div class="z-cluster" zPanelActions>
                  <z-badge status="warning">{{ (rep.delta.newHubs ?? []).length }} neue Hubs</z-badge>
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    (click)="highlightNewHubs(rep.delta.newHubs ?? [])"
                  >
                    <z-icon name="hub" size="sm" />
                    Im Graph zeigen
                  </button>
                </div>

                <div class="gv3-chip-list">
                  @for (hubId of rep.delta.newHubs ?? []; track hubId) {
                    <button
                      type="button"
                      class="gv3-chip-btn mono-sm"
                      (click)="onInspectNode(hubId)"
                    >
                      <z-icon name="star" size="sm" />
                      {{ shortPath(hubId) }}
                    </button>
                  }
                </div>
              </z-panel>
            }

            <!-- Trend Bar Chart (Pure CSS Tokens) -->
            <z-panel title="Architektur-Trend-Balken (Health-Score je Checkpoint)" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-badge status="neutral">{{ historyChronological().length }} Checkpoints</z-badge>
                @if (rep.latest; as lat) {
                  <z-badge [status]="healthBadgeStatus(lat.healthScore)" [dot]="true">
                    Aktuell: {{ lat.healthGrade || '—' }} ({{ lat.healthScore }}/100)
                  </z-badge>
                }
              </div>

              @if (historyChronological().length === 0) {
                <z-empty-state title="Noch keine historischen Checkpoints vorhanden">
                  Baue den Code Knowledge Graph mindestens einmal, um Verlaufspunkte aufzuzeichnen.
                </z-empty-state>
              } @else {
                <div class="z-stack">
                  <div class="gv3-trend-chart" role="list" aria-label="Architektur Health-Score Verlauf">
                    @for (pt of historyChronological(); track pt.timestamp + '-' + $index) {
                      <button
                        type="button"
                        role="listitem"
                        class="gv3-trend-col"
                        [class.gv3-trend-col--selected]="selectedCheckpointTs() === pt.timestamp"
                        [title]="formatTimestamp(pt.timestamp) + ' · Score ' + pt.healthScore + '/100 · Zyklen ' + pt.cycleCount"
                        (click)="selectCheckpoint(pt)"
                      >
                        <span class="caption z-mono">{{ pt.healthScore }}</span>
                        <div class="gv3-trend-track">
                          <div
                            class="gv3-trend-bar"
                            [class.gv3-trend-bar--success]="pt.healthScore >= 80"
                            [class.gv3-trend-bar--info]="pt.healthScore >= 60 && pt.healthScore < 80"
                            [class.gv3-trend-bar--warning]="pt.healthScore >= 40 && pt.healthScore < 60"
                            [class.gv3-trend-bar--danger]="pt.healthScore < 40"
                            [style.height.%]="clampPercent(pt.healthScore)"
                          ></div>
                        </div>
                        <span class="caption z-mono z-muted">{{ shortSha(pt.headSha) }}</span>
                      </button>
                    }
                  </div>

                  <!-- Checkpoint Table with Horizontal Score Bars -->
                  <z-table-container ariaLabel="Historische Graph-Checkpoints">
                    <table zTable>
                      <thead>
                        <tr>
                          <th>Zeitpunkt</th>
                          <th>Commit (SHA)</th>
                          <th>Health-Score</th>
                          <th zNum>Zyklen</th>
                          <th zNum>Knoten</th>
                          <th zNum>Kanten</th>
                          <th zNum>Cache-Hit</th>
                        </tr>
                      </thead>
                      <tbody>
                        @for (pt of historyNewestFirst(); track pt.timestamp + '-' + $index) {
                          <tr>
                            <td class="mono-sm">{{ formatTimestamp(pt.timestamp) }}</td>
                            <td>
                              <div class="z-cluster">
                                <span class="mono-sm">{{ shortSha(pt.headSha) }}</span>
                                @if (pt.branch) {
                                  <z-badge status="neutral">{{ pt.branch }}</z-badge>
                                }
                              </div>
                            </td>
                            <td>
                              <div class="gv3-meter-wrap">
                                <z-badge [status]="healthBadgeStatus(pt.healthScore)">
                                  {{ pt.healthGrade || '—' }}
                                </z-badge>
                                <div class="gv3-meter">
                                  <div
                                    class="gv3-meter__fill"
                                    [class.gv3-meter__fill--success]="pt.healthScore >= 80"
                                    [class.gv3-meter__fill--warning]="pt.healthScore >= 40 && pt.healthScore < 60"
                                    [class.gv3-meter__fill--danger]="pt.healthScore < 40"
                                    [style.width.%]="clampPercent(pt.healthScore)"
                                  ></div>
                                </div>
                                <span class="caption z-mono">{{ pt.healthScore }}/100</span>
                              </div>
                            </td>
                            <td zNum>
                              <z-badge [status]="pt.cycleCount > 0 ? 'danger' : 'success'">
                                {{ formatInt(pt.cycleCount) }}
                              </z-badge>
                            </td>
                            <td zNum>{{ formatInt(pt.nodeCount) }}</td>
                            <td zNum>{{ formatInt(pt.edgeCount) }}</td>
                            <td zNum>
                              @if (pt.cacheHitRate !== undefined && pt.cacheHitRate !== null) {
                                {{ formatRatioPercent(pt.cacheHitRate) }}&nbsp;%
                              } @else {
                                —
                              }
                            </td>
                          </tr>
                        }
                      </tbody>
                    </table>
                  </z-table-container>
                </div>
              }
            </z-panel>
          }
        </div>
      }

      <!-- ================================================================= -->
      <!-- VIEW 4: K-HOP SUBGRAPH & DIAGRAMM-EXPORT                          -->
      <!-- ================================================================= -->
      @if (activeView() === 'export') {
        <div class="z-stack">
          <!-- Panel A: K-Hop Subgraph Extractor -->
          <z-panel title="K-Hop Subgraph-Extraktor" headingLevel="2">
            <div class="z-stack">
              <div class="ops-form-row">
                <z-field label="Seed-Knoten (kommagetrennt — Dateien, Symbole oder Routen)">
                  <input
                    zInput
                    type="text"
                    name="subgraphSeeds"
                    placeholder="z. B. internal/api/server.go, GraphService"
                    [(ngModel)]="subgraphSeedsInput"
                    (keydown.enter)="runSubgraphExtract()"
                  />
                </z-field>

                <z-field label="Richtung">
                  <z-select>
                    <select
                      aria-label="Subgraph Traversierungsrichtung"
                      [ngModel]="subgraphDirection()"
                      (ngModelChange)="onSubgraphDirectionChange($event)"
                    >
                      <option value="both">Beide Richtungen (both)</option>
                      <option value="callers">Aufrufer / Eingehend (callers)</option>
                      <option value="callees">Aufgerufene / Ausgehend (callees)</option>
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Tiefe (Hops)">
                  <z-select>
                    <select
                      aria-label="Maximale Subgraph-Hops"
                      [ngModel]="subgraphHops()"
                      (ngModelChange)="onSubgraphHopsChange($event)"
                    >
                      @for (h of subgraphHopsOptions; track h) {
                        <option [ngValue]="h">{{ h }} {{ h === 1 ? 'Hop' : 'Hops' }}</option>
                      }
                    </select>
                  </z-select>
                </z-field>
              </div>

              @if (quickSeedSuggestions().length > 0) {
                <div class="gv3-chip-list">
                  <span class="caption z-muted">Schnellauswahl (Top-Hubs):</span>
                  @for (node of quickSeedSuggestions(); track node.id) {
                    <button
                      type="button"
                      class="gv3-chip-btn mono-sm"
                      (click)="appendSubgraphSeed(node.id)"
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
                  [loading]="extractingSubgraph()"
                  (click)="runSubgraphExtract()"
                >
                  <z-icon name="account_tree" size="sm" />
                  Subgraph extrahieren
                </button>
                @if (subgraphResult(); as sub) {
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="emitSubgraphHighlights(sub)"
                  >
                    <z-icon name="hub" size="sm" />
                    Im Graph hervorheben
                  </button>
                }
              </div>

              @if (subgraphError(); as err) {
                <z-alert status="danger" title="Subgraph-Extraktion fehlgeschlagen" icon="error">
                  {{ err }}
                </z-alert>
              }

              @if (subgraphResult(); as sub) {
                <div class="z-stack">
                  <z-metrics>
                    <z-metric
                      label="Extrahierte Knoten"
                      [value]="formatInt((sub.nodes ?? []).length)"
                      [sub]="sub.direction + ' · ' + sub.maxHops + ' Hops'"
                    />
                    <z-metric
                      label="Kanten"
                      [value]="formatInt((sub.edges ?? []).length)"
                      sub="Im Teilgraph"
                    />
                    <z-metric
                      label="Entry-Points"
                      [value]="formatInt((sub.entryPoints ?? []).length)"
                      sub="Ohne eingehende Kante"
                    />
                    <z-metric
                      label="Leaf-Knoten"
                      [value]="formatInt((sub.leafNodes ?? []).length)"
                      sub="Ohne ausgehende Kante"
                    />
                  </z-metrics>

                  @if (sub.summary) {
                    <p class="body-sm gv3-muted-p">{{ sub.summary }}</p>
                  }

                  <div class="ops-grid-equal">
                    <div class="gv3-card gv3-card--info">
                      <div class="gv3-row-head">
                        <span class="title-sm">Entry-Points</span>
                        <z-badge status="info">{{ (sub.entryPoints ?? []).length }}</z-badge>
                      </div>
                      @if ((sub.entryPoints ?? []).length === 0) {
                        <span class="caption z-muted">Keine eindeutigen Entry-Points im Subgraph.</span>
                      } @else {
                        <div class="gv3-chip-list">
                          @for (ep of sub.entryPoints ?? []; track ep) {
                            <button
                              type="button"
                              class="gv3-chip-btn mono-sm"
                              (click)="onInspectNode(ep)"
                            >
                              {{ shortPath(ep) }}
                            </button>
                          }
                        </div>
                      }
                    </div>

                    <div class="gv3-card gv3-card--success">
                      <div class="gv3-row-head">
                        <span class="title-sm">Leaf-Knoten</span>
                        <z-badge status="success">{{ (sub.leafNodes ?? []).length }}</z-badge>
                      </div>
                      @if ((sub.leafNodes ?? []).length === 0) {
                        <span class="caption z-muted">Keine Leaf-Knoten im Subgraph.</span>
                      } @else {
                        <div class="gv3-chip-list">
                          @for (leaf of sub.leafNodes ?? []; track leaf) {
                            <button
                              type="button"
                              class="gv3-chip-btn mono-sm"
                              (click)="onInspectNode(leaf)"
                            >
                              {{ shortPath(leaf) }}
                            </button>
                          }
                        </div>
                      }
                    </div>
                  </div>

                  @if (sub.mermaid) {
                    <div class="z-stack">
                      <div class="gv3-row-head">
                        <span class="title-sm">Subgraph Mermaid-Diagramm</span>
                        <div class="z-cluster">
                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            (click)="copyText(sub.mermaid, 'Subgraph Mermaid-Diagramm')"
                          >
                            <z-icon name="content_copy" size="sm" />
                            Kopieren
                          </button>
                          <button
                            zBtn="ghost"
                            size="sm"
                            type="button"
                            (click)="downloadText(sub.mermaid, 'graph-subgraph.mmd', 'text/plain;charset=utf-8')"
                          >
                            <z-icon name="download" size="sm" />
                            Herunterladen (.mmd)
                          </button>
                        </div>
                      </div>
                      <pre class="mono-sm gv3-export-pre">{{ sub.mermaid }}</pre>
                    </div>
                  }
                </div>
              }
            </div>
          </z-panel>

          <!-- Panel B: Diagram Exporter -->
          <z-panel title="Diagramm-Exporter (Mermaid / Graphviz DOT / Markdown)" headingLevel="2">
            <div class="z-stack">
              <div class="ops-form-row">
                <z-field label="Export-Format">
                  <z-select>
                    <select
                      aria-label="Diagramm-Export-Format"
                      [ngModel]="exportFormat()"
                      (ngModelChange)="onExportFormatChange($event)"
                    >
                      <option value="mermaid">Mermaid (.mmd)</option>
                      <option value="dot">Graphviz DOT (.dot)</option>
                      <option value="markdown">Markdown-Dokument (.md)</option>
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Gruppierung (clusterBy)">
                  <z-select>
                    <select
                      aria-label="Diagramm-Gruppierung"
                      [ngModel]="exportClusterBy()"
                      (ngModelChange)="onExportClusterByChange($event)"
                    >
                      <option value="subsystem">Nach Subsystem (subsystem)</option>
                      <option value="community">Nach Community (community)</option>
                      <option value="none">Keine Gruppierung (none)</option>
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Max. Knoten">
                  <z-select>
                    <select
                      aria-label="Maximale Knotenanzahl im Export"
                      [ngModel]="exportMaxNodes()"
                      (ngModelChange)="onExportMaxNodesChange($event)"
                    >
                      @for (maxN of exportMaxNodesOptions; track maxN) {
                        <option [ngValue]="maxN">{{ maxN }} Knoten</option>
                      }
                    </select>
                  </z-select>
                </z-field>
              </div>

              <div class="ops-form-row">
                <z-field label="Optionaler Fokus-Knoten (focus)">
                  <input
                    zInput
                    type="text"
                    name="exportFocus"
                    placeholder="z. B. internal/api/server.go"
                    [(ngModel)]="exportFocusInput"
                    (keydown.enter)="runDiagramExport()"
                  />
                </z-field>

                <z-field label="Optionales Subsystem">
                  @if (availableSubsystems().length > 0) {
                    <z-select>
                      <select
                        aria-label="Subsystem-Filter für Diagramm-Export"
                        [ngModel]="exportSubsystem()"
                        (ngModelChange)="exportSubsystem.set($event)"
                      >
                        <option value="">Alle Subsysteme</option>
                        @for (subName of availableSubsystems(); track subName) {
                          <option [value]="subName">{{ subName }}</option>
                        }
                      </select>
                    </z-select>
                  } @else {
                    <input
                      zInput
                      type="text"
                      name="exportSubsystemInput"
                      placeholder="z. B. api, graph, frontend"
                      [ngModel]="exportSubsystem()"
                      (ngModelChange)="exportSubsystem.set($event)"
                    />
                  }
                </z-field>
              </div>

              <div class="z-cluster">
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="exportingDiagram()"
                  (click)="runDiagramExport()"
                >
                  <z-icon name="code" size="sm" />
                  Diagramm generieren
                </button>
              </div>

              @if (exportError(); as err) {
                <z-alert status="danger" title="Diagramm-Export fehlgeschlagen" icon="error">
                  {{ err }}
                </z-alert>
              }

              @if (exportResult(); as exp) {
                <div class="z-stack">
                  <div class="gv3-row-head">
                    <div class="z-cluster">
                      <z-badge status="info">{{ exp.format.toUpperCase() }}</z-badge>
                      <z-badge status="neutral">{{ formatInt(exp.nodeCount) }} Knoten</z-badge>
                      <z-badge status="neutral">{{ formatInt(exp.edgeCount) }} Kanten</z-badge>
                      @if (exp.truncated) {
                        <z-badge status="warning">Auf Limit gekürzt</z-badge>
                      }
                    </div>

                    <div class="z-cluster">
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        (click)="copyText(exp.content, 'Exportiertes Diagramm')"
                      >
                        <z-icon name="content_copy" size="sm" />
                        Kopieren
                      </button>
                      <button
                        zBtn="primary"
                        size="sm"
                        type="button"
                        (click)="downloadExportedDiagram(exp)"
                      >
                        <z-icon name="download" size="sm" />
                        Herunterladen ({{ exportExtension(exp.format) }})
                      </button>
                    </div>
                  </div>

                  <pre class="mono-sm gv3-export-pre">{{ exp.content }}</pre>
                </div>
              }
            </div>
          </z-panel>
        </div>
      }
    </div>
  `,
})
export class GraphV3StudioComponent {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  private readonly intFmt = new Intl.NumberFormat('de-DE', { maximumFractionDigits: 0 });
  private readonly dec1Fmt = new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 0,
    maximumFractionDigits: 1,
  });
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
  readonly studioViewOptions = STUDIO_VIEW_OPTIONS;
  readonly subgraphHopsOptions = SUBGRAPH_HOPS_OPTIONS;
  readonly exportMaxNodesOptions = EXPORT_MAX_NODES_OPTIONS;
  readonly activeView = signal<StudioSubView>('guard');

  // --- View 1: Architecture Guardrails ---
  readonly loadingGuard = signal(false);
  readonly savingRules = signal(false);
  readonly guardError = signal('');
  readonly guardReport = signal<ArchGuardReport | null>(null);
  readonly editableRules = signal<ArchRule[]>([]);
  readonly rulesDirty = signal(false);

  newRuleName = '';
  readonly newRuleKind = signal<RuleKindOption>('forbid_edge');
  readonly newRuleSeverity = signal<RuleSeverityOption>('warning');
  newRuleFromPattern = '';
  newRuleToPattern = '';
  newRuleThreshold: number | null = 0;

  // --- View 2: Communities & Misplaced Files ---
  readonly loadingCommunities = signal(false);
  readonly communityError = signal('');
  readonly communityReport = signal<GraphCommunityReport | null>(null);

  // --- View 3: History & Drift ---
  readonly loadingHistory = signal(false);
  readonly historyError = signal('');
  readonly historyReport = signal<GraphHistoryReport | null>(null);
  readonly selectedCheckpointTs = signal('');

  // --- View 4: Subgraph & Diagram Export ---
  subgraphSeedsInput = '';
  readonly subgraphDirection = signal<SubgraphDirection>('both');
  readonly subgraphHops = signal(2);
  readonly extractingSubgraph = signal(false);
  readonly subgraphError = signal('');
  readonly subgraphResult = signal<GraphSubgraphResult | null>(null);

  readonly exportFormat = signal<ExportFormat>('mermaid');
  exportFocusInput = '';
  readonly exportSubsystem = signal('');
  readonly exportClusterBy = signal<ExportClusterBy>('subsystem');
  readonly exportMaxNodes = signal(50);
  readonly exportingDiagram = signal(false);
  readonly exportError = signal('');
  readonly exportResult = signal<GraphExportResult | null>(null);

  // --- Request Sequence Guards ---
  private guardSeq = 0;
  private communitiesSeq = 0;
  private historySeq = 0;
  private lastContextKey = '';
  private lastGraphStamp = '';

  // --- Derived State ---
  readonly isActiveViewLoading = computed(() => {
    switch (this.activeView()) {
      case 'guard':
        return this.loadingGuard() || this.savingRules();
      case 'communities':
        return this.loadingCommunities();
      case 'history':
        return this.loadingHistory();
      case 'export':
        return this.extractingSubgraph() || this.exportingDiagram();
    }
  });

  readonly quickSeedSuggestions = computed<GraphNode[]>(() => {
    const g = this.graph();
    if (!g) return [];
    const hubs = g.godNodes ?? [];
    if (hubs.length > 0) return hubs.slice(0, 6);
    return (g.nodes ?? []).slice(0, 6);
  });

  readonly availableSubsystems = computed<string[]>(() => {
    const subs = this.graph()?.subsystems ?? [];
    return subs.map((s) => s.name).filter(Boolean);
  });

  readonly historyChronological = computed<GraphHistoryPoint[]>(() => {
    const pts = [...(this.historyReport()?.points ?? [])];
    pts.sort((a, b) => new Date(a.timestamp).getTime() - new Date(b.timestamp).getTime());
    return pts;
  });

  readonly historyNewestFirst = computed<GraphHistoryPoint[]>(() => {
    return [...this.historyChronological()].reverse();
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
          this.guardReport.set(null);
          this.editableRules.set([]);
          this.rulesDirty.set(false);
          this.communityReport.set(null);
          this.historyReport.set(null);
          this.subgraphResult.set(null);
          this.exportResult.set(null);
          this.guardError.set('');
          this.communityError.set('');
          this.historyError.set('');
          this.subgraphError.set('');
          this.exportError.set('');
          void this.ensureViewLoaded(view, wsId, layer, true);
          return;
        }

        if (graphRebuilt) {
          this.lastGraphStamp = graphStamp;
          this.guardReport.set(null);
          this.communityReport.set(null);
          this.historyReport.set(null);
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
    if (value === 'guard' || value === 'communities' || value === 'history' || value === 'export') {
      this.activeView.set(value);
    }
  }

  refreshActiveView(): void {
    const wsId = this.workspaceId();
    if (!wsId) return;
    void this.ensureViewLoaded(this.activeView(), wsId, this.layerId(), true);
  }

  private async ensureViewLoaded(
    view: StudioSubView,
    wsId: string,
    layer: string,
    force: boolean,
  ): Promise<void> {
    if (view === 'guard' && (force || !this.guardReport())) {
      await this.loadArchGuard(wsId, layer);
    } else if (view === 'communities' && (force || !this.communityReport())) {
      await this.loadCommunities(wsId, layer);
    } else if (view === 'history' && (force || !this.historyReport())) {
      await this.loadHistory(wsId, layer);
    }
  }

  // --- View 1: Architecture Guardrails ---

  async loadArchGuard(wsId = this.workspaceId(), layer = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.guardSeq;
    this.loadingGuard.set(true);
    this.guardError.set('');
    try {
      const rep = await this.api.getGraphArchGuard(wsId, layer);
      if (seq !== this.guardSeq) return;
      this.guardReport.set(rep);
      this.editableRules.set((rep.rules ?? []).map((r) => ({ ...r })));
      this.rulesDirty.set(false);
    } catch (err: unknown) {
      if (seq !== this.guardSeq) return;
      this.guardError.set(this.extractError(err, 'Architektur-Guardrails konnten nicht geladen werden.'));
    } finally {
      if (seq === this.guardSeq) {
        this.loadingGuard.set(false);
      }
    }
  }

  onNewRuleKindChange(value: string): void {
    if (
      value === 'forbid_edge' ||
      value === 'max_cycles' ||
      value === 'max_fan_out' ||
      value === 'max_complexity' ||
      value === 'require_tests'
    ) {
      this.newRuleKind.set(value);
      if (value === 'max_cycles') this.newRuleThreshold = 0;
      else if (value === 'max_fan_out') this.newRuleThreshold = 15;
      else if (value === 'max_complexity') this.newRuleThreshold = 25;
      else if (value === 'require_tests') this.newRuleThreshold = 1;
    }
  }

  onNewRuleSeverityChange(value: string): void {
    if (value === 'critical' || value === 'warning' || value === 'info') {
      this.newRuleSeverity.set(value);
    }
  }

  addRule(): void {
    const name = this.newRuleName.trim();
    const kind = this.newRuleKind();
    const fromPattern = this.newRuleFromPattern.trim();
    const toPattern = this.newRuleToPattern.trim();

    if (!name) {
      this.toast.warning('Bitte einen Regelnamen eingeben.');
      return;
    }
    if (kind === 'forbid_edge' && (!fromPattern || !toPattern)) {
      this.toast.warning('Für „forbid_edge“ werden sowohl Quell-Muster (fromPattern) als auch Ziel-Muster (toPattern) benötigt.');
      return;
    }

    const slug = name
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 32);
    const id = `${slug || 'rule'}-${Date.now().toString(36).slice(-4)}`;

    const rule: ArchRule = {
      id,
      name,
      kind,
      severity: this.newRuleSeverity(),
      fromPattern: fromPattern || undefined,
      toPattern: kind === 'forbid_edge' ? toPattern || undefined : undefined,
      threshold: kind === 'forbid_edge' ? undefined : Number(this.newRuleThreshold ?? 0),
      enabled: true,
    };

    this.editableRules.update((list) => [...list, rule]);
    this.rulesDirty.set(true);

    this.newRuleName = '';
    this.newRuleFromPattern = '';
    this.newRuleToPattern = '';
    this.toast.info(`Regel „${rule.name}“ hinzugefügt — bitte speichern, um sie anzuwenden.`);
  }

  toggleRuleEnabled(ruleId: string, enabled: boolean): void {
    this.editableRules.update((list) =>
      list.map((r) => (r.id === ruleId ? { ...r, enabled } : r)),
    );
    this.rulesDirty.set(true);
  }

  deleteRule(ruleId: string): void {
    this.editableRules.update((list) => list.filter((r) => r.id !== ruleId));
    this.rulesDirty.set(true);
  }

  resetEditableRules(): void {
    const rep = this.guardReport();
    if (!rep) return;
    this.editableRules.set((rep.rules ?? []).map((r) => ({ ...r })));
    this.rulesDirty.set(false);
  }

  async saveArchRules(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.savingRules()) return;
    const ctxKey = this.lastContextKey;
    this.savingRules.set(true);
    this.guardError.set('');
    try {
      const updated = await this.api.saveGraphArchRules(wsId, {
        rules: this.editableRules(),
        layer: this.layerId() || undefined,
      });
      // Workspace/layer switched meanwhile: don't load A's rules into B's editor (next save would write them to B).
      if (ctxKey !== this.lastContextKey) return;
      this.guardReport.set(updated);
      this.editableRules.set((updated.rules ?? []).map((r) => ({ ...r })));
      this.rulesDirty.set(false);
      this.toast.success(
        `Regeln in .agent/arch-rules.json gespeichert · Compliance ${updated.grade} (${updated.complianceScore}/100)`,
      );
    } catch (err: unknown) {
      if (ctxKey !== this.lastContextKey) return;
      const msg = this.extractError(err, 'Regeln konnten nicht gespeichert werden.');
      this.guardError.set(msg);
      this.toast.error(msg);
    } finally {
      this.savingRules.set(false);
    }
  }

  highlightViolation(v: ArchViolation): void {
    const seeds = v.from ? [v.from] : [];
    const affected = [v.from, v.to].filter((x): x is string => Boolean(x));
    this.highlightNodes.emit({ seeds, affected });
    this.toast.info(`Verstoß „${v.ruleName}“ im Graph hervorgehoben`);
  }

  highlightAllViolations(violations: ArchViolation[]): void {
    const seeds = Array.from(new Set(violations.map((v) => v.from).filter(Boolean)));
    const affected = Array.from(
      new Set(
        violations
          .flatMap((v) => [v.from, v.to])
          .filter((x): x is string => Boolean(x)),
      ),
    );
    if (affected.length === 0) return;
    this.highlightNodes.emit({ seeds, affected });
    this.toast.info(`${affected.length} betroffene Knoten im Graph hervorgehoben`);
  }

  // --- View 2: Communities & Misplaced Files ---

  async loadCommunities(wsId = this.workspaceId(), layer = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.communitiesSeq;
    this.loadingCommunities.set(true);
    this.communityError.set('');
    try {
      const rep = await this.api.getGraphCommunities(wsId, layer);
      if (seq !== this.communitiesSeq) return;
      this.communityReport.set(rep);
    } catch (err: unknown) {
      if (seq !== this.communitiesSeq) return;
      this.communityError.set(this.extractError(err, 'Community-Analyse konnte nicht geladen werden.'));
    } finally {
      if (seq === this.communitiesSeq) {
        this.loadingCommunities.set(false);
      }
    }
  }

  highlightCommunity(comm: GraphCommunity): void {
    const top = comm.topNodes ?? [];
    const bridges = comm.bridgeNodes ?? [];
    const affected = Array.from(new Set([...top, ...bridges]));
    const seeds = top.slice(0, 3);
    if (affected.length === 0) return;
    this.highlightNodes.emit({ seeds, affected });
    this.toast.info(`Community „${comm.label || comm.id}“ im Graph hervorgehoben`);
  }

  highlightMisplaced(mf: MisplacedFile): void {
    if (!mf.nodeId) return;
    this.highlightNodes.emit({ seeds: [mf.nodeId], affected: [mf.nodeId] });
    this.inspectNode.emit(mf.nodeId);
  }

  highlightBridgeNodes(nodes: GraphNode[]): void {
    const ids = nodes.map((n) => n.id).filter(Boolean);
    if (ids.length === 0) return;
    this.highlightNodes.emit({ seeds: ids, affected: ids });
    this.toast.info(`${ids.length} Brücken-Knoten im Graph hervorgehoben`);
  }

  // --- View 3: History & Drift ---

  async loadHistory(wsId = this.workspaceId(), layer = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.historySeq;
    this.loadingHistory.set(true);
    this.historyError.set('');
    try {
      const rep = await this.api.getGraphHistory(wsId, layer, 30);
      if (seq !== this.historySeq) return;
      this.historyReport.set(rep);
      if (rep.latest?.timestamp) {
        this.selectedCheckpointTs.set(rep.latest.timestamp);
      }
    } catch (err: unknown) {
      if (seq !== this.historySeq) return;
      this.historyError.set(this.extractError(err, 'Architektur-Verlauf konnte nicht geladen werden.'));
    } finally {
      if (seq === this.historySeq) {
        this.loadingHistory.set(false);
      }
    }
  }

  selectCheckpoint(pt: GraphHistoryPoint): void {
    this.selectedCheckpointTs.set(pt.timestamp);
    const hubs = pt.topHubIds ?? [];
    if (hubs.length > 0) {
      this.highlightNodes.emit({ seeds: hubs.slice(0, 3), affected: hubs });
    }
  }

  highlightNewHubs(hubIds: string[]): void {
    if (hubIds.length === 0) return;
    this.highlightNodes.emit({ seeds: hubIds, affected: hubIds });
    this.toast.info(`${hubIds.length} neue Hubs im Graph hervorgehoben`);
  }

  // --- View 4: Subgraph & Diagram Export ---

  onSubgraphDirectionChange(value: string): void {
    if (value === 'both' || value === 'callers' || value === 'callees') {
      this.subgraphDirection.set(value);
    }
  }

  onSubgraphHopsChange(value: number | string): void {
    const n = Number(value);
    if (Number.isFinite(n) && n >= 1 && n <= 4) {
      this.subgraphHops.set(n);
    }
  }

  appendSubgraphSeed(nodeId: string): void {
    const existing = this.parseCsv(this.subgraphSeedsInput);
    if (!existing.includes(nodeId)) {
      existing.push(nodeId);
      this.subgraphSeedsInput = existing.join(', ');
    }
  }

  async runSubgraphExtract(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    const seeds = this.parseCsv(this.subgraphSeedsInput);
    if (seeds.length === 0) {
      this.toast.warning('Bitte mindestens einen Seed-Knoten eingeben.');
      return;
    }

    const ctxKey = this.lastContextKey;
    this.extractingSubgraph.set(true);
    this.subgraphError.set('');
    try {
      const res = await this.api.extractGraphSubgraph(wsId, {
        seeds,
        direction: this.subgraphDirection(),
        maxHops: this.subgraphHops(),
        layer: this.layerId() || undefined,
      });
      if (ctxKey !== this.lastContextKey) return;
      this.subgraphResult.set(res);
      this.emitSubgraphHighlights(res);
      this.toast.success(
        `Subgraph extrahiert: ${(res.nodes ?? []).length} Knoten · ${(res.edges ?? []).length} Kanten`,
      );
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Subgraph-Extraktion fehlgeschlagen.');
      this.subgraphError.set(msg);
      this.toast.error(msg);
    } finally {
      this.extractingSubgraph.set(false);
    }
  }

  emitSubgraphHighlights(res: GraphSubgraphResult): void {
    const seedIds = (res.seeds ?? []).map((n) => n.id).filter(Boolean);
    const nodeIds = (res.nodes ?? []).map((n) => n.id).filter(Boolean);
    if (seedIds.length === 0 && nodeIds.length === 0) return;
    this.highlightNodes.emit({ seeds: seedIds, affected: nodeIds });
  }

  onExportFormatChange(value: string): void {
    if (value === 'mermaid' || value === 'dot' || value === 'markdown') {
      this.exportFormat.set(value);
    }
  }

  onExportClusterByChange(value: string): void {
    if (value === 'subsystem' || value === 'community' || value === 'none') {
      this.exportClusterBy.set(value);
    }
  }

  onExportMaxNodesChange(value: number | string): void {
    const n = Number(value);
    if (Number.isFinite(n) && n > 0) {
      this.exportMaxNodes.set(n);
    }
  }

  async runDiagramExport(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const ctxKey = this.lastContextKey;
    this.exportingDiagram.set(true);
    this.exportError.set('');
    try {
      const res = await this.api.exportGraphDiagram(wsId, {
        format: this.exportFormat(),
        focus: this.exportFocusInput.trim() || undefined,
        subsystem: this.exportSubsystem().trim() || undefined,
        clusterBy: this.exportClusterBy(),
        maxNodes: this.exportMaxNodes(),
        layer: this.layerId() || undefined,
      });
      if (ctxKey !== this.lastContextKey) return;
      this.exportResult.set(res);
      this.toast.success(
        `Diagramm (${res.format.toUpperCase()}) generiert: ${res.nodeCount} Knoten · ${res.edgeCount} Kanten`,
      );
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Diagramm-Export fehlgeschlagen.');
      this.exportError.set(msg);
      this.toast.error(msg);
    } finally {
      this.exportingDiagram.set(false);
    }
  }

  downloadExportedDiagram(exp: GraphExportResult): void {
    const ext = this.exportExtension(exp.format);
    const mime =
      exp.format === 'markdown'
        ? 'text/markdown;charset=utf-8'
        : 'text/plain;charset=utf-8';
    this.downloadText(exp.content, `code-graph${ext}`, mime);
  }

  exportExtension(format: string): string {
    switch (format) {
      case 'dot':
        return '.dot';
      case 'markdown':
        return '.md';
      default:
        return '.mmd';
    }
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

  ruleKindLabel(kind: string): string {
    switch (kind) {
      case 'forbid_edge':
        return 'Kante verbieten';
      case 'max_cycles':
        return 'Max. Zyklen';
      case 'max_fan_out':
        return 'Max. Fan-Out';
      case 'max_complexity':
        return 'Max. Komplexität';
      case 'require_tests':
        return 'Tests erforderlich';
      default:
        return kind;
    }
  }

  modularityBadgeStatus(q: number): ZBadgeStatus {
    if (q >= 0.4) return 'success';
    if (q >= 0.2) return 'info';
    if (q > 0) return 'warning';
    return 'danger';
  }

  modularityQualityLabel(q: number): string {
    if (q >= 0.45) return 'Stark modularisiert';
    if (q >= 0.25) return 'Solide Cluster-Struktur';
    if (q > 0) return 'Leichte Vermischung';
    return 'Hohe Kopplung';
  }

  healthBadgeStatus(score: number): ZBadgeStatus {
    if (score >= 80) return 'success';
    if (score >= 60) return 'info';
    if (score >= 40) return 'warning';
    return 'danger';
  }

  trendAlertStatus(trend: string): ZAlertStatus {
    if (trend === 'improving') return 'success';
    if (trend === 'degrading') return 'danger';
    return 'info';
  }

  trendLabel(trend: string): string {
    switch (trend) {
      case 'improving':
        return 'Verbessernd';
      case 'degrading':
        return 'Verschlechternd';
      default:
        return 'Stabil';
    }
  }

  trendIcon(trend: string): string {
    switch (trend) {
      case 'improving':
        return 'trending_up';
      case 'degrading':
        return 'trending_down';
      default:
        return 'trending_flat';
    }
  }

  deltaStatus(delta: number, higherIsBetter: boolean): ZBadgeStatus {
    if (delta === 0) return 'neutral';
    const good = higherIsBetter ? delta > 0 : delta < 0;
    return good ? 'success' : 'danger';
  }

  formatSigned(delta: number): string {
    if (!Number.isFinite(delta) || delta === 0) return '0';
    return delta > 0 ? `+${this.intFmt.format(delta)}` : this.intFmt.format(delta);
  }

  shortPath(id: string): string {
    if (!id) return '—';
    const parts = id.split('/');
    return parts.length > 2 ? `…/${parts.slice(-2).join('/')}` : id;
  }

  shortSha(sha?: string): string {
    if (!sha) return '—';
    return sha.length > 7 ? sha.slice(0, 7) : sha;
  }

  clampPercent(value: number | undefined | null): number {
    if (value === undefined || value === null || !Number.isFinite(value)) return 0;
    return Math.max(0, Math.min(100, value));
  }

  ratioAsPercent(value: number | undefined | null): number {
    if (value === undefined || value === null || !Number.isFinite(value)) return 0;
    return value <= 1 ? value * 100 : value;
  }

  formatInt(value: number | undefined | null): string {
    if (value === undefined || value === null || !Number.isFinite(value)) return '0';
    return this.intFmt.format(Math.round(value));
  }

  formatRatioPercent(value: number | undefined | null): string {
    return this.dec1Fmt.format(this.ratioAsPercent(value));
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
