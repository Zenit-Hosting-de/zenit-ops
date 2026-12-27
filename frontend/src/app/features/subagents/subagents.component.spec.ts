import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { of, type Observable } from 'rxjs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZDialog, ZToast, type ZConfirmConfig, type ZToastOptions } from 'zenit-ui';
import type { LayerConfig, RuleFile, Workspace } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import {
  SUBAGENT_CATEGORY_META,
  type SubagentAgentFile,
  type SubagentCatalogResponse,
  type SubagentMergeResult,
  type SubagentRunRecord,
  type SubagentTemplate,
  type SubagentWorktreeDiff,
} from '../../core/subagents-api.service';
import { SubagentsComponent } from './subagents.component';

interface MockToast {
  show: ReturnType<typeof vi.fn<(text: string, optionen?: ZToastOptions) => number>>;
  info: ReturnType<typeof vi.fn<(text: string, optionen?: ZToastOptions) => number>>;
  success: ReturnType<typeof vi.fn<(text: string, optionen?: ZToastOptions) => number>>;
  warning: ReturnType<typeof vi.fn<(text: string, optionen?: ZToastOptions) => number>>;
  error: ReturnType<typeof vi.fn<(text: string, optionen?: ZToastOptions) => number>>;
}

interface MockDialog {
  confirm: ReturnType<typeof vi.fn<(config: ZConfirmConfig) => Observable<boolean>>>;
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'backend',
    name: 'Backend',
    role: 'API',
    path: '/repo/backend',
    triggers: ['api'],
    canRequest: [],
    requireApproval: false,
    maxHops: 2,
    ...overrides,
  };
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  return {
    id: 'ws-1',
    name: 'Zenit Ops',
    path: '/repo/zenit-ops',
    group: 'platform',
    defaultProvider: 'antigravity',
    createdAt: '2026-12-01T00:00:00.000Z',
    updatedAt: '2026-12-02T00:00:00.000Z',
    hasHarness: true,
    hasClaudeDir: false,
    layers: [makeLayer()],
    runtime: {
      workspaceId: 'ws-1',
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeTemplate(overrides: Partial<SubagentTemplate> = {}): SubagentTemplate {
  return {
    id: 'security-auditor',
    title: 'Sicherheits-Auditor',
    description: 'Prüft OWASP und AppSec',
    category: 'security',
    icon: 'shield',
    tags: ['security', 'owasp'],
    spec: {
      id: 'security-auditor',
      title: 'Sicherheits-Auditor',
      description: 'Prüft OWASP und AppSec',
      category: 'security',
      icon: 'shield',
      access: 'read-only',
      model: 'gemini-4-hydrogen',
      effort: 'high',
      allowedMcpTools: ['zenit_graph_query'],
      defaultPrompt: 'Audit starten',
    },
    ...overrides,
  };
}

function makeAgent(overrides: Partial<SubagentAgentFile> = {}): SubagentAgentFile {
  return {
    name: 'security-auditor.md',
    path: '.agent/agents/security-auditor.md',
    content: 'Security Auditor instructions',
    spec: {
      id: 'security-auditor',
      title: 'Custom Security Auditor',
      description: 'Workspace override',
      category: 'security',
      icon: 'shield',
      access: 'worktree-write',
      worktree: true,
      model: 'gemini-4-neon',
      effort: 'high',
      defaultPrompt: 'Custom prompt',
    },
    ...overrides,
  };
}

function makeRun(overrides: Partial<SubagentRunRecord> = {}): SubagentRunRecord {
  return {
    id: 'run-1',
    jobId: 'job-1',
    workspaceId: 'ws-1',
    spanId: 'span-1',
    subagentId: 'security-auditor',
    repoPath: '/repo/zenit-ops',
    workDir: '/repo/zenit-ops/.worktrees/run-1',
    provider: 'antigravity',
    prompt: 'Audit auth flow',
    status: 'COMPLETED',
    createdAt: '2026-12-27T10:00:00.000Z',
    runtimeSec: 12,
    ...overrides,
  };
}

function makeRule(overrides: Partial<RuleFile> = {}): RuleFile {
  return {
    name: '01-zenit-ui-tokens.md',
    path: '.agent/rules/01-zenit-ui-tokens.md',
    content: 'Use semantic tokens only.',
    protected: true,
    ...overrides,
  };
}

function makeCatalogResponse(
  overrides: Partial<SubagentCatalogResponse> = {},
): SubagentCatalogResponse {
  return {
    templates: [
      makeTemplate(),
      makeTemplate({
        id: 'api-architect',
        title: 'API Architect',
        description: 'Prüft API-Verträge',
        category: 'api',
        icon: 'api',
        tags: ['api', 'rest'],
        spec: {
          id: 'api-architect',
          title: 'API Architect',
          category: 'api',
          icon: 'api',
          access: 'read-only',
          model: 'gemini-4-hydrogen',
          effort: 'medium',
          allowedMcpTools: ['zenit_api_routes'],
          defaultPrompt: 'Contracts prüfen',
        },
      }),
    ],
    categories: ['security', { id: 'api', label: 'API Contracts Custom', icon: 'hub' }],
    ...overrides,
  };
}

function makeWorktreeDiff(overrides: Partial<SubagentWorktreeDiff> = {}): SubagentWorktreeDiff {
  return {
    runId: 'run-1',
    subagentId: 'security-auditor',
    workspaceId: 'ws-1',
    repoPath: '/repo/zenit-ops',
    workDir: '/repo/zenit-ops/.worktrees/run-1',
    branch: 'agent/run-1',
    baseBranch: 'main',
    commitCount: 1,
    changedFiles: [{ status: 'M', path: 'internal/server/routes.go' }],
    hasChanges: true,
    ...overrides,
  };
}

function makeMergeResult(overrides: Partial<SubagentMergeResult> = {}): SubagentMergeResult {
  return {
    runId: 'run-1',
    subagentId: 'security-auditor',
    repoPath: '/repo/zenit-ops',
    sourceBranch: 'agent/run-1',
    targetBranch: 'main',
    strategy: 'no-ff',
    merged: true,
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('SubagentsComponent', () => {
  let fixture: ComponentFixture<SubagentsComponent> | null;
  let component: SubagentsComponent;
  let httpMock: HttpTestingController;
  let state: WorkstationStateService;
  let router: Router;
  let toastMock: MockToast;
  let dialogMock: MockDialog;

  function getHost(): HTMLElement {
    if (!fixture) {
      throw new Error('Component fixture has not been created');
    }
    return fixture.nativeElement as HTMLElement;
  }

  function createComponent(): SubagentsComponent {
    fixture = TestBed.createComponent(SubagentsComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
    return component;
  }

  function flushCatalog(response: SubagentCatalogResponse = makeCatalogResponse()): void {
    const req = httpMock.expectOne('/api/subagents/catalog');
    expect(req.request.method).toBe('GET');
    req.flush(response);
  }

  function flushWorkspaceData(
    workspaceId: string,
    payload: {
      agents?: SubagentAgentFile[];
      runs?: SubagentRunRecord[];
      rules?: RuleFile[];
    } = {},
  ): void {
    const agentsReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/agents`);
    expect(agentsReq.request.method).toBe('GET');
    agentsReq.flush({ agents: payload.agents ?? [] });

    const runsReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/subagents/runs`);
    expect(runsReq.request.method).toBe('GET');
    runsReq.flush({ runs: payload.runs ?? [] });

    const rulesReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/rules`);
    expect(rulesReq.request.method).toBe('GET');
    rulesReq.flush({ rules: payload.rules ?? [] });
  }

  function selectDefaultWorkspace(): void {
    state.workspaces.set([makeWorkspace()]);
    state.selectedWorkspaceId.set('ws-1');
  }

  beforeEach(async () => {
    fixture = null;
    localStorage.clear();
    toastMock = {
      show: vi.fn<(text: string, optionen?: ZToastOptions) => number>(() => 1),
      info: vi.fn<(text: string, optionen?: ZToastOptions) => number>(() => 1),
      success: vi.fn<(text: string, optionen?: ZToastOptions) => number>(() => 1),
      warning: vi.fn<(text: string, optionen?: ZToastOptions) => number>(() => 1),
      error: vi.fn<(text: string, optionen?: ZToastOptions) => number>(() => 1),
    };
    dialogMock = {
      confirm: vi.fn<(config: ZConfirmConfig) => Observable<boolean>>(() => of(false)),
    };

    await TestBed.configureTestingModule({
      imports: [SubagentsComponent],
      providers: [
        provideRouter([]),
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ZToast, useValue: toastMock },
        { provide: ZDialog, useValue: dialogMock },
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    state = TestBed.inject(WorkstationStateService);
    router = TestBed.inject(Router);
    vi.spyOn(router, 'navigate').mockResolvedValue(true);
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = null;
    httpMock.verify();
    localStorage.clear();
  });

  describe('creation and empty state', () => {
    it('creates in catalog tab, loads catalog, and renders empty state without workspace', async () => {
      createComponent();
      expect(component).toBeTruthy();
      expect(component.activeTab()).toBe('catalog');
      expect(component.loadingCatalog()).toBe(true);

      flushCatalog();
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loadingCatalog()).toBe(false);
      expect(component.catalogTemplates()).toHaveLength(2);
      expect(component.workspaceAgents()).toEqual([]);
      expect(component.runs()).toEqual([]);
      expect(component.availableRuleFiles()).toEqual([]);

      const emptyState = getHost().querySelector('z-empty-state');
      expect(emptyState).not.toBeNull();
      expect(emptyState?.textContent).toContain('Kein Workspace ausgewählt');
      expect(getHost().querySelector('.sa-toolbar')).toBeNull();
      expect(getHost().querySelector('app-subagents-catalog-tab')).toBeNull();
      expect(getHost().querySelector('app-subagents-editor-tab')).toBeNull();
      expect(getHost().querySelector('app-subagents-swarm-tab')).toBeNull();
    });

    it('reports catalog load failures via toast and resets loadingCatalog', async () => {
      createComponent();

      const req = httpMock.expectOne('/api/subagents/catalog');
      req.flush({ error: 'catalog offline' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loadingCatalog()).toBe(false);
      expect(component.catalogTemplates()).toEqual([]);
      expect(toastMock.error).toHaveBeenCalledTimes(1);
    });

    it('allows switching to swarm tab without workspace without triggering runs refresh', async () => {
      createComponent();
      flushCatalog();
      await flushMicrotasks();

      component.setActiveTab('swarm');
      expect(component.activeTab()).toBe('swarm');
      httpMock.expectNone('/api/workspaces/ws-1/subagents/runs');
    });
  });

  describe('workspace-loaded state', () => {
    it('loads agents, runs, and rules for the selected workspace and selects the first agent', async () => {
      selectDefaultWorkspace();
      createComponent();

      const agent = makeAgent();
      const run = makeRun({ status: 'RUNNING', usingWorktree: true, worktreeCleaned: false });
      const rule = makeRule();

      flushCatalog();
      flushWorkspaceData('ws-1', { agents: [agent], runs: [run], rules: [rule] });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loadingWorkspace()).toBe(false);
      expect(component.workspaceAgents()).toEqual([agent]);
      expect(component.runs()).toEqual([run]);
      expect(component.availableRuleFiles()).toEqual([rule]);
      expect(component.isNewDraft()).toBe(false);
      expect(component.selectedEditorAgentId()).toBe('security-auditor');
      expect(component.editorDraft().id).toBe('security-auditor');

      expect(getHost().querySelector('z-empty-state')).toBeNull();
      expect(getHost().querySelector('z-metrics')).not.toBeNull();
      expect(getHost().querySelector('z-segment')).not.toBeNull();
      expect(getHost().querySelector('app-subagents-catalog-tab')).not.toBeNull();
      expect(getHost().querySelector('select[aria-label="Ziel-Ebene wählen"]')).not.toBeNull();
    });

    it('clears workspace-scoped state when the workspace selection becomes empty', async () => {
      selectDefaultWorkspace();
      createComponent();
      flushCatalog();
      flushWorkspaceData('ws-1', {
        agents: [makeAgent()],
        runs: [makeRun()],
        rules: [makeRule()],
      });
      await flushMicrotasks();
      fixture?.detectChanges();

      component.selectedLayerId.set('backend');
      component.activeDiff.set(makeWorktreeDiff());
      component.mergeResults.set({ 'run-1': makeMergeResult() });

      state.workspaces.set([]);
      state.selectedWorkspaceId.set('');
      fixture?.detectChanges();

      expect(component.workspaceAgents()).toEqual([]);
      expect(component.runs()).toEqual([]);
      expect(component.availableRuleFiles()).toEqual([]);
      expect(component.selectedLayerId()).toBe('');
      expect(component.activeDiff()).toBeNull();
      expect(component.mergeResults()).toEqual({});
      expect(getHost().querySelector('z-empty-state')).not.toBeNull();
    });
  });

  describe('tab switching', () => {
    it('switches tabs via setActiveTab, syncs query params, refreshes runs on swarm, and ignores invalid tabs', async () => {
      selectDefaultWorkspace();
      createComponent();
      flushCatalog();
      flushWorkspaceData('ws-1', { agents: [makeAgent()], runs: [makeRun()] });
      await flushMicrotasks();
      fixture?.detectChanges();

      const navigateSpy = vi.spyOn(router, 'navigate').mockResolvedValue(true);
      navigateSpy.mockClear();

      component.setActiveTab('invalid-tab');
      expect(component.activeTab()).toBe('catalog');
      expect(navigateSpy).not.toHaveBeenCalled();

      component.setActiveTab('editor');
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('editor');
      expect(navigateSpy).toHaveBeenCalledWith([], {
        relativeTo: expect.anything(),
        queryParams: { tab: 'editor' },
        queryParamsHandling: 'merge',
        replaceUrl: true,
      });
      expect(getHost().querySelector('app-subagents-catalog-tab')).toBeNull();
      expect(getHost().querySelector('app-subagents-editor-tab')).not.toBeNull();
      expect(getHost().querySelector('app-subagents-swarm-tab')).toBeNull();

      component.setActiveTab('swarm');
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('swarm');
      expect(getHost().querySelector('app-subagents-editor-tab')).toBeNull();
      expect(getHost().querySelector('app-subagents-swarm-tab')).not.toBeNull();

      const refreshReq = httpMock.expectOne('/api/workspaces/ws-1/subagents/runs');
      expect(refreshReq.request.method).toBe('GET');
      refreshReq.flush({ runs: [makeRun({ id: 'run-refreshed', status: 'COMPLETED' })] });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.runs().map((r) => r.id)).toEqual(['run-refreshed']);
    });

    it('switches tabs when clicking z-segment buttons and updates aria-pressed', async () => {
      selectDefaultWorkspace();
      createComponent();
      flushCatalog();
      flushWorkspaceData('ws-1');
      await flushMicrotasks();
      fixture?.detectChanges();

      const buttons = (): HTMLButtonElement[] =>
        Array.from(getHost().querySelectorAll<HTMLButtonElement>('.z-segment button'));

      expect(buttons()).toHaveLength(3);
      expect(buttons()[0].getAttribute('aria-pressed')).toBe('true');
      expect(buttons()[1].getAttribute('aria-pressed')).toBe('false');
      expect(buttons()[2].getAttribute('aria-pressed')).toBe('false');

      buttons()[1].click();
      fixture?.detectChanges();

      expect(component.activeTab()).toBe('editor');
      expect(buttons()[1].getAttribute('aria-pressed')).toBe('true');
      expect(getHost().querySelector('app-subagents-editor-tab')).not.toBeNull();

      buttons()[2].click();
      fixture?.detectChanges();

      const runsReq = httpMock.expectOne('/api/workspaces/ws-1/subagents/runs');
      expect(runsReq.request.method).toBe('GET');
      runsReq.flush({ runs: [] });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.activeTab()).toBe('swarm');
      expect(buttons()[2].getAttribute('aria-pressed')).toBe('true');
      expect(getHost().querySelector('app-subagents-swarm-tab')).not.toBeNull();
    });
  });

  describe('computed signals', () => {
    it('resolves catalogCategories from fallback metadata or raw catalog categories', async () => {
      createComponent();
      flushCatalog({ templates: [], categories: [] });
      await flushMicrotasks();

      expect(component.catalogCategories()).toEqual([...SUBAGENT_CATEGORY_META]);

      component.rawCatalogCategories.set([
        'security',
        { id: 'api', label: 'Custom API', icon: 'hub' },
      ]);
      expect(component.catalogCategories()).toEqual([
        SUBAGENT_CATEGORY_META[0],
        { id: 'api', label: 'Custom API', icon: 'hub', description: 'Frontend↔Backend Drift, DTOs & REST-Semantik' },
      ]);
    });

    it('builds installedIdSet and swarmCandidates prioritizing workspace agents', async () => {
      createComponent();
      flushCatalog();
      await flushMicrotasks();

      component.workspaceAgents.set([
        makeAgent(),
        makeAgent({
          name: 'Custom-Helper.MD',
          spec: undefined,
        }),
      ]);

      expect(component.installedIdSet()).toEqual(new Set(['security-auditor', 'custom-helper']));

      const candidates = component.swarmCandidates();
      expect(candidates.map((c) => c.id)).toEqual([
        'security-auditor',
        'Custom-Helper',
        'api-architect',
      ]);
      expect(candidates[0].installed).toBe(true);
      expect(candidates[0].title).toBe('Custom Security Auditor');
      expect(candidates[0].worktree).toBe(true);
      expect(candidates[1].installed).toBe(true);
      expect(candidates[2].installed).toBe(false);
    });

    it('computes activeRunsCount, hasActiveRuns, worktreeRunsCount, and tabOptions dynamically', async () => {
      createComponent();
      flushCatalog({ templates: [], categories: [] });
      await flushMicrotasks();

      expect(component.activeRunsCount()).toBe(0);
      expect(component.hasActiveRuns()).toBe(false);
      expect(component.worktreeRunsCount()).toBe(0);
      expect(component.tabOptions()).toEqual([
        { value: 'catalog', label: 'Spezialisten-Katalog (12)' },
        { value: 'editor', label: 'Konfigurator (0)' },
        { value: 'swarm', label: 'Parallel-Swarm & Läufe' },
      ]);

      component.catalogTemplates.set(makeCatalogResponse().templates);
      component.workspaceAgents.set([makeAgent()]);
      component.runs.set([
        makeRun({ id: 'r-queued', status: 'QUEUED', usingWorktree: true, worktreeCleaned: false }),
        makeRun({ id: 'r-running', status: 'RUNNING', usingWorktree: true, worktreeCleaned: true }),
        makeRun({ id: 'r-done', status: 'COMPLETED', usingWorktree: true, worktreeCleaned: false }),
        makeRun({ id: 'r-failed', status: 'FAILED' }),
        makeRun({ id: 'r-canceled', status: 'CANCELED' }),
      ]);
      fixture?.detectChanges();

      expect(component.activeRunsCount()).toBe(2);
      expect(component.hasActiveRuns()).toBe(true);
      expect(component.worktreeRunsCount()).toBe(2);
      expect(component.tabOptions()).toEqual([
        { value: 'catalog', label: 'Spezialisten-Katalog (2)' },
        { value: 'editor', label: 'Konfigurator (1)' },
        { value: 'swarm', label: 'Parallel-Swarm & Läufe (2 aktiv)' },
      ]);
    });
  });
});
