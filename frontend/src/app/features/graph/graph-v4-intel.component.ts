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
import { ZBadge, ZButton, ZIcon, ZSegment, ZToast } from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import type {
  ExtendedContractDriftReport,
  ExtendedContractLink,
} from '../../core/graph-intel-api.service';
import type {
  BackgroundAlert,
  BackgroundIntelReport,
  CallChainPath,
  CallChainReport,
  CodeGraphSummary,
  ContractDriftReport,
  GQLPreset,
  GQLResult,
  GraphNode,
  TaskExecutionPlan,
} from '../../core/models';
import {
  copyToClipboard,
  downloadTextFile,
  extractError,
  formatInt,
  gradeBadgeStatus,
  healthBadgeStatus,
  parseCsvList,
  riskLabel,
} from './graph-ui.util';
import { GraphV4BgIntelPanelComponent } from './graph-v4-bg-intel-panel.component';
import { GraphV4CallChainPanelComponent } from './graph-v4-call-chain-panel.component';
import { GraphV4ContractsPanelComponent } from './graph-v4-contracts-panel.component';
import { GraphV4GqlPanelComponent } from './graph-v4-gql-panel.component';
import {
  DEFAULT_GQL_QUERY,
  type GraphHighlightPayload,
  INTEL_VIEW_OPTIONS,
  type IntelSubView,
  methodMismatchCount,
} from './graph-v4-intel.util';
import { GraphV4PlannerPanelComponent } from './graph-v4-planner-panel.component';

