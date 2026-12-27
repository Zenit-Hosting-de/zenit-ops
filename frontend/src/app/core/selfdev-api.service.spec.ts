import { HttpErrorResponse, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { SelfDevApiService } from './selfdev-api.service';
import type {
  SelfDevAutoLoopRequest,
  SelfDevPromoteRequest,
  SelfDevRollbackRequest,
  SelfDevRun,
  SelfDevStatus,
  SelfDevVerifyRequest,
} from './selfdev.models';

const SPECIAL_WS_ID = 'ws/alpha beta?x=1&y=2#top';
const ENCODED_SPECIAL_WS_ID = 'ws%2Falpha%20beta%3Fx%3D1%26y%3D2%23top';
const SPECIAL_RUN_ID = 'run/2026 12?a=b#ref';
const ENCODED_SPECIAL_RUN_ID = 'run%2F2026%2012%3Fa%3Db%23ref';

function createRun(overrides: Partial<SelfDevRun> = {}): SelfDevRun {
  return {
    id: 'run-1',
    workspaceId: 'ws-1',
    kind: 'verify',
    status: 'PASSED',
    steps: [
      {
        id: 'step-1',
        name: 'CSS Audit',
        phase: 'verify',
        status: 'passed',
        command: 'make css-audit',
        durationSec: 0.4,
        exitCode: 0,
      },
    ],
    startedAt: '2026-12-27T12:00:00Z',
    ...overrides,
  };
}

function createStatus(overrides: Partial<SelfDevStatus> = {}): SelfDevStatus {
  return {
    isZenitOpsRepo: true,
    repoPath: '/repo/zenit-ops',
    currentVersion: '1.0.0',
    gitBranch: 'main',
    gitCommit: 'abc1234',
    gitDirty: false,
    changedFiles: [],
    hasBackup: true,
    backupBinary: '/usr/local/bin/zenit-ops.prev',
    harnessReady: true,
    toolchain: {
      goVersion: '1.24.0',
      nodeVersion: '22.0.0',
      npmVersion: '10.0.0',
      hasNodeModules: true,
      hasChrome: true,
      goFound: true,
      nodeFound: true,
      npmFound: true,
    },
    devStack: {
      backendRunning: false,
      backendHealthy: false,
      backendUrl: 'http://127.0.0.1:3334',
      frontendRunning: false,
      frontendHealthy: false,
      frontendUrl: 'http://127.0.0.1:4200',
    },
    prod: {
      running: true,
      healthy: true,
      port: 3333,
      pid: 4242,
      mode: 'daemon',
    },
    ...overrides,
  };
}

describe('SelfDevApiService', () => {
  let service: SelfDevApiService;
  let httpMock: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(SelfDevApiService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
  });

  describe('getStatus', () => {
    it('requests workspace self-dev status with GET and returns SelfDevStatus', async () => {
      const mockStatus = createStatus({ activeRun: createRun({ status: 'RUNNING' }) });
      const promise = service.getStatus('ws-1');

      const req = httpMock.expectOne('/api/workspaces/ws-1/self-dev/status');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toBeNull();
      req.flush(mockStatus);

      const result = await promise;
      expect(result).toEqual(mockStatus);
    });

    it('encodes special characters in wsId path segment', async () => {
      const mockStatus = createStatus({ repoPath: '/repo/special' });
      const promise = service.getStatus(SPECIAL_WS_ID);

      const req = httpMock.expectOne(
        `/api/workspaces/${ENCODED_SPECIAL_WS_ID}/self-dev/status`,
      );
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      req.flush(mockStatus);

      const result = await promise;
      expect(result).toEqual(mockStatus);
    });

    it('rejects with HttpErrorResponse on server error', async () => {
      const promise = service.getStatus('ws-missing');

      const req = httpMock.expectOne('/api/workspaces/ws-missing/self-dev/status');
      req.flush({ error: 'workspace not found' }, { status: 404, statusText: 'Not Found' });

      let caught: unknown;
      try {
        await promise;
      } catch (err: unknown) {
        caught = err;
      }

      expect(caught).toBeInstanceOf(HttpErrorResponse);
      if (caught instanceof HttpErrorResponse) {
        expect(caught.status).toBe(404);
        expect(caught.error).toEqual({ error: 'workspace not found' });
      }
    });
  });

  describe('startDevStack', () => {
    it('posts empty body to devstack/start and returns status and started services', async () => {
      const response = {
        status: createStatus({
          devStack: {
            backendRunning: true,
            backendHealthy: true,
            backendUrl: 'http://127.0.0.1:3334',
            frontendRunning: true,
            frontendHealthy: true,
            frontendUrl: 'http://127.0.0.1:4200',
          },
        }),
        started: ['zenit-dev-backend', 'zenit-dev-frontend'],
      };
      const promise = service.startDevStack('ws-1');

      const req = httpMock.expectOne('/api/workspaces/ws-1/self-dev/devstack/start');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('encodes special characters in wsId', async () => {
      const response = { status: createStatus(), started: [] as string[] };
      const promise = service.startDevStack(SPECIAL_WS_ID);

      const req = httpMock.expectOne(
        `/api/workspaces/${ENCODED_SPECIAL_WS_ID}/self-dev/devstack/start`,
      );
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });
  });

  describe('stopDevStack', () => {
    it('posts empty body to devstack/stop and returns status and stopped services', async () => {
      const response = {
        status: createStatus(),
        stopped: ['zenit-dev-frontend', 'zenit-dev-backend'],
      };
      const promise = service.stopDevStack('ws-1');

      const req = httpMock.expectOne('/api/workspaces/ws-1/self-dev/devstack/stop');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('encodes special characters in wsId', async () => {
      const response = { status: createStatus(), stopped: [] as string[] };
      const promise = service.stopDevStack(SPECIAL_WS_ID);

      const req = httpMock.expectOne(
        `/api/workspaces/${ENCODED_SPECIAL_WS_ID}/self-dev/devstack/stop`,
      );
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });
  });

  describe('startVerify', () => {
    it('posts full verify payload and returns run', async () => {
      const payload: SelfDevVerifyRequest = {
        fast: true,
        skipTests: false,
        cssOnly: false,
        withBrowser: true,
        browserUrl: 'http://127.0.0.1:4200',
        routes: ['/self-dev', '/cockpit'],
      };
      const response = { run: createRun({ kind: 'verify', status: 'RUNNING' }) };
      const promise = service.startVerify('ws-1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-1/self-dev/verify');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual(payload);
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('encodes wsId and forwards empty verify request object', async () => {
      const payload: SelfDevVerifyRequest = {};
      const response = { run: createRun({ kind: 'verify' }) };
      const promise = service.startVerify(SPECIAL_WS_ID, payload);

      const req = httpMock.expectOne(
        `/api/workspaces/${ENCODED_SPECIAL_WS_ID}/self-dev/verify`,
      );
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('propagates HTTP error responses', async () => {
      const promise = service.startVerify('ws-1', { cssOnly: true });

      const req = httpMock.expectOne('/api/workspaces/ws-1/self-dev/verify');
      req.flush(
        { error: 'verify already running' },
        { status: 409, statusText: 'Conflict' },
      );

      let caught: unknown;
      try {
        await promise;
      } catch (err: unknown) {
        caught = err;
      }

      expect(caught).toBeInstanceOf(HttpErrorResponse);
      if (caught instanceof HttpErrorResponse) {
        expect(caught.status).toBe(409);
        expect(caught.error).toEqual({ error: 'verify already running' });
      }
    });
  });

  describe('startAutoImprove', () => {
    it('posts full auto-loop payload and returns run', async () => {
      const payload: SelfDevAutoLoopRequest = {
        task: 'Add unit tests for SelfDevApiService',
        provider: 'claude',
        model: 'sonnet',
        effort: 'medium',
        maxIterations: 3,
        fastVerify: true,
        withBrowser: false,
        browserUrl: 'http://127.0.0.1:4200',
        autoPromote: false,
        port: 3333,
      };
      const response = {
        run: createRun({
          kind: 'auto-loop',
          status: 'RUNNING',
          task: payload.task,
          maxIterations: 3,
        }),
      };
      const promise = service.startAutoImprove('ws-1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-1/self-dev/auto-improve');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual(payload);
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('encodes wsId and posts minimal auto-loop payload', async () => {
      const payload: SelfDevAutoLoopRequest = { task: 'Fix flaky check' };
      const response = { run: createRun({ kind: 'auto-loop', task: payload.task }) };
      const promise = service.startAutoImprove(SPECIAL_WS_ID, payload);

      const req = httpMock.expectOne(
        `/api/workspaces/${ENCODED_SPECIAL_WS_ID}/self-dev/auto-improve`,
      );
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual(payload);
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });
  });

  describe('startPromote', () => {
    it('posts full promote payload and returns run', async () => {
      const payload: SelfDevPromoteRequest = {
        targetBinary: '/usr/local/bin/zenit-ops',
        port: 3333,
        fast: false,
        skipTests: false,
        skipVerify: false,
        withBrowser: true,
        noRestart: false,
      };
      const response = {
        run: createRun({
          kind: 'promote',
          status: 'RUNNING',
          promotedBinary: '/usr/local/bin/zenit-ops',
        }),
      };
      const promise = service.startPromote('ws-1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-1/self-dev/promote');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual(payload);
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('encodes wsId and forwards empty promote payload', async () => {
      const response = { run: createRun({ kind: 'promote' }) };
      const promise = service.startPromote(SPECIAL_WS_ID, {});

      const req = httpMock.expectOne(
        `/api/workspaces/${ENCODED_SPECIAL_WS_ID}/self-dev/promote`,
      );
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });
  });

  describe('rollback', () => {
    it('posts explicit rollback payload and returns run', async () => {
      const payload: SelfDevRollbackRequest = {
        targetBinary: '/usr/local/bin/zenit-ops',
        port: 3333,
        noRestart: true,
      };
      const response = {
        run: createRun({ kind: 'rollback', rolledBack: true }),
      };
      const promise = service.rollback('ws-1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-1/self-dev/rollback');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual(payload);
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('defaults rollback body to empty object when request is omitted and encodes wsId', async () => {
      const response = { run: createRun({ kind: 'rollback', rolledBack: true }) };
      const promise = service.rollback(SPECIAL_WS_ID);

      const req = httpMock.expectOne(
        `/api/workspaces/${ENCODED_SPECIAL_WS_ID}/self-dev/rollback`,
      );
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });
  });

  describe('listRuns', () => {
    it('requests runs list with GET and returns runs', async () => {
      const response = {
        runs: [
          createRun({ id: 'run-2', kind: 'promote', status: 'READY_TO_PROMOTE' }),
          createRun({ id: 'run-1', kind: 'verify', status: 'PASSED' }),
        ],
      };
      const promise = service.listRuns('ws-1');

      const req = httpMock.expectOne('/api/workspaces/ws-1/self-dev/runs');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toBeNull();
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('encodes wsId and handles empty runs array', async () => {
      const response = { runs: [] as SelfDevRun[] };
      const promise = service.listRuns(SPECIAL_WS_ID);

      const req = httpMock.expectOne(
        `/api/workspaces/${ENCODED_SPECIAL_WS_ID}/self-dev/runs`,
      );
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });
  });

  describe('getRun', () => {
    it('requests a single run by id with GET and returns run', async () => {
      const response = { run: createRun({ id: 'run-42', status: 'FAILED', error: 'boom' }) };
      const promise = service.getRun('ws-1', 'run-42');

      const req = httpMock.expectOne('/api/workspaces/ws-1/self-dev/runs/run-42');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toBeNull();
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('encodes special characters in both wsId and runId', async () => {
      const response = { run: createRun({ id: SPECIAL_RUN_ID }) };
      const promise = service.getRun(SPECIAL_WS_ID, SPECIAL_RUN_ID);

      const req = httpMock.expectOne(
        `/api/workspaces/${ENCODED_SPECIAL_WS_ID}/self-dev/runs/${ENCODED_SPECIAL_RUN_ID}`,
      );
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('rejects with HttpErrorResponse when run is not found', async () => {
      const promise = service.getRun('ws-1', 'missing-run');

      const req = httpMock.expectOne('/api/workspaces/ws-1/self-dev/runs/missing-run');
      req.flush({ error: 'run not found' }, { status: 404, statusText: 'Not Found' });

      let caught: unknown;
      try {
        await promise;
      } catch (err: unknown) {
        caught = err;
      }

      expect(caught).toBeInstanceOf(HttpErrorResponse);
      if (caught instanceof HttpErrorResponse) {
        expect(caught.status).toBe(404);
        expect(caught.error).toEqual({ error: 'run not found' });
      }
    });
  });

  describe('cancelRun', () => {
    it('posts empty body to cancel endpoint and returns canceled flag and run', async () => {
      const response = {
        canceled: true,
        run: createRun({ id: 'run-9', status: 'CANCELED' }),
      };
      const promise = service.cancelRun('ws-1', 'run-9');

      const req = httpMock.expectOne('/api/workspaces/ws-1/self-dev/runs/run-9/cancel');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });

    it('encodes wsId and runId and handles response without optional run field', async () => {
      const response = { canceled: false };
      const promise = service.cancelRun(SPECIAL_WS_ID, SPECIAL_RUN_ID);

      const req = httpMock.expectOne(
        `/api/workspaces/${ENCODED_SPECIAL_WS_ID}/self-dev/runs/${ENCODED_SPECIAL_RUN_ID}/cancel`,
      );
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(response);

      const result = await promise;
      expect(result).toEqual(response);
    });
  });
});
