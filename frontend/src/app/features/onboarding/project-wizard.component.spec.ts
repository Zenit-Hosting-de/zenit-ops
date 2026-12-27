import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { signal } from '@angular/core';
import type { WritableSignal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type {
  DetectedSolutionGroup,
  DirEntry,
  FSBrowseResult,
  PipelineRun,
  ProviderStatus,
  Workspace,
} from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import {
  DEFAULT_SESSION_PROMPT,
  DEFAULT_SESSION_TEMPLATE_ID,
  SESSION_TEMPLATES,
  WIZARD_STEPS,
} from './onboarding-ui.util';
import { ProjectWizardComponent } from './project-wizard.component';

interface MockToast {
  readonly info: ReturnType<typeof vi.fn<(text: string) => number>>;
  readonly success: ReturnType<typeof vi.fn<(text: string) => number>>;
  readonly warning: ReturnType<typeof vi.fn<(text: string) => number>>;
  readonly error: ReturnType<typeof vi.fn<(text: string) => number>>;
}

interface MockWorkstationState {
  readonly workspaces: WritableSignal<Workspace[]>;
  readonly providers: WritableSignal<ProviderStatus[]>;
  readonly activeProvider: WritableSignal<string>;
  readonly selectWorkspace: ReturnType<typeof vi.fn<(id: string, syncUrl?: boolean) => void>>;
  readonly refreshWorkspaces: ReturnType<typeof vi.fn<() => Promise<void>>>;
  readonly upsertPipelineRun: ReturnType<typeof vi.fn<(run: PipelineRun) => void>>;
}

interface ScanReposResponse {
  repos: DirEntry[];
  solutionGroups?: DetectedSolutionGroup[];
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

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('ProjectWizardComponent', () => {
  let fixture: ComponentFixture<ProjectWizardComponent>;
  let component: ProjectWizardComponent;
  let httpMock: HttpTestingController;
  let toastMock: MockToast;
  let stateMock: MockWorkstationState;

  const backendEntry = (): DirEntry =>
    makeDir({
      name: 'acme-backend',
      path: '/srv/acme/acme-backend',
      suggestedRole: 'backend',
      techStack: ['Go'],
    });

  const frontendEntry = (): DirEntry =>
    makeDir({
      name: 'acme-frontend',
      path: '/srv/acme/acme-frontend',
      suggestedRole: 'frontend',
      techStack: ['Angular'],
    });

  const uiLibEntry = (): DirEntry =>
    makeDir({
      name: 'acme-ui',
      path: '/srv/acme/acme-ui',
      suggestedRole: 'ui-lib',
      techStack: ['Angular'],
    });

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    (fixture.nativeElement as HTMLElement).querySelector<T>(selector);

  const getAllEl = <T extends HTMLElement>(selector: string): T[] =>
    Array.from((fixture.nativeElement as HTMLElement).querySelectorAll<T>(selector));

  async function initWizard(
    scanPayload: ScanReposResponse = { repos: [], solutionGroups: [] },
    browsePayload: FSBrowseResult = makeBrowseResult(),
  ): Promise<void> {
    fixture.detectChanges();

    const scanReq = httpMock.expectOne('/api/fs/scan-repos');
    expect(scanReq.request.method).toBe('GET');
    scanReq.flush(scanPayload);

    const browseReq = httpMock.expectOne('/api/fs/browse');
    expect(browseReq.request.method).toBe('GET');
    browseReq.flush(browsePayload);

    await flushMicrotasks();
    fixture.detectChanges();
  }

  beforeEach(async () => {
    toastMock = {
      info: vi.fn<(text: string) => number>(() => 1),
      success: vi.fn<(text: string) => number>(() => 1),
      warning: vi.fn<(text: string) => number>(() => 1),
      error: vi.fn<(text: string) => number>(() => 1),
    };

    stateMock = {
      workspaces: signal<Workspace[]>([]),
      providers: signal<ProviderStatus[]>([
        makeProvider({ id: 'claude-code', name: 'Claude Code', binary: 'claude', found: true }),
        makeProvider({ id: 'antigravity', name: 'Antigravity', binary: 'agy', found: true }),
      ]),
      activeProvider: signal<string>('claude-code'),
      selectWorkspace: vi.fn<(id: string, syncUrl?: boolean) => void>(),
      refreshWorkspaces: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
      upsertPipelineRun: vi.fn<(run: PipelineRun) => void>(),
    };

    await TestBed.configureTestingModule({
      imports: [ProjectWizardComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ZToast, useValue: toastMock },
        { provide: WorkstationStateService, useValue: stateMock },
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(ProjectWizardComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    httpMock.verify();
    vi.restoreAllMocks();
  });

  describe('creation and initial loading', () => {
    it('creates in step 0 with empty defaults, resolves preferred provider, and loads initial data', async () => {
      await initWizard();

      expect(component).toBeTruthy();
      expect(getEl('z-page-header')).not.toBeNull();
      expect(getEl('z-stepper')).not.toBeNull();
      expect(getEl('app-wizard-repo-step')).not.toBeNull();
      expect(getEl('app-wizard-topology-step')).toBeNull();
      expect(getEl('app-wizard-launch-step')).toBeNull();

      expect(component.steps).toEqual([...WIZARD_STEPS]);
      expect(component.step()).toBe(0);
      expect(component.wizardMode()).toBe('solution');
      expect(component.solutionTopology()).toBe('steuerer-hub');
      expect(component.selectedProvider()).toBe('antigravity');
      expect(component.selectedTemplateId()).toBe(DEFAULT_SESSION_TEMPLATE_ID);
      expect(component.sessionPrompt()).toBe(DEFAULT_SESSION_PROMPT);
      expect(component.scanningRepos()).toBe(false);
      expect(component.scannedRepos()).toEqual([]);
      expect(component.solutionGroups()).toEqual([]);
      expect(component.solutionRepos()).toEqual([]);
      expect(component.manualPath()).toBe('/srv/acme');
      expect(component.autoTargetClients()).toEqual(['agents', 'cursor', 'antigravity']);
      expect(component.autoTargetClientLabels()).toBe('.agent/, Cursor, Antigravity');
      expect(getEl('.wiz-empty-copy')?.textContent).toContain(
        'Keine passenden Git-Repos gefunden',
      );
      expect((fixture.nativeElement as HTMLElement).textContent).not.toContain(
        'Ausgewählte Repos für dieses Projekt',
      );
    });

    it('shows scanning state while /api/fs/scan-repos is in flight', async () => {
      fixture.detectChanges();

      expect(component.scanningRepos()).toBe(true);
      expect(getEl('.wiz-empty-copy')?.textContent).toContain(
        'Durchsuche lokale Projekt-Ordner…',
      );

      httpMock.expectOne('/api/fs/scan-repos').flush({ repos: [], solutionGroups: [] });
      httpMock.expectOne('/api/fs/browse').flush(makeBrowseResult());
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.scanningRepos()).toBe(false);
    });

    it('handles scan and browse HTTP failures gracefully', async () => {
      component.scannedRepos.set([backendEntry()]);
      component.solutionGroups.set([
        {
          name: 'Acme',
          parentPath: '/srv/acme',
          repos: [backendEntry()],
          suggestedTopology: 'steuerer-hub',
          alreadyRegistered: false,
        },
      ]);

      fixture.detectChanges();

      httpMock
        .expectOne('/api/fs/scan-repos')
        .flush({ error: 'scan failed' }, { status: 500, statusText: 'Server Error' });
      httpMock
        .expectOne('/api/fs/browse')
        .flush({ error: 'browse failed' }, { status: 500, statusText: 'Server Error' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.scanningRepos()).toBe(false);
      expect(component.scannedRepos()).toEqual([]);
      expect(component.solutionGroups()).toEqual([]);
      expect(toastMock.error).toHaveBeenCalledTimes(1);
      expect(toastMock.error).toHaveBeenCalledWith('Ordner konnte nicht geöffnet werden.');
    });

    it('falls back to the first available provider when antigravity is missing', async () => {
      stateMock.providers.set([
        makeProvider({ id: 'antigravity', found: false }),
        makeProvider({ id: 'codex', name: 'Codex', binary: 'codex', found: true }),
      ]);

      await initWizard();

      expect(component.selectedProvider()).toBe('codex');
      expect(component.hasAnyAvailableProvider()).toBe(true);
      expect(component.autoTargetClients()).toEqual(['agents', 'cursor', 'codex']);
      expect(component.autoTargetClientLabels()).toBe('.agent/, Cursor, Codex');
    });

    it('encodes path query parameter when browsing a specific directory', async () => {
      await initWizard();

      const browsePromise = component.browse('/srv/my projects');
      const req = httpMock.expectOne('/api/fs/browse?path=%2Fsrv%2Fmy%20projects');
      expect(req.request.method).toBe('GET');
      req.flush(
        makeBrowseResult({
          currentPath: '/srv/my projects',
          parentPath: '/srv',
          directories: [backendEntry()],
        }),
      );

      await browsePromise;
      fixture.detectChanges();

      expect(component.manualPath()).toBe('/srv/my projects');
      expect(component.browseResult()?.directories).toHaveLength(1);
    });
  });

  describe('empty and selected repo states', () => {
    it('adds, toggles, updates, and removes solution repos and updates rendered selection panel', async () => {
      const backend = backendEntry();
      const frontend = frontendEntry();
      await initWizard({ repos: [backend, frontend], solutionGroups: [] });

      expect(component.solutionRepos()).toEqual([]);
      expect((fixture.nativeElement as HTMLElement).textContent).not.toContain(
        'Ausgewählte Repos für dieses Projekt',
      );

      component.onPickDirEntry(backend);
      fixture.detectChanges();

      expect(component.solutionRepos()).toHaveLength(1);
      expect(component.projectName()).toBe('acme');
      expect((fixture.nativeElement as HTMLElement).textContent).toContain(
        'Ausgewählte Repos für dieses Projekt (1)',
      );

      component.onPickDirEntry(frontend);
      fixture.detectChanges();

      expect(component.solutionRepos()).toHaveLength(2);
      expect((fixture.nativeElement as HTMLElement).textContent).toContain(
        'Ausgewählte Repos für dieses Projekt (2)',
      );

      component.onRepoRoleChange({ index: 1, role: 'worker' });
      component.onRepoProviderChange({ index: 0, provider: 'claude-code' });
      expect(component.solutionRepos()[1].role).toBe('worker');
      expect(component.solutionRepos()[0].provider).toBe('claude-code');

      component.onPickDirEntry(backend);
      fixture.detectChanges();
      expect(component.solutionRepos().map((r) => r.path)).toEqual([frontend.path]);

      component.removeSolutionRepo(0);
      fixture.detectChanges();
      expect(component.solutionRepos()).toEqual([]);
      expect((fixture.nativeElement as HTMLElement).textContent).not.toContain(
        'Ausgewählte Repos für dieses Projekt',
      );
    });

    it('imports only git repositories from browseResult via addAllBrowsedGitRepos', async () => {
      const nonGit = makeDir({
        name: 'docs',
        path: '/srv/acme/docs',
        isGitRepo: false,
        techStack: [],
      });
      await initWizard(
        { repos: [], solutionGroups: [] },
        makeBrowseResult({ directories: [nonGit] }),
      );

      component.addAllBrowsedGitRepos();
      expect(component.solutionRepos()).toEqual([]);
      expect(toastMock.success).not.toHaveBeenCalled();

      component.browseResult.set(
        makeBrowseResult({
          current: makeDir({
            name: 'acme-suite',
            path: '/srv/acme-suite',
            isGitRepo: false,
            techStack: [],
          }),
          directories: [nonGit, backendEntry(), frontendEntry()],
        }),
      );

      component.addAllBrowsedGitRepos();
      fixture.detectChanges();

      expect(component.solutionRepos()).toHaveLength(2);
      expect(component.solutionRepos().map((r) => r.name)).toEqual([
        'acme-backend',
        'acme-frontend',
      ]);
      expect(component.projectName()).toBe('acme-suite');
      expect(toastMock.success).toHaveBeenCalledWith(
        '2 Git-Repos aus „acme-suite“ übernommen.',
      );
    });

    it('rejects empty cart in proceedToIntegration, expressFinishCurrentCart, and finishAndStart', async () => {
      await initWizard();

      component.proceedToIntegration();
      expect(component.step()).toBe(0);
      expect(toastMock.error).toHaveBeenCalledWith('Bitte mindestens ein Repository auswählen.');

      await component.expressFinishCurrentCart();
      expect(toastMock.error).toHaveBeenCalledTimes(2);

      await component.finishAndStart('none');
      expect(component.submitting()).toBe(false);
      expect(toastMock.error).toHaveBeenCalledTimes(3);
    });

    it('toggles and clears selected wizard stack chips', async () => {
      await initWizard();

      component.toggleWizardStack('angular');
      component.toggleWizardStack('go');
      expect(component.selectedWizardStacks()).toEqual(['angular', 'go']);

      component.toggleWizardStack('angular');
      expect(component.selectedWizardStacks()).toEqual(['go']);

      component.clearWizardStacks();
      expect(component.selectedWizardStacks()).toEqual([]);
    });

    it('renders detected solution groups when returned by scan-repos', async () => {
      const group: DetectedSolutionGroup = {
        name: 'Acme Suite',
        parentPath: '/srv/acme',
        repos: [backendEntry(), frontendEntry()],
        suggestedTopology: 'steuerer-hub',
        alreadyRegistered: false,
      };
      await initWizard({ repos: [backendEntry(), frontendEntry()], solutionGroups: [group] });

      expect(getAllEl('.wiz-express-card')).toHaveLength(1);
      expect(getEl('.wiz-express-card')?.textContent).toContain('Acme Suite');
      expect(getEl('.wiz-express-card')?.textContent).toContain('2 Repos');
    });
  });

  describe('wizard step transitions', () => {
    it('transitions across steps 0, 1, and 2 and renders the active step component', async () => {
      await initWizard({ repos: [backendEntry(), frontendEntry()], solutionGroups: [] });

      component.onPickDirEntry(backendEntry());
      component.onPickDirEntry(frontendEntry());
      component.projectName.set('');
      component.proceedToIntegration();
      fixture.detectChanges();

      expect(component.step()).toBe(1);
      expect(component.projectName()).toBe('acme');
      expect(getEl('app-wizard-repo-step')).toBeNull();
      expect(getEl('app-wizard-topology-step')).not.toBeNull();
      expect(getEl('app-wizard-launch-step')).toBeNull();

      const topoCards = getAllEl<HTMLButtonElement>('.wiz-topo-card');
      expect(topoCards).toHaveLength(2);
      expect(topoCards[0].classList.contains('wiz-topo-card--active')).toBe(true);
      expect(topoCards[1].classList.contains('wiz-topo-card--active')).toBe(false);

      topoCards[1].click();
      fixture.detectChanges();
      expect(component.solutionTopology()).toBe('direct');
      expect(topoCards[1].classList.contains('wiz-topo-card--active')).toBe(true);

      component.step.set(2);
      fixture.detectChanges();

      expect(getEl('app-wizard-topology-step')).toBeNull();
      expect(getEl('app-wizard-launch-step')).not.toBeNull();
      expect(getEl('z-alert')).toBeNull();

      stateMock.providers.set([makeProvider({ id: 'antigravity', found: false })]);
      fixture.detectChanges();
      expect(component.hasAnyAvailableProvider()).toBe(false);
      expect(getEl('z-alert')?.textContent).toContain('Noch keine AI-CLI im PATH erkannt');

      const verifierTemplate = SESSION_TEMPLATES.find((t) => t.id === 'verifier');
      expect(verifierTemplate).toBeDefined();
      if (verifierTemplate) {
        component.pickTemplate(verifierTemplate);
        expect(component.selectedTemplateId()).toBe('verifier');
        expect(component.sessionMode()).toBe('verifier');
        expect(component.sessionPrompt()).toBe(verifierTemplate.prompt);
      }
    });

    it('loads a detected solution group directly into step 1 with steuerer-hub topology', async () => {
      await initWizard();
      component.wizardMode.set('single');
      component.solutionTopology.set('direct');

      component.loadSolutionGroupIntoWizard({
        name: 'Acme Hub',
        parentPath: '/srv/acme',
        repos: [backendEntry(), uiLibEntry()],
        suggestedTopology: 'direct',
        alreadyRegistered: false,
      });
      fixture.detectChanges();

      expect(component.wizardMode()).toBe('solution');
      expect(component.solutionTopology()).toBe('steuerer-hub');
      expect(component.projectName()).toBe('Acme Hub');
      expect(component.solutionRepos()).toHaveLength(2);
      expect(component.step()).toBe(1);
      expect(getEl('app-wizard-topology-step')).not.toBeNull();
    });

    it('jumps from step 0 to step 1 in single mode when picking a directory entry', async () => {
      await initWizard();
      component.wizardMode.set('single');

      const entry = backendEntry();
      component.onPickDirEntry(entry);
      fixture.detectChanges();

      expect(component.existingWorkspaceId()).toBe('');
      expect(component.selectedSinglePath()).toBe(entry.path);
      expect(component.projectName()).toBe(entry.name);
      expect(component.step()).toBe(1);
      expect(getEl('app-wizard-topology-step')).not.toBeNull();
    });

    it('jumps to step 2 for an existing workspace and resets back to step 0 on change', async () => {
      const ws = makeWorkspace({ id: 'ws-42', name: 'Existing App', path: '/srv/existing' });
      stateMock.workspaces.set([ws]);
      await initWizard();

      component.pickExistingWorkspace('ws-42');
      fixture.detectChanges();

      expect(stateMock.selectWorkspace).toHaveBeenCalledWith('ws-42');
      expect(component.existingWorkspaceId()).toBe('ws-42');
      expect(component.projectName()).toBe('Existing App');
      expect(component.selectedSinglePath()).toBe('/srv/existing');
      expect(component.step()).toBe(2);
      expect(getEl('app-wizard-launch-step')).not.toBeNull();

      component.changeExistingWorkspace();
      fixture.detectChanges();

      expect(component.existingWorkspaceId()).toBe('');
      expect(component.step()).toBe(0);
      expect(getEl('app-wizard-repo-step')).not.toBeNull();
    });
  });

  describe('reactive computedSolutionLayers', () => {
    it('returns an empty list with no repos and omits hub layer for a single repo', async () => {
      await initWizard();

      expect(component.computedSolutionLayers()).toEqual([]);

      component.onPickDirEntry(backendEntry());
      const singleLayers = component.computedSolutionLayers();
      expect(singleLayers).toHaveLength(1);
      expect(singleLayers[0].id).toBe('acme-backend');
      expect(singleLayers[0].role).toBe('backend');
      expect(singleLayers[0].useWorktree).toBe(true);
    });

    it('reacts to topology, hub isolation, worktrees, triggerOnlyOnAPI, roles, and providers', async () => {
      await initWizard();

      component.onPickDirEntry(backendEntry());
      component.onPickDirEntry(frontendEntry());
      component.onPickDirEntry(uiLibEntry());

      const hubLayers = component.computedSolutionLayers();
      expect(hubLayers).toHaveLength(4);
      expect(hubLayers[0].id).toBe('steuerer');
      expect(hubLayers[0].role).toBe('orchestrator');
      expect(hubLayers[0].access).toBe('read-only');
      expect(hubLayers[0].path).toBe('/srv/acme');
      expect(hubLayers[0].triggers).toEqual(['acme-backend', 'acme-frontend', 'acme-ui']);
      expect(hubLayers[0].canRequest).toEqual(['acme-backend', 'acme-frontend', 'acme-ui']);
      expect(hubLayers[0].model).toBe('gemini-4-neon');

      const hubFrontend = hubLayers.find((layer) => layer.id === 'acme-frontend');
      const hubUiLib = hubLayers.find((layer) => layer.id === 'acme-ui');
      expect(hubFrontend?.canRequest).toEqual(['acme-ui', 'steuerer']);
      expect(hubUiLib?.requireApproval).toBe(true);
      expect(hubUiLib?.contractFile).toBe('README.md');
      expect(hubUiLib?.postHook).toBe('npm run build:lib');

      component.allowFrontendToUILib.set(false);
      expect(
        component.computedSolutionLayers().find((layer) => layer.id === 'acme-frontend')
          ?.canRequest,
      ).toEqual(['steuerer']);

      component.useWorktrees.set(false);
      expect(
        component.computedSolutionLayers().find((layer) => layer.id === 'acme-backend')
          ?.useWorktree,
      ).toBe(false);

      component.solutionTopology.set('direct');
      component.triggerOnlyOnAPI.set(true);
      const directLayers = component.computedSolutionLayers();
      expect(directLayers).toHaveLength(3);
      expect(directLayers.find((layer) => layer.id === 'steuerer')).toBeUndefined();

      const directBackend = directLayers.find((layer) => layer.id === 'acme-backend');
      const directFrontend = directLayers.find((layer) => layer.id === 'acme-frontend');
      expect(directBackend?.triggers).toEqual(['acme-frontend']);
      expect(directBackend?.triggerOnlyOnContractChange).toBe(true);
      expect(directFrontend?.canRequest).toEqual(['acme-ui', 'acme-backend']);

      component.selectedProvider.set('claude-code');
      component.onRepoProviderChange({ index: 0, provider: 'claude-code' });
      const updatedBackend = component
        .computedSolutionLayers()
        .find((layer) => layer.id === 'acme-backend');
      expect(updatedBackend?.provider).toBe('claude-code');
      expect(updatedBackend?.model).toBe('');
      expect(updatedBackend?.effort).toBe('');
      expect(updatedBackend?.retryModel).toBe('');

      component.solutionTopology.set('steuerer-hub');
      component.allowFrontendToUILib.set(true);
      expect(component.computedSolutionLayers()[0].provider).toBe('claude-code');
      expect(component.computedSolutionLayers()[0].model).toBe('');

      component.onRepoRoleChange({ index: 2, role: 'service' });
      const updatedLayers = component.computedSolutionLayers();
      expect(updatedLayers.find((layer) => layer.id === 'acme-ui')?.role).toBe('service');
      expect(updatedLayers.find((layer) => layer.id === 'acme-ui')?.requireApproval).toBe(false);
      expect(updatedLayers.find((layer) => layer.id === 'acme-frontend')?.canRequest).toEqual([
        'steuerer',
      ]);
    });
  });
});
