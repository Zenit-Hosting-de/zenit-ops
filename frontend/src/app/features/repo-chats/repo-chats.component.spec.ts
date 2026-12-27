import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { type ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import type {
  ProviderStatus,
  RepoChatQuestion,
  RepoChatSession,
  Workspace,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { RepoChatsComponent } from './repo-chats.component';

const VIEW_MODE_STORAGE_KEY = 'zenit.repoChats.viewMode.v1';

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  return {
    id: 'ws-1',
    name: 'Zenit Ops',
    path: '/repos/zenit-ops',
    group: 'platform',
    defaultProvider: 'claude',
    createdAt: '2026-12-27T09:00:00.000Z',
    hasHarness: true,
    hasClaudeDir: true,
    runtime: {
      workspaceId: overrides.id ?? 'ws-1',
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

function makeQuestion(overrides: Partial<RepoChatQuestion> = {}): RepoChatQuestion {
  return {
    id: 'q1',
    header: 'API',
    question: 'Which format should be used?',
    source: 'tool',
    options: [
      { id: 'o1', label: 'JSON', description: 'Standard payload', recommended: true },
      { id: 'o2', label: 'YAML' },
    ],
    ...overrides,
  };
}

function makeSession(overrides: Partial<RepoChatSession> = {}): RepoChatSession {
  return {
    id: 'sess-1',
    workspaceId: 'ws-1',
    layerId: 'backend',
    repoName: 'zenit-api',
    repoPath: '/repos/zenit-api',
    role: 'backend',
    provider: 'claude',
    status: 'IDLE',
    messages: [],
    pendingQuestions: [],
    resumeCommand: 'claude --resume sess-1',
    updatedAt: '2026-12-27T10:00:00.000Z',
    createdAt: '2026-12-27T09:55:00.000Z',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('RepoChatsComponent', () => {
  let fixture: ComponentFixture<RepoChatsComponent>;
  let component: RepoChatsComponent;
  let state: WorkstationStateService;
  let httpMock: HttpTestingController;

  beforeEach(async () => {
    localStorage.clear();
    await TestBed.configureTestingModule({
      imports: [RepoChatsComponent],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    }).compileComponents();

    state = TestBed.inject(WorkstationStateService);
    httpMock = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(RepoChatsComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    httpMock.verify();
    localStorage.clear();
  });

  describe('creation and empty state', () => {
    it('creates with empty defaults and renders no-workspace empty state', () => {
      fixture.detectChanges();

      expect(component).toBeTruthy();
      expect(component.viewMode()).toBe('split');
      expect(component.workspaceReady()).toBe(false);
      expect(component.sessions()).toEqual([]);
      expect(component.loading()).toBe(false);
      expect(component.loadError()).toBe('');
      expect(component.selectedLayerIds()).toEqual([]);
      expect(component.focusedLayerId()).toBe('');
      expect(component.runningCount()).toBe(0);
      expect(component.sessionsWithPendingQuestions()).toEqual([]);
      expect(component.totalPendingQuestions()).toBe(0);
      expect(component.hasAnyRecommendedOption()).toBe(false);
      expect(component.preparedBatchItems()).toEqual([]);
      expect(component.canSubmitBatchAnswers()).toBe(false);
      expect(component.hasReadOnlyRepo()).toBe(false);
      expect(component.focusedSession()).toBeNull();
      expect(component.canSendBroadcast()).toBe(false);

      const host: HTMLElement = fixture.nativeElement;
      expect(host.textContent).toContain('Kein Workspace ausgewählt');
      expect(host.querySelector('a[href="/setup"]')).not.toBeNull();
      httpMock.expectNone('/api/workspaces/ws-1/repo-chats');
    });

    it('restores stored focus view mode from localStorage on creation', () => {
      localStorage.setItem(VIEW_MODE_STORAGE_KEY, 'focus');

      const focusFixture = TestBed.createComponent(RepoChatsComponent);
      expect(focusFixture.componentInstance.viewMode()).toBe('focus');
      focusFixture.destroy();
    });
  });

  describe('workspace-loaded states', () => {
    it('shows loading panel while fetching and renders empty-repos state for empty response', async () => {
      state.workspaces.set([makeWorkspace()]);
      state.selectedWorkspaceId.set('ws-1');
      fixture.detectChanges();

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats');
      expect(req.request.method).toBe('GET');

      fixture.detectChanges();
      const host: HTMLElement = fixture.nativeElement;
      expect(component.loading()).toBe(true);
      expect(host.textContent).toContain('Repo-Chats werden geladen');

      req.flush({ sessions: [] });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loading()).toBe(false);
      expect(component.workspaceReady()).toBe(true);
      expect(component.sessions()).toEqual([]);
      expect(component.selectedLayerIds()).toEqual([]);
      expect(component.focusedLayerId()).toBe('');
      expect(host.textContent).toContain('Noch keine Repositories in diesem Workspace');
      expect(host.querySelector('a[href="/repos"]')).not.toBeNull();
    });

    it('loads and normalizes sessions, selects concrete repos, and renders child views', async () => {
      const sessions: RepoChatSession[] = [
        makeSession({
          id: 'sess-orch',
          layerId: 'orchestrator',
          repoName: 'zenit-hub',
          role: 'orchestrator',
          readOnly: true,
          status: 'IDLE',
          pendingQuestions: [
            makeQuestion({
              id: '  ',
              options: [{ id: '', label: 'Keep contract', recommended: true }],
            }),
          ],
        }),
        makeSession({
          id: 'sess-be',
          layerId: 'backend',
          repoName: 'zenit-api',
          role: 'backend',
          status: 'IDLE',
        }),
        makeSession({
          id: 'sess-fe',
          layerId: 'frontend',
          repoName: 'zenit-web',
          role: 'frontend',
          status: 'RUNNING',
        }),
      ];

      state.workspaces.set([makeWorkspace()]);
      state.selectedWorkspaceId.set('ws-1');
      fixture.detectChanges();

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats');
      req.flush({ sessions });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loading()).toBe(false);
      expect(component.sessions().length).toBe(3);
      expect(component.sessions()[0].pendingQuestions?.[0].id).toBe('q-0');
      expect(component.sessions()[0].pendingQuestions?.[0].options[0].id).toBe('opt-0-0');
      expect(component.selectedLayerIds()).toEqual(['backend', 'frontend']);
      expect(component.focusedLayerId()).toBe('backend');
      expect(component.hasReadOnlyRepo()).toBe(true);
      expect(component.runningCount()).toBe(1);
      expect(component.totalPendingQuestions()).toBe(1);

      const host: HTMLElement = fixture.nativeElement;
      expect(host.querySelector('app-repo-chat-broadcast')).not.toBeNull();
      expect(host.querySelector('app-repo-chat-questions-hub')).not.toBeNull();
      expect(host.querySelectorAll('app-repo-chat-card').length).toBe(3);
    });

    it('switches to focus view mode, persists preference, and renders tabs', async () => {
      const sessions: RepoChatSession[] = [
        makeSession({ id: 'sess-be', layerId: 'backend', repoName: 'zenit-api' }),
        makeSession({ id: 'sess-fe', layerId: 'frontend', repoName: 'zenit-web', role: 'frontend' }),
      ];

      state.workspaces.set([makeWorkspace()]);
      state.selectedWorkspaceId.set('ws-1');
      fixture.detectChanges();

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats');
      req.flush({ sessions });
      await flushMicrotasks();
      fixture.detectChanges();

      component.focusRepo('frontend');
      fixture.detectChanges();

      expect(component.viewMode()).toBe('focus');
      expect(localStorage.getItem(VIEW_MODE_STORAGE_KEY)).toBe('focus');
      expect(component.focusedSession()?.layerId).toBe('frontend');

      const host: HTMLElement = fixture.nativeElement;
      expect(host.querySelectorAll('[role="tab"]').length).toBe(2);
      expect(host.querySelectorAll('app-repo-chat-card').length).toBe(1);
      expect(host.querySelector('#rc-tab-frontend')?.getAttribute('aria-selected')).toBe('true');
      expect(host.querySelector('#rc-tab-backend')?.getAttribute('aria-selected')).toBe('false');
    });

    it('captures HTTP error responses in loadError and renders danger alert', async () => {
      state.workspaces.set([makeWorkspace()]);
      state.selectedWorkspaceId.set('ws-1');
      fixture.detectChanges();

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats');
      req.flush(
        { error: 'Datenbank nicht erreichbar' },
        { status: 500, statusText: 'Internal Server Error' },
      );
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loading()).toBe(false);
      expect(component.loadError()).toBe('Datenbank nicht erreichbar');

      const host: HTMLElement = fixture.nativeElement;
      expect(host.querySelector('z-alert')).not.toBeNull();
      expect(host.textContent).toContain('Datenbank nicht erreichbar');
    });

    it('clears sessions, selection, focus, and drafts when workspace is removed', async () => {
      state.workspaces.set([makeWorkspace()]);
      state.selectedWorkspaceId.set('ws-1');
      fixture.detectChanges();

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats');
      req.flush({
        sessions: [makeSession({ id: 'sess-be', layerId: 'backend' })],
      });
      await flushMicrotasks();
      fixture.detectChanges();

      component.setQuestionCustomText('backend', 'q1', 'Custom answer');
      expect(Object.keys(component.questionDrafts()).length).toBe(1);

      state.workspaces.set([]);
      state.selectedWorkspaceId.set('');
      fixture.detectChanges();

      expect(component.workspaceReady()).toBe(false);
      expect(component.sessions()).toEqual([]);
      expect(component.selectedLayerIds()).toEqual([]);
      expect(component.focusedLayerId()).toBe('');
      expect(component.questionDrafts()).toEqual({});
      expect(component.loadError()).toBe('');
    });
  });

  describe('computed signals', () => {
    it('computes pending questions, recommended state, and batch answer readiness', () => {
      state.workspaces.set([makeWorkspace()]);
      state.selectedWorkspaceId.set('ws-1');

      const runningWithQuestion = makeSession({
        id: 'sess-run',
        layerId: 'worker',
        status: 'RUNNING',
        pendingQuestions: [makeQuestion({ id: 'q-run' })],
      });
      const answeredOnly = makeSession({
        id: 'sess-ans',
        layerId: 'docs',
        status: 'IDLE',
        pendingQuestions: [makeQuestion({ id: 'q-ans', answered: true })],
      });
      const backendWithRec = makeSession({
        id: 'sess-be',
        layerId: 'backend',
        repoName: 'zenit-api',
        status: 'IDLE',
        pendingQuestions: [
          makeQuestion({ id: 'q-rec' }),
          makeQuestion({ id: 'q-done', answered: true }),
        ],
      });
      const frontendNoRec = makeSession({
        id: 'sess-fe',
        layerId: 'frontend',
        repoName: 'zenit-web',
        status: 'ERROR',
        pendingQuestions: [
          makeQuestion({
            id: 'q-fe-1',
            options: [{ id: 'o1', label: 'A' }],
          }),
          makeQuestion({
            id: 'q-fe-2',
            options: [{ id: 'o2', label: 'B' }],
          }),
        ],
      });

      component.sessions.set([runningWithQuestion, answeredOnly, backendWithRec, frontendNoRec]);

      expect(component.runningCount()).toBe(1);
      expect(component.sessionsWithPendingQuestions().map((s) => s.layerId)).toEqual([
        'backend',
        'frontend',
      ]);
      expect(component.totalPendingQuestions()).toBe(3);
      expect(component.hasAnyRecommendedOption()).toBe(true);
      expect(component.preparedBatchItems()).toEqual([]);
      expect(component.canSubmitBatchAnswers()).toBe(false);

      component.selectAllRecommended();
      expect(component.preparedBatchItems()).toEqual([
        {
          layerId: 'backend',
          repoName: 'zenit-api',
          answers: [
            {
              questionId: 'q-rec',
              question: 'Which format should be used?',
              selectedLabels: ['JSON'],
            },
          ],
        },
      ]);
      expect(component.canSubmitBatchAnswers()).toBe(true);

      component.answeringLayers.set({ backend: true });
      expect(component.preparedBatchItems()).toEqual([]);
      expect(component.canSubmitBatchAnswers()).toBe(false);

      component.answeringLayers.set({});
      component.submittingBatchAnswers.set(true);
      expect(component.preparedBatchItems().length).toBe(1);
      expect(component.canSubmitBatchAnswers()).toBe(false);

      component.submittingBatchAnswers.set(false);
      state.workspaces.set([]);
      expect(component.canSubmitBatchAnswers()).toBe(false);

      component.sessions.set([frontendNoRec]);
      expect(component.hasAnyRecommendedOption()).toBe(false);
    });

    it('computes focusedSession with explicit target and fallback to first session', () => {
      expect(component.focusedSession()).toBeNull();

      const first = makeSession({ id: 'sess-1', layerId: 'backend' });
      const second = makeSession({ id: 'sess-2', layerId: 'frontend' });
      component.sessions.set([first, second]);

      expect(component.focusedSession()?.layerId).toBe('backend');

      component.focusedLayerId.set('frontend');
      expect(component.focusedSession()?.layerId).toBe('frontend');

      component.focusedLayerId.set('nonexistent');
      expect(component.focusedSession()?.layerId).toBe('backend');
    });

    it('computes availableProviders, defaultProviderLabel, and selectedProviderModels', () => {
      const missingProvider = makeProvider({
        id: 'codex',
        name: 'Codex CLI',
        found: false,
        models: [{ id: 'gpt-5', label: 'GPT-5' }],
      });
      const installedProvider = makeProvider({
        id: 'claude',
        name: 'Claude Code',
        found: true,
        models: [{ id: 'sonnet', label: 'Sonnet' }],
      });

      state.providers.set([missingProvider]);
      state.activeProvider.set('codex');
      state.workspaces.set([makeWorkspace({ defaultProvider: 'codex' })]);
      state.selectedWorkspaceId.set('ws-1');

      expect(component.availableProviders()).toEqual([missingProvider]);
      expect(component.defaultProviderLabel()).toBe('Codex CLI');
      expect(component.selectedProviderModels()).toEqual([{ id: 'gpt-5', label: 'GPT-5' }]);

      state.providers.set([missingProvider, installedProvider]);
      state.workspaces.set([makeWorkspace({ defaultProvider: 'claude' })]);
      expect(component.availableProviders()).toEqual([installedProvider]);
      expect(component.defaultProviderLabel()).toBe('Claude Code');
      expect(component.selectedProviderModels()).toEqual([{ id: 'sonnet', label: 'Sonnet' }]);

      component.selectedModel.set('sonnet');
      component.onProviderOverrideChange('codex');
      expect(component.selectedProvider()).toBe('codex');
      expect(component.selectedModel()).toBe('');
      expect(component.selectedProviderModels()).toEqual([{ id: 'gpt-5', label: 'GPT-5' }]);

      component.selectedProvider.set('unknown');
      expect(component.selectedProviderModels()).toEqual([]);

      state.workspaces.set([makeWorkspace({ defaultProvider: '' })]);
      state.activeProvider.set('');
      expect(component.defaultProviderLabel()).toBe('Standard');
    });

    it('computes canSendBroadcast and updates layer selection helpers', () => {
      const concrete = makeSession({ id: 'sess-be', layerId: 'backend', readOnly: false });
      const readOnly = makeSession({ id: 'sess-ro', layerId: 'hub', readOnly: true });
      component.sessions.set([concrete, readOnly]);

      component.selectCodeRepos();
      expect(component.selectedLayerIds()).toEqual(['backend']);

      component.selectAllRepos();
      expect(component.selectedLayerIds()).toEqual(['backend', 'hub']);

      component.toggleLayerSelection('backend');
      expect(component.selectedLayerIds()).toEqual(['hub']);

      component.clearSelection();
      expect(component.selectedLayerIds()).toEqual([]);

      component.broadcastText.set('Run tests');
      component.selectedLayerIds.set(['backend']);
      expect(component.canSendBroadcast()).toBe(false);

      state.workspaces.set([makeWorkspace()]);
      state.selectedWorkspaceId.set('ws-1');
      expect(component.canSendBroadcast()).toBe(true);

      component.broadcastText.set('   ');
      expect(component.canSendBroadcast()).toBe(false);

      component.broadcastText.set('Run tests');
      component.selectedLayerIds.set([]);
      expect(component.canSendBroadcast()).toBe(false);

      component.selectedLayerIds.set(['backend']);
      component.sendingBroadcast.set(true);
      expect(component.canSendBroadcast()).toBe(false);
    });
  });
});
