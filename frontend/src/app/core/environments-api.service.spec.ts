import { HttpErrorResponse, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { EnvironmentsApiService } from './environments-api.service';
import type {
  DBQueryRequest,
  DBQueryResult,
  DBTablesResponse,
  EnvBrowserTestRequest,
  EnvBrowserTestResult,
  EnvHealthProbeResult,
  EnvKnowledgeCreateRequest,
  EnvKnowledgeEntry,
  EnvPodLogsResult,
  EnvSQLSnippet,
  EnvSQLSnippetCreateRequest,
  Environment,
  EnvironmentInput,
  EnvironmentK8sSnapshot,
  EnvironmentPresetRequest,
} from './environments.models';

function makeEnvironment(overrides: Partial<Environment> = {}): Environment {
  return {
    id: 'env-staging',
    workspaceId: 'ws-main',
    name: 'Staging',
    slug: 'staging',
    kind: 'staging',
    protected: false,
    baseUrl: 'https://staging.example.com',
    healthUrl: 'https://staging.example.com/healthz',
    kubeContext: 'zenit-eu',
    kubeNamespace: 'app-staging',
    tags: ['eu', 'staging'],
    ...overrides,
  };
}

describe('EnvironmentsApiService', () => {
  let service: EnvironmentsApiService;
  let httpMock: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(EnvironmentsApiService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
  });

  describe('environment CRUD and presets', () => {
    it('lists environments for a workspace with URL-encoded workspace ID', async () => {
      const response: { environments: Environment[] } = {
        environments: [
          makeEnvironment({ id: 'env-prod', name: 'Production', slug: 'prod', kind: 'prod', protected: true }),
          makeEnvironment({ workspaceId: 'ws/alpha beta' }),
        ],
      };

      const promise = service.listEnvironments('ws/alpha beta');
      const req = httpMock.expectOne('/api/workspaces/ws%2Falpha%20beta/environments');
      expect(req.request.method).toBe('GET');
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('creates an environment with full input payload', async () => {
      const input: EnvironmentInput = {
        name: 'QA Preview',
        slug: 'qa-preview',
        kind: 'qa',
        protected: false,
        description: 'Isolated QA environment',
        baseUrl: 'https://qa.example.com',
        healthUrl: 'https://qa.example.com/healthz',
        loginUrl: 'https://qa.example.com/login',
        testRoutes: ['/', '/dashboard', '/settings'],
        kubeContext: 'zenit-eu',
        kubeNamespace: 'app-qa',
        credentials: [
          {
            id: 'cred-1',
            label: 'QA Admin',
            role: 'admin',
            username: 'qa-admin@example.com',
            hasPassword: true,
          },
        ],
        database: {
          enabled: true,
          engine: 'postgres',
          accessMode: 'ssh_k8s_exec',
          sshHostId: 'ssh-1',
          database: 'app_qa',
          username: 'readonly_user',
          readOnly: true,
          kubeNamespace: 'app-qa',
          kubeService: 'postgres',
          kubePodSelector: 'app=postgres',
          kubeContainer: 'postgres',
        },
        links: [
          {
            id: 'link-1',
            kind: 'repo',
            label: 'Backend Repo',
            target: 'backend',
          },
        ],
        tags: ['qa', 'preview'],
      };
      const created = makeEnvironment({
        id: 'env-qa',
        name: input.name,
        slug: 'qa-preview',
        kind: 'qa',
      });

      const promise = service.createEnvironment('ws-main', input);
      const req = httpMock.expectOne('/api/workspaces/ws-main/environments');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(input);
      req.flush(created);

      await expect(promise).resolves.toEqual(created);
    });

    it('creates presets with an empty default payload when omitted', async () => {
      const response: { environments: Environment[] } = {
        environments: [
          makeEnvironment({ id: 'env-prod', name: 'Production', slug: 'prod', kind: 'prod', protected: true }),
          makeEnvironment({ id: 'env-dev', name: 'Development', slug: 'dev', kind: 'dev' }),
        ],
      };

      const promise = service.createPreset('ws-main');
      const req = httpMock.expectOne('/api/workspaces/ws-main/environments/preset');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('creates presets with an explicit request payload', async () => {
      const presetReq: EnvironmentPresetRequest = {
        projectName: 'Billing Platform',
        prodNamespace: 'billing-prod',
        devNamespace: 'billing-dev',
        prodUrl: 'https://billing.example.com',
        devUrl: 'https://billing-dev.example.com',
      };
      const response: { environments: Environment[] } = {
        environments: [
          makeEnvironment({ id: 'env-prod', kind: 'prod', protected: true, kubeNamespace: 'billing-prod' }),
          makeEnvironment({ id: 'env-dev', kind: 'dev', kubeNamespace: 'billing-dev' }),
        ],
      };

      const promise = service.createPreset('ws/billing', presetReq);
      const req = httpMock.expectOne('/api/workspaces/ws%2Fbilling/environments/preset');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(presetReq);
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('updates an environment via PUT with URL-encoded IDs', async () => {
      const input: EnvironmentInput = {
        name: 'Staging EU',
        kind: 'staging',
        protected: true,
        baseUrl: 'https://eu-staging.example.com',
      };
      const updated = makeEnvironment({
        id: 'env/staging 1',
        workspaceId: 'ws/main',
        name: 'Staging EU',
        protected: true,
        baseUrl: 'https://eu-staging.example.com',
      });

      const promise = service.updateEnvironment('ws/main', 'env/staging 1', input);
      const req = httpMock.expectOne('/api/workspaces/ws%2Fmain/environments/env%2Fstaging%201');
      expect(req.request.method).toBe('PUT');
      expect(req.request.body).toEqual(input);
      req.flush(updated);

      await expect(promise).resolves.toEqual(updated);
    });

    it('deletes an environment via DELETE with URL-encoded IDs', async () => {
      const response: { deleted: string } = { deleted: 'env/old 2' };

      const promise = service.deleteEnvironment('ws/main', 'env/old 2');
      const req = httpMock.expectOne('/api/workspaces/ws%2Fmain/environments/env%2Fold%202');
      expect(req.request.method).toBe('DELETE');
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });
  });

  describe('kubernetes snapshot and pod logs', () => {
    it('fetches the kubernetes snapshot for an environment', async () => {
      const snapshot: EnvironmentK8sSnapshot = {
        namespace: 'app-staging',
        kubeContext: 'zenit-eu',
        pods: [
          {
            name: 'api-0',
            namespace: 'app-staging',
            phase: 'Running',
            ready: '1/1',
            restarts: 0,
            node: 'node-1',
          },
        ],
        deployments: [
          {
            name: 'api',
            namespace: 'app-staging',
            ready: 1,
            desired: 1,
            available: 1,
            updated: 1,
          },
        ],
        services: [
          {
            name: 'api',
            namespace: 'app-staging',
            type: 'ClusterIP',
            clusterIP: '10.0.0.10',
            ports: ['8080/TCP'],
          },
        ],
        ingresses: [
          {
            name: 'api-ingress',
            namespace: 'app-staging',
            className: 'nginx',
            hosts: ['staging.example.com'],
            addresses: ['203.0.113.10'],
          },
        ],
      };

      const promise = service.getEnvironmentK8s('ws-1', 'env/1');
      const req = httpMock.expectOne('/api/workspaces/ws-1/environments/env%2F1/k8s');
      expect(req.request.method).toBe('GET');
      req.flush(snapshot);

      await expect(promise).resolves.toEqual(snapshot);
    });

    it('fetches pod logs with default tail=120', async () => {
      const result: EnvPodLogsResult = {
        namespace: 'app-staging',
        podName: 'api-pod-0',
        tail: 120,
        logs: 'server started\nready',
      };

      const promise = service.getK8sPodLogs('ws-1', 'env-1', 'api-pod-0');
      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/environments/env-1/k8s/pods/api-pod-0/logs?tail=120',
      );
      expect(req.request.method).toBe('GET');
      expect(req.request.urlWithParams).toBe(
        '/api/workspaces/ws-1/environments/env-1/k8s/pods/api-pod-0/logs?tail=120',
      );
      req.flush(result);

      await expect(promise).resolves.toEqual(result);
    });

    it('fetches pod logs with custom tail and URL-encodes podName, wsId, and envId', async () => {
      const result: EnvPodLogsResult = {
        namespace: 'app-staging',
        podName: 'pod/api v1:0?raw=1',
        tail: 500,
        logs: 'line 1\nline 2',
      };

      const promise = service.getK8sPodLogs('ws/a b', 'env/c?d', 'pod/api v1:0?raw=1', 500);
      const expectedUrl =
        '/api/workspaces/ws%2Fa%20b/environments/env%2Fc%3Fd/k8s/pods/pod%2Fapi%20v1%3A0%3Fraw%3D1/logs?tail=500';
      const req = httpMock.expectOne(expectedUrl);
      expect(req.request.method).toBe('GET');
      expect(req.request.urlWithParams).toBe(expectedUrl);
      req.flush(result);

      await expect(promise).resolves.toEqual(result);
    });
  });

  describe('knowledge entries', () => {
    it('adds a knowledge entry to an environment', async () => {
      const payload: EnvKnowledgeCreateRequest = {
        category: 'auth',
        title: 'SSO Redirect URI',
        content: 'Callback URL must match https://staging.example.com/callback',
        tags: ['sso', 'oauth'],
      };
      const entry: EnvKnowledgeEntry = {
        id: 'kn-1',
        category: payload.category,
        title: payload.title,
        content: payload.content,
        tags: payload.tags,
        source: 'user',
      };
      const response: { entry: EnvKnowledgeEntry; environment: Environment } = {
        entry,
        environment: makeEnvironment({ id: 'env-1', knowledge: [entry] }),
      };

      const promise = service.addKnowledge('ws-1', 'env-1', payload);
      const req = httpMock.expectOne('/api/workspaces/ws-1/environments/env-1/knowledge');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('deletes a knowledge entry with URL-encoded IDs', async () => {
      const response: { deleted: string } = { deleted: 'kn/a b' };

      const promise = service.deleteKnowledge('ws/1', 'env/2', 'kn/a b');
      const req = httpMock.expectOne(
        '/api/workspaces/ws%2F1/environments/env%2F2/knowledge/kn%2Fa%20b',
      );
      expect(req.request.method).toBe('DELETE');
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });
  });

  describe('database operations and SQL snippets', () => {
    it('tests the database connection with an empty JSON body', async () => {
      const result: DBQueryResult = {
        ok: true,
        accessPath: 'ssh_k8s_exec',
        columns: ['ok'],
        rows: [[1]],
        rowCount: 1,
        durationMs: 42,
      };

      const promise = service.testDatabase('ws-1', 'env-db');
      const req = httpMock.expectOne('/api/workspaces/ws-1/environments/env-db/db/test');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(result);

      await expect(promise).resolves.toEqual(result);
    });

    it('lists database tables for an environment', async () => {
      const response: DBTablesResponse = {
        accessPath: 'direct',
        tables: [
          {
            schema: 'public',
            name: 'users',
            type: 'BASE TABLE',
            rowEstimate: 1200,
            sizeBytes: 65536,
            sizePretty: '64 kB',
            columns: [
              { name: 'id', type: 'uuid', nullable: false },
              { name: 'email', type: 'text', nullable: false },
            ],
          },
        ],
      };

      const promise = service.listDatabaseTables('ws/1', 'env-db');
      const req = httpMock.expectOne('/api/workspaces/ws%2F1/environments/env-db/db/tables');
      expect(req.request.method).toBe('GET');
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('queries the database with query text and maxRows', async () => {
      const queryReq: DBQueryRequest = {
        query: 'SELECT id, email FROM users ORDER BY id LIMIT 10',
        maxRows: 50,
      };
      const result: DBQueryResult = {
        ok: true,
        accessPath: 'ssh_tunnel',
        columns: ['id', 'email'],
        rows: [['u-1', 'dev@example.com']],
        rowCount: 1,
        durationMs: 18,
        truncated: false,
      };

      const promise = service.queryDatabase('ws-1', 'env-db', queryReq);
      const req = httpMock.expectOne('/api/workspaces/ws-1/environments/env-db/db/query');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(queryReq);
      req.flush(result);

      await expect(promise).resolves.toEqual(result);
    });

    it('lists SQL snippets for an environment', async () => {
      const response: { snippets: EnvSQLSnippet[] } = {
        snippets: [
          {
            id: 'snip-1',
            name: 'Active sessions',
            description: 'Counts recent sessions',
            query: 'SELECT count(*) FROM sessions',
            category: 'diagnostics',
            builtIn: true,
          },
        ],
      };

      const promise = service.listDBSnippets('ws-1', 'env-db');
      const req = httpMock.expectOne('/api/workspaces/ws-1/environments/env-db/db/snippets');
      expect(req.request.method).toBe('GET');
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('creates a SQL snippet with the given request payload', async () => {
      const createReq: EnvSQLSnippetCreateRequest = {
        name: 'Table sizes',
        description: 'Top tables by size',
        query: 'SELECT relname FROM pg_class LIMIT 20',
        category: 'storage',
      };
      const created: EnvSQLSnippet = {
        id: 'snip-2',
        ...createReq,
        builtIn: false,
      };

      const promise = service.createDBSnippet('ws-1', 'env-db', createReq);
      const req = httpMock.expectOne('/api/workspaces/ws-1/environments/env-db/db/snippets');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(createReq);
      req.flush(created);

      await expect(promise).resolves.toEqual(created);
    });

    it('deletes a SQL snippet with URL-encoded IDs', async () => {
      const response: { deleted: string } = { deleted: 'snip/x y' };

      const promise = service.deleteDBSnippet('ws/1', 'env/db', 'snip/x y');
      const req = httpMock.expectOne(
        '/api/workspaces/ws%2F1/environments/env%2Fdb/db/snippets/snip%2Fx%20y',
      );
      expect(req.request.method).toBe('DELETE');
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });
  });

  describe('browser test and health probe', () => {
    it('runs a browser test with audit/ai_qa parameters', async () => {
      const testReq: EnvBrowserTestRequest = {
        mode: 'audit',
        url: 'https://staging.example.com/dashboard',
        credentialId: 'cred-1',
        instructions: 'Verify dashboard loads cleanly',
        provider: 'claude',
      };
      const result: EnvBrowserTestResult = {
        mode: 'audit',
        status: 'completed',
        jobId: 'job-99',
        message: 'Audit passed',
        auditReport: {
          url: 'https://staging.example.com/dashboard',
          title: 'Dashboard',
          lang: 'en',
          hasViewport: true,
          auditedAt: '2026-12-27T12:00:00Z',
          durationMs: 320,
          overallScore: 95,
          a11yScore: 98,
          perfScore: 92,
          hygieneScore: 96,
          grade: 'A',
          metrics: {
            ttfbMs: 45,
            domContentLoadedMs: 120,
            loadTimeMs: 260,
            domNodeCount: 240,
            resourceCount: 14,
            imageCount: 3,
            missingAltImages: 0,
            unlabeledControls: 0,
            duplicateIdCount: 0,
            headingCount: 5,
            h1Count: 1,
            consoleErrors: 0,
            networkErrors: 0,
          },
          findings: [],
          summary: 'No critical issues detected.',
        },
      };

      const promise = service.runBrowserTest('ws-1', 'env-1', testReq);
      const req = httpMock.expectOne('/api/workspaces/ws-1/environments/env-1/browser-test');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(testReq);
      req.flush(result);

      await expect(promise).resolves.toEqual(result);
    });

    it('probes environment health with an empty JSON body', async () => {
      const probeResult: EnvHealthProbeResult = {
        ok: true,
        url: 'https://staging.example.com/healthz',
        statusCode: 200,
        statusText: 'OK',
        latencyMs: 37,
        finalUrl: 'https://staging.example.com/healthz',
        checkedAt: '2026-12-27T12:05:00Z',
      };

      const promise = service.probeHealth('ws-1', 'env-1');
      const req = httpMock.expectOne('/api/workspaces/ws-1/environments/env-1/health');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(probeResult);

      await expect(promise).resolves.toEqual(probeResult);
    });
  });

  describe('error propagation', () => {
    it('rejects with HttpErrorResponse when deleting a protected environment fails', async () => {
      const promise = service.deleteEnvironment('ws-1', 'env-prod');
      const req = httpMock.expectOne('/api/workspaces/ws-1/environments/env-prod');
      expect(req.request.method).toBe('DELETE');
      req.flush(
        { error: 'environment is protected' },
        { status: 403, statusText: 'Forbidden' },
      );

      let caught: unknown;
      try {
        await promise;
      } catch (error: unknown) {
        caught = error;
      }

      expect(caught).toBeInstanceOf(HttpErrorResponse);
      if (caught instanceof HttpErrorResponse) {
        expect(caught.status).toBe(403);
        expect(caught.error).toEqual({ error: 'environment is protected' });
      }
    });

    it('rejects with HttpErrorResponse when a database query fails', async () => {
      const promise = service.queryDatabase('ws-1', 'env-db', { query: 'SELECT 1' });
      const req = httpMock.expectOne('/api/workspaces/ws-1/environments/env-db/db/query');
      expect(req.request.method).toBe('POST');
      req.flush(
        { error: 'connection refused' },
        { status: 500, statusText: 'Internal Server Error' },
      );

      let caught: unknown;
      try {
        await promise;
      } catch (error: unknown) {
        caught = error;
      }

      expect(caught).toBeInstanceOf(HttpErrorResponse);
      if (caught instanceof HttpErrorResponse) {
        expect(caught.status).toBe(500);
        expect(caught.error).toEqual({ error: 'connection refused' });
      }
    });
  });
});
