import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import type { ModelOption, ProviderStatus, WorktreeInfo } from '../../core/models';
import { WorktreeCardComponent } from './worktree-card.component';
import { MERGE_STRATEGY_OPTIONS, formatWorktreeTimestamp } from './worktrees-ui.util';
import type {
  CreatedWorktreePR,
  WorktreeAgentFormState,
  WorktreeMergeFormState,
  WorktreeMergeStrategy,
  WorktreePrFormState,
} from './worktrees-ui.util';

interface WorktreeCardInputs {
  worktree: WorktreeInfo;
  mergeConfig: WorktreeMergeFormState;
  agentOpen: boolean;
  agentForm: WorktreeAgentFormState;
  defaultProviderLabel: string;
  availableProviders: readonly ProviderStatus[];
  availableModels: readonly ModelOption[];
  launchingAgent: boolean;
  prOpen: boolean;
  prForm: WorktreePrFormState;
  creatingPr: boolean;
  prError: string;
  createdPr: CreatedWorktreePR | null;
  loadingDiff: boolean;
  merging: boolean;
  locking: boolean;
  lockDisabled: boolean;
  removing: boolean;
  forceRemove: boolean;
  removeDeleteBranch: boolean;
}

function makeWorktree(overrides: Partial<WorktreeInfo> = {}): WorktreeInfo {
  return {
    id: 'wt-feature',
    path: '/srv/ws-1/wt-auth',
    branch: 'agent/auth',
    headSha: 'abc1234567890',
    isMain: false,
    isManaged: true,
    isDetached: false,
    locked: false,
    prunable: false,
    dirtyCount: 0,
    untracked: 0,
    ahead: 0,
    behind: 0,
    lastCommitMsg: 'feat: add oauth flow',
    updatedAt: '2026-12-27T10:30:00.000Z',
    ...overrides,
  };
}

function makeMergeConfig(overrides: Partial<WorktreeMergeFormState> = {}): WorktreeMergeFormState {
  return {
    strategy: 'no-ff',
    deleteAfterMerge: false,
    deleteBranch: false,
    ...overrides,
  };
}

function makeAgentForm(overrides: Partial<WorktreeAgentFormState> = {}): WorktreeAgentFormState {
  return {
    prompt: 'Implement unit tests',
    provider: '',
    model: '',
    effort: '',
    ...overrides,
  };
}

function makePrForm(overrides: Partial<WorktreePrFormState> = {}): WorktreePrFormState {
  return {
    title: 'feat: add oauth flow',
    body: 'Covers login and callbacks',
    draft: false,
    ...overrides,
  };
}

function makeCreatedPr(overrides: Partial<CreatedWorktreePR> = {}): CreatedWorktreePR {
  return {
    worktreePath: '/srv/ws-1/wt-auth',
    branch: 'agent/auth',
    title: 'feat: add oauth flow',
    url: 'https://git.example/org/repo/pull/42',
    draft: false,
    ...overrides,
  };
}

function makeProvider(overrides: Partial<ProviderStatus> = {}): ProviderStatus {
  return {
    id: 'claude',
    name: 'Claude',
    binary: 'claude',
    found: true,
    flags: [],
    models: [{ id: 'sonnet-4', label: 'Sonnet 4' }],
    ...overrides,
  };
}

