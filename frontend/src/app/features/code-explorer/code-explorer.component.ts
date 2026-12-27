import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
} from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { Router, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZButton,
  ZEmptyState,
  ZIcon,
  ZPageHeader,
  ZTabGroup,
  ZTabPanel,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  CodeFilePreview,
  CodeSearchMatch,
  CodeTodoItem,
  LayerConfig,
  Workspace,
} from '../../core/models';
import { CodeExplorerPromptsTabComponent } from './code-explorer-prompts-tab.component';
import { CodeExplorerSearchTabComponent } from './code-explorer-search-tab.component';
import { CodeExplorerTodosTabComponent } from './code-explorer-todos-tab.component';
import {
  DEV_POWER_PROMPTS,
  DevPowerPrompt,
  ExtendedCodeFilePreview,
  PREVIEW_PAGE_SIZE,
  PreviewTargetMeta,
  TodoCounts,
  TodoKindFilter,
  buildCodeSearchParams,
  buildFilePreviewParams,
  buildMatchAgentPrompt,
  buildPowerPromptText,
  buildPreviewAgentPrompt,
  buildTodoFixPrompt,
  buildTodoTaskPayload,
  computeHeaderSubtitle,
  computeInitialPreviewStart,
  computeNextPreviewStart,
  computePreviewRangeLabel,
  computePromptTargetLabel,
  computeTodoCounts,
  extractCodeExplorerError,
  filterTodosByKind,
  formatPreviewContent,
  hasWorkspaceLayer,
  matchKey,
  previewKey,
  resolveDefaultPromptTarget,
  todoIdentity,
} from './code-explorer-ui.util';

