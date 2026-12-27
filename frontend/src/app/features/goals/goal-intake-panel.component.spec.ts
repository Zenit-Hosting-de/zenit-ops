import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Goal, GoalDecomposeMode } from '../../core/autopilot.models';
import type { LayerConfig, TaskPriority } from '../../core/models';
import { GoalIntakePanelComponent } from './goal-intake-panel.component';
import { createDefaultGoalDraft } from './goals-ui.util';
import type { GoalCreateDraft } from './goals-ui.util';

interface PanelInputs {
  draft: GoalCreateDraft;
  goals: readonly Goal[];
  layers: readonly LayerConfig[];
  creatingGoal: boolean;
  bulkTicketsText: string;
  bulkGoalId: string;
  bulkPriority: TaskPriority;
  importingBulk: boolean;
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'layer-backend',
    name: 'Backend API',
    role: 'backend',
    path: 'api',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 1,
    ...overrides,
  };
}

function makeGoal(overrides: Partial<Goal> = {}): Goal {
  return {
    id: 'goal-1',
    workspaceId: 'ws-1',
    title: 'Billing v2',
    status: 'draft',
    priority: 'high',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    ...overrides,
  };
}

function defaultInputs(): PanelInputs {
  return {
    draft: createDefaultGoalDraft(),
    goals: [],
    layers: [],
    creatingGoal: false,
    bulkTicketsText: '',
    bulkGoalId: '',
    bulkPriority: 'medium',
    importingBulk: false,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

function toggleDetails(details: HTMLDetailsElement, open: boolean): void {
  details.open = open;
  details.dispatchEvent(new Event('toggle'));
}

function normalizedText(el: Element | null): string {
  return (el?.textContent ?? '').replace(/\s+/g, ' ').trim();
}

describe('GoalIntakePanelComponent', () => {
  let fixture: ComponentFixture<GoalIntakePanelComponent> | undefined;
  let component: GoalIntakePanelComponent;

  const getFixture = (): ComponentFixture<GoalIntakePanelComponent> => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return fixture;
  };

  const getRoot = (): HTMLElement => getFixture().nativeElement as HTMLElement;

  const getEl = <T extends Element = HTMLElement>(selector: string): T | null =>
    getRoot().querySelector<T>(selector);

  const getAll = <T extends Element = HTMLElement>(selector: string): T[] =>
    Array.from(getRoot().querySelectorAll<T>(selector));

  function requireEl<T extends Element = HTMLElement>(selector: string): T {
    const el = getEl<T>(selector);
    expect(el).not.toBeNull();
    if (!el) {
      throw new Error(`Expected element matching "${selector}"`);
    }
    return el;
  }

  const applyInputs = async (overrides: Partial<PanelInputs> = {}): Promise<void> => {
    const activeFixture = getFixture();
    (Object.keys(overrides) as Array<keyof PanelInputs>).forEach((key) => {
      activeFixture.componentRef.setInput(key, overrides[key]);
    });
    activeFixture.detectChanges();
    await flushMicrotasks();
    activeFixture.detectChanges();
  };

  const getCheckboxes = (): HTMLElement[] => getAll<HTMLElement>('.goal-form__checks z-checkbox');

  const getCheckboxInput = (index: number): HTMLInputElement => {
    const host = getCheckboxes()[index];
    expect(host).toBeDefined();
    const input = host?.querySelector<HTMLInputElement>('input[type="checkbox"]');
    expect(input).not.toBeNull();
    if (!input) {
      throw new Error(`Expected checkbox input at index ${index}`);
    }
    return input;
  };

  const selectValues = (select: HTMLSelectElement): string[] =>
    Array.from(select.options).map((option) => option.value);

  const selectLabels = (select: HTMLSelectElement): string[] =>
    Array.from(select.options).map((option) => option.textContent?.trim() ?? '');

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [GoalIntakePanelComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(GoalIntakePanelComponent);
    component = fixture.componentInstance;

    const initial = defaultInputs();
    (Object.keys(initial) as Array<keyof PanelInputs>).forEach((key) => {
      fixture?.componentRef.setInput(key, initial[key]);
    });
    fixture.detectChanges();
    await flushMicrotasks();
    fixture.detectChanges();
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = undefined;
  });

  describe('panel header, repo badge, and close action', () => {
    it('renders panel heading, fallback repo badge, and hides close button when no goals exist', () => {
      expect(requireEl('z-panel h2.z-panel__title').textContent?.trim()).toBe(
        'Neues Goal anlegen & zerlegen',
      );

      const badge = requireEl('z-panel div[zpanelactions] z-badge');
      expect(badge.classList.contains('z-badge--info')).toBe(true);
      expect(normalizedText(badge)).toBe('1 Repo im Workspace');
      expect(getEl('z-panel div[zpanelactions] button')).toBeNull();
    });

    it('updates repo count badge pluralization from layers input', async () => {
      const badge = requireEl('z-panel div[zpanelactions] z-badge');

      await applyInputs({ layers: [makeLayer()] });
      expect(normalizedText(badge)).toBe('1 Repo im Workspace');

      await applyInputs({
        layers: [
          makeLayer({ id: 'lay-be', name: 'Backend API', role: 'backend' }),
          makeLayer({ id: 'lay-fe', name: 'Web Frontend', role: 'frontend', path: 'web' }),
        ],
      });
      expect(normalizedText(badge)).toBe('2 Repos im Workspace');
    });

    it('shows close button when goals exist and emits closePanel on click', async () => {
      const closeSpy = vi.fn<() => void>();
      component.closePanel.subscribe(closeSpy);

      await applyInputs({ goals: [makeGoal()] });

      const closeBtn = requireEl<HTMLButtonElement>(
        'z-panel div[zpanelactions] button[type="button"]',
      );
      expect(normalizedText(closeBtn)).toContain('Schließen');

      closeBtn.click();
      expect(closeSpy).toHaveBeenCalledTimes(1);
    });
  });

  describe('goal form binding, validation, and create outputs', () => {
    it('binds draft fields, labels, hints, and mono input styling', async () => {
      await applyInputs({
        draft: {
          ...createDefaultGoalDraft(),
          title: 'Multi-Tenant Billing',
          description: 'API und UI aktualisieren',
          priority: 'critical',
          targetReleaseTag: 'v2.4.0',
          autoDecompose: 'ai',
          autoStart: false,
          autoCreatePRs: true,
          autoMergeToDevelop: false,
        },
      });

      expect(requireEl<HTMLLabelElement>('label[for="goal-title"]').textContent?.trim()).toBe(
        'Titel',
      );
      expect(requireEl<HTMLInputElement>('#goal-title').value).toBe('Multi-Tenant Billing');

      const desc = requireEl<HTMLTextAreaElement>('#goal-description');
      expect(desc.value).toBe('API und UI aktualisieren');
      expect(desc.getAttribute('aria-describedby')).toBe('goal-description-hint');
      expect(requireEl('#goal-description-hint').textContent?.trim()).toBe(
        'Je klarer die Akzeptanzkriterien, desto präziser die Multi-Repo-Zerlegung.',
      );

      const releaseTag = requireEl<HTMLInputElement>('#goal-release-tag');
      expect(releaseTag.value).toBe('v2.4.0');
      expect(releaseTag.classList.contains('z-input--mono')).toBe(true);

      expect(requireEl<HTMLSelectElement>('#goal-priority').value).toBe('critical');
      expect(requireEl<HTMLSelectElement>('#goal-decompose').value).toBe('ai');

      expect(getCheckboxes().map((cb) => cb.querySelector('span')?.textContent?.trim())).toEqual([
        'Sofort starten (Autopilot)',
        'Auto-PRs/MRs erstellen',
        'Auto-Merge nach Verifier-PASS',
      ]);
      expect(getCheckboxInput(0).checked).toBe(false);
      expect(getCheckboxInput(1).checked).toBe(true);
      expect(getCheckboxInput(2).checked).toBe(false);
      expect(getEl('#goal-auto-merge-target')).toBeNull();
      expect(getEl('#goal-protected-branches')).toBeNull();
    });

    it('marks goal title as required and tracks validity while keeping form novalidate', async () => {
      const form = requireEl<HTMLFormElement>('form.goal-form');
      const titleInput = requireEl<HTMLInputElement>('#goal-title');
      const submitSpy = vi.fn<() => void>();
      component.submitGoal.subscribe(submitSpy);

      expect(form.hasAttribute('novalidate')).toBe(true);
      expect(titleInput.required).toBe(true);
      expect(titleInput.validity.valueMissing).toBe(true);
      expect(titleInput.validity.valid).toBe(false);
      expect(titleInput.classList.contains('ng-invalid')).toBe(true);

      form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
      expect(submitSpy).toHaveBeenCalledTimes(1);

      await applyInputs({
        draft: {
          ...createDefaultGoalDraft(),
          title: 'Observability Rollout',
        },
      });

      expect(titleInput.validity.valueMissing).toBe(false);
      expect(titleInput.validity.valid).toBe(true);
      expect(titleInput.classList.contains('ng-valid')).toBe(true);
    });

    it('emits draftChange patches for text inputs and checkboxes', () => {
      const patches: Partial<GoalCreateDraft>[] = [];
      component.draftChange.subscribe((patch) => patches.push(patch));

      const titleInput = requireEl<HTMLInputElement>('#goal-title');
      titleInput.value = 'Auth Hardening';
      titleInput.dispatchEvent(new Event('input'));

      const descInput = requireEl<HTMLTextAreaElement>('#goal-description');
      descInput.value = 'Strict CSP und Audits';
      descInput.dispatchEvent(new Event('input'));

      const releaseInput = requireEl<HTMLInputElement>('#goal-release-tag');
      releaseInput.value = 'v3.0.0';
      releaseInput.dispatchEvent(new Event('input'));

      const autoStartBox = getCheckboxInput(0);
      autoStartBox.checked = false;
      autoStartBox.dispatchEvent(new Event('change'));

      const autoPrBox = getCheckboxInput(1);
      autoPrBox.checked = false;
      autoPrBox.dispatchEvent(new Event('change'));

      const autoMergeBox = getCheckboxInput(2);
      autoMergeBox.checked = true;
      autoMergeBox.dispatchEvent(new Event('change'));

      expect(patches).toEqual([
        { title: 'Auth Hardening' },
        { description: 'Strict CSP und Audits' },
        { targetReleaseTag: 'v3.0.0' },
        { autoStart: false },
        { autoCreatePRs: false },
        { autoMergeToDevelop: true },
      ]);
    });

    it('renders and binds conditional auto-merge fields when autoMergeToDevelop is enabled', async () => {
      const patches: Partial<GoalCreateDraft>[] = [];
      component.draftChange.subscribe((patch) => patches.push(patch));

      await applyInputs({
        draft: {
          ...createDefaultGoalDraft(),
          autoMergeToDevelop: true,
          autoMergeTargetBranch: 'develop',
          protectedBranches: 'main, release/*',
        },
      });

      const targetInput = requireEl<HTMLInputElement>('#goal-auto-merge-target');
      const protectedInput = requireEl<HTMLInputElement>('#goal-protected-branches');

      expect(targetInput.value).toBe('develop');
      expect(targetInput.classList.contains('z-input--mono')).toBe(true);
      expect(protectedInput.value).toBe('main, release/*');
      expect(protectedInput.classList.contains('z-input--mono')).toBe(true);

      targetInput.value = 'staging';
      targetInput.dispatchEvent(new Event('input'));

      protectedInput.value = 'main, prod, hotfix/*';
      protectedInput.dispatchEvent(new Event('input'));

      expect(patches).toEqual([
        { autoMergeTargetBranch: 'staging' },
        { protectedBranches: 'main, prod, hotfix/*' },
      ]);
    });

    it('switches submit label by autoStart, emits submitGoal, and soft-locks while creatingGoal', async () => {
      const submitSpy = vi.fn<() => void>();
      component.submitGoal.subscribe(submitSpy);

      const submitBtn = requireEl<HTMLButtonElement>('form.goal-form button[type="submit"]');
      expect(normalizedText(submitBtn)).toContain('Goal erstellen & starten');
      expect(submitBtn.getAttribute('aria-busy')).toBeNull();
      expect(submitBtn.getAttribute('aria-disabled')).toBeNull();
      expect(submitBtn.querySelector('z-spinner')).toBeNull();

      submitBtn.click();
      expect(submitSpy).toHaveBeenCalledTimes(1);

      await applyInputs({
        draft: {
          ...createDefaultGoalDraft(),
          autoStart: false,
        },
      });
      expect(normalizedText(submitBtn)).toContain('Goal erstellen');
      expect(normalizedText(submitBtn)).not.toContain('& starten');

      await applyInputs({ creatingGoal: true });
      expect(submitBtn.getAttribute('aria-busy')).toBe('true');
      expect(submitBtn.getAttribute('aria-disabled')).toBe('true');
      expect(submitBtn.disabled).toBe(false);
      expect(submitBtn.querySelector('z-spinner')).not.toBeNull();

      submitBtn.click();
      expect(submitSpy).toHaveBeenCalledTimes(1);
    });
  });

  describe('priority, decompose, goal selects, and layer prefix resolution', () => {
    it('renders goal priority select options and emits draftChange on change', () => {
      const patches: Partial<GoalCreateDraft>[] = [];
      component.draftChange.subscribe((patch) => patches.push(patch));

      const prioritySelect = requireEl<HTMLSelectElement>('#goal-priority');
      expect(selectValues(prioritySelect)).toEqual(['critical', 'high', 'medium', 'low']);
      expect(selectLabels(prioritySelect)).toEqual(['Kritisch', 'Hoch', 'Mittel', 'Niedrig']);
      expect(prioritySelect.value).toBe('high');

      const nextPriorities: readonly TaskPriority[] = ['critical', 'medium', 'low'];
      for (const priority of nextPriorities) {
        prioritySelect.value = priority;
        prioritySelect.dispatchEvent(new Event('change'));
      }
      component.onPriorityChange('high');

      expect(patches).toEqual([
        { priority: 'critical' },
        { priority: 'medium' },
        { priority: 'low' },
        { priority: 'high' },
      ]);
    });

    it('renders multi-repo decompose select options and emits draftChange on change', () => {
      const patches: Partial<GoalCreateDraft>[] = [];
      component.draftChange.subscribe((patch) => patches.push(patch));

      const decomposeSelect = requireEl<HTMLSelectElement>('#goal-decompose');
      expect(selectValues(decomposeSelect)).toEqual(['instant', 'ai', 'none']);
      expect(selectLabels(decomposeSelect)).toEqual([
        'Sofort in Multi-Repo-Tickets zerlegen',
        'KI-Planer',
        'Nur Goal anlegen',
      ]);
      expect(decomposeSelect.value).toBe('instant');

      const modes: readonly GoalDecomposeMode[] = ['ai', 'none'];
      for (const mode of modes) {
        decomposeSelect.value = mode;
        decomposeSelect.dispatchEvent(new Event('change'));
      }
      component.onDecomposeChange('instant');

      expect(patches).toEqual([
        { autoDecompose: 'ai' },
        { autoDecompose: 'none' },
        { autoDecompose: 'instant' },
      ]);
    });

    it('renders bulk target goal select options and emits bulkGoalIdChange on change', async () => {
      const emittedIds: string[] = [];
      component.bulkGoalIdChange.subscribe((id) => emittedIds.push(id));

      const goals: readonly Goal[] = [
        makeGoal({ id: 'goal-1', title: 'Alpha Goal' }),
        makeGoal({ id: 'goal-2', title: 'Beta Goal' }),
      ];
      await applyInputs({ goals, bulkGoalId: 'goal-1' });

      const goalSelect = requireEl<HTMLSelectElement>('#bulk-tickets-goal');
      expect(selectValues(goalSelect)).toEqual(['', 'goal-1', 'goal-2']);
      expect(selectLabels(goalSelect)).toEqual([
        'Kein Goal (Standalone Backlog)',
        'Alpha Goal',
        'Beta Goal',
      ]);
      expect(goalSelect.value).toBe('goal-1');

      goalSelect.value = 'goal-2';
      goalSelect.dispatchEvent(new Event('change'));

      goalSelect.value = '';
      goalSelect.dispatchEvent(new Event('change'));

      expect(emittedIds).toEqual(['goal-2', '']);
    });

    it('renders bulk priority select options and emits bulkPriorityChange on change', async () => {
      const emittedPriorities: TaskPriority[] = [];
      component.bulkPriorityChange.subscribe((priority) => emittedPriorities.push(priority));

      await applyInputs({ bulkPriority: 'low' });

      const prioritySelect = requireEl<HTMLSelectElement>('#bulk-tickets-priority');
      expect(selectValues(prioritySelect)).toEqual(['critical', 'high', 'medium', 'low']);
      expect(selectLabels(prioritySelect)).toEqual(['Kritisch', 'Hoch', 'Mittel', 'Niedrig']);
      expect(prioritySelect.value).toBe('low');

      prioritySelect.value = 'critical';
      prioritySelect.dispatchEvent(new Event('change'));
      component.onBulkPriorityChange('high');

      expect(emittedPriorities).toEqual(['critical', 'high']);
    });

    it('resolves [layer] prefixes against layers by id, name, and role for parsedBulkLines', async () => {
      const layers: readonly LayerConfig[] = [
        makeLayer({ id: 'lay-be', name: 'Backend API', role: 'backend', path: 'api' }),
        makeLayer({ id: 'lay-fe', name: 'Web Frontend', role: 'frontend', path: 'web' }),
      ];
      const rawText = [
        '- [lay-be] Fix auth timeout',
        '* [web frontend] Add filter bar',
        '• [BACKEND] Add metrics',
        '[unknown] Keep raw token',
        'Update documentation',
        '[backend]',
        '   ',
      ].join('\n');

      await applyInputs({ layers, bulkTicketsText: rawText });

      expect(component.parsedBulkLines()).toEqual([
        { title: 'Fix auth timeout', targetLayer: 'lay-be' },
        { title: 'Add filter bar', targetLayer: 'lay-fe' },
        { title: 'Add metrics', targetLayer: 'lay-be' },
        { title: 'Keep raw token', targetLayer: 'unknown' },
        { title: 'Update documentation' },
      ]);
      expect(component.bulkImportSummary()).toBe('5 Tickets bereit zum Anlegen');
    });
  });

  describe('bulk tickets disclosure and bulk import outputs', () => {
    it('renders closed disclosure with default summary and toggles open/closed state', () => {
      const details = requireEl<HTMLDetailsElement>('.goal-bulk-section > z-disclosure > details');
      const summary = requireEl('.goal-bulk-section > z-disclosure > details > summary');
      const summaryDetail = requireEl(
        '.goal-bulk-section > z-disclosure > details > summary > small',
      );

      expect(details.open).toBe(false);
      expect(normalizedText(summary)).toContain('Schnell-Import (mehrere Tickets)');
      expect(summaryDetail.textContent?.trim()).toBe(
        'Mehrere Zeilen einfügen · optional [layer] Prefix',
      );

      toggleDetails(details, true);
      getFixture().detectChanges();
      expect(details.open).toBe(true);

      toggleDetails(details, false);
      getFixture().detectChanges();
      expect(details.open).toBe(false);
    });

    it('binds bulk textarea, emits bulkTicketsTextChange, and updates clear button visibility', async () => {
      const emittedTexts: string[] = [];
      component.bulkTicketsTextChange.subscribe((text) => emittedTexts.push(text));

      const textarea = requireEl<HTMLTextAreaElement>('#bulk-tickets-input');
      expect(textarea.classList.contains('z-input--mono')).toBe(true);
      expect(textarea.getAttribute('aria-describedby')).toBe('bulk-tickets-input-hint');
      expect(getEl('form.goal-bulk-form button[type="button"]')).toBeNull();

      textarea.value = '[backend] Fix timeout';
      textarea.dispatchEvent(new Event('input'));
      expect(emittedTexts).toEqual(['[backend] Fix timeout']);

      await applyInputs({ bulkTicketsText: '   \n  ' });
      expect(getEl('form.goal-bulk-form button[type="button"]')).toBeNull();

      await applyInputs({ bulkTicketsText: 'First ticket' });
      expect(textarea.value).toBe('First ticket');
      const clearBtn = requireEl<HTMLButtonElement>('form.goal-bulk-form button[type="button"]');
      expect(clearBtn.textContent?.trim()).toBe('Leeren');
      expect(clearBtn.disabled).toBe(false);

      clearBtn.click();
      expect(emittedTexts).toEqual(['[backend] Fix timeout', '']);
    });

    it('updates bulk summary, submit count, disabled/loading states, and emits submitBulkImport', async () => {
      const submitBulkSpy = vi.fn<() => void>();
      component.submitBulkImport.subscribe(submitBulkSpy);

      const summaryDetail = requireEl(
        '.goal-bulk-section > z-disclosure > details > summary > small',
      );
      const bulkSubmitBtn = requireEl<HTMLButtonElement>(
        'form.goal-bulk-form button[type="submit"]',
      );

      expect(bulkSubmitBtn.disabled).toBe(true);
      expect(normalizedText(bulkSubmitBtn)).toContain('Alle Tickets anlegen');
      expect(normalizedText(bulkSubmitBtn)).not.toContain('(');

      await applyInputs({ bulkTicketsText: 'Single ticket' });
      expect(summaryDetail.textContent?.trim()).toBe('1 Ticket bereit zum Anlegen');
      expect(bulkSubmitBtn.disabled).toBe(false);
      expect(normalizedText(bulkSubmitBtn)).toContain('(1)');

      await applyInputs({
        bulkTicketsText: '[backend] One\n[frontend] Two\nThree',
      });
      expect(summaryDetail.textContent?.trim()).toBe('3 Tickets bereit zum Anlegen');
      expect(bulkSubmitBtn.disabled).toBe(false);
      expect(normalizedText(bulkSubmitBtn)).toContain('(3)');

      bulkSubmitBtn.click();
      expect(submitBulkSpy).toHaveBeenCalledTimes(1);

      await applyInputs({ importingBulk: true });
      const clearBtn = requireEl<HTMLButtonElement>('form.goal-bulk-form button[type="button"]');
      expect(bulkSubmitBtn.disabled).toBe(true);
      expect(bulkSubmitBtn.getAttribute('aria-busy')).toBe('true');
      expect(bulkSubmitBtn.getAttribute('aria-disabled')).toBeNull();
      expect(bulkSubmitBtn.querySelector('z-spinner')).not.toBeNull();
      expect(clearBtn.disabled).toBe(true);

      bulkSubmitBtn.click();
      expect(submitBulkSpy).toHaveBeenCalledTimes(1);
    });
  });
});
