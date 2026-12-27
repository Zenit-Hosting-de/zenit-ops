import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { computed, signal } from '@angular/core';
import type { Signal, WritableSignal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type { ZToastOptions } from 'zenit-ui';
import type {
  AgentBriefReport,
  ContextPressure,
  DetectedSolutionGroup,
  DoctorReport,
  LayerConfig,
  PipelineRun,
  ProjectTask,
  ProviderStatus,
  QualityReport,
  UsageSummary,
  Workspace,
  WorkspaceAuditReport,
} from '../../core/models';
import type { SelfDevStatus } from '../../core/selfdev.models';
import { WorkstationStateService } from '../../core/stream.service';
import { CockpitComponent } from './cockpit.component';

interface MockWorkstationState {
  readonly workspaces: WritableSignal<Workspace[]>;
  readonly selectedWorkspace: WritableSignal<Workspace | null>;
  readonly selectedWorkspaceIdResolved: Signal<string>;
  readonly providers: WritableSignal<ProviderStatus[]>;
  readonly activeProvider: WritableSignal<string>;
  readonly usageSummary: WritableSignal<UsageSummary | null>;
  readonly activePipelineRuns: WritableSignal<PipelineRun[]>;
  readonly refreshWorkspaces: ReturnType<typeof vi.fn<() => Promise<void>>>;
  readonly refreshTelemetry: ReturnType<typeof vi.fn<() => Promise<void>>>;
  readonly selectWorkspace: ReturnType<typeof vi.fn<(id: string, syncUrl?: boolean) => void>>;
  readonly upsertPipelineRun: ReturnType<typeof vi.fn<(run: PipelineRun) => void>>;
}

interface MockToast {
  readonly success: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly error: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly info: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
}

interface WorkspacePayloadOverrides {
  doctor?: DoctorReport;
  selfDev?: SelfDevStatus;
  audit?: WorkspaceAuditReport;
  pressure?: ContextPressure;
  tasks?: ProjectTask[];
  quality?: QualityReport | null;
  brief?: AgentBriefReport;
  runs?: PipelineRun[];
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'api',
    name: 'API Service',
    role: 'backend',
    path: '/repos/api',
    provider: 'antigravity',
    access: 'worktree-write',
    useWorktree: true,
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 4,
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
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeDoctorReport(overrides: Partial<DoctorReport> = {}): DoctorReport {
  return {
    ok: true,
    checkedAt: '2026-12-27T10:00:00Z',
    summary: { pass: 5, warn: 0, fail: 0 },
    checks: [],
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

function makeTask(overrides: Partial<ProjectTask> = {}): ProjectTask {
  return {
    id: 'task-1',
    workspaceId: 'ws-1',
    title: 'Sample task',
    description: '',
    status: 'backlog',
    priority: 'medium',
    tags: [],
    createdAt: '2026-12-27T09:00:00Z',
    updatedAt: '2026-12-27T09:30:00Z',
    ...overrides,
  };
}

function makeQualityReport(overrides: Partial<QualityReport> = {}): QualityReport {
  return {
    id: 'qr-1',
    workspaceId: 'ws-1',
    workspaceName: 'Zenit Ops',
    passed: true,
    totalChecks: 6,
    passedChecks: 6,
    failedChecks: 0,
    durationSec: 12.4,
    createdAt: '2026-12-27T10:00:00Z',
    checks: [],
    ...overrides,
  };
}

function makeAgentBrief(overrides: Partial<AgentBriefReport> = {}): AgentBriefReport {
  return {
    rootPath: '/repos/zenit-ops',
    generatedAt: '2026-12-27T10:00:00Z',
    totalFiles: 42,
    totalNodes: 310,
    totalEdges: 620,
    healthScore: 90,
    healthGrade: 'A',
    modularity: 0.82,
    contractCoverage: 88,
    cycleCount: 1,
    estimatedTokens: 740,
    topGodNodes: ['server.go'],
    keySubsystems: ['internal/server'],
    activeWarnings: [],
    briefMarkdown: '## Agent Brief\nAll systems healthy.',
    summary: 'Compact summary',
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

function makeSolutionGroup(
  overrides: Partial<DetectedSolutionGroup> = {},
): DetectedSolutionGroup {
  return {
    name: 'Acme Suite',
    parentPath: '/repos/acme',
    suggestedTopology: 'steuerer-hub',
    alreadyRegistered: false,
    repos: [
      {
        name: 'acme-api',
        path: '/repos/acme/api',
        isGitRepo: true,
        hasHarness: true,
        hasClaudeDir: false,
        techStack: ['Go'],
        suggestedRole: 'backend',
        registered: false,
      },
      {
        name: 'acme-web',
        path: '/repos/acme/web',
        isGitRepo: true,
        hasHarness: false,
        hasClaudeDir: false,
        techStack: ['Angular'],
        suggestedRole: 'frontend',
        registered: false,
      },
    ],
    ...overrides,
  };
}

function makeUsageSummary(overrides: Partial<UsageSummary> = {}): UsageSummary {
  return {
    todayTokens: 0,
    todayCostUsd: 0,
    weeklyTokens: 0,
    weeklyCostUsd: 0,
    byProvider: {},
    recentRecords: [],
    budgets: {},
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 8; i += 1) {
    await Promise.resolve();
  }
}

describe('CockpitComponent', () => {
  let fixture: ComponentFixture<CockpitComponent>;
  let component: CockpitComponent;
  let httpMock: HttpTestingController;
  let router: Router;
  let stateMock: MockWorkstationState;
  let toastMock: MockToast;

  const getEl = (selector: string): HTMLElement | null =>
    (fixture.nativeElement as HTMLElement).querySelector(selector);

  function initComponent(): void {
    fixture = TestBed.createComponent(CockpitComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  }

  function flushInitialEmpty(
    doctor: DoctorReport = makeDoctorReport(),
    solutionGroups: DetectedSolutionGroup[] = [],
  ): void {
    httpMock.expectOne('/api/system/doctor').flush(doctor);
    httpMock.expectOne('/api/fs/scan-repos').flush({ repos: [], solutionGroups });
  }

  function flushWorkspaceRequests(wsId: string, overrides: WorkspacePayloadOverrides = {}): void {
    httpMock
      .expectOne(`/api/workspaces/${wsId}/self-dev/status`)
      .flush(overrides.selfDev ?? makeSelfDevStatus());
    httpMock
      .expectOne(`/api/workspaces/${wsId}/repo/audit-all`)
      .flush(overrides.audit ?? makeAuditReport({ workspaceId: wsId }));
    httpMock
      .expectOne(`/api/workspaces/${wsId}/context/pressure`)
      .flush(overrides.pressure ?? makeContextPressure({ workspaceId: wsId }));
    httpMock
      .expectOne(`/api/workspaces/${wsId}/tasks`)
      .flush({ tasks: overrides.tasks ?? [] });
    httpMock
      .expectOne(`/api/workspaces/${wsId}/quality/latest`)
      .flush({ report: overrides.quality ?? null });
    httpMock
      .expectOne(`/api/workspaces/${wsId}/graph/brief?maxTokens=800`)
      .flush(overrides.brief ?? makeAgentBrief());
    httpMock
      .expectOne(`/api/workspaces/${wsId}/pipeline/runs`)
      .flush({ runs: overrides.runs ?? [] });
  }

  function flushInitialWorkspace(wsId: string, overrides: WorkspacePayloadOverrides = {}): void {
    httpMock.expectOne('/api/system/doctor').flush(overrides.doctor ?? makeDoctorReport());
    flushWorkspaceRequests(wsId, overrides);
  }

  beforeEach(async () => {
    const selectedWorkspace = signal<Workspace | null>(null);
    stateMock = {
      workspaces: signal<Workspace[]>([]),
      selectedWorkspace,
      selectedWorkspaceIdResolved: computed<string>(() => selectedWorkspace()?.id ?? ''),
      providers: signal<ProviderStatus[]>([]),
      activeProvider: signal<string>('antigravity'),
      usageSummary: signal<UsageSummary | null>(null),
      activePipelineRuns: signal<PipelineRun[]>([]),
      refreshWorkspaces: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
      refreshTelemetry: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
      selectWorkspace: vi.fn<(id: string, syncUrl?: boolean) => void>(),
      upsertPipelineRun: vi.fn<(run: PipelineRun) => void>(),
    };

    toastMock = {
      success: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(1),
      error: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(2),
      info: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(3),
    };

    await TestBed.configureTestingModule({
      imports: [CockpitComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: WorkstationStateService, useValue: stateMock },
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
    vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
    vi.spyOn(router, 'navigate').mockResolvedValue(true);
  });

  afterEach(() => {
    httpMock.verify();
    vi.restoreAllMocks();
  });

  describe('creation and empty state', () => {
    it('renders welcome state and loads doctor plus discovered solution groups when no workspace is selected', async () => {
      const group = makeSolutionGroup();
      const doctor = makeDoctorReport();

      initComponent();
      flushInitialEmpty(doctor, [group]);
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component).toBeTruthy();
      expect(getEl('h1')?.textContent?.trim()).toBe('Projekt-Cockpit');
      expect(getEl('app-cockpit-welcome')).not.toBeNull();
      expect(getEl('app-cockpit-hero')).toBeNull();
      expect(getEl('app-cockpit-quick-launcher')).toBeNull();
      expect(getEl('.cp-express-card')?.textContent).toContain('Acme Suite');

      expect(component.doctorReport()).toEqual(doctor);
      expect(component.welcomeGroups()).toEqual([group]);
      expect(component.quickMode()).toBe('prompt');
      expect(component.quickLayerId()).toBe('');
      expect(component.headerSubtitle()).toBe(
        'Dein ruhiger Startpunkt für Spezialisten-Audits, Live Agent Brief, Pipelines & Kontext-Hygiene.',
      );
      expect(component.blueprintDownloadFilename()).toBe('workspace-blueprint.json');
    });

    it('handles doctor and scan-repos errors gracefully in empty state', async () => {
      initComponent();
      httpMock
        .expectOne('/api/system/doctor')
        .flush({ error: 'doctor unavailable' }, { status: 500, statusText: 'Server Error' });
      httpMock
        .expectOne('/api/fs/scan-repos')
        .flush({ error: 'scan failed' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.doctorReport()).toBeNull();
      expect(component.welcomeGroups()).toEqual([]);
      expect(component.doctorPillStatus()).toBe('neutral');
      expect(component.doctorPillLabel()).toBe('System');
    });
  });

  describe('workspace-loaded state', () => {
    it('loads cockpit telemetry, selects orchestrator hub layer, and renders workspace sections', async () => {
      const layers: LayerConfig[] = [
        makeLayer({ id: 'api', name: 'API', role: 'backend' }),
        makeLayer({ id: 'steuerer', name: 'Hub', role: 'orchestrator' }),
      ];
      const ws = makeWorkspace({ id: 'ws-1', name: 'Zenit Ops', group: 'Plattform', layers });
      const audit = makeAuditReport({ averageScore: 88, grade: 'A', readyRepos: 3, totalRepos: 3 });
      const pressure = makeContextPressure({ estimatedTokens: 45000, contextWindow: 200000 });
      const tasks = [
        makeTask({ id: 't1', status: 'in_progress' }),
        makeTask({ id: 't2', status: 'done' }),
      ];
      const quality = makeQualityReport({ passed: true, passedChecks: 6, totalChecks: 6 });
      const brief = makeAgentBrief();
      const runs = [makePipelineRun({ id: 'run-live', status: 'RUNNING' })];
      const selfDev = makeSelfDevStatus();

      stateMock.workspaces.set([ws]);
      stateMock.selectedWorkspace.set(ws);

      initComponent();
      expect(component.loadingDashboard()).toBe(true);
      expect(component.loadingBrief()).toBe(true);

      flushInitialWorkspace('ws-1', {
        selfDev,
        audit,
        pressure,
        tasks,
        quality,
        brief,
        runs,
      });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getEl('app-cockpit-welcome')).toBeNull();
      expect(getEl('app-cockpit-hero')).not.toBeNull();
      expect(getEl('app-cockpit-quick-launcher')).not.toBeNull();
      expect(getEl('app-cockpit-specialists')).not.toBeNull();
      expect(getEl('app-cockpit-intelligence')).not.toBeNull();
      expect(getEl('app-cockpit-readiness-matrix')).not.toBeNull();
      expect(getEl('app-cockpit-diagnostics')).not.toBeNull();
      expect(getEl('app-cockpit-quality')).toBeNull();
      expect(getEl('app-cockpit-blueprint')).toBeNull();
      expect(getEl('.cp-kpi-strip')?.textContent).toContain('Zenit Ops');
      expect(getEl('.cp-active-strip')?.textContent).toContain('run-live');

      component.showDiagnostics.set(true);
      fixture.detectChanges();
      expect(getEl('app-cockpit-quality')).not.toBeNull();
      expect(getEl('app-cockpit-blueprint')).not.toBeNull();

      expect(component.loadingDashboard()).toBe(false);
      expect(component.loadingBrief()).toBe(false);
      expect(component.selfDevStatus()).toEqual(selfDev);
      expect(component.auditAll()).toEqual(audit);
      expect(component.pressure()).toEqual(pressure);
      expect(component.tasks()).toEqual(tasks);
      expect(component.qualityReport()).toEqual(quality);
      expect(component.agentBrief()).toEqual(brief);
      expect(component.fetchedPipelines()).toEqual(runs);
      expect(component.quickMode()).toBe('pipeline');
      expect(component.quickLayerId()).toBe('steuerer');
      expect(component.isQuickHubSelected()).toBe(true);
      expect(component.headerSubtitle()).toBe('Zenit Ops · Plattform · 3 Repositories');
      expect(component.blueprintDownloadFilename()).toBe('zenit-ops-blueprint.json');
    });

    it('defaults quick launcher to prompt mode when the workspace has no layers', async () => {
      const ws = makeWorkspace({ id: 'ws-1', group: '', layers: [] });
      stateMock.workspaces.set([ws]);
      stateMock.selectedWorkspace.set(ws);

      initComponent();
      flushInitialWorkspace('ws-1');
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.workspaceLayers()).toEqual([]);
      expect(component.quickMode()).toBe('prompt');
      expect(component.quickLayerId()).toBe('');
      expect(component.isQuickHubSelected()).toBe(false);
      expect(component.quickTargetHint()).toBe('Master-Orchestrator (Zenit Ops)');
    });

    it('captures audit and brief errors without blocking other dashboard panels', async () => {
      const ws = makeWorkspace({ id: 'ws-1' });
      const tasks = [makeTask({ id: 't1', status: 'backlog' })];
      stateMock.workspaces.set([ws]);
      stateMock.selectedWorkspace.set(ws);

      initComponent();
      httpMock.expectOne('/api/system/doctor').flush(makeDoctorReport());
      httpMock
        .expectOne('/api/workspaces/ws-1/self-dev/status')
        .flush({ error: 'not repo' }, { status: 404, statusText: 'Not Found' });
      httpMock
        .expectOne('/api/workspaces/ws-1/repo/audit-all')
        .flush({ error: 'audit failed' }, { status: 500, statusText: 'Server Error' });
      httpMock
        .expectOne('/api/workspaces/ws-1/context/pressure')
        .flush(makeContextPressure());
      httpMock.expectOne('/api/workspaces/ws-1/tasks').flush({ tasks });
      httpMock
        .expectOne('/api/workspaces/ws-1/quality/latest')
        .flush({ report: makeQualityReport() });
      httpMock
        .expectOne('/api/workspaces/ws-1/graph/brief?maxTokens=800')
        .flush({ error: 'graph missing' }, { status: 404, statusText: 'Not Found' });
      httpMock.expectOne('/api/workspaces/ws-1/pipeline/runs').flush({ runs: [] });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loadingDashboard()).toBe(false);
      expect(component.loadingBrief()).toBe(false);
      expect(component.selfDevStatus()).toBeNull();
      expect(component.auditAll()).toBeNull();
      expect(component.auditError()).toBe('audit failed');
      expect(component.agentBrief()).toBeNull();
      expect(component.briefError()).toBe('graph missing');
      expect(component.tasks()).toEqual(tasks);
      expect(component.qualityReport()?.id).toBe('qr-1');
    });

    it('resets workspace signals and loads welcome discovery when workspace is cleared', async () => {
      const ws = makeWorkspace({
        id: 'ws-1',
        layers: [makeLayer({ id: 'api', name: 'API', role: 'backend' })],
      });
      stateMock.workspaces.set([ws]);
      stateMock.selectedWorkspace.set(ws);

      initComponent();
      flushInitialWorkspace('ws-1', { tasks: [makeTask()] });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.tasks()).toHaveLength(1);
      expect(component.auditAll()).not.toBeNull();

      stateMock.workspaces.set([]);
      stateMock.selectedWorkspace.set(null);
      fixture.detectChanges();

      httpMock.expectOne('/api/fs/scan-repos').flush({ repos: [], solutionGroups: [] });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getEl('app-cockpit-welcome')).not.toBeNull();
      expect(component.auditAll()).toBeNull();
      expect(component.pressure()).toBeNull();
      expect(component.tasks()).toEqual([]);
      expect(component.qualityReport()).toBeNull();
      expect(component.agentBrief()).toBeNull();
      expect(component.selfDevStatus()).toBeNull();
      expect(component.fetchedPipelines()).toEqual([]);
      expect(component.quickMode()).toBe('prompt');
      expect(component.quickLayerId()).toBe('');
    });
  });

  describe('computed signals', () => {
    it('derives doctor, quality, and diagnostics summaries accurately', async () => {
      const ws = makeWorkspace({ id: 'ws-1' });
      stateMock.workspaces.set([ws]);
      stateMock.selectedWorkspace.set(ws);

      initComponent();
      flushInitialWorkspace('ws-1');
      await flushMicrotasks();
      fixture.detectChanges();

      component.doctorReport.set(null);
      component.qualityReport.set(null);
      expect(component.doctorIssueCount()).toBe(0);
      expect(component.doctorPillStatus()).toBe('neutral');
      expect(component.doctorPillLabel()).toBe('System');
      expect(component.diagnosticsBadgeStatus()).toBe('neutral');
      expect(component.diagnosticsHeaderSummary()).toBe('Diagnose: Bereit');
      expect(component.diagnosticsCollapsedSummary()).toContain('eingeklappt');
      expect(component.qualityDisclosureSummary()).toContain('Knopfdruck');

      component.doctorReport.set(makeDoctorReport({ ok: true, summary: { pass: 5, warn: 0, fail: 0 } }));
      expect(component.doctorPillStatus()).toBe('success');
      expect(component.doctorPillLabel()).toBe('System OK');

      component.doctorReport.set(makeDoctorReport({ ok: false, summary: { pass: 3, warn: 1, fail: 0 } }));
      expect(component.doctorIssueCount()).toBe(1);
      expect(component.doctorPillStatus()).toBe('warning');
      expect(component.doctorPillLabel()).toBe('1 System-Hinweis');
      expect(component.diagnosticsBadgeStatus()).toBe('warning');

      component.doctorReport.set(makeDoctorReport({ ok: false, summary: { pass: 2, warn: 1, fail: 1 } }));
      expect(component.doctorIssueCount()).toBe(2);
      expect(component.doctorPillStatus()).toBe('danger');
      expect(component.doctorPillLabel()).toBe('2 System-Hinweise');

      component.qualityReport.set(makeQualityReport({ passed: true, passedChecks: 6, totalChecks: 6, durationSec: 12.4 }));
      expect(component.diagnosticsBadgeStatus()).toBe('success');
      expect(component.diagnosticsHeaderSummary()).toBe('Diagnose: 6/6 OK · 2 Hinweise');
      expect(component.qualityDisclosureSummary()).toBe('Bestanden · 6/6 Checks (12,4\u00a0s)');
      expect(component.diagnosticsCollapsedSummary()).toContain('Team-Blueprint');

      component.qualityReport.set(makeQualityReport({ passed: false, passedChecks: 4, totalChecks: 6, failedChecks: 2 }));
      expect(component.diagnosticsBadgeStatus()).toBe('danger');
    });

    it('derives quick launcher computed signals and guards invalid mode changes', async () => {
      const apiLayer = makeLayer({ id: 'api', name: 'API', role: 'backend' });
      const hubLayer = makeLayer({ id: 'steuerer', name: 'Hub', role: 'orchestrator' });
      const ws = makeWorkspace({ id: 'ws-1', layers: [apiLayer, hubLayer] });
      stateMock.workspaces.set([ws]);
      stateMock.selectedWorkspace.set(ws);

      initComponent();
      flushInitialWorkspace('ws-1');
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.quickMode()).toBe('pipeline');
      expect(component.quickLayerId()).toBe('steuerer');
      expect(component.isQuickHubSelected()).toBe(true);
      expect(component.canSubmitQuick()).toBe(false);
      expect(component.quickSubmitLabel()).toBe('Starten');
      expect(component.quickSubmitIcon()).toBe('alt_route');
      expect(component.quickComposerPlaceholder()).toContain('Steuerer-Hub');
      expect(component.quickTargetHint()).toBe('Steuerer-Hub (Hub) plant & delegiert');

      component.quickInput.set('Add metrics panel');
      expect(component.canSubmitQuick()).toBe(true);

      component.submittingQuick.set(true);
      expect(component.canSubmitQuick()).toBe(false);
      component.submittingQuick.set(false);

      component.quickLayerId.set('');
      expect(component.canSubmitQuick()).toBe(false);

      component.onQuickModeChange('unknown-mode');
      expect(component.quickMode()).toBe('pipeline');

      component.onQuickModeChange('prompt');
      expect(component.quickMode()).toBe('prompt');
      expect(component.quickLayerId()).toBe('steuerer');
      expect(component.quickSubmitLabel()).toBe('Starten');
      expect(component.quickSubmitIcon()).toBe('play_arrow');
      expect(component.canSubmitQuick()).toBe(true);

      component.onQuickModeChange('task');
      component.quickLayerId.set('api');
      expect(component.quickMode()).toBe('task');
      expect(component.isQuickHubSelected()).toBe(false);
      expect(component.quickSubmitLabel()).toBe('Anlegen');
      expect(component.quickSubmitIcon()).toBe('add_task');
      expect(component.quickTargetHint()).toBe('Task-Board · Layer API');
      expect(component.canSubmitQuick()).toBe(true);
    });

    it('merges live pipeline runs over fetched runs and filters to active statuses', async () => {
      const ws = makeWorkspace({ id: 'ws-1' });
      stateMock.workspaces.set([ws]);
      stateMock.selectedWorkspace.set(ws);

      initComponent();
      flushInitialWorkspace('ws-1', {
        runs: [
          makePipelineRun({ id: 'r1', status: 'RUNNING' }),
          makePipelineRun({ id: 'r2', status: 'DONE' }),
          makePipelineRun({ id: 'r3', status: 'AWAITING_APPROVAL' }),
        ],
      });
      await flushMicrotasks();
      fixture.detectChanges();

      stateMock.activePipelineRuns.set([
        makePipelineRun({ id: 'r1', status: 'FAILED' }),
        makePipelineRun({ id: 'r4', status: 'RUNNING' }),
      ]);

      expect(component.activeRunningPipelines().map((run) => run.id)).toEqual(['r3', 'r4']);
    });

    it('computes setup gaps, readiness, pressure, tasks, and agent brief summaries', async () => {
      const ws = makeWorkspace({
        id: 'ws-1',
        hasAgentDir: false,
        layers: [
          makeLayer({ id: 'api', role: 'backend' }),
          makeLayer({ id: 'web', role: 'frontend' }),
        ],
      });
      stateMock.workspaces.set([ws]);
      stateMock.selectedWorkspace.set(ws);

      initComponent();
      flushInitialWorkspace('ws-1', {
        audit: makeAuditReport({ averageScore: 62, grade: 'C', readyRepos: 1, totalRepos: 2 }),
        pressure: makeContextPressure({
          level: 'warning',
          recommendHandoff: true,
          estimatedTokens: 160000,
          contextWindow: 200000,
        }),
        tasks: [
          makeTask({ id: 't1', status: 'in_progress' }),
          makeTask({ id: 't2', status: 'backlog' }),
          makeTask({ id: 't3', status: 'done' }),
        ],
        brief: makeAgentBrief({
          totalFiles: 42,
          totalNodes: 310,
          cycleCount: 1,
          contractCoverage: 88,
        }),
      });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.needsSteuererHubHint()).toBe(true);
      expect(component.setupGaps().map((gap) => gap.id)).toEqual([
        'agent-dir',
        'readiness',
        'hub',
      ]);
      expect(component.showReadinessBanner()).toBe(true);
      expect(component.readinessSub()).toBe('Note C · 1/2 Repos optimal');
      expect(component.pressureSub()).toBe('Erhöht · Handoff empfohlen');
      expect(component.openTasksCount()).toBe(2);
      expect(component.inProgressTasksCount()).toBe(1);
      expect(component.tasksSub()).toBe('1 in Arbeit · 3 gesamt');
      expect(component.agentBriefSummary()).toBe(
        '42 Dateien · 310 Knoten · 1 Zyklen · API-Coverage 88\u00a0%',
      );

      expect(getEl('.cp-readiness-strip')).not.toBeNull();

      component.auditAll.set(null);
      component.pressure.set(null);
      component.agentBrief.set(null);
      component.tasks.set([makeTask({ id: 'done-1', status: 'done' })]);
      component.loadingDashboard.set(false);
      component.loadingBrief.set(true);

      expect(component.showReadinessBanner()).toBe(false);
      expect(component.readinessSub()).toBe('Noch nicht geprüft');
      expect(component.pressureSub()).toBe('Keine aktive Session');
      expect(component.openTasksCount()).toBe(0);
      expect(component.inProgressTasksCount()).toBe(0);
      expect(component.tasksSub()).toBe('Alle 1 Aufgaben erledigt');
      expect(component.agentBriefSummary()).toBe('Live Agent Brief wird geladen…');

      component.loadingBrief.set(false);
      expect(component.agentBriefSummary()).toBe(
        'Noch kein Code-Graph-Brief — zum Anzeigen oder Bauen aufklappen.',
      );
    });

    it('computes blueprint import eligibility and today token usage display', async () => {
      initComponent();
      flushInitialEmpty();
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.canRunBlueprintImport()).toBe(false);
      expect(component.todayTokensDisplay()).toBe('0');
      expect(component.todayTokensSub()).toBe('Noch keine Token-Läufe heute');

      const ws = makeWorkspace({ id: 'ws-1' });
      stateMock.workspaces.set([ws]);
      stateMock.selectedWorkspace.set(ws);
      fixture.detectChanges();
      flushWorkspaceRequests('ws-1');
      await flushMicrotasks();
      fixture.detectChanges();

      component.importJsonText.set('   ');
      expect(component.canRunBlueprintImport()).toBe(false);

      component.importJsonText.set('{"schemaVersion":"zenit-ops-blueprint/v1"}');
      expect(component.canRunBlueprintImport()).toBe(true);

      component.importPolicy.set(false);
      component.importMemory.set(false);
      component.importServices.set(false);
      component.importApiRequests.set(false);
      expect(component.canRunBlueprintImport()).toBe(false);

      component.importMemory.set(true);
      expect(component.canRunBlueprintImport()).toBe(true);

      stateMock.usageSummary.set(
        makeUsageSummary({
          todayTokens: 12500,
          todayCostUsd: 2.5,
          byPurpose: [
            {
              purpose: 'pipeline',
              label: 'Pipelines',
              runs: 3,
              inputTokens: 8000,
              outputTokens: 4500,
              cacheTokens: 0,
              totalTokens: 12500,
              costUsd: 2.5,
              sharePct: 74.6,
            },
          ],
        }),
      );
      expect(component.todayTokensDisplay()).toBe('12.500');
      expect(component.todayTokensSub()).toBe('Pipelines · 75\u00a0%');

      stateMock.usageSummary.set(
        makeUsageSummary({
          todayTokens: 3200,
          todayCostUsd: 1.75,
        }),
      );
      expect(component.todayTokensDisplay()).toBe('3.200');
      expect(component.todayTokensSub()).toBe('Heute $1,75');
    });
  });

  describe('quick actions and disclosures', () => {
    it('starts a Steuerer-Hub pipeline, updates state, notifies, and navigates to /pipelines', async () => {
      const ws = makeWorkspace({
        id: 'ws-1',
        layers: [makeLayer({ id: 'steuerer', name: 'Hub', role: 'orchestrator' })],
      });
      stateMock.workspaces.set([ws]);
      stateMock.selectedWorkspace.set(ws);

      initComponent();
      flushInitialWorkspace('ws-1');
      await flushMicrotasks();
      fixture.detectChanges();

      const startedRun = makePipelineRun({ id: 'run-99', startLayer: 'steuerer' });
      component.quickInput.set('Add health badge');

      const submitPromise = component.submitQuickAction();
      const req = httpMock.expectOne('/api/workspaces/ws-1/pipeline/start');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        startLayer: 'steuerer',
        ticket: 'Add health badge',
        autoRetry: true,
        useWorktrees: true,
        autoPlan: true,
      });
      req.flush({ run: startedRun });
      await submitPromise;

      expect(stateMock.upsertPipelineRun).toHaveBeenCalledWith(startedRun);
      expect(component.fetchedPipelines()[0]).toEqual(startedRun);
      expect(component.quickInput()).toBe('');
      expect(component.submittingQuick()).toBe(false);
      expect(toastMock.success).toHaveBeenCalledWith('Steuerer-Hub Pipeline run-99 gestartet!');
      expect(router.navigateByUrl).toHaveBeenCalledWith('/pipelines');
    });

    it('creates a quick task, prepends it, and wires toast action to /tasks', async () => {
      const ws = makeWorkspace({
        id: 'ws-1',
        layers: [makeLayer({ id: 'api', name: 'API', role: 'backend' })],
      });
      stateMock.workspaces.set([ws]);
      stateMock.selectedWorkspace.set(ws);

      initComponent();
      flushInitialWorkspace('ws-1');
      await flushMicrotasks();
      fixture.detectChanges();

      const createdTask = makeTask({
        id: 'task-new',
        title: 'Fix header',
        description: 'Align action buttons',
        targetLayer: 'api',
      });
      component.onQuickModeChange('task');
      component.quickInput.set('Fix header\nAlign action buttons');

      const submitPromise = component.submitQuickAction();
      const req = httpMock.expectOne('/api/workspaces/ws-1/tasks');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        title: 'Fix header',
        description: 'Align action buttons',
        priority: 'medium',
        targetLayer: 'api',
      });
      req.flush(createdTask);
      await submitPromise;

      expect(component.tasks()[0]).toEqual(createdTask);
      expect(component.openTasksCount()).toBe(1);
      expect(component.quickInput()).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith(
        'Task „Fix header“ angelegt.',
        expect.objectContaining({ actionLabel: 'Zum Board' }),
      );

      const toastOptions = toastMock.success.mock.calls[0]?.[1];
      toastOptions?.action?.();
      expect(router.navigateByUrl).toHaveBeenCalledWith('/tasks');
    });

    it('toggles individual quality check disclosure entries immutably', async () => {
      initComponent();
      flushInitialEmpty();
      await flushMicrotasks();
      fixture.detectChanges();

      const before = component.expandedQualityChecks();
      component.setQualityCheckOpen('check-1', true);
      expect(component.expandedQualityChecks()).toEqual({ 'check-1': true });
      expect(component.expandedQualityChecks()).not.toBe(before);

      component.setQualityCheckOpen('check-1', false);
      expect(component.expandedQualityChecks()).toEqual({ 'check-1': false });
    });
  });
});
