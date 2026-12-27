import { ZBadgeStatus, ZSegmentOption } from 'zenit-ui';
import {
  APIAuthConfig,
  APIAuthType,
  APIEnvironment,
  DeepSavedAPIRequest,
} from '../../core/devops-deep-api.service';
import {
  APIAssertionSpec,
  APIExecuteResponse,
  DiscoveredRoute,
  Job,
} from '../../core/models';

export type ExplorerTab = 'routes' | 'saved' | 'history';
export type RequestConfigTab = 'headers' | 'body' | 'assertions';
export type HttpMethod = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE' | 'HEAD' | 'OPTIONS';

export interface HeaderRow {
  id: number;
  key: string;
  value: string;
}

export interface EnvVarRow {
  id: number;
  key: string;
  value: string;
  isSecret: boolean;
}

export interface EnvVarRowUpdate {
  id: number;
  field: 'key' | 'value';
  value: string;
}

export interface EnvVarSecretUpdate {
  id: number;
  checked: boolean;
}

export interface HeaderRowUpdate {
  id: number;
  field: 'key' | 'value';
  value: string;
}

export interface HeaderPreset {
  key: string;
  value: string;
}

export interface AssertionRowUpdate {
  id: number;
  field: 'type' | 'target' | 'expected';
  value: string;
}

export interface AssertionPreset {
  type: APIAssertionSpec['type'];
  target?: string;
  expected?: string;
}

export interface ApiStudioAuthState {
  type: APIAuthType;
  token: string;
  username: string;
  password: string;
  headerName: string;
  apiKeyValue: string;
}

export type ApiStudioAuthField = Exclude<keyof ApiStudioAuthState, 'type'>;

export interface ApiStudioAuthFieldChange {
  field: ApiStudioAuthField;
  value: string;
}

export interface EnvironmentVarDisplay {
  key: string;
  value: string;
  displayValue: string;
  isSecret: boolean;
}

export interface HistoryRequestSnapshot {
  method: HttpMethod;
  url: string;
  name: string;
  group: string;
  headers: Record<string, string>;
  body: string;
  assertions: APIAssertionSpec[];
  auth: APIAuthConfig;
  environmentId: string;
  followRedirects: boolean;
  timeoutMs: number;
}

export interface AssertionRow {
  id: number;
  type: APIAssertionSpec['type'];
  target: string;
  expected: string;
}

export interface ActiveRouteSource {
  id: string;
  file: string;
  line: number;
  framework: string;
  handler?: string;
  path: string;
}

export interface AssertionTypeMeta {
  value: APIAssertionSpec['type'];
  label: string;
  needsTarget: boolean;
  targetLabel: string;
  targetPlaceholder: string;
  needsExpected: boolean;
  expectedLabel: string;
  expectedPlaceholder: string;
  hint: string;
}

export interface LaunchedDebugJob {
  job: Job;
  method: string;
  url: string;
  statusCode: number;
}

export interface KeyValuePair {
  key: string;
  value: string;
}

export const DEFAULT_TIMEOUT_MS = 15000;
export const MIN_TIMEOUT_MS = 500;
export const MAX_TIMEOUT_MS = 120000;
export const HISTORY_SNAPSHOT_LIMIT = 100;

export const ENV_PANEL_TITLE = 'Umgebungen ({{var}})';
export const ENV_SYNTAX_HINT =
  'Nutze {{var}} in URL, Headern, Auth & Body — Secrets bleiben maskiert.';
export const AUTH_VAR_HINT =
  'Unterstützt {{var}}-Platzhalter aus der aktiven Umgebung (z. B. {{token}}).';
export const BEARER_TOKEN_TEMPLATE = 'Bearer {{token}}';

export const HTTP_METHODS: readonly HttpMethod[] = [
  'GET',
  'POST',
  'PUT',
  'PATCH',
  'DELETE',
  'HEAD',
  'OPTIONS',
];

