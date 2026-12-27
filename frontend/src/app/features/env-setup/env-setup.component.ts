import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import {
  ZAlert,
  ZButton,
  ZEmptyAction,
  ZEmptyState,
  ZIcon,
  ZPageHeader,
  ZPanel,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  AgentMigrationResult,
  DetectedTech,
  EnvArchAnalyzeResult,
  EnvArchApplyRequest,
  EnvArchApplyResult,
  EnvStackPreset,
  LayerProfile,
  MCPClientTarget,
  MCPInfo,
  MCPProbeResult,
  MCPServerSpec,
  MCPToolCallResult,
  MCPToolInfo,
  ModelOption,
  PlannedFile,
  ProviderStatus,
} from '../../core/models';
import { EnvSetupExecuteStepComponent } from './env-setup-execute-step.component';
import { EnvSetupMcpStepComponent } from './env-setup-mcp-step.component';
import { EnvSetupMcpToolsPanelComponent } from './env-setup-mcp-tools-panel.component';
import { EnvSetupMigrationPanelComponent } from './env-setup-migration-panel.component';
import { EnvSetupPreviewStepComponent } from './env-setup-preview-step.component';
import { EnvSetupStackStepComponent } from './env-setup-stack-step.component';
import {
  extractEnvSetupError,
  formatNumberDe,
  getDefaultToolArgs,
  mergeAllMcps,
  mergePreviewFiles,
  normalizeAgentMigrationResult,
  parsePlaygroundArgsJson,
  resolveAntigravityDefaultModel,
  resolveModelOptions,
  toggleIdInList,
} from './env-setup-ui.util';

