import { ZBadgeStatus, ZSegmentOption } from 'zenit-ui';
import { Workspace } from '../../core/models';
import {
  SelfDevBrowserSummary,
  SelfDevRun,
  SelfDevRunKind,
  SelfDevRunStatus,
  SelfDevStatus,
  SelfDevStep,
  SelfDevStepPhase,
  SelfDevStepStatus,
} from '../../core/selfdev.models';

export type SelfDevTab = 'loop' | 'controls' | 'history';
export type VerifyPresetId = 'full' | 'full-browser' | 'fast' | 'css';

export interface TaskPreset {
  id: string;
  label: string;
  icon: string;
  prompt: string;
}

export interface MaxIterationChoice {
  value: number;
  label: string;
}

export const VIEW_TAB_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'loop', label: 'Autonomer Loop' },
  { value: 'controls', label: 'Dev-Stack, Verify & Promote' },
  { value: 'history', label: 'Verlauf & Toolchain' },
];

export const TASK_PRESETS: readonly TaskPreset[] = [
  {
    id: 'ui-a11y',
    label: 'UI-Feinschliff & A11y',
    icon: 'palette',
    prompt:
      'Prüfe die betroffene Ansicht auf visuelle Klarheit, Kontraste, Tastaturbedienbarkeit, ARIA-Labels und strikte zenit-ui Token-Konformität. Verbessere erkannte Schwachstellen und verifiziere alles per CSS-Audit, Angular-Build und Live-Browser-E2E.',
  },
  {
    id: 'bugfix-test',
    label: 'Bugfix mit Regressionstest',
    icon: 'bug_report',
    prompt:
      'Analysiere die Ursache des Fehlers sauber im Go-Backend und/oder Angular-Frontend, implementiere einen minimal-invasiven Fix und ergänze gezielte Regressionstests inkl. Race-Prüfung (go test -count=1 -race ./...).',
  },
  {
    id: 'fullstack-feature',
    label: 'Neues Fullstack-Feature',
    icon: 'auto_awesome',
    prompt:
      'Implementiere das gewünschte Feature Ende-zu-Ende: typsichere Go-REST/Event-Handler, Angular-22-Standalone-UI mit Signals und zenit-ui Komponenten, Unit-Tests sowie vollständige 6-Gates-Verifikation.',
  },
  {
    id: 'perf-graph',
    label: 'Performance & Graph-Optimierung',
    icon: 'speed',
    prompt:
      'Identifiziere Latenz-, Speicher- oder Rendering-Engpässe im CodeGraph, Runner oder Frontend, optimiere kritische Pfade ohne Verhaltensbruch und bestätige Stabilität und Race-Freiheit über die gesamte Test-Suite.',
  },
];

export const MAX_ITERATION_CHOICES: readonly MaxIterationChoice[] = [
  { value: 1, label: '1 Runde (ohne Auto-Fix)' },
  { value: 2, label: '2 Runden' },
  { value: 3, label: '3 Runden (Empfohlen)' },
  { value: 4, label: '4 Runden' },
  { value: 5, label: '5 Runden (Intensiv)' },
];

export const MAX_AGENT_STREAM_CHARS = 200_000;

export function isSelfDevTab(value: string): value is SelfDevTab {
  return value === 'loop' || value === 'controls' || value === 'history';
}

export function isSelfDevRun(value: unknown): value is SelfDevRun {
  if (typeof value !== 'object' || value === null) return false;
  return 'id' in value && typeof value.id === 'string' && value.id.length > 0;
}

export function clampMaxIterations(raw: unknown): number | null {
  const n = Number.parseInt(String(raw ?? '3'), 10);
  if (!Number.isFinite(n)) return null;
  return Math.min(5, Math.max(1, n));
}

export function parsePromotePort(raw: string, fallbackPort?: number): number {
  const parsed = Number.parseInt(raw, 10);
  if (Number.isFinite(parsed) && parsed >= 1 && parsed <= 65535) {
    return parsed;
  }
  return fallbackPort || 3333;
}

export function matchesZenitOpsWorkspace(ws: Workspace): boolean {
  const hay = [
    ws.name,
    ws.path,
    ...(ws.layers ?? []).flatMap((l) => [l.name, l.path]),
  ]
    .join(' ')
    .toLowerCase();
  return hay.includes('zenit-ops');
}

