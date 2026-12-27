import { ZBadgeStatus, ZSegmentOption, ZSpecItem } from 'zenit-ui';
import {
  DaemonLogsResponse,
  DaemonStatus,
  DoctorCheck,
  DoctorCheckStatus,
  DoctorReport,
  MCPInfo,
  ModelOption,
  ProviderStatus,
  SystemInfo,
} from '../../core/models';

export interface ExtendedDaemonStatus extends DaemonStatus {
  backgroundRunning?: boolean;
  mode?: string;
  startedAt?: string;
}

export interface MCPClientOption {
  id: string;
  label: string;
  aliases: readonly string[];
}

export interface AccentOption {
  readonly id: string;
  readonly label: string;
}

export interface CliSnippet {
  readonly id: string;
  readonly label: string;
  readonly description: string;
  readonly command: string;
}

export interface DoctorCategoryGroup {
  readonly key: string;
  readonly label: string;
  readonly checks: readonly DoctorCheck[];
  readonly passCount: number;
  readonly warnCount: number;
  readonly failCount: number;
}

export interface DaemonLogsSummaryInput {
  readonly loading: boolean;
  readonly error: string;
  readonly loaded: boolean;
  readonly lineCount: number;
}

export const MCP_CLIENTS: readonly MCPClientOption[] = [
  { id: 'antigravity', label: 'Antigravity', aliases: ['antigravity', 'agy'] },
  { id: 'claude-code', label: 'Claude Code', aliases: ['claude-code', 'claude', 'claude_code'] },
  { id: 'codex', label: 'Codex', aliases: ['codex', 'openai-codex'] },
  { id: 'gemini-cli', label: 'Gemini CLI', aliases: ['gemini-cli', 'gemini', 'gemini_cli'] },
  { id: 'cursor', label: 'Cursor', aliases: ['cursor'] },
];

export const DOCTOR_CATEGORIES: readonly { readonly key: string; readonly label: string }[] = [
  { key: 'toolchain', label: 'Toolchain' },
  { key: 'ai-cli', label: 'AI-CLIs' },
  { key: 'forge', label: 'Git & Forge' },
  { key: 'daemon', label: 'Daemon' },
  { key: 'workspaces', label: 'Workspaces' },
];

export const SCHEME_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'dark', label: 'Dunkel' },
  { value: 'light', label: 'Hell' },
  { value: 'contrast', label: 'Hoher Kontrast' },
  { value: 'system', label: 'System' },
];

export const ACCENT_OPTIONS: readonly AccentOption[] = [
  { id: 'rot', label: 'Rot' },
  { id: 'blau', label: 'Blau' },
  { id: 'gruen', label: 'Grün' },
  { id: 'violett', label: 'Violett' },
  { id: 'indigo', label: 'Indigo' },
  { id: 'orange', label: 'Orange' },
  { id: 'rose', label: 'Rosé' },
  { id: 'schwarz', label: 'Schwarz' },
];

export const CLI_QUICK_SNIPPETS: readonly CliSnippet[] = [
  {
    id: 'status',
    label: 'System- & Daemon-Status',
    description: 'Zeigt laufenden Daemon, Workspaces, aktive Pipelines und Budgets im Terminal.',
    command: 'zenit-ops status',
  },
  {
    id: 'quickstart',
    label: 'Projekt sofort registrieren',
    description: 'Registriert das aktuelle Verzeichnis als Workspace inkl. .agent/ Harness.',
    command: 'zenit-ops quickstart',
  },
  {
    id: 'doctor-json',
    label: 'System-Doctor (JSON)',
    description: 'Maschinenlesbarer Diagnosebericht für Skripte, CI-Prüfungen und Support.',
    command: 'zenit-ops doctor --json',
  },
  {
    id: 'completion-bash',
    label: 'Bash Shell-Completion',
    description: 'Aktiviert Tab-Vervollständigung für alle Subcommands in Bash (~/.bashrc).',
    command: 'eval "$(zenit-ops completion bash)"',
  },
  {
    id: 'completion-zsh',
    label: 'Zsh Shell-Completion',
    description: 'Aktiviert Tab-Vervollständigung für alle Subcommands in Zsh (~/.zshrc).',
    command: 'eval "$(zenit-ops completion zsh)"',
  },
  {
    id: 'completion-fish',
    label: 'Fish Shell-Completion',
    description: 'Aktiviert Tab-Vervollständigung für alle Subcommands in Fish (~/.config/fish/config.fish).',
    command: 'zenit-ops completion fish | source',
  },
];

