import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import {
  AIReleasePlanRequest,
  AIReleasePlanResult,
  ChangelogRequest,
  ChangelogResult,
  CreateTagRequest,
  ForgeBranchesResponse,
  GitFetchRequest,
  GitPullRequest,
  GitPushRequest,
  GitSyncResult,
  GitSyncStatus,
  PublishReleaseRequest,
  PublishReleaseResult,
  ReleasePreflightRequest,
  ReleasePreflightResult,
  SwitchBranchRequest,
  TagResult,
  UnifiedReleasePlan,
} from './forge-sync.models';

@Injectable({ providedIn: 'root' })
export class ForgeSyncApiService {
  private readonly http = inject(HttpClient);

  private buildQuery(params: Record<string, string | number | boolean | undefined>): string {
    const q = new URLSearchParams();
    for (const [key, value] of Object.entries(params)) {
      if (value !== undefined && value !== '') {
        q.set(key, String(value));
      }
    }
    const serialized = q.toString();
    return serialized ? `?${serialized}` : '';
  }

  getSyncStatus(
    workspaceId: string,
    opts?: { layerId?: string; instanceId?: string },
  ): Promise<GitSyncStatus> {
    const q = this.buildQuery({
      layerId: opts?.layerId,
      instanceId: opts?.instanceId,
    });
    return firstValueFrom(
      this.http.get<GitSyncStatus>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/sync/status${q}`,
      ),
    );
  }

  fetch(
    workspaceId: string,
    req?: GitFetchRequest & { layerId?: string },
  ): Promise<GitSyncResult> {
    return firstValueFrom(
      this.http.post<GitSyncResult>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/sync/fetch`,
        req ?? {},
      ),
    );
  }

  pull(
    workspaceId: string,
    req?: GitPullRequest & { layerId?: string },
  ): Promise<GitSyncResult> {
    return firstValueFrom(
      this.http.post<GitSyncResult>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/sync/pull`,
        req ?? {},
      ),
    );
  }

  push(
    workspaceId: string,
    req?: GitPushRequest & { layerId?: string },
  ): Promise<GitSyncResult> {
    return firstValueFrom(
      this.http.post<GitSyncResult>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/sync/push`,
        req ?? {},
      ),
    );
  }

  listBranches(
    workspaceId: string,
    opts?: { layerId?: string; instanceId?: string; limit?: number },
  ): Promise<ForgeBranchesResponse> {
    const q = this.buildQuery({
      layerId: opts?.layerId,
      instanceId: opts?.instanceId,
      limit: opts?.limit,
    });
    return firstValueFrom(
      this.http.get<ForgeBranchesResponse>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/branches${q}`,
      ),
    );
  }

  switchBranch(
    workspaceId: string,
    req: SwitchBranchRequest & { layerId?: string },
  ): Promise<GitSyncResult> {
    return firstValueFrom(
      this.http.post<GitSyncResult>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/branches/switch`,
        req,
      ),
    );
  }

  createTag(
    workspaceId: string,
    req: CreateTagRequest & { layerId?: string },
  ): Promise<TagResult> {
    return firstValueFrom(
      this.http.post<TagResult>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/tags`,
        req,
      ),
    );
  }

  generateChangelog(
    workspaceId: string,
    req?: ChangelogRequest & { layerId?: string },
  ): Promise<ChangelogResult> {
    return firstValueFrom(
      this.http.post<ChangelogResult>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/releases/changelog`,
        req ?? {},
      ),
    );
  }

  getUnifiedReleasePlan(
    workspaceId: string,
    opts?: { layerId?: string; instanceId?: string; fetchTags?: boolean; bump?: string },
  ): Promise<UnifiedReleasePlan> {
    const q = this.buildQuery({
      layerId: opts?.layerId,
      instanceId: opts?.instanceId,
      fetchTags: opts?.fetchTags,
      bump: opts?.bump,
    });
    const url = `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/releases/plan${q}`;
    return firstValueFrom(
      opts?.fetchTags ? this.http.post<UnifiedReleasePlan>(url, {}) : this.http.get<UnifiedReleasePlan>(url),
    );
  }

  publishRelease(
    workspaceId: string,
    req: PublishReleaseRequest & { layerId?: string },
  ): Promise<PublishReleaseResult> {
    return firstValueFrom(
      this.http.post<PublishReleaseResult>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/releases/publish`,
        req,
      ),
    );
  }

  runReleasePreflight(
    workspaceId: string,
    req?: ReleasePreflightRequest,
  ): Promise<ReleasePreflightResult> {
    return firstValueFrom(
      this.http.post<ReleasePreflightResult>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/releases/preflight`,
        req ?? {},
      ),
    );
  }

  launchAIReleasePlan(
    workspaceId: string,
    req?: AIReleasePlanRequest,
  ): Promise<AIReleasePlanResult> {
    return firstValueFrom(
      this.http.post<AIReleasePlanResult>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/forge/releases/ai-plan`,
        req ?? {},
      ),
    );
  }
}
