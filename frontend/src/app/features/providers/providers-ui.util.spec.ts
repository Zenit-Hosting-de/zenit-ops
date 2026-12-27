import { describe, expect, it } from 'vitest';
import { DoctorCheck, DoctorReport, MCPInfo, ProviderStatus, SystemInfo } from '../../core/models';
import {
  ACCENT_OPTIONS,
  CLI_QUICK_SNIPPETS,
  DOCTOR_CATEGORIES,
  ExtendedDaemonStatus,
  MCP_CLIENTS,
  SCHEME_OPTIONS,
  accentLabel,
  buildDaemonSpecs,
  buildDoctorGroups,
  buildSystemSpecs,
  countDiscoveredModels,
  daemonModeLabel,
  daemonStatusBadgeStatus,
  daemonStatusBadgeText,
  doctorStatusBadge,
  doctorStatusLabel,
  extractApiErrorMessage,
  extractDaemonLogLineCount,
  formatDaemonLogsSummary,
  formatDoctorTimestamp,
  formatThemeStatusSummary,
  isBackgroundDaemonRunning,
  isDefaultTheme,
  isModelDiscovered,
  mcpCategoryLabel,
  mcpCategoryStatus,
  modelTierLabel,
  modelTierStatus,
  resolveMcpSnippet,
  resolveNextMcpTabIndex,
  schemeLabel,
  splitWhitespaceTokens,
} from './providers-ui.util';

function makeCheck(overrides: Partial<DoctorCheck> = {}): DoctorCheck {
  return {
    id: 'go',
    category: 'toolchain',
    name: 'Go',
    status: 'pass',
    detail: 'go1.24',
    ...overrides,
  };
}

function makeDaemon(overrides: Partial<ExtendedDaemonStatus> = {}): ExtendedDaemonStatus {
  return {
    os: 'linux',
    running: true,
    logPath: '/tmp/zenit.log',
    pidPath: '/tmp/zenit.pid',
    autostartEnabled: false,
    autostartMethod: 'systemd',
    autostartPath: '/home/u/.config/systemd/user/zenit-ops.service',
    port: 3333,
    ...overrides,
  };
}

