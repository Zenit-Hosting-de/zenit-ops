import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import type {
  ComposeStackInfo,
  DockerOverview,
  EnvSecretFinding,
  EnvVaultReport,
  LayerConfig,
  ServiceLogLine,
  ServiceRuntime,
  Workspace,
  WorkspaceServicesSnapshot,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { ServicesComponent } from './services.component';

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'backend',
    name: 'Backend API',
    role: 'backend',
    path: '/repo/zenit-ops/backend',
    triggers: ['api'],
    canRequest: [],
    requireApproval: false,
    maxHops: 2,
    ...overrides,
  };
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: '/repo/zenit-ops',
    group: 'platform',
    defaultProvider: 'claude-code',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-02T00:00:00Z',
    hasHarness: true,
    hasClaudeDir: true,
    layers: [makeLayer()],
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeService(overrides: Partial<ServiceRuntime> = {}): ServiceRuntime {
  const { spec: specOverrides, ...rest } = overrides;
  return {
    spec: {
      id: 'api',
      workspaceId: 'ws-1',
      name: 'API Server',
      category: 'backend',
      command: 'go run ./cmd/server',
      workingDir: '/repo/zenit-ops',
      port: 3334,
      autoDiscovered: true,
      ...specOverrides,
    },
    status: 'running',
    healthOk: false,
    portInUse: true,
    portConflict: false,
    errorCount: 0,
    warnCount: 0,
    logCount: 2,
    ...rest,
  };
}

function makeServicesSnapshot(
  overrides: Partial<WorkspaceServicesSnapshot> = {},
): WorkspaceServicesSnapshot {
  const services: ServiceRuntime[] = overrides.services ?? [
    makeService({
      spec: {
        id: 'worker',
        workspaceId: 'ws-1',
        name: 'Queue Worker',
        category: 'worker',
        command: 'go run ./cmd/worker',
        workingDir: '/repo/zenit-ops',
        port: 3335,
        autoDiscovered: true,
      },
      status: 'stopped',
      healthOk: false,
      portInUse: false,
      portConflict: true,
      errorCount: 1,
      logCount: 0,
    }),
    makeService({
      spec: {
        id: 'api',
        workspaceId: 'ws-1',
        name: 'API Server',
        category: 'backend',
        command: 'go run ./cmd/server',
        workingDir: '/repo/zenit-ops',
        port: 3334,
        autoDiscovered: true,
      },
      status: 'healthy',
      healthOk: true,
      portInUse: true,
      portConflict: false,
      errorCount: 2,
      logCount: 2,
    }),
  ];

  return {
    workspaceId: 'ws-1',
    services,
    ports: [
      { port: 3334, serviceId: 'api', serviceName: 'API Server', inUse: true, managed: true },
      { port: 3335, serviceId: 'worker', serviceName: 'Queue Worker', inUse: false, managed: false },
    ],
    runningCount: 2,
    healthyCount: 1,
    errorCount: 3,
    ...overrides,
  };
}

function makeStack(overrides: Partial<ComposeStackInfo> = {}): ComposeStackInfo {
  return {
    id: 'stack-main',
    name: 'core',
    filePath: '/repo/zenit-ops/docker-compose.yml',
    workingDir: '/repo/zenit-ops',
    services: ['postgres', 'redis'],
    runningHint: 2,
    ...overrides,
  };
}

function makeDockerOverview(overrides: Partial<DockerOverview> = {}): DockerOverview {
  return {
    status: {
      available: true,
      composeV2: true,
      clientVersion: '27.0.0',
      serverVersion: '27.0.0',
      runningCount: 2,
      totalCount: 3,
    },
    containers: [
      {
        id: 'cnt-1',
        name: 'postgres',
        image: 'postgres:16',
        state: 'running',
        status: 'Up 2 hours',
        ports: '5432->5432/tcp',
      },
    ],
    stacks: [makeStack()],
    ...overrides,
  };
}