export function appendBoundedStream(
  prev: string,
  delta: string,
  maxChars = MAX_AGENT_STREAM_CHARS,
): string {
  const next = prev + delta;
  if (next.length > maxChars) {
    return next.slice(next.length - maxChars);
  }
  return next;
}

export function preferRicherRun(a: SelfDevRun, b: SelfDevRun | undefined): SelfDevRun;
export function preferRicherRun(a: SelfDevRun | undefined, b: SelfDevRun): SelfDevRun;
export function preferRicherRun(a?: SelfDevRun, b?: SelfDevRun): SelfDevRun | undefined;
export function preferRicherRun(a?: SelfDevRun, b?: SelfDevRun): SelfDevRun | undefined {
  if (!a) return b;
  if (!b) return a;
  // Prefer terminal status over RUNNING when both refer to the same run.
  if (a.status === 'RUNNING' && b.status !== 'RUNNING') return b;
  if (b.status === 'RUNNING' && a.status !== 'RUNNING') return a;

  const stepsA = a.steps?.length ?? 0;
  const stepsB = b.steps?.length ?? 0;
  if (stepsB > stepsA) return b;
  if (stepsA > stepsB) return a;

  const outA =
    (a.steps ?? []).reduce((n, st) => n + (st.output?.length ?? 0), 0) +
    (a.agentOutput?.length ?? 0);
  const outB =
    (b.steps ?? []).reduce((n, st) => n + (st.output?.length ?? 0), 0) +
    (b.agentOutput?.length ?? 0);
  return outB >= outA ? b : a;
}

export function sortAndMergeRuns(
  status: SelfDevStatus | null,
  detailedRunById: Record<string, SelfDevRun>,
): SelfDevRun[] {
  if (!status) return [];
  const byId = new Map<string, SelfDevRun>();

  const add = (run: SelfDevRun | null | undefined): void => {
    if (!run?.id) return;
    const existing = byId.get(run.id);
    const merged = preferRicherRun(existing, run);
    const detail = detailedRunById[run.id];
    byId.set(run.id, preferRicherRun(merged, detail));
  };

  add(status.activeRun);
  add(status.lastRun);
  for (const r of status.recentRuns ?? []) {
    add(r);
  }

  return Array.from(byId.values()).sort((a, b) => {
    const ta = Date.parse(a.startedAt || '') || 0;
    const tb = Date.parse(b.startedAt || '') || 0;
    return tb - ta;
  });
}

export function formatVersion(version?: string): string {
  const clean = (version ?? '').trim();
  if (!clean) return '–';
  return clean.startsWith('v') ? clean : `v${clean}`;
}

export function changedFilesCount(s: SelfDevStatus): number {
  if (Array.isArray(s.changedFiles)) {
    return s.changedFiles.length;
  }
  return typeof s.changedFiles === 'number' ? s.changedFiles : 0;
}

export function gitMetricSub(s: SelfDevStatus): string {
  const branch = s.gitBranch || 'detached';
  const commit = s.gitCommit ? ` (${s.gitCommit.slice(0, 7)})` : '';
  const count = changedFilesCount(s);
  const state = s.gitDirty
    ? `${count} ${count === 1 ? 'Datei geändert' : 'Dateien geändert'}`
    : 'sauber';
  return `${branch}${commit} · ${state}`;
}

export function isDevStackAnyRunning(s: SelfDevStatus): boolean {
  return Boolean(s.devStack.backendRunning || s.devStack.frontendRunning);
}

export function devBackendUrl(s: SelfDevStatus): string {
  return s.devStack.backendUrl || 'http://127.0.0.1:3334';
}

export function devFrontendUrl(s: SelfDevStatus): string {
  return s.devStack.frontendUrl || 'http://127.0.0.1:4200';
}

export function devStackBadgeStatus(s: SelfDevStatus): ZBadgeStatus {
  if (s.devStack.backendHealthy && s.devStack.frontendHealthy) return 'success';
  if (isDevStackAnyRunning(s)) return 'warning';
  return 'neutral';
}

export function devStackMetricValue(s: SelfDevStatus): string {
  const up =
    (s.devStack.backendRunning ? 1 : 0) + (s.devStack.frontendRunning ? 1 : 0);
  if (up === 2 && s.devStack.backendHealthy && s.devStack.frontendHealthy) {
    return 'Online (2/2)';
  }
  if (up === 2) return 'Startet (2/2)';
  if (up === 1) return 'Teilweise (1/2)';
  return 'Gestoppt';
}

