import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type { ZToastOptions } from 'zenit-ui';
import type {
  ForgeBranchesResponse,
  GitSyncResult,
  GitSyncStatus,
  TagResult,
} from '../../core/forge-sync.models';
import type {
  DetectedForgeRepo,
  ForgeBranchInfo,
  ForgeInstance,
} from '../../core/forge.models';
import { GitForgeSyncComponent } from './git-forge-sync.component';

interface MockZToast {
  readonly success: ReturnType<typeof vi.fn<(text: string, optionen?: ZToastOptions) => number>>;
  readonly warning: ReturnType<typeof vi.fn<(text: string, optionen?: ZToastOptions) => number>>;
  readonly error: ReturnType<typeof vi.fn<(text: string, optionen?: ZToastOptions) => number>>;
}

function makeInstance(overrides: Partial<ForgeInstance> = {}): ForgeInstance {
  return {
    id: 'gh-1',
    name: 'GitHub Cloud',
    provider: 'github',
    baseUrl: 'https://github.com',
    hasToken: true,
    isDefault: true,
    ...overrides,
  };
}

function makeDetected(overrides: Partial<DetectedForgeRepo> = {}): DetectedForgeRepo {
  return {
    repoPath: '/srv/zenit-ops',
    detected: true,
    provider: 'github',
    instanceId: 'gh-1',
    instanceName: 'GitHub Cloud',
    baseUrl: 'https://github.com',
    owner: 'Zenit-Hosting-de',
    repo: 'zenit-ops',
    fullPath: 'Zenit-Hosting-de/zenit-ops',
    remoteUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops.git',
    webUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops',
    hasAuth: true,
    ...overrides,
  };
}

function makeSyncStatus(overrides: Partial<GitSyncStatus> = {}): GitSyncStatus {
  return {
    repoPath: '/srv/zenit-ops',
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
    instanceId: 'gh-1',
    instanceName: 'GitHub Cloud',
    baseUrl: 'https://github.com',
    fullPath: 'Zenit-Hosting-de/zenit-ops',
    webUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops',
    hasToken: true,
    authMode: 'pat-https',
    localBranches: ['main', 'develop'],
    localTags: ['v1.0.0', 'v1.1.0'],
    latestTag: 'v1.1.0',
    ...overrides,
  };
}

function makeBranchInfo(overrides: Partial<ForgeBranchInfo> = {}): ForgeBranchInfo {
  return {
    name: 'main',
    protected: true,
    default: true,
    commitSha: 'abc1234567890',
    ...overrides,
  };
}

