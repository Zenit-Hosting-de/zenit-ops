import { HttpErrorResponse, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { AutopilotApiService } from './autopilot-api.service';
import type {
  AutopilotConfig,
  AutopilotSnapshot,
  CreateGoalRequest,
  CreateGoalResponse,
  DecomposeGoalResponse,
  Goal,
  GoalStartResponse,
  MultiRepoReleasePlan,
  TickResult,
} from './autopilot.models';
import type { PipelineRun, ProjectTask } from './models';

function buildConfig(overrides: Partial<AutopilotConfig> = {}): AutopilotConfig {
  return {
    enabled: true,
    maxConcurrentPipelines: 2,
    autoCreatePRs: true,
    autoPRDraft: false,
    autoMergeToDevelop: false,
    autoMergeTargetBranch: 'develop',
    protectedBranches: ['main', 'develop'],
    useWorktrees: true,
    enableVerifier: true,
    maxVerifierFixLoops: 2,
    autoPlan: true,
    defaultStartLayer: 'backend',
    pauseOnFailure: false,
    lastTickAt: '2026-12-27T12:00:00Z',
    lastAction: 'tick completed',
    ...overrides,
  };
}

function buildGoal(overrides: Partial<Goal> = {}): Goal {
  return {
    id: 'goal-1',
    workspaceId: 'ws-1',
    title: 'Ship autopilot tests',
    description: 'Cover every API method',
    status: 'draft',
    priority: 'high',
    targetLayers: ['frontend', 'backend'],
    targetReleaseTag: 'v1.2.0',
    autoCreatePRs: true,
    autoPRDraft: false,
    useWorktrees: true,
    enableVerifier: true,
    maxVerifierFixLoops: 2,
    autoPlan: true,
    progress: {
      totalTasks: 2,
      completedTasks: 1,
      inProgressTasks: 1,
      reviewTasks: 0,
      backlogTasks: 0,
      percent: 50,
    },
    createdAt: '2026-12-27T10:00:00Z',
    updatedAt: '2026-12-27T11:00:00Z',
    ...overrides,
  };
}

function buildTask(overrides: Partial<ProjectTask> = {}): ProjectTask {
  return {
    id: 'task-1',
    workspaceId: 'ws-1',
    title: 'Add unit tests',
    description: 'Verify URL encoding and request payloads',
    status: 'backlog',
    priority: 'medium',
    targetLayer: 'frontend',
    tags: ['tests', 'core'],
    goalId: 'goal-1',
    createdAt: '2026-12-27T10:05:00Z',
    updatedAt: '2026-12-27T10:05:00Z',
    ...overrides,
  };
}

function buildTickResult(overrides: Partial<TickResult> = {}): TickResult {
  return {
    workspaceId: 'ws-1',
    started: ['task-1'],
    runIds: ['run-1'],
    activeRuns: 1,
    queuedTasks: 0,
    message: 'Started 1 task',
    ...overrides,
  };
}

function buildPipelineRun(overrides: Partial<PipelineRun> = {}): PipelineRun {
  return {
    id: 'run-1',
    workspaceId: 'ws-1',
    ticket: 'TASK-42',
    startLayer: 'backend',
    status: 'RUNNING',
    useWorktrees: true,
    hopCount: 1,
    maxHops: 4,
    autoRetry: true,
    createdAt: '2026-12-27T09:00:00Z',
    updatedAt: '2026-12-27T12:00:00Z',
    layerOrder: ['backend', 'frontend'],
    layers: {
      backend: {
        layerId: 'backend',
        layerName: 'Backend',
        status: 'RUNNING',
        provider: 'codex',
        runtimeSec: 12,
        retryCount: 0,
      },
    },
    history: [
      {
        timestamp: '2026-12-27T12:00:00Z',
        layerId: 'backend',
        state: 'RUNNING',
        message: 'Resumed run',
      },
    ],
    ...overrides,
  };
}

describe('AutopilotApiService', () => {
  let service: AutopilotApiService;
  let httpMock: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(AutopilotApiService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
  });

  describe('autopilot config and tick', () => {
    it('gets autopilot snapshot with encoded workspaceId', async () => {
      const snapshot: AutopilotSnapshot = {
        autopilot: buildConfig(),
        goals: [buildGoal()],
        activeRuns: 1,
        queuedTasks: 3,
      };

      const promise = service.getAutopilot('ws/team alpha');
      const req = httpMock.expectOne('/api/workspaces/ws%2Fteam%20alpha/autopilot');
      expect(req.request.method).toBe('GET');
      expect(req.request.body).toBeNull();
      req.flush(snapshot);

      const result = await promise;
      expect(result).toEqual(snapshot);
    });

    it('updates autopilot config with PUT and partial patch body', async () => {
      const patch: Partial<AutopilotConfig> = {
        enabled: false,
        maxConcurrentPipelines: 4,
        pauseOnFailure: true,
      };
      const response = { autopilot: buildConfig(patch) };

      const promise = service.updateAutopilot('ws/alpha', patch);
      const req = httpMock.expectOne('/api/workspaces/ws%2Falpha/autopilot');
      expect(req.request.method).toBe('PUT');
      expect(req.request.body).toEqual(patch);
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('ticks autopilot with POST and empty object body', async () => {
      const tick = buildTickResult({ workspaceId: 'ws/1+2' });

      const promise = service.tickAutopilot('ws/1+2');
      const req = httpMock.expectOne('/api/workspaces/ws%2F1%2B2/autopilot/tick');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(tick);

      const result = await promise;
      expect(result).toEqual(tick);
    });

    it('propagates HTTP errors from getAutopilot', async () => {
      const promise = service.getAutopilot('missing-ws');
      const req = httpMock.expectOne('/api/workspaces/missing-ws/autopilot');
      req.flush({ error: 'not found' }, { status: 404, statusText: 'Not Found' });

      await expect(promise).rejects.toBeInstanceOf(HttpErrorResponse);
    });
  });

  describe('goals CRUD', () => {
    it('lists goals with GET and encoded workspaceId', async () => {
      const response = { goals: [buildGoal({ id: 'goal-a' }), buildGoal({ id: 'goal-b' })] };

      const promise = service.listGoals('ws/prod & qa');
      const req = httpMock.expectOne('/api/workspaces/ws%2Fprod%20%26%20qa/goals');
      expect(req.request.method).toBe('GET');
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('creates a goal with POST and full request payload', async () => {
      const request: CreateGoalRequest = {
        title: 'Automate release',
        description: 'End-to-end release pipeline',
        priority: 'critical',
        targetLayers: ['backend', 'frontend'],
        targetReleaseTag: 'v2.0.0',
        autoCreatePRs: true,
        autoPRDraft: true,
        autoMergeToDevelop: false,
        autoMergeTargetBranch: 'develop',
        protectedBranches: ['main'],
        useWorktrees: true,
        enableVerifier: true,
        maxVerifierFixLoops: 3,
        autoPlan: true,
        maxRetriesPerTask: 2,
        stopOnFailure: true,
        autoDecompose: 'ai',
        autoStart: false,
        tickets: [
          {
            title: 'Prepare changelog',
            description: 'Collect merged commits',
            priority: 'high',
            targetLayer: 'backend',
            dependsOn: [],
            tags: ['release'],
          },
        ],
      };
      const response: CreateGoalResponse = {
        goal: buildGoal({ title: 'Automate release', priority: 'critical' }),
        tasks: [buildTask({ title: 'Prepare changelog' })],
        decomposeJobId: 'job-decompose-1',
      };

      const promise = service.createGoal('ws/main', request);
      const req = httpMock.expectOne('/api/workspaces/ws%2Fmain/goals');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(request);
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('updates a goal with PUT, encoded ids, and partial patch body', async () => {
      const patch: Partial<Goal> = {
        title: 'Updated goal title',
        status: 'active',
        stopOnFailure: true,
      };
      const updated = buildGoal({ id: 'goal/1 2', workspaceId: 'ws/1', ...patch });

      const promise = service.updateGoal('ws/1', 'goal/1 2', patch);
      const req = httpMock.expectOne('/api/workspaces/ws%2F1/goals/goal%2F1%202');
      expect(req.request.method).toBe('PUT');
      expect(req.request.body).toEqual(patch);
      req.flush(updated);

      const result = await promise;
      expect(result).toEqual(updated);
    });

    it('deletes a goal defaulting deleteTasks query param to false', async () => {
      const response = { deleted: 'goal-1' };

      const promise = service.deleteGoal('ws/1', 'goal/alpha');
      const req = httpMock.expectOne('/api/workspaces/ws%2F1/goals/goal%2Falpha?deleteTasks=false');
      expect(req.request.method).toBe('DELETE');
      expect(req.request.urlWithParams).toBe(
        '/api/workspaces/ws%2F1/goals/goal%2Falpha?deleteTasks=false',
      );
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('deletes a goal with deleteTasks=false when passed explicitly', async () => {
      const response = { deleted: 'goal-2' };

      const promise = service.deleteGoal('ws-1', 'goal-2', false);
      const req = httpMock.expectOne('/api/workspaces/ws-1/goals/goal-2?deleteTasks=false');
      expect(req.request.method).toBe('DELETE');
      expect(req.request.urlWithParams).toBe(
        '/api/workspaces/ws-1/goals/goal-2?deleteTasks=false',
      );
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('deletes a goal with deleteTasks=true when requested', async () => {
      const response = { deleted: 'goal-3' };

      const promise = service.deleteGoal('ws/a b', 'goal/c?d=1', true);
      const expectedUrl = '/api/workspaces/ws%2Fa%20b/goals/goal%2Fc%3Fd%3D1?deleteTasks=true';
      const req = httpMock.expectOne(expectedUrl);
      expect(req.request.method).toBe('DELETE');
      expect(req.request.urlWithParams).toBe(expectedUrl);
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });
  });

  describe('goal lifecycle actions', () => {
    it('decomposes a goal defaulting mode to instant', async () => {
      const response: DecomposeGoalResponse = {
        goal: buildGoal({ id: 'goal/9', status: 'active' }),
        tasks: [buildTask({ id: 'task-9' })],
      };

      const promise = service.decomposeGoal('ws/9', 'goal/9');
      const req = httpMock.expectOne('/api/workspaces/ws%2F9/goals/goal%2F9/decompose');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ mode: 'instant' });
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('decomposes a goal with explicit ai mode', async () => {
      const response: DecomposeGoalResponse = {
        goal: buildGoal({ id: 'goal-ai' }),
        tasks: [],
        jobId: 'job-ai-77',
      };

      const promise = service.decomposeGoal('ws-1', 'goal-ai', 'ai');
      const req = httpMock.expectOne('/api/workspaces/ws-1/goals/goal-ai/decompose');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ mode: 'ai' });
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('starts a goal with POST and empty object body', async () => {
      const response: GoalStartResponse = {
        goal: buildGoal({ id: 'goal-start', status: 'active' }),
        tick: buildTickResult({ started: ['task-start'], runIds: ['run-start'] }),
      };

      const promise = service.startGoal('ws/start', 'goal/start 1');
      const req = httpMock.expectOne('/api/workspaces/ws%2Fstart/goals/goal%2Fstart%201/start');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('pauses a goal with POST and empty object body', async () => {
      const response = { goal: buildGoal({ id: 'goal-pause', status: 'paused' }) };

      const promise = service.pauseGoal('ws/pause', 'goal/pause 1');
      const req = httpMock.expectOne('/api/workspaces/ws%2Fpause/goals/goal%2Fpause%201/pause');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });
  });

  describe('pipeline and multi-repo release actions', () => {
    it('resumes a pipeline run with POST, encoded ids, and empty object body', async () => {
      const run = buildPipelineRun({ id: 'run/42', workspaceId: 'ws/ops' });

      const promise = service.resumePipeline('ws/ops', 'run/42');
      const req = httpMock.expectOne('/api/workspaces/ws%2Fops/pipeline/run%2F42/resume');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(run);

      const result = await promise;
      expect(result).toEqual(run);
    });

    it('fetches multi-repo release plan with POST and empty object body', async () => {
      const plan: MultiRepoReleasePlan = {
        workspaceId: 'ws/release',
        allReady: false,
        layers: [
          {
            layerId: 'backend',
            name: 'Backend API',
            role: 'api',
            currentTag: 'v1.4.0',
            suggestedTag: 'v1.5.0',
            bumpType: 'minor',
            commitsCount: 12,
            dirtyFiles: 0,
            ready: true,
            score: 96,
            blockers: [],
            warnings: ['Pending changelog entry'],
          },
          {
            layerId: 'frontend',
            name: 'Web UI',
            role: 'web',
            currentTag: 'v1.4.0',
            suggestedTag: 'v1.5.0',
            bumpType: 'minor',
            commitsCount: 8,
            dirtyFiles: 2,
            ready: false,
            score: 72,
            blockers: ['Working tree is dirty'],
            warnings: [],
          },
        ],
      };

      const promise = service.getMultiRepoReleasePlan('ws/release');
      const req = httpMock.expectOne('/api/workspaces/ws%2Frelease/forge/releases/multi-plan');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(plan);

      const result = await promise;
      expect(result).toEqual(plan);
    });

    it('propagates HTTP errors from getMultiRepoReleasePlan', async () => {
      const promise = service.getMultiRepoReleasePlan('ws-fail');
      const req = httpMock.expectOne('/api/workspaces/ws-fail/forge/releases/multi-plan');
      req.flush({ error: 'internal error' }, { status: 500, statusText: 'Server Error' });

      await expect(promise).rejects.toMatchObject({
        status: 500,
        statusText: 'Server Error',
      });
    });
  });
});
