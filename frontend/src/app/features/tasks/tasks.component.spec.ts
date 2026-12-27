import type { CdkDragDrop } from '@angular/cdk/drag-drop';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { of } from 'rxjs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZDialog, ZToast } from 'zenit-ui';
import type {
  AutopilotConfig,
  AutopilotSnapshot,
  Goal,
} from '../../core/autopilot.models';
import type {
  BusEvent,
  Job,
  LayerConfig,
  PipelineRun,
  TaskAssistDraft,
  TaskStatus,
  Workspace,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import type { ExtendedProjectTask, TaskUpdatePayload } from './tasks-ui.util';
import { TasksComponent } from './tasks.component';

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'layer-api',
    name: 'Backend API',
    role: 'backend',
    path: 'api',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 1,
    ...overrides,
  };
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Platform Workspace',
    path: '/repos/platform',
    group: 'platform',
    defaultProvider: 'claude',
    createdAt: '2026-01-01T00:00:00Z',
    hasHarness: true,
    hasClaudeDir: false,
    layers: [makeLayer()],
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeAutopilotConfig(overrides: Partial<AutopilotConfig> = {}): AutopilotConfig {
  return {
    enabled: false,
    maxConcurrentPipelines: 2,
    autoCreatePRs: true,
    autoPRDraft: false,
    useWorktrees: true,
    enableVerifier: true,
    maxVerifierFixLoops: 2,
    autoPlan: false,
    pauseOnFailure: true,
    ...overrides,
  };
}

function makeGoal(overrides: Partial<Goal> = {}): Goal {
  return {
    id: 'goal-alpha',
    workspaceId: 'ws-1',
    title: 'Billing v2',
    status: 'active',
    priority: 'high',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    ...overrides,
  };
}

function makeSnapshot(overrides: Partial<AutopilotSnapshot> = {}): AutopilotSnapshot {
  return {
    autopilot: makeAutopilotConfig(),
    goals: [],
    activeRuns: 0,
    queuedTasks: 0,
    ...overrides,
  };
}

function makeTask(overrides: Partial<ExtendedProjectTask> = {}): ExtendedProjectTask {
  return {
    id: 'task-1',
    workspaceId: 'ws-1',
    title: 'Fix login redirect',
    description: 'Redirect breaks after refresh',
    category: 'bug',
    status: 'backlog',
    priority: 'medium',
    targetLayer: 'layer-api',
    tags: ['auth'],
    createdAt: '2026-12-20T10:00:00Z',
    updatedAt: '2026-12-21T10:00:00Z',
    ...overrides,
  };
}

function makePipelineRun(overrides: Partial<PipelineRun> = {}): PipelineRun {
  return {
    id: 'run-42',
    workspaceId: 'ws-1',
    ticket: 'Fix login redirect',
    startLayer: 'layer-api',
    status: 'RUNNING',
    useWorktrees: true,
    hopCount: 0,
    maxHops: 2,
    autoRetry: false,
    createdAt: '2026-12-27T10:00:00Z',
    updatedAt: '2026-12-27T10:00:00Z',
    layerOrder: ['layer-api'],
    layers: {},
    history: [],
    ...overrides,
  };
}

function makeJob(overrides: Partial<Job> = {}): Job {
  return {
    id: 'job-77',
    workspaceId: 'ws-1',
    workspacePath: '/repos/platform',
    provider: 'claude',
    agentName: 'backend',
    mode: 'master',
    prompt: 'Fix login redirect',
    status: 'RUNNING',
    createdAt: '2026-12-27T10:00:00Z',
    ...overrides,
  };
}

function makeBusEvent(overrides: Partial<BusEvent> = {}): BusEvent {
  return {
    id: 'ev-1',
    timestamp: '2026-12-27T12:00:00Z',
    workspaceId: 'ws-1',
    provider: 'claude',
    agentName: 'orchestrator',
    type: 'stdout',
    message: 'Output line',
    ...overrides,
  };
}

