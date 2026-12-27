import { DeepSSHHost } from '../../core/devops-deep-api.service';
import {
  SSHExecResult,
  SSHGroup,
  SSHHost,
  SSHKey,
  Workspace,
} from '../../core/models';

export const DEFAULT_SSH_PORT = 22;
export const DEFAULT_SSH_USER = 'root';
export const DEFAULT_SSH_KEY_PATH = '~/.ssh/id_ed25519';

export const MAX_TERMINAL_CHARS = 150_000;
export const MAX_TERMINAL_LINES = 2_000;
export const MAX_CMD_HISTORY = 100;
export const TERMINAL_DEFAULT_COLS = 120;
export const TERMINAL_DEFAULT_ROWS = 32;

const ANSI_CSI_PATTERN = new RegExp('\\u001b\\[[0-9;?]*[A-Za-z]', 'g');
const ANSI_OSC_PATTERN = new RegExp('\\u001b\\][^\\u0007\\u001b]*(?:\\u0007|\\u001b\\\\)', 'g');

export type SSHAccessMode = 'read-only' | 'read-write';

export interface SSHHostFormDraft {
  name: string;
  host: string;
  port: number | string;
  user: string;
  keyId: string;
  keyPath: string;
  description: string;
  groupIds: string[];
}

export interface SSHGroupFormDraft {
  name: string;
  description: string;
  defaultKeyId: string;
  accessMode: SSHAccessMode;
  allowedCsv: string;
  blockedCsv: string;
  hostIds: string[];
}

export interface SSHKeyGenDraft {
  name: string;
  comment: string;
  passphrase: string;
  savePassphrase: boolean;
}

export interface SSHKeyImportDraft {
  name: string;
  path: string;
  pem: string;
  passphrase: string;
  savePassphrase: boolean;
}

export interface SSHHostHealthSummary {
  online: number;
  total: number;
}

export interface SSHTerminalSize {
  cols: number;
  rows: number;
}

export interface SSHTerminalMessage {
  type: string;
  data?: string;
  exitCode?: number;
}

export interface SSHKeyStatusBadge {
  status: 'success' | 'warning';
  label: string;
}

export interface SSHHistoryStep {
  index: number;
  draft: string;
  value: string;
}

interface SSHApiErrorShape {
  error?: { error?: string };
  message?: string;
}

export function defaultHostFormDraft(overrides: Partial<SSHHostFormDraft> = {}): SSHHostFormDraft {
  return {
    name: '',
    host: '',
    port: DEFAULT_SSH_PORT,
    user: DEFAULT_SSH_USER,
    keyId: '',
    keyPath: DEFAULT_SSH_KEY_PATH,
    description: '',
    groupIds: [],
    ...overrides,
  };
}

export function hostToFormDraft(host: SSHHost): SSHHostFormDraft {
  return {
    name: host.name,
    host: host.host,
    port: host.port,
    user: host.user,
    keyId: host.keyId ?? '',
    keyPath: host.keyPath || DEFAULT_SSH_KEY_PATH,
    description: host.description ?? '',
    groupIds: [...(host.groupIds ?? [])],
  };
}

export function defaultGroupFormDraft(): SSHGroupFormDraft {
  return {
    name: '',
    description: '',
    defaultKeyId: '',
    accessMode: 'read-only',
    allowedCsv: '',
    blockedCsv: '',
    hostIds: [],
  };
}

export function groupToFormDraft(group: SSHGroup): SSHGroupFormDraft {
  return {
    name: group.name,
    description: group.description ?? '',
    defaultKeyId: group.defaultKeyId ?? '',
    accessMode: group.accessMode === 'read-write' ? 'read-write' : 'read-only',
    allowedCsv: (group.allowedCommands ?? []).join(', '),
    blockedCsv: (group.blockedCommands ?? []).join(', '),
    hostIds: [...(group.hostIds ?? [])],
  };
}

export function defaultKeyGenDraft(): SSHKeyGenDraft {
  return {
    name: '',
    comment: '',
    passphrase: '',
    savePassphrase: true,
  };
}

export function defaultKeyImportDraft(overrides: Partial<SSHKeyImportDraft> = {}): SSHKeyImportDraft {
  return {
    name: '',
    path: '',
    pem: '',
    passphrase: '',
    savePassphrase: true,
    ...overrides,
  };
}

