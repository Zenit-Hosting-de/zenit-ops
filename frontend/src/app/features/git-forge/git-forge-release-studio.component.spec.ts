import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type { ZToastOptions } from 'zenit-ui';
import type {
  DetectedForgeRepo,
  ForgeInstance,
  ForgeRelease,
} from '../../core/forge.models';
import type {
  ChangelogResult,
  PublishReleaseResult,
  ReleasePreflightResult,
  TagResult,
  UnifiedReleasePlan,
  VersionBumpOptions,
} from '../../core/forge-sync.models';
import type { ChecklistItem, CommitInfo, LayerConfig, Workspace } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import type { BumpOptionButton } from './git-forge-ui.util';
import { GitForgeReleaseStudioComponent } from './git-forge-release-studio.component';

interface MockZToast {
  readonly show: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly info: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly success: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly warning: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly error: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'layer-api',
    name: 'Backend API',
    path: '/repos/zenit-ops/backend',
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
    path: '/repos/zenit-ops',
    group: 'platform',
    defaultProvider: 'claude',
    createdAt: '2026-12-01T00:00:00Z',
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

function makeInstance(overrides: Partial<ForgeInstance> = {}): ForgeInstance {
  return {
    id: 'inst-1',
    name: 'GitHub Cloud',
    provider: 'github',
    baseUrl: 'https://github.com',
    hasToken: true,
    ...overrides,
  };
}

function makeDetected(overrides: Partial<DetectedForgeRepo> = {}): DetectedForgeRepo {
  return {
    repoPath: '/repos/zenit-ops',
    detected: true,
    provider: 'github',
    instanceId: 'inst-1',
    instanceName: 'GitHub Cloud',
    baseUrl: 'https://github.com',
    owner: 'zenit-hosting',
    repo: 'zenit-ops',
    fullPath: 'zenit-hosting/zenit-ops',
    webUrl: 'https://github.com/zenit-hosting/zenit-ops',
    hasAuth: true,
    ...overrides,
  };
}

function makeBumpOptions(overrides: Partial<VersionBumpOptions> = {}): VersionBumpOptions {
  return {
    latestTag: 'v1.2.0',
    recommended: 'v1.3.0',
    patch: 'v1.2.1',
    minor: 'v1.3.0',
    major: 'v2.0.0',
    prerelease: 'v1.3.0-rc.1',
    reason: 'Neue Features erkannt (Minor-Bump empfohlen).',
    ...overrides,
  };
}

function makeCommit(overrides: Partial<CommitInfo> = {}): CommitInfo {
  return {
    hash: 'abcdef1234567890',
    short: 'abcdef1',
    subject: 'feat(release): add preflight checks',
    author: 'Release Bot',
    date: '2026-12-26T10:15:00Z',
    ...overrides,
  };
}

function makeChecklistItem(overrides: Partial<ChecklistItem> = {}): ChecklistItem {
  return {
    id: 'chk-1',
    label: 'Tests grün',
    done: true,
    ...overrides,
  };
}

function makeRelease(overrides: Partial<ForgeRelease> = {}): ForgeRelease {
  return {
    id: 'rel-120',
    tagName: 'v1.2.0',
    name: 'zenit-ops v1.2.0',
    body: 'Vorherige Version',
    url: 'https://github.com/zenit-hosting/zenit-ops/releases/tag/v1.2.0',
    provider: 'github',
    publishedAt: '2026-12-10T12:00:00Z',
    ...overrides,
  };
}

function makeChangelog(overrides: Partial<ChangelogResult> = {}): ChangelogResult {
  return {
    repoPath: '/repos/zenit-ops',
    repoName: 'zenit-ops',
    latestTag: 'v1.2.0',
    nextTag: 'v1.3.0',
    tags: ['v1.2.0', 'v1.1.0'],
    bumpOptions: makeBumpOptions(),
    commits: [makeCommit()],
    compareUrl: 'https://github.com/zenit-hosting/zenit-ops/compare/v1.2.0...HEAD',
    markdown: '## v1.3.0\n\n- feat(release): add preflight checks',
    hasChangelogFile: true,
    changelogFilePath: 'CHANGELOG.md',
    existingChangelog: '## v1.2.0\n\n- initial release',
    breakingCount: 0,
    featureCount: 1,
    fixCount: 0,
    detected: makeDetected(),
    ...overrides,
  };
}

function makePlan(overrides: Partial<UnifiedReleasePlan> = {}): UnifiedReleasePlan {
  return {
    workspaceId: 'ws-1',
    workspaceName: 'Zenit Ops',
    repoPath: '/repos/zenit-ops',
    branch: 'main',
    dirtyCount: 0,
    changelog: makeChangelog(),
    checklist: [
      makeChecklistItem({ id: 'chk-1', label: 'Tests grün', done: true }),
      makeChecklistItem({ id: 'chk-2', label: 'Docs geprüft', done: false }),
    ],
    remoteReleases: [makeRelease()],
    ...overrides,
  };
}

function makePreflightResult(
  overrides: Partial<ReleasePreflightResult> = {},
): ReleasePreflightResult {
  return {
    ok: true,
    ready: true,
    readinessScore: 92,
    verdict: 'READY',
    summary: 'Alle Release-Prüfungen bestanden.',
    checks: [
      { id: 'c1', name: 'Arbeitsbaum', status: 'pass', message: 'Sauber' },
      { id: 'c2', name: 'CI-Status', status: 'warn', message: '1 Job ausstehend' },
    ],
    mergedPRs: [
      { number: 41, title: 'feat: preflight panel' },
      { number: 42, title: 'fix: tag validation' },
    ],
    completedTasks: [{ id: 'task-1', title: 'Release-Notes prüfen' }],
    ...overrides,
  };
}

function makePublishResult(
  overrides: Partial<PublishReleaseResult> = {},
): PublishReleaseResult {
  return {
    ok: true,
    tagName: 'v1.3.0',
    releaseName: 'zenit-ops v1.3.0',
    branch: 'main',
    commitSha: 'fedcba9876543210',
    changelogWritten: true,
    pushedBranch: true,
    createdTag: true,
    pushedTag: true,
    authUsed: 'pat-https',
    webUrl: 'https://github.com/zenit-hosting/zenit-ops/releases/tag/v1.3.0',
    steps: [
      { step: 'changelog', status: 'ok', message: 'CHANGELOG.md aktualisiert' },
      { step: 'forge_release', status: 'ok', message: 'Release erstellt' },
    ],
    ...overrides,
  };
}

function makeTagResult(overrides: Partial<TagResult> = {}): TagResult {
  return {
    ok: true,
    tagName: 'v1.3.0',
    commitSha: '1234567890abcdef',
    annotated: true,
    pushed: true,
    authUsed: 'ssh',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

interface MountOptions {
  readonly workspaceId?: string;
  readonly layerId?: string;
  readonly initialTag?: string;
  readonly instances?: ForgeInstance[];
  readonly detected?: DetectedForgeRepo | null;
  readonly plan?: UnifiedReleasePlan;
}

describe('GitForgeReleaseStudioComponent', () => {
  let fixture: ComponentFixture<GitForgeReleaseStudioComponent> | undefined;
  let component: GitForgeReleaseStudioComponent;
  let state: WorkstationStateService;
  let httpMock: HttpTestingController;
  let mockToast: MockZToast;

  const getRoot = (): HTMLElement => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return fixture.nativeElement as HTMLElement;
  };

  const findButton = (label: string): HTMLButtonElement => {
    const match = Array.from(getRoot().querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
      btn.textContent?.includes(label),
    );
    if (!match) {
      throw new Error(`Button containing "${label}" not found`);
    }
    return match;
  };

  const createFixture = (opts: MountOptions = {}): ComponentFixture<GitForgeReleaseStudioComponent> => {
    fixture = TestBed.createComponent(GitForgeReleaseStudioComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('workspaceId', opts.workspaceId ?? 'ws-1');
    if (opts.layerId !== undefined) {
      fixture.componentRef.setInput('layerId', opts.layerId);
    }
    if (opts.initialTag !== undefined) {
      fixture.componentRef.setInput('initialTag', opts.initialTag);
    }
    if (opts.instances !== undefined) {
      fixture.componentRef.setInput('instances', opts.instances);
    }
    if (opts.detected !== undefined) {
      fixture.componentRef.setInput('detected', opts.detected);
    }
    fixture.detectChanges();
    return fixture;
  };

  const mountWithPlan = async (opts: MountOptions = {}): Promise<UnifiedReleasePlan> => {
    const wsId = opts.workspaceId ?? 'ws-1';
    const plan = opts.plan ?? makePlan({ workspaceId: wsId });
    const created = createFixture({ ...opts, workspaceId: wsId });
    const query = opts.layerId ? `?layerId=${encodeURIComponent(opts.layerId)}` : '';
    const req = httpMock.expectOne(`/api/workspaces/${encodeURIComponent(wsId)}/forge/releases/plan${query}`);
    expect(req.request.method).toBe('GET');
    req.flush(plan);
    await flushMicrotasks();
    created.detectChanges();
    return plan;
  };

  beforeEach(async () => {
    localStorage.clear();
    mockToast = {
      show: vi.fn<(text: string, options?: ZToastOptions) => number>(() => 1),
      info: vi.fn<(text: string, options?: ZToastOptions) => number>(() => 1),
      success: vi.fn<(text: string, options?: ZToastOptions) => number>(() => 1),
      warning: vi.fn<(text: string, options?: ZToastOptions) => number>(() => 1),
      error: vi.fn<(text: string, options?: ZToastOptions) => number>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [GitForgeReleaseStudioComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ZToast, useValue: mockToast },
      ],
    }).compileComponents();

    state = TestBed.inject(WorkstationStateService);
    state.workspaces.set([makeWorkspace()]);
    state.selectedWorkspaceId.set('ws-1');
    state.activeProvider.set('claude');
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = undefined;
    httpMock.verify();
    localStorage.clear();
  });

  describe('empty, loading, and error alert states', () => {
    it('renders empty state and skips plan loading when workspaceId is empty', () => {
      createFixture({ workspaceId: '' });

      expect(component.plan()).toBeNull();
      expect(component.activeChangelog()).toBeNull();
      expect(component.loadingPlan()).toBe(false);
      expect(component.planError()).toBe('');
      expect(getRoot().textContent).toContain('Kein Workspace ausgewählt');
      httpMock.expectNone((req) => req.url.includes('/forge/releases/plan'));
    });

    it('tracks loading state and hides the no-plan empty state while fetching', async () => {
      const created = createFixture({ workspaceId: 'ws-1' });

      expect(component.loadingPlan()).toBe(true);
      expect(component.plan()).toBeNull();
      expect(getRoot().textContent).not.toContain('Noch kein Release-Plan geladen');
      expect(getRoot().textContent).toContain('Tags vom Remote fetchen');

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/plan');
      expect(req.request.method).toBe('GET');
      req.flush(makePlan());

      await flushMicrotasks();
      created.detectChanges();

      expect(component.loadingPlan()).toBe(false);
      expect(component.plan()).not.toBeNull();
    });

    it('renders error alert and fires error toast when unified plan loading fails', async () => {
      const created = createFixture({ workspaceId: 'ws-1' });

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/plan');
      req.flush(
        { error: 'Git-Remote nicht erreichbar' },
        { status: 500, statusText: 'Server Error' },
      );

      await flushMicrotasks();
      created.detectChanges();

      expect(component.loadingPlan()).toBe(false);
      expect(component.plan()).toBeNull();
      expect(component.planError()).toBe('Git-Remote nicht erreichbar');
      expect(mockToast.error).toHaveBeenCalledWith('Git-Remote nicht erreichbar');

      const alert = getRoot().querySelector('z-alert[role="alert"]');
      expect(alert).not.toBeNull();
      expect(alert?.textContent).toContain('Git-Remote nicht erreichbar');
      expect(getRoot().textContent).not.toContain('Noch kein Release-Plan geladen');
    });

    it('shows the no-plan empty state when idle without error and reloads on action click', async () => {
      const created = createFixture({ workspaceId: 'ws-1' });

      const failedReq = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/plan');
      failedReq.flush(
        { error: 'Temporary outage' },
        { status: 503, statusText: 'Service Unavailable' },
      );
      await flushMicrotasks();

      component.planError.set('');
      created.detectChanges();

      expect(getRoot().textContent).toContain('Noch kein Release-Plan geladen');

      findButton('Release-Plan laden').click();
      created.detectChanges();

      const retryReq = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/plan');
      retryReq.flush(makePlan());
      await flushMicrotasks();
      created.detectChanges();

      expect(component.plan()?.branch).toBe('main');
      expect(getRoot().textContent).not.toContain('Noch kein Release-Plan geladen');
    });

    it('clears loaded state when workspaceId changes back to empty', async () => {
      await mountWithPlan();
      expect(component.plan()).not.toBeNull();
      expect(component.checklist()).toHaveLength(2);

      fixture?.componentRef.setInput('workspaceId', '');
      fixture?.detectChanges();

      expect(component.plan()).toBeNull();
      expect(component.activeChangelog()).toBeNull();
      expect(component.checklist()).toEqual([]);
      expect(component.planError()).toBe('');
      expect(getRoot().textContent).toContain('Kein Workspace ausgewählt');
    });
  });

  describe('unified plan loading', () => {
    it('loads plan with layerId, populates signals, clones checklist items, and renders metadata', async () => {
      const sourceChecklist = [
        makeChecklistItem({ id: 'chk-a', label: 'Lint ok', done: true }),
        makeChecklistItem({ id: 'chk-b', label: 'Smoke ok', done: false }),
      ];
      const plan = makePlan({
        layerId: 'layer-api',
        dirtyCount: 2,
        checklist: sourceChecklist,
        remoteReleasesError: 'Rate limit erreicht',
      });

      await mountWithPlan({
        layerId: 'layer-api',
        instances: [makeInstance()],
        plan,
      });

      expect(component.activeLayerConfig()?.id).toBe('layer-api');
      expect(component.selectedBump()).toBe('recommended');
      expect(component.tagName()).toBe('v1.3.0');
      expect(component.releaseName()).toBe('zenit-ops v1.3.0');
      expect(component.targetRef()).toBe('main');
      expect(component.releaseBody()).toBe(plan.changelog.markdown);
      expect(component.prerelease()).toBe(false);
      expect(component.completedChecklistCount()).toBe(1);

      component.toggleChecklistItem(1, true);
      expect(component.completedChecklistCount()).toBe(2);
      expect(sourceChecklist[1].done).toBe(false);

      const text = getRoot().textContent ?? '';
      expect(text).toContain('GitHub');
      expect(text).toContain('zenit-hosting/zenit-ops');
      expect(text).toContain('Authentifiziert');
      expect(text).toContain('Branch: main');
      expect(text).toContain('2 uncommittete Änderungen');
      expect(text).toContain('Letzter Tag: v1.2.0');
      expect(text).toContain('feat(release): add preflight checks');
      expect(text).toContain('Rate limit erreicht');
    });

    it('uses initialTag override, marks prerelease, and regenerates changelog when different from nextTag', async () => {
      const created = createFixture({
        workspaceId: 'ws-1',
        initialTag: 'v2.0.0-rc.1',
      });

      const planReq = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/plan');
      planReq.flush(makePlan());
      await flushMicrotasks();

      expect(component.selectedBump()).toBe('custom');
      expect(component.tagName()).toBe('v2.0.0-rc.1');
      expect(component.prerelease()).toBe(true);

      const clReq = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/changelog');
      expect(clReq.request.method).toBe('POST');
      expect(clReq.request.body).toEqual({
        nextTag: 'v2.0.0-rc.1',
        repoName: 'zenit-ops',
      });
      clReq.flush(
        makeChangelog({
          nextTag: 'v2.0.0-rc.1',
          markdown: '## v2.0.0-rc.1\n\n- RC notes',
        }),
      );

      await flushMicrotasks();
      created.detectChanges();

      expect(component.releaseBody()).toBe('## v2.0.0-rc.1\n\n- RC notes');
      expect(component.regeneratingChangelog()).toBe(false);
    });

    it('reloads plan with instanceId override and fetchTags query parameters', async () => {
      await mountWithPlan({
        instances: [makeInstance({ id: 'inst-1' }), makeInstance({ id: 'inst-2', name: 'GitLab' })],
      });

      component.onInstanceOverrideChange('inst-2');
      const instReq = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/plan?instanceId=inst-2');
      expect(instReq.request.method).toBe('GET');
      instReq.flush(makePlan({ branch: 'release' }));
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.selectedInstanceId()).toBe('inst-2');
      expect(component.targetRef()).toBe('release');

      const fetchPromise = component.loadPlan({ fetchTags: true });
      const fetchReq = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/releases/plan?instanceId=inst-2&fetchTags=true',
      );
      fetchReq.flush(makePlan({ branch: 'release' }));
      await fetchPromise;

      expect(mockToast.success).toHaveBeenCalledWith(
        'Tags vom Remote aktualisiert und Release-Plan neu berechnet.',
      );
    });

    it('ignores stale out-of-order unified plan responses', async () => {
      const created = createFixture({ workspaceId: 'ws-1' });
      const firstReq = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/plan');

      const secondPromise = component.loadPlan({ fetchTags: true });
      const secondReq = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/plan?fetchTags=true');

      secondReq.flush(
        makePlan({
          branch: 'main',
          changelog: makeChangelog({ nextTag: 'v2.0.0' }),
        }),
      );
      await secondPromise;

      firstReq.flush(
        makePlan({
          branch: 'stale-branch',
          changelog: makeChangelog({ nextTag: 'v1.0.1' }),
        }),
      );
      await flushMicrotasks();
      created.detectChanges();

      expect(component.plan()?.branch).toBe('main');
      expect(component.tagName()).toBe('v2.0.0');
      expect(component.loadingPlan()).toBe(false);
    });
  });

