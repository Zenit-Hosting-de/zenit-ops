import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ModelOption, ProviderStatus } from '../../core/models';
import type { SelfDevStatus } from '../../core/selfdev.models';
import { SelfDevLoopTabComponent } from './self-dev-loop-tab.component';
import { MAX_ITERATION_CHOICES, TASK_PRESETS } from './self-dev-ui.util';
import type { TaskPreset } from './self-dev-ui.util';

interface LoopTabInputs {
  status: SelfDevStatus;
  availableProviders: ProviderStatus[];
  defaultProviderLabel: string;
  selectedProviderModels: ModelOption[];
  loopTask: string;
  selectedPresetId: string;
  loopProvider: string;
  loopModel: string;
  loopMaxIterations: number;
  loopFastVerify: boolean;
  loopWithBrowser: boolean;
  loopAutoPromote: boolean;
  startingAutoLoop: boolean;
  canStartAutoLoop: boolean;
  isAnyRunActive: boolean;
  cancelingRun: boolean;
  submitHint: string;
}

function makeStatus(overrides: Partial<SelfDevStatus> = {}): SelfDevStatus {
  return {
    isZenitOpsRepo: true,
    repoPath: '/repos/zenit-ops',
    currentVersion: '1.4.2',
    gitBranch: 'main',
    gitCommit: 'abcdef123456',
    gitDirty: false,
    changedFiles: [],
    hasBackup: true,
    backupBinary: '/usr/local/bin/zenit-ops.prev',
    harnessReady: true,
    toolchain: {
      goFound: true,
      goVersion: '1.24.0',
      nodeFound: true,
      nodeVersion: '22.0.0',
      npmFound: true,
      npmVersion: '10.0.0',
      hasNodeModules: true,
      hasChrome: true,
    },
    devStack: {
      backendRunning: true,
      backendHealthy: true,
      backendUrl: 'http://127.0.0.1:3334',
      frontendRunning: true,
      frontendHealthy: true,
      frontendUrl: 'http://127.0.0.1:4200',
    },
    prod: {
      running: true,
      healthy: true,
      port: 3333,
      pid: 4242,
      mode: 'daemon',
    },
    activeRun: null,
    lastRun: null,
    recentRuns: [],
    ...overrides,
  };
}

function makeProvider(overrides: Partial<ProviderStatus> = {}): ProviderStatus {
  return {
    id: 'claude',
    name: 'Claude Code',
    binary: 'claude',
    found: true,
    flags: [],
    models: [
      { id: 'sonnet', label: 'Sonnet' },
      { id: 'opus', label: 'Opus' },
    ],
    ...overrides,
  };
}

