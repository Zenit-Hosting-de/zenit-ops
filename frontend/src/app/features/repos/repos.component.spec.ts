import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { computed, signal } from '@angular/core';
import type { Signal, WritableSignal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { of } from 'rxjs';
import type { Observable } from 'rxjs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZDialog, ZToast } from 'zenit-ui';
import type { ZConfirmConfig } from 'zenit-ui';
import type {
  GitActionResult,
  HarnessResult,
  Job,
  LayerConfig,
  LayerRepoStatus,
  ProjectScript,
  RepoStatus,
  ScriptRunResult,
  Workspace,
  WorkspaceRuntimeState,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import type { ExtendedDiffReviewReport } from './repos-ui.util';
import { ReposComponent } from './repos.component';

interface MockToast {
  readonly show: ReturnType<typeof vi.fn<(text: string) => number>>;
  readonly success: ReturnType<typeof vi.fn<(text: string) => number>>;
  readonly error: ReturnType<typeof vi.fn<(text: string) => number>>;
}

interface MockDialog {
  readonly confirm: ReturnType<typeof vi.fn<(config: ZConfirmConfig) => Observable<boolean>>>;
}

interface MockWorkstationState {
  readonly workspaces: WritableSignal<Workspace[]>;
  readonly selectedWorkspaceId: WritableSignal<string>;
  readonly selectedWorkspace: Signal<Workspace | null>;
  readonly selectedWorkspaceIdResolved: Signal<string>;
  readonly refreshWorkspaces: ReturnType<typeof vi.fn<() => Promise<void>>>;
  readonly selectWorkspace: ReturnType<typeof vi.fn<(id: string) => void>>;
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: `/srv/${id}`,
    group: 'Core',
    defaultProvider: 'claude-code',
    createdAt: '2026-12-01T00:00:00Z',
    hasHarness: true,
    hasAgentDir: true,
    hasClaudeDir: true,
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'layer-api',
    name: 'API',
    role: 'backend',
    path: 'services/api',
    provider: 'claude-code',
    triggers: ['layer-web'],
    canRequest: [],
    requireApproval: false,
    maxHops: 3,
    ...overrides,
  };
}

function makeRepoStatus(overrides: Partial<RepoStatus> = {}): RepoStatus {
  return {
    isGitRepo: true,
    branch: 'main',
    shortStatus: ' M main.go',
    changedFiles: [{ status: 'M', path: 'main.go' }],
    clean: false,
    lastCommit: {
      hash: 'commit-hash-full-01',
      short: 'rev0001',
      subject: 'feat: initial commit',
      author: 'Dev',
      date: '2026-12-27T10:00:00Z',
    },
    ...overrides,
  };
}

function makeLayerRepoStatus(overrides: Partial<LayerRepoStatus> = {}): LayerRepoStatus {
  return {
    layer: makeLayer(),
    resolvedPath: '/srv/ws-1/services/api',
    hasHarness: true,
    hasClaudeDir: false,
    git: makeRepoStatus(),
    ...overrides,
  };
}

function makeDiffReport(
  overrides: Partial<ExtendedDiffReviewReport> = {},
): ExtendedDiffReviewReport {
  return {
    workspaceId: 'ws-1',
    scannedRepos: 1,
    changedFiles: 2,
    additions: 15,
    deletions: 3,
    criticalCount: 0,
    warningCount: 0,
    infoCount: 0,
    safeToCommit: true,
    suggestedCommit: 'feat(repos): refine workspace status view',
    findings: [],
    scannedAt: '2026-12-27T12:00:00Z',
    scope: 'working',
    ...overrides,
  };
}

function makeScript(overrides: Partial<ProjectScript> = {}): ProjectScript {
  return {
    id: 'script-build',
    layerId: 'layer-api',
    layerName: 'API',
    repoPath: '/srv/ws-1',
    source: 'go',
    name: 'Build',
    command: 'go build ./...',
    description: 'Compiles backend binary',
    ...overrides,
  };
}

function makeScriptResult(overrides: Partial<ScriptRunResult> = {}): ScriptRunResult {
  return {
    scriptId: 'script-build',
    name: 'Build',
    command: 'go build ./...',
    repoPath: '/srv/ws-1',
    ok: true,
    exitCode: 0,
    durationSec: 1.5,
    output: 'build ok',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('ReposComponent', () => {
  let fixture: ComponentFixture<ReposComponent>;
  let component: ReposComponent;
  let httpMock: HttpTestingController;
  let toastMock: MockToast;
  let dialogMock: MockDialog;
  let stateMock: MockWorkstationState;

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    (fixture.nativeElement as HTMLElement).querySelector<T>(selector);

  const getAll = <T extends HTMLElement>(selector: string): T[] =>
    Array.from((fixture.nativeElement as HTMLElement).querySelectorAll<T>(selector));

  const hostText = (): string => (fixture.nativeElement as HTMLElement).textContent ?? '';

  function flushWorkspaceLoads(
    workspaceId: string,
    payload: {
      git?: RepoStatus;
      repos?: LayerRepoStatus[];
      scripts?: ProjectScript[];
    } = {},
  ): void {
    const gitReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/git/status`);
    expect(gitReq.request.method).toBe('GET');
    gitReq.flush(payload.git ?? makeRepoStatus());

    const multiReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/multi-git`);
    expect(multiReq.request.method).toBe('GET');
    multiReq.flush({ repos: payload.repos ?? [] });

    const scriptsReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/scripts`);
    expect(scriptsReq.request.method).toBe('GET');
    scriptsReq.flush({ scripts: payload.scripts ?? [] });
  }

  async function initWithWorkspace(
    workspace: Workspace = makeWorkspace(),
    payload: {
      git?: RepoStatus;
      repos?: LayerRepoStatus[];
      scripts?: ProjectScript[];
    } = {},
  ): Promise<void> {
    stateMock.workspaces.set([workspace]);
    fixture.detectChanges();

    flushWorkspaceLoads(workspace.id, payload);
    await flushMicrotasks();
    fixture.detectChanges();
  }

  beforeEach(async () => {
    toastMock = {
      show: vi.fn<(text: string) => number>(() => 1),
      success: vi.fn<(text: string) => number>(() => 1),
      error: vi.fn<(text: string) => number>(() => 1),
    };

    dialogMock = {
      confirm: vi.fn<(config: ZConfirmConfig) => Observable<boolean>>(() => of(false)),
    };

    const workspaces = signal<Workspace[]>([]);
    const selectedWorkspaceId = signal<string>('');
    const selectedWorkspace = computed<Workspace | null>(() => {
      const id = selectedWorkspaceId();
      const list = workspaces();
      if (!list.length) return null;
      return list.find((ws) => ws.id === id) ?? list[0];
    });
    const selectedWorkspaceIdResolved = computed<string>(() => selectedWorkspace()?.id ?? '');

    stateMock = {
      workspaces,
      selectedWorkspaceId,
      selectedWorkspace,
      selectedWorkspaceIdResolved,
      refreshWorkspaces: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
      selectWorkspace: vi.fn<(id: string) => void>((id: string) => {
        selectedWorkspaceId.set(id);
      }),
    };

    await TestBed.configureTestingModule({
      imports: [ReposComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ZToast, useValue: toastMock },
        { provide: ZDialog, useValue: dialogMock },
        { provide: WorkstationStateService, useValue: stateMock },
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(ReposComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    httpMock.verify();
    vi.restoreAllMocks();
  });

  describe('creation and empty state', () => {
    it('creates component, renders empty state, and skips API calls without a workspace', () => {
      fixture.detectChanges();

      expect(component).toBeTruthy();
      expect(getEl('z-page-header')).not.toBeNull();
      expect(hostText()).toContain('Noch keine Workspaces vorhanden.');
      expect(getEl('.repos-hub-banner')).toBeNull();
      expect(stateMock.selectedWorkspace()).toBeNull();
      expect(stateMock.selectedWorkspaceIdResolved()).toBe('');
      expect(component.diffScope()).toBe('working');
      expect(component.gitStatus()).toBeNull();
      expect(component.multiRepos()).toEqual([]);
      expect(component.projectScripts()).toEqual([]);
      expect(component.adding()).toBe(false);
      expect(component.scanningDiff()).toBe(false);
      expect(component.launchingAIReview()).toBe(false);
      expect(component.runningScriptId()).toBeNull();
      httpMock.expectNone('/api/workspaces/ws-1/git/status');
      httpMock.expectNone('/api/workspaces/ws-1/multi-git');
      httpMock.expectNone('/api/workspaces/ws-1/scripts');
    });
  });

  describe('workspace loading and computed selection state', () => {
    it('resolves selected workspace via computed signals and renders git, multi-repo, and script data', async () => {
      const ws = makeWorkspace({
        id: 'ws-1',
        name: 'Alpha Platform',
        needsAgentMigration: true,
        layers: [makeLayer({ id: 'layer-api', name: 'API' }), makeLayer({ id: 'layer-web', name: 'Web' })],
      });
      const multiRepos: LayerRepoStatus[] = [
        makeLayerRepoStatus({
          layer: makeLayer({ id: 'layer-api', name: 'API', role: 'backend' }),
          hasHarness: true,
        }),
        makeLayerRepoStatus({
          layer: makeLayer({ id: 'layer-web', name: 'Web', role: 'frontend', triggers: [] }),
          hasHarness: false,
          git: makeRepoStatus({ isGitRepo: false, branch: '', changedFiles: [], clean: true }),
        }),
      ];
      const scripts: ProjectScript[] = [
        makeScript({ id: 'script-build', name: 'Build', command: 'go build ./...' }),
      ];

      await initWithWorkspace(ws, {
        git: makeRepoStatus({ branch: 'develop' }),
        repos: multiRepos,
        scripts,
      });

      expect(stateMock.selectedWorkspace()?.id).toBe('ws-1');
      expect(stateMock.selectedWorkspaceIdResolved()).toBe('ws-1');
      expect(getEl('.repos-hub-banner')).not.toBeNull();
      expect(hostText()).toContain('Alpha Platform');
      expect(hostText()).toContain('2 Repos');
      expect(hostText()).toContain('Migration empfohlen');
      expect(hostText()).toContain('develop');
      expect(hostText()).toContain('main.go');
      expect(hostText()).toContain('1 Skripte');
      expect(hostText()).toContain('go build ./...');
      expect(component.gitStatus()?.branch).toBe('develop');
      expect(component.multiRepos().length).toBe(2);
      expect(component.projectScripts().length).toBe(1);
    });

    it('resets transient state and reloads when switching to another workspace', async () => {
      const ws1 = makeWorkspace({ id: 'ws-1', name: 'Alpha' });
      const ws2 = makeWorkspace({ id: 'ws-2', name: 'Beta' });

      stateMock.workspaces.set([ws1, ws2]);
      fixture.detectChanges();
      flushWorkspaceLoads('ws-1', { scripts: [makeScript()] });
      await flushMicrotasks();

      component.wipMessage.set('feat: pending commit');
      component.diffReview.set(makeDiffReport());
      component.diffReviewError.set('old error');
      component.scanningDiff.set(true);
      component.scriptResult.set(makeScriptResult());
      component.runningScriptId.set('script-build');

      stateMock.selectWorkspace('ws-2');
      fixture.detectChanges();

      expect(stateMock.selectedWorkspaceIdResolved()).toBe('ws-2');
      expect(component.wipMessage()).toBe('');
      expect(component.diffReview()).toBeNull();
      expect(component.diffReviewError()).toBe('');
      expect(component.scanningDiff()).toBe(false);
      expect(component.scriptResult()).toBeNull();
      expect(component.runningScriptId()).toBeNull();

      flushWorkspaceLoads('ws-2', {
        git: makeRepoStatus({ branch: 'release', clean: true, changedFiles: [] }),
        scripts: [],
      });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.gitStatus()?.branch).toBe('release');
      expect(component.projectScripts()).toEqual([]);
      expect(hostText()).toContain('Working Tree sauber');
      expect(hostText()).toContain('Keine Projekt-Skripte');
    });

    it('clears workspace-scoped signals when workspaces list becomes empty', async () => {
      await initWithWorkspace(makeWorkspace(), {
        repos: [makeLayerRepoStatus()],
        scripts: [makeScript()],
      });

      component.diffOutput.set('diff --git a/main.go b/main.go');
      component.wipMessage.set('wip');
      component.diffReview.set(makeDiffReport());
      component.diffReviewError.set('err');
      component.scriptsError.set('script err');
      component.loadingScripts.set(true);
      component.runningScriptId.set('script-build');
      component.scriptResult.set(makeScriptResult());

      stateMock.workspaces.set([]);
      fixture.detectChanges();

      expect(stateMock.selectedWorkspace()).toBeNull();
      expect(stateMock.selectedWorkspaceIdResolved()).toBe('');
      expect(component.gitStatus()).toBeNull();
      expect(component.multiRepos()).toEqual([]);
      expect(component.diffOutput()).toBe('');
      expect(component.wipMessage()).toBe('');
      expect(component.diffReview()).toBeNull();
      expect(component.diffReviewError()).toBe('');
      expect(component.scanningDiff()).toBe(false);
      expect(component.projectScripts()).toEqual([]);
      expect(component.scriptsError()).toBe('');
      expect(component.loadingScripts()).toBe(false);
      expect(component.runningScriptId()).toBeNull();
      expect(component.scriptResult()).toBeNull();
    });

    it('handles HTTP errors during workspace loads and non-git repository status', async () => {
      stateMock.workspaces.set([makeWorkspace({ id: 'ws-1', name: 'Broken' })]);
      fixture.detectChanges();

      httpMock
        .expectOne('/api/workspaces/ws-1/git/status')
        .flush({ error: 'git failed' }, { status: 500, statusText: 'Server Error' });
      httpMock
        .expectOne('/api/workspaces/ws-1/multi-git')
        .flush({ error: 'multi failed' }, { status: 500, statusText: 'Server Error' });
      httpMock
        .expectOne('/api/workspaces/ws-1/scripts')
        .flush({ error: 'Skript-Scan fehlgeschlagen' }, { status: 500, statusText: 'Server Error' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.gitStatus()).toBeNull();
      expect(component.multiRepos()).toEqual([]);
      expect(component.loadingMulti()).toBe(false);
      expect(component.projectScripts()).toEqual([]);
      expect(component.loadingScripts()).toBe(false);
      expect(component.scriptsError()).toBe('Skript-Scan fehlgeschlagen');
      expect(hostText()).toContain('Projekt-Skripte konnten nicht geladen werden');

      const loadPromise = component.loadGit('ws-1');
      httpMock
        .expectOne('/api/workspaces/ws-1/git/status')
        .flush(makeRepoStatus({ isGitRepo: false, branch: '', changedFiles: [] }));
      await loadPromise;
      fixture.detectChanges();

      expect(hostText()).toContain('Kein Git-Repository erkannt');
    });
  });

  describe('workspace and harness actions', () => {
    beforeEach(() => {
      fixture.detectChanges();
    });

    it('rejects empty workspace path without issuing an HTTP request', async () => {
      component.newName = 'No Path';
      component.newPath = '   ';

      await component.addWorkspace();

      expect(toastMock.error).toHaveBeenCalledWith(
        'Bitte einen gültigen lokalen Ordnerpfad angeben.',
      );
      expect(component.adding()).toBe(false);
      httpMock.expectNone('/api/workspaces');
    });

    it('adds a trimmed workspace, refreshes state, selects it, and clears form inputs', async () => {
      component.newName = '  New Repo  ';
      component.newPath = '  /srv/new-repo  ';
      component.newGroup = '   ';
      component.newProvider = 'codex';

      const created = makeWorkspace({ id: 'ws-new', name: 'New Repo', path: '/srv/new-repo' });
      const promise = component.addWorkspace();

      expect(component.adding()).toBe(true);
      const req = httpMock.expectOne('/api/workspaces');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        name: 'New Repo',
        path: '/srv/new-repo',
        group: 'Default',
        defaultProvider: 'codex',
      });
      req.flush(created);

      await promise;

      expect(component.adding()).toBe(false);
      expect(component.newName).toBe('');
      expect(component.newPath).toBe('');
      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(stateMock.selectWorkspace).toHaveBeenCalledWith('ws-new');
      expect(toastMock.success).toHaveBeenCalledWith('Workspace „New Repo“ hinzugefügt.');
    });

    it('reports backend error and resets adding flag when addWorkspace fails', async () => {
      component.newPath = '/srv/bad';
      const promise = component.addWorkspace();

      httpMock
        .expectOne('/api/workspaces')
        .flush({ error: 'Pfad existiert nicht' }, { status: 400, statusText: 'Bad Request' });

      await promise;

      expect(component.adding()).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('Pfad existiert nicht');
    });

    it('skips deletion when confirmation dialog is canceled', async () => {
      const ws = makeWorkspace({ id: 'ws-1', name: 'Alpha' });
      dialogMock.confirm.mockReturnValueOnce(of(false));

      await component.removeWorkspace(ws);

      expect(dialogMock.confirm).toHaveBeenCalledTimes(1);
      httpMock.expectNone('/api/workspaces/ws-1');
    });

    it('deletes workspace when confirmation dialog emits true', async () => {
      const ws = makeWorkspace({ id: 'ws-1', name: 'Alpha' });
      dialogMock.confirm.mockReturnValueOnce(of(true));

      const promise = component.removeWorkspace(ws);
      await Promise.resolve();
      const req = httpMock.expectOne('/api/workspaces/ws-1');
      expect(req.request.method).toBe('DELETE');
      req.flush({ deleted: 'ws-1' });

      await promise;

      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(toastMock.show).toHaveBeenCalledWith(
        'Workspace „Alpha“ aus Konfiguration entfernt (Dateien bleiben erhalten).',
      );
    });

    it('runs workspace and layer harness setup and stores lastHarnessResult', async () => {
      const ws = makeWorkspace({ id: 'ws-1', name: 'Alpha' });
      const harnessRes: HarnessResult = {
        workspacePath: '/srv/ws-1',
        created: ['.agent/AGENTS.md'],
        updated: [],
        skipped: ['.agent/rules'],
        claudeProtected: true,
      };

      const wsPromise = component.runHarnessSetup(ws);
      const harnessReq = httpMock.expectOne('/api/workspaces/ws-1/harness');
      expect(harnessReq.request.method).toBe('POST');
      harnessReq.flush(harnessRes);

      await flushMicrotasks();
      httpMock.expectOne('/api/workspaces/ws-1/multi-git').flush({ repos: [] });
      await wsPromise;
      fixture.detectChanges();

      expect(component.lastHarnessResult()).toEqual(harnessRes);
      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(toastMock.success).toHaveBeenCalledWith('Harness (.agent/) für „Alpha“ eingerichtet.');
      expect(hostText()).toContain('1-Klick Harness-Setup abgeschlossen');
      expect(hostText()).toContain('.agent/AGENTS.md');

      const layerPromise = component.runLayerHarnessSetup('ws-1', 'layer-api', 'API');
      expect(component.settingUpLayer()).toBe('layer-api');
      const layerReq = httpMock.expectOne('/api/workspaces/ws-1/layers/layer-api/harness');
      expect(layerReq.request.method).toBe('POST');
      layerReq.flush(harnessRes);

      await flushMicrotasks();
      httpMock.expectOne('/api/workspaces/ws-1/multi-git').flush({ repos: [] });
      await layerPromise;

      expect(component.settingUpLayer()).toBeNull();
      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(2);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Harness (.agent/) für Repo „API“ eingerichtet.',
      );
    });
  });

  describe('git actions, diff scope filter, and pre-commit review', () => {
    beforeEach(async () => {
      await initWithWorkspace(makeWorkspace({ id: 'ws-1', name: 'Alpha' }));
    });

    it('loads file diff and falls back when diff response is empty', async () => {
      const diffPromise = component.loadDiff('ws-1', 'src/app.ts');
      const req = httpMock.expectOne('/api/workspaces/ws-1/git/diff?file=src%2Fapp.ts');
      expect(req.request.method).toBe('GET');
      req.flush({ diff: '', file: 'src/app.ts' });

      await diffPromise;
      fixture.detectChanges();

      expect(component.diffOutput()).toBe('Keine uncommitteten Diff-Änderungen vorhanden.');
      expect(getEl('.ops-code-box')?.textContent).toContain(
        'Keine uncommitteten Diff-Änderungen vorhanden.',
      );
    });

    it('executes WIP commit, clears message, reloads git status, and surfaces action error output', async () => {
      component.wipMessage.set('  chore: save work  ');
      const wipRes: GitActionResult = { action: 'wip', success: true, output: 'committed rev0002' };

      const wipPromise = component.runGitAction('wip');
      const wipReq = httpMock.expectOne('/api/workspaces/ws-1/git/wip');
      expect(wipReq.request.method).toBe('POST');
      expect(wipReq.request.body).toEqual({ message: 'chore: save work' });
      wipReq.flush(wipRes);

      await flushMicrotasks();
      httpMock.expectOne('/api/workspaces/ws-1/git/status').flush(makeRepoStatus({ clean: true, changedFiles: [] }));
      await flushMicrotasks();
      httpMock.expectOne('/api/workspaces/ws-1/multi-git').flush({ repos: [] });
      await wipPromise;

      expect(component.wipMessage()).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith('Git wip: committed rev0002');

      const pullPromise = component.runGitAction('pull');
      httpMock
        .expectOne('/api/workspaces/ws-1/git/pull')
        .flush(
          { output: 'fatal: divergent branches' },
          { status: 500, statusText: 'Server Error' },
        );
      await pullPromise;

      expect(toastMock.error).toHaveBeenCalledWith('fatal: divergent branches');
    });

    it('updates diffScope filter without scanning when no review exists, then rescans on scope change', async () => {
      component.onDiffScopeChange('staged');
      expect(component.diffScope()).toBe('staged');
      httpMock.expectNone('/api/workspaces/ws-1/review/diff?scope=staged');

      const scanPromise = component.scanDiffReview('ws-1');
      expect(component.scanningDiff()).toBe(true);
      const scanReq = httpMock.expectOne('/api/workspaces/ws-1/review/diff?scope=staged');
      expect(scanReq.request.method).toBe('GET');
      scanReq.flush(
        makeDiffReport({
          scope: '',
          safeToCommit: false,
          criticalCount: 1,
          warningCount: 1,
          infoCount: 1,
          findings: [
            {
              severity: 'critical',
              category: 'secret',
              repo: 'zenit-ops',
              file: '.env',
              line: 3,
              message: 'Secret detected',
              snippet: 'API_KEY=redacted',
            },
            {
              severity: 'warning',
              category: 'debug',
              repo: 'zenit-ops',
              file: 'main.go',
              message: 'Debug log found',
            },
            {
              severity: 'info',
              category: 'quality',
              repo: 'zenit-ops',
              file: 'README.md',
              message: 'Consider updating docs',
            },
          ],
        }),
      );

      await scanPromise;
      fixture.detectChanges();

      expect(component.scanningDiff()).toBe(false);
      expect(component.diffReview()?.scope).toBe('staged');
      expect(getEl('.repos-summary-bar')?.textContent).toContain('Kritische Funde!');
      expect(getEl('.repos-commit-box')).not.toBeNull();
      expect(getAll('.repos-finding').length).toBe(3);
      expect(getEl('.repos-finding--critical')).not.toBeNull();
      expect(getEl('.repos-finding--warning')).not.toBeNull();
      expect(getEl('.repos-finding--info')).not.toBeNull();
      expect(toastMock.error).toHaveBeenCalledWith(
        'Diff (Nur Gestaged (--cached)) geprüft — 1 kritische Funde erkannt!',
      );

      component.onDiffScopeChange('working');
      const rescanReq = httpMock.expectOne('/api/workspaces/ws-1/review/diff?scope=working');
      rescanReq.flush(makeDiffReport({ scope: 'working', safeToCommit: true, findings: [] }));
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.diffScope()).toBe('working');
      expect(component.diffReview()?.safeToCommit).toBe(true);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Diff (Arbeitsverzeichnis) geprüft — bereit für Commit.',
      );
    });

    it('ignores stale diff review responses after workspace switch', async () => {
      const scanPromise = component.scanDiffReview('ws-1');
      const staleReq = httpMock.expectOne('/api/workspaces/ws-1/review/diff?scope=working');

      stateMock.workspaces.set([makeWorkspace({ id: 'ws-2', name: 'Beta' })]);
      fixture.detectChanges();
      flushWorkspaceLoads('ws-2');

      staleReq.flush(makeDiffReport({ workspaceId: 'ws-1' }));
      await scanPromise;
      await flushMicrotasks();

      expect(component.diffReview()).toBeNull();
      expect(component.scanningDiff()).toBe(false);
    });

    it('applies suggested commit message and launches AI deep review navigation', async () => {
      component.applySuggestedCommit('   ');
      expect(component.wipMessage()).toBe('');

      component.applySuggestedCommit('  feat(repos): add spec  ');
      expect(component.wipMessage()).toBe('feat(repos): add spec');
      expect(toastMock.success).toHaveBeenCalledWith(
        'Commit-Nachricht ins Commit-Feld übernommen.',
      );

      const router = TestBed.inject(Router);
      const navigateSpy = vi.spyOn(router, 'navigate').mockResolvedValue(true);
      component.diffScope.set('staged');

      const job: Job = {
        id: 'job-1',
        workspaceId: 'ws-1',
        workspacePath: '/srv/ws-1',
        provider: 'claude-code',
        agentName: 'reviewer',
        mode: 'review',
        prompt: 'Review staged diff',
        status: 'RUNNING',
        createdAt: '2026-12-27T12:00:00Z',
      };
      const runtime: WorkspaceRuntimeState = {
        workspaceId: 'ws-1',
        status: 'RUNNING',
        queue: [],
      };

      const aiPromise = component.launchAIDiffReview('ws-1');
      expect(component.launchingAIReview()).toBe(true);
      const req = httpMock.expectOne('/api/workspaces/ws-1/review/ai');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ scope: 'staged' });
      req.flush({ job, report: makeDiffReport({ scope: '' }), runtime });

      await aiPromise;

      expect(component.launchingAIReview()).toBe(false);
      expect(component.diffReview()?.scope).toBe('staged');
      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(navigateSpy).toHaveBeenCalledWith(['/mission-control']);
      expect(toastMock.success).toHaveBeenCalledWith(
        'KI Deep-Review gestartet — Weiterleitung zu Mission Control.',
      );
    });
  });

  describe('project scripts runner', () => {
    it('runs scripts for success and failure results and ignores stale script list responses', async () => {
      const buildScript = makeScript({ id: 'script-build', name: 'Build' });
      const testScript = makeScript({ id: 'script-test', name: 'Test', command: 'go test ./...' });
      await initWithWorkspace(makeWorkspace({ id: 'ws-1', name: 'Alpha' }), {
        scripts: [buildScript, testScript],
      });

      const okPromise = component.runProjectScript('ws-1', buildScript);
      expect(component.runningScriptId()).toBe('script-build');
      const okReq = httpMock.expectOne('/api/workspaces/ws-1/scripts/run');
      expect(okReq.request.method).toBe('POST');
      expect(okReq.request.body).toEqual({ scriptId: 'script-build' });
      okReq.flush(makeScriptResult({ ok: true, exitCode: 0, durationSec: 1.5, output: 'all good' }));

      await okPromise;
      fixture.detectChanges();

      expect(component.runningScriptId()).toBeNull();
      expect(getEl('.repos-script-out--ok')).not.toBeNull();
      expect(hostText()).toContain('all good');
      expect(toastMock.success).toHaveBeenCalledWith('Skript „Build“ erfolgreich (1,50\u00a0s).');

      const failPromise = component.runProjectScript('ws-1', testScript);
      httpMock.expectOne('/api/workspaces/ws-1/scripts/run').flush(
        makeScriptResult({
          scriptId: 'script-test',
          name: 'Test',
          command: 'go test ./...',
          ok: false,
          exitCode: 2,
          output: 'FAIL',
        }),
      );

      await failPromise;
      fixture.detectChanges();

      expect(component.runningScriptId()).toBeNull();
      expect(getEl('.repos-script-out--fail')).not.toBeNull();
      expect(toastMock.error).toHaveBeenCalledWith('Skript „Test“ fehlgeschlagen (Exit 2).');

      const staleScriptsPromise = component.loadProjectScripts('ws-1');
      const staleReq = httpMock.expectOne('/api/workspaces/ws-1/scripts');

      stateMock.workspaces.set([makeWorkspace({ id: 'ws-2', name: 'Beta' })]);
      fixture.detectChanges();
      flushWorkspaceLoads('ws-2', { scripts: [] });

      staleReq.flush({ scripts: [buildScript] });
      await staleScriptsPromise;
      await flushMicrotasks();

      expect(component.projectScripts()).toEqual([]);
      expect(component.loadingScripts()).toBe(false);
    });
  });
});
