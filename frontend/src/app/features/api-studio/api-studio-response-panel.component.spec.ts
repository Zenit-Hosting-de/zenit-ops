import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { APIAssertionResult, APIExecuteResponse } from '../../core/models';
import { ApiStudioResponsePanelComponent } from './api-studio-response-panel.component';
import { formatApiStudioTime } from './api-studio-ui.util';
import type { HttpMethod, KeyValuePair } from './api-studio-ui.util';

interface ResponsePanelInputs {
  sending: boolean;
  method: HttpMethod;
  requestUrl: string;
  lastResponse: APIExecuteResponse | null;
  prettyPrintResponse: boolean;
  canPrettyPrintResponse: boolean;
  formattedResponseBody: string;
  responseHeadersList: KeyValuePair[];
  passedAssertionsCount: number;
  shouldHighlightDebugCta: boolean;
  aiDebugFocus: string;
  aiDebugContextHint: string;
  debuggingWithAI: boolean;
}

function makeAssertionResult(
  overrides: Partial<APIAssertionResult> = {},
): APIAssertionResult {
  return {
    spec: { type: 'status_2xx' },
    passed: true,
    actual: '200',
    message: 'Status liegt im 2xx-Bereich.',
    ...overrides,
  };
}

function makeExecuteResponse(
  overrides: Partial<APIExecuteResponse> = {},
): APIExecuteResponse {
  return {
    id: 'exec-1',
    timestamp: '2026-12-27T10:15:30Z',
    method: 'GET',
    url: 'http://localhost:8080/api/health',
    statusCode: 200,
    statusText: 'OK',
    latencyMs: 37,
    sizeBytes: 18,
    headers: {
      'Content-Type': 'application/json',
      'X-Request-Id': 'req-1',
    },
    body: '{"ok":true,"n":1}',
    bodyTruncated: false,
    isJson: true,
    assertions: [],
    allPassed: true,
    ...overrides,
  };
}

function normalizedText(el: Element | null | undefined): string {
  return (el?.textContent ?? '').replace(/\s+/g, ' ').trim();
}

function requireElement<T extends Element>(el: T | null, description: string): T {
  expect(el, description).not.toBeNull();
  if (!el) {
    throw new Error(`Expected element to exist: ${description}`);
  }
  return el;
}

function findButtonByText(root: ParentNode, label: string): HTMLButtonElement | undefined {
  return Array.from(root.querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
    normalizedText(btn).includes(label),
  );
}

function requireButton(root: ParentNode, label: string): HTMLButtonElement {
  const button = findButtonByText(root, label);
  expect(button, `button containing "${label}"`).toBeDefined();
  if (!button) {
    throw new Error(`Expected button containing "${label}" to exist`);
  }
  return button;
}

