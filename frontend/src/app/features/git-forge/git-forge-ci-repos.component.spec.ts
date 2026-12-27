import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type {
  DetectedForgeRepo,
  ForgeCIJob,
  ForgeCIJobLog,
  ForgeCIPipeline,
  ForgeCloneResult,
  ForgeInstance,
  ForgeRemoteRepo,
} from '../../core/forge.models';
import { WorkstationStateService } from '../../core/stream.service';
import { GitForgeCiReposComponent } from './git-forge-ci-repos.component';

interface MockWorkstationStateService {
  readonly refreshWorkspaces: ReturnType<typeof vi.fn<() => Promise<void>>>;
}

interface MockToast {
  readonly info: ReturnType<typeof vi.fn<ZToast['info']>>;
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

function makeDetectedRepo(overrides: Partial<DetectedForgeRepo> = {}): DetectedForgeRepo {
  return {
    repoPath: '/srv/ws-1',
    detected: true,
    provider: 'github',
    instanceId: 'inst-gh',
    instanceName: 'GitHub Cloud',
    baseUrl: 'https://github.com',
    owner: 'Zenit-Hosting-de',
    repo: 'zenit-ops',
    fullPath: 'Zenit-Hosting-de/zenit-ops',
    hasAuth: true,
    ...overrides,
  };
}

function makeInstance(overrides: Partial<ForgeInstance> = {}): ForgeInstance {
  const id = overrides.id ?? 'inst-1';
  return {
    id,
    name: 'GitHub Cloud',
    provider: 'github',
    baseUrl: 'https://github.com',
    hasToken: true,
    isDefault: false,
    ...overrides,
  };
}

function makeJob(overrides: Partial<ForgeCIJob> = {}): ForgeCIJob {
  return {
    id: 'job-10',
    name: 'build',
    stage: 'compile',
    status: 'completed',
    conclusion: 'success',
    url: 'https://github.com/Zenit-Hosting-de/zenit-ops/actions/runs/10/job/10',
    ...overrides,
  };
}

function makePipeline(overrides: Partial<ForgeCIPipeline> = {}): ForgeCIPipeline {
  const id = overrides.id ?? 'pipe-1';
  return {
    id,
    name: 'CI Build',
    ref: 'main',
    sha: '1234567890abcdef',
    status: 'running',
    conclusion: '',
    url: `https://github.com/Zenit-Hosting-de/zenit-ops/actions/runs/${id}`,
    provider: 'github',
    createdAt: '2026-12-27T10:15:00.000Z',
    jobs: [makeJob()],
    ...overrides,
  };
}

function makeJobLog(overrides: Partial<ForgeCIJobLog> = {}): ForgeCIJobLog {
  return {
    jobId: 'job-10',
    jobName: 'build',
    stage: 'compile',
    status: 'completed',
    log: 'Step 1: compile ok\nStep 2: tests passed',
    truncated: false,
    provider: 'github',
    ...overrides,
  };
}

function makeRemoteRepo(overrides: Partial<ForgeRemoteRepo> = {}): ForgeRemoteRepo {
  const id = overrides.id ?? 'repo-1';
  return {
    id,
    provider: 'github',
    instanceId: 'inst-1',
    name: 'zenit-ops',
    fullPath: 'Zenit-Hosting-de/zenit-ops',
    description: 'Orchestrator for autonomous engineering workflows.',
    private: false,
    defaultBranch: 'main',
    webUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops',
    cloneUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops.git',
    stars: 42,
    openIssues: 3,
    ...overrides,
  };
}

function makeCloneResult(overrides: Partial<ForgeCloneResult> = {}): ForgeCloneResult {
  return {
    repoPath: '/srv/repos/zenit-ops',
    fullPath: 'Zenit-Hosting-de/zenit-ops',
    cloneUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops.git',
    branch: 'main',
    message: 'cloned',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('GitForgeCiReposComponent', () => {
  let fixture: ComponentFixture<GitForgeCiReposComponent>;
  let component: GitForgeCiReposComponent;
  let httpMock: HttpTestingController;
  let stateMock: MockWorkstationStateService;
  let toastMock: MockToast;
  let router: Router;
  let originalClipboard: PropertyDescriptor | undefined;

  const getRoot = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    getRoot().querySelector<T>(selector);

  const getButtonByAriaLabel = (label: string): HTMLButtonElement => {
    const button = getEl<HTMLButtonElement>(`button[aria-label="${label}"]`);
    if (!button) {
      throw new Error(`Expected button with aria-label="${label}"`);
    }
    return button;
  };

  const getSubmitButtonByText = (text: string): HTMLButtonElement => {
    const buttons = Array.from(getRoot().querySelectorAll<HTMLButtonElement>('button[type="submit"]'));
    const match = buttons.find((btn) => btn.textContent?.includes(text));
    if (!match) {
      throw new Error(`Expected submit button containing "${text}"`);
    }
    return match;
  };

  const setInputValue = (selector: string, value: string): void => {
    const input = getEl<HTMLInputElement>(selector);
    if (!input) {
      throw new Error(`Expected input matching "${selector}"`);
    }
    input.value = value;
    input.dispatchEvent(new Event('input'));
    fixture.detectChanges();
  };

  const setClipboard = (writeText: (text: string) => Promise<void>): void => {
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    });
  };

  beforeEach(async () => {
    originalClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard');

    stateMock = {
      refreshWorkspaces: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
    };

    toastMock = {
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 2),
      warning: vi.fn<ZToast['warning']>(() => 3),
      error: vi.fn<ZToast['error']>(() => 4),
    };

    await TestBed.configureTestingModule({
      imports: [GitForgeCiReposComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: WorkstationStateService, useValue: stateMock },
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    fixture = TestBed.createComponent(GitForgeCiReposComponent);
    component = fixture.componentInstance;
    httpMock = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
  });

  afterEach(() => {
    fixture.destroy();
    httpMock.verify();
    if (originalClipboard) {
      Object.defineProperty(navigator, 'clipboard', originalClipboard);
    } else {
      Object.defineProperty(navigator, 'clipboard', {
        value: undefined,
        configurable: true,
      });
    }
    vi.restoreAllMocks();
    TestBed.resetTestingModule();
  });

  describe('ci mode', () => {
    it('renders empty workspace state without issuing HTTP requests when workspaceId is empty', () => {
      fixture.detectChanges();

      expect(component).toBeTruthy();
      expect(getEl('app-forge-ci-pipelines')).not.toBeNull();
      expect(getEl('app-forge-ci-repos-panel')).toBeNull();
      expect(getEl('z-empty-state')?.textContent).toContain('Kein Workspace ausgewählt');
      httpMock.expectNone((req) => req.url.includes('/forge/pipelines'));
    });

    it('shows loading skeleton while fetching pipelines and renders table rows after success', async () => {
      const pipeline = makePipeline({
        id: 'pipe-1',
        name: 'Build & Test',
        ref: 'feat/ci',
        sha: '1234567890abcdef',
        status: 'running',
        conclusion: '',
        jobs: [makeJob({ id: 'job-10', name: 'build', stage: 'compile', status: 'running', conclusion: '' })],
      });

      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.componentRef.setInput('layerId', 'backend');
      fixture.componentRef.setInput('detected', makeDetectedRepo());
      fixture.detectChanges();

      expect(component.loadingPipelines()).toBe(true);
      expect(getEl('[aria-label="CI-Pipelines werden geladen"]')).not.toBeNull();
      expect(getEl('z-empty-state')).toBeNull();

      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines?layerId=backend&limit=25');
      expect(req.request.method).toBe('GET');
      req.flush({ repo: makeDetectedRepo(), pipelines: [pipeline] });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loadingPipelines()).toBe(false);
      expect(component.pipelineError()).toBe('');
      expect(component.pipelines()).toEqual([pipeline]);

      const text = getRoot().textContent ?? '';
      expect(text).toContain('github · Zenit-Hosting-de/zenit-ops');
      expect(text).toContain('Build & Test');
      expect(text).toContain('feat/ci');
      expect(text).toContain('1234567');
      expect(text).toContain('compile / build');
      expect(getEl('[aria-label="CI-Pipelines werden geladen"]')).toBeNull();
    });

    it('renders empty pipelines state and triggers reload via retry button', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      const initialReq = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines?limit=25');
      initialReq.flush({ repo: makeDetectedRepo(), pipelines: [] });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loadingPipelines()).toBe(false);
      expect(component.pipelines()).toEqual([]);
      expect(getEl('z-empty-state')?.textContent).toContain('Keine CI-Pipelines gefunden');

      const retryButton = Array.from(
        getRoot().querySelectorAll<HTMLButtonElement>('z-empty-state button'),
      ).find((btn) => btn.textContent?.includes('Erneut prüfen'));
      expect(retryButton).toBeDefined();
      retryButton?.click();
      fixture.detectChanges();

      expect(component.loadingPipelines()).toBe(true);
      const reloadReq = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines?limit=25');
      expect(reloadReq.request.method).toBe('GET');
      reloadReq.flush({ repo: makeDetectedRepo(), pipelines: [makePipeline()] });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.pipelines()).toHaveLength(1);
      expect(getEl('z-empty-state')).toBeNull();
    });

    it('displays error alert, clears pipelines, and resets loading state on pipeline HTTP failure', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      const firstReq = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines?limit=25');
      firstReq.flush({ repo: makeDetectedRepo(), pipelines: [makePipeline()] });
      await flushMicrotasks();
      fixture.detectChanges();
      expect(component.pipelines()).toHaveLength(1);

      getButtonByAriaLabel('CI-Pipelines aktualisieren').click();
      fixture.detectChanges();

      const failReq = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines?limit=25');
      failReq.flush(
        { error: 'Forge Rate Limit erreicht' },
        { status: 429, statusText: 'Too Many Requests' },
      );

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loadingPipelines()).toBe(false);
      expect(component.pipelines()).toEqual([]);
      expect(component.pipelineError()).toBe('Forge Rate Limit erreicht');
      const alert = getEl('z-alert[role="alert"]');
      expect(alert?.textContent).toContain('CI-Pipelines konnten nicht geladen werden');
      expect(alert?.textContent).toContain('Forge Rate Limit erreicht');
      expect(getEl('z-empty-state')).toBeNull();
    });

    it('ignores stale pipeline responses and closes open logs when workspaceId or layerId changes', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      const reqWs1 = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines?limit=25');
      const stalePipeline = makePipeline({ id: 'pipe-stale', name: 'Stale Pipeline' });
      const freshPipeline = makePipeline({ id: 'pipe-fresh', name: 'Fresh Pipeline' });

      component.selectedLogPipeline.set(stalePipeline);
      component.pipelineLog.set('old output');
      component.selectedJobMeta.set({ pipeline: stalePipeline, job: makeJob() });
      component.selectedJobLog.set(makeJobLog());

      fixture.componentRef.setInput('workspaceId', 'ws-2');
      fixture.componentRef.setInput('layerId', 'web');
      fixture.detectChanges();

      expect(component.selectedLogPipeline()).toBeNull();
      expect(component.pipelineLog()).toBe('');
      expect(component.selectedJobMeta()).toBeNull();
      expect(component.selectedJobLog()).toBeNull();

      const reqWs2 = httpMock.expectOne('/api/workspaces/ws-2/forge/pipelines?layerId=web&limit=25');
      reqWs2.flush({ repo: makeDetectedRepo(), pipelines: [freshPipeline] });
      await flushMicrotasks();
      fixture.detectChanges();

      reqWs1.flush({ repo: makeDetectedRepo(), pipelines: [stalePipeline] });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.pipelines()).toEqual([freshPipeline]);
      expect(component.loadingPipelines()).toBe(false);
    });

    it('loads, displays truncated badge, reloads, copies, handles clipboard failure, and closes job-log viewer', async () => {
      const writeText = vi
        .fn<(text: string) => Promise<void>>()
        .mockResolvedValueOnce(undefined)
        .mockRejectedValueOnce(new Error('denied'));
      setClipboard(writeText);

      const job = makeJob({ id: 'job-10', name: 'build', stage: 'compile', status: 'completed', conclusion: 'success' });
      const pipeline = makePipeline({ id: 'pipe-1', status: 'completed', conclusion: 'success', jobs: [job] });

      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.componentRef.setInput('layerId', 'api');
      fixture.detectChanges();

      httpMock
        .expectOne('/api/workspaces/ws-1/forge/pipelines?layerId=api&limit=25')
        .flush({ repo: makeDetectedRepo(), pipelines: [pipeline] });
      await flushMicrotasks();
      fixture.detectChanges();

      getButtonByAriaLabel('Job-Log anzeigen: build (compile)').click();
      fixture.detectChanges();

      expect(component.loadingJobLogId()).toBe('job-10');
      expect(getEl('[aria-label="Einzelner CI-Job Log-Viewer"]')?.textContent).toContain(
        'Lade Log für Job build …',
      );

      const logReq = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines/jobs/job-10/log?layerId=api');
      expect(logReq.request.method).toBe('GET');
      logReq.flush(
        makeJobLog({
          jobId: 'job-10',
          jobName: 'build',
          stage: 'compile',
          status: 'completed',
          log: 'line 1\nline 2',
          truncated: true,
        }),
      );

      await flushMicrotasks();
      fixture.detectChanges();

      const viewerText = getEl('[aria-label="Einzelner CI-Job Log-Viewer"]')?.textContent ?? '';
      expect(viewerText).toContain('Job-Log · build (Job job-10)');
      expect(viewerText).toContain('Gekürzt');
      expect(viewerText).toContain('line 1\nline 2');

      getButtonByAriaLabel('Job-Log kopieren').click();
      await flushMicrotasks();
      expect(writeText).toHaveBeenCalledWith('line 1\nline 2');
      expect(toastMock.success).toHaveBeenCalledWith('Job-Log in die Zwischenablage kopiert.');

      getButtonByAriaLabel('Job-Log kopieren').click();
      await flushMicrotasks();
      expect(toastMock.error).toHaveBeenCalledWith('Kopieren in die Zwischenablage fehlgeschlagen.');

      getButtonByAriaLabel('Job-Log neu laden').click();
      fixture.detectChanges();

      const reloadReq = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines/jobs/job-10/log?layerId=api');
      reloadReq.flush(makeJobLog({ log: 'reloaded output', truncated: false }));
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getEl('[aria-label="Einzelner CI-Job Log-Viewer"]')?.textContent).toContain('reloaded output');
      expect(getEl('[aria-label="Einzelner CI-Job Log-Viewer"]')?.textContent).not.toContain('Gekürzt');

      getButtonByAriaLabel('Job-Log schließen').click();
      fixture.detectChanges();

      expect(component.selectedJobMeta()).toBeNull();
      expect(component.selectedJobLog()).toBeNull();
      expect(getEl('[aria-label="Einzelner CI-Job Log-Viewer"]')).toBeNull();
    });

    it('shows job-log error alert with toast and ignores stale job-log responses after closing', async () => {
      const jobA = makeJob({ id: 'job-a', name: 'lint', stage: 'check' });
      const jobB = makeJob({ id: 'job-b', name: 'unit', stage: 'test' });
      const pipeline = makePipeline({ id: 'pipe-1', jobs: [jobA, jobB] });

      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      httpMock
        .expectOne('/api/workspaces/ws-1/forge/pipelines?limit=25')
        .flush({ repo: makeDetectedRepo(), pipelines: [pipeline] });
      await flushMicrotasks();
      fixture.detectChanges();

      getButtonByAriaLabel('Job-Log anzeigen: lint (check)').click();
      fixture.detectChanges();

      const reqA = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines/jobs/job-a/log');
      reqA.flush({ error: 'Log nicht mehr verfügbar' }, { status: 404, statusText: 'Not Found' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.jobLogError()).toBe('Log nicht mehr verfügbar');
      expect(toastMock.error).toHaveBeenCalledWith('Log nicht mehr verfügbar');
      expect(getEl('[aria-label="Einzelner CI-Job Log-Viewer"] z-alert[role="alert"]')?.textContent).toContain(
        'Log nicht mehr verfügbar',
      );

      getButtonByAriaLabel('Job-Log anzeigen: unit (test)').click();
      fixture.detectChanges();
      const reqB = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines/jobs/job-b/log');

      getButtonByAriaLabel('Job-Log schließen').click();
      fixture.detectChanges();

      reqB.flush(makeJobLog({ jobId: 'job-b', jobName: 'unit', log: 'stale job output' }));
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.selectedJobMeta()).toBeNull();
      expect(component.selectedJobLog()).toBeNull();
      expect(component.loadingJobLogId()).toBe('');
    });

    it('opens, copies, handles errors, and closes pipeline-log viewer', async () => {
      const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined);
      setClipboard(writeText);

      const pipeline = makePipeline({ id: 'pipe-1', name: 'CI Build', status: 'completed', conclusion: 'success' });
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      httpMock
        .expectOne('/api/workspaces/ws-1/forge/pipelines?limit=25')
        .flush({ repo: makeDetectedRepo(), pipelines: [pipeline] });
      await flushMicrotasks();
      fixture.detectChanges();

      getButtonByAriaLabel('Logs für Pipeline pipe-1').click();
      fixture.detectChanges();
      expect(component.loadingLogId()).toBe('pipe-1');

      const logReq = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines/pipe-1/logs');
      expect(logReq.request.method).toBe('GET');
      logReq.flush({ repo: makeDetectedRepo(), pipelineId: 'pipe-1', log: 'pipeline stdout' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loadingLogId()).toBe('');
      const viewer = getEl('[aria-label="Pipeline-Log-Viewer"]');
      expect(viewer?.textContent).toContain('Pipeline-Logs · CI Build (ID pipe-1)');
      expect(viewer?.textContent).toContain('pipeline stdout');

      getButtonByAriaLabel('Pipeline-Log kopieren').click();
      await flushMicrotasks();
      expect(writeText).toHaveBeenCalledWith('pipeline stdout');
      expect(toastMock.success).toHaveBeenCalledWith('Pipeline-Log in die Zwischenablage kopiert.');

      getButtonByAriaLabel('Pipeline-Logs schließen').click();
      fixture.detectChanges();
      expect(getEl('[aria-label="Pipeline-Log-Viewer"]')).toBeNull();

      getButtonByAriaLabel('Logs für Pipeline pipe-1').click();
      fixture.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/pipelines/pipe-1/logs')
        .flush({ error: 'Logs gesperrt' }, { status: 403, statusText: 'Forbidden' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loadingLogId()).toBe('');
      expect(toastMock.error).toHaveBeenCalledWith('Logs gesperrt');
    });

    it('renders cancel only for cancelable pipelines, cancels pipeline, reloads, and handles cancel errors', async () => {
      const running = makePipeline({ id: 'pipe-run', status: 'running', conclusion: '' });
      const completed = makePipeline({ id: 'pipe-done', status: 'completed', conclusion: 'success' });

      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.componentRef.setInput('layerId', 'api');
      fixture.detectChanges();

      httpMock
        .expectOne('/api/workspaces/ws-1/forge/pipelines?layerId=api&limit=25')
        .flush({ repo: makeDetectedRepo(), pipelines: [running, completed] });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getEl('button[aria-label="Abbrechen: Pipeline pipe-run"]')).not.toBeNull();
      expect(getEl('button[aria-label="Abbrechen: Pipeline pipe-done"]')).toBeNull();

      getButtonByAriaLabel('Abbrechen: Pipeline pipe-run').click();
      fixture.detectChanges();
      expect(component.cancelingId()).toBe('pipe-run');

      const cancelReq = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines/pipe-run/cancel');
      expect(cancelReq.request.method).toBe('POST');
      expect(cancelReq.request.body).toEqual({ layerId: 'api' });
      cancelReq.flush({ canceled: true, pipelineId: 'pipe-run', repo: makeDetectedRepo() });

      await flushMicrotasks();
      const reloadReq = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines?layerId=api&limit=25');
      reloadReq.flush({
        repo: makeDetectedRepo(),
        pipelines: [makePipeline({ id: 'pipe-run', status: 'canceled', conclusion: 'cancelled' }), completed],
      });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.cancelingId()).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith('Pipeline pipe-run abgebrochen.');
      expect(getEl('button[aria-label="Abbrechen: Pipeline pipe-run"]')).toBeNull();

      const pending = makePipeline({ id: 'pipe-pending', status: 'pending', conclusion: '' });
      component.pipelines.set([pending]);
      fixture.detectChanges();

      getButtonByAriaLabel('Abbrechen: Pipeline pipe-pending').click();
      fixture.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/pipelines/pipe-pending/cancel')
        .flush({ error: 'Abbruch fehlgeschlagen' }, { status: 500, statusText: 'Internal Server Error' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.cancelingId()).toBe('');
      expect(toastMock.error).toHaveBeenCalledWith('Abbruch fehlgeschlagen');
    });

    it('retries pipeline, reloads list, and handles retry errors', async () => {
      const failed = makePipeline({ id: 'pipe-fail', status: 'completed', conclusion: 'failure' });

      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.componentRef.setInput('layerId', 'backend');
      fixture.detectChanges();

      httpMock
        .expectOne('/api/workspaces/ws-1/forge/pipelines?layerId=backend&limit=25')
        .flush({ repo: makeDetectedRepo(), pipelines: [failed] });
      await flushMicrotasks();
      fixture.detectChanges();

      getButtonByAriaLabel('Retry für Pipeline pipe-fail').click();
      fixture.detectChanges();
      expect(component.retryingId()).toBe('pipe-fail');

      const retryReq = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines/pipe-fail/retry');
      expect(retryReq.request.method).toBe('POST');
      expect(retryReq.request.body).toEqual({ layerId: 'backend' });
      retryReq.flush({ retried: true });

      await flushMicrotasks();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/pipelines?layerId=backend&limit=25')
        .flush({
          repo: makeDetectedRepo(),
          pipelines: [makePipeline({ id: 'pipe-fail', status: 'queued', conclusion: '' })],
        });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.retryingId()).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith('Pipeline pipe-fail wurde erneut gestartet.');

      getButtonByAriaLabel('Retry für Pipeline pipe-fail').click();
      fixture.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/pipelines/pipe-fail/retry')
        .flush({ error: 'Retry abgelehnt' }, { status: 422, statusText: 'Unprocessable Entity' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.retryingId()).toBe('');
      expect(toastMock.error).toHaveBeenCalledWith('Retry abgelehnt');
    });

    it('triggers AI debugging and navigates to mission control on success, or toasts error on failure', async () => {
      const navigateSpy = vi.spyOn(router, 'navigate').mockResolvedValue(true);
      const failed = makePipeline({ id: 'pipe-dbg', status: 'completed', conclusion: 'failure' });

      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      httpMock
        .expectOne('/api/workspaces/ws-1/forge/pipelines?limit=25')
        .flush({ repo: makeDetectedRepo(), pipelines: [failed] });
      await flushMicrotasks();
      fixture.detectChanges();

      getButtonByAriaLabel('Mit KI debuggen: Pipeline pipe-dbg').click();
      fixture.detectChanges();
      expect(component.debuggingId()).toBe('pipe-dbg');

      const debugReq = httpMock.expectOne('/api/workspaces/ws-1/forge/pipelines/pipe-dbg/debug');
      expect(debugReq.request.method).toBe('POST');
      expect(debugReq.request.body).toEqual({ layerId: undefined });
      debugReq.flush({ job: { id: 'ai-job-1' }, pipelineId: 'pipe-dbg', repo: makeDetectedRepo() });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.debuggingId()).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith(
        'KI-Debugging für Pipeline pipe-dbg gestartet — Weiterleitung zu Mission Control.',
      );
      expect(navigateSpy).toHaveBeenCalledWith(['/mission-control']);

      getButtonByAriaLabel('Mit KI debuggen: Pipeline pipe-dbg').click();
      fixture.detectChanges();
      httpMock
        .expectOne('/api/workspaces/ws-1/forge/pipelines/pipe-dbg/debug')
        .flush({ error: 'Runner nicht bereit' }, { status: 503, statusText: 'Service Unavailable' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.debuggingId()).toBe('');
      expect(toastMock.error).toHaveBeenCalledWith('Runner nicht bereit');
    });
  });

  describe('repos-releases mode', () => {
    it('does not fetch CI pipelines, shows info alert when no instances exist, and renders Release Studio link', () => {
      fixture.componentRef.setInput('mode', 'repos-releases');
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      expect(getEl('app-forge-ci-pipelines')).toBeNull();
      expect(getEl('app-forge-ci-repos-panel')).not.toBeNull();
      expect(getEl('z-alert')?.textContent).toContain('Keine Git-Forge-Instanzen konfiguriert');
      expect(getEl('a[href="/releases"]')?.textContent).toContain('Zum Release Studio');
      httpMock.expectNone((req) => req.url.includes('/forge/pipelines'));
    });

    it('auto-selects default or first instance and warns if loading repos without an instance', async () => {
      fixture.componentRef.setInput('mode', 'repos-releases');
      fixture.detectChanges();

      await component.loadInstanceRepos();
      expect(toastMock.warning).toHaveBeenCalledWith('Bitte zuerst eine Git-Forge-Instanz auswählen.');

      const first = makeInstance({ id: 'inst-1', name: 'Primary', isDefault: false });
      const preferred = makeInstance({
        id: 'inst-2',
        name: 'Self-Hosted GitLab',
        provider: 'gitlab',
        baseUrl: 'https://gitlab.example.com',
        isDefault: true,
      });

      fixture.componentRef.setInput('instances', [first, preferred]);
      fixture.detectChanges();
      expect(component.selectedInstanceId()).toBe('inst-2');

      fixture.componentRef.setInput('instances', [first]);
      fixture.detectChanges();
      expect(component.selectedInstanceId()).toBe('inst-1');

      fixture.componentRef.setInput('instances', []);
      fixture.detectChanges();
      expect(component.selectedInstanceId()).toBe('');
    });

    it('searches remote repos with trimmed query, handles empty and error states, and clears error on instance change', async () => {
      const gh = makeInstance({ id: 'inst-gh', name: 'GitHub', provider: 'github', isDefault: true });
      const gl = makeInstance({
        id: 'inst-gl',
        name: 'GitLab',
        provider: 'gitlab',
        baseUrl: 'https://gitlab.example.com',
      });
      const longDesc = 'A'.repeat(200);
      const repo = makeRemoteRepo({
        id: 'repo-1',
        instanceId: 'inst-gh',
        fullPath: 'Zenit-Hosting-de/zenit-ops',
        description: longDesc,
        private: true,
        defaultBranch: '',
        stars: 99,
      });

      fixture.componentRef.setInput('mode', 'repos-releases');
      fixture.componentRef.setInput('instances', [gh, gl]);
      fixture.detectChanges();
      await fixture.whenStable();

      setInputValue('#forge-remote-search', '  zenit  ');
      getSubmitButtonByText('Repositories laden').click();
      fixture.detectChanges();

      expect(component.loadingRepos()).toBe(true);
      const searchReq = httpMock.expectOne('/api/forges/inst-gh/repos?q=zenit&limit=40');
      expect(searchReq.request.method).toBe('GET');
      searchReq.flush({ repos: [repo] });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loadingRepos()).toBe(false);
      expect(component.reposLoadedOnce()).toBe(true);
      const text = getRoot().textContent ?? '';
      expect(text).toContain('Zenit-Hosting-de/zenit-ops');
      expect(text).toContain('Privat');
      expect(text).toContain('main');
      expect(text).toContain('99');
      expect(text).toContain('…');

      setInputValue('#forge-remote-search', 'missing');
      getSubmitButtonByText('Repositories laden').click();
      fixture.detectChanges();
      httpMock.expectOne('/api/forges/inst-gh/repos?q=missing&limit=40').flush({ repos: [] });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(getEl('z-empty-state')?.textContent).toContain('Keine passenden Repositories gefunden');

      getSubmitButtonByText('Repositories laden').click();
      fixture.detectChanges();
      httpMock
        .expectOne('/api/forges/inst-gh/repos?q=missing&limit=40')
        .flush({ error: 'Token ungültig' }, { status: 401, statusText: 'Unauthorized' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.reposError()).toBe('Token ungültig');
      expect(component.remoteRepos()).toEqual([]);
      expect(getEl('z-alert[role="alert"]')?.textContent).toContain('Token ungültig');

      const select = getEl<HTMLSelectElement>('#forge-remote-instance');
      expect(select).not.toBeNull();
      if (select) {
        select.value = 'inst-gl';
        select.dispatchEvent(new Event('change'));
        fixture.detectChanges();
      }

      expect(component.selectedInstanceId()).toBe('inst-gl');
      expect(component.reposError()).toBe('');
    });

    it('validates clone form fields, populates from repo selection, clones repository, and refreshes workspaces', async () => {
      const gh = makeInstance({ id: 'inst-gh', name: 'GitHub', provider: 'github', isDefault: true });
      const repo = makeRemoteRepo({
        id: 'repo-1',
        name: 'zenit-ops',
        fullPath: 'Zenit-Hosting-de/zenit-ops',
        cloneUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops.git',
      });

      fixture.componentRef.setInput('mode', 'repos-releases');
      fixture.componentRef.setInput('instances', [gh]);
      fixture.detectChanges();

      const cloneButton = getSubmitButtonByText('Repository klonen');
      expect(component.canClone()).toBe(false);
      expect(cloneButton.disabled).toBe(true);

      await component.cloneSelectedRepo();
      expect(toastMock.warning).toHaveBeenCalledWith(
        'Instanz, Clone-URL und Zielverzeichnis sind erforderlich.',
      );
      httpMock.expectNone((req) => req.url.endsWith('/clone'));

      getSubmitButtonByText('Repositories laden').click();
      fixture.detectChanges();
      httpMock.expectOne('/api/forges/inst-gh/repos?limit=40').flush({ repos: [repo] });
      await flushMicrotasks();
      fixture.detectChanges();

      component.lastCloneResult.set(makeCloneResult());
      getButtonByAriaLabel('Klonen: Zenit-Hosting-de/zenit-ops').click();
      fixture.detectChanges();

      expect(component.cloneUrl()).toBe('https://github.com/Zenit-Hosting-de/zenit-ops.git');
      expect(component.cloneFolderName()).toBe('zenit-ops');
      expect(component.lastCloneResult()).toBeNull();
      expect(toastMock.info).toHaveBeenCalledWith(
        'Repository „Zenit-Hosting-de/zenit-ops“ für das Klonen übernommen. Zielverzeichnis prüfen und klonen.',
      );
      expect(component.canClone()).toBe(false);
      expect(cloneButton.disabled).toBe(true);

      setInputValue('#forge-clone-target', '   ');
      expect(component.canClone()).toBe(false);
      expect(cloneButton.disabled).toBe(true);

      setInputValue('#forge-clone-target', '  /srv/repos  ');
      setInputValue('#forge-clone-folder', '  custom-ops  ');
      expect(component.canClone()).toBe(true);
      expect(cloneButton.disabled).toBe(false);

      const toggle = getEl<HTMLInputElement>(
        'input[type="checkbox"][aria-label="Direkt als Workspace in Zenit Ops registrieren"]',
      );
      expect(toggle).not.toBeNull();
      toggle?.click();
      fixture.detectChanges();
      expect(component.addAsWorkspace()).toBe(false);

      cloneButton.click();
      fixture.detectChanges();
      expect(component.cloning()).toBe(true);
      expect(component.canClone()).toBe(false);

      const cloneReq = httpMock.expectOne('/api/forges/inst-gh/clone');
      expect(cloneReq.request.method).toBe('POST');
      expect(cloneReq.request.body).toEqual({
        cloneUrl: 'https://github.com/Zenit-Hosting-de/zenit-ops.git',
        targetDir: '/srv/repos',
        folderName: 'custom-ops',
        addWorkspace: false,
        workspaceName: 'custom-ops',
      });
      cloneReq.flush({ clone: makeCloneResult({ repoPath: '/srv/repos/custom-ops', branch: 'main' }) });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.cloning()).toBe(false);
      expect(stateMock.refreshWorkspaces).toHaveBeenCalledTimes(1);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Repository erfolgreich geklont nach /srv/repos/custom-ops',
      );
      const alertText = getEl('z-alert[role="status"]')?.textContent ?? '';
      expect(alertText).toContain('Repository erfolgreich geklont');
      expect(alertText).toContain('/srv/repos/custom-ops');
      expect(alertText).toContain('main');
    });

    it('omits blank optional folder name on clone and displays error toast when clone fails', async () => {
      const gh = makeInstance({ id: 'inst-gh', isDefault: true });
      fixture.componentRef.setInput('mode', 'repos-releases');
      fixture.componentRef.setInput('instances', [gh]);
      fixture.detectChanges();
      await fixture.whenStable();

      setInputValue('#forge-clone-url', '  https://github.com/org/demo.git  ');
      setInputValue('#forge-clone-target', '/srv/repos');
      setInputValue('#forge-clone-folder', '   ');

      getSubmitButtonByText('Repository klonen').click();
      fixture.detectChanges();

      const cloneReq = httpMock.expectOne('/api/forges/inst-gh/clone');
      expect(cloneReq.request.method).toBe('POST');
      expect(cloneReq.request.body).toEqual({
        cloneUrl: 'https://github.com/org/demo.git',
        targetDir: '/srv/repos',
        folderName: undefined,
        addWorkspace: true,
        workspaceName: undefined,
      });
      cloneReq.flush(
        { error: 'Zielverzeichnis existiert bereits' },
        { status: 409, statusText: 'Conflict' },
      );

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.cloning()).toBe(false);
      expect(component.lastCloneResult()).toBeNull();
      expect(stateMock.refreshWorkspaces).not.toHaveBeenCalled();
      expect(toastMock.error).toHaveBeenCalledWith('Zielverzeichnis existiert bereits');
    });
  });
});
