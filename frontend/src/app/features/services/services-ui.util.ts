import type { ZBadgeStatus, ZSegmentOption } from 'zenit-ui';
import type {
  DeepServiceRuntime,
  DockerContainerInspect,
  ServiceRestartPolicy,
} from '../../core/devops-deep-api.service';
import type {
  DockerActionResult,
  DockerContainerInfo,
  EnvVarEntry,
  LayerConfig,
  PortInfo,
  ServiceLogLine,
  ServiceRuntime,
} from '../../core/models';

export type ServicesHubTab = 'services' | 'docker' | 'env';
export type EnvStatusFilter = 'all' | 'present' | 'missing' | 'empty' | 'process_only' | 'extra';
export type DockerDetailTab = 'logs' | 'inspect' | 'stats' | 'exec';
export type ServiceControlAction = 'start' | 'stop' | 'restart';
export type ServiceBusyAction = ServiceControlAction | 'delete' | '';
export type DockerContainerAction = 'start' | 'stop' | 'restart';
export type DockerContainerBusyAction = DockerContainerAction | 'rm' | '';

export interface LogClearedMarker {
  ts: string;
  skipSameTs: number;
}

export interface CustomServiceFormDraft {
  name: string;
  category: string;
  command: string;
  port: string;
  healthUrl: string;
  workingDir: string;
  restartPolicy: ServiceRestartPolicy;
  maxRestarts: string;
  dependsOn: string;
}

export interface EnvVarEditorDraft {
  open: boolean;
  isCustomKey: boolean;
  key: string;
  value: string;
  targetFile: string;
  layerId: string;
  forceSecret: boolean;
}

export interface EnvVarFilterOptions {
  query: string;
  statusFilter: EnvStatusFilter;
  filterByLayer: boolean;
  selectedLayerId: string;
  layers: readonly LayerConfig[];
}

export const SERVICE_CATEGORIES: readonly { value: string; label: string }[] = [
  { value: 'frontend', label: 'Frontend' },
  { value: 'backend', label: 'Backend' },
  { value: 'database', label: 'Datenbank' },
  { value: 'worker', label: 'Worker' },
  { value: 'custom', label: 'Benutzerdefiniert' },
];

export const RESTART_POLICY_OPTIONS: readonly { value: ServiceRestartPolicy; label: string }[] = [
  { value: 'never', label: 'Nie (never)' },
  { value: 'on-failure', label: 'Bei Fehler (on-failure)' },
  { value: 'always', label: 'Immer (always)' },
];

export const ENV_STATUS_OPTIONS: readonly { value: EnvStatusFilter; label: string }[] = [
  { value: 'all', label: 'Alle Status' },
  { value: 'missing', label: 'Fehlend' },
  { value: 'empty', label: 'Leer' },
  { value: 'present', label: 'Vorhanden' },
  { value: 'process_only', label: 'Nur Prozess' },
  { value: 'extra', label: 'Extra' },
];

export const DOCKER_LOG_TAIL_OPTIONS: readonly number[] = [80, 120, 250, 500];

export const DOCKER_EXEC_PRESETS: readonly string[] = ['ls -la', 'env', 'ps aux', 'df -h'];

export const DOCKER_DETAIL_TAB_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'logs', label: 'Logs' },
  { value: 'inspect', label: 'Inspect' },
  { value: 'stats', label: 'Stats (CPU/RAM)' },
  { value: 'exec', label: 'Exec (Befehl)' },
];

export const SECRET_KEY_PATTERN =
  /(secret|token|password|passwd|pwd|api[_-]?key|private[_-]?key|auth|dsn|credential|jwt|signing|webhook|cert)/i;

const NUMBER_FMT_DE = new Intl.NumberFormat('de-DE');

export function createInitialCustomServiceDraft(): CustomServiceFormDraft {
  return {
    name: '',
    category: 'custom',
    command: '',
    port: '',
    healthUrl: '',
    workingDir: '',
    restartPolicy: 'never',
    maxRestarts: '3',
    dependsOn: '',
  };
}

export function createClosedEnvEditorDraft(): EnvVarEditorDraft {
  return {
    open: false,
    isCustomKey: false,
    key: '',
    value: '',
    targetFile: '',
    layerId: '',
    forceSecret: false,
  };
}

