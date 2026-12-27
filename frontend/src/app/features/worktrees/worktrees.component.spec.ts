import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { signal } from '@angular/core';
import type { WritableSignal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type {
  Job,
  LayerConfig,
  ProviderStatus,
  Workspace,
  WorktreeInfo,
  WorktreeListResponse,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { WorktreesComponent } from './worktrees.component';
import type {
  WorktreeDiffExtended,
  WorktreeMergeResultExtended,
} from './worktrees-ui.util';

interface MockWorkstationStateService {
  readonly selectedWorkspace: WritableSignal<Workspace | null>;
  readonly activeProvider: WritableSignal<string>;
  readonly providers: WritableSignal<ProviderStatus[]>;
  readonly refreshWorkspaces: ReturnType<typeof vi.fn<() => Promise<void>>>;
}

interface MockToast {
  readonly success: ReturnType<typeof vi.fn<(text: string) => number>>;
  readonly warning: ReturnType<typeof vi.fn<(text: string) => number>>;
  readonly error: ReturnType<typeof vi.fn<(text: string) => number>>;
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'backend',
    name: 'Backend API',
    path: 'backend',
    role: 'api',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    ...overrides,
    maxHops: overrides.maxHops ?? 2,
  };
}

function makeProvider(overrides: Partial<ProviderStatus> = {}): ProviderStatus {
  return {
    id: 'claude',
    name: 'Claude',
    binary: 'claude',
    found: true,
    flags: [],
    models: [{ id: 'sonnet-4', label: 'Sonnet 4' }],
    ...overrides,
  };
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: `/srv/${id}`,
    group: 'platform',
    defaultProvider: 'claude',
    createdAt: '2026-12-27T09:00:00.000Z',
    hasHarness: true,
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

function makeWorktree(overrides: Partial<WorktreeInfo> = {}): WorktreeInfo {
  return {
    id: 'wt-main',
    path: '/srv/ws-1',
    branch: 'main',
    headSha: 'abc1234567890',
    isMain: true,
    isManaged: false,
    isDetached: false,
    locked: false,
    prunable: false,
    dirtyCount: 0,
    untracked: 0,
    ahead: 0,
    behind: 0,
    lastCommitMsg: 'chore: initial commit',
    updatedAt: '2026-12-27T10:00:00.000Z',
    ...overrides,
  };
}

function makeListResponse(
  worktrees: WorktreeInfo[],
  overrides: Partial<WorktreeListResponse> = {},
): WorktreeListResponse {
  return {
    repoPath: '/srv/ws-1',
    worktrees,
    managedCount: worktrees.filter((wt) => wt.isManaged).length,
    dirtyCount: worktrees.filter((wt) => wt.dirtyCount > 0 || wt.untracked > 0).length,
    ...overrides,
  };
}

function makeJob(overrides: Partial<Job> = {}): Job {
  return {
    id: 'job-42',
    workspaceId: 'ws-1',
    workspacePath: '/srv/ws-1/wt-auth',
    provider: 'claude',
    model: 'sonnet-4',
    agentName: 'frontend-engineer',
    mode: 'code',
    prompt: 'Implement login flow',
    status: 'RUNNING',
    createdAt: '2026-12-27T11:00:00.000Z',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('WorktreesComponent', () => {
  let fixture: ComponentFixture<WorktreesComponent>;
  let component: WorktreesComponent;
  let httpMock: HttpTestingController;
  let stateMock: MockWorkstationStateService;
  let toastMock: MockToast;

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    (fixture.nativeElement as HTMLElement).querySelector<T>(selector);

  const getAll = <T extends HTMLElement>(selector: string): T[] =>
    Array.from((fixture.nativeElement as HTMLElement).querySelectorAll<T>(selector));

  beforeEach(async () => {
    stateMock = {
      selectedWorkspace: signal<Workspace | null>(null),
      activeProvider: signal<string>('codex'),
      providers: signal<ProviderStatus[]>([
        makeProvider({
          id: 'claude',
          name: 'Claude',
          binary: 'claude',
          models: [{ id: 'sonnet-4', label: 'Sonnet 4' }],
        }),
        makeProvider({
          id: 'codex',
          name: 'Codex',
          binary: 'codex',
          models: [{ id: 'o3', label: 'o3' }],
        }),
      ]),
      refreshWorkspaces: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
    };

    toastMock = {
      success: vi.fn<(text: string) => number>(() => 1),
      warning: vi.fn<(text: string) => number>(() => 1),
      error: vi.fn<(text: string) => number>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [WorktreesComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: WorkstationStateService, useValue: stateMock },
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    fixture = TestBed.createComponent(WorktreesComponent);
    component = fixture.componentInstance;
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
    vi.restoreAllMocks();
    fixture.destroy();
    TestBed.resetTestingModule();
  });

  describe('creation and workspace states', () => {
    it('creates component and renders empty state without HTTP requests when no workspace is selected', () => {
      fixture.detectChanges();

      expect(component).toBeTruthy();
      expect(getEl('z-page-header')).not.toBeNull();
      expect(getEl('z-empty-state')?.textContent).toContain('Kein Projekt ausgewählt');
      expect(getEl('z-empty-state')?.textContent).toContain('Projekt einrichten');
      expect(getEl('z-empty-state a[href="/setup"]')).not.toBeNull();
      expect(getEl('z-metrics')).toBeNull();
      expect(getEl('app-worktree-create-panel')).toBeNull();
      expect(getAll('app-worktree-card')).toHaveLength(0);
      httpMock.expectNone((req) => req.url.includes('/worktrees'));
    });

    it('loads worktrees for the first layer when a workspace is selected and renders metrics and cards', async () => {
      const ws = makeWorkspace({
        layers: [
          makeLayer({ id: 'backend', name: 'Backend API', path: 'backend' }),
          makeLayer({ id: 'web', name: 'Web App', path: 'frontend', role: 'ui' }),
        ],
      });
      const mainWt = makeWorktree();
      const featureWt = makeWorktree({
        id: 'wt-feature',
        path: '/srv/ws-1/wt-auth',
        branch: 'agent/auth',
        isMain: false,
        isManaged: true,
        dirtyCount: 2,
        lastCommitMsg: 'feat: add oauth',
      });

      stateMock.selectedWorkspace.set(ws);
      fixture.detectChanges();

      expect(component.loading()).toBe(true);
      expect(component.selectedLayerId()).toBe('backend');

      const req = httpMock.expectOne('/api/workspaces/ws-1/worktrees?layerId=backend');
      expect(req.request.method).toBe('GET');
      req.flush(
        makeListResponse([mainWt, featureWt], {
          repoPath: '/srv/ws-1/backend',
          managedCount: 1,
          dirtyCount: 1,
        }),
      );

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loading()).toBe(false);
      expect(component.repoPath()).toBe('/srv/ws-1/backend');
      expect(component.worktrees()).toEqual([mainWt, featureWt]);
      expect(component.managedCount()).toBe(1);
      expect(component.dirtyWorktreeCount()).toBe(1);
      expect(getEl('z-empty-state')).toBeNull();
      expect(getEl('z-metrics')).not.toBeNull();
      expect(getEl('app-worktree-create-panel')).not.toBeNull();
      expect(getAll('app-worktree-card')).toHaveLength(2);
      expect((fixture.nativeElement as HTMLElement).textContent).toContain('2 Einträge');
    });

    it('renders repository empty state when the loaded workspace returns no worktrees', async () => {
      stateMock.selectedWorkspace.set(makeWorkspace({ layers: [] }));
      fixture.detectChanges();

      const req = httpMock.expectOne('/api/workspaces/ws-1/worktrees');
      expect(req.request.method).toBe('GET');
      req.flush(makeListResponse([], { repoPath: '/srv/empty' }));

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loading()).toBe(false);
      expect(component.worktrees()).toEqual([]);
      expect(getEl('app-worktree-create-panel')).not.toBeNull();
      expect(getAll('app-worktree-card')).toHaveLength(0);
      expect(getEl('z-empty-state')?.textContent).toContain('Keine Worktrees gefunden');
    });

    it('captures API errors and shows an error alert and toast when loading worktrees fails', async () => {
      stateMock.selectedWorkspace.set(makeWorkspace({ layers: [] }));
      fixture.detectChanges();

      const req = httpMock.expectOne('/api/workspaces/ws-1/worktrees');
      req.flush(
        { error: 'Kein Git-Repository' },
        { status: 500, statusText: 'Server Error' },
      );

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loading()).toBe(false);
      expect(component.errorMessage()).toBe('Kein Git-Repository');
      expect(toastMock.error).toHaveBeenCalledWith('Kein Git-Repository');
      const alert = getEl('z-alert.z-alert--danger');
      expect(alert?.classList.contains('z-alert--danger')).toBe(true);
      expect(alert?.textContent).toContain('Kein Git-Repository');
    });

    it('resets transient state on layer change, workspace switch, and clearing workspace', async () => {
      stateMock.selectedWorkspace.set(
        makeWorkspace({
          id: 'ws-1',
          layers: [
            makeLayer({ id: 'backend', name: 'Backend API' }),
            makeLayer({ id: 'web', name: 'Web App', role: 'ui' }),
          ],
        }),
      );
      fixture.detectChanges();

      httpMock
        .expectOne('/api/workspaces/ws-1/worktrees?layerId=backend')
        .flush(makeListResponse([makeWorktree()]));
      await flushMicrotasks();

      const diff: WorktreeDiffExtended = {
        path: '/srv/ws-1/wt-auth',
        branch: 'agent/auth',
        changedFiles: ['src/app.ts'],
        stat: '1 file changed',
        diff: 'diff --git a/src/app.ts b/src/app.ts',
        truncated: false,
      };
      const mergeResult: WorktreeMergeResultExtended = {
        merged: true,
        sourceBranch: 'agent/auth',
        targetBranch: 'main',
        output: 'ok',
        message: 'Merged',
      };

      component.activeDiff.set(diff);
      component.lastMergeResult.set(mergeResult);
      component.launchedJob.set({
        job: makeJob(),
        worktreePath: '/srv/ws-1/wt-auth',
        branch: 'agent/auth',
      });
      component.errorMessage.set('Vorheriger Fehler');
      component.agentFormPath.set('/srv/ws-1/wt-auth');
      component.agentPrompt.set('Run checks');
      component.prFormPath.set('/srv/ws-1/wt-auth');
      component.prTitle.set('feat: auth');
      component.prBody.set('Details');
      component.prDraft.set(true);
      component.prError.set('PR Fehler');
      component.createdPrs.set({
        '/srv/ws-1/wt-auth': {
          worktreePath: '/srv/ws-1/wt-auth',
          branch: 'agent/auth',
          title: 'feat: auth',
          url: 'https://git.example/pr/1',
          draft: false,
        },
      });
      component.mergeConfigMap.set({
        '/srv/ws-1/wt-auth': {
          strategy: 'squash',
          deleteAfterMerge: true,
          deleteBranch: true,
        },
      });
      component.forceRemoveMap.set({ '/srv/ws-1/wt-auth': true });
      component.removeDeleteBranchMap.set({ '/srv/ws-1/wt-auth': true });

      component.onLayerChange('web');
      expect(component.selectedLayerId()).toBe('web');
      expect(component.activeDiff()).toBeNull();
      expect(component.lastMergeResult()).toBeNull();
      expect(component.agentFormPath()).toBe('');
      expect(component.prFormPath()).toBe('');
      expect(component.prTitle()).toBe('');
      expect(component.prBody()).toBe('');
      expect(component.prDraft()).toBe(false);
      expect(component.prError()).toBe('');
      expect(component.createdPrs()).toEqual({});

      httpMock
        .expectOne('/api/workspaces/ws-1/worktrees?layerId=web')
        .flush(makeListResponse([makeWorktree({ path: '/srv/ws-1/web' })]));
      await flushMicrotasks();

      stateMock.selectedWorkspace.set(makeWorkspace({ id: 'ws-2', name: 'Other', layers: [] }));
      fixture.detectChanges();

      expect(component.selectedLayerId()).toBe('');
      expect(component.listResponse()).toBeNull();
      expect(component.launchedJob()).toBeNull();
      expect(component.errorMessage()).toBe('');
      expect(component.mergeConfigMap()).toEqual({});
      expect(component.forceRemoveMap()).toEqual({});
      expect(component.removeDeleteBranchMap()).toEqual({});

      httpMock
        .expectOne('/api/workspaces/ws-2/worktrees')
        .flush(makeListResponse([makeWorktree({ path: '/srv/ws-2' })]));
      await flushMicrotasks();

      stateMock.selectedWorkspace.set(null);
      fixture.detectChanges();

      expect(getEl('z-empty-state')?.textContent).toContain('Kein Projekt ausgewählt');
      expect(getEl('app-worktree-create-panel')).toBeNull();
    });
  });

  describe('create panel and inline form toggles', () => {
    it('gates create panel on workspace selection, toggles existing-branch mode, and submits creation payload', async () => {
      fixture.detectChanges();
      expect(getEl('app-worktree-create-panel')).toBeNull();

      stateMock.selectedWorkspace.set(makeWorkspace({ layers: [] }));
      fixture.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/worktrees')
        .flush(makeListResponse([makeWorktree()]));
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getEl('app-worktree-create-panel')).not.toBeNull();
      const baseRefInput = getEl<HTMLInputElement>('#wt-create-base');
      expect(baseRefInput?.disabled).toBe(false);

      component.createExisting.set(true);
      fixture.detectChanges();
      await fixture.whenStable();
      fixture.detectChanges();
      expect(baseRefInput?.disabled).toBe(true);

      component.createName.set('  feature-auth  ');
      component.createBranch.set('feat/auth');
      component.createBaseRef.set('develop');

      const createPromise = component.createWorktree();
      expect(component.creating()).toBe(true);

      const postReq = httpMock.expectOne('/api/workspaces/ws-1/worktrees');
      expect(postReq.request.method).toBe('POST');
      expect(postReq.request.body).toEqual({
        name: 'feature-auth',
        branch: 'feat/auth',
        baseRef: undefined,
        existing: true,
        layerId: undefined,
      });
      postReq.flush({
        worktree: makeWorktree({
          id: 'wt-auth',
          path: '/srv/ws-1/wt-auth',
          branch: 'feat/auth',
          isMain: false,
          isManaged: true,
        }),
      });

      await flushMicrotasks();
      httpMock
        .expectOne('/api/workspaces/ws-1/worktrees')
        .flush(makeListResponse([makeWorktree()]));

      await createPromise;
      fixture.detectChanges();
      await fixture.whenStable();
      fixture.detectChanges();

      expect(component.creating()).toBe(false);
      expect(component.createName()).toBe('');
      expect(component.createBranch()).toBe('');
      expect(component.createBaseRef()).toBe('HEAD');
      expect(component.createExisting()).toBe(false);
      expect(baseRefInput?.disabled).toBe(false);
      expect(toastMock.success).toHaveBeenCalledWith(expect.stringContaining('feat/auth'));
    });

    it('toggles inline agent form and PR form panels per worktree', async () => {
      const wtMain = makeWorktree();
      const wtFeature = makeWorktree({
        id: 'wt-feature',
        path: '/srv/ws-1/wt-auth',
        branch: 'agent/auth',
        isMain: false,
        isManaged: true,
        lastCommitMsg: 'feat: add oauth',
      });

      stateMock.selectedWorkspace.set(makeWorkspace({ layers: [] }));
      fixture.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/worktrees')
        .flush(makeListResponse([wtMain, wtFeature]));
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getEl('app-worktree-agent-form')).toBeNull();
      expect(getEl('app-worktree-pr-form')).toBeNull();

      component.toggleAgentForm(wtFeature);
      fixture.detectChanges();
      expect(component.agentFormPath()).toBe(wtFeature.path);
      expect(component.agentPrompt()).toBe('');
      expect(getEl('app-worktree-agent-form')).not.toBeNull();

      component.agentPrompt.set('Fix failing tests');
      component.toggleAgentForm(wtMain);
      fixture.detectChanges();
      expect(component.agentFormPath()).toBe(wtMain.path);
      expect(component.agentPrompt()).toBe('');

      component.toggleAgentForm(wtMain);
      fixture.detectChanges();
      expect(component.agentFormPath()).toBe('');
      expect(getEl('app-worktree-agent-form')).toBeNull();

      component.togglePrForm(wtFeature);
      fixture.detectChanges();
      expect(component.prFormPath()).toBe(wtFeature.path);
      expect(component.prTitle()).toBe('feat: add oauth');
      expect(component.prBody()).toBe('');
      expect(component.prDraft()).toBe(false);
      expect(component.prError()).toBe('');
      expect(getEl('app-worktree-pr-form')).not.toBeNull();

      component.prBody.set('Ready for review');
      component.prDraft.set(true);
      component.prError.set('Transient error');
      component.togglePrForm(wtFeature);
      fixture.detectChanges();
      expect(component.prFormPath()).toBe('');
      expect(component.prTitle()).toBe('');
      expect(component.prBody()).toBe('');
      expect(component.prDraft()).toBe(false);
      expect(component.prError()).toBe('');
      expect(getEl('app-worktree-pr-form')).toBeNull();
    });
  });

  describe('computed signals', () => {
    it('derives workspace, layer, list, branch preview, and canCreateWorktree signals reactively', async () => {
      fixture.detectChanges();

      expect(component.workspaceLayers()).toEqual([]);
      expect(component.worktrees()).toEqual([]);
      expect(component.repoPath()).toBe('');
      expect(component.managedCount()).toBe(0);
      expect(component.dirtyWorktreeCount()).toBe(0);
      expect(component.selectedLayerLabel()).toBe('Workspace-Root');
      expect(component.defaultBranchPlaceholder()).toBe('agent/feature-auth');
      expect(component.effectiveBranchPreview()).toBe('');
      expect(component.canCreateWorktree()).toBe(false);

      stateMock.selectedWorkspace.set(
        makeWorkspace({
          layers: [
            makeLayer({ id: 'backend', name: 'Backend API' }),
            makeLayer({ id: 'web', name: 'Web App', role: 'ui' }),
          ],
        }),
      );
      fixture.detectChanges();

      const wtList = [
        makeWorktree(),
        makeWorktree({
          id: 'wt-2',
          path: '/srv/ws-1/wt-2',
          branch: 'agent/api',
          isMain: false,
          isManaged: true,
          dirtyCount: 1,
        }),
      ];
      httpMock
        .expectOne('/api/workspaces/ws-1/worktrees?layerId=backend')
        .flush(
          makeListResponse(wtList, {
            repoPath: '/srv/ws-1/backend',
            managedCount: 2,
            dirtyCount: 1,
          }),
        );
      await flushMicrotasks();

      expect(component.workspaceLayers()).toHaveLength(2);
      expect(component.worktrees()).toEqual(wtList);
      expect(component.repoPath()).toBe('/srv/ws-1/backend');
      expect(component.managedCount()).toBe(2);
      expect(component.dirtyWorktreeCount()).toBe(1);
      expect(component.selectedLayerLabel()).toBe('Layer: Backend API');

      component.selectedLayerId.set('web');
      expect(component.selectedLayerLabel()).toBe('Layer: Web App');
      component.selectedLayerId.set('');
      expect(component.selectedLayerLabel()).toBe('Workspace-Root');
      component.selectedLayerId.set('missing');
      expect(component.selectedLayerLabel()).toBe('missing');

      component.createName.set('  OAuth2 Login  ');
      expect(component.defaultBranchPlaceholder()).toBe('agent/oauth2-login');
      expect(component.effectiveBranchPreview()).toBe('agent/oauth2-login');
      expect(component.canCreateWorktree()).toBe(true);

      component.createBranch.set('custom/oauth');
      expect(component.effectiveBranchPreview()).toBe('custom/oauth');

      component.creating.set(true);
      expect(component.canCreateWorktree()).toBe(false);

      component.creating.set(false);
      component.createName.set('   ');
      expect(component.canCreateWorktree()).toBe(false);
    });

    it('derives provider, active agent models, and form state computed signals', async () => {
      stateMock.selectedWorkspace.set(makeWorkspace({ defaultProvider: 'claude', layers: [] }));
      fixture.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/worktrees')
        .flush(makeListResponse([]));
      await flushMicrotasks();

      expect(component.availableProviders()).toHaveLength(2);
      expect(component.defaultProviderLabel()).toBe('claude');
      expect(component.activeAgentModels()).toEqual([{ id: 'sonnet-4', label: 'Sonnet 4' }]);

      component.agentModel.set('sonnet-4');
      component.onAgentProviderChange('codex');
      expect(component.agentProvider()).toBe('codex');
      expect(component.agentModel()).toBe('');
      expect(component.activeAgentModels()).toEqual([{ id: 'o3', label: 'o3' }]);

      component.agentPrompt.set('Audit security');
      component.agentModel.set('o3');
      component.agentEffort.set('high');
      expect(component.agentFormState()).toEqual({
        prompt: 'Audit security',
        provider: 'codex',
        model: 'o3',
        effort: 'high',
      });

      component.prTitle.set('feat: harden auth');
      component.prBody.set('Adds strict validation');
      component.prDraft.set(true);
      expect(component.prFormState()).toEqual({
        title: 'feat: harden auth',
        body: 'Adds strict validation',
        draft: true,
      });

      component.onAgentProviderChange('');
      stateMock.selectedWorkspace.set(
        makeWorkspace({ id: 'ws-2', defaultProvider: '', layers: [] }),
      );
      fixture.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-2/worktrees')
        .flush(makeListResponse([]));
      await flushMicrotasks();

      expect(component.defaultProviderLabel()).toBe('codex');
      expect(component.activeAgentModels()).toEqual([{ id: 'o3', label: 'o3' }]);
    });
  });
});
