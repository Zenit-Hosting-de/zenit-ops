import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { LayerConfig, ProviderStatus } from '../../core/models';
import { WIZARD_STACK_CHIPS } from './onboarding-ui.util';
import type { SolutionTopology } from './onboarding-ui.util';
import { WizardTopologyStepComponent } from './wizard-topology-step.component';

interface TopologyStepInputs {
  wizardMode: string;
  projectName: string;
  projectGroup: string;
  selectedProvider: string;
  providers: readonly ProviderStatus[];
  solutionTopology: SolutionTopology;
  allowFrontendToUILib: boolean;
  triggerOnlyOnAPI: boolean;
  computedLayers: readonly LayerConfig[];
  autoTargetClientLabels: string;
  advancedOpen: boolean;
  runHarness: boolean;
  autoOptimizeRepos: boolean;
  installRecommendedSubagents: boolean;
  useWorktrees: boolean;
  autoProvisionAIEnv: boolean;
  launchAIArchitect: boolean;
  selectedWizardStacks: readonly string[];
  projectHint: string;
  submitting: boolean;
}

function makeProvider(overrides: Partial<ProviderStatus> = {}): ProviderStatus {
  return {
    id: 'antigravity',
    name: 'Antigravity',
    binary: 'agy',
    found: true,
    flags: [],
    ...overrides,
  };
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'acme-backend',
    name: 'acme-backend',
    role: 'backend',
    path: '/srv/acme/acme-backend',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 6,
    ...overrides,
  };
}

function makeDefaultProviders(): ProviderStatus[] {
  return [
    makeProvider({ id: 'antigravity', name: 'Antigravity', binary: 'agy', found: true }),
    makeProvider({ id: 'claude-code', name: 'Claude Code', binary: 'claude', found: true }),
    makeProvider({ id: 'codex', name: 'Codex', binary: 'codex', found: false }),
  ];
}

function makeHubLayers(): LayerConfig[] {
  return [
    makeLayer({
      id: 'steuerer',
      name: 'Hub Orchestrator',
      role: 'orchestrator',
      access: 'read-only',
      path: '/srv/acme',
      provider: 'antigravity',
      model: 'gemini-4-neon',
      useWorktree: false,
      triggers: ['acme-backend', 'acme-frontend', 'acme-ui'],
      canRequest: ['acme-backend', 'acme-frontend', 'acme-ui'],
      requireApproval: false,
    }),
    makeLayer({
      id: 'acme-backend',
      name: 'acme-backend',
      role: 'backend',
      path: '/srv/acme/acme-backend',
      provider: 'claude-code',
      model: '',
      useWorktree: true,
      triggers: [],
      canRequest: ['steuerer'],
      requireApproval: false,
    }),
    makeLayer({
      id: 'acme-frontend',
      name: 'acme-frontend',
      role: 'frontend',
      path: '/srv/acme/acme-frontend',
      provider: '',
      model: '',
      useWorktree: true,
      triggers: [],
      canRequest: ['acme-ui', 'steuerer'],
      requireApproval: false,
    }),
    makeLayer({
      id: 'acme-ui',
      name: 'acme-ui',
      role: '',
      path: '/srv/acme/acme-ui',
      provider: 'antigravity',
      model: 'gemini-4-hydrogen',
      useWorktree: false,
      triggers: [],
      canRequest: ['steuerer'],
      requireApproval: true,
    }),
  ];
}

function makeDefaultInputs(): TopologyStepInputs {
  return {
    wizardMode: 'solution',
    projectName: 'Acme Platform',
    projectGroup: 'Produkte',
    selectedProvider: 'antigravity',
    providers: makeDefaultProviders(),
    solutionTopology: 'steuerer-hub',
    allowFrontendToUILib: true,
    triggerOnlyOnAPI: false,
    computedLayers: makeHubLayers(),
    autoTargetClientLabels: '.agent/, Cursor, Antigravity',
    advancedOpen: false,
    runHarness: true,
    autoOptimizeRepos: true,
    installRecommendedSubagents: true,
    useWorktrees: true,
    autoProvisionAIEnv: true,
    launchAIArchitect: false,
    selectedWizardStacks: [],
    projectHint: '',
    submitting: false,
  };
}

