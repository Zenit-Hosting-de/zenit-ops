import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { computed, signal } from '@angular/core';
import type { Signal, WritableSignal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Mock } from 'vitest';
import { ZTheme, ZToast } from 'zenit-ui';
import type { ZToastOptions } from 'zenit-ui';
import { CommandPaletteComponent } from './command-palette.component';
import {
  LIVE_SEARCH_DEBOUNCE_MS,
  MAX_MRU_ITEMS,
  MRU_STORAGE_KEY,
  SPECIALIST_AUDIT_ACTIONS,
} from './command-palette.util';
import type { PaletteCommand } from './command-palette.util';
import type {
  GlobalSearchHit,
  GlobalSearchResponse,
  PipelineRun,
  ProviderStatus,
  SubagentRun,
  UpdateCheckResult,
  UserFavorite,
  Workspace,
} from './models';
import { NotificationsService } from './notifications.service';
import { WorkstationStateService } from './stream.service';

interface MockWorkstationStateService {
  workspaces: WritableSignal<Workspace[]>;
  selectedWorkspaceId: WritableSignal<string>;
  selectedWorkspace: Signal<Workspace | null>;
  selectedWorkspaceIdResolved: Signal<string>;
  providers: WritableSignal<ProviderStatus[]>;
  activeProvider: WritableSignal<string>;
  activePipelineRuns: WritableSignal<PipelineRun[]>;
  selectWorkspace: ReturnType<typeof vi.fn<(id: string, syncUrl?: boolean) => void>>;
  switchProvider: ReturnType<typeof vi.fn<(id: string) => Promise<void>>>;
  refreshWorkspaces: ReturnType<typeof vi.fn<() => Promise<void>>>;
  refreshUpdateStatus: ReturnType<typeof vi.fn<() => Promise<UpdateCheckResult | null>>>;
}

interface MockNotificationsService {
  supported: boolean;
  enabled: WritableSignal<boolean>;
  unreadCount: WritableSignal<number>;
  openDrawer: ReturnType<typeof vi.fn<() => void>>;
  toggle: ReturnType<typeof vi.fn<() => Promise<boolean>>>;
}

interface MockTheme {
  scheme: WritableSignal<string>;
  setScheme: ReturnType<typeof vi.fn<(id: string) => boolean>>;
}

interface MockToast {
  show: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  info: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  success: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  warning: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  error: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
}

