import { ZBadgeStatus, ZSegmentOption } from 'zenit-ui';
import {
  DeepBrowserNetworkError,
  DeepBrowserTestRunResult,
} from '../../core/devops-deep-api.service';
import {
  BrowserAuditFinding,
  BrowserInteractiveElement,
  BrowserTestStep,
  ModelOption,
  ProviderStatus,
} from '../../core/models';

export type BrowserHubTab = 'live' | 'tests' | 'audit' | 'qa-agent';
export type DevToolsSubTab = 'dom' | 'console' | 'network';
export type AuditSeverityFilter = 'all' | 'critical' | 'warning' | 'info';
export type ViewportPresetId = 'desktop' | 'tablet' | 'mobile';
export type BrowserStepAction = BrowserTestStep['action'];
export type AuditGradeTone = 'success' | 'info' | 'warning' | 'danger';

export interface ViewportPreset {
  id: ViewportPresetId;
  label: string;
  width: number;
  height: number;
}

export interface StepActionMeta {
  action: BrowserStepAction;
  label: string;
  targetPlaceholder: string;
  valuePlaceholder: string;
  needsTarget: boolean;
  needsValue: boolean;
}

export interface MCPBrowserToolDoc {
  name: string;
  summary: string;
}

export interface EffortOption {
  value: string;
  label: string;
}

export interface AuditFindingCounts {
  critical: number;
  warning: number;
  info: number;
}

export const DEFAULT_BROWSER_URL = 'http://127.0.0.1:4200';

export const DEFAULT_SCENARIO_STEPS: readonly BrowserTestStep[] = [
  { action: 'navigate', target: '/' },
  { action: 'wait', value: '800' },
  { action: 'assert_no_console_errors' },
  { action: 'assert_no_network_errors' },
  { action: 'screenshot' },
];

export const MAIN_TAB_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'live', label: 'Live-Browser & DevTools' },
  { value: 'tests', label: 'E2E Browser-Tests' },
  { value: 'audit', label: 'A11y & Perf Audit' },
  { value: 'qa-agent', label: 'Autonomer Browser-Test-Agent (qa-browser)' },
];

export const QUICK_URLS: readonly string[] = [
  'http://127.0.0.1:3333',
  'http://127.0.0.1:4200',
  'http://127.0.0.1:3000',
  'http://127.0.0.1:8080',
];

export const VIEWPORT_PRESETS: readonly ViewportPreset[] = [
  { id: 'desktop', label: 'Desktop 1440×900', width: 1440, height: 900 },
  { id: 'tablet', label: 'Tablet 768×1024', width: 768, height: 1024 },
  { id: 'mobile', label: 'Mobile 390×844', width: 390, height: 844 },
];

export const STEP_ACTION_META: readonly StepActionMeta[] = [
  {
    action: 'navigate',
    label: 'navigate — Seite öffnen',
    targetPlaceholder: 'Pfad oder URL, z. B. / oder /login',
    valuePlaceholder: 'Optional',
    needsTarget: true,
    needsValue: false,
  },
  {
    action: 'wait',
    label: 'wait — Warten (ms oder Selektor)',
    targetPlaceholder: 'Optional: CSS-Selektor',
    valuePlaceholder: 'Wartezeit in ms, z. B. 800',
    needsTarget: false,
    needsValue: true,
  },
  {
    action: 'click',
    label: 'click — Element klicken',
    targetPlaceholder: 'CSS-Selektor oder Text, z. B. button[type="submit"]',
    valuePlaceholder: 'Optional',
    needsTarget: true,
    needsValue: false,
  },
  {
    action: 'type',
    label: 'type — Text eingeben',
    targetPlaceholder: 'CSS-Selektor, z. B. input[name="email"]',
    valuePlaceholder: 'Einzugebender Text',
    needsTarget: true,
    needsValue: true,
  },
  {
    action: 'assert_text',
    label: 'assert_text — Text prüfen',
    targetPlaceholder: 'Optional: CSS-Selektor (leer = gesamte Seite)',
    valuePlaceholder: 'Erwarteter Text auf der Seite',
    needsTarget: false,
    needsValue: true,
  },
  {
    action: 'assert_selector',
    label: 'assert_selector — Element prüfen',
    targetPlaceholder: 'CSS-Selektor, z. B. main, [data-testid="dashboard"]',
    valuePlaceholder: 'Optional',
    needsTarget: true,
    needsValue: false,
  },
  {
    action: 'assert_no_console_errors',
    label: 'assert_no_console_errors — Keine Console-Fehler',
    targetPlaceholder: 'Keine Angabe nötig',
    valuePlaceholder: 'Keine Angabe nötig',
    needsTarget: false,
    needsValue: false,
  },
  {
    action: 'assert_no_network_errors',
    label: 'assert_no_network_errors — Keine 4xx/5xx-Fehler',
    targetPlaceholder: 'Keine Angabe nötig',
    valuePlaceholder: 'Keine Angabe nötig',
    needsTarget: false,
    needsValue: false,
  },
  {
    action: 'screenshot',
    label: 'screenshot — Screenshot aufnehmen',
    targetPlaceholder: 'Optional: Bezeichnung',
    valuePlaceholder: 'Optional: full',
    needsTarget: false,
    needsValue: false,
  },
  {
    action: 'eval',
    label: 'eval — JavaScript ausführen',
    targetPlaceholder: 'Optional',
    valuePlaceholder: 'JS-Ausdruck, z. B. document.title',
    needsTarget: false,
    needsValue: true,
  },
  {
    action: 'viewport',
    label: 'viewport — Viewport ändern',
    targetPlaceholder: 'Breite×Höhe, z. B. 390x844',
    valuePlaceholder: 'Optional: 390x844',
    needsTarget: true,
    needsValue: false,
  },
];

