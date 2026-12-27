import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { ZToast } from 'zenit-ui';
import { ForgeSyncApiService } from '../../core/forge-sync-api.service';
import type { GitSyncResult, GitSyncStatus } from '../../core/forge-sync.models';
import type { DetectedForgeRepo, ForgeInstance } from '../../core/forge.models';
import type { GitFileChange, WorkingTreeStatus } from '../../core/git-client.models';
import type { LayerConfig, Workspace } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { GitClientComponent } from './git-client.component';

interface MockToast {
  readonly show: ReturnType<typeof vi.fn<ZToast['show']>>;
  readonly info: ReturnType<typeof vi.fn<ZToast['info']>>;
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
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

function makeFileChange(
  overrides: Partial<GitFileChange> & Pick<GitFileChange, 'path'>,
): GitFileChange {
  return {
    indexStatus: ' ',
    worktreeStatus: 'M',
    staged: false,
    unstaged: true,
    untracked: false,
    conflicted: false,
    ...overrides,
  };
}

function makeStatus(overrides: Partial<WorkingTreeStatus> = {}): WorkingTreeStatus {
  return {
    repoPath: '/repo/zenit-ops/backend',
    isGitRepo: true,
    branch: 'main',
    headSha: 'abc1234def5678',
    upstream: 'origin/main',
    ahead: 1,
    behind: 0,
    clean: true,
    staged: [],
    unstaged: [],
    untracked: [],
    conflicted: [],
    files: [],
    lastCommitSubject: 'chore: keep working tree clean',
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
    instanceId: 'forge-1',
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

function makeForgeInstance(overrides: Partial<ForgeInstance> = {}): ForgeInstance {
  return {
    id: 'forge-1',
    name: 'GitHub Cloud',
    provider: 'github',
    baseUrl: 'https://github.com',
    hasToken: true,
    isDefault: true,
    ...overrides,
  };
}

function makeSyncStatus(overrides: Partial<GitSyncStatus> = {}): GitSyncStatus {
  return {
    repoPath: '/repo/zenit-ops/backend',
    isGitRepo: true,
    branch: 'main',
    upstream: 'origin/main',
    ahead: 1,
    behind: 0,
    clean: true,
    dirtyCount: 0,
    remoteName: 'origin',
    remoteUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops.git',
    detected: true,
    provider: 'github',
    instanceId: 'forge-1',
    instanceName: 'GitHub Cloud',
    hasToken: true,
    authMode: 'pat-https',
    localBranches: ['main'],
    localTags: ['v1.0.0'],
    latestTag: 'v1.0.0',
    ...overrides,
  };
}

function makeSyncResult(overrides: Partial<GitSyncResult> = {}): GitSyncResult {
  return {
    ok: true,
    operation: 'fetch',
    branch: 'main',
    remote: 'origin',
    authUsed: 'pat-https',
    output: 'From origin\n * [up to date] main -> origin/main',
    ...overrides,
  };
}

function layerQuery(layerId: string): string {
  return layerId ? `?layerId=${encodeURIComponent(layerId)}` : '';
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 10; i += 1) {
    await Promise.resolve();
  }
}

describe('GitClientComponent', () => {
  let fixture: ComponentFixture<GitClientComponent> | null;
  let component: GitClientComponent;
  let state: WorkstationStateService;
  let httpMock: HttpTestingController;
  let toastMock: MockToast;

  function root(): HTMLElement {
    if (!fixture) {
      throw new Error('Fixture not mounted');
    }
    return fixture.nativeElement as HTMLElement;
  }

  function mountComponent(): HTMLElement {
    fixture = TestBed.createComponent(GitClientComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
    return fixture.nativeElement as HTMLElement;
  }

  function tabButtons(): HTMLButtonElement[] {
    return Array.from(root().querySelectorAll<HTMLButtonElement>('button[role="tab"]'));
  }

  function findHeaderButton(label: string): HTMLButtonElement {
    const header = root().querySelector('z-page-header');
    if (!header) {
      throw new Error('Expected z-page-header to be rendered');
    }
    const btn = Array.from(header.querySelectorAll<HTMLButtonElement>('button')).find((el) =>
      el.textContent?.includes(label),
    );
    if (!btn) {
      throw new Error(`Expected header button "${label}" to exist`);
    }
    return btn;
  }

  function findButtonByText(container: ParentNode, label: string): HTMLButtonElement {
    const btn = Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find((el) =>
      el.textContent?.includes(label),
    );
    if (!btn) {
      throw new Error(`Expected button "${label}" to exist`);
    }
    return btn;
  }

  function flushInstances(instances: ForgeInstance[] = [makeForgeInstance()]): void {
    const req = httpMock.expectOne('/api/forges');
    expect(req.request.method).toBe('GET');
    req.flush({ instances });
  }

  function flushWorkspaceContext(
    workspaceId: string,
    layerId: string,
    opts: {
      status?: WorkingTreeStatus;
      repos?: DetectedForgeRepo[];
      syncStatus?: GitSyncStatus;
    } = {},
  ): void {
    const q = layerQuery(layerId);

    const statusReq = httpMock.expectOne(
      `/api/workspaces/${encodeURIComponent(workspaceId)}/git/client/status${q}`,
    );
    expect(statusReq.request.method).toBe('GET');
    statusReq.flush(opts.status ?? makeStatus());

    const detectReq = httpMock.expectOne(
      `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/detect`,
    );
    expect(detectReq.request.method).toBe('GET');
    detectReq.flush({ workspaceId, repos: opts.repos ?? [makeDetectedRepo()] });

    const syncReq = httpMock.expectOne(
      `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/sync/status${q}`,
    );
    expect(syncReq.request.method).toBe('GET');
    syncReq.flush(opts.syncStatus ?? makeSyncStatus());
  }

  async function mountWithWorkspace(
    workspace: Workspace = makeWorkspace(),
    opts: {
      instances?: ForgeInstance[];
      status?: WorkingTreeStatus;
      repos?: DetectedForgeRepo[];
      syncStatus?: GitSyncStatus;
    } = {},
  ): Promise<HTMLElement> {
    const firstLayer = workspace.layers?.[0]?.id ?? '';
    state.workspaces.set([workspace]);
    state.selectedWorkspaceId.set(workspace.id);

    const el = mountComponent();
    flushInstances(opts.instances);
    flushWorkspaceContext(workspace.id, firstLayer, opts);
    await flushMicrotasks();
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

    TestBed.configureTestingModule({
      imports: [GitClientComponent],
      providers: [
        provideRouter([]),
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ZToast, useValue: toastMock },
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

  describe('creation and no-workspace empty state', () => {
    it('creates component, defaults to clone tab, loads forge instances, and hides workspace controls', async () => {
      const el = mountComponent();

      expect(component).toBeTruthy();
      expect(component.activeTab()).toBe('clone');
      expect(component.layerOptions()).toEqual([]);
      expect(component.activeLayerLabel()).toBe('');
      expect(component.activeDetected()).toBeNull();
      expect(component.isGitRepoReady()).toBe(true);
      expect(component.busySync()).toBe(false);
      expect(component.hasConflictOrOp()).toBe(false);

      flushInstances([makeForgeInstance()]);
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.instances()).toHaveLength(1);
      expect(el.querySelector('app-git-clone-panel')).not.toBeNull();
      expect(el.querySelector('app-git-status-bar')).toBeNull();
      expect(el.querySelector('app-git-conflict-banner')).toBeNull();
      expect(el.querySelector('select[aria-label="Multi-Repo Layer auswählen"]')).toBeNull();
      expect(el.querySelector('z-page-header')?.textContent).not.toContain('Fetch');
      expect(el.querySelector('z-page-header')?.textContent).not.toContain('Pull');
      expect(el.querySelector('z-page-header')?.textContent).not.toContain('Push');
      expect(el.querySelector('z-page-header')?.textContent).toContain('Neu laden');

      expect(el.querySelector('a[href="/worktrees"]')).not.toBeNull();
      expect(el.querySelector('a[href="/git-forge"]')).not.toBeNull();
      expect(el.querySelector('a[href="/releases"]')).not.toBeNull();
      expect(el.querySelector('a[href="/repos"]')).not.toBeNull();

      httpMock.expectNone((req) => req.url.startsWith('/api/workspaces/'));
    });

    it('shows empty state across workspace-scoped tabs when no workspace is selected and jumps back to clone', async () => {
      const el = mountComponent();
      flushInstances([]);
      await flushMicrotasks();
      fixture?.detectChanges();

      const tabs = tabButtons();
      expect(tabs).toHaveLength(5);

      for (const tabIndex of [0, 1, 2, 4]) {
        tabs[tabIndex].click();
        fixture?.detectChanges();
        expect(el.querySelector('z-empty-state')).not.toBeNull();
        expect(el.textContent).toContain('Kein Workspace ausgewählt');
      }

      tabs[0].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('changes');
      findButtonByText(el, 'Repository klonen / erstellen').click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('clone');
      expect(el.querySelector('app-git-clone-panel')).not.toBeNull();

      httpMock.expectNone((req) => req.url.startsWith('/api/workspaces/'));
    });

    it('swallows forge instance loading failures as non-fatal', async () => {
      mountComponent();
      const req = httpMock.expectOne('/api/forges');
      req.flush({ error: 'unavailable' }, { status: 503, statusText: 'Service Unavailable' });
      await flushMicrotasks();

      expect(component.instances()).toEqual([]);
      expect(toastMock.error).not.toHaveBeenCalled();
    });
  });

  describe('workspace-loaded state', () => {
    it('loads status, detected repos, sync status, and renders layer options and action buttons', async () => {
      const el = await mountWithWorkspace();

      expect(component.activeTab()).toBe('changes');
      expect(component.selectedLayerId()).toBe('backend');
      expect(component.status()?.branch).toBe('main');
      expect(component.syncStatus()?.authMode).toBe('pat-https');
      expect(component.detectedRepos()).toHaveLength(1);
      expect(component.activeDetected()?.instanceId).toBe('forge-1');
      expect(component.layerOptions()).toEqual([
        { id: 'backend', label: 'Backend API (backend)' },
        { id: 'frontend', label: 'Web UI (frontend)' },
      ]);
      expect(component.activeLayerLabel()).toBe('Backend API (backend)');

      expect(el.querySelector('app-git-status-bar')).not.toBeNull();
      expect(el.querySelector('app-git-changes-panel')).not.toBeNull();
      expect(el.querySelector('app-git-conflict-banner')).toBeNull();
      expect(el.textContent).not.toContain('Kein Workspace ausgewählt');

      const select = el.querySelector<HTMLSelectElement>('select[aria-label="Multi-Repo Layer auswählen"]');
      expect(select).not.toBeNull();
      expect(Array.from(select?.options ?? []).map((opt) => opt.textContent?.trim())).toEqual([
        'Backend API (backend)',
        'Web UI (frontend)',
      ]);

      expect(findHeaderButton('Fetch').disabled).toBe(false);
      expect(findHeaderButton('Pull').disabled).toBe(false);
      expect(findHeaderButton('Push').disabled).toBe(false);
      expect(el.textContent).toContain('Zenit Ops');
      expect(el.textContent).toContain('Branch: main');
      expect(el.textContent).toContain('Token-Auth aktiv');
    });

    it('normalizes omitted status arrays to empty arrays', async () => {
      state.workspaces.set([makeWorkspace({ layers: [] })]);
      state.selectedWorkspaceId.set('ws-1');

      mountComponent();
      flushInstances([]);

      const statusReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/status');
      statusReq.flush({
        repoPath: '/repo/zenit-ops',
        isGitRepo: true,
        branch: 'main',
        ahead: 0,
        behind: 0,
        clean: true,
      });
      httpMock.expectOne('/api/workspaces/ws-1/forge/detect').flush({ workspaceId: 'ws-1', repos: [] });
      httpMock.expectOne('/api/workspaces/ws-1/forge/sync/status').flush(makeSyncStatus());

      await flushMicrotasks();

      expect(component.status()?.staged).toEqual([]);
      expect(component.status()?.unstaged).toEqual([]);
      expect(component.status()?.untracked).toEqual([]);
      expect(component.status()?.conflicted).toEqual([]);
      expect(component.status()?.files).toEqual([]);
    });

    it('captures status load errors, renders retry alert, and ignores stale status responses', async () => {
      state.workspaces.set([makeWorkspace()]);
      state.selectedWorkspaceId.set('ws-1');

      const el = mountComponent();
      flushInstances();

      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/status?layerId=backend')
        .flush({ error: 'git status exploded' }, { status: 500, statusText: 'Server Error' });
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/detect')
        .flush({ workspaceId: 'ws-1', repos: [] });
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/sync/status?layerId=backend')
        .flush(makeSyncStatus());

      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.statusError()).toBe('git status exploded');
      expect(component.loadingStatus()).toBe(false);
      expect(el.textContent).toContain('Git-Status konnte nicht geladen werden');
      expect(el.textContent).toContain('git status exploded');

      const firstRetry = component.loadStatus();
      const firstReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/status?layerId=backend');

      const secondRetry = component.loadStatus();
      const secondReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/status?layerId=backend');

      secondReq.flush(makeStatus({ branch: 'release/v2' }));
      firstReq.flush(makeStatus({ branch: 'stale-branch' }));

      await Promise.all([firstRetry, secondRetry]);
      fixture?.detectChanges();

      expect(component.status()?.branch).toBe('release/v2');
      expect(component.statusError()).toBe('');
      expect(component.loadingStatus()).toBe(false);
    });

    it('clears detectedRepos and syncStatus on non-fatal detect and sync-status errors', async () => {
      state.workspaces.set([makeWorkspace()]);
      state.selectedWorkspaceId.set('ws-1');

      mountComponent();
      component.detectedRepos.set([makeDetectedRepo()]);
      component.syncStatus.set(makeSyncStatus());
      fixture?.detectChanges();

      flushInstances();
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/status?layerId=backend')
        .flush(makeStatus());
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/detect')
        .flush({ error: 'detect failed' }, { status: 500, statusText: 'Server Error' });
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/sync/status?layerId=backend')
        .flush({ error: 'sync failed' }, { status: 500, statusText: 'Server Error' });

      await flushMicrotasks();

      expect(component.detectedRepos()).toEqual([]);
      expect(component.syncStatus()).toBeNull();
      expect(component.status()?.branch).toBe('main');
    });

    it('reloads status and sync status on layer change without re-running forge detection', async () => {
      await mountWithWorkspace();
      component.lastSyncResult.set(makeSyncResult({ ok: true, operation: 'fetch' }));

      component.onLayerChange('frontend');

      expect(component.selectedLayerId()).toBe('frontend');
      expect(component.lastSyncResult()).toBeNull();

      const statusReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/status?layerId=frontend');
      statusReq.flush(makeStatus({ branch: 'feat/ui', repoPath: '/repo/zenit-ops/frontend' }));

      const syncReq = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/status?layerId=frontend');
      syncReq.flush(makeSyncStatus({ branch: 'feat/ui', repoPath: '/repo/zenit-ops/frontend' }));

      httpMock.expectNone('/api/workspaces/ws-1/forge/detect');
      await flushMicrotasks();

      expect(component.status()?.branch).toBe('feat/ui');
      expect(component.activeLayerLabel()).toBe('Web UI (frontend)');
    });

    it('resets state across workspace switches, preserves user-picked tab, and returns to clone when cleared', async () => {
      const ws1 = makeWorkspace({ id: 'ws-1', name: 'Workspace One' });
      const ws2 = makeWorkspace({
        id: 'ws-2',
        name: 'Workspace Two',
        path: '/repo/two',
        layers: [makeLayer({ id: 'api', name: 'Core API', role: 'backend', path: '/repo/two/api' })],
      });

      await mountWithWorkspace(ws1);
      component.lastSyncResult.set(makeSyncResult());
      component.onTabChange('history');
      fixture?.detectChanges();

      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/log?layerId=backend&limit=60&skip=0')
        .flush({ commits: [] });
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/branches?layerId=backend')
        .flush({ branches: [] });
      await flushMicrotasks();

      state.workspaces.set([ws1, ws2]);
      state.selectedWorkspaceId.set('ws-2');
      fixture?.detectChanges();

      expect(component.activeTab()).toBe('history');
      expect(component.selectedLayerId()).toBe('api');
      expect(component.status()).toBeNull();
      expect(component.statusError()).toBe('');
      expect(component.detectedRepos()).toEqual([]);
      expect(component.syncStatus()).toBeNull();
      expect(component.lastSyncResult()).toBeNull();

      flushWorkspaceContext('ws-2', 'api', {
        status: makeStatus({ branch: 'develop', repoPath: '/repo/two/api' }),
      });
      httpMock
        .expectOne('/api/workspaces/ws-2/git/client/log?layerId=api&limit=60&skip=0')
        .flush({ commits: [] });
      httpMock
        .expectOne('/api/workspaces/ws-2/git/client/branches?layerId=api')
        .flush({ branches: [] });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.status()?.branch).toBe('develop');

      state.workspaces.set([]);
      state.selectedWorkspaceId.set('');
      fixture?.detectChanges();

      expect(component.activeTab()).toBe('clone');
      expect(component.selectedLayerId()).toBe('');
      expect(component.status()).toBeNull();
      expect(root().querySelector('app-git-clone-panel')).not.toBeNull();
    });

    it('handles onCloned by refreshing workspaces, selecting the new workspace, and switching to changes', async () => {
      const clonedWs = makeWorkspace({ id: 'ws-cloned', name: 'Cloned Repo', layers: [] });
      mountComponent();
      flushInstances([]);
      await flushMicrotasks();

      const refreshSpy = vi
        .spyOn(state, 'refreshWorkspaces')
        .mockImplementation(async () => {
          state.workspaces.set([clonedWs]);
        });
      const selectSpy = vi
        .spyOn(state, 'selectWorkspace')
        .mockImplementation((id: string) => {
          state.selectedWorkspaceId.set(id);
        });

      const clonedPromise = component.onCloned('ws-cloned');
      await flushMicrotasks();

      expect(refreshSpy).toHaveBeenCalledTimes(1);
      expect(selectSpy).toHaveBeenCalledWith('ws-cloned');

      flushInstances([makeForgeInstance()]);
      await flushMicrotasks();
      flushWorkspaceContext('ws-cloned', '', {
        status: makeStatus({ repoPath: '/repo/cloned' }),
      });
      await clonedPromise;

      expect(component.activeTab()).toBe('changes');
      expect(component.refreshing()).toBe(false);

      fixture?.detectChanges();
      flushWorkspaceContext('ws-cloned', '', {
        status: makeStatus({ repoPath: '/repo/cloned' }),
      });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(root().querySelector('app-git-changes-panel')).not.toBeNull();
    });
  });

  describe('non-git repo warning state and conflict banner', () => {
    it('shows warning alert, disables sync buttons, hides changes panel, and navigates to clone tab', async () => {
      const el = await mountWithWorkspace(makeWorkspace(), {
        status: makeStatus({
          isGitRepo: false,
          repoPath: '/tmp/uninitialized-dir',
          branch: '',
          upstream: undefined,
          ahead: 0,
          behind: 0,
          clean: true,
        }),
      });

      expect(component.isGitRepoReady()).toBe(false);
      expect(el.querySelector('app-git-changes-panel')).toBeNull();
      expect(el.querySelector('app-git-status-bar')?.textContent).toContain('Kein Git-Repository');

      const warningAlert = el.querySelector('.git-tab-body z-alert');
      expect(warningAlert).not.toBeNull();
      expect(warningAlert?.textContent).toContain('Kein initialisiertes Git-Repository');
      expect(warningAlert?.textContent).toContain('/tmp/uninitialized-dir');

      expect(findHeaderButton('Fetch').disabled).toBe(true);
      expect(findHeaderButton('Pull').disabled).toBe(true);
      expect(findHeaderButton('Push').disabled).toBe(true);

      findButtonByText(el, 'Zum Klonen-Tab').click();
      fixture?.detectChanges();

      expect(component.activeTab()).toBe('clone');
      expect(el.querySelector('app-git-clone-panel')).not.toBeNull();
    });

    it('renders conflict banner when conflicted files exist and opens diff via onInspectConflictFile', async () => {
      const conflictFile = makeFileChange({
        path: 'src/conflict.ts',
        indexStatus: 'U',
        worktreeStatus: 'U',
        unstaged: false,
        conflicted: true,
      });

      const el = await mountWithWorkspace(makeWorkspace(), {
        status: makeStatus({
          clean: false,
          inProgressOp: 'rebase',
          conflicted: [conflictFile],
          files: [conflictFile],
        }),
      });

      expect(component.hasConflictOrOp()).toBe(true);
      expect(el.querySelector('app-git-conflict-banner')).not.toBeNull();

      component.onInspectConflictFile('src/conflict.ts');
      fixture?.detectChanges();

      expect(component.activeTab()).toBe('changes');
      expect(component.inspectPathRequest()).toEqual({ path: 'src/conflict.ts', seq: 1 });

      const diffReq = httpMock.expectOne(
        '/api/workspaces/ws-1/git/client/diff?path=src%2Fconflict.ts&staged=false&layerId=backend',
      );
      expect(diffReq.request.method).toBe('GET');
      diffReq.flush({ path: 'src/conflict.ts', staged: false, diff: '@@ -1 +1 @@\n-a\n+b\n' });
      await flushMicrotasks();
    });
  });

  describe('tab and panel switching', () => {
    it('switches rendered panels and triggers each tab panel data loads', async () => {
      const el = await mountWithWorkspace();
      const tabs = tabButtons();

      expect(tabs.map((btn) => btn.textContent?.trim())).toEqual([
        'Änderungen & Commit',
        'Historie & Commits',
        'Branches, Merge & Stashes',
        'Klonen & Neues Repo',
        'Remotes, Submodules & Tags',
      ]);
      expect(tabs[0].getAttribute('aria-selected')).toBe('true');
      expect(el.querySelector('app-git-changes-panel')).not.toBeNull();

      tabs[1].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('history');
      expect(el.querySelector('app-git-changes-panel')).toBeNull();
      expect(el.querySelector('app-git-history-panel')).not.toBeNull();
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/log?layerId=backend&limit=60&skip=0')
        .flush({ commits: [] });
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/branches?layerId=backend')
        .flush({ branches: [] });
      await flushMicrotasks();

      tabs[2].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('branches');
      expect(el.querySelector('app-git-history-panel')).toBeNull();
      expect(el.querySelector('app-git-branches-panel')).not.toBeNull();
      expect(el.querySelector('app-git-stash-panel')).not.toBeNull();
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/branches?layerId=backend')
        .flush({ branches: [] });
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/stashes?layerId=backend')
        .flush({ stashes: [] });
      await flushMicrotasks();

      tabs[3].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('clone');
      expect(el.querySelector('app-git-branches-panel')).toBeNull();
      expect(el.querySelector('app-git-clone-panel')).not.toBeNull();
      httpMock.expectNone((req) => req.url.startsWith('/api/'));

      tabs[4].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('remotes');
      expect(el.querySelector('app-git-clone-panel')).toBeNull();
      expect(el.querySelector('app-git-remotes-panel')).not.toBeNull();
      expect(el.querySelector('app-git-tags-panel')).not.toBeNull();
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/remotes?layerId=backend')
        .flush({ remotes: [] });
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/submodules?layerId=backend')
        .flush({ submodules: [] });
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/sync/status?layerId=backend')
        .flush(makeSyncStatus());
      await flushMicrotasks();
    });
  });

  describe('runSyncOp flows and error handling', () => {
    it('executes fetch via DOM button, updates busy flags, shows success toast, and reloads context', async () => {
      await mountWithWorkspace();

      findHeaderButton('Fetch').click();
      fixture?.detectChanges();

      expect(component.fetching()).toBe(true);
      expect(component.busySync()).toBe(true);

      const fetchReq = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/fetch');
      expect(fetchReq.request.method).toBe('POST');
      expect(fetchReq.request.body).toEqual({
        layerId: 'backend',
        instanceId: 'forge-1',
        prune: true,
        tags: true,
        useTokenHttps: true,
      });

      const result = makeSyncResult({ ok: true, operation: 'fetch', branch: 'main' });
      fetchReq.flush(result);
      await flushMicrotasks();

      expect(component.lastSyncResult()).toEqual(result);
      expect(toastMock.success).toHaveBeenCalledWith('Fetch erfolgreich abgeschlossen.');

      flushWorkspaceContext('ws-1', 'backend');
      await flushMicrotasks();

      expect(component.fetching()).toBe(false);
      expect(component.busySync()).toBe(false);
    });

    it('executes pull respecting useTokenHttps setting and reloads context', async () => {
      await mountWithWorkspace();
      component.useTokenHttps.set(false);

      const pullPromise = component.runPull();
      expect(component.pulling()).toBe(true);

      const pullReq = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/pull');
      expect(pullReq.request.method).toBe('POST');
      expect(pullReq.request.body).toEqual({
        layerId: 'backend',
        instanceId: 'forge-1',
        useTokenHttps: false,
      });
      pullReq.flush(makeSyncResult({ ok: true, operation: 'pull' }));
      await flushMicrotasks();

      flushWorkspaceContext('ws-1', 'backend');
      await pullPromise;

      expect(toastMock.success).toHaveBeenCalledWith('Pull erfolgreich abgeschlossen.');
      expect(component.pulling()).toBe(false);
      expect(component.busySync()).toBe(false);
    });

    it('sets setUpstream based on whether status has an upstream branch during push', async () => {
      await mountWithWorkspace(makeWorkspace(), {
        status: makeStatus({ upstream: 'origin/main' }),
      });

      const firstPush = component.runPush();
      const firstReq = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/push');
      expect(firstReq.request.body).toEqual({
        layerId: 'backend',
        instanceId: 'forge-1',
        setUpstream: false,
        useTokenHttps: true,
      });
      firstReq.flush(makeSyncResult({ ok: true, operation: 'push' }));
      await flushMicrotasks();

      flushWorkspaceContext('ws-1', 'backend', {
        status: makeStatus({ upstream: undefined }),
      });
      await firstPush;

      const secondPush = component.runPush();
      const secondReq = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/push');
      expect(secondReq.request.body).toEqual({
        layerId: 'backend',
        instanceId: 'forge-1',
        setUpstream: true,
        useTokenHttps: true,
      });
      secondReq.flush(makeSyncResult({ ok: true, operation: 'push' }));
      await flushMicrotasks();

      flushWorkspaceContext('ws-1', 'backend');
      await secondPush;

      expect(toastMock.success).toHaveBeenCalledTimes(2);
      expect(toastMock.success).toHaveBeenLastCalledWith('Push erfolgreich abgeschlossen.');
    });

    it('handles ok=false sync responses with error toast and still reloads workspace context', async () => {
      await mountWithWorkspace();

      const failedPromise = component.runFetch();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/sync/fetch')
        .flush(makeSyncResult({ ok: false, operation: 'fetch', error: 'Remote auth failed' }));
      await flushMicrotasks();

      expect(component.lastSyncResult()?.ok).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('Remote auth failed');
      flushWorkspaceContext('ws-1', 'backend');
      await failedPromise;

      const fallbackPromise = component.runFetch();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/sync/fetch')
        .flush(makeSyncResult({ ok: false, operation: 'fetch', error: undefined }));
      await flushMicrotasks();

      expect(toastMock.error).toHaveBeenCalledWith('Fetch fehlgeschlagen.');
      flushWorkspaceContext('ws-1', 'backend');
      await fallbackPromise;
      expect(component.fetching()).toBe(false);
    });

    it('handles HTTP rejection in runSyncOp without reloading context and uses fallback for empty errors', async () => {
      await mountWithWorkspace();

      const pushPromise = component.runPush();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/sync/push')
        .flush({ error: 'Non-fast-forward update' }, { status: 409, statusText: 'Conflict' });
      await pushPromise;

      expect(component.pushing()).toBe(false);
      expect(component.busySync()).toBe(false);
      expect(component.lastSyncResult()).toEqual({
        ok: false,
        operation: 'push',
        error: 'Non-fast-forward update',
      });
      expect(toastMock.error).toHaveBeenCalledWith('Non-fast-forward update');
      httpMock.expectNone((req) => req.url.includes('/git/client/status'));

      const syncApi = TestBed.inject(ForgeSyncApiService);
      vi.spyOn(syncApi, 'pull').mockRejectedValueOnce({});

      await component.runPull();

      expect(component.pulling()).toBe(false);
      expect(component.lastSyncResult()).toEqual({
        ok: false,
        operation: 'pull',
        error: 'Pull konnte nicht ausgeführt werden.',
      });
      expect(toastMock.error).toHaveBeenLastCalledWith('Pull konnte nicht ausgeführt werden.');
    });

    it('skips sync ops without a workspace and ignores concurrent ops while busy', async () => {
      mountComponent();
      flushInstances([]);
      await flushMicrotasks();

      await component.runFetch();
      await component.runPull();
      await component.runPush();
      httpMock.expectNone((req) => req.url.includes('/forge/sync/'));

      state.workspaces.set([makeWorkspace()]);
      state.selectedWorkspaceId.set('ws-1');
      fixture?.detectChanges();
      flushWorkspaceContext('ws-1', 'backend');
      await flushMicrotasks();

      const activeFetch = component.runFetch();
      await component.runPull();
      await component.runPush();

      httpMock.expectNone('/api/workspaces/ws-1/forge/sync/pull');
      httpMock.expectNone('/api/workspaces/ws-1/forge/sync/push');

      httpMock
        .expectOne('/api/workspaces/ws-1/forge/sync/fetch')
        .flush(makeSyncResult({ ok: true, operation: 'fetch' }));
      await flushMicrotasks();
      flushWorkspaceContext('ws-1', 'backend');
      await activeFetch;
    });
  });

  describe('computed signals', () => {
    it('computes layerOptions from workspace layers or multi-repo detectedRepos fallback', async () => {
      await mountWithWorkspace(makeWorkspace({ layers: [] }), {
        repos: [
          makeDetectedRepo({ layerId: 'svc-a', layerName: 'Service A', instanceId: 'forge-a' }),
          makeDetectedRepo({
            layerId: 'svc-b',
            layerName: '',
            fullPath: 'org/svc-b',
            repoPath: '/repo/svc-b',
            instanceId: 'forge-b',
          }),
        ],
      });

      expect(component.layerOptions()).toEqual([
        { id: 'svc-a', label: 'Service A' },
        { id: 'svc-b', label: 'svc-b' },
      ]);

      component.selectedLayerId.set('svc-b');
      expect(component.activeLayerLabel()).toBe('svc-b');
      expect(component.activeDetected()?.instanceId).toBe('forge-b');

      component.selectedLayerId.set('missing-layer');
      expect(component.activeLayerLabel()).toBe('');
      expect(component.activeDetected()?.instanceId).toBe('forge-a');

      component.detectedRepos.set([makeDetectedRepo({ layerId: 'only-one' })]);
      expect(component.layerOptions()).toEqual([]);

      state.workspaces.set([
        makeWorkspace({
          layers: [makeLayer({ id: 'solo', name: 'Solo Repo', role: '' })],
        }),
      ]);
      expect(component.layerOptions()).toEqual([{ id: 'solo', label: 'Solo Repo' }]);
    });

    it('computes isGitRepoReady, busySync, and hasConflictOrOp accurately', () => {
      mountComponent();
      httpMock.expectOne('/api/forges').flush({ instances: [] });

      expect(component.isGitRepoReady()).toBe(true);
      expect(component.hasConflictOrOp()).toBe(false);
      expect(component.busySync()).toBe(false);

      component.status.set(makeStatus({ isGitRepo: false }));
      expect(component.isGitRepoReady()).toBe(false);

      component.status.set(makeStatus({ isGitRepo: true, inProgressOp: 'merge' }));
      expect(component.isGitRepoReady()).toBe(true);
      expect(component.hasConflictOrOp()).toBe(true);

      component.status.set(
        makeStatus({
          isGitRepo: true,
          inProgressOp: undefined,
          conflicted: [makeFileChange({ path: 'a.ts', conflicted: true })],
        }),
      );
      expect(component.hasConflictOrOp()).toBe(true);

      component.status.set(makeStatus({ isGitRepo: true, inProgressOp: undefined, conflicted: [] }));
      expect(component.hasConflictOrOp()).toBe(false);

      component.fetching.set(true);
      expect(component.busySync()).toBe(true);
      component.fetching.set(false);
      component.pulling.set(true);
      expect(component.busySync()).toBe(true);
      component.pulling.set(false);
      component.pushing.set(true);
      expect(component.busySync()).toBe(true);
      component.pushing.set(false);
      expect(component.busySync()).toBe(false);
    });
  });
});
