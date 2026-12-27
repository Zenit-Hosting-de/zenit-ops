import {
  ChangeDetectionStrategy,
  Component,
  inject,
  input,
  linkedSignal,
  output,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZDisclosure,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import {
  DeepBrowserTestRunResult,
  DevOpsDeepApiService,
} from '../../core/devops-deep-api.service';
import {
  BrowserStatusInfo,
  BrowserTestScenario,
  BrowserTestStep,
  Workspace,
} from '../../core/models';
import { copyToClipboard } from '../../core/utils/clipboard.util';
import { extractError } from '../../core/utils/error.util';
import {
  STEP_ACTION_META,
  buildNormalizedSteps,
  formatBodySize,
  formatDurationSec,
  formatResponseBodyPreview,
  formatStepTargetValue,
  formatTime,
  formatTimestamp,
  getStepActionMeta,
  networkResponseBody,
  safeScreenshotDataUrl,
  toPositiveInt,
} from './browser.constants';

@Component({
  selector: 'app-browser-e2e-tab',
  imports: [
    FormsModule,
    RouterLink,
    ZAlert,
    ZAlertAction,
    ZBadge,
    ZButton,
    ZDisclosure,
    ZEmptyAction,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './browser-e2e-tab.component.html',
  styleUrl: './browser-e2e-tab.component.css',
})
export class BrowserE2eTabComponent {
  private readonly api = inject(ApiService);
  private readonly deepApi = inject(DevOpsDeepApiService);
  private readonly toast = inject(ZToast);

  readonly workspace = input<Workspace | null>(null);
  readonly status = input<BrowserStatusInfo | null>(null);
  readonly targetUrl = input.required<string>();
  readonly presets = input<readonly BrowserTestScenario[]>([]);
  readonly loadingPresets = input<boolean>(false);
  readonly savedScenarios = input<readonly BrowserTestScenario[]>([]);
  readonly loadingSavedScenarios = input<boolean>(false);
  readonly activeScenarioId = input<string>('');
  readonly testRuns = input<readonly DeepBrowserTestRunResult[]>([]);
  readonly loadingTestRuns = input<boolean>(false);
  readonly scenarioName = input<string>('');
  readonly scenarioDescription = input<string>('');
  readonly scenarioBaseUrl = input<string>('');
  readonly scenarioViewportWidth = input<number>(1440);
  readonly scenarioViewportHeight = input<number>(900);
  readonly scenarioSteps = input<readonly BrowserTestStep[]>([]);
  readonly expandedScreenshots = input<Readonly<Record<string, boolean>>>({});
  readonly launchingQa = input<boolean>(false);
  readonly launchingFixRunId = input<string>('');

  readonly refreshPresetsRequest = output<string>();
  readonly refreshSavedScenariosRequest = output<void>();
  readonly refreshTestRunsRequest = output<void>();
  readonly savedScenariosChange = output<BrowserTestScenario[]>();
  readonly activeScenarioIdChange = output<string>();
  readonly scenarioNameChange = output<string>();
  readonly scenarioDescriptionChange = output<string>();
  readonly scenarioBaseUrlChange = output<string>();
  readonly scenarioViewportWidthChange = output<number>();
  readonly scenarioViewportHeightChange = output<number>();
  readonly scenarioStepsChange = output<BrowserTestStep[]>();
  readonly expandedScreenshotsChange = output<Record<string, boolean>>();
  readonly testRunRecorded = output<DeepBrowserTestRunResult>();
  readonly screenshotCaptured = output<string>();
  readonly refreshStatusQuietRequest = output<void>();
  readonly prepareQaForRun = output<DeepBrowserTestRunResult>();
  readonly launchQaForRun = output<DeepBrowserTestRunResult>();

  readonly stepActionMeta = STEP_ACTION_META;

  readonly localSavedScenarios = linkedSignal<readonly BrowserTestScenario[]>(() =>
    this.savedScenarios(),
  );
  readonly localScenarioSteps = linkedSignal<readonly BrowserTestStep[]>(() =>
    this.scenarioSteps(),
  );
  readonly localExpandedScreenshots = linkedSignal<Readonly<Record<string, boolean>>>(() =>
    this.expandedScreenshots(),
  );

  readonly savingScenario = signal<boolean>(false);
  readonly deletingScenarioId = signal<string>('');
  readonly runningTest = signal<boolean>(false);
  readonly runningPresetId = signal<string>('');

  readonly stepMeta = getStepActionMeta;
  readonly networkResponseBody = networkResponseBody;
  readonly safeScreenshotDataUrl = safeScreenshotDataUrl;
  readonly formatBodySize = formatBodySize;
  readonly formatResponseBodyPreview = formatResponseBodyPreview;
  readonly formatStepTargetValue = formatStepTargetValue;
  readonly formatDurationSec = formatDurationSec;
  readonly formatTime = formatTime;
  readonly formatTimestamp = formatTimestamp;
  readonly toPositiveInt = toPositiveInt;

  loadSavedScenarioIntoEditor(sc: BrowserTestScenario): void {
    this.activeScenarioIdChange.emit(sc.id);
    this.scenarioNameChange.emit(sc.name);
    this.scenarioDescriptionChange.emit(sc.description ?? '');
    this.scenarioBaseUrlChange.emit(sc.baseUrl || this.targetUrl());
    this.scenarioViewportWidthChange.emit(sc.viewportWidth || 1440);
    this.scenarioViewportHeightChange.emit(sc.viewportHeight || 900);
    const steps = (sc.steps ?? []).map((s) => ({ ...s }));
    this.localScenarioSteps.set(steps);
    this.scenarioStepsChange.emit(steps);
    this.toast.info(`Gespeichertes Szenario „${sc.name}“ geladen.`);
  }

  startNewScenario(): void {
    this.activeScenarioIdChange.emit('');
    this.scenarioNameChange.emit('Neues E2E-Szenario');
    this.scenarioDescriptionChange.emit('');
  }

  async saveEditorScenario(): Promise<void> {
    const ws = this.workspace();
    if (!ws || this.savingScenario()) return;

    const steps = this.localScenarioSteps();
    if (steps.length === 0) {
      this.toast.warning('Bitte mindestens einen Test-Schritt hinzufügen.');
      return;
    }

    const baseUrl = this.scenarioBaseUrl().trim() || this.targetUrl().trim();
    if (!baseUrl) {
      this.toast.warning('Bitte eine gültige Base-URL angeben.');
      return;
    }

    const name = this.scenarioName().trim() || 'Benutzerdefinierter E2E-Test';
    this.savingScenario.set(true);
    try {
      const res = await this.deepApi.saveScenario(ws.id, {
        id: this.activeScenarioId() || undefined,
        name,
        description: this.scenarioDescription().trim() || undefined,
        baseUrl,
        viewportWidth: this.scenarioViewportWidth(),
        viewportHeight: this.scenarioViewportHeight(),
        steps: buildNormalizedSteps(steps),
      });
      if (this.workspace()?.id !== ws.id) return;
      const saved = res.scenario;
      this.activeScenarioIdChange.emit(saved.id);
      this.scenarioNameChange.emit(saved.name);
      const list = this.localSavedScenarios();
      const exists = list.some((s) => s.id === saved.id);
      const next = exists
        ? list.map((s) => (s.id === saved.id ? saved : s))
        : [saved, ...list];
      this.localSavedScenarios.set(next);
      this.savedScenariosChange.emit(next);
      this.toast.success(`Szenario „${saved.name}“ dauerhaft gespeichert.`);
    } catch (err: unknown) {
      if (this.workspace()?.id !== ws.id) return;
      this.toast.error(
        extractError(err, 'E2E-Szenario konnte nicht gespeichert werden.'),
      );
    } finally {
      this.savingScenario.set(false);
    }
  }

  async deleteSavedScenario(sc: BrowserTestScenario): Promise<void> {
    const ws = this.workspace();
    if (!ws || this.deletingScenarioId()) return;

    this.deletingScenarioId.set(sc.id);
    try {
      await this.deepApi.deleteScenario(ws.id, sc.id);
      if (this.workspace()?.id !== ws.id) return;
      const next = this.localSavedScenarios().filter((s) => s.id !== sc.id);
      this.localSavedScenarios.set(next);
      this.savedScenariosChange.emit(next);
      if (this.activeScenarioId() === sc.id) {
        this.activeScenarioIdChange.emit('');
      }
      this.toast.success(`Szenario „${sc.name}“ gelöscht.`);
    } catch (err: unknown) {
      if (this.workspace()?.id !== ws.id) return;
      this.toast.error(
        extractError(err, `Szenario „${sc.name}“ konnte nicht gelöscht werden.`),
      );
    } finally {
      this.deletingScenarioId.set('');
    }
  }

  async deleteActiveScenario(): Promise<void> {
    const id = this.activeScenarioId();
    if (!id) return;
    const found = this.localSavedScenarios().find((s) => s.id === id);
    if (found) {
      await this.deleteSavedScenario(found);
    }
  }

  loadPresetIntoEditor(preset: BrowserTestScenario): void {
    this.activeScenarioIdChange.emit('');
    this.scenarioNameChange.emit(preset.name);
    this.scenarioDescriptionChange.emit(preset.description ?? '');
    this.scenarioBaseUrlChange.emit(preset.baseUrl || this.targetUrl());
    this.scenarioViewportWidthChange.emit(preset.viewportWidth || 1440);
    this.scenarioViewportHeightChange.emit(preset.viewportHeight || 900);
    const steps = preset.steps.map((s) => ({ ...s }));
    this.localScenarioSteps.set(steps);
    this.scenarioStepsChange.emit(steps);
    this.toast.info(`Szenario „${preset.name}“ in den Editor geladen.`);
  }

  async runPresetDirectly(preset: BrowserTestScenario): Promise<void> {
    const ws = this.workspace();
    if (!ws || this.runningTest()) return;

    const scenario: BrowserTestScenario = {
      ...preset,
      baseUrl:
        preset.baseUrl?.trim() ||
        this.scenarioBaseUrl().trim() ||
        this.targetUrl().trim(),
      steps: preset.steps.map((s) => ({ ...s })),
    };

    this.runningPresetId.set(preset.id);
    await this.executeTestScenario(ws.id, scenario);
    this.runningPresetId.set('');
  }

  async runEditorScenario(): Promise<void> {
    const ws = this.workspace();
    if (!ws || this.runningTest()) return;

    const baseUrl = this.scenarioBaseUrl().trim() || this.targetUrl().trim();
    if (!baseUrl) {
      this.toast.warning('Bitte eine gültige Base-URL angeben.');
      return;
    }

    const steps = this.localScenarioSteps();
    if (steps.length === 0) {
      this.toast.warning('Bitte mindestens einen Test-Schritt hinzufügen.');
      return;
    }

    const scenario: BrowserTestScenario = {
      id: this.activeScenarioId() || `custom-${Date.now()}`,
      name: this.scenarioName().trim() || 'Benutzerdefinierter E2E-Test',
      description: this.scenarioDescription().trim() || undefined,
      baseUrl,
      viewportWidth: this.scenarioViewportWidth(),
      viewportHeight: this.scenarioViewportHeight(),
      steps: buildNormalizedSteps(steps),
    };

    await this.executeTestScenario(ws.id, scenario);
  }

  addStep(): void {
    const next: BrowserTestStep[] = [
      ...this.localScenarioSteps(),
      { action: 'assert_selector', target: 'main' },
    ];
    this.localScenarioSteps.set(next);
    this.scenarioStepsChange.emit(next);
  }

  removeStep(index: number): void {
    const next = this.localScenarioSteps().filter((_, i) => i !== index);
    this.localScenarioSteps.set(next);
    this.scenarioStepsChange.emit(next);
  }

  moveStep(index: number, delta: -1 | 1): void {
    const list = this.localScenarioSteps();
    const targetIndex = index + delta;
    if (targetIndex < 0 || targetIndex >= list.length) return;
    const copy = [...list];
    const [moved] = copy.splice(index, 1);
    copy.splice(targetIndex, 0, moved);
    this.localScenarioSteps.set(copy);
    this.scenarioStepsChange.emit(copy);
  }

  updateStep(index: number, patch: Partial<BrowserTestStep>): void {
    const next = this.localScenarioSteps().map((step, i) =>
      i === index ? { ...step, ...patch } : step,
    );
    this.localScenarioSteps.set(next);
    this.scenarioStepsChange.emit(next);
  }

  updateStepTimeout(index: number, raw: string | number): void {
    const parsed = Number(raw);
    const timeoutMs =
      Number.isFinite(parsed) && parsed > 0 ? Math.floor(parsed) : undefined;
    this.updateStep(index, { timeoutMs });
  }

  toggleRunScreenshot(runId: string): void {
    const current = this.localExpandedScreenshots();
    const next: Record<string, boolean> = {
      ...current,
      [runId]: !current[runId],
    };
    this.localExpandedScreenshots.set(next);
    this.expandedScreenshotsChange.emit(next);
  }

  isRunScreenshotExpanded(runId: string): boolean {
    return !!this.localExpandedScreenshots()[runId];
  }

  async copyText(text: string, label: string): Promise<void> {
    const ok = await copyToClipboard(text);
    if (ok) {
      this.toast.success(`${label} in die Zwischenablage kopiert.`);
    } else {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  private async executeTestScenario(
    workspaceId: string,
    scenario: BrowserTestScenario,
  ): Promise<void> {
    this.runningTest.set(true);
    try {
      const res = await this.api.runBrowserTest(workspaceId, scenario);
      if (this.workspace()?.id !== workspaceId) return;
      const run: DeepBrowserTestRunResult = res.run;
      this.testRunRecorded.emit(run);
      if (run.finalScreenshot) {
        this.screenshotCaptured.emit(run.finalScreenshot);
      }
      this.refreshStatusQuietRequest.emit();
      if (run.passed) {
        this.toast.success(
          `E2E-Test „${run.scenarioName}“ bestanden (${run.passedSteps}/${run.totalSteps} Schritte).`,
        );
      } else {
        this.toast.error(
          `E2E-Test „${run.scenarioName}“ fehlgeschlagen (${run.failedSteps} Fehler).`,
        );
      }
    } catch (err: unknown) {
      if (this.workspace()?.id !== workspaceId) return;
      this.toast.error(
        extractError(err, 'E2E-Testlauf konnte nicht ausgeführt werden.'),
      );
    } finally {
      this.runningTest.set(false);
    }
  }
}