export function isServicesHubTab(value: string): value is ServicesHubTab {
  return value === 'services' || value === 'docker' || value === 'env';
}

export function isDockerDetailTab(value: string): value is DockerDetailTab {
  return value === 'logs' || value === 'inspect' || value === 'stats' || value === 'exec';
}

export function isRestartPolicy(value: string): value is ServiceRestartPolicy {
  return value === 'never' || value === 'on-failure' || value === 'always';
}

export function isEnvStatusFilter(value: string): value is EnvStatusFilter {
  return (
    value === 'all' ||
    value === 'present' ||
    value === 'missing' ||
    value === 'empty' ||
    value === 'process_only' ||
    value === 'extra'
  );
}

export function parseCsv(raw: string): string[] {
  return raw
    .split(',')
    .map((s) => s.trim())
    .filter((s) => s.length > 0);
}

export function tokenizeCommand(raw: string): string[] {
  const out: string[] = [];
  const re = /"([^"]*)"|'([^']*)'|(\S+)/g;
  let match: RegExpExecArray | null;
  while ((match = re.exec(raw)) !== null) {
    const token = match[1] ?? match[2] ?? match[3] ?? '';
    if (token.length > 0) {
      out.push(token);
    }
  }
  return out;
}

export function isSecretEnvKey(key: string, forceSecret = false): boolean {
  if (forceSecret) return true;
  return SECRET_KEY_PATTERN.test(key.trim());
}

export function isServiceActive(svc: ServiceRuntime): boolean {
  return svc.status === 'running' || svc.status === 'healthy' || svc.status === 'starting';
}

export function serviceStatusBadge(status: string): ZBadgeStatus {
  switch (status) {
    case 'healthy':
      return 'success';
    case 'running':
    case 'starting':
      return 'info';
    case 'crashed':
      return 'danger';
    default:
      return 'neutral';
  }
}

export function serviceStatusLabel(status: string): string {
  switch (status) {
    case 'healthy':
      return 'Gesund';
    case 'running':
      return 'Läuft';
    case 'starting':
      return 'Startet…';
    case 'crashed':
      return 'Abgestürzt';
    case 'stopped':
      return 'Gestoppt';
    default:
      return status || 'Unbekannt';
  }
}

export function categoryLabel(category: string): string {
  switch (category) {
    case 'frontend':
      return 'Frontend';
    case 'backend':
      return 'Backend';
    case 'database':
      return 'Datenbank';
    case 'worker':
      return 'Worker';
    case 'custom':
      return 'Benutzerdefiniert';
    default:
      return category || 'Service';
  }
}

export function serviceRestartCount(svc: ServiceRuntime): number {
  return (svc as DeepServiceRuntime).restartCount ?? 0;
}

export function serviceRestartPolicy(svc: ServiceRuntime): string {
  return ((svc as DeepServiceRuntime).spec.restartPolicy ?? '').trim();
}

export function serviceMaxRestarts(svc: ServiceRuntime): number {
  return (svc as DeepServiceRuntime).spec.maxRestarts ?? 0;
}

export function serviceDependsOn(svc: ServiceRuntime): string[] {
  return (svc as DeepServiceRuntime).spec.dependsOn ?? [];
}

export function portBadgeStatus(p: PortInfo): ZBadgeStatus {
  if (!p.inUse) return 'neutral';
  return p.managed ? 'success' : 'warning';
}

export function portStatusLabel(p: PortInfo): string {
  if (!p.inUse) return 'Frei';
  return p.managed ? 'Belegt' : 'Extern belegt';
}

export function logStreamBadge(stream: string): ZBadgeStatus {
  if (stream === 'stderr') return 'danger';
  if (stream === 'system') return 'info';
  return 'neutral';
}

export function logLevelBadge(level: string): ZBadgeStatus {
  if (level === 'error') return 'danger';
  if (level === 'warn') return 'warning';
  return 'neutral';
}

export function logLevelLabel(level: string): string {
  if (level === 'error') return 'ERROR';
  if (level === 'warn') return 'WARN';
  return 'INFO';
}

