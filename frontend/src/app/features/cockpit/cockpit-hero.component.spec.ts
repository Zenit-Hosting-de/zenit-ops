import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type {
  ContextPressure,
  HandoffRecord,
  Job,
  PipelineRun,
  Workspace,
  WorkspaceAuditReport,
} from '../../core/models';
import type { SelfDevRun, SelfDevStatus } from '../../core/selfdev.models';
import type { SetupGap } from './cockpit-ui.util';
import { CockpitHeroComponent } from './cockpit-hero.component';

function makeJob(overrides: Partial<Job> = {}): Job {
  return {
    id: 'job-1',
    workspaceId: 'ws-1',
    workspacePath: '/repos/zenit-ops',
    provider: 'antigravity',
    agentName: 'architect',
    mode: 'plan',
    prompt: 'Review cockpit architecture',
    status: 'RUNNING',
    createdAt: '2026-12-27T10:00:00Z',
    ...overrides,
  };
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: '/repos/zenit-ops',
    group: 'Plattform',
    defaultProvider: 'antigravity',
    createdAt: '2026-12-01T08:00:00Z',
    hasHarness: true,
    hasAgentDir: true,
    hasClaudeDir: false,
    layers: [],
    runtime: overrides.runtime ?? {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeAuditReport(overrides: Partial<WorkspaceAuditReport> = {}): WorkspaceAuditReport {
  return {
    workspaceId: 'ws-1',
    workspaceName: 'Zenit Ops',
    averageScore: 84,
    grade: 'B',
    totalRepos: 3,
    readyRepos: 2,
    layers: [],
    ...overrides,
  };
}

function makeContextPressure(overrides: Partial<ContextPressure> = {}): ContextPressure {
  return {
    workspaceId: 'ws-1',
    model: 'gemini-4-neon',
    contextWindow: 200000,
    estimatedTokens: 45000,
    percentUsed: 22.5,
    level: 'healthy',
    recommendHandoff: false,
    message: 'Kontext im grünen Bereich.',
    recentJobCount: 3,
    ...overrides,
  };
}

function makeHandoffRecord(overrides: Partial<HandoffRecord> = {}): HandoffRecord {
  return {
    id: 'ho-1',
    workspaceId: 'ws-1',
    title: 'Cockpit Refactoring abgeschlossen',
    trigger: 'manual',
    summary: 'Hero-Komponente extrahiert.',
    changedFiles: ['cockpit-hero.component.ts'],
    openTasks: [],
    keyDecisions: ['Signals statt RxJS-State'],
    graphHighlights: [],
    nextSteps: ['E2E-Prüfung ausführen'],
    resumePrompt: 'Fahre mit der Browser-QA fort.',
    markdown: '## Handoff',
    tokenEstimate: 1234,
    savedTokensEstimate: 45678,
    createdAt: '2026-12-27T11:30:00Z',
    ...overrides,
  };
}

function makePipelineRun(overrides: Partial<PipelineRun> = {}): PipelineRun {
  return {
    id: 'run-1',
    workspaceId: 'ws-1',
    ticket: 'Implement cockpit spec',
    startLayer: 'steuerer',
    status: 'RUNNING',
    useWorktrees: true,
    hopCount: 0,
    maxHops: 4,
    autoRetry: true,
    createdAt: '2026-12-27T10:00:00Z',
    updatedAt: '2026-12-27T10:01:00Z',
    layerOrder: ['steuerer'],
    layers: {},
    history: [],
    ...overrides,
  };
}

function makeSelfDevRun(overrides: Partial<SelfDevRun> = {}): SelfDevRun {
  return {
    id: 'sd-run-1',
    workspaceId: 'ws-1',
    kind: 'verify',
    status: 'RUNNING',
    steps: [],
    startedAt: '2026-12-27T10:05:00Z',
    ...overrides,
  };
}

function makeSelfDevStatus(overrides: Partial<SelfDevStatus> = {}): SelfDevStatus {
  return {
    isZenitOpsRepo: true,
    repoPath: '/repos/zenit-ops',
    currentVersion: '2.4.0',
    gitBranch: 'main',
    gitDirty: false,
    changedFiles: 0,
    hasBackup: true,
    harnessReady: true,
    toolchain: {
      hasNodeModules: true,
      hasChrome: false,
      goFound: true,
      nodeFound: true,
      npmFound: true,
    },
    devStack: {
      backendRunning: true,
      backendHealthy: true,
      backendUrl: 'http://127.0.0.1:3334',
      frontendRunning: true,
      frontendHealthy: true,
      frontendUrl: 'http://127.0.0.1:4200',
    },
    prod: {
      running: true,
      healthy: true,
      port: 3333,
    },
    ...overrides,
  };
}

describe('CockpitHeroComponent', () => {
  let fixture: ComponentFixture<CockpitHeroComponent>;
  let component: CockpitHeroComponent;

  const root = (): HTMLElement => fixture.nativeElement as HTMLElement;
  const getEl = (selector: string): HTMLElement | null => root().querySelector(selector);
  const getAll = (selector: string): HTMLElement[] =>
    Array.from(root().querySelectorAll(selector));

  const findButton = (label: string): HTMLButtonElement | undefined =>
    Array.from(root().querySelectorAll('button')).find((btn) =>
      (btn.textContent ?? '').includes(label),
    );

  const findLinkIn = (container: ParentNode, href: string): HTMLAnchorElement | undefined =>
    Array.from(container.querySelectorAll('a')).find(
      (anchor) => anchor.getAttribute('href') === href,
    );

  const getMetricByLabel = (label: string): HTMLElement | undefined =>
    getAll('z-metric').find(
      (metric) => metric.querySelector('.z-metric__label')?.textContent?.trim() === label,
    );

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [CockpitHeroComponent],
      providers: [provideRouter([])],
    }).compileComponents();

    fixture = TestBed.createComponent(CockpitHeroComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('workspace', makeWorkspace());
    fixture.detectChanges();
  });

  afterEach(() => {
    fixture.destroy();
    vi.restoreAllMocks();
  });

  describe('setup readiness strip', () => {
    it('stays hidden when setupGaps is empty or dismissedSetupStrip is true', () => {
      expect(getEl('.cp-readiness-strip')).toBeNull();

      const gaps: SetupGap[] = [{ id: 'agent-dir', label: '.agent/ Standard fehlt' }];
      fixture.componentRef.setInput('setupGaps', gaps);
      fixture.detectChanges();
      expect(getEl('.cp-readiness-strip')).not.toBeNull();

      fixture.componentRef.setInput('dismissedSetupStrip', true);
      fixture.detectChanges();
      expect(getEl('.cp-readiness-strip')).toBeNull();
    });

    it('renders setup gaps, optional Steuerer-Hub link, and emits setup actions', () => {
      const autoCompleteSpy = vi.fn<() => void>();
      const dismissSpy = vi.fn<() => void>();
      component.autoCompleteSetup.subscribe(autoCompleteSpy);
      component.dismissSetupStrip.subscribe(dismissSpy);

      const gaps: SetupGap[] = [
        { id: 'agent-dir', label: '.agent/ Standard fehlt' },
        { id: 'hub', label: 'Steuerer-Hub noch nicht aktiv' },
      ];
      fixture.componentRef.setInput('setupGaps', gaps);
      fixture.detectChanges();

      const strip = getEl('.cp-readiness-strip');
      expect(strip).not.toBeNull();
      expect(strip?.getAttribute('role')).toBe('region');
      expect(strip?.getAttribute('aria-label')).toBe('Einrichtungs-Checkliste');
      expect(strip?.textContent).toContain('EINRICHTUNG VERVOLLSTÄNDIGEN');
      expect(strip?.textContent).toContain('2 Schnell-Optimierung(en) verfügbar');
      expect(strip?.textContent).toContain('.agent/ Standard fehlt');
      expect(strip?.textContent).toContain('Steuerer-Hub noch nicht aktiv');
      expect(findLinkIn(strip as HTMLElement, '/pipelines')).toBeUndefined();

      fixture.componentRef.setInput('needsSteuererHubHint', true);
      fixture.detectChanges();
      const hubLink = findLinkIn(strip as HTMLElement, '/pipelines');
      expect(hubLink).toBeDefined();
      expect(hubLink?.textContent).toContain('Steuerer-Hub aktivieren');

      const setupBtn = findButton('1-Klick Komplett-Setup');
      const dismissBtn = findButton('Ausblenden');
      expect(setupBtn).toBeDefined();
      expect(dismissBtn).toBeDefined();

      setupBtn?.click();
      dismissBtn?.click();
      expect(autoCompleteSpy).toHaveBeenCalledTimes(1);
      expect(dismissSpy).toHaveBeenCalledTimes(1);
    });

    it('marks the auto-complete setup button as busy and swallows clicks while loading', () => {
      const autoCompleteSpy = vi.fn<() => void>();
      component.autoCompleteSetup.subscribe(autoCompleteSpy);

      fixture.componentRef.setInput('setupGaps', [
        { id: 'readiness', label: 'AI-Readiness 55/100' },
      ]);
      fixture.componentRef.setInput('autoCompletingSetup', true);
      fixture.detectChanges();

      const setupBtn = findButton('1-Klick Komplett-Setup');
      expect(setupBtn?.getAttribute('aria-busy')).toBe('true');
      expect(setupBtn?.getAttribute('aria-disabled')).toBe('true');

      setupBtn?.click();
      expect(autoCompleteSpy).not.toHaveBeenCalled();
    });
  });

  describe('self-hosting banner', () => {
    it('stays hidden when selfDevStatus is null or not a zenit-ops repository', () => {
      expect(getEl('z-alert.z-alert--info')).toBeNull();

      fixture.componentRef.setInput('selfDevStatus', makeSelfDevStatus({ isZenitOpsRepo: false }));
      fixture.detectChanges();
      expect(getEl('z-alert')).toBeNull();
    });

    it('renders ready self-hosting metadata and hides start-stack button when both services run', () => {
      const verifySpy = vi.fn<() => void>();
      component.startSelfDevVerify.subscribe(verifySpy);

      fixture.componentRef.setInput('selfDevStatus', makeSelfDevStatus());
      fixture.detectChanges();

      const banner = getEl('z-alert');
      expect(banner).not.toBeNull();
      expect(banner?.classList.contains('z-alert--info')).toBe(true);
      expect(banner?.getAttribute('title')).toBeNull();
      expect(banner?.querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'Zenit Ops Self-Hosting erkannt',
      );

      const badges = Array.from(banner?.querySelectorAll('z-badge') ?? []);
      expect(badges[0]?.textContent?.trim()).toBe('main · v2.4.0');
      expect(badges[1]?.textContent?.trim()).toBe('Dev-Stack :3334/:4200 bereit');
      expect(badges[1]?.classList.contains('z-badge--success')).toBe(true);
      expect(badges[2]?.textContent?.trim()).toBe('Harness bereit');
      expect(badges[2]?.classList.contains('z-badge--success')).toBe(true);
      expect(badges[3]?.textContent?.trim()).toBe('*.prev Backup bereit');
      expect(badges[3]?.classList.contains('z-badge--info')).toBe(true);

      const studioLink = findLinkIn(banner as HTMLElement, '/self-dev');
      expect(studioLink?.textContent).toContain('Self-Improvement Studio öffnen');
      expect(findButton('Dev-Stack starten')).toBeUndefined();

      const verifyBtn = findButton('6-Gate Verify starten');
      expect(verifyBtn).toBeDefined();
      expect(verifyBtn?.disabled).toBe(false);
      verifyBtn?.click();
      expect(verifySpy).toHaveBeenCalledTimes(1);
    });

    it('shows partial stack status, incomplete harness badge, no backup badge, and emits startSelfDevStack', () => {
      const startStackSpy = vi.fn<() => void>();
      component.startSelfDevStack.subscribe(startStackSpy);

      fixture.componentRef.setInput(
        'selfDevStatus',
        makeSelfDevStatus({
          gitBranch: '',
          currentVersion: 'dev',
          harnessReady: false,
          hasBackup: false,
          devStack: {
            backendRunning: true,
            backendHealthy: false,
            backendUrl: 'http://127.0.0.1:3334',
            frontendRunning: false,
            frontendHealthy: false,
            frontendUrl: 'http://127.0.0.1:4200',
          },
        }),
      );
      fixture.detectChanges();

      const banner = getEl('z-alert');
      const badges = Array.from(banner?.querySelectorAll('z-badge') ?? []);
      expect(badges).toHaveLength(3);
      expect(badges[0]?.textContent?.trim()).toBe('dev');
      expect(badges[1]?.textContent?.trim()).toBe('Dev-Stack :3334/:4200 startet');
      expect(badges[1]?.classList.contains('z-badge--warning')).toBe(true);
      expect(badges[2]?.textContent?.trim()).toBe('Harness unvollständig');
      expect(badges[2]?.classList.contains('z-badge--warning')).toBe(true);

      const startBtn = findButton('Dev-Stack starten');
      expect(startBtn).toBeDefined();
      expect(startBtn?.disabled).toBe(false);
      startBtn?.click();
      expect(startStackSpy).toHaveBeenCalledTimes(1);
    });

    it('renders neutral inactive stack badge and disables self-dev action buttons when loading or running', () => {
      const startStackSpy = vi.fn<() => void>();
      const verifySpy = vi.fn<() => void>();
      component.startSelfDevStack.subscribe(startStackSpy);
      component.startSelfDevVerify.subscribe(verifySpy);

      fixture.componentRef.setInput(
        'selfDevStatus',
        makeSelfDevStatus({
          gitBranch: undefined,
          currentVersion: '',
          hasBackup: false,
          devStack: {
            backendRunning: false,
            backendHealthy: false,
            backendUrl: 'http://127.0.0.1:3334',
            frontendRunning: false,
            frontendHealthy: false,
            frontendUrl: 'http://127.0.0.1:4200',
          },
          activeRun: makeSelfDevRun({ status: 'RUNNING' }),
        }),
      );
      fixture.componentRef.setInput('startingSelfDevStack', true);
      fixture.detectChanges();

      const banner = getEl('z-alert');
      const badges = Array.from(banner?.querySelectorAll('z-badge') ?? []);
      expect(badges[0]?.textContent?.trim()).toBe('zenit-ops');
      expect(badges[1]?.textContent?.trim()).toBe('Dev-Stack :3334/:4200 inaktiv');
      expect(badges[1]?.classList.contains('z-badge--success')).toBe(false);
      expect(badges[1]?.classList.contains('z-badge--warning')).toBe(false);
      expect(badges[1]?.classList.contains('z-badge--info')).toBe(false);
      expect(badges[1]?.classList.contains('z-badge--danger')).toBe(false);

      const startBtn = findButton('Dev-Stack starten');
      const verifyBtn = findButton('6-Gate Verify starten');
      expect(startBtn?.disabled).toBe(true);
      expect(startBtn?.getAttribute('aria-busy')).toBe('true');
      expect(verifyBtn?.disabled).toBe(true);
      expect(verifyBtn?.getAttribute('aria-busy')).toBeNull();

      startBtn?.click();
      verifyBtn?.click();
      expect(startStackSpy).not.toHaveBeenCalled();
      expect(verifySpy).not.toHaveBeenCalled();

      fixture.componentRef.setInput(
        'selfDevStatus',
        makeSelfDevStatus({
          activeRun: makeSelfDevRun({ status: 'PASSED' }),
        }),
      );
      fixture.componentRef.setInput('startingSelfDevVerify', true);
      fixture.detectChanges();

      const loadingVerifyBtn = findButton('6-Gate Verify starten');
      expect(loadingVerifyBtn?.disabled).toBe(true);
      expect(loadingVerifyBtn?.getAttribute('aria-busy')).toBe('true');
    });
  });

  describe('hero KPI metrics and runtime strip', () => {
    it('renders fallback placeholders, workspace runtime badges, and navigation links', () => {
      const strip = getEl('.cp-kpi-strip');
      expect(strip).not.toBeNull();
      expect(strip?.getAttribute('aria-label')).toBe('Projekt-Kennzahlen');
      expect(strip?.textContent).toContain('Zenit Ops');
      expect(findLinkIn(strip as HTMLElement, '/agents')?.textContent).toContain('Subagent-Studio');
      expect(findLinkIn(strip as HTMLElement, '/graph')?.textContent).toContain('Graph & Handoff');

      const statusBadge = strip?.querySelector('.cp-kpi-strip__head z-badge');
      expect(statusBadge?.textContent?.trim()).toBe('IDLE');
      expect(statusBadge?.classList.contains('z-badge--success')).toBe(true);

      expect(getMetricByLabel('AI-Readiness')?.querySelector('.z-metric__value')?.textContent?.trim()).toBe('—');
      const pressureMetric = getMetricByLabel('Kontext-Wächter');
      expect(pressureMetric?.querySelector('.z-metric__value')?.textContent?.trim()).toBe('—');
      expect(pressureMetric?.querySelector('[role="meter"]')).toBeNull();
      expect(getMetricByLabel('Offene Tasks')?.querySelector('.z-metric__value')?.textContent?.trim()).toBe('0');

      fixture.componentRef.setInput(
        'workspace',
        makeWorkspace({ runtime: { workspaceId: 'ws-1', status: 'RUNNING', queue: [] } }),
      );
      fixture.detectChanges();
      expect(strip?.querySelector('.cp-kpi-strip__head z-badge')?.classList.contains('z-badge--info')).toBe(true);

      fixture.componentRef.setInput(
        'workspace',
        makeWorkspace({ runtime: { workspaceId: 'ws-1', status: 'BLOCKED', queue: [] } }),
      );
      fixture.detectChanges();
      expect(strip?.querySelector('.cp-kpi-strip__head z-badge')?.classList.contains('z-badge--danger')).toBe(true);
    });

    it('renders formatted hero metrics, subtitles, and clamped meter severity classes', () => {
      fixture.componentRef.setInput('auditAll', makeAuditReport({ averageScore: 88, grade: 'A' }));
      fixture.componentRef.setInput('readinessSub', 'Note A · 3/3 Repos optimal');
      fixture.componentRef.setInput(
        'pressure',
        makeContextPressure({ percentUsed: 82.5, level: 'warning' }),
      );
      fixture.componentRef.setInput('pressureSub', 'Erhöht · 165.000 / 200.000 Tok');
      fixture.componentRef.setInput('openTasksCount', 7);
      fixture.componentRef.setInput('tasksSub', '2 in Arbeit · 9 gesamt');
      fixture.detectChanges();

      const readinessMetric = getMetricByLabel('AI-Readiness');
      expect(readinessMetric?.querySelector('.z-metric__value')?.textContent?.trim()).toBe('88\u00a0%');
      expect(readinessMetric?.querySelector('.z-metric__sub')?.textContent?.trim()).toBe(
        'Note A · 3/3 Repos optimal',
      );

      const pressureMetric = getMetricByLabel('Kontext-Wächter');
      expect(pressureMetric?.querySelector('.z-metric__value')?.textContent?.trim()).toBe('82,5\u00a0%');
      expect(pressureMetric?.querySelector('.z-metric__sub')?.textContent?.trim()).toBe(
        'Erhöht · 165.000 / 200.000 Tok',
      );
      const meter = pressureMetric?.querySelector('[role="meter"]');
      expect(meter?.getAttribute('aria-valuemin')).toBe('0');
      expect(meter?.getAttribute('aria-valuemax')).toBe('100');
      expect(meter?.getAttribute('aria-valuenow')).toBe('82.5');
      expect(meter?.getAttribute('aria-label')).toBe('Kontext-Wächter');
      expect(meter?.classList.contains('z-meter--warning')).toBe(true);
      expect(meter?.classList.contains('z-meter--danger')).toBe(false);

      const tasksMetric = getMetricByLabel('Offene Tasks');
      expect(tasksMetric?.querySelector('.z-metric__value')?.textContent?.trim()).toBe('7');
      expect(tasksMetric?.querySelector('.z-metric__sub')?.textContent?.trim()).toBe(
        '2 in Arbeit · 9 gesamt',
      );

      fixture.componentRef.setInput(
        'pressure',
        makeContextPressure({ percentUsed: 124.6, level: 'critical' }),
      );
      fixture.detectChanges();
      const clampedMeter = getMetricByLabel('Kontext-Wächter')?.querySelector('[role="meter"]');
      expect(clampedMeter?.getAttribute('aria-valuenow')).toBe('100');
      expect(clampedMeter?.classList.contains('z-meter--danger')).toBe(true);
      expect(clampedMeter?.classList.contains('z-meter--warning')).toBe(false);
    });

    it('renders the active strip for active jobs, queued jobs, and at most two pipeline badges', () => {
      expect(getEl('.cp-active-strip')).toBeNull();

      fixture.componentRef.setInput(
        'workspace',
        makeWorkspace({
          runtime: {
            workspaceId: 'ws-1',
            status: 'RUNNING',
            activeJob: makeJob({ agentName: '', provider: 'codex' }),
            queue: [makeJob({ id: 'q-1', status: 'QUEUED' })],
          },
        }),
      );
      fixture.componentRef.setInput('activeRunningPipelines', [
        makePipelineRun({ id: 'p-1', status: 'AWAITING_APPROVAL' }),
        makePipelineRun({ id: 'p-2', status: 'RUNNING' }),
        makePipelineRun({ id: 'p-3', status: 'RUNNING' }),
      ]);
      fixture.detectChanges();

      const activeStrip = getEl('.cp-active-strip');
      expect(activeStrip).not.toBeNull();
      expect(activeStrip?.getAttribute('role')).toBe('status');
      expect(activeStrip?.getAttribute('aria-label')).toBe('Aktive Jobs und Pipelines');
      expect(activeStrip?.textContent).toContain('master');
      expect(activeStrip?.textContent).toContain('· codex');
      expect(activeStrip?.textContent).toContain('1 in Queue');
      expect(activeStrip?.textContent).toContain('Pipeline p-1 · AWAITING_APPROVAL');
      expect(activeStrip?.textContent).toContain('Pipeline p-2 · RUNNING');
      expect(activeStrip?.textContent).not.toContain('Pipeline p-3');

      const pipelineBadges = Array.from(activeStrip?.querySelectorAll('z-badge') ?? []).filter((b) =>
        (b.textContent ?? '').includes('Pipeline '),
      );
      expect(pipelineBadges).toHaveLength(2);
      expect(pipelineBadges[0]?.classList.contains('z-badge--warning')).toBe(true);
      expect(pipelineBadges[1]?.classList.contains('z-badge--info')).toBe(true);

      expect(findLinkIn(activeStrip as HTMLElement, '/pipelines')?.textContent).toContain(
        'Pipelines öffnen',
      );
      expect(findLinkIn(activeStrip as HTMLElement, '/mission-control')?.textContent).toContain(
        'Live-Stream',
      );
    });
  });

  describe('alerts stack', () => {
    it('does not render alerts stack when no alert conditions are active', () => {
      expect(getEl('.cp-alerts-stack')).toBeNull();
    });

    it('renders audit error alert with role="alert" and emits refresh on click', () => {
      const refreshSpy = vi.fn<() => void>();
      component.refresh.subscribe(refreshSpy);

      fixture.componentRef.setInput('auditError', 'Backend nicht erreichbar');
      fixture.detectChanges();

      const alert = getEl('.cp-alerts-stack z-alert');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--danger')).toBe(true);
      expect(alert?.getAttribute('role')).toBe('alert');
      expect(alert?.querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'Status konnte nicht vollständig geladen werden',
      );
      expect(alert?.querySelector('.z-alert__body')?.textContent).toContain(
        'Backend nicht erreichbar',
      );

      const retryBtn = findButton('Erneut laden');
      expect(retryBtn).toBeDefined();
      retryBtn?.click();
      expect(refreshSpy).toHaveBeenCalledTimes(1);
    });

    it('renders readiness banner with score-dependent status, omits alert when auditAll is null, and emits optimizeAll', () => {
      const optimizeSpy = vi.fn<() => void>();
      component.optimizeAll.subscribe(optimizeSpy);

      fixture.componentRef.setInput('showReadinessBanner', true);
      fixture.detectChanges();
      expect(getAll('.cp-alerts-stack z-alert')).toHaveLength(0);

      fixture.componentRef.setInput(
        'auditAll',
        makeAuditReport({ averageScore: 52, grade: 'D', totalRepos: 3, readyRepos: 2 }),
      );
      fixture.detectChanges();

      const warningAlert = getEl('.cp-alerts-stack z-alert');
      expect(warningAlert?.classList.contains('z-alert--warning')).toBe(true);
      expect(warningAlert?.getAttribute('aria-live')).toBe('polite');
      expect(warningAlert?.querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'AI-Readiness bei 52\u00a0% (Note D) — Potenzial in 1 Repo',
      );

      const optimizeBtn = findButton('Alle Repos jetzt optimieren');
      optimizeBtn?.click();
      expect(optimizeSpy).toHaveBeenCalledTimes(1);

      fixture.componentRef.setInput(
        'auditAll',
        makeAuditReport({ averageScore: 72, grade: 'B', totalRepos: 3, readyRepos: 1 }),
      );
      fixture.componentRef.setInput('optimizingAll', true);
      fixture.detectChanges();

      const infoAlert = getEl('.cp-alerts-stack z-alert');
      expect(infoAlert?.classList.contains('z-alert--info')).toBe(true);
      expect(infoAlert?.querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'AI-Readiness bei 72\u00a0% (Note B) — Potenzial in 2 Repos',
      );

      const busyOptimizeBtn = findButton('Alle Repos jetzt optimieren');
      expect(busyOptimizeBtn?.getAttribute('aria-busy')).toBe('true');
      expect(busyOptimizeBtn?.getAttribute('aria-disabled')).toBe('true');
      busyOptimizeBtn?.click();
      expect(optimizeSpy).toHaveBeenCalledTimes(1);
    });

    it('renders context-pressure warning alert politely without role="alert" and emits quickHandoff', () => {
      const handoffSpy = vi.fn<() => void>();
      component.quickHandoff.subscribe(handoffSpy);

      fixture.componentRef.setInput(
        'pressure',
        makeContextPressure({
          percentUsed: 98,
          level: 'critical',
          recommendHandoff: false,
          message: 'Kein Handoff nötig.',
        }),
      );
      fixture.detectChanges();
      expect(getEl('.cp-alerts-stack')).toBeNull();

      fixture.componentRef.setInput(
        'pressure',
        makeContextPressure({
          percentUsed: 82.5,
          level: 'warning',
          recommendHandoff: true,
          message: 'Kontext wächst schnell.',
        }),
      );
      fixture.detectChanges();

      const alert = getEl('.cp-alerts-stack z-alert');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--warning')).toBe(true);
      expect(alert?.getAttribute('role')).toBeNull();
      expect(alert?.getAttribute('aria-live')).toBe('polite');
      expect(alert?.querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'Kontext-Fenster bei 82,5\u00a0% — frisches Handoff empfohlen',
      );
      expect(alert?.querySelector('.z-alert__body')?.textContent).toContain(
        'Kontext wächst schnell.',
      );

      const handoffBtn = findButton('Handoff erstellen');
      handoffBtn?.click();
      expect(handoffSpy).toHaveBeenCalledTimes(1);
    });

    it('renders critical context-pressure alert with danger status, role="alert", no aria-live, and loading lock', () => {
      const handoffSpy = vi.fn<() => void>();
      component.quickHandoff.subscribe(handoffSpy);

      fixture.componentRef.setInput(
        'pressure',
        makeContextPressure({
          percentUsed: 97.4,
          level: 'critical',
          recommendHandoff: true,
          message: 'Kontext-Limit fast erreicht.',
        }),
      );
      fixture.componentRef.setInput('creatingHandoff', true);
      fixture.detectChanges();

      const alert = getEl('.cp-alerts-stack z-alert');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--danger')).toBe(true);
      expect(alert?.getAttribute('role')).toBe('alert');
      expect(alert?.getAttribute('aria-live')).toBeNull();
      expect(alert?.querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'Kontext-Fenster bei 97,4\u00a0% — frisches Handoff empfohlen',
      );
      expect(alert?.querySelector('.z-alert__body')?.textContent).toContain(
        'Kontext-Limit fast erreicht.',
      );

      const handoffBtn = findButton('Handoff erstellen');
      expect(handoffBtn?.getAttribute('aria-busy')).toBe('true');
      expect(handoffBtn?.getAttribute('aria-disabled')).toBe('true');
      handoffBtn?.click();
      expect(handoffSpy).not.toHaveBeenCalled();
    });

    it('renders last handoff success alert with formatted token counts, title fallback, and hub link', () => {
      fixture.componentRef.setInput('lastHandoff', makeHandoffRecord());
      fixture.detectChanges();

      const alert = getEl('.cp-alerts-stack z-alert');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--success')).toBe(true);
      expect(alert?.getAttribute('aria-live')).toBe('polite');
      expect(alert?.querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'Handoff gespeichert: Cockpit Refactoring abgeschlossen',
      );
      expect(alert?.querySelector('.z-alert__body')?.textContent).toContain(
        'Kompaktes .agent/HANDOFF.md erstellt (~1.234 Tokens, ca. 45.678 Tokens eingespart).',
      );

      const actionLink = alert?.querySelector('a[zAlertAction]') as HTMLAnchorElement | null;
      expect(actionLink).not.toBeNull();
      expect(actionLink?.getAttribute('href')).toBe('/graph');
      expect(actionLink?.textContent?.trim()).toBe('Im Handoff-Hub öffnen');

      fixture.componentRef.setInput(
        'lastHandoff',
        makeHandoffRecord({ title: '', tokenEstimate: 800, savedTokensEstimate: 12000 }),
      );
      fixture.detectChanges();

      const fallbackAlert = getEl('.cp-alerts-stack z-alert');
      expect(fallbackAlert?.querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'Handoff gespeichert: Aktueller Projektstand',
      );
      expect(fallbackAlert?.querySelector('.z-alert__body')?.textContent).toContain(
        '~800 Tokens, ca. 12.000 Tokens eingespart',
      );
    });
  });
});
