import { describe, expect, it } from 'vitest';
import { DeepSSHHost } from '../../core/devops-deep-api.service';
import {
  SSHExecResult,
  SSHGroup,
  SSHHost,
  SSHKey,
  Workspace,
} from '../../core/models';
import {
  DEFAULT_SSH_KEY_PATH,
  DEFAULT_SSH_PORT,
  DEFAULT_SSH_USER,
  MAX_TERMINAL_CHARS,
  MAX_TERMINAL_LINES,
  TERMINAL_DEFAULT_COLS,
  TERMINAL_DEFAULT_ROWS,
  buildTerminalWsUrl,
  capTerminalScrollback,
  computeFleetSummary,
  computeGroupAssignmentsMap,
  computeTerminalGrid,
  defaultGroupFormDraft,
  defaultHostFormDraft,
  defaultKeyGenDraft,
  defaultKeyImportDraft,
  extractApiError,
  filterLockedKeys,
  formatGroupNames,
  groupNameById,
  groupToFormDraft,
  hostKeyFingerprint,
  hostNameById,
  hostToFormDraft,
  hostsUsingKey,
  isKeyPathRegistered,
  keyNameById,
  keyStatusBadge,
  nextHistoryStep,
  parseCsvList,
  parseTerminalWsMessage,
  pushCommandHistory,
  resolveHostKeyLabel,
  sanitizeTerminalChunk,
  toggleIdInList,
} from './ssh-ui.util';

const sampleKeys: SSHKey[] = [
  {
    id: 'k-1',
    name: 'Prod Deploy',
    algorithm: 'ssh-ed25519',
    privateKeyPath: '/home/user/.ssh/id_prod',
    publicKey: 'ssh-ed25519 AAAA',
    fingerprint: 'SHA256:aaa',
    managed: true,
    createdAt: '2026-01-01T00:00:00Z',
  },
  {
    id: 'k-2',
    name: 'Group Key',
    algorithm: 'ssh-ed25519',
    privateKeyPath: '/home/user/.ssh/id_grp',
    publicKey: 'ssh-ed25519 BBBB',
    fingerprint: 'SHA256:bbb',
    managed: false,
    encrypted: true,
    unlocked: false,
    createdAt: '2026-01-01T00:00:00Z',
  },
  {
    id: 'k-3',
    name: 'Saved Unlocked',
    algorithm: 'ssh-ed25519',
    privateKeyPath: '/home/user/.ssh/id_saved',
    publicKey: 'ssh-ed25519 CCCC',
    fingerprint: 'SHA256:ccc',
    managed: true,
    encrypted: true,
    unlocked: true,
    hasSavedPassphrase: true,
    createdAt: '2026-01-01T00:00:00Z',
  },
];

const sampleGroups: SSHGroup[] = [
  {
    id: 'g-1',
    name: 'Daemon Nodes',
    description: 'EU West',
    defaultKeyId: 'k-2',
    hostIds: ['h-1'],
    accessMode: 'read-only',
    allowedCommands: ['uptime', 'uname'],
    blockedCommands: ['reboot'],
    createdAt: '2026-01-01T00:00:00Z',
  },
  {
    id: 'g-2',
    name: 'Ops Write',
    hostIds: [],
    accessMode: 'read-write',
    createdAt: '2026-01-01T00:00:00Z',
  },
];

const sampleHosts: SSHHost[] = [
  {
    id: 'h-1',
    name: 'Node 01',
    host: '10.0.0.10',
    port: 2222,
    user: 'deploy',
    keyId: 'k-1',
    keyPath: '',
    groupIds: ['g-1'],
    description: 'Primary',
    createdAt: '2026-01-01T00:00:00Z',
  },
  {
    id: 'h-2',
    name: 'Node 02',
    host: '10.0.0.11',
    port: 22,
    user: 'root',
    keyPath: '~/.ssh/custom',
    groupIds: ['g-1'],
    createdAt: '2026-01-01T00:00:00Z',
  },
  {
    id: 'h-3',
    name: 'Node 03',
    host: '10.0.0.12',
    port: 22,
    user: 'root',
    keyPath: '',
    groupIds: ['g-2'],
    createdAt: '2026-01-01T00:00:00Z',
  },
];

