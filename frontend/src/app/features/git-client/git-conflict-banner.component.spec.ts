import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type { ZToastOptions } from 'zenit-ui';
import { GitClientApiService } from '../../core/git-client-api.service';
import type {
  ConflictDetail,
  GitActionResult,
  GitFileChange,
  SaveConflictResult,
  WorkingTreeStatus,
} from '../../core/git-client.models';
import type { Job, LayerConfig, WorkspaceRuntimeState } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { buildConflictResolutionPrompt } from './git-client-ui.util';
import { GitConflictBannerComponent } from './git-conflict-banner.component';

interface MockWorkstationStateService {
  readonly refreshWorkspaces: ReturnType<typeof vi.fn<() => Promise<void>>>;
}

interface MockToast {
  readonly success: ReturnType<typeof vi.fn<(text: string, optionen?: ZToastOptions) => number>>;
  readonly error: ReturnType<typeof vi.fn<(text: string, optionen?: ZToastOptions) => number>>;
}

interface BannerInputs {
  readonly workspaceId?: string;
  readonly layerId?: string;
  readonly layerLabel?: string;
  readonly status?: WorkingTreeStatus | null;
}

function makeFileChange(
  overrides: Partial<GitFileChange> & Pick<GitFileChange, 'path'>,
): GitFileChange {
  return {
    indexStatus: 'U',
    worktreeStatus: 'U',
    staged: false,
    unstaged: false,
    untracked: false,
    conflicted: true,
    ...overrides,
  };
}

function makeStatus(overrides: Partial<WorkingTreeStatus> = {}): WorkingTreeStatus {
  return {
    repoPath: '/repo/zenit-ops',
    isGitRepo: true,
    branch: 'feat/conflict-ui',
    ahead: 0,
    behind: 0,
    clean: false,
    staged: [],
    unstaged: [],
    untracked: [],
    conflicted: [makeFileChange({ path: 'src/app.ts' })],
    files: [],
    ...overrides,
  };
}

function makeConflictDetail(overrides: Partial<ConflictDetail> = {}): ConflictDetail {
  return {
    path: 'src/app.ts',
    base: 'const value = 0;',
    ours: 'const value = 1;',
    theirs: 'const value = 2;',
    working: '<<<<<<< HEAD\nconst value = 1;\n=======\nconst value = 2;\n>>>>>>> feat/incoming',
    hasBase: true,
    hasOurs: true,
    hasTheirs: true,
    inProgressOp: 'merge',
    conflictType: 'both modified',
    ...overrides,
  };
}

function makeJob(overrides: Partial<Job> = {}): Job {
  return {
    id: 'job-1',
    workspaceId: 'ws-1',
    workspacePath: '/repo/zenit-ops',
    provider: 'claude',
    agentName: 'git-conflict-resolver',
    mode: 'task',
    prompt: 'resolve',
    status: 'QUEUED',
    createdAt: '2026-12-27T12:00:00Z',
    ...overrides,
  };
}

function makeLayer(id = 'frontend'): LayerConfig {
  return {
    id,
    name: 'Frontend',
    path: 'frontend',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 1,
  };
}

function makeRuntime(workspaceId = 'ws-1'): WorkspaceRuntimeState {
  return {
    workspaceId,
    status: 'RUNNING',
    queue: [],
  };
}

async function flushMicrotasks(turns = 6): Promise<void> {
  for (let i = 0; i < turns; i += 1) {
    await Promise.resolve();
  }
}

function normalizedText(el: Element | null | undefined): string {
  return (el?.textContent ?? '').replace(/\s+/g, ' ').trim();
}

