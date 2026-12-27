import { describe, expect, it } from 'vitest';
import {
  BusEvent,
  Job,
  LayerConfig,
  ModelOption,
  ProviderStatus,
  Workspace,
} from '../../core/models';
import {
  HANDOFF_EXPORT_MAX_CHARS,
  QUICK_PROMPT_PRESETS,
  buildContextOptions,
  buildSessionMarkdownFilename,
  buildSessionMarkdownReport,
  contextPressureBadgeStatus,
  createSubagentTemplate,
  eventBadgeStatus,
  eventClass,
  extractApiErrorMessage,
  filterBusEvents,
  formatCostUsd,
  formatDateTime,
  formatJobDuration,
  formatModelOption,
  formatTierHint,
  formatTime,
  formatTokens,
  isEffortDisabled,
  isTerminalBusEvent,
  jobStatusBadge,
  jobSummary,
  modelBadgeStatus,
  normalizeSubagentFilename,
  resolveCrossRepoStartLayer,
  resolveEffectiveProvider,
  resolveModelsForProvider,
  runtimeBadgeStatus,
  slugifyWorkspaceName,
  stripMdExtension,
} from './mission-control-ui.util';

function makeEvent(overrides: Partial<BusEvent> = {}): BusEvent {
  return {
    id: 'ev-1',
    timestamp: '2026-12-27T10:15:30.000Z',
    workspaceId: 'ws-1',
    provider: 'claude-code',
    agentName: 'master',
    type: 'chat',
    message: 'Hallo Welt',
    ...overrides,
  };
}

