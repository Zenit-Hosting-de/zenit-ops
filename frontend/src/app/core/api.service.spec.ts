import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { ApiService } from './api.service';
import type {
  AgentMigrationResult,
  BudgetLimitInput,
  BudgetStatus,
  BusEvent,
  ContextBreakdown,
  ContextOptions,
  ContextPressure,
  CustomProviderConfig,
  DaemonLogsResponse,
  DaemonStatus,
  DiffReviewReport,
  DirEntry,
  DoctorReport,
  FSBrowseResult,
  HandoffRecord,
  HarnessResult,
  Job,
  LayerConfig,
  LayerRepoStatus,
  MemoryEntry,
  PRReviewPolicy,
  PipelineRun,
  PolicyConfig,
  ProjectBlueprint,
  ProjectScript,
  ProjectTask,
  ProviderStatus,
  QualityReport,
  RuleFile,
  RuleItem,
  ScriptRunResult,
  SystemInfo,
  SystemMetrics,
  TaskAssistDraft,
  UpdateApplyResult,
  UpdateCheckResult,
  UsageSummary,
  Workspace,
  WorkspaceBundle,
  WorkspaceBundleImportResult,
  WorkspaceMemory,
  WorkspacePRReviewConfigResponse,
  WorkspaceRuntimeState,
} from './models';

