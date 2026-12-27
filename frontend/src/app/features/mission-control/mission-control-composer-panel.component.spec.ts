import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type {
  ContextBreakdown,
  LayerConfig,
  ModelOption,
  WorkflowTemplate,
  Workspace,
} from '../../core/models';
import { MissionControlComposerPanelComponent } from './mission-control-composer-panel.component';
import { QUICK_PROMPT_PRESETS } from './mission-control-ui.util';
import type {
  AntigravityPresetEvent,
  ContextOptionToggleEvent,
  QuickPromptEvent,
} from './mission-control-ui.util';

interface ComposerPanelInputs {
  workspace: Workspace;
  targetLayerId: string;
  selectedProvider: string;
  effectiveProvider: string;
  chatMode: string;
  selectedModel: string;
  selectedEffort: string;
  availableModels: readonly ModelOption[];
  effortDisabled: boolean;
  workflowTemplates: readonly WorkflowTemplate[];
  chatPrompt: string;
  ctxPolicies: boolean;
  ctxMemory: boolean;
  ctxGraph: boolean;
  ctxSSH: boolean;
  contextPreview: ContextBreakdown | null;
  loadingPreview: boolean;
  sending: boolean;
}

const DEFAULT_MODELS: readonly ModelOption[] = [
  { id: 'gemini-4-neon', label: 'Gemini 4 Neon', tier: 'planner' },
  { id: 'gemini-4-hydrogen', label: 'Gemini 4 Hydrogen', tier: 'fast' },
  { id: 'base-model', label: 'Base Model' },
];

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'backend',
    name: 'API',
    role: 'backend',
    path: '/srv/api',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 2,
    ...overrides,
  };
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Zenit Ops',
    path: '/srv/zenit-ops',
    group: 'Core',
    defaultProvider: 'claude-code',
    createdAt: '2026-12-27T09:00:00.000Z',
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

function makeWorkflowTemplate(overrides: Partial<WorkflowTemplate> = {}): WorkflowTemplate {
  return {
    id: 'wf-1',
    title: 'Feature-Slice',
    category: 'feature',
    mode: 'round',
    recommendedModel: 'gemini-4-neon',
    recommendedEffort: 'high',
    description: 'Setzt ein abgeschlossenes Feature inklusive Tests um.',
    prompt: 'Implementiere das gewünschte Feature mit Unit-Tests.',
    ...overrides,
  };
}

function makeContextPreview(overrides: Partial<ContextBreakdown> = {}): ContextBreakdown {
  return {
    workspaceId: 'ws-1',
    policyTokens: 1200,
    memoryTokens: 800,
    graphTokens: 1500,
    sshTokens: 300,
    promptTokens: 450,
    totalTokens: 4250,
    sections: [],
    ...overrides,
  };
}

function requireElement<T extends Element>(el: T | null, description: string): T {
  expect(el, description).not.toBeNull();
  if (!el) {
    throw new Error(`Expected element to exist: ${description}`);
  }
  return el;
}

function findButtonByText(
  root: ParentNode,
  label: string,
  exact = false,
): HTMLButtonElement | undefined {
  return Array.from(root.querySelectorAll<HTMLButtonElement>('button')).find((btn) => {
    const text = (btn.textContent ?? '').trim();
    return exact ? text === label : text.includes(label);
  });
}

function requireButton(root: ParentNode, label: string, exact = false): HTMLButtonElement {
  const button = findButtonByText(root, label, exact);
  expect(button, `button "${label}"`).toBeDefined();
  if (!button) {
    throw new Error(`Expected button "${label}" to exist`);
  }
  return button;
}

function setSelectValue(select: HTMLSelectElement, value: string): void {
  select.value = value;
  select.dispatchEvent(new Event('change'));
}

function setTextareaValue(textarea: HTMLTextAreaElement, value: string): void {
  textarea.value = value;
  textarea.dispatchEvent(new Event('input'));
}

function toggleCheckbox(input: HTMLInputElement, checked: boolean): void {
  input.checked = checked;
  input.dispatchEvent(new Event('change'));
}

function dispatchKeydown(target: HTMLElement, init: KeyboardEventInit): KeyboardEvent {
  const event = new KeyboardEvent('keydown', {
    bubbles: true,
    cancelable: true,
    ...init,
  });
  target.dispatchEvent(event);
  return event;
}

