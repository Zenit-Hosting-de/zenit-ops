import { ZBadgeStatus } from 'zenit-ui';
import {
  BusEvent,
  ContextOptions,
  ContextPressure,
  Job,
  LayerConfig,
  ModelOption,
  ProviderStatus,
  Workspace,
} from '../../core/models';

export type ContextOptionKey = 'policies' | 'memory' | 'graph' | 'ssh';
export type HarnessDocName = 'HANDOFF.md' | 'CONTRACTS.md';

export interface QuickPromptPreset {
  id: string;
  label: string;
  mode: string;
  prompt: string;
}

export interface AntigravityPresetEvent {
  modelId: string;
  effort: string;
}

export interface QuickPromptEvent {
  mode: string;
  prompt: string;
}

export interface ContextOptionToggleEvent {
  key: ContextOptionKey;
  checked: boolean;
}

export interface HarnessDocSaveEvent {
  name: HarnessDocName;
  content: string;
}

export interface SessionMarkdownInput {
  workspace: Workspace;
  now: Date;
  provider: string;
  model: string;
  effort: string;
  events: readonly BusEvent[];
  typeFilter: string;
  searchQuery: string;
  handoffContent: string;
}

export const DEFAULT_PROVIDER_ID = 'claude-code';
export const DEFAULT_EVENT_TYPE_FILTER = 'all';
export const MAX_SUBAGENT_RUNS_VISIBLE = 6;
export const HANDOFF_EXPORT_MAX_CHARS = 4000;
export const STREAM_SCROLL_MAX_THRESHOLD_PX = 8;
export const STREAM_SCROLL_UP_THRESHOLD_PX = 32;
export const STREAM_SCROLL_BOTTOM_THRESHOLD_PX = 24;

export const QUICK_PROMPT_PRESETS: readonly QuickPromptPreset[] = [
  {
    id: 'codebase-check',
    label: 'Codebase-Check',
    mode: 'chat',
    prompt: 'Analysiere den aktuellen Projektstand und schlage die nächsten 3 sinnvollen Aufgaben vor.',
  },
  {
    id: 'next-round',
    label: 'Nächste Runde',
    mode: 'round',
    prompt: 'Lies HANDOFF.md und CONTRACTS.md, bearbeite den nächsten offenen Punkt sauber und aktualisiere HANDOFF.md.',
  },
  {
    id: 'tests-review',
    label: 'Tests & Review',
    mode: 'verifier',
    prompt: 'Prüfe Build, Tests und git diff und melde einen klaren PASS/FAIL-Bericht.',
  },
  {
    id: 'bugfix',
    label: 'Bugfix',
    mode: 'chat',
    prompt: 'Behebe folgenden Bug sauber inklusive Unit-Test: ',
  },
];

const NUMBER_FMT = new Intl.NumberFormat('de-DE');

export function resolveEffectiveProvider(
  selectedProvider: string,
  workspaceDefaultProvider?: string,
  firstProviderId?: string,
): string {
  return selectedProvider || workspaceDefaultProvider || firstProviderId || DEFAULT_PROVIDER_ID;
}

export function resolveModelsForProvider(
  providers: readonly ProviderStatus[],
  providerId: string,
): ModelOption[] {
  const provider = providers.find((p) => p.id === providerId);
  return provider?.models ?? [];
}

export function isEffortDisabled(
  modelId: string,
  availableModels: readonly ModelOption[],
): boolean {
  if (!modelId) return false;
  const found = availableModels.find((m) => m.id === modelId) as
    | (ModelOption & { supportsEffort?: boolean })
    | undefined;
  if (found && typeof found.supportsEffort === 'boolean') {
    return !found.supportsEffort;
  }
  return modelId === 'gemini-4-neon-xhigh';
}

export function filterBusEvents(
  events: readonly BusEvent[],
  typeFilter: string,
  searchQuery: string,
): BusEvent[] {
  const q = searchQuery.trim().toLowerCase();
  return events.filter((ev) => {
    if (typeFilter !== DEFAULT_EVENT_TYPE_FILTER && ev.type !== typeFilter) {
      return false;
    }
    if (
      q &&
      !(ev.message ?? '').toLowerCase().includes(q) &&
      !(ev.agentName ?? '').toLowerCase().includes(q) &&
      !(ev.provider ?? '').toLowerCase().includes(q)
    ) {
      return false;
    }
    return true;
  });
}

