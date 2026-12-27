import { describe, expect, it } from 'vitest';
import {
  AgentMigrationResult,
  MCPProbeResult,
  MCPServerSpec,
  PlannedFile,
  ProviderStatus,
} from '../../core/models';
import {
  buildCustomMcpSpec,
  confidenceBadgeStatus,
  confidenceLabel,
  EFFORT_OPTIONS,
  extractEnvSetupError,
  fileActionBadgeStatus,
  fileActionLabel,
  formatMcpCommand,
  formatNumberDe,
  formatProbeCommand,
  formatTimestampDe,
  formatToolOutput,
  getDefaultToolArgs,
  hasMigrationDetails,
  mergeAllMcps,
  mergePreviewFiles,
  normalizeAgentMigrationResult,
  parsePlaygroundArgsJson,
  previewLineSummary,
  resolveAntigravityDefaultModel,
  resolveModelOptions,
  techCategoryLabel,
  toggleIdInList,
} from './env-setup-ui.util';

describe('env-setup-ui.util', () => {
  it('exposes effort options and default tool args', () => {
    expect(EFFORT_OPTIONS.length).toBeGreaterThanOrEqual(5);
    expect(EFFORT_OPTIONS[0].value).toBe('');
    expect(getDefaultToolArgs('zenit_graph_query')).toContain('"query"');
    expect(getDefaultToolArgs('unknown_tool')).toBe('{}');
  });

  it('normalizes migration results and detects detail lists', () => {
    const partial = {
      workspacePath: '/repo',
      targetDir: '/repo/.agent',
      dryRun: true,
      changed: false,
      summary: 'Vorschau',
    } as unknown as AgentMigrationResult;

    const normalized = normalizeAgentMigrationResult(partial);
    expect(normalized.migrated).toEqual([]);
    expect(normalized.merged).toEqual([]);
    expect(normalized.claudeImported).toEqual([]);
    expect(normalized.skipped).toEqual([]);
    expect(normalized.removedLegacy).toEqual([]);
    expect(hasMigrationDetails(normalized)).toBe(false);

    expect(
      hasMigrationDetails({ ...normalized, migrated: ['.agent/rules'] }),
    ).toBe(true);
  });

  it('merges recommended and custom MCPs without duplicating recommended IDs', () => {
    const rec: MCPServerSpec[] = [
      {
        id: 'zenit-ops',
        name: 'Zenit Ops',
        category: 'core',
        description: 'Core MCP',
        transport: 'stdio',
        command: 'zenit-ops',
        args: ['mcp'],
        selectedByDefault: true,
      },
    ];
    const custom: MCPServerSpec[] = [
      { ...rec[0], name: 'Duplicate Override' },
      {
        id: 'company-docs',
        name: 'Company Docs',
        category: 'custom',
        description: 'Custom MCP',
        transport: 'stdio',
        command: 'npx',
        args: ['-y', '@acme/docs'],
        selectedByDefault: true,
      },
    ];

    const merged = mergeAllMcps(rec, custom);
    expect(merged.map((m) => m.id)).toEqual(['zenit-ops', 'company-docs']);
    expect(merged[0].name).toBe('Zenit Ops');
  });

  it('merges preview files by path with MCP previews overriding planned entries', () => {
    const planned: PlannedFile[] = [
      { path: '.agent/AGENTS.md', action: 'create', category: 'context', summary: 'Base' },
      { path: '.agent/mcp.json', action: 'create', category: 'mcp', summary: 'Old' },
    ];
    const mcpFiles: PlannedFile[] = [
      { path: '.agent/mcp.json', action: 'merge', category: 'mcp', summary: 'New' },
      { path: '.cursor/mcp.json', action: 'create', category: 'mcp', summary: 'Cursor' },
    ];

    expect(mergePreviewFiles(planned, [])).toEqual(planned);
    const merged = mergePreviewFiles(planned, mcpFiles);
    expect(merged).toHaveLength(3);
    expect(merged.find((f) => f.path === '.agent/mcp.json')?.summary).toBe('New');
    expect(merged.find((f) => f.path === '.agent/mcp.json')?.action).toBe('merge');
  });

  it('toggles IDs in both explicit and implicit modes without mutating input', () => {
    const original = ['a', 'b'];
    expect(toggleIdInList(original, 'c')).toEqual(['a', 'b', 'c']);
    expect(toggleIdInList(original, 'a')).toEqual(['b']);
    expect(toggleIdInList(original, 'a', true)).toEqual(['a', 'b']);
    expect(toggleIdInList(original, 'c', true)).toEqual(['a', 'b', 'c']);
    expect(toggleIdInList(original, 'b', false)).toEqual(['a']);
    expect(original).toEqual(['a', 'b']);
  });

  it('validates and builds custom MCP specs', () => {
    const existing: MCPServerSpec[] = [
      {
        id: 'existing-mcp',
        name: 'Existing',
        category: 'custom',
        description: 'Already here',
        transport: 'stdio',
        command: 'node',
        args: [],
        selectedByDefault: true,
      },
    ];

    expect(buildCustomMcpSpec('', 'Name', 'npx', '', existing).error).toContain(
      'mindestens',
    );
    expect(
      buildCustomMcpSpec('  Existing MCP ', 'Dup', 'npx', '', existing).error,
    ).toContain('existiert bereits');
    expect(
      buildCustomMcpSpec('existing mcp', 'Dup', 'npx', '', existing).error,
    ).toContain('existiert bereits');
    expect(
      buildCustomMcpSpec('existing-mcp', 'Dup', 'npx', '', existing).error,
    ).toContain('existiert bereits');

    const created = buildCustomMcpSpec(
      '  Company Docs  ',
      ' Firmen Docs ',
      ' npx ',
      '  -y   @acme/mcp  ',
      existing,
    );
    expect(created.error).toBeUndefined();
    expect(created.spec).toEqual({
      id: 'company-docs',
      name: 'Firmen Docs',
      category: 'custom',
      description: 'Benutzerdefinierter MCP-Server',
      reason: 'Manuell im KI-Umgebungs-Architekten hinzugefügt.',
      transport: 'stdio',
      command: 'npx',
      args: ['-y', '@acme/mcp'],
      selectedByDefault: true,
    });
  });

  it('parses playground JSON args safely', () => {
    expect(parsePlaygroundArgsJson('   ')).toEqual({ args: {} });
    expect(parsePlaygroundArgsJson('{"query":"server"}')).toEqual({
      args: { query: 'server' },
    });
    expect(parsePlaygroundArgsJson('[1, 2]').error).toContain('JSON-Objekt');
    expect(parsePlaygroundArgsJson('null').error).toContain('JSON-Objekt');
    expect(parsePlaygroundArgsJson('{bad').error).toContain('Ungültiges JSON');
  });

  it('resolves antigravity default model and fallback model options', () => {
    const providers: ProviderStatus[] = [
      {
        id: 'antigravity',
        name: 'Antigravity',
        binary: 'agy',
        found: true,
        flags: [],
        models: [{ id: 'other-model', label: 'Other' }],
      },
      {
        id: 'claude',
        name: 'Claude',
        binary: 'claude',
        found: true,
        flags: [],
        models: [
          { id: 'other-model', label: 'Duplicate' },
          { id: 'sonnet', label: 'Sonnet' },
        ],
      },
    ];

    expect(resolveAntigravityDefaultModel(providers)).toBe('other-model');
    expect(
      resolveAntigravityDefaultModel([
        { ...providers[0], models: [{ id: 'gemini-4-neon', label: 'Neon' }] },
      ]),
    ).toBe('gemini-4-neon');
    expect(resolveAntigravityDefaultModel([])).toBe('gemini-4-neon');

    const agModels = resolveModelOptions(providers, 'antigravity');
    expect(agModels[0].id).toBe('gemini-4-neon');
    expect(agModels[1].id).toBe('other-model');

    const fallbackModels = resolveModelOptions(providers, 'unknown-provider');
    expect(fallbackModels.map((m) => m.id)).toEqual(['other-model', 'sonnet']);
  });

  it('formats MCP commands, probe commands, and tool outputs', () => {
    expect(
      formatMcpCommand({
        id: 'http-srv',
        name: 'HTTP',
        category: 'docs',
        description: '',
        transport: 'http',
        command: 'ignored',
        args: [],
        url: 'http://127.0.0.1:8080/mcp',
        selectedByDefault: false,
      }),
    ).toBe('HTTP http://127.0.0.1:8080/mcp');

    expect(
      formatMcpCommand({
        id: 'stdio-srv',
        name: 'STDIO',
        category: 'docs',
        description: '',
        transport: 'stdio',
        command: 'npx',
        args: ['-y', 'srv'],
        selectedByDefault: true,
      }),
    ).toBe('npx -y srv');

    const probe: MCPProbeResult = {
      id: 'p1',
      name: 'Probe',
      command: 'zenit-ops',
      args: ['mcp'],
      ok: true,
      latencyMs: 12,
      toolCount: 1,
      tools: ['zenit_env_status'],
    };
    expect(formatProbeCommand(probe)).toBe('zenit-ops mcp');
    expect(formatProbeCommand({ ...probe, args: [] })).toBe('zenit-ops');

    expect(formatToolOutput(null)).toBe('null');
    expect(formatToolOutput('ok')).toBe('ok');
    expect(formatToolOutput({ count: 2 })).toBe('{\n  "count": 2\n}');
    const circular: Record<string, unknown> = {};
    circular['self'] = circular;
    expect(formatToolOutput(circular)).toBe('[object Object]');
  });

  it('maps badges, labels, numbers, timestamps, and errors', () => {
    expect(confidenceBadgeStatus('high')).toBe('success');
    expect(confidenceBadgeStatus('user_override')).toBe('info');
    expect(confidenceBadgeStatus('medium')).toBe('warning');
    expect(confidenceLabel('high')).toBe('Sicher');
    expect(confidenceLabel('user_override')).toBe('Manuell');
    expect(confidenceLabel('medium')).toBe('Vermutet');

    expect(techCategoryLabel('language')).toBe('Sprache');
    expect(techCategoryLabel('design_system')).toBe('UI-System');
    expect(techCategoryLabel('')).toBe('Stack');
    expect(techCategoryLabel('custom')).toBe('custom');

    expect(fileActionBadgeStatus('create')).toBe('success');
    expect(fileActionBadgeStatus('merge')).toBe('info');
    expect(fileActionBadgeStatus('update')).toBe('warning');
    expect(fileActionBadgeStatus('skip')).toBe('neutral');
    expect(fileActionLabel('create')).toBe('Neu');
    expect(fileActionLabel('merge')).toBe('Merge');
    expect(fileActionLabel('update')).toBe('Update');
    expect(fileActionLabel('skip')).toBe('Übersprungen');

    expect(formatNumberDe(1234)).toBe('1.234');
    expect(formatNumberDe(Number.NaN)).toBe('0');
    expect(previewLineSummary('a\nb\nc')).toBe('3\u00a0Zeilen');

    expect(formatTimestampDe(undefined)).toBe('—');
    expect(formatTimestampDe('not-a-date')).toBe('not-a-date');
    expect(formatTimestampDe('2026-12-27T12:00:00Z')).toContain('2026');

    expect(extractEnvSetupError({ error: { error: 'Nested err' } }, 'fb')).toBe(
      'Nested err',
    );
    expect(extractEnvSetupError({ error: { message: 'Nested msg' } }, 'fb')).toBe(
      'Nested msg',
    );
    expect(extractEnvSetupError({ error: 'Direct err' }, 'fb')).toBe('Direct err');
    expect(extractEnvSetupError({ message: 'Top msg' }, 'fb')).toBe('Top msg');
    expect(extractEnvSetupError(null, 'fallback')).toBe('fallback');
  });
});
