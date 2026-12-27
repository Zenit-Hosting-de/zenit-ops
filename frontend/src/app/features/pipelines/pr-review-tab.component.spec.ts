import { provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { type ComponentFixture, TestBed } from '@angular/core/testing';
import { ZToast } from 'zenit-ui';
import { authInterceptor } from '../../core/auth.service';
import type {
  BatchPRReviewResult,
  PRReviewFinding,
  PRReviewPolicy,
  PRReviewReport,
  WorkspaceOpenPR,
  WorkspacePRReviewConfigResponse,
} from '../../core/models';
import { PipelinePrReviewTabComponent } from './pr-review-tab.component';

interface ToastMock {
  readonly info: ReturnType<typeof vi.fn<ZToast['info']>>;
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

function makePolicy(overrides: Partial<PRReviewPolicy> = {}): PRReviewPolicy {
  return {
    autoReviewPipelinePrs: true,
    autoReviewExternalPrs: false,
    provider: '',
    model: '',
    effort: 'high',
    postComment: true,
    autoApproveIfClean: false,
    extraInstructions: '',
    ...overrides,
  };
}

function makeConfigResponse(
  overrides: Partial<WorkspacePRReviewConfigResponse> = {},
): WorkspacePRReviewConfigResponse {
  const globalPolicy = overrides.global ?? makePolicy();
  return {
    global: globalPolicy,
    override: null,
    hasOverride: false,
    effective: overrides.effective ?? globalPolicy,
    ...overrides,
  };
}

function makeFinding(overrides: Partial<PRReviewFinding> = {}): PRReviewFinding {
  return {
    severity: 'warning',
    file: 'internal/server/handler.go',
    line: 42,
    title: 'Missing context check',
    message: 'Propagate request context to downstream call.',
    suggestion: 'Pass r.Context() to service.Run().',
    ...overrides,
  };
}

function makeReport(overrides: Partial<PRReviewReport> = {}): PRReviewReport {
  return {
    id: 'rev-1',
    workspaceId: 'ws-1',
    layerId: 'backend',
    layerName: 'Backend',
    forgeProvider: 'gitlab',
    instanceId: 'gl-main',
    repoFullPath: 'zenit/api',
    prNumber: 12,
    prTitle: 'Add health check',
    prUrl: 'https://git.example.test/zenit/api/-/merge_requests/12',
    author: 'alice',
    sourceBranch: 'feat/health',
    targetBranch: 'main',
    headSha: 'abc1234',
    source: 'pipeline',
    pipelineRunId: 'run-1',
    reviewProvider: 'claude-code',
    reviewModel: 'claude-opus-4-6',
    reviewEffort: 'high',
    verdict: 'PASS',
    summary: 'Clean change with solid test coverage.',
    findings: [],
    criticalCount: 0,
    warningCount: 0,
    postedToForge: true,
    durationSec: 14,
    reviewedAt: '2026-12-27T10:00:00Z',
    ...overrides,
  };
}

function makeOpenPR(overrides: Partial<WorkspaceOpenPR> = {}): WorkspaceOpenPR {
  return {
    number: 12,
    title: 'Add health check',
    state: 'open',
    draft: false,
    author: 'alice',
    sourceBranch: 'feat/health',
    targetBranch: 'main',
    url: 'https://git.example.test/zenit/api/-/merge_requests/12',
    provider: 'gitlab',
    layerId: 'backend',
    layerName: 'Backend',
    repoPath: '/repos/api',
    instanceId: 'gl-main',
    repoFullPath: 'zenit/api',
    isPipelinePr: true,
    isExternal: false,
    lastReview: null,
    needsReReview: true,
    ...overrides,
  };
}

async function flushMicrotasks(rounds = 8): Promise<void> {
  for (let i = 0; i < rounds; i += 1) {
    await Promise.resolve();
  }
}

function normalizedText(el: Element | null | undefined): string {
  return (el?.textContent ?? '').replace(/\s+/g, ' ').trim();
}

function findButton(root: HTMLElement, text: string): HTMLButtonElement | undefined {
  return Array.from(root.querySelectorAll('button')).find((btn) =>
    normalizedText(btn).includes(text),
  );
}

function requireButton(root: HTMLElement, text: string): HTMLButtonElement {
  const btn = findButton(root, text);
  if (!btn) {
    throw new Error(`Expected button containing "${text}"`);
  }
  return btn;
}

function requireEl<T extends Element>(root: ParentNode, selector: string): T {
  const el = root.querySelector<T>(selector);
  if (!el) {
    throw new Error(`Expected element matching "${selector}"`);
  }
  return el;
}

describe('PipelinePrReviewTabComponent', () => {
  let fixture: ComponentFixture<PipelinePrReviewTabComponent>;
  let component: PipelinePrReviewTabComponent;
  let httpMock: HttpTestingController;
  let toastMock: ToastMock;

  const root = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const flushWorkspaceLoad = async (
    wsId: string,
    options: {
      config?: WorkspacePRReviewConfigResponse;
      prs?: WorkspaceOpenPR[];
      reviews?: PRReviewReport[];
    } = {},
  ): Promise<void> => {
    const encoded = encodeURIComponent(wsId);
    const config = options.config ?? makeConfigResponse();
    const prs = options.prs ?? [];
    const reviews = options.reviews ?? [];

    const cfgReq = httpMock.expectOne(`/api/workspaces/${encoded}/pr-review/config`);
    expect(cfgReq.request.method).toBe('GET');
    cfgReq.flush(config);

    const openReq = httpMock.expectOne(`/api/workspaces/${encoded}/pr-review/open`);
    expect(openReq.request.method).toBe('GET');
    openReq.flush({ prs, effective: config.effective });

    const histReq = httpMock.expectOne(`/api/workspaces/${encoded}/pr-review/history`);
    expect(histReq.request.method).toBe('GET');
    histReq.flush({ reviews });

    await flushMicrotasks();
    fixture.detectChanges();
  };

  const initWorkspace = async (
    wsId = 'ws-1',
    options: {
      config?: WorkspacePRReviewConfigResponse;
      prs?: WorkspaceOpenPR[];
      reviews?: PRReviewReport[];
    } = {},
  ): Promise<void> => {
    fixture.componentRef.setInput('workspaceId', wsId);
    fixture.detectChanges();
    await flushWorkspaceLoad(wsId, options);
  };

  beforeEach(async () => {
    localStorage.clear();
    toastMock = {
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 2),
      warning: vi.fn<ZToast['warning']>(() => 3),
      error: vi.fn<ZToast['error']>(() => 4),
    };

    await TestBed.configureTestingModule({
      imports: [PipelinePrReviewTabComponent],
      providers: [
        provideHttpClient(withInterceptors([authInterceptor])),
        provideHttpClientTesting(),
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(PipelinePrReviewTabComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    fixture.destroy();
    httpMock.verify();
    localStorage.clear();
  });

  describe('initialization, loading, and empty states', () => {
    it('skips eager HTTP requests and guards all actions when workspaceId is empty', async () => {
      fixture.componentRef.setInput('workspaceId', '');
      fixture.detectChanges();

      await component.refreshAll();
      await component.saveConfig();
      await component.clearProjectOverride();
      await component.reviewSinglePR(makeOpenPR());
      await component.runBatchReview();

      httpMock.expectNone(() => true);
      expect(component.loadingPRs()).toBe(false);
      expect(component.savingConfig()).toBe(false);
      expect(component.reviewingKey()).toBeNull();
      expect(component.batchRunning()).toBe(false);
      expect(component.effectiveModelLabel()).toBe('auto / strong-default');
      expect(component.effectivePolicy()).toEqual({
        autoReviewPipelinePrs: true,
        autoReviewExternalPrs: false,
        postComment: true,
      });
    });

    it('renders loading state while fetching, then renders empty state with disabled batch button', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      expect(component.loadingPRs()).toBe(true);
      expect(root().textContent).toContain('Scanne offene MRs/PRs über alle Repositories dieses Workspaces…');
      expect(root().querySelector('z-empty-state')).toBeNull();
      expect(requireButton(root(), 'MRs/PRs laden').getAttribute('aria-busy')).toBe('true');

      await flushWorkspaceLoad('ws-1');

      expect(component.loadingPRs()).toBe(false);
      expect(requireButton(root(), 'MRs/PRs laden').getAttribute('aria-busy')).toBeNull();
      expect(root().querySelector('z-empty-state')?.textContent).toContain(
        'Keine passenden offenen MRs/PRs',
      );
      expect(root().querySelector('details.z-disclosure')).toBeNull();

      const batchBtn = requireButton(root(), 'Alle neuen prüfen (0)');
      expect(batchBtn.disabled).toBe(true);
      expect(requireButton(root(), 'Modell & Regeln').textContent).toContain('Modell & Regeln');
    });

    it('URL-encodes workspaceId across all initial PR review endpoints', async () => {
      await initWorkspace('ws/alpha 2');

      expect(component.openPRs()).toEqual([]);
      expect(component.reviewHistory()).toEqual([]);
    });

    it('renders top summary badges for default, partial, and override policies', async () => {
      await initWorkspace('ws-1', {
        config: makeConfigResponse({
          hasOverride: false,
          effective: makePolicy({ autoReviewPipelinePrs: true, provider: '', model: '' }),
        }),
      });

      const initialBadges = Array.from(root().querySelectorAll('.prr-bar z-badge'));
      expect(initialBadges).toHaveLength(3);
      expect(initialBadges[0].classList.contains('z-badge--success')).toBe(true);
      expect(initialBadges[0].querySelector('.z-badge__dot')).not.toBeNull();
      expect(normalizedText(initialBadges[0])).toContain('Auto-Review Pipeline-MRs: AN');
      expect(initialBadges[1].classList.contains('z-badge--info')).toBe(true);
      expect(normalizedText(initialBadges[1])).toContain('auto / strong-default');
      expect(initialBadges[2].classList.contains('z-badge--warning')).toBe(false);
      expect(normalizedText(initialBadges[2])).toContain('Globaler Standard');

      const customConfig = makeConfigResponse({
        hasOverride: true,
        override: makePolicy({
          autoReviewPipelinePrs: false,
          provider: 'claude-code',
          model: 'claude-opus-4-6',
        }),
        effective: makePolicy({
          autoReviewPipelinePrs: false,
          provider: 'claude-code',
          model: 'claude-opus-4-6',
        }),
      });
      requireButton(root(), 'MRs/PRs laden').click();
      await flushWorkspaceLoad('ws-1', { config: customConfig });

      const updatedBadges = Array.from(root().querySelectorAll('.prr-bar z-badge'));
      expect(updatedBadges[0].classList.contains('z-badge--success')).toBe(false);
      expect(normalizedText(updatedBadges[0])).toContain('Auto-Review Pipeline-MRs: AUS');
      expect(normalizedText(updatedBadges[1])).toContain('claude-code / claude-opus-4-6');
      expect(updatedBadges[2].classList.contains('z-badge--warning')).toBe(true);
      expect(normalizedText(updatedBadges[2])).toContain('Projekt-Override aktiv');

      component.configResp.set(
        makeConfigResponse({
          effective: makePolicy({ provider: 'codex', model: '' }),
        }),
      );
      expect(component.effectiveModelLabel()).toBe('codex / strong-default');
    });

    it('keeps existing PR cards visible while reloading data', async () => {
      await initWorkspace('ws-1', { prs: [makeOpenPR({ number: 7, title: 'Keep visible' })] });

      requireButton(root(), 'MRs/PRs laden').click();
      fixture.detectChanges();

      expect(component.loadingPRs()).toBe(true);
      expect(requireButton(root(), 'MRs/PRs laden').getAttribute('aria-busy')).toBe('true');
      expect(root().querySelectorAll('.prr-card')).toHaveLength(1);
      expect(root().textContent).not.toContain(
        'Scanne offene MRs/PRs über alle Repositories dieses Workspaces…',
      );

      await flushWorkspaceLoad('ws-1', {
        prs: [makeOpenPR({ number: 7, title: 'Refreshed title' })],
      });

      expect(component.loadingPRs()).toBe(false);
      expect(root().textContent).toContain('Refreshed title');
    });
  });

  describe('error handling', () => {
    it('shows danger alert when open PR loading fails while still applying config and history', async () => {
      const cfg = makeConfigResponse({
        effective: makePolicy({ provider: 'gemini-cli', model: 'gemini-2.5-pro' }),
      });
      const hist = [makeReport({ id: 'hist-1', prNumber: 9 })];

      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      httpMock.expectOne('/api/workspaces/ws-1/pr-review/config').flush(cfg);
      httpMock
        .expectOne('/api/workspaces/ws-1/pr-review/open')
        .flush({ error: 'GitLab API offline' }, { status: 502, statusText: 'Bad Gateway' });
      httpMock.expectOne('/api/workspaces/ws-1/pr-review/history').flush({ reviews: hist });

      await flushMicrotasks();
      fixture.detectChanges();

      const alert = requireEl<HTMLElement>(root(), 'z-alert');
      expect(alert.classList.contains('z-alert--danger')).toBe(true);
      expect(alert.textContent).toContain('GitLab API offline');
      expect(component.openPRs()).toEqual([]);
      expect(component.configResp()?.effective.provider).toBe('gemini-cli');
      expect(component.reviewHistory()).toHaveLength(1);
      expect(component.loadingPRs()).toBe(false);
    });

    it('falls back to empty history silently when history loading fails', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      httpMock.expectOne('/api/workspaces/ws-1/pr-review/config').flush(makeConfigResponse());
      httpMock
        .expectOne('/api/workspaces/ws-1/pr-review/open')
        .flush({ prs: [makeOpenPR()], effective: makePolicy() });
      httpMock
        .expectOne('/api/workspaces/ws-1/pr-review/history')
        .flush({ error: 'History unavailable' }, { status: 500, statusText: 'Server Error' });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(root().querySelector('z-alert')).toBeNull();
      expect(component.openPRs()).toHaveLength(1);
      expect(component.reviewHistory()).toEqual([]);
      expect(component.loadingPRs()).toBe(false);
    });

    it('shows danger alert when config loading fails and clears alert on subsequent success', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      httpMock
        .expectOne('/api/workspaces/ws-1/pr-review/config')
        .flush({ error: 'Config unreadable' }, { status: 500, statusText: 'Server Error' });
      httpMock
        .expectOne('/api/workspaces/ws-1/pr-review/open')
        .flush({ prs: [makeOpenPR()], effective: makePolicy() });
      httpMock
        .expectOne('/api/workspaces/ws-1/pr-review/history')
        .flush({ reviews: [makeReport()] });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(requireEl<HTMLElement>(root(), 'z-alert').textContent).toContain('Config unreadable');
      expect(component.configResp()).toBeNull();
      expect(component.openPRs()).toEqual([]);
      expect(component.reviewHistory()).toEqual([]);
      expect(component.loadingPRs()).toBe(false);

      requireButton(root(), 'MRs/PRs laden').click();
      await flushWorkspaceLoad('ws-1', { prs: [makeOpenPR()] });

      expect(root().querySelector('z-alert')).toBeNull();
      expect(component.openPRs()).toHaveLength(1);
    });
  });

  describe('policy configuration and scope switching', () => {
    it('toggles config panel and syncs editPolicy across project and global scopes', async () => {
      const globalPolicy = makePolicy({
        autoReviewPipelinePrs: false,
        provider: 'codex',
        model: 'o3',
        effort: 'medium',
        postComment: false,
        autoApproveIfClean: true,
        extraInstructions: 'Global checklist',
      });
      const overridePolicy = makePolicy({
        autoReviewPipelinePrs: true,
        provider: 'claude-code',
        model: 'claude-opus-4-6',
        effort: 'xhigh',
        postComment: true,
        autoApproveIfClean: false,
        extraInstructions: 'Project checklist',
      });

      await initWorkspace('ws-1', {
        config: makeConfigResponse({
          global: globalPolicy,
          override: overridePolicy,
          hasOverride: true,
          effective: overridePolicy,
        }),
      });

      expect(root().querySelector('#prr-provider')).toBeNull();

      requireButton(root(), 'Modell & Regeln').click();
      fixture.detectChanges();
      await fixture.whenStable();
      fixture.detectChanges();

      expect(requireButton(root(), 'Einstellungen schließen').textContent).toContain(
        'Einstellungen schließen',
      );
      expect(requireEl<HTMLSelectElement>(root(), '#prr-provider').value).toBe('claude-code');
      expect(requireEl<HTMLInputElement>(root(), '#prr-model').value).toBe('claude-opus-4-6');
      expect(requireEl<HTMLSelectElement>(root(), '#prr-effort').value).toBe('xhigh');
      expect(requireEl<HTMLTextAreaElement>(root(), '#prr-extra').value).toBe('Project checklist');
      expect(findButton(root(), 'Für dieses Projekt speichern')).toBeDefined();
      expect(findButton(root(), 'Projekt-Override zurücksetzen (Global nutzen)')).toBeDefined();

      requireButton(root(), 'Global (alle Projekte)').click();
      fixture.detectChanges();
      await fixture.whenStable();
      fixture.detectChanges();

      expect(component.configScope()).toBe('global');
      expect(requireEl<HTMLSelectElement>(root(), '#prr-provider').value).toBe('codex');
      expect(requireEl<HTMLInputElement>(root(), '#prr-model').value).toBe('o3');
      expect(requireEl<HTMLSelectElement>(root(), '#prr-effort').value).toBe('medium');
      expect(requireEl<HTMLTextAreaElement>(root(), '#prr-extra').value).toBe('Global checklist');
      expect(findButton(root(), 'Global speichern')).toBeDefined();
      expect(findButton(root(), 'Projekt-Override zurücksetzen (Global nutzen)')).toBeUndefined();

      requireButton(root(), 'Dieses Projekt').click();
      fixture.detectChanges();
      await fixture.whenStable();
      fixture.detectChanges();

      expect(component.configScope()).toBe('project');
      expect(requireEl<HTMLSelectElement>(root(), '#prr-provider').value).toBe('claude-code');
      expect(findButton(root(), 'Projekt-Override zurücksetzen (Global nutzen)')).toBeDefined();

      requireButton(root(), 'Einstellungen schließen').click();
      fixture.detectChanges();
      expect(root().querySelector('#prr-provider')).toBeNull();
    });

    it('edits toggles and NgModel controls after whenStable and saves project policy', async () => {
      await initWorkspace('ws-1', {
        config: makeConfigResponse({
          hasOverride: false,
          global: makePolicy({
            autoReviewPipelinePrs: true,
            postComment: true,
            autoApproveIfClean: false,
            provider: '',
            model: '',
            effort: 'high',
            extraInstructions: '',
          }),
        }),
      });

      requireButton(root(), 'Modell & Regeln').click();
      fixture.detectChanges();
      await fixture.whenStable();
      fixture.detectChanges();

      expect(findButton(root(), 'Projekt-Override zurücksetzen (Global nutzen)')).toBeUndefined();

      const autoToggle = requireEl<HTMLInputElement>(
        root(),
        'input[role="switch"][aria-label="Pipeline-MRs automatisch prüfen"]',
      );
      autoToggle.checked = false;
      autoToggle.dispatchEvent(new Event('change'));

      const postToggle = requireEl<HTMLInputElement>(
        root(),
        'input[role="switch"][aria-label="Review auf GitLab/GitHub posten"]',
      );
      postToggle.checked = false;
      postToggle.dispatchEvent(new Event('change'));

      const approveToggle = requireEl<HTMLInputElement>(
        root(),
        'input[role="switch"][aria-label="Auto-Approve bei PASS"]',
      );
      approveToggle.checked = true;
      approveToggle.dispatchEvent(new Event('change'));

      const providerSelect = requireEl<HTMLSelectElement>(root(), '#prr-provider');
      providerSelect.value = 'antigravity';
      providerSelect.dispatchEvent(new Event('change'));

      const modelInput = requireEl<HTMLInputElement>(root(), '#prr-model');
      modelInput.value = 'gemini-4-neon-xhigh';
      modelInput.dispatchEvent(new Event('input'));

      const effortSelect = requireEl<HTMLSelectElement>(root(), '#prr-effort');
      effortSelect.value = 'xhigh';
      effortSelect.dispatchEvent(new Event('change'));

      const extraTextarea = requireEl<HTMLTextAreaElement>(root(), '#prr-extra');
      extraTextarea.value = 'Check auth guards and SQL params.';
      extraTextarea.dispatchEvent(new Event('input'));

      fixture.detectChanges();
      await fixture.whenStable();

      const saveBtn = requireButton(root(), 'Für dieses Projekt speichern');
      saveBtn.click();
      fixture.detectChanges();
      expect(saveBtn.getAttribute('aria-busy')).toBe('true');

      const expectedPolicy: PRReviewPolicy = {
        autoReviewPipelinePrs: false,
        autoReviewExternalPrs: false,
        provider: 'antigravity',
        model: 'gemini-4-neon-xhigh',
        effort: 'xhigh',
        postComment: false,
        autoApproveIfClean: true,
        extraInstructions: 'Check auth guards and SQL params.',
      };

      const putReq = httpMock.expectOne('/api/workspaces/ws-1/pr-review/config');
      expect(putReq.request.method).toBe('PUT');
      expect(putReq.request.body).toEqual({ policy: expectedPolicy });
      const savedConfig = makeConfigResponse({
        hasOverride: true,
        override: expectedPolicy,
        effective: expectedPolicy,
      });
      putReq.flush(savedConfig);
      await flushMicrotasks();

      const reloadReq = httpMock.expectOne('/api/workspaces/ws-1/pr-review/config');
      expect(reloadReq.request.method).toBe('GET');
      reloadReq.flush(savedConfig);

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.savingConfig()).toBe(false);
      expect(component.configResp()?.hasOverride).toBe(true);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Projekt-MR/PR-Review-Konfiguration gespeichert.',
      );
      expect(root().textContent).toContain('Projekt-Override aktiv');
    });

    it('saves global config and surfaces save errors without reloading config', async () => {
      await initWorkspace('ws-1');

      requireButton(root(), 'Modell & Regeln').click();
      fixture.detectChanges();
      await fixture.whenStable();
      fixture.detectChanges();

      requireButton(root(), 'Global (alle Projekte)').click();
      fixture.detectChanges();
      await fixture.whenStable();

      const modelInput = requireEl<HTMLInputElement>(root(), '#prr-model');
      modelInput.value = 'claude-opus-4-6';
      modelInput.dispatchEvent(new Event('input'));
      fixture.detectChanges();
      await fixture.whenStable();

      requireButton(root(), 'Global speichern').click();

      const putReq = httpMock.expectOne('/api/settings/pr-review');
      expect(putReq.request.method).toBe('PUT');
      expect((putReq.request.body as PRReviewPolicy).model).toBe('claude-opus-4-6');
      putReq.flush({
        global: makePolicy({ model: 'claude-opus-4-6' }),
        effective: makePolicy({ model: 'claude-opus-4-6' }),
      });
      await flushMicrotasks();

      const reloadReq = httpMock.expectOne('/api/workspaces/ws-1/pr-review/config');
      expect(reloadReq.request.method).toBe('GET');
      reloadReq.flush(
        makeConfigResponse({
          global: makePolicy({ model: 'claude-opus-4-6' }),
          effective: makePolicy({ model: 'claude-opus-4-6' }),
        }),
      );
      await flushMicrotasks();
      fixture.detectChanges();

      expect(toastMock.success).toHaveBeenCalledWith(
        'Globale MR/PR-Review-Konfiguration gespeichert.',
      );
      expect(component.savingConfig()).toBe(false);

      requireButton(root(), 'Global speichern').click();
      const failReq = httpMock.expectOne('/api/settings/pr-review');
      failReq.flush({ error: 'Read-only config' }, { status: 403, statusText: 'Forbidden' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(toastMock.error).toHaveBeenCalledWith('Read-only config');
      expect(component.savingConfig()).toBe(false);
      httpMock.expectNone('/api/workspaces/ws-1/pr-review/config');
    });

    it('clears project override and handles reset errors', async () => {
      const globalPolicy = makePolicy({ provider: 'codex', model: 'o3' });
      const overridePolicy = makePolicy({ provider: 'claude-code', model: 'claude-opus-4-6' });

      await initWorkspace('ws-1', {
        config: makeConfigResponse({
          global: globalPolicy,
          override: overridePolicy,
          hasOverride: true,
          effective: overridePolicy,
        }),
      });

      requireButton(root(), 'Modell & Regeln').click();
      fixture.detectChanges();
      await fixture.whenStable();
      fixture.detectChanges();

      requireButton(root(), 'Projekt-Override zurücksetzen (Global nutzen)').click();
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/pr-review/config');
      expect(failReq.request.method).toBe('PUT');
      expect(failReq.request.body).toEqual({ clearOverride: true });
      failReq.flush({ error: 'Reset denied' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(toastMock.error).toHaveBeenCalledWith('Reset denied');
      expect(component.configResp()?.hasOverride).toBe(true);
      expect(component.savingConfig()).toBe(false);

      requireButton(root(), 'Projekt-Override zurücksetzen (Global nutzen)').click();
      const okReq = httpMock.expectOne('/api/workspaces/ws-1/pr-review/config');
      expect(okReq.request.method).toBe('PUT');
      expect(okReq.request.body).toEqual({ clearOverride: true });
      okReq.flush(
        makeConfigResponse({
          global: globalPolicy,
          override: null,
          hasOverride: false,
          effective: globalPolicy,
        }),
      );
      await flushMicrotasks();
      fixture.detectChanges();

      expect(toastMock.info).toHaveBeenCalledWith(
        'Projekt-Override entfernt — nutzt jetzt den globalen Standard.',
      );
      expect(component.configResp()?.hasOverride).toBe(false);
      expect(component.editPolicy.provider).toBe('codex');
      expect(component.editPolicy.model).toBe('o3');
      expect(findButton(root(), 'Projekt-Override zurücksetzen (Global nutzen)')).toBeUndefined();
    });
  });

  describe('open PR list, badges, findings, and filters', () => {
    it('renders PR cards, verdict badges, forge post badges, findings, and external link guards', async () => {
      const gitlabReview = makeReport({
        id: 'rev-gl',
        verdict: 'CHANGES_REQUESTED',
        reviewProvider: 'claude-code',
        reviewModel: '',
        criticalCount: 1,
        warningCount: 1,
        postedToForge: true,
        postError: 'Rate limited',
        summary: 'Found one critical security issue.',
        findings: [
          makeFinding({
            severity: 'critical',
            file: 'auth.go',
            line: 17,
            title: 'Bypass',
            message: 'Skip empty token.',
            suggestion: 'Return 401.',
          }),
          makeFinding({
            severity: 'warning',
            file: 'db.go',
            line: undefined,
            title: '',
            message: 'Unbounded query.',
            suggestion: '',
          }),
          makeFinding({
            severity: 'info',
            file: '',
            line: undefined,
            title: 'Style',
            message: 'Prefer early return.',
            suggestion: '',
          }),
        ],
      });
      const githubReview = makeReport({
        id: 'rev-gh',
        forgeProvider: 'github',
        verdict: 'PASS',
        reviewProvider: 'codex',
        reviewModel: 'o3',
        postedToForge: true,
        findings: [],
        summary: 'Looks good.',
      });

      const gitlabPR = makeOpenPR({
        number: 14,
        title: 'Secure auth flow',
        provider: 'gitlab',
        isPipelinePr: true,
        isExternal: false,
        layerId: 'api-layer',
        layerName: 'API Layer',
        draft: false,
        author: 'bob',
        url: 'https://git.example.test/zenit/api/-/merge_requests/14',
        lastReview: gitlabReview,
        needsReReview: true,
      });
      const githubPR = makeOpenPR({
        number: 22,
        title: 'Docs typo fix',
        provider: 'github',
        isPipelinePr: false,
        isExternal: true,
        layerId: 'docs-id',
        layerName: '',
        draft: true,
        author: '',
        repoFullPath: 'zenit/docs',
        url: '',
        lastReview: githubReview,
        needsReReview: false,
      });
      const unreviewedPR = makeOpenPR({
        number: 31,
        title: 'Pending refactor',
        provider: 'github',
        isPipelinePr: false,
        isExternal: true,
        layerId: '',
        layerName: '',
        draft: false,
        author: 'carol',
        repoFullPath: 'zenit/web',
        lastReview: null,
        needsReReview: true,
      });

      await initWorkspace('ws-1', { prs: [gitlabPR, githubPR, unreviewedPR] });

      const cards = Array.from(root().querySelectorAll('.prr-card'));
      expect(cards).toHaveLength(3);

      // GitLab reviewed card with findings
      const glText = normalizedText(cards[0]);
      expect(glText).toContain('GitLab MR');
      expect(glText).toContain('Pipeline');
      expect(glText).toContain('API Layer');
      expect(glText).toContain('CHANGES_REQUESTED · neue Commits');
      expect(glText).toContain('claude-code/auto');
      expect(glText).toContain('Auf GitLab gepostet');
      expect(glText).toContain('Post-Warnung: Rate limited');
      expect(glText).toContain('Found one critical security issue.');
      expect(requireButton(cards[0] as HTMLElement, 'Erneut prüfen').textContent).toContain(
        'Erneut prüfen',
      );
      const glLink = cards[0].querySelector<HTMLAnchorElement>('a[target="_blank"]');
      expect(glLink?.getAttribute('href')).toBe(gitlabPR.url);
      expect(glLink?.getAttribute('rel')).toBe('noopener noreferrer');
      expect(cards[0].querySelector('.z-badge--warning')).not.toBeNull();
      expect(cards[0].querySelector('.z-badge--danger')).not.toBeNull();

      const findingsDisclosure = requireEl<HTMLDetailsElement>(cards[0], 'details.z-disclosure');
      expect(normalizedText(findingsDisclosure.querySelector('summary'))).toContain(
        'Befunde anzeigen (3)',
      );
      const findings = Array.from(findingsDisclosure.querySelectorAll('.prr-finding'));
      expect(findings).toHaveLength(3);
      expect(findings[0].classList.contains('prr-finding--critical')).toBe(true);
      expect(normalizedText(findings[0])).toContain('auth.go:17');
      expect(normalizedText(findings[0])).toContain('Vorschlag: Return 401.');
      expect(findings[1].classList.contains('prr-finding--warning')).toBe(true);
      expect(normalizedText(findings[1])).toContain('db.go');
      expect(normalizedText(findings[1])).not.toContain('db.go:');
      expect(normalizedText(findings[1])).not.toContain('Vorschlag:');
      expect(findings[2].classList.contains('prr-finding--critical')).toBe(false);
      expect(findings[2].classList.contains('prr-finding--warning')).toBe(false);

      // GitHub draft card with empty author, layerId fallback, no url, no findings
      const ghText = normalizedText(cards[1]);
      expect(ghText).toContain('GitHub PR');
      expect(ghText).toContain('Team / Extern');
      expect(ghText).toContain('docs-id');
      expect(ghText).toContain('Draft');
      expect(ghText).toContain('Autor: unbekannt');
      expect(ghText).toContain('Auf GitHub gepostet');
      expect(cards[1].querySelector('a[target="_blank"]')).toBeNull();
      expect(cards[1].querySelector('details.z-disclosure')).toBeNull();
      expect(cards[1].querySelector('.z-badge--success')).not.toBeNull();

      // Unreviewed card
      const unrevText = normalizedText(cards[2]);
      expect(unrevText).toContain('Noch ungeprüft');
      expect(requireButton(cards[2] as HTMLElement, 'KI-Review starten').textContent).toContain(
        'KI-Review starten',
      );
    });

    it('filters PR list accurately and excludes drafts from unreviewedCount but not unreviewed filter', async () => {
      const pipelinePR = makeOpenPR({
        number: 1,
        title: 'Pipeline MR',
        isPipelinePr: true,
        isExternal: false,
        draft: false,
        needsReReview: false,
      });
      const externalOpen = makeOpenPR({
        number: 2,
        title: 'External PR',
        isPipelinePr: false,
        isExternal: true,
        draft: false,
        needsReReview: true,
      });
      const draftNeedsReview = makeOpenPR({
        number: 3,
        title: 'Draft PR',
        isPipelinePr: false,
        isExternal: true,
        draft: true,
        needsReReview: true,
      });

      await initWorkspace('ws-1', { prs: [pipelinePR, externalOpen, draftNeedsReview] });

      expect(findButton(root(), 'Alle (3)')).toBeDefined();
      expect(findButton(root(), 'Von anderen / Team (2)')).toBeDefined();
      expect(findButton(root(), 'Pipeline-MRs (1)')).toBeDefined();
      expect(findButton(root(), 'Ungeprüft (1)')).toBeDefined();
      expect(findButton(root(), 'Alle neuen prüfen (1)')).toBeDefined();

      requireButton(root(), 'Von anderen / Team (2)').click();
      fixture.detectChanges();
      expect(Array.from(root().querySelectorAll('.prr-card')).map(normalizedText)).toEqual([
        expect.stringContaining('External PR'),
        expect.stringContaining('Draft PR'),
      ]);

      requireButton(root(), 'Pipeline-MRs (1)').click();
      fixture.detectChanges();
      expect(root().querySelectorAll('.prr-card')).toHaveLength(1);
      expect(root().textContent).toContain('Pipeline MR');

      requireButton(root(), 'Ungeprüft (1)').click();
      fixture.detectChanges();
      expect(Array.from(root().querySelectorAll('.prr-card')).map(normalizedText)).toEqual([
        expect.stringContaining('External PR'),
        expect.stringContaining('Draft PR'),
      ]);

      component.openPRs.set([pipelinePR]);
      fixture.detectChanges();
      expect(root().querySelector('z-empty-state')?.textContent).toContain(
        'Keine passenden offenen MRs/PRs',
      );
    });

    it('maps verdictBadge and prKey deterministically', () => {
      expect(component.prKey(makeOpenPR({ repoFullPath: 'org/repo', number: 42 }))).toBe(
        'org/repo#42',
      );
      expect(component.verdictBadge('PASS')).toBe('success');
      expect(component.verdictBadge('approved')).toBe('success');
      expect(component.verdictBadge('CHANGES_REQUESTED')).toBe('danger');
      expect(component.verdictBadge('failed')).toBe('danger');
      expect(component.verdictBadge('COMMENT')).toBe('info');
      expect(component.verdictBadge('')).toBe('info');
    });
  });

  describe('single and batch review runs', () => {
    it('runs a single pipeline PR review, disables concurrent review buttons, and refreshes data', async () => {
      const pr1 = makeOpenPR({
        number: 18,
        title: 'First PR',
        isExternal: false,
        isPipelinePr: true,
        layerId: 'backend',
        repoPath: '/repos/api',
        instanceId: 'gl-main',
        repoFullPath: 'zenit/api',
      });
      const pr2 = makeOpenPR({
        number: 19,
        title: 'Second PR',
        isExternal: true,
        isPipelinePr: false,
        repoFullPath: 'zenit/web',
      });

      await initWorkspace('ws-1', { prs: [pr1, pr2] });

      const cards = Array.from(root().querySelectorAll<HTMLElement>('.prr-card'));
      const firstBtn = requireButton(cards[0], 'KI-Review starten');
      const secondBtn = requireButton(cards[1], 'KI-Review starten');

      firstBtn.click();
      fixture.detectChanges();

      expect(component.reviewingKey()).toBe('zenit/api#18');
      expect(firstBtn.getAttribute('aria-busy')).toBe('true');
      expect(firstBtn.disabled).toBe(true);
      expect(secondBtn.disabled).toBe(true);

      const postReq = httpMock.expectOne('/api/workspaces/ws-1/pr-review/run');
      expect(postReq.request.method).toBe('POST');
      expect(postReq.request.body).toEqual({
        layerId: 'backend',
        repoPath: '/repos/api',
        instanceId: 'gl-main',
        repoFullPath: 'zenit/api',
        prNumber: 18,
        source: 'pipeline',
      });
      postReq.flush({ review: makeReport({ prNumber: 18, verdict: 'PASS' }) });
      await flushMicrotasks();

      expect(toastMock.success).toHaveBeenCalledWith('KI-Review für #18 abgeschlossen: PASS');
      await flushWorkspaceLoad('ws-1', {
        prs: [
          makeOpenPR({
            ...pr1,
            lastReview: makeReport({ prNumber: 18, verdict: 'PASS' }),
            needsReReview: false,
          }),
          pr2,
        ],
      });

      expect(component.reviewingKey()).toBeNull();
    });

    it('sends source external for external PRs and handles single review errors without refresh', async () => {
      const extPR = makeOpenPR({
        number: 27,
        title: 'External PR',
        isExternal: true,
        isPipelinePr: false,
        repoFullPath: 'zenit/web',
      });

      await initWorkspace('ws-1', { prs: [extPR] });

      requireButton(root(), 'KI-Review starten').click();
      const req = httpMock.expectOne('/api/workspaces/ws-1/pr-review/run');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toMatchObject({ prNumber: 27, source: 'external' });
      req.flush({ error: 'LLM quota exceeded' }, { status: 429, statusText: 'Too Many Requests' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(toastMock.error).toHaveBeenCalledWith('LLM quota exceeded');
      expect(component.reviewingKey()).toBeNull();
      httpMock.expectNone('/api/workspaces/ws-1/pr-review/open');
    });

    it('runs batch review honoring external filter and handles batch errors', async () => {
      const unrevPR = makeOpenPR({ number: 33, isExternal: true, isPipelinePr: false });
      await initWorkspace('ws-1', { prs: [unrevPR] });

      const batchBtn = requireButton(root(), 'Alle neuen prüfen (1)');
      batchBtn.click();
      fixture.detectChanges();

      expect(component.batchRunning()).toBe(true);
      expect(batchBtn.getAttribute('aria-busy')).toBe('true');

      const allReq = httpMock.expectOne('/api/workspaces/ws-1/pr-review/run-all');
      expect(allReq.request.method).toBe('POST');
      expect(allReq.request.body).toEqual({
        onlyExternal: false,
        onlyUnreviewed: true,
        maxCount: 5,
      });
      const batchResult: BatchPRReviewResult = {
        reviewed: 1,
        skipped: 2,
        failed: 0,
        reports: [makeReport({ prNumber: 33 })],
      };
      allReq.flush(batchResult);
      await flushMicrotasks();

      expect(toastMock.success).toHaveBeenCalledWith(
        'Batch-Review fertig: 1 geprüft, 2 übersprungen, 0 fehlgeschlagen.',
      );
      await flushWorkspaceLoad('ws-1', { prs: [unrevPR] });
      expect(component.batchRunning()).toBe(false);

      requireButton(root(), 'Von anderen / Team (1)').click();
      fixture.detectChanges();
      requireButton(root(), 'Alle neuen prüfen (1)').click();

      const extBatchReq = httpMock.expectOne('/api/workspaces/ws-1/pr-review/run-all');
      expect(extBatchReq.request.body).toEqual({
        onlyExternal: true,
        onlyUnreviewed: true,
        maxCount: 5,
      });
      extBatchReq.flush({ error: 'Batch failed' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(toastMock.error).toHaveBeenCalledWith('Batch failed');
      expect(component.batchRunning()).toBe(false);
      httpMock.expectNone('/api/workspaces/ws-1/pr-review/open');
    });
  });

  describe('review history display', () => {
    it('shows full review count in disclosure summary while capping rendered cards to 15', async () => {
      const reviews: PRReviewReport[] = Array.from({ length: 17 }, (_, i) =>
        makeReport({
          id: `rev-${i + 1}`,
          prNumber: i + 1,
          prTitle: `Review item ${i + 1}`,
          source: i % 2 === 0 ? 'external' : 'pipeline',
          verdict: i === 0 ? 'CHANGES_REQUESTED' : 'PASS',
          reviewProvider: 'codex',
          reviewModel: i === 0 ? '' : 'o3',
          summary: `Summary ${i + 1}`,
        }),
      );

      await initWorkspace('ws-1', { prs: [], reviews });

      const disclosure = requireEl<HTMLDetailsElement>(root(), 'details.z-disclosure');
      expect(normalizedText(disclosure.querySelector('summary'))).toContain(
        'Letzte KI-MR/PR-Reviews (17)',
      );

      const historyCards = Array.from(disclosure.querySelectorAll('.prr-card'));
      expect(historyCards).toHaveLength(15);

      const firstText = normalizedText(historyCards[0]);
      expect(firstText).toContain('CHANGES_REQUESTED');
      expect(firstText).toContain('Team');
      expect(firstText).toContain('#1 Review item 1');
      expect(firstText).toContain('codex/auto');
      expect(firstText).toContain('Summary 1');
      expect(historyCards[0].querySelector('.z-badge--danger')).not.toBeNull();

      const secondText = normalizedText(historyCards[1]);
      expect(secondText).toContain('PASS');
      expect(secondText).toContain('Pipeline');
      expect(secondText).toContain('#2 Review item 2');
      expect(secondText).toContain('codex/o3');
      expect(historyCards[1].querySelector('.z-badge--success')).not.toBeNull();
    });
  });

  describe('workspace switching and out-of-order response behavior', () => {
    it('re-fetches on workspaceId switch; late ws-1 response currently overwrites ws-2 (no stale-response guard in component)', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      const ws1Cfg = httpMock.expectOne('/api/workspaces/ws-1/pr-review/config');
      const ws1Open = httpMock.expectOne('/api/workspaces/ws-1/pr-review/open');
      const ws1Hist = httpMock.expectOne('/api/workspaces/ws-1/pr-review/history');

      fixture.componentRef.setInput('workspaceId', 'ws-2');
      fixture.detectChanges();

      const ws2Config = makeConfigResponse({
        hasOverride: true,
        effective: makePolicy({ provider: 'codex', model: 'o3' }),
      });
      httpMock.expectOne('/api/workspaces/ws-2/pr-review/config').flush(ws2Config);
      httpMock
        .expectOne('/api/workspaces/ws-2/pr-review/open')
        .flush({ prs: [makeOpenPR({ number: 52, title: 'Workspace two PR' })], effective: ws2Config.effective });
      httpMock
        .expectOne('/api/workspaces/ws-2/pr-review/history')
        .flush({ reviews: [makeReport({ id: 'ws2-rev', workspaceId: 'ws-2', prNumber: 52 })] });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.openPRs().map((pr) => pr.title)).toEqual(['Workspace two PR']);
      expect(component.configResp()?.effective.provider).toBe('codex');
      expect(component.reviewHistory().map((rev) => rev.id)).toEqual(['ws2-rev']);

      // PipelinePrReviewTabComponent currently lacks a request-sequence / workspaceId guard,
      // so a late response from ws-1 overwrites ws-2 state (last-response-wins).
      const ws1Config = makeConfigResponse({
        hasOverride: false,
        effective: makePolicy({ provider: 'antigravity', model: 'gemini-4-neon' }),
      });
      ws1Cfg.flush(ws1Config);
      ws1Open.flush({
        prs: [makeOpenPR({ number: 11, title: 'Stale workspace one PR' })],
        effective: ws1Config.effective,
      });
      ws1Hist.flush({
        reviews: [makeReport({ id: 'ws1-rev', workspaceId: 'ws-1', prNumber: 11 })],
      });

      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.openPRs().map((pr) => pr.title)).toEqual(['Stale workspace one PR']);
      expect(component.configResp()?.effective.provider).toBe('antigravity');
      expect(component.reviewHistory().map((rev) => rev.id)).toEqual(['ws1-rev']);
      expect(component.loadingPRs()).toBe(false);
    });
  });
});
