import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { of } from 'rxjs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZDialog, ZToast } from 'zenit-ui';
import { ForgeApiService } from '../../core/forge-api.service';
import type {
  DetectedForgeRepo,
  ForgeConnectionTestResult,
  ForgeInstance,
} from '../../core/forge.models';
import type { LayerConfig, Workspace } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { defaultForgeInstanceFormDraft } from './git-forge-instances-tab.component';
import { GitForgeComponent } from './git-forge.component';

interface MockToast {
  readonly show: ReturnType<typeof vi.fn<ZToast['show']>>;
  readonly info: ReturnType<typeof vi.fn<ZToast['info']>>;
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

interface MockDialog {
  readonly confirm: ReturnType<typeof vi.fn<ZDialog['confirm']>>;
}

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
    layers: [
      makeLayer(),
      makeLayer({
        id: 'frontend',
        name: 'Web UI',
        role: 'frontend',
        path: '/repo/zenit-ops/frontend',
        triggers: ['ui'],
      }),
    ],
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeInstance(overrides: Partial<ForgeInstance> = {}): ForgeInstance {
  return {
    id: 'inst-1',
    name: 'GitHub Cloud',
    provider: 'github',
    baseUrl: 'https://github.com',
    hasToken: true,
    tokenHint: 'ghp_...9x2a',
    username: 'octocat',
    isDefault: true,
    ...overrides,
  };
}

function makeDetectedRepo(overrides: Partial<DetectedForgeRepo> = {}): DetectedForgeRepo {
  return {
    layerId: 'backend',
    layerName: 'Backend API',
    repoPath: '/repo/zenit-ops/backend',
    detected: true,
    provider: 'github',
    instanceId: 'inst-1',
    instanceName: 'GitHub Cloud',
    baseUrl: 'https://github.com',
    owner: 'Zenit-Hosting-de',
    repo: 'zenit-ops',
    fullPath: 'Zenit-Hosting-de/zenit-ops',
    webUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops',
    hasAuth: true,
    ...overrides,
  };
}

function makeTestResult(
  overrides: Partial<ForgeConnectionTestResult> = {},
): ForgeConnectionTestResult {
  return {
    ok: true,
    instanceId: 'inst-1',
    provider: 'github',
    baseUrl: 'https://github.com',
    username: 'octocat',
    displayName: 'Octo Cat',
    version: '3.14.2',
    latencyMs: 42,
    authSource: 'pat',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 10; i += 1) {
    await Promise.resolve();
  }
}

describe('GitForgeComponent', () => {
  let fixture: ComponentFixture<GitForgeComponent> | null;
  let component: GitForgeComponent;
  let state: WorkstationStateService;
  let httpMock: HttpTestingController;
  let toastMock: MockToast;
  let dialogMock: MockDialog;

  function root(): HTMLElement {
    if (!fixture) {
      throw new Error('Fixture not mounted');
    }
    return fixture.nativeElement as HTMLElement;
  }

  function mountComponent(): HTMLElement {
    fixture = TestBed.createComponent(GitForgeComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
    return fixture.nativeElement as HTMLElement;
  }

  function tabButtons(): HTMLButtonElement[] {
    return Array.from(root().querySelectorAll<HTMLButtonElement>('button[role="tab"]'));
  }

  function findButtonByText(container: ParentNode, label: string): HTMLButtonElement {
    const btn = Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find((el) =>
      el.textContent?.includes(label),
    );
    if (!btn) {
      throw new Error(`Expected button containing "${label}" to exist`);
    }
    return btn;
  }

  function findSubmitButton(container: ParentNode, label: string): HTMLButtonElement {
    const btn = Array.from(
      container.querySelectorAll<HTMLButtonElement>('button[type="submit"]'),
    ).find((el) => el.textContent?.includes(label));
    if (!btn) {
      throw new Error(`Expected submit button containing "${label}" to exist`);
    }
    return btn;
  }

  function setInputValue(selector: string, value: string): void {
    const input = root().querySelector<HTMLInputElement>(selector);
    if (!input) {
      throw new Error(`Expected input "${selector}" to exist`);
    }
    input.value = value;
    input.dispatchEvent(new Event('input'));
    fixture?.detectChanges();
  }

  function setSelectValue(selector: string, value: string): void {
    const select = root().querySelector<HTMLSelectElement>(selector);
    if (!select) {
      throw new Error(`Expected select "${selector}" to exist`);
    }
    select.value = value;
    select.dispatchEvent(new Event('change'));
    fixture?.detectChanges();
  }

  function setToggleChecked(ariaLabel: string, checked: boolean): void {
    const toggle = root().querySelector<HTMLInputElement>(
      `input[type="checkbox"][aria-label="${ariaLabel}"]`,
    );
    if (!toggle) {
      throw new Error(`Expected toggle "${ariaLabel}" to exist`);
    }
    toggle.checked = checked;
    toggle.dispatchEvent(new Event('change'));
    fixture?.detectChanges();
  }

  function flushInstances(instances: ForgeInstance[] = [makeInstance()]): void {
    const req = httpMock.expectOne('/api/forges');
    expect(req.request.method).toBe('GET');
    req.flush({ instances });
  }

  function flushDetect(
    workspaceId: string,
    repos: DetectedForgeRepo[] = [makeDetectedRepo()],
  ): void {
    const req = httpMock.expectOne(
      `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/detect`,
    );
    expect(req.request.method).toBe('GET');
    req.flush({ workspaceId, repos });
  }

  async function mountWithWorkspace(
    workspace: Workspace = makeWorkspace(),
    opts: {
      instances?: ForgeInstance[];
      repos?: DetectedForgeRepo[];
    } = {},
  ): Promise<HTMLElement> {
    state.workspaces.set([workspace]);
    state.selectedWorkspaceId.set(workspace.id);

    const el = mountComponent();
    flushInstances(opts.instances);
    flushDetect(workspace.id, opts.repos);
    await flushMicrotasks();
    await fixture?.whenStable();
    fixture?.detectChanges();
    return el;
  }

  beforeEach(() => {
    localStorage.clear();
    fixture = null;
    toastMock = {
      show: vi.fn<ZToast['show']>(() => 1),
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 1),
      warning: vi.fn<ZToast['warning']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };
    dialogMock = {
      confirm: vi.fn<ZDialog['confirm']>(() => of(true)),
    };

    TestBed.configureTestingModule({
      imports: [GitForgeComponent],
      providers: [
        provideRouter([]),
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ZToast, useValue: toastMock },
        { provide: ZDialog, useValue: dialogMock },
      ],
    });

    state = TestBed.inject(WorkstationStateService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = null;
    httpMock.verify();
    vi.restoreAllMocks();
    localStorage.clear();
  });

  describe('creation and no-workspace state', () => {
    it('creates component, defaults to instances tab, loads instances, and hides workspace status bar', async () => {
      const el = mountComponent();

      expect(component).toBeTruthy();
      expect(component.activeTab()).toBe('instances');
      expect(component.refreshing()).toBe(false);
      expect(component.loadingInstances()).toBe(true);
      expect(component.layerOptions()).toEqual([]);
      expect(component.activeDetected()).toBeNull();

      const header = el.querySelector('z-page-header');
      expect(header?.querySelector('.z-pagehead__title')?.textContent?.trim()).toBe(
        'GitHub & GitLab Integration',
      );
      expect(header?.textContent).toContain('Aktualisieren');
      expect(el.querySelector('select[aria-label="Layer auswählen"]')).toBeNull();
      expect(el.querySelector('section.forge-status-bar')).toBeNull();
      expect(el.querySelector('app-git-forge-instances-tab')).not.toBeNull();
      expect(el.querySelector('app-git-forge-repos-detected')).not.toBeNull();

      flushInstances([
        makeInstance({
          defaultNamespace: 'Zenit-Hosting-de',
          apiBaseUrl: 'https://api.github.com',
          insecureSkipVerify: true,
        }),
      ]);
      await flushMicrotasks();
      await fixture?.whenStable();
      fixture?.detectChanges();

      expect(component.loadingInstances()).toBe(false);
      expect(component.instances()).toHaveLength(1);

      const instancesTab = el.querySelector('app-git-forge-instances-tab');
      expect(instancesTab?.querySelector('z-table-container')).not.toBeNull();
      expect(instancesTab?.textContent).toContain('GitHub Cloud');
      expect(instancesTab?.textContent).toContain('Standard');
      expect(instancesTab?.textContent).toContain('Self-Signed TLS');
      expect(instancesTab?.textContent).toContain('Namespace: Zenit-Hosting-de');
      expect(instancesTab?.textContent).toContain('API: https://api.github.com');
      expect(instancesTab?.textContent).toContain('PAT aktiv');
      expect(instancesTab?.textContent).toContain('ghp_...9x2a');
      expect(instancesTab?.textContent).toContain('octocat');

      const detectedPanel = el.querySelector('app-git-forge-repos-detected');
      expect(detectedPanel?.querySelector('z-empty-state .z-empty__title')?.textContent?.trim()).toBe(
        'Kein Workspace ausgewählt',
      );
      expect(detectedPanel?.querySelector('a[href="/repos"]')).not.toBeNull();

      httpMock.expectNone((req) => req.url.startsWith('/api/workspaces/'));
    });

    it('renders empty instances state when API omits instances list', async () => {
      const el = mountComponent();

      const req = httpMock.expectOne('/api/forges');
      expect(req.request.method).toBe('GET');
      req.flush({});
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.instances()).toEqual([]);
      expect(component.loadingInstances()).toBe(false);

      const instancesTab = el.querySelector('app-git-forge-instances-tab');
      expect(instancesTab?.querySelector('z-table-container')).toBeNull();
      expect(instancesTab?.querySelector('z-empty-state .z-empty__title')?.textContent?.trim()).toBe(
        'Noch keine Forge-Instanzen konfiguriert',
      );
    });

    it('shows error toast when instance loading fails and uses fallback message for empty errors', async () => {
      mountComponent();

      httpMock
        .expectOne('/api/forges')
        .flush({ error: 'DB unavailable' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();

      expect(component.loadingInstances()).toBe(false);
      expect(component.instances()).toEqual([]);
      expect(toastMock.error).toHaveBeenCalledWith('DB unavailable');

      const forgeApi = TestBed.inject(ForgeApiService);
      vi.spyOn(forgeApi, 'listInstances').mockRejectedValueOnce({});

      await component.loadInstances();

      expect(component.loadingInstances()).toBe(false);
      expect(toastMock.error).toHaveBeenLastCalledWith(
        'Forge-Instanzen konnten nicht geladen werden.',
      );
    });
  });

  describe('workspace detection and status bar', () => {
    it('auto-detects workspace on mount, shows pending badge, then renders status bar and layer controls', async () => {
      state.workspaces.set([makeWorkspace()]);
      state.selectedWorkspaceId.set('ws-1');

      const el = mountComponent();
      expect(component.detectingWorkspace()).toBe(true);
      expect(el.querySelector('section.forge-status-bar')?.textContent).toContain(
        'Erkenne Remote …',
      );

      flushInstances([
        makeInstance({ id: 'inst-1', name: 'GitHub Cloud', provider: 'github' }),
        makeInstance({
          id: 'inst-2',
          name: 'Self GitLab',
          provider: 'gitlab',
          baseUrl: 'https://gitlab.example.com',
          hasToken: false,
          isDefault: false,
        }),
      ]);
      flushDetect('ws-1', [
        makeDetectedRepo({ layerId: 'backend', layerName: 'Backend API', hasAuth: true }),
        makeDetectedRepo({
          layerId: 'frontend',
          layerName: 'Web UI',
          repoPath: '/repo/zenit-ops/frontend',
          provider: 'gitlab',
          instanceId: 'inst-2',
          instanceName: 'Self GitLab',
          baseUrl: 'https://gitlab.example.com',
          fullPath: 'zenit/web-ui',
          webUrl: 'https://gitlab.example.com/zenit/web-ui',
          hasAuth: false,
        }),
      ]);
      await flushMicrotasks();
      await fixture?.whenStable();
      fixture?.detectChanges();

      expect(component.detectingWorkspace()).toBe(false);
      expect(component.selectedLayerId()).toBe('backend');
      expect(component.detectedRepos()).toHaveLength(2);

      const statusBar = el.querySelector('section.forge-status-bar');
      expect(statusBar?.textContent).toContain('Zenit Ops');
      expect(statusBar?.textContent).toContain('GitHub');
      expect(statusBar?.textContent).toContain('GitHub Cloud');
      expect(statusBar?.textContent).toContain('Authentifiziert');
      expect(statusBar?.textContent).toContain('2 Instanz(en) konfiguriert');

      const link = statusBar?.querySelector<HTMLAnchorElement>('a.forge-link');
      expect(link?.getAttribute('href')).toBe('https://github.com/Zenit-Hosting-de/zenit-ops');
      expect(link?.textContent).toContain('Zenit-Hosting-de/zenit-ops');

      const select = el.querySelector<HTMLSelectElement>('select[aria-label="Layer auswählen"]');
      expect(select).not.toBeNull();
      expect(Array.from(select?.options ?? []).map((opt) => opt.textContent?.trim())).toEqual([
        'Backend API (backend)',
        'Web UI (frontend)',
      ]);

      const detectedPanel = el.querySelector('app-git-forge-repos-detected');
      expect(detectedPanel?.querySelector('z-table-container')).not.toBeNull();
      expect(detectedPanel?.textContent).toContain('Aktiv');

      findButtonByText(detectedPanel ?? el, 'Auswählen').click();
      fixture?.detectChanges();

      expect(component.selectedLayerId()).toBe('frontend');
      expect(statusBar?.textContent).toContain('GitLab');
      expect(statusBar?.textContent).toContain('Self GitLab');
      expect(statusBar?.textContent).toContain('Kein Token');
    });

    it('renders hostFromUrl fallback, unlinked fullPath, warning state, and not-checked state', async () => {
      const el = await mountWithWorkspace(makeWorkspace(), {
        repos: [
          makeDetectedRepo({
            instanceName: undefined,
            baseUrl: 'https://git.corp.local',
            webUrl: undefined,
            fullPath: 'platform/ops-api',
            hasAuth: false,
          }),
        ],
      });

      const statusBar = el.querySelector('section.forge-status-bar');
      expect(statusBar?.textContent).toContain('git.corp.local');
      expect(statusBar?.querySelector('a.forge-link')).toBeNull();
      expect(statusBar?.querySelector('span.mono-sm')?.textContent?.trim()).toBe(
        'platform/ops-api',
      );
      expect(statusBar?.textContent).toContain('Kein Token');

      component.detectedRepos.set([
        makeDetectedRepo({
          detected: false,
          provider: undefined,
          fullPath: undefined,
          webUrl: undefined,
          hasAuth: false,
          error: 'Remote zeigt auf unbekannten Host',
        }),
      ]);
      fixture?.detectChanges();

      expect(statusBar?.textContent).toContain('Kein Forge-Remote erkannt');
      expect(statusBar?.textContent).toContain('Remote zeigt auf unbekannten Host');

      component.detectedRepos.set([]);
      fixture?.detectChanges();

      expect(statusBar?.textContent).toContain('Noch nicht geprüft');
      const detectedPanel = el.querySelector('app-git-forge-repos-detected');
      expect(detectedPanel?.querySelector('z-empty-state .z-empty__title')?.textContent?.trim()).toBe(
        'Keine Repositories im Workspace erkannt',
      );
    });

    it('falls back to first detected repo layerId when current layer is absent and re-detects via button', async () => {
      const el = await mountWithWorkspace(
        makeWorkspace({ layers: [makeLayer({ id: 'root', name: 'Root' })] }),
        {
          repos: [makeDetectedRepo({ layerId: 'svc-a', layerName: 'Service A' })],
        },
      );

      expect(component.selectedLayerId()).toBe('svc-a');

      const detectedPanel = el.querySelector('app-git-forge-repos-detected');
      findButtonByText(detectedPanel ?? el, 'Remotes neu erkennen').click();
      fixture?.detectChanges();

      flushDetect('ws-1', [makeDetectedRepo({ layerId: undefined, repoPath: '/repo/root' })]);
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.selectedLayerId()).toBe('');
    });

    it('ignores stale detectWorkspace responses and errors after workspace switch and clears state when deselected', async () => {
      const ws1 = makeWorkspace({ id: 'ws-1', name: 'Workspace One' });
      const ws2 = makeWorkspace({
        id: 'ws-2',
        name: 'Workspace Two',
        layers: [makeLayer({ id: 'api', name: 'Core API' })],
      });

      state.workspaces.set([ws1, ws2]);
      state.selectedWorkspaceId.set('ws-1');
      mountComponent();
      flushInstances([]);

      const staleReq = httpMock.expectOne('/api/workspaces/ws-1/forge/detect');

      state.selectedWorkspaceId.set('ws-2');
      fixture?.detectChanges();

      const freshReq = httpMock.expectOne('/api/workspaces/ws-2/forge/detect');
      freshReq.flush({
        workspaceId: 'ws-2',
        repos: [makeDetectedRepo({ layerId: 'api', fullPath: 'org/ws-two' })],
      });
      staleReq.flush({
        workspaceId: 'ws-1',
        repos: [makeDetectedRepo({ layerId: 'backend', fullPath: 'org/stale-one' })],
      });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.selectedLayerId()).toBe('api');
      expect(component.activeDetected()?.fullPath).toBe('org/ws-two');
      expect(component.detectingWorkspace()).toBe(false);

      // Stale error must not surface a toast
      state.selectedWorkspaceId.set('ws-1');
      fixture?.detectChanges();
      const ws1ErrReq = httpMock.expectOne('/api/workspaces/ws-1/forge/detect');

      state.selectedWorkspaceId.set('ws-2');
      fixture?.detectChanges();
      flushDetect('ws-2', [makeDetectedRepo({ layerId: 'api', fullPath: 'org/ws-two-again' })]);
      ws1ErrReq.flush({ error: 'stale failure' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();

      expect(toastMock.error).not.toHaveBeenCalled();

      // Clearing workspace hides status bar and resets state
      state.workspaces.set([]);
      state.selectedWorkspaceId.set('');
      fixture?.detectChanges();

      expect(component.selectedLayerId()).toBe('');
      expect(component.detectedRepos()).toEqual([]);
      expect(root().querySelector('section.forge-status-bar')).toBeNull();
    });

    it('shows error toast for active workspace detection failure and ignores empty workspaceId', async () => {
      await mountWithWorkspace();

      await component.detectWorkspace('');
      httpMock.expectNone('/api/workspaces//forge/detect');

      const pending = component.detectWorkspace('ws-1');
      expect(component.detectingWorkspace()).toBe(true);

      httpMock
        .expectOne('/api/workspaces/ws-1/forge/detect')
        .flush({ error: 'git remote failed' }, { status: 500, statusText: 'Server Error' });
      await pending;

      expect(component.detectingWorkspace()).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('git remote failed');
    });
  });

  describe('instance form, CRUD, connection test, and delete dialog', () => {
    it('updates baseUrl on provider change only when creating and URL is empty or default', async () => {
      mountComponent();
      flushInstances([]);
      await flushMicrotasks();
      await fixture?.whenStable();
      fixture?.detectChanges();

      expect(component.instanceForm().provider).toBe('github');
      expect(component.instanceForm().baseUrl).toBe('https://github.com');

      setSelectValue('#forge-provider', 'gitlab');
      expect(component.instanceForm().provider).toBe('gitlab');
      expect(component.instanceForm().baseUrl).toBe('https://gitlab.com');

      setSelectValue('#forge-provider', 'github');
      expect(component.instanceForm().baseUrl).toBe('https://github.com');

      component.patchInstanceForm({ baseUrl: 'https://git.enterprise.local' });
      component.onProviderChange('gitlab');
      expect(component.instanceForm().baseUrl).toBe('https://git.enterprise.local');

      component.patchInstanceForm({ baseUrl: '   ' });
      component.onProviderChange('gitlab');
      expect(component.instanceForm().baseUrl).toBe('https://gitlab.com');

      component.startEditInstance(
        makeInstance({ provider: 'github', baseUrl: 'https://github.com' }),
      );
      component.onProviderChange('gitlab');
      expect(component.instanceForm().baseUrl).toBe('https://github.com');
    });

    it('warns when saving without name or baseUrl and sends no HTTP request', async () => {
      mountComponent();
      flushInstances([]);
      await flushMicrotasks();
      await fixture?.whenStable();
      fixture?.detectChanges();

      await component.saveInstance();
      expect(toastMock.warning).toHaveBeenCalledWith('Bitte mindestens Name und Base URL angeben.');

      component.patchInstanceForm({ name: 'Custom GitLab', baseUrl: '   ' });
      await component.saveInstance();
      expect(toastMock.warning).toHaveBeenCalledTimes(2);

      httpMock.expectNone((req) => req.method === 'POST' || req.method === 'PUT');
    });

    it('adds a new instance via DOM form submission, trims fields, resets form, reloads instances, and re-detects workspace', async () => {
      const el = await mountWithWorkspace();

      setSelectValue('#forge-provider', 'gitlab');
      setInputValue('#forge-name', '  Zenit GitLab  ');
      setInputValue('#forge-base-url', '  https://git.zenit.local  ');
      setInputValue('#forge-api-url', '  https://git.zenit.local/api/v4  ');
      setInputValue('#forge-token', '  glpat-secret  ');
      setInputValue('#forge-namespace', '  zenit/platform  ');
      setToggleChecked('Self-Signed TLS erlauben', true);
      setToggleChecked('Standard-Instanz für diesen Provider', true);
      await fixture?.whenStable();

      findSubmitButton(el, 'Instanz hinzufügen').click();
      fixture?.detectChanges();

      expect(component.savingInstance()).toBe(true);

      const postReq = httpMock.expectOne('/api/forges');
      expect(postReq.request.method).toBe('POST');
      expect(postReq.request.body).toEqual({
        name: 'Zenit GitLab',
        provider: 'gitlab',
        baseUrl: 'https://git.zenit.local',
        apiBaseUrl: 'https://git.zenit.local/api/v4',
        token: 'glpat-secret',
        defaultNamespace: 'zenit/platform',
        insecureSkipVerify: true,
        isDefault: true,
      });
      postReq.flush({ instance: makeInstance({ id: 'inst-gl', name: 'Zenit GitLab', provider: 'gitlab' }) });
      await flushMicrotasks();

      expect(toastMock.success).toHaveBeenCalledWith('Instanz „Zenit GitLab“ hinzugefügt.');
      expect(component.instanceForm()).toEqual(defaultForgeInstanceFormDraft());

      flushInstances([
        makeInstance(),
        makeInstance({ id: 'inst-gl', name: 'Zenit GitLab', provider: 'gitlab' }),
      ]);
      await flushMicrotasks();
      flushDetect('ws-1');
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.savingInstance()).toBe(false);
      expect(component.instances()).toHaveLength(2);
    });

    it('omits blank optional fields and token when creating an instance', async () => {
      mountComponent();
      flushInstances([]);
      await flushMicrotasks();

      component.patchInstanceForm({
        name: '  Public GitHub  ',
        baseUrl: '  https://github.com  ',
        apiBaseUrl: '   ',
        token: '   ',
        defaultNamespace: '',
      });

      const savePromise = component.saveInstance();
      const postReq = httpMock.expectOne('/api/forges');
      const body = postReq.request.body as Record<string, unknown>;
      expect('token' in body).toBe(false);
      expect(body['apiBaseUrl']).toBeUndefined();
      expect(body['defaultNamespace']).toBeUndefined();
      expect(body['name']).toBe('Public GitHub');
      expect(body['baseUrl']).toBe('https://github.com');

      postReq.flush({ instance: makeInstance({ id: 'inst-pub', hasToken: false }) });
      await flushMicrotasks();
      flushInstances([makeInstance({ id: 'inst-pub', hasToken: false })]);
      await savePromise;

      httpMock.expectNone((req) => req.url.includes('/forge/detect'));
    });

    it('edits, cancels, updates an instance via PUT, and preserves form on save failure', async () => {
      const el = mountComponent();
      const existing = makeInstance({
        id: 'inst-1',
        name: 'GitHub Enterprise',
        baseUrl: 'https://ghe.internal',
        apiBaseUrl: undefined,
        defaultNamespace: undefined,
        insecureSkipVerify: true,
        isDefault: false,
      });
      flushInstances([existing]);
      await flushMicrotasks();
      await fixture?.whenStable();
      fixture?.detectChanges();

      findButtonByText(el, 'Bearbeiten').click();
      fixture?.detectChanges();

      expect(component.editingInstanceId()).toBe('inst-1');
      expect(component.instanceForm()).toEqual({
        provider: 'github',
        name: 'GitHub Enterprise',
        baseUrl: 'https://ghe.internal',
        apiBaseUrl: '',
        token: '',
        defaultNamespace: '',
        insecureSkipVerify: true,
        isDefault: false,
      });
      expect(el.textContent).toContain('Forge-Instanz bearbeiten');
      expect(findSubmitButton(el, 'Änderungen speichern')).toBeTruthy();

      findButtonByText(el, 'Bearbeitung abbrechen').click();
      fixture?.detectChanges();

      expect(component.editingInstanceId()).toBeNull();
      expect(component.instanceForm()).toEqual(defaultForgeInstanceFormDraft());

      findButtonByText(el, 'Bearbeiten').click();
      fixture?.detectChanges();
      await fixture?.whenStable();
      setInputValue('#forge-name', 'GHE Updated');

      findSubmitButton(el, 'Änderungen speichern').click();
      fixture?.detectChanges();

      const putReq = httpMock.expectOne('/api/forges/inst-1');
      expect(putReq.request.method).toBe('PUT');
      expect(putReq.request.body).toEqual({
        name: 'GHE Updated',
        provider: 'github',
        baseUrl: 'https://ghe.internal',
        apiBaseUrl: undefined,
        defaultNamespace: undefined,
        insecureSkipVerify: true,
        isDefault: false,
      });
      putReq.flush({ instance: { ...existing, name: 'GHE Updated' } });
      await flushMicrotasks();

      expect(toastMock.success).toHaveBeenCalledWith('Instanz „GHE Updated“ aktualisiert.');
      expect(component.editingInstanceId()).toBeNull();
      flushInstances([{ ...existing, name: 'GHE Updated' }]);
      await flushMicrotasks();
      expect(component.savingInstance()).toBe(false);

      // Save failure preserves draft and shows error toast
      component.patchInstanceForm({ name: 'Broken', baseUrl: 'https://broken.local' });
      const failPromise = component.saveInstance();
      httpMock
        .expectOne('/api/forges')
        .flush({ error: 'Duplicate instance name' }, { status: 400, statusText: 'Bad Request' });
      await failPromise;

      expect(component.savingInstance()).toBe(false);
      expect(component.instanceForm().name).toBe('Broken');
      expect(toastMock.error).toHaveBeenCalledWith('Duplicate instance name');
    });

    it('reloads instances when clicking Neu laden in instances panel', async () => {
      const el = mountComponent();
      flushInstances([makeInstance()]);
      await flushMicrotasks();
      fixture?.detectChanges();

      const instancesTab = el.querySelector('app-git-forge-instances-tab');
      findButtonByText(instancesTab ?? el, 'Neu laden').click();
      fixture?.detectChanges();

      flushInstances([makeInstance({ name: 'Reloaded GH' })]);
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.instances()[0].name).toBe('Reloaded GH');
    });

    it('tests instance connection across success, failure, missing error, HTTP rejection, and alert dismissal', async () => {
      const el = mountComponent();
      const inst = makeInstance({ id: 'inst-1', name: 'GitHub Cloud' });
      flushInstances([inst]);
      await flushMicrotasks();
      fixture?.detectChanges();

      findButtonByText(el, 'Verbindung testen').click();
      fixture?.detectChanges();
      expect(component.testingInstanceId()).toBe('inst-1');

      const okReq = httpMock.expectOne('/api/forges/inst-1/test');
      expect(okReq.request.method).toBe('POST');
      expect(okReq.request.body).toEqual({});
      okReq.flush(makeTestResult());
      await flushMicrotasks();

      expect(toastMock.success).toHaveBeenCalledWith(
        'Verbindung zu „GitHub Cloud“ erfolgreich (42\u00a0ms).',
      );
      flushInstances([inst]);
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.testingInstanceId()).toBeNull();
      const okAlert = el.querySelector('z-alert[role="status"]');
      expect(okAlert?.classList.contains('z-alert--success')).toBe(true);
      expect(okAlert?.querySelector('.z-alert__title')?.textContent).toContain(
        'Verbindung erfolgreich',
      );
      const okBody = okAlert?.querySelector('.z-alert__body')?.textContent ?? '';
      expect(okBody).toContain('octocat');
      expect(okBody).toContain('Octo Cat');
      expect(okBody).toContain('3.14.2');
      expect(okBody).toContain('42');
      expect(okBody).toContain('Personal Access Token');

      findButtonByText(okAlert ?? el, 'Schließen').click();
      fixture?.detectChanges();
      expect(component.lastTestResult()).toBeNull();
      expect(el.querySelector('z-alert')).toBeNull();

      // ok=false with server error
      const failResultPromise = component.testInstance(inst);
      httpMock
        .expectOne('/api/forges/inst-1/test')
        .flush(makeTestResult({ ok: false, error: 'Bad credentials', latencyMs: 18 }));
      await failResultPromise;
      fixture?.detectChanges();

      expect(toastMock.error).toHaveBeenCalledWith('Bad credentials');
      const errAlert = el.querySelector('z-alert[role="alert"]');
      expect(errAlert?.classList.contains('z-alert--danger')).toBe(true);
      expect(errAlert?.querySelector('.z-alert__title')?.textContent).toContain(
        'Verbindung fehlgeschlagen',
      );
      expect(errAlert?.querySelector('.z-alert__body')?.textContent).toContain('Bad credentials');

      // ok=false without error string uses fallback message
      const fallbackPromise = component.testInstance(inst);
      httpMock
        .expectOne('/api/forges/inst-1/test')
        .flush(makeTestResult({ ok: false, error: undefined, latencyMs: 25 }));
      await fallbackPromise;
      fixture?.detectChanges();

      expect(toastMock.error).toHaveBeenCalledWith(
        'Verbindungstest für „GitHub Cloud“ fehlgeschlagen.',
      );
      expect(el.querySelector('z-alert[role="alert"] .z-alert__body')?.textContent).toContain(
        'Instanz nicht erreichbar oder Token ungültig.',
      );

      // HTTP rejection
      const rejectPromise = component.testInstance(inst);
      httpMock
        .expectOne('/api/forges/inst-1/test')
        .flush({ error: 'Connection refused' }, { status: 502, statusText: 'Bad Gateway' });
      await rejectPromise;

      expect(component.testingInstanceId()).toBeNull();
      expect(toastMock.error).toHaveBeenCalledWith('Connection refused');
    });

    it('deletes instance only after confirmation, clears matching edit/test state, and handles delete errors', async () => {
      const inst1 = makeInstance({ id: 'inst-1', name: 'GitHub Cloud' });
      const inst2 = makeInstance({ id: 'inst-2', name: 'GitLab Self', provider: 'gitlab' });
      const el = await mountWithWorkspace(makeWorkspace(), { instances: [inst1, inst2] });

      // Cancel confirmation -> no DELETE sent
      dialogMock.confirm.mockReturnValueOnce(of(false));
      findButtonByText(el, 'Löschen').click();
      await flushMicrotasks();

      expect(dialogMock.confirm).toHaveBeenCalledWith({
        title: 'Forge-Instanz „GitHub Cloud“ löschen?',
        body: 'Die konfigurierte GitHub-Instanz (https://github.com) inklusive gespeichertem Access Token wird dauerhaft entfernt.',
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      });
      httpMock.expectNone((req) => req.method === 'DELETE');

      // Delete non-matching instance preserves editingInstanceId and lastTestResult
      component.startEditInstance(inst1);
      component.lastTestResult.set(makeTestResult({ instanceId: 'inst-1' }));

      dialogMock.confirm.mockReturnValueOnce(of(true));
      const deleteOther = component.deleteInstance(inst2);
      await flushMicrotasks();
      expect(component.deletingInstanceId()).toBe('inst-2');

      const delOtherReq = httpMock.expectOne('/api/forges/inst-2');
      expect(delOtherReq.request.method).toBe('DELETE');
      delOtherReq.flush({ deleted: true });
      await flushMicrotasks();
      flushInstances([inst1]);
      await flushMicrotasks();
      flushDetect('ws-1');
      await deleteOther;

      expect(component.editingInstanceId()).toBe('inst-1');
      expect(component.lastTestResult()?.instanceId).toBe('inst-1');
      expect(toastMock.success).toHaveBeenCalledWith('Instanz „GitLab Self“ gelöscht.');

      // Delete matching instance clears edit & test state
      dialogMock.confirm.mockReturnValueOnce(of(true));
      const deleteMatching = component.deleteInstance(inst1);
      await flushMicrotasks();

      httpMock.expectOne('/api/forges/inst-1').flush({ deleted: true });
      await flushMicrotasks();
      flushInstances([]);
      await flushMicrotasks();
      flushDetect('ws-1', []);
      await deleteMatching;

      expect(component.editingInstanceId()).toBeNull();
      expect(component.lastTestResult()).toBeNull();
      expect(component.deletingInstanceId()).toBeNull();
      expect(toastMock.success).toHaveBeenCalledWith('Instanz „GitHub Cloud“ gelöscht.');

      // HTTP failure clears deletingInstanceId and shows error toast
      dialogMock.confirm.mockReturnValueOnce(of(true));
      const failedDelete = component.deleteInstance(inst2);
      await flushMicrotasks();

      httpMock
        .expectOne('/api/forges/inst-2')
        .flush({ error: 'Delete failed' }, { status: 500, statusText: 'Server Error' });
      await failedDelete;

      expect(component.deletingInstanceId()).toBeNull();
      expect(toastMock.error).toHaveBeenCalledWith('Delete failed');
    });
  });

