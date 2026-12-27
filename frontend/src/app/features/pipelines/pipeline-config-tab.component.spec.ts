import { type ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { ZToast } from 'zenit-ui';
import type {
  DeployProfile,
  LayerConfig,
  ProviderStatus,
  SSHGroup,
  SSHHost,
} from '../../core/models';
import { PipelineConfigTabComponent } from './pipeline-config-tab.component';
import {
  PIPELINE_PRESET_DEFINITIONS,
  type PipelinePresetKind,
} from './pipeline-presets.util';

interface MockZToast {
  readonly show: ReturnType<typeof vi.fn<ZToast['show']>>;
  readonly info: ReturnType<typeof vi.fn<ZToast['info']>>;
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

interface ConfigTabInputs {
  readonly layers: LayerConfig[];
  readonly providers?: ProviderStatus[];
  readonly defaultProvider?: string;
  readonly sshGroups?: SSHGroup[];
  readonly sshHosts?: SSHHost[];
  readonly savingLayers?: boolean;
}

function makeLayer(overrides: Partial<LayerConfig> = {}): LayerConfig {
  return {
    id: 'backend',
    name: 'Backend',
    path: '/repo/backend',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 3,
    ...overrides,
  };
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

function makeSSHGroup(overrides: Partial<SSHGroup> = {}): SSHGroup {
  return {
    id: 'ssh-grp-1',
    name: 'Staging',
    hostIds: ['host-1'],
    accessMode: 'read-only',
    createdAt: '2026-12-27T08:00:00Z',
    ...overrides,
  };
}

function makeSSHHost(overrides: Partial<SSHHost> = {}): SSHHost {
  return {
    id: 'host-1',
    name: 'staging-01',
    host: 'staging.internal',
    port: 22,
    user: 'deploy',
    keyPath: '/keys/id_ed25519',
    createdAt: '2026-12-27T08:00:00Z',
    ...overrides,
  };
}

function requireElement<T extends Element>(el: T | null, label: string): T {
  expect(el, label).not.toBeNull();
  if (!el) {
    throw new Error(`Expected element "${label}" to exist`);
  }
  return el;
}

describe('PipelineConfigTabComponent', () => {
  let fixture: ComponentFixture<PipelineConfigTabComponent>;
  let component: PipelineConfigTabComponent;
  let mockToast: MockZToast;

  const root = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getEl = <T extends Element>(selector: string): T | null =>
    root().querySelector<T>(selector);

  const getAllEl = <T extends Element>(selector: string): T[] =>
    Array.from(root().querySelectorAll<T>(selector));

  const findButtonContaining = (
    container: ParentNode,
    label: string,
  ): HTMLButtonElement => {
    const match = Array.from(
      container.querySelectorAll<HTMLButtonElement>('button'),
    ).find((btn) => (btn.textContent ?? '').includes(label));
    return requireElement(match ?? null, `button containing "${label}"`);
  };

  const getTableRows = (): HTMLTableRowElement[] =>
    getAllEl<HTMLTableRowElement>('table.pipe-layer-table tbody tr');

  const getPanelTitles = (): string[] =>
    getAllEl<HTMLElement>('z-panel h3.z-panel__title').map((el) =>
      (el.textContent ?? '').trim(),
    );

  const getForm = (): HTMLFormElement =>
    requireElement(getEl<HTMLFormElement>('form'), 'layer config form');

  const getSubmitButton = (): HTMLButtonElement =>
    requireElement(
      getForm().querySelector<HTMLButtonElement>('button[type="submit"]'),
      'form submit button',
    );

  const getInput = (id: string): HTMLInputElement =>
    requireElement(getEl<HTMLInputElement>(`#${id}`), `input #${id}`);

  const getTextarea = (id: string): HTMLTextAreaElement =>
    requireElement(getEl<HTMLTextAreaElement>(`#${id}`), `textarea #${id}`);

  const getSelect = (id: string): HTMLSelectElement =>
    requireElement(getEl<HTMLSelectElement>(`#${id}`), `select #${id}`);

  const getCheckbox = (ariaLabel: string): HTMLInputElement =>
    requireElement(
      getEl<HTMLInputElement>(
        `z-checkbox input[type="checkbox"][aria-label="${ariaLabel}"]`,
      ),
      `checkbox "${ariaLabel}"`,
    );

  const getToggle = (ariaLabel: string): HTMLInputElement =>
    requireElement(
      getEl<HTMLInputElement>(
        `z-toggle input[role="switch"][aria-label="${ariaLabel}"]`,
      ),
      `toggle "${ariaLabel}"`,
    );

  const stabilize = async (): Promise<void> => {
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
  };

  const applyInputs = async (inputs: ConfigTabInputs): Promise<void> => {
    fixture.componentRef.setInput('layers', inputs.layers);
    if (inputs.providers !== undefined) {
      fixture.componentRef.setInput('providers', inputs.providers);
    }
    if (inputs.defaultProvider !== undefined) {
      fixture.componentRef.setInput('defaultProvider', inputs.defaultProvider);
    }
    if (inputs.sshGroups !== undefined) {
      fixture.componentRef.setInput('sshGroups', inputs.sshGroups);
    }
    if (inputs.sshHosts !== undefined) {
      fixture.componentRef.setInput('sshHosts', inputs.sshHosts);
    }
    if (inputs.savingLayers !== undefined) {
      fixture.componentRef.setInput('savingLayers', inputs.savingLayers);
    }
    await stabilize();
  };

  const setInputValue = (
    el: HTMLInputElement | HTMLTextAreaElement,
    value: string,
  ): void => {
    el.value = value;
    el.dispatchEvent(new Event('input', { bubbles: true }));
  };

  const setSelectValue = (el: HTMLSelectElement, value: string): void => {
    el.value = value;
    el.dispatchEvent(new Event('change', { bubbles: true }));
  };

  const submitForm = (): void => {
    getForm().dispatchEvent(
      new Event('submit', { bubbles: true, cancelable: true }),
    );
  };

  beforeEach(async () => {
    mockToast = {
      show: vi.fn<ZToast['show']>(() => 1),
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 1),
      warning: vi.fn<ZToast['warning']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [PipelineConfigTabComponent],
      providers: [
        provideRouter([]),
        { provide: ZToast, useValue: mockToast },
      ],
    }).compileComponents();

    fixture = TestBed.createComponent(PipelineConfigTabComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    fixture.destroy();
    vi.restoreAllMocks();
  });

  describe('empty and populated layer table rendering', () => {
    it('renders empty state, default form title, empty hints, and SSH route link', async () => {
      await applyInputs({ layers: [] });

      const rows = getTableRows();
      expect(rows).toHaveLength(1);
      expect(rows[0].textContent).toContain('Noch keine Ebenen angelegt.');

      expect(getPanelTitles()).toEqual([
        'Konfigurierte Agent-Ebenen (~/.zenit-ops/config.json)',
        'Neue Ebene / weiteren Worker hinzufügen',
      ]);
      expect(getSubmitButton().textContent?.trim()).toBe(
        'Ebene zur Liste hinzufügen',
      );
      expect(root().textContent).toContain('Noch keine SSH-Gruppen angelegt');
      expect(root().textContent).toContain(
        'Standard: Prod nutzt automatisch',
      );
      expect(getEl('z-checkbox input[aria-label^="Abhängigkeit "]')).toBeNull();
      expect(getEl('a[routerLink="/ssh"]')?.getAttribute('href')).toBe('/ssh');
    });

    it('renders populated layers with role, model, hook, routing, SSH, and deploy badges', async () => {
      const sshGroups: SSHGroup[] = [
        makeSSHGroup({ id: 'grp-rw', name: 'Prod Ops', accessMode: 'read-write' }),
        makeSSHGroup({ id: 'grp-ro', name: 'Dev RO', accessMode: 'read-only' }),
      ];
      const layers: LayerConfig[] = [
        makeLayer({
          id: 'steuerer',
          name: 'Hub',
          role: 'orchestrator',
          path: '',
          provider: '',
          model: 'gemini-4-neon',
          effort: 'high',
          retryModel: 'gemini-4-neon-xhigh',
          triggers: ['backend', 'frontend'],
          canRequest: [],
          maxHops: 6,
        }),
        makeLayer({
          id: 'frontend',
          name: 'Frontend',
          role: 'frontend',
          path: '/repo/frontend',
          provider: 'antigravity',
          model: 'gemini-4-hydrogen',
          postHook: 'npm run build',
          triggers: [],
          canRequest: ['ui-lib'],
          useWorktree: true,
          requireApproval: true,
          triggerOnlyOnContractChange: true,
          autoMergeWhenGreen: true,
          sshGroups: ['grp-rw', 'unknown-grp'],
          deployMode: 'ssh',
          deployTarget: 'dev-01',
          autoDeploy: true,
          maxHops: 4,
        }),
        makeLayer({
          id: 'api',
          name: 'API',
          role: 'backend',
          path: '/repo/api',
          provider: 'codex',
          model: 'custom-model',
          deployMode: 'gitlab-ci',
          autoDeploy: true,
          maxHops: 2,
        }),
        makeLayer({
          id: 'hooks',
          name: 'Hooks',
          path: '/repo/hooks',
          deployMode: 'webhook',
          deployTarget: 'https://hooks.example.test/deploy',
          maxHops: 3,
        }),
      ];

      await applyInputs({ layers, sshGroups });

      const rows = getTableRows();
      expect(rows).toHaveLength(4);

      // Row 0: orchestrator hub
      const hubCells = rows[0].querySelectorAll('td');
      expect(hubCells[0].querySelector('.title-sm')?.textContent?.trim()).toBe('Hub');
      const hubRoleBadge = requireElement(
        hubCells[0].querySelector('z-badge'),
        'hub role badge',
      );
      expect(hubRoleBadge.textContent?.trim()).toBe('Hub / Steuerer');
      expect(hubRoleBadge.classList.contains('z-badge--warning')).toBe(true);
      expect(hubCells[0].querySelector('.pipe-path-cell')?.textContent?.trim()).toBe(
        'steuerer · .',
      );
      expect(hubCells[1].querySelector('span.z-mono')?.textContent?.trim()).toBe(
        'Standard',
      );
      const hubModelBadge = requireElement(
        hubCells[1].querySelector('z-badge'),
        'hub model badge',
      );
      expect(hubModelBadge.textContent?.trim()).toBe('gemini-4-neon · high');
      expect(hubModelBadge.classList.contains('z-badge--info')).toBe(true);
      expect(hubCells[1].textContent).toContain('Retry → gemini-4-neon-xhigh');
      expect(hubCells[2].textContent).toContain('→ backend, frontend');
      expect(hubCells[2].textContent).toContain('↔ —');
      const hubProtectionTexts = Array.from(
        hubCells[3].querySelectorAll('z-badge'),
      ).map((b) => (b.textContent ?? '').trim());
      expect(hubProtectionTexts).toEqual(['Read-Only', 'Hops 6']);

      // Row 1: frontend with SSH + flags
      const feCells = rows[1].querySelectorAll('td');
      const feRoleBadge = requireElement(
        feCells[0].querySelector('z-badge'),
        'frontend role badge',
      );
      expect(feRoleBadge.textContent?.trim()).toBe('frontend');
      expect(feRoleBadge.classList.contains('z-badge--info')).toBe(true);
      const feModelBadge = requireElement(
        feCells[1].querySelector('z-badge'),
        'frontend model badge',
      );
      expect(feModelBadge.textContent?.trim()).toBe('gemini-4-hydrogen');
      expect(feModelBadge.classList.contains('z-badge--success')).toBe(true);
      const hookCell = requireElement(
        feCells[1].querySelector('.pipe-hook-cell'),
        'frontend postHook cell',
      );
      expect(hookCell.textContent?.trim()).toBe('Hook: npm run build');
      expect(hookCell.getAttribute('title')).toBe('npm run build');
      expect(feCells[2].textContent).toContain('→ —');
      expect(feCells[2].textContent).toContain('↔ ui-lib');
      const feProtectionTexts = Array.from(
        feCells[3].querySelectorAll('z-badge'),
      ).map((b) => (b.textContent ?? '').trim());
      expect(feProtectionTexts).toEqual([
        'Worktree',
        'Approval',
        'API-Trigger',
        'SSH: Prod Ops, unknown-grp',
        'Auto-Merge (CI)',
        'Deploy: SSH → dev-01 (Auto)',
        'Hops 4',
      ]);

      // Row 2: api with gitlab-ci deploy + neutral custom model badge
      const apiCells = rows[2].querySelectorAll('td');
      const apiModelBadge = requireElement(
        apiCells[1].querySelector('z-badge'),
        'api model badge',
      );
      expect(apiModelBadge.textContent?.trim()).toBe('custom-model');
      expect(apiModelBadge.classList.contains('z-badge--info')).toBe(false);
      expect(apiModelBadge.classList.contains('z-badge--success')).toBe(false);
      const apiBadges = Array.from(apiCells[3].querySelectorAll('z-badge')).map(
        (b) => (b.textContent ?? '').trim(),
      );
      expect(apiBadges).toContain('Deploy: GitLab CI (Auto)');
      expect(apiBadges).toContain('Hops 2');

      // Row 3: webhook does not render a table deploy badge
      const hooksBadges = Array.from(
        rows[3].querySelectorAll('td')[3].querySelectorAll('z-badge'),
      ).map((b) => (b.textContent ?? '').trim());
      expect(hooksBadges).toEqual(['Hops 3']);

      // SSH group access mode badges in the form
      const sshLabels = getAllEl<HTMLLabelElement>('label.z-cluster.body-sm').filter(
        (lbl) => lbl.textContent?.includes('Prod Ops') || lbl.textContent?.includes('Dev RO'),
      );
      expect(sshLabels).toHaveLength(2);
      expect(
        sshLabels[0].querySelector('z-badge')?.classList.contains('z-badge--warning'),
      ).toBe(true);
      expect(
        sshLabels[1].querySelector('z-badge')?.classList.contains('z-badge--success'),
      ).toBe(true);

      expect(component.sshGroupLabel(['grp-rw', 'unknown-grp'])).toBe(
        'Prod Ops, unknown-grp',
      );
    });

    it('filters orchestrators (case-insensitive) and the edited layer from availableDependsOnLayers', async () => {
      const layers: LayerConfig[] = [
        makeLayer({ id: 'hub', name: 'Hub', role: 'Orchestrator' }),
        makeLayer({ id: 'backend', name: 'Backend', role: 'backend' }),
        makeLayer({ id: 'frontend', name: 'Frontend', role: 'frontend' }),
      ];
      await applyInputs({ layers });

      expect(component.availableDependsOnLayers().map((l) => l.id)).toEqual([
        'backend',
        'frontend',
      ]);

      component.formId.set(' backend ');
      await stabilize();

      expect(component.availableDependsOnLayers().map((l) => l.id)).toEqual([
        'frontend',
      ]);
      expect(
        getEl('z-checkbox input[aria-label="Abhängigkeit hub"]'),
      ).toBeNull();
      expect(
        getEl('z-checkbox input[aria-label="Abhängigkeit backend"]'),
      ).toBeNull();
      expect(
        getEl('z-checkbox input[aria-label="Abhängigkeit frontend"]'),
      ).not.toBeNull();
    });
  });

  describe('panel actions, topology presets, and loading state', () => {
    it('emits autoDetectPaths, addQuickWorker, and saveLayers from panel action buttons', async () => {
      await applyInputs({ layers: [] });

      const autoDetectSpy = vi.fn<() => void>();
      const addWorkerSpy = vi.fn<() => void>();
      const saveSpy = vi.fn<() => void>();
      const subs = [
        component.autoDetectPaths.subscribe(autoDetectSpy),
        component.addQuickWorker.subscribe(addWorkerSpy),
        component.saveLayers.subscribe(saveSpy),
      ];

      const actions = requireElement(
        getEl('[zPanelActions]'),
        'panel actions bar',
      );
      findButtonContaining(actions, 'Pfade automatisch erkennen').click();
      findButtonContaining(actions, 'Worker').click();
      findButtonContaining(actions, 'Änderungen speichern').click();

      expect(autoDetectSpy).toHaveBeenCalledTimes(1);
      expect(addWorkerSpy).toHaveBeenCalledTimes(1);
      expect(saveSpy).toHaveBeenCalledTimes(1);

      subs.forEach((s) => s.unsubscribe());
    });

    it('renders all topology preset buttons and emits applyPreset for each kind', async () => {
      await applyInputs({ layers: [] });

      const emitted: PipelinePresetKind[] = [];
      const sub = component.applyPreset.subscribe((kind) => emitted.push(kind));

      const presetBar = requireElement(
        getEl('[aria-label="Topologie-Presets"]'),
        'topology preset bar',
      );
      const buttons = Array.from(
        presetBar.querySelectorAll<HTMLButtonElement>('button'),
      );
      const expectedDefs = Object.values(PIPELINE_PRESET_DEFINITIONS);
      expect(buttons).toHaveLength(expectedDefs.length);

      for (const [idx, def] of expectedDefs.entries()) {
        expect(buttons[idx].textContent?.trim()).toBe(def.label);
        buttons[idx].click();
      }

      expect(emitted).toEqual(expectedDefs.map((d) => d.kind));
      sub.unsubscribe();
    });

    it('marks the save button busy and swallows clicks while savingLayers is true', async () => {
      await applyInputs({ layers: [], savingLayers: false });

      const saveSpy = vi.fn<() => void>();
      const sub = component.saveLayers.subscribe(saveSpy);

      const saveBtn = findButtonContaining(
        requireElement(getEl('[zPanelActions]'), 'panel actions bar'),
        'Änderungen speichern',
      );
      expect(saveBtn.getAttribute('aria-busy')).toBeNull();
      expect(saveBtn.getAttribute('aria-disabled')).toBeNull();
      expect(saveBtn.querySelector('z-spinner')).toBeNull();

      await applyInputs({ layers: [], savingLayers: true });
      expect(saveBtn.getAttribute('aria-busy')).toBe('true');
      expect(saveBtn.getAttribute('aria-disabled')).toBe('true');
      expect(saveBtn.querySelector('z-spinner')).not.toBeNull();

      saveBtn.click();
      expect(saveSpy).not.toHaveBeenCalled();

      await applyInputs({ layers: [], savingLayers: false });
      expect(saveBtn.getAttribute('aria-busy')).toBeNull();
      expect(saveBtn.getAttribute('aria-disabled')).toBeNull();
      expect(saveBtn.querySelector('z-spinner')).toBeNull();

      saveBtn.click();
      expect(saveSpy).toHaveBeenCalledTimes(1);
      sub.unsubscribe();
    });
  });

  describe('adding, editing, removing, and resetting layers', () => {
    it('shows a validation error toast and skips upsertLayer when Layer-ID is blank or whitespace', async () => {
      await applyInputs({ layers: [] });

      const emitted: LayerConfig[] = [];
      const sub = component.upsertLayer.subscribe((cfg) => emitted.push(cfg));

      setInputValue(getInput('lc-id'), '   ');
      setInputValue(getInput('lc-name'), 'Unsigned Layer');
      await stabilize();

      submitForm();
      await stabilize();

      expect(mockToast.error).toHaveBeenCalledTimes(1);
      expect(mockToast.error).toHaveBeenCalledWith(
        'Bitte eine eindeutige Layer-ID angeben.',
      );
      expect(emitted).toEqual([]);
      expect(component.formName).toBe('Unsigned Layer');
      sub.unsubscribe();
    });

    it('adds a new layer from NgModel DOM inputs, trims/defaults values, and resets the form before emitting', async () => {
      const layers: LayerConfig[] = [
        makeLayer({ id: 'backend', name: 'Backend', role: 'backend' }),
        makeLayer({ id: 'ui-lib', name: 'UI Lib', role: 'ui-lib' }),
      ];
      await applyInputs({ layers });

      let formIdDuringEmit = 'unset';
      const emitted: LayerConfig[] = [];
      const sub = component.upsertLayer.subscribe((cfg) => {
        formIdDuringEmit = component.formId();
        emitted.push(cfg);
      });

      setInputValue(getInput('lc-id'), '  worker-1  ');
      setInputValue(getInput('lc-name'), '   ');
      setSelectValue(getSelect('lc-role'), 'worker');
      setInputValue(getInput('lc-path'), '   ');
      setSelectValue(getSelect('lc-provider'), 'antigravity');
      setInputValue(getInput('lc-model-custom'), ' gemini-4-hydrogen ');
      setSelectValue(getSelect('lc-effort'), 'high');
      setInputValue(getInput('lc-retry-model-custom'), ' gemini-4-neon ');
      setInputValue(getInput('lc-contract'), ' API.md ');
      setInputValue(getInput('lc-hook'), ' go test ./... ');
      setSelectValue(getSelect('lc-access'), 'worktree-write');
      setInputValue(getInput('lc-branch'), ' feat/w- ');
      setInputValue(getInput('lc-hops'), '0');
      setInputValue(getInput('lc-triggers'), ' frontend , , daemon ');
      setInputValue(getInput('lc-req'), ' backend, ui-lib ');
      setInputValue(getInput('lc-watch'), ' api/,  , proto/ ');
      setInputValue(getTextarea('lc-role-prompt'), '  Worker prompt  ');
      getCheckbox('Abhängigkeit backend').click();
      await stabilize();

      submitForm();
      await stabilize();

      expect(mockToast.error).not.toHaveBeenCalled();
      expect(formIdDuringEmit).toBe('');
      expect(emitted).toHaveLength(1);
      expect(emitted[0]).toEqual({
        id: 'worker-1',
        name: 'worker-1',
        role: 'worker',
        rolePrompt: 'Worker prompt',
        agentProfile: undefined,
        access: 'worktree-write',
        path: '.',
        provider: 'antigravity',
        model: 'gemini-4-hydrogen',
        effort: 'high',
        retryModel: 'gemini-4-neon',
        postHook: 'go test ./...',
        contractFile: 'API.md',
        watchPatterns: ['api/', 'proto/'],
        triggerOnlyOnContractChange: false,
        useWorktree: true,
        sshGroups: [],
        triggers: ['frontend', 'daemon'],
        dependsOn: ['backend'],
        canRequest: ['backend', 'ui-lib'],
        requireApproval: false,
        autoBranchPrefix: 'feat/w-',
        targetBranch: undefined,
        autoMergeWhenGreen: true,
        deployMode: undefined,
        deployEnvironment: undefined,
        deployTarget: undefined,
        deployPreCommand: undefined,
        deployCommand: undefined,
        deployHealthCheckUrl: undefined,
        deployRollbackCommand: undefined,
        deployAfterMerge: false,
        autoDeploy: false,
        autoCleanupAfterDeploy: false,
        deployProfiles: undefined,
        maxHops: 2,
      });

      expect(component.formPath).toBe('.');
      expect(component.formContractFile).toBe('CONTRACTS.md');
      expect(component.formAutoBranchPrefix).toBe('feat/agent-');
      expect(component.formDependsOn).toEqual([]);
      sub.unsubscribe();
    });

    it('forces read-only access and disables worktree for orchestrator and read-only layers', async () => {
      await applyInputs({ layers: [] });

      const emitted: LayerConfig[] = [];
      const sub = component.upsertLayer.subscribe((cfg) => emitted.push(cfg));

      setInputValue(getInput('lc-id'), 'steuerer');
      setSelectValue(getSelect('lc-role'), 'orchestrator');
      setSelectValue(getSelect('lc-access'), '');
      await stabilize();

      submitForm();
      await stabilize();

      expect(emitted[0].access).toBe('read-only');
      expect(emitted[0].useWorktree).toBe(false);

      setInputValue(getInput('lc-id'), 'reviewer');
      setSelectValue(getSelect('lc-role'), 'backend');
      setSelectValue(getSelect('lc-access'), 'read-only');
      await stabilize();

      submitForm();
      await stabilize();

      expect(emitted[1].access).toBe('read-only');
      expect(emitted[1].useWorktree).toBe(false);
      sub.unsubscribe();
    });

    it('populates the form when clicking Bearbeiten, clones mutable fields, preserves agentProfile, and resets', async () => {
      const originalProfiles: DeployProfile[] = [
        {
          environment: 'prod',
          mode: 'gitlab-ci',
          targetBranch: 'main',
          autoMerge: true,
        },
      ];
      const existing = makeLayer({
        id: 'daemon',
        name: 'Daemon',
        role: 'daemon',
        rolePrompt: 'Maintain RPC',
        agentProfile: ' backend-engineer ',
        access: 'worktree-write',
        path: '/repo/daemon',
        provider: 'antigravity',
        model: 'gemini-4-hydrogen',
        effort: 'medium',
        retryModel: 'gemini-4-neon',
        postHook: 'go test ./...',
        contractFile: undefined,
        watchPatterns: ['proto/', 'rpc/'],
        triggerOnlyOnContractChange: true,
        useWorktree: false,
        sshGroups: ['grp-1'],
        triggers: ['frontend'],
        dependsOn: ['backend'],
        canRequest: ['backend'],
        requireApproval: true,
        autoBranchPrefix: undefined,
        targetBranch: 'develop',
        autoMergeWhenGreen: false,
        deployMode: 'ssh',
        deployEnvironment: 'staging',
        deployTarget: 'daemon-staging',
        deployPreCommand: 'go build',
        deployCommand: 'systemctl restart daemon',
        deployHealthCheckUrl: 'ssh:systemctl is-active daemon',
        deployRollbackCommand: 'systemctl restart daemon',
        deployAfterMerge: true,
        autoDeploy: true,
        autoCleanupAfterDeploy: true,
        deployProfiles: originalProfiles,
        maxHops: 0,
      });

      await applyInputs({
        layers: [makeLayer({ id: 'backend', name: 'Backend' }), existing],
        sshGroups: [makeSSHGroup({ id: 'grp-1', name: 'Staging' })],
      });

      const editBtn = findButtonContaining(getTableRows()[1], 'Bearbeiten');
      editBtn.click();
      await stabilize();

      expect(component.editingExisting()).toBe(true);
      expect(getPanelTitles()[1]).toBe('Ebene bearbeiten: daemon');
      expect(getSubmitButton().textContent?.trim()).toBe('Ebene aktualisieren');
      expect(component.formId()).toBe('daemon');
      expect(component.formName).toBe('Daemon');
      expect(component.formAgentProfile).toBe(' backend-engineer ');
      expect(component.formContractFile).toBe('');
      expect(component.formAutoBranchPrefix).toBe('');
      expect(component.formUseWorktree).toBe(false);
      expect(component.formAutoMergeWhenGreen).toBe(false);
      expect(component.formMaxHops).toBe(2);
      expect(component.formWatchPatterns).toBe('proto/, rpc/');
      expect(component.formTriggers).toBe('frontend');
      expect(component.formCanRequest).toBe('backend');
      expect(getCheckbox('Abhängigkeit backend').checked).toBe(true);
      expect(getCheckbox('SSH-Gruppe Staging freigeben').checked).toBe(true);

      // Mutating cloned form arrays/profiles must not mutate the source layer
      component.updateDeployProfile(0, { environment: 'canary' });
      component.toggleFormDependsOn('backend', false);
      component.toggleFormSSHGroup('grp-1', false);
      expect(originalProfiles[0].environment).toBe('prod');
      expect(existing.dependsOn).toEqual(['backend']);
      expect(existing.sshGroups).toEqual(['grp-1']);

      // Verify trimmed agentProfile is emitted when saving the edited layer
      const emitted: LayerConfig[] = [];
      const sub = component.upsertLayer.subscribe((cfg) => emitted.push(cfg));
      submitForm();
      await stabilize();

      expect(emitted[0].agentProfile).toBe('backend-engineer');
      expect(emitted[0].dependsOn).toBeUndefined();
      expect(emitted[0].sshGroups).toEqual([]);
      expect(emitted[0].deployProfiles?.[0].environment).toBe('canary');
      expect(component.editingExisting()).toBe(false);
      expect(getPanelTitles()[1]).toBe('Neue Ebene / weiteren Worker hinzufügen');

      // Edit again and reset via button
      editBtn.click();
      await stabilize();
      findButtonContaining(getForm(), 'Formular zurücksetzen').click();
      await stabilize();

      expect(component.editingExisting()).toBe(false);
      expect(component.formId()).toBe('');
      expect(component.formContractFile).toBe('CONTRACTS.md');
      expect(component.formAutoBranchPrefix).toBe('feat/agent-');
      expect(component.formUseWorktree).toBe(true);
      expect(component.formAutoMergeWhenGreen).toBe(true);
      expect(component.formDeployProfiles()).toEqual([]);
      sub.unsubscribe();
    });

    it('emits removeLayer with the row index when clicking Löschen', async () => {
      await applyInputs({
        layers: [
          makeLayer({ id: 'backend', name: 'Backend' }),
          makeLayer({ id: 'frontend', name: 'Frontend' }),
        ],
      });

      const removedIndices: number[] = [];
      const sub = component.removeLayer.subscribe((idx) =>
        removedIndices.push(idx),
      );

      findButtonContaining(getTableRows()[0], 'Löschen').click();
      findButtonContaining(getTableRows()[1], 'Löschen').click();

      expect(removedIndices).toEqual([0, 1]);
      sub.unsubscribe();
    });

    it('handles onLayerRemoved by resetting matching form or pruning references from unrelated form', async () => {
      await applyInputs({ layers: [] });

      component.formId.set('frontend');
      component.formName = 'Frontend';
      component.formDependsOn = ['backend', 'ui-lib'];
      component.formTriggers = 'backend, daemon';
      component.formCanRequest = 'ui-lib, backend';

      component.onLayerRemoved('backend');
      expect(component.formId()).toBe('frontend');
      expect(component.formName).toBe('Frontend');
      expect(component.formDependsOn).toEqual(['ui-lib']);
      expect(component.formTriggers).toBe('daemon');
      expect(component.formCanRequest).toBe('ui-lib');

      component.onLayerRemoved('frontend');
      expect(component.formId()).toBe('');
      expect(component.formName).toBe('');
      expect(component.formDependsOn).toEqual([]);
      expect(component.formTriggers).toBe('');
      expect(component.formCanRequest).toBe('');
    });

    it('keeps toggleFormDependsOn idempotent', async () => {
      await applyInputs({ layers: [] });

      component.toggleFormDependsOn('backend', true);
      component.toggleFormDependsOn('backend', true);
      expect(component.formDependsOn).toEqual(['backend']);

      component.toggleFormDependsOn('backend', false);
      expect(component.formDependsOn).toEqual([]);
    });
  });

  describe('provider, model, and SSH group editing', () => {
    it('resolves provider models, defaultProvider fallback, and antigravity fallback models', async () => {
      const providers: ProviderStatus[] = [
        makeProvider({
          id: 'claude-code',
          name: 'Claude Code',
          binary: 'claude',
          models: [{ id: 'claude-sonnet-4', label: 'Claude Sonnet 4' }],
        }),
        makeProvider({
          id: 'antigravity',
          name: 'Antigravity',
          binary: 'agy',
          models: [],
        }),
      ];

      await applyInputs({
        layers: [],
        providers,
        defaultProvider: 'claude-code',
      });

      expect(component.modelsForProvider('').map((m) => m.id)).toEqual([
        'claude-sonnet-4',
      ]);
      expect(component.modelsForProvider('antigravity').map((m) => m.id)).toEqual([
        'gemini-4-neon',
        'gemini-4-neon-xhigh',
        'gemini-4-hydrogen',
      ]);
      expect(component.modelsForProvider('unknown')).toEqual([]);

      expect(component.hasPresetModel('claude-code', '   ')).toBe(true);
      expect(component.hasPresetModel('claude-code', 'claude-sonnet-4')).toBe(true);
      expect(component.hasPresetModel('claude-code', 'my-custom-slug')).toBe(false);
    });

    it('updates datalist options on provider change and renders Custom options for non-preset model slugs', async () => {
      const providers: ProviderStatus[] = [
        makeProvider({
          id: 'claude-code',
          name: 'Claude Code',
          binary: 'claude',
          models: [{ id: 'claude-sonnet-4', label: 'Claude Sonnet 4' }],
        }),
      ];
      await applyInputs({ layers: [], providers, defaultProvider: 'antigravity' });

      setSelectValue(getSelect('lc-provider'), 'claude-code');
      await stabilize();

      const datalistValues = getAllEl<HTMLOptionElement>(
        '#lc-model-datalist option',
      ).map((opt) => opt.value);
      expect(datalistValues).toEqual(['claude-sonnet-4']);

      setInputValue(getInput('lc-model-custom'), 'custom-alpha');
      setInputValue(getInput('lc-retry-model-custom'), 'custom-beta');
      await stabilize();

      const modelSelectOptions = Array.from(getSelect('lc-model').options).map(
        (opt) => opt.textContent?.trim(),
      );
      const retrySelectOptions = Array.from(
        getSelect('lc-retry-model').options,
      ).map((opt) => opt.textContent?.trim());

      expect(modelSelectOptions).toContain('Custom: custom-alpha');
      expect(retrySelectOptions).toContain('Custom: custom-beta');
    });

    it('toggles SSH groups via checkboxes with idempotent state updates', async () => {
      const sshGroups: SSHGroup[] = [
        makeSSHGroup({ id: 'grp-dev', name: 'Dev', accessMode: 'read-only' }),
        makeSSHGroup({ id: 'grp-prod', name: 'Prod', accessMode: 'read-write' }),
      ];
      await applyInputs({ layers: [], sshGroups });

      const emitted: LayerConfig[] = [];
      const sub = component.upsertLayer.subscribe((cfg) => emitted.push(cfg));

      getCheckbox('SSH-Gruppe Dev freigeben').click();
      getCheckbox('SSH-Gruppe Prod freigeben').click();
      await stabilize();

      component.toggleFormSSHGroup('grp-dev', true);
      expect(component.formSSHGroups()).toEqual(['grp-dev', 'grp-prod']);

      getCheckbox('SSH-Gruppe Dev freigeben').click();
      await stabilize();
      expect(component.formSSHGroups()).toEqual(['grp-prod']);

      setInputValue(getInput('lc-id'), 'worker-ssh');
      await stabilize();
      submitForm();
      await stabilize();

      expect(emitted[0].sshGroups).toEqual(['grp-prod']);
      expect(component.formSSHGroups()).toEqual([]);
      sub.unsubscribe();
    });
  });

  describe('deploy mode, quick presets, variable chips, and deploy profiles', () => {
    it('shows conditional deploy inputs and toggles per deployMode', async () => {
      await applyInputs({
        layers: [],
        sshHosts: [makeSSHHost({ id: 'h-dev', name: 'zenitd-dev', host: 'dev.internal' })],
        sshGroups: [makeSSHGroup({ id: 'g-dev', name: 'dev-group' })],
      });

      expect(getEl('#lc-deploy-env')).toBeNull();
      expect(getEl('#lc-deploy-target')).toBeNull();
      expect(getEl('#lc-deploy-webhook')).toBeNull();

      setSelectValue(getSelect('lc-deploy-mode'), 'gitlab-ci');
      await stabilize();
      expect(getEl('#lc-deploy-env')).not.toBeNull();
      expect(getEl('#lc-deploy-target')).toBeNull();
      expect(getEl('#lc-deploy-webhook')).toBeNull();
      expect(
        getEl('z-toggle input[aria-label="Nach grünem Pipeline-Abschluss automatisch deployen"]'),
      ).not.toBeNull();
      expect(
        getEl('z-toggle input[aria-label="Vor SSH-Deploy auf MR-Merge warten"]'),
      ).toBeNull();

      setSelectValue(getSelect('lc-deploy-mode'), 'ssh');
      await stabilize();
      expect(getEl('#lc-deploy-env')).not.toBeNull();
      expect(getEl('#lc-deploy-target')).not.toBeNull();
      expect(getEl('#lc-deploy-pre')).not.toBeNull();
      expect(getEl('#lc-deploy-cmd')).not.toBeNull();
      expect(getEl('#lc-deploy-hc')).not.toBeNull();
      expect(getEl('#lc-deploy-rollback')).not.toBeNull();
      expect(
        getEl('z-toggle input[aria-label="Vor SSH-Deploy auf MR-Merge warten"]'),
      ).not.toBeNull();
      const targetOptions = getAllEl<HTMLOptionElement>('#lc-ssh-targets option').map(
        (opt) => opt.value,
      );
      expect(targetOptions).toEqual(['zenitd-dev', 'dev-group']);

      setSelectValue(getSelect('lc-deploy-mode'), 'webhook');
      await stabilize();
      expect(getEl('#lc-deploy-env')).toBeNull();
      expect(getEl('#lc-deploy-target')).toBeNull();
      expect(getEl('#lc-deploy-webhook')).not.toBeNull();
      expect(
        getEl('z-toggle input[aria-label="Nach grünem Pipeline-Abschluss automatisch deployen"]'),
      ).toBeNull();

      setSelectValue(getSelect('lc-deploy-mode'), 'release-tag');
      await stabilize();
      expect(getEl('#lc-deploy-env')).toBeNull();
      expect(getEl('#lc-deploy-webhook')).toBeNull();
    });

    it('applies gitlab-ci, ssh-dev, and manual deploy quick presets without overwriting existing custom fields', async () => {
      await applyInputs({
        layers: [],
        sshHosts: [
          makeSSHHost({ id: 'h-prod', name: 'prod-01', host: 'prod.internal' }),
          makeSSHHost({ id: 'h-dev', name: 'zenitd-Dev', host: 'dev.internal' }),
        ],
      });

      findButtonContaining(root(), 'GitLab CI (Auto-Merge → develop)').click();
      await stabilize();
      expect(component.formDeployMode).toBe('gitlab-ci');
      expect(component.formTargetBranch).toBe('develop');
      expect(component.formDeployEnvironment).toBe('dev');
      expect(component.formAutoMergeWhenGreen).toBe(true);
      expect(component.formAutoDeploy).toBe(true);
      expect(component.formDeployAfterMerge).toBe(false);

      // Keep existing targetBranch when switching to ssh-dev
      findButtonContaining(root(), 'SSH Dev-Server (zenitd)').click();
      await stabilize();
      expect(component.formDeployMode).toBe('ssh');
      expect(component.formTargetBranch).toBe('develop');
      expect(component.formDeployTarget).toBe('zenitd-Dev');
      expect(component.formDeployCommand).toContain('{{targetBranch}}');
      expect(component.formDeployHealthCheckUrl).toBe(
        'ssh:systemctl is-active zenitd',
      );
      expect(component.formDeployRollbackCommand).toContain('zenitd.prev');
      expect(component.formDeployAfterMerge).toBe(true);
      expect(component.formAutoDeploy).toBe(true);

      // Manual preset clears deployMode and auto flags
      findButtonContaining(root(), 'Nur PR / Manuell').click();
      await stabilize();
      expect(component.formDeployMode).toBe('');
      expect(component.formAutoDeploy).toBe(false);
      expect(component.formDeployAfterMerge).toBe(false);
      expect(component.formAutoMergeWhenGreen).toBe(true);

      // Fallback target 'dev' and branch 'main' when empty and no dev host exists
      await applyInputs({
        layers: [],
        sshHosts: [makeSSHHost({ id: 'h-prod', name: 'prod-01' })],
      });
      component.formTargetBranch = '';
      component.formDeployTarget = '';
      component.formDeployCommand = 'custom deploy';
      component.formDeployHealthCheckUrl = 'https://health.example.test';
      component.formDeployRollbackCommand = 'custom rollback';
      component.applyDeployPreset('ssh-dev');

      expect(component.formTargetBranch).toBe('main');
      expect(component.formDeployTarget).toBe('dev');
      expect(component.formDeployCommand).toBe('custom deploy');
      expect(component.formDeployHealthCheckUrl).toBe(
        'https://health.example.test',
      );
      expect(component.formDeployRollbackCommand).toBe('custom rollback');
    });

    it('appends deploy variable chips to empty and non-empty SSH deploy commands', async () => {
      await applyInputs({ layers: [] });
      setSelectValue(getSelect('lc-deploy-mode'), 'ssh');
      await stabilize();

      const chips = requireElement(
        getEl('.pipe-var-chips'),
        'deploy variable chips',
      );
      findButtonContaining(chips, '{{branch}}').click();
      findButtonContaining(chips, '{{targetBranch}}').click();
      findButtonContaining(chips, '{{commit}}').click();
      findButtonContaining(chips, '{{env}}').click();
      await stabilize();

      expect(component.formDeployCommand).toBe(
        '{{branch}} {{targetBranch}} {{commit}} {{env}}',
      );
    });

    it('strips unrelated deploy fields on emit depending on selected deployMode', async () => {
      await applyInputs({ layers: [] });
      const emitted: LayerConfig[] = [];
      const sub = component.upsertLayer.subscribe((cfg) => emitted.push(cfg));

      const seedAllDeployFields = (mode: LayerConfig['deployMode']): void => {
        component.formId.set(`layer-${mode || 'none'}`);
        component.formDeployMode = mode ?? '';
        component.formDeployEnvironment = '  staging  ';
        component.formDeployTarget = '  target-host  ';
        component.formDeployPreCommand = '  go build  ';
        component.formDeployCommand = '  deploy.sh  ';
        component.formDeployHealthCheckUrl = '  https://ok.test  ';
        component.formDeployRollbackCommand = '  rollback.sh  ';
        component.formDeployAfterMerge = true;
        component.formAutoDeploy = true;
        component.formAutoCleanupAfterDeploy = true;
      };

      seedAllDeployFields('ssh');
      component.upsertLayerFromForm();
      expect(emitted[0]).toMatchObject({
        deployMode: 'ssh',
        deployEnvironment: 'staging',
        deployTarget: 'target-host',
        deployPreCommand: 'go build',
        deployCommand: 'deploy.sh',
        deployHealthCheckUrl: 'https://ok.test',
        deployRollbackCommand: 'rollback.sh',
        deployAfterMerge: true,
        autoDeploy: true,
        autoCleanupAfterDeploy: true,
      });

      seedAllDeployFields('gitlab-ci');
      component.formDeployEnvironment = '   ';
      component.upsertLayerFromForm();
      expect(emitted[1]).toMatchObject({
        deployMode: 'gitlab-ci',
        deployEnvironment: 'dev',
        deployTarget: undefined,
        deployPreCommand: undefined,
        deployCommand: undefined,
        deployHealthCheckUrl: undefined,
        deployRollbackCommand: undefined,
        deployAfterMerge: false,
        autoDeploy: true,
        autoCleanupAfterDeploy: true,
      });

      seedAllDeployFields('webhook');
      component.upsertLayerFromForm();
      expect(emitted[2]).toMatchObject({
        deployMode: 'webhook',
        deployEnvironment: undefined,
        deployTarget: 'target-host',
        deployPreCommand: undefined,
        deployCommand: undefined,
        deployHealthCheckUrl: undefined,
        deployRollbackCommand: undefined,
        deployAfterMerge: false,
        autoDeploy: false,
        autoCleanupAfterDeploy: false,
      });

      seedAllDeployFields('release-tag');
      component.upsertLayerFromForm();
      expect(emitted[3]).toMatchObject({
        deployMode: 'release-tag',
        deployEnvironment: undefined,
        deployTarget: undefined,
        deployAfterMerge: false,
        autoDeploy: false,
        autoCleanupAfterDeploy: false,
      });
      sub.unsubscribe();
    });

    it('adds, edits, switches modes, removes, and normalizes deploy profile presets', async () => {
      await applyInputs({ layers: [] });

      const emitted: LayerConfig[] = [];
      const sub = component.upsertLayer.subscribe((cfg) => emitted.push(cfg));

      findButtonContaining(root(), '+ Prod: GitLab CI').click();
      findButtonContaining(root(), '+ Prod: Release-Tag').click();
      findButtonContaining(root(), '+ Webhook (n8n)').click();
      await stabilize();

      const cards = getAllEl<HTMLElement>('.pipe-deploy-card');
      expect(cards).toHaveLength(3);
      expect(
        Array.from(cards[0].querySelectorAll('z-badge')).map((b) =>
          (b.textContent ?? '').trim(),
        ),
      ).toEqual(['prod', 'gitlab-ci']);
      expect(
        Array.from(cards[1].querySelectorAll('z-badge')).map((b) =>
          (b.textContent ?? '').trim(),
        ),
      ).toEqual(['prod', 'release-tag']);
      expect(
        Array.from(cards[2].querySelectorAll('z-badge')).map((b) =>
          (b.textContent ?? '').trim(),
        ),
      ).toEqual(['prod', 'webhook']);

      // Edit first card into SSH profile and verify conditional SSH fields appear
      setInputValue(getInput('dp-env-0'), '  ');
      setSelectValue(getSelect('dp-mode-0'), 'ssh');
      setInputValue(getInput('dp-branch-0'), '  release/v2  ');
      await stabilize();

      setInputValue(getInput('dp-target-0'), '  prod-node-1  ');
      setInputValue(getInput('dp-cmd-0'), '  zenitd update  ');
      await stabilize();

      // Remove middle release-tag card
      findButtonContaining(cards[1], 'Entfernen').click();
      await stabilize();
      expect(getAllEl('.pipe-deploy-card')).toHaveLength(2);

      // Submit and verify normalized deployProfiles
      setInputValue(getInput('lc-id'), 'service-a');
      await stabilize();
      submitForm();
      await stabilize();

      expect(emitted[0].deployProfiles).toEqual([
        {
          environment: 'prod',
          mode: 'ssh',
          targetBranch: 'release/v2',
          target: 'prod-node-1',
          command: 'zenitd update',
          autoMerge: true,
          autoTrigger: false,
          requireApproval: true,
        },
        {
          environment: 'prod',
          mode: 'webhook',
          targetBranch: 'main',
          target: undefined,
          command: undefined,
          autoTrigger: false,
          requireApproval: false,
        },
      ]);
      sub.unsubscribe();
    });
  });

  describe('form toggles', () => {
    it('updates autoMergeWhenGreen, useWorktree, triggerOnlyOnContractChange, and requireApproval via switch controls', async () => {
      await applyInputs({ layers: [] });

      const emitted: LayerConfig[] = [];
      const sub = component.upsertLayer.subscribe((cfg) => emitted.push(cfg));

      getToggle('Auto-Merge bei grüner CI aktivieren').click();
      getToggle('Isolierten git worktree verwenden').click();
      getToggle('Downstream nur bei API-Änderung starten').click();
      getToggle('Freigabe vor Start erforderlich').click();
      setInputValue(getInput('lc-id'), 'ui-lib');
      await stabilize();

      submitForm();
      await stabilize();

      expect(emitted[0].autoMergeWhenGreen).toBe(false);
      expect(emitted[0].useWorktree).toBe(false);
      expect(emitted[0].triggerOnlyOnContractChange).toBe(true);
      expect(emitted[0].requireApproval).toBe(true);
      sub.unsubscribe();
    });
  });
});