function makeSecretFinding(overrides: Partial<EnvSecretFinding> = {}): EnvSecretFinding {
  return {
    file: '.env',
    line: 4,
    rule: 'generic-secret',
    severity: 'high',
    snippet: 'API_SECRET=***',
    ...overrides,
  };
}

function makeEnvReport(overrides: Partial<EnvVaultReport> = {}): EnvVaultReport {
  return {
    workspaceId: 'ws-1',
    repoPath: '/repo/zenit-ops',
    files: [
      {
        relPath: '.env',
        repoPath: '/repo/zenit-ops',
        exists: true,
        isExample: false,
        isGitIgnored: true,
        isTracked: false,
        keyCount: 6,
      },
    ],
    variables: [
      {
        key: 'APP_PORT',
        status: 'present',
        isSecret: false,
        sources: ['dotenv'],
        definedIn: ['.env'],
        repoPath: '/repo/zenit-ops',
      },
    ],
    secretFindings: [makeSecretFinding()],
    gitIgnoreSafe: true,
    missingCount: 2,
    emptyCount: 0,
    presentCount: 6,
    healthScore: 84,
    recommendations: [],
    claudeProtected: true,
    ...overrides,
  };
}

function makeLogLines(): ServiceLogLine[] {
  return [
    {
      timestamp: '2026-01-02T10:00:00Z',
      stream: 'stdout',
      text: 'Server listening on :3334',
      level: 'info',
    },
  ];
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 8; i += 1) {
    await Promise.resolve();
  }
}

