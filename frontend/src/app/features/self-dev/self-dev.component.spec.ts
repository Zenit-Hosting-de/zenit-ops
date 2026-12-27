import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { of } from 'rxjs';
import { ZDialog, ZToast } from 'zenit-ui';
import type { BusEvent, ProviderStatus, Workspace } from '../../core/models';
import type { SelfDevRun, SelfDevStatus, SelfDevStep } from '../../core/selfdev.models';
import { WorkstationStateService } from '../../core/stream.service';
import { SelfDevComponent } from './self-dev.component';

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: '/repos/zenit-ops',
    group: 'platform',
    defaultProvider: 'claude',
    createdAt: '2026-01-01T00:00:00Z',
    hasHarness: true,
    hasClaudeDir: true,
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeProvider(overrides: Partial<ProviderStatus> = {}): ProviderStatus {
  return {
    id: 'claude',
    name: 'Claude Code',
    binary: 'claude',
    found: true,
    flags: [],
    models: [
      { id: 'sonnet', label: 'Sonnet' },
      { id: 'opus', label: 'Opus' },
    ],
    ...overrides,
  };
}

function makeStep(overrides: Partial<SelfDevStep> = {}): SelfDevStep {
  return {
    id: 'step-1',
    name: 'CSS Audit',
    phase: 'verify',
    status: 'PASSED',
    durationSec: 0.4,
    ...overrides,
  };
}

function makeRun(overrides: Partial<SelfDevRun> = {}): SelfDevRun {
  return {
    id: 'run-newer-00001',
    workspaceId: 'ws-1',
    kind: 'verify',
    status: 'PASSED',
    steps: [makeStep()],
    startedAt: '2026-12-27T12:00:00Z',
    durationSec: 12,
    ...overrides,
  };
}