export function buildClearLogsMarker(lines: readonly ServiceLogLine[]): LogClearedMarker | null {
  if (lines.length === 0) return null;
  const lastTs = lines[lines.length - 1].timestamp;
  let sameCount = 0;
  for (const line of lines) {
    if (line.timestamp === lastTs) {
      sameCount++;
    }
  }
  return { ts: lastTs, skipSameTs: sameCount };
}

export function filterVisibleServiceLogs(
  lines: readonly ServiceLogLine[],
  marker: LogClearedMarker | null,
): ServiceLogLine[] {
  if (!marker) return [...lines];

  const markerMs = Date.parse(marker.ts);
  let skippedSameTs = 0;
  const out: ServiceLogLine[] = [];
  for (const line of lines) {
    const lineMs = Date.parse(line.timestamp);
    const cmp =
      Number.isFinite(lineMs) && Number.isFinite(markerMs)
        ? lineMs - markerMs
        : line.timestamp.localeCompare(marker.ts);
    if (cmp < 0) continue;
    if (cmp === 0 && skippedSameTs < marker.skipSameTs) {
      skippedSameTs++;
      continue;
    }
    out.push(line);
  }
  return out;
}

export function filterServiceLogs(
  lines: readonly ServiceLogLine[],
  query: string,
  errorsOnly: boolean,
): ServiceLogLine[] {
  const normalizedQuery = query.trim().toLowerCase();

  return lines.filter((line) => {
    if (errorsOnly) {
      const isErrOrWarn =
        line.level === 'error' || line.level === 'warn' || line.stream === 'stderr';
      if (!isErrOrWarn) return false;
    }
    if (!normalizedQuery) return true;
    return (
      line.text.toLowerCase().includes(normalizedQuery) ||
      line.stream.toLowerCase().includes(normalizedQuery) ||
      line.level.toLowerCase().includes(normalizedQuery)
    );
  });
}

export function formatLogsForCopy(lines: readonly ServiceLogLine[]): string {
  return lines
    .map(
      (line) =>
        `[${formatTimeDe(line.timestamp)}] [${line.stream || 'stdout'}] [${logLevelLabel(line.level)}] ${line.text}`,
    )
    .join('\n');
}

export function buildAiDebugFocus(
  svc: ServiceRuntime,
  allLogs: readonly ServiceLogLine[],
  searchQuery: string,
): string {
  const recentErrors = allLogs
    .filter((l) => l.level === 'error' || l.stream === 'stderr')
    .slice(-10)
    .map((l) => l.text)
    .join('\n');

  const query = searchQuery.trim();
  const parts: string[] = [
    `Analysiere die aktuellen Fehler im Service „${svc.spec.name}“ (${svc.spec.command}), behebe die Ursache im Code und verifiziere den Fix.`,
  ];
  if (query) {
    parts.push(`Aktiver Log-Filter: "${query}"`);
  }
  if (recentErrors) {
    parts.push(`Letzte Fehlerzeilen:\n${recentErrors}`);
  }
  return parts.join('\n\n');
}

export function isContainerRunning(c: DockerContainerInfo): boolean {
  return (c.state ?? '').toLowerCase() === 'running';
}

export function containerStateBadge(state: string): ZBadgeStatus {
  const normalized = (state ?? '').toLowerCase();
  if (normalized === 'running') return 'success';
  if (normalized === 'restarting' || normalized === 'paused') return 'warning';
  if (normalized === 'dead' || normalized === 'exited') return 'danger';
  return 'neutral';
}

export function containerStateLabel(state: string): string {
  const normalized = (state ?? '').toLowerCase();
  switch (normalized) {
    case 'running':
      return 'Läuft';
    case 'exited':
      return 'Beendet';
    case 'paused':
      return 'Pausiert';
    case 'restarting':
      return 'Neustart';
    case 'created':
      return 'Erstellt';
    case 'dead':
      return 'Defekt';
    default:
      return state || 'Unbekannt';
  }
}

export function formatInspectJson(ins: DockerContainerInspect): string {
  try {
    return JSON.stringify(ins, null, 2);
  } catch {
    return '';
  }
}

export function extractDockerActionResult(err: unknown): DockerActionResult | null {
  if (!err || typeof err !== 'object') return null;
  const body = (err as { error?: unknown }).error;
  if (!body || typeof body !== 'object') return null;
  const result = (body as { result?: unknown }).result;
  if (!result || typeof result !== 'object') return null;
  const candidate = result as Partial<DockerActionResult>;
  if (typeof candidate.ok === 'boolean' && typeof candidate.action === 'string') {
    return candidate as DockerActionResult;
  }
  return null;
}

