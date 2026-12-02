import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import { GitSyncResult } from './forge-sync.models';
import { DiffReviewReport } from './models';
import {
  AdvancedCloneRequest,
  BlameResponse,
  CloneAdvancedResponse,
  CommitAndPushResponse,
  CommitDetail,
  CommitLogEntry,
  ConflictDetail,
  DeleteBranchResponse,
  FileAtCommitResponse,
  GitActionResult,
  GitCommitRequest,
  GitPatchOpResult,
  InitRepoRequest,
  InitRepoResult,
  LocalBranchInfo,
  RemoteEntry,
  SaveConflictResult,
  StashEntry,
  SubmoduleEntry,
  WorkingTreeStatus,
} from './git-client.models';

@Injectable({ providedIn: 'root' })
export class GitClientApiService {
  private readonly http = inject(HttpClient);

  private clientBase(workspaceId: string): string {
    return `/api/workspaces/${encodeURIComponent(workspaceId)}/git/client`;
  }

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

  cloneRepo(req: AdvancedCloneRequest): Promise<CloneAdvancedResponse> {
    return firstValueFrom(this.http.post<CloneAdvancedResponse>('/api/git/clone', req));
  }

  initRepo(req: InitRepoRequest): Promise<InitRepoResult> {
    return firstValueFrom(this.http.post<InitRepoResult>('/api/git/init', req));
  }

  getStatus(workspaceId: string, layerId?: string): Promise<WorkingTreeStatus> {
    const q = this.buildQuery({ layerId });
    return firstValueFrom(
      this.http.get<WorkingTreeStatus>(`${this.clientBase(workspaceId)}/status${q}`),
    );
  }

  getFileDiff(
    workspaceId: string,
    path: string,
    staged: boolean,
    layerId?: string,
  ): Promise<{ path: string; staged: boolean; diff: string }> {
    const q = this.buildQuery({ path, staged, layerId });
    return firstValueFrom(
      this.http.get<{ path: string; staged: boolean; diff: string }>(
        `${this.clientBase(workspaceId)}/diff${q}`,
      ),
    );
  }

  stage(
    workspaceId: string,
    req: { layerId?: string; paths?: string[]; all?: boolean },
  ): Promise<GitActionResult> {
    return firstValueFrom(
      this.http.post<GitActionResult>(`${this.clientBase(workspaceId)}/stage`, req),
    );
  }

  unstage(
    workspaceId: string,
    req: { layerId?: string; paths?: string[]; all?: boolean },
  ): Promise<GitActionResult> {
    return firstValueFrom(
      this.http.post<GitActionResult>(`${this.clientBase(workspaceId)}/unstage`, req),
    );
  }

  discard(
    workspaceId: string,
    req: { layerId?: string; paths?: string[]; includeUntracked?: boolean },
  ): Promise<GitActionResult> {
    return firstValueFrom(
      this.http.post<GitActionResult>(`${this.clientBase(workspaceId)}/discard`, req),
    );
  }

  stagePatch(
    workspaceId: string,
    req: { layerId?: string; patch: string },
  ): Promise<GitPatchOpResult> {
    return firstValueFrom(
      this.http.post<GitPatchOpResult>(`${this.clientBase(workspaceId)}/stage-patch`, req),
    );
  }

  unstagePatch(
    workspaceId: string,
    req: { layerId?: string; patch: string },
  ): Promise<GitPatchOpResult> {
    return firstValueFrom(
      this.http.post<GitPatchOpResult>(`${this.clientBase(workspaceId)}/unstage-patch`, req),
    );
  }

  discardPatch(
    workspaceId: string,
    req: { layerId?: string; patch: string },
  ): Promise<GitPatchOpResult> {
    return firstValueFrom(
      this.http.post<GitPatchOpResult>(`${this.clientBase(workspaceId)}/discard-patch`, req),
    );
  }

  commit(
    workspaceId: string,
    req: GitCommitRequest & {
      layerId?: string;
      push?: boolean;
      instanceId?: string;
      useTokenHttps?: boolean;
    },
  ): Promise<CommitAndPushResponse> {
    return firstValueFrom(
      this.http.post<CommitAndPushResponse>(`${this.clientBase(workspaceId)}/commit`, req),
    );
  }

  resolveConflict(
    workspaceId: string,
    req: { layerId?: string; path: string; strategy: 'ours' | 'theirs' | 'mark_resolved' },
  ): Promise<GitActionResult> {
    return firstValueFrom(
      this.http.post<GitActionResult>(`${this.clientBase(workspaceId)}/conflict/resolve`, req),
    );
  }