function makeWorkspace(id: string, name: string, overrides: Partial<Workspace> = {}): Workspace {
  return {
    id,
    name,
    path: `/srv/${id}`,
    group: 'Core',
    defaultProvider: 'claude-code',
    createdAt: '2026-12-27T09:00:00.000Z',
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

function makeProvider(id: string, overrides: Partial<ProviderStatus> = {}): ProviderStatus {
  return {
    id,
    name: id,
    binary: id,
    found: true,
    version: '1.0.0',
    flags: [],
    ...overrides,
  };
}

function makePipelineRun(id: string, overrides: Partial<PipelineRun> = {}): PipelineRun {
  return {
    id,
    workspaceId: 'ws-1',
    ticket: `Ticket ${id}`,
    startLayer: 'backend',
    status: 'AWAITING_APPROVAL',
    useWorktrees: true,
    hopCount: 0,
    maxHops: 4,
    autoRetry: false,
    createdAt: '2026-12-27T11:00:00.000Z',
    updatedAt: '2026-12-27T11:05:00.000Z',
    layerOrder: ['backend', 'frontend'],
    layers: {},
    history: [],
    ...overrides,
  };
}

function makeFavorite(id: string, overrides: Partial<UserFavorite> = {}): UserFavorite {
  return {
    id,
    kind: 'route',
    refId: 'nav-pipelines',
    label: 'Pipelines & Ebenen',
    subtitle: 'Multi-Layer-Pipelines, Steuerer-Hub, Freigaben & Linked PRs',
    route: '/pipelines',
    icon: 'alt_route',
    ...overrides,
  };
}

function makeSearchHit(id: string, overrides: Partial<GlobalSearchHit> = {}): GlobalSearchHit {
  return {
    id,
    kind: 'task',
    title: `Treffer ${id}`,
    subtitle: 'Sprint Board',
    workspaceId: 'ws-1',
    workspaceName: 'Alpha',
    route: '/tasks',
    ...overrides,
  };
}

function makeSubagentRun(id: string, subagentId: string): SubagentRun {
  return {
    id,
    jobId: `job-${id}`,
    workspaceId: 'ws-1',
    spanId: `span-${id}`,
    subagentId,
    repoPath: '/srv/ws-1',
    workDir: '/srv/ws-1',
    provider: 'claude-code',
    prompt: 'Audit',
    status: 'RUNNING',
    createdAt: '2026-12-27T12:00:00.000Z',
    runtimeSec: 0,
  };
}

async function flushMicrotasks(turns = 4): Promise<void> {
  for (let i = 0; i < turns; i += 1) {
    await Promise.resolve();
  }
}

describe('CommandPaletteComponent', () => {
  let activeFixture: ComponentFixture<CommandPaletteComponent> | null = null;
  let fixture: ComponentFixture<CommandPaletteComponent>;
  let component: CommandPaletteComponent;
  let httpMock: HttpTestingController;
  let router: Router;
  let navigateByUrlSpy: Mock<Router['navigateByUrl']>;
  let navigateSpy: Mock<Router['navigate']>;
  let stateMock: MockWorkstationStateService;
  let notificationsMock: MockNotificationsService;
  let themeMock: MockTheme;
  let toastMock: MockToast;
  let scrollIntoViewSpy: ReturnType<typeof vi.fn<(arg?: boolean | ScrollIntoViewOptions) => void>>;
  let originalScrollIntoView: PropertyDescriptor | undefined;

  function createStateMock(
    initialWorkspaces: Workspace[] = [makeWorkspace('ws-1', 'Alpha'), makeWorkspace('ws-2', 'Beta')],
    initialSelectedId = 'ws-1',
  ): MockWorkstationStateService {
    const workspaces = signal<Workspace[]>(initialWorkspaces);
    const selectedWorkspaceId = signal<string>(initialSelectedId);
    const selectedWorkspace = computed<Workspace | null>(() => {
      const list = workspaces();
      if (!list.length) return null;
      return list.find((ws) => ws.id === selectedWorkspaceId()) ?? list[0];
    });
    const selectedWorkspaceIdResolved = computed<string>(() => selectedWorkspace()?.id ?? '');

    return {
      workspaces,
      selectedWorkspaceId,
      selectedWorkspace,
      selectedWorkspaceIdResolved,
      providers: signal<ProviderStatus[]>([
        makeProvider('claude-code', { name: 'Claude Code', binary: 'claude' }),
      ]),
      activeProvider: signal<string>('claude-code'),
      activePipelineRuns: signal<PipelineRun[]>([]),
      selectWorkspace: vi.fn<(id: string, syncUrl?: boolean) => void>((id) => {
        selectedWorkspaceId.set(id);
      }),
      switchProvider: vi.fn<(id: string) => Promise<void>>().mockResolvedValue(undefined),
      refreshWorkspaces: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
      refreshUpdateStatus: vi.fn<() => Promise<UpdateCheckResult | null>>().mockResolvedValue(null),
    };
  }

  function setup(options?: {
    workspaces?: Workspace[];
    selectedWorkspaceId?: string;
    scheme?: string;
  }): void {
    if (activeFixture) {
      activeFixture.destroy();
      activeFixture = null;
    }
    TestBed.resetTestingModule();

    stateMock = createStateMock(options?.workspaces, options?.selectedWorkspaceId);
    notificationsMock = {
      supported: true,
      enabled: signal<boolean>(false),
      unreadCount: signal<number>(0),
      openDrawer: vi.fn<() => void>(),
      toggle: vi.fn<() => Promise<boolean>>().mockResolvedValue(false),
    };
    const scheme = signal<string>(options?.scheme ?? 'dark');
    themeMock = {
      scheme,
      setScheme: vi.fn<(id: string) => boolean>((id) => {
        scheme.set(id);
        return true;
      }),
    };
    toastMock = {
      show: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(1),
      info: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(2),
      success: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(3),
      warning: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(4),
      error: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(5),
    };

    TestBed.configureTestingModule({
      imports: [CommandPaletteComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: WorkstationStateService, useValue: stateMock },
        { provide: NotificationsService, useValue: notificationsMock },
        { provide: ZTheme, useValue: themeMock },
        { provide: ZToast, useValue: toastMock },
      ],
    });

    httpMock = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
    navigateByUrlSpy = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
    navigateSpy = vi.spyOn(router, 'navigate').mockResolvedValue(true);

    fixture = TestBed.createComponent(CommandPaletteComponent);
    activeFixture = fixture;
    component = fixture.componentInstance;
    fixture.detectChanges();
  }

  function host(): HTMLElement {
    return fixture.nativeElement as HTMLElement;
  }

  function searchInput(): HTMLInputElement | null {
    return host().querySelector<HTMLInputElement>('input.cp-search__input');
  }

  function optionItems(): HTMLElement[] {
    return Array.from(host().querySelectorAll<HTMLElement>('.cp-item'));
  }

  function starButtonFor(labelSubstring: string): HTMLButtonElement {
    const row = optionItems().find((el) =>
      el.querySelector('.cp-item__label')?.textContent?.includes(labelSubstring),
    );
    const btn = row?.querySelector<HTMLButtonElement>('button.cp-star-btn');
    if (!btn) {
      throw new Error(`Expected star button for command matching "${labelSubstring}"`);
    }
    return btn;
  }

  function findCommand(id: string): PaletteCommand {
    const found = component.filteredCommands().find((cmd) => cmd.id === id);
    if (!found) {
      throw new Error(`Expected command "${id}" to be present in filteredCommands`);
    }
    return found;
  }

  function dispatchDocKey(key: string, init: KeyboardEventInit = {}): KeyboardEvent {
    const event = new KeyboardEvent('keydown', { key, cancelable: true, ...init });
    document.dispatchEvent(event);
    fixture.detectChanges();
    return event;
  }

  function typeQuery(value: string): void {
    const input = searchInput();
    if (!input) {
      throw new Error('Expected search input to be rendered');
    }
    input.value = value;
    input.dispatchEvent(new Event('input'));
    fixture.detectChanges();
  }

  async function openPalette(favorites: UserFavorite[] = []): Promise<void> {
    component.open();
    fixture.detectChanges();
    const req = httpMock.expectOne('/api/user/favorites');
    expect(req.request.method).toBe('GET');
    req.flush({ favorites });
    await flushMicrotasks();
    fixture.detectChanges();
  }

  function flushFavoritesLoad(favorites: UserFavorite[] = []): void {
    const req = httpMock.expectOne('/api/user/favorites');
    expect(req.request.method).toBe('GET');
    req.flush({ favorites });
  }

  beforeEach(() => {
    localStorage.clear();
    originalScrollIntoView = Object.getOwnPropertyDescriptor(
      HTMLElement.prototype,
      'scrollIntoView',
    );
    scrollIntoViewSpy = vi.fn<(arg?: boolean | ScrollIntoViewOptions) => void>();
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', {
      configurable: true,
      writable: true,
      value: scrollIntoViewSpy,
    });
    setup();
  });

  afterEach(() => {
    if (activeFixture) {
      activeFixture.destroy();
      activeFixture = null;
    }
    httpMock.verify();
    vi.useRealTimers();
    if (originalScrollIntoView) {
      Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', originalScrollIntoView);
    } else {
      Reflect.deleteProperty(HTMLElement.prototype, 'scrollIntoView');
    }
    vi.restoreAllMocks();
    localStorage.clear();
    TestBed.resetTestingModule();
  });

  describe('open, close, toggle, and dismissal', () => {
    it('stays hidden when closed and ignores navigation keys while closed', () => {
      expect(host().querySelector('.cp-backdrop')).toBeNull();
      expect(host().querySelector('.cp-dialog')).toBeNull();

      for (const key of ['Escape', 'ArrowDown', 'ArrowUp', 'Enter']) {
        const event = dispatchDocKey(key);
        expect(event.defaultPrevented).toBe(false);
      }
      expect(navigateByUrlSpy).not.toHaveBeenCalled();
    });

    it('opens dialog, emits opened, resets state, focuses search input, and loads favorites', async () => {
      const openedSpy = vi.fn<() => void>();
      component.opened.subscribe(openedSpy);
      component.query.set('stale');
      component.activeIndex.set(3);
      component.searchHits.set([makeSearchHit('h-old')]);
      component.searchLoading.set(true);

      await openPalette();

      expect(openedSpy).toHaveBeenCalledTimes(1);
      expect(component.isOpen()).toBe(true);
      expect(component.query()).toBe('');
      expect(component.activeIndex()).toBe(0);
      expect(component.searchHits()).toEqual([]);
      expect(component.searchLoading()).toBe(false);

      const dialog = host().querySelector<HTMLElement>('.cp-dialog');
      expect(dialog?.getAttribute('role')).toBe('dialog');
      expect(dialog?.getAttribute('aria-modal')).toBe('true');
      expect(dialog?.getAttribute('aria-label')).toBe('Befehlspalette');

      const input = searchInput();
      expect(input).not.toBeNull();
      expect(input?.getAttribute('role')).toBe('combobox');
      expect(input?.getAttribute('aria-controls')).toBe('cp-command-list');
      expect(document.activeElement).toBe(input);
    });

    it('toggles via toggle(), Ctrl+K, and Meta+K, and ignores Alt+K', async () => {
      const openedSpy = vi.fn<() => void>();
      component.opened.subscribe(openedSpy);

      const altEvent = dispatchDocKey('k', { ctrlKey: true, altKey: true });
      expect(altEvent.defaultPrevented).toBe(false);
      expect(component.isOpen()).toBe(false);

      const ctrlKOpen = dispatchDocKey('k', { ctrlKey: true });
      expect(ctrlKOpen.defaultPrevented).toBe(true);
      expect(component.isOpen()).toBe(true);
      expect(openedSpy).toHaveBeenCalledTimes(1);
      flushFavoritesLoad();
      await flushMicrotasks();

      const metaKClose = dispatchDocKey('K', { metaKey: true });
      expect(metaKClose.defaultPrevented).toBe(true);
      expect(component.isOpen()).toBe(false);

      component.toggle();
      fixture.detectChanges();
      expect(component.isOpen()).toBe(true);
      expect(openedSpy).toHaveBeenCalledTimes(2);
      flushFavoritesLoad();
      await flushMicrotasks();

      component.toggle();
      fixture.detectChanges();
      expect(component.isOpen()).toBe(false);
    });

    it('dismisses on Escape and backdrop click but stays open on inner dialog click', async () => {
      // Template has no close button; dismissal is handled via Escape, backdrop click, shortcut toggle, or command execution.
      await openPalette();

      const dialog = host().querySelector<HTMLElement>('.cp-dialog');
      dialog?.click();
      fixture.detectChanges();
      expect(component.isOpen()).toBe(true);

      const backdrop = host().querySelector<HTMLElement>('.cp-backdrop');
      backdrop?.click();
      fixture.detectChanges();
      expect(component.isOpen()).toBe(false);
      expect(host().querySelector('.cp-dialog')).toBeNull();

      await openPalette();
      const escEvent = dispatchDocKey('Escape');
      expect(escEvent.defaultPrevented).toBe(true);
      expect(component.isOpen()).toBe(false);
      expect(host().querySelector('.cp-dialog')).toBeNull();
    });

    it('emits openQuickLaunch and toggleSidebar outputs when executing quick actions', async () => {
      const quickLaunchSpy = vi.fn<() => void>();
      const sidebarSpy = vi.fn<() => void>();
      component.openQuickLaunch.subscribe(quickLaunchSpy);
      component.toggleSidebar.subscribe(sidebarSpy);

      await openPalette();
      component.executeCommand(findCommand('action-quick-launch'));
      expect(component.isOpen()).toBe(false);
      expect(quickLaunchSpy).toHaveBeenCalledTimes(1);

      await openPalette();
      component.executeCommand(findCommand('action-toggle-sidebar'));
      expect(component.isOpen()).toBe(false);
      expect(sidebarSpy).toHaveBeenCalledTimes(1);
    });
  });

  describe('keyboard navigation and active option ID tracking', () => {
    it('tracks activeOptionId, wraps on ArrowDown/ArrowUp, scrolls into view, and tracks mouseenter', async () => {
      await openPalette();
      const count = component.filteredCommands().length;
      expect(count).toBeGreaterThan(2);

      const input = searchInput();
      expect(component.activeOptionId()).toBe('cp-opt-0');
      expect(input?.getAttribute('aria-activedescendant')).toBe('cp-opt-0');
      expect(optionItems()[0].getAttribute('aria-selected')).toBe('true');
      expect(optionItems()[0].classList.contains('cp-item--active')).toBe(true);

      const upWrap = dispatchDocKey('ArrowUp');
      await flushMicrotasks();
      expect(upWrap.defaultPrevented).toBe(true);
      expect(component.activeIndex()).toBe(count - 1);
      expect(component.activeOptionId()).toBe(`cp-opt-${count - 1}`);
      expect(input?.getAttribute('aria-activedescendant')).toBe(`cp-opt-${count - 1}`);
      expect(optionItems()[count - 1].classList.contains('cp-item--active')).toBe(true);
      expect(scrollIntoViewSpy).toHaveBeenCalledWith({ block: 'nearest' });

      scrollIntoViewSpy.mockClear();
      const downWrap = dispatchDocKey('ArrowDown');
      await flushMicrotasks();
      expect(downWrap.defaultPrevented).toBe(true);
      expect(component.activeIndex()).toBe(0);
      expect(component.activeOptionId()).toBe('cp-opt-0');
      expect(scrollIntoViewSpy).toHaveBeenCalledWith({ block: 'nearest' });

      optionItems()[2].dispatchEvent(new MouseEvent('mouseenter'));
      fixture.detectChanges();
      expect(component.activeIndex()).toBe(2);
      expect(component.activeOptionId()).toBe('cp-opt-2');
      expect(optionItems()[2].getAttribute('aria-selected')).toBe('true');
      expect(optionItems()[0].getAttribute('aria-selected')).toBe('false');
    });

    it('executes highlighted command on Enter, closes palette, navigates, and records MRU', async () => {
      await openPalette();
      typeQuery('Task-Board');
      const highlighted = component.filteredCommands()[0];
      expect(highlighted.id).toBe('nav-tasks');

      const enterEvent = dispatchDocKey('Enter');
      expect(enterEvent.defaultPrevented).toBe(true);
      expect(component.isOpen()).toBe(false);
      expect(navigateByUrlSpy).toHaveBeenCalledWith('/tasks');
      expect(component.recentIds()).toEqual(['nav-tasks']);
      expect(localStorage.getItem(MRU_STORAGE_KEY)).toBe(JSON.stringify(['nav-tasks']));
    });

    it('renders empty state and handles ArrowDown/ArrowUp/Enter safely with no matches', async () => {
      await openPalette();
      typeQuery('zzzz-no-match-9999');

      expect(component.filteredCommands()).toHaveLength(0);
      expect(component.activeOptionId()).toBeNull();
      expect(searchInput()?.getAttribute('aria-activedescendant')).toBeNull();
      expect(host().querySelector('.cp-empty')?.textContent).toContain('zzzz-no-match-9999');

      for (const key of ['ArrowDown', 'ArrowUp', 'Enter']) {
        const event = dispatchDocKey(key);
        expect(event.defaultPrevented).toBe(true);
      }
      expect(component.activeIndex()).toBe(0);
      expect(component.isOpen()).toBe(true);
    });
  });

  describe('filtering, ranking, MRU persistence, and favorites', () => {
    it('orders favorites, urgent approvals, MRU items, and remaining commands when query is empty', async () => {
      localStorage.setItem(MRU_STORAGE_KEY, JSON.stringify(['nav-tasks']));
      setup();
      stateMock.activePipelineRuns.set([
        makePipelineRun('run-app', {
          status: 'AWAITING_APPROVAL',
          pendingApproval: {
            id: 'apr-1',
            fromLayer: 'backend',
            targetLayer: 'frontend',
            request: 'Schema freigeben',
            createdAt: '2026-12-27T11:00:00.000Z',
          },
        }),
        makePipelineRun('run-blk', {
          status: 'BLOCKED',
          blockedLayer: 'devops',
          blockedReason: 'Zertifikat fehlt',
        }),
        makePipelineRun('run-ok', { status: 'RUNNING' }),
      ]);
      fixture.detectChanges();

      const pinned = makeFavorite('fav-1', {
        kind: 'route',
        refId: 'nav-pipelines',
        route: '/pipelines',
        label: 'Pipelines & Ebenen',
      });
      await openPalette([pinned]);

      const cmds = component.filteredCommands();
      expect(cmds[0].id).toBe('nav-pipelines');
      expect(cmds[0].category).toBe('Favoriten');
      expect(cmds[1].id).toBe('approval-run-app');
      expect(cmds[1].category).toBe('Freigabe');
      expect(cmds[2].id).toBe('approval-run-blk');
      expect(cmds[2].category).toBe('Freigabe');
      expect(cmds[3].id).toBe('nav-tasks');
      expect(cmds[3].category).toBe('Zuletzt');
      expect(cmds.some((c) => c.id === 'approval-run-ok')).toBe(false);

      expect(host().querySelector('.cp-section-label')?.textContent?.trim()).toBe('★ Favoriten');
      expect(component.favoriteSectionEndIndex()).toBe(0);
      expect(host().querySelector('.cp-section-divider')).not.toBeNull();
    });

    it('ranks label prefix matches ahead of keyword and subtitle matches and resets activeIndex', async () => {
      await openPalette();
      component.setActiveIndex(4);
      fixture.detectChanges();

      typeQuery('releases');
      expect(component.activeIndex()).toBe(0);
      expect(component.filteredCommands()[0].id).toBe('nav-releases');
    });

    it('ignores invalid MRU JSON, deduplicates and caps MRU entries, and skips trackMru: false commands', async () => {
      localStorage.setItem(MRU_STORAGE_KEY, '{invalid-json');
      setup();
      expect(component.recentIds()).toEqual([]);

      stateMock.activePipelineRuns.set([makePipelineRun('run-no-mru', { status: 'AWAITING_APPROVAL' })]);
      fixture.detectChanges();

      await openPalette();
      component.executeCommand(findCommand('approval-run-no-mru'));
      expect(component.recentIds()).toEqual([]);
      expect(localStorage.getItem(MRU_STORAGE_KEY)).toBe('{invalid-json');

      const idsToRun = [
        'nav-cockpit',
        'nav-repo-chats',
        'nav-mission-control',
        'nav-agents',
        'nav-pipelines',
        'nav-tasks',
        'nav-releases',
      ];
      for (const id of idsToRun) {
        await openPalette();
        component.executeCommand(findCommand(id));
      }

      const expectedAfterCap = idsToRun.slice(1).reverse();
      expect(expectedAfterCap).toHaveLength(MAX_MRU_ITEMS);
      expect(component.recentIds()).toEqual(expectedAfterCap);
      expect(localStorage.getItem(MRU_STORAGE_KEY)).toBe(JSON.stringify(expectedAfterCap));

      await openPalette();
      component.executeCommand(findCommand('nav-agents'));
      const expectedAfterPromote = [
        'nav-agents',
        ...expectedAfterCap.filter((id) => id !== 'nav-agents'),
      ];
      expect(component.recentIds()).toEqual(expectedAfterPromote);
      expect(localStorage.getItem(MRU_STORAGE_KEY)).toBe(JSON.stringify(expectedAfterPromote));
    });

    it('pins and unpins route favorites via FavoritesService without closing palette', async () => {
      await openPalette();
      const targetCmd = findCommand('nav-pipelines');
      typeQuery('Pipelines & Ebenen');

      const starBtn = starButtonFor(targetCmd.label);
      expect(starBtn.classList.contains('cp-star-btn--active')).toBe(false);
      expect(starBtn.textContent?.trim()).toBe('☆');

      const pinClick = new MouseEvent('click', { bubbles: true, cancelable: true });
      starBtn.dispatchEvent(pinClick);
      fixture.detectChanges();

      expect(pinClick.defaultPrevented).toBe(true);
      expect(component.isOpen()).toBe(true);
      expect(navigateByUrlSpy).not.toHaveBeenCalled();
      expect(component.togglingFavoriteId()).toBe('nav-pipelines');
      expect(starButtonFor(targetCmd.label).disabled).toBe(true);

      // Concurrent click while toggling is ignored.
      starButtonFor(targetCmd.label).click();

      const addReq = httpMock.expectOne('/api/user/favorites');
      expect(addReq.request.method).toBe('POST');
      const addBody = addReq.request.body as Partial<UserFavorite>;
      expect(addBody).toMatchObject({
        kind: 'route',
        refId: 'nav-pipelines',
        label: targetCmd.label,
        subtitle: targetCmd.subtitle,
        route: '/pipelines',
        icon: 'alt_route',
      });
      expect(addBody.workspaceId).toBeUndefined();

      addReq.flush({ favorite: makeFavorite('fav-pin-1') });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.togglingFavoriteId()).toBe('');
      expect(toastMock.success).toHaveBeenCalledWith(`Als Favorit gespeichert: ${targetCmd.label}`);
      const activeStar = starButtonFor(targetCmd.label);
      expect(activeStar.classList.contains('cp-star-btn--active')).toBe(true);
      expect(activeStar.textContent?.trim()).toBe('★');
      expect(activeStar.getAttribute('aria-label')).toBe(
        `Aus Favoriten entfernen: ${targetCmd.label}`,
      );

      activeStar.click();
      fixture.detectChanges();
      const removeReq = httpMock.expectOne('/api/user/favorites/fav-pin-1');
      expect(removeReq.request.method).toBe('DELETE');
      removeReq.flush({ deleted: 'fav-pin-1' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(toastMock.show).toHaveBeenCalledWith(`Aus Favoriten entfernt: ${targetCmd.label}`);
      expect(starButtonFor(targetCmd.label).classList.contains('cp-star-btn--active')).toBe(false);
    });

    it('sends workspaceId when pinning a workspace command and handles add/remove errors', async () => {
      await openPalette();
      typeQuery('Workspace wechseln: Beta');
      const wsCmd = findCommand('ws-ws-2');
      starButtonFor(wsCmd.label).click();
      fixture.detectChanges();

      const addReq = httpMock.expectOne('/api/user/favorites');
      expect(addReq.request.method).toBe('POST');
      expect(addReq.request.body).toMatchObject({
        kind: 'workspace',
        refId: 'ws-ws-2',
        workspaceId: 'ws-1',
      });
      addReq.flush({ error: 'db down' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.togglingFavoriteId()).toBe('');
      expect(toastMock.error).toHaveBeenCalledWith('Favorit konnte nicht gespeichert werden.');

      component.close();
      await openPalette([makeFavorite('fav-ws', { kind: 'workspace', refId: 'ws-ws-2', route: undefined })]);
      typeQuery('Workspace wechseln: Beta');
      starButtonFor(wsCmd.label).click();
      fixture.detectChanges();

      const removeReq = httpMock.expectOne('/api/user/favorites/fav-ws');
      expect(removeReq.request.method).toBe('DELETE');
      removeReq.flush({ error: 'cannot delete' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.togglingFavoriteId()).toBe('');
      expect(toastMock.error).toHaveBeenCalledWith('Favorit konnte nicht entfernt werden.');
    });

    it('hides star button for approval commands and navigates synthetic route favorites', async () => {
      stateMock.activePipelineRuns.set([makePipelineRun('run-star', { status: 'AWAITING_APPROVAL' })]);
      fixture.detectChanges();

      const customFav = makeFavorite('fav-custom', {
        kind: 'route',
        refId: 'custom-route',
        route: '/custom-view',
        label: 'Eigene Ansicht',
      });
      await openPalette([customFav]);

      const approvalCmd = findCommand('approval-run-star');
      expect(component.canFavorite(approvalCmd)).toBe(false);
      const approvalRow = optionItems().find((el) =>
        el.querySelector('.cp-item__label')?.textContent?.includes(approvalCmd.label),
      );
      expect(approvalRow?.querySelector('button.cp-star-btn')).toBeNull();

      const syntheticFav = findCommand('fav-fav-custom');
      component.executeCommand(syntheticFav);
      expect(navigateByUrlSpy).toHaveBeenCalledWith('/custom-view');
    });
  });

  describe('live search debounce, rendering, selection, and error handling', () => {
    beforeEach(() => {
      vi.useFakeTimers();
    });

    it('skips API calls for queries shorter than 2 trimmed chars and clears previous hits', async () => {
      await openPalette();
      component.searchHits.set([makeSearchHit('prev')]);
      component.searchLoading.set(true);

      typeQuery(' a ');
      expect(component.searchLoading()).toBe(false);
      await vi.advanceTimersByTimeAsync(LIVE_SEARCH_DEBOUNCE_MS * 2);
      httpMock.expectNone((req) => req.url.startsWith('/api/search'));
      expect(component.searchHits()).toEqual([]);
    });

    it('debounces requests, renders hits, hides star button on hits, and updates footer counter', async () => {
      await openPalette();

      typeQuery('al');
      expect(component.searchLoading()).toBe(true);
      expect(host().querySelector('.cp-footer')?.textContent).toContain('Live-Suche… ·');

      await vi.advanceTimersByTimeAsync(LIVE_SEARCH_DEBOUNCE_MS - 1);
      httpMock.expectNone((req) => req.url.startsWith('/api/search'));

      typeQuery('alpha');
      await vi.advanceTimersByTimeAsync(LIVE_SEARCH_DEBOUNCE_MS - 1);
      httpMock.expectNone((req) => req.url.startsWith('/api/search'));

      await vi.advanceTimersByTimeAsync(1);
      const req = httpMock.expectOne('/api/search?q=alpha&workspaceId=ws-1&limit=12');
      expect(req.request.method).toBe('GET');

      const response: GlobalSearchResponse = {
        query: 'alpha',
        hits: [
          makeSearchHit('h-1', {
            kind: 'pipeline',
            title: 'Alpha Live Pipeline',
            route: '/pipelines',
            badge: 'Live',
          }),
        ],
      };
      req.flush(response);
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.searchLoading()).toBe(false);
      expect(component.searchHits()).toEqual(response.hits);
      expect(host().querySelector('.cp-footer')?.textContent).toContain('1 Live ·');

      const liveRow = optionItems().find((el) =>
        el.querySelector('.cp-item__label')?.textContent?.includes('Alpha Live Pipeline'),
      );
      expect(liveRow).toBeDefined();
      expect(liveRow?.querySelector('button.cp-star-btn')).toBeNull();
    });

    it('omits workspaceId when none is selected and falls back to results when hits is absent', async () => {
      setup({ workspaces: [], selectedWorkspaceId: '' });
      await openPalette();

      typeQuery('route');
      await vi.advanceTimersByTimeAsync(LIVE_SEARCH_DEBOUNCE_MS);
      const req = httpMock.expectOne('/api/search?q=route&limit=12');
      const fallbackHit = makeSearchHit('res-1', { title: 'Fallback Hit', route: '/api-studio' });
      req.flush({ query: 'route', results: [fallbackHit] });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.searchHits()).toEqual([fallbackHit]);
      expect(component.searchLoading()).toBe(false);
    });

    it('clears hits and loading flag cleanly on live search API error', async () => {
      await openPalette();
      component.searchHits.set([makeSearchHit('stale')]);

      typeQuery('broken');
      await vi.advanceTimersByTimeAsync(LIVE_SEARCH_DEBOUNCE_MS);
      const req = httpMock.expectOne('/api/search?q=broken&workspaceId=ws-1&limit=12');
      req.flush({ error: 'search unavailable' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      fixture.detectChanges();

      expect(component.searchHits()).toEqual([]);
      expect(component.searchLoading()).toBe(false);
    });

    it('ignores stale responses when superseded by a newer query or after close', async () => {
      await openPalette();

      typeQuery('first');
      await vi.advanceTimersByTimeAsync(LIVE_SEARCH_DEBOUNCE_MS);
      const firstReq = httpMock.expectOne('/api/search?q=first&workspaceId=ws-1&limit=12');

      typeQuery('second');
      await vi.advanceTimersByTimeAsync(LIVE_SEARCH_DEBOUNCE_MS);
      const secondReq = httpMock.expectOne('/api/search?q=second&workspaceId=ws-1&limit=12');

      firstReq.flush({ query: 'first', hits: [makeSearchHit('stale-1', { title: 'Stale' })] });
      await flushMicrotasks();
      expect(component.searchHits()).toEqual([]);
      expect(component.searchLoading()).toBe(true);

      secondReq.flush({ query: 'second', hits: [makeSearchHit('fresh-2', { title: 'Fresh' })] });
      await flushMicrotasks();
      expect(component.searchHits().map((hit) => hit.id)).toEqual(['fresh-2']);
      expect(component.searchLoading()).toBe(false);

      typeQuery('closing');
      await vi.advanceTimersByTimeAsync(LIVE_SEARCH_DEBOUNCE_MS);
      const closingReq = httpMock.expectOne('/api/search?q=closing&workspaceId=ws-1&limit=12');
      component.close();
      closingReq.flush({ query: 'closing', hits: [makeSearchHit('after-close')] });
      await flushMicrotasks();
      expect(component.searchHits()).toEqual([]);
    });

    it('cancels pending debounce timer on destroy without sending a search request', async () => {
      await openPalette();
      typeQuery('teardown');
      fixture.destroy();
      activeFixture = null;

      await vi.advanceTimersByTimeAsync(LIVE_SEARCH_DEBOUNCE_MS * 2);
      httpMock.expectNone((req) => req.url.startsWith('/api/search'));
    });

    it('switches workspace, navigates with queryParams or route fallback, and records recent on hit execution', async () => {
      await openPalette();
      typeQuery('beta');
      await vi.advanceTimersByTimeAsync(LIVE_SEARCH_DEBOUNCE_MS);
      const req = httpMock.expectOne('/api/search?q=beta&workspaceId=ws-1&limit=12');
      req.flush({
        query: 'beta',
        hits: [
          makeSearchHit('h-params', {
            kind: 'task',
            title: 'Beta Task Hit',
            workspaceId: 'ws-2',
            route: '/tasks',
            queryParams: { status: 'OPEN' },
          }),
          makeSearchHit('h-default', {
            kind: 'memory',
            title: 'Unknown Workspace Hit',
            workspaceId: 'ws-unknown',
            route: '',
          }),
        ],
      });
      await flushMicrotasks();
      fixture.detectChanges();

      component.executeCommand(findCommand('live-hit-task-h-params'));
      expect(stateMock.selectWorkspace).toHaveBeenCalledWith('ws-2', false);
      expect(navigateSpy).toHaveBeenCalledWith(['/tasks'], { queryParams: { status: 'OPEN' } });
      expect(component.recentIds()).toEqual([]);

      const recentReq1 = httpMock.expectOne('/api/user/recents');
      expect(recentReq1.request.method).toBe('POST');
      expect(recentReq1.request.body).toMatchObject({
        kind: 'task',
        label: 'Beta Task Hit',
        route: '/tasks',
        workspaceId: 'ws-2',
        refId: 'h-params',
      });
      recentReq1.flush({ error: 'ignore' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();

      await openPalette();
      typeQuery('unknown');
      await vi.advanceTimersByTimeAsync(LIVE_SEARCH_DEBOUNCE_MS);
      const req2 = httpMock.expectOne('/api/search?q=unknown&workspaceId=ws-2&limit=12');
      req2.flush({
        query: 'unknown',
        hits: [
          makeSearchHit('h-default', {
            kind: 'memory',
            title: 'Unknown Workspace Hit',
            workspaceId: 'ws-unknown',
            route: '',
          }),
        ],
      });
      await flushMicrotasks();

      stateMock.selectWorkspace.mockClear();
      component.executeCommand(findCommand('live-hit-memory-h-default'));
      expect(stateMock.selectWorkspace).not.toHaveBeenCalled();
      expect(navigateByUrlSpy).toHaveBeenCalledWith('/cockpit');

      const recentReq2 = httpMock.expectOne('/api/user/recents');
      expect(recentReq2.request.body).toMatchObject({
        kind: 'memory',
        label: 'Unknown Workspace Hit',
        route: '/cockpit',
        workspaceId: 'ws-unknown',
        refId: 'h-default',
      });
      recentReq2.flush({ recent: { id: 'rec-2', kind: 'memory', label: 'Unknown Workspace Hit' } });
      await flushMicrotasks();
    });
  });

  describe('theme cycling and specialist audit dispatch', () => {
    it('cycles ZTheme through dark, light, contrast, system, and back to dark with toast and updated metadata', async () => {
      await openPalette();

      const steps: ReadonlyArray<{
        expectedBadge: string;
        expectedIcon: string;
        nextScheme: string;
        toastLabel: string;
      }> = [
        { expectedBadge: 'Dunkel', expectedIcon: 'dark_mode', nextScheme: 'light', toastLabel: 'Hell' },
        { expectedBadge: 'Hell', expectedIcon: 'light_mode', nextScheme: 'contrast', toastLabel: 'Kontrast' },
        { expectedBadge: 'Kontrast', expectedIcon: 'contrast', nextScheme: 'system', toastLabel: 'System' },
        { expectedBadge: 'System', expectedIcon: 'brightness_auto', nextScheme: 'dark', toastLabel: 'Dunkel' },
      ];

      for (const step of steps) {
        const cmd = findCommand('action-cycle-theme');
        expect(cmd.badge).toBe(step.expectedBadge);
        expect(cmd.icon).toBe(step.expectedIcon);
        expect(cmd.subtitle).toContain(`Aktuell: ${step.expectedBadge}`);

        component.executeCommand(cmd);
        fixture.detectChanges();

        expect(themeMock.setScheme).toHaveBeenLastCalledWith(step.nextScheme);
        expect(toastMock.show).toHaveBeenLastCalledWith(`Design-Modus: ${step.toastLabel}`, {
          status: 'info',
        });
      }
      expect(themeMock.scheme()).toBe('dark');
    });

    it('omits specialist audit commands when no workspace is selected', async () => {
      setup({ workspaces: [], selectedWorkspaceId: '' });
      await openPalette();

      const auditIds = component
        .allCommands()
        .filter((cmd) => cmd.category === 'Audit')
        .map((cmd) => cmd.id);
      expect(auditIds).toEqual([]);
    });

    it('dispatches specialist audit subagent, shows success toast, and navigates to /agents', async () => {
      await openPalette();
      const spec = SPECIALIST_AUDIT_ACTIONS[0];
      const auditCmd = findCommand(`audit-${spec.id}`);
      expect(auditCmd.label).toBe(`${spec.label} (Alpha)`);
      expect(auditCmd.badge).toBe(spec.badge);
      expect(auditCmd.badgeStatus).toBe(spec.badgeStatus);

      component.executeCommand(auditCmd);
      expect(component.isOpen()).toBe(false);

      const spawnReq = httpMock.expectOne('/api/workspaces/ws-1/subagents/spawn');
      expect(spawnReq.request.method).toBe('POST');
      expect(spawnReq.request.body).toEqual({
        subagent: spec.id,
        prompt: spec.prompt,
      });
      spawnReq.flush({
        run: makeSubagentRun('sub-1', spec.id),
        runtime: { workspaceId: 'ws-1', status: 'RUNNING', queue: [] },
      });
      await flushMicrotasks();

      expect(toastMock.success).toHaveBeenCalledWith(`${spec.label} für „Alpha“ gestartet`);
      expect(navigateByUrlSpy).toHaveBeenCalledWith('/agents');
    });

    it('shows backend error message or fallback toast without navigating when audit dispatch fails', async () => {
      await openPalette();
      const spec = SPECIALIST_AUDIT_ACTIONS[1];

      component.executeCommand(findCommand(`audit-${spec.id}`));
      const failWithMsg = httpMock.expectOne('/api/workspaces/ws-1/subagents/spawn');
      failWithMsg.flush(
        { error: 'Runner ausgelastet' },
        { status: 503, statusText: 'Service Unavailable' },
      );
      await flushMicrotasks();

      expect(toastMock.error).toHaveBeenCalledWith('Runner ausgelastet');
      expect(navigateByUrlSpy).not.toHaveBeenCalled();

      toastMock.error.mockClear();
      await openPalette();
      component.executeCommand(findCommand(`audit-${spec.id}`));
      const failWithoutMsg = httpMock.expectOne('/api/workspaces/ws-1/subagents/spawn');
      failWithoutMsg.error(new ProgressEvent('error'));
      await flushMicrotasks();

      expect(toastMock.error).toHaveBeenCalledWith(expect.stringContaining('Http failure'));
      expect(navigateByUrlSpy).not.toHaveBeenCalled();
    });
  });
});
