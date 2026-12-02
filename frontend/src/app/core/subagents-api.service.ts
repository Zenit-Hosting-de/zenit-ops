import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import {
  ContextOptions,
  DiffFinding,
  FileChange,
  WorkspaceRuntimeState,
} from './models';

export interface SubagentSpecConfig {
  id: string;
  name?: string;
  title?: string;
  description?: string;
  path?: string;
  category?: string;
  icon?: string;
  tags?: string[];
  tier?: string;
  access?: string;
  provider?: string;
  model?: string;
  effort?: string;
  rules?: string[];
  allowedMcpTools?: string[];
  maxTokens?: number;
  timeoutSec?: number;
  escalateOnRetry?: boolean;
  worktree?: boolean;
  defaultPrompt?: string;
  builtin?: boolean;
  body?: string;
  hasFrontmatter?: boolean;
}

export interface SubagentTemplate {
  id: string;
  title: string;
  description: string;
  category: string;
  icon: string;
  tags: string[];
  recommended?: boolean;
  spec: SubagentSpecConfig;
}

export interface SubagentCategoryMeta {
  id: string;
  label: string;
  icon?: string;
  description?: string;
}

export interface SubagentCatalogResponse {
  templates: SubagentTemplate[];
  categories: (string | SubagentCategoryMeta)[];
}

export interface SubagentAgentFile {
  name: string;
  path: string;
  content: string;
  spec?: SubagentSpecConfig;
}

export interface SubagentInstallPayload {
  templateIds?: string[];
  templateId?: string;
  overwrite?: boolean;
  layerId?: string;
}

export interface SubagentInstallResponse {
  installed: SubagentSpecConfig[];
  agents: SubagentAgentFile[];
}

export interface SubagentSaveSpecResponse {
  spec: SubagentSpecConfig;
  agents: SubagentAgentFile[];
}

export interface SubagentDeleteResponse {
  deleted: string;
  agents: SubagentAgentFile[];
}

export interface SubagentSpawnRequestPayload {
  subagent: string;
  prompt: string;
  layerId?: string;
  provider?: string;
  model?: string;
  effort?: string;
  access?: string;
  useWorktree?: boolean;
  keepWorktree?: boolean;
  timeoutSec?: number;
  parentRunId?: string;
  parentSpanId?: string;
  wait?: boolean;
  context?: ContextOptions;
}

export interface SubagentRunRecord {
  id: string;
  jobId: string;
  workspaceId: string;
  parentRunId?: string;
  parentSpanId?: string;
  spanId: string;
  subagentId: string;
  subagentTitle?: string;
  tier?: string;
  access?: string;
  layerId?: string;
  repoPath: string;
  workDir: string;
  worktreeRoot?: string;
  worktreeCleaned?: boolean;
  usingWorktree?: boolean;
  branch?: string;
  baseBranch?: string;
  provider: string;
  model?: string;
  effort?: string;
  prompt: string;
  status: 'QUEUED' | 'RUNNING' | 'COMPLETED' | 'CANCELED' | 'FAILED';
  output?: string;
  summary?: string;
  changedFiles?: string[];
  reviewSafe?: boolean;
  reviewFindings?: DiffFinding[];
  error?: string;
  createdAt: string;
  startedAt?: string;
  finishedAt?: string;
  runtimeSec: number;
}

export interface SubagentWorktreeDiff {
  runId: string;
  subagentId: string;
  workspaceId: string;
  layerId?: string;
  repoPath: string;
  workDir: string;
  branch: string;
  baseBranch?: string;
  commitCount: number;
  changedFiles: FileChange[];
  diffStat?: string;
  diff?: string;
  hasChanges: boolean;
  reviewSafe?: boolean;
  reviewFindings?: DiffFinding[];
}

export type SubagentMergeStrategy = 'no-ff' | 'merge' | 'squash' | 'ff-only' | 'cherry-pick';

export interface SubagentMergeResult {
  runId: string;
  subagentId: string;
  repoPath: string;
  sourceBranch: string;
  targetBranch: string;
  strategy: string;
  commitSha?: string;
  merged: boolean;
  autoCommit?: boolean;
  message?: string;
  output?: string;
}

export interface SubagentCleanupResult {
  cleaned: boolean;
  runId: string;
  run?: SubagentRunRecord;
}

