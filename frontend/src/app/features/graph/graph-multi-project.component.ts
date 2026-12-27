import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZEmptyState,
  ZIcon,
  ZMetric,
  ZMetrics,
  ZPanel,
  ZPanelActions,
  ZToast,
} from 'zenit-ui';
import { WorkstationStateService } from '../../core/stream.service';
import type {
  CodeGraphSummary,
  GraphImpactReport,
  GraphNode,
  Workspace,
} from '../../core/models';
import {
  GraphIntelApiService,
  type MultiProjectCrossLink,
  type MultiProjectGraphSummary,
  type ProjectDependencyLink,
} from '../../core/graph-intel-api.service';
import { GraphCanvasComponent } from './graph-canvas.component';
import { GraphApiConnectionsComponent } from './graph-api-connections.component';
import { GraphMpMatrixComponent } from './graph-mp-matrix.component';
import { GraphMpImpactComponent } from './graph-mp-impact.component';
import {
  clampPercent,
  copyToClipboard,
  extractError,
  formatInt,
  formatTimestamp,
  gradeBadgeStatus,
  healthBadgeStatus,
  riskAlertStatus,
  riskBadgeStatus,
  riskLabel,
} from './graph-ui.util';
import {
  buildImpactProjectGroups,
  buildImpactTargetSuggestions,
  EDGE_FILTER_CHIPS,
  extractLayerPrefix,
  filterUnifiedGraph,
  IMPACT_DEPTH_OPTIONS,
  pairKey,
  stripLayerPrefix,
  type ImpactProjectGroup,
  type ImpactSuggestion,
  type MultiEdgeFilter,
} from './graph-mp-util';

