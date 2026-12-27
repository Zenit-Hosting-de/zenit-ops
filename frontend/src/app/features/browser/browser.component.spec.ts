import { provideHttpClient } from '@angular/common/http';
import {
  HttpTestingController,
  provideHttpClientTesting,
} from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { Router, provideRouter } from '@angular/router';
import { ZToast } from 'zenit-ui';
import type {
  DeepBrowserNetworkError,
  DeepBrowserTestRunResult,
} from '../../core/devops-deep-api.service';
import type {
  BrowserConsoleEntry,
  BrowserDOMSnapshot,
  BrowserPageAuditReport,
  BrowserStatusInfo,
  BrowserTestScenario,
  Job,
  ProviderStatus,
  Workspace,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { BrowserAuditTabComponent } from './browser-audit-tab.component';
import { BrowserComponent } from './browser.component';
import { DEFAULT_BROWSER_URL } from './browser.constants';

const PRESETS_URL = `/api/browser/presets?baseUrl=${encodeURIComponent(DEFAULT_BROWSER_URL)}`;

function makeStatus(overrides: Partial<BrowserStatusInfo> = {}): BrowserStatusInfo {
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

function makeScenario(
  overrides: Partial<BrowserTestScenario> = {},
): BrowserTestScenario {
  return {
    id: 'sc-1',
    name: 'Cockpit Smoke',
    description: 'Verifies main dashboard rendering.',
    baseUrl: DEFAULT_BROWSER_URL,
    viewportWidth: 1440,
    viewportHeight: 900,
    steps: [
      { action: 'navigate', target: '/' },
      { action: 'assert_no_console_errors' },
    ],
    ...overrides,
  };
}

function makeTestRun(
  overrides: Partial<DeepBrowserTestRunResult> = {},
): DeepBrowserTestRunResult {
  return {
    id: 'run-1',
    workspaceId: 'ws-1',
    scenarioName: 'Cockpit Smoke',
    baseUrl: DEFAULT_BROWSER_URL,
    passed: true,
    totalSteps: 2,
    passedSteps: 2,
    failedSteps: 0,
    durationSec: 1.4,
    steps: [
      {
        index: 0,
        action: 'navigate',
        target: '/',
        passed: true,
        message: 'Loaded',
        durationMs: 320,
      },
    ],
    consoleErrors: [],
    networkErrors: [],
    createdAt: '2026-12-27T11:00:00Z',
    ...overrides,
  };
}

function makeDomSnapshot(
  overrides: Partial<BrowserDOMSnapshot> = {},
): BrowserDOMSnapshot {
  return {
    url: `${DEFAULT_BROWSER_URL}/cockpit`,
    title: 'Zenit Ops Cockpit',
    headings: ['Cockpit'],
    elements: [
      { tag: 'button', text: 'Refresh', selector: 'button.refresh' },
    ],
    textPreview: 'Zenit Ops Cockpit',
    elementCount: 1,
    ...overrides,
  };
}

function makeAuditReport(
  overrides: Partial<BrowserPageAuditReport> = {},
): BrowserPageAuditReport {
  return {
    url: `${DEFAULT_BROWSER_URL}/cockpit`,
    title: 'Zenit Ops',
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
    findings: [
      {
        id: 'f-info',
        category: 'seo',
        severity: 'info',
        title: 'Meta description missing',
        detail: 'Add a concise description.',
        count: 1,
      },
      {
        id: 'f-critical',
        category: 'a11y',
        severity: 'critical',
        title: 'Missing image alt attribute',
        detail: 'Hero image lacks alt text.',
        selector: 'img.hero',
        count: 1,
      },
      {
        id: 'f-warning',
        category: 'a11y',
        severity: 'warning',
        title: 'Unlabeled icon button',
        detail: 'Provide aria-label.',
        selector: 'button.icon-only',
        count: 1,
      },
    ],
    summary: 'Three findings detected.',
    ...overrides,
  };
}

function makeProvider(overrides: Partial<ProviderStatus> = {}): ProviderStatus {
  return {
    id: 'antigravity',
    name: 'Antigravity',
    binary: 'agy',
    found: true,
    flags: [],
    models: [
      { id: 'gemini-4-hydrogen', label: 'Gemini 4 Hydrogen' },
      { id: 'gemini-4-neon', label: 'Gemini 4 Neon' },
    ],
    ...overrides,
  };
}

function makeJob(overrides: Partial<Job> = {}): Job {
  return {
    id: 'job-qa-1',
    workspaceId: 'ws-1',
    workspacePath: '/repos/zenit-ops',
    provider: 'antigravity',
    agentName: 'qa-browser',
    mode: 'write',
    prompt: 'Run live QA checks.',
    status: 'QUEUED',
    createdAt: '2026-12-27T11:30:00Z',
    ...overrides,
  };
}

interface MountOptions {
  status?: BrowserStatusInfo;
  presets?: BrowserTestScenario[];
  workspace?: Workspace | null;
  runs?: DeepBrowserTestRunResult[];
  savedScenarios?: BrowserTestScenario[];
  domSnapshot?: BrowserDOMSnapshot;
  consoleLogs?: BrowserConsoleEntry[];
  networkErrors?: DeepBrowserNetworkError[];
  providers?: ProviderStatus[];
}

describe('BrowserComponent', () => {
  let fixture: ComponentFixture<BrowserComponent>;
  let component: BrowserComponent;
  let httpMock: HttpTestingController;
  let state: WorkstationStateService;
  let router: Router;
  let toast: ZToast;

  const hostEl = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const mount = async (options: MountOptions = {}): Promise<void> => {
    const status = options.status ?? makeStatus();
    if (options.providers) {
      state.providers.set(options.providers);
    }
    if (options.workspace) {
      state.workspaces.set([options.workspace]);
      state.selectedWorkspaceId.set(options.workspace.id);
    } else {
      state.workspaces.set([]);
      state.selectedWorkspaceId.set('');
    }

    fixture = TestBed.createComponent(BrowserComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();

    const statusReq = httpMock.expectOne('/api/browser/status');
    expect(statusReq.request.method).toBe('GET');
    statusReq.flush(status);

    const presetsReq = httpMock.expectOne(PRESETS_URL);
    expect(presetsReq.request.method).toBe('GET');
    presetsReq.flush({ scenarios: options.presets ?? [] });

    if (options.workspace) {
      const wsEncoded = encodeURIComponent(options.workspace.id);
      const runsReq = httpMock.expectOne(
        `/api/workspaces/${wsEncoded}/browser/tests?limit=20`,
      );
      expect(runsReq.request.method).toBe('GET');
      runsReq.flush({ runs: options.runs ?? [] });

      const scenariosReq = httpMock.expectOne(
        `/api/workspaces/${wsEncoded}/browser/scenarios`,
      );
      expect(scenariosReq.request.method).toBe('GET');
      scenariosReq.flush({ scenarios: options.savedScenarios ?? [] });
    }

    if (status.running) {
      await Promise.resolve();
      const domReq = httpMock.expectOne('/api/browser/dom?maxChars=4000');
      expect(domReq.request.method).toBe('GET');
      domReq.flush(options.domSnapshot ?? makeDomSnapshot());

      const logsReq = httpMock.expectOne('/api/browser/logs');
      expect(logsReq.request.method).toBe('GET');
      logsReq.flush({
        console: options.consoleLogs ?? [],
        networkErrors: options.networkErrors ?? [],
      });
    }

    await fixture.whenStable();
    fixture.detectChanges();
  };

  beforeEach(async () => {
    localStorage.clear();
    await TestBed.configureTestingModule({
      imports: [BrowserComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    state = TestBed.inject(WorkstationStateService);
    router = TestBed.inject(Router);
    toast = TestBed.inject(ZToast);

    vi.spyOn(toast, 'success').mockReturnValue(0);
    vi.spyOn(toast, 'info').mockReturnValue(0);
    vi.spyOn(toast, 'warning').mockReturnValue(0);
    vi.spyOn(toast, 'error').mockReturnValue(0);
  });

  afterEach(() => {
    httpMock.verify();
    localStorage.clear();
    vi.restoreAllMocks();
  });

  describe('creation and initial hydration', () => {
    it('creates with live tab active and renders initial browser status badges', async () => {
      await mount({ status: makeStatus() });

      expect(component).toBeTruthy();
      expect(component.activeTab()).toBe('live');
      expect(hostEl().querySelector('app-browser-live-tab')).not.toBeNull();
      expect(hostEl().querySelector('app-browser-e2e-tab')).toBeNull();

      const statusBarText =
        hostEl().querySelector('.br-status-bar')?.textContent ?? '';
      expect(statusBarText).toContain('Browser erkannt');
      expect(statusBarText).toContain('Session inaktiv');
      expect(statusBarText).toContain('Console-Fehler: 0');
      expect(statusBarText).toContain('Netzwerk-Fehler: 0');
    });

    it('hydrates URLs, screenshot, DOM snapshot, and logs when browser is running', async () => {
      const consoleEntry: BrowserConsoleEntry = {
        level: 'error',
        text: 'Uncaught ReferenceError',
        timestamp: '2026-12-27T11:05:00Z',
      };
      const netErr: DeepBrowserNetworkError = {
        url: `${DEFAULT_BROWSER_URL}/api/boom`,
        method: 'GET',
        status: 500,
        timestamp: '2026-12-27T11:05:01Z',
      };
      const activeUrl = `${DEFAULT_BROWSER_URL}/cockpit`;
      const shot = 'data:image/png;base64,ZmFrZQ==';

      await mount({
        status: makeStatus({
          running: true,
          currentUrl: activeUrl,
          lastScreenshot: shot,
          viewportWidth: 1280,
          viewportHeight: 720,
        }),
        domSnapshot: makeDomSnapshot({ url: activeUrl }),
        consoleLogs: [consoleEntry],
        networkErrors: [netErr],
      });

      expect(component.targetUrl()).toBe(activeUrl);
      expect(component.auditUrl()).toBe(activeUrl);
      expect(component.screenshotUrl()).toBe(shot);
      expect(component.dom()?.title).toBe('Zenit Ops Cockpit');
      expect(component.consoleErrorCount()).toBe(1);
      expect(component.networkErrorCount()).toBe(1);
      expect(hostEl().textContent).toContain('Session aktiv');
      expect(hostEl().textContent).toContain('1280×720');
    });

    it('shows missing-browser warning when no Chromium binary is available', async () => {
      await mount({
        status: makeStatus({ available: false, binaryPath: undefined }),
      });

      const text = hostEl().textContent ?? '';
      expect(text).toContain('Kein Browser erkannt');
      expect(text).toContain('Kein Chromium-, Chrome- oder Edge-Browser gefunden');
    });

    it('records and displays statusError when initial status fetch fails', async () => {
      fixture = TestBed.createComponent(BrowserComponent);
      component = fixture.componentInstance;
      fixture.detectChanges();

      const statusReq = httpMock.expectOne('/api/browser/status');
      statusReq.flush(
        { error: 'CDP daemon offline' },
        { status: 503, statusText: 'Service Unavailable' },
      );

      const presetsReq = httpMock.expectOne(PRESETS_URL);
      presetsReq.flush({ scenarios: [] });

      await fixture.whenStable();
      fixture.detectChanges();

      expect(component.statusError()).toBe('CDP daemon offline');
      expect(component.loadingStatus()).toBe(false);
      expect(hostEl().textContent).toContain('Browser-Backend nicht erreichbar');
      expect(hostEl().textContent).toContain('CDP daemon offline');
    });

    it('clears live state and refreshes status when closing the session', async () => {
      await mount({ status: makeStatus({ running: true }) });
      component.screenshotUrl.set('data:image/png;base64,abc=');
      component.evalResultText.set('"Zenit Ops"');

      const closePromise = component.closeSession();
      const closeReq = httpMock.expectOne('/api/browser/close');
      expect(closeReq.request.method).toBe('POST');
      expect(closeReq.request.body).toEqual({});
      closeReq.flush({ closed: true });

      await Promise.resolve();
      const refreshReq = httpMock.expectOne('/api/browser/status');
      expect(refreshReq.request.method).toBe('GET');
      refreshReq.flush(makeStatus({ running: false }));

      await closePromise;
      fixture.detectChanges();

      expect(component.screenshotUrl()).toBe('');
      expect(component.dom()).toBeNull();
      expect(component.consoleLogs()).toEqual([]);
      expect(component.networkErrors()).toEqual([]);
      expect(component.evalResultText()).toBe('');
      expect(toast.success).toHaveBeenCalledWith('Browser-Session beendet.');
    });

    it('applies antigravity QA defaults once when providers are populated', async () => {
      await mount({ providers: [makeProvider()] });

      expect(component.qaProvider()).toBe('antigravity');
      expect(component.qaModel()).toBe('gemini-4-neon');
      expect(component.qaEffort()).toBe('high');

      state.providers.set([
        makeProvider({
          models: [{ id: 'gemini-4-hydrogen', label: 'Gemini 4 Hydrogen' }],
        }),
      ]);
      fixture.detectChanges();

      expect(component.qaModel()).toBe('gemini-4-neon');
    });

    it('falls back to the first available antigravity model when gemini-4-neon is absent', async () => {
      await mount({
        providers: [
          makeProvider({
            models: [{ id: 'gemini-4-hydrogen', label: 'Gemini 4 Hydrogen' }],
          }),
        ],
      });

      expect(component.qaProvider()).toBe('antigravity');
      expect(component.qaModel()).toBe('gemini-4-hydrogen');
      expect(component.qaEffort()).toBe('high');
    });
  });

  describe('tab switching', () => {
    it('switches across all four main tabs via segment controls', async () => {
      await mount({ presets: [makeScenario()] });

      const buttons = Array.from(
        hostEl().querySelectorAll('.br-tab-row z-segment button'),
      ) as HTMLButtonElement[];
      expect(buttons).toHaveLength(4);
      expect(buttons[0].getAttribute('aria-pressed')).toBe('true');

      buttons[1].click();
      fixture.detectChanges();
      expect(component.activeTab()).toBe('tests');
      expect(hostEl().querySelector('app-browser-e2e-tab')).not.toBeNull();
      expect(hostEl().querySelector('app-browser-live-tab')).toBeNull();

      buttons[2].click();
      fixture.detectChanges();
      expect(component.activeTab()).toBe('audit');
      expect(hostEl().querySelector('app-browser-audit-tab')).not.toBeNull();

      buttons[3].click();
      fixture.detectChanges();
      expect(component.activeTab()).toBe('qa-agent');
      expect(hostEl().querySelector('app-browser-qa-agent-tab')).not.toBeNull();

      buttons[0].click();
      fixture.detectChanges();
      expect(component.activeTab()).toBe('live');
      expect(hostEl().querySelector('app-browser-live-tab')).not.toBeNull();
    });

    it('ignores unsupported tab identifiers', async () => {
      await mount();
      component.onMainTabChange('invalid-tab');
      expect(component.activeTab()).toBe('live');
    });

    it('loads presets on entering tests tab only when presets are currently empty', async () => {
      await mount({ presets: [] });

      component.onMainTabChange('tests');
      expect(component.activeTab()).toBe('tests');
      const reloadReq = httpMock.expectOne(PRESETS_URL);
      reloadReq.flush({ scenarios: [makeScenario()] });

      await fixture.whenStable();
      fixture.detectChanges();

      expect(component.presets()).toHaveLength(1);

      component.onMainTabChange('live');
      component.onMainTabChange('tests');
      httpMock.expectNone(PRESETS_URL);
    });

    it('synchronizes target, scenario, audit, and QA URLs via selectQuickUrl', async () => {
      await mount();
      const nextUrl = 'http://127.0.0.1:3333';

      component.selectQuickUrl(nextUrl);

      expect(component.targetUrl()).toBe(nextUrl);
      expect(component.scenarioBaseUrl()).toBe(nextUrl);
      expect(component.auditUrl()).toBe(nextUrl);
      expect(component.qaUrl()).toBe(nextUrl);
    });
  });

  describe('scenario and audit computed signals', () => {
    it('falls back to status error counts when live log arrays are empty', async () => {
      await mount({
        status: makeStatus({
          running: false,
          consoleErrors: 3,
          networkErrors: 2,
        }),
      });

      expect(component.consoleErrorCount()).toBe(3);
      expect(component.networkErrorCount()).toBe(2);

      component.consoleLogs.set([
        { level: 'warn', text: 'Minor warning', timestamp: '2026-12-27T11:00:00Z' },
        { level: 'error', text: 'TypeError', timestamp: '2026-12-27T11:00:01Z' },
        { level: 'exception', text: 'Unhandled', timestamp: '2026-12-27T11:00:02Z' },
      ]);
      component.networkErrors.set([
        {
          url: `${DEFAULT_BROWSER_URL}/api/missing`,
          status: 404,
          timestamp: '2026-12-27T11:00:03Z',
        },
      ]);

      expect(component.consoleErrorCount()).toBe(2);
      expect(component.networkErrorCount()).toBe(1);
    });

    it('loads workspace runs and scenarios, clears stale activeScenarioId, and resets when workspace clears', async () => {
      const ws = makeWorkspace({ id: 'ws-1' });
      const keepScenario = makeScenario({ id: 'sc-keep', name: 'Keep Me' });
      const run = makeTestRun({ id: 'run-initial' });

      await mount({
        workspace: ws,
        runs: [run],
        savedScenarios: [keepScenario],
      });

      expect(component.testRuns()).toEqual([run]);
      expect(component.savedScenarios()).toEqual([keepScenario]);

      component.activeScenarioId.set('sc-deleted');
      const refreshPromise = component.refreshSavedScenarios();
      const refreshReq = httpMock.expectOne(
        '/api/workspaces/ws-1/browser/scenarios',
      );
      refreshReq.flush({ scenarios: [keepScenario] });
      await refreshPromise;

      expect(component.activeScenarioId()).toBe('');

      state.workspaces.set([]);
      state.selectedWorkspaceId.set('');
      fixture.detectChanges();

      expect(component.testRuns()).toEqual([]);
      expect(component.savedScenarios()).toEqual([]);
      expect(component.qaLayerId()).toBe('');
    });

    it('prepends and deduplicates recorded runs and prepares QA context from a failed run', async () => {
      await mount();
      const firstRun = makeTestRun({ id: 'run-a', scenarioName: 'Old Run' });
      const secondRun = makeTestRun({ id: 'run-b', scenarioName: 'New Run' });
      const updatedFirst = makeTestRun({
        id: 'run-a',
        scenarioName: 'Retried Run',
        passed: false,
        failedSteps: 1,
        steps: [
          {
            index: 0,
            action: 'assert_no_console_errors',
            passed: false,
            message: 'Found 1 console error',
            durationMs: 120,
          },
        ],
        consoleErrors: [
          {
            level: 'error',
            text: 'Null pointer',
            timestamp: '2026-12-27T11:20:00Z',
          },
        ],
      });

      component.onTestRunRecorded(firstRun);
      component.onTestRunRecorded(secondRun);
      component.onTestRunRecorded(updatedFirst);

      expect(component.testRuns().map((r) => r.id)).toEqual(['run-a', 'run-b']);
      expect(component.testRuns()[0].scenarioName).toBe('Retried Run');

      component.prepareQaAgentFromFailedRun(updatedFirst);

      expect(component.activeTab()).toBe('qa-agent');
      expect(component.qaUrl()).toBe(DEFAULT_BROWSER_URL);
      expect(component.qaRunSmokeFirst()).toBe(false);
      expect(component.qaFocus()).toContain('Retried Run');
      expect(component.qaFocus()).toContain('Found 1 console error');
      expect(toast.info).toHaveBeenCalledWith(
        'Fehlerkontext in den QA-Test-Agent übernommen.',
      );
    });

    it('computes audit finding counts and filtered/sorted findings, and adopts selectors into live tab', async () => {
      await mount();
      const report = makeAuditReport();
      component.auditReport.set(report);
      component.onMainTabChange('audit');
      fixture.detectChanges();

      const auditDebug = fixture.debugElement.query(
        By.directive(BrowserAuditTabComponent),
      );
      expect(auditDebug).not.toBeNull();
      const auditTab: BrowserAuditTabComponent = auditDebug.componentInstance;

      expect(auditTab.auditFindingCounts()).toEqual({
        critical: 1,
        warning: 1,
        info: 1,
      });
      expect(auditTab.filteredAuditFindings().map((f) => f.id)).toEqual([
        'f-critical',
        'f-warning',
        'f-info',
      ]);

      component.auditSeverityFilter.set('warning');
      fixture.detectChanges();
      expect(auditTab.filteredAuditFindings().map((f) => f.id)).toEqual([
        'f-warning',
      ]);

      component.onAdoptFindingSelector('button.icon-only');
      fixture.detectChanges();

      expect(component.actionSelector()).toBe('button.icon-only');
      expect(component.activeTab()).toBe('live');
      expect(toast.info).toHaveBeenCalledWith(
        'Selektor in den Live-Browser übernommen: button.icon-only',
      );
    });

    it('launches autonomous QA agent, records smoke run, and navigates to mission control', async () => {
      const ws = makeWorkspace({ id: 'ws-1' });
      const navSpy = vi.spyOn(router, 'navigate').mockResolvedValue(true);
      const smokeRun = makeTestRun({ id: 'smoke-99', workspaceId: 'ws-1' });

      await mount({ workspace: ws });
      component.qaUrl.set('http://127.0.0.1:4200');
      component.qaFocus.set('Check auth flow');
      component.qaRunSmokeFirst.set(true);

      const launchPromise = component.launchQaAgent();
      const req = httpMock.expectOne('/api/workspaces/ws-1/browser/qa-agent');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toMatchObject({
        url: 'http://127.0.0.1:4200',
        focus: 'Check auth flow',
        runSmokeFirst: true,
      });
      req.flush({
        job: makeJob(),
        smokeRun,
        runtime: ws.runtime,
      });

      await launchPromise;

      expect(component.testRuns().map((r) => r.id)).toEqual(['smoke-99']);
      expect(component.launchingQa()).toBe(false);
      expect(toast.success).toHaveBeenCalledTimes(1);
      expect(navSpy).toHaveBeenCalledWith(['/mission-control']);
    });
  });

  describe('empty states', () => {
    it('renders live preview and DevTools empty states for DOM, console, and network', async () => {
      await mount({ status: makeStatus({ running: false }) });

      expect(hostEl().textContent).toContain('Noch keine Live-Vorschau');
      expect(hostEl().textContent).toContain('Keine interaktiven Elemente');

      const devToolsButtons = Array.from(
        hostEl().querySelectorAll('app-browser-live-tab z-segment button'),
      ) as HTMLButtonElement[];
      expect(devToolsButtons).toHaveLength(3);

      devToolsButtons[1].click();
      fixture.detectChanges();
      expect(hostEl().textContent).toContain('Keine Console-Meldungen');

      devToolsButtons[2].click();
      fixture.detectChanges();
      expect(hostEl().textContent).toContain('Keine Netzwerk-Fehler (4xx/5xx)');
    });

    it('renders E2E empty states without a workspace and with an empty workspace', async () => {
      await mount({ workspace: null, presets: [] });
      component.onMainTabChange('tests');
      const presetReloadReq = httpMock.expectOne(PRESETS_URL);
      presetReloadReq.flush({ scenarios: [] });
      await fixture.whenStable();
      fixture.detectChanges();

      const noWsText = hostEl().textContent ?? '';
      expect(noWsText).toContain(
        'Projekt auswählen, um E2E-Tests auszuführen und zu speichern',
      );
      expect(noWsText).toContain('Keine Test-Vorlagen geladen');
      expect(noWsText).toContain('Noch keine Browser-Testläufe');

      state.workspaces.set([makeWorkspace({ id: 'ws-empty' })]);
      state.selectedWorkspaceId.set('ws-empty');
      fixture.detectChanges();

      httpMock
        .expectOne('/api/workspaces/ws-empty/browser/tests?limit=20')
        .flush({ runs: [] });
      httpMock
        .expectOne('/api/workspaces/ws-empty/browser/scenarios')
        .flush({ scenarios: [] });
      await fixture.whenStable();
      fixture.detectChanges();

      expect(hostEl().textContent).toContain(
        'Noch keine gespeicherten E2E-Szenarien',
      );
    });

    it('renders audit empty state when no audit report is loaded', async () => {
      await mount();
      component.onMainTabChange('audit');
      fixture.detectChanges();

      expect(hostEl().textContent).toContain(
        'Noch kein A11y & Perf Audit ausgeführt',
      );
    });

    it('renders QA agent empty state when no workspace is selected', async () => {
      await mount({ workspace: null });
      component.onMainTabChange('qa-agent');
      fixture.detectChanges();

      expect(hostEl().textContent).toContain('Kein Projekt ausgewählt');
    });
  });
});
