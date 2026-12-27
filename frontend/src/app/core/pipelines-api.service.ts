import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import type { ContextOptions, HarnessResult, Job, WorkspaceRuntimeState } from './models';
import {
  BatchPRReviewResult,
  LayerConfig,
  LinkedPRsResult,
  OrchestratorPlan,
  PRReviewPolicy,
  PRReviewReport,
  PipelineArtifactsResponse,
  PipelineDeployResponse,
  PipelineLiveSnapshot,
  PipelineMergeResponse,
  PipelineReview,
  PipelineRun,
  WorkspaceOpenPR,
  WorkspacePRReviewConfigResponse,
} from './pipelines.models';

@Injectable({ providedIn: 'root' })
export class PipelinesApiService {
  private readonly http = inject(HttpClient);

  private workspaceBase(workspaceId: string): string {
    return `/api/workspaces/${encodeURIComponent(workspaceId)}`;
  }

  private pipelineBase(workspaceId: string, runId: string): string {
    return `${this.workspaceBase(workspaceId)}/pipeline/${encodeURIComponent(runId)}`;
  }

  getLayers(workspaceId: string): Promise<{ layers: LayerConfig[] }> {
    return firstValueFrom(
      this.http.get<{ layers: LayerConfig[] }>(`${this.workspaceBase(workspaceId)}/layers`),
    );
  }

  setLayers(workspaceId: string, layers: LayerConfig[]): Promise<{ layers: LayerConfig[] }> {
    return firstValueFrom(
      this.http.put<{ layers: LayerConfig[] }>(`${this.workspaceBase(workspaceId)}/layers`, { layers }),
    );
  }

  setupLayerHarness(workspaceId: string, layerId: string): Promise<HarnessResult> {
    return firstValueFrom(
      this.http.post<HarnessResult>(
        `${this.workspaceBase(workspaceId)}/layers/${encodeURIComponent(layerId)}/harness`,
        {},
      ),
    );
  }

