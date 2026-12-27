import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ZBadgeStatus } from 'zenit-ui';
import type { GitSyncResult, GitSyncStatus } from '../../core/forge-sync.models';
import type { DetectedForgeRepo } from '../../core/forge.models';
import type { GitFileChange, WorkingTreeStatus } from '../../core/git-client.models';
import { GitStatusBarComponent } from './git-status-bar.component';

interface StatusBarInputs {
  readonly workspaceName?: string;
  readonly status?: WorkingTreeStatus | null;
  readonly loadingStatus?: boolean;
  readonly statusError?: string;
  readonly detected?: DetectedForgeRepo | null;
  readonly syncStatus?: GitSyncStatus | null;
  readonly lastSyncResult?: GitSyncResult | null;
}

const BADGE_MODIFIERS: readonly Exclude<ZBadgeStatus, 'neutral'>[] = [
  'success',
  'warning',
  'danger',
  'info',
];

function makeFileChange(
  overrides: Partial<GitFileChange> & Pick<GitFileChange, 'path'>,
): GitFileChange {
  return {
    indexStatus: ' ',
    worktreeStatus: 'M',
    staged: false,
    unstaged: true,
    untracked: false,
    conflicted: false,
    ...overrides,
  };
}

function makeStatus(overrides: Partial<WorkingTreeStatus> = {}): WorkingTreeStatus {
  return {
    repoPath: '/srv/zenit-ops',
    isGitRepo: true,
    branch: 'main',
    ahead: 0,
    behind: 0,
    clean: true,
    staged: [],
    unstaged: [],
    untracked: [],
    conflicted: [],
    files: [],
    ...overrides,
  };
}

function makeDetected(overrides: Partial<DetectedForgeRepo> = {}): DetectedForgeRepo {
  return {
    repoPath: '/srv/zenit-ops',
    detected: true,
    provider: 'github',
    hasAuth: false,
    ...overrides,
  };
}

function makeSyncStatus(overrides: Partial<GitSyncStatus> = {}): GitSyncStatus {
  return {
    repoPath: '/srv/zenit-ops',
    isGitRepo: true,
    branch: 'main',
    ahead: 0,
    behind: 0,
    clean: true,
    dirtyCount: 0,
    detected: true,
    hasToken: false,
    localBranches: ['main'],
    localTags: [],
    ...overrides,
  };
}

function makeSyncResult(overrides: Partial<GitSyncResult> = {}): GitSyncResult {
  return {
    ok: true,
    operation: 'push',
    ...overrides,
  };
}

function normalizedText(el: Element | null | undefined): string {
  return (el?.textContent ?? '').replace(/\s+/g, ' ').trim();
}

function findButton(container: ParentNode, label: string): HTMLButtonElement | undefined {
  return Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
    (btn.textContent ?? '').includes(label),
  );
}

function requireElement<T extends Element>(el: T | null | undefined, description: string): T {
  expect(el, description).toBeTruthy();
  if (!el) {
    throw new Error(`Expected element to exist: ${description}`);
  }
  return el;
}

function expectBadgeState(
  badge: HTMLElement | undefined,
  expectedText: string,
  expectedStatus: ZBadgeStatus,
  expectDot = false,
): void {
  expect(badge, `badge "${expectedText}"`).toBeDefined();
  if (!badge) {
    throw new Error(`Expected badge "${expectedText}" to exist`);
  }
  expect(normalizedText(badge)).toBe(expectedText);
  for (const mod of BADGE_MODIFIERS) {
    expect(
      badge.classList.contains(`z-badge--${mod}`),
      `badge "${expectedText}" class z-badge--${mod}`,
    ).toBe(mod === expectedStatus);
  }
  if (expectDot) {
    expect(badge.querySelector('.z-badge__dot'), `badge "${expectedText}" dot`).not.toBeNull();
  } else {
    expect(badge.querySelector('.z-badge__dot'), `badge "${expectedText}" dot`).toBeNull();
  }
}

