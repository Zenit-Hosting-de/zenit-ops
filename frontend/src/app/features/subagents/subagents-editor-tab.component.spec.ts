import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { RuleFile } from '../../core/models';
import type { SubagentAgentFile } from '../../core/subagents-api.service';
import { SubagentsEditorTabComponent } from './subagents-editor-tab.component';
import { MCP_TOOL_PRESETS, MODEL_QUICK_PRESETS } from './subagents-ui.util';
import type { SubagentEditorDraft } from './subagents-ui.util';

interface EditorTabInputs {
  readonly workspaceAgents: readonly SubagentAgentFile[];
  readonly availableRuleFiles: readonly RuleFile[];
  readonly editorSearch: string;
  readonly selectedAgentId: string;
  readonly isNewDraft: boolean;
  readonly draft: SubagentEditorDraft;
  readonly draftRevision: number;
  readonly savingSpec: boolean;
  readonly deletingSpec: boolean;
  readonly testingSpec: boolean;
}

function makeAgent(overrides: Partial<SubagentAgentFile> = {}): SubagentAgentFile {
  return {
    name: 'security-auditor.md',
    path: '.agent/agents/security-auditor.md',
    content: 'Security auditor body',
    spec: {
      id: 'security-auditor',
      title: 'Sicherheits-Auditor',
      description: 'OWASP und AppSec',
      category: 'security',
      icon: 'shield',
      tags: ['security', 'owasp'],
      access: 'read-only',
      model: 'gemini-4-hydrogen',
      effort: 'high',
    },
    ...overrides,
  };
}

function makeRule(overrides: Partial<RuleFile> = {}): RuleFile {
  return {
    name: '01-zenit-ui-tokens.md',
    path: '.agent/rules/01-zenit-ui-tokens.md',
    content: 'Use semantic tokens only.',
    protected: true,
    ...overrides,
  };
}

