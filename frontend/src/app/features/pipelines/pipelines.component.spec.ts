import { provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { type ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { authInterceptor } from '../../core/auth.service';
import type {
  BusEvent,
  LayerConfig,
  PRReviewPolicy,
  PRReviewReport,
  PipelineLiveSnapshot,
  PipelineReview,
  PipelineRun,
  ProviderStatus,
  SSHGroup,
  SSHHost,
  ScheduledTask,
  SteuererHubView,
  Workspace,
  WorkspaceOpenPR,
  WorkspacePRReviewConfigResponse,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { PipelinesComponent } from './pipelines.component';

function makeProvider(overrides: Partial<ProviderStatus> = {}): ProviderStatus {
  return {
    id: 'antigravity',
    name: 'Antigravity',
    binary: 'agy',
    found: true,
    flags: [],
    ...overrides,
  };
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  return {
    id: 'ws-1',
    name: 'Zenit Platform',
    path: '/repo/zenit-platform',
    group: 'platform',
    defaultProvider: 'antigravity',
    createdAt: '2026-12-27T09:00:00Z',
    hasHarness: true,
    hasClaudeDir: false,
    runtime: {
      workspaceId: 'ws-1',
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'backend',
    name: 'Backend',
    path: '/repo/backend',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 3,
    ...overrides,
  };
}

function makeSSHGroup(overrides: Partial<SSHGroup> = {}): SSHGroup {
  return {
    id: 'ssh-grp-1',
    name: 'Staging',
    hostIds: ['host-1'],
    accessMode: 'read-only',
    createdAt: '2026-12-27T08:00:00Z',
    ...overrides,
  };
}

function makeSSHHost(overrides: Partial<SSHHost> = {}): SSHHost {
  return {
    id: 'host-1',
    name: 'staging-01',
    host: 'staging.internal',
    port: 22,
    user: 'deploy',
    keyPath: '/keys/id_ed25519',
    createdAt: '2026-12-27T08:00:00Z',
    ...overrides,
  };
}

function makeTask(overrides: Partial<ScheduledTask> = {}): ScheduledTask {
  return {
    id: 'task-1',
    workspaceId: 'ws-1',
    name: 'Post-Pipeline Notify',
    kind: 'script',
    intervalMinutes: 0,
    enabled: true,
    triggerEvent: 'pipeline.completed',
    runCount: 0,
    createdAt: '2026-12-27T08:00:00Z',
    ...overrides,
  };
}

function makeRun(overrides: Partial<PipelineRun> = {}): PipelineRun {
  return {
    id: 'run-1',
    workspaceId: 'ws-1',
    ticket: 'Add health check endpoint',
    startLayer: 'hub',
    status: 'DONE',
    useWorktrees: true,
    hopCount: 1,
    maxHops: 4,
    autoRetry: true,
    createdAt: '2026-12-27T10:00:00Z',
    updatedAt: '2026-12-27T10:05:00Z',
    layerOrder: ['backend', 'frontend'],
    layers: {
      backend: {
        layerId: 'backend',
        layerName: 'Backend',
        status: 'DONE',
        provider: 'antigravity',
        runtimeSec: 18,
        retryCount: 0,
        liveChangedFiles: ['[M] internal/server/health.go', 'README.md'],
      },
      frontend: {
        layerId: 'frontend',
        layerName: 'Frontend',
        status: 'FAILED',
        provider: 'antigravity',
        runtimeSec: 11,
        retryCount: 1,
      },
    },
    history: [],
    ...overrides,
  };
}

function makeLiveSnapshot(overrides: Partial<PipelineLiveSnapshot> = {}): PipelineLiveSnapshot {
  return {
    runId: 'run-1',
    workspaceId: 'ws-1',
    status: 'DONE',
    runCostUsd: 0.12,
    updatedAt: '2026-12-27T10:05:00Z',
    layers: [
      {
        layerId: 'backend',
        layerName: 'Backend',
        status: 'DONE',
        provider: 'antigravity',
        elapsedSec: 18,
        idleSec: 0,
        eventCount: 5,
        toolCallCount: 2,
        changedFiles: [
          { status: 'M', path: 'internal/server/health.go' },
          { status: 'A', path: 'internal/server/health_test.go' },
        ],
        recentCommits: ['feat: add health endpoint'],
        outputTail: ['ok health check'],
      },
      {
        layerId: 'frontend',
        layerName: 'Frontend',
        status: 'RUNNING',
        provider: 'antigravity',
        elapsedSec: 9,
        idleSec: 1,
        eventCount: 3,
        toolCallCount: 1,
        changedFiles: [{ status: 'M', path: 'src/app/app.component.ts' }],
        recentCommits: [],
        outputTail: ['compiling frontend'],
      },
    ],
    recentEvents: [],
    ...overrides,
  };
}

function makeEvent(overrides: Partial<BusEvent> = {}): BusEvent {
  return {
    id: 'ev-1',
    timestamp: '2026-12-27T10:02:00Z',
    workspaceId: 'ws-1',
    provider: 'antigravity',
    agentName: 'pipeline:backend',
    runId: 'run-1',
    type: 'stdout',
    message: 'running checks',
    ...overrides,
  };
}

function makeReview(overrides: Partial<PipelineReview> = {}): PipelineReview {
  return {
    runId: 'run-1',
    workspaceId: 'ws-1',
    ticket: 'Add health check endpoint',
    changedRepos: 2,
    layers: [
      {
        layerId: 'backend',
        layerName: 'Backend',
        repoPath: '/repo/backend',
        workDir: '/wt/backend',
        usingWorktree: true,
        branch: 'feat/agent-health',
        commitCount: 1,
        changedFiles: [{ status: 'M', path: 'internal/server/health.go' }],
        hasChanges: true,
      },
      {
        layerId: 'frontend',
        layerName: 'Frontend',
        repoPath: '/repo/frontend',
        workDir: '/wt/frontend',
        usingWorktree: true,
        branch: 'feat/agent-health',
        commitCount: 1,
        changedFiles: [{ status: 'M', path: 'src/app/app.component.ts' }],
        hasChanges: true,
      },
    ],
    ...overrides,
  };
}

function makePrPolicy(overrides: Partial<PRReviewPolicy> = {}): PRReviewPolicy {
  return {
    autoReviewPipelinePrs: true,
    autoReviewExternalPrs: false,
    postComment: true,
    ...overrides,
  };
}

function makePrReviewConfig(): WorkspacePRReviewConfigResponse {
  const policy = makePrPolicy();
  return {
    global: policy,
    hasOverride: false,
    effective: policy,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('PipelinesComponent', () => {
  let fixture: ComponentFixture<PipelinesComponent>;
  let component: PipelinesComponent;
  let httpMock: HttpTestingController;
  let state: WorkstationStateService;

  const getEl = (selector: string): Element | null =>
    (fixture.nativeElement as HTMLElement).querySelector(selector);

  const getTabButtons = (): HTMLButtonElement[] =>
    Array.from((fixture.nativeElement as HTMLElement).querySelectorAll('button[role="tab"]'));

  const flushInitialProviders = async (
    providers: ProviderStatus[] = [makeProvider()],
  ): Promise<void> => {
    const req = httpMock.expectOne('/api/providers');
    expect(req.request.method).toBe('GET');
    req.flush({
      providers,
      defaultProvider: 'claude-code',
      customProvider: {
        label: '',
        command: '',
        args: [],
        nonInteractiveFlags: [],
      },
    });
    await flushMicrotasks();
  };

  const setupWorkspace = async (options: {
    workspace?: Workspace;
    layers?: LayerConfig[];
    runs?: PipelineRun[];
    sshGroups?: SSHGroup[];
    sshHosts?: SSHHost[];
    schedules?: ScheduledTask[];
    liveSnapshot?: PipelineLiveSnapshot;
  } = {}): Promise<void> => {
    const ws = options.workspace ?? makeWorkspace();
    const layers = options.layers ?? [];
    const runs = options.runs ?? [];
    const sshGroups = options.sshGroups ?? [];
    const sshHosts = options.sshHosts ?? [];
    const schedules = options.schedules ?? [];

    await flushInitialProviders();
    state.workspaces.set([ws]);
    state.selectedWorkspaceId.set(ws.id);
    fixture.detectChanges();

    const layersReq = httpMock.expectOne(`/api/workspaces/${ws.id}/layers`);
    expect(layersReq.request.method).toBe('GET');
    layersReq.flush({ layers });

    const groupsReq = httpMock.expectOne('/api/ssh/groups');
    expect(groupsReq.request.method).toBe('GET');
    groupsReq.flush({ groups: sshGroups });

    const hostsReq = httpMock.expectOne('/api/ssh/hosts');
    expect(hostsReq.request.method).toBe('GET');
    hostsReq.flush({ hosts: sshHosts });

    const runsReq = httpMock.expectOne(`/api/workspaces/${ws.id}/pipeline/runs`);
    expect(runsReq.request.method).toBe('GET');
    runsReq.flush({ runs });

    const automationsReq = httpMock.expectOne(`/api/workspaces/${ws.id}/automations`);
    expect(automationsReq.request.method).toBe('GET');
    automationsReq.flush({ schedules });

    const prCfgReq = httpMock.expectOne(`/api/workspaces/${ws.id}/pr-review/config`);
    expect(prCfgReq.request.method).toBe('GET');
    prCfgReq.flush(makePrReviewConfig());

    const prOpenReq = httpMock.expectOne(`/api/workspaces/${ws.id}/pr-review/open`);
    expect(prOpenReq.request.method).toBe('GET');
    prOpenReq.flush({ prs: [] as WorkspaceOpenPR[], effective: makePrPolicy() });

    const prHistoryReq = httpMock.expectOne(`/api/workspaces/${ws.id}/pr-review/history`);
    expect(prHistoryReq.request.method).toBe('GET');
    prHistoryReq.flush({ reviews: [] as PRReviewReport[] });

    await flushMicrotasks();
    fixture.detectChanges();

    if (runs.length > 0) {
      const firstRun = runs[0];
      const liveReq = httpMock.expectOne(
        `/api/workspaces/${ws.id}/pipeline/${firstRun.id}/live`,
      );
      expect(liveReq.request.method).toBe('GET');
      liveReq.flush(options.liveSnapshot ?? makeLiveSnapshot({ runId: firstRun.id, workspaceId: ws.id }));
      await flushMicrotasks();
      fixture.detectChanges();
    }
  };

  beforeEach(async () => {
    vi.useFakeTimers();
    localStorage.clear();

    await TestBed.configureTestingModule({
      imports: [PipelinesComponent],
      providers: [
        provideRouter([]),
        provideHttpClient(withInterceptors([authInterceptor])),
        provideHttpClientTesting(),
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    state = TestBed.inject(WorkstationStateService);
    fixture = TestBed.createComponent(PipelinesComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    fixture.destroy();
    httpMock.verify();
    vi.useRealTimers();
    localStorage.clear();
  });

  describe('creation and empty state', () => {
    it('creates the component, fetches providers, and renders empty state without a selected workspace', async () => {
      await flushInitialProviders([makeProvider({ id: 'codex', name: 'Codex', binary: 'codex' })]);
      fixture.detectChanges();

      expect(component).toBeTruthy();
      expect(component.activeTab).toBe('live');
      expect(getEl('z-page-header')).not.toBeNull();
      expect(getEl('z-empty-state')?.textContent).toContain('Kein Workspace ausgewählt');
      expect(getEl('z-tab-group')).toBeNull();

      expect(component.providers()).toHaveLength(1);
      expect(component.resolvedProviders().map((p) => p.id)).toEqual(['codex']);
      expect(component.defaultProviderId()).toBe('claude-code');
      expect(component.layers()).toEqual([]);
      expect(component.activeRun()).toBeNull();
      expect(component.hubLayer()).toBeNull();
      expect(component.configuredDeployLayers()).toEqual([]);
      expect(component.isStartFormOpen()).toBe(true);
      expect(component.activeHubView()).toBeNull();
      expect(component.maxHopsPreview()).toBe(2);
      expect(component.liveLayersList()).toEqual([]);
      expect(component.totalLiveChangedFiles()).toBe(0);
      expect(component.liveOutputTailLines()).toEqual([]);
      expect(component.liveFeedEvents()).toEqual([]);
      expect(component.filteredLiveEvents()).toEqual([]);
      httpMock.expectNone('/api/workspaces/ws-1/layers');
    });

    it('falls back to state.providers when loading providers fails', async () => {
      const cached = makeProvider({ id: 'gemini', name: 'Gemini', binary: 'gemini' });
      state.providers.set([cached]);

      const req = httpMock.expectOne('/api/providers');
      req.flush({ error: 'offline' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.providers()).toEqual([cached]);
      expect(component.resolvedProviders()).toEqual([cached]);
    });
  });

  describe('workspace-loaded states', () => {
    it('loads workspace data with zero runs and keeps the start form open', async () => {
      const hub = makeLayer({ id: 'hub', name: 'Steuerer', role: 'orchestrator', maxHops: 4 });
      const backend = makeLayer({ id: 'backend', name: 'Backend', deployMode: 'ssh', maxHops: 2 });

      await setupWorkspace({
        layers: [backend, hub],
        runs: [],
        sshGroups: [makeSSHGroup()],
        sshHosts: [makeSSHHost()],
        schedules: [
          makeTask({ id: 'enabled-evt', enabled: true, triggerEvent: 'pipeline.completed' }),
          makeTask({ id: 'disabled-evt', enabled: false, triggerEvent: 'deploy.failed' }),
          makeTask({ id: 'cron-only', enabled: true, triggerEvent: '' }),
        ],
      });

      expect(getEl('z-empty-state')).toBeNull();
      expect(getEl('z-tab-group')).not.toBeNull();
      expect(getEl('z-page-header')?.textContent).toContain('Zenit Platform');
      expect(component.layers()).toHaveLength(2);
      expect(component.sshGroups()).toHaveLength(1);
      expect(component.sshHosts()).toHaveLength(1);
      expect(component.startLayer).toBe('hub');
      expect(component.eventAutomations().map((t) => t.id)).toEqual(['enabled-evt']);
      expect(component.activeRun()).toBeNull();
      expect(component.isStartFormOpen()).toBe(true);

      component.toggleStartForm();
      expect(component.showStartForm()).toBe(true);
      expect(component.isStartFormOpen()).toBe(true);
      httpMock.expectNone('/api/workspaces/ws-1/pipeline/run-1/live');
    });

    it('loads pipeline runs and live snapshot, collapsing the start form by default', async () => {
      const run1 = makeRun({ id: 'run-1', status: 'DONE' });
      const run2 = makeRun({ id: 'run-2', status: 'RUNNING', ticket: 'Second run' });
      const snapshot = makeLiveSnapshot({ runId: 'run-1', runCostUsd: 0.42 });

      await setupWorkspace({
        layers: [makeLayer({ id: 'backend', maxHops: 5 })],
        runs: [run1, run2],
        liveSnapshot: snapshot,
      });

      expect(component.activeRun()?.id).toBe('run-1');
      expect(component.liveSnapshot()?.runCostUsd).toBe(0.42);
      expect(component.isStartFormOpen()).toBe(false);

      component.toggleStartForm();
      expect(component.isStartFormOpen()).toBe(true);
      component.toggleStartForm();
      expect(component.isStartFormOpen()).toBe(false);

      component.onSelectRun('run-2');
      expect(component.activeRun()?.id).toBe('run-2');
      fixture.detectChanges();

      const liveReq = httpMock.expectOne('/api/workspaces/ws-1/pipeline/run-2/live');
      expect(liveReq.request.method).toBe('GET');
      liveReq.flush(makeLiveSnapshot({ runId: 'run-2', status: 'RUNNING' }));
      await flushMicrotasks();
    });
  });

  describe('tab switching', () => {
    it('switches across tabs, loads review data on review tab, and mounts PR review and config tabs', async () => {
      const run = makeRun({ id: 'run-1' });
      await setupWorkspace({
        layers: [makeLayer({ id: 'backend' }), makeLayer({ id: 'frontend' })],
        runs: [run],
      });

      const tabButtons = getTabButtons();
      expect(tabButtons).toHaveLength(4);
      expect(tabButtons[0].getAttribute('aria-selected')).toBe('true');

      // Switch to Cross-Repo Review tab -> triggers GET /review and selects DONE changed layers.
      tabButtons[1].click();
      const reviewReq = httpMock.expectOne('/api/workspaces/ws-1/pipeline/run-1/review');
      expect(reviewReq.request.method).toBe('GET');
      reviewReq.flush(makeReview({ runId: 'run-1' }));
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.activeTab).toBe('review');
      expect(tabButtons[1].getAttribute('aria-selected')).toBe('true');
      expect(getEl('app-pipeline-review-tab')).not.toBeNull();
      expect(component.reviewData()?.runId).toBe('run-1');
      expect(component.selectedPRLayerIds()).toEqual(['backend']);

      // Switch to MR / PR Review tab (requests already flushed when tab group mounted in setupWorkspace).
      tabButtons[2].click();
      fixture.detectChanges();
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.activeTab).toBe('pr-review');
      expect(tabButtons[2].getAttribute('aria-selected')).toBe('true');
      expect(getEl('app-pipeline-pr-review-tab')).not.toBeNull();

      // Switch to Layer-Konfigurator tab.
      tabButtons[3].click();
      fixture.detectChanges();

      expect(component.activeTab).toBe('config');
      expect(tabButtons[3].getAttribute('aria-selected')).toBe('true');
      expect(getEl('app-pipeline-config-tab')).not.toBeNull();

      // Switch back to Live tab.
      tabButtons[0].click();
      fixture.detectChanges();

      expect(component.activeTab).toBe('live');
      expect(tabButtons[0].getAttribute('aria-selected')).toBe('true');
      expect(getEl('app-pipeline-config-tab')).toBeNull();
    });

    it('skips loading review data when switching to review tab without an active run', async () => {
      await setupWorkspace({ layers: [], runs: [] });

      component.onTabChange('review');
      expect(component.activeTab).toBe('review');
      httpMock.expectNone((req) => req.url.endsWith('/review'));
    });
  });

  describe('computed signals', () => {
    it('computes configuredDeployLayers, hubLayer, defaultProviderId, and maxHopsPreview', async () => {
      await setupWorkspace({
        workspace: makeWorkspace({ defaultProvider: 'codex' }),
        layers: [
          makeLayer({ id: 'docs', name: 'Docs', role: 'docs', deployMode: 'none', maxHops: 5 }),
          makeLayer({ id: 'hub', name: 'Hub', role: 'Orchestrator', maxHops: 2 }),
          makeLayer({ id: 'api', name: 'API', role: 'backend', deployMode: 'ssh', maxHops: 2 }),
          makeLayer({
            id: 'web',
            name: 'Web',
            role: 'frontend',
            deployProfiles: [{ environment: 'prod', mode: 'gitlab-ci' }],
            maxHops: 2,
          }),
        ],
        runs: [],
      });

      expect(component.configuredDeployLayers().map((l) => l.id)).toEqual(['api', 'web']);
      expect(component.hubLayer()?.id).toBe('hub');
      expect(component.defaultProviderId()).toBe('codex');
      expect(component.maxHopsPreview()).toBe(5);
    });

    it('resolves activeHubView preferring matching liveSnapshot over run.hubView', async () => {
      const runHub: SteuererHubView = {
        hubLayerId: 'hub',
        planRationale: 'from run',
        nodes: [],
        edges: [],
      };
      const snapHub: SteuererHubView = {
        hubLayerId: 'hub',
        planRationale: 'from snapshot',
        nodes: [],
        edges: [],
      };
      const run = makeRun({ id: 'run-1', hubView: runHub });

      await setupWorkspace({
        runs: [run],
        liveSnapshot: makeLiveSnapshot({ runId: 'run-1', hubView: snapHub }),
      });

      expect(component.activeHubView()?.planRationale).toBe('from snapshot');

      component.liveSnapshot.set(makeLiveSnapshot({ runId: 'other-run', hubView: snapHub }));
      expect(component.activeHubView()?.planRationale).toBe('from run');
    });

    it('computes liveLayersList, totalLiveChangedFiles, and liveOutputTailLines with filtering and 60-line cap', async () => {
      const run = makeRun({ id: 'run-1' });
      const longTail = Array.from({ length: 65 }, (_, i) => `line-${i + 1}`);
      const snapshot = makeLiveSnapshot({
        runId: 'run-1',
        layers: [
          {
            layerId: 'backend',
            layerName: 'Backend',
            status: 'DONE',
            provider: 'antigravity',
            elapsedSec: 12,
            idleSec: 0,
            eventCount: 2,
            toolCallCount: 1,
            changedFiles: [
              { status: 'M', path: 'a.go' },
              { status: 'A', path: 'b.go' },
            ],
            recentCommits: [],
            outputTail: longTail,
          },
          {
            layerId: 'frontend',
            layerName: 'Frontend',
            status: 'RUNNING',
            provider: 'antigravity',
            elapsedSec: 5,
            idleSec: 0,
            eventCount: 1,
            toolCallCount: 0,
            changedFiles: [{ status: 'M', path: 'c.ts' }],
            recentCommits: [],
            outputTail: ['fe-ready'],
          },
        ],
      });

      await setupWorkspace({ runs: [run], liveSnapshot: snapshot });

      expect(component.liveLayersList()).toHaveLength(2);
      expect(component.totalLiveChangedFiles()).toBe(3);

      const allTail = component.liveOutputTailLines();
      expect(allTail).toHaveLength(60);
      expect(allTail[0]).toBe('[backend] line-7');
      expect(allTail[59]).toBe('[frontend] fe-ready');

      component.liveLayerFilter.set('frontend');
      expect(component.liveOutputTailLines()).toEqual(['[frontend] fe-ready']);

      // Falls back to run.layers when liveSnapshot does not match or has no layers.
      component.liveSnapshot.set(null);
      const fallbackLayers = component.liveLayersList();
      expect(fallbackLayers.map((l) => l.layerId)).toEqual(['backend', 'frontend']);
      expect(fallbackLayers[0].changedFiles).toEqual([
        { status: 'M', path: 'internal/server/health.go' },
        { status: 'M', path: 'README.md' },
      ]);
      expect(component.totalLiveChangedFiles()).toBe(2);
    });

    it('merges, deduplicates, sorts, and filters liveFeedEvents across snapshot and state', async () => {
      const run = makeRun({ id: 'run-1' });
      const snapEvents: BusEvent[] = [
        makeEvent({
          id: 'ev-tool',
          timestamp: '2026-12-27T10:01:00Z',
          type: 'tool_call',
          agentName: 'pipeline:backend',
          message: 'snapshot copy',
        }),
        makeEvent({
          id: 'ev-out',
          timestamp: '2026-12-27T10:02:00Z',
          type: 'stdout',
          agentName: 'pipeline:frontend',
          message: 'build stdout',
        }),
      ];
      const stateEvents: BusEvent[] = [
        makeEvent({
          id: 'ev-tool',
          timestamp: '2026-12-27T10:01:00Z',
          type: 'tool_call',
          agentName: 'pipeline:backend',
          message: 'state copy',
        }),
        makeEvent({
          id: 'ev-files',
          timestamp: '2026-12-27T10:03:00Z',
          type: 'chat',
          agentName: 'pipeline:backend',
          message: 'files updated',
          data: { liveFiles: ['a.go'] },
        }),
        makeEvent({
          id: 'ev-err',
          timestamp: '2026-12-27T10:04:00Z',
          type: 'stderr',
          agentName: 'custom',
          data: { layerId: 'frontend' },
          message: 'lint warning',
        }),
        makeEvent({
          id: 'ev-metric',
          timestamp: '2026-12-27T10:05:00Z',
          type: 'metric',
          agentName: 'pipeline:backend',
          message: 'heartbeat',
        }),
        makeEvent({
          id: 'ev-other-run',
          timestamp: '2026-12-27T10:06:00Z',
          runId: 'run-999',
          type: 'error',
          message: 'unrelated run error',
        }),
      ];

      state.eventsByWorkspace.set({ 'ws-1': stateEvents });

      await setupWorkspace({
        runs: [run],
        liveSnapshot: makeLiveSnapshot({ runId: 'run-1', recentEvents: snapEvents }),
      });

      const feed = component.liveFeedEvents();
      expect(feed.map((ev) => ev.id)).toEqual(['ev-metric', 'ev-err', 'ev-files', 'ev-out', 'ev-tool']);
      expect(feed.find((ev) => ev.id === 'ev-tool')?.message).toBe('state copy');

      component.liveTypeFilter.set('tools');
      expect(component.filteredLiveEvents().map((ev) => ev.id)).toEqual(['ev-tool']);

      component.liveTypeFilter.set('output');
      expect(component.filteredLiveEvents().map((ev) => ev.id)).toEqual(['ev-files', 'ev-out']);

      component.liveTypeFilter.set('files');
      expect(component.filteredLiveEvents().map((ev) => ev.id)).toEqual(['ev-files']);

      component.liveTypeFilter.set('errors');
      expect(component.filteredLiveEvents().map((ev) => ev.id)).toEqual(['ev-err']);

      component.liveTypeFilter.set('metrics');
      expect(component.filteredLiveEvents().map((ev) => ev.id)).toEqual(['ev-metric']);

      component.liveTypeFilter.set('all');
      component.liveLayerFilter.set('frontend');
      expect(component.filteredLiveEvents().map((ev) => ev.id)).toEqual(['ev-err', 'ev-out']);
    });
  });
});
