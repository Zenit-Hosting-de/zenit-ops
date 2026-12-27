import { describe, expect, it } from 'vitest';
import {
  AgentFile,
  BusEvent,
  LayerConfig,
  ModelOption,
  ProjectScript,
  ProviderStatus,
} from '../../core/models';
import {
  ANTIGRAVITY_FALLBACK_MODELS,
  AUTOMATION_PRESETS,
  AutomationDraft,
  CRON_PRESETS,
  ExtendedAutomationKind,
  ExtendedScheduledTask,
  INTERVAL_OPTIONS,
  buildCreatePayload,
  buildPatchPayload,
  buildWorkflowChains,
  createPresetCreatePayload,
  formatAiBadge,
  formatDurationSec,
  formatModelOption,
  formatTimestamp,
  hasScriptInList,
  hasSubagentInList,
  historySummary,
  intervalToPresetAndCustom,
  isPresetInstalled,
  isSchedulerEvent,
  kindBadgeStatus,
  kindLabel,
  layerDisplayName,
  modelsForProvider,
  parseOptionalTimeout,
  promptFieldLabel,
  recentHistory,
  resolveIntervalMinutes,
  scheduleDraftFromTask,
  scriptDisplayName,
  statusBadgeStatus,
  statusLabel,
  subagentId,
  subagentLabel,
  taskNameById,
  triggerEventLabel,
  upsertSchedule,
  validateAutomationDraft,
} from './automations-ui.util';

function makeTask(overrides: Partial<ExtendedScheduledTask> = {}): ExtendedScheduledTask {
  return {
    id: 'task-1',
    workspaceId: 'ws-1',
    name: 'Graph Refresh',
    kind: 'graph_refresh',
    intervalMinutes: 60,
    enabled: true,
    runCount: 0,
    createdAt: '2026-12-01T10:00:00Z',
    ...overrides,
  };
}

function makeDraft(overrides: Partial<AutomationDraft> = {}): AutomationDraft {
  return {
    name: 'Meine Automation',
    intervalPreset: '60',
    customInterval: 45,
    cronExpr: '',
    timeoutMinutes: '',
    layerId: '',
    prompt: '',
    scriptId: '',
    subagent: '',
    provider: '',
    model: '',
    effort: '',
    triggerEvent: '',
    onSuccessTaskId: '',
    onFailureTaskId: '',
    notifyWebhookUrl: '',
    notifyOn: 'error',
    enabled: true,
    ...overrides,
  };
}

