import { HttpErrorResponse, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { WorkspaceRuntimeState } from './models';
import {
  SUBAGENT_CATEGORY_META,
  SubagentsApiService,
  resolveSubagentCategoryMeta,
  type SubagentAgentFile,
  type SubagentCatalogResponse,
  type SubagentCleanupResult,
  type SubagentDeleteResponse,
  type SubagentInstallPayload,
  type SubagentInstallResponse,
  type SubagentMergeResult,
  type SubagentMergeStrategy,
  type SubagentRunRecord,
  type SubagentSaveSpecResponse,
  type SubagentSpawnRequestPayload,
  type SubagentSpecConfig,
  type SubagentWorktreeDiff,
} from './subagents-api.service';

function makeRuntime(workspaceId: string): WorkspaceRuntimeState {
  return {
    workspaceId,
    status: 'RUNNING',
    queue: [],
  };
}

function makeRunRecord(overrides: Partial<SubagentRunRecord> = {}): SubagentRunRecord {
  return {
    id: 'run-1',
    jobId: 'job-1',
    workspaceId: 'ws-1',
    spanId: 'span-1',
    subagentId: 'security-auditor',
    repoPath: '/repos/zenit-ops',
    workDir: '/repos/zenit-ops/.worktrees/run-1',
    provider: 'claude',
    prompt: 'Audit auth flow',
    status: 'RUNNING',
    createdAt: '2026-12-27T12:00:00Z',
    runtimeSec: 4,
    ...overrides,
  };
}

function makeAgentFile(overrides: Partial<SubagentAgentFile> = {}): SubagentAgentFile {
  return {
    name: 'security-auditor.md',
    path: '.agent/agents/security-auditor.md',
    content: '---\nid: security-auditor\n---\nAudit code.',
    ...overrides,
  };
}

describe('resolveSubagentCategoryMeta', () => {
  it('resolves known string categories case-insensitively with trimming', () => {
    const result = resolveSubagentCategoryMeta('  Security  ');
    const expected = SUBAGENT_CATEGORY_META.find((c) => c.id === 'security');

    expect(expected).toBeDefined();
    expect(result).toEqual(expected);
  });

  it('capitalizes unknown string categories with default category icon', () => {
    const result = resolveSubagentCategoryMeta('  observability  ');

    expect(result).toEqual({
      id: 'observability',
      label: 'Observability',
      icon: 'category',
    });
  });

  it('returns fallback metadata for empty or whitespace-only strings', () => {
    const result = resolveSubagentCategoryMeta('   ');

    expect(result).toEqual({
      id: '',
      label: 'Sonstiges',
      icon: 'category',
    });
  });

  it('merges object metadata with known category defaults when fields are missing', () => {
    const result = resolveSubagentCategoryMeta({ id: 'testing', label: '' });
    const known = SUBAGENT_CATEGORY_META.find((c) => c.id === 'testing');

    expect(known).toBeDefined();
    expect(result).toEqual({
      id: 'testing',
      label: known?.label,
      icon: known?.icon,
      description: known?.description,
    });
  });

  it('preserves explicit object metadata overrides for known categories', () => {
    const result = resolveSubagentCategoryMeta({
      id: 'api',
      label: 'Custom API',
      icon: 'hub',
      description: 'Custom description',
    });

    expect(result).toEqual({
      id: 'api',
      label: 'Custom API',
      icon: 'hub',
      description: 'Custom description',
    });
  });

  it('falls back to id and category icon for unknown object metadata with empty label', () => {
    const result = resolveSubagentCategoryMeta({ id: 'custom-domain', label: '' });

    expect(result).toEqual({
      id: 'custom-domain',
      label: 'custom-domain',
      icon: 'category',
      description: undefined,
    });
  });
});

describe('SubagentsApiService', () => {
  let service: SubagentsApiService;
  let httpMock: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(SubagentsApiService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
  });

  describe('getCatalog', () => {
    it('requests the subagent catalog via GET', async () => {
      const response: SubagentCatalogResponse = {
        templates: [
          {
            id: 'tpl-security',
            title: 'Security Auditor',
            description: 'Audits vulnerabilities',
            category: 'security',
            icon: 'shield',
            tags: ['owasp', 'auth'],
            recommended: true,
            spec: { id: 'security-auditor', tier: 'pro', access: 'read-only' },
          },
        ],
        categories: ['security', { id: 'quality', label: 'Code-Qualität' }],
      };

      const promise = service.getCatalog();
      const req = httpMock.expectOne('/api/subagents/catalog');
      expect(req.request.method).toBe('GET');
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });
  });

  describe('listWorkspaceAgents', () => {
    it('requests workspace agents without query string when layerId is omitted', async () => {
      const workspaceId = 'ws/alpha one';
      const response = { agents: [makeAgentFile()] };

      const promise = service.listWorkspaceAgents(workspaceId);
      const req = httpMock.expectOne('/api/workspaces/ws%2Falpha%20one/agents');
      expect(req.request.method).toBe('GET');
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('omits layerId query param when layerId is whitespace-only', async () => {
      const response = { agents: [] as SubagentAgentFile[] };

      const promise = service.listWorkspaceAgents('ws-1', '   ');
      const req = httpMock.expectOne('/api/workspaces/ws-1/agents');
      expect(req.request.method).toBe('GET');
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('trims and encodes layerId query param when provided', async () => {
      const response = { agents: [makeAgentFile()] };

      const promise = service.listWorkspaceAgents('ws-1', '  layer/api?v=2  ');
      const req = httpMock.expectOne('/api/workspaces/ws-1/agents?layerId=layer%2Fapi%3Fv%3D2');
      expect(req.request.method).toBe('GET');
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });
  });

  describe('installTemplates', () => {
    it('posts bulk install payload with layerId and overwrite', async () => {
      const payload: SubagentInstallPayload = {
        templateIds: ['security-auditor', 'code-quality'],
        overwrite: true,
        layerId: 'backend',
      };
      const response: SubagentInstallResponse = {
        installed: [{ id: 'security-auditor' }, { id: 'code-quality' }],
        agents: [makeAgentFile()],
      };

      const promise = service.installTemplates('ws/main', payload);
      const req = httpMock.expectOne('/api/workspaces/ws%2Fmain/agents/install');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('posts single templateId payload', async () => {
      const payload: SubagentInstallPayload = {
        templateId: 'qa-browser-tester',
        overwrite: false,
      };
      const response: SubagentInstallResponse = {
        installed: [{ id: 'qa-browser-tester' }],
        agents: [makeAgentFile({ name: 'qa-browser-tester.md' })],
      };

      const promise = service.installTemplates('ws-1', payload);
      const req = httpMock.expectOne('/api/workspaces/ws-1/agents/install');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });
  });

  describe('saveSubagentSpec', () => {
    it('puts updated spec with encoded workspaceId and agent name', async () => {
      const spec: SubagentSpecConfig & { layerId?: string } = {
        id: 'security-auditor',
        name: 'security/auditor v2',
        title: 'Security Auditor v2',
        description: 'Enhanced AppSec reviewer',
        tier: 'pro',
        access: 'read-only',
        provider: 'claude',
        model: 'sonnet',
        effort: 'high',
        rules: ['01-zenit-ui-tokens.md'],
        allowedMcpTools: ['zenit_self_status'],
        maxTokens: 4096,
        timeoutSec: 180,
        escalateOnRetry: true,
        worktree: true,
        layerId: 'frontend',
        body: 'Review carefully.',
        hasFrontmatter: true,
      };
      const response: SubagentSaveSpecResponse = {
        spec,
        agents: [makeAgentFile({ spec })],
      };

      const promise = service.saveSubagentSpec('ws/one', 'security/auditor v2', spec);
      const req = httpMock.expectOne(
        '/api/workspaces/ws%2Fone/agents/security%2Fauditor%20v2/spec',
      );
      expect(req.request.method).toBe('PUT');
      expect(req.request.body).toEqual(spec);
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });
  });

  describe('deleteSubagent', () => {
    it('sends DELETE without query param when layerId is omitted', async () => {
      const response: SubagentDeleteResponse = {
        deleted: 'security-auditor',
        agents: [],
      };

      const promise = service.deleteSubagent('ws/one', 'agent/a b');
      const req = httpMock.expectOne('/api/workspaces/ws%2Fone/agents/agent%2Fa%20b');
      expect(req.request.method).toBe('DELETE');
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('sends DELETE without query param when layerId is whitespace-only', async () => {
      const response: SubagentDeleteResponse = {
        deleted: 'security-auditor',
        agents: [],
      };

      const promise = service.deleteSubagent('ws-1', 'security-auditor', '  \t ');
      const req = httpMock.expectOne('/api/workspaces/ws-1/agents/security-auditor');
      expect(req.request.method).toBe('DELETE');
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('sends DELETE with trimmed and encoded layerId query param', async () => {
      const response: SubagentDeleteResponse = {
        deleted: 'security-auditor',
        agents: [],
      };

      const promise = service.deleteSubagent('ws-1', 'security-auditor', ' core/ui & api ');
      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/agents/security-auditor?layerId=core%2Fui%20%26%20api',
      );
      expect(req.request.method).toBe('DELETE');
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });
  });

  describe('spawnSubagent', () => {
    it('posts full spawn payload with context options', async () => {
      const payload: SubagentSpawnRequestPayload = {
        subagent: 'backend-engineer',
        prompt: 'Add unit tests',
        layerId: 'api',
        provider: 'codex',
        model: 'gpt-5',
        effort: 'medium',
        access: 'read-write',
        useWorktree: true,
        keepWorktree: true,
        timeoutSec: 300,
        parentRunId: 'parent-run-1',
        parentSpanId: 'parent-span-1',
        wait: false,
        context: {
          includePolicies: true,
          includeMemory: true,
          includeGraph: false,
          includeSSH: false,
        },
      };
      const response = {
        run: makeRunRecord({ subagentId: 'backend-engineer', usingWorktree: true }),
        runtime: makeRuntime('ws/alpha'),
      };

      const promise = service.spawnSubagent('ws/alpha', payload);
      const req = httpMock.expectOne('/api/workspaces/ws%2Falpha/subagents/spawn');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual(payload);
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });
  });

  describe('listRuns', () => {
    it('requests runs list for the workspace via GET', async () => {
      const response = {
        runs: [makeRunRecord({ status: 'COMPLETED' })],
        runtime: makeRuntime('ws/alpha'),
      };

      const promise = service.listRuns('ws/alpha');
      const req = httpMock.expectOne('/api/workspaces/ws%2Falpha/subagents/runs');
      expect(req.request.method).toBe('GET');
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });
  });

  describe('cancelRun', () => {
    it('posts empty body to cancel a subagent run', async () => {
      const response = {
        run: makeRunRecord({ id: 'run/42', status: 'CANCELED' }),
        runtime: makeRuntime('ws/alpha'),
      };

      const promise = service.cancelRun('ws/alpha', 'run/42');
      const req = httpMock.expectOne('/api/workspaces/ws%2Falpha/subagents/runs/run%2F42/cancel');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });
  });

  describe('diffRunWorktree', () => {
    it('requests worktree diff via GET', async () => {
      const response: SubagentWorktreeDiff = {
        runId: 'run/42',
        subagentId: 'backend-engineer',
        workspaceId: 'ws/alpha',
        layerId: 'backend',
        repoPath: '/repos/zenit-ops',
        workDir: '/repos/zenit-ops/.worktrees/run-42',
        branch: 'agent/run-42',
        baseBranch: 'main',
        commitCount: 2,
        changedFiles: [{ status: 'M', path: 'internal/server/routes.go' }],
        diffStat: '1 file changed, 12 insertions(+)',
        diff: '+// handler',
        hasChanges: true,
        reviewSafe: true,
        reviewFindings: [
          {
            severity: 'info',
            category: 'quality',
            repo: 'zenit-ops',
            file: 'internal/server/routes.go',
            line: 42,
            message: 'Consider extracting helper',
          },
        ],
      };

      const promise = service.diffRunWorktree('ws/alpha', 'run/42');
      const req = httpMock.expectOne('/api/workspaces/ws%2Falpha/subagents/runs/run%2F42/diff');
      expect(req.request.method).toBe('GET');
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });
  });

  describe('mergeRunWorktree', () => {
    it('defaults strategy to no-ff when omitted', async () => {
      const response: SubagentMergeResult = {
        runId: 'run-1',
        subagentId: 'backend-engineer',
        repoPath: '/repos/zenit-ops',
        sourceBranch: 'agent/run-1',
        targetBranch: 'main',
        strategy: 'no-ff',
        commitSha: 'deadbeef',
        merged: true,
      };

      const promise = service.mergeRunWorktree('ws/alpha', 'run/1');
      const req = httpMock.expectOne('/api/workspaces/ws%2Falpha/subagents/runs/run%2F1/merge');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ strategy: 'no-ff' });
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });

    it('sends each explicit merge strategy in the request body', async () => {
      const strategies: readonly SubagentMergeStrategy[] = [
        'no-ff',
        'merge',
        'squash',
        'ff-only',
        'cherry-pick',
      ];

      for (const strategy of strategies) {
        const response: SubagentMergeResult = {
          runId: 'run-1',
          subagentId: 'backend-engineer',
          repoPath: '/repos/zenit-ops',
          sourceBranch: 'agent/run-1',
          targetBranch: 'main',
          strategy,
          merged: true,
        };

        const promise = service.mergeRunWorktree('ws-1', 'run-1', strategy);
        const req = httpMock.expectOne('/api/workspaces/ws-1/subagents/runs/run-1/merge');
        expect(req.request.method).toBe('POST');
        expect(req.request.body).toEqual({ strategy });
        req.flush(response);

        await expect(promise).resolves.toEqual(response);
      }
    });
  });

  describe('cleanupRunWorktree', () => {
    it('posts empty body to clean up a run worktree', async () => {
      const response: SubagentCleanupResult = {
        cleaned: true,
        runId: 'run/7',
        run: makeRunRecord({ id: 'run/7', worktreeCleaned: true }),
      };

      const promise = service.cleanupRunWorktree('ws/alpha', 'run/7');
      const req = httpMock.expectOne('/api/workspaces/ws%2Falpha/subagents/runs/run%2F7/cleanup');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush(response);

      await expect(promise).resolves.toEqual(response);
    });
  });

  describe('error propagation', () => {
    it('rejects with HttpErrorResponse when an endpoint returns an error status', async () => {
      const promise = service.getCatalog();
      const req = httpMock.expectOne('/api/subagents/catalog');
      req.flush(
        { error: 'catalog unavailable' },
        { status: 500, statusText: 'Internal Server Error' },
      );

      await expect(promise).rejects.toMatchObject({
        status: 500,
        statusText: 'Internal Server Error',
      });
      await expect(promise).rejects.toBeInstanceOf(HttpErrorResponse);
    });
  });
});
