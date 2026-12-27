import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { ActivatedRoute, provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type { DetectedForgeRepo, ForgeInstance } from '../../core/forge.models';
import type { LayerConfig, Workspace } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { GitForgeReleaseStudioComponent } from '../git-forge/git-forge-release-studio.component';
import { ReleasesComponent } from './releases.component';

@Component({
  selector: 'app-git-forge-release-studio',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: '<div data-testid="release-studio-stub"></div>',
})
class MockGitForgeReleaseStudioComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly initialTag = input<string>('');
  readonly instances = input<ForgeInstance[]>([]);
  readonly detected = input<DetectedForgeRepo | null>(null);
}

interface MockToast {
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'api',
    name: 'API',
    path: '/repos/api',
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
    name: 'Zenit Platform',
    path: `/repos/${id}`,
    group: 'platform',
    defaultProvider: 'claude',
    createdAt: '2026-12-27T09:00:00.000Z',
    hasHarness: true,
    hasClaudeDir: false,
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
    id: 'forge-gh-1',
    name: 'GitHub',
    provider: 'github',
    baseUrl: 'https://github.com',
    hasToken: true,
    isDefault: true,
    ...overrides,
  };
}

function makeDetectedRepo(overrides: Partial<DetectedForgeRepo> = {}): DetectedForgeRepo {
  return {
    repoPath: '/repos/ws-1',
    detected: true,
    provider: 'github',
    instanceId: 'forge-gh-1',
    instanceName: 'GitHub',
    fullPath: 'zenit/platform',
    hasAuth: true,
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('ReleasesComponent', () => {
  let fixture: ComponentFixture<ReleasesComponent> | undefined;
  let component: ReleasesComponent;
  let state: WorkstationStateService;
  let httpMock: HttpTestingController;
  let mockToast: MockToast;

  const getFixture = (): ComponentFixture<ReleasesComponent> => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return fixture;
  };

  const getRoot = (): HTMLElement => getFixture().nativeElement as HTMLElement;

  const getLayerSelect = (): HTMLSelectElement | null =>
    getRoot().querySelector<HTMLSelectElement>('select[aria-label="Layer auswählen"]');

  const getStudioStub = (): MockGitForgeReleaseStudioComponent => {
    const debugEl = getFixture().debugElement.query(
      By.directive(MockGitForgeReleaseStudioComponent),
    );
    if (!debugEl) {
      throw new Error('Release studio stub not rendered');
    }
    return debugEl.componentInstance as MockGitForgeReleaseStudioComponent;
  };

  const spyQueryParams = (params: Record<string, string | null>): void => {
    const route = TestBed.inject(ActivatedRoute);
    vi.spyOn(route.snapshot.queryParamMap, 'get').mockImplementation(
      (name: string): string | null => params[name] ?? null,
    );
  };

  const createFixture = (): ComponentFixture<ReleasesComponent> => {
    fixture = TestBed.createComponent(ReleasesComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
    return fixture;
  };

  const mountWorkspace = async (options: {
    workspace: Workspace;
    instances?: ForgeInstance[];
    detectedRepos?: DetectedForgeRepo[];
  }): Promise<void> => {
    const { workspace, instances = [makeInstance()], detectedRepos = [] } = options;
    state.workspaces.set([workspace]);
    state.selectedWorkspaceId.set(workspace.id);

    const created = createFixture();

    const instancesReq = httpMock.expectOne('/api/forges');
    expect(instancesReq.request.method).toBe('GET');
    instancesReq.flush({ instances });

    const detectReq = httpMock.expectOne(
      `/api/workspaces/${encodeURIComponent(workspace.id)}/forge/detect`,
    );
    expect(detectReq.request.method).toBe('GET');
    detectReq.flush({ workspaceId: workspace.id, repos: detectedRepos });

    await flushMicrotasks();
    created.detectChanges();
  };

  beforeEach(async () => {
    localStorage.clear();
    mockToast = {
      error: vi.fn<ZToast['error']>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [ReleasesComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ZToast, useValue: mockToast },
      ],
    })
      .overrideComponent(ReleasesComponent, {
        remove: { imports: [GitForgeReleaseStudioComponent] },
        add: { imports: [MockGitForgeReleaseStudioComponent] },
      })
      .compileComponents();

    state = TestBed.inject(WorkstationStateService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = undefined;
    httpMock.verify();
    vi.restoreAllMocks();
    localStorage.clear();
  });

  describe('creation and empty state without workspace', () => {
    it('creates the component, loads forge instances, and renders empty state with links', async () => {
      const instances = [makeInstance()];
      const created = createFixture();

      expect(component).toBeTruthy();
      expect(component.selectedLayerId()).toBe('');
      expect(component.initialTag()).toBe('');
      expect(component.layerOptions()).toEqual([]);
      expect(component.activeDetected()).toBeNull();

      const instancesReq = httpMock.expectOne('/api/forges');
      expect(instancesReq.request.method).toBe('GET');
      instancesReq.flush({ instances });

      await flushMicrotasks();
      created.detectChanges();

      expect(component.instances()).toEqual(instances);
      expect(getLayerSelect()).toBeNull();
      expect(getRoot().querySelector('app-git-forge-release-studio')).toBeNull();

      const header = getRoot().querySelector('z-page-header');
      expect(header?.textContent).toContain('Release-Planung & Publishing');
      expect(header?.textContent).toContain('Git-Tags, SemVer-Vorschläge');

      const pipelinesLink = getRoot().querySelector<HTMLAnchorElement>(
        'z-page-header a[routerLink="/pipelines"]',
      );
      const headerForgeLink = getRoot().querySelector<HTMLAnchorElement>(
        'z-page-header a[routerLink="/git-forge"]',
      );
      expect(pipelinesLink?.getAttribute('href')).toBe('/pipelines');
      expect(pipelinesLink?.textContent).toContain('Pipelines & Deploy');
      expect(headerForgeLink?.getAttribute('href')).toBe('/git-forge');
      expect(headerForgeLink?.textContent).toContain('GitHub & GitLab');

      const emptyState = getRoot().querySelector('z-empty-state');
      expect(emptyState?.textContent).toContain('Kein Workspace gewählt');
      expect(emptyState?.textContent).toContain('Wähle in der Seitenleiste ein Git-Repository aus');

      const reposLink = getRoot().querySelector<HTMLAnchorElement>(
        'z-empty-state a[routerLink="/repos"]',
      );
      const emptyForgeLink = getRoot().querySelector<HTMLAnchorElement>(
        'z-empty-state a[routerLink="/git-forge"]',
      );
      expect(reposLink?.getAttribute('href')).toBe('/repos');
      expect(reposLink?.textContent?.trim()).toBe('Repos verwalten');
      expect(emptyForgeLink?.getAttribute('href')).toBe('/git-forge');
      expect(emptyForgeLink?.textContent).toContain('GitHub & GitLab');
    });
  });

  describe('workspace loading and layer selector', () => {
    it('renders layer selector and forwards bindings to the release studio stub', async () => {
      const apiLayer = makeLayer({ id: 'api', name: 'API', role: 'backend' });
      const webLayer = makeLayer({ id: 'web', name: 'Web', path: '/repos/web' });
      const ws = makeWorkspace({ id: 'ws-1', layers: [apiLayer, webLayer] });
      const instances = [makeInstance()];
      const apiRepo = makeDetectedRepo({
        layerId: 'api',
        layerName: 'API',
        repoPath: '/repos/api',
      });
      const webRepo = makeDetectedRepo({
        layerId: 'web',
        layerName: 'Web',
        repoPath: '/repos/web',
      });

      await mountWorkspace({
        workspace: ws,
        instances,
        detectedRepos: [apiRepo, webRepo],
      });

      expect(getRoot().querySelector('z-empty-state')).toBeNull();
      expect(getRoot().querySelector('z-empty-state a[routerLink="/repos"]')).toBeNull();

      const select = getLayerSelect();
      expect(select).not.toBeNull();
      const options = Array.from(select?.querySelectorAll('option') ?? []);
      expect(options.map((option) => option.value)).toEqual(['api', 'web']);
      expect(options.map((option) => option.textContent?.trim())).toEqual(['API (backend)', 'Web']);
      expect(select?.value).toBe('api');

      const studio = getStudioStub();
      expect(studio.workspaceId()).toBe('ws-1');
      expect(studio.layerId()).toBe('api');
      expect(studio.initialTag()).toBe('');
      expect(studio.instances()).toEqual(instances);
      expect(studio.detected()).toEqual(apiRepo);

      expect(
        getRoot().querySelector<HTMLAnchorElement>('z-page-header a[routerLink="/pipelines"]')
          ?.getAttribute('href'),
      ).toBe('/pipelines');
      expect(
        getRoot().querySelector<HTMLAnchorElement>('z-page-header a[routerLink="/git-forge"]')
          ?.getAttribute('href'),
      ).toBe('/git-forge');
    });

    it('falls back to detected repositories when workspace has no layers and multiple repos exist', async () => {
      const ws = makeWorkspace({ id: 'ws-multi', layers: [] });
      const repoA = makeDetectedRepo({
        layerId: 'svc-a',
        layerName: 'Service A',
        repoPath: '/repos/svc-a',
      });
      const repoB = makeDetectedRepo({
        layerId: 'svc-b',
        layerName: 'Service B',
        repoPath: '/repos/svc-b',
      });

      await mountWorkspace({
        workspace: ws,
        detectedRepos: [repoA, repoB],
      });

      const select = getLayerSelect();
      expect(select).not.toBeNull();
      const options = Array.from(select?.querySelectorAll('option') ?? []);
      expect(options.map((option) => option.value)).toEqual(['svc-a', 'svc-b']);
      expect(options.map((option) => option.textContent?.trim())).toEqual([
        'Service A',
        'Service B',
      ]);
      expect(select?.value).toBe('svc-a');
      expect(component.selectedLayerId()).toBe('svc-a');
      expect(getStudioStub().detected()).toEqual(repoA);
    });

    it('hides layer selector when workspace has no layers and at most one detected repo', async () => {
      const ws = makeWorkspace({ id: 'ws-solo', layers: [] });
      const soloRepo = makeDetectedRepo({ repoPath: '/repos/solo' });

      await mountWorkspace({
        workspace: ws,
        detectedRepos: [soloRepo],
      });

      expect(getLayerSelect()).toBeNull();
      expect(getStudioStub().workspaceId()).toBe('ws-solo');
      expect(getStudioStub().detected()).toEqual(soloRepo);
    });
  });

  describe('switching layers and workspaces', () => {
    it('switches active layer and detected repo when the layer selector changes', async () => {
      const ws = makeWorkspace({
        id: 'ws-switch',
        layers: [
          makeLayer({ id: 'api', name: 'API', role: 'backend' }),
          makeLayer({ id: 'web', name: 'Web', path: '/repos/web' }),
        ],
      });
      const apiRepo = makeDetectedRepo({ layerId: 'api', repoPath: '/repos/api' });
      const webRepo = makeDetectedRepo({ layerId: 'web', repoPath: '/repos/web' });

      await mountWorkspace({
        workspace: ws,
        detectedRepos: [apiRepo, webRepo],
      });

      const select = getLayerSelect();
      expect(select).not.toBeNull();
      if (!select) {
        return;
      }

      select.value = 'web';
      select.dispatchEvent(new Event('change'));
      await flushMicrotasks();
      getFixture().detectChanges();

      expect(component.selectedLayerId()).toBe('web');
      expect(component.activeDetected()).toEqual(webRepo);
      expect(getStudioStub().layerId()).toBe('web');
      expect(getStudioStub().detected()).toEqual(webRepo);
    });

    it('re-detects on workspace change without reloading instances and ignores stale responses', async () => {
      const ws1 = makeWorkspace({
        id: 'ws-1',
        name: 'One',
        layers: [makeLayer({ id: 'api', name: 'API' })],
      });
      const ws2 = makeWorkspace({
        id: 'ws-2',
        name: 'Two',
        layers: [makeLayer({ id: 'web', name: 'Web', path: '/repos/web' })],
      });
      state.workspaces.set([ws1, ws2]);
      state.selectedWorkspaceId.set(ws1.id);

      const created = createFixture();
      httpMock.expectOne('/api/forges').flush({ instances: [makeInstance()] });
      const ws1DetectReq = httpMock.expectOne('/api/workspaces/ws-1/forge/detect');

      state.selectedWorkspaceId.set(ws2.id);
      created.detectChanges();

      const ws2DetectReq = httpMock.expectOne('/api/workspaces/ws-2/forge/detect');
      httpMock.expectNone('/api/forges');

      ws1DetectReq.flush({
        workspaceId: 'ws-1',
        repos: [makeDetectedRepo({ layerId: 'api', repoPath: '/repos/ws-1/api' })],
      });
      await flushMicrotasks();
      created.detectChanges();

      expect(component.detectedRepos()).toEqual([]);
      expect(component.selectedLayerId()).toBe('web');

      const ws2Repo = makeDetectedRepo({ layerId: 'web', repoPath: '/repos/ws-2/web' });
      ws2DetectReq.flush({ workspaceId: 'ws-2', repos: [ws2Repo] });
      await flushMicrotasks();
      created.detectChanges();

      expect(component.detectedRepos()).toEqual([ws2Repo]);
      expect(getStudioStub().workspaceId()).toBe('ws-2');
      expect(getStudioStub().layerId()).toBe('web');
      expect(getStudioStub().detected()).toEqual(ws2Repo);

      state.workspaces.set([]);
      await flushMicrotasks();
      created.detectChanges();

      expect(getRoot().querySelector('z-empty-state')).not.toBeNull();
      expect(getRoot().querySelector('app-git-forge-release-studio')).toBeNull();
      expect(getLayerSelect()).toBeNull();
    });
  });

  describe('query parameters', () => {
    it('applies trimmed layerId and tag query params when matching layer exists', async () => {
      spyQueryParams({ layerId: '  web  ', tag: ' v2.1.0 ' });
      const ws = makeWorkspace({
        id: 'ws-qp',
        layers: [
          makeLayer({ id: 'api', name: 'API' }),
          makeLayer({ id: 'web', name: 'Web', path: '/repos/web' }),
        ],
      });
      const apiRepo = makeDetectedRepo({ layerId: 'api', repoPath: '/repos/api' });
      const webRepo = makeDetectedRepo({ layerId: 'web', repoPath: '/repos/web' });

      await mountWorkspace({
        workspace: ws,
        detectedRepos: [apiRepo, webRepo],
      });

      expect(component.initialTag()).toBe('v2.1.0');
      expect(component.selectedLayerId()).toBe('web');
      expect(getLayerSelect()?.value).toBe('web');

      const studio = getStudioStub();
      expect(studio.initialTag()).toBe('v2.1.0');
      expect(studio.layerId()).toBe('web');
      expect(studio.detected()).toEqual(webRepo);
    });

    it('falls back to the first layer when requested layerId query param is unknown', async () => {
      spyQueryParams({ layerId: 'unknown-layer', tag: 'v1.0.0' });
      const ws = makeWorkspace({
        id: 'ws-qp-fallback',
        layers: [
          makeLayer({ id: 'api', name: 'API' }),
          makeLayer({ id: 'web', name: 'Web', path: '/repos/web' }),
        ],
      });

      await mountWorkspace({
        workspace: ws,
        detectedRepos: [makeDetectedRepo({ layerId: 'api' })],
      });

      expect(component.selectedLayerId()).toBe('api');
      expect(component.initialTag()).toBe('v1.0.0');
      expect(getStudioStub().layerId()).toBe('api');
    });
  });

  describe('error handling', () => {
    it('shows error toast when loading forge instances fails', async () => {
      const created = createFixture();
      httpMock
        .expectOne('/api/forges')
        .flush({ error: 'Forge API offline' }, { status: 500, statusText: 'Server Error' });

      await flushMicrotasks();
      created.detectChanges();

      expect(mockToast.error).toHaveBeenCalledWith('Forge API offline');
      expect(component.instances()).toEqual([]);
    });

    it('shows error toast when workspace detection fails for active workspace', async () => {
      const ws = makeWorkspace({ id: 'ws-err' });
      state.workspaces.set([ws]);
      state.selectedWorkspaceId.set(ws.id);

      const created = createFixture();
      httpMock.expectOne('/api/forges').flush({ instances: [] });
      httpMock
        .expectOne('/api/workspaces/ws-err/forge/detect')
        .flush({ error: 'Git remote unlesbar' }, { status: 500, statusText: 'Server Error' });

      await flushMicrotasks();
      created.detectChanges();

      expect(mockToast.error).toHaveBeenCalledWith('Git remote unlesbar');
      expect(component.detectedRepos()).toEqual([]);
    });

    it('suppresses detection error toast when workspace switched before failure settled', async () => {
      const ws1 = makeWorkspace({ id: 'ws-old' });
      const ws2 = makeWorkspace({ id: 'ws-new' });
      state.workspaces.set([ws1, ws2]);
      state.selectedWorkspaceId.set(ws1.id);

      const created = createFixture();
      httpMock.expectOne('/api/forges').flush({ instances: [] });
      const oldDetectReq = httpMock.expectOne('/api/workspaces/ws-old/forge/detect');

      state.selectedWorkspaceId.set(ws2.id);
      created.detectChanges();
      const newDetectReq = httpMock.expectOne('/api/workspaces/ws-new/forge/detect');

      oldDetectReq.flush(
        { error: 'Stale detect error' },
        { status: 500, statusText: 'Server Error' },
      );
      newDetectReq.flush({ workspaceId: 'ws-new', repos: [] });

      await flushMicrotasks();
      created.detectChanges();

      expect(mockToast.error).not.toHaveBeenCalled();
    });
  });
});
