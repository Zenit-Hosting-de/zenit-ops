import { ChangeDetectionStrategy, Component, OnDestroy, OnInit, computed, inject } from '@angular/core';
import { Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import {
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZSidebar,
  ZSidebarGroup,
  ZSidebarItem,
  ZSkipLink,
  ZToastOutlet,
} from 'zenit-ui';
import { AuthService } from './core/auth.service';
import { CommandPaletteComponent } from './core/command-palette.component';
import { NotificationsService } from './core/notifications.service';
import { ShortcutsModalComponent } from './core/shortcuts-modal.component';
import { WorkstationStateService } from './core/stream.service';
import { Workspace } from './core/models';
import { LoginComponent } from './features/login/login.component';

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
    ZSidebarGroup,
    ZSidebarItem,
    ZToastOutlet,
    LoginComponent,
    CommandPaletteComponent,
    ShortcutsModalComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './app.html',
})
export class App implements OnInit, OnDestroy {
  readonly auth = inject(AuthService);
  readonly state = inject(WorkstationStateService);
  readonly notifications = inject(NotificationsService);
  private readonly router = inject(Router);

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

  onProviderChange(event: Event): void {
    const select = event.target as HTMLSelectElement;
    void this.state.switchProvider(select.value);
  }

  selectWorkspace(ws: Workspace): void {
    this.state.selectWorkspace(ws.id);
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
    void this.router.navigateByUrl('/mission-control');
  }
}
