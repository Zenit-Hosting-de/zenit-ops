import { ZBadgeStatus } from 'zenit-ui';
import {
  AgentFile,
  AutomationKind,
  AutomationRunLog,
  BusEvent,
  LayerConfig,
  ModelOption,
  ProjectScript,
  ProviderStatus,
  ScheduledTask,
} from '../../core/models';

export type ExtendedAutomationKind =
  | AutomationKind
  | 'pipeline'
  | 'script'
  | 'webhook'
  | 'ssh_check'
  | 'deploy';

export interface ExtendedScheduledTask extends Omit<ScheduledTask, 'kind'> {
  kind: ExtendedAutomationKind;
  cronExpr?: string;
  timeoutMinutes?: number;
  scriptId?: string;
  subagent?: string;
}

export interface AutomationCreatePayload {
  name: string;
  kind: ExtendedAutomationKind;
  intervalMinutes: number;
  cronExpr?: string;
  timeoutMinutes?: number;
  enabled?: boolean;
  layerId?: string;
  prompt?: string;
  scriptId?: string;
  subagent?: string;
  provider?: string;
  model?: string;
  effort?: string;
  triggerEvent?: string;
  onSuccessTaskId?: string;
  onFailureTaskId?: string;
  notifyWebhookUrl?: string;
  notifyOn?: string;
}

export interface AutomationPatchPayload {
  name?: string;
  intervalMinutes?: number;
  cronExpr?: string;
  timeoutMinutes?: number;
  enabled?: boolean;
  layerId?: string;
  prompt?: string;
  scriptId?: string;
  subagent?: string;
  provider?: string;
  model?: string;
  effort?: string;
  triggerEvent?: string;
  onSuccessTaskId?: string;
  onFailureTaskId?: string;
  notifyWebhookUrl?: string;
  notifyOn?: string;
}

export interface WorkflowChainView {
  root: ExtendedScheduledTask;
  steps: ExtendedScheduledTask[];
  failureTargets: string[];
  hasWebhookAlert: boolean;
}

export interface AutomationPreset {
  id: string;
  name: string;
  description: string;
  icon: string;
  badge: string;
  badgeStatus: ZBadgeStatus;
  kind: ExtendedAutomationKind;
  intervalMinutes: number;
  provider?: string;
  model?: string;
  effort?: string;
  prompt?: string;
  triggerEvent?: string;
}

export interface IntervalOption {
  value: string;
  label: string;
}

export interface CronPreset {
  label: string;
  expr: string;
}

export interface AutomationDraft {
  name: string;
  intervalPreset: string;
  customInterval: number;
  cronExpr: string;
  timeoutMinutes: string | number | null;
  layerId: string;
  prompt: string;
  scriptId: string;
  subagent: string;
  provider: string;
  model: string;
  effort: string;
  triggerEvent: string;
  onSuccessTaskId: string;
  onFailureTaskId: string;
  notifyWebhookUrl: string;
  notifyOn: string;
  enabled: boolean;
}

export interface TimeoutValidationResult {
  value?: number;
  error?: string;
}

export interface AutomationSelectOption {
  value: string;
  label: string;
}

export const AUTOMATION_KIND_OPTIONS: readonly { value: ExtendedAutomationKind; label: string }[] = [
  { value: 'graph_refresh', label: 'Code-Graph-Refresh (graph_refresh)' },
  { value: 'quality_gate', label: 'Qualitäts-Gate (quality_gate)' },
  { value: 'repo_audit', label: 'Repo-Readiness-Audit (repo_audit)' },
  { value: 'safety_handoff', label: 'Sicherheits-Handoff (safety_handoff)' },
  { value: 'custom_prompt', label: 'Eigener KI-Prompt (custom_prompt)' },
  { value: 'pipeline', label: 'Multi-Repo Pipeline (pipeline)' },
  { value: 'script', label: 'Projekt-Skript (script)' },
  { value: 'webhook', label: 'Webhook POST / n8n (webhook)' },
  { value: 'ssh_check', label: 'SSH Health-Check (ssh_check)' },
  { value: 'deploy', label: 'Auto-Deploy / Release (deploy)' },
];

