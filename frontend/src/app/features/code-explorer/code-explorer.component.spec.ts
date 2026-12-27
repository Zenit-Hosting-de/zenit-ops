import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import type { WritableSignal } from '@angular/core';
import { signal } from '@angular/core';
import type { ComponentFixture } from '@angular/core/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type {
  CodeSearchMatch,
  CodeTodoItem,
  LayerConfig,
  PipelineRun,
  Workspace,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import type { ExtendedCodeFilePreview } from './code-explorer-ui.util';
import { CodeExplorerComponent } from './code-explorer.component';

interface MockWorkstationStateService {
  readonly selectedWorkspace: WritableSignal<Workspace | null>;
  readonly activeProvider: WritableSignal<string>;
  readonly refreshWorkspaces: ReturnType<typeof vi.fn<() => Promise<void>>>;
  readonly upsertPipelineRun: ReturnType<typeof vi.fn<(run: PipelineRun) => void>>;
}

interface MockToast {
  readonly success: ReturnType<typeof vi.fn<(text: string) => number>>;
  readonly error: ReturnType<typeof vi.fn<(text: string) => number>>;
}

const SAMPLE_LAYERS: readonly LayerConfig[] = [
  {
    id: 'frontend-app',
    name: 'Frontend',
    role: 'frontend',
    path: '/repo/frontend',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 2,
  },
  {
    id: 'backend-api',
    name: 'Backend API',
    role: 'backend',
    path: '/repo/backend',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 2,
  },
];

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: `/srv/${id}`,
    group: 'core',
    defaultProvider: 'codex',
    createdAt: '2026-12-27T10:00:00.000Z',
    hasHarness: true,
    hasClaudeDir: false,
    layers: [...SAMPLE_LAYERS],
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

const SAMPLE_TODOS: readonly CodeTodoItem[] = [
  {
    layerId: 'backend-api',
    layerName: 'Backend API',
    file: 'server.go',
    line: 42,
    kind: 'BUG',
    text: 'Fix nil dereference',
  },
  {
    layerId: 'backend-api',
    layerName: 'Backend API',
    file: 'handler.go',
    line: 17,
    kind: 'FIXME',
    text: 'Tighten timeout',
  },
  {
    layerId: 'frontend-app',
    layerName: 'Frontend',
    file: 'app.ts',
    line: 88,
    kind: 'HACK',
    text: 'Temporary fallback',
  },
  {
    layerId: 'frontend-app',
    layerName: 'Frontend',
    file: 'view.ts',
    line: 12,
    kind: 'TODO',
    text: 'Extract helper',
  },
];

const SAMPLE_MATCHES: readonly CodeSearchMatch[] = [
  {
    layerId: 'backend-api',
    layerName: 'Backend API',
    repoPath: '/repo/backend',
    file: 'runner.go',
    line: 101,
    text: 'func runJob(ctx context.Context) error {',
  },
];

async function flushMicrotasks(): Promise<void> {
  await Promise.resolve();
  await Promise.resolve();
}

