import { describe, expect, it } from 'vitest';
import { APIEnvironment, DeepSavedAPIRequest } from '../../core/devops-deep-api.service';
import { APIExecuteResponse, DiscoveredRoute } from '../../core/models';
import {
  applyEnvVarRowUpdate,
  authLabel,
  authStateFromConfig,
  buildAiDebugFocusParts,
  buildAuthConfig,
  buildEnvironmentVarDisplays,
  buildExplorerTabOptions,
  buildRequestTabOptions,
  canPrettyPrintBody,
  clampTimeoutMs,
  collectAssertionSpecs,
  collectEnvVariables,
  collectHeadersMap,
  defaultAuthState,
  deriveDefaultRequestName,
  filterRoutes,
  filterSavedRequests,
  formatApiStudioNum,
  formatApiStudioTime,
  formatAssertionSpecLabel,
  formatBytes,
  formatResponseBody,
  formatVarPlaceholder,
  getAssertionMeta,
  httpStatusBadge,
  isSecretEnvEntry,
  isTemplateRef,
  joinBaseAndPath,
  looksMasked,
  methodBadgeStatus,
  methodSupportsBody,
  normalizeMethod,
  objectKeysCount,
  responseStatusLabel,
  sortResponseHeaders,
  toValidAuthType,
  toValidHttpMethod,
} from './api-studio-ui.util';

