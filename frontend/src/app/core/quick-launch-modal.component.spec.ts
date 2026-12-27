import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { computed, signal } from '@angular/core';
import type { Signal, WritableSignal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { Router } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type { ZToastOptions } from 'zenit-ui';
import type { LayerConfig, PipelineRun, SavedTemplate, Workspace } from './models';
import { QuickLaunchModalComponent } from './quick-launch-modal.component';
import { WorkstationStateService } from './stream.service';

interface MockWorkstationStateService {
  workspaces: WritableSignal<Workspace[]>;
  selectedWorkspaceId: WritableSignal<string>;
  activeProvider: WritableSignal<string>;
  selectedWorkspace: Signal<Workspace | null>;
  selectedWorkspaceIdResolved: Signal<string>;
  selectWorkspace: ReturnType<typeof vi.fn<(id: string, syncUrl?: boolean) => void>>;
  upsertPipelineRun: ReturnType<typeof vi.fn<(run: PipelineRun) => void>>;
  refreshWorkspaces: ReturnType<typeof vi.fn<() => Promise<void>>>;
}

interface MockRouter {
  navigateByUrl: ReturnType<typeof vi.fn<(url: string) => Promise<boolean>>>;
}

interface MockToast {
  success: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  error: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'backend',
    name: 'Backend',
    path: '/srv/backend',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 3,
    ...overrides,
  };
}