  runLayerJob(
    workspaceId: string,
    layerId: string,
    payload: { provider?: string; model?: string; effort?: string; mode: string; prompt: string; context?: ContextOptions },
  ): Promise<{ job: Job; layer: LayerConfig; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ job: Job; layer: LayerConfig; runtime: WorkspaceRuntimeState }>(
        `${this.workspaceBase(workspaceId)}/layers/${encodeURIComponent(layerId)}/run`,
        payload,
      ),
    );
  }

  listPipelineRuns(workspaceId: string): Promise<{ runs: PipelineRun[] }> {
    return firstValueFrom(
      this.http.get<{ runs: PipelineRun[] }>(`${this.workspaceBase(workspaceId)}/pipeline/runs`),
    );
  }

  prePlanPipeline(workspaceId: string, ticket: string): Promise<{ plan: OrchestratorPlan }> {
    return firstValueFrom(
      this.http.post<{ plan: OrchestratorPlan }>(
        `${this.workspaceBase(workspaceId)}/pipeline/preplan`,
        { ticket },
      ),
    );
  }

  startPipeline(
    workspaceId: string,
    payload: {
      startLayer: string;
      ticket: string;
      autoRetry: boolean;
      useWorktrees?: boolean;
      autoPlan?: boolean;
      enableVerifier?: boolean;
      verifierAgent?: string;
      strictOutcome?: boolean;
      autoCreatePRs?: boolean;
      autoPRDraft?: boolean;
      autoMergeToDevelop?: boolean;
      autoMergeTargetBranch?: string;
      protectedBranches?: string[];
      maxVerifierFixLoops?: number;
      maxCostUsd?: number;
      timeoutSec?: number;
    },
  ): Promise<{ run: PipelineRun }> {
    return firstValueFrom(
      this.http.post<{ run: PipelineRun }>(`${this.workspaceBase(workspaceId)}/pipeline/start`, payload),
    );
  }

  approvePipeline(
    workspaceId: string,
    runId: string,
    approved: boolean,
    reason = '',
    layerId = '',
  ): Promise<{ run: PipelineRun }> {
    const body: { approved: boolean; reason: string; layerId?: string } = {
      approved,
      reason,
    };
    if (layerId.trim()) {
      body.layerId = layerId.trim();
    }
    return firstValueFrom(
      this.http.post<{ run: PipelineRun }>(`${this.pipelineBase(workspaceId, runId)}/approve`, body),
    );
  }

  respondPipeline(
    workspaceId: string,
    runId: string,
    layerId: string,
    answer: string,
  ): Promise<{ run: PipelineRun }> {
    return firstValueFrom(
      this.http.post<{ run: PipelineRun }>(`${this.pipelineBase(workspaceId, runId)}/respond`, {
        layerId,
        answer,
      }),
    );
  }

  retryPipeline(
    workspaceId: string,
    runId: string,
    layerId = '',
    note = '',
    opts?: {
      layerOnly?: boolean;
      allFailed?: boolean;
      provider?: string;
      model?: string;
      effort?: string;
    },
  ): Promise<{ run: PipelineRun }> {
    const body: {
      layerId: string;
      note?: string;
      layerOnly?: boolean;
      allFailed?: boolean;
      provider?: string;
      model?: string;
      effort?: string;
    } = { layerId };
    if (note.trim()) {
      body.note = note.trim();
    }
    if (opts?.layerOnly !== undefined) body.layerOnly = opts.layerOnly;
    if (opts?.allFailed !== undefined) body.allFailed = opts.allFailed;
    if (opts?.provider?.trim()) body.provider = opts.provider.trim();
    if (opts?.model?.trim()) body.model = opts.model.trim();
    if (opts?.effort?.trim()) body.effort = opts.effort.trim();
    return firstValueFrom(
      this.http.post<{ run: PipelineRun }>(`${this.pipelineBase(workspaceId, runId)}/retry`, body),
    );
  }

  retryPipelineHook(workspaceId: string, runId: string, layerId = ''): Promise<{ run: PipelineRun }> {
    return firstValueFrom(
      this.http.post<{ run: PipelineRun }>(`${this.pipelineBase(workspaceId, runId)}/retry-hook`, {
        layerId,
      }),
    );
  }

  skipPipelineHook(workspaceId: string, runId: string, layerId = ''): Promise<{ run: PipelineRun }> {
    return firstValueFrom(
      this.http.post<{ run: PipelineRun }>(`${this.pipelineBase(workspaceId, runId)}/skip-hook`, {
        layerId,
      }),
    );
  }

  clonePipeline(
    workspaceId: string,
    runId: string,
    overrides?: {
      ticket?: string;
      startLayer?: string;
      autoRetry?: boolean;
      useWorktrees?: boolean;
      autoPlan?: boolean;
      enableVerifier?: boolean;
      verifierAgent?: string;
      strictOutcome?: boolean;
      autoCreatePRs?: boolean;
      autoPRDraft?: boolean;
      autoMergeToDevelop?: boolean;
      autoMergeTargetBranch?: string;
      protectedBranches?: string[];
      maxVerifierFixLoops?: number;
      maxCostUsd?: number;
      timeoutSec?: number;
    },
  ): Promise<{ run: PipelineRun }> {
    return firstValueFrom(
      this.http.post<{ run: PipelineRun }>(
        `${this.pipelineBase(workspaceId, runId)}/clone`,
        overrides ?? {},
      ),
    );
  }

  deletePipelineRun(workspaceId: string, runId: string): Promise<{ deleted: string }> {
    return firstValueFrom(
      this.http.delete<{ deleted: string }>(this.pipelineBase(workspaceId, runId)),
    );
  }

  mergePipelineWorktrees(
    workspaceId: string,
    runId: string,
    strategy = 'merge',
    cleanupAfterMerge = false,
  ): Promise<PipelineMergeResponse> {
    return firstValueFrom(
      this.http.post<PipelineMergeResponse>(`${this.pipelineBase(workspaceId, runId)}/merge`, {
        strategy,
        cleanupAfterMerge,
      }),
    );
  }

  getPipelineArtifacts(workspaceId: string, runId: string): Promise<PipelineArtifactsResponse> {
    return firstValueFrom(
      this.http.get<PipelineArtifactsResponse>(`${this.pipelineBase(workspaceId, runId)}/artifacts`),
    );
  }

  getPipelineLive(workspaceId: string, runId: string): Promise<PipelineLiveSnapshot> {
    return firstValueFrom(
      this.http.get<PipelineLiveSnapshot>(`${this.pipelineBase(workspaceId, runId)}/live`),
    );
  }

  abortPipeline(workspaceId: string, runId: string): Promise<{ run: PipelineRun }> {
    return firstValueFrom(
      this.http.post<{ run: PipelineRun }>(`${this.pipelineBase(workspaceId, runId)}/abort`, {}),
    );
  }

  getPipelineReview(workspaceId: string, runId: string): Promise<PipelineReview> {
    return firstValueFrom(
      this.http.get<PipelineReview>(`${this.pipelineBase(workspaceId, runId)}/review`),
    );
  }

  createLinkedPRs(
    workspaceId: string,
    runId: string,
    payload: {
      titlePrefix?: string;
      draft?: boolean;
      layerIds?: string[];
      dryRun?: boolean;
      autoMergeWhenGreen?: boolean;
    } = {},
  ): Promise<LinkedPRsResult> {
    return firstValueFrom(
      this.http.post<LinkedPRsResult>(`${this.pipelineBase(workspaceId, runId)}/prs`, payload),
    );
  }

  deployPipelineRun(
    workspaceId: string,
    runId: string,
    opts: {
      layerIds?: string[];
      environment?: string;
      releaseTag?: string;
      dryRun?: boolean;
      skipWaitForMerge?: boolean;
      async?: boolean;
    } = {},
  ): Promise<PipelineDeployResponse> {
    return firstValueFrom(
      this.http.post<PipelineDeployResponse>(`${this.pipelineBase(workspaceId, runId)}/deploy`, opts),
    );
  }

  cleanupPipelineWorktrees(workspaceId: string, runId: string): Promise<{ removed: number }> {
    return firstValueFrom(
      this.http.post<{ removed: number }>(`${this.pipelineBase(workspaceId, runId)}/cleanup`, {}),
    );
  }

  getGlobalPRReviewConfig(): Promise<{ global: PRReviewPolicy; effective: PRReviewPolicy }> {
    return firstValueFrom(
      this.http.get<{ global: PRReviewPolicy; effective: PRReviewPolicy }>('/api/settings/pr-review'),
    );
  }

  updateGlobalPRReviewConfig(policy: PRReviewPolicy): Promise<{ global: PRReviewPolicy; effective: PRReviewPolicy }> {
    return firstValueFrom(
      this.http.put<{ global: PRReviewPolicy; effective: PRReviewPolicy }>('/api/settings/pr-review', policy),
    );
  }

  getWorkspacePRReviewConfig(wsId: string): Promise<WorkspacePRReviewConfigResponse> {
    return firstValueFrom(
      this.http.get<WorkspacePRReviewConfigResponse>(
        `${this.workspaceBase(wsId)}/pr-review/config`,
      ),
    );
  }

  updateWorkspacePRReviewConfig(
    wsId: string,
    body: { clearOverride?: boolean; policy?: PRReviewPolicy },
  ): Promise<WorkspacePRReviewConfigResponse> {
    return firstValueFrom(
      this.http.put<WorkspacePRReviewConfigResponse>(
        `${this.workspaceBase(wsId)}/pr-review/config`,
        body,
      ),
    );
  }

  listWorkspaceOpenPRs(wsId: string): Promise<{ prs: WorkspaceOpenPR[]; effective: PRReviewPolicy }> {
    return firstValueFrom(
      this.http.get<{ prs: WorkspaceOpenPR[]; effective: PRReviewPolicy }>(
        `${this.workspaceBase(wsId)}/pr-review/open`,
      ),
    );
  }

  listWorkspacePRReviews(wsId: string): Promise<{ reviews: PRReviewReport[] }> {
    return firstValueFrom(
      this.http.get<{ reviews: PRReviewReport[] }>(
        `${this.workspaceBase(wsId)}/pr-review/history`,
      ),
    );
  }

  runWorkspacePRReview(
    wsId: string,
    body: {
      layerId?: string;
      repoPath?: string;
      instanceId?: string;
      repoFullPath?: string;
      prNumber: number;
      source?: string;
      provider?: string;
      model?: string;
      effort?: string;
      postComment?: boolean;
      autoApprove?: boolean;
    },
  ): Promise<{ review: PRReviewReport }> {
    return firstValueFrom(
      this.http.post<{ review: PRReviewReport }>(
        `${this.workspaceBase(wsId)}/pr-review/run`,
        body,
      ),
    );
  }

  runWorkspaceBatchPRReview(
    wsId: string,
    body: { onlyExternal?: boolean; onlyUnreviewed?: boolean; layerId?: string; maxCount?: number },
  ): Promise<BatchPRReviewResult> {
    return firstValueFrom(
      this.http.post<BatchPRReviewResult>(
        `${this.workspaceBase(wsId)}/pr-review/run-all`,
        body,
      ),
    );
  }
}
