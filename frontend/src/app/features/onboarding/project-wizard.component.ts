import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { Router } from '@angular/router';
import { ZBadge, ZButton, ZIcon, ZPageHeader, ZSegmentOption, ZStepper, ZToast } from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { DetectedSolutionGroup, DirEntry, FSBrowseResult, LayerConfig } from '../../core/models';
import {
  DEFAULT_SESSION_PROMPT,
  DEFAULT_SESSION_TEMPLATE_ID,
  DraftSolutionRepo,
  ProvisionStep,
  ProvisionStepStatus,
  RepoProviderChangeEvent,
  RepoRoleChangeEvent,
  SESSION_TEMPLATES,
  SessionTemplate,
  SessionTemplateMode,
  SolutionTopology,
  WIZARD_MODE_OPTIONS,
  WIZARD_STEPS,
  WizardFinishAction,
  buildInitialProvisionSteps,
  buildSolutionLayers,
  computeAutoTargetClients,
  defaultHookForRole,
  entriesToDraftRepos,
  extractWizardErrorMessage,
  formatAutoTargetClientLabels,
  guessRepoRole,
  guessSolutionName,
  makeUniqueLayerId,
  provisionStatusBadge,
  provisionStatusLabel,
  resolvePreferredProvider,
  resolveStartLayerId,
  updateProvisionStepState,
} from './onboarding-ui.util';
import { WizardLaunchStepComponent } from './wizard-launch-step.component';
import { WizardRepoStepComponent } from './wizard-repo-step.component';
import { WizardTopologyStepComponent } from './wizard-topology-step.component';

