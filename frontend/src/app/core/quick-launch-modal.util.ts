import type { ZSegmentOption } from 'zenit-ui';
import type {
  LayerConfig,
  SavedTemplate,
  SavedTemplateKind,
  TaskPriority,
  Workspace,
} from './models';

export type QuickLaunchTab = 'pipeline' | 'prompt' | 'task';

export const QUICK_LAUNCH_TAB_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'pipeline', label: 'Pipeline starten' },
  { value: 'prompt', label: 'Agent-Prompt' },
  { value: 'task', label: 'Quick-Task' },
];

export const QUICK_LAUNCH_PRIORITY_OPTIONS: readonly { value: TaskPriority; label: string }[] = [
  { value: 'low', label: 'Niedrig' },
  { value: 'medium', label: 'Normal' },
  { value: 'high', label: 'Hoch' },
  { value: 'critical', label: 'Kritisch' },
];

export interface QuickLaunchPromptState {
  ticket: string;
  promptText: string;
  taskTitle: string;
  taskDescription: string;
}

export interface QuickLaunchSubmitState {
  hasWorkspace: boolean;
  submitting: boolean;
  ticket: string;
  startLayer: string;
  promptText: string;
  taskTitle: string;
}

export interface QuickLaunchWorkspaceDefaults {
  startLayer: string;
  taskTargetLayer: string;
}

export interface QuickLaunchTemplatePatch {
  ticket?: string;
  startLayer?: string;
  autoPlan?: boolean;
  promptText?: string;
  taskTitle?: string;
  taskDescription?: string;
  taskTargetLayer?: string;
}

export interface SaveTemplatePayloadParams {
  tab: QuickLaunchTab;
  title: string;
  prompt: string;
  selectedWsId: string;
  taskTitle: string;
  startLayer: string;
  autoPlan: boolean;
}

export function isQuickLaunchTab(value: string): value is QuickLaunchTab {
  return value === 'pipeline' || value === 'prompt' || value === 'task';
}

export function detectMacPlatform(nav?: Pick<Navigator, 'platform' | 'userAgent'>): boolean {
  const target = nav ?? (typeof navigator !== 'undefined' ? navigator : undefined);
  if (!target) return false;
  return /Mac|iPhone|iPad|iPod/i.test(target.platform || target.userAgent);
}

export function getSubmitShortcutHint(isMac: boolean): string {
  return isMac ? '⌘↵' : 'Ctrl+↵';
}

export function isOrchestratorLayer(layer: LayerConfig): boolean {
  const role = (layer.role ?? '').trim().toLowerCase();
  const id = (layer.id ?? '').trim().toLowerCase();
  return role === 'orchestrator' || role === 'hub' || role === 'controller' || id === 'steuerer';
}

export function resolveActiveWorkspace(
  workspaces: readonly Workspace[],
  selectedWsId: string,
  fallbackWorkspace: Workspace | null,
): Workspace | null {
  if (!workspaces.length) return null;
  return workspaces.find((w) => w.id === selectedWsId) ?? fallbackWorkspace ?? workspaces[0];
}

export function resolveWorkspaceDefaults(
  layers: readonly LayerConfig[],
  currentTaskTargetLayer: string,
): QuickLaunchWorkspaceDefaults {
  if (layers.length === 0) {
    return { startLayer: '', taskTargetLayer: '' };
  }
  const hub = layers.find((l) => isOrchestratorLayer(l));
  const startLayer = hub ? hub.id : layers[0].id;
  const taskTargetLayer =
    currentTaskTargetLayer && !layers.some((l) => l.id === currentTaskTargetLayer)
      ? ''
      : currentTaskTargetLayer;
  return { startLayer, taskTargetLayer };
}