describe('providers-ui.util', () => {
  describe('static presets', () => {
    it('defines expected MCP clients, doctor categories, schemes, accents, and CLI snippets', () => {
      expect(MCP_CLIENTS.map((c) => c.id)).toEqual([
        'antigravity',
        'claude-code',
        'codex',
        'gemini-cli',
        'cursor',
      ]);
      expect(DOCTOR_CATEGORIES.map((c) => c.key)).toEqual([
        'toolchain',
        'ai-cli',
        'forge',
        'daemon',
        'workspaces',
      ]);
      expect(SCHEME_OPTIONS.map((o) => o.value)).toEqual(['dark', 'light', 'contrast', 'system']);
      expect(ACCENT_OPTIONS.length).toBe(8);
      expect(CLI_QUICK_SNIPPETS.length).toBeGreaterThanOrEqual(6);
    });
  });

  describe('doctor helpers', () => {
    it('returns empty array when report is null or has no checks', () => {
      expect(buildDoctorGroups(null)).toEqual([]);
      const empty: DoctorReport = {
        ok: true,
        checkedAt: '2026-12-27T10:00:00Z',
        summary: { pass: 0, warn: 0, fail: 0 },
        checks: [],
      };
      expect(buildDoctorGroups(empty)).toEqual([]);
    });

    it('groups checks in canonical category order and appends unknown categories capitalized', () => {
      const report: DoctorReport = {
        ok: false,
        checkedAt: '2026-12-27T10:00:00Z',
        summary: { pass: 2, warn: 1, fail: 1 },
        checks: [
          makeCheck({ id: 'c1', category: 'custom', status: 'warn' }),
          makeCheck({ id: 'c2', category: ' AI-CLI ', status: 'fail' }),
          makeCheck({ id: 'c3', category: 'toolchain', status: 'pass' }),
          makeCheck({ id: 'c4', category: 'toolchain', status: 'pass' }),
        ],
      };

      const groups = buildDoctorGroups(report);
      expect(groups.map((g) => g.key)).toEqual(['toolchain', 'ai-cli', 'custom']);
      expect(groups[0]).toMatchObject({
        label: 'Toolchain',
        passCount: 2,
        warnCount: 0,
        failCount: 0,
      });
      expect(groups[1]).toMatchObject({
        label: 'AI-CLIs',
        passCount: 0,
        warnCount: 0,
        failCount: 1,
      });
      expect(groups[2]).toMatchObject({
        label: 'Custom',
        passCount: 0,
        warnCount: 1,
        failCount: 0,
      });
    });

    it('maps doctor statuses to badge statuses and German labels', () => {
      expect(doctorStatusBadge('pass')).toBe('success');
      expect(doctorStatusBadge('fail')).toBe('danger');
      expect(doctorStatusBadge('warn')).toBe('warning');
      expect(doctorStatusBadge('unknown')).toBe('warning');

      expect(doctorStatusLabel('pass')).toBe('OK');
      expect(doctorStatusLabel('fail')).toBe('Fehler');
      expect(doctorStatusLabel('warn')).toBe('Hinweis');
      expect(doctorStatusLabel('other')).toBe('Hinweis');
    });

    it('formats valid timestamps and returns raw string for invalid input', () => {
      expect(formatDoctorTimestamp('not-a-date')).toBe('not-a-date');
      const formatted = formatDoctorTimestamp('2026-12-27T10:15:30.000Z');
      expect(formatted).toMatch(/\d{2}:\d{2}:\d{2}/);
    });
  });

  describe('theme helpers', () => {
    it('detects default dark + rot theme', () => {
      expect(isDefaultTheme('dark', 'rot')).toBe(true);
      expect(isDefaultTheme('light', 'rot')).toBe(false);
      expect(isDefaultTheme('dark', 'blau')).toBe(false);
    });

    it('labels schemes, accents, and formats theme summary', () => {
      expect(schemeLabel('light')).toBe('Hell');
      expect(schemeLabel('contrast')).toBe('Hoher Kontrast');
      expect(schemeLabel('system')).toBe('System');
      expect(schemeLabel('dark')).toBe('Dunkel');
      expect(schemeLabel('unknown')).toBe('Dunkel');

      expect(accentLabel('gruen')).toBe('Grün');
      expect(accentLabel('custom-id')).toBe('custom-id');

      expect(formatThemeStatusSummary('dark', 'dark', 'rot')).toBe('Dunkel · Rot');
      expect(formatThemeStatusSummary('system', 'light', 'indigo')).toBe('System (Hell) · Indigo');
    });
  });

  describe('MCP helpers', () => {
    const info: MCPInfo = {
      command: 'zenit-ops',
      args: ['mcp'],
      workspacePath: '/repo',
      tools: [],
      snippets: {
        antigravity: '{"server":"agy"}',
        CLAUDE: '{"server":"claude"}',
        cursor: '{"server":"cursor"}',
      },
    };

    it('resolves snippets directly, via alias, and case-insensitively', () => {
      expect(resolveMcpSnippet(null, 'antigravity')).toBe('');
      expect(resolveMcpSnippet(info, 'antigravity')).toBe('{"server":"agy"}');
      expect(resolveMcpSnippet(info, 'claude-code')).toBe('{"server":"claude"}');
      expect(resolveMcpSnippet(info, 'codex')).toBe('');
    });

    it('computes keyboard tab navigation indices', () => {
      expect(resolveNextMcpTabIndex('ArrowRight', 0, 0)).toBeNull();
      expect(resolveNextMcpTabIndex('ArrowRight', 4, 5)).toBe(0);
      expect(resolveNextMcpTabIndex('ArrowLeft', 0, 5)).toBe(4);
      expect(resolveNextMcpTabIndex('Home', 3, 5)).toBe(0);
      expect(resolveNextMcpTabIndex('End', 1, 5)).toBe(4);
      expect(resolveNextMcpTabIndex('Enter', 1, 5)).toBeNull();
    });

    it('maps MCP categories to labels and badge statuses', () => {
      expect(mcpCategoryLabel('Code Graph')).toBe('Code-Graph');
      expect(mcpCategoryLabel('memory')).toBe('Langzeit-Speicher');
      expect(mcpCategoryLabel('ltm')).toBe('Langzeit-Speicher');
      expect(mcpCategoryLabel('handoff')).toBe('Handoff');
      expect(mcpCategoryLabel('task-board')).toBe('Task-Board');
      expect(mcpCategoryLabel('other')).toBe('other');
      expect(mcpCategoryLabel('')).toBe('MCP');

      expect(mcpCategoryStatus('graph')).toBe('info');
      expect(mcpCategoryStatus('speicher')).toBe('success');
      expect(mcpCategoryStatus('handoff')).toBe('warning');
      expect(mcpCategoryStatus('task')).toBe('neutral');
    });
  });

  describe('model & provider helpers', () => {
    it('maps model tiers to badge status and label', () => {
      expect(modelTierStatus('planner')).toBe('info');
      expect(modelTierStatus('fast')).toBe('success');
      expect(modelTierStatus('deep')).toBe('warning');
      expect(modelTierStatus('orchestrator')).toBe('info');
      expect(modelTierStatus('standard')).toBe('neutral');
      expect(modelTierStatus(undefined)).toBe('neutral');

      expect(modelTierLabel('planner')).toBe('Planner');
      expect(modelTierLabel('fast')).toBe('Fast · 4x Quota');
      expect(modelTierLabel('deep')).toBe('Deep');
      expect(modelTierLabel('orchestrator')).toBe('Orchestrator');
      expect(modelTierLabel('standard')).toBe('Standard');
      expect(modelTierLabel('experimental')).toBe('experimental');
      expect(modelTierLabel('')).toBe('Standard');
    });

    it('detects and counts live-discovered models', () => {
      expect(isModelDiscovered({ id: 'm1', label: 'M1' })).toBe(false);
      expect(
        isModelDiscovered({ id: 'm2', label: 'M2', discovered: true } as {
          id: string;
          label: string;
        }),
      ).toBe(true);

      const provider: ProviderStatus = {
        id: 'antigravity',
        name: 'Antigravity',
        binary: 'agy',
        found: true,
        flags: [],
        models: [
          { id: 'm1', label: 'M1' },
          { id: 'm2', label: 'M2', discovered: true } as { id: string; label: string },
          { id: 'm3', label: 'M3', discovered: true } as { id: string; label: string },
        ],
      };
      expect(countDiscoveredModels(null)).toBe(0);
      expect(countDiscoveredModels(provider)).toBe(2);
    });
  });

  describe('daemon helpers', () => {
    it('distinguishes background daemon, foreground instance, and stopped state', () => {
      const bg = makeDaemon({ backgroundRunning: true, mode: 'background', pid: 1234 });
      expect(isBackgroundDaemonRunning(bg)).toBe(true);
      expect(daemonModeLabel(bg)).toBe('Hintergrund-Daemon');
      expect(daemonStatusBadgeStatus(bg)).toBe('success');
      expect(daemonStatusBadgeText(bg)).toBe('Hintergrund-Daemon läuft (PID 1234)');

      const fg = makeDaemon({ backgroundRunning: false, mode: 'foreground', pid: 42 });
      expect(isBackgroundDaemonRunning(fg)).toBe(false);
      expect(daemonModeLabel(fg)).toBe('Aktive Vordergrund-Instanz');
      expect(daemonStatusBadgeStatus(fg)).toBe('info');
      expect(daemonStatusBadgeText(fg)).toBe('Aktive Vordergrund-Instanz (PID 42)');

      const stopped = makeDaemon({ running: false, backgroundRunning: false, mode: '' });
      expect(daemonModeLabel(stopped)).toBe('Nicht aktiv');
      expect(daemonStatusBadgeStatus(stopped)).toBe('neutral');
      expect(daemonStatusBadgeText(stopped)).toBe('Daemon nicht gestartet');

      const fallbackBg = makeDaemon({ running: true, backgroundRunning: undefined, mode: '' });
      expect(isBackgroundDaemonRunning(fallbackBg)).toBe(true);
    });

    it('formats daemon log summaries and counts lines accurately', () => {
      expect(
        formatDaemonLogsSummary({ loading: true, error: '', loaded: false, lineCount: 0 }),
      ).toBe('Wird geladen…');
      expect(
        formatDaemonLogsSummary({ loading: false, error: 'boom', loaded: false, lineCount: 0 }),
      ).toBe('Fehler beim Laden');
      expect(
        formatDaemonLogsSummary({ loading: false, error: '', loaded: true, lineCount: 0 }),
      ).toBe('Keine Einträge');
      expect(
        formatDaemonLogsSummary({ loading: false, error: '', loaded: true, lineCount: 12 }),
      ).toBe('12 Zeilen geladen');
      expect(
        formatDaemonLogsSummary({ loading: false, error: '', loaded: false, lineCount: 0 }),
      ).toBe('Aufklappen zum Laden');

      expect(extractDaemonLogLineCount({ logs: 'a\nb\n', lines: ['a', 'b'] })).toBe(2);
      expect(
        extractDaemonLogLineCount({
          logs: 'line1\nline2\nline3\n',
          lines: undefined as unknown as string[],
        }),
      ).toBe(3);
      expect(
        extractDaemonLogLineCount({
          logs: '   ',
          lines: undefined as unknown as string[],
        }),
      ).toBe(0);
    });

    it('builds daemon specs with optional PID entry', () => {
      const withoutPid = buildDaemonSpecs(makeDaemon({ pid: undefined }));
      expect(withoutPid.map((i) => i.term)).toEqual([
        'Betriebsmodus',
        'Betriebssystem',
        'Autostart-Datei',
        'Daemon-Log',
      ]);

      const withPid = buildDaemonSpecs(makeDaemon({ pid: 9001 }));
      expect(withPid.map((i) => i.term)).toEqual([
        'Betriebsmodus',
        'Betriebssystem',
        'Prozess-ID (PID)',
        'Autostart-Datei',
        'Daemon-Log',
      ]);
      expect(withPid[2].value).toBe('9001');
    });
  });

  describe('system and misc helpers', () => {
    it('builds system specs and handles missing info or tokenPath', () => {
      expect(buildSystemSpecs(null)).toEqual([]);
      const info: SystemInfo = {
        name: 'zenit-ops',
        version: '1.0.0',
        port: 3333,
        localUrl: 'http://127.0.0.1:3333',
        lanUrl: 'http://192.168.1.10:3333',
        dataDir: '/data',
        tokenPath: '',
        defaultProvider: 'antigravity',
        customProvider: { label: '', command: '', args: [], nonInteractiveFlags: [] },
      };
      const specs = buildSystemSpecs(info);
      expect(specs).toHaveLength(5);
      expect(specs[4].value).toBe('ZENIT_OPS_TOKEN (Env)');
    });

    it('splits whitespace tokens and extracts API error messages', () => {
      expect(splitWhitespaceTokens('   ')).toEqual([]);
      expect(splitWhitespaceTokens(' --yes   --no-stream ')).toEqual(['--yes', '--no-stream']);

      expect(extractApiErrorMessage({ error: { error: 'Kaputt' } }, 'Fallback')).toBe('Kaputt');
      expect(extractApiErrorMessage({ error: {} }, 'Fallback')).toBe('Fallback');
      expect(extractApiErrorMessage(null, 'Fallback')).toBe('Fallback');
    });
  });
});
