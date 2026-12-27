import { describe, expect, it } from 'vitest';
import { CodeSearchMatch, CodeTodoItem, LayerConfig, Workspace } from '../../core/models';
import {
  DEV_POWER_PROMPTS,
  ExtendedCodeFilePreview,
  PREVIEW_PAGE_SIZE,
  buildCodeSearchParams,
  buildFilePreviewParams,
  buildMatchAgentPrompt,
  buildPowerPromptText,
  buildPreviewAgentPrompt,
  buildTodoFixPrompt,
  buildTodoTaskPayload,
  computeHeaderSubtitle,
  computeInitialPreviewStart,
  computeNextPreviewStart,
  computePreviewRangeLabel,
  computePromptTargetLabel,
  computeTodoCounts,
  extractCodeExplorerError,
  filterTodosByKind,
  formatPreviewContent,
  hasWorkspaceLayer,
  layerBadgeStatus,
  matchKey,
  previewKey,
  resolveDefaultPromptTarget,
  toTodoKindFilter,
  todoIdentity,
  todoKey,
  todoKindBadgeStatus,
  todoPriority,
} from './code-explorer-ui.util';

const sampleLayers: LayerConfig[] = [
  { id: 'frontend-app', name: 'Frontend', path: '/repo/frontend', role: 'frontend', triggers: [], canRequest: [], requireApproval: false, maxHops: 2 },
  { id: 'backend-api', name: 'Backend API', path: '/repo/backend', role: 'backend', triggers: [], canRequest: [], requireApproval: false, maxHops: 2 },
];

const sampleWorkspace: Workspace = {
  id: 'ws-1',
  name: 'Zenit Ops',
  path: '/repo',
  group: 'core',
  defaultProvider: 'codex',
  createdAt: '2026-12-27T10:00:00Z',
  hasHarness: true,
  hasClaudeDir: false,
  layers: sampleLayers,
  runtime: {
    workspaceId: 'ws-1',
    status: 'IDLE',
    queue: [],
  },
};

