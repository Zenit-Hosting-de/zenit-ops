import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type { ForgeInstance } from '../../core/forge.models';
import type { GitSyncResult } from '../../core/forge-sync.models';
import type {
  DeleteBranchResponse,
  GitActionResult,
  LocalBranchInfo,
} from '../../core/git-client.models';
import { GitBranchesPanelComponent } from './git-branches-panel.component';

interface MockToast {
  readonly show: ReturnType<typeof vi.fn<ZToast['show']>>;
  readonly info: ReturnType<typeof vi.fn<ZToast['info']>>;
  readonly success: ReturnType<typeof vi.fn<ZToast['success']>>;
  readonly warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
  readonly error: ReturnType<typeof vi.fn<ZToast['error']>>;
}

function makeBranch(overrides: Partial<LocalBranchInfo> = {}): LocalBranchInfo {
  const name = overrides.name ?? 'feature/demo';
  const remote = overrides.remote ?? false;
  return {
    name,
    fullRef: overrides.fullRef ?? (remote ? `refs/remotes/${name}` : `refs/heads/${name}`),
    remote,
    current: overrides.current ?? false,
    upstream: overrides.upstream,
    trackStatus: overrides.trackStatus,
    commitSha: overrides.commitSha,
    commitSubject: overrides.commitSubject,
    commitDate: overrides.commitDate,
  };
}

function makeInstance(overrides: Partial<ForgeInstance> = {}): ForgeInstance {
  return {
    id: 'gh-1',
    name: 'Zenit GitHub',
    provider: 'github',
    baseUrl: 'https://github.com',
    hasToken: true,
    ...overrides,
  };
}

function sampleBranches(): LocalBranchInfo[] {
  return [
    makeBranch({
      name: 'origin/release/v2',
      remote: true,
      commitSha: '1234567890abcdef',
      commitSubject: 'chore: update release notes',
      commitDate: '2026-12-26T08:00:00Z',
    }),
    makeBranch({
      name: 'feature/auth',
      remote: false,
      upstream: 'origin/feature/auth',
      trackStatus: 'ahead 2',
      commitSha: 'abcdef0123456789',
      commitSubject: 'feat: add oauth callback',
      commitDate: '2026-12-27T09:15:00Z',
    }),
    makeBranch({
      name: 'develop',
      remote: false,
      upstream: 'origin/develop',
      trackStatus: 'behind 1',
      commitSha: '9876543210fedcba',
      commitSubject: 'fix: handle empty payload',
    }),
    makeBranch({
      name: 'main',
      remote: false,
      current: true,
      upstream: 'origin/main',
      trackStatus: 'gone',
      commitSha: '1122334455667788',
      commitSubject: 'chore: bump version',
    }),
    makeBranch({
      name: 'origin/stale',
      remote: true,
      commitSubject: 'docs: old draft',
    }),
  ];
}

async function flushMicrotasks(turns = 6): Promise<void> {
  for (let i = 0; i < turns; i += 1) {
    await Promise.resolve();
  }
}

