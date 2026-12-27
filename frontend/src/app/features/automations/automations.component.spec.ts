import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { of } from 'rxjs';
import type { Observable } from 'rxjs';
import { ZDialog, ZToast } from 'zenit-ui';
import type { AgentFile, BusEvent, ProjectScript, Workspace } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { AutomationsComponent } from './automations.component';
import { AUTOMATION_PRESETS } from './automations-ui.util';
import type {
  AutomationCreatePayload,
  AutomationPatchPayload,
  ExtendedScheduledTask,
} from './automations-ui.util';

interface ToastMock {
  success: ReturnType<typeof vi.fn<(text: string) => number>>;
  error: ReturnType<typeof vi.fn<(text: string) => number>>;
  info: ReturnType<typeof vi.fn<(text: string) => number>>;
}

interface DialogMock {
  confirm: ReturnType<typeof vi.fn<() => Observable<boolean>>>;
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: '/repo/zenit-ops',
    group: 'platform',
    defaultProvider: 'claude-code',
    createdAt: '2026-12-01T00:00:00Z',
    hasHarness: true,
    hasClaudeDir: true,
    layers: [
      {
        id: 'backend',
        name: 'Backend',
        path: '/repo/zenit-ops/backend',
        triggers: ['api'],
        canRequest: [],
        requireApproval: false,
        maxHops: 2,
      },
    ],
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeTask(overrides: Partial<ExtendedScheduledTask> = {}): ExtendedScheduledTask {
  return {
    id: 'task-1',
    workspaceId: 'ws-1',
    name: 'Graph Refresh',
    kind: 'graph_refresh',
    intervalMinutes: 60,
    enabled: true,
    runCount: 2,
    createdAt: '2026-12-01T10:00:00Z',
    ...overrides,
  };
}

function makeScript(overrides: Partial<ProjectScript> = {}): ProjectScript {
  return {
    id: 'npm:test',
    layerId: 'backend',
    layerName: 'Backend',
    repoPath: '/repo/zenit-ops',
    source: 'npm',
    name: 'test',
    command: 'npm test',
    ...overrides,
  };
}

function makeAgent(overrides: Partial<AgentFile> = {}): AgentFile {
  return {
    name: 'qa-bot.md',
    path: '.agent/agents/qa-bot.md',
    content: '# QA Bot',
    spec: {
      id: 'qa-bot',
      title: 'QA Bot',
    },
    ...overrides,
  };
}

function makeEvent(overrides: Partial<BusEvent> = {}): BusEvent {
  return {
    id: 'ev-1',
    timestamp: '2026-12-01T10:05:00Z',
    workspaceId: 'ws-1',
    provider: 'system',
    agentName: 'planner',
    type: 'stdout',
    message: 'heartbeat',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 8; i += 1) {
    await Promise.resolve();
  }
}

describe('AutomationsComponent', () => {
  let fixture: ComponentFixture<AutomationsComponent>;
  let component: AutomationsComponent;
  let state: WorkstationStateService;
  let httpMock: HttpTestingController;
  let toastMock: ToastMock;
  let dialogMock: DialogMock;

  beforeEach(() => {
    localStorage.clear();
    toastMock = {
      success: vi.fn((_text: string): number => 1),
      error: vi.fn((_text: string): number => 2),
      info: vi.fn((_text: string): number => 3),
    };
    dialogMock = {
      confirm: vi.fn((): Observable<boolean> => of(true)),
    };

    TestBed.configureTestingModule({
      imports: [AutomationsComponent],
      providers: [
        provideRouter([]),
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ZToast, useValue: toastMock },
        { provide: ZDialog, useValue: dialogMock },
      ],
    });

    fixture = TestBed.createComponent(AutomationsComponent);
    component = fixture.componentInstance;
    state = TestBed.inject(WorkstationStateService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    fixture.destroy();
    httpMock.verify();
    localStorage.clear();
  });

  function flushWorkspaceLoads(
    workspaceId: string,
    payload: {
      schedules?: ExtendedScheduledTask[];
      scripts?: ProjectScript[];
      agents?: AgentFile[];
    } = {},
  ): void {
    const encoded = encodeURIComponent(workspaceId);
    const automationsReq = httpMock.expectOne(`/api/workspaces/${encoded}/automations`);
    expect(automationsReq.request.method).toBe('GET');
    automationsReq.flush({ schedules: payload.schedules ?? [] });

    const scriptsReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/scripts`);
    expect(scriptsReq.request.method).toBe('GET');
    scriptsReq.flush({ scripts: payload.scripts ?? [] });

    const agentsReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/agents`);
    expect(agentsReq.request.method).toBe('GET');
    agentsReq.flush({ agents: payload.agents ?? [] });
  }

  async function selectWorkspaceAndFlush(
    workspace: Workspace,
    payload: {
      schedules?: ExtendedScheduledTask[];
      scripts?: ProjectScript[];
      agents?: AgentFile[];
    } = {},
  ): Promise<void> {
    state.workspaces.set([workspace]);
    state.selectedWorkspaceId.set(workspace.id);
    fixture.detectChanges();
    flushWorkspaceLoads(workspace.id, payload);
    await flushMicrotasks();
    fixture.detectChanges();
  }

  it('creates with default signal state', () => {
    fixture.detectChanges();

    expect(component).toBeTruthy();
    expect(component.schedules()).toEqual([]);
    expect(component.projectScripts()).toEqual([]);
    expect(component.subagents()).toEqual([]);
    expect(component.loading()).toBe(false);
    expect(component.loadError()).toBe('');
    expect(component.formError()).toBe('');
    expect(component.editError()).toBe('');
    expect(component.createResetToken()).toBe(0);
    expect(component.creatingPresetId()).toBe('');
    expect(component.creatingCustom()).toBe(false);
    expect(component.editingId()).toBe('');
    expect(component.savingEdit()).toBe(false);
    expect(component.togglingId()).toBe('');
    expect(component.runningId()).toBe('');
    expect(component.deletingId()).toBe('');
    expect(component.testEventName()).toBe('deploy.succeeded');
    expect(component.triggeringEvent()).toBe(false);
    expect(component.testingWebhook()).toBe(false);
    expect(component.expandedHistory()).toEqual({});
    expect(component.enabledCount()).toBe(0);
    expect(component.eventDrivenCount()).toBe(0);
    expect(component.workflowChains()).toEqual([]);
  });

  it('renders the empty project state without HTTP calls when no workspace is selected', () => {
    fixture.detectChanges();

    const host = fixture.nativeElement as HTMLElement;
    expect(host.textContent).toContain('Kein Projekt ausgewählt');
    expect(host.textContent).toContain('Wähle zuerst ein Projekt aus');
    expect(host.querySelector('a[href="/setup"]')).not.toBeNull();
  });

  it('loads workspace options and renders the empty automations state', async () => {
    const script = makeScript();
    const agent = makeAgent();

    await selectWorkspaceAndFlush(makeWorkspace(), {
      schedules: [],
      scripts: [script],
      agents: [agent],
    });

    const host = fixture.nativeElement as HTMLElement;
    expect(component.loading()).toBe(false);
    expect(component.loadError()).toBe('');
    expect(component.schedules()).toEqual([]);
    expect(component.projectScripts()).toEqual([script]);
    expect(component.subagents()).toEqual([agent]);
    expect(host.textContent).toContain('Noch keine Automationen eingerichtet');
  });

  it('loads populated schedules, tolerates auxiliary failures, and renders summary badges', async () => {
    const ws = makeWorkspace();
    const t1 = makeTask({
      id: 't1',
      name: 'Build Chain',
      enabled: true,
      triggerEvent: 'pipeline.completed',
    });
    const t2 = makeTask({
      id: 't2',
      name: 'Nightly Audit',
      enabled: false,
      kind: 'repo_audit',
    });

    state.workspaces.set([ws]);
    state.selectedWorkspaceId.set(ws.id);
    fixture.detectChanges();

    httpMock.expectOne('/api/workspaces/ws-1/automations').flush({ schedules: [t1, t2] });
    httpMock
      .expectOne('/api/workspaces/ws-1/scripts')
      .flush({ error: 'scripts unavailable' }, { status: 500, statusText: 'Server Error' });
    httpMock
      .expectOne('/api/workspaces/ws-1/agents')
      .flush({ error: 'agents unavailable' }, { status: 500, statusText: 'Server Error' });

    await flushMicrotasks();
    fixture.detectChanges();

    const host = fixture.nativeElement as HTMLElement;
    expect(component.loadError()).toBe('');
    expect(component.schedules()).toEqual([t1, t2]);
    expect(component.projectScripts()).toEqual([]);
    expect(component.subagents()).toEqual([]);
    expect(host.textContent).toContain('1 aktiv');
    expect(host.textContent).toContain('1 Event-Trigger');
    expect(host.textContent).toContain('2 gesamt');
    expect(host.textContent).toContain('Build Chain');
    expect(host.textContent).toContain('Nightly Audit');
  });

  it('sets loadError on failure and clears transient state when switching or clearing workspace', async () => {
    const ws1 = makeWorkspace({ id: 'ws-1', name: 'Workspace One' });
    const ws2 = makeWorkspace({ id: 'ws-2', name: 'Workspace Two' });

    state.workspaces.set([ws1, ws2]);
    state.selectedWorkspaceId.set(ws1.id);
    fixture.detectChanges();

    httpMock
      .expectOne('/api/workspaces/ws-1/automations')
      .flush({ error: 'backend down' }, { status: 500, statusText: 'Server Error' });
    httpMock.expectOne('/api/workspaces/ws-1/scripts').flush({ scripts: [makeScript()] });
    httpMock.expectOne('/api/workspaces/ws-1/agents').flush({ agents: [makeAgent()] });

    await flushMicrotasks();
    fixture.detectChanges();

    expect(component.loading()).toBe(false);
    expect(component.loadError()).toContain('backend down');
    expect((fixture.nativeElement as HTMLElement).textContent).toContain(
      'Automationen konnten nicht geladen werden',
    );

    component.formError.set('form problem');
    component.editError.set('edit problem');
    component.editingId.set('task-1');
    component.setHistoryOpen('task-1', true);

    state.selectedWorkspaceId.set(ws2.id);
    fixture.detectChanges();

    expect(component.loadError()).toBe('');
    expect(component.formError()).toBe('');
    expect(component.editError()).toBe('');
    expect(component.editingId()).toBe('');
    expect(component.isHistoryOpen('task-1')).toBe(false);

    flushWorkspaceLoads(ws2.id, { schedules: [makeTask({ id: 't-ws2', workspaceId: ws2.id })] });
    await flushMicrotasks();
    fixture.detectChanges();

    expect(component.schedules().map((s) => s.id)).toEqual(['t-ws2']);

    state.workspaces.set([]);
    fixture.detectChanges();

    expect(component.schedules()).toEqual([]);
    expect(component.projectScripts()).toEqual([]);
    expect(component.subagents()).toEqual([]);
  });

  it('computes enabledCount, eventDrivenCount, and workflowChains reactively', () => {
    fixture.detectChanges();

    const triggerTask = makeTask({
      id: 't1',
      name: 'Deploy Hook',
      enabled: true,
      triggerEvent: 'deploy.succeeded',
      onSuccessTaskId: 't2',
      onFailureTaskId: 't3',
      notifyWebhookUrl: 'https://hooks.example.test/ops',
    });
    const followTask = makeTask({
      id: 't2',
      name: 'Smoke Test',
      enabled: true,
      triggerEvent: '   ' as '' | 'pipeline.completed' | 'deploy.succeeded' | 'deploy.failed',
    });
    const fallbackTask = makeTask({
      id: 't3',
      name: 'Rollback',
      enabled: false,
    });

    component.schedules.set([triggerTask, followTask, fallbackTask]);

    expect(component.enabledCount()).toBe(2);
    expect(component.eventDrivenCount()).toBe(1);

    const chains = component.workflowChains();
    expect(chains).toHaveLength(1);
    expect(chains[0].root.id).toBe('t1');
    expect(chains[0].steps.map((s) => s.id)).toEqual(['t1', 't2']);
    expect(chains[0].failureTargets).toEqual(['Rollback']);
    expect(chains[0].hasWebhookAlert).toBe(true);
  });

  it('toggles edit state, per-task history expansion, and enabled status', async () => {
    const task = makeTask({ id: 't1', name: 'Graph Refresh', enabled: true });
    const otherTask = makeTask({ id: 't2', name: 'Audit', enabled: true });
    await selectWorkspaceAndFlush(makeWorkspace(), { schedules: [task, otherTask] });

    component.editError.set('stale error');
    component.startEdit(task);
    expect(component.editingId()).toBe('t1');
    expect(component.editError()).toBe('');

    component.editError.set('validation error');
    component.cancelEdit();
    expect(component.editingId()).toBe('');
    expect(component.editError()).toBe('');

    expect(component.isHistoryOpen('t1')).toBe(false);
    component.setHistoryOpen('t1', true);
    expect(component.isHistoryOpen('t1')).toBe(true);
    expect(component.isHistoryOpen('t2')).toBe(false);
    component.setHistoryOpen('t1', false);
    expect(component.isHistoryOpen('t1')).toBe(false);

    const updated = { ...task, enabled: false };
    const togglePromise = component.toggleTaskEnabled(task, false);
    expect(component.togglingId()).toBe('t1');

    const req = httpMock.expectOne('/api/workspaces/ws-1/automations/t1');
    expect(req.request.method).toBe('PUT');
    expect(req.request.body).toEqual({ enabled: false });
    req.flush({ schedule: updated });

    await togglePromise;
    expect(component.togglingId()).toBe('');
    expect(component.schedules().find((s) => s.id === 't1')?.enabled).toBe(false);
    expect(component.enabledCount()).toBe(1);
    expect(toastMock.success).toHaveBeenCalledTimes(1);

    const failPromise = component.toggleTaskEnabled(updated, true);
    httpMock
      .expectOne('/api/workspaces/ws-1/automations/t1')
      .flush({ error: 'toggle failed' }, { status: 500, statusText: 'Server Error' });
    await failPromise;

    expect(component.togglingId()).toBe('');
    expect(toastMock.error).toHaveBeenCalledTimes(1);
  });

  it('activates presets and creates custom automations with error handling', async () => {
    await selectWorkspaceAndFlush(makeWorkspace(), { schedules: [] });

    const preset = AUTOMATION_PRESETS[0];
    const presetTask = makeTask({ id: 'preset-1', name: preset.name, kind: preset.kind });
    const presetPromise = component.activatePreset(preset);
    expect(component.creatingPresetId()).toBe(preset.id);

    const presetReq = httpMock.expectOne('/api/workspaces/ws-1/automations');
    expect(presetReq.request.method).toBe('POST');
    expect(presetReq.request.body).toMatchObject({
      name: preset.name,
      kind: preset.kind,
      intervalMinutes: preset.intervalMinutes,
      enabled: true,
    });
    presetReq.flush({ schedule: presetTask });

    await presetPromise;
    expect(component.creatingPresetId()).toBe('');
    expect(component.schedules().map((s) => s.id)).toEqual(['preset-1']);
    expect(toastMock.success).toHaveBeenCalledTimes(1);

    const customPayload: AutomationCreatePayload = {
      name: 'Security Check',
      kind: 'custom_prompt',
      intervalMinutes: 120,
      enabled: true,
      prompt: 'Check auth guards',
    };
    const customTask = makeTask({
      id: 'custom-1',
      name: customPayload.name,
      kind: customPayload.kind,
      intervalMinutes: customPayload.intervalMinutes,
      prompt: customPayload.prompt,
    });

    const createPromise = component.createCustomAutomation(customPayload);
    expect(component.creatingCustom()).toBe(true);

    const createReq = httpMock.expectOne('/api/workspaces/ws-1/automations');
    expect(createReq.request.method).toBe('POST');
    expect(createReq.request.body).toEqual(customPayload);
    createReq.flush({ schedule: customTask });

    await createPromise;
    expect(component.creatingCustom()).toBe(false);
    expect(component.createResetToken()).toBe(1);
    expect(component.schedules().map((s) => s.id)).toEqual(['custom-1', 'preset-1']);
    expect(toastMock.success).toHaveBeenCalledTimes(2);

    const errPromise = component.createCustomAutomation(customPayload);
    httpMock
      .expectOne('/api/workspaces/ws-1/automations')
      .flush({ error: 'invalid schedule' }, { status: 400, statusText: 'Bad Request' });

    await errPromise;
    expect(component.creatingCustom()).toBe(false);
    expect(component.createResetToken()).toBe(1);
    expect(component.formError()).toContain('invalid schedule');
    expect(toastMock.error).toHaveBeenCalledTimes(1);
  });

  it('saves edits, runs tasks now, and respects delete confirmation', async () => {
    const task = makeTask({ id: 't1', name: 'Initial Name' });
    await selectWorkspaceAndFlush(makeWorkspace(), { schedules: [task] });

    component.startEdit(task);
    const patch: AutomationPatchPayload = { name: 'Renamed Task', intervalMinutes: 30 };
    const renamed: ExtendedScheduledTask = { ...task, name: 'Renamed Task', intervalMinutes: 30 };

    const editErrPromise = component.saveEdit(task, patch);
    expect(component.savingEdit()).toBe(true);
    httpMock
      .expectOne('/api/workspaces/ws-1/automations/t1')
      .flush({ error: 'save failed' }, { status: 422, statusText: 'Unprocessable Entity' });
    await editErrPromise;

    expect(component.savingEdit()).toBe(false);
    expect(component.editingId()).toBe('t1');
    expect(component.editError()).toContain('save failed');

    const savePromise = component.saveEdit(task, patch);
    const saveReq = httpMock.expectOne('/api/workspaces/ws-1/automations/t1');
    expect(saveReq.request.method).toBe('PUT');
    expect(saveReq.request.body).toEqual(patch);
    saveReq.flush({ schedule: renamed });
    await savePromise;

    expect(component.savingEdit()).toBe(false);
    expect(component.editingId()).toBe('');
    expect(component.editError()).toBe('');
    expect(component.schedules()[0].name).toBe('Renamed Task');

    const runOkPromise = component.runNow(renamed);
    expect(component.runningId()).toBe('t1');
    const runReq = httpMock.expectOne('/api/workspaces/ws-1/automations/t1/run');
    expect(runReq.request.method).toBe('POST');
    expect(runReq.request.body).toEqual({});
    runReq.flush({ schedule: { ...renamed, lastStatus: 'ok', runCount: 3 } });
    await runOkPromise;

    expect(component.runningId()).toBe('');
    expect(component.schedules()[0].lastStatus).toBe('ok');
    expect(toastMock.success).toHaveBeenCalledTimes(2);

    const runErrPromise = component.runNow(renamed);
    httpMock
      .expectOne('/api/workspaces/ws-1/automations/t1/run')
      .flush({ schedule: { ...renamed, lastStatus: 'error', runCount: 4 } });
    await runErrPromise;
    expect(toastMock.error).toHaveBeenCalledTimes(2);

    dialogMock.confirm.mockReturnValueOnce(of(false));
    await component.deleteTask(renamed);
    httpMock.expectNone('/api/workspaces/ws-1/automations/t1');
    expect(component.schedules()).toHaveLength(1);

    component.startEdit(renamed);
    dialogMock.confirm.mockReturnValueOnce(of(true));
    const deletePromise = component.deleteTask(renamed);
    await flushMicrotasks();

    const deleteReq = httpMock.expectOne('/api/workspaces/ws-1/automations/t1');
    expect(deleteReq.request.method).toBe('DELETE');
    deleteReq.flush({ deleted: 't1' });
    await deletePromise;

    expect(component.deletingId()).toBe('');
    expect(component.editingId()).toBe('');
    expect(component.schedules()).toEqual([]);
    expect(toastMock.success).toHaveBeenCalledTimes(3);
  });

  it('tests webhook URLs and triggers events with delayed reload', async () => {
    vi.useFakeTimers();
    try {
      await selectWorkspaceAndFlush(makeWorkspace(), { schedules: [] });

      await component.testWebhookUrl({ url: '   ', name: 'Ignored' });
      httpMock.expectNone('/api/workspaces/ws-1/automations/test-webhook');

      const okWebhookPromise = component.testWebhookUrl({
        url: ' https://hooks.example.test/ok ',
        name: ' Deploy Hook ',
      });
      expect(component.testingWebhook()).toBe(true);
      const okReq = httpMock.expectOne('/api/workspaces/ws-1/automations/test-webhook');
      expect(okReq.request.method).toBe('POST');
      expect(okReq.request.body).toEqual({
        url: 'https://hooks.example.test/ok',
        name: 'Deploy Hook',
      });
      okReq.flush({ ok: true, statusCode: 204, durationMs: 42 });
      await okWebhookPromise;

      expect(component.testingWebhook()).toBe(false);
      expect(toastMock.success).toHaveBeenCalledTimes(1);

      const failWebhookPromise = component.testWebhookUrl({
        url: 'https://hooks.example.test/fail',
      });
      httpMock
        .expectOne('/api/workspaces/ws-1/automations/test-webhook')
        .flush({ ok: false, statusCode: 502, error: 'bad gateway' });
      await failWebhookPromise;
      expect(toastMock.error).toHaveBeenCalledTimes(1);

      const idleTriggerPromise = component.triggerTestEvent();
      const idleReq = httpMock.expectOne('/api/workspaces/ws-1/automations/trigger');
      expect(idleReq.request.method).toBe('POST');
      expect(idleReq.request.body).toEqual({ event: 'deploy.succeeded' });
      idleReq.flush({ event: 'deploy.succeeded', dispatched: 0 });
      await idleTriggerPromise;
      expect(toastMock.info).toHaveBeenCalledTimes(1);

      component.testEventName.set('pipeline.completed');
      const activeTriggerPromise = component.triggerTestEvent();
      expect(component.triggeringEvent()).toBe(true);
      const activeReq = httpMock.expectOne('/api/workspaces/ws-1/automations/trigger');
      expect(activeReq.request.body).toEqual({ event: 'pipeline.completed' });
      activeReq.flush({ event: 'pipeline.completed', dispatched: 2 });
      await activeTriggerPromise;

      expect(component.triggeringEvent()).toBe(false);
      expect(toastMock.success).toHaveBeenCalledTimes(2);

      vi.advanceTimersByTime(1199);
      httpMock.expectNone('/api/workspaces/ws-1/automations');

      vi.advanceTimersByTime(1);
      const reloadReq = httpMock.expectOne('/api/workspaces/ws-1/automations');
      expect(reloadReq.request.method).toBe('GET');
      reloadReq.flush({ schedules: [makeTask({ id: 'after-trigger' })] });
      await flushMicrotasks();

      expect(component.schedules().map((s) => s.id)).toEqual(['after-trigger']);
    } finally {
      vi.useRealTimers();
    }
  });

  it('reloads schedules only for scheduler bus events after debounce', async () => {
    vi.useFakeTimers();
    try {
      await selectWorkspaceAndFlush(makeWorkspace(), { schedules: [makeTask({ id: 'initial' })] });

      state.eventsByWorkspace.set({
        'ws-1': [makeEvent({ id: 'ev-1', agentName: 'planner', type: 'stdout' })],
      });
      fixture.detectChanges();
      vi.advanceTimersByTime(500);
      httpMock.expectNone('/api/workspaces/ws-1/automations');

      state.eventsByWorkspace.set({
        'ws-1': [
          makeEvent({ id: 'ev-1', agentName: 'planner', type: 'stdout' }),
          makeEvent({ id: 'ev-2', agentName: 'scheduler', type: 'task' }),
        ],
      });
      fixture.detectChanges();

      vi.advanceTimersByTime(349);
      httpMock.expectNone('/api/workspaces/ws-1/automations');

      vi.advanceTimersByTime(1);
      const reloadReq = httpMock.expectOne('/api/workspaces/ws-1/automations');
      expect(reloadReq.request.method).toBe('GET');
      reloadReq.flush({ schedules: [makeTask({ id: 'reloaded' })] });
      await flushMicrotasks();

      expect(component.schedules().map((s) => s.id)).toEqual(['reloaded']);
    } finally {
      vi.useRealTimers();
    }
  });
});
