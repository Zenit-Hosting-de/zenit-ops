import { HttpErrorResponse, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import {
  APIConnectionMap,
  AgentBriefResponse,
  GraphIntelApiService,
  MultiProjectGraphSummary,
  MultiProjectImpactPayload,
} from './graph-intel-api.service';
import { CodeGraphSummary, GraphEdge, GraphImpactReport, GraphNode } from './models';

function createGraphNode(overrides: Partial<GraphNode> = {}): GraphNode {
  return {
    id: 'route:GET:/api/health',
    label: 'GET /api/health',
    kind: 'route',
    subsystem: 'server',
    inDegree: 1,
    outDegree: 0,
    degree: 1,
    ...overrides,
  };
}

function createGraphEdge(overrides: Partial<GraphEdge> = {}): GraphEdge {
  return {
    from: 'file:frontend/src/app/core/api.service.ts',
    to: 'route:GET:/api/health',
    relation: 'CALLS',
    confidence: 'EXTRACTED',
    ...overrides,
  };
}

function createAPIConnectionMap(): APIConnectionMap {
  return {
    summary: {
      totalEndpoints: 1,
      totalBackendRoutes: 1,
      totalFrontendCalls: 1,
      matchedCount: 1,
      methodMismatchCount: 0,
      brokenCallCount: 0,
      unusedRouteCount: 0,
      crossRepoConnections: 0,
      coveragePercent: 100,
      healthGrade: 'A',
      groups: [
        {
          group: 'health',
          totalEndpoints: 1,
          matchedCount: 1,
          methodMismatchCount: 0,
          brokenCallCount: 0,
          unusedRouteCount: 0,
          callerCount: 1,
        },
      ],
      summary: '1/1 endpoints matched',
    },
    endpoints: [
      {
        id: 'ep-health',
        method: 'GET',
        path: '/api/health',
        normPath: '/api/health',
        group: 'health',
        status: 'matched',
        backendLayer: 'backend',
        backendFile: 'internal/server/server.go',
        backendLine: 42,
        backendHandler: 'handleHealth',
        backendQueryParams: ['verbose'],
        frontendCallers: [
          {
            layer: 'frontend',
            file: 'frontend/src/app/core/api.service.ts',
            line: 18,
            method: 'GET',
            rawUrl: '/api/health',
            queryParams: ['verbose'],
            responseType: 'HealthStatus',
            status: 'matched',
          },
        ],
        mismatchDetails: [],
        graphNodeId: 'route:GET:/api/health',
      },
    ],
    graphNodes: [createGraphNode()],
    graphEdges: [createGraphEdge()],
  };
}

function createCodeGraphSummary(overrides: Partial<CodeGraphSummary> = {}): CodeGraphSummary {
  const node = createGraphNode();
  return {
    rootPath: '/repos/zenit-ops',
    layerId: 'backend',
    layerName: 'Backend',
    generatedAt: '2026-12-27T12:00:00Z',
    fileCount: 10,
    nodeCount: 25,
    edgeCount: 40,
    subsystemCount: 3,
    languages: { Go: 10 },
    subsystems: [
      {
        name: 'server',
        nodeCount: 10,
        edgeCount: 15,
        topNodes: [node.id],
      },
    ],
    godNodes: [node],
    nodes: [node],
    edges: [createGraphEdge()],
    estimatedTokenSavings: '82%',
    ...overrides,
  };
}

function createMultiProjectGraphSummary(
  overrides: Partial<MultiProjectGraphSummary> = {},
): MultiProjectGraphSummary {
  const backendLayer = createCodeGraphSummary();
  const apiConnections = createAPIConnectionMap();
  return {
    workspaceId: 'ws-main',
    workspaceName: 'Zenit Ops',
    workspaceIds: ['ws-main', 'ws-ui'],
    generatedAt: '2026-12-27T12:00:00Z',
    layerCount: 2,
    totalFiles: 20,
    totalNodes: 50,
    totalEdges: 80,
    crossLayerLinks: [
      {
        fromLayer: 'frontend',
        fromNode: 'file:frontend/src/app/core/api.service.ts',
        toLayer: 'backend',
        toNode: 'route:GET:/api/health',
        relation: 'CALLS',
        route: '/api/health',
        package: '@zenit-hosting/zenit-ui',
      },
    ],
    projectMatrix: [
      {
        fromLayer: 'frontend',
        fromName: 'Frontend',
        toLayer: 'backend',
        toName: 'Backend',
        totalLinks: 1,
        apiLinkCount: 1,
        importLinkCount: 0,
        contractCount: 1,
        sampleEndpoints: ['GET /api/health'],
        samplePackages: ['@zenit-hosting/zenit-ui'],
      },
    ],
    apiConnections,
    layers: [backendLayer],
    layerGraphs: [backendLayer],
    unified: createCodeGraphSummary({ layerId: 'unified', layerName: 'Unified' }),
    ...overrides,
  };
}

function createGraphImpactReport(): GraphImpactReport {
  const seed = createGraphNode({
    id: 'file:internal/server/server.go',
    label: 'server.go',
    kind: 'file',
    file: 'internal/server/server.go',
    line: 1,
  });
  const routeNode = createGraphNode();
  return {
    targets: ['internal/server/server.go'],
    resolvedSeeds: [seed],
    maxHops: 2,
    riskLevel: 'medium',
    riskScore: 48,
    directCount: 1,
    transitiveCount: 1,
    affectedNodes: [
      {
        node: routeNode,
        distance: 1,
        via: 'ROUTES_TO',
        impactKind: 'route',
        score: 0.9,
      },
    ],
    affectedRoutes: [routeNode],
    affectedTests: [],
    coChangeFiles: ['internal/server/server_test.go'],
    affectedSubsystems: ['server'],
    summary: 'Medium impact across 1 route',
    recommendedCommands: ['go test ./internal/server/...'],
  };
}

function createAgentBriefResponse(
  overrides: Partial<AgentBriefResponse> = {},
): AgentBriefResponse {
  return {
    rootPath: '/repos/zenit-ops',
    generatedAt: '2026-12-27T12:00:00Z',
    totalFiles: 120,
    totalNodes: 640,
    totalEdges: 980,
    healthScore: 91,
    healthGrade: 'A',
    modularity: 0.74,
    contractCoverage: 96.5,
    cycleCount: 0,
    estimatedTokens: 1150,
    topGodNodes: ['internal/server/server.go'],
    keySubsystems: ['server', 'codegraph'],
    activeWarnings: [],
    briefMarkdown: 'Zenit Ops architecture brief',
    summary: 'Healthy codebase with zero cycles',
    ...overrides,
  };
}

describe('GraphIntelApiService', () => {
  let service: GraphIntelApiService;
  let httpMock: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(GraphIntelApiService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
  });

  describe('getAPIConnections', () => {
    it('requests API connections without query params and encodes workspaceId', async () => {
      const expected = createAPIConnectionMap();
      const promise = service.getAPIConnections('ws/alpha beta');

      const req = httpMock.expectOne('/api/workspaces/ws%2Falpha%20beta/graph/api-connections');
      expect(req.request.method).toBe('GET');
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('sets layer query param when layer is provided without federated', async () => {
      const expected = createAPIConnectionMap();
      const promise = service.getAPIConnections('ws-1', { layer: 'backend' });

      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/api-connections?layer=backend');
      expect(req.request.method).toBe('GET');
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('URL-encodes layer query param values via URLSearchParams', async () => {
      const promise = service.getAPIConnections('ws-1', { layer: 'api/v1 core' });

      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/api-connections?layer=api%2Fv1+core',
      );
      expect(req.request.method).toBe('GET');
      req.flush(createAPIConnectionMap());

      await promise;
    });

    it('sets federated=true and omits layer when both are set', async () => {
      const promise = service.getAPIConnections('ws-1', { federated: true, layer: 'frontend' });

      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/api-connections?federated=true');
      expect(req.request.method).toBe('GET');
      req.flush(createAPIConnectionMap());

      await promise;
    });

    it('sets layer when federated is explicitly false', async () => {
      const promise = service.getAPIConnections('ws-1', { federated: false, layer: 'frontend' });

      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/api-connections?layer=frontend');
      expect(req.request.method).toBe('GET');
      req.flush(createAPIConnectionMap());

      await promise;
    });

    it('omits query string when federated is false and layer is empty', async () => {
      const promise = service.getAPIConnections('ws-1', { federated: false, layer: '' });

      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/api-connections');
      expect(req.request.method).toBe('GET');
      req.flush(createAPIConnectionMap());

      await promise;
    });

    it('rejects with HttpErrorResponse on server error', async () => {
      const promise = service.getAPIConnections('ws-1');

      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/api-connections');
      req.flush({ error: 'graph unavailable' }, { status: 500, statusText: 'Server Error' });

      await expect(promise).rejects.toMatchObject({ status: 500, statusText: 'Server Error' });
      await expect(promise).rejects.toBeInstanceOf(HttpErrorResponse);
    });
  });

  describe('getFederatedGraph', () => {
    it('fetches federated graph summary with encoded workspaceId', async () => {
      const expected = createMultiProjectGraphSummary();
      const promise = service.getFederatedGraph('team/core repo');

      const req = httpMock.expectOne('/api/workspaces/team%2Fcore%20repo/graph/federated');
      expect(req.request.method).toBe('GET');
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('rejects with HttpErrorResponse when workspace graph is not found', async () => {
      const promise = service.getFederatedGraph('missing-ws');

      const req = httpMock.expectOne('/api/workspaces/missing-ws/graph/federated');
      req.flush({ error: 'not found' }, { status: 404, statusText: 'Not Found' });

      await expect(promise).rejects.toMatchObject({ status: 404, statusText: 'Not Found' });
      await expect(promise).rejects.toBeInstanceOf(HttpErrorResponse);
    });
  });

  describe('buildMultiProjectGraph', () => {
    it('posts workspaceIds array and returns multi-project summary', async () => {
      const expected = createMultiProjectGraphSummary({ workspaceIds: ['ws-1', 'ws-2'] });
      const promise = service.buildMultiProjectGraph(['ws-1', 'ws-2']);

      const req = httpMock.expectOne('/api/graph/multi-project');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ workspaceIds: ['ws-1', 'ws-2'] });
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('posts empty workspaceIds array unchanged', async () => {
      const expected = createMultiProjectGraphSummary({ workspaceIds: [] });
      const promise = service.buildMultiProjectGraph([]);

      const req = httpMock.expectOne('/api/graph/multi-project');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ workspaceIds: [] });
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('rejects with HttpErrorResponse on HTTP 400', async () => {
      const promise = service.buildMultiProjectGraph(['bad-id']);

      const req = httpMock.expectOne('/api/graph/multi-project');
      req.flush({ error: 'invalid workspace' }, { status: 400, statusText: 'Bad Request' });

      await expect(promise).rejects.toMatchObject({ status: 400, statusText: 'Bad Request' });
      await expect(promise).rejects.toBeInstanceOf(HttpErrorResponse);
    });
  });

  describe('simulateMultiProjectImpact', () => {
    it('posts full impact payload and returns GraphImpactReport', async () => {
      const payload: MultiProjectImpactPayload = {
        workspaceIds: ['ws-1', 'ws-2'],
        workspaceId: 'ws-1',
        target: 'internal/server/server.go',
        maxDepth: 3,
      };
      const expected = createGraphImpactReport();
      const promise = service.simulateMultiProjectImpact(payload);

      const req = httpMock.expectOne('/api/graph/multi-project/impact');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('posts minimal impact payload without extra properties', async () => {
      const payload: MultiProjectImpactPayload = {
        target: 'internal/codegraph/api_connections.go',
      };
      const expected = createGraphImpactReport();
      const promise = service.simulateMultiProjectImpact(payload);

      const req = httpMock.expectOne('/api/graph/multi-project/impact');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ target: 'internal/codegraph/api_connections.go' });
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('rejects with HttpErrorResponse on HTTP 500', async () => {
      const promise = service.simulateMultiProjectImpact({ target: 'server.go' });

      const req = httpMock.expectOne('/api/graph/multi-project/impact');
      req.flush({ error: 'simulation failed' }, { status: 500, statusText: 'Server Error' });

      await expect(promise).rejects.toMatchObject({ status: 500, statusText: 'Server Error' });
      await expect(promise).rejects.toBeInstanceOf(HttpErrorResponse);
    });
  });

  describe('getAgentBrief', () => {
    it('requests brief without query params and encodes workspaceId', async () => {
      const expected = createAgentBriefResponse();
      const promise = service.getAgentBrief('ws/ops 1');

      const req = httpMock.expectOne('/api/workspaces/ws%2Fops%201/graph/brief');
      expect(req.request.method).toBe('GET');
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('serializes layer, rounded maxTokens, and write=true in order', async () => {
      const expected = createAgentBriefResponse({ writtenPath: '.agent/CODEGRAPH_BRIEF.md' });
      const promise = service.getAgentBrief('ws-1', {
        layer: 'backend',
        maxTokens: 1200.6,
        write: true,
      });

      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/brief?layer=backend&maxTokens=1201&write=true',
      );
      expect(req.request.method).toBe('GET');
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('rounds fractional maxTokens down when below .5', async () => {
      const promise = service.getAgentBrief('ws-1', { maxTokens: 800.4 });

      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/brief?maxTokens=800');
      expect(req.request.method).toBe('GET');
      req.flush(createAgentBriefResponse());

      await promise;
    });

    it('omits maxTokens when zero, negative, or NaN', async () => {
      for (const maxTokens of [0, -50, Number.NaN]) {
        const promise = service.getAgentBrief('ws-1', { maxTokens });

        const req = httpMock.expectOne('/api/workspaces/ws-1/graph/brief');
        expect(req.request.method).toBe('GET');
        req.flush(createAgentBriefResponse());

        await promise;
      }
    });

    it('omits empty layer and false write flag', async () => {
      const promise = service.getAgentBrief('ws-1', { layer: '', write: false });

      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/brief');
      expect(req.request.method).toBe('GET');
      req.flush(createAgentBriefResponse());

      await promise;
    });

    it('supports setting only write=true', async () => {
      const expected = createAgentBriefResponse({ writtenPath: '.agent/brief.md' });
      const promise = service.getAgentBrief('ws-1', { write: true });

      const req = httpMock.expectOne('/api/workspaces/ws-1/graph/brief?write=true');
      expect(req.request.method).toBe('GET');
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('rejects with HttpErrorResponse on HTTP 404', async () => {
      const promise = service.getAgentBrief('missing-ws');

      const req = httpMock.expectOne('/api/workspaces/missing-ws/graph/brief');
      req.flush({ error: 'not found' }, { status: 404, statusText: 'Not Found' });

      await expect(promise).rejects.toMatchObject({ status: 404, statusText: 'Not Found' });
      await expect(promise).rejects.toBeInstanceOf(HttpErrorResponse);
    });
  });
});