export const TRIGGER_EVENT_OPTIONS: readonly AutomationSelectOption[] = [
  { value: '', label: 'Zeitplan / Cron (Standard)' },
  { value: 'pipeline.completed', label: 'Event: Pipeline abgeschlossen (pipeline.completed)' },
  { value: 'deploy.succeeded', label: 'Event: Deploy erfolgreich (deploy.succeeded)' },
  { value: 'deploy.failed', label: 'Event: Deploy fehlgeschlagen (deploy.failed)' },
];

export const TEST_EVENT_OPTIONS: readonly AutomationSelectOption[] = [
  { value: 'deploy.succeeded', label: 'deploy.succeeded (Deploy OK)' },
  { value: 'deploy.failed', label: 'deploy.failed (Deploy Fehler)' },
  { value: 'pipeline.completed', label: 'pipeline.completed (Pipeline fertig)' },
];

export const NOTIFY_ON_OPTIONS: readonly AutomationSelectOption[] = [
  { value: 'error', label: 'Nur bei Fehler (Standard)' },
  { value: 'always', label: 'Immer (Erfolg & Fehler)' },
  { value: 'success', label: 'Nur bei Erfolg' },
];

export const PROVIDER_OPTIONS: readonly AutomationSelectOption[] = [
  { value: 'antigravity', label: 'Antigravity (agy)' },
  { value: 'claude-code', label: 'Claude Code (claude)' },
  { value: 'codex', label: 'Codex CLI (codex)' },
  { value: 'gemini-cli', label: 'Gemini CLI (gemini)' },
  { value: 'custom', label: 'Custom CLI' },
];

export const EFFORT_OPTIONS: readonly AutomationSelectOption[] = [
  { value: '', label: 'Effort: Auto' },
  { value: 'low', label: 'Low' },
  { value: 'medium', label: 'Medium' },
  { value: 'high', label: 'High' },
  { value: 'xhigh', label: 'XHigh' },
];

export const CRON_PRESETS: readonly CronPreset[] = [
  { label: 'Stündlich (0 * * * *)', expr: '0 * * * *' },
  { label: 'Werktags 09:00 (0 9 * * 1-5)', expr: '0 9 * * 1-5' },
  { label: 'Alle 30 Min (*/30 * * * *)', expr: '*/30 * * * *' },
  { label: 'Täglich 02:00 (0 2 * * *)', expr: '0 2 * * *' },
];

