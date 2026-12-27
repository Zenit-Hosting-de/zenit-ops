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
import { ZBadge, ZSegment, ZToast } from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { type AgentBriefResponse, GraphIntelApiService } from '../../core/graph-intel-api.service';
import type {
  DuplicateReport,
  GitArchDiffReport,
  GraphBenchmarkReport,
  GraphNode,
  MemorySyncReport,
  SimilarityReport,
  SymbolRefactorPreview,
} from '../../core/models';
import {
  copyToClipboard,
  extractError,
  formatDecimal1,
  formatInt,
  riskBadgeStatus,
  riskLabel,
  shortPath,
} from './graph-ui.util';
import { GraphV5BenchPanelComponent } from './graph-v5-bench-panel.component';
import { GraphV5GitdiffPanelComponent } from './graph-v5-gitdiff-panel.component';
import {
  LAB_VIEW_OPTIONS,
  type LabSubView,
  benchmarkGradeStatus,
} from './graph-v5-lab.util';
import { GraphV5RefactorPanelComponent } from './graph-v5-refactor-panel.component';
import { GraphV5SimilarityPanelComponent } from './graph-v5-similarity-panel.component';

@Component({
  selector: 'app-graph-v5-lab',
  imports: [
    ZBadge,
    ZSegment,
    GraphV5SimilarityPanelComponent,
    GraphV5GitdiffPanelComponent,
    GraphV5RefactorPanelComponent,
    GraphV5BenchPanelComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-v5-lab.component.html',
  styleUrl: './graph-v5-lab.component.css',
})
export class GraphV5LabComponent {
  private readonly api = inject(ApiService);
  private readonly intelApi = inject(GraphIntelApiService);
  private readonly toast = inject(ZToast);

  // --- Component Contract ---
  readonly workspaceId = input.required<string>();
  readonly layer = input<string>('');
  readonly selectedNode = input<GraphNode | null>(null);
  readonly nodeSelected = output<string>();

  // --- Navigation ---
  readonly labViewOptions = LAB_VIEW_OPTIONS;
  readonly activeView = signal<LabSubView>('similarity');

  // --- Section 1: Similarity & Clone Radar ---
  readonly similarTargetInput = signal('');
  readonly similarLimit = signal(10);
  readonly loadingSimilar = signal(false);
  readonly similarityError = signal('');
  readonly similarityReport = signal<SimilarityReport | null>(null);

  readonly minSimilarity = signal(0.55);
  readonly loadingDuplicates = signal(false);
  readonly duplicateError = signal('');
  readonly duplicateReport = signal<DuplicateReport | null>(null);

  // --- Section 2: Git-Ref Arch Diff ---
  readonly gitBaseRefInput = signal('HEAD~1');
  readonly loadingGitDiff = signal(false);
  readonly gitDiffError = signal('');
  readonly gitDiffReport = signal<GitArchDiffReport | null>(null);

  // --- Section 3: Symbol Refactor Preview ---
  readonly refactorSymbolInput = signal('');
  readonly refactorNewNameInput = signal('');
  readonly loadingRefactor = signal(false);
  readonly refactorError = signal('');
  readonly refactorPreview = signal<SymbolRefactorPreview | null>(null);

  // --- Section 4: Autonomous Agent Brief, Memory Auto-Learning & Benchmark ---
  readonly briefMaxTokens = signal(800);
  readonly loadingBrief = signal(false);
  readonly writingBrief = signal(false);
  readonly briefError = signal('');
  readonly agentBrief = signal<AgentBriefResponse | null>(null);

  readonly syncingMemory = signal(false);
  readonly memorySyncError = signal('');
  readonly memorySyncReport = signal<MemorySyncReport | null>(null);

  readonly runningBenchmark = signal(false);
  readonly benchmarkError = signal('');
  readonly benchmarkReport = signal<GraphBenchmarkReport | null>(null);

  // --- Sequence Guards ---
  private similarSeq = 0;
  private duplicateSeq = 0;
  private gitDiffSeq = 0;
  private refactorSeq = 0;
  private briefSeq = 0;
  private memorySyncSeq = 0;
  private benchmarkSeq = 0;
  private lastContextKey = '';
  private lastSelectedNodeId = '';

  // --- Template Helpers ---
  readonly benchmarkGradeStatus = benchmarkGradeStatus;
  readonly formatInt = formatInt;
  readonly riskBadgeStatus = riskBadgeStatus;
  readonly riskLabel = riskLabel;
  readonly shortPath = shortPath;

  // --- Derived State ---
  readonly selectedNodeFile = computed<string>(() => {
    const node = this.selectedNode();
    if (!node) return '';
    if (node.file && node.file.trim()) return node.file.trim();
    if (node.kind === 'file' || node.kind === 'doc') return node.id.trim();
    return '';
  });

  readonly selectedNodeSymbols = computed<string[]>(() => {
    const node = this.selectedNode();
    if (!node) return [];
    const seen = new Set<string>();
    const out: string[] = [];
    const push = (val?: string) => {
      const cleaned = (val ?? '').trim();
      if (cleaned && !seen.has(cleaned)) {
        seen.add(cleaned);
        out.push(cleaned);
      }
    };
    if (node.kind === 'symbol') {
      push(node.label || node.id);
    }
    for (const s of node.symbols ?? []) {
      push(s);
    }
    for (const def of node.symbolDefs ?? []) {
      push(def.name);
    }
    return out.slice(0, 12);
  });

  readonly topSimilarityPct = computed<number>(() => {
    const matches = this.similarityReport()?.matches ?? [];
    if (matches.length === 0) return 0;
    return matches.reduce((max, item) => Math.max(max, item.similarityPct || 0), 0);
  });

  readonly highSeverityDuplicateCount = computed<number>(() => {
    const pairs = this.duplicateReport()?.pairs ?? [];
    return pairs.filter((p) => p.severity === 'high').length;
  });

  constructor() {
    // Reset stale v5 reports when workspace or layer context changes
    effect(() => {
      const wsId = this.workspaceId();
      const layer = this.layer();
      untracked(() => {
        const ctxKey = `${wsId}::${layer}`;
        if (ctxKey === this.lastContextKey) return;
        this.lastContextKey = ctxKey;
        this.similarityReport.set(null);
        this.similarityError.set('');
        this.duplicateReport.set(null);
        this.duplicateError.set('');
        this.gitDiffReport.set(null);
        this.gitDiffError.set('');
        this.refactorPreview.set(null);
        this.refactorError.set('');
        this.agentBrief.set(null);
        this.briefError.set('');
        this.memorySyncReport.set(null);
        this.memorySyncError.set('');
        this.benchmarkReport.set(null);
        this.benchmarkError.set('');
      });
    });

    // Auto-fill target file and first symbol from selectedNode()
    effect(() => {
      const node = this.selectedNode();
      const fileCandidate = this.selectedNodeFile();
      const symbolCandidate = this.selectedNodeSymbols()[0] ?? '';

      untracked(() => {
        const nodeId = node?.id ?? '';
        if (!node || nodeId === this.lastSelectedNodeId) return;
        this.lastSelectedNodeId = nodeId;

        if (fileCandidate) {
          this.similarTargetInput.set(fileCandidate);
        }
        if (symbolCandidate) {
          this.refactorSymbolInput.set(symbolCandidate);
        }
      });
    });
  }

  // --- Navigation ---

  onViewChange(value: string): void {
    if (
      value === 'similarity' ||
      value === 'gitdiff' ||
      value === 'refactor' ||
      value === 'bench'
    ) {
      this.activeView.set(value);
    }
  }

  onSelectNode(target: string): void {
    const cleaned = target.trim();
    if (!cleaned) return;
    this.nodeSelected.emit(cleaned);
  }

  // --- Section 1: Similarity & Clone Radar ---

  onSimilarLimitChange(value: number | string): void {
    const n = Number(value);
    if (Number.isFinite(n) && n > 0) {
      this.similarLimit.set(n);
    }
  }

  applySelectedNodeToSimilarity(): void {
    const file = this.selectedNodeFile();
    if (file) {
      this.similarTargetInput.set(file);
    }
  }

  pivotSimilarityTarget(file: string): void {
    this.similarTargetInput.set(file);
    void this.runSimilaritySearch();
  }

  async runSimilaritySearch(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const target = this.similarTargetInput().trim() || this.selectedNodeFile();
    if (!target) {
      this.similarityError.set(
        'Bitte gib eine Zieldatei an oder wähle einen Datei-Knoten im Graph aus.',
      );
      return;
    }
    this.similarTargetInput.set(target);

    const seq = ++this.similarSeq;
    this.loadingSimilar.set(true);
    this.similarityError.set('');
    try {
      const rep = await this.api.findSimilarGraphFiles(
        wsId,
        target,
        this.similarLimit(),
        this.layer(),
      );
      if (seq !== this.similarSeq) return;
      this.similarityReport.set(rep);
      this.toast.success(
        `Ähnlichkeitssuche abgeschlossen: ${formatInt((rep.matches ?? []).length)} Treffer (${formatInt(rep.durationMs)} ms)`,
      );
    } catch (err: unknown) {
      if (seq !== this.similarSeq) return;
      const msg = extractError(err, 'Ähnliche Dateien konnten nicht ermittelt werden.');
      this.similarityError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.similarSeq) {
        this.loadingSimilar.set(false);
      }
    }
  }

  onMinSimilarityChange(value: number | string): void {
    const n = Number(value);
    if (Number.isFinite(n) && n > 0 && n <= 1) {
      this.minSimilarity.set(n);
    }
  }

  async runDuplicateScan(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const seq = ++this.duplicateSeq;
    this.loadingDuplicates.set(true);
    this.duplicateError.set('');
    try {
      const rep = await this.api.detectGraphDuplicates(
        wsId,
        this.minSimilarity(),
        25,
        this.layer(),
      );
      if (seq !== this.duplicateSeq) return;
      this.duplicateReport.set(rep);
      this.toast.success(
        `Clone-Radar abgeschlossen: ${formatInt(rep.duplicateCount)} Paare in ${formatInt(rep.durationMs)} ms`,
      );
    } catch (err: unknown) {
      if (seq !== this.duplicateSeq) return;
      const msg = extractError(err, 'Duplikat-Scan konnte nicht durchgeführt werden.');
      this.duplicateError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.duplicateSeq) {
        this.loadingDuplicates.set(false);
      }
    }
  }

  // --- Section 2: Git-Ref Architectural Diff ---

  applyGitRefPreset(ref: string): void {
    this.gitBaseRefInput.set(ref);
    void this.runGitArchDiff(ref);
  }

  async runGitArchDiff(baseOverride?: string): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const baseRef = (baseOverride ?? this.gitBaseRefInput()).trim() || 'HEAD~1';
    this.gitBaseRefInput.set(baseRef);

    const seq = ++this.gitDiffSeq;
    this.loadingGitDiff.set(true);
    this.gitDiffError.set('');
    try {
      const rep = await this.api.getGraphGitArchDiff(wsId, baseRef, this.layer());
      if (seq !== this.gitDiffSeq) return;
      this.gitDiffReport.set(rep);
      this.toast.success(
        `Architektur-Diff (${baseRef}): ${formatInt(rep.changedFiles)} Dateien · Risiko ${riskLabel(rep.riskLevel)}`,
      );
    } catch (err: unknown) {
      if (seq !== this.gitDiffSeq) return;
      const msg = extractError(
        err,
        `Git-Architektur-Diff gegen ${baseRef} konnte nicht berechnet werden.`,
      );
      this.gitDiffError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.gitDiffSeq) {
        this.loadingGitDiff.set(false);
      }
    }
  }

  // --- Section 3: Symbol Refactor Preview ---

  pickRefactorSymbol(sym: string): void {
    this.refactorSymbolInput.set(sym);
  }

  clearRefactorPreview(): void {
    this.refactorPreview.set(null);
    this.refactorError.set('');
  }

  async runRefactorPreview(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const symbol = this.refactorSymbolInput().trim();
    if (!symbol) {
      this.refactorError.set(
        'Bitte gib einen Symbol-Namen ein oder wähle ein Symbol aus dem aktiven Knoten.',
      );
      return;
    }

    const newName = this.refactorNewNameInput().trim();
    const seq = ++this.refactorSeq;
    this.loadingRefactor.set(true);
    this.refactorError.set('');
    try {
      const rep = await this.api.previewGraphSymbolRefactor(wsId, {
        symbol,
        newName: newName || undefined,
        layer: this.layer() || undefined,
      });
      if (seq !== this.refactorSeq) return;
      this.refactorPreview.set(rep);
      if (rep.nameConflict) {
        this.toast.error(
          `Namenskonflikt erkannt beim Umbenennen von ${rep.symbol} → ${rep.newName || newName}`,
        );
      } else {
        this.toast.success(
          `Refactor-Vorschau: ${formatInt(rep.totalReferences)} Referenzen in ${formatInt(rep.affectedFiles)} Dateien`,
        );
      }
    } catch (err: unknown) {
      if (seq !== this.refactorSeq) return;
      const msg = extractError(
        err,
        'Symbol-Refactor-Vorschau konnte nicht berechnet werden.',
      );
      this.refactorError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.refactorSeq) {
        this.loadingRefactor.set(false);
      }
    }
  }

  // --- Section 4: Autonomous Agent Brief, Memory Auto-Learning & Benchmark ---

  onBriefMaxTokensChange(value: number | string): void {
    const n = Number(value);
    if (Number.isFinite(n) && n >= 250) {
      this.briefMaxTokens.set(n);
    }
  }

  async loadAgentBrief(write = false): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const seq = ++this.briefSeq;
    if (write) {
      this.writingBrief.set(true);
    } else {
      this.loadingBrief.set(true);
    }
    this.briefError.set('');
    try {
      const rep = await this.intelApi.getAgentBrief(wsId, {
        layer: this.layer() || undefined,
        maxTokens: this.briefMaxTokens(),
        write,
      });
      if (seq !== this.briefSeq) return;
      this.agentBrief.set(rep);
      if (write) {
        this.toast.success(
          rep.writtenPath
            ? `Agent-Brief geschrieben: ${rep.writtenPath}`
            : 'Agent-Brief in .zenit-graph/agent-brief.md gespeichert',
        );
      } else {
        this.toast.success(
          `Agent-Brief geladen (~${formatInt(rep.estimatedTokens)} Tokens · Health ${rep.healthGrade})`,
        );
      }
    } catch (err: unknown) {
      if (seq !== this.briefSeq) return;
      const msg = extractError(err, 'Agent-Brief konnte nicht geladen werden.');
      this.briefError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.briefSeq) {
        this.loadingBrief.set(false);
        this.writingBrief.set(false);
      }
    }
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

  async runMemorySync(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const seq = ++this.memorySyncSeq;
    this.syncingMemory.set(true);
    this.memorySyncError.set('');
    try {
      const rep = await this.api.syncGraphToMemory(wsId, {
        layer: this.layer() || undefined,
      });
      if (seq !== this.memorySyncSeq) return;
      this.memorySyncReport.set(rep);
      this.toast.success(
        `Memory-Sync abgeschlossen: +${formatInt(rep.created)} neu, ${formatInt(rep.updated)} aktualisiert`,
      );
    } catch (err: unknown) {
      if (seq !== this.memorySyncSeq) return;
      const msg = extractError(
        err,
        'Graph-Wissen konnte nicht mit dem Langzeitgedächtnis synchronisiert werden.',
      );
      this.memorySyncError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.memorySyncSeq) {
        this.syncingMemory.set(false);
      }
    }
  }

  async runBenchmark(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const seq = ++this.benchmarkSeq;
    this.runningBenchmark.set(true);
    this.benchmarkError.set('');
    try {
      const rep = await this.api.runGraphBenchmark(wsId, {
        layer: this.layer() || undefined,
      });
      if (seq !== this.benchmarkSeq) return;
      this.benchmarkReport.set(rep);
      this.toast.success(
        `Benchmark abgeschlossen: Note ${rep.grade || '—'} · Speedup ${formatDecimal1(rep.speedupFactor)}x`,
      );
    } catch (err: unknown) {
      if (seq !== this.benchmarkSeq) return;
      const msg = extractError(err, 'Live-Benchmark konnte nicht ausgeführt werden.');
      this.benchmarkError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.benchmarkSeq) {
        this.runningBenchmark.set(false);
      }
    }
  }
}
