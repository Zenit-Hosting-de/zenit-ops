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
  ArchGuardReport,
  ArchRule,
  ArchViolation,
  CodeGraphSummary,
  GraphCommunity,
  GraphCommunityReport,
  GraphExportResult,
  GraphHistoryPoint,
  GraphHistoryReport,
  GraphNode,
  GraphSubgraphResult,
  MisplacedFile,
} from '../../core/models';
import {
  copyToClipboard,
  downloadTextFile,
  extractError,
  formatDecimal3,
  parseCsvList,
} from './graph-ui.util';
import { GraphV3CommunitiesPanelComponent } from './graph-v3-communities-panel.component';
import { GraphV3ExportPanelComponent } from './graph-v3-export-panel.component';
import { GraphV3GuardPanelComponent } from './graph-v3-guard-panel.component';
import { GraphV3HistoryPanelComponent } from './graph-v3-history-panel.component';
import {
  buildArchRuleId,
  defaultThresholdForRuleKind,
  exportExtension,
  exportMimeType,
  isExportClusterBy,
  isExportFormat,
  isRuleKindOption,
  isRuleSeverityOption,
  isStudioSubView,
  isSubgraphDirection,
  modularityBadgeStatus,
  STUDIO_VIEW_OPTIONS,
  type ExportClusterBy,
  type ExportFormat,
  type GraphHighlightPayload,
  type RuleKindOption,
  type RuleSeverityOption,
  type StudioSubView,
  type SubgraphDirection,
} from './graph-v3-studio.util';

