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
  ArchitectureFinding,
  CoChangePair,
  CodeGraphSummary,
  DependencyCycle,
  GitHotspot,
  GraphAnalytics,
  GraphContextPackResult,
  GraphImpactReport,
  GraphNode,
  GraphSymbolLookupResult,
} from '../../core/models';
import { GraphAnalyticsArchitectureComponent } from './graph-analytics-architecture.component';
import { GraphAnalyticsContextComponent } from './graph-analytics-context.component';
import { GraphAnalyticsImpactComponent } from './graph-analytics-impact.component';
import {
  SUB_VIEW_OPTIONS,
  extractQuickSymbolSuggestions,
  extractQuickTargetSuggestions,
  type AnalyticsSubView,
  type GraphHighlightPayload,
} from './graph-analytics-ui.util';
import {
  copyToClipboard,
  extractError,
  formatInt,
  formatPercent,
  healthBadgeStatus,
  parseCsvList,
  riskLabel,
} from './graph-ui.util';

@Component({
  selector: 'app-graph-analytics',
  standalone: true,
  imports: [
    ZBadge,
    ZButton,
    ZIcon,
    ZSegment,
    GraphAnalyticsArchitectureComponent,
    GraphAnalyticsImpactComponent,
    GraphAnalyticsContextComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-analytics.component.html',
  styleUrl: './graph-analytics.component.css',
})
export class GraphAnalyticsComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly graph = input<CodeGraphSummary | null>(null);

  readonly highlightNodes = output<GraphHighlightPayload>();
  readonly inspectNode = output<string>();

  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  readonly subViewOptions = SUB_VIEW_OPTIONS;
  readonly activeView = signal<AnalyticsSubView>('architecture');

  // View 1: Architecture Analytics state
  readonly fetchedAnalytics = signal<GraphAnalytics | null>(null);
  readonly loadingAnalytics = signal<boolean>(false);
  readonly analyticsError = signal<string>('');
  readonly refactoringAI = signal<boolean>(false);
  readonly refactorJobId = signal<string>('');

  // View 2: Impact Simulator state
  readonly impactTargetsInput = signal<string>('');
  readonly impactMaxHops = signal<number>(3);
  readonly runningImpact = signal<boolean>(false);
  readonly impactError = signal<string>('');
  readonly impactReport = signal<GraphImpactReport | null>(null);

  // View 3: Smart Context Packer & Symbol Lookup state
  readonly packTaskInput = signal<string>('');
  readonly packFocusFilesInput = signal<string>('');
  readonly packTokenBudget = signal<number>(4000);
  readonly packIncludeSnippets = signal<boolean>(true);
  readonly packIncludeTests = signal<boolean>(true);
  readonly packingContext = signal<boolean>(false);
  readonly packError = signal<string>('');
  readonly packResult = signal<GraphContextPackResult | null>(null);

  readonly symbolQueryInput = signal<string>('');
  readonly lookingUpSymbol = signal<boolean>(false);
  readonly symbolError = signal<string>('');
  readonly symbolResult = signal<GraphSymbolLookupResult | null>(null);

  private analyticsRequestSeq = 0;

  readonly effectiveAnalytics = computed<GraphAnalytics | null>(() => {
    return this.fetchedAnalytics() ?? this.graph()?.analytics ?? null;
  });

  readonly quickTargetSuggestions = computed<GraphNode[]>(() => {
    return extractQuickTargetSuggestions(this.graph());
  });

  readonly quickSymbolSuggestions = computed<string[]>(() => {
    return extractQuickSymbolSuggestions(this.graph());
  });

  protected readonly healthBadgeStatus = healthBadgeStatus;

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const layer = this.layerId();
      untracked(() => {
        this.refactorJobId.set('');
        this.impactReport.set(null);
        this.impactError.set('');
        this.packResult.set(null);
        this.packError.set('');
        this.symbolResult.set(null);
        this.symbolError.set('');
        const embedded = this.graph()?.analytics ?? null;
        this.fetchedAnalytics.set(embedded);
        if (wsId) {
          void this.loadAnalytics(wsId, layer);
        }
      });
    });

    effect(() => {
      const embedded = this.graph()?.analytics ?? null;
      if (embedded) {
        untracked(() => {
          if (!this.fetchedAnalytics()) {
            this.fetchedAnalytics.set(embedded);
          }
        });
      }
    });
  }

  onViewChange(value: string): void {
    if (value === 'architecture' || value === 'impact' || value === 'context') {
      this.activeView.set(value);
    }
  }

  onMaxHopsChange(value: number | string): void {
    const num = Number(value);
    if (Number.isFinite(num) && num >= 1 && num <= 5) {
      this.impactMaxHops.set(num);
    }
  }

  onTokenBudgetChange(value: number | string): void {
    const num = Number(value);
    if (Number.isFinite(num) && num > 0) {
      this.packTokenBudget.set(num);
    }
  }

  // --- View 1: Architecture Analytics & AI Refactor ---

  async loadAnalytics(
    wsId = this.workspaceId(),
    layer = this.layerId(),
  ): Promise<void> {
    if (!wsId) return;
    const reqId = ++this.analyticsRequestSeq;
    this.loadingAnalytics.set(true);
    this.analyticsError.set('');
    try {
      const res = await this.api.getGraphAnalytics(wsId, layer);
      if (reqId !== this.analyticsRequestSeq) return;
      this.fetchedAnalytics.set(res);
    } catch (err: unknown) {
      if (reqId !== this.analyticsRequestSeq) return;
      if (!this.graph()?.analytics) {
        this.analyticsError.set(
          extractError(err, 'Graph-Analytics konnten nicht geladen werden.'),
        );
      }
    } finally {
      if (reqId === this.analyticsRequestSeq) {
        this.loadingAnalytics.set(false);
      }
    }
  }

  async triggerAIRefactor(focus?: string): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.refactoringAI.set(true);
    try {
      const res = await this.api.refactorGraphFindingsWithAI(wsId, {
        focus: focus || undefined,
        layer: this.layerId() || undefined,
      });
      this.refactorJobId.set(res.job.id);
      this.toast.success(
        `KI-Architektur-Refactoring gestartet (Job ${res.job.id}) — Fortschritt im Mission Control.`,
      );
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, 'KI-Architektur-Refactoring konnte nicht gestartet werden.'),
      );
    } finally {
      this.refactoringAI.set(false);
    }
  }

  highlightCycle(cycle: DependencyCycle): void {
    const nodes = cycle.nodes ?? [];
    if (nodes.length === 0) return;
    this.highlightNodes.emit({
      seeds: [nodes[0]],
      affected: nodes,
    });
    this.toast.info(`Zyklus ${cycle.id} (${nodes.length} Knoten) im Graph hervorgehoben`);
  }

  highlightHotspot(hotspot: GitHotspot): void {
    this.highlightNodes.emit({
      seeds: [hotspot.nodeId],
      affected: [],
    });
    this.inspectNode.emit(hotspot.nodeId);
  }

  highlightCoChange(pair: CoChangePair): void {
    this.highlightNodes.emit({
      seeds: [pair.fileA, pair.fileB],
      affected: [],
    });
    this.toast.info('Co-Change-Paar im Graph hervorgehoben');
  }

  highlightFinding(finding: ArchitectureFinding): void {
    const nodes = finding.nodes ?? [];
    if (nodes.length === 0) return;
    this.highlightNodes.emit({
      seeds: [nodes[0]],
      affected: nodes,
    });
  }

  onInspectNode(nodeId: string): void {
    if (!nodeId) return;
    this.inspectNode.emit(nodeId);
  }

  clearHighlights(): void {
    this.highlightNodes.emit({ seeds: [], affected: [] });
  }

  // --- View 2: Blast-Radius & Impact Simulator ---

  appendImpactTarget(target: string): void {
    const existing = parseCsvList(this.impactTargetsInput());
    if (!existing.includes(target)) {
      existing.push(target);
      this.impactTargetsInput.set(existing.join(', '));
    }
  }

  async runImpactAnalysis(useGitDiff: boolean): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const targets = parseCsvList(this.impactTargetsInput());
    if (!useGitDiff && targets.length === 0) {
      this.toast.warning('Bitte mindestens ein Ziel angeben oder „Aktuellen Git-Diff prüfen“ nutzen.');
      return;
    }

    this.runningImpact.set(true);
    this.impactError.set('');
    try {
      const report = await this.api.analyzeGraphImpact(wsId, {
        targets: useGitDiff ? undefined : targets,
        useGitDiff,
        maxHops: this.impactMaxHops(),
        layer: this.layerId() || undefined,
      });
      this.impactReport.set(report);
      this.emitImpactHighlights(report);
      this.toast.success(
        `Impact analysiert: ${report.directCount} direkt, ${report.transitiveCount} transitiv · Risiko ${riskLabel(report.riskLevel)}`,
      );
    } catch (err: unknown) {
      const msg = extractError(err, 'Blast-Radius-Analyse fehlgeschlagen.');
      this.impactError.set(msg);
      this.toast.error(msg);
    } finally {
      this.runningImpact.set(false);
    }
  }

  emitImpactHighlights(report: GraphImpactReport): void {
    const seeds = (report.resolvedSeeds ?? []).map((n) => n.id);
    const affected = [
      ...(report.affectedNodes ?? []).map((item) => item.node.id),
      ...(report.affectedRoutes ?? []).map((r) => r.id),
      ...(report.affectedTests ?? []).map((t) => t.id),
    ];
    this.highlightNodes.emit({
      seeds,
      affected: Array.from(new Set(affected)),
    });
  }

  // --- View 3: Smart Context Packer & Symbol Lookup ---

  async runContextPack(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const task = this.packTaskInput().trim();
    if (!task) {
      this.toast.warning('Bitte eine Aufgabenbeschreibung für den Context Packer eingeben.');
      return;
    }

    const focusFiles = parseCsvList(this.packFocusFilesInput());

    this.packingContext.set(true);
    this.packError.set('');
    try {
      const res = await this.api.packGraphContext(wsId, {
        task,
        focusFiles: focusFiles.length > 0 ? focusFiles : undefined,
        maxTokens: this.packTokenBudget(),
        includeSnippets: this.packIncludeSnippets(),
        includeTests: this.packIncludeTests(),
        layer: this.layerId() || undefined,
      });
      this.packResult.set(res);
      this.highlightPackedFiles(res);
      this.toast.success(
        `${(res.files ?? []).length} Dateien gepackt (${formatInt(res.estimatedTokens)}\u00a0Tokens · ${formatPercent(res.savingsPercent)}\u00a0% Ersparnis)`,
      );
    } catch (err: unknown) {
      const msg = extractError(err, 'Smart Context Packer fehlgeschlagen.');
      this.packError.set(msg);
      this.toast.error(msg);
    } finally {
      this.packingContext.set(false);
    }
  }

  highlightPackedFiles(res: GraphContextPackResult): void {
    const ids = (res.files ?? []).map((f) => f.nodeId).filter(Boolean);
    if (ids.length === 0) return;
    this.highlightNodes.emit({
      seeds: ids.slice(0, 3),
      affected: ids,
    });
  }

  quickLookupSymbol(sym: string): void {
    this.symbolQueryInput.set(sym);
    void this.runSymbolLookup();
  }

  async runSymbolLookup(): Promise<void> {
    const wsId = this.workspaceId();
    const query = this.symbolQueryInput().trim();
    if (!wsId) return;
    if (!query) {
      this.toast.warning('Bitte einen Symbolnamen eingeben.');
      return;
    }

    this.lookingUpSymbol.set(true);
    this.symbolError.set('');
    try {
      const res = await this.api.lookupGraphSymbol(wsId, query, this.layerId());
      this.symbolResult.set(res);
      if (res.found) {
        this.highlightSymbolResult(res);
      }
    } catch (err: unknown) {
      const msg = extractError(err, 'Symbol-Suche fehlgeschlagen.');
      this.symbolError.set(msg);
      this.toast.error(msg);
    } finally {
      this.lookingUpSymbol.set(false);
    }
  }

  highlightSymbolResult(res: GraphSymbolLookupResult): void {
    const seeds = (res.ownerNodes ?? []).map((n) => n.id);
    const affected = [
      ...(res.callers ?? []).map((n) => n.id),
      ...(res.callees ?? []).map((n) => n.id),
      ...(res.tests ?? []).map((n) => n.id),
    ];
    this.highlightNodes.emit({
      seeds,
      affected: Array.from(new Set(affected)),
    });
  }

  onCopyText(payload: { text: string; label: string }): void {
    void this.copyText(payload.text, payload.label);
  }

  async copyText(text: string, label: string): Promise<void> {
    if (!text) return;
    const copied = await copyToClipboard(text);
    if (copied) {
      this.toast.success(`${label} in die Zwischenablage kopiert`);
    } else {
      this.toast.error(`${label} konnte nicht kopiert werden.`);
    }
  }
}
