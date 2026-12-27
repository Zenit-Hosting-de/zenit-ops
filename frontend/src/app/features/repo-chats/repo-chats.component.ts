import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
  viewChildren,
} from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZDialog,
  ZEmptyAction,
  ZEmptyState,
  ZIcon,
  ZPageHeader,
  ZPanel,
  ZSegment,
  ZSegmentOption,
  ZSkeleton,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import type {
  ModelOption,
  RepoChatQuestion,
  RepoChatQuestionAnswer,
  RepoChatQuestionOption,
  RepoChatSession,
  RepoChatTerminalResult,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { copyToClipboard } from '../../core/utils/clipboard.util';
import { extractError } from '../../core/utils/error.util';
import { RepoChatBroadcastComponent } from './repo-chat-broadcast.component';
import { RepoChatCardComponent } from './repo-chat-card.component';
import { RepoChatQuestionsHubComponent } from './repo-chat-questions-hub.component';
import {
  type PreparedBatchAnswerItem,
  type QuestionDraft,
  type RepoChatViewMode,
  buildLayerAnswers,
  buildPreparedBatchItems,
  clearQuestionDraftsForLayer as clearLayerDraftsMap,
  hasAnyRecommendedOption as checkHasRecommendedOption,
  mergeServerSessionsInList,
  normalizeSession,
  pendingQuestionsFor,
  reduceRepoChatEvent,
  roleLabel,
  selectRecommendedDrafts,
  setQuestionCustomTextDraft,
  toggleQuestionOptionDraft,
  upsertSessionInList,
  upsertSessionsInList,
} from './repo-chats-stream.util';

const VIEW_MODE_STORAGE_KEY = 'zenit.repoChats.viewMode.v1';

const VIEW_MODE_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'split', label: 'Split-Ansicht' },
  { value: 'focus', label: 'Einzel-Fokus' },
];

