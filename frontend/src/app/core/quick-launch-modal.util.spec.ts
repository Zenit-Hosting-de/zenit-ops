import { describe, expect, it } from 'vitest';
import type { LayerConfig, SavedTemplate, Workspace } from './models';
import {
  QUICK_LAUNCH_PRIORITY_OPTIONS,
  QUICK_LAUNCH_TAB_OPTIONS,
  buildSaveTemplatePayload,
  canSubmitQuickLaunch,
  computeTemplatePatch,
  detectMacPlatform,
  filterVisibleTemplates,
  getCurrentTemplatePrompt,
  getQuickLaunchSubmitIcon,
  getQuickLaunchSubmitLabel,
  getSubmitShortcutHint,
  getTemplateKindForTab,
  isOrchestratorLayer,
  isQuickLaunchTab,
  resolveActiveWorkspace,
  resolveWorkspaceDefaults,
  upsertTemplateList,
} from './quick-launch-modal.util';

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'backend',
    name: 'Backend',
    path: '/repo/backend',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 3,
    ...overrides,
  };
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: '/repo/zenit-ops',
    group: 'Core',
    defaultProvider: 'claude',
    createdAt: '2026-01-01T00:00:00Z',
    hasHarness: true,
    hasClaudeDir: false,
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeTemplate(overrides: Partial<SavedTemplate> = {}): SavedTemplate {
  return {
    id: 'tpl-1',
    kind: 'prompt',
    title: 'Standard-Vorlage',
    prompt: 'Analysiere den Code',
    ...overrides,
  };
}

