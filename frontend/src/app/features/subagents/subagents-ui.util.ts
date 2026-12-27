import { ZBadgeStatus } from 'zenit-ui';
import {
  SubagentAgentFile,
  SubagentMergeStrategy,
  SubagentRunRecord,
  SubagentSpecConfig,
  SubagentTemplate,
  resolveSubagentCategoryMeta,
} from '../../core/subagents-api.service';
import { BusEvent } from '../../core/models';

export type StudioTab = 'catalog' | 'editor' | 'swarm';
export type RunFilter = 'all' | 'active' | 'completed' | 'failed' | 'worktree';
export type SwarmPresetId = 'full-audit' | 'quality-tests' | 'installed';

export interface DiffLineItem {
  index: number;
  text: string;
  kind: 'add' | 'del' | 'hunk' | 'meta' | 'ctx';
}

export interface SwarmCandidate {
  id: string;
  title: string;
  description: string;
  category: string;
  icon: string;
  access: string;
  model: string;
  effort: string;
  defaultPrompt: string;
  worktree: boolean;
  installed: boolean;
}

export interface McpToolPreset {
  label: string;
  tools: readonly string[];
}

export interface ModelQuickPreset {
  label: string;
  provider: string;
  model: string;
  effort: string;
  highlight?: boolean;
  icon?: string;
}

export interface SubagentEditorDraft {
  id: string;
  title: string;
  category: string;
  icon: string;
  description: string;
  tagsInput: string;
  access: string;
  worktree: boolean;
  tier: string;
  provider: string;
  model: string;
  effort: string;
  timeoutSec: number | string | null;
  maxTokens: number | string | null;
  escalateOnRetry: boolean;
  defaultPrompt: string;
  body: string;
  builtin: boolean;
  allowedMcpTools: string[];
  rules: string[];
}

export interface SwarmLaunchConfig {
  provider: string;
  model: string;
  effort: string;
  prompt: string;
  keepWorktree: boolean;
}

export const ANALYSIS_SPECIALIST_IDS: readonly string[] = [
  'security-auditor',
  'code-quality',
  'performance-analyst',
  'ui-ux-reviewer',
  'api-architect',
];

export const QUALITY_TEST_IDS: readonly string[] = [
  'code-quality',
  'test-engineer',
  'refactoring-specialist',
];

export const MAX_PARALLEL_SWARM = 32;

export const ICON_PRESETS: readonly string[] = [
  'shield',
  'verified',
  'speed',
  'palette',
  'api',
  'bug_report',
  'cloud_done',
  'build',
  'code',
  'web',
  'travel_explore',
  'architecture',
  'psychology',
  'smart_toy',
];

export const MCP_TOOL_PRESETS: readonly McpToolPreset[] = [
  {
    label: 'Sicherheit',
    tools: [
      'zenit_graph_query',
      'zenit_graph_callchain',
      'zenit_graph_diff_impact',
      'zenit_graph_alerts',
      'zenit_api_routes',
      'zenit_env_check',
      'zenit_git_changes',
      'zenit_memory_search',
    ],
  },
  {
    label: 'Qualität & Graph',
    tools: [
      'zenit_graph_analytics',
      'zenit_graph_hotspots',
      'zenit_graph_similar',
      'zenit_graph_arch_check',
      'zenit_graph_diff_impact',
      'zenit_graph_alerts',
      'zenit_git_changes',
    ],
  },
  {
    label: 'Performance',
    tools: [
      'zenit_graph_hotspots',
      'zenit_graph_callchain',
      'zenit_graph_analytics',
      'zenit_graph_benchmark',
      'zenit_service_logs',
      'zenit_memory_search',
    ],
  },
  {
    label: 'UI & Browser',
    tools: [
      'zenit_browser_navigate',
      'zenit_browser_audit',
      'zenit_browser_dom',
      'zenit_browser_screenshot',
      'zenit_browser_console',
      'zenit_browser_test',
    ],
  },
  {
    label: 'API & Contracts',
    tools: [
      'zenit_graph_contracts',
      'zenit_api_routes',
      'zenit_api_request',
      'zenit_graph_callchain',
      'zenit_graph_brief',
    ],
  },
  {
    label: 'DevOps & Env',
    tools: [
      'zenit_env_analyze',
      'zenit_env_status',
      'zenit_env_check',
      'zenit_service_list',
      'zenit_service_logs',
      'zenit_forge_pipelines',
    ],
  },
];

