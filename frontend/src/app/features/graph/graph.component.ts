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
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSelect,
  ZToast,
} from 'zenit-ui';
import type { ZAlertStatus, ZBadgeStatus, ZSegmentOption } from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { GraphIntelApiService } from '../../core/graph-intel-api.service';
import type { AgentBriefResponse } from '../../core/graph-intel-api.service';
import { WorkstationStateService } from '../../core/stream.service';
import type {
  BusEvent,
  CodeGraphSummary,
  ContextPressure,
  FederatedGraphSummary,
  GraphEdge,
  GraphNode,
  GraphNodeExplain,
  GraphPathResult,
  GraphQueryResult,
  GraphWatcherStatus,
  HandoffRecord,
  LayerConfig,
  ModelOption,
  ProviderStatus,
  RepoAuditResult,
  RepoOptimizeResult,
} from '../../core/models';
import { GraphCanvasComponent } from './graph-canvas.component';
import { GraphAnalyticsComponent } from './graph-analytics.component';
import { GraphV3StudioComponent } from './graph-v3-studio.component';
import { GraphV4IntelComponent } from './graph-v4-intel.component';
import { GraphV5LabComponent } from './graph-v5-lab.component';
import { GraphApiConnectionsComponent } from './graph-api-connections.component';
import { GraphMultiProjectComponent } from './graph-multi-project.component';
import { GraphMainFederatedPanelComponent } from './graph-main-federated-panel.component';
import { GraphMainNodeInspectorComponent } from './graph-main-node-inspector.component';
import { GraphMainAgentBriefComponent } from './graph-main-agent-brief.component';
import { GraphMainOptimizerTabComponent } from './graph-main-optimizer-tab.component';
import { GraphMainHandoffTabComponent } from './graph-main-handoff-tab.component';
import {
  copyToClipboard,
  extractError,
  formatInt,
  formatPercent,
  formatTimestamp,
  healthBadgeStatus,
  shortPath,
} from './graph-ui.util';

type GraphHubTab =
  | 'graph'
  | 'api'
  | 'multi-project'
  | 'analytics'
  | 'guardrails'
  | 'intel'
  | 'lab'
  | 'optimizer'
  | 'handoff';

type GraphHubGroup = 'explore' | 'analyze' | 'optimizer' | 'handoff';

interface GraphSubTabOption {
  value: GraphHubTab;
  label: string;
  icon: string;
}

const GROUP_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'explore', label: 'Graph & Karten' },
  { value: 'analyze', label: 'Analyse & Lab' },
  { value: 'optimizer', label: 'AI-Repo-Setup' },
  { value: 'handoff', label: 'Context & Handoff' },
];

const SUB_TABS_BY_GROUP: Record<GraphHubGroup, readonly GraphSubTabOption[]> = {
  explore: [
    { value: 'graph', label: 'Code Knowledge Graph', icon: 'account_tree' },
    { value: 'api', label: 'API-Verbindungen', icon: 'cable' },
    { value: 'multi-project', label: 'Multi-Projekt-Graph', icon: 'hub' },
  ],
  analyze: [
    { value: 'analytics', label: 'Architektur & Impact', icon: 'analytics' },
    { value: 'guardrails', label: 'Guardrails & Export', icon: 'gavel' },
    { value: 'intel', label: 'GQL & Planer', icon: 'terminal' },
    { value: 'lab', label: 'Diff, Clones & Bench', icon: 'science' },
  ],
  optimizer: [],
  handoff: [],
};

function groupForGraphTab(tab: GraphHubTab): GraphHubGroup {
  switch (tab) {
    case 'graph':
    case 'api':
    case 'multi-project':
      return 'explore';
    case 'analytics':
    case 'guardrails':
    case 'intel':
    case 'lab':
      return 'analyze';
    case 'optimizer':
      return 'optimizer';
    case 'handoff':
      return 'handoff';
  }
}