export const SUBAGENT_CATEGORY_META: readonly SubagentCategoryMeta[] = [
  { id: 'security', label: 'Sicherheit', icon: 'shield', description: 'OWASP, AppSec, Secrets & Härtung' },
  { id: 'quality', label: 'Code-Qualität', icon: 'verified', description: 'Komplexität, Duplikate, Refactoring & Wartbarkeit' },
  { id: 'performance', label: 'Performance', icon: 'speed', description: 'Latenz, Memory, Concurrency & Bundle-Perf' },
  { id: 'ui', label: 'UI/UX', icon: 'palette', description: 'Design-System, Barrierefreiheit & Übersichtlichkeit' },
  { id: 'api', label: 'API & Contracts', icon: 'api', description: 'Frontend↔Backend Drift, DTOs & REST-Semantik' },
  { id: 'testing', label: 'Testing', icon: 'bug_report', description: 'Unit-, Race-, Integrations- & Browser-E2E-Tests' },
  { id: 'devops', label: 'DevOps & SRE', icon: 'cloud_done', description: 'Docker, Kubernetes, Env & CI/CD-Resilience' },
  { id: 'architecture', label: 'Architektur', icon: 'architecture', description: 'Systemdesign, Multi-Repo & ADRs' },
  { id: 'engineering', label: 'Engineering', icon: 'code', description: 'Backend- & Frontend-Implementierung' },
];

export function resolveSubagentCategoryMeta(raw: string | SubagentCategoryMeta): SubagentCategoryMeta {
  if (typeof raw !== 'string') {
    const fallback = SUBAGENT_CATEGORY_META.find((c) => c.id === raw.id);
    return {
      id: raw.id,
      label: raw.label || fallback?.label || raw.id,
      icon: raw.icon || fallback?.icon || 'category',
      description: raw.description || fallback?.description,
    };
  }
  const normalized = raw.trim().toLowerCase();
  const known = SUBAGENT_CATEGORY_META.find((c) => c.id === normalized);
  if (known) return known;
  return {
    id: normalized,
    label: normalized ? normalized.charAt(0).toUpperCase() + normalized.slice(1) : 'Sonstiges',
    icon: 'category',
  };
}

@Injectable({ providedIn: 'root' })
export class SubagentsApiService {
  private readonly http = inject(HttpClient);

  private buildLayerQuery(layerId?: string): string {
    const trimmed = (layerId ?? '').trim();
    if (!trimmed) return '';
    return `?layerId=${encodeURIComponent(trimmed)}`;
  }

  getCatalog(): Promise<SubagentCatalogResponse> {
    return firstValueFrom(this.http.get<SubagentCatalogResponse>('/api/subagents/catalog'));
  }

  listWorkspaceAgents(workspaceId: string, layerId?: string): Promise<{ agents: SubagentAgentFile[] }> {
    const q = this.buildLayerQuery(layerId);
    return firstValueFrom(
      this.http.get<{ agents: SubagentAgentFile[] }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/agents${q}`,
      ),
    );
  }

  installTemplates(
    workspaceId: string,
    payload: SubagentInstallPayload,
  ): Promise<SubagentInstallResponse> {
    return firstValueFrom(
      this.http.post<SubagentInstallResponse>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/agents/install`,
        payload,
      ),
    );
  }

  saveSubagentSpec(
    workspaceId: string,
    name: string,
    spec: SubagentSpecConfig & { layerId?: string },
  ): Promise<SubagentSaveSpecResponse> {
    return firstValueFrom(
      this.http.put<SubagentSaveSpecResponse>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/agents/${encodeURIComponent(name)}/spec`,
        spec,
      ),
    );
  }

  deleteSubagent(
    workspaceId: string,
    name: string,
    layerId?: string,
  ): Promise<SubagentDeleteResponse> {
    const q = this.buildLayerQuery(layerId);
    return firstValueFrom(
      this.http.delete<SubagentDeleteResponse>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/agents/${encodeURIComponent(name)}${q}`,
      ),
    );
  }

  spawnSubagent(
    workspaceId: string,
    req: SubagentSpawnRequestPayload,
  ): Promise<{ run: SubagentRunRecord; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ run: SubagentRunRecord; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/subagents/spawn`,
        req,
      ),
    );
  }

  listRuns(workspaceId: string): Promise<{ runs: SubagentRunRecord[]; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.get<{ runs: SubagentRunRecord[]; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/subagents/runs`,
      ),
    );
  }

  cancelRun(
    workspaceId: string,
    runId: string,
  ): Promise<{ run: SubagentRunRecord; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ run: SubagentRunRecord; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/subagents/runs/${encodeURIComponent(runId)}/cancel`,
        {},
      ),
    );
  }

  diffRunWorktree(workspaceId: string, runId: string): Promise<SubagentWorktreeDiff> {
    return firstValueFrom(
      this.http.get<SubagentWorktreeDiff>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/subagents/runs/${encodeURIComponent(runId)}/diff`,
      ),
    );
  }

  mergeRunWorktree(
    workspaceId: string,
    runId: string,
    strategy: SubagentMergeStrategy = 'no-ff',
  ): Promise<SubagentMergeResult> {
    return firstValueFrom(
      this.http.post<SubagentMergeResult>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/subagents/runs/${encodeURIComponent(runId)}/merge`,
        { strategy },
      ),
    );
  }

  cleanupRunWorktree(workspaceId: string, runId: string): Promise<SubagentCleanupResult> {
    return firstValueFrom(
      this.http.post<SubagentCleanupResult>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/subagents/runs/${encodeURIComponent(runId)}/cleanup`,
        {},
      ),
    );
  }
}
