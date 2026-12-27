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
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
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
  ZSegmentOption,
  ZSelect,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  SUBAGENT_CATEGORY_META,
  SubagentAgentFile,
  SubagentCategoryMeta,
  SubagentMergeResult,
  SubagentMergeStrategy,
  SubagentRunRecord,
  SubagentSpecConfig,
  SubagentTemplate,
  SubagentWorktreeDiff,
  SubagentsApiService,
  resolveSubagentCategoryMeta,
} from '../../core/subagents-api.service';
import { RuleFile } from '../../core/models';
import { extractError } from '../../core/utils/error.util';
import { SubagentsCatalogTabComponent } from './subagents-catalog-tab.component';
import { SubagentsEditorTabComponent } from './subagents-editor-tab.component';
import { SubagentsSwarmTabComponent } from './subagents-swarm-tab.component';
import {
  ANALYSIS_SPECIALIST_IDS,
  MAX_PARALLEL_SWARM,
  QUALITY_TEST_IDS,
  RunFilter,
  StudioTab,
  SubagentEditorDraft,
  SwarmCandidate,
  SwarmLaunchConfig,
  SwarmPresetId,
  buildInstalledIdSet,
  buildSwarmCandidates,
  defaultSwarmLaunchConfig,
  editorDraftToSpec,
  emptySpec,
  findAgentById,
  hasActiveWorktree,
  isActiveRunStatus,
  isSubagentLifecycleEvent,
  nextDuplicateId,
  normalizeMergeStrategy,
  specToEditorDraft,
  stripMd,
} from './subagents-ui.util';

@Component({
  selector: 'app-subagents',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZButton,
    ZSelect,
    ZSegment,
    ZEmptyState,
    ZEmptyAction,
    ZMetrics,
    ZMetric,
    ZIcon,
    SubagentsCatalogTabComponent,
    SubagentsEditorTabComponent,
    SubagentsSwarmTabComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './subagents.component.html',
  styleUrl: './subagents.component.css',
})
export class SubagentsComponent {
  readonly state = inject(WorkstationStateService);
  private readonly subagentsApi = inject(SubagentsApiService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);

  readonly maxParallelSwarm = MAX_PARALLEL_SWARM;

  // Navigation & Scope
  readonly activeTab = signal<StudioTab>('catalog');
  readonly selectedLayerId = signal<string>('');

  // Catalog state
  readonly catalogTemplates = signal<SubagentTemplate[]>([]);
  readonly rawCatalogCategories = signal<(string | SubagentCategoryMeta)[]>([]);
  readonly loadingCatalog = signal<boolean>(false);
  readonly catalogCategory = signal<string>('all');
  readonly catalogSearch = signal<string>('');
  readonly installingBulk = signal<'' | 'analysis' | 'all'>('');
  readonly installingTemplateId = signal<string>('');
  readonly quickLaunchingId = signal<string>('');

  // Workspace agents & rules state
  readonly workspaceAgents = signal<SubagentAgentFile[]>([]);
  readonly availableRuleFiles = signal<RuleFile[]>([]);
  readonly loadingWorkspace = signal<boolean>(false);

  // Editor state
  readonly editorSearch = signal<string>('');
  readonly selectedEditorAgentId = signal<string>('');
  readonly isNewDraft = signal<boolean>(true);
  readonly editorDraft = signal<SubagentEditorDraft>(specToEditorDraft(emptySpec()));
  readonly editorRevision = signal<number>(0);
  readonly savingSpec = signal<boolean>(false);
  readonly deletingSpec = signal<boolean>(false);
  readonly testingSpec = signal<boolean>(false);

  // Swarm & Runs state
  readonly selectedSwarmIds = signal<string[]>([...ANALYSIS_SPECIALIST_IDS]);
  readonly swarmConfig = signal<SwarmLaunchConfig>(defaultSwarmLaunchConfig());
  readonly launchingSwarm = signal<boolean>(false);