export const MODEL_QUICK_PRESETS: readonly ModelQuickPreset[] = [
  {
    label: 'gemini-4-hydrogen · high',
    provider: 'antigravity',
    model: 'gemini-4-hydrogen',
    effort: 'high',
    highlight: true,
  },
  {
    label: 'gemini-4-neon · high',
    provider: 'antigravity',
    model: 'gemini-4-neon',
    effort: 'high',
  },
  {
    label: 'gemini-4-neon-xhigh',
    provider: 'antigravity',
    model: 'gemini-4-neon-xhigh',
    effort: '',
  },
  {
    label: 'claude-sonnet-4-6',
    provider: 'claude-code',
    model: 'claude-sonnet-4-6',
    effort: 'high',
  },
];

export function defaultSwarmLaunchConfig(): SwarmLaunchConfig {
  return {
    provider: 'antigravity',
    model: 'gemini-4-hydrogen',
    effort: 'high',
    prompt: '',
    keepWorktree: true,
  };
}

export function normalizeSlug(raw: string): string {
  return raw
    .trim()
    .replace(/\.md$/i, '')
    .toLowerCase()
    .replace(/[^a-z0-9_-]+/g, '-')
    .replace(/^[-_]+|[-_]+$/g, '');
}

export function stripMd(name: string): string {
  return (name ?? '').replace(/\.md$/i, '');
}

export function emptySpec(): SubagentSpecConfig {
  return {
    id: '',
    name: '',
    title: '',
    description: '',
    category: 'quality',
    icon: 'smart_toy',
    tags: [],
    tier: 'reviewer',
    access: 'read-only',
    worktree: false,
    provider: '',
    model: 'gemini-4-hydrogen',
    effort: 'high',
    rules: ['00-single-point-of-contact.md'],
    allowedMcpTools: ['zenit_graph_query', 'zenit_memory_search'],
    maxTokens: 100000,
    timeoutSec: 420,
    escalateOnRetry: true,
    defaultPrompt: '',
    builtin: false,
    hasFrontmatter: true,
    body: '# Neuer Spezialist\n\nDu berichtest strukturiert und ausschließlich an den Master-Orchestrator.\n',
  };
}

export function specToEditorDraft(spec: SubagentSpecConfig): SubagentEditorDraft {
  const access = spec.access || 'read-only';
  return {
    id: spec.id || '',
    title: spec.title || '',
    category: spec.category || 'quality',
    icon: spec.icon || 'smart_toy',
    description: spec.description || '',
    tagsInput: (spec.tags ?? []).join(', '),
    access,
    worktree: access === 'read-only' ? false : Boolean(spec.worktree ?? access === 'worktree-write'),
    tier: spec.tier || 'reviewer',
    provider: spec.provider || '',
    model: spec.model || '',
    effort: spec.effort || '',
    timeoutSec: spec.timeoutSec && spec.timeoutSec > 0 ? spec.timeoutSec : 420,
    maxTokens: spec.maxTokens && spec.maxTokens >= 0 ? spec.maxTokens : 100000,
    escalateOnRetry: Boolean(spec.escalateOnRetry),
    defaultPrompt: spec.defaultPrompt || '',
    body: spec.body || '',
    builtin: Boolean(spec.builtin),
    allowedMcpTools: [...(spec.allowedMcpTools ?? [])],
    rules: [...(spec.rules ?? [])],
  };
}

export function editorDraftToSpec(draft: SubagentEditorDraft): SubagentSpecConfig {
  const id = normalizeSlug(draft.id || draft.title);
  const tags = parseCommaList(draft.tagsInput);
  return {
    id,
    name: id ? `${id}.md` : '',
    title: draft.title.trim() || id,
    description: draft.description.trim(),
    category: draft.category,
    icon: draft.icon.trim() || 'smart_toy',
    tags,
    tier: draft.tier,
    access: draft.access,
    worktree: draft.access === 'read-only' ? false : draft.worktree,
    provider: draft.provider.trim(),
    model: draft.model.trim(),
    effort: draft.effort.trim(),
    rules: [...draft.rules],
    allowedMcpTools: [...draft.allowedMcpTools],
    maxTokens: Number(draft.maxTokens) || 0,
    timeoutSec: Number(draft.timeoutSec) || 420,
    escalateOnRetry: draft.escalateOnRetry,
    defaultPrompt: draft.defaultPrompt.trim(),
    body: draft.body,
  };
}

export function parseCommaList(raw: string): string[] {
  return (raw ?? '')
    .split(',')
    .map((item) => item.trim())
    .filter((item) => item.length > 0);
}