describe('ServicesComponent', () => {
  let fixture: ComponentFixture<ServicesComponent> | null;
  let component: ServicesComponent;
  let state: WorkstationStateService;
  let httpMock: HttpTestingController;

  function mountComponent(): HTMLElement {
    fixture = TestBed.createComponent(ServicesComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
    return fixture.nativeElement as HTMLElement;
  }

  function flushWorkspaceRefresh(
    workspaceId: string,
    opts: {
      services?: WorkspaceServicesSnapshot;
      docker?: DockerOverview;
      env?: EnvVaultReport;
    } = {},
  ): void {
    const svcReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/services`);
    expect(svcReq.request.method).toBe('GET');
    svcReq.flush(opts.services ?? makeServicesSnapshot({ workspaceId }));

    const dockerReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/docker/overview`);
    expect(dockerReq.request.method).toBe('GET');
    dockerReq.flush(opts.docker ?? makeDockerOverview());

    const envReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/env/report`);
    expect(envReq.request.method).toBe('GET');
    envReq.flush(opts.env ?? makeEnvReport({ workspaceId }));
  }

  async function mountWithLoadedWorkspace(
    workspace: Workspace = makeWorkspace(),
    opts: {
      services?: WorkspaceServicesSnapshot;
      docker?: DockerOverview;
      env?: EnvVaultReport;
      logsServiceId?: string;
      logs?: ServiceLogLine[];
    } = {},
  ): Promise<HTMLElement> {
    state.workspaces.set([workspace]);
    state.selectedWorkspaceId.set(workspace.id);

    const el = mountComponent();
    flushWorkspaceRefresh(workspace.id, opts);
    await flushMicrotasks();

    const logsServiceId = opts.logsServiceId;
    if (logsServiceId) {
      const logsReq = httpMock.expectOne(
        `/api/workspaces/${workspace.id}/services/${encodeURIComponent(logsServiceId)}/logs?limit=250`,
      );
      expect(logsReq.request.method).toBe('GET');
      logsReq.flush({ serviceId: logsServiceId, lines: opts.logs ?? makeLogLines() });
      await flushMicrotasks();
    }

    fixture?.detectChanges();
    return el;
  }

  beforeEach(() => {
    vi.useFakeTimers();
    localStorage.clear();
    fixture = null;

    TestBed.configureTestingModule({
      imports: [ServicesComponent],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });

    state = TestBed.inject(WorkstationStateService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = null;
    httpMock.verify();
    vi.useRealTimers();
    localStorage.clear();
  });

  describe('creation and empty state', () => {
    it('creates the component and shows the empty state when no workspace is selected', () => {
      const el = mountComponent();

      expect(component).toBeTruthy();
      expect(component.activeTab()).toBe('services');
      expect(component.workspaceLayers()).toEqual([]);
      expect(el.querySelector('z-empty-state')).not.toBeNull();
      expect(el.textContent).toContain('Kein Projekt ausgewählt');
      expect(el.textContent).toContain('Projekt einrichten');
      expect(el.querySelector('z-metrics')).toBeNull();
      expect(el.querySelector('z-segment')).toBeNull();
      expect(el.querySelector('app-services-devstack-tab')).toBeNull();
      httpMock.expectNone((req) => req.url.startsWith('/api/'));
    });

    it('exposes safe default computed signals before snapshots are loaded', () => {
      mountComponent();

      expect(component.serviceList()).toEqual([]);
      expect(component.runningServicesCount()).toBe(0);
      expect(component.healthyServicesCount()).toBe(0);
      expect(component.totalServiceErrors()).toBe(0);
      expect(component.portConflictCount()).toBe(0);
      expect(component.secretFindingsCount()).toBe(0);
      expect(component.runningServicesSub()).toBe('von 0 erkannten Services');
      expect(component.healthyServicesPercent()).toBeNull();
      expect(component.healthyServicesSub()).toBe('Noch keine laufenden Services');
      expect(component.dockerKpiValue()).toBe('—');
      expect(component.dockerKpiSub()).toBe('Status wird geprüft…');
      expect(component.envKpiSub()).toBe('Scan ausstehend…');
      expect(component.mainTabOptions()).toEqual([
        { value: 'services', label: 'Lokale Services & DevStack (0)' },
        { value: 'docker', label: 'Docker & Compose' },
        { value: 'env', label: '.env & Secret Hygiene' },
      ]);
    });
  });

  describe('workspace-loaded state', () => {
    it('loads services, docker overview, env report, and auto-selects the active service logs', async () => {
      const ws = makeWorkspace();
      const el = await mountWithLoadedWorkspace(ws, { logsServiceId: 'api' });

      expect(el.querySelector('z-empty-state')).toBeNull();
      expect(el.querySelector('z-metrics')).not.toBeNull();
      expect(el.querySelector('z-segment')).not.toBeNull();
      expect(el.querySelector('app-services-devstack-tab')).not.toBeNull();
      expect(el.querySelector('app-services-docker-tab')).toBeNull();
      expect(el.querySelector('app-services-env-hygiene-tab')).toBeNull();

      expect(el.textContent).toContain('Zenit Ops');
      expect(el.textContent).toContain('/repo/zenit-ops');
      expect(el.textContent).toContain('Lokale Services & DevStack (2)');
      expect(el.textContent).toContain('Docker & Compose (2/3)');
      expect(el.textContent).toContain('.env & Secret Hygiene (84)');

      expect(component.selectedServiceId()).toBe('api');
      expect(component.serviceLogs()).toHaveLength(1);
      expect(component.refreshingAll()).toBe(false);
      expect(component.lastUpdatedAt()).not.toBe('');
    });

    it('resets stale state and reloads when switching to a different workspace', async () => {
      const ws1 = makeWorkspace({ id: 'ws-1', name: 'Workspace One', path: '/repo/one' });
      const ws2 = makeWorkspace({
        id: 'ws-2',
        name: 'Workspace Two',
        path: '/repo/two',
        layers: [makeLayer({ id: 'web', name: 'Web App', role: 'frontend', path: '/repo/two/web' })],
      });

      const el = await mountWithLoadedWorkspace(ws1, { logsServiceId: 'api' });
      expect(component.serviceList()).toHaveLength(2);
      expect(component.selectedServiceId()).toBe('api');

      state.workspaces.set([ws1, ws2]);
      state.selectedWorkspaceId.set('ws-2');
      fixture?.detectChanges();

      expect(component.servicesSnapshot()).toBeNull();
      expect(component.dockerOverview()).toBeNull();
      expect(component.envReport()).toBeNull();
      expect(component.selectedServiceId()).toBe('');
      expect(component.serviceLogs()).toEqual([]);

      flushWorkspaceRefresh('ws-2', {
        services: makeServicesSnapshot({
          workspaceId: 'ws-2',
          services: [],
          ports: [],
          runningCount: 0,
          healthyCount: 0,
          errorCount: 0,
        }),
        docker: makeDockerOverview({ status: { available: false, composeV2: false, runningCount: 0, totalCount: 0 }, containers: [], stacks: [] }),
        env: makeEnvReport({ workspaceId: 'ws-2', secretFindings: [], missingCount: 0, healthScore: 100 }),
      });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(el.textContent).toContain('Workspace Two');
      expect(component.workspaceLayers().map((l) => l.id)).toEqual(['web']);
      expect(component.serviceList()).toEqual([]);
      expect(component.dockerKpiValue()).toBe('N/A');
    });

    it('returns to the empty state when workspaces are cleared', async () => {
      const el = await mountWithLoadedWorkspace(makeWorkspace(), { logsServiceId: 'api' });
      expect(el.querySelector('z-empty-state')).toBeNull();

      state.workspaces.set([]);
      state.selectedWorkspaceId.set('');
      fixture?.detectChanges();

      expect(component.servicesSnapshot()).toBeNull();
      expect(component.dockerOverview()).toBeNull();
      expect(component.envReport()).toBeNull();
      expect(component.selectedServiceId()).toBe('');
      expect(el.querySelector('z-empty-state')).not.toBeNull();
      expect(el.querySelector('app-services-devstack-tab')).toBeNull();
    });
  });

  describe('tab switching', () => {
    it('switches rendered panels via z-segment buttons and ignores unknown tab values', async () => {
      const el = await mountWithLoadedWorkspace(makeWorkspace(), { logsServiceId: 'api' });
      const segmentButtons = Array.from(el.querySelectorAll<HTMLButtonElement>('z-segment button'));

      expect(segmentButtons).toHaveLength(3);
      expect(segmentButtons[0].getAttribute('aria-pressed')).toBe('true');

      segmentButtons[1].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('docker');
      expect(segmentButtons[1].getAttribute('aria-pressed')).toBe('true');
      expect(el.querySelector('app-services-devstack-tab')).toBeNull();
      expect(el.querySelector('app-services-docker-tab')).not.toBeNull();
      expect(el.querySelector('app-services-env-hygiene-tab')).toBeNull();

      segmentButtons[2].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('env');
      expect(segmentButtons[2].getAttribute('aria-pressed')).toBe('true');
      expect(el.querySelector('app-services-docker-tab')).toBeNull();
      expect(el.querySelector('app-services-env-hygiene-tab')).not.toBeNull();

      component.onTabChange('unknown-tab');
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('env');
      expect(el.querySelector('app-services-env-hygiene-tab')).not.toBeNull();

      segmentButtons[0].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('services');
      expect(el.querySelector('app-services-devstack-tab')).not.toBeNull();
      expect(el.querySelector('app-services-env-hygiene-tab')).toBeNull();
    });

    it('stops log polling on non-service tabs and resumes when returning to services', async () => {
      await mountWithLoadedWorkspace(makeWorkspace(), { logsServiceId: 'api' });

      component.onTabChange('docker');
      vi.advanceTimersByTime(5000);
      httpMock.expectNone((req) => req.url.startsWith('/api/'));

      component.onTabChange('services');
      vi.advanceTimersByTime(2500);

      const logsPollReq = httpMock.expectOne('/api/workspaces/ws-1/services/api/logs?limit=250');
      expect(logsPollReq.request.method).toBe('GET');
      logsPollReq.flush({ serviceId: 'api', lines: makeLogLines() });

      const svcPollReq = httpMock.expectOne('/api/workspaces/ws-1/services');
      expect(svcPollReq.request.method).toBe('GET');
      svcPollReq.flush(makeServicesSnapshot());

      await flushMicrotasks();
    });
  });

  describe('computed signals', () => {
    it('computes service, docker, env KPIs and tab labels from loaded snapshots', async () => {
      await mountWithLoadedWorkspace(makeWorkspace(), { logsServiceId: 'api' });

      expect(component.workspaceLayers().map((l) => l.id)).toEqual(['backend']);
      expect(component.serviceList()).toHaveLength(2);
      expect(component.runningServicesCount()).toBe(2);
      expect(component.healthyServicesCount()).toBe(1);
      expect(component.totalServiceErrors()).toBe(3);
      expect(component.portConflictCount()).toBe(1);
      expect(component.secretFindingsCount()).toBe(1);
      expect(component.runningServicesSub()).toBe('von 2 erkannten Services · 3 Fehler');
      expect(component.healthyServicesPercent()).toBe(50);
      expect(component.healthyServicesSub()).toBe('1 von 2 laufend gesund');
      expect(component.dockerKpiValue()).toBe('2 / 3');
      expect(component.dockerKpiSub()).toBe('1 Compose-Stack · V2');
      expect(component.envKpiSub()).toBe('2 fehlend · 1 Secret-Leak');
      expect(component.mainTabOptions()).toEqual([
        { value: 'services', label: 'Lokale Services & DevStack (2)' },
        { value: 'docker', label: 'Docker & Compose (2/3)' },
        { value: 'env', label: '.env & Secret Hygiene (84)' },
      ]);
    });

    it('handles error-free services, percent clamping, unavailable docker, and plural labels', () => {
      mountComponent();

      component.servicesSnapshot.set(
        makeServicesSnapshot({
          runningCount: 1,
          healthyCount: 2,
          errorCount: 0,
        }),
      );
      expect(component.runningServicesSub()).toBe('von 2 erkannten Services');
      expect(component.healthyServicesPercent()).toBe(100);
      expect(component.healthyServicesSub()).toBe('2 von 1 laufend gesund');

      component.dockerOverview.set(
        makeDockerOverview({
          status: {
            available: false,
            composeV2: false,
            runningCount: 0,
            totalCount: 0,
          },
          stacks: [],
        }),
      );
      expect(component.dockerKpiValue()).toBe('N/A');
      expect(component.dockerKpiSub()).toBe('Docker nicht verfügbar');
      expect(component.mainTabOptions()[1]).toEqual({
        value: 'docker',
        label: 'Docker & Compose',
      });

      component.dockerOverview.set(
        makeDockerOverview({
          status: {
            available: true,
            composeV2: false,
            runningCount: 1,
            totalCount: 2,
          },
          stacks: [
            makeStack({ id: 'stack-1', name: 'core' }),
            makeStack({ id: 'stack-2', name: 'observability', filePath: '/repo/zenit-ops/obs.yml' }),
          ],
        }),
      );
      expect(component.dockerKpiSub()).toBe('2 Compose-Stacks');

      component.envReport.set(
        makeEnvReport({
          missingCount: 1,
          secretFindings: [
            makeSecretFinding({ line: 4 }),
            makeSecretFinding({ line: 9, rule: 'jwt-secret' }),
          ],
          healthScore: 62,
        }),
      );
      expect(component.secretFindingsCount()).toBe(2);
      expect(component.envKpiSub()).toBe('1 fehlend · 2 Secret-Leaks');
      expect(component.mainTabOptions()[2]).toEqual({
        value: 'env',
        label: '.env & Secret Hygiene (62)',
      });
    });
  });
});