  readonly runs = signal<SubagentRunRecord[]>([]);
  readonly loadingRuns = signal<boolean>(false);
  readonly runFilter = signal<RunFilter>('all');
  readonly cancelingRunId = signal<string>('');
  readonly loadingDiffRunId = signal<string>('');
  readonly mergingRunId = signal<string>('');
  readonly cleaningRunId = signal<string>('');
  readonly activeDiff = signal<SubagentWorktreeDiff | null>(null);
  readonly mergeStrategies = signal<Record<string, SubagentMergeStrategy>>({});
  readonly mergeResults = signal<Record<string, SubagentMergeResult>>({});
  readonly expandedOutputs = signal<Set<string>>(new Set());
  readonly nowTick = signal<number>(Date.now());

  // Computed views
  readonly catalogCategories = computed<SubagentCategoryMeta[]>(() => {
    const raw = this.rawCatalogCategories();
    if (raw.length > 0) {
      return raw.map((c) => resolveSubagentCategoryMeta(c));
    }
    return [...SUBAGENT_CATEGORY_META];
  });

  readonly installedIdSet = computed<Set<string>>(() =>
    buildInstalledIdSet(this.workspaceAgents()),
  );

  readonly swarmCandidates = computed<SwarmCandidate[]>(() =>
    buildSwarmCandidates(this.workspaceAgents(), this.catalogTemplates()),
  );

  readonly activeRunsCount = computed<number>(
    () => this.runs().filter((r) => isActiveRunStatus(r.status)).length,
  );

  readonly worktreeRunsCount = computed<number>(
    () => this.runs().filter((r) => hasActiveWorktree(r)).length,
  );

  readonly hasActiveRuns = computed<boolean>(() => this.activeRunsCount() > 0);

  readonly tabOptions = computed<readonly ZSegmentOption[]>(() => {
    const active = this.activeRunsCount();
    return [
      {
        value: 'catalog',
        label: `Spezialisten-Katalog (${this.catalogTemplates().length || 12})`,
      },
      {
        value: 'editor',
        label: `Konfigurator (${this.workspaceAgents().length})`,
      },
      {
        value: 'swarm',
        label: active > 0 ? `Parallel-Swarm & Läufe (${active} aktiv)` : 'Parallel-Swarm & Läufe',
      },
    ];
  });

  private lastWorkspaceId: string | null = null;
  private workspaceLoadSeq = 0;
  private runsRefreshInFlight = false;
  private runsPollTimer: ReturnType<typeof setInterval> | null = null;
  private clockTimer: ReturnType<typeof setInterval> | null = null;
  private eventRefreshTimer: ReturnType<typeof setTimeout> | null = null;
  private lastSeenEventId = '';
  private pendingAgentQueryId = '';

  private readonly onVisibilityChange = (): void => {
    if (typeof document === 'undefined') return;
    if (document.hidden) {
      this.stopLiveTimers();
    } else {
      this.nowTick.set(Date.now());
      if (this.hasActiveRuns()) {
        void this.refreshRuns(false);
        this.startLiveTimers();
      }
    }
  };

