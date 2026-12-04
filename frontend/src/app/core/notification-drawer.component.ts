import {
  ChangeDetectionStrategy,
  Component,
  HostListener,
  computed,
  effect,
  inject,
  output,
  signal,
} from '@angular/core';
import { Router } from '@angular/router';
import { ZBadge, ZBadgeStatus, ZButton, ZIcon, ZToast } from 'zenit-ui';
import {
  AppNotification,
  AppNotificationCategory,
  AppNotificationSeverity,
  NotificationsService,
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
  imports: [ZBadge, ZButton, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .nd-backdrop {
      position: fixed;
      inset: 0;
      z-index: var(--z-overlay);
      display: flex;
      justify-content: flex-end;
      background: var(--scrim);
    }

    .nd-drawer {
      width: 100%;
      max-width: 440px;
      height: 100%;
      display: grid;
      grid-template-rows: auto auto minmax(0, 1fr) auto;
      background: var(--surface);
      border-left: 1px solid var(--border-control);
      box-shadow: var(--shadow-overlay);
      color: var(--text);
    }

    .nd-header {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border-bottom: 1px solid var(--border);
    }

    .nd-header__lead {
      display: flex;
      align-items: center;
      gap: var(--space-2);
      min-width: 0;
    }

    .nd-header__actions {
      display: flex;
      align-items: center;
      gap: var(--space-1);
      flex-shrink: 0;
    }

    .nd-toolbar {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3) var(--space-4);
      border-bottom: 1px solid var(--border);
      background: var(--bg);
    }

    .nd-filters {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-1);
    }

    .nd-filter-btn {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      padding: var(--space-1) var(--space-2);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      background: var(--surface);
      color: var(--text-muted);
      cursor: pointer;
      font-family: var(--font-body);
      transition: background-color 120ms ease, border-color 120ms ease, color 120ms ease;
    }

    .nd-filter-btn:hover {
      background: var(--surface-hover);
      color: var(--text);
    }

    .nd-filter-btn--active {
      background: var(--accent-subtle);
      border-color: var(--accent);
      color: var(--text);
      font-weight: 600;
    }

    .nd-bulk-row {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .nd-list {
      overflow-y: auto;
      padding: var(--space-3);
      display: grid;
      gap: var(--space-2);
      align-content: start;
    }

    .nd-empty {
      display: grid;
      justify-items: center;
      gap: var(--space-2);
      padding: var(--space-8) var(--space-4);
      color: var(--text-muted);
      text-align: center;
    }

    .nd-empty p {
      margin: 0;
    }

    .nd-item {
      position: relative;
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-sm);
      color: var(--text);
      text-align: left;
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .nd-item:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .nd-item--unread {
      background: var(--surface);
      border-color: var(--border-control);
    }

    .nd-item--success {
      border-left-color: var(--success);
    }

    .nd-item--warning {
      border-left-color: var(--warning);
    }

    .nd-item--danger {
      border-left-color: var(--danger);
    }

    .nd-item--info {
      border-left-color: var(--info);
    }

    .nd-item__top {
      display: flex;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .nd-item__title-wrap {
      display: flex;
      align-items: center;
      gap: var(--space-2);
      min-width: 0;
    }

    .nd-item__unread-dot {
      width: 7px;
      height: 7px;
      border-radius: var(--radius-full);
      background: var(--accent);
      flex-shrink: 0;
    }

    .nd-item__title {
      font-weight: 600;
      color: var(--text);
      overflow-wrap: anywhere;
    }

    .nd-item__body {
      margin: 0;
      color: var(--text-muted);
      overflow-wrap: anywhere;
      white-space: pre-wrap;
    }

    .nd-item__meta {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .nd-item__dismiss {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: 24px;
      height: 24px;
      padding: 0;
      border: 0;
      border-radius: var(--radius-sm);
      background: transparent;
      color: var(--text-subtle);
      cursor: pointer;
      flex-shrink: 0;
    }

    .nd-item__dismiss:hover {
      background: var(--surface-raised);
      color: var(--text);
    }

    .nd-footer {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-3) var(--space-4);
      background: var(--surface-raised);
      border-top: 1px solid var(--border);
    }

    .nd-footer__push {
      display: grid;
      gap: 2px;
      min-width: 0;
    }
  `,
  template: `
    @if (notifications.drawerOpen()) {
      <div class="nd-backdrop" role="presentation" (click)="onBackdropClick($event)">
        <aside
          class="nd-drawer"
          role="dialog"
          aria-modal="true"
          aria-labelledby="nd-drawer-title"
          (click)="$event.stopPropagation()"
        >
          <header class="nd-header">
            <div class="nd-header__lead">
              <z-icon name="notifications" size="sm" />
              <h2 id="nd-drawer-title" class="title-sm" style="margin: 0;">Benachrichtigungen</h2>
              @if (notifications.unreadCount() > 0) {
                <z-badge status="info">{{ notifications.unreadCount() }} neu</z-badge>
              }
            </div>
            <div class="nd-header__actions">
              <button
                zBtn="ghost"
                size="sm"
                [iconOnly]="true"
                type="button"
                aria-label="Benachrichtigungen schließen"
                (click)="close()"
              >
                <z-icon name="close" size="sm" />
              </button>
            </div>
          </header>

          <div class="nd-toolbar">
            <div class="nd-filters" role="tablist" aria-label="Benachrichtigungen filtern">
              @for (tab of filterTabs; track tab.id; let idx = $index) {
                <button
                  type="button"
                  role="tab"
                  [id]="'nd-tab-' + tab.id"
                  aria-controls="nd-notification-panel"
                  class="nd-filter-btn caption"
                  [class.nd-filter-btn--active]="activeFilter() === tab.id"
                  [attr.aria-selected]="activeFilter() === tab.id"
                  [tabindex]="activeFilter() === tab.id ? 0 : -1"
                  (click)="activeFilter.set(tab.id)"
                  (keydown)="onFilterTabKeydown($event, idx)"
                >
                  <span>{{ tab.label }}</span>
                  @if (filterCount(tab.id) > 0) {
                    <span class="mono-sm">({{ filterCount(tab.id) }})</span>
                  }
                </button>
              }
            </div>

            <div class="nd-bulk-row">
              <span class="caption z-subtle">
                {{ filteredItems().length }} von {{ notifications.items().length }} Einträgen
              </span>
              <div class="z-cluster">
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  [disabled]="notifications.unreadCount() === 0"
                  (click)="notifications.markAllRead()"
                >
                  Alle gelesen
                </button>
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  [disabled]="notifications.items().length === 0"
                  (click)="notifications.clearAll()"
                >
                  Leeren
                </button>
              </div>
            </div>
          </div>

          <div
            id="nd-notification-panel"
            class="nd-list"
            role="tabpanel"
            [attr.aria-labelledby]="'nd-tab-' + activeFilter()"
          >
            @if (filteredItems().length === 0) {
              <div class="nd-empty">
                <z-icon name="notifications_none" size="md" />
                <p class="body-sm">
                  @if (notifications.items().length === 0) {
                    Keine Benachrichtigungen vorhanden.
                  } @else {
                    Keine Einträge für diesen Filter.
                  }
                </p>
                <p class="caption z-subtle">
                  Pipelines, Agenten, Subagents, DevStack-Services, Budgets und Automationen melden sich hier automatisch in Echtzeit.
                </p>
              </div>
            } @else {
              @for (item of filteredItems(); track item.id) {
                <article
                  tabindex="0"
                  class="nd-item"
                  [attr.aria-label]="(item.read ? '' : 'Ungelesen: ') + item.title"
                  [class.nd-item--unread]="!item.read"
                  [class.nd-item--success]="item.severity === 'success'"
                  [class.nd-item--warning]="item.severity === 'warning'"
                  [class.nd-item--danger]="item.severity === 'danger'"
                  [class.nd-item--info]="item.severity === 'info'"
                  (click)="openNotification(item)"
                  (keydown.enter)="openNotification(item)"
                  (keydown.space)="$event.preventDefault(); openNotification(item)"
                >
                  <div class="nd-item__top">
                    <div class="nd-item__title-wrap">
                      @if (!item.read) {
                        <span class="nd-item__unread-dot" aria-hidden="true"></span>
                      }
                      <z-icon [name]="categoryIcon(item.category)" size="sm" />
                      <span class="body-sm nd-item__title">{{ item.title }}</span>
                    </div>
                    <button
                      type="button"
                      class="nd-item__dismiss"
                      aria-label="Meldung entfernen"
                      (click)="dismissNotification($event, item.id)"
                    >
                      <z-icon name="close" size="sm" />
                    </button>
                  </div>

                  @if (item.body) {
                    <p class="caption nd-item__body">{{ item.body }}</p>
                  }

                  <div class="nd-item__meta">
                    <div class="z-cluster">
                      <z-badge [status]="severityBadge(item.severity)">
                        {{ categoryLabel(item.category) }}
                      </z-badge>
                      @if (item.workspaceName) {
                        <z-badge status="neutral">{{ item.workspaceName }}</z-badge>
                      }
                    </div>
                    <span class="caption mono-sm z-subtle">{{ formatTime(item.timestamp) }}</span>
                  </div>
                </article>
              }
            }
          </div>

          <footer class="nd-footer">
            <div class="nd-footer__push">
              <span class="caption" style="font-weight: 600;">Desktop / Browser-Push</span>
              <span class="caption z-subtle">
                @if (!notifications.supported || !notifications.isSecureBrowserContext) {
                  In-App aktiv · Browser-Push benötigt localhost/HTTPS
                } @else if (notifications.enabled()) {
                  Browser-Push zusätzlich aktiv
                } @else {
                  Optional zusätzlich aktivierbar
                }
              </span>
            </div>
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              [disabled]="!notifications.supported || !notifications.isSecureBrowserContext"
              (click)="toggleBrowserPush()"
            >
              <z-icon [name]="notifications.enabled() ? 'notifications_active' : 'notifications_off'" size="sm" />
              {{ notifications.enabled() ? 'Push An' : 'Push Aus' }}
            </button>
          </footer>
        </aside>
      </div>
    }
  `,
})
export class NotificationDrawerComponent {
  readonly notifications = inject(NotificationsService);
  private readonly state = inject(WorkstationStateService);
  private readonly router = inject(Router);
  private readonly toast = inject(ZToast);

  readonly opened = output<void>();
  readonly filterTabs = FILTER_TABS;
  readonly activeFilter = signal<InboxFilter>('all');

  private wasOpen = false;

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
        this.opened.emit();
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
    this.close();
    void this.router.navigateByUrl(item.route || '/cockpit');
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