export const QA_FOCUS_CHIPS: readonly string[] = [
  'Login & Hauptnavigation prüfen',
  'Alle Formulare & Validierungen testen',
  'Responsive Layout Desktop + Mobile prüfen',
  'API- & Console-Fehler jagen und fixen',
];

export const MCP_BROWSER_TOOLS: readonly MCPBrowserToolDoc[] = [
  { name: 'zenit_browser_navigate', summary: 'URL laden & Viewport steuern' },
  { name: 'zenit_browser_dom', summary: 'Interaktive Elemente & Seitenstruktur lesen' },
  { name: 'zenit_browser_click', summary: 'Elemente per Selektor oder Text klicken' },
  { name: 'zenit_browser_type', summary: 'Formularfelder befüllen' },
  { name: 'zenit_browser_eval', summary: 'JavaScript live im Seitenkontext ausführen' },
  { name: 'zenit_browser_screenshot', summary: 'Sichtbereich oder Full-Page erfassen' },
  { name: 'zenit_browser_console', summary: 'Console-Logs & JS-Exceptions auslesen' },
  { name: 'zenit_browser_network', summary: '4xx/5xx & fehlgeschlagene Requests prüfen' },
  { name: 'zenit_browser_test', summary: 'Mehrstufige E2E-Szenarien automatisch ausführen' },
  {
    name: 'zenit_browser_audit',
    summary: 'Barrierefreiheit (A11y), Performance & DOM-Hygiene (Note A–F) prüfen',
  },
];

export const ANTIGRAVITY_FALLBACK_MODELS: readonly ModelOption[] = [
  { id: 'gemini-4-neon', label: 'Gemini 4 Neon', tier: 'Planner' },
  { id: 'gemini-4-hydrogen', label: 'Gemini 4 Hydrogen', tier: 'Fast 4x' },
];

export const EFFORT_OPTIONS: readonly EffortOption[] = [
  { value: '', label: 'Provider-Standard' },
  { value: 'low', label: 'Niedrig (low)' },
  { value: 'medium', label: 'Mittel (medium)' },
  { value: 'high', label: 'Hoch (high)' },
  { value: 'max', label: 'Maximal (max)' },
];

const DURATION_FMT = new Intl.NumberFormat('de-DE', {
  minimumFractionDigits: 1,
  maximumFractionDigits: 2,
});

export function getViewportPreset(id: ViewportPresetId): ViewportPreset {
  return VIEWPORT_PRESETS.find((v) => v.id === id) ?? VIEWPORT_PRESETS[0];
}

export function getStepActionMeta(action: BrowserStepAction): StepActionMeta {
  return STEP_ACTION_META.find((m) => m.action === action) ?? STEP_ACTION_META[0];
}

