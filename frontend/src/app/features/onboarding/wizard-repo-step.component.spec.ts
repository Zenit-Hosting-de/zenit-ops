import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ZSegmentOption } from 'zenit-ui';
import type {
  DetectedSolutionGroup,
  DirEntry,
  FSBrowseResult,
  ProviderStatus,
  Workspace,
} from '../../core/models';
import type { LayerConfig } from '../../core/pipelines.models';
import { WIZARD_MODE_OPTIONS } from './onboarding-ui.util';
import type {
  DraftSolutionRepo,
  RepoProviderChangeEvent,
  RepoRoleChangeEvent,
} from './onboarding-ui.util';
import { WizardRepoStepComponent } from './wizard-repo-step.component';

interface WizardRepoStepInputs {
  modeOptions: ZSegmentOption[];
  wizardMode: string;
  solutionGroups: readonly DetectedSolutionGroup[];
  workspaces: readonly Workspace[];
  providers: readonly ProviderStatus[];
  solutionRepos: readonly DraftSolutionRepo[];
  browseResult: FSBrowseResult | null;
  manualPath: string;
  repoFilter: string;
  scannedRepos: readonly DirEntry[];
  scanningRepos: boolean;
  submitting: boolean;
  selectedSinglePath: string;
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

function makeDir(overrides: Partial<DirEntry> = {}): DirEntry {
  return {
    name: 'acme-backend',
    path: '/srv/acme/acme-backend',
    isGitRepo: true,
    hasHarness: false,
    hasClaudeDir: false,
    techStack: ['Go'],
    registered: false,
    ...overrides,
  };
}

function makeDraftRepo(overrides: Partial<DraftSolutionRepo> = {}): DraftSolutionRepo {
  return {
    id: 'acme-backend',
    name: 'acme-backend',
    path: '/srv/acme/acme-backend',
    role: 'backend',
    provider: 'antigravity',
    postHook: 'go test ./...',
    hasClaudeDir: false,
    techStack: ['Go'],
    ...overrides,
  };
}

function makeBrowseResult(overrides: Partial<FSBrowseResult> = {}): FSBrowseResult {
  return {
    currentPath: '/srv/acme',
    parentPath: '/srv',
    current: makeDir({
      name: 'acme',
      path: '/srv/acme',
      isGitRepo: false,
      techStack: [],
    }),
    directories: [],
    ...overrides,
  };
}

function makeLayer(id: string, name: string, path: string): LayerConfig {
  return {
    id,
    name,
    path,
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 2,
  };
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const id = overrides.id ?? 'ws-1';
  return {
    id,
    name: 'Acme Platform',
    path: '/srv/acme',
    group: 'Produkte',
    defaultProvider: 'antigravity',
    createdAt: '2026-12-01T00:00:00Z',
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

function makeGroup(overrides: Partial<DetectedSolutionGroup> = {}): DetectedSolutionGroup {
  return {
    name: 'Acme Suite',
    parentPath: '/srv/acme',
    repos: [
      makeDir({
        name: 'acme-backend',
        path: '/srv/acme/acme-backend',
        suggestedRole: 'backend',
        techStack: ['Go'],
      }),
      makeDir({
        name: 'acme-misc',
        path: '/srv/acme/acme-misc',
        techStack: ['Node.js'],
      }),
    ],
    suggestedTopology: 'steuerer-hub',
    alreadyRegistered: false,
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

function findButtonByText(container: ParentNode, label: string): HTMLButtonElement | undefined {
  return Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
    (btn.textContent ?? '').includes(label),
  );
}

function requireButtonByText(container: ParentNode, label: string): HTMLButtonElement {
  const button = findButtonByText(container, label);
  expect(button, `button containing "${label}"`).toBeDefined();
  if (!button) {
    throw new Error(`Expected button containing "${label}" to exist`);
  }
  return button;
}

function setInputValue(input: HTMLInputElement, value: string): void {
  input.value = value;
  input.dispatchEvent(new Event('input'));
}

function setSelectValue(select: HTMLSelectElement, value: string): void {
  select.value = value;
  select.dispatchEvent(new Event('change'));
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('WizardRepoStepComponent', () => {
  let fixture: ComponentFixture<WizardRepoStepComponent>;
  let component: WizardRepoStepComponent;

  const backendDir = (): DirEntry =>
    makeDir({
      name: 'acme-backend',
      path: '/srv/acme/acme-backend',
      suggestedRole: 'backend',
      techStack: ['Go'],
    });

  const frontendDir = (): DirEntry =>
    makeDir({
      name: 'acme-frontend',
      path: '/srv/acme/acme-frontend',
      suggestedRole: 'frontend',
      techStack: ['Angular'],
    });

  const docsDir = (): DirEntry =>
    makeDir({
      name: 'acme-docs',
      path: '/srv/acme/acme-docs',
      isGitRepo: false,
      suggestedRole: 'service',
      techStack: ['Markdown'],
    });

  const defaultProviders = (): ProviderStatus[] => [
    makeProvider({ id: 'antigravity', name: 'Antigravity', binary: 'agy', found: true }),
    makeProvider({ id: 'claude-code', name: 'Claude Code', binary: 'claude', found: true }),
    makeProvider({ id: 'codex', name: 'Codex', binary: 'codex', found: false }),
  ];

  const defaultInputs = (): WizardRepoStepInputs => ({
    modeOptions: [...WIZARD_MODE_OPTIONS],
    wizardMode: 'solution',
    solutionGroups: [],
    workspaces: [],
    providers: defaultProviders(),
    solutionRepos: [],
    browseResult: null,
    manualPath: '',
    repoFilter: '',
    scannedRepos: [],
    scanningRepos: false,
    submitting: false,
    selectedSinglePath: '',
  });

  const root = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    root().querySelector<T>(selector);

  const getAllEl = <T extends HTMLElement>(selector: string): T[] =>
    Array.from(root().querySelectorAll<T>(selector));

  const getPanelTitles = (): string[] =>
    getAllEl<HTMLElement>('.z-panel__title').map((el) => (el.textContent ?? '').trim());

  const setInputs = (overrides: Partial<WizardRepoStepInputs> = {}): void => {
    const merged: WizardRepoStepInputs = { ...defaultInputs(), ...overrides };
    fixture.componentRef.setInput('modeOptions', merged.modeOptions);
    fixture.componentRef.setInput('wizardMode', merged.wizardMode);
    fixture.componentRef.setInput('solutionGroups', merged.solutionGroups);
    fixture.componentRef.setInput('workspaces', merged.workspaces);
    fixture.componentRef.setInput('providers', merged.providers);
    fixture.componentRef.setInput('solutionRepos', merged.solutionRepos);
    fixture.componentRef.setInput('browseResult', merged.browseResult);
    fixture.componentRef.setInput('manualPath', merged.manualPath);
    fixture.componentRef.setInput('repoFilter', merged.repoFilter);
    fixture.componentRef.setInput('scannedRepos', merged.scannedRepos);
    fixture.componentRef.setInput('scanningRepos', merged.scanningRepos);
    fixture.componentRef.setInput('submitting', merged.submitting);
    fixture.componentRef.setInput('selectedSinglePath', merged.selectedSinglePath);
    fixture.detectChanges();
  };

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [WizardRepoStepComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(WizardRepoStepComponent);
    component = fixture.componentInstance;
    setInputs();
  });

  afterEach(() => {
    fixture.destroy();
    vi.restoreAllMocks();
  });

  describe('wizard mode segment and express setup groups', () => {
    it('renders mode segment with aria-pressed states, switches helper copy, and emits wizardModeChange', () => {
      const modeChanges: string[] = [];
      const sub = component.wizardModeChange.subscribe((mode: string) => modeChanges.push(mode));

      const segment = requireElement(getEl<HTMLElement>('z-segment'), 'z-segment');
      expect(segment.getAttribute('role')).toBe('group');
      expect(segment.getAttribute('aria-label')).toBe('Projekt-Modus wählen');

      const buttons = Array.from(segment.querySelectorAll<HTMLButtonElement>('button'));
      expect(buttons).toHaveLength(2);
      expect(buttons[0].getAttribute('aria-pressed')).toBe('true');
      expect(buttons[1].getAttribute('aria-pressed')).toBe('false');
      expect(root().textContent).toContain('Multi-Repo mit zentralem Read-Only-Steuerer');

      buttons[0].click();
      expect(modeChanges).toEqual([]);

      buttons[1].click();
      expect(modeChanges).toEqual(['single']);

      setInputs({ wizardMode: 'single' });
      expect(buttons[0].getAttribute('aria-pressed')).toBe('false');
      expect(buttons[1].getAttribute('aria-pressed')).toBe('true');
      expect(root().textContent).toContain('Einzelnes Git-Repository in wenigen Sekunden');

      sub.unsubscribe();
    });

    it('renders detected solution groups, status badges, and emits quickSetupGroup and loadGroupIntoWizard', () => {
      expect(getAllEl('.wiz-express-card')).toHaveLength(0);

      const readyGroup = makeGroup({ name: 'Acme Suite', alreadyRegistered: false });
      const activeGroup = makeGroup({
        name: 'Zenit Suite',
        parentPath: '/srv/zenit',
        alreadyRegistered: true,
        repos: [
          makeDir({
            name: 'zenit-api',
            path: '/srv/zenit/zenit-api',
            suggestedRole: 'backend',
          }),
        ],
      });

      const quickSetupEvents: DetectedSolutionGroup[] = [];
      const loadEvents: DetectedSolutionGroup[] = [];
      const quickSub = component.quickSetupGroup.subscribe((grp: DetectedSolutionGroup) =>
        quickSetupEvents.push(grp),
      );
      const loadSub = component.loadGroupIntoWizard.subscribe((grp: DetectedSolutionGroup) =>
        loadEvents.push(grp),
      );

      setInputs({ solutionGroups: [readyGroup, activeGroup] });

      const cards = getAllEl<HTMLElement>('.wiz-express-card');
      expect(cards).toHaveLength(2);
      expect(cards[0].textContent).toContain('Acme Suite');
      expect(cards[0].textContent).toContain('2 Repos');
      expect(cards[0].textContent).toContain('Steuerer-Hub bereit');
      expect(cards[0].textContent).toContain('/srv/acme');
      expect(cards[0].textContent).toContain('acme-backend · backend');
      expect(cards[0].textContent).toContain('acme-misc · repo');

      expect(cards[1].textContent).toContain('Zenit Suite');
      expect(cards[1].textContent).toContain('1 Repos');
      expect(cards[1].textContent).toContain('Bereits aktiv');
      expect(cards[1].textContent).toContain('/srv/zenit');

      requireElement(
        getEl<HTMLButtonElement>('button[aria-label="Sofort einrichten (Steuerer-Hub): Acme Suite"]'),
        'quick setup button',
      ).click();
      requireElement(
        getEl<HTMLButtonElement>('button[aria-label="Anpassen: Zenit Suite"]'),
        'customize group button',
      ).click();

      expect(quickSetupEvents).toEqual([readyGroup]);
      expect(loadEvents).toEqual([activeGroup]);

      quickSub.unsubscribe();
      loadSub.unsubscribe();
    });

    it('locks express setup buttons while submitting is true', () => {
      const quickSetupSpy = vi.fn<(group: DetectedSolutionGroup) => void>();
      const sub = component.quickSetupGroup.subscribe(quickSetupSpy);

      setInputs({ solutionGroups: [makeGroup()], submitting: true });

      const quickBtn = requireElement(
        getEl<HTMLButtonElement>('button[aria-label="Sofort einrichten (Steuerer-Hub): Acme Suite"]'),
        'quick setup button',
      );
      const customizeBtn = requireElement(
        getEl<HTMLButtonElement>('button[aria-label="Anpassen: Acme Suite"]'),
        'customize group button',
      );

      expect(quickBtn.getAttribute('aria-busy')).toBe('true');
      expect(quickBtn.getAttribute('aria-disabled')).toBe('true');
      expect(customizeBtn.disabled).toBe(true);

      quickBtn.click();
      expect(quickSetupSpy).not.toHaveBeenCalled();

      sub.unsubscribe();
    });
  });

  describe('existing workspaces quick-start', () => {
    it('hides quick-start panel when empty, shows layer badges, and emits pickExistingWorkspace', () => {
      expect(getPanelTitles()).not.toContain('Schnellstart: Session für bestehendes Projekt');

      const singleLayerWs = makeWorkspace({
        id: 'ws-single',
        name: 'Single Repo App',
        path: '/srv/single',
        layers: [makeLayer('main', 'Main', '/srv/single')],
      });
      const multiLayerWs = makeWorkspace({
        id: 'ws-multi',
        name: 'Multi Repo Hub',
        path: '/srv/multi',
        layers: [
          makeLayer('steuerer', 'Steuerer', '/srv/multi'),
          makeLayer('api', 'API', '/srv/multi/api'),
          makeLayer('web', 'Web', '/srv/multi/web'),
        ],
      });

      const pickedIds: string[] = [];
      const sub = component.pickExistingWorkspace.subscribe((id: string) => pickedIds.push(id));

      setInputs({ workspaces: [singleLayerWs, multiLayerWs] });

      expect(getPanelTitles()).toContain('Schnellstart: Session für bestehendes Projekt');
      const cards = getAllEl<HTMLButtonElement>('.ops-repo-card');
      expect(cards).toHaveLength(2);
      expect(cards[0].textContent).toContain('Single Repo App');
      expect(cards[0].textContent).toContain('Bereits eingerichtet');
      expect(cards[0].textContent).toContain('/srv/single');
      expect(cards[1].textContent).toContain('Multi Repo Hub');
      expect(cards[1].textContent).toContain('3 Ebenen');
      expect(cards[1].textContent).toContain('/srv/multi');

      cards[1].click();
      expect(pickedIds).toEqual(['ws-multi']);

      sub.unsubscribe();
    });
  });

  describe('selected solution repos, select labeling, and removal', () => {
    const sampleSolutionRepos = (): DraftSolutionRepo[] => [
      makeDraftRepo({
        id: 'acme-backend',
        name: 'acme-backend',
        path: '/srv/acme/acme-backend',
        role: 'backend',
        provider: 'antigravity',
      }),
      makeDraftRepo({
        id: 'acme-frontend',
        name: 'acme-frontend',
        path: '/srv/acme/acme-frontend',
        role: 'frontend',
        provider: 'claude-code',
      }),
    ];

    it('hides the selected repos panel when empty or when wizardMode is single', () => {
      expect(root().textContent).not.toContain('Ausgewählte Repos für dieses Projekt');

      setInputs({ wizardMode: 'single', solutionRepos: sampleSolutionRepos() });
      expect(root().textContent).not.toContain('Ausgewählte Repos für dieses Projekt');
    });

    it('labels role and provider selects per repo and binds initial ngModel values', async () => {
      setInputs({ solutionRepos: sampleSolutionRepos() });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getPanelTitles()).toContain('Ausgewählte Repos für dieses Projekt (2)');

      const backendRole = requireElement(
        getEl<HTMLSelectElement>('#wiz-repo-role-0'),
        'backend role select',
      );
      const frontendRole = requireElement(
        getEl<HTMLSelectElement>('#wiz-repo-role-1'),
        'frontend role select',
      );
      const backendProvider = requireElement(
        getEl<HTMLSelectElement>('#wiz-repo-provider-0'),
        'backend provider select',
      );
      const frontendProvider = requireElement(
        getEl<HTMLSelectElement>('#wiz-repo-provider-1'),
        'frontend provider select',
      );

      expect(backendRole.getAttribute('name')).toBe('repoRole-0');
      expect(backendRole.getAttribute('aria-label')).toBe('Rolle für acme-backend');
      expect(backendRole.value).toBe('backend');
      expect(Array.from(backendRole.options).map((opt) => opt.value)).toEqual([
        'backend',
        'frontend',
        'daemon',
        'worker',
        'ui-lib',
        'service',
      ]);

      expect(frontendRole.getAttribute('name')).toBe('repoRole-1');
      expect(frontendRole.getAttribute('aria-label')).toBe('Rolle für acme-frontend');
      expect(frontendRole.value).toBe('frontend');

      expect(backendProvider.getAttribute('name')).toBe('repoProvider-0');
      expect(backendProvider.getAttribute('aria-label')).toBe('Agent-Provider für acme-backend');
      expect(backendProvider.value).toBe('antigravity');
      expect(Array.from(backendProvider.options).map((opt) => opt.value)).toEqual([
        'antigravity',
        'claude-code',
        'codex',
      ]);

      expect(frontendProvider.getAttribute('name')).toBe('repoProvider-1');
      expect(frontendProvider.getAttribute('aria-label')).toBe('Agent-Provider für acme-frontend');
      expect(frontendProvider.value).toBe('claude-code');
    });

    it('emits repoRoleChange, repoProviderChange, removeRepo, proceedToIntegration, and expressFinishCart', async () => {
      const roleEvents: RepoRoleChangeEvent[] = [];
      const providerEvents: RepoProviderChangeEvent[] = [];
      const removedIndices: number[] = [];
      const proceedSpy = vi.fn<() => void>();
      const expressSpy = vi.fn<() => void>();

      const roleSub = component.repoRoleChange.subscribe((ev: RepoRoleChangeEvent) =>
        roleEvents.push(ev),
      );
      const providerSub = component.repoProviderChange.subscribe((ev: RepoProviderChangeEvent) =>
        providerEvents.push(ev),
      );
      const removeSub = component.removeRepo.subscribe((idx: number) => removedIndices.push(idx));
      const proceedSub = component.proceedToIntegration.subscribe(proceedSpy);
      const expressSub = component.expressFinishCart.subscribe(expressSpy);

      setInputs({ solutionRepos: sampleSolutionRepos() });
      await flushMicrotasks();
      fixture.detectChanges();

      const frontendRole = requireElement(
        getEl<HTMLSelectElement>('select[aria-label="Rolle für acme-frontend"]'),
        'frontend role select',
      );
      setSelectValue(frontendRole, 'worker');

      const backendProvider = requireElement(
        getEl<HTMLSelectElement>('select[aria-label="Agent-Provider für acme-backend"]'),
        'backend provider select',
      );
      setSelectValue(backendProvider, 'codex');

      fixture.detectChanges();

      expect(roleEvents).toEqual([{ index: 1, role: 'worker' }]);
      expect(providerEvents).toEqual([{ index: 0, provider: 'codex' }]);

      requireElement(
        getEl<HTMLButtonElement>('button[aria-label="Entfernen: acme-frontend"]'),
        'remove frontend button',
      ).click();
      expect(removedIndices).toEqual([1]);

      requireButtonByText(root(), 'Topologie & Optionen anpassen').click();
      requireButtonByText(root(), 'Sofort als Steuerer-Hub einrichten').click();
      expect(proceedSpy).toHaveBeenCalledTimes(1);
      expect(expressSpy).toHaveBeenCalledTimes(1);

      setInputs({ solutionRepos: sampleSolutionRepos(), submitting: true });
      const expressBtn = requireButtonByText(root(), 'Sofort als Steuerer-Hub einrichten');
      expect(expressBtn.getAttribute('aria-busy')).toBe('true');
      expect(expressBtn.getAttribute('aria-disabled')).toBe('true');
      expressBtn.click();
      expect(expressSpy).toHaveBeenCalledTimes(1);

      roleSub.unsubscribe();
      providerSub.unsubscribe();
      removeSub.unsubscribe();
      proceedSub.unsubscribe();
      expressSub.unsubscribe();
    });
  });

  describe('directory browser and manual path input', () => {
    it('binds manual path input with label and emits manualPathChange and browsePath', async () => {
      const pathChanges: string[] = [];
      const browseEvents: string[] = [];
      const pathSub = component.manualPathChange.subscribe((val: string) => pathChanges.push(val));
      const browseSub = component.browsePath.subscribe((val: string) => browseEvents.push(val));

      setInputs({ manualPath: '/srv/workspace' });
      await flushMicrotasks();
      fixture.detectChanges();

      const label = requireElement(
        getEl<HTMLLabelElement>('label[for="wiz-manual-path"]'),
        'manual path label',
      );
      expect(label.classList.contains('z-visually-hidden')).toBe(true);
      expect(label.textContent?.trim()).toBe('Ordnerpfad');

      const input = requireElement(getEl<HTMLInputElement>('#wiz-manual-path'), 'manual path input');
      expect(input.getAttribute('name')).toBe('manualPath');
      expect(input.value).toBe('/srv/workspace');

      setInputValue(input, '/srv/acme-next');
      expect(pathChanges).toEqual(['/srv/acme-next']);

      setInputs({ manualPath: '/srv/acme-next' });
      await flushMicrotasks();
      fixture.detectChanges();

      input.dispatchEvent(new KeyboardEvent('keyup', { key: 'Enter', bubbles: true }));
      requireElement(
        getEl<HTMLButtonElement>('button[aria-label="Öffnen: eingegebenen Ordnerpfad"]'),
        'open manual path button',
      ).click();

      expect(browseEvents).toEqual(['/srv/acme-next', '/srv/acme-next']);

      pathSub.unsubscribe();
      browseSub.unsubscribe();
    });

    it('renders browser actions, counts only git repos for bulk import, and handles empty parentPath', () => {
      expect(component.browsedGitRepos()).toEqual([]);
      expect(root().textContent).not.toContain('Aktuell:');
      expect(findButtonByText(root(), 'Ebene hoch')).toBeUndefined();
      expect(findButtonByText(root(), 'Git-Repos hier übernehmen')).toBeUndefined();

      const browseEvents: string[] = [];
      const addAllSpy = vi.fn<() => void>();
      const pickEvents: DirEntry[] = [];
      const browseSub = component.browsePath.subscribe((path: string) => browseEvents.push(path));
      const addAllSub = component.addAllBrowsedRepos.subscribe(addAllSpy);
      const pickSub = component.pickDirEntry.subscribe((entry: DirEntry) => pickEvents.push(entry));

      const backend = backendDir();
      const frontend = frontendDir();
      const docs = docsDir();
      const current = makeDir({
        name: 'acme',
        path: '/srv/acme',
        isGitRepo: false,
        techStack: [],
      });

      setInputs({
        browseResult: makeBrowseResult({
          currentPath: '/srv/acme',
          parentPath: '/srv',
          current,
          directories: [docs, backend, frontend],
        }),
      });

      expect(component.browsedGitRepos()).toEqual([backend, frontend]);
      expect(root().textContent).toContain('Aktuell: /srv/acme');

      requireButtonByText(root(), 'Ebene hoch').click();
      requireButtonByText(root(), '+ Alle 2 Git-Repos hier übernehmen').click();
      requireButtonByText(root(), '+ Diesen Ordner hinzufügen').click();

      expect(browseEvents).toEqual(['/srv']);
      expect(addAllSpy).toHaveBeenCalledTimes(1);
      expect(pickEvents).toEqual([current]);

      setInputs({
        wizardMode: 'single',
        browseResult: makeBrowseResult({
          currentPath: '/srv/acme',
          parentPath: '',
          current,
          directories: [docs, backend, frontend],
        }),
      });

      expect(findButtonByText(root(), 'Ebene hoch')).toBeUndefined();
      expect(findButtonByText(root(), 'Git-Repos hier übernehmen')).toBeUndefined();
      expect(findButtonByText(root(), '+ Diesen Ordner hinzufügen')).toBeUndefined();
      requireButtonByText(root(), 'Diesen Ordner wählen').click();
      expect(pickEvents).toEqual([current, current]);

      setInputs({
        wizardMode: 'solution',
        browseResult: makeBrowseResult({
          directories: [docs, backend],
        }),
      });
      expect(component.browsedGitRepos()).toEqual([backend]);
      expect(findButtonByText(root(), 'Git-Repos hier übernehmen')).toBeUndefined();

      browseSub.unsubscribe();
      addAllSub.unsubscribe();
      pickSub.unsubscribe();
    });

    it('renders directory badges, selection state, and mode-aware aria-labels on directory cards', () => {
      const browseEvents: string[] = [];
      const pickEvents: DirEntry[] = [];
      const browseSub = component.browsePath.subscribe((path: string) => browseEvents.push(path));
      const pickSub = component.pickDirEntry.subscribe((entry: DirEntry) => pickEvents.push(entry));

      const backend = backendDir();
      const frontend = frontendDir();
      const docs = docsDir();

      setInputs({
        wizardMode: 'solution',
        solutionRepos: [makeDraftRepo({ path: backend.path })],
        browseResult: makeBrowseResult({ directories: [backend, frontend, docs] }),
      });

      const cards = getAllEl<HTMLElement>('.ops-repo-card');
      expect(cards).toHaveLength(3);
      expect(cards[0].classList.contains('ops-repo-card--selected')).toBe(true);
      expect(cards[1].classList.contains('ops-repo-card--selected')).toBe(false);
      expect(cards[2].classList.contains('ops-repo-card--selected')).toBe(false);

      expect(cards[0].textContent).toContain('Git');
      expect(cards[0].textContent).toContain('backend');
      expect(cards[0].textContent).toContain('Go');
      expect(cards[2].textContent).not.toContain('Git');
      expect(cards[2].textContent).not.toContain('service');
      expect(cards[2].textContent).toContain('Markdown');

      const removeBackendBtn = requireElement(
        cards[0].querySelector<HTMLButtonElement>('button[aria-label="Entfernen: acme-backend"]'),
        'remove backend dir button',
      );
      const addFrontendBtn = requireElement(
        getEl<HTMLButtonElement>('button[aria-label="+ Hinzufügen: acme-frontend"]'),
        'add frontend dir button',
      );
      expect(removeBackendBtn.textContent?.trim()).toBe('Entfernen');
      expect(addFrontendBtn.textContent?.trim()).toBe('+ Hinzufügen');

      requireElement(
        getEl<HTMLButtonElement>('button[aria-label="Öffnen: acme-frontend"]'),
        'open frontend dir button',
      ).click();
      removeBackendBtn.click();
      addFrontendBtn.click();

      expect(browseEvents).toEqual([frontend.path]);
      expect(pickEvents).toEqual([backend, frontend]);

      setInputs({
        wizardMode: 'single',
        selectedSinglePath: frontend.path,
        browseResult: makeBrowseResult({ directories: [backend, frontend] }),
      });

      const singleCards = getAllEl<HTMLElement>('.ops-repo-card');
      expect(singleCards[0].classList.contains('ops-repo-card--selected')).toBe(false);
      expect(singleCards[1].classList.contains('ops-repo-card--selected')).toBe(true);

      const selectBackendBtn = requireElement(
        getEl<HTMLButtonElement>('button[aria-label="Auswählen: acme-backend"]'),
        'select backend single button',
      );
      const removeFrontendBtn = requireElement(
        getEl<HTMLButtonElement>('button[aria-label="Entfernen: acme-frontend"]'),
        'remove frontend single button',
      );
      expect(selectBackendBtn.textContent?.trim()).toBe('Auswählen');
      expect(removeFrontendBtn.textContent?.trim()).toBe('Entfernen');

      browseSub.unsubscribe();
      pickSub.unsubscribe();
    });
  });

  describe('scanned repository filtering, selection, and aria-pressed', () => {
    it('shows scanning and empty-state messages when filteredScannedRepos is empty', () => {
      setInputs({ scannedRepos: [], scanningRepos: true });
      expect(getPanelTitles()).toContain('Alle gefundenen Git-Repositories (0)');
      expect(getEl('.wiz-empty-copy')?.textContent?.trim()).toBe(
        'Durchsuche lokale Projekt-Ordner…',
      );

      setInputs({ scannedRepos: [], scanningRepos: false });
      expect(getEl('.wiz-empty-copy')?.textContent?.trim()).toBe(
        'Keine passenden Git-Repos gefunden — nutze einfach den Ordner-Browser oben.',
      );
    });

    it('emits repoFilterChange and filters scanned repos by name, path, role, and techStack', async () => {
      const filterChanges: string[] = [];
      const sub = component.repoFilterChange.subscribe((query: string) =>
        filterChanges.push(query),
      );

      const backend = backendDir();
      const frontend = frontendDir();
      const generic = makeDir({
        name: 'ops-scripts',
        path: '/opt/tools/ops-scripts',
        suggestedRole: undefined,
        techStack: ['Rust'],
      });

      setInputs({ scannedRepos: [backend, frontend, generic], repoFilter: '' });
      await flushMicrotasks();
      fixture.detectChanges();

      const filterLabel = requireElement(
        getEl<HTMLLabelElement>('label[for="wiz-repo-filter"]'),
        'repo filter label',
      );
      expect(filterLabel.classList.contains('z-visually-hidden')).toBe(true);
      expect(filterLabel.textContent?.trim()).toBe('Repositories filtern');

      const filterInput = requireElement(
        getEl<HTMLInputElement>('#wiz-repo-filter'),
        'repo filter input',
      );
      expect(filterInput.getAttribute('name')).toBe('repoFilter');
      setInputValue(filterInput, 'ANGULAR');
      expect(filterChanges).toEqual(['ANGULAR']);

      setInputs({ scannedRepos: [backend, frontend, generic], repoFilter: '  ANGULAR  ' });
      expect(component.filteredScannedRepos()).toEqual([frontend]);
      expect(getPanelTitles()).toContain('Alle gefundenen Git-Repositories (1)');
      expect(getAllEl<HTMLButtonElement>('.ops-repo-card')).toHaveLength(1);

      setInputs({ scannedRepos: [backend, frontend, generic], repoFilter: 'backend' });
      expect(component.filteredScannedRepos()).toEqual([backend]);

      setInputs({ scannedRepos: [backend, frontend, generic], repoFilter: '/opt/tools' });
      expect(component.filteredScannedRepos()).toEqual([generic]);
      expect(getEl('.ops-repo-card')?.textContent).toContain('Git-Repo');

      setInputs({ scannedRepos: [backend, frontend, generic], repoFilter: 'nonexistent' });
      expect(component.filteredScannedRepos()).toEqual([]);
      expect(getPanelTitles()).toContain('Alle gefundenen Git-Repositories (0)');
      expect(getEl('.wiz-empty-copy')?.textContent).toContain('Keine passenden Git-Repos gefunden');

      sub.unsubscribe();
    });

    it('sets aria-pressed in solution mode, omits it in single mode, and emits pickDirEntry on click', () => {
      const pickEvents: DirEntry[] = [];
      const sub = component.pickDirEntry.subscribe((entry: DirEntry) => pickEvents.push(entry));

      const backend = backendDir();
      const frontend = frontendDir();
      const generic = makeDir({
        name: 'ops-scripts',
        path: '/srv/acme/ops-scripts',
        suggestedRole: undefined,
        techStack: ['Shell'],
      });

      setInputs({
        wizardMode: 'solution',
        solutionRepos: [makeDraftRepo({ path: backend.path })],
        scannedRepos: [backend, frontend, generic],
      });

      expect(component.checkPathSelected(backend.path)).toBe(true);
      expect(component.checkPathSelected(frontend.path)).toBe(false);

      const solutionCards = getAllEl<HTMLButtonElement>('.ops-repo-card');
      expect(solutionCards).toHaveLength(3);
      expect(solutionCards[0].getAttribute('aria-pressed')).toBe('true');
      expect(solutionCards[0].classList.contains('ops-repo-card--selected')).toBe(true);
      expect(solutionCards[0].textContent).toContain('Ausgewählt');

      expect(solutionCards[1].getAttribute('aria-pressed')).toBe('false');
      expect(solutionCards[1].classList.contains('ops-repo-card--selected')).toBe(false);
      expect(solutionCards[1].textContent).toContain('frontend');

      expect(solutionCards[2].getAttribute('aria-pressed')).toBe('false');
      expect(solutionCards[2].textContent).toContain('Git-Repo');

      solutionCards[1].click();
      expect(pickEvents).toEqual([frontend]);

      setInputs({
        wizardMode: 'single',
        solutionRepos: [makeDraftRepo({ path: backend.path })],
        selectedSinglePath: frontend.path,
        scannedRepos: [backend, frontend, generic],
      });

      expect(component.checkPathSelected(backend.path)).toBe(false);
      expect(component.checkPathSelected(frontend.path)).toBe(true);

      const singleCards = getAllEl<HTMLButtonElement>('.ops-repo-card');
      expect(singleCards[0].getAttribute('aria-pressed')).toBeNull();
      expect(singleCards[0].classList.contains('ops-repo-card--selected')).toBe(false);
      expect(singleCards[1].getAttribute('aria-pressed')).toBeNull();
      expect(singleCards[1].classList.contains('ops-repo-card--selected')).toBe(true);
      expect(singleCards[1].textContent).toContain('Ausgewählt');
      expect(singleCards[2].getAttribute('aria-pressed')).toBeNull();

      singleCards[0].click();
      expect(pickEvents).toEqual([frontend, backend]);

      sub.unsubscribe();
    });
  });
});
