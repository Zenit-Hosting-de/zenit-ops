import { HttpErrorResponse, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { ForgeApiService } from './forge-api.service';
import type {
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
  ForgePRReviewResult,
  ForgePullRequest,
  ForgeRelease,
  ForgeRemoteRepo,
} from './forge.models';

const sampleRepo: DetectedForgeRepo = {
  layerId: 'core',
  layerName: 'Core',
  repoPath: '/srv/zenit-ops',
  detected: true,
  provider: 'github',
  instanceId: 'gh-default',
  instanceName: 'GitHub',
  baseUrl: 'https://github.com',
  owner: 'Zenit-Hosting-de',
  repo: 'zenit-ops',
  fullPath: 'Zenit-Hosting-de/zenit-ops',
  remoteUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops.git',
  webUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops',
  hasAuth: true,
};

const sampleInstance: ForgeInstance = {
  id: 'gh-default',
  name: 'GitHub',
  provider: 'github',
  baseUrl: 'https://github.com',
  hasToken: true,
  username: 'zenit-bot',
  isDefault: true,
};

const sampleIssue: ForgeIssue = {
  number: 42,
  title: 'Improve forge retry logic',
  body: 'Add exponential backoff for transient errors.',
  state: 'open',
  author: 'alice',
  labels: ['backend', 'enhancement'],
  assignees: ['bob'],
  url: 'https://github.com/Zenit-Hosting-de/zenit-ops/issues/42',
  provider: 'github',
};

const samplePR: ForgePullRequest = {
  number: 108,
  title: 'Add forge API tests',
  body: 'Covers all HTTP methods.',
  state: 'open',
  draft: false,
  author: 'alice',
  sourceBranch: 'feat/forge-tests',
  targetBranch: 'main',
  url: 'https://github.com/Zenit-Hosting-de/zenit-ops/pull/108',
  mergeable: 'mergeable',
  labels: ['tests'],
  provider: 'github',
  additions: 120,
  deletions: 4,
  changedFiles: 1,
};

const sampleReviewResult: ForgePRReviewResult = {
  id: 'rev-1',
  state: 'APPROVED',
  author: 'reviewer',
  body: 'Looks good.',
  url: 'https://github.com/Zenit-Hosting-de/zenit-ops/pull/108',
  provider: 'github',
};

const samplePipeline: ForgeCIPipeline = {
  id: 'pipe-900',
  name: 'CI',
  ref: 'main',
  sha: 'abc1234',
  status: 'completed',
  conclusion: 'success',
  url: 'https://github.com/Zenit-Hosting-de/zenit-ops/actions/runs/900',
  provider: 'github',
  jobs: [
    {
      id: 'job-1',
      name: 'test',
      stage: 'verify',
      status: 'completed',
      conclusion: 'success',
    },
  ],
};

const sampleRelease: ForgeRelease = {
  id: 'rel-1',
  tagName: 'v1.4.0',
  name: 'Release 1.4.0',
  body: 'Stability improvements.',
  draft: false,
  prerelease: false,
  url: 'https://github.com/Zenit-Hosting-de/zenit-ops/releases/tag/v1.4.0',
  provider: 'github',
};

describe('ForgeApiService', () => {
  let service: ForgeApiService;
  let httpMock: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(ForgeApiService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
  });

  describe('instances and repositories', () => {
    it('lists forge instances via GET /api/forges', async () => {
      const promise = service.listInstances();

      const req = httpMock.expectOne('/api/forges');
      expect(req.request.method).toBe('GET');
      req.flush({ instances: [sampleInstance] });

      await expect(promise).resolves.toEqual({ instances: [sampleInstance] });
    });

    it('adds a forge instance via POST /api/forges', async () => {
      const payload: Partial<ForgeInstance> = {
        name: 'Internal GitLab',
        provider: 'gitlab',
        baseUrl: 'https://gitlab.example.test',
        defaultNamespace: 'platform',
        insecureSkipVerify: false,
      };

      const promise = service.addInstance(payload);

      const req = httpMock.expectOne('/api/forges');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush({ instance: { ...sampleInstance, ...payload, id: 'gl-1' } });

      const result = await promise;
      expect(result.instance.id).toBe('gl-1');
    });

    it('updates a forge instance with URL-encoded forgeId via PUT', async () => {
      const payload: Partial<ForgeInstance> = {
        name: 'Renamed Forge',
        isDefault: true,
      };

      const promise = service.updateInstance('gitlab/team 1', payload);

      const req = httpMock.expectOne('/api/forges/gitlab%2Fteam%201');
      expect(req.request.method).toBe('PUT');
      expect(req.request.body).toEqual(payload);
      req.flush({ instance: { ...sampleInstance, ...payload } });

      const result = await promise;
      expect(result.instance.name).toBe('Renamed Forge');
    });

    it('deletes a forge instance with URL-encoded forgeId via DELETE', async () => {
      const promise = service.deleteInstance('gitlab/team 1');

      const req = httpMock.expectOne('/api/forges/gitlab%2Fteam%201');
      expect(req.request.method).toBe('DELETE');
      req.flush({ deleted: true });

      await expect(promise).resolves.toEqual({ deleted: true });
    });

    it('tests a forge instance connection via POST with empty body', async () => {
      const response: ForgeConnectionTestResult = {
        ok: true,
        instanceId: 'gh-default',
        provider: 'github',
        baseUrl: 'https://github.com',
        username: 'zenit-bot',
        latencyMs: 42,
      };

      const promise = service.testInstance('gh/default');

      const req = httpMock.expectOne('/api/forges/gh%2Fdefault/test');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('lists instance repositories with default limit and omits empty search', async () => {
      const remoteRepo: ForgeRemoteRepo = {
        id: 'repo-1',
        provider: 'github',
        instanceId: 'gh-default',
        name: 'zenit-ops',
        fullPath: 'Zenit-Hosting-de/zenit-ops',
        private: true,
        defaultBranch: 'main',
        webUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops',
        cloneUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops.git',
        stars: 12,
        openIssues: 3,
      };

      const promise = service.listInstanceRepos('gh/default');

      const req = httpMock.expectOne('/api/forges/gh%2Fdefault/repos?limit=30');
      expect(req.request.method).toBe('GET');
      req.flush({ repos: [remoteRepo] });

      await expect(promise).resolves.toEqual({ repos: [remoteRepo] });
    });

    it('lists instance repositories with encoded search query and zero limit', async () => {
      const promise = service.listInstanceRepos('gh-default', 'zenit ops', 0);

      const req = httpMock.expectOne('/api/forges/gh-default/repos?q=zenit+ops&limit=0');
      expect(req.request.method).toBe('GET');
      req.flush({ repos: [] });

      await expect(promise).resolves.toEqual({ repos: [] });
    });

    it('clones a repository via POST with full payload', async () => {
      const payload = {
        cloneUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops.git',
        targetDir: '/srv/repos',
        folderName: 'zenit-ops',
        addWorkspace: true,
        workspaceName: 'Zenit Ops',
        group: 'platform',
      };
      const cloneResult: ForgeCloneResult = {
        repoPath: '/srv/repos/zenit-ops',
        fullPath: 'Zenit-Hosting-de/zenit-ops',
        cloneUrl: payload.cloneUrl,
        branch: 'main',
        message: 'cloned',
      };

      const promise = service.cloneRepo('gh/default', payload);

      const req = httpMock.expectOne('/api/forges/gh%2Fdefault/clone');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush({ clone: cloneResult, workspace: { id: 'ws-1' } });

      await expect(promise).resolves.toEqual({ clone: cloneResult, workspace: { id: 'ws-1' } });
    });
  });

  describe('workspace detection and issues', () => {
    it('detects forge repos for a workspace with URL-encoded workspaceId', async () => {
      const promise = service.detectWorkspace('ws/prod main');

      const req = httpMock.expectOne('/api/workspaces/ws%2Fprod%20main/forge/detect');
      expect(req.request.method).toBe('GET');
      req.flush({ workspaceId: 'ws/prod main', repos: [sampleRepo] });

      await expect(promise).resolves.toEqual({ workspaceId: 'ws/prod main', repos: [sampleRepo] });
    });

    it('lists issues without query string when opts are omitted', async () => {
      const promise = service.listIssues('ws/1');

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/forge/issues');
      expect(req.request.method).toBe('GET');
      req.flush({ repo: sampleRepo, issues: [sampleIssue] });

      await expect(promise).resolves.toEqual({ repo: sampleRepo, issues: [sampleIssue] });
    });

    it('lists issues with defined non-empty query params and skips blank values', async () => {
      const promise = service.listIssues('ws-1', {
        layerId: 'core',
        instanceId: '',
        repo: 'Zenit-Hosting-de/zenit-ops',
        state: 'open',
        limit: 25,
      });

      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/issues?layerId=core&repo=Zenit-Hosting-de%2Fzenit-ops&state=open&limit=25',
      );
      expect(req.request.method).toBe('GET');
      req.flush({ repo: sampleRepo, issues: [sampleIssue] });

      await expect(promise).resolves.toEqual({ repo: sampleRepo, issues: [sampleIssue] });
    });

    it('creates an issue via POST', async () => {
      const payload = {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
        title: 'Improve forge retry logic',
        body: 'Add exponential backoff.',
        labels: ['backend'],
      };

      const promise = service.createIssue('ws/1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/forge/issues');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush({ issue: sampleIssue, repo: sampleRepo });

      await expect(promise).resolves.toEqual({ issue: sampleIssue, repo: sampleRepo });
    });

    it('comments on an issue via POST', async () => {
      const payload = {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
        body: 'Looking into this now.',
      };

      const promise = service.commentIssue('ws/1', 42, payload);

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/forge/issues/42/comment');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush({ ok: true });

      await expect(promise).resolves.toEqual({ ok: true });
    });

    it('updates issue state via POST', async () => {
      const payload = {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
        state: 'closed' as const,
      };
      const closedIssue: ForgeIssue = { ...sampleIssue, state: 'closed' };

      const promise = service.updateIssueState('ws/1', 42, payload);

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/forge/issues/42/state');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush({ issue: closedIssue, repo: sampleRepo });

      await expect(promise).resolves.toEqual({ issue: closedIssue, repo: sampleRepo });
    });
  });

  describe('pull requests', () => {
    it('lists pull requests without query string when opts are omitted', async () => {
      const promise = service.listPRs('ws/1');

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/forge/prs');
      expect(req.request.method).toBe('GET');
      req.flush({ repo: sampleRepo, prs: [samplePR] });

      await expect(promise).resolves.toEqual({ repo: sampleRepo, prs: [samplePR] });
    });

    it('lists pull requests with all query parameters', async () => {
      const promise = service.listPRs('ws-1', {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
        state: 'open',
        limit: 15,
      });

      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/prs?layerId=core&instanceId=gh-default&repo=Zenit-Hosting-de%2Fzenit-ops&state=open&limit=15',
      );
      expect(req.request.method).toBe('GET');
      req.flush({ repo: sampleRepo, prs: [samplePR] });

      await expect(promise).resolves.toEqual({ repo: sampleRepo, prs: [samplePR] });
    });

    it('creates a pull request via POST', async () => {
      const payload = {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
        title: 'Add forge API tests',
        body: 'Covers all HTTP methods.',
        sourceBranch: 'feat/forge-tests',
        targetBranch: 'main',
        draft: true,
      };

      const promise = service.createPR('ws/1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/forge/prs');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush({ pr: samplePR, repo: sampleRepo });

      await expect(promise).resolves.toEqual({ pr: samplePR, repo: sampleRepo });
    });

    it('gets pull request detail with and without query params', async () => {
      const withoutOpts = service.getPRDetail('ws/1', 108);
      const reqWithout = httpMock.expectOne('/api/workspaces/ws%2F1/forge/prs/108');
      expect(reqWithout.request.method).toBe('GET');
      reqWithout.flush({ pr: samplePR, repo: sampleRepo });
      await expect(withoutOpts).resolves.toEqual({ pr: samplePR, repo: sampleRepo });

      const withOpts = service.getPRDetail('ws-1', 108, {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
      });
      const reqWith = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/prs/108?layerId=core&instanceId=gh-default&repo=Zenit-Hosting-de%2Fzenit-ops',
      );
      expect(reqWith.request.method).toBe('GET');
      reqWith.flush({ pr: samplePR, repo: sampleRepo });
      await expect(withOpts).resolves.toEqual({ pr: samplePR, repo: sampleRepo });
    });

    it('gets pull request files with and without query params', async () => {
      const files: ForgePRFileDiff[] = [
        {
          path: 'frontend/src/app/core/forge-api.service.spec.ts',
          status: 'added',
          additions: 120,
          deletions: 0,
        },
      ];

      const withoutOpts = service.getPRFiles('ws/1', 108);
      const reqWithout = httpMock.expectOne('/api/workspaces/ws%2F1/forge/prs/108/files');
      expect(reqWithout.request.method).toBe('GET');
      reqWithout.flush({ files, repo: sampleRepo });
      await expect(withoutOpts).resolves.toEqual({ files, repo: sampleRepo });

      const withOpts = service.getPRFiles('ws-1', 108, {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
      });
      const reqWith = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/prs/108/files?layerId=core&instanceId=gh-default&repo=Zenit-Hosting-de%2Fzenit-ops',
      );
      expect(reqWith.request.method).toBe('GET');
      reqWith.flush({ files, repo: sampleRepo });
      await expect(withOpts).resolves.toEqual({ files, repo: sampleRepo });
    });

    it('gets pull request comments with and without query params', async () => {
      const comments: ForgePRComment[] = [
        {
          id: 'c-1',
          author: 'reviewer',
          body: 'Consider encoding slash characters.',
          path: 'forge-api.service.ts',
          line: 49,
          side: 'RIGHT',
        },
      ];

      const withoutOpts = service.getPRComments('ws/1', 108);
      const reqWithout = httpMock.expectOne('/api/workspaces/ws%2F1/forge/prs/108/comments');
      expect(reqWithout.request.method).toBe('GET');
      reqWithout.flush({ comments, repo: sampleRepo });
      await expect(withoutOpts).resolves.toEqual({ comments, repo: sampleRepo });

      const withOpts = service.getPRComments('ws-1', 108, {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
      });
      const reqWith = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/prs/108/comments?layerId=core&instanceId=gh-default&repo=Zenit-Hosting-de%2Fzenit-ops',
      );
      expect(reqWith.request.method).toBe('GET');
      reqWith.flush({ comments, repo: sampleRepo });
      await expect(withOpts).resolves.toEqual({ comments, repo: sampleRepo });
    });

    it('submits a pull request review with inline comments via POST', async () => {
      const payload = {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
        event: 'REQUEST_CHANGES' as const,
        body: 'Please address inline notes.',
        comments: [
          {
            path: 'forge-api.service.ts',
            line: 28,
            side: 'RIGHT',
            body: 'Clarify empty string filtering.',
          },
        ],
      };

      const promise = service.submitPRReview('ws/1', 108, payload);

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/forge/prs/108/review');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush({ review: sampleReviewResult, repo: sampleRepo });

      await expect(promise).resolves.toEqual({ review: sampleReviewResult, repo: sampleRepo });
    });

    it('triggers AI review with default empty object and with explicit options', async () => {
      const response: ForgeAIReviewResponse = {
        ok: true,
        prNumber: 108,
        verdict: 'PASS',
        summary: 'No blocking issues found.',
        criticalCount: 0,
        warningCount: 0,
        infoCount: 1,
      };

      const defaultCall = service.aiReviewPR('ws/1', 108);
      const reqDefault = httpMock.expectOne('/api/workspaces/ws%2F1/forge/prs/108/ai-review');
      expect(reqDefault.request.method).toBe('POST');
      expect(reqDefault.request.body).toEqual({});
      reqDefault.flush(response);
      await expect(defaultCall).resolves.toEqual(response);

      const options = {
        layerId: 'core',
        launchAgent: true,
        autoSubmitReview: false,
        provider: 'claude',
        model: 'sonnet',
      };
      const customCall = service.aiReviewPR('ws-1', 108, options);
      const reqCustom = httpMock.expectOne('/api/workspaces/ws-1/forge/prs/108/ai-review');
      expect(reqCustom.request.method).toBe('POST');
      expect(reqCustom.request.body).toEqual(options);
      reqCustom.flush(response);
      await expect(customCall).resolves.toEqual(response);
    });

    it('triggers AI fix with default empty object and with explicit options', async () => {
      const response: ForgeAIFixResponse = {
        ok: true,
        prNumber: 108,
        jobId: 'fix-job-7',
        message: 'Queued fix job.',
      };

      const defaultCall = service.aiFixPR('ws/1', 108);
      const reqDefault = httpMock.expectOne('/api/workspaces/ws%2F1/forge/prs/108/ai-fix');
      expect(reqDefault.request.method).toBe('POST');
      expect(reqDefault.request.body).toEqual({});
      reqDefault.flush(response);
      await expect(defaultCall).resolves.toEqual(response);

      const options = {
        layerId: 'core',
        instructions: 'Fix lint warning in spec file.',
        usePipeline: true,
        provider: 'codex',
        model: 'default',
      };
      const customCall = service.aiFixPR('ws-1', 108, options);
      const reqCustom = httpMock.expectOne('/api/workspaces/ws-1/forge/prs/108/ai-fix');
      expect(reqCustom.request.method).toBe('POST');
      expect(reqCustom.request.body).toEqual(options);
      reqCustom.flush(response);
      await expect(customCall).resolves.toEqual(response);
    });

    it('merges a pull request with default empty object and with explicit payload', async () => {
      const defaultCall = service.mergePR('ws/1', 108);
      const reqDefault = httpMock.expectOne('/api/workspaces/ws%2F1/forge/prs/108/merge');
      expect(reqDefault.request.method).toBe('POST');
      expect(reqDefault.request.body).toEqual({});
      reqDefault.flush({ merged: true });
      await expect(defaultCall).resolves.toEqual({ merged: true });

      const payload = {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
        method: 'squash',
        commitMessage: 'feat: add forge api tests',
        deleteBranch: true,
      };
      const customCall = service.mergePR('ws-1', 108, payload);
      const reqCustom = httpMock.expectOne('/api/workspaces/ws-1/forge/prs/108/merge');
      expect(reqCustom.request.method).toBe('POST');
      expect(reqCustom.request.body).toEqual(payload);
      reqCustom.flush({ merged: true });
      await expect(customCall).resolves.toEqual({ merged: true });
    });

    it('comments on a pull request via POST', async () => {
      const payload = {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
        body: 'Ready to merge after CI passes.',
      };

      const promise = service.commentPR('ws/1', 108, payload);

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/forge/prs/108/comment');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush({ ok: true });

      await expect(promise).resolves.toEqual({ ok: true });
    });
  });

  describe('pipelines and jobs', () => {
    it('lists pipelines with and without query params', async () => {
      const withoutOpts = service.listPipelines('ws/1');
      const reqWithout = httpMock.expectOne('/api/workspaces/ws%2F1/forge/pipelines');
      expect(reqWithout.request.method).toBe('GET');
      reqWithout.flush({ repo: sampleRepo, pipelines: [samplePipeline] });
      await expect(withoutOpts).resolves.toEqual({ repo: sampleRepo, pipelines: [samplePipeline] });

      const withOpts = service.listPipelines('ws-1', {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
        limit: 10,
      });
      const reqWith = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/pipelines?layerId=core&instanceId=gh-default&repo=Zenit-Hosting-de%2Fzenit-ops&limit=10',
      );
      expect(reqWith.request.method).toBe('GET');
      reqWith.flush({ repo: sampleRepo, pipelines: [samplePipeline] });
      await expect(withOpts).resolves.toEqual({ repo: sampleRepo, pipelines: [samplePipeline] });
    });

    it('gets pipeline logs with URL-encoded pipelineId and optional query params', async () => {
      const withoutOpts = service.getPipelineLogs('ws/1', 'pipe/42');
      const reqWithout = httpMock.expectOne(
        '/api/workspaces/ws%2F1/forge/pipelines/pipe%2F42/logs',
      );
      expect(reqWithout.request.method).toBe('GET');
      reqWithout.flush({ repo: sampleRepo, pipelineId: 'pipe/42', log: 'build ok' });
      await expect(withoutOpts).resolves.toEqual({
        repo: sampleRepo,
        pipelineId: 'pipe/42',
        log: 'build ok',
      });

      const withOpts = service.getPipelineLogs('ws-1', 'pipe/42', {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
      });
      const reqWith = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/pipelines/pipe%2F42/logs?layerId=core&instanceId=gh-default&repo=Zenit-Hosting-de%2Fzenit-ops',
      );
      expect(reqWith.request.method).toBe('GET');
      reqWith.flush({ repo: sampleRepo, pipelineId: 'pipe/42', log: 'build ok' });
      await expect(withOpts).resolves.toEqual({
        repo: sampleRepo,
        pipelineId: 'pipe/42',
        log: 'build ok',
      });
    });

    it('gets job log with URL-encoded jobId and optional query params', async () => {
      const jobLog: ForgeCIJobLog = {
        repo: sampleRepo,
        jobId: 'job/lint check',
        jobName: 'lint',
        stage: 'verify',
        status: 'completed',
        log: 'all checks passed',
        truncated: false,
        provider: 'github',
      };

      const withoutOpts = service.getJobLog('ws/1', 'job/lint check');
      const reqWithout = httpMock.expectOne(
        '/api/workspaces/ws%2F1/forge/pipelines/jobs/job%2Flint%20check/log',
      );
      expect(reqWithout.request.method).toBe('GET');
      reqWithout.flush(jobLog);
      await expect(withoutOpts).resolves.toEqual(jobLog);

      const withOpts = service.getJobLog('ws-1', 'job/lint check', {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
      });
      const reqWith = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/pipelines/jobs/job%2Flint%20check/log?layerId=core&instanceId=gh-default&repo=Zenit-Hosting-de%2Fzenit-ops',
      );
      expect(reqWith.request.method).toBe('GET');
      reqWith.flush(jobLog);
      await expect(withOpts).resolves.toEqual(jobLog);
    });

    it('retries a pipeline with default empty body and explicit payload', async () => {
      const defaultCall = service.retryPipeline('ws/1', 'pipe/42');
      const reqDefault = httpMock.expectOne(
        '/api/workspaces/ws%2F1/forge/pipelines/pipe%2F42/retry',
      );
      expect(reqDefault.request.method).toBe('POST');
      expect(reqDefault.request.body).toEqual({});
      reqDefault.flush({ retried: true });
      await expect(defaultCall).resolves.toEqual({ retried: true });

      const payload = {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
      };
      const customCall = service.retryPipeline('ws-1', 'pipe-900', payload);
      const reqCustom = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines/pipe-900/retry');
      expect(reqCustom.request.method).toBe('POST');
      expect(reqCustom.request.body).toEqual(payload);
      reqCustom.flush({ retried: true });
      await expect(customCall).resolves.toEqual({ retried: true });
    });

    it('cancels a pipeline with default empty body and explicit payload', async () => {
      const response = { canceled: true, pipelineId: 'pipe/42', repo: sampleRepo };

      const defaultCall = service.cancelPipeline('ws/1', 'pipe/42');
      const reqDefault = httpMock.expectOne(
        '/api/workspaces/ws%2F1/forge/pipelines/pipe%2F42/cancel',
      );
      expect(reqDefault.request.method).toBe('POST');
      expect(reqDefault.request.body).toEqual({});
      reqDefault.flush(response);
      await expect(defaultCall).resolves.toEqual(response);

      const payload = {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
      };
      const customCall = service.cancelPipeline('ws-1', 'pipe/42', payload);
      const reqCustom = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines/pipe%2F42/cancel');
      expect(reqCustom.request.method).toBe('POST');
      expect(reqCustom.request.body).toEqual(payload);
      reqCustom.flush(response);
      await expect(customCall).resolves.toEqual(response);
    });

    it('debugs a pipeline with default empty body and explicit payload', async () => {
      const response = { job: { id: 'debug-job-1' }, pipelineId: 'pipe/42', repo: sampleRepo };

      const defaultCall = service.debugPipeline('ws/1', 'pipe/42');
      const reqDefault = httpMock.expectOne(
        '/api/workspaces/ws%2F1/forge/pipelines/pipe%2F42/debug',
      );
      expect(reqDefault.request.method).toBe('POST');
      expect(reqDefault.request.body).toEqual({});
      reqDefault.flush(response);
      await expect(defaultCall).resolves.toEqual(response);

      const payload = {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
      };
      const customCall = service.debugPipeline('ws-1', 'pipe/42', payload);
      const reqCustom = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines/pipe%2F42/debug');
      expect(reqCustom.request.method).toBe('POST');
      expect(reqCustom.request.body).toEqual(payload);
      reqCustom.flush(response);
      await expect(customCall).resolves.toEqual(response);
    });
  });

  describe('releases', () => {
    it('lists releases with and without query params', async () => {
      const withoutOpts = service.listReleases('ws/1');
      const reqWithout = httpMock.expectOne('/api/workspaces/ws%2F1/forge/releases');
      expect(reqWithout.request.method).toBe('GET');
      reqWithout.flush({ repo: sampleRepo, releases: [sampleRelease] });
      await expect(withoutOpts).resolves.toEqual({ repo: sampleRepo, releases: [sampleRelease] });

      const withOpts = service.listReleases('ws-1', {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
        limit: 5,
      });
      const reqWith = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/releases?layerId=core&instanceId=gh-default&repo=Zenit-Hosting-de%2Fzenit-ops&limit=5',
      );
      expect(reqWith.request.method).toBe('GET');
      reqWith.flush({ repo: sampleRepo, releases: [sampleRelease] });
      await expect(withOpts).resolves.toEqual({ repo: sampleRepo, releases: [sampleRelease] });
    });

    it('creates a release via POST', async () => {
      const payload = {
        layerId: 'core',
        instanceId: 'gh-default',
        repo: 'Zenit-Hosting-de/zenit-ops',
        tagName: 'v1.4.0',
        targetRef: 'main',
        name: 'Release 1.4.0',
        body: 'Stability improvements.',
        draft: false,
        prerelease: false,
      };

      const promise = service.createRelease('ws/1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/forge/releases');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush({ release: sampleRelease, repo: sampleRepo });

      await expect(promise).resolves.toEqual({ release: sampleRelease, repo: sampleRepo });
    });
  });

  describe('error propagation', () => {
    it('rejects with HttpErrorResponse when the backend fails', async () => {
      const promise = service.listInstances();

      const req = httpMock.expectOne('/api/forges');
      req.flush(
        { error: 'upstream unavailable' },
        { status: 502, statusText: 'Bad Gateway' },
      );

      await expect(promise).rejects.toBeInstanceOf(HttpErrorResponse);
    });
  });
});
