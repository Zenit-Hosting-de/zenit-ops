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
  DuplicateReport,
  GitArchDiffReport,
  GraphBenchmarkReport,
  GraphNode,
  MemorySyncReport,
  SimilarityReport,
  SymbolRefactorPreview,
} from '../../core/models';
import {
  AgentBriefResponse,
  GraphIntelApiService,
} from '../../core/graph-intel-api.service';

type LabSubView = 'similarity' | 'gitdiff' | 'refactor' | 'bench';

interface ThresholdOption {
  readonly value: number;
  readonly label: string;
}

const LAB_VIEW_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'similarity', label: 'Ähnlichkeit & Clone-Radar' },
  { value: 'gitdiff', label: 'Git-Ref Architektur-Diff' },
  { value: 'refactor', label: 'Symbol-Refactor-Vorschau' },
  { value: 'bench', label: 'Agent-Brief, Memory & Bench' },
];

const DUPLICATE_THRESHOLD_OPTIONS: readonly ThresholdOption[] = [
  { value: 0.45, label: '45 % — Breite Erkennung' },
  { value: 0.55, label: '55 % — Ausgewogen' },
  { value: 0.65, label: '65 % — Präzise Clones' },
  { value: 0.75, label: '75 % — Strikte Duplikate' },
];

const SIMILAR_LIMIT_OPTIONS: readonly number[] = [5, 10, 20, 30];

const GIT_REF_PRESETS: readonly string[] = ['HEAD~1', 'HEAD~5', 'HEAD', 'main'];

const BRIEF_TOKEN_OPTIONS: readonly number[] = [500, 800, 1400, 2400];

