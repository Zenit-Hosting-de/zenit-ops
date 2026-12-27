import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { signal } from '@angular/core';
import type { WritableSignal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type { DetectedForgeRepo, ForgeIssue } from '../../core/forge.models';
import type { Workspace } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import {
  GitForgeIssuesTabComponent,
  defaultForgeNewIssueFormDraft,
} from './git-forge-issues-tab.component';

interface MockWorkstationStateService {
  readonly selectedWorkspace: WritableSignal<Workspace | null>;
  readonly refreshWorkspaces: ReturnType<typeof vi.fn<() => Promise<void>>>;
}

interface MockToast {
  readonly info: ReturnType<typeof vi.fn<ZToast['info']>>;
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: '/srv/ws-1',
    group: 'platform',
    defaultProvider: 'claude',
    createdAt: '2026-12-01T00:00:00Z',
    hasHarness: true,
    hasClaudeDir: true,
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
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

function makeIssue(overrides: Partial<ForgeIssue> = {}): ForgeIssue {
  const number = overrides.number ?? 42;
  return {
    number,
    title: 'Timeout bei CI-Logs beheben',
    body: 'Repro: Lange Logs brechen nach 30s ab.',
    state: 'open',
    author: 'alice',
    labels: ['bug', 'backend'],
    url: `https://github.com/Zenit-Hosting-de/zenit-ops/issues/${number}`,
    provider: 'github',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('GitForgeIssuesTabComponent', () => {
  let fixture: ComponentFixture<GitForgeIssuesTabComponent>;
  let component: GitForgeIssuesTabComponent;
  let httpMock: HttpTestingController;
  let stateMock: MockWorkstationStateService;
  let toastMock: MockToast;
  let router: Router;

  const getRoot = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    getRoot().querySelector<T>(selector);

  const getAllEls = <T extends HTMLElement>(selector: string): T[] =>
    Array.from(getRoot().querySelectorAll<T>(selector));

  const getButtonByText = (text: string, scope: ParentNode = getRoot()): HTMLButtonElement => {
    const match = Array.from(scope.querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
      btn.textContent?.includes(text),
    );
    if (!match) {
      throw new Error(`Expected button containing "${text}"`);
    }
    return match;
  };

  const getIssueRow = (issueNumber: number): HTMLTableRowElement => {
    const match = getAllEls<HTMLTableRowElement>('z-table-container table tbody tr').find(
      (row) => row.querySelector('td')?.textContent?.trim() === `#${issueNumber}`,
    );
    if (!match) {
      throw new Error(`Expected table row for issue #${issueNumber}`);
    }
    return match;
  };

  const setFieldValue = (selector: string, value: string): void => {
    const field = getEl<HTMLInputElement | HTMLTextAreaElement>(selector);
    if (!field) {
      throw new Error(`Expected form field matching "${selector}"`);
    }
    field.value = value;
    field.dispatchEvent(new Event('input'));
    fixture.detectChanges();
  };

  const mountWorkspace = (
    workspace: Workspace | null = makeWorkspace(),
    opts: { layerId?: string; activeDetected?: DetectedForgeRepo | null } = {},
  ): void => {
    stateMock.selectedWorkspace.set(workspace);
    fixture.componentRef.setInput('workspaceId', workspace?.id ?? '');
    if (opts.layerId !== undefined) {
      fixture.componentRef.setInput('layerId', opts.layerId);
    }
    if (opts.activeDetected !== undefined) {
      fixture.componentRef.setInput('activeDetected', opts.activeDetected);
    }
    fixture.detectChanges();
  };

  beforeEach(async () => {
    stateMock = {
      selectedWorkspace: signal<Workspace | null>(null),
      refreshWorkspaces: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
    };

    toastMock = {
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 2),
      warning: vi.fn<ZToast['warning']>(() => 3),
      error: vi.fn<ZToast['error']>(() => 4),
    };

    await TestBed.configureTestingModule({
      imports: [GitForgeIssuesTabComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: WorkstationStateService, useValue: stateMock },
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    fixture = TestBed.createComponent(GitForgeIssuesTabComponent);
    component = fixture.componentInstance;
    httpMock = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
  });

  afterEach(() => {
    fixture.destroy();
    httpMock.verify();
    vi.restoreAllMocks();
    TestBed.resetTestingModule();
  });

  describe('empty, detection, loading, and error states', () => {
    it('renders empty workspace state without issuing HTTP requests when workspaceId is empty', async () => {
      fixture.detectChanges();

      expect(component).toBeTruthy();
      expect(getEl('z-empty-state')?.textContent).toContain('Kein Workspace ausgewählt');
      expect(getEl('a[href="/repos"]')?.textContent).toContain('Workspaces anzeigen');
      expect(getEl('z-panel')).toBeNull();

      await component.loadIssues();
      await component.toggleIssueState(makeIssue());
      await component.sendIssueToTaskBoard(makeIssue());
      await component.solveIssueWithAI(makeIssue());
      await component.createIssue();

      httpMock.expectNone(() => true);
    });

    it('renders warning alert for undetected remote and emits openInstancesTab on action click', () => {
      const openSpy = vi.fn<() => void>();
      component.openInstancesTab.subscribe(openSpy);

      mountWorkspace(makeWorkspace(), {
        activeDetected: makeDetectedRepo({ detected: false, fullPath: '', error: '' }),
      });

      const warningAlert = getEl('z-alert.z-alert--warning');
      expect(warningAlert).not.toBeNull();
      expect(warningAlert?.textContent).toContain(
        'Kein GitHub- oder GitLab-Remote für diese Ebene erkannt',
      );
      expect(warningAlert?.textContent).toContain(
        'Prüfe die Git-Remote-URL oder lege eine passende Custom-Instanz im Tab „Instanzen“ an.',
      );

      getButtonByText('Instanzen öffnen', warningAlert ?? getRoot()).click();
      expect(openSpy).toHaveBeenCalledTimes(1);

      fixture.componentRef.setInput(
        'activeDetected',
        makeDetectedRepo({ detected: false, error: 'Custom-Instanz fehlt' }),
      );
      fixture.detectChanges();

      expect(getEl('z-alert.z-alert--warning')?.textContent).toContain('Custom-Instanz fehlt');
    });

    it('shows loading state while fetching issues and renders empty list message after empty response', async () => {
      mountWorkspace(makeWorkspace(), { layerId: 'backend' });

      const loadPromise = component.loadIssues();
      fixture.detectChanges();

      expect(component.loadingIssues()).toBe(true);
      const refreshBtn = getButtonByText('Aktualisieren');
      expect(refreshBtn.getAttribute('aria-busy')).toBe('true');
      expect(refreshBtn.getAttribute('aria-disabled')).toBe('true');
      expect(getEl('z-empty-state')).toBeNull();

      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/issues?layerId=backend&state=open&limit=50',
      );
      expect(req.request.method).toBe('GET');
      req.flush({ repo: makeDetectedRepo(), issues: [] });

      await loadPromise;
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loadingIssues()).toBe(false);
      expect(component.issues()).toEqual([]);
      expect(refreshBtn.getAttribute('aria-busy')).not.toBe('true');
      const emptyText = getEl('z-empty-state')?.textContent ?? '';
      expect(emptyText).toContain('Keine Issues gefunden');
      expect(emptyText).toContain('Offen');
    });

    it('shows error alert, clears previous issues, and surfaces HTTP status text when body is empty', async () => {
      mountWorkspace(makeWorkspace());

      component.issues.set([makeIssue({ number: 7 })]);
      fixture.detectChanges();

      const firstLoad = component.loadIssues();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues?state=open&limit=50')
        .flush({ error: 'API Limit erreicht' }, { status: 429, statusText: 'Too Many Requests' });
      await firstLoad;
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loadingIssues()).toBe(false);
      expect(component.issues()).toEqual([]);
      expect(component.issuesError()).toBe('API Limit erreicht');
      const alert = getEl('z-alert[role="alert"]');
      expect(alert?.textContent).toContain('Issues konnten nicht geladen werden');
      expect(alert?.textContent).toContain('API Limit erreicht');

      const fallbackLoad = component.loadIssues();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues?state=open&limit=50')
        .flush(null, { status: 500, statusText: 'Internal Server Error' });
      await fallbackLoad;
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.issuesError()).toContain('500 Internal Server Error');
      expect(component.issues()).toEqual([]);
      expect(component.loadingIssues()).toBe(false);
    });
  });

  describe('issue list, filters, labels, and safe external links', () => {
    it('renders panel title, labels, author fallback, state badges, and action labels', async () => {
      const openIssue = makeIssue({
        number: 42,
        title: 'API Timeout beheben',
        author: 'alice',
        state: 'open',
        labels: ['bug', 'urgent'],
      });
      const closedIssue = makeIssue({
        number: 7,
        title: 'Dokumentation ergänzt',
        author: '',
        state: 'closed',
        labels: [],
        url: '',
      });

      mountWorkspace(makeWorkspace(), {
        activeDetected: makeDetectedRepo({ fullPath: 'Zenit-Hosting-de/zenit-ops' }),
      });

      const loadPromise = component.loadIssues();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues?state=open&limit=50')
        .flush({ repo: makeDetectedRepo(), issues: [openIssue, closedIssue] });
      await loadPromise;
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getEl('.z-panel__title')?.textContent?.trim()).toBe(
        'Issues — Zenit-Hosting-de/zenit-ops',
      );
      expect(getEl('z-table-container')).not.toBeNull();
      expect(getEl('z-table-container table[zTable]')).not.toBeNull();

      const openRow = getIssueRow(42);
      expect(openRow.textContent).toContain('API Timeout beheben');
      expect(openRow.textContent).toContain('alice');
      const openLabels = Array.from(openRow.querySelectorAll('.forge-labels z-badge')).map((el) =>
        el.textContent?.trim(),
      );
      expect(openLabels).toEqual(['bug', 'urgent']);
      const openBadge = openRow.querySelector('z-badge.z-badge--success');
      expect(openBadge?.textContent?.trim()).toBe('open');
      expect(openBadge?.querySelector('.z-badge__dot')).not.toBeNull();
      expect(getButtonByText('Schließen', openRow).textContent).toContain('Schließen');

      const closedRow = getIssueRow(7);
      expect(closedRow.textContent).toContain('Dokumentation ergänzt');
      expect(closedRow.textContent).toContain('—');
      expect(closedRow.querySelector('.forge-labels')).toBeNull();
      expect(closedRow.querySelector('z-badge.z-badge--success')).toBeNull();
      expect(getButtonByText('Wiederöffnen', closedRow).textContent).toContain('Wiederöffnen');

      fixture.componentRef.setInput('activeDetected', null);
      fixture.detectChanges();
      expect(getEl('.z-panel__title')?.textContent?.trim()).toBe('Issues');
    });

    it('renders safe external links with target and rel, plain text when empty, and sanitizes javascript URLs', () => {
      const warnSpy = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
      const safeIssue = makeIssue({
        number: 11,
        title: 'Sicheres Issue',
        url: 'https://github.com/Zenit-Hosting-de/zenit-ops/issues/11',
      });
      const noUrlIssue = makeIssue({
        number: 12,
        title: 'Ohne Link',
        url: '',
      });
      const unsafeIssue = makeIssue({
        number: 13,
        title: 'Unsicheres Schema',
        url: 'javascript:alert(1)',
      });

      mountWorkspace(makeWorkspace());
      component.issues.set([safeIssue, noUrlIssue, unsafeIssue]);
      fixture.detectChanges();

      const safeLink = getIssueRow(11).querySelector<HTMLAnchorElement>('a.forge-link');
      expect(safeLink).not.toBeNull();
      expect(safeLink?.getAttribute('href')).toBe(
        'https://github.com/Zenit-Hosting-de/zenit-ops/issues/11',
      );
      expect(safeLink?.getAttribute('target')).toBe('_blank');
      expect(safeLink?.getAttribute('rel')).toBe('noopener noreferrer');
      expect(safeLink?.textContent).toContain('Sicheres Issue');

      const noUrlRow = getIssueRow(12);
      expect(noUrlRow.querySelector('a.forge-link')).toBeNull();
      expect(noUrlRow.querySelector('span.title-sm')?.textContent?.trim()).toBe('Ohne Link');

      const unsafeLink = getIssueRow(13).querySelector<HTMLAnchorElement>('a.forge-link');
      expect(unsafeLink).not.toBeNull();
      const sanitizedHref = unsafeLink?.getAttribute('href') ?? '';
      expect(sanitizedHref.startsWith('javascript:')).toBe(false);
      expect(sanitizedHref).toContain('unsafe:');
      expect(unsafeLink?.getAttribute('target')).toBe('_blank');
      expect(unsafeLink?.getAttribute('rel')).toBe('noopener noreferrer');
      expect(warnSpy).toHaveBeenCalled();
    });

    it('reloads issues when filter select changes, refresh is clicked, or overrides are passed', async () => {
      mountWorkspace(makeWorkspace(), { layerId: 'frontend' });
      await fixture.whenStable();

      const select = getEl<HTMLSelectElement>('select[aria-label="Issue-Status filtern"]');
      expect(select).not.toBeNull();
      if (select) {
        select.value = 'closed';
        select.dispatchEvent(new Event('change'));
        fixture.detectChanges();
      }

      expect(component.issueStateFilter()).toBe('closed');
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues?layerId=frontend&state=closed&limit=50')
        .flush({ repo: makeDetectedRepo(), issues: [] });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getEl('z-empty-state')?.textContent).toContain('Geschlossen');

      if (select) {
        select.value = 'all';
        select.dispatchEvent(new Event('change'));
        fixture.detectChanges();
      }

      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues?layerId=frontend&state=all&limit=50')
        .flush({ repo: makeDetectedRepo(), issues: [] });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getEl('z-empty-state')?.textContent).toContain('Alle');

      getButtonByText('Aktualisieren').click();
      fixture.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues?layerId=frontend&state=all&limit=50')
        .flush({ repo: makeDetectedRepo(), issues: [makeIssue({ number: 15 })] });
      await flushMicrotasks();
      fixture.detectChanges();
      expect(component.issues()).toHaveLength(1);

      const overrideLoad = component.loadIssues('ws-1', '');
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues?state=all&limit=50')
        .flush({ repo: makeDetectedRepo(), issues: [] });
      await overrideLoad;
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.issues()).toEqual([]);
    });
  });

  describe('create, toggle state, and comment flows', () => {
    it('validates blank issue title without issuing POST request', async () => {
      mountWorkspace(makeWorkspace());
      await fixture.whenStable();

      setFieldValue('#issue-new-title', '   ');
      getButtonByText('Issue erstellen').click();
      await flushMicrotasks();

      expect(toastMock.warning).toHaveBeenCalledWith('Bitte einen Issue-Titel angeben.');
      httpMock.expectNone((req) => req.method === 'POST');
    });

    it('creates an issue with parsed CSV labels, resets draft, and reloads issues', async () => {
      mountWorkspace(makeWorkspace(), { layerId: 'api' });
      await fixture.whenStable();

      setFieldValue('#issue-new-title', '  Cache-Invalidierung fixen  ');
      setFieldValue('#issue-new-labels', ' bug, backend , , high-priority , ');
      setFieldValue('#issue-new-body', '  Einträge bleiben nach DELETE erhalten.  ');

      getButtonByText('Issue erstellen').click();
      fixture.detectChanges();

      expect(component.creatingIssue()).toBe(true);
      const createReq = httpMock.expectOne('/api/workspaces/ws-1/forge/issues');
      expect(createReq.request.method).toBe('POST');
      expect(createReq.request.body).toEqual({
        layerId: 'api',
        title: 'Cache-Invalidierung fixen',
        body: 'Einträge bleiben nach DELETE erhalten.',
        labels: ['bug', 'backend', 'high-priority'],
      });
      createReq.flush({
        repo: makeDetectedRepo(),
        issue: makeIssue({ number: 99, title: 'Cache-Invalidierung fixen' }),
      });

      await flushMicrotasks();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues?layerId=api&state=open&limit=50')
        .flush({
          repo: makeDetectedRepo(),
          issues: [makeIssue({ number: 99, title: 'Cache-Invalidierung fixen' })],
        });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.creatingIssue()).toBe(false);
      expect(component.newIssueForm()).toEqual(defaultForgeNewIssueFormDraft());
      expect(toastMock.success).toHaveBeenCalledWith(
        'Issue Nr. 99 „Cache-Invalidierung fixen“ erstellt.',
      );
      expect(getIssueRow(99).textContent).toContain('Cache-Invalidierung fixen');
    });

    it('omits blank optional fields on create and preserves draft on error', async () => {
      mountWorkspace(makeWorkspace());
      await fixture.whenStable();

      setFieldValue('#issue-new-title', 'Kurzes Issue');
      setFieldValue('#issue-new-labels', ' , , ');
      setFieldValue('#issue-new-body', '   ');

      getButtonByText('Issue erstellen').click();
      fixture.detectChanges();

      const createReq = httpMock.expectOne('/api/workspaces/ws-1/forge/issues');
      expect(createReq.request.body).toEqual({
        layerId: undefined,
        title: 'Kurzes Issue',
        body: undefined,
        labels: undefined,
      });
      createReq.flush(
        { error: 'Schreibrechte fehlen' },
        { status: 403, statusText: 'Forbidden' },
      );

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.creatingIssue()).toBe(false);
      expect(component.newIssueForm().title).toBe('Kurzes Issue');
      expect(toastMock.error).toHaveBeenCalledWith('Schreibrechte fehlen');
    });

    it('closes and reopens issues, reloading after success and toasting on failure', async () => {
      const openIssue = makeIssue({ number: 42, state: 'open' });
      const closedIssue = makeIssue({ number: 7, state: 'closed' });
      mountWorkspace(makeWorkspace(), { layerId: 'backend' });
      component.issues.set([openIssue, closedIssue]);
      fixture.detectChanges();

      getButtonByText('Schließen', getIssueRow(42)).click();
      fixture.detectChanges();
      expect(component.updatingIssueStateNumber()).toBe(42);
      expect(getButtonByText('Schließen', getIssueRow(42)).getAttribute('aria-busy')).toBe('true');

      const closeReq = httpMock.expectOne('/api/workspaces/ws-1/forge/issues/42/state');
      expect(closeReq.request.method).toBe('POST');
      expect(closeReq.request.body).toEqual({ layerId: 'backend', state: 'closed' });
      closeReq.flush({ repo: makeDetectedRepo(), issue: makeIssue({ number: 42, state: 'closed' }) });

      await flushMicrotasks();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues?layerId=backend&state=open&limit=50')
        .flush({ repo: makeDetectedRepo(), issues: [closedIssue] });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.updatingIssueStateNumber()).toBeNull();
      expect(toastMock.success).toHaveBeenCalledWith('Issue #42 geschlossen.');

      getButtonByText('Wiederöffnen', getIssueRow(7)).click();
      fixture.detectChanges();

      const reopenReq = httpMock.expectOne('/api/workspaces/ws-1/forge/issues/7/state');
      expect(reopenReq.request.body).toEqual({ layerId: 'backend', state: 'open' });
      reopenReq.flush({ repo: makeDetectedRepo(), issue: makeIssue({ number: 7, state: 'open' }) });

      await flushMicrotasks();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues?layerId=backend&state=open&limit=50')
        .flush({ repo: makeDetectedRepo(), issues: [makeIssue({ number: 7, state: 'open' })] });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(toastMock.success).toHaveBeenCalledWith('Issue #7 wiedergeöffnet.');

      getButtonByText('Schließen', getIssueRow(7)).click();
      fixture.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues/7/state')
        .flush({ error: 'Issue gesperrt' }, { status: 423, statusText: 'Locked' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.updatingIssueStateNumber()).toBeNull();
      expect(toastMock.error).toHaveBeenCalledWith('Issue gesperrt');
    });

    it('toggles, cancels, validates, submits, and keeps inline comment draft on failure', async () => {
      const issueA = makeIssue({ number: 42 });
      const issueB = makeIssue({ number: 43, title: 'Zweites Issue' });
      mountWorkspace(makeWorkspace(), { layerId: 'api' });
      component.issues.set([issueA, issueB]);
      fixture.detectChanges();

      getButtonByText('Kommentieren', getIssueRow(42)).click();
      fixture.detectChanges();
      await fixture.whenStable();

      expect(component.commentingIssueNumber()).toBe(42);
      expect(getEl('#issue-comment-42')).not.toBeNull();

      setFieldValue('#issue-comment-42', '  ');
      getButtonByText('Kommentar senden').click();
      await flushMicrotasks();

      expect(toastMock.warning).toHaveBeenCalledWith('Bitte einen Kommentartext eingeben.');
      httpMock.expectNone((req) => req.url.endsWith('/comment'));

      setFieldValue('#issue-comment-42', 'Zwischenstand für 42');
      getButtonByText('Kommentieren', getIssueRow(43)).click();
      fixture.detectChanges();
      await fixture.whenStable();

      expect(component.commentingIssueNumber()).toBe(43);
      expect(component.issueCommentBody()).toBe('');
      expect(getEl('#issue-comment-42')).toBeNull();
      expect(getEl('#issue-comment-43')).not.toBeNull();

      getButtonByText('Abbrechen').click();
      fixture.detectChanges();
      expect(component.commentingIssueNumber()).toBeNull();
      expect(getEl('#issue-comment-43')).toBeNull();

      getButtonByText('Kommentieren', getIssueRow(42)).click();
      fixture.detectChanges();
      await fixture.whenStable();
      setFieldValue('#issue-comment-42', '  Fix ist in Arbeit.  ');

      getButtonByText('Kommentar senden').click();
      fixture.detectChanges();
      expect(component.submittingIssueComment()).toBe(true);

      const failReq = httpMock.expectOne('/api/workspaces/ws-1/forge/issues/42/comment');
      expect(failReq.request.method).toBe('POST');
      expect(failReq.request.body).toEqual({
        layerId: 'api',
        body: 'Fix ist in Arbeit.',
      });
      failReq.flush({ error: 'Kommentar abgelehnt' }, { status: 400, statusText: 'Bad Request' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.submittingIssueComment()).toBe(false);
      expect(component.commentingIssueNumber()).toBe(42);
      expect(component.issueCommentBody()).toBe('  Fix ist in Arbeit.  ');
      expect(toastMock.error).toHaveBeenCalledWith('Kommentar abgelehnt');

      getButtonByText('Kommentar senden').click();
      fixture.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/issues/42/comment')
        .flush({ ok: true });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.submittingIssueComment()).toBe(false);
      expect(component.commentingIssueNumber()).toBeNull();
      expect(component.issueCommentBody()).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith('Kommentar zu Issue Nr. 42 gesendet.');

      getButtonByText('Kommentieren', getIssueRow(42)).click();
      fixture.detectChanges();
      expect(component.commentingIssueNumber()).toBe(42);
      getButtonByText('Kommentieren', getIssueRow(42)).click();
      fixture.detectChanges();
      expect(component.commentingIssueNumber()).toBeNull();
    });
  });

  describe('AI-triage and task-board flows', () => {
    it('sends issues to task board with labels or fallback description/provider tag and handles error', async () => {
      const detailedIssue = makeIssue({
        number: 42,
        title: 'Timeout fixen',
        body: '  Detailtext  ',
        labels: ['bug', 'ops'],
        provider: 'github',
      });
      const minimalIssue = makeIssue({
        number: 11,
        title: 'Minimal Issue',
        body: '   ',
        labels: [],
        provider: 'gitlab',
        url: 'https://gitlab.example.com/team/app/-/issues/11',
      });

      mountWorkspace(makeWorkspace(), { layerId: '  backend  ' });
      component.issues.set([detailedIssue, minimalIssue]);
      fixture.detectChanges();

      getButtonByText('→ Task-Board', getIssueRow(42)).click();
      fixture.detectChanges();
      expect(component.creatingTaskIssueNumber()).toBe(42);

      const taskReq = httpMock.expectOne('/api/workspaces/ws-1/tasks');
      expect(taskReq.request.method).toBe('POST');
      expect(taskReq.request.body).toEqual({
        title: '[#42] Timeout fixen',
        description: 'Detailtext',
        status: 'backlog',
        priority: 'medium',
        targetLayer: 'backend',
        tags: ['bug', 'ops'],
        githubIssue: 42,
        forgeIssueUrl: detailedIssue.url,
        forgeProvider: 'github',
      });
      taskReq.flush({ id: 'task-1' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.creatingTaskIssueNumber()).toBeNull();
      expect(component.isIssueSentToTasks(42)).toBe(true);
      expect(toastMock.success).toHaveBeenCalledWith('Issue #42 ans Task-Board übergeben.');
      expect(getIssueRow(42).textContent).toContain('Im Task-Board ✓');

      fixture.componentRef.setInput('layerId', '   ');
      fixture.detectChanges();
      getButtonByText('→ Task-Board', getIssueRow(11)).click();
      fixture.detectChanges();

      const fallbackReq = httpMock.expectOne('/api/workspaces/ws-1/tasks');
      expect(fallbackReq.request.body).toEqual({
        title: '[#11] Minimal Issue',
        description: 'GitLab Issue #11: https://gitlab.example.com/team/app/-/issues/11',
        status: 'backlog',
        priority: 'medium',
        targetLayer: undefined,
        tags: ['gitlab'],
        githubIssue: 11,
        forgeIssueUrl: minimalIssue.url,
        forgeProvider: 'gitlab',
      });
      fallbackReq.flush({ error: 'Board voll' }, { status: 500, statusText: 'Internal Server Error' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.creatingTaskIssueNumber()).toBeNull();
      expect(component.isIssueSentToTasks(11)).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('Board voll');
    });

    it('launches workspace AI job with full issue context and navigates to mission control', async () => {
      const navigateSpy = vi.spyOn(router, 'navigate').mockResolvedValue(true);
      const issue = makeIssue({
        number: 42,
        title: 'API Timeout beheben',
        body: '  Timeout tritt ab 500 Zeilen auf.  ',
        labels: ['bug', 'backend'],
        provider: 'github',
      });

      mountWorkspace(makeWorkspace(), {
        activeDetected: makeDetectedRepo({
          fullPath: 'Zenit-Hosting-de/zenit-ops',
          layerName: 'Backend API',
        }),
      });
      component.issues.set([issue]);
      fixture.detectChanges();

      getButtonByText('Mit KI lösen', getIssueRow(42)).click();
      fixture.detectChanges();
      expect(component.solvingIssueNumber()).toBe(42);

      const runReq = httpMock.expectOne('/api/workspaces/ws-1/run');
      expect(runReq.request.method).toBe('POST');
      expect(runReq.request.body).toEqual({
        mode: 'task',
        agentName: 'github-issue-42',
        prompt:
          'GitHub Issue Nr. 42: API Timeout beheben\n' +
          'Repository: Zenit-Hosting-de/zenit-ops\n' +
          'Layer: Backend API\n' +
          'Labels: bug, backend\n' +
          `URL: ${issue.url}\n\n` +
          'Beschreibung:\nTimeout tritt ab 500 Zeilen auf.\n\n' +
          'Analysiere die Anforderungen aus diesem GitHub-Issue, implementiere die Lösung sauber im Repository und verifiziere alle Änderungen mit lokalen Tests.',
      });
      runReq.flush({ job: { id: 'job-1' }, runtime: makeWorkspace().runtime });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.solvingIssueNumber()).toBeNull();
      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(toastMock.success).toHaveBeenCalledWith('Issue Nr. 42 an KI-Agenten übergeben.');
      expect(navigateSpy).toHaveBeenCalledWith(['/mission-control']);
    });

    it('launches layer AI job with minimal prompt and handles launch failure', async () => {
      const navigateSpy = vi.spyOn(router, 'navigate').mockResolvedValue(true);
      const issue = makeIssue({
        number: 11,
        title: 'Build reparieren',
        body: '   ',
        labels: [],
        provider: 'gitlab',
        url: 'https://gitlab.example.com/team/app/-/issues/11',
      });

      mountWorkspace(makeWorkspace(), {
        layerId: '  api  ',
        activeDetected: null,
      });
      component.issues.set([issue]);
      fixture.detectChanges();

      getButtonByText('Mit KI lösen', getIssueRow(11)).click();
      fixture.detectChanges();

      const layerReq = httpMock.expectOne('/api/workspaces/ws-1/layers/api/run');
      expect(layerReq.request.method).toBe('POST');
      expect(layerReq.request.body).toEqual({
        mode: 'task',
        prompt:
          'GitLab Issue Nr. 11: Build reparieren\n' +
          `URL: ${issue.url}\n\n` +
          'Analysiere die Anforderungen aus diesem GitLab-Issue, implementiere die Lösung sauber im Repository und verifiziere alle Änderungen mit lokalen Tests.',
      });
      layerReq.flush({ job: { id: 'job-2' }, layer: { id: 'api' }, runtime: makeWorkspace().runtime });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.solvingIssueNumber()).toBeNull();
      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(navigateSpy).toHaveBeenCalledWith(['/mission-control']);

      getButtonByText('Mit KI lösen', getIssueRow(11)).click();
      fixture.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/layers/api/run')
        .flush({ error: 'Runner offline' }, { status: 503, statusText: 'Service Unavailable' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.solvingIssueNumber()).toBeNull();
      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(navigateSpy).toHaveBeenCalledTimes(1);
      expect(toastMock.error).toHaveBeenCalledWith('Runner offline');
    });
  });

  describe('stale-response guards and resets', () => {
    it('ignores superseded issue responses and errors when a newer request is active', async () => {
      const staleIssue = makeIssue({ number: 1, title: 'Veraltetes Issue' });
      const freshIssue = makeIssue({ number: 2, title: 'Aktuelles Issue' });
      mountWorkspace(makeWorkspace());

      const firstLoad = component.loadIssues();
      const reqOpen = httpMock.expectOne('/api/workspaces/ws-1/forge/issues?state=open&limit=50');

      component.onIssueFilterChange('closed');
      const reqClosed = httpMock.expectOne('/api/workspaces/ws-1/forge/issues?state=closed&limit=50');

      reqOpen.flush({ repo: makeDetectedRepo(), issues: [staleIssue] });
      await firstLoad;
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.issues()).toEqual([]);
      expect(component.loadingIssues()).toBe(true);

      component.onIssueFilterChange('all');
      const reqAll = httpMock.expectOne('/api/workspaces/ws-1/forge/issues?state=all&limit=50');

      reqClosed.flush({ error: 'Veralteter Fehler' }, { status: 500, statusText: 'Internal Server Error' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.issuesError()).toBe('');
      expect(component.loadingIssues()).toBe(true);

      reqAll.flush({ repo: makeDetectedRepo(), issues: [freshIssue] });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.issues()).toEqual([freshIssue]);
      expect(component.issuesError()).toBe('');
      expect(component.loadingIssues()).toBe(false);
    });

    it('ignores stale responses after workspace switch and clears state on workspace or layer reset', async () => {
      const ws1Issue = makeIssue({ number: 21, title: 'WS1 Issue' });
      mountWorkspace(makeWorkspace({ id: 'ws-1' }));

      component.issues.set([ws1Issue]);
      component.issuesError.set('alter Fehler');
      component.commentingIssueNumber.set(21);
      component.issueCommentBody.set('Draft');
      component.taskCreatedIssues.set({ 21: true });

      const inFlight = component.loadIssues();
      const reqWs1 = httpMock.expectOne('/api/workspaces/ws-1/forge/issues?state=open&limit=50');

      stateMock.selectedWorkspace.set(makeWorkspace({ id: 'ws-2' }));
      component.resetForWorkspaceChange();
      fixture.detectChanges();

      expect(component.issues()).toEqual([]);
      expect(component.issuesError()).toBe('');
      expect(component.commentingIssueNumber()).toBeNull();
      expect(component.issueCommentBody()).toBe('');
      expect(component.taskCreatedIssues()).toEqual({});

      reqWs1.flush({ error: 'Später Fehler' }, { status: 500, statusText: 'Internal Server Error' });
      await inFlight;
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.issues()).toEqual([]);
      expect(component.issuesError()).toBe('');

      component.issues.set([makeIssue({ number: 30 })]);
      component.commentingIssueNumber.set(30);
      component.issueCommentBody.set('Layer Draft');
      component.taskCreatedIssues.set({ 30: true });

      const layerLoad = component.loadIssues('ws-2');
      const reqLayer = httpMock.expectOne('/api/workspaces/ws-2/forge/issues?state=open&limit=50');
      component.issuesError.set('Layer-Fehler bleibt');
      component.resetForLayerChange();

      expect(component.issues()).toHaveLength(1);
      expect(component.issuesError()).toBe('Layer-Fehler bleibt');
      expect(component.commentingIssueNumber()).toBeNull();
      expect(component.issueCommentBody()).toBe('');
      expect(component.taskCreatedIssues()).toEqual({});

      reqLayer.flush({ repo: makeDetectedRepo(), issues: [makeIssue({ number: 31 })] });
      await layerLoad;
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.issues()).toEqual([makeIssue({ number: 30 })]);
    });

    it('ignores in-flight response when selectedWorkspace changes even without explicit reset', async () => {
      mountWorkspace(makeWorkspace({ id: 'ws-1' }));

      const inFlight = component.loadIssues();
      const reqWs1 = httpMock.expectOne('/api/workspaces/ws-1/forge/issues?state=open&limit=50');

      stateMock.selectedWorkspace.set(makeWorkspace({ id: 'ws-2' }));
      reqWs1.flush({ repo: makeDetectedRepo(), issues: [makeIssue({ number: 55 })] });

      await inFlight;
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.issues()).toEqual([]);
    });
  });
});