describe('code-explorer-ui.util', () => {
  describe('headers, keys, and badges', () => {
    it('computes header subtitles with and without workspace layers', () => {
      expect(computeHeaderSubtitle(null)).toBe(
        'Cross-Repo Code-Suche, TODO / FIXME Radar & 1-Klick Entwickler-Prompts',
      );
      expect(computeHeaderSubtitle(sampleWorkspace)).toBe(
        'Cross-Repo Code-Suche, TODO-Radar & Dev-Snippets für Zenit Ops (2 Repos)',
      );
      expect(computeHeaderSubtitle({ ...sampleWorkspace, layers: [] })).toBe(
        'Cross-Repo Code-Suche, TODO-Radar & Dev-Snippets für Zenit Ops',
      );
    });

    it('builds stable keys for search matches, previews, and todos', () => {
      const match: CodeSearchMatch = {
        layerId: 'backend-api',
        layerName: 'Backend API',
        repoPath: '/repo/backend',
        file: 'main.go',
        line: 42,
        text: 'func main() {}',
      };
      const todo: CodeTodoItem = {
        layerId: 'frontend-app',
        layerName: 'Frontend',
        file: 'app.ts',
        line: 10,
        kind: 'FIXME',
        text: 'Handle empty state',
      };

      expect(matchKey(match, 3)).toBe('backend-api:main.go:42:3');
      expect(previewKey('backend-api', 'main.go')).toBe('backend-api:main.go');
      expect(todoIdentity(todo)).toBe('frontend-app:app.ts:10:FIXME');
      expect(todoKey(todo, 2)).toBe('frontend-app:app.ts:10:FIXME:2');
    });

    it('maps todo kinds and layers to badge statuses and task priorities', () => {
      expect(todoKindBadgeStatus('BUG')).toBe('danger');
      expect(todoKindBadgeStatus('FIXME')).toBe('danger');
      expect(todoKindBadgeStatus('HACK')).toBe('warning');
      expect(todoKindBadgeStatus('TODO')).toBe('info');

      expect(todoPriority('BUG')).toBe('critical');
      expect(todoPriority('FIXME')).toBe('high');
      expect(todoPriority('HACK')).toBe('medium');
      expect(todoPriority('TODO')).toBe('low');

      expect(layerBadgeStatus('')).toBe('neutral');
      expect(layerBadgeStatus('core-backend')).toBe('info');
      expect(layerBadgeStatus('web-API')).toBe('info');
      expect(layerBadgeStatus('admin-frontend')).toBe('success');
      expect(layerBadgeStatus('zenit-ui')).toBe('success');
      expect(layerBadgeStatus('sync-daemon')).toBe('warning');
      expect(layerBadgeStatus('job-worker')).toBe('warning');
      expect(layerBadgeStatus('docs')).toBe('neutral');
    });
  });

  describe('preview pagination & formatting', () => {
    it('computes initial and next preview chunk start lines', () => {
      expect(computeInitialPreviewStart(undefined)).toBe(1);
      expect(computeInitialPreviewStart(400)).toBe(1);
      expect(computeInitialPreviewStart(401)).toBe(PREVIEW_PAGE_SIZE + 1);
      expect(computeInitialPreviewStart(950)).toBe(801);

      const pv: ExtendedCodeFilePreview = {
        layerId: 'backend-api',
        file: 'server.go',
        content: 'a\nb',
        lines: 250,
        startLine: 401,
        truncated: true,
      };
      expect(computeNextPreviewStart(pv, 1)).toBe(651);
      expect(computeNextPreviewStart({ ...pv, startLine: undefined, lines: 0 }, 801)).toBe(1201);
    });

    it('formats preview range labels across empty, partial, total, and truncated states', () => {
      expect(computePreviewRangeLabel(null, 1)).toBe('');
      expect(
        computePreviewRangeLabel(
          { layerId: 'b', file: 'a.go', content: '', lines: 0, truncated: false },
          1,
        ),
      ).toBe('0 Zeilen');
      expect(
        computePreviewRangeLabel(
          {
            layerId: 'b',
            file: 'a.go',
            content: 'x',
            lines: 10,
            startLine: 5,
            totalLines: 100,
            truncated: true,
          },
          1,
        ),
      ).toBe('Zeilen 5–14 von 100');
      expect(
        computePreviewRangeLabel(
          { layerId: 'b', file: 'a.go', content: 'x', lines: 5, truncated: true },
          21,
        ),
      ).toBe('Zeilen 21–25+');
      expect(
        computePreviewRangeLabel(
          { layerId: 'b', file: 'a.go', content: 'x', lines: 5, truncated: false },
          21,
        ),
      ).toBe('Zeilen 21–25');
    });

    it('formats preview lines with padded line numbers and highlight marker', () => {
      expect(formatPreviewContent(null, 1, null)).toBe('');
      expect(
        formatPreviewContent(
          { layerId: 'b', file: 'a.go', content: '', lines: 0, truncated: false },
          1,
          null,
        ),
      ).toBe('');

      const pv: ExtendedCodeFilePreview = {
        layerId: 'b',
        file: 'a.go',
        content: 'alpha\nbeta\ngamma',
        lines: 3,
        startLine: 99,
        truncated: false,
      };
      expect(formatPreviewContent(pv, 1, 100)).toBe(
        '   99 | alpha\n> 100 | beta\n  101 | gamma',
      );
    });
  });

  describe('todos, filters, and prompts', () => {
    const todos: CodeTodoItem[] = [
      { layerId: 'backend-api', layerName: 'Backend API', file: 'a.go', line: 1, kind: 'BUG', text: 'crash' },
      { layerId: 'backend-api', layerName: 'Backend API', file: 'b.go', line: 2, kind: 'FIXME', text: 'slow' },
      { layerId: 'frontend-app', layerName: 'Frontend', file: 'c.ts', line: 3, kind: 'HACK', text: 'temp' },
      { layerId: 'frontend-app', layerName: 'Frontend', file: 'd.ts', line: 4, kind: 'TODO', text: 'cleanup' },
    ];

    it('counts and filters todo markers cleanly', () => {
      expect(computeTodoCounts(todos)).toEqual({ BUG: 1, FIXME: 1, HACK: 1, TODO: 1 });
      expect(filterTodosByKind(todos, 'ALL')).toHaveLength(4);
      expect(filterTodosByKind(todos, 'HACK').map((t) => t.file)).toEqual(['c.ts']);
      expect(toTodoKindFilter('BUG')).toBe('BUG');
      expect(toTodoKindFilter('UNKNOWN')).toBe('ALL');
    });

    it('resolves default prompt targets and labels', () => {
      expect(resolveDefaultPromptTarget(sampleLayers)).toEqual({
        promptTarget: '__pipeline__',
        pipelineStartLayer: 'backend-api',
      });
      expect(resolveDefaultPromptTarget([sampleLayers[0]])).toEqual({
        promptTarget: '__pipeline__',
        pipelineStartLayer: 'frontend-app',
      });
      expect(resolveDefaultPromptTarget([])).toEqual({
        promptTarget: '__workspace__',
        pipelineStartLayer: '',
      });

      expect(computePromptTargetLabel(null, sampleLayers, '__pipeline__', 'backend-api')).toBe('—');
      expect(
        computePromptTargetLabel(sampleWorkspace, sampleLayers, '__pipeline__', 'backend-api'),
      ).toBe('Pipeline (Start: Backend API)');
      expect(
        computePromptTargetLabel(sampleWorkspace, sampleLayers, '__pipeline__', 'missing'),
      ).toBe('Multi-Repo Pipeline');
      expect(
        computePromptTargetLabel(sampleWorkspace, sampleLayers, '__workspace__', ''),
      ).toBe('Master-Orchestrator (Zenit Ops)');
      expect(
        computePromptTargetLabel(sampleWorkspace, sampleLayers, 'frontend-app', ''),
      ).toBe('Repo-Layer: Frontend');
      expect(computePromptTargetLabel(sampleWorkspace, sampleLayers, 'custom', '')).toBe('custom');
      expect(hasWorkspaceLayer(sampleWorkspace, 'backend-api')).toBe(true);
      expect(hasWorkspaceLayer(sampleWorkspace, 'other')).toBe(false);
    });

    it('builds query params and agent/task payloads', () => {
      expect(buildCodeSearchParams('runJob', 'backend-api', true, true, '*.go').toString()).toBe(
        'q=runJob&limit=100&layer=backend-api&regex=true&caseSensitive=true&pathGlob=*.go',
      );
      expect(buildFilePreviewParams('a/b.go', '', 401).toString()).toBe(
        `path=a%2Fb.go&startLine=401&maxLines=${PREVIEW_PAGE_SIZE}`,
      );

      const match: CodeSearchMatch = {
        layerId: 'backend-api',
        layerName: 'Backend API',
        repoPath: '/repo/backend',
        file: 'server.go',
        line: 12,
        text: 'http.ListenAndServe()',
      };
      expect(buildMatchAgentPrompt(match, 'Zenit Ops')).toContain('server.go:12 (Backend API)');
      expect(
        buildPreviewAgentPrompt(
          { layerId: 'backend-api', file: 'server.go', content: '', lines: 1, truncated: false },
          'Backend API',
          'Zenit Ops',
          12,
        ),
      ).toContain('server.go:12 (Backend API)');

      const longTodo: CodeTodoItem = {
        layerId: 'missing-layer',
        layerName: '',
        file: 'x.go',
        line: 7,
        kind: 'BUG',
        text: `  ${'A'.repeat(100)}  `,
      };
      const payload = buildTodoTaskPayload(longTodo, sampleWorkspace);
      expect(payload.title).toBe(`[BUG] ${'A'.repeat(87)}...`);
      expect(payload.priority).toBe('critical');
      expect(payload.targetLayer).toBeUndefined();
      expect(payload.tags).toEqual(['bug']);
      expect(payload.description).toContain('Repo / Layer: missing-layer');

      const emptyTodo: CodeTodoItem = {
        layerId: 'backend-api',
        layerName: 'Backend API',
        file: 'y.go',
        line: 9,
        kind: 'TODO',
        text: '   ',
      };
      const emptyPayload = buildTodoTaskPayload(emptyTodo, sampleWorkspace);
      expect(emptyPayload.title).toBe('[TODO] y.go:9');
      expect(emptyPayload.targetLayer).toBe('backend-api');
      expect(emptyPayload.description).toContain('Keine zusätzliche Beschreibung im Code-Kommentar.');

      expect(buildTodoFixPrompt(emptyTodo, 'Zenit Ops')).toContain('TODO-Marker in y.go:9');
      expect(DEV_POWER_PROMPTS.length).toBeGreaterThanOrEqual(6);
      expect(buildPowerPromptText(DEV_POWER_PROMPTS[0], ' Auth ')).toContain('Fokus: Auth');
      expect(buildPowerPromptText(DEV_POWER_PROMPTS[0], '   ')).not.toContain('Fokus:');
    });
  });

  describe('extractCodeExplorerError', () => {
    it('extracts nested HTTP error strings and falls back safely', () => {
      expect(extractCodeExplorerError({ error: { error: 'Boom' } }, 'Fallback')).toBe('Boom');
      expect(extractCodeExplorerError({ error: { error: '' } }, 'Fallback')).toBe('');
      expect(extractCodeExplorerError({ error: { error: 123 } }, 'Fallback')).toBe('Fallback');
      expect(extractCodeExplorerError(new Error('net'), 'Fallback')).toBe('Fallback');
      expect(extractCodeExplorerError(null, 'Fallback')).toBe('Fallback');
    });
  });
});
