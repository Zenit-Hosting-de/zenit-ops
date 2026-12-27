import { provideHttpClient } from '@angular/common/http';
import {
  HttpTestingController,
  provideHttpClientTesting,
} from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type { DeepBrowserTestRunResult } from '../../core/devops-deep-api.service';
import type {
  BrowserStatusInfo,
  BrowserTestScenario,
  BrowserTestStep,
  Workspace,
} from '../../core/models';
import { BrowserE2eTabComponent } from './browser-e2e-tab.component';
import { DEFAULT_BROWSER_URL } from './browser.constants';

interface TabInputs {
  workspace?: Workspace | null;
  status?: BrowserStatusInfo | null;
  targetUrl?: string;
  presets?: readonly BrowserTestScenario[];
  loadingPresets?: boolean;
  savedScenarios?: readonly BrowserTestScenario[];
  loadingSavedScenarios?: boolean;
  activeScenarioId?: string;
  testRuns?: readonly DeepBrowserTestRunResult[];
  loadingTestRuns?: boolean;
  scenarioName?: string;
  scenarioDescription?: string;
  scenarioBaseUrl?: string;
  scenarioViewportWidth?: number;
  scenarioViewportHeight?: number;
  scenarioSteps?: readonly BrowserTestStep[];
  expandedScreenshots?: Readonly<Record<string, boolean>>;
  launchingQa?: boolean;
  launchingFixRunId?: string;
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: '/repos/zenit-ops',
    group: 'platform',
    defaultProvider: 'claude-code',
    createdAt: '2026-12-27T10:00:00Z',
    hasHarness: true,
    hasClaudeDir: false,
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeStatus(
  overrides: Partial<BrowserStatusInfo> = {},
): BrowserStatusInfo {
  return {
    available: true,
    binaryPath: '/usr/bin/chromium',
    running: false,
    viewportWidth: 1440,
    viewportHeight: 900,
    consoleCount: 0,
    consoleErrors: 0,
    networkErrors: 0,
    ...overrides,
  };
}

function makeScenario(
  overrides: Partial<BrowserTestScenario> = {},
): BrowserTestScenario {
  return {
    id: 'sc-1',
    name: 'Cockpit Smoke',
    description: 'Verifies main dashboard rendering.',
    baseUrl: DEFAULT_BROWSER_URL,
    viewportWidth: 1440,
    viewportHeight: 900,
    steps: [
      { action: 'navigate', target: '/' },
      { action: 'assert_no_console_errors' },
    ],
    ...overrides,
  };
}

function makeTestRun(
  overrides: Partial<DeepBrowserTestRunResult> = {},
): DeepBrowserTestRunResult {
  return {
    id: 'run-1',
    workspaceId: 'ws-1',
    scenarioName: 'Cockpit Smoke',
    baseUrl: DEFAULT_BROWSER_URL,
    passed: true,
    totalSteps: 2,
    passedSteps: 2,
    failedSteps: 0,
    durationSec: 1.4,
    steps: [
      {
        index: 0,
        action: 'navigate',
        target: '/',
        passed: true,
        message: 'Loaded',
        durationMs: 320,
      },
      {
        index: 1,
        action: 'assert_no_console_errors',
        passed: true,
        message: 'No console errors',
        durationMs: 85,
      },
    ],
    consoleErrors: [],
    networkErrors: [],
    createdAt: '2026-12-27T11:00:00Z',
    ...overrides,
  };
}

function normalizedText(el: Element | null | undefined): string {
  return (el?.textContent ?? '').replace(/\s+/g, ' ').trim();
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('BrowserE2eTabComponent', () => {
  let fixture: ComponentFixture<BrowserE2eTabComponent>;
  let component: BrowserE2eTabComponent;
  let httpMock: HttpTestingController;
  let toast: ZToast;
  let originalClipboardDescriptor: PropertyDescriptor | undefined;
  let originalExecCommandDescriptor: PropertyDescriptor | undefined;

  const hostEl = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const setInputs = (inputs: TabInputs = {}): void => {
    fixture.componentRef.setInput(
      'targetUrl',
      inputs.targetUrl ?? DEFAULT_BROWSER_URL,
    );
    if ('workspace' in inputs) {
      fixture.componentRef.setInput('workspace', inputs.workspace ?? null);
    }
    if ('status' in inputs) {
      fixture.componentRef.setInput('status', inputs.status ?? null);
    }
    if ('presets' in inputs && inputs.presets !== undefined) {
      fixture.componentRef.setInput('presets', inputs.presets);
    }
    if ('loadingPresets' in inputs && inputs.loadingPresets !== undefined) {
      fixture.componentRef.setInput('loadingPresets', inputs.loadingPresets);
    }
    if ('savedScenarios' in inputs && inputs.savedScenarios !== undefined) {
      fixture.componentRef.setInput('savedScenarios', inputs.savedScenarios);
    }
    if (
      'loadingSavedScenarios' in inputs &&
      inputs.loadingSavedScenarios !== undefined
    ) {
      fixture.componentRef.setInput(
        'loadingSavedScenarios',
        inputs.loadingSavedScenarios,
      );
    }
    if ('activeScenarioId' in inputs && inputs.activeScenarioId !== undefined) {
      fixture.componentRef.setInput(
        'activeScenarioId',
        inputs.activeScenarioId,
      );
    }
    if ('testRuns' in inputs && inputs.testRuns !== undefined) {
      fixture.componentRef.setInput('testRuns', inputs.testRuns);
    }
    if ('loadingTestRuns' in inputs && inputs.loadingTestRuns !== undefined) {
      fixture.componentRef.setInput('loadingTestRuns', inputs.loadingTestRuns);
    }
    if ('scenarioName' in inputs && inputs.scenarioName !== undefined) {
      fixture.componentRef.setInput('scenarioName', inputs.scenarioName);
    }
    if (
      'scenarioDescription' in inputs &&
      inputs.scenarioDescription !== undefined
    ) {
      fixture.componentRef.setInput(
        'scenarioDescription',
        inputs.scenarioDescription,
      );
    }
    if ('scenarioBaseUrl' in inputs && inputs.scenarioBaseUrl !== undefined) {
      fixture.componentRef.setInput('scenarioBaseUrl', inputs.scenarioBaseUrl);
    }
    if (
      'scenarioViewportWidth' in inputs &&
      inputs.scenarioViewportWidth !== undefined
    ) {
      fixture.componentRef.setInput(
        'scenarioViewportWidth',
        inputs.scenarioViewportWidth,
      );
    }
    if (
      'scenarioViewportHeight' in inputs &&
      inputs.scenarioViewportHeight !== undefined
    ) {
      fixture.componentRef.setInput(
        'scenarioViewportHeight',
        inputs.scenarioViewportHeight,
      );
    }
    if ('scenarioSteps' in inputs && inputs.scenarioSteps !== undefined) {
      fixture.componentRef.setInput('scenarioSteps', inputs.scenarioSteps);
    }
    if (
      'expandedScreenshots' in inputs &&
      inputs.expandedScreenshots !== undefined
    ) {
      fixture.componentRef.setInput(
        'expandedScreenshots',
        inputs.expandedScreenshots,
      );
    }
    if ('launchingQa' in inputs && inputs.launchingQa !== undefined) {
      fixture.componentRef.setInput('launchingQa', inputs.launchingQa);
    }
    if (
      'launchingFixRunId' in inputs &&
      inputs.launchingFixRunId !== undefined
    ) {
      fixture.componentRef.setInput(
        'launchingFixRunId',
        inputs.launchingFixRunId,
      );
    }
    fixture.detectChanges();
  };

  const findPanel = (titleFragment: string): HTMLElement => {
    const panels = Array.from(
      hostEl().querySelectorAll<HTMLElement>('z-panel'),
    );
    const match = panels.find((panel) =>
      normalizedText(panel.querySelector('.z-panel__title')).includes(
        titleFragment,
      ),
    );
    if (!match) {
      throw new Error(`Panel containing "${titleFragment}" not found`);
    }
    return match;
  };

  const findButton = (root: ParentNode, label: string): HTMLButtonElement => {
    const match = Array.from(
      root.querySelectorAll<HTMLButtonElement>('button'),
    ).find((btn) => normalizedText(btn).includes(label));
    if (!match) {
      throw new Error(`Button containing "${label}" not found`);
    }
    return match;
  };

  const findButtonByAriaLabel = (label: string): HTMLButtonElement => {
    const match = hostEl().querySelector<HTMLButtonElement>(
      `button[aria-label="${label}"]`,
    );
    if (!match) {
      throw new Error(`Button with aria-label "${label}" not found`);
    }
    return match;
  };

  const restoreClipboardDescriptors = (): void => {
    if (originalClipboardDescriptor) {
      Object.defineProperty(navigator, 'clipboard', originalClipboardDescriptor);
    } else {
      Reflect.deleteProperty(navigator, 'clipboard');
    }
    if (originalExecCommandDescriptor) {
      Object.defineProperty(
        document,
        'execCommand',
        originalExecCommandDescriptor,
      );
    } else {
      Reflect.deleteProperty(document, 'execCommand');
    }
  };

  beforeEach(async () => {
    originalClipboardDescriptor = Object.getOwnPropertyDescriptor(
      navigator,
      'clipboard',
    );
    originalExecCommandDescriptor = Object.getOwnPropertyDescriptor(
      document,
      'execCommand',
    );

    await TestBed.configureTestingModule({
      imports: [BrowserE2eTabComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    toast = TestBed.inject(ZToast);

    vi.spyOn(toast, 'success').mockReturnValue(0);
    vi.spyOn(toast, 'info').mockReturnValue(0);
    vi.spyOn(toast, 'warning').mockReturnValue(0);
    vi.spyOn(toast, 'error').mockReturnValue(0);

    fixture = TestBed.createComponent(BrowserE2eTabComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    httpMock.verify();
    restoreClipboardDescriptors();
    vi.restoreAllMocks();
  });

  describe('no-workspace info alert', () => {
    it('renders the info alert with /setup link and disables workspace actions when workspace is null', async () => {
      setInputs({
        workspace: null,
        status: makeStatus({ available: true }),
        savedScenarios: [makeScenario({ id: 'sc-saved' })],
        presets: [makeScenario({ id: 'preset-1', name: 'Smoke Preset' })],
        scenarioSteps: [{ action: 'navigate', target: '/' }],
      });

      const alert = hostEl().querySelector('z-alert');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--info')).toBe(true);
      expect(alert?.getAttribute('role')).toBe('status');
      expect(alert?.getAttribute('aria-live')).toBe('polite');
      expect(normalizedText(alert)).toContain(
        'Projekt auswählen, um E2E-Tests auszuführen und zu speichern',
      );
      expect(alert?.querySelector('a[href="/setup"]')).not.toBeNull();

      const savedPanel = findPanel('Gespeicherte E2E-Szenarien');
      expect(normalizedText(savedPanel)).toContain(
        'Wähle links ein Projekt aus, um benutzerdefinierte E2E-Szenarien dauerhaft zu speichern',
      );
      expect(findButton(savedPanel, 'Aktualisieren').disabled).toBe(true);
      expect(findButton(savedPanel, 'Szenario speichern').disabled).toBe(true);
      expect(savedPanel.querySelector('.br-preset-card')).toBeNull();

      const presetsPanel = findPanel('1-Klick Test-Vorlagen');
      expect(findButton(presetsPanel, 'Direkt starten').disabled).toBe(true);

      const editorPanel = findPanel('Szenario-Editor');
      expect(findButton(editorPanel, 'Szenario speichern').disabled).toBe(true);
      expect(findButton(editorPanel, 'E2E Browser-Test starten').disabled).toBe(
        true,
      );

      const runsPanel = findPanel('Test-Ergebnisse & Verlauf');
      expect(findButton(runsPanel, 'Verlauf laden').disabled).toBe(true);

      await component.saveEditorScenario();
      await component.deleteSavedScenario(makeScenario({ id: 'sc-saved' }));
      await component.runEditorScenario();
      await component.runPresetDirectly(makeScenario({ id: 'preset-1' }));
      httpMock.expectNone(() => true);
    });

    it('hides the info alert when a workspace is selected', () => {
      setInputs({
        workspace: makeWorkspace(),
        status: makeStatus(),
      });

      expect(hostEl().querySelector('z-alert')).toBeNull();
    });
  });

  describe('empty scenarios and panels', () => {
    it('shows empty states for saved scenarios, presets, steps, and test runs', () => {
      setInputs({
        workspace: makeWorkspace(),
        status: makeStatus(),
        savedScenarios: [],
        presets: [],
        scenarioSteps: [],
        testRuns: [],
      });

      const titles = Array.from(
        hostEl().querySelectorAll('z-empty-state .z-empty__title'),
      ).map((el) => normalizedText(el));

      expect(titles).toEqual([
        'Noch keine gespeicherten E2E-Szenarien',
        'Keine Test-Vorlagen geladen',
        'Noch keine Test-Schritte definiert',
        'Noch keine Browser-Testläufe',
      ]);

      const savedPanel = findPanel('Gespeicherte E2E-Szenarien');
      expect(
        findButton(savedPanel, 'Aktuelles Szenario speichern').disabled,
      ).toBe(true);

      const editorPanel = findPanel('Szenario-Editor');
      expect(findButton(editorPanel, 'E2E Browser-Test starten').disabled).toBe(
        true,
      );
    });

    it('hides saved-scenario and preset empty states while loading flags are active', () => {
      setInputs({
        workspace: makeWorkspace(),
        loadingSavedScenarios: true,
        loadingPresets: true,
        savedScenarios: [],
        presets: [],
      });

      const titles = Array.from(
        hostEl().querySelectorAll('z-empty-state .z-empty__title'),
      ).map((el) => normalizedText(el));

      expect(titles).not.toContain('Noch keine gespeicherten E2E-Szenarien');
      expect(titles).not.toContain('Keine Test-Vorlagen geladen');
    });

    it('emits refresh events for saved scenarios, presets, and test runs', () => {
      const refreshSavedSpy = vi.fn<() => void>();
      const refreshPresetsSpy = vi.fn<(baseUrl: string) => void>();
      const refreshRunsSpy = vi.fn<() => void>();
      component.refreshSavedScenariosRequest.subscribe(refreshSavedSpy);
      component.refreshPresetsRequest.subscribe(refreshPresetsSpy);
      component.refreshTestRunsRequest.subscribe(refreshRunsSpy);

      setInputs({
        workspace: makeWorkspace(),
        scenarioBaseUrl: 'http://127.0.0.1:5173',
      });

      findButton(findPanel('Gespeicherte E2E-Szenarien'), 'Aktualisieren').click();
      findButton(findPanel('1-Klick Test-Vorlagen'), 'Vorlagen aktualisieren').click();
      findButton(findPanel('Test-Ergebnisse & Verlauf'), 'Verlauf laden').click();

      expect(refreshSavedSpy).toHaveBeenCalledTimes(1);
      expect(refreshPresetsSpy).toHaveBeenCalledWith('http://127.0.0.1:5173');
      expect(refreshRunsSpy).toHaveBeenCalledTimes(1);
    });
  });

  describe('adding, reordering, updating, and deleting steps', () => {
    const initialSteps: BrowserTestStep[] = [
      { action: 'navigate', target: '/' },
      { action: 'click', target: 'button.login' },
      { action: 'assert_no_console_errors' },
    ];

    it('emits a new default assert_selector step without mutating the input array', () => {
      const emitted: BrowserTestStep[][] = [];
      component.scenarioStepsChange.subscribe((steps) => emitted.push(steps));

      setInputs({
        workspace: makeWorkspace(),
        scenarioSteps: initialSteps,
      });

      const editorPanel = findPanel('Szenario-Editor');
      findButton(editorPanel, 'Schritt hinzufügen').click();

      expect(emitted).toHaveLength(1);
      expect(emitted[0]).toEqual([
        ...initialSteps,
        { action: 'assert_selector', target: 'main' },
      ]);
      expect(initialSteps).toHaveLength(3);
    });

    it('reorders steps via up/down controls and disables boundary buttons', () => {
      const emitted: BrowserTestStep[][] = [];
      component.scenarioStepsChange.subscribe((steps) => emitted.push(steps));

      setInputs({
        workspace: makeWorkspace(),
        scenarioSteps: initialSteps,
      });

      expect(
        findButtonByAriaLabel('Schritt 1 nach oben verschieben').disabled,
      ).toBe(true);
      expect(
        findButtonByAriaLabel('Schritt 3 nach unten verschieben').disabled,
      ).toBe(true);

      findButtonByAriaLabel('Schritt 2 nach oben verschieben').click();
      expect(emitted[0]).toEqual([
        initialSteps[1],
        initialSteps[0],
        initialSteps[2],
      ]);

      findButtonByAriaLabel('Schritt 2 nach unten verschieben').click();
      expect(emitted[1]).toEqual([
        initialSteps[1],
        initialSteps[2],
        initialSteps[0],
      ]);

      component.moveStep(0, -1);
      component.moveStep(initialSteps.length - 1, 1);
      expect(emitted).toHaveLength(2);
    });

    it('deletes the targeted step via the remove button', () => {
      const emitted: BrowserTestStep[][] = [];
      component.scenarioStepsChange.subscribe((steps) => emitted.push(steps));

      setInputs({
        workspace: makeWorkspace(),
        scenarioSteps: initialSteps,
      });

      findButtonByAriaLabel('Schritt 2 entfernen').click();

      expect(emitted).toEqual([[initialSteps[0], initialSteps[2]]]);
    });

    it('patches step properties and normalizes timeout values', () => {
      const emitted: BrowserTestStep[][] = [];
      component.scenarioStepsChange.subscribe((steps) => emitted.push(steps));

      setInputs({
        workspace: makeWorkspace(),
        scenarioSteps: initialSteps,
      });

      component.updateStep(1, { action: 'type', target: 'input.email', value: 'a@b.de' });
      expect(emitted[0][1]).toEqual({
        action: 'type',
        target: 'input.email',
        value: 'a@b.de',
      });
      expect(initialSteps[1]).toEqual({ action: 'click', target: 'button.login' });

      component.updateStepTimeout(0, '2500');
      component.updateStepTimeout(0, '1200.9');
      component.updateStepTimeout(0, '0');
      component.updateStepTimeout(0, '-10');
      component.updateStepTimeout(0, 'not-a-number');

      expect(emitted[1][0].timeoutMs).toBe(2500);
      expect(emitted[2][0].timeoutMs).toBe(1200);
      expect(emitted[3][0].timeoutMs).toBeUndefined();
      expect(emitted[4][0].timeoutMs).toBeUndefined();
      expect(emitted[5][0].timeoutMs).toBeUndefined();
    });
  });

  describe('saving, loading, and deleting scenarios', () => {
    it('warns without issuing HTTP requests when saving with empty steps or blank base URL', async () => {
      setInputs({
        workspace: makeWorkspace(),
        targetUrl: '   ',
        scenarioBaseUrl: '  ',
        scenarioSteps: [],
      });

      await component.saveEditorScenario();
      expect(toast.warning).toHaveBeenCalledWith(
        'Bitte mindestens einen Test-Schritt hinzufügen.',
      );

      setInputs({
        workspace: makeWorkspace(),
        targetUrl: '   ',
        scenarioBaseUrl: '  ',
        scenarioSteps: [{ action: 'navigate', target: '/' }],
      });

      await component.saveEditorScenario();
      expect(toast.warning).toHaveBeenCalledWith(
        'Bitte eine gültige Base-URL angeben.',
      );
      httpMock.expectNone(() => true);
    });

    it('saves a new scenario with normalized steps and prepends it to savedScenarios', async () => {
      const existing = makeScenario({ id: 'sc-old', name: 'Old Scenario' });
      const saved = makeScenario({
        id: 'sc-new',
        name: 'Custom Flow',
        baseUrl: DEFAULT_BROWSER_URL,
        steps: [{ action: 'navigate', target: '/cockpit', timeoutMs: 4000 }],
      });
      const idChanges: string[] = [];
      const nameChanges: string[] = [];
      const listChanges: BrowserTestScenario[][] = [];

      component.activeScenarioIdChange.subscribe((id) => idChanges.push(id));
      component.scenarioNameChange.subscribe((name) => nameChanges.push(name));
      component.savedScenariosChange.subscribe((list) => listChanges.push(list));

      setInputs({
        workspace: makeWorkspace({ id: 'ws-1' }),
        savedScenarios: [existing],
        scenarioName: '  Custom Flow  ',
        scenarioDescription: '   ',
        scenarioBaseUrl: '',
        targetUrl: `  ${DEFAULT_BROWSER_URL}  `,
        scenarioViewportWidth: 1280,
        scenarioViewportHeight: 720,
        scenarioSteps: [
          {
            action: 'navigate',
            target: '  /cockpit  ',
            value: '   ',
            timeoutMs: 4000,
          },
          {
            action: 'assert_no_console_errors',
            timeoutMs: 0,
          },
        ],
      });

      const editorPanel = findPanel('Szenario-Editor');
      findButton(editorPanel, 'Szenario speichern').click();

      expect(component.savingScenario()).toBe(true);
      const req = httpMock.expectOne('/api/workspaces/ws-1/browser/scenarios');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        id: undefined,
        name: 'Custom Flow',
        description: undefined,
        baseUrl: DEFAULT_BROWSER_URL,
        viewportWidth: 1280,
        viewportHeight: 720,
        steps: [
          { action: 'navigate', target: '/cockpit', timeoutMs: 4000 },
          { action: 'assert_no_console_errors' },
        ],
      });
      req.flush({ scenario: saved });

      await Promise.resolve();
      await fixture.whenStable();
      fixture.detectChanges();

      expect(component.savingScenario()).toBe(false);
      expect(idChanges).toEqual(['sc-new']);
      expect(nameChanges).toEqual(['Custom Flow']);
      expect(listChanges).toEqual([[saved, existing]]);
      expect(toast.success).toHaveBeenCalledWith(
        'Szenario „Custom Flow“ dauerhaft gespeichert.',
      );
    });

    it('updates an existing saved scenario in place and falls back to default name when blank', async () => {
      const existing = makeScenario({ id: 'sc-1', name: 'Original Name' });
      const other = makeScenario({ id: 'sc-2', name: 'Other Scenario' });
      const updated = makeScenario({
        id: 'sc-1',
        name: 'Benutzerdefinierter E2E-Test',
      });
      const listChanges: BrowserTestScenario[][] = [];
      component.savedScenariosChange.subscribe((list) => listChanges.push(list));

      setInputs({
        workspace: makeWorkspace({ id: 'ws-1' }),
        savedScenarios: [existing, other],
        activeScenarioId: 'sc-1',
        scenarioName: '   ',
        scenarioDescription: '  Check login  ',
        scenarioBaseUrl: 'http://127.0.0.1:4200',
        scenarioSteps: [{ action: 'navigate', target: '/login' }],
      });

      const savePromise = component.saveEditorScenario();
      const req = httpMock.expectOne('/api/workspaces/ws-1/browser/scenarios');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        id: 'sc-1',
        name: 'Benutzerdefinierter E2E-Test',
        description: 'Check login',
        baseUrl: 'http://127.0.0.1:4200',
        viewportWidth: 1440,
        viewportHeight: 900,
        steps: [{ action: 'navigate', target: '/login' }],
      });
      req.flush({ scenario: updated });
      await savePromise;

      expect(listChanges).toEqual([[updated, other]]);
    });

    it('surfaces extracted error toast and resets savingScenario when save fails', async () => {
      const listChanges: BrowserTestScenario[][] = [];
      component.savedScenariosChange.subscribe((list) => listChanges.push(list));

      setInputs({
        workspace: makeWorkspace({ id: 'ws-1' }),
        scenarioSteps: [{ action: 'navigate', target: '/' }],
      });

      const savePromise = component.saveEditorScenario();
      const req = httpMock.expectOne('/api/workspaces/ws-1/browser/scenarios');
      req.flush(
        { error: 'Scenario store read-only' },
        { status: 500, statusText: 'Internal Server Error' },
      );
      await savePromise;

      expect(component.savingScenario()).toBe(false);
      expect(listChanges).toHaveLength(0);
      expect(toast.error).toHaveBeenCalledWith('Scenario store read-only');
    });

    it('loads a saved scenario into the editor with cloned steps and highlights the active card', () => {
      const saved = makeScenario({
        id: 'sc-active',
        name: 'Auth Smoke',
        description: undefined,
        baseUrl: '',
        viewportWidth: undefined,
        viewportHeight: undefined,
        steps: [{ action: 'navigate', target: '/auth' }],
      });

      const idChanges: string[] = [];
      const nameChanges: string[] = [];
      const descChanges: string[] = [];
      const urlChanges: string[] = [];
      const widthChanges: number[] = [];
      const heightChanges: number[] = [];
      const stepChanges: BrowserTestStep[][] = [];

      component.activeScenarioIdChange.subscribe((v) => idChanges.push(v));
      component.scenarioNameChange.subscribe((v) => nameChanges.push(v));
      component.scenarioDescriptionChange.subscribe((v) => descChanges.push(v));
      component.scenarioBaseUrlChange.subscribe((v) => urlChanges.push(v));
      component.scenarioViewportWidthChange.subscribe((v) =>
        widthChanges.push(v),
      );
      component.scenarioViewportHeightChange.subscribe((v) =>
        heightChanges.push(v),
      );
      component.scenarioStepsChange.subscribe((v) => stepChanges.push(v));

      setInputs({
        workspace: makeWorkspace(),
        savedScenarios: [saved],
        activeScenarioId: 'sc-active',
        targetUrl: 'http://127.0.0.1:4200',
      });

      const savedPanel = findPanel('Gespeicherte E2E-Szenarien');
      const card = savedPanel.querySelector('.br-preset-card');
      expect(card?.classList.contains('br-preset-card--active')).toBe(true);
      expect(normalizedText(card)).toContain('Im Editor');

      findButton(card ?? savedPanel, 'Laden').click();

      expect(idChanges).toEqual(['sc-active']);
      expect(nameChanges).toEqual(['Auth Smoke']);
      expect(descChanges).toEqual(['']);
      expect(urlChanges).toEqual(['http://127.0.0.1:4200']);
      expect(widthChanges).toEqual([1440]);
      expect(heightChanges).toEqual([900]);
      expect(stepChanges).toEqual([[{ action: 'navigate', target: '/auth' }]]);
      expect(stepChanges[0][0]).not.toBe(saved.steps[0]);
      expect(toast.info).toHaveBeenCalledWith(
        'Gespeichertes Szenario „Auth Smoke“ geladen.',
      );

      const editorPanel = findPanel('Szenario-Editor');
      expect(normalizedText(editorPanel)).toContain('Gespeichert');
      findButton(editorPanel, 'Neu').click();

      expect(idChanges[1]).toBe('');
      expect(nameChanges[1]).toBe('Neues E2E-Szenario');
      expect(descChanges[1]).toBe('');
    });

    it('loads a preset scenario into the editor clearing activeScenarioId', () => {
      const preset = makeScenario({
        id: 'preset-smoke',
        name: 'Responsive Check',
        description: 'Checks mobile viewport.',
        baseUrl: 'http://127.0.0.1:3333',
        viewportWidth: 390,
        viewportHeight: 844,
        steps: [{ action: 'viewport', target: '390x844' }],
      });
      const idChanges: string[] = [];
      const nameChanges: string[] = [];
      const widthChanges: number[] = [];
      const heightChanges: number[] = [];
      const stepChanges: BrowserTestStep[][] = [];

      component.activeScenarioIdChange.subscribe((v) => idChanges.push(v));
      component.scenarioNameChange.subscribe((v) => nameChanges.push(v));
      component.scenarioViewportWidthChange.subscribe((v) =>
        widthChanges.push(v),
      );
      component.scenarioViewportHeightChange.subscribe((v) =>
        heightChanges.push(v),
      );
      component.scenarioStepsChange.subscribe((v) => stepChanges.push(v));

      setInputs({
        workspace: makeWorkspace(),
        presets: [preset],
        activeScenarioId: 'sc-existing',
      });

      findButton(findPanel('1-Klick Test-Vorlagen'), 'Szenario laden').click();

      expect(idChanges).toEqual(['']);
      expect(nameChanges).toEqual(['Responsive Check']);
      expect(widthChanges).toEqual([390]);
      expect(heightChanges).toEqual([844]);
      expect(stepChanges).toEqual([[{ action: 'viewport', target: '390x844' }]]);
      expect(stepChanges[0][0]).not.toBe(preset.steps[0]);
      expect(toast.info).toHaveBeenCalledWith(
        'Szenario „Responsive Check“ in den Editor geladen.',
      );
    });

    it('deletes the active saved scenario, clears activeScenarioId, and handles delete errors', async () => {
      const first = makeScenario({ id: 'sc-1', name: 'Delete Me' });
      const second = makeScenario({ id: 'sc-2', name: 'Keep Me' });
      const listChanges: BrowserTestScenario[][] = [];
      const idChanges: string[] = [];

      component.savedScenariosChange.subscribe((list) => listChanges.push(list));
      component.activeScenarioIdChange.subscribe((id) => idChanges.push(id));

      setInputs({
        workspace: makeWorkspace({ id: 'ws-1' }),
        savedScenarios: [first, second],
        activeScenarioId: 'sc-1',
      });

      const deletePromise = component.deleteActiveScenario();
      expect(component.deletingScenarioId()).toBe('sc-1');

      const deleteReq = httpMock.expectOne(
        '/api/workspaces/ws-1/browser/scenarios/sc-1',
      );
      expect(deleteReq.request.method).toBe('DELETE');
      deleteReq.flush({ deleted: 'sc-1' });
      await deletePromise;

      expect(component.deletingScenarioId()).toBe('');
      expect(listChanges).toEqual([[second]]);
      expect(idChanges).toEqual(['']);
      expect(toast.success).toHaveBeenCalledWith(
        'Szenario „Delete Me“ gelöscht.',
      );

      const failPromise = component.deleteSavedScenario(second);
      const failReq = httpMock.expectOne(
        '/api/workspaces/ws-1/browser/scenarios/sc-2',
      );
      failReq.flush(
        { error: 'Delete rejected' },
        { status: 500, statusText: 'Internal Server Error' },
      );
      await failPromise;

      expect(component.deletingScenarioId()).toBe('');
      expect(toast.error).toHaveBeenCalledWith('Delete rejected');
    });
  });

  describe('running scenarios and recording output', () => {
    it('validates baseUrl and steps before running the editor scenario', async () => {
      setInputs({
        workspace: makeWorkspace(),
        status: makeStatus({ available: true }),
        targetUrl: '  ',
        scenarioBaseUrl: '  ',
        scenarioSteps: [{ action: 'navigate', target: '/' }],
      });

      await component.runEditorScenario();
      expect(toast.warning).toHaveBeenCalledWith(
        'Bitte eine gültige Base-URL angeben.',
      );

      setInputs({
        workspace: makeWorkspace(),
        status: makeStatus({ available: true }),
        targetUrl: DEFAULT_BROWSER_URL,
        scenarioSteps: [],
      });

      await component.runEditorScenario();
      expect(toast.warning).toHaveBeenCalledWith(
        'Bitte mindestens einen Test-Schritt hinzufügen.',
      );
      httpMock.expectNone(() => true);
    });

    it('runs editor scenario, emits recorded run, screenshot, and quiet status refresh on pass', async () => {
      const shot = 'data:image/png;base64,ZmFrZQ==';
      const runResult = makeTestRun({
        id: 'run-pass',
        scenarioName: 'Smoke Pass',
        passed: true,
        totalSteps: 2,
        passedSteps: 2,
        failedSteps: 0,
        finalScreenshot: shot,
      });
      const recorded: DeepBrowserTestRunResult[] = [];
      const shots: string[] = [];
      const statusRefreshSpy = vi.fn<() => void>();

      component.testRunRecorded.subscribe((run) => recorded.push(run));
      component.screenshotCaptured.subscribe((dataUrl) => shots.push(dataUrl));
      component.refreshStatusQuietRequest.subscribe(statusRefreshSpy);

      setInputs({
        workspace: makeWorkspace({ id: 'ws-1' }),
        status: makeStatus({ available: true }),
        scenarioName: '  Smoke Pass  ',
        scenarioBaseUrl: 'http://127.0.0.1:4200',
        scenarioSteps: [
          { action: 'navigate', target: '  /  ' },
          { action: 'assert_no_console_errors' },
        ],
      });

      findButton(findPanel('Szenario-Editor'), 'E2E Browser-Test starten').click();
      expect(component.runningTest()).toBe(true);

      const req = httpMock.expectOne('/api/workspaces/ws-1/browser/test');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        id: expect.stringMatching(/^custom-\d+$/) as unknown as string,
        name: 'Smoke Pass',
        description: undefined,
        baseUrl: 'http://127.0.0.1:4200',
        viewportWidth: 1440,
        viewportHeight: 900,
        steps: [
          { action: 'navigate', target: '/' },
          { action: 'assert_no_console_errors' },
        ],
      });
      req.flush({ run: runResult });

      await Promise.resolve();
      await fixture.whenStable();
      fixture.detectChanges();

      expect(component.runningTest()).toBe(false);
      expect(recorded).toEqual([runResult]);
      expect(shots).toEqual([shot]);
      expect(statusRefreshSpy).toHaveBeenCalledTimes(1);
      expect(toast.success).toHaveBeenCalledWith(
        'E2E-Test „Smoke Pass“ bestanden (2/2 Schritte).',
      );
    });

    it('runs a preset directly, tracks runningPresetId, emits failure toast without screenshot, and handles HTTP errors', async () => {
      const preset = makeScenario({
        id: 'preset-1',
        name: 'Direct Preset',
        baseUrl: '',
        steps: [{ action: 'navigate', target: '/status' }],
      });
      const failedRun = makeTestRun({
        id: 'run-fail',
        scenarioName: 'Direct Preset',
        passed: false,
        totalSteps: 1,
        passedSteps: 0,
        failedSteps: 1,
        finalScreenshot: undefined,
      });
      const recorded: DeepBrowserTestRunResult[] = [];
      const shots: string[] = [];
      const statusRefreshSpy = vi.fn<() => void>();

      component.testRunRecorded.subscribe((run) => recorded.push(run));
      component.screenshotCaptured.subscribe((dataUrl) => shots.push(dataUrl));
      component.refreshStatusQuietRequest.subscribe(statusRefreshSpy);

      setInputs({
        workspace: makeWorkspace({ id: 'ws-1' }),
        status: makeStatus({ available: true }),
        presets: [preset],
        targetUrl: 'http://127.0.0.1:8080',
      });

      const runPromise = component.runPresetDirectly(preset);
      expect(component.runningTest()).toBe(true);
      expect(component.runningPresetId()).toBe('preset-1');

      const req = httpMock.expectOne('/api/workspaces/ws-1/browser/test');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        ...preset,
        baseUrl: 'http://127.0.0.1:8080',
        steps: [{ action: 'navigate', target: '/status' }],
      });
      req.flush({ run: failedRun });
      await runPromise;

      expect(component.runningTest()).toBe(false);
      expect(component.runningPresetId()).toBe('');
      expect(recorded).toEqual([failedRun]);
      expect(shots).toHaveLength(0);
      expect(statusRefreshSpy).toHaveBeenCalledTimes(1);
      expect(toast.error).toHaveBeenCalledWith(
        'E2E-Test „Direct Preset“ fehlgeschlagen (1 Fehler).',
      );

      const errorPromise = component.runPresetDirectly(preset);
      const errReq = httpMock.expectOne('/api/workspaces/ws-1/browser/test');
      errReq.flush(
        { error: 'Browser crashed' },
        { status: 502, statusText: 'Bad Gateway' },
      );
      await errorPromise;

      expect(component.runningTest()).toBe(false);
      expect(component.runningPresetId()).toBe('');
      expect(recorded).toHaveLength(1);
      expect(toast.error).toHaveBeenCalledWith('Browser crashed');
    });

    it('renders passed and failed runs, toggles screenshots, emits QA handoff actions, and copies formatted response bodies', async () => {
      const writeText = vi
        .fn<(data: string) => Promise<void>>()
        .mockResolvedValue(undefined);
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: { writeText },
      });

      const passedRun = makeTestRun({
        id: 'run-ok',
        scenarioName: 'Passed Run',
        passed: true,
        durationSec: 1.4,
        finalScreenshot: 'data:image/png;base64,ok==',
      });
      const failedRun = makeTestRun({
        id: 'run-err',
        scenarioName: 'Failed Run',
        passed: false,
        totalSteps: 1,
        passedSteps: 0,
        failedSteps: 1,
        steps: [
          {
            index: 0,
            action: 'assert_no_network_errors',
            passed: false,
            message: 'HTTP 500 detected',
            durationMs: 210,
          },
        ],
        consoleErrors: [
          {
            level: 'error',
            text: 'Unhandled rejection',
            timestamp: '2026-12-27T11:05:00Z',
          },
        ],
        networkErrors: [
          {
            url: `${DEFAULT_BROWSER_URL}/api/fail`,
            method: 'POST',
            status: 500,
            errorText: 'Internal Server Error',
            responseBody: '{"detail":"boom"}',
            timestamp: '2026-12-27T11:05:01Z',
          },
        ],
      });

      const expandedChanges: Record<string, boolean>[] = [];
      const prepareEvents: DeepBrowserTestRunResult[] = [];
      const launchEvents: DeepBrowserTestRunResult[] = [];

      component.expandedScreenshotsChange.subscribe((map) =>
        expandedChanges.push(map),
      );
      component.prepareQaForRun.subscribe((run) => prepareEvents.push(run));
      component.launchQaForRun.subscribe((run) => launchEvents.push(run));

      setInputs({
        workspace: makeWorkspace(),
        testRuns: [passedRun, failedRun],
        expandedScreenshots: {},
      });

      const cards = Array.from(
        hostEl().querySelectorAll<HTMLElement>('.br-run-card'),
      );
      expect(cards).toHaveLength(2);
      expect(cards[0].classList.contains('br-run-card--passed')).toBe(true);
      expect(normalizedText(cards[0])).toContain('Bestanden');
      expect(normalizedText(cards[0])).toContain('2 / 2 Schritte');
      expect(normalizedText(cards[0])).toContain('1,4 s');
      expect(cards[0].querySelector('.br-run-fix-bar')).toBeNull();
      expect(cards[0].querySelector('details.z-disclosure')?.hasAttribute('open')).toBe(
        true,
      );

      findButton(cards[0], 'Vergrößern').click();
      expect(expandedChanges).toEqual([{ 'run-ok': true }]);

      setInputs({
        workspace: makeWorkspace(),
        testRuns: [passedRun, failedRun],
        expandedScreenshots: { 'run-ok': true },
      });

      const refreshedFirstCard =
        hostEl().querySelector<HTMLElement>('.br-run-card');
      expect(
        refreshedFirstCard
          ?.querySelector('.br-thumb-img')
          ?.classList.contains('br-thumb-img--expanded'),
      ).toBe(true);
      expect(normalizedText(refreshedFirstCard)).toContain('Verkleinern');

      const failedCard =
        hostEl().querySelectorAll<HTMLElement>('.br-run-card')[1];
      expect(failedCard.classList.contains('br-run-card--failed')).toBe(true);
      expect(normalizedText(failedCard)).toContain('Fehlgeschlagen');
      expect(normalizedText(failedCard)).toContain('Console: 1');
      expect(normalizedText(failedCard)).toContain('Netzwerk: 1');
      expect(normalizedText(failedCard)).toContain('Unhandled rejection');
      expect(normalizedText(failedCard)).toContain('Internal Server Error');

      const bodyPre = failedCard.querySelector('.br-net-body-pre');
      expect(bodyPre?.textContent).toBe('{\n  "detail": "boom"\n}');

      findButton(failedCard, 'Fehler mit QA-Test-Agent analysieren').click();
      findButton(failedCard, 'Sofort starten').click();
      expect(prepareEvents).toEqual([failedRun]);
      expect(launchEvents).toEqual([failedRun]);

      findButton(failedCard, 'Kopieren').click();
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
      expect(writeText).toHaveBeenCalledWith('{\n  "detail": "boom"\n}');
      expect(toast.success).toHaveBeenCalledWith(
        'Response-Body in die Zwischenablage kopiert.',
      );

      writeText.mockRejectedValueOnce(new Error('denied'));
      Object.defineProperty(document, 'execCommand', {
        configurable: true,
        value: () => false,
      });
      await component.copyText('payload', 'Response-Body');
      expect(toast.error).toHaveBeenCalledWith(
        'Kopieren in die Zwischenablage fehlgeschlagen.',
      );
    });
  });
});
