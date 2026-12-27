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
import { Router, RouterLink } from '@angular/router';
import { ZBadgeStatus, ZButton, ZIcon, ZPageHeader, ZToast } from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import {
  AgentBriefReport,
  ContextPressure,
  DetectedSolutionGroup,
  DoctorReport,
  HandoffRecord,
  LayerAuditEntry,
  LayerConfig,
  PipelineRun,
  ProjectTask,
  QualityCheckResult,
  QualityReport,
  Workspace,
  WorkspaceAuditReport,
  WorkspaceBundle,
  WorkspaceBundleImportResult,
  WorkspaceOptimizeReport,
} from '../../core/models';
import { SelfDevApiService } from '../../core/selfdev-api.service';
import { SelfDevStatus } from '../../core/selfdev.models';
import { WorkstationStateService } from '../../core/stream.service';
import { copyToClipboard } from '../../core/utils/clipboard.util';
import { extractError } from '../../core/utils/error.util';
import { CockpitBlueprintComponent } from './cockpit-blueprint.component';
import { CockpitDiagnosticsComponent } from './cockpit-diagnostics.component';
import { CockpitHeroComponent } from './cockpit-hero.component';
import { CockpitIntelligenceComponent } from './cockpit-intelligence.component';
import { CockpitQualityComponent } from './cockpit-quality.component';
import { CockpitQuickLauncherComponent } from './cockpit-quick-launcher.component';
import { CockpitReadinessMatrixComponent } from './cockpit-readiness-matrix.component';
import { CockpitSpecialistsComponent } from './cockpit-specialists.component';
import {
  CLI_COMMANDS,
  COMPACT_NAV_TILES,
  CockpitQuickMode,
  DAILY_LOOP_STEPS,
  SPECIALIST_AUDITS,
  SetupGap,
  SpecialistShortcut,
  blueprintDownloadFilename,
  buildExpressSolutionLayers,
  computeSetupGaps,
  defaultQuickLayerId,
  detectMCPTargetClients,
  diagnosticsBadgeStatus,
  diagnosticsCollapsedSummary,
  diagnosticsHeaderSummary,
  doctorIssueCount,
  doctorPillLabel,
  doctorPillStatus,
  filterActivePipelineRuns,
  formatAgentBriefSummary,
  formatCurrencyUsd,
  formatDurationSec,
  formatHeaderSubtitle,
  formatNumber,
  formatPressureSub,
  formatReadinessSub,
  formatTasksSub,
  isCockpitQuickMode,
  isOrchestratorLayer,
  needsSteuererHub,
  parseBlueprintBundleJson,
  parseQuickTaskInput,
  pressureBadgeStatus,
  qualityDisclosureSummary,
  quickComposerPlaceholder,
  quickSubmitIcon,
  quickSubmitLabel,
  quickTargetHint,
  slugifyFilename,
} from './cockpit-ui.util';
import { CockpitWelcomeComponent } from './cockpit-welcome.component';