@Component({
  selector: 'app-graph-multi-project',
  imports: [
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZCheckbox,
    ZAlert,
    ZEmptyState,
    ZMetrics,
    ZMetric,
    ZIcon,
    GraphCanvasComponent,
    GraphApiConnectionsComponent,
    GraphMpMatrixComponent,
    GraphMpImpactComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-multi-project.component.html',
  styleUrl: './graph-multi-project.component.css',
})
export class GraphMultiProjectComponent {
  readonly state = inject(WorkstationStateService);
  private readonly intelApi = inject(GraphIntelApiService);
  private readonly toast = inject(ZToast);

  // --- Inputs & Outputs ---
  readonly activeWorkspaceId = input<string>('');
  readonly inspectNode = output<string>();

  // --- Constants & Pure Helpers ---
  readonly edgeFilterChips = EDGE_FILTER_CHIPS;
  readonly impactDepthOptions = IMPACT_DEPTH_OPTIONS;
  readonly extractLayerPrefix = extractLayerPrefix;
  readonly stripLayerPrefix = stripLayerPrefix;
  readonly pairKey = pairKey;
  readonly healthBadgeStatus = healthBadgeStatus;
  readonly gradeBadgeStatus = gradeBadgeStatus;
  readonly riskBadgeStatus = riskBadgeStatus;
  readonly riskAlertStatus = riskAlertStatus;
  readonly riskLabel = riskLabel;
  readonly clampPercent = clampPercent;
  readonly formatInt = formatInt;
  readonly formatTimestamp = formatTimestamp;

  // --- Selection & Data State ---
  readonly selectedWorkspaceIds = signal<string[]>([]);
  readonly mode = signal<'multi' | 'solution-layers'>('multi');
  readonly loadingGraph = signal(false);
  readonly graphError = signal('');
  readonly multiGraph = signal<MultiProjectGraphSummary | null>(null);

  // --- Matrix, Canvas & Embedded API Preview State ---
  readonly expandedPairs = signal<Set<string>>(new Set());
  readonly visibleLayers = signal<Set<string>>(new Set()); // empty = all layers visible
  readonly edgeFilter = signal<MultiEdgeFilter>('all');
  readonly crossProjectEdgesOnly = signal<boolean>(false);
  readonly selectedCanvasNode = signal<GraphNode | null>(null);
  readonly showEmbeddedApiMap = signal<boolean>(false);

  // --- Blast Radius Simulator State ---
  impactTargetInput = '';
  readonly impactMaxDepth = signal<number>(4);
  readonly simulatingImpact = signal<boolean>(false);
  readonly impactError = signal<string>('');
  readonly impactReport = signal<GraphImpactReport | null>(null);
  readonly impactSeedIds = signal<string[]>([]);
  readonly impactAffectedIds = signal<string[]>([]);

  private graphSeq = 0;
  private impactSeq = 0;
  private initialized = false;

  readonly workspaces = computed<Workspace[]>(() => this.state.workspaces());

  readonly activeWorkspace = computed<Workspace | null>(() => {
    const id = this.activeWorkspaceId() || this.state.selectedWorkspaceIdResolved();
    return this.workspaces().find((w) => w.id === id) ?? this.state.selectedWorkspace();
  });

  readonly activeSolutionLayerCount = computed<number>(() => {
    const ws = this.activeWorkspace();
    if (!ws) return 0;
    return (ws.layers ?? []).length > 0 ? ws.layers!.length : 1;
  });

  readonly layerGraphs = computed<CodeGraphSummary[]>(() => {
    const fed = this.multiGraph();
    if (!fed) return [];
    return fed.layers ?? fed.layerGraphs ?? [];
  });

  readonly projectMatrix = computed<ProjectDependencyLink[]>(() => {
    return this.multiGraph()?.projectMatrix ?? [];
  });

  readonly matrixLookup = computed<Map<string, ProjectDependencyLink>>(() => {
    const map = new Map<string, ProjectDependencyLink>();
    for (const link of this.projectMatrix()) {
      map.set(this.pairKey(link.fromLayer, link.toLayer), link);
    }
    return map;
  });

  readonly layerNameById = computed<Map<string, string>>(() => {
    const map = new Map<string, string>();
    for (const lg of this.layerGraphs()) {
      const id = lg.layerId || '';
      if (id) {
        map.set(id, lg.layerName || id);
      }
    }
    return map;
  });

  readonly unifiedHealth = computed<{ score: number; grade: string; cycles: number } | null>(() => {
    const a = this.multiGraph()?.unified?.analytics;
    if (!a) return null;
    return {
      score: a.healthScore,
      grade: a.healthGrade || '—',
      cycles: a.cycleCount ?? 0,
    };
  });

  readonly filteredUnifiedGraph = computed<CodeGraphSummary | null>(() => {
    return filterUnifiedGraph(
      this.multiGraph(),
      this.visibleLayers(),
      this.edgeFilter(),
      this.crossProjectEdgesOnly(),
      this.impactSeedIds(),
      this.impactAffectedIds(),
    );
  });

  readonly impactTargetSuggestions = computed<ImpactSuggestion[]>(() => {
    return buildImpactTargetSuggestions(this.multiGraph());
  });

  readonly quickImpactPills = computed<ImpactSuggestion[]>(() => {
    return this.impactTargetSuggestions().slice(0, 6);
  });

  readonly impactProjectGroups = computed<ImpactProjectGroup[]>(() => {
    return buildImpactProjectGroups(this.impactReport(), this.layerNameById());
  });

  readonly crossProjectRippleCount = computed<number>(() => {
    return this.impactProjectGroups().filter((g) => !g.isSeedProject).length;
  });

  constructor() {
    effect(() => {
      const list = this.workspaces();
      const activeId = this.activeWorkspaceId() || this.state.selectedWorkspaceIdResolved();

      untracked(() => {
        if (list.length === 0) return;

        // Prune removed workspace IDs from selection
        const validIds = new Set(list.map((w) => w.id));
        const curr = this.selectedWorkspaceIds().filter((id) => validIds.has(id));

        if (!this.initialized) {
          this.initialized = true;
          const initialIds =
            list.length > 1
              ? list.map((w) => w.id)
              : activeId && validIds.has(activeId)
                ? [activeId]
                : [list[0].id];
          this.selectedWorkspaceIds.set(initialIds);
          void this.analyzeSelectedWorkspaces(initialIds);
          return;
        }

        if (curr.length !== this.selectedWorkspaceIds().length) {
          this.selectedWorkspaceIds.set(curr);
        }
      });
    });
  }

  isWorkspaceSelected(id: string): boolean {
    return this.selectedWorkspaceIds().includes(id);
  }

  toggleWorkspace(id: string): void {
    this.selectedWorkspaceIds.update((prev) =>
      prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id],
    );
  }

  connectAllWorkspaces(): void {
    const allIds = this.workspaces().map((w) => w.id);
    if (allIds.length === 0) return;
    this.selectedWorkspaceIds.set(allIds);
    this.mode.set('multi');
    void this.analyzeSelectedWorkspaces(allIds);
  }

  async loadActiveSolutionLayers(): Promise<void> {
    const ws = this.activeWorkspace();
    if (!ws) return;
    this.selectedWorkspaceIds.set([ws.id]);
    this.mode.set('solution-layers');

    const seq = ++this.graphSeq;
    this.loadingGraph.set(true);
    this.graphError.set('');
    this.resetAnalysisSubState();
    try {
      const res = await this.intelApi.getFederatedGraph(ws.id);
      if (seq !== this.graphSeq) return;
      this.multiGraph.set(res);
      this.toast.success(
        `Solution-Layer geladen: ${this.formatInt(res.layerCount)} Layer · ${this.formatInt((res.crossLayerLinks ?? []).length)} Cross-Links`,
      );
    } catch (err: unknown) {
      if (seq !== this.graphSeq) return;
      const msg = extractError(err, 'Solution-Layer konnten nicht geladen werden.');
      this.graphError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.graphSeq) {
        this.loadingGraph.set(false);
      }
    }
  }

  async analyzeSelectedWorkspaces(idsOverride?: string[]): Promise<void> {
    const ids = idsOverride ?? this.selectedWorkspaceIds();
    if (ids.length === 0) {
      this.toast.warning('Bitte wähle mindestens einen Workspace aus.');
      return;
    }

    this.mode.set('multi');
    const seq = ++this.graphSeq;
    this.loadingGraph.set(true);
    this.graphError.set('');
    this.resetAnalysisSubState();
    try {
      const res = await this.intelApi.buildMultiProjectGraph(ids);
      if (seq !== this.graphSeq) return;
      this.multiGraph.set(res);
      this.toast.success(
        `Multi-Projekt-Graph analysiert: ${this.formatInt(res.layerCount)} Projekte/Layer · ${this.formatInt(res.totalNodes)} Knoten · ${this.formatInt((res.crossLayerLinks ?? []).length)} Cross-Links`,
      );
    } catch (err: unknown) {
      if (seq !== this.graphSeq) return;
      const msg = extractError(err, 'Multi-Projekt-Graph konnte nicht analysiert werden.');
      this.graphError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.graphSeq) {
        this.loadingGraph.set(false);
      }
    }
  }

  // --- Matrix Helpers ---

  matrixCell(fromLayer: string, toLayer: string): ProjectDependencyLink | null {
    return this.matrixLookup().get(this.pairKey(fromLayer, toLayer)) ?? null;
  }

  toggleMatrixPair(key: string): void {
    this.expandedPairs.update((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  }

  linksForPair(fromLayer: string, toLayer: string): MultiProjectCrossLink[] {
    return (this.multiGraph()?.crossLayerLinks ?? []).filter(
      (l) => l.fromLayer === fromLayer && l.toLayer === toLayer,
    );
  }

  // --- Canvas Filter & Selection ---

  isCanvasLayerActive(layerId: string): boolean {
    const set = this.visibleLayers();
    return set.size > 0 && set.has(layerId);
  }

  toggleCanvasLayer(layerId: string): void {
    if (!layerId) return;
    this.visibleLayers.update((prev) => {
      const next = new Set(prev);
      if (next.has(layerId)) next.delete(layerId);
      else next.add(layerId);
      return next;
    });
  }

  resetCanvasLayerFilter(): void {
    this.visibleLayers.set(new Set());
  }

  onCanvasNodeSelected(node: GraphNode): void {
    this.selectedCanvasNode.set(node);
    this.impactTargetInput = node.id;
  }

  onApiMapNodeSelected(nodeId: string): void {
    if (!nodeId) return;
    this.impactTargetInput = nodeId;
    this.inspectNode.emit(nodeId);
  }

  // --- Cross-Project Blast Radius Simulator ---

  onImpactDepthChange(val: number | string): void {
    const n = Number(val);
    if (Number.isFinite(n) && n >= 1 && n <= 6) {
      this.impactMaxDepth.set(n);
    }
  }

  setImpactTargetAndSimulate(target: string): void {
    this.impactTargetInput = target;
    void this.runImpactSimulation();
  }

  async runImpactSimulation(): Promise<void> {
    const target = this.impactTargetInput.trim();
    if (!target) {
      this.impactError.set('Bitte gib eine Datei, ein Symbol oder eine HTTP-Route als Ziel ein.');
      return;
    }

    const seq = ++this.impactSeq;
    this.simulatingImpact.set(true);
    this.impactError.set('');
    try {
      const ws = this.activeWorkspace();
      const payload =
        this.mode() === 'solution-layers' && ws
          ? {
              workspaceId: ws.id,
              target,
              maxDepth: this.impactMaxDepth(),
            }
          : {
              workspaceIds:
                this.selectedWorkspaceIds().length > 0 ? this.selectedWorkspaceIds() : undefined,
              target,
              maxDepth: this.impactMaxDepth(),
            };

      const rep = await this.intelApi.simulateMultiProjectImpact(payload);
      if (seq !== this.impactSeq) return;
      this.impactReport.set(rep);
      this.highlightImpactOnCanvas(rep);
      this.toast.success(
        `Blast-Radius berechnet: ${this.formatInt((rep.affectedNodes ?? []).length)} Knoten betroffen · Risiko ${this.riskLabel(rep.riskLevel)}`,
      );
    } catch (err: unknown) {
      if (seq !== this.impactSeq) return;
      const msg = extractError(err, 'Cross-Projekt Blast-Radius konnte nicht berechnet werden.');
      this.impactError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.impactSeq) {
        this.simulatingImpact.set(false);
      }
    }
  }

  highlightImpactOnCanvas(rep: GraphImpactReport): void {
    const seeds = (rep.resolvedSeeds ?? []).map((n) => n.id).filter(Boolean);
    const affected = (rep.affectedNodes ?? []).map((item) => item.node.id).filter(Boolean);
    this.impactSeedIds.set(seeds);
    this.impactAffectedIds.set(affected);
  }

  clearImpactHighlights(): void {
    this.impactSeedIds.set([]);
    this.impactAffectedIds.set([]);
  }

  async copyText(text: string, label: string): Promise<void> {
    const ok = await copyToClipboard(text);
    if (ok) {
      this.toast.success(`${label} in die Zwischenablage kopiert`);
    } else {
      this.toast.error(`${label} konnte nicht kopiert werden.`);
    }
  }

  // --- Summary Labels ---

  crossLinkBreakdownLabel(): string {
    const matrix = this.projectMatrix();
    let api = 0;
    let imp = 0;
    let contract = 0;
    for (const m of matrix) {
      api += m.apiLinkCount ?? 0;
      imp += m.importLinkCount ?? 0;
      contract += m.contractCount ?? 0;
    }
    return `${this.formatInt(api)} API · ${this.formatInt(imp)} Imports · ${this.formatInt(contract)} Contracts`;
  }

  unifiedCycleLabel(): string {
    const h = this.unifiedHealth();
    if (!h) return 'Architektur-Analyse';
    return h.cycles === 0
      ? 'Keine Zyklen erkannt'
      : `${this.formatInt(h.cycles)} Zyklus/Zyklen erkannt`;
  }

  apiSummarySubLabel(): string {
    const s = this.multiGraph()?.apiConnections?.summary;
    if (!s) return 'Keine API-Routen';
    return `Note ${s.healthGrade || '—'} · ${this.formatInt(s.crossRepoConnections)} Cross-Repo`;
  }

  private resetAnalysisSubState(): void {
    this.expandedPairs.set(new Set());
    this.visibleLayers.set(new Set());
    this.selectedCanvasNode.set(null);
    this.impactReport.set(null);
    this.impactError.set('');
    this.clearImpactHighlights();
  }
}