export const AUTOMATION_PRESETS: readonly AutomationPreset[] = [
  {
    id: 'graph-refresh-hourly',
    name: 'Stündlicher Graph-Refresh',
    description:
      'Baut den Code Knowledge Graph stündlich neu auf, damit Agenten stets präzisen, kompakten Kontext nutzen.',
    icon: 'account_tree',
    badge: 'alle 60 Min',
    badgeStatus: 'info',
    kind: 'graph_refresh',
    intervalMinutes: 60,
  },
  {
    id: 'quality-gate-2h',
    name: 'Qualitäts-Gate alle 2 Std.',
    description:
      'Führt Tests und Builds über alle verknüpften Repositories hinweg automatisch aus und meldet Regressionen frühzeitig.',
    icon: 'fact_check',
    badge: 'alle 120 Min',
    badgeStatus: 'success',
    kind: 'quality_gate',
    intervalMinutes: 120,
  },
  {
    id: 'safety-handoff-30m',
    name: 'Kontext-Wächter Sicherheits-Handoff',
    description:
      'Überwacht alle 30 Minuten den Kontext-Druck und erzeugt bei Bedarf automatisch ein frisches .agent/HANDOFF.md.',
    icon: 'compress',
    badge: 'alle 30 Min',
    badgeStatus: 'warning',
    kind: 'safety_handoff',
    intervalMinutes: 30,
  },
  {
    id: 'daily-todo-security-hydrogen',
    name: 'Täglicher TODO- & Security-Check (Hydrogen)',
    description:
      'Prüft täglich kritische TODO-/FIXME-Kommentare sowie potenzielle Sicherheitsrisiken mit Antigravity Hydrogen.',
    icon: 'security',
    badge: 'alle 1440 Min · Hydrogen',
    badgeStatus: 'info',
    kind: 'custom_prompt',
    intervalMinutes: 1440,
    provider: 'antigravity',
    model: 'gemini-4-hydrogen',
    effort: 'medium',
    prompt:
      'Analysiere das Projekt auf kritische TODO-, FIXME- und BUG-Kommentare sowie potenzielle Sicherheitsrisiken (z. B. offene Secrets, fehlende Eingabevalidierung, unsichere Defaults oder Berechtigungsfehler). Erstelle eine kompakte, priorisierte Zusammenfassung auf Deutsch mit Dateipfaden und konkreten Empfehlungen.',
  },
  {
    id: 'ssh-health-zenitd-dev',
    name: 'SSH Health-Check (zenitd-dev)',
    description:
      'Prüft alle 15 Minuten per SSH auf zenitd-dev, ob der zenitd-Daemon aktiv läuft (systemctl is-active zenitd).',
    icon: 'monitor_heart',
    badge: 'alle 15 Min · SSH',
    badgeStatus: 'warning',
    kind: 'ssh_check',
    intervalMinutes: 15,
    prompt: 'zenitd-dev | systemctl is-active zenitd',
  },
  {
    id: 'auto-dev-deploy-after-pipeline',
    name: 'Auto-Dev-Deploy nach Pipeline',
    description:
      'Startet nach jedem Pipeline-Abschluss automatisch den Dev-Deploy (Standard: dev:dry-run — im Editor auf „dev“ für Live-Deploy umstellbar).',
    icon: 'rocket_launch',
    badge: 'Event: Pipeline → Dev',
    badgeStatus: 'info',
    kind: 'deploy',
    intervalMinutes: 60,
    triggerEvent: 'pipeline.completed',
    prompt: 'dev:dry-run',
  },
];

export const INTERVAL_OPTIONS: readonly IntervalOption[] = [
  { value: '15', label: 'Alle 15 Minuten' },
  { value: '30', label: 'Alle 30 Minuten' },
  { value: '60', label: 'Alle 60 Minuten (stündlich)' },
  { value: '120', label: 'Alle 120 Minuten (alle 2 Std.)' },
  { value: '360', label: 'Alle 360 Minuten (alle 6 Std.)' },
  { value: '1440', label: 'Alle 1440 Minuten (täglich)' },
  { value: 'custom', label: 'Benutzerdefiniert (Minuten frei eingeben)' },
];

export const ANTIGRAVITY_FALLBACK_MODELS: readonly ModelOption[] = [
  { id: 'gemini-4-hydrogen', label: 'Gemini 4 Hydrogen', tier: 'Fast 4x' },
  { id: 'gemini-4-neon', label: 'Gemini 4 Neon', tier: 'Planner' },
];

const DECIMAL_FMT = new Intl.NumberFormat('de-DE', {
  minimumFractionDigits: 0,
  maximumFractionDigits: 1,
});

export function isPresetInstalled(
  schedules: readonly ExtendedScheduledTask[],
  preset: AutomationPreset,
): boolean {
  return schedules.some((s) => s.kind === preset.kind && s.name === preset.name);
}

