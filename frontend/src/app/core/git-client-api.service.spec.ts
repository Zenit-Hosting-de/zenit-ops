import { HttpErrorResponse, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { GitClientApiService } from './git-client-api.service';
import { GitSyncResult } from './forge-sync.models';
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
import { DiffReviewReport } from './models';

const WS_ID = 'ws/alpha 1';
const ENCODED_WS = encodeURIComponent(WS_ID);
const CLIENT_BASE = `/api/workspaces/${ENCODED_WS}/git/client`;

const MOCK_ACTION_OK: GitActionResult = {
  action: 'ok',
  success: true,
  output: 'done',
};

const MOCK_STATUS: WorkingTreeStatus = {
  repoPath: '/repos/alpha',
  isGitRepo: true,
  branch: 'main',
  headSha: 'abc1234567890',
  upstream: 'origin/main',
  ahead: 1,
  behind: 0,
  clean: false,
  staged: [],
  unstaged: [],
  untracked: [],
  conflicted: [],
  files: [],
  lastCommitSubject: 'chore: initial commit',
};

const MOCK_SYNC_RESULT: GitSyncResult = {
  ok: true,
  operation: 'push',
  branch: 'main',
  remote: 'origin',
  commitSha: 'abc1234567890',
  authUsed: 'token-https',
  instanceId: 'gh-1',
  output: 'Everything up-to-date',
};

const MOCK_COMMIT_ENTRY: CommitLogEntry = {
  hash: '0123456789abcdef0123456789abcdef01234567',
  short: '0123456',
  parents: ['fedcba9876543210fedcba9876543210fedcba98'],
  author: 'Jane Doe',
  email: 'jane@example.com',
  date: '2026-12-27T10:00:00Z',
  relativeDate: '2 hours ago',
  subject: 'feat: add git client tests',
  body: 'Covers every API method.',
  refs: ['HEAD -> main', 'origin/main'],
};

describe('GitClientApiService', () => {
  let service: GitClientApiService;
  let httpMock: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(GitClientApiService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
  });

  describe('repository setup', () => {
    it('cloneRepo posts AdvancedCloneRequest to /api/git/clone', async () => {
      const payload: AdvancedCloneRequest = {
        instanceId: 'gh-1',
        cloneUrl: 'https://github.com/example/repo.git',
        targetDir: '/repos',
        folderName: 'repo',
        branch: 'main',
        depth: 1,
        recursive: true,
        useTokenHttps: true,
        addAsWorkspace: true,
        workspaceName: 'Repo',
      };
      const expected: CloneAdvancedResponse = {
        clone: {
          repoPath: '/repos/repo',
          fullPath: 'example/repo',
          cloneUrl: payload.cloneUrl,
          branch: 'main',
          message: 'Cloned successfully',
        },
      };

      const promise = service.cloneRepo(payload);
      const req = httpMock.expectOne('/api/git/clone');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(expected);

      expect(await promise).toEqual(expected);
    });

    it('initRepo posts InitRepoRequest to /api/git/init', async () => {
      const payload: InitRepoRequest = {
        parentDir: '/repos',
        folderName: 'new-service',
        defaultBranch: 'main',
        createReadme: true,
        gitignoreKind: 'node',
        initialCommit: true,
        remoteUrl: 'https://github.com/example/new-service.git',
        addAsWorkspace: false,
      };
      const expected: InitRepoResult = {
        ok: true,
        repoPath: '/repos/new-service',
        branch: 'main',
        workspaceId: 'ws-new',
        message: 'Initialized',
      };

      const promise = service.initRepo(payload);
      const req = httpMock.expectOne('/api/git/init');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(expected);

      expect(await promise).toEqual(expected);
    });
  });

  describe('status and diffs', () => {
    it('getStatus omits query string when layerId is undefined or empty', async () => {
      const p1 = service.getStatus(WS_ID);
      const r1 = httpMock.expectOne(`${CLIENT_BASE}/status`);
      expect(r1.request.method).toBe('GET');
      r1.flush(MOCK_STATUS);
      expect(await p1).toEqual(MOCK_STATUS);

      const p2 = service.getStatus(WS_ID, '');
      const r2 = httpMock.expectOne(`${CLIENT_BASE}/status`);
      expect(r2.request.method).toBe('GET');
      r2.flush(MOCK_STATUS);
      expect(await p2).toEqual(MOCK_STATUS);
    });

    it('getStatus includes encoded layerId query param', async () => {
      const promise = service.getStatus(WS_ID, 'layer/api 1');
      const req = httpMock.expectOne(`${CLIENT_BASE}/status?layerId=layer%2Fapi+1`);
      expect(req.request.method).toBe('GET');
      req.flush(MOCK_STATUS);

      expect(await promise).toEqual(MOCK_STATUS);
    });

    it('getStatus rejects on HTTP error responses', async () => {
      const promise = service.getStatus(WS_ID);
      const req = httpMock.expectOne(`${CLIENT_BASE}/status`);
      req.flush({ error: 'repo missing' }, { status: 500, statusText: 'Server Error' });

      await expect(promise).rejects.toBeInstanceOf(HttpErrorResponse);
    });

    it('getFileDiff serializes staged=false and optional layerId', async () => {
      const expected = { path: 'src/app file.ts', staged: false, diff: '@@ -1 +1 @@\n-a\n+b' };

      const p1 = service.getFileDiff(WS_ID, 'src/app file.ts', false);
      const r1 = httpMock.expectOne(`${CLIENT_BASE}/diff?path=src%2Fapp+file.ts&staged=false`);
      expect(r1.request.method).toBe('GET');
      r1.flush(expected);
      expect(await p1).toEqual(expected);

      const stagedExpected = { ...expected, staged: true };
      const p2 = service.getFileDiff(WS_ID, 'src/app file.ts', true, 'frontend');
      const r2 = httpMock.expectOne(
        `${CLIENT_BASE}/diff?path=src%2Fapp+file.ts&staged=true&layerId=frontend`,
      );
      expect(r2.request.method).toBe('GET');
      r2.flush(stagedExpected);
      expect(await p2).toEqual(stagedExpected);
    });
  });

  describe('staging, discarding, patches, and commits', () => {
    it('stage posts paths and flags to /stage', async () => {
      const payload = { layerId: 'backend', paths: ['a.go', 'b.go'], all: false };
      const promise = service.stage(WS_ID, payload);

      const req = httpMock.expectOne(`${CLIENT_BASE}/stage`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(MOCK_ACTION_OK);

      expect(await promise).toEqual(MOCK_ACTION_OK);
    });

    it('unstage posts paths and flags to /unstage', async () => {
      const payload = { layerId: 'backend', paths: ['a.go'], all: true };
      const promise = service.unstage(WS_ID, payload);

      const req = httpMock.expectOne(`${CLIENT_BASE}/unstage`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(MOCK_ACTION_OK);

      expect(await promise).toEqual(MOCK_ACTION_OK);
    });

    it('discard posts paths and includeUntracked to /discard', async () => {
      const payload = { layerId: 'frontend', paths: ['tmp.txt'], includeUntracked: true };
      const promise = service.discard(WS_ID, payload);

      const req = httpMock.expectOne(`${CLIENT_BASE}/discard`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(MOCK_ACTION_OK);

      expect(await promise).toEqual(MOCK_ACTION_OK);
    });

    it('stagePatch, unstagePatch, and discardPatch post patch payloads', async () => {
      const patchResult: GitPatchOpResult = {
        action: 'patch',
        success: true,
        status: MOCK_STATUS,
      };
      const reqBody = { layerId: 'frontend', patch: 'diff --git a/x b/x\n@@ -1 +1 @@\n-old\n+new' };

      const pStage = service.stagePatch(WS_ID, reqBody);
      const rStage = httpMock.expectOne(`${CLIENT_BASE}/stage-patch`);
      expect(rStage.request.method).toBe('POST');
      expect(rStage.request.body).toEqual(reqBody);
      rStage.flush(patchResult);
      expect(await pStage).toEqual(patchResult);

      const pUnstage = service.unstagePatch(WS_ID, reqBody);
      const rUnstage = httpMock.expectOne(`${CLIENT_BASE}/unstage-patch`);
      expect(rUnstage.request.method).toBe('POST');
      expect(rUnstage.request.body).toEqual(reqBody);
      rUnstage.flush(patchResult);
      expect(await pUnstage).toEqual(patchResult);

      const pDiscard = service.discardPatch(WS_ID, reqBody);
      const rDiscard = httpMock.expectOne(`${CLIENT_BASE}/discard-patch`);
      expect(rDiscard.request.method).toBe('POST');
      expect(rDiscard.request.body).toEqual(reqBody);
      rDiscard.flush(patchResult);
      expect(await pDiscard).toEqual(patchResult);
    });

    it('commit posts GitCommitRequest with push options to /commit', async () => {
      const payload: GitCommitRequest & {
        layerId?: string;
        push?: boolean;
        instanceId?: string;
        useTokenHttps?: boolean;
      } = {
        message: 'feat: wire commit endpoint',
        body: 'Extended description',
        amend: false,
        stageAll: true,
        layerId: 'core',
        push: true,
        instanceId: 'gh-1',
        useTokenHttps: true,
      };
      const expected: CommitAndPushResponse = {
        commit: {
          ok: true,
          sha: 'abc1234567890',
          short: 'abc1234',
          subject: payload.message,
          output: '[main abc1234] feat: wire commit endpoint',
        },
        pushResult: MOCK_SYNC_RESULT,
      };

      const promise = service.commit(WS_ID, payload);
      const req = httpMock.expectOne(`${CLIENT_BASE}/commit`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(expected);

      expect(await promise).toEqual(expected);
    });
  });

  describe('conflicts', () => {
    it('resolveConflict posts strategy to /conflict/resolve', async () => {
      const payload: { layerId?: string; path: string; strategy: 'ours' | 'theirs' | 'mark_resolved' } = {
        layerId: 'core',
        path: 'src/conflict.ts',
        strategy: 'ours',
      };

      const promise = service.resolveConflict(WS_ID, payload);
      const req = httpMock.expectOne(`${CLIENT_BASE}/conflict/resolve`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(MOCK_ACTION_OK);

      expect(await promise).toEqual(MOCK_ACTION_OK);
    });

    it('getConflictDetail requests /conflict/detail with path and optional layerId', async () => {
      const expected: ConflictDetail = {
        path: 'src/conflict.ts',
        base: 'base',
        ours: 'ours',
        theirs: 'theirs',
        working: 'working',
        hasBase: true,
        hasOurs: true,
        hasTheirs: true,
        inProgressOp: 'rebase',
      };

      const p1 = service.getConflictDetail(WS_ID, 'src/conflict.ts');
      const r1 = httpMock.expectOne(`${CLIENT_BASE}/conflict/detail?path=src%2Fconflict.ts`);
      expect(r1.request.method).toBe('GET');
      r1.flush(expected);
      expect(await p1).toEqual(expected);

      const p2 = service.getConflictDetail(WS_ID, 'src/conflict.ts', 'api');
      const r2 = httpMock.expectOne(
        `${CLIENT_BASE}/conflict/detail?path=src%2Fconflict.ts&layerId=api`,
      );
      expect(r2.request.method).toBe('GET');
      r2.flush(expected);
      expect(await p2).toEqual(expected);
    });

    it('saveConflict posts resolved content to /conflict/save', async () => {
      const payload = {
        layerId: 'api',
        path: 'src/conflict.ts',
        content: 'resolved content',
        stage: true,
      };
      const expected: SaveConflictResult = {
        action: 'save_conflict',
        success: true,
        path: payload.path,
        staged: true,
        status: MOCK_STATUS,
      };

      const promise = service.saveConflict(WS_ID, payload);
      const req = httpMock.expectOne(`${CLIENT_BASE}/conflict/save`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(expected);

      expect(await promise).toEqual(expected);
    });
  });

  describe('history, blame, and diff review', () => {
    it('getLog omits empty/undefined params and preserves numeric zero values', async () => {
      const expected = { commits: [MOCK_COMMIT_ENTRY] };

      const pDefault = service.getLog(WS_ID);
      const rDefault = httpMock.expectOne(`${CLIENT_BASE}/log`);
      expect(rDefault.request.method).toBe('GET');
      rDefault.flush(expected);
      expect(await pDefault).toEqual(expected);

      const pFull = service.getLog(WS_ID, {
        layerId: 'frontend',
        q: 'git client',
        branch: 'feat/tests',
        author: 'jane@example.com',
        file: 'src/app/core/service.ts',
        limit: 50,
        skip: 0,
      });
      const rFull = httpMock.expectOne(
        `${CLIENT_BASE}/log?layerId=frontend&q=git+client&branch=feat%2Ftests&author=jane%40example.com&file=src%2Fapp%2Fcore%2Fservice.ts&limit=50&skip=0`,
      );
      expect(rFull.request.method).toBe('GET');
      rFull.flush(expected);
      expect(await pFull).toEqual(expected);

      const pFiltered = service.getLog(WS_ID, {
        layerId: '',
        q: undefined,
        branch: '',
        limit: 0,
      });
      const rFiltered = httpMock.expectOne(`${CLIENT_BASE}/log?limit=0`);
      expect(rFiltered.request.method).toBe('GET');
      rFiltered.flush(expected);
      expect(await pFiltered).toEqual(expected);
    });

    it('getCommitDetail encodes sha in path and appends optional layerId', async () => {
      const expected: CommitDetail = {
        commit: MOCK_COMMIT_ENTRY,
        files: [{ path: 'README.md', status: 'M', additions: 4, deletions: 1 }],
        diff: '@@ -1 +1 @@',
      };

      const p1 = service.getCommitDetail(WS_ID, 'HEAD~1/main');
      const r1 = httpMock.expectOne(`${CLIENT_BASE}/commits/HEAD~1%2Fmain`);
      expect(r1.request.method).toBe('GET');
      r1.flush(expected);
      expect(await p1).toEqual(expected);

      const p2 = service.getCommitDetail(WS_ID, '0123456', 'docs');
      const r2 = httpMock.expectOne(`${CLIENT_BASE}/commits/0123456?layerId=docs`);
      expect(r2.request.method).toBe('GET');
      r2.flush(expected);
      expect(await p2).toEqual(expected);
    });

    it('blameFile requests /blame with path and optional opts', async () => {
      const expected: BlameResponse = {
        path: 'src/index.ts',
        lines: [
          {
            lineNumber: 1,
            origLine: 1,
            hash: MOCK_COMMIT_ENTRY.hash,
            short: MOCK_COMMIT_ENTRY.short,
            author: 'Jane Doe',
            email: 'jane@example.com',
            date: '2026-12-27T10:00:00Z',
            summary: 'feat: init',
            content: 'export const ready = true;',
          },
        ],
      };

      const p1 = service.blameFile(WS_ID, 'src/index.ts');
      const r1 = httpMock.expectOne(`${CLIENT_BASE}/blame?path=src%2Findex.ts`);
      expect(r1.request.method).toBe('GET');
      r1.flush(expected);
      expect(await p1).toEqual(expected);

      const p2 = service.blameFile(WS_ID, 'src/index.ts', { layerId: 'web', maxLines: 200 });
      const r2 = httpMock.expectOne(
        `${CLIENT_BASE}/blame?path=src%2Findex.ts&layerId=web&maxLines=200`,
      );
      expect(r2.request.method).toBe('GET');
      r2.flush(expected);
      expect(await p2).toEqual(expected);
    });

    it('fileAtCommit requests /file-at-commit with sha, path, and optional layerId', async () => {
      const expected: FileAtCommitResponse = {
        sha: '0123456',
        path: 'src/index.ts',
        content: 'export {};',
      };

      const p1 = service.fileAtCommit(WS_ID, '0123456', 'src/index.ts');
      const r1 = httpMock.expectOne(
        `${CLIENT_BASE}/file-at-commit?sha=0123456&path=src%2Findex.ts`,
      );
      expect(r1.request.method).toBe('GET');
      r1.flush(expected);
      expect(await p1).toEqual(expected);

      const p2 = service.fileAtCommit(WS_ID, '0123456', 'src/index.ts', 'web');
      const r2 = httpMock.expectOne(
        `${CLIENT_BASE}/file-at-commit?sha=0123456&path=src%2Findex.ts&layerId=web`,
      );
      expect(r2.request.method).toBe('GET');
      r2.flush(expected);
      expect(await p2).toEqual(expected);
    });

    it('scanDiffReview requests /api/workspaces/:id/review/diff outside /git/client', async () => {
      const reviewBase = `/api/workspaces/${ENCODED_WS}/review/diff`;
      const expected: DiffReviewReport = {
        workspaceId: WS_ID,
        layerId: 'web',
        scannedRepos: 1,
        changedFiles: 2,
        additions: 10,
        deletions: 3,
        criticalCount: 0,
        warningCount: 0,
        infoCount: 0,
        safeToCommit: true,
        suggestedCommit: 'feat: update view',
        findings: [],
        scannedAt: '2026-12-27T11:00:00Z',
      };

      const p1 = service.scanDiffReview(WS_ID);
      const r1 = httpMock.expectOne(reviewBase);
      expect(r1.request.method).toBe('GET');
      r1.flush(expected);
      expect(await p1).toEqual(expected);

      const p2 = service.scanDiffReview(WS_ID, { layerId: 'web', scope: 'staged' });
      const r2 = httpMock.expectOne(`${reviewBase}?layerId=web&scope=staged`);
      expect(r2.request.method).toBe('GET');
      r2.flush(expected);
      expect(await p2).toEqual(expected);
    });
  });

  describe('history mutation operations', () => {
    it('cherryPick posts layerId and sha to /cherry-pick', async () => {
      const payload = { layerId: 'core', sha: '0123456' };
      const promise = service.cherryPick(WS_ID, payload);

      const req = httpMock.expectOne(`${CLIENT_BASE}/cherry-pick`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(MOCK_ACTION_OK);

      expect(await promise).toEqual(MOCK_ACTION_OK);
    });

    it('revertCommit posts layerId and sha to /revert', async () => {
      const payload = { layerId: 'core', sha: '0123456' };
      const promise = service.revertCommit(WS_ID, payload);

      const req = httpMock.expectOne(`${CLIENT_BASE}/revert`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(MOCK_ACTION_OK);

      expect(await promise).toEqual(MOCK_ACTION_OK);
    });

    it('resetTo posts target and mode to /reset', async () => {
      const payload: { layerId?: string; target: string; mode: 'soft' | 'mixed' | 'hard' } = {
        layerId: 'core',
        target: 'HEAD~1',
        mode: 'hard',
      };
      const promise = service.resetTo(WS_ID, payload);

      const req = httpMock.expectOne(`${CLIENT_BASE}/reset`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(MOCK_ACTION_OK);

      expect(await promise).toEqual(MOCK_ACTION_OK);
    });
  });

  describe('branches, merge, rebase, and in-progress ops', () => {
    it('listBranches gets /branches with optional layerId', async () => {
      const branch: LocalBranchInfo = {
        name: 'main',
        fullRef: 'refs/heads/main',
        remote: false,
        current: true,
        upstream: 'origin/main',
        trackStatus: 'ahead 1',
        commitSha: '0123456',
        commitSubject: 'feat: init',
        commitDate: '2026-12-27T10:00:00Z',
      };
      const expected = { branches: [branch] };

      const p1 = service.listBranches(WS_ID);
      const r1 = httpMock.expectOne(`${CLIENT_BASE}/branches`);
      expect(r1.request.method).toBe('GET');
      r1.flush(expected);
      expect(await p1).toEqual(expected);

      const p2 = service.listBranches(WS_ID, 'api');
      const r2 = httpMock.expectOne(`${CLIENT_BASE}/branches?layerId=api`);
      expect(r2.request.method).toBe('GET');
      r2.flush(expected);
      expect(await p2).toEqual(expected);
    });

    it('deleteBranch posts branch deletion payload to /branches/delete', async () => {
      const payload = {
        layerId: 'api',
        branch: 'feat/old',
        force: true,
        deleteRemote: true,
        remote: 'origin',
        instanceId: 'gh-1',
        useTokenHttps: false,
      };
      const expected: DeleteBranchResponse = {
        local: MOCK_ACTION_OK,
        remote: MOCK_SYNC_RESULT,
      };

      const promise = service.deleteBranch(WS_ID, payload);
      const req = httpMock.expectOne(`${CLIENT_BASE}/branches/delete`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(expected);

      expect(await promise).toEqual(expected);
    });

    it('renameBranch posts oldName and newName to /branches/rename', async () => {
      const payload = { layerId: 'api', oldName: 'feat/old', newName: 'feat/new' };
      const promise = service.renameBranch(WS_ID, payload);

      const req = httpMock.expectOne(`${CLIENT_BASE}/branches/rename`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(MOCK_ACTION_OK);

      expect(await promise).toEqual(MOCK_ACTION_OK);
    });

    it('mergeBranch posts merge options to /merge', async () => {
      const payload = { layerId: 'api', branch: 'feat/login', noFf: true, squash: false };
      const promise = service.mergeBranch(WS_ID, payload);

      const req = httpMock.expectOne(`${CLIENT_BASE}/merge`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(MOCK_ACTION_OK);

      expect(await promise).toEqual(MOCK_ACTION_OK);
    });

    it('rebaseBranch posts onto target to /rebase', async () => {
      const payload = { layerId: 'api', onto: 'origin/main' };
      const promise = service.rebaseBranch(WS_ID, payload);

      const req = httpMock.expectOne(`${CLIENT_BASE}/rebase`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(MOCK_ACTION_OK);

      expect(await promise).toEqual(MOCK_ACTION_OK);
    });

    it('controlOp posts op and action to /op', async () => {
      const payload: { layerId?: string; op: string; action: 'continue' | 'abort' | 'skip' } = {
        layerId: 'api',
        op: 'rebase',
        action: 'continue',
      };
      const promise = service.controlOp(WS_ID, payload);

      const req = httpMock.expectOne(`${CLIENT_BASE}/op`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(MOCK_ACTION_OK);

      expect(await promise).toEqual(MOCK_ACTION_OK);
    });
  });

  describe('stashes', () => {
    it('listStashes gets /stashes with optional layerId', async () => {
      const stash: StashEntry = {
        ref: 'stash@{0}',
        index: 0,
        branch: 'main',
        message: 'WIP: tests',
        date: '2026-12-27T09:00:00Z',
      };
      const expected = { stashes: [stash] };

      const p1 = service.listStashes(WS_ID);
      const r1 = httpMock.expectOne(`${CLIENT_BASE}/stashes`);
      expect(r1.request.method).toBe('GET');
      r1.flush(expected);
      expect(await p1).toEqual(expected);

      const p2 = service.listStashes(WS_ID, 'web');
      const r2 = httpMock.expectOne(`${CLIENT_BASE}/stashes?layerId=web`);
      expect(r2.request.method).toBe('GET');
      r2.flush(expected);
      expect(await p2).toEqual(expected);
    });

    it('createStash posts stash options to /stashes', async () => {
      const payload = {
        layerId: 'web',
        message: 'save work',
        includeUntracked: true,
        keepIndex: false,
      };
      const promise = service.createStash(WS_ID, payload);

      const req = httpMock.expectOne(`${CLIENT_BASE}/stashes`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(MOCK_ACTION_OK);

      expect(await promise).toEqual(MOCK_ACTION_OK);
    });

    it('getStashDiff encodes ref and optional layerId on /stashes/diff', async () => {
      const expected = { ref: 'stash@{0}', diff: 'diff --git a/a b/a' };

      const p1 = service.getStashDiff(WS_ID, 'stash@{0}');
      const r1 = httpMock.expectOne(`${CLIENT_BASE}/stashes/diff?ref=stash%40%7B0%7D`);
      expect(r1.request.method).toBe('GET');
      r1.flush(expected);
      expect(await p1).toEqual(expected);

      const p2 = service.getStashDiff(WS_ID, 'stash@{0}', 'web');
      const r2 = httpMock.expectOne(`${CLIENT_BASE}/stashes/diff?ref=stash%40%7B0%7D&layerId=web`);
      expect(r2.request.method).toBe('GET');
      r2.flush(expected);
      expect(await p2).toEqual(expected);
    });

    it('stashAction posts ref and action to /stashes/action', async () => {
      const payload: { layerId?: string; ref: string; action: 'apply' | 'pop' | 'drop' } = {
        layerId: 'web',
        ref: 'stash@{0}',
        action: 'pop',
      };
      const promise = service.stashAction(WS_ID, payload);

      const req = httpMock.expectOne(`${CLIENT_BASE}/stashes/action`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(MOCK_ACTION_OK);

      expect(await promise).toEqual(MOCK_ACTION_OK);
    });
  });

  describe('remotes, submodules, and tags', () => {
    it('listRemotes gets /remotes with optional layerId', async () => {
      const remote: RemoteEntry = {
        name: 'origin',
        fetchUrl: 'https://github.com/example/repo.git',
        pushUrl: 'https://github.com/example/repo.git',
      };
      const expected = { remotes: [remote] };

      const p1 = service.listRemotes(WS_ID);
      const r1 = httpMock.expectOne(`${CLIENT_BASE}/remotes`);
      expect(r1.request.method).toBe('GET');
      r1.flush(expected);
      expect(await p1).toEqual(expected);

      const p2 = service.listRemotes(WS_ID, 'infra');
      const r2 = httpMock.expectOne(`${CLIENT_BASE}/remotes?layerId=infra`);
      expect(r2.request.method).toBe('GET');
      r2.flush(expected);
      expect(await p2).toEqual(expected);
    });

    it('saveRemote posts remote configuration to /remotes', async () => {
      const payload = {
        layerId: 'infra',
        name: 'upstream',
        url: 'https://github.com/org/repo.git',
        update: true,
      };
      const promise = service.saveRemote(WS_ID, payload);

      const req = httpMock.expectOne(`${CLIENT_BASE}/remotes`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(MOCK_ACTION_OK);

      expect(await promise).toEqual(MOCK_ACTION_OK);
    });

    it('deleteRemote sends DELETE with encoded remote name and optional layerId', async () => {
      const p1 = service.deleteRemote(WS_ID, 'upstream/alt');
      const r1 = httpMock.expectOne(`${CLIENT_BASE}/remotes/upstream%2Falt`);
      expect(r1.request.method).toBe('DELETE');
      r1.flush(MOCK_ACTION_OK);
      expect(await p1).toEqual(MOCK_ACTION_OK);

      const p2 = service.deleteRemote(WS_ID, 'upstream/alt', 'infra');
      const r2 = httpMock.expectOne(`${CLIENT_BASE}/remotes/upstream%2Falt?layerId=infra`);
      expect(r2.request.method).toBe('DELETE');
      r2.flush(MOCK_ACTION_OK);
      expect(await p2).toEqual(MOCK_ACTION_OK);
    });

    it('listSubmodules gets /submodules with optional layerId', async () => {
      const submodule: SubmoduleEntry = {
        path: 'libs/shared',
        sha: '0123456',
        status: 'clean',
        desc: 'v1.2.0',
      };
      const expected = { submodules: [submodule] };

      const p1 = service.listSubmodules(WS_ID);
      const r1 = httpMock.expectOne(`${CLIENT_BASE}/submodules`);
      expect(r1.request.method).toBe('GET');
      r1.flush(expected);
      expect(await p1).toEqual(expected);

      const p2 = service.listSubmodules(WS_ID, 'shared');
      const r2 = httpMock.expectOne(`${CLIENT_BASE}/submodules?layerId=shared`);
      expect(r2.request.method).toBe('GET');
      r2.flush(expected);
      expect(await p2).toEqual(expected);
    });

    it('updateSubmodules sends empty body without layerId and includes layerId in query and body when set', async () => {
      const p1 = service.updateSubmodules(WS_ID);
      const r1 = httpMock.expectOne(`${CLIENT_BASE}/submodules/update`);
      expect(r1.request.method).toBe('POST');
      expect(r1.request.body).toEqual({});
      r1.flush(MOCK_ACTION_OK);
      expect(await p1).toEqual(MOCK_ACTION_OK);

      const p2 = service.updateSubmodules(WS_ID, '');
      const r2 = httpMock.expectOne(`${CLIENT_BASE}/submodules/update`);
      expect(r2.request.method).toBe('POST');
      expect(r2.request.body).toEqual({});
      r2.flush(MOCK_ACTION_OK);
      expect(await p2).toEqual(MOCK_ACTION_OK);

      const p3 = service.updateSubmodules(WS_ID, 'shared');
      const r3 = httpMock.expectOne(`${CLIENT_BASE}/submodules/update?layerId=shared`);
      expect(r3.request.method).toBe('POST');
      expect(r3.request.body).toEqual({ layerId: 'shared' });
      r3.flush(MOCK_ACTION_OK);
      expect(await p3).toEqual(MOCK_ACTION_OK);
    });

    it('deleteTag posts tag deletion payload to /tags/delete', async () => {
      const payload = {
        layerId: 'core',
        tagName: 'v1.2.3',
        deleteRemote: true,
        remote: 'origin',
        instanceId: 'gh-1',
        useTokenHttps: true,
      };
      const expected: { local: GitActionResult; remote?: GitSyncResult } = {
        local: MOCK_ACTION_OK,
        remote: MOCK_SYNC_RESULT,
      };

      const promise = service.deleteTag(WS_ID, payload);
      const req = httpMock.expectOne(`${CLIENT_BASE}/tags/delete`);
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(expected);

      expect(await promise).toEqual(expected);
    });
  });
});