export function buildNormalizedSteps(steps: readonly BrowserTestStep[]): BrowserTestStep[] {
  return steps.map((s) => ({
    action: s.action,
    ...(s.target?.trim() ? { target: s.target.trim() } : {}),
    ...(s.value?.trim() ? { value: s.value.trim() } : {}),
    ...(s.timeoutMs && s.timeoutMs > 0 ? { timeoutMs: s.timeoutMs } : {}),
  }));
}

export function domElementLabel(el: BrowserInteractiveElement): string {
  return (
    el.text?.trim() ||
    el.ariaLabel?.trim() ||
    el.placeholder?.trim() ||
    el.name?.trim() ||
    el.href?.trim() ||
    ''
  );
}

export function filterDomElements(
  elements: readonly BrowserInteractiveElement[],
  filter: string,
): BrowserInteractiveElement[] {
  const q = filter.trim().toLowerCase();
  if (!q) return [...elements];
  return elements.filter((el) => {
    const hay = [
      el.tag,
      el.role,
      el.type,
      el.text,
      el.placeholder,
      el.ariaLabel,
      el.name,
      el.href,
      el.selector,
    ]
      .filter(Boolean)
      .join(' ')
      .toLowerCase();
    return hay.includes(q);
  });
}

export function isConsoleError(level: string): boolean {
  const norm = (level || '').toLowerCase();
  return norm === 'error' || norm === 'exception' || norm === 'assert';
}

export function isConsoleWarning(level: string): boolean {
  const norm = (level || '').toLowerCase();
  return norm === 'warning' || norm === 'warn';
}

export function consoleLevelStatus(level: string): ZBadgeStatus {
  if (isConsoleError(level)) return 'danger';
  if (isConsoleWarning(level)) return 'warning';
  return 'neutral';
}

export function networkStatusBadge(code?: number): ZBadgeStatus {
  if (!code || code >= 500) return 'danger';
  if (code >= 400) return 'warning';
  return 'neutral';
}

export function networkResponseBody(net: DeepBrowserNetworkError): string {
  return (net.responseBody ?? '').trim();
}

export function formatBodySize(body: string): string {
  const len = body.length;
  if (len < 1024) return `${len} Zeichen`;
  return `${(len / 1024).toFixed(1).replace('.', ',')} KB`;
}

export function formatResponseBodyPreview(raw: string): string {
  const trimmed = (raw ?? '').trim();
  if (!trimmed) return '';
  if (
    (trimmed.startsWith('{') && trimmed.endsWith('}')) ||
    (trimmed.startsWith('[') && trimmed.endsWith(']'))
  ) {
    try {
      return JSON.stringify(JSON.parse(trimmed), null, 2);
    } catch {
      return trimmed;
    }
  }
  return trimmed;
}

export function formatStepTargetValue(target?: string, value?: string): string {
  const parts = [target?.trim(), value?.trim()].filter(Boolean);
  return parts.length > 0 ? parts.join(' → ') : '—';
}

export function formatDurationSec(sec: number): string {
  if (!Number.isFinite(sec)) return '—';
  return `${DURATION_FMT.format(sec)}\u00a0s`;
}