  getConflictDetail(workspaceId: string, path: string, layerId?: string): Promise<ConflictDetail> {
    const q = this.buildQuery({ path, layerId });
    return firstValueFrom(
      this.http.get<ConflictDetail>(`${this.clientBase(workspaceId)}/conflict/detail${q}`),
    );
  }

  saveConflict(
    workspaceId: string,
    req: { layerId?: string; path: string; content: string; stage?: boolean },
  ): Promise<SaveConflictResult> {
    return firstValueFrom(
      this.http.post<SaveConflictResult>(`${this.clientBase(workspaceId)}/conflict/save`, req),
    );
  }

  getLog(
    workspaceId: string,
    opts?: {
      layerId?: string;
      q?: string;
      branch?: string;
      author?: string;
      file?: string;
      limit?: number;
      skip?: number;
    },
  ): Promise<{ commits: CommitLogEntry[] }> {
    const q = this.buildQuery({
      layerId: opts?.layerId,
      q: opts?.q,
      branch: opts?.branch,
      author: opts?.author,
      file: opts?.file,
      limit: opts?.limit,
      skip: opts?.skip,
    });
    return firstValueFrom(
      this.http.get<{ commits: CommitLogEntry[] }>(`${this.clientBase(workspaceId)}/log${q}`),
    );
  }

  getCommitDetail(workspaceId: string, sha: string, layerId?: string): Promise<CommitDetail> {
    const q = this.buildQuery({ layerId });
    return firstValueFrom(
      this.http.get<CommitDetail>(
        `${this.clientBase(workspaceId)}/commits/${encodeURIComponent(sha)}${q}`,
      ),
    );
  }

  blameFile(
    workspaceId: string,
    path: string,
    opts?: { layerId?: string; maxLines?: number },
  ): Promise<BlameResponse> {
    const q = this.buildQuery({
      path,
      layerId: opts?.layerId,
      maxLines: opts?.maxLines,
    });
    return firstValueFrom(
      this.http.get<BlameResponse>(`${this.clientBase(workspaceId)}/blame${q}`),
    );
  }

  fileAtCommit(
    workspaceId: string,
    sha: string,
    path: string,
    layerId?: string,
  ): Promise<FileAtCommitResponse> {
    const q = this.buildQuery({ sha, path, layerId });
    return firstValueFrom(
      this.http.get<FileAtCommitResponse>(`${this.clientBase(workspaceId)}/file-at-commit${q}`),
    );
  }

