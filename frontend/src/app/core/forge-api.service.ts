import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import {
  DetectedForgeRepo,
  ForgeAIFixResponse,
  ForgeAIReviewResponse,
  ForgeCIJobLog,
  ForgeCIPipeline,
  ForgeCloneResult,
  ForgeConnectionTestResult,
  ForgeInstance,
  ForgeIssue,
  ForgePRComment,
  ForgePRFileDiff,
  ForgePRReviewEvent,
  ForgePRReviewResult,
  ForgePullRequest,
  ForgeRelease,
  ForgeRemoteRepo,
  ForgeReviewInlineComment,
} from './forge.models';

@Injectable({ providedIn: 'root' })
export class ForgeApiService {
  private readonly http = inject(HttpClient);

  private buildQuery(params: Record<string, string | number | undefined>): string {
    const q = new URLSearchParams();
    for (const [key, value] of Object.entries(params)) {
      if (value !== undefined && value !== '') {
        q.set(key, String(value));
      }
    }
    const serialized = q.toString();
    return serialized ? `?${serialized}` : '';
  }

  listInstances(): Promise<{ instances: ForgeInstance[] }> {
    return firstValueFrom(this.http.get<{ instances: ForgeInstance[] }>('/api/forges'));
  }

  addInstance(payload: Partial<ForgeInstance>): Promise<{ instance: ForgeInstance }> {
    return firstValueFrom(this.http.post<{ instance: ForgeInstance }>('/api/forges', payload));
  }

  updateInstance(forgeId: string, payload: Partial<ForgeInstance>): Promise<{ instance: ForgeInstance }> {
    return firstValueFrom(
      this.http.put<{ instance: ForgeInstance }>(`/api/forges/${encodeURIComponent(forgeId)}`, payload),
    );
  }

  deleteInstance(forgeId: string): Promise<{ deleted: boolean }> {
    return firstValueFrom(
      this.http.delete<{ deleted: boolean }>(`/api/forges/${encodeURIComponent(forgeId)}`),
    );
  }

  testInstance(forgeId: string): Promise<ForgeConnectionTestResult> {
    return firstValueFrom(
      this.http.post<ForgeConnectionTestResult>(`/api/forges/${encodeURIComponent(forgeId)}/test`, {}),
    );
  }

  listInstanceRepos(forgeId: string, search = '', limit = 30): Promise<{ repos: ForgeRemoteRepo[] }> {
    const q = this.buildQuery({ q: search, limit });
    return firstValueFrom(
      this.http.get<{ repos: ForgeRemoteRepo[] }>(`/api/forges/${encodeURIComponent(forgeId)}/repos${q}`),
    );
  }

  cloneRepo(
    forgeId: string,
    payload: {
      cloneUrl: string;
      targetDir: string;
      folderName?: string;
      addWorkspace?: boolean;
      workspaceName?: string;
      group?: string;
    },
  ): Promise<{ clone: ForgeCloneResult; workspace?: unknown }> {
    return firstValueFrom(
      this.http.post<{ clone: ForgeCloneResult; workspace?: unknown }>(
        `/api/forges/${encodeURIComponent(forgeId)}/clone`,
        payload,
      ),
    );
  }