export function buildDoctorGroups(report: DoctorReport | null): DoctorCategoryGroup[] {
  if (!report?.checks?.length) return [];

  const byKey = new Map<string, DoctorCheck[]>();
  for (const chk of report.checks) {
    const key = (chk.category || 'other').toLowerCase().trim();
    const bucket = byKey.get(key);
    if (bucket) {
      bucket.push(chk);
    } else {
      byKey.set(key, [chk]);
    }
  }

  const groups: DoctorCategoryGroup[] = [];
  const seen = new Set<string>();

  const pushGroup = (key: string, label: string, checks: DoctorCheck[]): void => {
    if (checks.length === 0) return;
    let passCount = 0;
    let warnCount = 0;
    let failCount = 0;
    for (const c of checks) {
      if (c.status === 'pass') passCount++;
      else if (c.status === 'fail') failCount++;
      else warnCount++;
    }
    groups.push({ key, label, checks, passCount, warnCount, failCount });
  };

  for (const def of DOCTOR_CATEGORIES) {
    const checks = byKey.get(def.key);
    if (checks && checks.length > 0) {
      seen.add(def.key);
      pushGroup(def.key, def.label, checks);
    }
  }

  for (const [key, checks] of byKey.entries()) {
    if (!seen.has(key)) {
      const label = key.charAt(0).toUpperCase() + key.slice(1);
      pushGroup(key, label, checks);
    }
  }

  return groups;
}

export function doctorStatusBadge(status: DoctorCheckStatus): ZBadgeStatus {
  switch (status) {
    case 'pass':
      return 'success';
    case 'fail':
      return 'danger';
    case 'warn':
    default:
      return 'warning';
  }
}

export function doctorStatusLabel(status: DoctorCheckStatus): string {
  switch (status) {
    case 'pass':
      return 'OK';
    case 'fail':
      return 'Fehler';
    case 'warn':
    default:
      return 'Hinweis';
  }
}