export function buildWorkflowChains(
  schedules: readonly ExtendedScheduledTask[],
): WorkflowChainView[] {
  const byId = new Map<string, ExtendedScheduledTask>();
  for (const t of schedules) {
    byId.set(t.id, t);
  }

  const chains: WorkflowChainView[] = [];
  for (const root of schedules) {
    const isInteresting =
      !!(root.triggerEvent || '').trim() ||
      !!(root.onSuccessTaskId || '').trim() ||
      !!(root.onFailureTaskId || '').trim() ||
      !!(root.notifyWebhookUrl || '').trim();
    if (!isInteresting) continue;

    const steps: ExtendedScheduledTask[] = [];
    const visited = new Set<string>();
    const failureTargets: string[] = [];
    let hasWebhookAlert = false;
    let cur: ExtendedScheduledTask | undefined = root;
    while (cur && !visited.has(cur.id) && steps.length < 5) {
      visited.add(cur.id);
      steps.push(cur);
      if ((cur.notifyWebhookUrl || '').trim()) {
        hasWebhookAlert = true;
      }
      const failId = (cur.onFailureTaskId || '').trim();
      if (failId) {
        const failTask = byId.get(failId);
        failureTargets.push(failTask ? failTask.name : failId);
      }
      const nextId = (cur.onSuccessTaskId || '').trim();
      cur = nextId ? byId.get(nextId) : undefined;
    }

    chains.push({ root, steps, failureTargets, hasWebhookAlert });
  }
  return chains;
}

export function modelsForProvider(
  provId: string,
  providers: readonly ProviderStatus[],
): ModelOption[] {
  if (!provId) return [];
  const provider = providers.find((p) => p.id === provId);
  if (provider?.models && provider.models.length > 0) {
    return provider.models;
  }
  if (provId === 'antigravity') {
    return [...ANTIGRAVITY_FALLBACK_MODELS];
  }
  return [];
}

export function isSchedulerEvent(ev: BusEvent): boolean {
  if (ev.agentName === 'scheduler') {
    return true;
  }
  if (ev.agentName?.startsWith('automation:')) {
    return ev.type === 'task' || ev.type === 'handoff' || ev.type === 'error';
  }
  return false;
}

export function resolveIntervalMinutes(intervalPreset: string, customInterval: number): number {
  return intervalPreset === 'custom'
    ? Math.floor(Number(customInterval))
    : Number(intervalPreset);
}

export function intervalToPresetAndCustom(
  intervalMinutes: number | undefined,
  options: readonly IntervalOption[] = INTERVAL_OPTIONS,
): { preset: string; custom: number } {
  const effective = intervalMinutes || 60;
  const intervalStr = String(effective);
  if (options.some((o) => o.value === intervalStr)) {
    return { preset: intervalStr, custom: effective };
  }
  return { preset: 'custom', custom: effective };
}

export function parseOptionalTimeout(raw: string | number | null): TimeoutValidationResult {
  if (raw === null || raw === undefined) return {};
  const str = String(raw).trim();
  if (!str) return {};
  const parsed = Math.floor(Number(str));
  if (!Number.isFinite(parsed) || parsed < 1 || parsed > 180) {
    return { error: 'Timeout muss zwischen 1 und 180 Minuten liegen.' };
  }
  return { value: parsed };
}

export function validateAutomationDraft(
  kind: ExtendedAutomationKind,
  draft: AutomationDraft,
): string {
  if (!draft.name.trim()) {
    return 'Bitte gib einen Namen für die Automation ein.';
  }
  const cronExpr = draft.cronExpr.trim();
  const intervalMinutes = resolveIntervalMinutes(draft.intervalPreset, draft.customInterval);
  if (!cronExpr && (!Number.isFinite(intervalMinutes) || intervalMinutes < 5)) {
    return 'Das Intervall muss mindestens 5 Minuten betragen (oder gib einen Cron-Ausdruck an).';
  }
  const timeoutCheck = parseOptionalTimeout(draft.timeoutMinutes);
  if (timeoutCheck.error) {
    return timeoutCheck.error;
  }
  const prompt = draft.prompt.trim();
  const scriptId = draft.scriptId.trim();
  if (kind === 'custom_prompt' && !prompt) {
    return 'Für den Typ „Eigener KI-Prompt“ ist ein Prompt erforderlich.';
  }
  if (kind === 'pipeline' && !prompt) {
    return 'Für den Typ „Multi-Repo Pipeline“ ist ein Ticket / Prompt erforderlich.';
  }
  if (kind === 'script' && !scriptId) {
    return 'Für den Typ „Projekt-Skript“ muss ein Skript ausgewählt oder angegeben werden.';
  }
  return '';
}

