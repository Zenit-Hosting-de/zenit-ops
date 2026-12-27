import { provideHttpClient } from '@angular/common/http';
import {
  HttpTestingController,
  provideHttpClientTesting,
} from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { ZToast } from 'zenit-ui';
import type {
  BrowserAuditFinding,
  BrowserPageAuditReport,
  BrowserStatusInfo,
  Job,
  Workspace,
} from '../../core/models';
import { BrowserAuditTabComponent } from './browser-audit-tab.component';
import { DEFAULT_BROWSER_URL, QUICK_URLS } from './browser.constants';
import type { AuditSeverityFilter } from './browser.constants';

function makeStatus(
  overrides: Partial<BrowserStatusInfo> = {},
): BrowserStatusInfo {
  return {
    available: true,
    binaryPath: '/usr/bin/chromium',
    running: false,
    viewportWidth: 1440,
    viewportHeight: 900,
    consoleCount: 0,
    consoleErrors: 0,
    networkErrors: 0,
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
    defaultProvider: 'claude-code',
    createdAt: '2026-12-27T10:00:00Z',
    hasHarness: true,
    hasClaudeDir: false,
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeFindings(): BrowserAuditFinding[] {
  return [
    {
      id: 'f-info',
      category: 'seo',
      severity: 'info',
      title: 'Meta description missing',
      detail: 'Add a concise meta description.',
      count: 1,
    },
    {
      id: 'f-critical',
      category: 'a11y',
      severity: 'critical',
      title: 'Missing image alt attribute',
      detail: 'Hero image lacks alt text.',
      selector: 'img.hero',
      count: 2,
    },
    {
      id: 'f-warning',
      category: 'a11y',
      severity: 'warning',
      title: 'Unlabeled icon button',
      detail: 'Provide an accessible name.',
      selector: 'button.icon-only',
      count: 1,
    },
  ];
}

function makeAuditReport(
  overrides: Partial<BrowserPageAuditReport> = {},
): BrowserPageAuditReport {
  return {
    url: `${DEFAULT_BROWSER_URL}/cockpit`,
    title: 'Zenit Ops Cockpit',
    lang: 'de',
    hasViewport: true,
    auditedAt: '2026-12-27T11:15:00Z',
    durationMs: 410,
    overallScore: 84,
    a11yScore: 80,
    perfScore: 90,
    hygieneScore: 82,
    grade: 'B',
    metrics: {
      ttfbMs: 35,
      domContentLoadedMs: 140,
      loadTimeMs: 260,
      domNodeCount: 180,
      resourceCount: 10,
      imageCount: 2,
      missingAltImages: 1,
      unlabeledControls: 1,
      duplicateIdCount: 0,
      headingCount: 5,
      h1Count: 1,
      consoleErrors: 0,
      networkErrors: 0,
    },
    findings: makeFindings(),
    summary: 'Three findings detected.',
    ...overrides,
  };
}

function makeJob(overrides: Partial<Job> = {}): Job {
  return {
    id: 'job-audit-fix-1',
    workspaceId: 'ws-1',
    workspacePath: '/repos/zenit-ops',
    provider: 'antigravity',
    agentName: 'frontend-engineer',
    mode: 'write',
    prompt: 'Fix audit findings.',
    status: 'QUEUED',
    createdAt: '2026-12-27T11:30:00Z',
    ...overrides,
  };
}

interface MountOptions {
  workspace?: Workspace | null;
  status?: BrowserStatusInfo | null;
  targetUrl?: string;
  auditUrl?: string;
  auditReport?: BrowserPageAuditReport | null;
  auditError?: string;
  auditSeverityFilter?: AuditSeverityFilter;
  auditFixFocus?: string;
}

describe('BrowserAuditTabComponent', () => {
  let fixture: ComponentFixture<BrowserAuditTabComponent>;
  let component: BrowserAuditTabComponent;
  let httpMock: HttpTestingController;
  let router: Router;
  let toast: ZToast;

  const hostEl = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const findButtonByText = (text: string): HTMLButtonElement | undefined =>
    Array.from(hostEl().querySelectorAll<HTMLButtonElement>('button')).find(
      (btn) => btn.textContent?.includes(text),
    );

  const severityFilterButtons = (): HTMLButtonElement[] =>
    Array.from(
      hostEl().querySelectorAll<HTMLButtonElement>(
        '.br-chip-row[aria-label="Befunde nach Schweregrad filtern"] button',
      ),
    );

  const mount = (options: MountOptions = {}): void => {
    fixture = TestBed.createComponent(BrowserAuditTabComponent);
    component = fixture.componentInstance;

    fixture.componentRef.setInput(
      'workspace',
      options.workspace === undefined ? null : options.workspace,
    );
    fixture.componentRef.setInput(
      'status',
      options.status === undefined ? makeStatus() : options.status,
    );
    fixture.componentRef.setInput(
      'targetUrl',
      options.targetUrl ?? DEFAULT_BROWSER_URL,
    );
    fixture.componentRef.setInput(
      'auditUrl',
      options.auditUrl ?? DEFAULT_BROWSER_URL,
    );
    fixture.componentRef.setInput('auditReport', options.auditReport ?? null);
    fixture.componentRef.setInput('auditError', options.auditError ?? '');
    fixture.componentRef.setInput(
      'auditSeverityFilter',
      options.auditSeverityFilter ?? 'all',
    );
    fixture.componentRef.setInput('auditFixFocus', options.auditFixFocus ?? '');

    fixture.detectChanges();
  };

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [BrowserAuditTabComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
    toast = TestBed.inject(ZToast);

    vi.spyOn(toast, 'success').mockReturnValue(0);
    vi.spyOn(toast, 'error').mockReturnValue(0);
  });

  afterEach(() => {
    httpMock.verify();
    vi.restoreAllMocks();
  });

  describe('empty report state', () => {
    it('renders the empty state and omits grade and findings panels when no report is loaded', () => {
      mount({ auditReport: null, status: makeStatus() });

      const emptyState = hostEl().querySelector('z-empty-state');
      expect(emptyState).not.toBeNull();
      expect(emptyState?.textContent).toContain(
        'Noch kein A11y & Perf Audit ausgeführt',
      );
      expect(hostEl().querySelector('.br-audit-grade[role="img"]')).toBeNull();
      expect(severityFilterButtons()).toHaveLength(0);
    });

    it('disables start buttons when status is null or browser is unavailable', () => {
      mount({ status: null });

      const startButtons = Array.from(
        hostEl().querySelectorAll<HTMLButtonElement>('button'),
      ).filter((btn) =>
        btn.textContent?.includes('A11y & Perf Audit starten'),
      );
      expect(startButtons).toHaveLength(2);
      for (const btn of startButtons) {
        expect(btn.disabled).toBe(true);
      }

      fixture.componentRef.setInput(
        'status',
        makeStatus({ available: false, binaryPath: undefined }),
      );
      fixture.detectChanges();
      for (const btn of startButtons) {
        expect(btn.disabled).toBe(true);
      }

      fixture.componentRef.setInput(
        'status',
        makeStatus({
          available: true,
          running: true,
          currentUrl: `${DEFAULT_BROWSER_URL}/cockpit`,
        }),
      );
      fixture.detectChanges();
      for (const btn of startButtons) {
        expect(btn.disabled).toBe(false);
      }
      expect(findButtonByText('Aktive Seite prüfen')).toBeDefined();
    });

    it('renders the clean-pass empty state when a loaded report has zero findings', () => {
      mount({
        auditReport: makeAuditReport({ findings: [], grade: 'A', overallScore: 98 }),
      });

      const emptyState = hostEl().querySelector('z-empty-state');
      expect(emptyState).not.toBeNull();
      expect(emptyState?.textContent).toContain('Keine Probleme gefunden');
      expect(hostEl().querySelectorAll('article.br-finding-card')).toHaveLength(0);
    });

    it('renders the empty-filter state when no findings match the active severity filter', () => {
      const infoOnly: BrowserAuditFinding = {
        id: 'f-only-info',
        category: 'seo',
        severity: 'info',
        title: 'Optional meta tag',
        detail: 'Consider adding open graph tags.',
      };
      mount({
        auditReport: makeAuditReport({ findings: [infoOnly] }),
        auditSeverityFilter: 'critical',
      });

      const emptyState = hostEl().querySelector('z-empty-state');
      expect(emptyState).not.toBeNull();
      expect(emptyState?.textContent).toContain(
        'Keine Befunde in diesem Filter',
      );
    });
  });

  describe('running audit and error alert', () => {
    it('posts audit request, toggles loading state, emits report lifecycle outputs, and shows toast', async () => {
      const report = makeAuditReport({
        url: 'http://127.0.0.1:3000/dashboard',
        grade: 'A',
        overallScore: 96,
      });
      const emittedErrors: string[] = [];
      const emittedReports: Array<BrowserPageAuditReport | null> = [];
      const emittedFilters: AuditSeverityFilter[] = [];
      const emittedUrls: string[] = [];
      let statusRefreshCount = 0;
      let inspectorRefreshCount = 0;

      mount({
        status: makeStatus({ available: true }),
        auditUrl: '  http://127.0.0.1:3000  ',
        targetUrl: DEFAULT_BROWSER_URL,
      });

      component.auditErrorChange.subscribe((val) => emittedErrors.push(val));
      component.auditReportChange.subscribe((val) => emittedReports.push(val));
      component.auditSeverityFilterChange.subscribe((val) =>
        emittedFilters.push(val),
      );
      component.auditUrlChange.subscribe((val) => emittedUrls.push(val));
      component.refreshStatusQuietRequest.subscribe(() => {
        statusRefreshCount += 1;
      });
      component.refreshInspectorRequest.subscribe(() => {
        inspectorRefreshCount += 1;
      });

      const startBtn = findButtonByText('A11y & Perf Audit starten');
      expect(startBtn).toBeDefined();

      const runPromise = component.runPageAudit();
      fixture.detectChanges();

      expect(component.runningAudit()).toBe(true);
      expect(startBtn?.disabled).toBe(true);
      expect(startBtn?.getAttribute('aria-busy')).toBe('true');

      // Duplicate call while already running must be ignored.
      await component.runPageAudit();

      const req = httpMock.expectOne('/api/browser/audit');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ url: 'http://127.0.0.1:3000' });
      req.flush(report);

      await runPromise;
      fixture.detectChanges();

      expect(component.runningAudit()).toBe(false);
      expect(startBtn?.disabled).toBe(false);
      expect(startBtn?.getAttribute('aria-busy')).toBeNull();
      expect(emittedErrors).toEqual(['']);
      expect(emittedReports).toEqual([report]);
      expect(emittedFilters).toEqual(['all']);
      expect(emittedUrls).toEqual(['http://127.0.0.1:3000/dashboard']);
      expect(statusRefreshCount).toBe(1);
      expect(inspectorRefreshCount).toBe(1);
      expect(toast.success).toHaveBeenCalledWith(
        'A11y & Perf Audit abgeschlossen: Note A (96/100, 3 Befunde).',
      );
    });

    it('falls back to targetUrl when auditUrl is blank and sends empty url for active page audit', async () => {
      mount({
        status: makeStatus({
          available: true,
          running: true,
          currentUrl: `${DEFAULT_BROWSER_URL}/live`,
        }),
        auditUrl: '   ',
        targetUrl: 'http://127.0.0.1:8080',
      });

      const fallbackPromise = component.runPageAudit();
      const fallbackReq = httpMock.expectOne('/api/browser/audit');
      expect(fallbackReq.request.body).toEqual({ url: 'http://127.0.0.1:8080' });
      fallbackReq.flush(makeAuditReport({ url: '' }));
      await fallbackPromise;

      const activeBtn = findButtonByText('Aktive Seite prüfen');
      expect(activeBtn).toBeDefined();
      activeBtn?.click();

      const activeReq = httpMock.expectOne('/api/browser/audit');
      expect(activeReq.request.method).toBe('POST');
      expect(activeReq.request.body).toEqual({ url: '' });
      activeReq.flush(makeAuditReport());

      await Promise.resolve();
      await fixture.whenStable();
      fixture.detectChanges();
      expect(component.runningAudit()).toBe(false);
    });

    it('emits extracted error message and toasts on failed audit request', async () => {
      const emittedErrors: string[] = [];
      mount({ status: makeStatus({ available: true }) });
      component.auditErrorChange.subscribe((val) => emittedErrors.push(val));

      const runPromise = component.runPageAudit();
      const req = httpMock.expectOne('/api/browser/audit');
      req.flush(
        { error: 'Chromium timeout' },
        { status: 500, statusText: 'Internal Server Error' },
      );

      await runPromise;
      fixture.detectChanges();

      expect(component.runningAudit()).toBe(false);
      expect(emittedErrors).toEqual(['', 'Chromium timeout']);
      expect(toast.error).toHaveBeenCalledWith('Chromium timeout');
    });

    it('renders the danger alert with retry action when auditError is present', async () => {
      mount({
        status: makeStatus({ available: true }),
        auditError: 'Chromium timeout',
      });

      const alertEl = hostEl().querySelector<HTMLElement>('z-alert[role="alert"]');
      expect(alertEl).not.toBeNull();
      expect(alertEl?.classList.contains('z-alert--danger')).toBe(true);
      expect(alertEl?.textContent).toContain(
        'Audit konnte nicht abgeschlossen werden',
      );
      expect(alertEl?.textContent).toContain('Chromium timeout');

      const retryBtn = findButtonByText('Erneut prüfen');
      expect(retryBtn).toBeDefined();
      retryBtn?.click();

      const req = httpMock.expectOne('/api/browser/audit');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ url: DEFAULT_BROWSER_URL });
      req.flush(makeAuditReport());

      await Promise.resolve();
      await fixture.whenStable();
      fixture.detectChanges();
      expect(component.runningAudit()).toBe(false);
    });

    it('tracks active quick URL chip via aria-pressed and emits quickUrlSelect', () => {
      const selected: string[] = [];
      mount({ auditUrl: `  ${QUICK_URLS[1]}  ` });
      component.quickUrlSelect.subscribe((url) => selected.push(url));

      const chips = Array.from(
        hostEl().querySelectorAll<HTMLButtonElement>(
          '.br-chip-row[aria-label="Schnellauswahl Audit-URLs"] button',
        ),
      );
      expect(chips).toHaveLength(QUICK_URLS.length);
      expect(chips[0].getAttribute('aria-pressed')).toBe('false');
      expect(chips[1].getAttribute('aria-pressed')).toBe('true');
      expect(chips[1].classList.contains('br-chip--active')).toBe(true);

      chips[0].click();
      expect(selected).toEqual([QUICK_URLS[0]]);
    });
  });

  describe('grade role="img" rendering', () => {
    const cases: ReadonlyArray<{
      grade: string;
      expectedClass: string;
      expectedLabel: string;
    }> = [
      {
        grade: 'A',
        expectedClass: 'br-audit-grade--success',
        expectedLabel: 'Gesamtnote A',
      },
      {
        grade: 'B',
        expectedClass: 'br-audit-grade--info',
        expectedLabel: 'Gesamtnote B',
      },
      {
        grade: 'C',
        expectedClass: 'br-audit-grade--warning',
        expectedLabel: 'Gesamtnote C',
      },
      {
        grade: 'D',
        expectedClass: 'br-audit-grade--danger',
        expectedLabel: 'Gesamtnote D',
      },
      {
        grade: 'F',
        expectedClass: 'br-audit-grade--danger',
        expectedLabel: 'Gesamtnote F',
      },
    ];

    for (const tc of cases) {
      it(`renders grade ${tc.grade} with role="img", aria-label, and tone class ${tc.expectedClass}`, () => {
        mount({
          auditReport: makeAuditReport({ grade: tc.grade }),
        });

        const gradeEl = hostEl().querySelector<HTMLElement>(
          '.br-audit-grade[role="img"]',
        );
        expect(gradeEl).not.toBeNull();
        expect(gradeEl?.getAttribute('role')).toBe('img');
        expect(gradeEl?.getAttribute('aria-label')).toBe(tc.expectedLabel);
        expect(gradeEl?.textContent?.trim()).toBe(tc.grade);
        expect(gradeEl?.classList.contains(tc.expectedClass)).toBe(true);
      });
    }

    it('renders viewport, lang, and summary metadata badges for the loaded report', () => {
      mount({
        auditReport: makeAuditReport({
          hasViewport: false,
          lang: '',
          title: '',
        }),
      });

      const text = hostEl().textContent ?? '';
      expect(text).toContain('Viewport fehlt');
      expect(text).toContain('lang fehlt');
      expect(text).toContain('Unbenannte Seite');
      expect(text).toContain('1 Kritisch');
      expect(text).toContain('1 Warnungen');
      expect(text).toContain('1 Hinweise');
    });
  });

  describe('severity filter chips and finding ordering', () => {
    it('renders counts and aria-pressed state and emits auditSeverityFilterChange on click', () => {
      const emittedFilters: AuditSeverityFilter[] = [];
      mount({
        auditReport: makeAuditReport(),
        auditSeverityFilter: 'all',
      });
      component.auditSeverityFilterChange.subscribe((f) =>
        emittedFilters.push(f),
      );

      const chips = severityFilterButtons();
      expect(chips).toHaveLength(4);
      expect(chips.map((c) => c.textContent?.trim())).toEqual([
        'Alle (3)',
        'Kritisch (1)',
        'Warnung (1)',
        'Info (1)',
      ]);
      expect(chips.map((c) => c.getAttribute('aria-pressed'))).toEqual([
        'true',
        'false',
        'false',
        'false',
      ]);
      expect(chips[0].classList.contains('br-chip--active')).toBe(true);

      chips[1].click();
      chips[2].click();
      chips[3].click();
      chips[0].click();
      expect(emittedFilters).toEqual(['critical', 'warning', 'info', 'all']);

      fixture.componentRef.setInput('auditSeverityFilter', 'warning');
      fixture.detectChanges();

      expect(chips.map((c) => c.getAttribute('aria-pressed'))).toEqual([
        'false',
        'false',
        'true',
        'false',
      ]);
      expect(chips[2].classList.contains('br-chip--active')).toBe(true);

      const cards = Array.from(
        hostEl().querySelectorAll<HTMLElement>('article.br-finding-card'),
      );
      expect(cards).toHaveLength(1);
      expect(cards[0].textContent).toContain('f-warning');
    });

    it('sorts findings by severity (critical, warning, info) and applies severity card classes', () => {
      mount({
        auditReport: makeAuditReport(),
        auditSeverityFilter: 'all',
      });

      const cards = Array.from(
        hostEl().querySelectorAll<HTMLElement>('article.br-finding-card'),
      );
      expect(cards).toHaveLength(3);
      expect(cards[0].textContent).toContain('f-critical');
      expect(cards[0].classList.contains('br-finding-card--critical')).toBe(
        true,
      );
      expect(cards[1].textContent).toContain('f-warning');
      expect(cards[1].classList.contains('br-finding-card--warning')).toBe(
        true,
      );
      expect(cards[2].textContent).toContain('f-info');
      expect(cards[2].classList.contains('br-finding-card--critical')).toBe(
        false,
      );
      expect(cards[2].classList.contains('br-finding-card--warning')).toBe(
        false,
      );
    });
  });

  describe('adopting finding selector output', () => {
    it('emits adoptSelector when clicking the adopt button and omits selector bar when absent', () => {
      const adopted: string[] = [];
      mount({ auditReport: makeAuditReport() });
      component.adoptSelector.subscribe((sel) => adopted.push(sel));

      const cards = Array.from(
        hostEl().querySelectorAll<HTMLElement>('article.br-finding-card'),
      );
      expect(cards).toHaveLength(3);

      // Sorted order: f-critical (img.hero), f-warning (button.icon-only), f-info (no selector)
      expect(cards[0].querySelector('.br-finding-selector code')?.textContent).toBe(
        'img.hero',
      );
      expect(cards[1].querySelector('.br-finding-selector code')?.textContent).toBe(
        'button.icon-only',
      );
      expect(cards[2].querySelector('.br-finding-selector')).toBeNull();

      const adoptButtons = Array.from(
        hostEl().querySelectorAll<HTMLButtonElement>('button'),
      ).filter((btn) => btn.textContent?.includes('Im Live-Browser nutzen'));
      expect(adoptButtons).toHaveLength(2);

      adoptButtons[0].click();
      adoptButtons[1].click();
      expect(adopted).toEqual(['img.hero', 'button.icon-only']);
    });
  });

  describe('AI audit fix trigger', () => {
    it('disables AI fix without workspace and posts report payload before navigating when workspace is set', async () => {
      const report = makeAuditReport();
      mount({ workspace: null, auditReport: report });

      const disabledBtn = findButtonByText('Audit-Probleme mit KI beheben');
      expect(disabledBtn?.disabled).toBe(true);
      await component.fixAuditWithAI();
      httpMock.expectNone('/api/workspaces/ws-1/browser/audit-fix');

      const navSpy = vi.spyOn(router, 'navigate').mockResolvedValue(true);
      let refreshWorkspacesCount = 0;
      component.refreshWorkspacesRequest.subscribe(() => {
        refreshWorkspacesCount += 1;
      });

      const ws = makeWorkspace({ id: 'ws-1' });
      fixture.componentRef.setInput('workspace', ws);
      fixture.componentRef.setInput(
        'auditFixFocus',
        '  Fix critical A11y issues first  ',
      );
      fixture.detectChanges();

      const fixPromise = component.fixAuditWithAI();
      const req = httpMock.expectOne('/api/workspaces/ws-1/browser/audit-fix');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        report,
        focus: 'Fix critical A11y issues first',
      });
      req.flush({ job: makeJob(), runtime: ws.runtime });

      await fixPromise;
      fixture.detectChanges();

      expect(component.fixingAuditWithAI()).toBe(false);
      expect(refreshWorkspacesCount).toBe(1);
      expect(toast.success).toHaveBeenCalledTimes(1);
      expect(navSpy).toHaveBeenCalledWith(['/mission-control']);
    });
  });
});