export function hygieneScoreBadge(score: number): ZBadgeStatus {
  if (score >= 80) return 'success';
  if (score >= 50) return 'warning';
  return 'danger';
}

export function envStatusBadge(status: string): ZBadgeStatus {
  switch (status) {
    case 'present':
      return 'success';
    case 'missing':
      return 'danger';
    case 'empty':
      return 'warning';
    case 'process_only':
      return 'info';
    default:
      return 'neutral';
  }
}

export function envStatusLabel(status: string): string {
  switch (status) {
    case 'present':
      return 'Vorhanden';
    case 'missing':
      return 'Fehlend';
    case 'empty':
      return 'Leer';
    case 'process_only':
      return 'Nur Prozess';
    case 'extra':
      return 'Extra';
    default:
      return status || 'Unbekannt';
  }
}

export function envVarRowKey(v: EnvVarEntry): string {
  return `${v.key}::${v.layerName ?? ''}::${v.repoPath ?? ''}`;
}

export function pickEnvFileForEntry(entry: EnvVarEntry): string {
  for (const def of entry.definedIn ?? []) {
    const trimmed = def.trim();
    if (!trimmed || trimmed === 'process') continue;
    const lower = trimmed.toLowerCase();
    if (lower.endsWith('.example') || lower.endsWith('.sample') || lower.endsWith('.template')) {
      continue;
    }
    return trimmed;
  }
  return entry.status === 'present' || entry.status === 'empty' || entry.status === 'extra'
    ? '.env'
    : '';
}

export function canDeleteEnvVar(v: EnvVarEntry): boolean {
  if (v.status === 'missing' || v.status === 'process_only') return false;
  return pickEnvFileForEntry(v) !== '';
}

export function resolveLayerIdForEntry(
  entry: EnvVarEntry,
  layers: readonly LayerConfig[],
  fallbackLayerId: string,
): string {
  if (layers.length === 0) return '';
  const name = (entry.layerName ?? '').trim().toLowerCase();
  if (name) {
    const byName = layers.find(
      (l) => l.name.trim().toLowerCase() === name || l.id.trim().toLowerCase() === name,
    );
    if (byName) return byName.id;
  }
  return fallbackLayerId;
}

export function filterEnvVars(
  vars: readonly EnvVarEntry[],
  opts: EnvVarFilterOptions,
): EnvVarEntry[] {
  const query = opts.query.trim().toLowerCase();
  const selectedLayer = opts.selectedLayerId
    ? opts.layers.find((l) => l.id === opts.selectedLayerId) ?? null
    : null;

  return vars.filter((v) => {
    if (opts.filterByLayer && opts.layers.length > 0) {
      if (!opts.selectedLayerId) {
        if (v.layerName && v.layerName.trim() !== '') return false;
      } else if (selectedLayer) {
        const entryLayer = (v.layerName ?? '').trim().toLowerCase();
        if (
          entryLayer !== selectedLayer.name.trim().toLowerCase() &&
          entryLayer !== selectedLayer.id.trim().toLowerCase()
        ) {
          return false;
        }
      }
    }
    if (opts.statusFilter !== 'all' && v.status !== opts.statusFilter) return false;
    if (!query) return true;
    if (v.key.toLowerCase().includes(query)) return true;
    if ((v.layerName ?? '').toLowerCase().includes(query)) return true;
    if ((v.sources ?? []).some((s) => s.toLowerCase().includes(query))) return true;
    if ((v.definedIn ?? []).some((d) => d.toLowerCase().includes(query))) return true;
    return false;
  });
}

export function clampPercent(value: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.max(0, Math.min(100, value));
}

export function formatNumberDe(value: number): string {
  return NUMBER_FMT_DE.format(Number.isFinite(value) ? value : 0);
}

export function formatTimeDe(iso?: string): string {
  if (!iso) return '—';
  const dt = new Date(iso);
  if (Number.isNaN(dt.getTime())) return iso;
  return dt.toLocaleTimeString('de-DE', {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}
