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
import { CdkMenuTrigger } from '@angular/cdk/menu';
import { Router, RouterLink } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZEmptyState,
  ZIcon,
  ZPageHeader,
  ZToast,
  Z_MENU,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  AgentFile,
  ContextBreakdown,
  ContextOptions,
  ContextPressure,
  Job,
  ModelOption,
  SubagentRun,
  WorkflowTemplate,
} from '../../core/models';
import { MissionControlComposerPanelComponent } from './mission-control-composer-panel.component';
import { MissionControlHarnessPanelComponent } from './mission-control-harness-panel.component';
import { MissionControlQueuePanelComponent } from './mission-control-queue-panel.component';
import { MissionControlStreamPanelComponent } from './mission-control-stream-panel.component';
import {
  ContextOptionKey,
  DEFAULT_EVENT_TYPE_FILTER,
  DEFAULT_PROVIDER_ID,
  HarnessDocName,
  buildContextOptions,
  buildSessionMarkdownFilename,
  buildSessionMarkdownReport,
  contextPressureBadgeStatus,
  createSubagentTemplate,
  extractApiErrorMessage,
  filterBusEvents,
  isEffortDisabled,
  isTerminalBusEvent,
  jobSummary,
  normalizeSubagentFilename,
  resolveCrossRepoStartLayer,
  resolveEffectiveProvider,
  resolveModelsForProvider,
  stripMdExtension,
} from './mission-control-ui.util';

