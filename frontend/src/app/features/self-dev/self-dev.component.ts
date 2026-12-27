import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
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
  ZMetric,
  ZMetrics,
  ZPageHeader,
  ZPanel,
  ZSegment,
  ZSkeleton,
  ZToast,
} from 'zenit-ui';
import { BusEvent, ModelOption, ProviderStatus, Workspace } from '../../core/models';
import { SelfDevApiService } from '../../core/selfdev-api.service';
import {
  SelfDevAutoLoopRequest,
  SelfDevPromoteRequest,
  SelfDevRun,
  SelfDevStatus,
  SelfDevVerifyRequest,
} from '../../core/selfdev.models';
import { WorkstationStateService } from '../../core/stream.service';
import { copyToClipboard } from '../../core/utils/clipboard.util';
import { extractError } from '../../core/utils/error.util';
import {
  SelfDevControlsTabComponent,
  VerifyTriggerEvent,
} from './self-dev-controls-tab.component';
import { SelfDevHistoryTabComponent } from './self-dev-history-tab.component';
import { SelfDevLoopTabComponent } from './self-dev-loop-tab.component';
import {
  CopyRequestEvent,
  SelfDevRunPanelComponent,
} from './self-dev-run-panel.component';
import {
  SelfDevTab,
  TASK_PRESETS,
  TaskPreset,
  VIEW_TAB_OPTIONS,
  VerifyPresetId,
  appendBoundedStream,
  clampMaxIterations,
  devStackMetricSub,
  devStackMetricValue,
  formatDuration,
  formatStepRatio,
  formatVersion,
  gitMetricSub,
  isSelfDevRun,
  isSelfDevTab,
  lastRunMetricSub,
  lastRunMetricValue,
  matchesZenitOpsWorkspace,
  parsePromotePort,
  preferRicherRun,
  prodMetricSub,
  runKindLabel,
  sortAndMergeRuns,
} from './self-dev-ui.util';