@Component({
  selector: 'app-graph-v3-studio',
  standalone: true,
  imports: [
    ZBadge,
    ZButton,
    ZIcon,
    ZSegment,
    GraphV3GuardPanelComponent,
    GraphV3CommunitiesPanelComponent,
    GraphV3HistoryPanelComponent,
    GraphV3ExportPanelComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-v3-studio.component.html',
  styleUrl: './graph-v3-studio.component.css',
})
export class GraphV3StudioComponent {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  // --- Component Contract ---
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly graph = input<CodeGraphSummary | null>(null);

  readonly highlightNodes = output<GraphHighlightPayload>();
  readonly inspectNode = output<string>();

  // --- Navigation ---
  readonly studioViewOptions = STUDIO_VIEW_OPTIONS;
  readonly activeView = signal<StudioSubView>('guard');

  // --- View 1: Architecture Guardrails ---
  readonly loadingGuard = signal(false);
  readonly savingRules = signal(false);
  readonly guardError = signal('');
  readonly guardReport = signal<ArchGuardReport | null>(null);
  readonly editableRules = signal<ArchRule[]>([]);
  readonly rulesDirty = signal(false);

  readonly newRuleName = signal('');
  readonly newRuleKind = signal<RuleKindOption>('forbid_edge');
  readonly newRuleSeverity = signal<RuleSeverityOption>('warning');
  readonly newRuleFromPattern = signal('');
  readonly newRuleToPattern = signal('');
  readonly newRuleThreshold = signal<number | null>(0);

  // --- View 2: Communities & Misplaced Files ---
  readonly loadingCommunities = signal(false);
  readonly communityError = signal('');
  readonly communityReport = signal<GraphCommunityReport | null>(null);

  // --- View 3: History & Drift ---
  readonly loadingHistory = signal(false);
  readonly historyError = signal('');
  readonly historyReport = signal<GraphHistoryReport | null>(null);
  readonly selectedCheckpointTs = signal('');

  // --- View 4: Subgraph & Diagram Export ---
  readonly subgraphSeedsInput = signal('');
  readonly subgraphDirection = signal<SubgraphDirection>('both');
  readonly subgraphHops = signal(2);
  readonly extractingSubgraph = signal(false);
  readonly subgraphError = signal('');
  readonly subgraphResult = signal<GraphSubgraphResult | null>(null);

  readonly exportFormat = signal<ExportFormat>('mermaid');
  readonly exportFocusInput = signal('');
  readonly exportSubsystem = signal('');
  readonly exportClusterBy = signal<ExportClusterBy>('subsystem');
  readonly exportMaxNodes = signal(50);
  readonly exportingDiagram = signal(false);
  readonly exportError = signal('');
  readonly exportResult = signal<GraphExportResult | null>(null);

  // --- Shared Helpers ---
  readonly formatDecimal3 = formatDecimal3;
  readonly modularityBadgeStatus = modularityBadgeStatus;

  // --- Request Sequence Guards ---
  private guardSeq = 0;
  private communitiesSeq = 0;
  private historySeq = 0;
  private lastContextKey = '';
  private lastGraphStamp = '';

  // --- Derived State ---
  readonly isActiveViewLoading = computed(() => {
    switch (this.activeView()) {
      case 'guard':
        return this.loadingGuard() || this.savingRules();
      case 'communities':
        return this.loadingCommunities();
      case 'history':
        return this.loadingHistory();
      case 'export':
        return this.extractingSubgraph() || this.exportingDiagram();
    }
  });

  readonly quickSeedSuggestions = computed<GraphNode[]>(() => {
    const g = this.graph();
    if (!g) return [];
    const hubs = g.godNodes ?? [];
    if (hubs.length > 0) return hubs.slice(0, 6);
    return (g.nodes ?? []).slice(0, 6);
  });

  readonly availableSubsystems = computed<string[]>(() => {
    const subs = this.graph()?.subsystems ?? [];
    return subs.map((s) => s.name).filter(Boolean);
  });

  readonly historyChronological = computed<GraphHistoryPoint[]>(() => {
    const pts = [...(this.historyReport()?.points ?? [])];
    pts.sort((a, b) => new Date(a.timestamp).getTime() - new Date(b.timestamp).getTime());
    return pts;
  });

  readonly historyNewestFirst = computed<GraphHistoryPoint[]>(() => {
    return [...this.historyChronological()].reverse();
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
          this.guardReport.set(null);
          this.editableRules.set([]);
          this.rulesDirty.set(false);
          this.communityReport.set(null);
          this.historyReport.set(null);
          this.subgraphResult.set(null);
          this.exportResult.set(null);
          this.guardError.set('');
          this.communityError.set('');
          this.historyError.set('');
          this.subgraphError.set('');
          this.exportError.set('');
          void this.ensureViewLoaded(view, wsId, layer, true);
          return;
        }

        if (graphRebuilt) {
          this.lastGraphStamp = graphStamp;
          this.guardReport.set(null);
          this.communityReport.set(null);
          this.historyReport.set(null);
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
    if (isStudioSubView(value)) {
      this.activeView.set(value);
    }
  }

  refreshActiveView(): void {
    const wsId = this.workspaceId();
    if (!wsId) return;
    void this.ensureViewLoaded(this.activeView(), wsId, this.layerId(), true);
  }

  private async ensureViewLoaded(
    view: StudioSubView,
    wsId: string,
    layer: string,
    force: boolean,
  ): Promise<void> {
    if (view === 'guard' && (force || (!this.guardReport() && !this.loadingGuard()))) {
      await this.loadArchGuard(wsId, layer);
    } else if (
      view === 'communities' &&
      (force || (!this.communityReport() && !this.loadingCommunities()))
    ) {
      await this.loadCommunities(wsId, layer);
    } else if (view === 'history' && (force || (!this.historyReport() && !this.loadingHistory()))) {
      await this.loadHistory(wsId, layer);
    }
  }

  // --- View 1: Architecture Guardrails ---

  async loadArchGuard(wsId = this.workspaceId(), layer = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.guardSeq;
    this.loadingGuard.set(true);
    this.guardError.set('');
    try {
      const rep = await this.api.getGraphArchGuard(wsId, layer);
      if (seq !== this.guardSeq) return;
      this.guardReport.set(rep);
      this.editableRules.set((rep.rules ?? []).map((r) => ({ ...r })));
      this.rulesDirty.set(false);
    } catch (err: unknown) {
      if (seq !== this.guardSeq) return;
      this.guardError.set(
        extractError(err, 'Architektur-Guardrails konnten nicht geladen werden.'),
      );
    } finally {
      if (seq === this.guardSeq) {
        this.loadingGuard.set(false);
      }
    }
  }

  onNewRuleKindChange(value: string): void {
    if (!isRuleKindOption(value)) return;
    this.newRuleKind.set(value);
    const defaultThreshold = defaultThresholdForRuleKind(value);
    if (defaultThreshold !== undefined) {
      this.newRuleThreshold.set(defaultThreshold);
    }
  }

  onNewRuleSeverityChange(value: string): void {
    if (isRuleSeverityOption(value)) {
      this.newRuleSeverity.set(value);
    }
  }

  addRule(): void {
    const name = this.newRuleName().trim();
    const kind = this.newRuleKind();
    const fromPattern = this.newRuleFromPattern().trim();
    const toPattern = this.newRuleToPattern().trim();

    if (!name) {
      this.toast.warning('Bitte einen Regelnamen eingeben.');
      return;
    }
    if (kind === 'forbid_edge' && (!fromPattern || !toPattern)) {
      this.toast.warning(
        'Für „forbid_edge“ werden sowohl Quell-Muster (fromPattern) als auch Ziel-Muster (toPattern) benötigt.',
      );
      return;
    }

    const rule: ArchRule = {
      id: buildArchRuleId(name),
      name,
      kind,
      severity: this.newRuleSeverity(),
      fromPattern: fromPattern || undefined,
      toPattern: kind === 'forbid_edge' ? toPattern || undefined : undefined,
      threshold: kind === 'forbid_edge' ? undefined : Number(this.newRuleThreshold() ?? 0),
      enabled: true,
    };

    this.editableRules.update((list) => [...list, rule]);
    this.rulesDirty.set(true);

    this.newRuleName.set('');
    this.newRuleFromPattern.set('');
    this.newRuleToPattern.set('');
    this.toast.info(`Regel „${rule.name}“ hinzugefügt — bitte speichern, um sie anzuwenden.`);
  }

  toggleRuleEnabled(ruleId: string, enabled: boolean): void {
    this.editableRules.update((list) =>
      list.map((r) => (r.id === ruleId ? { ...r, enabled } : r)),
    );
    this.rulesDirty.set(true);
  }

  deleteRule(ruleId: string): void {
    this.editableRules.update((list) => list.filter((r) => r.id !== ruleId));
    this.rulesDirty.set(true);
  }

  resetEditableRules(): void {
    const rep = this.guardReport();
    if (!rep) return;
    this.editableRules.set((rep.rules ?? []).map((r) => ({ ...r })));
    this.rulesDirty.set(false);
  }

  async saveArchRules(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.savingRules.set(true);
    this.guardError.set('');
    try {
      const updated = await this.api.saveGraphArchRules(wsId, {
        rules: this.editableRules(),
        layer: this.layerId() || undefined,
      });
      this.guardReport.set(updated);
      this.editableRules.set((updated.rules ?? []).map((r) => ({ ...r })));
      this.rulesDirty.set(false);
      this.toast.success(
        `Regeln in .agent/arch-rules.json gespeichert · Compliance ${updated.grade} (${updated.complianceScore}/100)`,
      );
    } catch (err: unknown) {
      const msg = extractError(err, 'Regeln konnten nicht gespeichert werden.');
      this.guardError.set(msg);
      this.toast.error(msg);
    } finally {
      this.savingRules.set(false);
    }
  }

  highlightViolation(v: ArchViolation): void {
    const seeds = v.from ? [v.from] : [];
    const affected = [v.from, v.to].filter((x): x is string => Boolean(x));
    this.highlightNodes.emit({ seeds, affected });
    this.toast.info(`Verstoß „${v.ruleName}“ im Graph hervorgehoben`);
  }

  highlightAllViolations(violations: ArchViolation[]): void {
    const seeds = Array.from(new Set(violations.map((v) => v.from).filter(Boolean)));
    const affected = Array.from(
      new Set(
        violations
          .flatMap((v) => [v.from, v.to])
          .filter((x): x is string => Boolean(x)),
      ),
    );
    if (affected.length === 0) return;
    this.highlightNodes.emit({ seeds, affected });
    this.toast.info(`${affected.length} betroffene Knoten im Graph hervorgehoben`);
  }

  // --- View 2: Communities & Misplaced Files ---

  async loadCommunities(wsId = this.workspaceId(), layer = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.communitiesSeq;
    this.loadingCommunities.set(true);
    this.communityError.set('');
    try {
      const rep = await this.api.getGraphCommunities(wsId, layer);
      if (seq !== this.communitiesSeq) return;
      this.communityReport.set(rep);
    } catch (err: unknown) {
      if (seq !== this.communitiesSeq) return;
      this.communityError.set(
        extractError(err, 'Community-Analyse konnte nicht geladen werden.'),
      );
    } finally {
      if (seq === this.communitiesSeq) {
        this.loadingCommunities.set(false);
      }
    }
  }

  highlightCommunity(comm: GraphCommunity): void {
    const top = comm.topNodes ?? [];
    const bridges = comm.bridgeNodes ?? [];
    const affected = Array.from(new Set([...top, ...bridges]));
    const seeds = top.slice(0, 3);
    if (affected.length === 0) return;
    this.highlightNodes.emit({ seeds, affected });
    this.toast.info(`Community „${comm.label || comm.id}“ im Graph hervorgehoben`);
  }

  highlightMisplaced(mf: MisplacedFile): void {
    if (!mf.nodeId) return;
    this.highlightNodes.emit({ seeds: [mf.nodeId], affected: [mf.nodeId] });
    this.inspectNode.emit(mf.nodeId);
  }

  highlightBridgeNodes(nodes: GraphNode[]): void {
    const ids = nodes.map((n) => n.id).filter(Boolean);
    if (ids.length === 0) return;
    this.highlightNodes.emit({ seeds: ids, affected: ids });
    this.toast.info(`${ids.length} Brücken-Knoten im Graph hervorgehoben`);
  }

  // --- View 3: History & Drift ---

  async loadHistory(wsId = this.workspaceId(), layer = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.historySeq;
    this.loadingHistory.set(true);
    this.historyError.set('');
    try {
      const rep = await this.api.getGraphHistory(wsId, layer, 30);
      if (seq !== this.historySeq) return;
      this.historyReport.set(rep);
      if (rep.latest?.timestamp) {
        this.selectedCheckpointTs.set(rep.latest.timestamp);
      }
    } catch (err: unknown) {
      if (seq !== this.historySeq) return;
      this.historyError.set(
        extractError(err, 'Architektur-Verlauf konnte nicht geladen werden.'),
      );
    } finally {
      if (seq === this.historySeq) {
        this.loadingHistory.set(false);
      }
    }
  }

  selectCheckpoint(pt: GraphHistoryPoint): void {
    this.selectedCheckpointTs.set(pt.timestamp);
    const hubs = pt.topHubIds ?? [];
    if (hubs.length > 0) {
      this.highlightNodes.emit({ seeds: hubs.slice(0, 3), affected: hubs });
    }
  }

  highlightNewHubs(hubIds: string[]): void {
    if (hubIds.length === 0) return;
    this.highlightNodes.emit({ seeds: hubIds, affected: hubIds });
    this.toast.info(`${hubIds.length} neue Hubs im Graph hervorgehoben`);
  }

  // --- View 4: Subgraph & Diagram Export ---

  onSubgraphDirectionChange(value: string): void {
    if (isSubgraphDirection(value)) {
      this.subgraphDirection.set(value);
    }
  }

  onSubgraphHopsChange(value: number | string): void {
    const n = Number(value);
    if (Number.isFinite(n) && n >= 1 && n <= 4) {
      this.subgraphHops.set(n);
    }
  }

  appendSubgraphSeed(nodeId: string): void {
    const existing = parseCsvList(this.subgraphSeedsInput());
    if (!existing.includes(nodeId)) {
      existing.push(nodeId);
      this.subgraphSeedsInput.set(existing.join(', '));
    }
  }

  async runSubgraphExtract(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    const seeds = parseCsvList(this.subgraphSeedsInput());
    if (seeds.length === 0) {
      this.toast.warning('Bitte mindestens einen Seed-Knoten eingeben.');
      return;
    }

    this.extractingSubgraph.set(true);
    this.subgraphError.set('');
    try {
      const res = await this.api.extractGraphSubgraph(wsId, {
        seeds,
        direction: this.subgraphDirection(),
        maxHops: this.subgraphHops(),
        layer: this.layerId() || undefined,
      });
      this.subgraphResult.set(res);
      this.emitSubgraphHighlights(res);
      this.toast.success(
        `Subgraph extrahiert: ${(res.nodes ?? []).length} Knoten · ${(res.edges ?? []).length} Kanten`,
      );
    } catch (err: unknown) {
      const msg = extractError(err, 'Subgraph-Extraktion fehlgeschlagen.');
      this.subgraphError.set(msg);
      this.toast.error(msg);
    } finally {
      this.extractingSubgraph.set(false);
    }
  }

  emitSubgraphHighlights(res: GraphSubgraphResult): void {
    const seedIds = (res.seeds ?? []).map((n) => n.id).filter(Boolean);
    const nodeIds = (res.nodes ?? []).map((n) => n.id).filter(Boolean);
    if (seedIds.length === 0 && nodeIds.length === 0) return;
    this.highlightNodes.emit({ seeds: seedIds, affected: nodeIds });
  }

  onExportFormatChange(value: string): void {
    if (isExportFormat(value)) {
      this.exportFormat.set(value);
    }
  }

  onExportClusterByChange(value: string): void {
    if (isExportClusterBy(value)) {
      this.exportClusterBy.set(value);
    }
  }

  onExportMaxNodesChange(value: number | string): void {
    const n = Number(value);
    if (Number.isFinite(n) && n > 0) {
      this.exportMaxNodes.set(n);
    }
  }

  async runDiagramExport(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    this.exportingDiagram.set(true);
    this.exportError.set('');
    try {
      const res = await this.api.exportGraphDiagram(wsId, {
        format: this.exportFormat(),
        focus: this.exportFocusInput().trim() || undefined,
        subsystem: this.exportSubsystem().trim() || undefined,
        clusterBy: this.exportClusterBy(),
        maxNodes: this.exportMaxNodes(),
        layer: this.layerId() || undefined,
      });
      this.exportResult.set(res);
      this.toast.success(
        `Diagramm (${res.format.toUpperCase()}) generiert: ${res.nodeCount} Knoten · ${res.edgeCount} Kanten`,
      );
    } catch (err: unknown) {
      const msg = extractError(err, 'Diagramm-Export fehlgeschlagen.');
      this.exportError.set(msg);
      this.toast.error(msg);
    } finally {
      this.exportingDiagram.set(false);
    }
  }

  downloadExportedDiagram(exp: GraphExportResult): void {
    const ext = exportExtension(exp.format);
    this.downloadText(exp.content, `code-graph${ext}`, exportMimeType(exp.format));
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
    if (!content) return;
    const ok = downloadTextFile(content, filename, mimeType);
    if (ok) {
      this.toast.success(`Datei ${filename} heruntergeladen`);
    } else {
      this.toast.error(`Datei ${filename} konnte nicht heruntergeladen werden.`);
    }
  }
}