@Component({
  selector: 'app-mission-control',
  standalone: true,
  imports: [
    RouterLink,
    CdkMenuTrigger,
    ZPageHeader,
    ZButton,
    ZBadge,
    ZAlert,
    ZEmptyState,
    ZIcon,
    Z_MENU,
    MissionControlStreamPanelComponent,
    MissionControlComposerPanelComponent,
    MissionControlQueuePanelComponent,
    MissionControlHarnessPanelComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './mission-control.component.html',
  styleUrl: './mission-control.component.css',
})
export class MissionControlComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);

  readonly contextPressureBadgeStatus = contextPressureBadgeStatus;

  readonly typeFilter = signal<string>(DEFAULT_EVENT_TYPE_FILTER);
  readonly searchQuery = signal<string>('');
  readonly followLive = signal<boolean>(true);
  readonly sending = signal<boolean>(false);
  readonly contextPressure = signal<ContextPressure | null>(null);
  readonly creatingHandoff = signal<boolean>(false);

  readonly workflowTemplates = signal<WorkflowTemplate[]>([]);
  readonly ctxPolicies = signal<boolean>(true);
  readonly ctxMemory = signal<boolean>(true);
  readonly ctxGraph = signal<boolean>(true);
  readonly ctxSSH = signal<boolean>(true);
  readonly contextPreview = signal<ContextBreakdown | null>(null);
  readonly loadingPreview = signal<boolean>(false);

  readonly selectedProvider = signal<string>(DEFAULT_PROVIDER_ID);
  readonly selectedModel = signal<string>('');
  readonly selectedEffort = signal<string>('');

  readonly targetLayerId = signal<string>('');
  readonly chatMode = signal<string>('chat');
  readonly chatPrompt = signal<string>('');

  readonly activeDocTab = signal<string>('handoff');
  readonly handoffContent = signal<string>('');
  readonly contractsContent = signal<string>('');
  readonly subagents = signal<AgentFile[]>([]);
  readonly subagentRuns = signal<SubagentRun[]>([]);
  readonly spawningSubagent = signal<boolean>(false);
  readonly subagentSpawnPrompt = signal<string>('');
  readonly subagentUseWorktree = signal<boolean>(true);
  readonly selectedAgentName = signal<string>('');
  readonly selectedAgentContent = signal<string>('');
  readonly selectedAgentSpec = computed(() => {
    const name = this.selectedAgentName();
    return this.subagents().find((a) => a.name === name)?.spec ?? null;
  });
  readonly jobHistory = signal<Job[]>([]);
  readonly loadingJobHistory = signal<boolean>(false);
  readonly rerunningJobId = signal<string>('');
  readonly newAgentName = signal<string>('');

  readonly effectiveProvider = computed<string>(() =>
    resolveEffectiveProvider(
      this.selectedProvider(),
      this.state.selectedWorkspace()?.defaultProvider,
      this.state.providers()[0]?.id,
    ),
  );

  readonly availableModels = computed<ModelOption[]>(() =>
    resolveModelsForProvider(this.state.providers(), this.effectiveProvider()),
  );

  readonly effortDisabled = computed<boolean>(() =>
    isEffortDisabled(this.selectedModel(), this.availableModels()),
  );

  readonly filteredEvents = computed(() =>
    filterBusEvents(this.state.activeEvents(), this.typeFilter(), this.searchQuery()),
  );

  private lastWorkspaceId: string | null = null;
  private loadSeq = 0;
  private reactiveRefreshSeq = 0;
  private reactiveRefreshTimer: ReturnType<typeof setTimeout> | null = null;
  private lastSeenEventWorkspaceId = '';
  private lastSeenEventId = '';

  constructor() {
    void this.loadWorkflowTemplates();

    effect(() => {
      const prov = this.state.activeProvider();
      if (prov) {
        untracked(() => this.onProviderChange(prov));
      }
    });

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      this.lastSeenEventWorkspaceId = wsId;
      this.lastSeenEventId = '';
      this.clearReactiveRefreshTimer();
      this.reactiveRefreshSeq++;
      if (wsId) {
        untracked(() => {
          this.targetLayerId.set('');
          this.contextPreview.set(null);
          this.followLive.set(true);
        });
        void this.loadDocs(wsId);
      } else {
        this.loadSeq++;
      }
    });

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      const events = this.state.activeEvents();
      if (!wsId || events.length === 0) return;

      const latest = events[events.length - 1];
      if (this.lastSeenEventWorkspaceId !== wsId || !this.lastSeenEventId) {
        this.lastSeenEventWorkspaceId = wsId;
        this.lastSeenEventId = latest.id;
        return;
      }
      if (latest.id === this.lastSeenEventId) return;

      const prevIdx = events.findIndex((e) => e.id === this.lastSeenEventId);
      const fresh = prevIdx >= 0 ? events.slice(prevIdx + 1) : [latest];
      this.lastSeenEventId = latest.id;

      if (fresh.some((ev) => isTerminalBusEvent(ev))) {
        untracked(() => this.scheduleReactiveRefresh(wsId));
      }
    });

    this.destroyRef.onDestroy(() => {
      this.clearReactiveRefreshTimer();
    });
  }

  private clearReactiveRefreshTimer(): void {
    if (this.reactiveRefreshTimer) {
      clearTimeout(this.reactiveRefreshTimer);
      this.reactiveRefreshTimer = null;
    }
  }

  private scheduleReactiveRefresh(workspaceId: string): void {
    this.clearReactiveRefreshTimer();
    this.reactiveRefreshTimer = setTimeout(() => {
      this.reactiveRefreshTimer = null;
      if (this.state.selectedWorkspaceIdResolved() === workspaceId) {
        void this.refreshReactiveTelemetryAndRuns(workspaceId);
      }
    }, 650);
  }

  private async refreshReactiveTelemetryAndRuns(workspaceId: string): Promise<void> {
    const seq = ++this.reactiveRefreshSeq;
    const [pressure, history, subRuns] = await Promise.all([
      this.api.getContextPressure(workspaceId, this.selectedModel() || '').catch(() => null),
      this.api.getJobHistory(workspaceId, 25).catch(() => null),
      this.api.listSubagentRuns(workspaceId).catch(() => null),
    ]);
    if (seq !== this.reactiveRefreshSeq || this.state.selectedWorkspaceIdResolved() !== workspaceId) {
      return;
    }
    if (pressure !== null) {
      this.contextPressure.set(pressure);
    }
    if (history !== null) {
      this.jobHistory.set(history.jobs ?? []);
    }
    if (subRuns !== null) {
      this.subagentRuns.set(subRuns.runs ?? []);
    }
  }

  private async loadWorkflowTemplates(): Promise<void> {
    try {
      const res = await this.api.getWorkflowTemplates();
      this.workflowTemplates.set(res.templates ?? []);
    } catch {
      this.workflowTemplates.set([]);
    }
  }

  onProviderChange(providerId: string): void {
    this.selectedProvider.set(providerId);
    const currentModel = this.selectedModel();
    if (currentModel) {
      const nextModels = resolveModelsForProvider(this.state.providers(), providerId);
      if (!nextModels.some((m) => m.id === currentModel)) {
        this.selectedModel.set('');
      }
    }
  }

  onModelChange(modelId: string): void {
    this.selectedModel.set(modelId);
    if (this.effortDisabled()) {
      this.selectedEffort.set('');
    }
  }

  applyAntigravityPreset(modelId: string, effort: string): void {
    this.selectedProvider.set('antigravity');
    this.selectedModel.set(modelId);
    this.selectedEffort.set(effort);
  }

  onTargetLayerChange(layerId: string): void {
    this.targetLayerId.set(layerId);
    const ws = this.state.selectedWorkspace();
    const layer = ws?.layers?.find((l) => l.id === layerId);
    if (layer?.provider) {
      this.onProviderChange(layer.provider);
    }
  }

  async loadDocs(workspaceId: string): Promise<void> {
    const seq = ++this.loadSeq;
    this.loadingJobHistory.set(true);
    try {
      const [h, c, a, pressure, history, subRuns] = await Promise.all([
        this.api.readDoc(workspaceId, 'HANDOFF.md').catch(() => ({ name: 'HANDOFF.md', content: '' })),
        this.api.readDoc(workspaceId, 'CONTRACTS.md').catch(() => ({ name: 'CONTRACTS.md', content: '' })),
        this.api.listSubagents(workspaceId).catch(() => ({ agents: [] })),
        this.api.getContextPressure(workspaceId, this.selectedModel() || '').catch(() => null),
        this.api.getJobHistory(workspaceId, 25).catch(() => ({ jobs: [] })),
        this.api.listSubagentRuns(workspaceId).catch(() => ({ runs: [] })),
      ]);
      if (seq !== this.loadSeq || this.state.selectedWorkspaceIdResolved() !== workspaceId) {
        return;
      }
      this.handoffContent.set(h.content ?? '');
      this.contractsContent.set(c.content ?? '');
      this.contextPressure.set(pressure);
      this.jobHistory.set(history.jobs ?? []);
      this.subagentRuns.set(subRuns.runs ?? []);
      const list = a.agents ?? [];
      this.subagents.set(list);
      if (list.length > 0) {
        this.selectedAgentName.set(list[0].name);
        this.selectedAgentContent.set(list[0].content);
      } else {
        this.selectedAgentName.set('');
        this.selectedAgentContent.set('');
      }
    } finally {
      if (seq === this.loadSeq) {
        this.loadingJobHistory.set(false);
      }
    }
  }

  async refreshJobHistory(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.loadingJobHistory()) return;
    this.loadingJobHistory.set(true);
    try {
      const res = await this.api.getJobHistory(ws.id, 25);
      this.jobHistory.set(res.jobs ?? []);
    } catch {
      this.toast.error('Job-Historie konnte nicht aktualisiert werden.');
    } finally {
      this.loadingJobHistory.set(false);
    }
  }

  async rerunJobNow(job: Job): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.rerunningJobId()) return;
    this.rerunningJobId.set(job.id);
    try {
      const res = await this.api.rerunJob(ws.id, job.id);
      this.toast.success(`Job ${res.job.id} erneut gestartet.`);
      await this.state.refreshWorkspaces();
      void this.refreshJobHistory();
    } catch (err: unknown) {
      this.toast.error(extractApiErrorMessage(err, 'Job konnte nicht erneut gestartet werden.'));
    } finally {
      this.rerunningJobId.set('');
    }
  }

  replayJob(job: Job): void {
    const promptText = jobSummary(job);
    this.chatMode.set(job.mode || 'chat');
    this.chatPrompt.set(promptText);
    if (job.provider) {
      this.onProviderChange(job.provider);
    }
    this.selectedModel.set(job.model ?? '');
    this.selectedEffort.set(this.effortDisabled() ? '' : (job.effort ?? ''));
    this.contextPreview.set(null);
    this.toast.info('Job-Auftrag im Composer übernommen — bereit zum Anpassen.');
  }

  escalateJobWithNeon(job: Job): void {
    const promptText = jobSummary(job);
    this.selectedProvider.set('antigravity');
    this.selectedModel.set('gemini-4-neon');
    this.selectedEffort.set('high');
    this.chatMode.set(job.mode || 'chat');
    this.chatPrompt.set(promptText);
    this.contextPreview.set(null);
    this.toast.info(
      'Auf Antigravity (gemini-4-neon · high) eskaliert — Auftrag im Composer bereit zum Starten.',
    );
  }

  async createQuickHandoff(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.creatingHandoff()) return;
    this.creatingHandoff.set(true);
    try {
      const res = await this.api.createHandoff(ws.id, {
        layerId: this.targetLayerId() || undefined,
        trigger: this.contextPressure()?.recommendHandoff ? 'context_threshold' : 'manual',
      });
      this.handoffContent.set(res.handoff.markdown);
      const updatedPressure = await this.api.getContextPressure(ws.id, this.selectedModel() || '').catch(() => null);
      this.contextPressure.set(updatedPressure);
      this.toast.success(
        `Handoff erstellt (~${res.handoff.tokenEstimate} Tokens). Öffne den Graph-/Handoff-Hub zum Fortsetzen in einer frischen Session.`,
      );
    } catch {
      this.toast.error('Handoff konnte nicht erstellt werden.');
    } finally {
      this.creatingHandoff.set(false);
    }
  }

  selectAgent(name: string): void {
    this.selectedAgentName.set(name);
    const found = this.subagents().find((a) => a.name === name);
    this.selectedAgentContent.set(found?.content ?? '');
  }

  createSubagent(): void {
    const name = normalizeSubagentFilename(this.newAgentName());
    if (!name) return;
    this.newAgentName.set('');
    const template = createSubagentTemplate(name);
    this.subagents.update((list) => [...list, { name, path: `.agent/agents/${name}`, content: template }]);
    this.selectedAgentName.set(name);
    this.selectedAgentContent.set(template);
  }

  async saveDoc(name: HarnessDocName, content: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    try {
      await this.api.writeDoc(ws.id, name, content);
      this.toast.success(`${name} gespeichert.`);
    } catch (err) {
      this.toast.error(`Speichern fehlgeschlagen: ${String(err)}`);
    }
  }

  async saveSubagent(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const name = this.selectedAgentName();
    if (!ws || !name) return;
    try {
      await this.api.saveSubagent(ws.id, name, this.selectedAgentContent());
      this.toast.success(`Subagent ${name} gespeichert.`);
      await this.loadDocs(ws.id);
    } catch (err) {
      this.toast.error(`Fehler beim Speichern: ${String(err)}`);
    }
  }

  async refreshSubagentRuns(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    try {
      const res = await this.api.listSubagentRuns(ws.id);
      this.subagentRuns.set(res.runs ?? []);
    } catch {
      // ignore transient errors
    }
  }

  async spawnSelectedSubagent(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const name = this.selectedAgentName();
    const prompt = this.subagentSpawnPrompt().trim();
    if (!ws || !name) return;
    if (!prompt) {
      this.toast.error('Bitte einen Teilauftrag für den Subagenten eingeben.');
      return;
    }
    this.spawningSubagent.set(true);
    try {
      const subId = this.selectedAgentSpec()?.id || stripMdExtension(name);
      const res = await this.api.spawnSubagent(ws.id, {
        subagent: subId,
        prompt,
        layerId: this.targetLayerId() || undefined,
        useWorktree: this.subagentUseWorktree(),
      });
      this.subagentSpawnPrompt.set('');
      this.subagentRuns.update((list) => [res.run, ...list.filter((r) => r.id !== res.run.id)]);
      this.toast.success(`Subagent ${subId} (${res.run.id}) gestartet.`);
    } catch (err: unknown) {
      this.toast.error(extractApiErrorMessage(err, 'Subagent konnte nicht gestartet werden.'));
    } finally {
      this.spawningSubagent.set(false);
    }
  }

  async cancelSubagentRun(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    try {
      await this.api.cancelSubagentRun(ws.id, runId);
      this.toast.show(`Subagent ${runId} gestoppt.`, { status: 'warning' });
      await this.refreshSubagentRuns();
    } catch {
      this.toast.error(`Subagent ${runId} konnte nicht gestoppt werden.`);
    }
  }

  applyQuickPrompt(mode: string, prompt: string): void {
    this.chatMode.set(mode);
    this.chatPrompt.set(prompt);
    this.contextPreview.set(null);
  }

  applyWorkflowTemplate(t: WorkflowTemplate): void {
    this.chatPrompt.set(t.prompt);
    if (t.mode) {
      this.chatMode.set(t.mode);
    }
    if (this.effectiveProvider() === 'antigravity' && t.recommendedModel) {
      this.selectedModel.set(t.recommendedModel);
      if (this.effortDisabled()) {
        this.selectedEffort.set('');
      } else if (t.recommendedEffort) {
        this.selectedEffort.set(t.recommendedEffort);
      }
    }
    this.contextPreview.set(null);
    this.toast.info(`Vorlage geladen: ${t.title}`);
  }

  buildContextOptions(): ContextOptions {
    return buildContextOptions(
      this.ctxPolicies(),
      this.ctxMemory(),
      this.ctxGraph(),
      this.ctxSSH(),
    );
  }

  toggleContextOption(which: ContextOptionKey, checked: boolean): void {
    switch (which) {
      case 'policies':
        this.ctxPolicies.set(checked);
        break;
      case 'memory':
        this.ctxMemory.set(checked);
        break;
      case 'graph':
        this.ctxGraph.set(checked);
        break;
      case 'ssh':
        this.ctxSSH.set(checked);
        break;
    }
    if (this.contextPreview()) {
      void this.loadContextPreview();
    }
  }

  async loadContextPreview(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.loadingPreview()) return;
    this.loadingPreview.set(true);
    try {
      const breakdown = await this.api.previewContext(ws.id, {
        prompt: this.chatPrompt(),
        mode: this.chatMode(),
        layerId: this.targetLayerId() || undefined,
        context: this.buildContextOptions(),
      });
      this.contextPreview.set(breakdown);
    } catch (err: unknown) {
      this.toast.error(extractApiErrorMessage(err, 'Token-Vorschau konnte nicht geladen werden.'));
    } finally {
      this.loadingPreview.set(false);
    }
  }

  clearComposer(): void {
    this.chatPrompt.set('');
    this.contextPreview.set(null);
  }

  async sendChat(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const prompt = this.chatPrompt().trim();
    if (!ws || !prompt) return;
    this.sending.set(true);
    try {
      const provider = this.effectiveProvider();
      const model = this.selectedModel() || undefined;
      const effort = this.effortDisabled() ? undefined : (this.selectedEffort() || undefined);
      const context = this.buildContextOptions();
      const layerId = this.targetLayerId();

      if (layerId) {
        await this.api.runLayerJob(ws.id, layerId, {
          provider,
          model,
          effort,
          mode: this.chatMode(),
          prompt,
          context,
        });
        this.toast.success(`Auftrag direkt an Repo-Agent „${layerId}“ übergeben.`);
      } else {
        await this.api.runJob(ws.id, {
          provider,
          model,
          effort,
          mode: this.chatMode(),
          prompt,
          context,
        });
        this.toast.success('Auftrag an Master-Orchestrator übergeben.');
      }
      this.chatPrompt.set('');
      this.contextPreview.set(null);
      await this.state.refreshWorkspaces();
      void this.refreshJobHistory();
    } catch (err: unknown) {
      this.toast.error(extractApiErrorMessage(err, 'Auftrag konnte nicht gestartet werden.'));
    } finally {
      this.sending.set(false);
    }
  }

  async startCrossRepoPipeline(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const ticket = this.chatPrompt().trim();
    if (!ws || !ticket) {
      this.toast.error('Bitte zuerst ein Feature oder eine Aufgabe im Textfeld beschreiben.');
      return;
    }
    this.sending.set(true);
    try {
      const startLayer = resolveCrossRepoStartLayer(this.targetLayerId(), ws.layers);
      const res = await this.api.startPipeline(ws.id, {
        startLayer,
        ticket,
        autoRetry: true,
      });
      this.state.upsertPipelineRun(res.run);
      this.chatPrompt.set('');
      this.contextPreview.set(null);
      this.toast.success(`Cross-Repo-Pipeline ${res.run.id} gestartet!`);
      await this.router.navigateByUrl('/pipelines');
    } catch (err: unknown) {
      this.toast.error(extractApiErrorMessage(err, 'Pipeline konnte nicht gestartet werden.'));
    } finally {
      this.sending.set(false);
    }
  }

  async triggerQuickAction(mode: 'round' | 'verifier' | 'new_round'): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    try {
      await this.api.runJob(ws.id, {
        provider: this.effectiveProvider(),
        model: this.selectedModel() || undefined,
        effort: this.effortDisabled() ? undefined : (this.selectedEffort() || undefined),
        mode,
        prompt: '',
        context: this.buildContextOptions(),
      });
      await this.state.refreshWorkspaces();
      void this.refreshJobHistory();
      this.toast.success(`Aktion „${mode}“ eingereiht.`);
    } catch (err: unknown) {
      this.toast.error(extractApiErrorMessage(err, 'Fehler beim Starten.'));
    }
  }

  async stopKill(clearQueue: boolean): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    try {
      await this.api.stopWorkspace(ws.id, clearQueue);
      await this.state.refreshWorkspaces();
      void this.refreshJobHistory();
      this.toast.show(clearQueue ? 'Prozess & Warteschlange gestoppt.' : 'Aktiver Prozess gestoppt.', {
        status: 'warning',
      });
    } catch {
      this.toast.error('Kill-Switch fehlgeschlagen.');
    }
  }

  async cancelQueued(jobId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    try {
      await this.api.cancelQueuedJob(ws.id, jobId);
      await this.state.refreshWorkspaces();
    } catch {
      this.toast.error('Job konnte nicht aus der Warteschlange entfernt werden.');
    }
  }

  exportSessionMarkdown(): void {
    const ws = this.state.selectedWorkspace();
    if (!ws) {
      this.toast.error('Kein aktiver Workspace für den Markdown-Export ausgewählt.');
      return;
    }

    const now = new Date();
    const filename = buildSessionMarkdownFilename(ws.name, now);
    const markdown = buildSessionMarkdownReport({
      workspace: ws,
      now,
      provider: this.effectiveProvider(),
      model: this.selectedModel() || 'Auto',
      effort: !this.effortDisabled() ? this.selectedEffort() : '',
      events: this.filteredEvents(),
      typeFilter: this.typeFilter(),
      searchQuery: this.searchQuery(),
      handoffContent: this.handoffContent(),
    });

    const blob = new Blob([markdown], { type: 'text/markdown;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = filename;
    document.body.appendChild(link);
    link.click();
    link.remove();
    URL.revokeObjectURL(url);

    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      void navigator.clipboard.writeText(markdown).catch(() => undefined);
    }

    this.toast.success(`Session-Report exportiert (${filename}) & in Zwischenablage kopiert.`);
  }
}
