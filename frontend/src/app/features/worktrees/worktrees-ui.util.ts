import { HttpErrorResponse } from '@angular/common/http';
import type {
  Job,
  LayerConfig,
  ModelOption,
  ProviderStatus,
  WorktreeCreateRequest,
  WorktreeDiffSummary,
  WorktreeInfo,
  WorktreeMergeResult,
} from '../../core/models';

export type WorktreeMergeStrategy = 'no-ff' | 'squash' | 'ff-only';

export type WorktreeAlertStatus = 'danger' | 'success' | 'warning';

export interface WorktreeDiffExtended extends WorktreeDiffSummary {
  baseBranch?: string;
  commitCount?: number;
}

export interface WorktreeMergeResultExtended extends WorktreeMergeResult {
  strategy?: string;
  worktreeDeleted?: boolean;
  branchDeleted?: boolean;
  isConflict?: boolean;
  errorDetail?: string;
}

export interface WorktreeMergeFormState {
  strategy: WorktreeMergeStrategy;
  deleteAfterMerge: boolean;
  deleteBranch: boolean;
}

export interface WorktreePRResponse {
  pr?: {
    id?: string | number;
    number?: number;
    title?: string;
    url?: string;
    draft?: boolean;
    state?: string;
  };
  url?: string;
}

export interface CreatedWorktreePR {
  worktreePath: string;
  branch: string;
  title: string;
  url: string;
  draft: boolean;
}

export interface LaunchedWorktreeJob {
  job: Job;
  worktreePath: string;
  branch: string;
}

export interface WorktreeAgentFormState {
  prompt: string;
  provider: string;
  model: string;
  effort: string;
}

export interface WorktreePrFormState {
  title: string;
  body: string;
  draft: boolean;
}

export interface WorktreeCreateFormState {
  name: string;
  branch: string;
  baseRef: string;
  existing: boolean;
}

export interface WorktreeSelectOption<T extends string = string> {
  value: T;
  label: string;
}

export const MERGE_STRATEGY_OPTIONS: readonly WorktreeSelectOption<WorktreeMergeStrategy>[] = [
  { value: 'no-ff', label: 'Merge-Commit (--no-ff)' },
  { value: 'squash', label: 'Squash (--squash)' },
  { value: 'ff-only', label: 'Fast-Forward (--ff-only)' },
];

export const AGENT_EFFORT_OPTIONS: readonly WorktreeSelectOption[] = [
  { value: '', label: 'Standard' },
  { value: 'low', label: 'Low (schnell)' },
  { value: 'medium', label: 'Medium' },
  { value: 'high', label: 'High (gründlich)' },
];

const NUMBER_FORMATTER = new Intl.NumberFormat('de-DE');

export function createDefaultMergeConfig(): WorktreeMergeFormState {
  return {
    strategy: 'no-ff',
    deleteAfterMerge: false,
    deleteBranch: false,
  };
}

export function getMergeConfigForPath(
  map: Record<string, WorktreeMergeFormState>,
  path: string,
): WorktreeMergeFormState {
  return map[path] ?? createDefaultMergeConfig();
}

export function isWorktreeMergeStrategy(value: string): value is WorktreeMergeStrategy {
  return value === 'no-ff' || value === 'squash' || value === 'ff-only';
}

export function isWorktreeDirty(
  worktree: Pick<WorktreeInfo, 'dirtyCount' | 'untracked'>,
): boolean {
  return worktree.dirtyCount > 0 || worktree.untracked > 0;
}

export function slugifyWorktreeName(raw: string): string {
  return raw
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9/_-]+/g, '-')
    .replace(/^-+|-+$/g, '');
}

export function defaultBranchPlaceholder(name: string): string {
  const slug = slugifyWorktreeName(name);
  return slug ? `agent/${slug}` : 'agent/feature-auth';
}

export function effectiveBranchPreview(name: string, branch: string): string {
  const custom = branch.trim();
  if (custom) return custom;
  const slug = slugifyWorktreeName(name);
  return slug ? `agent/${slug}` : '';
}

export function selectedLayerLabel(
  layers: readonly LayerConfig[],
  layerId: string,
): string {
  if (!layerId) return 'Workspace-Root';
  const layer = layers.find((item) => item.id === layerId);
  return layer ? `Layer: ${layer.name}` : layerId;
}

