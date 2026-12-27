import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import { GitClientApiService } from '../../core/git-client-api.service';
import type {
  BlameLine,
  BlameResponse,
  GitActionResult,
  GitFileChange,
  GitPatchOpResult,
  WorkingTreeStatus,
} from '../../core/git-client.models';
import { GitChangesPanelComponent } from './git-changes-panel.component';
import type { DiffHunkEvent } from './git-client-ui.util';

interface MockToast {
  readonly show: ReturnType<typeof vi.fn<ZToast['show']>>;
  readonly info: ReturnType<typeof vi.fn<ZToast['info']>>;
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

function makeFileChange(overrides: Partial<GitFileChange> = {}): GitFileChange {
  return {
    path: 'src/app.ts',
    indexStatus: '',
    worktreeStatus: 'M',
    staged: false,
    unstaged: true,
    untracked: false,
    conflicted: false,
    ...overrides,
  };
}

function makeStatus(overrides: Partial<WorkingTreeStatus> = {}): WorkingTreeStatus {
  const staged = overrides.staged ?? [];
  const unstaged = overrides.unstaged ?? [];
  const untracked = overrides.untracked ?? [];
  const conflicted = overrides.conflicted ?? [];
  return {
    repoPath: '/srv/zenit-ops',
    isGitRepo: true,
    branch: 'main',
    ahead: 0,
    behind: 0,
    clean:
      staged.length === 0 &&
      unstaged.length === 0 &&
      untracked.length === 0 &&
      conflicted.length === 0,
    staged,
    unstaged,
    untracked,
    conflicted,
    files: overrides.files ?? [...staged, ...unstaged, ...untracked, ...conflicted],
    ...overrides,
  };
}

function makeBlameLine(overrides: Partial<BlameLine> = {}): BlameLine {
  return {
    lineNumber: 1,
    hash: '1111111aaaaaaaabbbbbbbbccccccccdddddddd',
    short: '1111111',
    author: 'Ada Lovelace',
    email: 'ada@example.test',
    date: '2026-12-27T10:00:00Z',
    summary: 'feat: add git panel',
    content: 'export const ready = true;',
    ...overrides,
  };
}

function makeHunkEvent(overrides: Partial<DiffHunkEvent> = {}): DiffHunkEvent {
  return {
    hunkIndex: 0,
    patch: [
      'diff --git a/src/app.ts b/src/app.ts',
      '--- a/src/app.ts',
      '+++ b/src/app.ts',
      '@@ -1 +1 @@',
      '-const ready = false;',
      '+const ready = true;',
      '',
    ].join('\n'),
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('GitChangesPanelComponent', () => {
  let fixture: ComponentFixture<GitChangesPanelComponent>;
  let component: GitChangesPanelComponent;
  let httpMock: HttpTestingController;
  let toastMock: MockToast;
  let originalScrollIntoView: PropertyDescriptor | undefined;
  let scrollIntoViewSpy: ReturnType<
    typeof vi.fn<(arg?: boolean | ScrollIntoViewOptions) => void>
  >;

  const root = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    root().querySelector<T>(selector);

  const getAll = <T extends HTMLElement>(selector: string): T[] =>
    Array.from(root().querySelectorAll<T>(selector));

  const getPanelTitles = (): string[] =>
    getAll<HTMLElement>('.z-panel__title').map((el) => (el.textContent ?? '').trim());

  const getFileSelectButton = (path: string, staged: boolean): HTMLButtonElement | null =>
    getEl<HTMLButtonElement>(
      `button[data-file-path="${path}"][data-file-staged="${String(staged)}"]`,
    );

  const setContext = (
    workspaceId = 'ws-1',
    status: WorkingTreeStatus | null = null,
    layerId = '',
  ): void => {
    fixture.componentRef.setInput('workspaceId', workspaceId);
    fixture.componentRef.setInput('layerId', layerId);
    fixture.componentRef.setInput('status', status);
    fixture.detectChanges();
  };

  const setFilterInput = (value: string): void => {
    const input = getEl<HTMLInputElement>('input[data-page-search]');
    expect(input).not.toBeNull();
    if (!input) return;
    input.value = value;
    input.dispatchEvent(new Event('input'));
    fixture.detectChanges();
  };

  beforeEach(async () => {
    toastMock = {
      show: vi.fn<ZToast['show']>(() => 1),
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 1),
      warning: vi.fn<ZToast['warning']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };

    originalScrollIntoView = Object.getOwnPropertyDescriptor(
      HTMLElement.prototype,
      'scrollIntoView',
    );
    scrollIntoViewSpy = vi.fn<(arg?: boolean | ScrollIntoViewOptions) => void>();
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', {
      configurable: true,
      writable: true,
      value: scrollIntoViewSpy,
    });

    await TestBed.configureTestingModule({
      imports: [GitChangesPanelComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(GitChangesPanelComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    vi.useRealTimers();
    httpMock.verify();
    if (originalScrollIntoView) {
      Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', originalScrollIntoView);
    } else {
      Reflect.deleteProperty(HTMLElement.prototype, 'scrollIntoView');
    }
    vi.restoreAllMocks();
  });

  describe('creation, empty state, and context reset', () => {
    it('renders empty panels and skips HTTP calls when status is null or clean', () => {
      setContext('ws-1', null);

      expect(component).toBeTruthy();
      expect(getEl('div[role="search"]')).toBeNull();
      expect(getPanelTitles()).toEqual([
        'Staged Änderungen (0)',
        'Unstaged & Untracked (0)',
        'Commit-Composer',
        'Live Datei-Diff',
      ]);
      expect(component.totalChangedCount()).toBe(0);
      expect(component.filteredChangedCount()).toBe(0);
      expect(component.hunkActionMode()).toBe('none');
      expect(root().textContent).toContain('Keine gestagten Änderungen.');
      expect(root().textContent).toContain('Arbeitsverzeichnis ohne offene Änderungen.');

      const buttons = getAll<HTMLButtonElement>('button');
      const unstageAllBtn = buttons.find((b) => b.textContent?.trim() === 'Alle unstagen');
      const stageAllBtn = buttons.find((b) => b.textContent?.trim() === 'Alle stagen');
      const discardAllBtn = buttons.find((b) => b.textContent?.trim() === 'Alle verwerfen');
      expect(unstageAllBtn?.disabled).toBe(true);
      expect(stageAllBtn?.disabled).toBe(true);
      expect(discardAllBtn?.disabled).toBe(true);

      setContext('ws-1', makeStatus());
      expect(component.totalChangedCount()).toBe(0);
      expect(getEl('div[role="search"]')).toBeNull();
    });

    it('resets filter, discard confirmation, diff, and blame state on workspace or layer switch', async () => {
      const status = makeStatus({
        unstaged: [makeFileChange({ path: 'src/app.ts' })],
      });
      setContext('ws-1', status, 'layer-a');

      component.fileFilter.set('app');
      component.confirmDiscardAll.set(true);
      component.selectDiffFile('src/app.ts', false);
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/diff?path=src%2Fapp.ts&staged=false&layerId=layer-a')
        .flush({ path: 'src/app.ts', staged: false, diff: '+line' });
      await flushMicrotasks();

      const blamePromise = component.toggleBlame();
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/blame?path=src%2Fapp.ts&layerId=layer-a&maxLines=2000')
        .flush({ path: 'src/app.ts', lines: [makeBlameLine()] } satisfies BlameResponse);
      await blamePromise;

      expect(component.blameOpen()).toBe(true);
      expect(component.diffPanelTitle()).toBe('Git Blame — src/app.ts');

      fixture.componentRef.setInput('layerId', 'layer-b');
      fixture.detectChanges();

      expect(component.fileFilter()).toBe('');
      expect(component.confirmDiscardAll()).toBe(false);
      expect(component.selectedDiffPath()).toBe('');
      expect(component.selectedDiffStaged()).toBe(false);
      expect(component.diffText()).toBe('');
      expect(component.blameOpen()).toBe(false);
      expect(component.blameLines()).toEqual([]);
      expect(component.diffPanelTitle()).toBe('Live Datei-Diff');

      component.fileFilter.set('keep');
      fixture.componentRef.setInput('workspaceId', 'ws-2');
      fixture.detectChanges();

      expect(component.fileFilter()).toBe('');
    });

    it('selects and loads unstaged diff when inspectPathRequest emits a path', async () => {
      setContext('ws-1', makeStatus({ conflicted: [makeFileChange({ path: 'src/conflict.ts', conflicted: true })] }));

      fixture.componentRef.setInput('inspectPathRequest', { path: 'src/conflict.ts', seq: 1 });
      fixture.detectChanges();

      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/git/client/diff?path=src%2Fconflict.ts&staged=false',
      );
      expect(req.request.method).toBe('GET');
      req.flush({ path: 'src/conflict.ts', staged: false, diff: '@@ -1 +1 @@\n+resolved' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.selectedDiffPath()).toBe('src/conflict.ts');
      expect(component.selectedDiffStaged()).toBe(false);
      expect(component.selectedDiffIsConflicted()).toBe(true);
      expect(component.selectedDiffIsTracked()).toBe(true);
      expect(component.hunkActionMode()).toBe('none');
      expect(component.diffPanelTitle()).toBe('Live Datei-Diff — src/conflict.ts');
    });
  });

  describe('staged, unstaged, and untracked grouping and computed titles', () => {
    it('groups staged separately from deduplicated unstaged+untracked and renders rename and status badges', () => {
      const status = makeStatus({
        staged: [
          makeFileChange({
            path: 'src/new-name.ts',
            oldPath: 'src/old-name.ts',
            indexStatus: 'R',
            worktreeStatus: '',
            staged: true,
            unstaged: false,
          }),
          makeFileChange({
            path: 'src/partial.ts',
            indexStatus: 'M',
            worktreeStatus: '',
            staged: true,
            unstaged: false,
          }),
        ],
        unstaged: [
          makeFileChange({
            path: 'src/partial.ts',
            indexStatus: '',
            worktreeStatus: 'M',
            staged: false,
            unstaged: true,
          }),
          makeFileChange({
            path: 'src/dup.ts',
            indexStatus: '',
            worktreeStatus: 'D',
            staged: false,
            unstaged: true,
          }),
        ],
        untracked: [
          makeFileChange({
            path: 'src/dup.ts',
            indexStatus: '?',
            worktreeStatus: '?',
            staged: false,
            unstaged: false,
            untracked: true,
          }),
          makeFileChange({
            path: 'docs/notes.md',
            indexStatus: '?',
            worktreeStatus: '?',
            staged: false,
            unstaged: false,
            untracked: true,
          }),
        ],
      });

      setContext('ws-1', status);

      expect(component.stagedFiles().map((f) => f.path)).toEqual([
        'src/new-name.ts',
        'src/partial.ts',
      ]);
      expect(component.unstagedAndUntracked().map((f) => f.path)).toEqual([
        'src/partial.ts',
        'src/dup.ts',
        'docs/notes.md',
      ]);
      expect(component.totalChangedCount()).toBe(5);
      expect(component.filteredChangedCount()).toBe(5);
      expect(component.stagedPanelTitle()).toBe('Staged Änderungen (2)');
      expect(component.unstagedPanelTitle()).toBe('Unstaged & Untracked (3)');
      expect(getPanelTitles().slice(0, 2)).toEqual([
        'Staged Änderungen (2)',
        'Unstaged & Untracked (3)',
      ]);
      expect(component.navigableFiles()).toEqual([
        { file: status.staged[0], staged: true },
        { file: status.staged[1], staged: true },
        { file: status.unstaged[0], staged: false },
        { file: status.unstaged[1], staged: false },
        { file: status.untracked[1], staged: false },
      ]);

      const stagedList = getEl<HTMLElement>('[aria-label="Staged Dateien"]');
      const unstagedList = getEl<HTMLElement>('[aria-label="Unstaged und Untracked Dateien"]');
      expect(stagedList?.textContent).toContain('src/old-name.ts → src/new-name.ts');
      expect(stagedList?.textContent).toContain('R');
      expect(unstagedList?.textContent).toContain('src/partial.ts');
      expect(unstagedList?.textContent).toContain('src/dup.ts');
      expect(unstagedList?.textContent).toContain('D');
      expect(unstagedList?.textContent).toContain('docs/notes.md');
      expect(unstagedList?.textContent).toContain('?');
      expect(getAll('button[data-file-path="src/dup.ts"][data-file-staged="false"]')).toHaveLength(
        1,
      );
      expect(getFileSelectButton('src/partial.ts', true)).not.toBeNull();
      expect(getFileSelectButton('src/partial.ts', false)).not.toBeNull();
    });

    it('computes hunkActionMode and tracked/untracked/conflicted flags for the active diff', () => {
      const status = makeStatus({
        staged: [makeFileChange({ path: 'src/staged.ts', indexStatus: 'A', staged: true, unstaged: false })],
        unstaged: [makeFileChange({ path: 'src/unstaged.ts', worktreeStatus: 'M' })],
        untracked: [makeFileChange({ path: 'src/new.ts', untracked: true, unstaged: false })],
        conflicted: [makeFileChange({ path: 'src/conflict.ts', conflicted: true, unstaged: false })],
      });
      setContext('ws-1', status);

      expect(component.hunkActionMode()).toBe('none');
      expect(component.selectedDiffIsTracked()).toBe(false);

      component.selectedDiffPath.set('src/staged.ts');
      component.selectedDiffStaged.set(true);
      expect(component.selectedDiffIsUntracked()).toBe(false);
      expect(component.selectedDiffIsConflicted()).toBe(false);
      expect(component.selectedDiffIsTracked()).toBe(true);
      expect(component.hunkActionMode()).toBe('staged');
      expect(component.diffPanelTitle()).toBe('Live Datei-Diff — src/staged.ts');

      component.selectedDiffPath.set('src/unstaged.ts');
      component.selectedDiffStaged.set(false);
      expect(component.hunkActionMode()).toBe('unstaged');

      component.selectedDiffPath.set('src/new.ts');
      expect(component.selectedDiffIsUntracked()).toBe(true);
      expect(component.selectedDiffIsTracked()).toBe(false);
      expect(component.hunkActionMode()).toBe('none');

      component.selectedDiffPath.set('src/conflict.ts');
      expect(component.selectedDiffIsConflicted()).toBe(true);
      expect(component.selectedDiffIsTracked()).toBe(true);
      expect(component.hunkActionMode()).toBe('none');
    });
  });

  describe('search filtering', () => {
    beforeEach(() => {
      const status = makeStatus({
        staged: [
          makeFileChange({
            path: 'src/renamed.ts',
            oldPath: 'src/legacy-auth.ts',
            indexStatus: 'R',
            staged: true,
            unstaged: false,
          }),
        ],
        unstaged: [makeFileChange({ path: 'frontend/app.component.ts' })],
        untracked: [makeFileChange({ path: 'docs/guide.md', untracked: true, unstaged: false })],
      });
      setContext('ws-1', status);
    });

    it('filters by path and oldPath case-insensitively and updates computed titles and badge count', () => {
      setFilterInput('  LEGACY-AUTH  ');

      expect(component.normalizedFileFilter()).toBe('legacy-auth');
      expect(component.filteredStaged().map((f) => f.path)).toEqual(['src/renamed.ts']);
      expect(component.filteredUnstagedAndUntracked()).toEqual([]);
      expect(component.filteredChangedCount()).toBe(1);
      expect(component.stagedPanelTitle()).toBe('Staged Änderungen (1 / 1)');
      expect(component.unstagedPanelTitle()).toBe('Unstaged & Untracked (0 / 2)');
      expect(getEl('.gcp-filter-row z-badge')?.textContent?.trim()).toBe('1 / 3');
      expect(root().textContent).toContain(
        'Keine unstaged/untracked Dateien passend zu „LEGACY-AUTH“.',
      );

      setFilterInput('guide');
      expect(component.filteredStaged()).toEqual([]);
      expect(component.filteredUnstagedAndUntracked().map((f) => f.path)).toEqual(['docs/guide.md']);
      expect(component.stagedPanelTitle()).toBe('Staged Änderungen (0 / 1)');
      expect(component.unstagedPanelTitle()).toBe('Unstaged & Untracked (1 / 2)');
      expect(root().textContent).toContain('Keine gestagten Dateien passend zu „guide“.');
    });

    it('clears the filter via Escape key and reset button', () => {
      setFilterInput('guide');
      const input = getEl<HTMLInputElement>('input[data-page-search]');
      input?.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
      fixture.detectChanges();

      expect(component.fileFilter()).toBe('');
      expect(component.filteredChangedCount()).toBe(3);
      expect(component.stagedPanelTitle()).toBe('Staged Änderungen (1)');
      expect(component.unstagedPanelTitle()).toBe('Unstaged & Untracked (2)');

      setFilterInput('app');
      const resetBtn = getEl<HTMLButtonElement>('button[aria-label="Dateifilter zurücksetzen"]');
      expect(resetBtn).not.toBeNull();
      resetBtn?.click();
      fixture.detectChanges();

      expect(component.fileFilter()).toBe('');
      expect(component.filteredChangedCount()).toBe(3);
    });
  });

  describe('stage, unstage, discard, hunk, and keyboard actions', () => {
    it('stages a single file and all files, handling backend errors and emitting statusChanged', async () => {
      const status = makeStatus({
        unstaged: [makeFileChange({ path: 'src/app.ts' })],
        untracked: [makeFileChange({ path: 'src/new.ts', untracked: true, unstaged: false })],
      });
      setContext('ws-1', status, 'layer-api');

      const statusChangedSpy = vi.fn<() => void>();
      const sub = component.statusChanged.subscribe(statusChangedSpy);

      const stageBtn = getEl<HTMLButtonElement>('button[aria-label="Stage src/app.ts"]');
      expect(stageBtn).not.toBeNull();
      stageBtn?.click();
      fixture.detectChanges();

      expect(component.mutatingFile()).toBe('stage::src/app.ts');
      const stageReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/stage');
      expect(stageReq.request.method).toBe('POST');
      expect(stageReq.request.body).toEqual({ layerId: 'layer-api', paths: ['src/app.ts'] });
      stageReq.flush({ success: true } satisfies GitActionResult);
      await flushMicrotasks();

      expect(component.mutatingFile()).toBe('');
      expect(statusChangedSpy).toHaveBeenCalledTimes(1);

      const failPromise = component.stageFile('src/new.ts');
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/stage')
        .flush({ success: false, error: 'Index gesperrt' } satisfies GitActionResult);
      await failPromise;

      expect(toastMock.error).toHaveBeenCalledWith('Index gesperrt');
      expect(statusChangedSpy).toHaveBeenCalledTimes(2);

      fixture.detectChanges();
      const stageAllBtn = getAll<HTMLButtonElement>('button').find(
        (b) => b.textContent?.trim() === 'Alle stagen',
      );
      stageAllBtn?.click();
      const stageAllReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/stage');
      expect(stageAllReq.request.body).toEqual({ layerId: 'layer-api', all: true });
      stageAllReq.flush({ success: true } satisfies GitActionResult);
      await flushMicrotasks();

      expect(toastMock.success).toHaveBeenCalledWith('Alle Änderungen gestaged.');
      expect(statusChangedSpy).toHaveBeenCalledTimes(3);
      sub.unsubscribe();
    });

    it('unstages a single file and all files, reporting HTTP and response failures', async () => {
      const status = makeStatus({
        staged: [makeFileChange({ path: 'src/staged.ts', indexStatus: 'M', staged: true, unstaged: false })],
      });
      setContext('ws-1', status);

      const statusChangedSpy = vi.fn<() => void>();
      const sub = component.statusChanged.subscribe(statusChangedSpy);

      const unstageBtn = getEl<HTMLButtonElement>('button[aria-label="Unstage src/staged.ts"]');
      unstageBtn?.click();
      const unstageReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/unstage');
      expect(unstageReq.request.method).toBe('POST');
      expect(unstageReq.request.body).toEqual({ layerId: undefined, paths: ['src/staged.ts'] });
      unstageReq.flush({ success: true } satisfies GitActionResult);
      await flushMicrotasks();

      expect(statusChangedSpy).toHaveBeenCalledTimes(1);

      const unstageAllBtn = getAll<HTMLButtonElement>('button').find(
        (b) => b.textContent?.trim() === 'Alle unstagen',
      );
      unstageAllBtn?.click();
      const unstageAllReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/unstage');
      expect(unstageAllReq.request.body).toEqual({ layerId: undefined, all: true });
      unstageAllReq.flush({ success: true } satisfies GitActionResult);
      await flushMicrotasks();

      expect(toastMock.success).toHaveBeenCalledWith('Alle gestagten Änderungen zurückgesetzt.');
      expect(statusChangedSpy).toHaveBeenCalledTimes(2);

      const errPromise = component.unstageAll();
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/unstage')
        .flush({ error: 'Unstage fehlgeschlagen' }, { status: 500, statusText: 'Server Error' });
      await errPromise;

      expect(toastMock.error).toHaveBeenCalledWith('Unstage fehlgeschlagen');
      expect(component.mutatingFile()).toBe('');
      sub.unsubscribe();
    });

    it('discards tracked and untracked files and handles confirmed discard-all flow', async () => {
      const tracked = makeFileChange({ path: 'src/tracked.ts', untracked: false });
      const untracked = makeFileChange({
        path: 'tmp/new.txt',
        untracked: true,
        unstaged: false,
      });
      setContext('ws-1', makeStatus({ unstaged: [tracked], untracked: [untracked] }));

      const statusChangedSpy = vi.fn<() => void>();
      const sub = component.statusChanged.subscribe(statusChangedSpy);

      getEl<HTMLButtonElement>('button[aria-label="Verwerfen src/tracked.ts"]')?.click();
      const trackedReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/discard');
      expect(trackedReq.request.method).toBe('POST');
      expect(trackedReq.request.body).toEqual({
        layerId: undefined,
        paths: ['src/tracked.ts'],
        includeUntracked: false,
      });
      trackedReq.flush({ success: true } satisfies GitActionResult);
      await flushMicrotasks();

      expect(toastMock.success).toHaveBeenCalledWith('Änderungen in „src/tracked.ts“ verworfen.');

      getEl<HTMLButtonElement>('button[aria-label="Verwerfen tmp/new.txt"]')?.click();
      const untrackedReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/discard');
      expect(untrackedReq.request.body).toEqual({
        layerId: undefined,
        paths: ['tmp/new.txt'],
        includeUntracked: true,
      });
      untrackedReq.flush({ success: false, error: 'Datei schreibgeschützt' } satisfies GitActionResult);
      await flushMicrotasks();

      expect(toastMock.error).toHaveBeenCalledWith('Datei schreibgeschützt');

      const discardAllBtn = getAll<HTMLButtonElement>('button').find(
        (b) => b.textContent?.trim() === 'Alle verwerfen',
      );
      discardAllBtn?.click();
      fixture.detectChanges();

      expect(component.confirmDiscardAll()).toBe(true);
      expect(getEl('.gcp-confirm-bar[role="alert"]')).not.toBeNull();

      const cancelBtn = getAll<HTMLButtonElement>('.gcp-confirm-bar button').find(
        (b) => b.textContent?.trim() === 'Abbrechen',
      );
      cancelBtn?.click();
      fixture.detectChanges();
      expect(component.confirmDiscardAll()).toBe(false);
      expect(getEl('.gcp-confirm-bar')).toBeNull();

      discardAllBtn?.click();
      fixture.detectChanges();
      const confirmBtn = getAll<HTMLButtonElement>('.gcp-confirm-bar button').find(
        (b) => b.textContent?.trim() === 'Ja, alle verwerfen',
      );
      confirmBtn?.click();

      const discardAllReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/discard');
      expect(discardAllReq.request.body).toEqual({
        layerId: undefined,
        includeUntracked: true,
      });
      discardAllReq.flush({ success: true } satisfies GitActionResult);
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.confirmDiscardAll()).toBe(false);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Alle unstaged & untracked Änderungen verworfen.',
      );
      expect(statusChangedSpy).toHaveBeenCalledTimes(3);
      sub.unsubscribe();
    });

    it('runs stage, unstage, and discard hunk patch mutations', async () => {
      setContext('ws-1', makeStatus({ unstaged: [makeFileChange({ path: 'src/app.ts' })] }), 'l1');
      const statusChangedSpy = vi.fn<() => void>();
      const sub = component.statusChanged.subscribe(statusChangedSpy);
      const ev = makeHunkEvent({ hunkIndex: 2 });

      const stagePromise = component.onStageHunk(ev);
      expect(component.hunkBusyIndex()).toBe(2);
      const stageReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/stage-patch');
      expect(stageReq.request.body).toEqual({ layerId: 'l1', patch: ev.patch });
      stageReq.flush({ action: 'stage-patch', success: true } satisfies GitPatchOpResult);
      await stagePromise;
      expect(component.hunkBusyIndex()).toBeNull();
      expect(toastMock.success).toHaveBeenCalledWith('Hunk gestaged.');

      const unstagePromise = component.onUnstageHunk(ev);
      const unstageReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/unstage-patch');
      expect(unstageReq.request.body).toEqual({ layerId: 'l1', patch: ev.patch });
      unstageReq.flush({
        action: 'unstage-patch',
        success: false,
        error: 'Patch passt nicht',
      } satisfies GitPatchOpResult);
      await unstagePromise;
      expect(toastMock.error).toHaveBeenCalledWith('Patch passt nicht');

      const discardPromise = component.onDiscardHunk(ev);
      const discardReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/discard-patch');
      expect(discardReq.request.body).toEqual({ layerId: 'l1', patch: ev.patch });
      discardReq.flush({ action: 'discard-patch', success: true } satisfies GitPatchOpResult);
      await discardPromise;
      expect(toastMock.success).toHaveBeenCalledWith('Hunk verworfen.');
      expect(statusChangedSpy).toHaveBeenCalledTimes(3);
      sub.unsubscribe();
    });

    it('supports keyboard navigation and Space stage/unstage while ignoring modifiers and action buttons', async () => {
      vi.useFakeTimers();
      const staged = makeFileChange({ path: 'src/a.ts', indexStatus: 'M', staged: true, unstaged: false });
      const unstaged = makeFileChange({ path: 'src/b.ts', worktreeStatus: 'M' });
      setContext('ws-1', makeStatus({ staged: [staged], unstaged: [unstaged] }));

      const stagedList = getEl<HTMLElement>('[aria-label="Staged Dateien"]');
      expect(stagedList).not.toBeNull();

      stagedList?.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'ArrowDown', ctrlKey: true, bubbles: true }),
      );
      expect(component.selectedDiffPath()).toBe('');

      const actionBtn = getEl<HTMLButtonElement>('button[aria-label="Unstage src/a.ts"]');
      actionBtn?.dispatchEvent(new KeyboardEvent('keydown', { key: 'j', bubbles: true }));
      expect(component.selectedDiffPath()).toBe('');

      stagedList?.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }));
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/diff?path=src%2Fa.ts&staged=true')
        .flush({ path: 'src/a.ts', staged: true, diff: '+a' });
      await flushMicrotasks();

      expect(component.selectedDiffPath()).toBe('src/a.ts');
      expect(component.selectedDiffStaged()).toBe(true);
      expect(scrollIntoViewSpy).toHaveBeenCalledWith({ block: 'nearest' });

      stagedList?.dispatchEvent(new KeyboardEvent('keydown', { key: 'j', bubbles: true }));
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/diff?path=src%2Fb.ts&staged=false')
        .flush({ path: 'src/b.ts', staged: false, diff: '+b' });
      await flushMicrotasks();

      expect(component.selectedDiffPath()).toBe('src/b.ts');
      expect(component.selectedDiffStaged()).toBe(false);

      const unstagedBtn = getFileSelectButton('src/b.ts', false);
      unstagedBtn?.dispatchEvent(
        new KeyboardEvent('keydown', { key: ' ', code: 'Space', bubbles: true }),
      );
      const stageReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/stage');
      expect(stageReq.request.body).toEqual({ layerId: undefined, paths: ['src/b.ts'] });
      stageReq.flush({ success: true } satisfies GitActionResult);
      await flushMicrotasks();

      // Simulate parent status refresh moving src/b.ts from unstaged into staged.
      setContext(
        'ws-1',
        makeStatus({
          staged: [staged, makeFileChange({ path: 'src/b.ts', indexStatus: 'M', staged: true, unstaged: false })],
        }),
      );
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/diff?path=src%2Fb.ts&staged=true')
        .flush({ path: 'src/b.ts', staged: true, diff: '+b staged' });
      await flushMicrotasks();
      fixture.detectChanges();

      const movedBtn = getFileSelectButton('src/b.ts', true);
      expect(movedBtn).not.toBeNull();
      const focusSpy = vi.spyOn(movedBtn as HTMLButtonElement, 'focus');
      vi.runAllTimers();

      expect(component.selectedDiffStaged()).toBe(true);
      expect(focusSpy).toHaveBeenCalledTimes(1);
    });
  });

  describe('selecting files to load diff and blame', () => {
    it('loads staged and unstaged diffs, renders viewer output, and shows active state', async () => {
      const status = makeStatus({
        staged: [makeFileChange({ path: 'src/app.ts', indexStatus: 'M', staged: true, unstaged: false })],
        untracked: [makeFileChange({ path: 'src/notes.md', untracked: true, unstaged: false })],
      });
      setContext('ws-1', status);

      getFileSelectButton('src/app.ts', true)?.click();
      fixture.detectChanges();

      const stagedDiffReq = httpMock.expectOne(
        '/api/workspaces/ws-1/git/client/diff?path=src%2Fapp.ts&staged=true',
      );
      expect(stagedDiffReq.request.method).toBe('GET');
      expect(root().textContent).toContain('Lade Diff für src/app.ts …');

      stagedDiffReq.flush({
        path: 'src/app.ts',
        staged: true,
        diff: '@@ -1 +1 @@\n-old\n+new',
      });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.isDiffSelected('src/app.ts', true)).toBe(true);
      expect(component.diffPanelTitle()).toBe('Live Datei-Diff — src/app.ts');
      expect(getEl('.gcp-file-row--active')).not.toBeNull();
      expect(getEl('app-git-diff-viewer')?.textContent).toContain('+new');
      expect(
        getAll<HTMLButtonElement>('.gcp-diff-panel button').some(
          (b) => (b.textContent ?? '').includes('Blame') && !(b.textContent ?? '').includes('schließen'),
        ),
      ).toBe(true);

      getFileSelectButton('src/notes.md', false)?.click();
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/diff?path=src%2Fnotes.md&staged=false')
        .flush({ path: 'src/notes.md', staged: false, diff: '' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.selectedDiffIsUntracked()).toBe(true);
      expect(component.hunkActionMode()).toBe('none');
      expect(
        getAll<HTMLButtonElement>('.gcp-diff-panel button').some((b) =>
          (b.textContent ?? '').includes('Blame'),
        ),
      ).toBe(false);
    });

    it('loads, reloads, renders fallback short SHA, and closes blame when toggled or switching files', async () => {
      const status = makeStatus({
        unstaged: [
          makeFileChange({ path: 'src/first.ts' }),
          makeFileChange({ path: 'src/second.ts' }),
        ],
      });
      setContext('ws-1', status, 'layer-web');

      getFileSelectButton('src/first.ts', false)?.click();
      httpMock
        .expectOne(
          '/api/workspaces/ws-1/git/client/diff?path=src%2Ffirst.ts&staged=false&layerId=layer-web',
        )
        .flush({ path: 'src/first.ts', staged: false, diff: '+first' });
      await flushMicrotasks();
      fixture.detectChanges();

      const blameBtn = getAll<HTMLButtonElement>('.gcp-diff-panel button').find(
        (b) => (b.textContent ?? '').includes('Blame') && !(b.textContent ?? '').includes('schließen'),
      );
      expect(blameBtn).toBeDefined();
      blameBtn?.click();
      fixture.detectChanges();

      const blameReq = httpMock.expectOne(
        '/api/workspaces/ws-1/git/client/blame?path=src%2Ffirst.ts&layerId=layer-web&maxLines=2000',
      );
      expect(blameReq.request.method).toBe('GET');
      expect(component.diffPanelTitle()).toBe('Git Blame — src/first.ts');
      expect(root().textContent).toContain('Lade Blame-Annotationen für src/first.ts …');

      blameReq.flush({
        path: 'src/first.ts',
        lines: [
          makeBlameLine({ lineNumber: 1, short: 'abc1234', author: 'Ada', content: 'line one' }),
          makeBlameLine({
            lineNumber: 2,
            hash: 'fedcba9876543210',
            short: '',
            author: 'Grace',
            content: 'line two',
          }),
        ],
      } satisfies BlameResponse);
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getEl('.gcp-blame-box')?.textContent).toContain('2 Zeilen');
      expect(getEl('.gcp-blame-box')?.textContent).toContain('abc1234');
      expect(getEl('.gcp-blame-box')?.textContent).toContain('fedcba9');
      expect(getEl('.gcp-blame-box')?.textContent).toContain('Grace');
      expect(getEl('.gcp-blame-box')?.textContent).toContain('line two');

      getEl<HTMLButtonElement>('button[aria-label="Diff neu laden"]')?.click();
      httpMock
        .expectOne(
          '/api/workspaces/ws-1/git/client/blame?path=src%2Ffirst.ts&layerId=layer-web&maxLines=2000',
        )
        .flush({ path: 'src/first.ts', lines: [] } satisfies BlameResponse);
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getEl('.gcp-blame-box')?.textContent).toContain('Keine Blame-Zeilen vorhanden');

      getFileSelectButton('src/second.ts', false)?.click();
      httpMock
        .expectOne(
          '/api/workspaces/ws-1/git/client/diff?path=src%2Fsecond.ts&staged=false&layerId=layer-web',
        )
        .flush({ path: 'src/second.ts', staged: false, diff: '+second' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.blameOpen()).toBe(false);
      expect(component.diffPanelTitle()).toBe('Live Datei-Diff — src/second.ts');
    });

    it('ignores stale out-of-order diff and blame responses', async () => {
      const status = makeStatus({
        unstaged: [
          makeFileChange({ path: 'src/a.ts' }),
          makeFileChange({ path: 'src/b.ts' }),
        ],
      });
      setContext('ws-1', status);

      component.selectDiffFile('src/a.ts', false);
      const staleDiff = httpMock.expectOne(
        '/api/workspaces/ws-1/git/client/diff?path=src%2Fa.ts&staged=false',
      );
      component.selectDiffFile('src/b.ts', false);
      const freshDiff = httpMock.expectOne(
        '/api/workspaces/ws-1/git/client/diff?path=src%2Fb.ts&staged=false',
      );

      freshDiff.flush({ path: 'src/b.ts', staged: false, diff: '+fresh-b' });
      await flushMicrotasks();
      staleDiff.flush({ path: 'src/a.ts', staged: false, diff: '+stale-a' });
      await flushMicrotasks();

      expect(component.diffText()).toBe('+fresh-b');
      expect(component.loadingDiff()).toBe(false);

      const blamePromise = component.toggleBlame();
      const staleBlame = httpMock.expectOne(
        '/api/workspaces/ws-1/git/client/blame?path=src%2Fb.ts&maxLines=2000',
      );
      component.closeBlame();
      staleBlame.flush({
        path: 'src/b.ts',
        lines: [makeBlameLine({ content: 'stale blame line' })],
      } satisfies BlameResponse);
      await blamePromise;

      expect(component.blameOpen()).toBe(false);
      expect(component.blameLines()).toEqual([]);
      expect(component.loadingBlame()).toBe(false);
    });

    it('syncs selected diff across status updates and clears selection when removed', async () => {
      const file = makeFileChange({ path: 'src/sync.ts' });
      setContext('ws-1', makeStatus({ unstaged: [file] }));

      component.selectDiffFile('src/sync.ts', false);
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/diff?path=src%2Fsync.ts&staged=false')
        .flush({ path: 'src/sync.ts', staged: false, diff: '+unstaged' });
      await flushMicrotasks();

      setContext(
        'ws-1',
        makeStatus({
          staged: [makeFileChange({ path: 'src/sync.ts', indexStatus: 'M', staged: true, unstaged: false })],
        }),
      );
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/diff?path=src%2Fsync.ts&staged=true')
        .flush({ path: 'src/sync.ts', staged: true, diff: '+staged' });
      await flushMicrotasks();

      expect(component.selectedDiffStaged()).toBe(true);
      expect(component.diffText()).toBe('+staged');

      setContext('ws-1', makeStatus());
      fixture.detectChanges();

      expect(component.selectedDiffPath()).toBe('');
      expect(component.selectedDiffStaged()).toBe(false);
      expect(component.diffText()).toBe('');
      expect(component.diffPanelTitle()).toBe('Live Datei-Diff');
    });
  });

  describe('error alerts', () => {
    it('renders diff error alert on HTTP failure and clears it after a successful selection', async () => {
      const status = makeStatus({
        unstaged: [
          makeFileChange({ path: 'src/broken.ts' }),
          makeFileChange({ path: 'src/ok.ts' }),
        ],
      });
      setContext('ws-1', status);

      getFileSelectButton('src/broken.ts', false)?.click();
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/diff?path=src%2Fbroken.ts&staged=false')
        .flush({ error: 'Diff-Backend nicht erreichbar' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      fixture.detectChanges();

      const alert = getEl<HTMLElement>('z-alert[role="alert"]');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--danger')).toBe(true);
      expect(alert?.textContent).toContain('Diff konnte nicht geladen werden');
      expect(alert?.textContent).toContain('Diff-Backend nicht erreichbar');
      expect(component.loadingDiff()).toBe(false);
      expect(component.diffText()).toBe('');

      getFileSelectButton('src/ok.ts', false)?.click();
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/diff?path=src%2Fok.ts&staged=false')
        .flush({ path: 'src/ok.ts', staged: false, diff: '+healthy' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getEl('z-alert')).toBeNull();
      expect(component.diffError()).toBe('');
      expect(component.diffText()).toBe('+healthy');
    });

    it('renders blame error alert on HTTP failure and uses fallback text when error lacks details', async () => {
      setContext('ws-1', makeStatus({ unstaged: [makeFileChange({ path: 'src/app.ts' })] }));

      component.selectDiffFile('src/app.ts', false);
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/diff?path=src%2Fapp.ts&staged=false')
        .flush({ path: 'src/app.ts', staged: false, diff: '+ok' });
      await flushMicrotasks();

      const blamePromise = component.toggleBlame();
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/blame?path=src%2Fapp.ts&maxLines=2000')
        .flush({ error: 'Blame-Prozess abgebrochen' }, { status: 500, statusText: 'Server Error' });
      await blamePromise;
      fixture.detectChanges();

      const alert = getEl<HTMLElement>('z-alert[role="alert"]');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--danger')).toBe(true);
      expect(alert?.textContent).toContain('Git Blame konnte nicht geladen werden');
      expect(alert?.textContent).toContain('Blame-Prozess abgebrochen');
      expect(component.blameLines()).toEqual([]);
      expect(component.loadingBlame()).toBe(false);

      const backBtn = getAll<HTMLButtonElement>('.gcp-blame-bar button').find((b) =>
        b.textContent?.includes('Zurück zum Diff'),
      );
      backBtn?.click();
      fixture.detectChanges();

      expect(component.blameOpen()).toBe(false);
      expect(component.blameError()).toBe('');
      expect(getEl('z-alert')).toBeNull();

      const gitApi = TestBed.inject(GitClientApiService);
      vi.spyOn(gitApi, 'getFileDiff').mockRejectedValueOnce(new Error(''));
      component.selectDiffFile('src/app.ts', false);
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.diffError()).toBe('Datei-Diff konnte nicht geladen werden.');
      expect(getEl('z-alert')?.textContent).toContain('Datei-Diff konnte nicht geladen werden.');
    });
  });
});