export const AUTH_TYPE_OPTIONS: readonly { value: APIAuthType; label: string }[] = [
  { value: 'none', label: 'Kein Auth' },
  { value: 'bearer', label: 'Bearer Token' },
  { value: 'basic', label: 'Basic Auth' },
  { value: 'api_key', label: 'API Key' },
];

export const ENV_SECRET_KEY_RE =
  /(token|secret|key|pass|pwd|auth|credential|dsn|database_url|private|cookie|jwt|cert|webhook)/i;

export const ROUTE_METHOD_FILTERS: readonly { value: string; label: string }[] = [
  { value: 'ALL', label: 'Alle Methoden' },
  { value: 'GET', label: 'GET' },
  { value: 'POST', label: 'POST' },
  { value: 'PUT', label: 'PUT' },
  { value: 'PATCH', label: 'PATCH' },
  { value: 'DELETE', label: 'DELETE' },
  { value: 'ANY', label: 'ANY' },
];

export const ASSERTION_TYPES: readonly AssertionTypeMeta[] = [
  {
    value: 'status_2xx',
    label: 'Status ist 2xx (Erfolg)',
    needsTarget: false,
    targetLabel: '',
    targetPlaceholder: '',
    needsExpected: false,
    expectedLabel: '',
    expectedPlaceholder: '',
    hint: 'Prüft, ob der HTTP-Statuscode im Bereich 200 bis 299 liegt.',
  },
  {
    value: 'status_eq',
    label: 'Status-Code gleich',
    needsTarget: false,
    targetLabel: '',
    targetPlaceholder: '',
    needsExpected: true,
    expectedLabel: 'Erwarteter Status',
    expectedPlaceholder: 'z. B. 200',
    hint: 'Vergleicht den exakten HTTP-Statuscode.',
  },
  {
    value: 'body_contains',
    label: 'Body enthält Text',
    needsTarget: false,
    targetLabel: '',
    targetPlaceholder: '',
    needsExpected: true,
    expectedLabel: 'Gesuchter Text',
    expectedPlaceholder: 'z. B. "status":"ok"',
    hint: 'Prüft, ob der Response-Body die Zeichenkette enthält.',
  },
  {
    value: 'json_field_eq',
    label: 'JSON-Feld gleich',
    needsTarget: true,
    targetLabel: 'JSON-Pfad',
    targetPlaceholder: 'z. B. data.status oder items.0.id',
    needsExpected: true,
    expectedLabel: 'Erwarteter Wert',
    expectedPlaceholder: 'z. B. active',
    hint: 'Liest einen Punkt-Pfad im JSON-Body und vergleicht ihn als Text.',
  },
  {
    value: 'latency_lt_ms',
    label: 'Latenz unter (ms)',
    needsTarget: false,
    targetLabel: '',
    targetPlaceholder: '',
    needsExpected: true,
    expectedLabel: 'Max. Latenz (ms)',
    expectedPlaceholder: 'z. B. 500',
    hint: 'Prüft, ob die Antwortzeit unter dem Schwellwert in ms bleibt.',
  },
  {
    value: 'header_exists',
    label: 'Response-Header vorhanden',
    needsTarget: true,
    targetLabel: 'Header-Name',
    targetPlaceholder: 'z. B. Content-Type',
    needsExpected: false,
    expectedLabel: '',
    expectedPlaceholder: '',
    hint: 'Prüft case-insensitiv, ob der Header in der Antwort existiert.',
  },
];

const numberFmt = new Intl.NumberFormat('de-DE');

export function defaultAuthState(): ApiStudioAuthState {
  return {
    type: 'none',
    token: '',
    username: '',
    password: '',
    headerName: 'X-API-Key',
    apiKeyValue: '',
  };
}

export function normalizeMethod(method: string): string {
  return (method || 'GET').trim().toUpperCase();
}