  scanDiffReview(
    workspaceId: string,
    opts?: { layerId?: string; scope?: string },
  ): Promise<DiffReviewReport> {
    const q = this.buildQuery({
      layerId: opts?.layerId,
      scope: opts?.scope,
    });
    return firstValueFrom(
      this.http.get<DiffReviewReport>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/review/diff${q}`,
      ),
    );
  }

  cherryPick(workspaceId: string, req: { layerId?: string; sha: string }): Promise<GitActionResult> {
    return firstValueFrom(
      this.http.post<GitActionResult>(`${this.clientBase(workspaceId)}/cherry-pick`, req),
    );
  }

  revertCommit(
    workspaceId: string,
    req: { layerId?: string; sha: string },
  ): Promise<GitActionResult> {
    return firstValueFrom(
      this.http.post<GitActionResult>(`${this.clientBase(workspaceId)}/revert`, req),
    );
  }

  resetTo(
    workspaceId: string,
    req: { layerId?: string; target: string; mode: 'soft' | 'mixed' | 'hard' },
  ): Promise<GitActionResult> {
    return firstValueFrom(
      this.http.post<GitActionResult>(`${this.clientBase(workspaceId)}/reset`, req),
    );
  }

  listBranches(workspaceId: string, layerId?: string): Promise<{ branches: LocalBranchInfo[] }> {
    const q = this.buildQuery({ layerId });
    return firstValueFrom(
      this.http.get<{ branches: LocalBranchInfo[] }>(`${this.clientBase(workspaceId)}/branches${q}`),
    );
  }

  deleteBranch(
    workspaceId: string,
    req: {
      layerId?: string;
      branch: string;
      force?: boolean;
      deleteRemote?: boolean;
      remote?: string;
      instanceId?: string;
      useTokenHttps?: boolean;
    },
  ): Promise<DeleteBranchResponse> {
    return firstValueFrom(
      this.http.post<DeleteBranchResponse>(`${this.clientBase(workspaceId)}/branches/delete`, req),
    );
  }

  renameBranch(
    workspaceId: string,
    req: { layerId?: string; oldName: string; newName: string },
  ): Promise<GitActionResult> {
    return firstValueFrom(
      this.http.post<GitActionResult>(`${this.clientBase(workspaceId)}/branches/rename`, req),
    );
  }

  mergeBranch(
    workspaceId: string,
    req: { layerId?: string; branch: string; noFf?: boolean; squash?: boolean },
  ): Promise<GitActionResult> {
    return firstValueFrom(
      this.http.post<GitActionResult>(`${this.clientBase(workspaceId)}/merge`, req),
    );
  }

  rebaseBranch(
    workspaceId: string,
    req: { layerId?: string; onto: string },
  ): Promise<GitActionResult> {
    return firstValueFrom(
      this.http.post<GitActionResult>(`${this.clientBase(workspaceId)}/rebase`, req),
    );
  }

  controlOp(
    workspaceId: string,
    req: { layerId?: string; op: string; action: 'continue' | 'abort' | 'skip' },
  ): Promise<GitActionResult> {
    return firstValueFrom(
      this.http.post<GitActionResult>(`${this.clientBase(workspaceId)}/op`, req),
    );
  }

  listStashes(workspaceId: string, layerId?: string): Promise<{ stashes: StashEntry[] }> {
    const q = this.buildQuery({ layerId });
    return firstValueFrom(
      this.http.get<{ stashes: StashEntry[] }>(`${this.clientBase(workspaceId)}/stashes${q}`),
    );
  }

  createStash(
    workspaceId: string,
    req: { layerId?: string; message?: string; includeUntracked?: boolean; keepIndex?: boolean },
  ): Promise<GitActionResult> {
    return firstValueFrom(
      this.http.post<GitActionResult>(`${this.clientBase(workspaceId)}/stashes`, req),
    );
  }

  getStashDiff(
    workspaceId: string,
    ref: string,
    layerId?: string,
  ): Promise<{ ref: string; diff: string }> {
    const q = this.buildQuery({ ref, layerId });
    return firstValueFrom(
      this.http.get<{ ref: string; diff: string }>(`${this.clientBase(workspaceId)}/stashes/diff${q}`),
    );
  }

  stashAction(
    workspaceId: string,
    req: { layerId?: string; ref: string; action: 'apply' | 'pop' | 'drop' },
  ): Promise<GitActionResult> {
    return firstValueFrom(
      this.http.post<GitActionResult>(`${this.clientBase(workspaceId)}/stashes/action`, req),
    );
  }

  listRemotes(workspaceId: string, layerId?: string): Promise<{ remotes: RemoteEntry[] }> {
    const q = this.buildQuery({ layerId });
    return firstValueFrom(
      this.http.get<{ remotes: RemoteEntry[] }>(`${this.clientBase(workspaceId)}/remotes${q}`),
    );
  }

  saveRemote(
    workspaceId: string,
    req: { layerId?: string; name: string; url: string; update?: boolean },
  ): Promise<GitActionResult> {
    return firstValueFrom(
      this.http.post<GitActionResult>(`${this.clientBase(workspaceId)}/remotes`, req),
    );
  }

  deleteRemote(workspaceId: string, name: string, layerId?: string): Promise<GitActionResult> {
    const q = this.buildQuery({ layerId });
    return firstValueFrom(
      this.http.delete<GitActionResult>(
        `${this.clientBase(workspaceId)}/remotes/${encodeURIComponent(name)}${q}`,
      ),
    );
  }

  listSubmodules(workspaceId: string, layerId?: string): Promise<{ submodules: SubmoduleEntry[] }> {
    const q = this.buildQuery({ layerId });
    return firstValueFrom(
      this.http.get<{ submodules: SubmoduleEntry[] }>(
        `${this.clientBase(workspaceId)}/submodules${q}`,
      ),
    );
  }

  updateSubmodules(workspaceId: string, layerId?: string): Promise<GitActionResult> {
    const q = this.buildQuery({ layerId });
    return firstValueFrom(
      this.http.post<GitActionResult>(
        `${this.clientBase(workspaceId)}/submodules/update${q}`,
        layerId ? { layerId } : {},
      ),
    );
  }

  deleteTag(
    workspaceId: string,
    req: {
      layerId?: string;
      tagName: string;
      deleteRemote?: boolean;
      remote?: string;
      instanceId?: string;
      useTokenHttps?: boolean;
    },
  ): Promise<{ local: GitActionResult; remote?: GitSyncResult }> {
    return firstValueFrom(
      this.http.post<{ local: GitActionResult; remote?: GitSyncResult }>(
        `${this.clientBase(workspaceId)}/tags/delete`,
        req,
      ),
    );
  }
}
