import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { of } from 'rxjs';
import { ZDialog, ZToast } from 'zenit-ui';
import type {
  EnvHealthProbeResult,
  EnvKnowledgeEntry,
  Environment,
} from '../../core/environments.models';
import type { K8sOverview, LayerConfig, SSHHost, Workspace } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { EnvironmentsComponent } from './environments.component';

interface MockToast {
  success: ReturnType<typeof vi.fn>;
  warning: ReturnType<typeof vi.fn>;
  error: ReturnType<typeof vi.fn>;
}

interface MockDialog {
  confirm: ReturnType<typeof vi.fn>;
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const layer: LayerConfig = {
    id: 'backend',
    name: 'Backend',
    path: '/repo/backend',
    triggers: ['api'],
    canRequest: [],
    requireApproval: false,
    maxHops: 2,
  };
  return {
    id: 'ws-alpha',
    name: 'Zenit Alpha',
    path: '/repo/zenit-alpha',
    group: 'platform',
    defaultProvider: 'claude-code',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-02T00:00:00Z',
    hasHarness: true,
    hasClaudeDir: true,
    layers: [layer],
    runtime: {
      workspaceId: 'ws-alpha',
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeEnvironment(overrides: Partial<Environment> = {}): Environment {
  return {
    id: 'env-prod',
    workspaceId: 'ws-alpha',
    name: 'Production',
    slug: 'prod',
    kind: 'prod',
    protected: true,
    description: 'Live cluster',
    baseUrl: 'https://app.example.com',
    healthUrl: 'https://app.example.com/healthz',
    loginUrl: 'https://app.example.com/login',
    testRoutes: ['/', '/dashboard'],
    kubeContext: 'zenit-eu',
    kubeNamespace: 'app-prod',
    credentials: [],
    links: [],
    knowledge: [],
    ...overrides,
  };
}

function makeSSHHost(overrides: Partial<SSHHost> = {}): SSHHost {
  return {
    id: 'ssh-eu-1',
    name: 'EU Bastion',
    host: 'bastion.example.com',
    port: 22,
    user: 'ops',
    keyPath: '/home/ops/.ssh/id_ed25519',
    createdAt: '2026-01-01T00:00:00Z',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('EnvironmentsComponent', () => {
  let httpMock: HttpTestingController;
  let state: WorkstationStateService;
  let toastMock: MockToast;
  let dialogMock: MockDialog;

  beforeEach(() => {
    localStorage.clear();
    toastMock = {
      success: vi.fn(),
      warning: vi.fn(),
      error: vi.fn(),
    };
    dialogMock = {
      confirm: vi.fn(() => of(false)),
    };

    TestBed.configureTestingModule({
      imports: [EnvironmentsComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ZToast, useValue: toastMock },
        { provide: ZDialog, useValue: dialogMock },
      ],
    });

    httpMock = TestBed.inject(HttpTestingController);
    state = TestBed.inject(WorkstationStateService);
  });

  afterEach(() => {
    httpMock.verify();
    localStorage.clear();
  });

  function createFixture(): ComponentFixture<EnvironmentsComponent> {
    return TestBed.createComponent(EnvironmentsComponent);
  }

  async function createLoadedFixture(
    environments: Environment[],
    hosts: SSHHost[] = [],
  ): Promise<ComponentFixture<EnvironmentsComponent>> {
    state.workspaces.set([makeWorkspace()]);
    state.selectedWorkspaceId.set('ws-alpha');

    const fixture = createFixture();
    fixture.detectChanges();

    const envReq = httpMock.expectOne('/api/workspaces/ws-alpha/environments');
    expect(envReq.request.method).toBe('GET');
    envReq.flush({ environments });

    const sshReq = httpMock.expectOne('/api/ssh/hosts');
    expect(sshReq.request.method).toBe('GET');
    sshReq.flush({ hosts });

    await flushMicrotasks();
    fixture.detectChanges();
    return fixture;
  }

  describe('creation and initial loading', () => {
    it('initializes with default signals and no HTTP calls when no workspace is selected', () => {
      const fixture = createFixture();
      const component = fixture.componentInstance;

      expect(component.activeTab()).toBe('overview');
      expect(component.visitedTabs()).toEqual(['overview']);
      expect(component.isCreatingNew()).toBe(false);
      expect(component.selectedEnv()).toBeNull();
      expect(component.selectedEnvHealth()).toBeNull();
      expect(component.environments()).toEqual([]);
      expect(component.knowledgeEntries()).toEqual([]);
      expect(component.workspaceId()).toBe('');

      fixture.detectChanges();

      httpMock.expectNone('/api/ssh/hosts');
      expect(component.selectedEnv()).toBeNull();
      expect(component.environments()).toEqual([]);
      expect(component.tabResetToken()).toBe(1);
    });

    it('loads environments and SSH hosts for the active workspace and selects the first entry', async () => {
      const prod = makeEnvironment({
        database: {
          enabled: true,
          accessMode: 'ssh_tunnel',
          sshHostId: 'ssh-eu-1',
          host: 'db.internal',
          port: 5432,
          database: 'app_prod',
          username: 'readonly',
          password: 'stored-secret',
          readOnly: true,
        },
      });
      const dev = makeEnvironment({
        id: 'env-dev',
        name: 'Development',
        slug: 'dev',
        kind: 'dev',
        protected: false,
        baseUrl: 'https://dev.example.com',
        kubeNamespace: 'app-dev',
      });
      const host = makeSSHHost();

      const fixture = await createLoadedFixture([prod, dev], [host]);
      const component = fixture.componentInstance;

      expect(component.workspaceId()).toBe('ws-alpha');
      expect(component.workspaceLayers()).toHaveLength(1);
      expect(component.workspaceLayers()[0].id).toBe('backend');
      expect(component.environments()).toEqual([prod, dev]);
      expect(component.sshHosts()).toEqual([host]);
      expect(component.selectedEnvId()).toBe('env-prod');
      expect(component.selectedEnv()).toEqual(prod);
      expect(component.loading()).toBe(false);
      expect(component.errorMsg()).toBeNull();
      expect(component.overviewDraft().name).toBe('Production');
      expect(component.overviewDraft().testRoutesText).toBe('/\n/dashboard');
      expect(component.draftDb().host).toBe('db.internal');
      expect(component.draftDb().password).toBe('');
    });

    it('captures API load errors and tolerates SSH host lookup failures', async () => {
      state.workspaces.set([makeWorkspace()]);
      state.selectedWorkspaceId.set('ws-alpha');

      const fixture = createFixture();
      const component = fixture.componentInstance;
      fixture.detectChanges();

      const envReq = httpMock.expectOne('/api/workspaces/ws-alpha/environments');
      envReq.flush({ error: 'backend unavailable' }, { status: 500, statusText: 'Server Error' });

      const sshReq = httpMock.expectOne('/api/ssh/hosts');
      sshReq.flush({ error: 'ssh unavailable' }, { status: 500, statusText: 'Server Error' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.errorMsg()).toBeTruthy();
      expect(component.loading()).toBe(false);
      expect(component.environments()).toEqual([]);
      expect(component.sshHosts()).toEqual([]);
    });
  });

  describe('empty states', () => {
    it('renders the missing-workspace empty state when no workspace is selected', () => {
      const fixture = createFixture();
      fixture.detectChanges();

      const element = fixture.nativeElement as HTMLElement;
      expect(element.textContent).toContain('Kein Workspace ausgewählt');
      expect(element.querySelector('.env-cards-strip')).toBeNull();
      expect(element.querySelector('z-segment')).toBeNull();
    });

    it('renders the empty-environments state when the workspace has no configured environments', async () => {
      const fixture = await createLoadedFixture([]);
      const component = fixture.componentInstance;
      const element = fixture.nativeElement as HTMLElement;

      expect(component.environments()).toEqual([]);
      expect(component.selectedEnv()).toBeNull();
      expect(component.tabResetToken()).toBe(1);
      expect(element.textContent).toContain('Noch keine Umgebungen konfiguriert');
      expect(element.querySelector('.env-cards-strip')).toBeNull();
    });

    it('switches out of the empty state when creating a new environment and returns on cancel', async () => {
      const fixture = await createLoadedFixture([]);
      const component = fixture.componentInstance;
      const element = fixture.nativeElement as HTMLElement;

      component.startCreateEnvironment();
      fixture.detectChanges();

      expect(component.isCreatingNew()).toBe(true);
      expect(component.activeTab()).toBe('overview');
      expect(component.draftName()).toBe('');
      expect(component.draftSlug()).toBe('');
      expect(component.draftKind()).toBe('dev');
      expect(component.draftProtected()).toBe(false);
      expect(element.textContent).not.toContain('Noch keine Umgebungen konfiguriert');
      expect(element.querySelector('.env-cards-strip')).not.toBeNull();

      component.cancelCreateEnvironment();
      fixture.detectChanges();

      expect(component.isCreatingNew()).toBe(false);
      expect(element.textContent).toContain('Noch keine Umgebungen konfiguriert');
    });
  });

  describe('environment selection and computed signals', () => {
    it('updates drafts, selection, and tabResetToken when selecting environments and ignores unknown IDs', async () => {
      const prod = makeEnvironment({
        id: 'env-prod',
        name: 'Production',
        slug: 'prod',
        kind: 'prod',
        protected: true,
      });
      const staging = makeEnvironment({
        id: 'env-staging',
        name: 'Staging EU',
        slug: 'staging-eu',
        kind: 'staging',
        protected: false,
        baseUrl: 'https://staging.example.com',
        testRoutes: ['/status', '/login'],
        kubeNamespace: 'app-staging',
        database: {
          enabled: true,
          accessMode: 'direct',
          host: 'staging-db.internal',
          port: 5432,
          database: 'app_staging',
          password: 'do-not-expose',
          readOnly: false,
        },
      });

      const fixture = await createLoadedFixture([prod, staging]);
      const component = fixture.componentInstance;
      const initialToken = component.tabResetToken();

      component.selectEnvironment('env-staging');
      fixture.detectChanges();

      expect(component.selectedEnvId()).toBe('env-staging');
      expect(component.selectedEnv()).toEqual(staging);
      expect(component.isCreatingNew()).toBe(false);
      expect(component.tabResetToken()).toBe(initialToken + 1);
      expect(component.overviewDraft()).toEqual({
        name: 'Staging EU',
        slug: 'staging-eu',
        kind: 'staging',
        protected: false,
        description: 'Live cluster',
        baseUrl: 'https://staging.example.com',
        healthUrl: 'https://app.example.com/healthz',
        loginUrl: 'https://app.example.com/login',
        testRoutesText: '/status\n/login',
        kubeContext: 'zenit-eu',
        kubeNamespace: 'app-staging',
        links: [],
      });
      expect(component.draftDb().host).toBe('staging-db.internal');
      expect(component.draftDb().readOnly).toBe(false);
      expect(component.draftDb().password).toBe('');

      component.selectEnvironment('unknown-id');
      expect(component.selectedEnvId()).toBe('env-staging');
      expect(component.tabResetToken()).toBe(initialToken + 1);
    });

    it('resolves selectEnvironmentByTarget by id, slug, and name', async () => {
      const prod = makeEnvironment({ id: 'env-prod', slug: 'prod', name: 'Production' });
      const dev = makeEnvironment({
        id: 'env-dev',
        slug: 'dev-eu',
        name: 'Dev Cluster',
        kind: 'dev',
        protected: false,
      });

      const fixture = await createLoadedFixture([prod, dev]);
      const component = fixture.componentInstance;

      component.selectEnvironmentByTarget('dev-eu');
      expect(component.selectedEnvId()).toBe('env-dev');

      component.selectEnvironmentByTarget('Production');
      expect(component.selectedEnvId()).toBe('env-prod');

      component.selectEnvironmentByTarget('env-dev');
      expect(component.selectedEnvId()).toBe('env-dev');

      component.selectEnvironmentByTarget('nonexistent-target');
      expect(component.selectedEnvId()).toBe('env-dev');
    });

    it('derives studioTabOptions counts from credentials and knowledge entries', async () => {
      const initialEntry: EnvKnowledgeEntry = {
        id: 'kb-1',
        category: 'auth',
        title: 'SSO Login',
        content: 'Use OAuth test user.',
      };
      const prod = makeEnvironment({
        credentials: [
          {
            id: 'cred-1',
            label: 'Admin',
            username: 'admin@example.com',
            hasPassword: true,
          },
        ],
        knowledge: [initialEntry],
      });

      const fixture = await createLoadedFixture([prod]);
      const component = fixture.componentInstance;

      expect(component.knowledgeEntries()).toEqual([initialEntry]);
      expect(component.studioTabOptions().map((opt) => opt.label)).toEqual([
        'Übersicht & Konfiguration',
        'Kubernetes & Live-Daten',
        'Browser-Test & Login (1)',
        'PostgreSQL & Test-DB',
        'Wissen (1)',
      ]);

      const addedEntry: EnvKnowledgeEntry = {
        id: 'kb-2',
        category: 'database',
        title: 'Seed Data',
        content: 'Read-only fixture records are preloaded.',
      };
      component.onKnowledgeAdded({ envId: 'env-prod', entry: addedEntry });
      expect(component.knowledgeEntries()).toHaveLength(2);
      expect(component.studioTabOptions()[4].label).toBe('Wissen (2)');

      component.onKnowledgeDeleted({ envId: 'env-prod', entryId: 'kb-1' });
      expect(component.knowledgeEntries()).toEqual([addedEntry]);
      expect(component.studioTabOptions()[4].label).toBe('Wissen (1)');

      component.replaceEnvironment({ ...prod, knowledge: [] });
      expect(component.knowledgeEntries()).toEqual([]);
      expect(component.studioTabOptions()[4].label).toBe('Wissen');
    });

    it('updates selectedEnvHealth after successful and failed health probes', async () => {
      const prod = makeEnvironment();
      const fixture = await createLoadedFixture([prod]);
      const component = fixture.componentInstance;

      const okResult: EnvHealthProbeResult = {
        ok: true,
        url: 'https://app.example.com/healthz',
        statusCode: 200,
        statusText: 'OK',
        latencyMs: 37,
        checkedAt: '2026-12-27T12:00:00Z',
      };

      const successPromise = component.probeSelectedEnvHealth();
      expect(component.probingHealthFor()).toBe('env-prod');

      const okReq = httpMock.expectOne('/api/workspaces/ws-alpha/environments/env-prod/health');
      expect(okReq.request.method).toBe('POST');
      okReq.flush(okResult);

      await successPromise;
      expect(component.selectedEnvHealth()).toEqual(okResult);
      expect(component.probingHealthFor()).toBeNull();
      expect(toastMock.success).toHaveBeenCalledTimes(1);

      const failPromise = component.probeSelectedEnvHealth();
      const failReq = httpMock.expectOne('/api/workspaces/ws-alpha/environments/env-prod/health');
      failReq.flush({ error: 'unreachable' }, { status: 502, statusText: 'Bad Gateway' });

      await failPromise;
      expect(component.selectedEnvHealth()?.ok).toBe(false);
      expect(component.selectedEnvHealth()?.statusCode).toBe(0);
      expect(component.selectedEnvHealth()?.url).toBe('https://app.example.com/healthz');
      expect(component.probingHealthFor()).toBeNull();
    });

    it('auto-slugifies draft name only during creation and enforces protection for prod kind', async () => {
      const dev = makeEnvironment({
        id: 'env-dev',
        name: 'Development',
        slug: 'dev',
        kind: 'dev',
        protected: false,
        database: {
          enabled: true,
          accessMode: 'direct',
          readOnly: false,
        },
      });

      const fixture = await createLoadedFixture([dev]);
      const component = fixture.componentInstance;

      component.onDraftNameChange('Renamed Env');
      expect(component.draftName()).toBe('Renamed Env');
      expect(component.draftSlug()).toBe('dev');

      component.startCreateEnvironment();
      component.patchDb({ readOnly: false });
      component.onDraftNameChange('QA Preview (EU)');
      expect(component.draftSlug()).toBe('qa-preview-eu');

      component.onDraftKindChange('prod');
      expect(component.draftKind()).toBe('prod');
      expect(component.draftProtected()).toBe(true);
      expect(component.draftDb().readOnly).toBe(true);
    });
  });

  describe('tab switching', () => {
    it('switches tabs via segment buttons, updates hidden state, and deduplicates visitedTabs', async () => {
      const prod = makeEnvironment();
      const fixture = await createLoadedFixture([prod]);
      const component = fixture.componentInstance;
      const element = fixture.nativeElement as HTMLElement;

      const segmentButtons = Array.from(
        element.querySelectorAll<HTMLButtonElement>('z-segment button'),
      );
      expect(segmentButtons).toHaveLength(5);
      expect(segmentButtons[0].getAttribute('aria-pressed')).toBe('true');

      segmentButtons[2].click();
      fixture.detectChanges();

      expect(component.activeTab()).toBe('browser');
      expect(component.visitedTabs()).toEqual(['overview', 'browser']);
      expect(component.isTabVisited('browser')).toBe(true);
      expect(component.isTabVisited('knowledge')).toBe(false);
      expect((element.querySelector('app-env-overview-tab') as HTMLElement).hidden).toBe(true);
      expect((element.querySelector('app-env-browser-tab') as HTMLElement).hidden).toBe(false);

      segmentButtons[0].click();
      fixture.detectChanges();
      segmentButtons[2].click();
      fixture.detectChanges();

      expect(component.visitedTabs()).toEqual(['overview', 'browser']);
    });

    it('lazily loads Kubernetes metadata and namespaces only once when opening the k8s tab', async () => {
      const prod = makeEnvironment();
      const fixture = await createLoadedFixture([prod]);
      const component = fixture.componentInstance;

      const overview: K8sOverview = {
        kubeconfigPath: '/home/ops/.kube/config',
        kubeconfigFound: true,
        currentContext: 'zenit-eu',
        contexts: [
          {
            name: 'zenit-eu',
            cluster: 'eu-cluster',
            current: true,
          },
        ],
        kubectlAvailable: true,
      };

      component.onTabChange('k8s');
      fixture.detectChanges();

      const overviewReq = httpMock.expectOne('/api/k8s/overview');
      expect(overviewReq.request.method).toBe('GET');
      overviewReq.flush(overview);

      await flushMicrotasks();

      const nsReq = httpMock.expectOne('/api/k8s/namespaces?context=zenit-eu');
      expect(nsReq.request.method).toBe('GET');
      nsReq.flush({ namespaces: ['app-prod', 'app-dev'] });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.activeTab()).toBe('k8s');
      expect(component.isTabVisited('k8s')).toBe(true);
      expect(component.k8sContexts()).toEqual(overview.contexts);
      expect(component.k8sNamespaces()).toEqual(['app-prod', 'app-dev']);

      component.onTabChange('overview');
      fixture.detectChanges();
      component.onTabChange('k8s');
      fixture.detectChanges();

      httpMock.expectNone('/api/k8s/overview');
      httpMock.expectNone('/api/k8s/namespaces?context=zenit-eu');
    });

    it('mounts the database tab and loads SQL snippets when switching to database', async () => {
      const prod = makeEnvironment();
      const fixture = await createLoadedFixture([prod]);
      const component = fixture.componentInstance;
      const element = fixture.nativeElement as HTMLElement;

      component.onTabChange('database');
      fixture.detectChanges();

      const snippetsReq = httpMock.expectOne(
        '/api/workspaces/ws-alpha/environments/env-prod/db/snippets',
      );
      expect(snippetsReq.request.method).toBe('GET');
      snippetsReq.flush({ snippets: [] });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.activeTab()).toBe('database');
      expect(component.isTabVisited('database')).toBe(true);
      expect((element.querySelector('app-env-database-tab') as HTMLElement).hidden).toBe(false);
      expect((element.querySelector('app-env-overview-tab') as HTMLElement).hidden).toBe(true);
    });
  });
});