export function filterVisibleTemplates(
  templates: readonly SavedTemplate[],
  tab: QuickLaunchTab,
): SavedTemplate[] {
  return templates
    .filter((tpl) => {
      const kind = (tpl.kind || '').toLowerCase();
      if (!kind) return true;
      if (tab === 'pipeline') {
        return kind === 'pipeline_preset' || kind === 'pipeline' || kind === 'prompt';
      }
      if (tab === 'prompt') {
        return kind === 'prompt' || kind === 'snippet';
      }
      return kind === 'prompt' || kind === 'snippet' || kind === 'task';
    })
    .sort((a, b) => {
      if (tab === 'pipeline') {
        const aScore = a.kind === 'pipeline_preset' ? 0 : 1;
        const bScore = b.kind === 'pipeline_preset' ? 0 : 1;
        return aScore - bScore;
      }
      return 0;
    })
    .slice(0, 8);
}

export function getCurrentTemplatePrompt(
  tab: QuickLaunchTab,
  state: QuickLaunchPromptState,
): string {
  switch (tab) {
    case 'pipeline':
      return state.ticket.trim();
    case 'prompt':
      return state.promptText.trim();
    case 'task':
      return state.taskDescription.trim() || state.taskTitle.trim();
  }
}

export function canSubmitQuickLaunch(
  tab: QuickLaunchTab,
  state: QuickLaunchSubmitState,
): boolean {
  if (!state.hasWorkspace || state.submitting) return false;
  switch (tab) {
    case 'pipeline':
      return state.ticket.trim().length > 0 && state.startLayer.trim().length > 0;
    case 'prompt':
      return state.promptText.trim().length > 0;
    case 'task':
      return state.taskTitle.trim().length > 0;
  }
}

export function getQuickLaunchSubmitLabel(tab: QuickLaunchTab): string {
  switch (tab) {
    case 'pipeline':
      return 'Pipeline starten';
    case 'prompt':
      return 'Agent starten';
    case 'task':
      return 'Task anlegen';
  }
}

export function getQuickLaunchSubmitIcon(tab: QuickLaunchTab): string {
  switch (tab) {
    case 'pipeline':
      return 'alt_route';
    case 'prompt':
      return 'play_arrow';
    case 'task':
      return 'add';
  }
}

export function computeTemplatePatch(
  tab: QuickLaunchTab,
  tpl: SavedTemplate,
  workspaceLayers: readonly LayerConfig[],
): QuickLaunchTemplatePatch {
  const text = (tpl.prompt || '').trim();
  const pipeCfg = tpl.pipelineConfig;
  const patch: QuickLaunchTemplatePatch = {};
  if (tab === 'pipeline') {
    if (text) patch.ticket = text;
    if (pipeCfg?.startLayer && workspaceLayers.some((l) => l.id === pipeCfg.startLayer)) {
      patch.startLayer = pipeCfg.startLayer;
    }
    if (pipeCfg?.autoPlan !== undefined) {
      patch.autoPlan = Boolean(pipeCfg.autoPlan);
    }
  } else if (tab === 'prompt') {
    if (text) patch.promptText = text;
  } else {
    patch.taskTitle = (tpl.title || '').trim();
    if (text) patch.taskDescription = text;
    if (pipeCfg?.startLayer && workspaceLayers.some((l) => l.id === pipeCfg.startLayer)) {
      patch.taskTargetLayer = pipeCfg.startLayer;
    }
  }
  return patch;
}

export function getTemplateKindForTab(tab: QuickLaunchTab): SavedTemplateKind {
  return tab === 'pipeline' ? 'pipeline_preset' : tab === 'prompt' ? 'prompt' : 'snippet';
}

export function buildSaveTemplatePayload(
  params: SaveTemplatePayloadParams,
): Partial<SavedTemplate> {
  const { tab, title, prompt, selectedWsId, taskTitle, startLayer, autoPlan } = params;
  return {
    kind: getTemplateKindForTab(tab),
    title,
    description: tab === 'task' ? taskTitle.trim() || undefined : undefined,
    prompt,
    workspaceId: selectedWsId.trim() || undefined,
    pipelineConfig:
      tab === 'pipeline'
        ? {
            startLayer: startLayer.trim() || undefined,
            autoPlan,
          }
        : undefined,
  };
}

export function upsertTemplateList(
  list: readonly SavedTemplate[],
  next: SavedTemplate,
): SavedTemplate[] {
  return [next, ...list.filter((item) => item.id !== next.id)];
}