  detectWorkspace(workspaceId: string): Promise<{ workspaceId: string; repos: DetectedForgeRepo[] }> {
    return firstValueFrom(
      this.http.get<{ workspaceId: string; repos: DetectedForgeRepo[] }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/detect`,
      ),
    );
  }

  listIssues(
    workspaceId: string,
    opts?: { layerId?: string; instanceId?: string; repo?: string; state?: string; limit?: number },
  ): Promise<{ repo: DetectedForgeRepo; issues: ForgeIssue[] }> {
    const q = this.buildQuery({
      layerId: opts?.layerId,
      instanceId: opts?.instanceId,
      repo: opts?.repo,
      state: opts?.state,
      limit: opts?.limit,
    });
    return firstValueFrom(
      this.http.get<{ repo: DetectedForgeRepo; issues: ForgeIssue[] }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/issues${q}`,
      ),
    );
  }

  createIssue(
    workspaceId: string,
    payload: {
      layerId?: string;
      instanceId?: string;
      repo?: string;
      title: string;
      body?: string;
      labels?: string[];
    },
  ): Promise<{ issue: ForgeIssue; repo: DetectedForgeRepo }> {
    return firstValueFrom(
      this.http.post<{ issue: ForgeIssue; repo: DetectedForgeRepo }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/issues`,
        payload,
      ),
    );
  }

  commentIssue(
    workspaceId: string,
    number: number,
    payload: { layerId?: string; instanceId?: string; repo?: string; body: string },
  ): Promise<{ ok: boolean }> {
    return firstValueFrom(
      this.http.post<{ ok: boolean }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/issues/${number}/comment`,
        payload,
      ),
    );
  }

  updateIssueState(
    workspaceId: string,
    number: number,
    payload: { layerId?: string; instanceId?: string; repo?: string; state: 'open' | 'closed' },
  ): Promise<{ issue: ForgeIssue; repo: DetectedForgeRepo }> {
    return firstValueFrom(
      this.http.post<{ issue: ForgeIssue; repo: DetectedForgeRepo }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/issues/${number}/state`,
        payload,
      ),
    );
  }

  listPRs(
    workspaceId: string,
    opts?: { layerId?: string; instanceId?: string; repo?: string; state?: string; limit?: number },
  ): Promise<{ repo: DetectedForgeRepo; prs: ForgePullRequest[] }> {
    const q = this.buildQuery({
      layerId: opts?.layerId,
      instanceId: opts?.instanceId,
      repo: opts?.repo,
      state: opts?.state,
      limit: opts?.limit,
    });
    return firstValueFrom(
      this.http.get<{ repo: DetectedForgeRepo; prs: ForgePullRequest[] }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/prs${q}`,
      ),
    );
  }

  createPR(
    workspaceId: string,
    payload: {
      layerId?: string;
      instanceId?: string;
      repo?: string;
      title: string;
      body?: string;
      sourceBranch: string;
      targetBranch?: string;
      draft?: boolean;
    },
  ): Promise<{ pr: ForgePullRequest; repo: DetectedForgeRepo }> {
    return firstValueFrom(
      this.http.post<{ pr: ForgePullRequest; repo: DetectedForgeRepo }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/prs`,
        payload,
      ),
    );
  }

  getPRDetail(
    workspaceId: string,
    number: number,
    opts?: { layerId?: string; instanceId?: string; repo?: string },
  ): Promise<{ pr: ForgePullRequest; repo: DetectedForgeRepo }> {
    const q = this.buildQuery({
      layerId: opts?.layerId,
      instanceId: opts?.instanceId,
      repo: opts?.repo,
    });
    return firstValueFrom(
      this.http.get<{ pr: ForgePullRequest; repo: DetectedForgeRepo }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/prs/${number}${q}`,
      ),
    );
  }

  getPRFiles(
    workspaceId: string,
    number: number,
    opts?: { layerId?: string; instanceId?: string; repo?: string },
  ): Promise<{ files: ForgePRFileDiff[]; repo: DetectedForgeRepo }> {
    const q = this.buildQuery({
      layerId: opts?.layerId,
      instanceId: opts?.instanceId,
      repo: opts?.repo,
    });
    return firstValueFrom(
      this.http.get<{ files: ForgePRFileDiff[]; repo: DetectedForgeRepo }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/prs/${number}/files${q}`,
      ),
    );
  }

  getPRComments(
    workspaceId: string,
    number: number,
    opts?: { layerId?: string; instanceId?: string; repo?: string },
  ): Promise<{ comments: ForgePRComment[]; repo: DetectedForgeRepo }> {
    const q = this.buildQuery({
      layerId: opts?.layerId,
      instanceId: opts?.instanceId,
      repo: opts?.repo,
    });
    return firstValueFrom(
      this.http.get<{ comments: ForgePRComment[]; repo: DetectedForgeRepo }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/prs/${number}/comments${q}`,
      ),
    );
  }

  submitPRReview(
    workspaceId: string,
    number: number,
    payload: {
      layerId?: string;
      instanceId?: string;
      repo?: string;
      event: ForgePRReviewEvent;
      body?: string;
      comments?: ForgeReviewInlineComment[];
    },
  ): Promise<{ review: ForgePRReviewResult; repo: DetectedForgeRepo }> {
    return firstValueFrom(
      this.http.post<{ review: ForgePRReviewResult; repo: DetectedForgeRepo }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/prs/${number}/review`,
        payload,
      ),
    );
  }

  aiReviewPR(
    workspaceId: string,
    prNumber: number,
    req?: {
      layerId?: string;
      launchAgent?: boolean;
      autoSubmitReview?: boolean;
      provider?: string;
      model?: string;
    },
  ): Promise<ForgeAIReviewResponse> {
    return firstValueFrom(
      this.http.post<ForgeAIReviewResponse>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/prs/${prNumber}/ai-review`,
        req ?? {},
      ),
    );
  }

  aiFixPR(
    workspaceId: string,
    prNumber: number,
    req?: {
      layerId?: string;
      instructions?: string;
      usePipeline?: boolean;
      provider?: string;
      model?: string;
    },
  ): Promise<ForgeAIFixResponse> {
    return firstValueFrom(
      this.http.post<ForgeAIFixResponse>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/prs/${prNumber}/ai-fix`,
        req ?? {},
      ),
    );
  }

  mergePR(
    workspaceId: string,
    number: number,
    payload: {
      layerId?: string;
      instanceId?: string;
      repo?: string;
      method?: string;
      commitMessage?: string;
      deleteBranch?: boolean;
    } = {},
  ): Promise<{ merged: boolean }> {
    return firstValueFrom(
      this.http.post<{ merged: boolean }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/prs/${number}/merge`,
        payload,
      ),
    );
  }

  commentPR(
    workspaceId: string,
    number: number,
    payload: { layerId?: string; instanceId?: string; repo?: string; body: string },
  ): Promise<{ ok: boolean }> {
    return firstValueFrom(
      this.http.post<{ ok: boolean }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/prs/${number}/comment`,
        payload,
      ),
    );
  }

  listPipelines(
    workspaceId: string,
    opts?: { layerId?: string; instanceId?: string; repo?: string; limit?: number },
  ): Promise<{ repo: DetectedForgeRepo; pipelines: ForgeCIPipeline[] }> {
    const q = this.buildQuery({
      layerId: opts?.layerId,
      instanceId: opts?.instanceId,
      repo: opts?.repo,
      limit: opts?.limit,
    });
    return firstValueFrom(
      this.http.get<{ repo: DetectedForgeRepo; pipelines: ForgeCIPipeline[] }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/pipelines${q}`,
      ),
    );
  }

  getPipelineLogs(
    workspaceId: string,
    pipelineId: string,
    opts?: { layerId?: string; instanceId?: string; repo?: string },
  ): Promise<{ repo: DetectedForgeRepo; pipelineId: string; log: string }> {
    const q = this.buildQuery({
      layerId: opts?.layerId,
      instanceId: opts?.instanceId,
      repo: opts?.repo,
    });
    return firstValueFrom(
      this.http.get<{ repo: DetectedForgeRepo; pipelineId: string; log: string }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/pipelines/${encodeURIComponent(pipelineId)}/logs${q}`,
      ),
    );
  }

  getJobLog(
    workspaceId: string,
    jobId: string,
    opts?: { layerId?: string; instanceId?: string; repo?: string },
  ): Promise<ForgeCIJobLog> {
    const q = this.buildQuery({
      layerId: opts?.layerId,
      instanceId: opts?.instanceId,
      repo: opts?.repo,
    });
    return firstValueFrom(
      this.http.get<ForgeCIJobLog>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/pipelines/jobs/${encodeURIComponent(jobId)}/log${q}`,
      ),
    );
  }

  retryPipeline(
    workspaceId: string,
    pipelineId: string,
    payload?: { layerId?: string; instanceId?: string; repo?: string },
  ): Promise<{ retried: boolean }> {
    return firstValueFrom(
      this.http.post<{ retried: boolean }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/pipelines/${encodeURIComponent(pipelineId)}/retry`,
        payload ?? {},
      ),
    );
  }

  cancelPipeline(
    workspaceId: string,
    pipelineId: string,
    payload?: { layerId?: string; instanceId?: string; repo?: string },
  ): Promise<{ canceled: boolean; pipelineId: string; repo: DetectedForgeRepo }> {
    return firstValueFrom(
      this.http.post<{ canceled: boolean; pipelineId: string; repo: DetectedForgeRepo }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/pipelines/${encodeURIComponent(pipelineId)}/cancel`,
        payload ?? {},
      ),
    );
  }

  debugPipeline(
    workspaceId: string,
    pipelineId: string,
    payload?: { layerId?: string; instanceId?: string; repo?: string },
  ): Promise<{ job: { id: string }; pipelineId: string; repo: DetectedForgeRepo }> {
    return firstValueFrom(
      this.http.post<{ job: { id: string }; pipelineId: string; repo: DetectedForgeRepo }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/pipelines/${encodeURIComponent(pipelineId)}/debug`,
        payload ?? {},
      ),
    );
  }

  listReleases(
    workspaceId: string,
    opts?: { layerId?: string; instanceId?: string; repo?: string; limit?: number },
  ): Promise<{ repo: DetectedForgeRepo; releases: ForgeRelease[] }> {
    const q = this.buildQuery({
      layerId: opts?.layerId,
      instanceId: opts?.instanceId,
      repo: opts?.repo,
      limit: opts?.limit,
    });
    return firstValueFrom(
      this.http.get<{ repo: DetectedForgeRepo; releases: ForgeRelease[] }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/releases${q}`,
      ),
    );
  }

  createRelease(
    workspaceId: string,
    payload: {
      layerId?: string;
      instanceId?: string;
      repo?: string;
      tagName: string;
      targetRef?: string;
      name: string;
      body?: string;
      draft?: boolean;
      prerelease?: boolean;
    },
  ): Promise<{ release: ForgeRelease; repo: DetectedForgeRepo }> {
    return firstValueFrom(
      this.http.post<{ release: ForgeRelease; repo: DetectedForgeRepo }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/releases`,
        payload,
      ),
    );
  }
}