function makeDefaultInputs(overrides: Partial<LoopTabInputs> = {}): LoopTabInputs {
  return {
    status: makeStatus(),
    availableProviders: [
      makeProvider(),
      makeProvider({
        id: 'gemini',
        name: 'Gemini CLI',
        binary: 'gemini',
        found: true,
        models: [{ id: 'gemini-pro', label: 'Gemini Pro' }],
      }),
    ],
    defaultProviderLabel: 'Claude Code',
    selectedProviderModels: [
      { id: 'sonnet', label: 'Sonnet' },
      { id: 'opus', label: 'Opus' },
    ],
    loopTask: '',
    selectedPresetId: '',
    loopProvider: '',
    loopModel: '',
    loopMaxIterations: 3,
    loopFastVerify: false,
    loopWithBrowser: false,
    loopAutoPromote: false,
    startingAutoLoop: false,
    canStartAutoLoop: false,
    isAnyRunActive: false,
    cancelingRun: false,
    submitHint: 'Strg+Enter',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('SelfDevLoopTabComponent', () => {
  let fixture: ComponentFixture<SelfDevLoopTabComponent> | undefined;
  let component: SelfDevLoopTabComponent;

  const getFixture = (): ComponentFixture<SelfDevLoopTabComponent> => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return fixture;
  };

  const getRoot = (): HTMLElement => getFixture().nativeElement as HTMLElement;

  const getTaskTextarea = (): HTMLTextAreaElement => {
    const el = getRoot().querySelector<HTMLTextAreaElement>('#sd-loop-task');
    if (!el) throw new Error('Task textarea not found');
    return el;
  };

  const getProviderSelect = (): HTMLSelectElement => {
    const el = getRoot().querySelector<HTMLSelectElement>('#sd-loop-provider');
    if (!el) throw new Error('Provider select not found');
    return el;
  };

  const getModelInput = (): HTMLInputElement => {
    const el = getRoot().querySelector<HTMLInputElement>('#sd-loop-model');
    if (!el) throw new Error('Model input not found');
    return el;
  };

  const getMaxIterationsSelect = (): HTMLSelectElement => {
    const el = getRoot().querySelector<HTMLSelectElement>('#sd-loop-max-iterations');
    if (!el) throw new Error('Max iterations select not found');
    return el;
  };

  const getCheckboxes = (): HTMLInputElement[] =>
    Array.from(getRoot().querySelectorAll<HTMLInputElement>('z-checkbox input[type="checkbox"]'));

  const getStartButton = (): HTMLButtonElement => {
    const el = getRoot().querySelector<HTMLButtonElement>('.sd-action-bar button.z-btn--primary');
    if (!el) throw new Error('Start button not found');
    return el;
  };

  const getCancelButton = (): HTMLButtonElement | null =>
    getRoot().querySelector<HTMLButtonElement>('.sd-action-bar button.z-btn--danger');

  const applyInputs = (inputs: LoopTabInputs): void => {
    const ref = getFixture().componentRef;
    ref.setInput('status', inputs.status);
    ref.setInput('availableProviders', inputs.availableProviders);
    ref.setInput('defaultProviderLabel', inputs.defaultProviderLabel);
    ref.setInput('selectedProviderModels', inputs.selectedProviderModels);
    ref.setInput('loopTask', inputs.loopTask);
    ref.setInput('selectedPresetId', inputs.selectedPresetId);
    ref.setInput('loopProvider', inputs.loopProvider);
    ref.setInput('loopModel', inputs.loopModel);
    ref.setInput('loopMaxIterations', inputs.loopMaxIterations);
    ref.setInput('loopFastVerify', inputs.loopFastVerify);
    ref.setInput('loopWithBrowser', inputs.loopWithBrowser);
    ref.setInput('loopAutoPromote', inputs.loopAutoPromote);
    ref.setInput('startingAutoLoop', inputs.startingAutoLoop);
    ref.setInput('canStartAutoLoop', inputs.canStartAutoLoop);
    ref.setInput('isAnyRunActive', inputs.isAnyRunActive);
    ref.setInput('cancelingRun', inputs.cancelingRun);
    ref.setInput('submitHint', inputs.submitHint);
  };

  const renderWith = async (overrides: Partial<LoopTabInputs> = {}): Promise<void> => {
    applyInputs(makeDefaultInputs(overrides));
    const current = getFixture();
    current.detectChanges();
    await flushMicrotasks();
    current.detectChanges();
  };

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [SelfDevLoopTabComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(SelfDevLoopTabComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = undefined;
  });

  describe('header and git status badges', () => {
    it('renders panel heading, isolation badge, and clean working tree badge', async () => {
      await renderWith({ status: makeStatus({ gitDirty: false, changedFiles: [] }) });

      expect(getRoot().querySelector('h2.z-panel__title')?.textContent?.trim()).toBe(
        'Autonomer Self-Improve-Loop',
      );
      const badges = Array.from(getRoot().querySelectorAll('z-badge'));
      expect(badges.length).toBe(2);
      expect(badges[0].textContent?.trim()).toBe('Isoliert auf :3334 / :4200');
      expect(badges[1].textContent?.trim()).toBe('Working Tree sauber');
      expect(badges[1].classList.contains('z-badge--success')).toBe(true);
      expect(badges[1].querySelector('.z-badge__dot')).not.toBeNull();
    });

    it('shows changed file count from array or numeric value when git is dirty', async () => {
      await renderWith({
        status: makeStatus({
          gitDirty: true,
          changedFiles: ['cmd/main.go', 'frontend/src/app/app.ts', 'README.md'],
        }),
      });

      const dirtyBadge = getRoot().querySelectorAll('z-badge')[1];
      expect(dirtyBadge.textContent?.trim()).toBe('3 lokal geändert');
      expect(dirtyBadge.classList.contains('z-badge--warning')).toBe(true);
      expect(dirtyBadge.querySelector('.z-badge__dot')).not.toBeNull();

      await renderWith({
        status: makeStatus({
          gitDirty: true,
          changedFiles: 5,
        }),
      });

      expect(getRoot().querySelectorAll('z-badge')[1].textContent?.trim()).toBe(
        '5 lokal geändert',
      );
    });
  });

  describe('quick presets', () => {
    it('renders all task preset chips and highlights only the active preset', async () => {
      const activePreset = TASK_PRESETS[1];
      await renderWith({ selectedPresetId: activePreset.id });

      const group = getRoot().querySelector('[role="group"][aria-label="Aufgaben-Vorlagen"]');
      expect(group).not.toBeNull();

      const chips = Array.from(getRoot().querySelectorAll<HTMLButtonElement>('.sd-preset-chip'));
      expect(chips.length).toBe(TASK_PRESETS.length);
      for (let i = 0; i < TASK_PRESETS.length; i += 1) {
        expect(chips[i].type).toBe('button');
        expect(chips[i].textContent).toContain(TASK_PRESETS[i].label);
        expect(chips[i].classList.contains('sd-preset-chip--active')).toBe(
          TASK_PRESETS[i].id === activePreset.id,
        );
      }
    });

    it('emits presetApplied with the selected TaskPreset on click', async () => {
      await renderWith({ selectedPresetId: '' });
      const presetSpy = vi.fn<(preset: TaskPreset) => void>();
      component.presetApplied.subscribe(presetSpy);

      const chips = Array.from(getRoot().querySelectorAll<HTMLButtonElement>('.sd-preset-chip'));
      expect(chips.every((chip) => !chip.classList.contains('sd-preset-chip--active'))).toBe(true);

      const targetIndex = 2;
      chips[targetIndex].click();

      expect(presetSpy).toHaveBeenCalledTimes(1);
      expect(presetSpy).toHaveBeenCalledWith(TASK_PRESETS[targetIndex]);
    });
  });

  describe('task prompt input and keyboard shortcuts', () => {
    it('binds loopTask value, submit hint text, and emits loopTaskChange on input', async () => {
      await renderWith({
        loopTask: 'Implementiere Token-Audit',
        submitHint: 'Cmd+Enter',
      });

      const textarea = getTaskTextarea();
      expect(textarea.value).toBe('Implementiere Token-Audit');
      expect(getRoot().querySelector('label[for="sd-loop-task"]')?.textContent?.trim()).toBe(
        'Verbesserungsauftrag für Zenit Ops',
      );
      expect(getRoot().textContent).toContain('(Cmd+Enter zum Starten).');
      expect(getRoot().querySelector('.sd-action-bar .mono-sm')?.textContent?.trim()).toBe(
        'Cmd+Enter',
      );

      const taskSpy = vi.fn<(value: string) => void>();
      component.loopTaskChange.subscribe(taskSpy);

      textarea.value = 'Ergänze Tests für Self-Dev';
      textarea.dispatchEvent(new Event('input'));

      expect(taskSpy).toHaveBeenCalledTimes(1);
      expect(taskSpy).toHaveBeenCalledWith('Ergänze Tests für Self-Dev');
    });

    it('emits startLoop on Ctrl+Enter and Meta+Enter when canStartAutoLoop is true', async () => {
      await renderWith({ loopTask: 'Fix bug', canStartAutoLoop: true });
      const startSpy = vi.fn<() => void>();
      component.startLoop.subscribe(startSpy);

      const textarea = getTaskTextarea();
      const ctrlEnter = new KeyboardEvent('keydown', {
        key: 'Enter',
        ctrlKey: true,
        cancelable: true,
      });
      textarea.dispatchEvent(ctrlEnter);
      expect(ctrlEnter.defaultPrevented).toBe(true);

      const metaEnter = new KeyboardEvent('keydown', {
        key: 'Enter',
        metaKey: true,
        cancelable: true,
      });
      textarea.dispatchEvent(metaEnter);
      expect(metaEnter.defaultPrevented).toBe(true);

      expect(startSpy).toHaveBeenCalledTimes(2);
    });

    it('prevents default without emitting startLoop on Ctrl+Enter when canStartAutoLoop is false', async () => {
      await renderWith({ loopTask: '', canStartAutoLoop: false });
      const startSpy = vi.fn<() => void>();
      component.startLoop.subscribe(startSpy);

      const ctrlEnter = new KeyboardEvent('keydown', {
        key: 'Enter',
        ctrlKey: true,
        cancelable: true,
      });
      getTaskTextarea().dispatchEvent(ctrlEnter);

      expect(ctrlEnter.defaultPrevented).toBe(true);
      expect(startSpy).not.toHaveBeenCalled();
    });

    it('ignores plain Enter and non-Enter shortcuts', async () => {
      await renderWith({ loopTask: 'Fix bug', canStartAutoLoop: true });
      const startSpy = vi.fn<() => void>();
      component.startLoop.subscribe(startSpy);

      const textarea = getTaskTextarea();
      const plainEnter = new KeyboardEvent('keydown', {
        key: 'Enter',
        cancelable: true,
      });
      const ctrlA = new KeyboardEvent('keydown', {
        key: 'a',
        ctrlKey: true,
        cancelable: true,
      });
      textarea.dispatchEvent(plainEnter);
      textarea.dispatchEvent(ctrlA);

      expect(plainEnter.defaultPrevented).toBe(false);
      expect(ctrlA.defaultPrevented).toBe(false);
      expect(startSpy).not.toHaveBeenCalled();
    });
  });

  describe('provider, model, and max iteration bindings', () => {
    it('renders provider options with availability markers and emits loopProviderChange', async () => {
      await renderWith({
        defaultProviderLabel: 'Claude Code',
        loopProvider: 'gemini',
        availableProviders: [
          makeProvider({ id: 'claude', name: 'Claude Code', found: true }),
          makeProvider({ id: 'gemini', name: 'Gemini CLI', found: true }),
          makeProvider({ id: 'local-cli', name: '', found: false }),
        ],
      });

      const select = getProviderSelect();
      const options = Array.from(select.options);
      expect(options.length).toBe(4);
      expect(options[0].value).toBe('');
      expect(options[0].textContent?.trim()).toBe('Standard (Claude Code)');
      expect(options[1].value).toBe('claude');
      expect(options[1].textContent?.trim()).toBe('✓ Claude Code');
      expect(options[2].value).toBe('gemini');
      expect(options[2].textContent?.trim()).toBe('✓ Gemini CLI');
      expect(options[3].value).toBe('local-cli');
      expect(options[3].textContent?.trim()).toBe('✗ local-cli');
      expect(select.value).toBe('gemini');

      const providerSpy = vi.fn<(providerId: string) => void>();
      component.loopProviderChange.subscribe(providerSpy);

      select.value = 'claude';
      select.dispatchEvent(new Event('change'));
      select.value = '';
      select.dispatchEvent(new Event('change'));

      expect(providerSpy).toHaveBeenNthCalledWith(1, 'claude');
      expect(providerSpy).toHaveBeenNthCalledWith(2, '');
    });

    it('binds model input, renders datalist suggestions with id fallback, and emits loopModelChange', async () => {
      await renderWith({
        loopModel: 'sonnet',
        selectedProviderModels: [
          { id: 'sonnet', label: 'Sonnet 4' },
          { id: 'custom-model', label: '' },
        ],
      });

      const input = getModelInput();
      expect(input.value).toBe('sonnet');
      expect(input.getAttribute('list')).toBe('sd-loop-model-suggestions');

      const datalistOptions = Array.from(
        getRoot().querySelectorAll<HTMLOptionElement>('#sd-loop-model-suggestions option'),
      );
      expect(datalistOptions.length).toBe(2);
      expect(datalistOptions[0].value).toBe('sonnet');
      expect(datalistOptions[0].textContent?.trim()).toBe('Sonnet 4');
      expect(datalistOptions[1].value).toBe('custom-model');
      expect(datalistOptions[1].textContent?.trim()).toBe('custom-model');

      const modelSpy = vi.fn<(model: string) => void>();
      component.loopModelChange.subscribe(modelSpy);

      input.value = 'opus';
      input.dispatchEvent(new Event('input'));

      expect(modelSpy).toHaveBeenCalledTimes(1);
      expect(modelSpy).toHaveBeenCalledWith('opus');

      await renderWith({ selectedProviderModels: [] });
      expect(
        getRoot().querySelectorAll('#sd-loop-model-suggestions option').length,
      ).toBe(0);
    });

    it('renders MAX_ITERATION_CHOICES and emits loopMaxIterationsChange on selection', async () => {
      await renderWith({ loopMaxIterations: 3 });

      const select = getMaxIterationsSelect();
      const options = Array.from(select.options);
      expect(options.length).toBe(MAX_ITERATION_CHOICES.length);
      for (let i = 0; i < MAX_ITERATION_CHOICES.length; i += 1) {
        expect(options[i].value).toBe(String(MAX_ITERATION_CHOICES[i].value));
        expect(options[i].textContent?.trim()).toBe(MAX_ITERATION_CHOICES[i].label);
      }
      expect(select.value).toBe('3');

      const maxIterSpy = vi.fn<(value: unknown) => void>();
      component.loopMaxIterationsChange.subscribe(maxIterSpy);

      select.value = '5';
      select.dispatchEvent(new Event('change'));

      expect(maxIterSpy).toHaveBeenCalledTimes(1);
      expect(maxIterSpy).toHaveBeenCalledWith('5');
    });
  });

  describe('verification and auto-promote option checkboxes', () => {
    it('reflects initial checkbox states and emits changes for fast verify, browser, and auto-promote', async () => {
      await renderWith({
        loopFastVerify: true,
        loopWithBrowser: false,
        loopAutoPromote: false,
      });

      const [fastCheckbox, browserCheckbox, autoPromoteCheckbox] = getCheckboxes();
      expect(fastCheckbox.checked).toBe(true);
      expect(browserCheckbox.checked).toBe(false);
      expect(autoPromoteCheckbox.checked).toBe(false);

      const fastSpy = vi.fn<(checked: boolean) => void>();
      const browserSpy = vi.fn<(checked: boolean) => void>();
      const autoPromoteSpy = vi.fn<(checked: boolean) => void>();
      component.loopFastVerifyChange.subscribe(fastSpy);
      component.loopWithBrowserChange.subscribe(browserSpy);
      component.loopAutoPromoteChange.subscribe(autoPromoteSpy);

      fastCheckbox.click();
      browserCheckbox.click();
      autoPromoteCheckbox.click();

      expect(fastSpy).toHaveBeenCalledWith(false);
      expect(browserSpy).toHaveBeenCalledWith(true);
      expect(autoPromoteSpy).toHaveBeenCalledWith(true);
    });

    it('switches auto-promote warning note and renders configured or fallback prod port', async () => {
      await renderWith({
        loopAutoPromote: false,
        status: makeStatus({ prod: { running: true, healthy: true, port: 3444 } }),
      });

      let note = getRoot().querySelector('.sd-autopromote-note');
      expect(note).not.toBeNull();
      expect(note?.classList.contains('sd-autopromote-note--warn')).toBe(false);
      expect(note?.textContent).toContain('Empfohlen: Aus lassen');

      await renderWith({
        loopAutoPromote: true,
        status: makeStatus({ prod: { running: true, healthy: true, port: 3444 } }),
      });

      note = getRoot().querySelector('.sd-autopromote-note');
      expect(note?.classList.contains('sd-autopromote-note--warn')).toBe(true);
      expect(note?.textContent).toContain('Achtung:');
      expect(note?.textContent).toContain(':3444');

      await renderWith({
        loopAutoPromote: true,
        status: makeStatus({ prod: { running: false, healthy: false, port: 0 } }),
      });

      expect(getRoot().querySelector('.sd-autopromote-note')?.textContent).toContain(':3333');
    });
  });

  describe('start and cancel actions', () => {
    it('disables start button and blocks emission when canStartAutoLoop is false', async () => {
      await renderWith({ canStartAutoLoop: false, startingAutoLoop: false });
      const startSpy = vi.fn<() => void>();
      component.startLoop.subscribe(startSpy);

      const startBtn = getStartButton();
      expect(startBtn.disabled).toBe(true);
      expect(startBtn.getAttribute('aria-busy')).toBeNull();
      expect(startBtn.querySelector('z-spinner')).toBeNull();

      startBtn.click();
      expect(startSpy).not.toHaveBeenCalled();
    });

    it('enables start button and emits startLoop on click when canStartAutoLoop is true', async () => {
      await renderWith({ canStartAutoLoop: true, startingAutoLoop: false });
      const startSpy = vi.fn<() => void>();
      component.startLoop.subscribe(startSpy);

      const startBtn = getStartButton();
      expect(startBtn.disabled).toBe(false);
      expect(startBtn.textContent).toContain('Autonomen Loop starten');

      startBtn.click();
      expect(startSpy).toHaveBeenCalledTimes(1);
    });

    it('shows loading spinner and suppresses clicks while startingAutoLoop is true', async () => {
      await renderWith({ canStartAutoLoop: true, startingAutoLoop: true });
      const startSpy = vi.fn<() => void>();
      component.startLoop.subscribe(startSpy);

      const startBtn = getStartButton();
      expect(startBtn.disabled).toBe(false);
      expect(startBtn.getAttribute('aria-busy')).toBe('true');
      expect(startBtn.getAttribute('aria-disabled')).toBe('true');
      expect(startBtn.querySelector('z-spinner')).not.toBeNull();

      startBtn.click();
      expect(startSpy).not.toHaveBeenCalled();

      await renderWith({ canStartAutoLoop: false, startingAutoLoop: true });
      expect(getStartButton().disabled).toBe(true);
      expect(getStartButton().getAttribute('aria-busy')).toBe('true');
      expect(getStartButton().querySelector('z-spinner')).not.toBeNull();
      getStartButton().click();
      expect(startSpy).not.toHaveBeenCalled();
    });

    it('hides cancel button when idle and emits cancelRun when a run is active', async () => {
      await renderWith({ isAnyRunActive: false, cancelingRun: false });
      expect(getCancelButton()).toBeNull();

      await renderWith({ isAnyRunActive: true, cancelingRun: false });
      const cancelSpy = vi.fn<() => void>();
      component.cancelRun.subscribe(cancelSpy);

      const cancelBtn = getCancelButton();
      expect(cancelBtn).not.toBeNull();
      expect(cancelBtn?.disabled).toBe(false);
      expect(cancelBtn?.textContent).toContain('Abbrechen');
      cancelBtn?.click();
      expect(cancelSpy).toHaveBeenCalledTimes(1);
    });

    it('disables cancel button with loading state while cancelingRun is true', async () => {
      await renderWith({ isAnyRunActive: true, cancelingRun: true });
      const cancelSpy = vi.fn<() => void>();
      component.cancelRun.subscribe(cancelSpy);

      const cancelBtn = getCancelButton();
      expect(cancelBtn).not.toBeNull();
      expect(cancelBtn?.disabled).toBe(true);
      expect(cancelBtn?.getAttribute('aria-busy')).toBe('true');
      expect(cancelBtn?.querySelector('z-spinner')).not.toBeNull();

      cancelBtn?.click();
      expect(cancelSpy).not.toHaveBeenCalled();
    });
  });
});