export function devStackMetricSub(s: SelfDevStatus): string {
  const be = s.devStack.backendHealthy
    ? 'gesund'
    : s.devStack.backendRunning
      ? 'läuft'
      : 'aus';
  const fe = s.devStack.frontendHealthy
    ? 'gesund'
    : s.devStack.frontendRunning
      ? 'läuft'
      : 'aus';
  return `:3334 ${be} · :4200 ${fe}`;
}

export function lastRunMetricValue(run: SelfDevRun | null): string {
  if (!run) return 'Ausstehend';
  const steps = run.steps ?? [];
  if (steps.length > 0) {
    const passed = steps.filter((st) => st.status === 'PASSED').length;
    return `${passed}/${steps.length} Gates`;
  }
  return runStatusLabel(run.status);
}

export function lastRunMetricSub(run: SelfDevRun | null): string {
  if (!run) return 'Noch keine Verifikation ausgeführt';
  const parts = [runKindLabel(run.kind), runStatusLabel(run.status)];
  if (run.durationSec && run.durationSec > 0) {
    parts.push(formatDuration(run.durationSec));
  }
  return parts.join(' · ');
}

export function prodMetricSub(s: SelfDevStatus): string {
  const port = s.prod?.port || 3333;
  const state = s.prod?.healthy ? 'gesund' : s.prod?.running ? 'läuft' : 'inaktiv';
  const backup = s.hasBackup ? '*.prev vorhanden' : 'noch kein *.prev';
  return `:${port} ${state} · ${backup}`;
}

export function prodBadgeStatus(s: SelfDevStatus): ZBadgeStatus {
  if (s.prod.healthy) return 'success';
  if (s.prod.running) return 'warning';
  return 'neutral';
}

export function prodBadgeLabel(s: SelfDevStatus): string {
  const port = s.prod.port || 3333;
  const state = s.prod.healthy ? 'gesund' : s.prod.running ? 'läuft' : 'inaktiv';
  return `:${port} ${state}`;
}

export function serviceBadgeStatus(running: boolean, healthy: boolean): ZBadgeStatus {
  if (healthy) return 'success';
  if (running) return 'warning';
  return 'neutral';
}

export function serviceBadgeLabel(running: boolean, healthy: boolean): string {
  if (healthy) return 'Gesund';
  if (running) return 'Läuft';
  return 'Gestoppt';
}

export function runPanelTitle(run: SelfDevRun): string {
  const kind = runKindLabel(run.kind);
  return run.status === 'RUNNING' ? `Live-Lauf: ${kind}` : `Lauf-Details: ${kind}`;
}

export function runKindLabel(kind: SelfDevRunKind): string {
  switch (kind) {
    case 'auto-loop':
      return 'Autonomer Loop';
    case 'verify':
      return 'Verifikation';
    case 'promote':
      return 'Self-Promote';
    case 'rollback':
      return 'Rollback';
    default:
      return kind;
  }
}

export function runStatusLabel(status: SelfDevRunStatus): string {
  switch (status) {
    case 'RUNNING':
      return 'Läuft';
    case 'PASSED':
      return 'Bestanden';
    case 'READY_TO_PROMOTE':
      return 'Bereit für Promote';
    case 'FAILED':
      return 'Fehlgeschlagen';
    case 'CANCELED':
      return 'Abgebrochen';
    default:
      return status;
  }
}

export function runStatusBadge(status: SelfDevRunStatus): ZBadgeStatus {
  switch (status) {
    case 'RUNNING':
      return 'info';
    case 'PASSED':
    case 'READY_TO_PROMOTE':
      return 'success';
    case 'FAILED':
      return 'danger';
    case 'CANCELED':
      return 'warning';
    default:
      return 'neutral';
  }
}

export function phaseLabel(phase: SelfDevStepPhase): string {
  switch (phase) {
    case 'agent':
      return 'Agent';
    case 'verify':
      return 'Verify';
    case 'browser':
      return 'Browser';
    case 'promote':
      return 'Promote';
    case 'rollback':
      return 'Rollback';
    default:
      return phase;
  }
}