export function buildCreatePayload(
  kind: ExtendedAutomationKind,
  draft: AutomationDraft,
): AutomationCreatePayload {
  const intervalMinutes = resolveIntervalMinutes(draft.intervalPreset, draft.customInterval);
  const timeoutCheck = parseOptionalTimeout(draft.timeoutMinutes);
  const payload: AutomationCreatePayload = {
    name: draft.name.trim(),
    kind,
    intervalMinutes: Number.isFinite(intervalMinutes) && intervalMinutes >= 5 ? intervalMinutes : 60,
    enabled: draft.enabled,
  };

  const cronExpr = draft.cronExpr.trim();
  if (cronExpr) {
    payload.cronExpr = cronExpr;
  }
  if (timeoutCheck.value !== undefined) {
    payload.timeoutMinutes = timeoutCheck.value;
  }

  const layerId = draft.layerId.trim();
  if (layerId) {
    payload.layerId = layerId;
  }

  const prompt = draft.prompt.trim();
  const scriptId = draft.scriptId.trim();
  if (kind === 'custom_prompt') {
    payload.prompt = prompt;
    const provider = draft.provider.trim();
    const model = draft.model.trim();
    const effort = draft.effort.trim();
    const subagent = draft.subagent.trim();
    if (provider) payload.provider = provider;
    if (model) payload.model = model;
    if (effort) payload.effort = effort;
    if (subagent) payload.subagent = subagent;
  } else if (kind === 'pipeline') {
    payload.prompt = prompt;
    const subagent = draft.subagent.trim();
    if (subagent) payload.subagent = subagent;
  } else if (kind === 'script') {
    payload.scriptId = scriptId;
  } else if (kind === 'webhook' || kind === 'ssh_check' || kind === 'deploy') {
    if (prompt) payload.prompt = prompt;
  }

  const triggerEvent = draft.triggerEvent.trim();
  const onSuccessTaskId = draft.onSuccessTaskId.trim();
  const onFailureTaskId = draft.onFailureTaskId.trim();
  const notifyWebhookUrl = draft.notifyWebhookUrl.trim();
  const notifyOn = draft.notifyOn.trim();
  if (triggerEvent) payload.triggerEvent = triggerEvent;
  if (onSuccessTaskId) payload.onSuccessTaskId = onSuccessTaskId;
  if (onFailureTaskId) payload.onFailureTaskId = onFailureTaskId;
  if (notifyWebhookUrl) {
    payload.notifyWebhookUrl = notifyWebhookUrl;
    if (notifyOn) payload.notifyOn = notifyOn;
  }

  return payload;
}

export function buildPatchPayload(
  task: Pick<ExtendedScheduledTask, 'intervalMinutes'>,
  draft: AutomationDraft,
): AutomationPatchPayload {
  const intervalMinutes = resolveIntervalMinutes(draft.intervalPreset, draft.customInterval);
  const timeoutCheck = parseOptionalTimeout(draft.timeoutMinutes);
  return {
    name: draft.name.trim(),
    intervalMinutes:
      Number.isFinite(intervalMinutes) && intervalMinutes >= 5
        ? intervalMinutes
        : task.intervalMinutes || 60,
    cronExpr: draft.cronExpr.trim(),
    timeoutMinutes: timeoutCheck.value ?? 0,
    enabled: draft.enabled,
    layerId: draft.layerId.trim(),
    prompt: draft.prompt.trim(),
    scriptId: draft.scriptId.trim(),
    subagent: draft.subagent.trim(),
    provider: draft.provider.trim(),
    model: draft.model.trim(),
    effort: draft.effort.trim(),
    triggerEvent: draft.triggerEvent.trim(),
    onSuccessTaskId: draft.onSuccessTaskId.trim(),
    onFailureTaskId: draft.onFailureTaskId.trim(),
    notifyWebhookUrl: draft.notifyWebhookUrl.trim(),
    notifyOn: draft.notifyOn.trim(),
  };
}

