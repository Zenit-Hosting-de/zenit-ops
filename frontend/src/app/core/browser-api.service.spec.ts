import { HttpErrorResponse, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { BrowserApiService } from './browser-api.service';
import type {
  BrowserConsoleEntry,
  BrowserDOMSnapshot,
  BrowserNavigateResult,
  BrowserNetworkError,
  BrowserPageAuditReport,
  BrowserStatusInfo,
  BrowserTestRunResult,
  BrowserTestScenario,
} from './browser.models';
import type { Job, WorkspaceRuntimeState } from './models';

const sampleScenario: BrowserTestScenario = {
  id: 'zenit-smoke-cockpit',
  name: 'Cockpit Smoke',
  description: 'Checks cockpit render and zero console errors.',
  baseUrl: 'http://127.0.0.1:4200',
  viewportWidth: 1280,
  viewportHeight: 800,
  steps: [
    { action: 'navigate', target: '/cockpit', timeoutMs: 5000 },
    { action: 'assert_selector', target: 'main' },
    { action: 'assert_no_console_errors' },
    { action: 'assert_no_network_errors' },
  ],
};

const sampleRunResult: BrowserTestRunResult = {
  id: 'run-1',
  workspaceId: 'ws/alpha team',
  scenarioName: 'Cockpit Smoke',
  baseUrl: 'http://127.0.0.1:4200',
  passed: true,
  totalSteps: 4,
  passedSteps: 4,
  failedSteps: 0,
  durationSec: 1.8,
  steps: [
    {
      index: 0,
      action: 'navigate',
      target: '/cockpit',
      passed: true,
      message: 'Navigated successfully',
      durationMs: 420,
    },
  ],
  consoleErrors: [],
  networkErrors: [],
  finalScreenshot: 'data:image/png;base64,ZmFrZQ==',
  createdAt: '2026-12-27T12:00:00Z',
};

const sampleAuditReport: BrowserPageAuditReport = {
  url: 'http://127.0.0.1:4200/cockpit',
  title: 'Zenit Ops',
  lang: 'de',
  hasViewport: true,
  auditedAt: '2026-12-27T12:05:00Z',
  durationMs: 650,
  overallScore: 92,
  a11yScore: 90,
  perfScore: 95,
  hygieneScore: 91,
  grade: 'A',
  metrics: {
    ttfbMs: 40,
    domContentLoadedMs: 180,
    loadTimeMs: 310,
    domNodeCount: 240,
    resourceCount: 12,
    imageCount: 2,
    missingAltImages: 0,
    unlabeledControls: 1,
    duplicateIdCount: 0,
    headingCount: 6,
    h1Count: 1,
    consoleErrors: 0,
    networkErrors: 0,
  },
  findings: [
    {
      id: 'finding-1',
      category: 'a11y',
      severity: 'warning',
      title: 'Unlabeled control',
      detail: 'One icon button is missing an aria-label.',
      selector: 'button.refresh',
      count: 1,
    },
  ],
  summary: 'Page is healthy with one minor accessibility warning.',
};

const sampleJob: Job = {
  id: 'job-42',
  workspaceId: 'ws/alpha team',
  workspacePath: '/repos/zenit-ops',
  provider: 'codex',
  model: 'default',
  effort: 'medium',
  agentName: 'qa-browser-tester',
  mode: 'write',
  prompt: 'Run browser QA checks.',
  status: 'QUEUED',
  createdAt: '2026-12-27T12:10:00Z',
};

const sampleRuntime: WorkspaceRuntimeState = {
  workspaceId: 'ws/alpha team',
  status: 'RUNNING',
  activeJob: sampleJob,
  queue: [],
};

describe('BrowserApiService', () => {
  let service: BrowserApiService;
  let httpMock: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(BrowserApiService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
  });

  describe('session and inspection endpoints', () => {
    it('fetches browser status via GET /api/browser/status', async () => {
      const mockStatus: BrowserStatusInfo = {
        available: true,
        binaryPath: '/usr/bin/chromium',
        running: true,
        currentUrl: 'http://127.0.0.1:4200/cockpit',
        title: 'Zenit Ops',
        viewportWidth: 1280,
        viewportHeight: 800,
        consoleCount: 3,
        consoleErrors: 0,
        networkErrors: 0,
      };

      const promise = service.getBrowserStatus();
      const req = httpMock.expectOne('/api/browser/status');
      expect(req.request.method).toBe('GET');
      req.flush(mockStatus);

      await expect(promise).resolves.toEqual(mockStatus);
    });

    it('navigates with minimal and full viewport payloads via POST /api/browser/navigate', async () => {
      const minimalResult: BrowserNavigateResult = {
        url: 'http://127.0.0.1:4200',
        title: 'Home',
        status: 200,
        consoleErrors: 0,
        networkErrors: 0,
        durationMs: 250,
      };

      const minimalPromise = service.browserNavigate({ url: 'http://127.0.0.1:4200' });
      const minimalReq = httpMock.expectOne('/api/browser/navigate');
      expect(minimalReq.request.method).toBe('POST');
      expect(minimalReq.request.body).toEqual({ url: 'http://127.0.0.1:4200' });
      minimalReq.flush(minimalResult);
      await expect(minimalPromise).resolves.toEqual(minimalResult);

      const fullPayload = {
        url: 'http://127.0.0.1:4200/browser',
        viewportWidth: 1440,
        viewportHeight: 900,
      };
      const fullResult: BrowserNavigateResult = {
        ...minimalResult,
        url: fullPayload.url,
        title: 'Browser QA',
        screenshot: 'data:image/png;base64,c2hvdA==',
      };

      const fullPromise = service.browserNavigate(fullPayload);
      const fullReq = httpMock.expectOne('/api/browser/navigate');
      expect(fullReq.request.method).toBe('POST');
      expect(fullReq.request.body).toEqual(fullPayload);
      fullReq.flush(fullResult);
      await expect(fullPromise).resolves.toEqual(fullResult);
    });

    it('captures screenshots with default fullPage=false and explicit fullPage=true', async () => {
      const defaultResponse = { dataUrl: 'data:image/png;base64,ZGVm' };
      const defaultPromise = service.browserScreenshot();
      const defaultReq = httpMock.expectOne('/api/browser/screenshot');
      expect(defaultReq.request.method).toBe('POST');
      expect(defaultReq.request.body).toEqual({ fullPage: false });
      defaultReq.flush(defaultResponse);
      await expect(defaultPromise).resolves.toEqual(defaultResponse);

      const fullResponse = {
        dataUrl: 'data:image/png;base64,ZnVsbA==',
        savedPath: '/tmp/shot.png',
      };
      const fullPromise = service.browserScreenshot(true);
      const fullReq = httpMock.expectOne('/api/browser/screenshot');
      expect(fullReq.request.method).toBe('POST');
      expect(fullReq.request.body).toEqual({ fullPage: true });
      fullReq.flush(fullResponse);
      await expect(fullPromise).resolves.toEqual(fullResponse);
    });

    it('reads DOM snapshot with default and custom maxChars query params', async () => {
      const snapshot: BrowserDOMSnapshot = {
        url: 'http://127.0.0.1:4200/cockpit',
        title: 'Zenit Ops',
        headings: ['Cockpit'],
        elements: [{ tag: 'button', selector: 'button.primary', text: 'Run' }],
        textPreview: 'Cockpit overview',
        elementCount: 1,
      };

      const defaultPromise = service.browserDOM();
      const defaultReq = httpMock.expectOne('/api/browser/dom?maxChars=4000');
      expect(defaultReq.request.method).toBe('GET');
      defaultReq.flush(snapshot);
      await expect(defaultPromise).resolves.toEqual(snapshot);

      const customPromise = service.browserDOM(12500);
      const customReq = httpMock.expectOne('/api/browser/dom?maxChars=12500');
      expect(customReq.request.method).toBe('GET');
      customReq.flush(snapshot);
      await expect(customPromise).resolves.toEqual(snapshot);
    });

    it('clicks an element via POST /api/browser/click', async () => {
      const response = { clicked: '[data-testid="run-btn"]', screenshot: 'data:image/png;base64,Y2xr' };

      const promise = service.browserClick('[data-testid="run-btn"]');
      const req = httpMock.expectOne('/api/browser/click');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ selector: '[data-testid="run-btn"]' });
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('types into an element with default clear=true and explicit clear=false', async () => {
      const defaultResponse = { typed: true };
      const defaultPromise = service.browserType('input.search', 'zenit');
      const defaultReq = httpMock.expectOne('/api/browser/type');
      expect(defaultReq.request.method).toBe('POST');
      expect(defaultReq.request.body).toEqual({
        selector: 'input.search',
        text: 'zenit',
        clear: true,
      });
      defaultReq.flush(defaultResponse);
      await expect(defaultPromise).resolves.toEqual(defaultResponse);

      const appendResponse = { typed: true, screenshot: 'data:image/png;base64,dHlw' };
      const appendPromise = service.browserType('input.search', ' ops', false);
      const appendReq = httpMock.expectOne('/api/browser/type');
      expect(appendReq.request.method).toBe('POST');
      expect(appendReq.request.body).toEqual({
        selector: 'input.search',
        text: ' ops',
        clear: false,
      });
      appendReq.flush(appendResponse);
      await expect(appendPromise).resolves.toEqual(appendResponse);
    });

    it('evaluates JavaScript expressions via POST /api/browser/eval', async () => {
      const response = { result: { title: 'Zenit Ops', ready: true } };

      const promise = service.browserEval('({ title: document.title, ready: true })');
      const req = httpMock.expectOne('/api/browser/eval');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ expression: '({ title: document.title, ready: true })' });
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('retrieves console and network logs via GET /api/browser/logs', async () => {
      const consoleEntries: BrowserConsoleEntry[] = [
        {
          level: 'warning',
          text: 'Deprecated API usage',
          url: 'http://127.0.0.1:4200/main.js',
          line: 42,
          timestamp: '2026-12-27T12:00:01Z',
        },
      ];
      const networkErrors: BrowserNetworkError[] = [
        {
          url: 'http://127.0.0.1:4200/api/missing',
          method: 'GET',
          status: 404,
          errorText: 'Not Found',
          resourceType: 'fetch',
          timestamp: '2026-12-27T12:00:02Z',
        },
      ];
      const response = { console: consoleEntries, networkErrors };

      const promise = service.browserLogs();
      const req = httpMock.expectOne('/api/browser/logs');
      expect(req.request.method).toBe('GET');
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('closes the browser session via POST /api/browser/close with empty object body', async () => {
      const promise = service.browserClose();
      const req = httpMock.expectOne('/api/browser/close');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush({ closed: true });

      await expect(promise).resolves.toEqual({ closed: true });
    });

    it('propagates HTTP errors from browser endpoints', async () => {
      const promise = service.getBrowserStatus();
      const req = httpMock.expectOne('/api/browser/status');
      req.flush({ error: 'browser unavailable' }, { status: 503, statusText: 'Service Unavailable' });

      try {
        await promise;
        expect.unreachable('Expected getBrowserStatus to reject on HTTP 503');
      } catch (err: unknown) {
        expect(err).toBeInstanceOf(HttpErrorResponse);
        if (err instanceof HttpErrorResponse) {
          expect(err.status).toBe(503);
        }
      }
    });
  });

  describe('presets, tests, QA agent, and audit endpoints', () => {
    it('loads presets with default and URL-encoded custom baseUrl', async () => {
      const response = { scenarios: [sampleScenario] };

      const defaultPromise = service.getBrowserPresets();
      const defaultReq = httpMock.expectOne(
        `/api/browser/presets?baseUrl=${encodeURIComponent('http://127.0.0.1:4200')}`,
      );
      expect(defaultReq.request.method).toBe('GET');
      defaultReq.flush(response);
      await expect(defaultPromise).resolves.toEqual(response);

      const customBaseUrl = 'https://staging.example.com/app?env=qa&tab=1';
      const customPromise = service.getBrowserPresets(customBaseUrl);
      const customReq = httpMock.expectOne(
        `/api/browser/presets?baseUrl=${encodeURIComponent(customBaseUrl)}`,
      );
      expect(customReq.request.method).toBe('GET');
      customReq.flush(response);
      await expect(customPromise).resolves.toEqual(response);
    });

    it('lists browser tests with URL-encoded workspaceId, default limit=20, and custom limit', async () => {
      const workspaceId = 'ws/alpha team';
      const encodedId = encodeURIComponent(workspaceId);
      const response = { runs: [sampleRunResult] };

      const defaultPromise = service.listBrowserTests(workspaceId);
      const defaultReq = httpMock.expectOne(`/api/workspaces/${encodedId}/browser/tests?limit=20`);
      expect(defaultReq.request.method).toBe('GET');
      defaultReq.flush(response);
      await expect(defaultPromise).resolves.toEqual(response);

      const customPromise = service.listBrowserTests(workspaceId, 5);
      const customReq = httpMock.expectOne(`/api/workspaces/${encodedId}/browser/tests?limit=5`);
      expect(customReq.request.method).toBe('GET');
      customReq.flush(response);
      await expect(customPromise).resolves.toEqual(response);
    });

    it('runs a browser test scenario via POST /api/workspaces/:id/browser/test', async () => {
      const workspaceId = 'ws/alpha team';
      const response = { run: sampleRunResult };

      const promise = service.runBrowserTest(workspaceId, sampleScenario);
      const req = httpMock.expectOne(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/browser/test`,
      );
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(sampleScenario);
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('launches browser QA agent with minimal and full payloads via POST /api/workspaces/:id/browser/qa-agent', async () => {
      const workspaceId = 'ws/alpha team';
      const expectedUrl = `/api/workspaces/${encodeURIComponent(workspaceId)}/browser/qa-agent`;

      const minimalPayload = { url: 'http://127.0.0.1:4200' };
      const minimalResponse = { job: sampleJob, runtime: sampleRuntime };
      const minimalPromise = service.launchBrowserTestAgent(workspaceId, minimalPayload);
      const minimalReq = httpMock.expectOne(expectedUrl);
      expect(minimalReq.request.method).toBe('POST');
      expect(minimalReq.request.body).toEqual(minimalPayload);
      minimalReq.flush(minimalResponse);
      await expect(minimalPromise).resolves.toEqual(minimalResponse);

      const fullPayload = {
        url: 'http://127.0.0.1:4200/cockpit',
        focus: 'keyboard navigation',
        layerId: 'frontend',
        provider: 'codex',
        model: 'default',
        effort: 'high',
        runSmokeFirst: true,
      };
      const fullResponse = { job: sampleJob, smokeRun: sampleRunResult, runtime: sampleRuntime };
      const fullPromise = service.launchBrowserTestAgent(workspaceId, fullPayload);
      const fullReq = httpMock.expectOne(expectedUrl);
      expect(fullReq.request.method).toBe('POST');
      expect(fullReq.request.body).toEqual(fullPayload);
      fullReq.flush(fullResponse);
      await expect(fullPromise).resolves.toEqual(fullResponse);
    });

    it('runs browser audit with default empty url and explicit url via POST /api/browser/audit', async () => {
      const defaultPromise = service.runBrowserAudit();
      const defaultReq = httpMock.expectOne('/api/browser/audit');
      expect(defaultReq.request.method).toBe('POST');
      expect(defaultReq.request.body).toEqual({ url: '' });
      defaultReq.flush(sampleAuditReport);
      await expect(defaultPromise).resolves.toEqual(sampleAuditReport);

      const explicitUrl = 'http://127.0.0.1:4200/cockpit';
      const explicitPromise = service.runBrowserAudit(explicitUrl);
      const explicitReq = httpMock.expectOne('/api/browser/audit');
      expect(explicitReq.request.method).toBe('POST');
      expect(explicitReq.request.body).toEqual({ url: explicitUrl });
      explicitReq.flush(sampleAuditReport);
      await expect(explicitPromise).resolves.toEqual(sampleAuditReport);
    });

    it('fixes browser audit findings with AI using minimal and full payloads via POST /api/workspaces/:id/browser/audit-fix', async () => {
      const workspaceId = 'ws/alpha team';
      const expectedUrl = `/api/workspaces/${encodeURIComponent(workspaceId)}/browser/audit-fix`;
      const response = { job: sampleJob, runtime: sampleRuntime };

      const minimalPayload = { report: sampleAuditReport };
      const minimalPromise = service.fixBrowserAuditWithAI(workspaceId, minimalPayload);
      const minimalReq = httpMock.expectOne(expectedUrl);
      expect(minimalReq.request.method).toBe('POST');
      expect(minimalReq.request.body).toEqual(minimalPayload);
      minimalReq.flush(response);
      await expect(minimalPromise).resolves.toEqual(response);

      const fullPayload = {
        report: sampleAuditReport,
        focus: 'a11y labels',
        provider: 'claude',
        model: 'sonnet',
      };
      const fullPromise = service.fixBrowserAuditWithAI(workspaceId, fullPayload);
      const fullReq = httpMock.expectOne(expectedUrl);
      expect(fullReq.request.method).toBe('POST');
      expect(fullReq.request.body).toEqual(fullPayload);
      fullReq.flush(response);
      await expect(fullPromise).resolves.toEqual(response);
    });
  });
});
