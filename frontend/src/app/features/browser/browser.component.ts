import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { Router } from '@angular/router';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZIcon,
  ZPageHeader,
  ZSegment,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import {
  DeepBrowserNetworkError,
  DeepBrowserTestRunResult,
  DevOpsDeepApiService,
} from '../../core/devops-deep-api.service';
import {
  BrowserConsoleEntry,
  BrowserDOMSnapshot,
  BrowserNavigateResult,
  BrowserPageAuditReport,
  BrowserStatusInfo,
  BrowserTestScenario,
  BrowserTestStep,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import { BrowserAuditTabComponent } from './browser-audit-tab.component';
import { BrowserE2eTabComponent } from './browser-e2e-tab.component';
import { BrowserLiveTabComponent } from './browser-live-tab.component';
import { BrowserQaAgentTabComponent } from './browser-qa-agent-tab.component';
import {
  AuditSeverityFilter,
  BrowserHubTab,
  DEFAULT_BROWSER_URL,
  DEFAULT_SCENARIO_STEPS,
  DevToolsSubTab,
  MAIN_TAB_OPTIONS,
  ViewportPresetId,
  buildFailureFocusPrompt,
  isConsoleError,
} from './browser.constants';

@Component({
  selector: 'app-browser',
  imports: [
    ZPageHeader,
    ZBadge,
    ZButton,
    ZIcon,
    ZAlert,
    ZAlertAction,
    ZSegment,
    BrowserLiveTabComponent,
    BrowserE2eTabComponent,
    BrowserAuditTabComponent,
    BrowserQaAgentTabComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './browser.component.html',
  styleUrl: './browser.component.css',
})
export class BrowserComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly deepApi = inject(DevOpsDeepApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  readonly mainTabOptions = MAIN_TAB_OPTIONS;

  // Navigation & tab state
  readonly activeTab = signal<BrowserHubTab>('live');
  readonly devToolsTab = signal<DevToolsSubTab>('dom');

  // Shared browser status & live devtools state
  readonly status = signal<BrowserStatusInfo | null>(null);
  readonly statusError = signal<string>('');
  readonly loadingStatus = signal<boolean>(false);
  readonly closingSession = signal<boolean>(false);

  readonly targetUrl = signal<string>(DEFAULT_BROWSER_URL);
  readonly viewportPreset = signal<ViewportPresetId>('desktop');
  readonly takingScreenshot = signal<boolean>(false);
  readonly fullPageScreenshot = signal<boolean>(false);
  readonly loadingInspector = signal<boolean>(false);

  readonly lastNav = signal<BrowserNavigateResult | null>(null);
  readonly screenshotUrl = signal<string>('');
  readonly dom = signal<BrowserDOMSnapshot | null>(null);
  readonly domFilter = signal<string>('');
  readonly consoleLogs = signal<BrowserConsoleEntry[]>([]);
  readonly networkErrors = signal<DeepBrowserNetworkError[]>([]);

  // Persisted Live tab interactive controls
  readonly actionSelector = signal<string>('');
  readonly typeText = signal<string>('');
  readonly clearBeforeType = signal<boolean>(true);
  readonly evalExpression = signal<string>('document.title');
  readonly evalResultText = signal<string>('');

  // Persisted E2E Test Studio state
  readonly presets = signal<BrowserTestScenario[]>([]);
  readonly loadingPresets = signal<boolean>(false);
  readonly savedScenarios = signal<BrowserTestScenario[]>([]);
  readonly loadingSavedScenarios = signal<boolean>(false);
  readonly activeScenarioId = signal<string>('');
  readonly testRuns = signal<DeepBrowserTestRunResult[]>([]);
  readonly loadingTestRuns = signal<boolean>(false);
  readonly expandedScreenshots = signal<Record<string, boolean>>({});

  readonly scenarioName = signal<string>('Smoke-Test & Zero-Error Audit');
  readonly scenarioDescription = signal<string>('');
  readonly scenarioBaseUrl = signal<string>(DEFAULT_BROWSER_URL);
  readonly scenarioViewportWidth = signal<number>(1440);
  readonly scenarioViewportHeight = signal<number>(900);
  readonly scenarioSteps = signal<BrowserTestStep[]>(
    DEFAULT_SCENARIO_STEPS.map((s) => ({ ...s })),
  );

  // Persisted A11y & Perf Audit state
  readonly auditUrl = signal<string>(DEFAULT_BROWSER_URL);
  readonly auditReport = signal<BrowserPageAuditReport | null>(null);
  readonly auditError = signal<string>('');
  readonly auditSeverityFilter = signal<AuditSeverityFilter>('all');
  readonly auditFixFocus = signal<string>('');

  // Persisted Autonomous QA Browser Test-Agent state
  readonly qaUrl = signal<string>(DEFAULT_BROWSER_URL);
  readonly qaLayerId = signal<string>('');
  readonly qaFocus = signal<string>('');
  readonly qaProvider = signal<string>('');
  readonly qaModel = signal<string>('');
  readonly qaEffort = signal<string>('');
  readonly qaRunSmokeFirst = signal<boolean>(true);
  readonly launchingQa = signal<boolean>(false);
  readonly launchingFixRunId = signal<string>('');

  private qaDefaultsApplied = false;
  private runsLoadSeq = 0;
  private scenariosLoadSeq = 0;
  private lastWorkspaceId: string | null = null;

  readonly consoleErrorCount = computed<number>(() => {
    const logs = this.consoleLogs();
    if (logs.length > 0) {
      return logs.filter((entry) => isConsoleError(entry.level)).length;
    }
    return this.status()?.consoleErrors ?? 0;
  });

  readonly networkErrorCount = computed<number>(() => {
    const net = this.networkErrors();
    if (net.length > 0) return net.length;
    return this.status()?.networkErrors ?? 0;
  });

  constructor() {
    void this.refreshStatus();
    void this.loadPresets(this.targetUrl());

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      untracked(() => {
        this.qaLayerId.set('');
        this.activeScenarioId.set('');
        if (!wsId) {
          this.testRuns.set([]);
          this.savedScenarios.set([]);
          return;
        }
        void this.loadTestRuns(wsId);
        void this.loadSavedScenarios(wsId);
      });
    });

    effect(() => {
      const providers = this.state.providers();
      if (this.qaDefaultsApplied || providers.length === 0) return;
      untracked(() => {
        const antigravity = providers.find(
          (p) => p.id === 'antigravity' && p.found,
        );
        if (antigravity) {
          this.qaProvider.set('antigravity');
          const hasNeon =
            !antigravity.models?.length ||
            antigravity.models.some((m) => m.id === 'gemini-4-neon');
          this.qaModel.set(
            hasNeon ? 'gemini-4-neon' : antigravity.models![0].id,
          );
          this.qaEffort.set('high');
        }
        this.qaDefaultsApplied = true;
      });
    });
  }

  // --- Header & Status Actions ---

  async refreshStatus(): Promise<void> {
    this.loadingStatus.set(true);
    this.statusError.set('');
    try {
      const st = await this.api.getBrowserStatus();
      this.status.set(st);
      if (st.lastScreenshot && !this.screenshotUrl()) {
        this.screenshotUrl.set(st.lastScreenshot);
      }
      if (st.currentUrl && !this.lastNav()) {
        this.targetUrl.set(st.currentUrl);
        this.auditUrl.set(st.currentUrl);
      }
      if (st.running) {
        await this.refreshInspector();
      }
    } catch (err: unknown) {
      this.statusError.set(
        extractError(err, 'Browser-Status konnte nicht abgerufen werden.'),
      );
    } finally {
      this.loadingStatus.set(false);
    }
  }

  async takeScreenshot(): Promise<void> {
    if (this.takingScreenshot()) return;
    this.takingScreenshot.set(true);
    try {
      const res = await this.api.browserScreenshot(this.fullPageScreenshot());
      if (res.dataUrl) {
        this.screenshotUrl.set(res.dataUrl);
      }
      this.toast.success(
        this.fullPageScreenshot()
          ? 'Full-Page Screenshot aktualisiert.'
          : 'Screenshot aktualisiert.',
      );
      void this.refreshStatusQuiet();
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, 'Screenshot konnte nicht aufgenommen werden.'),
      );
    } finally {
      this.takingScreenshot.set(false);
    }
  }

  async closeSession(): Promise<void> {
    if (this.closingSession()) return;
    this.closingSession.set(true);
    try {
      await this.api.browserClose();
      this.screenshotUrl.set('');
      this.dom.set(null);
      this.consoleLogs.set([]);
      this.networkErrors.set([]);
      this.lastNav.set(null);
      this.evalResultText.set('');
      this.toast.success('Browser-Session beendet.');
      await this.refreshStatus();
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, 'Browser-Session konnte nicht beendet werden.'),
      );
    } finally {
      this.closingSession.set(false);
    }
  }

  async refreshStatusQuiet(): Promise<void> {
    try {
      const st = await this.api.getBrowserStatus();
      this.status.set(st);
    } catch {
      // ignore transient status poll error
    }
  }

  async refreshInspector(): Promise<void> {
    this.loadingInspector.set(true);
    try {
      const [domSnap, logs] = await Promise.all([
        this.api.browserDOM(4000).catch(() => null),
        this.api.browserLogs().catch(() => null),
      ]);
      if (domSnap) {
        this.dom.set(domSnap);
      }
      if (logs) {
        this.consoleLogs.set(logs.console ?? []);
        this.networkErrors.set(logs.networkErrors ?? []);
      }
    } finally {
      this.loadingInspector.set(false);
    }
  }

  // --- Tabs & Cross-Tab Bridges ---

  onMainTabChange(value: string): void {
    if (
      value === 'live' ||
      value === 'tests' ||
      value === 'audit' ||
      value === 'qa-agent'
    ) {
      this.activeTab.set(value);
      if (value === 'tests' && this.presets().length === 0) {
        void this.loadPresets(this.scenarioBaseUrl() || this.targetUrl());
      }
    }
  }

  selectQuickUrl(url: string): void {
    this.targetUrl.set(url);
    this.scenarioBaseUrl.set(url);
    this.auditUrl.set(url);
    this.qaUrl.set(url);
  }

  onNavigated(event: { url: string; result: BrowserNavigateResult }): void {
    this.lastNav.set(event.result);
    this.scenarioBaseUrl.set(event.url);
    this.auditUrl.set(event.url);
    this.qaUrl.set(event.url);
  }

  onTestRunRecorded(run: DeepBrowserTestRunResult): void {
    this.testRuns.update((list) => [run, ...list.filter((r) => r.id !== run.id)]);
  }

  onAdoptFindingSelector(selector: string): void {
    this.actionSelector.set(selector);
    this.activeTab.set('live');
    this.toast.info(`Selektor in den Live-Browser übernommen: ${selector}`);
  }

  // --- E2E Data Loaders ---

  async loadPresets(baseUrl: string): Promise<void> {
    const url = baseUrl.trim() || DEFAULT_BROWSER_URL;
    this.loadingPresets.set(true);
    try {
      const res = await this.api.getBrowserPresets(url);
      this.presets.set(res.scenarios ?? []);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, 'Test-Vorlagen konnten nicht geladen werden.'),
      );
    } finally {
      this.loadingPresets.set(false);
    }
  }

  async refreshTestRuns(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    await this.loadTestRuns(ws.id);
  }

  async refreshSavedScenarios(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    await this.loadSavedScenarios(ws.id);
  }

  private async loadTestRuns(workspaceId: string): Promise<void> {
    const seq = ++this.runsLoadSeq;
    this.loadingTestRuns.set(true);
    try {
      const res = await this.api.listBrowserTests(workspaceId, 20);
      if (seq !== this.runsLoadSeq) return;
      this.testRuns.set(res.runs ?? []);
    } catch {
      if (seq === this.runsLoadSeq) {
        this.testRuns.set([]);
      }
    } finally {
      if (seq === this.runsLoadSeq) {
        this.loadingTestRuns.set(false);
      }
    }
  }

  private async loadSavedScenarios(workspaceId: string): Promise<void> {
    const seq = ++this.scenariosLoadSeq;
    this.loadingSavedScenarios.set(true);
    try {
      const res = await this.deepApi.listScenarios(workspaceId);
      if (seq !== this.scenariosLoadSeq) return;
      const list = res.scenarios ?? [];
      this.savedScenarios.set(list);
      const activeId = this.activeScenarioId();
      if (activeId && !list.some((s) => s.id === activeId)) {
        this.activeScenarioId.set('');
      }
    } catch {
      if (seq === this.scenariosLoadSeq) {
        this.savedScenarios.set([]);
      }
    } finally {
      if (seq === this.scenariosLoadSeq) {
        this.loadingSavedScenarios.set(false);
      }
    }
  }

  // --- Autonomous QA Agent Launch (shared between Tab 2 & Tab 4) ---

  prepareQaAgentFromFailedRun(run: DeepBrowserTestRunResult): void {
    this.qaUrl.set(run.baseUrl || this.targetUrl());
    this.qaFocus.set(buildFailureFocusPrompt(run));
    this.qaRunSmokeFirst.set(false);
    this.activeTab.set('qa-agent');
    this.toast.info('Fehlerkontext in den QA-Test-Agent übernommen.');
  }

  async launchQaAgentDirectlyForRun(
    run: DeepBrowserTestRunResult,
  ): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.launchingQa()) return;

    this.launchingFixRunId.set(run.id);
    this.qaUrl.set(run.baseUrl || this.targetUrl());
    this.qaFocus.set(buildFailureFocusPrompt(run));
    this.qaRunSmokeFirst.set(false);
    try {
      await this.launchQaAgent();
    } finally {
      this.launchingFixRunId.set('');
    }
  }

  async launchQaAgent(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.launchingQa()) return;

    const url = this.qaUrl().trim() || this.targetUrl().trim();
    if (!url) {
      this.toast.warning('Bitte gib die Ziel-URL für den QA-Test-Agent ein.');
      return;
    }

    this.launchingQa.set(true);
    try {
      const res = await this.api.launchBrowserTestAgent(ws.id, {
        url,
        focus: this.qaFocus().trim() || undefined,
        layerId: this.qaLayerId().trim() || undefined,
        provider: this.qaProvider().trim() || undefined,
        model: this.qaModel().trim() || undefined,
        effort: this.qaEffort().trim() || undefined,
        runSmokeFirst: this.qaRunSmokeFirst(),
      });

      if (res.smokeRun) {
        this.onTestRunRecorded(res.smokeRun);
      }

      this.toast.success(
        'Autonomer qa-browser Test-Agent gestartet — Live-Verlauf öffnet in Mission Control.',
      );
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, 'QA-Test-Agent konnte nicht gestartet werden.'),
      );
    } finally {
      this.launchingQa.set(false);
    }
  }
}
