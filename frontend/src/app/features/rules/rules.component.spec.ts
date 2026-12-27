import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { computed, signal } from '@angular/core';
import type { Signal, WritableSignal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { of } from 'rxjs';
import type { Observable } from 'rxjs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZDialog, ZToast } from 'zenit-ui';
import type { ZConfirmConfig, ZToastOptions } from 'zenit-ui';
import type {
  PolicyConfig,
  RuleFile,
  RuleItem,
  Workspace,
  WorkspaceMemory,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { RulesComponent } from './rules.component';

interface MockWorkstationStateService {
  readonly selectedWorkspace: WritableSignal<Workspace | null>;
  readonly selectedWorkspaceIdResolved: Signal<string>;
}

interface MockToast {
  readonly success: ReturnType<typeof vi.fn<(text: string, optionen?: ZToastOptions) => number>>;
  readonly error: ReturnType<typeof vi.fn<(text: string, optionen?: ZToastOptions) => number>>;
  readonly show: ReturnType<typeof vi.fn<(text: string, optionen?: ZToastOptions) => number>>;
}

interface MockDialog {
  readonly confirm: ReturnType<typeof vi.fn<(config: ZConfirmConfig) => Observable<boolean>>>;
}

interface WorkspaceSeed {
  readonly presets?: RuleItem[];
  readonly policy?: PolicyConfig;
  readonly promptPreview?: string;
  readonly ruleFiles?: RuleFile[];
  readonly memory?: WorkspaceMemory;
}

function makeWorkspace(id: string, name: string): Workspace {
  return {
    id,
    name,
    path: `/srv/${id}`,
    group: 'default',
    defaultProvider: 'claude',
    createdAt: '2026-12-27T09:00:00.000Z',
    hasHarness: true,
    hasClaudeDir: false,
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
  };
}

function makeRule(overrides: Partial<RuleItem> = {}): RuleItem {
  return {
    id: 'rule-1',
    title: 'Keine Secrets committen',
    category: 'security',
    severity: 'must',
    enabled: true,
    instruction: 'Niemals Tokens oder Passwörter im Repo speichern.',
    ...overrides,
  };
}

function makePolicy(overrides: Partial<PolicyConfig> = {}): PolicyConfig {
  return {
    protectClaudeFiles: true,
    enforceSpoc: true,
    responseLanguage: 'de',
    commitStyle: 'conventional',
    requireTestsBeforeDone: true,
    requireHandoffUpdate: true,
    allowDirectPush: false,
    protectedPaths: ['.env', '.git/', 'secrets/'],
    blockedCommands: ['rm -rf /', 'git push --force'],
    customRules: [],
    ...overrides,
  };
}

function makeRuleFile(overrides: Partial<RuleFile> = {}): RuleFile {
  return {
    name: '10-zenit-ops-policies.md',
    path: '.agent/rules/10-zenit-ops-policies.md',
    content: '# Policies\n',
    protected: true,
    ...overrides,
  };
}

function makeMemory(workspaceId: string, content = '# Memory\n'): WorkspaceMemory {
  return {
    workspaceId,
    path: '.agent/memory.md',
    content,
    exists: true,
  };
}

async function flushMicrotasks(turns = 4): Promise<void> {
  for (let i = 0; i < turns; i += 1) {
    await Promise.resolve();
  }
}

describe('RulesComponent', () => {
  let fixture: ComponentFixture<RulesComponent> | null = null;
  let component: RulesComponent;
  let httpMock: HttpTestingController;
  let stateMock: MockWorkstationStateService;
  let toastMock: MockToast;
  let dialogMock: MockDialog;

  function host(): HTMLElement {
    if (!fixture) {
      throw new Error('Expected fixture to be initialized');
    }
    return fixture.nativeElement as HTMLElement;
  }

  function flushWorkspaceLoad(workspaceId: string, seed: WorkspaceSeed = {}): void {
    const policyReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/policies`);
    expect(policyReq.request.method).toBe('GET');
    policyReq.flush({
      policy: seed.policy ?? makePolicy(),
      promptPreview: seed.promptPreview ?? '',
    });

    const rulesReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/rules`);
    expect(rulesReq.request.method).toBe('GET');
    rulesReq.flush({ rules: seed.ruleFiles ?? [] });

    const memoryReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/memory`);
    expect(memoryReq.request.method).toBe('GET');
    memoryReq.flush(seed.memory ?? makeMemory(workspaceId));
  }

  async function mount(workspace: Workspace | null, seed: WorkspaceSeed = {}): Promise<RulesComponent> {
    stateMock.selectedWorkspace.set(workspace);
    fixture = TestBed.createComponent(RulesComponent);
    component = fixture.componentInstance;

    const presetsReq = httpMock.expectOne('/api/rules/presets');
    expect(presetsReq.request.method).toBe('GET');
    presetsReq.flush({ presets: seed.presets ?? [] });

    fixture.detectChanges();

    if (workspace) {
      flushWorkspaceLoad(workspace.id, seed);
    }

    await flushMicrotasks();
    fixture.detectChanges();
    return component;
  }

  async function flushPolicySaveAndReload(
    workspaceId: string,
    expectedBodyCheck: (body: PolicyConfig) => void,
    responsePolicy: PolicyConfig,
    responsePreview = 'Live preview',
    reloadedFiles: RuleFile[] = [],
  ): Promise<void> {
    const saveReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/policies`);
    expect(saveReq.request.method).toBe('PUT');
    expectedBodyCheck(saveReq.request.body as PolicyConfig);
    saveReq.flush({ policy: responsePolicy, promptPreview: responsePreview });

    await flushMicrotasks(2);

    const rulesReq = httpMock.expectOne(`/api/workspaces/${workspaceId}/rules`);
    expect(rulesReq.request.method).toBe('GET');
    rulesReq.flush({ rules: reloadedFiles });

    await flushMicrotasks();
  }

  beforeEach(() => {
    const selectedWorkspace = signal<Workspace | null>(null);
    const selectedWorkspaceIdResolved = computed<string>(() => selectedWorkspace()?.id ?? '');

    stateMock = {
      selectedWorkspace,
      selectedWorkspaceIdResolved,
    };
    toastMock = {
      success: vi.fn<(text: string, optionen?: ZToastOptions) => number>().mockReturnValue(1),
      error: vi.fn<(text: string, optionen?: ZToastOptions) => number>().mockReturnValue(1),
      show: vi.fn<(text: string, optionen?: ZToastOptions) => number>().mockReturnValue(1),
    };
    dialogMock = {
      confirm: vi.fn<(config: ZConfirmConfig) => Observable<boolean>>().mockReturnValue(of(true)),
    };

    TestBed.configureTestingModule({
      imports: [RulesComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: WorkstationStateService, useValue: stateMock },
        { provide: ZToast, useValue: toastMock },
        { provide: ZDialog, useValue: dialogMock },
      ],
    });

    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
    fixture?.destroy();
    fixture = null;
    vi.restoreAllMocks();
  });

  describe('creation and workspace loading', () => {
    it('creates with default state and renders empty state when no workspace is selected', async () => {
      const presets = [makeRule({ id: 'preset-a', title: 'Preset A' })];
      await mount(null, { presets });

      expect(component.activeTab()).toBe('policies');
      expect(component.saving()).toBe(false);
      expect(component.savingMemory()).toBe(false);
      expect(component.presets()).toEqual(presets);
      expect(component.policy()).toEqual(makePolicy());
      expect(component.protectedPathsText).toBe('.env, .git/, secrets/');
      expect(component.blockedCommandsText).toBe('rm -rf /, git push --force');
      expect(component.activeRulesCount()).toBe(0);
      expect(component.pageSubtitle()).toBe(
        'Agent-Regeln, Sicherheits-Guardrails und Markdown-Regeldateien verwalten',
      );
      expect(host().querySelector('z-empty-state')).not.toBeNull();
      expect(host().querySelector('z-tab-group')).toBeNull();
      expect(host().querySelector('a[routerLink="/setup"]')).not.toBeNull();
    });

    it('loads policies, rule files, and memory for the selected workspace', async () => {
      const ws = makeWorkspace('ws-1', 'Alpha');
      const customRule = makeRule({ id: 'r-1' });
      const loadedPolicy = makePolicy({
        responseLanguage: 'en',
        commitStyle: 'freeform',
        protectedPaths: ['.env', 'certs/'],
        blockedCommands: ['DROP TABLE'],
        customRules: [customRule],
      });
      const files = [
        makeRuleFile({ name: '01-core.md', content: '# Core', protected: true }),
        makeRuleFile({ name: '20-custom.md', content: '# Custom', protected: false }),
      ];

      await mount(ws, {
        policy: loadedPolicy,
        promptPreview: 'Prompt preview text',
        ruleFiles: files,
        memory: makeMemory('ws-1', '- Learned fact'),
      });

      expect(component.policy()).toEqual(loadedPolicy);
      expect(component.protectedPathsText).toBe('.env, certs/');
      expect(component.blockedCommandsText).toBe('DROP TABLE');
      expect(component.promptPreview()).toBe('Prompt preview text');
      expect(component.ruleFiles()).toEqual(files);
      expect(component.selectedFileName()).toBe('01-core.md');
      expect(component.selectedFileContent()).toBe('# Core');
      expect(component.selectedFileProtected()).toBe(true);
      expect(component.memoryContent()).toBe('- Learned fact');
      expect(component.activeRulesCount()).toBe(1);
      expect(component.pageSubtitle()).toBe(
        'Einstellbare Guardrails, Verbote & .agent/rules/*.md für Alpha',
      );
      expect(host().querySelector('z-empty-state')).toBeNull();
      expect(host().querySelector('z-tab-group')).not.toBeNull();
    });

    it('updates computed signals and reloads only when workspace id changes', async () => {
      const ws1 = makeWorkspace('ws-1', 'Alpha');
      await mount(ws1, { policy: makePolicy({ customRules: [] }) });

      stateMock.selectedWorkspace.set(makeWorkspace('ws-1', 'Alpha Renamed'));
      fixture?.detectChanges();
      await flushMicrotasks(2);
      expect(component.pageSubtitle()).toBe(
        'Einstellbare Guardrails, Verbote & .agent/rules/*.md für Alpha Renamed',
      );
      httpMock.expectNone('/api/workspaces/ws-1/policies');

      const ws2 = makeWorkspace('ws-2', 'Beta');
      stateMock.selectedWorkspace.set(ws2);
      fixture?.detectChanges();
      flushWorkspaceLoad('ws-2', {
        policy: makePolicy({ customRules: [makeRule({ id: 'b-1' }), makeRule({ id: 'b-2' })] }),
      });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.pageSubtitle()).toBe(
        'Einstellbare Guardrails, Verbote & .agent/rules/*.md für Beta',
      );
      expect(component.activeRulesCount()).toBe(2);
    });
  });

  describe('tab switching', () => {
    it('switches activeTab via handler and rendered tab buttons while ignoring invalid values', async () => {
      await mount(makeWorkspace('ws-1', 'Alpha'));

      const tabs = Array.from(host().querySelectorAll<HTMLButtonElement>('button[role="tab"]'));
      expect(tabs).toHaveLength(3);
      expect(component.activeTab()).toBe('policies');
      expect(tabs[0].getAttribute('aria-selected')).toBe('true');

      tabs[1].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('files');
      expect(tabs[1].getAttribute('aria-selected')).toBe('true');

      tabs[2].click();
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('memory');
      expect(tabs[2].getAttribute('aria-selected')).toBe('true');

      component.onTabChange('unknown-tab');
      expect(component.activeTab()).toBe('memory');

      component.onTabChange('policies');
      fixture?.detectChanges();
      expect(component.activeTab()).toBe('policies');
      expect(tabs[0].getAttribute('aria-selected')).toBe('true');
    });
  });

  describe('policy and rule draft state', () => {
    it('patches policy fields and validates language and commit style changes', async () => {
      await mount(makeWorkspace('ws-1', 'Alpha'));

      component.patchPolicy({ requireTestsBeforeDone: false, allowDirectPush: true });
      component.onResponseLanguageChange('en');
      component.onCommitStyleChange('freeform');

      expect(component.policy().requireTestsBeforeDone).toBe(false);
      expect(component.policy().allowDirectPush).toBe(true);
      expect(component.policy().responseLanguage).toBe('en');
      expect(component.policy().commitStyle).toBe('freeform');

      component.onResponseLanguageChange('fr');
      component.onCommitStyleChange('gitmoji');
      expect(component.policy().responseLanguage).toBe('en');
      expect(component.policy().commitStyle).toBe('freeform');
    });

    it('adds a preset once, updates activeRulesCount, and persists via savePolicy', async () => {
      const preset = makeRule({ id: 'preset-sec', enabled: false });
      await mount(makeWorkspace('ws-1', 'Alpha'), { presets: [preset] });

      expect(component.hasRule('preset-sec')).toBe(false);
      expect(component.activeRulesCount()).toBe(0);

      component.addPreset(preset);
      expect(component.hasRule('preset-sec')).toBe(true);
      expect(component.activeRulesCount()).toBe(1);
      expect(component.policy().customRules[0].enabled).toBe(true);
      expect(preset.enabled).toBe(false);

      const savedPolicy = makePolicy({ customRules: [{ ...preset, enabled: true }] });
      await flushPolicySaveAndReload(
        'ws-1',
        (body) => {
          expect(body.customRules).toEqual([{ ...preset, enabled: true }]);
        },
        savedPolicy,
        'Preset preview',
      );

      expect(component.promptPreview()).toBe('Preset preview');
      expect(toastMock.success).toHaveBeenCalledWith('Regeln & Policies gespeichert und synchronisiert.');

      component.addPreset(preset);
      httpMock.expectNone('/api/workspaces/ws-1/policies');
      expect(component.activeRulesCount()).toBe(1);
    });

    it('validates custom rule draft, resets inputs on submit, and supports Ctrl+Enter shortcut', async () => {
      await mount(makeWorkspace('ws-1', 'Alpha'));

      component.newTitle = '   ';
      component.newInstruction = 'Test';
      component.addCustomRule();
      expect(toastMock.error).toHaveBeenCalledWith('Bitte Titel und Anweisung angeben.');
      expect(component.activeRulesCount()).toBe(0);
      httpMock.expectNone('/api/workspaces/ws-1/policies');

      component.newTitle = '  Keine CDN-Fonts  ';
      component.newCategory = 'security';
      component.newSeverity = 'should';
      component.newInstruction = '  Lokal bundlen.  ';

      const shortcutEvent = new KeyboardEvent('keydown', {
        key: 'Enter',
        ctrlKey: true,
        cancelable: true,
      });
      component.onCustomRuleKeydown(shortcutEvent);

      expect(shortcutEvent.defaultPrevented).toBe(true);
      expect(component.newTitle).toBe('');
      expect(component.newInstruction).toBe('');
      expect(component.activeRulesCount()).toBe(1);

      const created = component.policy().customRules[0];
      expect(created.title).toBe('Keine CDN-Fonts');
      expect(created.category).toBe('security');
      expect(created.severity).toBe('should');
      expect(created.enabled).toBe(true);
      expect(created.instruction).toBe('Lokal bundlen.');

      await flushPolicySaveAndReload(
        'ws-1',
        (body) => {
          expect(body.customRules).toHaveLength(1);
          expect(body.customRules[0].title).toBe('Keine CDN-Fonts');
        },
        makePolicy({ customRules: [created] }),
      );
      expect(component.saving()).toBe(false);
    });

    it('toggles a custom rule immutably and handles confirmed and cancelled removal', async () => {
      const rule1 = makeRule({ id: 'r-1', title: 'Regel 1', enabled: true });
      const rule2 = makeRule({ id: 'r-2', title: 'Regel 2', enabled: false });
      await mount(makeWorkspace('ws-1', 'Alpha'), {
        policy: makePolicy({ customRules: [rule1, rule2] }),
      });

      component.toggleCustomRule(1, true);
      expect(component.policy().customRules[1].enabled).toBe(true);
      await flushPolicySaveAndReload(
        'ws-1',
        (body) => {
          expect(body.customRules[1].enabled).toBe(true);
        },
        makePolicy({ customRules: [rule1, { ...rule2, enabled: true }] }),
      );

      dialogMock.confirm.mockReturnValueOnce(of(false));
      await component.removeCustomRule(0);
      expect(dialogMock.confirm).toHaveBeenCalledTimes(1);
      expect(component.activeRulesCount()).toBe(2);
      httpMock.expectNone('/api/workspaces/ws-1/policies');

      dialogMock.confirm.mockReturnValueOnce(of(true));
      await component.removeCustomRule(0);
      expect(component.activeRulesCount()).toBe(1);
      expect(component.policy().customRules[0].id).toBe('r-2');

      await flushPolicySaveAndReload(
        'ws-1',
        (body) => {
          expect(body.customRules.map((item) => item.id)).toEqual(['r-2']);
        },
        makePolicy({ customRules: [{ ...rule2, enabled: true }] }),
      );

      await component.removeCustomRule(99);
      expect(dialogMock.confirm).toHaveBeenCalledTimes(2);
    });

    it('parses CSV protection lists on savePolicy and resets saving on error', async () => {
      await mount(makeWorkspace('ws-1', 'Alpha'));

      component.protectedPathsText = ' .env, , certs/ ';
      component.blockedCommandsText = ' rm -rf /, DROP TABLE , ';

      const savePromise = component.savePolicy();
      expect(component.saving()).toBe(true);

      const saveReq = httpMock.expectOne('/api/workspaces/ws-1/policies');
      expect(saveReq.request.method).toBe('PUT');
      expect(saveReq.request.body).toEqual(
        makePolicy({
          protectedPaths: ['.env', 'certs/'],
          blockedCommands: ['rm -rf /', 'DROP TABLE'],
        }),
      );
      saveReq.flush({ error: 'boom' }, { status: 500, statusText: 'Server Error' });
      await savePromise;

      expect(component.saving()).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('Policies konnten nicht gespeichert werden.');
    });

    it('manages rule file draft creation, selection, save, and confirmed deletion', async () => {
      const existing = makeRuleFile({ name: '01-core.md', content: '# Core', protected: true });
      await mount(makeWorkspace('ws-1', 'Alpha'), { ruleFiles: [existing] });

      component.newRuleFileName = '   ';
      component.createRuleFile();
      expect(component.ruleFiles()).toHaveLength(1);

      component.newRuleFileName = '20-custom';
      component.createRuleFile();
      expect(component.newRuleFileName).toBe('');
      expect(component.ruleFiles()).toHaveLength(2);
      expect(component.selectedFileName()).toBe('20-custom.md');
      expect(component.selectedFileProtected()).toBe(false);
      expect(component.selectedFileContent()).toContain('# 20-custom');

      component.selectRuleFile('01-core.md');
      expect(component.selectedFileName()).toBe('01-core.md');
      expect(component.selectedFileContent()).toBe('# Core');
      expect(component.selectedFileProtected()).toBe(true);

      component.selectRuleFile('20-custom.md');
      component.selectedFileContent.set('# Custom Updated');
      const saveFilePromise = component.saveCurrentRuleFile();
      const putReq = httpMock.expectOne('/api/workspaces/ws-1/rules/20-custom.md');
      expect(putReq.request.method).toBe('PUT');
      expect(putReq.request.body).toEqual({ content: '# Custom Updated' });
      putReq.flush({ saved: true });

      await flushMicrotasks(2);
      const savedDraft = makeRuleFile({
        name: '20-custom.md',
        path: '.agent/rules/20-custom.md',
        content: '# Custom Updated',
        protected: false,
      });
      httpMock.expectOne('/api/workspaces/ws-1/rules').flush({ rules: [existing, savedDraft] });
      await saveFilePromise;
      expect(toastMock.success).toHaveBeenCalledWith('Regeldatei 20-custom.md gespeichert.');

      dialogMock.confirm.mockReturnValueOnce(of(true));
      const deletePromise = component.deleteCurrentRuleFile();
      await flushMicrotasks(2);
      const deleteReq = httpMock.expectOne('/api/workspaces/ws-1/rules/20-custom.md');
      expect(deleteReq.request.method).toBe('DELETE');
      deleteReq.flush({ deleted: '20-custom.md' });

      await flushMicrotasks(2);
      httpMock.expectOne('/api/workspaces/ws-1/rules').flush({ rules: [existing] });
      await deletePromise;

      expect(component.selectedFileName()).toBe('01-core.md');
      expect(toastMock.show).toHaveBeenCalledWith('Regeldatei 20-custom.md gelöscht.');
    });
  });
});