export function formatDoctorTimestamp(raw: string): string {
  const dt = new Date(raw);
  if (Number.isNaN(dt.getTime())) return raw;
  return dt.toLocaleTimeString('de-DE', {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}

export function isDefaultTheme(scheme: string, accent: string): boolean {
  return scheme === 'dark' && accent === 'rot';
}

export function schemeLabel(scheme: string): string {
  switch (scheme) {
    case 'light':
      return 'Hell';
    case 'contrast':
      return 'Hoher Kontrast';
    case 'system':
      return 'System';
    case 'dark':
    default:
      return 'Dunkel';
  }
}

export function accentLabel(
  accentId: string,
  options: readonly AccentOption[] = ACCENT_OPTIONS,
): string {
  return options.find((a) => a.id === accentId)?.label ?? accentId;
}

export function formatThemeStatusSummary(
  scheme: string,
  resolvedScheme: string,
  accentId: string,
  options: readonly AccentOption[] = ACCENT_OPTIONS,
): string {
  const schemePart =
    scheme === 'system' ? `System (${schemeLabel(resolvedScheme)})` : schemeLabel(scheme);
  const accentPart = accentLabel(accentId, options);
  return `${schemePart} · ${accentPart}`;
}

export function resolveMcpSnippet(
  info: MCPInfo | null,
  selectedId: string,
  clients: readonly MCPClientOption[] = MCP_CLIENTS,
): string {
  if (!info?.snippets) return '';
  const direct = info.snippets[selectedId];
  if (direct) return direct;

  const client = clients.find((c) => c.id === selectedId);
  if (client) {
    for (const alias of client.aliases) {
      if (info.snippets[alias]) return info.snippets[alias];
    }
    const lowerAliases = new Set(client.aliases.map((a) => a.toLowerCase()));
    for (const [key, val] of Object.entries(info.snippets)) {
      if (lowerAliases.has(key.toLowerCase())) return val;
    }
  }
  return '';
}

export function resolveNextMcpTabIndex(key: string, index: number, total: number): number | null {
  if (total <= 0) return null;
  if (key === 'ArrowRight') return (index + 1) % total;
  if (key === 'ArrowLeft') return (index - 1 + total) % total;
  if (key === 'Home') return 0;
  if (key === 'End') return total - 1;
  return null;
}

export function mcpCategoryLabel(category: string): string {
  const lower = (category ?? '').toLowerCase();
  if (lower.includes('graph')) return 'Code-Graph';
  if (lower.includes('speicher') || lower.includes('memory') || lower.includes('ltm')) {
    return 'Langzeit-Speicher';
  }
  if (lower.includes('handoff')) return 'Handoff';
  if (lower.includes('task') || lower.includes('board')) return 'Task-Board';
  return category || 'MCP';
}

export function mcpCategoryStatus(category: string): ZBadgeStatus {
  const lower = (category ?? '').toLowerCase();
  if (lower.includes('graph')) return 'info';
  if (lower.includes('speicher') || lower.includes('memory') || lower.includes('ltm')) {
    return 'success';
  }
  if (lower.includes('handoff')) return 'warning';
  return 'neutral';
}

export function modelTierStatus(tier?: string): ZBadgeStatus {
  switch ((tier ?? '').toLowerCase()) {
    case 'planner':
      return 'info';
    case 'fast':
      return 'success';
    case 'deep':
      return 'warning';
    case 'orchestrator':
      return 'info';
    case 'standard':
    default:
      return 'neutral';
  }
}

export function modelTierLabel(tier?: string): string {
  switch ((tier ?? '').toLowerCase()) {
    case 'planner':
      return 'Planner';
    case 'fast':
      return 'Fast · 4x Quota';
    case 'deep':
      return 'Deep';
    case 'orchestrator':
      return 'Orchestrator';
    case 'standard':
      return 'Standard';
    default:
      return tier || 'Standard';
  }
}

export function isModelDiscovered(model: ModelOption): boolean {
  return Boolean((model as ModelOption & { discovered?: boolean }).discovered);
}

export function countDiscoveredModels(provider: ProviderStatus | null): number {
  if (!provider?.models) return 0;
  return provider.models.filter((m) => isModelDiscovered(m)).length;
}

export function isBackgroundDaemonRunning(d: ExtendedDaemonStatus): boolean {
  return d.backgroundRunning !== undefined ? d.backgroundRunning : d.running;
}

export function daemonModeLabel(d: ExtendedDaemonStatus): string {
  const mode = (d.mode ?? '').toLowerCase();
  if (mode === 'background') return 'Hintergrund-Daemon';
  if (mode === 'foreground') return 'Aktive Vordergrund-Instanz';
  if (isBackgroundDaemonRunning(d)) return 'Hintergrund-Daemon';
  if (d.running) return 'Aktive Vordergrund-Instanz';
  return 'Nicht aktiv';
}

export function daemonStatusBadgeStatus(d: ExtendedDaemonStatus): ZBadgeStatus {
  if (isBackgroundDaemonRunning(d)) return 'success';
  if (d.running || (d.mode ?? '').toLowerCase() === 'foreground') return 'info';
  return 'neutral';
}

export function daemonStatusBadgeText(d: ExtendedDaemonStatus): string {
  const pidPart = d.pid ? ` (PID ${d.pid})` : '';
  if (isBackgroundDaemonRunning(d)) {
    return `Hintergrund-Daemon läuft${pidPart}`;
  }
  if (d.running || (d.mode ?? '').toLowerCase() === 'foreground') {
    return `Aktive Vordergrund-Instanz${pidPart}`;
  }
  return 'Daemon nicht gestartet';
}

export function formatDaemonLogsSummary(input: DaemonLogsSummaryInput): string {
  if (input.loading) return 'Wird geladen…';
  if (input.error) return 'Fehler beim Laden';
  if (input.loaded) {
    return input.lineCount === 0 ? 'Keine Einträge' : `${input.lineCount} Zeilen geladen`;
  }
  return 'Aufklappen zum Laden';
}

export function extractDaemonLogLineCount(
  res: Pick<DaemonLogsResponse, 'logs' | 'lines'>,
): number {
  if (Array.isArray(res.lines)) {
    return res.lines.length;
  }
  const logsText = res.logs ?? '';
  return logsText.trim() ? logsText.trimEnd().split('\n').length : 0;
}

export function buildDaemonSpecs(d: ExtendedDaemonStatus): ZSpecItem[] {
  const items: ZSpecItem[] = [
    { term: 'Betriebsmodus', value: daemonModeLabel(d) },
    { term: 'Betriebssystem', value: d.os, mono: true },
  ];
  if (d.pid) {
    items.push({ term: 'Prozess-ID (PID)', value: String(d.pid), mono: true });
  }
  items.push(
    { term: 'Autostart-Datei', value: d.autostartPath, mono: true },
    { term: 'Daemon-Log', value: d.logPath, mono: true },
  );
  return items;
}

export function buildSystemSpecs(info: SystemInfo | null): ZSpecItem[] {
  if (!info) return [];
  return [
    { term: 'Version', value: info.version, mono: true },
    { term: 'Lokal (ohne Code)', value: info.localUrl, mono: true },
    { term: 'LAN-URL (mit Code)', value: info.lanUrl, mono: true },
    { term: 'Datenverzeichnis', value: info.dataDir, mono: true },
    { term: 'Token-Datei', value: info.tokenPath || 'ZENIT_OPS_TOKEN (Env)', mono: true },
  ];
}

export function splitWhitespaceTokens(raw: string): string[] {
  const trimmed = raw.trim();
  return trimmed ? trimmed.split(/\s+/) : [];
}

export function extractApiErrorMessage(err: unknown, fallback: string): string {
  const candidate = (err as { error?: { error?: string } } | null | undefined)?.error?.error;
  return typeof candidate === 'string' && candidate ? candidate : fallback;
}
