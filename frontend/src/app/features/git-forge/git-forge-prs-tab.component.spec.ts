import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { type WritableSignal, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type {
  DetectedForgeRepo,
  ForgeAIFixResponse,
  ForgeAIReviewResponse,
  ForgePRComment,
  ForgePRFileDiff,
  ForgePullRequest,
} from '../../core/forge.models';
import type { Workspace } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import {
  GitForgePrsTabComponent,
  defaultForgeNewPRFormDraft,
} from './git-forge-prs-tab.component';

interface MockWorkstationStateService {
  readonly selectedWorkspace: WritableSignal<Workspace | null>;
  readonly activeProvider: WritableSignal<string>;
}

interface MockToast {
  readonly info: ReturnType<typeof vi.fn<ZToast['info']>>;
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

function makeWorkspace(id = 'ws-1'): Workspace {
  return {
    id,
    name: `Workspace ${id}`,
    path: `/srv/${id}`,
    group: 'default',
    defaultProvider: 'claude-code',
    createdAt: '2026-12-01T10:00:00.000Z',
    hasHarness: true,
    hasClaudeDir: false,
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
  };
}

function makeDetectedRepo(overrides: Partial<DetectedForgeRepo> = {}): DetectedForgeRepo {
  return {
    repoPath: '/srv/ws-1',
    detected: true,
    provider: 'github',
    instanceId: 'inst-gh',
    instanceName: 'GitHub Cloud',
    baseUrl: 'https://github.com',
    owner: 'Zenit-Hosting-de',
    repo: 'zenit-ops',
    fullPath: 'Zenit-Hosting-de/zenit-ops',
    hasAuth: true,
    ...overrides,
  };
}

function makePR(overrides: Partial<ForgePullRequest> = {}): ForgePullRequest {
  const number = overrides.number ?? 42;
  const provider = overrides.provider ?? 'github';
  return {
    number,
    title: 'feat: Improve PR review panel',
    body: 'Detailed summary for reviewers.',
    state: 'open',
    draft: false,
    author: 'alice',
    sourceBranch: 'feat/pr-panel',
    targetBranch: 'main',
    url:
      provider === 'gitlab'
        ? `https://gitlab.example.com/group/app/-/merge_requests/${number}`
        : `https://github.com/Zenit-Hosting-de/zenit-ops/pull/${number}`,
    mergeable: 'mergeable',
    labels: ['frontend'],
    provider,
    additions: 12,
    deletions: 4,
    changedFiles: 2,
    headSha: 'abcdef1234567890',
    updatedAt: '2026-12-27T11:30:00.000Z',
    ...overrides,
  };
}

function makeFileDiff(overrides: Partial<ForgePRFileDiff> = {}): ForgePRFileDiff {
  return {
    path: 'src/app/example.ts',
    status: 'modified',
    additions: 8,
    deletions: 2,
    patch: '@@ -1,2 +1,2 @@\n-const a = 1;\n+const a = 2;',
    ...overrides,
  };
}

function makeComment(overrides: Partial<ForgePRComment> = {}): ForgePRComment {
  return {
    id: 'c-1',
    author: 'bob',
    body: 'Looks good overall.',
    url: 'https://github.com/Zenit-Hosting-de/zenit-ops/pull/42#issuecomment-1',
    createdAt: '2026-12-27T12:00:00.000Z',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 8; i += 1) {
    await Promise.resolve();
  }
}

describe('GitForgePrsTabComponent', () => {
  let fixture: ComponentFixture<GitForgePrsTabComponent>;
  let component: GitForgePrsTabComponent;
  let httpMock: HttpTestingController;
  let stateMock: MockWorkstationStateService;
  let toastMock: MockToast;

  const getRoot = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getEl = <T extends HTMLElement>(selector: string, root: ParentNode = getRoot()): T | null =>
    root.querySelector<T>(selector);

  const getButtonContaining = (text: string, root: ParentNode = getRoot()): HTMLButtonElement => {
    const buttons = Array.from(root.querySelectorAll<HTMLButtonElement>('button'));
    const match = buttons.find((btn) => btn.textContent?.includes(text));
    if (!match) {
      throw new Error(`Expected button containing "${text}"`);
    }
    return match;
  };

  const getSubmitButtonContaining = (
    text: string,
    root: ParentNode = getRoot(),
  ): HTMLButtonElement => {
    const buttons = Array.from(root.querySelectorAll<HTMLButtonElement>('button[type="submit"]'));
    const match = buttons.find((btn) => btn.textContent?.includes(text));
    if (!match) {
      throw new Error(`Expected submit button containing "${text}"`);
    }
    return match;
  };

  const getDetailRoot = (): HTMLElement => {
    const el = getEl('app-git-forge-pr-detail');
    if (!el) {
      throw new Error('Expected app-git-forge-pr-detail to be rendered');
    }
    return el;
  };

  const setInputValue = async (
    selector: string,
    value: string,
    root: ParentNode = getRoot(),
  ): Promise<void> => {
    await fixture.whenStable();
    const input = root.querySelector<HTMLInputElement>(selector);
    if (!input) {
      throw new Error(`Expected input matching "${selector}"`);
    }
    input.value = value;
    input.dispatchEvent(new Event('input'));
    fixture.detectChanges();
  };

  const setTextareaValue = async (
    selector: string,
    value: string,
    root: ParentNode = getRoot(),
  ): Promise<void> => {
    await fixture.whenStable();
    const textarea = root.querySelector<HTMLTextAreaElement>(selector);
    if (!textarea) {
      throw new Error(`Expected textarea matching "${selector}"`);
    }
    textarea.value = value;
    textarea.dispatchEvent(new Event('input'));
    fixture.detectChanges();
  };

  const setSelectValue = async (
    selector: string,
    value: string,
    root: ParentNode = getRoot(),
  ): Promise<void> => {
    await fixture.whenStable();
    const select = root.querySelector<HTMLSelectElement>(selector);
    if (!select) {
      throw new Error(`Expected select matching "${selector}"`);
    }
    select.value = value;
    select.dispatchEvent(new Event('change'));
    fixture.detectChanges();
  };

  const flushPRDetailRequests = (
    wsId: string,
    prNumber: number,
    options: {
      layerId?: string;
      pr?: ForgePullRequest;
      files?: ForgePRFileDiff[];
      comments?: ForgePRComment[];
    } = {},
  ): void => {
    const suffix = options.layerId ? `?layerId=${encodeURIComponent(options.layerId)}` : '';
    const repo = makeDetectedRepo();
    httpMock
      .expectOne(`/api/workspaces/${wsId}/forge/prs/${prNumber}${suffix}`)
      .flush({ repo, pr: options.pr ?? makePR({ number: prNumber }) });
    httpMock
      .expectOne(`/api/workspaces/${wsId}/forge/prs/${prNumber}/files${suffix}`)
      .flush({ repo, files: options.files ?? [] });
    httpMock
      .expectOne(`/api/workspaces/${wsId}/forge/prs/${prNumber}/comments${suffix}`)
      .flush({ repo, comments: options.comments ?? [] });
  };

  beforeEach(async () => {
    stateMock = {
      selectedWorkspace: signal<Workspace | null>(makeWorkspace('ws-1')),
      activeProvider: signal<string>('claude-code'),
    };

    toastMock = {
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 2),
      warning: vi.fn<ZToast['warning']>(() => 3),
      error: vi.fn<ZToast['error']>(() => 4),
    };

    await TestBed.configureTestingModule({
      imports: [GitForgePrsTabComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: WorkstationStateService, useValue: stateMock },
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    fixture = TestBed.createComponent(GitForgePrsTabComponent);
    component = fixture.componentInstance;
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    fixture.destroy();
    httpMock.verify();
    vi.restoreAllMocks();
    TestBed.resetTestingModule();
  });

  describe('workspace and detection states', () => {
    it('renders empty workspace state and skips HTTP requests when workspaceId or selectedWorkspace is missing', async () => {
      stateMock.selectedWorkspace.set(null);
      fixture.detectChanges();

      expect(component).toBeTruthy();
      expect(getEl('z-empty-state')?.textContent).toContain('Kein Workspace ausgewählt');
      expect(getEl('a[href="/repos"]')?.textContent).toContain('Workspaces anzeigen');
      expect(getEl('z-table-container')).toBeNull();

      await component.loadPRs();
      await component.openPRDetail(makePR());
      await component.createPR();
      await component.mergePR(makePR());
      await component.submitPRReview(makePR());
      await component.runAIReviewPR(makePR());
      await component.runAIFixPR(makePR());
      httpMock.expectNone((req) => req.url.includes('/forge/prs'));
    });

    it('shows warning alert for undetected remote and emits openInstancesTab on click', () => {
      const emitSpy = vi.spyOn(component.openInstancesTab, 'emit');

      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.componentRef.setInput(
        'activeDetected',
        makeDetectedRepo({ detected: false, fullPath: undefined, error: 'Kein passender Remote' }),
      );
      fixture.detectChanges();

      const alert = getEl('z-alert');
      expect(alert?.textContent).toContain('Kein GitHub- oder GitLab-Remote für diese Ebene erkannt');
      expect(alert?.textContent).toContain('Kein passender Remote');

      getButtonContaining('Instanzen öffnen', alert ?? getRoot()).click();
      expect(emitSpy).toHaveBeenCalledTimes(1);
    });

    it('renders fallback warning copy when undetected remote has no error string', () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.componentRef.setInput(
        'activeDetected',
        makeDetectedRepo({ detected: false, error: undefined }),
      );
      fixture.detectChanges();

      expect(getEl('z-alert')?.textContent).toContain(
        'Prüfe die Git-Remote-URL oder lege eine passende Custom-Instanz im Tab „Instanzen“ an.',
      );
    });
  });

  describe('PR list, loading, empty, error, and filters', () => {
    it('tracks loading state, renders GitHub/GitLab PR rows, badges, merge controls, and safe external links', async () => {
      const ghOpen = makePR({
        number: 42,
        provider: 'github',
        title: 'feat: Harden webhook auth',
        draft: true,
        mergeable: 'mergeable',
        labels: ['security', 'api'],
        sourceBranch: 'feat/webhooks',
        targetBranch: 'main',
        author: 'alice',
        state: 'open',
      });
      const glMerged = makePR({
        number: 17,
        provider: 'gitlab',
        title: 'fix: Pipeline retry guard',
        draft: false,
        mergeable: 'conflicting',
        labels: [],
        sourceBranch: 'fix/retry',
        targetBranch: 'develop',
        author: undefined,
        state: 'merged',
        url: '',
      });

      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.componentRef.setInput('layerId', 'backend');
      fixture.componentRef.setInput('activeDetected', makeDetectedRepo());
      fixture.detectChanges();

      const loadPromise = component.loadPRs();
      fixture.detectChanges();

      expect(component.loadingPRs()).toBe(true);
      expect(getEl('z-empty-state')).toBeNull();
      expect(getEl('z-table-container')).not.toBeNull();

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/prs?layerId=backend&state=open&limit=50');
      expect(req.request.method).toBe('GET');
      req.flush({ repo: makeDetectedRepo(), prs: [ghOpen, glMerged] });

      await loadPromise;
      fixture.detectChanges();

      expect(component.loadingPRs()).toBe(false);
      expect(component.prsError()).toBe('');
      expect(component.prs()).toEqual([ghOpen, glMerged]);

      const text = getRoot().textContent ?? '';
      expect(text).toContain('Pull & Merge Requests — Zenit-Hosting-de/zenit-ops');
      expect(text).toContain('#42');
      expect(text).toContain('feat: Harden webhook auth');
      expect(text).toContain('Entwurf');
      expect(text).toContain('Mergebar');
      expect(text).toContain('security');
      expect(text).toContain('api');
      expect(text).toContain('feat/webhooks → main');
      expect(text).toContain('alice');
      expect(text).toContain('!17');
      expect(text).toContain('Konflikte');
      expect(text).toContain('fix/retry → develop');
      expect(text).toContain('—');

      const extLink = getEl<HTMLAnchorElement>('a[aria-label="Pull Request #42 auf Forge öffnen"]');
      expect(extLink).not.toBeNull();
      expect(extLink?.getAttribute('href')).toBe(ghOpen.url);
      expect(extLink?.getAttribute('target')).toBe('_blank');
      expect(extLink?.getAttribute('rel')).toBe('noopener noreferrer');
      expect(getEl('a[aria-label="Pull Request !17 auf Forge öffnen"]')).toBeNull();

      const rows = Array.from(getRoot().querySelectorAll<HTMLTableRowElement>('tbody tr'));
      expect(rows).toHaveLength(2);
      expect(getEl('select[aria-label="Merge-Methode für Nr. 42"]', rows[0])).not.toBeNull();
      expect(getEl('.forge-merge-row', rows[0])?.textContent).toContain('Merge');
      expect(getEl('select[aria-label="Merge-Methode für Nr. 17"]', rows[1])).toBeNull();
      expect(getEl('.forge-merge-row', rows[1])?.textContent).not.toContain('Merge');
    });

    it('renders empty state with filter label when no PRs are returned and updates filter via select', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();
      await fixture.whenStable();

      const initialText = getEl('z-empty-state')?.textContent ?? '';
      expect(initialText).toContain('Keine Pull oder Merge Requests gefunden');
      expect(initialText).toContain('Offen');

      await setSelectValue('select[aria-label="PR-Status filtern"]', 'closed');

      expect(component.prStateFilter()).toBe('closed');
      const closedReq = httpMock.expectOne('/api/workspaces/ws-1/forge/prs?state=closed&limit=50');
      expect(closedReq.request.method).toBe('GET');
      closedReq.flush({ repo: makeDetectedRepo(), prs: [] });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(getEl('z-empty-state')?.textContent).toContain('Geschlossen');

      await setSelectValue('select[aria-label="PR-Status filtern"]', 'all');
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/prs?state=all&limit=50')
        .flush({ repo: makeDetectedRepo(), prs: [makePR({ number: 55 })] });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.prStateFilter()).toBe('all');
      expect(component.prs()).toHaveLength(1);
      expect(getEl('z-empty-state')).toBeNull();
    });

    it('displays alert, clears PR list, and resets loading state on loadPRs error', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      const firstLoad = component.loadPRs();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/prs?state=open&limit=50')
        .flush({ repo: makeDetectedRepo(), prs: [makePR()] });
      await firstLoad;
      fixture.detectChanges();
      expect(component.prs()).toHaveLength(1);

      getButtonContaining('Aktualisieren').click();
      fixture.detectChanges();

      const failReq = httpMock.expectOne('/api/workspaces/ws-1/forge/prs?state=open&limit=50');
      failReq.flush(
        { error: 'Forge API nicht erreichbar' },
        { status: 502, statusText: 'Bad Gateway' },
      );

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loadingPRs()).toBe(false);
      expect(component.prs()).toEqual([]);
      expect(component.prsError()).toBe('Forge API nicht erreichbar');
      const alert = getEl('z-alert[role="alert"]');
      expect(alert?.textContent).toContain('Pull & Merge Requests konnten nicht geladen werden');
      expect(alert?.textContent).toContain('Forge API nicht erreichbar');
    });

    it('supports wsIdOverride and empty layerIdOverride when loading PRs', async () => {
      stateMock.selectedWorkspace.set(makeWorkspace('ws-override'));
      fixture.componentRef.setInput('workspaceId', 'ws-override');
      fixture.componentRef.setInput('layerId', 'api');
      fixture.detectChanges();

      const loadPromise = component.loadPRs('ws-override', '');
      const req = httpMock.expectOne('/api/workspaces/ws-override/forge/prs?state=open&limit=50');
      expect(req.request.method).toBe('GET');
      req.flush({ repo: makeDetectedRepo(), prs: [makePR({ number: 88 })] });

      await loadPromise;
      expect(component.prs().map((pr) => pr.number)).toEqual([88]);
    });
  });

  describe('stale-response guards and context resets', () => {
    it('ignores stale list success and error responses after resetForWorkspaceChange', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      const staleLoad = component.loadPRs();
      const staleReq = httpMock.expectOne('/api/workspaces/ws-1/forge/prs?state=open&limit=50');

      component.prsError.set('alter Fehler');
      component.commentingPRNumber.set(42);
      component.prCommentBody.set('Entwurf');
      component.selectedPRNumber.set(42);
      component.selectedPRDetail.set(makePR({ number: 42 }));

      component.resetForWorkspaceChange();
      expect(component.prs()).toEqual([]);
      expect(component.prsError()).toBe('');
      expect(component.commentingPRNumber()).toBeNull();
      expect(component.prCommentBody()).toBe('');
      expect(component.selectedPRNumber()).toBeNull();
      expect(component.selectedPRDetail()).toBeNull();

      stateMock.selectedWorkspace.set(makeWorkspace('ws-2'));
      fixture.componentRef.setInput('workspaceId', 'ws-2');
      fixture.detectChanges();

      const freshPR = makePR({ number: 99, title: 'Fresh workspace PR' });
      const freshLoad = component.loadPRs();
      const freshReq = httpMock.expectOne('/api/workspaces/ws-2/forge/prs?state=open&limit=50');
      freshReq.flush({ repo: makeDetectedRepo(), prs: [freshPR] });
      await freshLoad;

      staleReq.flush({ error: 'Stale error' }, { status: 500, statusText: 'Internal Server Error' });
      await staleLoad;
      fixture.detectChanges();

      expect(component.prs()).toEqual([freshPR]);
      expect(component.prsError()).toBe('');
      expect(component.loadingPRs()).toBe(false);
    });

    it('ignores stale PR list response after resetForLayerChange', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.componentRef.setInput('layerId', 'layer-a');
      fixture.detectChanges();

      const reqA = component.loadPRs();
      const httpA = httpMock.expectOne('/api/workspaces/ws-1/forge/prs?layerId=layer-a&state=open&limit=50');

      component.commentingPRNumber.set(10);
      component.prCommentBody.set('Alt');
      component.selectedPRNumber.set(10);
      component.selectedPRDetail.set(makePR({ number: 10 }));

      component.resetForLayerChange();
      expect(component.commentingPRNumber()).toBeNull();
      expect(component.prCommentBody()).toBe('');
      expect(component.selectedPRDetail()).toBeNull();

      fixture.componentRef.setInput('layerId', 'layer-b');
      fixture.detectChanges();

      const freshPR = makePR({ number: 21, title: 'Layer B PR' });
      const reqB = component.loadPRs();
      const httpB = httpMock.expectOne('/api/workspaces/ws-1/forge/prs?layerId=layer-b&state=open&limit=50');
      httpB.flush({ repo: makeDetectedRepo(), prs: [freshPR] });
      await reqB;

      httpA.flush({ repo: makeDetectedRepo(), prs: [makePR({ number: 10, title: 'Stale Layer A PR' })] });
      await reqA;

      expect(component.prs()).toEqual([freshPR]);
      expect(component.loadingPRs()).toBe(false);
    });

    it('ignores in-flight loadPRs response if selectedWorkspace changed without explicit reset', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      const inFlight = component.loadPRs();
      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/prs?state=open&limit=50');

      stateMock.selectedWorkspace.set(makeWorkspace('ws-other'));
      req.flush({ repo: makeDetectedRepo(), prs: [makePR({ number: 77 })] });
      await inFlight;

      expect(component.prs()).toEqual([]);
    });

    it('ignores stale PR detail responses after switching PRs or closing the detail panel', async () => {
      const pr10 = makePR({ number: 10, title: 'First PR' });
      const pr11 = makePR({ number: 11, title: 'Second PR' });

      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      const open10 = component.openPRDetail(pr10);
      const d10 = httpMock.expectOne('/api/workspaces/ws-1/forge/prs/10');
      const f10 = httpMock.expectOne('/api/workspaces/ws-1/forge/prs/10/files');
      const c10 = httpMock.expectOne('/api/workspaces/ws-1/forge/prs/10/comments');

      const open11 = component.openPRDetail(pr11);
      flushPRDetailRequests('ws-1', 11, {
        pr: pr11,
        files: [makeFileDiff({ path: 'fresh.ts' })],
        comments: [makeComment({ id: 'fresh-c', body: 'Fresh comment' })],
      });
      await open11;

      const repo = makeDetectedRepo();
      d10.flush({ repo, pr: pr10 });
      f10.flush({ repo, files: [makeFileDiff({ path: 'stale.ts' })] });
      c10.flush({ repo, comments: [makeComment({ id: 'stale-c', body: 'Stale comment' })] });
      await open10;
      fixture.detectChanges();

      expect(component.selectedPRNumber()).toBe(11);
      expect(component.selectedPRDetail()?.title).toBe('Second PR');
      expect(component.prFiles().map((f) => f.path)).toEqual(['fresh.ts']);
      expect(component.prComments().map((c) => c.id)).toEqual(['fresh-c']);
      expect(component.loadingPRDetail()).toBe(false);

      const reopen10 = component.openPRDetail(pr10);
      const dClose = httpMock.expectOne('/api/workspaces/ws-1/forge/prs/10');
      const fClose = httpMock.expectOne('/api/workspaces/ws-1/forge/prs/10/files');
      const cClose = httpMock.expectOne('/api/workspaces/ws-1/forge/prs/10/comments');

      component.closePRDetail();
      dClose.flush({ repo, pr: pr10 });
      fClose.flush({ repo, files: [makeFileDiff({ path: 'after-close.ts' })] });
      cClose.flush({ repo, comments: [makeComment({ id: 'after-close-c' })] });
      await reopen10;
      fixture.detectChanges();

      expect(component.selectedPRNumber()).toBeNull();
      expect(component.selectedPRDetail()).toBeNull();
      expect(component.prFiles()).toEqual([]);
      expect(component.prComments()).toEqual([]);
      expect(component.loadingPRDetail()).toBe(false);
    });
  });

  describe('PR detail, diffs, comments, and safe links', () => {
    it('loads detail, auto-expands first file with patch, toggles expand/collapse, verifies detail external links, and closes', async () => {
      const pr = makePR({
        number: 42,
        title: 'feat: Diff viewer integration',
        url: 'https://github.com/Zenit-Hosting-de/zenit-ops/pull/42',
      });
      const files: ForgePRFileDiff[] = [
        makeFileDiff({ path: 'assets/logo.png', status: 'added', patch: undefined, binary: true }),
        makeFileDiff({
          path: 'src/app/feature.ts',
          status: 'modified',
          patch: '@@ -1,1 +1,1 @@\n-old\n+new',
        }),
      ];
      const comments: ForgePRComment[] = [
        makeComment({
          id: 'c-1',
          author: 'carol',
          body: 'Please verify safe links.',
          url: 'https://github.com/Zenit-Hosting-de/zenit-ops/pull/42#discussion_r1',
        }),
      ];

      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.componentRef.setInput('layerId', 'api');
      component.prs.set([pr]);
      fixture.detectChanges();

      getButtonContaining('Review & Diff').click();
      fixture.detectChanges();

      expect(component.loadingPRDetail()).toBe(true);
      expect(component.selectedPRNumber()).toBe(42);
      flushPRDetailRequests('ws-1', 42, { layerId: 'api', pr, files, comments });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loadingPRDetail()).toBe(false);
      expect(component.expandedPRFiles()).toEqual({ 'src/app/feature.ts': true });

      const detail = getDetailRoot();
      expect(detail.textContent).toContain('feat: Diff viewer integration');
      expect(detail.textContent).toContain('Please verify safe links.');
      expect(detail.textContent).toContain('Geänderte Dateien (2)');

      const headerExtLink = getEl<HTMLAnchorElement>('a[target="_blank"]', detail);
      expect(headerExtLink?.getAttribute('href')).toBe(pr.url);
      expect(headerExtLink?.getAttribute('rel')).toBe('noopener noreferrer');

      const commentExtLink = getEl<HTMLAnchorElement>(
        'a[aria-label="Kommentar auf Forge öffnen"]',
        detail,
      );
      expect(commentExtLink?.getAttribute('href')).toBe(comments[0].url ?? '');
      expect(commentExtLink?.getAttribute('target')).toBe('_blank');
      expect(commentExtLink?.getAttribute('rel')).toBe('noopener noreferrer');

      getButtonContaining('Alle aufklappen', detail).click();
      fixture.detectChanges();
      expect(component.expandedPRFiles()).toEqual({
        'assets/logo.png': true,
        'src/app/feature.ts': true,
      });

      getButtonContaining('Alle zuklappen', detail).click();
      fixture.detectChanges();
      expect(component.expandedPRFiles()).toEqual({});

      component.togglePRFileExpand('assets/logo.png');
      fixture.detectChanges();
      expect(component.expandedPRFiles()).toEqual({ 'assets/logo.png': true });

      getButtonContaining('Aktualisieren', detail).click();
      fixture.detectChanges();
      flushPRDetailRequests('ws-1', 42, { layerId: 'api', pr, files, comments });
      await flushMicrotasks();
      fixture.detectChanges();

      getButtonContaining('Details schließen').click();
      fixture.detectChanges();
      expect(component.selectedPRNumber()).toBeNull();
      expect(getEl('app-git-forge-pr-detail')).toBeNull();
    });

    it('preserves fulfilled PR detail data and combines errors on partial failure', async () => {
      const pr = makePR({ number: 42, title: 'Partial failure PR' });

      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      const openPromise = component.openPRDetail(pr);
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/prs/42')
        .flush({ repo: makeDetectedRepo(), pr });
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/prs/42/files')
        .flush({ error: 'Diff-Limit erreicht' }, { status: 422, statusText: 'Unprocessable Entity' });
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/prs/42/comments')
        .flush({ error: 'Kommentare gesperrt' }, { status: 403, statusText: 'Forbidden' });

      await openPromise;
      fixture.detectChanges();

      expect(component.loadingPRDetail()).toBe(false);
      expect(component.selectedPRDetail()).toEqual(pr);
      expect(component.prFiles()).toEqual([]);
      expect(component.prComments()).toEqual([]);
      expect(component.prDetailError()).toBe('Diff-Limit erreicht · Kommentare gesperrt');
      expect(getEl('z-alert[role="alert"]', getDetailRoot())?.textContent).toContain(
        'Diff-Limit erreicht · Kommentare gesperrt',
      );
    });
  });

  describe('PR creation', () => {
    it('validates required title and sourceBranch before creating a PR', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();
      await fixture.whenStable();

      getSubmitButtonContaining('PR / MR erstellen').click();
      await flushMicrotasks();

      expect(toastMock.warning).toHaveBeenCalledWith('Bitte Titel und Source-Branch angeben.');
      httpMock.expectNone('/api/workspaces/ws-1/forge/prs');

      await setInputValue('#pr-new-title', '   Only title   ');
      await setInputValue('#pr-new-source', '   ');
      getSubmitButtonContaining('PR / MR erstellen').click();
      await flushMicrotasks();

      expect(toastMock.warning).toHaveBeenCalledTimes(2);
      httpMock.expectNone('/api/workspaces/ws-1/forge/prs');
    });

    it('creates a draft PR with trimmed fields, resets form, and reloads PR list', async () => {
      const createdPR = makePR({ number: 64, title: 'feat: Support GitLab self-hosted', provider: 'gitlab' });

      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.componentRef.setInput('layerId', 'backend');
      fixture.detectChanges();
      await fixture.whenStable();

      await setInputValue('#pr-new-title', '  feat: Support GitLab self-hosted  ');
      await setInputValue('#pr-new-source', '  feat/gitlab-instance  ');
      await setInputValue('#pr-new-target', '  main  ');
      await setTextareaValue('#pr-new-body', '  Implements custom base URL support.  ');

      const draftToggle = getEl<HTMLInputElement>(
        'input[type="checkbox"][aria-label="Als Entwurf erstellen"]',
      );
      expect(draftToggle).not.toBeNull();
      draftToggle?.click();
      fixture.detectChanges();

      getSubmitButtonContaining('PR / MR erstellen').click();
      fixture.detectChanges();
      expect(component.creatingPR()).toBe(true);

      const createReq = httpMock.expectOne('/api/workspaces/ws-1/forge/prs');
      expect(createReq.request.method).toBe('POST');
      expect(createReq.request.body).toEqual({
        layerId: 'backend',
        title: 'feat: Support GitLab self-hosted',
        sourceBranch: 'feat/gitlab-instance',
        targetBranch: 'main',
        body: 'Implements custom base URL support.',
        draft: true,
      });
      createReq.flush({ repo: makeDetectedRepo(), pr: createdPR });

      await flushMicrotasks();
      const reloadReq = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/prs?layerId=backend&state=open&limit=50',
      );
      reloadReq.flush({ repo: makeDetectedRepo(), prs: [createdPR] });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.creatingPR()).toBe(false);
      expect(component.newPRForm()).toEqual(defaultForgeNewPRFormDraft());
      expect(toastMock.success).toHaveBeenCalledWith(
        '!64 „feat: Support GitLab self-hosted“ erstellt.',
      );
      expect(component.prs()).toEqual([createdPR]);
    });

    it('omits blank optional fields and preserves form state when PR creation fails', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();
      await fixture.whenStable();

      await setInputValue('#pr-new-title', 'fix: Guard timeout');
      await setInputValue('#pr-new-source', 'fix/timeout');
      await setInputValue('#pr-new-target', '   ');
      await setTextareaValue('#pr-new-body', '   ');

      getSubmitButtonContaining('PR / MR erstellen').click();
      fixture.detectChanges();

      const createReq = httpMock.expectOne('/api/workspaces/ws-1/forge/prs');
      expect(createReq.request.body).toEqual({
        layerId: undefined,
        title: 'fix: Guard timeout',
        sourceBranch: 'fix/timeout',
        targetBranch: undefined,
        body: undefined,
        draft: false,
      });
      createReq.flush({ error: 'Branch nicht auf Remote gefunden' }, { status: 422, statusText: 'Unprocessable Entity' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.creatingPR()).toBe(false);
      expect(component.newPRForm().title).toBe('fix: Guard timeout');
      expect(component.newPRForm().sourceBranch).toBe('fix/timeout');
      expect(toastMock.error).toHaveBeenCalledWith('Branch nicht auf Remote gefunden');
    });
  });

  describe('PR review, inline comments, AI review, and AI auto-fix', () => {
    const setupOpenDetail = async (pr = makePR({ number: 42 })): Promise<void> => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.componentRef.setInput('layerId', 'api');
      component.prs.set([pr]);
      fixture.detectChanges();

      const openPromise = component.openPRDetail(pr);
      flushPRDetailRequests('ws-1', pr.number, {
        layerId: 'api',
        pr,
        files: [makeFileDiff({ path: 'src/app/service.ts' })],
        comments: [],
      });
      await openPromise;
      fixture.detectChanges();
      await fixture.whenStable();
    };

    it('prefills, validates, queues, and removes inline review comments', async () => {
      await setupOpenDetail();
      const detail = getDetailRoot();

      getButtonContaining('+ Inline-Kommentar', detail).click();
      fixture.detectChanges();
      expect(component.reviewDraft().inlinePath).toBe('src/app/service.ts');
      expect(component.reviewDraft().inlineLine).toBe(1);
      expect(toastMock.info).toHaveBeenCalledWith(
        'Datei „src/app/service.ts“ im Inline-Kommentar-Formular vorausgewählt.',
      );

      getButtonContaining('Inline-Kommentar vormerken', detail).click();
      expect(toastMock.warning).toHaveBeenCalledWith(
        'Bitte Dateipfad, gültige Zeilennummer (≥ 1) und Kommentartext angeben.',
      );

      await setInputValue('#pr-inline-line', '0', detail);
      await setInputValue('#pr-inline-body', 'Invalid line', detail);
      getButtonContaining('Inline-Kommentar vormerken', detail).click();
      expect(component.reviewDraft().inlineComments).toEqual([]);

      await setInputValue('#pr-inline-line', '15', detail);
      await setInputValue('#pr-inline-body', '  Handle empty array  ', detail);
      getButtonContaining('Inline-Kommentar vormerken', detail).click();
      fixture.detectChanges();

      expect(component.reviewDraft().inlineComments).toEqual([
        { path: 'src/app/service.ts', line: 15, side: 'RIGHT', body: 'Handle empty array' },
      ]);
      expect(component.reviewDraft().inlineBody).toBe('');
      expect(detail.textContent).toContain('src/app/service.ts:15');
      expect(detail.textContent).toContain('Handle empty array');

      const removeBtn = getEl<HTMLButtonElement>('button[aria-label="Inline-Kommentar entfernen"]', detail);
      expect(removeBtn).not.toBeNull();
      removeBtn?.click();
      fixture.detectChanges();
      expect(component.reviewDraft().inlineComments).toEqual([]);
    });

    it('validates review events, submits review with inline comments, reloads detail, and handles errors', async () => {
      const pr = makePR({ number: 42 });
      await setupOpenDetail(pr);
      const detail = getDetailRoot();

      const eventGroup = getEl('[aria-label="Review-Entscheidung"]', detail);
      expect(eventGroup).not.toBeNull();
      getButtonContaining('Request Changes', eventGroup ?? detail).click();
      fixture.detectChanges();

      getSubmitButtonContaining('Review absenden', detail).click();
      await flushMicrotasks();
      expect(toastMock.warning).toHaveBeenCalledWith(
        'Bitte eine Review-Nachricht oder mindestens einen Inline-Kommentar für „Request Changes“ eingeben.',
      );
      httpMock.expectNone('/api/workspaces/ws-1/forge/prs/42/review');

      await setSelectValue('#pr-inline-path', 'src/app/service.ts', detail);
      await setInputValue('#pr-inline-line', '8', detail);
      await setInputValue('#pr-inline-body', 'Add context cancellation', detail);
      getButtonContaining('Inline-Kommentar vormerken', detail).click();
      await setTextareaValue('#pr-review-body', '  Bitte anpassen.  ', detail);

      getSubmitButtonContaining('Review absenden', detail).click();
      fixture.detectChanges();
      expect(component.submittingPRReview()).toBe(true);

      const reviewReq = httpMock.expectOne('/api/workspaces/ws-1/forge/prs/42/review');
      expect(reviewReq.request.method).toBe('POST');
      expect(reviewReq.request.body).toEqual({
        layerId: 'api',
        event: 'REQUEST_CHANGES',
        body: 'Bitte anpassen.',
        comments: [
          { path: 'src/app/service.ts', line: 8, side: 'RIGHT', body: 'Add context cancellation' },
        ],
      });
      reviewReq.flush({
        repo: makeDetectedRepo(),
        review: { state: 'CHANGES_REQUESTED', provider: 'github' },
      });

      await flushMicrotasks();
      flushPRDetailRequests('ws-1', 42, {
        layerId: 'api',
        pr,
        files: [makeFileDiff({ path: 'src/app/service.ts' })],
        comments: [makeComment({ id: 'c-new', body: 'Bitte anpassen.' })],
      });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.submittingPRReview()).toBe(false);
      expect(component.reviewDraft().body).toBe('');
      expect(component.reviewDraft().inlineComments).toEqual([]);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Review (CHANGES_REQUESTED) für #42 übermittelt.',
      );

      getButtonContaining('Approve', eventGroup ?? detail).click();
      fixture.detectChanges();
      getSubmitButtonContaining('Review absenden', detail).click();
      fixture.detectChanges();

      const approveFailReq = httpMock.expectOne('/api/workspaces/ws-1/forge/prs/42/review');
      expect(approveFailReq.request.body).toEqual({
        layerId: 'api',
        event: 'APPROVE',
        body: undefined,
        comments: undefined,
      });
      approveFailReq.flush(
        { error: 'Selbst-Freigabe nicht erlaubt' },
        { status: 403, statusText: 'Forbidden' },
      );

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.submittingPRReview()).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('Selbst-Freigabe nicht erlaubt');
    });

    it('runs AI review for job and static responses and handles AI review errors', async () => {
      const pr = makePR({ number: 42 });
      stateMock.activeProvider.set('codex');
      await setupOpenDetail(pr);
      const detail = getDetailRoot();

      getButtonContaining('Mit KI reviewen', detail).click();
      fixture.detectChanges();
      expect(component.runningAIReview()).toBe(true);

      const jobRes: ForgeAIReviewResponse = {
        ok: true,
        verdict: 'WARN',
        warningCount: 1,
        criticalCount: 0,
        summary: 'Ein Hinweis gefunden.',
        job: { id: 'ai-rev-7' },
        findings: [{ severity: 'warning', file: 'src/app/service.ts', line: 8, message: 'Check nil' }],
      };
      const jobReq = httpMock.expectOne('/api/workspaces/ws-1/forge/prs/42/ai-review');
      expect(jobReq.request.method).toBe('POST');
      expect(jobReq.request.body).toEqual({
        layerId: 'api',
        launchAgent: true,
        provider: 'codex',
      });
      jobReq.flush(jobRes);

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.runningAIReview()).toBe(false);
      expect(component.aiReviewResult()).toEqual(jobRes);
      expect(toastMock.success).toHaveBeenCalledWith('KI-Review für #42 gestartet (Job ai-rev-7).');
      expect(detail.textContent).toContain('ai-rev-7');
      expect(detail.textContent).toContain('Check nil');

      getButtonContaining('Mit KI reviewen', detail).click();
      fixture.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/prs/42/ai-review')
        .flush({ ok: true, summary: 'Alles sauber.', criticalCount: 0, warningCount: 0 });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(toastMock.success).toHaveBeenCalledWith('Statische PR-Analyse für #42 abgeschlossen.');

      getButtonContaining('Mit KI reviewen', detail).click();
      fixture.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/prs/42/ai-review')
        .flush({ error: 'Provider ausgelastet' }, { status: 503, statusText: 'Service Unavailable' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.runningAIReview()).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('Provider ausgelastet');
    });

    it('toggles AI auto-fix panel, submits trimmed instructions, closes panel, and handles errors', async () => {
      const pr = makePR({ number: 42 });
      await setupOpenDetail(pr);
      const detail = getDetailRoot();

      getButtonContaining('Mit KI fixen / Konflikte lösen', detail).click();
      fixture.detectChanges();
      expect(component.showAIFixInput()).toBe(true);

      await setInputValue('#pr-ai-fix-instructions', '  Resolve conflict in service.ts  ', detail);
      getButtonContaining('KI-Fix jetzt starten', detail).click();
      fixture.detectChanges();
      expect(component.runningAIFix()).toBe(true);

      const fixRes: ForgeAIFixResponse = {
        ok: true,
        jobId: 'fix-job-9',
        message: 'Auto-Fix läuft.',
      };
      const fixReq = httpMock.expectOne('/api/workspaces/ws-1/forge/prs/42/ai-fix');
      expect(fixReq.request.method).toBe('POST');
      expect(fixReq.request.body).toEqual({
        layerId: 'api',
        instructions: 'Resolve conflict in service.ts',
        provider: 'claude-code',
      });
      fixReq.flush(fixRes);

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.runningAIFix()).toBe(false);
      expect(component.showAIFixInput()).toBe(false);
      expect(component.aiFixResult()).toEqual(fixRes);
      expect(toastMock.success).toHaveBeenCalledWith('KI-Auto-Fix für #42 gestartet.');
      expect(detail.textContent).toContain('Auto-Fix läuft.');

      component.toggleAIFixPanel();
      component.aiFixInstructions.set('   ');
      fixture.detectChanges();

      getButtonContaining('KI-Fix jetzt starten', detail).click();
      fixture.detectChanges();
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/forge/prs/42/ai-fix');
      expect(failReq.request.body).toEqual({
        layerId: 'api',
        instructions: undefined,
        provider: 'claude-code',
      });
      failReq.flush({ error: 'Fix fehlgeschlagen' }, { status: 500, statusText: 'Internal Server Error' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.runningAIFix()).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('Fix fehlgeschlagen');
    });
  });

  describe('PR merge and inline row comments', () => {
    it('merges PR with selected method, closes matching detail panel, reloads PR list, and handles errors', async () => {
      const pr = makePR({ number: 42, state: 'open' });

      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.componentRef.setInput('layerId', 'api');
      component.prs.set([pr]);
      component.selectedPRNumber.set(42);
      component.selectedPRDetail.set(pr);
      fixture.detectChanges();
      await fixture.whenStable();

      expect(component.getMergeMethod(42)).toBe('merge');
      await setSelectValue('select[aria-label="Merge-Methode für Nr. 42"]', 'squash');
      expect(component.getMergeMethod(42)).toBe('squash');

      const mergeRow = getEl('.forge-merge-row');
      expect(mergeRow).not.toBeNull();
      getButtonContaining('Merge', mergeRow ?? getRoot()).click();
      fixture.detectChanges();
      expect(component.mergingPRNumber()).toBe(42);

      const mergeReq = httpMock.expectOne('/api/workspaces/ws-1/forge/prs/42/merge');
      expect(mergeReq.request.method).toBe('POST');
      expect(mergeReq.request.body).toEqual({
        layerId: 'api',
        method: 'squash',
      });
      mergeReq.flush({ merged: true });

      await flushMicrotasks();
      const reloadReq = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/prs?layerId=api&state=open&limit=50',
      );
      reloadReq.flush({ repo: makeDetectedRepo(), prs: [] });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.mergingPRNumber()).toBeNull();
      expect(component.selectedPRNumber()).toBeNull();
      expect(component.selectedPRDetail()).toBeNull();
      expect(toastMock.success).toHaveBeenCalledWith('#42 erfolgreich via „squash“ gemergt.');

      component.prs.set([pr]);
      component.selectedPRNumber.set(42);
      component.selectedPRDetail.set(pr);
      fixture.detectChanges();
      await fixture.whenStable();

      const mergeRowRetry = getEl('.forge-merge-row');
      getButtonContaining('Merge', mergeRowRetry ?? getRoot()).click();
      fixture.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/prs/42/merge')
        .flush({ error: 'Merge-Konflikt vorhanden' }, { status: 409, statusText: 'Conflict' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.mergingPRNumber()).toBeNull();
      expect(component.selectedPRNumber()).toBe(42);
      expect(toastMock.error).toHaveBeenCalledWith('Merge-Konflikt vorhanden');
    });

    it('opens/cancels inline comment form, validates empty input, submits comment, and reloads detail only when selected', async () => {
      const pr = makePR({ number: 42, state: 'open' });

      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.componentRef.setInput('layerId', 'api');
      component.prs.set([pr]);
      fixture.detectChanges();
      await fixture.whenStable();

      const mergeRow = getEl('.forge-merge-row');
      expect(mergeRow).not.toBeNull();
      getButtonContaining('Kommentar', mergeRow ?? getRoot()).click();
      fixture.detectChanges();
      expect(component.commentingPRNumber()).toBe(42);
      expect(getEl('#pr-comment-42')).not.toBeNull();

      getButtonContaining('Abbrechen', getEl('form.forge-inline-comment') ?? getRoot()).click();
      fixture.detectChanges();
      expect(component.commentingPRNumber()).toBeNull();
      expect(getEl('#pr-comment-42')).toBeNull();

      getButtonContaining('Kommentar', mergeRow ?? getRoot()).click();
      fixture.detectChanges();
      await fixture.whenStable();

      await setTextareaValue('#pr-comment-42', '   ');
      getSubmitButtonContaining('Kommentar senden').click();
      await flushMicrotasks();
      expect(toastMock.warning).toHaveBeenCalledWith('Bitte einen Kommentartext eingeben.');
      httpMock.expectNone('/api/workspaces/ws-1/forge/prs/42/comment');

      await setTextareaValue('#pr-comment-42', '  Danke für das Update!  ');
      getSubmitButtonContaining('Kommentar senden').click();
      fixture.detectChanges();
      expect(component.submittingPRComment()).toBe(true);

      const commentReq = httpMock.expectOne('/api/workspaces/ws-1/forge/prs/42/comment');
      expect(commentReq.request.method).toBe('POST');
      expect(commentReq.request.body).toEqual({
        layerId: 'api',
        body: 'Danke für das Update!',
      });
      commentReq.flush({ ok: true });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.submittingPRComment()).toBe(false);
      expect(component.commentingPRNumber()).toBeNull();
      expect(component.prCommentBody()).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith('Kommentar zu #42 gesendet.');
      httpMock.expectNone('/api/workspaces/ws-1/forge/prs/42');

      component.selectedPRNumber.set(42);
      component.selectedPRDetail.set(pr);
      getButtonContaining('Kommentar', mergeRow ?? getRoot()).click();
      fixture.detectChanges();
      await fixture.whenStable();

      await setTextareaValue('#pr-comment-42', 'Noch ein Hinweis');
      getSubmitButtonContaining('Kommentar senden').click();
      fixture.detectChanges();

      httpMock.expectOne('/api/workspaces/ws-1/forge/prs/42/comment').flush({ ok: true });
      await flushMicrotasks();
      flushPRDetailRequests('ws-1', 42, {
        layerId: 'api',
        pr,
        comments: [makeComment({ id: 'c-2', body: 'Noch ein Hinweis' })],
      });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.prComments().map((c) => c.id)).toEqual(['c-2']);

      getButtonContaining('Kommentar', mergeRow ?? getRoot()).click();
      fixture.detectChanges();
      await fixture.whenStable();

      await setTextareaValue('#pr-comment-42', 'Fehlschlagender Kommentar');
      getSubmitButtonContaining('Kommentar senden').click();
      fixture.detectChanges();

      httpMock
        .expectOne('/api/workspaces/ws-1/forge/prs/42/comment')
        .flush({ error: 'Kommentar abgelehnt' }, { status: 400, statusText: 'Bad Request' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.submittingPRComment()).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('Kommentar abgelehnt');
    });
  });
});