describe('ApiStudioResponsePanelComponent', () => {
  let fixture: ComponentFixture<ApiStudioResponsePanelComponent> | undefined;
  let component: ApiStudioResponsePanelComponent;

  const getRoot = (): HTMLElement => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return fixture.nativeElement as HTMLElement;
  };

  const renderPanel = (overrides: Partial<ResponsePanelInputs> = {}): HTMLElement => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    const defaults: ResponsePanelInputs = {
      sending: false,
      method: 'GET',
      requestUrl: 'http://localhost:8080/api/health',
      lastResponse: null,
      prettyPrintResponse: true,
      canPrettyPrintResponse: false,
      formattedResponseBody: '',
      responseHeadersList: [],
      passedAssertionsCount: 0,
      shouldHighlightDebugCta: false,
      aiDebugFocus: '',
      aiDebugContextHint: 'Sendet den letzten Response-Kontext an Mission Control.',
      debuggingWithAI: false,
    };
    const merged: ResponsePanelInputs = {
      ...defaults,
      ...overrides,
    };

    fixture.componentRef.setInput('sending', merged.sending);
    fixture.componentRef.setInput('method', merged.method);
    fixture.componentRef.setInput('requestUrl', merged.requestUrl);
    fixture.componentRef.setInput('lastResponse', merged.lastResponse);
    fixture.componentRef.setInput('prettyPrintResponse', merged.prettyPrintResponse);
    fixture.componentRef.setInput('canPrettyPrintResponse', merged.canPrettyPrintResponse);
    fixture.componentRef.setInput('formattedResponseBody', merged.formattedResponseBody);
    fixture.componentRef.setInput('responseHeadersList', merged.responseHeadersList);
    fixture.componentRef.setInput('passedAssertionsCount', merged.passedAssertionsCount);
    fixture.componentRef.setInput('shouldHighlightDebugCta', merged.shouldHighlightDebugCta);
    fixture.componentRef.setInput('aiDebugFocus', merged.aiDebugFocus);
    fixture.componentRef.setInput('aiDebugContextHint', merged.aiDebugContextHint);
    fixture.componentRef.setInput('debuggingWithAI', merged.debuggingWithAI);
    fixture.detectChanges();
    return getRoot();
  };

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [ApiStudioResponsePanelComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(ApiStudioResponsePanelComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = undefined;
    TestBed.resetTestingModule();
    vi.restoreAllMocks();
  });

  describe('empty and loading states', () => {
    it('renders the empty state and hides response sections when no response exists', () => {
      const root = renderPanel();

      expect(component).toBeTruthy();
      expect(normalizedText(root.querySelector('h2.z-panel__title'))).toBe(
        'Live-Response & KI-Debugger',
      );
      const header = requireElement(root.querySelector('.z-panel__header'), 'panel header');
      expect(header.querySelector('.z-subtle')).toBeNull();
      expect(findButtonByText(header, 'Body kopieren')).toBeUndefined();

      const emptyState = requireElement(root.querySelector('z-empty-state'), 'empty state');
      expect(normalizedText(emptyState.querySelector('.z-empty__title'))).toBe(
        'Noch keine Antwort empfangen',
      );
      expect(normalizedText(emptyState.querySelector('.z-empty__body'))).toContain(
        'Wähle links eine entdeckte Route oder gib oben eine URL ein',
      );

      expect(root.querySelector('.api-response-summary')).toBeNull();
      expect(root.querySelector('z-alert')).toBeNull();
      expect(root.querySelector('.api-debug-bar')).toBeNull();
      expect(root.querySelector('.api-assertion-result-list')).toBeNull();
      expect(root.querySelector('pre.api-response-pre')).toBeNull();
      expect(root.querySelector('z-disclosure')).toBeNull();
    });

    it('renders the loading indicator with method and URL when sending without a previous response', () => {
      const root = renderPanel({
        sending: true,
        method: 'POST',
        requestUrl: 'http://localhost:8080/api/users',
        lastResponse: null,
      });

      const header = requireElement(root.querySelector('.z-panel__header'), 'panel header');
      expect(findButtonByText(header, 'Body kopieren')).toBeUndefined();

      const loadingMsg = requireElement(
        root.querySelector('.z-panel__body p.api-muted-p'),
        'loading message',
      );
      expect(normalizedText(loadingMsg)).toContain('Sende');
      expect(normalizedText(loadingMsg.querySelector('.z-mono'))).toBe(
        'POST http://localhost:8080/api/users',
      );

      expect(root.querySelector('z-empty-state')).toBeNull();
      expect(root.querySelector('.api-response-summary')).toBeNull();
      expect(root.querySelector('pre.api-response-pre')).toBeNull();
      expect(root.querySelector('z-disclosure')).toBeNull();
    });

    it('keeps header timestamp and copy action visible when re-sending with a previous response', () => {
      const timestamp = '2026-12-27T10:15:30Z';
      const root = renderPanel({
        sending: true,
        method: 'PUT',
        requestUrl: 'http://localhost:8080/api/orders/42',
        lastResponse: makeExecuteResponse({ timestamp }),
      });

      const header = requireElement(root.querySelector('.z-panel__header'), 'panel header');
      expect(normalizedText(header.querySelector('.caption.z-subtle'))).toBe(
        formatApiStudioTime(timestamp),
      );
      expect(findButtonByText(header, 'Body kopieren')).toBeDefined();
      expect(
        normalizedText(root.querySelector('.z-panel__body .z-mono')),
      ).toBe('PUT http://localhost:8080/api/orders/42');
      expect(root.querySelector('.api-response-summary')).toBeNull();
    });

    it('formats valid, empty, and invalid response timestamps in the panel header', () => {
      const iso = '2026-12-27T14:22:05Z';
      let root = renderPanel({ lastResponse: makeExecuteResponse({ timestamp: iso }) });
      const tsSelector = '.z-panel__header .caption.z-subtle';
      const validText = normalizedText(root.querySelector(tsSelector));
      expect(validText).toMatch(/^\d{2}:\d{2}:\d{2}$/);
      expect(validText).toBe(formatApiStudioTime(iso));

      root = renderPanel({ lastResponse: makeExecuteResponse({ timestamp: '' }) });
      expect(normalizedText(root.querySelector(tsSelector))).toBe('—');

      root = renderPanel({ lastResponse: makeExecuteResponse({ timestamp: 'invalid-ts' }) });
      expect(normalizedText(root.querySelector(tsSelector))).toBe('invalid-ts');
    });
  });

  describe('status badges, metrics, and error alert', () => {
    interface StatusBadgeCase {
      name: string;
      response: Partial<APIExecuteResponse>;
      expectedLabel: string;
      expectedModifier: string | null;
    }

    const statusCases: readonly StatusBadgeCase[] = [
      {
        name: '2xx with statusText',
        response: { statusCode: 200, statusText: 'OK', error: undefined },
        expectedLabel: '200 OK',
        expectedModifier: 'z-badge--success',
      },
      {
        name: '2xx without statusText',
        response: { statusCode: 204, statusText: '', error: undefined },
        expectedLabel: 'HTTP 204',
        expectedModifier: 'z-badge--success',
      },
      {
        name: '3xx redirect',
        response: { statusCode: 302, statusText: 'Found', error: undefined },
        expectedLabel: '302 Found',
        expectedModifier: 'z-badge--info',
      },
      {
        name: '4xx client error',
        response: { statusCode: 404, statusText: 'Not Found', error: undefined },
        expectedLabel: '404 Not Found',
        expectedModifier: 'z-badge--warning',
      },
      {
        name: '5xx server error',
        response: { statusCode: 500, statusText: 'Internal Server Error', error: undefined },
        expectedLabel: '500 Internal Server Error',
        expectedModifier: 'z-badge--danger',
      },
      {
        name: 'network error with status 0',
        response: { statusCode: 0, statusText: '', error: 'Connection refused' },
        expectedLabel: 'Fehler',
        expectedModifier: 'z-badge--danger',
      },
      {
        name: '2xx status accompanied by error string',
        response: { statusCode: 200, statusText: 'OK', error: 'Body read timeout' },
        expectedLabel: '200 OK',
        expectedModifier: 'z-badge--danger',
      },
      {
        name: '1xx neutral informational status',
        response: { statusCode: 101, statusText: 'Switching Protocols', error: undefined },
        expectedLabel: '101 Switching Protocols',
        expectedModifier: null,
      },
    ];

    it.each(statusCases)(
      'renders the expected badge and label for $name',
      ({ response, expectedLabel, expectedModifier }) => {
        const root = renderPanel({ lastResponse: makeExecuteResponse(response) });
        const summaryBadges = root.querySelectorAll('.api-response-summary .z-cluster z-badge');
        const statusBadge = summaryBadges[0];

        expect(statusBadge).toBeDefined();
        expect(normalizedText(statusBadge)).toBe(expectedLabel);
        expect(statusBadge.querySelector('.z-badge__dot')).not.toBeNull();

        const modifiers = [
          'z-badge--success',
          'z-badge--info',
          'z-badge--warning',
          'z-badge--danger',
        ];
        for (const mod of modifiers) {
          expect(statusBadge.classList.contains(mod)).toBe(mod === expectedModifier);
        }
      },
    );

    it('formats latency and payload size badges across byte thresholds', () => {
      let root = renderPanel({
        lastResponse: makeExecuteResponse({ latencyMs: 1234, sizeBytes: 0 }),
      });
      let badges = root.querySelectorAll('.api-response-summary .z-cluster z-badge');
      expect(normalizedText(badges[1])).toBe('1.234 ms');
      expect(normalizedText(badges[2])).toBe('0 B');

      root = renderPanel({
        lastResponse: makeExecuteResponse({ latencyMs: 0, sizeBytes: 512 }),
      });
      badges = root.querySelectorAll('.api-response-summary .z-cluster z-badge');
      expect(normalizedText(badges[1])).toBe('0 ms');
      expect(normalizedText(badges[2])).toBe('512 B');

      root = renderPanel({
        lastResponse: makeExecuteResponse({ latencyMs: 88, sizeBytes: 1536 }),
      });
      badges = root.querySelectorAll('.api-response-summary .z-cluster z-badge');
      expect(normalizedText(badges[2])).toBe('1,5 KB');

      root = renderPanel({
        lastResponse: makeExecuteResponse({ latencyMs: 240, sizeBytes: 2 * 1024 * 1024 }),
      });
      badges = root.querySelectorAll('.api-response-summary .z-cluster z-badge');
      expect(normalizedText(badges[2])).toBe('2,00 MB');
    });

    it('toggles JSON and truncated body badges based on response flags', () => {
      let root = renderPanel({
        lastResponse: makeExecuteResponse({ isJson: false, bodyTruncated: false }),
      });
      let badgeTexts = Array.from(
        root.querySelectorAll('.api-response-summary .z-cluster z-badge'),
      ).map((badge) => normalizedText(badge));
      expect(badgeTexts).not.toContain('JSON');
      expect(badgeTexts).not.toContain('Body gekürzt');

      root = renderPanel({
        lastResponse: makeExecuteResponse({ isJson: true, bodyTruncated: true }),
      });
      const badges = Array.from(root.querySelectorAll('.api-response-summary .z-cluster z-badge'));
      const jsonBadge = badges.find((badge) => normalizedText(badge) === 'JSON');
      const truncatedBadge = badges.find((badge) => normalizedText(badge) === 'Body gekürzt');
      expect(jsonBadge?.classList.contains('z-badge--info')).toBe(true);
      expect(truncatedBadge?.classList.contains('z-badge--warning')).toBe(true);

      badgeTexts = badges.map((badge) => normalizedText(badge));
      expect(badgeTexts).toContain('JSON');
      expect(badgeTexts).toContain('Body gekürzt');
    });

    it('renders the danger alert only when res.error is present', () => {
      let root = renderPanel({ lastResponse: makeExecuteResponse({ error: undefined }) });
      expect(root.querySelector('z-alert')).toBeNull();

      root = renderPanel({ lastResponse: makeExecuteResponse({ error: '' }) });
      expect(root.querySelector('z-alert')).toBeNull();

      root = renderPanel({
        lastResponse: makeExecuteResponse({
          statusCode: 0,
          statusText: '',
          error: 'dial tcp 127.0.0.1:8080: connection refused',
        }),
      });
      const alert = requireElement(root.querySelector('z-alert'), 'error alert');
      expect(alert.classList.contains('z-alert--danger')).toBe(true);
      expect(alert.getAttribute('role')).toBe('alert');
      expect(normalizedText(alert.querySelector('z-icon'))).toBe('error');
      expect(normalizedText(alert.querySelector('.z-alert__title'))).toBe(
        'HTTP-Ausführung fehlgeschlagen',
      );
      expect(normalizedText(alert.querySelector('.z-alert__body'))).toBe(
        'dial tcp 127.0.0.1:8080: connection refused',
      );
    });
  });

  describe('response body, pretty-print toggle, and copy actions', () => {
    it('renders formatted JSON body with Rohansicht toggle and emits togglePrettyPrint', () => {
      const onToggle = vi.fn<() => void>();
      component.togglePrettyPrint.subscribe(onToggle);
      const formatted = '{\n  "ok": true,\n  "items": [\n    1\n  ]\n}';

      const root = renderPanel({
        lastResponse: makeExecuteResponse({
          isJson: true,
          body: '{"ok":true,"items":[1]}',
        }),
        canPrettyPrintResponse: true,
        prettyPrintResponse: true,
        formattedResponseBody: formatted,
      });

      const pre = requireElement(root.querySelector('pre.api-response-pre'), 'response pre');
      expect(pre.textContent).toBe(formatted);

      const toggleBtn = requireButton(root, 'Rohansicht');
      expect(findButtonByText(root, 'JSON formatieren')).toBeUndefined();
      toggleBtn.click();
      expect(onToggle).toHaveBeenCalledTimes(1);
    });

    it('shows JSON formatieren toggle when prettyPrintResponse is false and emits togglePrettyPrint', () => {
      const onToggle = vi.fn<() => void>();
      component.togglePrettyPrint.subscribe(onToggle);
      const raw = '{"ok":true,"n":1}';

      const root = renderPanel({
        lastResponse: makeExecuteResponse({ isJson: true, body: raw }),
        canPrettyPrintResponse: true,
        prettyPrintResponse: false,
        formattedResponseBody: raw,
      });

      expect(root.querySelector('pre.api-response-pre')?.textContent).toBe(raw);
      const toggleBtn = requireButton(root, 'JSON formatieren');
      expect(findButtonByText(root, 'Rohansicht')).toBeUndefined();
      toggleBtn.click();
      expect(onToggle).toHaveBeenCalledTimes(1);
    });

    it('renders plain text and truncated text responses without JSON badge or pretty-print toggle', () => {
      const textBody = 'ok\nline-two\n[truncated]';
      const root = renderPanel({
        lastResponse: makeExecuteResponse({
          isJson: false,
          bodyTruncated: true,
          body: textBody,
        }),
        canPrettyPrintResponse: false,
        prettyPrintResponse: true,
        formattedResponseBody: textBody,
      });

      const badgeTexts = Array.from(
        root.querySelectorAll('.api-response-summary .z-cluster z-badge'),
      ).map((badge) => normalizedText(badge));
      expect(badgeTexts).not.toContain('JSON');
      expect(badgeTexts).toContain('Body gekürzt');

      expect(findButtonByText(root, 'Rohansicht')).toBeUndefined();
      expect(findButtonByText(root, 'JSON formatieren')).toBeUndefined();
      expect(root.querySelector('pre.api-response-pre')?.textContent).toBe(textBody);
    });

    it('renders empty body notice, disables inline copy button, and keeps header copy button active', () => {
      const onCopy = vi.fn<() => void>();
      component.copyBody.subscribe(onCopy);

      const root = renderPanel({
        lastResponse: makeExecuteResponse({
          statusCode: 204,
          statusText: 'No Content',
          isJson: false,
          body: '',
          sizeBytes: 0,
        }),
        formattedResponseBody: '',
        canPrettyPrintResponse: false,
      });

      const panelBody = requireElement(root.querySelector('.z-panel__body'), 'panel body');
      const panelHeader = requireElement(root.querySelector('.z-panel__header'), 'panel header');

      expect(root.querySelector('pre.api-response-pre')).toBeNull();
      expect(normalizedText(panelBody.querySelector('p.api-muted-p'))).toBe(
        '(Leerer Response-Body)',
      );

      const inlineCopyBtn = requireButton(panelBody, 'Kopieren');
      expect(inlineCopyBtn.disabled).toBe(true);
      inlineCopyBtn.click();
      expect(onCopy).not.toHaveBeenCalled();

      const headerCopyBtn = requireButton(panelHeader, 'Body kopieren');
      expect(headerCopyBtn.disabled).toBe(false);
      headerCopyBtn.click();
      expect(onCopy).toHaveBeenCalledTimes(1);
    });

    it('emits copyBody from both header and inline copy buttons when a body exists', () => {
      const onCopy = vi.fn<() => void>();
      component.copyBody.subscribe(onCopy);

      const root = renderPanel({
        lastResponse: makeExecuteResponse({ body: '{"ok":true}' }),
        formattedResponseBody: '{"ok":true}',
      });

      const panelHeader = requireElement(root.querySelector('.z-panel__header'), 'panel header');
      const panelBody = requireElement(root.querySelector('.z-panel__body'), 'panel body');

      const headerCopyBtn = requireButton(panelHeader, 'Body kopieren');
      const inlineCopyBtn = requireButton(panelBody, 'Kopieren');
      expect(headerCopyBtn.disabled).toBe(false);
      expect(inlineCopyBtn.disabled).toBe(false);

      headerCopyBtn.click();
      inlineCopyBtn.click();
      expect(onCopy).toHaveBeenCalledTimes(2);
    });
  });

  describe('assertion results section', () => {
    it('omits assertion summary badge and results section when assertions list is empty', () => {
      const root = renderPanel({
        lastResponse: makeExecuteResponse({ assertions: [], allPassed: true }),
        passedAssertionsCount: 0,
      });

      const badgeTexts = Array.from(
        root.querySelectorAll('.api-response-summary .z-cluster z-badge'),
      ).map((badge) => normalizedText(badge));
      expect(badgeTexts.some((text) => text.includes('Assertions bestanden'))).toBe(false);
      expect(root.querySelector('.api-assertion-result-list')).toBeNull();
    });

    it('renders passing assertion summary badges and formatted spec rows', () => {
      const assertions: APIAssertionResult[] = [
        makeAssertionResult({
          spec: { type: 'status_2xx' },
          passed: true,
          actual: '200',
          message: 'Status is 2xx',
        }),
        makeAssertionResult({
          spec: { type: 'header_exists', target: 'Content-Type' },
          passed: true,
          actual: '',
          message: '',
        }),
      ];

      const root = renderPanel({
        lastResponse: makeExecuteResponse({ assertions, allPassed: true }),
        passedAssertionsCount: 2,
      });

      const summaryBadges = Array.from(
        root.querySelectorAll('.api-response-summary .z-cluster z-badge'),
      );
      const assertionSummaryBadge = summaryBadges.find((badge) =>
        normalizedText(badge).includes('Assertions bestanden'),
      );
      expect(assertionSummaryBadge).toBeDefined();
      expect(assertionSummaryBadge?.classList.contains('z-badge--success')).toBe(true);
      expect(assertionSummaryBadge?.querySelector('.z-badge__dot')).not.toBeNull();
      expect(normalizedText(assertionSummaryBadge)).toBe('2 / 2 Assertions bestanden');

      const sectionHeaderBadges = Array.from(
        root.querySelectorAll('.api-sub-stack .api-row-between z-badge'),
      );
      expect(normalizedText(sectionHeaderBadges[0])).toBe('Alle bestanden');
      expect(sectionHeaderBadges[0].classList.contains('z-badge--success')).toBe(true);

      const rows = root.querySelectorAll('.api-assertion-result');
      expect(rows).toHaveLength(2);

      expect(rows[0].classList.contains('api-assertion-result--pass')).toBe(true);
      expect(rows[0].classList.contains('api-assertion-result--fail')).toBe(false);
      expect(normalizedText(rows[0].querySelector('z-icon'))).toBe('check_circle');
      expect(normalizedText(rows[0].querySelector('.z-cluster .title-sm'))).toBe(
        'Status ist 2xx (Erfolg)',
      );
      expect(normalizedText(rows[0].querySelector('z-badge'))).toBe('Bestanden');
      expect(normalizedText(rows[0])).not.toContain('Erwartet:');
      expect(normalizedText(rows[0])).toContain('Tatsächlich: 200');
      expect(normalizedText(rows[0].querySelector('span.caption.z-muted:not(.z-mono)'))).toBe(
        'Status is 2xx',
      );

      expect(normalizedText(rows[1].querySelector('.z-cluster .title-sm'))).toBe(
        'Response-Header vorhanden: Content-Type',
      );
      expect(normalizedText(rows[1])).not.toContain('Erwartet:');
      expect(normalizedText(rows[1])).not.toContain('Tatsächlich:');
      expect(rows[1].querySelectorAll('.caption')).toHaveLength(0);
    });

    it('renders failing assertion states with Abweichungen erkannt and expected vs actual details', () => {
      const assertions: APIAssertionResult[] = [
        makeAssertionResult({
          spec: { type: 'status_2xx' },
          passed: true,
          actual: '200',
          message: 'OK',
        }),
        makeAssertionResult({
          spec: { type: 'json_field_eq', target: 'data.status', expected: 'active' },
          passed: false,
          actual: 'paused',
          message: 'Unerwarteter Statuswert',
        }),
      ];

      const root = renderPanel({
        lastResponse: makeExecuteResponse({ assertions, allPassed: false }),
        passedAssertionsCount: 1,
      });

      const assertionSummaryBadge = Array.from(
        root.querySelectorAll('.api-response-summary .z-cluster z-badge'),
      ).find((badge) => normalizedText(badge).includes('Assertions bestanden'));
      expect(assertionSummaryBadge?.classList.contains('z-badge--danger')).toBe(true);
      expect(normalizedText(assertionSummaryBadge)).toBe('1 / 2 Assertions bestanden');

      const sectionStatusBadge = requireElement(
        root.querySelector('.api-sub-stack .api-row-between z-badge'),
        'assertions status badge',
      );
      expect(sectionStatusBadge.classList.contains('z-badge--danger')).toBe(true);
      expect(normalizedText(sectionStatusBadge)).toBe('Abweichungen erkannt');

      const failingRow = root.querySelectorAll('.api-assertion-result')[1];
      expect(failingRow.classList.contains('api-assertion-result--fail')).toBe(true);
      expect(failingRow.classList.contains('api-assertion-result--pass')).toBe(false);
      expect(normalizedText(failingRow.querySelector('z-icon'))).toBe('cancel');
      expect(normalizedText(failingRow.querySelector('.z-cluster .title-sm'))).toBe(
        'JSON-Feld gleich: data.status = active',
      );
      const badge = requireElement(failingRow.querySelector('z-badge'), 'assertion badge');
      expect(badge.classList.contains('z-badge--danger')).toBe(true);
      expect(normalizedText(badge)).toBe('Fehlgeschlagen');

      const detailSpans = failingRow.querySelectorAll('.z-cluster .caption.z-mono');
      expect(normalizedText(detailSpans[0])).toBe('Erwartet: active');
      expect(normalizedText(detailSpans[1])).toBe('Tatsächlich: paused');
      expect(normalizedText(failingRow.querySelector('span.caption.z-muted:not(.z-mono)'))).toBe(
        'Unerwarteter Statuswert',
      );
    });
  });

  describe('response headers disclosure', () => {
    it('renders 0 Header summary and empty message when no headers are provided', () => {
      const root = renderPanel({
        lastResponse: makeExecuteResponse({ headers: {} }),
        responseHeadersList: [],
      });

      const details = requireElement(
        root.querySelector<HTMLDetailsElement>('details.z-disclosure'),
        'headers disclosure',
      );
      expect(details.open).toBe(false);
      expect(normalizedText(details.querySelector('summary'))).toContain('Response-Header');
      expect(normalizedText(details.querySelector('summary small'))).toBe('0 Header');
      expect(root.querySelector('.api-headers-list')).toBeNull();
      expect(normalizedText(details.querySelector('.api-disclosure-empty'))).toBe(
        'Keine Response-Header empfangen.',
      );
    });

    it('renders header count summary and key/value rows in separate spans', () => {
      const headers: KeyValuePair[] = [
        { key: 'Content-Type', value: 'application/json; charset=utf-8' },
        { key: 'X-Request-Id', value: 'req-42' },
      ];

      const root = renderPanel({
        lastResponse: makeExecuteResponse(),
        responseHeadersList: headers,
      });

      const details = requireElement(
        root.querySelector<HTMLDetailsElement>('details.z-disclosure'),
        'headers disclosure',
      );
      expect(details.open).toBe(false);
      expect(normalizedText(details.querySelector('summary small'))).toBe('2 Header');

      const rows = Array.from(details.querySelectorAll('.api-header-kv'));
      expect(rows).toHaveLength(2);
      headers.forEach((expected, index) => {
        const spans = rows[index].querySelectorAll('span');
        expect(spans).toHaveLength(2);
        expect(spans[0].classList.contains('z-subtle')).toBe(true);
        expect(normalizedText(spans[0])).toBe(expected.key);
        expect(normalizedText(spans[1])).toBe(expected.value);
      });
    });
  });

  describe('AI debugger controls and emitted outputs', () => {
    it('switches primary and secondary variant on Mit KI debuggen CTA', () => {
      let root = renderPanel({
        lastResponse: makeExecuteResponse(),
        shouldHighlightDebugCta: false,
      });
      let debugBtn = requireButton(root, 'Mit KI debuggen');
      expect(debugBtn.classList.contains('z-btn--secondary')).toBe(true);
      expect(debugBtn.classList.contains('z-btn--primary')).toBe(false);

      root = renderPanel({
        lastResponse: makeExecuteResponse({ statusCode: 500, statusText: 'Internal Server Error' }),
        shouldHighlightDebugCta: true,
      });
      debugBtn = requireButton(root, 'Mit KI debuggen');
      expect(debugBtn.classList.contains('z-btn--primary')).toBe(true);
      expect(debugBtn.classList.contains('z-btn--secondary')).toBe(false);
    });

    it('emits debugWithAI from both AI debug buttons when idle', () => {
      const onDebug = vi.fn<() => void>();
      component.debugWithAI.subscribe(onDebug);

      const root = renderPanel({
        lastResponse: makeExecuteResponse(),
        debuggingWithAI: false,
      });

      const ctaBtn = requireButton(root, 'Mit KI debuggen');
      const sendBtn = requireButton(root, 'An Mission Control senden');
      expect(ctaBtn.disabled).toBe(false);
      expect(ctaBtn.getAttribute('aria-busy')).toBeNull();
      expect(ctaBtn.querySelector('z-spinner')).toBeNull();
      expect(sendBtn.disabled).toBe(false);
      expect(sendBtn.getAttribute('aria-busy')).toBeNull();
      expect(sendBtn.querySelector('z-spinner')).toBeNull();

      ctaBtn.click();
      sendBtn.click();
      expect(onDebug).toHaveBeenCalledTimes(2);
    });

    it('disables both AI debug buttons and displays loading spinners while debuggingWithAI is true', () => {
      const onDebug = vi.fn<() => void>();
      component.debugWithAI.subscribe(onDebug);

      const root = renderPanel({
        lastResponse: makeExecuteResponse(),
        debuggingWithAI: true,
      });

      const ctaBtn = requireButton(root, 'Mit KI debuggen');
      const sendBtn = requireButton(root, 'An Mission Control senden');

      for (const btn of [ctaBtn, sendBtn]) {
        expect(btn.disabled).toBe(true);
        expect(btn.getAttribute('aria-busy')).toBe('true');
        expect(btn.querySelector('z-spinner')).not.toBeNull();
        btn.click();
      }

      expect(onDebug).not.toHaveBeenCalled();
    });

    it('renders AI debug focus field with hint and emits aiDebugFocusChange on input', async () => {
      const onFocusChange = vi.fn<(focus: string) => void>();
      component.aiDebugFocusChange.subscribe(onFocusChange);

      const hint = 'Kontext: internal/server/health.go:24';
      const root = renderPanel({
        lastResponse: makeExecuteResponse(),
        aiDebugFocus: 'Prüfe Status-Code',
        aiDebugContextHint: hint,
      });
      await fixture?.whenStable();
      fixture?.detectChanges();

      const field = requireElement(root.querySelector('z-field'), 'AI debug z-field');
      const label = requireElement(field.querySelector('label'), 'AI debug label');
      expect(normalizedText(label)).toBe('KI-Debugger Fokus (optional)');
      expect(label.getAttribute('for')).toBe('api-ai-focus');
      expect(normalizedText(field.querySelector('.z-field__hint'))).toBe(hint);

      const input = requireElement(
        root.querySelector<HTMLInputElement>('input#api-ai-focus'),
        'AI debug focus input',
      );
      expect(input.value).toBe('Prüfe Status-Code');

      input.value = 'Prüfe Validierung und SQL-Query';
      input.dispatchEvent(new Event('input'));
      expect(onFocusChange).toHaveBeenCalledWith('Prüfe Validierung und SQL-Query');

      input.value = '';
      input.dispatchEvent(new Event('input'));
      expect(onFocusChange).toHaveBeenLastCalledWith('');
      expect(onFocusChange).toHaveBeenCalledTimes(2);
    });
  });
});