export function isTerminalBusEvent(ev: BusEvent): boolean {
  if (ev.type === 'error') {
    return true;
  }
  const status = String(ev.data?.['status'] ?? '').toUpperCase();
  const hasTerminalStatus =
    status === 'COMPLETED' ||
    status === 'FAILED' ||
    status === 'CANCELED' ||
    status === 'DONE' ||
    status === 'ABORTED';
  if (ev.type === 'task') {
    if (hasTerminalStatus) return true;
    const msg = (ev.message ?? '').toLowerCase();
    return (
      msg.includes('abgeschlossen') ||
      msg.includes('fehlgeschlagen') ||
      msg.includes('gestoppt') ||
      msg.includes('abgebrochen') ||
      msg.includes('completed') ||
      msg.includes('failed') ||
      msg.includes('canceled')
    );
  }
  if (ev.type === 'handoff' && (hasTerminalStatus || Boolean(ev.data?.['jobId']))) {
    return true;
  }
  return false;
}

export function eventClass(ev: BusEvent): string {
  if (ev.type === 'error' || ev.type === 'stderr') return 'ops-event--error';
  if (ev.type === 'metric') return 'ops-event--metric';
  if (ev.agentName === 'user') return 'ops-event--user';
  switch (ev.provider) {
    case 'claude-code':
      return 'ops-event--claude';
    case 'antigravity':
      return 'ops-event--antigravity';
    case 'codex':
      return 'ops-event--codex';
    case 'gemini-cli':
      return 'ops-event--gemini';
    default:
      return '';
  }
}

export function eventBadgeStatus(ev: BusEvent): ZBadgeStatus {
  switch (ev.type) {
    case 'error':
    case 'stderr':
      return 'danger';
    case 'handoff':
      return 'success';
    case 'tool_call':
    case 'task':
      return 'info';
    case 'metric':
      return 'warning';
    default:
      return 'neutral';
  }
}

export function contextPressureBadgeStatus(level: ContextPressure['level']): ZBadgeStatus {
  if (level === 'critical') return 'danger';
  if (level === 'warning') return 'warning';
  return 'success';
}

export function runtimeBadgeStatus(status: Workspace['runtime']['status']): ZBadgeStatus {
  if (status === 'RUNNING') return 'info';
  if (status === 'BLOCKED') return 'danger';
  return 'success';
}

export function formatTierHint(tier?: string): string {
  if (!tier) return '';
  switch (tier.toLowerCase()) {
    case 'fast':
      return 'Fast';
    case 'planner':
      return 'Planner';
    case 'deep':
      return 'Deep';
    case 'balanced':
      return 'Balanced';
    case 'standard':
      return 'Standard';
    default:
      return tier.charAt(0).toUpperCase() + tier.slice(1);
  }
}

export function formatModelOption(m: ModelOption): string {
  const tier = formatTierHint(m.tier);
  return tier ? `${m.label} [${tier}]` : m.label;
}

export function modelBadgeStatus(model: string): ZBadgeStatus {
  const lower = model.toLowerCase();
  if (lower.includes('hydrogen')) return 'success';
  if (lower.includes('neon')) return 'info';
  if (lower.includes('carbon') || lower.includes('opus')) return 'warning';
  return 'neutral';
}

export function jobStatusBadge(status: Job['status']): ZBadgeStatus {
  switch (status) {
    case 'COMPLETED':
      return 'success';
    case 'FAILED':
      return 'danger';
    case 'CANCELED':
      return 'warning';
    default:
      return 'info';
  }
}

export function jobSummary(job: Job): string {
  const raw = (job.rawPrompt ?? '').trim();
  if (raw) return raw;
  const withSummary = job as Job & { taskSummary?: string };
  const summary = (withSummary.taskSummary ?? '').trim();
  if (summary) return summary;
  return (job.prompt ?? '').trim();
}

export function formatJobDuration(job: Job): string {
  let sec: number | null = null;
  if (typeof job.durationSec === 'number' && Number.isFinite(job.durationSec) && job.durationSec > 0) {
    sec = Math.round(job.durationSec);
  } else {
    const startRaw = job.startedAt || job.createdAt;
    if (startRaw && job.finishedAt) {
      const startMs = new Date(startRaw).getTime();
      const endMs = new Date(job.finishedAt).getTime();
      if (!Number.isNaN(startMs) && !Number.isNaN(endMs) && endMs >= startMs) {
        sec = Math.max(0, Math.round((endMs - startMs) / 1000));
      }
    }
  }
  if (sec === null) return '';
  if (sec < 60) return `${sec}\u00a0s`;
  const mins = Math.floor(sec / 60);
  const rem = sec % 60;
  return rem > 0 ? `${mins}\u00a0m\u00a0${rem}\u00a0s` : `${mins}\u00a0m`;
}

export function formatTokens(tokens: number): string {
  return NUMBER_FMT.format(Math.round(tokens));
}

export function formatCostUsd(cost: number): string {
  if (cost < 0.01) {
    return `$${cost.toFixed(4)}`;
  }
  return `$${cost.toFixed(2)}`;
}

