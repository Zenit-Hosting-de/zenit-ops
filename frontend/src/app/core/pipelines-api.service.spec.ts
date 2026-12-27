import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ContextOptions, HarnessResult, Job, WorkspaceRuntimeState } from './models';
import { PipelinesApiService } from './pipelines-api.service';
import type {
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

describe('PipelinesApiService', () => {
  let service: PipelinesApiService;
  let httpMock: HttpTestingController;

  const sampleLayer: LayerConfig = {
    id: 'backend',
    name: 'Backend API',
    role: 'backend',
    path: '/repos/backend',
    triggers: ['contract'],
    canRequest: ['frontend'],
    requireApproval: false,
    maxHops: 3,
  };

  const sampleRun: PipelineRun = {
    id: 'run-1',
    workspaceId: 'ws-main',
    ticket: 'OPS-42 Add health endpoint',
    startLayer: 'backend',
    status: 'RUNNING',
    useWorktrees: true,
    hopCount: 0,
    maxHops: 4,
    autoRetry: true,
    createdAt: '2026-12-27T10:00:00Z',
    updatedAt: '2026-12-27T10:01:00Z',
    layerOrder: ['backend'],
    layers: {},
    history: [],
  };

  const samplePolicy: PRReviewPolicy = {
    autoReviewPipelinePrs: true,
    autoReviewExternalPrs: false,
    provider: 'claude',
    model: 'sonnet',
    effort: 'medium',
    postComment: true,
    autoApproveIfClean: false,
    extraInstructions: 'Check error handling.',
  };

  const sampleReviewReport: PRReviewReport = {
    id: 'rev-1',
    workspaceId: 'ws-main',
    layerId: 'backend',
    layerName: 'Backend API',
    forgeProvider: 'github',
    repoFullPath: 'Zenit-Hosting-de/zenit-ops',
    prNumber: 17,
    prTitle: 'feat: add pipeline tests',
    prUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops/pull/17',
    source: 'pipeline',
    reviewProvider: 'claude',
    verdict: 'PASS',
    summary: 'All checks look clean.',
    findings: [],
    criticalCount: 0,
    warningCount: 0,
    postedToForge: true,
    durationSec: 12,
    reviewedAt: '2026-12-27T11:00:00Z',
  };

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(PipelinesApiService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
  });

  describe('layers', () => {
    it('gets layers with URL-encoded workspaceId', async () => {
      const promise = service.getLayers('ws/alpha beta');

      const req = httpMock.expectOne('/api/workspaces/ws%2Falpha%20beta/layers');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      req.flush({ layers: [sampleLayer] });

      const result = await promise;
      expect(result).toEqual({ layers: [sampleLayer] });
    });

    it('updates layers via PUT with layers payload', async () => {
      const promise = service.setLayers('ws/alpha beta', [sampleLayer]);

      const req = httpMock.expectOne('/api/workspaces/ws%2Falpha%20beta/layers');
      expect(req.request.method).toBe('PUT');
      expect(req.request.body).toEqual({ layers: [sampleLayer] });
      req.flush({ layers: [sampleLayer] });

      const result = await promise;
      expect(result).toEqual({ layers: [sampleLayer] });
    });

    it('sets up layer harness via POST with empty body and encoded IDs', async () => {
      const harness: HarnessResult = {
        workspacePath: '/repos/backend',
        created: ['.agent/AGENTS.md'],
        updated: [],
        skipped: [],
        claudeProtected: true,
      };

      const promise = service.setupLayerHarness('ws/1', 'layer:api/v1');

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/layers/layer%3Aapi%2Fv1/harness');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(harness);

      const result = await promise;
      expect(result).toEqual(harness);
    });

    it('runs a layer job with full payload including context options', async () => {
      const context: ContextOptions = {
        includePolicies: true,
        includeMemory: true,
        includeGraph: false,
        includeSSH: false,
      };
      const payload = {
        provider: 'claude',
        model: 'sonnet',
        effort: 'high',
        mode: 'implement',
        prompt: 'Add endpoint',
        context,
      };
      const job: Job = {
        id: 'job-1',
        workspaceId: 'ws-main',
        workspacePath: '/repos/backend',
        provider: 'claude',
        agentName: 'backend-engineer',
        mode: 'implement',
        prompt: 'Add endpoint',
        status: 'QUEUED',
        createdAt: '2026-12-27T10:00:00Z',
      };
      const runtime: WorkspaceRuntimeState = {
        workspaceId: 'ws-main',
        status: 'RUNNING',
        activeJob: job,
        queue: [],
      };

      const promise = service.runLayerJob('ws/1', 'layer:api', payload);

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/layers/layer%3Aapi/run');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush({ job, layer: sampleLayer, runtime });

      const result = await promise;
      expect(result).toEqual({ job, layer: sampleLayer, runtime });
    });

    it('runs a layer job with minimal required payload fields', async () => {
      const payload = { mode: 'review', prompt: 'Check diff' };
      const job: Job = {
        id: 'job-2',
        workspaceId: 'ws-main',
        workspacePath: '/repos/backend',
        provider: 'codex',
        agentName: 'reviewer',
        mode: 'review',
        prompt: 'Check diff',
        status: 'RUNNING',
        createdAt: '2026-12-27T10:05:00Z',
      };
      const runtime: WorkspaceRuntimeState = {
        workspaceId: 'ws-main',
        status: 'RUNNING',
        queue: [],
      };

      const promise = service.runLayerJob('ws-main', 'backend', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-main/layers/backend/run');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush({ job, layer: sampleLayer, runtime });

      const result = await promise;
      expect(result).toEqual({ job, layer: sampleLayer, runtime });
    });
  });

  describe('pipeline discovery and start', () => {
    it('lists pipeline runs for an encoded workspaceId', async () => {
      const promise = service.listPipelineRuns('ws/main 1');

      const req = httpMock.expectOne('/api/workspaces/ws%2Fmain%201/pipeline/runs');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      req.flush({ runs: [sampleRun] });

      const result = await promise;
      expect(result).toEqual({ runs: [sampleRun] });
    });

    it('pre-plans a pipeline via POST with ticket payload', async () => {
      const plan: OrchestratorPlan = {
        mode: 'direct',
        rationale: 'Backend only change',
        selectedLayers: ['backend'],
        tasks: { backend: { layerId: 'backend', subtaskPrompt: 'Add endpoint' } },
        generatedAt: '2026-12-27T10:00:00Z',
      };

      const promise = service.prePlanPipeline('ws/main', 'OPS-100');

      const req = httpMock.expectOne('/api/workspaces/ws%2Fmain/pipeline/preplan');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ ticket: 'OPS-100' });
      req.flush({ plan });

      const result = await promise;
      expect(result).toEqual({ plan });
    });

    it('starts a pipeline with all optional fields', async () => {
      const payload = {
        startLayer: 'backend',
        ticket: 'OPS-101',
        autoRetry: true,
        useWorktrees: true,
        autoPlan: true,
        enableVerifier: true,
        verifierAgent: 'code-quality',
        strictOutcome: true,
        autoCreatePRs: true,
        autoPRDraft: false,
        autoMergeToDevelop: true,
        autoMergeTargetBranch: 'develop',
        protectedBranches: ['main', 'release'],
        maxVerifierFixLoops: 2,
        maxCostUsd: 5,
        timeoutSec: 900,
      };

      const promise = service.startPipeline('ws/main', payload);

      const req = httpMock.expectOne('/api/workspaces/ws%2Fmain/pipeline/start');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush({ run: sampleRun });

      const result = await promise;
      expect(result).toEqual({ run: sampleRun });
    });

    it('starts a pipeline with minimal required fields', async () => {
      const payload = {
        startLayer: 'frontend',
        ticket: 'OPS-102',
        autoRetry: false,
      };

      const promise = service.startPipeline('ws-main', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-main/pipeline/start');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush({ run: sampleRun });

      const result = await promise;
      expect(result).toEqual({ run: sampleRun });
    });
  });

  describe('pipeline lifecycle actions', () => {
    it('approves pipeline omitting layerId when blank or whitespace', async () => {
      const promise = service.approvePipeline('ws/1', 'run/1', true, 'looks good', '   ');

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/pipeline/run%2F1/approve');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ approved: true, reason: 'looks good' });
      expect('layerId' in (req.request.body as Record<string, unknown>)).toBe(false);
      req.flush({ run: sampleRun });

      const result = await promise;
      expect(result).toEqual({ run: sampleRun });
    });

    it('approves pipeline using default reason and omitted layerId', async () => {
      const promise = service.approvePipeline('ws-main', 'run-1', false);

      const req = httpMock.expectOne('/api/workspaces/ws-main/pipeline/run-1/approve');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ approved: false, reason: '' });
      req.flush({ run: sampleRun });

      const result = await promise;
      expect(result).toEqual({ run: sampleRun });
    });

    it('approves pipeline including trimmed layerId when provided', async () => {
      const promise = service.approvePipeline('ws-main', 'run-1', true, 'approved', '  backend  ');

      const req = httpMock.expectOne('/api/workspaces/ws-main/pipeline/run-1/approve');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        approved: true,
        reason: 'approved',
        layerId: 'backend',
      });
      req.flush({ run: sampleRun });

      const result = await promise;
      expect(result).toEqual({ run: sampleRun });
    });

    it('responds to a blocked pipeline layer via POST', async () => {
      const promise = service.respondPipeline('ws/1', 'run/2', 'backend', 'Use PostgreSQL');

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/pipeline/run%2F2/respond');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ layerId: 'backend', answer: 'Use PostgreSQL' });
      req.flush({ run: sampleRun });

      const result = await promise;
      expect(result).toEqual({ run: sampleRun });
    });

    it('retries pipeline with default arguments omitting optional fields', async () => {
      const promise = service.retryPipeline('ws/1', 'run/3');

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/pipeline/run%2F3/retry');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ layerId: '' });
      req.flush({ run: sampleRun });

      const result = await promise;
      expect(result).toEqual({ run: sampleRun });
    });

    it('retries pipeline omitting whitespace-only note and opts strings', async () => {
      const promise = service.retryPipeline('ws-main', 'run-3', 'backend', '   ', {
        provider: '  ',
        model: '\t',
        effort: '',
      });

      const req = httpMock.expectOne('/api/workspaces/ws-main/pipeline/run-3/retry');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ layerId: 'backend' });
      req.flush({ run: sampleRun });

      const result = await promise;
      expect(result).toEqual({ run: sampleRun });
    });

    it('retries pipeline trimming note and opts strings while preserving boolean false', async () => {
      const promise = service.retryPipeline('ws-main', 'run-3', 'backend', '  re-run unit tests  ', {
        layerOnly: false,
        allFailed: true,
        provider: ' claude ',
        model: ' opus ',
        effort: ' high ',
      });

      const req = httpMock.expectOne('/api/workspaces/ws-main/pipeline/run-3/retry');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        layerId: 'backend',
        note: 're-run unit tests',
        layerOnly: false,
        allFailed: true,
        provider: 'claude',
        model: 'opus',
        effort: 'high',
      });
      req.flush({ run: sampleRun });

      const result = await promise;
      expect(result).toEqual({ run: sampleRun });
    });

    it('retries pipeline hook with default and explicit layerId', async () => {
      const defaultPromise = service.retryPipelineHook('ws/1', 'run/4');
      const defaultReq = httpMock.expectOne('/api/workspaces/ws%2F1/pipeline/run%2F4/retry-hook');
      expect(defaultReq.request.method).toBe('POST');
      expect(defaultReq.request.body).toEqual({ layerId: '' });
      defaultReq.flush({ run: sampleRun });
      expect(await defaultPromise).toEqual({ run: sampleRun });

      const layerPromise = service.retryPipelineHook('ws-main', 'run-4', 'backend');
      const layerReq = httpMock.expectOne('/api/workspaces/ws-main/pipeline/run-4/retry-hook');
      expect(layerReq.request.method).toBe('POST');
      expect(layerReq.request.body).toEqual({ layerId: 'backend' });
      layerReq.flush({ run: sampleRun });
      expect(await layerPromise).toEqual({ run: sampleRun });
    });

    it('skips pipeline hook with default and explicit layerId', async () => {
      const defaultPromise = service.skipPipelineHook('ws/1', 'run/5');
      const defaultReq = httpMock.expectOne('/api/workspaces/ws%2F1/pipeline/run%2F5/skip-hook');
      expect(defaultReq.request.method).toBe('POST');
      expect(defaultReq.request.body).toEqual({ layerId: '' });
      defaultReq.flush({ run: sampleRun });
      expect(await defaultPromise).toEqual({ run: sampleRun });

      const layerPromise = service.skipPipelineHook('ws-main', 'run-5', 'frontend');
      const layerReq = httpMock.expectOne('/api/workspaces/ws-main/pipeline/run-5/skip-hook');
      expect(layerReq.request.method).toBe('POST');
      expect(layerReq.request.body).toEqual({ layerId: 'frontend' });
      layerReq.flush({ run: sampleRun });
      expect(await layerPromise).toEqual({ run: sampleRun });
    });

    it('clones pipeline with empty object default and with overrides', async () => {
      const defaultPromise = service.clonePipeline('ws/1', 'run/6');
      const defaultReq = httpMock.expectOne('/api/workspaces/ws%2F1/pipeline/run%2F6/clone');
      expect(defaultReq.request.method).toBe('POST');
      expect(defaultReq.request.body).toEqual({});
      defaultReq.flush({ run: sampleRun });
      expect(await defaultPromise).toEqual({ run: sampleRun });

      const overrides = {
        ticket: 'OPS-200',
        startLayer: 'frontend',
        autoRetry: false,
        useWorktrees: true,
        autoPlan: false,
        enableVerifier: true,
        verifierAgent: 'security-auditor',
        strictOutcome: false,
        autoCreatePRs: true,
        autoPRDraft: true,
        autoMergeToDevelop: false,
        autoMergeTargetBranch: 'develop',
        protectedBranches: ['main'],
        maxVerifierFixLoops: 1,
        maxCostUsd: 3.5,
        timeoutSec: 600,
      };
      const overridePromise = service.clonePipeline('ws-main', 'run-6', overrides);
      const overrideReq = httpMock.expectOne('/api/workspaces/ws-main/pipeline/run-6/clone');
      expect(overrideReq.request.method).toBe('POST');
      expect(overrideReq.request.body).toEqual(overrides);
      overrideReq.flush({ run: sampleRun });
      expect(await overridePromise).toEqual({ run: sampleRun });
    });

    it('deletes a pipeline run via DELETE', async () => {
      const promise = service.deletePipelineRun('ws/1', 'run/del 7');

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/pipeline/run%2Fdel%207');
      expect(req.request.method).toBe('DELETE');
      expect(req.request.params.keys()).toEqual([]);
      req.flush({ deleted: 'run/del 7' });

      const result = await promise;
      expect(result).toEqual({ deleted: 'run/del 7' });
    });

    it('merges pipeline worktrees with default and explicit arguments', async () => {
      const mergeResponse: PipelineMergeResponse = {
        runId: 'run-8',
        mergedCount: 1,
        results: [
          {
            layerId: 'backend',
            layerName: 'Backend API',
            repoPath: '/repos/backend',
            sourceBranch: 'feat/ops-42',
            merged: true,
            commitSha: 'abc1234',
          },
        ],
      };

      const defaultPromise = service.mergePipelineWorktrees('ws/1', 'run/8');
      const defaultReq = httpMock.expectOne('/api/workspaces/ws%2F1/pipeline/run%2F8/merge');
      expect(defaultReq.request.method).toBe('POST');
      expect(defaultReq.request.body).toEqual({ strategy: 'merge', cleanupAfterMerge: false });
      defaultReq.flush(mergeResponse);
      expect(await defaultPromise).toEqual(mergeResponse);

      const customPromise = service.mergePipelineWorktrees('ws-main', 'run-8', 'squash', true);
      const customReq = httpMock.expectOne('/api/workspaces/ws-main/pipeline/run-8/merge');
      expect(customReq.request.method).toBe('POST');
      expect(customReq.request.body).toEqual({ strategy: 'squash', cleanupAfterMerge: true });
      customReq.flush(mergeResponse);
      expect(await customPromise).toEqual(mergeResponse);
    });

    it('gets pipeline artifacts via GET', async () => {
      const response: PipelineArtifactsResponse = {
        runId: 'run-9',
        workspaceId: 'ws-main',
        artifacts: [{ name: 'plan.json', kind: 'plan', layerId: 'backend' }],
      };

      const promise = service.getPipelineArtifacts('ws/1', 'run/9');

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/pipeline/run%2F9/artifacts');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('gets pipeline live snapshot via GET', async () => {
      const snapshot: PipelineLiveSnapshot = {
        runId: 'run-10',
        workspaceId: 'ws-main',
        status: 'RUNNING',
        runCostUsd: 0.42,
        updatedAt: '2026-12-27T10:15:00Z',
        layers: [],
        recentEvents: [],
      };

      const promise = service.getPipelineLive('ws/1', 'run/10');

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/pipeline/run%2F10/live');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      req.flush(snapshot);

      const result = await promise;
      expect(result).toEqual(snapshot);
    });

    it('aborts a pipeline run via POST with empty body', async () => {
      const promise = service.abortPipeline('ws/1', 'run/11');

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/pipeline/run%2F11/abort');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush({ run: sampleRun });

      const result = await promise;
      expect(result).toEqual({ run: sampleRun });
    });

    it('gets pipeline review via GET', async () => {
      const review: PipelineReview = {
        runId: 'run-12',
        workspaceId: 'ws-main',
        ticket: 'OPS-42',
        layers: [],
        changedRepos: 0,
      };

      const promise = service.getPipelineReview('ws/1', 'run/12');

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/pipeline/run%2F12/review');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      req.flush(review);

      const result = await promise;
      expect(result).toEqual(review);
    });

    it('creates linked PRs with default empty body and explicit payload', async () => {
      const prResult: LinkedPRsResult = {
        runId: 'run-13',
        dryRun: true,
        results: [
          {
            layerId: 'backend',
            repoPath: '/repos/backend',
            branch: 'feat/ops-42',
            created: false,
            skipped: true,
          },
        ],
      };

      const defaultPromise = service.createLinkedPRs('ws/1', 'run/13');
      const defaultReq = httpMock.expectOne('/api/workspaces/ws%2F1/pipeline/run%2F13/prs');
      expect(defaultReq.request.method).toBe('POST');
      expect(defaultReq.request.body).toEqual({});
      defaultReq.flush(prResult);
      expect(await defaultPromise).toEqual(prResult);

      const payload = {
        titlePrefix: '[OPS-42]',
        draft: true,
        layerIds: ['backend'],
        dryRun: true,
        autoMergeWhenGreen: false,
      };
      const payloadPromise = service.createLinkedPRs('ws-main', 'run-13', payload);
      const payloadReq = httpMock.expectOne('/api/workspaces/ws-main/pipeline/run-13/prs');
      expect(payloadReq.request.method).toBe('POST');
      expect(payloadReq.request.body).toEqual(payload);
      payloadReq.flush(prResult);
      expect(await payloadPromise).toEqual(prResult);
    });

    it('deploys pipeline run with default empty body and explicit options', async () => {
      const deployResponse: PipelineDeployResponse = {
        runId: 'run-14',
        dryRun: false,
        allOk: true,
        results: [
          {
            layerId: 'backend',
            layerName: 'Backend API',
            mode: 'ssh',
            status: 'deployed',
          },
        ],
      };

      const defaultPromise = service.deployPipelineRun('ws/1', 'run/14');
      const defaultReq = httpMock.expectOne('/api/workspaces/ws%2F1/pipeline/run%2F14/deploy');
      expect(defaultReq.request.method).toBe('POST');
      expect(defaultReq.request.body).toEqual({});
      defaultReq.flush(deployResponse);
      expect(await defaultPromise).toEqual(deployResponse);

      const opts = {
        layerIds: ['backend'],
        environment: 'staging',
        releaseTag: 'v1.2.3',
        dryRun: true,
        skipWaitForMerge: true,
        async: true,
      };
      const optsPromise = service.deployPipelineRun('ws-main', 'run-14', opts);
      const optsReq = httpMock.expectOne('/api/workspaces/ws-main/pipeline/run-14/deploy');
      expect(optsReq.request.method).toBe('POST');
      expect(optsReq.request.body).toEqual(opts);
      optsReq.flush(deployResponse);
      expect(await optsPromise).toEqual(deployResponse);
    });

    it('cleans up pipeline worktrees via POST with empty body', async () => {
      const promise = service.cleanupPipelineWorktrees('ws/1', 'run/15');

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/pipeline/run%2F15/cleanup');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush({ removed: 2 });

      const result = await promise;
      expect(result).toEqual({ removed: 2 });
    });

    it('propagates HTTP error responses as rejected promises', async () => {
      const promise = service.abortPipeline('ws-main', 'missing-run');

      const req = httpMock.expectOne('/api/workspaces/ws-main/pipeline/missing-run/abort');
      req.flush({ error: 'not found' }, { status: 404, statusText: 'Not Found' });

      await expect(promise).rejects.toMatchObject({ status: 404 });
    });
  });

  describe('PR review configuration and runs', () => {
    it('gets global PR review config', async () => {
      const response = { global: samplePolicy, effective: samplePolicy };

      const promise = service.getGlobalPRReviewConfig();

      const req = httpMock.expectOne('/api/settings/pr-review');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('updates global PR review config via PUT', async () => {
      const response = { global: samplePolicy, effective: samplePolicy };

      const promise = service.updateGlobalPRReviewConfig(samplePolicy);

      const req = httpMock.expectOne('/api/settings/pr-review');
      expect(req.request.method).toBe('PUT');
      expect(req.request.body).toEqual(samplePolicy);
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('gets workspace PR review config with encoded workspaceId', async () => {
      const response: WorkspacePRReviewConfigResponse = {
        global: samplePolicy,
        override: null,
        hasOverride: false,
        effective: samplePolicy,
      };

      const promise = service.getWorkspacePRReviewConfig('ws/alpha 2');

      const req = httpMock.expectOne('/api/workspaces/ws%2Falpha%202/pr-review/config');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('updates workspace PR review config for clearOverride and policy payloads', async () => {
      const clearedResponse: WorkspacePRReviewConfigResponse = {
        global: samplePolicy,
        override: null,
        hasOverride: false,
        effective: samplePolicy,
      };
      const overrideResponse: WorkspacePRReviewConfigResponse = {
        global: samplePolicy,
        override: samplePolicy,
        hasOverride: true,
        effective: samplePolicy,
      };

      const clearPromise = service.updateWorkspacePRReviewConfig('ws/1', { clearOverride: true });
      const clearReq = httpMock.expectOne('/api/workspaces/ws%2F1/pr-review/config');
      expect(clearReq.request.method).toBe('PUT');
      expect(clearReq.request.body).toEqual({ clearOverride: true });
      clearReq.flush(clearedResponse);
      expect(await clearPromise).toEqual(clearedResponse);

      const policyPromise = service.updateWorkspacePRReviewConfig('ws-main', {
        policy: samplePolicy,
      });
      const policyReq = httpMock.expectOne('/api/workspaces/ws-main/pr-review/config');
      expect(policyReq.request.method).toBe('PUT');
      expect(policyReq.request.body).toEqual({ policy: samplePolicy });
      policyReq.flush(overrideResponse);
      expect(await policyPromise).toEqual(overrideResponse);
    });

    it('lists open PRs for a workspace', async () => {
      const openPR: WorkspaceOpenPR = {
        number: 17,
        title: 'feat: add pipeline tests',
        state: 'open',
        draft: false,
        sourceBranch: 'feat/tests',
        targetBranch: 'main',
        url: 'https://github.com/Zenit-Hosting-de/zenit-ops/pull/17',
        provider: 'github',
        repoFullPath: 'Zenit-Hosting-de/zenit-ops',
        isPipelinePr: true,
        isExternal: false,
        needsReReview: false,
      };

      const promise = service.listWorkspaceOpenPRs('ws/open prs');

      const req = httpMock.expectOne('/api/workspaces/ws%2Fopen%20prs/pr-review/open');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      req.flush({ prs: [openPR], effective: samplePolicy });

      const result = await promise;
      expect(result).toEqual({ prs: [openPR], effective: samplePolicy });
    });

    it('lists workspace PR review history', async () => {
      const promise = service.listWorkspacePRReviews('ws/history');

      const req = httpMock.expectOne('/api/workspaces/ws%2Fhistory/pr-review/history');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      req.flush({ reviews: [sampleReviewReport] });

      const result = await promise;
      expect(result).toEqual({ reviews: [sampleReviewReport] });
    });

    it('runs a single workspace PR review with full payload', async () => {
      const body = {
        layerId: 'backend',
        repoPath: '/repos/backend',
        instanceId: 'gh-default',
        repoFullPath: 'Zenit-Hosting-de/zenit-ops',
        prNumber: 17,
        source: 'pipeline',
        provider: 'claude',
        model: 'sonnet',
        effort: 'medium',
        postComment: true,
        autoApprove: false,
      };

      const promise = service.runWorkspacePRReview('ws/1', body);

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/pr-review/run');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(body);
      req.flush({ review: sampleReviewReport });

      const result = await promise;
      expect(result).toEqual({ review: sampleReviewReport });
    });

    it('runs batch PR review for a workspace', async () => {
      const body = {
        onlyExternal: true,
        onlyUnreviewed: true,
        layerId: 'backend',
        maxCount: 5,
      };
      const response: BatchPRReviewResult = {
        reviewed: 1,
        skipped: 2,
        failed: 0,
        reports: [sampleReviewReport],
      };

      const promise = service.runWorkspaceBatchPRReview('ws/1', body);

      const req = httpMock.expectOne('/api/workspaces/ws%2F1/pr-review/run-all');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(body);
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });
  });
});
