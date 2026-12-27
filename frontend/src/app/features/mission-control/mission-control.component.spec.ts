import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { ZToast } from 'zenit-ui';
import type {
  AgentFile,
  BusEvent,
  ContextBreakdown,
  ContextPressure,
  HandoffRecord,
  Job,
  LayerConfig,
  ModelOption,
  PipelineRun,
  ProviderStatus,
  SubagentRun,
  WorkflowTemplate,
  Workspace,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { MissionControlComponent } from './mission-control.component';

interface MockZToast {
  readonly show: ReturnType<typeof vi.fn<ZToast['show']>>;
  readonly info: ReturnType<typeof vi.fn<ZToast['info']>>;
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

interface WorkspaceDocsPayload {
  handoff?: string;
  contracts?: string;
  agents?: AgentFile[];
  pressure?: ContextPressure | null;
  history?: Job[];
  subagentRuns?: SubagentRun[];
  templates?: WorkflowTemplate[];
  model?: string;
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'backend',
    name: 'Backend API',
    role: 'backend',
    path: '/repos/zenit-ops-api',
    provider: 'claude-code',
    ...overrides,
    triggers: overrides.triggers ?? [],
    canRequest: overrides.canRequest ?? [],
    requireApproval: overrides.requireApproval ?? false,
    maxHops: overrides.maxHops ?? 2,
  };
}

function makeJob(overrides: Partial<Job> = {}): Job {
  const id = overrides.id ?? 'job-1';
  return {
    id,
    workspaceId: 'ws-1',
    workspacePath: '/repos/zenit-ops',
    provider: 'claude-code',
    model: 'sonnet',
    effort: 'medium',
    agentName: 'master',
    mode: 'chat',
    prompt: 'Analyze repository status',
    status: 'COMPLETED',
    createdAt: '2026-12-27T10:00:00Z',
    durationSec: 18,
    totalTokens: 1500,
    costUsd: 0.04,
    ...overrides,
  };
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: '/repos/zenit-ops',
    group: 'platform',
    defaultProvider: 'claude-code',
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
    id: 'claude-code',
    name: 'Claude Code',
    binary: 'claude',
    found: true,
    flags: [],
    models: [
      { id: 'sonnet', label: 'Sonnet', tier: 'balanced' },
      { id: 'opus', label: 'Opus', tier: 'deep' },
    ],
    ...overrides,
  };
}

function makeAgentFile(overrides: Partial<AgentFile> = {}): AgentFile {
  const name = overrides.name ?? 'security-auditor.md';
  return {
    name,
    path: `.agent/agents/${name}`,
    content: '# Security Auditor\n\nAudit auth boundaries.',
    spec: {
      id: 'security-auditor',
      title: 'Security Auditor',
      tier: 'deep',
      access: 'read-only',
      timeoutSec: 120,
      rules: ['01-zenit-ui-tokens.md', '02-self-improvement-loop.md'],
      allowedMcpTools: ['zenit_self_status', 'zenit_self_verify', 'zenit_self_promote'],
    },
    ...overrides,
  };
}

function makeSubagentRun(overrides: Partial<SubagentRun> = {}): SubagentRun {
  return {
    id: 'subrun-1',
    jobId: 'job-sub-1',
    workspaceId: 'ws-1',
    spanId: 'span-1',
    subagentId: 'security-auditor',
    access: 'read-only',
    repoPath: '/repos/zenit-ops',
    workDir: '/repos/zenit-ops/.worktrees/subrun-1',
    usingWorktree: true,
    provider: 'claude-code',
    prompt: 'Check auth middleware',
    status: 'RUNNING',
    createdAt: '2026-12-27T11:30:00Z',
    runtimeSec: 42,
    ...overrides,
  };
}

function makeContextPressure(overrides: Partial<ContextPressure> = {}): ContextPressure {
  return {
    workspaceId: 'ws-1',
    model: 'sonnet',
    contextWindow: 200000,
    estimatedTokens: 84000,
    percentUsed: 42,
    level: 'healthy',
    recommendHandoff: false,
    message: 'Kontextauslastung im grünen Bereich.',
    recentJobCount: 4,
    ...overrides,
  };
}

function makeContextBreakdown(overrides: Partial<ContextBreakdown> = {}): ContextBreakdown {
  return {
    workspaceId: 'ws-1',
    policyTokens: 400,
    memoryTokens: 300,
    graphTokens: 600,
    sshTokens: 100,
    promptTokens: 50,
    totalTokens: 1450,
    sections: [],
    ...overrides,
  };
}