function makeStatus(overrides: Partial<SelfDevStatus> = {}): SelfDevStatus {
  return {
    isZenitOpsRepo: true,
    repoPath: '/repos/zenit-ops',
    currentVersion: '1.4.2',
    gitBranch: 'main',
    gitCommit: 'abcdef123456',
    gitDirty: false,
    changedFiles: [],
    hasBackup: true,
    backupBinary: '/usr/local/bin/zenit-ops.prev',
    harnessReady: true,
    toolchain: {
      goFound: true,
      goVersion: '1.24.0',
      nodeFound: true,
      nodeVersion: '22.0.0',
      npmFound: true,
      npmVersion: '10.0.0',
      hasNodeModules: true,
      hasChrome: true,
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
      pid: 4242,
      mode: 'daemon',
    },
    activeRun: null,
    lastRun: null,
    recentRuns: [],
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('SelfDevComponent', () => {
  let fixture: ComponentFixture<SelfDevComponent> | undefined;
  let component: SelfDevComponent;
  let state: WorkstationStateService;
  let httpMock: HttpTestingController;
  let mockDialog: {
    confirm: ReturnType<typeof vi.fn<ZDialog['confirm']>>;
  };
  let mockToast: {
    info: ReturnType<typeof vi.fn<ZToast['info']>>;
    success: ReturnType<typeof vi.fn<ZToast['success']>>;
    warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
    error: ReturnType<typeof vi.fn<ZToast['error']>>;
  };

  const getRoot = (): HTMLElement => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return fixture.nativeElement as HTMLElement;
  };

  const getSegmentButtons = (): HTMLButtonElement[] =>
    Array.from(getRoot().querySelectorAll<HTMLButtonElement>('z-segment button'));

  const createFixture = (): ComponentFixture<SelfDevComponent> => {
    fixture = TestBed.createComponent(SelfDevComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
    return fixture;
  };

  const mountWithStatus = async (
    status: SelfDevStatus,
    ws: Workspace = makeWorkspace(),
  ): Promise<void> => {
    state.workspaces.set([ws]);
    state.selectedWorkspaceId.set(ws.id);
    const created = createFixture();

    const req = httpMock.expectOne(`/api/workspaces/${encodeURIComponent(ws.id)}/self-dev/status`);
    expect(req.request.method).toBe('GET');
    req.flush(status);

    await flushMicrotasks();
    created.detectChanges();
  };

  beforeEach(async () => {
    localStorage.clear();
    mockDialog = {
      confirm: vi.fn<ZDialog['confirm']>(() => of(true)),
    };
    mockToast = {
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 1),
      warning: vi.fn<ZToast['warning']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [SelfDevComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ZDialog, useValue: mockDialog },
        { provide: ZToast, useValue: mockToast },
      ],
    }).compileComponents();

    state = TestBed.inject(WorkstationStateService);
    state.wsConnected.set(true);
    state.activeProvider.set('claude');
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = undefined;
    httpMock.verify();
    localStorage.clear();
  });

  describe('component creation and initial states', () => {
    it('creates the component and renders empty state when no workspace is selected', () => {
      createFixture();

      expect(component).toBeTruthy();
      expect(component.status()).toBeNull();
      expect(component.activeTab()).toBe('loop');
      expect(getRoot().textContent).toContain('Kein Workspace ausgewählt');
      httpMock.expectNone('/api/workspaces/ws-1/self-dev/status');
    });

    it('shows skeleton while loading and renders KPI metrics after status loads', async () => {
      const ws = makeWorkspace();
      state.workspaces.set([ws]);
      state.selectedWorkspaceId.set(ws.id);
      const created = createFixture();

      expect(component.loading()).toBe(true);
      expect(getRoot().textContent).toContain('Self-Dev-Umgebung wird analysiert');

      const status = makeStatus({
        lastRun: makeRun({
          steps: [makeStep({ id: 's1' }), makeStep({ id: 's2', name: 'Go Vet' })],
        }),
      });
      const req = httpMock.expectOne('/api/workspaces/ws-1/self-dev/status');
      expect(req.request.method).toBe('GET');
      req.flush(status);

      await flushMicrotasks();
      created.detectChanges();

      expect(component.loading()).toBe(false);
      expect(component.loadError()).toBe('');
      expect(component.status()).toEqual(status);

      const text = getRoot().textContent ?? '';
      expect(text).toContain('v1.4.2');
      expect(text).toContain('Online (2/2)');
      expect(text).toContain('2/2 Gates');
      expect(text).toContain('Rollback bereit');
      expect(getRoot().querySelector('app-self-dev-loop-tab')).not.toBeNull();
    });

    it('surfaces load error alert with toast and retries on button click', async () => {
      const ws = makeWorkspace();
      state.workspaces.set([ws]);
      state.selectedWorkspaceId.set(ws.id);
      const created = createFixture();

      const failedReq = httpMock.expectOne('/api/workspaces/ws-1/self-dev/status');
      failedReq.flush(
        { error: 'Backend nicht erreichbar' },
        { status: 500, statusText: 'Server Error' },
      );

      await flushMicrotasks();
      created.detectChanges();

      expect(component.loading()).toBe(false);
      expect(component.loadError()).toBe('Backend nicht erreichbar');
      expect(mockToast.error).toHaveBeenCalledWith('Backend nicht erreichbar');
      expect(getRoot().textContent).toContain('Self-Dev-Status konnte nicht geladen werden');
      expect(getRoot().textContent).toContain('Backend nicht erreichbar');

      const retryBtn = Array.from(getRoot().querySelectorAll<HTMLButtonElement>('button')).find(
        (btn) => btn.textContent?.includes('Erneut versuchen'),
      );
      expect(retryBtn).toBeDefined();
      retryBtn?.click();

      const retryReq = httpMock.expectOne('/api/workspaces/ws-1/self-dev/status');
      retryReq.flush(makeStatus());

      await flushMicrotasks();
      created.detectChanges();

      expect(component.loadError()).toBe('');
      expect(component.status()?.isZenitOpsRepo).toBe(true);
    });

    it('offers candidate workspace switch when current workspace is not zenit-ops', async () => {
      const otherWs = makeWorkspace({
        id: 'ws-other',
        name: 'Marketing Site',
        path: '/repos/marketing',
      });
      const candidateWs = makeWorkspace({
        id: 'ws-zenit',
        name: 'Zenit Ops Core',
        path: '/repos/zenit-ops',
      });
      const selectSpy = vi
        .spyOn(state, 'selectWorkspace')
        .mockImplementation((id: string) => state.selectedWorkspaceId.set(id));

      state.workspaces.set([otherWs, candidateWs]);
      state.selectedWorkspaceId.set(otherWs.id);
      const created = createFixture();

      const initialReq = httpMock.expectOne('/api/workspaces/ws-other/self-dev/status');
      initialReq.flush(makeStatus({ isZenitOpsRepo: false, repoPath: otherWs.path }));

      await flushMicrotasks();
      created.detectChanges();

      expect(component.zenitOpsCandidateWorkspace()).toEqual(candidateWs);
      expect(getRoot().textContent).toContain('Aktueller Workspace ist kein zenit-ops Repository');

      const switchBtn = Array.from(getRoot().querySelectorAll<HTMLButtonElement>('button')).find(
        (btn) => btn.textContent?.includes('Zu zenit-ops Workspace wechseln'),
      );
      expect(switchBtn).toBeDefined();
      switchBtn?.click();
      created.detectChanges();

      expect(selectSpy).toHaveBeenCalledWith('ws-zenit');
      expect(mockToast.info).toHaveBeenCalledWith('Workspace gewechselt zu „Zenit Ops Core“');

      const switchedReq = httpMock.expectOne('/api/workspaces/ws-zenit/self-dev/status');
      switchedReq.flush(makeStatus({ isZenitOpsRepo: true, repoPath: candidateWs.path }));

      await flushMicrotasks();
      created.detectChanges();

      expect(component.status()?.isZenitOpsRepo).toBe(true);
    });
  });

  describe('tab switching', () => {
    it('switches between loop, controls, and history tabs via segment buttons', async () => {
      const run = makeRun({ id: 'run-history-1', summary: 'All gates green' });
      await mountWithStatus(makeStatus({ lastRun: run, recentRuns: [run] }));

      const buttons = getSegmentButtons();
      expect(buttons.length).toBe(3);
      expect(buttons[0].getAttribute('aria-pressed')).toBe('true');
      expect(buttons[1].getAttribute('aria-pressed')).toBe('false');
      expect(buttons[2].getAttribute('aria-pressed')).toBe('false');
      expect(getRoot().querySelector('app-self-dev-loop-tab')).not.toBeNull();
      expect(getRoot().querySelector('app-self-dev-controls-tab')).toBeNull();
      expect(getRoot().querySelector('app-self-dev-history-tab')).toBeNull();

      buttons[1].click();
      fixture?.detectChanges();

      expect(component.activeTab()).toBe('controls');
      expect(buttons[0].getAttribute('aria-pressed')).toBe('false');
      expect(buttons[1].getAttribute('aria-pressed')).toBe('true');
      expect(getRoot().querySelector('app-self-dev-controls-tab')).not.toBeNull();
      expect(getRoot().querySelector('app-self-dev-loop-tab')).toBeNull();

      buttons[2].click();
      fixture?.detectChanges();

      expect(component.activeTab()).toBe('history');
      expect(buttons[2].getAttribute('aria-pressed')).toBe('true');
      expect(getRoot().querySelector('app-self-dev-history-tab')).not.toBeNull();
      expect(getRoot().querySelectorAll('.sd-history-card').length).toBe(1);
    });

    it('ignores invalid tab names in setActiveTab', async () => {
      await mountWithStatus(makeStatus());

      component.setActiveTab('controls');
      expect(component.activeTab()).toBe('controls');

      component.setActiveTab('unknown');
      expect(component.activeTab()).toBe('controls');
    });
  });

  describe('status rendering and computed signals', () => {
    it('computes provider signals and canStartAutoLoop accurately', async () => {
      const claude = makeProvider({ id: 'claude', name: 'Claude Code', found: true });
      const missing = makeProvider({ id: 'codex', name: 'Codex', found: false, models: [] });
      const gemini = makeProvider({
        id: 'gemini',
        name: 'Gemini CLI',
        found: true,
        models: [{ id: 'gemini-pro', label: 'Gemini Pro' }],
      });
      state.providers.set([claude, missing, gemini]);
      state.activeProvider.set('claude');

      await mountWithStatus(makeStatus());

      expect(component.availableProviders().map((p) => p.id)).toEqual(['claude', 'gemini']);
      expect(component.effectiveProviderId()).toBe('claude');
      expect(component.defaultProviderLabel()).toBe('Claude Code');
      expect(component.selectedProviderModels().map((m) => m.id)).toEqual(['sonnet', 'opus']);
      expect(component.canStartAutoLoop()).toBe(false);

      component.onLoopTaskChange('Fix race condition');
      expect(component.canStartAutoLoop()).toBe(true);

      component.onLoopProviderChange('gemini');
      expect(component.effectiveProviderId()).toBe('gemini');
      expect(component.selectedProviderModels().map((m) => m.id)).toEqual(['gemini-pro']);
      expect(component.loopModel()).toBe('');

      // Falls back to full provider list when no provider is marked found.
      state.providers.set([missing]);
      expect(component.availableProviders().map((p) => p.id)).toEqual(['codex']);
    });

    it('computes run status signals and renders ready-to-promote and active badges', async () => {
      const readyRun = makeRun({
        id: 'run-ready-1',
        kind: 'auto-loop',
        status: 'READY_TO_PROMOTE',
        summary: 'Alle 6 Gates bestanden',
      });
      await mountWithStatus(
        makeStatus({
          prod: { running: true, healthy: true, port: 3444 },
          lastRun: readyRun,
          recentRuns: [readyRun],
        }),
      );

      expect(component.isAnyRunActive()).toBe(false);
      expect(component.activeRun()).toBeNull();
      expect(component.lastRunSummary()?.id).toBe('run-ready-1');
      expect(component.readyToPromoteRun()?.id).toBe('run-ready-1');
      expect(component.promotePort()).toBe('3444');
      expect(component.promotePortNumber()).toBe(3444);
      expect(getRoot().textContent).toContain(
        'Alle Compiler- & Qualitäts-Gates grün — bereit für sicheres Self-Promote',
      );
      expect(getRoot().textContent).toContain('Harness & Sandbox bereit');

      // Manual edit marks promote port dirty and preserves it on subsequent refreshes.
      component.onPromotePortChange('4555');
      expect(component.promotePortNumber()).toBe(4555);

      const refreshPromise = component.refreshStatus(true);
      const refreshReq = httpMock.expectOne('/api/workspaces/ws-1/self-dev/status');
      refreshReq.flush(
        makeStatus({
          prod: { running: true, healthy: true, port: 3999 },
          activeRun: makeRun({
            id: 'run-live-1',
            kind: 'auto-loop',
            status: 'RUNNING',
            iteration: 2,
            maxIterations: 3,
          }),
          lastRun: readyRun,
          recentRuns: [readyRun],
        }),
      );
      await refreshPromise;
      fixture?.detectChanges();

      expect(component.promotePort()).toBe('4555');
      expect(component.promotePortNumber()).toBe(4555);
      expect(component.isAnyRunActive()).toBe(true);
      expect(component.activeRun()?.id).toBe('run-live-1');
      expect(component.canStartAutoLoop()).toBe(false);
      expect(getRoot().textContent).toContain('Autonomer Loop läuft');
      expect(getRoot().textContent).toContain('Runde 2/3');
    });

    it('reacts to matching live self-dev BusEvents and ignores unrelated ones', async () => {
      await mountWithStatus(makeStatus());

      const unrelatedEvent: BusEvent = {
        id: 'ev-other',
        timestamp: '2026-12-27T12:01:00Z',
        workspaceId: 'ws-other',
        provider: 'claude',
        agentName: 'self-dev',
        type: 'stdout',
        message: 'ignore me',
        data: { selfDev: true, kind: 'agent_delta', runId: 'run-x', delta: 'wrong ws' },
      };
      state.lastEvent.set(unrelatedEvent);
      fixture?.detectChanges();
      expect(component.liveAgentStreamByRun()).toEqual({});

      const liveRun = makeRun({
        id: 'run-stream-1',
        kind: 'auto-loop',
        status: 'RUNNING',
        steps: [makeStep({ id: 'a1', name: 'Implement Fix', phase: 'agent', status: 'RUNNING' })],
      });
      const runEvent: BusEvent = {
        id: 'ev-run',
        timestamp: '2026-12-27T12:01:05Z',
        workspaceId: 'ws-1',
        provider: 'claude',
        agentName: 'self-dev',
        runId: liveRun.id,
        type: 'task',
        message: 'started',
        data: { selfDev: true, kind: 'step', run: liveRun },
      };
      state.lastEvent.set(runEvent);
      fixture?.detectChanges();

      expect(component.activeRun()?.id).toBe('run-stream-1');
      expect(component.displayedRun()?.id).toBe('run-stream-1');

      const deltaEvent: BusEvent = {
        id: 'ev-delta',
        timestamp: '2026-12-27T12:01:06Z',
        workspaceId: 'ws-1',
        provider: 'claude',
        agentName: 'self-dev',
        runId: liveRun.id,
        type: 'stdout',
        message: 'chunk',
        data: { selfDev: true, kind: 'agent_delta', runId: liveRun.id, delta: 'Patch applied.' },
      };
      state.lastEvent.set(deltaEvent);
      fixture?.detectChanges();

      expect(component.liveAgentStreamByRun()['run-stream-1']).toBe('Patch applied.');
      expect(getRoot().textContent).toContain('Patch applied.');
    });

    it('renders restart banner when restartScheduled is true and stops countdown cleanly', async () => {
      const promoteRun = makeRun({
        id: 'run-promote-1',
        kind: 'promote',
        status: 'PASSED',
        restartScheduled: true,
      });
      await mountWithStatus(makeStatus({ lastRun: promoteRun, recentRuns: [promoteRun] }));

      expect(component.restartBannerActive()).toBe(true);
      expect(component.reconnectSecondsLeft()).toBe(8);
      expect(getRoot().textContent).toContain('Neustart auf :3333 geplant');

      component.stopReconnectTimer();
      fixture?.detectChanges();

      expect(component.reconnectSecondsLeft()).toBe(0);
    });
  });

  describe('run selection and layout toggle', () => {
    it('sorts runs newest-first, fetches details on history click, and preserves richer snapshot', async () => {
      const olderRun = makeRun({
        id: 'run-older',
        kind: 'verify',
        status: 'FAILED',
        steps: [],
        error: 'go vet failed',
        startedAt: '2026-12-27T10:00:00Z',
      });
      const newerRun = makeRun({
        id: 'run-newer',
        kind: 'auto-loop',
        status: 'PASSED',
        steps: [makeStep({ id: 's-new', name: 'Final Build' })],
        startedAt: '2026-12-27T12:00:00Z',
      });

      await mountWithStatus(
        makeStatus({
          lastRun: newerRun,
          recentRuns: [olderRun, newerRun],
        }),
      );

      expect(component.allRuns().map((r) => r.id)).toEqual(['run-newer', 'run-older']);
      expect(component.displayedRun()?.id).toBe('run-newer');

      getSegmentButtons()[2].click();
      fixture?.detectChanges();

      const cards = Array.from(getRoot().querySelectorAll<HTMLButtonElement>('.sd-history-card'));
      expect(cards.length).toBe(2);
      expect(cards[0].classList.contains('sd-history-card--selected')).toBe(true);
      expect(cards[1].classList.contains('sd-history-card--selected')).toBe(false);

      cards[1].click();
      fixture?.detectChanges();

      expect(component.selectedRunId()).toBe('run-older');
      expect(component.loadingRunDetail()).toBe(true);
      expect(cards[1].classList.contains('sd-history-card--selected')).toBe(true);

      const detailedOlderRun: SelfDevRun = {
        ...olderRun,
        steps: [
          makeStep({
            id: 's-vet',
            name: 'Go Vet Gate',
            status: 'FAILED',
            output: 'unused variable err',
          }),
        ],
      };
      const detailReq = httpMock.expectOne('/api/workspaces/ws-1/self-dev/runs/run-older');
      expect(detailReq.request.method).toBe('GET');
      detailReq.flush({ run: detailedOlderRun });

      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loadingRunDetail()).toBe(false);
      expect(component.displayedRun()?.id).toBe('run-older');
      expect(component.displayedRun()?.steps.length).toBe(1);
      expect(component.displayedRun()?.steps[0].output).toBe('unused variable err');
      expect(getRoot().textContent).toContain('Go Vet Gate');
    });

    it('keeps cached run snapshot and clears loading flag when detail fetch fails', async () => {
      const cachedRun = makeRun({
        id: 'run-cached',
        status: 'PASSED',
        steps: [makeStep({ id: 's-cached', name: 'Cached Step' })],
      });
      await mountWithStatus(makeStatus({ lastRun: cachedRun, recentRuns: [cachedRun] }));

      const selectPromise = component.selectRun(cachedRun);
      expect(component.loadingRunDetail()).toBe(true);

      const detailReq = httpMock.expectOne('/api/workspaces/ws-1/self-dev/runs/run-cached');
      detailReq.flush({ error: 'temporary failure' }, { status: 500, statusText: 'Server Error' });
      await selectPromise;
      fixture?.detectChanges();

      expect(component.loadingRunDetail()).toBe(false);
      expect(component.displayedRun()?.steps[0].name).toBe('Cached Step');
    });

    it('focuses active run and toggles wide run view class', async () => {
      const activeRun = makeRun({
        id: 'run-active',
        kind: 'auto-loop',
        status: 'RUNNING',
        startedAt: '2026-12-27T12:00:00Z',
      });
      const olderRun = makeRun({
        id: 'run-old',
        kind: 'verify',
        status: 'PASSED',
        startedAt: '2026-12-27T09:00:00Z',
      });
      await mountWithStatus(
        makeStatus({
          activeRun,
          lastRun: olderRun,
          recentRuns: [activeRun, olderRun],
        }),
      );

      expect(component.displayedRun()?.id).toBe('run-active');

      component.selectedRunId.set('run-old');
      fixture?.detectChanges();
      expect(component.displayedRun()?.id).toBe('run-old');

      component.focusActiveRun();
      fixture?.detectChanges();
      expect(component.displayedRun()?.id).toBe('run-active');

      const grid = getRoot().querySelector('.sd-studio-grid');
      expect(grid?.classList.contains('sd-studio-grid--split')).toBe(true);

      component.toggleWideRunView();
      fixture?.detectChanges();
      expect(component.wideRunView()).toBe(true);
      expect(grid?.classList.contains('sd-studio-grid--split')).toBe(false);
    });
  });
});