describe('GitStatusBarComponent', () => {
  let fixture: ComponentFixture<GitStatusBarComponent> | null = null;
  let component: GitStatusBarComponent;

  function activeFixture(): ComponentFixture<GitStatusBarComponent> {
    if (!fixture) {
      throw new Error('Expected fixture to be initialized');
    }
    return fixture;
  }

  function host(): HTMLElement {
    return activeFixture().nativeElement as HTMLElement;
  }

  function mount(inputs: StatusBarInputs = {}): GitStatusBarComponent {
    const created = TestBed.createComponent(GitStatusBarComponent);
    fixture = created;
    component = created.componentInstance;

    if (inputs.workspaceName !== undefined) {
      created.componentRef.setInput('workspaceName', inputs.workspaceName);
    }
    if (inputs.status !== undefined) {
      created.componentRef.setInput('status', inputs.status);
    }
    if (inputs.loadingStatus !== undefined) {
      created.componentRef.setInput('loadingStatus', inputs.loadingStatus);
    }
    if (inputs.statusError !== undefined) {
      created.componentRef.setInput('statusError', inputs.statusError);
    }
    if (inputs.detected !== undefined) {
      created.componentRef.setInput('detected', inputs.detected);
    }
    if (inputs.syncStatus !== undefined) {
      created.componentRef.setInput('syncStatus', inputs.syncStatus);
    }
    if (inputs.lastSyncResult !== undefined) {
      created.componentRef.setInput('lastSyncResult', inputs.lastSyncResult);
    }

    created.detectChanges();
    return component;
  }

  function getRowClusters(): HTMLElement[] {
    return Array.from(host().querySelectorAll<HTMLElement>('.gsb-row > .z-cluster'));
  }

  function getLeftBadges(): HTMLElement[] {
    const clusters = getRowClusters();
    return clusters[0] ? Array.from(clusters[0].querySelectorAll<HTMLElement>('z-badge')) : [];
  }

  function getRightBadges(): HTMLElement[] {
    const clusters = getRowClusters();
    return clusters[1] ? Array.from(clusters[1].querySelectorAll<HTMLElement>('z-badge')) : [];
  }

  function getAlerts(): HTMLElement[] {
    return Array.from(host().querySelectorAll<HTMLElement>('z-alert'));
  }

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [GitStatusBarComponent],
    }).compileComponents();
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = null;
    vi.restoreAllMocks();
  });

  describe('null, loading, and non-git repository states', () => {
    it('renders default empty state with workspace name and warning token badge when status is null', () => {
      mount({ workspaceName: 'Zenit Ops', status: null, loadingStatus: false });

      const section = requireElement(
        host().querySelector<HTMLElement>('section.gsb-bar'),
        'status bar section',
      );
      expect(section.getAttribute('aria-label')).toBe('Git-Status-Übersicht');
      expect(normalizedText(host().querySelector('.gsb-row .title-sm'))).toBe('Zenit Ops');
      expect(getLeftBadges()).toHaveLength(0);

      const rightBadges = getRightBadges();
      expect(rightBadges).toHaveLength(1);
      expectBadgeState(rightBadges[0], 'Kein Token', 'warning', true);

      expect(host().querySelector('.gsb-meta')).toBeNull();
      expect(getAlerts()).toHaveLength(0);
    });

    it('shows loading badge when status is null and loadingStatus is true, and prefers status once available', () => {
      mount({ workspaceName: 'Zenit Ops', status: null, loadingStatus: true });

      const loadingBadges = getLeftBadges();
      expect(loadingBadges).toHaveLength(1);
      expectBadgeState(loadingBadges[0], 'Lade Git-Status …', 'info', false);

      activeFixture().componentRef.setInput('status', makeStatus());
      activeFixture().detectChanges();

      const loadedBadges = getLeftBadges();
      expect(loadedBadges.some((b) => normalizedText(b).includes('Lade Git-Status'))).toBe(false);
      expectBadgeState(loadedBadges[0], 'Branch: main', 'info', false);
    });

    it('renders non-git warning badge when isGitRepo is false and shows meta row when repoPath is present', () => {
      mount({
        workspaceName: 'Plain Folder',
        status: makeStatus({
          isGitRepo: false,
          repoPath: '/tmp/plain-folder',
          lastCommitSubject: undefined,
        }),
      });

      const leftBadges = getLeftBadges();
      expect(leftBadges).toHaveLength(1);
      expectBadgeState(leftBadges[0], 'Kein Git-Repository', 'warning', true);

      const metaSpans = Array.from(host().querySelectorAll<HTMLElement>('.gsb-meta > span'));
      expect(metaSpans).toHaveLength(1);
      expect(normalizedText(metaSpans[0])).toBe('/tmp/plain-folder');
      expect(metaSpans[0].classList.contains('z-mono')).toBe(true);

      activeFixture().componentRef.setInput(
        'status',
        makeStatus({ isGitRepo: false, repoPath: '', lastCommitSubject: '' }),
      );
      activeFixture().detectChanges();
      expect(host().querySelector('.gsb-meta')).toBeNull();
    });
  });

  describe('git repository status states', () => {
    it('renders clean repository badges, truncated HEAD SHA, upstream, zero counters, Sauber badge, and meta spans', () => {
      mount({
        workspaceName: 'Core Platform',
        status: makeStatus({
          branch: 'main',
          headSha: 'abcdef1234567890',
          upstream: 'origin/main',
          ahead: 0,
          behind: 0,
          clean: true,
          repoPath: '/srv/zenit-ops',
          lastCommitSubject: 'feat: initial status bar',
        }),
      });

      const badges = getLeftBadges();
      expect(badges).toHaveLength(9);
      expectBadgeState(badges[0], 'Branch: main', 'info');
      expectBadgeState(badges[1], 'HEAD abcdef1', 'neutral');
      expectBadgeState(badges[2], 'origin/main', 'neutral');
      expectBadgeState(badges[3], '↑ 0', 'neutral');
      expectBadgeState(badges[4], '↓ 0', 'neutral');
      expectBadgeState(badges[5], 'Staged: 0', 'neutral');
      expectBadgeState(badges[6], 'Unstaged: 0', 'neutral');
      expectBadgeState(badges[7], 'Untracked: 0', 'neutral');
      expectBadgeState(badges[8], 'Sauber', 'success', true);

      const metaSpans = Array.from(host().querySelectorAll<HTMLElement>('.gsb-meta > span'));
      expect(metaSpans).toHaveLength(2);
      expect(normalizedText(metaSpans[0])).toBe('/srv/zenit-ops');
      expect(normalizedText(metaSpans[1])).toBe('Letzter Commit: feat: initial status bar');

      // Short SHA (<= 7 chars) stays intact.
      activeFixture().componentRef.setInput('status', makeStatus({ headSha: 'abc1234' }));
      activeFixture().detectChanges();
      expectBadgeState(getLeftBadges()[1], 'HEAD abc1234', 'neutral');

      // Missing HEAD SHA omits the HEAD badge.
      activeFixture().componentRef.setInput('status', makeStatus({ headSha: undefined }));
      activeFixture().detectChanges();
      expect(getLeftBadges()).toHaveLength(8);
      expect(getLeftBadges().some((b) => normalizedText(b).startsWith('HEAD '))).toBe(false);
    });

    it('renders detached HEAD, missing upstream warning, and ahead/behind badges', () => {
      mount({
        workspaceName: 'Detached Repo',
        status: makeStatus({
          branch: '',
          headSha: '0123456789abcdef',
          upstream: undefined,
          ahead: 3,
          behind: 2,
          clean: true,
        }),
      });

      const badges = getLeftBadges();
      expect(badges).toHaveLength(9);
      expectBadgeState(badges[0], 'Branch: HEAD detached', 'info');
      expectBadgeState(badges[1], 'HEAD 0123456', 'neutral');
      expectBadgeState(badges[2], 'Kein Upstream', 'warning');
      expectBadgeState(badges[3], '↑ 3', 'info');
      expectBadgeState(badges[4], '↓ 2', 'warning');
      expectBadgeState(badges[8], 'Sauber', 'success', true);
    });

    it('renders dirty counters with semantic badge statuses and hides Sauber badge', () => {
      mount({
        workspaceName: 'Dirty Repo',
        status: makeStatus({
          branch: 'feat/status-bar',
          upstream: 'origin/feat/status-bar',
          clean: false,
          staged: [makeFileChange({ path: 'src/a.ts', staged: true, unstaged: false })],
          unstaged: [
            makeFileChange({ path: 'src/b.ts' }),
            makeFileChange({ path: 'src/c.ts' }),
          ],
          untracked: [
            makeFileChange({ path: 'src/d.ts', unstaged: false, untracked: true }),
            makeFileChange({ path: 'src/e.ts', unstaged: false, untracked: true }),
            makeFileChange({ path: 'src/f.ts', unstaged: false, untracked: true }),
          ],
          conflicted: [],
        }),
      });

      const badges = getLeftBadges();
      expect(badges).toHaveLength(7);
      expectBadgeState(badges[4], 'Staged: 1', 'success');
      expectBadgeState(badges[5], 'Unstaged: 2', 'warning');
      expectBadgeState(badges[6], 'Untracked: 3', 'info');
      expect(badges.some((b) => normalizedText(b) === 'Sauber')).toBe(false);
    });

    it('hides Sauber badge when conflicts exist even if clean is true', () => {
      mount({
        workspaceName: 'Conflicted Repo',
        status: makeStatus({
          clean: true,
          conflicted: [
            makeFileChange({
              path: 'src/conflict.ts',
              indexStatus: 'U',
              worktreeStatus: 'U',
              unstaged: false,
              conflicted: true,
            }),
          ],
        }),
      });

      const badges = getLeftBadges();
      expect(badges).toHaveLength(7);
      expect(badges.some((b) => normalizedText(b) === 'Sauber')).toBe(false);
    });

    it('renders meta row with only lastCommitSubject when repoPath is empty', () => {
      mount({
        status: makeStatus({
          repoPath: '',
          lastCommitSubject: 'fix: handle empty repoPath',
        }),
      });

      const metaSpans = Array.from(host().querySelectorAll<HTMLElement>('.gsb-meta > span'));
      expect(metaSpans).toHaveLength(1);
      expect(normalizedText(metaSpans[0])).toBe('Letzter Commit: fix: handle empty repoPath');

      activeFixture().componentRef.setInput(
        'status',
        makeStatus({ repoPath: '', lastCommitSubject: '' }),
      );
      activeFixture().detectChanges();
      expect(host().querySelector('.gsb-meta')).toBeNull();
    });
  });

  describe('detected forge repository and token/auth badges', () => {
    it('renders GitHub badge, instance name, and external repo link with open_in_new icon', () => {
      mount({
        detected: makeDetected({
          detected: true,
          provider: 'github',
          instanceName: 'GitHub Cloud',
          fullPath: 'Zenit-Hosting-de/zenit-ops',
          webUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops',
          hasAuth: false,
        }),
      });

      const rightCluster = getRowClusters()[1];
      const badges = getRightBadges();
      expect(badges).toHaveLength(2);
      expectBadgeState(badges[0], 'GitHub', 'info');
      expectBadgeState(badges[1], 'Kein Token', 'warning', true);

      expect(normalizedText(rightCluster.querySelector('span.caption.z-muted'))).toBe(
        'GitHub Cloud',
      );

      const link = requireElement(
        rightCluster.querySelector<HTMLAnchorElement>('a.gsb-link.mono-sm'),
        'forge repo link',
      );
      expect(link.getAttribute('href')).toBe('https://github.com/Zenit-Hosting-de/zenit-ops');
      expect(link.getAttribute('target')).toBe('_blank');
      expect(link.getAttribute('rel')).toBe('noopener noreferrer');
      expect(link.textContent).toContain('Zenit-Hosting-de/zenit-ops');
      expect(link.querySelector('z-icon')?.textContent).toContain('open_in_new');
    });

    it('renders GitLab warning badge and plain fullPath span when webUrl and instanceName are omitted', () => {
      mount({
        detected: makeDetected({
          detected: true,
          provider: 'gitlab',
          instanceName: undefined,
          fullPath: 'zenit/infra-ops',
          webUrl: undefined,
          hasAuth: true,
        }),
      });

      const rightCluster = getRowClusters()[1];
      const badges = getRightBadges();
      expect(badges).toHaveLength(2);
      expectBadgeState(badges[0], 'GitLab', 'warning');
      expectBadgeState(badges[1], 'Token-Auth aktiv', 'success', true);

      expect(rightCluster.querySelector('span.caption.z-muted')).toBeNull();
      expect(rightCluster.querySelector('a.gsb-link')).toBeNull();
      expect(normalizedText(rightCluster.querySelector('span.mono-sm'))).toBe('zenit/infra-ops');
    });

    it('hides forge provider metadata when detected is false, provider is missing, or fullPath is omitted', () => {
      mount({
        detected: makeDetected({
          detected: false,
          provider: 'github',
          instanceName: 'GitHub',
          fullPath: 'org/repo',
          webUrl: 'https://github.com/org/repo',
        }),
      });

      let rightCluster = getRowClusters()[1];
      expect(getRightBadges()).toHaveLength(1);
      expect(rightCluster.querySelector('a.gsb-link')).toBeNull();
      expect(rightCluster.querySelector('span.caption.z-muted')).toBeNull();
      expect(rightCluster.querySelector('span.mono-sm')).toBeNull();

      activeFixture().componentRef.setInput(
        'detected',
        makeDetected({
          detected: true,
          provider: undefined,
          instanceName: 'GitHub',
          fullPath: 'org/repo',
        }),
      );
      activeFixture().detectChanges();

      rightCluster = getRowClusters()[1];
      expect(getRightBadges()).toHaveLength(1);
      expect(rightCluster.querySelector('span.mono-sm')).toBeNull();

      activeFixture().componentRef.setInput(
        'detected',
        makeDetected({
          detected: true,
          provider: 'github',
          instanceName: undefined,
          fullPath: undefined,
          webUrl: 'https://github.com/org/repo',
        }),
      );
      activeFixture().detectChanges();

      rightCluster = getRowClusters()[1];
      expect(getRightBadges()).toHaveLength(2);
      expectBadgeState(getRightBadges()[0], 'GitHub', 'info');
      expect(rightCluster.querySelector('a.gsb-link')).toBeNull();
      expect(rightCluster.querySelector('span.mono-sm')).toBeNull();
    });

    it('computes tokenAuthLabel and tokenAuthBadgeStatus across all auth mode combinations', () => {
      const cases: ReadonlyArray<{
        readonly label: string;
        readonly syncStatus: GitSyncStatus | null;
        readonly detected: DetectedForgeRepo | null;
        readonly expectedText: string;
        readonly expectedStatus: ZBadgeStatus;
      }> = [
        {
          label: 'both null',
          syncStatus: null,
          detected: null,
          expectedText: 'Kein Token',
          expectedStatus: 'warning',
        },
        {
          label: 'no token and no authMode',
          syncStatus: makeSyncStatus({ hasToken: false, authMode: undefined }),
          detected: makeDetected({ hasAuth: false }),
          expectedText: 'Kein Token',
          expectedStatus: 'warning',
        },
        {
          label: 'pat-https authMode without hasToken',
          syncStatus: makeSyncStatus({ hasToken: false, authMode: 'pat-https' }),
          detected: null,
          expectedText: 'Token-Auth aktiv',
          expectedStatus: 'success',
        },
        {
          label: 'pat-https-fallback without hasToken',
          syncStatus: makeSyncStatus({ hasToken: false, authMode: 'pat-https-fallback' }),
          detected: null,
          expectedText: 'Token-HTTPS bereit',
          expectedStatus: 'info',
        },
        {
          label: 'pat-https-fallback with hasToken preserves label/status precedence',
          syncStatus: makeSyncStatus({ hasToken: true, authMode: 'pat-https-fallback' }),
          detected: null,
          expectedText: 'Token-HTTPS bereit',
          expectedStatus: 'success',
        },
        {
          label: 'syncStatus.hasToken without authMode',
          syncStatus: makeSyncStatus({ hasToken: true, authMode: undefined }),
          detected: null,
          expectedText: 'Token-Auth aktiv',
          expectedStatus: 'success',
        },
        {
          label: 'syncStatus.hasToken overrides ssh authMode',
          syncStatus: makeSyncStatus({ hasToken: true, authMode: 'ssh' }),
          detected: null,
          expectedText: 'Token-Auth aktiv',
          expectedStatus: 'success',
        },
        {
          label: 'detected.hasAuth overrides ssh authMode',
          syncStatus: makeSyncStatus({ hasToken: false, authMode: 'ssh' }),
          detected: makeDetected({ detected: false, hasAuth: true }),
          expectedText: 'Token-Auth aktiv',
          expectedStatus: 'success',
        },
        {
          label: 'detected.hasAuth with null syncStatus',
          syncStatus: null,
          detected: makeDetected({ detected: false, hasAuth: true }),
          expectedText: 'Token-Auth aktiv',
          expectedStatus: 'success',
        },
        {
          label: 'ssh authMode without token',
          syncStatus: makeSyncStatus({ hasToken: false, authMode: 'ssh' }),
          detected: makeDetected({ detected: false, hasAuth: false }),
          expectedText: 'SSH-Auth',
          expectedStatus: 'info',
        },
      ];

      mount();

      for (const tc of cases) {
        activeFixture().componentRef.setInput('syncStatus', tc.syncStatus);
        activeFixture().componentRef.setInput('detected', tc.detected);
        activeFixture().detectChanges();

        expect(component.tokenAuthLabel(), tc.label).toBe(tc.expectedText);
        expect(component.tokenAuthBadgeStatus(), tc.label).toBe(tc.expectedStatus);

        const rightBadges = getRightBadges();
        const authBadge = rightBadges[rightBadges.length - 1];
        expectBadgeState(authBadge, tc.expectedText, tc.expectedStatus, true);
      }
    });
  });

  describe('statusError alert and retryStatus output', () => {
    it('renders danger alert with error details and emits retryStatus when clicked', () => {
      mount({ statusError: 'Git-Prozess abgestürzt' });

      let retryCount = 0;
      let dismissCount = 0;
      component.retryStatus.subscribe(() => {
        retryCount += 1;
      });
      component.dismissSyncResult.subscribe(() => {
        dismissCount += 1;
      });

      const alerts = getAlerts();
      expect(alerts).toHaveLength(1);
      const alert = alerts[0];
      expect(alert.classList.contains('z-alert--danger')).toBe(true);
      expect(alert.getAttribute('role')).toBe('alert');
      expect(normalizedText(alert.querySelector('.z-alert__title'))).toBe(
        'Git-Status konnte nicht geladen werden',
      );
      expect(alert.querySelector('z-icon')?.textContent).toContain('error');
      expect(alert.querySelector('.z-alert__body')?.textContent).toContain(
        'Git-Prozess abgestürzt',
      );

      const retryBtn = requireElement(
        findButton(alert, 'Erneut versuchen'),
        'retryStatus button',
      );
      expect(retryBtn.getAttribute('type')).toBe('button');
      retryBtn.click();

      expect(retryCount).toBe(1);
      expect(dismissCount).toBe(0);

      activeFixture().componentRef.setInput('statusError', '');
      activeFixture().detectChanges();
      expect(getAlerts()).toHaveLength(0);
    });
  });

  describe('lastSyncResult banner and dismissSyncResult output', () => {
    it('renders success banner with role="status", all optional badges, truncated SHA, output pre, and emits dismissSyncResult', () => {
      mount({
        lastSyncResult: makeSyncResult({
          ok: true,
          operation: 'push',
          branch: 'feat/status-bar',
          remote: 'origin',
          authUsed: 'pat-https',
          commitSha: '1234567890abcdef',
          output: 'To github.com:Zenit-Hosting-de/zenit-ops.git\n main -> main',
        }),
      });

      let retryCount = 0;
      let dismissCount = 0;
      component.retryStatus.subscribe(() => {
        retryCount += 1;
      });
      component.dismissSyncResult.subscribe(() => {
        dismissCount += 1;
      });

      const alerts = getAlerts();
      expect(alerts).toHaveLength(1);
      const alert = alerts[0];
      expect(alert.classList.contains('z-alert--success')).toBe(true);
      expect(alert.classList.contains('z-alert--danger')).toBe(false);
      expect(alert.getAttribute('role')).toBe('status');
      expect(normalizedText(alert.querySelector('.z-alert__title'))).toBe('Push erfolgreich');

      const badges = Array.from(alert.querySelectorAll<HTMLElement>('.z-cluster z-badge'));
      expect(badges).toHaveLength(4);
      expectBadgeState(badges[0], 'Branch: feat/status-bar', 'info');
      expectBadgeState(badges[1], 'Remote: origin', 'neutral');
      expectBadgeState(badges[2], 'Auth: PAT (HTTPS)', 'success');
      expectBadgeState(badges[3], 'SHA: 1234567', 'neutral');

      expect(alert.querySelector('p.body-sm')).toBeNull();
      expect(alert.querySelector('pre.gsb-pre.mono-sm')?.textContent).toBe(
        'To github.com:Zenit-Hosting-de/zenit-ops.git\n main -> main',
      );

      const dismissBtn = requireElement(
        findButton(alert, 'Schließen'),
        'dismissSyncResult button',
      );
      expect(dismissBtn.getAttribute('type')).toBe('button');
      dismissBtn.click();

      expect(dismissCount).toBe(1);
      expect(retryCount).toBe(0);
    });

    it('maps operation titles, alert roles, error messages, short SHAs, and authUsed labels', () => {
      const cases: ReadonlyArray<{
        readonly result: GitSyncResult;
        readonly expectedTitle: string;
        readonly expectedRole: 'status' | 'alert';
        readonly expectedClass: 'z-alert--success' | 'z-alert--danger';
        readonly expectedAuth: string;
        readonly expectedSha?: string;
        readonly expectedError?: string;
      }> = [
        {
          result: makeSyncResult({
            ok: true,
            operation: 'fetch',
            authUsed: 'ssh',
            commitSha: 'short1',
          }),
          expectedTitle: 'Fetch erfolgreich',
          expectedRole: 'status',
          expectedClass: 'z-alert--success',
          expectedAuth: 'Auth: SSH',
          expectedSha: 'SHA: short1',
        },
        {
          result: makeSyncResult({
            ok: false,
            operation: 'pull',
            authUsed: 'pat-https-override',
            error: 'Non-fast-forward update rejected',
          }),
          expectedTitle: 'Pull fehlgeschlagen',
          expectedRole: 'alert',
          expectedClass: 'z-alert--danger',
          expectedAuth: 'Auth: PAT-HTTPS Override',
          expectedError: 'Non-fast-forward update rejected',
        },
        {
          result: makeSyncResult({
            ok: false,
            operation: 'rebase',
            authUsed: 'anonymous',
            error: 'Rebase conflict',
          }),
          expectedTitle: 'rebase fehlgeschlagen',
          expectedRole: 'alert',
          expectedClass: 'z-alert--danger',
          expectedAuth: 'Auth: Anonym',
          expectedError: 'Rebase conflict',
        },
        {
          result: makeSyncResult({
            ok: true,
            operation: '',
            authUsed: 'custom-helper',
          }),
          expectedTitle: 'Git-Sync erfolgreich',
          expectedRole: 'status',
          expectedClass: 'z-alert--success',
          expectedAuth: 'Auth: custom-helper',
        },
      ];

      mount();

      for (const tc of cases) {
        activeFixture().componentRef.setInput('lastSyncResult', tc.result);
        activeFixture().detectChanges();

        const alert = requireElement(getAlerts()[0], tc.expectedTitle);
        expect(alert.classList.contains(tc.expectedClass), tc.expectedTitle).toBe(true);
        expect(alert.getAttribute('role'), tc.expectedTitle).toBe(tc.expectedRole);
        expect(normalizedText(alert.querySelector('.z-alert__title'))).toBe(tc.expectedTitle);

        const badges = Array.from(alert.querySelectorAll<HTMLElement>('.z-cluster z-badge'));
        expectBadgeState(badges[0], tc.expectedAuth, 'success');

        if (tc.expectedSha) {
          expect(badges).toHaveLength(2);
          expectBadgeState(badges[1], tc.expectedSha, 'neutral');
        } else {
          expect(badges).toHaveLength(1);
        }

        const errorParagraph = alert.querySelector<HTMLElement>('p.body-sm');
        if (tc.expectedError) {
          expect(normalizedText(errorParagraph)).toBe(tc.expectedError);
        } else {
          expect(errorParagraph).toBeNull();
        }
        expect(alert.querySelector('pre.gsb-pre')).toBeNull();
      }
    });

    it('omits optional badges, error paragraph, and output pre when sync result only sets required fields', () => {
      mount({ lastSyncResult: { ok: true, operation: 'fetch' } });

      let dismissCount = 0;
      component.dismissSyncResult.subscribe(() => {
        dismissCount += 1;
      });

      const alert = requireElement(getAlerts()[0], 'minimal sync result alert');
      expect(normalizedText(alert.querySelector('.z-alert__title'))).toBe('Fetch erfolgreich');
      expect(alert.querySelectorAll('z-badge')).toHaveLength(0);
      expect(alert.querySelector('p.body-sm')).toBeNull();
      expect(alert.querySelector('pre.gsb-pre')).toBeNull();

      findButton(alert, 'Schließen')?.click();
      expect(dismissCount).toBe(1);
    });

    it('renders statusError and lastSyncResult alerts simultaneously with independent outputs', () => {
      mount({
        statusError: 'Status refresh failed',
        lastSyncResult: makeSyncResult({
          ok: false,
          operation: 'pull',
          error: 'Merge conflict during pull',
        }),
      });

      let retryCount = 0;
      let dismissCount = 0;
      component.retryStatus.subscribe(() => {
        retryCount += 1;
      });
      component.dismissSyncResult.subscribe(() => {
        dismissCount += 1;
      });

      const alerts = getAlerts();
      expect(alerts).toHaveLength(2);

      requireElement(findButton(alerts[0], 'Erneut versuchen'), 'retry button').click();
      expect(retryCount).toBe(1);
      expect(dismissCount).toBe(0);

      requireElement(findButton(alerts[1], 'Schließen'), 'dismiss button').click();
      expect(retryCount).toBe(1);
      expect(dismissCount).toBe(1);
    });
  });
});