export function scheduleDraftFromTask(task: ExtendedScheduledTask): AutomationDraft {
  const { preset, custom } = intervalToPresetAndCustom(task.intervalMinutes);
  return {
    name: task.name,
    intervalPreset: preset,
    customInterval: custom,
    cronExpr: task.cronExpr ?? '',
    timeoutMinutes: task.timeoutMinutes && task.timeoutMinutes > 0 ? task.timeoutMinutes : '',
    layerId: task.layerId ?? '',
    prompt: task.prompt ?? '',
    scriptId: task.scriptId ?? '',
    subagent: task.subagent ?? '',
    provider: task.provider ?? '',
    model: task.model ?? '',
    effort: task.effort ?? '',
    triggerEvent: task.triggerEvent ?? '',
    onSuccessTaskId: task.onSuccessTaskId ?? '',
    onFailureTaskId: task.onFailureTaskId ?? '',
    notifyWebhookUrl: task.notifyWebhookUrl ?? '',
    notifyOn: task.notifyOn || 'error',
    enabled: task.enabled,
  };
}

export function createPresetCreatePayload(preset: AutomationPreset): AutomationCreatePayload {
  return {
    name: preset.name,
    kind: preset.kind,
    intervalMinutes: preset.intervalMinutes,
    enabled: true,
    provider: preset.provider,
    model: preset.model,
    effort: preset.effort,
    prompt: preset.prompt,
    triggerEvent: preset.triggerEvent,
  };
}

export function promptFieldLabel(kind: ExtendedAutomationKind): string {
  switch (kind) {
    case 'pipeline':
      return 'Multi-Repo Pipeline Ticket / Prompt';
    case 'webhook':
      return 'Webhook URL (HTTP POST)';
    case 'ssh_check':
      return 'SSH Host & Befehl (host | command)';
    case 'deploy':
      return 'Deploy-Umgebung & Modus (z. B. dev, dev:dry-run, prod:dry-run)';
    default:
      return 'KI-Prompt';
  }
}

export function recentHistory(task: Pick<ExtendedScheduledTask, 'history'>): AutomationRunLog[] {
  const list = task.history ?? [];
  if (list.length <= 1) return list;
  return [...list].sort(
    (a, b) => new Date(b.timestamp).getTime() - new Date(a.timestamp).getTime(),
  );
}

export function historySummary(task: Pick<ExtendedScheduledTask, 'history'>): string {
  const logs = recentHistory(task);
  if (logs.length === 0) return 'Keine Läufe protokolliert';
  const latest = logs[0];
  return `Letzter Eintrag: ${latest.ok ? 'OK' : 'Fehler'} · ${formatTimestamp(latest.timestamp)}`;
}

export function kindLabel(kind: ExtendedAutomationKind): string {
  switch (kind) {
    case 'graph_refresh':
      return 'Graph-Refresh';
    case 'quality_gate':
      return 'Qualitäts-Gate';
    case 'repo_audit':
      return 'Repo-Audit';
    case 'safety_handoff':
      return 'Sicherheits-Handoff';
    case 'custom_prompt':
      return 'KI-Prompt';
    case 'pipeline':
      return 'Multi-Repo Pipeline';
    case 'script':
      return 'Projekt-Skript';
    case 'webhook':
      return 'Webhook / n8n';
    case 'ssh_check':
      return 'SSH Health-Check';
    case 'deploy':
      return 'Auto-Deploy';
  }
}

export function kindBadgeStatus(kind: ExtendedAutomationKind): ZBadgeStatus {
  switch (kind) {
    case 'graph_refresh':
      return 'info';
    case 'quality_gate':
      return 'success';
    case 'repo_audit':
      return 'neutral';
    case 'safety_handoff':
      return 'warning';
    case 'custom_prompt':
      return 'info';
    case 'pipeline':
      return 'info';
    case 'script':
      return 'success';
    case 'webhook':
      return 'info';
    case 'ssh_check':
      return 'warning';
    case 'deploy':
      return 'warning';
  }
}