@Component({
  selector: 'app-code-explorer',
  imports: [
    RouterLink,
    ZPageHeader,
    ZButton,
    ZTabGroup,
    ZTabPanel,
    ZEmptyState,
    ZIcon,
    CodeExplorerSearchTabComponent,
    CodeExplorerTodosTabComponent,
    CodeExplorerPromptsTabComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './code-explorer.component.html',
  styleUrl: './code-explorer.component.css',
})
export class CodeExplorerComponent {
  private readonly api = inject(ApiService);
  private readonly http = inject(HttpClient);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);
  readonly state = inject(WorkstationStateService);

  readonly powerPrompts = DEV_POWER_PROMPTS;

  activeTab = 'search';

  // Tab 1: Cross-Repo Code-Suche
  readonly searchQuery = signal('');
  readonly selectedLayer = signal('');
  readonly searchPathGlob = signal('');
  readonly searchRegex = signal(false);
  readonly searchCaseSensitive = signal(false);
  readonly searching = signal(false);
  readonly searchPerformed = signal(false);
  readonly lastSearchQuery = signal('');
  readonly lastSearchRegex = signal(false);
  readonly lastSearchCaseSensitive = signal(false);
  readonly lastSearchPathGlob = signal('');
  readonly searchError = signal('');
  readonly matches = signal<CodeSearchMatch[]>([]);
  readonly dispatchingKey = signal('');

  // Read-only File Preview (paginated 400 lines per page)
  readonly preview = signal<ExtendedCodeFilePreview | null>(null);
  readonly previewTarget = signal<PreviewTargetMeta | null>(null);
  readonly previewStartLine = signal(1);
  readonly previewLayerLabel = signal('');
  readonly previewHighlightLine = signal<number | null>(null);
  readonly previewError = signal('');
  readonly loadingPreviewKey = signal('');
  readonly loadingPreviewPage = signal(false);
  readonly sendingPreviewToAgent = signal(false);

  // Tab 2: TODO / FIXME Radar
  readonly selectedTodoLayer = signal('');
  readonly scanningTodos = signal(false);
  readonly todosScanned = signal(false);
  readonly todoError = signal('');
  readonly todos = signal<CodeTodoItem[]>([]);
  readonly todoKindFilter = signal<TodoKindFilter>('ALL');
  readonly creatingTaskKey = signal('');
  readonly fixingTodoKey = signal('');
  readonly createdTaskKeys = signal<Record<string, boolean>>({});

  // Tab 3: Entwickler Prompt-Bibliothek
  readonly promptTarget = signal('__workspace__');
  readonly pipelineStartLayer = signal('');
  readonly promptFocus = signal('');
  readonly runningPromptId = signal('');

  private lastWorkspaceId = '';
  private searchSeq = 0;
  private previewSeq = 0;

  readonly layers = computed<LayerConfig[]>(() => this.state.selectedWorkspace()?.layers ?? []);

  readonly headerSubtitle = computed<string>(() =>
    computeHeaderSubtitle(this.state.selectedWorkspace()),
  );

  readonly previewRangeLabel = computed<string>(() =>
    computePreviewRangeLabel(this.preview(), this.previewStartLine()),
  );

  readonly formattedPreviewContent = computed<string>(() =>
    formatPreviewContent(this.preview(), this.previewStartLine(), this.previewHighlightLine()),
  );

  readonly todoCounts = computed<TodoCounts>(() => computeTodoCounts(this.todos()));

  readonly filteredTodos = computed<CodeTodoItem[]>(() =>
    filterTodosByKind(this.todos(), this.todoKindFilter()),
  );

  readonly currentTargetLabel = computed<string>(() =>
    computePromptTargetLabel(
      this.state.selectedWorkspace(),
      this.layers(),
      this.promptTarget(),
      this.pipelineStartLayer(),
    ),
  );

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const wsId = ws?.id ?? '';
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      this.searchSeq++;
      this.previewSeq++;

      this.selectedLayer.set('');
      this.selectedTodoLayer.set('');
      this.searchPathGlob.set('');
      this.searchRegex.set(false);
      this.searchCaseSensitive.set(false);
      this.matches.set([]);
      this.searchPerformed.set(false);
      this.lastSearchQuery.set('');
      this.lastSearchRegex.set(false);
      this.lastSearchCaseSensitive.set(false);
      this.lastSearchPathGlob.set('');
      this.searchError.set('');
      this.preview.set(null);
      this.previewTarget.set(null);
      this.previewStartLine.set(1);
      this.previewError.set('');
      this.previewHighlightLine.set(null);
      this.loadingPreviewKey.set('');
      this.loadingPreviewPage.set(false);

      this.todos.set([]);
      this.todosScanned.set(false);
      this.todoError.set('');
      this.createdTaskKeys.set({});

      const defaults = resolveDefaultPromptTarget(ws?.layers ?? []);
      this.promptTarget.set(defaults.promptTarget);
      this.pipelineStartLayer.set(defaults.pipelineStartLayer);

      if (ws && this.activeTab === 'todos') {
        void this.scanTodos();
      }
    });
  }

  onTabChange(tab: string): void {
    this.activeTab = tab;
    if (tab === 'todos' && !this.todosScanned() && !this.scanningTodos()) {
      void this.scanTodos();
    }
  }

  // --- Tab 1: Cross-Repo Code-Suche ---

  async runSearch(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const q = this.searchQuery().trim();
    if (!ws) return;
    if (!q) {
      this.toast.error('Bitte einen Suchbegriff eingeben.');
      return;
    }

    const seq = ++this.searchSeq;
    const regex = this.searchRegex();
    const caseSensitive = this.searchCaseSensitive();
    const pathGlob = this.searchPathGlob().trim();
    const params = buildCodeSearchParams(q, this.selectedLayer(), regex, caseSensitive, pathGlob);

    this.searching.set(true);
    this.searchError.set('');
    try {
      const res = await firstValueFrom(
        this.http.get<{ matches: CodeSearchMatch[] }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/code/search?${params.toString()}`,
        ),
      );
      if (seq !== this.searchSeq) return;
      this.matches.set(res.matches ?? []);
      this.lastSearchQuery.set(q);
      this.lastSearchRegex.set(regex);
      this.lastSearchCaseSensitive.set(caseSensitive);
      this.lastSearchPathGlob.set(pathGlob);
      this.searchPerformed.set(true);
    } catch (err: unknown) {
      if (seq !== this.searchSeq) return;
      this.searchError.set(
        extractCodeExplorerError(err, 'Code-Suche konnte nicht ausgeführt werden.'),
      );
      this.toast.error('Code-Suche fehlgeschlagen.');
    } finally {
      if (seq === this.searchSeq) {
        this.searching.set(false);
      }
    }
  }

  clearSearch(): void {
    this.searchSeq++;
    this.searchQuery.set('');
    this.selectedLayer.set('');
    this.searchPathGlob.set('');
    this.searchRegex.set(false);
    this.searchCaseSensitive.set(false);
    this.matches.set([]);
    this.searchPerformed.set(false);
    this.lastSearchQuery.set('');
    this.lastSearchRegex.set(false);
    this.lastSearchCaseSensitive.set(false);
    this.lastSearchPathGlob.set('');
    this.searchError.set('');
    this.closePreview();
  }

  async openPreview(
    file: string,
    layerId: string,
    layerName: string,
    highlightLine?: number,
  ): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const initialStart = computeInitialPreviewStart(highlightLine, PREVIEW_PAGE_SIZE);
    this.previewTarget.set({ file, layerId, layerName });
    this.previewHighlightLine.set(highlightLine ?? null);

    const key = previewKey(layerId, file);
    this.loadingPreviewKey.set(key);
    try {
      await this.fetchPreviewChunk(ws.id, file, layerId, layerName, initialStart);
    } finally {
      if (this.loadingPreviewKey() === key) {
        this.loadingPreviewKey.set('');
      }
    }
  }

  async loadPreviewPage(startLine: number): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const target = this.previewTarget();
    if (!ws || !target) return;

    const safeStart = Math.max(1, Math.floor(startLine));
    this.loadingPreviewPage.set(true);
    try {
      await this.fetchPreviewChunk(ws.id, target.file, target.layerId, target.layerName, safeStart);
    } finally {
      this.loadingPreviewPage.set(false);
    }
  }

  async loadPreviousPreviewPage(): Promise<void> {
    const currentStart = this.previewStartLine();
    if (currentStart <= 1) return;
    await this.loadPreviewPage(Math.max(1, currentStart - PREVIEW_PAGE_SIZE));
  }

  async loadNextPreviewPage(): Promise<void> {
    const pv = this.preview();
    if (!pv || !pv.truncated) return;
    await this.loadPreviewPage(
      computeNextPreviewStart(pv, this.previewStartLine(), PREVIEW_PAGE_SIZE),
    );
  }

  private async fetchPreviewChunk(
    workspaceId: string,
    file: string,
    layerId: string,
    layerName: string,
    startLine: number,
  ): Promise<void> {
    const seq = ++this.previewSeq;
    this.previewError.set('');

    const params = buildFilePreviewParams(file, layerId, startLine, PREVIEW_PAGE_SIZE);
    try {
      const res = await firstValueFrom(
        this.http.get<ExtendedCodeFilePreview>(
          `/api/workspaces/${encodeURIComponent(workspaceId)}/code/file?${params.toString()}`,
        ),
      );
      if (seq !== this.previewSeq) return;
      const effectiveStart = res.startLine && res.startLine > 0 ? res.startLine : startLine;
      this.preview.set(res);
      this.previewStartLine.set(effectiveStart);
      this.previewLayerLabel.set(layerName || layerId || this.state.selectedWorkspace()?.name || '');
    } catch (err: unknown) {
      if (seq !== this.previewSeq) return;
      this.previewError.set(
        extractCodeExplorerError(err, 'Dateivorschau konnte nicht geladen werden.'),
      );
      this.toast.error('Datei konnte nicht geladen werden.');
    }
  }

  closePreview(): void {
    this.previewSeq++;
    this.preview.set(null);
    this.previewTarget.set(null);
    this.previewStartLine.set(1);
    this.previewLayerLabel.set('');
    this.previewHighlightLine.set(null);
    this.previewError.set('');
    this.loadingPreviewPage.set(false);
  }

  async editMatchWithAgent(match: CodeSearchMatch, index: number): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const key = matchKey(match, index);
    this.dispatchingKey.set(key);
    try {
      await this.dispatchToAgent(ws, match.layerId, 'round', buildMatchAgentPrompt(match, ws.name));
      this.toast.success(`Auftrag für ${match.file}:${match.line} an Agent gesendet.`);
      await this.router.navigateByUrl('/mission-control');
    } catch (err: unknown) {
      this.toast.error(
        extractCodeExplorerError(err, 'Auftrag konnte nicht an den Agenten gesendet werden.'),
      );
    } finally {
      this.dispatchingKey.set('');
    }
  }

  async sendPreviewFileToAgent(pv: CodeFilePreview): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.sendingPreviewToAgent.set(true);
    try {
      const prompt = buildPreviewAgentPrompt(
        pv,
        this.previewLayerLabel(),
        ws.name,
        this.previewHighlightLine(),
      );
      await this.dispatchToAgent(ws, pv.layerId, 'round', prompt);
      this.toast.success(`Datei ${pv.file} an Agent übergeben.`);
      await this.router.navigateByUrl('/mission-control');
    } catch (err: unknown) {
      this.toast.error(
        extractCodeExplorerError(err, 'Datei konnte nicht an den Agenten gesendet werden.'),
      );
    } finally {
      this.sendingPreviewToAgent.set(false);
    }
  }

  // --- Tab 2: TODO / FIXME Radar ---

  onTodoLayerChange(layerId: string): void {
    this.selectedTodoLayer.set(layerId);
    void this.scanTodos();
  }

  async scanTodos(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.scanningTodos.set(true);
    this.todoError.set('');
    try {
      const res = await this.api.scanCodeTodos(ws.id, this.selectedTodoLayer());
      this.todos.set(res.todos ?? []);
      this.todosScanned.set(true);
    } catch (err: unknown) {
      this.todoError.set(
        extractCodeExplorerError(err, 'TODO-Scan konnte nicht ausgeführt werden.'),
      );
      this.toast.error('TODO-Scan fehlgeschlagen.');
    } finally {
      this.scanningTodos.set(false);
    }
  }

  async createTaskFromTodo(todo: CodeTodoItem): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const idKey = todoIdentity(todo);
    this.creatingTaskKey.set(idKey);
    try {
      await this.api.createTask(ws.id, buildTodoTaskPayload(todo, ws));
      this.createdTaskKeys.update((map) => ({ ...map, [idKey]: true }));
      this.toast.success(`Task für ${todo.kind} in ${todo.file}:${todo.line} angelegt.`);
    } catch (err: unknown) {
      this.toast.error(extractCodeExplorerError(err, 'Task konnte nicht angelegt werden.'));
    } finally {
      this.creatingTaskKey.set('');
    }
  }

  async fixTodoImmediately(todo: CodeTodoItem): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const idKey = todoIdentity(todo);
    this.fixingTodoKey.set(idKey);
    try {
      await this.dispatchToAgent(ws, todo.layerId, 'round', buildTodoFixPrompt(todo, ws.name));
      this.toast.success(`${todo.kind}-Fix für ${todo.file}:${todo.line} gestartet.`);
      await this.router.navigateByUrl('/mission-control');
    } catch (err: unknown) {
      this.toast.error(
        extractCodeExplorerError(err, 'Sofort-Fix konnte nicht gestartet werden.'),
      );
    } finally {
      this.fixingTodoKey.set('');
    }
  }

  // --- Tab 3: Entwickler Prompt-Bibliothek ---

  async runPowerPrompt(item: DevPowerPrompt): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.runningPromptId.set(item.id);
    try {
      const fullPrompt = buildPowerPromptText(item, this.promptFocus());
      const target = this.promptTarget();

      if (target === '__pipeline__' && this.layers().length > 0) {
        const startLayer =
          this.pipelineStartLayer() ||
          this.layers().find((l) => l.role === 'backend')?.id ||
          this.layers()[0].id;
        const res = await this.api.startPipeline(ws.id, {
          startLayer,
          ticket: fullPrompt,
          autoRetry: true,
          useWorktrees: true,
        });
        this.state.upsertPipelineRun(res.run);
        this.toast.success(`Pipeline ${res.run.id} für „${item.title}“ gestartet.`);
        await this.router.navigateByUrl('/pipelines');
        return;
      }

      const layerId = target === '__workspace__' ? '' : target;
      await this.dispatchToAgent(ws, layerId, item.mode, fullPrompt);
      this.toast.success(`Power-Prompt „${item.title}“ gestartet.`);
      await this.router.navigateByUrl('/mission-control');
    } catch (err: unknown) {
      this.toast.error(extractCodeExplorerError(err, 'Prompt konnte nicht gestartet werden.'));
    } finally {
      this.runningPromptId.set('');
    }
  }

  // --- Helpers ---

  private async dispatchToAgent(
    ws: Workspace,
    layerId: string,
    mode: string,
    prompt: string,
  ): Promise<void> {
    const provider = this.state.activeProvider();
    if (layerId && hasWorkspaceLayer(ws, layerId)) {
      await this.api.runLayerJob(ws.id, layerId, { provider, mode, prompt });
    } else {
      await this.api.runJob(ws.id, { provider, mode, prompt });
    }
    await this.state.refreshWorkspaces();
  }
}
