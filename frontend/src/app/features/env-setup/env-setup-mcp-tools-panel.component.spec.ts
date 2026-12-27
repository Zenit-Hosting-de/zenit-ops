import { provideHttpClient } from '@angular/common/http';
import {
  HttpTestingController,
  provideHttpClientTesting,
} from '@angular/common/http/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type {
  EnvArchAnalyzeResult,
  MCPInfo,
  MCPProbeResult,
  MCPToolCallResult,
  MCPToolInfo,
  Workspace,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { EnvSetupMcpToolsPanelComponent } from './env-setup-mcp-tools-panel.component';
import { getDefaultToolArgs } from './env-setup-ui.util';
import { EnvSetupComponent } from './env-setup.component';

interface PanelInputState {
  probingMcp: boolean;
  probeError: string;
  probeResults: readonly MCPProbeResult[];
  probeOkCount: number;
  probeErrorCount: number;
  loadingMcpInfo: boolean;
  mcpTools: readonly MCPToolInfo[];
  selectedPlaygroundTool: string;
  selectedPlaygroundToolInfo: MCPToolInfo | null;
  playgroundArgsJson: string;
  runningPlaygroundTool: boolean;
  playgroundError: string;
  playgroundResult: MCPToolCallResult | null;
}

interface MockToast {
  info: ReturnType<typeof vi.fn<ZToast['info']>>;
  success: ReturnType<typeof vi.fn<ZToast['success']>>;
  warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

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
    hasClaudeDir: false,
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeAnalyzeResult(workspaceId = 'ws-1'): EnvArchAnalyzeResult {
  return {
    profile: {
      workspaceId,
      workspaceName: 'Zenit Ops',
      rootPath: '/repos/zenit-ops',
      summary: 'Go + Angular monorepo',
      projectType: 'fullstack',
      selectedStacks: ['go', 'angular'],
      languages: ['Go', 'TypeScript'],
      frameworks: ['Angular'],
      databases: [],
      devops: [],
      testing: ['Vitest'],
      hasFrontend: true,
      hasBackend: true,
      hasGitHub: true,
      hasDocker: false,
      hasKubernetes: false,
      techs: [],
      layers: [],
      detectedAt: '2026-12-27T12:00:00Z',
    },
    recommendedMcps: [],
    availableClients: [],
    plannedFiles: [],
    recommendedRules: [],
    recommendedAgents: [],
    stackPresets: [],
    claudeProtectedMsg: '',
  };
}

function makeProbeResult(
  overrides: Partial<MCPProbeResult> = {},
): MCPProbeResult {
  return {
    id: 'zenit-ops',
    name: 'Zenit Ops MCP',
    command: 'zenit-ops',
    args: ['mcp'],
    ok: true,
    latencyMs: 1234,
    serverName: 'zenit-ops-server',
    serverVersion: '1.4.2',
    protocolVersion: '2025-03-26',
    toolCount: 2,
    tools: ['zenit_env_status', 'zenit_graph_query'],
    ...overrides,
  };
}

function makeTool(overrides: Partial<MCPToolInfo> = {}): MCPToolInfo {
  return {
    name: 'zenit_graph_query',
    category: 'graph',
    description: 'Fragt den Code-Graph im Workspace ab.',
    ...overrides,
  };
}

function makeTools(): MCPToolInfo[] {
  return [
    makeTool(),
    makeTool({
      name: 'zenit_browser_navigate',
      category: 'browser',
      description: 'Öffnet eine URL im CDP-Browser.',
    }),
    makeTool({
      name: 'zenit_custom_ping',
      category: 'custom',
      description: 'Prüft die Verbindung zum Server.',
    }),
  ];
}

function makeMcpInfo(tools: MCPToolInfo[] = makeTools()): MCPInfo {
  return {
    command: 'zenit-ops',
    args: ['mcp'],
    workspacePath: '/repos/zenit-ops',
    tools,
    snippets: {},
  };
}

function makeDefaultPanelInputs(): PanelInputState {
  return {
    probingMcp: false,
    probeError: '',
    probeResults: [],
    probeOkCount: 0,
    probeErrorCount: 0,
    loadingMcpInfo: false,
    mcpTools: [],
    selectedPlaygroundTool: '',
    selectedPlaygroundToolInfo: null,
    playgroundArgsJson: '{}',
    runningPlaygroundTool: false,
    playgroundError: '',
    playgroundResult: null,
  };
}

function findButton(root: ParentNode, text: string): HTMLButtonElement {
  const match = Array.from(root.querySelectorAll<HTMLButtonElement>('button')).find(
    (btn) => btn.textContent?.includes(text),
  );
  if (!match) {
    throw new Error(`Button containing "${text}" not found`);
  }
  return match;
}

function getRequiredElement<T extends Element>(
  root: ParentNode,
  selector: string,
): T {
  const el = root.querySelector<T>(selector);
  if (!el) {
    throw new Error(`Element matching "${selector}" not found`);
  }
  return el;
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('EnvSetupMcpToolsPanelComponent (isolated)', () => {
  let fixture: ComponentFixture<EnvSetupMcpToolsPanelComponent> | undefined;
  let component: EnvSetupMcpToolsPanelComponent;

  const getRoot = (): HTMLElement => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return fixture.nativeElement as HTMLElement;
  };

  const applyInputs = (overrides: Partial<PanelInputState> = {}): void => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    const merged: PanelInputState = {
      ...makeDefaultPanelInputs(),
      ...overrides,
    };
    fixture.componentRef.setInput('probingMcp', merged.probingMcp);
    fixture.componentRef.setInput('probeError', merged.probeError);
    fixture.componentRef.setInput('probeResults', merged.probeResults);
    fixture.componentRef.setInput('probeOkCount', merged.probeOkCount);
    fixture.componentRef.setInput('probeErrorCount', merged.probeErrorCount);
    fixture.componentRef.setInput('loadingMcpInfo', merged.loadingMcpInfo);
    fixture.componentRef.setInput('mcpTools', merged.mcpTools);
    fixture.componentRef.setInput(
      'selectedPlaygroundTool',
      merged.selectedPlaygroundTool,
    );
    fixture.componentRef.setInput(
      'selectedPlaygroundToolInfo',
      merged.selectedPlaygroundToolInfo,
    );
    fixture.componentRef.setInput(
      'playgroundArgsJson',
      merged.playgroundArgsJson,
    );
    fixture.componentRef.setInput(
      'runningPlaygroundTool',
      merged.runningPlaygroundTool,
    );
    fixture.componentRef.setInput('playgroundError', merged.playgroundError);
    fixture.componentRef.setInput('playgroundResult', merged.playgroundResult);
    fixture.detectChanges();
  };

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [EnvSetupMcpToolsPanelComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(EnvSetupMcpToolsPanelComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = undefined;
  });

  it('renders idle empty states and omits summary badges before probing or loading tools', () => {
    applyInputs();
    const root = getRoot();
    const text = root.textContent ?? '';

    expect(text).toContain('Live-MCP-Gesundheitscheck & Tool-Playground');
    expect(text).toContain('Noch kein Live-Check durchgeführt.');
    expect(text).toContain('Keine nativen Zenit-Ops-MCP-Tools geladen.');
    expect(root.querySelectorAll('z-badge')).toHaveLength(0);
    expect(root.querySelector('#es-playground-tool')).toBeNull();
    expect(root.querySelector('#es-playground-args')).toBeNull();

    const probeBtn = findButton(root, 'Konfigurierte MCP-Server live testen');
    expect(probeBtn.getAttribute('aria-busy')).toBeNull();
    expect(probeBtn.getAttribute('aria-disabled')).toBeNull();
  });

  it('emits runMcpProbe when idle and blocks clicks with loading indicators while probing', () => {
    const runProbeSpy = vi.fn<() => void>();
    const sub = component.runMcpProbe.subscribe(() => runProbeSpy());

    applyInputs({ probingMcp: false });
    findButton(getRoot(), 'Konfigurierte MCP-Server live testen').click();
    expect(runProbeSpy).toHaveBeenCalledTimes(1);

    applyInputs({ probingMcp: true, probeResults: [] });
    const loadingBtn = findButton(
      getRoot(),
      'Konfigurierte MCP-Server live testen',
    );
    expect(loadingBtn.getAttribute('aria-busy')).toBe('true');
    expect(loadingBtn.getAttribute('aria-disabled')).toBe('true');
    expect(getRoot().textContent).toContain(
      'Führe Live-JSON-RPC-Handshake gegen konfigurierte MCP-Server aus…',
    );

    loadingBtn.click();
    expect(runProbeSpy).toHaveBeenCalledTimes(1);
    sub.unsubscribe();
  });

  it('renders probe error alert and mixed OK/error probe cards with disclosures', () => {
    const okProbe = makeProbeResult();
    const errProbe = makeProbeResult({
      id: 'broken-mcp',
      name: 'broken-mcp',
      command: 'npx',
      args: ['-y', '@acme/broken'],
      ok: false,
      latencyMs: 55,
      serverName: undefined,
      serverVersion: undefined,
      protocolVersion: undefined,
      toolCount: 0,
      tools: [],
      error: 'Connection refused',
    });

    applyInputs({
      probingMcp: true,
      probeError: 'Prober nicht erreichbar',
      probeResults: [okProbe, errProbe],
      probeOkCount: 1,
      probeErrorCount: 1,
    });

    const root = getRoot();
    const text = root.textContent ?? '';
    expect(text).toContain('MCP-Probing fehlgeschlagen');
    expect(text).toContain('Prober nicht erreichbar');
    expect(text).toContain('1 OK');
    expect(text).toContain('1 Fehler');
    expect(text).not.toContain('Führe Live-JSON-RPC-Handshake');

    const cards = Array.from(root.querySelectorAll<HTMLElement>('.es-probe-card'));
    expect(cards).toHaveLength(2);
    expect(cards[0].classList.contains('es-probe-card--ok')).toBe(true);
    expect(cards[0].textContent).toContain('Zenit Ops MCP');
    expect(cards[0].textContent).toContain('zenit-ops');
    expect(cards[0].textContent).toContain('1.234\u00a0ms');
    expect(cards[0].textContent).toContain('MCP 2025-03-26');
    expect(cards[0].textContent).toContain('zenit-ops-server v1.4.2');
    expect(cards[0].textContent).toContain('2 Tools entdeckt');
    expect(cards[0].querySelector('.es-cmd-line')?.textContent?.trim()).toBe(
      'zenit-ops mcp',
    );
    const disclosure = cards[0].querySelector('z-disclosure');
    expect(disclosure).not.toBeNull();
    expect(disclosure?.textContent).toContain('Entdeckte Tools anzeigen');
    expect(disclosure?.textContent).toContain('2\u00a0Tools');
    expect(disclosure?.textContent).toContain('zenit_env_status');
    expect(disclosure?.textContent).toContain('zenit_graph_query');

    expect(cards[1].classList.contains('es-probe-card--err')).toBe(true);
    expect(cards[1].querySelector('.mono-sm.z-subtle')).toBeNull();
    expect(cards[1].querySelector('.es-cmd-line')?.textContent?.trim()).toBe(
      'npx -y @acme/broken',
    );
    expect(cards[1].textContent).toContain('Handshake-Fehler');
    expect(cards[1].textContent).toContain('Connection refused');
    expect(cards[1].querySelector('z-disclosure')).toBeNull();
  });

  it('shows playground controls while loading tools and emits load/reset/select/args/run events', async () => {
    const loadSpy = vi.fn<() => void>();
    const toolChangeSpy = vi.fn<(name: string) => void>();
    const argsChangeSpy = vi.fn<(raw: string) => void>();
    const runSpy = vi.fn<() => void>();
    const resetSpy = vi.fn<() => void>();

    const subs = [
      component.loadMcpTools.subscribe(() => loadSpy()),
      component.playgroundToolChange.subscribe((name: string) =>
        toolChangeSpy(name),
      ),
      component.playgroundArgsJsonChange.subscribe((raw: string) =>
        argsChangeSpy(raw),
      ),
      component.runPlaygroundTool.subscribe(() => runSpy()),
      component.resetPlaygroundArgs.subscribe(() => resetSpy()),
    ];

    applyInputs({ loadingMcpInfo: true, mcpTools: [], selectedPlaygroundTool: '' });
    const root = getRoot();
    const loadBtnLoading = findButton(root, 'Tool-Liste laden');
    expect(loadBtnLoading.getAttribute('aria-busy')).toBe('true');
    expect(loadBtnLoading.getAttribute('aria-disabled')).toBe('true');
    expect(root.querySelector('#es-playground-tool')).not.toBeNull();
    expect(findButton(root, 'Tool ausführen').disabled).toBe(true);
    expect(findButton(root, 'Standard-JSON einsetzen').disabled).toBe(true);

    const tools = makeTools();
    applyInputs({
      loadingMcpInfo: false,
      mcpTools: tools,
      selectedPlaygroundTool: tools[0].name,
      selectedPlaygroundToolInfo: tools[0],
      playgroundArgsJson: '{\n  "query": "server"\n}',
    });
    await flushMicrotasks();
    fixture?.detectChanges();

    findButton(root, 'Tool-Liste laden').click();
    expect(loadSpy).toHaveBeenCalledTimes(1);

    const select = getRequiredElement<HTMLSelectElement>(
      root,
      '#es-playground-tool',
    );
    expect(Array.from(select.options).map((o) => o.value)).toEqual([
      'zenit_graph_query',
      'zenit_browser_navigate',
      'zenit_custom_ping',
    ]);
    expect(root.textContent).toContain('Fragt den Code-Graph im Workspace ab.');
    expect(root.textContent).toContain('3 native Tools');
    expect(root.textContent).toContain('3 Tools bereit');

    select.value = 'zenit_browser_navigate';
    select.dispatchEvent(new Event('change'));
    expect(toolChangeSpy).toHaveBeenCalledWith('zenit_browser_navigate');

    const textarea = getRequiredElement<HTMLTextAreaElement>(
      root,
      '#es-playground-args',
    );
    textarea.value = '{"query":"runner"}';
    textarea.dispatchEvent(new Event('input'));
    expect(argsChangeSpy).toHaveBeenCalledWith('{"query":"runner"}');

    const runBtn = findButton(root, 'Tool ausführen');
    const resetBtn = findButton(root, 'Standard-JSON einsetzen');
    expect(runBtn.disabled).toBe(false);
    expect(resetBtn.disabled).toBe(false);
    runBtn.click();
    resetBtn.click();
    expect(runSpy).toHaveBeenCalledTimes(1);
    expect(resetSpy).toHaveBeenCalledTimes(1);

    applyInputs({
      mcpTools: tools,
      selectedPlaygroundTool: tools[0].name,
      selectedPlaygroundToolInfo: tools[0],
      playgroundArgsJson: '{}',
      runningPlaygroundTool: true,
    });
    const runningBtn = findButton(root, 'Tool ausführen');
    expect(runningBtn.getAttribute('aria-busy')).toBe('true');
    expect(runningBtn.getAttribute('aria-disabled')).toBe('true');
    runningBtn.click();
    expect(runSpy).toHaveBeenCalledTimes(1);

    for (const sub of subs) {
      sub.unsubscribe();
    }
  });

  it('renders playground error alerts, formatted JSON output, tool errors, and emits copyOutput', () => {
    const copySpy = vi.fn<(payload: { text: string; label: string }) => void>();
    const sub = component.copyOutput.subscribe(
      (payload: { text: string; label: string }) => copySpy(payload),
    );
    const tools = makeTools();

    const okResult: MCPToolCallResult = {
      tool: 'zenit_graph_query',
      ok: true,
      durationMs: 1205,
      output: { nodes: ['server', 'runner'] },
    };

    applyInputs({
      mcpTools: tools,
      selectedPlaygroundTool: tools[0].name,
      selectedPlaygroundToolInfo: tools[0],
      playgroundArgsJson: '{"query":"server"}',
      playgroundError: 'Ungültiges JSON in den Argumenten',
      playgroundResult: okResult,
    });

    const root = getRoot();
    expect(root.textContent).toContain('Tool-Aufruf fehlgeschlagen');
    expect(root.textContent).toContain('Ungültiges JSON in den Argumenten');
    expect(root.textContent).toContain('1.205\u00a0ms');
    expect(root.querySelector('.es-playground-out z-alert')).toBeNull();

    const expectedJson = '{\n  "nodes": [\n    "server",\n    "runner"\n  ]\n}';
    expect(getRequiredElement(root, 'pre.ops-code-box').textContent).toBe(
      expectedJson,
    );

    findButton(root, 'Ausgabe kopieren').click();
    expect(copySpy).toHaveBeenCalledWith({
      text: expectedJson,
      label: 'zenit_graph_query Ausgabe',
    });

    const errorResult: MCPToolCallResult = {
      tool: 'zenit_browser_navigate',
      ok: false,
      durationMs: 18,
      output: 'timeout while waiting for DOM',
      error: 'Navigation abgebrochen',
    };

    applyInputs({
      mcpTools: tools,
      selectedPlaygroundTool: tools[1].name,
      selectedPlaygroundToolInfo: tools[1],
      playgroundArgsJson: '{}',
      playgroundResult: errorResult,
    });

    expect(root.textContent).toContain('Fehlerantwort');
    expect(root.textContent).toContain('Navigation abgebrochen');
    expect(getRequiredElement(root, 'pre.ops-code-box').textContent).toBe(
      'timeout while waiting for DOM',
    );
    expect(
      getRequiredElement(root, '.es-playground-out z-badge').classList.contains(
        'z-badge--danger',
      ),
    ).toBe(true);

    sub.unsubscribe();
  });
});