@Component({
  selector: 'app-graph',
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZSelect,
    ZSegment,
    ZAlert,
    ZAlertAction,
    ZEmptyState,
    ZEmptyAction,
    ZMetrics,
    ZMetric,
    ZIcon,
    GraphCanvasComponent,
    GraphAnalyticsComponent,
    GraphV3StudioComponent,
    GraphV4IntelComponent,
    GraphV5LabComponent,
    GraphApiConnectionsComponent,
    GraphMultiProjectComponent,
    GraphMainFederatedPanelComponent,
    GraphMainNodeInspectorComponent,
    GraphMainAgentBriefComponent,
    GraphMainOptimizerTabComponent,
    GraphMainHandoffTabComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph.component.html',
  styleUrl: './graph.component.css',
})
export class GraphComponent {
  private readonly api = inject(ApiService);
  private readonly intelApi = inject(GraphIntelApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly destroyRef = inject(DestroyRef);
  readonly state = inject(WorkstationStateService);

  readonly groupOptions = GROUP_OPTIONS;
  readonly activeTab = signal<GraphHubTab>('graph');
  readonly activeGroup = computed<GraphHubGroup>(() => groupForGraphTab(this.activeTab()));
  readonly activeSubTabs = computed<readonly GraphSubTabOption[]>(
    () => SUB_TABS_BY_GROUP[this.activeGroup()],
  );
  readonly selectedLayer = signal<string>('');
  readonly refreshingAll = signal(false);

  private readonly lastSubTabByGroup: Record<'explore' | 'analyze', GraphHubTab> = {
    explore: 'graph',
    analyze: 'analytics',
  };

  // Tab 1: Code Knowledge Graph & Engine v2 Watcher / Federated state
  readonly graph = signal<CodeGraphSummary | null>(null);
  readonly loadingGraph = signal(false);
  readonly buildingGraph = signal(false);
  readonly graphError = signal('');

  readonly watcherStatus = signal<GraphWatcherStatus | null>(null);
  readonly togglingWatcher = signal(false);
  readonly syncingWatcher = signal(false);
  readonly liveSyncState = signal<'idle' | 'pending' | 'synced'>('idle');
  readonly lastLiveEventMessage = signal('');
  readonly graphRevision = signal(0);

  // Autonomous Agent Brief (Zero-LLM)
  readonly briefOpen = signal(false);
  readonly briefMaxTokens = signal(800);
  readonly loadingBrief = signal(false);
  readonly writingBrief = signal(false);
  readonly briefError = signal('');
  readonly agentBrief = signal<AgentBriefResponse | null>(null);

  readonly federatedOpen = signal(false);
  readonly loadingFederated = signal(false);
  readonly federatedError = signal('');
  readonly federatedGraph = signal<FederatedGraphSummary | null>(null);
  readonly useUnifiedCanvas = signal(false);

  readonly analyticsSeedIds = signal<string[]>([]);
  readonly analyticsHighlightedIds = signal<string[]>([]);
  readonly highlightSource = signal<'analytics' | 'path' | null>(null);

  graphQueryInput = '';
  readonly queryingGraph = signal(false);
  readonly queryResult = signal<GraphQueryResult | null>(null);
  readonly queryError = signal('');

  pathFromInput = '';
  pathToInput = '';
  readonly tracingPath = signal(false);
  readonly pathResult = signal<GraphPathResult | null>(null);
  readonly pathError = signal('');

  readonly selectedNodeId = signal('');
  readonly loadingExplain = signal(false);
  readonly explainedNode = signal<GraphNodeExplain | null>(null);
  readonly explainError = signal('');

  // Tab: Optimales AI-Repo-Setup
  readonly audit = signal<RepoAuditResult | null>(null);
  readonly loadingAudit = signal(false);
  readonly auditError = signal('');
  readonly installGitHook = signal(true);
  readonly optimizing = signal(false);
  readonly optimizeResult = signal<RepoOptimizeResult | null>(null);

  // Tab: Context-Guard & Handoff-System
  readonly pressureModel = signal('');
  readonly pressure = signal<ContextPressure | null>(null);
  readonly loadingPressure = signal(false);
  readonly pressureError = signal('');

  readonly handoffTitle = signal('');
  readonly handoffSummary = signal('');
  readonly handoffNextStepsText = signal('');
  readonly creatingHandoff = signal(false);
  readonly handoffs = signal<HandoffRecord[]>([]);
  readonly loadingHandoffs = signal(false);
  readonly handoffError = signal('');
  readonly deletingHandoffId = signal('');
  readonly resumingHandoffId = signal('');

  readonly resumeProvider = signal('');
  readonly resumeModel = signal('');

  private lastWorkspaceId = '';
  private loadEpoch = 0;
  private briefSeq = 0;
  private eventsSeededForWs = '';
  private seenWatcherEventIds = new Set<string>();
  private watcherDebounceTimer: ReturnType<typeof setTimeout> | null = null;
  private liveSyncedBadgeTimer: ReturnType<typeof setTimeout> | null = null;

  readonly healthBadgeStatus = healthBadgeStatus;
  readonly shortNodeId = shortPath;
  readonly formatNumber = formatInt;
  readonly formatPercent = formatPercent;
  readonly formatTimestamp = formatTimestamp;

  readonly layers = computed<LayerConfig[]>(() => this.state.selectedWorkspace()?.layers ?? []);

  readonly graphRevisionStamp = computed<string>(() => {
    return `${this.graph()?.generatedAt ?? ''}::${this.graphRevision()}`;
  });

  readonly activeScopeLabel = computed<string>(() => {
    const ws = this.state.selectedWorkspace();
    if (!ws) return '';
    const layerId = this.selectedLayer();
    if (!layerId) return ws.name;
    const match = (ws.layers ?? []).find((l) => l.id === layerId);
    return match ? `${ws.name} / ${match.name}` : `${ws.name} / ${layerId}`;
  });

  readonly headerSubtitle = computed<string>(() => {
    const ws = this.state.selectedWorkspace();
    if (!ws) {
      return 'Code Knowledge Graph, API-Verbindungen, Multi-Projekt-Analyse, Guardrails, GQL & Handoffs';
    }
    return `Graph Studio, API-Verbindungen, Multi-Projekt-Graph & Handoffs für ${this.activeScopeLabel()}`;
  });

  readonly isWatcherActive = computed<boolean>(() => {
    const st = this.watcherStatus();
    return Boolean(st?.enabled && st?.running);
  });

  readonly displayCacheHitRate = computed<number | null>(() => {
    const bs = this.graph()?.buildStats;
    if (bs !== undefined) return bs.cacheHitRate;
    const st = this.watcherStatus();
    return st ? st.cacheHitRate : null;
  });

  readonly displayBuildDurationMs = computed<number | null>(() => {
    const bs = this.graph()?.buildStats;
    if (bs !== undefined) return bs.durationMs;
    const st = this.watcherStatus();
    return st?.lastRebuildMs ?? null;
  });

  readonly activeCanvasGraph = computed<CodeGraphSummary | null>(() => {
    if (this.useUnifiedCanvas() && this.federatedGraph()?.unified) {
      return this.federatedGraph()!.unified!;
    }
    return this.graph();
  });

  readonly selectedNode = computed<GraphNode | null>(() => {
    const explained = this.explainedNode()?.node;
    if (explained) return explained;
    const id = this.selectedNodeId();
    if (!id) return null;
    const nodes = this.activeCanvasGraph()?.nodes ?? this.graph()?.nodes ?? [];
    return nodes.find((n) => n.id === id || n.file === id) ?? null;
  });

  readonly effectiveSeedNodeIds = computed<string[]>(() => {
    const src = this.highlightSource();
    if (src === 'path') {
      const pr = this.pathResult();
      if (!pr?.found || !pr.nodes || pr.nodes.length === 0) return [];
      const first = pr.nodes[0].id;
      const last = pr.nodes[pr.nodes.length - 1].id;
      return first === last ? [first] : [first, last];
    }
    if (src === 'analytics') {
      return this.analyticsSeedIds();
    }
    return [];
  });

  readonly effectiveHighlightedNodeIds = computed<string[]>(() => {
    const src = this.highlightSource();
    if (src === 'path') {
      const pr = this.pathResult();
      if (!pr?.found || !pr.nodes) return [];
      return pr.nodes.map((n) => n.id);
    }
    if (src === 'analytics') {
      return this.analyticsHighlightedIds();
    }
    return [];
  });

  readonly hasCanvasHighlights = computed<boolean>(() => {
    return (
      this.effectiveSeedNodeIds().length > 0 ||
      this.effectiveHighlightedNodeIds().length > 0
    );
  });

  readonly highlightSourceLabel = computed<string>(() => {
    return this.highlightSource() === 'path' ? 'Pfad-Tracer' : 'Impact / Analyse';
  });

  readonly highlightTabHint = computed<string>(() => {
    switch (this.activeTab()) {
      case 'analytics':
        return 'Springe direkt zur interaktiven Karte, um Blast-Radius, Zyklen oder gepackte Dateien visuell zu prüfen.';
      case 'guardrails':
        return 'Springe direkt zur interaktiven Karte, um Regelverstöße, Communities oder extrahierte Subgraphen visuell zu prüfen.';
      case 'intel':
        return 'Springe direkt zur interaktiven Karte, um GQL-Treffer, Contract-Drift, Plan-Schritte oder Call-Chains visuell zu prüfen.';
      default:
        return '';
    }
  });

  readonly agentBriefSummaryLabel = computed<string>(() => {
    const br = this.agentBrief();
    if (br) {
      return `~${this.formatNumber(br.estimatedTokens)} Tokens · Note ${br.healthGrade} · ${br.activeWarnings?.length ?? 0} Hinweise`;
    }
    return `~${this.briefMaxTokens()} Tokens Budget · Zero-LLM Orientierung`;
  });

  readonly languageEntries = computed<{ name: string; count: number }[]>(() => {
    const langs = this.graph()?.languages;
    if (!langs) return [];
    return Object.entries(langs)
      .map(([name, count]) => ({ name, count }))
      .sort((a, b) => b.count - a.count)
      .slice(0, 6);
  });

  readonly passedChecksCount = computed<number>(() => {
    const checks = this.audit()?.checks ?? [];
    return checks.filter((c) => c.passed).length;
  });

  readonly availableProviders = computed<ProviderStatus[]>(() => this.state.providers());

  readonly allKnownModels = computed<ModelOption[]>(() => {
    const seen = new Set<string>();
    const result: ModelOption[] = [];
    for (const p of this.state.providers()) {
      for (const m of p.models ?? []) {
        if (!seen.has(m.id)) {
          seen.add(m.id);
          result.push(m);
        }
      }
    }
    return result;
  });

  readonly resumeModelOptions = computed<ModelOption[]>(() => {
    const selectedProv =
      this.resumeProvider() ||
      this.state.selectedWorkspace()?.defaultProvider ||
      this.state.activeProvider();
    const match = this.state.providers().find((p) => p.id === selectedProv);
    return match?.models ?? this.allKnownModels();
  });

  constructor() {
    this.destroyRef.onDestroy(() => {
      this.clearLiveTimers();
    });

    // Deep-link support for /graph?tab=api, /graph?tab=multi-project, /graph?tab=v3, etc. (survives F5)
    const initialTab = this.parseTabParam(this.route.snapshot.queryParamMap.get('tab'));
    if (initialTab) {
      this.activeTab.set(initialTab);
      this.recordLastSubTab(initialTab);
    }
    this.route.queryParamMap.pipe(takeUntilDestroyed()).subscribe((params) => {
      const parsed = this.parseTabParam(params.get('tab'));
      if (parsed && parsed !== this.activeTab()) {
        this.activeTab.set(parsed);
        this.recordLastSubTab(parsed);
      }
    });

    // Reload graph data cleanly on workspace change
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const wsId = ws?.id ?? '';
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;

      untracked(() => {
        this.clearLiveTimers();
        this.eventsSeededForWs = '';
        this.seenWatcherEventIds.clear();
        this.liveSyncState.set('idle');
        this.lastLiveEventMessage.set('');
        this.selectedLayer.set('');
        this.resetGraphSubViews();
        this.agentBrief.set(null);
        this.briefError.set('');
        this.federatedOpen.set(false);
        this.federatedGraph.set(null);
        this.federatedError.set('');
        this.useUnifiedCanvas.set(false);
        this.optimizeResult.set(null);
        this.pressureModel.set('');
        this.resumeProvider.set('');
        this.resumeModel.set('');
        this.resetHandoffForm();

        if (!ws) {
          this.graph.set(null);
          this.audit.set(null);
          this.pressure.set(null);
          this.handoffs.set([]);
          return;
        }
        void this.refreshActiveWorkspace();
      });
    });

