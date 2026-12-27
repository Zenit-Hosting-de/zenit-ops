import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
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
import { BudgetStatus } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import {
  AntigravityEfficiency,
  ModelBreakdownRow,
  buildModelBreakdown,
  computeAntigravityEfficiency,
  filterWarningBudgets,
  formatCost,
  formatDec,
  formatNum,
  formatTime,
  purposeLabel,
  resolveWorkspaceName,
  sortBudgets,
} from './telemetry-ui.util';

@Component({
  selector: 'app-telemetry',
  standalone: true,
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
  templateUrl: './telemetry.component.html',
  styleUrl: './telemetry.component.css',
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

  readonly budgetList = computed<BudgetStatus[]>(() => sortBudgets(this.summary()?.budgets));

  readonly warningBudgets = computed<BudgetStatus[]>(() => filterWarningBudgets(this.budgetList()));

  readonly modelBreakdown = computed<ModelBreakdownRow[]>(() =>
    buildModelBreakdown(this.summary()?.recentRecords),
  );

  readonly antigravityEfficiency = computed<AntigravityEfficiency | null>(() =>
    computeAntigravityEfficiency(this.summary()?.recentRecords),
  );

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
    return formatNum(n);
  }

  formatDec(n: number): string {
    return formatDec(n);
  }

  formatCost(n: number): string {
    return formatCost(n);
  }

  purposeLabel(purpose?: string): string {
    return purposeLabel(purpose);
  }

  workspaceName(id: string): string {
    return resolveWorkspaceName(id, this.state.workspaces());
  }

  formatTime(ts: string): string {
    return formatTime(ts);
  }
}