function makeJob(overrides: Partial<Job> = {}): Job {
  return {
    id: 'job-1',
    workspaceId: 'ws-1',
    workspacePath: '/repo',
    provider: 'antigravity',
    agentName: 'master',
    mode: 'chat',
    prompt: 'Fallback prompt',
    status: 'COMPLETED',
    createdAt: '2026-12-27T10:00:00.000Z',
    ...overrides,
  };
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  return {
    id: 'ws-1',
    name: 'Zenit Ops!',
    path: '/home/dev/zenit-ops',
    group: 'Core',
    defaultProvider: 'claude-code',
    createdAt: '2026-12-27T09:00:00.000Z',
    hasHarness: true,
    hasClaudeDir: false,
    runtime: {
      workspaceId: 'ws-1',
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

describe('mission-control-ui.util', () => {
  it('defines all four quick prompt presets', () => {
    expect(QUICK_PROMPT_PRESETS.map((p) => p.label)).toEqual([
      'Codebase-Check',
      'Nächste Runde',
      'Tests & Review',
      'Bugfix',
    ]);
  });

  describe('provider and model helpers', () => {
    it('resolves effective provider with fallback chain', () => {
      expect(resolveEffectiveProvider('codex', 'antigravity', 'gemini-cli')).toBe('codex');
      expect(resolveEffectiveProvider('', 'antigravity', 'gemini-cli')).toBe('antigravity');
      expect(resolveEffectiveProvider('', undefined, 'gemini-cli')).toBe('gemini-cli');
      expect(resolveEffectiveProvider('', undefined, undefined)).toBe('claude-code');
    });

    it('resolves models for a matching provider', () => {
      const providers: ProviderStatus[] = [
        {
          id: 'antigravity',
          name: 'Antigravity',
          binary: 'agy',
          found: true,
          flags: [],
          models: [{ id: 'gemini-4-neon', label: 'Gemini 4 Neon', tier: 'planner' }],
        },
      ];
      expect(resolveModelsForProvider(providers, 'antigravity')).toHaveLength(1);
      expect(resolveModelsForProvider(providers, 'missing')).toEqual([]);
    });

    it('computes effort disabled flag from supportsEffort or model id', () => {
      const models: (ModelOption & { supportsEffort?: boolean })[] = [
        { id: 'fixed-model', label: 'Fixed', supportsEffort: false },
        { id: 'flex-model', label: 'Flex', supportsEffort: true },
        { id: 'gemini-4-neon-xhigh', label: 'Neon XHigh' },
      ];
      expect(isEffortDisabled('', models)).toBe(false);
      expect(isEffortDisabled('fixed-model', models)).toBe(true);
      expect(isEffortDisabled('flex-model', models)).toBe(false);
      expect(isEffortDisabled('gemini-4-neon-xhigh', models)).toBe(true);
      expect(isEffortDisabled('other-model', models)).toBe(false);
    });

    it('formats tier hints and model options', () => {
      expect(formatTierHint(undefined)).toBe('');
      expect(formatTierHint('fast')).toBe('Fast');
      expect(formatTierHint('planner')).toBe('Planner');
      expect(formatTierHint('deep')).toBe('Deep');
      expect(formatTierHint('balanced')).toBe('Balanced');
      expect(formatTierHint('standard')).toBe('Standard');
      expect(formatTierHint('custom')).toBe('Custom');

      expect(formatModelOption({ id: 'm1', label: 'Neon', tier: 'planner' })).toBe('Neon [Planner]');
      expect(formatModelOption({ id: 'm2', label: 'Base' })).toBe('Base');
    });

    it('maps model names to badge statuses', () => {
      expect(modelBadgeStatus('gemini-4-hydrogen')).toBe('success');
      expect(modelBadgeStatus('gemini-4-neon')).toBe('info');
      expect(modelBadgeStatus('claude-opus-4')).toBe('warning');
      expect(modelBadgeStatus('carbon-pro')).toBe('warning');
      expect(modelBadgeStatus('standard')).toBe('neutral');
    });
  });

  describe('event filtering and presentation helpers', () => {
    it('filters events by type and case-insensitive query across message, agentName, provider', () => {
      const events: BusEvent[] = [
        makeEvent({ id: '1', type: 'chat', message: 'Build OK', agentName: 'master', provider: 'claude-code' }),
        makeEvent({ id: '2', type: 'error', message: 'Boom', agentName: 'verifier', provider: 'codex' }),
        makeEvent({ id: '3', type: 'task', message: 'Running', agentName: 'frontend', provider: 'antigravity' }),
      ];

      expect(filterBusEvents(events, 'all', '').map((e) => e.id)).toEqual(['1', '2', '3']);
      expect(filterBusEvents(events, 'error', '').map((e) => e.id)).toEqual(['2']);
      expect(filterBusEvents(events, 'all', 'VERIF').map((e) => e.id)).toEqual(['2']);
      expect(filterBusEvents(events, 'all', 'antigravity').map((e) => e.id)).toEqual(['3']);
      expect(filterBusEvents(events, 'task', 'build')).toEqual([]);
    });

    it('detects terminal bus events accurately', () => {
      expect(isTerminalBusEvent(makeEvent({ type: 'error' }))).toBe(true);
      expect(isTerminalBusEvent(makeEvent({ type: 'task', data: { status: 'completed' } }))).toBe(true);
      expect(isTerminalBusEvent(makeEvent({ type: 'task', data: { status: 'aborted' } }))).toBe(true);
      expect(isTerminalBusEvent(makeEvent({ type: 'task', message: 'Runde abgeschlossen' }))).toBe(true);
      expect(isTerminalBusEvent(makeEvent({ type: 'task', message: 'Noch aktiv' }))).toBe(false);
      expect(isTerminalBusEvent(makeEvent({ type: 'handoff', data: { jobId: 'j-1' } }))).toBe(true);
      expect(isTerminalBusEvent(makeEvent({ type: 'handoff', data: { status: 'DONE' } }))).toBe(true);
      expect(isTerminalBusEvent(makeEvent({ type: 'handoff' }))).toBe(false);
      expect(isTerminalBusEvent(makeEvent({ type: 'chat', message: 'completed' }))).toBe(false);
    });

    it('maps event CSS classes and badge statuses', () => {
      expect(eventClass(makeEvent({ type: 'error' }))).toBe('ops-event--error');
      expect(eventClass(makeEvent({ type: 'stderr' }))).toBe('ops-event--error');
      expect(eventClass(makeEvent({ type: 'metric' }))).toBe('ops-event--metric');
      expect(eventClass(makeEvent({ agentName: 'user' }))).toBe('ops-event--user');
      expect(eventClass(makeEvent({ provider: 'claude-code' }))).toBe('ops-event--claude');
      expect(eventClass(makeEvent({ provider: 'antigravity' }))).toBe('ops-event--antigravity');
      expect(eventClass(makeEvent({ provider: 'codex' }))).toBe('ops-event--codex');
      expect(eventClass(makeEvent({ provider: 'gemini-cli' }))).toBe('ops-event--gemini');
      expect(eventClass(makeEvent({ provider: 'custom' }))).toBe('');

      expect(eventBadgeStatus(makeEvent({ type: 'error' }))).toBe('danger');
      expect(eventBadgeStatus(makeEvent({ type: 'stderr' }))).toBe('danger');
      expect(eventBadgeStatus(makeEvent({ type: 'handoff' }))).toBe('success');
      expect(eventBadgeStatus(makeEvent({ type: 'tool_call' }))).toBe('info');
      expect(eventBadgeStatus(makeEvent({ type: 'task' }))).toBe('info');
      expect(eventBadgeStatus(makeEvent({ type: 'metric' }))).toBe('warning');
      expect(eventBadgeStatus(makeEvent({ type: 'chat' }))).toBe('neutral');
    });

    it('maps context pressure and runtime badge statuses', () => {
      expect(contextPressureBadgeStatus('critical')).toBe('danger');
      expect(contextPressureBadgeStatus('warning')).toBe('warning');
      expect(contextPressureBadgeStatus('healthy')).toBe('success');

      expect(runtimeBadgeStatus('RUNNING')).toBe('info');
      expect(runtimeBadgeStatus('BLOCKED')).toBe('danger');
      expect(runtimeBadgeStatus('IDLE')).toBe('success');
    });
  });

  describe('job and formatting helpers', () => {
    it('maps job status badges and selects job summary priority', () => {
      expect(jobStatusBadge('COMPLETED')).toBe('success');
      expect(jobStatusBadge('FAILED')).toBe('danger');
      expect(jobStatusBadge('CANCELED')).toBe('warning');
      expect(jobStatusBadge('RUNNING')).toBe('info');
      expect(jobStatusBadge('QUEUED')).toBe('info');

      expect(jobSummary(makeJob({ rawPrompt: '  raw  ', prompt: 'fallback' }))).toBe('raw');
      expect(
        jobSummary(makeJob({ rawPrompt: '', prompt: 'fallback', taskSummary: '  summary  ' } as Partial<Job>)),
      ).toBe('summary');
      expect(jobSummary(makeJob({ rawPrompt: '   ', prompt: '  fallback  ' }))).toBe('fallback');
    });

    it('formats job duration from durationSec or timestamps', () => {
      expect(formatJobDuration(makeJob({ durationSec: 45.4 }))).toBe('45\u00a0s');
      expect(formatJobDuration(makeJob({ durationSec: 120 }))).toBe('2\u00a0m');
      expect(formatJobDuration(makeJob({ durationSec: 125 }))).toBe('2\u00a0m\u00a05\u00a0s');
      expect(
        formatJobDuration(
          makeJob({
            startedAt: '2026-12-27T10:00:00.000Z',
            finishedAt: '2026-12-27T10:01:30.000Z',
          }),
        ),
      ).toBe('1\u00a0m\u00a030\u00a0s');
      expect(formatJobDuration(makeJob())).toBe('');
    });

    it('formats tokens, costs, and timestamps', () => {
      expect(formatTokens(1234.6)).toBe('1.235');
      expect(formatCostUsd(0.0042)).toBe('$0.0042');
      expect(formatCostUsd(1.2)).toBe('$1.20');
      expect(formatDateTime('')).toBe('—');
      expect(formatDateTime('invalid-date')).toBe('invalid-date');
      expect(formatDateTime('2026-12-27T10:15:00.000Z')).toMatch(/\d{2}\.\d{2}/);
      expect(formatTime('2026-12-27T10:15:30.000Z')).toMatch(/\d{2}:\d{2}:\d{2}/);
    });
  });

  describe('subagent, context, pipeline, and error helpers', () => {
    it('normalizes subagent filenames and templates', () => {
      expect(stripMdExtension('reviewer.md')).toBe('reviewer');
      expect(stripMdExtension('reviewer.MD')).toBe('reviewer');
      expect(normalizeSubagentFilename('  ')).toBe('');
      expect(normalizeSubagentFilename('qa-bot')).toBe('qa-bot.md');
      expect(normalizeSubagentFilename('qa-bot.md')).toBe('qa-bot.md');
      expect(createSubagentTemplate('qa-bot.md')).toContain('# qa-bot');
      expect(createSubagentTemplate('qa-bot.md')).toContain('Master-Orchestrator');
    });

    it('builds context options and resolves cross-repo start layer', () => {
      expect(buildContextOptions(true, false, true, false)).toEqual({
        includePolicies: true,
        includeMemory: false,
        includeGraph: true,
        includeSSH: false,
      });

      const layers: LayerConfig[] = [
        {
          id: 'web',
          name: 'Web',
          path: '/web',
          role: 'frontend',
          provider: 'claude-code',
          triggers: [],
          canRequest: [],
          requireApproval: false,
          maxHops: 2,
        },
        {
          id: 'api',
          name: 'API',
          path: '/api',
          role: 'backend',
          provider: 'antigravity',
          triggers: [],
          canRequest: [],
          requireApproval: false,
          maxHops: 2,
        },
      ];
      expect(resolveCrossRepoStartLayer('web', layers)).toBe('web');
      expect(resolveCrossRepoStartLayer('', layers)).toBe('api');
      expect(resolveCrossRepoStartLayer('', [layers[0]])).toBe('web');
      expect(resolveCrossRepoStartLayer('', undefined)).toBe('');
    });

    it('extracts nested API error messages safely', () => {
      expect(extractApiErrorMessage({ error: { error: 'Budget erreicht' } }, 'Fallback')).toBe('Budget erreicht');
      expect(extractApiErrorMessage({ error: { error: '' } }, 'Fallback')).toBe('Fallback');
      expect(extractApiErrorMessage(new Error('nope'), 'Fallback')).toBe('Fallback');
      expect(extractApiErrorMessage(null, 'Fallback')).toBe('Fallback');
    });
  });

  describe('markdown export helpers', () => {
    it('slugifies workspace names and builds timestamped filenames', () => {
      expect(slugifyWorkspaceName('Zenit Ops (Main)!')).toBe('zenit-ops-main');
      expect(slugifyWorkspaceName('!!!')).toBe('workspace');
      const now = new Date('2026-12-27T10:15:30.456Z');
      expect(buildSessionMarkdownFilename('Zenit Ops', now)).toBe(
        'zenit-ops-session-zenit-ops-2026-12-27T10-15-30.md',
      );
    });

    it('builds markdown report for empty and populated event streams with truncated handoff', () => {
      const now = new Date('2026-12-27T10:15:30.000Z');
      const workspace = makeWorkspace();

      const emptyReport = buildSessionMarkdownReport({
        workspace,
        now,
        provider: 'antigravity',
        model: 'Auto',
        effort: '',
        events: [],
        typeFilter: 'all',
        searchQuery: '',
        handoffContent: '',
      });
      expect(emptyReport).toContain('# Zenit Ops Session-Report: Zenit Ops!');
      expect(emptyReport).toContain('_Keine gefilterten Events in dieser Session vorhanden._');
      expect(emptyReport).not.toContain('## Aktuelles HANDOFF.md');

      const longHandoff = 'A'.repeat(HANDOFF_EXPORT_MAX_CHARS + 25);
      const report = buildSessionMarkdownReport({
        workspace,
        now,
        provider: 'antigravity',
        model: 'gemini-4-neon',
        effort: 'high',
        events: [
          makeEvent({
            id: 'e1',
            type: 'task',
            agentName: 'backend',
            provider: 'antigravity',
            message: 'Line 1\r\nLine 2',
          }),
          makeEvent({
            id: 'e2',
            type: 'task',
            agentName: 'backend',
            provider: '',
            message: 'Line 3',
          }),
        ],
        typeFilter: 'task',
        searchQuery: 'Line',
        handoffContent: longHandoff,
      });
      expect(report).toContain('`antigravity` · `gemini-4-neon` (high)');
      expect(report).toContain('Typ-Filter: `task`, Suche: `Line`');
      expect(report).toContain('### task · backend (2)');
      expect(report).toContain('  > Line 1');
      expect(report).toContain('  > Line 2');
      expect(report).toContain('... (gekürzt, vollständig in HANDOFF.md)');
    });
  });
});
