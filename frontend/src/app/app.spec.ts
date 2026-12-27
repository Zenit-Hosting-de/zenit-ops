import { computed, signal, type Signal, type WritableSignal } from '@angular/core';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { ZTheme, ZToast, type ZToastItem, type ZToastOptions } from 'zenit-ui';
import { App } from './app';
import { AuthService } from './core/auth.service';
import { FavoritesService, normalizeFavoriteRoute } from './core/favorites.service';
import type {
  BusEvent,
  PipelineRun,
  ProviderStatus,
  SystemInfo,
  SystemMetrics,
  UpdateCheckResult,
  UsageSummary,
  UserFavorite,
  Workspace,
} from './core/models';
import { NotificationsService, type AppNotification } from './core/notifications.service';
import { WorkstationStateService } from './core/stream.service';

const SIDEBAR_COLLAPSE_KEY = 'zenit.sidebar.collapsedGroups.v2';
const SIDEBAR_PANEL_COLLAPSED_KEY = 'zenit.sidebar.collapsed';

interface MockAuthService {
  readonly token: WritableSignal<string>;
  readonly authenticated: WritableSignal<boolean>;
  readonly isLocal: WritableSignal<boolean>;
  readonly checking: WritableSignal<boolean>;
  readonly lastError: WritableSignal<string>;
  readonly retryAfterSeconds: WritableSignal<number>;
  readonly verifyStoredToken: ReturnType<typeof vi.fn<() => Promise<boolean>>>;
  readonly login: ReturnType<typeof vi.fn<(code: string) => Promise<boolean>>>;
  readonly logout: ReturnType<typeof vi.fn<() => void>>;
  readonly onUnauthorized: ReturnType<typeof vi.fn<(listener: () => void) => () => void>>;
}

interface MockWorkstationStateService {
  readonly workspaces: WritableSignal<Workspace[]>;
  readonly selectedWorkspaceId: WritableSignal<string>;
  readonly selectedWorkspace: Signal<Workspace | null>;
  readonly selectedWorkspaceIdResolved: Signal<string>;
  readonly providers: WritableSignal<ProviderStatus[]>;
  readonly activeProvider: WritableSignal<string>;
  readonly systemInfo: WritableSignal<SystemInfo | null>;
  readonly updateStatus: WritableSignal<UpdateCheckResult | null>;
  readonly usageSummary: WritableSignal<UsageSummary | null>;
  readonly systemMetrics: WritableSignal<SystemMetrics | null>;
  readonly activeEvents: WritableSignal<BusEvent[]>;
  readonly activePipelineRuns: WritableSignal<PipelineRun[]>;
  readonly wsConnected: WritableSignal<boolean>;
  readonly streamMode: WritableSignal<'disconnected' | 'ws' | 'sse'>;
  readonly weeklyBudgetPercent: WritableSignal<number>;
  readonly init: ReturnType<typeof vi.fn<() => Promise<void>>>;
  readonly disconnect: ReturnType<typeof vi.fn<() => void>>;
  readonly selectWorkspace: ReturnType<typeof vi.fn<(id: string, syncUrl?: boolean) => void>>;
  readonly switchProvider: ReturnType<typeof vi.fn<(providerId: string) => Promise<void>>>;
  readonly refreshWorkspaces: ReturnType<typeof vi.fn<() => Promise<void>>>;
  readonly refreshUpdateStatus: ReturnType<
    typeof vi.fn<() => Promise<UpdateCheckResult | null>>
  >;
  readonly upsertPipelineRun: ReturnType<typeof vi.fn<(run: PipelineRun) => void>>;
}

interface MockFavoritesService {
  readonly favorites: WritableSignal<UserFavorite[]>;
  readonly loading: WritableSignal<boolean>;
  readonly routeFavorites: Signal<UserFavorite[]>;
  readonly load: ReturnType<typeof vi.fn<(force?: boolean) => Promise<UserFavorite[]>>>;
  readonly isRoutePinned: ReturnType<typeof vi.fn<(route: string) => boolean>>;
  readonly add: ReturnType<
    typeof vi.fn<(fav: Omit<UserFavorite, 'id' | 'createdAt'>) => Promise<UserFavorite | null>>
  >;
  readonly remove: ReturnType<typeof vi.fn<(id: string) => Promise<boolean>>>;
  readonly toggleRoutePin: ReturnType<
    typeof vi.fn<(route: string, label: string, icon?: string) => Promise<boolean>>
  >;
  readonly clear: ReturnType<typeof vi.fn<() => void>>;
}