export function toValidHttpMethod(raw: string): HttpMethod {
  const upper = normalizeMethod(raw);
  if ((HTTP_METHODS as readonly string[]).includes(upper)) {
    return upper as HttpMethod;
  }
  return 'GET';
}

export function methodSupportsBody(method: HttpMethod): boolean {
  return method === 'POST' || method === 'PUT' || method === 'PATCH' || method === 'DELETE';
}

export function methodBadgeStatus(method: string): ZBadgeStatus {
  switch (normalizeMethod(method)) {
    case 'GET':
    case 'HEAD':
    case 'OPTIONS':
      return 'info';
    case 'POST':
      return 'success';
    case 'PUT':
    case 'PATCH':
      return 'warning';
    case 'DELETE':
      return 'danger';
    default:
      return 'neutral';
  }
}

export function httpStatusBadge(statusCode: number, error?: string): ZBadgeStatus {
  if (error || statusCode <= 0 || statusCode >= 500) return 'danger';
  if (statusCode >= 400) return 'warning';
  if (statusCode >= 300) return 'info';
  if (statusCode >= 200) return 'success';
  return 'neutral';
}

export function responseStatusLabel(res: APIExecuteResponse): string {
  if (res.error && res.statusCode <= 0) {
    return 'Fehler';
  }
  return res.statusText ? `${res.statusCode} ${res.statusText}` : `HTTP ${res.statusCode}`;
}

export function getAssertionMeta(type: string): AssertionTypeMeta {
  return ASSERTION_TYPES.find((a) => a.value === type) ?? ASSERTION_TYPES[0];
}

export function formatAssertionSpecLabel(spec: APIAssertionSpec): string {
  const meta = getAssertionMeta(spec.type);
  if (spec.target && spec.expected) {
    return `${meta.label}: ${spec.target} = ${spec.expected}`;
  }
  if (spec.target) {
    return `${meta.label}: ${spec.target}`;
  }
  if (spec.expected) {
    return `${meta.label}: ${spec.expected}`;
  }
  return meta.label;
}