export function formatTime(iso: string): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleTimeString('de-DE', {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}

export function formatTimestamp(iso: string): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString('de-DE', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

export function toPositiveInt(val: string | number, fallback: number): number {
  const n = Math.floor(Number(val));
  return Number.isFinite(n) && n > 0 ? n : fallback;
}

export function formatJson(value: unknown): string {
  if (value === undefined) return 'undefined';
  try {
    return JSON.stringify(value, null, 2);
  } catch {
    return String(value);
  }
}

export function clampPercent(value: number): number {
  return Math.max(0, Math.min(100, Number.isFinite(value) ? value : 0));
}

export function auditGradeTone(grade: string): AuditGradeTone {
  const g = (grade || '').trim().toUpperCase();
  if (g === 'A') return 'success';
  if (g === 'B') return 'info';
  if (g === 'C') return 'warning';
  return 'danger';
}

export function auditGradeBadgeStatus(grade: string): ZBadgeStatus {
  return auditGradeTone(grade);
}

export function auditSeverityBadgeStatus(severity: string): ZBadgeStatus {
  const s = (severity || '').toLowerCase();
  if (s === 'critical') return 'danger';
  if (s === 'warning') return 'warning';
  return 'info';
}

export function auditSeverityLabel(severity: string): string {
  const s = (severity || '').toLowerCase();
  if (s === 'critical') return 'Kritisch';
  if (s === 'warning') return 'Warnung';
  return 'Info';
}

export function auditCategoryLabel(category: string): string {
  const c = (category || '').toLowerCase();
  if (c === 'a11y') return 'A11y';
  if (c === 'performance') return 'Performance';
  if (c === 'seo') return 'SEO';
  if (c === 'hygiene') return 'DOM-Hygiene';
  return category || 'Audit';
}

export function countAuditFindings(
  findings: readonly BrowserAuditFinding[],
): AuditFindingCounts {
  let critical = 0;
  let warning = 0;
  let info = 0;
  for (const f of findings) {
    const sev = (f.severity || '').toLowerCase();
    if (sev === 'critical') critical++;
    else if (sev === 'warning') warning++;
    else info++;
  }
  return { critical, warning, info };
}

function severityRank(severity: string): number {
  const s = (severity || '').toLowerCase();
  if (s === 'critical') return 0;
  if (s === 'warning') return 1;
  return 2;
}

export function filterAndSortAuditFindings(
  findings: readonly BrowserAuditFinding[],
  filter: AuditSeverityFilter,
): BrowserAuditFinding[] {
  const filtered =
    filter === 'all'
      ? findings
      : findings.filter((f) => (f.severity || '').toLowerCase() === filter);
  return [...filtered].sort(
    (a, b) => severityRank(a.severity) - severityRank(b.severity),
  );
}

export function buildFailureFocusPrompt(run: DeepBrowserTestRunResult): string {
  const lines: string[] = [
    `Analysiere und behebe die Fehler aus dem fehlgeschlagenen E2E-Test „${run.scenarioName}“ auf ${run.baseUrl}:`,
  ];
  const failedSteps = (run.steps ?? []).filter((s) => !s.passed);
  if (failedSteps.length > 0) {
    lines.push('Fehlgeschlagene Schritte:');
    for (const st of failedSteps.slice(0, 6)) {
      const detail = formatStepTargetValue(st.target, st.value);
      lines.push(
        `- Schritt ${st.index + 1} (${st.action}${detail !== '—' ? ' ' + detail : ''}): ${st.message}`,
      );
    }
  }
  if (run.consoleErrors && run.consoleErrors.length > 0) {
    lines.push(`Console-Fehler (${run.consoleErrors.length}):`);
    for (const ce of run.consoleErrors.slice(0, 5)) {
      lines.push(`- [${ce.level}] ${ce.text}`);
    }
  }
  if (run.networkErrors && run.networkErrors.length > 0) {
    lines.push(`Netzwerk-Fehler (${run.networkErrors.length}):`);
    for (const ne of run.networkErrors.slice(0, 5)) {
      const bodySnippet = networkResponseBody(ne);
      const bodySuffix = bodySnippet
        ? ` — Body: ${bodySnippet.slice(0, 180).replace(/\s+/g, ' ')}`
        : '';
      lines.push(
        `- ${ne.method || 'GET'} ${ne.status || 'ERR'} ${ne.url}${ne.errorText ? ' (' + ne.errorText + ')' : ''}${bodySuffix}`,
      );
    }
  }
  lines.push(
    'Behebe die Ursache im Code und verifiziere den Fix anschließend erneut live im Browser.',
  );
  return lines.join('\n');
}

export function resolveQaAvailableModels(
  providers: readonly ProviderStatus[],
  providerId: string,
): ModelOption[] {
  if (!providerId) return [];
  const provider = providers.find((p) => p.id === providerId);
  if (provider?.models && provider.models.length > 0) {
    return provider.models;
  }
  if (providerId === 'antigravity') {
    return [...ANTIGRAVITY_FALLBACK_MODELS];
  }
  return [];
}

export function isQaModelInList(
  models: readonly ModelOption[],
  modelId: string,
): boolean {
  const current = modelId.trim();
  return !current || models.some((m) => m.id === current);
}

const SAFE_SCREENSHOT_DATA_URL_RE = /^data:image\/(png|jpeg|webp);base64,/;

export function safeScreenshotDataUrl(raw: string | null | undefined): string {
  const value = (raw ?? '').trim();
  return SAFE_SCREENSHOT_DATA_URL_RE.test(value) ? value : '';
}