describe('EnvSetupMcpToolsPanelComponent (integrated with EnvSetupComponent & HTTP)', () => {
  let fixture: ComponentFixture<EnvSetupComponent> | undefined;
  let component: EnvSetupComponent;
  let state: WorkstationStateService;
  let httpMock: HttpTestingController;
  let mockToast: MockToast;

  const getPanelRoot = (): HTMLElement => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return getRequiredElement<HTMLElement>(
      fixture.nativeElement as HTMLElement,
      'app-env-setup-mcp-tools-panel',
    );
  };

  const mountWithWorkspace = async (
    tools: MCPToolInfo[] = makeTools(),
  ): Promise<void> => {
    const ws = makeWorkspace();
    state.workspaces.set([ws]);
    state.selectedWorkspaceId.set(ws.id);

    fixture = TestBed.createComponent(EnvSetupComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();

    const analyzeReq = httpMock.expectOne('/api/workspaces/ws-1/envarch/analyze');
    expect(analyzeReq.request.method).toBe('POST');
    expect(analyzeReq.request.body).toEqual({});
    analyzeReq.flush(makeAnalyzeResult(ws.id));

    const infoReq = httpMock.expectOne('/api/mcp/info?workspaceId=ws-1');
    expect(infoReq.request.method).toBe('GET');
    infoReq.flush(makeMcpInfo(tools));

    await flushMicrotasks();
    fixture.detectChanges();
    await flushMicrotasks();
    fixture.detectChanges();
  };

  beforeEach(async () => {
    localStorage.clear();
    mockToast = {
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 2),
      warning: vi.fn<ZToast['warning']>(() => 3),
      error: vi.fn<ZToast['error']>(() => 4),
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
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = undefined;
    httpMock.verify();
    localStorage.clear();
  });

  it('runs probe action via HTTP with loading, error, partial warning, and success states', async () => {
    await mountWithWorkspace();
    const panel = getPanelRoot();
    const probeBtn = findButton(panel, 'Konfigurierte MCP-Server live testen');

    // Error response
    probeBtn.click();
    fixture?.detectChanges();
    expect(component.probingMcp()).toBe(true);
    expect(probeBtn.getAttribute('aria-busy')).toBe('true');
    expect(panel.textContent).toContain(
      'Führe Live-JSON-RPC-Handshake gegen konfigurierte MCP-Server aus…',
    );

    const errReq = httpMock.expectOne('/api/workspaces/ws-1/mcp/probe');
    expect(errReq.request.method).toBe('POST');
    expect(errReq.request.body).toEqual({});
    errReq.flush(
      { error: 'Probe timed out' },
      { status: 500, statusText: 'Server Error' },
    );

    await flushMicrotasks();
    fixture?.detectChanges();

    expect(component.probingMcp()).toBe(false);
    expect(component.probeError()).toBe('Probe timed out');
    expect(panel.textContent).toContain('MCP-Probing fehlgeschlagen');
    expect(panel.textContent).toContain('Probe timed out');
    expect(mockToast.error).toHaveBeenCalledWith('Probe timed out');

    // Mixed OK / error results
    probeBtn.click();
    fixture?.detectChanges();
    const partialReq = httpMock.expectOne('/api/workspaces/ws-1/mcp/probe');
    partialReq.flush({
      results: [
        makeProbeResult(),
        makeProbeResult({
          id: 'broken',
          name: 'Broken Server',
          ok: false,
          latencyMs: 90,
          toolCount: 0,
          tools: [],
          error: 'EOF during handshake',
        }),
      ],
    });

    await flushMicrotasks();
    fixture?.detectChanges();

    expect(component.probeError()).toBe('');
    expect(component.probeOkCount()).toBe(1);
    expect(component.probeErrorCount()).toBe(1);
    expect(panel.textContent).toContain('1 OK');
    expect(panel.textContent).toContain('1 Fehler');
    expect(panel.textContent).toContain('EOF during handshake');
    expect(mockToast.warning).toHaveBeenCalledWith(
      '1 von 2 MCP-Servern erreichbar.',
    );

    // All OK results
    probeBtn.click();
    fixture?.detectChanges();
    const okReq = httpMock.expectOne('/api/workspaces/ws-1/mcp/probe');
    okReq.flush({ results: [makeProbeResult()] });

    await flushMicrotasks();
    fixture?.detectChanges();

    expect(component.probeOkCount()).toBe(1);
    expect(component.probeErrorCount()).toBe(0);
    expect(mockToast.success).toHaveBeenCalledWith(
      'Alle 1 MCP-Server haben den Live-Handshake bestanden.',
    );
  });

  it('auto-populates default JSON args on tool load, selection change, and reset', async () => {
    await mountWithWorkspace();
    const panel = getPanelRoot();
    const select = getRequiredElement<HTMLSelectElement>(
      panel,
      '#es-playground-tool',
    );
    const textarea = getRequiredElement<HTMLTextAreaElement>(
      panel,
      '#es-playground-args',
    );

    expect(component.selectedPlaygroundTool()).toBe('zenit_graph_query');
    expect(component.playgroundArgsJson()).toBe(
      getDefaultToolArgs('zenit_graph_query'),
    );
    expect(textarea.value).toBe('{\n  "query": "server"\n}');

    // Selecting a known tool populates its default JSON and clears previous errors
    component.playgroundError.set('Alte Fehlermeldung');
    select.value = 'zenit_browser_navigate';
    select.dispatchEvent(new Event('change'));
    fixture?.detectChanges();
    await flushMicrotasks();
    fixture?.detectChanges();

    expect(component.selectedPlaygroundTool()).toBe('zenit_browser_navigate');
    expect(component.playgroundError()).toBe('');
    expect(textarea.value).toBe(getDefaultToolArgs('zenit_browser_navigate'));

    // Resetting restores defaults after invalid edits
    textarea.value = '{broken';
    textarea.dispatchEvent(new Event('input'));
    fixture?.detectChanges();
    findButton(panel, 'Tool ausführen').click();
    fixture?.detectChanges();
    expect(component.playgroundError()).toContain('Ungültiges JSON');

    findButton(panel, 'Standard-JSON einsetzen').click();
    fixture?.detectChanges();
    await flushMicrotasks();
    fixture?.detectChanges();

    expect(component.playgroundError()).toBe('');
    expect(textarea.value).toBe(getDefaultToolArgs('zenit_browser_navigate'));

    // Unknown tool defaults to empty JSON object
    select.value = 'zenit_custom_ping';
    select.dispatchEvent(new Event('change'));
    fixture?.detectChanges();
    await flushMicrotasks();
    fixture?.detectChanges();

    expect(component.playgroundArgsJson()).toBe('{}');
    expect(textarea.value).toBe('{}');
  });

  it('rejects malformed or non-object JSON args without issuing an HTTP call', async () => {
    await mountWithWorkspace();
    const panel = getPanelRoot();
    const textarea = getRequiredElement<HTMLTextAreaElement>(
      panel,
      '#es-playground-args',
    );
    const runBtn = findButton(panel, 'Tool ausführen');

    const invalidCases: Array<{ input: string; expectedSubstring: string }> = [
      { input: '{broken', expectedSubstring: 'Ungültiges JSON' },
      {
        input: '[1, 2, 3]',
        expectedSubstring: 'JSON-Argumente müssen ein JSON-Objekt sein',
      },
      {
        input: 'null',
        expectedSubstring: 'JSON-Argumente müssen ein JSON-Objekt sein',
      },
      {
        input: '"plain-string"',
        expectedSubstring: 'JSON-Argumente müssen ein JSON-Objekt sein',
      },
    ];

    for (const testCase of invalidCases) {
      textarea.value = testCase.input;
      textarea.dispatchEvent(new Event('input'));
      fixture?.detectChanges();
      runBtn.click();
      fixture?.detectChanges();

      expect(component.runningPlaygroundTool()).toBe(false);
      expect(component.playgroundError()).toContain(testCase.expectedSubstring);
      expect(panel.textContent).toContain('Tool-Aufruf fehlgeschlagen');
      expect(panel.textContent).toContain(testCase.expectedSubstring);
      httpMock.expectNone('/api/workspaces/ws-1/mcp/call');
    }
  });

  it('invokes MCP tools via HTTP and renders formatted output, tool errors, and HTTP errors', async () => {
    await mountWithWorkspace();
    const panel = getPanelRoot();
    const textarea = getRequiredElement<HTMLTextAreaElement>(
      panel,
      '#es-playground-args',
    );
    const runBtn = findButton(panel, 'Tool ausführen');

    // Valid object JSON -> formatted OK response
    textarea.value = '{"query":"runner","limit":5}';
    textarea.dispatchEvent(new Event('input'));
    fixture?.detectChanges();
    runBtn.click();
    fixture?.detectChanges();

    expect(component.runningPlaygroundTool()).toBe(true);
    expect(runBtn.getAttribute('aria-busy')).toBe('true');

    const okCallReq = httpMock.expectOne('/api/workspaces/ws-1/mcp/call');
    expect(okCallReq.request.method).toBe('POST');
    expect(okCallReq.request.body).toEqual({
      tool: 'zenit_graph_query',
      args: { query: 'runner', limit: 5 },
    });
    okCallReq.flush({
      tool: 'zenit_graph_query',
      ok: true,
      durationMs: 42,
      output: { matches: ['internal/runner'] },
    });

    await flushMicrotasks();
    fixture?.detectChanges();

    expect(component.runningPlaygroundTool()).toBe(false);
    expect(component.playgroundError()).toBe('');
    expect(panel.textContent).toContain('42\u00a0ms');
    expect(getRequiredElement(panel, 'pre.ops-code-box').textContent).toBe(
      '{\n  "matches": [\n    "internal/runner"\n  ]\n}',
    );
    expect(mockToast.success).toHaveBeenCalledWith(
      'zenit_graph_query in 42\u00a0ms ausgeführt.',
    );

    // Whitespace-only JSON sends {} and renders tool-level error response
    textarea.value = '   ';
    textarea.dispatchEvent(new Event('input'));
    fixture?.detectChanges();
    runBtn.click();
    fixture?.detectChanges();

    const toolErrReq = httpMock.expectOne('/api/workspaces/ws-1/mcp/call');
    expect(toolErrReq.request.body).toEqual({
      tool: 'zenit_graph_query',
      args: {},
    });
    toolErrReq.flush({
      tool: 'zenit_graph_query',
      ok: false,
      durationMs: 12,
      output: 'index missing',
      error: 'Graph wurde noch nicht erzeugt',
    });

    await flushMicrotasks();
    fixture?.detectChanges();

    expect(panel.textContent).toContain('Fehlerantwort');
    expect(panel.textContent).toContain('Graph wurde noch nicht erzeugt');
    expect(getRequiredElement(panel, 'pre.ops-code-box').textContent).toBe(
      'index missing',
    );
    expect(mockToast.warning).toHaveBeenCalledWith(
      'zenit_graph_query meldete einen Fehler.',
    );

    // HTTP-level failure renders playgroundError alert
    runBtn.click();
    fixture?.detectChanges();
    const httpErrReq = httpMock.expectOne('/api/workspaces/ws-1/mcp/call');
    httpErrReq.flush(
      { error: 'Bridge offline' },
      { status: 502, statusText: 'Bad Gateway' },
    );

    await flushMicrotasks();
    fixture?.detectChanges();

    expect(component.runningPlaygroundTool()).toBe(false);
    expect(component.playgroundError()).toBe('Bridge offline');
    expect(panel.textContent).toContain('Tool-Aufruf fehlgeschlagen');
    expect(panel.textContent).toContain('Bridge offline');
    expect(mockToast.error).toHaveBeenCalledWith('Bridge offline');
  });
});
