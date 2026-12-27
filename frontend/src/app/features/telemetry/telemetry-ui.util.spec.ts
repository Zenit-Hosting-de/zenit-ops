import { describe, expect, it } from 'vitest';
import type { BudgetStatus, UsageRecord } from '../../core/models';
import {
  buildModelBreakdown,
  classifyModelTier,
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

function makeBudget(overrides: Partial<BudgetStatus> = {}): BudgetStatus {
  return {
    provider: 'claude',
    dailyTokens: 1000,
    dailyTokenLimit: 10000,
    dailyCostUsd: 1,
    dailyCostLimit: 25,
    dailyPercent: 10,
    weeklyTokens: 5000,
    weeklyTokenLimit: 50000,
    weeklyCostUsd: 5,
    weeklyCostLimit: 120,
    weeklyPercent: 10,
    maxPercent: 10,
    warning: false,
    paused: false,
    autoPauseAt95: true,
    ...overrides,
  };
}

function makeRecord(overrides: Partial<UsageRecord> = {}): UsageRecord {
  return {
    timestamp: '2026-12-27T10:00:00Z',
    workspaceId: 'ws-1',
    provider: 'claude',
    model: 'claude-sonnet-4',
    inputTokens: 100,
    outputTokens: 50,
    cacheReadTokens: 0,
    cacheWriteTokens: 0,
    totalTokens: 150,
    costUsd: 0.5,
    estimated: false,
    source: 'cli',
    ...overrides,
  };
}

describe('telemetry-ui.util', () => {
  describe('sortBudgets and filterWarningBudgets', () => {
    it('returns an empty array when budgets are missing', () => {
      expect(sortBudgets(undefined)).toEqual([]);
      expect(sortBudgets({})).toEqual([]);
    });

    it('sorts budgets alphabetically by provider', () => {
      const sorted = sortBudgets({
        gemini: makeBudget({ provider: 'gemini' }),
        antigravity: makeBudget({ provider: 'antigravity' }),
        claude: makeBudget({ provider: 'claude' }),
      });
      expect(sorted.map((b) => b.provider)).toEqual(['antigravity', 'claude', 'gemini']);
    });

    it('filters budgets that are warning or paused', () => {
      const list = [
        makeBudget({ provider: 'ok', warning: false, paused: false }),
        makeBudget({ provider: 'warn', warning: true, paused: false }),
        makeBudget({ provider: 'paused', warning: false, paused: true }),
        makeBudget({ provider: 'both', warning: true, paused: true }),
      ];
      expect(filterWarningBudgets(list).map((b) => b.provider)).toEqual(['warn', 'paused', 'both']);
    });
  });

  describe('classifyModelTier', () => {
    it('classifies hydrogen, neon, carbon/opus, and fallback models', () => {
      expect(classifyModelTier('Gemini-Hydrogen-Fast')).toEqual({
        tier: 'Fast · 4x Quota',
        status: 'success',
        cssClass: 'tel-bar__fill--fast',
      });
      expect(classifyModelTier('Neon-Planner-v2')).toEqual({
        tier: 'Planner',
        status: 'info',
        cssClass: 'tel-bar__fill--planner',
      });
      expect(classifyModelTier('Carbon-Deep')).toEqual({
        tier: 'Deep',
        status: 'warning',
        cssClass: 'tel-bar__fill--deep',
      });
      expect(classifyModelTier('claude-opus-4')).toEqual({
        tier: 'Deep',
        status: 'warning',
        cssClass: 'tel-bar__fill--deep',
      });
      expect(classifyModelTier('gpt-5-mini')).toEqual({
        tier: 'Standard',
        status: 'neutral',
        cssClass: '',
      });
    });
  });

  describe('buildModelBreakdown', () => {
    it('returns an empty list for missing or empty records', () => {
      expect(buildModelBreakdown(undefined)).toEqual([]);
      expect(buildModelBreakdown([])).toEqual([]);
    });

    it('aggregates records by provider and trimmed model, falls back to unknown/Standard, and sorts', () => {
      const rows = buildModelBreakdown([
        makeRecord({
          provider: 'antigravity',
          model: '  hydrogen  ',
          inputTokens: 200,
          outputTokens: 100,
          totalTokens: 0,
          costUsd: 0.25,
        }),
        makeRecord({
          provider: 'antigravity',
          model: 'hydrogen',
          inputTokens: 100,
          outputTokens: 100,
          totalTokens: 200,
          costUsd: 0.15,
        }),
        makeRecord({
          provider: 'antigravity',
          model: 'neon',
          inputTokens: 300,
          outputTokens: 200,
          totalTokens: 500,
          costUsd: 1.5,
        }),
        makeRecord({
          provider: '',
          model: '   ',
          inputTokens: 50,
          outputTokens: 50,
          totalTokens: 100,
          costUsd: 0.1,
        }),
      ]);

      expect(rows).toHaveLength(3);
      expect(rows[0]).toEqual({
        key: 'antigravity::hydrogen',
        provider: 'antigravity',
        model: 'hydrogen',
        tier: 'Fast · 4x Quota',
        tierStatus: 'success',
        tierClass: 'tel-bar__fill--fast',
        runs: 2,
        inputTokens: 300,
        outputTokens: 200,
        totalTokens: 500,
        costUsd: 0.4,
        sharePct: 45.5,
      });
      expect(rows[1]).toEqual({
        key: 'antigravity::neon',
        provider: 'antigravity',
        model: 'neon',
        tier: 'Planner',
        tierStatus: 'info',
        tierClass: 'tel-bar__fill--planner',
        runs: 1,
        inputTokens: 300,
        outputTokens: 200,
        totalTokens: 500,
        costUsd: 1.5,
        sharePct: 45.5,
      });
      expect(rows[2]).toEqual({
        key: 'unknown::Standard',
        provider: 'unknown',
        model: 'Standard',
        tier: 'Standard',
        tierStatus: 'neutral',
        tierClass: '',
        runs: 1,
        inputTokens: 50,
        outputTokens: 50,
        totalTokens: 100,
        costUsd: 0.1,
        sharePct: 9.1,
      });
    });

    it('breaks ties by model name when tokens and runs match', () => {
      const rows = buildModelBreakdown([
        makeRecord({ provider: 'claude', model: 'zeta', totalTokens: 100 }),
        makeRecord({ provider: 'claude', model: 'alpha', totalTokens: 100 }),
      ]);
      expect(rows.map((r) => r.model)).toEqual(['alpha', 'zeta']);
    });

    it('returns sharePct 0 when grand total tokens is 0', () => {
      const rows = buildModelBreakdown([
        makeRecord({ provider: 'claude', model: 'sonnet', inputTokens: 0, outputTokens: 0, totalTokens: 0 }),
      ]);
      expect(rows[0].sharePct).toBe(0);
    });
  });

  describe('computeAntigravityEfficiency', () => {
    it('returns null when there are no antigravity, hydrogen, or neon records', () => {
      expect(computeAntigravityEfficiency(undefined)).toBeNull();
      expect(computeAntigravityEfficiency([])).toBeNull();
      expect(computeAntigravityEfficiency([makeRecord({ provider: 'claude', model: 'sonnet' })])).toBeNull();
      expect(
        computeAntigravityEfficiency([makeRecord({ provider: 'antigravity', model: 'standard' })]),
      ).toBeNull();
    });

    it('calculates run, token, and saved quota percentages from hydrogen and neon records', () => {
      const result = computeAntigravityEfficiency([
        makeRecord({ provider: 'antigravity', model: 'hydrogen', totalTokens: 600 }),
        makeRecord({ provider: 'other', model: 'Hydrogen-Mini', inputTokens: 100, outputTokens: 100, totalTokens: 0 }),
        makeRecord({ provider: 'antigravity', model: 'neon-pro', totalTokens: 200 }),
        makeRecord({ provider: 'antigravity', model: 'custom', totalTokens: 0, inputTokens: 0, outputTokens: 0 }),
      ]);

      expect(result).toEqual({
        totalRuns: 4,
        totalTokens: 1000,
        hydrogenRuns: 2,
        hydrogenTokens: 800,
        neonRuns: 1,
        neonTokens: 200,
        hydrogenRunPct: 50,
        hydrogenTokenPct: 80,
        savedQuotaPct: 60,
      });
    });

    it('falls back to tracked runs when tracked tokens are zero', () => {
      const result = computeAntigravityEfficiency([
        makeRecord({ provider: 'antigravity', model: 'hydrogen', inputTokens: 0, outputTokens: 0, totalTokens: 0 }),
        makeRecord({ provider: 'antigravity', model: 'neon', inputTokens: 0, outputTokens: 0, totalTokens: 0 }),
      ]);

      expect(result).toEqual({
        totalRuns: 2,
        totalTokens: 0,
        hydrogenRuns: 1,
        hydrogenTokens: 0,
        neonRuns: 1,
        neonTokens: 0,
        hydrogenRunPct: 50,
        hydrogenTokenPct: 0,
        savedQuotaPct: 38,
      });
    });
  });

  describe('formatting and label helpers', () => {
    it('formats numbers, decimals, and costs using de-DE locale', () => {
      expect(formatNum(1234.6)).toBe('1.235');
      expect(formatDec(12.34)).toBe('12,3');
      expect(formatCost(1.2)).toBe('1,20');
      expect(formatCost(1.23456)).toBe('1,2346');
    });

    it('maps known purposes case-insensitively and preserves unknown values', () => {
      expect(purposeLabel('PIPELINE')).toBe('Multi-Repo Pipeline');
      expect(purposeLabel('chat')).toBe('Mission Control Chat');
      expect(purposeLabel('round')).toBe('Entwicklungs-Runde');
      expect(purposeLabel('new_round')).toBe('Entwicklungs-Runde');
      expect(purposeLabel('verifier')).toBe('Verifier / Review');
      expect(purposeLabel('ci_debug')).toBe('GitHub CI-Debug');
      expect(purposeLabel('k8s_debug')).toBe('Kubernetes Pod-Debug');
      expect(purposeLabel('release_notes')).toBe('Release-Notes');
      expect(purposeLabel('handoff')).toBe('Handoff-Fortsetzung');
      expect(purposeLabel('task')).toBe('Kanban-Aufgabe');
      expect(purposeLabel('custom_job')).toBe('custom_job');
      expect(purposeLabel('')).toBe('Sonstiges');
      expect(purposeLabel(undefined)).toBe('Sonstiges');
    });

    it('resolves workspace names with id fallback', () => {
      const workspaces = [
        { id: 'ws-1', name: 'Zenit Ops' },
        { id: 'ws-2', name: '' },
      ];
      expect(resolveWorkspaceName('ws-1', workspaces)).toBe('Zenit Ops');
      expect(resolveWorkspaceName('ws-2', workspaces)).toBe('ws-2');
      expect(resolveWorkspaceName('missing', workspaces)).toBe('missing');
    });

    it('formats ISO timestamps using de-DE locale', () => {
      const ts = '2026-12-27T10:15:30Z';
      expect(formatTime(ts)).toBe(new Date(ts).toLocaleString('de-DE'));
    });
  });
});
