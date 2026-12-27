import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type {
  AutopilotConfig,
  AutopilotSnapshot,
  CreateGoalRequest,
  CreateGoalResponse,
  Goal,
  TickResult,
} from '../../core/autopilot.models';
import type { BusEvent, LayerConfig, ProjectTask, Workspace } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { DEFAULT_AUTOPILOT_CONFIG } from './goals-ui.util';
import type { GoalStatusFilterValue } from './goals-ui.util';
import { GoalsComponent } from './goals.component';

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
    ...DEFAULT_AUTOPILOT_CONFIG,
    ...overrides,
  };
}

function makeGoal(overrides: Partial<Goal> = {}): Goal {
  return {
    id: 'goal-1',
    workspaceId: 'ws-1',
    title: 'Billing v2',
    status: 'draft',
    priority: 'high',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    ...overrides,
  };
}

function makeTask(overrides: Partial<ProjectTask> = {}): ProjectTask {
  return {
    id: 'task-1',
    workspaceId: 'ws-1',
    title: 'Implement endpoint',
    description: '',
    status: 'backlog',
    priority: 'medium',
    tags: [],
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

function makeBusEvent(overrides: Partial<BusEvent> = {}): BusEvent {
  return {
    id: 'ev-1',
    timestamp: '2026-12-27T12:00:00Z',
    workspaceId: 'ws-1',
    provider: 'claude',
    agentName: 'orchestrator',
    type: 'task',
    message: 'Task updated',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('GoalsComponent', () => {
  let fixture: ComponentFixture<GoalsComponent> | undefined;
  let component: GoalsComponent;
  let state: WorkstationStateService;
  let httpMock: HttpTestingController;
  let mockToast: {
    show: ReturnType<typeof vi.fn<ZToast['show']>>;
    success: ReturnType<typeof vi.fn<ZToast['success']>>;
    error: ReturnType<typeof vi.fn<ZToast['error']>>;
  };

  const getRoot = (): HTMLElement => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return fixture.nativeElement as HTMLElement;
  };

  const normalizedText = (el: Element | null): string =>
    (el?.textContent ?? '').replace(/\s+/g, ' ').trim();

  const getFilterChips = (): HTMLButtonElement[] =>
    Array.from(getRoot().querySelectorAll<HTMLButtonElement>('.goal-filter-bar .goal-chip'));

  const getGoalCards = (): HTMLElement[] =>
    Array.from(getRoot().querySelectorAll<HTMLElement>('app-goal-card'));

  const getGoalCardTitles = (): string[] =>
    getGoalCards().map((card) =>
      normalizedText(card.querySelector('.goal-card__title-block .heading-3')),
    );

  const createFixture = (): ComponentFixture<GoalsComponent> => {
    fixture = TestBed.createComponent(GoalsComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
    return fixture;
  };

  const flushLoadRequests = (
    wsId: string,
    snapshot: AutopilotSnapshot,
    tasks: ProjectTask[] = [],
  ): void => {
    const autopilotReq = httpMock.expectOne(
      `/api/workspaces/${encodeURIComponent(wsId)}/autopilot`,
    );
    expect(autopilotReq.request.method).toBe('GET');
    autopilotReq.flush(snapshot);

    const tasksReq = httpMock.expectOne(`/api/workspaces/${wsId}/tasks`);
    expect(tasksReq.request.method).toBe('GET');
    tasksReq.flush({ tasks });
  };

  const mountWithWorkspace = async (
    snapshot: AutopilotSnapshot,
    tasks: ProjectTask[] = [],
    ws: Workspace = makeWorkspace(),
  ): Promise<void> => {
    state.workspaces.set([ws]);
    state.selectedWorkspaceId.set(ws.id);
    const created = createFixture();

    flushLoadRequests(ws.id, snapshot, tasks);
    await flushMicrotasks();
    created.detectChanges();
  };

  beforeEach(async () => {
    localStorage.clear();
    mockToast = {
      show: vi.fn<ZToast['show']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [GoalsComponent],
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
    vi.useRealTimers();
    fixture?.destroy();
    fixture = undefined;
    httpMock.verify();
    localStorage.clear();
  });

  describe('component creation and empty states', () => {
    it('creates the component and renders no-workspace empty state without HTTP requests', () => {
      createFixture();

      expect(component).toBeTruthy();
      expect(component.loading()).toBe(false);
      expect(component.goals()).toEqual([]);
      expect(component.statusFilter()).toBe('all');
      expect(getRoot().textContent).toContain('Kein Workspace ausgewählt');
      expect(getRoot().querySelector('a[routerLink="/setup"]')?.textContent?.trim()).toBe(
        'Projekt einrichten',
      );
      expect(getRoot().querySelector('app-autopilot-banner')).toBeNull();
      httpMock.expectNone('/api/workspaces/ws-1/autopilot');
      httpMock.expectNone('/api/workspaces/ws-1/tasks');
    });

    it('tracks loading state and shows no-goals empty state with auto-opened intake panel', async () => {
      const ws = makeWorkspace();
      state.workspaces.set([ws]);
      state.selectedWorkspaceId.set(ws.id);
      const created = createFixture();

      expect(component.loading()).toBe(true);
      expect(component.isCreateGoalOpen()).toBe(false);

      flushLoadRequests(ws.id, makeSnapshot({ goals: [] }), []);
      await flushMicrotasks();
      created.detectChanges();

      expect(component.loading()).toBe(false);
      expect(component.loadError()).toBe('');
      expect(component.isCreateGoalOpen()).toBe(true);
      expect(getRoot().querySelector('app-goal-intake-panel')).not.toBeNull();
      expect(getRoot().textContent).toContain('Noch keine Goals angelegt');
      expect(getRoot().querySelector('.goal-filter-bar')).toBeNull();
    });

    it('renders danger alert when loading autopilot snapshot fails', async () => {
      const ws = makeWorkspace();
      state.workspaces.set([ws]);
      state.selectedWorkspaceId.set(ws.id);
      const created = createFixture();

      const autopilotReq = httpMock.expectOne('/api/workspaces/ws-1/autopilot');
      autopilotReq.flush(
        { error: 'Backend offline' },
        { status: 500, statusText: 'Internal Server Error' },
      );

      const tasksReq = httpMock.expectOne('/api/workspaces/ws-1/tasks');
      tasksReq.flush({ tasks: [] });

      await flushMicrotasks();
      created.detectChanges();

      expect(component.loading()).toBe(false);
      expect(component.loadError()).toBe('Backend offline');
      const alert = getRoot().querySelector('z-alert');
      expect(alert).not.toBeNull();
      expect(alert?.textContent).toContain('Autopilot-Daten konnten nicht geladen werden');
      expect(alert?.textContent).toContain('Backend offline');
    });

    it('keeps goals loaded when tasks endpoint fails', async () => {
      const ws = makeWorkspace();
      const goal = makeGoal({ id: 'goal-safe', title: 'Resilient Goal', status: 'active' });
      state.workspaces.set([ws]);
      state.selectedWorkspaceId.set(ws.id);
      const created = createFixture();

      const autopilotReq = httpMock.expectOne('/api/workspaces/ws-1/autopilot');
      autopilotReq.flush(makeSnapshot({ goals: [goal] }));

      const tasksReq = httpMock.expectOne('/api/workspaces/ws-1/tasks');
      tasksReq.flush({ error: 'Unavailable' }, { status: 503, statusText: 'Service Unavailable' });

      await flushMicrotasks();
      created.detectChanges();

      expect(component.loadError()).toBe('');
      expect(component.goals()).toEqual([goal]);
      expect(component.allTasks()).toEqual([]);
      expect(getGoalCardTitles()).toEqual(['Resilient Goal']);
    });
  });

  describe('workspace-loaded states and synchronization', () => {
    it('loads autopilot snapshot, counters, and dependency-sorted linked tasks', async () => {
      const goal = makeGoal({ id: 'goal-a', title: 'Auth Rollout', status: 'active' });
      const depTask = makeTask({
        id: 'task-dep',
        goalId: 'goal-a',
        title: 'Schema migration',
        createdAt: '2026-01-02T00:00:00Z',
      });
      const mainTask = makeTask({
        id: 'task-main',
        goalId: 'goal-a',
        title: 'Login endpoint',
        dependsOn: ['task-dep'],
        createdAt: '2026-01-01T00:00:00Z',
      });
      const unrelatedTask = makeTask({
        id: 'task-other',
        goalId: 'goal-other',
        title: 'Unrelated task',
      });

      await mountWithWorkspace(
        makeSnapshot({
          autopilot: makeAutopilotConfig({
            enabled: true,
            maxConcurrentPipelines: 3,
            lastAction: 'Pipeline gestartet',
          }),
          goals: [goal],
          activeRuns: 2,
          queuedTasks: 5,
        }),
        [mainTask, depTask, unrelatedTask],
      );

      expect(component.autopilot().enabled).toBe(true);
      expect(component.autopilot().maxConcurrentPipelines).toBe(3);
      expect(component.activeRuns()).toBe(2);
      expect(component.queuedTasks()).toBe(5);
      expect(component.tasksForGoal(goal).map((t) => t.id)).toEqual(['task-dep', 'task-main']);
      expect(getRoot().querySelector('app-autopilot-banner')).not.toBeNull();
      expect(getRoot().querySelector('app-goal-intake-panel')).toBeNull();
      expect(getGoalCardTitles()).toEqual(['Auth Rollout']);
    });

    it('resets transient state on workspace switch and clears state when workspace is removed', async () => {
      const ws1 = makeWorkspace({ id: 'ws-1', name: 'Workspace One' });
      const ws2 = makeWorkspace({ id: 'ws-2', name: 'Workspace Two' });

      await mountWithWorkspace(
        makeSnapshot({
          autopilot: makeAutopilotConfig({ enabled: true }),
          goals: [makeGoal({ id: 'goal-1', workspaceId: 'ws-1', title: 'Alpha Goal', status: 'active' })],
          activeRuns: 1,
          queuedTasks: 3,
        }),
        [makeTask({ id: 't1', workspaceId: 'ws-1', goalId: 'goal-1' })],
        ws1,
      );

      component.showCreateGoal.set(true);
      component.showAutopilotConfig.set(true);
      component.addingTicketGoalId.set('goal-1');
      component.confirmDeleteGoalId.set('goal-1');
      component.statusFilter.set('active');
      component.bulkTicketsText.set('[api] Bulk item');
      component.bulkGoalId.set('goal-1');
      component.lastTickMessage.set('Old tick');

      state.workspaces.set([ws1, ws2]);
      state.selectedWorkspaceId.set('ws-2');
      fixture?.detectChanges();

      expect(component.showCreateGoal()).toBe(false);
      expect(component.showAutopilotConfig()).toBe(false);
      expect(component.addingTicketGoalId()).toBe('');
      expect(component.confirmDeleteGoalId()).toBe('');
      expect(component.statusFilter()).toBe('all');
      expect(component.bulkTicketsText()).toBe('');
      expect(component.bulkGoalId()).toBe('');
      expect(component.lastTickMessage()).toBe('');

      flushLoadRequests(
        'ws-2',
        makeSnapshot({
          goals: [makeGoal({ id: 'goal-2', workspaceId: 'ws-2', title: 'Beta Goal', status: 'draft' })],
        }),
        [],
      );
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(getGoalCardTitles()).toEqual(['Beta Goal']);

      state.workspaces.set([]);
      state.selectedWorkspaceId.set('');
      fixture?.detectChanges();

      expect(component.goals()).toEqual([]);
      expect(component.allTasks()).toEqual([]);
      expect(component.activeRuns()).toBe(0);
      expect(component.queuedTasks()).toBe(0);
      expect(component.autopilot()).toEqual(DEFAULT_AUTOPILOT_CONFIG);
      expect(getRoot().textContent).toContain('Kein Workspace ausgewählt');
    });

    it('reloads silently 550ms after a relevant bus event and ignores irrelevant events', async () => {
      vi.useFakeTimers();

      const ws = makeWorkspace();
      await mountWithWorkspace(
        makeSnapshot({
          goals: [makeGoal({ id: 'goal-1', title: 'Initial Goal', status: 'active' })],
        }),
        [],
        ws,
      );

      state.eventsByWorkspace.set({
        'ws-1': [makeBusEvent({ id: 'ev-ignore', type: 'stdout', message: 'log line' })],
      });
      fixture?.detectChanges();
      vi.advanceTimersByTime(600);
      httpMock.expectNone('/api/workspaces/ws-1/autopilot');
      httpMock.expectNone('/api/workspaces/ws-1/tasks');

      state.eventsByWorkspace.set({
        'ws-1': [
          makeBusEvent({ id: 'ev-ignore', type: 'stdout', message: 'log line' }),
          makeBusEvent({ id: 'ev-task', type: 'task', message: 'task changed' }),
        ],
      });
      fixture?.detectChanges();

      vi.advanceTimersByTime(549);
      httpMock.expectNone('/api/workspaces/ws-1/autopilot');

      vi.advanceTimersByTime(1);
      expect(component.loading()).toBe(false);
      flushLoadRequests(
        'ws-1',
        makeSnapshot({
          goals: [makeGoal({ id: 'goal-1', title: 'Updated Goal', status: 'completed' })],
        }),
        [],
      );
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loading()).toBe(false);
      expect(getGoalCardTitles()).toEqual(['Updated Goal']);
    });
  });

  describe('status filters', () => {
    const seededGoals = (): Goal[] => [
      makeGoal({ id: 'g-active', title: 'Active Goal', status: 'active' }),
      makeGoal({ id: 'g-draft', title: 'Draft Goal', status: 'draft' }),
      makeGoal({ id: 'g-paused', title: 'Paused Goal', status: 'paused' }),
      makeGoal({ id: 'g-completed', title: 'Done Goal', status: 'completed' }),
      makeGoal({ id: 'g-failed', title: 'Failed Goal', status: 'failed' }),
    ];

    it('renders all five status filter chips with accurate counts and aria-pressed states', async () => {
      await mountWithWorkspace(makeSnapshot({ goals: seededGoals() }));

      const chips = getFilterChips();
      expect(chips.map((chip) => normalizedText(chip))).toEqual([
        'Alle5',
        'Aktiv1',
        'Entwurf1',
        'Pausiert1',
        'Abgeschlossen1',
      ]);
      expect(chips[0].classList.contains('goal-chip--active')).toBe(true);
      expect(chips[0].getAttribute('aria-pressed')).toBe('true');
      for (const chip of chips.slice(1)) {
        expect(chip.classList.contains('goal-chip--active')).toBe(false);
        expect(chip.getAttribute('aria-pressed')).toBe('false');
      }
    });

    it('filters goal cards and updates panel badge across every filter chip', async () => {
      await mountWithWorkspace(makeSnapshot({ goals: seededGoals() }));

      const cases: ReadonlyArray<{
        index: number;
        value: GoalStatusFilterValue;
        titles: string[];
        badge: string;
      }> = [
        { index: 1, value: 'active', titles: ['Active Goal'], badge: '1 / 5 Goals 1 aktiv' },
        { index: 2, value: 'draft', titles: ['Draft Goal'], badge: '1 / 5 Goals 1 aktiv' },
        { index: 3, value: 'paused', titles: ['Paused Goal'], badge: '1 / 5 Goals 1 aktiv' },
        { index: 4, value: 'completed', titles: ['Done Goal'], badge: '1 / 5 Goals 1 aktiv' },
        {
          index: 0,
          value: 'all',
          titles: ['Active Goal', 'Draft Goal', 'Paused Goal', 'Done Goal', 'Failed Goal'],
          badge: '5 Goals 1 aktiv',
        },
      ];

      for (const testCase of cases) {
        const chip = getFilterChips()[testCase.index];
        chip.click();
        fixture?.detectChanges();

        expect(component.statusFilter()).toBe(testCase.value);
        expect(chip.getAttribute('aria-pressed')).toBe('true');
        expect(getGoalCardTitles()).toEqual(testCase.titles);
        expect(normalizedText(getRoot().querySelector('z-panel div[zpanelactions]'))).toBe(
          testCase.badge,
        );
      }
    });

    it('renders filtered empty state when no goals match and resets filter on button click', async () => {
      await mountWithWorkspace(
        makeSnapshot({
          goals: [makeGoal({ id: 'g-active', title: 'Only Active', status: 'active' })],
        }),
      );

      getFilterChips()[3].click();
      fixture?.detectChanges();

      expect(component.statusFilter()).toBe('paused');
      expect(getGoalCards()).toHaveLength(0);
      expect(getRoot().textContent).toContain('Keine passenden Goals');

      const resetBtn = Array.from(getRoot().querySelectorAll<HTMLButtonElement>('button')).find(
        (btn) => btn.textContent?.trim() === 'Alle Goals anzeigen',
      );
      expect(resetBtn).toBeDefined();
      resetBtn?.click();
      fixture?.detectChanges();

      expect(component.statusFilter()).toBe('all');
      expect(getGoalCardTitles()).toEqual(['Only Active']);
    });
  });

  describe('computed signals', () => {
    it('computes activeGoalsCount, filteredGoals, lastActionMessage, and headerSub', async () => {
      createFixture();

      expect(component.activeGoalsCount()).toBe(0);
      expect(component.filteredGoals()).toEqual([]);
      expect(component.lastActionMessage()).toBe('');
      expect(component.headerSub()).toBe(
        'High-Level Ziele in Multi-Repo-Tickets zerlegen und per Autopilot automatisch ausführen lassen',
      );

      const ws = makeWorkspace({ name: 'Core Ops' });
      state.workspaces.set([ws]);
      state.selectedWorkspaceId.set(ws.id);
      fixture?.detectChanges();

      flushLoadRequests(
        ws.id,
        makeSnapshot({
          autopilot: makeAutopilotConfig({
            enabled: true,
            lastAction: 'Backend action',
          }),
          goals: [
            makeGoal({ id: 'g1', title: 'One', status: 'active' }),
            makeGoal({ id: 'g2', title: 'Two', status: 'active' }),
            makeGoal({ id: 'g3', title: 'Three', status: 'paused' }),
          ],
          queuedTasks: 4,
        }),
        [],
      );
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.activeGoalsCount()).toBe(2);
      expect(component.lastActionMessage()).toBe('Backend action');
      expect(component.headerSub()).toBe(
        'Core Ops · Autopilot AN · 2 aktive Goals · 4 wartende Tickets',
      );

      component.lastTickMessage.set('Fresh tick message');
      expect(component.lastActionMessage()).toBe('Fresh tick message');

      component.statusFilter.set('paused');
      expect(component.filteredGoals().map((g) => g.id)).toEqual(['g3']);

      component.autopilot.update((cfg) => ({ ...cfg, enabled: false }));
      expect(component.headerSub()).toBe(
        'Core Ops · Autopilot AUS · 2 aktive Goals · 4 wartende Tickets',
      );
    });

    it('computes isCreateGoalOpen and toggles panel according to goal count', async () => {
      await mountWithWorkspace(
        makeSnapshot({
          goals: [makeGoal({ id: 'g1', title: 'Existing Goal', status: 'draft' })],
        }),
      );

      expect(component.isCreateGoalOpen()).toBe(false);

      component.toggleCreateGoal();
      expect(component.showCreateGoal()).toBe(true);
      expect(component.isCreateGoalOpen()).toBe(true);

      component.toggleCreateGoal();
      expect(component.showCreateGoal()).toBe(false);
      expect(component.isCreateGoalOpen()).toBe(false);

      component.goals.set([]);
      expect(component.isCreateGoalOpen()).toBe(true);

      component.loading.set(true);
      expect(component.isCreateGoalOpen()).toBe(false);

      component.toggleCreateGoal();
      expect(component.showCreateGoal()).toBe(true);
      expect(component.isCreateGoalOpen()).toBe(true);
    });
  });

  describe('goal creation and autopilot actions', () => {
    it('rejects goal creation with empty title without issuing an HTTP request', async () => {
      await mountWithWorkspace(makeSnapshot({ goals: [] }));

      component.patchGoalDraft({ title: '   ' });
      await component.createGoal();

      expect(mockToast.error).toHaveBeenCalledWith('Bitte einen Goal-Titel angeben.');
      httpMock.expectNone('/api/workspaces/ws-1/goals');
    });

    it('creates a goal with parsed protected branches, resets draft, and reloads silently', async () => {
      await mountWithWorkspace(
        makeSnapshot({
          autopilot: makeAutopilotConfig({
            autoPRDraft: true,
            useWorktrees: true,
            enableVerifier: true,
            maxVerifierFixLoops: 2,
            autoPlan: false,
            pauseOnFailure: true,
          }),
          goals: [],
        }),
      );

      component.showCreateGoal.set(true);
      component.patchGoalDraft({
        title: '  Billing v2  ',
        description: '  Multi-repo upgrade  ',
        targetReleaseTag: '  v2.4.0  ',
        protectedBranches: 'main, release, ',
        autoMergeToDevelop: true,
        autoMergeTargetBranch: 'develop',
      });

      const createPromise = component.createGoal();
      const createReq = httpMock.expectOne('/api/workspaces/ws-1/goals');
      expect(createReq.request.method).toBe('POST');
      const sentBody = createReq.request.body as CreateGoalRequest;
      expect(sentBody).toMatchObject({
        title: 'Billing v2',
        description: 'Multi-repo upgrade',
        priority: 'high',
        targetReleaseTag: 'v2.4.0',
        autoDecompose: 'instant',
        autoStart: true,
        autoCreatePRs: true,
        autoPRDraft: true,
        autoMergeToDevelop: true,
        autoMergeTargetBranch: 'develop',
        protectedBranches: ['main', 'release'],
        useWorktrees: true,
        enableVerifier: true,
        maxVerifierFixLoops: 2,
        autoPlan: false,
        stopOnFailure: true,
      });

      const createdGoal = makeGoal({ id: 'goal-new', title: 'Billing v2', status: 'active' });
      const response: CreateGoalResponse = { goal: createdGoal, tasks: [] };
      createReq.flush(response);

      await flushMicrotasks();
      flushLoadRequests('ws-1', makeSnapshot({ goals: [createdGoal] }), []);
      await createPromise;
      fixture?.detectChanges();

      expect(component.goalDraft().title).toBe('');
      expect(component.goalDraft().description).toBe('');
      expect(component.goalDraft().targetReleaseTag).toBe('');
      expect(component.showCreateGoal()).toBe(false);
      expect(component.goals()).toEqual([createdGoal]);
      expect(mockToast.success).toHaveBeenCalledWith('Goal „Billing v2“ erstellt.');
    });

    it('updates autopilot enabled state and executes a manual tick', async () => {
      await mountWithWorkspace(
        makeSnapshot({
          autopilot: makeAutopilotConfig({ enabled: false }),
          goals: [makeGoal({ id: 'g1', status: 'active' })],
        }),
      );

      const togglePromise = component.toggleAutopilot(true);
      const putReq = httpMock.expectOne('/api/workspaces/ws-1/autopilot');
      expect(putReq.request.method).toBe('PUT');
      expect(putReq.request.body).toEqual({ enabled: true });
      putReq.flush({ autopilot: makeAutopilotConfig({ enabled: true }) });
      await togglePromise;

      expect(component.autopilot().enabled).toBe(true);
      expect(mockToast.success).toHaveBeenCalledWith('Autopilot aktiviert.');

      const tickPromise = component.runTick();
      const tickReq = httpMock.expectOne('/api/workspaces/ws-1/autopilot/tick');
      expect(tickReq.request.method).toBe('POST');
      expect(tickReq.request.body).toEqual({});
      const tickResult: TickResult = {
        workspaceId: 'ws-1',
        started: ['task-1'],
        runIds: ['run-1'],
        activeRuns: 1,
        queuedTasks: 2,
        message: '1 Pipeline gestartet.',
      };
      tickReq.flush(tickResult);

      await flushMicrotasks();
      flushLoadRequests(
        'ws-1',
        makeSnapshot({
          autopilot: makeAutopilotConfig({ enabled: true }),
          goals: [makeGoal({ id: 'g1', status: 'active' })],
          activeRuns: 1,
          queuedTasks: 2,
        }),
        [],
      );
      await tickPromise;

      expect(component.activeRuns()).toBe(1);
      expect(component.queuedTasks()).toBe(2);
      expect(component.lastTickMessage()).toBe('1 Pipeline gestartet.');
      expect(component.lastActionMessage()).toBe('1 Pipeline gestartet.');
      expect(mockToast.success).toHaveBeenCalledWith('1 Pipeline gestartet.');
    });
  });
});