describe('quick-launch-modal.util', () => {
  it('exports expected tab and priority options', () => {
    expect(QUICK_LAUNCH_TAB_OPTIONS.map((opt) => opt.value)).toEqual([
      'pipeline',
      'prompt',
      'task',
    ]);
    expect(QUICK_LAUNCH_PRIORITY_OPTIONS.map((opt) => opt.value)).toEqual([
      'low',
      'medium',
      'high',
      'critical',
    ]);
  });

  describe('isQuickLaunchTab', () => {
    it('accepts only valid quick launch tab identifiers', () => {
      expect(isQuickLaunchTab('pipeline')).toBe(true);
      expect(isQuickLaunchTab('prompt')).toBe(true);
      expect(isQuickLaunchTab('task')).toBe(true);
      expect(isQuickLaunchTab('other')).toBe(false);
      expect(isQuickLaunchTab('')).toBe(false);
    });
  });

  describe('detectMacPlatform & getSubmitShortcutHint', () => {
    it('detects Apple platforms via platform or userAgent', () => {
      expect(detectMacPlatform({ platform: 'MacIntel', userAgent: '' })).toBe(true);
      expect(detectMacPlatform({ platform: '', userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS)' })).toBe(
        true,
      );
      expect(detectMacPlatform({ platform: 'Linux x86_64', userAgent: 'Chrome' })).toBe(false);
    });

    it('returns the platform-specific submit shortcut hint', () => {
      expect(getSubmitShortcutHint(true)).toBe('⌘↵');
      expect(getSubmitShortcutHint(false)).toBe('Ctrl+↵');
    });
  });

  describe('isOrchestratorLayer', () => {
    it('matches hub roles and steuerer id case-insensitively with trimming', () => {
      expect(isOrchestratorLayer(makeLayer({ role: '  Orchestrator ' }))).toBe(true);
      expect(isOrchestratorLayer(makeLayer({ role: 'HUB' }))).toBe(true);
      expect(isOrchestratorLayer(makeLayer({ role: 'controller' }))).toBe(true);
      expect(isOrchestratorLayer(makeLayer({ id: ' Steuerer ', role: 'worker' }))).toBe(true);
      expect(isOrchestratorLayer(makeLayer({ id: 'frontend', role: 'ui' }))).toBe(false);
    });
  });

  describe('resolveActiveWorkspace', () => {
    it('returns null for empty list, otherwise prefers matching id, fallback, then first', () => {
      const ws1 = makeWorkspace({ id: 'ws-1' });
      const ws2 = makeWorkspace({ id: 'ws-2' });

      expect(resolveActiveWorkspace([], 'ws-1', ws1)).toBeNull();
      expect(resolveActiveWorkspace([ws1, ws2], 'ws-2', ws1)).toBe(ws2);
      expect(resolveActiveWorkspace([ws1, ws2], 'missing', ws2)).toBe(ws2);
      expect(resolveActiveWorkspace([ws1, ws2], 'missing', null)).toBe(ws1);
    });
  });

  describe('resolveWorkspaceDefaults', () => {
    it('resets layers when workspace has no layers', () => {
      expect(resolveWorkspaceDefaults([], 'frontend')).toEqual({
        startLayer: '',
        taskTargetLayer: '',
      });
    });

    it('prefers orchestrator hub as startLayer and preserves valid taskTargetLayer', () => {
      const layers = [
        makeLayer({ id: 'frontend', role: 'ui' }),
        makeLayer({ id: 'hub-main', role: 'orchestrator' }),
      ];

      expect(resolveWorkspaceDefaults(layers, 'frontend')).toEqual({
        startLayer: 'hub-main',
        taskTargetLayer: 'frontend',
      });
      expect(resolveWorkspaceDefaults(layers, 'stale-layer')).toEqual({
        startLayer: 'hub-main',
        taskTargetLayer: '',
      });
    });

    it('falls back to first layer when no orchestrator hub exists', () => {
      const layers = [makeLayer({ id: 'api' }), makeLayer({ id: 'web' })];

      expect(resolveWorkspaceDefaults(layers, '')).toEqual({
        startLayer: 'api',
        taskTargetLayer: '',
      });
    });
  });

  describe('filterVisibleTemplates', () => {
    it('filters by tab kind, prioritizes pipeline_preset in pipeline tab, and caps at 8', () => {
      const templates: SavedTemplate[] = [
        makeTemplate({ id: 'p1', kind: 'prompt' }),
        makeTemplate({ id: 's1', kind: 'snippet' }),
        makeTemplate({ id: 't1', kind: 'task' }),
        makeTemplate({ id: 'empty', kind: '' }),
        makeTemplate({ id: 'pipe1', kind: 'pipeline' }),
        makeTemplate({ id: 'preset1', kind: 'pipeline_preset' }),
        makeTemplate({ id: 'preset2', kind: 'pipeline_preset' }),
        makeTemplate({ id: 'p2', kind: 'prompt' }),
        makeTemplate({ id: 'p3', kind: 'prompt' }),
        makeTemplate({ id: 'p4', kind: 'prompt' }),
        makeTemplate({ id: 'p5', kind: 'prompt' }),
      ];

      const pipelineVisible = filterVisibleTemplates(templates, 'pipeline');
      expect(pipelineVisible).toHaveLength(8);
      expect(pipelineVisible.slice(0, 2).map((t) => t.id)).toEqual(['preset1', 'preset2']);
      expect(pipelineVisible.some((t) => t.id === 's1' || t.id === 't1')).toBe(false);

      expect(filterVisibleTemplates(templates, 'prompt').map((t) => t.id)).toEqual([
        'p1',
        's1',
        'empty',
        'p2',
        'p3',
        'p4',
        'p5',
      ]);

      expect(filterVisibleTemplates(templates, 'task').map((t) => t.id)).toEqual([
        'p1',
        's1',
        't1',
        'empty',
        'p2',
        'p3',
        'p4',
        'p5',
      ]);
      // Input order must not be mutated
      expect(templates[0].id).toBe('p1');
    });
  });

  describe('getCurrentTemplatePrompt', () => {
    it('selects trimmed prompt text per tab with task title fallback', () => {
      const state = {
        ticket: '  Ticket text  ',
        promptText: '  Agent prompt  ',
        taskTitle: '  Task title  ',
        taskDescription: '  Task desc  ',
      };

      expect(getCurrentTemplatePrompt('pipeline', state)).toBe('Ticket text');
      expect(getCurrentTemplatePrompt('prompt', state)).toBe('Agent prompt');
      expect(getCurrentTemplatePrompt('task', state)).toBe('Task desc');
      expect(getCurrentTemplatePrompt('task', { ...state, taskDescription: '   ' })).toBe(
        'Task title',
      );
    });
  });

  describe('canSubmitQuickLaunch', () => {
    const baseState = {
      hasWorkspace: true,
      submitting: false,
      ticket: 'Fix bug',
      startLayer: 'backend',
      promptText: 'Inspect API',
      taskTitle: 'Add tests',
    };

    it('blocks submission without workspace or while submitting', () => {
      expect(canSubmitQuickLaunch('pipeline', { ...baseState, hasWorkspace: false })).toBe(false);
      expect(canSubmitQuickLaunch('prompt', { ...baseState, submitting: true })).toBe(false);
    });

    it('validates required trimmed fields for each tab', () => {
      expect(canSubmitQuickLaunch('pipeline', baseState)).toBe(true);
      expect(canSubmitQuickLaunch('pipeline', { ...baseState, ticket: '   ' })).toBe(false);
      expect(canSubmitQuickLaunch('pipeline', { ...baseState, startLayer: '  ' })).toBe(false);

      expect(canSubmitQuickLaunch('prompt', baseState)).toBe(true);
      expect(canSubmitQuickLaunch('prompt', { ...baseState, promptText: '' })).toBe(false);

      expect(canSubmitQuickLaunch('task', baseState)).toBe(true);
      expect(canSubmitQuickLaunch('task', { ...baseState, taskTitle: ' \t ' })).toBe(false);
    });
  });

  describe('getQuickLaunchSubmitLabel & getQuickLaunchSubmitIcon', () => {
    it('returns the label and icon for each tab', () => {
      expect(getQuickLaunchSubmitLabel('pipeline')).toBe('Pipeline starten');
      expect(getQuickLaunchSubmitLabel('prompt')).toBe('Agent starten');
      expect(getQuickLaunchSubmitLabel('task')).toBe('Task anlegen');

      expect(getQuickLaunchSubmitIcon('pipeline')).toBe('alt_route');
      expect(getQuickLaunchSubmitIcon('prompt')).toBe('play_arrow');
      expect(getQuickLaunchSubmitIcon('task')).toBe('add');
    });
  });

  describe('computeTemplatePatch', () => {
    const layers = [makeLayer({ id: 'backend' }), makeLayer({ id: 'frontend' })];

    it('computes pipeline patch only for valid layer and present fields', () => {
      const tpl = makeTemplate({
        prompt: '  Deploy API  ',
        pipelineConfig: { startLayer: 'frontend', autoPlan: false },
      });

      expect(computeTemplatePatch('pipeline', tpl, layers)).toEqual({
        ticket: 'Deploy API',
        startLayer: 'frontend',
        autoPlan: false,
      });

      const invalidLayerTpl = makeTemplate({
        prompt: '   ',
        pipelineConfig: { startLayer: 'unknown' },
      });
      expect(computeTemplatePatch('pipeline', invalidLayerTpl, layers)).toEqual({});
    });

    it('computes prompt patch only when prompt text is non-empty', () => {
      expect(computeTemplatePatch('prompt', makeTemplate({ prompt: '  Check logs ' }), layers)).toEqual(
        { promptText: 'Check logs' },
      );
      expect(computeTemplatePatch('prompt', makeTemplate({ prompt: '   ' }), layers)).toEqual({});
    });

    it('computes task patch with trimmed title, optional description, and validated target layer', () => {
      const tpl = makeTemplate({
        title: '  Audit Auth  ',
        prompt: '  Review tokens  ',
        pipelineConfig: { startLayer: 'backend' },
      });

      expect(computeTemplatePatch('task', tpl, layers)).toEqual({
        taskTitle: 'Audit Auth',
        taskDescription: 'Review tokens',
        taskTargetLayer: 'backend',
      });

      const emptyPromptTpl = makeTemplate({
        title: '  Empty body ',
        prompt: '',
        pipelineConfig: { startLayer: 'missing' },
      });
      expect(computeTemplatePatch('task', emptyPromptTpl, layers)).toEqual({
        taskTitle: 'Empty body',
      });
    });
  });

  describe('getTemplateKindForTab & buildSaveTemplatePayload', () => {
    it('maps each tab to its saved template kind', () => {
      expect(getTemplateKindForTab('pipeline')).toBe('pipeline_preset');
      expect(getTemplateKindForTab('prompt')).toBe('prompt');
      expect(getTemplateKindForTab('task')).toBe('snippet');
    });

    it('builds save payloads matching tab-specific optional fields', () => {
      expect(
        buildSaveTemplatePayload({
          tab: 'pipeline',
          title: 'Release',
          prompt: 'Ship v2',
          selectedWsId: '  ws-1  ',
          taskTitle: 'Ignored',
          startLayer: '  backend  ',
          autoPlan: false,
        }),
      ).toEqual({
        kind: 'pipeline_preset',
        title: 'Release',
        description: undefined,
        prompt: 'Ship v2',
        workspaceId: 'ws-1',
        pipelineConfig: {
          startLayer: 'backend',
          autoPlan: false,
        },
      });

      expect(
        buildSaveTemplatePayload({
          tab: 'prompt',
          title: 'Review',
          prompt: 'Review diff',
          selectedWsId: '   ',
          taskTitle: 'Ignored',
          startLayer: 'backend',
          autoPlan: true,
        }),
      ).toEqual({
        kind: 'prompt',
        title: 'Review',
        description: undefined,
        prompt: 'Review diff',
        workspaceId: undefined,
        pipelineConfig: undefined,
      });

      expect(
        buildSaveTemplatePayload({
          tab: 'task',
          title: 'Bugfix',
          prompt: 'Fix null check',
          selectedWsId: 'ws-2',
          taskTitle: '  Null-Check fixen  ',
          startLayer: 'backend',
          autoPlan: true,
        }),
      ).toEqual({
        kind: 'snippet',
        title: 'Bugfix',
        description: 'Null-Check fixen',
        prompt: 'Fix null check',
        workspaceId: 'ws-2',
        pipelineConfig: undefined,
      });
    });
  });

  describe('upsertTemplateList', () => {
    it('prepends the new template and removes any duplicate with the same id', () => {
      const a = makeTemplate({ id: 'a', title: 'Old A' });
      const b = makeTemplate({ id: 'b', title: 'B' });
      const nextA = makeTemplate({ id: 'a', title: 'New A' });

      expect(upsertTemplateList([a, b], nextA)).toEqual([nextA, b]);
      expect(upsertTemplateList([b], nextA)).toEqual([nextA, b]);
    });
  });
});