export function mergeUniqueStrings(
  existing: readonly string[],
  additions: readonly string[],
): string[] {
  const next = [...existing];
  for (const item of additions) {
    const trimmed = item.trim();
    if (trimmed && !next.includes(trimmed)) {
      next.push(trimmed);
    }
  }
  return next;
}

export function nextDuplicateId(baseId: string, installedIds: ReadonlySet<string>): string {
  const safeBase = baseId || 'custom-subagent';
  let copyId = `${safeBase}-copy`;
  let n = 2;
  while (installedIds.has(copyId)) {
    copyId = `${safeBase}-copy-${n++}`;
  }
  return copyId;
}

export function normalizeMergeStrategy(strategy: string): SubagentMergeStrategy {
  return strategy === 'squash' ||
    strategy === 'ff-only' ||
    strategy === 'cherry-pick' ||
    strategy === 'merge'
    ? strategy
    : 'no-ff';
}

export function parseDiffLines(raw: string | undefined): DiffLineItem[] {
  const value = raw ?? '';
  if (!value.trim()) return [];
  const lines = value.replace(/\r\n/g, '\n').split('\n');
  if (lines.length > 0 && lines[lines.length - 1] === '') {
    lines.pop();
  }
  return lines.map((text, idx) => {
    let kind: DiffLineItem['kind'] = 'ctx';
    if (text.startsWith('@@')) {
      kind = 'hunk';
    } else if (
      text.startsWith('diff --git') ||
      text.startsWith('index ') ||
      text.startsWith('--- ') ||
      text.startsWith('+++ ') ||
      text.startsWith('new file mode') ||
      text.startsWith('deleted file mode')
    ) {
      kind = 'meta';
    } else if (text.startsWith('+')) {
      kind = 'add';
    } else if (text.startsWith('-')) {
      kind = 'del';
    }
    return { index: idx + 1, text, kind };
  });
}

export function isActiveRunStatus(status: SubagentRunRecord['status']): boolean {
  return status === 'RUNNING' || status === 'QUEUED';
}

export function hasActiveWorktree(run: SubagentRunRecord): boolean {
  return Boolean(run.usingWorktree && !run.worktreeCleaned);
}

export function buildInstalledIdSet(agents: readonly SubagentAgentFile[]): Set<string> {
  const ids = new Set<string>();
  for (const agent of agents) {
    const id = (agent.spec?.id || stripMd(agent.name)).toLowerCase();
    if (id) ids.add(id);
  }
  return ids;
}

export function findAgentById(
  agents: readonly SubagentAgentFile[],
  id: string,
): SubagentAgentFile | undefined {
  const target = normalizeSlug(id);
  if (!target) return undefined;
  return agents.find((agent) => normalizeSlug(agent.spec?.id || agent.name) === target);
}

