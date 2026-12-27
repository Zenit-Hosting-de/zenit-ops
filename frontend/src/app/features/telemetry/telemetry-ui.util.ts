import type { ZBadgeStatus } from 'zenit-ui';
import type { BudgetStatus, UsageRecord, Workspace } from '../../core/models';

export interface ModelBreakdownRow {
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

export interface ModelTierInfo {
  tier: ModelBreakdownRow['tier'];
  status: ZBadgeStatus;
  cssClass: string;
}

export interface AntigravityEfficiency {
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

const INT_FMT_DE = new Intl.NumberFormat('de-DE');
const DEC_FMT_DE = new Intl.NumberFormat('de-DE', {
  minimumFractionDigits: 1,
  maximumFractionDigits: 1,
});
const COST_FMT_DE = new Intl.NumberFormat('de-DE', {
  minimumFractionDigits: 2,
  maximumFractionDigits: 4,
});

export function sortBudgets(budgets?: Record<string, BudgetStatus>): BudgetStatus[] {
  if (!budgets) return [];
  return Object.values(budgets).sort((a, b) => a.provider.localeCompare(b.provider));
}

export function filterWarningBudgets(budgets: readonly BudgetStatus[]): BudgetStatus[] {
  return budgets.filter((b) => b.warning || b.paused);
}

export function classifyModelTier(model: string): ModelTierInfo {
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

export function buildModelBreakdown(records?: readonly UsageRecord[]): ModelBreakdownRow[] {
  if (!records || records.length === 0) return [];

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
      const tierInfo = classifyModelTier(model);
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
      sharePct:
        grandTotalTokens > 0
          ? Math.min(100, Math.round((row.totalTokens / grandTotalTokens) * 1000) / 10)
          : 0,
    }))
    .sort((a, b) => b.totalTokens - a.totalTokens || b.runs - a.runs || a.model.localeCompare(b.model));
}

export function computeAntigravityEfficiency(
  records?: readonly UsageRecord[],
): AntigravityEfficiency | null {
  if (!records || records.length === 0) return null;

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
}

export function formatNum(n: number): string {
  return INT_FMT_DE.format(Math.round(n));
}

export function formatDec(n: number): string {
  return DEC_FMT_DE.format(n);
}

export function formatCost(n: number): string {
  return COST_FMT_DE.format(n);
}

export function purposeLabel(purpose?: string): string {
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

export function resolveWorkspaceName(
  id: string,
  workspaces: readonly Pick<Workspace, 'id' | 'name'>[],
): string {
  const ws = workspaces.find((w) => w.id === id);
  return ws?.name || id;
}

export function formatTime(ts: string): string {
  try {
    return new Date(ts).toLocaleString('de-DE');
  } catch {
    return ts;
  }
}
