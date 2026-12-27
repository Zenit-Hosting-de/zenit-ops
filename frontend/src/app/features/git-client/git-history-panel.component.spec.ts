import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type { CommitDetail, CommitLogEntry, LocalBranchInfo } from '../../core/git-client.models';
import { GitHistoryPanelComponent } from './git-history-panel.component';

interface MockToast {
  readonly show: ReturnType<typeof vi.fn<ZToast['show']>>;
  readonly info: ReturnType<typeof vi.fn<ZToast['info']>>;
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

function makeCommit(overrides: Partial<CommitLogEntry> = {}): CommitLogEntry {
  const hash = overrides.hash ?? '1111111aaaaaaaabbbbbbbbccccccccdddddddd';
  return {
    hash,
    short: overrides.short ?? hash.slice(0, 7),
    parents: overrides.parents ?? ['0000000000000000000000000000000000000001'],
    author: 'Ada Lovelace',
    email: 'ada@example.test',
    date: '2026-12-27T10:00:00Z',
    relativeDate: 'vor 2 Stunden',
    subject: 'feat: add history panel',
    refs: [],
    ...overrides,
  };
}

function makeCommits(count: number, startIndex = 0): CommitLogEntry[] {
  return Array.from({ length: count }, (_, idx) => {
    const seq = startIndex + idx;
    const hex = seq.toString(16).padStart(8, '0');
    const hash = `${hex}aaaaaaaabbbbbbbbccccccccdddddddd`;
    return makeCommit({
      hash,
      short: hash.slice(0, 7),
      subject: `commit ${seq + 1}`,
      author: `Author ${seq + 1}`,
      relativeDate: `vor ${seq + 1} Std.`,
    });
  });
}

function makeBranch(overrides: Partial<LocalBranchInfo> = {}): LocalBranchInfo {
  const name = overrides.name ?? 'main';
  const remote = overrides.remote ?? false;
  return {
    name,
    fullRef: overrides.fullRef ?? (remote ? `refs/remotes/${name}` : `refs/heads/${name}`),
    remote,
    current: overrides.current ?? false,
    ...overrides,
  };
}

function makeCommitDetail(
  commit: CommitLogEntry,
  overrides: Partial<CommitDetail> = {},
): CommitDetail {
  return {
    commit,
    files: [],
    diff: '',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('GitHistoryPanelComponent', () => {
  let fixture: ComponentFixture<GitHistoryPanelComponent>;
  let component: GitHistoryPanelComponent;
  let httpMock: HttpTestingController;
  let toastMock: MockToast;

  const root = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    root().querySelector<T>(selector);

  const getAll = <T extends HTMLElement>(selector: string): T[] =>
    Array.from(root().querySelectorAll<T>(selector));

  const findButtonByText = (label: string): HTMLButtonElement | undefined =>
    getAll<HTMLButtonElement>('button').find((btn) => (btn.textContent ?? '').includes(label));

  const settle = async (): Promise<void> => {
    await flushMicrotasks();
    fixture.detectChanges();
    await flushMicrotasks();
    fixture.detectChanges();
  };

  const setContext = (workspaceId = 'ws-1', layerId = ''): void => {
    fixture.componentRef.setInput('workspaceId', workspaceId);
    fixture.componentRef.setInput('layerId', layerId);
    fixture.detectChanges();
  };

  const setInputValue = (selector: string, value: string): void => {
    const input = getEl<HTMLInputElement>(selector);
    expect(input).not.toBeNull();
    if (!input) return;
    input.value = value;
    input.dispatchEvent(new Event('input'));
    fixture.detectChanges();
  };

  const selectOptionByValue = (selector: string, value: string): void => {
    const select = getEl<HTMLSelectElement>(selector);
    expect(select).not.toBeNull();
    if (!select) return;
    select.value = value;
    select.dispatchEvent(new Event('change'));
    fixture.detectChanges();
  };

  const selectOptionByLabel = (selector: string, label: string): void => {
    const select = getEl<HTMLSelectElement>(selector);
    expect(select).not.toBeNull();
    if (!select) return;
    const option = Array.from(select.options).find(
      (opt) => (opt.textContent ?? '').trim() === label,
    );
    expect(option).toBeDefined();
    if (!option) return;
    select.value = option.value;
    select.dispatchEvent(new Event('change'));
    fixture.detectChanges();
  };

  const submitFilterForm = (): void => {
    const form = getEl<HTMLFormElement>('form.ghp-filter-grid');
    expect(form).not.toBeNull();
    if (!form) return;
    form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    fixture.detectChanges();
  };

  const mountWithData = async (
    commits: CommitLogEntry[],
    branches: LocalBranchInfo[] = [makeBranch({ current: true })],
    workspaceId = 'ws-1',
    layerId = '',
  ): Promise<void> => {
    const base = `/api/workspaces/${encodeURIComponent(workspaceId)}/git/client`;
    const layerQuery = layerId ? `layerId=${encodeURIComponent(layerId)}&` : '';
    const branchQuery = layerId ? `?layerId=${encodeURIComponent(layerId)}` : '';

    setContext(workspaceId, layerId);

    const logReq = httpMock.expectOne(`${base}/log?${layerQuery}limit=60&skip=0`);
    expect(logReq.request.method).toBe('GET');
    logReq.flush({ commits });

    const branchesReq = httpMock.expectOne(`${base}/branches${branchQuery}`);
    expect(branchesReq.request.method).toBe('GET');
    branchesReq.flush({ branches });

    await settle();
  };

  beforeEach(async () => {
    toastMock = {
      show: vi.fn<ZToast['show']>(() => 1),
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 1),
      warning: vi.fn<ZToast['warning']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [GitHistoryPanelComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    fixture = TestBed.createComponent(GitHistoryPanelComponent);
    component = fixture.componentInstance;
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
    vi.restoreAllMocks();
    fixture.destroy();
    TestBed.resetTestingModule();
  });

  describe('loading, error alert, and empty states', () => {
    it('renders empty state without HTTP requests when workspaceId is blank', async () => {
      setContext('');
      await settle();

      expect(component.commits()).toEqual([]);
      expect(component.branches()).toEqual([]);
      expect(component.loadingLog()).toBe(false);
      expect(component.hasMoreCommits()).toBe(false);
      expect(getEl('z-empty-state')?.textContent).toContain('Keine Commits gefunden');
      expect(getEl('div[role="region"][aria-label="Commit-Historie"]')).toBeNull();
      expect(getEl('z-alert[role="alert"]')).toBeNull();

      await component.loadLog();
      await component.loadMoreLog();
      httpMock.expectNone((req) => req.url.includes('/git/client/'));
    });

    it('shows loading state on controls while initial log request is pending and hides empty state', async () => {
      setContext('ws-1', 'layer-api');

      expect(component.loadingLog()).toBe(true);
      expect(getEl('z-empty-state')).toBeNull();
      expect(findButtonByText('Aktualisieren')?.getAttribute('aria-busy')).toBe('true');
      expect(findButtonByText('Aktualisieren')?.getAttribute('aria-disabled')).toBe('true');
      expect(findButtonByText('Filtern')?.getAttribute('aria-busy')).toBe('true');
      expect(findButtonByText('Filtern')?.getAttribute('aria-disabled')).toBe('true');

      const logReq = httpMock.expectOne(
        '/api/workspaces/ws-1/git/client/log?layerId=layer-api&limit=60&skip=0',
      );
      const branchesReq = httpMock.expectOne(
        '/api/workspaces/ws-1/git/client/branches?layerId=layer-api',
      );
      expect(logReq.request.method).toBe('GET');
      expect(branchesReq.request.method).toBe('GET');

      logReq.flush({ commits: [] });
      branchesReq.flush({ branches: [] });
      await settle();

      expect(component.loadingLog()).toBe(false);
      expect(findButtonByText('Aktualisieren')?.getAttribute('aria-busy')).toBeNull();
      expect(findButtonByText('Filtern')?.getAttribute('aria-busy')).toBeNull();
      const emptyState = getEl('z-empty-state');
      expect(emptyState).not.toBeNull();
      expect(emptyState?.textContent).toContain('Keine Commits gefunden');
      expect(emptyState?.textContent).toContain(
        'Für die aktuellen Filterkriterien wurden keine Commits gefunden.',
      );
    });

    it('renders commit rows with fallback SHA/date, ref badges, merge badge, and end-of-history caption', async () => {
      const firstCommit = makeCommit({
        hash: 'abcdef1234567890abcdef1234567890abcdef12',
        short: '',
        parents: ['aaaa1111bbbb2222cccc3333dddd4444eeee5555', 'bbbb1111cccc2222dddd3333eeee4444ffff5555'],
        author: 'Grace Hopper',
        email: '',
        date: '2026-12-26T09:15:00Z',
        relativeDate: '',
        subject: 'merge: release v1.2.0',
        refs: ['HEAD -> main', 'tag: v1.2.0', 'origin/main', 'release'],
      });
      const secondCommit = makeCommit({
        hash: '2222222aaaaaaaabbbbbbbbccccccccdddddddd',
        short: '2222222',
        subject: 'fix: trim branch names',
      });

      await mountWithData([firstCommit, secondCommit]);

      expect(getEl('z-empty-state')).toBeNull();
      expect(getEl('div[role="region"][aria-label="Commit-Historie"]')).not.toBeNull();
      expect(root().textContent).toContain('2 Commit(s)');
      expect(root().textContent).toContain('2 Commit(s) geladen (Ende der Historie erreicht)');
      expect(findButtonByText('Mehr laden')).toBeUndefined();

      const rows = getAll<HTMLButtonElement>('button.ghp-commit-row');
      expect(rows).toHaveLength(2);
      expect(rows[0].textContent).toContain('abcdef1');
      expect(rows[0].textContent).toContain('HEAD -> main');
      expect(rows[0].textContent).toContain('tag: v1.2.0');
      expect(rows[0].textContent).toContain('origin/main');
      expect(rows[0].textContent).toContain('release');
      expect(rows[0].textContent).toContain('Merge');
      expect(rows[0].textContent).toContain('merge: release v1.2.0');
      expect(rows[0].textContent).toContain('Grace Hopper');
      expect(rows[0].textContent).toContain('2026-12-26T09:15:00Z');
      expect(rows[0].querySelector('.ghp-author-col')?.getAttribute('title')).toBe('Grace Hopper');
      expect(rows[1].textContent).toContain('2222222');
      expect(rows[1].textContent).toContain('fix: trim branch names');
      expect(rows[1].textContent).not.toContain('Merge');
      expect(rows[1].querySelector('.ghp-author-col')?.getAttribute('title')).toBe(
        'ada@example.test',
      );
    });

    it('renders danger alert on log load error and clears alert on refresh retry', async () => {
      setContext('ws-1');

      const logReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/log?limit=60&skip=0');
      const branchesReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/branches');
      logReq.flush(
        { error: 'git log fehlgeschlagen' },
        { status: 500, statusText: 'Internal Server Error' },
      );
      branchesReq.flush({ branches: [makeBranch({ current: true })] });

      await settle();

      const alert = getEl('z-alert[role="alert"]');
      expect(alert).not.toBeNull();
      expect(alert?.textContent).toContain('Commit-Historie konnte nicht geladen werden');
      expect(alert?.textContent).toContain('git log fehlgeschlagen');
      expect(component.loadingLog()).toBe(false);
      expect(component.hasMoreCommits()).toBe(false);
      expect(getEl('z-empty-state')).not.toBeNull();

      findButtonByText('Aktualisieren')?.click();
      fixture.detectChanges();

      expect(component.logError()).toBe('');
      const retryReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/log?limit=60&skip=0');
      retryReq.flush({ commits: [makeCommit()] });
      await settle();

      expect(getEl('z-alert[role="alert"]')).toBeNull();
      expect(getAll<HTMLButtonElement>('button.ghp-commit-row')).toHaveLength(1);
    });

    it('handles branch load failures without raising logError', async () => {
      setContext('ws-1');

      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/log?limit=60&skip=0')
        .flush({ commits: [makeCommit()] });
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/branches')
        .flush({ error: 'branches unavailable' }, { status: 500, statusText: 'Error' });

      await settle();

      expect(component.branches()).toEqual([]);
      expect(component.logError()).toBe('');
      expect(getEl('z-alert[role="alert"]')).toBeNull();
      expect(getAll<HTMLButtonElement>('button.ghp-commit-row')).toHaveLength(1);
    });

    it('ignores stale log responses that resolve after a newer request', async () => {
      setContext('ws-1');

      const firstReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/log?limit=60&skip=0');
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/branches')
        .flush({ branches: [] });

      const secondLoadPromise = component.loadLog();
      const secondReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/log?limit=60&skip=0');

      secondReq.flush({
        commits: [makeCommit({ hash: '2222222aaaaaaaabbbbbbbbccccccccdddddddd', subject: 'newer' })],
      });
      await secondLoadPromise;
      await settle();

      firstReq.flush({
        commits: [makeCommit({ hash: '1111111aaaaaaaabbbbbbbbccccccccdddddddd', subject: 'stale' })],
      });
      await settle();

      expect(component.commits().map((c) => c.subject)).toEqual(['newer']);
      expect(component.loadingLog()).toBe(false);
    });

    it('resets selection and reloads when workspaceId or layerId changes, then clears on empty workspaceId', async () => {
      const commit = makeCommit({ hash: 'aaaaaaa11111112222222333333344444445555' });
      await mountWithData([commit]);

      getAll<HTMLButtonElement>('button.ghp-commit-row')[0].click();
      fixture.detectChanges();
      httpMock
        .expectOne(`/api/workspaces/ws-1/git/client/commits/${commit.hash}`)
        .flush(makeCommitDetail(commit));
      await settle();
      expect(component.selectedCommitSha()).toBe(commit.hash);

      setContext('ws/two', 'backend');
      expect(component.selectedCommitSha()).toBe('');
      expect(getEl('app-git-commit-inspector')).toBeNull();

      httpMock
        .expectOne('/api/workspaces/ws%2Ftwo/git/client/log?layerId=backend&limit=60&skip=0')
        .flush({ commits: [makeCommit({ subject: 'backend commit' })] });
      httpMock
        .expectOne('/api/workspaces/ws%2Ftwo/git/client/branches?layerId=backend')
        .flush({ branches: [makeBranch({ name: 'develop' })] });
      await settle();

      expect(component.commits().map((c) => c.subject)).toEqual(['backend commit']);
      expect(component.branches().map((b) => b.name)).toEqual(['develop']);

      setContext('', '');
      await settle();

      expect(component.commits()).toEqual([]);
      expect(component.branches()).toEqual([]);
      expect(component.selectedCommitSha()).toBe('');
      expect(component.hasMoreCommits()).toBe(false);
      expect(getEl('z-empty-state')).not.toBeNull();
    });
  });

  describe('commit row selection and aria-current', () => {
    const commitA = makeCommit({
      hash: 'aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111',
      short: 'aaaa111',
      subject: 'feat: first commit',
      parents: ['bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222'],
    });
    const commitB = makeCommit({
      hash: 'bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222',
      short: 'bbbb222',
      subject: 'fix: second commit',
      parents: ['cccc3333cccc3333cccc3333cccc3333cccc3333'],
    });

    it('updates aria-current, selected class, and inspector when selecting and switching rows', async () => {
      await mountWithData([commitA, commitB]);

      let rows = getAll<HTMLButtonElement>('button.ghp-commit-row');
      expect(rows).toHaveLength(2);
      expect(rows[0].getAttribute('aria-current')).toBeNull();
      expect(rows[1].getAttribute('aria-current')).toBeNull();
      expect(rows[0].classList.contains('ghp-commit-row--selected')).toBe(false);
      expect(getEl('app-git-commit-inspector')).toBeNull();

      rows[0].click();
      fixture.detectChanges();

      const detailAReq = httpMock.expectOne(
        `/api/workspaces/ws-1/git/client/commits/${commitA.hash}`,
      );
      expect(detailAReq.request.method).toBe('GET');
      detailAReq.flush(makeCommitDetail(commitA));
      await settle();

      rows = getAll<HTMLButtonElement>('button.ghp-commit-row');
      expect(rows[0].getAttribute('aria-current')).toBe('true');
      expect(rows[0].classList.contains('ghp-commit-row--selected')).toBe(true);
      expect(rows[1].getAttribute('aria-current')).toBeNull();
      expect(rows[1].classList.contains('ghp-commit-row--selected')).toBe(false);
      expect(getEl('app-git-commit-inspector')).not.toBeNull();

      rows[1].click();
      fixture.detectChanges();

      const detailBReq = httpMock.expectOne(
        `/api/workspaces/ws-1/git/client/commits/${commitB.hash}`,
      );
      expect(detailBReq.request.method).toBe('GET');
      detailBReq.flush(makeCommitDetail(commitB));
      await settle();

      rows = getAll<HTMLButtonElement>('button.ghp-commit-row');
      expect(rows[0].getAttribute('aria-current')).toBeNull();
      expect(rows[0].classList.contains('ghp-commit-row--selected')).toBe(false);
      expect(rows[1].getAttribute('aria-current')).toBe('true');
      expect(rows[1].classList.contains('ghp-commit-row--selected')).toBe(true);
      expect(component.selectedCommitSha()).toBe(commitB.hash);
    });

    it('clears aria-current and unmounts inspector when closed button is clicked', async () => {
      await mountWithData([commitA, commitB]);

      getAll<HTMLButtonElement>('button.ghp-commit-row')[0].click();
      fixture.detectChanges();
      httpMock
        .expectOne(`/api/workspaces/ws-1/git/client/commits/${commitA.hash}`)
        .flush(makeCommitDetail(commitA));
      await settle();

      const inspector = getEl('app-git-commit-inspector');
      expect(inspector).not.toBeNull();
      const closeBtn = Array.from(inspector?.querySelectorAll<HTMLButtonElement>('button') ?? []).find(
        (btn) => (btn.textContent ?? '').includes('Schließen'),
      );
      expect(closeBtn).toBeDefined();
      closeBtn?.click();
      await settle();

      expect(component.selectedCommitSha()).toBe('');
      expect(getEl('app-git-commit-inspector')).toBeNull();
      expect(getAll<HTMLButtonElement>('button.ghp-commit-row')[0].getAttribute('aria-current')).toBeNull();
    });

    it('selects parent commit from inspector and propagates mutations by reloading log and branches', async () => {
      await mountWithData([commitA, commitB]);

      const mutatedEvents: number[] = [];
      component.mutated.subscribe(() => mutatedEvents.push(1));

      getAll<HTMLButtonElement>('button.ghp-commit-row')[0].click();
      fixture.detectChanges();
      httpMock
        .expectOne(`/api/workspaces/ws-1/git/client/commits/${commitA.hash}`)
        .flush(makeCommitDetail(commitA));
      await settle();

      const parentBtn = getEl<HTMLButtonElement>(
        `app-git-commit-inspector button[title="${commitB.hash}"]`,
      );
      expect(parentBtn).not.toBeNull();
      parentBtn?.click();
      fixture.detectChanges();

      httpMock
        .expectOne(`/api/workspaces/ws-1/git/client/commits/${commitB.hash}`)
        .flush(makeCommitDetail(commitB));
      await settle();

      expect(component.selectedCommitSha()).toBe(commitB.hash);
      expect(getAll<HTMLButtonElement>('button.ghp-commit-row')[1].getAttribute('aria-current')).toBe(
        'true',
      );

      const inspectorDe = fixture.debugElement.query(By.css('app-git-commit-inspector'));
      inspectorDe.triggerEventHandler('mutated', undefined);
      fixture.detectChanges();

      expect(mutatedEvents).toHaveLength(1);
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/log?limit=60&skip=0')
        .flush({ commits: [commitA, commitB] });
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/branches')
        .flush({ branches: [makeBranch({ current: true })] });
      await settle();
    });
  });

  describe('filter controls', () => {
    it('submits trimmed query, file (--follow badge), and author filters and resets all filters', async () => {
      await mountWithData([makeCommit()]);

      expect(findButtonByText('Zurücksetzen')).toBeUndefined();
      expect(root().textContent).not.toContain('--follow:');

      setInputValue('#ghp-log-query', '  auth fix  ');
      setInputValue('#ghp-log-file', '  src/app/main.ts  ');
      setInputValue('#ghp-log-author', '  ada@example.test  ');
      await settle();

      expect(component.hasLogFilters()).toBe(true);
      expect(root().textContent).toContain('--follow: src/app/main.ts');
      expect(findButtonByText('Zurücksetzen')).toBeDefined();

      submitFilterForm();

      const filteredReq = httpMock.expectOne(
        '/api/workspaces/ws-1/git/client/log?q=auth+fix&author=ada%40example.test&file=src%2Fapp%2Fmain.ts&limit=60&skip=0',
      );
      expect(filteredReq.request.method).toBe('GET');
      filteredReq.flush({ commits: [makeCommit({ subject: 'auth fix' })] });
      await settle();

      expect(component.commits().map((c) => c.subject)).toEqual(['auth fix']);

      findButtonByText('Zurücksetzen')?.click();
      fixture.detectChanges();

      expect(component.logQuery()).toBe('');
      expect(component.logFile()).toBe('');
      expect(component.logBranch()).toBe('');
      expect(component.logAuthor()).toBe('');
      expect(component.logLimit()).toBe(60);
      expect(component.hasLogFilters()).toBe(false);
      expect(findButtonByText('Zurücksetzen')).toBeUndefined();
      expect(root().textContent).not.toContain('--follow:');

      const resetReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/log?limit=60&skip=0');
      resetReq.flush({ commits: [makeCommit()] });
      await settle();
    });

    it('renders formatted branch options and reloads immediately when branch filter changes', async () => {
      const branches = [
        makeBranch({ name: 'main', current: true }),
        makeBranch({ name: 'origin/develop', remote: true }),
      ];
      await mountWithData([makeCommit()], branches);

      const branchOptions = Array.from(
        getEl<HTMLSelectElement>('#ghp-log-branch')?.options ?? [],
      ).map((opt) => (opt.textContent ?? '').trim());
      expect(branchOptions).toEqual([
        'Aktueller Branch (HEAD)',
        'Alle Branches (--all)',
        'main (aktiv)',
        'origin/develop [remote]',
      ]);

      selectOptionByValue('#ghp-log-branch', '--all');
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/log?branch=--all&limit=60&skip=0')
        .flush({ commits: [makeCommit()] });
      await settle();

      selectOptionByValue('#ghp-log-branch', 'origin/develop');
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/log?branch=origin%2Fdevelop&limit=60&skip=0')
        .flush({ commits: [makeCommit()] });
      await settle();

      expect(component.logBranch()).toBe('origin/develop');
      expect(component.hasLogFilters()).toBe(true);
    });

    it('reloads immediately when page limit select changes and falls back to 60 for invalid values', async () => {
      await mountWithData([makeCommit()]);

      selectOptionByLabel('#ghp-log-limit', '30 Commits');
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/log?limit=30&skip=0')
        .flush({ commits: makeCommits(30) });
      await settle();

      expect(component.logLimit()).toBe(30);
      expect(component.hasLogFilters()).toBe(true);
      expect(findButtonByText('Mehr laden (+30)')).toBeDefined();

      component.onLogLimitChange('invalid');
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/log?limit=60&skip=0')
        .flush({ commits: [makeCommit()] });
      await settle();

      expect(component.logLimit()).toBe(60);
      expect(component.hasLogFilters()).toBe(false);
    });
  });

  describe('load-more pagination', () => {
    it('loads next page with active filters, deduplicates overlapping commits, and disables button while pending', async () => {
      await mountWithData([makeCommit()]);

      setInputValue('#ghp-log-query', 'feat');
      selectOptionByLabel('#ghp-log-limit', '30 Commits');

      const firstPage = makeCommits(30, 0);
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/log?q=feat&limit=30&skip=0')
        .flush({ commits: firstPage });
      await settle();

      expect(component.commits()).toHaveLength(30);
      expect(component.hasMoreCommits()).toBe(true);
      expect(root().textContent).toContain('30 Commit(s) geladen');
      expect(root().textContent).not.toContain('(Ende der Historie erreicht)');

      const loadMoreBtn = findButtonByText('Mehr laden (+30)');
      expect(loadMoreBtn).toBeDefined();
      expect(loadMoreBtn?.disabled).toBe(false);

      loadMoreBtn?.click();
      fixture.detectChanges();

      expect(component.loadingMore()).toBe(true);
      expect(loadMoreBtn?.disabled).toBe(true);
      expect(loadMoreBtn?.getAttribute('aria-busy')).toBe('true');

      // Guard prevents duplicate concurrent pagination request.
      await component.loadMoreLog();
      const page2Req = httpMock.expectOne(
        '/api/workspaces/ws-1/git/client/log?q=feat&limit=30&skip=30',
      );
      expect(page2Req.request.method).toBe('GET');

      const overlap = firstPage[29];
      const nextPage = [overlap, ...makeCommits(30, 30).slice(0, 29)];
      page2Req.flush({ commits: nextPage });
      await settle();

      expect(component.loadingMore()).toBe(false);
      expect(component.commits()).toHaveLength(59);
      expect(component.hasMoreCommits()).toBe(true);
      expect(root().textContent).toContain('59 Commit(s) geladen');
      expect(findButtonByText('Mehr laden (+30)')?.disabled).toBe(false);

      findButtonByText('Mehr laden (+30)')?.click();
      fixture.detectChanges();

      const page3Req = httpMock.expectOne(
        '/api/workspaces/ws-1/git/client/log?q=feat&limit=30&skip=59',
      );
      page3Req.flush({ commits: [makeCommits(1, 60)[0]] });
      await settle();

      expect(component.commits()).toHaveLength(60);
      expect(component.hasMoreCommits()).toBe(false);
      expect(root().textContent).toContain('60 Commit(s) geladen (Ende der Historie erreicht)');
      expect(findButtonByText('Mehr laden')).toBeUndefined();
    });

    it('keeps existing commits and hasMoreCommits when load-more fails and allows retrying', async () => {
      await mountWithData([makeCommit()]);

      selectOptionByLabel('#ghp-log-limit', '30 Commits');
      const firstPage = makeCommits(30, 0);
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/log?limit=30&skip=0')
        .flush({ commits: firstPage });
      await settle();

      findButtonByText('Mehr laden (+30)')?.click();
      fixture.detectChanges();

      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/log?limit=30&skip=30')
        .flush(null, { status: 502, statusText: 'Bad Gateway' });
      await settle();

      expect(component.loadingMore()).toBe(false);
      expect(component.commits()).toHaveLength(30);
      expect(component.hasMoreCommits()).toBe(true);
      const alert = getEl('z-alert[role="alert"]');
      expect(alert).not.toBeNull();
      expect(alert?.textContent).toContain('Bad Gateway');
      expect(findButtonByText('Mehr laden (+30)')).toBeDefined();

      findButtonByText('Mehr laden (+30)')?.click();
      fixture.detectChanges();

      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/log?limit=30&skip=30')
        .flush({ commits: [] });
      await settle();

      expect(getEl('z-alert[role="alert"]')).toBeNull();
      expect(component.commits()).toHaveLength(30);
      expect(component.hasMoreCommits()).toBe(false);
      expect(root().textContent).toContain('30 Commit(s) geladen (Ende der Historie erreicht)');
      expect(findButtonByText('Mehr laden')).toBeUndefined();
    });
  });
});