export function formatDateTime(ts: string): string {
  if (!ts) return '—';
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return ts;
  return d.toLocaleString('de-DE', {
    day: '2-digit',
    month: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  });
}

export function formatTime(ts: string): string {
  try {
    return new Date(ts).toLocaleTimeString('de-DE');
  } catch {
    return ts;
  }
}

export function stripMdExtension(name: string): string {
  return name.replace(/\.md$/i, '');
}

export function normalizeSubagentFilename(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) return '';
  return trimmed.endsWith('.md') ? trimmed : `${trimmed}.md`;
}

export function createSubagentTemplate(name: string): string {
  return `# ${stripMdExtension(name)}\n\nDu berichtest ausschließlich an den Master-Orchestrator.\n`;
}

export function buildContextOptions(
  includePolicies: boolean,
  includeMemory: boolean,
  includeGraph: boolean,
  includeSSH: boolean,
): ContextOptions {
  return {
    includePolicies,
    includeMemory,
    includeGraph,
    includeSSH,
  };
}

export function resolveCrossRepoStartLayer(
  targetLayerId: string,
  layers?: readonly LayerConfig[],
): string {
  return (
    targetLayerId ||
    layers?.find((l) => l.role === 'backend')?.id ||
    layers?.[0]?.id ||
    ''
  );
}

export function extractApiErrorMessage(err: unknown, fallback: string): string {
  if (typeof err === 'object' && err !== null) {
    const nested = (err as { error?: { error?: unknown } }).error?.error;
    if (typeof nested === 'string' && nested.length > 0) {
      return nested;
    }
  }
  return fallback;
}

export function slugifyWorkspaceName(name: string): string {
  return (
    name
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '') || 'workspace'
  );
}

export function buildSessionMarkdownFilename(workspaceName: string, now: Date = new Date()): string {
  const dateSlug = now.toISOString().replace(/[:.]/g, '-').slice(0, 19);
  const wsSlug = slugifyWorkspaceName(workspaceName);
  return `zenit-ops-session-${wsSlug}-${dateSlug}.md`;
}

export function buildSessionMarkdownReport(input: SessionMarkdownInput): string {
  const { workspace, now, provider, model, effort, events, typeFilter, searchQuery, handoffContent } = input;
  const dateDisplay = now.toLocaleString('de-DE', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
  const effortSuffix = effort ? ` (${effort})` : '';
  const query = searchQuery.trim();

  const lines: string[] = [
    `# Zenit Ops Session-Report: ${workspace.name}`,
    '',
    `- **Datum:** ${dateDisplay} (${now.toISOString()})`,
    `- **Workspace-Pfad:** \`${workspace.path}\``,
    `- **Gruppe:** ${workspace.group || 'Standard'}`,
    `- **Aktiver Provider / Modell:** \`${provider}\` · \`${model}\`${effortSuffix}`,
    `- **Runtime-Status:** ${workspace.runtime.status}`,
    `- **Gefilterte Events:** ${events.length} (Typ-Filter: \`${typeFilter}\`${query ? `, Suche: \`${query}\`` : ''})`,
    '',
    '## Live-Comms-Stream (Events)',
    '',
  ];

  if (events.length === 0) {
    lines.push('_Keine gefilterten Events in dieser Session vorhanden._', '');
  } else {
    const grouped = new Map<string, BusEvent[]>();
    for (const ev of events) {
      const key = `${ev.type || 'event'} · ${ev.agentName || 'master'}`;
      const bucket = grouped.get(key);
      if (bucket) {
        bucket.push(ev);
      } else {
        grouped.set(key, [ev]);
      }
    }

    for (const [groupLabel, groupEvents] of grouped.entries()) {
      lines.push(`### ${groupLabel} (${groupEvents.length})`, '');
      for (const ev of groupEvents) {
        const ts = formatTime(ev.timestamp);
        const agent = ev.agentName || 'master';
        const evProvider = ev.provider || provider;
        const cleanMessage = (ev.message || '').replace(/\r\n/g, '\n').trim();
        lines.push(`- **[${ts}]** \`${ev.type}\` · **${agent}** (\`${evProvider}\`)`);
        if (cleanMessage) {
          for (const msgLine of cleanMessage.split('\n')) {
            lines.push(`  > ${msgLine}`);
          }
        }
      }
      lines.push('');
    }
  }

  const handoffRaw = handoffContent.trim();
  if (handoffRaw) {
    const snippet =
      handoffRaw.length > HANDOFF_EXPORT_MAX_CHARS
        ? `${handoffRaw.slice(0, HANDOFF_EXPORT_MAX_CHARS)}\n\n... (gekürzt, vollständig in HANDOFF.md)`
        : handoffRaw;
    lines.push('## Aktuelles HANDOFF.md (Auszug)', '', snippet, '');
  }

  return lines.join('\n');
}