export function toggleIdInList(list: readonly string[], id: string, checked: boolean): string[] {
  if (checked) {
    return list.includes(id) ? [...list] : [...list, id];
  }
  return list.filter((item) => item !== id);
}

export function parseCsvList(raw: string): string[] {
  return raw
    .split(',')
    .map((s) => s.trim())
    .filter((s) => s.length > 0);
}

export function extractApiError(err: unknown, fallback: string): string {
  if (!err || typeof err !== 'object') {
    return fallback;
  }
  const e = err as SSHApiErrorShape;
  return e.error?.error || e.message || fallback;
}

export function keyNameById(keys: readonly SSHKey[], keyId: string): string {
  return keys.find((k) => k.id === keyId)?.name ?? keyId;
}

export function groupNameById(groups: readonly SSHGroup[], groupId: string): string {
  return groups.find((g) => g.id === groupId)?.name ?? groupId;
}

export function hostNameById(hosts: readonly SSHHost[], hostId: string): string {
  const h = hosts.find((x) => x.id === hostId);
  return h ? `${h.name} (${h.user}@${h.host}:${h.port})` : hostId;
}

export function formatGroupNames(groups: readonly SSHGroup[], groupIds: readonly string[]): string {
  return groupIds.map((id) => groupNameById(groups, id)).join(', ');
}

export function resolveHostKeyLabel(
  host: SSHHost,
  keys: readonly SSHKey[],
  groups: readonly SSHGroup[],
): string {
  if (host.keyId) {
    const k = keys.find((x) => x.id === host.keyId);
    if (k) return `${k.name} (Vault)`;
  }
  for (const gid of host.groupIds ?? []) {
    const g = groups.find((x) => x.id === gid);
    if (g?.defaultKeyId) {
      const k = keys.find((x) => x.id === g.defaultKeyId);
      if (k) return `${k.name} (Gruppe ${g.name})`;
    }
  }
  return host.keyPath || DEFAULT_SSH_KEY_PATH;
}

export function isKeyPathRegistered(keys: readonly SSHKey[], path: string): boolean {
  return keys.some((k) => k.privateKeyPath === path);
}

export function hostKeyFingerprint(host: SSHHost): string {
  return ((host as DeepSSHHost).hostKeyFingerprint ?? '').trim();
}

export function filterLockedKeys(keys: readonly SSHKey[]): SSHKey[] {
  return keys.filter((k) => Boolean(k.encrypted) && !k.unlocked);
}

export function computeFleetSummary(
  healthMap: Readonly<Record<string, SSHExecResult>>,
): SSHHostHealthSummary | null {
  const ids = Object.keys(healthMap);
  if (ids.length === 0) return null;
  const online = ids.filter((id) => healthMap[id]?.ok).length;
  return { online, total: ids.length };
}

export function hostsUsingKey(hosts: readonly SSHHost[], keyId: string): SSHHost[] {
  return hosts.filter((h) => h.keyId === keyId);
}

export function computeGroupAssignmentsMap(
  workspaces: readonly Workspace[],
): Record<string, string[]> {
  const map: Record<string, string[]> = {};
  const add = (gid: string, label: string): void => {
    if (!map[gid]) map[gid] = [];
    if (!map[gid].includes(label)) map[gid].push(label);
  };
  for (const ws of workspaces) {
    for (const gid of ws.sshGroups ?? []) {
      add(gid, `${ws.name} (Workspace)`);
    }
    for (const layer of ws.layers ?? []) {
      for (const gid of layer.sshGroups ?? []) {
        add(gid, `${ws.name} / ${layer.name || layer.id}`);
      }
    }
  }
  return map;
}

export function keyStatusBadge(key: SSHKey): SSHKeyStatusBadge | null {
  if (key.hasSavedPassphrase && key.unlocked) {
    return { status: 'success', label: 'Passphrase gespeichert' };
  }
  if (key.unlocked) {
    return { status: 'success', label: 'Entsperrt (RAM)' };
  }
  if (key.hasSavedPassphrase) {
    return { status: 'warning', label: 'Gespeichert (gesperrt)' };
  }
  if (key.encrypted) {
    return { status: 'warning', label: 'Passphrase nötig' };
  }
  return null;
}

export function sanitizeTerminalChunk(chunk: string): string {
  return chunk
    .replace(ANSI_OSC_PATTERN, '')
    .replace(ANSI_CSI_PATTERN, '')
    .replace(/\r\n/g, '\n');
}