describe('ApiService', () => {
  let service: ApiService;
  let httpMock: HttpTestingController;

  const sampleCustomProvider: CustomProviderConfig = {
    label: 'Local LLM',
    command: 'llm',
    args: ['--stdio'],
    nonInteractiveFlags: ['-y'],
  };

  const sampleProvider: ProviderStatus = {
    id: 'claude',
    name: 'Claude Code',
    binary: 'claude',
    found: true,
    version: '1.2.3',
    flags: ['--print'],
  };

  const sampleRuntime: WorkspaceRuntimeState = {
    workspaceId: 'ws-main',
    status: 'IDLE',
    queue: [],
  };

  const sampleJob: Job = {
    id: 'job-1',
    workspaceId: 'ws-main',
    workspacePath: '/repos/zenit-ops',
    provider: 'claude',
    agentName: 'backend-engineer',
    mode: 'master',
    prompt: 'Add API service unit spec',
    status: 'QUEUED',
    createdAt: '2026-12-27T10:00:00Z',
  };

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

  const sampleWorkspace: Workspace = {
    id: 'ws-main',
    name: 'Zenit Ops',
    path: '/repos/zenit-ops',
    group: 'core',
    defaultProvider: 'claude',
    createdAt: '2026-12-27T09:00:00Z',
    hasHarness: true,
    hasClaudeDir: false,
    runtime: sampleRuntime,
  };

  const samplePipelineRun: PipelineRun = {
    id: 'run-1',
    workspaceId: 'ws-main',
    ticket: 'OPS-42 Verify core API endpoints',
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

  const sampleRuleItem: RuleItem = {
    id: 'rule-1',
    title: 'Run tests',
    category: 'quality',
    severity: 'must',
    enabled: true,
    instruction: 'Verify unit specs before finishing.',
  };

  const samplePolicy: PolicyConfig = {
    protectClaudeFiles: true,
    enforceSpoc: true,
    responseLanguage: 'de',
    commitStyle: 'conventional',
    requireTestsBeforeDone: true,
    requireHandoffUpdate: true,
    allowDirectPush: false,
    protectedPaths: ['.claude'],
    blockedCommands: ['rm -rf /'],
    customRules: [sampleRuleItem],
  };

  const sampleTask: ProjectTask = {
    id: 'task-1',
    workspaceId: 'ws-main',
    title: 'Write API tests',
    description: 'Cover core HTTP endpoints',
    status: 'backlog',
    priority: 'high',
    tags: ['frontend', 'tests'],
    createdAt: '2026-12-27T10:00:00Z',
    updatedAt: '2026-12-27T10:05:00Z',
  };

  const sampleMemoryEntry: MemoryEntry = {
    id: 'mem-1',
    workspaceId: 'ws-main',
    type: 'adr',
    title: 'Use Angular signals',
    content: 'Prefer signals over unnecessary RxJS state subjects.',
    tags: ['angular'],
    pinned: true,
    createdAt: '2026-12-27T10:00:00Z',
    updatedAt: '2026-12-27T10:00:00Z',
  };

  const sampleHandoff: HandoffRecord = {
    id: 'ho-1',
    workspaceId: 'ws-main',
    title: 'Checkpoint before deploy',
    trigger: 'manual',
    summary: 'Core API tests created',
    changedFiles: ['frontend/src/app/core/api.service.spec.ts'],
    openTasks: [],
    keyDecisions: [],
    graphHighlights: [],
    nextSteps: ['Run verification suite'],
    resumePrompt: 'Continue verification.',
    markdown: '# Handoff',
    tokenEstimate: 240,
    savedTokensEstimate: 1200,
    createdAt: '2026-12-27T11:00:00Z',
  };

  const sampleQualityReport: QualityReport = {
    id: 'qr-1',
    workspaceId: 'ws-main',
    workspaceName: 'Zenit Ops',
    passed: true,
    totalChecks: 1,
    passedChecks: 1,
    failedChecks: 0,
    durationSec: 4.2,
    createdAt: '2026-12-27T11:30:00Z',
    checks: [
      {
        id: 'go-vet',
        layerId: 'backend',
        layerName: 'Backend API',
        repoPath: '/repos/zenit-ops',
        stack: 'go',
        name: 'go vet',
        command: 'go vet ./...',
        passed: true,
        exitCode: 0,
        durationSec: 4.2,
        output: 'ok',
      },
    ],
  };

  const sampleDiffReport: DiffReviewReport = {
    workspaceId: 'ws-main',
    scannedRepos: 1,
    changedFiles: 2,
    additions: 30,
    deletions: 5,
    criticalCount: 0,
    warningCount: 1,
    infoCount: 0,
    safeToCommit: true,
    suggestedCommit: 'test: add api service spec',
    findings: [
      {
        severity: 'warning',
        category: 'debug',
        repo: 'zenit-ops',
        file: 'main.go',
        line: 12,
        message: 'Remove temporary log statement',
      },
    ],
    scannedAt: '2026-12-27T11:45:00Z',
  };

  const sampleBudgetStatus: BudgetStatus = {
    provider: 'claude',
    dailyTokens: 1000,
    dailyTokenLimit: 10000,
    dailyCostUsd: 0.25,
    dailyCostLimit: 5,
    dailyPercent: 10,
    weeklyTokens: 4000,
    weeklyTokenLimit: 50000,
    weeklyCostUsd: 1.0,
    weeklyCostLimit: 25,
    weeklyPercent: 8,
    maxPercent: 10,
    warning: false,
    paused: false,
    autoPauseAt95: true,
  };

  const samplePRPolicy: PRReviewPolicy = {
    autoReviewPipelinePrs: true,
    autoReviewExternalPrs: false,
    provider: 'claude',
    model: 'sonnet',
    effort: 'medium',
    postComment: true,
    autoApproveIfClean: false,
    extraInstructions: 'Verify strict typing.',
  };

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(ApiService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
  });

  describe('system info, daemon health, doctor, updates, and fs', () => {
    it('gets system info', async () => {
      const info: SystemInfo = {
        name: 'zenit-ops',
        version: '1.17.0',
        port: 3334,
        localUrl: 'http://127.0.0.1:3334',
        lanUrl: 'http://192.168.1.10:3334',
        dataDir: '/home/dev/.zenit-ops',
        tokenPath: '/home/dev/.zenit-ops/token',
        defaultProvider: 'claude',
        customProvider: sampleCustomProvider,
      };

      const promise = service.getSystemInfo();

      const req = httpMock.expectOne('/api/system/info');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      req.flush(info);

      expect(await promise).toEqual(info);
    });

    it('gets daemon status', async () => {
      const status: DaemonStatus = {
        os: 'linux',
        running: true,
        logPath: '/var/log/zenit-ops.log',
        pidPath: '/run/zenit-ops.pid',
        autostartEnabled: true,
        autostartMethod: 'systemd',
        autostartPath: '/etc/systemd/system/zenit-ops.service',
        port: 3334,
      };

      const promise = service.getDaemonStatus();

      const req = httpMock.expectOne('/api/system/daemon');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      req.flush(status);

      expect(await promise).toEqual(status);
    });

    it('gets daemon logs with default tail, custom tail, and omits query when tail is zero or negative', async () => {
      const logs: DaemonLogsResponse = {
        logs: 'server ready',
        lines: ['server ready'],
        tail: 200,
        logPath: '/var/log/zenit-ops.log',
      };

      const defaultPromise = service.getDaemonLogs();
      const defaultReq = httpMock.expectOne('/api/system/daemon/logs?tail=200');
      expect(defaultReq.request.method).toBe('GET');
      defaultReq.flush(logs);
      expect(await defaultPromise).toEqual(logs);

      const customPromise = service.getDaemonLogs(50);
      const customReq = httpMock.expectOne('/api/system/daemon/logs?tail=50');
      expect(customReq.request.method).toBe('GET');
      customReq.flush({ ...logs, tail: 50 });
      expect(await customPromise).toEqual({ ...logs, tail: 50 });

      const noTailPromise = service.getDaemonLogs(0);
      const noTailReq = httpMock.expectOne('/api/system/daemon/logs');
      expect(noTailReq.request.method).toBe('GET');
      expect(noTailReq.request.params.keys()).toEqual([]);
      noTailReq.flush({ ...logs, tail: 0 });
      expect(await noTailPromise).toEqual({ ...logs, tail: 0 });
    });

    it('enables and disables autostart via POST with empty bodies', async () => {
      const status: DaemonStatus = {
        os: 'linux',
        running: true,
        logPath: '/var/log/zenit-ops.log',
        pidPath: '/run/zenit-ops.pid',
        autostartEnabled: true,
        autostartMethod: 'systemd',
        autostartPath: '/etc/systemd/system/zenit-ops.service',
        port: 3334,
      };

      const enablePromise = service.enableAutostart();
      const enableReq = httpMock.expectOne('/api/system/autostart/enable');
      expect(enableReq.request.method).toBe('POST');
      expect(enableReq.request.body).toEqual({});
      enableReq.flush({ status, path: status.autostartPath, message: 'enabled' });
      expect(await enablePromise).toEqual({ status, path: status.autostartPath, message: 'enabled' });

      const disableStatus: DaemonStatus = { ...status, autostartEnabled: false };
      const disablePromise = service.disableAutostart();
      const disableReq = httpMock.expectOne('/api/system/autostart/disable');
      expect(disableReq.request.method).toBe('POST');
      expect(disableReq.request.body).toEqual({});
      disableReq.flush({ status: disableStatus, message: 'disabled' });
      expect(await disablePromise).toEqual({ status: disableStatus, message: 'disabled' });
    });

    it('gets system doctor report', async () => {
      const report: DoctorReport = {
        ok: true,
        checkedAt: '2026-12-27T12:00:00Z',
        summary: { pass: 3, warn: 0, fail: 0 },
        checks: [
          {
            id: 'go-toolchain',
            category: 'toolchain',
            name: 'Go',
            status: 'pass',
            detail: 'go1.24 detected',
            version: '1.24',
          },
        ],
      };

      const promise = service.getSystemDoctor();

      const req = httpMock.expectOne('/api/system/doctor');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      req.flush(report);

      expect(await promise).toEqual(report);
    });

    it('checks and applies updates', async () => {
      const check: UpdateCheckResult = {
        currentVersion: '1.16.0',
        latestVersion: '1.17.0',
        updateAvailable: true,
        assetName: 'zenit-ops-linux-amd64',
      };
      const applied: UpdateApplyResult = {
        applied: true,
        previousVersion: '1.16.0',
        installedVersion: '1.17.0',
        binaryPath: '/usr/local/bin/zenit-ops',
        sha256: 'deadbeef',
        restartRequired: true,
        message: 'updated',
      };

      const checkPromise = service.checkUpdate();
      const checkReq = httpMock.expectOne('/api/system/update');
      expect(checkReq.request.method).toBe('GET');
      checkReq.flush(check);
      expect(await checkPromise).toEqual(check);

      const applyPromise = service.applyUpdate();
      const applyReq = httpMock.expectOne('/api/system/update/apply');
      expect(applyReq.request.method).toBe('POST');
      expect(applyReq.request.body).toEqual({});
      applyReq.flush(applied);
      expect(await applyPromise).toEqual(applied);
    });

    it('browses directories with optional encoded path and scans local repos', async () => {
      const entry: DirEntry = {
        name: 'zenit-ops',
        path: '/repos/zenit-ops',
        isGitRepo: true,
        hasHarness: true,
        hasClaudeDir: false,
        techStack: ['go', 'angular'],
        registered: true,
      };
      const browseResult: FSBrowseResult = {
        currentPath: '/repos/my app',
        parentPath: '/repos',
        current: entry,
        directories: [entry],
      };

      const rootPromise = service.browseDirectory();
      const rootReq = httpMock.expectOne('/api/fs/browse');
      expect(rootReq.request.method).toBe('GET');
      expect(rootReq.request.params.keys()).toEqual([]);
      rootReq.flush(browseResult);
      expect(await rootPromise).toEqual(browseResult);

      const pathPromise = service.browseDirectory('/repos/my app');
      const pathReq = httpMock.expectOne('/api/fs/browse?path=%2Frepos%2Fmy%20app');
      expect(pathReq.request.method).toBe('GET');
      pathReq.flush(browseResult);
      expect(await pathPromise).toEqual(browseResult);

      const scanPromise = service.scanLocalRepos();
      const scanReq = httpMock.expectOne('/api/fs/scan-repos');
      expect(scanReq.request.method).toBe('GET');
      scanReq.flush({ repos: [entry] });
      expect(await scanPromise).toEqual({ repos: [entry] });
    });
  });

  describe('providers', () => {
    it('gets providers and discovers installed CLIs', async () => {
      const listResponse = {
        providers: [sampleProvider],
        defaultProvider: 'claude',
        customProvider: sampleCustomProvider,
      };

      const getPromise = service.getProviders();
      const getReq = httpMock.expectOne('/api/providers');
      expect(getReq.request.method).toBe('GET');
      getReq.flush(listResponse);
      expect(await getPromise).toEqual(listResponse);

      const discoverPromise = service.discoverProviders();
      const discoverReq = httpMock.expectOne('/api/providers/discover');
      expect(discoverReq.request.method).toBe('POST');
      expect(discoverReq.request.body).toEqual({});
      discoverReq.flush({ providers: [sampleProvider] });
      expect(await discoverPromise).toEqual({ providers: [sampleProvider] });
    });

    it('updates default and custom providers via PUT', async () => {
      const defaultPromise = service.setDefaultProvider('codex');
      const defaultReq = httpMock.expectOne('/api/providers/default');
      expect(defaultReq.request.method).toBe('PUT');
      expect(defaultReq.request.body).toEqual({ provider: 'codex' });
      defaultReq.flush({ defaultProvider: 'codex' });
      expect(await defaultPromise).toEqual({ defaultProvider: 'codex' });

      const customPromise = service.setCustomProvider(sampleCustomProvider);
      const customReq = httpMock.expectOne('/api/providers/custom');
      expect(customReq.request.method).toBe('PUT');
      expect(customReq.request.body).toEqual(sampleCustomProvider);
      customReq.flush({ customProvider: sampleCustomProvider, providers: [sampleProvider] });
      expect(await customPromise).toEqual({
        customProvider: sampleCustomProvider,
        providers: [sampleProvider],
      });
    });
  });

  describe('workspaces and jobs', () => {
    it('lists, adds, and deletes workspaces', async () => {
      const listPromise = service.listWorkspaces();
      const listReq = httpMock.expectOne('/api/workspaces');
      expect(listReq.request.method).toBe('GET');
      listReq.flush({ workspaces: [sampleWorkspace] });
      expect(await listPromise).toEqual({ workspaces: [sampleWorkspace] });

      const addPayload = {
        name: 'Zenit Ops',
        path: '/repos/zenit-ops',
        group: 'core',
        defaultProvider: 'claude',
      };
      const addPromise = service.addWorkspace(addPayload);
      const addReq = httpMock.expectOne('/api/workspaces');
      expect(addReq.request.method).toBe('POST');
      expect(addReq.request.body).toEqual(addPayload);
      addReq.flush(sampleWorkspace);
      expect(await addPromise).toEqual(sampleWorkspace);

      const deletePromise = service.deleteWorkspace('ws-main');
      const deleteReq = httpMock.expectOne('/api/workspaces/ws-main');
      expect(deleteReq.request.method).toBe('DELETE');
      deleteReq.flush({ deleted: 'ws-main' });
      expect(await deletePromise).toEqual({ deleted: 'ws-main' });
    });

    it('sets up workspace harness and migrates agent directory', async () => {
      const harness: HarnessResult = {
        workspacePath: '/repos/zenit-ops',
        created: ['.agent/AGENTS.md'],
        updated: [],
        skipped: [],
        claudeProtected: true,
      };
      const migration: AgentMigrationResult = {
        workspacePath: '/repos/zenit-ops',
        targetDir: '.agent',
        dryRun: true,
        changed: false,
        migrated: [],
        merged: [],
        claudeImported: [],
        skipped: [],
        removedLegacy: [],
        summary: 'No changes needed',
      };

      const harnessPromise = service.setupHarness('ws-main');
      const harnessReq = httpMock.expectOne('/api/workspaces/ws-main/harness');
      expect(harnessReq.request.method).toBe('POST');
      expect(harnessReq.request.body).toEqual({});
      harnessReq.flush(harness);
      expect(await harnessPromise).toEqual(harness);

      const defaultMigratePromise = service.migrateWorkspaceAgentDir('ws-main');
      const defaultMigrateReq = httpMock.expectOne('/api/workspaces/ws-main/agent/migrate');
      expect(defaultMigrateReq.request.method).toBe('POST');
      expect(defaultMigrateReq.request.body).toEqual({});
      defaultMigrateReq.flush(migration);
      expect(await defaultMigratePromise).toEqual(migration);

      const migratePayload = { dryRun: true, includeClaude: false, removeEmptyLegacy: true };
      const migratePromise = service.migrateWorkspaceAgentDir('ws-main', migratePayload);
      const migrateReq = httpMock.expectOne('/api/workspaces/ws-main/agent/migrate');
      expect(migrateReq.request.method).toBe('POST');
      expect(migrateReq.request.body).toEqual(migratePayload);
      migrateReq.flush(migration);
      expect(await migratePromise).toEqual(migration);
    });

    it('reads and writes workspace docs', async () => {
      const readPromise = service.readDoc('ws-main', 'AGENTS.md');
      const readReq = httpMock.expectOne('/api/workspaces/ws-main/docs/AGENTS.md');
      expect(readReq.request.method).toBe('GET');
      readReq.flush({ name: 'AGENTS.md', content: '# Agents' });
      expect(await readPromise).toEqual({ name: 'AGENTS.md', content: '# Agents' });

      const writePromise = service.writeDoc('ws-main', 'HANDOFF.md', 'Updated handoff');
      const writeReq = httpMock.expectOne('/api/workspaces/ws-main/docs/HANDOFF.md');
      expect(writeReq.request.method).toBe('PUT');
      expect(writeReq.request.body).toEqual({ content: 'Updated handoff' });
      writeReq.flush({ saved: true });
      expect(await writePromise).toEqual({ saved: true });
    });

    it('creates a multi-repo solution, reads multi-git status, and sets SSH groups', async () => {
      const solutionPayload = {
        name: 'Platform',
        group: 'infra',
        defaultProvider: 'claude',
        setupHarnessAll: true,
        installRecommendedSubagents: true,
        layers: [sampleLayer],
      };
      const solutionPromise = service.createSolution(solutionPayload);
      const solutionReq = httpMock.expectOne('/api/workspaces/solution');
      expect(solutionReq.request.method).toBe('POST');
      expect(solutionReq.request.body).toEqual(solutionPayload);
      solutionReq.flush({ workspace: sampleWorkspace, installedSubagents: 4 });
      expect(await solutionPromise).toEqual({ workspace: sampleWorkspace, installedSubagents: 4 });

      const repoStatus: LayerRepoStatus = {
        layer: sampleLayer,
        resolvedPath: '/repos/backend',
        hasHarness: true,
        hasClaudeDir: false,
        git: {
          isGitRepo: true,
          branch: 'main',
          shortStatus: '',
          changedFiles: [],
          clean: true,
        },
      };
      const multiGitPromise = service.getMultiGitStatus('ws-main');
      const multiGitReq = httpMock.expectOne('/api/workspaces/ws-main/multi-git');
      expect(multiGitReq.request.method).toBe('GET');
      multiGitReq.flush({ repos: [repoStatus] });
      expect(await multiGitPromise).toEqual({ repos: [repoStatus] });

      const sshPromise = service.setWorkspaceSSHGroups('ws-main', ['prod-ro']);
      const sshReq = httpMock.expectOne('/api/workspaces/ws-main/ssh-groups');
      expect(sshReq.request.method).toBe('PUT');
      expect(sshReq.request.body).toEqual({ sshGroups: ['prod-ro'] });
      sshReq.flush({ sshGroups: ['prod-ro'] });
      expect(await sshPromise).toEqual({ sshGroups: ['prod-ro'] });
    });

    it('patches workspace metadata and handles blueprints and snapshots', async () => {
      const metaPayload = { description: 'Core platform', pinned: true, tags: ['go'] };
      const metaPromise = service.updateProjectMeta('ws-main', metaPayload);
      const metaReq = httpMock.expectOne('/api/workspaces/ws-main/meta');
      expect(metaReq.request.method).toBe('PATCH');
      expect(metaReq.request.body).toEqual(metaPayload);
      metaReq.flush(sampleWorkspace);
      expect(await metaPromise).toEqual(sampleWorkspace);

      const blueprint: ProjectBlueprint = {
        schemaVersion: '1.0',
        exportedAt: '2026-12-27T12:00:00Z',
        workspace: {
          name: 'Zenit Ops',
          path: '/repos/zenit-ops',
          group: 'core',
          defaultProvider: 'claude',
          layers: [sampleLayer],
        },
      };
      const exportBlueprintPromise = service.exportProjectBlueprint('ws-main');
      const exportBlueprintReq = httpMock.expectOne('/api/workspaces/ws-main/export');
      expect(exportBlueprintReq.request.method).toBe('GET');
      exportBlueprintReq.flush(blueprint);
      expect(await exportBlueprintPromise).toEqual(blueprint);

      const importBlueprintPromise = service.importProjectBlueprint(blueprint);
      const importBlueprintReq = httpMock.expectOne('/api/workspaces/import');
      expect(importBlueprintReq.request.method).toBe('POST');
      expect(importBlueprintReq.request.body).toEqual(blueprint);
      importBlueprintReq.flush({ workspace: sampleWorkspace, importedMemories: 2 });
      expect(await importBlueprintPromise).toEqual({
        workspace: sampleWorkspace,
        importedMemories: 2,
      });

      const bundle: WorkspaceBundle = {
        schemaVersion: '1.0',
        exportedAt: '2026-12-27T12:00:00Z',
        sourceVersion: '1.17.0',
        workspaceName: 'Zenit Ops',
        policy: samplePolicy,
        layers: [
          {
            id: 'backend',
            name: 'Backend API',
            role: 'backend',
            relativePath: 'backend',
          },
        ],
        pinnedMemory: [sampleMemoryEntry],
        customServices: [],
        savedRequests: [],
        redactedNotes: [],
      };
      const importResult: WorkspaceBundleImportResult = {
        dryRun: true,
        policyUpdated: true,
        memoryImported: 1,
        memorySkipped: 0,
        servicesAdded: 0,
        requestsAdded: 0,
        warnings: [],
        message: 'Dry run completed',
      };

      const exportSnapPromise = service.exportWorkspaceSnapshot('ws-main');
      const exportSnapReq = httpMock.expectOne('/api/workspaces/ws-main/snapshot/export');
      expect(exportSnapReq.request.method).toBe('GET');
      exportSnapReq.flush(bundle);
      expect(await exportSnapPromise).toEqual(bundle);

      const importSnapPayload = {
        bundle,
        importPolicy: true,
        importMemory: true,
        importServices: false,
        importApiRequests: false,
        dryRun: true,
      };
      const importSnapPromise = service.importWorkspaceSnapshot('ws-main', importSnapPayload);
      const importSnapReq = httpMock.expectOne('/api/workspaces/ws-main/snapshot/import');
      expect(importSnapReq.request.method).toBe('POST');
      expect(importSnapReq.request.body).toEqual(importSnapPayload);
      importSnapReq.flush(importResult);
      expect(await importSnapPromise).toEqual(importResult);
    });

    it('runs jobs and prompts with default master mode, reruns encoded jobId, stops, and cancels queue', async () => {
      const context: ContextOptions = { includePolicies: true, includeMemory: false };
      const jobPayload = {
        provider: 'claude',
        model: 'sonnet',
        effort: 'medium',
        mode: 'review',
        prompt: 'Inspect diff',
        context,
      };
      const runJobPromise = service.runJob('ws-main', jobPayload);
      const runJobReq = httpMock.expectOne('/api/workspaces/ws-main/run');
      expect(runJobReq.request.method).toBe('POST');
      expect(runJobReq.request.body).toEqual(jobPayload);
      runJobReq.flush({ job: sampleJob, runtime: sampleRuntime });
      expect(await runJobPromise).toEqual({ job: sampleJob, runtime: sampleRuntime });

      const defaultPromptPromise = service.runPrompt('ws-main', { prompt: 'Summarize repo' });
      const defaultPromptReq = httpMock.expectOne('/api/workspaces/ws-main/run');
      expect(defaultPromptReq.request.method).toBe('POST');
      expect(defaultPromptReq.request.body).toEqual({ prompt: 'Summarize repo', mode: 'master' });
      defaultPromptReq.flush({ job: sampleJob, runtime: sampleRuntime });
      expect(await defaultPromptPromise).toEqual({ job: sampleJob, runtime: sampleRuntime });

      const explicitPromptPromise = service.runPrompt('ws-main', {
        prompt: 'Fix lint',
        mode: 'implement',
      });
      const explicitPromptReq = httpMock.expectOne('/api/workspaces/ws-main/run');
      expect(explicitPromptReq.request.body).toEqual({ prompt: 'Fix lint', mode: 'implement' });
      explicitPromptReq.flush({ job: sampleJob, runtime: sampleRuntime });
      expect(await explicitPromptPromise).toEqual({ job: sampleJob, runtime: sampleRuntime });

      const rerunPromise = service.rerunJob('ws-main', 'job/1 with space');
      const rerunReq = httpMock.expectOne('/api/workspaces/ws-main/jobs/job%2F1%20with%20space/rerun');
      expect(rerunReq.request.method).toBe('POST');
      expect(rerunReq.request.body).toEqual({});
      rerunReq.flush({ job: sampleJob, runtime: sampleRuntime });
      expect(await rerunPromise).toEqual({ job: sampleJob, runtime: sampleRuntime });

      const stopPromise = service.stopWorkspace('ws-main', true);
      const stopReq = httpMock.expectOne('/api/workspaces/ws-main/stop');
      expect(stopReq.request.method).toBe('POST');
      expect(stopReq.request.body).toEqual({ clearQueue: true });
      stopReq.flush({ stoppedActive: true, clearedQueue: 2, runtime: sampleRuntime });
      expect(await stopPromise).toEqual({
        stoppedActive: true,
        clearedQueue: 2,
        runtime: sampleRuntime,
      });

      const cancelPromise = service.cancelQueuedJob('ws-main', 'job-2');
      const cancelReq = httpMock.expectOne('/api/workspaces/ws-main/queue/job-2');
      expect(cancelReq.request.method).toBe('DELETE');
      cancelReq.flush({ canceled: 'job-2', runtime: sampleRuntime });
      expect(await cancelPromise).toEqual({ canceled: 'job-2', runtime: sampleRuntime });
    });

    it('gets workspace events and job history with default and explicit limits', async () => {
      const event: BusEvent = {
        id: 'evt-1',
        timestamp: '2026-12-27T10:00:00Z',
        workspaceId: 'ws-main',
        provider: 'claude',
        agentName: 'master',
        type: 'task',
        message: 'Task started',
      };

      const defaultEventsPromise = service.getWorkspaceEvents('ws-main');
      const defaultEventsReq = httpMock.expectOne('/api/workspaces/ws-main/events?limit=200');
      expect(defaultEventsReq.request.method).toBe('GET');
      defaultEventsReq.flush({ events: [event] });
      expect(await defaultEventsPromise).toEqual({ events: [event] });

      const customEventsPromise = service.getWorkspaceEvents('ws-main', 25);
      const customEventsReq = httpMock.expectOne('/api/workspaces/ws-main/events?limit=25');
      expect(customEventsReq.request.method).toBe('GET');
      customEventsReq.flush({ events: [event] });
      expect(await customEventsPromise).toEqual({ events: [event] });

      const defaultHistoryPromise = service.getJobHistory('ws-main');
      const defaultHistoryReq = httpMock.expectOne('/api/workspaces/ws-main/jobs/history?limit=30');
      expect(defaultHistoryReq.request.method).toBe('GET');
      defaultHistoryReq.flush({ jobs: [sampleJob] });
      expect(await defaultHistoryPromise).toEqual({ jobs: [sampleJob] });

      const customHistoryPromise = service.getJobHistory('ws-main', 10);
      const customHistoryReq = httpMock.expectOne('/api/workspaces/ws-main/jobs/history?limit=10');
      expect(customHistoryReq.request.method).toBe('GET');
      customHistoryReq.flush({ jobs: [sampleJob] });
      expect(await customHistoryPromise).toEqual({ jobs: [sampleJob] });
    });
  });

  describe('layers (delegated via PipelinesApiService)', () => {
    it('gets and sets layers with URL-encoded workspaceId', async () => {
      const getPromise = service.getLayers('ws/alpha 1');
      const getReq = httpMock.expectOne('/api/workspaces/ws%2Falpha%201/layers');
      expect(getReq.request.method).toBe('GET');
      getReq.flush({ layers: [sampleLayer] });
      expect(await getPromise).toEqual({ layers: [sampleLayer] });

      const setPromise = service.setLayers('ws/alpha 1', [sampleLayer]);
      const setReq = httpMock.expectOne('/api/workspaces/ws%2Falpha%201/layers');
      expect(setReq.request.method).toBe('PUT');
      expect(setReq.request.body).toEqual({ layers: [sampleLayer] });
      setReq.flush({ layers: [sampleLayer] });
      expect(await setPromise).toEqual({ layers: [sampleLayer] });
    });

    it('sets up layer harness and runs a layer job with encoded IDs', async () => {
      const harness: HarnessResult = {
        workspacePath: '/repos/backend',
        created: ['.agent/AGENTS.md'],
        updated: [],
        skipped: [],
        claudeProtected: true,
      };

      const harnessPromise = service.setupLayerHarness('ws/1', 'layer:api/v1');
      const harnessReq = httpMock.expectOne('/api/workspaces/ws%2F1/layers/layer%3Aapi%2Fv1/harness');
      expect(harnessReq.request.method).toBe('POST');
      expect(harnessReq.request.body).toEqual({});
      harnessReq.flush(harness);
      expect(await harnessPromise).toEqual(harness);

      const jobPayload = { mode: 'implement', prompt: 'Add endpoint' };
      const runPromise = service.runLayerJob('ws/1', 'layer:api/v1', jobPayload);
      const runReq = httpMock.expectOne('/api/workspaces/ws%2F1/layers/layer%3Aapi%2Fv1/run');
      expect(runReq.request.method).toBe('POST');
      expect(runReq.request.body).toEqual(jobPayload);
      runReq.flush({ job: sampleJob, layer: sampleLayer, runtime: sampleRuntime });
      expect(await runPromise).toEqual({ job: sampleJob, layer: sampleLayer, runtime: sampleRuntime });
    });
  });

  describe('tasks', () => {
    it('lists, creates, updates, and deletes tasks', async () => {
      const listPromise = service.listTasks('ws-main');
      const listReq = httpMock.expectOne('/api/workspaces/ws-main/tasks');
      expect(listReq.request.method).toBe('GET');
      listReq.flush({ tasks: [sampleTask] });
      expect(await listPromise).toEqual({ tasks: [sampleTask] });

      const createPayload = {
        title: 'Write API tests',
        description: 'Cover core HTTP endpoints',
        priority: 'high' as const,
        status: 'backlog' as const,
        targetLayer: 'backend',
        tags: ['frontend', 'tests'],
        autoTriage: true,
      };
      const createPromise = service.createTask('ws-main', createPayload);
      const createReq = httpMock.expectOne('/api/workspaces/ws-main/tasks');
      expect(createReq.request.method).toBe('POST');
      expect(createReq.request.body).toEqual(createPayload);
      createReq.flush(sampleTask);
      expect(await createPromise).toEqual(sampleTask);

      const updatePayload = { status: 'in_progress' as const, branch: 'feat/api-spec' };
      const updatePromise = service.updateTask('ws-main', 'task/1 a', updatePayload);
      const updateReq = httpMock.expectOne('/api/workspaces/ws-main/tasks/task%2F1%20a');
      expect(updateReq.request.method).toBe('PUT');
      expect(updateReq.request.body).toEqual(updatePayload);
      updateReq.flush({ ...sampleTask, status: 'in_progress' });
      expect(await updatePromise).toEqual({ ...sampleTask, status: 'in_progress' });

      const deletePromise = service.deleteTask('ws-main', 'task/1 a');
      const deleteReq = httpMock.expectOne('/api/workspaces/ws-main/tasks/task%2F1%20a');
      expect(deleteReq.request.method).toBe('DELETE');
      deleteReq.flush({ deleted: 'task/1 a' });
      expect(await deletePromise).toEqual({ deleted: 'task/1 a' });
    });

    it('launches, assists, triages, and fixes tasks', async () => {
      const launchPayload = { mode: 'pipeline' as const, layerId: 'backend', useWorktrees: true };
      const launchPromise = service.launchTask('ws-main', 'task/1', launchPayload);
      const launchReq = httpMock.expectOne('/api/workspaces/ws-main/tasks/task%2F1/launch');
      expect(launchReq.request.method).toBe('POST');
      expect(launchReq.request.body).toEqual(launchPayload);
      launchReq.flush({ task: sampleTask, run: samplePipelineRun });
      expect(await launchPromise).toEqual({ task: sampleTask, run: samplePipelineRun });

      const draft: TaskAssistDraft = {
        title: 'Harden timeout handling',
        description: 'Ensure HTTP timeout errors propagate clearly.',
        category: 'bug',
        priority: 'high',
        autoTriage: true,
      };
      const assistPayload = { rawInput: 'timeout errors are swallowed', category: 'bug' };
      const assistPromise = service.assistTask('ws/main 1', assistPayload);
      const assistReq = httpMock.expectOne('/api/workspaces/ws%2Fmain%201/tasks/assist');
      expect(assistReq.request.method).toBe('POST');
      expect(assistReq.request.body).toEqual(assistPayload);
      assistReq.flush({ draft });
      expect(await assistPromise).toEqual({ draft });

      const defaultTriagePromise = service.triageTask('ws/main 1', 'task/2');
      const defaultTriageReq = httpMock.expectOne('/api/workspaces/ws%2Fmain%201/tasks/task%2F2/triage');
      expect(defaultTriageReq.request.method).toBe('POST');
      expect(defaultTriageReq.request.body).toEqual({});
      defaultTriageReq.flush({ task: sampleTask });
      expect(await defaultTriagePromise).toEqual({ task: sampleTask });

      const triagePayload = { provider: 'claude', model: 'sonnet' };
      const triagePromise = service.triageTask('ws/main 1', 'task/2', triagePayload);
      const triageReq = httpMock.expectOne('/api/workspaces/ws%2Fmain%201/tasks/task%2F2/triage');
      expect(triageReq.request.body).toEqual(triagePayload);
      triageReq.flush({ task: sampleTask });
      expect(await triagePromise).toEqual({ task: sampleTask });

      const defaultFixPromise = service.fixTask('ws/main 1', 'task/3');
      const defaultFixReq = httpMock.expectOne('/api/workspaces/ws%2Fmain%201/tasks/task%2F3/fix');
      expect(defaultFixReq.request.method).toBe('POST');
      expect(defaultFixReq.request.body).toEqual({});
      defaultFixReq.flush({ task: sampleTask, run: samplePipelineRun });
      expect(await defaultFixPromise).toEqual({ task: sampleTask, run: samplePipelineRun });

      const fixPayload = { useWorktrees: true, autoMergeToDevelop: false, enableVerifier: true };
      const fixPromise = service.fixTask('ws/main 1', 'task/3', fixPayload);
      const fixReq = httpMock.expectOne('/api/workspaces/ws%2Fmain%201/tasks/task%2F3/fix');
      expect(fixReq.request.body).toEqual(fixPayload);
      fixReq.flush({ task: sampleTask, run: samplePipelineRun });
      expect(await fixPromise).toEqual({ task: sampleTask, run: samplePipelineRun });
    });
  });

  describe('memory and LTM', () => {
    it('gets, saves, and appends workspace memory', async () => {
      const mem: WorkspaceMemory = {
        workspaceId: 'ws-main',
        path: '/repos/zenit-ops/.agent/MEMORY.md',
        content: 'Initial memory',
        exists: true,
      };

      const getPromise = service.getWorkspaceMemory('ws-main');
      const getReq = httpMock.expectOne('/api/workspaces/ws-main/memory');
      expect(getReq.request.method).toBe('GET');
      getReq.flush(mem);
      expect(await getPromise).toEqual(mem);

      const savePromise = service.saveWorkspaceMemory('ws-main', 'Updated memory');
      const saveReq = httpMock.expectOne('/api/workspaces/ws-main/memory');
      expect(saveReq.request.method).toBe('PUT');
      expect(saveReq.request.body).toEqual({ content: 'Updated memory' });
      saveReq.flush({ ...mem, content: 'Updated memory' });
      expect(await savePromise).toEqual({ ...mem, content: 'Updated memory' });

      const appendPromise = service.appendWorkspaceMemory('ws-main', 'gotcha', 'Keep specs strict.');
      const appendReq = httpMock.expectOne('/api/workspaces/ws-main/memory/append');
      expect(appendReq.request.method).toBe('POST');
      expect(appendReq.request.body).toEqual({ category: 'gotcha', entry: 'Keep specs strict.' });
      appendReq.flush(mem);
      expect(await appendPromise).toEqual(mem);
    });

    it('lists and searches LTM entries with exact query parameters', async () => {
      const listAllPromise = service.listLTM('ws-main');
      const listAllReq = httpMock.expectOne('/api/workspaces/ws-main/ltm');
      expect(listAllReq.request.method).toBe('GET');
      expect(listAllReq.request.params.keys()).toEqual([]);
      listAllReq.flush({ entries: [sampleMemoryEntry] });
      expect(await listAllPromise).toEqual({ entries: [sampleMemoryEntry] });

      const listTypedPromise = service.listLTM('ws-main', 'api_contract');
      const listTypedReq = httpMock.expectOne('/api/workspaces/ws-main/ltm?type=api_contract');
      expect(listTypedReq.request.method).toBe('GET');
      listTypedReq.flush({ entries: [sampleMemoryEntry] });
      expect(await listTypedPromise).toEqual({ entries: [sampleMemoryEntry] });

      const searchPromise = service.searchLTM('ws-main', 'angular signals');
      const searchReq = httpMock.expectOne('/api/workspaces/ws-main/ltm/search?q=angular+signals');
      expect(searchReq.request.method).toBe('GET');
      searchReq.flush({ entries: [sampleMemoryEntry] });
      expect(await searchPromise).toEqual({ entries: [sampleMemoryEntry] });

      const typedSearchPromise = service.searchLTM('ws-main', 'angular signals', 'adr');
      const typedSearchReq = httpMock.expectOne(
        '/api/workspaces/ws-main/ltm/search?q=angular+signals&type=adr',
      );
      expect(typedSearchReq.request.method).toBe('GET');
      typedSearchReq.flush({ entries: [sampleMemoryEntry] });
      expect(await typedSearchPromise).toEqual({ entries: [sampleMemoryEntry] });
    });

    it('creates, updates, deletes, and extracts LTM entries', async () => {
      const createPayload = {
        type: 'adr' as const,
        title: 'Use Angular signals',
        content: 'Prefer signals over unnecessary RxJS state subjects.',
        tags: ['angular'],
        pinned: true,
        source: 'review',
      };
      const createPromise = service.createLTM('ws-main', createPayload);
      const createReq = httpMock.expectOne('/api/workspaces/ws-main/ltm');
      expect(createReq.request.method).toBe('POST');
      expect(createReq.request.body).toEqual(createPayload);
      createReq.flush(sampleMemoryEntry);
      expect(await createPromise).toEqual(sampleMemoryEntry);

      const updatePayload = { title: 'Updated ADR title', pinned: false };
      const updatePromise = service.updateLTM('ws-main', 'mem/1 v2', updatePayload);
      const updateReq = httpMock.expectOne('/api/workspaces/ws-main/ltm/mem%2F1%20v2');
      expect(updateReq.request.method).toBe('PUT');
      expect(updateReq.request.body).toEqual(updatePayload);
      updateReq.flush({ ...sampleMemoryEntry, ...updatePayload });
      expect(await updatePromise).toEqual({ ...sampleMemoryEntry, ...updatePayload });

      const deletePromise = service.deleteLTM('ws-main', 'mem/1 v2');
      const deleteReq = httpMock.expectOne('/api/workspaces/ws-main/ltm/mem%2F1%20v2');
      expect(deleteReq.request.method).toBe('DELETE');
      deleteReq.flush({ deleted: 'mem/1 v2' });
      expect(await deletePromise).toEqual({ deleted: 'mem/1 v2' });

      const defaultExtractPromise = service.extractLTM('ws-main');
      const defaultExtractReq = httpMock.expectOne('/api/workspaces/ws-main/ltm/extract');
      expect(defaultExtractReq.request.method).toBe('POST');
      expect(defaultExtractReq.request.body).toEqual({ runId: '' });
      defaultExtractReq.flush({ created: [sampleMemoryEntry], count: 1 });
      expect(await defaultExtractPromise).toEqual({ created: [sampleMemoryEntry], count: 1 });

      const runExtractPromise = service.extractLTM('ws-main', 'run-1');
      const runExtractReq = httpMock.expectOne('/api/workspaces/ws-main/ltm/extract');
      expect(runExtractReq.request.body).toEqual({ runId: 'run-1' });
      runExtractReq.flush({ created: [sampleMemoryEntry], count: 1 });
      expect(await runExtractPromise).toEqual({ created: [sampleMemoryEntry], count: 1 });
    });
  });

  describe('rules and policies', () => {
    it('gets rule presets and manages workspace policies', async () => {
      const presetsPromise = service.getRulePresets();
      const presetsReq = httpMock.expectOne('/api/rules/presets');
      expect(presetsReq.request.method).toBe('GET');
      presetsReq.flush({ presets: [sampleRuleItem] });
      expect(await presetsPromise).toEqual({ presets: [sampleRuleItem] });

      const policyResponse = { policy: samplePolicy, promptPreview: 'Always run unit tests.' };
      const getPolicyPromise = service.getPolicies('ws-main');
      const getPolicyReq = httpMock.expectOne('/api/workspaces/ws-main/policies');
      expect(getPolicyReq.request.method).toBe('GET');
      getPolicyReq.flush(policyResponse);
      expect(await getPolicyPromise).toEqual(policyResponse);

      const setPolicyPromise = service.setPolicies('ws-main', samplePolicy);
      const setPolicyReq = httpMock.expectOne('/api/workspaces/ws-main/policies');
      expect(setPolicyReq.request.method).toBe('PUT');
      expect(setPolicyReq.request.body).toEqual(samplePolicy);
      setPolicyReq.flush(policyResponse);
      expect(await setPolicyPromise).toEqual(policyResponse);
    });

    it('lists, saves, and deletes workspace rule files with encoded name', async () => {
      const ruleFile: RuleFile = {
        name: '01-tokens.md',
        path: '.agent/rules/01-tokens.md',
        content: 'Use design tokens only.',
        protected: false,
      };

      const listPromise = service.listRuleFiles('ws-main');
      const listReq = httpMock.expectOne('/api/workspaces/ws-main/rules');
      expect(listReq.request.method).toBe('GET');
      listReq.flush({ rules: [ruleFile] });
      expect(await listPromise).toEqual({ rules: [ruleFile] });

      const savePromise = service.saveRuleFile('ws-main', '01/tokens rule.md', 'Strict tokens');
      const saveReq = httpMock.expectOne('/api/workspaces/ws-main/rules/01%2Ftokens%20rule.md');
      expect(saveReq.request.method).toBe('PUT');
      expect(saveReq.request.body).toEqual({ content: 'Strict tokens' });
      saveReq.flush({ saved: true });
      expect(await savePromise).toEqual({ saved: true });

      const deletePromise = service.deleteRuleFile('ws-main', '01/tokens rule.md');
      const deleteReq = httpMock.expectOne('/api/workspaces/ws-main/rules/01%2Ftokens%20rule.md');
      expect(deleteReq.request.method).toBe('DELETE');
      deleteReq.flush({ deleted: '01/tokens rule.md' });
      expect(await deletePromise).toEqual({ deleted: '01/tokens rule.md' });
    });
  });

  describe('handoffs and context', () => {
    it('gets context pressure with optional encoded model and previews context breakdown', async () => {
      const pressure: ContextPressure = {
        workspaceId: 'ws-main',
        model: 'claude/sonnet',
        contextWindow: 200000,
        estimatedTokens: 45000,
        percentUsed: 22.5,
        level: 'healthy',
        recommendHandoff: false,
        message: 'Context usage is healthy.',
        recentJobCount: 3,
      };

      const defaultPressurePromise = service.getContextPressure('ws-main');
      const defaultPressureReq = httpMock.expectOne('/api/workspaces/ws-main/context/pressure');
      expect(defaultPressureReq.request.method).toBe('GET');
      expect(defaultPressureReq.request.params.keys()).toEqual([]);
      defaultPressureReq.flush(pressure);
      expect(await defaultPressurePromise).toEqual(pressure);

      const modelPressurePromise = service.getContextPressure('ws-main', 'claude/sonnet 4');
      const modelPressureReq = httpMock.expectOne(
        '/api/workspaces/ws-main/context/pressure?model=claude%2Fsonnet%204',
      );
      expect(modelPressureReq.request.method).toBe('GET');
      modelPressureReq.flush(pressure);
      expect(await modelPressurePromise).toEqual(pressure);

      const breakdown: ContextBreakdown = {
        workspaceId: 'ws-main',
        policyTokens: 120,
        memoryTokens: 300,
        graphTokens: 400,
        sshTokens: 0,
        promptTokens: 80,
        totalTokens: 900,
        sections: [{ id: 'policy', label: 'Policies', enabled: true, tokens: 120, chars: 480 }],
      };
      const previewPayload = {
        prompt: 'Add spec tests',
        mode: 'implement',
        layerId: 'frontend',
        context: { includePolicies: true, includeMemory: true },
      };
      const previewPromise = service.previewContext('ws-main', previewPayload);
      const previewReq = httpMock.expectOne('/api/workspaces/ws-main/context/preview');
      expect(previewReq.request.method).toBe('POST');
      expect(previewReq.request.body).toEqual(previewPayload);
      previewReq.flush(breakdown);
      expect(await previewPromise).toEqual(breakdown);
    });

    it('lists, creates, deletes, and resumes handoffs', async () => {
      const listPromise = service.listHandoffs('ws-main');
      const listReq = httpMock.expectOne('/api/workspaces/ws-main/handoffs');
      expect(listReq.request.method).toBe('GET');
      listReq.flush({ handoffs: [sampleHandoff] });
      expect(await listPromise).toEqual({ handoffs: [sampleHandoff] });

      const defaultCreatePromise = service.createHandoff('ws-main');
      const defaultCreateReq = httpMock.expectOne('/api/workspaces/ws-main/handoffs');
      expect(defaultCreateReq.request.method).toBe('POST');
      expect(defaultCreateReq.request.body).toEqual({});
      defaultCreateReq.flush({ handoff: sampleHandoff });
      expect(await defaultCreatePromise).toEqual({ handoff: sampleHandoff });

      const createPayload = {
        layerId: 'frontend',
        title: 'API spec checkpoint',
        summary: 'Spec written',
        nextSteps: ['Run verify'],
        trigger: 'manual' as const,
      };
      const createPromise = service.createHandoff('ws-main', createPayload);
      const createReq = httpMock.expectOne('/api/workspaces/ws-main/handoffs');
      expect(createReq.request.body).toEqual(createPayload);
      createReq.flush({ handoff: sampleHandoff });
      expect(await createPromise).toEqual({ handoff: sampleHandoff });

      const deletePromise = service.deleteHandoff('ws-main', 'ho/1 v2');
      const deleteReq = httpMock.expectOne('/api/workspaces/ws-main/handoffs/ho%2F1%20v2');
      expect(deleteReq.request.method).toBe('DELETE');
      deleteReq.flush({ deleted: 'ho/1 v2' });
      expect(await deletePromise).toEqual({ deleted: 'ho/1 v2' });

      const defaultResumePromise = service.resumeFromHandoff('ws-main', 'ho/1 v2');
      const defaultResumeReq = httpMock.expectOne('/api/workspaces/ws-main/handoffs/ho%2F1%20v2/resume');
      expect(defaultResumeReq.request.method).toBe('POST');
      expect(defaultResumeReq.request.body).toEqual({});
      defaultResumeReq.flush({ job: sampleJob, handoff: sampleHandoff, runtime: sampleRuntime });
      expect(await defaultResumePromise).toEqual({
        job: sampleJob,
        handoff: sampleHandoff,
        runtime: sampleRuntime,
      });

      const resumePayload = { provider: 'claude', model: 'opus', extraPrompt: 'Finish review' };
      const resumePromise = service.resumeFromHandoff('ws-main', 'ho/1 v2', resumePayload);
      const resumeReq = httpMock.expectOne('/api/workspaces/ws-main/handoffs/ho%2F1%20v2/resume');
      expect(resumeReq.request.body).toEqual(resumePayload);
      resumeReq.flush({ job: sampleJob, handoff: sampleHandoff, runtime: sampleRuntime });
      expect(await resumePromise).toEqual({
        job: sampleJob,
        handoff: sampleHandoff,
        runtime: sampleRuntime,
      });
    });
  });

  describe('scripts', () => {
    it('lists and runs project scripts', async () => {
      const script: ProjectScript = {
        id: 'script-test',
        layerId: 'frontend',
        layerName: 'Frontend',
        repoPath: '/repos/zenit-ops/frontend',
        source: 'npm',
        name: 'test',
        command: 'npm test',
      };
      const result: ScriptRunResult = {
        scriptId: 'script-test',
        name: 'test',
        command: 'npm test',
        repoPath: '/repos/zenit-ops/frontend',
        ok: true,
        exitCode: 0,
        durationSec: 5.5,
        output: 'PASS',
      };

      const listPromise = service.listProjectScripts('ws-main');
      const listReq = httpMock.expectOne('/api/workspaces/ws-main/scripts');
      expect(listReq.request.method).toBe('GET');
      listReq.flush({ scripts: [script] });
      expect(await listPromise).toEqual({ scripts: [script] });

      const runPromise = service.runProjectScript('ws-main', { scriptId: 'script-test' });
      const runReq = httpMock.expectOne('/api/workspaces/ws-main/scripts/run');
      expect(runReq.request.method).toBe('POST');
      expect(runReq.request.body).toEqual({ scriptId: 'script-test' });
      runReq.flush(result);
      expect(await runPromise).toEqual(result);
    });
  });

  describe('quality', () => {
    it('gets latest quality report including null response', async () => {
      const presentPromise = service.getLatestQuality('ws-main');
      const presentReq = httpMock.expectOne('/api/workspaces/ws-main/quality/latest');
      expect(presentReq.request.method).toBe('GET');
      presentReq.flush({ report: sampleQualityReport });
      expect(await presentPromise).toEqual({ report: sampleQualityReport });

      const nullPromise = service.getLatestQuality('ws-main');
      const nullReq = httpMock.expectOne('/api/workspaces/ws-main/quality/latest');
      nullReq.flush({ report: null });
      expect(await nullPromise).toEqual({ report: null });
    });

    it('runs quality checks and launches autofix jobs', async () => {
      const defaultRunPromise = service.runQualityChecks('ws-main');
      const defaultRunReq = httpMock.expectOne('/api/workspaces/ws-main/quality/run');
      expect(defaultRunReq.request.method).toBe('POST');
      expect(defaultRunReq.request.body).toEqual({});
      defaultRunReq.flush({ report: sampleQualityReport });
      expect(await defaultRunPromise).toEqual({ report: sampleQualityReport });

      const scopedRunPromise = service.runQualityChecks('ws-main', { layerId: 'backend' });
      const scopedRunReq = httpMock.expectOne('/api/workspaces/ws-main/quality/run');
      expect(scopedRunReq.request.body).toEqual({ layerId: 'backend' });
      scopedRunReq.flush({ report: sampleQualityReport });
      expect(await scopedRunPromise).toEqual({ report: sampleQualityReport });

      const autofixPayload = {
        checkId: 'go-vet',
        layerId: 'backend',
        provider: 'claude',
        model: 'sonnet',
        effort: 'medium',
      };
      const autofixPromise = service.autofixQualityCheck('ws-main', autofixPayload);
      const autofixReq = httpMock.expectOne('/api/workspaces/ws-main/quality/autofix');
      expect(autofixReq.request.method).toBe('POST');
      expect(autofixReq.request.body).toEqual(autofixPayload);
      autofixReq.flush({ job: sampleJob, runtime: sampleRuntime });
      expect(await autofixPromise).toEqual({ job: sampleJob, runtime: sampleRuntime });
    });
  });

  describe('review', () => {
    it('scans diff review using layer query parameter and launches AI diff review', async () => {
      const defaultScanPromise = service.scanDiffReview('ws-main');
      const defaultScanReq = httpMock.expectOne('/api/workspaces/ws-main/review/diff');
      expect(defaultScanReq.request.method).toBe('GET');
      expect(defaultScanReq.request.params.keys()).toEqual([]);
      defaultScanReq.flush(sampleDiffReport);
      expect(await defaultScanPromise).toEqual(sampleDiffReport);

      const layerScanPromise = service.scanDiffReview('ws-main', 'layer/api v1');
      const layerScanReq = httpMock.expectOne(
        '/api/workspaces/ws-main/review/diff?layer=layer%2Fapi%20v1',
      );
      expect(layerScanReq.request.method).toBe('GET');
      layerScanReq.flush(sampleDiffReport);
      expect(await layerScanPromise).toEqual(sampleDiffReport);

      const defaultAIPromise = service.launchAIDiffReview('ws-main');
      const defaultAIReq = httpMock.expectOne('/api/workspaces/ws-main/review/ai');
      expect(defaultAIReq.request.method).toBe('POST');
      expect(defaultAIReq.request.body).toEqual({});
      defaultAIReq.flush({ job: sampleJob, report: sampleDiffReport, runtime: sampleRuntime });
      expect(await defaultAIPromise).toEqual({
        job: sampleJob,
        report: sampleDiffReport,
        runtime: sampleRuntime,
      });

      const aiPayload = { layerId: 'backend', provider: 'claude', model: 'sonnet', effort: 'high' };
      const aiPromise = service.launchAIDiffReview('ws-main', aiPayload);
      const aiReq = httpMock.expectOne('/api/workspaces/ws-main/review/ai');
      expect(aiReq.request.body).toEqual(aiPayload);
      aiReq.flush({ job: sampleJob, report: sampleDiffReport, runtime: sampleRuntime });
      expect(await aiPromise).toEqual({
        job: sampleJob,
        report: sampleDiffReport,
        runtime: sampleRuntime,
      });
    });

    it('delegates global and workspace PR review configuration to PipelinesApiService', async () => {
      const globalConfig = { global: samplePRPolicy, effective: samplePRPolicy };
      const globalPromise = service.getGlobalPRReviewConfig();
      const globalReq = httpMock.expectOne('/api/settings/pr-review');
      expect(globalReq.request.method).toBe('GET');
      globalReq.flush(globalConfig);
      expect(await globalPromise).toEqual(globalConfig);

      const wsConfig: WorkspacePRReviewConfigResponse = {
        global: samplePRPolicy,
        override: samplePRPolicy,
        hasOverride: true,
        effective: samplePRPolicy,
      };
      const updatePromise = service.updateWorkspacePRReviewConfig('ws/alpha 2', {
        policy: samplePRPolicy,
      });
      const updateReq = httpMock.expectOne('/api/workspaces/ws%2Falpha%202/pr-review/config');
      expect(updateReq.request.method).toBe('PUT');
      expect(updateReq.request.body).toEqual({ policy: samplePRPolicy });
      updateReq.flush(wsConfig);
      expect(await updatePromise).toEqual(wsConfig);
    });
  });

  describe('telemetry and budgets', () => {
    it('gets telemetry summary and system metrics', async () => {
      const summary: UsageSummary = {
        todayTokens: 1000,
        todayCostUsd: 0.25,
        weeklyTokens: 4000,
        weeklyCostUsd: 1.0,
        byProvider: {},
        recentRecords: [],
        budgets: { claude: sampleBudgetStatus },
      };
      const metrics: SystemMetrics = {
        timestamp: '2026-12-27T12:00:00Z',
        uptimeSeconds: 3600,
        activeProcesses: 1,
        queueLength: 0,
        goRoutines: 24,
        numCpu: 8,
        cpuPercent: 12.5,
        processMemMb: 64,
        hostMemUsedMb: 4096,
        hostMemTotalMb: 16384,
        hostMemPercent: 25,
        activeRuns: [],
      };

      const summaryPromise = service.getTelemetrySummary();
      const summaryReq = httpMock.expectOne('/api/telemetry/summary');
      expect(summaryReq.request.method).toBe('GET');
      summaryReq.flush(summary);
      expect(await summaryPromise).toEqual(summary);

      const metricsPromise = service.getSystemMetrics();
      const metricsReq = httpMock.expectOne('/api/telemetry/metrics');
      expect(metricsReq.request.method).toBe('GET');
      metricsReq.flush(metrics);
      expect(await metricsPromise).toEqual(metrics);
    });

    it('updates provider budget with URL-encoded provider name', async () => {
      const limit: BudgetLimitInput = {
        dailyTokenLimit: 20000,
        weeklyTokenLimit: 100000,
        dailyCostUsd: 10,
        weeklyCostUsd: 50,
        autoPauseAt95: true,
      };

      const promise = service.updateBudget('custom/local llm', limit);
      const req = httpMock.expectOne('/api/telemetry/budgets/custom%2Flocal%20llm');
      expect(req.request.method).toBe('PUT');
      expect(req.request.body).toEqual(limit);
      req.flush({ ...sampleBudgetStatus, provider: 'custom/local llm' });

      expect(await promise).toEqual({ ...sampleBudgetStatus, provider: 'custom/local llm' });
    });
  });

  describe('error propagation', () => {
    it('rejects GET promises on HTTP 404 responses', async () => {
      const promise = service.getSystemInfo();

      const req = httpMock.expectOne('/api/system/info');
      req.flush({ error: 'not found' }, { status: 404, statusText: 'Not Found' });

      await expect(promise).rejects.toMatchObject({ status: 404 });
    });

    it('rejects POST promises on HTTP 500 responses', async () => {
      const promise = service.runQualityChecks('ws-main', { layerId: 'backend' });

      const req = httpMock.expectOne('/api/workspaces/ws-main/quality/run');
      req.flush({ error: 'runner crashed' }, { status: 500, statusText: 'Internal Server Error' });

      await expect(promise).rejects.toMatchObject({
        status: 500,
        error: { error: 'runner crashed' },
      });
    });

    it('rejects PUT promises on HTTP 400 validation errors', async () => {
      const invalidLimit: BudgetLimitInput = {
        dailyTokenLimit: -1,
        weeklyTokenLimit: 0,
        dailyCostUsd: 0,
        weeklyCostUsd: 0,
        autoPauseAt95: false,
      };
      const promise = service.updateBudget('claude', invalidLimit);

      const req = httpMock.expectOne('/api/telemetry/budgets/claude');
      req.flush({ error: 'invalid limit' }, { status: 400, statusText: 'Bad Request' });

      await expect(promise).rejects.toMatchObject({
        status: 400,
        error: { error: 'invalid limit' },
      });
    });

    it('rejects promises on network errors with status 0', async () => {
      const promise = service.listWorkspaces();

      const req = httpMock.expectOne('/api/workspaces');
      req.error(new ProgressEvent('error'));

      await expect(promise).rejects.toMatchObject({ status: 0 });
    });

    it('propagates HTTP errors from delegated PipelinesApiService calls', async () => {
      const promise = service.getLayers('ws/restricted');

      const req = httpMock.expectOne('/api/workspaces/ws%2Frestricted/layers');
      req.flush({ error: 'forbidden' }, { status: 403, statusText: 'Forbidden' });

      await expect(promise).rejects.toMatchObject({ status: 403 });
    });
  });
});
