import { ZBadgeStatus } from 'zenit-ui';
import {
  AgentMigrationResult,
  DetectedTech,
  MCPProbeResult,
  MCPServerSpec,
  ModelOption,
  PlannedFile,
  ProviderStatus,
} from '../../core/models';

export interface EffortOption {
  value: string;
  label: string;
}

export interface CustomMcpBuildResult {
  spec?: MCPServerSpec;
  error?: string;
}

export interface PlaygroundArgsParseResult {
  args?: Record<string, unknown>;
  error?: string;
}

export const EFFORT_OPTIONS: readonly EffortOption[] = [
  { value: '', label: 'Provider-Standard' },
  { value: 'low', label: 'Niedrig (schnell)' },
  { value: 'medium', label: 'Mittel (ausgewogen)' },
  { value: 'high', label: 'Hoch (empfohlen für Architektur)' },
  { value: 'xhigh', label: 'Maximal (tiefe Analyse)' },
];

export const MCP_TOOL_DEFAULT_ARGS: Readonly<Record<string, string>> = {
  zenit_migrate_agent: '{\n  "dryRun": true,\n  "includeClaude": true\n}',
  zenit_graph_query: '{\n  "query": "server"\n}',
  zenit_graph_path: '{\n  "from": "server",\n  "to": "runner"\n}',
  zenit_graph_explain: '{\n  "node": "internal/server"\n}',
  zenit_graph_report: '{}',
  zenit_memory_search: '{\n  "query": "architecture"\n}',
  zenit_memory_save: '{\n  "type": "convention",\n  "title": "Beispiel-Notiz",\n  "content": "Kurze Beschreibung der Entscheidung"\n}',
  zenit_handoff_latest: '{}',
  zenit_tasks_list: '{}',
  zenit_task_update: '{\n  "taskId": "",\n  "status": "in_progress"\n}',
  zenit_browser_navigate: '{\n  "url": "http://127.0.0.1:4200"\n}',
  zenit_browser_dom: '{\n  "maxChars": 4000\n}',
  zenit_browser_click: '{\n  "selector": "button"\n}',
  zenit_browser_type: '{\n  "selector": "input",\n  "text": "hello"\n}',
  zenit_browser_eval: '{\n  "expression": "document.title"\n}',
  zenit_browser_screenshot: '{\n  "fullPage": false\n}',
  zenit_browser_console: '{}',
  zenit_browser_test: '{\n  "preset": "smoke",\n  "baseUrl": "http://127.0.0.1:4200"\n}',
  zenit_env_analyze: '{}',
  zenit_env_status: '{}',
  zenit_service_list: '{}',
  zenit_service_logs: '{\n  "serviceId": "",\n  "limit": 50\n}',
  zenit_worktree_list: '{}',
  zenit_worktree_create: '{\n  "name": "sandbox-demo",\n  "baseRef": "HEAD"\n}',
  zenit_env_check: '{}',
};

const NUMBER_FMT_DE = new Intl.NumberFormat('de-DE');

export function getDefaultToolArgs(toolName: string): string {
  return MCP_TOOL_DEFAULT_ARGS[toolName] ?? '{}';
}

export function normalizeAgentMigrationResult(
  res: AgentMigrationResult,
): AgentMigrationResult {
  return {
    ...res,
    migrated: res.migrated ?? [],
    merged: res.merged ?? [],
    claudeImported: res.claudeImported ?? [],
    skipped: res.skipped ?? [],
    removedLegacy: res.removedLegacy ?? [],
  };
}

export function hasMigrationDetails(mig: AgentMigrationResult): boolean {
  return (
    mig.migrated.length > 0 ||
    mig.merged.length > 0 ||
    mig.claudeImported.length > 0 ||
    mig.removedLegacy.length > 0 ||
    mig.skipped.length > 0
  );
}

export function mergeAllMcps(
  recommended: readonly MCPServerSpec[],
  custom: readonly MCPServerSpec[],
): MCPServerSpec[] {
  const recIds = new Set(recommended.map((m) => m.id));
  const extras = custom.filter((m) => !recIds.has(m.id));
  return [...recommended, ...extras];
}

export function mergePreviewFiles(
  planned: readonly PlannedFile[],
  mcpFiles: readonly PlannedFile[],
): PlannedFile[] {
  if (mcpFiles.length === 0) {
    return [...planned];
  }
  const byPath = new Map<string, PlannedFile>();
  for (const file of planned) {
    byPath.set(file.path, file);
  }
  for (const file of mcpFiles) {
    byPath.set(file.path, file);
  }
  return Array.from(byPath.values());
}

export function toggleIdInList(
  list: readonly string[],
  id: string,
  checked?: boolean,
): string[] {
  if (checked === undefined) {
    return list.includes(id)
      ? list.filter((item) => item !== id)
      : [...list, id];
  }
  if (checked) {
    return list.includes(id) ? [...list] : [...list, id];
  }
  return list.filter((item) => item !== id);
}

export function buildCustomMcpSpec(
  idRaw: string,
  nameRaw: string,
  commandRaw: string,
  argsRaw: string,
  existingMcps: readonly MCPServerSpec[],
): CustomMcpBuildResult {
  const id = idRaw.trim().replace(/\s+/g, '-').toLowerCase();
  const name = nameRaw.trim();
  const command = commandRaw.trim();
  const args = argsRaw
    .trim()
    .split(/\s+/)
    .filter((part) => part.length > 0);

  if (!id || !name || !command) {
    return {
      error: 'Bitte mindestens Server-ID, Anzeigename und Befehl angeben.',
    };
  }

  if (existingMcps.some((m) => m.id === id)) {
    return {
      error: `Ein MCP-Server mit der ID „${id}“ existiert bereits.`,
    };
  }

  return {
    spec: {
      id,
      name,
      category: 'custom',
      description: 'Benutzerdefinierter MCP-Server',
      reason: 'Manuell im KI-Umgebungs-Architekten hinzugefügt.',
      transport: 'stdio',
      command,
      args,
      selectedByDefault: true,
    },
  };
}