export function statusBadgeStatus(status: ExtendedScheduledTask['lastStatus']): ZBadgeStatus {
  if (status === 'ok') return 'success';
  if (status === 'error') return 'danger';
  if (status === 'running') return 'info';
  return 'neutral';
}

export function statusLabel(status: ExtendedScheduledTask['lastStatus']): string {
  if (status === 'ok') return 'OK';
  if (status === 'error') return 'Fehler';
  if (status === 'running') return 'Läuft';
  return 'Ausstehend';
}

export function layerDisplayName(
  layerId: string,
  layers: readonly LayerConfig[] | undefined,
): string {
  const found = layers?.find((l) => l.id === layerId);
  return found ? found.name : layerId;
}

export function scriptDisplayName(
  scriptId: string,
  scripts: readonly ProjectScript[],
): string {
  const found = scripts.find((s) => s.id === scriptId);
  return found ? `${found.layerName} · ${found.name}` : scriptId;
}

export function hasScriptInList(
  scriptId: string,
  scripts: readonly ProjectScript[],
): boolean {
  const trimmed = scriptId.trim();
  return scripts.some((s) => s.id === trimmed);
}

export function subagentId(agent: AgentFile): string {
  return agent.spec?.id || agent.name.replace(/\.md$/i, '');
}

export function subagentLabel(agent: AgentFile): string {
  const id = subagentId(agent);
  const title = agent.spec?.title || agent.spec?.name;
  return title && title !== id ? `${title} (${id})` : id;
}

export function hasSubagentInList(
  value: string,
  subagents: readonly AgentFile[],
): boolean {
  const trimmed = value.trim();
  return subagents.some((a) => subagentId(a) === trimmed);
}

export function formatAiBadge(
  task: Pick<ExtendedScheduledTask, 'provider' | 'model' | 'effort'>,
): string {
  const parts: string[] = [];
  if (task.provider) parts.push(task.provider);
  if (task.model) parts.push(task.model);
  if (task.effort) parts.push(task.effort);
  return parts.join(' · ');
}

export function formatModelOption(m: ModelOption): string {
  return m.tier ? `${m.label} (${m.tier})` : m.label;
}

export function formatDurationSec(seconds: number | undefined | null): string {
  if (seconds === undefined || seconds === null || !Number.isFinite(seconds) || seconds < 0) {
    return '0\u00a0s';
  }
  if (seconds < 60) {
    return `${DECIMAL_FMT.format(seconds)}\u00a0s`;
  }
  const mins = Math.floor(seconds / 60);
  const rem = Math.round(seconds % 60);
  return rem > 0 ? `${mins}\u00a0m\u00a0${rem}\u00a0s` : `${mins}\u00a0m`;
}

export function formatTimestamp(ts: string | undefined | null): string {
  if (!ts) return '—';
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return ts;
  return d.toLocaleString('de-DE', {
    day: '2-digit',
    month: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}

export function triggerEventLabel(ev?: string): string {
  switch ((ev || '').trim()) {
    case 'pipeline.completed':
      return 'Pipeline fertig';
    case 'deploy.succeeded':
      return 'Deploy OK';
    case 'deploy.failed':
      return 'Deploy Fehler';
    default:
      return ev || 'Zeitplan';
  }
}

export function taskNameById(
  schedules: readonly ExtendedScheduledTask[],
  taskId?: string,
): string {
  const id = (taskId || '').trim();
  if (!id) return '–';
  const found = schedules.find((s) => s.id === id);
  return found ? found.name : id;
}

export function upsertSchedule(
  list: readonly ExtendedScheduledTask[],
  schedule: ExtendedScheduledTask,
): ExtendedScheduledTask[] {
  const idx = list.findIndex((item) => item.id === schedule.id);
  if (idx >= 0) {
    return list.map((item, i) => (i === idx ? schedule : item));
  }
  return [schedule, ...list];
}