describe('GitBranchesPanelComponent', () => {
  let fixture: ComponentFixture<GitBranchesPanelComponent>;
  let component: GitBranchesPanelComponent;
  let httpMock: HttpTestingController;
  let toastMock: MockToast;

  const root = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    root().querySelector<T>(selector);

  const getAll = <T extends HTMLElement>(selector: string): T[] =>
    Array.from(root().querySelectorAll<T>(selector));

  const requireEl = <T extends HTMLElement>(selector: string, label: string): T => {
    const el = getEl<T>(selector);
    if (!el) {
      throw new Error(`Expected element ${label} (${selector}) to exist`);
    }
    return el;
  };

  const getCheckboxInput = (label: string): HTMLInputElement => {
    const checkbox = getAll<HTMLElement>('z-checkbox').find((el) =>
      (el.textContent ?? '').includes(label),
    );
    const input = checkbox?.querySelector<HTMLInputElement>('input[type="checkbox"]') ?? null;
    if (!input) {
      throw new Error(`Expected checkbox "${label}" to exist`);
    }
    return input;
  };

  const setCheckbox = (label: string, checked: boolean): void => {
    const input = getCheckboxInput(label);
    input.checked = checked;
    input.dispatchEvent(new Event('change'));
    fixture.detectChanges();
  };

  const setTextInput = (selector: string, value: string): void => {
    const input = requireEl<HTMLInputElement>(selector, selector);
    input.value = value;
    input.dispatchEvent(new Event('input'));
    fixture.detectChanges();
  };

  const getRows = (): HTMLTableRowElement[] => getAll<HTMLTableRowElement>('tbody tr');

  const getRowBranchNames = (): string[] =>
    getRows().map((row) => (row.querySelector('td .mono-sm')?.textContent ?? '').trim());

  const getRow = (branchName: string): HTMLTableRowElement => {
    const match = getRows().find(
      (row) => (row.querySelector('td .mono-sm')?.textContent ?? '').trim() === branchName,
    );
    if (!match) {
      throw new Error(`Expected table row for branch "${branchName}"`);
    }
    return match;
  };

  const getRowButton = (branchName: string, label: string): HTMLButtonElement | null => {
    const buttons = Array.from(getRow(branchName).querySelectorAll<HTMLButtonElement>('button'));
    return buttons.find((btn) => (btn.textContent ?? '').includes(label)) ?? null;
  };

  const getButtonIn = (container: ParentNode, label: string): HTMLButtonElement => {
    const buttons = Array.from(container.querySelectorAll<HTMLButtonElement>('button'));
    const match = buttons.find((btn) => (btn.textContent ?? '').includes(label));
    if (!match) {
      throw new Error(`Expected button "${label}" to exist`);
    }
    return match;
  };

  const branchesUrl = (wsId = 'ws-1', layerId = ''): string => {
    const encodedWs = encodeURIComponent(wsId);
    const query = layerId ? `?layerId=${encodeURIComponent(layerId)}` : '';
    return `/api/workspaces/${encodedWs}/git/client/branches${query}`;
  };

  const mount = async (opts: {
    workspaceId?: string;
    layerId?: string;
    instances?: ForgeInstance[];
    branches?: LocalBranchInfo[];
  } = {}): Promise<void> => {
    const wsId = opts.workspaceId ?? 'ws-1';
    const layerId = opts.layerId ?? '';
    fixture.componentRef.setInput('workspaceId', wsId);
    fixture.componentRef.setInput('layerId', layerId);
    if (opts.instances) {
      fixture.componentRef.setInput('instances', opts.instances);
    }
    fixture.detectChanges();

    if (wsId) {
      const req = httpMock.expectOne(branchesUrl(wsId, layerId));
      expect(req.request.method).toBe('GET');
      req.flush({ branches: opts.branches ?? sampleBranches() });
      await flushMicrotasks();
      fixture.detectChanges();
    }
  };

  const flushReload = async (
    branches: LocalBranchInfo[],
    wsId = 'ws-1',
    layerId = '',
  ): Promise<void> => {
    const req = httpMock.expectOne(branchesUrl(wsId, layerId));
    expect(req.request.method).toBe('GET');
    req.flush({ branches });
    await flushMicrotasks();
    fixture.detectChanges();
  };

  beforeEach(async () => {
    toastMock = {
      show: vi.fn<ZToast['show']>(() => 1),
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 1),
      warning: vi.fn<ZToast['warning']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [GitBranchesPanelComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(GitBranchesPanelComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    httpMock.verify();
    fixture.destroy();
    vi.restoreAllMocks();
  });

  describe('initial load, empty state, and loading error alert', () => {
    it('skips HTTP requests and shows empty state when workspaceId is empty', () => {
      fixture.componentRef.setInput('workspaceId', '');
      fixture.detectChanges();

      expect(component.branches()).toEqual([]);
      expect(component.filteredBranches()).toEqual([]);
      expect(component.currentBranchName()).toBe('');
      expect(getEl('z-empty-state')?.textContent).toContain('Keine Branches gefunden');
      expect(getEl('table')).toBeNull();
      httpMock.expectNone((req) => req.url.startsWith('/api/'));
    });

    it('loads branches sorted with current first, then local and remote, rendering badges and SHAs', async () => {
      await mount({ workspaceId: 'ws/alpha 1', layerId: 'layer-api' });

      expect(component.currentBranchName()).toBe('main');
      expect(getRowBranchNames()).toEqual([
        'main',
        'develop',
        'feature/auth',
        'origin/release/v2',
        'origin/stale',
      ]);

      const panels = getAll<HTMLElement>('z-panel');
      expect(panels[1]?.textContent).toContain('Aktiv: main');
      expect(panels[1]?.textContent).toContain('5 Branch(es)');

      const mainRow = getRow('main');
      expect(mainRow.textContent).toContain('Aktiv');
      expect(mainRow.textContent).toContain('Lokal');
      expect(mainRow.textContent).toContain('origin/main');
      expect(mainRow.textContent).toContain('1122334');
      expect(mainRow.querySelector('z-badge.z-badge--danger')?.textContent).toContain('gone');

      const developRow = getRow('develop');
      expect(developRow.querySelector('z-badge.z-badge--warning')?.textContent).toContain(
        'behind 1',
      );

      const featureRow = getRow('feature/auth');
      expect(
        Array.from(featureRow.querySelectorAll('z-badge.z-badge--info'))
          .map((b) => b.textContent)
          .join(' '),
      ).toContain('ahead 2');

      const remoteRow = getRow('origin/stale');
      expect(remoteRow.textContent).toContain('Remote');
      expect(remoteRow.textContent).toContain('—');
      expect(getRowButton('origin/stale', 'Umbenennen')).toBeNull();
      expect(getRowButton('main', 'Checkout')?.disabled).toBe(true);
      expect(getRowButton('main', 'Merge')?.disabled).toBe(true);
      expect(getRowButton('main', 'Rebase')?.disabled).toBe(true);
      expect(getRowButton('main', 'Löschen')?.disabled).toBe(true);
      expect(getRowButton('main', 'Umbenennen')?.disabled).toBe(false);
    });

    it('renders danger alert on load error and clears it after successful refresh', async () => {
      fixture.componentRef.setInput('workspaceId', 'ws-1');
      fixture.detectChanges();

      expect(component.loadingBranches()).toBe(true);
      const failReq = httpMock.expectOne(branchesUrl('ws-1'));
      failReq.flush(
        { error: 'Git-Repository nicht erreichbar' },
        { status: 500, statusText: 'Server Error' },
      );
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.loadingBranches()).toBe(false);
      expect(component.branchesError()).toBe('Git-Repository nicht erreichbar');

      const alert = requireEl<HTMLElement>('z-alert[role="alert"]', 'load error alert');
      expect(alert.classList.contains('z-alert--danger')).toBe(true);
      expect(alert.textContent).toContain('Branches konnten nicht geladen werden');
      expect(alert.textContent).toContain('Git-Repository nicht erreichbar');
      expect(getEl('z-empty-state')).not.toBeNull();

      const refreshBtn = getButtonIn(getAll<HTMLElement>('z-panel')[1], 'Aktualisieren');
      refreshBtn.click();
      fixture.detectChanges();

      await flushReload([makeBranch({ name: 'main', current: true })]);

      expect(component.branchesError()).toBe('');
      expect(getEl('z-alert[role="alert"]')).toBeNull();
      expect(getRowBranchNames()).toEqual(['main']);
    });

    it('ignores stale responses and resets dialog state when workspace or layer changes', async () => {
      await mount({ workspaceId: 'ws-1', layerId: 'layer-a' });

      getRowButton('feature/auth', 'Umbenennen')?.click();
      fixture.detectChanges();
      expect(component.renamingBranch()).toBe('feature/auth');
      component.branchFeedback.set({ title: 'Old feedback', ok: true, output: 'ok' });

      fixture.componentRef.setInput('layerId', 'layer-b');
      fixture.detectChanges();

      expect(component.renamingBranch()).toBe('');
      expect(component.deletingBranch()).toBeNull();
      expect(component.branchFeedback()).toBeNull();

      const staleReq = httpMock.expectOne(branchesUrl('ws-1', 'layer-b'));

      fixture.componentRef.setInput('workspaceId', 'ws-2');
      fixture.componentRef.setInput('layerId', '');
      fixture.detectChanges();

      const freshReq = httpMock.expectOne(branchesUrl('ws-2'));
      freshReq.flush({ branches: [makeBranch({ name: 'fresh-main', current: true })] });
      await flushMicrotasks();

      staleReq.flush({ error: 'stale failure' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.branchesError()).toBe('');
      expect(getRowBranchNames()).toEqual(['fresh-main']);

      fixture.componentRef.setInput('workspaceId', '');
      fixture.detectChanges();
      expect(component.branches()).toEqual([]);
      expect(getEl('z-empty-state')).not.toBeNull();
    });
  });

  describe('search filtering and remote toggle', () => {
    beforeEach(async () => {
      await mount();
    });

    it('filters branches case-insensitively by name, upstream, and commit subject', () => {
      const searchSelector = 'input[aria-label="Branches filtern"]';

      setTextInput(searchSelector, '  AUTH  ');
      expect(getRowBranchNames()).toEqual(['feature/auth']);
      expect(getAll<HTMLElement>('z-panel')[1]?.textContent).toContain('1 Branch(es)');

      setTextInput(searchSelector, 'origin/develop');
      expect(getRowBranchNames()).toEqual(['develop']);

      setTextInput(searchSelector, 'release notes');
      expect(getRowBranchNames()).toEqual(['origin/release/v2']);

      setTextInput(searchSelector, 'does-not-exist');
      expect(getRows()).toHaveLength(0);
      expect(getEl('table')).toBeNull();
      expect(getEl('z-empty-state')?.textContent).toContain('Keine Branches gefunden');

      setTextInput(searchSelector, '');
      expect(getRowBranchNames()).toHaveLength(5);
    });

    it('toggles remote branches visibility and combines cleanly with search filtering', () => {
      expect(getCheckboxInput('Remote-Branches anzeigen').checked).toBe(true);
      expect(getRowBranchNames()).toEqual([
        'main',
        'develop',
        'feature/auth',
        'origin/release/v2',
        'origin/stale',
      ]);

      setCheckbox('Remote-Branches anzeigen', false);
      expect(component.showRemoteBranches()).toBe(false);
      expect(getRowBranchNames()).toEqual(['main', 'develop', 'feature/auth']);

      setTextInput('input[aria-label="Branches filtern"]', 'release');
      expect(getRows()).toHaveLength(0);
      expect(getEl('z-empty-state')).not.toBeNull();

      setCheckbox('Remote-Branches anzeigen', true);
      expect(getRowBranchNames()).toEqual(['origin/release/v2']);
    });
  });

  describe('create branch and merge options', () => {
    beforeEach(async () => {
      await mount({ layerId: 'layer-web' });
    });

    it('creates and checks out a new branch, emits mutated, and reloads branches', async () => {
      const mutatedSpy = vi.fn<() => void>();
      const sub = component.mutated.subscribe(mutatedSpy);
      const submitBtn = getButtonIn(getAll<HTMLElement>('z-panel')[0], 'Erstellen & auschecken');

      expect(submitBtn.disabled).toBe(true);
      setTextInput('#gbp-new-branch', '   ');
      expect(submitBtn.disabled).toBe(true);

      setTextInput('#gbp-new-branch', '  feature/new-ui  ');
      setTextInput('#gbp-new-start', '  develop  ');
      expect(submitBtn.disabled).toBe(false);

      submitBtn.click();
      fixture.detectChanges();

      expect(component.creatingBranch()).toBe(true);
      const req = httpMock.expectOne('/api/workspaces/ws-1/forge/branches/switch');
      expect(req.request.method).toBe('POST');
      expect(req.request.body).toEqual({
        layerId: 'layer-web',
        branch: 'feature/new-ui',
        create: true,
        startPoint: 'develop',
      });
      req.flush({
        ok: true,
        operation: 'switch',
        branch: 'feature/new-ui',
        output: 'Switched to a new branch feature/new-ui',
      } satisfies GitSyncResult);

      await flushMicrotasks(2);
      await flushReload(
        [...sampleBranches(), makeBranch({ name: 'feature/new-ui' })],
        'ws-1',
        'layer-web',
      );

      expect(component.creatingBranch()).toBe(false);
      expect(component.newBranchName()).toBe('');
      expect(component.newBranchStartPoint()).toBe('');
      expect(mutatedSpy).toHaveBeenCalledTimes(1);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Branch „feature/new-ui“ erstellt und ausgecheckt.',
      );
      expect(getEl('[aria-label="Branch-Aktionsausgabe"]')?.textContent).toContain(
        'Switched to a new branch feature/new-ui',
      );
      sub.unsubscribe();
    });

    it('keeps --no-ff and --squash merge options mutually exclusive', () => {
      setCheckbox('--no-ff', true);
      expect(component.mergeNoFf()).toBe(true);
      expect(component.mergeSquash()).toBe(false);

      setCheckbox('--squash', true);
      expect(component.mergeNoFf()).toBe(false);
      expect(component.mergeSquash()).toBe(true);

      setCheckbox('--no-ff', true);
      expect(component.mergeNoFf()).toBe(true);
      expect(component.mergeSquash()).toBe(false);
    });
  });

  describe('branch row actions', () => {
    beforeEach(async () => {
      await mount({
        layerId: 'layer-api',
        instances: [makeInstance({ id: 'gh-1', name: 'Zenit GH', provider: 'github' })],
      });
    });

    it('checks out local and remote branches, emits mutated on success, and shows failure alert', async () => {
      const mutatedSpy = vi.fn<() => void>();
      const sub = component.mutated.subscribe(mutatedSpy);

      const remoteCheckoutBtn = getRowButton('origin/release/v2', 'Checkout');
      expect(remoteCheckoutBtn).not.toBeNull();
      remoteCheckoutBtn?.click();
      fixture.detectChanges();

      expect(component.branchActionKey()).toBe('checkout:refs/remotes/origin/release/v2');
      expect(remoteCheckoutBtn?.getAttribute('aria-busy')).toBe('true');
      expect(getRowButton('feature/auth', 'Merge')?.disabled).toBe(true);

      const remoteReq = httpMock.expectOne('/api/workspaces/ws-1/forge/branches/switch');
      expect(remoteReq.request.method).toBe('POST');
      expect(remoteReq.request.body).toEqual({
        layerId: 'layer-api',
        branch: 'release/v2',
        create: false,
      });
      remoteReq.flush({
        ok: true,
        operation: 'switch',
        branch: 'release/v2',
        output: 'Switched to branch release/v2',
      } satisfies GitSyncResult);

      await flushMicrotasks(2);
      await flushReload(sampleBranches(), 'ws-1', 'layer-api');

      expect(component.branchActionKey()).toBe('');
      expect(mutatedSpy).toHaveBeenCalledTimes(1);
      expect(toastMock.success).toHaveBeenCalledWith('Auf Branch „release/v2“ gewechselt.');
      expect(getEl('[aria-label="Branch-Aktionsausgabe"]')?.textContent).toContain('Erfolgreich');

      getRowButton('feature/auth', 'Checkout')?.click();
      const failReq = httpMock.expectOne('/api/workspaces/ws-1/forge/branches/switch');
      expect(failReq.request.body).toEqual({
        layerId: 'layer-api',
        branch: 'feature/auth',
        create: false,
      });
      failReq.flush({
        ok: false,
        operation: 'switch',
        error: 'Uncommitted changes block checkout',
      } satisfies GitSyncResult);
      await flushMicrotasks();
      fixture.detectChanges();

      expect(mutatedSpy).toHaveBeenCalledTimes(1);
      expect(component.branchActionKey()).toBe('');
      expect(toastMock.error).toHaveBeenCalledWith('Uncommitted changes block checkout');

      const region = requireEl<HTMLElement>(
        '[aria-label="Branch-Aktionsausgabe"]',
        'feedback region',
      );
      expect(region.textContent).toContain('Fehlgeschlagen');
      expect(region.querySelector('z-alert[role="alert"]')?.textContent).toContain(
        'Uncommitted changes block checkout',
      );

      getButtonIn(region, 'Schließen').click();
      fixture.detectChanges();
      expect(component.branchFeedback()).toBeNull();
      expect(getEl('[aria-label="Branch-Aktionsausgabe"]')).toBeNull();
      sub.unsubscribe();
    });

    it('merges a branch with selected flags, handles errors, and emits mutated on success', async () => {
      const mutatedSpy = vi.fn<() => void>();
      const sub = component.mutated.subscribe(mutatedSpy);

      setCheckbox('--no-ff', true);
      getRowButton('feature/auth', 'Merge')?.click();
      fixture.detectChanges();

      expect(component.branchActionKey()).toBe('merge:refs/heads/feature/auth');
      const mergeReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/merge');
      expect(mergeReq.request.method).toBe('POST');
      expect(mergeReq.request.body).toEqual({
        layerId: 'layer-api',
        branch: 'feature/auth',
        noFf: true,
        squash: false,
      });
      mergeReq.flush({
        action: 'merge',
        success: true,
        output: 'Merge made by the ort strategy.',
      } satisfies GitActionResult);

      await flushMicrotasks(2);
      await flushReload(sampleBranches(), 'ws-1', 'layer-api');

      expect(component.branchActionKey()).toBe('');
      expect(mutatedSpy).toHaveBeenCalledTimes(1);
      expect(toastMock.success).toHaveBeenCalledWith('Branch „feature/auth“ erfolgreich gemergt.');

      setCheckbox('--squash', true);
      getRowButton('develop', 'Merge')?.click();
      const errReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/merge');
      expect(errReq.request.body).toEqual({
        layerId: 'layer-api',
        branch: 'develop',
        noFf: false,
        squash: true,
      });
      errReq.flush(
        { error: 'Merge-Konflikt erkannt' },
        { status: 409, statusText: 'Conflict' },
      );
      await flushMicrotasks();
      fixture.detectChanges();

      expect(mutatedSpy).toHaveBeenCalledTimes(1);
      expect(toastMock.error).toHaveBeenCalledWith('Merge-Konflikt erkannt');
      expect(getEl('[aria-label="Branch-Aktionsausgabe"]')?.textContent).toContain(
        'Merge-Konflikt erkannt',
      );
      sub.unsubscribe();
    });

    it('rebases onto a branch and emits mutated on success', async () => {
      const mutatedSpy = vi.fn<() => void>();
      const sub = component.mutated.subscribe(mutatedSpy);

      getRowButton('develop', 'Rebase')?.click();
      fixture.detectChanges();

      expect(component.branchActionKey()).toBe('rebase:refs/heads/develop');
      const rebaseReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/rebase');
      expect(rebaseReq.request.method).toBe('POST');
      expect(rebaseReq.request.body).toEqual({
        layerId: 'layer-api',
        onto: 'develop',
      });
      rebaseReq.flush({
        action: 'rebase',
        success: true,
        output: 'Successfully rebased.',
      } satisfies GitActionResult);

      await flushMicrotasks(2);
      await flushReload(sampleBranches(), 'ws-1', 'layer-api');

      expect(component.branchActionKey()).toBe('');
      expect(mutatedSpy).toHaveBeenCalledTimes(1);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Aktueller Branch erfolgreich auf „develop“ rebased.',
      );
      sub.unsubscribe();
    });

    it('opens rename dialog, switches cleanly against delete dialog, and emits feedback and mutated', async () => {
      const mutatedSpy = vi.fn<() => void>();
      const sub = component.mutated.subscribe(mutatedSpy);

      getRowButton('feature/auth', 'Löschen')?.click();
      fixture.detectChanges();
      expect(component.deletingBranch()?.name).toBe('feature/auth');
      expect(getEl('div[role="alertdialog"]')).not.toBeNull();

      getRowButton('feature/auth', 'Umbenennen')?.click();
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.deletingBranch()).toBeNull();
      expect(component.renamingBranch()).toBe('feature/auth');
      expect(getEl('div[role="alertdialog"]')).toBeNull();

      const renameForm = requireEl<HTMLFormElement>('app-git-branch-dialogs form', 'rename form');
      const saveBtn = getButtonIn(renameForm, 'Umbenennen speichern');
      expect(saveBtn.disabled).toBe(true);

      await fixture.whenStable();
      setTextInput('#gbd-rename-input', 'feature/oauth');
      expect(saveBtn.disabled).toBe(false);

      saveBtn.click();
      fixture.detectChanges();

      const renameReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/branches/rename');
      expect(renameReq.request.method).toBe('POST');
      expect(renameReq.request.body).toEqual({
        layerId: 'layer-api',
        oldName: 'feature/auth',
        newName: 'feature/oauth',
      });
      renameReq.flush({
        action: 'rename',
        success: true,
        output: 'Branch renamed.',
      } satisfies GitActionResult);

      await flushMicrotasks(2);
      await flushReload(sampleBranches(), 'ws-1', 'layer-api');

      expect(component.renamingBranch()).toBe('');
      expect(mutatedSpy).toHaveBeenCalledTimes(1);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Branch „feature/auth“ in „feature/oauth“ umbenannt.',
      );
      expect(component.branchFeedback()).toEqual({
        title: 'Branch „feature/auth“ → „feature/oauth“',
        ok: true,
        output: 'Branch renamed.',
        error: undefined,
      });

      getRowButton('develop', 'Umbenennen')?.click();
      fixture.detectChanges();
      getButtonIn(
        requireEl<HTMLFormElement>('app-git-branch-dialogs form', 'rename form'),
        'Abbrechen',
      ).click();
      fixture.detectChanges();
      expect(component.renamingBranch()).toBe('');
      sub.unsubscribe();
    });

    it('opens delete dialog for local branch, sends options, and emits feedback and mutated', async () => {
      const mutatedSpy = vi.fn<() => void>();
      const sub = component.mutated.subscribe(mutatedSpy);

      getRowButton('feature/auth', 'Löschen')?.click();
      await flushMicrotasks();
      fixture.detectChanges();

      const dialog = requireEl<HTMLElement>('div[role="alertdialog"]', 'delete dialog');
      expect(dialog.textContent).toContain('Branch „feature/auth“ löschen');
      expect(getCheckboxInput('Auch auf Remote löschen (Token)').checked).toBe(false);

      setCheckbox('Force löschen (-D)', true);
      setCheckbox('Auch auf Remote löschen (Token)', true);
      setCheckbox('Token-Auth über HTTPS erzwingen', true);

      const instanceSelect = requireEl<HTMLSelectElement>('#gbd-del-inst', 'forge instance select');
      instanceSelect.value = 'gh-1';
      instanceSelect.dispatchEvent(new Event('change'));
      fixture.detectChanges();

      getButtonIn(dialog, 'Branch endgültig löschen').click();
      fixture.detectChanges();

      const deleteReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/branches/delete');
      expect(deleteReq.request.method).toBe('POST');
      expect(deleteReq.request.body).toEqual({
        layerId: 'layer-api',
        branch: 'feature/auth',
        force: true,
        deleteRemote: true,
        remote: undefined,
        instanceId: 'gh-1',
        useTokenHttps: true,
      });
      deleteReq.flush({
        local: { success: true, output: 'Deleted local branch' },
        remote: { ok: true, operation: 'delete', output: 'Deleted remote branch' },
      } satisfies DeleteBranchResponse);

      await flushMicrotasks(2);
      await flushReload(sampleBranches(), 'ws-1', 'layer-api');

      expect(component.deletingBranch()).toBeNull();
      expect(mutatedSpy).toHaveBeenCalledTimes(1);
      expect(toastMock.success).toHaveBeenCalledWith(
        'Branch „feature/auth“ lokal und auf Remote gelöscht.',
      );
      expect(component.branchFeedback()).toEqual({
        title: 'Branch „feature/auth“ löschen',
        ok: true,
        output: 'Deleted local branch\nDeleted remote branch',
        error: undefined,
      });
      sub.unsubscribe();
    });

    it('defaults remote delete on for remote branches and surfaces partial delete failure', async () => {
      const mutatedSpy = vi.fn<() => void>();
      const sub = component.mutated.subscribe(mutatedSpy);

      getRowButton('origin/stale', 'Löschen')?.click();
      await flushMicrotasks();
      fixture.detectChanges();

      expect(getCheckboxInput('Auch auf Remote löschen (Token)').checked).toBe(true);

      const dialog = requireEl<HTMLElement>('div[role="alertdialog"]', 'delete dialog');
      getButtonIn(dialog, 'Branch endgültig löschen').click();
      fixture.detectChanges();

      const deleteReq = httpMock.expectOne('/api/workspaces/ws-1/git/client/branches/delete');
      expect(deleteReq.request.body).toEqual({
        layerId: 'layer-api',
        branch: 'stale',
        force: false,
        deleteRemote: true,
        remote: 'origin',
        instanceId: undefined,
        useTokenHttps: false,
      });
      deleteReq.flush({
        local: { success: true, output: 'Removed tracking ref' },
        remote: { ok: false, operation: 'delete', error: 'Branch protected on remote' },
      } satisfies DeleteBranchResponse);

      await flushMicrotasks(2);
      await flushReload(sampleBranches(), 'ws-1', 'layer-api');

      expect(component.deletingBranch()?.name).toBe('origin/stale');
      expect(mutatedSpy).toHaveBeenCalledTimes(1);
      expect(toastMock.error).toHaveBeenCalledWith('Branch protected on remote');
      expect(component.branchFeedback()).toEqual({
        title: 'Branch „origin/stale“ löschen',
        ok: false,
        output: 'Removed tracking ref',
        error: 'Branch protected on remote',
      });

      getButtonIn(dialog, 'Abbrechen').click();
      fixture.detectChanges();
      expect(component.deletingBranch()).toBeNull();
      sub.unsubscribe();
    });
  });
});
