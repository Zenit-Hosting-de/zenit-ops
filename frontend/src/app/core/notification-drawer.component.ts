import { A11yModule } from '@angular/cdk/a11y';
import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  HostListener,
  computed,
  effect,
  inject,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { Router } from '@angular/router';
import { ZBadge, ZButton, ZIcon, ZToast } from 'zenit-ui';
import type { ZBadgeStatus } from 'zenit-ui';
import { NotificationsService } from './notifications.service';
import type {
  AppNotification,
  AppNotificationCategory,
  AppNotificationSeverity,
} from './notifications.service';
import { WorkstationStateService } from './stream.service';

type InboxFilter = 'all' | 'unread' | 'pipeline' | 'agents' | 'services' | 'errors';

interface FilterTab {
  id: InboxFilter;
  label: string;
}

const FILTER_TABS: readonly FilterTab[] = [
  { id: 'all', label: 'Alle' },
  { id: 'unread', label: 'Ungelesen' },
  { id: 'pipeline', label: 'Pipelines' },
  { id: 'agents', label: 'Agenten' },
  { id: 'services', label: 'Services' },
  { id: 'errors', label: 'Fehler' },
];

@Component({
  selector: 'app-notification-drawer',
  standalone: true,
  imports: [A11yModule, ZBadge, ZButton, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './notification-drawer.component.html',
  styleUrl: './notification-drawer.component.css',
})
export class NotificationDrawerComponent {
  readonly notifications = inject(NotificationsService);
  private readonly state = inject(WorkstationStateService);
  private readonly router = inject(Router);
  private readonly toast = inject(ZToast);

  private readonly drawerPanel = viewChild<ElementRef<HTMLElement>>('drawerPanel');
  private readonly closeButton = viewChild('closeButton', {
    read: ElementRef<HTMLButtonElement>,
  });

  readonly opened = output<void>();
  readonly filterTabs = FILTER_TABS;
  readonly activeFilter = signal<InboxFilter>('all');

  private wasOpen = false;
  private openerElement: HTMLElement | null = null;
  private skipRestoreFocus = false;

  readonly filteredItems = computed<AppNotification[]>(() => {
    const items = this.notifications.items();
    const filter = this.activeFilter();
    switch (filter) {
      case 'unread':
        return items.filter((i) => !i.read);
      case 'pipeline':
        return items.filter((i) => i.category === 'pipeline');
      case 'agents':
        return items.filter((i) => i.category === 'agent' || i.category === 'subagent');
      case 'services':
        return items.filter((i) => i.category === 'service' || i.category === 'automation');
      case 'errors':
        return items.filter((i) => i.severity === 'danger' || i.severity === 'warning');
      default:
        return items;
    }
  });

  constructor() {
    effect(() => {
      const open = this.notifications.drawerOpen();
      if (open && !this.wasOpen) {
        this.captureOpenerElement();
        this.skipRestoreFocus = false;
        this.opened.emit();
        queueMicrotask(() => {
          this.focusInitialElement();
        });
      } else if (!open && this.wasOpen) {
        const shouldSkip = this.skipRestoreFocus;
        this.skipRestoreFocus = false;
        if (shouldSkip) {
          this.openerElement = null;
        } else {
          this.restoreFocusToOpener();
        }
      }
      this.wasOpen = open;
    });
  }

  close(): void {
    this.notifications.closeDrawer();
  }

  onBackdropClick(event: MouseEvent): void {
    if (event.target === event.currentTarget) {
      this.close();
    }
  }

  @HostListener('window:keydown', ['$event'])
  onWindowKeydown(event: KeyboardEvent): void {
    if (event.key === 'Escape' && this.notifications.drawerOpen()) {
      event.preventDefault();
      this.close();
    }
  }

  onFilterTabKeydown(event: KeyboardEvent, index: number): void {
    const total = this.filterTabs.length;
    if (total === 0) return;
    let nextIdx = index;
    if (event.key === 'ArrowRight') {
      nextIdx = (index + 1) % total;
    } else if (event.key === 'ArrowLeft') {
      nextIdx = (index - 1 + total) % total;
    } else if (event.key === 'Home') {
      nextIdx = 0;
    } else if (event.key === 'End') {
      nextIdx = total - 1;
    } else {
      return;
    }
    event.preventDefault();
    const nextTab = this.filterTabs[nextIdx];
    this.activeFilter.set(nextTab.id);
    queueMicrotask(() => {
      const el = document.getElementById(`nd-tab-${nextTab.id}`);
      el?.focus();
    });
  }

  openNotification(item: AppNotification): void {
    this.notifications.markRead(item.id);
    if (item.workspaceId && this.state.workspaces().some((w) => w.id === item.workspaceId)) {
      this.state.selectWorkspace(item.workspaceId);
    }
    this.skipRestoreFocus = true;
    this.close();
    void this.router.navigateByUrl(item.route || '/cockpit');
  }

  private captureOpenerElement(): void {
    if (typeof document === 'undefined') {
      this.openerElement = null;
      return;
    }
    const active = document.activeElement;
    this.openerElement =
      active instanceof HTMLElement &&
      active !== document.body &&
      active !== document.documentElement
        ? active
        : null;
  }

  private focusInitialElement(): void {
    if (!this.notifications.drawerOpen() || typeof document === 'undefined') {
      return;
    }
    const drawer = this.drawerPanel()?.nativeElement;
    const active = document.activeElement;
    if (active && drawer?.contains(active)) {
      return;
    }
    this.closeButton()?.nativeElement?.focus();
  }

  private restoreFocusToOpener(): void {
    const opener = this.openerElement;
    this.openerElement = null;
    if (!opener || !opener.isConnected || typeof document === 'undefined') {
      return;
    }
    const active = document.activeElement;
    const drawer = untracked(() => this.drawerPanel()?.nativeElement);
    const shouldRestore =
      !active ||
      active === document.body ||
      active === document.documentElement ||
      Boolean(drawer?.contains(active));
    if (shouldRestore) {
      opener.focus();
    }
  }

  dismissNotification(event: MouseEvent, id: string): void {
    event.stopPropagation();
    this.notifications.dismiss(id);
  }

  async toggleBrowserPush(): Promise<void> {
    const wasEnabled = this.notifications.enabled();
    const nowEnabled = await this.notifications.toggle();
    if (nowEnabled) {
      this.toast.success('Browser-Benachrichtigungen aktiviert.');
    } else if (wasEnabled) {
      this.toast.show('Browser-Benachrichtigungen deaktiviert.');
    } else {
      this.toast.error('Browser-Benachrichtigungen wurden blockiert oder werden in diesem Kontext nicht unterstützt.');
    }
  }

  filterCount(filter: InboxFilter): number {
    const items = this.notifications.items();
    switch (filter) {
      case 'all':
        return items.length;
      case 'unread':
        return this.notifications.unreadCount();
      case 'pipeline':
        return items.filter((i) => i.category === 'pipeline').length;
      case 'agents':
        return items.filter((i) => i.category === 'agent' || i.category === 'subagent').length;
      case 'services':
        return items.filter((i) => i.category === 'service' || i.category === 'automation').length;
      case 'errors':
        return items.filter((i) => i.severity === 'danger' || i.severity === 'warning').length;
    }
  }

  severityBadge(severity: AppNotificationSeverity): ZBadgeStatus {
    switch (severity) {
      case 'success':
        return 'success';
      case 'warning':
        return 'warning';
      case 'danger':
        return 'danger';
      default:
        return 'info';
    }
  }

  categoryIcon(category: AppNotificationCategory): string {
    switch (category) {
      case 'pipeline':
        return 'alt_route';
      case 'subagent':
        return 'smart_toy';
      case 'agent':
        return 'hub';
      case 'service':
        return 'deployed_code';
      case 'budget':
        return 'monitoring';
      case 'automation':
        return 'schedule';
      default:
        return 'info';
    }
  }

  categoryLabel(category: AppNotificationCategory): string {
    switch (category) {
      case 'pipeline':
        return 'Pipeline';
      case 'subagent':
        return 'Subagent';
      case 'agent':
        return 'Agent';
      case 'service':
        return 'Service';
      case 'budget':
        return 'Budget';
      case 'automation':
        return 'Automation';
      default:
        return 'System';
    }
  }

  formatTime(timestamp: string): string {
    const d = new Date(timestamp);
    if (Number.isNaN(d.getTime())) return '';
    const diffSec = Math.max(0, Math.floor((Date.now() - d.getTime()) / 1000));
    if (diffSec < 45) return 'Gerade eben';
    if (diffSec < 3600) return `vor ${Math.floor(diffSec / 60)} Min.`;
    return d.toLocaleTimeString('de-DE', { hour: '2-digit', minute: '2-digit' });
  }
}
