import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type { GitSyncResult } from '../../core/forge-sync.models';
import type {
  CommitAndPushResponse,
  GitFileChange,
  WorkingTreeStatus,
} from '../../core/git-client.models';
import type { DiffFinding, DiffReviewReport } from '../../core/models';
import { GitCommitComposerComponent } from './git-commit-composer.component';

interface MockToast {
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

function makeFileChange(overrides: Partial<GitFileChange> = {}): GitFileChange {
  return {
    path: 'src/app.ts',
    indexStatus: 'M',
    worktreeStatus: '',
    staged: true,
    unstaged: false,
    untracked: false,
    conflicted: false,
    ...overrides,
  };
}

function makeStatus(overrides: Partial<WorkingTreeStatus> = {}): WorkingTreeStatus {
  const staged = overrides.staged ?? [makeFileChange()];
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

function makeFinding(overrides: Partial<DiffFinding> = {}): DiffFinding {
  return {
    severity: 'critical',
    category: 'secret',
    repo: 'zenit-ops',
    file: 'src/config.ts',
    line: 14,
    message: 'Potenzielles Secret erkannt',
    snippet: 'const token = "[REDACTED]";',
    ...overrides,
  };
}

function makeScanReport(overrides: Partial<DiffReviewReport> = {}): DiffReviewReport {
  return {
    workspaceId: 'ws-1',
    scannedRepos: 1,
    changedFiles: 2,
    additions: 12,
    deletions: 4,
    criticalCount: 0,
    warningCount: 0,
    infoCount: 0,
    safeToCommit: true,
    suggestedCommit: '',
    findings: [],
    scannedAt: '2026-12-27T12:00:00Z',
    ...overrides,
  };
}

function makePushResult(overrides: Partial<GitSyncResult> = {}): GitSyncResult {
  return {
    ok: true,
    operation: 'push',
    branch: 'main',
    remote: 'origin',
    commitSha: 'abc1234567890',
    ...overrides,
  };
}

function makeCommitResponse(
  overrides: Partial<CommitAndPushResponse> = {},
): CommitAndPushResponse {
  return {
    commit: {
      ok: true,
      sha: 'abc1234567890',
      short: 'abc1234',
      subject: 'feat: add composer spec',
    },
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('GitCommitComposerComponent', () => {
  let fixture: ComponentFixture<GitCommitComposerComponent>;
  let component: GitCommitComposerComponent;
  let httpMock: HttpTestingController;
  let toastMock: MockToast;

  const root = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    root().querySelector<T>(selector);

  const getAll = <T extends HTMLElement>(selector: string): T[] =>
    Array.from(root().querySelectorAll<T>(selector));

  const getButtonByText = (label: string): HTMLButtonElement | undefined =>
    getAll<HTMLButtonElement>('button').find((btn) => (btn.textContent ?? '').trim().endsWith(label));

  const getExactButton = (label: string): HTMLButtonElement | undefined =>
    getAll<HTMLButtonElement>('button').find((btn) => {
      const text = (btn.textContent ?? '').replace(/\s+/g, ' ').trim();
      return text === label || text.endsWith(` ${label}`);
    });

  const getPrefixButtons = (): HTMLButtonElement[] =>
    getAll<HTMLButtonElement>('.gcc-prefix-chip');

  const getCheckboxes = (): HTMLInputElement[] =>
    getAll<HTMLInputElement>('z-checkbox input[type="checkbox"]');

  const getSubjectInput = (): HTMLInputElement | null =>
    getEl<HTMLInputElement>('#git-commit-subject');

  const getBodyTextarea = (): HTMLTextAreaElement | null =>
    getEl<HTMLTextAreaElement>('#git-commit-body');

  const getCharCount = (): HTMLElement | null =>
    getEl<HTMLElement>('.gcc-char-count');

  const getForm = (): HTMLFormElement | null =>
    getEl<HTMLFormElement>('form.gcc-composer');

  const getCommitButton = (): HTMLButtonElement | null =>
    getEl<HTMLButtonElement>('button[type="submit"]');

  const getCommitAndPushButton = (): HTMLButtonElement | undefined =>
    getExactButton('Commit & Push (Token)');

  const getHeaderScanButton = (): HTMLButtonElement | undefined =>
    getExactButton('Security & Diff-Scan');

  const getFooterScanButton = (): HTMLButtonElement | undefined =>
    getExactButton('Staged prüfen');

  const setInputValue = (el: HTMLInputElement | HTMLTextAreaElement, value: string): void => {
    el.value = value;
    el.dispatchEvent(new Event('input', { bubbles: true }));
    fixture.detectChanges();
  };

  const configureInputs = (inputs: {
    workspaceId?: string;
    layerId?: string;
    status?: WorkingTreeStatus | null;
    detectedInstanceId?: string;
    useTokenHttps?: boolean;
  }): void => {
    fixture.componentRef.setInput('workspaceId', inputs.workspaceId ?? 'ws-1');
    if ('layerId' in inputs) {
      fixture.componentRef.setInput('layerId', inputs.layerId ?? '');
    }
    if ('status' in inputs) {
      fixture.componentRef.setInput('status', inputs.status ?? null);
    }
    if ('detectedInstanceId' in inputs) {
      fixture.componentRef.setInput('detectedInstanceId', inputs.detectedInstanceId ?? '');
    }
    if ('useTokenHttps' in inputs) {
      fixture.componentRef.setInput('useTokenHttps', inputs.useTokenHttps ?? true);
    }
    fixture.detectChanges();
  };

  beforeEach(async () => {
    toastMock = {
      success: vi.fn<ZToast['success']>(() => 1),
      warning: vi.fn<ZToast['warning']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [GitCommitComposerComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    fixture = TestBed.createComponent(GitCommitComposerComponent);
    component = fixture.componentInstance;
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
    vi.useRealTimers();
    vi.restoreAllMocks();
    fixture.destroy();
    TestBed.resetTestingModule();
  });

  describe('creation and initial state', () => {
    it('renders composer controls, prefix chips, counter, and disabled commit buttons initially', () => {
      configureInputs({
        workspaceId: 'ws-1',
        status: makeStatus({ staged: [] }),
      });

      expect(component).toBeTruthy();
      expect(getEl('.z-panel__title')?.textContent?.trim()).toBe('Commit-Composer');

      const prefixButtons = getPrefixButtons();
      expect(prefixButtons.map((btn) => btn.textContent?.trim())).toEqual([
        'feat:',
        'fix:',
        'refactor:',
        'docs:',
        'chore:',
        'test:',
      ]);
      for (const btn of prefixButtons) {
        expect(btn.getAttribute('aria-pressed')).toBe('false');
        expect(btn.classList.contains('gcc-prefix-chip--active')).toBe(false);
      }

      const counter = getCharCount();
      expect(counter?.textContent?.trim()).toBe('0 / 72');
      expect(counter?.getAttribute('aria-live')).toBe('polite');
      expect(counter?.getAttribute('title')).toBe(
        'Zeichenanzahl des Commit-Betreffs (Empfehlung: max. 50–72 Zeichen).',
      );
      expect(counter?.classList.contains('gcc-char-count--warning')).toBe(false);
      expect(counter?.classList.contains('gcc-char-count--danger')).toBe(false);

      expect(getCommitButton()?.disabled).toBe(true);
      expect(getCommitAndPushButton()?.disabled).toBe(true);
      expect(getHeaderScanButton()?.disabled).toBe(false);
      expect(getFooterScanButton()?.disabled).toBe(false);
      expect(getEl('z-alert')).toBeNull();
      expect(getEl('.gcc-scan-box')).toBeNull();
      expect(root().textContent).toContain(
        'Stage mindestens eine Datei oder aktiviere „Alle Änderungen automatisch stagen“.',
      );
    });
  });

  describe('conventional prefix toggles', () => {
    beforeEach(() => {
      vi.useFakeTimers();
      configureInputs({ workspaceId: 'ws-1', status: makeStatus() });
    });

    it('applies a prefix on click, marks it active, focuses subject, and places caret at the end', async () => {
      const featBtn = getPrefixButtons()[0];
      featBtn.click();
      fixture.detectChanges();
      await flushMicrotasks();
      vi.advanceTimersByTime(0);

      expect(component.commitSubject()).toBe('feat: ');
      expect(component.activeConventionalPrefix()).toBe('feat:');
      expect(featBtn.getAttribute('aria-pressed')).toBe('true');
      expect(featBtn.classList.contains('gcc-prefix-chip--active')).toBe(true);

      const subjectEl = getSubjectInput();
      expect(subjectEl).not.toBeNull();
      expect(subjectEl?.value).toBe('feat: ');
      expect(document.activeElement).toBe(subjectEl);
      expect(subjectEl?.selectionStart).toBe('feat: '.length);
      expect(subjectEl?.selectionEnd).toBe('feat: '.length);
    });

    it('switches an existing prefix while preserving scope, breaking marker, and subject text', async () => {
      component.commitSubject.set('feat(ui)!: add prefix toggle');
      fixture.detectChanges();
      await flushMicrotasks();

      const buttons = getPrefixButtons();
      expect(buttons[0].getAttribute('aria-pressed')).toBe('true');
      expect(buttons[1].getAttribute('aria-pressed')).toBe('false');

      buttons[1].click();
      fixture.detectChanges();
      await flushMicrotasks();
      vi.advanceTimersByTime(0);

      expect(component.commitSubject()).toBe('fix(ui)!: add prefix toggle');
      expect(component.activeConventionalPrefix()).toBe('fix:');
      expect(buttons[0].getAttribute('aria-pressed')).toBe('false');
      expect(buttons[1].getAttribute('aria-pressed')).toBe('true');
      expect(buttons[1].classList.contains('gcc-prefix-chip--active')).toBe(true);
    });

    it('removes the active prefix when clicked a second time', async () => {
      component.commitSubject.set('docs: update readme');
      fixture.detectChanges();
      await flushMicrotasks();

      const docsBtn = getPrefixButtons()[3];
      expect(docsBtn.getAttribute('aria-pressed')).toBe('true');

      docsBtn.click();
      fixture.detectChanges();
      await flushMicrotasks();
      vi.advanceTimersByTime(0);

      expect(component.commitSubject()).toBe('update readme');
      expect(component.activeConventionalPrefix()).toBe('');
      expect(docsBtn.getAttribute('aria-pressed')).toBe('false');
      expect(docsBtn.classList.contains('gcc-prefix-chip--active')).toBe(false);
    });

    it('detects conventional prefix case-insensitively when typing into the subject input', () => {
      const subjectEl = getSubjectInput();
      expect(subjectEl).not.toBeNull();
      if (!subjectEl) return;

      setInputValue(subjectEl, 'REFACTOR(api): split handler');

      const refactorBtn = getPrefixButtons()[2];
      expect(component.activeConventionalPrefix()).toBe('refactor:');
      expect(refactorBtn.getAttribute('aria-pressed')).toBe('true');
      expect(refactorBtn.classList.contains('gcc-prefix-chip--active')).toBe(true);
    });
  });

  describe('subject counter', () => {
    beforeEach(() => {
      configureInputs({ workspaceId: 'ws-1', status: makeStatus() });
    });

    it('stays neutral up to 50 chars, switches to warning for 51-72 chars, and danger above 72 chars', () => {
      const subjectEl = getSubjectInput();
      const counter = getCharCount();
      expect(subjectEl).not.toBeNull();
      expect(counter).not.toBeNull();
      if (!subjectEl || !counter) return;

      setInputValue(subjectEl, 'a'.repeat(50));
      expect(counter.textContent?.trim()).toBe('50 / 72');
      expect(counter.classList.contains('gcc-char-count--warning')).toBe(false);
      expect(counter.classList.contains('gcc-char-count--danger')).toBe(false);
      expect(counter.getAttribute('title')).toBe(
        'Zeichenanzahl des Commit-Betreffs (Empfehlung: max. 50–72 Zeichen).',
      );

      setInputValue(subjectEl, 'a'.repeat(51));
      expect(counter.textContent?.trim()).toBe('51 / 72');
      expect(counter.classList.contains('gcc-char-count--warning')).toBe(true);
      expect(counter.classList.contains('gcc-char-count--danger')).toBe(false);
      expect(counter.getAttribute('title')).toBe(
        'Empfohlene Richtlänge von 50 Zeichen überschritten.',
      );

      setInputValue(subjectEl, 'a'.repeat(72));
      expect(counter.textContent?.trim()).toBe('72 / 72');
      expect(counter.classList.contains('gcc-char-count--warning')).toBe(true);
      expect(counter.classList.contains('gcc-char-count--danger')).toBe(false);

      setInputValue(subjectEl, 'a'.repeat(73));
      expect(counter.textContent?.trim()).toBe('73 / 72');
      expect(counter.classList.contains('gcc-char-count--warning')).toBe(false);
      expect(counter.classList.contains('gcc-char-count--danger')).toBe(true);
      expect(counter.getAttribute('title')).toBe(
        'Empfohlene Maximallänge von 72 Zeichen überschritten.',
      );
    });
  });

  describe('commit button disabled/enabled state and options', () => {
    it('disables commit and scan buttons when workspaceId is missing or repository is not git', () => {
      configureInputs({ workspaceId: '', status: makeStatus() });
      component.commitSubject.set('feat: message');
      fixture.detectChanges();

      expect(component.canCommit()).toBe(false);
      expect(getCommitButton()?.disabled).toBe(true);
      expect(getCommitAndPushButton()?.disabled).toBe(true);
      expect(getHeaderScanButton()?.disabled).toBe(true);
      expect(getFooterScanButton()?.disabled).toBe(true);

      configureInputs({ workspaceId: 'ws-1', status: null });
      expect(component.canCommit()).toBe(false);
      expect(getCommitButton()?.disabled).toBe(true);
      expect(getCommitAndPushButton()?.disabled).toBe(true);
      expect(getHeaderScanButton()?.disabled).toBe(false);
      expect(getFooterScanButton()?.disabled).toBe(false);

      configureInputs({
        workspaceId: 'ws-1',
        status: makeStatus({ isGitRepo: false, staged: [] }),
      });
      expect(component.canCommit()).toBe(false);
      expect(getCommitButton()?.disabled).toBe(true);
      expect(getCommitAndPushButton()?.disabled).toBe(true);
      expect(getHeaderScanButton()?.disabled).toBe(true);
      expect(getFooterScanButton()?.disabled).toBe(true);
    });

    it('requires both a non-blank subject and staged files unless stageAll or amend is enabled', () => {
      configureInputs({
        workspaceId: 'ws-1',
        status: makeStatus({
          staged: [
            makeFileChange({ path: 'src/a.ts' }),
            makeFileChange({ path: 'src/b.ts' }),
          ],
        }),
      });

      expect(component.commitHint()).toBe('2 Datei(en) zum Commit vorgemerkt.');
      expect(getCommitButton()?.disabled).toBe(true);
      expect(getCommitAndPushButton()?.disabled).toBe(true);

      component.commitSubject.set('   ');
      fixture.detectChanges();
      expect(component.canCommit()).toBe(false);
      expect(getCommitButton()?.disabled).toBe(true);

      component.commitSubject.set('feat: add validation');
      fixture.detectChanges();
      expect(component.canCommit()).toBe(true);
      expect(getCommitButton()?.disabled).toBe(false);
      expect(getCommitAndPushButton()?.disabled).toBe(false);

      configureInputs({
        workspaceId: 'ws-1',
        status: makeStatus({ staged: [] }),
      });
      expect(component.canCommit()).toBe(false);
      expect(getCommitButton()?.disabled).toBe(true);

      const stageAllCheckbox = getCheckboxes()[1];
      stageAllCheckbox.click();
      fixture.detectChanges();

      expect(component.commitStageAll()).toBe(true);
      expect(component.commitHint()).toBe(
        'Alle offenen Änderungen werden vor dem Commit automatisch gestaged.',
      );
      expect(component.canCommit()).toBe(true);
      expect(getCommitButton()?.disabled).toBe(false);
      expect(getCommitAndPushButton()?.disabled).toBe(false);
    });

    it('prefills lastCommitSubject on amend toggle without overwriting custom subjects and updates hints', async () => {
      configureInputs({
        workspaceId: 'ws-1',
        status: makeStatus({ staged: [], lastCommitSubject: 'fix: previous commit' }),
      });

      const amendCheckbox = getCheckboxes()[0];
      amendCheckbox.click();
      fixture.detectChanges();
      await flushMicrotasks();

      expect(component.commitAmend()).toBe(true);
      expect(component.commitSubject()).toBe('fix: previous commit');
      expect(component.commitHint()).toBe('Ändert den letzten Commit („fix: previous commit“).');
      expect(component.canCommit()).toBe(true);
      expect(getCommitButton()?.disabled).toBe(false);

      amendCheckbox.click();
      fixture.detectChanges();
      component.commitSubject.set('feat: custom subject');
      amendCheckbox.click();
      fixture.detectChanges();

      expect(component.commitSubject()).toBe('feat: custom subject');

      configureInputs({
        workspaceId: 'ws-1',
        status: makeStatus({ staged: [], lastCommitSubject: undefined }),
      });
      expect(component.commitHint()).toBe('Ändert den letzten lokalen Commit (--amend).');
      expect(component.canCommit()).toBe(true);
    });

    it('emits useTokenHttpsChange when toggling the HTTPS token checkbox', () => {
      const emitted: boolean[] = [];
      component.useTokenHttpsChange.subscribe((value: boolean) => emitted.push(value));
      configureInputs({ workspaceId: 'ws-1', status: makeStatus(), useTokenHttps: true });

      const tokenCheckbox = getCheckboxes()[2];
      tokenCheckbox.click();
      fixture.detectChanges();
      expect(emitted).toEqual([false]);

      configureInputs({ workspaceId: 'ws-1', status: makeStatus(), useTokenHttps: false });
      tokenCheckbox.click();
      fixture.detectChanges();
      expect(emitted).toEqual([false, true]);
    });

    it('disables sibling commit button and marks active button busy during commit and commit-and-push', async () => {
      configureInputs({ workspaceId: 'ws-1', status: makeStatus() });
      component.commitSubject.set('feat: wire composer');
      fixture.detectChanges();

      const commitPromise = component.submitCommit(false);
      fixture.detectChanges();

      expect(getCommitButton()?.getAttribute('aria-busy')).toBe('true');
      expect(getCommitAndPushButton()?.disabled).toBe(true);

      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/commit')
        .flush(makeCommitResponse());
      await commitPromise;
      fixture.detectChanges();

      expect(getCommitButton()?.getAttribute('aria-busy')).toBeNull();

      component.commitSubject.set('feat: push changes');
      fixture.detectChanges();

      const pushPromise = component.submitCommit(true);
      fixture.detectChanges();

      expect(getCommitAndPushButton()?.getAttribute('aria-busy')).toBe('true');
      expect(getCommitButton()?.disabled).toBe(true);

      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/commit')
        .flush(makeCommitResponse({ pushResult: makePushResult() }));
      await pushPromise;
      fixture.detectChanges();

      expect(getCommitAndPushButton()?.getAttribute('aria-busy')).toBeNull();
    });
  });

  describe('pre-commit review findings and danger alert', () => {
    beforeEach(() => {
      configureInputs({ workspaceId: 'ws-1', layerId: 'web', status: makeStatus() });
    });

    it('scans staged diff via header button and renders clean success state', async () => {
      const scanBtn = getHeaderScanButton();
      expect(scanBtn).toBeDefined();
      scanBtn?.click();
      fixture.detectChanges();

      expect(component.scanningDiff()).toBe(true);
      expect(scanBtn?.getAttribute('aria-busy')).toBe('true');
      expect(getFooterScanButton()?.getAttribute('aria-busy')).toBe('true');

      const req = httpMock.expectOne('/api/workspaces/ws-1/review/diff?layerId=web&scope=staged');
      expect(req.request.method).toBe('GET');
      req.flush(makeScanReport({ changedFiles: 2, additions: 12, deletions: 4 }));

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.scanningDiff()).toBe(false);
      expect(getEl('z-alert')).toBeNull();
      const scanBox = getEl('.gcc-scan-box');
      expect(scanBox).not.toBeNull();
      expect(scanBox?.getAttribute('role')).toBe('region');

      const badges = getAll<HTMLElement>('.gcc-scan-head z-badge');
      expect(badges[0].classList.contains('z-badge--success')).toBe(true);
      expect(badges[0].textContent?.trim()).toBe('Sicher zum Committen');
      expect(badges[1].textContent?.trim()).toBe('Staged: 2 Datei(en)');
      expect(getEl('.gcc-stat-add')?.textContent?.trim()).toBe('+12');
      expect(getEl('.gcc-stat-del')?.textContent?.trim()).toBe('-4');
      expect(getEl('.gcc-scan-empty')?.textContent).toContain(
        'Keine Secrets, Debug-Reste oder geschützten Dateien im gestagten Diff gefunden.',
      );
      expect(toastMock.success).toHaveBeenCalledWith(
        'Security & Diff-Scan abgeschlossen — keine kritischen Befunde.',
      );
    });

    it('scans via footer button without layerId and renders warning summary', async () => {
      configureInputs({ workspaceId: 'ws-1', layerId: '', status: makeStatus() });

      getFooterScanButton()?.click();
      fixture.detectChanges();

      const req = httpMock.expectOne('/api/workspaces/ws-1/review/diff?scope=staged');
      expect(req.request.method).toBe('GET');
      req.flush(
        makeScanReport({
          warningCount: 2,
          findings: [
            makeFinding({ severity: 'warning', category: 'debug', line: 8, message: 'console.log gefunden' }),
            makeFinding({ severity: 'warning', category: 'quality', line: 22, message: 'TODO prüfen' }),
          ],
        }),
      );

      await flushMicrotasks();
      fixture.detectChanges();

      const primaryBadge = getEl('.gcc-scan-head z-badge');
      expect(primaryBadge?.classList.contains('z-badge--warning')).toBe(true);
      expect(primaryBadge?.textContent?.trim()).toBe('2 Warnung(en)');
      expect(toastMock.warning).toHaveBeenCalledWith(
        'Security-Scan: 2 Warnung(en) im gestagten Diff gefunden.',
      );
    });

    it('renders critical, warning, and info findings, applies suggested commit, and closes report', async () => {
      getHeaderScanButton()?.click();
      fixture.detectChanges();

      const req = httpMock.expectOne('/api/workspaces/ws-1/review/diff?layerId=web&scope=staged');
      req.flush(
        makeScanReport({
          criticalCount: 1,
          warningCount: 1,
          infoCount: 1,
          safeToCommit: false,
          suggestedCommit: '  feat(git): tighten validation  ',
          findings: [
            makeFinding({
              severity: 'critical',
              category: 'secret',
              file: 'src/config.ts',
              line: 14,
              message: 'API-Schlüssel gefunden',
              snippet: 'const secret = "[REDACTED]";',
            }),
            makeFinding({
              severity: 'warning',
              category: 'debug',
              file: 'src/app.ts',
              line: undefined,
              message: 'Debug-Log entfernen',
              snippet: undefined,
            }),
            makeFinding({
              severity: 'info',
              category: 'quality',
              file: 'README.md',
              line: 3,
              message: 'Doku aktualisieren',
              snippet: undefined,
            }),
          ],
        }),
      );

      await flushMicrotasks();
      fixture.detectChanges();

      const headBadges = getAll<HTMLElement>('.gcc-scan-head z-badge');
      expect(headBadges[0].classList.contains('z-badge--danger')).toBe(true);
      expect(headBadges[0].textContent?.trim()).toBe('1 kritisch');
      expect(headBadges[2].classList.contains('z-badge--warning')).toBe(true);
      expect(headBadges[2].textContent?.trim()).toBe('1 Warnungen');
      expect(headBadges[3].classList.contains('z-badge--info')).toBe(true);
      expect(headBadges[3].textContent?.trim()).toBe('1 Info');

      const rows = getAll<HTMLElement>('.gcc-finding-row');
      expect(rows).toHaveLength(3);

      expect(rows[0].classList.contains('gcc-finding-row--critical')).toBe(true);
      const criticalBadge = rows[0].querySelector('z-badge');
      expect(criticalBadge?.classList.contains('z-badge--danger')).toBe(true);
      expect(criticalBadge?.textContent?.trim()).toBe('CRITICAL');
      expect(rows[0].textContent).toContain('secret');
      expect(rows[0].textContent).toContain('src/config.ts:14');
      expect(rows[0].textContent).toContain('API-Schlüssel gefunden');
      expect(rows[0].querySelector('.gcc-snippet')?.textContent?.trim()).toBe(
        'const secret = "[REDACTED]";',
      );

      expect(rows[1].classList.contains('gcc-finding-row--warning')).toBe(true);
      const warningBadge = rows[1].querySelector('z-badge');
      expect(warningBadge?.classList.contains('z-badge--warning')).toBe(true);
      expect(warningBadge?.textContent?.trim()).toBe('WARNING');
      expect(rows[1].textContent).toContain('src/app.ts');
      expect(rows[1].textContent).not.toContain('src/app.ts:');
      expect(rows[1].querySelector('.gcc-snippet')).toBeNull();

      expect(rows[2].classList.contains('gcc-finding-row--critical')).toBe(false);
      expect(rows[2].classList.contains('gcc-finding-row--warning')).toBe(false);
      const infoBadge = rows[2].querySelector('z-badge');
      expect(infoBadge?.classList.contains('z-badge--info')).toBe(true);
      expect(infoBadge?.textContent?.trim()).toBe('INFO');
      expect(rows[2].textContent).toContain('README.md:3');

      expect(toastMock.error).toHaveBeenCalledWith(
        'Security-Scan: 1 kritische Befunde im gestagten Diff entdeckt!',
      );

      getButtonByText('Vorschlag übernehmen')?.click();
      fixture.detectChanges();
      expect(component.commitSubject()).toBe('feat(git): tighten validation');

      component.applySuggestedCommit('   ');
      expect(component.commitSubject()).toBe('feat(git): tighten validation');

      getEl<HTMLButtonElement>('button[aria-label="Scan-Bericht schließen"]')?.click();
      fixture.detectChanges();
      expect(component.scanReport()).toBeNull();
      expect(getEl('.gcc-scan-box')).toBeNull();
    });

    it('renders danger alert and clears previous scan report when diff scan fails', async () => {
      component.scanReport.set(makeScanReport());
      fixture.detectChanges();
      expect(getEl('.gcc-scan-box')).not.toBeNull();

      getHeaderScanButton()?.click();
      fixture.detectChanges();

      httpMock
        .expectOne('/api/workspaces/ws-1/review/diff?layerId=web&scope=staged')
        .flush({ error: 'Scanner nicht verfügbar' }, { status: 500, statusText: 'Server Error' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.scanningDiff()).toBe(false);
      expect(component.scanReport()).toBeNull();
      expect(getEl('.gcc-scan-box')).toBeNull();
      expect(component.scanError()).toBe('Scanner nicht verfügbar');
      expect(toastMock.error).toHaveBeenCalledWith('Scanner nicht verfügbar');

      const alert = getEl<HTMLElement>('z-alert');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--danger')).toBe(true);
      expect(alert?.getAttribute('role')).toBe('alert');
      expect(alert?.querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'Security & Diff-Scan fehlgeschlagen',
      );
      expect(alert?.textContent).toContain('Scanner nicht verfügbar');
    });

    it('normalizes missing findings array and ignores stale responses on context switch or clear', async () => {
      const firstPromise = component.runSecurityDiffScan();
      const firstReq = httpMock.expectOne(
        '/api/workspaces/ws-1/review/diff?layerId=web&scope=staged',
      );
      firstReq.flush({
        ...makeScanReport(),
        findings: null as unknown as DiffFinding[],
      });
      await firstPromise;
      fixture.detectChanges();

      expect(component.scanReport()?.findings).toEqual([]);
      expect(getEl('.gcc-scan-empty')).not.toBeNull();

      component.scanError.set('vorheriger Fehler');
      const stalePromise = component.runSecurityDiffScan();
      const staleReq = httpMock.expectOne(
        '/api/workspaces/ws-1/review/diff?layerId=web&scope=staged',
      );

      configureInputs({ workspaceId: 'ws-2', layerId: 'api', status: makeStatus() });
      expect(component.scanReport()).toBeNull();
      expect(component.scanError()).toBe('');
      expect(component.scanningDiff()).toBe(false);

      staleReq.flush(makeScanReport({ workspaceId: 'ws-1', criticalCount: 3 }));
      await stalePromise;
      fixture.detectChanges();

      expect(component.scanReport()).toBeNull();
      expect(toastMock.error).not.toHaveBeenCalled();

      const clearedPromise = component.runSecurityDiffScan();
      const clearedReq = httpMock.expectOne(
        '/api/workspaces/ws-2/review/diff?layerId=api&scope=staged',
      );
      component.clearScanReport();
      clearedReq.flush({ error: 'später Fehler' }, { status: 500, statusText: 'Server Error' });
      await clearedPromise;

      expect(component.scanError()).toBe('');
      expect(toastMock.error).not.toHaveBeenCalled();
    });
  });

  describe('emitted commit actions and keyboard shortcuts', () => {
    it('submits commit via form button, resets composer state, clears scan report, and emits committed', async () => {
      const committedSpy = vi.fn<() => void>();
      const pushSpy = vi.fn<(result: GitSyncResult) => void>();
      component.committed.subscribe(committedSpy);
      component.pushResultReceived.subscribe(pushSpy);

      configureInputs({
        workspaceId: 'ws-1',
        layerId: 'web',
        status: makeStatus({ staged: [] }),
        detectedInstanceId: 'gh-1',
        useTokenHttps: false,
      });
      await fixture.whenStable();

      const subjectEl = getSubjectInput();
      const bodyEl = getBodyTextarea();
      expect(subjectEl).not.toBeNull();
      expect(bodyEl).not.toBeNull();
      if (!subjectEl || !bodyEl) return;

      setInputValue(subjectEl, '  feat: add composer tests  ');
      setInputValue(bodyEl, '  Detailed commit body  ');
      getCheckboxes()[1].click();
      component.scanReport.set(makeScanReport());
      fixture.detectChanges();

      getCommitButton()?.click();
      fixture.detectChanges();

      const req = httpMock.expectOne('/api/workspaces/ws-1/git/client/commit');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        layerId: 'web',
        message: 'feat: add composer tests',
        body: 'Detailed commit body',
        amend: false,
        stageAll: true,
        push: false,
        instanceId: 'gh-1',
        useTokenHttps: false,
      });
      req.flush(makeCommitResponse());

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.commitSubject()).toBe('');
      expect(component.commitBody()).toBe('');
      expect(component.commitAmend()).toBe(false);
      expect(component.scanReport()).toBeNull();
      expect(component.committing()).toBe(false);
      expect(committedSpy).toHaveBeenCalledTimes(1);
      expect(pushSpy).not.toHaveBeenCalled();
      expect(toastMock.success).toHaveBeenCalledWith('Commit (abc1234) erstellt.');
    });

    it('emits pushResultReceived and shows success or warning toasts for commit and push', async () => {
      const committedSpy = vi.fn<() => void>();
      const pushResults: GitSyncResult[] = [];
      component.committed.subscribe(committedSpy);
      component.pushResultReceived.subscribe((result: GitSyncResult) => pushResults.push(result));

      configureInputs({
        workspaceId: 'ws-1',
        status: makeStatus(),
        useTokenHttps: true,
      });

      component.commitSubject.set('feat: push ok');
      fixture.detectChanges();
      getCommitAndPushButton()?.click();
      fixture.detectChanges();

      const okPush = makePushResult({ ok: true });
      const okReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/commit');
      expect(okReq.request.body).toEqual({
        layerId: undefined,
        message: 'feat: push ok',
        body: undefined,
        amend: false,
        stageAll: false,
        push: true,
        instanceId: undefined,
        useTokenHttps: true,
      });
      okReq.flush(makeCommitResponse({ pushResult: okPush }));

      await flushMicrotasks();
      fixture.detectChanges();

      expect(pushResults).toEqual([okPush]);
      expect(committedSpy).toHaveBeenCalledTimes(1);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Commit (abc1234) erstellt und erfolgreich gepusht.',
      );

      component.commitSubject.set('feat: push fail');
      fixture.detectChanges();
      getCommitAndPushButton()?.click();
      fixture.detectChanges();

      const failedPush = makePushResult({ ok: false, error: 'non-fast-forward' });
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/commit')
        .flush(makeCommitResponse({ pushResult: failedPush }));

      await flushMicrotasks();
      fixture.detectChanges();

      expect(pushResults).toEqual([okPush, failedPush]);
      expect(committedSpy).toHaveBeenCalledTimes(2);
      expect(toastMock.warning).toHaveBeenCalledWith(
        'Commit (abc1234) lokal erstellt, aber Push fehlgeschlagen: non-fast-forward',
      );
      expect(component.committingAndPushing()).toBe(false);

      component.commitSubject.set('feat: push missing result');
      fixture.detectChanges();
      getCommitAndPushButton()?.click();
      fixture.detectChanges();

      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/commit')
        .flush(makeCommitResponse({ pushResult: undefined }));

      await flushMicrotasks();
      fixture.detectChanges();

      expect(pushResults).toHaveLength(2);
      expect(committedSpy).toHaveBeenCalledTimes(3);
      expect(toastMock.warning).toHaveBeenCalledWith(
        'Commit (abc1234) lokal erstellt, aber Push fehlgeschlagen: Siehe Details',
      );
    });

    it('keeps form values and still emits committed on commit.ok false, and skips emit on HTTP error', async () => {
      const committedSpy = vi.fn<() => void>();
      component.committed.subscribe(committedSpy);
      configureInputs({ workspaceId: 'ws-1', status: makeStatus() });

      component.commitSubject.set('fix: rejected commit');
      component.commitBody.set('keep me');
      component.commitAmend.set(true);
      fixture.detectChanges();

      const rejectedPromise = component.submitCommit(false);
      httpMock.expectOne('/api/workspaces/ws-1/git/client/commit').flush({
        commit: { ok: false, error: 'hook failed' },
      });
      await rejectedPromise;

      expect(component.commitSubject()).toBe('fix: rejected commit');
      expect(component.commitBody()).toBe('keep me');
      expect(component.commitAmend()).toBe(true);
      expect(toastMock.error).toHaveBeenCalledWith('hook failed');
      expect(committedSpy).toHaveBeenCalledTimes(1);

      const errorPromise = component.submitCommit(true);
      httpMock
        .expectOne('/api/workspaces/ws-1/git/client/commit')
        .flush({ error: 'network down' }, { status: 500, statusText: 'Server Error' });
      await errorPromise;

      expect(component.committing()).toBe(false);
      expect(component.committingAndPushing()).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('network down');
      expect(committedSpy).toHaveBeenCalledTimes(1);
    });

    it('warns without HTTP request when amending without subject or lastCommitSubject, and guards empty workspaceId', async () => {
      configureInputs({
        workspaceId: 'ws-1',
        status: makeStatus({ staged: [], lastCommitSubject: undefined }),
      });
      component.commitAmend.set(true);
      fixture.detectChanges();

      await component.submitCommit(false);
      expect(toastMock.warning).toHaveBeenCalledWith('Bitte einen Commit-Betreff angeben.');
      httpMock.expectNone('/api/workspaces/ws-1/git/client/commit');

      configureInputs({ workspaceId: '', status: makeStatus() });
      await component.runSecurityDiffScan();
      await component.submitCommit(false);
      httpMock.expectNone((req) => req.url.includes('/api/workspaces/'));
    });

    it('handles Ctrl+Enter, Cmd+Shift+Enter, blocked shortcut, and plain Enter on the composer form', async () => {
      configureInputs({ workspaceId: 'ws-1', status: makeStatus() });
      const form = getForm();
      expect(form).not.toBeNull();
      if (!form) return;

      const blockedEv = new KeyboardEvent('keydown', {
        key: 'Enter',
        ctrlKey: true,
        bubbles: true,
        cancelable: true,
      });
      form.dispatchEvent(blockedEv);
      expect(blockedEv.defaultPrevented).toBe(true);
      httpMock.expectNone('/api/workspaces/ws-1/git/client/commit');

      const plainEnterEv = new KeyboardEvent('keydown', {
        key: 'Enter',
        bubbles: true,
        cancelable: true,
      });
      form.dispatchEvent(plainEnterEv);
      expect(plainEnterEv.defaultPrevented).toBe(false);
      httpMock.expectNone('/api/workspaces/ws-1/git/client/commit');

      component.commitSubject.set('feat: ctrl enter');
      fixture.detectChanges();

      const ctrlEnterEv = new KeyboardEvent('keydown', {
        key: 'Enter',
        ctrlKey: true,
        bubbles: true,
        cancelable: true,
      });
      form.dispatchEvent(ctrlEnterEv);
      expect(ctrlEnterEv.defaultPrevented).toBe(true);
      const commitReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/commit');
      expect((commitReq.request.body as { push: boolean }).push).toBe(false);
      commitReq.flush(makeCommitResponse());
      await flushMicrotasks();

      component.commitSubject.set('feat: cmd shift enter');
      fixture.detectChanges();

      const cmdShiftEnterEv = new KeyboardEvent('keydown', {
        key: 'Enter',
        metaKey: true,
        shiftKey: true,
        bubbles: true,
        cancelable: true,
      });
      form.dispatchEvent(cmdShiftEnterEv);
      expect(cmdShiftEnterEv.defaultPrevented).toBe(true);
      const pushReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/commit');
      expect((pushReq.request.body as { push: boolean }).push).toBe(true);
      pushReq.flush(makeCommitResponse({ pushResult: makePushResult() }));
      await flushMicrotasks();
    });
  });
});