export function formatApiStudioNum(value: number): string {
  return numberFmt.format(Number.isFinite(value) ? value : 0);
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1).replace('.', ',')} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2).replace('.', ',')} MB`;
}

export function formatApiStudioTime(iso?: string): string {
  if (!iso) return '—';
  const dt = new Date(iso);
  if (Number.isNaN(dt.getTime())) return iso;
  return dt.toLocaleTimeString('de-DE', {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}

export function joinBaseAndPath(base: string, path: string): string {
  const trimmedPath = (path ?? '').trim();
  if (/^https?:\/\//i.test(trimmedPath)) {
    return trimmedPath;
  }
  const trimmedBase = (base ?? '').trim().replace(/\/+$/, '');
  if (!trimmedBase) {
    return trimmedPath;
  }
  if (!trimmedPath) {
    return trimmedBase;
  }
  return trimmedPath.startsWith('/') ? `${trimmedBase}${trimmedPath}` : `${trimmedBase}/${trimmedPath}`;
}

export function deriveDefaultRequestName(method: string, url: string): string {
  try {
    const parsed = new URL(url);
    return `${method} ${parsed.pathname || '/'}`;
  } catch {
    return `${method} ${url.slice(0, 48)}`;
  }
}

export function toValidAuthType(raw?: string): APIAuthType {
  switch ((raw ?? '').trim().toLowerCase()) {
    case 'bearer':
      return 'bearer';
    case 'basic':
      return 'basic';
    case 'api_key':
      return 'api_key';
    default:
      return 'none';
  }
}

export function authLabel(raw?: string): string {
  const found = AUTH_TYPE_OPTIONS.find((o) => o.value === toValidAuthType(raw));
  return found ? found.label : 'Kein Auth';
}

export function isTemplateRef(value: string): boolean {
  return /\{\{\s*[A-Za-z_][A-Za-z0-9_.-]*\s*\}\}/.test(value ?? '');
}

export function looksMasked(value: string): boolean {
  const v = (value ?? '').trim();
  return v === '[REDACTED]' || v.includes('••••') || v.includes('***');
}

export function isSecretEnvEntry(
  secretKeys: ReadonlySet<string> | undefined,
  key: string,
  value: string,
): boolean {
  if (secretKeys?.has(key)) return true;
  if (looksMasked(value)) return true;
  return ENV_SECRET_KEY_RE.test(key);
}

export function buildEnvironmentVarDisplays(
  env: APIEnvironment | null,
  secretKeys?: ReadonlySet<string>,
): EnvironmentVarDisplay[] {
  if (!env || !env.variables) return [];
  return Object.entries(env.variables)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([key, value]) => {
      const isSecret = isSecretEnvEntry(secretKeys, key, value);
      const displayValue = isSecret
        ? looksMasked(value)
          ? value
          : '••••'
        : value.length > 32
          ? value.slice(0, 32) + '…'
          : value;
      return { key, value, displayValue, isSecret };
    });
}

export function formatVarPlaceholder(key: string): string {
  return '{{' + key + '}}';
}

export function objectKeysCount(obj?: Record<string, string>): number {
  return obj ? Object.keys(obj).length : 0;
}

export function applyEnvVarRowUpdate(
  rows: readonly EnvVarRow[],
  id: number,
  field: 'key' | 'value',
  value: string,
): EnvVarRow[] {
  return rows.map((r) => {
    if (r.id !== id) return r;
    if (field === 'key') {
      const autoSecret = !r.isSecret && ENV_SECRET_KEY_RE.test(value.trim());
      return { ...r, key: value, isSecret: r.isSecret || autoSecret };
    }
    return { ...r, value };
  });
}

export function collectEnvVariables(rows: readonly EnvVarRow[]): {
  variables: Record<string, string>;
  secretKeys: Set<string>;
} {
  const variables: Record<string, string> = {};
  const secretKeys = new Set<string>();
  for (const row of rows) {
    const k = row.key.trim();
    if (!k) continue;
    variables[k] = row.value;
    if (row.isSecret) {
      secretKeys.add(k);
    }
  }
  return { variables, secretKeys };
}

export function clampTimeoutMs(value: unknown): number | null {
  const parsed = Number(value);
  if (!Number.isFinite(parsed) || parsed <= 0) {
    return null;
  }
  return Math.min(MAX_TIMEOUT_MS, Math.max(MIN_TIMEOUT_MS, Math.round(parsed)));
}

export function collectHeadersMap(rows: readonly HeaderRow[]): Record<string, string> {
  const result: Record<string, string> = {};
  for (const row of rows) {
    const key = row.key.trim();
    if (key) {
      result[key] = row.value;
    }
  }
  return result;
}

export function collectAssertionSpecs(rows: readonly AssertionRow[]): APIAssertionSpec[] {
  return rows.map((row) => {
    const meta = getAssertionMeta(row.type);
    const spec: APIAssertionSpec = { type: row.type };
    if (meta.needsTarget && row.target.trim()) {
      spec.target = row.target.trim();
    }
    if (meta.needsExpected && row.expected.trim()) {
      spec.expected = row.expected.trim();
    }
    return spec;
  });
}

export function buildAuthConfig(auth: ApiStudioAuthState): APIAuthConfig | undefined {
  if (auth.type === 'none') return undefined;
  if (auth.type === 'bearer') {
    return { type: 'bearer', token: auth.token };
  }
  if (auth.type === 'basic') {
    return {
      type: 'basic',
      username: auth.username,
      password: auth.password,
    };
  }
  return {
    type: 'api_key',
    headerName: auth.headerName.trim() || 'X-API-Key',
    value: auth.apiKeyValue,
  };
}

export function authStateFromConfig(auth?: APIAuthConfig): ApiStudioAuthState {
  const type = toValidAuthType(auth?.type);
  return {
    type,
    token: type === 'bearer' ? (auth?.token ?? '') : '',
    username: type === 'basic' ? (auth?.username ?? '') : '',
    password: type === 'basic' ? (auth?.password ?? '') : '',
    headerName: type === 'api_key' ? (auth?.headerName?.trim() || 'X-API-Key') : 'X-API-Key',
    apiKeyValue: type === 'api_key' ? (auth?.value ?? '') : '',
  };
}

export function filterRoutes(
  routes: readonly DiscoveredRoute[],
  rawQuery: string,
  methodFilter: string,
): DiscoveredRoute[] {
  const query = rawQuery.trim().toLowerCase();
  return routes.filter((route) => {
    if (methodFilter !== 'ALL' && normalizeMethod(route.method) !== methodFilter) {
      return false;
    }
    if (!query) return true;
    const hay =
      `${route.method} ${route.path} ${route.framework} ${route.file} ${route.handler ?? ''} ${route.layerName ?? ''} ${route.description ?? ''}`.toLowerCase();
    return hay.includes(query);
  });
}

export function filterSavedRequests(
  saved: readonly DeepSavedAPIRequest[],
  rawQuery: string,
): DeepSavedAPIRequest[] {
  const query = rawQuery.trim().toLowerCase();
  if (!query) return [...saved];
  return saved.filter((req) => {
    const hay = `${req.name} ${req.method} ${req.url} ${req.group ?? ''}`.toLowerCase();
    return hay.includes(query);
  });
}

export function canPrettyPrintBody(res: APIExecuteResponse | null): boolean {
  if (!res || !res.body) return false;
  if (res.isJson) return true;
  const trimmed = res.body.trim();
  return (
    (trimmed.startsWith('{') && trimmed.endsWith('}')) ||
    (trimmed.startsWith('[') && trimmed.endsWith(']'))
  );
}

export function formatResponseBody(
  res: APIExecuteResponse | null,
  prettyPrint: boolean,
): string {
  if (!res?.body) return '';
  if (!prettyPrint) return res.body;
  if (!canPrettyPrintBody(res)) return res.body;
  try {
    return JSON.stringify(JSON.parse(res.body), null, 2);
  } catch {
    return res.body;
  }
}

export function sortResponseHeaders(headers?: Record<string, string>): KeyValuePair[] {
  if (!headers) return [];
  return Object.entries(headers)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([key, value]) => ({ key, value }));
}

export function buildAiDebugFocusParts(manualFocus: string, res: APIExecuteResponse): string[] {
  const focusParts: string[] = [];
  const trimmedManual = manualFocus.trim();
  if (trimmedManual) {
    focusParts.push(trimmedManual);
  }
  const failedAssertions = (res.assertions ?? []).filter((a) => !a.passed);
  if (failedAssertions.length > 0) {
    const summary = failedAssertions
      .map((a) => `- ${formatAssertionSpecLabel(a.spec)}: ${a.message || a.actual}`)
      .join('\n');
    focusParts.push(`Fehlgeschlagene Assertions:\n${summary}`);
  }
  if (res.error) {
    focusParts.push(`Netzwerk-/Laufzeitfehler: ${res.error}`);
  }
  return focusParts;
}

export function buildExplorerTabOptions(
  routesCount: number,
  savedCount: number,
  historyCount: number,
): readonly ZSegmentOption[] {
  return [
    { value: 'routes', label: `Routen (${routesCount})` },
    { value: 'saved', label: `Gespeichert (${savedCount})` },
    { value: 'history', label: `Verlauf (${historyCount})` },
  ];
}

export function buildRequestTabOptions(
  activeHeadersCount: number,
  hasBody: boolean,
  assertionsCount: number,
): readonly ZSegmentOption[] {
  return [
    { value: 'headers', label: `Header (${activeHeadersCount})` },
    { value: 'body', label: hasBody ? 'Body •' : 'Body' },
    { value: 'assertions', label: `Assertions (${assertionsCount})` },
  ];
}