@Component({
  selector: 'app-graph-v4-intel',
  imports: [
    ZButton,
    ZBadge,
    ZSegment,
    ZIcon,
    GraphV4GqlPanelComponent,
    GraphV4ContractsPanelComponent,
    GraphV4PlannerPanelComponent,
    GraphV4BgIntelPanelComponent,
    GraphV4CallChainPanelComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-v4-intel.component.html',
  styleUrl: './graph-v4-intel.component.css',
})
export class GraphV4IntelComponent {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  // --- Component Contract ---
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly graph = input<CodeGraphSummary | null>(null);

  readonly highlightNodes = output<GraphHighlightPayload>();
  readonly inspectNode = output<string>();

  // --- Navigation ---
  readonly intelViewOptions = INTEL_VIEW_OPTIONS;
  readonly activeView = signal<IntelSubView>('gql');

  // --- Shared Template Helpers ---
  readonly formatInt = formatInt;
  readonly gradeBadgeStatus = gradeBadgeStatus;
  readonly healthBadgeStatus = healthBadgeStatus;
  readonly methodMismatchCount = methodMismatchCount;

  // --- View 1: GQL Query ---
  readonly gqlQuery = signal(DEFAULT_GQL_QUERY);
  readonly loadingGql = signal(false);
  readonly gqlError = signal('');
  readonly gqlPresets = signal<GQLPreset[]>([]);
  readonly gqlResult = signal<GQLResult | null>(null);

  // --- View 2: API Contract Drift ---
  readonly loadingContracts = signal(false);
  readonly contractError = signal('');
  readonly contractReport = signal<ExtendedContractDriftReport | null>(null);
  readonly contractSearch = signal('');
  readonly unusedRoutesOpen = signal(false);

  // --- View 3: AI Task Planner ---
  readonly planTask = signal('');
  readonly planFocusFiles = signal('');
  readonly planMaxSteps = signal(12);
  readonly planningTask = signal(false);
  readonly planError = signal('');
  readonly taskPlan = signal<TaskExecutionPlan | null>(null);

  // --- View 4: Background Intel & Multi-Path Call-Chains ---
  readonly loadingIntel = signal(false);
  readonly intelError = signal('');
  readonly bgIntelReport = signal<BackgroundIntelReport | null>(null);

  readonly callChainFrom = signal('');
  readonly callChainTo = signal('');
  readonly callChainMaxPaths = signal(3);
  readonly tracingCallChain = signal(false);
  readonly callChainError = signal('');
  readonly callChainReport = signal<CallChainReport | null>(null);

  // --- Request Sequence Guards ---
  private gqlSeq = 0;
  private contractsSeq = 0;
  private planSeq = 0;
  private intelSeq = 0;
  private callChainSeq = 0;
  private lastContextKey = '';
  private lastGraphStamp = '';

  // --- Derived State ---
  readonly isActiveViewLoading = computed(() => {
    switch (this.activeView()) {
      case 'gql':
        return this.loadingGql();
      case 'contracts':
        return this.loadingContracts();
      case 'planner':
        return this.planningTask();
      case 'intel':
        return this.loadingIntel() || this.tracingCallChain();
    }
  });

  readonly quickNodeSuggestions = computed<GraphNode[]>(() => {
    const g = this.graph();
    if (!g) return [];
    const hubs = g.godNodes ?? [];
    if (hubs.length > 0) return hubs.slice(0, 6);
    return (g.nodes ?? []).slice(0, 6);
  });

  readonly filteredMatchedContracts = computed<ExtendedContractLink[]>(() => {
    const list = this.contractReport()?.matchedContracts ?? [];
    const q = this.contractSearch().trim().toLowerCase();
    if (!q) return list;
    return list.filter((item) => {
      const hay = [
        item.frontendFile ?? '',
        item.method ?? '',
        item.route ?? '',
        item.backendRoute ?? '',
        item.backendFile ?? '',
        item.handler ?? '',
        item.detail ?? '',
      ]
        .join(' ')
        .toLowerCase();
      return hay.includes(q);
    });
  });

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const layer = this.layerId();
      const view = this.activeView();
      const graphStamp = this.graph()?.generatedAt ?? '';

      untracked(() => {
        if (!wsId) return;
        const ctxKey = `${wsId}::${layer}`;
        const contextChanged = ctxKey !== this.lastContextKey;
        const graphRebuilt = Boolean(
          graphStamp && this.lastGraphStamp && graphStamp !== this.lastGraphStamp,
        );

        if (contextChanged) {
          this.lastContextKey = ctxKey;
          this.lastGraphStamp = graphStamp;
          this.gqlResult.set(null);
          this.gqlPresets.set([]);
          this.contractReport.set(null);
          this.taskPlan.set(null);
          this.bgIntelReport.set(null);
          this.callChainReport.set(null);
          this.gqlError.set('');
          this.contractError.set('');
          this.planError.set('');
          this.intelError.set('');
          this.callChainError.set('');
          void this.ensureViewLoaded(view, wsId, layer, true);
          return;
        }

        if (graphRebuilt) {
          this.lastGraphStamp = graphStamp;
          this.gqlResult.set(null);
          this.contractReport.set(null);
          this.bgIntelReport.set(null);
          void this.ensureViewLoaded(view, wsId, layer, true);
          return;
        }

        if (graphStamp && !this.lastGraphStamp) {
          this.lastGraphStamp = graphStamp;
        }

        void this.ensureViewLoaded(view, wsId, layer, false);
      });
    });
  }

  onViewChange(value: string): void {
    if (value === 'gql' || value === 'contracts' || value === 'planner' || value === 'intel') {
      this.activeView.set(value);
    }
  }

  refreshActiveView(): void {
    const wsId = this.workspaceId();
    if (!wsId) return;
    void this.ensureViewLoaded(this.activeView(), wsId, this.layerId(), true);
  }

  private async ensureViewLoaded(
    view: IntelSubView,
    wsId: string,
    layer: string,
    force: boolean,
  ): Promise<void> {
    if (view === 'gql' && (force || (!this.gqlResult() && !this.loadingGql()))) {
      await this.runGQL(this.gqlQuery().trim() || DEFAULT_GQL_QUERY, wsId, layer, true);
    } else if (
      view === 'contracts' &&
      (force || (!this.contractReport() && !this.loadingContracts()))
    ) {
      await this.loadContractDrift(wsId, layer);
    } else if (view === 'intel' && (force || (!this.bgIntelReport() && !this.loadingIntel()))) {
      await this.loadBackgroundIntel(wsId, layer, false);
    }
  }

  // --- View 1: GQL Query ---

  async runGQL(
    queryOverride?: string,
    wsId = this.workspaceId(),
    layer = this.layerId(),
    silent = false,
  ): Promise<void> {
    if (!wsId) return;
    const query = (queryOverride ?? this.gqlQuery()).trim() || DEFAULT_GQL_QUERY;
    this.gqlQuery.set(query);

    const seq = ++this.gqlSeq;
    this.loadingGql.set(true);
    this.gqlError.set('');
    try {
      const resp = await this.api.runGraphGQL(wsId, {
        query,
        layer: layer || undefined,
      });
      if (seq !== this.gqlSeq) return;
      this.gqlResult.set(resp.result);
      if ((resp.presets ?? []).length > 0) {
        this.gqlPresets.set(resp.presets);
      }
      if (!silent && !resp.result.error) {
        this.toast.success(
          `GQL: ${formatInt(resp.result.totalMatch)} Treffer in ${formatInt(resp.result.durationUs)} µs`,
        );
      }
    } catch (err: unknown) {
      if (seq !== this.gqlSeq) return;
      const msg = extractError(err, 'GQL-Abfrage konnte nicht ausgeführt werden.');
      this.gqlError.set(msg);
      if (!silent) {
        this.toast.error(msg);
      }
    } finally {
      if (seq === this.gqlSeq) {
        this.loadingGql.set(false);
      }
    }
  }

  applyGqlPreset(preset: GQLPreset): void {
    this.gqlQuery.set(preset.query);
    void this.runGQL(preset.query);
  }

  resetGqlQuery(): void {
    this.gqlQuery.set(DEFAULT_GQL_QUERY);
    void this.runGQL(DEFAULT_GQL_QUERY);
  }

  highlightGqlMatches(res: GQLResult): void {
    const seeds = (res.nodes ?? []).map((n) => n.id).filter(Boolean);
    if (seeds.length === 0) return;
    this.highlightNodes.emit({ seeds, affected: [] });
    this.toast.success(`${formatInt(seeds.length)} GQL-Treffer im Graph hervorgehoben`);
  }

  // --- View 2: API Contract Drift ---

  async loadContractDrift(wsId = this.workspaceId(), layer = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.contractsSeq;
    this.loadingContracts.set(true);
    this.contractError.set('');
    try {
      const rep = (await this.api.getGraphContractDrift(wsId, layer)) as ExtendedContractDriftReport;
      if (seq !== this.contractsSeq) return;
      this.contractReport.set(rep);
    } catch (err: unknown) {
      if (seq !== this.contractsSeq) return;
      this.contractError.set(
        extractError(err, 'API-Contract-Drift konnte nicht geladen werden.'),
      );
    } finally {
      if (seq === this.contractsSeq) {
        this.loadingContracts.set(false);
      }
    }
  }

  highlightMethodMismatchNodes(rep: ExtendedContractDriftReport): void {
    const seeds = new Set<string>();
    const affected = new Set<string>();
    for (const item of rep.methodMismatches ?? []) {
      if (item.frontendFile) seeds.add(item.frontendFile);
      if (item.backendFile) affected.add(item.backendFile);
      else if (item.route) affected.add(item.route);
    }
    const seedList = Array.from(seeds);
    const affectedList = Array.from(affected).filter((id) => !seeds.has(id));
    if (seedList.length === 0 && affectedList.length === 0) return;
    this.highlightNodes.emit({ seeds: seedList, affected: affectedList });
    this.toast.success(
      `${formatInt(seedList.length + affectedList.length)} Knoten mit HTTP-Methoden-Konflikt im Graph markiert`,
    );
  }

  highlightBrokenContractNodes(rep: ContractDriftReport): void {
    const seeds = Array.from(
      new Set(
        (rep.brokenCalls ?? [])
          .map((item) => item.frontendFile || item.route)
          .filter((v): v is string => Boolean(v)),
      ),
    );
    if (seeds.length === 0) return;
    this.highlightNodes.emit({ seeds, affected: [] });
    this.toast.success(`${formatInt(seeds.length)} betroffene Contract-Knoten im Graph markiert`);
  }

  // --- View 3: AI Task Planner ---

  onPlanMaxStepsChange(value: number | string): void {
    const n = Number(value);
    if (Number.isFinite(n) && n > 0) {
      this.planMaxSteps.set(n);
    }
  }

  appendPlanFocusFile(nodeId: string): void {
    const current = parseCsvList(this.planFocusFiles());
    if (current.includes(nodeId)) return;
    current.push(nodeId);
    this.planFocusFiles.set(current.join(', '));
  }

  async runTaskPlanner(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const task = this.planTask().trim();
    const focusFiles = parseCsvList(this.planFocusFiles());
    if (!task && focusFiles.length === 0) {
      this.planError.set(
        'Bitte gib eine Ticket-/Aufgabenbeschreibung oder mindestens eine Fokus-Datei an.',
      );
      return;
    }

    const seq = ++this.planSeq;
    this.planningTask.set(true);
    this.planError.set('');
    try {
      const plan = await this.api.planTaskFromGraph(wsId, {
        task: task || `Änderungen rund um ${focusFiles.join(', ')}`,
        focusFiles: focusFiles.length > 0 ? focusFiles : undefined,
        maxSteps: this.planMaxSteps(),
        layer: this.layerId() || undefined,
      });
      if (seq !== this.planSeq) return;
      this.taskPlan.set(plan);
      this.toast.success(
        `Umsetzungsplan berechnet: ${(plan.steps ?? []).length} Schritte · Risiko ${riskLabel(plan.riskLevel)}`,
      );
    } catch (err: unknown) {
      if (seq !== this.planSeq) return;
      const msg = extractError(err, 'Umsetzungsplan konnte nicht berechnet werden.');
      this.planError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.planSeq) {
        this.planningTask.set(false);
      }
    }
  }

  highlightPlanNodes(plan: TaskExecutionPlan): void {
    const seeds = Array.from(
      new Set((plan.steps ?? []).map((s) => s.nodeId || s.file).filter(Boolean)),
    );
    const affected = Array.from(
      new Set(
        [
          ...(plan.affectedRoutes ?? []),
          ...(plan.affectedTests ?? []),
          ...(plan.coChangeChecklist ?? []),
        ].filter((id) => Boolean(id) && !seeds.includes(id)),
      ),
    );
    if (seeds.length === 0 && affected.length === 0) return;
    this.highlightNodes.emit({ seeds, affected });
    this.toast.success(
      `Plan im Graph markiert: ${formatInt(seeds.length)} Schritte · ${formatInt(affected.length)} Folge-Knoten`,
    );
  }

  // --- View 4A: Background Intelligence ---

  async loadBackgroundIntel(
    wsId = this.workspaceId(),
    layer = this.layerId(),
    refresh = false,
  ): Promise<void> {
    if (!wsId) return;
    const seq = ++this.intelSeq;
    this.loadingIntel.set(true);
    this.intelError.set('');
    try {
      const rep = await this.api.getGraphBackgroundIntel(wsId, layer, refresh);
      if (seq !== this.intelSeq) return;
      this.bgIntelReport.set(rep);
      if (refresh) {
        this.toast.success(
          `Deep-Sweep abgeschlossen (${formatInt(rep.sweepDurationMs)} ms): Note ${rep.healthGrade || '—'}`,
        );
      }
    } catch (err: unknown) {
      if (seq !== this.intelSeq) return;
      const msg = extractError(err, 'Hintergrund-Intelligenz konnte nicht geladen werden.');
      this.intelError.set(msg);
      if (refresh) {
        this.toast.error(msg);
      }
    } finally {
      if (seq === this.intelSeq) {
        this.loadingIntel.set(false);
      }
    }
  }

  triggerDeepSweep(): void {
    void this.loadBackgroundIntel(this.workspaceId(), this.layerId(), true);
  }

  highlightAlertNodes(alert: BackgroundAlert): void {
    const seeds = (alert.nodes ?? []).filter(Boolean);
    if (seeds.length === 0) return;
    this.highlightNodes.emit({ seeds, affected: [] });
    this.toast.success(`Alert-Knoten (${formatInt(seeds.length)}) im Graph hervorgehoben`);
  }

  highlightUntestedHotspots(rep: BackgroundIntelReport): void {
    const seeds = (rep.untestedHotspots ?? []).map((n) => n.id).filter(Boolean);
    if (seeds.length === 0) return;
    this.highlightNodes.emit({ seeds, affected: [] });
    this.toast.success(`${formatInt(seeds.length)} ungetestete Hotspots im Graph markiert`);
  }

  // --- View 4B: Multi-Path Call-Chain Tracer ---

  onCallChainMaxPathsChange(value: number | string): void {
    const n = Number(value);
    if (Number.isFinite(n) && n >= 1 && n <= 5) {
      this.callChainMaxPaths.set(n);
    }
  }

  pickCallChainEndpoint(nodeId: string): void {
    if (!this.callChainFrom().trim()) {
      this.callChainFrom.set(nodeId);
    } else if (!this.callChainTo().trim() || this.callChainFrom().trim() !== nodeId) {
      this.callChainTo.set(nodeId);
    }
  }

  swapCallChainEndpoints(): void {
    const prevFrom = this.callChainFrom();
    this.callChainFrom.set(this.callChainTo());
    this.callChainTo.set(prevFrom);
  }

  async runCallChainTrace(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const from = this.callChainFrom().trim();
    const to = this.callChainTo().trim();
    if (!from || !to) {
      this.callChainError.set(
        'Bitte gib sowohl einen Start-Knoten (from) als auch einen Ziel-Knoten (to) an.',
      );
      return;
    }

    const seq = ++this.callChainSeq;
    this.tracingCallChain.set(true);
    this.callChainError.set('');
    try {
      const rep = await this.api.traceGraphCallChain(wsId, {
        from,
        to,
        maxPaths: this.callChainMaxPaths(),
        layer: this.layerId() || undefined,
      });
      if (seq !== this.callChainSeq) return;
      this.callChainReport.set(rep);
      if (rep.found) {
        this.toast.success(`${formatInt(rep.pathCount)} Call-Chain-Pfade gefunden`);
      }
    } catch (err: unknown) {
      if (seq !== this.callChainSeq) return;
      const msg = extractError(err, 'Call-Chain konnte nicht berechnet werden.');
      this.callChainError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.callChainSeq) {
        this.tracingCallChain.set(false);
      }
    }
  }

  highlightSingleCallChain(path: CallChainPath): void {
    const ids = (path.nodes ?? []).map((n) => n.id).filter(Boolean);
    if (ids.length === 0) return;
    const seeds = ids.length >= 2 ? [ids[0], ids[ids.length - 1]] : [ids[0]];
    const affected = ids.filter((id) => !seeds.includes(id));
    this.highlightNodes.emit({ seeds, affected });
    this.toast.success(`Call-Chain (${formatInt(ids.length)} Knoten) im Graph markiert`);
  }

  highlightAllCallChains(report: CallChainReport): void {
    const seeds: string[] = [];
    if (report.fromNode?.id) seeds.push(report.fromNode.id);
    if (report.toNode?.id && !seeds.includes(report.toNode.id)) seeds.push(report.toNode.id);

    const affectedSet = new Set<string>();
    for (const p of report.paths ?? []) {
      for (const n of p.nodes ?? []) {
        if (n.id && !seeds.includes(n.id)) {
          affectedSet.add(n.id);
        }
      }
    }
    const affected = Array.from(affectedSet);
    if (seeds.length === 0 && affected.length === 0) return;
    this.highlightNodes.emit({ seeds, affected });
    this.toast.success(`Alle ${formatInt(report.pathCount)} Pfade im Graph hervorgehoben`);
  }

  // --- Shared Actions ---

  onInspectNode(nodeId: string): void {
    if (!nodeId) return;
    this.inspectNode.emit(nodeId);
  }

  clearHighlights(): void {
    this.highlightNodes.emit({ seeds: [], affected: [] });
  }

  async copyText(text: string, label: string): Promise<void> {
    if (!text) return;
    const ok = await copyToClipboard(text);
    if (ok) {
      this.toast.success(`${label} in die Zwischenablage kopiert`);
    } else {
      this.toast.error(`${label} konnte nicht kopiert werden.`);
    }
  }

  downloadText(content: string, filename: string, mimeType: string): void {
    if (downloadTextFile(content, filename, mimeType)) {
      this.toast.success(`Datei ${filename} heruntergeladen`);
    }
  }
}