@Component({
  selector: 'app-self-dev',
  standalone: true,
  imports: [
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZMetrics,
    ZMetric,
    ZSegment,
    ZButton,
    ZBadge,
    ZIcon,
    ZAlert,
    ZAlertAction,
    ZEmptyState,
    ZEmptyAction,
    ZSkeleton,
    SelfDevLoopTabComponent,
    SelfDevControlsTabComponent,
    SelfDevHistoryTabComponent,
    SelfDevRunPanelComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './self-dev.component.html',
  styleUrl: './self-dev.component.css',
})
export class SelfDevComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(SelfDevApiService);
  private readonly dialog = inject(ZDialog);
  private readonly toast = inject(ZToast);
  private readonly destroyRef = inject(DestroyRef);

  readonly viewTabOptions = VIEW_TAB_OPTIONS;
  readonly isMac =
    typeof navigator !== 'undefined' &&
    /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent);
  readonly submitHint = this.isMac ? '⌘+Enter' : 'Strg+Enter';

  // Presentation helpers exposed to shell template
  readonly formatVersion = formatVersion;
  readonly gitMetricSub = gitMetricSub;
  readonly devStackMetricValue = devStackMetricValue;
  readonly devStackMetricSub = devStackMetricSub;
  readonly lastRunMetricValue = lastRunMetricValue;
  readonly lastRunMetricSub = lastRunMetricSub;
  readonly prodMetricSub = prodMetricSub;
  readonly formatStepRatio = formatStepRatio;
  readonly formatDuration = formatDuration;
  readonly runKindLabel = runKindLabel;

  // Core data & loading signals
  readonly status = signal<SelfDevStatus | null>(null);
  readonly loading = signal<boolean>(false);
  readonly loadError = signal<string>('');
  readonly activeTab = signal<SelfDevTab>('loop');
  readonly wideRunView = signal<boolean>(false);

  // Selected & live runs
  readonly selectedRunId = signal<string>('');
  readonly detailedRunById = signal<Record<string, SelfDevRun>>({});
  readonly loadingRunDetail = signal<boolean>(false);
  readonly liveAgentStreamByRun = signal<Record<string, string>>({});

  // Tab 1: Auto-loop form signals
  readonly loopTask = signal<string>('');
  readonly selectedPresetId = signal<string>('');
  readonly loopProvider = signal<string>('');
  readonly loopModel = signal<string>('');
  readonly loopMaxIterations = signal<number>(3);
  readonly loopFastVerify = signal<boolean>(true);
  readonly loopWithBrowser = signal<boolean>(true);
  readonly loopAutoPromote = signal<boolean>(false);

  // Tab 2: Promote form signals
  readonly promotePort = signal<string>('3333');
  readonly promoteSkipVerify = signal<boolean>(false);
  readonly promoteNoRestart = signal<boolean>(false);
  readonly promoteWithBrowser = signal<boolean>(false);

  // Action busy flags
  readonly startingAutoLoop = signal<boolean>(false);
  readonly startingDevStack = signal<boolean>(false);
  readonly stoppingDevStack = signal<boolean>(false);
  readonly startingVerifyPreset = signal<VerifyPresetId | null>(null);
  readonly startingPromote = signal<boolean>(false);
  readonly startingRollback = signal<boolean>(false);
  readonly cancelingRun = signal<boolean>(false);

  // Restart countdown signals
  readonly restartBannerRunId = signal<string>('');
  readonly reconnectSecondsLeft = signal<number>(0);

  // Derived signals
  readonly availableProviders = computed<ProviderStatus[]>(() => {
    const list = this.state.providers();
    const installed = list.filter((p) => p.found);
    return installed.length > 0 ? installed : list;
  });

  readonly effectiveProviderId = computed<string>(() => {
    const chosen = this.loopProvider().trim();
    if (chosen) return chosen;
    return (
      this.state.activeProvider().trim() ||
      this.state.selectedWorkspace()?.defaultProvider?.trim() ||
      ''
    );
  });

  readonly defaultProviderLabel = computed<string>(() => {
    const id =
      this.state.activeProvider().trim() ||
      this.state.selectedWorkspace()?.defaultProvider?.trim() ||
      'Standard';
    const match = this.state.providers().find((p) => p.id === id);
    return match?.name || id;
  });

  readonly selectedProviderModels = computed<ModelOption[]>(() => {
    const id = this.effectiveProviderId();
    const provider = this.state.providers().find((p) => p.id === id);
    return provider?.models ?? [];
  });

  readonly zenitOpsCandidateWorkspace = computed<Workspace | null>(() => {
    const currentId = this.state.selectedWorkspaceIdResolved();
    const list = this.state.workspaces();
    return list.find((w) => w.id !== currentId && matchesZenitOpsWorkspace(w)) ?? null;
  });

  readonly activeRun = computed<SelfDevRun | null>(() => {
    const s = this.status();
    if (!s?.activeRun) return null;
    return s.activeRun.status === 'RUNNING' ? s.activeRun : null;
  });

  readonly lastRunSummary = computed<SelfDevRun | null>(
    () => this.activeRun() ?? this.status()?.lastRun ?? null,
  );

  readonly isAnyRunActive = computed<boolean>(() => this.activeRun() !== null);

  readonly allRuns = computed<SelfDevRun[]>(() =>
    sortAndMergeRuns(this.status(), this.detailedRunById()),
  );

  readonly displayedRun = computed<SelfDevRun | null>(() => {
    const runs = this.allRuns();
    if (runs.length === 0) return null;
    const targetId = this.selectedRunId().trim();
    if (targetId) {
      const exact = runs.find((r) => r.id === targetId);
      if (exact) return exact;
    }
    const active = this.activeRun();
    if (active) {
      return runs.find((r) => r.id === active.id) ?? active;
    }
    const lastId = this.status()?.lastRun?.id;
    if (lastId) {
      const foundLast = runs.find((r) => r.id === lastId);
      if (foundLast) return foundLast;
    }
    return runs[0];
  });

  readonly readyToPromoteRun = computed<SelfDevRun | null>(() => {
    const current = this.displayedRun();
    if (current?.status === 'READY_TO_PROMOTE') return current;
    const last = this.status()?.lastRun;
    if (last?.status === 'READY_TO_PROMOTE') return last;
    return null;
  });

  readonly restartBannerActive = computed<boolean>(() => {
    const run = this.displayedRun();
    if (run?.restartScheduled) return true;
    const last = this.status()?.lastRun;
    if (last?.restartScheduled) return true;
    return this.restartBannerRunId().length > 0;
  });

  readonly promotePortNumber = computed<number>(() =>
    parsePromotePort(this.promotePort(), this.status()?.prod?.port),
  );

  readonly canStartAutoLoop = computed<boolean>(
    () =>
      !this.startingAutoLoop() &&
      !this.isAnyRunActive() &&
      this.loopTask().trim().length > 0 &&
      Boolean(this.state.selectedWorkspaceIdResolved()) &&
      Boolean(this.status()?.isZenitOpsRepo),
  );

  private activeWorkspaceId = '';
  private loadSeq = 0;
  private promotePortDirty = false;
  private readonly processedEventIds = new Set<string>();
  private readonly notifiedFinishedRunIds = new Set<string>();
  private reconnectTimer: ReturnType<typeof setInterval> | null = null;
  private fallbackPollTimer: ReturnType<typeof setInterval> | null = null;

  constructor() {
    this.destroyRef.onDestroy(() => {
      this.stopReconnectTimer();
      this.stopFallbackPoll();
    });

    // Reload status whenever the active workspace changes (with sequence guard).
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      untracked(() => {
        if (wsId === this.activeWorkspaceId && this.status() !== null) {
          return;
        }
        this.activeWorkspaceId = wsId;
        this.loadSeq += 1;
        this.processedEventIds.clear();
        this.notifiedFinishedRunIds.clear();
        this.promotePortDirty = false;
        this.selectedRunId.set('');
        this.detailedRunById.set({});
        this.liveAgentStreamByRun.set({});
        this.restartBannerRunId.set('');
        this.stopReconnectTimer();
        this.stopFallbackPoll();
        this.loadError.set('');

        if (!wsId) {
          this.status.set(null);
          return;
        }

        for (const ev of this.state.activeEvents()) {
          if (ev.id) this.processedEventIds.add(ev.id);
        }
        const latest = this.state.lastEvent();
        if (latest?.id) this.processedEventIds.add(latest.id);

        this.status.set(null);
        void this.loadStatus(wsId, false);
      });
    });

    // React to live self-dev BusEvents in real time.
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      const lastEv = this.state.lastEvent();
      const activeEvents = this.state.activeEvents();
      if (!wsId) return;

      untracked(() => {
        if (wsId !== this.activeWorkspaceId) return;

        const candidates: BusEvent[] = [...activeEvents];
        if (lastEv && (!lastEv.id || !candidates.some((c) => c.id === lastEv.id))) {
          candidates.push(lastEv);
        }

        for (const ev of candidates) {
          if (ev.id && this.processedEventIds.has(ev.id)) continue;
          if (ev.id) this.processedEventIds.add(ev.id);

          if (ev.workspaceId && ev.workspaceId !== wsId) continue;
          if (ev.data?.['selfDev'] !== true) continue;

          this.handleSelfDevEvent(wsId, ev);
        }

        if (this.processedEventIds.size > 1500) {
          const keep = new Set(activeEvents.map((e) => e.id).filter(Boolean));
          if (lastEv?.id) keep.add(lastEv.id);
          this.processedEventIds.clear();
          for (const id of keep) {
            this.processedEventIds.add(id);
          }
        }
      });
    });

    // Light fallback polling ONLY while a run is active and WS/SSE stream is disconnected.
    effect(() => {
      const running = this.isAnyRunActive();
      const connected = this.state.wsConnected();
      const wsId = this.state.selectedWorkspaceIdResolved();
      untracked(() => {
        if (running && !connected && wsId) {
          this.startFallbackPoll(wsId);
        } else {
          this.stopFallbackPoll();
        }
      });
    });
  }

  setActiveTab(value: string): void {
    if (isSelfDevTab(value)) {
      this.activeTab.set(value);
    }
  }

  toggleWideRunView(): void {
    this.wideRunView.update((v) => !v);
  }

  switchToWorkspace(ws: Workspace): void {
    this.state.selectWorkspace(ws.id);
    this.toast.info(`Workspace gewechselt zu „${ws.name}“`);
  }

  applyTaskPreset(preset: TaskPreset): void {
    this.selectedPresetId.set(preset.id);
    this.loopTask.set(preset.prompt);
  }

  onLoopTaskChange(value: string): void {
    this.loopTask.set(value);
    const matching = TASK_PRESETS.find((p) => p.prompt === value);
    this.selectedPresetId.set(matching ? matching.id : '');
  }

  onLoopProviderChange(value: string): void {
    this.loopProvider.set(value);
    this.loopModel.set('');
  }

  setLoopMaxIterations(raw: unknown): void {
    const clamped = clampMaxIterations(raw);
    if (clamped !== null) {
      this.loopMaxIterations.set(clamped);
    }
  }

  onPromotePortChange(raw: unknown): void {
    this.promotePortDirty = true;
    this.promotePort.set(String(raw ?? ''));
  }

  onVerifyTrigger(event: VerifyTriggerEvent): void {
    void this.startVerify(event.preset, event.req);
  }

  onCopyRequested(event: CopyRequestEvent): void {
    void this.copyText(event.text, event.successMessage);
  }

  async refreshStatus(quiet = false): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId) return;
    await this.loadStatus(wsId, quiet);
  }

  private async loadStatus(wsId: string, quiet: boolean): Promise<void> {
    const seq = ++this.loadSeq;
    if (!quiet) {
      this.loading.set(true);
    }
    try {
      const next = await this.api.getStatus(wsId);
      if (seq !== this.loadSeq || wsId !== this.activeWorkspaceId) {
        return;
      }
      this.applyStatusSnapshot(next);
      this.loadError.set('');
    } catch (err: unknown) {
      if (seq !== this.loadSeq || wsId !== this.activeWorkspaceId) {
        return;
      }
      const msg = extractError(err, 'Self-Dev-Status konnte nicht abgerufen werden');
      this.loadError.set(msg);
      if (!quiet) {
        this.toast.error(msg);
      }
    } finally {
      if (seq === this.loadSeq && !quiet) {
        this.loading.set(false);
      }
    }
  }

  private applyStatusSnapshot(next: SelfDevStatus): void {
    this.status.set(next);

    if (!this.promotePortDirty && next.prod?.port) {
      this.promotePort.set(String(next.prod.port));
    }

    // Seed detailed map with runs carrying full steps so updates preserve details.
    const nextDetailed: Record<string, SelfDevRun> = { ...this.detailedRunById() };
    const candidates = [next.activeRun, next.lastRun, ...(next.recentRuns ?? [])];
    for (const run of candidates) {
      if (run?.id) {
        nextDetailed[run.id] = preferRicherRun(nextDetailed[run.id], run);
      }
    }
    this.detailedRunById.set(nextDetailed);

    if (next.activeRun?.status === 'RUNNING') {
      if (!this.selectedRunId()) {
        this.selectedRunId.set(next.activeRun.id);
      }
    } else if (!this.selectedRunId() && next.lastRun?.id) {
      this.selectedRunId.set(next.lastRun.id);
    }

    if (next.lastRun?.restartScheduled && next.lastRun.id !== this.restartBannerRunId()) {
      this.restartBannerRunId.set(next.lastRun.id);
      this.startReconnectTimer();
    }
  }

  private handleSelfDevEvent(wsId: string, ev: BusEvent): void {
    const data = ev.data ?? {};
    const kind = typeof data['kind'] === 'string' ? data['kind'] : '';
    const rawRun = data['run'];

    if (isSelfDevRun(rawRun)) {
      this.upsertRun(rawRun);
    }

    if (kind === 'agent_delta' && typeof data['delta'] === 'string' && data['delta'].length > 0) {
      const runId =
        (typeof data['runId'] === 'string' && data['runId']) ||
        ev.runId ||
        this.activeRun()?.id ||
        this.selectedRunId();
      if (runId) {
        this.appendAgentDelta(runId, data['delta']);
      }
    }

    if (kind === 'done') {
      const finishedRun = isSelfDevRun(rawRun) ? rawRun : this.displayedRun();
      if (finishedRun?.id && !this.notifiedFinishedRunIds.has(finishedRun.id)) {
        this.notifiedFinishedRunIds.add(finishedRun.id);
        this.notifyRunFinished(finishedRun);
      }
      if (finishedRun?.restartScheduled) {
        this.restartBannerRunId.set(finishedRun.id);
        this.startReconnectTimer();
      }
      void this.loadStatus(wsId, true);
    }
  }

  private upsertRun(run: SelfDevRun): void {
    const prevActiveId = this.activeRun()?.id ?? '';
    const wasFollowingActive = !this.selectedRunId() || this.selectedRunId() === prevActiveId;

    this.detailedRunById.update((map) => ({
      ...map,
      [run.id]: preferRicherRun(map[run.id], run),
    }));

    this.status.update((cur) => {
      if (!cur) return cur;
      const existingRecent = cur.recentRuns ?? [];
      const idx = existingRecent.findIndex((r) => r.id === run.id);
      const nextRecent =
        idx >= 0
          ? existingRecent.map((r, i) => (i === idx ? run : r))
          : [run, ...existingRecent].slice(0, 30);

      const nextActive =
        run.status === 'RUNNING'
          ? run
          : cur.activeRun?.id === run.id
            ? null
            : cur.activeRun;

      const nextLast = run.status !== 'RUNNING' ? run : cur.lastRun;

      return {
        ...cur,
        activeRun: nextActive,
        lastRun: nextLast,
        recentRuns: nextRecent,
      };
    });

    if (run.status === 'RUNNING' && wasFollowingActive) {
      this.selectedRunId.set(run.id);
    } else if (!this.selectedRunId()) {
      this.selectedRunId.set(run.id);
    }
  }

  private appendAgentDelta(runId: string, delta: string): void {
    this.liveAgentStreamByRun.update((map) => ({
      ...map,
      [runId]: appendBoundedStream(map[runId] ?? '', delta),
    }));
  }

  private notifyRunFinished(run: SelfDevRun): void {
    const label = runKindLabel(run.kind);
    switch (run.status) {
      case 'READY_TO_PROMOTE':
        this.toast.success(`${label} erfolgreich — bereit zum sicheren Promoten`);
        break;
      case 'PASSED':
        this.toast.success(run.summary || `${label} erfolgreich abgeschlossen`);
        break;
      case 'FAILED':
        this.toast.error(run.error || `${label} fehlgeschlagen`);
        break;
      case 'CANCELED':
        this.toast.info(`${label} abgebrochen`);
        break;
      default:
        break;
    }
  }

  async startDevStack(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.startingDevStack()) return;
    this.startingDevStack.set(true);
    try {
      const res = await this.api.startDevStack(wsId);
      if (res.status) {
        this.applyStatusSnapshot(res.status);
      }
      const started = res.started ?? [];
      this.toast.success(
        started.length > 0
          ? `Dev-Stack gestartet: ${started.join(', ')}`
          : 'Isolierter Dev-Stack (:3334 / :4200) läuft bereits',
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Dev-Stack konnte nicht gestartet werden'));
    } finally {
      this.startingDevStack.set(false);
    }
  }

  async stopDevStack(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.stoppingDevStack()) return;
    this.stoppingDevStack.set(true);
    try {
      const res = await this.api.stopDevStack(wsId);
      if (res.status) {
        this.applyStatusSnapshot(res.status);
      }
      const stopped = res.stopped ?? [];
      this.toast.info(
        stopped.length > 0
          ? `Dev-Stack gestoppt: ${stopped.join(', ')}`
          : 'Keine laufenden Dev-Stack-Services aktiv',
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Dev-Stack konnte nicht gestoppt werden'));
    } finally {
      this.stoppingDevStack.set(false);
    }
  }

  async startAutoLoop(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    const task = this.loopTask().trim();
    if (!wsId || !task || this.startingAutoLoop() || this.isAnyRunActive()) return;

    if (this.loopAutoPromote()) {
      const confirmed = await firstValueFrom(
        this.dialog.confirm({
          title: 'Autonomen Loop mit Auto-Promote starten?',
          body:
            'Wenn alle Compiler-, Test- und Browser-Gates 100 % grün sind, wird die neue Binary automatisch auf :' +
            String(this.status()?.prod?.port || 3333) +
            ' installiert und der Daemon neu gestartet (mit *.prev Backup & automatischem Rollback bei Fehler).',
          confirmLabel: 'Mit Auto-Promote starten',
          cancelLabel: 'Abbrechen',
        }),
      );
      if (!confirmed) return;
    }

    const req: SelfDevAutoLoopRequest = {
      task,
      provider: this.effectiveProviderId() || undefined,
      model: this.loopModel().trim() || undefined,
      maxIterations: this.loopMaxIterations(),
      fastVerify: this.loopFastVerify(),
      withBrowser: this.loopWithBrowser(),
      autoPromote: this.loopAutoPromote(),
      port: this.status()?.prod?.port || 3333,
    };

    this.startingAutoLoop.set(true);
    try {
      const res = await this.api.startAutoImprove(wsId, req);
      if (res.run) {
        this.liveAgentStreamByRun.update((map) => ({ ...map, [res.run.id]: '' }));
        this.upsertRun(res.run);
        this.selectedRunId.set(res.run.id);
      }
      this.toast.info('Autonomer Self-Improve-Loop gestartet');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Autonomer Loop konnte nicht gestartet werden'));
    } finally {
      this.startingAutoLoop.set(false);
    }
  }

  async startVerify(preset: VerifyPresetId, req: SelfDevVerifyRequest): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || this.startingVerifyPreset() !== null || this.isAnyRunActive()) return;

    this.startingVerifyPreset.set(preset);
    try {
      const res = await this.api.startVerify(wsId, req);
      if (res.run) {
        this.upsertRun(res.run);
        this.selectedRunId.set(res.run.id);
      }
      this.toast.info('Verifikation gestartet');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Verifikation konnte nicht gestartet werden'));
    } finally {
      this.startingVerifyPreset.set(null);
    }
  }

  async promoteReadyRun(): Promise<void> {
    await this.confirmAndPromote(true);
  }

  async confirmAndPromote(fromReadyBanner: boolean): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    const s = this.status();
    if (!wsId || !s || this.startingPromote() || this.isAnyRunActive()) return;

    const port = fromReadyBanner ? s.prod?.port || 3333 : this.promotePortNumber();
    const skipVerify = fromReadyBanner ? true : this.promoteSkipVerify();
    const noRestart = fromReadyBanner ? false : this.promoteNoRestart();
    const withBrowser = fromReadyBanner ? false : this.promoteWithBrowser();

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Neue Binary sicher auf :${port} promoten?`,
        body: noRestart
          ? `Die aktuelle Binary wird als *.prev gesichert und die neue Single-Binary ohne automatischen Daemon-Neustart installiert.`
          : `Die aktuelle Binary wird als *.prev gesichert, atomar ersetzt und der Dienst auf :${port} neu gestartet. Bei fehlgeschlagenem /api/health-Check erfolgt ein automatisches Rollback auf *.prev.`,
        confirmLabel: `Auf :${port} promoten`,
        cancelLabel: 'Abbrechen',
      }),
    );
    if (!confirmed) return;

    const req: SelfDevPromoteRequest = {
      targetBinary: s.targetBinary || undefined,
      port,
      skipVerify,
      withBrowser,
      noRestart,
    };

    this.startingPromote.set(true);
    try {
      const res = await this.api.startPromote(wsId, req);
      if (res.run) {
        this.upsertRun(res.run);
        this.selectedRunId.set(res.run.id);
        if (res.run.restartScheduled) {
          this.restartBannerRunId.set(res.run.id);
          this.startReconnectTimer();
        }
      }
      this.toast.info(`Self-Promote auf :${port} gestartet`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Self-Promote konnte nicht gestartet werden'));
    } finally {
      this.startingPromote.set(false);
    }
  }

  async confirmAndRollback(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    const s = this.status();
    if (!wsId || !s?.hasBackup || this.startingRollback() || this.isAnyRunActive()) return;

    const port = this.promotePortNumber();
    const noRestart = this.promoteNoRestart();

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: 'Rollback auf vorherige Binary (*.prev) durchführen?',
        body: `Die gesicherte Backup-Binary (${s.backupBinary || '*.prev'}) wird wiederhergestellt${
          noRestart
            ? ' (ohne automatischen Neustart).'
            : ` und der Dienst auf :${port} neu gestartet.`
        }`,
        confirmLabel: 'Rollback ausführen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.startingRollback.set(true);
    try {
      const res = await this.api.rollback(wsId, {
        targetBinary: s.targetBinary || undefined,
        port,
        noRestart,
      });
      if (res.run) {
        this.upsertRun(res.run);
        this.selectedRunId.set(res.run.id);
        if (res.run.restartScheduled) {
          this.restartBannerRunId.set(res.run.id);
          this.startReconnectTimer();
        }
      }
      this.toast.info('Rollback auf *.prev ausgelöst');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Rollback konnte nicht ausgeführt werden'));
    } finally {
      this.startingRollback.set(false);
    }
  }

  async cancelActiveRun(): Promise<void> {
    const run = this.activeRun();
    if (!run) return;
    await this.cancelRunById(run.id);
  }

  async cancelRunById(runId: string): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId || !runId || this.cancelingRun()) return;

    this.cancelingRun.set(true);
    try {
      const res = await this.api.cancelRun(wsId, runId);
      if (res.run) {
        this.upsertRun(res.run);
      }
      this.toast.info(res.canceled ? 'Lauf abgebrochen' : 'Abbruch angefordert');
      void this.loadStatus(wsId, true);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Lauf konnte nicht abgebrochen werden'));
    } finally {
      this.cancelingRun.set(false);
    }
  }

  focusActiveRun(): void {
    const live = this.activeRun();
    if (live) {
      this.selectedRunId.set(live.id);
    }
  }

  async selectRun(run: SelfDevRun): Promise<void> {
    this.selectedRunId.set(run.id);
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId) return;

    this.loadingRunDetail.set(true);
    try {
      const res = await this.api.getRun(wsId, run.id);
      if (res.run) {
        this.upsertRun(res.run);
      }
    } catch {
      // Keep cached run snapshot if detail request fails
    } finally {
      this.loadingRunDetail.set(false);
    }
  }

  reloadPage(): void {
    this.stopReconnectTimer();
    if (typeof window !== 'undefined') {
      window.location.reload();
    }
  }

  stopReconnectTimer(): void {
    if (this.reconnectTimer) {
      clearInterval(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    this.reconnectSecondsLeft.set(0);
  }

  private startReconnectTimer(): void {
    this.stopReconnectTimer();
    this.reconnectSecondsLeft.set(8);
    this.reconnectTimer = setInterval(() => {
      const remaining = this.reconnectSecondsLeft() - 1;
      if (remaining <= 0) {
        this.stopReconnectTimer();
        void this.probeHealthAndRefresh();
      } else {
        this.reconnectSecondsLeft.set(remaining);
      }
    }, 1000);
  }

  private async probeHealthAndRefresh(): Promise<void> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!wsId) return;
    try {
      await this.loadStatus(wsId, true);
    } catch {
      // User can still reload manually via the banner action
    }
  }

  private startFallbackPoll(wsId: string): void {
    if (this.fallbackPollTimer) return;
    this.fallbackPollTimer = setInterval(() => {
      if (this.activeWorkspaceId !== wsId || !this.isAnyRunActive()) {
        this.stopFallbackPoll();
        return;
      }
      void this.loadStatus(wsId, true);
    }, 4000);
  }

  private stopFallbackPoll(): void {
    if (this.fallbackPollTimer) {
      clearInterval(this.fallbackPollTimer);
      this.fallbackPollTimer = null;
    }
  }

  async copyText(text: string, successMessage: string): Promise<void> {
    if (!text) return;
    const copied = await copyToClipboard(text);
    if (copied) {
      this.toast.success(successMessage);
    } else {
      this.toast.warning('Zwischenablage im Browser nicht verfügbar');
    }
  }
}