function makeWorkspace(id: string, name: string, overrides: Partial<Workspace> = {}): Workspace {
  return {
    id,
    name,
    path: `/srv/${id}`,
    group: 'Core',
    defaultProvider: 'claude-code',
    createdAt: '2026-12-27T09:00:00.000Z',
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

function makeTemplate(overrides: Partial<SavedTemplate> = {}): SavedTemplate {
  return {
    id: 'tpl-1',
    kind: 'prompt',
    title: 'Code-Review',
    prompt: 'Prüfe Fehlerbehandlung',
    ...overrides,
  };
}

function makePipelineRun(overrides: Partial<PipelineRun> = {}): PipelineRun {
  return {
    id: 'run-1',
    workspaceId: 'ws-1',
    ticket: 'Audit-Log Endpunkt ergänzen',
    startLayer: 'steuerer',
    status: 'RUNNING',
    useWorktrees: true,
    autoPlan: true,
    hopCount: 0,
    maxHops: 4,
    autoRetry: true,
    createdAt: '2026-12-27T12:00:00.000Z',
    updatedAt: '2026-12-27T12:00:00.000Z',
    layerOrder: ['steuerer', 'backend'],
    layers: {},
    history: [],
    ...overrides,
  };
}

function inputEvent(target: HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement): Event {
  return { target } as unknown as Event;
}

function makeTextInput(value: string): HTMLInputElement {
  const el = document.createElement('input');
  el.value = value;
  return el;
}

function makeTextarea(value: string): HTMLTextAreaElement {
  const el = document.createElement('textarea');
  el.value = value;
  return el;
}

function makeSelect(value: string): HTMLSelectElement {
  const el = document.createElement('select');
  const opt = document.createElement('option');
  opt.value = value;
  opt.selected = true;
  el.appendChild(opt);
  el.value = value;
  return el;
}

async function flushMicrotasks(): Promise<void> {
  await Promise.resolve();
  await Promise.resolve();
}

describe('QuickLaunchModalComponent', () => {
  let fixture: ComponentFixture<QuickLaunchModalComponent>;
  let component: QuickLaunchModalComponent;
  let httpMock: HttpTestingController;
  let stateMock: MockWorkstationStateService;
  let routerMock: MockRouter;
  let toastMock: MockToast;

  const hubLayer = makeLayer({ id: 'steuerer', name: 'Steuerer', role: 'orchestrator' });
  const backendLayer = makeLayer({ id: 'backend', name: 'Backend', role: 'service' });
  const frontendLayer = makeLayer({ id: 'frontend', name: 'Frontend', role: 'ui' });
  const wsOne = makeWorkspace('ws-1', 'Alpha', {
    layers: [backendLayer, hubLayer, frontendLayer],
  });
  const wsTwo = makeWorkspace('ws-2', 'Beta', {
    group: 'Infra',
    layers: [frontendLayer],
  });
  const wsNoLayers = makeWorkspace('ws-empty', 'Ohne Ebenen', { layers: [] });

  function host(): HTMLElement {
    return fixture.nativeElement as HTMLElement;
  }

  function flushTemplatesRequest(
    workspaceId: string | undefined,
    templates: SavedTemplate[] = [],
  ): void {
    const expectedUrl = workspaceId
      ? `/api/templates?workspaceId=${encodeURIComponent(workspaceId)}`
      : '/api/templates';
    const req = httpMock.expectOne(expectedUrl);
    expect(req.request.method).toBe('GET');
    req.flush({ templates });
  }

  function openModal(tab?: 'pipeline' | 'prompt' | 'task', templates: SavedTemplate[] = []): void {
    component.open(tab);
    flushTemplatesRequest(stateMock.selectedWorkspaceIdResolved() || undefined, templates);
    fixture.detectChanges();
  }

  function createStateMock(
    initialWorkspaces: Workspace[] = [wsOne, wsTwo],
    initialSelectedId = 'ws-1',
  ): MockWorkstationStateService {
    const workspaces = signal<Workspace[]>(initialWorkspaces);
    const selectedWorkspaceId = signal<string>(initialSelectedId);
    const activeProvider = signal<string>('claude-code');
    const selectedWorkspace = computed<Workspace | null>(() => {
      const list = workspaces();
      if (list.length === 0) return null;
      const id = selectedWorkspaceId();
      return list.find((w) => w.id === id) ?? list[0];
    });
    const selectedWorkspaceIdResolved = computed<string>(() => selectedWorkspace()?.id ?? '');

    return {
      workspaces,
      selectedWorkspaceId,
      activeProvider,
      selectedWorkspace,
      selectedWorkspaceIdResolved,
      selectWorkspace: vi.fn<(id: string, syncUrl?: boolean) => void>((id: string) => {
        selectedWorkspaceId.set(id);
      }),
      upsertPipelineRun: vi.fn<(run: PipelineRun) => void>(),
      refreshWorkspaces: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
    };
  }

  beforeEach(async () => {
    stateMock = createStateMock();
    routerMock = {
      navigateByUrl: vi.fn<(url: string) => Promise<boolean>>().mockResolvedValue(true),
    };
    toastMock = {
      success: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(1),
      error: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(2),
    };

    await TestBed.configureTestingModule({
      imports: [QuickLaunchModalComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: WorkstationStateService, useValue: stateMock },
        { provide: Router, useValue: routerMock },
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(QuickLaunchModalComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  });

  afterEach(() => {
    httpMock.verify();
    fixture.destroy();
    TestBed.resetTestingModule();
    vi.restoreAllMocks();
  });

  describe('open, close, toggle, and keyboard dismissal', () => {
    it('starts closed with no dialog rendered', () => {
      expect(component.isOpen()).toBe(false);
      expect(component.activeTab()).toBe('pipeline');
      expect(host().querySelector('[role="dialog"]')).toBeNull();
    });

    it('opens, emits opened, syncs workspace defaults, loads templates, and renders dialog', async () => {
      const openedSpy = vi.fn<() => void>();
      component.opened.subscribe(openedSpy);
      component.errorMsg.set('alter Fehler');
      component.saveTemplateOpen.set(true);
      component.templateName.set('Entwurf');

      const tpl = makeTemplate({ id: 'tpl-pipe', kind: 'pipeline_preset', title: 'Preset' });
      openModal(undefined, [tpl]);
      await flushMicrotasks();

      const dialog = host().querySelector<HTMLElement>('[role="dialog"]');
      expect(openedSpy).toHaveBeenCalledTimes(1);
      expect(component.isOpen()).toBe(true);
      expect(component.selectedWsId()).toBe('ws-1');
      expect(component.startLayer()).toBe('steuerer');
      expect(component.errorMsg()).toBe('');
      expect(component.saveTemplateOpen()).toBe(false);
      expect(component.templateName()).toBe('');
      expect(component.templates()).toEqual([tpl]);
      expect(dialog).not.toBeNull();
      expect(dialog?.getAttribute('aria-modal')).toBe('true');
      expect(host().querySelector('#ql-dialog-title')?.textContent?.trim()).toBe('Schnellstart');
    });

    it('opens directly on the requested tab and focuses that tab input', async () => {
      openModal('prompt');
      await flushMicrotasks();
      expect(component.activeTab()).toBe('prompt');
      expect(document.activeElement?.id).toBe('ql-prompt-input');

      component.close();
      fixture.detectChanges();

      openModal('task');
      await flushMicrotasks();
      expect(component.activeTab()).toBe('task');
      expect(document.activeElement?.id).toBe('ql-task-title');
    });

    it('closes and resets transient error and template-save state', () => {
      openModal('pipeline');
      component.errorMsg.set('Fehlertext');
      component.saveTemplateOpen.set(true);
      component.templateName.set('Mein Preset');

      component.close();
      fixture.detectChanges();

      expect(component.isOpen()).toBe(false);
      expect(component.errorMsg()).toBe('');
      expect(component.saveTemplateOpen()).toBe(false);
      expect(component.templateName()).toBe('');
      expect(host().querySelector('[role="dialog"]')).toBeNull();
    });

    it('toggles between open and closed and emits opened only when opening', () => {
      const openedSpy = vi.fn<() => void>();
      component.opened.subscribe(openedSpy);

      component.toggle();
      flushTemplatesRequest('ws-1');
      fixture.detectChanges();
      expect(component.isOpen()).toBe(true);
      expect(openedSpy).toHaveBeenCalledTimes(1);

      component.toggle();
      fixture.detectChanges();
      expect(component.isOpen()).toBe(false);
      expect(openedSpy).toHaveBeenCalledTimes(1);
    });

    it('closes on backdrop click and close button, but ignores inner dialog clicks', () => {
      openModal('pipeline');

      const dialog = host().querySelector<HTMLElement>('.ql-dialog');
      const backdrop = host().querySelector<HTMLElement>('.ql-backdrop');
      dialog?.click();
      fixture.detectChanges();
      expect(component.isOpen()).toBe(true);

      backdrop?.dispatchEvent(new MouseEvent('click', { bubbles: false }));
      fixture.detectChanges();
      expect(component.isOpen()).toBe(false);

      openModal('pipeline');
      const closeBtn = host().querySelector<HTMLButtonElement>(
        'button[aria-label="Schnellstart schließen"]',
      );
      closeBtn?.click();
      fixture.detectChanges();
      expect(component.isOpen()).toBe(false);
    });

    it('handles Escape and Ctrl/Cmd+Enter only while open', async () => {
      const closedEsc = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true });
      document.dispatchEvent(closedEsc);
      expect(closedEsc.defaultPrevented).toBe(false);

      openModal('pipeline');
      const openEsc = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true });
      document.dispatchEvent(openEsc);
      fixture.detectChanges();
      expect(openEsc.defaultPrevented).toBe(true);
      expect(component.isOpen()).toBe(false);

      openModal('prompt');
      const blockedSubmit = new KeyboardEvent('keydown', {
        key: 'Enter',
        ctrlKey: true,
        cancelable: true,
      });
      document.dispatchEvent(blockedSubmit);
      expect(blockedSubmit.defaultPrevented).toBe(true);
      httpMock.expectNone('/api/workspaces/ws-1/run');

      component.promptText.set('Analysiere Fehler');
      const metaSubmit = new KeyboardEvent('keydown', {
        key: 'Enter',
        metaKey: true,
        cancelable: true,
      });
      document.dispatchEvent(metaSubmit);
      expect(metaSubmit.defaultPrevented).toBe(true);

      const req = httpMock.expectOne('/api/workspaces/ws-1/run');
      expect(req.request.method).toBe('POST');
      req.flush({
        job: {
          id: 'job-1',
          workspaceId: 'ws-1',
          workspacePath: '/srv/ws-1',
          provider: 'claude-code',
          agentName: 'master',
          mode: 'master',
          prompt: 'Analysiere Fehler',
          status: 'QUEUED',
          createdAt: '2026-12-27T12:00:00.000Z',
        },
        runtime: { workspaceId: 'ws-1', status: 'RUNNING', queue: [] },
      });
      await new Promise<void>((resolve) => setTimeout(resolve, 0));
      fixture.detectChanges();
      expect(component.isOpen()).toBe(false);
    });
  });

  describe('tab switching, workspace defaults, and empty states', () => {
    it('switches tabs via segment buttons and ignores invalid tab values', () => {
      openModal('pipeline');
      component.errorMsg.set('Hinweis');

      const segmentButtons = Array.from(
        host().querySelectorAll<HTMLButtonElement>('z-segment button'),
      );
      expect(segmentButtons).toHaveLength(3);
      expect(segmentButtons[0].getAttribute('aria-pressed')).toBe('true');

      segmentButtons[1].click();
      fixture.detectChanges();
      expect(component.activeTab()).toBe('prompt');
      expect(component.errorMsg()).toBe('');
      expect(segmentButtons[1].getAttribute('aria-pressed')).toBe('true');
      expect(host().querySelector('#ql-prompt-input')).not.toBeNull();
      expect(host().querySelector('.ql-provider-strip')).not.toBeNull();

      segmentButtons[2].click();
      fixture.detectChanges();
      expect(component.activeTab()).toBe('task');
      expect(host().querySelector('#ql-task-title')).not.toBeNull();
      expect(host().querySelector('#ql-task-priority')).not.toBeNull();

      component.errorMsg.set('Bleibt bestehen');
      component.onTabChange('unknown-tab');
      expect(component.activeTab()).toBe('task');
      expect(component.errorMsg()).toBe('Bleibt bestehen');
    });

    it('updates defaults and reloads templates on workspace change, ignoring stale responses', async () => {
      openModal('pipeline');
      component.taskTargetLayer.set('backend');
      component.errorMsg.set('Vorheriger Fehler');

      component.onWorkspaceChange(inputEvent(makeSelect('ws-2')));
      expect(component.selectedWsId()).toBe('ws-2');
      expect(component.startLayer()).toBe('frontend');
      expect(component.taskTargetLayer()).toBe('');
      expect(component.errorMsg()).toBe('');

      const staleTpl = makeTemplate({ id: 'tpl-stale', title: 'Alt' });
      const freshTpl = makeTemplate({ id: 'tpl-fresh', title: 'Neu' });
      const reqWs2 = httpMock.expectOne('/api/templates?workspaceId=ws-2');

      component.onWorkspaceChange(inputEvent(makeSelect('ws-1')));
      const reqWs1 = httpMock.expectOne('/api/templates?workspaceId=ws-1');

      reqWs1.flush({ templates: [freshTpl] });
      await flushMicrotasks();
      reqWs2.flush({ templates: [staleTpl] });
      await flushMicrotasks();

      expect(component.templates()).toEqual([freshTpl]);
    });

    it('renders setup notice when no workspaces exist and navigates to /setup', () => {
      stateMock.workspaces.set([]);
      stateMock.selectedWorkspaceId.set('');
      component.open();
      flushTemplatesRequest(undefined, []);
      fixture.detectChanges();

      expect(component.activeWorkspace()).toBeNull();
      expect(component.canSubmit()).toBe(false);
      expect(host().querySelector('.ql-notice')?.textContent).toContain(
        'Noch kein Workspace eingerichtet',
      );

      component.goToSetup();
      expect(component.isOpen()).toBe(false);
      expect(routerMock.navigateByUrl).toHaveBeenCalledWith('/setup');
    });

    it('renders missing-layer notice on pipeline tab and navigates to /pipelines', () => {
      stateMock.workspaces.set([wsOne, wsNoLayers]);
      openModal('pipeline');
      component.onWorkspaceChange(inputEvent(makeSelect('ws-empty')));
      flushTemplatesRequest('ws-empty', []);
      fixture.detectChanges();

      expect(component.workspaceLayers()).toEqual([]);
      expect(component.startLayer()).toBe('');
      expect(host().querySelector('.ql-notice')?.textContent).toContain(
        'noch keine Pipeline-Ebenen',
      );

      component.openPipelinesConfig();
      expect(stateMock.selectWorkspace).toHaveBeenCalledWith('ws-empty');
      expect(component.isOpen()).toBe(false);
      expect(routerMock.navigateByUrl).toHaveBeenCalledWith('/pipelines');
    });

    it('sets empty templates when template loading fails', async () => {
      component.templates.set([makeTemplate()]);
      component.open('pipeline');
      const req = httpMock.expectOne('/api/templates?workspaceId=ws-1');
      req.flush({ error: 'failed' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();

      expect(component.templates()).toEqual([]);
    });
  });

  describe('computed signals', () => {
    it('computes activeWorkspace, workspaceLayers, and selectedLayerIsHub reactively', () => {
      openModal('pipeline');
      expect(component.activeWorkspace()?.id).toBe('ws-1');
      expect(component.workspaceLayers().map((l) => l.id)).toEqual([
        'backend',
        'steuerer',
        'frontend',
      ]);
      expect(component.selectedLayerIsHub()).toBe(true);

      component.onStartLayerChange(inputEvent(makeSelect('backend')));
      expect(component.selectedLayerIsHub()).toBe(false);

      component.selectedWsId.set('ws-missing');
      expect(component.activeWorkspace()?.id).toBe('ws-1');

      stateMock.workspaces.set([]);
      expect(component.activeWorkspace()).toBeNull();
      expect(component.workspaceLayers()).toEqual([]);
      expect(component.selectedLayerIsHub()).toBe(false);
    });

    it('filters and sorts visibleTemplates by activeTab', () => {
      const promptTpl = makeTemplate({ id: 'p1', kind: 'prompt', title: 'Prompt' });
      const snippetTpl = makeTemplate({ id: 's1', kind: 'snippet', title: 'Snippet' });
      const presetTpl = makeTemplate({ id: 'pr1', kind: 'pipeline_preset', title: 'Preset' });
      const taskTpl = makeTemplate({ id: 't1', kind: 'task', title: 'Task' });

      component.templates.set([promptTpl, snippetTpl, presetTpl, taskTpl]);

      component.activeTab.set('pipeline');
      expect(component.visibleTemplates().map((t) => t.id)).toEqual(['pr1', 'p1']);

      component.activeTab.set('prompt');
      expect(component.visibleTemplates().map((t) => t.id)).toEqual(['p1', 's1']);

      component.activeTab.set('task');
      expect(component.visibleTemplates().map((t) => t.id)).toEqual(['p1', 's1', 't1']);
    });

    it('computes currentTemplatePrompt, canSaveTemplate, submitLabel, and submitIcon per tab', () => {
      component.ticket.set('  Ticket-Text  ');
      component.promptText.set('  Prompt-Text  ');
      component.taskTitle.set('  Aufgabentitel  ');
      component.taskDescription.set('   ');

      component.activeTab.set('pipeline');
      expect(component.currentTemplatePrompt()).toBe('Ticket-Text');
      expect(component.submitLabel()).toBe('Pipeline starten');
      expect(component.submitIcon()).toBe('alt_route');

      component.activeTab.set('prompt');
      expect(component.currentTemplatePrompt()).toBe('Prompt-Text');
      expect(component.submitLabel()).toBe('Agent starten');
      expect(component.submitIcon()).toBe('play_arrow');

      component.activeTab.set('task');
      expect(component.currentTemplatePrompt()).toBe('Aufgabentitel');
      expect(component.submitLabel()).toBe('Task anlegen');
      expect(component.submitIcon()).toBe('add');

      component.taskDescription.set('  Beschreibung  ');
      expect(component.currentTemplatePrompt()).toBe('Beschreibung');

      expect(component.canSaveTemplate()).toBe(false);
      component.templateName.set('  Meine Vorlage  ');
      expect(component.canSaveTemplate()).toBe(true);

      component.savingTemplate.set(true);
      expect(component.canSaveTemplate()).toBe(false);
    });

    it('computes canSubmit strictly from workspace, submitting flag, and active tab fields', () => {
      openModal('pipeline');
      expect(component.canSubmit()).toBe(false);

      component.onTicketInput(inputEvent(makeTextarea('   ')));
      expect(component.canSubmit()).toBe(false);

      component.onTicketInput(inputEvent(makeTextarea('Feature umsetzen')));
      expect(component.canSubmit()).toBe(true);

      component.startLayer.set('   ');
      expect(component.canSubmit()).toBe(false);

      component.startLayer.set('steuerer');
      component.submitting.set(true);
      expect(component.canSubmit()).toBe(false);
      component.submitting.set(false);

      component.onTabChange('prompt');
      expect(component.canSubmit()).toBe(false);
      component.onPromptInput(inputEvent(makeTextarea('Code prüfen')));
      expect(component.canSubmit()).toBe(true);

      component.onTabChange('task');
      expect(component.canSubmit()).toBe(false);
      component.onTaskTitleInput(inputEvent(makeTextInput('Tests ergänzen')));
      expect(component.canSubmit()).toBe(true);
    });
  });

  describe('submit validation and API workflows', () => {
    it('blocks invalid submissions without issuing HTTP requests', async () => {
      openModal('pipeline');
      component.ticket.set('   ');
      await component.submit();
      httpMock.expectNone('/api/workspaces/ws-1/pipeline/start');

      component.ticket.set('Ticket');
      component.startLayer.set('');
      await component.submit();
      httpMock.expectNone('/api/workspaces/ws-1/pipeline/start');

      component.onTabChange('prompt');
      component.promptText.set('  ');
      await component.submit();
      httpMock.expectNone('/api/workspaces/ws-1/run');

      component.onTabChange('task');
      component.taskTitle.set('  ');
      await component.submit();
      await component.submitTask(true);
      httpMock.expectNone('/api/workspaces/ws-1/tasks');
    });

    it('submits pipeline run, syncs selected workspace, upserts run, closes modal, and navigates', async () => {
      openModal('pipeline');
      component.onWorkspaceChange(inputEvent(makeSelect('ws-2')));
      flushTemplatesRequest('ws-2', []);
      component.ticket.set('  Audit-Log Endpunkt ergänzen  ');
      component.autoPlan.set(false);
      component.useWorktrees.set(true);

      const submitPromise = component.submit();
      expect(component.submitting()).toBe(true);

      const req = httpMock.expectOne('/api/workspaces/ws-2/pipeline/start');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        startLayer: 'frontend',
        ticket: 'Audit-Log Endpunkt ergänzen',
        autoRetry: true,
        useWorktrees: true,
        autoPlan: false,
      });

      const run = makePipelineRun({ workspaceId: 'ws-2', startLayer: 'frontend' });
      req.flush({ run });
      await submitPromise;

      expect(stateMock.selectWorkspace).toHaveBeenCalledWith('ws-2');
      expect(stateMock.upsertPipelineRun).toHaveBeenCalledWith(run);
      expect(component.ticket()).toBe('');
      expect(component.submitting()).toBe(false);
      expect(component.isOpen()).toBe(false);
      expect(toastMock.success).toHaveBeenCalledWith('Pipeline in „Beta“ gestartet');
      expect(routerMock.navigateByUrl).toHaveBeenCalledWith('/pipelines');
    });

    it('keeps modal open and surfaces pipeline error messages', async () => {
      openModal('pipeline');
      component.ticket.set('Feature bauen');

      const submitPromise = component.submit();
      const req = httpMock.expectOne('/api/workspaces/ws-1/pipeline/start');
      req.flush({ error: 'Pipeline-Kapazität erreicht' }, { status: 500, statusText: 'Error' });
      await submitPromise;
      fixture.detectChanges();

      expect(component.isOpen()).toBe(true);
      expect(component.submitting()).toBe(false);
      expect(component.errorMsg()).toBe('Pipeline-Kapazität erreicht');
      expect(host().querySelector('[role="alert"]')?.textContent?.trim()).toBe(
        'Pipeline-Kapazität erreicht',
      );

      component.onTicketInput(inputEvent(makeTextarea('Neues Ticket')));
      expect(component.errorMsg()).toBe('');
    });

    it('submits agent prompt, refreshes workspaces, closes modal, and navigates to mission control', async () => {
      openModal('prompt');
      stateMock.activeProvider.set('codex');
      component.promptText.set('  Unit-Tests ergänzen  ');

      const submitPromise = component.submit();
      const req = httpMock.expectOne('/api/workspaces/ws-1/run');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        prompt: 'Unit-Tests ergänzen',
        provider: 'codex',
        mode: 'master',
      });
      req.flush({
        job: {
          id: 'job-2',
          workspaceId: 'ws-1',
          workspacePath: '/srv/ws-1',
          provider: 'codex',
          agentName: 'master',
          mode: 'master',
          prompt: 'Unit-Tests ergänzen',
          status: 'QUEUED',
          createdAt: '2026-12-27T12:00:00.000Z',
        },
        runtime: { workspaceId: 'ws-1', status: 'RUNNING', queue: [] },
      });
      await submitPromise;

      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(component.promptText()).toBe('');
      expect(component.isOpen()).toBe(false);
      expect(toastMock.success).toHaveBeenCalledWith('Agent-Job in „Alpha“ gestartet');
      expect(routerMock.navigateByUrl).toHaveBeenCalledWith('/mission-control');
    });

    it('creates quick task with board toast action and supports direct board navigation', async () => {
      openModal('task');
      component.onTaskTitleInput(inputEvent(makeTextInput('  Modal-Spec schreiben  ')));
      component.onTaskDescInput(inputEvent(makeTextarea('  Validierung abdecken  ')));
      component.onTaskPriorityChange(inputEvent(makeSelect('high')));
      component.onTaskLayerChange(inputEvent(makeSelect('frontend')));

      const submitPromise = component.submit();
      const req = httpMock.expectOne('/api/workspaces/ws-1/tasks');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        title: 'Modal-Spec schreiben',
        description: 'Validierung abdecken',
        priority: 'high',
        targetLayer: 'frontend',
      });
      req.flush({
        id: 'task-1',
        workspaceId: 'ws-1',
        title: 'Modal-Spec schreiben',
        description: 'Validierung abdecken',
        status: 'backlog',
        priority: 'high',
        targetLayer: 'frontend',
        tags: [],
      });
      await submitPromise;

      expect(component.taskTitle()).toBe('');
      expect(component.taskDescription()).toBe('');
      expect(component.isOpen()).toBe(false);
      expect(routerMock.navigateByUrl).not.toHaveBeenCalled();

      const toastOptions = toastMock.success.mock.calls[0]?.[1];
      expect(toastOptions?.actionLabel).toBe('Zum Board');
      toastOptions?.action?.();
      expect(routerMock.navigateByUrl).toHaveBeenCalledWith('/tasks');

      openModal('task');
      component.taskTitle.set('Board direkt öffnen');
      component.taskDescription.set('   ');
      component.taskTargetLayer.set('');
      const directPromise = component.submitTask(true);
      const directReq = httpMock.expectOne('/api/workspaces/ws-1/tasks');
      expect(directReq.request.body).toEqual({
        title: 'Board direkt öffnen',
        description: undefined,
        priority: 'high',
        targetLayer: undefined,
      });
      directReq.flush({
        id: 'task-2',
        workspaceId: 'ws-1',
        title: 'Board direkt öffnen',
        description: '',
        status: 'backlog',
        priority: 'high',
        tags: [],
      });
      await directPromise;

      expect(toastMock.success).toHaveBeenLastCalledWith('Task „Board direkt öffnen“ angelegt');
      expect(routerMock.navigateByUrl).toHaveBeenLastCalledWith('/tasks');
    });
  });

  describe('template management', () => {
    it('validates, saves, applies, and deletes custom templates while skipping builtin ones', async () => {
      const builtinTpl = makeTemplate({
        id: 'tpl-builtin',
        kind: 'pipeline_preset',
        title: 'Standard-Pipeline',
        prompt: 'Preset-Ticket',
        builtin: true,
        pipelineConfig: { startLayer: 'backend', autoPlan: false },
      });
      openModal('pipeline', [builtinTpl]);

      component.toggleSaveTemplate();
      expect(component.saveTemplateOpen()).toBe(true);
      component.onTemplateNameInput(inputEvent(makeTextInput('Meine Vorlage')));

      await component.saveCurrentAsTemplate();
      expect(component.errorMsg()).toContain('Bitte zuerst einen Text oder Prompt eingeben');
      httpMock.expectNone('/api/templates');

      component.ticket.set('Audit-Check');
      const savePromise = component.saveCurrentAsTemplate();
      const saveReq = httpMock.expectOne('/api/templates');
      expect(saveReq.request.method).toBe('POST');
      expect(saveReq.request.body).toEqual({
        kind: 'pipeline_preset',
        title: 'Meine Vorlage',
        description: undefined,
        prompt: 'Audit-Check',
        workspaceId: 'ws-1',
        pipelineConfig: { startLayer: 'steuerer', autoPlan: true },
      });

      const savedTpl = makeTemplate({
        id: 'tpl-custom',
        kind: 'pipeline_preset',
        title: 'Meine Vorlage',
        prompt: 'Audit-Check',
      });
      saveReq.flush({ template: savedTpl });
      await savePromise;

      expect(component.saveTemplateOpen()).toBe(false);
      expect(component.templateName()).toBe('');
      expect(component.templates()[0]).toEqual(savedTpl);
      expect(toastMock.success).toHaveBeenCalledWith('Vorlage „Meine Vorlage“ gespeichert.');

      component.applyTemplate(builtinTpl);
      expect(component.ticket()).toBe('Preset-Ticket');
      expect(component.startLayer()).toBe('backend');
      expect(component.autoPlan()).toBe(false);

      const clickEvent = new MouseEvent('click', { cancelable: true, bubbles: true });
      await component.deleteTemplate(clickEvent, builtinTpl);
      httpMock.expectNone('/api/templates/tpl-builtin');

      const delPromise = component.deleteTemplate(clickEvent, savedTpl);
      const delReq = httpMock.expectOne('/api/templates/tpl-custom');
      expect(delReq.request.method).toBe('DELETE');
      delReq.flush({ deleted: 'tpl-custom' });
      await delPromise;

      expect(component.templates().some((tpl) => tpl.id === 'tpl-custom')).toBe(false);
      expect(toastMock.success).toHaveBeenCalledWith('Vorlage „Meine Vorlage“ gelöscht.');
    });
  });
});
