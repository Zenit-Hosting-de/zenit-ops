import { describe, expect, it } from 'vitest';
import { DeepBrowserTestRunResult } from '../../core/devops-deep-api.service';
import {
  BrowserAuditFinding,
  BrowserInteractiveElement,
  ProviderStatus,
} from '../../core/models';
import {
  ANTIGRAVITY_FALLBACK_MODELS,
  MAIN_TAB_OPTIONS,
  MCP_BROWSER_TOOLS,
  QUICK_URLS,
  STEP_ACTION_META,
  VIEWPORT_PRESETS,
  auditCategoryLabel,
  auditGradeBadgeStatus,
  auditGradeTone,
  auditSeverityBadgeStatus,
  auditSeverityLabel,
  buildFailureFocusPrompt,
  buildNormalizedSteps,
  clampPercent,
  consoleLevelStatus,
  countAuditFindings,
  domElementLabel,
  filterAndSortAuditFindings,
  filterDomElements,
  formatBodySize,
  formatDurationSec,
  formatJson,
  formatResponseBodyPreview,
  formatStepTargetValue,
  formatTime,
  formatTimestamp,
  getStepActionMeta,
  getViewportPreset,
  isConsoleError,
  isConsoleWarning,
  isQaModelInList,
  networkResponseBody,
  networkStatusBadge,
  resolveQaAvailableModels,
  toPositiveInt,
} from './browser.constants';

describe('browser.constants metadata', () => {
  it('defines expected tabs, viewports, quick URLs, and MCP tool docs', () => {
    expect(MAIN_TAB_OPTIONS.map((t) => t.value)).toEqual([
      'live',
      'tests',
      'audit',
      'qa-agent',
    ]);
    expect(VIEWPORT_PRESETS).toHaveLength(3);
    expect(QUICK_URLS.length).toBeGreaterThanOrEqual(4);
    expect(MCP_BROWSER_TOOLS).toHaveLength(10);
    expect(STEP_ACTION_META.map((m) => m.action)).toContain('assert_no_console_errors');
  });

  it('resolves viewport presets and step action metadata safely', () => {
    expect(getViewportPreset('mobile')).toEqual({
      id: 'mobile',
      label: 'Mobile 390×844',
      width: 390,
      height: 844,
    });
    expect(getStepActionMeta('click').needsTarget).toBe(true);
    expect(getStepActionMeta('eval').needsValue).toBe(true);
  });
});

describe('browser DOM & console/network helpers', () => {
  const sampleElements: BrowserInteractiveElement[] = [
    { tag: 'button', text: 'Anmelden', selector: 'button[type="submit"]' },
    { tag: 'input', type: 'email', placeholder: 'E-Mail', selector: 'input[name="email"]' },
    { tag: 'a', ariaLabel: 'Zur Übersicht', href: '/home', selector: 'a.nav-home' },
  ];

  it('picks the best label fallback for DOM elements', () => {
    expect(domElementLabel(sampleElements[0])).toBe('Anmelden');
    expect(domElementLabel(sampleElements[1])).toBe('E-Mail');
    expect(domElementLabel(sampleElements[2])).toBe('Zur Übersicht');
    expect(domElementLabel({ tag: 'div', selector: 'div.box' })).toBe('');
  });

  it('filters DOM elements across tag, text, placeholder, ariaLabel, and selector', () => {
    expect(filterDomElements(sampleElements, '')).toHaveLength(3);
    expect(filterDomElements(sampleElements, 'email')).toHaveLength(1);
    expect(filterDomElements(sampleElements, 'übersicht')).toHaveLength(1);
    expect(filterDomElements(sampleElements, 'missing-token')).toHaveLength(0);
  });

  it('classifies console levels and network status codes', () => {
    expect(isConsoleError('error')).toBe(true);
    expect(isConsoleError('EXCEPTION')).toBe(true);
    expect(isConsoleError('assert')).toBe(true);
    expect(isConsoleError('warn')).toBe(false);

    expect(isConsoleWarning('warn')).toBe(true);
    expect(isConsoleWarning('Warning')).toBe(true);
    expect(isConsoleWarning('info')).toBe(false);

    expect(consoleLevelStatus('error')).toBe('danger');
    expect(consoleLevelStatus('warn')).toBe('warning');
    expect(consoleLevelStatus('log')).toBe('neutral');

    expect(networkStatusBadge(0)).toBe('danger');
    expect(networkStatusBadge(undefined)).toBe('danger');
    expect(networkStatusBadge(502)).toBe('danger');
    expect(networkStatusBadge(404)).toBe('warning');
    expect(networkStatusBadge(200)).toBe('neutral');
  });

  it('trims and formats network response bodies', () => {
    expect(
      networkResponseBody({
        url: '/api/fail',
        timestamp: '2026-12-27T10:00:00Z',
        responseBody: '  {"ok":false}  ',
      }),
    ).toBe('{"ok":false}');
    expect(formatBodySize('abc')).toBe('3 Zeichen');
    expect(formatBodySize('x'.repeat(2048))).toBe('2,0 KB');
    expect(formatResponseBodyPreview('{"a":1}')).toBe('{\n  "a": 1\n}');
    expect(formatResponseBodyPreview('{invalid json}')).toBe('{invalid json}');
    expect(formatResponseBodyPreview('plain text')).toBe('plain text');
    expect(formatResponseBodyPreview('   ')).toBe('');
  });
});