  constructor() {
    this.applySpecToForm(emptySpec(), true);
    void this.loadCatalog();

    // React to ?tab= and ?agent= query parameters
    const qpSub = this.route.queryParamMap.subscribe((params) => {
      const tabParam = (params.get('tab') ?? '').trim().toLowerCase();
      if (tabParam === 'catalog' || tabParam === 'editor' || tabParam === 'swarm') {
        this.activeTab.set(tabParam);
      }
      const agentParam = (params.get('agent') ?? '').trim();
      if (agentParam) {
        this.pendingAgentQueryId = agentParam;
        this.tryOpenPendingAgentQuery();
      }
    });

    // Reload workspace agents/rules/runs on workspace change
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      this.lastSeenEventId = '';
      if (this.eventRefreshTimer) {
        clearTimeout(this.eventRefreshTimer);
        this.eventRefreshTimer = null;
      }
      untracked(() => {
        this.selectedLayerId.set('');
        this.activeDiff.set(null);
        this.mergeResults.set({});
        if (wsId) {
          void this.loadWorkspaceData(wsId, '');
        } else {
          this.workspaceAgents.set([]);
          this.runs.set([]);
          this.availableRuleFiles.set([]);
        }
      });
    });

    // Start/stop auto-refresh timer whenever active runs count changes
    effect(() => {
      const active = this.hasActiveRuns();
      untracked(() => {
        if (active && (typeof document === 'undefined' || !document.hidden)) {
          this.startLiveTimers();
        } else {
          this.stopLiveTimers();
        }
      });
    });

    // Reactively refresh runs when terminal subagent bus events arrive (debounced)
    effect(() => {
      const events = this.state.activeEvents();
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (!wsId || events.length === 0) return;

      const latest = events[events.length - 1];
      if (!this.lastSeenEventId) {
        this.lastSeenEventId = latest.id;
        return;
      }
      if (latest.id === this.lastSeenEventId) return;

      const prevIdx = events.findIndex((e) => e.id === this.lastSeenEventId);
      const fresh = prevIdx >= 0 ? events.slice(prevIdx + 1) : [latest];
      this.lastSeenEventId = latest.id;

      const shouldRefresh = fresh.some((ev) => isSubagentLifecycleEvent(ev));
      if (shouldRefresh) {
        untracked(() => this.scheduleDebouncedRunsRefresh(wsId));
      }
    });

    if (typeof document !== 'undefined') {
      document.addEventListener('visibilitychange', this.onVisibilityChange);
    }

    this.destroyRef.onDestroy(() => {
      qpSub.unsubscribe();
      this.stopLiveTimers();
      if (this.eventRefreshTimer) {
        clearTimeout(this.eventRefreshTimer);
        this.eventRefreshTimer = null;
      }
      if (typeof document !== 'undefined') {
        document.removeEventListener('visibilitychange', this.onVisibilityChange);
      }
    });
  }

  private scheduleDebouncedRunsRefresh(workspaceId: string): void {
    if (this.eventRefreshTimer) {
      clearTimeout(this.eventRefreshTimer);
    }
    this.eventRefreshTimer = setTimeout(() => {
      this.eventRefreshTimer = null;
      if (this.state.selectedWorkspaceIdResolved() === workspaceId) {
        void this.refreshRuns(false);
      }
    }, 550);
  }

  private startLiveTimers(): void {
    if (!this.clockTimer) {
      this.clockTimer = setInterval(() => {
        if (typeof document !== 'undefined' && document.hidden) return;
        if (this.hasActiveRuns()) {
          this.nowTick.set(Date.now());
        }
      }, 1000);
    }
    if (!this.runsPollTimer) {
      this.runsPollTimer = setInterval(() => {
        if (typeof document !== 'undefined' && document.hidden) return;
        if (this.hasActiveRuns() && !this.runsRefreshInFlight) {
          void this.refreshRuns(false);
        }
      }, 3000);
    }
  }

  private stopLiveTimers(): void {
    if (this.clockTimer) {
      clearInterval(this.clockTimer);
      this.clockTimer = null;
    }
    if (this.runsPollTimer) {
      clearInterval(this.runsPollTimer);
      this.runsPollTimer = null;
    }
  }

  setActiveTab(tab: string): void {
    if (tab !== 'catalog' && tab !== 'editor' && tab !== 'swarm') return;
    this.activeTab.set(tab);
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams: { tab },
      queryParamsHandling: 'merge',
      replaceUrl: true,
    });
    if (tab === 'swarm') {
      void this.refreshRuns(false);
    }
  }

  onLayerChange(layerId: string): void {
    this.selectedLayerId.set(layerId);
    const ws = this.state.selectedWorkspace();
    if (ws) {
      void this.loadWorkspaceData(ws.id, layerId);
    }
  }

  async reloadAll(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    await Promise.all([
      this.loadCatalog(),
      ws ? this.loadWorkspaceData(ws.id, this.selectedLayerId()) : Promise.resolve(),
    ]);
  }

  async loadCatalog(): Promise<void> {
    this.loadingCatalog.set(true);
    try {
      const res = await this.subagentsApi.getCatalog();
      this.catalogTemplates.set(res.templates ?? []);
      this.rawCatalogCategories.set(res.categories ?? []);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Spezialisten-Katalog konnte nicht geladen werden.'));
    } finally {
      this.loadingCatalog.set(false);
    }
  }

  async loadWorkspaceData(workspaceId: string, layerId: string): Promise<void> {
    const seq = ++this.workspaceLoadSeq;
    this.loadingWorkspace.set(true);
    try {
      const [agentsRes, runsRes, rulesRes] = await Promise.all([
        this.subagentsApi
          .listWorkspaceAgents(workspaceId, layerId)
          .catch(() => ({ agents: [] as SubagentAgentFile[] })),
        this.subagentsApi.listRuns(workspaceId).catch(() => ({ runs: [] as SubagentRunRecord[] })),
        this.api.listRuleFiles(workspaceId).catch(() => ({ rules: [] as RuleFile[] })),
      ]);
      if (seq !== this.workspaceLoadSeq || this.state.selectedWorkspaceIdResolved() !== workspaceId) {
        return;
      }
      const list = agentsRes.agents ?? [];
      this.workspaceAgents.set(list);
      this.runs.set(runsRes.runs ?? []);
      this.availableRuleFiles.set(rulesRes.rules ?? []);

      if (this.pendingAgentQueryId) {
        this.tryOpenPendingAgentQuery();
      } else if (!this.isNewDraft()) {
        const found = findAgentById(list, this.selectedEditorAgentId());
        if (found) {
          this.selectInstalledAgent(found);
        } else if (list.length > 0) {
          this.selectInstalledAgent(list[0]);
        } else {
          this.startNewSubagent();
        }
      } else if (!this.editorDraft().id && list.length > 0) {
        this.selectInstalledAgent(list[0]);
      }
    } finally {
      if (seq === this.workspaceLoadSeq) {
        this.loadingWorkspace.set(false);
      }
    }
  }

  private tryOpenPendingAgentQuery(): void {
    const found = findAgentById(this.workspaceAgents(), this.pendingAgentQueryId);
    if (found) {
      this.selectInstalledAgent(found);
      this.activeTab.set('editor');
      this.pendingAgentQueryId = '';
      return;
    }
    const wanted = this.pendingAgentQueryId.trim().toLowerCase().replace(/\.md$/i, '');
    const tpl = this.catalogTemplates().find(
      (t) => t.id.trim().toLowerCase().replace(/\.md$/i, '') === wanted,
    );
    if (tpl) {
      this.configureFromTemplate(tpl);
      this.pendingAgentQueryId = '';
    }
  }

  // --- Tab 1: Catalog Actions ---

  isTemplateInstalled(id: string): boolean {
    return this.installedIdSet().has(id.toLowerCase());
  }

  resetCatalogFilters(): void {
    this.catalogCategory.set('all');
    this.catalogSearch.set('');
  }

  async installSingleTemplate(tpl: SubagentTemplate): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.installingTemplateId.set(tpl.id);
    try {
      const res = await this.subagentsApi.installTemplates(ws.id, {
        templateId: tpl.id,
        overwrite: false,
        layerId: this.selectedLayerId() || undefined,
      });
      this.workspaceAgents.set(res.agents ?? []);
      this.toast.success(`Spezialist „${tpl.title}“ installiert.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Installation von „${tpl.title}“ fehlgeschlagen.`));
    } finally {
      this.installingTemplateId.set('');
    }
  }

  async installAnalysisSpecialists(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.installingBulk.set('analysis');
    try {
      const res = await this.subagentsApi.installTemplates(ws.id, {
        templateIds: [...ANALYSIS_SPECIALIST_IDS],
        overwrite: false,
        layerId: this.selectedLayerId() || undefined,
      });
      this.workspaceAgents.set(res.agents ?? []);
      const count = res.installed?.length ?? 0;
      if (count > 0) {
        this.toast.success(
          `${count} Analyse-Spezialist(en) installiert (Security, Qualität, Performance, UI/UX, API).`,
        );
      } else {
        this.toast.info('Alle 5 Analyse-Spezialisten sind bereits installiert.');
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Analyse-Spezialisten konnten nicht installiert werden.'));
    } finally {
      this.installingBulk.set('');
    }
  }

  async installAllTemplates(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.installingBulk.set('all');
    try {
      const res = await this.subagentsApi.installTemplates(ws.id, {
        templateId: 'all',
        overwrite: false,
        layerId: this.selectedLayerId() || undefined,
      });
      this.workspaceAgents.set(res.agents ?? []);
      const count = res.installed?.length ?? 0;
      if (count > 0) {
        this.toast.success(`${count} Spezialist(en) aus dem Katalog installiert.`);
      } else {
        this.toast.info('Alle 12 Spezialisten aus dem Katalog sind bereits installiert.');
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Katalog-Installation fehlgeschlagen.'));
    } finally {
      this.installingBulk.set('');
    }
  }

  openAgentInEditor(id: string): void {
    const found = findAgentById(this.workspaceAgents(), id);
    if (found) {
      this.selectInstalledAgent(found);
      this.setActiveTab('editor');
      return;
    }
    const tpl = this.catalogTemplates().find((t) => t.id === id);
    if (tpl) {
      this.configureFromTemplate(tpl);
    }
  }

  configureFromTemplate(tpl: SubagentTemplate): void {
    const installed = findAgentById(this.workspaceAgents(), tpl.id);
    if (installed) {
      this.selectInstalledAgent(installed);
    } else {
      this.applySpecToForm({ ...tpl.spec, id: tpl.id }, true);
    }
    this.setActiveTab('editor');
  }

  async quickLaunchTemplate(tpl: SubagentTemplate): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.quickLaunchingId.set(tpl.id);
    try {
      const layerId = this.selectedLayerId() || undefined;
      if (!this.isTemplateInstalled(tpl.id)) {
        const inst = await this.subagentsApi.installTemplates(ws.id, {
          templateId: tpl.id,
          overwrite: false,
          layerId,
        });
        this.workspaceAgents.set(inst.agents ?? []);
      }
      const installedSpec = findAgentById(this.workspaceAgents(), tpl.id)?.spec;
      const spec = installedSpec ?? tpl.spec;
      const prompt =
        (spec.defaultPrompt || tpl.spec.defaultPrompt || '').trim() ||
        `Führe deine Analyse bzw. Aufgabe als ${tpl.title} für diesen Workspace aus.`;

      const res = await this.subagentsApi.spawnSubagent(ws.id, {
        subagent: tpl.id,
        prompt,
        layerId,
        provider: spec.provider || undefined,
        model: spec.model || undefined,
        effort: spec.effort || undefined,
        access: spec.access || undefined,
        useWorktree: spec.access === 'worktree-write' || Boolean(spec.worktree),
        keepWorktree: spec.access !== 'read-only',
      });
      this.runs.update((list) => [res.run, ...list.filter((r) => r.id !== res.run.id)]);
      this.toast.success(`${tpl.title} gestartet (${res.run.id}).`);
      this.setActiveTab('swarm');
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Start von „${tpl.title}“ fehlgeschlagen.`));
    } finally {
      this.quickLaunchingId.set('');
    }
  }

  // --- Tab 2: Configurator / Editor Actions ---

  startNewSubagent(): void {
    this.selectedEditorAgentId.set('');
    this.applySpecToForm(emptySpec(), true);
  }

  selectInstalledAgent(agent: SubagentAgentFile): void {
    const id = agent.spec?.id || stripMd(agent.name);
    this.selectedEditorAgentId.set(id);
    const spec: SubagentSpecConfig = agent.spec
      ? { ...agent.spec, id }
      : {
          ...emptySpec(),
          id,
          name: agent.name,
          title: id,
          body: agent.content,
        };
    this.applySpecToForm(spec, false);
  }

  private applySpecToForm(spec: SubagentSpecConfig, isNew: boolean): void {
    this.isNewDraft.set(isNew);
    this.editorDraft.set(specToEditorDraft(spec));
    this.editorRevision.update((n) => n + 1);
  }

  async saveCurrentSpec(): Promise<SubagentSpecConfig | null> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return null;
    const spec = editorDraftToSpec(this.editorDraft());
    if (!spec.id) {
      this.toast.error('Bitte eine gültige Subagent-ID eingeben (z. B. security-auditor).');
      return null;
    }

    this.savingSpec.set(true);
    try {
      const res = await this.subagentsApi.saveSubagentSpec(ws.id, spec.id, {
        ...spec,
        layerId: this.selectedLayerId() || undefined,
      });
      this.workspaceAgents.set(res.agents ?? []);
      this.selectedEditorAgentId.set(res.spec.id);
      this.applySpecToForm(res.spec, false);
      this.toast.success(`Subagent „${res.spec.id}“ gespeichert (.agent/agents/${res.spec.id}.md).`);
      return res.spec;
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Subagent-Spezifikation konnte nicht gespeichert werden.'));
      return null;
    } finally {
      this.savingSpec.set(false);
    }
  }

  duplicateCurrentSpec(): void {
    const spec = editorDraftToSpec(this.editorDraft());
    const copyId = nextDuplicateId(spec.id, this.installedIdSet());
    this.selectedEditorAgentId.set('');
    this.applySpecToForm(
      {
        ...spec,
        id: copyId,
        name: `${copyId}.md`,
        title: spec.title ? `${spec.title} (Kopie)` : copyId,
        builtin: false,
      },
      true,
    );
    this.toast.info(`Kopie „${copyId}“ vorbereitet — zum Übernehmen speichern.`);
  }

  async deleteCurrentSpec(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const id = this.selectedEditorAgentId();
    if (!ws || !id || this.deletingSpec()) return;

    const title = this.editorDraft().title.trim();
    const label = title ? `${title} (${id})` : id;
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Subagent „${label}“ löschen?`,
        body: `Die Spezialisten-Datei .agent/agents/${id}.md wird dauerhaft aus dem Workspace entfernt. Dies lässt sich nicht rückgängig machen.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.deletingSpec.set(true);
    try {
      const res = await this.subagentsApi.deleteSubagent(
        ws.id,
        id,
        this.selectedLayerId() || undefined,
      );
      const list = res.agents ?? [];
      this.workspaceAgents.set(list);
      this.toast.show(`Subagent „${id}“ gelöscht.`, { status: 'warning' });
      if (list.length > 0) {
        this.selectInstalledAgent(list[0]);
      } else {
        this.startNewSubagent();
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Subagent „${id}“ konnte nicht gelöscht werden.`));
    } finally {
      this.deletingSpec.set(false);
    }
  }

  async testCurrentSpec(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.testingSpec.set(true);
    try {
      const saved = await this.saveCurrentSpec();
      if (!saved) return;
      const prompt =
        (saved.defaultPrompt || '').trim() ||
        `Führe deine konfigurierte Aufgabe als ${saved.title || saved.id} für diesen Workspace aus.`;
      const res = await this.subagentsApi.spawnSubagent(ws.id, {
        subagent: saved.id,
        prompt,
        layerId: this.selectedLayerId() || undefined,
        provider: saved.provider || undefined,
        model: saved.model || undefined,
        effort: saved.effort || undefined,
        access: saved.access || undefined,
        useWorktree: saved.access === 'worktree-write' || Boolean(saved.worktree),
        keepWorktree: saved.access !== 'read-only',
      });
      this.runs.update((list) => [res.run, ...list.filter((r) => r.id !== res.run.id)]);
      this.toast.success(`Testlauf für „${saved.id}“ gestartet (${res.run.id}).`);
      this.setActiveTab('swarm');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Subagent konnte nicht gestartet werden.'));
    } finally {
      this.testingSpec.set(false);
    }
  }

  // --- Tab 3: Parallel Swarm & Live Runs ---

  selectSwarmPreset(preset: SwarmPresetId): void {
    if (preset === 'full-audit') {
      this.selectedSwarmIds.set([...ANALYSIS_SPECIALIST_IDS]);
    } else if (preset === 'quality-tests') {
      this.selectedSwarmIds.set([...QUALITY_TEST_IDS]);
    } else {
      const ids = this.workspaceAgents()
        .map((a) => a.spec?.id || stripMd(a.name))
        .filter((id) => id.length > 0)
        .slice(0, MAX_PARALLEL_SWARM);
      this.selectedSwarmIds.set(ids);
    }
  }

  toggleSwarmSelection(id: string, checked: boolean): void {
    this.selectedSwarmIds.update((list) => {
      if (checked) {
        if (list.includes(id)) return list;
        if (list.length >= MAX_PARALLEL_SWARM) {
          this.toast.show(
            `Maximal ${MAX_PARALLEL_SWARM} parallele Subagents gleichzeitig wählbar.`,
            { status: 'warning' },
          );
          return list;
        }
        return [...list, id];
      }
      return list.filter((x) => x !== id);
    });
  }

  async launchSwarm(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const selectedIds = this.selectedSwarmIds();
    if (!ws || selectedIds.length === 0 || this.launchingSwarm()) return;

    this.launchingSwarm.set(true);
    try {
      const layerId = this.selectedLayerId() || undefined;
      const candMap = new Map(this.swarmCandidates().map((c) => [c.id, c]));

      // Auto-install any selected catalog specialists that aren't installed yet
      const missingCatalogIds = selectedIds.filter(
        (id) => !this.isTemplateInstalled(id) && this.catalogTemplates().some((t) => t.id === id),
      );
      if (missingCatalogIds.length > 0) {
        const inst = await this.subagentsApi.installTemplates(ws.id, {
          templateIds: missingCatalogIds,
          overwrite: false,
          layerId,
        });
        this.workspaceAgents.set(inst.agents ?? []);
      }

      const cfg = this.swarmConfig();
      const sharedGoal = cfg.prompt.trim();
      const providerOverride = cfg.provider.trim() || undefined;
      const modelOverride = cfg.model.trim() || undefined;
      const effortOverride = cfg.effort.trim() || undefined;

      const results = await Promise.allSettled(
        selectedIds.map((id) => {
          const cand = candMap.get(id);
          const defaultPrompt =
            cand?.defaultPrompt ||
            `Führe deine Analyse bzw. Aufgabe als ${cand?.title || id} für diesen Workspace aus.`;
          const prompt = sharedGoal
            ? `${sharedGoal}\n\nSpezialisten-Fokus (${cand?.title || id}):\n${defaultPrompt}`
            : defaultPrompt;
          const isReadOnly = (cand?.access ?? 'read-only') === 'read-only';

          return this.subagentsApi.spawnSubagent(ws.id, {
            subagent: id,
            prompt,
            layerId,
            provider: providerOverride,
            model: modelOverride,
            effort: effortOverride,
            useWorktree: !isReadOnly && Boolean(cand?.worktree),
            keepWorktree: !isReadOnly && cfg.keepWorktree,
          });
        }),
      );

      const startedRuns: SubagentRunRecord[] = [];
      const errors: string[] = [];
      for (const r of results) {
        if (r.status === 'fulfilled') {
          startedRuns.push(r.value.run);
        } else {
          errors.push(extractError(r.reason, 'Start fehlgeschlagen'));
        }
      }

      if (startedRuns.length > 0) {
        const startedIds = new Set(startedRuns.map((r) => r.id));
        this.runs.update((list) => [...startedRuns, ...list.filter((r) => !startedIds.has(r.id))]);
        this.toast.success(
          `${startedRuns.length} Subagent(s) parallel gestartet${modelOverride ? ` (${modelOverride}${effortOverride ? ' · ' + effortOverride : ''})` : ''}.`,
        );
      }
      if (errors.length > 0) {
        this.toast.error(`${errors.length} Start(s) fehlgeschlagen: ${errors[0]}`);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Swarm konnte nicht gestartet werden.'));
    } finally {
      this.launchingSwarm.set(false);
    }
  }

  async refreshRuns(showSpinner = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    if (!showSpinner && this.runsRefreshInFlight) return;
    this.runsRefreshInFlight = true;
    if (showSpinner) this.loadingRuns.set(true);
    try {
      const res = await this.subagentsApi.listRuns(ws.id);
      if (this.state.selectedWorkspaceIdResolved() === ws.id) {
        this.runs.set(res.runs ?? []);
      }
    } catch {
      if (showSpinner) {
        this.toast.error('Subagent-Läufe konnten nicht aktualisiert werden.');
      }
    } finally {
      this.runsRefreshInFlight = false;
      if (showSpinner) this.loadingRuns.set(false);
    }
  }

  async cancelRun(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.cancelingRunId.set(runId);
    try {
      const res = await this.subagentsApi.cancelRun(ws.id, runId);
      this.runs.update((list) => list.map((r) => (r.id === runId ? res.run : r)));
      this.toast.show(`Subagent ${runId} abgebrochen.`, { status: 'warning' });
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Subagent ${runId} konnte nicht abgebrochen werden.`));
    } finally {
      this.cancelingRunId.set('');
    }
  }

  async openWorktreeDiff(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.loadingDiffRunId.set(runId);
    try {
      const diff = await this.subagentsApi.diffRunWorktree(ws.id, runId);
      this.activeDiff.set(diff);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Worktree-Diff konnte nicht geladen werden.'));
    } finally {
      this.loadingDiffRunId.set('');
    }
  }

  closeDiffPanel(): void {
    this.activeDiff.set(null);
  }

  getMergeStrategy(runId: string): SubagentMergeStrategy {
    return this.mergeStrategies()[runId] ?? 'no-ff';
  }

  setMergeStrategy(runId: string, strategy: string): void {
    const normalized = normalizeMergeStrategy(strategy);
    this.mergeStrategies.update((map) => ({ ...map, [runId]: normalized }));
  }

  async mergeWorktree(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const strategy = this.getMergeStrategy(runId);
    this.mergingRunId.set(runId);
    try {
      const result = await this.subagentsApi.mergeRunWorktree(ws.id, runId, strategy);
      this.mergeResults.update((map) => ({ ...map, [runId]: result }));
      this.toast.success(
        result.message ||
          `Worktree erfolgreich in ${result.targetBranch} gemergt (${result.strategy}).`,
      );
      await this.refreshRuns(false);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Merge des Worktrees fehlgeschlagen.'));
    } finally {
      this.mergingRunId.set('');
    }
  }

  async cleanupWorktree(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.cleaningRunId.set(runId);
    try {
      const res = await this.subagentsApi.cleanupRunWorktree(ws.id, runId);
      if (res.run) {
        this.runs.update((list) => list.map((r) => (r.id === runId ? res.run! : r)));
      } else {
        await this.refreshRuns(false);
      }
      if (this.activeDiff()?.runId === runId) {
        this.activeDiff.set(null);
      }
      this.toast.success(`Worktree für ${runId} aufgeräumt.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Worktree konnte nicht aufgeräumt werden.'));
    } finally {
      this.cleaningRunId.set('');
    }
  }

  toggleOutputExpanded(runId: string): void {
    this.expandedOutputs.update((prev) => {
      const next = new Set(prev);
      if (next.has(runId)) {
        next.delete(runId);
      } else {
        next.add(runId);
      }
      return next;
    });
  }
}
