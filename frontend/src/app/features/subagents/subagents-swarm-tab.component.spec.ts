import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type {
  SubagentMergeResult,
  SubagentMergeStrategy,
  SubagentRunRecord,
  SubagentWorktreeDiff,
} from '../../core/subagents-api.service';
import { SubagentsSwarmTabComponent } from './subagents-swarm-tab.component';
import { MAX_PARALLEL_SWARM, defaultSwarmLaunchConfig } from './subagents-ui.util';
import type {
  RunFilter,
  SwarmCandidate,
  SwarmLaunchConfig,
  SwarmPresetId,
} from './subagents-ui.util';

interface SwarmTabInputs {
  workspaceAgentsCount: number;
  swarmCandidates: readonly SwarmCandidate[];
  selectedSwarmIds: readonly string[];
  swarmConfig: SwarmLaunchConfig;
  launchingSwarm: boolean;
  runs: readonly SubagentRunRecord[];
  loadingRuns: boolean;
  runFilter: RunFilter;
  cancelingRunId: string;
  loadingDiffRunId: string;
  mergingRunId: string;
  cleaningRunId: string;
  activeDiff: SubagentWorktreeDiff | null;
  mergeStrategies: Record<string, SubagentMergeStrategy>;
  mergeResults: Record<string, SubagentMergeResult>;
  expandedOutputs: ReadonlySet<string>;
  nowTick: number;
}

const FIXED_NOW_MS = new Date('2026-12-27T12:00:00.000Z').getTime();

function makeCandidate(overrides: Partial<SwarmCandidate> = {}): SwarmCandidate {
  return {
    id: 'security-auditor',
    title: 'Security Auditor',
    description: 'Prüft OWASP und Auth-Grenzen',
    category: 'security',
    icon: 'shield',
    access: 'read-only',
    model: 'gemini-4-hydrogen',
    effort: 'high',
    defaultPrompt: 'Audit starten',
    worktree: false,
    installed: true,
    ...overrides,
  };
}

function makeSwarmConfig(overrides: Partial<SwarmLaunchConfig> = {}): SwarmLaunchConfig {
  return {
    ...defaultSwarmLaunchConfig(),
    ...overrides,
  };
}

function makeRun(overrides: Partial<SubagentRunRecord> = {}): SubagentRunRecord {
  return {
    id: 'run-1',
    jobId: 'job-1',
    workspaceId: 'ws-1',
    spanId: 'span-1',
    subagentId: 'security-auditor',
    subagentTitle: 'Security Auditor',
    access: 'worktree-write',
    repoPath: '/repo/zenit-ops',
    workDir: '/repo/zenit-ops/.worktrees/run-1',
    provider: 'antigravity',
    model: 'gemini-4-hydrogen',
    effort: 'high',
    prompt: 'Audit auth middleware and routes',
    status: 'COMPLETED',
    createdAt: '2026-12-27T11:55:00.000Z',
    startedAt: '2026-12-27T11:55:05.000Z',
    finishedAt: '2026-12-27T11:56:05.000Z',
    runtimeSec: 60,
    ...overrides,
  };
}

function makeMergeResult(overrides: Partial<SubagentMergeResult> = {}): SubagentMergeResult {
  return {
    runId: 'run-1',
    subagentId: 'security-auditor',
    repoPath: '/repo/zenit-ops',
    sourceBranch: 'agent/run-1',
    targetBranch: 'main',
    strategy: 'no-ff',
    commitSha: 'abc1234',
    merged: true,
    ...overrides,
  };
}

function makeWorktreeDiff(overrides: Partial<SubagentWorktreeDiff> = {}): SubagentWorktreeDiff {
  return {
    runId: 'run-wt',
    subagentId: 'security-auditor',
    workspaceId: 'ws-1',
    repoPath: '/repo/zenit-ops',
    workDir: '/repo/zenit-ops/.worktrees/run-wt',
    branch: 'agent/run-wt',
    baseBranch: 'main',
    commitCount: 1,
    changedFiles: [{ status: 'M', path: 'internal/server/routes.go' }],
    diffStat: '1 file changed, 2 insertions(+), 1 deletion(-)',
    diff: [
      'diff --git a/internal/server/routes.go b/internal/server/routes.go',
      '@@ -10,1 +10,2 @@',
      '-oldLine()',
      '+newLine()',
    ].join('\n'),
    hasChanges: true,
    reviewSafe: true,
    ...overrides,
  };
}

function makeDefaultInputs(overrides: Partial<SwarmTabInputs> = {}): SwarmTabInputs {
  return {
    workspaceAgentsCount: 0,
    swarmCandidates: [],
    selectedSwarmIds: [],
    swarmConfig: makeSwarmConfig(),
    launchingSwarm: false,
    runs: [],
    loadingRuns: false,
    runFilter: 'all',
    cancelingRunId: '',
    loadingDiffRunId: '',
    mergingRunId: '',
    cleaningRunId: '',
    activeDiff: null,
    mergeStrategies: {},
    mergeResults: {},
    expandedOutputs: new Set<string>(),
    nowTick: FIXED_NOW_MS,
    ...overrides,
  };
}