function makeHandoffRecord(overrides: Partial<HandoffRecord> = {}): HandoffRecord {
  return {
    id: 'handoff-1',
    workspaceId: 'ws-1',
    title: 'Session Checkpoint',
    trigger: 'context_threshold',
    summary: 'Compressed state after backend refactor.',
    changedFiles: ['internal/server/server.go'],
    openTasks: ['Verify browser walkthrough'],
    keyDecisions: ['Keep isolated dev home'],
    graphHighlights: [],
    nextSteps: ['Run self-verify'],
    resumePrompt: 'Continue from HANDOFF.md',
    markdown: '# Compressed Handoff\n\nReady for fresh session.',
    tokenEstimate: 620,
    savedTokensEstimate: 12000,
    createdAt: '2026-12-27T12:00:00Z',
    ...overrides,
  };
}

function makeBusEvent(overrides: Partial<BusEvent> = {}): BusEvent {
  return {
    id: 'ev-1',
    timestamp: '2026-12-27T12:05:00Z',
    workspaceId: 'ws-1',
    provider: 'claude-code',
    agentName: 'master',
    type: 'chat',
    message: 'Orchestrator initialized',
    ...overrides,
  };
}

function makeWorkflowTemplate(overrides: Partial<WorkflowTemplate> = {}): WorkflowTemplate {
  return {
    id: 'tpl-verify',
    title: 'Qualitäts-Check',
    category: 'review',
    mode: 'verifier',
    recommendedModel: 'gemini-4-neon',
    recommendedEffort: 'high',
    description: 'Prüfe Build, Tests und git diff.',
    prompt: 'Prüfe Build, Tests und git diff.',
    ...overrides,
  };
}

