import { HttpErrorResponse, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { ForgeSyncApiService } from './forge-sync-api.service';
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

function buildMockChangelog(): ChangelogResult {
  return {
    repoPath: '/srv/repos/zenit-ops',
    repoName: 'Zenit-Hosting-de/zenit-ops',
    latestTag: 'v1.4.0',
    nextTag: 'v1.5.0',
    tags: ['v1.4.0', 'v1.3.0'],
    bumpOptions: {
      latestTag: 'v1.4.0',
      recommended: 'v1.5.0',
      patch: 'v1.4.1',
      minor: 'v1.5.0',
      major: 'v2.0.0',
      prerelease: 'v1.5.0-rc.1',
      reason: 'feat commits detected',
    },
    commits: [
      {
        hash: 'abcdef1234567890',
        short: 'abcdef1',
        subject: 'feat: add forge sync status',
        author: 'Kian',
        date: '2026-12-27T10:00:00Z',
      },
    ],
    compareUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops/compare/v1.4.0...v1.5.0',
    markdown: '## v1.5.0\n\n- feat: add forge sync status\n',
    hasChangelogFile: true,
    changelogFilePath: 'CHANGELOG.md',
    existingChangelog: '# Changelog\n',
    breakingCount: 0,
    featureCount: 1,
    fixCount: 0,
    detected: {
      layerId: 'core',
      layerName: 'Core',
      repoPath: '/srv/repos/zenit-ops',
      detected: true,
      provider: 'github',
      instanceId: 'gh-main',
      instanceName: 'GitHub',
      baseUrl: 'https://github.com',
      owner: 'Zenit-Hosting-de',
      repo: 'zenit-ops',
      fullPath: 'Zenit-Hosting-de/zenit-ops',
      remoteUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops.git',
      webUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops',
      hasAuth: true,
    },
  };
}

describe('ForgeSyncApiService', () => {
  let service: ForgeSyncApiService;
  let httpMock: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(ForgeSyncApiService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
  });

  describe('getSyncStatus', () => {
    it('requests sync status without query params and encodes workspaceId', async () => {
      const mockStatus: GitSyncStatus = {
        repoPath: '/srv/repos/zenit-ops',
        isGitRepo: true,
        branch: 'main',
        upstream: 'origin/main',
        ahead: 1,
        behind: 0,
        clean: true,
        dirtyCount: 0,
        remoteName: 'origin',
        remoteUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops.git',
        detected: true,
        provider: 'github',
        instanceId: 'gh-main',
        instanceName: 'GitHub',
        baseUrl: 'https://github.com',
        fullPath: 'Zenit-Hosting-de/zenit-ops',
        webUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops',
        hasToken: true,
        authMode: 'token',
        localBranches: ['main', 'develop'],
        localTags: ['v1.4.0'],
        latestTag: 'v1.4.0',
      };

      const promise = service.getSyncStatus('ws/team alpha');

      const req = httpMock.expectOne('/api/workspaces/ws%2Fteam%20alpha/forge/sync/status');
      expect(req.request.method).toBe('GET');
      req.flush(mockStatus);

      await expect(promise).resolves.toEqual(mockStatus);
    });

    it('includes layerId and instanceId query params when provided', async () => {
      const mockStatus: GitSyncStatus = {
        repoPath: '/srv/repos/api',
        isGitRepo: true,
        branch: 'develop',
        ahead: 0,
        behind: 2,
        clean: false,
        dirtyCount: 3,
        detected: true,
        provider: 'gitlab',
        hasToken: false,
        localBranches: ['develop'],
        localTags: [],
      };

      const promise = service.getSyncStatus('ws-1', {
        layerId: 'layer/backend',
        instanceId: 'gl prod',
      });

      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/sync/status?layerId=layer%2Fbackend&instanceId=gl+prod',
      );
      expect(req.request.method).toBe('GET');
      req.flush(mockStatus);

      await expect(promise).resolves.toEqual(mockStatus);
    });

    it('omits undefined and empty-string query params', async () => {
      const mockStatus: GitSyncStatus = {
        repoPath: '/srv/repos/api',
        isGitRepo: false,
        branch: '',
        ahead: 0,
        behind: 0,
        clean: true,
        dirtyCount: 0,
        detected: false,
        hasToken: false,
        localBranches: [],
        localTags: [],
      };

      const promise = service.getSyncStatus('ws-1', { layerId: '', instanceId: undefined });

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/status');
      expect(req.request.method).toBe('GET');
      req.flush(mockStatus);

      await expect(promise).resolves.toEqual(mockStatus);
    });
  });

  describe('fetch', () => {
    it('posts empty object when request payload is omitted', async () => {
      const mockResult: GitSyncResult = { ok: true, operation: 'fetch' };

      const promise = service.fetch('ws/one');

      const req = httpMock.expectOne('/api/workspaces/ws%2Fone/forge/sync/fetch');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });

    it('posts full fetch payload including layerId', async () => {
      const payload: GitFetchRequest & { layerId?: string } = {
        instanceId: 'gh-main',
        remote: 'origin',
        prune: true,
        tags: true,
        useTokenHttps: false,
        layerId: 'frontend',
      };
      const mockResult: GitSyncResult = {
        ok: true,
        operation: 'fetch',
        remote: 'origin',
        authUsed: 'token',
        instanceId: 'gh-main',
        output: 'Fetched origin',
      };

      const promise = service.fetch('ws-1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/fetch');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });
  });

  describe('pull', () => {
    it('posts empty object when request payload is omitted', async () => {
      const mockResult: GitSyncResult = { ok: true, operation: 'pull' };

      const promise = service.pull('ws two');

      const req = httpMock.expectOne('/api/workspaces/ws%20two/forge/sync/pull');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });

    it('posts full pull payload including layerId', async () => {
      const payload: GitPullRequest & { layerId?: string } = {
        instanceId: 'gl-main',
        remote: 'upstream',
        branch: 'main',
        rebase: true,
        autostash: true,
        useTokenHttps: true,
        layerId: 'backend',
      };
      const mockResult: GitSyncResult = {
        ok: true,
        operation: 'pull',
        branch: 'main',
        remote: 'upstream',
        commitSha: '1234abcd5678',
      };

      const promise = service.pull('ws-1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/pull');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });
  });

  describe('push', () => {
    it('posts empty object when request payload is omitted', async () => {
      const mockResult: GitSyncResult = { ok: true, operation: 'push' };

      const promise = service.push('ws/push');

      const req = httpMock.expectOne('/api/workspaces/ws%2Fpush/forge/sync/push');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });

    it('posts full push payload including layerId', async () => {
      const payload: GitPushRequest & { layerId?: string } = {
        instanceId: 'gh-main',
        remote: 'origin',
        branch: 'feat/sync',
        commitMessage: 'chore: sync changes',
        setUpstream: true,
        pushTags: true,
        forceWithLease: false,
        useTokenHttps: true,
        layerId: 'core',
      };
      const mockResult: GitSyncResult = {
        ok: true,
        operation: 'push',
        branch: 'feat/sync',
        remote: 'origin',
        commitSha: 'fedcba987654',
        authUsed: 'token',
        output: 'Everything pushed',
      };

      const promise = service.push('ws-1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/sync/push');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });
  });

  describe('listBranches', () => {
    it('requests branches without query params and encodes workspaceId', async () => {
      const mockBranches: ForgeBranchesResponse = {
        localBranches: ['main', 'feat/ui'],
        remoteBranches: [{ name: 'main', protected: true, default: true, commitSha: 'abc1234' }],
        currentBranch: 'main',
      };

      const promise = service.listBranches('ws/branches');

      const req = httpMock.expectOne('/api/workspaces/ws%2Fbranches/forge/branches');
      expect(req.request.method).toBe('GET');
      req.flush(mockBranches);

      await expect(promise).resolves.toEqual(mockBranches);
    });

    it('serializes layerId, instanceId, and numeric limit query params', async () => {
      const mockBranches: ForgeBranchesResponse = {
        localBranches: ['main'],
        remoteBranches: [],
        currentBranch: 'main',
      };

      const promise = service.listBranches('ws-1', {
        layerId: 'web',
        instanceId: 'gh-main',
        limit: 25,
      });

      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/branches?layerId=web&instanceId=gh-main&limit=25',
      );
      expect(req.request.method).toBe('GET');
      req.flush(mockBranches);

      await expect(promise).resolves.toEqual(mockBranches);
    });

    it('preserves falsy numeric zero limit while omitting empty strings', async () => {
      const mockBranches: ForgeBranchesResponse = {
        localBranches: [],
        remoteBranches: [],
        currentBranch: '',
      };

      const promise = service.listBranches('ws-1', {
        layerId: '',
        instanceId: undefined,
        limit: 0,
      });

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/branches?limit=0');
      expect(req.request.method).toBe('GET');
      req.flush(mockBranches);

      await expect(promise).resolves.toEqual(mockBranches);
    });
  });

  describe('switchBranch', () => {
    it('posts minimal switch branch payload with encoded workspaceId', async () => {
      const payload: SwitchBranchRequest & { layerId?: string } = { branch: 'main' };
      const mockResult: GitSyncResult = { ok: true, operation: 'switch', branch: 'main' };

      const promise = service.switchBranch('ws switch', payload);

      const req = httpMock.expectOne('/api/workspaces/ws%20switch/forge/branches/switch');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });

    it('posts full switch branch payload with create, startPoint, and layerId', async () => {
      const payload: SwitchBranchRequest & { layerId?: string } = {
        branch: 'release/v1.5',
        create: true,
        startPoint: 'origin/main',
        layerId: 'core',
      };
      const mockResult: GitSyncResult = {
        ok: true,
        operation: 'switch',
        branch: 'release/v1.5',
        output: 'Switched to a new branch',
      };

      const promise = service.switchBranch('ws-1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/branches/switch');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });
  });

  describe('createTag', () => {
    it('posts minimal tag payload with encoded workspaceId', async () => {
      const payload: CreateTagRequest & { layerId?: string } = { tagName: 'v1.4.1' };
      const mockResult: TagResult = {
        ok: true,
        tagName: 'v1.4.1',
        annotated: false,
        pushed: false,
      };

      const promise = service.createTag('ws/tags', payload);

      const req = httpMock.expectOne('/api/workspaces/ws%2Ftags/forge/tags');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });

    it('posts full tag creation payload including layerId', async () => {
      const payload: CreateTagRequest & { layerId?: string } = {
        instanceId: 'gh-main',
        tagName: 'v1.5.0',
        targetRef: 'main',
        message: 'Release v1.5.0',
        annotated: true,
        push: true,
        useTokenHttps: true,
        layerId: 'core',
      };
      const mockResult: TagResult = {
        ok: true,
        tagName: 'v1.5.0',
        targetRef: 'main',
        commitSha: '998877665544',
        annotated: true,
        pushed: true,
        authUsed: 'token',
        output: 'Tag pushed',
      };

      const promise = service.createTag('ws-1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/tags');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });
  });

  describe('generateChangelog', () => {
    it('posts empty object when request payload is omitted', async () => {
      const mockResult = buildMockChangelog();

      const promise = service.generateChangelog('ws/log');

      const req = httpMock.expectOne('/api/workspaces/ws%2Flog/forge/releases/changelog');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });

    it('posts full changelog request payload including layerId', async () => {
      const payload: ChangelogRequest & { layerId?: string } = {
        instanceId: 'gh-main',
        fromTag: 'v1.4.0',
        nextTag: 'v1.5.0',
        bump: 'minor',
        repoName: 'zenit-ops',
        fetchTags: true,
        useTokenHttps: false,
        maxCommits: 100,
        layerId: 'core',
      };
      const mockResult = buildMockChangelog();

      const promise = service.generateChangelog('ws-1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/changelog');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });
  });

  describe('getUnifiedReleasePlan', () => {
    it('requests unified release plan without query params and encodes workspaceId', async () => {
      const mockPlan: UnifiedReleasePlan = {
        workspaceId: 'ws/plan',
        workspaceName: 'Zenit Ops',
        repoPath: '/srv/repos/zenit-ops',
        branch: 'main',
        dirtyCount: 0,
        changelog: buildMockChangelog(),
        checklist: [{ id: 'tests', label: 'Run tests', done: true }],
        remoteReleases: [
          {
            id: 'rel-1',
            tagName: 'v1.4.0',
            name: 'Release v1.4.0',
            url: 'https://github.com/Zenit-Hosting-de/zenit-ops/releases/tag/v1.4.0',
            provider: 'github',
            publishedAt: '2026-12-01T12:00:00Z',
          },
        ],
      };

      const promise = service.getUnifiedReleasePlan('ws/plan');

      const req = httpMock.expectOne('/api/workspaces/ws%2Fplan/forge/releases/plan');
      expect(req.request.method).toBe('GET');
      req.flush(mockPlan);

      await expect(promise).resolves.toEqual(mockPlan);
    });

    it('serializes layerId, instanceId, fetchTags, and bump query params', async () => {
      const mockPlan: UnifiedReleasePlan = {
        workspaceId: 'ws-1',
        workspaceName: 'Zenit Ops',
        layerId: 'core',
        repoPath: '/srv/repos/zenit-ops',
        branch: 'main',
        dirtyCount: 1,
        changelog: buildMockChangelog(),
        checklist: [],
        remoteReleases: [],
      };

      const promise = service.getUnifiedReleasePlan('ws-1', {
        layerId: 'core',
        instanceId: 'gh-main',
        fetchTags: true,
        bump: 'minor',
      });

      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/forge/releases/plan?layerId=core&instanceId=gh-main&fetchTags=true&bump=minor',
      );
      expect(req.request.method).toBe('GET');
      req.flush(mockPlan);

      await expect(promise).resolves.toEqual(mockPlan);
    });

    it('preserves boolean false for fetchTags while omitting empty string params', async () => {
      const mockPlan: UnifiedReleasePlan = {
        workspaceId: 'ws-1',
        workspaceName: 'Zenit Ops',
        repoPath: '/srv/repos/zenit-ops',
        branch: 'main',
        dirtyCount: 0,
        changelog: buildMockChangelog(),
        checklist: [],
        remoteReleases: [],
        remoteReleasesError: 'rate limited',
      };

      const promise = service.getUnifiedReleasePlan('ws-1', {
        layerId: '',
        instanceId: undefined,
        fetchTags: false,
        bump: '',
      });

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/plan?fetchTags=false');
      expect(req.request.method).toBe('GET');
      req.flush(mockPlan);

      await expect(promise).resolves.toEqual(mockPlan);
    });
  });

  describe('publishRelease', () => {
    it('posts full publish release payload with encoded workspaceId', async () => {
      const payload: PublishReleaseRequest & { layerId?: string } = {
        instanceId: 'gh-main',
        repo: 'Zenit-Hosting-de/zenit-ops',
        tagName: 'v1.5.0',
        targetRef: 'main',
        name: 'Zenit Ops v1.5.0',
        body: 'Release notes for v1.5.0',
        draft: false,
        prerelease: false,
        writeChangelogFile: true,
        commitChangelog: true,
        commitMessage: 'chore(release): v1.5.0',
        pushBranch: true,
        createTag: true,
        tagMessage: 'Release v1.5.0',
        pushTag: true,
        publishForgeRelease: true,
        useTokenHttps: true,
        layerId: 'core',
      };
      const mockResult: PublishReleaseResult = {
        ok: true,
        tagName: 'v1.5.0',
        releaseName: 'Zenit Ops v1.5.0',
        branch: 'main',
        commitSha: '112233445566',
        changelogWritten: true,
        pushedBranch: true,
        createdTag: true,
        pushedTag: true,
        authUsed: 'token',
        release: {
          id: 'rel-2',
          tagName: 'v1.5.0',
          name: 'Zenit Ops v1.5.0',
          url: 'https://github.com/Zenit-Hosting-de/zenit-ops/releases/tag/v1.5.0',
          provider: 'github',
        },
        webUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops/releases/tag/v1.5.0',
        steps: [{ step: 'tag', status: 'ok', message: 'Created v1.5.0' }],
      };

      const promise = service.publishRelease('ws/rel 1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws%2Frel%201/forge/releases/publish');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });
  });

  describe('runReleasePreflight', () => {
    it('posts empty object when request payload is omitted', async () => {
      const mockResult: ReleasePreflightResult = {
        ok: true,
        ready: true,
        verdict: 'READY',
        checks: [{ name: 'Clean working tree', status: 'pass' }],
      };

      const promise = service.runReleasePreflight('ws/pre');

      const req = httpMock.expectOne('/api/workspaces/ws%2Fpre/forge/releases/preflight');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });

    it('posts full preflight payload', async () => {
      const payload: ReleasePreflightRequest = {
        layerId: 'core',
        targetRef: 'main',
        tag: 'v1.5.0',
      };
      const mockResult: ReleasePreflightResult = {
        ok: true,
        ready: true,
        score: 96,
        readinessScore: 96,
        verdict: 'READY',
        summary: 'All checks passed',
        checks: [
          { id: 'ci', name: 'CI Pipeline', status: 'pass', message: 'Green', detail: '6/6 gates' },
        ],
        mergedPRs: [{ number: 42, title: 'feat: sync panel', author: 'kian' }],
        completedTasks: [{ id: 'task-1', title: 'Update docs', status: 'done' }],
        commitCount: 12,
        targetRef: 'main',
        tag: 'v1.5.0',
      };

      const promise = service.runReleasePreflight('ws-1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/preflight');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });
  });

  describe('launchAIReleasePlan', () => {
    it('posts empty object when request payload is omitted', async () => {
      const mockResult: AIReleasePlanResult = {
        ok: true,
        jobId: 'job-101',
        message: 'Release plan queued',
      };

      const promise = service.launchAIReleasePlan('ws/ai');

      const req = httpMock.expectOne('/api/workspaces/ws%2Fai/forge/releases/ai-plan');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });

    it('posts full AI release plan payload', async () => {
      const payload: AIReleasePlanRequest = {
        layerId: 'core',
        targetTag: 'v1.5.0',
        provider: 'claude',
        model: 'claude-sonnet-4',
        instructions: 'Highlight breaking migrations first.',
      };
      const mockResult: AIReleasePlanResult = {
        ok: true,
        job: { id: 'job-202', status: 'running', provider: 'claude', model: 'claude-sonnet-4' },
        jobId: 'job-202',
        message: 'Started',
      };

      const promise = service.launchAIReleasePlan('ws-1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/releases/ai-plan');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResult);

      await expect(promise).resolves.toEqual(mockResult);
    });
  });

  describe('error propagation', () => {
    it('rejects the promise when an HTTP request fails', async () => {
      const promise = service.push('ws-err', { remote: 'origin' });

      const req = httpMock.expectOne('/api/workspaces/ws-err/forge/sync/push');
      expect(req.request.method).toBe('POST');
      req.flush({ error: 'push rejected' }, { status: 500, statusText: 'Internal Server Error' });

      await expect(promise).rejects.toBeInstanceOf(HttpErrorResponse);
    });
  });
});