function createDefaultInputs(overrides: Partial<WorktreeCardInputs> = {}): WorktreeCardInputs {
  const defaultModels: readonly ModelOption[] = [{ id: 'sonnet-4', label: 'Sonnet 4' }];
  return {
    worktree: makeWorktree(),
    mergeConfig: makeMergeConfig(),
    agentOpen: false,
    agentForm: makeAgentForm(),
    defaultProviderLabel: 'claude',
    availableProviders: [makeProvider()],
    availableModels: defaultModels,
    launchingAgent: false,
    prOpen: false,
    prForm: makePrForm(),
    creatingPr: false,
    prError: '',
    createdPr: null,
    loadingDiff: false,
    merging: false,
    locking: false,
    lockDisabled: false,
    removing: false,
    forceRemove: false,
    removeDeleteBranch: false,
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

function getBadges(root: ParentNode): HTMLElement[] {
  return Array.from(root.querySelectorAll<HTMLElement>('z-badge'));
}

function findBadge(root: ParentNode, text: string): HTMLElement | undefined {
  return getBadges(root).find((badge) => (badge.textContent ?? '').trim() === text);
}

function requireBadge(root: ParentNode, text: string): HTMLElement {
  const badge = findBadge(root, text);
  expect(badge, `badge "${text}"`).toBeDefined();
  if (!badge) {
    throw new Error(`Expected badge "${text}" to exist`);
  }
  return badge;
}

function getButtons(root: ParentNode): HTMLButtonElement[] {
  return Array.from(root.querySelectorAll<HTMLButtonElement>('button'));
}

function findButtonByText(root: ParentNode, label: string): HTMLButtonElement | undefined {
  return getButtons(root).find((btn) => (btn.textContent ?? '').includes(label));
}

function requireButton(root: ParentNode, label: string): HTMLButtonElement {
  const button = findButtonByText(root, label);
  expect(button, `button "${label}"`).toBeDefined();
  if (!button) {
    throw new Error(`Expected button "${label}" to exist`);
  }
  return button;
}

function findCheckboxInput(root: ParentNode, label: string): HTMLInputElement | undefined {
  const checkboxes = Array.from(root.querySelectorAll<HTMLElement>('z-checkbox'));
  const match = checkboxes.find((cb) => (cb.textContent ?? '').includes(label));
  return match?.querySelector<HTMLInputElement>('input[type="checkbox"]') ?? undefined;
}

function requireCheckboxInput(root: ParentNode, label: string): HTMLInputElement {
  const input = findCheckboxInput(root, label);
  expect(input, `checkbox "${label}"`).toBeDefined();
  if (!input) {
    throw new Error(`Expected checkbox "${label}" to exist`);
  }
  return input;
}

function toggleCheckbox(input: HTMLInputElement, checked: boolean): void {
  input.checked = checked;
  input.dispatchEvent(new Event('change'));
}

function setSelectValue(select: HTMLSelectElement, value: string): void {
  select.value = value;
  select.dispatchEvent(new Event('change'));
}

function setTextControlValue(
  el: HTMLInputElement | HTMLTextAreaElement,
  value: string,
): void {
  el.value = value;
  el.dispatchEvent(new Event('input'));
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('WorktreeCardComponent', () => {
  let fixture: ComponentFixture<WorktreeCardComponent>;
  let component: WorktreeCardComponent;

  const root = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const setInputs = (overrides: Partial<WorktreeCardInputs> = {}): void => {
    const inputs = createDefaultInputs(overrides);
    fixture.componentRef.setInput('worktree', inputs.worktree);
    fixture.componentRef.setInput('mergeConfig', inputs.mergeConfig);
    fixture.componentRef.setInput('agentOpen', inputs.agentOpen);
    fixture.componentRef.setInput('agentForm', inputs.agentForm);
    fixture.componentRef.setInput('defaultProviderLabel', inputs.defaultProviderLabel);
    fixture.componentRef.setInput('availableProviders', inputs.availableProviders);
    fixture.componentRef.setInput('availableModels', inputs.availableModels);
    fixture.componentRef.setInput('launchingAgent', inputs.launchingAgent);
    fixture.componentRef.setInput('prOpen', inputs.prOpen);
    fixture.componentRef.setInput('prForm', inputs.prForm);
    fixture.componentRef.setInput('creatingPr', inputs.creatingPr);
    fixture.componentRef.setInput('prError', inputs.prError);
    fixture.componentRef.setInput('createdPr', inputs.createdPr);
    fixture.componentRef.setInput('loadingDiff', inputs.loadingDiff);
    fixture.componentRef.setInput('merging', inputs.merging);
    fixture.componentRef.setInput('locking', inputs.locking);
    fixture.componentRef.setInput('lockDisabled', inputs.lockDisabled);
    fixture.componentRef.setInput('removing', inputs.removing);
    fixture.componentRef.setInput('forceRemove', inputs.forceRemove);
    fixture.componentRef.setInput('removeDeleteBranch', inputs.removeDeleteBranch);
    fixture.detectChanges();
  };

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [WorktreeCardComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(WorktreeCardComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    fixture.destroy();
    TestBed.resetTestingModule();
  });

  describe('metadata and dirty badges', () => {
    it('renders clean managed worktree metadata, short SHA, path, commit message, and timestamp', () => {
      const updatedAt = '2026-12-27T10:30:00.000Z';
      setInputs({
        worktree: makeWorktree({
          branch: 'agent/auth',
          headSha: 'abcdef1234567890',
          path: '/srv/ws-1/wt-auth',
          isMain: false,
          isManaged: true,
          dirtyCount: 0,
          untracked: 0,
          lastCommitMsg: 'feat: add oauth flow',
          updatedAt,
        }),
      });

      const card = requireElement(root().querySelector<HTMLElement>('article.wt-card'), 'card');
      expect(card.classList.contains('wt-card--main')).toBe(false);
      expect(card.classList.contains('wt-card--managed')).toBe(true);
      expect(card.classList.contains('wt-card--dirty')).toBe(false);
      expect(component.isDirty()).toBe(false);

      expect(root().querySelector('.title-sm.z-mono')?.textContent?.trim()).toBe('agent/auth');
      expect(root().querySelector('.wt-path-text')?.textContent?.trim()).toBe('/srv/ws-1/wt-auth');
      expect(root().querySelector('.wt-commit-line')?.textContent).toContain('Letzter Commit:');
      expect(root().querySelector('.wt-commit-line')?.textContent).toContain('feat: add oauth flow');
      expect(root().querySelector('.caption.z-muted')?.textContent?.trim()).toBe(
        formatWorktreeTimestamp(updatedAt),
      );

      const shaBadge = requireBadge(root(), 'abcdef1');
      expect(shaBadge.classList.contains('z-badge--info')).toBe(false);
      expect(shaBadge.classList.contains('z-badge--success')).toBe(false);
      expect(shaBadge.classList.contains('z-badge--warning')).toBe(false);
      expect(shaBadge.classList.contains('z-badge--danger')).toBe(false);

      const managedBadge = requireBadge(root(), 'Managed');
      expect(managedBadge.classList.contains('z-badge--success')).toBe(true);
      expect(managedBadge.querySelector('.z-badge__dot')).not.toBeNull();

      const cleanBadge = requireBadge(root(), 'Sauber');
      expect(cleanBadge.classList.contains('z-badge--success')).toBe(true);

      expect(findBadge(root(), 'Main')).toBeUndefined();
      expect(findBadge(root(), 'Detached')).toBeUndefined();
      expect(findBadge(root(), 'Gesperrt')).toBeUndefined();
      expect(findBadge(root(), 'Prunable')).toBeUndefined();
    });

    it('renders dirty, untracked, ahead, behind, locked, prunable, and detached badges', () => {
      setInputs({
        worktree: makeWorktree({
          branch: '',
          headSha: '',
          isMain: false,
          isManaged: false,
          isDetached: true,
          locked: true,
          prunable: true,
          dirtyCount: 3,
          untracked: 2,
          ahead: 4,
          behind: 1,
          lastCommitMsg: undefined,
          updatedAt: undefined,
        }),
      });

      const card = requireElement(root().querySelector<HTMLElement>('article.wt-card'), 'card');
      expect(card.classList.contains('wt-card--main')).toBe(false);
      expect(card.classList.contains('wt-card--managed')).toBe(false);
      expect(card.classList.contains('wt-card--dirty')).toBe(true);
      expect(component.isDirty()).toBe(true);

      expect(root().querySelector('.title-sm.z-mono')?.textContent?.trim()).toBe('(Detached HEAD)');
      expect(root().querySelector('.wt-commit-line')).toBeNull();
      expect(root().querySelector('.caption.z-muted')).toBeNull();

      expect(requireBadge(root(), 'Detached').classList.contains('z-badge--warning')).toBe(true);
      expect(requireBadge(root(), 'Gesperrt').classList.contains('z-badge--warning')).toBe(true);
      expect(requireBadge(root(), 'Prunable').classList.contains('z-badge--danger')).toBe(true);

      const dirtyBadge = requireBadge(root(), '3 geändert');
      expect(dirtyBadge.classList.contains('z-badge--warning')).toBe(true);
      expect(dirtyBadge.querySelector('.z-badge__dot')).not.toBeNull();

      const untrackedBadge = requireBadge(root(), '2 untracked');
      expect(untrackedBadge.classList.contains('z-badge--warning')).toBe(false);
      expect(untrackedBadge.classList.contains('z-badge--success')).toBe(false);

      expect(requireBadge(root(), '↑ 4 voraus').classList.contains('z-badge--info')).toBe(true);
      expect(requireBadge(root(), '↓ 1 zurück').classList.contains('z-badge--warning')).toBe(true);
      expect(findBadge(root(), 'Sauber')).toBeUndefined();
    });

    it('marks untracked-only non-main worktree as dirty and omits managed/dirty card classes on main', () => {
      setInputs({
        worktree: makeWorktree({
          isMain: false,
          isManaged: true,
          dirtyCount: 0,
          untracked: 1,
        }),
      });

      let card = requireElement(root().querySelector<HTMLElement>('article.wt-card'), 'card');
      expect(component.isDirty()).toBe(true);
      expect(card.classList.contains('wt-card--dirty')).toBe(true);
      expect(card.classList.contains('wt-card--managed')).toBe(true);
      expect(findBadge(root(), '1 untracked')).toBeDefined();
      expect(findBadge(root(), 'Sauber')).toBeUndefined();

      fixture.componentRef.setInput(
        'worktree',
        makeWorktree({
          branch: 'main',
          isMain: true,
          isManaged: true,
          dirtyCount: 2,
          untracked: 1,
        }),
      );
      fixture.detectChanges();

      card = requireElement(root().querySelector<HTMLElement>('article.wt-card'), 'card');
      expect(card.classList.contains('wt-card--main')).toBe(true);
      expect(card.classList.contains('wt-card--managed')).toBe(false);
      expect(card.classList.contains('wt-card--dirty')).toBe(false);

      const mainBadge = requireBadge(root(), 'Main');
      expect(mainBadge.classList.contains('z-badge--info')).toBe(true);
      expect(mainBadge.querySelector('.z-badge__dot')).not.toBeNull();
    });
  });

  describe('created PR status alert', () => {
    it('omits status alert when createdPr is null', () => {
      setInputs({ createdPr: null });

      expect(root().querySelector('z-alert[role="status"]')).toBeNull();
    });

    it('renders role="status" success alert with safe external link and dismiss action', () => {
      let dismissed = 0;
      component.dismissCreatedPr.subscribe(() => {
        dismissed += 1;
      });

      setInputs({
        createdPr: makeCreatedPr({
          title: 'feat: oauth2 integration',
          url: 'https://git.example/org/repo/pull/42',
          draft: false,
        }),
      });

      const alert = requireElement(
        root().querySelector<HTMLElement>('z-alert[role="status"]'),
        'created PR alert',
      );
      expect(alert.classList.contains('z-alert--success')).toBe(true);
      expect(alert.getAttribute('aria-live')).toBe('polite');
      expect(alert.querySelector('.z-alert__title')?.textContent?.trim()).toBe('PR / MR erstellt');
      expect(alert.textContent).toContain('feat: oauth2 integration');

      const link = requireElement(
        alert.querySelector<HTMLAnchorElement>('a'),
        'created PR link',
      );
      expect(link.getAttribute('href')).toBe('https://git.example/org/repo/pull/42');
      expect(link.getAttribute('target')).toBe('_blank');
      expect(link.getAttribute('rel')).toBe('noopener noreferrer');
      expect(link.textContent).toContain('PR / MR öffnen');

      requireButton(alert, 'Ausblenden').click();
      expect(dismissed).toBe(1);
    });

    it('renders draft alert title and omits external link when URL is empty', () => {
      setInputs({
        createdPr: makeCreatedPr({
          title: 'wip: auth refactor',
          url: '',
          draft: true,
        }),
      });

      const alert = requireElement(
        root().querySelector<HTMLElement>('z-alert[role="status"]'),
        'draft PR alert',
      );
      expect(alert.querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'Draft PR / MR erstellt',
      );
      expect(alert.textContent).toContain('wip: auth refactor');
      expect(alert.querySelector('a')).toBeNull();
      expect(findButtonByText(alert, 'Ausblenden')).toBeDefined();
    });
  });

  describe('merge bar and merge strategy select', () => {
    it('renders merge strategy options, emits valid strategy changes, and ignores invalid values', async () => {
      const strategies: WorktreeMergeStrategy[] = [];
      component.mergeStrategyChange.subscribe((value: WorktreeMergeStrategy) => {
        strategies.push(value);
      });

      setInputs({
        worktree: makeWorktree({ branch: 'agent/auth' }),
        mergeConfig: makeMergeConfig({ strategy: 'squash' }),
      });
      await flushMicrotasks();
      fixture.detectChanges();

      const select = requireElement(
        root().querySelector<HTMLSelectElement>('select[aria-label="Merge-Strategie für agent/auth"]'),
        'merge strategy select',
      );
      const renderedOptions = Array.from(select.querySelectorAll('option')).map((opt) => ({
        value: opt.value,
        label: opt.textContent?.trim() ?? '',
      }));
      expect(renderedOptions).toEqual(
        MERGE_STRATEGY_OPTIONS.map((option) => ({ value: option.value, label: option.label })),
      );
      expect(select.value).toBe('squash');

      setSelectValue(select, 'ff-only');
      setSelectValue(select, 'no-ff');
      component.onMergeStrategyChange('rebase');
      fixture.detectChanges();

      expect(strategies).toEqual(['ff-only', 'no-ff']);
    });

    it('emits merge checkbox toggles and mergeWorktree action and reflects loading state', () => {
      const deleteAfterValues: boolean[] = [];
      const deleteBranchValues: boolean[] = [];
      let mergeCount = 0;

      component.mergeDeleteAfterChange.subscribe((value: boolean) => {
        deleteAfterValues.push(value);
      });
      component.mergeDeleteBranchChange.subscribe((value: boolean) => {
        deleteBranchValues.push(value);
      });
      component.mergeWorktree.subscribe(() => {
        mergeCount += 1;
      });

      setInputs({
        mergeConfig: makeMergeConfig({
          strategy: 'no-ff',
          deleteAfterMerge: false,
          deleteBranch: true,
        }),
        merging: false,
      });

      const mergeBar = requireElement(
        root().querySelector<HTMLElement>('.wt-merge-bar'),
        'merge bar',
      );
      const deleteAfterCb = requireCheckboxInput(mergeBar, 'Worktree danach entfernen');
      const deleteBranchCb = requireCheckboxInput(mergeBar, 'Branch danach löschen');
      expect(deleteAfterCb.checked).toBe(false);
      expect(deleteBranchCb.checked).toBe(true);

      toggleCheckbox(deleteAfterCb, true);
      toggleCheckbox(deleteBranchCb, false);
      expect(deleteAfterValues).toEqual([true]);
      expect(deleteBranchValues).toEqual([false]);

      const mergeBtn = requireButton(mergeBar, 'In Main mergen');
      expect(mergeBtn.getAttribute('aria-busy')).toBeNull();
      mergeBtn.click();
      expect(mergeCount).toBe(1);

      fixture.componentRef.setInput('merging', true);
      fixture.detectChanges();
      expect(mergeBtn.getAttribute('aria-busy')).toBe('true');
      expect(mergeBtn.getAttribute('aria-disabled')).toBe('true');
      expect(mergeBtn.querySelector('z-spinner')).not.toBeNull();
    });

    it('hides merge bar for main, detached, and empty-branch worktrees', () => {
      setInputs({ worktree: makeWorktree({ isMain: true, branch: 'main' }) });
      expect(root().querySelector('.wt-merge-bar')).toBeNull();

      fixture.componentRef.setInput(
        'worktree',
        makeWorktree({ isMain: false, isDetached: true, branch: 'agent/detached' }),
      );
      fixture.detectChanges();
      expect(root().querySelector('.wt-merge-bar')).toBeNull();

      fixture.componentRef.setInput(
        'worktree',
        makeWorktree({ isMain: false, isDetached: false, branch: '' }),
      );
      fixture.detectChanges();
      expect(root().querySelector('.wt-merge-bar')).toBeNull();
    });
  });

  describe('action outputs and state guards', () => {
    it('emits copyPath, openDiff, toggleAgentForm, togglePrForm, toggleLock, and remove outputs', () => {
      let copyCount = 0;
      let diffCount = 0;
      let agentToggleCount = 0;
      let prToggleCount = 0;
      let lockToggleCount = 0;
      let removeCount = 0;
      const forceValues: boolean[] = [];
      const removeBranchValues: boolean[] = [];

      component.copyPath.subscribe(() => {
        copyCount += 1;
      });
      component.openDiff.subscribe(() => {
        diffCount += 1;
      });
      component.toggleAgentForm.subscribe(() => {
        agentToggleCount += 1;
      });
      component.togglePrForm.subscribe(() => {
        prToggleCount += 1;
      });
      component.toggleLock.subscribe(() => {
        lockToggleCount += 1;
      });
      component.forceRemoveChange.subscribe((value: boolean) => {
        forceValues.push(value);
      });
      component.removeDeleteBranchChange.subscribe((value: boolean) => {
        removeBranchValues.push(value);
      });
      component.removeWorktree.subscribe(() => {
        removeCount += 1;
      });

      setInputs({
        worktree: makeWorktree({ isMain: false, isDetached: false, locked: false }),
        agentOpen: false,
        prOpen: false,
        forceRemove: false,
        removeDeleteBranch: true,
      });

      requireButton(root(), 'Pfad kopieren').click();
      requireButton(root(), 'Diff ansehen').click();
      requireButton(root(), 'Agent starten').click();
      requireButton(root(), 'PR / MR erstellen').click();

      const lockBtn = requireButton(root(), 'Sperren');
      expect(lockBtn.querySelector('z-icon')?.textContent?.trim()).toBe('lock');
      lockBtn.click();

      const removeGroup = requireElement(
        root().querySelector<HTMLElement>('.wt-remove-group'),
        'remove group',
      );
      const forceCb = requireCheckboxInput(removeGroup, 'Force');
      const deleteBranchCb = requireCheckboxInput(removeGroup, 'Branch löschen');
      expect(forceCb.checked).toBe(false);
      expect(deleteBranchCb.checked).toBe(true);
      toggleCheckbox(forceCb, true);
      toggleCheckbox(deleteBranchCb, false);

      requireButton(removeGroup, 'Entfernen').click();

      expect(copyCount).toBe(1);
      expect(diffCount).toBe(1);
      expect(agentToggleCount).toBe(1);
      expect(prToggleCount).toBe(1);
      expect(lockToggleCount).toBe(1);
      expect(forceValues).toEqual([true]);
      expect(removeBranchValues).toEqual([false]);
      expect(removeCount).toBe(1);
    });

    it('updates labels, icons, disabled flags, and loading states across locked, busy, and detached cards', () => {
      setInputs({
        worktree: makeWorktree({ isMain: false, isDetached: true, branch: '', locked: true }),
        agentOpen: true,
        prOpen: true,
        loadingDiff: true,
        locking: true,
        lockDisabled: true,
        removing: true,
      });

      const diffBtn = requireButton(root(), 'Diff ansehen');
      expect(diffBtn.getAttribute('aria-busy')).toBe('true');

      expect(findButtonByText(root(), 'Agent-Formular schließen')).toBeDefined();

      const prBtn = requireButton(root(), 'PR-Formular schließen');
      expect(prBtn.disabled).toBe(true);

      const unlockBtn = requireButton(root(), 'Entsperren');
      expect(unlockBtn.querySelector('z-icon')?.textContent?.trim()).toBe('lock_open');
      expect(unlockBtn.disabled).toBe(true);
      expect(unlockBtn.getAttribute('aria-busy')).toBe('true');

      const removeGroup = requireElement(
        root().querySelector<HTMLElement>('.wt-remove-group'),
        'remove group',
      );
      expect(findCheckboxInput(removeGroup, 'Force')).toBeDefined();
      expect(findCheckboxInput(removeGroup, 'Branch löschen')).toBeUndefined();

      const removeBtn = requireButton(removeGroup, 'Entfernen');
      expect(removeBtn.disabled).toBe(true);
      expect(removeBtn.getAttribute('aria-busy')).toBe('true');
    });

    it('hides non-main controls and disables removal on the main worktree', () => {
      setInputs({
        worktree: makeWorktree({ isMain: true, branch: 'main' }),
        prOpen: true,
      });

      expect(root().querySelector('app-worktree-pr-form')).toBeNull();
      expect(findButtonByText(root(), 'PR / MR erstellen')).toBeUndefined();
      expect(findButtonByText(root(), 'PR-Formular schließen')).toBeUndefined();
      expect(findButtonByText(root(), 'Sperren')).toBeUndefined();
      expect(findButtonByText(root(), 'Entsperren')).toBeUndefined();

      const removeGroup = requireElement(
        root().querySelector<HTMLElement>('.wt-remove-group'),
        'remove group',
      );
      expect(findCheckboxInput(removeGroup, 'Force')).toBeUndefined();
      expect(findCheckboxInput(removeGroup, 'Branch löschen')).toBeUndefined();
      expect(requireButton(removeGroup, 'Entfernen').disabled).toBe(true);
    });

    it('forwards inline agent and PR form outputs to card outputs', async () => {
      const promptChanges: string[] = [];
      const providerChanges: string[] = [];
      const modelChanges: string[] = [];
      const effortChanges: string[] = [];
      let agentLaunches = 0;
      let agentCloses = 0;

      const prTitleChanges: string[] = [];
      const prBodyChanges: string[] = [];
      const prDraftChanges: boolean[] = [];
      let prSubmits = 0;
      let prCloses = 0;

      component.agentPromptChange.subscribe((value: string) => promptChanges.push(value));
      component.agentProviderChange.subscribe((value: string) => providerChanges.push(value));
      component.agentModelChange.subscribe((value: string) => modelChanges.push(value));
      component.agentEffortChange.subscribe((value: string) => effortChanges.push(value));
      component.launchAgent.subscribe(() => {
        agentLaunches += 1;
      });
      component.closeAgentForm.subscribe(() => {
        agentCloses += 1;
      });

      component.prTitleChange.subscribe((value: string) => prTitleChanges.push(value));
      component.prBodyChange.subscribe((value: string) => prBodyChanges.push(value));
      component.prDraftChange.subscribe((value: boolean) => prDraftChanges.push(value));
      component.createPr.subscribe(() => {
        prSubmits += 1;
      });
      component.closePrForm.subscribe(() => {
        prCloses += 1;
      });

      setInputs({
        worktree: makeWorktree({ id: 'wt-42', isMain: false }),
        agentOpen: true,
        agentForm: makeAgentForm({ prompt: 'Run audit' }),
        availableProviders: [
          makeProvider({ id: 'claude', name: 'Claude' }),
          makeProvider({ id: 'codex', name: 'Codex' }),
        ],
        availableModels: [{ id: 'sonnet-4', label: 'Sonnet 4' }],
        prOpen: true,
        prForm: makePrForm({ title: 'feat: audit', body: 'Initial draft', draft: false }),
      });
      await flushMicrotasks();
      fixture.detectChanges();

      const agentFormEl = requireElement(
        root().querySelector<HTMLElement>('app-worktree-agent-form'),
        'agent form',
      );
      setTextControlValue(
        requireElement(
          agentFormEl.querySelector<HTMLTextAreaElement>('#wt-prompt-wt-42'),
          'agent prompt textarea',
        ),
        'Verify auth flow',
      );
      setSelectValue(
        requireElement(
          agentFormEl.querySelector<HTMLSelectElement>('#wt-prov-wt-42'),
          'agent provider select',
        ),
        'codex',
      );
      setSelectValue(
        requireElement(
          agentFormEl.querySelector<HTMLSelectElement>('#wt-model-wt-42'),
          'agent model select',
        ),
        'sonnet-4',
      );
      setSelectValue(
        requireElement(
          agentFormEl.querySelector<HTMLSelectElement>('#wt-effort-wt-42'),
          'agent effort select',
        ),
        'high',
      );
      requireButton(agentFormEl, 'Agent im Worktree starten').click();
      requireElement(
        agentFormEl.querySelector<HTMLButtonElement>('button[aria-label="Agenten-Formular schließen"]'),
        'close agent form button',
      ).click();

      const prFormEl = requireElement(
        root().querySelector<HTMLElement>('app-worktree-pr-form'),
        'PR form',
      );
      setTextControlValue(
        requireElement(
          prFormEl.querySelector<HTMLInputElement>('#wt-pr-title-wt-42'),
          'PR title input',
        ),
        'feat: harden oauth',
      );
      setTextControlValue(
        requireElement(
          prFormEl.querySelector<HTMLTextAreaElement>('#wt-pr-body-wt-42'),
          'PR body textarea',
        ),
        'Adds regression tests',
      );
      toggleCheckbox(
        requireElement(
          prFormEl.querySelector<HTMLInputElement>('input[role="switch"][aria-label="Als Draft erstellen"]'),
          'PR draft toggle',
        ),
        true,
      );
      requireButton(prFormEl, 'PR / MR erstellen').click();
      requireElement(
        prFormEl.querySelector<HTMLButtonElement>('button[aria-label="PR-Formular schließen"]'),
        'close PR form button',
      ).click();

      expect(promptChanges).toEqual(['Verify auth flow']);
      expect(providerChanges).toEqual(['codex']);
      expect(modelChanges).toEqual(['sonnet-4']);
      expect(effortChanges).toEqual(['high']);
      expect(agentLaunches).toBe(1);
      expect(agentCloses).toBe(1);

      expect(prTitleChanges).toEqual(['feat: harden oauth']);
      expect(prBodyChanges).toEqual(['Adds regression tests']);
      expect(prDraftChanges).toEqual([true]);
      expect(prSubmits).toBe(1);
      expect(prCloses).toBe(1);
    });
  });
});