export function activeAgentModelsForProvider(
  providers: readonly ProviderStatus[],
  selectedProvider: string,
  defaultProvider?: string,
  activeProvider?: string,
): ModelOption[] {
  const target = selectedProvider || defaultProvider || activeProvider;
  const match = providers.find((provider) => provider.id === target);
  return match?.models ?? [];
}

export function shortSha(sha?: string): string {
  if (!sha) return '—';
  return sha.length > 7 ? sha.slice(0, 7) : sha;
}

export function formatWorktreeNumber(value: number): string {
  return NUMBER_FORMATTER.format(Number.isFinite(value) ? value : 0);
}

export function formatWorktreeTimestamp(iso?: string): string {
  if (!iso) return '—';
  const dt = new Date(iso);
  if (Number.isNaN(dt.getTime())) return iso;
  return dt.toLocaleString('de-DE', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

export function buildWorktreeDiffQuery(path: string, layerId?: string): string {
  const params = new URLSearchParams({ path });
  const normalizedLayerId = layerId?.trim() ?? '';
  if (normalizedLayerId) {
    params.set('layerId', normalizedLayerId);
  }
  return params.toString();
}

export function buildWorktreeCreatePayload(
  form: WorktreeCreateFormState,
  layerId?: string,
): WorktreeCreateRequest {
  const name = form.name.trim();
  const branch = form.branch.trim();
  const baseRef = form.baseRef.trim();
  return {
    name,
    branch: branch || undefined,
    baseRef: form.existing ? undefined : baseRef || 'HEAD',
    existing: form.existing,
    layerId: layerId || undefined,
  };
}

export function extractWorktreeMergeConflict(
  err: unknown,
  fallbackBranch: string,
  strategy: WorktreeMergeStrategy,
): WorktreeMergeResultExtended | null {
  if (!(err instanceof HttpErrorResponse)) return null;
  const body: unknown = err.error;
  const isRecord = typeof body === 'object' && body !== null;
  const record = isRecord ? (body as Record<string, unknown>) : null;
  const resultObj =
    record && typeof record['result'] === 'object' && record['result'] !== null
      ? (record['result'] as Partial<WorktreeMergeResultExtended>)
      : null;
  const rawErr =
    record && typeof record['error'] === 'string'
      ? record['error'].trim()
      : typeof body === 'string'
        ? body.trim()
        : '';
  const isConflict =
    err.status === 409 ||
    rawErr.toLowerCase().includes('konflikt') ||
    rawErr.toLowerCase().includes('conflict');

  if (!isConflict && !resultObj) return null;

  return {
    merged: false,
    sourceBranch: resultObj?.sourceBranch || fallbackBranch,
    targetBranch: resultObj?.targetBranch || 'main',
    strategy: resultObj?.strategy || strategy,
    commitSha: resultObj?.commitSha,
    output: resultObj?.output || '',
    message: resultObj?.message || rawErr || 'Merge-Konflikt erkannt.',
    isConflict,
    errorDetail: rawErr || resultObj?.message || undefined,
  };
}

export function extractCreatedWorktreePr(
  res: WorktreePRResponse,
  worktree: Pick<WorktreeInfo, 'path' | 'branch'>,
  fallbackTitle: string,
  fallbackDraft: boolean,
): CreatedWorktreePR {
  return {
    worktreePath: worktree.path,
    branch: worktree.branch || worktree.path,
    title: (res.pr?.title || fallbackTitle).trim(),
    url: (res.url || res.pr?.url || '').trim(),
    draft: res.pr?.draft ?? fallbackDraft,
  };
}

export function mergeAlertStatus(result: WorktreeMergeResultExtended): WorktreeAlertStatus {
  if (result.isConflict) return 'danger';
  return result.merged ? 'success' : 'warning';
}

export function mergeAlertIcon(result: WorktreeMergeResultExtended): string {
  if (result.isConflict) return 'error';
  return result.merged ? 'merge' : 'warning';
}

export function mergeAlertTitle(result: WorktreeMergeResultExtended): string {
  if (result.isConflict) {
    return 'Merge-Konflikt (HTTP 409) — Konflikt manuell lösen';
  }
  return result.message || (result.merged ? 'Merge erfolgreich' : 'Merge-Hinweis');
}

export function copyableDiffText(diff: Pick<WorktreeDiffExtended, 'diff' | 'stat'>): string {
  return diff.diff || diff.stat || '';
}

export function removeRecordKey<T>(
  map: Record<string, T>,
  key: string,
): Record<string, T> {
  if (!(key in map)) return map;
  const next = { ...map };
  delete next[key];
  return next;
}