export function filterCatalogTemplates(
  templates: readonly SubagentTemplate[],
  category: string,
  search: string,
): SubagentTemplate[] {
  const q = search.trim().toLowerCase();
  return templates.filter((tpl) => {
    if (category !== 'all' && tpl.category !== category) return false;
    if (q) {
      const hay =
        `${tpl.id} ${tpl.title} ${tpl.description} ${tpl.category} ${tpl.tags.join(' ')}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });
}

export function filterInstalledAgents(
  agents: readonly SubagentAgentFile[],
  search: string,
): SubagentAgentFile[] {
  const q = search.trim().toLowerCase();
  return agents.filter((agent) => {
    if (!q) return true;
    const spec = agent.spec;
    const hay =
      `${agent.name} ${spec?.id ?? ''} ${spec?.title ?? ''} ${spec?.category ?? ''} ${(spec?.tags ?? []).join(' ')}`.toLowerCase();
    return hay.includes(q);
  });
}

export function filterRuns(
  runs: readonly SubagentRunRecord[],
  filter: RunFilter,
): SubagentRunRecord[] {
  return runs.filter((run) => {
    switch (filter) {
      case 'active':
        return isActiveRunStatus(run.status);
      case 'completed':
        return run.status === 'COMPLETED';
      case 'failed':
        return run.status === 'FAILED' || run.status === 'CANCELED';
      case 'worktree':
        return hasActiveWorktree(run);
      default:
        return true;
    }
  });
}

export function buildSwarmCandidates(
  workspaceAgents: readonly SubagentAgentFile[],
  catalogTemplates: readonly SubagentTemplate[],
): SwarmCandidate[] {
  const byId = new Map<string, SwarmCandidate>();
  for (const agent of workspaceAgents) {
    const spec = agent.spec;
    const id = spec?.id || stripMd(agent.name);
    if (!id) continue;
    byId.set(id, {
      id,
      title: spec?.title || id,
      description: spec?.description || '',
      category: spec?.category || 'engineering',
      icon: spec?.icon || 'smart_toy',
      access: spec?.access || 'read-only',
      model: spec?.model || '',
      effort: spec?.effort || '',
      defaultPrompt: spec?.defaultPrompt || '',
      worktree: Boolean(spec?.worktree || spec?.access === 'worktree-write'),
      installed: true,
    });
  }
  for (const tpl of catalogTemplates) {
    if (byId.has(tpl.id)) continue;
    byId.set(tpl.id, {
      id: tpl.id,
      title: tpl.title,
      description: tpl.description,
      category: tpl.category,
      icon: tpl.icon || 'smart_toy',
      access: tpl.spec.access || 'read-only',
      model: tpl.spec.model || '',
      effort: tpl.spec.effort || '',
      defaultPrompt: tpl.spec.defaultPrompt || '',
      worktree: Boolean(tpl.spec.worktree || tpl.spec.access === 'worktree-write'),
      installed: false,
    });
  }
  return Array.from(byId.values());
}

export function isSubagentLifecycleEvent(ev: BusEvent): boolean {
  const isSubagent = Boolean(ev.subagent) || (ev.agentName ?? '').startsWith('subagent:');
  if (!isSubagent && ev.type !== 'task' && ev.type !== 'error') {
    return false;
  }
  return ev.type === 'task' || ev.type === 'error' || ev.type === 'handoff';
}

export function resolveCategoryLabel(catId: string): string {
  return resolveSubagentCategoryMeta(catId).label;
}

export function accessBadgeStatus(access?: string): ZBadgeStatus {
  switch ((access ?? '').toLowerCase()) {
    case 'read-only':
      return 'warning';
    case 'worktree-write':
      return 'success';
    case 'workspace-write':
      return 'info';
    default:
      return 'neutral';
  }
}

export function modelBadgeStatus(model?: string): ZBadgeStatus {
  const m = (model ?? '').toLowerCase();
  if (m.includes('hydrogen')) return 'success';
  if (m.includes('neon')) return 'info';
  if (m.includes('opus') || m.includes('carbon')) return 'warning';
  return 'neutral';
}

export function formatModelEffort(model?: string, effort?: string): string {
  if (model && effort) return `${model} · ${effort}`;
  if (model) return model;
  if (effort) return `Auto · ${effort}`;
  return 'Auto';
}

export function runStatusBadge(status: SubagentRunRecord['status']): ZBadgeStatus {
  switch (status) {
    case 'COMPLETED':
      return 'success';
    case 'FAILED':
      return 'danger';
    case 'CANCELED':
      return 'warning';
    default:
      return 'info';
  }
}

export function runCardClass(status: SubagentRunRecord['status']): string {
  switch (status) {
    case 'RUNNING':
    case 'QUEUED':
      return 'sa-run-card--running';
    case 'COMPLETED':
      return 'sa-run-card--completed';
    case 'FAILED':
      return 'sa-run-card--failed';
    case 'CANCELED':
      return 'sa-run-card--canceled';
    default:
      return '';
  }
}

export function runElapsedSec(run: SubagentRunRecord, nowMs: number): number {
  if (isActiveRunStatus(run.status) && (run.startedAt || run.createdAt)) {
    const ref = new Date(run.startedAt || run.createdAt).getTime();
    const diff = (nowMs - ref) / 1000;
    if (!Number.isNaN(diff) && diff >= 0) return diff;
  }
  return run.runtimeSec ?? 0;
}

export function formatDuration(sec: number): string {
  const s = Math.max(0, Math.floor(sec || 0));
  if (s < 60) return `${s}\u00a0s`;
  const m = Math.floor(s / 60);
  const r = s % 60;
  return r > 0 ? `${m}\u00a0m\u00a0${r}\u00a0s` : `${m}\u00a0m`;
}

export function formatTime(ts: string): string {
  if (!ts) return '—';
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return ts;
  return d.toLocaleTimeString('de-DE');
}

export function truncateText(text: string, max: number): string {
  const clean = (text ?? '').trim();
  if (clean.length <= max) return clean;
  return `${clean.slice(0, max)}…`;
}