  describe('bump version selection', () => {
    it('selects bump via DOM button click, updates prerelease flag, and fetches changelog', async () => {
      await mountWithPlan();

      findButton('Pre-Release: v1.3.0-rc.1').click();
      fixture?.detectChanges();

      expect(component.selectedBump()).toBe('prerelease');
      expect(component.tagName()).toBe('v1.3.0-rc.1');
      expect(component.releaseName()).toBe('zenit-ops v1.3.0-rc.1');
      expect(component.prerelease()).toBe(true);
      expect(component.regeneratingChangelog()).toBe(true);

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/changelog');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        bump: 'prerelease',
        nextTag: 'v1.3.0-rc.1',
        repoName: 'zenit-ops',
      });
      req.flush(
        makeChangelog({
          nextTag: 'v1.3.0-rc.1',
          markdown: '## v1.3.0-rc.1\n\n- RC entry',
        }),
      );

      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.releaseBody()).toBe('## v1.3.0-rc.1\n\n- RC entry');
      expect(component.regeneratingChangelog()).toBe(false);
    });

    it('matches manual tag input to bump options or falls back to custom and ignores blank metadata', async () => {
      await mountWithPlan();

      component.onTagNameInput('v2.0.0');
      expect(component.selectedBump()).toBe('major');
      expect(component.releaseName()).toBe('zenit-ops v2.0.0');
      expect(component.prerelease()).toBe(false);

      component.onTagNameInput('v2.1.0-beta.1');
      expect(component.selectedBump()).toBe('custom');
      expect(component.releaseName()).toBe('zenit-ops v2.1.0-beta.1');
      expect(component.prerelease()).toBe(true);

      component.onTagNameInput('   ');
      expect(component.selectedBump()).toBe('custom');
      expect(component.releaseName()).toBe('zenit-ops v2.1.0-beta.1');
      expect(component.prerelease()).toBe(true);
    });

    it('ignores selectBumpOption when version is empty', async () => {
      await mountWithPlan();
      const emptyOpt: BumpOptionButton = {
        key: 'patch',
        label: 'Patch',
        version: '',
        bumpParam: 'patch',
      };

      await component.selectBumpOption(emptyOpt);

      expect(component.selectedBump()).toBe('recommended');
      httpMock.expectNone('/api/workspaces/ws-1/forge/releases/changelog');
    });
  });

  describe('changelog generation', () => {
    it('warns and skips HTTP call when regenerating changelog with an empty tag', async () => {
      await mountWithPlan();
      component.tagName.set('   ');

      await component.regenerateForCurrentTag();

      expect(mockToast.warning).toHaveBeenCalledWith('Bitte zuerst einen Tag-Namen angeben.');
      httpMock.expectNone('/api/workspaces/ws-1/forge/releases/changelog');
    });

    it('regenerates changelog for current tag with useTokenHttps and updates release notes', async () => {
      await mountWithPlan();
      component.tagName.set('v1.4.0');
      component.useTokenHttps.set(true);

      const regenPromise = component.regenerateForCurrentTag();
      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/changelog');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        nextTag: 'v1.4.0',
        repoName: 'zenit-ops',
        useTokenHttps: true,
      });
      req.flush(
        makeChangelog({
          nextTag: 'v1.4.0',
          markdown: '## v1.4.0\n\n- updated notes',
        }),
      );
      await regenPromise;
      fixture?.detectChanges();

      expect(component.releaseBody()).toBe('## v1.4.0\n\n- updated notes');
      expect(component.tagName()).toBe('v1.4.0');
      expect(component.regeneratingChangelog()).toBe(false);
      expect(mockToast.success).toHaveBeenCalledWith('Changelog für v1.4.0 neu generiert.');
    });

    it('shows error toast on changelog generation failure and resets loading flag', async () => {
      await mountWithPlan();
      component.tagName.set('v1.4.0');

      const regenPromise = component.regenerateForCurrentTag();
      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/changelog');
      req.flush(
        { error: 'Git-Log fehlgeschlagen' },
        { status: 500, statusText: 'Server Error' },
      );
      await regenPromise;

      expect(component.regeneratingChangelog()).toBe(false);
      expect(mockToast.error).toHaveBeenCalledWith('Git-Log fehlgeschlagen');
    });

    it('ignores stale out-of-order changelog responses', async () => {
      await mountWithPlan();
      const patchOpt: BumpOptionButton = {
        key: 'patch',
        label: 'Patch',
        version: 'v1.2.1',
        bumpParam: 'patch',
      };
      const majorOpt: BumpOptionButton = {
        key: 'major',
        label: 'Major',
        version: 'v2.0.0',
        bumpParam: 'major',
      };

      const firstPromise = component.selectBumpOption(patchOpt);
      const secondPromise = component.selectBumpOption(majorOpt);

      const reqs = httpMock.match('/api/workspaces/ws-1/forge/releases/changelog');
      expect(reqs).toHaveLength(2);

      reqs[1].flush(
        makeChangelog({
          nextTag: 'v2.0.0',
          markdown: '## v2.0.0\n\n- breaking changes',
        }),
      );
      await secondPromise;

      reqs[0].flush(
        makeChangelog({
          nextTag: 'v1.2.1',
          markdown: '## v1.2.1\n\n- stale patch notes',
        }),
      );
      await firstPromise;

      expect(component.tagName()).toBe('v2.0.0');
      expect(component.releaseBody()).toBe('## v2.0.0\n\n- breaking changes');
      expect(component.regeneratingChangelog()).toBe(false);
    });

    it('resets edited release notes to generated markdown and toggles existing changelog view', async () => {
      await mountWithPlan();
      const generated = component.activeChangelog()?.markdown ?? '';

      component.releaseBody.set('Custom draft');
      component.resetBodyToGenerated();
      expect(component.releaseBody()).toBe(generated);
      expect(mockToast.info).toHaveBeenCalledWith(
        'Release-Notes auf den generierten Entwurf zurückgesetzt.',
      );

      expect(component.showExistingChangelog()).toBe(false);
      component.toggleExistingChangelog();
      fixture?.detectChanges();
      expect(component.showExistingChangelog()).toBe(true);
      expect(getRoot().textContent).toContain('Bestehende CHANGELOG.md');
    });
  });

  describe('preflight run', () => {
    it('runs preflight via DOM button, posts target metadata, and renders checks and counts', async () => {
      await mountWithPlan({ layerId: 'layer-api' });

      findButton('Preflight prüfen').click();
      fixture?.detectChanges();
      expect(component.runningPreflight()).toBe(true);

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/preflight');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        layerId: 'layer-api',
        targetRef: 'main',
        tag: 'v1.3.0',
      });
      req.flush(makePreflightResult());

      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.runningPreflight()).toBe(false);
      expect(component.preflightError()).toBe('');
      expect(component.preflightResult()?.verdict).toBe('READY');
      expect(mockToast.success).toHaveBeenCalledWith('Release-Preflight abgeschlossen.');

      const text = getRoot().textContent ?? '';
      expect(text).toContain('Readiness: 92%');
      expect(text).toContain('READY');
      expect(text).toContain('Arbeitsbaum');
      expect(text).toContain('2 gemergte PRs / MRs enthalten');
      expect(text).toContain('1 abgeschlossene Tasks');
    });

    it('renders preflight error alert when the preflight request fails', async () => {
      await mountWithPlan();

      const preflightPromise = component.runPreflight();
      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/preflight');
      req.flush(
        { error: 'Security-Scan fehlgeschlagen' },
        { status: 500, statusText: 'Server Error' },
      );
      await preflightPromise;
      fixture?.detectChanges();

      expect(component.runningPreflight()).toBe(false);
      expect(component.preflightError()).toBe('Security-Scan fehlgeschlagen');
      expect(mockToast.error).toHaveBeenCalledWith('Security-Scan fehlgeschlagen');

      const alert = getRoot().querySelector('app-release-studio-preflight-panel z-alert[role="alert"]');
      expect(alert).not.toBeNull();
      expect(alert?.textContent).toContain('Security-Scan fehlgeschlagen');
    });

    it('skips preflight when workspaceId is empty', async () => {
      createFixture({ workspaceId: '' });

      await component.runPreflight();

      httpMock.expectNone((req) => req.url.includes('/forge/releases/preflight'));
      expect(component.runningPreflight()).toBe(false);
    });
  });

  describe('publish and tag guards and execution', () => {
    it('computes canPublish and canCreateTagOnly accurately across guards and step flags', async () => {
      await mountWithPlan();

      expect(component.enabledPipelineStepCount()).toBe(6);
      expect(component.canPublish()).toBe(true);
      expect(component.canCreateTagOnly()).toBe(true);

      component.onWriteChangelogChange(false);
      expect(component.commitChangelog()).toBe(false);
      expect(component.enabledPipelineStepCount()).toBe(4);

      component.pushBranch.set(false);
      component.createTag.set(false);
      component.pushTag.set(false);
      component.publishForgeRelease.set(false);
      expect(component.enabledPipelineStepCount()).toBe(0);
      expect(component.canPublish()).toBe(false);
      expect(component.canCreateTagOnly()).toBe(true);

      component.tagName.set('   ');
      expect(component.canPublish()).toBe(false);
      expect(component.canCreateTagOnly()).toBe(false);

      component.tagName.set('v1.3.0');
      component.pushTag.set(true);
      component.publishing.set(true);
      expect(component.canPublish()).toBe(false);
      expect(component.canCreateTagOnly()).toBe(false);

      component.publishing.set(false);
      component.creatingTagOnly.set(true);
      expect(component.canPublish()).toBe(true);
      expect(component.canCreateTagOnly()).toBe(false);
    });

    it('warns and makes no HTTP requests when publishRelease or createTagOnly is called without a tag', async () => {
      await mountWithPlan();
      component.tagName.set('   ');

      await component.publishRelease();
      await component.createTagOnly();

      expect(mockToast.warning).toHaveBeenCalledTimes(2);
      expect(mockToast.warning).toHaveBeenNthCalledWith(
        1,
        'Workspace und Tag-Name sind erforderlich.',
      );
      expect(mockToast.warning).toHaveBeenNthCalledWith(
        2,
        'Workspace und Tag-Name sind erforderlich.',
      );
      httpMock.expectNone('/api/workspaces/ws-1/forge/releases/publish');
      httpMock.expectNone('/api/workspaces/ws-1/forge/tags');
    });

    it('publishes release, clears commitMessage, preserves result across refresh, and shows step statuses', async () => {
      await mountWithPlan();
      component.commitMessage.set('chore(release): ship v1.3.0');
      component.draft.set(true);

      const publishPromise = component.publishRelease();
      expect(component.publishing()).toBe(true);

      const pubReq = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/publish');
      expect(pubReq.request.method).toBe('POST');
      expect(pubReq.request.body).toEqual({
        tagName: 'v1.3.0',
        targetRef: 'main',
        name: 'zenit-ops v1.3.0',
        body: '## v1.3.0\n\n- feat(release): add preflight checks',
        draft: true,
        prerelease: false,
        writeChangelogFile: true,
        commitChangelog: true,
        commitMessage: 'chore(release): ship v1.3.0',
        pushBranch: true,
        createTag: true,
        pushTag: true,
        publishForgeRelease: true,
        useTokenHttps: false,
      });
      pubReq.flush(makePublishResult());

      await flushMicrotasks();

      const refreshReq = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/plan');
      expect(refreshReq.request.method).toBe('GET');
      refreshReq.flush(makePlan());

      await publishPromise;
      fixture?.detectChanges();

      expect(component.publishing()).toBe(false);
      expect(component.commitMessage()).toBe('');
      expect(component.publishResult()?.ok).toBe(true);
      expect(mockToast.success).toHaveBeenCalledWith(
        'Release v1.3.0 wurde erfolgreich veröffentlicht.',
      );
      expect(getRoot().textContent).toContain('Release v1.3.0 erfolgreich veröffentlicht');
    });

    it('extracts structured PublishReleaseResult on HTTP failure and falls back to toast on generic errors', async () => {
      await mountWithPlan();

      const structuredResult = makePublishResult({
        ok: false,
        error: 'Tag push rejected',
        steps: [{ step: 'push_tag', status: 'failed', message: 'protected tag' }],
      });
      const firstPublish = component.publishRelease();
      const firstReq = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/publish');
      firstReq.flush(structuredResult, { status: 422, statusText: 'Unprocessable Entity' });
      await firstPublish;
      fixture?.detectChanges();

      expect(component.publishing()).toBe(false);
      expect(component.publishResult()).toEqual(structuredResult);
      expect(mockToast.error).toHaveBeenCalledWith('Tag push rejected');
      expect(getRoot().textContent).toContain('Release-Pipeline für v1.3.0 mit Fehlern beendet');

      const secondPublish = component.publishRelease();
      const secondReq = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/publish');
      secondReq.flush({ error: 'Network down' }, { status: 502, statusText: 'Bad Gateway' });
      await secondPublish;

      expect(component.publishing()).toBe(false);
      expect(component.publishResult()).toBeNull();
      expect(mockToast.error).toHaveBeenCalledWith('Network down');
    });

    it('creates git tag, refreshes plan on success, and reports tag errors without refreshing', async () => {
      await mountWithPlan();

      const tagPromise = component.createTagOnly();
      expect(component.creatingTagOnly()).toBe(true);

      const tagReq = httpMock.expectOne('/api/workspaces/ws-1/forge/tags');
      expect(tagReq.request.method).toBe('POST');
      expect(tagReq.request.body).toEqual({
        tagName: 'v1.3.0',
        targetRef: 'main',
        message: 'zenit-ops v1.3.0',
        annotated: true,
        push: true,
        useTokenHttps: false,
      });
      tagReq.flush(makeTagResult({ pushed: true }));

      await flushMicrotasks();

      const refreshReq = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/plan');
      refreshReq.flush(makePlan());

      await tagPromise;
      fixture?.detectChanges();

      expect(component.creatingTagOnly()).toBe(false);
      expect(component.lastTagResult()?.ok).toBe(true);
      expect(mockToast.success).toHaveBeenCalledWith(
        'Git-Tag v1.3.0 erstellt und zum Remote gepusht.',
      );
      expect(getRoot().textContent).toContain('Git-Tag v1.3.0 erstellt');

      const failTagPromise = component.createTagOnly();
      const failTagReq = httpMock.expectOne('/api/workspaces/ws-1/forge/tags');
      failTagReq.flush(
        makeTagResult({
          ok: false,
          pushed: false,
          error: 'Tag existiert bereits',
        }),
      );
      await failTagPromise;
      fixture?.detectChanges();

      expect(component.creatingTagOnly()).toBe(false);
      expect(component.lastTagResult()?.ok).toBe(false);
      expect(mockToast.error).toHaveBeenCalledWith('Tag existiert bereits');
      expect(getRoot().textContent).toContain('Git-Tag v1.3.0 fehlgeschlagen');
      httpMock.expectNone('/api/workspaces/ws-1/forge/releases/plan');
    });
  });
});