describe('ssh-ui.util', () => {
  it('builds default and entity-mapped form drafts without mutating inputs', () => {
    const emptyHost = defaultHostFormDraft();
    expect(emptyHost.port).toBe(DEFAULT_SSH_PORT);
    expect(emptyHost.user).toBe(DEFAULT_SSH_USER);
    expect(emptyHost.keyPath).toBe(DEFAULT_SSH_KEY_PATH);
    expect(emptyHost.groupIds).toEqual([]);

    const mappedHost = hostToFormDraft(sampleHosts[0]);
    expect(mappedHost).toEqual({
      name: 'Node 01',
      host: '10.0.0.10',
      port: 2222,
      user: 'deploy',
      keyId: 'k-1',
      keyPath: DEFAULT_SSH_KEY_PATH,
      description: 'Primary',
      groupIds: ['g-1'],
    });
    mappedHost.groupIds.push('g-2');
    expect(sampleHosts[0].groupIds).toEqual(['g-1']);

    expect(defaultGroupFormDraft().accessMode).toBe('read-only');
    expect(groupToFormDraft(sampleGroups[0])).toEqual({
      name: 'Daemon Nodes',
      description: 'EU West',
      defaultKeyId: 'k-2',
      accessMode: 'read-only',
      allowedCsv: 'uptime, uname',
      blockedCsv: 'reboot',
      hostIds: ['h-1'],
    });

    expect(defaultKeyGenDraft().savePassphrase).toBe(true);
    expect(defaultKeyImportDraft({ name: 'Imported', path: '~/.ssh/id_rsa' })).toEqual({
      name: 'Imported',
      path: '~/.ssh/id_rsa',
      pem: '',
      passphrase: '',
      savePassphrase: true,
    });
  });

  it('toggles IDs, parses CSV, and extracts API errors safely', () => {
    expect(toggleIdInList(['a'], 'b', true)).toEqual(['a', 'b']);
    expect(toggleIdInList(['a', 'b'], 'a', true)).toEqual(['a', 'b']);
    expect(toggleIdInList(['a', 'b'], 'a', false)).toEqual(['b']);

    expect(parseCsvList(' uptime, , uname -a , df -h ')).toEqual(['uptime', 'uname -a', 'df -h']);
    expect(parseCsvList('   ')).toEqual([]);

    expect(extractApiError({ error: { error: 'Backend failed' } }, 'Fallback')).toBe('Backend failed');
    expect(extractApiError({ message: 'Network error' }, 'Fallback')).toBe('Network error');
    expect(extractApiError(null, 'Fallback')).toBe('Fallback');
  });

  it('resolves key, group, host, fingerprint, and assignment labels', () => {
    expect(keyNameById(sampleKeys, 'k-1')).toBe('Prod Deploy');
    expect(keyNameById(sampleKeys, 'missing')).toBe('missing');

    expect(groupNameById(sampleGroups, 'g-1')).toBe('Daemon Nodes');
    expect(formatGroupNames(sampleGroups, ['g-1', 'g-2'])).toBe('Daemon Nodes, Ops Write');
    expect(hostNameById(sampleHosts, 'h-1')).toBe('Node 01 (deploy@10.0.0.10:2222)');
    expect(hostNameById(sampleHosts, 'x')).toBe('x');

    expect(resolveHostKeyLabel(sampleHosts[0], sampleKeys, sampleGroups)).toBe('Prod Deploy (Vault)');
    expect(resolveHostKeyLabel(sampleHosts[1], sampleKeys, sampleGroups)).toBe('Group Key (Gruppe Daemon Nodes)');
    expect(resolveHostKeyLabel(sampleHosts[2], sampleKeys, sampleGroups)).toBe(DEFAULT_SSH_KEY_PATH);

    expect(isKeyPathRegistered(sampleKeys, '/home/user/.ssh/id_prod')).toBe(true);
    expect(isKeyPathRegistered(sampleKeys, '/nope')).toBe(false);

    const deepHost: DeepSSHHost = { ...sampleHosts[0], hostKeyFingerprint: '  SHA256:pin  ' };
    expect(hostKeyFingerprint(deepHost)).toBe('SHA256:pin');
    expect(hostKeyFingerprint(sampleHosts[1])).toBe('');

    expect(hostsUsingKey(sampleHosts, 'k-1').map((h) => h.id)).toEqual(['h-1']);
    expect(filterLockedKeys(sampleKeys).map((k) => k.id)).toEqual(['k-2']);

    const workspaces: Workspace[] = [
      {
        id: 'ws-1',
        name: 'Core',
        path: '/repo',
        group: 'default',
        defaultProvider: 'claude',
        createdAt: '2026-01-01T00:00:00Z',
        hasHarness: true,
        hasClaudeDir: true,
        sshGroups: ['g-1'],
        layers: [
          {
            id: 'daemon',
            name: 'Daemon',
            role: 'daemon',
            path: 'daemon',
            sshGroups: ['g-1', 'g-2'],
            triggers: [],
            canRequest: [],
            requireApproval: false,
            maxHops: 2,
          },
        ],
        runtime: {
          workspaceId: 'ws-1',
          status: 'IDLE',
          queue: [],
        },
      },
    ];
    expect(computeGroupAssignmentsMap(workspaces)).toEqual({
      'g-1': ['Core (Workspace)', 'Core / Daemon'],
      'g-2': ['Core / Daemon'],
    });
  });

  it('computes fleet health summary and key status badges', () => {
    expect(computeFleetSummary({})).toBeNull();
    const okRes: SSHExecResult = {
      hostId: 'h-1',
      hostName: 'Node 01',
      address: '10.0.0.10:22',
      command: 'uptime',
      ok: true,
      output: 'ok',
      latencyMs: 12,
    };
    const failRes: SSHExecResult = { ...okRes, hostId: 'h-2', ok: false, error: 'timeout' };
    expect(computeFleetSummary({ 'h-1': okRes, 'h-2': failRes })).toEqual({ online: 1, total: 2 });

    expect(keyStatusBadge(sampleKeys[0])).toBeNull();
    expect(keyStatusBadge(sampleKeys[1])).toEqual({ status: 'warning', label: 'Passphrase nötig' });
    expect(keyStatusBadge(sampleKeys[2])).toEqual({ status: 'success', label: 'Passphrase gespeichert' });
    expect(keyStatusBadge({ ...sampleKeys[1], unlocked: true })).toEqual({
      status: 'success',
      label: 'Entsperrt (RAM)',
    });
    expect(keyStatusBadge({ ...sampleKeys[1], hasSavedPassphrase: true })).toEqual({
      status: 'warning',
      label: 'Gespeichert (gesperrt)',
    });
  });

  it('sanitizes, caps, and measures terminal output and grid dimensions', () => {
    expect(sanitizeTerminalChunk('\u001b]0;title\u0007\u001b[32mhello\u001b[0m\r\nworld')).toBe('hello\nworld');

    const manyLines = Array.from({ length: MAX_TERMINAL_LINES + 50 }, (_, i) => `line-${i}`).join('\n');
    const cappedLines = capTerminalScrollback(manyLines);
    expect(cappedLines.startsWith('[… ältere Ausgabe gekürzt (Limit: 2000 Zeilen / 150 KB) …]\n')).toBe(true);
    expect(cappedLines).toContain(`line-${MAX_TERMINAL_LINES + 49}`);
    expect(cappedLines).not.toContain('\nline-0\n');

    const oversized = 'x'.repeat(MAX_TERMINAL_CHARS + 100);
    expect(capTerminalScrollback(oversized)).toContain('ältere Ausgabe gekürzt');

    expect(computeTerminalGrid(0, 0, 16, 16, 13, 20)).toEqual({
      cols: TERMINAL_DEFAULT_COLS,
      rows: TERMINAL_DEFAULT_ROWS,
    });
    const grid = computeTerminalGrid(1000, 500, 20, 20, 13, 20);
    expect(grid.cols).toBeGreaterThanOrEqual(40);
    expect(grid.cols).toBeLessThanOrEqual(240);
    expect(grid.rows).toBeGreaterThanOrEqual(12);
    expect(grid.rows).toBeLessThanOrEqual(100);
  });

  it('manages command history, WebSocket frames, and stream-ticket URLs', () => {
    const h1 = pushCommandHistory([], '  ls -la  ');
    const h2 = pushCommandHistory(h1, 'ls -la');
    expect(h2).toEqual(['ls -la']);
    const h3 = pushCommandHistory(h2, 'pwd');
    expect(h3).toEqual(['ls -la', 'pwd']);

    expect(nextHistoryStep(h3, -1, '', 'draft', 'up')).toEqual({
      index: 1,
      draft: 'draft',
      value: 'pwd',
    });
    expect(nextHistoryStep(h3, 1, 'draft', 'pwd', 'up')).toEqual({
      index: 0,
      draft: 'draft',
      value: 'ls -la',
    });
    expect(nextHistoryStep(h3, 0, 'draft', 'ls -la', 'down')).toEqual({
      index: 1,
      draft: 'draft',
      value: 'pwd',
    });
    expect(nextHistoryStep(h3, 1, 'draft', 'pwd', 'down')).toEqual({
      index: -1,
      draft: 'draft',
      value: 'draft',
    });
    expect(nextHistoryStep([], -1, '', '', 'up')).toBeNull();
    expect(nextHistoryStep(h3, -1, '', '', 'down')).toBeNull();

    expect(parseTerminalWsMessage(JSON.stringify({ type: 'exit', data: 'done', exitCode: 0 }))).toEqual({
      type: 'exit',
      data: 'done',
      exitCode: 0,
    });
    expect(parseTerminalWsMessage('plain text')).toBeNull();
    expect(parseTerminalWsMessage(JSON.stringify({ foo: 'bar' }))).toBeNull();

    expect(buildTerminalWsUrl('https:', 'ops.example:3333', 'host/1', { cols: 100, rows: 30 }, 'tkt-1', 'tok-1')).toBe(
      'wss://ops.example:3333/api/ssh/host%2F1/ws?cols=100&rows=30&ticket=tkt-1',
    );
    expect(buildTerminalWsUrl('http:', '10.0.0.5:3333', 'h-1', { cols: 80, rows: 24 }, '', 'tok-2')).toBe(
      'ws://10.0.0.5:3333/api/ssh/h-1/ws?cols=80&rows=24&token=tok-2',
    );
    expect(buildTerminalWsUrl('http:', '127.0.0.1:3333', 'h-1', { cols: 80, rows: 24 })).toBe(
      'ws://127.0.0.1:3333/api/ssh/h-1/ws?cols=80&rows=24',
    );
  });
});
