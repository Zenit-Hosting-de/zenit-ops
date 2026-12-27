import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { type ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type {
  BudgetStatus,
  SystemMetrics,
  UsageRecord,
  UsageSummary,
  Workspace,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { TelemetryComponent } from './telemetry.component';

interface MockToast {
  success: ReturnType<typeof vi.fn<(text: string) => void>>;
  error: ReturnType<typeof vi.fn<(text: string) => void>>;
}

function makeWorkspace(id: string, name: string): Workspace {
  return {
    id,
    name,
    path: `/srv/${id}`,
    group: 'default',
    defaultProvider: 'claude',
    createdAt: '2026-12-27T09:00:00Z',
    hasHarness: true,
    hasClaudeDir: false,
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
  };
}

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

function makeSummary(overrides: Partial<UsageSummary> = {}): UsageSummary {
  return {
    todayTokens: 0,
    todayCostUsd: 0,
    weeklyTokens: 0,
    weeklyCostUsd: 0,
    byProvider: {},
    byPurpose: [],
    byAgent: [],
    topRuns: [],
    recentRecords: [],
    budgets: {},
    ...overrides,
  };
}

function makeMetrics(overrides: Partial<SystemMetrics> = {}): SystemMetrics {
  return {
    timestamp: '2026-12-27T10:15:00Z',
    uptimeSeconds: 3600,
    activeProcesses: 2,
    queueLength: 3,
    goRoutines: 42,
    numCpu: 8,
    cpuPercent: 37.5,
    processMemMb: 128,
    hostMemUsedMb: 4096,
    hostMemTotalMb: 16384,
    hostMemPercent: 25,
    activeRuns: [],
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 4; i += 1) {
    await Promise.resolve();
  }
}

function normalizedText(el: Element | null): string {
  return el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
}

describe('TelemetryComponent', () => {
  let fixture: ComponentFixture<TelemetryComponent>;
  let component: TelemetryComponent;
  let httpMock: HttpTestingController;
  let state: WorkstationStateService;
  let toastMock: MockToast;

  function host(): HTMLElement {
    return fixture.nativeElement as HTMLElement;
  }

  function findPanel(titleFragment: string): HTMLElement | null {
    const panels = Array.from(host().querySelectorAll<HTMLElement>('z-panel'));
    return (
      panels.find((panel) =>
        panel.querySelector('.z-panel__title')?.textContent?.includes(titleFragment),
      ) ?? null
    );
  }

  async function flushTelemetryRequests(
    summary: UsageSummary,
    metrics: SystemMetrics,
  ): Promise<void> {
    const summaryReq = httpMock.expectOne('/api/telemetry/summary');
    expect(summaryReq.request.method).toBe('GET');
    summaryReq.flush(summary);

    const metricsReq = httpMock.expectOne('/api/telemetry/metrics');
    expect(metricsReq.request.method).toBe('GET');
    metricsReq.flush(metrics);

    await flushMicrotasks();
  }

  async function initWithTelemetry(
    summary: UsageSummary,
    metrics: SystemMetrics,
  ): Promise<void> {
    fixture.detectChanges();
    await flushTelemetryRequests(summary, metrics);
    fixture.detectChanges();
  }

  beforeEach(() => {
    localStorage.clear();
    toastMock = {
      success: vi.fn<(text: string) => void>(),
      error: vi.fn<(text: string) => void>(),
    };

    TestBed.configureTestingModule({
      imports: [TelemetryComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ZToast, useValue: toastMock },
      ],
    });

    httpMock = TestBed.inject(HttpTestingController);
    state = TestBed.inject(WorkstationStateService);
    fixture = TestBed.createComponent(TelemetryComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    httpMock.verify();
    fixture.destroy();
    TestBed.resetTestingModule();
    localStorage.clear();
  });

  it('creates the component, fetches telemetry on init, and renders null-state fallbacks before data arrives', async () => {
    expect(component).toBeTruthy();

    fixture.detectChanges();

    expect(normalizedText(host().querySelector('h1.z-pagehead__title'))).toBe(
      'Live-Telemetrie & Budget-Wächter',
    );
    expect(component.summary()).toBeNull();
    expect(component.budgetList()).toEqual([]);
    expect(component.warningBudgets()).toEqual([]);
    expect(component.modelBreakdown()).toEqual([]);
    expect(component.antigravityEfficiency()).toBeNull();
    expect(findPanel('System- & Prozess-Auslastung')).toBeNull();
    expect(host().querySelectorAll('z-alert')).toHaveLength(0);
    expect(host().querySelector('.tel-eff-banner')).toBeNull();
    expect(
      Array.from(host().querySelectorAll('z-empty-state .z-empty__title')).map((el) =>
        normalizedText(el),
      ),
    ).toEqual(['Noch keine Modell-Nutzung erfasst', 'Noch keine Verwendungs-Daten vorhanden']);
    expect(normalizedText(findPanel('Letzte Nutzungs-Einträge'))).toContain(
      'Noch keine Token-Daten erfasst.',
    );

    await flushTelemetryRequests(makeSummary(), makeMetrics());
  });

  it('keeps empty states and empty computed signals when telemetry returns empty collections', async () => {
    await initWithTelemetry(makeSummary(), makeMetrics());

    expect(component.budgetList()).toEqual([]);
    expect(component.warningBudgets()).toEqual([]);
    expect(component.modelBreakdown()).toEqual([]);
    expect(component.antigravityEfficiency()).toBeNull();

    expect(findPanel('System- & Prozess-Auslastung')).not.toBeNull();
    expect(host().querySelectorAll('z-alert')).toHaveLength(0);
    expect(host().querySelector('.tel-eff-banner')).toBeNull();
    expect(host().querySelectorAll('z-empty-state')).toHaveLength(2);
    expect(findPanel('Provider-Budgets')?.querySelectorAll('tbody tr')).toHaveLength(0);
    expect(normalizedText(findPanel('Letzte Nutzungs-Einträge'))).toContain(
      'Noch keine Token-Daten erfasst.',
    );
  });

  it('handles failed initial telemetry fetches gracefully without throwing', async () => {
    fixture.detectChanges();

    const summaryReq = httpMock.expectOne('/api/telemetry/summary');
    summaryReq.flush({ error: 'unavailable' }, { status: 500, statusText: 'Server Error' });
    const metricsReq = httpMock.expectOne('/api/telemetry/metrics');
    metricsReq.flush({ error: 'unavailable' }, { status: 500, statusText: 'Server Error' });

    await flushMicrotasks();
    fixture.detectChanges();

    expect(component.summary()).toBeNull();
    expect(findPanel('System- & Prozess-Auslastung')).toBeNull();
    expect(host().querySelectorAll('z-empty-state')).toHaveLength(2);
  });

  it('computes sorted budgets, warning alerts, model breakdown, and antigravity efficiency in loaded state', async () => {
    state.workspaces.set([makeWorkspace('ws-1', 'Zenit Ops')]);

    const recHydrogen = makeRecord({
      timestamp: '2026-12-27T10:00:00Z',
      workspaceId: 'ws-1',
      provider: 'antigravity',
      model: 'hydrogen',
      purpose: 'task',
      agentName: 'backend-engineer',
      taskSummary: 'API-Check',
      jobId: 'job-1',
      contextTokens: 32000,
      inputTokens: 400,
      outputTokens: 200,
      cacheReadTokens: 100,
      cacheWriteTokens: 50,
      totalTokens: 600,
      costUsd: 0.2,
      estimated: false,
      source: 'cli',
    });
    const recNeon = makeRecord({
      timestamp: '2026-12-27T10:05:00Z',
      workspaceId: 'ws-1',
      provider: 'antigravity',
      model: 'neon',
      purpose: 'pipeline',
      agentName: 'architect',
      jobId: 'job-2',
      inputTokens: 150,
      outputTokens: 50,
      totalTokens: 200,
      costUsd: 0.8,
      estimated: true,
      source: 'estimate',
    });
    const recOpus = makeRecord({
      timestamp: '2026-12-27T10:10:00Z',
      workspaceId: 'ws-other',
      provider: 'claude',
      model: 'claude-opus-4',
      purpose: 'verifier',
      jobId: 'job-3',
      inputTokens: 100,
      outputTokens: 100,
      totalTokens: 200,
      costUsd: 1.5,
      estimated: false,
      source: 'cli',
    });

    const loadedSummary = makeSummary({
      todayTokens: 196000,
      todayCostUsd: 38,
      weeklyTokens: 900000,
      weeklyCostUsd: 126.25,
      budgets: {
        gemini: makeBudget({
          provider: 'gemini',
          dailyTokens: 80000,
          dailyTokenLimit: 100000,
          dailyTokenPercent: 80,
          dailyPercent: 80,
          weeklyTokens: 300000,
          weeklyTokenLimit: 1000000,
          weeklyTokenPercent: 30,
          weeklyPercent: 30,
          dailyCostUsd: 12,
          dailyCostLimit: 20,
          dailyCostPercent: 60,
          weeklyCostUsd: 40,
          weeklyCostLimit: 100,
          weeklyCostPercent: 40,
          maxPercent: 80,
          warning: true,
          paused: false,
          reason: 'Tageslimit zu 80 % erreicht.',
        }),
        claude: makeBudget({
          provider: 'claude',
          dailyTokens: 96000,
          dailyCacheTokens: 12000,
          dailyTokenLimit: 100000,
          dailyTokenPercent: 96,
          dailyPercent: 96,
          weeklyTokens: 500000,
          weeklyCacheTokens: 45000,
          weeklyTokenLimit: 1000000,
          weeklyTokenPercent: 50,
          weeklyPercent: 50,
          dailyCostUsd: 24.5,
          dailyCostLimit: 25,
          dailyCostPercent: 98,
          weeklyCostUsd: 80,
          weeklyCostLimit: 120,
          weeklyCostPercent: 67,
          maxPercent: 98,
          warning: true,
          paused: true,
          reason: 'Auto-Pause ab 95 % ausgelöst.',
        }),
        antigravity: makeBudget({
          provider: 'antigravity',
          dailyTokens: 20000,
          dailyTokenLimit: 200000,
          dailyPercent: 10,
          weeklyTokens: 100000,
          weeklyTokenLimit: 1000000,
          weeklyPercent: 10,
          dailyCostUsd: 1.5,
          dailyCostLimit: 25,
          weeklyCostUsd: 6.25,
          weeklyCostLimit: 120,
          maxPercent: 10,
          warning: false,
          paused: false,
          autoPauseAt95: false,
        }),
      },
      byPurpose: [
        {
          purpose: 'task',
          label: 'Kanban-Aufgabe',
          runs: 1,
          inputTokens: 400,
          outputTokens: 200,
          cacheTokens: 150,
          totalTokens: 600,
          costUsd: 0.2,
          sharePct: 60,
        },
      ],
      byAgent: [
        {
          agentName: 'backend-engineer',
          layerId: 'api',
          runs: 1,
          totalTokens: 600,
          costUsd: 0.2,
          sharePct: 60,
        },
      ],
      topRuns: [recHydrogen, recNeon, recOpus],
      recentRecords: [recHydrogen, recNeon, recOpus],
    });

    await initWithTelemetry(loadedSummary, makeMetrics());

    expect(component.budgetList().map((b) => b.provider)).toEqual([
      'antigravity',
      'claude',
      'gemini',
    ]);
    expect(component.warningBudgets().map((b) => b.provider)).toEqual(['claude', 'gemini']);

    expect(component.modelBreakdown()).toEqual([
      {
        key: 'antigravity::hydrogen',
        provider: 'antigravity',
        model: 'hydrogen',
        tier: 'Fast · 4x Quota',
        tierStatus: 'success',
        tierClass: 'tel-bar__fill--fast',
        runs: 1,
        inputTokens: 400,
        outputTokens: 200,
        totalTokens: 600,
        costUsd: 0.2,
        sharePct: 60,
      },
      {
        key: 'claude::claude-opus-4',
        provider: 'claude',
        model: 'claude-opus-4',
        tier: 'Deep',
        tierStatus: 'warning',
        tierClass: 'tel-bar__fill--deep',
        runs: 1,
        inputTokens: 100,
        outputTokens: 100,
        totalTokens: 200,
        costUsd: 1.5,
        sharePct: 20,
      },
      {
        key: 'antigravity::neon',
        provider: 'antigravity',
        model: 'neon',
        tier: 'Planner',
        tierStatus: 'info',
        tierClass: 'tel-bar__fill--planner',
        runs: 1,
        inputTokens: 150,
        outputTokens: 50,
        totalTokens: 200,
        costUsd: 0.8,
        sharePct: 20,
      },
    ]);

    expect(component.antigravityEfficiency()).toEqual({
      totalRuns: 2,
      totalTokens: 800,
      hydrogenRuns: 1,
      hydrogenTokens: 600,
      neonRuns: 1,
      neonTokens: 200,
      hydrogenRunPct: 50,
      hydrogenTokenPct: 75,
      savedQuotaPct: 56,
    });

    const metricNodes = Array.from(host().querySelectorAll('z-metric'));
    expect(metricNodes).toHaveLength(4);
    expect(normalizedText(metricNodes[0])).toContain('2');
    expect(normalizedText(metricNodes[1])).toContain('37,5');
    expect(normalizedText(metricNodes[2])).toContain('4.096');
    expect(normalizedText(metricNodes[3])).toContain('196.000');

    const alerts = Array.from(host().querySelectorAll('z-alert'));
    expect(alerts).toHaveLength(2);
    expect(alerts[0].classList.contains('z-alert--danger')).toBe(true);
    expect(normalizedText(alerts[0])).toContain('Auto-Pause aktiv: claude');
    expect(normalizedText(alerts[0])).toContain('Auto-Pause ab 95 % ausgelöst.');
    expect(alerts[1].classList.contains('z-alert--warning')).toBe(true);
    expect(normalizedText(alerts[1])).toContain('Budget-Warnung: gemini');
    expect(normalizedText(alerts[1])).toContain('Tageslimit zu 80 % erreicht.');

    const budgetRows = Array.from(
      findPanel('Provider-Budgets')?.querySelectorAll('tbody tr') ?? [],
    );
    expect(budgetRows).toHaveLength(3);
    expect(normalizedText(budgetRows[0])).toContain('antigravity');
    expect(normalizedText(budgetRows[0])).not.toContain('Cache-Reads');
    expect(budgetRows[0].querySelector('z-badge')?.classList.contains('z-badge--success')).toBe(
      true,
    );
    expect(normalizedText(budgetRows[1])).toContain('+ 12.000 Cache-Reads');
    expect(normalizedText(budgetRows[1])).toContain('+ 45.000 Cache-Reads');
    expect(budgetRows[1].querySelector('z-badge')?.classList.contains('z-badge--danger')).toBe(
      true,
    );
    expect(budgetRows[2].querySelector('z-badge')?.classList.contains('z-badge--warning')).toBe(
      true,
    );

    const effBanner = host().querySelector('.tel-eff-banner');
    expect(effBanner).not.toBeNull();
    expect(normalizedText(effBanner)).toContain('Geschätzte Quota-Ersparnis: ~56 %');
    expect(normalizedText(effBanner)).toContain('50 % der Läufe (1/2)');
    expect(normalizedText(effBanner)).toContain('75 % der Tokens über Hydrogen');

    const modelRows = Array.from(
      findPanel('Modell- & Quota-Effizienz')?.querySelectorAll('tbody tr') ?? [],
    );
    expect(modelRows).toHaveLength(3);
    expect(normalizedText(modelRows[0])).toContain('hydrogen');
    expect(normalizedText(modelRows[0])).toContain('60,0 %');
    expect(normalizedText(modelRows[1])).toContain('claude-opus-4');
    expect(normalizedText(modelRows[2])).toContain('neon');

    expect(host().querySelectorAll('.tel-attr-card')).toHaveLength(2);
    expect(normalizedText(host().querySelector('.tel-attr-grid'))).toContain('Kanban-Aufgabe');
    expect(normalizedText(host().querySelector('.tel-attr-grid'))).toContain('backend-engineer');
    expect(normalizedText(host().querySelector('.tel-attr-grid'))).toContain('api');

    const topRunRows = Array.from(host().querySelectorAll('.tel-top-runs tbody tr'));
    expect(topRunRows).toHaveLength(3);
    expect(normalizedText(topRunRows[0])).toContain('API-Check');
    expect(normalizedText(topRunRows[0])).toContain('Zenit Ops');
    expect(normalizedText(topRunRows[0])).toContain('~32.000');
    expect(normalizedText(topRunRows[1])).toContain('Multi-Repo Pipeline');
    expect(normalizedText(topRunRows[1])).toContain('–');
    expect(normalizedText(topRunRows[2])).toContain('ws-other');

    const recentRows = Array.from(
      findPanel('Letzte Nutzungs-Einträge')?.querySelectorAll('tbody tr') ?? [],
    );
    expect(recentRows).toHaveLength(3);
    expect(normalizedText(recentRows[0])).toContain('150');
    expect(normalizedText(recentRows[0])).toContain('exakt (cli)');
    expect(normalizedText(recentRows[1])).toContain('geschätzt (estimate)');
    expect(
      recentRows[1].querySelectorAll('z-badge')[1]?.classList.contains('z-badge--warning'),
    ).toBe(true);
  });

  it('reloads summary and metrics when refresh is triggered', async () => {
    await initWithTelemetry(makeSummary({ todayTokens: 100 }), makeMetrics({ activeProcesses: 1 }));
    expect(component.summary()?.todayTokens).toBe(100);

    const refreshPromise = component.refresh();
    await flushTelemetryRequests(
      makeSummary({
        todayTokens: 5500,
        budgets: {
          claude: makeBudget({ provider: 'claude', warning: true }),
        },
        recentRecords: [makeRecord({ provider: 'claude', model: 'claude-opus-4', totalTokens: 5500 })],
      }),
      makeMetrics({ activeProcesses: 4 }),
    );
    await refreshPromise;
    fixture.detectChanges();

    expect(component.summary()?.todayTokens).toBe(5500);
    expect(component.budgetList()).toHaveLength(1);
    expect(component.warningBudgets()).toHaveLength(1);
    expect(component.modelBreakdown()[0].totalTokens).toBe(5500);
    expect(state.systemMetrics()?.activeProcesses).toBe(4);
  });

  it('opens budget editor, skips empty save, saves updates, and handles save errors', async () => {
    const initialBudget = makeBudget({
      provider: 'antigravity',
      dailyTokenLimit: 200000,
      weeklyTokenLimit: 1000000,
      dailyCostLimit: 25,
      weeklyCostLimit: 120,
      autoPauseAt95: false,
    });
    await initWithTelemetry(makeSummary({ budgets: { antigravity: initialBudget } }), makeMetrics());

    await component.saveBudget();
    httpMock.expectNone('/api/telemetry/budgets/antigravity');

    const editBtn = findPanel('Provider-Budgets')?.querySelector<HTMLButtonElement>(
      'tbody tr button',
    );
    editBtn?.click();
    fixture.detectChanges();

    expect(component.editingProvider()).toBe('antigravity');
    expect(component.editDailyTokens).toBe(200000);
    expect(component.editWeeklyTokens).toBe(1000000);
    expect(component.editDailyCost).toBe(25);
    expect(component.editWeeklyCost).toBe(120);
    expect(component.editAutoPause).toBe(false);
    expect(findPanel('Budget-Limits bearbeiten: antigravity')).not.toBeNull();

    component.editDailyTokens = 250000;
    component.editWeeklyTokens = 1200000;
    component.editDailyCost = 30;
    component.editWeeklyCost = 150;
    component.editAutoPause = true;

    const successSave = component.saveBudget();
    const putReq = httpMock.expectOne('/api/telemetry/budgets/antigravity');
    expect(putReq.request.method).toBe('PUT');
    expect(putReq.request.body).toEqual({
      dailyTokenLimit: 250000,
      weeklyTokenLimit: 1200000,
      dailyCostUsd: 30,
      weeklyCostUsd: 150,
      autoPauseAt95: true,
    });
    putReq.flush({ ...initialBudget, dailyTokenLimit: 250000, autoPauseAt95: true });

    await flushMicrotasks();
    await flushTelemetryRequests(
      makeSummary({ budgets: { antigravity: { ...initialBudget, dailyTokenLimit: 250000 } } }),
      makeMetrics(),
    );
    await successSave;
    fixture.detectChanges();

    expect(component.editingProvider()).toBe('');
    expect(findPanel('Budget-Limits bearbeiten:')).toBeNull();
    expect(toastMock.success).toHaveBeenCalledWith('Budget für antigravity aktualisiert.');

    component.editBudget(initialBudget);
    const failedSave = component.saveBudget();
    const failedPut = httpMock.expectOne('/api/telemetry/budgets/antigravity');
    expect(failedPut.request.method).toBe('PUT');
    failedPut.flush({ error: 'failed' }, { status: 500, statusText: 'Internal Server Error' });

    await failedSave;
    expect(component.editingProvider()).toBe('antigravity');
    expect(toastMock.error).toHaveBeenCalledWith('Budget konnte nicht gespeichert werden.');
  });

  it('delegates formatting, purpose labels, workspace lookup, and timestamp helpers', async () => {
    state.workspaces.set([makeWorkspace('ws-1', 'Zenit Ops')]);
    await initWithTelemetry(makeSummary(), makeMetrics());

    expect(component.formatNum(1234.6)).toBe('1.235');
    expect(component.formatDec(12.34)).toBe('12,3');
    expect(component.formatCost(1.2)).toBe('1,20');
    expect(component.purposeLabel('ci_debug')).toBe('GitHub CI-Debug');
    expect(component.purposeLabel(undefined)).toBe('Sonstiges');
    expect(component.workspaceName('ws-1')).toBe('Zenit Ops');
    expect(component.workspaceName('missing')).toBe('missing');

    const ts = '2026-12-27T10:15:30Z';
    expect(component.formatTime(ts)).toBe(new Date(ts).toLocaleString('de-DE'));
  });
});