export function parsePlaygroundArgsJson(
  rawJson: string,
): PlaygroundArgsParseResult {
  const trimmed = rawJson.trim();
  if (!trimmed) {
    return { args: {} };
  }
  try {
    const parsed: unknown = JSON.parse(trimmed);
    if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) {
      return {
        error:
          'JSON-Argumente müssen ein JSON-Objekt sein (z. B. {"query": "server"}).',
      };
    }
    return { args: parsed as Record<string, unknown> };
  } catch (parseErr: unknown) {
    const detail =
      parseErr instanceof Error ? parseErr.message : 'Ungültige JSON-Syntax';
    return { error: `Ungültiges JSON in den Argumenten: ${detail}` };
  }
}

export function resolveAntigravityDefaultModel(
  providers: readonly ProviderStatus[],
): string {
  const match = providers.find((p) => p.id === 'antigravity');
  const hasNeon = (match?.models ?? []).some((m) => m.id === 'gemini-4-neon');
  return hasNeon ? 'gemini-4-neon' : match?.models?.[0]?.id || 'gemini-4-neon';
}

export function resolveModelOptions(
  providers: readonly ProviderStatus[],
  selectedProvider: string,
): ModelOption[] {
  const match = providers.find((p) => p.id === selectedProvider);
  const list = [...(match?.models ?? [])];

  if (
    selectedProvider === 'antigravity' &&
    !list.some((m) => m.id === 'gemini-4-neon')
  ) {
    list.unshift({ id: 'gemini-4-neon', label: 'Gemini 4 Neon' });
  }
  if (list.length > 0) {
    return list;
  }

  const seen = new Set<string>();
  const fallback: ModelOption[] = [];
  for (const provider of providers) {
    for (const model of provider.models ?? []) {
      if (!seen.has(model.id)) {
        seen.add(model.id);
        fallback.push(model);
      }
    }
  }
  return fallback;
}

export function formatProbeCommand(probe: MCPProbeResult): string {
  const args = (probe.args ?? []).join(' ');
  return args ? `${probe.command} ${args}` : probe.command;
}

export function formatToolOutput(output: unknown): string {
  if (output === null || output === undefined) return 'null';
  if (typeof output === 'string') return output;
  try {
    return JSON.stringify(output, null, 2);
  } catch {
    return String(output);
  }
}

export function formatMcpCommand(spec: MCPServerSpec): string {
  if (spec.transport === 'http' && spec.url) {
    return `HTTP ${spec.url}`;
  }
  const args = (spec.args ?? []).join(' ');
  return args ? `${spec.command} ${args}` : spec.command;
}

export function confidenceBadgeStatus(
  confidence: DetectedTech['confidence'],
): ZBadgeStatus {
  if (confidence === 'high') return 'success';
  if (confidence === 'user_override') return 'info';
  return 'warning';
}

export function confidenceLabel(
  confidence: DetectedTech['confidence'],
): string {
  if (confidence === 'high') return 'Sicher';
  if (confidence === 'user_override') return 'Manuell';
  return 'Vermutet';
}

export function techCategoryLabel(category: string): string {
  switch (category) {
    case 'language':
      return 'Sprache';
    case 'framework':
      return 'Framework';
    case 'database':
      return 'Datenbank';
    case 'devops':
      return 'DevOps';
    case 'testing':
      return 'Tests';
    case 'design_system':
      return 'UI-System';
    default:
      return category || 'Stack';
  }
}

export function fileActionBadgeStatus(
  action: PlannedFile['action'],
): ZBadgeStatus {
  switch (action) {
    case 'create':
      return 'success';
    case 'merge':
      return 'info';
    case 'update':
      return 'warning';
    default:
      return 'neutral';
  }
}

export function fileActionLabel(action: PlannedFile['action']): string {
  switch (action) {
    case 'create':
      return 'Neu';
    case 'merge':
      return 'Merge';
    case 'update':
      return 'Update';
    default:
      return 'Übersprungen';
  }
}

export function formatNumberDe(value: number): string {
  return NUMBER_FMT_DE.format(Number.isFinite(value) ? value : 0);
}

export function previewLineSummary(preview: string): string {
  const lines = preview.split('\n').length;
  return `${formatNumberDe(lines)}\u00a0Zeilen`;
}

export function formatTimestampDe(iso?: string): string {
  if (!iso) return '—';
  const dt = new Date(iso);
  if (Number.isNaN(dt.getTime())) return iso;
  return dt.toLocaleString('de-DE', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

export function extractEnvSetupError(err: unknown, fallback: string): string {
  if (typeof err === 'object' && err !== null) {
    const record = err as Record<string, unknown>;
    const nested = record['error'];
    if (typeof nested === 'object' && nested !== null) {
      const msg =
        (nested as Record<string, unknown>)['error'] ??
        (nested as Record<string, unknown>)['message'];
      if (typeof msg === 'string' && msg.trim()) return msg;
    }
    if (typeof nested === 'string' && nested.trim()) return nested;
    if (typeof record['message'] === 'string' && record['message'].trim()) {
      return record['message'];
    }
  }
  return fallback;
}
