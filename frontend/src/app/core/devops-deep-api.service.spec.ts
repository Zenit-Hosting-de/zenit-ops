import { HttpErrorResponse, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import {
  APIEnvironment,
  DeepAPIExecuteRequest,
  DeepAPIStudioState,
  DeepCreateServiceRequest,
  DeepK8sPodLogs,
  DeepSavedAPIRequest,
  DeepServiceRuntime,
  DevOpsDeepApiService,
  DockerComposeActionPayload,
  DockerContainerInspect,
  DockerContainerStats,
  EnvVaultDeleteVarPayload,
  EnvVaultDeleteVarResponse,
  EnvVaultSetLayerPayload,
  EnvVaultSetLayerResponse,
  EnvVaultSyncExampleResponse,
  K8sActionResponse,
  K8sCreateNamespaceResponse,
  K8sDescribeResponse,
  K8sExecResult,
  K8sNodeInfo,
  K8sSwitchContextResponse,
  K8sTransportResponse,
  K8sWorkloadList,
  K8sYAMLResponse,
  SSHResetHostKeyResponse,
} from './devops-deep-api.service';
import {
  APIExecuteResponse,
  BrowserTestScenario,
  DockerActionResult,
  EnvVaultReport,
  EnvVaultSyncResult,
  K8sOverview,
} from './models';

const createMockEnvVaultReport = (workspaceId: string): EnvVaultReport => ({
  workspaceId,
  repoPath: '/srv/app',
  files: [
    {
      relPath: '.env.local',
      repoPath: '/srv/app',
      exists: true,
      isExample: false,
      isGitIgnored: true,
      isTracked: false,
      keyCount: 2,
    },
  ],
  variables: [
    {
      key: 'API_URL',
      status: 'present',
      maskedValue: 'https://***',
      isSecret: false,
      sources: ['.env.local'],
      definedIn: ['.env.local'],
      repoPath: '/srv/app',
    },
  ],
  secretFindings: [],
  gitIgnoreSafe: true,
  missingCount: 0,
  emptyCount: 0,
  presentCount: 1,
  healthScore: 100,
  recommendations: [],
  claudeProtected: true,
});

const createMockK8sOverview = (currentContext: string): K8sOverview => ({
  kubeconfigPath: '/home/ops/.kube/config',
  kubeconfigFound: true,
  currentContext,
  contexts: [
    {
      name: currentContext,
      cluster: 'cluster-eu',
      user: 'ops',
      namespace: 'default',
      current: true,
    },
  ],
  kubectlAvailable: true,
  kubectlVersion: 'v1.31.0',
  transport: 'local',
});

describe('DevOpsDeepApiService', () => {
  let service: DevOpsDeepApiService;
  let httpMock: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(DevOpsDeepApiService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
  });

  describe('DevStack services', () => {
    it('creates a service with encoded workspace id and supervision options', async () => {
      const payload: DeepCreateServiceRequest = {
        name: 'worker',
        category: 'worker',
        command: 'npm run worker',
        workingDir: 'services/worker',
        port: 4100,
        healthUrl: 'http://127.0.0.1:4100/health',
        env: { NODE_ENV: 'development' },
        restartPolicy: 'on-failure',
        maxRestarts: 3,
        dependsOn: ['postgres'],
        disabled: false,
      };
      const mockResponse: { service: DeepServiceRuntime } = {
        service: {
          spec: {
            id: 'svc-worker',
            workspaceId: 'ws/my app',
            name: 'worker',
            category: 'worker',
            command: 'npm run worker',
            workingDir: 'services/worker',
            port: 4100,
            healthUrl: 'http://127.0.0.1:4100/health',
            env: { NODE_ENV: 'development' },
            autoDiscovered: false,
            restartPolicy: 'on-failure',
            maxRestarts: 3,
            dependsOn: ['postgres'],
            disabled: false,
          },
          status: 'healthy',
          pid: 12345,
          healthOk: true,
          portInUse: true,
          portConflict: false,
          errorCount: 0,
          warnCount: 0,
          logCount: 12,
          restartCount: 1,
        },
      };

      const promise = service.createService('ws/my app', payload);
      const req = httpMock.expectOne('/api/workspaces/ws%2Fmy%20app/services');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });
  });

  describe('Docker deep ops', () => {
    it('executes a command inside a container', async () => {
      const mockResponse: DockerActionResult = {
        ok: true,
        action: 'exec',
        target: 'ctr/1',
        output: 'ok\n',
        message: 'command completed',
      };

      const promise = service.execContainer('ws/1', 'ctr/1', ['sh', '-c', 'echo ok']);
      const req = httpMock.expectOne('/api/workspaces/ws%2F1/docker/containers/ctr%2F1/exec');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ command: ['sh', '-c', 'echo ok'] });
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('inspects a container', async () => {
      const mockResponse: DockerContainerInspect = {
        id: 'ctr-01',
        name: 'zenit-postgres',
        image: 'postgres:16',
        state: 'running',
        status: 'Up 2 hours',
        health: 'healthy',
        restartCount: 0,
        created: '2026-12-27T08:00:00Z',
        startedAt: '2026-12-27T08:00:05Z',
        workingDir: '/',
        command: ['postgres'],
        env: { POSTGRES_DB: 'zenit' },
        mounts: [
          {
            type: 'volume',
            source: 'pgdata',
            destination: '/var/lib/postgresql/data',
            mode: 'rw',
            rw: true,
          },
        ],
        ports: [
          {
            containerPort: '5432/tcp',
            hostIp: '127.0.0.1',
            hostPort: '5432',
          },
        ],
        networks: ['zenit-net'],
      };

      const promise = service.inspectContainer('ws-1', 'ctr/01');
      const req = httpMock.expectOne('/api/workspaces/ws-1/docker/containers/ctr%2F01/inspect');
      expect(req.request.method).toBe('GET');
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('fetches container stats', async () => {
      const mockResponse: DockerContainerStats = {
        id: 'ctr-01',
        name: 'zenit-postgres',
        cpuPerc: '1.25%',
        memUsage: '64MiB / 4GiB',
        memPerc: '1.56%',
        netIO: '12MB / 8MB',
        blockIO: '2MB / 4MB',
        pids: '9',
      };

      const promise = service.containerStats('ws-1', 'ctr 01');
      const req = httpMock.expectOne('/api/workspaces/ws-1/docker/containers/ctr%2001/stats');
      expect(req.request.method).toBe('GET');
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('removes a container with default force=false', async () => {
      const mockResponse: DockerActionResult = {
        ok: true,
        action: 'rm',
        target: 'ctr-01',
        output: 'ctr-01',
      };

      const promise = service.removeContainer('ws-1', 'ctr-01');
      const req = httpMock.expectOne('/api/workspaces/ws-1/docker/containers/ctr-01/rm');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ force: false });
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('removes a container with explicit force=true', async () => {
      const mockResponse: DockerActionResult = {
        ok: true,
        action: 'rm',
        target: 'ctr/02',
        output: 'ctr/02',
      };

      const promise = service.removeContainer('ws/1', 'ctr/02', true);
      const req = httpMock.expectOne('/api/workspaces/ws%2F1/docker/containers/ctr%2F02/rm');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ force: true });
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('runs a docker compose action', async () => {
      const payload: DockerComposeActionPayload = {
        filePath: 'docker/compose.yaml',
        action: 'up',
      };
      const mockResponse: DockerActionResult = {
        ok: true,
        action: 'up',
        target: 'docker/compose.yaml',
        output: 'Started',
      };

      const promise = service.composeAction('ws-1', payload);
      const req = httpMock.expectOne('/api/workspaces/ws-1/docker/compose');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });
  });

  describe('EnvVault multi-layer & CRUD', () => {
    it('syncs env layer with default ensureGitIgnore=true and omits blank layerId', async () => {
      const mockResponse: EnvVaultSyncResult = {
        targetFile: '.env',
        addedKeys: ['API_URL'],
        skippedKeys: [],
        gitIgnoreUpdated: true,
        message: 'synced',
      };

      const promise = service.syncEnvLayer('ws-1', '   ');
      const req = httpMock.expectOne('/api/workspaces/ws-1/env/sync');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ ensureGitIgnore: true });
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('syncs env layer with trimmed layerId and overridden options', async () => {
      const mockResponse: EnvVaultSyncResult = {
        targetFile: '.env.local',
        addedKeys: ['REDIS_URL'],
        skippedKeys: ['API_URL'],
        gitIgnoreUpdated: false,
        message: 'synced layer',
      };

      const promise = service.syncEnvLayer('ws/1', '  backend  ', {
        targetFile: '.env.local',
        keys: ['REDIS_URL'],
        ensureGitIgnore: false,
      });
      const req = httpMock.expectOne('/api/workspaces/ws%2F1/env/sync');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        ensureGitIgnore: false,
        targetFile: '.env.local',
        keys: ['REDIS_URL'],
        layerId: 'backend',
      });
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('sets an env variable for a layer', async () => {
      const payload: EnvVaultSetLayerPayload = {
        layerId: 'api',
        targetFile: '.env.local',
        key: 'LOG_LEVEL',
        value: 'debug',
      };
      const mockResponse: EnvVaultSetLayerResponse = {
        saved: true,
        key: 'LOG_LEVEL',
        targetFile: '.env.local',
        layerId: 'api',
      };

      const promise = service.setEnvLayer('ws-1', payload);
      const req = httpMock.expectOne('/api/workspaces/ws-1/env/set');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('deletes an env variable with minimal query params and request body', async () => {
      const payload: EnvVaultDeleteVarPayload = {
        key: 'API_KEY',
      };
      const mockResponse: EnvVaultDeleteVarResponse = {
        deleted: true,
        key: 'API_KEY',
        fileName: '.env',
        report: createMockEnvVaultReport('ws-1'),
      };

      const promise = service.deleteEnvVar('ws-1', payload);
      const req = httpMock.expectOne('/api/workspaces/ws-1/env/var?key=API_KEY');
      expect(req.request.method).toBe('DELETE');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('prefers trimmed fileName over targetFile and includes trimmed layerId on delete', async () => {
      const payload: EnvVaultDeleteVarPayload = {
        key: 'DB_URL',
        fileName: '  .env.prod  ',
        targetFile: '.env.ignored',
        layerId: '  api  ',
      };
      const mockResponse: EnvVaultDeleteVarResponse = {
        deleted: true,
        key: 'DB_URL',
        fileName: '.env.prod',
        layerId: 'api',
        report: createMockEnvVaultReport('ws-1'),
      };

      const promise = service.deleteEnvVar('ws-1', payload);
      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/env/var?key=DB_URL&fileName=.env.prod&layerId=api',
      );
      expect(req.request.method).toBe('DELETE');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('falls back to trimmed targetFile when fileName is blank and omits blank layerId', async () => {
      const payload: EnvVaultDeleteVarPayload = {
        key: 'SESSION_SECRET',
        fileName: '   ',
        targetFile: '  .env.staging  ',
        layerId: '   ',
      };
      const mockResponse: EnvVaultDeleteVarResponse = {
        deleted: true,
        key: 'SESSION_SECRET',
        fileName: '.env.staging',
        report: createMockEnvVaultReport('ws-1'),
      };

      const promise = service.deleteEnvVar('ws-1', payload);
      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/env/var?key=SESSION_SECRET&fileName=.env.staging',
      );
      expect(req.request.method).toBe('DELETE');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('syncs env to example with empty body when layerId is missing or blank', async () => {
      const mockResponse: EnvVaultSyncExampleResponse = {
        result: {
          targetFile: '.env.example',
          addedKeys: ['PORT'],
          skippedKeys: [],
          gitIgnoreUpdated: false,
          message: 'example updated',
        },
        report: createMockEnvVaultReport('ws-1'),
        targetFile: '.env.example',
        addedKeys: ['PORT'],
        skippedKeys: [],
        message: 'example updated',
      };

      const promise = service.syncToExample('ws-1', '  ');
      const req = httpMock.expectOne('/api/workspaces/ws-1/env/sync-example');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('syncs env to example with trimmed layerId', async () => {
      const mockResponse: EnvVaultSyncExampleResponse = {
        result: {
          targetFile: 'frontend/.env.example',
          addedKeys: ['API_BASE'],
          skippedKeys: [],
          gitIgnoreUpdated: false,
          message: 'example updated',
        },
        report: createMockEnvVaultReport('ws-1'),
        targetFile: 'frontend/.env.example',
        addedKeys: ['API_BASE'],
        skippedKeys: [],
        message: 'example updated',
        layerId: 'frontend',
      };

      const promise = service.syncToExample('ws-1', '  frontend  ');
      const req = httpMock.expectOne('/api/workspaces/ws-1/env/sync-example');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ layerId: 'frontend' });
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });
  });

  describe('API Studio', () => {
    it('loads API Studio state', async () => {
      const mockResponse: DeepAPIStudioState = {
        workspaceId: 'ws/1',
        baseUrlHint: 'http://127.0.0.1:3334',
        routes: [
          {
            id: 'route-health',
            method: 'GET',
            path: '/api/health',
            framework: 'net/http',
            handler: 'handleHealth',
            file: 'internal/server/health.go',
            line: 18,
          },
        ],
        saved: [
          {
            id: 'req-1',
            name: 'Health Check',
            method: 'GET',
            url: '{{baseUrl}}/api/health',
            queryParams: { verbose: 'true' },
            environmentId: 'env-dev',
            auth: { type: 'bearer', token: 'tok-example' },
            followRedirects: true,
            updatedAt: '2026-12-27T10:00:00Z',
          },
        ],
        history: [
          {
            id: 'hist-1',
            timestamp: '2026-12-27T10:01:00Z',
            method: 'GET',
            url: 'http://127.0.0.1:3334/api/health',
            statusCode: 200,
            latencyMs: 12,
            allPassed: true,
          },
        ],
        environments: [
          {
            id: 'env-dev',
            name: 'Dev',
            variables: { baseUrl: 'http://127.0.0.1:3334' },
            updatedAt: '2026-12-27T09:55:00Z',
          },
        ],
      };

      const promise = service.getAPIStudioState('ws/1');
      const req = httpMock.expectOne('/api/workspaces/ws%2F1/api-studio/state');
      expect(req.request.method).toBe('GET');
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('executes an API request with auth, query params, variables, and assertions', async () => {
      const payload: DeepAPIExecuteRequest = {
        name: 'Create item',
        method: 'POST',
        url: '{{baseUrl}}/api/items',
        headers: { 'Content-Type': 'application/json' },
        queryParams: { dryRun: 'true' },
        body: '{"name":"alpha"}',
        timeoutMs: 5000,
        environmentId: 'env-dev',
        auth: { type: 'api_key', headerName: 'X-Api-Key', value: 'key-sample' },
        followRedirects: false,
        variables: { baseUrl: 'http://127.0.0.1:3334' },
        assertions: [{ type: 'status_2xx' }],
        saveToHistory: true,
      };
      const mockResponse: APIExecuteResponse = {
        id: 'exec-1',
        timestamp: '2026-12-27T10:02:00Z',
        method: 'POST',
        url: 'http://127.0.0.1:3334/api/items?dryRun=true',
        statusCode: 201,
        statusText: 'Created',
        latencyMs: 24,
        sizeBytes: 42,
        headers: { 'Content-Type': 'application/json' },
        body: '{"id":"item-1"}',
        bodyTruncated: false,
        isJson: true,
        assertions: [
          {
            spec: { type: 'status_2xx' },
            passed: true,
            actual: '201',
            message: 'status in 2xx range',
          },
        ],
        allPassed: true,
      };

      const promise = service.executeAPIRequest('ws-1', payload);
      const req = httpMock.expectOne('/api/workspaces/ws-1/api-studio/execute');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('saves an API request definition', async () => {
      const payload: Partial<DeepSavedAPIRequest> = {
        name: 'List status',
        method: 'GET',
        url: '{{baseUrl}}/api/status',
        followRedirects: true,
      };
      const mockResponse: { request: DeepSavedAPIRequest } = {
        request: {
          id: 'saved-1',
          name: 'List status',
          method: 'GET',
          url: '{{baseUrl}}/api/status',
          followRedirects: true,
          updatedAt: '2026-12-27T10:05:00Z',
        },
      };

      const promise = service.saveAPIRequest('ws-1', payload);
      const req = httpMock.expectOne('/api/workspaces/ws-1/api-studio/saved');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('lists API Studio environments', async () => {
      const mockResponse: { environments: APIEnvironment[] } = {
        environments: [
          {
            id: 'env-local',
            name: 'Local',
            variables: { baseUrl: 'http://127.0.0.1:3334' },
          },
        ],
      };

      const promise = service.listEnvironments('ws-1');
      const req = httpMock.expectOne('/api/workspaces/ws-1/api-studio/environments');
      expect(req.request.method).toBe('GET');
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('creates an environment with POST when id is missing or blank', async () => {
      const env = {
        id: '   ',
        name: 'Staging',
        variables: { baseUrl: 'https://staging.example.test' },
      };
      const mockResponse: { environment: APIEnvironment } = {
        environment: {
          id: 'env-staging',
          name: 'Staging',
          variables: { baseUrl: 'https://staging.example.test' },
          updatedAt: '2026-12-27T10:10:00Z',
        },
      };

      const promise = service.saveEnvironment('ws-1', env);
      const req = httpMock.expectOne('/api/workspaces/ws-1/api-studio/environments');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(env);
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('updates an environment with PUT and trimmed encoded id when id is present', async () => {
      const env = {
        id: '  env/prod 1  ',
        name: 'Production',
        variables: { baseUrl: 'https://prod.example.test' },
      };
      const mockResponse: { environment: APIEnvironment } = {
        environment: {
          id: 'env/prod 1',
          name: 'Production',
          variables: { baseUrl: 'https://prod.example.test' },
          updatedAt: '2026-12-27T10:11:00Z',
        },
      };

      const promise = service.saveEnvironment('ws/1', env);
      const req = httpMock.expectOne(
        '/api/workspaces/ws%2F1/api-studio/environments/env%2Fprod%201',
      );
      expect(req.request.method).toBe('PUT');
      expect(req.request.body).toEqual({
        id: 'env/prod 1',
        name: 'Production',
        variables: { baseUrl: 'https://prod.example.test' },
      });
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('deletes an environment by encoded id', async () => {
      const mockResponse: { deleted: string } = { deleted: 'env/prod 1' };

      const promise = service.deleteEnvironment('ws-1', 'env/prod 1');
      const req = httpMock.expectOne('/api/workspaces/ws-1/api-studio/environments/env%2Fprod%201');
      expect(req.request.method).toBe('DELETE');
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('exports an API request as curl', async () => {
      const payload: DeepAPIExecuteRequest = {
        method: 'GET',
        url: 'http://127.0.0.1:3334/api/health',
        headers: { Accept: 'application/json' },
      };
      const mockResponse: { curl: string } = {
        curl: "curl -H 'Accept: application/json' 'http://127.0.0.1:3334/api/health'",
      };

      const promise = service.exportCurl('ws-1', payload);
      const req = httpMock.expectOne('/api/workspaces/ws-1/api-studio/export-curl');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });
  });

  describe('Browser scenarios', () => {
    it('lists browser scenarios', async () => {
      const mockResponse: { scenarios: BrowserTestScenario[] } = {
        scenarios: [
          {
            id: 'sc-1',
            name: 'Smoke Cockpit',
            baseUrl: 'http://127.0.0.1:4200',
            viewportWidth: 1280,
            viewportHeight: 800,
            steps: [{ action: 'navigate', target: '/cockpit' }],
          },
        ],
      };

      const promise = service.listScenarios('ws/1');
      const req = httpMock.expectOne('/api/workspaces/ws%2F1/browser/scenarios');
      expect(req.request.method).toBe('GET');
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('saves a browser scenario', async () => {
      const scenario: Partial<BrowserTestScenario> & {
        name: string;
        baseUrl: string;
        steps: BrowserTestScenario['steps'];
      } = {
        name: 'Core Walkthrough',
        description: 'Checks cockpit render',
        baseUrl: 'http://127.0.0.1:4200',
        steps: [
          { action: 'navigate', target: '/cockpit' },
          { action: 'assert_no_console_errors' },
        ],
      };
      const mockResponse: { scenario: BrowserTestScenario } = {
        scenario: {
          id: 'sc-2',
          name: 'Core Walkthrough',
          description: 'Checks cockpit render',
          baseUrl: 'http://127.0.0.1:4200',
          steps: scenario.steps,
        },
      };

      const promise = service.saveScenario('ws-1', scenario);
      const req = httpMock.expectOne('/api/workspaces/ws-1/browser/scenarios');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(scenario);
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('deletes a browser scenario by encoded id', async () => {
      const mockResponse: { deleted: string } = { deleted: 'sc/smoke 1' };

      const promise = service.deleteScenario('ws-1', 'sc/smoke 1');
      const req = httpMock.expectOne('/api/workspaces/ws-1/browser/scenarios/sc%2Fsmoke%201');
      expect(req.request.method).toBe('DELETE');
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });
  });

  describe('Kubernetes deep ops', () => {
    it('switches kubernetes context', async () => {
      const mockResponse: K8sSwitchContextResponse = {
        switched: true,
        context: 'eu-prod',
        currentContext: 'eu-prod',
        overview: createMockK8sOverview('eu-prod'),
      };

      const promise = service.switchContext('eu-prod');
      const req = httpMock.expectOne('/api/k8s/context');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ context: 'eu-prod' });
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('lists workloads without query string when context and namespace are blank', async () => {
      const mockResponse: K8sWorkloadList = {
        namespace: 'default',
        deployments: [],
        services: [],
        ingresses: [],
      };

      const promise = service.listWorkloads('   ', '');
      const req = httpMock.expectOne('/api/k8s/workloads');
      expect(req.request.method).toBe('GET');
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('lists workloads with trimmed context and namespace query params', async () => {
      const mockResponse: K8sWorkloadList = {
        namespace: 'prod',
        deployments: [
          {
            name: 'api',
            namespace: 'prod',
            ready: 2,
            desired: 2,
            available: 2,
            updated: 2,
          },
        ],
        services: [
          {
            name: 'api-svc',
            namespace: 'prod',
            type: 'ClusterIP',
            clusterIP: '10.0.0.10',
            ports: ['80/TCP'],
          },
        ],
        ingresses: [
          {
            name: 'api-ing',
            namespace: 'prod',
            className: 'nginx',
            hosts: ['api.example.test'],
          },
        ],
      };

      const promise = service.listWorkloads('  eu-prod  ', '  prod  ');
      const req = httpMock.expectOne('/api/k8s/workloads?context=eu-prod&namespace=prod');
      expect(req.request.method).toBe('GET');
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('describes a resource with optional namespace and context omitted when blank', async () => {
      const mockResponse: K8sDescribeResponse = {
        kind: 'node',
        namespace: '',
        name: 'worker-1',
        output: 'Name: worker-1',
        describe: 'Name: worker-1',
      };

      const promise = service.describeResource('node', '   ', 'worker-1', '  ');
      const req = httpMock.expectOne('/api/k8s/describe?kind=node&name=worker-1');
      expect(req.request.method).toBe('GET');
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('describes a resource with trimmed namespace and context', async () => {
      const mockResponse: K8sDescribeResponse = {
        context: 'eu-prod',
        kind: 'deployment',
        namespace: 'prod',
        name: 'api',
        output: 'Name: api',
        describe: 'Name: api',
      };

      const promise = service.describeResource('deployment', ' prod ', 'api', ' eu-prod ');
      const req = httpMock.expectOne(
        '/api/k8s/describe?kind=deployment&name=api&namespace=prod&context=eu-prod',
      );
      expect(req.request.method).toBe('GET');
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('gets resource YAML with optional namespace and context omitted when blank', async () => {
      const mockResponse: K8sYAMLResponse = {
        kind: 'clusterrole',
        namespace: '',
        name: 'reader',
        yaml: 'kind: ClusterRole\n',
        output: 'kind: ClusterRole\n',
      };

      const promise = service.getResourceYAML('clusterrole', '', 'reader');
      const req = httpMock.expectOne('/api/k8s/yaml?kind=clusterrole&name=reader');
      expect(req.request.method).toBe('GET');
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('gets resource YAML with trimmed namespace and context', async () => {
      const mockResponse: K8sYAMLResponse = {
        context: 'eu-prod',
        kind: 'service',
        namespace: 'prod',
        name: 'web',
        yaml: 'kind: Service\n',
        output: 'kind: Service\n',
      };

      const promise = service.getResourceYAML('service', ' prod ', 'web', ' eu-prod ');
      const req = httpMock.expectOne(
        '/api/k8s/yaml?kind=service&name=web&namespace=prod&context=eu-prod',
      );
      expect(req.request.method).toBe('GET');
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('gets pod logs with required params only when options are empty or ignored', async () => {
      const mockResponse: DeepK8sPodLogs = {
        context: 'default-ctx',
        namespace: 'default',
        pod: 'api-0',
        logs: 'server listening',
        events: '',
      };

      const promise = service.getPodLogsOptions('default', 'api-0', {
        context: '  ',
        container: '  ',
        previous: false,
        tail: 0,
      });
      const req = httpMock.expectOne('/api/k8s/logs?namespace=default&pod=api-0');
      expect(req.request.method).toBe('GET');
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('gets pod logs with all optional params applied', async () => {
      const mockResponse: DeepK8sPodLogs = {
        context: 'eu-prod',
        namespace: 'prod',
        pod: 'api-0',
        container: 'app',
        previous: true,
        logs: 'previous crash log',
        events: 'BackOff',
      };

      const promise = service.getPodLogsOptions('prod', 'api-0', {
        context: '  eu-prod  ',
        container: '  app  ',
        previous: true,
        tail: 250,
      });
      const req = httpMock.expectOne(
        '/api/k8s/logs?namespace=prod&pod=api-0&context=eu-prod&container=app&previous=true&tail=250',
      );
      expect(req.request.method).toBe('GET');
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('omits negative tail values in pod log requests', async () => {
      const mockResponse: DeepK8sPodLogs = {
        context: 'default-ctx',
        namespace: 'default',
        pod: 'api-0',
        logs: 'ok',
        events: '',
      };

      const promise = service.getPodLogsOptions('default', 'api-0', { tail: -10 });
      const req = httpMock.expectOne('/api/k8s/logs?namespace=default&pod=api-0');
      expect(req.request.method).toBe('GET');
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('triggers rollout restart with and without trimmed context', async () => {
      const mockResponse: K8sActionResponse = {
        ok: true,
        namespace: 'prod',
        name: 'api',
        output: 'restarted',
      };

      const firstPromise = service.rolloutRestart('prod', 'api', '  ');
      const firstReq = httpMock.expectOne('/api/k8s/rollout-restart');
      expect(firstReq.request.method).toBe('POST');
      expect(firstReq.request.body).toEqual({ namespace: 'prod', name: 'api' });
      firstReq.flush(mockResponse);
      expect(await firstPromise).toEqual(mockResponse);

      const secondPromise = service.rolloutRestart('prod', 'api', '  eu-prod  ');
      const secondReq = httpMock.expectOne('/api/k8s/rollout-restart');
      expect(secondReq.request.method).toBe('POST');
      expect(secondReq.request.body).toEqual({
        namespace: 'prod',
        name: 'api',
        context: 'eu-prod',
      });
      secondReq.flush({ ...mockResponse, context: 'eu-prod' });
      expect(await secondPromise).toEqual({ ...mockResponse, context: 'eu-prod' });
    });

    it('scales a deployment with and without trimmed context', async () => {
      const mockResponse: K8sActionResponse = {
        ok: true,
        namespace: 'prod',
        name: 'worker',
        replicas: 4,
        output: 'scaled',
      };

      const firstPromise = service.scaleDeployment('prod', 'worker', 4);
      const firstReq = httpMock.expectOne('/api/k8s/scale');
      expect(firstReq.request.method).toBe('POST');
      expect(firstReq.request.body).toEqual({ namespace: 'prod', name: 'worker', replicas: 4 });
      firstReq.flush(mockResponse);
      expect(await firstPromise).toEqual(mockResponse);

      const secondPromise = service.scaleDeployment('prod', 'worker', 0, '  eu-prod  ');
      const secondReq = httpMock.expectOne('/api/k8s/scale');
      expect(secondReq.request.method).toBe('POST');
      expect(secondReq.request.body).toEqual({
        namespace: 'prod',
        name: 'worker',
        replicas: 0,
        context: 'eu-prod',
      });
      secondReq.flush({ ...mockResponse, replicas: 0, context: 'eu-prod' });
      expect(await secondPromise).toEqual({ ...mockResponse, replicas: 0, context: 'eu-prod' });
    });

    it('deletes a pod with and without trimmed context', async () => {
      const mockResponse: K8sActionResponse = {
        ok: true,
        namespace: 'prod',
        name: 'api-0',
        deleted: 'api-0',
        output: 'pod "api-0" deleted',
      };

      const firstPromise = service.deletePod('prod', 'api-0');
      const firstReq = httpMock.expectOne('/api/k8s/pods/delete');
      expect(firstReq.request.method).toBe('POST');
      expect(firstReq.request.body).toEqual({ namespace: 'prod', name: 'api-0' });
      firstReq.flush(mockResponse);
      expect(await firstPromise).toEqual(mockResponse);

      const secondPromise = service.deletePod('prod', 'api-0', '  eu-prod  ');
      const secondReq = httpMock.expectOne('/api/k8s/pods/delete');
      expect(secondReq.request.method).toBe('POST');
      expect(secondReq.request.body).toEqual({
        namespace: 'prod',
        name: 'api-0',
        context: 'eu-prod',
      });
      secondReq.flush({ ...mockResponse, context: 'eu-prod' });
      expect(await secondPromise).toEqual({ ...mockResponse, context: 'eu-prod' });
    });

    it('sets kubernetes transport host', async () => {
      const mockResponse: K8sTransportResponse = {
        ok: true,
        transport: 'ssh',
        sshHostId: 'host-1',
        overview: createMockK8sOverview('eu-prod'),
      };

      const promise = service.setK8sTransport('host-1');
      const req = httpMock.expectOne('/api/k8s/transport');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ sshHostId: 'host-1' });
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });

    it('lists kubernetes nodes with and without encoded context', async () => {
      const mockResponse: { nodes: K8sNodeInfo[] } = {
        nodes: [
          {
            name: 'node-1',
            status: 'Ready',
            roles: ['control-plane'],
            version: 'v1.31.0',
          },
        ],
      };

      const firstPromise = service.listK8sNodes('   ');
      const firstReq = httpMock.expectOne('/api/k8s/nodes');
      expect(firstReq.request.method).toBe('GET');
      firstReq.flush(mockResponse);
      expect(await firstPromise).toEqual(mockResponse);

      const secondPromise = service.listK8sNodes('  eu/west 1  ');
      const secondReq = httpMock.expectOne('/api/k8s/nodes?context=eu%2Fwest%201');
      expect(secondReq.request.method).toBe('GET');
      secondReq.flush(mockResponse);
      expect(await secondPromise).toEqual(mockResponse);
    });

    it('creates a kubernetes namespace with and without labels', async () => {
      const mockResponse: K8sCreateNamespaceResponse = {
        created: true,
        name: 'staging',
        output: 'namespace/staging created',
        namespaces: ['default', 'staging'],
      };

      const firstPromise = service.createK8sNamespace('staging');
      const firstReq = httpMock.expectOne('/api/k8s/namespaces');
      expect(firstReq.request.method).toBe('POST');
      expect(firstReq.request.body).toEqual({ name: 'staging' });
      firstReq.flush(mockResponse);
      expect(await firstPromise).toEqual(mockResponse);

      const labels: Record<string, string> = { env: 'staging', team: 'platform' };
      const secondPromise = service.createK8sNamespace('staging', labels);
      const secondReq = httpMock.expectOne('/api/k8s/namespaces');
      expect(secondReq.request.method).toBe('POST');
      expect(secondReq.request.body).toEqual({ name: 'staging', labels });
      secondReq.flush(mockResponse);
      expect(await secondPromise).toEqual(mockResponse);
    });

    it('executes kubectl with and without optional namespace and sshHostId', async () => {
      const mockResponse: K8sExecResult = {
        command: 'get pods',
        args: ['get', 'pods'],
        transport: 'ssh',
        sshHostId: 'host-1',
        sshHostName: 'eu-bastion',
        ok: true,
        output: 'No resources found',
        durationMs: 140,
      };

      const firstPromise = service.execKubectl('get pods', '  ', '');
      const firstReq = httpMock.expectOne('/api/k8s/exec');
      expect(firstReq.request.method).toBe('POST');
      expect(firstReq.request.body).toEqual({ command: 'get pods' });
      firstReq.flush(mockResponse);
      expect(await firstPromise).toEqual(mockResponse);

      const secondPromise = service.execKubectl('get pods', '  prod  ', '  host-1  ');
      const secondReq = httpMock.expectOne('/api/k8s/exec');
      expect(secondReq.request.method).toBe('POST');
      expect(secondReq.request.body).toEqual({
        command: 'get pods',
        namespace: 'prod',
        sshHostId: 'host-1',
      });
      secondReq.flush(mockResponse);
      expect(await secondPromise).toEqual(mockResponse);
    });
  });

  describe('SSH deep ops', () => {
    it('resets a host key with encoded hostId and empty body', async () => {
      const mockResponse: SSHResetHostKeyResponse = {
        reset: true,
        hostId: 'ssh/node 1',
      };

      const promise = service.resetHostKey('ssh/node 1');
      const req = httpMock.expectOne('/api/ssh/hosts/ssh%2Fnode%201/reset-host-key');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(mockResponse);

      const result = await promise;
      expect(result).toEqual(mockResponse);
    });
  });

  describe('error propagation', () => {
    it('rejects with HttpErrorResponse when the backend returns an error status', async () => {
      const promise = service.inspectContainer('ws-1', 'missing');
      const req = httpMock.expectOne('/api/workspaces/ws-1/docker/containers/missing/inspect');
      req.flush({ error: 'container not found' }, { status: 404, statusText: 'Not Found' });

      await expect(promise).rejects.toBeInstanceOf(HttpErrorResponse);
    });
  });
});
