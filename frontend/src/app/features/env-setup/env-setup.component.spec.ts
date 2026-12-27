import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { provideRouter, Router } from '@angular/router';
import { ZToast } from 'zenit-ui';
import type {
  AgentMigrationResult,
  EnvArchAnalyzeResult,
  EnvArchApplyResult,
  EnvStackPreset,
  Job,
  MCPClientTarget,
  MCPInfo,
  MCPProbeResult,
  MCPServerSpec,
  MCPToolCallResult,
  MCPToolInfo,
  PlannedFile,
  ProjectProfile,
  ProviderStatus,
  Workspace,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { EnvSetupExecuteStepComponent } from './env-setup-execute-step.component';
import { EnvSetupMcpStepComponent } from './env-setup-mcp-step.component';
import { EnvSetupMcpToolsPanelComponent } from './env-setup-mcp-tools-panel.component';
import { EnvSetupMigrationPanelComponent } from './env-setup-migration-panel.component';
import { EnvSetupPreviewStepComponent } from './env-setup-preview-step.component';
import { EnvSetupStackStepComponent } from './env-setup-stack-step.component';
import { EnvSetupComponent } from './env-setup.component';

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: '/repos/zenit-ops',
    group: 'platform',
    defaultProvider: 'claude',
    createdAt: '2026-01-01T00:00:00Z',
    hasHarness: true,
    hasAgentDir: true,
    needsAgentMigration: false,
    hasClaudeDir: true,
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeProvider(overrides: Partial<ProviderStatus> = {}): ProviderStatus {
  return {
    id: 'claude',
    name: 'Claude Code',
    binary: 'claude',
    found: true,
    flags: [],
    models: [
      { id: 'sonnet', label: 'Sonnet' },
      { id: 'opus', label: 'Opus' },
    ],
    ...overrides,
  };
}

function makeMcpSpec(overrides: Partial<MCPServerSpec> = {}): MCPServerSpec {
  return {
    id: 'zenit-ops',
    name: 'Zenit Ops MCP',
    category: 'core',
    description: 'Native Zenit Ops tools',
    reason: 'Immer empfohlen',
    transport: 'stdio',
    command: 'zenit-ops',
    args: ['mcp'],
    selectedByDefault: true,
    installedLocally: true,
    ...overrides,
  };
}

function makeClientTarget(overrides: Partial<MCPClientTarget> = {}): MCPClientTarget {
  return {
    id: 'agent',
    label: 'Zenit .agent/',
    scope: 'workspace',
    configPath: '.agent/mcp.json',
    format: 'json',
    exists: true,
    safeDefault: true,
    description: 'Projektweite MCP-Konfiguration',
    ...overrides,
  };
}

function makePlannedFile(overrides: Partial<PlannedFile> = {}): PlannedFile {
  return {
    path: '.agent/AGENTS.md',
    action: 'create',
    category: 'context',
    summary: 'Projektkontext',
    preview: '# AGENTS\nLine 2',
    ...overrides,
  };
}

function makeStackPreset(overrides: Partial<EnvStackPreset> = {}): EnvStackPreset {
  return {
    id: 'go-angular',
    label: 'Go + Angular',
    category: 'Fullstack',
    description: 'Go Backend mit Angular Frontend',
    frameworks: ['Angular', 'Go net/http'],
    languages: ['Go', 'TypeScript'],
    defaultDevUrl: 'http://127.0.0.1:4200',
    recommendedMcp: ['zenit-ops'],
    ...overrides,
  };
}

function makeProfile(overrides: Partial<ProjectProfile> = {}): ProjectProfile {
  return {
    workspaceId: 'ws-1',
    workspaceName: 'Zenit Ops',
    rootPath: '/repos/zenit-ops',
    summary: 'Go API mit Angular Standalone Frontend',
    projectType: 'Fullstack Monorepo',
    selectedStacks: ['go-angular'],
    languages: ['Go', 'TypeScript'],
    frameworks: ['Angular'],
    databases: ['PostgreSQL'],
    devops: ['Docker'],
    testing: ['Vitest'],
    hasFrontend: true,
    hasBackend: true,
    hasGitHub: true,
    hasDocker: true,
    hasKubernetes: false,
    devServerUrl: 'http://127.0.0.1:4200',
    techs: [
      {
        id: 'angular',
        name: 'Angular',
        category: 'framework',
        version: '22',
        confidence: 'high',
        evidence: 'frontend/package.json',
      },
    ],
    layers: [
      {
        layerId: 'frontend',
        layerName: 'Frontend',
        role: 'ui',
        repoPath: 'frontend',
        primaryStack: 'Angular',
        languages: ['TypeScript'],
        frameworks: ['Angular'],
        databases: [],
        devops: [],
        testing: ['Vitest'],
        buildCommand: 'npm run build',
        testCommand: 'npm test',
        techs: [],
      },
    ],
    detectedAt: '2026-12-27T10:00:00Z',
    ...overrides,
  };
}

function makeAnalyzeResult(
  overrides: Partial<EnvArchAnalyzeResult> = {},
): EnvArchAnalyzeResult {
  return {
    profile: makeProfile(),
    recommendedMcps: [
      makeMcpSpec({ id: 'zenit-ops', name: 'Zenit Ops MCP', selectedByDefault: true }),
      makeMcpSpec({
        id: 'postgres',
        name: 'PostgreSQL MCP',
        category: 'database',
        command: 'npx',
        args: ['-y', '@modelcontextprotocol/server-postgres'],
        selectedByDefault: false,
        installedLocally: false,
      }),
    ],
    availableClients: [
      makeClientTarget({ id: 'agent', label: 'Zenit .agent/', safeDefault: true }),
      makeClientTarget({
        id: 'cursor',
        label: 'Cursor',
        scope: 'user',
        configPath: '.cursor/mcp.json',
        exists: false,
        safeDefault: false,
      }),
    ],
    plannedFiles: [
      makePlannedFile({ path: '.agent/AGENTS.md', action: 'create', summary: 'Base context' }),
      makePlannedFile({ path: '.agent/mcp.json', action: 'create', summary: 'Base MCP config' }),
    ],
    recommendedRules: ['01-zenit-ui-tokens.md'],
    recommendedAgents: ['frontend-engineer.md'],
    stackPresets: [
      makeStackPreset({ id: 'go-angular', label: 'Go + Angular' }),
      makeStackPreset({ id: 'docker-k8s', label: 'Docker & K8s', category: 'DevOps' }),
    ],
    claudeProtectedMsg: 'Bestehende Claude-Dateien bleiben geschützt.',
    ...overrides,
  };
}

function makeMcpInfo(overrides: Partial<MCPInfo> = {}): MCPInfo {
  const tools: MCPToolInfo[] = [
    {
      name: 'zenit_graph_query',
      category: 'graph',
      description: 'Durchsucht den Code Knowledge Graph.',
    },
    {
      name: 'zenit_env_status',
      category: 'env',
      description: 'Liefert den Umgebungsstatus.',
    },
  ];
  return {
    command: 'zenit-ops',
    args: ['mcp'],
    workspacePath: '/repos/zenit-ops',
    tools,
    snippets: {},
    ...overrides,
  };
}

function makeApplyResult(overrides: Partial<EnvArchApplyResult> = {}): EnvArchApplyResult {
  return {
    workspaceId: 'ws-1',
    profile: makeProfile(),
    dryRun: false,
    appliedMcps: [makeMcpSpec()],
    writtenClients: ['.agent/mcp.json'],
    files: [makePlannedFile({ path: '.agent/mcp.json', action: 'merge', summary: 'Merged' })],
    createdCount: 3,
    updatedCount: 1,
    skippedCount: 0,
    memorySeededCount: 4,
    graphNodes: 120,
    graphEdges: 240,
    readinessScore: 92,
    readinessGrade: 'A',
    message: 'KI-Umgebung erfolgreich eingerichtet',
    ...overrides,
  };
}

function makeJob(overrides: Partial<Job> = {}): Job {
  return {
    id: 'job-1',
    workspaceId: 'ws-1',
    workspacePath: '/repos/zenit-ops',
    provider: 'antigravity',
    model: 'gemini-4-neon',
    effort: 'high',
    agentName: 'env-architect',
    mode: 'auto',
    prompt: 'Refine contracts',
    status: 'QUEUED',
    createdAt: '2026-12-27T12:00:00Z',
    ...overrides,
  };
}

function makeProbeResult(overrides: Partial<MCPProbeResult> = {}): MCPProbeResult {
  return {
    id: 'zenit-ops',
    name: 'Zenit Ops MCP',
    command: 'zenit-ops',
    args: ['mcp'],
    ok: true,
    latencyMs: 18,
    serverName: 'zenit-ops',
    serverVersion: '1.4.0',
    protocolVersion: '2025-03-26',
    toolCount: 2,
    tools: ['zenit_graph_query', 'zenit_env_status'],
    ...overrides,
  };
}

function makeMigrationResult(
  overrides: Partial<AgentMigrationResult> = {},
): AgentMigrationResult {
  return {
    workspacePath: '/repos/zenit-ops',
    targetDir: '/repos/zenit-ops/.agent',
    dryRun: true,
    changed: true,
    migrated: ['.agent/rules/01.md'],
    merged: [],
    claudeImported: [],
    skipped: [],
    removedLegacy: [],
    summary: 'Dry-Run bereit',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('EnvSetupComponent', () => {
  let fixture: ComponentFixture<EnvSetupComponent> | undefined;
  let component: EnvSetupComponent;
  let state: WorkstationStateService;
  let router: Router;
  let httpMock: HttpTestingController;
  let mockToast: {
    info: ReturnType<typeof vi.fn<ZToast['info']>>;
    success: ReturnType<typeof vi.fn<ZToast['success']>>;
    warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
    error: ReturnType<typeof vi.fn<ZToast['error']>>;
  };
  let originalClipboardDescriptor: PropertyDescriptor | undefined;

  const getRoot = (): HTMLElement => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return fixture.nativeElement as HTMLElement;
  };

  const getButtonByText = (label: string): HTMLButtonElement => {
    const btn = Array.from(getRoot().querySelectorAll<HTMLButtonElement>('button')).find((el) =>
      el.textContent?.includes(label),
    );
    if (!btn) {
      throw new Error(`Button not found: ${label}`);
    }
    return btn;
  };

  const createFixture = (): ComponentFixture<EnvSetupComponent> => {
    fixture = TestBed.createComponent(EnvSetupComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
    return fixture;
  };

  const mountWithAnalysis = async (
    analyzeResult: EnvArchAnalyzeResult = makeAnalyzeResult(),
    mcpInfo: MCPInfo = makeMcpInfo(),
    ws: Workspace = makeWorkspace(),
  ): Promise<void> => {
    state.workspaces.set([ws]);
    state.selectedWorkspaceId.set(ws.id);
    const created = createFixture();

    const analyzeReq = httpMock.expectOne(`/api/workspaces/${ws.id}/envarch/analyze`);
    expect(analyzeReq.request.method).toBe('POST');
    expect(analyzeReq.request.body).toEqual({});
    analyzeReq.flush(analyzeResult);

    const mcpReq = httpMock.expectOne(`/api/mcp/info?workspaceId=${encodeURIComponent(ws.id)}`);
    expect(mcpReq.request.method).toBe('GET');
    mcpReq.flush(mcpInfo);

    await flushMicrotasks();
    created.detectChanges();
  };

  beforeEach(async () => {
    localStorage.clear();
    originalClipboardDescriptor = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
    mockToast = {
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 1),
      warning: vi.fn<ZToast['warning']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [EnvSetupComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ZToast, useValue: mockToast },
      ],
    }).compileComponents();

    state = TestBed.inject(WorkstationStateService);
    router = TestBed.inject(Router);
    state.wsConnected.set(true);
    state.activeProvider.set('claude');
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = undefined;
    httpMock.verify();
    vi.restoreAllMocks();
    if (originalClipboardDescriptor) {
      Object.defineProperty(navigator, 'clipboard', originalClipboardDescriptor);
    } else {
      Reflect.deleteProperty(navigator, 'clipboard');
    }
    localStorage.clear();
  });

  describe('component creation and initial analyze loading', () => {
    it('creates the component and renders the empty state when no workspace is selected', () => {
      createFixture();

      expect(component).toBeTruthy();
      expect(component.analyzeResult()).toBeNull();
      expect(getRoot().textContent).toContain('Kein Projekt ausgewählt');
      expect(getRoot().querySelector('app-env-setup-stack-step')).toBeNull();
      expect(getRoot().querySelector('app-env-setup-mcp-step')).toBeNull();
      expect(getRoot().querySelector('app-env-setup-preview-step')).toBeNull();
      expect(getRoot().querySelector('app-env-setup-execute-step')).toBeNull();
      httpMock.expectNone('/api/workspaces/ws-1/envarch/analyze');
      httpMock.expectNone('/api/mcp/info?workspaceId=ws-1');
    });

    it('shows analyzing state while loading and populates defaults after analyze and MCP info resolve', async () => {
      const ws = makeWorkspace();
      state.workspaces.set([ws]);
      state.selectedWorkspaceId.set(ws.id);
      const created = createFixture();

      expect(component.analyzing()).toBe(true);
      expect(component.loadingMcpInfo()).toBe(true);
      expect(getRoot().textContent).toContain('Projekt-Stack wird analysiert');
      expect(getRoot().querySelector('app-env-setup-stack-step')).toBeNull();

      const analyzeReq = httpMock.expectOne('/api/workspaces/ws-1/envarch/analyze');
      expect(analyzeReq.request.method).toBe('POST');
      expect(analyzeReq.request.body).toEqual({});
      analyzeReq.flush(makeAnalyzeResult());

      const mcpReq = httpMock.expectOne('/api/mcp/info?workspaceId=ws-1');
      expect(mcpReq.request.method).toBe('GET');
      mcpReq.flush(makeMcpInfo());

      await flushMicrotasks();
      created.detectChanges();

      expect(component.analyzing()).toBe(false);
      expect(component.loadingMcpInfo()).toBe(false);
      expect(component.analyzeError()).toBe('');
      expect(component.selectedStacks()).toEqual(['go-angular']);
      expect(component.devServerUrl()).toBe('http://127.0.0.1:4200');
      expect(component.selectedMcpIds()).toEqual(['zenit-ops']);
      expect(component.selectedClientIds()).toEqual(['agent']);
      expect(component.selectedPlaygroundTool()).toBe('zenit_graph_query');
      expect(component.playgroundArgsJson()).toContain('"query": "server"');
      expect(getRoot().querySelector('app-env-setup-migration-panel')).not.toBeNull();
      expect(getRoot().querySelector('app-env-setup-mcp-tools-panel')).not.toBeNull();
    });

    it('renders error alert and toast on analyze failure and retries via header button', async () => {
      const ws = makeWorkspace();
      state.workspaces.set([ws]);
      state.selectedWorkspaceId.set(ws.id);
      const created = createFixture();

      const failReq = httpMock.expectOne('/api/workspaces/ws-1/envarch/analyze');
      failReq.flush(
        { error: 'Analyse-Service nicht erreichbar' },
        { status: 500, statusText: 'Server Error' },
      );
      httpMock.expectOne('/api/mcp/info?workspaceId=ws-1').flush(makeMcpInfo());

      await flushMicrotasks();
      created.detectChanges();

      expect(component.analyzing()).toBe(false);
      expect(component.analyzeError()).toBe('Analyse-Service nicht erreichbar');
      expect(mockToast.error).toHaveBeenCalledWith('Analyse-Service nicht erreichbar');
      expect(getRoot().textContent).toContain('Projekt-Analyse fehlgeschlagen');
      expect(getRoot().textContent).toContain('Analyse-Service nicht erreichbar');

      getButtonByText('Neu analysieren').click();

      const retryReq = httpMock.expectOne('/api/workspaces/ws-1/envarch/analyze');
      retryReq.flush(makeAnalyzeResult());

      await flushMicrotasks();
      created.detectChanges();

      expect(component.analyzeError()).toBe('');
      expect(component.analyzeResult()).not.toBeNull();
      expect(getRoot().querySelector('app-env-setup-stack-step')).not.toBeNull();
    });

    it('resets state on workspace switch and ignores stale analyze responses', async () => {
      await mountWithAnalysis();
      component.projectHint.set('Custom Hinweis');
      component.onCustomMcpAdd(makeMcpSpec({ id: 'custom-one', name: 'Custom One' }));
      component.probeResults.set([makeProbeResult()]);

      const firstReanalyze = component.analyze(false);
      const staleReq = httpMock.expectOne('/api/workspaces/ws-1/envarch/analyze');

      const ws2 = makeWorkspace({ id: 'ws-2', name: 'Second Repo', path: '/repos/second' });
      state.workspaces.set([makeWorkspace(), ws2]);
      state.selectedWorkspaceId.set('ws-2');
      fixture?.detectChanges();

      expect(component.analyzeResult()).toBeNull();
      expect(component.projectHint()).toBe('');
      expect(component.customMcps()).toEqual([]);
      expect(component.probeResults()).toEqual([]);

      const ws2AnalyzeReq = httpMock.expectOne('/api/workspaces/ws-2/envarch/analyze');
      const ws2McpReq = httpMock.expectOne('/api/mcp/info?workspaceId=ws-2');

      ws2AnalyzeReq.flush(
        makeAnalyzeResult({
          profile: makeProfile({ workspaceId: 'ws-2', workspaceName: 'Second Repo' }),
        }),
      );
      ws2McpReq.flush(makeMcpInfo({ workspacePath: '/repos/second' }));
      staleReq.flush(
        makeAnalyzeResult({
          profile: makeProfile({ workspaceId: 'ws-1', workspaceName: 'Stale Repo' }),
        }),
      );

      await firstReanalyze;
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.analyzeResult()?.profile.workspaceName).toBe('Second Repo');
    });
  });

  describe('step layout and stack step flow', () => {
    it('renders all four workflow steps sequentially (stack, mcp, preview, execute) after load', async () => {
      await mountWithAnalysis();

      const steps = Array.from(
        getRoot().querySelectorAll(
          'app-env-setup-stack-step, app-env-setup-mcp-step, app-env-setup-preview-step, app-env-setup-execute-step',
        ),
      ).map((el) => el.tagName.toLowerCase());

      expect(steps).toEqual([
        'app-env-setup-stack-step',
        'app-env-setup-mcp-step',
        'app-env-setup-preview-step',
        'app-env-setup-execute-step',
      ]);

      const text = getRoot().textContent ?? '';
      expect(text).toContain('Schritt 1:');
      expect(text).toContain('Schritt 2:');
      expect(text).toContain('Schritt 3:');
      expect(text).toContain('Schritt 4:');
    });

    it('toggles stack presets, clears stacks/hints, and keeps user-edited devServerUrl', async () => {
      await mountWithAnalysis();

      const presetButtons = Array.from(
        getRoot().querySelectorAll<HTMLButtonElement>('.es-preset-chip'),
      );
      expect(presetButtons.length).toBe(2);
      expect(presetButtons[0].getAttribute('aria-pressed')).toBe('true');
      expect(presetButtons[1].getAttribute('aria-pressed')).toBe('false');

      component.onDevServerUrlInput('http://127.0.0.1:5173');
      component.projectHint.set('Mit Redis Cache');
      presetButtons[1].click();
      fixture?.detectChanges();

      expect(component.selectedStacks()).toEqual(['go-angular', 'docker-k8s']);
      const toggleReq = httpMock.expectOne('/api/workspaces/ws-1/envarch/analyze');
      expect(toggleReq.request.body).toEqual({
        projectHint: 'Mit Redis Cache',
        selectedStacks: ['go-angular', 'docker-k8s'],
        devServerUrl: 'http://127.0.0.1:5173',
      });
      toggleReq.flush(
        makeAnalyzeResult({
          profile: makeProfile({ devServerUrl: 'http://127.0.0.1:4200' }),
        }),
      );
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.devServerUrl()).toBe('http://127.0.0.1:5173');

      const stackStep = fixture?.debugElement.query(By.directive(EnvSetupStackStepComponent))
        .componentInstance as EnvSetupStackStepComponent;
      stackStep.stacksClear.emit();
      const clearStacksReq = httpMock.expectOne('/api/workspaces/ws-1/envarch/analyze');
      expect(clearStacksReq.request.body).toEqual({
        projectHint: 'Mit Redis Cache',
        devServerUrl: 'http://127.0.0.1:5173',
      });
      clearStacksReq.flush(makeAnalyzeResult());
      await flushMicrotasks();

      stackStep.clearHintAndReanalyze.emit();
      const clearHintReq = httpMock.expectOne('/api/workspaces/ws-1/envarch/analyze');
      expect(clearHintReq.request.body).toEqual({
        devServerUrl: 'http://127.0.0.1:5173',
      });
      clearHintReq.flush(makeAnalyzeResult());
      await flushMicrotasks();

      expect(component.projectHint()).toBe('');
      expect(component.selectedStacks()).toEqual([]);
    });
  });

  describe('toggling MCP servers, custom MCPs, and client targets', () => {
    it('toggles recommended MCP servers and target clients and updates selected UI state', async () => {
      await mountWithAnalysis();

      const mcpStep = fixture?.debugElement.query(By.directive(EnvSetupMcpStepComponent))
        .componentInstance as EnvSetupMcpStepComponent;

      mcpStep.mcpToggle.emit({ id: 'postgres', checked: true });
      mcpStep.clientToggle.emit({ id: 'cursor', checked: true });
      fixture?.detectChanges();

      expect(component.selectedMcpIds()).toEqual(['zenit-ops', 'postgres']);
      expect(component.selectedClientIds()).toEqual(['agent', 'cursor']);
      expect(getRoot().querySelectorAll('.es-mcp-card--selected').length).toBe(2);
      expect(getRoot().querySelectorAll('.es-client-card--selected').length).toBe(2);

      mcpStep.mcpToggle.emit({ id: 'zenit-ops', checked: false });
      mcpStep.clientToggle.emit({ id: 'agent', checked: false });
      fixture?.detectChanges();

      expect(component.selectedMcpIds()).toEqual(['postgres']);
      expect(component.selectedClientIds()).toEqual(['cursor']);
    });

    it('adds, preserves across re-analysis, warns on, and removes custom MCP servers', async () => {
      await mountWithAnalysis();

      const mcpStep = fixture?.debugElement.query(By.directive(EnvSetupMcpStepComponent))
        .componentInstance as EnvSetupMcpStepComponent;
      const custom = makeMcpSpec({
        id: 'acme-docs',
        name: 'Acme Docs MCP',
        category: 'custom',
        command: 'npx',
        args: ['-y', '@acme/docs'],
      });

      mcpStep.customMcpAdd.emit(custom);
      mcpStep.customMcpWarning.emit('Duplikat erkannt');
      fixture?.detectChanges();

      expect(component.customMcps()).toEqual([custom]);
      expect(component.selectedMcpIds()).toEqual(['zenit-ops', 'acme-docs']);
      expect(component.allMcps().map((m) => m.id)).toEqual(['zenit-ops', 'postgres', 'acme-docs']);
      expect(mockToast.success).toHaveBeenCalledWith(
        'Eigener MCP-Server „Acme Docs MCP“ hinzugefügt.',
      );
      expect(mockToast.warning).toHaveBeenCalledWith('Duplikat erkannt');

      // Re-analysis keeps custom MCP selected and restores safeDefault clients if emptied.
      component.selectedClientIds.set([]);
      const reanalyzePromise = component.analyze(false);
      httpMock.expectOne('/api/workspaces/ws-1/envarch/analyze').flush(makeAnalyzeResult());
      await reanalyzePromise;
      fixture?.detectChanges();

      expect(component.selectedMcpIds()).toEqual(['zenit-ops', 'acme-docs']);
      expect(component.selectedClientIds()).toEqual(['agent']);

      mcpStep.customMcpRemove.emit('acme-docs');
      fixture?.detectChanges();

      expect(component.customMcps()).toEqual([]);
      expect(component.selectedMcpIds()).toEqual(['zenit-ops']);
    });
  });

  describe('preview generation and provisioning options', () => {
    it('loads MCP config preview, merges preview files, toggles options, and copies preview', async () => {
      const writeText = vi.fn<(text: string) => Promise<void>>(() => Promise.resolve());
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: { writeText },
      });

      await mountWithAnalysis();

      const previewStep = fixture?.debugElement.query(By.directive(EnvSetupPreviewStepComponent))
        .componentInstance as EnvSetupPreviewStepComponent;
      previewStep.buildCodeGraphChange.emit(false);
      previewStep.seedMemoryChange.emit(false);
      previewStep.applyPolicyPresetChange.emit(false);
      previewStep.installGitHookChange.emit(true);
      fixture?.detectChanges();

      expect(component.buildCodeGraph()).toBe(false);
      expect(component.seedMemory()).toBe(false);
      expect(component.applyPolicyPreset()).toBe(false);
      expect(component.installGitHook()).toBe(true);

      getButtonByText('MCP-Konfig-Vorschau laden').click();

      const previewReq = httpMock.expectOne('/api/workspaces/ws-1/envarch/mcp-preview');
      expect(previewReq.request.method).toBe('POST');
      expect(previewReq.request.body).toEqual({
        selectedMcpIds: ['zenit-ops'],
        targetClients: ['agent'],
        selectedStacks: ['go-angular'],
      });
      previewReq.flush({
        files: [
          makePlannedFile({
            path: '.agent/mcp.json',
            action: 'merge',
            summary: 'Updated MCP preview',
          }),
          makePlannedFile({
            path: '.cursor/mcp.json',
            action: 'create',
            summary: 'Cursor MCP preview',
          }),
        ],
        mcps: [makeMcpSpec()],
      });

      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loadingMcpPreview()).toBe(false);
      expect(component.allPreviewFiles().map((f) => f.path)).toEqual([
        '.agent/AGENTS.md',
        '.agent/mcp.json',
        '.cursor/mcp.json',
      ]);
      expect(
        component.allPreviewFiles().find((f) => f.path === '.agent/mcp.json')?.action,
      ).toBe('merge');
      expect(mockToast.success).toHaveBeenCalledWith('MCP-Konfig-Vorschau geladen (2 Dateien).');

      previewStep.copyPreview.emit({ text: '{"mcpServers":{}}', label: '.agent/mcp.json' });
      await flushMicrotasks();

      expect(writeText).toHaveBeenCalledWith('{"mcpServers":{}}');
      expect(mockToast.success).toHaveBeenCalledWith(
        '.agent/mcp.json in die Zwischenablage kopiert.',
      );
    });

    it('reports toast error when MCP preview fails or clipboard copy rejects', async () => {
      const writeText = vi.fn<(text: string) => Promise<void>>(() =>
        Promise.reject(new Error('denied')),
      );
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: { writeText },
      });

      await mountWithAnalysis();

      const previewPromise = component.loadMcpPreview();
      httpMock
        .expectOne('/api/workspaces/ws-1/envarch/mcp-preview')
        .flush({ error: 'Vorschau fehlgeschlagen' }, { status: 500, statusText: 'Server Error' });
      await previewPromise;

      expect(component.loadingMcpPreview()).toBe(false);
      expect(mockToast.error).toHaveBeenCalledWith('Vorschau fehlgeschlagen');

      await component.copyText('secret', 'Snippet');
      expect(mockToast.error).toHaveBeenCalledWith('Konnte nicht in die Zwischenablage kopieren.');
    });
  });

  describe('apply, AI architect execute flow, and migration', () => {
    it('applies setup deterministically, renders readiness metrics, refreshes workspaces, and re-analyzes', async () => {
      const refreshSpy = vi.spyOn(state, 'refreshWorkspaces').mockResolvedValue(undefined);
      await mountWithAnalysis();

      component.projectHint.set('API first');
      component.installGitHook.set(true);
      const custom = makeMcpSpec({ id: 'docs-mcp', name: 'Docs MCP', category: 'custom' });
      component.onCustomMcpAdd(custom);

      getButtonByText('Sofort einrichten').click();

      const applyReq = httpMock.expectOne('/api/workspaces/ws-1/envarch/apply');
      expect(applyReq.request.method).toBe('POST');
      expect(applyReq.request.body).toEqual({
        projectHint: 'API first',
        selectedStacks: ['go-angular'],
        devServerUrl: 'http://127.0.0.1:4200',
        selectedMcpIds: ['zenit-ops', 'docs-mcp'],
        customMcps: [custom],
        targetClients: ['agent'],
        buildCodeGraph: true,
        installGitHook: true,
        seedMemory: true,
        applyPolicyPreset: true,
        dryRun: false,
      });
      const result = makeApplyResult({ readinessScore: 95, readinessGrade: 'A' });
      applyReq.flush(result);

      await flushMicrotasks();
      const reanalyzeReq = httpMock.expectOne('/api/workspaces/ws-1/envarch/analyze');
      reanalyzeReq.flush(makeAnalyzeResult());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.applying()).toBe(false);
      expect(component.applyError()).toBe('');
      expect(component.applyResult()).toEqual(result);
      expect(refreshSpy).toHaveBeenCalledTimes(1);
      expect(mockToast.success).toHaveBeenCalledWith(
        'Umgebung eingerichtet — Readiness Score 95\u00a0% (Note A).',
      );
      expect(getRoot().textContent).toContain('Readiness Score: 95');
    });

    it('surfaces applyError alert and toast when applySetup fails', async () => {
      await mountWithAnalysis();

      const applyPromise = component.applySetup();
      httpMock
        .expectOne('/api/workspaces/ws-1/envarch/apply')
        .flush({ error: 'Schreibfehler' }, { status: 500, statusText: 'Server Error' });
      await applyPromise;
      fixture?.detectChanges();

      expect(component.applying()).toBe(false);
      expect(component.applyError()).toBe('Schreibfehler');
      expect(mockToast.error).toHaveBeenCalledWith('Schreibfehler');
      expect(getRoot().textContent).toContain('Einrichtung fehlgeschlagen');
      expect(getRoot().textContent).toContain('Schreibfehler');
    });

    it('initializes Antigravity default model, launches AI architect, and navigates to mission-control', async () => {
      const refreshSpy = vi.spyOn(state, 'refreshWorkspaces').mockResolvedValue(undefined);
      const navigateSpy = vi.spyOn(router, 'navigate').mockResolvedValue(true);

      state.providers.set([
        makeProvider({ id: 'claude', name: 'Claude Code' }),
        makeProvider({
          id: 'antigravity',
          name: 'Antigravity',
          binary: 'agy',
          models: [
            { id: 'gemini-4-neon', label: 'Gemini 4 Neon' },
            { id: 'gemini-4-flash', label: 'Gemini 4 Flash' },
          ],
        }),
      ]);

      await mountWithAnalysis();

      expect(component.aiProvider()).toBe('antigravity');
      expect(component.aiModel()).toBe('gemini-4-neon');
      expect(component.aiEffort()).toBe('high');

      const execStep = fixture?.debugElement.query(By.directive(EnvSetupExecuteStepComponent))
        .componentInstance as EnvSetupExecuteStepComponent;
      execStep.aiGoalChange.emit('Verträge schärfen');
      execStep.aiProviderChange.emit('claude');
      expect(component.aiModel()).toBe('');

      execStep.aiProviderChange.emit('antigravity');
      expect(component.aiModel()).toBe('gemini-4-neon');
      execStep.aiEffortChange.emit('xhigh');
      fixture?.detectChanges();

      getButtonByText('KI-Architekt starten (Autonom)').click();

      const aiReq = httpMock.expectOne('/api/workspaces/ws-1/envarch/ai-setup');
      expect(aiReq.request.method).toBe('POST');
      expect(aiReq.request.body).toEqual({
        selectedStacks: ['go-angular'],
        devServerUrl: 'http://127.0.0.1:4200',
        selectedMcpIds: ['zenit-ops'],
        targetClients: ['agent'],
        buildCodeGraph: true,
        installGitHook: false,
        seedMemory: true,
        applyPolicyPreset: true,
        dryRun: false,
        goal: 'Verträge schärfen',
        provider: 'antigravity',
        model: 'gemini-4-neon',
        effort: 'xhigh',
      });
      const applyRes = makeApplyResult({ readinessScore: 98 });
      aiReq.flush({
        apply: applyRes,
        job: makeJob(),
        runtime: { workspaceId: 'ws-1', status: 'RUNNING', queue: [] },
      });

      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.launchingAI()).toBe(false);
      expect(component.applyResult()).toEqual(applyRes);
      expect(refreshSpy).toHaveBeenCalledTimes(1);
      expect(navigateSpy).toHaveBeenCalledWith(['/mission-control']);
      expect(mockToast.success).toHaveBeenCalledWith(
        'Grund-Setup fertig & autonomer KI-Architekt gestartet (antigravity · gemini-4-neon).',
      );
    });

    it('surfaces applyError when launchAIArchitect fails', async () => {
      await mountWithAnalysis();

      const launchPromise = component.launchAIArchitect();
      httpMock
        .expectOne('/api/workspaces/ws-1/envarch/ai-setup')
        .flush({ message: 'Provider nicht verfügbar' }, { status: 503, statusText: 'Unavailable' });
      await launchPromise;
      fixture?.detectChanges();

      expect(component.launchingAI()).toBe(false);
      expect(component.applyError()).toBe('Provider nicht verfügbar');
      expect(mockToast.error).toHaveBeenCalledWith('Provider nicht verfügbar');
    });

    it('runs .agent/ migration in dry-run and apply modes and handles errors', async () => {
      const refreshSpy = vi.spyOn(state, 'refreshWorkspaces').mockResolvedValue(undefined);
      await mountWithAnalysis();

      const migrationPanel = fixture?.debugElement.query(
        By.directive(EnvSetupMigrationPanelComponent),
      ).componentInstance as EnvSetupMigrationPanelComponent;

      migrationPanel.runMigration.emit(true);
      const dryRunReq = httpMock.expectOne('/api/workspaces/ws-1/agent/migrate');
      expect(dryRunReq.request.method).toBe('POST');
      expect(dryRunReq.request.body).toEqual({
        dryRun: true,
        includeClaude: true,
        removeEmptyLegacy: true,
      });
      dryRunReq.flush(
        makeMigrationResult({
          dryRun: true,
          summary: 'Vorschau erstellt',
          merged: undefined as unknown as string[],
        }),
      );

      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.migratingDryRun()).toBe(false);
      expect(component.migrationResult()?.merged).toEqual([]);
      expect(refreshSpy).not.toHaveBeenCalled();
      expect(mockToast.success).toHaveBeenCalledWith('Vorschau erstellt');

      migrationPanel.runMigration.emit(false);
      const applyMigReq = httpMock.expectOne('/api/workspaces/ws-1/agent/migrate');
      expect(applyMigReq.request.body).toEqual({
        dryRun: false,
        includeClaude: true,
        removeEmptyLegacy: true,
      });
      applyMigReq.flush(makeMigrationResult({ dryRun: false, summary: 'Migriert' }));

      await flushMicrotasks();
      const postMigAnalyze = httpMock.expectOne('/api/workspaces/ws-1/envarch/analyze');
      expect(postMigAnalyze.request.body).toEqual({});
      postMigAnalyze.flush(makeAnalyzeResult());
      await flushMicrotasks();

      expect(component.migratingApply()).toBe(false);
      expect(refreshSpy).toHaveBeenCalledTimes(1);
      expect(mockToast.success).toHaveBeenCalledWith('Migriert');

      const failedMig = component.runAgentMigration(true);
      httpMock
        .expectOne('/api/workspaces/ws-1/agent/migrate')
        .flush({ error: 'Konflikt' }, { status: 409, statusText: 'Conflict' });
      await failedMig;

      expect(component.migrationError()).toBe('Konflikt');
      expect(mockToast.error).toHaveBeenCalledWith('Konflikt');
    });
  });

  describe('computed signals and live MCP tools panel', () => {
    it('computes derived profile, MCP, preview, probe, and provider model signals accurately', async () => {
      state.providers.set([
        makeProvider({
          id: 'claude',
          models: [{ id: 'sonnet', label: 'Sonnet' }],
        }),
        makeProvider({
          id: 'codex',
          name: 'Codex',
          binary: 'codex',
          models: [{ id: 'gpt-5-codex', label: 'GPT-5 Codex' }],
        }),
      ]);
      state.activeProvider.set('codex');

      await mountWithAnalysis();

      expect(component.detectedTechs().map((t) => t.id)).toEqual(['angular']);
      expect(component.profileLayers().map((l) => l.layerId)).toEqual(['frontend']);
      expect(component.stackPresets().map((s) => s.id)).toEqual(['go-angular', 'docker-k8s']);
      expect(component.recommendedMcps().map((m) => m.id)).toEqual(['zenit-ops', 'postgres']);
      expect(component.availableClients().map((c) => c.id)).toEqual(['agent', 'cursor']);
      expect(component.recommendedRules()).toEqual(['01-zenit-ui-tokens.md']);
      expect(component.recommendedAgents()).toEqual(['frontend-engineer.md']);
      expect(component.availableProviders().map((p) => p.id)).toEqual(['claude', 'codex']);
      expect(component.activeModelOptions().map((m) => m.id)).toEqual(['sonnet']);

      component.onCustomMcpAdd(makeMcpSpec({ id: 'zenit-ops', name: 'Duplicate Override' }));
      expect(component.allMcps().map((m) => m.id)).toEqual(['zenit-ops', 'postgres']);
      expect(component.allMcps()[0].name).toBe('Zenit Ops MCP');

      component.probeResults.set([
        makeProbeResult({ id: 'p1', ok: true }),
        makeProbeResult({ id: 'p2', ok: false, error: 'timeout' }),
        makeProbeResult({ id: 'p3', ok: true }),
      ]);
      expect(component.probeOkCount()).toBe(2);
      expect(component.probeErrorCount()).toBe(1);

      expect(component.mcpTools().map((t) => t.name)).toEqual([
        'zenit_graph_query',
        'zenit_env_status',
      ]);
      expect(component.selectedPlaygroundToolInfo()?.category).toBe('graph');
    });

    it('probes MCP servers across all-OK, partial, empty, and error responses', async () => {
      await mountWithAnalysis();

      getButtonByText('Konfigurierte MCP-Server live testen').click();
      const okReq = httpMock.expectOne('/api/workspaces/ws-1/mcp/probe');
      expect(okReq.request.method).toBe('POST');
      expect(okReq.request.body).toEqual({});
      okReq.flush({ results: [makeProbeResult({ id: 'p1', ok: true })] });
      await flushMicrotasks();
      expect(mockToast.success).toHaveBeenCalledWith(
        'Alle 1 MCP-Server haben den Live-Handshake bestanden.',
      );

      const partialProbe = component.runMcpProbe();
      httpMock.expectOne('/api/workspaces/ws-1/mcp/probe').flush({
        results: [makeProbeResult({ id: 'p1', ok: true }), makeProbeResult({ id: 'p2', ok: false })],
      });
      await partialProbe;
      expect(mockToast.warning).toHaveBeenCalledWith('1 von 2 MCP-Servern erreichbar.');

      const emptyProbe = component.runMcpProbe();
      httpMock.expectOne('/api/workspaces/ws-1/mcp/probe').flush({ results: [] });
      await emptyProbe;
      expect(mockToast.warning).toHaveBeenCalledWith(
        'Keine konfigurierten MCP-Server für diesen Workspace gefunden.',
      );

      const failedProbe = component.runMcpProbe();
      httpMock
        .expectOne('/api/workspaces/ws-1/mcp/probe')
        .flush({ error: 'Prober abgestürzt' }, { status: 500, statusText: 'Server Error' });
      await failedProbe;
      expect(component.probeError()).toBe('Prober abgestürzt');
      expect(mockToast.error).toHaveBeenCalledWith('Prober abgestürzt');
    });

    it('validates JSON args, runs playground tools, and handles MCP tool catalog errors', async () => {
      await mountWithAnalysis();

      const toolsPanel = fixture?.debugElement.query(
        By.directive(EnvSetupMcpToolsPanelComponent),
      ).componentInstance as EnvSetupMcpToolsPanelComponent;

      toolsPanel.playgroundToolChange.emit('zenit_env_status');
      expect(component.selectedPlaygroundTool()).toBe('zenit_env_status');
      expect(component.playgroundArgsJson()).toBe('{}');

      toolsPanel.playgroundArgsJsonChange.emit('[1, 2]');
      toolsPanel.runPlaygroundTool.emit();
      expect(component.playgroundError()).toContain('JSON-Objekt');
      httpMock.expectNone('/api/workspaces/ws-1/mcp/call');

      toolsPanel.resetPlaygroundArgs.emit();
      expect(component.playgroundError()).toBe('');
      toolsPanel.playgroundArgsJsonChange.emit('{"detail": true}');
      toolsPanel.runPlaygroundTool.emit();

      const callReq = httpMock.expectOne('/api/workspaces/ws-1/mcp/call');
      expect(callReq.request.method).toBe('POST');
      expect(callReq.request.body).toEqual({
        tool: 'zenit_env_status',
        args: { detail: true },
      });
      const callResult: MCPToolCallResult = {
        tool: 'zenit_env_status',
        ok: true,
        durationMs: 42,
        output: { ready: true },
      };
      callReq.flush(callResult);
      await flushMicrotasks();

      expect(component.playgroundResult()).toEqual(callResult);
      expect(mockToast.success).toHaveBeenCalledWith('zenit_env_status in 42\u00a0ms ausgeführt.');

      const warnCall = component.runPlaygroundTool();
      httpMock.expectOne('/api/workspaces/ws-1/mcp/call').flush({
        tool: 'zenit_env_status',
        ok: false,
        durationMs: 10,
        output: null,
        error: 'not ready',
      });
      await warnCall;
      expect(mockToast.warning).toHaveBeenCalledWith('zenit_env_status meldete einen Fehler.');

      const failCall = component.runPlaygroundTool();
      httpMock
        .expectOne('/api/workspaces/ws-1/mcp/call')
        .flush({ error: 'Tool-Timeout' }, { status: 504, statusText: 'Timeout' });
      await failCall;
      expect(component.playgroundError()).toBe('Tool-Timeout');
      expect(mockToast.error).toHaveBeenCalledWith('Tool-Timeout');

      const failCatalog = component.loadMcpTools();
      httpMock
        .expectOne('/api/mcp/info?workspaceId=ws-1')
        .flush({ error: 'Katalog nicht verfügbar' }, { status: 500, statusText: 'Server Error' });
      await failCatalog;
      expect(component.loadingMcpInfo()).toBe(false);
      expect(mockToast.error).toHaveBeenCalledWith('Katalog nicht verfügbar');
    });
  });
});