describe('browser scenario & formatting helpers', () => {
  it('normalizes steps by trimming optional fields and dropping empty values', () => {
    const normalized = buildNormalizedSteps([
      { action: 'navigate', target: '  /login  ', value: '   ', timeoutMs: 0 },
      { action: 'type', target: ' input ', value: ' hallo ', timeoutMs: 2500 },
    ]);
    expect(normalized).toEqual([
      { action: 'navigate', target: '/login' },
      { action: 'type', target: 'input', value: 'hallo', timeoutMs: 2500 },
    ]);
  });

  it('formats step target/value, duration, JSON, timestamps, and positive ints', () => {
    expect(formatStepTargetValue('  main  ', '  OK  ')).toBe('main → OK');
    expect(formatStepTargetValue('main', '')).toBe('main');
    expect(formatStepTargetValue('', '')).toBe('—');

    expect(formatDurationSec(Number.NaN)).toBe('—');
    expect(formatDurationSec(1.5)).toBe('1,5\u00a0s');

    expect(formatJson(undefined)).toBe('undefined');
    expect(formatJson({ ok: true })).toBe('{\n  "ok": true\n}');

    const circular: Record<string, unknown> = {};
    circular['self'] = circular;
    expect(formatJson(circular)).toBe('[object Object]');

    expect(formatTime('')).toBe('—');
    expect(formatTime('invalid-date')).toBe('invalid-date');
    expect(formatTimestamp('')).toBe('—');
    expect(formatTimestamp('not-a-date')).toBe('not-a-date');
    expect(formatTimestamp('2026-12-27T10:00:00Z')).toContain('2026');

    expect(toPositiveInt('1440.9', 900)).toBe(1440);
    expect(toPositiveInt('-5', 900)).toBe(900);
    expect(toPositiveInt('abc', 900)).toBe(900);
    expect(clampPercent(-10)).toBe(0);
    expect(clampPercent(42)).toBe(42);
    expect(clampPercent(150)).toBe(100);
    expect(clampPercent(Number.NaN)).toBe(0);
  });
});

