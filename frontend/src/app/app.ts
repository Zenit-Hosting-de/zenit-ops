import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  OnDestroy,
  OnInit,
  computed,
  inject,
  signal,
} from '@angular/core';
import { NavigationEnd, Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { filter } from 'rxjs';
import {
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZSidebar,
  ZSidebarItem,
  ZSkipLink,
  ZToastOutlet,
} from 'zenit-ui';
import { AuthService } from './core/auth.service';
import { CommandPaletteComponent } from './core/command-palette.component';
import { NotificationDrawerComponent } from './core/notification-drawer.component';
import { NotificationsService } from './core/notifications.service';
import { ShortcutsModalComponent } from './core/shortcuts-modal.component';
import { WorkstationStateService } from './core/stream.service';
import { Workspace } from './core/models';
import { LoginComponent } from './features/login/login.component';

type SidebarGroupId = 'control' | 'knowledge' | 'git' | 'infra';

interface ProviderOption {
  id: string;
  label: string;
  found: boolean;
}

const SIDEBAR_COLLAPSE_KEY = 'zenit.sidebar.collapsedGroups';

const GROUP_ROUTE_PREFIXES: Readonly<Record<SidebarGroupId, readonly string[]>> = {
  control: ['/cockpit', '/mission-control', '/agents', '/subagents', '/pipelines', '/tasks', '/automations'],
  knowledge: ['/graph', '/memory', '/code', '/rules', '/env-setup', '/telemetry'],
  git: ['/git-client', '/git-studio', '/git-forge', '/worktrees', '/releases', '/repos'],
  infra: ['/services', '/api-studio', '/browser', '/kubernetes', '/ssh', '/providers'],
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
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZSidebar,
    ZSidebarItem,
    ZToastOutlet,
    LoginComponent,
    CommandPaletteComponent,
    ShortcutsModalComponent,
    NotificationDrawerComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './app.html',
})
export class App implements OnInit, OnDestroy {
  readonly auth = inject(AuthService);
  readonly state = inject(WorkstationStateService);
  readonly notifications = inject(NotificationsService);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);

  readonly collapsedGroups = signal<Record<SidebarGroupId, boolean>>(this.readCollapsedGroups());
  readonly currentPath = signal<string>(this.extractPath(this.router.url));

  readonly formattedTodayTokens = computed(() => {
    const n = this.state.usageSummary()?.todayTokens ?? 0;
    return new Intl.NumberFormat('de-DE').format(n);
  });

  readonly formattedTodayCost = computed(() => {
    const c = this.state.usageSummary()?.todayCostUsd ?? 0;
    return new Intl.NumberFormat('de-DE', { minimumFractionDigits: 2, maximumFractionDigits: 4 }).format(c);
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

  readonly runningSubagentCount = computed<number>(() => {
    const runs = this.state.systemMetrics()?.activeRuns ?? [];
    return runs.filter((r) => r.mode === 'subagent' || r.agentName.startsWith('subagent:')).length;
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
      });
    this.destroyRef.onDestroy(() => sub.unsubscribe());
  }

  async ngOnInit(): Promise<void> {
    const ok = await this.auth.verifyStoredToken();
    if (ok) {
      await this.state.init();
    }
  }

  ngOnDestroy(): void {
    this.state.disconnect();
  }

  async onLoggedIn(): Promise<void> {
    await this.state.init();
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

  selectWorkspace(ws: Workspace): void {
    this.state.selectWorkspace(ws.id);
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
    return GROUP_ROUTE_PREFIXES[group].some(
      (prefix) => path === prefix || path.startsWith(`${prefix}/`),
    );
  }

  statusBadge(status: Workspace['runtime']['status']): ZBadgeStatus {
    switch (status) {
      case 'RUNNING':
        return 'info';
      case 'BLOCKED':
        return 'danger';
      default:
        return 'success';
    }
  }

  logout(): void {
    this.state.disconnect();
    this.auth.logout();
    void this.router.navigateByUrl('/cockpit');
  }

  private extractPath(url: string): string {
    const qIdx = url.indexOf('?');
    const hashIdx = url.indexOf('#');
    let end = url.length;
    if (qIdx >= 0 && qIdx < end) end = qIdx;
    if (hashIdx >= 0 && hashIdx < end) end = hashIdx;
    return url.slice(0, end) || '/cockpit';
  }

  private readCollapsedGroups(): Record<SidebarGroupId, boolean> {
    const defaults: Record<SidebarGroupId, boolean> = {
      control: false,
      knowledge: false,
      git: false,
      infra: false,
    };
    try {
      const raw = localStorage.getItem(SIDEBAR_COLLAPSE_KEY);
      if (!raw) return defaults;
      const parsed = JSON.parse(raw) as Partial<Record<SidebarGroupId, unknown>>;
      return {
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