    // React smoothly with debounced refresh when live graph watcher/rebuild events stream in
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const events = this.state.activeEvents();
      const wsId = ws?.id ?? '';

      untracked(() => {
        if (!wsId) return;
        if (this.eventsSeededForWs !== wsId) {
          this.eventsSeededForWs = wsId;
          this.seenWatcherEventIds.clear();
          for (const ev of events) {
            if (ev.id) this.seenWatcherEventIds.add(ev.id);
          }
          return;
        }

        let newestGraphEvent: BusEvent | null = null;
        for (const ev of events) {
          if (!ev.id || this.seenWatcherEventIds.has(ev.id)) continue;
          this.seenWatcherEventIds.add(ev.id);
          if (this.isGraphWatcherEvent(ev)) {
            newestGraphEvent = ev;
          }
        }

        if (newestGraphEvent) {
          this.scheduleLiveGraphRefresh(newestGraphEvent.message || 'Code-Graph aktualisiert');
        }
      });
    });
  }

  onGroupSegmentChange(value: string): void {
    switch (value) {
      case 'explore':
        this.setActiveTab(this.lastSubTabByGroup.explore);
        break;
      case 'analyze':
        this.setActiveTab(this.lastSubTabByGroup.analyze);
        break;
      case 'optimizer':
        this.setActiveTab('optimizer');
        break;
      case 'handoff':
        this.setActiveTab('handoff');
        break;
      default: {
        const parsed = this.parseTabParam(value);
        if (parsed) {
          this.setActiveTab(parsed);
        }
      }
    }
  }

  onSubTabKeydown(event: KeyboardEvent, index: number): void {
    const subs = this.activeSubTabs();
    if (subs.length === 0) return;
    let nextIndex = index;
    switch (event.key) {
      case 'ArrowRight':
        nextIndex = (index + 1) % subs.length;
        break;
      case 'ArrowLeft':
        nextIndex = (index - 1 + subs.length) % subs.length;
        break;
      case 'Home':
        nextIndex = 0;
        break;
      case 'End':
        nextIndex = subs.length - 1;
        break;
      default:
        return;
    }
    event.preventDefault();
    const nextSub = subs[nextIndex];
    if (!nextSub) return;
    this.setActiveTab(nextSub.value);
    const currentBtn = event.currentTarget as HTMLElement | null;
    const list = currentBtn?.parentElement;
    const buttons = list?.querySelectorAll<HTMLButtonElement>('[role="tab"]');
    buttons?.[nextIndex]?.focus();
  }

  setActiveTab(tab: GraphHubTab): void {
    this.activeTab.set(tab);
    this.recordLastSubTab(tab);
    const currentParam = this.route.snapshot.queryParamMap.get('tab');
    if (currentParam !== tab) {
      void this.router.navigate([], {
        relativeTo: this.route,
        queryParams: { tab },
        queryParamsHandling: 'merge',
        replaceUrl: true,
      });
    }
  }

  private recordLastSubTab(tab: GraphHubTab): void {
    const grp = groupForGraphTab(tab);
    if (grp === 'explore' || grp === 'analyze') {
      this.lastSubTabByGroup[grp] = tab;
    }
  }

  onLayerChange(layerId: string): void {
    this.selectedLayer.set(layerId);
    this.useUnifiedCanvas.set(false);
    this.resetGraphSubViews();
    this.agentBrief.set(null);
    this.briefError.set('');
    this.optimizeResult.set(null);
    void Promise.all([this.loadGraph(), this.loadAudit()]);
    if (this.briefOpen()) {
      void this.loadAgentBrief(false, false);
    }
  }

  onBriefOpenChange(isOpen: boolean): void {
    this.briefOpen.set(isOpen);
    if (isOpen && !this.agentBrief() && !this.loadingBrief()) {
      void this.loadAgentBrief(false, false);
    }
  }

  onBriefMaxTokensChange(value: number | string): void {
    const n = Number(value);
    if (Number.isFinite(n) && n >= 250) {
      this.briefMaxTokens.set(n);
      if (this.briefOpen()) {
        void this.loadAgentBrief(false, false);
      }
    }
  }

  async loadAgentBrief(write = false, announce = true): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const seq = ++this.briefSeq;
    if (write) {
      this.writingBrief.set(true);
    } else {
      this.loadingBrief.set(true);
    }
    this.briefError.set('');
    try {
      const rep = await this.intelApi.getAgentBrief(ws.id, {
        layer: this.selectedLayer() || undefined,
        maxTokens: this.briefMaxTokens(),
        write,
      });
      if (seq !== this.briefSeq) return;
      this.agentBrief.set(rep);
      this.briefOpen.set(true);
      if (write) {
        this.toast.success(
          rep.writtenPath
            ? `Agent-Brief gespeichert: ${rep.writtenPath}`
            : 'Agent-Brief in .zenit-graph/agent-brief.md geschrieben',
        );
      } else if (announce) {
        this.toast.success(
          `Agent-Brief aktualisiert (~${this.formatNumber(rep.estimatedTokens)} Tokens · Note ${rep.healthGrade})`,
        );
      }
    } catch (err: unknown) {
      if (seq !== this.briefSeq) return;
      const msg = extractError(err, 'Agent-Brief konnte nicht geladen werden.');
      this.briefError.set(msg);
      if (announce || write) {
        this.toast.error(msg);
      }
    } finally {
      if (seq === this.briefSeq) {
        this.loadingBrief.set(false);
        this.writingBrief.set(false);
      }
    }
  }

  onPressureModelChange(model: string): void {
    this.pressureModel.set(model);
    void this.loadPressure();
  }

  onResumeProviderChange(providerId: string): void {
    this.resumeProvider.set(providerId);
    this.resumeModel.set('');
  }

  async refreshActiveWorkspace(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.refreshingAll.set(true);
    try {
      await Promise.all([
        this.loadGraph(),
        this.loadWatcherStatus(),
        this.loadAudit(),
        this.loadPressure(),
        this.loadHandoffs(),
      ]);
      this.graphRevision.update((v) => v + 1);
      if (this.briefOpen()) {
        void this.loadAgentBrief(false, false);
      }
      if (this.federatedOpen() && this.layers().length > 1) {
        void this.loadFederatedGraph();
      }
    } finally {
      this.refreshingAll.set(false);
    }
  }

  // --- Live Background Graph Watcher & Federated Multi-Repo ---

  async loadWatcherStatus(): Promise<void> {
    try {
      const status = await this.api.getGraphWatcherStatus();
      this.watcherStatus.set(status);
    } catch {
      // Watcher status is optional during startup; keep current state silently.
    }
  }

  async toggleWatcher(): Promise<void> {
    const nextEnabled = !(this.watcherStatus()?.enabled ?? true);
    this.togglingWatcher.set(true);
    try {
      const status = await this.api.toggleGraphWatcher(nextEnabled);
      this.watcherStatus.set(status);
      this.toast.success(
        status.enabled
          ? 'Live-Background-Watcher aktiviert'
          : 'Live-Background-Watcher pausiert',
      );
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, 'Live-Watcher konnte nicht umgeschaltet werden.'),
      );
    } finally {
      this.togglingWatcher.set(false);
    }
  }

  async triggerWatcherSync(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.syncingWatcher.set(true);
    try {
      const res = await this.api.triggerGraphWatcherSync(ws.id);
      if (res.status) {
        this.watcherStatus.set(res.status);
      }
      if (!this.selectedLayer() && res.graph) {
        this.graph.set(res.graph);
      } else {
        await this.loadGraph();
      }
      const stats = res.graph?.buildStats;
      const detail = stats
        ? ` (${this.formatNumber(stats.durationMs)} ms · Cache-Hit ${stats.cacheHitRate} %)`
        : '';
      this.toast.success(`Graph erfolgreich synchronisiert${detail}`);
      if (this.federatedOpen() && this.layers().length > 1) {
        void this.loadFederatedGraph();
      }
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, 'Live-Graph-Synchronisation fehlgeschlagen.'),
      );
    } finally {
      this.syncingWatcher.set(false);
    }
  }

  toggleFederatedView(): void {
    const next = !this.federatedOpen();
    this.federatedOpen.set(next);
    if (!next) {
      this.useUnifiedCanvas.set(false);
      return;
    }
    if (!this.federatedGraph()) {
      void this.loadFederatedGraph();
    }
  }

  closeFederatedView(): void {
    this.federatedOpen.set(false);
    this.useUnifiedCanvas.set(false);
  }

  toggleUnifiedCanvas(): void {
    if (!this.federatedGraph()?.unified) return;
    this.useUnifiedCanvas.update((v) => !v);
  }

  focusFederatedLayer(layerId: string): void {
    this.useUnifiedCanvas.set(false);
    if (this.selectedLayer() !== layerId) {
      this.onLayerChange(layerId);
    }
  }

  async loadFederatedGraph(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingFederated.set(true);
    this.federatedError.set('');
    try {
      const res = await this.api.getGraphFederated(ws.id);
      this.federatedGraph.set(res);
    } catch (err: unknown) {
      this.federatedError.set(
        extractError(err, 'Federated Multi-Repo Graph konnte nicht geladen werden.'),
      );
    } finally {
      this.loadingFederated.set(false);
    }
  }

  // --- Canvas & Analytics Event Handlers ---

  onSelectNode(node: GraphNode): void {
    if (!node?.id) return;
    void this.explainNode(node.id);
  }

  onAnalyticsHighlight(evt: { seeds: string[]; affected: string[] }): void {
    const seeds = evt.seeds ?? [];
    const affected = evt.affected ?? [];
    this.analyticsSeedIds.set(seeds);
    this.analyticsHighlightedIds.set(affected);
    if (seeds.length > 0 || affected.length > 0) {
      this.highlightSource.set('analytics');
    } else if (this.highlightSource() === 'analytics') {
      this.highlightSource.set(null);
    }
  }

  onAnalyticsInspectNode(nodeId: string): void {
    if (!nodeId) return;
    this.setActiveTab('graph');
    void this.explainNode(nodeId);
  }

  clearCanvasHighlights(): void {
    this.analyticsSeedIds.set([]);
    this.analyticsHighlightedIds.set([]);
    this.highlightSource.set(null);
  }

  // --- Tab 1: Graph Loading, Building, Query, Path, Explain ---

  async loadGraph(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const epoch = ++this.loadEpoch;
    const layer = this.selectedLayer();

    this.loadingGraph.set(true);
    this.graphError.set('');
    try {
      const res = await this.api.getCodeGraph(ws.id, layer);
      if (epoch !== this.loadEpoch) return;
      this.graph.set(res && res.nodeCount > 0 ? res : res ?? null);
    } catch (err: unknown) {
      if (epoch !== this.loadEpoch) return;
      if (this.isNotFoundError(err)) {
        this.graph.set(null);
      } else {
        this.graph.set(null);
        this.graphError.set(extractError(err, 'Graph konnte nicht geladen werden.'));
      }
    } finally {
      if (epoch === this.loadEpoch) {
        this.loadingGraph.set(false);
      }
    }
  }

  async buildGraph(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const layer = this.selectedLayer();

    this.buildingGraph.set(true);
    this.graphError.set('');
    try {
      const res = await this.api.buildCodeGraph(ws.id, layer);
      this.graph.set(res);
      this.graphRevision.update((v) => v + 1);
      this.resetGraphSubViews();
      this.toast.success(
        `Knowledge Graph gebaut (${this.formatNumber(res.nodeCount)} Knoten, ${this.formatNumber(res.edgeCount)} Kanten)`,
      );
      void this.loadAudit();
      void this.loadWatcherStatus();
      if (this.briefOpen()) {
        void this.loadAgentBrief(false, false);
      }
    } catch (err: unknown) {
      const msg = extractError(err, 'Knowledge Graph konnte nicht gebaut werden.');
      this.graphError.set(msg);
      this.toast.error(msg);
    } finally {
      this.buildingGraph.set(false);
    }
  }

  async runGraphQuery(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const q = this.graphQueryInput.trim();
    if (!ws) return;
    if (!q) {
      this.toast.warning('Bitte einen Suchbegriff für die Graph-Abfrage eingeben.');
      return;
    }

    this.queryingGraph.set(true);
    this.queryError.set('');
    try {
      const res = await this.api.queryCodeGraph(ws.id, q, this.selectedLayer());
      this.queryResult.set(res);
    } catch (err: unknown) {
      this.queryError.set(extractError(err, 'Graph-Abfrage fehlgeschlagen.'));
    } finally {
      this.queryingGraph.set(false);
    }
  }

  async runPathTrace(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const from = this.pathFromInput.trim();
    const to = this.pathToInput.trim();
    if (!ws) return;
    if (!from || !to) {
      this.toast.warning('Bitte sowohl Start-Knoten als auch Ziel-Knoten angeben.');
      return;
    }

    this.tracingPath.set(true);
    this.pathError.set('');
    try {
      const res = await this.api.traceCodeGraphPath(ws.id, from, to, this.selectedLayer());
      this.pathResult.set(res);
      if (res.found && res.nodes && res.nodes.length > 0) {
        this.highlightSource.set('path');
      } else if (this.highlightSource() === 'path') {
        this.highlightSource.set(null);
      }
    } catch (err: unknown) {
      this.pathError.set(extractError(err, 'Pfad-Verfolgung fehlgeschlagen.'));
    } finally {
      this.tracingPath.set(false);
    }
  }

  swapPathEndpoints(): void {
    const prevFrom = this.pathFromInput;
    this.pathFromInput = this.pathToInput;
    this.pathToInput = prevFrom;
  }

  setPathFromNode(nodeId: string): void {
    this.pathFromInput = nodeId;
    this.toast.info(`Pfad-Start auf „${this.shortNodeId(nodeId)}“ gesetzt`);
  }

  setPathToNode(nodeId: string): void {
    this.pathToInput = nodeId;
    this.toast.info(`Pfad-Ziel auf „${this.shortNodeId(nodeId)}“ gesetzt`);
  }

  async explainNode(nodeId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !nodeId) return;

    this.selectedNodeId.set(nodeId);
    this.loadingExplain.set(true);
    this.explainError.set('');
    try {
      const res = await this.api.explainCodeGraphNode(ws.id, nodeId, this.selectedLayer());
      this.explainedNode.set(res);
    } catch (err: unknown) {
      this.explainedNode.set(null);
      this.explainError.set(extractError(err, 'Knoten-Details konnten nicht geladen werden.'));
    } finally {
      this.loadingExplain.set(false);
    }
  }

  closeInspector(): void {
    this.selectedNodeId.set('');
    this.explainedNode.set(null);
    this.explainError.set('');
  }

  // --- Repo Audit & 1-Click Optimizer ---

  async loadAudit(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingAudit.set(true);
    this.auditError.set('');
    try {
      const res = await this.api.auditRepoReadiness(ws.id, this.selectedLayer());
      this.audit.set(res);
    } catch (err: unknown) {
      this.auditError.set(extractError(err, 'AI-Readiness Audit konnte nicht geladen werden.'));
    } finally {
      this.loadingAudit.set(false);
    }
  }

  async runOptimizeRepo(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.optimizing.set(true);
    this.auditError.set('');
    try {
      const res = await this.api.optimizeRepo(ws.id, {
        layer: this.selectedLayer() || undefined,
        installGitHook: this.installGitHook(),
        rebuildGraph: true,
      });
      this.optimizeResult.set(res);
      if (res.audit) {
        this.audit.set(res.audit);
      }
      if (res.graph) {
        this.graph.set(res.graph);
      }
      this.toast.success(
        `Repository optimiert · AI-Readiness: ${res.audit.score} % (Note ${res.audit.grade})`,
      );
      this.setActiveTab('optimizer');
    } catch (err: unknown) {
      const msg = extractError(err, 'Repository-Optimierung fehlgeschlagen.');
      this.auditError.set(msg);
      this.toast.error(msg);
    } finally {
      this.optimizing.set(false);
    }
  }

  // --- Context-Guard & Handoff-System ---

  async loadPressure(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingPressure.set(true);
    this.pressureError.set('');
    try {
      const res = await this.api.getContextPressure(ws.id, this.pressureModel());
      this.pressure.set(res);
    } catch (err: unknown) {
      this.pressureError.set(extractError(err, 'Kontext-Auslastung konnte nicht geladen werden.'));
    } finally {
      this.loadingPressure.set(false);
    }
  }

  async loadHandoffs(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingHandoffs.set(true);
    this.handoffError.set('');
    try {
      const res = await this.api.listHandoffs(ws.id);
      this.handoffs.set(res.handoffs ?? []);
    } catch (err: unknown) {
      this.handoffError.set(extractError(err, 'Handoffs konnten nicht geladen werden.'));
    } finally {
      this.loadingHandoffs.set(false);
    }
  }

  jumpOrCreateHandoff(): void {
    if (this.activeTab() !== 'handoff') {
      this.setActiveTab('handoff');
      return;
    }
    void this.createHandoff();
  }

  async createHandoff(
    explicitTrigger?: 'manual' | 'context_threshold' | 'pipeline_checkpoint',
  ): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const nextSteps = this.handoffNextStepsText()
      .split('\n')
      .map((line) => line.replace(/^[-*\d.)\s]+/, '').trim())
      .filter((line) => line.length > 0);

    const trigger =
      explicitTrigger ?? (this.pressure()?.recommendHandoff ? 'context_threshold' : 'manual');

    this.creatingHandoff.set(true);
    this.handoffError.set('');
    try {
      const res = await this.api.createHandoff(ws.id, {
        layerId: this.selectedLayer() || undefined,
        title: this.handoffTitle().trim() || undefined,
        summary: this.handoffSummary().trim() || undefined,
        nextSteps: nextSteps.length > 0 ? nextSteps : undefined,
        trigger,
      });
      this.handoffs.update((list) => [res.handoff, ...list.filter((item) => item.id !== res.handoff.id)]);
      this.resetHandoffForm();
      this.toast.success(
        `Handoff gespeichert (~${this.formatNumber(res.handoff.savedTokensEstimate)} Tokens eingespart)`,
      );
      void this.loadPressure();
      void this.loadAudit();
    } catch (err: unknown) {
      const msg = extractError(err, 'Handoff konnte nicht erstellt werden.');
      this.handoffError.set(msg);
      this.toast.error(msg);
    } finally {
      this.creatingHandoff.set(false);
    }
  }

  async deleteHandoff(handoff: HandoffRecord): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.deletingHandoffId.set(handoff.id);
    try {
      await this.api.deleteHandoff(ws.id, handoff.id);
      this.handoffs.update((list) => list.filter((item) => item.id !== handoff.id));
      this.toast.success('Handoff gelöscht');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Handoff konnte nicht gelöscht werden.'));
    } finally {
      this.deletingHandoffId.set('');
    }
  }

  async resumeHandoff(handoff: HandoffRecord): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.resumingHandoffId.set(handoff.id);
    try {
      const res = await this.api.resumeFromHandoff(ws.id, handoff.id, {
        provider: this.resumeProvider() || undefined,
        model: this.resumeModel() || undefined,
        layerId: handoff.layerId || this.selectedLayer() || undefined,
      });
      this.toast.success(
        `Frische Session mit Handoff „${res.handoff.title || handoff.title}“ gestartet`,
      );
      void this.state.refreshWorkspaces();
      void this.loadPressure();
      await this.router.navigateByUrl('/mission-control');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Session konnte nicht aus dem Handoff gestartet werden.'));
    } finally {
      this.resumingHandoffId.set('');
    }
  }

  resetHandoffForm(): void {
    this.handoffTitle.set('');
    this.handoffSummary.set('');
    this.handoffNextStepsText.set('');
  }

  async copyText(text: string, label: string): Promise<void> {
    const ok = await copyToClipboard(text);
    if (ok) {
      this.toast.success(`${label} in die Zwischenablage kopiert`);
    } else {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  // --- Formatting & Status Helpers ---

  cacheHitBadgeStatus(rate: number): ZBadgeStatus {
    if (rate >= 70) return 'success';
    if (rate >= 30) return 'info';
    return 'neutral';
  }

  pressureBadgeStatus(level: ContextPressure['level']): ZBadgeStatus {
    if (level === 'healthy') return 'success';
    if (level === 'warning') return 'warning';
    return 'danger';
  }

  pressureAlertStatus(level: ContextPressure['level']): ZAlertStatus {
    return level === 'critical' ? 'danger' : 'warning';
  }

  pressureLevelLabel(level: ContextPressure['level']): string {
    if (level === 'healthy') return 'Gesund';
    if (level === 'warning') return 'Erhöht';
    return 'Kritisch';
  }

  confidenceBadgeStatus(conf: GraphEdge['confidence']): ZBadgeStatus {
    return conf === 'EXTRACTED' ? 'success' : 'warning';
  }

  edgeKey(edge: GraphEdge, idx: number): string {
    return `${edge.from}-${edge.to}-${edge.relation}-${idx}`;
  }

  private parseTabParam(raw: string | null): GraphHubTab | null {
    const val = (raw ?? '').trim().toLowerCase();
    switch (val) {
      case 'graph':
        return 'graph';
      case 'api':
      case 'api-connections':
        return 'api';
      case 'multi-project':
      case 'multiproject':
      case 'multi':
        return 'multi-project';
      case 'analytics':
      case 'v2':
      case 'impact':
        return 'analytics';
      case 'guardrails':
      case 'v3':
      case 'studio':
        return 'guardrails';
      case 'intel':
      case 'v4':
      case 'gql':
        return 'intel';
      case 'lab':
      case 'v5':
      case 'diff':
      case 'clones':
      case 'bench':
        return 'lab';
      case 'optimizer':
      case 'setup':
      case 'readiness':
        return 'optimizer';
      case 'handoff':
      case 'context':
        return 'handoff';
      default:
        return null;
    }
  }

  private isGraphWatcherEvent(ev: BusEvent): boolean {
    if (!ev) return false;
    const agent = (ev.agentName ?? '').toLowerCase();
    if (agent === 'graph-watcher' || agent === 'codegraph') {
      return true;
    }
    if (ev.data && (ev.data['rebuildMs'] !== undefined || ev.data['graphRebuilt'] === true)) {
      return true;
    }
    const msg = (ev.message ?? '').toLowerCase();
    return msg.includes('code-graph aktualisiert') || msg.includes('knowledge graph');
  }

  private scheduleLiveGraphRefresh(message: string): void {
    this.lastLiveEventMessage.set(message);
    this.liveSyncState.set('pending');

    if (this.watcherDebounceTimer) {
      clearTimeout(this.watcherDebounceTimer);
    }
    if (this.liveSyncedBadgeTimer) {
      clearTimeout(this.liveSyncedBadgeTimer);
      this.liveSyncedBadgeTimer = null;
    }

    this.watcherDebounceTimer = setTimeout(() => {
      this.watcherDebounceTimer = null;
      void Promise.all([this.loadGraph(), this.loadWatcherStatus()]).then(() => {
        this.graphRevision.update((v) => v + 1);
        if (this.briefOpen()) {
          void this.loadAgentBrief(false, false);
        }
        this.liveSyncState.set('synced');
        this.liveSyncedBadgeTimer = setTimeout(() => {
          this.liveSyncedBadgeTimer = null;
          if (this.liveSyncState() === 'synced') {
            this.liveSyncState.set('idle');
          }
        }, 6000);
      });
    }, 850);
  }

  private clearLiveTimers(): void {
    if (this.watcherDebounceTimer) {
      clearTimeout(this.watcherDebounceTimer);
      this.watcherDebounceTimer = null;
    }
    if (this.liveSyncedBadgeTimer) {
      clearTimeout(this.liveSyncedBadgeTimer);
      this.liveSyncedBadgeTimer = null;
    }
  }

  private resetGraphSubViews(): void {
    this.queryResult.set(null);
    this.queryError.set('');
    this.pathResult.set(null);
    this.pathError.set('');
    this.selectedNodeId.set('');
    this.explainedNode.set(null);
    this.explainError.set('');
    this.clearCanvasHighlights();
  }

  private isNotFoundError(err: unknown): boolean {
    if (typeof err === 'object' && err !== null && 'status' in err) {
      return (err as { status?: number }).status === 404;
    }
    return false;
  }
}