@Component({
  selector: 'app-graph-v5-lab',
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
    .gv5-shell {
      display: grid;
      gap: var(--space-4);
      min-width: 0;
    }

    .gv5-nav-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .gv5-row-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .gv5-muted-p {
      margin: 0;
      color: var(--text-muted);
      word-break: break-word;
    }

    .gv5-query-bar {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 820px) {
      .gv5-query-bar {
        grid-template-columns: minmax(0, 1fr) auto;
      }
    }

    .gv5-query-bar--with-select {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 860px) {
      .gv5-query-bar--with-select {
        grid-template-columns: minmax(0, 1fr) 160px auto;
      }
    }

    .gv5-preset-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .gv5-preset-chip {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      padding: var(--space-1) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      color: var(--text);
      cursor: pointer;
      font-family: var(--font-mono);
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .gv5-preset-chip:hover {
      background: var(--surface-hover);
      border-color: var(--accent);
    }

    .gv5-preset-chip--active {
      background: var(--accent-subtle);
      border-color: var(--accent);
      color: var(--accent-text);
    }

    .gv5-chip-list {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .gv5-chip-btn {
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

    .gv5-chip-btn:hover {
      background: var(--surface-hover);
      border-color: var(--accent);
    }

    .gv5-token-pill {
      display: inline-flex;
      align-items: center;
      padding: var(--space-1) var(--space-2);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text-muted);
      font-family: var(--font-mono);
    }

    .gv5-token-pill--added {
      background: var(--success-subtle);
      border-color: var(--success);
      color: var(--text);
    }

    .gv5-token-pill--removed {
      background: var(--danger-subtle);
      border-color: var(--danger);
      color: var(--text);
    }

    .gv5-link-btn {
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

    .gv5-link-btn:hover {
      color: var(--accent-text);
    }

    .gv5-list {
      display: grid;
      gap: var(--space-3);
      min-width: 0;
    }

    .gv5-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .gv5-card--accent {
      border-left-color: var(--accent);
    }

    .gv5-card--info {
      border-left-color: var(--info);
    }

    .gv5-card--success {
      border-left-color: var(--success);
    }

    .gv5-card--warning {
      border-left-color: var(--warning);
    }

    .gv5-card--danger {
      border-left-color: var(--danger);
    }

    .gv5-meter {
      height: var(--space-1);
      width: 100%;
      border-radius: var(--radius-full);
      background: var(--bg);
      border: 1px solid var(--border);
      overflow: hidden;
    }

    .gv5-meter__fill {
      height: 100%;
      background: var(--info);
      transition: width 160ms ease;
    }

    .gv5-meter__fill--high {
      background: var(--danger);
    }

    .gv5-meter__fill--medium {
      background: var(--warning);
    }

    .gv5-meter__fill--low {
      background: var(--success);
    }

    .gv5-pair-grid {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 760px) {
      .gv5-pair-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .gv5-file-box {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      min-width: 0;
    }

    .gv5-suggestion-box {
      display: flex;
      align-items: flex-start;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text);
    }

    .gv5-click-row {
      cursor: pointer;
      transition: background-color 120ms ease;
    }

    .gv5-click-row:hover {
      background: var(--surface-hover);
    }

    .gv5-cell-stack {
      display: grid;
      gap: var(--space-1);
      min-width: 0;
    }

    .gv5-mono-break {
      word-break: break-word;
    }

    .gv5-def-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .gv5-snippet-grid {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 820px) {
      .gv5-snippet-grid--split {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .gv5-code-strip {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-2) var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      min-width: 0;
      overflow-x: auto;
    }

    .gv5-code-strip--before {
      border-left: 3px solid var(--warning);
    }

    .gv5-code-strip--after {
      border-left: 3px solid var(--success);
      background: var(--success-subtle);
    }

    .gv5-code-line {
      margin: 0;
      font-family: var(--font-mono);
      white-space: pre-wrap;
      word-break: break-all;
      color: var(--text);
    }

    .gv5-latency-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
    }

    .gv5-latency-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-top: 3px solid var(--accent);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .gv5-latency-value {
      font-family: var(--font-mono);
      font-weight: 600;
      color: var(--text);
    }

    .gv5-route-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 780px) {
      .gv5-route-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .gv5-sub-box {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      min-width: 0;
      align-content: start;
    }
  `,
  template: `
    <div class="gv5-shell">
      <!-- Top v5 Intelligence Lab Navigation -->
      <div class="gv5-nav-bar">
        <z-segment
          ariaLabel="Graph-Engine v5 Intelligence Lab Bereiche"
          [options]="labViewOptions"
          [value]="activeView()"
          (valueChange)="onViewChange($event)"
        />

        <div class="z-cluster">
          @if (selectedNodeFile(); as selFile) {
            <z-badge status="info" [dot]="true">
              Fokus: {{ shortPath(selFile) }}
            </z-badge>
          }
          @if (duplicateReport(); as dr) {
            <z-badge [status]="dr.duplicateCount > 0 ? 'warning' : 'success'">
              {{ formatInt(dr.duplicateCount) }} Clones
            </z-badge>
          }
          @if (gitDiffReport(); as gd) {
            <z-badge [status]="riskBadgeStatus(gd.riskLevel)" [dot]="true">
              Diff-Risiko: {{ riskLabel(gd.riskLevel) }}
            </z-badge>
          }
          @if (benchmarkReport(); as br) {
            <z-badge [status]="benchmarkGradeStatus(br.grade)" [dot]="true">
              Benchmark: Note {{ br.grade || '—' }}
            </z-badge>
          }
        </div>
      </div>

      <!-- ================================================================= -->
      <!-- VIEW 1: ÄHNLICHKEIT & CLONE-RADAR                                 -->
      <!-- ================================================================= -->
      @if (activeView() === 'similarity') {
        <div class="z-stack">
          <!-- Mode A: Similar Files for Target File -->
          <z-panel title="Semantische Datei-Ähnlichkeit" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              @if (similarityReport(); as rep) {
                <z-badge status="info">{{ formatInt(rep.durationMs) }} ms</z-badge>
                <z-badge [status]="(rep.matches ?? []).length > 0 ? 'success' : 'neutral'">
                  {{ formatInt((rep.matches ?? []).length) }} Treffer
                </z-badge>
              }
            </div>

            <div class="z-stack">
              <div class="gv5-query-bar--with-select">
                <z-field label="Zieldatei für Ähnlichkeitssuche">
                  <input
                    zInput
                    type="text"
                    name="similarTargetFile"
                    class="mono-sm"
                    placeholder="z. B. internal/codegraph/query.go"
                    [(ngModel)]="similarTargetInput"
                    (keydown.enter)="runSimilaritySearch()"
                  />
                </z-field>

                <z-field label="Max. Treffer">
                  <z-select>
                    <select
                      aria-label="Maximale Anzahl ähnlicher Dateien"
                      [ngModel]="similarLimit()"
                      (ngModelChange)="onSimilarLimitChange($event)"
                    >
                      @for (opt of similarLimitOptions; track opt) {
                        <option [ngValue]="opt">Top {{ opt }}</option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <div class="z-cluster">
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [loading]="loadingSimilar()"
                    (click)="runSimilaritySearch()"
                  >
                    <z-icon name="search" size="sm" />
                    Ähnliche Dateien finden
                  </button>
                  @if (selectedNodeFile(); as selFile) {
                    @if (selFile !== similarTargetInput.trim()) {
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        (click)="applySelectedNodeToSimilarity()"
                      >
                        Aus Auswahl übernehmen
                      </button>
                    }
                  }
                </div>
              </div>

              @if (similarityError(); as err) {
                <z-alert status="danger" title="Ähnlichkeitssuche fehlgeschlagen" icon="error">
                  {{ err }}
                </z-alert>
              }

              @if (similarityReport(); as rep) {
                <z-metrics>
                  <z-metric
                    label="Analysierte Dateien"
                    [value]="formatInt(rep.analyzedFiles)"
                    [sub]="'Ziel: ' + shortPath(rep.targetFile)"
                  />
                  <z-metric
                    label="Ähnliche Treffer"
                    [value]="formatInt((rep.matches ?? []).length)"
                    sub="Nach semantischer Shingle-Ähnlichkeit"
                  />
                  <z-metric
                    label="Höchste Ähnlichkeit"
                    [value]="formatInt(topSimilarityPct())"
                    unit="%"
                    [percent]="clampPercent(topSimilarityPct())"
                    sub="Top-Übereinstimmung im Workspace"
                  />
                  <z-metric
                    label="Analyse-Dauer"
                    [value]="formatInt(rep.durationMs)"
                    unit="ms"
                    sub="MinHash / Token-Shingling"
                  />
                </z-metrics>

                @if (rep.summary) {
                  <p class="body-sm gv5-muted-p">{{ rep.summary }}</p>
                }

                @if ((rep.matches ?? []).length === 0) {
                  <z-empty-state title="Keine semantisch ähnlichen Dateien gefunden">
                    Die gewählte Zieldatei besitzt ein eigenständiges Token-Profil ohne nennenswerte Überschneidungen.
                  </z-empty-state>
                } @else {
                  <div class="gv5-list">
                    @for (match of rep.matches ?? []; track match.file) {
                      <div
                        class="gv5-card"
                        [class.gv5-card--danger]="match.similarityPct >= 75"
                        [class.gv5-card--warning]="match.similarityPct >= 55 && match.similarityPct < 75"
                        [class.gv5-card--info]="match.similarityPct < 55"
                      >
                        <div class="gv5-row-head">
                          <div class="z-cluster">
                            <button
                              type="button"
                              class="gv5-link-btn mono-sm"
                              [title]="'Im Graph untersuchen: ' + match.file"
                              (click)="onSelectNode(match.file)"
                            >
                              <z-icon name="open_in_new" size="sm" />
                              {{ match.file }}
                            </button>
                            <z-badge [status]="similarityBadgeStatus(match.similarityPct)">
                              {{ formatInt(match.similarityPct) }} % Ähnlichkeit
                            </z-badge>
                            <z-badge status="neutral">{{ match.subsystem || '—' }}</z-badge>
                            @if (match.language) {
                              <z-badge status="neutral">{{ match.language }}</z-badge>
                            }
                            <z-badge status="info">{{ formatInt(match.sharedShingles) }} Shingles</z-badge>
                            <z-badge status="neutral">{{ formatInt(match.lineCount) }} Zeilen</z-badge>
                          </div>

                          <div class="z-cluster">
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              (click)="onSelectNode(match.file)"
                            >
                              <z-icon name="center_focus_strong" size="sm" />
                              Im Graph prüfen
                            </button>
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="pivotSimilarityTarget(match.file)"
                            >
                              Als Ziel
                            </button>
                          </div>
                        </div>

                        <div
                          class="gv5-meter"
                          role="progressbar"
                          [attr.aria-label]="'Ähnlichkeit mit ' + match.file + ': ' + clampPercent(match.similarityPct) + ' Prozent'"
                          [attr.aria-valuenow]="clampPercent(match.similarityPct)"
                          aria-valuemin="0"
                          aria-valuemax="100"
                        >
                          <div
                            class="gv5-meter__fill"
                            [class.gv5-meter__fill--high]="match.similarityPct >= 75"
                            [class.gv5-meter__fill--medium]="match.similarityPct >= 55 && match.similarityPct < 75"
                            [class.gv5-meter__fill--low]="match.similarityPct < 55"
                            [style.width.%]="clampPercent(match.similarityPct)"
                          ></div>
                        </div>

                        @if (match.reason) {
                          <p class="body-sm gv5-muted-p">{{ match.reason }}</p>
                        }

                        @if ((match.sharedTokens ?? []).length > 0) {
                          <div class="gv5-chip-list">
                            <span class="caption z-muted">Gemeinsame Tokens:</span>
                            @for (tok of (match.sharedTokens ?? []).slice(0, 14); track tok + $index) {
                              <span class="gv5-token-pill caption">{{ tok }}</span>
                            }
                            @if ((match.sharedTokens ?? []).length > 14) {
                              <span class="caption z-muted">
                                +{{ formatInt((match.sharedTokens ?? []).length - 14) }} weitere
                              </span>
                            }
                          </div>
                        }
                      </div>
                    }
                  </div>
                }
              } @else if (!loadingSimilar()) {
                <z-empty-state title="Bereit für semantische Ähnlichkeitssuche">
                  Wähle einen Knoten im Graph aus oder gib einen Dateipfad ein, um strukturell und lexikalisch verwandte Dateien aufzuspüren.
                </z-empty-state>
              }
            </div>
          </z-panel>

          <!-- Mode B: Duplicate & Clone Radar -->
          <z-panel title="Duplikat- & Clone-Radar (Workspace-Scan)" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              @if (duplicateReport(); as dr) {
                <z-badge status="info">{{ formatInt(dr.durationMs) }} ms</z-badge>
                <z-badge [status]="dr.duplicateCount > 0 ? 'warning' : 'success'">
                  {{ formatInt(dr.duplicateCount) }} Paare
                </z-badge>
              }
            </div>

            <div class="z-stack">
              <div class="gv5-query-bar">
                <z-field label="Mindest-Ähnlichkeit (Schwellenwert)">
                  <z-select>
                    <select
                      aria-label="Mindest-Ähnlichkeit für Clone-Radar"
                      [ngModel]="minSimilarity()"
                      (ngModelChange)="onMinSimilarityChange($event)"
                    >
                      @for (opt of duplicateThresholdOptions; track opt.value) {
                        <option [ngValue]="opt.value">{{ opt.label }}</option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="loadingDuplicates()"
                  (click)="runDuplicateScan()"
                >
                  <z-icon name="radar" size="sm" />
                  Duplikate / Clones scannen
                </button>
              </div>

              @if (duplicateError(); as err) {
                <z-alert status="danger" title="Clone-Scan fehlgeschlagen" icon="error">
                  {{ err }}
                </z-alert>
              }

              @if (duplicateReport(); as rep) {
                <z-metrics>
                  <z-metric
                    label="Erkannte Duplikat-Paare"
                    [value]="formatInt(rep.duplicateCount)"
                    [sub]="formatInt(highSeverityDuplicateCount()) + ' mit hoher Priorität'"
                  />
                  <z-metric
                    label="Analysierte Dateien"
                    [value]="formatInt(rep.analyzedFiles)"
                    sub="Paarweiser Shingle-Abgleich"
                  />
                  <z-metric
                    label="Schwellenwert"
                    [value]="formatInt(rep.minSimilarity * 100)"
                    unit="%"
                    [percent]="clampPercent(rep.minSimilarity * 100)"
                    sub="Minimale Jaccard-/Shingle-Übereinstimmung"
                  />
                  <z-metric
                    label="Scan-Dauer"
                    [value]="formatInt(rep.durationMs)"
                    unit="ms"
                    sub="Vollständiger Workspace-Durchlauf"
                  />
                </z-metrics>

                @if (rep.summary) {
                  <p class="body-sm gv5-muted-p">{{ rep.summary }}</p>
                }

                @if ((rep.pairs ?? []).length === 0) {
                  <z-empty-state title="Keine Near-Duplicates oberhalb des Schwellenwerts">
                    Bei mindestens {{ formatInt(rep.minSimilarity * 100) }} % Ähnlichkeit wurden keine Code-Clones gefunden. Senke optional den Schwellenwert für eine breitere Prüfung.
                  </z-empty-state>
                } @else {
                  <div class="gv5-list">
                    @for (pair of rep.pairs ?? []; track pair.fileA + '::' + pair.fileB) {
                      <div
                        class="gv5-card"
                        [class.gv5-card--danger]="pair.severity === 'high'"
                        [class.gv5-card--warning]="pair.severity === 'medium'"
                        [class.gv5-card--info]="pair.severity !== 'high' && pair.severity !== 'medium'"
                      >
                        <div class="gv5-row-head">
                          <div class="z-cluster">
                            <z-badge status="neutral">Nr. {{ $index + 1 }}</z-badge>
                            <z-badge [status]="riskBadgeStatus(pair.severity)" [dot]="true">
                              Priorität: {{ riskLabel(pair.severity) }}
                            </z-badge>
                            <z-badge [status]="similarityBadgeStatus(pair.similarityPct)">
                              {{ formatInt(pair.similarityPct) }} % Ähnlichkeit
                            </z-badge>
                            <z-badge status="info">
                              {{ formatInt(pair.sharedShingles) }} gemeinsame Shingles
                            </z-badge>
                          </div>
                        </div>

                        <div class="gv5-pair-grid">
                          <div class="gv5-file-box">
                            <div class="gv5-cell-stack">
                              <span class="caption z-muted">Datei A</span>
                              <button
                                type="button"
                                class="gv5-link-btn mono-sm"
                                [title]="'Im Graph untersuchen: ' + pair.fileA"
                                (click)="onSelectNode(pair.fileA)"
                              >
                                <z-icon name="open_in_new" size="sm" />
                                {{ pair.fileA }}
                              </button>
                            </div>
                            <z-badge status="neutral">{{ pair.subsystemA || '—' }}</z-badge>
                          </div>

                          <div class="gv5-file-box">
                            <div class="gv5-cell-stack">
                              <span class="caption z-muted">Datei B</span>
                              <button
                                type="button"
                                class="gv5-link-btn mono-sm"
                                [title]="'Im Graph untersuchen: ' + pair.fileB"
                                (click)="onSelectNode(pair.fileB)"
                              >
                                <z-icon name="open_in_new" size="sm" />
                                {{ pair.fileB }}
                              </button>
                            </div>
                            <z-badge status="neutral">{{ pair.subsystemB || '—' }}</z-badge>
                          </div>
                        </div>

                        @if ((pair.sharedTokens ?? []).length > 0) {
                          <div class="gv5-chip-list">
                            <span class="caption z-muted">Gemeinsame Tokens:</span>
                            @for (tok of (pair.sharedTokens ?? []).slice(0, 12); track tok + $index) {
                              <span class="gv5-token-pill caption">{{ tok }}</span>
                            }
                            @if ((pair.sharedTokens ?? []).length > 12) {
                              <span class="caption z-muted">
                                +{{ formatInt((pair.sharedTokens ?? []).length - 12) }} weitere
                              </span>
                            }
                          </div>
                        }

                        @if (pair.suggestion) {
                          <div class="gv5-suggestion-box">
                            <z-icon name="auto_fix_high" size="sm" />
                            <span class="body-sm">{{ pair.suggestion }}</span>
                          </div>
                        }
                      </div>
                    }
                  </div>
                }
              } @else if (!loadingDuplicates()) {
                <z-empty-state title="Clone-Radar bereit">
                  Starte den Scan, um Fast-Duplikate und kopierte Logik über alle Subsysteme hinweg mit konkreten Refactoring-Empfehlungen aufzudecken.
                </z-empty-state>
              }
            </div>
          </z-panel>
        </div>
      }

      <!-- ================================================================= -->
      <!-- VIEW 2: GIT-REF ARCHITEKTUR-DIFF                                  -->
      <!-- ================================================================= -->
      @if (activeView() === 'gitdiff') {
        <div class="z-stack">
          <z-panel title="Git-Ref Architektur-Diff" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              @if (gitDiffReport(); as rep) {
                <z-badge status="neutral">
                  {{ rep.baseCommit ? rep.baseCommit.slice(0, 7) : rep.baseRef }} → {{ rep.headCommit ? rep.headCommit.slice(0, 7) : (rep.headRef || 'HEAD') }}
                </z-badge>
                <z-badge [status]="riskBadgeStatus(rep.riskLevel)" [dot]="true">
                  Risiko: {{ riskLabel(rep.riskLevel) }} ({{ formatInt(rep.riskScore) }}/100)
                </z-badge>
              }
            </div>

            <div class="z-stack">
              <div class="gv5-query-bar">
                <z-field label="Basis-Git-Referenz (Base-Ref)">
                  <input
                    zInput
                    type="text"
                    name="gitDiffBaseRef"
                    class="mono-sm"
                    placeholder="HEAD~1"
                    [(ngModel)]="gitBaseRefInput"
                    (keydown.enter)="runGitArchDiff()"
                  />
                </z-field>

                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="loadingGitDiff()"
                  (click)="runGitArchDiff()"
                >
                  <z-icon name="difference" size="sm" />
                  Architektur-Diff berechnen
                </button>
              </div>

              <div class="gv5-preset-row">
                <span class="caption z-muted">Schnellauswahl:</span>
                @for (preset of gitRefPresets; track preset) {
                  <button
                    type="button"
                    class="gv5-preset-chip caption"
                    [class.gv5-preset-chip--active]="gitBaseRefInput.trim() === preset"
                    (click)="applyGitRefPreset(preset)"
                  >
                    {{ preset }}
                  </button>
                }
              </div>

              @if (gitDiffError(); as err) {
                <z-alert status="danger" title="Git-Architektur-Diff fehlgeschlagen" icon="error">
                  {{ err }}
                </z-alert>
              }

              @if (gitDiffReport(); as rep) {
                @if (rep.newCycles > 0) {
                  <z-alert status="warning" title="Neue Abhängigkeitszyklen eingeführt" icon="warning">
                    Zwischen {{ rep.baseRef }} und {{ rep.headRef || 'HEAD' }} wurden {{ formatInt(rep.newCycles) }} neue Zyklus-Beziehungen erkannt. Prüfe die Import-Änderungen unten.
                  </z-alert>
                }

                <z-metrics>
                  <z-metric
                    label="Geänderte Dateien"
                    [value]="formatInt(rep.changedFiles)"
                    [sub]="'+' + formatInt(rep.addedFiles) + ' A / ~' + formatInt(rep.modifiedFiles) + ' M / -' + formatInt(rep.deletedFiles) + ' D'"
                  />
                  <z-metric
                    label="Symbole (+/-)"
                    [value]="'+' + formatInt(rep.addedSymbols) + ' / -' + formatInt(rep.removedSymbols)"
                    [sub]="'Kanten: +' + formatInt(rep.addedEdges) + ' / -' + formatInt(rep.removedEdges)"
                  />
                  <z-metric
                    label="Komplexitäts-Delta"
                    [value]="formatSignedInt(rep.complexityDelta)"
                    [sub]="rep.complexityDelta > 0 ? 'Komplexität gestiegen' : (rep.complexityDelta < 0 ? 'Komplexität reduziert' : 'Unverändert')"
                  />
                  <z-metric
                    label="Neue / Gelöste Zyklen"
                    [value]="'+' + formatInt(rep.newCycles) + ' / -' + formatInt(rep.resolvedCycles)"
                    sub="Zyklische Modulabhängigkeiten"
                  />
                  <z-metric
                    label="Architektur-Risiko"
                    [value]="formatInt(rep.riskScore)"
                    unit="/ 100"
                    [percent]="clampPercent(rep.riskScore)"
                    [sub]="'Risikostufe: ' + riskLabel(rep.riskLevel)"
                  />
                </z-metrics>

                @if (rep.summary) {
                  <p class="body-sm gv5-muted-p">{{ rep.summary }}</p>
                }

                <!-- API Route Changes -->
                @if ((rep.newRoutes ?? []).length > 0 || (rep.removedRoutes ?? []).length > 0) {
                  <div class="gv5-route-grid">
                    <div class="gv5-sub-box">
                      <div class="gv5-row-head">
                        <span class="title-sm">Neue API-Routen</span>
                        <z-badge status="success">+{{ formatInt((rep.newRoutes ?? []).length) }}</z-badge>
                      </div>
                      @if ((rep.newRoutes ?? []).length === 0) {
                        <span class="caption z-muted">Keine neuen Routen</span>
                      } @else {
                        <div class="gv5-chip-list">
                          @for (route of rep.newRoutes ?? []; track route) {
                            <span class="gv5-token-pill gv5-token-pill--added caption">+ {{ route }}</span>
                          }
                        </div>
                      }
                    </div>

                    <div class="gv5-sub-box">
                      <div class="gv5-row-head">
                        <span class="title-sm">Entfernte API-Routen</span>
                        <z-badge [status]="(rep.removedRoutes ?? []).length > 0 ? 'danger' : 'neutral'">
                          -{{ formatInt((rep.removedRoutes ?? []).length) }}
                        </z-badge>
                      </div>
                      @if ((rep.removedRoutes ?? []).length === 0) {
                        <span class="caption z-muted">Keine entfernten Routen</span>
                      } @else {
                        <div class="gv5-chip-list">
                          @for (route of rep.removedRoutes ?? []; track route) {
                            <span class="gv5-token-pill gv5-token-pill--removed caption">- {{ route }}</span>
                          }
                        </div>
                      }
                    </div>
                  </div>
                }

                <!-- Per-File Architectural Delta Table -->
                @if ((rep.fileDeltas ?? []).length === 0) {
                  <z-empty-state title="Keine strukturellen Datei-Deltas gefunden">
                    Gegenüber {{ rep.baseRef }} wurden keine geänderten Code-Dateien im aktiven Scope erkannt.
                  </z-empty-state>
                } @else {
                  <z-table-container ariaLabel="Architektur-Deltas pro Datei">
                    <table zTable>
                      <thead>
                        <tr>
                          <th scope="col">Datei & Subsystem</th>
                          <th scope="col">Status</th>
                          <th scope="col">Komplexität</th>
                          <th scope="col">Symbole (+/-)</th>
                          <th scope="col">Imports (+/-)</th>
                          <th scope="col" zNum>PageRank</th>
                          <th scope="col">Aktion</th>
                        </tr>
                      </thead>
                      <tbody>
                        @for (delta of rep.fileDeltas ?? []; track delta.file) {
                          <tr
                            class="gv5-click-row"
                            tabindex="0"
                            (click)="onSelectNode(delta.file)"
                            (keydown.enter)="onSelectNode(delta.file)"
                            (keydown.space)="$event.preventDefault(); onSelectNode(delta.file)"
                          >
                            <td>
                              <div class="gv5-cell-stack">
                                <span class="mono-sm gv5-mono-break">{{ delta.file }}</span>
                                <span class="caption z-muted">{{ delta.subsystem || '—' }}</span>
                              </div>
                            </td>
                            <td>
                              <z-badge [status]="diffFileStatus(delta.status)">
                                {{ diffFileStatusLabel(delta.status) }}
                              </z-badge>
                            </td>
                            <td>
                              <div class="z-cluster">
                                <span class="mono-sm">
                                  {{ formatInt(delta.complexityBefore) }} → {{ formatInt(delta.complexityAfter) }}
                                </span>
                                <z-badge [status]="complexityDeltaStatus(delta.complexityDelta)">
                                  {{ formatSignedInt(delta.complexityDelta) }}
                                </z-badge>
                              </div>
                            </td>
                            <td>
                              <div class="gv5-chip-list">
                                @for (sym of (delta.addedSymbols ?? []).slice(0, 4); track 'a-' + sym + $index) {
                                  <span class="gv5-token-pill gv5-token-pill--added caption">+{{ sym }}</span>
                                }
                                @for (sym of (delta.removedSymbols ?? []).slice(0, 4); track 'r-' + sym + $index) {
                                  <span class="gv5-token-pill gv5-token-pill--removed caption">-{{ sym }}</span>
                                }
                                @if ((delta.addedSymbols ?? []).length > 4 || (delta.removedSymbols ?? []).length > 4) {
                                  <span class="caption z-muted">
                                    (+{{ formatInt((delta.addedSymbols ?? []).length) }} / -{{ formatInt((delta.removedSymbols ?? []).length) }})
                                  </span>
                                }
                                @if ((delta.addedSymbols ?? []).length === 0 && (delta.removedSymbols ?? []).length === 0) {
                                  <span class="caption z-muted">—</span>
                                }
                              </div>
                            </td>
                            <td>
                              <div class="gv5-chip-list">
                                @for (imp of (delta.addedImports ?? []).slice(0, 3); track 'ai-' + imp + $index) {
                                  <span class="gv5-token-pill gv5-token-pill--added caption">+{{ shortPath(imp) }}</span>
                                }
                                @for (imp of (delta.removedImports ?? []).slice(0, 3); track 'ri-' + imp + $index) {
                                  <span class="gv5-token-pill gv5-token-pill--removed caption">-{{ shortPath(imp) }}</span>
                                }
                                @if ((delta.addedImports ?? []).length > 3 || (delta.removedImports ?? []).length > 3) {
                                  <span class="caption z-muted">
                                    (+{{ formatInt((delta.addedImports ?? []).length) }} / -{{ formatInt((delta.removedImports ?? []).length) }})
                                  </span>
                                }
                                @if ((delta.addedImports ?? []).length === 0 && (delta.removedImports ?? []).length === 0) {
                                  <span class="caption z-muted">—</span>
                                }
                              </div>
                            </td>
                            <td zNum>{{ formatDecimal3(delta.pageRank) }}</td>
                            <td>
                              <button
                                zBtn="ghost"
                                size="sm"
                                type="button"
                                (click)="$event.stopPropagation(); onSelectNode(delta.file)"
                              >
                                <z-icon name="open_in_new" size="sm" />
                                Prüfen
                              </button>
                            </td>
                          </tr>
                        }
                      </tbody>
                    </table>
                  </z-table-container>
                }
              } @else if (!loadingGitDiff()) {
                <z-empty-state title="Git-Architektur-Diff bereit">
                  Vergleiche den aktuellen Workspace-Graph mit einer beliebigen Git-Referenz (z. B. HEAD~1, HEAD~5 oder main), um Symbol-, Komplexitäts-, Zyklus- und API-Routen-Änderungen zu bewerten.
                </z-empty-state>
              }
            </div>
          </z-panel>
        </div>
      }

      <!-- ================================================================= -->
      <!-- VIEW 3: SYMBOL-REFACTOR-VORSCHAU                                  -->
      <!-- ================================================================= -->
      @if (activeView() === 'refactor') {
        <div class="z-stack">
          <z-panel title="Symbol-Refactor-Vorschau (Dry-Run & Risikoanalyse)" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              @if (refactorPreview(); as rep) {
                <z-badge [status]="riskBadgeStatus(rep.riskLevel)" [dot]="true">
                  Risiko: {{ riskLabel(rep.riskLevel) }} ({{ formatInt(rep.riskScore) }}/100)
                </z-badge>
                @if (rep.nameConflict) {
                  <z-badge status="danger" [dot]="true">Namenskonflikt</z-badge>
                }
              }
            </div>

            <div class="z-stack">
              <div class="ops-form-row">
                <z-field label="Symbol">
                  <input
                    zInput
                    type="text"
                    name="refactorSymbol"
                    class="mono-sm"
                    placeholder="z. B. BuildCodeGraph"
                    [(ngModel)]="refactorSymbolInput"
                    (keydown.enter)="runRefactorPreview()"
                  />
                </z-field>

                <z-field label="Neuer Name (Dry-Run, optional)">
                  <input
                    zInput
                    type="text"
                    name="refactorNewName"
                    class="mono-sm"
                    placeholder="z. B. BuildWorkspaceGraph"
                    [(ngModel)]="refactorNewNameInput"
                    (keydown.enter)="runRefactorPreview()"
                  />
                </z-field>
              </div>

              @if (selectedNodeSymbols().length > 0) {
                <div class="gv5-chip-list">
                  <span class="caption z-muted">Symbole aus ausgewähltem Knoten:</span>
                  @for (sym of selectedNodeSymbols(); track sym) {
                    <button
                      type="button"
                      class="gv5-chip-btn mono-sm"
                      (click)="pickRefactorSymbol(sym)"
                    >
                      {{ sym }}
                    </button>
                  }
                </div>
              }

              <div class="z-cluster">
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="loadingRefactor()"
                  (click)="runRefactorPreview()"
                >
                  <z-icon name="find_replace" size="sm" />
                  Referenzen & Risiko prüfen
                </button>
                @if (refactorPreview()) {
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    (click)="clearRefactorPreview()"
                  >
                    Zurücksetzen
                  </button>
                }
              </div>

              @if (refactorError(); as err) {
                <z-alert status="danger" title="Refactor-Analyse fehlgeschlagen" icon="error">
                  {{ err }}
                </z-alert>
              }

              @if (refactorPreview(); as rep) {
                @if (rep.nameConflict) {
                  <z-alert status="danger" title="Namenskonflikt erkannt!" icon="warning">
                    {{ rep.conflictDetail || ('Der vorgeschlagene Name „' + (rep.newName || '') + '“ kollidiert mit einem bereits vorhandenen Symbol im selben Scope.') }}
                  </z-alert>
                }

                <z-metrics>
                  <z-metric
                    label="Referenzen gesamt"
                    [value]="formatInt(rep.totalReferences)"
                    [sub]="'Typ: ' + (rep.kind || 'symbol')"
                  />
                  <z-metric
                    label="Betroffene Dateien"
                    [value]="formatInt(rep.affectedFiles)"
                    [sub]="'Subsystem: ' + (rep.subsystem || '—')"
                  />
                  <z-metric
                    label="Betroffene Tests"
                    [value]="formatInt(rep.affectedTestFiles)"
                    [sub]="formatInt((rep.recommendedTests ?? []).length) + ' empfohlene Testläufe'"
                  />
                  <z-metric
                    label="Risiko-Score"
                    [value]="formatInt(rep.riskScore)"
                    unit="/ 100"
                    [percent]="clampPercent(rep.riskScore)"
                    [sub]="'Stufe: ' + riskLabel(rep.riskLevel)"
                  />
                </z-metrics>

                <!-- Definition Location Bar -->
                <div class="gv5-def-bar">
                  <div class="z-cluster">
                    <span class="caption z-muted">Definition:</span>
                    @if (rep.definedIn) {
                      <button
                        type="button"
                        class="gv5-link-btn mono-sm"
                        [title]="'Definition im Graph untersuchen: ' + rep.definedIn"
                        (click)="onSelectNode(rep.definedIn)"
                      >
                        <z-icon name="open_in_new" size="sm" />
                        {{ formatFileLine(rep.definedIn, rep.definedLine) }}
                      </button>
                    } @else {
                      <span class="mono-sm z-muted">Nicht eindeutig aufgelöst</span>
                    }
                    <z-badge status="info">{{ rep.kind || 'symbol' }}</z-badge>
                    <z-badge status="neutral">{{ rep.subsystem || '—' }}</z-badge>
                  </div>

                  <z-badge [status]="riskBadgeStatus(rep.riskLevel)" [dot]="true">
                    Risiko: {{ riskLabel(rep.riskLevel) }}
                  </z-badge>
                </div>

                @if (rep.summary) {
                  <p class="body-sm gv5-muted-p">{{ rep.summary }}</p>
                }

                <!-- Occurrences List with optional Dry-Run previewLine -->
                <div class="z-stack">
                  <div class="gv5-row-head">
                    <span class="title-sm">
                      Exakte Fundstellen ({{ formatInt((rep.occurrences ?? []).length) }})
                    </span>
                    @if (rep.newName) {
                      <z-badge status="success">
                        Dry-Run: {{ rep.symbol }} → {{ rep.newName }}
                      </z-badge>
                    }
                  </div>

                  @if ((rep.occurrences ?? []).length === 0) {
                    <z-empty-state title="Keine Fundstellen für dieses Symbol">
                      Im aktuellen Graph-Scope wurden keine Referenzen für „{{ rep.symbol }}“ gefunden.
                    </z-empty-state>
                  } @else {
                    <div class="gv5-list">
                      @for (occ of rep.occurrences ?? []; track occ.file + ':' + occ.line + ':' + occ.column + '-' + $index) {
                        <div
                          class="gv5-card"
                          [class.gv5-card--info]="occ.isDefinition"
                          [class.gv5-card--success]="!occ.isDefinition && occ.isTest"
                          [class.gv5-card--accent]="!occ.isDefinition && !occ.isTest"
                        >
                          <div class="gv5-row-head">
                            <div class="z-cluster">
                              <button
                                type="button"
                                class="gv5-link-btn mono-sm"
                                [title]="'Im Graph untersuchen: ' + occ.file"
                                (click)="onSelectNode(occ.file)"
                              >
                                <z-icon name="open_in_new" size="sm" />
                                {{ formatFileLineCol(occ.file, occ.line, occ.column) }}
                              </button>
                              @if (occ.isDefinition) {
                                <z-badge status="info">DEF</z-badge>
                              }
                              @if (occ.isTest) {
                                <z-badge status="success">TEST</z-badge>
                              }
                            </div>

                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="onSelectNode(occ.file)"
                            >
                              Im Graph
                            </button>
                          </div>

                          <div
                            class="gv5-snippet-grid"
                            [class.gv5-snippet-grid--split]="!!(rep.newName && occ.previewLine)"
                          >
                            <div class="gv5-code-strip" [class.gv5-code-strip--before]="!!(rep.newName && occ.previewLine)">
                              <span class="caption z-muted">
                                {{ rep.newName && occ.previewLine ? 'Original' : 'Quelltext-Zeile' }}
                              </span>
                              <pre class="gv5-code-line caption">{{ occ.snippet }}</pre>
                            </div>

                            @if (rep.newName && occ.previewLine) {
                              <div class="gv5-code-strip gv5-code-strip--after">
                                <span class="caption z-muted">Vorschau ({{ rep.newName }})</span>
                                <pre class="gv5-code-line caption">{{ occ.previewLine }}</pre>
                              </div>
                            }
                          </div>
                        </div>
                      }
                    </div>
                  }
                </div>

                <!-- Recommended Tests & Blast Radius Files -->
                <div class="ops-grid-equal">
                  <div class="gv5-sub-box">
                    <div class="gv5-row-head">
                      <span class="title-sm">Empfohlene Tests</span>
                      <z-badge status="success">{{ formatInt((rep.recommendedTests ?? []).length) }}</z-badge>
                    </div>
                    @if ((rep.recommendedTests ?? []).length === 0) {
                      <span class="caption z-muted">Keine spezifischen Test-Dateien im direkten Radius gefunden.</span>
                    } @else {
                      <div class="gv5-chip-list">
                        @for (testFile of rep.recommendedTests ?? []; track testFile) {
                          <button
                            type="button"
                            class="gv5-chip-btn mono-sm"
                            [title]="'Im Graph untersuchen: ' + testFile"
                            (click)="onSelectNode(testFile)"
                          >
                            <z-icon name="open_in_new" size="sm" />
                            {{ testFile }}
                          </button>
                        }
                      </div>
                    }
                  </div>

                  <div class="gv5-sub-box">
                    <div class="gv5-row-head">
                      <span class="title-sm">Blast-Radius-Dateien</span>
                      <z-badge status="warning">{{ formatInt((rep.blastRadiusFiles ?? []).length) }}</z-badge>
                    </div>
                    @if ((rep.blastRadiusFiles ?? []).length === 0) {
                      <span class="caption z-muted">Keine zusätzlichen indirekt betroffenen Dateien ermittelt.</span>
                    } @else {
                      <div class="gv5-chip-list">
                        @for (file of rep.blastRadiusFiles ?? []; track file) {
                          <button
                            type="button"
                            class="gv5-chip-btn mono-sm"
                            [title]="'Im Graph untersuchen: ' + file"
                            (click)="onSelectNode(file)"
                          >
                            <z-icon name="open_in_new" size="sm" />
                            {{ file }}
                          </button>
                        }
                      </div>
                    }
                  </div>
                </div>
              } @else if (!loadingRefactor()) {
                <z-empty-state title="Symbol-Refactor-Vorschau bereit">
                  Gib ein Symbol ein (optional mit neuem Namen für den Dry-Run), um alle Fundstellen, Namenskonflikte, betroffene Tests und den Blast-Radius vorab zu prüfen.
                </z-empty-state>
              }
            </div>
          </z-panel>
        </div>
      }

      <!-- ================================================================= -->
      <!-- VIEW 4: AGENT BRIEF, MEMORY AUTO-LEARNING & PERFORMANCE BENCHMARK -->
      <!-- ================================================================= -->
      @if (activeView() === 'bench') {
        <div class="z-stack">
          <!-- Panel 0: Autonomous Agent Brief (Zero-LLM) -->
          <z-panel title="Autonomous Agent Brief (Zero-LLM Architektur-Briefing)" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              <z-badge status="info">0 LLM-Calls</z-badge>
              @if (agentBrief(); as br) {
                <z-badge status="neutral">~{{ formatInt(br.estimatedTokens) }} Tokens</z-badge>
                <z-badge [status]="benchmarkGradeStatus(br.healthGrade)" [dot]="true">
                  Health {{ br.healthGrade }} ({{ formatInt(br.healthScore) }}/100)
                </z-badge>
              }
            </div>

            <div class="z-stack">
              <div class="gv5-row-head">
                <p class="body-sm gv5-muted-p">
                  Verdichtet den kompletten Code Knowledge Graph deterministisch in ein kompaktes Markdown-Briefing für sofortiges AI-Agent-Onboarding.
                </p>

                <div class="z-cluster">
                  <z-select size="sm">
                    <select
                      aria-label="Token-Budget für Agent Brief"
                      [ngModel]="briefMaxTokens()"
                      (ngModelChange)="onBriefMaxTokensChange($event)"
                    >
                      @for (tok of briefTokenOptions; track tok) {
                        <option [ngValue]="tok">{{ tok }} Tokens</option>
                      }
                    </select>
                  </z-select>

                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="loadingBrief()"
                    (click)="loadAgentBrief(false)"
                  >
                    <z-icon name="refresh" size="sm" />
                    Briefing laden
                  </button>

                  @if (agentBrief(); as br) {
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      (click)="copyText(br.briefMarkdown, 'Agent-Brief Markdown')"
                    >
                      <z-icon name="content_copy" size="sm" />
                      Kopieren
                    </button>
                  }

                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [loading]="writingBrief()"
                    (click)="loadAgentBrief(true)"
                  >
                    <z-icon name="save" size="sm" />
                    In .zenit-graph/agent-brief.md schreiben
                  </button>
                </div>
              </div>

              @if (briefError(); as bErr) {
                <z-alert status="danger" title="Agent-Brief konnte nicht erzeugt werden" icon="error">
                  {{ bErr }}
                </z-alert>
              }

              @if (agentBrief(); as br) {
                <z-metrics>
                  <z-metric
                    label="Tokens"
                    [value]="formatInt(br.estimatedTokens)"
                    [sub]="formatInt(br.totalFiles) + ' Dateien · ' + formatInt(br.totalNodes) + ' Knoten'"
                  />
                  <z-metric
                    label="Health-Score"
                    [value]="formatInt(br.healthScore)"
                    unit="/100"
                    [percent]="clampPercent(br.healthScore)"
                    [sub]="'Note ' + (br.healthGrade || '—') + ' · Zyklen: ' + formatInt(br.cycleCount)"
                  />
                  <z-metric
                    label="Modularität Q"
                    [value]="formatDecimal2(br.modularity)"
                    sub="Community-Struktur"
                  />
                  <z-metric
                    label="Contract-Coverage"
                    [value]="formatInt(br.contractCoverage)"
                    unit="%"
                    [percent]="clampPercent(br.contractCoverage)"
                    sub="Frontend ↔ Backend APIs"
                  />
                </z-metrics>

                @if (br.writtenPath) {
                  <z-alert status="success" title="Agent-Brief erfolgreich gespeichert" icon="check_circle">
                    Gespeichert unter <span class="z-mono">{{ br.writtenPath }}</span>
                  </z-alert>
                }

                @if ((br.activeWarnings ?? []).length > 0) {
                  <div class="gv5-chip-list">
                    <span class="caption z-muted">Aktive Hinweise:</span>
                    @for (warn of br.activeWarnings ?? []; track warn) {
                      <z-badge status="warning">{{ warn }}</z-badge>
                    }
                  </div>
                }

                <pre class="ops-code-box mono-sm" style="white-space: pre-wrap;">{{ br.briefMarkdown }}</pre>
              } @else if (!loadingBrief()) {
                <z-empty-state title="Zero-LLM Agent-Brief bereit">
                  Klicke auf „Briefing laden“ oder direkt auf „In .zenit-graph/agent-brief.md schreiben“, um eine kompakte Architektur-Übersicht für KI-Agenten zu generieren.
                </z-empty-state>
              }
            </div>
          </z-panel>

          <!-- Panel 1: Autonomous Graph-to-Memory Sync -->
          <z-panel title="Autonomes Graph-to-Memory Sync" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              @if (memorySyncReport(); as rep) {
                <z-badge status="success">+{{ formatInt(rep.created) }} erstellt</z-badge>
                <z-badge status="info">{{ formatInt(rep.updated) }} aktualisiert</z-badge>
                <z-badge status="neutral">{{ formatInt(rep.unchanged) }} unverändert</z-badge>
              }
            </div>

            <div class="z-stack">
              <div class="gv5-row-head">
                <p class="body-sm gv5-muted-p">
                  Überträgt Architektur-Erkenntnisse (Subsysteme, Hotspots, Zyklen, API-Contracts und Health-Fakten) automatisch in das Langzeitgedächtnis (LTM) des Workspaces.
                </p>

                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="syncingMemory()"
                  (click)="runMemorySync()"
                >
                  <z-icon name="psychology" size="sm" />
                  Graph-Wissen in Langzeitgedächtnis synchronisieren
                </button>
              </div>

              @if (memorySyncError(); as err) {
                <z-alert status="danger" title="Memory-Synchronisation fehlgeschlagen" icon="error">
                  {{ err }}
                </z-alert>
              }

              @if (memorySyncReport(); as rep) {
                <z-metrics>
                  <z-metric
                    label="Neu erstellt"
                    [value]="formatInt(rep.created)"
                    sub="Neue Architektur-LTM-Einträge"
                  />
                  <z-metric
                    label="Aktualisiert"
                    [value]="formatInt(rep.updated)"
                    sub="Bestehende Einträge aufgefrischt"
                  />
                  <z-metric
                    label="Unverändert"
                    [value]="formatInt(rep.unchanged)"
                    sub="Bereits auf aktuellem Stand"
                  />
                  <z-metric
                    label="Synchronisierte Einträge"
                    [value]="formatInt((rep.items ?? []).length)"
                    [sub]="'Stand: ' + formatTimestamp(rep.syncedAt)"
                  />
                </z-metrics>

                @if (rep.summary) {
                  <p class="body-sm gv5-muted-p">{{ rep.summary }}</p>
                }

                @if ((rep.items ?? []).length === 0) {
                  <z-empty-state title="Keine LTM-Einträge zurückgegeben">
                    Es wurden keine neuen oder aktualisierten Architektur-Einträge gemeldet.
                  </z-empty-state>
                } @else {
                  <z-table-container ariaLabel="Synchronisierte Langzeitgedächtnis-Einträge">
                    <table zTable>
                      <thead>
                        <tr>
                          <th scope="col">Typ</th>
                          <th scope="col">Titel</th>
                          <th scope="col">Aktion</th>
                          <th scope="col">Tags</th>
                        </tr>
                      </thead>
                      <tbody>
                        @for (item of rep.items ?? []; track item.type + '::' + item.title + '-' + $index) {
                          <tr>
                            <td>
                              <z-badge status="info">{{ item.type || 'fact' }}</z-badge>
                            </td>
                            <td>
                              <span class="body-sm">{{ item.title }}</span>
                            </td>
                            <td>
                              <z-badge [status]="memoryActionStatus(item.action)">
                                {{ memoryActionLabel(item.action) }}
                              </z-badge>
                            </td>
                            <td>
                              <div class="gv5-chip-list">
                                @for (tag of item.tags ?? []; track tag + $index) {
                                  <span class="gv5-token-pill caption">{{ tag }}</span>
                                }
                              </div>
                            </td>
                          </tr>
                        }
                      </tbody>
                    </table>
                  </z-table-container>
                }
              } @else if (!syncingMemory()) {
                <z-empty-state title="Noch keine Graph-to-Memory Synchronisation gestartet">
                  Starte die Synchronisation, um das aktuelle Code-Graph-Wissen persistent im Workspace-Langzeitgedächtnis abzulegen.
                </z-empty-state>
              }
            </div>
          </z-panel>

          <!-- Panel 2: Live Graph-Engine Performance Benchmark -->
          <z-panel title="Live Graph-Engine Performance Benchmark" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              @if (benchmarkReport(); as rep) {
                <z-badge [status]="benchmarkGradeStatus(rep.grade)" [dot]="true">
                  Performance-Note {{ rep.grade || '—' }}
                </z-badge>
                <z-badge status="neutral">{{ formatTimestamp(rep.measuredAt) }}</z-badge>
              }
            </div>

            <div class="z-stack">
              <div class="gv5-row-head">
                <p class="body-sm gv5-muted-p">
                  Misst Cold- vs. Warm-Cache-Build, Cache-Speedup, Mikrosekunden-Latenzen aller Engine-Operatoren (Index, BM25, GQL, Impact-BFS, Context-Pack) sowie den Speicherverbrauch live auf diesem Workspace.
                </p>

                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="runningBenchmark()"
                  (click)="runBenchmark()"
                >
                  <z-icon name="speed" size="sm" />
                  Live-Benchmark starten
                </button>
              </div>

              @if (benchmarkError(); as err) {
                <z-alert status="danger" title="Benchmark fehlgeschlagen" icon="error">
                  {{ err }}
                </z-alert>
              }

              @if (benchmarkReport(); as rep) {
                <z-metrics>
                  <z-metric
                    label="Performance-Note"
                    [value]="rep.grade || '—'"
                    [sub]="formatInt(rep.totalFiles) + ' Dateien · ' + formatInt(rep.totalNodes) + ' Knoten · ' + formatInt(rep.totalEdges) + ' Kanten'"
                  />
                  <z-metric
                    label="Cold Build"
                    [value]="formatDecimal1(rep.coldBuildMs)"
                    unit="ms"
                    sub="Vollständiger Kaltstart-Aufbau"
                  />
                  <z-metric
                    label="Warm Cache Build"
                    [value]="formatDecimal1(rep.warmBuildMs)"
                    unit="ms"
                    [sub]="'Speedup: ' + formatDecimal1(rep.speedupFactor) + 'x'"
                  />
                  <z-metric
                    label="Cache-Trefferquote"
                    [value]="formatDecimal1(normalizeCacheHitRate(rep.cacheHitRate))"
                    unit="%"
                    [percent]="clampPercent(normalizeCacheHitRate(rep.cacheHitRate))"
                    sub="Inkrementeller AST-Cache"
                  />
                  <z-metric
                    label="Memory Alloc"
                    [value]="formatInt(rep.memoryAllocKB)"
                    unit="KB"
                    [sub]="'Similarity-Scan: ' + formatDecimal1(rep.similarityMs) + ' ms'"
                  />
                </z-metrics>

                <!-- Sub-millisecond µs Latency Cards -->
                <div class="z-stack">
                  <span class="title-sm">Sub-Millisekunden Operator-Latenzen (µs)</span>
                  <div class="gv5-latency-grid">
                    <div class="gv5-latency-card">
                      <div class="gv5-row-head">
                        <span class="caption z-muted">Index</span>
                        <z-badge [status]="latencyUsStatus(rep.indexBuildUs)">
                          {{ latencyUsLabel(rep.indexBuildUs) }}
                        </z-badge>
                      </div>
                      <span class="gv5-latency-value">{{ formatInt(rep.indexBuildUs) }} µs</span>
                      <span class="caption z-muted">{{ formatUsAsMs(rep.indexBuildUs) }} · In-Memory-Index</span>
                    </div>

                    <div class="gv5-latency-card">
                      <div class="gv5-row-head">
                        <span class="caption z-muted">BM25</span>
                        <z-badge [status]="latencyUsStatus(rep.bm25SearchUs)">
                          {{ latencyUsLabel(rep.bm25SearchUs) }}
                        </z-badge>
                      </div>
                      <span class="gv5-latency-value">{{ formatInt(rep.bm25SearchUs) }} µs</span>
                      <span class="caption z-muted">{{ formatUsAsMs(rep.bm25SearchUs) }} · Volltext-Ranking</span>
                    </div>

                    <div class="gv5-latency-card">
                      <div class="gv5-row-head">
                        <span class="caption z-muted">GQL</span>
                        <z-badge [status]="latencyUsStatus(rep.gqlQueryUs)">
                          {{ latencyUsLabel(rep.gqlQueryUs) }}
                        </z-badge>
                      </div>
                      <span class="gv5-latency-value">{{ formatInt(rep.gqlQueryUs) }} µs</span>
                      <span class="caption z-muted">{{ formatUsAsMs(rep.gqlQueryUs) }} · Graph Query Engine</span>
                    </div>

                    <div class="gv5-latency-card">
                      <div class="gv5-row-head">
                        <span class="caption z-muted">Impact BFS</span>
                        <z-badge [status]="latencyUsStatus(rep.impactBFSUs)">
                          {{ latencyUsLabel(rep.impactBFSUs) }}
                        </z-badge>
                      </div>
                      <span class="gv5-latency-value">{{ formatInt(rep.impactBFSUs) }} µs</span>
                      <span class="caption z-muted">{{ formatUsAsMs(rep.impactBFSUs) }} · Blast-Radius-Traversal</span>
                    </div>

                    <div class="gv5-latency-card">
                      <div class="gv5-row-head">
                        <span class="caption z-muted">Context Pack</span>
                        <z-badge [status]="latencyUsStatus(rep.contextPackUs)">
                          {{ latencyUsLabel(rep.contextPackUs) }}
                        </z-badge>
                      </div>
                      <span class="gv5-latency-value">{{ formatInt(rep.contextPackUs) }} µs</span>
                      <span class="caption z-muted">{{ formatUsAsMs(rep.contextPackUs) }} · KI-Kontext-Bündelung</span>
                    </div>
                  </div>
                </div>

                @if (rep.summary) {
                  <p class="body-sm gv5-muted-p">{{ rep.summary }}</p>
                }
              } @else if (!runningBenchmark()) {
                <z-empty-state title="Live-Benchmark bereit">
                  Führe den Live-Benchmark aus, um Cold/Warm-Build-Zeiten, Cache-Speedup, Sub-Millisekunden-Latenzen und die Performance-Note (S/A/B/C) zu ermitteln.
                </z-empty-state>
              }
            </div>
          </z-panel>
        </div>
      }
    </div>
  `,
})
export class GraphV5LabComponent {
  private readonly api = inject(ApiService);
  private readonly intelApi = inject(GraphIntelApiService);
  private readonly toast = inject(ZToast);

  private readonly intFmt = new Intl.NumberFormat('de-DE', { maximumFractionDigits: 0 });
  private readonly dec1Fmt = new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 1,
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

  // --- Component Contract ---
  readonly workspaceId = input.required<string>();
  readonly layer = input<string>('');
  readonly selectedNode = input<GraphNode | null>(null);
  readonly nodeSelected = output<string>();

  // --- Navigation ---
  readonly labViewOptions = LAB_VIEW_OPTIONS;
  readonly duplicateThresholdOptions = DUPLICATE_THRESHOLD_OPTIONS;
  readonly similarLimitOptions = SIMILAR_LIMIT_OPTIONS;
  readonly gitRefPresets = GIT_REF_PRESETS;
  readonly briefTokenOptions = BRIEF_TOKEN_OPTIONS;
  readonly activeView = signal<LabSubView>('similarity');

  // --- Section 1: Similarity & Clone Radar ---
  similarTargetInput = '';
  readonly similarLimit = signal(10);
  readonly loadingSimilar = signal(false);
  readonly similarityError = signal('');
  readonly similarityReport = signal<SimilarityReport | null>(null);

  readonly minSimilarity = signal(0.55);
  readonly loadingDuplicates = signal(false);
  readonly duplicateError = signal('');
  readonly duplicateReport = signal<DuplicateReport | null>(null);

  // --- Section 2: Git-Ref Arch Diff ---
  gitBaseRefInput = 'HEAD~1';
  readonly loadingGitDiff = signal(false);
  readonly gitDiffError = signal('');
  readonly gitDiffReport = signal<GitArchDiffReport | null>(null);

  // --- Section 3: Symbol Refactor Preview ---
  refactorSymbolInput = '';
  refactorNewNameInput = '';
  readonly loadingRefactor = signal(false);
  readonly refactorError = signal('');
  readonly refactorPreview = signal<SymbolRefactorPreview | null>(null);

  // --- Section 4: Autonomous Agent Brief, Memory Auto-Learning & Benchmark ---
  readonly briefMaxTokens = signal(800);
  readonly loadingBrief = signal(false);
  readonly writingBrief = signal(false);
  readonly briefError = signal('');
  readonly agentBrief = signal<AgentBriefResponse | null>(null);

  readonly syncingMemory = signal(false);
  readonly memorySyncError = signal('');
  readonly memorySyncReport = signal<MemorySyncReport | null>(null);

  readonly runningBenchmark = signal(false);
  readonly benchmarkError = signal('');
  readonly benchmarkReport = signal<GraphBenchmarkReport | null>(null);

  // --- Sequence Guards ---
  private similarSeq = 0;
  private duplicateSeq = 0;
  private gitDiffSeq = 0;
  private refactorSeq = 0;
  private briefSeq = 0;
  private memorySyncSeq = 0;
  private benchmarkSeq = 0;
  private lastContextKey = '';
  private lastSelectedNodeId = '';

  // --- Derived State ---
  readonly selectedNodeFile = computed<string>(() => {
    const node = this.selectedNode();
    if (!node) return '';
    if (node.file && node.file.trim()) return node.file.trim();
    if (node.kind === 'file' || node.kind === 'doc') return node.id.trim();
    return '';
  });

  readonly selectedNodeSymbols = computed<string[]>(() => {
    const node = this.selectedNode();
    if (!node) return [];
    const seen = new Set<string>();
    const out: string[] = [];
    const push = (val?: string) => {
      const cleaned = (val ?? '').trim();
      if (cleaned && !seen.has(cleaned)) {
        seen.add(cleaned);
        out.push(cleaned);
      }
    };
    if (node.kind === 'symbol') {
      push(node.label || node.id);
    }
    for (const s of node.symbols ?? []) {
      push(s);
    }
    for (const def of node.symbolDefs ?? []) {
      push(def.name);
    }
    return out.slice(0, 12);
  });

  readonly topSimilarityPct = computed<number>(() => {
    const matches = this.similarityReport()?.matches ?? [];
    if (matches.length === 0) return 0;
    return matches.reduce((max, item) => Math.max(max, item.similarityPct || 0), 0);
  });

  readonly highSeverityDuplicateCount = computed<number>(() => {
    const pairs = this.duplicateReport()?.pairs ?? [];
    return pairs.filter((p) => p.severity === 'high').length;
  });

  constructor() {
    // Reset stale v5 reports when workspace or layer context changes
    effect(() => {
      const wsId = this.workspaceId();
      const layer = this.layer();
      untracked(() => {
        const ctxKey = `${wsId}::${layer}`;
        if (ctxKey === this.lastContextKey) return;
        this.lastContextKey = ctxKey;
        // Invalidate requests still in flight for the previous workspace/layer.
        this.similarSeq++;
        this.duplicateSeq++;
        this.gitDiffSeq++;
        this.refactorSeq++;
        this.briefSeq++;
        this.memorySyncSeq++;
        this.benchmarkSeq++;
        this.loadingSimilar.set(false);
        this.loadingDuplicates.set(false);
        this.loadingGitDiff.set(false);
        this.loadingRefactor.set(false);
        this.loadingBrief.set(false);
        this.writingBrief.set(false);
        this.syncingMemory.set(false);
        this.runningBenchmark.set(false);
        this.similarityReport.set(null);
        this.similarityError.set('');
        this.duplicateReport.set(null);
        this.duplicateError.set('');
        this.gitDiffReport.set(null);
        this.gitDiffError.set('');
        this.refactorPreview.set(null);
        this.refactorError.set('');
        this.agentBrief.set(null);
        this.briefError.set('');
        this.memorySyncReport.set(null);
        this.memorySyncError.set('');
        this.benchmarkReport.set(null);
        this.benchmarkError.set('');
      });
    });

    // Auto-fill target file and first symbol from selectedNode()
    effect(() => {
      const node = this.selectedNode();
      const fileCandidate = this.selectedNodeFile();
      const symbolCandidate = this.selectedNodeSymbols()[0] ?? '';

      untracked(() => {
        const nodeId = node?.id ?? '';
        if (!node || nodeId === this.lastSelectedNodeId) return;
        this.lastSelectedNodeId = nodeId;

        if (fileCandidate) {
          this.similarTargetInput = fileCandidate;
        }
        if (symbolCandidate) {
          this.refactorSymbolInput = symbolCandidate;
        }
      });
    });
  }

  // --- Navigation ---

  onViewChange(value: string): void {
    if (
      value === 'similarity' ||
      value === 'gitdiff' ||
      value === 'refactor' ||
      value === 'bench'
    ) {
      this.activeView.set(value);
    }
  }

  onSelectNode(target: string): void {
    const cleaned = target.trim();
    if (!cleaned) return;
    this.nodeSelected.emit(cleaned);
  }

  // --- Section 1: Similarity & Clone Radar ---

  onSimilarLimitChange(value: number | string): void {
    const n = Number(value);
    if (Number.isFinite(n) && n > 0) {
      this.similarLimit.set(n);
    }
  }

  applySelectedNodeToSimilarity(): void {
    const file = this.selectedNodeFile();
    if (file) {
      this.similarTargetInput = file;
    }
  }

  pivotSimilarityTarget(file: string): void {
    this.similarTargetInput = file;
    void this.runSimilaritySearch();
  }

  async runSimilaritySearch(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const target = this.similarTargetInput.trim() || this.selectedNodeFile();
    if (!target) {
      this.similarityError.set(
        'Bitte gib eine Zieldatei an oder wähle einen Datei-Knoten im Graph aus.',
      );
      return;
    }
    this.similarTargetInput = target;

    const seq = ++this.similarSeq;
    this.loadingSimilar.set(true);
    this.similarityError.set('');
    try {
      const rep = await this.api.findSimilarGraphFiles(
        wsId,
        target,
        this.similarLimit(),
        this.layer(),
      );
      if (seq !== this.similarSeq) return;
      this.similarityReport.set(rep);
      this.toast.success(
        `Ähnlichkeitssuche abgeschlossen: ${this.formatInt((rep.matches ?? []).length)} Treffer (${this.formatInt(rep.durationMs)} ms)`,
      );
    } catch (err: unknown) {
      if (seq !== this.similarSeq) return;
      const msg = this.extractError(err, 'Ähnliche Dateien konnten nicht ermittelt werden.');
      this.similarityError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.similarSeq) {
        this.loadingSimilar.set(false);
      }
    }
  }

  onMinSimilarityChange(value: number | string): void {
    const n = Number(value);
    if (Number.isFinite(n) && n > 0 && n <= 1) {
      this.minSimilarity.set(n);
    }
  }

  async runDuplicateScan(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const seq = ++this.duplicateSeq;
    this.loadingDuplicates.set(true);
    this.duplicateError.set('');
    try {
      const rep = await this.api.detectGraphDuplicates(
        wsId,
        this.minSimilarity(),
        25,
        this.layer(),
      );
      if (seq !== this.duplicateSeq) return;
      this.duplicateReport.set(rep);
      this.toast.success(
        `Clone-Radar abgeschlossen: ${this.formatInt(rep.duplicateCount)} Paare in ${this.formatInt(rep.durationMs)} ms`,
      );
    } catch (err: unknown) {
      if (seq !== this.duplicateSeq) return;
      const msg = this.extractError(err, 'Duplikat-Scan konnte nicht durchgeführt werden.');
      this.duplicateError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.duplicateSeq) {
        this.loadingDuplicates.set(false);
      }
    }
  }

  // --- Section 2: Git-Ref Architectural Diff ---

  applyGitRefPreset(ref: string): void {
    this.gitBaseRefInput = ref;
    void this.runGitArchDiff(ref);
  }

  async runGitArchDiff(baseOverride?: string): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const baseRef = (baseOverride ?? this.gitBaseRefInput).trim() || 'HEAD~1';
    this.gitBaseRefInput = baseRef;

    const seq = ++this.gitDiffSeq;
    this.loadingGitDiff.set(true);
    this.gitDiffError.set('');
    try {
      const rep = await this.api.getGraphGitArchDiff(wsId, baseRef, this.layer());
      if (seq !== this.gitDiffSeq) return;
      this.gitDiffReport.set(rep);
      this.toast.success(
        `Architektur-Diff (${baseRef}): ${this.formatInt(rep.changedFiles)} Dateien · Risiko ${this.riskLabel(rep.riskLevel)}`,
      );
    } catch (err: unknown) {
      if (seq !== this.gitDiffSeq) return;
      const msg = this.extractError(
        err,
        `Git-Architektur-Diff gegen ${baseRef} konnte nicht berechnet werden.`,
      );
      this.gitDiffError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.gitDiffSeq) {
        this.loadingGitDiff.set(false);
      }
    }
  }

  // --- Section 3: Symbol Refactor Preview ---

  pickRefactorSymbol(sym: string): void {
    this.refactorSymbolInput = sym;
  }

  clearRefactorPreview(): void {
    this.refactorPreview.set(null);
    this.refactorError.set('');
  }

  async runRefactorPreview(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const symbol = this.refactorSymbolInput.trim();
    if (!symbol) {
      this.refactorError.set(
        'Bitte gib einen Symbol-Namen ein oder wähle ein Symbol aus dem aktiven Knoten.',
      );
      return;
    }

    const newName = this.refactorNewNameInput.trim();
    const seq = ++this.refactorSeq;
    this.loadingRefactor.set(true);
    this.refactorError.set('');
    try {
      const rep = await this.api.previewGraphSymbolRefactor(wsId, {
        symbol,
        newName: newName || undefined,
        layer: this.layer() || undefined,
      });
      if (seq !== this.refactorSeq) return;
      this.refactorPreview.set(rep);
      if (rep.nameConflict) {
        this.toast.error(
          `Namenskonflikt erkannt beim Umbenennen von ${rep.symbol} → ${rep.newName || newName}`,
        );
      } else {
        this.toast.success(
          `Refactor-Vorschau: ${this.formatInt(rep.totalReferences)} Referenzen in ${this.formatInt(rep.affectedFiles)} Dateien`,
        );
      }
    } catch (err: unknown) {
      if (seq !== this.refactorSeq) return;
      const msg = this.extractError(
        err,
        'Symbol-Refactor-Vorschau konnte nicht berechnet werden.',
      );
      this.refactorError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.refactorSeq) {
        this.loadingRefactor.set(false);
      }
    }
  }

  // --- Section 4: Autonomous Agent Brief, Memory Auto-Learning & Benchmark ---

  onBriefMaxTokensChange(value: number | string): void {
    const n = Number(value);
    if (Number.isFinite(n) && n >= 250) {
      this.briefMaxTokens.set(n);
    }
  }

  async loadAgentBrief(write = false): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const seq = ++this.briefSeq;
    if (write) {
      this.writingBrief.set(true);
    } else {
      this.loadingBrief.set(true);
    }
    this.briefError.set('');
    try {
      const rep = await this.intelApi.getAgentBrief(wsId, {
        layer: this.layer() || undefined,
        maxTokens: this.briefMaxTokens(),
        write,
      });
      if (seq !== this.briefSeq) return;
      this.agentBrief.set(rep);
      if (write) {
        this.toast.success(
          rep.writtenPath
            ? `Agent-Brief geschrieben: ${rep.writtenPath}`
            : 'Agent-Brief in .zenit-graph/agent-brief.md gespeichert',
        );
      } else {
        this.toast.success(
          `Agent-Brief geladen (~${this.formatInt(rep.estimatedTokens)} Tokens · Health ${rep.healthGrade})`,
        );
      }
    } catch (err: unknown) {
      if (seq !== this.briefSeq) return;
      const msg = this.extractError(err, 'Agent-Brief konnte nicht geladen werden.');
      this.briefError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.briefSeq) {
        this.loadingBrief.set(false);
        this.writingBrief.set(false);
      }
    }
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

  async runMemorySync(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const seq = ++this.memorySyncSeq;
    this.syncingMemory.set(true);
    this.memorySyncError.set('');
    try {
      const rep = await this.api.syncGraphToMemory(wsId, {
        layer: this.layer() || undefined,
      });
      if (seq !== this.memorySyncSeq) return;
      this.memorySyncReport.set(rep);
      this.toast.success(
        `Memory-Sync abgeschlossen: +${this.formatInt(rep.created)} neu, ${this.formatInt(rep.updated)} aktualisiert`,
      );
    } catch (err: unknown) {
      if (seq !== this.memorySyncSeq) return;
      const msg = this.extractError(
        err,
        'Graph-Wissen konnte nicht mit dem Langzeitgedächtnis synchronisiert werden.',
      );
      this.memorySyncError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.memorySyncSeq) {
        this.syncingMemory.set(false);
      }
    }
  }

  async runBenchmark(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const seq = ++this.benchmarkSeq;
    this.runningBenchmark.set(true);
    this.benchmarkError.set('');
    try {
      const rep = await this.api.runGraphBenchmark(wsId, {
        layer: this.layer() || undefined,
      });
      if (seq !== this.benchmarkSeq) return;
      this.benchmarkReport.set(rep);
      this.toast.success(
        `Benchmark abgeschlossen: Note ${rep.grade || '—'} · Speedup ${this.formatDecimal1(rep.speedupFactor)}x`,
      );
    } catch (err: unknown) {
      if (seq !== this.benchmarkSeq) return;
      const msg = this.extractError(err, 'Live-Benchmark konnte nicht ausgeführt werden.');
      this.benchmarkError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.benchmarkSeq) {
        this.runningBenchmark.set(false);
      }
    }
  }

  // --- Status & Formatting Helpers ---

  similarityBadgeStatus(pct: number): ZBadgeStatus {
    if (pct >= 75) return 'danger';
    if (pct >= 55) return 'warning';
    if (pct >= 35) return 'info';
    return 'success';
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

  diffFileStatus(status: string): ZBadgeStatus {
    switch ((status ?? '').toLowerCase()) {
      case 'added':
        return 'success';
      case 'modified':
        return 'info';
      case 'deleted':
        return 'danger';
      default:
        return 'neutral';
    }
  }

  diffFileStatusLabel(status: string): string {
    switch ((status ?? '').toLowerCase()) {
      case 'added':
        return 'Hinzugefügt';
      case 'modified':
        return 'Geändert';
      case 'deleted':
        return 'Gelöscht';
      default:
        return status || 'Geändert';
    }
  }

  complexityDeltaStatus(delta: number): ZBadgeStatus {
    if (delta >= 10) return 'danger';
    if (delta > 0) return 'warning';
    if (delta < 0) return 'success';
    return 'neutral';
  }

  memoryActionStatus(action: string): ZBadgeStatus {
    switch ((action ?? '').toLowerCase()) {
      case 'created':
        return 'success';
      case 'updated':
        return 'info';
      case 'unchanged':
        return 'neutral';
      default:
        return 'neutral';
    }
  }

  memoryActionLabel(action: string): string {
    switch ((action ?? '').toLowerCase()) {
      case 'created':
        return 'Erstellt';
      case 'updated':
        return 'Aktualisiert';
      case 'unchanged':
        return 'Unverändert';
      default:
        return action || 'Synchronisiert';
    }
  }

  benchmarkGradeStatus(grade?: string): ZBadgeStatus {
    const g = (grade ?? '').trim().toUpperCase();
    if (g === 'S' || g === 'A' || g === 'A+') return 'success';
    if (g === 'B') return 'info';
    if (g === 'C') return 'warning';
    if (g === 'D' || g === 'E' || g === 'F') return 'danger';
    return 'neutral';
  }

  latencyUsStatus(us: number): ZBadgeStatus {
    if (!Number.isFinite(us)) return 'neutral';
    if (us < 1000) return 'success';
    if (us < 5000) return 'info';
    if (us < 25000) return 'warning';
    return 'danger';
  }

  latencyUsLabel(us: number): string {
    if (!Number.isFinite(us)) return '—';
    if (us < 1000) return 'Sub-ms';
    if (us < 5000) return 'Schnell';
    if (us < 25000) return 'Moderat';
    return 'Hoch';
  }

  normalizeCacheHitRate(value: number | undefined | null): number {
    if (value === undefined || value === null || !Number.isFinite(value)) return 0;
    if (value > 0 && value <= 1) return value * 100;
    return Math.max(0, Math.min(100, value));
  }

  formatUsAsMs(us: number | undefined | null): string {
    if (us === undefined || us === null || !Number.isFinite(us)) return '0,00 ms';
    return `${this.dec2Fmt.format(us / 1000)} ms`;
  }

  formatFileLine(file?: string, line?: number): string {
    if (!file) return '—';
    return line && line > 0 ? `${file}:${line}` : file;
  }

  formatFileLineCol(file?: string, line?: number, col?: number): string {
    if (!file) return '—';
    if (line && line > 0 && col && col > 0) return `${file}:${line}:${col}`;
    if (line && line > 0) return `${file}:${line}`;
    return file;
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

  formatSignedInt(value: number | undefined | null): string {
    if (value === undefined || value === null || !Number.isFinite(value)) return '0';
    const rounded = Math.round(value);
    if (rounded > 0) return `+${this.intFmt.format(rounded)}`;
    return this.intFmt.format(rounded);
  }

  formatDecimal1(value: number | undefined | null): string {
    if (value === undefined || value === null || !Number.isFinite(value)) return '0,0';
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
