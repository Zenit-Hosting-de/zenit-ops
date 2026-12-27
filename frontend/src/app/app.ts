import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  OnDestroy,
  OnInit,
  computed,
  effect,
  inject,
  signal,
} from '@angular/core';
import { NavigationEnd, Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { filter } from 'rxjs';
import {
  ZBadge,
  ZButton,
  ZIcon,
  ZSelect,
  ZSidebar,
  ZSidebarItem,
  ZSkipLink,
  ZTheme,
  ZToast,
  ZToastOutlet,
} from 'zenit-ui';
import { AuthService } from './core/auth.service';
import { CommandPaletteComponent } from './core/command-palette.component';
import { FavoritesService } from './core/favorites.service';
import { NotificationDrawerComponent } from './core/notification-drawer.component';
import { NotificationsService } from './core/notifications.service';
import { QuickLaunchModalComponent } from './core/quick-launch-modal.component';
import { ShortcutsModalComponent } from './core/shortcuts-modal.component';
import { WorkstationStateService } from './core/stream.service';
import { PipelineRun } from './core/models';
import { LoginComponent } from './features/login/login.component';

type SidebarGroupId = 'pinned' | 'control' | 'knowledge' | 'git' | 'infra';

interface ProviderOption {
  id: string;
  label: string;
  found: boolean;
}

const SIDEBAR_COLLAPSE_KEY = 'zenit.sidebar.collapsedGroups.v2';
const SIDEBAR_PANEL_COLLAPSED_KEY = 'zenit.sidebar.collapsed';
const THEME_CYCLE = ['dark', 'light', 'contrast', 'system'] as const;

const GROUP_ROUTE_PREFIXES: Readonly<Record<SidebarGroupId, readonly string[]>> = {
  pinned: [],
  control: [
    '/cockpit',
    '/goals',
    '/chats',
    '/repo-chats',
    '/mission-control',
    '/agents',
    '/subagents',
    '/pipelines',
    '/tasks',
    '/automations',
    '/self-dev',
    '/self-improve',
  ],
  knowledge: ['/graph', '/memory', '/code', '/rules', '/env-setup', '/telemetry'],
  git: ['/git-client', '/git-studio', '/git-forge', '/worktrees', '/releases', '/repos'],
  infra: ['/services', '/api-studio', '/browser', '/environments', '/kubernetes', '/ssh', '/providers'],
};

const ROUTE_ICONS: Readonly<Record<string, string>> = {
  '/cockpit': 'dashboard',
  '/goals': 'rocket_launch',
  '/chats': 'forum',
  '/mission-control': 'hub',
  '/agents': 'smart_toy',
  '/pipelines': 'alt_route',
  '/tasks': 'view_kanban',
  '/automations': 'schedule',
  '/self-dev': 'auto_fix_high',
  '/graph': 'account_tree',
  '/memory': 'psychology',
  '/code': 'code',
  '/rules': 'gavel',
  '/env-setup': 'auto_awesome',
  '/telemetry': 'monitoring',
  '/git-client': 'commit',
  '/git-forge': 'merge_type',
  '/worktrees': 'fork_right',
  '/releases': 'new_releases',
  '/repos': 'folder_copy',
  '/services': 'layers',
  '/api-studio': 'api',
  '/browser': 'travel_explore',
  '/environments': 'storage',
  '/kubernetes': 'dns',
  '/ssh': 'terminal',
  '/providers': 'tune',
  '/setup': 'add_circle',
};

@Component({
  selector: 'app-root',
  imports: [
    RouterOutlet,
    RouterLink,
    RouterLinkActive,
    ZSkipLink,
    ZBadge,
    ZButton,
    ZIcon,
    ZSelect,
    ZSidebar,
    ZSidebarItem,
    ZToastOutlet,
    LoginComponent,
    CommandPaletteComponent,
    QuickLaunchModalComponent,
    ShortcutsModalComponent,
    NotificationDrawerComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .ops-attention-bar--info {
      background: var(--info-subtle);
      border-left-color: var(--info);
    }

    .ops-attention-bar--info .ops-attention-bar__icon {
      color: var(--info);
    }
  `,
  templateUrl: './app.html',
})
export class App implements OnInit, OnDestroy {
  readonly auth = inject(AuthService);
  readonly state = inject(WorkstationStateService);
  readonly notifications = inject(NotificationsService);
  readonly favorites = inject(FavoritesService);
  readonly theme = inject(ZTheme);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);

  readonly isMac =
    typeof navigator !== 'undefined' && /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent);
  readonly paletteShortcut = this.isMac ? '⌘K' : 'Ctrl+K';
  readonly quickLaunchShortcut = this.isMac ? '⌘J' : 'Ctrl+J';
  readonly sidebarShortcut = this.isMac ? '⌘B' : 'Ctrl+B';

  readonly collapsedGroups = signal<Record<SidebarGroupId, boolean>>(this.readCollapsedGroups());
  readonly sidebarCollapsed = signal<boolean>(this.readSidebarCollapsed());
  readonly currentPath = signal<string>(this.extractPath(this.router.url));
  readonly currentRouteTitle = signal<string>(this.resolveRouteTitle());
  readonly pinningCurrentRoute = signal<boolean>(false);

  readonly isCurrentRoutePinned = computed<boolean>(() =>
    this.favorites.isRoutePinned(this.currentPath()),
  );

  readonly currentRouteLabel = computed<string>(
    () => this.currentRouteTitle().replace(/\s+—\s+Zenit Ops$/, '').trim() || 'Seite',
  );

  readonly pinRouteTooltip = computed<string>(() => {
    const label = this.currentRouteLabel();
    return this.isCurrentRoutePinned()
      ? `${label} aus Angepinnt lösen`
      : `${label} in Seitenleiste anpinnen`;
  });

  readonly formattedTodayTokens = computed(() => {
    const n = this.state.usageSummary()?.todayTokens ?? 0;
    if (n >= 10_000) {
      return new Intl.NumberFormat('de-DE', { notation: 'compact', maximumFractionDigits: 1 }).format(n);
    }
    return new Intl.NumberFormat('de-DE').format(n);
  });

  readonly formattedTodayCost = computed(() => {
    const c = this.state.usageSummary()?.todayCostUsd ?? 0;
    return new Intl.NumberFormat('de-DE', { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(c);
  });

  readonly weeklyBudgetWidth = computed(() => {
    const pct = this.state.weeklyBudgetPercent();
    return `${Math.min(100, Math.max(0, pct))}%`;
  });

  readonly activePipelineCount = computed<number | null>(() => {
    const active = this.state
      .activePipelineRuns()
      .filter((r) => r.status === 'RUNNING' || r.status === 'AWAITING_APPROVAL' || r.status === 'BLOCKED')
      .length;
    return active > 0 ? active : null;
  });

  readonly attentionPipelines = computed<PipelineRun[]>(() =>
    this.state
      .activePipelineRuns()
      .filter((r) => r.status === 'AWAITING_APPROVAL' || r.status === 'BLOCKED'),
  );

  readonly primaryAttentionRun = computed<PipelineRun | null>(() => this.attentionPipelines()[0] ?? null);

  readonly runningSubagentCount = computed<number>(() => {
    const runs = this.state.systemMetrics()?.activeRuns ?? [];
    return runs.filter((r) => r.mode === 'subagent' || r.agentName.startsWith('subagent:')).length;
  });

  readonly runningRepoChatCount = computed<number>(() => {
    const statusByLayer = new Map<string, string>();
    for (const ev of this.state.activeEvents()) {
      if (ev.data?.['repoChat'] !== true) continue;
      const session = ev.data['session'] as { layerId?: string; status?: string } | undefined;
      const layerId =
        (typeof ev.data['layerId'] === 'string' ? ev.data['layerId'] : '') ||
        session?.layerId ||
        '';
      if (!layerId) continue;

      if (session && typeof session.status === 'string') {
        statusByLayer.set(layerId, session.status);
        continue;
      }

      const kind = typeof ev.data['kind'] === 'string' ? ev.data['kind'] : '';
      if (kind === 'start' || kind === 'delta' || kind === 'tool') {
        statusByLayer.set(layerId, 'RUNNING');
      } else if (kind === 'done' || kind === 'reset' || kind === 'stop') {
        statusByLayer.set(layerId, 'IDLE');
      } else if (kind === 'error') {
        statusByLayer.set(layerId, 'ERROR');
      }
    }

    let eventCount = 0;
    for (const st of statusByLayer.values()) {
      if (st === 'RUNNING') eventCount += 1;
    }

    const wsId = this.state.selectedWorkspaceIdResolved();
    const metricRuns = this.state.systemMetrics()?.activeRuns ?? [];
    const metricCount = metricRuns.filter(
      (r) =>
        (!wsId || r.workspaceId === wsId) &&
        (r.mode === 'repo-chat' ||
          r.mode === 'repo_chat' ||
          r.agentName.startsWith('repo-chat:')),
    ).length;

    return Math.max(eventCount, metricCount);
  });

  private readonly pendingRepoChatByLayer = computed<Map<string, { count: number; repoName: string }>>(() => {
    const map = new Map<string, { count: number; repoName: string }>();
    for (const ev of this.state.activeEvents()) {
      if (ev.data?.['repoChat'] !== true) continue;
      const session = ev.data['session'] as
        | {
            layerId?: string;
            repoName?: string;
            status?: string;
            pendingQuestions?: Array<{ answered?: boolean }>;
          }
        | undefined;
      const layerId =
        (typeof ev.data['layerId'] === 'string' ? ev.data['layerId'] : '') ||
        session?.layerId ||
        '';
      if (!layerId) continue;

      const kind = typeof ev.data['kind'] === 'string' ? ev.data['kind'] : '';
      const repoName =
        (typeof session?.repoName === 'string' && session.repoName.trim()) ||
        (typeof ev.data['repoName'] === 'string' && ev.data['repoName'].trim()) ||
        map.get(layerId)?.repoName ||
        layerId;

      if (kind === 'reset' || kind === 'start') {
        map.delete(layerId);
        continue;
      }

      if (session) {
        if (Array.isArray(session.pendingQuestions)) {
          const openCount = session.pendingQuestions.filter((q) => !q?.answered).length;
          if (openCount > 0 && (session.status !== 'RUNNING' || kind === 'questions')) {
            map.set(layerId, { count: openCount, repoName });
          } else {
            map.delete(layerId);
          }
        } else if (kind === 'done' || kind === 'stop' || kind === 'error') {
          map.delete(layerId);
        }
        continue;
      }

      if (kind === 'questions') {
        const rawQuestions = ev.data['questions'] as Array<{ answered?: boolean }> | undefined;
        if (Array.isArray(rawQuestions)) {
          const openCount = rawQuestions.filter((q) => !q?.answered).length;
          if (openCount > 0) {
            map.set(layerId, { count: openCount, repoName });
          } else {
            map.delete(layerId);
          }
        } else if (typeof ev.data['questionCount'] === 'number' && ev.data['questionCount'] > 0) {
          map.set(layerId, { count: ev.data['questionCount'], repoName });
        }
      }
    }
    return map;
  });

  readonly pendingRepoChatQuestionCount = computed<number>(() => {
    let total = 0;
    for (const entry of this.pendingRepoChatByLayer().values()) {
      total += entry.count;
    }
    return total;
  });

  readonly pendingRepoChatReposSummary = computed<string>(() => {
    const names = Array.from(this.pendingRepoChatByLayer().values())
      .map((entry) => entry.repoName)
      .filter(Boolean);
    if (names.length === 0) return '';
    if (names.length <= 3) return names.join(', ');
    return `${names.slice(0, 3).join(', ')} +${names.length - 3}`;
  });

  readonly repoChatSidebarCount = computed<number | null>(() => {
    const total = this.runningRepoChatCount() + this.pendingRepoChatQuestionCount();
    return total > 0 ? total : null;
  });

  readonly isOnRepoChatsRoute = computed<boolean>(() => {
    const path = this.currentPath();
    return (
      path === '/chats' ||
      path.startsWith('/chats/') ||
      path === '/repo-chats' ||
      path.startsWith('/repo-chats/')
    );
  });

  private readonly latestSelfDevStatus = computed<string>(() => {
    let latestStatus = '';
    for (const ev of this.state.activeEvents()) {
      if (ev.data?.['selfDev'] !== true) continue;
      const run = ev.data['run'] as { status?: string } | undefined;
      const status =
        (typeof run?.status === 'string' && run.status) ||
        (typeof ev.data['status'] === 'string' ? ev.data['status'] : '');
      if (status) {
        latestStatus = status;
      }
    }
    return latestStatus;
  });

  readonly runningSelfDevCount = computed<number | null>(() =>
    this.latestSelfDevStatus() === 'RUNNING' ? 1 : null,
  );

  readonly readyToPromoteSelfDev = computed<boolean>(
    () => this.latestSelfDevStatus() === 'READY_TO_PROMOTE',
  );

  readonly isOnSelfDevRoute = computed<boolean>(() => {
    const path = this.currentPath();
    return (
      path === '/self-dev' ||
      path.startsWith('/self-dev/') ||
      path === '/self-improve' ||
      path.startsWith('/self-improve/')
    );
  });

  readonly themeIcon = computed<string>(() => {
    switch (this.theme.scheme()) {
      case 'light':
        return 'light_mode';
      case 'contrast':
        return 'contrast';
      case 'system':
        return 'brightness_auto';
      default:
        return 'dark_mode';
    }
  });

  readonly themeTooltip = computed<string>(() => {
    const label = this.schemeLabel(this.theme.scheme());
    return `Design-Modus: ${label} (Klicken zum Wechseln)`;
  });

  readonly providerOptions = computed<ProviderOption[]>(() => {
    const list = this.state.providers();
    const customLabel = this.state.systemInfo()?.customProvider?.label?.trim() ?? '';

    if (list.length > 0) {
      return list.map((p) => {
        const baseName =
          p.id === 'custom'
            ? customLabel || p.name || 'Custom CLI'
            : p.name || p.id;
        const mark = p.found ? '✓' : '✗';
        return {
          id: p.id,
          label: `${mark} ${baseName}`,
          found: p.found,
        };
      });
    }

    const activeId = this.state.activeProvider() || 'claude-code';
    return [{ id: activeId, label: activeId, found: true }];
  });

  constructor() {
    const sub = this.router.events
      .pipe(filter((ev): ev is NavigationEnd => ev instanceof NavigationEnd))
      .subscribe((ev) => {
        this.currentPath.set(this.extractPath(ev.urlAfterRedirects || ev.url));
        this.currentRouteTitle.set(this.resolveRouteTitle());
      });
    this.destroyRef.onDestroy(() => sub.unsubscribe());

    effect(() => {
      const authenticated = this.auth.authenticated();
      const routeTitle = this.currentRouteTitle();
      const wsName = this.state.selectedWorkspace()?.name?.trim() ?? '';
      const attentionCount =
        this.attentionPipelines().length + this.pendingRepoChatQuestionCount();

      if (typeof document === 'undefined') return;

      const formatted = !authenticated
        ? 'Anmelden — Zenit Ops'
        : `${attentionCount > 0 ? `(${attentionCount}!) ` : ''}${routeTitle}${wsName ? ` · ${wsName}` : ''} — Zenit Ops`;

      queueMicrotask(() => {
        document.title = formatted;
      });
    });
  }

  async ngOnInit(): Promise<void> {
    const ok = await this.auth.verifyStoredToken();
    if (ok) {
      void this.favorites.load();
      await this.state.init();
    }
  }

  ngOnDestroy(): void {
    this.state.disconnect();
  }

  async onLoggedIn(): Promise<void> {
    void this.favorites.load(true);
    await this.state.init();
  }

  async toggleCurrentRoutePin(): Promise<void> {
    if (this.pinningCurrentRoute()) return;
    const path = this.currentPath();
    const label = this.currentRouteLabel();
    const icon = this.resolveRouteIcon(path);
    const wasPinned = this.favorites.isRoutePinned(path);
    this.pinningCurrentRoute.set(true);
    try {
      const nowPinned = await this.favorites.toggleRoutePin(path, label, icon);
      if (nowPinned && !wasPinned) {
        this.toast.success(`Angepinnt: ${label}`);
      } else if (!nowPinned && wasPinned) {
        this.toast.show(`Aus Angepinnt gelöst: ${label}`);
      } else {
        this.toast.error('Angepinnte Seite konnte nicht aktualisiert werden.');
      }
    } finally {
      this.pinningCurrentRoute.set(false);
    }
  }

  favoriteRoutePath(route: string | undefined): string {
    return this.extractPath(route || '/cockpit');
  }

  favoriteRouteQueryParams(route: string | undefined): Record<string, string> | null {
    if (!route) return null;
    const qIdx = route.indexOf('?');
    if (qIdx < 0) return null;
    const hashIdx = route.indexOf('#', qIdx);
    const query = hashIdx >= 0 ? route.slice(qIdx + 1, hashIdx) : route.slice(qIdx + 1);
    if (!query) return null;
    const params: Record<string, string> = {};
    for (const [k, v] of new URLSearchParams(query).entries()) {
      params[k] = v;
    }
    return Object.keys(params).length > 0 ? params : null;
  }

  onWorkspaceSelect(event: Event): void {
    const select = event.target as HTMLSelectElement;
    if (select.value) {
      this.state.selectWorkspace(select.value);
    }
  }

  onProviderChange(event: Event): void {
    const select = event.target as HTMLSelectElement;
    void this.state.switchProvider(select.value);
  }

  toggleSidebar(): void {
    const next = !this.sidebarCollapsed();
    this.sidebarCollapsed.set(next);
    this.persistSidebarCollapsed(next);
  }

  cycleTheme(): void {
    const current = this.theme.scheme();
    const idx = THEME_CYCLE.indexOf(current as (typeof THEME_CYCLE)[number]);
    const next = THEME_CYCLE[(idx + 1) % THEME_CYCLE.length];
    this.theme.setScheme(next);
  }

  attentionSummary(run: PipelineRun): string {
    if (run.status === 'AWAITING_APPROVAL') {
      const req = run.pendingApproval;
      if (req) {
        return `${req.fromLayer} → ${req.targetLayer}: ${this.truncate(req.request || run.ticket, 100)}`;
      }
      return `Freigabe ausstehend: ${this.truncate(run.ticket, 100)}`;
    }
    const layer = run.blockedLayer || run.startLayer || 'Ebene';
    return `${layer}: ${this.truncate(run.blockedReason || run.ticket, 100)}`;
  }

  isGroupCollapsed(group: SidebarGroupId): boolean {
    return Boolean(this.collapsedGroups()[group]);
  }

  toggleGroup(group: SidebarGroupId): void {
    const next: Record<SidebarGroupId, boolean> = {
      ...this.collapsedGroups(),
      [group]: !this.collapsedGroups()[group],
    };
    this.collapsedGroups.set(next);
    this.persistCollapsedGroups(next);
  }

  groupHasActiveRoute(group: SidebarGroupId): boolean {
    const path = this.currentPath();
    if (group === 'pinned') {
      return this.favorites.routeFavorites().some((fav) => {
        const favPath = this.extractPath(fav.route || '');
        return Boolean(favPath) && (path === favPath || path.startsWith(`${favPath}/`));
      });
    }
    return GROUP_ROUTE_PREFIXES[group].some(
      (prefix) => path === prefix || path.startsWith(`${prefix}/`),
    );
  }

  logout(): void {
    this.state.disconnect();
    this.favorites.clear();
    this.auth.logout();
    void this.router.navigateByUrl('/cockpit');
  }

  private resolveRouteIcon(path: string): string {
    const clean = this.extractPath(path);
    if (ROUTE_ICONS[clean]) return ROUTE_ICONS[clean];
    const firstSeg = clean.split('/').filter(Boolean)[0];
    if (firstSeg && ROUTE_ICONS[`/${firstSeg}`]) {
      return ROUTE_ICONS[`/${firstSeg}`];
    }
    return 'push_pin';
  }

  private resolveRouteTitle(): string {
    let snap = this.router.routerState.snapshot.root;
    while (snap.firstChild) {
      snap = snap.firstChild;
    }
    const routeTitle = snap.title?.trim();
    return routeTitle || 'Projekt-Cockpit';
  }

  private schemeLabel(scheme: string): string {
    switch (scheme) {
      case 'light':
        return 'Hell';
      case 'contrast':
        return 'Kontrast';
      case 'system':
        return 'System';
      default:
        return 'Dunkel';
    }
  }

  private truncate(value: string, maxLen: number): string {
    const clean = value.trim();
    if (clean.length <= maxLen) return clean;
    return `${clean.slice(0, maxLen - 1)}…`;
  }

  private extractPath(url: string): string {
    const qIdx = url.indexOf('?');
    const hashIdx = url.indexOf('#');
    let end = url.length;
    if (qIdx >= 0 && qIdx < end) end = qIdx;
    if (hashIdx >= 0 && hashIdx < end) end = hashIdx;
    return url.slice(0, end) || '/cockpit';
  }

  private readSidebarCollapsed(): boolean {
    try {
      return localStorage.getItem(SIDEBAR_PANEL_COLLAPSED_KEY) === 'true';
    } catch {
      return false;
    }
  }

  private persistSidebarCollapsed(collapsed: boolean): void {
    try {
      localStorage.setItem(SIDEBAR_PANEL_COLLAPSED_KEY, collapsed ? 'true' : 'false');
    } catch {
      // ignore storage errors
    }
  }

  private readCollapsedGroups(): Record<SidebarGroupId, boolean> {
    const activePath = this.extractPath(this.router.url);
    const hasActive = (group: SidebarGroupId): boolean =>
      GROUP_ROUTE_PREFIXES[group].some(
        (prefix) => activePath === prefix || activePath.startsWith(`${prefix}/`),
      );
    const defaults: Record<SidebarGroupId, boolean> = {
      pinned: false,
      control: false,
      knowledge: !hasActive('knowledge'),
      git: !hasActive('git'),
      infra: !hasActive('infra'),
    };
    try {
      const raw = localStorage.getItem(SIDEBAR_COLLAPSE_KEY);
      if (!raw) return defaults;
      const parsed = JSON.parse(raw) as Partial<Record<SidebarGroupId, unknown>>;
      return {
        pinned: Boolean(parsed.pinned),
        control: Boolean(parsed.control),
        knowledge: Boolean(parsed.knowledge),
        git: Boolean(parsed.git),
        infra: Boolean(parsed.infra),
      };
    } catch {
      return defaults;
    }
  }

  private persistCollapsedGroups(state: Record<SidebarGroupId, boolean>): void {
    try {
      localStorage.setItem(SIDEBAR_COLLAPSE_KEY, JSON.stringify(state));
    } catch {
      // ignore storage errors
    }
  }
}