describe('browser audit helpers', () => {
  const findings: BrowserAuditFinding[] = [
    { id: 'info-1', category: 'seo', severity: 'info', title: 'Info', detail: 'd1' },
    { id: 'crit-1', category: 'a11y', severity: 'critical', title: 'Crit', detail: 'd2' },
    { id: 'warn-1', category: 'performance', severity: 'warning', title: 'Warn', detail: 'd3' },
    { id: 'hyg-1', category: 'hygiene', severity: 'warning', title: 'Hyg', detail: 'd4' },
  ];

  it('maps audit grades, severities, and categories', () => {
    expect(auditGradeTone('a')).toBe('success');
    expect(auditGradeTone('B')).toBe('info');
    expect(auditGradeTone('c')).toBe('warning');
    expect(auditGradeTone('F')).toBe('danger');
    expect(auditGradeBadgeStatus('B')).toBe('info');

    expect(auditSeverityBadgeStatus('critical')).toBe('danger');
    expect(auditSeverityBadgeStatus('warning')).toBe('warning');
    expect(auditSeverityBadgeStatus('info')).toBe('info');

    expect(auditSeverityLabel('critical')).toBe('Kritisch');
    expect(auditSeverityLabel('warning')).toBe('Warnung');
    expect(auditSeverityLabel('info')).toBe('Info');

    expect(auditCategoryLabel('a11y')).toBe('A11y');
    expect(auditCategoryLabel('performance')).toBe('Performance');
    expect(auditCategoryLabel('seo')).toBe('SEO');
    expect(auditCategoryLabel('hygiene')).toBe('DOM-Hygiene');
    expect(auditCategoryLabel('custom')).toBe('custom');
    expect(auditCategoryLabel('')).toBe('Audit');
  });

  it('counts, filters, and sorts findings by severity priority', () => {
    expect(countAuditFindings(findings)).toEqual({
      critical: 1,
      warning: 2,
      info: 1,
    });
    expect(filterAndSortAuditFindings(findings, 'all').map((f) => f.id)).toEqual([
      'crit-1',
      'warn-1',
      'hyg-1',
      'info-1',
    ]);
    expect(filterAndSortAuditFindings(findings, 'warning').map((f) => f.id)).toEqual([
      'warn-1',
      'hyg-1',
    ]);
  });
});

describe('browser QA agent helpers', () => {
  it('builds a structured failure prompt including steps, console, and network body', () => {
    const run: DeepBrowserTestRunResult = {
      id: 'run-1',
      workspaceId: 'ws-1',
      scenarioName: 'Login Smoke',
      baseUrl: 'http://127.0.0.1:4200',
      passed: false,
      totalSteps: 2,
      passedSteps: 1,
      failedSteps: 1,
      durationSec: 2.3,
      steps: [
        { index: 0, action: 'navigate', target: '/', passed: true, message: 'OK', durationMs: 300 },
        {
          index: 1,
          action: 'click',
          target: 'button[type="submit"]',
          passed: false,
          message: 'Element not found',
          durationMs: 2000,
        },
      ],
      consoleErrors: [
        { level: 'error', text: 'Uncaught ReferenceError', timestamp: '2026-12-27T10:00:00Z' },
      ],
      networkErrors: [
        {
          url: '/api/login',
          method: 'POST',
          status: 500,
          errorText: 'Server Error',
          responseBody: '  {"error":"boom\nline2"}  ',
          timestamp: '2026-12-27T10:00:01Z',
        },
      ],
      createdAt: '2026-12-27T10:00:02Z',
    };

    const prompt = buildFailureFocusPrompt(run);
    expect(prompt).toContain('Login Smoke');
    expect(prompt).toContain('Schritt 2 (click button[type="submit"]): Element not found');
    expect(prompt).toContain('[error] Uncaught ReferenceError');
    expect(prompt).toContain('POST 500 /api/login (Server Error) — Body: {"error":"boom line2"}');
  });

  it('resolves provider models with antigravity fallback and checks membership', () => {
    const providers: ProviderStatus[] = [
      {
        id: 'antigravity',
        name: 'Antigravity',
        binary: 'agy',
        found: true,
        flags: [],
        models: [],
      },
      {
        id: 'claude',
        name: 'Claude',
        binary: 'claude',
        found: true,
        flags: [],
        models: [{ id: 'claude-sonnet', label: 'Claude Sonnet' }],
      },
    ];

    expect(resolveQaAvailableModels(providers, '')).toEqual([]);
    expect(resolveQaAvailableModels(providers, 'antigravity')).toEqual([
      ...ANTIGRAVITY_FALLBACK_MODELS,
    ]);
    expect(resolveQaAvailableModels(providers, 'claude')).toEqual([
      { id: 'claude-sonnet', label: 'Claude Sonnet' },
    ]);
    expect(resolveQaAvailableModels(providers, 'unknown')).toEqual([]);

    expect(isQaModelInList(ANTIGRAVITY_FALLBACK_MODELS, '')).toBe(true);
    expect(isQaModelInList(ANTIGRAVITY_FALLBACK_MODELS, 'gemini-4-neon')).toBe(true);
    expect(isQaModelInList(ANTIGRAVITY_FALLBACK_MODELS, 'other-model')).toBe(false);
  });
});
