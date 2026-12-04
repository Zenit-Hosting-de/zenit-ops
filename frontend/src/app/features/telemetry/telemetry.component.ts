import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZEmptyState,
  ZField,
  ZInput,
  ZMetric,
  ZMetrics,
  ZNum,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { BudgetStatus } from '../../core/models';

interface ModelBreakdownRow {
  key: string;
  provider: string;
  model: string;
  tier: 'Fast · 4x Quota' | 'Planner' | 'Deep' | 'Standard';
  tierStatus: ZBadgeStatus;
  tierClass: string;
  runs: number;
  inputTokens: number;
  outputTokens: number;
  totalTokens: number;
  costUsd: number;
  sharePct: number;
}

interface AntigravityEfficiency {
  totalRuns: number;
  totalTokens: number;
  hydrogenRuns: number;
  hydrogenTokens: number;
  neonRuns: number;
  neonTokens: number;
  hydrogenRunPct: number;
  hydrogenTokenPct: number;
  savedQuotaPct: number;
}

@Component({
  selector: 'app-telemetry',
  imports: [
    FormsModule,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZMetrics,
    ZMetric,
    ZTableContainer,
    ZTable,
    ZNum,
    ZBadge,
    ZButton,
    ZEmptyState,
    ZField,
    ZInput,
    ZToggle,
    ZAlert,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <z-page-header
      title="Live-Telemetrie & Budget-Wächter"
      sub="Prozess-Auslastung, Token-/Kosten-Tracking pro Provider und automatische Budget-Limits"
    >
      <button zBtn="secondary" size="sm" (click)="refresh()">Aktualisieren</button>
    </z-page-header>

    @if (state.systemMetrics(); as m) {
      <z-panel title="System- & Prozess-Auslastung">
        <z-metrics>
          <z-metric label="Aktive Prozesse" [value]="formatNum(m.activeProcesses)" [sub]="'Queue: ' + m.queueLength" />
          <z-metric label="CPU-Auslastung" [value]="formatDec(m.cpuPercent)" unit="%" [percent]="m.cpuPercent" [sub]="m.numCpu + ' Kerne'" />
          <z-metric
            label="Host-RAM"
            [value]="formatNum(m.hostMemUsedMb)"
            unit="MB"
            [percent]="m.hostMemPercent"
            [sub]="'von ' + formatNum(m.hostMemTotalMb) + ' MB'"
          />
          <z-metric
            label="Tokens heute"
            [value]="formatNum(summary()?.todayTokens ?? 0)"
            [sub]="'$' + formatCost(summary()?.todayCostUsd ?? 0) + ' · Woche: ' + formatNum(summary()?.weeklyTokens ?? 0)"
          />
        </z-metrics>
      </z-panel>
    }

    @for (b of warningBudgets(); track b.provider) {
      <z-alert [status]="b.paused ? 'danger' : 'warning'" [title]="b.paused ? 'Auto-Pause aktiv: ' + b.provider : 'Budget-Warnung: ' + b.provider">
        {{ b.reason }}
      </z-alert>
    }

    <z-panel title="Provider-Budgets (Warnung ab 75 %, Auto-Pause ab 95 %)">
      <p class="caption z-muted" style="margin: 0 0 var(--space-3) 0;">
        Token-Limits zählen nur aktive (nicht-gecachte) Input-/Output-Tokens. Prompt-Cache-Reads werden separat ausgewiesen und fließen über die realen USD-Kosten ins Budget ein.
      </p>
      <z-table-container ariaLabel="Provider-Budgets">
        <table zTable>
          <thead>
            <tr>
              <th>Provider</th>
              <th zNum>Heute (aktive Tokens)</th>
              <th zNum>Woche (aktive Tokens)</th>
              <th zNum>Kosten (Heute / Woche)</th>
              <th>Status</th>
              <th>Aktion</th>
            </tr>
          </thead>
          <tbody>
            @for (b of budgetList(); track b.provider) {
              <tr>
                <td class="z-mono">{{ b.provider }}</td>
                <td zNum>
                  <div>{{ formatNum(b.dailyTokens) }} / {{ formatNum(b.dailyTokenLimit) }} ({{ b.dailyTokenPercent ?? b.dailyPercent }}&nbsp;%)</div>
                  @if ((b.dailyCacheTokens ?? 0) > 0) {
                    <div class="caption z-muted">+ {{ formatNum(b.dailyCacheTokens ?? 0) }} Cache-Reads</div>
                  }
                </td>
                <td zNum>
                  <div>{{ formatNum(b.weeklyTokens) }} / {{ formatNum(b.weeklyTokenLimit) }} ({{ b.weeklyTokenPercent ?? b.weeklyPercent }}&nbsp;%)</div>
                  @if ((b.weeklyCacheTokens ?? 0) > 0) {
                    <div class="caption z-muted">+ {{ formatNum(b.weeklyCacheTokens ?? 0) }} Cache-Reads</div>
                  }
                </td>
                <td zNum>
                  <div>Heute: \${{ formatCost(b.dailyCostUsd) }} / \${{ formatCost(b.dailyCostLimit) }} ({{ b.dailyCostPercent ?? 0 }}&nbsp;%)</div>
                  <div class="caption z-muted">Woche: \${{ formatCost(b.weeklyCostUsd) }} / \${{ formatCost(b.weeklyCostLimit) }} ({{ b.weeklyCostPercent ?? 0 }}&nbsp;%)</div>
                </td>
                <td>
                  @if (b.paused) {
                    <z-badge status="danger" [dot]="true">Pausiert</z-badge>
                  } @else if (b.warning) {
                    <z-badge status="warning" [dot]="true">Warnung</z-badge>
                  } @else {
                    <z-badge status="success" [dot]="true">OK</z-badge>
                  }
                </td>
                <td>
                  <button zBtn="ghost" size="sm" (click)="editBudget(b)">Limits</button>
                </td>
              </tr>
            }
          </tbody>
        </table>
      </z-table-container>
    </z-panel>

    @if (editingProvider()) {
      <z-panel [title]="'Budget-Limits bearbeiten: ' + editingProvider()">
        <button zBtn="ghost" size="sm" zPanelActions (click)="editingProvider.set('')">Schließen</button>
        <form class="z-stack" (ngSubmit)="saveBudget()">
          <div class="ops-form-row">
            <z-field label="Tages-Token-Limit" for="b-dt">
              <input zInput id="b-dt" name="dailyTokenLimit" type="number" [mono]="true" [(ngModel)]="editDailyTokens" />
            </z-field>
            <z-field label="Wochen-Token-Limit" for="b-wt">
              <input zInput id="b-wt" name="weeklyTokenLimit" type="number" [mono]="true" [(ngModel)]="editWeeklyTokens" />
            </z-field>
            <z-field label="Tages-Budget (USD)" for="b-dc">
              <input zInput id="b-dc" name="dailyCostUsd" type="number" step="0.5" [mono]="true" [(ngModel)]="editDailyCost" />
            </z-field>
            <z-field label="Wochen-Budget (USD)" for="b-wc">
              <input zInput id="b-wc" name="weeklyCostUsd" type="number" step="1" [mono]="true" [(ngModel)]="editWeeklyCost" />
            </z-field>
          </div>
          <div class="z-cluster">
            <z-toggle [(checked)]="editAutoPause" ariaLabel="Auto-Pause ab 95 Prozent aktivieren" />
            <span class="body-sm">Auto-Pause ab 95 % Auslastung aktivieren</span>
          </div>
          <div>
            <button zBtn="primary" type="submit">Budget speichern</button>
          </div>
        </form>
      </z-panel>
    }

    <z-panel title="Modell- & Quota-Effizienz">
      <div class="z-stack">
        @if (antigravityEfficiency(); as eff) {
          <div class="tel-eff-banner">
            <div class="tel-eff-banner__head">
              <div class="z-cluster">
                <span class="title-sm">Antigravity Quota-Split (Hydrogen vs. Neon)</span>
                <z-badge status="success">~4x günstiger als Neon</z-badge>
              </div>
              <z-badge [status]="eff.savedQuotaPct > 0 ? 'success' : 'info'">
                Geschätzte Quota-Ersparnis: ~{{ eff.savedQuotaPct }}&nbsp;%
              </z-badge>
            </div>
            <div class="tel-eff-stats">
              <span class="body-sm">
                <strong>{{ eff.hydrogenRunPct }}&nbsp;%</strong> der Läufe ({{ eff.hydrogenRuns }}/{{ eff.totalRuns }}) &amp;
                <strong>{{ eff.hydrogenTokenPct }}&nbsp;%</strong> der Tokens über Hydrogen
              </span>
              <span class="caption z-muted z-mono">
                Hydrogen: {{ formatNum(eff.hydrogenTokens) }} · Neon: {{ formatNum(eff.neonTokens) }}
              </span>
            </div>
            <div class="tel-bar" role="img" [attr.aria-label]="'Hydrogen Anteil ' + eff.hydrogenTokenPct + ' Prozent'">
              <div class="tel-bar__fill tel-bar__fill--fast" [style.width.%]="eff.hydrogenTokenPct"></div>
            </div>
          </div>
        }

        @if (modelBreakdown().length === 0) {
          <z-empty-state title="Noch keine Modell-Nutzung erfasst">
            Modell-Aufschlüsselung, Token-Anteile und Quota-Effizienz erscheinen hier, sobald Jobs oder Pipelines ausgeführt werden.
          </z-empty-state>
        } @else {
          <z-table-container ariaLabel="Modell- und Quota-Effizienz">
            <table zTable>
              <thead>
                <tr>
                  <th>Modell</th>
                  <th>Tier</th>
                  <th zNum>Läufe</th>
                  <th zNum>Tokens</th>
                  <th>Anteil</th>
                  <th zNum>Kosten</th>
                </tr>
              </thead>
              <tbody>
                @for (row of modelBreakdown(); track row.key) {
                  <tr>
                    <td>
                      <div class="z-mono">{{ row.model }}</div>
                      <div class="caption z-muted">{{ row.provider }}</div>
                    </td>
                    <td>
                      <z-badge [status]="row.tierStatus">{{ row.tier }}</z-badge>
                    </td>
                    <td zNum>{{ formatNum(row.runs) }}</td>
                    <td zNum>
                      <div>{{ formatNum(row.totalTokens) }}</div>
                      <div class="caption z-muted">{{ formatNum(row.inputTokens) }} in · {{ formatNum(row.outputTokens) }} out</div>
                    </td>
                    <td>
                      <div class="tel-share">
                        <div class="tel-bar">
                          <div [class]="'tel-bar__fill ' + row.tierClass" [style.width.%]="row.sharePct"></div>
                        </div>
                        <span class="caption z-mono tel-share__pct">{{ formatDec(row.sharePct) }}&nbsp;%</span>
                      </div>
                    </td>
                    <td zNum>\${{ formatCost(row.costUsd) }}</td>
                  </tr>
                }
              </tbody>
            </table>
          </z-table-container>
        }
      </div>
    </z-panel>

    <z-panel title="Wofür wurden Tokens verbraucht? (Zweck, Agent &amp; Top-Aufgaben)">
      @if ((summary()?.byPurpose?.length ?? 0) === 0 && (summary()?.byAgent?.length ?? 0) === 0) {
        <z-empty-state title="Noch keine Verwendungs-Daten vorhanden">
          Sobald Chats, Pipelines, Verifier, CI-/K8s-Debug oder Handoffs laufen, siehst du hier exakt, wofür Tokens verbraucht wurden.
        </z-empty-state>
      } @else {
        <div class="tel-attr-grid">
          <div class="tel-attr-card">
            <h4 class="title-sm">Nach Verwendungszweck</h4>
            <div class="z-stack">
              @for (p of summary()?.byPurpose ?? []; track p.purpose) {
                <div class="tel-attr-row">
                  <div class="tel-attr-row__head">
                    <div class="z-cluster">
                      <span class="body-sm"><strong>{{ p.label }}</strong></span>
                      <z-badge status="neutral">{{ p.runs }} Läufe</z-badge>
                    </div>
                    <span class="caption z-mono">
                      {{ formatNum(p.totalTokens) }} Tok · \${{ formatCost(p.costUsd) }} ({{ formatDec(p.sharePct) }}&nbsp;%)
                    </span>
                  </div>
                  <div class="tel-bar">
                    <div class="tel-bar__fill tel-bar__fill--planner" [style.width.%]="p.sharePct"></div>
                  </div>
                </div>
              }
            </div>
          </div>

          <div class="tel-attr-card">
            <h4 class="title-sm">Nach Agent / Repo-Ebene</h4>
            <div class="z-stack">
              @for (a of summary()?.byAgent ?? []; track a.agentName) {
                <div class="tel-attr-row">
                  <div class="tel-attr-row__head">
                    <div class="z-cluster">
                      <span class="body-sm z-mono">{{ a.agentName }}</span>
                      @if (a.layerId) {
                        <z-badge status="info">{{ a.layerId }}</z-badge>
                      }
                    </div>
                    <span class="caption z-mono">
                      {{ formatNum(a.totalTokens) }} Tok · {{ a.runs }}× ({{ formatDec(a.sharePct) }}&nbsp;%)
                    </span>
                  </div>
                  <div class="tel-bar">
                    <div class="tel-bar__fill tel-bar__fill--fast" [style.width.%]="a.sharePct"></div>
                  </div>
                </div>
              }
            </div>
          </div>
        </div>

        @if ((summary()?.topRuns?.length ?? 0) > 0) {
          <div class="tel-top-runs">
            <h4 class="title-sm">Top token-intensivste Aufgaben</h4>
            <z-table-container ariaLabel="Top token-intensivste Aufgaben">
              <table zTable>
                <thead>
                  <tr>
                    <th>Aufgabe / Zweck</th>
                    <th>Agent &amp; Modell</th>
                    <th zNum>Kontext</th>
                    <th zNum>Gesamt-Tokens</th>
                    <th zNum>Kosten</th>
                  </tr>
                </thead>
                <tbody>
                  @for (run of summary()!.topRuns!.slice(0, 8); track run.timestamp + (run.jobId ?? '') + run.totalTokens) {
                    <tr>
                      <td>
                        <div class="body-sm">{{ run.taskSummary || purposeLabel(run.purpose) }}</div>
                        <div class="caption z-muted">
                          {{ purposeLabel(run.purpose) }} · {{ workspaceName(run.workspaceId) }}
                        </div>
                      </td>
                      <td>
                        <div class="z-mono caption">{{ run.agentName || 'master' }}</div>
                        <div class="caption z-muted z-mono">{{ run.model || run.provider }}</div>
                      </td>
                      <td zNum class="caption z-muted">
                        @if (run.contextTokens) {
                          ~{{ formatNum(run.contextTokens) }}
                        } @else {
                          –
                        }
                      </td>
                      <td zNum class="z-mono">{{ formatNum(run.totalTokens) }}</td>
                      <td zNum>\${{ formatCost(run.costUsd) }}</td>
                    </tr>
                  }
                </tbody>
              </table>
            </z-table-container>
          </div>
        }
      }
    </z-panel>

    <z-panel title="Letzte Nutzungs-Einträge (~/.zenit-ops/usage.json)">
      <z-table-container ariaLabel="Nutzungshistorie">
        <table zTable>
          <thead>
            <tr>
              <th>Zeit</th>
              <th>Provider &amp; Modell</th>
              <th>Zweck / Aufgabe</th>
              <th zNum>Input</th>
              <th zNum>Output</th>
              <th zNum>Cache</th>
              <th zNum>Kosten</th>
              <th>Quelle</th>
            </tr>
          </thead>
          <tbody>
            @if ((summary()?.recentRecords?.length ?? 0) === 0) {
              <tr>
                <td colspan="8" class="z-muted">Noch keine Token-Daten erfasst.</td>
              </tr>
            } @else {
              @for (rec of summary()!.recentRecords; track rec.timestamp + rec.provider + (rec.model ?? '') + rec.totalTokens) {
                <tr>
                  <td class="z-mono caption">{{ formatTime(rec.timestamp) }}</td>
                  <td>
                    <div class="z-mono">{{ rec.provider }}</div>
                    @if (rec.model) {
                      <div class="caption z-muted z-mono">{{ rec.model }}</div>
                    }
                  </td>
                  <td>
                    <div class="z-cluster">
                      <z-badge status="neutral">{{ purposeLabel(rec.purpose) }}</z-badge>
                      @if (rec.agentName) {
                        <span class="caption z-mono z-muted">{{ rec.agentName }}</span>
                      }
                    </div>
                    @if (rec.taskSummary) {
                      <div class="caption z-muted">{{ rec.taskSummary }}</div>
                    }
                  </td>
                  <td zNum>{{ formatNum(rec.inputTokens) }}</td>
                  <td zNum>{{ formatNum(rec.outputTokens) }}</td>
                  <td zNum>{{ formatNum(rec.cacheReadTokens + rec.cacheWriteTokens) }}</td>
                  <td zNum>\${{ formatCost(rec.costUsd) }}</td>
                  <td>
                    @if (rec.estimated) {
                      <z-badge status="warning">geschätzt ({{ rec.source }})</z-badge>
                    } @else {
                      <z-badge status="success">exakt ({{ rec.source }})</z-badge>
                    }
                  </td>
                </tr>
              }
            }
          </tbody>
        </table>
      </z-table-container>
    </z-panel>
  `,
  styles: `
    .tel-eff-banner {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3) var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: var(--space-1) solid var(--success);
      border-radius: var(--radius-md);
    }

    .tel-eff-banner__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .tel-eff-stats {
      display: flex;
      flex-wrap: wrap;
      align-items: baseline;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .tel-share {
      display: flex;
      align-items: center;
      gap: var(--space-2);
      min-width: calc(var(--space-9) * 1.4);
    }

    .tel-share__pct {
      min-width: calc(var(--space-6) + var(--space-4));
      text-align: right;
    }

    .tel-bar {
      flex: 1 1 auto;
      height: var(--space-2);
      border-radius: var(--radius-full);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      overflow: hidden;
    }

    .tel-bar__fill {
      height: 100%;
      border-radius: var(--radius-full);
      background: var(--accent);
      transition: width 150ms ease;
    }

    .tel-bar__fill--fast {
      background: var(--success);
    }

    .tel-bar__fill--planner {
      background: var(--info);
    }

    .tel-bar__fill--deep {
      background: var(--warning);
    }

    .tel-attr-grid {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
      gap: var(--space-4);
    }

    .tel-attr-card {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: start;
    }

    .tel-attr-row {
      display: grid;
      gap: var(--space-1);
    }

    .tel-attr-row__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .tel-top-runs {
      display: grid;
      gap: var(--space-2);
      margin-top: var(--space-4);
    }
  `,
})
export class TelemetryComponent implements OnInit {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  readonly summary = this.state.usageSummary;

  readonly editingProvider = signal<string>('');
  editDailyTokens = 2000000;
  editWeeklyTokens = 10000000;
  editDailyCost = 25;
  editWeeklyCost = 120;
  editAutoPause = true;

  readonly budgetList = computed<BudgetStatus[]>(() => {
    const budgets = this.summary()?.budgets ?? {};
    return Object.values(budgets).sort((a, b) => a.provider.localeCompare(b.provider));
  });

  readonly warningBudgets = computed(() => this.budgetList().filter((b) => b.warning || b.paused));

  readonly modelBreakdown = computed<ModelBreakdownRow[]>(() => {
    const records = this.summary()?.recentRecords ?? [];
    if (records.length === 0) return [];

    const groups = new Map<string, Omit<ModelBreakdownRow, 'sharePct'>>();
    let grandTotalTokens = 0;

    for (const rec of records) {
      const provider = rec.provider || 'unknown';
      const model = rec.model?.trim() || 'Standard';
      const key = `${provider}::${model}`;
      const tokens = rec.totalTokens || rec.inputTokens + rec.outputTokens;
      grandTotalTokens += tokens;

      const existing = groups.get(key);
      if (existing) {
        existing.runs += 1;
        existing.inputTokens += rec.inputTokens;
        existing.outputTokens += rec.outputTokens;
        existing.totalTokens += tokens;
        existing.costUsd += rec.costUsd;
      } else {
        const tierInfo = this.classifyModelTier(model);
        groups.set(key, {
          key,
          provider,
          model,
          tier: tierInfo.tier,
          tierStatus: tierInfo.status,
          tierClass: tierInfo.cssClass,
          runs: 1,
          inputTokens: rec.inputTokens,
          outputTokens: rec.outputTokens,
          totalTokens: tokens,
          costUsd: rec.costUsd,
        });
      }
    }

    return Array.from(groups.values())
      .map((row) => ({
        ...row,
        sharePct: grandTotalTokens > 0 ? Math.min(100, Math.round((row.totalTokens / grandTotalTokens) * 1000) / 10) : 0,
      }))
      .sort((a, b) => b.totalTokens - a.totalTokens || b.runs - a.runs || a.model.localeCompare(b.model));
  });

  readonly antigravityEfficiency = computed<AntigravityEfficiency | null>(() => {
    const records = this.summary()?.recentRecords ?? [];
    const agyRecords = records.filter(
      (r) =>
        r.provider === 'antigravity' ||
        (r.model ?? '').toLowerCase().includes('hydrogen') ||
        (r.model ?? '').toLowerCase().includes('neon'),
    );
    if (agyRecords.length === 0) return null;

    let hydrogenRuns = 0;
    let hydrogenTokens = 0;
    let neonRuns = 0;
    let neonTokens = 0;
    let totalRuns = 0;
    let totalTokens = 0;

    for (const rec of agyRecords) {
      const tokens = rec.totalTokens || rec.inputTokens + rec.outputTokens;
      const modelLower = (rec.model ?? '').toLowerCase();
      totalRuns += 1;
      totalTokens += tokens;
      if (modelLower.includes('hydrogen')) {
        hydrogenRuns += 1;
        hydrogenTokens += tokens;
      } else if (modelLower.includes('neon')) {
        neonRuns += 1;
        neonTokens += tokens;
      }
    }

    if (hydrogenRuns === 0 && neonRuns === 0) return null;

    const hydrogenRunPct = totalRuns > 0 ? Math.round((hydrogenRuns / totalRuns) * 100) : 0;
    const hydrogenTokenPct = totalTokens > 0 ? Math.round((hydrogenTokens / totalTokens) * 100) : 0;
    const trackedTokens = hydrogenTokens + neonTokens;
    const trackedRuns = hydrogenRuns + neonRuns;
    const savedQuotaPct =
      trackedTokens > 0
        ? Math.round(((0.75 * hydrogenTokens) / trackedTokens) * 100)
        : trackedRuns > 0
          ? Math.round(((0.75 * hydrogenRuns) / trackedRuns) * 100)
          : 0;

    return {
      totalRuns,
      totalTokens,
      hydrogenRuns,
      hydrogenTokens,
      neonRuns,
      neonTokens,
      hydrogenRunPct,
      hydrogenTokenPct,
      savedQuotaPct,
    };
  });

  ngOnInit(): void {
    void this.refresh();
  }

  async refresh(): Promise<void> {
    await this.state.refreshTelemetry();
  }

  editBudget(b: BudgetStatus): void {
    this.editingProvider.set(b.provider);
    this.editDailyTokens = b.dailyTokenLimit;
    this.editWeeklyTokens = b.weeklyTokenLimit;
    this.editDailyCost = b.dailyCostLimit;
    this.editWeeklyCost = b.weeklyCostLimit;
    this.editAutoPause = b.autoPauseAt95;
  }

  async saveBudget(): Promise<void> {
    const prov = this.editingProvider();
    if (!prov) return;
    try {
      await this.api.updateBudget(prov, {
        dailyTokenLimit: Number(this.editDailyTokens),
        weeklyTokenLimit: Number(this.editWeeklyTokens),
        dailyCostUsd: Number(this.editDailyCost),
        weeklyCostUsd: Number(this.editWeeklyCost),
        autoPauseAt95: this.editAutoPause,
      });
      await this.state.refreshTelemetry();
      this.editingProvider.set('');
      this.toast.success(`Budget für ${prov} aktualisiert.`);
    } catch {
      this.toast.error('Budget konnte nicht gespeichert werden.');
    }
  }

  private classifyModelTier(model: string): {
    tier: ModelBreakdownRow['tier'];
    status: ZBadgeStatus;
    cssClass: string;
  } {
    const lower = model.toLowerCase();
    if (lower.includes('hydrogen')) {
      return { tier: 'Fast · 4x Quota', status: 'success', cssClass: 'tel-bar__fill--fast' };
    }
    if (lower.includes('neon')) {
      return { tier: 'Planner', status: 'info', cssClass: 'tel-bar__fill--planner' };
    }
    if (lower.includes('carbon') || lower.includes('opus')) {
      return { tier: 'Deep', status: 'warning', cssClass: 'tel-bar__fill--deep' };
    }
    return { tier: 'Standard', status: 'neutral', cssClass: '' };
  }

  formatNum(n: number): string {
    return new Intl.NumberFormat('de-DE').format(Math.round(n));
  }

  formatDec(n: number): string {
    return new Intl.NumberFormat('de-DE', { minimumFractionDigits: 1, maximumFractionDigits: 1 }).format(n);
  }

  formatCost(n: number): string {
    return new Intl.NumberFormat('de-DE', { minimumFractionDigits: 2, maximumFractionDigits: 4 }).format(n);
  }

  purposeLabel(purpose?: string): string {
    switch ((purpose || '').toLowerCase()) {
      case 'pipeline':
        return 'Multi-Repo Pipeline';
      case 'chat':
        return 'Mission Control Chat';
      case 'round':
      case 'new_round':
        return 'Entwicklungs-Runde';
      case 'verifier':
        return 'Verifier / Review';
      case 'ci_debug':
        return 'GitHub CI-Debug';
      case 'k8s_debug':
        return 'Kubernetes Pod-Debug';
      case 'release_notes':
        return 'Release-Notes';
      case 'handoff':
        return 'Handoff-Fortsetzung';
      case 'task':
        return 'Kanban-Aufgabe';
      default:
        return purpose ? purpose : 'Sonstiges';
    }
  }

  workspaceName(id: string): string {
    const ws = this.state.workspaces().find((w) => w.id === id);
    return ws?.name || id;
  }

  formatTime(ts: string): string {
    try {
      return new Date(ts).toLocaleString('de-DE');
    } catch {
      return ts;
    }
  }
}