function requireElement<T extends Element>(el: T | null, description: string): T {
  expect(el, description).not.toBeNull();
  if (!el) {
    throw new Error(`Expected element to exist: ${description}`);
  }
  return el;
}

function findButtonByText(root: ParentNode, label: string): HTMLButtonElement | undefined {
  return Array.from(root.querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
    (btn.textContent ?? '').includes(label),
  );
}

function requireButton(root: ParentNode, label: string): HTMLButtonElement {
  const button = findButtonByText(root, label);
  expect(button, `button "${label}"`).toBeDefined();
  if (!button) {
    throw new Error(`Expected button "${label}" to exist`);
  }
  return button;
}

describe('SubagentsSwarmTabComponent', () => {
  let fixture: ComponentFixture<SubagentsSwarmTabComponent>;
  let component: SubagentsSwarmTabComponent;

  const root = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getEl = <T extends Element>(selector: string): T | null => root().querySelector<T>(selector);

  const getAll = <T extends Element>(selector: string): T[] =>
    Array.from(root().querySelectorAll<T>(selector));

  function applyInputs(overrides: Partial<SwarmTabInputs> = {}): void {
    const next = makeDefaultInputs(overrides);
    fixture.componentRef.setInput('workspaceAgentsCount', next.workspaceAgentsCount);
    fixture.componentRef.setInput('swarmCandidates', next.swarmCandidates);
    fixture.componentRef.setInput('selectedSwarmIds', next.selectedSwarmIds);
    fixture.componentRef.setInput('swarmConfig', next.swarmConfig);
    fixture.componentRef.setInput('launchingSwarm', next.launchingSwarm);
    fixture.componentRef.setInput('runs', next.runs);
    fixture.componentRef.setInput('loadingRuns', next.loadingRuns);
    fixture.componentRef.setInput('runFilter', next.runFilter);
    fixture.componentRef.setInput('cancelingRunId', next.cancelingRunId);
    fixture.componentRef.setInput('loadingDiffRunId', next.loadingDiffRunId);
    fixture.componentRef.setInput('mergingRunId', next.mergingRunId);
    fixture.componentRef.setInput('cleaningRunId', next.cleaningRunId);
    fixture.componentRef.setInput('activeDiff', next.activeDiff);
    fixture.componentRef.setInput('mergeStrategies', next.mergeStrategies);
    fixture.componentRef.setInput('mergeResults', next.mergeResults);
    fixture.componentRef.setInput('expandedOutputs', next.expandedOutputs);
    fixture.componentRef.setInput('nowTick', next.nowTick);
    fixture.detectChanges();
  }

  function getModelPresetButtons(): HTMLButtonElement[] {
    const strips = getAll<HTMLElement>('.sa-preset-strip');
    const modelStrip = strips.find((strip) =>
      (strip.textContent ?? '').includes('Modell-Override Schnellwahl:'),
    );
    expect(modelStrip, 'model preset strip').toBeDefined();
    if (!modelStrip) {
      throw new Error('Expected model preset strip to exist');
    }
    return Array.from(modelStrip.querySelectorAll<HTMLButtonElement>('button[aria-pressed]'));
  }

  function getStatusFilterPills(): HTMLButtonElement[] {
    return getAll<HTMLButtonElement>('.sa-filter-pills button.sa-pill');
  }

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [SubagentsSwarmTabComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(SubagentsSwarmTabComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    fixture.destroy();
    vi.restoreAllMocks();
  });

  describe('creation, empty states, and counters', () => {
    it('renders empty states, neutral counters, and disabled launch button with no candidates or runs', () => {
      applyInputs();

      expect(component).toBeTruthy();
      expect(component.activeRunsCount()).toBe(0);
      expect(component.completedRunsCount()).toBe(0);
      expect(component.failedRunsCount()).toBe(0);
      expect(component.worktreeRunsCount()).toBe(0);
      expect(component.hasActiveRuns()).toBe(false);

      const emptyStates = getAll<HTMLElement>('z-empty-state');
      expect(emptyStates).toHaveLength(2);
      expect(emptyStates[0].textContent).toContain('Keine Spezialisten verfügbar');
      expect(emptyStates[1].textContent).toContain('Keine Subagent-Läufe vorhanden');

      const parallelBadge = requireElement(
        getAll<HTMLElement>('z-badge').find((badge) =>
          (badge.textContent ?? '').includes('parallel aktiv'),
        ) ?? null,
        'parallel active badge',
      );
      expect(parallelBadge.textContent?.trim()).toBe(`0 / ${MAX_PARALLEL_SWARM} parallel aktiv`);
      expect(parallelBadge.classList.contains('z-badge--success')).toBe(true);
      expect(root().textContent).not.toContain('Auto-Refresh 3s');

      const launchBtn = requireButton(root(), 'Ausgewählte parallel starten (0)');
      expect(launchBtn.disabled).toBe(true);
    });

    it('computes active/completed/failed/worktree counts and escalates parallel badge status', () => {
      const runs: SubagentRunRecord[] = [
        makeRun({ id: 'r-queued', status: 'QUEUED', usingWorktree: true, worktreeCleaned: false }),
        makeRun({ id: 'r-running', status: 'RUNNING', usingWorktree: true, worktreeCleaned: true }),
        makeRun({ id: 'r-done', status: 'COMPLETED', usingWorktree: true, worktreeCleaned: false }),
        makeRun({ id: 'r-failed', status: 'FAILED' }),
        makeRun({ id: 'r-canceled', status: 'CANCELED' }),
      ];

      applyInputs({ runs, loadingRuns: true });

      expect(component.activeRunsCount()).toBe(2);
      expect(component.completedRunsCount()).toBe(1);
      expect(component.failedRunsCount()).toBe(2);
      expect(component.worktreeRunsCount()).toBe(2);
      expect(component.hasActiveRuns()).toBe(true);
      expect(root().textContent).toContain('Auto-Refresh 3s');

      const activeBadge = requireElement(
        getAll<HTMLElement>('z-badge').find((badge) =>
          (badge.textContent ?? '').includes('2 / 32 parallel aktiv'),
        ) ?? null,
        'active parallel badge',
      );
      expect(activeBadge.classList.contains('z-badge--info')).toBe(true);

      const refreshBtn = requireButton(root(), 'Aktualisieren');
      expect(refreshBtn.getAttribute('aria-busy')).toBe('true');

      const saturatedRuns = Array.from({ length: MAX_PARALLEL_SWARM }, (_, idx) =>
        makeRun({ id: `r-sat-${idx}`, status: 'RUNNING' }),
      );
      applyInputs({ runs: saturatedRuns });

      const saturatedBadge = requireElement(
        getAll<HTMLElement>('z-badge').find((badge) =>
          (badge.textContent ?? '').includes(`${MAX_PARALLEL_SWARM} / ${MAX_PARALLEL_SWARM} parallel aktiv`),
        ) ?? null,
        'saturated parallel badge',
      );
      expect(saturatedBadge.classList.contains('z-badge--danger')).toBe(true);
    });

    it('emits refreshRuns(true) when clicking Aktualisieren', () => {
      const refreshSpy = vi.fn<(force: boolean) => void>();
      component.refreshRuns.subscribe(refreshSpy);
      applyInputs();

      requireButton(root(), 'Aktualisieren').click();
      expect(refreshSpy).toHaveBeenCalledTimes(1);
      expect(refreshSpy).toHaveBeenCalledWith(true);
    });
  });

  describe('swarm presets and candidate selection', () => {
    it('emits selectPreset, clearSelection, and toggleSelection for candidate cards', () => {
      const presetSpy = vi.fn<(preset: SwarmPresetId) => void>();
      const clearSpy = vi.fn<() => void>();
      const toggleSpy = vi.fn<(ev: { id: string; checked: boolean }) => void>();
      component.selectPreset.subscribe(presetSpy);
      component.clearSelection.subscribe(clearSpy);
      component.toggleSelection.subscribe(toggleSpy);

      applyInputs({
        workspaceAgentsCount: 3,
        swarmCandidates: [
          makeCandidate({ id: 'security-auditor', title: 'Security Auditor', installed: true }),
          makeCandidate({ id: 'api-architect', title: 'API Architect', installed: false }),
        ],
        selectedSwarmIds: ['security-auditor'],
      });

      const cards = getAll<HTMLElement>('.sa-swarm-card');
      expect(cards).toHaveLength(2);
      expect(cards[0].classList.contains('sa-swarm-card--selected')).toBe(true);
      expect(cards[0].textContent).not.toContain('Auto-Install');
      expect(cards[1].classList.contains('sa-swarm-card--selected')).toBe(false);
      expect(cards[1].textContent).toContain('Auto-Install');

      requireButton(root(), 'Voll-Audit: Security + Qualität + Perf + UI + API').click();
      requireButton(root(), 'Qualität + Tests + Refactoring').click();
      requireButton(root(), 'Alle installierten (3)').click();
      requireButton(root(), 'Auswahl leeren').click();

      expect(presetSpy.mock.calls.map(([p]) => p)).toEqual([
        'full-audit',
        'quality-tests',
        'installed',
      ]);
      expect(clearSpy).toHaveBeenCalledTimes(1);

      const secondCheckbox = requireElement(
        getEl<HTMLInputElement>('input[aria-label="API Architect für Parallel-Swarm auswählen"]'),
        'API Architect checkbox',
      );
      secondCheckbox.checked = true;
      secondCheckbox.dispatchEvent(new Event('change'));
      fixture.detectChanges();

      expect(toggleSpy).toHaveBeenCalledWith({ id: 'api-architect', checked: true });

      const firstCheckbox = requireElement(
        getEl<HTMLInputElement>('input[aria-label="Security Auditor für Parallel-Swarm auswählen"]'),
        'Security Auditor checkbox',
      );
      firstCheckbox.checked = false;
      firstCheckbox.dispatchEvent(new Event('change'));
      fixture.detectChanges();

      expect(toggleSpy).toHaveBeenCalledWith({ id: 'security-auditor', checked: false });
    });
  });

  describe('model preset pill toggles (aria-pressed)', () => {
    it('reflects active model preset via aria-pressed and primary/secondary button styling', () => {
      applyInputs({
        swarmConfig: makeSwarmConfig({
          provider: 'antigravity',
          model: 'gemini-4-hydrogen',
          effort: 'high',
        }),
      });

      let buttons = getModelPresetButtons();
      expect(buttons).toHaveLength(3);
      expect(buttons.map((b) => b.getAttribute('aria-pressed'))).toEqual(['true', 'false', 'false']);
      expect(buttons[0].classList.contains('z-btn--primary')).toBe(true);
      expect(buttons[1].classList.contains('z-btn--secondary')).toBe(true);
      expect(buttons[2].classList.contains('z-btn--secondary')).toBe(true);
      expect(findButtonByText(root(), 'Spec-Standard')).toBeDefined();

      applyInputs({
        swarmConfig: makeSwarmConfig({
          provider: 'antigravity',
          model: 'gemini-4-neon',
          effort: 'high',
        }),
      });
      buttons = getModelPresetButtons();
      expect(buttons.map((b) => b.getAttribute('aria-pressed'))).toEqual(['false', 'true', 'false']);
      expect(buttons[1].classList.contains('z-btn--primary')).toBe(true);

      applyInputs({
        swarmConfig: makeSwarmConfig({
          provider: 'antigravity',
          model: 'gemini-4-neon-xhigh',
          effort: 'low',
        }),
      });
      buttons = getModelPresetButtons();
      expect(buttons.map((b) => b.getAttribute('aria-pressed'))).toEqual(['false', 'false', 'true']);
      expect(buttons[2].classList.contains('z-btn--primary')).toBe(true);

      applyInputs({
        swarmConfig: makeSwarmConfig({
          provider: '',
          model: '',
          effort: '',
        }),
      });
      buttons = getModelPresetButtons();
      expect(buttons.map((b) => b.getAttribute('aria-pressed'))).toEqual(['false', 'false', 'false']);
      expect(findButtonByText(root(), 'Spec-Standard')).toBeUndefined();
    });

    it('emits merged swarmConfigChange when selecting or resetting model presets', () => {
      const configSpy = vi.fn<(cfg: SwarmLaunchConfig) => void>();
      component.swarmConfigChange.subscribe(configSpy);

      const baseConfig = makeSwarmConfig({
        provider: 'antigravity',
        model: 'gemini-4-hydrogen',
        effort: 'high',
        prompt: 'Focus on security',
        keepWorktree: false,
      });
      applyInputs({ swarmConfig: baseConfig });

      const buttons = getModelPresetButtons();
      buttons[1].click();
      buttons[2].click();
      buttons[0].click();
      requireButton(root(), 'Spec-Standard').click();

      expect(configSpy.mock.calls.map(([cfg]) => cfg)).toEqual([
        { ...baseConfig, provider: 'antigravity', model: 'gemini-4-neon', effort: 'high' },
        { ...baseConfig, provider: 'antigravity', model: 'gemini-4-neon-xhigh', effort: '' },
        { ...baseConfig, provider: 'antigravity', model: 'gemini-4-hydrogen', effort: 'high' },
        { ...baseConfig, provider: '', model: '', effort: '' },
      ]);
    });
  });

  describe('status filter pill toggles (aria-pressed)', () => {
    it('updates aria-pressed, active class, counts, filtered runs, and emits runFilterChange', () => {
      const filterSpy = vi.fn<(filter: RunFilter) => void>();
      component.runFilterChange.subscribe(filterSpy);

      const runs: SubagentRunRecord[] = [
        makeRun({ id: 'r-run', status: 'RUNNING', usingWorktree: false }),
        makeRun({ id: 'r-done', status: 'COMPLETED', usingWorktree: true, worktreeCleaned: false }),
        makeRun({ id: 'r-fail', status: 'FAILED', usingWorktree: true, worktreeCleaned: true }),
        makeRun({ id: 'r-cancel', status: 'CANCELED', usingWorktree: false }),
      ];

      applyInputs({ runs, runFilter: 'all' });

      const group = requireElement(
        getEl<HTMLElement>('.sa-filter-pills[role="group"]'),
        'status filter group',
      );
      expect(group.getAttribute('aria-label')).toBe('Läufe nach Status filtern');

      const expectedLabels = [
        'Alle (4)',
        'Aktiv (1)',
        'Abgeschlossen (1)',
        'Fehlgeschlagen (2)',
        'Mit Worktree (1)',
      ];
      let pills = getStatusFilterPills();
      expect(pills.map((p) => p.textContent?.trim())).toEqual(expectedLabels);
      expect(pills.map((p) => p.getAttribute('aria-pressed'))).toEqual([
        'true',
        'false',
        'false',
        'false',
        'false',
      ]);
      expect(pills[0].classList.contains('sa-pill--active')).toBe(true);
      expect(getAll<HTMLElement>('article.sa-run-card')).toHaveLength(4);

      const filters: readonly RunFilter[] = ['all', 'active', 'completed', 'failed', 'worktree'];
      filters.forEach((_, idx) => {
        pills[idx].click();
      });
      expect(filterSpy.mock.calls.map(([f]) => f)).toEqual(filters);

      const expectedCardsByFilter: ReadonlyArray<{ filter: RunFilter; ids: readonly string[] }> = [
        { filter: 'active', ids: ['r-run'] },
        { filter: 'completed', ids: ['r-done'] },
        { filter: 'failed', ids: ['r-fail', 'r-cancel'] },
        { filter: 'worktree', ids: ['r-done'] },
      ];

      expectedCardsByFilter.forEach(({ filter, ids }, idx) => {
        applyInputs({ runs, runFilter: filter });
        pills = getStatusFilterPills();
        expect(pills.map((p) => p.getAttribute('aria-pressed'))).toEqual(
          filters.map((candidate) => String(candidate === filter)),
        );
        expect(pills[idx + 1].classList.contains('sa-pill--active')).toBe(true);
        expect(component.filteredRuns().map((r) => r.id)).toEqual(ids);
        expect(getAll<HTMLElement>('article.sa-run-card')).toHaveLength(ids.length);
      });
    });
  });

  describe('run error and merge success alerts', () => {
    it('renders role="alert" for run.error and omits it when error is absent', () => {
      applyInputs({
        runs: [
          makeRun({ id: 'r-ok', status: 'COMPLETED', error: undefined }),
          makeRun({ id: 'r-err', status: 'FAILED', error: 'Provider timeout after 120s' }),
        ],
      });

      const alerts = getAll<HTMLElement>('z-alert[role="alert"]');
      expect(alerts).toHaveLength(1);
      expect(alerts[0].classList.contains('z-alert--danger')).toBe(true);
      expect(alerts[0].getAttribute('title')).toBeNull();
      expect(alerts[0].querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'Fehler im Subagent-Lauf',
      );
      expect(alerts[0].querySelector('.z-alert__body')?.textContent?.trim()).toBe(
        'Provider timeout after 120s',
      );
    });

    it('renders role="status" with aria-live="polite" for mergeResults with message or fallback', () => {
      applyInputs({
        runs: [
          makeRun({ id: 'r-msg', status: 'COMPLETED' }),
          makeRun({ id: 'r-fallback', status: 'COMPLETED' }),
          makeRun({ id: 'r-none', status: 'COMPLETED' }),
        ],
        mergeResults: {
          'r-msg': makeMergeResult({
            runId: 'r-msg',
            targetBranch: 'main',
            strategy: 'squash',
            message: 'Cleanly squashed 2 commits.',
          }),
          'r-fallback': makeMergeResult({
            runId: 'r-fallback',
            targetBranch: 'develop',
            strategy: 'no-ff',
            message: undefined,
            commitSha: 'deadbeef',
          }),
        },
      });

      const statuses = getAll<HTMLElement>('z-alert[role="status"]');
      expect(statuses).toHaveLength(2);

      expect(statuses[0].getAttribute('aria-live')).toBe('polite');
      expect(statuses[0].classList.contains('z-alert--success')).toBe(true);
      expect(statuses[0].querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'In main gemergt (squash)',
      );
      expect(statuses[0].querySelector('.z-alert__body')?.textContent?.trim()).toBe(
        'Cleanly squashed 2 commits.',
      );

      expect(statuses[1].getAttribute('aria-live')).toBe('polite');
      expect(statuses[1].classList.contains('z-alert--success')).toBe(true);
      expect(statuses[1].querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'In develop gemergt (no-ff)',
      );
      expect(statuses[1].querySelector('.z-alert__body')?.textContent?.trim()).toBe(
        'Commit deadbeef erfolgreich übernommen.',
      );
    });
  });

  describe('report expand/collapse (aria-expanded / aria-controls)', () => {
    it('toggles summary vs full output with matching aria-expanded and aria-controls and emits toggleOutputExpanded', () => {
      const toggleSpy = vi.fn<(runId: string) => void>();
      component.toggleOutputExpanded.subscribe(toggleSpy);

      const run = makeRun({
        id: 'run-report',
        subagentTitle: 'Security Auditor',
        summary: 'Short summary',
        output: 'Line 1\nLine 2 full audit report',
      });

      applyInputs({ runs: [run], expandedOutputs: new Set<string>() });

      expect(getEl<HTMLElement>('.sa-run-summary')?.textContent?.trim()).toBe('Short summary');
      expect(getEl<HTMLElement>('#sa-run-output-run-report')).toBeNull();

      let toggleBtn = requireButton(root(), 'Vollständigen Bericht anzeigen');
      expect(toggleBtn.getAttribute('aria-expanded')).toBe('false');
      expect(toggleBtn.getAttribute('aria-controls')).toBeNull();
      expect(toggleBtn.getAttribute('aria-label')).toBe(
        'Vollständigen Bericht anzeigen: Security Auditor (run-report)',
      );

      toggleBtn.click();
      expect(toggleSpy).toHaveBeenCalledTimes(1);
      expect(toggleSpy).toHaveBeenCalledWith('run-report');

      applyInputs({ runs: [run], expandedOutputs: new Set<string>(['run-report']) });

      expect(getEl<HTMLElement>('.sa-run-summary')).toBeNull();
      const outputPre = requireElement(
        getEl<HTMLPreElement>('pre#sa-run-output-run-report'),
        'expanded output pre',
      );
      expect(outputPre.textContent).toBe('Line 1\nLine 2 full audit report');
      expect(outputPre.getAttribute('tabindex')).toBe('0');

      toggleBtn = requireButton(root(), 'Ausgabe einklappen');
      expect(toggleBtn.getAttribute('aria-expanded')).toBe('true');
      expect(toggleBtn.getAttribute('aria-controls')).toBe('sa-run-output-run-report');
      expect(toggleBtn.getAttribute('aria-label')).toBe(
        'Ausgabe einklappen: Security Auditor (run-report)',
      );
    });

    it('hides the expand button when output matches summary or is absent', () => {
      applyInputs({
        runs: [
          makeRun({ id: 'r-same', summary: 'Identical', output: 'Identical' }),
          makeRun({ id: 'r-summary-only', summary: 'Only summary', output: undefined }),
        ],
        expandedOutputs: new Set<string>(),
      });

      expect(getAll<HTMLButtonElement>('button[aria-expanded]')).toHaveLength(0);
      expect(getAll<HTMLElement>('.sa-run-summary').map((el) => el.textContent?.trim())).toEqual([
        'Identical',
        'Only summary',
      ]);
    });
  });

  describe('spawn, cancel, diff, merge, and cleanup outputs', () => {
    it('emits launchSwarm on button click and Ctrl/Cmd+Enter, and guards empty or launching states', () => {
      const launchSpy = vi.fn<() => void>();
      const configSpy = vi.fn<(cfg: SwarmLaunchConfig) => void>();
      component.launchSwarm.subscribe(launchSpy);
      component.swarmConfigChange.subscribe(configSpy);

      applyInputs({
        selectedSwarmIds: ['security-auditor', 'code-quality'],
        launchingSwarm: false,
      });

      const launchBtn = requireButton(root(), 'Ausgewählte parallel starten (2)');
      expect(launchBtn.disabled).toBe(false);
      launchBtn.click();
      expect(launchSpy).toHaveBeenCalledTimes(1);

      const promptArea = requireElement(
        getEl<HTMLTextAreaElement>('textarea#swarm-prompt'),
        'swarm prompt textarea',
      );
      const ctrlEnter = new KeyboardEvent('keydown', {
        key: 'Enter',
        ctrlKey: true,
        cancelable: true,
      });
      promptArea.dispatchEvent(ctrlEnter);
      expect(ctrlEnter.defaultPrevented).toBe(true);
      expect(launchSpy).toHaveBeenCalledTimes(2);

      const metaEnter = new KeyboardEvent('keydown', {
        key: 'Enter',
        metaKey: true,
        cancelable: true,
      });
      promptArea.dispatchEvent(metaEnter);
      expect(metaEnter.defaultPrevented).toBe(true);
      expect(launchSpy).toHaveBeenCalledTimes(3);

      const plainEnter = new KeyboardEvent('keydown', {
        key: 'Enter',
        cancelable: true,
      });
      promptArea.dispatchEvent(plainEnter);
      expect(plainEnter.defaultPrevented).toBe(false);
      expect(launchSpy).toHaveBeenCalledTimes(3);

      const keepWorktreeLabel = requireElement(
        getAll<HTMLLabelElement>('label.z-check').find((label) =>
          (label.textContent ?? '').includes('Worktrees für Diff & Merge behalten'),
        ) ?? null,
        'keepWorktree label',
      );
      const keepWorktreeInput = requireElement(
        keepWorktreeLabel.querySelector<HTMLInputElement>('input[type="checkbox"]'),
        'keepWorktree checkbox',
      );
      keepWorktreeInput.checked = false;
      keepWorktreeInput.dispatchEvent(new Event('change'));
      expect(configSpy).toHaveBeenCalledWith({
        ...makeSwarmConfig(),
        keepWorktree: false,
      });

      applyInputs({
        selectedSwarmIds: ['security-auditor'],
        launchingSwarm: true,
      });
      const busyLaunchBtn = requireButton(root(), 'Ausgewählte parallel starten (1)');
      expect(busyLaunchBtn.getAttribute('aria-busy')).toBe('true');
      busyLaunchBtn.click();
      const blockedCtrlEnter = new KeyboardEvent('keydown', {
        key: 'Enter',
        ctrlKey: true,
        cancelable: true,
      });
      promptArea.dispatchEvent(blockedCtrlEnter);
      expect(blockedCtrlEnter.defaultPrevented).toBe(true);
      expect(launchSpy).toHaveBeenCalledTimes(3);

      applyInputs({
        selectedSwarmIds: [],
        launchingSwarm: false,
      });
      const disabledBtn = requireButton(root(), 'Ausgewählte parallel starten (0)');
      expect(disabledBtn.disabled).toBe(true);
      disabledBtn.click();
      promptArea.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'Enter', ctrlKey: true, cancelable: true }),
      );
      expect(launchSpy).toHaveBeenCalledTimes(3);
    });

    it('emits cancelRun only for active runs and marks cancelingRunId as busy', () => {
      const cancelSpy = vi.fn<(runId: string) => void>();
      component.cancelRun.subscribe(cancelSpy);

      applyInputs({
        runs: [
          makeRun({ id: 'run-active', status: 'RUNNING', subagentTitle: 'Security Auditor' }),
          makeRun({ id: 'run-queued', status: 'QUEUED', subagentTitle: 'API Architect' }),
          makeRun({ id: 'run-done', status: 'COMPLETED', subagentTitle: 'Code Quality' }),
        ],
        cancelingRunId: 'run-queued',
      });

      const activeCancelBtn = requireElement(
        getEl<HTMLButtonElement>('button[aria-label="Abbrechen: Security Auditor (run-active)"]'),
        'active cancel button',
      );
      const queuedCancelBtn = requireElement(
        getEl<HTMLButtonElement>('button[aria-label="Abbrechen: API Architect (run-queued)"]'),
        'queued cancel button',
      );
      expect(getEl('button[aria-label="Abbrechen: Code Quality (run-done)"]')).toBeNull();
      expect(activeCancelBtn.getAttribute('aria-busy')).toBeNull();
      expect(queuedCancelBtn.getAttribute('aria-busy')).toBe('true');

      activeCancelBtn.click();
      expect(cancelSpy).toHaveBeenCalledTimes(1);
      expect(cancelSpy).toHaveBeenCalledWith('run-active');
    });

    it('emits diff, mergeStrategyChange, mergeWorktree, and cleanupWorktree from run cards', async () => {
      const diffSpy = vi.fn<(runId: string) => void>();
      const strategySpy = vi.fn<(ev: { runId: string; strategy: string }) => void>();
      const mergeSpy = vi.fn<(runId: string) => void>();
      const cleanupSpy = vi.fn<(runId: string) => void>();
      component.openWorktreeDiff.subscribe(diffSpy);
      component.mergeStrategyChange.subscribe(strategySpy);
      component.mergeWorktree.subscribe(mergeSpy);
      component.cleanupWorktree.subscribe(cleanupSpy);

      applyInputs({
        runs: [
          makeRun({
            id: 'run-active-wt',
            status: 'RUNNING',
            subagentTitle: 'Active Agent',
            usingWorktree: true,
            worktreeCleaned: false,
          }),
          makeRun({
            id: 'run-done-wt',
            status: 'COMPLETED',
            subagentTitle: 'Done Agent',
            usingWorktree: true,
            worktreeCleaned: false,
          }),
          makeRun({
            id: 'run-cleaned',
            status: 'COMPLETED',
            subagentTitle: 'Cleaned Agent',
            usingWorktree: true,
            worktreeCleaned: true,
          }),
        ],
        mergeStrategies: { 'run-done-wt': 'ff-only' },
        loadingDiffRunId: 'run-active-wt',
        mergingRunId: '',
        cleaningRunId: '',
      });
      await fixture.whenStable();
      fixture.detectChanges();

      expect(component.getMergeStrategy('run-done-wt')).toBe('ff-only');
      expect(component.getMergeStrategy('run-missing')).toBe('no-ff');

      // Active worktree run exposes diff button only, not merge/cleanup controls.
      const activeDiffBtn = requireElement(
        getEl<HTMLButtonElement>('button[aria-label="Worktree-Diff ansehen: Active Agent (run-active-wt)"]'),
        'active worktree diff button',
      );
      expect(activeDiffBtn.getAttribute('aria-busy')).toBe('true');
      expect(
        getEl('button[aria-label="In Main mergen: Active Agent (run-active-wt)"]'),
      ).toBeNull();
      expect(
        getEl('button[aria-label="Worktree aufräumen: Active Agent (run-active-wt)"]'),
      ).toBeNull();

      // Cleaned worktree hides diff/merge/cleanup controls and renders neutral badge.
      expect(root().textContent).toContain('Worktree aufgeräumt');
      expect(
        getEl('button[aria-label="Worktree-Diff ansehen: Cleaned Agent (run-cleaned)"]'),
      ).toBeNull();

      const doneDiffBtn = requireElement(
        getEl<HTMLButtonElement>('button[aria-label="Worktree-Diff ansehen: Done Agent (run-done-wt)"]'),
        'done worktree diff button',
      );
      doneDiffBtn.click();
      expect(diffSpy).toHaveBeenCalledWith('run-done-wt');

      const strategySelect = requireElement(
        getEl<HTMLSelectElement>('select[aria-label="Merge-Strategie für Done Agent (run-done-wt)"]'),
        'done merge strategy select',
      );
      expect(strategySelect.value).toBe('ff-only');
      strategySelect.value = 'squash';
      strategySelect.dispatchEvent(new Event('change'));
      fixture.detectChanges();
      expect(strategySpy).toHaveBeenCalledWith({ runId: 'run-done-wt', strategy: 'squash' });

      const mergeBtn = requireElement(
        getEl<HTMLButtonElement>('button[aria-label="In Main mergen: Done Agent (run-done-wt)"]'),
        'done merge button',
      );
      mergeBtn.click();
      expect(mergeSpy).toHaveBeenCalledWith('run-done-wt');

      const cleanupBtn = requireElement(
        getEl<HTMLButtonElement>('button[aria-label="Worktree aufräumen: Done Agent (run-done-wt)"]'),
        'done cleanup button',
      );
      cleanupBtn.click();
      expect(cleanupSpy).toHaveBeenCalledWith('run-done-wt');

      applyInputs({
        runs: [
          makeRun({
            id: 'run-done-wt',
            status: 'COMPLETED',
            subagentTitle: 'Done Agent',
            usingWorktree: true,
            worktreeCleaned: false,
          }),
        ],
        mergingRunId: 'run-done-wt',
        cleaningRunId: 'run-done-wt',
      });
      expect(
        getEl('button[aria-label="In Main mergen: Done Agent (run-done-wt)"]')?.getAttribute(
          'aria-busy',
        ),
      ).toBe('true');
      expect(
        getEl('button[aria-label="Worktree aufräumen: Done Agent (run-done-wt)"]')?.getAttribute(
          'aria-busy',
        ),
      ).toBe('true');
    });

    it('forwards mergeStrategyChange, mergeWorktree, cleanupWorktree, and closeDiffPanel from activeDiff viewer', async () => {
      const strategySpy = vi.fn<(ev: { runId: string; strategy: string }) => void>();
      const mergeSpy = vi.fn<(runId: string) => void>();
      const cleanupSpy = vi.fn<(runId: string) => void>();
      const closeSpy = vi.fn<() => void>();
      component.mergeStrategyChange.subscribe(strategySpy);
      component.mergeWorktree.subscribe(mergeSpy);
      component.cleanupWorktree.subscribe(cleanupSpy);
      component.closeDiffPanel.subscribe(closeSpy);

      applyInputs({
        activeDiff: makeWorktreeDiff({ runId: 'run-wt' }),
        mergeStrategies: { 'run-wt': 'no-ff' },
      });
      await fixture.whenStable();
      fixture.detectChanges();

      const diffHost = requireElement(
        getEl<HTMLElement>('app-subagent-worktree-diff'),
        'worktree diff component',
      );
      const strategySelect = requireElement(
        diffHost.querySelector<HTMLSelectElement>('select[aria-label="Merge-Strategie für Worktree"]'),
        'diff panel merge strategy select',
      );
      strategySelect.value = 'squash';
      strategySelect.dispatchEvent(new Event('change'));
      fixture.detectChanges();

      requireButton(diffHost, 'In Main mergen').click();
      requireButton(diffHost, 'Worktree aufräumen').click();
      requireButton(diffHost, 'Schließen').click();

      expect(strategySpy).toHaveBeenCalledWith({ runId: 'run-wt', strategy: 'squash' });
      expect(mergeSpy).toHaveBeenCalledWith('run-wt');
      expect(cleanupSpy).toHaveBeenCalledWith('run-wt');
      expect(closeSpy).toHaveBeenCalledTimes(1);
    });
  });
});