export function capTerminalScrollback(text: string): string {
  let out = text;
  let truncated = false;

  if (out.length > MAX_TERMINAL_CHARS) {
    out = out.slice(out.length - MAX_TERMINAL_CHARS);
    const firstNewline = out.indexOf('\n');
    if (firstNewline >= 0 && firstNewline < 512) {
      out = out.slice(firstNewline + 1);
    }
    truncated = true;
  }

  const lines = out.split('\n');
  if (lines.length > MAX_TERMINAL_LINES) {
    out = lines.slice(lines.length - MAX_TERMINAL_LINES).join('\n');
    truncated = true;
  }

  if (truncated && !out.startsWith('[… ältere Ausgabe gekürzt …]')) {
    out = `[… ältere Ausgabe gekürzt (Limit: ${MAX_TERMINAL_LINES} Zeilen / 150 KB) …]\n${out}`;
  }
  return out;
}

export function computeTerminalGrid(
  clientWidth: number,
  clientHeight: number,
  padX: number,
  padY: number,
  fontSize: number,
  rawLineHeight: number,
): SSHTerminalSize {
  if (clientWidth <= 0 || clientHeight <= 0) {
    return { cols: TERMINAL_DEFAULT_COLS, rows: TERMINAL_DEFAULT_ROWS };
  }
  const safeFontSize = fontSize > 0 ? fontSize : 13;
  const lineHeight = Number.isFinite(rawLineHeight) && rawLineHeight > 0
    ? rawLineHeight
    : safeFontSize * 1.45;
  const charWidth = safeFontSize * 0.62;
  const innerW = Math.max(240, clientWidth - padX);
  const innerH = Math.max(160, clientHeight - padY);
  const cols = Math.min(240, Math.max(40, Math.floor(innerW / charWidth)));
  const rows = Math.min(100, Math.max(12, Math.floor(innerH / lineHeight)));
  return { cols, rows };
}

export function pushCommandHistory(
  history: readonly string[],
  rawCommand: string,
  maxItems = MAX_CMD_HISTORY,
): string[] {
  const trimmed = rawCommand.trim();
  if (!trimmed || history[history.length - 1] === trimmed) {
    return [...history];
  }
  const next = [...history, trimmed];
  return next.length > maxItems ? next.slice(next.length - maxItems) : next;
}

export function nextHistoryStep(
  history: readonly string[],
  currentIndex: number,
  draft: string,
  currentInput: string,
  direction: 'up' | 'down',
): SSHHistoryStep | null {
  if (direction === 'up') {
    if (history.length === 0) return null;
    if (currentIndex === -1) {
      const nextIndex = history.length - 1;
      return { index: nextIndex, draft: currentInput, value: history[nextIndex] };
    }
    const nextIndex = currentIndex > 0 ? currentIndex - 1 : currentIndex;
    return { index: nextIndex, draft, value: history[nextIndex] };
  }
  if (currentIndex === -1) return null;
  if (currentIndex < history.length - 1) {
    const nextIndex = currentIndex + 1;
    return { index: nextIndex, draft, value: history[nextIndex] };
  }
  return { index: -1, draft, value: draft };
}

export function parseTerminalWsMessage(raw: unknown): SSHTerminalMessage | null {
  if (typeof raw !== 'string') return null;
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== 'object') return null;
    const obj = parsed as Record<string, unknown>;
    if (typeof obj['type'] !== 'string') return null;
    return {
      type: obj['type'],
      data: typeof obj['data'] === 'string' ? obj['data'] : undefined,
      exitCode: typeof obj['exitCode'] === 'number' ? obj['exitCode'] : undefined,
    };
  } catch {
    return null;
  }
}

export function buildTerminalWsUrl(
  protocol: string,
  host: string,
  hostId: string,
  size: SSHTerminalSize,
  ticket = '',
  token = '',
): string {
  const wsProto = protocol === 'https:' ? 'wss:' : 'ws:';
  const params = new URLSearchParams({
    cols: String(size.cols),
    rows: String(size.rows),
  });
  if (ticket) {
    params.set('ticket', ticket);
  } else if (token) {
    params.set('token', token);
  }
  return `${wsProto}//${host}/api/ssh/${encodeURIComponent(hostId)}/ws?${params.toString()}`;
}