interface MockNotificationsService {
  readonly supported: boolean;
  readonly enabled: WritableSignal<boolean>;
  readonly items: WritableSignal<AppNotification[]>;
  readonly unreadCount: Signal<number>;
  readonly drawerOpen: WritableSignal<boolean>;
  readonly openDrawer: ReturnType<typeof vi.fn<() => void>>;
  readonly closeDrawer: ReturnType<typeof vi.fn<() => void>>;
  readonly toggleDrawer: ReturnType<typeof vi.fn<() => void>>;
  readonly toggle: ReturnType<typeof vi.fn<() => Promise<boolean>>>;
  readonly markRead: ReturnType<typeof vi.fn<(id: string) => void>>;
  readonly markAllRead: ReturnType<typeof vi.fn<() => void>>;
  readonly dismiss: ReturnType<typeof vi.fn<(id: string) => void>>;
  readonly clearAll: ReturnType<typeof vi.fn<() => void>>;
}

interface MockZTheme {
  readonly scheme: WritableSignal<string>;
  readonly accent: WritableSignal<string>;
  readonly resolvedScheme: Signal<string>;
  readonly setScheme: ReturnType<typeof vi.fn<(id: string) => boolean>>;
  readonly setAccent: ReturnType<typeof vi.fn<(id: string) => boolean>>;
  readonly reset: ReturnType<typeof vi.fn<() => void>>;
}

interface MockZToast {
  readonly toasts: WritableSignal<readonly ZToastItem[]>;
  readonly show: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly info: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly success: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly warning: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly error: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly dismiss: ReturnType<typeof vi.fn<(id?: number) => void>>;
}

function makeWorkspace(id: string, name: string): Workspace {
  return {
    id,
    name,
    path: `/repos/${id}`,
    group: 'core',
    defaultProvider: 'claude-code',
    createdAt: '2026-01-01T00:00:00Z',
    hasHarness: true,
    hasClaudeDir: true,
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
  };
}

function makePipelineRun(overrides: Partial<PipelineRun> = {}): PipelineRun {
  return {
    id: 'run-1',
    workspaceId: 'ws-1',
    ticket: 'Implement feature',
    startLayer: 'backend',
    status: 'RUNNING',
    useWorktrees: false,
    hopCount: 0,
    maxHops: 4,
    autoRetry: true,
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    layerOrder: ['backend'],
    layers: {},
    history: [],
    ...overrides,
  };
}

function makeBusEvent(id: string, data: Record<string, unknown>): BusEvent {
  return {
    id,
    timestamp: '2026-01-01T00:00:00Z',
    workspaceId: 'ws-1',
    provider: 'claude-code',
    agentName: 'agent',
    type: 'task',
    message: 'event',
    data,
  };
}

function makeMetrics(overrides: Partial<SystemMetrics> = {}): SystemMetrics {
  return {
    timestamp: '2026-01-01T00:00:00Z',
    uptimeSeconds: 120,
    activeProcesses: 0,
    queueLength: 0,
    goRoutines: 8,
    numCpu: 4,
    cpuPercent: 12,
    processMemMb: 64,
    hostMemUsedMb: 2048,
    hostMemTotalMb: 8192,
    hostMemPercent: 25,
    activeRuns: [],
    ...overrides,
  };
}

function makeUsageSummary(todayTokens: number, todayCostUsd: number): UsageSummary {
  return {
    todayTokens,
    todayCostUsd,
    weeklyTokens: todayTokens,
    weeklyCostUsd: todayCostUsd,
    byProvider: {},
    recentRecords: [],
    budgets: {},
  };
}

