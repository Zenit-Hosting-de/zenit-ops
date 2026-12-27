import { type ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import type {
  LayerConfig,
  LayerExecution,
  LayerReviewDiff,
  LinkedPRsResult,
  LiveLayerSnapshot,
  PipelineDeployLayerResult,
  PipelineDeployResponse,
  PipelineLiveSnapshot,
  PipelineMergeLayerResult,
  PipelineMergeResponse,
  PipelineReview,
  PipelineRun,
  PRPreviewItem,
  PRResult,
  ScheduledTask,
} from '../../core/models';
import {
  type PipelineDeployActionEvent,
  PipelineReviewTabComponent,
} from './pipeline-review-tab.component';

type PipelineRunWithDeployResults = PipelineRun & {
  deployResults?: PipelineDeployLayerResult[];
};

interface ReviewTabInputs {
  run?: PipelineRunWithDeployResults | null;
  layers?: LayerConfig[];
  configuredDeployLayers?: LayerConfig[];
  reviewData?: PipelineReview | null;
  selectedPRLayerIds?: string[];
  lastPRResults?: LinkedPRsResult | null;
  lastMergeResult?: PipelineMergeResponse | null;
  lastDeployResult?: PipelineDeployResponse | null;
  liveSnapshot?: PipelineLiveSnapshot | null;
  liveLayers?: LiveLayerSnapshot[];
  eventAutomations?: ScheduledTask[];
  loadingReview?: boolean;
  mergingWorktrees?: boolean;
  cleaningWorktrees?: boolean;
  previewingPRs?: boolean;
  creatingPRs?: boolean;
  deployingRun?: boolean;
  selectedDeployEnv?: string;
  prTitlePrefix?: string;
  prDraft?: boolean;
  prAutoMergeWhenGreen?: boolean;
  prodReleaseTag?: string;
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

function makeLayerExec(overrides: Partial<LayerExecution> = {}): LayerExecution {
  return {
    layerId: 'backend',
    layerName: 'Backend',
    status: 'DONE',
    provider: 'antigravity',
    runtimeSec: 18,
    retryCount: 0,
    ...overrides,
  };
}

function makeRun(
  overrides: Partial<PipelineRunWithDeployResults> = {},
): PipelineRunWithDeployResults {
  return {
    id: 'run-1',
    workspaceId: 'ws-1',
    ticket: 'Add health endpoint',
    startLayer: 'backend',
    status: 'DONE',
    useWorktrees: true,
    hopCount: 1,
    maxHops: 4,
    autoRetry: false,
    createdAt: '2026-12-27T10:00:00Z',
    updatedAt: '2026-12-27T10:05:00Z',
    layerOrder: ['backend', 'frontend'],
    layers: {
      backend: makeLayerExec({ layerId: 'backend', layerName: 'Backend', status: 'DONE' }),
      frontend: makeLayerExec({ layerId: 'frontend', layerName: 'Frontend', status: 'DONE' }),
    },
    history: [],
    ...overrides,
  };
}

function makeReviewLayer(overrides: Partial<LayerReviewDiff> = {}): LayerReviewDiff {
  return {
    layerId: 'backend',
    layerName: 'Backend',
    role: 'api',
    repoPath: '/repo/backend',
    workDir: '/wt/backend',
    usingWorktree: true,
    branch: 'feat/health',
    commitCount: 2,
    changedFiles: [
      { status: 'M', path: 'internal/server/health.go' },
      { status: 'A', path: 'internal/server/health_test.go' },
    ],
    diffStat: '2 files changed, 24 insertions(+)',
    diff: '+func handleHealth() {}',
    hasChanges: true,
    ...overrides,
  };
}

function makeReview(overrides: Partial<PipelineReview> = {}): PipelineReview {
  return {
    runId: 'run-1',
    workspaceId: 'ws-1',
    ticket: 'Add health endpoint',
    changedRepos: 2,
    layers: [
      makeReviewLayer({
        layerId: 'backend',
        layerName: 'Backend',
        role: 'api',
        hasChanges: true,
      }),
      makeReviewLayer({
        layerId: 'frontend',
        layerName: 'Frontend',
        role: 'web',
        repoPath: '/repo/frontend',
        workDir: '/wt/frontend',
        branch: 'feat/health-ui',
        commitCount: 1,
        changedFiles: [{ status: 'M', path: 'src/app/app.component.ts' }],
        diffStat: '1 file changed, 8 insertions(+)',
        diff: '+// health indicator',
        hasChanges: true,
      }),
    ],
    ...overrides,
  };
}

function makeLiveLayer(overrides: Partial<LiveLayerSnapshot> = {}): LiveLayerSnapshot {
  return {
    layerId: 'backend',
    layerName: 'Backend',
    status: 'DONE',
    provider: 'antigravity',
    elapsedSec: 12,
    idleSec: 0,
    eventCount: 4,
    toolCallCount: 2,
    changedFiles: [{ status: 'M', path: 'internal/server/health.go' }],
    recentCommits: ['feat: add health endpoint'],
    outputTail: ['ok'],
    ...overrides,
  };
}

function makeLiveSnapshot(
  overrides: Partial<PipelineLiveSnapshot> = {},
): PipelineLiveSnapshot {
  return {
    runId: 'run-1',
    workspaceId: 'ws-1',
    status: 'DONE',
    runCostUsd: 0.25,
    updatedAt: '2026-12-27T10:05:00Z',
    layers: [makeLiveLayer({ layerId: 'backend', costUsd: 0.15 })],
    recentEvents: [],
    ...overrides,
  };
}

function makeDeployResult(
  overrides: Partial<PipelineDeployLayerResult> = {},
): PipelineDeployLayerResult {
  return {
    layerId: 'backend',
    layerName: 'Backend',
    mode: 'ssh',
    environment: 'dev',
    status: 'deployed',
    message: 'Deployment abgeschlossen',
    startedAt: '2026-12-27T10:05:00.000Z',
    finishedAt: '2026-12-27T10:05:02.500Z',
    ...overrides,
  };
}

function makeDeployResponse(
  overrides: Partial<PipelineDeployResponse> = {},
): PipelineDeployResponse {
  return {
    runId: 'run-1',
    allOk: true,
    results: [makeDeployResult()],
    ...overrides,
  };
}

function makeMergeLayerResult(
  overrides: Partial<PipelineMergeLayerResult> = {},
): PipelineMergeLayerResult {
  return {
    layerId: 'backend',
    layerName: 'Backend',
    repoPath: '/repo/backend',
    sourceBranch: 'feat/health',
    targetBranch: 'develop',
    merged: true,
    commitSha: 'abcdef1234567890',
    message: 'Fast-forward disabled',
    ...overrides,
  };
}

function makeMergeResponse(
  overrides: Partial<PipelineMergeResponse> = {},
): PipelineMergeResponse {
  return {
    runId: 'run-1',
    results: [makeMergeLayerResult()],
    ...overrides,
  };
}

function makePRPreview(overrides: Partial<PRPreviewItem> = {}): PRPreviewItem {
  return {
    layerId: 'backend',
    layerName: 'Backend',
    role: 'api',
    repoPath: '/repo/backend',
    branch: 'feat/health',
    baseBranch: 'develop',
    title: 'feat(api): add health endpoint',
    body: 'Implements /healthz',
    commitMsg: 'feat: healthz',
    draft: true,
    changedFiles: ['health.go', 'health_test.go'],
    commitCount: 2,
    diffStat: '2 files changed',
    ...overrides,
  };
}

function makePRResult(overrides: Partial<PRResult> = {}): PRResult {
  return {
    layerId: 'backend',
    repoPath: '/repo/backend',
    branch: 'feat/health',
    created: true,
    url: 'https://github.com/zenit/backend/pull/42',
    ...overrides,
  };
}

function makePRResults(overrides: Partial<LinkedPRsResult> = {}): LinkedPRsResult {
  return {
    runId: 'run-1',
    dryRun: false,
    results: [makePRResult()],
    ...overrides,
  };
}

function makeTask(overrides: Partial<ScheduledTask> = {}): ScheduledTask {
  return {
    id: 'task-1',
    workspaceId: 'ws-1',
    name: 'Notify Team',
    kind: 'script',
    intervalMinutes: 0,
    enabled: true,
    triggerEvent: 'pipeline.completed',
    runCount: 1,
    createdAt: '2026-12-27T08:00:00Z',
    ...overrides,
  };
}

function normalizedText(el: Element | null | undefined): string {
  return (el?.textContent ?? '').replace(/\s+/g, ' ').trim();
}

function requireEl<T extends Element>(el: T | null | undefined, label: string): T {
  expect(el, label).not.toBeNull();
  if (!el) {
    throw new Error(`Expected ${label} to exist`);
  }
  return el;
}

describe('PipelineReviewTabComponent', () => {
  let fixture: ComponentFixture<PipelineReviewTabComponent>;
  let component: PipelineReviewTabComponent;

  const root = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getPanels = (): HTMLElement[] =>
    Array.from(root().querySelectorAll<HTMLElement>('z-panel'));

  const getBadges = (container: ParentNode): HTMLElement[] =>
    Array.from(container.querySelectorAll<HTMLElement>('z-badge'));

  const findBadge = (container: ParentNode, text: string): HTMLElement | undefined =>
    getBadges(container).find((badge) => normalizedText(badge) === text);

  const isNeutralBadge = (badge: HTMLElement | undefined): boolean =>
    Boolean(badge?.classList.contains('z-badge')) &&
    !badge?.classList.contains('z-badge--success') &&
    !badge?.classList.contains('z-badge--warning') &&
    !badge?.classList.contains('z-badge--danger') &&
    !badge?.classList.contains('z-badge--info');

  const getButtons = (container: ParentNode): HTMLButtonElement[] =>
    Array.from(container.querySelectorAll<HTMLButtonElement>('button'));

  const findButton = (container: ParentNode, text: string): HTMLButtonElement => {
    const match = getButtons(container).find((btn) => normalizedText(btn).includes(text));
    return requireEl(match, `button containing "${text}"`);
  };

  const render = (overrides: ReviewTabInputs = {}): void => {
    fixture.componentRef.setInput('run', overrides.run !== undefined ? overrides.run : null);
    fixture.componentRef.setInput('layers', overrides.layers ?? []);
    fixture.componentRef.setInput('configuredDeployLayers', overrides.configuredDeployLayers ?? []);
    fixture.componentRef.setInput(
      'reviewData',
      overrides.reviewData !== undefined ? overrides.reviewData : null,
    );
    fixture.componentRef.setInput('selectedPRLayerIds', overrides.selectedPRLayerIds ?? []);
    fixture.componentRef.setInput(
      'lastPRResults',
      overrides.lastPRResults !== undefined ? overrides.lastPRResults : null,
    );
    fixture.componentRef.setInput(
      'lastMergeResult',
      overrides.lastMergeResult !== undefined ? overrides.lastMergeResult : null,
    );
    fixture.componentRef.setInput(
      'lastDeployResult',
      overrides.lastDeployResult !== undefined ? overrides.lastDeployResult : null,
    );
    fixture.componentRef.setInput(
      'liveSnapshot',
      overrides.liveSnapshot !== undefined ? overrides.liveSnapshot : null,
    );
    fixture.componentRef.setInput('liveLayers', overrides.liveLayers ?? []);
    fixture.componentRef.setInput('eventAutomations', overrides.eventAutomations ?? []);
    fixture.componentRef.setInput('loadingReview', overrides.loadingReview ?? false);
    fixture.componentRef.setInput('mergingWorktrees', overrides.mergingWorktrees ?? false);
    fixture.componentRef.setInput('cleaningWorktrees', overrides.cleaningWorktrees ?? false);
    fixture.componentRef.setInput('previewingPRs', overrides.previewingPRs ?? false);
    fixture.componentRef.setInput('creatingPRs', overrides.creatingPRs ?? false);
    fixture.componentRef.setInput('deployingRun', overrides.deployingRun ?? false);
    fixture.componentRef.setInput('selectedDeployEnv', overrides.selectedDeployEnv ?? 'dev');
    fixture.componentRef.setInput('prTitlePrefix', overrides.prTitlePrefix ?? '');
    fixture.componentRef.setInput('prDraft', overrides.prDraft ?? false);
    fixture.componentRef.setInput('prAutoMergeWhenGreen', overrides.prAutoMergeWhenGreen ?? true);
    fixture.componentRef.setInput('prodReleaseTag', overrides.prodReleaseTag ?? '');
    fixture.detectChanges();
  };

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [PipelineReviewTabComponent],
      providers: [provideRouter([])],
    }).compileComponents();

    fixture = TestBed.createComponent(PipelineReviewTabComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    fixture.destroy();
  });

  describe('empty / no-review state', () => {
    it('renders info alert and default computed values when no run is selected', () => {
      render();

      const alert = requireEl(root().querySelector('z-alert'), 'empty-state alert');
      expect(alert.classList.contains('z-alert--info')).toBe(true);
      expect(normalizedText(alert.querySelector('.z-alert__title'))).toBe(
        'Noch kein Pipeline-Run ausgewählt',
      );
      expect(normalizedText(alert.querySelector('.z-alert__body'))).toContain(
        'Live-Pipeline-View',
      );
      expect(getPanels()).toHaveLength(0);

      expect(component.revStats()).toBeNull();
      expect(component.revWt()).toBeNull();
      expect(component.partialSuccess()).toBe(false);
      expect(component.runCost()).toBe(0);
      expect(component.hasConfiguredDeployLayers()).toBe(false);
      expect(component.doneChangedReviewLayersCount()).toBe(0);
      expect(component.canCreateOrPreviewPRs()).toBe(true);
      expect(component.prActionTargetCount()).toBe(0);
      expect(component.primaryProdLayerId()).toBe('');
    });

    it('renders only the main review panel when a run is selected without review data', () => {
      render({
        run: makeRun({ id: 'run-empty', status: 'DONE', runCostUsd: 0.085 }),
        reviewData: null,
      });

      expect(getPanels()).toHaveLength(1);
      expect(normalizedText(root().querySelector('.z-panel__title'))).toBe(
        'Cross-Repo Review-Center — run-empty',
      );
      expect(root().querySelector('.pipe-pr-selection-bar')).toBeNull();
      expect(findBadge(root(), 'Keine Worktree-Änderungen')).toBeDefined();
      expect(normalizedText(root().querySelector('.pipe-run-summary'))).toContain(
        'Gesamtkosten: $0.0850',
      );
      expect(component.canCreateOrPreviewPRs()).toBe(true);
      expect(component.prActionTargetCount()).toBe(0);
      expect(findButton(root(), 'Verknüpfte PRs / MRs erstellen').textContent).toContain(
        '(0 Repos)',
      );
    });
  });

  describe('run summary, worktree badges, and partial-success callout', () => {
    it('renders summary status badges, live snapshot cost, and review worktree counts', () => {
      const run = makeRun({
        id: 'run-1',
        status: 'AWAITING_APPROVAL',
        runCostUsd: 0.1,
        layerOrder: ['backend', 'frontend', 'worker'],
        layers: {
          backend: makeLayerExec({ layerId: 'backend', status: 'DONE' }),
          frontend: makeLayerExec({ layerId: 'frontend', status: 'FAILED_HOOK' }),
          worker: makeLayerExec({ layerId: 'worker', status: 'AWAITING_APPROVAL' }),
        },
      });

      render({
        run,
        reviewData: makeReview({ runId: 'run-1', changedRepos: 2 }),
        selectedPRLayerIds: ['backend'],
        liveSnapshot: makeLiveSnapshot({ runId: 'run-1', runCostUsd: 0.425 }),
      });

      const summary = requireEl(root().querySelector('.pipe-run-summary'), 'run summary');
      expect(findBadge(summary, 'AWAITING_APPROVAL')?.classList.contains('z-badge--warning')).toBe(
        true,
      );
      expect(findBadge(summary, '1/3 DONE')?.classList.contains('z-badge--info')).toBe(true);
      expect(findBadge(summary, '1 FAILED_HOOK')?.classList.contains('z-badge--danger')).toBe(true);
      expect(findBadge(summary, '1 AWAITING_APPROVAL')?.classList.contains('z-badge--warning')).toBe(
        true,
      );
      expect(
        findBadge(summary, 'Worktree-Änderungen: 2 Repo(s) · 3 Datei(en)')?.classList.contains(
          'z-badge--warning',
        ),
      ).toBe(true);
      expect(normalizedText(summary)).toContain('Gesamtkosten: $0.4250');

      const callout = requireEl(root().querySelector('.pipe-partial-callout'), 'partial callout');
      expect(normalizedText(callout)).toContain('Teil-Übernahme');
      expect(normalizedText(callout)).toContain('1/3 Layer');
      expect(normalizedText(callout)).toContain('1 Layer fehlgeschlagen');
    });

    it('renders FAILED label for mixed failures, open-layer partial callout, and liveLayers fallback', () => {
      const mixedRun = makeRun({
        id: 'run-mixed',
        layerOrder: ['backend', 'frontend'],
        layers: {
          backend: makeLayerExec({ layerId: 'backend', status: 'FAILED' }),
          frontend: makeLayerExec({ layerId: 'frontend', status: 'FAILED_HOOK' }),
        },
      });
      render({
        run: mixedRun,
        liveLayers: [
          makeLiveLayer({
            layerId: 'backend',
            changedFiles: [
              { status: 'M', path: 'a.go' },
              { status: 'A', path: 'b.go' },
            ],
          }),
        ],
      });

      const mixedSummary = requireEl(root().querySelector('.pipe-run-summary'), 'mixed summary');
      expect(findBadge(mixedSummary, '2 FAILED')?.classList.contains('z-badge--danger')).toBe(true);
      expect(root().querySelector('.pipe-partial-callout')).toBeNull();
      expect(
        findBadge(mixedSummary, 'Worktree-Änderungen: 1 Repo(s) · 2 Datei(en)'),
      ).toBeDefined();

      // Open (blocked) layer without failed layers uses alternate callout copy and omits file count when 0.
      const blockedRun = makeRun({
        id: 'run-open',
        status: 'BLOCKED',
        layerOrder: ['backend', 'frontend'],
        layers: {
          backend: makeLayerExec({ layerId: 'backend', status: 'DONE' }),
          frontend: makeLayerExec({ layerId: 'frontend', status: 'BLOCKED' }),
        },
      });
      render({
        run: blockedRun,
        reviewData: makeReview({ runId: 'run-open', changedRepos: 1, layers: [] }),
      });

      expect(
        findBadge(root().querySelector('.pipe-run-summary')!, 'Worktree-Änderungen: 1 Repo(s)'),
      ).toBeDefined();
      expect(normalizedText(root().querySelector('.pipe-partial-callout'))).toContain(
        'weitere Layer noch offen',
      );
    });
  });

  describe('populated diffs and review layer panels', () => {
    it('renders layer panels with badges, costs, worktree paths, PR links, and diffs', () => {
      const run = makeRun({
        id: 'run-1',
        layers: {
          backend: makeLayerExec({ layerId: 'backend', status: 'DONE', costUsd: 0.04 }),
          frontend: makeLayerExec({ layerId: 'frontend', status: 'FAILED', costUsd: 0 }),
          docs: makeLayerExec({ layerId: 'docs', status: 'SKIPPED', costUsd: 0 }),
          infra: makeLayerExec({ layerId: 'infra', status: 'FAILED_HOOK', costUsd: 0 }),
        },
      });
      const review = makeReview({
        runId: 'run-1',
        changedRepos: 3,
        layers: [
          makeReviewLayer({
            layerId: 'backend',
            layerName: 'Backend',
            role: 'api',
            branch: 'feat/api',
            usingWorktree: true,
            workDir: '/wt/backend',
            prUrl: 'https://github.com/zenit/backend/pull/10',
            diffStat: '2 files changed',
            diff: '+const ok = true;',
          }),
          makeReviewLayer({
            layerId: 'frontend',
            layerName: 'Frontend',
            role: '',
            branch: 'feat/ui',
            usingWorktree: false,
            repoPath: '/repo/frontend',
            workDir: '/repo/frontend',
            hasChanges: true,
            changedFiles: [{ status: 'M', path: 'app.ts' }],
            commitCount: 1,
            diffStat: undefined,
            diff: undefined,
            error: 'git diff failed',
            prUrl: 'https://gitlab.example.com/zenit/frontend/-/merge_requests/7',
          }),
          makeReviewLayer({
            layerId: 'docs',
            layerName: 'Docs',
            role: 'docs',
            branch: '',
            usingWorktree: false,
            hasChanges: false,
            changedFiles: [],
            commitCount: 0,
            diffStat: undefined,
            diff: undefined,
          }),
          makeReviewLayer({
            layerId: 'infra',
            layerName: 'Infra',
            role: 'ops',
            hasChanges: true,
            changedFiles: [{ status: 'M', path: 'main.tf' }],
            commitCount: 1,
          }),
        ],
      });

      render({
        run,
        reviewData: review,
        selectedPRLayerIds: ['backend'],
        liveSnapshot: makeLiveSnapshot({
          runId: 'run-1',
          layers: [makeLiveLayer({ layerId: 'backend', costUsd: 0.12 })],
        }),
      });

      const panels = getPanels();
      expect(panels).toHaveLength(5);

      // Backend panel (DONE, live cost overrides exec cost, worktree, GitHub PR link, diffStat + diff)
      const backendPanel = panels[1];
      expect(normalizedText(backendPanel.querySelector('.z-panel__title'))).toBe('Backend (api)');
      expect(findBadge(backendPanel, 'DONE')?.classList.contains('z-badge--success')).toBe(true);
      expect(findBadge(backendPanel, '$0.1200')).toBeDefined();
      expect(findBadge(backendPanel, 'feat/api')?.classList.contains('z-badge--info')).toBe(true);
      expect(findBadge(backendPanel, 'Worktree')?.classList.contains('z-badge--success')).toBe(
        true,
      );
      expect(
        findBadge(backendPanel, '2 Dateien · 2 Commits')?.classList.contains('z-badge--warning'),
      ).toBe(true);
      expect(normalizedText(backendPanel)).toContain('Repo: /repo/backend · Worktree: /wt/backend');
      const ghLink = requireEl(
        backendPanel.querySelector<HTMLAnchorElement>('a[zBtn]'),
        'GitHub PR link',
      );
      expect(ghLink.getAttribute('href')).toBe('https://github.com/zenit/backend/pull/10');
      expect(ghLink.getAttribute('target')).toBe('_blank');
      expect(ghLink.getAttribute('rel')).toBe('noopener noreferrer');
      expect(normalizedText(ghLink)).toBe('PR auf GitHub ↗');
      const preBlocks = Array.from(backendPanel.querySelectorAll('pre'));
      expect(preBlocks.map((p) => p.textContent)).toEqual(['2 files changed', '+const ok = true;']);

      // Frontend panel (FAILED unselected -> partial hint, role falls back to layerId, no worktree suffix, error, GitLab MR)
      const frontendPanel = panels[2];
      expect(normalizedText(frontendPanel.querySelector('.z-panel__title'))).toBe(
        'Frontend (frontend)',
      );
      expect(findBadge(frontendPanel, 'FAILED')?.classList.contains('z-badge--danger')).toBe(true);
      expect(findBadge(frontendPanel, 'Worktree')).toBeUndefined();
      expect(normalizedText(frontendPanel)).not.toContain('Worktree:');
      expect(normalizedText(frontendPanel)).toContain(
        'standardmäßig für Teil-Übernahme abgewählt',
      );
      expect(normalizedText(frontendPanel)).toContain('git diff failed');
      expect(frontendPanel.querySelectorAll('pre')).toHaveLength(0);
      const glLink = requireEl(
        frontendPanel.querySelector<HTMLAnchorElement>('a[zBtn]'),
        'GitLab MR link',
      );
      expect(normalizedText(glLink)).toBe('MR auf GitLab ↗');

      // Docs panel (no changes, no checkbox, no cost badge)
      const docsPanel = panels[3];
      expect(isNeutralBadge(findBadge(docsPanel, 'Keine Änderungen'))).toBe(true);
      expect(docsPanel.querySelector('z-checkbox')).toBeNull();
      expect(normalizedText(docsPanel)).toContain(
        'In diesem Repository wurden bisher keine Änderungen vorgenommen.',
      );

      // Infra panel (FAILED_HOOK unselected -> partial hint shown)
      const infraPanel = panels[4];
      expect(normalizedText(infraPanel)).toContain('Status FAILED_HOOK');
      expect(normalizedText(infraPanel)).toContain('standardmäßig für Teil-Übernahme abgewählt');

      // Selecting frontend hides its partial hint.
      render({
        run,
        reviewData: review,
        selectedPRLayerIds: ['backend', 'frontend'],
      });
      expect(normalizedText(getPanels()[2])).not.toContain(
        'standardmäßig für Teil-Übernahme abgewählt',
      );
    });
  });

  describe('PR selection toggles and model bindings', () => {
    it('renders PR selection bar, emits bulk selection events, and toggles individual layer checkboxes', () => {
      const selectDoneSpy = vi.fn();
      const selectAllSpy = vi.fn();
      const clearSpy = vi.fn();
      const toggleSpy = vi.fn();
      component.selectDonePRLayers.subscribe(selectDoneSpy);
      component.selectAllPRLayers.subscribe(selectAllSpy);
      component.clearPRLayers.subscribe(clearSpy);
      component.togglePRLayer.subscribe(toggleSpy);

      const run = makeRun({
        id: 'run-1',
        layers: {
          backend: makeLayerExec({ layerId: 'backend', status: 'DONE' }),
          frontend: makeLayerExec({ layerId: 'frontend', status: 'FAILED' }),
        },
      });
      render({
        run,
        reviewData: makeReview({ runId: 'run-1', changedRepos: 2 }),
        selectedPRLayerIds: ['backend'],
      });

      const bar = requireEl(root().querySelector('.pipe-pr-selection-bar'), 'PR selection bar');
      expect(normalizedText(bar)).toContain('Auswahl für PRs/MRs: 1 / 2 geänderte Repo(s)');

      findButton(bar, 'Nur DONE auswählen (1)').click();
      findButton(bar, 'Alle geänderten (2)').click();
      findButton(bar, 'Keine').click();
      expect(selectDoneSpy).toHaveBeenCalledTimes(1);
      expect(selectAllSpy).toHaveBeenCalledTimes(1);
      expect(clearSpy).toHaveBeenCalledTimes(1);

      const backendCheckbox = requireEl(
        root().querySelector<HTMLInputElement>(
          'z-checkbox input[type="checkbox"][aria-label="Layer Backend für PR/MR auswählen"]',
        ),
        'backend PR checkbox',
      );
      const frontendCheckbox = requireEl(
        root().querySelector<HTMLInputElement>(
          'z-checkbox input[type="checkbox"][aria-label="Layer Frontend für PR/MR auswählen"]',
        ),
        'frontend PR checkbox',
      );
      expect(backendCheckbox.checked).toBe(true);
      expect(frontendCheckbox.checked).toBe(false);

      backendCheckbox.click();
      frontendCheckbox.click();
      expect(toggleSpy).toHaveBeenNthCalledWith(1, { layerId: 'backend', checked: false });
      expect(toggleSpy).toHaveBeenNthCalledWith(2, { layerId: 'frontend', checked: true });
    });

    it('hides Nur DONE button when no changed review layers are DONE and guards PR buttons on empty selection', () => {
      const previewSpy = vi.fn();
      const createSpy = vi.fn();
      component.previewPRs.subscribe(previewSpy);
      component.createPRs.subscribe(createSpy);

      const run = makeRun({
        id: 'run-1',
        layers: {
          backend: makeLayerExec({ layerId: 'backend', status: 'FAILED' }),
          frontend: makeLayerExec({ layerId: 'frontend', status: 'FAILED' }),
        },
      });
      render({
        run,
        reviewData: makeReview({ runId: 'run-1', changedRepos: 2 }),
        selectedPRLayerIds: [],
      });

      expect(component.doneChangedReviewLayersCount()).toBe(0);
      expect(component.canCreateOrPreviewPRs()).toBe(false);
      expect(component.prActionTargetCount()).toBe(0);
      const bar = requireEl(root().querySelector('.pipe-pr-selection-bar'), 'PR selection bar');
      expect(normalizedText(bar)).not.toContain('Nur DONE auswählen');

      const previewBtn = findButton(root(), 'PR-Vorschau (Dry-Run)');
      const createBtn = findButton(root(), 'Verknüpfte PRs / MRs erstellen');
      expect(previewBtn.disabled).toBe(true);
      expect(createBtn.disabled).toBe(true);
      expect(normalizedText(createBtn)).toContain('(0 Repos)');

      previewBtn.click();
      createBtn.click();
      expect(previewSpy).not.toHaveBeenCalled();
      expect(createSpy).not.toHaveBeenCalled();

      // Mismatched reviewData runId allows PR actions and falls back target count to changedRepos.
      render({
        run: makeRun({ id: 'run-other' }),
        reviewData: makeReview({ runId: 'run-1', changedRepos: 2 }),
        selectedPRLayerIds: [],
      });
      expect(component.canCreateOrPreviewPRs()).toBe(true);
      expect(component.prActionTargetCount()).toBe(2);
      expect(findButton(root(), 'PR-Vorschau (Dry-Run)').disabled).toBe(false);
      expect(findButton(root(), 'Verknüpfte PRs / MRs erstellen').textContent).toContain(
        '(2 Repos)',
      );
    });

    it('updates prTitlePrefix, prDraft, prAutoMergeWhenGreen, and prodReleaseTag models via DOM events', async () => {
      const prefixChanges: string[] = [];
      const draftChanges: boolean[] = [];
      const autoMergeChanges: boolean[] = [];
      const tagChanges: string[] = [];
      component.prTitlePrefix.subscribe((v: string) => prefixChanges.push(v));
      component.prDraft.subscribe((v: boolean) => draftChanges.push(v));
      component.prAutoMergeWhenGreen.subscribe((v: boolean) => autoMergeChanges.push(v));
      component.prodReleaseTag.subscribe((v: string) => tagChanges.push(v));

      const ciLayer = makeLayer({ id: 'docs', name: 'Docs', deployMode: 'gitlab-ci' });
      const sshLayer = makeLayer({ id: 'api', name: 'API', deployMode: 'ssh' });
      const prodLayer = makeLayer({
        id: 'web',
        name: 'Web',
        deployMode: 'gitlab-ci',
        deployProfiles: [{ environment: 'PROD', mode: 'gitlab-ci' }],
      });

      render({
        run: makeRun({ id: 'run-1' }),
        configuredDeployLayers: [ciLayer, sshLayer, prodLayer],
        prDraft: false,
        prAutoMergeWhenGreen: true,
      });
      await fixture.whenStable();

      const prefixInput = requireEl(
        root().querySelector<HTMLInputElement>('#pr-prefix'),
        'pr-prefix input',
      );
      prefixInput.value = 'feat(core):';
      prefixInput.dispatchEvent(new Event('input'));

      const tagInput = requireEl(
        root().querySelector<HTMLInputElement>('#pipe-prod-release-tag'),
        'prod release tag input',
      );
      tagInput.value = '  v1.4.0-rc.1  ';
      tagInput.dispatchEvent(new Event('input'));

      const draftToggle = requireEl(
        root().querySelector<HTMLInputElement>(
          'z-toggle input[role="switch"][aria-label="Als Draft-PR erstellen"]',
        ),
        'draft toggle',
      );
      const autoMergeToggle = requireEl(
        root().querySelector<HTMLInputElement>(
          'z-toggle input[role="switch"][aria-label="Auto-Merge aktivieren wenn CI grün ist"]',
        ),
        'auto-merge toggle',
      );
      expect(draftToggle.checked).toBe(false);
      expect(autoMergeToggle.checked).toBe(true);

      draftToggle.click();
      autoMergeToggle.click();
      fixture.detectChanges();

      expect(component.prTitlePrefix()).toBe('feat(core):');
      expect(component.prodReleaseTag()).toBe('  v1.4.0-rc.1  ');
      expect(component.prDraft()).toBe(true);
      expect(component.prAutoMergeWhenGreen()).toBe(false);
      expect(prefixChanges).toEqual(['feat(core):']);
      expect(tagChanges).toEqual(['  v1.4.0-rc.1  ']);
      expect(draftChanges).toEqual([true]);
      expect(autoMergeChanges).toEqual([false]);

      // Release-Studio link picks the prod-profile layer and trims the tag query parameter.
      expect(component.primaryProdLayerId()).toBe('web');
      const releaseLink = requireEl(
        Array.from(root().querySelectorAll<HTMLAnchorElement>('a[zBtn]')).find((a) =>
          normalizedText(a).includes('Release-Studio'),
        ),
        'Release-Studio link',
      );
      const parsed = new URL(releaseLink.getAttribute('href') ?? '', 'http://localhost');
      expect(parsed.pathname).toBe('/releases');
      expect(parsed.searchParams.get('layerId')).toBe('web');
      expect(parsed.searchParams.get('tag')).toBe('v1.4.0-rc.1');
    });

    it('falls back primaryProdLayerId from prod profile to ssh layer and then first layer', () => {
      render({
        run: makeRun(),
        configuredDeployLayers: [
          makeLayer({ id: 'ci', deployMode: 'gitlab-ci' }),
          makeLayer({ id: 'ssh-api', deployMode: 'ssh' }),
        ],
      });
      expect(component.primaryProdLayerId()).toBe('ssh-api');

      render({
        run: makeRun(),
        configuredDeployLayers: [makeLayer({ id: 'only-ci', deployMode: 'gitlab-ci' })],
      });
      expect(component.primaryProdLayerId()).toBe('only-ci');
    });
  });

  describe('merge, cleanup, PR, deploy, and release outputs', () => {
    it('emits header, PR, flow, env switcher, and per-layer deploy/release outputs', () => {
      const reloadSpy = vi.fn();
      const mergeSpy = vi.fn();
      const cleanupSpy = vi.fn();
      const previewSpy = vi.fn();
      const createSpy = vi.fn();
      const envSpy = vi.fn();
      const deployEvents: PipelineDeployActionEvent[] = [];
      const releaseEvents: Array<{ runId: string; dryRun: boolean }> = [];

      component.reloadReview.subscribe(reloadSpy);
      component.mergeWorktrees.subscribe(mergeSpy);
      component.cleanupWorktrees.subscribe(cleanupSpy);
      component.previewPRs.subscribe(previewSpy);
      component.createPRs.subscribe(createSpy);
      component.deployEnvChange.subscribe(envSpy);
      component.deployRun.subscribe((ev: PipelineDeployActionEvent) => deployEvents.push(ev));
      component.prodRelease.subscribe((ev: { runId: string; dryRun: boolean }) =>
        releaseEvents.push(ev),
      );

      const sshLayer = makeLayer({
        id: 'api',
        name: 'API',
        deployMode: 'ssh',
        deployAfterMerge: true,
        targetBranch: 'main',
        deployTarget: 'prod-01',
      });
      const ciLayer = makeLayer({
        id: 'web',
        name: 'Web',
        deployMode: 'gitlab-ci',
        deployAfterMerge: false,
      });

      render({
        run: makeRun({ id: 'run-42', status: 'DONE' }),
        configuredDeployLayers: [sshLayer, ciLayer],
        selectedDeployEnv: 'staging',
        reviewData: makeReview({ runId: 'run-42', changedRepos: 1 }),
        selectedPRLayerIds: ['backend'],
      });

      const header = requireEl(root().querySelector('.z-panel__header'), 'main panel header');
      findButton(header, 'Diffs aktualisieren').click();
      findButton(header, 'Lokal mergen').click();
      findButton(header, 'Worktrees aufräumen').click();
      expect(reloadSpy).toHaveBeenCalledWith('run-42');
      expect(mergeSpy).toHaveBeenCalledWith('run-42');
      expect(cleanupSpy).toHaveBeenCalledWith('run-42');

      const formRow = requireEl(root().querySelector('.ops-form-row'), 'action form row');
      findButton(formRow, 'PR-Vorschau (Dry-Run)').click();
      findButton(formRow, 'Verknüpfte PRs / MRs erstellen').click();
      findButton(formRow, 'Deploy Dry-Run').click();
      findButton(formRow, 'Alle deployen').click();
      expect(previewSpy).toHaveBeenCalledWith('run-42');
      expect(createSpy).toHaveBeenCalledWith('run-42');

      const flowNodes = Array.from(root().querySelectorAll<HTMLElement>('.pipe-flow-node'));
      expect(flowNodes).toHaveLength(4);
      findButton(flowNodes[2], 'Dry-Run').click();
      findButton(flowNodes[2], 'Dev Deploy').click();
      findButton(flowNodes[3], 'Dry-Run').click();
      findButton(flowNodes[3], 'Prod-Release').click();
      expect(releaseEvents).toEqual([
        { runId: 'run-42', dryRun: true },
        { runId: 'run-42', dryRun: false },
      ]);

      const envBtns = ['dev', 'staging', 'prod'].map((env) =>
        requireEl(
          getButtons(root()).find((btn) => normalizedText(btn) === env),
          `env button ${env}`,
        ),
      );
      expect(envBtns[0].classList.contains('z-btn--ghost')).toBe(true);
      expect(envBtns[1].classList.contains('z-btn--secondary')).toBe(true);
      expect(envBtns[2].classList.contains('z-btn--ghost')).toBe(true);
      envBtns[2].click();
      expect(envSpy).toHaveBeenCalledWith('prod');

      const cards = Array.from(root().querySelectorAll<HTMLElement>('.pipe-deploy-card'));
      expect(cards).toHaveLength(2);
      findButton(cards[0], 'Dry-Run').click();
      findButton(cards[0], 'Sofort deployen').click();
      findButton(cards[0], 'Deploy').click();

      // gitlab-ci layer omits "Sofort deployen" and sets asyncMode to false.
      expect(normalizedText(cards[1])).not.toContain('Sofort deployen');
      findButton(cards[1], 'Dry-Run').click();
      findButton(cards[1], 'Deploy').click();

      expect(deployEvents).toEqual([
        { runId: 'run-42', dryRun: true },
        { runId: 'run-42' },
        { runId: 'run-42', dryRun: true, environment: 'dev' },
        { runId: 'run-42', skipWaitForMerge: true, environment: 'dev' },
        { runId: 'run-42', layerIds: ['api'], dryRun: true },
        { runId: 'run-42', layerIds: ['api'], skipWaitForMerge: true },
        { runId: 'run-42', layerIds: ['api'], asyncMode: true },
        { runId: 'run-42', layerIds: ['web'], dryRun: true },
        { runId: 'run-42', layerIds: ['web'], asyncMode: false },
      ]);
    });

    it('hides deploy action buttons, flow canvas, and deploy grid when no deploy layers are configured', () => {
      render({
        run: makeRun({ id: 'run-no-deploy' }),
        configuredDeployLayers: [],
      });

      expect(normalizedText(root())).not.toContain('Deploy Dry-Run');
      expect(normalizedText(root())).not.toContain('Alle deployen');
      expect(root().querySelector('.pipe-flow-canvas')).toBeNull();
      expect(root().querySelector('.pipe-deploy-grid')).toBeNull();
    });
  });

  describe('deploy cards, automations, merge results, and PR results', () => {
    it('renders event automations, live/persisted deploy status precedence, and deploy log disclosure', () => {
      const run = makeRun({
        id: 'run-1',
        layers: {
          api: makeLayerExec({
            layerId: 'api',
            prUrl: 'https://github.com/zenit/api/pull/99',
          }),
          web: makeLayerExec({ layerId: 'web' }),
        },
        deployResults: [
          makeDeployResult({
            layerId: 'api',
            environment: 'dev',
            status: 'failed',
            error: 'stale persisted failure',
          }),
          makeDeployResult({
            layerId: 'web',
            environment: 'prod',
            status: 'ci_triggered',
            message: 'Pipeline gestartet',
          }),
        ],
      });

      const apiLayer = makeLayer({
        id: 'api',
        name: 'API',
        deployMode: 'ssh',
        targetBranch: 'main',
        deployTarget: 'host-01',
        deployCommand: 'docker compose up -d',
        deployHealthCheckUrl: 'https://api.internal/health',
        deployRollbackCommand: 'docker compose rollback',
        autoMergeWhenGreen: true,
      });
      const webLayer = makeLayer({
        id: 'web',
        name: 'Web',
        deployMode: 'gitlab-ci',
      });
      const runningLayer = makeLayer({
        id: 'worker',
        name: 'Worker',
        deployMode: 'ssh',
      });

      render({
        run,
        configuredDeployLayers: [apiLayer, webLayer, runningLayer],
        selectedDeployEnv: 'dev',
        eventAutomations: [
          makeTask({ id: 't-ok', triggerEvent: 'pipeline.completed', name: 'Slack', lastStatus: 'ok' }),
          makeTask({ id: 't-err', triggerEvent: 'deploy.failed', name: 'Pager', lastStatus: 'error' }),
          makeTask({ id: 't-run', triggerEvent: 'deploy.succeeded', name: 'Smoke', lastStatus: 'running' }),
        ],
        lastDeployResult: makeDeployResponse({
          runId: 'run-1',
          results: [
            makeDeployResult({
              layerId: 'api',
              environment: 'dev',
              status: 'deployed',
              cleanupDone: true,
              message: 'Live deployed',
              command: 'make deploy',
              preCommandOutput: 'pre ok',
              stdout: 'service healthy',
              healthCheckStatus: 'passed',
              healthCheckOutput: '200 OK',
              rollbackStatus: 'rolled_back',
              rollbackOutput: 'not needed',
            }),
            makeDeployResult({
              layerId: 'worker',
              environment: 'dev',
              status: 'running',
              phase: 'deploying_ssh',
              message: 'SSH läuft',
            }),
          ],
        }),
      });

      // Flow node badges reflect live dev deploy and persisted prod release.
      const flowNodes = Array.from(root().querySelectorAll<HTMLElement>('.pipe-flow-node'));
      expect(flowNodes[2].classList.contains('pipe-flow-node--done')).toBe(true);
      expect(findBadge(flowNodes[2], 'Deployed')?.classList.contains('z-badge--success')).toBe(
        true,
      );
      expect(findBadge(flowNodes[3], 'Released')?.classList.contains('z-badge--success')).toBe(
        true,
      );

      // Event automations strip.
      const strip = requireEl(root().querySelector('.pipe-auto-strip'), 'event automation strip');
      expect(findBadge(strip, 'pipeline.completed → Slack · OK')?.classList.contains('z-badge--success')).toBe(true);
      expect(findBadge(strip, 'deploy.failed → Pager · Fehler')?.classList.contains('z-badge--danger')).toBe(true);
      expect(findBadge(strip, 'deploy.succeeded → Smoke')?.classList.contains('z-badge--info')).toBe(true);
      expect(strip.querySelector('a[zBtn]')?.getAttribute('href')).toBe('/automations');

      // Deploy cards: live result overrides persisted dev failure for api.
      const cards = Array.from(root().querySelectorAll<HTMLElement>('.pipe-deploy-card'));
      expect(cards[0].classList.contains('pipe-deploy-card--ok')).toBe(true);
      expect(findBadge(cards[0], 'Auto-Merge')?.classList.contains('z-badge--success')).toBe(true);
      expect(findBadge(cards[0], 'deployed')?.classList.contains('z-badge--success')).toBe(true);
      expect(isNeutralBadge(findBadge(cards[0], 'Cleanup OK'))).toBe(true);
      expect(normalizedText(cards[0])).toContain('Ziel-Branch: main');
      expect(normalizedText(cards[0])).toContain('Server: host-01');
      expect(normalizedText(cards[0])).toContain('Cmd: docker compose up -d');
      expect(normalizedText(cards[0])).toContain('Health: https://api.internal/health');
      expect(normalizedText(cards[0])).toContain('Auto-Rollback');
      expect(normalizedText(cards[0])).toContain('Live deployed');
      expect(normalizedText(cards[0])).toContain('2.5 s');
      expect(cards[0].querySelector('a[zBtn]')?.getAttribute('href')).toBe(
        'https://github.com/zenit/api/pull/99',
      );
      expect(normalizedText(cards[0].querySelector('z-disclosure summary > small'))).toBe(
        'Health OK',
      );
      expect(normalizedText(cards[0].querySelector('z-disclosure'))).toContain('$ make deploy');
      expect(normalizedText(cards[0].querySelector('z-disclosure'))).toContain('service healthy');
      expect(normalizedText(cards[0].querySelector('z-disclosure'))).toContain(
        'Health-Check (passed): 200 OK',
      );
      expect(normalizedText(cards[0].querySelector('z-disclosure'))).toContain(
        'Rollback (rolled_back): not needed',
      );

      // Web has no dev result -> falls back to CI styling & label, no disclosure.
      expect(cards[1].classList.contains('pipe-deploy-card--ci')).toBe(true);
      expect(findBadge(cards[1], 'GitLab CI')?.classList.contains('z-badge--info')).toBe(true);
      expect(normalizedText(cards[1])).toContain('Merge & Deploy über CI');
      expect(cards[1].querySelector('z-disclosure')).toBeNull();

      // Worker shows running phase label.
      expect(findBadge(cards[2], 'SSH-Deploy')?.classList.contains('z-badge--info')).toBe(true);

      // Mismatched lastDeployResult runId falls back to persisted run.deployResults.
      render({
        run,
        configuredDeployLayers: [apiLayer],
        selectedDeployEnv: 'dev',
        lastDeployResult: makeDeployResponse({
          runId: 'other-run',
          results: [makeDeployResult({ layerId: 'api', status: 'deployed' })],
        }),
      });
      const fallbackCard = requireEl(root().querySelector('.pipe-deploy-card'), 'fallback card');
      expect(fallbackCard.classList.contains('pipe-deploy-card--fail')).toBe(true);
      expect(findBadge(fallbackCard, 'failed')?.classList.contains('z-badge--danger')).toBe(true);
      expect(normalizedText(fallbackCard)).toContain('Fehler: stale persisted failure');
      expect(component.hasDeployedEnv(run, 'prod')).toBe(true);
      expect(component.hasDeployedEnv(run, 'staging')).toBe(false);
    });

    it('renders merge results with success and warning states', () => {
      render({
        run: makeRun(),
        lastMergeResult: makeMergeResponse({
          results: [
            makeMergeLayerResult({
              layerId: 'backend',
              layerName: 'Backend',
              sourceBranch: 'feat/a',
              targetBranch: 'develop',
              merged: true,
              commitSha: '1234567890abcdef',
              message: 'Merged cleanly',
            }),
          ],
        }),
      });

      const okAlert = requireEl(root().querySelector('z-alert'), 'merge success alert');
      expect(okAlert.classList.contains('z-alert--success')).toBe(true);
      expect(normalizedText(okAlert.querySelector('.z-alert__title'))).toBe(
        'Lokales Merge-Ergebnis (--no-ff)',
      );
      expect(findBadge(okAlert, 'Backend')?.classList.contains('z-badge--success')).toBe(true);
      expect(normalizedText(okAlert)).toContain('feat/a → develop');
      expect(normalizedText(okAlert)).toContain('12345678');
      expect(normalizedText(okAlert)).toContain('Merged cleanly');

      render({
        run: makeRun(),
        lastMergeResult: makeMergeResponse({
          results: [
            makeMergeLayerResult({
              layerId: 'backend',
              merged: false,
              error: 'merge conflict',
            }),
            makeMergeLayerResult({
              layerId: 'frontend',
              layerName: 'Frontend',
              merged: false,
              skipped: true,
              message: 'No commits',
            }),
          ],
        }),
      });

      const warnAlert = requireEl(root().querySelector('z-alert'), 'merge warning alert');
      expect(warnAlert.classList.contains('z-alert--warning')).toBe(true);
      expect(findBadge(warnAlert, 'Backend')?.classList.contains('z-badge--danger')).toBe(true);
      expect(normalizedText(warnAlert)).toContain('merge conflict');
      expect(isNeutralBadge(findBadge(warnAlert, 'Frontend'))).toBe(true);
    });

    it('renders PR dry-run previews, empty dry-run state, and created PR results', () => {
      render({
        run: makeRun(),
        lastPRResults: makePRResults({
          dryRun: true,
          preview: [makePRPreview()],
          results: [
            makePRResult({
              layerId: 'docs',
              created: false,
              skipped: true,
              url: undefined,
              message: 'Keine Änderungen',
            }),
            makePRResult({
              layerId: 'infra',
              created: false,
              url: undefined,
              error: 'Auth fehlt',
            }),
          ],
        }),
      });

      const dryAlert = requireEl(root().querySelector('z-alert'), 'PR dry-run alert');
      expect(dryAlert.classList.contains('z-alert--info')).toBe(true);
      expect(normalizedText(dryAlert.querySelector('.z-alert__title'))).toContain('Dry-Run');
      expect(findBadge(dryAlert, 'Backend')?.classList.contains('z-badge--info')).toBe(true);
      expect(isNeutralBadge(findBadge(dryAlert, 'api'))).toBe(true);
      expect(findBadge(dryAlert, 'Draft')?.classList.contains('z-badge--warning')).toBe(true);
      expect(normalizedText(dryAlert)).toContain('feat/health → develop');
      expect(normalizedText(dryAlert)).toContain('2 Dateien · 2 Commits');
      expect(normalizedText(dryAlert)).toContain('feat(api): add health endpoint');
      expect(normalizedText(dryAlert.querySelector('z-disclosure summary > small'))).toBe(
        'feat: healthz',
      );
      expect(normalizedText(dryAlert.querySelector('z-disclosure'))).toContain(
        'Implements /healthz',
      );
      expect(isNeutralBadge(findBadge(dryAlert, 'docs'))).toBe(true);
      expect(normalizedText(dryAlert)).toContain('Keine Änderungen');
      expect(findBadge(dryAlert, 'infra')?.classList.contains('z-badge--danger')).toBe(true);
      expect(normalizedText(dryAlert)).toContain('Auth fehlt');

      // Empty dry-run fallback message.
      render({
        run: makeRun(),
        lastPRResults: makePRResults({ dryRun: true, preview: [], results: [] }),
      });
      expect(normalizedText(root().querySelector('z-alert'))).toContain(
        'Keine geänderten Repositories für Pull Requests gefunden.',
      );

      // Non-dry-run PR results alert.
      render({
        run: makeRun(),
        lastPRResults: makePRResults({
          dryRun: false,
          results: [
            makePRResult({
              layerId: 'backend',
              url: 'https://github.com/zenit/backend/pull/42',
            }),
            makePRResult({
              layerId: 'frontend',
              skipped: true,
              url: undefined,
              message: 'Übersprungen',
            }),
            makePRResult({
              layerId: 'worker',
              url: undefined,
              error: 'Push abgelehnt',
            }),
          ],
        }),
      });

      const liveAlert = requireEl(root().querySelector('z-alert'), 'PR result alert');
      expect(liveAlert.classList.contains('z-alert--success')).toBe(true);
      expect(findBadge(liveAlert, 'backend')?.classList.contains('z-badge--success')).toBe(true);
      expect(liveAlert.querySelector('a')?.getAttribute('href')).toBe(
        'https://github.com/zenit/backend/pull/42',
      );
      expect(isNeutralBadge(findBadge(liveAlert, 'frontend'))).toBe(true);
      expect(normalizedText(liveAlert)).toContain('Übersprungen');
      expect(findBadge(liveAlert, 'worker')?.classList.contains('z-badge--danger')).toBe(true);
      expect(normalizedText(liveAlert)).toContain('Push abgelehnt');
    });
  });

  describe('disabled and loading guards', () => {
    it.each(['RUNNING', 'AWAITING_APPROVAL', 'BLOCKED'] as const)(
      'disables Lokal mergen while run status is %s and only locks deploy buttons while RUNNING',
      (status) => {
        const mergeSpy = vi.fn();
        const deploySpy = vi.fn();
        const releaseSpy = vi.fn();
        component.mergeWorktrees.subscribe(mergeSpy);
        component.deployRun.subscribe(deploySpy);
        component.prodRelease.subscribe(releaseSpy);

        render({
          run: makeRun({ id: 'run-guard', status }),
          configuredDeployLayers: [
            makeLayer({ id: 'api', deployMode: 'ssh', deployAfterMerge: true }),
          ],
        });

        const mergeBtn = findButton(root(), 'Lokal mergen');
        expect(mergeBtn.disabled).toBe(true);
        mergeBtn.click();
        expect(mergeSpy).not.toHaveBeenCalled();

        const deployDryBtn = findButton(root(), 'Deploy Dry-Run');
        const deployAllBtn = findButton(root(), 'Alle deployen');
        const prodReleaseBtn = findButton(
          root().querySelectorAll('.pipe-flow-node')[3],
          'Prod-Release',
        );
        const cardInstantBtn = findButton(
          requireEl(root().querySelector('.pipe-deploy-card'), 'deploy card'),
          'Sofort deployen',
        );

        const expectDeployLocked = status === 'RUNNING';
        expect(deployDryBtn.disabled).toBe(expectDeployLocked);
        expect(deployAllBtn.disabled).toBe(expectDeployLocked);
        expect(prodReleaseBtn.disabled).toBe(expectDeployLocked);
        expect(cardInstantBtn.disabled).toBe(expectDeployLocked);

        deployDryBtn.click();
        prodReleaseBtn.click();
        expect(deploySpy).toHaveBeenCalledTimes(expectDeployLocked ? 0 : 1);
        expect(releaseSpy).toHaveBeenCalledTimes(expectDeployLocked ? 0 : 1);
      },
    );

    it('sets aria-busy, aria-disabled, and swallows clicks when loading flags are active', () => {
      const reloadSpy = vi.fn();
      const mergeSpy = vi.fn();
      const cleanupSpy = vi.fn();
      const previewSpy = vi.fn();
      const createSpy = vi.fn();
      const deploySpy = vi.fn();
      const releaseSpy = vi.fn();

      component.reloadReview.subscribe(reloadSpy);
      component.mergeWorktrees.subscribe(mergeSpy);
      component.cleanupWorktrees.subscribe(cleanupSpy);
      component.previewPRs.subscribe(previewSpy);
      component.createPRs.subscribe(createSpy);
      component.deployRun.subscribe(deploySpy);
      component.prodRelease.subscribe(releaseSpy);

      render({
        run: makeRun({ id: 'run-loading', status: 'DONE' }),
        configuredDeployLayers: [
          makeLayer({ id: 'api', deployMode: 'ssh', deployAfterMerge: true }),
        ],
        reviewData: makeReview({ runId: 'run-loading', changedRepos: 1 }),
        selectedPRLayerIds: ['backend'],
        loadingReview: true,
        mergingWorktrees: true,
        cleaningWorktrees: true,
        previewingPRs: true,
        creatingPRs: true,
        deployingRun: true,
      });

      const buttons = [
        findButton(root(), 'Diffs aktualisieren'),
        findButton(root(), 'Lokal mergen'),
        findButton(root(), 'Worktrees aufräumen'),
        findButton(root(), 'PR-Vorschau (Dry-Run)'),
        findButton(root(), 'Verknüpfte PRs / MRs erstellen'),
        findButton(root(), 'Deploy Dry-Run'),
        findButton(root(), 'Alle deployen'),
        findButton(root().querySelectorAll('.pipe-flow-node')[2], 'Dev Deploy'),
        findButton(root().querySelectorAll('.pipe-flow-node')[3], 'Prod-Release'),
        findButton(requireEl(root().querySelector('.pipe-deploy-card'), 'deploy card'), 'Deploy'),
      ];

      for (const btn of buttons) {
        expect(btn.getAttribute('aria-busy')).toBe('true');
        expect(btn.getAttribute('aria-disabled')).toBe('true');
        expect(btn.disabled).toBe(false);
        expect(btn.querySelector('z-spinner')).not.toBeNull();
        btn.click();
      }

      expect(reloadSpy).not.toHaveBeenCalled();
      expect(mergeSpy).not.toHaveBeenCalled();
      expect(cleanupSpy).not.toHaveBeenCalled();
      expect(previewSpy).not.toHaveBeenCalled();
      expect(createSpy).not.toHaveBeenCalled();
      expect(deploySpy).not.toHaveBeenCalled();
      expect(releaseSpy).not.toHaveBeenCalled();
    });

    it('lets native disabled win when both disabled and loading are true', () => {
      render({
        run: makeRun({ id: 'run-both', status: 'RUNNING' }),
        configuredDeployLayers: [makeLayer({ id: 'api', deployMode: 'ssh' })],
        mergingWorktrees: true,
        deployingRun: true,
      });

      const mergeBtn = findButton(root(), 'Lokal mergen');
      const deployBtn = findButton(root(), 'Alle deployen');
      for (const btn of [mergeBtn, deployBtn]) {
        expect(btn.disabled).toBe(true);
        expect(btn.getAttribute('aria-busy')).toBe('true');
        expect(btn.getAttribute('aria-disabled')).toBeNull();
      }
    });
  });
});