export function phaseBadgeStatus(phase: SelfDevStepPhase): ZBadgeStatus {
  switch (phase) {
    case 'agent':
    case 'browser':
      return 'info';
    case 'promote':
      return 'success';
    case 'rollback':
      return 'warning';
    case 'verify':
    default:
      return 'neutral';
  }
}

export function stepStatusIcon(status: SelfDevStepStatus): string {
  switch (status) {
    case 'PASSED':
      return 'check_circle';
    case 'FAILED':
      return 'cancel';
    case 'SKIPPED':
      return 'skip_next';
    case 'PENDING':
    default:
      return 'schedule';
  }
}

export function stepStatusIconClass(status: SelfDevStepStatus): string {
  switch (status) {
    case 'PASSED':
      return 'sd-icon--success';
    case 'FAILED':
      return 'sd-icon--danger';
    default:
      return 'sd-icon--muted';
  }
}

export function stepTrackKey(step: SelfDevStep, index: number): string {
  return step.id ? `${step.id}:${step.iteration ?? 0}:${index}` : `step:${index}`;
}

export function formatStepRatio(run: SelfDevRun): string {
  const steps = run.steps ?? [];
  if (steps.length === 0) return '0/0';
  const passed = steps.filter((st) => st.status === 'PASSED').length;
  return `${passed}/${steps.length}`;
}

export function effectiveAgentOutput(
  run: SelfDevRun,
  liveAgentStreamByRun: Record<string, string>,
): string {
  const live = liveAgentStreamByRun[run.id] ?? '';
  const stored = run.agentOutput ?? '';
  return live.length >= stored.length ? live : stored;
}

export function isAgentStepRunning(run: SelfDevRun): boolean {
  if (run.status !== 'RUNNING') return false;
  return (run.steps ?? []).some((st) => st.phase === 'agent' && st.status === 'RUNNING');
}

export function shouldShowAgentStream(
  run: SelfDevRun,
  liveAgentStreamByRun: Record<string, string>,
): boolean {
  return (
    effectiveAgentOutput(run, liveAgentStreamByRun).trim().length > 0 ||
    isAgentStepRunning(run)
  );
}

export function gradeBadgeStatus(grade: string, passed: boolean): ZBadgeStatus {
  if (!passed) return 'danger';
  const g = (grade || '').trim().toUpperCase();
  if (g.startsWith('A') || g.startsWith('B')) return 'success';
  if (g.startsWith('C')) return 'warning';
  return 'danger';
}

export function browserAvgScoreLabel(results: SelfDevBrowserSummary[]): string {
  if (results.length === 0) return '–';
  const avg = Math.round(
    results.reduce((sum, item) => sum + (item.score || 0), 0) / results.length,
  );
  const passed = results.filter((r) => r.passed).length;
  return `Ø ${avg}/100 (${passed}/${results.length} grün)`;
}

export function lineCountLabel(text: string): string {
  const lines = text.split('\n').length;
  return lines === 1 ? '1 Zeile' : `${lines} Zeilen`;
}

export function shortId(id: string): string {
  if (!id) return '–';
  return id.length > 14 ? id.slice(0, 14) : id;
}

export function formatDuration(sec?: number): string {
  if (sec === undefined || sec === null || !Number.isFinite(sec) || sec <= 0) {
    return '–';
  }
  if (sec < 60) {
    return `${sec.toFixed(sec < 10 ? 1 : 0).replace('.', ',')} s`;
  }
  const mins = Math.floor(sec / 60);
  const rem = Math.round(sec % 60);
  return `${mins} m ${rem} s`;
}

export function formatLogTail(logTail?: string[] | string | null): string {
  if (!logTail) return '';
  return Array.isArray(logTail) ? logTail.join('\n') : String(logTail);
}

export function logTailLineCount(logTail?: string[] | string | null): number {
  if (!logTail) return 0;
  if (Array.isArray(logTail)) return logTail.length;
  const trimmed = String(logTail).trim();
  return trimmed ? trimmed.split('\n').length : 0;
}

export function formatTimestamp(iso?: string): string {
  if (!iso) return '–';
  const ts = Date.parse(iso);
  if (!Number.isFinite(ts)) return iso;
  try {
    return new Intl.DateTimeFormat('de-DE', {
      day: '2-digit',
      month: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    }).format(new Date(ts));
  } catch {
    return iso;
  }
}