describe('GitConflictBannerComponent', () => {
  let fixture: ComponentFixture<GitConflictBannerComponent> | null = null;
  let component: GitConflictBannerComponent;
  let httpMock: HttpTestingController;
  let gitApi: GitClientApiService;
  let router: Router;
  let stateMock: MockWorkstationStateService;
  let toastMock: MockToast;

  function activeFixture(): ComponentFixture<GitConflictBannerComponent> {
    if (!fixture) {
      throw new Error('Expected fixture to be initialized');
    }
    return fixture;
  }

  function host(): HTMLElement {
    return activeFixture().nativeElement as HTMLElement;
  }

  function mount(inputs: BannerInputs = {}): GitConflictBannerComponent {
    const created = TestBed.createComponent(GitConflictBannerComponent);
    fixture = created;
    component = created.componentInstance;

    created.componentRef.setInput('workspaceId', inputs.workspaceId ?? 'ws-1');
    if (inputs.layerId !== undefined) {
      created.componentRef.setInput('layerId', inputs.layerId);
    }
    if (inputs.layerLabel !== undefined) {
      created.componentRef.setInput('layerLabel', inputs.layerLabel);
    }
    created.componentRef.setInput('status', inputs.status === undefined ? makeStatus() : inputs.status);
    created.detectChanges();
    return component;
  }

  function findButton(container: ParentNode, label: string): HTMLButtonElement | undefined {
    return Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
      (btn.textContent ?? '').includes(label),
    );
  }

  function getHeaderButtons(): HTMLButtonElement[] {
    const header = host().querySelector('.gcb-head');
    return header ? Array.from(header.querySelectorAll<HTMLButtonElement>('button')) : [];
  }

  function getRows(): HTMLElement[] {
    return Array.from(host().querySelectorAll<HTMLElement>('.gcb-row'));
  }

  function getEditor(): HTMLElement | null {
    return host().querySelector<HTMLElement>('.gcb-editor');
  }

  function getResolvedTextarea(): HTMLTextAreaElement | null {
    return host().querySelector<HTMLTextAreaElement>('textarea.gcb-resolved-textarea');
  }

  async function openEditorAndFlush(
    path: string,
    detail: ConflictDetail,
    expectedUrl: string,
  ): Promise<void> {
    const togglePromise = component.toggleThreeWayEditor(path);
    activeFixture().detectChanges();

    const req = httpMock.expectOne(expectedUrl);
    expect(req.request.method).toBe('GET');
    req.flush(detail);

    await togglePromise;
    activeFixture().detectChanges();
    await flushMicrotasks();
    activeFixture().detectChanges();
  }

  beforeEach(async () => {
    stateMock = {
      refreshWorkspaces: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
    };
    toastMock = {
      success: vi.fn<(text: string, optionen?: ZToastOptions) => number>(() => 1),
      error: vi.fn<(text: string, optionen?: ZToastOptions) => number>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [GitConflictBannerComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: WorkstationStateService, useValue: stateMock },
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    gitApi = TestBed.inject(GitClientApiService);
    router = TestBed.inject(Router);
  });

  afterEach(() => {
    httpMock.verify();
    fixture?.destroy();
    fixture = null;
    vi.restoreAllMocks();
  });

  describe('visibility, conflict titles, opLabel, and canSkipOp', () => {
    it('stays hidden when status is null', () => {
      mount({ status: null });

      expect(host().querySelector('.gcb-banner')).toBeNull();
      expect(host().querySelector('[role="alert"]')).toBeNull();
      expect(getRows()).toHaveLength(0);
      expect(getEditor()).toBeNull();
    });

    it('renders fallback conflict title without op badge or skip button when no operation is active', () => {
      mount({
        status: makeStatus({
          inProgressOp: undefined,
          conflicted: [
            makeFileChange({ path: 'src/a.ts' }),
            makeFileChange({ path: 'src/b.ts' }),
          ],
        }),
      });

      const banner = host().querySelector('.gcb-banner');
      expect(banner).not.toBeNull();
      expect(banner?.getAttribute('role')).toBe('alert');
      expect(normalizedText(host().querySelector('.gcb-head .title-sm'))).toBe(
        'Dateikonflikte im Arbeitsverzeichnis erkannt',
      );
      expect(host().textContent).not.toContain('aktiv');
      expect(host().textContent).toContain('2 Konfliktdatei(en)');
      expect(findButton(host(), 'Überspringen (--skip)')).toBeUndefined();
      expect(findButton(host(), 'Fortsetzen (--continue)')).toBeDefined();
      expect(findButton(host(), 'Abbrechen (--abort)')).toBeDefined();
      expect(host().querySelector('z-alert')).toBeNull();
      expect(getRows()).toHaveLength(2);
    });

    it('renders conflictBannerTitle, opLabel badge, and canSkipOp visibility for each operation', () => {
      const cases: ReadonlyArray<{
        readonly op: string;
        readonly label: string;
        readonly title: string;
        readonly expectSkip: boolean;
        readonly expectRebaseAlert: boolean;
      }> = [
        {
          op: 'merge',
          label: 'Merge',
          title: 'Merge unterbrochen — Konflikte lösen oder Vorgang abbrechen',
          expectSkip: false,
          expectRebaseAlert: false,
        },
        {
          op: 'revert',
          label: 'Revert',
          title: 'Revert unterbrochen — Konflikte lösen oder Vorgang abbrechen',
          expectSkip: false,
          expectRebaseAlert: false,
        },
        {
          op: 'cherry-pick',
          label: 'Cherry-Pick',
          title: 'Cherry-Pick unterbrochen — Konflikte lösen oder Vorgang abbrechen',
          expectSkip: true,
          expectRebaseAlert: false,
        },
        {
          op: 'rebase',
          label: 'Rebase',
          title: 'Rebase unterbrochen — Konflikte lösen oder Vorgang abbrechen',
          expectSkip: true,
          expectRebaseAlert: true,
        },
      ];

      mount({ status: makeStatus({ inProgressOp: 'merge' }) });

      for (const tc of cases) {
        activeFixture().componentRef.setInput('status', makeStatus({ inProgressOp: tc.op }));
        activeFixture().detectChanges();

        expect(component.opLabel(tc.op)).toBe(tc.label);
        expect(component.canSkipOp(tc.op)).toBe(tc.expectSkip);
        expect(normalizedText(host().querySelector('.gcb-head .title-sm'))).toBe(tc.title);
        expect(host().querySelector('.gcb-head')?.textContent).toContain(`${tc.label} aktiv`);

        const skipBtn = findButton(host(), 'Überspringen (--skip)');
        if (tc.expectSkip) {
          expect(skipBtn).toBeDefined();
        } else {
          expect(skipBtn).toBeUndefined();
        }

        const rebaseAlert = host().querySelector('.gcb-banner > z-alert');
        if (tc.expectRebaseAlert) {
          expect(rebaseAlert).not.toBeNull();
          expect(rebaseAlert?.textContent).toContain('Rebase aktiv: Ours & Theirs sind vertauscht!');
          expect(findButton(getRows()[0], 'Ours (Upstream)')?.getAttribute('title')).toContain(
            'Ziel-/Upstream-Branch',
          );
          expect(findButton(getRows()[0], 'Theirs (Commit)')?.getAttribute('title')).toContain(
            'rebaseter Commit',
          );
        } else {
          expect(rebaseAlert).toBeNull();
          expect(normalizedText(findButton(getRows()[0], 'Ours'))).toBe('Ours');
          expect(normalizedText(findButton(getRows()[0], 'Theirs'))).toBe('Theirs');
        }
      }
    });

    it('renders all-resolved guidance when conflicted list is empty and emits inspectFile on path click', () => {
      mount({ status: makeStatus({ inProgressOp: 'merge', conflicted: [] }) });

      expect(getRows()).toHaveLength(0);
      expect(normalizedText(host().querySelector('.gcb-banner > p'))).toContain(
        'Alle Konflikte wurden als gelöst markiert.',
      );

      activeFixture().componentRef.setInput(
        'status',
        makeStatus({ inProgressOp: 'merge', conflicted: [makeFileChange({ path: 'docs/guide.md' })] }),
      );
      activeFixture().detectChanges();

      const emitted: string[] = [];
      component.inspectFile.subscribe((path) => emitted.push(path));

      const pathBtn = host().querySelector<HTMLButtonElement>('.gcb-path');
      expect(pathBtn).not.toBeNull();
      pathBtn?.click();

      expect(emitted).toEqual(['docs/guide.md']);
    });
  });

  describe('loading conflict details and error alerts', () => {
    it('loads conflict detail with loading indicator, disables other row toggle buttons, and toggles closed', async () => {
      mount({
        workspaceId: 'ws/alpha',
        layerId: 'layer/fe',
        status: makeStatus({
          conflicted: [
            makeFileChange({ path: 'src/app.ts' }),
            makeFileChange({ path: 'src/other.ts' }),
          ],
        }),
      });

      const rows = getRows();
      const firstToggle = findButton(rows[0], '3-Way Konflikt-Editor');
      const secondToggle = findButton(rows[1], '3-Way Konflikt-Editor');
      expect(firstToggle).toBeDefined();
      expect(secondToggle).toBeDefined();

      firstToggle?.click();
      activeFixture().detectChanges();

      expect(component.editingPath()).toBe('src/app.ts');
      expect(component.loadingDetailPath()).toBe('src/app.ts');
      expect(rows[0].classList.contains('gcb-row--editing')).toBe(true);
      expect(firstToggle?.getAttribute('aria-busy')).toBe('true');
      expect(firstToggle?.disabled).toBe(false);
      expect(secondToggle?.disabled).toBe(true);
      expect(getEditor()?.textContent).toContain('Lade Base / Ours / Theirs für src/app.ts …');

      const detail = makeConflictDetail({
        path: 'src/app.ts',
        working: 'resolved working text',
      });
      const req = httpMock.expectOne(
        '/api/workspaces/ws%2Falpha/git/client/conflict/detail?path=src%2Fapp.ts&layerId=layer%2Ffe',
      );
      expect(req.request.method).toBe('GET');
      req.flush(detail);

      await flushMicrotasks();
      activeFixture().detectChanges();
      await flushMicrotasks();
      activeFixture().detectChanges();

      expect(component.loadingDetailPath()).toBe('');
      expect(component.detailError()).toBe('');
      expect(component.conflictDetail()).toEqual(detail);
      expect(component.resolvedContent()).toBe('resolved working text');
      expect(firstToggle?.textContent).toContain('Editor schließen');
      expect(secondToggle?.disabled).toBe(false);
      expect(getResolvedTextarea()?.value).toBe('resolved working text');

      // Clicking the active row button again closes the editor without issuing a request.
      firstToggle?.click();
      activeFixture().detectChanges();

      expect(component.editingPath()).toBe('');
      expect(component.conflictDetail()).toBeNull();
      expect(getEditor()).toBeNull();
      httpMock.expectNone(
        '/api/workspaces/ws%2Falpha/git/client/conflict/detail?path=src%2Fapp.ts&layerId=layer%2Ffe',
      );
    });

    it('falls back to detail.current when detail.working is omitted', async () => {
      mount({ workspaceId: 'ws-1' });

      const togglePromise = component.toggleThreeWayEditor('src/app.ts');
      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/git/client/conflict/detail?path=src%2Fapp.ts',
      );
      const payloadWithoutWorking: Omit<ConflictDetail, 'working'> & { current: string } = {
        path: 'src/app.ts',
        base: 'base',
        ours: 'ours',
        theirs: 'theirs',
        current: 'current-fallback',
        hasBase: true,
        hasOurs: true,
        hasTheirs: true,
      };
      req.flush(payloadWithoutWorking);

      await togglePromise;
      activeFixture().detectChanges();
      await flushMicrotasks();
      activeFixture().detectChanges();

      expect(component.resolvedContent()).toBe('current-fallback');
      expect(getResolvedTextarea()?.value).toBe('current-fallback');
    });

    it('renders danger alert when loading conflict details fails and supports fallback error text', async () => {
      mount({ workspaceId: 'ws-1' });

      const failPromise = component.toggleThreeWayEditor('src/app.ts');
      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/git/client/conflict/detail?path=src%2Fapp.ts',
      );
      req.flush({ error: 'Stage blob missing' }, { status: 500, statusText: 'Server Error' });

      await failPromise;
      activeFixture().detectChanges();

      expect(component.loadingDetailPath()).toBe('');
      expect(component.conflictDetail()).toBeNull();
      expect(component.detailError()).toBe('Stage blob missing');

      const alert = getEditor()?.querySelector('z-alert');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--danger')).toBe(true);
      expect(alert?.textContent).toContain('Konfliktdetails konnten nicht geladen werden');
      expect(alert?.textContent).toContain('Stage blob missing');

      // Re-opening after closing verifies fallback message when error carries no text.
      component.closeThreeWayEditor();
      vi.spyOn(gitApi, 'getConflictDetail').mockRejectedValueOnce(new Error(''));
      await component.toggleThreeWayEditor('src/app.ts');
      activeFixture().detectChanges();

      expect(component.detailError()).toBe(
        'Konfliktdetails für „src/app.ts“ konnten nicht geladen werden.',
      );
      expect(getEditor()?.querySelector('z-alert')?.textContent).toContain(
        'Konfliktdetails für „src/app.ts“ konnten nicht geladen werden.',
      );
    });

    it('ignores stale detail responses when another file is opened before the first finishes', async () => {
      mount({
        workspaceId: 'ws-1',
        status: makeStatus({
          conflicted: [
            makeFileChange({ path: 'src/a.ts' }),
            makeFileChange({ path: 'src/b.ts' }),
          ],
        }),
      });

      const promiseA = component.toggleThreeWayEditor('src/a.ts');
      const reqA = httpMock.expectOne(
        '/api/workspaces/ws-1/git/client/conflict/detail?path=src%2Fa.ts',
      );

      const promiseB = component.toggleThreeWayEditor('src/b.ts');
      const reqB = httpMock.expectOne(
        '/api/workspaces/ws-1/git/client/conflict/detail?path=src%2Fb.ts',
      );

      const detailB = makeConflictDetail({ path: 'src/b.ts', working: 'file B content' });
      reqB.flush(detailB);
      await promiseB;

      // Late failure for A must not overwrite B's loaded state.
      reqA.flush({ error: 'late failure' }, { status: 500, statusText: 'Server Error' });
      await promiseA;
      await flushMicrotasks();
      activeFixture().detectChanges();

      expect(component.editingPath()).toBe('src/b.ts');
      expect(component.loadingDetailPath()).toBe('');
      expect(component.detailError()).toBe('');
      expect(component.conflictDetail()).toEqual(detailB);
      expect(component.resolvedContent()).toBe('file B content');
    });

    it('does nothing when workspaceId is empty', async () => {
      mount({ workspaceId: '' });

      await component.toggleThreeWayEditor('src/app.ts');

      expect(component.editingPath()).toBe('');
      httpMock.expectNone('/api/workspaces//git/client/conflict/detail?path=src%2Fapp.ts');
    });

    it('closes open editor when workspaceId, layerId, or conflicted file list changes', async () => {
      mount({
        workspaceId: 'ws-1',
        layerId: 'frontend',
        status: makeStatus({ conflicted: [makeFileChange({ path: 'src/app.ts' })] }),
      });

      await openEditorAndFlush(
        'src/app.ts',
        makeConflictDetail(),
        '/api/workspaces/ws-1/git/client/conflict/detail?path=src%2Fapp.ts&layerId=frontend',
      );
      expect(component.editingPath()).toBe('src/app.ts');

      // Status update keeping the edited file keeps the editor open.
      activeFixture().componentRef.setInput(
        'status',
        makeStatus({
          conflicted: [
            makeFileChange({ path: 'src/app.ts' }),
            makeFileChange({ path: 'src/extra.ts' }),
          ],
        }),
      );
      activeFixture().detectChanges();
      expect(component.editingPath()).toBe('src/app.ts');

      // Removing the edited file from status.conflicted closes the editor.
      activeFixture().componentRef.setInput(
        'status',
        makeStatus({ conflicted: [makeFileChange({ path: 'src/extra.ts' })] }),
      );
      activeFixture().detectChanges();
      expect(component.editingPath()).toBe('');
      expect(component.conflictDetail()).toBeNull();

      // Re-open on src/extra.ts, then switch layerId to verify context-reset effect.
      await openEditorAndFlush(
        'src/extra.ts',
        makeConflictDetail({ path: 'src/extra.ts' }),
        '/api/workspaces/ws-1/git/client/conflict/detail?path=src%2Fextra.ts&layerId=frontend',
      );
      expect(component.editingPath()).toBe('src/extra.ts');

      activeFixture().componentRef.setInput('layerId', 'backend');
      activeFixture().detectChanges();
      expect(component.editingPath()).toBe('');
      expect(component.resolvedContent()).toBe('');

      // Re-open in backend layer, then switch workspaceId to verify context-reset effect.
      await openEditorAndFlush(
        'src/extra.ts',
        makeConflictDetail({ path: 'src/extra.ts' }),
        '/api/workspaces/ws-1/git/client/conflict/detail?path=src%2Fextra.ts&layerId=backend',
      );
      expect(component.editingPath()).toBe('src/extra.ts');

      activeFixture().componentRef.setInput('workspaceId', 'ws-2');
      activeFixture().detectChanges();
      expect(component.editingPath()).toBe('');
      expect(component.detailError()).toBe('');
    });
  });

  describe('3-way editor source resolution, merge-both, marker detection, and save', () => {
    it('applies base, ours, theirs, both, and working sources and updates conflict marker badge', async () => {
      mount({ workspaceId: 'ws-1', layerId: 'frontend' });

      const detail = makeConflictDetail({
        base: 'line-base',
        ours: 'line-ours',
        theirs: 'line-theirs',
        working: '<<<<<<< HEAD\nline-ours\n=======\nline-theirs\n>>>>>>> feat/x',
        oursTheirsSwapped: true,
        oursLabel: 'Upstream main',
        theirsLabel: 'Commit feat/x',
        conflictType: 'content',
      });
      await openEditorAndFlush(
        'src/app.ts',
        detail,
        '/api/workspaces/ws-1/git/client/conflict/detail?path=src%2Fapp.ts&layerId=frontend',
      );

      const editor = getEditor();
      expect(editor).not.toBeNull();
      expect(editor?.textContent).toContain('content');
      expect(editor?.textContent).toContain(
        'Achtung: Ours & Theirs sind in diesem Rebase vertauscht',
      );
      expect(editor?.textContent).toContain('Upstream main');
      expect(editor?.textContent).toContain('Commit feat/x');
      expect(component.hasRemainingConflictMarkers()).toBe(true);
      expect(editor?.textContent).toContain('Konfliktmarker (<<<<<<<) noch vorhanden');

      const panes = Array.from(host().querySelectorAll<HTMLElement>('.gcb-pane'));
      expect(panes).toHaveLength(3);

      // Base
      findButton(panes[0], 'Übernehmen')?.click();
      activeFixture().detectChanges();
      await flushMicrotasks();
      activeFixture().detectChanges();
      expect(component.resolvedContent()).toBe('line-base');
      expect(getResolvedTextarea()?.value).toBe('line-base');
      expect(component.hasRemainingConflictMarkers()).toBe(false);
      expect(editor?.textContent).toContain('Keine Konfliktmarker erkannt');

      // Ours
      findButton(panes[1], 'Übernehmen')?.click();
      activeFixture().detectChanges();
      await flushMicrotasks();
      activeFixture().detectChanges();
      expect(component.resolvedContent()).toBe('line-ours');

      // Theirs
      findButton(panes[2], 'Übernehmen')?.click();
      activeFixture().detectChanges();
      await flushMicrotasks();
      activeFixture().detectChanges();
      expect(component.resolvedContent()).toBe('line-theirs');

      // Merge both
      const resolvedWrap = host().querySelector('.gcb-resolved-wrap');
      expect(resolvedWrap).not.toBeNull();
      findButton(resolvedWrap as HTMLElement, 'Beide kombinieren')?.click();
      activeFixture().detectChanges();
      await flushMicrotasks();
      activeFixture().detectChanges();
      expect(component.resolvedContent()).toBe('line-ours\nline-theirs');
      expect(getResolvedTextarea()?.value).toBe('line-ours\nline-theirs');

      // Reset to working
      findButton(resolvedWrap as HTMLElement, 'Arbeitsdatei zurücksetzen')?.click();
      activeFixture().detectChanges();
      await flushMicrotasks();
      activeFixture().detectChanges();
      expect(component.resolvedContent()).toBe(detail.working);
      expect(component.hasRemainingConflictMarkers()).toBe(true);

      // Manual edit removes conflict markers via ngModelChange
      const textarea = getResolvedTextarea();
      expect(textarea).not.toBeNull();
      if (textarea) {
        textarea.value = 'const merged = true;';
        textarea.dispatchEvent(new Event('input'));
      }
      activeFixture().detectChanges();
      expect(component.resolvedContent()).toBe('const merged = true;');
      expect(component.hasRemainingConflictMarkers()).toBe(false);
      expect(editor?.textContent).toContain('Keine Konfliktmarker erkannt');
    });

    it('renders missing-side badges and hides merge-both when base, ours, or theirs are absent', async () => {
      mount({ workspaceId: 'ws-1' });

      const detail = makeConflictDetail({
        base: '',
        ours: '',
        theirs: 'added-theirs',
        working: 'added-theirs',
        hasBase: false,
        hasOurs: false,
        hasTheirs: true,
      });
      await openEditorAndFlush(
        'src/app.ts',
        detail,
        '/api/workspaces/ws-1/git/client/conflict/detail?path=src%2Fapp.ts',
      );

      const panes = Array.from(host().querySelectorAll<HTMLElement>('.gcb-pane'));
      expect(panes[0].textContent).toContain('Nicht vorhanden');
      expect(panes[0].textContent).toContain('(Keine gemeinsame Basis-Version vorhanden)');
      expect(findButton(panes[0], 'Übernehmen')).toBeUndefined();

      expect(panes[1].textContent).toContain('Gelöscht / Leer');
      expect(panes[1].textContent).toContain('(In Ours gelöscht oder nicht vorhanden)');
      expect(findButton(panes[1], 'Übernehmen')).toBeUndefined();

      expect(findButton(panes[2], 'Übernehmen')).toBeDefined();
      expect(findButton(getEditor() as HTMLElement, 'Beide kombinieren')).toBeUndefined();
    });

    it('saves without staging keeping editor open, and saves with staging closing editor', async () => {
      mount({ workspaceId: 'ws-1', layerId: 'frontend' });

      let mutatedCount = 0;
      component.mutated.subscribe(() => {
        mutatedCount += 1;
      });

      await openEditorAndFlush(
        'src/app.ts',
        makeConflictDetail({ working: 'final line 1' }),
        '/api/workspaces/ws-1/git/client/conflict/detail?path=src%2Fapp.ts&layerId=frontend',
      );

      const resolvedWrap = host().querySelector('.gcb-resolved-wrap') as HTMLElement;
      const saveOnlyBtn = findButton(resolvedWrap, 'Nur speichern');
      const saveStageBtn = findButton(resolvedWrap, 'Speichern & Stagen');
      const cancelBtn = findButton(resolvedWrap, 'Abbrechen');

      saveOnlyBtn?.click();
      activeFixture().detectChanges();

      expect(component.savingConflict()).toBe('save');
      expect(saveOnlyBtn?.getAttribute('aria-busy')).toBe('true');
      expect(saveOnlyBtn?.disabled).toBe(true);
      expect(saveStageBtn?.disabled).toBe(true);
      expect(cancelBtn?.disabled).toBe(true);

      const saveOnlyReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/conflict/save');
      expect(saveOnlyReq.request.method).toBe('POST');
      expect(saveOnlyReq.request.body).toEqual({
        layerId: 'frontend',
        path: 'src/app.ts',
        content: 'final line 1',
        stage: false,
      });
      const saveOnlyRes: SaveConflictResult = {
        action: 'save',
        success: true,
        path: 'src/app.ts',
        staged: false,
      };
      saveOnlyReq.flush(saveOnlyRes);

      await flushMicrotasks();
      activeFixture().detectChanges();

      expect(component.savingConflict()).toBe('');
      expect(component.editingPath()).toBe('src/app.ts');
      expect(mutatedCount).toBe(1);
      expect(toastMock.success).toHaveBeenCalledWith(
        '„src/app.ts“ gespeichert (noch nicht gestaged).',
      );

      saveStageBtn?.click();
      activeFixture().detectChanges();

      const saveStageReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/conflict/save');
      expect(saveStageReq.request.method).toBe('POST');
      expect(saveStageReq.request.body).toEqual({
        layerId: 'frontend',
        path: 'src/app.ts',
        content: 'final line 1',
        stage: true,
      });
      const saveStageRes: SaveConflictResult = {
        action: 'stage',
        success: true,
        path: 'src/app.ts',
        staged: true,
      };
      saveStageReq.flush(saveStageRes);

      await flushMicrotasks();
      activeFixture().detectChanges();

      expect(component.savingConflict()).toBe('');
      expect(component.editingPath()).toBe('');
      expect(getEditor()).toBeNull();
      expect(mutatedCount).toBe(2);
      expect(toastMock.success).toHaveBeenCalledWith(
        '„src/app.ts“ gespeichert und als gelöst gestaged.',
      );
    });

    it('shows error toast and keeps editor open on save failure response and HTTP error', async () => {
      mount({ workspaceId: 'ws-1' });

      let mutatedCount = 0;
      component.mutated.subscribe(() => {
        mutatedCount += 1;
      });

      await openEditorAndFlush(
        'src/app.ts',
        makeConflictDetail({ working: 'edited' }),
        '/api/workspaces/ws-1/git/client/conflict/detail?path=src%2Fapp.ts',
      );

      // success: false with explicit error message
      const p1 = component.saveResolvedConflict(true);
      const r1 = httpMock.expectOne('/api/workspaces/ws-1/git/client/conflict/save');
      expect(r1.request.body).toEqual({
        layerId: undefined,
        path: 'src/app.ts',
        content: 'edited',
        stage: true,
      });
      r1.flush({
        action: 'stage',
        success: false,
        path: 'src/app.ts',
        staged: false,
        error: 'Disk read-only',
      });
      await p1;

      expect(toastMock.error).toHaveBeenCalledWith('Disk read-only');
      expect(component.editingPath()).toBe('src/app.ts');
      expect(mutatedCount).toBe(0);

      // success: false without error uses fallback text
      const p2 = component.saveResolvedConflict(false);
      httpMock.expectOne('/api/workspaces/ws-1/git/client/conflict/save').flush({
        action: 'save',
        success: false,
        path: 'src/app.ts',
        staged: false,
      });
      await p2;

      expect(toastMock.error).toHaveBeenCalledWith('Konnte „src/app.ts“ nicht speichern.');
      expect(mutatedCount).toBe(0);

      // HTTP failure resets savingConflict and displays extracted error
      const p3 = component.saveResolvedConflict(true);
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/conflict/save')
        .flush({ error: 'Permission denied' }, { status: 403, statusText: 'Forbidden' });
      await p3;

      expect(component.savingConflict()).toBe('');
      expect(toastMock.error).toHaveBeenCalledWith('Permission denied');
      expect(mutatedCount).toBe(0);

      // Close button inside editor header closes editor cleanly
      const closeBtn = findButton(host().querySelector('.gcb-editor-head') as HTMLElement, 'Schließen');
      closeBtn?.click();
      activeFixture().detectChanges();
      expect(component.editingPath()).toBe('');
    });
  });

  describe('control operations (continue, skip, abort) and direct resolution', () => {
    it('executes continue, skip, and abort operations with loading locks, toasts, and editor reset', async () => {
      mount({
        workspaceId: 'ws-1',
        layerId: 'frontend',
        status: makeStatus({ inProgressOp: 'rebase' }),
      });

      let mutatedCount = 0;
      component.mutated.subscribe(() => {
        mutatedCount += 1;
      });

      await openEditorAndFlush(
        'src/app.ts',
        makeConflictDetail(),
        '/api/workspaces/ws-1/git/client/conflict/detail?path=src%2Fapp.ts&layerId=frontend',
      );

      // Continue locks all header control buttons while in flight
      const continueBtn = findButton(host(), 'Fortsetzen (--continue)');
      continueBtn?.click();
      activeFixture().detectChanges();

      expect(component.controllingOp()).toBe('continue');
      expect(continueBtn?.getAttribute('aria-busy')).toBe('true');
      for (const btn of getHeaderButtons()) {
        expect(btn.disabled).toBe(true);
      }

      const continueReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/op');
      expect(continueReq.request.method).toBe('POST');
      expect(continueReq.request.body).toEqual({
        layerId: 'frontend',
        op: 'rebase',
        action: 'continue',
      });
      const okRes: GitActionResult = { success: true };
      continueReq.flush(okRes);

      await flushMicrotasks();
      activeFixture().detectChanges();

      expect(component.controllingOp()).toBe('');
      expect(component.editingPath()).toBe('');
      expect(mutatedCount).toBe(1);
      expect(toastMock.success).toHaveBeenCalledWith('Rebase erfolgreich fortgesetzt.');

      // Skip during cherry-pick
      activeFixture().componentRef.setInput('status', makeStatus({ inProgressOp: 'cherry-pick' }));
      activeFixture().detectChanges();

      findButton(host(), 'Überspringen (--skip)')?.click();
      const skipReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/op');
      expect(skipReq.request.body).toEqual({
        layerId: 'frontend',
        op: 'cherry-pick',
        action: 'skip',
      });
      skipReq.flush(okRes);
      await flushMicrotasks();

      expect(toastMock.success).toHaveBeenCalledWith(
        'Commit während Cherry-Pick übersprungen (--skip).',
      );
      expect(mutatedCount).toBe(2);

      // Abort defaults op to merge when status.inProgressOp is empty
      activeFixture().componentRef.setInput('status', makeStatus({ inProgressOp: undefined }));
      activeFixture().detectChanges();

      findButton(host(), 'Abbrechen (--abort)')?.click();
      const abortReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/op');
      expect(abortReq.request.body).toEqual({
        layerId: 'frontend',
        op: 'merge',
        action: 'abort',
      });
      abortReq.flush(okRes);
      await flushMicrotasks();

      expect(toastMock.success).toHaveBeenCalledWith('Merge abgebrochen.');
      expect(mutatedCount).toBe(3);
    });

    it('handles controlOp failure responses, HTTP errors, and missing context guards', async () => {
      mount({ workspaceId: 'ws-1', status: makeStatus({ inProgressOp: 'merge' }) });

      let mutatedCount = 0;
      component.mutated.subscribe(() => {
        mutatedCount += 1;
      });

      // success: false still emits mutated and shows fallback error
      const p1 = component.runControlOp('continue');
      httpMock.expectOne('/api/workspaces/ws-1/git/client/op').flush({ success: false });
      await p1;

      expect(toastMock.error).toHaveBeenCalledWith('Aktion „--continue“ fehlgeschlagen.');
      expect(mutatedCount).toBe(1);

      // success: false with explicit error message
      const p2 = component.runControlOp('abort');
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/op')
        .flush({ success: false, error: 'Cannot abort right now' });
      await p2;

      expect(toastMock.error).toHaveBeenCalledWith('Cannot abort right now');
      expect(mutatedCount).toBe(2);

      // HTTP failure resets controllingOp without emitting mutated
      const p3 = component.runControlOp('abort');
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/op')
        .flush({ error: 'Git daemon down' }, { status: 503, statusText: 'Service Unavailable' });
      await p3;

      expect(component.controllingOp()).toBe('');
      expect(toastMock.error).toHaveBeenCalledWith('Git daemon down');
      expect(mutatedCount).toBe(2);

      // Missing status skips HTTP call
      activeFixture().componentRef.setInput('status', null);
      activeFixture().detectChanges();
      await component.runControlOp('abort');
      httpMock.expectNone('/api/workspaces/ws-1/git/client/op');
    });

    it('resolves individual conflict files and closes the editor only when resolving the open file', async () => {
      mount({
        workspaceId: 'ws-1',
        layerId: 'frontend',
        status: makeStatus({
          conflicted: [
            makeFileChange({ path: 'src/a.ts' }),
            makeFileChange({ path: 'src/b.ts' }),
          ],
        }),
      });

      let mutatedCount = 0;
      component.mutated.subscribe(() => {
        mutatedCount += 1;
      });

      await openEditorAndFlush(
        'src/a.ts',
        makeConflictDetail({ path: 'src/a.ts' }),
        '/api/workspaces/ws-1/git/client/conflict/detail?path=src%2Fa.ts&layerId=frontend',
      );

      // Resolving a different file keeps src/a.ts editor open
      const rows = getRows();
      findButton(rows[1], 'Theirs')?.click();
      activeFixture().detectChanges();

      expect(component.resolvingConflict()).toBe('src/b.ts::theirs');
      const rTheirs = httpMock.expectOne('/api/workspaces/ws-1/git/client/conflict/resolve');
      expect(rTheirs.request.method).toBe('POST');
      expect(rTheirs.request.body).toEqual({
        layerId: 'frontend',
        path: 'src/b.ts',
        strategy: 'theirs',
      });
      rTheirs.flush({ success: true });
      await flushMicrotasks();
      activeFixture().detectChanges();

      expect(component.editingPath()).toBe('src/a.ts');
      expect(mutatedCount).toBe(1);
      expect(toastMock.success).toHaveBeenCalledWith('src/b.ts: Theirs übernommen.');

      // Resolving the open file closes the editor
      findButton(rows[0], 'Ours')?.click();
      const rOurs = httpMock.expectOne('/api/workspaces/ws-1/git/client/conflict/resolve');
      expect(rOurs.request.body).toEqual({
        layerId: 'frontend',
        path: 'src/a.ts',
        strategy: 'ours',
      });
      rOurs.flush({ success: true });
      await flushMicrotasks();
      activeFixture().detectChanges();

      expect(component.editingPath()).toBe('');
      expect(mutatedCount).toBe(2);
      expect(toastMock.success).toHaveBeenCalledWith('src/a.ts: Ours übernommen.');

      // Mark resolved
      findButton(rows[0], 'Als gelöst markieren')?.click();
      const rMark = httpMock.expectOne('/api/workspaces/ws-1/git/client/conflict/resolve');
      expect(rMark.request.body).toEqual({
        layerId: 'frontend',
        path: 'src/a.ts',
        strategy: 'mark_resolved',
      });
      rMark.flush({ success: true });
      await flushMicrotasks();
      activeFixture().detectChanges();

      expect(mutatedCount).toBe(3);
      expect(toastMock.success).toHaveBeenCalledWith('src/a.ts: Als gelöst markiert.');

      // success: false still emits mutated and shows fallback error
      const pFail = component.resolveConflictFile('src/b.ts', 'ours');
      httpMock.expectOne('/api/workspaces/ws-1/git/client/conflict/resolve').flush({ success: false });
      await pFail;

      expect(mutatedCount).toBe(4);
      expect(toastMock.error).toHaveBeenCalledWith(
        'Konfliktlösung für „src/b.ts“ fehlgeschlagen.',
      );

      // HTTP failure resets resolvingConflict without emitting mutated
      const pHttpErr = component.resolveConflictFile('src/b.ts', 'theirs');
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/conflict/resolve')
        .flush({ error: 'Index locked' }, { status: 409, statusText: 'Conflict' });
      await pHttpErr;

      expect(component.resolvingConflict()).toBe('');
      expect(toastMock.error).toHaveBeenCalledWith('Index locked');
      expect(mutatedCount).toBe(4);
    });
  });

  describe('AI conflict prompt building and dispatch', () => {
    it('builds full resolution prompt and runs workspace agent job when layerId is blank', async () => {
      const status = makeStatus({
        inProgressOp: 'rebase',
        branch: 'feat/payments',
        repoPath: '/srv/zenit-ops',
        conflicted: [
          makeFileChange({ path: 'src/pay.ts' }),
          makeFileChange({ path: 'src/invoice.ts' }),
        ],
      });
      mount({
        workspaceId: 'ws-1',
        layerId: '   ',
        layerLabel: 'Core Billing',
        status,
      });

      const navigateSpy = vi.spyOn(router, 'navigate').mockResolvedValue(true);
      const aiButtons = Array.from(host().querySelectorAll<HTMLButtonElement>('button')).filter(
        (btn) => (btn.textContent ?? '').includes('Mit KI lösen'),
      );
      expect(aiButtons).toHaveLength(2);

      aiButtons[0].click();
      activeFixture().detectChanges();

      expect(component.solvingConflictAI()).toBe('src/pay.ts');
      expect(aiButtons[0].getAttribute('aria-busy')).toBe('true');
      expect(aiButtons[0].disabled).toBe(true);
      expect(aiButtons[1].disabled).toBe(true);

      const expectedPrompt = buildConflictResolutionPrompt('src/pay.ts', status, 'Core Billing');
      expect(expectedPrompt).toContain('Rebase-Konflikt in Datei "src/pay.ts"');
      expect(expectedPrompt).toContain('Repository-Pfad: /srv/zenit-ops');
      expect(expectedPrompt).toContain('Layer: Core Billing');
      expect(expectedPrompt).toContain('Aktiver Branch: feat/payments');
      expect(expectedPrompt).toContain('- src/pay.ts\n- src/invoice.ts');

      const runReq = httpMock.expectOne('/api/workspaces/ws-1/run');
      expect(runReq.request.method).toBe('POST');
      expect(runReq.request.body).toEqual({
        mode: 'task',
        prompt: expectedPrompt,
        agentName: 'git-conflict-resolver',
      });
      runReq.flush({ job: makeJob(), runtime: makeRuntime() });

      await flushMicrotasks();
      activeFixture().detectChanges();

      expect(component.solvingConflictAI()).toBe('');
      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Konfliktlösung für „src/pay.ts“ an KI-Agenten übergeben.',
      );
      expect(navigateSpy).toHaveBeenCalledWith(['/mission-control']);
    });

    it('dispatches layer job when layerId is set and handles API errors cleanly', async () => {
      const status = makeStatus({
        inProgressOp: 'cherry-pick',
        branch: 'main',
        conflicted: [makeFileChange({ path: 'frontend/src/view.ts' })],
      });
      mount({
        workspaceId: 'ws-1',
        layerId: ' frontend ',
        layerLabel: 'Frontend UI',
        status,
      });

      const navigateSpy = vi.spyOn(router, 'navigate').mockResolvedValue(true);
      const expectedPrompt = buildConflictResolutionPrompt(
        'frontend/src/view.ts',
        status,
        'Frontend UI',
      );

      const okPromise = component.solveConflictWithAI('frontend/src/view.ts');
      const layerReq = httpMock.expectOne('/api/workspaces/ws-1/layers/frontend/run');
      expect(layerReq.request.method).toBe('POST');
      expect(layerReq.request.body).toEqual({
        mode: 'task',
        prompt: expectedPrompt,
      });
      layerReq.flush({
        job: makeJob({ layerId: 'frontend' }),
        layer: makeLayer('frontend'),
        runtime: makeRuntime(),
      });
      await okPromise;

      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(navigateSpy).toHaveBeenCalledWith(['/mission-control']);
      expect(component.solvingConflictAI()).toBe('');

      // Error path must not refresh workspaces or navigate
      const errPromise = component.solveConflictWithAI('frontend/src/view.ts');
      httpMock
        .expectOne('/api/workspaces/ws-1/layers/frontend/run')
        .flush({ error: 'Provider offline' }, { status: 502, statusText: 'Bad Gateway' });
      await errPromise;

      expect(component.solvingConflictAI()).toBe('');
      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(navigateSpy).toHaveBeenCalledTimes(1);
      expect(toastMock.error).toHaveBeenCalledWith('Provider offline');
    });
  });
});