function makePipelineRun(overrides: Partial<PipelineRun> = {}): PipelineRun {
  return {
    id: 'pipe-1',
    workspaceId: 'ws-1',
    ticket: 'Implement cross-repo feature',
    startLayer: 'backend',
    status: 'RUNNING',
    useWorktrees: true,
    hopCount: 0,
    maxHops: 4,
    autoRetry: true,
    createdAt: '2026-12-27T12:10:00Z',
    updatedAt: '2026-12-27T12:10:00Z',
    layerOrder: ['backend', 'frontend'],
    layers: {},
    ...overrides,
    history: overrides.history ?? [],
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('MissionControlComponent', () => {
  let fixture: ComponentFixture<MissionControlComponent> | undefined;
  let component: MissionControlComponent;
  let state: WorkstationStateService;
  let router: Router;
  let httpMock: HttpTestingController;
  let mockToast: MockZToast;

  const getRoot = (): HTMLElement => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return fixture.nativeElement as HTMLElement;
  };

  const getTabs = (): HTMLButtonElement[] =>
    Array.from(getRoot().querySelectorAll<HTMLButtonElement>('button[role="tab"]'));

  const createFixture = (): ComponentFixture<MissionControlComponent> => {
    fixture = TestBed.createComponent(MissionControlComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
    return fixture;
  };

  const flushTemplates = (templates: WorkflowTemplate[] = [makeWorkflowTemplate()]): void => {
    const req = httpMock.expectOne('/api/workflows/templates');
    expect(req.request.method).toBe('GET');
    req.flush({ templates });
  };

  const flushWorkspaceDocs = (
    workspaceId: string,
    payload: WorkspaceDocsPayload = {},
  ): void => {
    const handoffReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/docs/HANDOFF.md`);
    expect(handoffReq.request.method).toBe('GET');
    handoffReq.flush({ name: 'HANDOFF.md', content: payload.handoff ?? '' });

    const contractsReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/docs/CONTRACTS.md`);
    expect(contractsReq.request.method).toBe('GET');
    contractsReq.flush({ name: 'CONTRACTS.md', content: payload.contracts ?? '' });

    const agentsReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/agents`);
    expect(agentsReq.request.method).toBe('GET');
    agentsReq.flush({ agents: payload.agents ?? [] });

    const pressureQuery = payload.model ? `?model=${encodeURIComponent(payload.model)}` : '';
    const pressureReq = httpMock.expectOne(
      `/api/workspaces/${workspaceId}/context/pressure${pressureQuery}`,
    );
    expect(pressureReq.request.method).toBe('GET');
    pressureReq.flush(payload.pressure === undefined ? makeContextPressure({ workspaceId }) : payload.pressure);

    const historyReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/jobs/history?limit=25`);
    expect(historyReq.request.method).toBe('GET');
    historyReq.flush({ jobs: payload.history ?? [] });

    const subRunsReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/subagents/runs`);
    expect(subRunsReq.request.method).toBe('GET');
    subRunsReq.flush({ runs: payload.subagentRuns ?? [] });
  };

  const mountWithWorkspace = async (
    ws: Workspace = makeWorkspace(),
    payload: WorkspaceDocsPayload = {},
  ): Promise<ComponentFixture<MissionControlComponent>> => {
    state.workspaces.set([ws]);
    state.selectedWorkspaceId.set(ws.id);
    const created = createFixture();
    flushTemplates(payload.templates);
    flushWorkspaceDocs(ws.id, payload);
    await flushMicrotasks();
    created.detectChanges();
    return created;
  };

  beforeEach(async () => {
    localStorage.clear();
    mockToast = {
      show: vi.fn<ZToast['show']>(() => 1),
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 1),
      warning: vi.fn<ZToast['warning']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [MissionControlComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ZToast, useValue: mockToast },
      ],
    }).compileComponents();

    state = TestBed.inject(WorkstationStateService);
    state.wsConnected.set(true);
    state.activeProvider.set('claude-code');
    state.providers.set([makeProvider()]);
    router = TestBed.inject(Router);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = undefined;
    httpMock.verify();
    localStorage.clear();
  });

  describe('component creation and empty state', () => {
    it('creates the component and renders empty state when no workspace is selected', async () => {
      const created = createFixture();
      const templates = [makeWorkflowTemplate()];
      flushTemplates(templates);
      await flushMicrotasks();
      created.detectChanges();

      expect(component).toBeTruthy();
      expect(component.workflowTemplates()).toEqual(templates);
      expect(component.activeDocTab()).toBe('handoff');
      expect(component.selectedProvider()).toBe('claude-code');

      const emptyState = getRoot().querySelector('z-empty-state');
      expect(emptyState).not.toBeNull();
      expect(getRoot().textContent).toContain('Willkommen bei Zenit Ops');
      expect(getRoot().textContent).toContain('Geführte Einrichtung starten');
      expect(getRoot().querySelector('.mc-layout-grid')).toBeNull();

      const setupLinks = Array.from(getRoot().querySelectorAll<HTMLAnchorElement>('a[href="/setup"]'));
      expect(setupLinks.length).toBeGreaterThanOrEqual(1);
    });

    it('falls back to empty workflow templates when template loading fails', async () => {
      const created = createFixture();
      const req = httpMock.expectOne('/api/workflows/templates');
      req.flush({ error: 'unavailable' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      created.detectChanges();

      expect(component.workflowTemplates()).toEqual([]);
      expect(getRoot().querySelector('z-empty-state')).not.toBeNull();
    });
  });

  describe('workspace-loaded state (docs, agents, history, queue)', () => {
    it('loads docs, agents, pressure, history, and renders queue state', async () => {
      const activeJob = makeJob({
        id: 'job-active-1',
        status: 'RUNNING',
        mode: 'round',
        model: 'opus',
        effort: 'high',
      });
      const queuedJob = makeJob({
        id: 'job-queued-1',
        status: 'QUEUED',
        provider: 'antigravity',
        mode: 'verifier',
        model: 'gemini-4-neon',
      });
      const historyJob = makeJob({
        id: 'job-hist-1',
        status: 'COMPLETED',
        rawPrompt: 'Refactor API handler',
      });
      const agent = makeAgentFile();
      const subRun = makeSubagentRun();
      const ws = makeWorkspace({
        runtime: {
          workspaceId: 'ws-1',
          status: 'RUNNING',
          activeJob,
          queue: [queuedJob],
        },
      });

      await mountWithWorkspace(ws, {
        handoff: '# Current Handoff\n\nAll gates prepared.',
        contracts: '# API Contracts\n\nGET /api/health',
        agents: [agent],
        pressure: makeContextPressure({ percentUsed: 42, level: 'healthy' }),
        history: [historyJob],
        subagentRuns: [subRun],
      });

      expect(component.loadingJobHistory()).toBe(false);
      expect(component.handoffContent()).toBe('# Current Handoff\n\nAll gates prepared.');
      expect(component.contractsContent()).toBe('# API Contracts\n\nGET /api/health');
      expect(component.subagents()).toEqual([agent]);
      expect(component.selectedAgentName()).toBe('security-auditor.md');
      expect(component.selectedAgentContent()).toBe(agent.content);
      expect(component.selectedAgentSpec()).toEqual(agent.spec);
      expect(component.subagentRuns()).toEqual([subRun]);
      expect(component.jobHistory()).toEqual([historyJob]);
      expect(component.contextPressure()?.percentUsed).toBe(42);

      expect(getRoot().querySelector('app-mission-control-stream-panel')).not.toBeNull();
      expect(getRoot().querySelector('app-mission-control-composer-panel')).not.toBeNull();
      expect(getRoot().querySelector('app-mission-control-queue-panel')).not.toBeNull();
      expect(getRoot().querySelector('app-mission-control-harness-panel')).not.toBeNull();

      const text = getRoot().textContent ?? '';
      expect(text).toMatch(/Kontext\s+42\s+%/);
      expect(text).toContain('job-active-1 · claude-code');
      expect(text).toContain('Warteschlange (1)');
      expect(text).toContain('job-queued-1 · antigravity');

      const stopBtn = Array.from(getRoot().querySelectorAll<HTMLButtonElement>('button')).find(
        (btn) => btn.textContent?.includes('Stop / Kill'),
      );
      expect(stopBtn?.disabled).toBe(false);

      const handoffEditor = getRoot().querySelector<HTMLTextAreaElement>('#mc-handoff-editor');
      expect(handoffEditor?.value).toBe('# Current Handoff\n\nAll gates prepared.');
    });

    it('clears selected agent fields when workspace has no subagents and disables stop when idle', async () => {
      await mountWithWorkspace(makeWorkspace(), { agents: [], history: [], subagentRuns: [] });

      expect(component.subagents()).toEqual([]);
      expect(component.selectedAgentName()).toBe('');
      expect(component.selectedAgentContent()).toBe('');
      expect(component.selectedAgentSpec()).toBeNull();
      expect(getRoot().textContent).toContain('Kein aktiver Schreibprozess.');

      const stopBtn = Array.from(getRoot().querySelectorAll<HTMLButtonElement>('button')).find(
        (btn) => btn.textContent?.includes('Stop / Kill'),
      );
      expect(stopBtn?.disabled).toBe(true);
    });

    it('handles partial doc load failures gracefully without sticking loading flag', async () => {
      const ws = makeWorkspace();
      state.workspaces.set([ws]);
      state.selectedWorkspaceId.set(ws.id);
      const created = createFixture();
      flushTemplates();

      httpMock
        .expectOne('/api/workspaces/ws-1/docs/HANDOFF.md')
        .flush({ error: 'missing' }, { status: 404, statusText: 'Not Found' });
      httpMock
        .expectOne('/api/workspaces/ws-1/docs/CONTRACTS.md')
        .flush({ name: 'CONTRACTS.md', content: '# Contracts OK' });
      httpMock
        .expectOne('/api/workspaces/ws-1/agents')
        .flush({ error: 'boom' }, { status: 500, statusText: 'Server Error' });
      httpMock
        .expectOne('/api/workspaces/ws-1/context/pressure')
        .flush({ error: 'boom' }, { status: 500, statusText: 'Server Error' });
      httpMock
        .expectOne('/api/workspaces/ws-1/jobs/history?limit=25')
        .flush({ error: 'boom' }, { status: 500, statusText: 'Server Error' });
      httpMock.expectOne('/api/workspaces/ws-1/subagents/runs').flush({ runs: [] });

      await flushMicrotasks();
      created.detectChanges();

      expect(component.loadingJobHistory()).toBe(false);
      expect(component.handoffContent()).toBe('');
      expect(component.contractsContent()).toBe('# Contracts OK');
      expect(component.subagents()).toEqual([]);
      expect(component.contextPressure()).toBeNull();
      expect(component.jobHistory()).toEqual([]);
    });
  });

  describe('budget-paused danger alert and context-warning status alert', () => {
    it('renders budget-paused danger alert only when runtime is BLOCKED with a blockReason', async () => {
      const blockedWs = makeWorkspace({
        runtime: {
          workspaceId: 'ws-1',
          status: 'BLOCKED',
          blockReason: 'Tagesbudget für claude-code erreicht (limit exceeded).',
          queue: [],
        },
      });
      await mountWithWorkspace(blockedWs);

      const dangerAlert = getRoot().querySelector('z-alert[role="alert"]');
      expect(dangerAlert).not.toBeNull();
      expect(dangerAlert?.classList.contains('z-alert--danger')).toBe(true);
      expect(dangerAlert?.textContent).toContain('Workspace pausiert (Budget-Wächter)');
      expect(dangerAlert?.textContent).toContain(
        'Tagesbudget für claude-code erreicht (limit exceeded).',
      );
      expect(getRoot().querySelector('z-alert[role="status"]')).toBeNull();

      state.workspaces.set([
        makeWorkspace({
          runtime: {
            workspaceId: 'ws-1',
            status: 'BLOCKED',
            blockReason: '',
            queue: [],
          },
        }),
      ]);
      fixture?.detectChanges();
      expect(getRoot().querySelector('z-alert[role="alert"]')).toBeNull();

      state.workspaces.set([makeWorkspace()]);
      fixture?.detectChanges();
      expect(getRoot().querySelector('z-alert[role="alert"]')).toBeNull();
    });

    it('renders context-warning status alert and creates a threshold handoff on button click', async () => {
      const warningPressure = makeContextPressure({
        percentUsed: 86,
        level: 'warning',
        recommendHandoff: true,
        message: 'Kontext fast voll — jetzt komprimieren.',
      });
      await mountWithWorkspace(makeWorkspace(), { pressure: warningPressure });

      const statusAlert = getRoot().querySelector('z-alert[role="status"]');
      expect(statusAlert).not.toBeNull();
      expect(statusAlert?.classList.contains('z-alert--warning')).toBe(true);
      expect(statusAlert?.getAttribute('aria-live')).toBe('polite');
      expect(statusAlert?.textContent).toContain('Kontext-Limit naht (86 %) — Handoff empfohlen');
      expect(statusAlert?.textContent).toContain('Kontext fast voll — jetzt komprimieren.');
      expect(statusAlert?.querySelector('a[href="/graph"]')?.textContent).toContain(
        'Handoff-Hub öffnen',
      );

      const compressBtn = Array.from(statusAlert?.querySelectorAll<HTMLButtonElement>('button') ?? []).find(
        (btn) => btn.textContent?.includes('Kontext jetzt als Handoff komprimieren'),
      );
      expect(compressBtn).toBeDefined();
      compressBtn?.click();

      const handoffReq = httpMock.expectOne('/api/workspaces/ws-1/handoffs');
      expect(handoffReq.request.method).toBe('POST');
      expect(handoffReq.request.body).toEqual({
        layerId: undefined,
        trigger: 'context_threshold',
      });
      const record = makeHandoffRecord({
        markdown: '# Fresh Handoff',
        tokenEstimate: 540,
      });
      handoffReq.flush({ handoff: record });

      await flushMicrotasks();

      const refreshedPressureReq = httpMock.expectOne('/api/workspaces/ws-1/context/pressure');
      expect(refreshedPressureReq.request.method).toBe('GET');
      refreshedPressureReq.flush(
        makeContextPressure({
          percentUsed: 24,
          level: 'healthy',
          recommendHandoff: false,
          message: 'Kontext wieder frei.',
        }),
      );

      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.creatingHandoff()).toBe(false);
      expect(component.handoffContent()).toBe('# Fresh Handoff');
      expect(component.contextPressure()?.percentUsed).toBe(24);
      expect(getRoot().querySelector('z-alert[role="status"]')).toBeNull();
      expect(mockToast.success).toHaveBeenCalledWith(expect.stringContaining('~540 Tokens'));
    });
  });

  describe('tab switching', () => {
    it('switches across handoff, contracts, subagents, and history tabs', async () => {
      const agent = makeAgentFile();
      const subRun = makeSubagentRun({ id: 'subrun-42', subagentId: 'security-auditor' });
      const failedJob = makeJob({
        id: 'job-fail-1',
        status: 'FAILED',
        rawPrompt: 'Deploy service update',
        error: 'go vet failed',
      });

      await mountWithWorkspace(makeWorkspace(), {
        handoff: '# Handoff Body',
        contracts: '# Contracts Body',
        agents: [agent],
        subagentRuns: [subRun],
        history: [failedJob],
      });

      const tabs = getTabs();
      expect(tabs).toHaveLength(4);
      expect(tabs[0].getAttribute('aria-selected')).toBe('true');
      expect(getRoot().querySelector('#mc-handoff-editor')).not.toBeNull();
      expect(getRoot().querySelector('#mc-contracts-editor')).toBeNull();

      tabs[1].click();
      fixture?.detectChanges();
      expect(component.activeDocTab()).toBe('contracts');
      expect(tabs[1].getAttribute('aria-selected')).toBe('true');
      expect(getRoot().querySelector('#mc-contracts-editor')).not.toBeNull();
      expect(getRoot().querySelector('#mc-handoff-editor')).toBeNull();

      tabs[2].click();
      fixture?.detectChanges();
      expect(component.activeDocTab()).toBe('subagents');
      expect(tabs[2].getAttribute('aria-selected')).toBe('true');
      const subagentsTab = getRoot().querySelector('app-mission-control-subagents-tab');
      expect(subagentsTab).not.toBeNull();
      expect(subagentsTab?.textContent).toContain('Tier: deep');
      expect(subagentsTab?.textContent).toContain('read-only');
      expect(subagentsTab?.textContent).toContain('Timeout: 120s');
      expect(subagentsTab?.textContent).toContain('2 Regeln');
      expect(subagentsTab?.textContent).toContain('3 MCP-Tools');
      expect(subagentsTab?.textContent).toContain('subrun-42');

      tabs[3].click();
      fixture?.detectChanges();
      expect(component.activeDocTab()).toBe('history');
      expect(tabs[3].getAttribute('aria-selected')).toBe('true');
      const historyItems = Array.from(getRoot().querySelectorAll('article.mc-history-item'));
      expect(historyItems).toHaveLength(1);
      expect(historyItems[0].classList.contains('mc-history-item--failed')).toBe(true);
      expect(historyItems[0].textContent).toContain('Deploy service update');
      expect(historyItems[0].textContent).toContain('go vet failed');

      tabs[0].click();
      fixture?.detectChanges();
      expect(component.activeDocTab()).toBe('handoff');
      expect(tabs[0].getAttribute('aria-selected')).toBe('true');
    });
  });

  describe('prompt dispatch', () => {
    it('dispatches master-orchestrator prompt on composer form submit and refreshes state', async () => {
      const refreshSpy = vi.spyOn(state, 'refreshWorkspaces').mockResolvedValue();
      await mountWithWorkspace(makeWorkspace());

      component.selectedModel.set('sonnet');
      component.selectedEffort.set('high');
      component.chatMode.set('round');
      component.chatPrompt.set('  Add unit tests for dispatcher  ');
      component.contextPreview.set(makeContextBreakdown());
      component.toggleContextOption('ssh', false);
      const previewReq = httpMock.expectOne('/api/workspaces/ws-1/context/preview');
      previewReq.flush(makeContextBreakdown());
      fixture?.detectChanges();

      const composerForm = getRoot().querySelector<HTMLFormElement>(
        'app-mission-control-composer-panel form',
      );
      expect(composerForm).not.toBeNull();
      composerForm?.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));

      expect(component.sending()).toBe(true);

      const runReq = httpMock.expectOne('/api/workspaces/ws-1/run');
      expect(runReq.request.method).toBe('POST');
      expect(runReq.request.body).toEqual({
        provider: 'claude-code',
        model: 'sonnet',
        effort: 'high',
        mode: 'round',
        prompt: 'Add unit tests for dispatcher',
        context: {
          includePolicies: true,
          includeMemory: true,
          includeGraph: true,
          includeSSH: false,
        },
      });
      runReq.flush({
        job: makeJob({ id: 'job-new-1' }),
        runtime: { workspaceId: 'ws-1', status: 'RUNNING', queue: [] },
      });

      await flushMicrotasks();

      const historyReq = httpMock.expectOne('/api/workspaces/ws-1/jobs/history?limit=25');
      expect(historyReq.request.method).toBe('GET');
      historyReq.flush({ jobs: [makeJob({ id: 'job-new-1', status: 'RUNNING' })] });

      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.sending()).toBe(false);
      expect(component.chatPrompt()).toBe('');
      expect(component.contextPreview()).toBeNull();
      expect(refreshSpy).toHaveBeenCalledTimes(1);
      expect(component.jobHistory()[0]?.id).toBe('job-new-1');
      expect(mockToast.success).toHaveBeenCalledWith(
        'Auftrag an Master-Orchestrator übergeben.',
      );
    });

    it('dispatches directly to selected layer and omits effort when disabled', async () => {
      const refreshSpy = vi.spyOn(state, 'refreshWorkspaces').mockResolvedValue();
      const nonEffortModel: ModelOption & { supportsEffort: boolean } = {
        id: 'gemini-4-neon-xhigh',
        label: 'Neon XHigh',
        supportsEffort: false,
      };
      state.providers.set([
        makeProvider({
          id: 'antigravity',
          name: 'Antigravity',
          binary: 'agy',
          models: [nonEffortModel],
        }),
      ]);
      const ws = makeWorkspace({
        layers: [makeLayer({ id: 'backend', provider: 'antigravity' })],
      });
      await mountWithWorkspace(ws);

      component.onTargetLayerChange('backend');
      component.onModelChange('gemini-4-neon-xhigh');
      component.selectedEffort.set('high');
      component.chatPrompt.set('Fix API validation');

      const sendPromise = component.sendChat();

      const layerReq = httpMock.expectOne('/api/workspaces/ws-1/layers/backend/run');
      expect(layerReq.request.method).toBe('POST');
      expect(layerReq.request.body).toEqual({
        provider: 'antigravity',
        model: 'gemini-4-neon-xhigh',
        effort: undefined,
        mode: 'chat',
        prompt: 'Fix API validation',
        context: {
          includePolicies: true,
          includeMemory: true,
          includeGraph: true,
          includeSSH: true,
        },
      });
      layerReq.flush({
        job: makeJob({ id: 'job-layer-1', layerId: 'backend' }),
        layer: makeLayer(),
        runtime: { workspaceId: 'ws-1', status: 'RUNNING', queue: [] },
      });

      await flushMicrotasks();

      const historyReq = httpMock.expectOne('/api/workspaces/ws-1/jobs/history?limit=25');
      historyReq.flush({ jobs: [] });
      await sendPromise;

      expect(refreshSpy).toHaveBeenCalledTimes(1);
      expect(mockToast.success).toHaveBeenCalledWith(
        'Auftrag direkt an Repo-Agent „backend“ übergeben.',
      );
    });

    it('skips dispatch for blank prompt and preserves prompt on HTTP error', async () => {
      await mountWithWorkspace(makeWorkspace());

      component.chatPrompt.set('   ');
      await component.sendChat();
      httpMock.expectNone('/api/workspaces/ws-1/run');

      component.chatPrompt.set('Run failing job');
      const sendPromise = component.sendChat();

      const failedReq = httpMock.expectOne('/api/workspaces/ws-1/run');
      failedReq.flush(
        { error: 'Budget-Limit erreicht' },
        { status: 429, statusText: 'Too Many Requests' },
      );
      await sendPromise;

      expect(component.sending()).toBe(false);
      expect(component.chatPrompt()).toBe('Run failing job');
      expect(mockToast.error).toHaveBeenCalledWith('Budget-Limit erreicht');
    });

    it('guards empty ticket and launches cross-repo pipeline with navigation', async () => {
      const navSpy = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
      const upsertSpy = vi.spyOn(state, 'upsertPipelineRun');
      const ws = makeWorkspace({
        layers: [
          makeLayer({ id: 'frontend', role: 'frontend', path: '/repos/web' }),
          makeLayer({ id: 'backend', role: 'backend', path: '/repos/api' }),
        ],
      });
      await mountWithWorkspace(ws);

      component.chatPrompt.set('  ');
      await component.startCrossRepoPipeline();
      expect(mockToast.error).toHaveBeenCalledWith(
        'Bitte zuerst ein Feature oder eine Aufgabe im Textfeld beschreiben.',
      );
      httpMock.expectNone('/api/workspaces/ws-1/pipeline/start');

      component.chatPrompt.set('Add billing webhook');
      const startPromise = component.startCrossRepoPipeline();

      const req = httpMock.expectOne('/api/workspaces/ws-1/pipeline/start');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        startLayer: 'backend',
        ticket: 'Add billing webhook',
        autoRetry: true,
      });
      const run = makePipelineRun({ id: 'pipe-99' });
      req.flush({ run });
      await startPromise;

      expect(component.sending()).toBe(false);
      expect(component.chatPrompt()).toBe('');
      expect(upsertSpy).toHaveBeenCalledWith(run);
      expect(navSpy).toHaveBeenCalledWith('/pipelines');
      expect(mockToast.success).toHaveBeenCalledWith('Cross-Repo-Pipeline pipe-99 gestartet!');
    });
  });

  describe('computed signals', () => {
    it('resolves effectiveProvider and availableModels with proper fallback order', async () => {
      const codexProvider = makeProvider({
        id: 'codex',
        name: 'Codex CLI',
        binary: 'codex',
        models: [{ id: 'codex-mini', label: 'Codex Mini', tier: 'fast' }],
      });
      const geminiProvider = makeProvider({
        id: 'gemini-cli',
        name: 'Gemini CLI',
        binary: 'gemini',
        models: [{ id: 'gemini-pro', label: 'Gemini Pro', tier: 'deep' }],
      });
      state.providers.set([codexProvider, geminiProvider]);

      await mountWithWorkspace(makeWorkspace({ defaultProvider: 'gemini-cli' }));

      expect(component.effectiveProvider()).toBe('claude-code');
      expect(component.availableModels()).toEqual([]);

      component.onProviderChange('codex');
      expect(component.effectiveProvider()).toBe('codex');
      expect(component.availableModels().map((m) => m.id)).toEqual(['codex-mini']);

      component.selectedProvider.set('');
      expect(component.effectiveProvider()).toBe('gemini-cli');
      expect(component.availableModels().map((m) => m.id)).toEqual(['gemini-pro']);

      state.workspaces.set([makeWorkspace({ defaultProvider: '' })]);
      expect(component.effectiveProvider()).toBe('codex');
      expect(component.availableModels().map((m) => m.id)).toEqual(['codex-mini']);

      state.providers.set([]);
      expect(component.effectiveProvider()).toBe('claude-code');
      expect(component.availableModels()).toEqual([]);
    });

    it('computes effortDisabled and clears effort when switching to non-effort model', async () => {
      const fixedModel: ModelOption & { supportsEffort: boolean } = {
        id: 'fixed-reasoning',
        label: 'Fixed Reasoning',
        supportsEffort: false,
      };
      const tunableModel: ModelOption & { supportsEffort: boolean } = {
        id: 'tunable-model',
        label: 'Tunable Model',
        supportsEffort: true,
      };
      state.providers.set([
        makeProvider({
          id: 'claude-code',
          models: [fixedModel, tunableModel],
        }),
      ]);
      await mountWithWorkspace(makeWorkspace());

      component.selectedEffort.set('high');
      component.onModelChange('tunable-model');
      expect(component.effortDisabled()).toBe(false);
      expect(component.selectedEffort()).toBe('high');

      component.onModelChange('fixed-reasoning');
      expect(component.effortDisabled()).toBe(true);
      expect(component.selectedEffort()).toBe('');

      component.selectedEffort.set('medium');
      component.onModelChange('gemini-4-neon-xhigh');
      expect(component.effortDisabled()).toBe(true);
      expect(component.selectedEffort()).toBe('');
    });

    it('computes filteredEvents by type and case-insensitive search query', async () => {
      const evChat = makeBusEvent({
        id: 'ev-chat',
        type: 'chat',
        agentName: 'master',
        provider: 'claude-code',
        message: 'Plan approved by user',
      });
      const evError = makeBusEvent({
        id: 'ev-err',
        type: 'error',
        agentName: 'security-auditor',
        provider: 'antigravity',
        message: 'Token check failed',
      });
      const evTool = makeBusEvent({
        id: 'ev-tool',
        type: 'tool_call',
        agentName: 'master',
        provider: 'codex',
        message: 'Running go vet',
      });
      state.eventsByWorkspace.set({ 'ws-1': [evChat, evError, evTool] });
      await mountWithWorkspace(makeWorkspace());

      expect(component.filteredEvents().map((e) => e.id)).toEqual(['ev-chat', 'ev-err', 'ev-tool']);

      component.typeFilter.set('error');
      expect(component.filteredEvents().map((e) => e.id)).toEqual(['ev-err']);

      component.typeFilter.set('all');
      component.searchQuery.set('ANTIGRAVITY');
      expect(component.filteredEvents().map((e) => e.id)).toEqual(['ev-err']);

      component.searchQuery.set('go vet');
      expect(component.filteredEvents().map((e) => e.id)).toEqual(['ev-tool']);

      component.searchQuery.set('master');
      expect(component.filteredEvents().map((e) => e.id)).toEqual(['ev-chat', 'ev-tool']);
    });

    it('computes selectedAgentSpec dynamically when selecting agents', async () => {
      const withSpec = makeAgentFile({ name: 'security-auditor.md' });
      const withoutSpec = makeAgentFile({ name: 'custom-helper.md', spec: undefined });
      await mountWithWorkspace(makeWorkspace(), { agents: [withSpec, withoutSpec] });

      expect(component.selectedAgentSpec()).toEqual(withSpec.spec);

      component.selectAgent('custom-helper.md');
      expect(component.selectedAgentSpec()).toBeNull();

      component.selectAgent('missing.md');
      expect(component.selectedAgentSpec()).toBeNull();
      expect(component.selectedAgentContent()).toBe('');
    });
  });
});