describe('App', () => {
  let httpMock: HttpTestingController;
  let router: Router;
  let authMock: MockAuthService;
  let stateMock: MockWorkstationStateService;
  let favoritesMock: MockFavoritesService;
  let notificationsMock: MockNotificationsService;
  let themeMock: MockZTheme;
  let toastMock: MockZToast;

  const createApp = (
    detectChanges = true,
  ): { fixture: ComponentFixture<App>; component: App } => {
    const fixture = TestBed.createComponent(App);
    if (detectChanges) {
      fixture.detectChanges();
    }
    return { fixture, component: fixture.componentInstance };
  };

  const getEl = <T extends HTMLElement>(
    fixture: ComponentFixture<App>,
    selector: string,
  ): T | null => fixture.nativeElement.querySelector(selector) as T | null;

  beforeEach(async () => {
    localStorage.clear();

    authMock = {
      token: signal(''),
      authenticated: signal(true),
      isLocal: signal(true),
      checking: signal(false),
      lastError: signal(''),
      retryAfterSeconds: signal(0),
      verifyStoredToken: vi.fn<() => Promise<boolean>>().mockResolvedValue(true),
      login: vi.fn<(code: string) => Promise<boolean>>().mockResolvedValue(true),
      logout: vi.fn<() => void>(),
      onUnauthorized: vi.fn<(listener: () => void) => () => void>().mockReturnValue(() => undefined),
    };

    const workspacesSig = signal<Workspace[]>([makeWorkspace('ws-1', 'Zenit Ops')]);
    const selectedWorkspaceIdSig = signal<string>('ws-1');
    const selectedWorkspaceSig = computed<Workspace | null>(() => {
      const id = selectedWorkspaceIdSig();
      const list = workspacesSig();
      return list.find((w) => w.id === id) ?? list[0] ?? null;
    });
    const selectedWorkspaceIdResolvedSig = computed<string>(
      () => selectedWorkspaceSig()?.id ?? '',
    );

    stateMock = {
      workspaces: workspacesSig,
      selectedWorkspaceId: selectedWorkspaceIdSig,
      selectedWorkspace: selectedWorkspaceSig,
      selectedWorkspaceIdResolved: selectedWorkspaceIdResolvedSig,
      providers: signal<ProviderStatus[]>([]),
      activeProvider: signal<string>('claude-code'),
      systemInfo: signal<SystemInfo | null>(null),
      updateStatus: signal<UpdateCheckResult | null>(null),
      usageSummary: signal<UsageSummary | null>(null),
      systemMetrics: signal<SystemMetrics | null>(null),
      activeEvents: signal<BusEvent[]>([]),
      activePipelineRuns: signal<PipelineRun[]>([]),
      wsConnected: signal<boolean>(false),
      streamMode: signal<'disconnected' | 'ws' | 'sse'>('disconnected'),
      weeklyBudgetPercent: signal<number>(0),
      init: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
      disconnect: vi.fn<() => void>(),
      selectWorkspace: vi.fn<(id: string, syncUrl?: boolean) => void>(),
      switchProvider: vi.fn<(providerId: string) => Promise<void>>().mockResolvedValue(undefined),
      refreshWorkspaces: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
      refreshUpdateStatus: vi.fn<() => Promise<UpdateCheckResult | null>>().mockResolvedValue(null),
      upsertPipelineRun: vi.fn<(run: PipelineRun) => void>(),
    };

    const favoritesSig = signal<UserFavorite[]>([]);
    favoritesMock = {
      favorites: favoritesSig,
      loading: signal(false),
      routeFavorites: computed<UserFavorite[]>(() =>
        favoritesSig().filter((f) => f.kind === 'route' && Boolean(f.route)),
      ),
      load: vi.fn<(force?: boolean) => Promise<UserFavorite[]>>().mockResolvedValue([]),
      isRoutePinned: vi.fn<(route: string) => boolean>((route: string) => {
        const norm = normalizeFavoriteRoute(route);
        if (!norm) return false;
        return favoritesSig().some(
          (f) =>
            f.kind === 'route' &&
            (normalizeFavoriteRoute(f.route) === norm ||
              normalizeFavoriteRoute(f.refId) === norm),
        );
      }),
      add: vi
        .fn<(fav: Omit<UserFavorite, 'id' | 'createdAt'>) => Promise<UserFavorite | null>>()
        .mockResolvedValue(null),
      remove: vi.fn<(id: string) => Promise<boolean>>().mockResolvedValue(true),
      toggleRoutePin: vi
        .fn<(route: string, label: string, icon?: string) => Promise<boolean>>()
        .mockResolvedValue(true),
      clear: vi.fn<() => void>(),
    };

    const itemsSig = signal<AppNotification[]>([]);
    notificationsMock = {
      supported: true,
      enabled: signal(false),
      items: itemsSig,
      unreadCount: computed<number>(() => itemsSig().filter((item) => !item.read).length),
      drawerOpen: signal(false),
      openDrawer: vi.fn<() => void>(),
      closeDrawer: vi.fn<() => void>(),
      toggleDrawer: vi.fn<() => void>(),
      toggle: vi.fn<() => Promise<boolean>>().mockResolvedValue(false),
      markRead: vi.fn<(id: string) => void>(),
      markAllRead: vi.fn<() => void>(),
      dismiss: vi.fn<(id: string) => void>(),
      clearAll: vi.fn<() => void>(),
    };

    const schemeSig = signal<string>('dark');
    themeMock = {
      scheme: schemeSig,
      accent: signal<string>('default'),
      resolvedScheme: computed<string>(() => schemeSig()),
      setScheme: vi.fn<(id: string) => boolean>((id: string) => {
        schemeSig.set(id);
        return true;
      }),
      setAccent: vi.fn<(id: string) => boolean>().mockReturnValue(true),
      reset: vi.fn<() => void>(),
    };

    toastMock = {
      toasts: signal<readonly ZToastItem[]>([]),
      show: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(1),
      info: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(1),
      success: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(1),
      warning: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(1),
      error: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(1),
      dismiss: vi.fn<(id?: number) => void>(),
    };

    await TestBed.configureTestingModule({
      imports: [App],
      providers: [
        provideRouter([]),
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: AuthService, useValue: authMock },
        { provide: WorkstationStateService, useValue: stateMock },
        { provide: FavoritesService, useValue: favoritesMock },
        { provide: NotificationsService, useValue: notificationsMock },
        { provide: ZTheme, useValue: themeMock },
        { provide: ZToast, useValue: toastMock },
      ],
    }).compileComponents();

    httpMock = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
  });

  afterEach(() => {
    httpMock.verify();
    localStorage.clear();
  });

  describe('creation and auth lifecycle', () => {
    it('renders login view when unauthenticated and skips init when token check fails', async () => {
      authMock.authenticated.set(false);
      authMock.verifyStoredToken.mockResolvedValueOnce(false);

      const { fixture, component } = createApp();
      await Promise.resolve();

      expect(component).toBeTruthy();
      expect(getEl(fixture, 'app-login')).not.toBeNull();
      expect(getEl(fixture, 'header.ops-topbar')).toBeNull();
      expect(authMock.verifyStoredToken).toHaveBeenCalledTimes(1);
      expect(favoritesMock.load).not.toHaveBeenCalled();
      expect(stateMock.init).not.toHaveBeenCalled();
    });

    it('renders shell and initializes favorites and state when authenticated', async () => {
      const { fixture, component } = createApp();
      await Promise.resolve();

      expect(component).toBeTruthy();
      expect(getEl(fixture, 'app-login')).toBeNull();
      expect(getEl(fixture, 'header.ops-topbar')).not.toBeNull();
      expect(getEl(fixture, 'aside.ops-sidebar-col')).not.toBeNull();
      expect(getEl(fixture, 'main#inhalt')).not.toBeNull();
      expect(favoritesMock.load).toHaveBeenCalledWith();
      expect(stateMock.init).toHaveBeenCalledTimes(1);
    });

    it('forces favorites reload and initializes state on login', async () => {
      const { component } = createApp();
      await Promise.resolve();
      favoritesMock.load.mockClear();
      stateMock.init.mockClear();

      await component.onLoggedIn();

      expect(favoritesMock.load).toHaveBeenCalledWith(true);
      expect(stateMock.init).toHaveBeenCalledTimes(1);
    });

    it('clears state and favorites, logs out, and navigates to /cockpit', () => {
      const navSpy = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
      const { component } = createApp();

      component.logout();

      expect(stateMock.disconnect).toHaveBeenCalledTimes(1);
      expect(favoritesMock.clear).toHaveBeenCalledTimes(1);
      expect(authMock.logout).toHaveBeenCalledTimes(1);
      expect(navSpy).toHaveBeenCalledWith('/cockpit');
    });

    it('disconnects state on destroy', () => {
      const { fixture } = createApp();
      stateMock.disconnect.mockClear();

      fixture.destroy();

      expect(stateMock.disconnect).toHaveBeenCalledTimes(1);
    });
  });

  describe('favorites sidebar and pinning helpers', () => {
    it('extracts route paths without query strings or hash fragments', () => {
      const { component } = createApp();

      expect(component.favoriteRoutePath(undefined)).toBe('/cockpit');
      expect(component.favoriteRoutePath('')).toBe('/cockpit');
      expect(component.favoriteRoutePath('/pipelines?ws=ws-1#top')).toBe('/pipelines');
      expect(component.favoriteRoutePath('/services#overview')).toBe('/services');
    });

    it('parses favorite route query params cleanly', () => {
      const { component } = createApp();

      expect(component.favoriteRouteQueryParams(undefined)).toBeNull();
      expect(component.favoriteRouteQueryParams('/cockpit')).toBeNull();
      expect(component.favoriteRouteQueryParams('/cockpit?#top')).toBeNull();
      expect(component.favoriteRouteQueryParams('/pipelines?ws=ws-1&tab=runs#top')).toEqual({
        ws: 'ws-1',
        tab: 'runs',
      });
    });

    it('updates pinned state, route label, and tooltip reactively', () => {
      const { fixture, component } = createApp();

      component.currentPath.set('/pipelines');
      component.currentRouteTitle.set('Pipelines — Zenit Ops');

      expect(component.currentRouteLabel()).toBe('Pipelines');
      expect(component.isCurrentRoutePinned()).toBe(false);
      expect(component.pinRouteTooltip()).toBe('Pipelines in Seitenleiste anpinnen');
      expect(getEl(fixture, '#nav-group-pinned')).toBeNull();

      favoritesMock.favorites.set([
        {
          id: 'fav-1',
          kind: 'route',
          refId: '/pipelines',
          route: '/pipelines',
          label: 'Pipelines',
          icon: 'alt_route',
        },
        {
          id: 'fav-ws',
          kind: 'workspace',
          refId: 'ws-1',
          label: 'Zenit Ops',
        },
      ]);
      fixture.detectChanges();

      expect(component.isCurrentRoutePinned()).toBe(true);
      expect(component.pinRouteTooltip()).toBe('Pipelines aus Angepinnt lösen');
      expect(getEl(fixture, '#nav-group-pinned')).not.toBeNull();
    });

    it('pins, unpins, reports errors, and blocks concurrent pin toggles', async () => {
      const { component } = createApp();

      component.currentPath.set('/pipelines');
      component.currentRouteTitle.set('Pipelines — Zenit Ops');
      favoritesMock.toggleRoutePin.mockResolvedValueOnce(true);

      await component.toggleCurrentRoutePin();

      expect(favoritesMock.toggleRoutePin).toHaveBeenCalledWith(
        '/pipelines',
        'Pipelines',
        'alt_route',
      );
      expect(toastMock.success).toHaveBeenCalledWith('Angepinnt: Pipelines');
      expect(component.pinningCurrentRoute()).toBe(false);

      // Uses first path segment icon for nested routes and fallback icon for unknown routes.
      component.currentPath.set('/services/docker');
      component.currentRouteTitle.set('Docker');
      favoritesMock.toggleRoutePin.mockResolvedValueOnce(true);
      await component.toggleCurrentRoutePin();
      expect(favoritesMock.toggleRoutePin).toHaveBeenLastCalledWith(
        '/services/docker',
        'Docker',
        'layers',
      );

      component.currentPath.set('/custom-page');
      component.currentRouteTitle.set('   ');
      favoritesMock.toggleRoutePin.mockResolvedValueOnce(false);
      await component.toggleCurrentRoutePin();
      expect(favoritesMock.toggleRoutePin).toHaveBeenLastCalledWith(
        '/custom-page',
        'Seite',
        'push_pin',
      );
      expect(toastMock.error).toHaveBeenCalledWith(
        'Angepinnte Seite konnte nicht aktualisiert werden.',
      );

      // Unpin flow.
      favoritesMock.favorites.set([
        {
          id: 'fav-2',
          kind: 'route',
          refId: '/custom-page',
          route: '/custom-page',
          label: 'Seite',
        },
      ]);
      favoritesMock.toggleRoutePin.mockResolvedValueOnce(false);
      await component.toggleCurrentRoutePin();
      expect(toastMock.show).toHaveBeenCalledWith('Aus Angepinnt gelöst: Seite');

      // Guard against concurrent toggles.
      favoritesMock.toggleRoutePin.mockClear();
      component.pinningCurrentRoute.set(true);
      await component.toggleCurrentRoutePin();
      expect(favoritesMock.toggleRoutePin).not.toHaveBeenCalled();
    });
  });

  describe('navigation groups and sidebar state', () => {
    it('initializes default group collapse state and persists toggles', () => {
      const { component } = createApp();

      expect(component.isGroupCollapsed('pinned')).toBe(false);
      expect(component.isGroupCollapsed('control')).toBe(false);
      expect(component.isGroupCollapsed('knowledge')).toBe(true);
      expect(component.isGroupCollapsed('git')).toBe(true);
      expect(component.isGroupCollapsed('infra')).toBe(true);

      component.toggleGroup('knowledge');

      expect(component.isGroupCollapsed('knowledge')).toBe(false);
      const saved = JSON.parse(localStorage.getItem(SIDEBAR_COLLAPSE_KEY) ?? '{}') as Record<
        string,
        boolean
      >;
      expect(saved.knowledge).toBe(false);
      expect(saved.git).toBe(true);
    });

    it('restores collapsed groups from localStorage and ignores malformed JSON', () => {
      localStorage.setItem(
        SIDEBAR_COLLAPSE_KEY,
        JSON.stringify({ pinned: true, control: true, knowledge: false, git: false, infra: true }),
      );
      const { fixture: restoredFixture, component: restored } = createApp();

      expect(restored.isGroupCollapsed('pinned')).toBe(true);
      expect(restored.isGroupCollapsed('control')).toBe(true);
      expect(restored.isGroupCollapsed('knowledge')).toBe(false);
      expect(restored.isGroupCollapsed('git')).toBe(false);
      expect(restored.isGroupCollapsed('infra')).toBe(true);
      restoredFixture.destroy();

      localStorage.setItem(SIDEBAR_COLLAPSE_KEY, '{not-json');
      const { component: fallback } = createApp();

      expect(fallback.isGroupCollapsed('control')).toBe(false);
      expect(fallback.isGroupCollapsed('infra')).toBe(true);
    });

    it('detects active routes across static and pinned groups', () => {
      const { component } = createApp();

      favoritesMock.favorites.set([
        {
          id: 'fav-1',
          kind: 'route',
          refId: '/graph',
          route: '/graph?view=api',
          label: 'Graph',
        },
      ]);

      component.currentPath.set('/graph/details');
      expect(component.groupHasActiveRoute('pinned')).toBe(true);
      expect(component.groupHasActiveRoute('knowledge')).toBe(true);
      expect(component.groupHasActiveRoute('control')).toBe(false);
      expect(component.groupHasActiveRoute('git')).toBe(false);
      expect(component.groupHasActiveRoute('infra')).toBe(false);

      component.currentPath.set('/git-forge/pulls');
      expect(component.groupHasActiveRoute('git')).toBe(true);
      expect(component.groupHasActiveRoute('pinned')).toBe(false);
    });

    it('toggles and persists sidebar collapsed state', () => {
      localStorage.setItem(SIDEBAR_PANEL_COLLAPSED_KEY, 'true');
      const { component } = createApp();

      expect(component.sidebarCollapsed()).toBe(true);

      component.toggleSidebar();
      expect(component.sidebarCollapsed()).toBe(false);
      expect(localStorage.getItem(SIDEBAR_PANEL_COLLAPSED_KEY)).toBe('false');
    });
  });

  describe('computed signals and UI helpers', () => {
    it('formats daily tokens, cost, and clamped weekly budget width', () => {
      const { component } = createApp();

      stateMock.usageSummary.set(makeUsageSummary(1234, 3.5));
      stateMock.weeklyBudgetPercent.set(140);
      expect(component.formattedTodayTokens()).toBe('1.234');
      expect(component.formattedTodayCost()).toBe('3,50');
      expect(component.weeklyBudgetWidth()).toBe('100%');

      stateMock.usageSummary.set(makeUsageSummary(12_500, 0));
      stateMock.weeklyBudgetPercent.set(-10);
      expect(component.formattedTodayTokens()).toBe(
        new Intl.NumberFormat('de-DE', { notation: 'compact', maximumFractionDigits: 1 }).format(12_500),
      );
      expect(component.weeklyBudgetWidth()).toBe('0%');
    });

    it('tracks active pipelines, attention items, and summary text', () => {
      const { component } = createApp();
      expect(component.activePipelineCount()).toBeNull();
      expect(component.primaryAttentionRun()).toBeNull();

      const approvalRun = makePipelineRun({
        id: 'run-a',
        status: 'AWAITING_APPROVAL',
        pendingApproval: {
          id: 'appr-1',
          fromLayer: 'backend',
          targetLayer: 'frontend',
          request: 'Update client contract',
          createdAt: '2026-01-01T00:00:00Z',
        },
      });
      const blockedRun = makePipelineRun({
        id: 'run-b',
        status: 'BLOCKED',
        blockedLayer: 'qa',
        blockedReason: 'Need decision',
      });
      const runningRun = makePipelineRun({ id: 'run-c', status: 'RUNNING' });
      const doneRun = makePipelineRun({ id: 'run-d', status: 'DONE' });

      stateMock.activePipelineRuns.set([doneRun, runningRun, approvalRun, blockedRun]);

      expect(component.activePipelineCount()).toBe(3);
      expect(component.attentionPipelines()).toEqual([approvalRun, blockedRun]);
      expect(component.primaryAttentionRun()).toEqual(approvalRun);
      expect(component.attentionSummary(approvalRun)).toBe(
        'backend → frontend: Update client contract',
      );
      expect(component.attentionSummary(blockedRun)).toBe('qa: Need decision');
      expect(
        component.attentionSummary(
          makePipelineRun({ status: 'AWAITING_APPROVAL', ticket: 'Deploy release' }),
        ),
      ).toBe('Freigabe ausstehend: Deploy release');
    });

    it('counts running subagents, repo chats, pending questions, and self-dev status', () => {
      const { component } = createApp();

      stateMock.systemMetrics.set(
        makeMetrics({
          activeRuns: [
            {
              workspaceId: 'ws-1',
              jobId: 'j-1',
              provider: 'claude-code',
              agentName: 'worker',
              mode: 'subagent',
              runtimeSec: 10,
            },
            {
              workspaceId: 'ws-1',
              jobId: 'j-2',
              provider: 'claude-code',
              agentName: 'subagent:reviewer',
              mode: 'task',
              runtimeSec: 12,
            },
            {
              workspaceId: 'ws-1',
              jobId: 'j-3',
              provider: 'claude-code',
              agentName: 'repo-chat:api',
              mode: 'chat',
              runtimeSec: 5,
            },
            {
              workspaceId: 'other-ws',
              jobId: 'j-4',
              provider: 'claude-code',
              agentName: 'repo-chat:ignored',
              mode: 'repo-chat',
              runtimeSec: 5,
            },
          ],
        }),
      );

      stateMock.activeEvents.set([
        makeBusEvent('e-1', { repoChat: true, layerId: 'api', kind: 'start', repoName: 'api' }),
        makeBusEvent('e-2', {
          repoChat: true,
          layerId: 'web',
          kind: 'questions',
          repoName: 'web',
          questions: [{ answered: false }, { answered: true }],
        }),
        makeBusEvent('e-3', {
          repoChat: true,
          layerId: 'worker',
          kind: 'questions',
          repoName: 'worker',
          questionCount: 2,
        }),
        makeBusEvent('e-4', {
          repoChat: true,
          session: {
            layerId: 'infra',
            repoName: 'infra',
            status: 'IDLE',
            pendingQuestions: [{ answered: false }],
          },
        }),
        makeBusEvent('e-5', {
          repoChat: true,
          layerId: 'docs',
          kind: 'questions',
          repoName: 'docs',
          questionCount: 1,
        }),
        makeBusEvent('e-6', { selfDev: true, run: { status: 'RUNNING' } }),
      ]);

      expect(component.runningSubagentCount()).toBe(2);
      expect(component.runningRepoChatCount()).toBe(1);
      expect(component.pendingRepoChatQuestionCount()).toBe(5);
      expect(component.pendingRepoChatReposSummary()).toBe('web, worker, infra +1');
      expect(component.repoChatSidebarCount()).toBe(6);
      expect(component.runningSelfDevCount()).toBe(1);
      expect(component.readyToPromoteSelfDev()).toBe(false);

      stateMock.activeEvents.set([
        makeBusEvent('e-7', { selfDev: true, status: 'READY_TO_PROMOTE' }),
      ]);
      expect(component.runningSelfDevCount()).toBeNull();
      expect(component.readyToPromoteSelfDev()).toBe(true);

      component.currentPath.set('/repo-chats/api');
      expect(component.isOnRepoChatsRoute()).toBe(true);
      component.currentPath.set('/self-improve');
      expect(component.isOnSelfDevRoute()).toBe(true);
    });

    it('builds provider options with custom label and fallback, and cycles themes', () => {
      const { component } = createApp();

      stateMock.activeProvider.set('codex');
      expect(component.providerOptions()).toEqual([{ id: 'codex', label: 'codex', found: true }]);

      stateMock.systemInfo.set({
        name: 'Zenit Ops',
        version: '1.0.0',
        port: 3333,
        localUrl: 'http://127.0.0.1:3333',
        lanUrl: 'http://192.168.1.10:3333',
        dataDir: '/tmp/zenit',
        tokenPath: '/tmp/zenit/token',
        defaultProvider: 'claude-code',
        customProvider: {
          label: 'My Local CLI',
          command: 'my-cli',
          args: [],
          nonInteractiveFlags: [],
        },
      });
      stateMock.providers.set([
        { id: 'claude-code', name: 'Claude Code', binary: 'claude', found: true, flags: [] },
        { id: 'custom', name: 'Custom', binary: 'my-cli', found: false, flags: [] },
      ]);

      expect(component.providerOptions()).toEqual([
        { id: 'claude-code', label: '✓ Claude Code', found: true },
        { id: 'custom', label: '✗ My Local CLI', found: false },
      ]);

      expect(component.themeIcon()).toBe('dark_mode');
      expect(component.themeTooltip()).toContain('Dunkel');

      component.cycleTheme();
      expect(themeMock.setScheme).toHaveBeenLastCalledWith('light');
      expect(component.themeIcon()).toBe('light_mode');

      component.cycleTheme();
      expect(themeMock.setScheme).toHaveBeenLastCalledWith('contrast');
      expect(component.themeIcon()).toBe('contrast');

      component.cycleTheme();
      expect(themeMock.setScheme).toHaveBeenLastCalledWith('system');
      expect(component.themeIcon()).toBe('brightness_auto');

      component.cycleTheme();
      expect(themeMock.setScheme).toHaveBeenLastCalledWith('dark');
      expect(component.themeIcon()).toBe('dark_mode');
    });

    it('forwards workspace and provider selection events', () => {
      const { component } = createApp();
      const dispatchChange = (select: HTMLSelectElement, handler: (event: Event) => void): void => {
        select.addEventListener('change', handler);
        select.dispatchEvent(new Event('change'));
      };

      const emptySelect = document.createElement('select');
      dispatchChange(emptySelect, (event) => component.onWorkspaceSelect(event));
      expect(stateMock.selectWorkspace).not.toHaveBeenCalled();

      const wsSelect = document.createElement('select');
      const wsOpt = document.createElement('option');
      wsOpt.value = 'ws-2';
      wsSelect.appendChild(wsOpt);
      wsSelect.value = 'ws-2';
      dispatchChange(wsSelect, (event) => component.onWorkspaceSelect(event));
      expect(stateMock.selectWorkspace).toHaveBeenCalledWith('ws-2');

      const providerSelect = document.createElement('select');
      const pOpt = document.createElement('option');
      pOpt.value = 'gemini';
      providerSelect.appendChild(pOpt);
      providerSelect.value = 'gemini';
      dispatchChange(providerSelect, (event) => component.onProviderChange(event));
      expect(stateMock.switchProvider).toHaveBeenCalledWith('gemini');
    });
  });
});
