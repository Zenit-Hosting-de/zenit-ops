import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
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
            [value]="formatNum(state.usageSummary()?.todayTokens ?? 0)"
            [sub]="'$' + formatCost(state.usageSummary()?.todayCostUsd ?? 0) + ' · Woche: ' + formatNum(state.usageSummary()?.weeklyTokens ?? 0)"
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
      <z-table-container ariaLabel="Provider-Budgets">
        <table zTable>
          <thead>
            <tr>
              <th>Provider</th>
              <th zNum>Heute (Tokens)</th>
              <th zNum>Woche (Tokens)</th>
              <th zNum>Kosten (Woche)</th>
              <th>Status</th>
              <th>Aktion</th>
            </tr>
          </thead>
          <tbody>
            @for (b of budgetList(); track b.provider) {
              <tr>
                <td class="z-mono">{{ b.provider }}</td>
                <td zNum>{{ formatNum(b.dailyTokens) }} / {{ formatNum(b.dailyTokenLimit) }} ({{ b.dailyPercent }}&nbsp;%)</td>
                <td zNum>{{ formatNum(b.weeklyTokens) }} / {{ formatNum(b.weeklyTokenLimit) }} ({{ b.weeklyPercent }}&nbsp;%)</td>
                <td zNum>\${{ formatCost(b.weeklyCostUsd) }} / \${{ formatCost(b.weeklyCostLimit) }}</td>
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

    <z-panel title="Letzte Nutzungs-Einträge (~/.zenit-ops/usage.json)">
      <z-table-container ariaLabel="Nutzungshistorie">
        <table zTable>
          <thead>
            <tr>
              <th>Zeit</th>
              <th>Provider</th>
              <th zNum>Input</th>
              <th zNum>Output</th>
              <th zNum>Cache</th>
              <th zNum>Kosten</th>
              <th>Quelle</th>
            </tr>
          </thead>
          <tbody>
            @if ((state.usageSummary()?.recentRecords?.length ?? 0) === 0) {
              <tr>
                <td colspan="7" class="z-muted">Noch keine Token-Daten erfasst.</td>
              </tr>
            } @else {
              @for (rec of state.usageSummary()!.recentRecords; track rec.timestamp + rec.provider + rec.totalTokens) {
                <tr>
                  <td class="z-mono caption">{{ formatTime(rec.timestamp) }}</td>
                  <td class="z-mono">{{ rec.provider }}</td>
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
})
export class TelemetryComponent implements OnInit {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  readonly editingProvider = signal<string>('');
  editDailyTokens = 2000000;
  editWeeklyTokens = 10000000;
  editDailyCost = 25;
  editWeeklyCost = 120;
  editAutoPause = true;

  readonly budgetList = computed<BudgetStatus[]>(() => {
    const budgets = this.state.usageSummary()?.budgets ?? {};
    return Object.values(budgets).sort((a, b) => a.provider.localeCompare(b.provider));
  });

  readonly warningBudgets = computed(() => this.budgetList().filter((b) => b.warning || b.paused));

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

  formatNum(n: number): string {
    return new Intl.NumberFormat('de-DE').format(Math.round(n));
  }

  formatDec(n: number): string {
    return new Intl.NumberFormat('de-DE', { minimumFractionDigits: 1, maximumFractionDigits: 1 }).format(n);
  }

  formatCost(n: number): string {
    return new Intl.NumberFormat('de-DE', { minimumFractionDigits: 2, maximumFractionDigits: 4 }).format(n);
  }

  formatTime(ts: string): string {
    try {
      return new Date(ts).toLocaleString('de-DE');
    } catch {
      return ts;
    }
  }
}