function makeBranchesResponse(
  overrides: Partial<ForgeBranchesResponse> = {},
): ForgeBranchesResponse {
  return {
    localBranches: ['main', 'develop'],
    remoteBranches: [
      makeBranchInfo({ name: 'main', default: true, protected: true, commitSha: 'abc1234567890' }),
      makeBranchInfo({
        name: 'feature/login',
        default: false,
        protected: false,
        commitSha: 'def9876543210',
      }),
    ],
    currentBranch: 'main',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('GitForgeSyncComponent', () => {
  let fixture: ComponentFixture<GitForgeSyncComponent>;
  let component: GitForgeSyncComponent;
  let httpMock: HttpTestingController;
  let toastMock: MockZToast;

  const getRoot = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    getRoot().querySelector<T>(selector);

  const getAll = <T extends HTMLElement>(selector: string): T[] =>
    Array.from(getRoot().querySelectorAll<T>(selector));

  const buildQuery = (layerId: string, instanceId: string, includeLimit: boolean): string => {
    const params = new URLSearchParams();
    if (layerId) params.set('layerId', layerId);
    if (instanceId) params.set('instanceId', instanceId);
    if (includeLimit) params.set('limit', '100');
    const serialized = params.toString();
    return serialized ? `?${serialized}` : '';
  };

  const expectAndFlushInitialLoad = async (
    opts: {
      workspaceId?: string;
      layerId?: string;
      instanceId?: string;
      status?: GitSyncStatus;
      branches?: ForgeBranchesResponse;
    } = {},
  ): Promise<void> => {
    const wsId = opts.workspaceId ?? 'ws-1';
    const lid = opts.layerId ?? '';
    const instId = opts.instanceId ?? '';

    const statusReq = httpMock.expectOne(
      `/api/workspaces/${encodeURIComponent(wsId)}/forge/sync/status${buildQuery(lid, instId, false)}`,
    );
    expect(statusReq.request.method).toBe('GET');
    statusReq.flush(opts.status ?? makeSyncStatus());

    const branchesReq = httpMock.expectOne(
      `/api/workspaces/${encodeURIComponent(wsId)}/forge/branches${buildQuery(lid, instId, true)}`,
    );
    expect(branchesReq.request.method).toBe('GET');
    branchesReq.flush(opts.branches ?? makeBranchesResponse());

    await flushMicrotasks();
    fixture.detectChanges();
  };

  const mountReady = async (
    opts: {
      workspaceId?: string;
      layerId?: string;
      instances?: ForgeInstance[];
      detected?: DetectedForgeRepo | null;
      status?: GitSyncStatus;
      branches?: ForgeBranchesResponse;
    } = {},
  ): Promise<void> => {
    const wsId = opts.workspaceId ?? 'ws-1';
    const lid = opts.layerId ?? '';
    fixture.componentRef.setInput('workspaceId', wsId);
    if (opts.layerId !== undefined) {
      fixture.componentRef.setInput('layerId', lid);
    }
    if (opts.instances !== undefined) {
      fixture.componentRef.setInput('instances', opts.instances);
    }
    if (opts.detected !== undefined) {
      fixture.componentRef.setInput('detected', opts.detected);
    }
    fixture.detectChanges();

    if (wsId) {
      await expectAndFlushInitialLoad({
        workspaceId: wsId,
        layerId: lid,
        status: opts.status,
        branches: opts.branches,
      });
    }
  };

  beforeEach(async () => {
    toastMock = {
      success: vi.fn<(text: string, optionen?: ZToastOptions) => number>(() => 1),
      warning: vi.fn<(text: string, optionen?: ZToastOptions) => number>(() => 1),
      error: vi.fn<(text: string, optionen?: ZToastOptions) => number>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [GitForgeSyncComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    fixture = TestBed.createComponent(GitForgeSyncComponent);
    component = fixture.componentInstance;
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
    vi.restoreAllMocks();
    fixture.destroy();
    TestBed.resetTestingModule();
  });

  describe('loading sync status and context reactivity', () => {
    it('renders empty state without HTTP requests when workspaceId is empty', () => {
      fixture.componentRef.setInput('workspaceId', '');
      fixture.detectChanges();

      expect(component.syncStatus()).toBeNull();
      expect(component.branchesResponse()).toBeNull();
      expect(getEl('app-forge-sync-status-panel z-empty-state')?.textContent).toContain(
        'Kein Workspace ausgewählt',
      );
      expect(getEl('app-forge-sync-operations-panel')).toBeNull();
      expect(getEl('app-forge-sync-branches-panel')).toBeNull();
      expect(getEl('app-forge-sync-tags-panel')).toBeNull();
      httpMock.expectNone((req) => req.url.includes('/forge/'));
    });

    it('loads sync status and branches automatically and renders status metadata', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.componentRef.setInput('layerId', 'backend');
      fixture.componentRef.setInput('instances', [makeInstance()]);
      fixture.detectChanges();

      expect(component.loadingStatus()).toBe(true);
      expect(component.loadingBranches()).toBe(true);

      await expectAndFlushInitialLoad({
        workspaceId: 'ws-1',
        layerId: 'backend',
        status: makeSyncStatus({
          ahead: 2,
          behind: 1,
          clean: false,
          dirtyCount: 3,
          latestTag: 'v1.4.0',
          localTags: ['v1.3.0', 'v1.4.0'],
        }),
      });

      expect(component.loadingStatus()).toBe(false);
      expect(component.loadingBranches()).toBe(false);
      expect(component.isGitRepoReady()).toBe(true);
      expect(component.activeBranchName()).toBe('main');
      expect(component.effectiveProviderLabel()).toBe('GitHub');
      expect(component.effectiveFullPath()).toBe('Zenit-Hosting-de/zenit-ops');
      expect(component.commitMessageHint()).toContain('3 lokale Änderung(en) erkannt');
      expect(getEl('app-forge-sync-status-panel')?.textContent).toContain('Branch: main');
      expect(getEl('app-forge-sync-status-panel')?.textContent).toContain('3 geändert');
      expect(getEl('app-forge-sync-status-panel')?.textContent).toContain('Tag: v1.4.0');
      expect(getEl('app-forge-sync-operations-panel')).not.toBeNull();
      expect(getEl('app-forge-sync-branches-panel')).not.toBeNull();
      expect(getEl('app-forge-sync-tags-panel')).not.toBeNull();
    });

    it('falls back to detected repo metadata when status omits provider and fullPath', async () => {
      await mountReady({
        detected: makeDetected({ provider: 'gitlab', fullPath: 'zenit/platform' }),
        status: makeSyncStatus({ provider: undefined, fullPath: undefined, dirtyCount: 0 }),
      });

      expect(component.effectiveProviderLabel()).toBe('GitLab');
      expect(component.effectiveFullPath()).toBe('zenit/platform');
      expect(component.commitMessageHint()).toBe(
        'Leer lassen, um nur bereits erstellte Commits zu pushen.',
      );
    });

    it('renders danger alert when loading sync status fails and warning alert when branches fail', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      const statusReq = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/status');
      statusReq.flush(
        { error: 'Git-Daemon nicht erreichbar' },
        { status: 500, statusText: 'Server Error' },
      );

      const branchesReq = httpMock.expectOne('/api/workspaces/ws-1/forge/branches?limit=100');
      branchesReq.flush(
        { error: 'API-Ratelimit erreicht' },
        { status: 429, statusText: 'Too Many Requests' },
      );

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loadingStatus()).toBe(false);
      expect(component.loadingBranches()).toBe(false);
      expect(component.statusError()).toBe('Git-Daemon nicht erreichbar');
      expect(component.branchesError()).toBe('API-Ratelimit erreicht');
      expect(component.branchesResponse()).toBeNull();

      const statusAlert = getEl('app-forge-sync-status-panel z-alert');
      expect(statusAlert?.classList.contains('z-alert--danger')).toBe(true);
      expect(statusAlert?.textContent).toContain('Sync-Status konnte nicht geladen werden');
      expect(statusAlert?.textContent).toContain('Git-Daemon nicht erreichbar');

      const branchesAlert = getEl('app-forge-sync-branches-panel z-alert');
      expect(branchesAlert?.classList.contains('z-alert--warning')).toBe(true);
      expect(branchesAlert?.textContent).toContain('Remote-Branches eingeschränkt');
      expect(branchesAlert?.textContent).toContain('API-Ratelimit erreicht');
    });

    it('reloads with instance override, resets invalid override, and clears results on context change', async () => {
      await mountReady({
        instances: [makeInstance({ id: 'gh-1' })],
      });

      component.onInstanceOverrideChange('gh-1');
      fixture.detectChanges();
      await expectAndFlushInitialLoad({ instanceId: 'gh-1' });

      component.lastResult.set({ ok: true, operation: 'fetch', output: 'up to date' });
      component.lastTagResult.set({
        ok: true,
        tagName: 'v1.2.0',
        annotated: true,
        pushed: true,
      });

      fixture.componentRef.setInput('instances', [
        makeInstance({ id: 'gl-2', provider: 'gitlab', baseUrl: 'https://gitlab.example' }),
      ]);
      fixture.detectChanges();
      expect(component.selectedInstanceId()).toBe('');
      await expectAndFlushInitialLoad({ instanceId: '' });

      fixture.componentRef.setInput('layerId', 'frontend');
      fixture.detectChanges();
      expect(component.lastResult()).toBeNull();
      expect(component.lastTagResult()).toBeNull();
      await expectAndFlushInitialLoad({ layerId: 'frontend' });
    });
  });

  describe('non-git warning alert', () => {
    it('renders warning alert with server error message and hides sync panels when isGitRepo is false', async () => {
      await mountReady({
        status: makeSyncStatus({
          isGitRepo: false,
          error: 'Im Verzeichnis fehlt ein .git-Ordner.',
          localBranches: [],
          localTags: [],
        }),
      });

      expect(component.isGitRepoReady()).toBe(false);
      const warningAlert = getEl('app-forge-sync-status-panel z-alert');
      expect(warningAlert?.classList.contains('z-alert--warning')).toBe(true);
      expect(warningAlert?.getAttribute('role')).toBe('status');
      expect(warningAlert?.textContent).toContain('Kein Git-Repository erkannt');
      expect(warningAlert?.textContent).toContain('Im Verzeichnis fehlt ein .git-Ordner.');

      expect(getEl('app-forge-sync-operations-panel')).toBeNull();
      expect(getEl('app-forge-sync-branches-panel')).toBeNull();
      expect(getEl('app-forge-sync-tags-panel')).toBeNull();
    });

    it('uses fallback warning text when non-git status has no explicit error message', async () => {
      await mountReady({
        status: makeSyncStatus({ isGitRepo: false, error: undefined }),
      });

      const warningAlert = getEl('app-forge-sync-status-panel z-alert');
      expect(warningAlert?.classList.contains('z-alert--warning')).toBe(true);
      expect(warningAlert?.textContent).toContain(
        'Der ausgewählte Workspace-Pfad ist kein initialisiertes Git-Repository.',
      );
    });
  });

  describe('fetch, pull, and commit/push flows', () => {
    it('executes fetch with configured options, shows output, refreshes status and branches, and clears output', async () => {
      await mountReady({ layerId: 'api', instances: [makeInstance({ id: 'gh-1' })] });
      component.onInstanceOverrideChange('gh-1');
      fixture.detectChanges();
      await expectAndFlushInitialLoad({ layerId: 'api', instanceId: 'gh-1' });

      component.fetchPrune.set(false);
      component.useTokenHttps.set(true);

      const fetchPromise = component.runFetch();
      expect(component.fetching()).toBe(true);
      expect(component.busySync()).toBe(true);

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/fetch');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        layerId: 'api',
        instanceId: 'gh-1',
        prune: false,
        tags: true,
        useTokenHttps: true,
      });

      const result: GitSyncResult = {
        ok: true,
        operation: 'fetch',
        authUsed: 'pat-https-override',
        output: 'From origin\n * [new tag] v1.2.0 -> v1.2.0',
      };
      req.flush(result);

      await flushMicrotasks();
      await expectAndFlushInitialLoad({ layerId: 'api', instanceId: 'gh-1' });
      await fetchPromise;
      fixture.detectChanges();

      expect(component.fetching()).toBe(false);
      expect(component.lastResult()).toEqual(result);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Fetch (inkl. Tags) erfolgreich abgeschlossen.',
      );
      expect(getEl('app-forge-sync-operations-panel .sync-output-box')?.textContent).toContain(
        'From origin',
      );
      expect(getEl('app-forge-sync-operations-panel z-alert')).toBeNull();

      const closeBtn = getEl<HTMLButtonElement>('button[aria-label="Schließen: Git-Ausgabe"]');
      expect(closeBtn).not.toBeNull();
      closeBtn?.click();
      fixture.detectChanges();
      expect(component.lastResult()).toBeNull();
      expect(getEl('app-forge-sync-operations-panel .sync-output-box')).toBeNull();
    });

    it('renders danger alert and error toast when fetch returns ok false', async () => {
      await mountReady();

      const fetchPromise = component.runFetch();
      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/fetch');
      req.flush({
        ok: false,
        operation: 'fetch',
        error: 'Authentifizierung fehlgeschlagen',
      } satisfies GitSyncResult);

      await flushMicrotasks();
      await expectAndFlushInitialLoad();
      await fetchPromise;
      fixture.detectChanges();

      expect(toastMock.error).toHaveBeenCalledWith('Authentifizierung fehlgeschlagen');
      const alert = getEl('app-forge-sync-operations-panel z-alert');
      expect(alert?.classList.contains('z-alert--danger')).toBe(true);
      expect(alert?.textContent).toContain('Git-Operation fehlgeschlagen');
      expect(alert?.textContent).toContain('Authentifizierung fehlgeschlagen');
    });

    it('handles pull success, HTTP error alert, and guards concurrent sync operations', async () => {
      await mountReady();
      component.pullRebase.set(true);
      component.pullAutostash.set(true);

      const pullPromise = component.runPull();
      expect(component.pulling()).toBe(true);
      await component.runFetch();
      await component.runPush();

      const pullReq = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/pull');
      expect(pullReq.request.method).toBe('POST');
      expect(pullReq.request.body).toEqual({
        layerId: undefined,
        instanceId: undefined,
        rebase: true,
        autostash: true,
        useTokenHttps: false,
      });
      pullReq.flush({ ok: true, operation: 'pull', output: 'Already up to date.' });

      await flushMicrotasks();
      await expectAndFlushInitialLoad();
      await pullPromise;
      fixture.detectChanges();

      expect(toastMock.success).toHaveBeenCalledWith('Pull erfolgreich abgeschlossen.');

      const failedPullPromise = component.runPull();
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/pull');
      failReq.flush(
        { error: 'Merge-Konflikt erkannt' },
        { status: 409, statusText: 'Conflict' },
      );

      await failedPullPromise;
      fixture.detectChanges();

      expect(component.pulling()).toBe(false);
      expect(component.lastResult()).toEqual({
        ok: false,
        operation: 'pull',
        error: 'Merge-Konflikt erkannt',
      });
      expect(toastMock.error).toHaveBeenCalledWith('Merge-Konflikt erkannt');
      const alert = getEl('app-forge-sync-operations-panel z-alert');
      expect(alert?.classList.contains('z-alert--danger')).toBe(true);
      expect(alert?.textContent).toContain('Merge-Konflikt erkannt');
    });

    it('commits and pushes with trimmed message, clears message on success, and keeps message on error', async () => {
      await mountReady();
      component.commitMessage.set('  feat: update pipeline  ');
      component.pushSetUpstream.set(true);
      component.pushTags.set(true);
      component.pushForceWithLease.set(true);

      const pushPromise = component.runPush();
      expect(component.pushing()).toBe(true);

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/push');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        layerId: undefined,
        instanceId: undefined,
        commitMessage: 'feat: update pipeline',
        setUpstream: true,
        pushTags: true,
        forceWithLease: true,
        useTokenHttps: false,
      });
      req.flush({
        ok: true,
        operation: 'push',
        branch: 'main',
        commitSha: '1234567890abcdef',
        output: 'main -> main',
      } satisfies GitSyncResult);

      await flushMicrotasks();
      await expectAndFlushInitialLoad();
      await pushPromise;
      fixture.detectChanges();

      expect(component.commitMessage()).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith('Push erfolgreich abgeschlossen.');

      component.commitMessage.set('chore: retry push');
      const failPushPromise = component.runPush();
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/push');
      expect(failReq.request.body).toEqual({
        layerId: undefined,
        instanceId: undefined,
        commitMessage: 'chore: retry push',
        setUpstream: true,
        pushTags: true,
        forceWithLease: true,
        useTokenHttps: false,
      });
      failReq.flush(
        { error: 'Remote hat Push abgelehnt' },
        { status: 400, statusText: 'Bad Request' },
      );

      await failPushPromise;
      fixture.detectChanges();

      expect(component.pushing()).toBe(false);
      expect(component.commitMessage()).toBe('chore: retry push');
      expect(toastMock.error).toHaveBeenCalledWith('Remote hat Push abgelehnt');
      const alert = getEl('app-forge-sync-operations-panel z-alert');
      expect(alert?.classList.contains('z-alert--danger')).toBe(true);
      expect(alert?.textContent).toContain('Remote hat Push abgelehnt');
    });

    it('sends undefined commitMessage when message contains only whitespace', async () => {
      await mountReady();
      component.commitMessage.set('   ');

      const pushPromise = component.runPush();
      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/push');
      expect(req.request.body).toEqual({
        layerId: undefined,
        instanceId: undefined,
        commitMessage: undefined,
        setUpstream: false,
        pushTags: false,
        forceWithLease: false,
        useTokenHttps: false,
      });
      req.flush({ ok: true, operation: 'push' } satisfies GitSyncResult);

      await flushMicrotasks();
      await expectAndFlushInitialLoad();
      await pushPromise;
    });
  });

  describe('branch switch and create flows', () => {
    it('renders branch rows with active branch disabled and switches via button click', async () => {
      await mountReady({ layerId: 'web' });

      const rows = getAll('app-forge-sync-branches-panel tbody tr');
      expect(rows).toHaveLength(3);

      const activeBtn = getEl<HTMLButtonElement>('button[aria-label="Aktiv: Branch main"]');
      expect(activeBtn?.disabled).toBe(true);

      const switchBtn = getEl<HTMLButtonElement>(
        'button[aria-label="Wechseln zu Branch feature/login"]',
      );
      expect(switchBtn?.disabled).toBe(false);
      switchBtn?.click();

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/branches/switch');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        layerId: 'web',
        branch: 'feature/login',
        create: false,
      });
      req.flush({
        ok: true,
        operation: 'switch_branch',
        branch: 'feature/login',
        output: "Switched to branch 'feature/login'",
      } satisfies GitSyncResult);

      await flushMicrotasks();
      await expectAndFlushInitialLoad({
        layerId: 'web',
        status: makeSyncStatus({ branch: 'feature/login' }),
        branches: makeBranchesResponse({ currentBranch: 'feature/login' }),
      });

      expect(component.switchingBranch()).toBe('');
      expect(component.activeBranchName()).toBe('feature/login');
      expect(toastMock.success).toHaveBeenCalledWith('Auf Branch „feature/login“ gewechselt.');
    });

    it('handles branch switch API failure and HTTP error alerts', async () => {
      await mountReady();

      const switchFailPromise = component.switchToBranch('  develop  ');
      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/branches/switch');
      expect(req.request.body).toEqual({
        layerId: undefined,
        branch: 'develop',
        create: false,
      });
      req.flush({
        ok: false,
        operation: 'switch_branch',
        branch: 'develop',
        error: 'Lokale Änderungen würden überschrieben',
      } satisfies GitSyncResult);

      await flushMicrotasks();
      await expectAndFlushInitialLoad();
      await switchFailPromise;
      fixture.detectChanges();

      expect(toastMock.error).toHaveBeenCalledWith('Lokale Änderungen würden überschrieben');
      expect(getEl('app-forge-sync-operations-panel z-alert')?.textContent).toContain(
        'Lokale Änderungen würden überschrieben',
      );

      const switchErrPromise = component.switchToBranch('release/next');
      const errReq = httpMock.expectOne('/api/workspaces/ws-1/forge/branches/switch');
      errReq.flush({}, { status: 500, statusText: 'Server Error' });

      await switchErrPromise;
      fixture.detectChanges();

      expect(component.switchingBranch()).toBe('');
      expect(component.lastResult()?.operation).toBe('switch_branch');
      expect(component.lastResult()?.branch).toBe('release/next');
      expect(toastMock.error).toHaveBeenCalled();
    });

    it('warns on blank branch name and creates and switches a new branch with startPoint', async () => {
      await mountReady();

      component.newBranchName.set('   ');
      expect(component.canCreateBranch()).toBe(false);
      await component.createAndSwitchBranch();
      expect(toastMock.warning).toHaveBeenCalledWith(
        'Bitte einen gültigen Branch-Namen angeben.',
      );
      httpMock.expectNone('/api/workspaces/ws-1/forge/branches/switch');

      component.newBranchName.set('  feature/sync-tests  ');
      component.startPoint.set('  main  ');
      expect(component.canCreateBranch()).toBe(true);

      const createPromise = component.createAndSwitchBranch();
      expect(component.creatingBranch()).toBe(true);

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/branches/switch');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        layerId: undefined,
        branch: 'feature/sync-tests',
        create: true,
        startPoint: 'main',
      });
      req.flush({
        ok: true,
        operation: 'switch_branch',
        branch: 'feature/sync-tests',
        output: "Switched to a new branch 'feature/sync-tests'",
      } satisfies GitSyncResult);

      await flushMicrotasks();
      await expectAndFlushInitialLoad();
      await createPromise;

      expect(component.creatingBranch()).toBe(false);
      expect(component.newBranchName()).toBe('');
      expect(component.startPoint()).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith(
        'Branch „feature/sync-tests“ erstellt und ausgecheckt.',
      );
    });

    it('keeps form inputs and shows error alert when branch creation fails', async () => {
      await mountReady();
      component.newBranchName.set('feature/duplicate');
      component.startPoint.set('develop');

      const createPromise = component.createAndSwitchBranch();
      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/branches/switch');
      req.flush(
        { error: 'Branch existiert bereits' },
        { status: 409, statusText: 'Conflict' },
      );

      await createPromise;
      fixture.detectChanges();

      expect(component.creatingBranch()).toBe(false);
      expect(component.newBranchName()).toBe('feature/duplicate');
      expect(component.startPoint()).toBe('develop');
      expect(toastMock.error).toHaveBeenCalledWith('Branch existiert bereits');
      expect(getEl('app-forge-sync-operations-panel z-alert')?.textContent).toContain(
        'Branch existiert bereits',
      );
    });
  });

  describe('tag creation flows', () => {
    it('warns when tagName is blank and does not issue a request', async () => {
      await mountReady();
      component.tagName.set('   ');
      expect(component.canCreateTag()).toBe(false);

      await component.runCreateTag();

      expect(toastMock.warning).toHaveBeenCalledWith('Bitte einen Tag-Namen angeben.');
      httpMock.expectNone('/api/workspaces/ws-1/forge/tags');
    });

    it('creates and pushes an annotated tag, clears inputs, reloads status only, and closes tag result', async () => {
      await mountReady({ layerId: 'backend', instances: [makeInstance({ id: 'gh-1' })] });
      component.onInstanceOverrideChange('gh-1');
      fixture.detectChanges();
      await expectAndFlushInitialLoad({ layerId: 'backend', instanceId: 'gh-1' });

      component.tagName.set('  v1.2.0  ');
      component.tagMessage.set('  Release 1.2.0  ');
      component.tagAnnotated.set(true);
      component.tagPush.set(true);
      component.useTokenHttps.set(true);
      expect(component.canCreateTag()).toBe(true);

      const tagPromise = component.runCreateTag();
      expect(component.creatingTag()).toBe(true);

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/tags');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        layerId: 'backend',
        instanceId: 'gh-1',
        tagName: 'v1.2.0',
        message: 'Release 1.2.0',
        annotated: true,
        push: true,
        useTokenHttps: true,
      });

      const result: TagResult = {
        ok: true,
        tagName: 'v1.2.0',
        annotated: true,
        pushed: true,
        authUsed: 'pat-https-override',
        commitSha: 'fedcba9876543210',
        output: 'To origin\n * [new tag] v1.2.0 -> v1.2.0',
      };
      req.flush(result);

      await flushMicrotasks();
      httpMock.expectNone((pending) => pending.url.includes('/forge/branches'));
      const statusReq = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/sync/status?layerId=backend&instanceId=gh-1',
      );
      statusReq.flush(makeSyncStatus({ localTags: ['v1.1.0', 'v1.2.0'], latestTag: 'v1.2.0' }));

      await tagPromise;
      fixture.detectChanges();

      expect(component.creatingTag()).toBe(false);
      expect(component.tagName()).toBe('');
      expect(component.tagMessage()).toBe('');
      expect(component.lastTagResult()).toEqual(result);
      expect(toastMock.success).toHaveBeenCalledWith('Tag „v1.2.0“ erstellt und gepusht.');
      expect(getEl('app-forge-sync-tags-panel .sync-output-box')?.textContent).toContain(
        'Erstellt & gepusht',
      );

      const closeBtn = getEl<HTMLButtonElement>('button[aria-label="Schließen: Tag-Ergebnis"]');
      expect(closeBtn).not.toBeNull();
      closeBtn?.click();
      fixture.detectChanges();
      expect(component.lastTagResult()).toBeNull();
    });

    it('creates a local lightweight tag without pushing and shows local status toast', async () => {
      await mountReady();
      component.tagName.set('v1.2.0-rc.1');
      component.tagAnnotated.set(false);
      component.tagPush.set(false);

      const tagPromise = component.runCreateTag();
      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/tags');
      expect(req.request.body).toEqual({
        layerId: undefined,
        instanceId: undefined,
        tagName: 'v1.2.0-rc.1',
        message: undefined,
        annotated: false,
        push: false,
        useTokenHttps: false,
      });
      req.flush({
        ok: true,
        tagName: 'v1.2.0-rc.1',
        annotated: false,
        pushed: false,
      } satisfies TagResult);

      await flushMicrotasks();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/sync/status')
        .flush(makeSyncStatus({ localTags: ['v1.2.0-rc.1'], latestTag: 'v1.2.0-rc.1' }));

      await tagPromise;
      fixture.detectChanges();

      expect(toastMock.success).toHaveBeenCalledWith('Tag „v1.2.0-rc.1“ lokal erstellt.');
      expect(getEl('app-forge-sync-tags-panel .sync-output-box')?.textContent).toContain(
        'Lokal erstellt',
      );
    });

    it('preserves tag fields and shows danger alert on ok false response and HTTP error', async () => {
      await mountReady();
      component.tagName.set('v1.2.0');
      component.tagMessage.set('Keep me');

      const failPromise = component.runCreateTag();
      httpMock.expectOne('/api/workspaces/ws-1/forge/tags').flush({
        ok: false,
        tagName: 'v1.2.0',
        annotated: true,
        pushed: false,
        error: 'Tag existiert bereits lokal',
      } satisfies TagResult);

      await flushMicrotasks();
      httpMock.expectOne('/api/workspaces/ws-1/forge/sync/status').flush(makeSyncStatus());
      await failPromise;
      fixture.detectChanges();

      expect(component.tagName()).toBe('v1.2.0');
      expect(component.tagMessage()).toBe('Keep me');
      expect(toastMock.error).toHaveBeenCalledWith('Tag existiert bereits lokal');
      const alert = getEl('app-forge-sync-tags-panel z-alert');
      expect(alert?.classList.contains('z-alert--danger')).toBe(true);
      expect(alert?.textContent).toContain('Tag-Aktion fehlgeschlagen');
      expect(alert?.textContent).toContain('Tag existiert bereits lokal');

      const httpErrPromise = component.runCreateTag();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/tags')
        .flush({ error: 'Push-Token abgelaufen' }, { status: 401, statusText: 'Unauthorized' });

      await httpErrPromise;
      fixture.detectChanges();

      expect(component.creatingTag()).toBe(false);
      expect(component.lastTagResult()).toEqual({
        ok: false,
        tagName: 'v1.2.0',
        annotated: true,
        pushed: false,
        error: 'Push-Token abgelaufen',
      });
      expect(toastMock.error).toHaveBeenCalledWith('Push-Token abgelaufen');
      expect(getEl('app-forge-sync-tags-panel z-alert')?.textContent).toContain(
        'Push-Token abgelaufen',
      );
    });
  });
});