@Component({
  selector: 'app-project-wizard',
  standalone: true,
  imports: [
    ZPageHeader,
    ZButton,
    ZBadge,
    ZStepper,
    ZIcon,
    WizardRepoStepComponent,
    WizardTopologyStepComponent,
    WizardLaunchStepComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './project-wizard.component.html',
  styleUrl: './project-wizard.component.css',
})
export class ProjectWizardComponent implements OnInit {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  readonly modeOptions: ZSegmentOption[] = [...WIZARD_MODE_OPTIONS];
  readonly steps: string[] = [...WIZARD_STEPS];
  readonly templates: readonly SessionTemplate[] = SESSION_TEMPLATES;

  readonly wizardMode = signal<string>('solution');
  readonly solutionTopology = signal<SolutionTopology>('steuerer-hub');
  readonly step = signal<number>(0);
  readonly scanningRepos = signal<boolean>(false);
  readonly scannedRepos = signal<DirEntry[]>([]);
  readonly solutionGroups = signal<DetectedSolutionGroup[]>([]);
  readonly repoFilter = signal<string>('');
  readonly browseResult = signal<FSBrowseResult | null>(null);
  readonly submitting = signal<boolean>(false);
  readonly advancedOpen = signal<boolean>(false);
  readonly provisioningSteps = signal<ProvisionStep[]>([]);

  readonly solutionRepos = signal<DraftSolutionRepo[]>([]);
  readonly selectedWizardStacks = signal<string[]>([]);

  readonly manualPath = signal<string>('');
  readonly selectedSinglePath = signal<string>('');
  readonly existingWorkspaceId = signal<string>('');
  readonly projectName = signal<string>('');
  readonly projectGroup = signal<string>('Produkte');
  readonly selectedProvider = signal<string>('antigravity');
  readonly runHarness = signal<boolean>(true);
  readonly autoOptimizeRepos = signal<boolean>(true);
  readonly installRecommendedSubagents = signal<boolean>(true);
  readonly useWorktrees = signal<boolean>(true);
  readonly allowFrontendToUILib = signal<boolean>(true);
  readonly triggerOnlyOnAPI = signal<boolean>(false);
  readonly projectHint = signal<string>('');
  readonly autoProvisionAIEnv = signal<boolean>(true);
  readonly launchAIArchitect = signal<boolean>(false);

  readonly selectedTemplateId = signal<string>(DEFAULT_SESSION_TEMPLATE_ID);
  readonly sessionMode = signal<SessionTemplateMode>('chat');
  readonly sessionPrompt = signal<string>(DEFAULT_SESSION_PROMPT);

  readonly provisionStatusBadge = provisionStatusBadge;
  readonly provisionStatusLabel = provisionStatusLabel;

  readonly hasAnyAvailableProvider = computed(() =>
    this.state.providers().some((p) => p.found),
  );

  readonly autoTargetClients = computed(() =>
    computeAutoTargetClients(this.state.providers()),
  );

  readonly autoTargetClientLabels = computed(() =>
    formatAutoTargetClientLabels(this.state.providers()),
  );

  readonly computedSolutionLayers = computed<LayerConfig[]>(() =>
    buildSolutionLayers({
      repos: this.solutionRepos(),
      topology: this.solutionTopology(),
      selectedProvider: this.selectedProvider(),
      allowFrontendToUILib: this.allowFrontendToUILib(),
      triggerOnlyOnAPI: this.triggerOnlyOnAPI(),
      useWorktrees: this.useWorktrees(),
    }),
  );

  async ngOnInit(): Promise<void> {
    this.selectedProvider.set(
      resolvePreferredProvider(this.state.providers(), this.state.activeProvider()),
    );
    await Promise.all([this.scanRepos(), this.browse('')]);
  }

  async scanRepos(): Promise<void> {
    this.scanningRepos.set(true);
    try {
      const res = await this.api.scanLocalRepos();
      this.scannedRepos.set(res.repos ?? []);
      this.solutionGroups.set(res.solutionGroups ?? []);
    } catch {
      this.scannedRepos.set([]);
      this.solutionGroups.set([]);
    } finally {
      this.scanningRepos.set(false);
    }
  }

  async browse(path: string): Promise<void> {
    try {
      const res = await this.api.browseDirectory(path);
      this.browseResult.set(res);
      this.manualPath.set(res.currentPath);
    } catch {
      this.toast.error('Ordner konnte nicht geöffnet werden.');
    }
  }

  async quickSetupSolutionGroup(grp: DetectedSolutionGroup): Promise<void> {
    this.loadSolutionReposFromEntries(grp.repos, grp.name);
    this.wizardMode.set('solution');
    this.solutionTopology.set('steuerer-hub');
    await this.finishAndStart('none', true);
  }

  loadSolutionGroupIntoWizard(grp: DetectedSolutionGroup): void {
    this.loadSolutionReposFromEntries(grp.repos, grp.name);
    this.wizardMode.set('solution');
    this.solutionTopology.set('steuerer-hub');
    this.step.set(1);
  }

  addAllBrowsedGitRepos(): void {
    const gitRepos = (this.browseResult()?.directories ?? []).filter((d) => d.isGitRepo);
    if (gitRepos.length === 0) return;
    const folderName = this.browseResult()?.current?.name ?? '';
    this.loadSolutionReposFromEntries(gitRepos, folderName);
    this.toast.success(`${gitRepos.length} Git-Repos aus „${folderName || 'Ordner'}“ übernommen.`);
  }

  async expressFinishCurrentCart(): Promise<void> {
    if (this.solutionRepos().length === 0) {
      this.toast.error('Bitte mindestens ein Repository auswählen.');
      return;
    }
    if (!this.projectName().trim()) {
      this.projectName.set(guessSolutionName(this.solutionRepos()[0].name));
    }
    this.solutionTopology.set('steuerer-hub');
    await this.finishAndStart('none', true);
  }

  private loadSolutionReposFromEntries(entries: readonly DirEntry[], suggestedName: string): void {
    this.existingWorkspaceId.set('');
    const drafts = entriesToDraftRepos(entries, this.selectedProvider());
    this.solutionRepos.set(drafts);
    if (suggestedName.trim()) {
      this.projectName.set(suggestedName.trim());
    } else if (!this.projectName().trim() && drafts.length > 0) {
      this.projectName.set(guessSolutionName(drafts[0].name));
    }
  }

  onPickDirEntry(entry: DirEntry): void {
    this.existingWorkspaceId.set('');
    if (this.wizardMode() === 'single') {
      this.selectedSinglePath.set(entry.path);
      this.projectName.set(entry.name);
      this.step.set(1);
      return;
    }

    if (this.solutionRepos().some((r) => r.path === entry.path)) {
      this.solutionRepos.update((list) => list.filter((r) => r.path !== entry.path));
      return;
    }

    const role = guessRepoRole(entry);
    const existingIds = new Set(this.solutionRepos().map((r) => r.id));
    const baseId = makeUniqueLayerId(entry.name, role, existingIds);

    this.solutionRepos.update((list) => [
      ...list,
      {
        id: baseId,
        name: entry.name,
        path: entry.path,
        role,
        provider: this.selectedProvider(),
        postHook: defaultHookForRole(role, entry.techStack),
        hasClaudeDir: entry.hasClaudeDir,
        techStack: [...entry.techStack],
      },
    ]);

    if (!this.projectName()) {
      this.projectName.set(guessSolutionName(entry.name));
    }
  }

  proceedToIntegration(): void {
    if (this.solutionRepos().length === 0) {
      this.toast.error('Bitte mindestens ein Repository auswählen.');
      return;
    }
    if (!this.projectName().trim()) {
      this.projectName.set(guessSolutionName(this.solutionRepos()[0].name));
    }
    this.step.set(1);
  }

  onRepoRoleChange(event: RepoRoleChangeEvent): void {
    this.solutionRepos.update((list) =>
      list.map((item, i) => (i === event.index ? { ...item, role: event.role } : item)),
    );
  }

  onRepoProviderChange(event: RepoProviderChangeEvent): void {
    this.solutionRepos.update((list) =>
      list.map((item, i) => (i === event.index ? { ...item, provider: event.provider } : item)),
    );
  }

  removeSolutionRepo(idx: number): void {
    this.solutionRepos.update((list) => list.filter((_, i) => i !== idx));
  }

  pickExistingWorkspace(wsId: string): void {
    this.existingWorkspaceId.set(wsId);
    const ws = this.state.workspaces().find((w) => w.id === wsId);
    if (ws) {
      this.projectName.set(ws.name);
      this.selectedSinglePath.set(ws.path);
      this.state.selectWorkspace(ws.id);
    }
    this.step.set(2);
  }

  changeExistingWorkspace(): void {
    this.existingWorkspaceId.set('');
    this.step.set(0);
  }

  pickTemplate(tpl: SessionTemplate): void {
    this.selectedTemplateId.set(tpl.id);
    this.sessionMode.set(tpl.mode);
    this.sessionPrompt.set(tpl.prompt);
  }

  toggleWizardStack(stackId: string): void {
    this.selectedWizardStacks.update((current) =>
      current.includes(stackId)
        ? current.filter((id) => id !== stackId)
        : [...current, stackId],
    );
  }

  clearWizardStacks(): void {
    this.selectedWizardStacks.set([]);
  }

  private setStepState(id: string, status: ProvisionStepStatus, detail?: string): void {
    this.provisioningSteps.update((list) => updateProvisionStepState(list, id, status, detail));
  }

  async finishAndStart(action: WizardFinishAction, redirectToPipelines = false): Promise<void> {
    this.submitting.set(true);
    const existingId = this.existingWorkspaceId();
    this.provisioningSteps.set(
      buildInitialProvisionSteps({
        autoOptimizeRepos: this.autoOptimizeRepos(),
        autoProvisionAIEnv: this.autoProvisionAIEnv(),
        existingWorkspaceId: existingId,
        targetClientLabels: this.autoTargetClientLabels(),
        action,
      }),
    );

    try {
      let wsId = existingId;
      let optimizeSuffix = '';
      let envArchSuffix = '';
      let subagentSuffix = '';

      if (!wsId) {
        if (this.wizardMode() === 'solution') {
          const layers = this.computedSolutionLayers();
          if (layers.length === 0) {
            this.toast.error('Bitte mindestens ein Repository auswählen.');
            return;
          }
          const res = await this.api.createSolution({
            name: this.projectName().trim() || layers[0].name,
            group: this.projectGroup().trim() || 'Produkte',
            defaultProvider: this.selectedProvider(),
            setupHarnessAll: this.runHarness(),
            installRecommendedSubagents: this.installRecommendedSubagents(),
            layers,
          });
          wsId = res.workspace.id;
          if ((res.installedSubagents ?? 0) > 0) {
            subagentSuffix = ` · ${res.installedSubagents} Subagents`;
          }
          this.setStepState('workspace', 'done', `${layers.length} Ebenen${subagentSuffix}`);
        } else {
          const singlePath = this.selectedSinglePath();
          const existing = this.state.workspaces().find((w) => w.path === singlePath);
          if (existing) {
            wsId = existing.id;
          } else {
            const ws = await this.api.addWorkspace({
              name: this.projectName().trim(),
              path: singlePath.trim(),
              group: this.projectGroup().trim() || 'Core',
              defaultProvider: this.selectedProvider(),
            });
            wsId = ws.id;
          }
          if (this.runHarness()) {
            await this.api.setupHarness(wsId);
          }
          if (this.installRecommendedSubagents()) {
            try {
              const subRes = await this.api.installSubagentTemplates(wsId, {
                templateIds: ['recommended'],
                overwrite: false,
              });
              if ((subRes.installed?.length ?? 0) > 0) {
                subagentSuffix = ` · ${subRes.installed.length} Subagents`;
              }
            } catch {
              // Non-blocking
            }
          }
          this.setStepState('workspace', 'done', `Bereit${subagentSuffix}`);
        }

        // Run CodeGraph/AI-Readiness optimization and Auto-MCP provisioning in parallel.
        const parallelTasks: Promise<void>[] = [];

        if (this.autoOptimizeRepos()) {
          this.setStepState('graph', 'running');
          parallelTasks.push(
            this.api
              .optimizeWorkspaceAll(wsId, {
                rebuildGraph: true,
                installGitHook: false,
              })
              .then((report) => {
                const score = Math.round(report.averageScoreAfter);
                const grade = report.gradeAfter ? ` (${report.gradeAfter})` : '';
                optimizeSuffix = ` · Readiness ${score}/100${grade}`;
                this.setStepState(
                  'graph',
                  'done',
                  `${score}/100${grade} · ${report.totalNodes} Knoten`,
                );
              })
              .catch(() => {
                this.setStepState('graph', 'skipped', 'Übersprungen');
              }),
          );
        }

        if (this.autoProvisionAIEnv()) {
          this.setStepState('mcp', 'running');
          const envPayload = {
            projectHint: this.projectHint().trim() || undefined,
            selectedStacks: this.selectedWizardStacks(),
            targetClients: this.autoTargetClients(),
            buildCodeGraph: !this.autoOptimizeRepos(),
            seedMemory: true,
            applyPolicyPreset: true,
          };
          const envCall = this.launchAIArchitect()
            ? this.api.launchAIEnvSetup(wsId, envPayload).then((res) => {
                const mcpCount = res.apply?.appliedMcps?.length ?? 0;
                envArchSuffix = ` · ${mcpCount} MCPs · KI-Architekt gestartet`;
                this.setStepState('mcp', 'done', `${mcpCount} MCP-Server + KI-Architekt`);
              })
            : this.api.applyEnvArch(wsId, envPayload).then((res) => {
                const mcpCount = res.appliedMcps?.length ?? 0;
                envArchSuffix = ` · ${mcpCount} MCPs`;
                this.setStepState('mcp', 'done', `${mcpCount} MCP-Server aktiv`);
              });
          parallelTasks.push(
            envCall.catch(() => {
              this.setStepState('mcp', 'skipped', 'Übersprungen');
            }),
          );
        }

        if (parallelTasks.length > 0) {
          await Promise.allSettled(parallelTasks);
        }

        await this.state.refreshWorkspaces();
        this.state.selectWorkspace(wsId);
      } else {
        this.setStepState('workspace', 'done', 'Vorhandener Workspace');
      }

      const summarySuffix = `${subagentSuffix}${optimizeSuffix}${envArchSuffix}`;
      const prompt = this.sessionPrompt().trim();

      if (action === 'pipeline' && prompt) {
        this.setStepState('launch', 'running');
        const start = resolveStartLayerId(this.computedSolutionLayers());
        const runRes = await this.api.startPipeline(wsId, {
          startLayer: start,
          ticket: prompt,
          autoRetry: true,
          useWorktrees: this.useWorktrees(),
        });
        this.state.upsertPipelineRun(runRes.run);
        this.setStepState('launch', 'done', `Start-Ebene: ${start}`);
        this.toast.success(`Projekt angelegt & Pipeline auf „${start}“ gestartet!${summarySuffix}`);
        await this.router.navigateByUrl('/pipelines');
        return;
      }

      if (action === 'chat' && prompt) {
        this.setStepState('launch', 'running');
        await this.api.runJob(wsId, {
          provider: this.selectedProvider(),
          mode: this.sessionMode(),
          prompt,
        });
        await this.state.refreshWorkspaces();
        this.setStepState('launch', 'done', 'Session aktiv');
        this.toast.success(`Session gestartet!${summarySuffix}`);
        await this.router.navigateByUrl('/mission-control');
        return;
      }

      this.toast.success(`Projekt blitzschnell eingerichtet!${summarySuffix}`);
      await this.router.navigateByUrl(
        redirectToPipelines || this.wizardMode() === 'solution' ? '/pipelines' : '/cockpit',
      );
    } catch (err: unknown) {
      this.toast.error(extractWizardErrorMessage(err));
    } finally {
      this.submitting.set(false);
    }
  }
}