function toggleCheckbox(input: HTMLInputElement, checked: boolean): void {
  input.checked = checked;
  input.dispatchEvent(new Event('change'));
}

function setInputValue(input: HTMLInputElement, value: string): void {
  input.value = value;
  input.dispatchEvent(new Event('input'));
}

function setSelectValue(select: HTMLSelectElement, value: string): void {
  select.value = value;
  select.dispatchEvent(new Event('change'));
}

function requireElement<T extends Element>(el: T | null, description: string): T {
  expect(el, description).not.toBeNull();
  if (!el) {
    throw new Error(`Expected element to exist: ${description}`);
  }
  return el;
}

function requireButton(root: ParentNode, label: string): HTMLButtonElement {
  const button = Array.from(root.querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
    (btn.textContent ?? '').includes(label),
  );
  expect(button, `button "${label}"`).toBeDefined();
  if (!button) {
    throw new Error(`Expected button "${label}" to exist`);
  }
  return button;
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('WizardTopologyStepComponent', () => {
  let fixture: ComponentFixture<WizardTopologyStepComponent>;
  let component: WizardTopologyStepComponent;

  const root = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    root().querySelector<T>(selector);

  const getAllEl = <T extends HTMLElement>(selector: string): T[] =>
    Array.from(root().querySelectorAll<T>(selector));

  const getCheckbox = (ariaLabel: string): HTMLInputElement =>
    requireElement(
      getEl<HTMLInputElement>(`z-checkbox input[type="checkbox"][aria-label="${ariaLabel}"]`),
      `checkbox "${ariaLabel}"`,
    );

  const applyInputs = (overrides: Partial<TopologyStepInputs> = {}): void => {
    for (const [key, value] of Object.entries(overrides)) {
      if (value !== undefined) {
        fixture.componentRef.setInput(key, value);
      }
    }
    fixture.detectChanges();
  };

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [WizardTopologyStepComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(WizardTopologyStepComponent);
    component = fixture.componentInstance;
    applyInputs(makeDefaultInputs());
  });

  afterEach(() => {
    fixture.destroy();
    vi.restoreAllMocks();
  });

  describe('topology selection and mode visibility', () => {
    it('renders steuerer-hub as active by default with matching aria-pressed and hub exception row', () => {
      const cards = getAllEl<HTMLButtonElement>('.wiz-topo-card');
      expect(cards).toHaveLength(2);

      const hubCard = cards[0];
      const directCard = cards[1];
      expect(hubCard.getAttribute('aria-pressed')).toBe('true');
      expect(hubCard.classList.contains('wiz-topo-card--active')).toBe(true);
      expect(directCard.getAttribute('aria-pressed')).toBe('false');
      expect(directCard.classList.contains('wiz-topo-card--active')).toBe(false);

      expect(
        getEl('z-checkbox input[aria-label="Ausnahme erlauben: Frontend darf UI-Library direkt anfragen"]'),
      ).not.toBeNull();
      expect(
        getEl('z-checkbox input[aria-label="Downstream nur bei echten API-Änderungen triggern"]'),
      ).toBeNull();
      expect(root().textContent).toContain('Hub-Isolation');
      expect(root().textContent).not.toContain('API-Diff');
    });

    it('emits solutionTopologyChange and switches aria-pressed, active class, and option row', () => {
      const emitted: SolutionTopology[] = [];
      const sub = component.solutionTopologyChange.subscribe((value: SolutionTopology) =>
        emitted.push(value),
      );

      const cards = getAllEl<HTMLButtonElement>('.wiz-topo-card');
      cards[1].click();
      expect(emitted).toEqual(['direct']);

      applyInputs({ solutionTopology: 'direct' });
      expect(cards[0].getAttribute('aria-pressed')).toBe('false');
      expect(cards[0].classList.contains('wiz-topo-card--active')).toBe(false);
      expect(cards[1].getAttribute('aria-pressed')).toBe('true');
      expect(cards[1].classList.contains('wiz-topo-card--active')).toBe(true);

      expect(
        getEl('z-checkbox input[aria-label="Ausnahme erlauben: Frontend darf UI-Library direkt anfragen"]'),
      ).toBeNull();
      expect(
        getEl('z-checkbox input[aria-label="Downstream nur bei echten API-Änderungen triggern"]'),
      ).not.toBeNull();
      expect(root().textContent).toContain('API-Diff');
      expect(root().textContent).not.toContain('Hub-Isolation');

      cards[0].click();
      expect(emitted).toEqual(['direct', 'steuerer-hub']);

      applyInputs({ solutionTopology: 'steuerer-hub' });
      expect(cards[0].getAttribute('aria-pressed')).toBe('true');
      expect(cards[1].getAttribute('aria-pressed')).toBe('false');
      sub.unsubscribe();
    });

    it('hides topology selector, layer preview, and worktrees option in single mode', () => {
      applyInputs({ wizardMode: 'single' });

      expect(getAllEl('.wiz-topo-card')).toHaveLength(0);
      expect(getEl('.ops-pipe-chain')).toBeNull();
      expect(
        getEl('z-checkbox input[aria-label="Isolierte git worktrees pro Agent aktivieren"]'),
      ).toBeNull();
      expect(getEl('.wiz-express-summary')?.textContent).not.toContain('Isolierte Worktrees');
    });
  });

  describe('checkbox toggles and disabled states', () => {
    it('emits allowFrontendToUILibChange in steuerer-hub mode and triggerOnlyOnAPIChange in direct mode', () => {
      const uiLibEvents: boolean[] = [];
      const apiOnlyEvents: boolean[] = [];
      const uiLibSub = component.allowFrontendToUILibChange.subscribe((value: boolean) =>
        uiLibEvents.push(value),
      );
      const apiSub = component.triggerOnlyOnAPIChange.subscribe((value: boolean) =>
        apiOnlyEvents.push(value),
      );

      const uiLibCheck = getCheckbox(
        'Ausnahme erlauben: Frontend darf UI-Library direkt anfragen',
      );
      expect(uiLibCheck.checked).toBe(true);
      toggleCheckbox(uiLibCheck, false);
      expect(uiLibEvents).toEqual([false]);

      applyInputs({ allowFrontendToUILib: false });
      expect(uiLibCheck.checked).toBe(false);

      applyInputs({ solutionTopology: 'direct', triggerOnlyOnAPI: false });
      const apiOnlyCheck = getCheckbox('Downstream nur bei echten API-Änderungen triggern');
      expect(apiOnlyCheck.checked).toBe(false);
      toggleCheckbox(apiOnlyCheck, true);
      expect(apiOnlyEvents).toEqual([true]);

      applyInputs({ triggerOnlyOnAPI: true });
      expect(apiOnlyCheck.checked).toBe(true);

      uiLibSub.unsubscribe();
      apiSub.unsubscribe();
    });

    it('toggles all advanced setup checkboxes and emits their change outputs', () => {
      const harnessEvents: boolean[] = [];
      const optimizeEvents: boolean[] = [];
      const subagentsEvents: boolean[] = [];
      const worktreesEvents: boolean[] = [];
      const autoProvisionEvents: boolean[] = [];
      const architectEvents: boolean[] = [];

      const subs = [
        component.runHarnessChange.subscribe((v: boolean) => harnessEvents.push(v)),
        component.autoOptimizeReposChange.subscribe((v: boolean) => optimizeEvents.push(v)),
        component.installRecommendedSubagentsChange.subscribe((v: boolean) =>
          subagentsEvents.push(v),
        ),
        component.useWorktreesChange.subscribe((v: boolean) => worktreesEvents.push(v)),
        component.autoProvisionAIEnvChange.subscribe((v: boolean) => autoProvisionEvents.push(v)),
        component.launchAIArchitectChange.subscribe((v: boolean) => architectEvents.push(v)),
      ];

      applyInputs({ advancedOpen: true });

      const harnessCheck = getCheckbox('1-Klick Harness in allen Repos anlegen');
      const optimizeCheck = getCheckbox('Code Knowledge Graph und AI-Readiness einrichten');
      const subagentsCheck = getCheckbox('Empfohlene Spezialisten-Subagents installieren');
      const worktreesCheck = getCheckbox('Isolierte git worktrees pro Agent aktivieren');
      const autoProvisionCheck = getCheckbox('MCP-Server und Stack-Regeln automatisch einrichten');
      const architectCheck = getCheckbox('Zusätzlich autonomen KI-Architekt starten');

      expect(harnessCheck.checked).toBe(true);
      expect(optimizeCheck.checked).toBe(true);
      expect(subagentsCheck.checked).toBe(true);
      expect(worktreesCheck.checked).toBe(true);
      expect(autoProvisionCheck.checked).toBe(true);
      expect(architectCheck.checked).toBe(false);
      expect(architectCheck.disabled).toBe(false);

      toggleCheckbox(harnessCheck, false);
      toggleCheckbox(optimizeCheck, false);
      toggleCheckbox(subagentsCheck, false);
      toggleCheckbox(worktreesCheck, false);
      toggleCheckbox(autoProvisionCheck, false);
      toggleCheckbox(architectCheck, true);

      expect(harnessEvents).toEqual([false]);
      expect(optimizeEvents).toEqual([false]);
      expect(subagentsEvents).toEqual([false]);
      expect(worktreesEvents).toEqual([false]);
      expect(autoProvisionEvents).toEqual([false]);
      expect(architectEvents).toEqual([true]);

      for (const sub of subs) {
        sub.unsubscribe();
      }
    });

    it('disables the launchAIArchitect checkbox row when autoProvisionAIEnv is false', () => {
      applyInputs({ advancedOpen: true, autoProvisionAIEnv: false, launchAIArchitect: false });

      const architectCheck = getCheckbox('Zusätzlich autonomen KI-Architekt starten');
      const row = requireElement(
        architectCheck.closest<HTMLElement>('.ops-check-row'),
        'launchAIArchitect check row',
      );
      expect(architectCheck.disabled).toBe(true);
      expect(row.classList.contains('wiz-check-row--disabled')).toBe(true);

      applyInputs({ autoProvisionAIEnv: true });
      expect(architectCheck.disabled).toBe(false);
      expect(row.classList.contains('wiz-check-row--disabled')).toBe(false);
    });
  });

  describe('layer preview rendering', () => {
    it('renders layer count, role badges, provider fallback, capability badges, relations, and connectors', () => {
      applyInputs({ selectedProvider: 'codex' });

      expect(root().textContent).toContain('Vorschau der automatisch verdrahteten Ebenen (4)');
      const nodes = getAllEl<HTMLElement>('.ops-pipe-node');
      expect(nodes).toHaveLength(4);
      expect(getAllEl('.ops-pipe-connector')).toHaveLength(3);

      // Hub orchestrator node
      expect(nodes[0].textContent).toContain('Hub Orchestrator');
      expect(nodes[0].textContent).toContain('Hub / Steuerer');
      expect(nodes[0].textContent).toContain('/srv/acme');
      expect(nodes[0].textContent).toContain('antigravity · gemini-4-neon');
      expect(nodes[0].textContent).toContain('Read-Only');
      expect(nodes[0].textContent).not.toContain('Worktree');
      expect(nodes[0].textContent).not.toContain('Freigabe');
      expect(nodes[0].textContent).toContain(
        'Verteilt an: acme-backend, acme-frontend, acme-ui',
      );
      expect(nodes[0].textContent).toContain(
        'Darf anfragen: acme-backend, acme-frontend, acme-ui',
      );

      // Backend node with explicit provider and empty model
      expect(nodes[1].textContent).toContain('acme-backend');
      expect(nodes[1].textContent).toContain('backend');
      expect(nodes[1].textContent).toContain('claude-code');
      expect(nodes[1].textContent).not.toContain('claude-code ·');
      expect(nodes[1].textContent).toContain('Worktree');
      expect(nodes[1].textContent).not.toContain('Read-Only');
      expect(nodes[1].textContent).not.toContain('Verteilt an:');
      expect(nodes[1].textContent).toContain('Darf anfragen: steuerer');

      // Frontend node falls back to selectedProvider when layer provider is empty
      expect(nodes[2].textContent).toContain('acme-frontend');
      expect(nodes[2].textContent).toContain('codex');
      expect(nodes[2].textContent).toContain('Darf anfragen: acme-ui, steuerer');

      // UI-Lib node with empty role falls back to 'repo' and displays Freigabe badge
      expect(nodes[3].textContent).toContain('acme-ui');
      expect(nodes[3].textContent).toContain('repo');
      expect(nodes[3].textContent).toContain('antigravity · gemini-4-hydrogen');
      expect(nodes[3].textContent).toContain('Freigabe');
      expect(nodes[3].textContent).not.toContain('Worktree');
    });

    it('renders zero preview nodes and no connectors when computedLayers is empty', () => {
      applyInputs({ computedLayers: [] });

      expect(root().textContent).toContain('Vorschau der automatisch verdrahteten Ebenen (0)');
      expect(getAllEl('.ops-pipe-step')).toHaveLength(0);
      expect(getAllEl('.ops-pipe-connector')).toHaveLength(0);
    });
  });

  describe('express summary, inputs, disclosure, stack chips, and actions', () => {
    it('reflects active automation flags and client labels in the express summary', () => {
      const summary = requireElement(getEl<HTMLElement>('.wiz-express-summary'), 'express summary');
      expect(summary.textContent).toContain('.agent/ Harness');
      expect(summary.textContent).toContain('Isolierte Worktrees');
      expect(summary.textContent).toContain('CodeGraph & AI-Readiness');
      expect(summary.textContent).toContain('Auto-MCP (.agent/, Cursor, Antigravity)');
      expect(summary.textContent).toContain('Empfohlene Spezialisten-Subagents');

      applyInputs({
        runHarness: false,
        useWorktrees: false,
        autoOptimizeRepos: false,
        autoProvisionAIEnv: false,
        installRecommendedSubagents: false,
      });

      expect(summary.textContent).not.toContain('.agent/ Harness');
      expect(summary.textContent).not.toContain('Isolierte Worktrees');
      expect(summary.textContent).not.toContain('CodeGraph & AI-Readiness');
      expect(summary.textContent).not.toContain('Auto-MCP');
      expect(summary.textContent).not.toContain('Empfohlene Spezialisten-Subagents');
    });

    it('binds form fields and emits projectNameChange, projectGroupChange, selectedProviderChange, and projectHintChange', async () => {
      const nameEvents: string[] = [];
      const groupEvents: string[] = [];
      const providerEvents: string[] = [];
      const hintEvents: string[] = [];

      const subs = [
        component.projectNameChange.subscribe((v: string) => nameEvents.push(v)),
        component.projectGroupChange.subscribe((v: string) => groupEvents.push(v)),
        component.selectedProviderChange.subscribe((v: string) => providerEvents.push(v)),
        component.projectHintChange.subscribe((v: string) => hintEvents.push(v)),
      ];

      await flushMicrotasks();
      fixture.detectChanges();

      const nameInput = requireElement(getEl<HTMLInputElement>('#wiz-name'), '#wiz-name');
      const groupInput = requireElement(getEl<HTMLInputElement>('#wiz-group'), '#wiz-group');
      const providerSelect = requireElement(
        getEl<HTMLSelectElement>('#wiz-provider'),
        '#wiz-provider',
      );
      const hintInput = requireElement(
        getEl<HTMLInputElement>('#wiz-project-hint'),
        '#wiz-project-hint',
      );

      expect(nameInput.value).toBe('Acme Platform');
      expect(groupInput.value).toBe('Produkte');
      expect(providerSelect.value).toBe('antigravity');

      const options = Array.from(providerSelect.querySelectorAll('option')).map((opt) =>
        (opt.textContent ?? '').trim(),
      );
      expect(options).toEqual([
        'Antigravity (verfügbar)',
        'Claude Code (verfügbar)',
        'Codex (nicht im PATH)',
      ]);

      setInputValue(nameInput, 'Zenit Core');
      setInputValue(groupInput, 'Kunden');
      setSelectValue(providerSelect, 'codex');
      setInputValue(hintInput, 'Go API + Angular UI');

      expect(nameEvents).toEqual(['Zenit Core']);
      expect(groupEvents).toEqual(['Kunden']);
      expect(providerEvents).toEqual(['codex']);
      expect(hintEvents).toEqual(['Go API + Angular UI']);

      for (const sub of subs) {
        sub.unsubscribe();
      }
    });

    it('synchronizes disclosure open state and emits advancedOpenChange on toggle', () => {
      const openEvents: boolean[] = [];
      const sub = component.advancedOpenChange.subscribe((v: boolean) => openEvents.push(v));

      const details = requireElement(
        getEl<HTMLDetailsElement>('z-disclosure details.z-disclosure'),
        'disclosure details',
      );
      expect(details.open).toBe(false);

      details.open = true;
      details.dispatchEvent(new Event('toggle'));
      expect(openEvents).toEqual([true]);

      applyInputs({ advancedOpen: true });
      expect(details.open).toBe(true);

      details.open = false;
      details.dispatchEvent(new Event('toggle'));
      expect(openEvents).toEqual([true, false]);

      sub.unsubscribe();
    });

    it('renders stack chips, toggles selection state, emits toggleStack and clearStacks', () => {
      const toggledStacks: string[] = [];
      const clearSpy = vi.fn<() => void>();
      const toggleSub = component.toggleStack.subscribe((v: string) => toggledStacks.push(v));
      const clearSub = component.clearStacks.subscribe(clearSpy);

      expect(component.wizardStackChips).toEqual(WIZARD_STACK_CHIPS);
      const chips = getAllEl<HTMLButtonElement>('.wiz-chip');
      expect(chips).toHaveLength(WIZARD_STACK_CHIPS.length);
      expect(component.isStackSelected('angular')).toBe(false);
      expect(chips[0].getAttribute('aria-pressed')).toBe('false');
      expect(chips[0].classList.contains('wiz-chip--active')).toBe(false);
      expect(chips[0].querySelector('z-icon')).toBeNull();
      expect(
        getAllEl<HTMLButtonElement>('button').some((btn) =>
          (btn.textContent ?? '').includes('Zurücksetzen'),
        ),
      ).toBe(false);

      chips[0].click();
      chips[4].click();
      expect(toggledStacks).toEqual([WIZARD_STACK_CHIPS[0].id, WIZARD_STACK_CHIPS[4].id]);

      applyInputs({ selectedWizardStacks: ['angular', 'go'] });
      expect(component.isStackSelected('angular')).toBe(true);
      expect(component.isStackSelected('react')).toBe(false);
      expect(chips[0].getAttribute('aria-pressed')).toBe('true');
      expect(chips[0].classList.contains('wiz-chip--active')).toBe(true);
      expect(chips[0].querySelector('z-icon')?.textContent?.trim()).toBe('check');

      const resetButton = requireButton(root(), 'Zurücksetzen');
      resetButton.click();
      expect(clearSpy).toHaveBeenCalledTimes(1);

      toggleSub.unsubscribe();
      clearSub.unsubscribe();
    });

    it('emits back, finishNow, and next and locks submission buttons while submitting', () => {
      const backSpy = vi.fn<() => void>();
      const finishSpy = vi.fn<() => void>();
      const nextSpy = vi.fn<() => void>();

      const subs = [
        component.back.subscribe(backSpy),
        component.finishNow.subscribe(finishSpy),
        component.next.subscribe(nextSpy),
      ];

      const backButton = requireButton(root(), 'Zurück');
      const finishButton = requireButton(root(), 'Jetzt komplett einrichten');
      const nextButton = requireButton(root(), 'Weiter: Direkt ersten Auftrag starten');

      backButton.click();
      finishButton.click();
      nextButton.click();
      expect(backSpy).toHaveBeenCalledTimes(1);
      expect(finishSpy).toHaveBeenCalledTimes(1);
      expect(nextSpy).toHaveBeenCalledTimes(1);

      applyInputs({ submitting: true });
      expect(finishButton.getAttribute('aria-busy')).toBe('true');
      expect(finishButton.getAttribute('aria-disabled')).toBe('true');
      expect(nextButton.disabled).toBe(true);
      expect(backButton.disabled).toBe(false);

      finishButton.click();
      nextButton.click();
      expect(finishSpy).toHaveBeenCalledTimes(1);
      expect(nextSpy).toHaveBeenCalledTimes(1);

      backButton.click();
      expect(backSpy).toHaveBeenCalledTimes(2);

      for (const sub of subs) {
        sub.unsubscribe();
      }
    });
  });
});