describe('MissionControlComposerPanelComponent', () => {
  let fixture: ComponentFixture<MissionControlComposerPanelComponent>;
  let component: MissionControlComposerPanelComponent;

  function host(): HTMLElement {
    return fixture.nativeElement as HTMLElement;
  }

  function defaultInputs(): ComposerPanelInputs {
    return {
      workspace: makeWorkspace(),
      targetLayerId: '',
      selectedProvider: 'claude-code',
      effectiveProvider: 'claude-code',
      chatMode: 'chat',
      selectedModel: '',
      selectedEffort: '',
      availableModels: DEFAULT_MODELS,
      effortDisabled: false,
      workflowTemplates: [],
      chatPrompt: '',
      ctxPolicies: true,
      ctxMemory: false,
      ctxGraph: true,
      ctxSSH: false,
      contextPreview: null,
      loadingPreview: false,
      sending: false,
    };
  }

  function setInputs(overrides: Partial<ComposerPanelInputs>): void {
    for (const [key, value] of Object.entries(overrides)) {
      if (value !== undefined) {
        fixture.componentRef.setInput(key, value);
      }
    }
    fixture.detectChanges();
  }

  function checkboxByLabel(label: string): HTMLInputElement {
    const match = Array.from(host().querySelectorAll<HTMLElement>('z-checkbox')).find(
      (el) => (el.textContent ?? '').trim() === label,
    );
    expect(match, `z-checkbox "${label}"`).toBeDefined();
    if (!match) {
      throw new Error(`Expected z-checkbox "${label}" to exist`);
    }
    return requireElement(
      match.querySelector<HTMLInputElement>('input[type="checkbox"]'),
      `input inside z-checkbox "${label}"`,
    );
  }

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [MissionControlComposerPanelComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(MissionControlComposerPanelComponent);
    component = fixture.componentInstance;
    setInputs(defaultInputs());
  });

  afterEach(() => {
    fixture.destroy();
    TestBed.resetTestingModule();
    vi.restoreAllMocks();
  });

  describe('quick prompts and workflow templates', () => {
    it('renders all quick prompt presets and emits quickPromptApply payloads', () => {
      const quickPromptSpy = vi.fn<(ev: QuickPromptEvent) => void>();
      component.quickPromptApply.subscribe(quickPromptSpy);

      for (const preset of QUICK_PROMPT_PRESETS) {
        const btn = requireButton(host(), preset.label, true);
        btn.click();
        expect(quickPromptSpy).toHaveBeenLastCalledWith({
          mode: preset.mode,
          prompt: preset.prompt,
        });
      }

      expect(quickPromptSpy).toHaveBeenCalledTimes(QUICK_PROMPT_PRESETS.length);
    });

    it('hides template bar when empty and emits workflowTemplateApply when a chip is clicked', () => {
      expect(host().querySelector('.mc-template-bar')).toBeNull();

      const first = makeWorkflowTemplate({
        id: 'wf-1',
        title: 'Bug-Analyse',
        description: 'Ursachenanalyse ohne sofortige Änderung.',
      });
      const second = makeWorkflowTemplate({
        id: 'wf-2',
        title: 'Refactor',
        description: 'Saubere Strukturverbesserung.',
      });
      setInputs({ workflowTemplates: [first, second] });

      const bar = requireElement(host().querySelector<HTMLElement>('.mc-template-bar'), '.mc-template-bar');
      const chips = Array.from(bar.querySelectorAll<HTMLButtonElement>('.mc-template-chips button'));
      expect(chips).toHaveLength(2);
      expect(chips[0].textContent?.trim()).toBe('Bug-Analyse');
      expect(chips[0].getAttribute('title')).toBe('Ursachenanalyse ohne sofortige Änderung.');
      expect(chips[1].textContent?.trim()).toBe('Refactor');

      const templateSpy = vi.fn<(tpl: WorkflowTemplate) => void>();
      component.workflowTemplateApply.subscribe(templateSpy);
      chips[0].click();
      expect(templateSpy).toHaveBeenCalledTimes(1);
      expect(templateSpy).toHaveBeenCalledWith(first);
    });
  });

  describe('provider, mode, layer, model, and effort controls', () => {
    it('toggles target layer select based on workspace layers and emits targetLayerChange', async () => {
      expect(host().querySelector('#mc-layer')).toBeNull();

      const apiLayer = makeLayer({ id: 'backend', name: 'API', role: 'backend' });
      const workerLayer = makeLayer({ id: 'worker', name: 'Worker', role: undefined });
      setInputs({ workspace: makeWorkspace({ layers: [apiLayer, workerLayer] }) });
      await fixture.whenStable();

      const layerSelect = requireElement(
        host().querySelector<HTMLSelectElement>('#mc-layer'),
        '#mc-layer',
      );
      const optionTexts = Array.from(layerSelect.options).map((opt) => opt.textContent?.trim());
      expect(optionTexts).toEqual([
        'Gesamt-Projekt (Zenit Ops)',
        'API (backend · eigenes Repo)',
        'Worker (worker · eigenes Repo)',
      ]);

      const layerSpy = vi.fn<(value: string) => void>();
      component.targetLayerChange.subscribe(layerSpy);
      setSelectValue(layerSelect, 'worker');
      expect(layerSpy).toHaveBeenCalledWith('worker');
    });

    it('emits providerChange and chatModeChange on select updates', () => {
      const providerSpy = vi.fn<(value: string) => void>();
      const modeSpy = vi.fn<(value: string) => void>();
      component.providerChange.subscribe(providerSpy);
      component.chatModeChange.subscribe(modeSpy);

      const providerSelect = requireElement(
        host().querySelector<HTMLSelectElement>('#mc-provider'),
        '#mc-provider',
      );
      const modeSelect = requireElement(
        host().querySelector<HTMLSelectElement>('#mc-mode'),
        '#mc-mode',
      );

      setSelectValue(providerSelect, 'antigravity');
      setSelectValue(modeSelect, 'verifier');

      expect(providerSpy).toHaveBeenCalledWith('antigravity');
      expect(modeSpy).toHaveBeenCalledWith('verifier');
    });

    it('formats model options, keeps unknown selected model visible, and emits modelChange', () => {
      const modelSelect = requireElement(
        host().querySelector<HTMLSelectElement>('#mc-model'),
        '#mc-model',
      );
      expect(component.hasSelectedModelInList()).toBe(true);
      expect(Array.from(modelSelect.options).map((opt) => opt.textContent?.trim())).toEqual([
        'Modell: Auto',
        'Gemini 4 Neon [Planner]',
        'Gemini 4 Hydrogen [Fast]',
        'Base Model',
      ]);

      setInputs({ selectedModel: 'gemini-4-neon' });
      expect(component.hasSelectedModelInList()).toBe(true);
      expect(modelSelect.options).toHaveLength(4);

      setInputs({ selectedModel: 'custom-preview-model' });
      expect(component.hasSelectedModelInList()).toBe(false);
      expect(Array.from(modelSelect.options).map((opt) => opt.value)).toEqual([
        '',
        'custom-preview-model',
        'gemini-4-neon',
        'gemini-4-hydrogen',
        'base-model',
      ]);
      expect(modelSelect.options[1].textContent?.trim()).toBe('custom-preview-model');

      const modelSpy = vi.fn<(value: string) => void>();
      component.modelChange.subscribe(modelSpy);
      setSelectValue(modelSelect, 'gemini-4-hydrogen');
      expect(modelSpy).toHaveBeenCalledWith('gemini-4-hydrogen');
    });

    it('dims and disables effort select when effortDisabled is true and emits effortChange otherwise', async () => {
      const effortSelect = requireElement(
        host().querySelector<HTMLSelectElement>('#mc-effort'),
        '#mc-effort',
      );
      const effortField = requireElement(effortSelect.closest('z-field'), 'effort z-field');
      const effortSpy = vi.fn<(value: string) => void>();
      component.effortChange.subscribe(effortSpy);

      expect(effortSelect.disabled).toBe(false);
      expect(effortField.classList.contains('mc-field--dimmed')).toBe(false);

      setInputs({ selectedEffort: 'high', effortDisabled: false });
      await fixture.whenStable();
      fixture.detectChanges();
      expect(effortSelect.value).toBe('high');

      setSelectValue(effortSelect, 'xhigh');
      expect(effortSpy).toHaveBeenCalledWith('xhigh');

      setInputs({ effortDisabled: true });
      await fixture.whenStable();
      fixture.detectChanges();

      expect(effortSelect.disabled).toBe(true);
      expect(effortField.classList.contains('mc-field--dimmed')).toBe(true);
      expect(effortSelect.value).toBe('');
    });
  });

  describe('Antigravity preset bar and aria-pressed state', () => {
    it('hides preset bar for non-antigravity effective providers', () => {
      expect(host().querySelector('.mc-preset-bar')).toBeNull();

      setInputs({ selectedProvider: 'antigravity', effectiveProvider: 'codex' });
      expect(host().querySelector('.mc-preset-bar')).toBeNull();
    });

    it('updates aria-pressed, button variant, Auto reset visibility, and emits preset events', () => {
      setInputs({ effectiveProvider: 'antigravity', selectedModel: '' });

      const presetBar = requireElement(
        host().querySelector<HTMLElement>('.mc-preset-bar'),
        '.mc-preset-bar',
      );
      const neonBtn = requireButton(presetBar, 'Neon (Planner)', true);
      const hydrogenBtn = requireButton(presetBar, 'Hydrogen (Fast 4x)', true);

      expect(neonBtn.getAttribute('aria-pressed')).toBe('false');
      expect(neonBtn.classList.contains('z-btn--secondary')).toBe(true);
      expect(neonBtn.classList.contains('z-btn--primary')).toBe(false);
      expect(hydrogenBtn.getAttribute('aria-pressed')).toBe('false');
      expect(hydrogenBtn.classList.contains('z-btn--secondary')).toBe(true);
      expect(findButtonByText(presetBar, 'Auto', true)).toBeUndefined();

      const presetSpy = vi.fn<(ev: AntigravityPresetEvent) => void>();
      component.antigravityPresetApply.subscribe(presetSpy);

      neonBtn.click();
      expect(presetSpy).toHaveBeenLastCalledWith({ modelId: 'gemini-4-neon', effort: 'high' });

      hydrogenBtn.click();
      expect(presetSpy).toHaveBeenLastCalledWith({ modelId: 'gemini-4-hydrogen', effort: 'high' });

      setInputs({ selectedModel: 'gemini-4-neon' });
      expect(neonBtn.getAttribute('aria-pressed')).toBe('true');
      expect(neonBtn.classList.contains('z-btn--primary')).toBe(true);
      expect(hydrogenBtn.getAttribute('aria-pressed')).toBe('false');
      expect(hydrogenBtn.classList.contains('z-btn--secondary')).toBe(true);

      const autoBtn = requireButton(presetBar, 'Auto', true);
      autoBtn.click();
      expect(presetSpy).toHaveBeenLastCalledWith({ modelId: '', effort: '' });

      setInputs({ selectedModel: 'gemini-4-hydrogen' });
      expect(neonBtn.getAttribute('aria-pressed')).toBe('false');
      expect(neonBtn.classList.contains('z-btn--secondary')).toBe(true);
      expect(hydrogenBtn.getAttribute('aria-pressed')).toBe('true');
      expect(hydrogenBtn.classList.contains('z-btn--primary')).toBe(true);
      expect(findButtonByText(presetBar, 'Auto', true)).toBeDefined();
    });
  });

  describe('context checkboxes and token preview live region', () => {
    it('syncs checked states, exposes accessible group labelling, and emits contextOptionToggle', () => {
      const group = requireElement(
        host().querySelector<HTMLElement>('[role="group"][aria-labelledby="mc-context-group-label"]'),
        'context checkbox group',
      );
      expect(group.querySelector('#mc-context-group-label')?.textContent?.trim()).toBe(
        'Kontext prüfen:',
      );

      const policies = checkboxByLabel('Policies');
      const memory = checkboxByLabel('Memory');
      const graph = checkboxByLabel('Code-Graph');
      const ssh = checkboxByLabel('SSH');

      expect(policies.checked).toBe(true);
      expect(memory.checked).toBe(false);
      expect(graph.checked).toBe(true);
      expect(ssh.checked).toBe(false);

      const toggleSpy = vi.fn<(ev: ContextOptionToggleEvent) => void>();
      component.contextOptionToggle.subscribe(toggleSpy);

      toggleCheckbox(policies, false);
      toggleCheckbox(memory, true);
      toggleCheckbox(graph, false);
      toggleCheckbox(ssh, true);

      expect(toggleSpy.mock.calls).toEqual([
        [{ key: 'policies', checked: false }],
        [{ key: 'memory', checked: true }],
        [{ key: 'graph', checked: false }],
        [{ key: 'ssh', checked: true }],
      ]);
    });

    it('emits previewContext on click and locks Token-Vorschau button while loadingPreview is true', () => {
      const previewSpy = vi.fn<() => void>();
      component.previewContext.subscribe(previewSpy);

      const previewBtn = requireButton(host(), 'Token-Vorschau');
      expect(previewBtn.getAttribute('aria-busy')).toBeNull();
      expect(previewBtn.getAttribute('aria-disabled')).toBeNull();

      previewBtn.click();
      expect(previewSpy).toHaveBeenCalledTimes(1);

      setInputs({ loadingPreview: true });
      expect(previewBtn.getAttribute('aria-busy')).toBe('true');
      expect(previewBtn.getAttribute('aria-disabled')).toBe('true');

      previewBtn.click();
      expect(previewSpy).toHaveBeenCalledTimes(1);
    });

    it('renders polite status live region with info badge below 12000 tokens and warning at or above 12000', () => {
      expect(host().querySelector('.mc-context-preview')).toBeNull();
      expect(host().querySelector('[role="status"]')).toBeNull();

      setInputs({ contextPreview: makeContextPreview({ totalTokens: 11999 }) });
      const liveRegion = requireElement(
        host().querySelector<HTMLElement>('.mc-context-preview'),
        '.mc-context-preview',
      );
      expect(liveRegion.getAttribute('role')).toBe('status');
      expect(liveRegion.getAttribute('aria-live')).toBe('polite');

      const infoBadges = Array.from(liveRegion.querySelectorAll<HTMLElement>('z-badge'));
      expect(infoBadges).toHaveLength(6);
      expect(infoBadges[0].textContent?.trim()).toBe('Gesamt ~11999 Tok');
      expect(infoBadges[0].classList.contains('z-badge--info')).toBe(true);
      expect(infoBadges[0].classList.contains('z-badge--warning')).toBe(false);
      expect(infoBadges.slice(1).map((b) => b.textContent?.trim())).toEqual([
        'Policies ~1200',
        'Memory ~800',
        'Graph ~1500',
        'SSH ~300',
        'Prompt ~450',
      ]);
      for (const badge of infoBadges.slice(1)) {
        expect(badge.classList.contains('z-badge--info')).toBe(false);
        expect(badge.classList.contains('z-badge--warning')).toBe(false);
      }

      setInputs({ contextPreview: makeContextPreview({ totalTokens: 12000, promptTokens: 8200 }) });
      const warningBadges = Array.from(liveRegion.querySelectorAll<HTMLElement>('z-badge'));
      expect(warningBadges[0].textContent?.trim()).toBe('Gesamt ~12000 Tok');
      expect(warningBadges[0].classList.contains('z-badge--warning')).toBe(true);
      expect(warningBadges[0].classList.contains('z-badge--info')).toBe(false);
      expect(warningBadges[5].textContent?.trim()).toBe('Prompt ~8200');
    });
  });

  describe('prompt keyboard submit, action buttons, and sending guards', () => {
    it('emits chatPromptChange on textarea input', () => {
      const promptSpy = vi.fn<(value: string) => void>();
      component.chatPromptChange.subscribe(promptSpy);

      const textarea = requireElement(
        host().querySelector<HTMLTextAreaElement>('#mc-prompt'),
        '#mc-prompt',
      );
      setTextareaValue(textarea, 'Tests ergänzen');
      expect(promptSpy).toHaveBeenCalledWith('Tests ergänzen');
    });

    it('emits submitChat on Ctrl+Enter and Meta+Enter when prompt has text and not sending', () => {
      setInputs({ chatPrompt: '  Diff prüfen  ', sending: false });
      const submitSpy = vi.fn<() => void>();
      component.submitChat.subscribe(submitSpy);

      const textarea = requireElement(
        host().querySelector<HTMLTextAreaElement>('#mc-prompt'),
        '#mc-prompt',
      );

      const ctrlEvent = dispatchKeydown(textarea, { key: 'Enter', ctrlKey: true });
      expect(ctrlEvent.defaultPrevented).toBe(true);
      expect(submitSpy).toHaveBeenCalledTimes(1);

      const metaEvent = dispatchKeydown(textarea, { key: 'Enter', metaKey: true });
      expect(metaEvent.defaultPrevented).toBe(true);
      expect(submitSpy).toHaveBeenCalledTimes(2);
    });

    it('ignores plain Enter and blocks Ctrl/Meta+Enter when prompt is blank or sending is true', () => {
      const submitSpy = vi.fn<() => void>();
      component.submitChat.subscribe(submitSpy);

      const textarea = requireElement(
        host().querySelector<HTMLTextAreaElement>('#mc-prompt'),
        '#mc-prompt',
      );

      setInputs({ chatPrompt: '   \n\t  ', sending: false });
      const blankCtrl = dispatchKeydown(textarea, { key: 'Enter', ctrlKey: true });
      const blankMeta = dispatchKeydown(textarea, { key: 'Enter', metaKey: true });
      expect(blankCtrl.defaultPrevented).toBe(true);
      expect(blankMeta.defaultPrevented).toBe(true);
      expect(submitSpy).not.toHaveBeenCalled();

      setInputs({ chatPrompt: 'Bereit zum Senden', sending: false });
      const plainEnter = dispatchKeydown(textarea, { key: 'Enter' });
      expect(plainEnter.defaultPrevented).toBe(false);
      expect(submitSpy).not.toHaveBeenCalled();

      setInputs({ chatPrompt: 'Bereit zum Senden', sending: true });
      const sendingCtrl = dispatchKeydown(textarea, { key: 'Enter', ctrlKey: true });
      const sendingMeta = dispatchKeydown(textarea, { key: 'Enter', metaKey: true });
      expect(sendingCtrl.defaultPrevented).toBe(true);
      expect(sendingMeta.defaultPrevented).toBe(true);
      expect(submitSpy).not.toHaveBeenCalled();
    });

    it('switches submit label by targetLayerId, gates pipeline button on 2+ layers, and guards actions while sending', () => {
      const submitSpy = vi.fn<() => void>();
      const pipelineSpy = vi.fn<() => void>();
      const clearSpy = vi.fn<() => void>();
      component.submitChat.subscribe(submitSpy);
      component.startPipeline.subscribe(pipelineSpy);
      component.clearComposer.subscribe(clearSpy);

      const submitBtn = requireButton(host(), 'Session starten');
      expect(findButtonByText(host(), 'Als Cross-Repo-Pipeline starten')).toBeUndefined();

      submitBtn.click();
      expect(submitSpy).toHaveBeenCalledTimes(1);

      const oneLayerWs = makeWorkspace({ layers: [makeLayer({ id: 'backend' })] });
      setInputs({ workspace: oneLayerWs, targetLayerId: 'backend' });
      expect(requireButton(host(), 'Auf Repo-Agent starten')).toBe(submitBtn);
      expect(findButtonByText(host(), 'Als Cross-Repo-Pipeline starten')).toBeUndefined();

      const multiLayerWs = makeWorkspace({
        layers: [makeLayer({ id: 'backend' }), makeLayer({ id: 'frontend', name: 'Web' })],
      });
      setInputs({ workspace: multiLayerWs });
      const pipelineBtn = requireButton(host(), 'Als Cross-Repo-Pipeline starten');
      pipelineBtn.click();
      expect(pipelineSpy).toHaveBeenCalledTimes(1);

      const clearBtn = requireButton(host(), 'Leeren', true);
      clearBtn.click();
      expect(clearSpy).toHaveBeenCalledTimes(1);

      setInputs({ sending: true });
      expect(submitBtn.getAttribute('aria-busy')).toBe('true');
      expect(submitBtn.getAttribute('aria-disabled')).toBe('true');
      expect(pipelineBtn.getAttribute('aria-busy')).toBe('true');
      expect(pipelineBtn.getAttribute('aria-disabled')).toBe('true');

      submitBtn.click();
      pipelineBtn.click();
      expect(submitSpy).toHaveBeenCalledTimes(1);
      expect(pipelineSpy).toHaveBeenCalledTimes(1);

      clearBtn.click();
      expect(clearSpy).toHaveBeenCalledTimes(2);
    });
  });
});