function makeDropEvent(
  task: ExtendedProjectTask | undefined,
  targetStatus: TaskStatus,
): CdkDragDrop<TaskStatus, TaskStatus, ExtendedProjectTask> {
  return {
    item: { data: task },
    container: { data: targetStatus },
  } as unknown as CdkDragDrop<TaskStatus, TaskStatus, ExtendedProjectTask>;
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('TasksComponent', () => {
  let fixture: ComponentFixture<TasksComponent> | undefined;
  let component: TasksComponent;
  let state: WorkstationStateService;
  let router: Router;
  let httpMock: HttpTestingController;
  let mockToast: {
    show: ReturnType<typeof vi.fn<ZToast['show']>>;
    success: ReturnType<typeof vi.fn<ZToast['success']>>;
    error: ReturnType<typeof vi.fn<ZToast['error']>>;
  };
  let mockDialog: {
    confirm: ReturnType<typeof vi.fn<ZDialog['confirm']>>;
  };
  let originalScrollIntoView: PropertyDescriptor | undefined;
  let scrollIntoViewSpy: ReturnType<
    typeof vi.fn<(arg?: boolean | ScrollIntoViewOptions) => void>
  >;

  const restoreScrollIntoView = (): void => {
    if (originalScrollIntoView) {
      Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', originalScrollIntoView);
    } else {
      Reflect.deleteProperty(HTMLElement.prototype, 'scrollIntoView');
    }
  };

  const getRoot = (): HTMLElement => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return fixture.nativeElement as HTMLElement;
  };

  const requireElement = <T extends Element>(selector: string, label: string): T => {
    const el = getRoot().querySelector<T>(selector);
    if (!el) {
      throw new Error(`Expected ${label} (${selector}) to exist`);
    }
    return el;
  };

  const normalizedText = (el: Element | null): string =>
    (el?.textContent ?? '').replace(/\s+/g, ' ').trim();

  const findButtonByAriaLabel = (label: string): HTMLButtonElement =>
    requireElement<HTMLButtonElement>(`button[aria-label="${label}"]`, `button "${label}"`);

  const findButtonContaining = (text: string): HTMLButtonElement => {
    const btn = Array.from(getRoot().querySelectorAll<HTMLButtonElement>('button')).find((b) =>
      (b.textContent ?? '').includes(text),
    );
    if (!btn) {
      throw new Error(`Expected button containing "${text}" to exist`);
    }
    return btn;
  };

  const getCategoryChips = (): HTMLButtonElement[] =>
    Array.from(
      getRoot().querySelectorAll<HTMLButtonElement>(
        '.task-filter-bar [aria-label="Kategoriefilter"] .task-chip',
      ),
    );

  const getPriorityChips = (): HTMLButtonElement[] =>
    Array.from(
      getRoot().querySelectorAll<HTMLButtonElement>(
        '.task-filter-bar [aria-label="Prioritätsfilter"] .task-chip',
      ),
    );

  const getColumnCards = (colIndex: number): HTMLElement[] => {
    const cols = Array.from(getRoot().querySelectorAll<HTMLElement>('.task-col'));
    const col = cols[colIndex];
    if (!col) {
      throw new Error(`Expected column ${colIndex} to exist`);
    }
    return Array.from(col.querySelectorAll<HTMLElement>('article.task-card'));
  };

  const getCardTitlesInColumn = (colIndex: number): string[] =>
    getColumnCards(colIndex).map((card) =>
      normalizedText(card.querySelector('.task-card__title')),
    );

  const createFixture = (): ComponentFixture<TasksComponent> => {
    fixture = TestBed.createComponent(TasksComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
    return fixture;
  };

  const flushLoadRequests = (
    wsId: string,
    tasks: ExtendedProjectTask[],
    snapshot: AutopilotSnapshot = makeSnapshot(),
  ): void => {
    const encoded = encodeURIComponent(wsId);
    const tasksReq = httpMock.expectOne(`/api/workspaces/${encoded}/tasks`);
    expect(tasksReq.request.method).toBe('GET');
    tasksReq.flush({ tasks });

    const autopilotReq = httpMock.expectOne(`/api/workspaces/${encoded}/autopilot`);
    expect(autopilotReq.request.method).toBe('GET');
    autopilotReq.flush(snapshot);
  };

  const mountWithWorkspace = async (
    tasks: ExtendedProjectTask[],
    snapshot: AutopilotSnapshot = makeSnapshot(),
    ws: Workspace = makeWorkspace(),
  ): Promise<void> => {
    state.workspaces.set([ws]);
    state.selectedWorkspaceId.set(ws.id);
    const created = createFixture();
    flushLoadRequests(ws.id, tasks, snapshot);
    await flushMicrotasks();
    created.detectChanges();
  };

  beforeEach(async () => {
    localStorage.clear();
    originalScrollIntoView = Object.getOwnPropertyDescriptor(
      HTMLElement.prototype,
      'scrollIntoView',
    );
    scrollIntoViewSpy = vi.fn<(arg?: boolean | ScrollIntoViewOptions) => void>();
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', {
      configurable: true,
      writable: true,
      value: scrollIntoViewSpy,
    });

    mockToast = {
      show: vi.fn<ZToast['show']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };
    mockDialog = {
      confirm: vi.fn<ZDialog['confirm']>(() => of(false)),
    };

    await TestBed.configureTestingModule({
      imports: [TasksComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ZToast, useValue: mockToast },
        { provide: ZDialog, useValue: mockDialog },
      ],
    }).compileComponents();

    state = TestBed.inject(WorkstationStateService);
    router = TestBed.inject(Router);
    httpMock = TestBed.inject(HttpTestingController);
    vi.spyOn(router, 'navigate').mockResolvedValue(true);
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = undefined;
    httpMock.verify();
    vi.useRealTimers();
    localStorage.clear();
    restoreScrollIntoView();
    vi.restoreAllMocks();
  });

  describe('component creation, empty states, and loading', () => {
    it('renders no-workspace empty state without issuing HTTP requests', async () => {
      createFixture();

      expect(component).toBeTruthy();
      expect(component.loading()).toBe(false);
      expect(component.tasks()).toEqual([]);
      expect(component.goals()).toEqual([]);
      expect(getRoot().textContent).toContain('Kein Projekt ausgewählt');
      const setupLink = requireElement<HTMLAnchorElement>('a[routerLink="/setup"]', 'setup link');
      expect(setupLink.textContent).toContain('Projekt einrichten');
      expect(getRoot().querySelector('.task-autopilot-bar')).toBeNull();
      expect(getRoot().querySelector('app-task-filter-bar')).toBeNull();
      expect(getRoot().querySelector('app-task-kanban-board')).toBeNull();

      await component.loadTasks();
      httpMock.expectNone('/api/workspaces/ws-1/tasks');
      httpMock.expectNone('/api/workspaces/ws-1/autopilot');
    });

    it('tracks loading state and renders an empty 4-column board with manual autopilot bar', async () => {
      const ws = makeWorkspace();
      state.workspaces.set([ws]);
      state.selectedWorkspaceId.set(ws.id);
      const created = createFixture();

      expect(component.loading()).toBe(true);
      flushLoadRequests(ws.id, [], makeSnapshot({ autopilot: makeAutopilotConfig({ enabled: false }) }));
      await flushMicrotasks();
      created.detectChanges();

      expect(component.loading()).toBe(false);
      const bar = requireElement<HTMLElement>('.task-autopilot-bar', 'autopilot bar');
      expect(bar.classList.contains('task-autopilot-bar--active')).toBe(false);
      expect(bar.textContent).toContain('Autopilot AUS');
      expect(bar.textContent).toContain('Manueller Modus · 0 Goals hinterlegt');
      expect(requireElement<HTMLAnchorElement>('a[routerLink="/goals"]', 'goals link').textContent).toContain(
        'Goals & Autopilot öffnen',
      );
      expect(getRoot().querySelectorAll('.task-col')).toHaveLength(4);
      expect(getRoot().textContent).toContain('Keine Tickets in „Backlog“ — Karte hier ablegen.');
    });

    it('renders loaded tasks sorted by priority and timestamp with linked badges and active autopilot bar', async () => {
      const goal = makeGoal({ id: 'goal-1', title: 'Release Auth Revamp' });
      const lowOlder = makeTask({
        id: 't-low',
        title: 'Cleanup docs',
        priority: 'low',
        status: 'backlog',
        updatedAt: '2026-12-20T09:00:00Z',
      });
      const critTask = makeTask({
        id: 't-crit',
        title: 'Outage patch',
        priority: 'critical',
        category: 'incident',
        status: 'backlog',
        goalId: 'goal-1',
        dependsOn: ['t-low'],
        branch: 'hotfix/auth',
        forgeIssueUrl: 'https://github.com/zenit/ops/issues/42',
        forgeProvider: 'github',
        prUrls: ['https://github.com/zenit/ops/pull/19'],
        triageStatus: 'done',
        triageSummary: 'Null token dereference',
        triageRootCause: 'Missing guard on refresh',
        triageFixPlan: 'Check token expiry before decode',
        triageAffectedFiles: ['auth.ts', 'guard.ts', 'token.ts', 'spec.ts'],
        updatedAt: '2026-12-21T09:00:00Z',
      });
      const highTask = makeTask({
        id: 't-high',
        title: 'Rate limit middleware',
        priority: 'high',
        status: 'in_progress',
        updatedAt: '2026-12-22T09:00:00Z',
      });
      const doneTask = makeTask({
        id: 't-done',
        title: 'Ship telemetry',
        priority: 'medium',
        status: 'done',
      });

      await mountWithWorkspace(
        [lowOlder, critTask, highTask, doneTask],
        makeSnapshot({
          autopilot: makeAutopilotConfig({ enabled: true }),
          goals: [goal],
          activeRuns: 2,
          queuedTasks: 3,
        }),
      );

      const bar = requireElement<HTMLElement>('.task-autopilot-bar', 'autopilot bar');
      expect(bar.classList.contains('task-autopilot-bar--active')).toBe(true);
      expect(bar.textContent).toContain('Autopilot AN');
      expect(bar.textContent).toContain('2 aktive Pipeline(s) · 3 wartend · 1 Goals');

      expect(getCardTitlesInColumn(0)).toEqual(['Outage patch', 'Cleanup docs']);
      expect(getCardTitlesInColumn(1)).toEqual(['Rate limit middleware']);
      expect(getCardTitlesInColumn(2)).toEqual([]);
      expect(getCardTitlesInColumn(3)).toEqual(['Ship telemetry']);

      const critCard = getColumnCards(0)[0];
      expect(critCard.textContent).toContain('Goal: Release Auth Revamp');
      expect(critCard.textContent).toContain('1 Abhängigkeit');
      expect(critCard.textContent).toContain('hotfix/auth');
      expect(critCard.textContent).toContain('GitHub #42');
      expect(critCard.textContent).toContain('PR #19');
      expect(critCard.textContent).toContain('Null token dereference');
      expect(critCard.textContent).toContain('+1 Dateien');
    });

    it('shows error toast and clears loading when tasks request fails', async () => {
      const ws = makeWorkspace();
      state.workspaces.set([ws]);
      state.selectedWorkspaceId.set(ws.id);
      const created = createFixture();

      const tasksReq = httpMock.expectOne('/api/workspaces/ws-1/tasks');
      tasksReq.flush({ error: 'DB down' }, { status: 500, statusText: 'Internal Server Error' });
      const apReq = httpMock.expectOne('/api/workspaces/ws-1/autopilot');
      apReq.flush(makeSnapshot());

      await flushMicrotasks();
      created.detectChanges();

      expect(component.loading()).toBe(false);
      expect(component.tasks()).toEqual([]);
      expect(mockToast.error).toHaveBeenCalledWith('Tasks konnten nicht geladen werden.');
    });

    it('suppresses error toast and loading indicator on silent reload failure', async () => {
      const existing = makeTask({ id: 't-keep', title: 'Kept task' });
      await mountWithWorkspace([existing]);
      mockToast.error.mockClear();

      const reloadPromise = component.loadTasks('ws-1', true);
      expect(component.loading()).toBe(false);

      const tasksReq = httpMock.expectOne('/api/workspaces/ws-1/tasks');
      tasksReq.flush({ error: 'Transient error' }, { status: 502, statusText: 'Bad Gateway' });
      const apReq = httpMock.expectOne('/api/workspaces/ws-1/autopilot');
      apReq.flush(makeSnapshot());

      await reloadPromise;
      expect(component.loading()).toBe(false);
      expect(component.tasks()).toEqual([existing]);
      expect(mockToast.error).not.toHaveBeenCalled();
    });

    it('keeps tasks loaded when autopilot endpoint fails', async () => {
      const task = makeTask({ id: 't-safe', title: 'Resilient ticket' });
      const ws = makeWorkspace();
      state.workspaces.set([ws]);
      state.selectedWorkspaceId.set(ws.id);
      const created = createFixture();

      const tasksReq = httpMock.expectOne('/api/workspaces/ws-1/tasks');
      tasksReq.flush({ tasks: [task] });
      const apReq = httpMock.expectOne('/api/workspaces/ws-1/autopilot');
      apReq.flush({ error: 'Unavailable' }, { status: 503, statusText: 'Service Unavailable' });

      await flushMicrotasks();
      created.detectChanges();

      expect(component.loading()).toBe(false);
      expect(component.tasks()).toEqual([task]);
      expect(component.goals()).toEqual([]);
      expect(mockToast.error).not.toHaveBeenCalled();
      expect(getCardTitlesInColumn(0)).toEqual(['Resilient ticket']);
    });

    it('ignores stale loadTasks responses when a newer load starts', async () => {
      await mountWithWorkspace([]);

      const firstLoad = component.loadTasks('ws-1');
      const firstTasksReq = httpMock.expectOne('/api/workspaces/ws-1/tasks');
      const firstApReq = httpMock.expectOne('/api/workspaces/ws-1/autopilot');

      const secondLoad = component.loadTasks('ws-1');
      const secondTasksReq = httpMock.expectOne('/api/workspaces/ws-1/tasks');
      const secondApReq = httpMock.expectOne('/api/workspaces/ws-1/autopilot');

      secondTasksReq.flush({ tasks: [makeTask({ id: 't-new', title: 'Fresh ticket' })] });
      secondApReq.flush(makeSnapshot({ activeRuns: 4, goals: [makeGoal({ id: 'g-new' })] }));
      await secondLoad;

      firstTasksReq.flush({ tasks: [makeTask({ id: 't-old', title: 'Stale ticket' })] });
      firstApReq.flush(makeSnapshot({ activeRuns: 9, goals: [] }));
      await firstLoad;

      expect(component.tasks().map((t) => t.id)).toEqual(['t-new']);
      expect(component.autopilotActiveRuns()).toBe(4);
      expect(component.goals().map((g) => g.id)).toEqual(['g-new']);
      expect(component.loading()).toBe(false);
    });
  });

  describe('workspace synchronization and bus event reloads', () => {
    it('resets transient state on workspace switch and clears everything when workspace is removed', async () => {
      const ws1 = makeWorkspace({ id: 'ws-1', name: 'Workspace One' });
      const ws2 = makeWorkspace({ id: 'ws-2', name: 'Workspace Two' });
      const task1 = makeTask({ id: 't-1', workspaceId: 'ws-1', title: 'Alpha ticket' });
      await mountWithWorkspace([task1], makeSnapshot({ activeRuns: 2, queuedTasks: 5 }), ws1);

      component.createFormOpen.set(true);
      component.createDraft.set({
        assistInput: 'raw error',
        title: 'Keep title',
        description: 'Keep desc',
        category: 'bug',
        autoTriage: true,
        priority: 'high',
        targetLayer: 'layer-api',
        tagsText: 'api',
        goalId: 'goal-alpha',
        dependsOn: 't-1',
      });
      component.assistHints.set(['Hint A']);
      component.assistAffectedFiles.set(['file.ts']);
      component.searchQuery.set('alpha');
      component.categoryFilter.set('bug');
      component.priorityFilter.set('high');
      component.layerFilter.set('layer-api');
      component.editingTaskId.set('t-1');

      state.workspaces.set([ws1, ws2]);
      state.selectedWorkspaceId.set('ws-2');
      fixture?.detectChanges();

      expect(component.createFormOpen()).toBe(false);
      expect(component.createDraft().assistInput).toBe('');
      expect(component.createDraft().targetLayer).toBe('');
      expect(component.createDraft().goalId).toBe('');
      expect(component.createDraft().dependsOn).toBe('');
      expect(component.createDraft().title).toBe('Keep title');
      expect(component.assistHints()).toEqual([]);
      expect(component.assistAffectedFiles()).toEqual([]);
      expect(component.hasActiveFilters()).toBe(false);
      expect(component.editingTaskId()).toBe('');

      flushLoadRequests('ws-2', [makeTask({ id: 't-2', workspaceId: 'ws-2', title: 'Beta ticket' })]);
      await flushMicrotasks();
      fixture?.detectChanges();
      expect(getCardTitlesInColumn(0)).toEqual(['Beta ticket']);

      state.workspaces.set([]);
      state.selectedWorkspaceId.set('');
      fixture?.detectChanges();

      expect(component.tasks()).toEqual([]);
      expect(component.goals()).toEqual([]);
      expect(component.autopilotEnabled()).toBe(false);
      expect(component.autopilotActiveRuns()).toBe(0);
      expect(component.autopilotQueuedTasks()).toBe(0);
      expect(component.loading()).toBe(false);
      expect(getRoot().textContent).toContain('Kein Projekt ausgewählt');
    });

    it('reloads silently 450ms after relevant bus events, debounces bursts, and ignores irrelevant events', async () => {
      vi.useFakeTimers();
      await mountWithWorkspace([makeTask({ id: 't-1', title: 'Initial ticket' })]);

      state.eventsByWorkspace.set({
        'ws-1': [makeBusEvent({ id: 'ev-noise', type: 'stdout' })],
      });
      fixture?.detectChanges();
      vi.advanceTimersByTime(500);
      httpMock.expectNone('/api/workspaces/ws-1/tasks');

      state.eventsByWorkspace.set({
        'ws-1': [
          makeBusEvent({ id: 'ev-noise', type: 'stdout' }),
          makeBusEvent({ id: 'ev-task-1', type: 'task', agentName: 'tasks' }),
        ],
      });
      fixture?.detectChanges();
      vi.advanceTimersByTime(300);

      state.eventsByWorkspace.set({
        'ws-1': [
          makeBusEvent({ id: 'ev-noise', type: 'stdout' }),
          makeBusEvent({ id: 'ev-task-1', type: 'task', agentName: 'tasks' }),
          makeBusEvent({
            id: 'ev-pipe-done',
            type: 'task',
            data: { pipelineRun: { status: 'DONE' } },
          }),
        ],
      });
      fixture?.detectChanges();
      vi.advanceTimersByTime(449);
      httpMock.expectNone('/api/workspaces/ws-1/tasks');

      vi.advanceTimersByTime(1);
      expect(component.loading()).toBe(false);
      flushLoadRequests('ws-1', [makeTask({ id: 't-1', title: 'Reloaded ticket' })]);
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(getCardTitlesInColumn(0)).toEqual(['Reloaded ticket']);
    });

    it('cancels pending bus reload timer on destroy', async () => {
      vi.useFakeTimers();
      await mountWithWorkspace([makeTask({ id: 't-1', title: 'Ticket' })]);

      state.eventsByWorkspace.set({
        'ws-1': [makeBusEvent({ id: 'ev-task', type: 'task', agentName: 'tasks' })],
      });
      fixture?.detectChanges();
      vi.advanceTimersByTime(200);

      fixture?.destroy();
      fixture = undefined;
      vi.advanceTimersByTime(500);
      httpMock.expectNone('/api/workspaces/ws-1/tasks');
    });
  });

  describe('computed signals and helpers', () => {
    it('computes currentLayers, editingTask, inProgressCount, headerSub, and goalLabel', async () => {
      createFixture();
      expect(component.currentLayers()).toEqual([]);
      expect(component.editingTask()).toBeNull();
      expect(component.inProgressCount()).toBe(0);
      expect(component.headerSub()).toBe(
        'Vereinheitlichte Aufgaben & Tickets mit KI-Erstell-Hilfe, Auto-Triage und 1-Klick-Fix',
      );

      const ws = makeWorkspace({ name: 'Core Ops' });
      const longTitle = 'Deliver unified release dashboard across all clusters';
      state.workspaces.set([ws]);
      state.selectedWorkspaceId.set(ws.id);
      fixture?.detectChanges();

      flushLoadRequests(
        ws.id,
        [
          makeTask({ id: 't-1', status: 'in_progress' }),
          makeTask({ id: 't-2', status: 'in_progress' }),
          makeTask({ id: 't-3', status: 'done' }),
        ],
        makeSnapshot({
          goals: [
            makeGoal({ id: 'g-short', title: 'Short Goal' }),
            makeGoal({ id: 'g-long', title: longTitle }),
          ],
        }),
      );
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.currentLayers().map((l) => l.id)).toEqual(['layer-api']);
      expect(component.inProgressCount()).toBe(2);
      expect(component.headerSub()).toBe('Core Ops (3 Tickets · 2 in Arbeit · 1 erledigt)');
      expect(component.goalLabel('g-short')).toBe('Short Goal');
      expect(component.goalLabel('g-long')).toBe(`${longTitle.slice(0, 25)}…`);
      expect(component.goalLabel('missing-goal-id')).toBe('missing-');

      component.editingTaskId.set('non-existent');
      expect(component.editingTask()).toBeNull();

      component.editingTaskId.set('t-2');
      expect(component.editingTask()?.id).toBe('t-2');
      expect(component.tasksForColumn('in_progress').map((t) => t.id)).toEqual(['t-1', 't-2']);
    });
  });

  describe('filters and filter bar interactions', () => {
    const seededTasks = (): ExtendedProjectTask[] => [
      makeTask({
        id: 't-bug',
        title: 'Login redirect bug',
        category: 'bug',
        priority: 'critical',
        targetLayer: 'layer-api',
        tags: ['auth', 'oauth'],
        status: 'backlog',
      }),
      makeTask({
        id: 't-feat',
        title: 'Add metrics chart',
        category: 'feature',
        priority: 'high',
        targetLayer: 'layer-ui',
        tags: ['charts'],
        status: 'in_progress',
      }),
      makeTask({
        id: 't-root',
        title: 'Update root README',
        category: 'chore',
        priority: 'low',
        targetLayer: '',
        tags: ['docs'],
        status: 'review',
      }),
    ];

    it('filters by category, priority, layer, and search query and resets filters', async () => {
      const ws = makeWorkspace({
        layers: [
          makeLayer({ id: 'layer-api', name: 'Backend API', role: 'backend' }),
          makeLayer({ id: 'layer-ui', name: 'Frontend UI', role: 'frontend' }),
        ],
      });
      await mountWithWorkspace(seededTasks(), makeSnapshot(), ws);
      await fixture?.whenStable();

      const catChips = getCategoryChips();
      expect(catChips[0].getAttribute('aria-pressed')).toBe('true');
      catChips[2].click(); // Bug
      fixture?.detectChanges();

      expect(component.categoryFilter()).toBe('bug');
      expect(catChips[2].classList.contains('task-chip--active')).toBe(true);
      expect(component.filteredTasks().map((t) => t.id)).toEqual(['t-bug']);
      expect(getRoot().textContent).toContain('1 / 3 Tickets');
      expect(getRoot().textContent).toContain('1 in Arbeit');
      expect(getRoot().textContent).toContain('Keine passenden Tickets in „In Arbeit“.');

      catChips[0].click(); // Alle
      fixture?.detectChanges();
      const prioChips = getPriorityChips();
      prioChips[4].click(); // Niedrig
      fixture?.detectChanges();
      expect(component.priorityFilter()).toBe('low');
      expect(component.filteredTasks().map((t) => t.id)).toEqual(['t-root']);

      prioChips[0].click(); // Alle
      fixture?.detectChanges();

      const layerSelect = requireElement<HTMLSelectElement>(
        'select[aria-label="Nach Ziel-Layer filtern"]',
        'layer filter select',
      );
      layerSelect.value = '__root__';
      layerSelect.dispatchEvent(new Event('change'));
      fixture?.detectChanges();
      expect(component.layerFilter()).toBe('__root__');
      expect(component.filteredTasks().map((t) => t.id)).toEqual(['t-root']);

      layerSelect.value = 'layer-ui';
      layerSelect.dispatchEvent(new Event('change'));
      fixture?.detectChanges();
      expect(component.filteredTasks().map((t) => t.id)).toEqual(['t-feat']);

      layerSelect.value = '';
      layerSelect.dispatchEvent(new Event('change'));
      fixture?.detectChanges();

      const searchInput = requireElement<HTMLInputElement>(
        'input[data-page-search]',
        'search input',
      );
      searchInput.value = 'oauth';
      searchInput.dispatchEvent(new Event('input'));
      fixture?.detectChanges();
      expect(component.searchQuery()).toBe('oauth');
      expect(component.filteredTasks().map((t) => t.id)).toEqual(['t-bug']);

      searchInput.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
      fixture?.detectChanges();
      expect(component.searchQuery()).toBe('');
      expect(component.hasActiveFilters()).toBe(false);

      component.categoryFilter.set('incident');
      fixture?.detectChanges();
      findButtonContaining('Filter zurücksetzen').click();
      fixture?.detectChanges();

      expect(component.hasActiveFilters()).toBe(false);
      expect(component.filteredTasks()).toHaveLength(3);
    });

    it('hides layer filter select when workspace defines no layers', async () => {
      await mountWithWorkspace(seededTasks(), makeSnapshot(), makeWorkspace({ layers: [] }));
      expect(getRoot().querySelector('select[aria-label="Nach Ziel-Layer filtern"]')).toBeNull();
    });
  });

  describe('autopilot toggle', () => {
    it('toggles autopilot on and off via switch and handles failure and guards', async () => {
      createFixture();
      await component.toggleAutopilot(true);
      httpMock.expectNone('/api/workspaces/ws-1/autopilot');

      const ws = makeWorkspace();
      state.workspaces.set([ws]);
      state.selectedWorkspaceId.set(ws.id);
      fixture?.detectChanges();
      flushLoadRequests(ws.id, [], makeSnapshot({ autopilot: makeAutopilotConfig({ enabled: false }) }));
      await flushMicrotasks();
      fixture?.detectChanges();

      const toggleInput = requireElement<HTMLInputElement>(
        '.task-autopilot-bar z-toggle input[role="switch"]',
        'autopilot toggle',
      );
      toggleInput.click();
      const onReq = httpMock.expectOne('/api/workspaces/ws-1/autopilot');
      expect(onReq.request.method).toBe('PUT');
      expect(onReq.request.body).toEqual({ enabled: true });

      // Ignore duplicate call while request is in flight
      await component.toggleAutopilot(false);
      httpMock.expectNone('/api/workspaces/ws-1/autopilot');

      onReq.flush({ autopilot: makeAutopilotConfig({ enabled: true }) });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.autopilotEnabled()).toBe(true);
      expect(mockToast.success).toHaveBeenCalledWith('Autopilot aktiviert.');

      const offPromise = component.toggleAutopilot(false);
      const offReq = httpMock.expectOne('/api/workspaces/ws-1/autopilot');
      offReq.flush({ autopilot: makeAutopilotConfig({ enabled: false }) });
      await offPromise;

      expect(component.autopilotEnabled()).toBe(false);
      expect(mockToast.success).toHaveBeenCalledWith('Autopilot pausiert.');

      const failPromise = component.toggleAutopilot(true);
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/autopilot');
      failReq.flush({ error: 'boom' }, { status: 500, statusText: 'Internal Server Error' });
      await failPromise;

      expect(component.autopilotEnabled()).toBe(false);
      expect(component.togglingAutopilot()).toBe(false);
      expect(mockToast.error).toHaveBeenCalledWith(
        'Autopilot-Status konnte nicht geändert werden.',
      );
    });
  });

  describe('task creation and AI assist', () => {
    it('toggles create panel from header button and scrolls it into view', async () => {
      vi.useFakeTimers();
      await mountWithWorkspace([]);

      const headerBtn = findButtonContaining('Neue Aufgabe / Ticket');
      expect(headerBtn.getAttribute('aria-expanded')).toBe('false');
      expect(headerBtn.getAttribute('aria-controls')).toBeNull();

      headerBtn.click();
      fixture?.detectChanges();
      vi.advanceTimersByTime(0);

      expect(component.createFormOpen()).toBe(true);
      expect(headerBtn.getAttribute('aria-expanded')).toBe('true');
      expect(headerBtn.getAttribute('aria-controls')).toBe('task-create-panel');
      expect(headerBtn.textContent).toContain('Erstell-Hilfe schließen');
      expect(scrollIntoViewSpy).toHaveBeenCalledWith({ behavior: 'smooth', block: 'nearest' });

      headerBtn.click();
      fixture?.detectChanges();
      expect(component.createFormOpen()).toBe(false);
      expect(getRoot().querySelector('app-task-create-panel')).toBeNull();
    });

    it('generates AI assist draft, renders hints/files, and handles error and empty guards', async () => {
      vi.useFakeTimers();
      await mountWithWorkspace([]);

      component.toggleCreateForm();
      fixture?.detectChanges();
      vi.advanceTimersByTime(0);
      await fixture?.whenStable();

      const assistBtn = findButtonContaining('Vorschlag generieren');
      expect(assistBtn.disabled).toBe(true);

      await component.generateAssistDraft();
      httpMock.expectNone('/api/workspaces/ws-1/tasks/assist');

      const assistTextarea = requireElement<HTMLTextAreaElement>(
        '#task-assist-input',
        'assist textarea',
      );
      assistTextarea.value = '500 error on /api/login';
      assistTextarea.dispatchEvent(new Event('input'));
      fixture?.detectChanges();
      await fixture?.whenStable();
      expect(assistBtn.disabled).toBe(false);

      assistBtn.click();
      const req = httpMock.expectOne('/api/workspaces/ws-1/tasks/assist');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ rawInput: '500 error on /api/login', category: undefined });

      const draft: TaskAssistDraft = {
        title: 'Fix login 500 error',
        description: 'Handle missing session cookie',
        category: 'bug',
        priority: 'high',
        targetLayer: 'layer-api',
        tags: ['auth', 'api'],
        autoTriage: true,
        hints: ['Check middleware order'],
        affectedFiles: ['internal/auth/handler.go'],
      };
      req.flush({ draft });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.assisting()).toBe(false);
      expect(component.createDraft().title).toBe('Fix login 500 error');
      expect(component.createDraft().category).toBe('bug');
      expect(component.createDraft().priority).toBe('high');
      expect(component.createDraft().tagsText).toBe('auth, api');
      expect(component.createDraft().autoTriage).toBe(true);
      expect(getRoot().textContent).toContain('Check middleware order');
      expect(getRoot().textContent).toContain('internal/auth/handler.go');
      expect(mockToast.success).toHaveBeenCalledWith(
        'Vorschlag generiert — Felder können vor dem Anlegen angepasst werden.',
      );

      // Non-'task' category is forwarded, and server error message is surfaced
      const failPromise = component.generateAssistDraft();
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/tasks/assist');
      expect(failReq.request.body).toEqual({
        rawInput: '500 error on /api/login',
        category: 'bug',
      });
      failReq.flush({ error: 'LLM quota exceeded' }, { status: 429, statusText: 'Too Many Requests' });
      await failPromise;

      expect(component.assisting()).toBe(false);
      expect(mockToast.error).toHaveBeenCalledWith('LLM quota exceeded');
    });

    it('validates title, creates task via form submit, resets draft, and handles error paths', async () => {
      vi.useFakeTimers();
      const goal = makeGoal({ id: 'goal-1', title: 'Auth Goal' });
      const depTask = makeTask({ id: 'task-dep', title: 'Dependency Task' });
      await mountWithWorkspace([depTask], makeSnapshot({ goals: [goal] }));

      component.toggleCreateForm();
      fixture?.detectChanges();
      vi.advanceTimersByTime(0);
      await fixture?.whenStable();

      const submitBtn = findButtonContaining('Aufgabe / Ticket anlegen');
      submitBtn.click();
      expect(mockToast.error).toHaveBeenCalledWith('Bitte einen Titel angeben.');
      httpMock.expectNone('/api/workspaces/ws-1/tasks');

      const titleInput = requireElement<HTMLInputElement>('#task-title', 'create title input');
      titleInput.value = '  New ticket  ';
      titleInput.dispatchEvent(new Event('input'));

      const tagsInput = requireElement<HTMLInputElement>('#task-tags', 'create tags input');
      tagsInput.value = ' api, , security ';
      tagsInput.dispatchEvent(new Event('input'));

      const descInput = requireElement<HTMLTextAreaElement>('#task-desc', 'create desc textarea');
      descInput.value = '  Verify token TTL  ';
      descInput.dispatchEvent(new Event('input'));

      component.createDraft.update((prev) => ({
        ...prev,
        category: 'feature',
        priority: 'high',
        targetLayer: 'layer-api',
        goalId: 'goal-1',
        dependsOn: 'task-dep',
        autoTriage: true,
      }));
      component.assistHints.set(['Hint']);
      component.assistAffectedFiles.set(['a.ts']);
      fixture?.detectChanges();
      await fixture?.whenStable();

      // Error path keeps panel open and surfaces server error
      submitBtn.click();
      const errReq = httpMock.expectOne('/api/workspaces/ws-1/tasks');
      expect(errReq.request.method).toBe('POST');
      errReq.flush({ error: 'Duplicate title' }, { status: 409, statusText: 'Conflict' });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.creating()).toBe(false);
      expect(component.createFormOpen()).toBe(true);
      expect(mockToast.error).toHaveBeenCalledWith('Duplicate title');

      // Success path with autoTriage=true
      submitBtn.click();
      const okReq = httpMock.expectOne('/api/workspaces/ws-1/tasks');
      expect(okReq.request.body).toEqual({
        title: 'New ticket',
        description: 'Verify token TTL',
        category: 'feature',
        autoTriage: true,
        priority: 'high',
        status: 'backlog',
        targetLayer: 'layer-api',
        tags: ['api', 'security'],
        goalId: 'goal-1',
        dependsOn: ['task-dep'],
      });
      const created = makeTask({
        id: 'task-new',
        title: 'New ticket',
        autoTriage: true,
        status: 'backlog',
      });
      okReq.flush(created);
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.creating()).toBe(false);
      expect(component.createFormOpen()).toBe(false);
      expect(component.createDraft().title).toBe('');
      expect(component.assistHints()).toEqual([]);
      expect(component.assistAffectedFiles()).toEqual([]);
      expect(component.tasks().map((t) => t.id)).toEqual(['task-new', 'task-dep']);
      expect(mockToast.success).toHaveBeenCalledWith(
        'Ticket „New ticket“ angelegt — KI-Auto-Triage gestartet.',
      );

      // Success path without autoTriage
      component.createDraft.update((prev) => ({ ...prev, title: 'Backlog item', autoTriage: false }));
      const secondPromise = component.createTask();
      const secondReq = httpMock.expectOne('/api/workspaces/ws-1/tasks');
      secondReq.flush(makeTask({ id: 'task-b', title: 'Backlog item', autoTriage: false }));
      await secondPromise;
      expect(mockToast.success).toHaveBeenCalledWith('Ticket „Backlog item“ im Backlog angelegt.');
    });

    it('handles Ctrl+Enter / Cmd+Enter textarea shortcuts for create and edit while respecting guards', async () => {
      await mountWithWorkspace([makeTask({ id: 't-1', title: 'Existing' })]);

      // Plain Enter does nothing
      const plainEnter = new KeyboardEvent('keydown', { key: 'Enter', cancelable: true });
      component.onTextareaSubmit(plainEnter, 'create');
      expect(plainEnter.defaultPrevented).toBe(false);

      // Non-Enter with Ctrl does nothing
      const ctrlA = new KeyboardEvent('keydown', { key: 'a', ctrlKey: true, cancelable: true });
      component.onTextareaSubmit(ctrlA, 'edit');
      expect(ctrlA.defaultPrevented).toBe(false);

      // Ctrl+Enter while creating is ignored
      component.creating.set(true);
      const ctrlEnter = new KeyboardEvent('keydown', {
        key: 'Enter',
        ctrlKey: true,
        cancelable: true,
      });
      component.onTextareaSubmit(ctrlEnter, 'create');
      expect(ctrlEnter.defaultPrevented).toBe(true);
      httpMock.expectNone('/api/workspaces/ws-1/tasks');
      component.creating.set(false);

      // Cmd+Enter creates task
      component.createDraft.update((prev) => ({ ...prev, title: 'Shortcut task' }));
      const metaEnter = new KeyboardEvent('keydown', {
        key: 'Enter',
        metaKey: true,
        cancelable: true,
      });
      component.onTextareaSubmit(metaEnter, 'create');
      expect(metaEnter.defaultPrevented).toBe(true);
      const createReq = httpMock.expectOne('/api/workspaces/ws-1/tasks');
      createReq.flush(makeTask({ id: 't-sc', title: 'Shortcut task' }));
      await flushMicrotasks();
      expect(component.tasks().some((t) => t.id === 't-sc')).toBe(true);
    });
  });

  describe('task editing and saving', () => {
    it('opens edit panel, displays triage findings, validates title and forge URL, saves, and handles errors', async () => {
      vi.useFakeTimers();
      const task = makeTask({
        id: 't-edit',
        title: 'Original title',
        description: 'Original desc',
        triageStatus: 'failed',
        triageError: 'Timeout during analysis',
      });
      await mountWithWorkspace([task]);

      findButtonByAriaLabel('Bearbeiten: Original title').click();
      fixture?.detectChanges();
      vi.advanceTimersByTime(0);
      await fixture?.whenStable();

      expect(component.editingTaskId()).toBe('t-edit');
      expect(getColumnCards(0)[0].classList.contains('task-card--editing')).toBe(true);
      const editPanel = requireElement<HTMLElement>('#task-edit-panel', 'edit panel');
      expect(editPanel.textContent).toContain('Timeout during analysis');
      expect(scrollIntoViewSpy).toHaveBeenCalledWith({ behavior: 'smooth', block: 'nearest' });

      // Empty title rejected
      const titleInput = requireElement<HTMLInputElement>('#edit-task-title', 'edit title input');
      titleInput.value = '   ';
      titleInput.dispatchEvent(new Event('input'));
      fixture?.detectChanges();
      await component.saveEdit();
      expect(mockToast.error).toHaveBeenCalledWith('Bitte einen Titel angeben.');
      httpMock.expectNone('/api/workspaces/ws-1/tasks/t-edit');

      // Unsafe forge URL rejected
      titleInput.value = 'Updated title';
      titleInput.dispatchEvent(new Event('input'));
      const forgeInput = requireElement<HTMLInputElement>(
        '#edit-task-forge-url',
        'forge URL input',
      );
      forgeInput.value = 'ftp://invalid.example/issues/1';
      forgeInput.dispatchEvent(new Event('input'));
      fixture?.detectChanges();
      await component.saveEdit();
      expect(mockToast.error).toHaveBeenCalledWith(
        'Der Forge-Issue-Link muss mit http:// oder https:// beginnen.',
      );
      httpMock.expectNone('/api/workspaces/ws-1/tasks/t-edit');

      // Valid edit save error path
      forgeInput.value = 'https://github.com/zenit/ops/issues/42';
      forgeInput.dispatchEvent(new Event('input'));
      const branchInput = requireElement<HTMLInputElement>('#edit-task-branch', 'branch input');
      branchInput.value = 'feat/editor';
      branchInput.dispatchEvent(new Event('input'));
      fixture?.detectChanges();
      await fixture?.whenStable();

      const descArea = requireElement<HTMLTextAreaElement>('#edit-task-desc', 'edit desc textarea');
      descArea.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'Enter', ctrlKey: true, cancelable: true }),
      );
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/tasks/t-edit');
      expect(failReq.request.method).toBe('PUT');
      failReq.flush({ error: 'Save rejected' }, { status: 400, statusText: 'Bad Request' });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.savingEdit()).toBe(false);
      expect(component.editingTaskId()).toBe('t-edit');
      expect(mockToast.error).toHaveBeenCalledWith('Save rejected');

      // Valid edit save success path
      findButtonContaining('Änderungen speichern').click();
      const saveReq = httpMock.expectOne('/api/workspaces/ws-1/tasks/t-edit');
      expect(saveReq.request.method).toBe('PUT');
      const payload = saveReq.request.body as TaskUpdatePayload;
      expect(payload).toMatchObject({
        title: 'Updated title',
        branch: 'feat/editor',
        forgeIssueUrl: 'https://github.com/zenit/ops/issues/42',
        forgeProvider: 'github',
      });
      saveReq.flush(
        makeTask({
          id: 't-edit',
          title: 'Updated title',
          branch: 'feat/editor',
          forgeIssueUrl: 'https://github.com/zenit/ops/issues/42',
          forgeProvider: 'github',
        }),
      );
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.savingEdit()).toBe(false);
      expect(component.editingTaskId()).toBe('');
      expect(getRoot().querySelector('#task-edit-panel')).toBeNull();
      expect(mockToast.success).toHaveBeenCalledWith('Ticket „Updated title“ gespeichert.');

      // Cancel edit closes panel
      component.startEdit(component.tasks()[0]);
      fixture?.detectChanges();
      vi.advanceTimersByTime(0);
      expect(component.editingTaskId()).toBe('t-edit');
      component.cancelEdit();
      fixture?.detectChanges();
      expect(component.editingTaskId()).toBe('');
    });
  });

  describe('task mutations', () => {
    it('optimistically toggles task autoTriage, syncs editDraft, and rolls back on error', async () => {
      const task = makeTask({ id: 't-1', title: 'Auto ticket', autoTriage: false });
      await mountWithWorkspace([task]);

      component.startEdit(task);
      fixture?.detectChanges();

      const togglePromise = component.toggleTaskAutoTriage(task, true);
      expect(component.tasks()[0].autoTriage).toBe(true);
      expect(component.editDraft().autoTriage).toBe(true);

      // Duplicate while busy is ignored
      await component.toggleTaskAutoTriage(task, false);
      httpMock.expectOne('/api/workspaces/ws-1/tasks/t-1').flush(
        makeTask({ ...task, autoTriage: true }),
      );
      await togglePromise;

      expect(component.busyTaskId()).toBe('');
      expect(mockToast.success).toHaveBeenCalledWith('Auto-Triage für „Auto ticket“ aktiviert.');

      const current = component.tasks()[0];
      const failPromise = component.toggleTaskAutoTriage(current, false);
      expect(component.tasks()[0].autoTriage).toBe(false);
      expect(component.editDraft().autoTriage).toBe(false);

      const failReq = httpMock.expectOne('/api/workspaces/ws-1/tasks/t-1');
      failReq.flush({ error: 'Cannot disable' }, { status: 422, statusText: 'Unprocessable' });
      await failPromise;

      expect(component.tasks()[0].autoTriage).toBe(true);
      expect(component.editDraft().autoTriage).toBe(true);
      expect(component.busyTaskId()).toBe('');
      expect(mockToast.error).toHaveBeenCalledWith('Cannot disable');
    });

    it('runs triageTask and handles success and error states', async () => {
      const task = makeTask({ id: 't-tri', title: 'Inspect crash' });
      await mountWithWorkspace([task]);

      const btn = findButtonByAriaLabel('KI prüfen: Inspect crash');
      btn.click();

      expect(component.busyTaskId()).toBe('t-tri');
      expect(component.triagingTaskId()).toBe('t-tri');

      const req = httpMock.expectOne('/api/workspaces/ws-1/tasks/t-tri/triage');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({});
      req.flush({ task: makeTask({ ...task, triageStatus: 'running' }) });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.tasks()[0].triageStatus).toBe('running');
      expect(component.busyTaskId()).toBe('');
      expect(component.triagingTaskId()).toBe('');
      expect(mockToast.success).toHaveBeenCalledWith('KI-Prüfung für „Inspect crash“ gestartet.');

      const failPromise = component.triageTask(component.tasks()[0]);
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/tasks/t-tri/triage');
      failReq.flush({}, { status: 500, statusText: 'Internal Server Error' });
      await failPromise;

      expect(mockToast.error).toHaveBeenCalledWith('KI-Prüfung konnte nicht gestartet werden.');
      expect(component.busyTaskId()).toBe('');
      expect(component.triagingTaskId()).toBe('');
    });

    it('runs fixTask with and without returned pipeline run and handles errors', async () => {
      const upsertSpy = vi.spyOn(state, 'upsertPipelineRun');
      const task = makeTask({ id: 't-fix', title: 'Broken cache', status: 'backlog' });
      await mountWithWorkspace([task]);

      component.startEdit(task);
      fixture?.detectChanges();

      const run = makePipelineRun({ id: 'run-fix-1', ticket: 'Broken cache' });
      findButtonByAriaLabel('Fix starten: Broken cache').click();
      expect(component.fixingTaskId()).toBe('t-fix');

      const req = httpMock.expectOne('/api/workspaces/ws-1/tasks/t-fix/fix');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({ useWorktrees: true, enableVerifier: true });
      req.flush({ task: makeTask({ ...task, status: 'in_progress' }), run });
      await flushMicrotasks();

      expect(component.tasks()[0].status).toBe('in_progress');
      expect(component.editDraft().status).toBe('in_progress');
      expect(upsertSpy).toHaveBeenCalledWith(run);
      expect(router.navigate).toHaveBeenCalledWith(['/pipelines'], {
        queryParams: { runId: 'run-fix-1' },
      });
      expect(mockToast.success).toHaveBeenCalledWith('Fix-Pipeline für „Broken cache“ gestartet.');
      expect(component.fixingTaskId()).toBe('');

      // Without returned run: no navigation
      vi.mocked(router.navigate).mockClear();
      const noRunPromise = component.fixTask(component.tasks()[0]);
      const noRunReq = httpMock.expectOne('/api/workspaces/ws-1/tasks/t-fix/fix');
      noRunReq.flush({ task: component.tasks()[0] });
      await noRunPromise;

      expect(router.navigate).not.toHaveBeenCalled();
      expect(mockToast.success).toHaveBeenCalledWith('Fix für „Broken cache“ gestartet.');

      // Error path
      const errPromise = component.fixTask(component.tasks()[0]);
      const errReq = httpMock.expectOne('/api/workspaces/ws-1/tasks/t-fix/fix');
      errReq.flush({ error: 'No clean worktree' }, { status: 409, statusText: 'Conflict' });
      await errPromise;

      expect(mockToast.error).toHaveBeenCalledWith('No clean worktree');
      expect(component.busyTaskId()).toBe('');
      expect(component.fixingTaskId()).toBe('');
    });

    it('moves tasks optimistically via quick button and drag-and-drop and rolls back on failure', async () => {
      const task = makeTask({ id: 't-mv', title: 'Move me', status: 'backlog' });
      await mountWithWorkspace([task]);

      component.startEdit(task);
      fixture?.detectChanges();

      findButtonByAriaLabel('In Arbeit: Move me').click();
      expect(component.tasks()[0].status).toBe('in_progress');
      expect(component.editDraft().status).toBe('in_progress');

      const moveReq = httpMock.expectOne('/api/workspaces/ws-1/tasks/t-mv');
      expect(moveReq.request.method).toBe('PUT');
      expect(moveReq.request.body).toEqual({ status: 'in_progress' });
      moveReq.flush(makeTask({ ...task, status: 'in_progress' }));
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(getCardTitlesInColumn(1)).toEqual(['Move me']);

      // Same-column and missing-data drops are ignored
      component.onTaskDrop(makeDropEvent(undefined, 'review'));
      component.onTaskDrop(makeDropEvent(component.tasks()[0], 'in_progress'));
      httpMock.expectNone('/api/workspaces/ws-1/tasks/t-mv');

      // Cross-column drop rolls back on error
      component.onTaskDrop(makeDropEvent(component.tasks()[0], 'review'));
      expect(component.tasks()[0].status).toBe('review');
      expect(component.editDraft().status).toBe('review');

      const failReq = httpMock.expectOne('/api/workspaces/ws-1/tasks/t-mv');
      failReq.flush({}, { status: 500, statusText: 'Internal Server Error' });
      await flushMicrotasks();

      expect(component.tasks()[0].status).toBe('in_progress');
      expect(component.editDraft().status).toBe('in_progress');
      expect(component.busyTaskId()).toBe('');
      expect(mockToast.error).toHaveBeenCalledWith('Task-Status konnte nicht aktualisiert werden.');
    });

    it('launches tasks in pipeline and agent modes, invokes toast actions, and handles errors', async () => {
      const upsertSpy = vi.spyOn(state, 'upsertPipelineRun');
      const refreshSpy = vi.spyOn(state, 'refreshWorkspaces').mockResolvedValue(undefined);
      const task = makeTask({
        id: 't-run',
        title: 'Launch target',
        status: 'backlog',
        targetLayer: 'layer-api',
      });
      await mountWithWorkspace([task]);

      component.startEdit(task);
      fixture?.detectChanges();

      // Pipeline launch
      const run = makePipelineRun({ id: 'run-launch' });
      const pipePromise = component.launchTask(task, 'pipeline');
      expect(component.launchingTaskId()).toBe('t-run');
      expect(component.launchMode()).toBe('pipeline');

      const pipeReq = httpMock.expectOne('/api/workspaces/ws-1/tasks/t-run/launch');
      expect(pipeReq.request.method).toBe('POST');
      expect(pipeReq.request.body).toEqual({
        mode: 'pipeline',
        layerId: 'layer-api',
        useWorktrees: true,
      });
      pipeReq.flush({ task: makeTask({ ...task, status: 'in_progress' }), run });
      await pipePromise;

      expect(upsertSpy).toHaveBeenCalledWith(run);
      expect(component.editDraft().status).toBe('in_progress');
      expect(component.launchMode()).toBe('');
      const pipeToastOpts = mockToast.success.mock.calls[0]?.[1];
      expect(pipeToastOpts?.actionLabel).toBe('Pipeline öffnen');
      pipeToastOpts?.action?.();
      expect(router.navigate).toHaveBeenCalledWith(['/pipelines']);

      // Agent launch via card button
      mockToast.success.mockClear();
      vi.mocked(router.navigate).mockClear();
      findButtonByAriaLabel('Agent: Launch target').click();
      const agentReq = httpMock.expectOne('/api/workspaces/ws-1/tasks/t-run/launch');
      expect(agentReq.request.body).toEqual({
        mode: 'agent',
        layerId: 'layer-api',
        useWorktrees: undefined,
      });
      agentReq.flush({ task: component.tasks()[0], job: makeJob() });
      await flushMicrotasks();

      expect(refreshSpy).toHaveBeenCalledTimes(1);
      const agentToastOpts = mockToast.success.mock.calls[0]?.[1];
      expect(agentToastOpts?.actionLabel).toBe('Mission Control');
      agentToastOpts?.action?.();
      expect(router.navigate).toHaveBeenCalledWith(['/mission-control']);

      // Error fallbacks for both modes
      const pipeFail = component.launchTask(component.tasks()[0], 'pipeline');
      httpMock
        .expectOne('/api/workspaces/ws-1/tasks/t-run/launch')
        .flush({}, { status: 500, statusText: 'Internal Server Error' });
      await pipeFail;
      expect(mockToast.error).toHaveBeenCalledWith(
        'Pipeline konnte für diesen Task nicht gestartet werden.',
      );

      const agentFail = component.launchTask(component.tasks()[0], 'agent');
      httpMock
        .expectOne('/api/workspaces/ws-1/tasks/t-run/launch')
        .flush({}, { status: 500, statusText: 'Internal Server Error' });
      await agentFail;
      expect(mockToast.error).toHaveBeenCalledWith(
        'Task konnte nicht an den Agenten gesendet werden.',
      );
      expect(component.busyTaskId()).toBe('');
      expect(component.launchingTaskId()).toBe('');
    });

    it('deletes task only after confirmation, clears active edit state, and handles errors', async () => {
      const task = makeTask({ id: 't-del', title: 'Remove me' });
      await mountWithWorkspace([task]);

      component.startEdit(task);
      fixture?.detectChanges();

      // Canceled confirmation
      mockDialog.confirm.mockReturnValueOnce(of(false));
      findButtonByAriaLabel('Löschen: Remove me').click();
      await flushMicrotasks();

      expect(mockDialog.confirm).toHaveBeenCalledWith(
        expect.objectContaining({
          title: 'Task löschen?',
          confirmLabel: 'Löschen',
          cancelLabel: 'Abbrechen',
          danger: true,
        }),
      );
      httpMock.expectNone('/api/workspaces/ws-1/tasks/t-del');
      expect(component.tasks()).toHaveLength(1);

      // Delete error keeps task and edit state
      mockDialog.confirm.mockReturnValueOnce(of(true));
      const failPromise = component.deleteTask(task);
      await flushMicrotasks();
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/tasks/t-del');
      expect(failReq.request.method).toBe('DELETE');
      failReq.flush({}, { status: 500, statusText: 'Internal Server Error' });
      await failPromise;

      expect(component.tasks()).toHaveLength(1);
      expect(component.editingTaskId()).toBe('t-del');
      expect(mockToast.error).toHaveBeenCalledWith('Task konnte nicht gelöscht werden.');

      // Confirmed delete removes task and closes edit panel
      mockDialog.confirm.mockReturnValueOnce(of(true));
      const okPromise = component.deleteTask(task);
      await flushMicrotasks();
      const okReq = httpMock.expectOne('/api/workspaces/ws-1/tasks/t-del');
      expect(okReq.request.method).toBe('DELETE');
      okReq.flush({ deleted: 't-del' });
      await okPromise;

      expect(component.tasks()).toEqual([]);
      expect(component.editingTaskId()).toBe('');
      expect(component.busyTaskId()).toBe('');
      expect(mockToast.show).toHaveBeenCalledWith('Task „Remove me“ gelöscht.');
    });
  });
});