describe('CodeExplorerComponent', () => {
  let fixture: ComponentFixture<CodeExplorerComponent>;
  let component: CodeExplorerComponent;
  let httpMock: HttpTestingController;
  let stateMock: MockWorkstationStateService;
  let toastMock: MockToast;

  function host(): HTMLElement {
    return fixture.nativeElement as HTMLElement;
  }

  function queryTabButtons(): HTMLButtonElement[] {
    return Array.from(host().querySelectorAll<HTMLButtonElement>('button[role="tab"]'));
  }

  function queryTabByLabel(label: string): HTMLButtonElement {
    const tab = queryTabButtons().find((btn) => btn.textContent?.trim() === label);
    if (!tab) {
      throw new Error(`Expected tab button "${label}" to exist`);
    }
    return tab;
  }

  beforeEach(async () => {
    stateMock = {
      selectedWorkspace: signal<Workspace | null>(null),
      activeProvider: signal<string>('claude-code'),
      refreshWorkspaces: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
      upsertPipelineRun: vi.fn<(run: PipelineRun) => void>(),
    };
    toastMock = {
      success: vi.fn<(text: string) => number>().mockReturnValue(1),
      error: vi.fn<(text: string) => number>().mockReturnValue(2),
    };

    await TestBed.configureTestingModule({
      imports: [CodeExplorerComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: WorkstationStateService, useValue: stateMock },
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(CodeExplorerComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  });

  afterEach(() => {
    httpMock.verify();
    vi.restoreAllMocks();
    fixture.destroy();
  });

  describe('creation and empty state', () => {
    it('creates with default search tab and renders empty state without workspace', () => {
      expect(component).toBeTruthy();
      expect(component.activeTab).toBe('search');
      expect(component.layers()).toEqual([]);
      expect(component.headerSubtitle()).toBe(
        'Cross-Repo Code-Suche, TODO / FIXME Radar & 1-Klick Entwickler-Prompts',
      );
      expect(component.currentTargetLabel()).toBe('—');
      expect(component.powerPrompts.length).toBeGreaterThanOrEqual(6);

      expect(host().querySelector('z-empty-state')).not.toBeNull();
      expect(host().textContent).toContain('Kein Projekt ausgewählt');
      expect(host().querySelector('a[href="/setup"]')).not.toBeNull();
      expect(host().querySelector('z-tab-group')).toBeNull();
      expect(host().querySelector('a[href="/mission-control"]')).toBeNull();
      expect(host().querySelector('a[href="/pipelines"]')).toBeNull();
    });

    it('skips search and todo scan HTTP calls when no workspace is selected', async () => {
      await component.runSearch();
      await component.scanTodos();

      httpMock.expectNone((req) => req.url.includes('/code/'));
      expect(toastMock.error).not.toHaveBeenCalled();
    });
  });

  describe('workspace-loaded state and workspace transitions', () => {
    it('renders tab group, header links, and resolves pipeline defaults for layered workspace', () => {
      stateMock.selectedWorkspace.set(makeWorkspace());
      fixture.detectChanges();

      expect(host().querySelector('z-empty-state')).toBeNull();
      expect(host().querySelector('z-tab-group')).not.toBeNull();
      expect(host().querySelector('a[href="/mission-control"]')).not.toBeNull();
      expect(host().querySelector('a[href="/pipelines"]')).not.toBeNull();

      expect(queryTabButtons().map((btn) => btn.textContent?.trim())).toEqual([
        'Cross-Repo Code-Suche',
        'TODO / FIXME Radar',
        'Entwickler Prompt-Bibliothek',
      ]);

      expect(component.layers()).toEqual(SAMPLE_LAYERS);
      expect(component.headerSubtitle()).toBe(
        'Cross-Repo Code-Suche, TODO-Radar & Dev-Snippets für Zenit Ops (2 Repos)',
      );
      expect(component.promptTarget()).toBe('__pipeline__');
      expect(component.pipelineStartLayer()).toBe('backend-api');
      expect(component.currentTargetLabel()).toBe('Pipeline (Start: Backend API)');
    });

    it('resets state and falls back to workspace target when switching to a workspace without layers', () => {
      stateMock.selectedWorkspace.set(makeWorkspace({ id: 'ws-layered', name: 'Layered' }));
      fixture.detectChanges();

      component.selectedLayer.set('backend-api');
      component.selectedTodoLayer.set('frontend-app');
      component.searchPathGlob.set('*.go');
      component.searchRegex.set(true);
      component.searchCaseSensitive.set(true);
      component.matches.set([...SAMPLE_MATCHES]);
      component.searchPerformed.set(true);
      component.searchError.set('alt');
      component.previewHighlightLine.set(10);
      component.todos.set([...SAMPLE_TODOS]);
      component.todosScanned.set(true);
      component.todoError.set('todo-err');
      component.createdTaskKeys.set({ 'backend-api:server.go:42:BUG': true });

      stateMock.selectedWorkspace.set(
        makeWorkspace({ id: 'ws-solo', name: 'Solo Repo', layers: [] }),
      );
      fixture.detectChanges();

      expect(component.selectedLayer()).toBe('');
      expect(component.selectedTodoLayer()).toBe('');
      expect(component.searchPathGlob()).toBe('');
      expect(component.searchRegex()).toBe(false);
      expect(component.searchCaseSensitive()).toBe(false);
      expect(component.matches()).toEqual([]);
      expect(component.searchPerformed()).toBe(false);
      expect(component.searchError()).toBe('');
      expect(component.preview()).toBeNull();
      expect(component.previewHighlightLine()).toBeNull();
      expect(component.todos()).toEqual([]);
      expect(component.todosScanned()).toBe(false);
      expect(component.todoError()).toBe('');
      expect(component.createdTaskKeys()).toEqual({});

      expect(component.layers()).toEqual([]);
      expect(component.promptTarget()).toBe('__workspace__');
      expect(component.pipelineStartLayer()).toBe('');
      expect(component.headerSubtitle()).toBe(
        'Cross-Repo Code-Suche, TODO-Radar & Dev-Snippets für Solo Repo',
      );
      expect(component.currentTargetLabel()).toBe('Master-Orchestrator (Solo Repo)');
    });

    it('rescans todos automatically when switching workspaces while todos tab is active', async () => {
      stateMock.selectedWorkspace.set(makeWorkspace({ id: 'ws-1' }));
      fixture.detectChanges();

      queryTabByLabel('TODO / FIXME Radar').click();
      fixture.detectChanges();

      const firstReq = httpMock.expectOne('/api/workspaces/ws-1/code/todos');
      firstReq.flush({ todos: SAMPLE_TODOS });
      await flushMicrotasks();
      fixture.detectChanges();

      stateMock.selectedWorkspace.set(makeWorkspace({ id: 'ws-2', name: 'Second' }));
      fixture.detectChanges();

      const secondReq = httpMock.expectOne('/api/workspaces/ws-2/code/todos');
      expect(secondReq.request.method).toBe('GET');
      secondReq.flush({ todos: [] });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.todos()).toEqual([]);
      expect(component.todosScanned()).toBe(true);
      expect(component.scanningTodos()).toBe(false);
    });
  });

  describe('tab switching', () => {
    beforeEach(() => {
      stateMock.selectedWorkspace.set(makeWorkspace());
      fixture.detectChanges();
    });

    it('switches across search, todos, and prompts tabs and scans todos once on first visit', async () => {
      const searchTab = queryTabByLabel('Cross-Repo Code-Suche');
      const todosTab = queryTabByLabel('TODO / FIXME Radar');
      const promptsTab = queryTabByLabel('Entwickler Prompt-Bibliothek');

      expect(component.activeTab).toBe('search');
      expect(searchTab.getAttribute('aria-selected')).toBe('true');
      expect(host().querySelector('app-code-explorer-search-tab')).not.toBeNull();
      expect(host().querySelector('app-code-explorer-todos-tab')).toBeNull();
      expect(host().querySelector('app-code-explorer-prompts-tab')).toBeNull();

      todosTab.click();
      fixture.detectChanges();

      expect(component.activeTab).toBe('todos');
      expect(todosTab.getAttribute('aria-selected')).toBe('true');
      expect(host().querySelector('app-code-explorer-todos-tab')).not.toBeNull();
      expect(host().querySelector('app-code-explorer-search-tab')).toBeNull();

      const todoReq = httpMock.expectOne('/api/workspaces/ws-1/code/todos');
      expect(todoReq.request.method).toBe('GET');
      todoReq.flush({ todos: SAMPLE_TODOS });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.todosScanned()).toBe(true);
      expect(component.todos()).toEqual(SAMPLE_TODOS);
      expect(component.scanningTodos()).toBe(false);

      promptsTab.click();
      fixture.detectChanges();

      expect(component.activeTab).toBe('prompts');
      expect(promptsTab.getAttribute('aria-selected')).toBe('true');
      expect(host().querySelector('app-code-explorer-prompts-tab')).not.toBeNull();
      expect(host().querySelector('app-code-explorer-todos-tab')).toBeNull();

      todosTab.click();
      fixture.detectChanges();

      expect(component.activeTab).toBe('todos');
      httpMock.expectNone('/api/workspaces/ws-1/code/todos');

      searchTab.click();
      fixture.detectChanges();

      expect(component.activeTab).toBe('search');
      expect(searchTab.getAttribute('aria-selected')).toBe('true');
      expect(host().querySelector('app-code-explorer-search-tab')).not.toBeNull();
    });

    it('does not trigger a duplicate todo scan while a scan is already in progress', async () => {
      component.onTabChange('todos');
      const req = httpMock.expectOne('/api/workspaces/ws-1/code/todos');
      expect(component.scanningTodos()).toBe(true);

      component.onTabChange('todos');
      httpMock.expectNone('/api/workspaces/ws-1/code/todos');

      req.flush({ todos: [] });
      await flushMicrotasks();
      expect(component.scanningTodos()).toBe(false);
    });
  });

  describe('computed signals', () => {
    beforeEach(() => {
      stateMock.selectedWorkspace.set(makeWorkspace());
      fixture.detectChanges();
    });

    it('computes todoCounts and filteredTodos across all marker kinds', () => {
      component.todos.set([...SAMPLE_TODOS]);

      expect(component.todoCounts()).toEqual({ BUG: 1, FIXME: 1, HACK: 1, TODO: 1 });
      expect(component.filteredTodos()).toHaveLength(4);

      component.todoKindFilter.set('BUG');
      expect(component.filteredTodos().map((item) => item.file)).toEqual(['server.go']);

      component.todoKindFilter.set('FIXME');
      expect(component.filteredTodos().map((item) => item.file)).toEqual(['handler.go']);

      component.todoKindFilter.set('HACK');
      expect(component.filteredTodos().map((item) => item.file)).toEqual(['app.ts']);

      component.todoKindFilter.set('TODO');
      expect(component.filteredTodos().map((item) => item.file)).toEqual(['view.ts']);

      component.todoKindFilter.set('ALL');
      expect(component.filteredTodos()).toHaveLength(4);
    });

    it('computes previewRangeLabel and formattedPreviewContent reactively', () => {
      expect(component.previewRangeLabel()).toBe('');
      expect(component.formattedPreviewContent()).toBe('');

      const emptyPreview: ExtendedCodeFilePreview = {
        layerId: 'backend-api',
        file: 'empty.go',
        content: '',
        lines: 0,
        truncated: false,
      };
      component.preview.set(emptyPreview);
      expect(component.previewRangeLabel()).toBe('0 Zeilen');
      expect(component.formattedPreviewContent()).toBe('');

      const preview: ExtendedCodeFilePreview = {
        layerId: 'backend-api',
        file: 'server.go',
        content: 'package main\nfunc main() {}\n// done',
        lines: 3,
        startLine: 99,
        totalLines: 150,
        truncated: true,
      };
      component.preview.set(preview);
      component.previewHighlightLine.set(100);

      expect(component.previewRangeLabel()).toBe('Zeilen 99–101 von 150');
      expect(component.formattedPreviewContent()).toBe(
        '   99 | package main\n> 100 | func main() {}\n  101 | // done',
      );
    });

    it('computes currentTargetLabel for pipeline, workspace, layer, and fallback targets', () => {
      component.promptTarget.set('__pipeline__');
      component.pipelineStartLayer.set('backend-api');
      expect(component.currentTargetLabel()).toBe('Pipeline (Start: Backend API)');

      component.pipelineStartLayer.set('unknown-layer');
      expect(component.currentTargetLabel()).toBe('Multi-Repo Pipeline');

      component.promptTarget.set('__workspace__');
      expect(component.currentTargetLabel()).toBe('Master-Orchestrator (Zenit Ops)');

      component.promptTarget.set('frontend-app');
      expect(component.currentTargetLabel()).toBe('Repo-Layer: Frontend');

      component.promptTarget.set('custom-target');
      expect(component.currentTargetLabel()).toBe('custom-target');
    });
  });

  describe('search requests and error handling', () => {
    beforeEach(() => {
      stateMock.selectedWorkspace.set(makeWorkspace());
      fixture.detectChanges();
    });

    it('rejects whitespace-only queries without sending an HTTP request', async () => {
      component.searchQuery.set('   ');
      await component.runSearch();

      expect(toastMock.error).toHaveBeenCalledWith('Bitte einen Suchbegriff eingeben.');
      httpMock.expectNone((req) => req.url.includes('/code/search'));
    });

    it('sends search query parameters and updates match state on success', async () => {
      component.searchQuery.set(' runJob ');
      component.selectedLayer.set('backend-api');
      component.searchPathGlob.set(' *.go ');
      component.searchRegex.set(true);
      component.searchCaseSensitive.set(true);

      const promise = component.runSearch();
      expect(component.searching()).toBe(true);

      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/code/search?q=runJob&limit=100&layer=backend-api&regex=true&caseSensitive=true&pathGlob=*.go',
      );
      expect(req.request.method).toBe('GET');
      req.flush({ matches: SAMPLE_MATCHES });

      await promise;
      expect(component.searching()).toBe(false);
      expect(component.searchPerformed()).toBe(true);
      expect(component.matches()).toEqual(SAMPLE_MATCHES);
      expect(component.lastSearchQuery()).toBe('runJob');
      expect(component.lastSearchPathGlob()).toBe('*.go');
      expect(component.lastSearchRegex()).toBe(true);
      expect(component.lastSearchCaseSensitive()).toBe(true);
      expect(component.searchError()).toBe('');

      component.clearSearch();
      expect(component.searchQuery()).toBe('');
      expect(component.selectedLayer()).toBe('');
      expect(component.searchPathGlob()).toBe('');
      expect(component.searchRegex()).toBe(false);
      expect(component.searchCaseSensitive()).toBe(false);
      expect(component.matches()).toEqual([]);
      expect(component.searchPerformed()).toBe(false);
      expect(component.preview()).toBeNull();
    });

    it('captures backend error details and shows toast when search fails', async () => {
      component.searchQuery.set('broken[');
      const promise = component.runSearch();

      const req = httpMock.expectOne('/api/workspaces/ws-1/code/search?q=broken%5B&limit=100');
      req.flush(
        { error: 'Ungültiger regulärer Ausdruck' },
        { status: 400, statusText: 'Bad Request' },
      );

      await promise;
      expect(component.searching()).toBe(false);
      expect(component.searchError()).toBe('Ungültiger regulärer Ausdruck');
      expect(toastMock.error).toHaveBeenCalledWith('Code-Suche fehlgeschlagen.');
    });
  });
});