@Component({
  selector: 'app-env-setup',
  standalone: true,
  imports: [
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZButton,
    ZAlert,
    ZEmptyState,
    ZEmptyAction,
    ZIcon,
    EnvSetupMigrationPanelComponent,
    EnvSetupStackStepComponent,
    EnvSetupMcpStepComponent,
    EnvSetupPreviewStepComponent,
    EnvSetupExecuteStepComponent,
    EnvSetupMcpToolsPanelComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './env-setup.component.html',
  styleUrl: './env-setup.component.css',
})
export class EnvSetupComponent {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);
  readonly state = inject(WorkstationStateService);

  // Step 1: Stack & Analysis State
  readonly analyzing = signal(false);
  readonly analyzeError = signal('');
  readonly analyzeResult = signal<EnvArchAnalyzeResult | null>(null);
  readonly selectedStacks = signal<string[]>([]);
  readonly projectHint = signal('');
  readonly devServerUrl = signal('');
  private devUrlTouched = false;

  // Step 2: MCP Servers & Clients State
  readonly selectedMcpIds = signal<string[]>([]);
  readonly customMcps = signal<MCPServerSpec[]>([]);
  readonly selectedClientIds = signal<string[]>([]);
  readonly loadingMcpPreview = signal(false);
  readonly mcpPreviewFiles = signal<PlannedFile[]>([]);

  // Step 3: Provisioning Options
  readonly buildCodeGraph = signal(true);
  readonly seedMemory = signal(true);
  readonly applyPolicyPreset = signal(true);
  readonly installGitHook = signal(false);

  // Step 4: Execution & AI Architect State
  readonly aiGoal = signal('');
  readonly aiProvider = signal('');
  readonly aiModel = signal('');
  readonly aiEffort = signal('high');
  readonly applying = signal(false);
  readonly launchingAI = signal(false);
  readonly applyError = signal('');
  readonly applyResult = signal<EnvArchApplyResult | null>(null);

  // .agent/ Auto-Migration State
  readonly migratingDryRun = signal(false);
  readonly migratingApply = signal(false);
  readonly migrationError = signal('');
  readonly migrationResult = signal<AgentMigrationResult | null>(null);

  // Live MCP Prober & Tool-Playground State
  readonly probingMcp = signal(false);
  readonly probeError = signal('');
  readonly probeResults = signal<MCPProbeResult[]>([]);
  readonly loadingMcpInfo = signal(false);
  readonly mcpInfo = signal<MCPInfo | null>(null);
  readonly selectedPlaygroundTool = signal('');
  readonly playgroundArgsJson = signal('{}');
  readonly runningPlaygroundTool = signal(false);
  readonly playgroundError = signal('');
  readonly playgroundResult = signal<MCPToolCallResult | null>(null);

  private lastWorkspaceId = '';
  private analyzeEpoch = 0;
  private mcpInfoEpoch = 0;
  private providerDefaultsInitialized = false;

  // Derived View Signals
  readonly detectedTechs = computed<DetectedTech[]>(
    () => this.analyzeResult()?.profile?.techs ?? [],
  );

  readonly profileLayers = computed<LayerProfile[]>(
    () => this.analyzeResult()?.profile?.layers ?? [],
  );

  readonly stackPresets = computed<EnvStackPreset[]>(
    () => this.analyzeResult()?.stackPresets ?? [],
  );

  readonly recommendedMcps = computed<MCPServerSpec[]>(
    () => this.analyzeResult()?.recommendedMcps ?? [],
  );

  readonly allMcps = computed<MCPServerSpec[]>(() =>
    mergeAllMcps(this.recommendedMcps(), this.customMcps()),
  );

  readonly availableClients = computed<MCPClientTarget[]>(
    () => this.analyzeResult()?.availableClients ?? [],
  );

  readonly recommendedRules = computed<string[]>(
    () => this.analyzeResult()?.recommendedRules ?? [],
  );

  readonly recommendedAgents = computed<string[]>(
    () => this.analyzeResult()?.recommendedAgents ?? [],
  );

  readonly allPreviewFiles = computed<PlannedFile[]>(() =>
    mergePreviewFiles(
      this.analyzeResult()?.plannedFiles ?? [],
      this.mcpPreviewFiles(),
    ),
  );

  readonly availableProviders = computed<ProviderStatus[]>(() =>
    this.state.providers(),
  );

  readonly probeOkCount = computed<number>(
    () => this.probeResults().filter((r) => r.ok).length,
  );

  readonly probeErrorCount = computed<number>(
    () => this.probeResults().filter((r) => !r.ok).length,
  );

  readonly mcpTools = computed<MCPToolInfo[]>(
    () => this.mcpInfo()?.tools ?? [],
  );

  readonly selectedPlaygroundToolInfo = computed<MCPToolInfo | null>(() => {
    const name = this.selectedPlaygroundTool();
    if (!name) return null;
    return this.mcpTools().find((t) => t.name === name) ?? null;
  });

  readonly activeModelOptions = computed<ModelOption[]>(() => {
    const selectedProv =
      this.aiProvider() ||
      this.state.selectedWorkspace()?.defaultProvider ||
      this.state.activeProvider();
    return resolveModelOptions(this.state.providers(), selectedProv);
  });

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const wsId = ws?.id ?? '';
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;

      untracked(() => {
        this.analyzeResult.set(null);
        this.analyzeError.set('');
        this.selectedStacks.set([]);
        this.projectHint.set('');
        this.devServerUrl.set('');
        this.devUrlTouched = false;
        this.selectedMcpIds.set([]);
        this.customMcps.set([]);
        this.selectedClientIds.set([]);
        this.mcpPreviewFiles.set([]);
        this.applyResult.set(null);
        this.applyError.set('');
        this.migrationResult.set(null);
        this.migrationError.set('');
        this.aiGoal.set('');
        this.probeResults.set([]);
        this.probeError.set('');
        this.playgroundResult.set(null);
        this.playgroundError.set('');

        if (ws) {
          void this.analyze(true);
          void this.loadMcpTools();
        }
      });
    });

    effect(() => {
      const providers = this.state.providers();
      if (this.providerDefaultsInitialized || providers.length === 0) return;

      untracked(() => {
        this.providerDefaultsInitialized = true;
        if (providers.some((p) => p.id === 'antigravity')) {
          this.aiProvider.set('antigravity');
          this.aiModel.set(resolveAntigravityDefaultModel(providers));
          this.aiEffort.set('high');
        }
      });
    });
  }

  // --- .agent/ Auto-Migration Actions ---

  async runAgentMigration(dryRun: boolean): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    if (dryRun) {
      this.migratingDryRun.set(true);
    } else {
      this.migratingApply.set(true);
    }
    this.migrationError.set('');

    try {
      const res = await this.api.migrateWorkspaceAgentDir(ws.id, {
        dryRun,
        includeClaude: true,
        removeEmptyLegacy: true,
      });
      if (this.state.selectedWorkspace()?.id !== ws.id) return;
      const normalized = normalizeAgentMigrationResult(res);
      this.migrationResult.set(normalized);
      if (dryRun) {
        this.toast.success(normalized.summary || 'Dry-Run Vorschau erstellt.');
      } else {
        await this.state.refreshWorkspaces();
        await this.analyze(true);
        this.toast.success(
          normalized.summary || 'Migration auf .agent/ abgeschlossen.',
        );
      }
    } catch (err: unknown) {
      if (this.state.selectedWorkspace()?.id !== ws.id) return;
      const msg = extractEnvSetupError(
        err,
        'Migration auf .agent/ fehlgeschlagen.',
      );
      this.migrationError.set(msg);
      this.toast.error(msg);
    } finally {
      if (dryRun) {
        this.migratingDryRun.set(false);
      } else {
        this.migratingApply.set(false);
      }
    }
  }

  // --- Step 1 Actions ---

  async analyze(isInitial = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const epoch = ++this.analyzeEpoch;
    this.analyzing.set(true);
    this.analyzeError.set('');

    const payload = isInitial
      ? {}
      : {
          projectHint: this.projectHint().trim() || undefined,
          selectedStacks:
            this.selectedStacks().length > 0
              ? this.selectedStacks()
              : undefined,
          devServerUrl: this.devServerUrl().trim() || undefined,
        };

    try {
      const res = await this.api.analyzeEnvArch(ws.id, payload);
      if (epoch !== this.analyzeEpoch) return;

      this.analyzeResult.set(res);
      this.mcpPreviewFiles.set([]);

      if (isInitial) {
        this.selectedStacks.set([...(res.profile?.selectedStacks ?? [])]);
        this.devServerUrl.set(res.profile?.devServerUrl ?? '');
        this.selectedMcpIds.set(
          (res.recommendedMcps ?? [])
            .filter((m) => m.selectedByDefault)
            .map((m) => m.id),
        );
        this.selectedClientIds.set(
          (res.availableClients ?? [])
            .filter((c) => c.safeDefault)
            .map((c) => c.id),
        );
      } else {
        if (!this.devUrlTouched && res.profile?.devServerUrl) {
          this.devServerUrl.set(res.profile.devServerUrl);
        }
        const defaultMcpIds = (res.recommendedMcps ?? [])
          .filter((m) => m.selectedByDefault)
          .map((m) => m.id);
        const customIds = this.customMcps().map((m) => m.id);
        this.selectedMcpIds.set(
          Array.from(new Set([...defaultMcpIds, ...customIds])),
        );

        if (this.selectedClientIds().length === 0) {
          this.selectedClientIds.set(
            (res.availableClients ?? [])
              .filter((c) => c.safeDefault)
              .map((c) => c.id),
          );
        }
      }
    } catch (err: unknown) {
      if (epoch !== this.analyzeEpoch) return;
      const msg = extractEnvSetupError(
        err,
        'Analyse des Projekts fehlgeschlagen.',
      );
      this.analyzeError.set(msg);
      this.toast.error(msg);
    } finally {
      if (epoch === this.analyzeEpoch) {
        this.analyzing.set(false);
      }
    }
  }

  toggleStack(stackId: string): void {
    this.selectedStacks.update((prev) => toggleIdInList(prev, stackId));
    void this.analyze(false);
  }

  clearSelectedStacks(): void {
    this.selectedStacks.set([]);
    void this.analyze(false);
  }

  clearHintAndReanalyze(): void {
    this.projectHint.set('');
    void this.analyze(false);
  }

  onDevServerUrlInput(value: string): void {
    this.devUrlTouched = true;
    this.devServerUrl.set(value);
  }

  // --- Step 2 Actions ---

  onMcpToggle(event: { id: string; checked: boolean }): void {
    this.selectedMcpIds.update((list) =>
      toggleIdInList(list, event.id, event.checked),
    );
  }

  onCustomMcpAdd(spec: MCPServerSpec): void {
    this.customMcps.update((list) => [...list, spec]);
    this.selectedMcpIds.update((list) => toggleIdInList(list, spec.id, true));
    this.toast.success(`Eigener MCP-Server „${spec.name}“ hinzugefügt.`);
  }

  onCustomMcpWarning(message: string): void {
    this.toast.warning(message);
  }

  removeCustomMcp(mcpId: string): void {
    this.customMcps.update((list) => list.filter((m) => m.id !== mcpId));
    this.selectedMcpIds.update((list) => list.filter((id) => id !== mcpId));
  }

  onClientToggle(event: { id: string; checked: boolean }): void {
    this.selectedClientIds.update((list) =>
      toggleIdInList(list, event.id, event.checked),
    );
  }

  async loadMcpPreview(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingMcpPreview.set(true);
    try {
      const res = await this.api.previewEnvArchMCP(ws.id, {
        selectedMcpIds: this.selectedMcpIds(),
        customMcps: this.customMcps().length > 0 ? this.customMcps() : undefined,
        targetClients: this.selectedClientIds(),
        selectedStacks:
          this.selectedStacks().length > 0 ? this.selectedStacks() : undefined,
        projectHint: this.projectHint().trim() || undefined,
      });
      const files = res.files ?? [];
      this.mcpPreviewFiles.set(files);
      this.toast.success(
        `MCP-Konfig-Vorschau geladen (${files.length} Dateien).`,
      );
    } catch (err: unknown) {
      this.toast.error(
        extractEnvSetupError(
          err,
          'MCP-Konfig-Vorschau konnte nicht geladen werden.',
        ),
      );
    } finally {
      this.loadingMcpPreview.set(false);
    }
  }

  // --- Step 4 Actions ---

  onProviderChange(providerId: string): void {
    this.aiProvider.set(providerId);
    if (providerId === 'antigravity') {
      this.aiModel.set(resolveAntigravityDefaultModel(this.state.providers()));
    } else {
      this.aiModel.set('');
    }
  }

  private buildApplyPayload(): EnvArchApplyRequest {
    return {
      projectHint: this.projectHint().trim() || undefined,
      selectedStacks:
        this.selectedStacks().length > 0 ? this.selectedStacks() : undefined,
      devServerUrl: this.devServerUrl().trim() || undefined,
      selectedMcpIds: this.selectedMcpIds(),
      customMcps: this.customMcps().length > 0 ? this.customMcps() : undefined,
      targetClients: this.selectedClientIds(),
      buildCodeGraph: this.buildCodeGraph(),
      installGitHook: this.installGitHook(),
      seedMemory: this.seedMemory(),
      applyPolicyPreset: this.applyPolicyPreset(),
      dryRun: false,
    };
  }

  async applySetup(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.applying.set(true);
    this.applyError.set('');
    try {
      const res = await this.api.applyEnvArch(ws.id, this.buildApplyPayload());
      this.applyResult.set(res);
      this.toast.success(
        `Umgebung eingerichtet — Readiness Score ${res.readinessScore}\u00a0% (Note ${res.readinessGrade}).`,
      );
      void this.state.refreshWorkspaces();
      void this.analyze(false);
    } catch (err: unknown) {
      const msg = extractEnvSetupError(
        err,
        'Einrichtung der Umgebung fehlgeschlagen.',
      );
      this.applyError.set(msg);
      this.toast.error(msg);
    } finally {
      this.applying.set(false);
    }
  }

  async launchAIArchitect(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.launchingAI.set(true);
    this.applyError.set('');
    try {
      const res = await this.api.launchAIEnvSetup(ws.id, {
        ...this.buildApplyPayload(),
        goal: this.aiGoal().trim() || undefined,
        provider: this.aiProvider().trim() || undefined,
        model: this.aiModel().trim() || undefined,
        effort: this.aiEffort().trim() || undefined,
      });
      if (res.apply) {
        this.applyResult.set(res.apply);
      }
      this.toast.success(
        `Grund-Setup fertig & autonomer KI-Architekt gestartet (${res.job.provider}${res.job.model ? ' · ' + res.job.model : ''}).`,
      );
      void this.state.refreshWorkspaces();
      void this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      const msg = extractEnvSetupError(
        err,
        'Autonomer KI-Architekt konnte nicht gestartet werden.',
      );
      this.applyError.set(msg);
      this.toast.error(msg);
    } finally {
      this.launchingAI.set(false);
    }
  }

  // --- Live MCP Prober & Tool-Playground Actions ---

  async loadMcpTools(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const epoch = ++this.mcpInfoEpoch;
    this.loadingMcpInfo.set(true);
    try {
      const info = await this.api.getMCPInfo(ws.id);
      if (epoch !== this.mcpInfoEpoch) return;

      this.mcpInfo.set(info);
      const tools = info.tools ?? [];
      const current = this.selectedPlaygroundTool();
      if (tools.length > 0 && !tools.some((t) => t.name === current)) {
        const firstTool = tools[0].name;
        this.selectedPlaygroundTool.set(firstTool);
        this.playgroundArgsJson.set(getDefaultToolArgs(firstTool));
      }
    } catch (err: unknown) {
      if (epoch !== this.mcpInfoEpoch) return;
      this.toast.error(
        extractEnvSetupError(
          err,
          'MCP-Tool-Katalog konnte nicht geladen werden.',
        ),
      );
    } finally {
      if (epoch === this.mcpInfoEpoch) {
        this.loadingMcpInfo.set(false);
      }
    }
  }

  async runMcpProbe(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.probingMcp.set(true);
    this.probeError.set('');
    try {
      const res = await this.api.probeMCPServers(ws.id, {});
      const results = res.results ?? [];
      this.probeResults.set(results);
      const okCount = results.filter((r) => r.ok).length;
      if (results.length === 0) {
        this.toast.warning(
          'Keine konfigurierten MCP-Server für diesen Workspace gefunden.',
        );
      } else if (okCount === results.length) {
        this.toast.success(
          `Alle ${okCount} MCP-Server haben den Live-Handshake bestanden.`,
        );
      } else {
        this.toast.warning(
          `${okCount} von ${results.length} MCP-Servern erreichbar.`,
        );
      }
    } catch (err: unknown) {
      const msg = extractEnvSetupError(err, 'Live-MCP-Check fehlgeschlagen.');
      this.probeError.set(msg);
      this.toast.error(msg);
    } finally {
      this.probingMcp.set(false);
    }
  }

  onPlaygroundToolChange(toolName: string): void {
    this.selectedPlaygroundTool.set(toolName);
    this.playgroundArgsJson.set(getDefaultToolArgs(toolName));
    this.playgroundError.set('');
  }

  resetPlaygroundArgs(): void {
    const tool = this.selectedPlaygroundTool();
    if (!tool) return;
    this.playgroundArgsJson.set(getDefaultToolArgs(tool));
    this.playgroundError.set('');
  }

  async runPlaygroundTool(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const tool = this.selectedPlaygroundTool();
    if (!ws || !tool) return;

    const parsed = parsePlaygroundArgsJson(this.playgroundArgsJson());
    if (parsed.error) {
      this.playgroundError.set(parsed.error);
      return;
    }

    this.runningPlaygroundTool.set(true);
    this.playgroundError.set('');
    try {
      const result = await this.api.callMCPTool(ws.id, {
        tool,
        args: parsed.args ?? {},
      });
      this.playgroundResult.set(result);
      if (result.ok) {
        this.toast.success(
          `${tool} in ${formatNumberDe(result.durationMs)}\u00a0ms ausgeführt.`,
        );
      } else {
        this.toast.warning(`${tool} meldete einen Fehler.`);
      }
    } catch (err: unknown) {
      const msg = extractEnvSetupError(
        err,
        `Ausführung von ${tool} fehlgeschlagen.`,
      );
      this.playgroundError.set(msg);
      this.toast.error(msg);
    } finally {
      this.runningPlaygroundTool.set(false);
    }
  }

  async copyText(text: string, label: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(text);
      this.toast.success(`${label} in die Zwischenablage kopiert.`);
    } catch {
      this.toast.error('Konnte nicht in die Zwischenablage kopieren.');
    }
  }
}