  describe('tab switching, layer switching, and refreshAll', () => {
    it('renders all 7 tabs and switches cleanly without a workspace', async () => {
      const el = mountComponent();
      flushInstances([]);
      await flushMicrotasks();
      fixture?.detectChanges();

      const tabs = tabButtons();
      expect(tabs.map((btn) => btn.textContent?.trim())).toEqual([
        'Instanzen (GitHub & GitLab)',
        'Pull & Merge Requests',
        'Issues',
        'CI / Pipelines',
        'Git Sync (Pull & Push)',
        'Release-Planung & Changelog',
        'Remote-Repos & Klonen',
      ]);
      expect(tabs[0].getAttribute('aria-selected')).toBe('true');

      const expected: Array<{
        index: number;
        tab: string;
        selector: string;
        emptyTitle?: string;
      }> = [
        {
          index: 1,
          tab: 'prs',
          selector: 'app-git-forge-prs-tab',
          emptyTitle: 'Kein Workspace ausgewählt',
        },
        {
          index: 2,
          tab: 'issues',
          selector: 'app-git-forge-issues-tab',
          emptyTitle: 'Kein Workspace ausgewählt',
        },
        { index: 3, tab: 'ci', selector: 'app-git-forge-ci-repos' },
        { index: 4, tab: 'sync', selector: 'z-empty-state', emptyTitle: 'Kein Workspace gewählt' },
        {
          index: 5,
          tab: 'release-studio',
          selector: 'z-empty-state',
          emptyTitle: 'Kein Workspace gewählt',
        },
        { index: 6, tab: 'repos', selector: 'app-git-forge-ci-repos' },
      ];

      for (const item of expected) {
        tabs[item.index].click();
        fixture?.detectChanges();
        expect(component.activeTab()).toBe(item.tab);
        expect(tabs[item.index].getAttribute('aria-selected')).toBe('true');
        expect(el.querySelector(item.selector)).not.toBeNull();
        if (item.emptyTitle) {
          expect(el.querySelector('z-empty-state .z-empty__title')?.textContent?.trim()).toBe(
            item.emptyTitle,
          );
        }
      }

      const refreshPromise = component.refreshAll();
      flushInstances([]);
      await refreshPromise;
      await flushMicrotasks();
      expect(component.refreshing()).toBe(false);

      httpMock.expectNone((req) => req.url.startsWith('/api/workspaces/'));
    });

    it('flushes eager HTTP requests when switching to ci, sync, and release-studio tabs with a workspace', async () => {
      const el = await mountWithWorkspace();
      const tabs = tabButtons();

      // CI tab eagerly fetches pipelines via constructor effect
      tabs[3].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('ci');
      expect(el.querySelector('app-git-forge-ci-repos')).not.toBeNull();

      const ciReq = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines?layerId=backend&limit=25');
      expect(ciReq.request.method).toBe('GET');
      ciReq.flush({ repo: makeDetectedRepo(), pipelines: [] });
      await flushMicrotasks();

      // Sync tab eagerly fetches sync status and branches via constructor effect
      tabs[4].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('sync');
      expect(el.querySelector('app-git-forge-sync')).not.toBeNull();

      const syncStatusReq = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/sync/status?layerId=backend',
      );
      expect(syncStatusReq.request.method).toBe('GET');
      syncStatusReq.flush({
        repoPath: '/repo/zenit-ops/backend',
        isGitRepo: true,
        branch: 'main',
        ahead: 0,
        behind: 0,
        clean: true,
        dirtyCount: 0,
        detected: true,
        hasToken: true,
        localBranches: ['main'],
        localTags: [],
      });

      const branchesReq = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/branches?layerId=backend&limit=100',
      );
      expect(branchesReq.request.method).toBe('GET');
      branchesReq.flush({ localBranches: ['main'], remoteBranches: [], currentBranch: 'main' });
      await flushMicrotasks();

      // Release studio tab eagerly fetches unified release plan via constructor effect
      tabs[5].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('release-studio');
      expect(el.querySelector('app-git-forge-release-studio')).not.toBeNull();

      const planReq = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/releases/plan?layerId=backend',
      );
      expect(planReq.request.method).toBe('GET');
      planReq.flush({
        workspaceId: 'ws-1',
        workspaceName: 'Zenit Ops',
        repoPath: '/repo/zenit-ops/backend',
        branch: 'main',
        dirtyCount: 0,
        changelog: {
          repoPath: '/repo/zenit-ops/backend',
          repoName: 'zenit-ops',
          latestTag: 'v1.0.0',
          nextTag: 'v1.1.0',
          tags: ['v1.0.0'],
          bumpOptions: {
            latestTag: 'v1.0.0',
            recommended: 'v1.1.0',
            patch: 'v1.0.1',
            minor: 'v1.1.0',
            major: 'v2.0.0',
            prerelease: 'v1.1.0-rc.1',
            reason: 'feat commits',
          },
          commits: [],
          markdown: '## v1.1.0',
          hasChangelogFile: false,
          breakingCount: 0,
          featureCount: 1,
          fixCount: 0,
          detected: makeDetectedRepo(),
        },
        checklist: [],
        remoteReleases: [],
      });
      await flushMicrotasks();

      // Repos tab does not trigger any eager HTTP request
      tabs[6].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('repos');
      expect(el.querySelector('app-git-forge-ci-repos')).not.toBeNull();
      httpMock.expectNone((req) => req.url.startsWith('/api/'));
    });

    it('reloads mounted PRs and Issues tabs on layer change, refreshAll, and detectWorkspace', async () => {
      const el = await mountWithWorkspace(makeWorkspace(), {
        repos: [
          makeDetectedRepo({ layerId: 'backend', detected: false, error: 'No token configured' }),
          makeDetectedRepo({ layerId: 'frontend', detected: true }),
        ],
      });
      const tabs = tabButtons();

      // Initial switch loads PRs immediately because the PR tab panel is eagerly mounted
      tabs[1].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('prs');
      expect(el.querySelector('app-git-forge-prs-tab')).not.toBeNull();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/prs?layerId=backend&state=open&limit=50')
        .flush({ repo: makeDetectedRepo({ layerId: 'backend' }), prs: [] });
      await flushMicrotasks();

      // Alert action button navigates back to instances tab
      findButtonByText(el.querySelector('app-git-forge-prs-tab') ?? el, 'Instanzen öffnen').click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('instances');

      // Re-open PRs tab and switch layer via header select
      tabs[1].click();
      fixture?.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/prs?layerId=backend&state=open&limit=50')
        .flush({ repo: makeDetectedRepo({ layerId: 'backend' }), prs: [] });
      await flushMicrotasks();
      await fixture?.whenStable();
      setSelectValue('select[aria-label="Layer auswählen"]', 'frontend');

      httpMock
        .expectOne('/api/workspaces/ws-1/forge/prs?layerId=frontend&state=open&limit=50')
        .flush({ repo: makeDetectedRepo({ layerId: 'frontend' }), prs: [] });
      await flushMicrotasks();

      // refreshAll reloads instances, detect (without double PR reload), and active PRs tab
      const refreshPromise = component.refreshAll();
      expect(component.refreshing()).toBe(true);

      flushInstances([makeInstance()]);
      await flushMicrotasks();
      flushDetect('ws-1', [
        makeDetectedRepo({ layerId: 'backend' }),
        makeDetectedRepo({ layerId: 'frontend' }),
      ]);
      await flushMicrotasks();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/prs?layerId=frontend&state=open&limit=50')
        .flush({ repo: makeDetectedRepo({ layerId: 'frontend' }), prs: [] });
      await refreshPromise;
      expect(component.refreshing()).toBe(false);

      // Switch to Issues tab and trigger reload via onTabChange, onLayerChange, refreshAll, and detectWorkspace
      tabs[2].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('issues');
      expect(el.querySelector('app-git-forge-issues-tab')).not.toBeNull();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues?layerId=frontend&state=open&limit=50')
        .flush({ repo: makeDetectedRepo({ layerId: 'frontend' }), issues: [] });
      await flushMicrotasks();

      component.onTabChange('issues');
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues?layerId=frontend&state=open&limit=50')
        .flush({ repo: makeDetectedRepo({ layerId: 'frontend' }), issues: [] });
      await flushMicrotasks();

      component.onLayerChange('backend');
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues?layerId=backend&state=open&limit=50')
        .flush({ repo: makeDetectedRepo({ layerId: 'backend' }), issues: [] });
      await flushMicrotasks();

      const detectReload = component.detectWorkspace('ws-1');
      flushDetect('ws-1', [makeDetectedRepo({ layerId: 'backend' })]);
      await flushMicrotasks();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues?layerId=backend&state=open&limit=50')
        .flush({ repo: makeDetectedRepo({ layerId: 'backend' }), issues: [] });
      await detectReload;

      const issuesRefresh = component.refreshAll();
      httpMock
        .expectOne('/api/forges')
        .flush({ error: 'temporary outage' }, { status: 503, statusText: 'Service Unavailable' });
      await flushMicrotasks();
      flushDetect('ws-1', [makeDetectedRepo({ layerId: 'backend' })]);
      await flushMicrotasks();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues?layerId=backend&state=open&limit=50')
        .flush({ repo: makeDetectedRepo({ layerId: 'backend' }), issues: [] });
      await issuesRefresh;

      expect(toastMock.error).toHaveBeenCalledWith('temporary outage');
      expect(component.refreshing()).toBe(false);
    });
  });

  describe('computed signals', () => {
    it('computes layerOptions from workspace layers or multi-repo detectedRepos fallback', async () => {
      await mountWithWorkspace(
        makeWorkspace({
          layers: [
            makeLayer({ id: 'api', name: 'API', role: 'backend' }),
            makeLayer({ id: 'web', name: 'Web', role: '' }),
          ],
        }),
      );

      expect(component.layerOptions()).toEqual([
        { id: 'api', label: 'API (backend)' },
        { id: 'web', label: 'Web' },
      ]);

      state.workspaces.set([makeWorkspace({ layers: [] })]);
      component.detectedRepos.set([
        makeDetectedRepo({ layerId: 'l1', layerName: 'Layer One', repoPath: '/r/1' }),
        makeDetectedRepo({ layerId: 'l2', layerName: '', fullPath: 'org/l2', repoPath: '/r/2' }),
        makeDetectedRepo({ layerId: '', layerName: '', fullPath: 'org/l3', repoPath: '/r/3' }),
        makeDetectedRepo({
          layerId: undefined,
          layerName: '',
          fullPath: '',
          repoPath: '/r/fallback',
        }),
      ]);

      expect(component.layerOptions()).toEqual([
        { id: 'l1', label: 'Layer One' },
        { id: 'l2', label: 'l2' },
        { id: '', label: 'org/l3' },
        { id: '', label: '/r/fallback' },
      ]);

      component.detectedRepos.set([makeDetectedRepo({ layerId: 'solo' })]);
      expect(component.layerOptions()).toEqual([]);
    });

    it('computes activeDetected by matching selectedLayerId or falling back to first entry or null', () => {
      mountComponent();
      flushInstances([]);

      expect(component.activeDetected()).toBeNull();

      const first = makeDetectedRepo({ layerId: 'backend', instanceId: 'inst-1' });
      const second = makeDetectedRepo({ layerId: 'frontend', instanceId: 'inst-2' });
      component.detectedRepos.set([first, second]);

      component.selectedLayerId.set('');
      expect(component.activeDetected()).toEqual(first);

      component.selectedLayerId.set('frontend');
      expect(component.activeDetected()).toEqual(second);

      component.selectedLayerId.set('unknown-layer');
      expect(component.activeDetected()).toEqual(first);
    });
  });
});