@Component({
  selector: 'app-cockpit',
  imports: [
    RouterLink,
    ZPageHeader,
    ZButton,
    ZIcon,
    CockpitWelcomeComponent,
    CockpitHeroComponent,
    CockpitQuickLauncherComponent,
    CockpitSpecialistsComponent,
    CockpitIntelligenceComponent,
    CockpitReadinessMatrixComponent,
    CockpitDiagnosticsComponent,
    CockpitQualityComponent,
    CockpitBlueprintComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './cockpit.component.html',
  styleUrl: './cockpit.component.css',
})
export class CockpitComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly selfDevApi = inject(SelfDevApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);

  readonly specialistAudits = SPECIALIST_AUDITS;
  readonly compactNavTiles = COMPACT_NAV_TILES;
  readonly dailyLoopSteps = DAILY_LOOP_STEPS;
  readonly cliCommands = CLI_COMMANDS;
  readonly pressureBadgeStatus = pressureBadgeStatus;

  readonly doctorReport = signal<DoctorReport | null>(null);
  readonly selfDevStatus = signal<SelfDevStatus | null>(null);
  readonly startingSelfDevStack = signal<boolean>(false);
  readonly startingSelfDevVerify = signal<boolean>(false);
  readonly auditAll = signal<WorkspaceAuditReport | null>(null);
  readonly pressure = signal<ContextPressure | null>(null);
  readonly tasks = signal<ProjectTask[]>([]);
  readonly fetchedPipelines = signal<PipelineRun[]>([]);
  readonly qualityReport = signal<QualityReport | null>(null);
  readonly agentBrief = signal<AgentBriefReport | null>(null);
  readonly lastOptimizeResult = signal<WorkspaceOptimizeReport | null>(null);
  readonly lastHandoff = signal<HandoffRecord | null>(null);

  // Inline Quick-Action Composer state
  readonly quickMode = signal<CockpitQuickMode>('pipeline');
  readonly quickLayerId = signal<string>('');
  readonly quickInput = signal<string>('');
  readonly submittingQuick = signal<boolean>(false);
  readonly quickError = signal<string>('');

  readonly loadingDashboard = signal<boolean>(false);
  readonly loadingBrief = signal<boolean>(false);
  readonly buildingGraph = signal<boolean>(false);
  readonly briefError = signal<string>('');
  readonly briefCopied = signal<boolean>(false);
  readonly launchingSpecialistId = signal<string>('');
  readonly optimizingAll = signal<boolean>(false);
  readonly optimizingLayerId = signal<string>('');
  readonly creatingHandoff = signal<boolean>(false);
  readonly runningQuality = signal<boolean>(false);
  readonly autofixingCheckId = signal<string>('');
  readonly auditError = signal<string>('');
  readonly qualityError = signal<string>('');
  readonly expandedQualityChecks = signal<Record<string, boolean>>({});
  readonly showAgentBrief = signal<boolean>(false);
  readonly showDiagnostics = signal<boolean>(false);
  readonly qualityDisclosureOpen = signal<boolean>(false);
  readonly blueprintDisclosureOpen = signal<boolean>(false);
  readonly cliDisclosureOpen = signal<boolean>(false);
  readonly copiedCommand = signal<string>('');

  // Express Onboarding & Setup Readiness state
  readonly welcomeGroups = signal<DetectedSolutionGroup[]>([]);
  readonly expressSettingUp = signal<string>('');
  readonly dismissedSetupStrip = signal<boolean>(false);
  readonly autoCompletingSetup = signal<boolean>(false);

  // Team-Blueprint (Export & Import) state
  readonly exportingBlueprint = signal<boolean>(false);
  readonly exportedBundle = signal<WorkspaceBundle | null>(null);
  readonly exportedBlueprintJson = signal<string>('');
  readonly exportPreviewOpen = signal<boolean>(false);
  readonly blueprintExportError = signal<string>('');

  readonly importJsonText = signal<string>('');
  readonly importFileName = signal<string>('');
  readonly importPolicy = signal<boolean>(true);
  readonly importMemory = signal<boolean>(true);
  readonly importServices = signal<boolean>(true);
  readonly importApiRequests = signal<boolean>(true);
  readonly importingBlueprint = signal<boolean>(false);
  readonly importingDryRun = signal<boolean>(true);
  readonly blueprintImportError = signal<string>('');
  readonly importResult = signal<WorkspaceBundleImportResult | null>(null);

  private loadSeq = 0;
  private copiedResetTimer: ReturnType<typeof setTimeout> | null = null;
  private briefCopyTimer: ReturnType<typeof setTimeout> | null = null;
  private lastWorkspaceId: string | null = null;

  readonly workspaceLayers = computed<LayerConfig[]>(
    () => this.state.selectedWorkspace()?.layers ?? [],
  );

  readonly doctorIssueCount = computed<number>(() => doctorIssueCount(this.doctorReport()));
  readonly doctorPillStatus = computed<ZBadgeStatus>(() => doctorPillStatus(this.doctorReport()));
  readonly doctorPillLabel = computed<string>(() => doctorPillLabel(this.doctorReport()));

  readonly isQuickHubSelected = computed<boolean>(() => {
    const id = this.quickLayerId();
    if (!id) return false;
    const found = this.workspaceLayers().find((l) => l.id === id);
    return found ? isOrchestratorLayer(found) : false;
  });

  readonly canSubmitQuick = computed<boolean>(() => {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.submittingQuick()) return false;
    if (!this.quickInput().trim()) return false;
    if (this.quickMode() === 'pipeline') {
      return Boolean(this.quickLayerId().trim());
    }
    return true;
  });

  readonly quickComposerPlaceholder = computed<string>(() =>
    quickComposerPlaceholder(this.quickMode(), this.isQuickHubSelected()),
  );
  readonly quickSubmitLabel = computed<string>(() => quickSubmitLabel(this.quickMode()));
  readonly quickSubmitIcon = computed<string>(() => quickSubmitIcon(this.quickMode()));
  readonly quickTargetHint = computed<string>(() => {
    const layer = this.workspaceLayers().find((l) => l.id === this.quickLayerId());
    return quickTargetHint(this.quickMode(), layer, this.state.selectedWorkspace()?.name ?? '');
  });

  readonly activeRunningPipelines = computed<PipelineRun[]>(() =>
    filterActivePipelineRuns(this.fetchedPipelines(), this.state.activePipelineRuns()),
  );

  readonly qualityDisclosureSummary = computed<string>(() =>
    qualityDisclosureSummary(this.qualityReport()),
  );
  readonly agentBriefSummary = computed<string>(() =>
    formatAgentBriefSummary(this.agentBrief(), this.loadingBrief()),
  );
  readonly diagnosticsBadgeStatus = computed<ZBadgeStatus>(() =>
    diagnosticsBadgeStatus(this.qualityReport(), this.doctorReport()),
  );
  readonly diagnosticsHeaderSummary = computed<string>(() =>
    diagnosticsHeaderSummary(this.qualityReport(), this.doctorReport()),
  );
  readonly diagnosticsCollapsedSummary = computed<string>(() =>
    diagnosticsCollapsedSummary(this.qualityReport()),
  );

  readonly needsSteuererHubHint = computed<boolean>(() =>
    needsSteuererHub(this.state.selectedWorkspace()),
  );
  readonly setupGaps = computed<SetupGap[]>(() =>
    computeSetupGaps(
      this.state.selectedWorkspace(),
      this.auditAll(),
      this.needsSteuererHubHint(),
    ),
  );
  readonly headerSubtitle = computed<string>(() =>
    formatHeaderSubtitle(this.state.selectedWorkspace(), this.auditAll()),
  );
  readonly blueprintDownloadFilename = computed<string>(() =>
    blueprintDownloadFilename(this.state.selectedWorkspace()?.name),
  );

  readonly canRunBlueprintImport = computed<boolean>(() => {
    const hasJson = this.importJsonText().trim().length > 0;
    const anySection =
      this.importPolicy() ||
      this.importMemory() ||
      this.importServices() ||
      this.importApiRequests();
    return Boolean(this.state.selectedWorkspace()) && hasJson && anySection;
  });

  readonly openTasksCount = computed<number>(
    () => this.tasks().filter((t) => t.status !== 'done').length,
  );
  readonly inProgressTasksCount = computed<number>(
    () => this.tasks().filter((t) => t.status === 'in_progress').length,
  );
  readonly showReadinessBanner = computed<boolean>(() => {
    const a = this.auditAll();
    return a !== null && a.averageScore < 80;
  });
  readonly readinessSub = computed<string>(() =>
    formatReadinessSub(this.auditAll(), this.loadingDashboard()),
  );
  readonly pressureSub = computed<string>(() =>
    formatPressureSub(this.pressure(), this.loadingDashboard()),
  );
  readonly tasksSub = computed<string>(() => formatTasksSub(this.tasks()));

  readonly todayTokensDisplay = computed<string>(() =>
    formatNumber(this.state.usageSummary()?.todayTokens ?? 0),
  );
  readonly todayTokensSub = computed<string>(() => {
    const summary = this.state.usageSummary();
    const top = summary?.byPurpose?.[0];
    if (top) {
      return `${top.label} · ${Math.round(top.sharePct)}\u00a0%`;
    }
    const cost = summary?.todayCostUsd ?? 0;
    if (cost > 0) {
      return `Heute $${formatCurrencyUsd(cost)}`;
    }
    return 'Noch keine Token-Läufe heute';
  });

  constructor() {
    void this.loadSystemDoctor();

    this.destroyRef.onDestroy(() => {
      if (this.copiedResetTimer) {
        clearTimeout(this.copiedResetTimer);
        this.copiedResetTimer = null;
      }
      if (this.briefCopyTimer) {
        clearTimeout(this.briefCopyTimer);
        this.briefCopyTimer = null;
      }
    });

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      untracked(() => {
        this.onWorkspaceChanged(wsId);
      });
    });

    effect(() => {
      const layers = this.workspaceLayers();
      untracked(() => {
        const current = this.quickLayerId();
        if (current && !layers.some((l) => l.id === current)) {
          this.quickLayerId.set(defaultQuickLayerId(layers));
        } else if (!current && this.quickMode() === 'pipeline' && layers.length > 0) {
          this.quickLayerId.set(defaultQuickLayerId(layers));
        }
      });
    });
  }

  private syncQuickLauncherForWorkspace(ws: Workspace | null): void {
    const layers = ws?.layers ?? [];
    this.quickError.set('');
    if (layers.length > 0) {
      this.quickMode.set('pipeline');
      this.quickLayerId.set(defaultQuickLayerId(layers));
    } else {
      this.quickMode.set('prompt');
      this.quickLayerId.set('');
    }
  }

  onQuickModeChange(value: string): void {
    if (!isCockpitQuickMode(value)) return;
    this.quickMode.set(value);
    this.quickError.set('');
    const layers = this.workspaceLayers();
    if (value === 'pipeline' && !this.quickLayerId() && layers.length > 0) {
      this.quickLayerId.set(defaultQuickLayerId(layers));
    } else if (value === 'prompt' && !this.quickLayerId() && layers.length > 0) {
      const hub = layers.find((l) => isOrchestratorLayer(l));
      if (hub) {
        this.quickLayerId.set(hub.id);
      }
    }
  }

  async submitQuickAction(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const text = this.quickInput().trim();
    if (!ws || !text || this.submittingQuick()) return;

    const mode = this.quickMode();
    const layerId = this.quickLayerId().trim();

    this.submittingQuick.set(true);
    this.quickError.set('');
    try {
      if (mode === 'pipeline') {
        if (!layerId) {
          this.quickError.set('Bitte zuerst einen Start-Layer auswählen.');
          return;
        }
        const selectedLayer = this.workspaceLayers().find((l) => l.id === layerId);
        const isHub = selectedLayer ? isOrchestratorLayer(selectedLayer) : false;
        const res = await this.api.startPipeline(ws.id, {
          startLayer: layerId,
          ticket: text,
          autoRetry: true,
          useWorktrees: true,
          autoPlan: isHub,
        });
        if (res.run) {
          this.state.upsertPipelineRun(res.run);
          this.fetchedPipelines.update((list) => [
            res.run,
            ...list.filter((r) => r.id !== res.run.id),
          ]);
        }
        this.quickInput.set('');
        this.toast.success(
          isHub
            ? `Steuerer-Hub Pipeline ${res.run.id} gestartet!`
            : `Pipeline ${res.run.id} gestartet!`,
        );
        await this.router.navigateByUrl('/pipelines');
      } else if (mode === 'prompt') {
        const selectedLayer = layerId
          ? this.workspaceLayers().find((l) => l.id === layerId)
          : undefined;
        const provider = selectedLayer?.provider || ws.defaultProvider || this.state.activeProvider();
        if (selectedLayer) {
          await this.api.runLayerJob(ws.id, selectedLayer.id, {
            provider,
            mode: 'chat',
            prompt: text,
          });
          this.toast.success(`Auftrag an „${selectedLayer.name}“ gestartet.`);
        } else {
          await this.api.runPrompt(ws.id, {
            prompt: text,
            provider,
            mode: 'master',
          });
          this.toast.success(`Agent-Job in „${ws.name}“ gestartet.`);
        }
        this.quickInput.set('');
        void this.state.refreshWorkspaces();
        await this.router.navigateByUrl('/mission-control');
      } else {
        const { title, description } = parseQuickTaskInput(text);
        const created = await this.api.createTask(ws.id, {
          title,
          description,
          priority: 'medium',
          targetLayer: layerId || undefined,
        });
        if (created) {
          this.tasks.update((list) => [created, ...list.filter((t) => t.id !== created.id)]);
        }
        this.quickInput.set('');
        this.toast.success(`Task „${title}“ angelegt.`, {
          actionLabel: 'Zum Board',
          action: () => void this.router.navigateByUrl('/tasks'),
        });
      }
    } catch (err: unknown) {
      const msg = extractError(err, 'Schnellstart-Aktion fehlgeschlagen.');
      this.quickError.set(msg);
      this.toast.error(msg);
    } finally {
      this.submittingQuick.set(false);
    }
  }

  private async loadSystemDoctor(): Promise<void> {
    try {
      const report = await this.api.getSystemDoctor();
      this.doctorReport.set(report);
    } catch {
      // Non-blocking status pill: ignore transient doctor errors
    }
  }

  private onWorkspaceChanged(wsId: string): void {
    this.auditError.set('');
    this.qualityError.set('');
    this.briefError.set('');
    this.quickError.set('');
    this.lastOptimizeResult.set(null);
    this.lastHandoff.set(null);
    this.expandedQualityChecks.set({});
    this.showAgentBrief.set(false);
    this.showDiagnostics.set(false);
    this.qualityDisclosureOpen.set(false);
    this.exportedBundle.set(null);
    this.exportedBlueprintJson.set('');
    this.exportPreviewOpen.set(false);
    this.blueprintExportError.set('');
    this.blueprintImportError.set('');
    this.importResult.set(null);
    this.dismissedSetupStrip.set(false);
    this.fetchedPipelines.set([]);
    this.selfDevStatus.set(null);

    this.syncQuickLauncherForWorkspace(this.state.selectedWorkspace());

    if (!wsId) {
      this.loadSeq += 1;
      this.auditAll.set(null);
      this.pressure.set(null);
      this.tasks.set([]);
      this.qualityReport.set(null);
      this.agentBrief.set(null);
      void this.loadWelcomeDiscovery();
      return;
    }

    void this.loadWorkspaceCockpit(wsId);
  }

  private async loadWelcomeDiscovery(): Promise<void> {
    try {
      const res = await this.api.scanLocalRepos();
      this.welcomeGroups.set(res.solutionGroups ?? []);
    } catch {
      this.welcomeGroups.set([]);
    }
  }

  async quickSetupGroupFromWelcome(grp: DetectedSolutionGroup): Promise<void> {
    if (this.expressSettingUp()) return;
    this.expressSettingUp.set(grp.parentPath);
    try {
      const provs = this.state.providers();
      const preferred =
        provs.find((p) => p.id === 'antigravity' && p.found)?.id ??
        provs.find((p) => p.found)?.id ??
        this.state.activeProvider() ??
        'antigravity';
      const layers = buildExpressSolutionLayers(grp, preferred);

      const res = await this.api.createSolution({
        name: grp.name,
        group: 'Produkte',
        defaultProvider: preferred,
        setupHarnessAll: true,
        installRecommendedSubagents: true,
        layers,
      });
      const wsId = res.workspace.id;

      await Promise.allSettled([
        this.api.optimizeWorkspaceAll(wsId, { rebuildGraph: true, installGitHook: false }),
        this.api.applyEnvArch(wsId, {
          targetClients: detectMCPTargetClients(provs),
          buildCodeGraph: false,
          seedMemory: true,
          applyPolicyPreset: true,
        }),
      ]);

      await this.state.refreshWorkspaces();
      this.state.selectWorkspace(wsId);
      this.toast.success(
        `Steuerer-Hub „${grp.name}“ (${grp.repos.length} Repos) komplett eingerichtet!`,
      );
      await this.router.navigateByUrl('/pipelines');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Express-Setup fehlgeschlagen.'));
    } finally {
      this.expressSettingUp.set('');
    }
  }

  async quickAutoCompleteSetup(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.autoCompletingSetup()) return;
    this.autoCompletingSetup.set(true);
    try {
      await Promise.allSettled([
        this.api.optimizeWorkspaceAll(ws.id, { rebuildGraph: true, installGitHook: false }),
        this.api.applyEnvArch(ws.id, {
          targetClients: detectMCPTargetClients(this.state.providers()),
          buildCodeGraph: false,
          seedMemory: true,
          applyPolicyPreset: true,
        }),
        this.api.installSubagentTemplates(ws.id, { templateIds: ['recommended'], overwrite: false }),
      ]);
      await this.refreshCockpit();
      this.toast.success(
        'Komplett-Setup abgeschlossen: .agent/, CodeGraph, MCP-Clients & Spezialisten bereit.',
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Komplett-Setup fehlgeschlagen.'));
    } finally {
      this.autoCompletingSetup.set(false);
    }
  }

  async refreshCockpit(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    await Promise.all([
      this.state.refreshWorkspaces(),
      this.state.refreshTelemetry(),
      this.loadSystemDoctor(),
      ws ? this.loadWorkspaceCockpit(ws.id) : this.loadWelcomeDiscovery(),
    ]);
  }

  private async loadWorkspaceCockpit(workspaceId: string): Promise<void> {
    const seq = ++this.loadSeq;
    this.loadingDashboard.set(true);
    this.loadingBrief.set(true);
    this.auditError.set('');
    this.briefError.set('');

    void this.loadSelfDevStatus(workspaceId, seq);

    const [auditRes, pressureRes, tasksRes, qualityRes, briefRes, pipeRes] =
      await Promise.allSettled([
        this.api.auditWorkspaceAll(workspaceId),
        this.api.getContextPressure(workspaceId),
        this.api.listTasks(workspaceId),
        this.api.getLatestQuality(workspaceId),
        this.api.getGraphBrief(workspaceId, { maxTokens: 800 }),
        this.api.listPipelineRuns(workspaceId),
      ]);

    if (seq !== this.loadSeq) {
      return;
    }

    if (auditRes.status === 'fulfilled') {
      this.auditAll.set(auditRes.value);
    } else {
      this.auditAll.set(null);
      this.auditError.set(
        extractError(auditRes.reason, 'Multi-Repo AI-Readiness konnte nicht geladen werden.'),
      );
    }

    this.pressure.set(pressureRes.status === 'fulfilled' ? pressureRes.value : null);
    this.tasks.set(tasksRes.status === 'fulfilled' ? (tasksRes.value.tasks ?? []) : []);

    if (qualityRes.status === 'fulfilled') {
      this.applyQualityReport(qualityRes.value.report ?? null);
    } else {
      this.qualityReport.set(null);
    }

    if (briefRes.status === 'fulfilled') {
      this.agentBrief.set(briefRes.value);
    } else {
      this.agentBrief.set(null);
      this.briefError.set(
        extractError(briefRes.reason, 'Noch kein Code Knowledge Graph für diesen Workspace vorhanden.'),
      );
    }

    this.fetchedPipelines.set(pipeRes.status === 'fulfilled' ? (pipeRes.value.runs ?? []) : []);
    this.loadingBrief.set(false);
    this.loadingDashboard.set(false);
  }

  private async loadSelfDevStatus(workspaceId: string, seq: number): Promise<void> {
    try {
      const status = await this.selfDevApi.getStatus(workspaceId);
      if (seq !== this.loadSeq) return;
      this.selfDevStatus.set(status);
    } catch {
      if (seq !== this.loadSeq) return;
      this.selfDevStatus.set(null);
    }
  }

  async startSelfDevStackFromCockpit(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.startingSelfDevStack()) return;

    this.startingSelfDevStack.set(true);
    try {
      const res = await this.selfDevApi.startDevStack(ws.id);
      if (res.status) {
        this.selfDevStatus.set(res.status);
      }
      const started = res.started ?? [];
      this.toast.success(
        started.length > 0
          ? `Dev-Stack gestartet: ${started.join(', ')}`
          : 'Isolierter Dev-Stack (:3334 / :4200) läuft bereits.',
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Dev-Stack konnte nicht gestartet werden.'));
    } finally {
      this.startingSelfDevStack.set(false);
    }
  }

  async startSelfDevVerifyFromCockpit(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.startingSelfDevVerify()) return;

    this.startingSelfDevVerify.set(true);
    try {
      await this.selfDevApi.startVerify(ws.id, { withBrowser: false });
      this.toast.info('6-Gate Verifikation gestartet — öffne Self-Improvement Studio.');
      await this.router.navigateByUrl('/self-dev');
    } catch (err: unknown) {
      this.toast.error(extractError(err, '6-Gate Verifikation konnte nicht gestartet werden.'));
    } finally {
      this.startingSelfDevVerify.set(false);
    }
  }

  async refreshAgentBrief(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.loadingBrief()) return;

    this.loadingBrief.set(true);
    this.briefError.set('');
    try {
      const brief = await this.api.getGraphBrief(ws.id, { maxTokens: 800 });
      this.agentBrief.set(brief);
    } catch (err: unknown) {
      this.agentBrief.set(null);
      this.briefError.set(extractError(err, 'Agent Brief konnte nicht geladen werden.'));
    } finally {
      this.loadingBrief.set(false);
    }
  }

  async buildGraphForBrief(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.buildingGraph()) return;

    this.buildingGraph.set(true);
    this.briefError.set('');
    try {
      await this.api.buildCodeGraph(ws.id);
      await this.refreshAgentBrief();
      this.toast.success('Code Knowledge Graph & Agent Brief erstellt.');
    } catch (err: unknown) {
      const msg = extractError(err, 'Code Knowledge Graph konnte nicht gebaut werden.');
      this.briefError.set(msg);
      this.toast.error(msg);
    } finally {
      this.buildingGraph.set(false);
    }
  }

  async copyAgentBrief(): Promise<void> {
    const md = this.agentBrief()?.briefMarkdown;
    if (!md) return;
    const ok = await copyToClipboard(md);
    if (!ok) {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
      return;
    }
    this.briefCopied.set(true);
    if (this.briefCopyTimer) {
      clearTimeout(this.briefCopyTimer);
    }
    this.briefCopyTimer = setTimeout(() => {
      this.briefCopyTimer = null;
      this.briefCopied.set(false);
    }, 2000);
    this.toast.success('Agent Brief (Markdown) in die Zwischenablage kopiert.');
  }

  async launchSpecialistAudit(spec: SpecialistShortcut): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.launchingSpecialistId()) return;

    this.launchingSpecialistId.set(spec.id);
    try {
      try {
        await this.api.installSubagentTemplates(ws.id, {
          templateId: spec.id,
          overwrite: false,
        });
      } catch {
        // Already installed (409) or workspace already has a customized persona — proceed to spawn.
      }

      await this.api.spawnSubagent(ws.id, {
        subagent: spec.id,
        prompt: spec.defaultPrompt,
        access: 'read-only',
      });
      this.toast.success(`${spec.title} gestartet — öffne Subagent-Studio.`);
      void this.state.refreshWorkspaces();
      await this.router.navigate(['/agents'], { queryParams: { tab: 'swarm', agent: spec.id } });
    } catch (err: unknown) {
      this.toast.error(extractError(err, `${spec.title} konnte nicht gestartet werden.`));
    } finally {
      this.launchingSpecialistId.set('');
    }
  }

  private applyQualityReport(report: QualityReport | null, autoExpand = false): void {
    this.qualityReport.set(report);
    this.expandedQualityChecks.set({});
    if (report && autoExpand) {
      this.showDiagnostics.set(true);
      this.qualityDisclosureOpen.set(true);
    }
  }

  async runQualityChecks(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.runningQuality()) return;

    this.showDiagnostics.set(true);
    this.qualityDisclosureOpen.set(true);
    this.runningQuality.set(true);
    this.qualityError.set('');
    try {
      const res = await this.api.runQualityChecks(ws.id);
      this.applyQualityReport(res.report, true);
      if (res.report.passed) {
        this.toast.success(
          `Alle ${res.report.passedChecks}/${res.report.totalChecks} Checks bestanden (${formatDurationSec(res.report.durationSec)}).`,
        );
      } else {
        this.toast.error(
          `${res.report.failedChecks} von ${res.report.totalChecks} Checks fehlgeschlagen.`,
        );
      }
    } catch (err: unknown) {
      const msg = extractError(err, 'Qualitäts-Checks konnten nicht ausgeführt werden.');
      this.qualityError.set(msg);
      this.toast.error(msg);
    } finally {
      this.runningQuality.set(false);
    }
  }

  async autofixCheck(check: QualityCheckResult): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.autofixingCheckId()) return;

    this.autofixingCheckId.set(check.id);
    try {
      await this.api.autofixQualityCheck(ws.id, {
        checkId: check.id,
        layerId: check.layerId,
      });
      this.toast.success(
        `KI-Autofix für „${check.layerName} · ${check.name}“ gestartet — weiter zur Mission Control.`,
      );
      void this.state.refreshWorkspaces();
      await this.router.navigateByUrl('/mission-control');
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `KI-Autofix für „${check.name}“ konnte nicht gestartet werden.`),
      );
    } finally {
      this.autofixingCheckId.set('');
    }
  }

  setQualityCheckOpen(checkId: string, open: boolean): void {
    this.expandedQualityChecks.update((prev) => ({ ...prev, [checkId]: open }));
  }

  async optimizeAll(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.optimizingAll()) return;

    this.optimizingAll.set(true);
    this.auditError.set('');
    try {
      const report = await this.api.optimizeWorkspaceAll(ws.id, {
        rebuildGraph: true,
      });
      this.lastOptimizeResult.set(report);
      const delta = report.averageScoreAfter - report.averageScoreBefore;
      const deltaText = delta > 0 ? ` (+${delta} Punkte)` : '';
      this.toast.success(
        `Alle Repos optimiert: ${report.averageScoreAfter}\u00a0% (Note ${report.gradeAfter})${deltaText}`,
      );
      await this.loadWorkspaceCockpit(ws.id);
      void this.state.refreshWorkspaces();
    } catch (err: unknown) {
      const msg = extractError(err, 'Multi-Repo-Optimierung fehlgeschlagen.');
      this.auditError.set(msg);
      this.toast.error(msg);
    } finally {
      this.optimizingAll.set(false);
    }
  }

  async optimizeLayer(entry: LayerAuditEntry): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.optimizingLayerId()) return;

    const hasExplicitLayer = Boolean(ws.layers?.some((l) => l.id === entry.layerId));
    this.optimizingLayerId.set(entry.layerId);
    try {
      const res = await this.api.optimizeRepo(ws.id, {
        layer: hasExplicitLayer ? entry.layerId : undefined,
        rebuildGraph: true,
      });
      this.toast.success(
        `${entry.layerName} optimiert: ${res.audit.score}\u00a0% (Note ${res.audit.grade})`,
      );
      await this.loadWorkspaceCockpit(ws.id);
      void this.state.refreshWorkspaces();
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `${entry.layerName} konnte nicht optimiert werden.`),
      );
    } finally {
      this.optimizingLayerId.set('');
    }
  }

  async quickHandoff(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.creatingHandoff()) return;

    const trigger = this.pressure()?.recommendHandoff ? 'context_threshold' : 'manual';
    this.creatingHandoff.set(true);
    try {
      const res = await this.api.createHandoff(ws.id, { trigger });
      this.lastHandoff.set(res.handoff);
      this.toast.success(
        `Handoff erstellt (~${formatNumber(res.handoff.savedTokensEstimate)} Tokens eingespart)`,
      );
      await this.loadWorkspaceCockpit(ws.id);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Handoff konnte nicht erstellt werden.'));
    } finally {
      this.creatingHandoff.set(false);
    }
  }

  async copyCliCommand(command: string): Promise<void> {
    const ok = await copyToClipboard(command);
    if (!ok) {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
      return;
    }
    this.copiedCommand.set(command);
    if (this.copiedResetTimer) {
      clearTimeout(this.copiedResetTimer);
    }
    this.copiedResetTimer = setTimeout(() => {
      this.copiedResetTimer = null;
      if (this.copiedCommand() === command) {
        this.copiedCommand.set('');
      }
    }, 2000);
    this.toast.success(`Befehl „${command}“ kopiert`);
  }

  async exportBlueprint(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.exportingBlueprint()) return;

    this.exportingBlueprint.set(true);
    this.blueprintExportError.set('');
    try {
      const bundle = await this.api.exportWorkspaceSnapshot(ws.id);
      const prettyJson = JSON.stringify(bundle, null, 2);
      this.exportedBundle.set(bundle);
      this.exportedBlueprintJson.set(prettyJson);
      this.exportPreviewOpen.set(false);

      const filename = `${slugifyFilename(bundle.workspaceName || ws.name)}-blueprint.json`;
      const blob = new Blob([prettyJson], { type: 'application/json;charset=utf-8' });
      const blobUrl = URL.createObjectURL(blob);
      const anchor = document.createElement('a');
      anchor.href = blobUrl;
      anchor.download = filename;
      anchor.rel = 'noopener';
      document.body.appendChild(anchor);
      anchor.click();
      document.body.removeChild(anchor);
      setTimeout(() => URL.revokeObjectURL(blobUrl), 1000);

      this.toast.success(`Secret-freies Team-Blueprint „${filename}“ heruntergeladen.`);
    } catch (err: unknown) {
      const msg = extractError(err, 'Team-Blueprint konnte nicht exportiert werden.');
      this.blueprintExportError.set(msg);
      this.toast.error(msg);
    } finally {
      this.exportingBlueprint.set(false);
    }
  }

  async copyExportedBlueprint(): Promise<void> {
    const json = this.exportedBlueprintJson();
    if (!json) return;
    const ok = await copyToClipboard(json);
    if (ok) {
      this.toast.success('Team-Blueprint JSON in die Zwischenablage kopiert.');
    } else {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  onBlueprintFileChosen(file: File): void {
    this.importFileName.set(file.name);
    this.blueprintImportError.set('');
    this.importResult.set(null);

    const reader = new FileReader();
    reader.onload = () => {
      const content = typeof reader.result === 'string' ? reader.result : '';
      this.importJsonText.set(content);
      this.toast.info(`Datei „${file.name}“ geladen — bereit für Trockenlauf oder Import.`);
    };
    reader.onerror = () => {
      this.blueprintImportError.set(`Datei „${file.name}“ konnte nicht gelesen werden.`);
    };
    reader.readAsText(file);
  }

  onImportJsonTextChange(value: string): void {
    this.importJsonText.set(value);
    if (!value.trim()) {
      this.importFileName.set('');
    }
    this.blueprintImportError.set('');
  }

  clearBlueprintImport(): void {
    this.importJsonText.set('');
    this.importFileName.set('');
    this.blueprintImportError.set('');
    this.importResult.set(null);
  }

  async runBlueprintImport(dryRun: boolean): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.importingBlueprint()) return;

    const parsed = parseBlueprintBundleJson(this.importJsonText());
    if ('error' in parsed) {
      this.blueprintImportError.set(parsed.error);
      if (parsed.error.startsWith('JSON konnte nicht geparst werden:')) {
        this.toast.error('Ungültiges Team-Blueprint JSON.');
      }
      return;
    }

    this.importingBlueprint.set(true);
    this.importingDryRun.set(dryRun);
    this.blueprintImportError.set('');
    try {
      const result = await this.api.importWorkspaceSnapshot(ws.id, {
        bundle: parsed.bundle,
        importPolicy: this.importPolicy(),
        importMemory: this.importMemory(),
        importServices: this.importServices(),
        importApiRequests: this.importApiRequests(),
        dryRun,
      });
      this.importResult.set(result);
      if (dryRun) {
        this.toast.info(result.message || 'Trockenlauf abgeschlossen — prüfe die Vorschau.');
      } else {
        this.toast.success(result.message || 'Team-Blueprint erfolgreich importiert.');
        await this.refreshCockpit();
      }
    } catch (err: unknown) {
      const msg = extractError(
        err,
        dryRun
          ? 'Trockenlauf für Team-Blueprint fehlgeschlagen.'
          : 'Import des Team-Blueprints fehlgeschlagen.',
      );
      this.blueprintImportError.set(msg);
      this.toast.error(msg);
    } finally {
      this.importingBlueprint.set(false);
    }
  }
}
