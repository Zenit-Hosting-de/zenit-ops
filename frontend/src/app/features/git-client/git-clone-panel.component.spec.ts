import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type {
  ForgeCloneResult,
  ForgeInstance,
  ForgeRemoteRepo,
} from '../../core/forge.models';
import type {
  AdvancedCloneRequest,
  CloneAdvancedResponse,
  InitRepoRequest,
  InitRepoResult,
} from '../../core/git-client.models';
import type { DirEntry, FSBrowseResult, Workspace } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { GitClonePanelComponent } from './git-clone-panel.component';

interface MockToast {
  readonly info: ReturnType<typeof vi.fn<ZToast['info']>>;
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

interface MockWorkstationState {
  readonly refreshWorkspaces: ReturnType<typeof vi.fn<() => Promise<void>>>;
  readonly selectWorkspace: ReturnType<typeof vi.fn<(id: string, syncUrl?: boolean) => void>>;
}

function makeInstance(overrides: Partial<ForgeInstance> = {}): ForgeInstance {
  return {
    id: 'forge-1',
    name: 'GitHub Cloud',
    provider: 'github',
    baseUrl: 'https://github.com',
    hasToken: true,
    isDefault: false,
    ...overrides,
  };
}

function makeRemoteRepo(overrides: Partial<ForgeRemoteRepo> = {}): ForgeRemoteRepo {
  return {
    id: 'repo-1',
    provider: 'github',
    instanceId: 'forge-1',
    name: 'zenit-ops',
    fullPath: 'Zenit-Hosting-de/zenit-ops',
    description: 'Agent workstation and self-development studio',
    private: false,
    defaultBranch: 'main',
    webUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops',
    cloneUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops.git',
    sshUrl: 'git@github.com:Zenit-Hosting-de/zenit-ops.git',
    stars: 42,
    openIssues: 3,
    ...overrides,
  };
}

function makeDirEntry(overrides: Partial<DirEntry> = {}): DirEntry {
  return {
    name: 'projects',
    path: '/home/dev/projects',
    isGitRepo: false,
    hasHarness: false,
    hasClaudeDir: false,
    techStack: [],
    registered: false,
    ...overrides,
  };
}

function makeBrowseResult(overrides: Partial<FSBrowseResult> = {}): FSBrowseResult {
  const currentPath = overrides.currentPath ?? '/home/dev/projects';
  return {
    currentPath,
    parentPath: '/home/dev',
    current: makeDirEntry({ name: 'projects', path: currentPath }),
    directories: [
      makeDirEntry({ name: 'zenit-ops', path: '/home/dev/projects/zenit-ops', isGitRepo: true }),
      makeDirEntry({ name: 'sandbox', path: '/home/dev/projects/sandbox', isGitRepo: false }),
    ],
    ...overrides,
  };
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-cloned-1';
  return {
    id,
    name: 'zenit-ops',
    path: '/home/dev/projects/zenit-ops',
    group: 'platform',
    defaultProvider: 'claude-code',
    createdAt: '2026-12-27T10:00:00Z',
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

function makeCloneResult(overrides: Partial<ForgeCloneResult> = {}): ForgeCloneResult {
  return {
    repoPath: '/home/dev/projects/zenit-ops',
    fullPath: 'Zenit-Hosting-de/zenit-ops',
    cloneUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops.git',
    branch: 'main',
    message: 'Cloned successfully',
    ...overrides,
  };
}

function makeInitResult(overrides: Partial<InitRepoResult> = {}): InitRepoResult {
  return {
    ok: true,
    repoPath: '/home/dev/projects/new-app',
    branch: 'main',
    workspaceId: 'ws-init-1',
    message: 'Initial commit created',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

function setInputValue(input: HTMLInputElement, value: string): void {
  input.value = value;
  input.dispatchEvent(new Event('input'));
}

function setSelectValue(select: HTMLSelectElement, value: string): void {
  select.value = value;
  select.dispatchEvent(new Event('change'));
}

function toggleCheckbox(input: HTMLInputElement, checked: boolean): void {
  input.checked = checked;
  input.dispatchEvent(new Event('change'));
}

function findButtonByText(root: ParentNode, label: string): HTMLButtonElement {
  const match = Array.from(root.querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
    (btn.textContent ?? '').includes(label),
  );
  if (!match) {
    throw new Error(`Button containing "${label}" not found`);
  }
  return match;
}

describe('GitClonePanelComponent', () => {
  let fixture: ComponentFixture<GitClonePanelComponent>;
  let component: GitClonePanelComponent;
  let httpMock: HttpTestingController;
  let toastMock: MockToast;
  let stateMock: MockWorkstationState;

  const getRoot = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getPanels = (): HTMLElement[] =>
    Array.from(getRoot().querySelectorAll<HTMLElement>('z-panel'));

  const getClonePanel = (): HTMLElement => {
    const panel = getPanels()[0];
    if (!panel) throw new Error('Clone panel not found');
    return panel;
  };

  const getInitPanel = (): HTMLElement => {
    const panel = getPanels()[1];
    if (!panel) throw new Error('Init panel not found');
    return panel;
  };

  const getInput = <T extends HTMLElement>(selector: string): T => {
    const el = getRoot().querySelector<T>(selector);
    if (!el) throw new Error(`Element "${selector}" not found`);
    return el;
  };

  beforeEach(async () => {
    toastMock = {
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 1),
      warning: vi.fn<ZToast['warning']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };

    stateMock = {
      refreshWorkspaces: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
      selectWorkspace: vi.fn<(id: string, syncUrl?: boolean) => void>(),
    };

    await TestBed.configureTestingModule({
      imports: [GitClonePanelComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ZToast, useValue: toastMock },
        { provide: WorkstationStateService, useValue: stateMock },
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(GitClonePanelComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    httpMock.verify();
    vi.restoreAllMocks();
  });

  describe('initial state and Forge instance selection', () => {
    it('renders clone and init panels together with empty-instance info alert', () => {
      fixture.detectChanges();

      expect(component).toBeTruthy();
      expect(getPanels().length).toBe(2);
      expect(component.activeBrowser()).toBeNull();
      expect(component.browserInstanceId()).toBe('');
      expect(component.cloneTargetDir()).toBe('~/projects');
      expect(component.initParentDir()).toBe('~/projects');
      expect(component.initDefaultBranch()).toBe('main');
      expect(component.cloneAddAsWorkspace()).toBe(true);
      expect(component.cloneRecursive()).toBe(false);
      expect(component.cloneUseTokenHttps()).toBe(false);
      expect(component.initCreateReadme()).toBe(true);
      expect(component.initInitialCommit()).toBe(true);
      expect(component.initAddAsWorkspace()).toBe(true);
      expect(component.canClone()).toBe(false);
      expect(component.canInitRepo()).toBe(false);

      const text = getRoot().textContent ?? '';
      expect(text).toContain('0 Forge-Instanzen');
      expect(text).toContain('Keine Git-Forge-Instanz hinterlegt');
      expect(findButtonByText(getClonePanel(), 'Jetzt klonen').disabled).toBe(true);
      expect(findButtonByText(getInitPanel(), 'Repository initialisieren').disabled).toBe(true);
    });

    it('uses singular badge label for one instance and auto-selects it', () => {
      fixture.componentRef.setInput('instances', [makeInstance({ id: 'solo-1' })]);
      fixture.detectChanges();

      expect(component.browserInstanceId()).toBe('solo-1');
      expect(getRoot().textContent).toContain('1 Forge-Instanz');
      expect(getRoot().textContent).not.toContain('1 Forge-Instanzen');
      expect(getRoot().textContent).not.toContain('Keine Git-Forge-Instanz hinterlegt');
    });

    it('prefers the default instance and falls back to the first instance otherwise', () => {
      const first = makeInstance({ id: 'gh-1', name: 'GH Alt', isDefault: false });
      const preferred = makeInstance({
        id: 'gl-1',
        name: 'GitLab Default',
        provider: 'gitlab',
        baseUrl: 'https://gitlab.example.com',
        isDefault: true,
      });

      fixture.componentRef.setInput('instances', [first, preferred]);
      fixture.detectChanges();
      expect(component.browserInstanceId()).toBe('gl-1');
      expect(getRoot().textContent).toContain('2 Forge-Instanzen');

      fixture.componentRef.setInput('instances', [first]);
      fixture.detectChanges();
      expect(component.browserInstanceId()).toBe('gh-1');

      fixture.componentRef.setInput('instances', []);
      fixture.detectChanges();
      expect(component.browserInstanceId()).toBe('');
    });

    it('keeps a valid manually selected instance when the list changes', () => {
      const first = makeInstance({ id: 'gh-1', isDefault: true });
      const second = makeInstance({ id: 'gl-2', name: 'GitLab', provider: 'gitlab' });
      const third = makeInstance({ id: 'gh-3', name: 'GH Enterprise' });

      fixture.componentRef.setInput('instances', [first, second]);
      fixture.detectChanges();
      expect(component.browserInstanceId()).toBe('gh-1');

      component.onBrowserInstanceChange('gl-2');
      fixture.componentRef.setInput('instances', [first, second, third]);
      fixture.detectChanges();

      expect(component.browserInstanceId()).toBe('gl-2');
    });
  });

  describe('repo discovery and error alerts', () => {
    it('warns via toast and skips HTTP when loading repos without a selected instance', async () => {
      fixture.detectChanges();

      await component.loadInstanceRepos();

      expect(toastMock.warning).toHaveBeenCalledWith(
        'Bitte zuerst eine Git-Forge-Instanz auswählen.',
      );
      httpMock.expectNone((req) => req.url.includes('/api/forges/'));
    });

    it('loads remote repositories with trimmed search query and renders table rows', async () => {
      fixture.componentRef.setInput('instances', [makeInstance({ id: 'forge/1' })]);
      fixture.detectChanges();
      await fixture.whenStable();

      setInputValue(getInput<HTMLInputElement>('#git-clone-browser-search'), '  zenit ops  ');
      fixture.detectChanges();

      const loadPromise = component.loadInstanceRepos();
      fixture.detectChanges();

      expect(component.loadingRepos()).toBe(true);

      const req = httpMock.expectOne('/api/forges/forge%2F1/repos?q=zenit+ops&limit=40');
      expect(req.request.method).toBe('GET');

      const longDesc = 'A'.repeat(170);
      req.flush({
        repos: [
          makeRemoteRepo({
            id: 'r-public',
            fullPath: 'org/public-app',
            description: longDesc,
            private: false,
            defaultBranch: '',
            stars: 12,
            webUrl: 'https://github.com/org/public-app',
          }),
          makeRemoteRepo({
            id: 'r-private',
            fullPath: 'org/private-api',
            description: undefined,
            private: true,
            defaultBranch: 'develop',
            stars: 0,
            webUrl: '',
          }),
        ],
      });

      await loadPromise;
      fixture.detectChanges();

      expect(component.loadingRepos()).toBe(false);
      expect(component.reposLoadedOnce()).toBe(true);
      expect(component.reposError()).toBe('');
      expect(component.remoteRepos().length).toBe(2);

      const text = getClonePanel().textContent ?? '';
      expect(text).toContain('2 Treffer');
      expect(text).toContain('org/public-app');
      expect(text).toContain('Öffentlich');
      expect(text).toContain('org/private-api');
      expect(text).toContain('Privat');
      expect(text).toContain('develop');
      expect(text).toContain('main');
      expect(text).toContain(`${'A'.repeat(150)}…`);

      const webLinks = Array.from(getClonePanel().querySelectorAll<HTMLAnchorElement>('a'));
      expect(webLinks.length).toBe(1);
      expect(webLinks[0].getAttribute('href')).toBe('https://github.com/org/public-app');
    });

    it('shows empty state after a successful load returning zero repositories', async () => {
      fixture.componentRef.setInput('instances', [makeInstance({ id: 'forge-1' })]);
      fixture.detectChanges();

      findButtonByText(getClonePanel(), 'Laden').click();
      const req = httpMock.expectOne('/api/forges/forge-1/repos?limit=40');
      expect(req.request.method).toBe('GET');
      req.flush({ repos: [] });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.reposLoadedOnce()).toBe(true);
      expect(component.remoteRepos()).toEqual([]);
      expect(getClonePanel().textContent).toContain('Keine passenden Repositories gefunden');
    });

    it('renders danger alert on repo discovery failure and clears it on instance change', async () => {
      const instA = makeInstance({ id: 'forge-1', name: 'Instance A', isDefault: true });
      const instB = makeInstance({ id: 'forge-2', name: 'Instance B' });
      fixture.componentRef.setInput('instances', [instA, instB]);
      fixture.detectChanges();

      component.remoteRepos.set([makeRemoteRepo()]);
      const loadPromise = component.loadInstanceRepos();
      const req = httpMock.expectOne('/api/forges/forge-1/repos?limit=40');
      req.flush(
        { error: 'API-Rate-Limit erreicht' },
        { status: 429, statusText: 'Too Many Requests' },
      );

      await loadPromise;
      fixture.detectChanges();

      expect(component.remoteRepos()).toEqual([]);
      expect(component.reposError()).toBe('API-Rate-Limit erreicht');

      const alert = getClonePanel().querySelector('z-alert[status="danger"][role="alert"]');
      expect(alert).not.toBeNull();
      expect(alert?.textContent).toContain('API-Rate-Limit erreicht');
      expect(getClonePanel().textContent).not.toContain('Keine passenden Repositories gefunden');

      setSelectValue(getInput<HTMLSelectElement>('#git-clone-browser-instance'), 'forge-2');
      fixture.detectChanges();

      expect(component.browserInstanceId()).toBe('forge-2');
      expect(component.reposError()).toBe('');
      expect(getClonePanel().querySelector('z-alert[status="danger"][role="alert"]')).toBeNull();
    });

    it('populates clone form from selected remote repo with HTTPS, SSH fallback, and resets stale status', () => {
      fixture.componentRef.setInput('instances', [makeInstance({ id: 'forge-9' })]);
      fixture.detectChanges();

      component.cloneError.set('vorheriger Fehler');
      component.lastCloneSuccess.set({ clone: makeCloneResult(), workspaceId: 'ws-old' });

      const repoWithSshOnly = makeRemoteRepo({
        name: 'infra',
        fullPath: 'ops/infra',
        cloneUrl: '',
        sshUrl: 'git@github.com:ops/infra.git',
        instanceId: '',
      });
      component.remoteRepos.set([repoWithSshOnly]);
      fixture.detectChanges();

      findButtonByText(getClonePanel(), 'Auswählen').click();
      fixture.detectChanges();

      expect(component.cloneUrl()).toBe('git@github.com:ops/infra.git');
      expect(component.cloneFolderName()).toBe('infra');
      expect(component.cloneInstanceId()).toBe('forge-9');
      expect(component.cloneError()).toBe('');
      expect(component.lastCloneSuccess()).toBeNull();
      expect(toastMock.info).toHaveBeenCalledWith(
        'Repository „ops/infra“ in das Clone-Formular übernommen.',
      );

      const repoWithHttps = makeRemoteRepo({
        name: 'web',
        fullPath: 'ops/web',
        cloneUrl: 'https://github.com/ops/web.git',
        instanceId: 'forge-explicit',
      });
      component.selectRemoteRepo(repoWithHttps);

      expect(component.cloneUrl()).toBe('https://github.com/ops/web.git');
      expect(component.cloneFolderName()).toBe('web');
      expect(component.cloneInstanceId()).toBe('forge-explicit');
    });
  });

  describe('mode switching and directory browsing', () => {
    it('switches inline folder browser between clone, init, and closed states', async () => {
      fixture.detectChanges();

      expect(component.activeBrowser()).toBeNull();
      expect(getRoot().querySelector('.clone-fs-browser')).toBeNull();

      findButtonByText(getClonePanel(), 'Ordner durchsuchen').click();
      fixture.detectChanges();

      expect(component.activeBrowser()).toBe('clone');
      const cloneRegion = getRoot().querySelector(
        '[aria-label="Visueller Ordner-Browser für Zielverzeichnis"]',
      );
      expect(cloneRegion).not.toBeNull();
      expect(
        getRoot().querySelector('[aria-label="Visueller Ordner-Browser für neues Repository"]'),
      ).toBeNull();

      const cloneBrowseReq = httpMock.expectOne('/api/fs/browse?path=~%2Fprojects');
      cloneBrowseReq.flush(makeBrowseResult({ currentPath: '/home/dev/projects' }));
      await flushMicrotasks();
      fixture.detectChanges();

      // Switch directly from clone browser mode to init browser mode
      component.initParentDir.set('  /srv/repos  ');
      findButtonByText(getInitPanel(), 'Ordner durchsuchen').click();
      fixture.detectChanges();

      expect(component.activeBrowser()).toBe('init');
      expect(
        getRoot().querySelector('[aria-label="Visueller Ordner-Browser für Zielverzeichnis"]'),
      ).toBeNull();
      const initRegion = getRoot().querySelector(
        '[aria-label="Visueller Ordner-Browser für neues Repository"]',
      );
      expect(initRegion).not.toBeNull();

      const initBrowseReq = httpMock.expectOne('/api/fs/browse?path=%2Fsrv%2Frepos');
      initBrowseReq.flush(makeBrowseResult({ currentPath: '/srv/repos', parentPath: '/srv' }));
      await flushMicrotasks();
      fixture.detectChanges();

      // Clicking the same toggle closes it and clears errors
      component.browseError.set('alt');
      findButtonByText(getInitPanel(), 'Ordner durchsuchen').click();
      fixture.detectChanges();

      expect(component.activeBrowser()).toBeNull();
      expect(component.browseError()).toBe('');
      expect(getRoot().querySelector('.clone-fs-browser')).toBeNull();
    });

    it('opens subfolders, navigates up via the .. button, and disables .. without parentPath', async () => {
      fixture.detectChanges();

      const openPromise = component.toggleFolderBrowser('clone');
      fixture.detectChanges();

      const initialReq = httpMock.expectOne('/api/fs/browse?path=~%2Fprojects');
      expect(component.browsing()).toBe(true);
      expect(getClonePanel().textContent).toContain('Lade Verzeichnisinhalt…');

      const upBtnLoading = getClonePanel().querySelector<HTMLButtonElement>(
        'button[aria-label="Übergeordnetes Verzeichnis"]',
      );
      expect(upBtnLoading?.disabled).toBe(true);

      initialReq.flush(
        makeBrowseResult({
          currentPath: '/home/dev/projects',
          parentPath: '/home/dev',
        }),
      );
      await openPromise;
      fixture.detectChanges();

      expect(component.browsing()).toBe(false);
      expect(getClonePanel().textContent).toContain('/home/dev/projects');
      expect(getClonePanel().textContent).toContain('zenit-ops');
      expect(getClonePanel().textContent).toContain('Git');
      expect(getClonePanel().textContent).toContain('sandbox');

      // Open subfolder
      findButtonByText(getClonePanel(), 'sandbox').click();
      const subReq = httpMock.expectOne('/api/fs/browse?path=%2Fhome%2Fdev%2Fprojects%2Fsandbox');
      subReq.flush(
        makeBrowseResult({
          currentPath: '/home/dev/projects/sandbox',
          parentPath: '/home/dev/projects',
          directories: [],
        }),
      );
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getClonePanel().textContent).toContain(
        'Keine Unterordner in diesem Verzeichnis vorhanden.',
      );

      // Navigate up via '..' button
      const upBtn = getClonePanel().querySelector<HTMLButtonElement>(
        'button[aria-label="Übergeordnetes Verzeichnis"]',
      );
      expect(upBtn?.disabled).toBe(false);
      expect(upBtn?.textContent).toContain('..');

      upBtn?.click();
      const parentReq = httpMock.expectOne('/api/fs/browse?path=%2Fhome%2Fdev%2Fprojects');
      parentReq.flush(
        makeBrowseResult({
          currentPath: '/',
          parentPath: '',
          directories: [],
        }),
      );
      await flushMicrotasks();
      fixture.detectChanges();

      const rootUpBtn = getClonePanel().querySelector<HTMLButtonElement>(
        'button[aria-label="Übergeordnetes Verzeichnis"]',
      );
      expect(rootUpBtn?.disabled).toBe(true);

      // Close button hides browser
      findButtonByText(getClonePanel(), 'Schließen').click();
      fixture.detectChanges();
      expect(component.activeBrowser()).toBeNull();
    });

    it('applies selected folder path to cloneTargetDir or initParentDir and closes browser', async () => {
      fixture.detectChanges();

      const cloneOpen = component.toggleFolderBrowser('clone');
      httpMock
        .expectOne('/api/fs/browse?path=~%2Fprojects')
        .flush(makeBrowseResult({ currentPath: '/workspace/clone-base' }));
      await cloneOpen;
      fixture.detectChanges();

      findButtonByText(getClonePanel(), 'Diesen Ordner wählen').click();
      fixture.detectChanges();

      expect(component.cloneTargetDir()).toBe('/workspace/clone-base');
      expect(component.initParentDir()).toBe('~/projects');
      expect(component.activeBrowser()).toBeNull();

      const initOpen = component.toggleFolderBrowser('init');
      httpMock
        .expectOne('/api/fs/browse?path=~%2Fprojects')
        .flush(makeBrowseResult({ currentPath: '/workspace/init-base' }));
      await initOpen;
      fixture.detectChanges();

      findButtonByText(getInitPanel(), 'Diesen Ordner wählen').click();
      fixture.detectChanges();

      expect(component.initParentDir()).toBe('/workspace/init-base');
      expect(component.cloneTargetDir()).toBe('/workspace/clone-base');
      expect(component.activeBrowser()).toBeNull();
    });

    it('does nothing when applying a browsed folder with no currentPath', () => {
      fixture.detectChanges();
      component.activeBrowser.set('clone');
      component.browseResult.set(null);

      component.applyBrowsedFolder();

      expect(component.cloneTargetDir()).toBe('~/projects');
      expect(component.activeBrowser()).toBe('clone');
    });

    it('falls back to home directory on initial browse failure and surfaces original error if fallback fails', async () => {
      fixture.detectChanges();

      // Fallback succeeds
      const firstOpen = component.toggleFolderBrowser('clone');
      httpMock
        .expectOne('/api/fs/browse?path=~%2Fprojects')
        .flush({ error: 'Ordner fehlt' }, { status: 404, statusText: 'Not Found' });
      await flushMicrotasks();

      const homeReq = httpMock.expectOne('/api/fs/browse');
      expect(homeReq.request.method).toBe('GET');
      homeReq.flush(makeBrowseResult({ currentPath: '/home/dev', parentPath: '/home' }));
      await firstOpen;
      fixture.detectChanges();

      expect(component.browseError()).toBe('');
      expect(component.browseResult()?.currentPath).toBe('/home/dev');

      // Fallback also fails -> shows original error
      const secondOpen = component.browsePath('/missing/dir', true);
      httpMock
        .expectOne('/api/fs/browse?path=%2Fmissing%2Fdir')
        .flush({ error: 'Zugriff verweigert' }, { status: 403, statusText: 'Forbidden' });
      await flushMicrotasks();

      httpMock
        .expectOne('/api/fs/browse')
        .flush({ error: 'Home nicht lesbar' }, { status: 500, statusText: 'Server Error' });
      await secondOpen;
      fixture.detectChanges();

      expect(component.browseError()).toBe('Zugriff verweigert');
      expect(component.browsing()).toBe(false);
      const alert = getClonePanel().querySelector('z-alert[status="danger"][role="alert"]');
      expect(alert?.textContent).toContain('Zugriff verweigert');
    });

    it('ignores stale browse responses when a newer browse request finishes first', async () => {
      fixture.detectChanges();
      component.activeBrowser.set('clone');

      const slowReqPromise = component.browsePath('/slow');
      const fastReqPromise = component.browsePath('/fast');

      const slowReq = httpMock.expectOne('/api/fs/browse?path=%2Fslow');
      const fastReq = httpMock.expectOne('/api/fs/browse?path=%2Ffast');

      fastReq.flush(makeBrowseResult({ currentPath: '/fast', parentPath: '/' }));
      await fastReqPromise;
      expect(component.browseResult()?.currentPath).toBe('/fast');
      expect(component.browsing()).toBe(false);

      slowReq.flush(makeBrowseResult({ currentPath: '/slow', parentPath: '/' }));
      await slowReqPromise;
      expect(component.browseResult()?.currentPath).toBe('/fast');
      expect(component.browsing()).toBe(false);
    });
  });

  describe('clone submission, validation, and emitted outputs', () => {
    it('blocks clone submit with warning toast when required fields are blank', async () => {
      fixture.detectChanges();

      await component.submitClone();
      expect(toastMock.warning).toHaveBeenCalledWith(
        'Clone-URL und Zielverzeichnis sind erforderlich.',
      );

      component.cloneUrl.set('https://github.com/org/repo.git');
      component.cloneTargetDir.set('   ');
      await component.submitClone();
      expect(toastMock.warning).toHaveBeenCalledTimes(2);
      httpMock.expectNone('/api/git/clone');
    });

    it('handles onDepthChange for null, numeric, and string inputs', () => {
      fixture.detectChanges();

      component.onDepthChange(5);
      expect(component.cloneDepth()).toBe('5');

      component.onDepthChange(null);
      expect(component.cloneDepth()).toBe('');

      component.onDepthChange('12');
      expect(component.cloneDepth()).toBe('12');
    });

    it('submits trimmed clone payload, updates workspace state, shows success alert, and emits workspace id', async () => {
      fixture.componentRef.setInput('instances', [makeInstance({ id: 'forge-1' })]);
      fixture.detectChanges();
      await fixture.whenStable();

      const emitted: string[] = [];
      component.cloned.subscribe((value) => emitted.push(value));

      setInputValue(
        getInput<HTMLInputElement>('#git-clone-url'),
        '  https://github.com/org/my-repo.git  ',
      );
      setInputValue(getInput<HTMLInputElement>('#git-clone-target-dir'), '  /srv/work  ');
      setInputValue(getInput<HTMLInputElement>('#git-clone-folder-name'), '  custom-dir  ');
      setInputValue(getInput<HTMLInputElement>('#git-clone-branch'), '  release/v2  ');
      setInputValue(getInput<HTMLInputElement>('#git-clone-depth'), '3');
      setSelectValue(getInput<HTMLSelectElement>('#git-clone-instance'), 'forge-1');

      const cloneChecks = Array.from(
        getClonePanel().querySelectorAll<HTMLInputElement>('z-checkbox input[type="checkbox"]'),
      );
      expect(cloneChecks.length).toBe(3);
      expect(cloneChecks[2].checked).toBe(true);
      toggleCheckbox(cloneChecks[0], true);
      toggleCheckbox(cloneChecks[1], true);
      toggleCheckbox(cloneChecks[2], false);
      toggleCheckbox(cloneChecks[2], true);

      fixture.detectChanges();
      expect(component.canClone()).toBe(true);

      findButtonByText(getClonePanel(), 'Jetzt klonen').click();
      fixture.detectChanges();

      expect(component.cloning()).toBe(true);
      expect(component.canClone()).toBe(false);

      const req = httpMock.expectOne('/api/git/clone');
      expect(req.request.method).toBe('POST');
      const expectedBody: AdvancedCloneRequest = {
        instanceId: 'forge-1',
        cloneUrl: 'https://github.com/org/my-repo.git',
        targetDir: '/srv/work',
        folderName: 'custom-dir',
        branch: 'release/v2',
        depth: 3,
        recursive: true,
        useTokenHttps: true,
        addAsWorkspace: true,
        workspaceName: 'custom-dir',
      };
      expect(req.request.body).toEqual(expectedBody);

      const response: CloneAdvancedResponse = {
        clone: makeCloneResult({
          repoPath: '/srv/work/custom-dir',
          branch: 'release/v2',
        }),
        workspace: makeWorkspace({ id: 'ws-new-42' }),
      };
      req.flush(response);

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.cloning()).toBe(false);
      expect(component.cloneError()).toBe('');
      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(stateMock.selectWorkspace).toHaveBeenCalledWith('ws-new-42');
      expect(toastMock.success).toHaveBeenCalledWith(
        'Repository erfolgreich geklont nach /srv/work/custom-dir',
      );
      expect(emitted).toEqual(['ws-new-42']);

      const successAlert = getClonePanel().querySelector('z-alert[status="success"]');
      expect(successAlert).not.toBeNull();
      expect(successAlert?.textContent).toContain('/srv/work/custom-dir');
      expect(successAlert?.textContent).toContain('release/v2');
      expect(successAlert?.textContent).toContain('Als Workspace geöffnet.');
    });

    it('omits optional fields and invalid depth, and emits repoPath when no workspace is returned', async () => {
      fixture.detectChanges();

      const emitted: string[] = [];
      component.cloned.subscribe((value) => emitted.push(value));

      component.cloneUrl.set('https://github.com/org/solo.git');
      component.cloneDepth.set('0');
      component.cloneAddAsWorkspace.set(false);
      fixture.detectChanges();

      const submitPromise = component.submitClone();
      const req = httpMock.expectOne('/api/git/clone');
      expect(req.request.body).toEqual({
        instanceId: undefined,
        cloneUrl: 'https://github.com/org/solo.git',
        targetDir: '~/projects',
        folderName: undefined,
        branch: undefined,
        depth: undefined,
        recursive: false,
        useTokenHttps: false,
        addAsWorkspace: false,
        workspaceName: undefined,
      } satisfies AdvancedCloneRequest);

      req.flush({
        clone: makeCloneResult({ repoPath: '/home/dev/projects/solo', branch: '' }),
      } satisfies CloneAdvancedResponse);

      await submitPromise;
      fixture.detectChanges();

      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(stateMock.selectWorkspace).not.toHaveBeenCalled();
      expect(emitted).toEqual(['/home/dev/projects/solo']);
      expect(getClonePanel().textContent).not.toContain('Als Workspace geöffnet.');
    });

    it('surfaces clone HTTP error alert and toast without emitting cloned output', async () => {
      fixture.detectChanges();

      const emitted: string[] = [];
      component.cloned.subscribe((value) => emitted.push(value));

      component.cloneUrl.set('https://github.com/org/broken.git');
      fixture.detectChanges();

      const submitPromise = component.submitClone();
      const req = httpMock.expectOne('/api/git/clone');
      req.flush(
        { error: 'Zielordner existiert bereits' },
        { status: 409, statusText: 'Conflict' },
      );

      await submitPromise;
      fixture.detectChanges();

      expect(component.cloning()).toBe(false);
      expect(component.lastCloneSuccess()).toBeNull();
      expect(component.cloneError()).toBe('Zielordner existiert bereits');
      expect(toastMock.error).toHaveBeenCalledWith('Zielordner existiert bereits');
      expect(stateMock.refreshWorkspaces).not.toHaveBeenCalled();
      expect(emitted).toEqual([]);

      const alert = getClonePanel().querySelector('z-alert[status="danger"][role="alert"]');
      expect(alert?.textContent).toContain('Zielordner existiert bereits');
    });
  });

  describe('init repository submission, validation, and emitted outputs', () => {
    it('blocks init submit with warning toast when required fields are blank', async () => {
      fixture.detectChanges();

      await component.submitInitRepo();
      expect(toastMock.warning).toHaveBeenCalledWith(
        'Übergeordnetes Verzeichnis und Ordnername sind erforderlich.',
      );

      component.initParentDir.set('   ');
      component.initFolderName.set('my-repo');
      await component.submitInitRepo();
      expect(toastMock.warning).toHaveBeenCalledTimes(2);
      httpMock.expectNone('/api/git/init');
    });

    it('submits trimmed init request, resets folder and remote fields, shows success alert, and emits workspaceId', async () => {
      fixture.detectChanges();
      await fixture.whenStable();

      const emitted: string[] = [];
      component.cloned.subscribe((value) => emitted.push(value));

      setInputValue(getInput<HTMLInputElement>('#git-init-parent-dir'), '  /srv/apps  ');
      setInputValue(getInput<HTMLInputElement>('#git-init-folder-name'), '  new-service  ');
      setInputValue(getInput<HTMLInputElement>('#git-init-branch'), '   ');
      setSelectValue(getInput<HTMLSelectElement>('#git-init-gitignore'), 'go');
      setInputValue(
        getInput<HTMLInputElement>('#git-init-remote'),
        '  https://github.com/org/new-service.git  ',
      );

      const initChecks = Array.from(
        getInitPanel().querySelectorAll<HTMLInputElement>('z-checkbox input[type="checkbox"]'),
      );
      expect(initChecks.length).toBe(3);
      toggleCheckbox(initChecks[0], false);
      toggleCheckbox(initChecks[1], true);
      toggleCheckbox(initChecks[2], true);

      fixture.detectChanges();
      expect(component.canInitRepo()).toBe(true);

      findButtonByText(getInitPanel(), 'Repository initialisieren').click();
      fixture.detectChanges();

      expect(component.initializing()).toBe(true);
      expect(component.canInitRepo()).toBe(false);

      const req = httpMock.expectOne('/api/git/init');
      expect(req.request.method).toBe('POST');
      const expectedBody: InitRepoRequest = {
        parentDir: '/srv/apps',
        folderName: 'new-service',
        defaultBranch: 'main',
        createReadme: false,
        gitignoreKind: 'go',
        initialCommit: true,
        remoteUrl: 'https://github.com/org/new-service.git',
        addAsWorkspace: true,
      };
      expect(req.request.body).toEqual(expectedBody);

      req.flush(
        makeInitResult({
          ok: true,
          repoPath: '/srv/apps/new-service',
          branch: 'main',
          workspaceId: 'ws-init-77',
          message: 'Repository bereit',
        }),
      );

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.initializing()).toBe(false);
      expect(component.initError()).toBe('');
      expect(component.initFolderName()).toBe('');
      expect(component.initRemoteUrl()).toBe('');
      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(stateMock.selectWorkspace).toHaveBeenCalledWith('ws-init-77');
      expect(toastMock.success).toHaveBeenCalledWith(
        'Git-Repository erstellt: /srv/apps/new-service',
      );
      expect(emitted).toEqual(['ws-init-77']);

      const successAlert = getInitPanel().querySelector('z-alert[status="success"]');
      expect(successAlert).not.toBeNull();
      expect(successAlert?.textContent).toContain('/srv/apps/new-service');
      expect(successAlert?.textContent).toContain('Repository bereit');
    });

    it('emits repoPath on init success when no workspaceId is returned', async () => {
      fixture.detectChanges();

      const emitted: string[] = [];
      component.cloned.subscribe((value) => emitted.push(value));

      component.initFolderName.set('local-only');
      component.initAddAsWorkspace.set(false);
      fixture.detectChanges();

      const submitPromise = component.submitInitRepo();
      const req = httpMock.expectOne('/api/git/init');
      req.flush(
        makeInitResult({
          ok: true,
          repoPath: '/home/dev/projects/local-only',
          workspaceId: undefined,
        }),
      );

      await submitPromise;
      fixture.detectChanges();

      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(stateMock.selectWorkspace).not.toHaveBeenCalled();
      expect(emitted).toEqual(['/home/dev/projects/local-only']);
    });

    it('handles logical ok:false init response with explicit and fallback error without resetting inputs', async () => {
      fixture.detectChanges();

      const emitted: string[] = [];
      component.cloned.subscribe((value) => emitted.push(value));

      component.initFolderName.set('keep-me');
      component.initRemoteUrl.set('https://github.com/org/keep-me.git');
      fixture.detectChanges();

      const firstPromise = component.submitInitRepo();
      httpMock.expectOne('/api/git/init').flush(
        makeInitResult({
          ok: false,
          error: 'Ordner ist nicht leer',
        }),
      );
      await firstPromise;
      fixture.detectChanges();

      expect(component.initializing()).toBe(false);
      expect(component.initError()).toBe('Ordner ist nicht leer');
      expect(component.initFolderName()).toBe('keep-me');
      expect(component.initRemoteUrl()).toBe('https://github.com/org/keep-me.git');
      expect(toastMock.error).toHaveBeenCalledWith('Ordner ist nicht leer');
      expect(stateMock.refreshWorkspaces).not.toHaveBeenCalled();
      expect(emitted).toEqual([]);

      const alert = getInitPanel().querySelector('z-alert[status="danger"][role="alert"]');
      expect(alert?.textContent).toContain('Ordner ist nicht leer');

      // Fallback message when error field is absent
      const secondPromise = component.submitInitRepo();
      httpMock.expectOne('/api/git/init').flush(
        makeInitResult({
          ok: false,
          error: '',
        }),
      );
      await secondPromise;
      fixture.detectChanges();

      expect(component.initError()).toBe('Repository konnte nicht initialisiert werden.');
      expect(toastMock.error).toHaveBeenCalledWith(
        'Repository konnte nicht initialisiert werden.',
      );
      expect(emitted).toEqual([]);
    });

    it('surfaces init HTTP error alert and toast without emitting cloned output', async () => {
      fixture.detectChanges();

      const emitted: string[] = [];
      component.cloned.subscribe((value) => emitted.push(value));

      component.initFolderName.set('failing-repo');
      fixture.detectChanges();

      const submitPromise = component.submitInitRepo();
      httpMock.expectOne('/api/git/init').flush(
        { error: 'git init fehlgeschlagen' },
        { status: 500, statusText: 'Internal Server Error' },
      );

      await submitPromise;
      fixture.detectChanges();

      expect(component.initializing()).toBe(false);
      expect(component.lastInitResult()).toBeNull();
      expect(component.initError()).toBe('git init fehlgeschlagen');
      expect(toastMock.error).toHaveBeenCalledWith('git init fehlgeschlagen');
      expect(stateMock.refreshWorkspaces).not.toHaveBeenCalled();
      expect(emitted).toEqual([]);

      const alert = getInitPanel().querySelector('z-alert[status="danger"][role="alert"]');
      expect(alert?.textContent).toContain('git init fehlgeschlagen');
    });
  });
});