@Component({
  selector: 'app-repo-chats',
  standalone: true,
  imports: [
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZButton,
    ZBadge,
    ZIcon,
    ZSegment,
    ZSkeleton,
    ZAlert,
    ZAlertAction,
    ZEmptyState,
    ZEmptyAction,
    RepoChatBroadcastComponent,
    RepoChatQuestionsHubComponent,
    RepoChatCardComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './repo-chats.component.html',
  styleUrl: './repo-chats.component.css',
})
export class RepoChatsComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly dialog = inject(ZDialog);
  private readonly toast = inject(ZToast);
  private readonly route = inject(ActivatedRoute);
  private readonly hostEl: ElementRef<HTMLElement> = inject(ElementRef);
  private readonly destroyRef = inject(DestroyRef);

  private readonly broadcastComp = viewChild(RepoChatBroadcastComponent);
  private readonly chatCards = viewChildren(RepoChatCardComponent);

  readonly viewModeOptions = VIEW_MODE_OPTIONS;
  readonly isMac =
    typeof navigator !== 'undefined' &&
    /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent);
  readonly submitHint = this.isMac ? '⌘+Enter' : 'Strg+Enter';

  readonly viewMode = signal<RepoChatViewMode>(this.readStoredViewMode());
  readonly sessions = signal<RepoChatSession[]>([]);
  readonly loading = signal<boolean>(false);
  readonly loadError = signal<string>('');
  readonly selectedLayerIds = signal<string[]>([]);
  readonly focusedLayerId = signal<string>('');

  readonly broadcastText = signal<string>('');
  readonly selectedProvider = signal<string>('');
  readonly selectedModel = signal<string>('');
  readonly sendingBroadcast = signal<boolean>(false);
  readonly openingAllTerminals = signal<boolean>(false);
  readonly stoppingAll = signal<boolean>(false);

  readonly directDrafts = signal<Record<string, string>>({});
  readonly questionDrafts = signal<Record<string, QuestionDraft>>({});
  readonly sendingLayers = signal<Record<string, boolean>>({});
  readonly answeringLayers = signal<Record<string, boolean>>({});
  readonly submittingBatchAnswers = signal<boolean>(false);
  readonly stoppingLayers = signal<Record<string, boolean>>({});
  readonly resettingLayers = signal<Record<string, boolean>>({});
  readonly terminalLaunchingLayers = signal<Record<string, boolean>>({});
  readonly cardFallbacks = signal<Record<string, RepoChatTerminalResult>>({});
  readonly terminalFallbackResults = signal<RepoChatTerminalResult[]>([]);

  readonly workspaceReady = computed<boolean>(() =>
    Boolean(this.state.selectedWorkspaceIdResolved()),
  );

  readonly runningCount = computed<number>(
    () => this.sessions().filter((s) => s.status === 'RUNNING').length,
  );

  readonly sessionsWithPendingQuestions = computed<RepoChatSession[]>(() =>
    this.sessions().filter(
      (s) => s.status !== 'RUNNING' && pendingQuestionsFor(s).length > 0,
    ),
  );

  readonly totalPendingQuestions = computed<number>(() =>
    this.sessionsWithPendingQuestions().reduce(
      (sum, s) => sum + pendingQuestionsFor(s).length,
      0,
    ),
  );

  readonly hasAnyRecommendedOption = computed<boolean>(() =>
    checkHasRecommendedOption(this.sessionsWithPendingQuestions()),
  );

  readonly preparedBatchItems = computed<PreparedBatchAnswerItem[]>(() =>
    buildPreparedBatchItems(
      this.questionDrafts(),
      this.sessionsWithPendingQuestions(),
      this.answeringLayers(),
    ),
  );

  readonly canSubmitBatchAnswers = computed<boolean>(
    () =>
      !this.submittingBatchAnswers() &&
      this.preparedBatchItems().length > 0 &&
      this.workspaceReady(),
  );

  readonly hasReadOnlyRepo = computed<boolean>(() =>
    this.sessions().some((s) => Boolean(s.readOnly)),
  );

  readonly focusedSession = computed<RepoChatSession | null>(() => {
    const list = this.sessions();
    if (list.length === 0) return null;
    const target = this.focusedLayerId();
    return list.find((s) => s.layerId === target) ?? list[0];
  });

  readonly availableProviders = computed(() => {
    const list = this.state.providers();
    const installed = list.filter((p) => p.found);
    return installed.length > 0 ? installed : list;
  });

  readonly defaultProviderLabel = computed<string>(() => {
    const wsProvider =
      this.state.selectedWorkspace()?.defaultProvider || this.state.activeProvider() || 'Standard';
    const match = this.state.providers().find((p) => p.id === wsProvider);
    return match?.name || wsProvider;
  });

  readonly selectedProviderModels = computed<ModelOption[]>(() => {
    const chosenId =
      this.selectedProvider().trim() ||
      this.state.selectedWorkspace()?.defaultProvider ||
      this.state.activeProvider();
    const provider = this.state.providers().find((p) => p.id === chosenId);
    return provider?.models ?? [];
  });

  readonly canSendBroadcast = computed<boolean>(
    () =>
      !this.sendingBroadcast() &&
      this.broadcastText().trim().length > 0 &&
      this.selectedLayerIds().length > 0 &&
      this.workspaceReady(),
  );

  private activeWorkspaceId = '';
  private loadSeq = 0;
  private readonly processedEventIds = new Set<string>();
  private shouldFocusComposer = false;

  constructor() {
    const qpSub = this.route.queryParamMap.subscribe((params) => {
      if (params.get('compose') === '1') {
        this.shouldFocusComposer = true;
        this.focusBroadcastInputSoon();
      }
      const layer = params.get('layer')?.trim();
      if (layer) {
        this.focusedLayerId.set(layer);
        this.viewMode.set('focus');
      }
    });
    this.destroyRef.onDestroy(() => qpSub.unsubscribe());

    // Reload repo chat sessions whenever the active workspace changes.
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      untracked(() => {
        if (wsId === this.activeWorkspaceId && this.sessions().length > 0) {
          return;
        }
        this.activeWorkspaceId = wsId;
        this.processedEventIds.clear();
        for (const card of this.chatCards()) {
          card.resetScroll();
        }
        this.questionDrafts.set({});
        this.answeringLayers.set({});
        this.submittingBatchAnswers.set(false);
        this.cardFallbacks.set({});
        this.terminalFallbackResults.set([]);
        this.loadError.set('');

        if (!wsId) {
          this.sessions.set([]);
          this.selectedLayerIds.set([]);
          this.focusedLayerId.set('');
          return;
        }

        // Mark already-buffered workspace events as seen so historical deltas are not replayed.
        for (const ev of this.state.activeEvents()) {
          if (ev.id) this.processedEventIds.add(ev.id);
        }
        void this.loadSessions(wsId, true);
      });
    });

    // React to live WebSocket/SSE repo-chat events in real time.
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      const events = this.state.activeEvents();
      if (!wsId || events.length === 0) return;

      untracked(() => {
        if (wsId !== this.activeWorkspaceId) return;

        for (const ev of events) {
          if (ev.id && this.processedEventIds.has(ev.id)) continue;
          if (ev.id) this.processedEventIds.add(ev.id);

          if (ev.workspaceId && ev.workspaceId !== wsId) continue;
          if (ev.data?.['repoChat'] !== true) continue;

          const result = reduceRepoChatEvent(this.sessions(), ev);
          if (result.clearDraftsLayerId) {
            this.clearQuestionDraftsForLayer(result.clearDraftsLayerId);
          }
          if (result.sessions !== this.sessions()) {
            this.sessions.set(result.sessions);
          }
          if (result.scrollLayerId) {
            this.scrollLayerToBottomSoon(result.scrollLayerId, Boolean(result.scrollForce));
          }
          if (result.reload) {
            void this.loadSessions(wsId, false);
          }
        }

        if (this.processedEventIds.size > 1200) {
          const currentIds = new Set(events.map((e) => e.id).filter(Boolean));
          this.processedEventIds.clear();
          for (const id of currentIds) {
            this.processedEventIds.add(id);
          }
        }
      });
    });
  }

  pendingCount(session: RepoChatSession): number {
    return pendingQuestionsFor(session).length;
  }

  layerRoleLabel(session: RepoChatSession): string {
    return roleLabel(session);
  }

  setViewMode(mode: string): void {
    const next: RepoChatViewMode = mode === 'focus' ? 'focus' : 'split';
    this.viewMode.set(next);
    this.persistViewMode(next);
    if (next === 'focus' && !this.focusedLayerId()) {
      const first = this.sessions()[0];
      if (first) this.focusedLayerId.set(first.layerId);
    }
    this.scrollAllPinnedSoon();
  }

  focusRepo(layerId: string): void {
    this.focusedLayerId.set(layerId);
    this.setViewMode('focus');
    this.scrollLayerToBottomSoon(layerId, true);
  }

  selectFocusedLayer(layerId: string): void {
    this.focusedLayerId.set(layerId);
    this.scrollLayerToBottomSoon(layerId, true);
  }

  onFocusTabKeydown(event: KeyboardEvent, index: number): void {
    const list = this.sessions();
    const total = list.length;
    if (total === 0) return;

    let nextIdx = index;
    if (event.key === 'ArrowRight') {
      nextIdx = (index + 1) % total;
    } else if (event.key === 'ArrowLeft') {
      nextIdx = (index - 1 + total) % total;
    } else if (event.key === 'Home') {
      nextIdx = 0;
    } else if (event.key === 'End') {
      nextIdx = total - 1;
    } else {
      return;
    }

    event.preventDefault();
    const nextSession = list[nextIdx];
    this.selectFocusedLayer(nextSession.layerId);
    queueMicrotask(() => {
      const root = this.hostEl.nativeElement;
      const tab = root.querySelector<HTMLElement>(`#rc-tab-${CSS.escape(nextSession.layerId)}`);
      tab?.focus();
    });
  }

  openRepoChatFromQuestions(layerId: string): void {
    if (this.viewMode() === 'focus') {
      this.selectFocusedLayer(layerId);
      return;
    }
    queueMicrotask(() => {
      const card = this.findCard(layerId);
      card?.scrollIntoViewAndBottom();
    });
  }

  toggleQuestionOption(
    layerId: string,
    question: RepoChatQuestion,
    option: RepoChatQuestionOption,
  ): void {
    this.questionDrafts.update((map) =>
      toggleQuestionOptionDraft(map, layerId, question, option),
    );
  }

  setQuestionCustomText(layerId: string, questionId: string, value: string): void {
    this.questionDrafts.update((map) =>
      setQuestionCustomTextDraft(map, layerId, questionId, value),
    );
  }

  clearQuestionDraftsForLayer(layerId: string): void {
    this.questionDrafts.update((map) => clearLayerDraftsMap(map, layerId));
  }

  selectAllRecommended(): void {
    this.questionDrafts.update((map) =>
      selectRecommendedDrafts(map, this.sessionsWithPendingQuestions()),
    );
  }

  isAnsweringLayer(layerId: string): boolean {
    return Boolean(this.answeringLayers()[layerId]);
  }

  canSubmitLayerAnswers(session: RepoChatSession): boolean {
    return (
      session.status !== 'RUNNING' &&
      !this.isAnsweringLayer(session.layerId) &&
      !this.submittingBatchAnswers() &&
      this.workspaceReady() &&
      buildLayerAnswers(this.questionDrafts(), session).length > 0
    );
  }

  onQuestionCustomEnter(event: Event, session: RepoChatSession): void {
    const kb = event as KeyboardEvent;
    if (kb.isComposing || kb.shiftKey) return;
    event.preventDefault();
    if (this.canSubmitLayerAnswers(session)) {
      void this.submitLayerAnswers(session);
    }
  }

  async submitLayerAnswers(session: RepoChatSession): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    const answers = buildLayerAnswers(this.questionDrafts(), session);
    if (
      !wsId ||
      answers.length === 0 ||
      session.status === 'RUNNING' ||
      this.isAnsweringLayer(session.layerId) ||
      this.submittingBatchAnswers()
    ) {
      return;
    }

    this.setLayerFlag(this.answeringLayers, session.layerId, true);
    try {
      const body: {
        answers: RepoChatQuestionAnswer[];
        provider?: string;
        model?: string;
      } = { answers };
      const provider = this.selectedProvider().trim();
      const model = this.selectedModel().trim();
      if (provider) body.provider = provider;
      if (model) body.model = model;

      const res = await this.api.answerRepoChatQuestions(wsId, session.layerId, body);
      this.clearQuestionDraftsForLayer(session.layerId);
      if (res.session) {
        this.sessions.update((list) => upsertSessionInList(list, res.session!, false));
      }
      this.pinAndScrollLayerSoon(session.layerId);
      this.toast.success(
        answers.length === 1
          ? `Antwort an „${session.repoName}“ gesendet`
          : `${answers.length} Antworten an „${session.repoName}“ gesendet`,
      );
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Antworten an „${session.repoName}“ konnten nicht gesendet werden`),
      );
    } finally {
      this.setLayerFlag(this.answeringLayers, session.layerId, false);
    }
  }

  async submitBatchAnswers(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    const prepared = this.preparedBatchItems();
    if (!wsId || prepared.length === 0 || this.submittingBatchAnswers()) return;

    this.submittingBatchAnswers.set(true);
    try {
      const body: {
        items: Array<{ layerId: string; answers: RepoChatQuestionAnswer[] }>;
        provider?: string;
        model?: string;
      } = {
        items: prepared.map((item) => ({
          layerId: item.layerId,
          answers: item.answers,
        })),
      };
      const provider = this.selectedProvider().trim();
      const model = this.selectedModel().trim();
      if (provider) body.provider = provider;
      if (model) body.model = model;

      const res = await this.api.answerRepoChatQuestionsBatch(wsId, body);
      const startedLayers =
        Array.isArray(res.startedLayers) && res.startedLayers.length > 0
          ? res.startedLayers
          : prepared.map((item) => item.layerId);

      for (const layerId of startedLayers) {
        this.clearQuestionDraftsForLayer(layerId);
        this.pinAndScrollLayerSoon(layerId);
      }

      if (Array.isArray(res.sessions) && res.sessions.length > 0) {
        this.sessions.update((list) => upsertSessionsInList(list, res.sessions!, false));
      }

      const count = startedLayers.length;
      this.toast.success(
        count === 1
          ? 'Antworten an 1 Repo gesendet'
          : `Antworten an ${count} Repos gesendet`,
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Antworten konnten nicht gesendet werden'));
    } finally {
      this.submittingBatchAnswers.set(false);
    }
  }

  async refresh(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId) return;
    await this.loadSessions(wsId, false);
  }

  toggleLayerSelection(layerId: string): void {
    this.selectedLayerIds.update((list) =>
      list.includes(layerId) ? list.filter((id) => id !== layerId) : [...list, layerId],
    );
  }

  selectCodeRepos(): void {
    const list = this.sessions();
    const concrete = list.filter((s) => !s.readOnly).map((s) => s.layerId);
    this.selectedLayerIds.set(concrete.length > 0 ? concrete : list.map((s) => s.layerId));
  }

  selectAllRepos(): void {
    this.selectedLayerIds.set(this.sessions().map((s) => s.layerId));
  }

  clearSelection(): void {
    this.selectedLayerIds.set([]);
  }

  onProviderOverrideChange(providerId: string): void {
    this.selectedProvider.set(providerId);
    this.selectedModel.set('');
  }

  async sendBroadcast(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    const message = this.broadcastText().trim();
    const layerIds = this.selectedLayerIds();
    if (!wsId || !message || layerIds.length === 0 || this.sendingBroadcast()) {
      return;
    }

    this.sendingBroadcast.set(true);
    try {
      const payload = this.buildSendPayload(message, layerIds);
      const res = await this.api.sendRepoChatMessage(wsId, payload);
      this.broadcastText.set('');

      if (Array.isArray(res.sessions) && res.sessions.length > 0) {
        this.sessions.update((cur) => mergeServerSessionsInList(cur, res.sessions!));
      }

      const started = res.startedLayers?.length ?? layerIds.length;
      for (const id of layerIds) {
        this.clearQuestionDraftsForLayer(id);
        this.pinAndScrollLayerSoon(id);
      }

      this.toast.success(
        started === 1
          ? 'Nachricht an 1 Repo-Chat gesendet'
          : `Nachricht an ${started} Repo-Chats gesendet`,
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Nachricht konnte nicht an die Repo-Chats gesendet werden'));
    } finally {
      this.sendingBroadcast.set(false);
    }
  }

  getDirectDraft(layerId: string): string {
    return this.directDrafts()[layerId] ?? '';
  }

  setDirectDraft(layerId: string, value: string): void {
    this.directDrafts.update((map) => ({ ...map, [layerId]: value }));
  }

  isSendingLayer(layerId: string): boolean {
    return Boolean(this.sendingLayers()[layerId]);
  }

  async sendDirect(session: RepoChatSession): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    const message = this.getDirectDraft(session.layerId).trim();
    if (!wsId || !message || this.isSendingLayer(session.layerId)) return;

    this.setLayerFlag(this.sendingLayers, session.layerId, true);
    try {
      const payload = this.buildSendPayload(message, [session.layerId]);
      const res = await this.api.sendRepoChatMessage(wsId, payload);
      this.setDirectDraft(session.layerId, '');
      this.clearQuestionDraftsForLayer(session.layerId);
      if (Array.isArray(res.sessions) && res.sessions.length > 0) {
        this.sessions.update((cur) => mergeServerSessionsInList(cur, res.sessions!));
      }
      this.pinAndScrollLayerSoon(session.layerId);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Nachricht an „${session.repoName}“ konnte nicht gesendet werden`),
      );
    } finally {
      this.setLayerFlag(this.sendingLayers, session.layerId, false);
    }
  }

  isStoppingLayer(layerId: string): boolean {
    return Boolean(this.stoppingLayers()[layerId]);
  }

  async stopSession(session: RepoChatSession): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.isStoppingLayer(session.layerId)) return;

    this.setLayerFlag(this.stoppingLayers, session.layerId, true);
    try {
      const res = await this.api.stopRepoChat(wsId, session.layerId);
      if (res.session) {
        this.sessions.update((list) => upsertSessionInList(list, res.session!));
      }
      this.toast.info(`Chat für „${session.repoName}“ gestoppt`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Chat für „${session.repoName}“ konnte nicht gestoppt werden`));
    } finally {
      this.setLayerFlag(this.stoppingLayers, session.layerId, false);
    }
  }

  async stopAll(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.stoppingAll()) return;

    this.stoppingAll.set(true);
    try {
      const res = await this.api.stopAllRepoChats(wsId);
      if (Array.isArray(res.sessions) && res.sessions.length > 0) {
        this.sessions.update((cur) => mergeServerSessionsInList(cur, res.sessions!));
      }
      this.toast.info(
        res.stopped === 1 ? '1 laufender Repo-Chat gestoppt' : `${res.stopped} laufende Repo-Chats gestoppt`,
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Laufende Repo-Chats konnten nicht gestoppt werden'));
    } finally {
      this.stoppingAll.set(false);
    }
  }

  isResettingLayer(layerId: string): boolean {
    return Boolean(this.resettingLayers()[layerId]);
  }

  async resetSession(session: RepoChatSession): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.isResettingLayer(session.layerId)) return;

    if (session.messages.length > 0) {
      const confirmed = await firstValueFrom(
        this.dialog.confirm({
          title: `Chat für „${session.repoName}“ zurücksetzen?`,
          body: 'Der bisherige Gesprächsverlauf und die verknüpfte CLI-Session werden zurückgesetzt. Die nächste Nachricht startet eine frische Session.',
          confirmLabel: 'Zurücksetzen',
          cancelLabel: 'Abbrechen',
          danger: true,
        }),
      );
      if (!confirmed) return;
    }

    this.setLayerFlag(this.resettingLayers, session.layerId, true);
    try {
      const res = await this.api.resetRepoChat(wsId, session.layerId);
      if (res.session) {
        this.sessions.update((list) => upsertSessionInList(list, res.session!));
      }
      this.clearQuestionDraftsForLayer(session.layerId);
      this.dismissCardFallback(session.layerId);
      this.toast.success(`Neuer Chat für „${session.repoName}“ gestartet`);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Chat für „${session.repoName}“ konnte nicht zurückgesetzt werden`),
      );
    } finally {
      this.setLayerFlag(this.resettingLayers, session.layerId, false);
    }
  }

  isTerminalLaunching(layerId: string): boolean {
    return Boolean(this.terminalLaunchingLayers()[layerId]);
  }

  async openInTerminal(session: RepoChatSession): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.isTerminalLaunching(session.layerId)) return;

    this.setLayerFlag(this.terminalLaunchingLayers, session.layerId, true);
    try {
      const body = this.buildTerminalBody();
      const res = await this.api.openRepoChatTerminal(wsId, session.layerId, body);
      if (res.launched) {
        this.dismissCardFallback(session.layerId);
        const termName = res.terminal ? ` (${res.terminal})` : '';
        this.toast.success(`Terminal${termName} für „${session.repoName}“ geöffnet`);
      } else {
        const cmd = res.command || session.resumeCommand;
        this.cardFallbacks.update((map) => ({
          ...map,
          [session.layerId]: { ...res, command: cmd },
        }));
        const copied = cmd ? await copyToClipboard(cmd) : false;
        this.toast.info(
          copied
            ? `Kein lokales Terminal verfügbar — Resume-Befehl für „${session.repoName}“ in Zwischenablage kopiert`
            : `Kein lokales Terminal verfügbar — Befehl wird im Chat-Panel angezeigt`,
        );
      }
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Terminal für „${session.repoName}“ konnte nicht geöffnet werden`),
      );
    } finally {
      this.setLayerFlag(this.terminalLaunchingLayers, session.layerId, false);
    }
  }

  async openAllInTerminals(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.openingAllTerminals()) return;

    const selected = this.selectedLayerIds();
    const concrete = this.sessions()
      .filter((s) => !s.readOnly)
      .map((s) => s.layerId);
    const targetLayers =
      selected.length > 0
        ? selected
        : concrete.length > 0
          ? concrete
          : this.sessions().map((s) => s.layerId);

    if (targetLayers.length === 0) return;

    this.openingAllTerminals.set(true);
    try {
      const res = await this.api.openRepoChatTerminals(wsId, {
        layerIds: targetLayers,
        ...this.buildTerminalBody(),
      });
      const results = res.results ?? [];
      const launched = res.launchedCount ?? results.filter((r) => r.launched).length;
      const notLaunched = results.filter((r) => !r.launched);

      if (notLaunched.length > 0) {
        this.terminalFallbackResults.set(notLaunched);
        const combined = notLaunched.map((r) => r.command).filter(Boolean).join('\n');
        const copied = combined ? await copyToClipboard(combined) : false;
        if (launched > 0) {
          this.toast.warning(
            `${launched} Terminal(s) geöffnet · ${notLaunched.length} als Befehl bereitgestellt`,
          );
        } else {
          this.toast.info(
            copied
              ? `${notLaunched.length} Terminal-Befehl(e) in Zwischenablage kopiert`
              : `${notLaunched.length} Terminal-Befehl(e) zum Kopieren bereitgestellt`,
          );
        }
      } else {
        this.terminalFallbackResults.set([]);
        this.toast.success(
          launched === 1
            ? '1 Terminal-Fenster geöffnet'
            : `${launched} Terminal-Fenster geöffnet`,
        );
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Terminals konnten nicht geöffnet werden'));
    } finally {
      this.openingAllTerminals.set(false);
    }
  }

  async copyResumeCommand(session: RepoChatSession): Promise<void> {
    const cmd = session.resumeCommand?.trim();
    if (!cmd) {
      this.toast.warning(`Kein Resume-Befehl für „${session.repoName}“ vorhanden`);
      return;
    }
    await this.copyText(cmd, `Befehl für „${session.repoName}“ kopiert`);
  }

  async copyText(text: string, successMessage: string): Promise<void> {
    const ok = text ? await copyToClipboard(text) : false;
    if (ok) {
      this.toast.success(successMessage);
    } else {
      this.toast.error('Zwischenablage nicht verfügbar — bitte Befehl manuell markieren');
    }
  }

  cardFallbackCommand(layerId: string): RepoChatTerminalResult | null {
    return this.cardFallbacks()[layerId] ?? null;
  }

  dismissCardFallback(layerId: string): void {
    this.cardFallbacks.update((map) => {
      if (!(layerId in map)) return map;
      const next = { ...map };
      delete next[layerId];
      return next;
    });
  }

  dismissTerminalFallbacks(): void {
    this.terminalFallbackResults.set([]);
  }

  private async loadSessions(wsId: string, resetSelection: boolean): Promise<void> {
    const seq = ++this.loadSeq;
    this.loading.set(true);
    this.loadError.set('');

    try {
      const res = await this.api.listRepoChats(wsId);
      if (seq !== this.loadSeq || wsId !== this.activeWorkspaceId) return;

      const list = (res.sessions ?? []).map((s) => normalizeSession(s));
      if (resetSelection) {
        this.sessions.set(list);
      } else {
        this.sessions.update((cur) => mergeServerSessionsInList(cur, list));
      }

      const validIds = new Set(list.map((s) => s.layerId));
      const currentSelected = this.selectedLayerIds().filter((id) => validIds.has(id));
      if (resetSelection || currentSelected.length === 0) {
        const concrete = list.filter((s) => !s.readOnly).map((s) => s.layerId);
        this.selectedLayerIds.set(concrete.length > 0 ? concrete : list.map((s) => s.layerId));
      } else {
        this.selectedLayerIds.set(currentSelected);
      }

      const currentFocus = this.focusedLayerId();
      if (!currentFocus || !validIds.has(currentFocus)) {
        const firstConcrete = list.find((s) => !s.readOnly) ?? list[0];
        this.focusedLayerId.set(firstConcrete?.layerId ?? '');
      }

      this.scrollAllPinnedSoon();
      if (this.shouldFocusComposer) {
        this.shouldFocusComposer = false;
        this.focusBroadcastInputSoon();
      }
    } catch (err: unknown) {
      if (seq !== this.loadSeq || wsId !== this.activeWorkspaceId) return;
      this.loadError.set(extractError(err, 'Repo-Chats konnten nicht geladen werden.'));
    } finally {
      if (seq === this.loadSeq) {
        this.loading.set(false);
      }
    }
  }

  private buildSendPayload(
    message: string,
    layerIds: string[],
  ): {
    layerIds: string[];
    message: string;
    provider?: string;
    model?: string;
  } {
    const body: {
      layerIds: string[];
      message: string;
      provider?: string;
      model?: string;
    } = {
      layerIds,
      message,
    };
    const provider = this.selectedProvider().trim();
    const model = this.selectedModel().trim();
    if (provider) body.provider = provider;
    if (model) body.model = model;
    return body;
  }

  private buildTerminalBody(): { provider?: string; model?: string } {
    const body: { provider?: string; model?: string } = {};
    const provider = this.selectedProvider().trim();
    const model = this.selectedModel().trim();
    if (provider) body.provider = provider;
    if (model) body.model = model;
    return body;
  }

  private setLayerFlag(
    sig: ReturnType<typeof signal<Record<string, boolean>>>,
    layerId: string,
    value: boolean,
  ): void {
    sig.update((map) => {
      if (value) {
        return { ...map, [layerId]: true };
      }
      if (!(layerId in map)) return map;
      const next = { ...map };
      delete next[layerId];
      return next;
    });
  }

  private findCard(layerId: string): RepoChatCardComponent | undefined {
    return this.chatCards().find((c) => c.session().layerId === layerId);
  }

  private pinAndScrollLayerSoon(layerId: string): void {
    queueMicrotask(() => {
      this.findCard(layerId)?.pinToBottomAndScroll();
    });
  }

  private scrollLayerToBottomSoon(layerId: string, force = false): void {
    queueMicrotask(() => {
      this.findCard(layerId)?.scrollToBottom(force);
    });
  }

  private scrollAllPinnedSoon(): void {
    queueMicrotask(() => {
      for (const card of this.chatCards()) {
        card.scrollToBottom(false);
      }
    });
  }

  private focusBroadcastInputSoon(): void {
    queueMicrotask(() => {
      this.broadcastComp()?.focusInput();
    });
  }

  private readStoredViewMode(): RepoChatViewMode {
    try {
      return localStorage.getItem(VIEW_MODE_STORAGE_KEY) === 'focus' ? 'focus' : 'split';
    } catch {
      return 'split';
    }
  }

  private persistViewMode(mode: RepoChatViewMode): void {
    try {
      localStorage.setItem(VIEW_MODE_STORAGE_KEY, mode);
    } catch {
      // ignore storage restrictions
    }
  }
}