describe('api-studio-ui.util', () => {
  describe('HTTP methods & status badges', () => {
    it('normalizes and validates HTTP methods', () => {
      expect(normalizeMethod('  post ')).toBe('POST');
      expect(normalizeMethod('')).toBe('GET');
      expect(toValidHttpMethod('patch')).toBe('PATCH');
      expect(toValidHttpMethod('UNKNOWN')).toBe('GET');
    });

    it('detects methods that support request bodies', () => {
      expect(methodSupportsBody('POST')).toBe(true);
      expect(methodSupportsBody('PUT')).toBe(true);
      expect(methodSupportsBody('PATCH')).toBe(true);
      expect(methodSupportsBody('DELETE')).toBe(true);
      expect(methodSupportsBody('GET')).toBe(false);
      expect(methodSupportsBody('HEAD')).toBe(false);
      expect(methodSupportsBody('OPTIONS')).toBe(false);
    });

    it('maps methods and HTTP statuses to badge statuses', () => {
      expect(methodBadgeStatus('GET')).toBe('info');
      expect(methodBadgeStatus('HEAD')).toBe('info');
      expect(methodBadgeStatus('OPTIONS')).toBe('info');
      expect(methodBadgeStatus('POST')).toBe('success');
      expect(methodBadgeStatus('PUT')).toBe('warning');
      expect(methodBadgeStatus('PATCH')).toBe('warning');
      expect(methodBadgeStatus('DELETE')).toBe('danger');
      expect(methodBadgeStatus('ANY')).toBe('neutral');

      expect(httpStatusBadge(200)).toBe('success');
      expect(httpStatusBadge(302)).toBe('info');
      expect(httpStatusBadge(404)).toBe('warning');
      expect(httpStatusBadge(500)).toBe('danger');
      expect(httpStatusBadge(0)).toBe('danger');
      expect(httpStatusBadge(200, 'timeout')).toBe('danger');
      expect(httpStatusBadge(101)).toBe('neutral');
    });

    it('formats response status label', () => {
      const base: APIExecuteResponse = {
        id: '1',
        method: 'GET',
        url: 'http://localhost:8080/health',
        statusCode: 200,
        statusText: 'OK',
        latencyMs: 12,
        sizeBytes: 24,
        headers: {},
        body: '{}',
        bodyTruncated: false,
        isJson: true,
        allPassed: true,
        assertions: [],
        timestamp: '2026-12-27T10:00:00Z',
      };
      expect(responseStatusLabel(base)).toBe('200 OK');
      expect(responseStatusLabel({ ...base, statusText: '' })).toBe('HTTP 200');
      expect(responseStatusLabel({ ...base, statusCode: 0, error: 'conn refused' })).toBe('Fehler');
    });
  });

  describe('URLs, names, timeout, and formatting', () => {
    it('joins base URL and relative or absolute paths', () => {
      expect(joinBaseAndPath('http://localhost:8080/', '/api/v1/users')).toBe(
        'http://localhost:8080/api/v1/users',
      );
      expect(joinBaseAndPath('http://localhost:8080', 'api/v1/users')).toBe(
        'http://localhost:8080/api/v1/users',
      );
      expect(joinBaseAndPath('http://localhost:8080', 'https://example.org/test')).toBe(
        'https://example.org/test',
      );
      expect(joinBaseAndPath('', '/health')).toBe('/health');
      expect(joinBaseAndPath('http://localhost:8080/', '')).toBe('http://localhost:8080');
    });

    it('derives default request names from URL pathname or fallback', () => {
      expect(deriveDefaultRequestName('GET', 'http://localhost:8080/api/health?verbose=1')).toBe(
        'GET /api/health',
      );
      expect(deriveDefaultRequestName('POST', 'http://localhost:8080')).toBe('POST /');
      expect(deriveDefaultRequestName('GET', '{{baseUrl}}/items')).toBe('GET {{baseUrl}}/items');
    });

    it('clamps timeouts within allowed bounds and ignores invalid input', () => {
      expect(clampTimeoutMs(100)).toBe(500);
      expect(clampTimeoutMs(250000)).toBe(120000);
      expect(clampTimeoutMs('1500.4')).toBe(1500);
      expect(clampTimeoutMs(0)).toBeNull();
      expect(clampTimeoutMs(-100)).toBeNull();
      expect(clampTimeoutMs('abc')).toBeNull();
    });

    it('formats numbers, bytes, and timestamps for de-DE locale', () => {
      expect(formatApiStudioNum(1234)).toBe('1.234');
      expect(formatApiStudioNum(Number.NaN)).toBe('0');
      expect(formatBytes(0)).toBe('0 B');
      expect(formatBytes(-5)).toBe('0 B');
      expect(formatBytes(512)).toBe('512 B');
      expect(formatBytes(2048)).toBe('2,0 KB');
      expect(formatBytes(2 * 1024 * 1024)).toBe('2,00 MB');
      expect(formatApiStudioTime(undefined)).toBe('—');
      expect(formatApiStudioTime('not-a-date')).toBe('not-a-date');
      expect(formatApiStudioTime('2026-12-27T10:15:30Z')).toMatch(/^\d{2}:\d{2}:\d{2}$/);
    });
  });

  describe('Auth helpers', () => {
    it('validates auth types and labels', () => {
      expect(toValidAuthType('BEARER')).toBe('bearer');
      expect(toValidAuthType('basic')).toBe('basic');
      expect(toValidAuthType('api_key')).toBe('api_key');
      expect(toValidAuthType('invalid')).toBe('none');
      expect(authLabel('bearer')).toBe('Bearer Token');
      expect(authLabel('basic')).toBe('Basic Auth');
      expect(authLabel('api_key')).toBe('API Key');
      expect(authLabel(undefined)).toBe('Kein Auth');
    });

    it('round-trips auth state and config with defaults', () => {
      expect(buildAuthConfig(defaultAuthState())).toBeUndefined();
      expect(buildAuthConfig({ ...defaultAuthState(), type: 'bearer', token: '{{token}}' })).toEqual({
        type: 'bearer',
        token: '{{token}}',
      });
      expect(
        buildAuthConfig({
          ...defaultAuthState(),
          type: 'basic',
          username: 'alice',
          password: 'secret',
        }),
      ).toEqual({
        type: 'basic',
        username: 'alice',
        password: 'secret',
      });
      expect(
        buildAuthConfig({
          ...defaultAuthState(),
          type: 'api_key',
          headerName: '   ',
          apiKeyValue: 'abc',
        }),
      ).toEqual({
        type: 'api_key',
        headerName: 'X-API-Key',
        value: 'abc',
      });

      const restored = authStateFromConfig({ type: 'bearer', token: 'tok' });
      expect(restored.type).toBe('bearer');
      expect(restored.token).toBe('tok');
      expect(restored.headerName).toBe('X-API-Key');
    });

    it('detects template references', () => {
      expect(isTemplateRef('{{token}}')).toBe(true);
      expect(isTemplateRef('Bearer {{ api.key_1 }}')).toBe(true);
      expect(isTemplateRef('plain-secret')).toBe(false);
    });
  });

  describe('Environment variables & secrets', () => {
    it('detects masked and secret values', () => {
      expect(looksMasked('[REDACTED]')).toBe(true);
      expect(looksMasked('••••')).toBe(true);
      expect(looksMasked('abc***')).toBe(true);
      expect(looksMasked('http://localhost')).toBe(false);

      expect(isSecretEnvEntry(new Set(['custom']), 'custom', 'val')).toBe(true);
      expect(isSecretEnvEntry(undefined, 'apiToken', 'abc')).toBe(true);
      expect(isSecretEnvEntry(undefined, 'baseUrl', '[REDACTED]')).toBe(true);
      expect(isSecretEnvEntry(undefined, 'baseUrl', 'http://localhost')).toBe(false);
    });

    it('builds sorted environment displays with masking and truncation', () => {
      const env: APIEnvironment = {
        id: 'env-1',
        name: 'Staging',
        variables: {
          baseUrl: 'https://staging.example.org/api/v1/with/a/very/long/prefix',
          token: 'raw-secret',
          maskedKey: '[REDACTED]',
        },
        updatedAt: '2026-12-27T10:00:00Z',
      };
      const displays = buildEnvironmentVarDisplays(env);
      expect(displays.map((d) => d.key)).toEqual(['baseUrl', 'maskedKey', 'token']);
      expect(displays[0].isSecret).toBe(false);
      expect(displays[0].displayValue.endsWith('…')).toBe(true);
      expect(displays[1].displayValue).toBe('[REDACTED]');
      expect(displays[2].displayValue).toBe('••••');
      expect(formatVarPlaceholder('token')).toBe('{{token}}');
      expect(objectKeysCount(env.variables)).toBe(3);
      expect(objectKeysCount(undefined)).toBe(0);
    });

    it('auto-marks secret keys on edit and collects trimmed non-empty vars', () => {
      const updated = applyEnvVarRowUpdate(
        [{ id: 1, key: '', value: 'v', isSecret: false }],
        1,
        'key',
        'jwtSecret',
      );
      expect(updated[0].isSecret).toBe(true);
      const collected = collectEnvVariables([
        ...updated,
        { id: 2, key: '   ', value: 'ignored', isSecret: false },
        { id: 3, key: ' baseUrl ', value: 'http://localhost:8080', isSecret: false },
      ]);
      expect(collected.variables).toEqual({
        jwtSecret: 'v',
        baseUrl: 'http://localhost:8080',
      });
      expect(Array.from(collected.secretKeys)).toEqual(['jwtSecret']);
    });
  });

  describe('Headers, assertions, filtering, and response helpers', () => {
    it('collects trimmed headers and assertion specs', () => {
      expect(
        collectHeadersMap([
          { id: 1, key: ' Accept ', value: 'application/json' },
          { id: 2, key: '   ', value: 'ignored' },
        ]),
      ).toEqual({ Accept: 'application/json' });

      expect(
        collectAssertionSpecs([
          { id: 1, type: 'status_2xx', target: 'ignored', expected: 'ignored' },
          { id: 2, type: 'json_field_eq', target: ' data.ok ', expected: ' true ' },
          { id: 3, type: 'header_exists', target: ' Content-Type ', expected: 'ignored' },
        ]),
      ).toEqual([
        { type: 'status_2xx' },
        { type: 'json_field_eq', target: 'data.ok', expected: 'true' },
        { type: 'header_exists', target: 'Content-Type' },
      ]);
    });

    it('formats assertion metadata and labels', () => {
      expect(getAssertionMeta('unknown').value).toBe('status_2xx');
      expect(formatAssertionSpecLabel({ type: 'status_2xx' })).toBe('Status ist 2xx (Erfolg)');
      expect(formatAssertionSpecLabel({ type: 'status_eq', expected: '201' })).toBe(
        'Status-Code gleich: 201',
      );
      expect(formatAssertionSpecLabel({ type: 'header_exists', target: 'X-Req-Id' })).toBe(
        'Response-Header vorhanden: X-Req-Id',
      );
      expect(
        formatAssertionSpecLabel({ type: 'json_field_eq', target: 'data.id', expected: '42' }),
      ).toBe('JSON-Feld gleich: data.id = 42');
    });

    it('filters routes and saved requests', () => {
      const routes: DiscoveredRoute[] = [
        {
          id: 'r1',
          method: 'GET',
          path: '/api/health',
          framework: 'net/http',
          file: 'internal/server/health.go',
          line: 12,
          handler: 'handleHealth',
        },
        {
          id: 'r2',
          method: 'POST',
          path: '/api/users',
          framework: 'chi',
          file: 'internal/server/users.go',
          line: 44,
        },
      ];
      expect(filterRoutes(routes, '', 'ALL')).toHaveLength(2);
      expect(filterRoutes(routes, '', 'POST').map((r) => r.id)).toEqual(['r2']);
      expect(filterRoutes(routes, 'handlehealth', 'ALL').map((r) => r.id)).toEqual(['r1']);

      const saved: DeepSavedAPIRequest[] = [
        {
          id: 's1',
          name: 'Health Check',
          group: 'Core',
          method: 'GET',
          url: 'http://localhost:8080/api/health',
          headers: {},
          assertions: [],
          updatedAt: '2026-12-27T10:00:00Z',
        },
        {
          id: 's2',
          name: 'Create User',
          group: 'Admin',
          method: 'POST',
          url: 'http://localhost:8080/api/users',
          headers: {},
          assertions: [],
          updatedAt: '2026-12-27T10:00:00Z',
        },
      ];
      expect(filterSavedRequests(saved, 'admin').map((s) => s.id)).toEqual(['s2']);
      expect(filterSavedRequests(saved, '')).toHaveLength(2);
    });

    it('pretty-prints JSON response bodies, sorts headers, and builds AI debug focus', () => {
      const res: APIExecuteResponse = {
        id: 'h1',
        method: 'POST',
        url: 'http://localhost:8080/api/users',
        statusCode: 422,
        statusText: 'Unprocessable Entity',
        latencyMs: 55,
        sizeBytes: 30,
        headers: { 'X-B': '2', 'A-Header': '1' },
        body: '{"ok":false}',
        bodyTruncated: false,
        isJson: false,
        allPassed: false,
        error: 'Validation failed',
        assertions: [
          {
            spec: { type: 'status_2xx' },
            passed: false,
            actual: '422',
            message: 'Erwartet 2xx',
          },
        ],
        timestamp: '2026-12-27T10:00:00Z',
      };
      expect(canPrettyPrintBody(res)).toBe(true);
      expect(formatResponseBody(res, true)).toBe('{\n  "ok": false\n}');
      expect(formatResponseBody(res, false)).toBe('{"ok":false}');
      expect(formatResponseBody({ ...res, body: '{broken' }, true)).toBe('{broken');
      expect(sortResponseHeaders(res.headers)).toEqual([
        { key: 'A-Header', value: '1' },
        { key: 'X-B', value: '2' },
      ]);
      expect(buildAiDebugFocusParts('Check handler', res)).toEqual([
        'Check handler',
        'Fehlgeschlagene Assertions:\n- Status ist 2xx (Erfolg): Erwartet 2xx',
        'Netzwerk-/Laufzeitfehler: Validation failed',
      ]);
    });

    it('builds segment tab options', () => {
      expect(buildExplorerTabOptions(5, 2, 10)).toEqual([
        { value: 'routes', label: 'Routen (5)' },
        { value: 'saved', label: 'Gespeichert (2)' },
        { value: 'history', label: 'Verlauf (10)' },
      ]);
      expect(buildRequestTabOptions(2, true, 1)).toEqual([
        { value: 'headers', label: 'Header (2)' },
        { value: 'body', label: 'Body •' },
        { value: 'assertions', label: 'Assertions (1)' },
      ]);
      expect(buildRequestTabOptions(0, false, 0)[1]).toEqual({ value: 'body', label: 'Body' });
    });
  });
});