function makeDraft(overrides: Partial<SubagentEditorDraft> = {}): SubagentEditorDraft {
  return {
    id: 'security-auditor',
    title: 'Sicherheits-Auditor',
    category: 'security',
    icon: 'shield',
    description: 'OWASP und AppSec',
    tagsInput: 'security, owasp',
    access: 'read-only',
    worktree: false,
    tier: 'reviewer',
    provider: 'antigravity',
    model: 'gemini-4-hydrogen',
    effort: 'high',
    timeoutSec: 420,
    maxTokens: 100000,
    escalateOnRetry: true,
    defaultPrompt: 'Audit starten',
    body: 'Check auth and boundaries.',
    builtin: false,
    allowedMcpTools: ['zenit_graph_query'],
    rules: ['00-single-point-of-contact.md'],
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('SubagentsEditorTabComponent', () => {
  let fixture: ComponentFixture<SubagentsEditorTabComponent>;
  let component: SubagentsEditorTabComponent;

  const root = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const query = <T extends Element>(selector: string): T | null =>
    root().querySelector<T>(selector);

  const queryAll = <T extends Element>(selector: string): T[] =>
    Array.from(root().querySelectorAll<T>(selector));

  const requireEl = <T extends Element>(selector: string): T => {
    const el = query<T>(selector);
    expect(el, selector).not.toBeNull();
    if (!el) {
      throw new Error(`Expected element matching "${selector}" to exist`);
    }
    return el;
  };

  const getPanelTitles = (): string[] =>
    queryAll<HTMLElement>('.z-panel__title').map((el) => (el.textContent ?? '').trim());

  const findButtonContaining = (label: string): HTMLButtonElement | undefined =>
    queryAll<HTMLButtonElement>('button').find((btn) =>
      (btn.textContent ?? '').includes(label),
    );

  const requireButtonContaining = (label: string): HTMLButtonElement => {
    const button = findButtonContaining(label);
    expect(button, `button containing "${label}"`).toBeDefined();
    if (!button) {
      throw new Error(`Expected button containing "${label}" to exist`);
    }
    return button;
  };

  const getHeaderButtons = (): HTMLButtonElement[] => {
    const panels = queryAll<HTMLElement>('z-panel');
    const editorPanel = panels[1];
    if (!editorPanel) {
      return [];
    }
    return Array.from(
      editorPanel.querySelectorAll<HTMLButtonElement>('.z-panel__header button'),
    );
  };

  const setInputs = (overrides: Partial<EditorTabInputs> = {}): void => {
    const resolved: EditorTabInputs = {
      workspaceAgents: [],
      availableRuleFiles: [],
      editorSearch: '',
      selectedAgentId: '',
      isNewDraft: false,
      draft: makeDraft(),
      draftRevision: 0,
      savingSpec: false,
      deletingSpec: false,
      testingSpec: false,
      ...overrides,
    };

    fixture.componentRef.setInput('workspaceAgents', resolved.workspaceAgents);
    fixture.componentRef.setInput('availableRuleFiles', resolved.availableRuleFiles);
    fixture.componentRef.setInput('editorSearch', resolved.editorSearch);
    fixture.componentRef.setInput('selectedAgentId', resolved.selectedAgentId);
    fixture.componentRef.setInput('isNewDraft', resolved.isNewDraft);
    fixture.componentRef.setInput('draft', resolved.draft);
    fixture.componentRef.setInput('draftRevision', resolved.draftRevision);
    fixture.componentRef.setInput('savingSpec', resolved.savingSpec);
    fixture.componentRef.setInput('deletingSpec', resolved.deletingSpec);
    fixture.componentRef.setInput('testingSpec', resolved.testingSpec);
    fixture.detectChanges();
  };

  const setTextInput = (selector: string, value: string): HTMLInputElement => {
    const input = requireEl<HTMLInputElement>(selector);
    input.value = value;
    input.dispatchEvent(new Event('input'));
    fixture.detectChanges();
    return input;
  };

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [SubagentsEditorTabComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(SubagentsEditorTabComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    fixture.destroy();
    vi.restoreAllMocks();
  });

  describe('installed agent list, filtering, and selection', () => {
    it('renders empty state when no agents match and emits goToCatalog and editorSearchChange', () => {
      setInputs({ workspaceAgents: [], editorSearch: '' });

      expect(component).toBeTruthy();
      expect(getPanelTitles()[0]).toBe('Installierte Subagents (0)');
      expect(query('z-empty-state')).not.toBeNull();
      expect(query('.sa-agent-list')).toBeNull();

      const goToCatalogSpy = vi.fn<() => void>();
      const searchSpy = vi.fn<(query: string) => void>();
      const catalogSub = component.goToCatalog.subscribe(goToCatalogSpy);
      const searchSub = component.editorSearchChange.subscribe(searchSpy);

      requireButtonContaining('Zum Katalog').click();
      expect(goToCatalogSpy).toHaveBeenCalledTimes(1);

      setTextInput('input[aria-label="Installierte Subagents filtern"]', 'auditor');
      expect(searchSpy).toHaveBeenCalledWith('auditor');

      catalogSub.unsubscribe();
      searchSub.unsubscribe();
    });

    it('highlights selected installed agent with aria-pressed and emits selectAgent including spec-less agents', () => {
      const first = makeAgent();
      const second = makeAgent({
        name: 'custom-helper.md',
        path: '.agent/agents/custom-helper.md',
        spec: undefined,
      });
      setInputs({
        workspaceAgents: [first, second],
        selectedAgentId: 'security-auditor',
        isNewDraft: false,
      });

      expect(getPanelTitles()[0]).toBe('Installierte Subagents (2)');
      expect(query('z-empty-state')).toBeNull();

      const items = queryAll<HTMLButtonElement>('.sa-agent-item');
      expect(items).toHaveLength(2);
      expect(items[0].getAttribute('aria-pressed')).toBe('true');
      expect(items[0].classList.contains('sa-agent-item--active')).toBe(true);
      expect(items[1].getAttribute('aria-pressed')).toBe('false');
      expect(items[1].classList.contains('sa-agent-item--active')).toBe(false);
      expect(items[1].textContent).toContain('custom-helper');

      const selectSpy = vi.fn<(agent: SubagentAgentFile) => void>();
      const sub = component.selectAgent.subscribe(selectSpy);

      items[1].click();
      expect(selectSpy).toHaveBeenCalledTimes(1);
      expect(selectSpy).toHaveBeenCalledWith(second);

      fixture.componentRef.setInput('selectedAgentId', 'custom-helper');
      fixture.detectChanges();

      expect(items[0].getAttribute('aria-pressed')).toBe('false');
      expect(items[1].getAttribute('aria-pressed')).toBe('true');
      expect(items[1].classList.contains('sa-agent-item--active')).toBe(true);

      sub.unsubscribe();
    });

    it('filters installed agents by editorSearch and shows empty state when no agent matches', () => {
      setInputs({
        workspaceAgents: [
          makeAgent(),
          makeAgent({
            name: 'api-architect.md',
            spec: {
              id: 'api-architect',
              title: 'API Architect',
              category: 'api',
              tags: ['rest', 'contracts'],
            },
          }),
        ],
        editorSearch: 'contracts',
      });

      expect(getPanelTitles()[0]).toBe('Installierte Subagents (2)');
      expect(component.filteredInstalledAgents()).toHaveLength(1);
      expect(component.filteredInstalledAgents()[0].spec?.id).toBe('api-architect');
      expect(queryAll('.sa-agent-item')).toHaveLength(1);

      fixture.componentRef.setInput('editorSearch', 'non-existent-agent');
      fixture.detectChanges();

      expect(component.filteredInstalledAgents()).toEqual([]);
      expect(query('z-empty-state')).not.toBeNull();
    });
  });

  describe('new draft mode vs editing an installed agent', () => {
    it('configures new draft header, Entwurf badge, unlocked ID input, no active list item, and hides Delete', () => {
      const agent = makeAgent();
      setInputs({
        workspaceAgents: [agent],
        selectedAgentId: 'security-auditor',
        isNewDraft: true,
        draft: makeDraft({ id: '', builtin: true }),
      });

      expect(getPanelTitles()[1]).toBe('Neuer Subagent');
      expect(getHeaderButtons().some((b) => (b.textContent ?? '').includes('Löschen'))).toBe(false);
      expect(query('.sa-agent-item')?.getAttribute('aria-pressed')).toBe('false');
      expect(query('.sa-agent-item')?.classList.contains('sa-agent-item--active')).toBe(false);
      expect(requireEl<HTMLInputElement>('#sa-id').readOnly).toBe(false);

      const headerBadge = requireEl<HTMLElement>('z-panel:last-of-type .z-panel__header z-badge');
      expect(headerBadge.textContent?.trim()).toBe('Entwurf');
      expect(headerBadge.classList.contains('z-badge--info')).toBe(true);

      fixture.componentRef.setInput('draft', makeDraft({ id: 'qa-bot' }));
      fixture.detectChanges();
      expect(getPanelTitles()[1]).toBe('Neuer Subagent: qa-bot.md');

      const startNewSpy = vi.fn<() => void>();
      const sub = component.startNew.subscribe(startNewSpy);
      requireButtonContaining('Neuer Subagent').click();
      expect(startNewSpy).toHaveBeenCalledTimes(1);
      sub.unsubscribe();
    });

    it('locks ID input, displays Katalog-Vorlage badge for builtin specs, and shows Delete only when selectedAgentId is set', () => {
      setInputs({
        workspaceAgents: [makeAgent()],
        selectedAgentId: 'security-auditor',
        isNewDraft: false,
        draft: makeDraft({ id: 'security-auditor', builtin: true }),
      });

      expect(getPanelTitles()[1]).toBe('Konfigurator: .agent/agents/security-auditor.md');
      expect(requireEl<HTMLInputElement>('#sa-id').readOnly).toBe(true);
      expect(findButtonContaining('Löschen')).toBeDefined();

      const headerBadge = requireEl<HTMLElement>('z-panel:last-of-type .z-panel__header z-badge');
      expect(headerBadge.textContent?.trim()).toBe('Katalog-Vorlage');

      fixture.componentRef.setInput('draft', makeDraft({ id: '', builtin: false }));
      fixture.componentRef.setInput('selectedAgentId', '');
      fixture.detectChanges();

      expect(getPanelTitles()[1]).toBe('Konfigurator: .agent/agents/subagent.md');
      expect(findButtonContaining('Löschen')).toBeUndefined();
      expect(query('z-panel:last-of-type .z-panel__header z-badge')).toBeNull();
    });
  });

  describe('model quick presets, icon presets, and access/worktree controls', () => {
    it('reflects active model quick preset via aria-pressed and primary style, applies presets, and resets with Auto', () => {
      const baseDraft = makeDraft({
        provider: 'antigravity',
        model: 'gemini-4-hydrogen',
        effort: 'high',
      });
      setInputs({ draft: baseDraft });

      const presetButtons = (): HTMLButtonElement[] =>
        queryAll<HTMLButtonElement>('.sa-preset-strip button');

      expect(presetButtons()).toHaveLength(MODEL_QUICK_PRESETS.length + 1);
      expect(presetButtons()[0].getAttribute('aria-pressed')).toBe('true');
      expect(presetButtons()[0].classList.contains('z-btn--primary')).toBe(true);
      expect(presetButtons()[1].getAttribute('aria-pressed')).toBe('false');
      expect(presetButtons()[1].classList.contains('z-btn--secondary')).toBe(true);

      const emitted: SubagentEditorDraft[] = [];
      const sub = component.draftChange.subscribe((next) => emitted.push(next));

      const neonPreset = MODEL_QUICK_PRESETS[1];
      presetButtons()[1].click();
      expect(emitted[0]).toEqual({
        ...baseDraft,
        provider: neonPreset.provider,
        model: neonPreset.model,
        effort: neonPreset.effort,
      });

      const autoBtn = presetButtons()[MODEL_QUICK_PRESETS.length];
      expect(autoBtn.textContent?.trim()).toBe('Auto');
      autoBtn.click();
      expect(emitted[1]).toEqual({
        ...baseDraft,
        provider: '',
        model: '',
        effort: '',
      });

      fixture.componentRef.setInput('draft', {
        ...baseDraft,
        provider: neonPreset.provider,
        model: neonPreset.model,
        effort: neonPreset.effort,
      });
      fixture.detectChanges();

      expect(presetButtons()[0].getAttribute('aria-pressed')).toBe('false');
      expect(presetButtons()[1].getAttribute('aria-pressed')).toBe('true');
      expect(presetButtons()[1].classList.contains('z-btn--primary')).toBe(true);

      sub.unsubscribe();
    });

    it('synchronizes worktree toggle with access changes and emits icon preset and escalateOnRetry patches', () => {
      const readOnlyDraft = makeDraft({ access: 'read-only', worktree: false });
      setInputs({ draft: readOnlyDraft });

      const worktreeToggle = requireEl<HTMLInputElement>(
        'input.z-toggle[aria-label="Isolierter git worktree"]',
      );
      expect(worktreeToggle.disabled).toBe(true);
      expect(root().textContent).toContain('(im Read-Only-Modus deaktiviert)');

      const emitted: SubagentEditorDraft[] = [];
      const sub = component.draftChange.subscribe((next) => emitted.push(next));

      component.onAccessChange('worktree-write');
      expect(emitted[0]).toEqual({
        ...readOnlyDraft,
        access: 'worktree-write',
        worktree: true,
      });

      const writeDraft = makeDraft({ access: 'worktree-write', worktree: true });
      fixture.componentRef.setInput('draft', writeDraft);
      fixture.detectChanges();

      expect(worktreeToggle.disabled).toBe(false);
      expect(root().textContent).not.toContain('(im Read-Only-Modus deaktiviert)');

      component.onAccessChange('workspace-write');
      expect(emitted[1]).toEqual({
        ...writeDraft,
        access: 'workspace-write',
        worktree: true,
      });

      const readOnlyAgainDraft = {
        ...writeDraft,
        access: 'read-only',
        worktree: false,
      };
      component.onAccessChange('read-only');
      expect(emitted[2]).toEqual(readOnlyAgainDraft);

      const escalateCheckbox = requireEl<HTMLInputElement>('z-checkbox input[type="checkbox"]');
      escalateCheckbox.click();
      expect(emitted[3]).toEqual({
        ...readOnlyAgainDraft,
        escalateOnRetry: false,
      });

      const codeIconBtn = requireEl<HTMLButtonElement>('button[aria-label="Icon code wählen"]');
      expect(codeIconBtn.getAttribute('aria-pressed')).toBe('false');
      codeIconBtn.click();
      expect(emitted[4]).toEqual({
        ...readOnlyAgainDraft,
        escalateOnRetry: false,
        icon: 'code',
      });

      sub.unsubscribe();
    });
  });

  describe('MCP tool and rule draft inputs', () => {
    it('adds comma-separated deduplicated MCP tools via button and Enter, ignores blank input, removes, clears, and applies presets', async () => {
      const initialDraft = makeDraft({ allowedMcpTools: ['zenit_graph_query'] });
      setInputs({ draft: initialDraft });
      await fixture.whenStable();

      const emitted: SubagentEditorDraft[] = [];
      const sub = component.draftChange.subscribe((next) => emitted.push(next));

      // Blank/comma-only input should not emit
      setTextInput('input[name="mcpToolDraft"]', ' , , ');
      requireButtonContaining('Hinzufügen').click();
      expect(emitted).toHaveLength(0);

      // Button click merges unique trimmed entries and clears draft signal
      setTextInput(
        'input[name="mcpToolDraft"]',
        ' zenit_api_routes, zenit_graph_query , zenit_api_routes, zenit_env_check ',
      );
      requireButtonContaining('Hinzufügen').click();
      expect(emitted).toHaveLength(1);
      expect(emitted[0].allowedMcpTools).toEqual([
        'zenit_graph_query',
        'zenit_api_routes',
        'zenit_env_check',
      ]);
      expect(component.mcpToolDraft()).toBe('');

      // Enter key prevents default and adds draft tool
      const input = setTextInput('input[name="mcpToolDraft"]', 'zenit_memory_search');
      const enterEvent = new KeyboardEvent('keydown', {
        key: 'Enter',
        cancelable: true,
        bubbles: true,
      });
      input.dispatchEvent(enterEvent);
      expect(enterEvent.defaultPrevented).toBe(true);
      expect(emitted).toHaveLength(2);
      expect(emitted[1].allowedMcpTools).toEqual([
        'zenit_graph_query',
        'zenit_memory_search',
      ]);
      expect(component.mcpToolDraft()).toBe('');

      // Remove individual tool chip
      requireEl<HTMLButtonElement>('button[aria-label="zenit_graph_query entfernen"]').click();
      expect(emitted[2].allowedMcpTools).toEqual([]);

      // Apply preset merges uniquely with existing allowedMcpTools
      const firstPreset = MCP_TOOL_PRESETS[0];
      requireButtonContaining(`+ ${firstPreset.label}`).click();
      expect(emitted[3].allowedMcpTools).toEqual([...firstPreset.tools]);

      // Clear all tools
      requireButtonContaining('Leeren').click();
      expect(emitted[4].allowedMcpTools).toEqual([]);

      // Empty allowedMcpTools hides Leeren button and displays unrestricted hint
      fixture.componentRef.setInput('draft', makeDraft({ allowedMcpTools: [] }));
      fixture.detectChanges();
      expect(findButtonContaining('Leeren')).toBeUndefined();
      expect(root().textContent).toContain(
        'Keine Einschränkung — alle Workspace-MCP-Tools erlaubt.',
      );

      sub.unsubscribe();
    });

    it('adds and removes rules via draft input, Enter, and workspace rule quick-add buttons', async () => {
      const ruleA = makeRule({ name: '00-single-point-of-contact.md' });
      const ruleB = makeRule({ name: '01-zenit-ui-tokens.md' });
      const initialDraft = makeDraft({ rules: [ruleA.name] });
      setInputs({
        draft: initialDraft,
        availableRuleFiles: [ruleA, ruleB],
      });
      await fixture.whenStable();

      const emitted: SubagentEditorDraft[] = [];
      const sub = component.draftChange.subscribe((next) => emitted.push(next));

      // Blank input is ignored
      setTextInput('input[name="ruleDraft"]', '   , ');
      requireButtonContaining('Regel hinzufügen').click();
      expect(emitted).toHaveLength(0);

      // Add via button
      setTextInput(
        'input[name="ruleDraft"]',
        '02-self-improvement-loop.md, 00-single-point-of-contact.md',
      );
      requireButtonContaining('Regel hinzufügen').click();
      expect(emitted).toHaveLength(1);
      expect(emitted[0].rules).toEqual([
        '00-single-point-of-contact.md',
        '02-self-improvement-loop.md',
      ]);
      expect(component.ruleDraft()).toBe('');

      // Add via Enter key
      const ruleInput = setTextInput('input[name="ruleDraft"]', '03-security.md');
      const enterEvent = new KeyboardEvent('keydown', {
        key: 'Enter',
        cancelable: true,
        bubbles: true,
      });
      ruleInput.dispatchEvent(enterEvent);
      expect(enterEvent.defaultPrevented).toBe(true);
      expect(emitted[1].rules).toEqual([
        '00-single-point-of-contact.md',
        '03-security.md',
      ]);

      // Workspace quick-add buttons disable already-linked rules
      const ruleAButton = requireButtonContaining(`+ ${ruleA.name}`);
      const ruleBButton = requireButtonContaining(`+ ${ruleB.name}`);
      expect(ruleAButton.disabled).toBe(true);
      expect(ruleBButton.disabled).toBe(false);

      ruleBButton.click();
      expect(emitted[2].rules).toEqual([ruleA.name, ruleB.name]);

      // Whitespace direct call is a no-op
      component.addRule('   ');
      expect(emitted).toHaveLength(3);

      // Remove linked rule
      requireEl<HTMLButtonElement>(`button[aria-label="${ruleA.name} entfernen"]`).click();
      expect(emitted[3].rules).toEqual([]);

      // Empty rules displays fallback copy
      fixture.componentRef.setInput('draft', makeDraft({ rules: [] }));
      fixture.detectChanges();
      expect(root().textContent).toContain('Keine zusätzlichen Regeln verknüpft.');

      sub.unsubscribe();
    });

    it('resets unsubmitted MCP tool and rule draft inputs when draftRevision changes', async () => {
      setInputs({ draftRevision: 1 });
      await fixture.whenStable();

      setTextInput('input[name="mcpToolDraft"]', 'zenit_pending_tool');
      setTextInput('input[name="ruleDraft"]', '99-pending-rule.md');
      expect(component.mcpToolDraft()).toBe('zenit_pending_tool');
      expect(component.ruleDraft()).toBe('99-pending-rule.md');

      fixture.componentRef.setInput('draftRevision', 2);
      fixture.detectChanges();
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.mcpToolDraft()).toBe('');
      expect(component.ruleDraft()).toBe('');
      expect(requireEl<HTMLInputElement>('input[name="mcpToolDraft"]').value).toBe('');
      expect(requireEl<HTMLInputElement>('input[name="ruleDraft"]').value).toBe('');
    });
  });

  describe('save, delete, duplicate, test, and keyboard shortcut outputs', () => {
    it('emits saveSpec, duplicateSpec, testSpec, and deleteSpec from action buttons and form submit', () => {
      setInputs({
        workspaceAgents: [makeAgent()],
        selectedAgentId: 'security-auditor',
        isNewDraft: false,
      });

      const saveSpy = vi.fn<() => void>();
      const duplicateSpy = vi.fn<() => void>();
      const testSpy = vi.fn<() => void>();
      const deleteSpy = vi.fn<() => void>();

      const saveSub = component.saveSpec.subscribe(saveSpy);
      const duplicateSub = component.duplicateSpec.subscribe(duplicateSpy);
      const testSub = component.testSpec.subscribe(testSpy);
      const deleteSub = component.deleteSpec.subscribe(deleteSpy);

      requireButtonContaining('Speichern').click();
      expect(saveSpy).toHaveBeenCalledTimes(1);

      requireEl<HTMLButtonElement>('button[type="submit"]').click();
      expect(saveSpy).toHaveBeenCalledTimes(2);

      requireButtonContaining('Duplizieren').click();
      expect(duplicateSpy).toHaveBeenCalledTimes(1);

      requireButtonContaining('Direkt testen/starten').click();
      requireButtonContaining('Speichern & direkt starten').click();
      expect(testSpy).toHaveBeenCalledTimes(2);

      requireButtonContaining('Löschen').click();
      expect(deleteSpy).toHaveBeenCalledTimes(1);

      saveSub.unsubscribe();
      duplicateSub.unsubscribe();
      testSub.unsubscribe();
      deleteSub.unsubscribe();
    });

    it('handles Ctrl+S / Cmd+S shortcut and suppresses duplicate saves while savingSpec is true', () => {
      setInputs({
        workspaceAgents: [makeAgent()],
        selectedAgentId: 'security-auditor',
        savingSpec: false,
      });

      const saveSpy = vi.fn<() => void>();
      const sub = component.saveSpec.subscribe(saveSpy);
      const form = requireEl<HTMLFormElement>('form');

      const plainKey = new KeyboardEvent('keydown', {
        key: 's',
        cancelable: true,
        bubbles: true,
      });
      form.dispatchEvent(plainKey);
      expect(plainKey.defaultPrevented).toBe(false);
      expect(saveSpy).toHaveBeenCalledTimes(0);

      const ctrlS = new KeyboardEvent('keydown', {
        key: 's',
        ctrlKey: true,
        cancelable: true,
        bubbles: true,
      });
      form.dispatchEvent(ctrlS);
      expect(ctrlS.defaultPrevented).toBe(true);
      expect(saveSpy).toHaveBeenCalledTimes(1);

      const metaS = new KeyboardEvent('keydown', {
        key: 'S',
        metaKey: true,
        cancelable: true,
        bubbles: true,
      });
      form.dispatchEvent(metaS);
      expect(metaS.defaultPrevented).toBe(true);
      expect(saveSpy).toHaveBeenCalledTimes(2);

      fixture.componentRef.setInput('savingSpec', true);
      fixture.componentRef.setInput('testingSpec', true);
      fixture.componentRef.setInput('deletingSpec', true);
      fixture.detectChanges();

      const blockedSaveBtn = requireButtonContaining('Speichern');
      expect(blockedSaveBtn.getAttribute('aria-busy')).toBe('true');
      expect(blockedSaveBtn.getAttribute('aria-disabled')).toBe('true');
      blockedSaveBtn.click();
      expect(saveSpy).toHaveBeenCalledTimes(2);

      expect(requireButtonContaining('Direkt testen/starten').getAttribute('aria-busy')).toBe(
        'true',
      );
      expect(requireButtonContaining('Löschen').getAttribute('aria-busy')).toBe('true');

      const blockedCtrlS = new KeyboardEvent('keydown', {
        key: 's',
        ctrlKey: true,
        cancelable: true,
        bubbles: true,
      });
      form.dispatchEvent(blockedCtrlS);
      expect(blockedCtrlS.defaultPrevented).toBe(true);
      expect(saveSpy).toHaveBeenCalledTimes(2);

      sub.unsubscribe();
    });
  });
});