describe('automations-ui.util', () => {
  it('exposes valid preset, cron, interval, and fallback model constants', () => {
    expect(AUTOMATION_PRESETS.length).toBeGreaterThanOrEqual(6);
    expect(CRON_PRESETS.every((p) => p.expr.trim().split(/\s+/).length === 5)).toBe(true);
    expect(INTERVAL_OPTIONS.some((o) => o.value === 'custom')).toBe(true);
    expect(ANTIGRAVITY_FALLBACK_MODELS.length).toBeGreaterThan(0);
  });

  it('detects installed presets by kind and name', () => {
    const preset = AUTOMATION_PRESETS[0];
    expect(isPresetInstalled([], preset)).toBe(false);
    expect(isPresetInstalled([makeTask({ kind: preset.kind, name: 'Anderer Name' })], preset)).toBe(false);
    expect(isPresetInstalled([makeTask({ kind: preset.kind, name: preset.name })], preset)).toBe(true);
  });

  it('builds preset create payloads enabled by default', () => {
    const deployPreset = AUTOMATION_PRESETS.find((p) => p.id === 'auto-dev-deploy-after-pipeline')!;
    const payload = createPresetCreatePayload(deployPreset);
    expect(payload).toEqual({
      name: deployPreset.name,
      kind: 'deploy',
      intervalMinutes: 60,
      enabled: true,
      provider: undefined,
      model: undefined,
      effort: undefined,
      prompt: 'dev:dry-run',
      triggerEvent: 'pipeline.completed',
    });
  });

  describe('buildWorkflowChains', () => {
    it('returns only interesting tasks and resolves chains, failure targets, and webhook alerts', () => {
      const t1 = makeTask({
        id: 't1',
        name: 'Build',
        triggerEvent: 'pipeline.completed',
        onSuccessTaskId: 't2',
        onFailureTaskId: 'tFail',
      });
      const t2 = makeTask({
        id: 't2',
        name: 'Smoke',
        onSuccessTaskId: 't3',
        notifyWebhookUrl: 'https://hooks.example.com/notify',
      });
      const t3 = makeTask({ id: 't3', name: 'Notify', onFailureTaskId: 'missing-id' });
      const tFail = makeTask({ id: 'tFail', name: 'Rollback' });
      const boring = makeTask({ id: 'plain', name: 'Standalone' });

      const chains = buildWorkflowChains([t1, t2, t3, tFail, boring]);
      expect(chains.map((c) => c.root.id)).toEqual(['t1', 't2', 't3']);
      expect(chains[0].steps.map((s) => s.id)).toEqual(['t1', 't2', 't3']);
      expect(chains[0].failureTargets).toEqual(['Rollback', 'missing-id']);
      expect(chains[0].hasWebhookAlert).toBe(true);
      expect(chains[2].hasWebhookAlert).toBe(false);
    });

    it('guards against cycles and caps chain length at 5 steps', () => {
      const a = makeTask({ id: 'a', onSuccessTaskId: 'b', triggerEvent: 'deploy.succeeded' });
      const b = makeTask({ id: 'b', onSuccessTaskId: 'a' });
      expect(buildWorkflowChains([a, b])[0].steps.map((s) => s.id)).toEqual(['a', 'b']);

      const line = Array.from({ length: 7 }, (_, i) =>
        makeTask({
          id: `n${i}`,
          triggerEvent: i === 0 ? 'pipeline.completed' : undefined,
          onSuccessTaskId: i < 6 ? `n${i + 1}` : undefined,
        }),
      );
      const firstChain = buildWorkflowChains(line)[0];
      expect(firstChain.steps.map((s) => s.id)).toEqual(['n0', 'n1', 'n2', 'n3', 'n4']);
    });
  });

  it('resolves provider models with antigravity fallback', () => {
    const providers = [
      { id: 'claude-code', models: [{ id: 'sonnet-4', label: 'Sonnet 4' }] },
      { id: 'antigravity', models: [] },
    ] as unknown as ProviderStatus[];

    expect(modelsForProvider('', providers)).toEqual([]);
    expect(modelsForProvider('claude-code', providers)).toEqual([{ id: 'sonnet-4', label: 'Sonnet 4' }]);
    expect(modelsForProvider('antigravity', providers)).toEqual(ANTIGRAVITY_FALLBACK_MODELS);
    expect(modelsForProvider('unknown', providers)).toEqual([]);
  });

  it('filters live scheduler bus events', () => {
    const base: BusEvent = {
      id: 'ev-1',
      workspaceId: 'ws-1',
      provider: 'system',
      timestamp: '2026-12-01T10:00:00Z',
      type: 'stdout',
      agentName: 'scheduler',
      message: 'tick',
    };
    expect(isSchedulerEvent(base)).toBe(true);
    expect(isSchedulerEvent({ ...base, agentName: 'automation:job1', type: 'task' })).toBe(true);
    expect(isSchedulerEvent({ ...base, agentName: 'automation:job1', type: 'handoff' })).toBe(true);
    expect(isSchedulerEvent({ ...base, agentName: 'automation:job1', type: 'error' })).toBe(true);
    expect(isSchedulerEvent({ ...base, agentName: 'automation:job1', type: 'stdout' })).toBe(false);
    expect(isSchedulerEvent({ ...base, agentName: 'planner', type: 'task' })).toBe(false);
  });

  it('resolves intervals and parses optional timeout bounds', () => {
    expect(resolveIntervalMinutes('60', 12)).toBe(60);
    expect(resolveIntervalMinutes('custom', 45.9)).toBe(45);

    expect(intervalToPresetAndCustom(120)).toEqual({ preset: '120', custom: 120 });
    expect(intervalToPresetAndCustom(77)).toEqual({ preset: 'custom', custom: 77 });
    expect(intervalToPresetAndCustom(undefined)).toEqual({ preset: '60', custom: 60 });

    expect(parseOptionalTimeout(null)).toEqual({});
    expect(parseOptionalTimeout('   ')).toEqual({});
    expect(parseOptionalTimeout('1')).toEqual({ value: 1 });
    expect(parseOptionalTimeout(180)).toEqual({ value: 180 });
    expect(parseOptionalTimeout('12.9')).toEqual({ value: 12 });
    expect(parseOptionalTimeout('0').error).toBeTruthy();
    expect(parseOptionalTimeout('-5').error).toBeTruthy();
    expect(parseOptionalTimeout('181').error).toBeTruthy();
    expect(parseOptionalTimeout('abc').error).toBeTruthy();
  });

  it('validates automation drafts across schedule, timeout, and kind requirements', () => {
    expect(validateAutomationDraft('graph_refresh', makeDraft({ name: '   ' }))).toContain('Namen');
    expect(
      validateAutomationDraft('graph_refresh', makeDraft({ intervalPreset: 'custom', customInterval: 3 })),
    ).toContain('5 Minuten');
    expect(
      validateAutomationDraft(
        'graph_refresh',
        makeDraft({ intervalPreset: 'custom', customInterval: 3, cronExpr: '0 * * * *' }),
      ),
    ).toBe('');
    expect(validateAutomationDraft('graph_refresh', makeDraft({ timeoutMinutes: 200 }))).toContain('Timeout');
    expect(validateAutomationDraft('custom_prompt', makeDraft({ prompt: '  ' }))).toContain('Prompt');
    expect(validateAutomationDraft('pipeline', makeDraft({ prompt: '' }))).toContain('Ticket');
    expect(validateAutomationDraft('script', makeDraft({ scriptId: '' }))).toContain('Skript');
    expect(validateAutomationDraft('webhook', makeDraft({ prompt: 'https://example.com' }))).toBe('');
    expect(validateAutomationDraft('custom_prompt', makeDraft({ prompt: 'Check TODOs' }))).toBe('');
  });

  it('builds create and patch payloads with exact field trimming and conditionals', () => {
    const createPayload = buildCreatePayload(
      'custom_prompt',
      makeDraft({
        name: '  Daily Check  ',
        intervalPreset: 'custom',
        customInterval: 2,
        cronExpr: ' 0 9 * * 1-5 ',
        timeoutMinutes: '25',
        layerId: ' backend ',
        prompt: ' Audit ',
        provider: ' antigravity ',
        model: ' gemini-4-hydrogen ',
        effort: ' high ',
        subagent: ' security-auditor ',
        triggerEvent: ' deploy.failed ',
        onSuccessTaskId: ' t2 ',
        onFailureTaskId: ' t3 ',
        notifyWebhookUrl: ' https://discord.example/hook ',
        notifyOn: ' always ',
        enabled: false,
      }),
    );

    expect(createPayload).toEqual({
      name: 'Daily Check',
      kind: 'custom_prompt',
      intervalMinutes: 60,
      enabled: false,
      cronExpr: '0 9 * * 1-5',
      timeoutMinutes: 25,
      layerId: 'backend',
      prompt: 'Audit',
      provider: 'antigravity',
      model: 'gemini-4-hydrogen',
      effort: 'high',
      subagent: 'security-auditor',
      triggerEvent: 'deploy.failed',
      onSuccessTaskId: 't2',
      onFailureTaskId: 't3',
      notifyWebhookUrl: 'https://discord.example/hook',
      notifyOn: 'always',
    });

    const scriptPayload = buildCreatePayload(
      'script',
      makeDraft({ scriptId: ' npm:test ', notifyWebhookUrl: '' }),
    );
    expect(scriptPayload.scriptId).toBe('npm:test');
    expect(scriptPayload.notifyOn).toBeUndefined();

    const patchPayload = buildPatchPayload(
      { intervalMinutes: 30 },
      makeDraft({
        name: ' Updated ',
        intervalPreset: 'custom',
        customInterval: 1,
        timeoutMinutes: '',
        cronExpr: ' ',
      }),
    );
    expect(patchPayload.name).toBe('Updated');
    expect(patchPayload.intervalMinutes).toBe(30);
    expect(patchPayload.timeoutMinutes).toBe(0);
    expect(patchPayload.cronExpr).toBe('');
  });

  it('round-trips schedule task fields into edit drafts', () => {
    const task = makeTask({
      intervalMinutes: 42,
      cronExpr: '0 2 * * *',
      timeoutMinutes: 10,
      layerId: 'api',
      prompt: 'dev:dry-run',
      notifyWebhookUrl: 'https://example.com/hook',
      notifyOn: 'success',
      enabled: false,
    });
    const draft = scheduleDraftFromTask(task);
    expect(draft.intervalPreset).toBe('custom');
    expect(draft.customInterval).toBe(42);
    expect(draft.cronExpr).toBe('0 2 * * *');
    expect(draft.timeoutMinutes).toBe(10);
    expect(draft.notifyOn).toBe('success');
    expect(draft.enabled).toBe(false);
  });

  it('maps labels and badge statuses for all kinds, statuses, events, and prompts', () => {
    const kinds: ExtendedAutomationKind[] = [
      'graph_refresh',
      'quality_gate',
      'repo_audit',
      'safety_handoff',
      'custom_prompt',
      'pipeline',
      'script',
      'webhook',
      'ssh_check',
      'deploy',
    ];
    for (const k of kinds) {
      expect(kindLabel(k).length).toBeGreaterThan(0);
      expect(['info', 'success', 'neutral', 'warning', 'danger']).toContain(kindBadgeStatus(k));
    }

    expect(statusBadgeStatus('ok')).toBe('success');
    expect(statusBadgeStatus('error')).toBe('danger');
    expect(statusBadgeStatus('running')).toBe('info');
    expect(statusBadgeStatus(undefined)).toBe('neutral');

    expect(statusLabel('ok')).toBe('OK');
    expect(statusLabel('error')).toBe('Fehler');
    expect(statusLabel('running')).toBe('Läuft');
    expect(statusLabel(undefined)).toBe('Ausstehend');

    expect(triggerEventLabel('pipeline.completed')).toBe('Pipeline fertig');
    expect(triggerEventLabel('deploy.succeeded')).toBe('Deploy OK');
    expect(triggerEventLabel('deploy.failed')).toBe('Deploy Fehler');
    expect(triggerEventLabel('custom.event')).toBe('custom.event');
    expect(triggerEventLabel('')).toBe('Zeitplan');

    expect(promptFieldLabel('pipeline')).toContain('Pipeline');
    expect(promptFieldLabel('webhook')).toContain('Webhook');
    expect(promptFieldLabel('ssh_check')).toContain('SSH');
    expect(promptFieldLabel('deploy')).toContain('Deploy');
    expect(promptFieldLabel('custom_prompt')).toBe('KI-Prompt');
  });

  it('formats layers, scripts, subagents, AI badges, models, durations, and timestamps', () => {
    const layers = [{ id: 'be', name: 'Backend' }] as LayerConfig[];
    expect(layerDisplayName('be', layers)).toBe('Backend');
    expect(layerDisplayName('missing', layers)).toBe('missing');

    const scripts = [{ id: 's1', layerName: 'web', name: 'build', source: 'npm', command: 'npm run build' }] as ProjectScript[];
    expect(scriptDisplayName('s1', scripts)).toBe('web · build');
    expect(scriptDisplayName('s2', scripts)).toBe('s2');
    expect(hasScriptInList(' s1 ', scripts)).toBe(true);
    expect(hasScriptInList('s2', scripts)).toBe(false);

    const agentWithSpec = { name: 'qa.md', spec: { id: 'qa-bot', title: 'QA Bot' } } as AgentFile;
    const agentFileOnly = { name: 'verifier.md' } as AgentFile;
    expect(subagentId(agentWithSpec)).toBe('qa-bot');
    expect(subagentLabel(agentWithSpec)).toBe('QA Bot (qa-bot)');
    expect(subagentId(agentFileOnly)).toBe('verifier');
    expect(subagentLabel(agentFileOnly)).toBe('verifier');
    expect(hasSubagentInList(' qa-bot ', [agentWithSpec, agentFileOnly])).toBe(true);
    expect(hasSubagentInList('other', [agentWithSpec])).toBe(false);

    expect(formatAiBadge({ provider: 'antigravity', model: 'hydrogen', effort: 'low' })).toBe(
      'antigravity · hydrogen · low',
    );
    expect(formatModelOption({ id: 'm1', label: 'Model One', tier: 'Fast' } as ModelOption)).toBe(
      'Model One (Fast)',
    );
    expect(formatModelOption({ id: 'm2', label: 'Model Two' } as ModelOption)).toBe('Model Two');

    expect(formatDurationSec(undefined)).toBe('0\u00a0s');
    expect(formatDurationSec(-2)).toBe('0\u00a0s');
    expect(formatDurationSec(12.34)).toBe('12,3\u00a0s');
    expect(formatDurationSec(120)).toBe('2\u00a0m');
    expect(formatDurationSec(125)).toBe('2\u00a0m\u00a05\u00a0s');

    expect(formatTimestamp('')).toBe('—');
    expect(formatTimestamp('not-a-date')).toBe('not-a-date');
    expect(formatTimestamp('2026-12-01T10:15:30Z')).not.toBe('—');
  });

  it('sorts history, summarizes latest entry, resolves task names, and upserts immutably', () => {
    const task = makeTask({
      history: [
        { timestamp: '2026-12-01T08:00:00Z', ok: false, summary: 'fail', durationSec: 2 },
        { timestamp: '2026-12-01T10:00:00Z', ok: true, summary: 'ok', durationSec: 4 },
      ],
    });
    expect(recentHistory(task).map((h) => h.summary)).toEqual(['ok', 'fail']);
    expect(historySummary(task)).toContain('OK');
    expect(historySummary({ history: [] })).toBe('Keine Läufe protokolliert');

    const t1 = makeTask({ id: 'a', name: 'Alpha' });
    const t2 = makeTask({ id: 'b', name: 'Beta' });
    expect(taskNameById([t1, t2], '')).toBe('–');
    expect(taskNameById([t1, t2], 'b')).toBe('Beta');
    expect(taskNameById([t1, t2], 'z')).toBe('z');

    const inserted = upsertSchedule([t1], t2);
    expect(inserted.map((t) => t.id)).toEqual(['b', 'a']);
    const updated = upsertSchedule(inserted, { ...t1, name: 'Alpha 2' });
    expect(updated.find((t) => t.id === 'a')?.name).toBe('Alpha 2');
    expect(inserted.find((t) => t.id === 'a')?.name).toBe('Alpha');
  });
});
