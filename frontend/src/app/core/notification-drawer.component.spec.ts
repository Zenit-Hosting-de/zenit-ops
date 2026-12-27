import { Signal, WritableSignal, computed, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import { Workspace } from './models';
import {
  AppNotification,
  AppNotificationCategory,
  AppNotificationSeverity,
  NotificationsService,
} from './notifications.service';
import { NotificationDrawerComponent } from './notification-drawer.component';
import { WorkstationStateService } from './stream.service';

interface MockNotificationsService {
  drawerOpen: WritableSignal<boolean>;
  items: WritableSignal<AppNotification[]>;
  unreadCount: Signal<number>;
  supported: boolean;
  isSecureBrowserContext: boolean;
  enabled: WritableSignal<boolean>;
  closeDrawer: ReturnType<typeof vi.fn<() => void>>;
  markRead: ReturnType<typeof vi.fn<(id: string) => void>>;
  markAllRead: ReturnType<typeof vi.fn<() => void>>;
  clearAll: ReturnType<typeof vi.fn<() => void>>;
  dismiss: ReturnType<typeof vi.fn<(id: string) => void>>;
  toggle: ReturnType<typeof vi.fn<() => Promise<boolean>>>;
}

interface MockWorkstationStateService {
  workspaces: WritableSignal<Workspace[]>;
  selectWorkspace: ReturnType<typeof vi.fn<(id: string, syncUrl?: boolean) => void>>;
}

interface MockRouter {
  navigateByUrl: ReturnType<typeof vi.fn<(url: string) => Promise<boolean>>>;
}

interface MockToast {
  success: ReturnType<typeof vi.fn<(text: string) => void>>;
  show: ReturnType<typeof vi.fn<(text: string) => void>>;
  error: ReturnType<typeof vi.fn<(text: string) => void>>;
}

function makeWorkspace(id: string, name: string): Workspace {
  return {
    id,
    name,
    path: `/srv/${id}`,
    group: 'default',
    defaultProvider: 'claude',
    createdAt: '2026-12-27T09:00:00.000Z',
    hasHarness: true,
    hasClaudeDir: false,
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
  };
}

function makeNotification(
  id: string,
  overrides: Partial<AppNotification> = {},
): AppNotification {
  return {
    id,
    title: `Meldung ${id}`,
    body: `Details zu ${id}`,
    severity: 'info',
    category: 'system',
    timestamp: '2026-12-27T11:59:45.000Z',
    read: false,
    route: '/cockpit',
    ...overrides,
  };
}

describe('NotificationDrawerComponent', () => {
  let activeFixture: ComponentFixture<NotificationDrawerComponent> | null = null;
  let fixture: ComponentFixture<NotificationDrawerComponent>;
  let component: NotificationDrawerComponent;
  let notificationsMock: MockNotificationsService;
  let stateMock: MockWorkstationStateService;
  let routerMock: MockRouter;
  let toastMock: MockToast;

  function createNotificationsMock(
    initial: Partial<Pick<MockNotificationsService, 'supported' | 'isSecureBrowserContext'>> = {},
  ): MockNotificationsService {
    const drawerOpen = signal<boolean>(false);
    const items = signal<AppNotification[]>([]);
    const enabled = signal<boolean>(false);
    const unreadCount = computed<number>(() => items().filter((item) => !item.read).length);

    return {
      drawerOpen,
      items,
      unreadCount,
      supported: initial.supported ?? true,
      isSecureBrowserContext: initial.isSecureBrowserContext ?? true,
      enabled,
      closeDrawer: vi.fn<() => void>(() => {
        drawerOpen.set(false);
      }),
      markRead: vi.fn<(id: string) => void>((id) => {
        items.update((list) =>
          list.map((item) => (item.id === id ? { ...item, read: true } : item)),
        );
      }),
      markAllRead: vi.fn<() => void>(() => {
        items.update((list) =>
          list.map((item) => (item.read ? item : { ...item, read: true })),
        );
      }),
      clearAll: vi.fn<() => void>(() => {
        items.set([]);
      }),
      dismiss: vi.fn<(id: string) => void>((id) => {
        items.update((list) => list.filter((item) => item.id !== id));
      }),
      toggle: vi.fn<() => Promise<boolean>>().mockResolvedValue(true),
    };
  }

  function setup(
    initial: Partial<Pick<MockNotificationsService, 'supported' | 'isSecureBrowserContext'>> = {},
  ): void {
    activeFixture?.destroy();
    activeFixture = null;
    TestBed.resetTestingModule();
    notificationsMock = createNotificationsMock(initial);
    stateMock = {
      workspaces: signal<Workspace[]>([makeWorkspace('ws-1', 'Alpha')]),
      selectWorkspace: vi.fn<(id: string, syncUrl?: boolean) => void>(),
    };
    routerMock = {
      navigateByUrl: vi.fn<(url: string) => Promise<boolean>>().mockResolvedValue(true),
    };
    toastMock = {
      success: vi.fn<(text: string) => void>(),
      show: vi.fn<(text: string) => void>(),
      error: vi.fn<(text: string) => void>(),
    };

    TestBed.configureTestingModule({
      imports: [NotificationDrawerComponent],
      providers: [
        { provide: NotificationsService, useValue: notificationsMock },
        { provide: WorkstationStateService, useValue: stateMock },
        { provide: Router, useValue: routerMock },
        { provide: ZToast, useValue: toastMock },
      ],
    });

    fixture = TestBed.createComponent(NotificationDrawerComponent);
    activeFixture = fixture;
    component = fixture.componentInstance;
    fixture.detectChanges();
  }

  function host(): HTMLElement {
    return fixture.nativeElement as HTMLElement;
  }

  function queryItems(): HTMLElement[] {
    return Array.from(host().querySelectorAll<HTMLElement>('.nd-item'));
  }

  function queryTab(id: string): HTMLButtonElement {
    const el = host().querySelector<HTMLButtonElement>(`#nd-tab-${id}`);
    if (!el) {
      throw new Error(`Expected tab #nd-tab-${id} to exist`);
    }
    return el;
  }

  function queryButtonByText(text: string): HTMLButtonElement {
    const match = Array.from(host().querySelectorAll<HTMLButtonElement>('button')).find(
      (btn) => btn.textContent?.trim() === text,
    );
    if (!match) {
      throw new Error(`Expected button "${text}" to exist`);
    }
    return match;
  }

  function normalizedText(el: Element | null): string {
    return el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
  }

  beforeEach(() => {
    setup();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    activeFixture?.destroy();
    activeFixture = null;
    TestBed.resetTestingModule();
  });

  describe('visibility and closing', () => {
    it('does not render the drawer when drawerOpen is false', () => {
      expect(host().querySelector('.nd-backdrop')).toBeNull();
      expect(host().querySelector('.nd-drawer')).toBeNull();
    });

    it('renders dialog and emits opened only on closed-to-open transitions', () => {
      const openedSpy = vi.fn<() => void>();
      component.opened.subscribe(openedSpy);

      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();

      const drawer = host().querySelector<HTMLElement>('.nd-drawer');
      expect(drawer).not.toBeNull();
      expect(drawer?.getAttribute('role')).toBe('dialog');
      expect(drawer?.getAttribute('aria-modal')).toBe('true');
      expect(host().querySelector('#nd-drawer-title')?.textContent?.trim()).toBe(
        'Benachrichtigungen',
      );
      expect(openedSpy).toHaveBeenCalledTimes(1);

      notificationsMock.items.set([makeNotification('1')]);
      fixture.detectChanges();
      expect(openedSpy).toHaveBeenCalledTimes(1);

      notificationsMock.drawerOpen.set(false);
      fixture.detectChanges();
      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();
      expect(openedSpy).toHaveBeenCalledTimes(2);
    });

    it('closes on close button, backdrop click, and Escape key, but not on inner clicks', () => {
      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();

      const drawer = host().querySelector<HTMLElement>('.nd-drawer');
      drawer?.click();
      fixture.detectChanges();
      expect(notificationsMock.closeDrawer).not.toHaveBeenCalled();

      const nonEscape = new KeyboardEvent('keydown', { key: 'Enter', cancelable: true });
      window.dispatchEvent(nonEscape);
      expect(nonEscape.defaultPrevented).toBe(false);
      expect(notificationsMock.closeDrawer).not.toHaveBeenCalled();

      const closeBtn = host().querySelector<HTMLButtonElement>(
        'button[aria-label="Benachrichtigungen schließen"]',
      );
      closeBtn?.click();
      fixture.detectChanges();
      expect(notificationsMock.closeDrawer).toHaveBeenCalledTimes(1);
      expect(host().querySelector('.nd-drawer')).toBeNull();

      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();
      const backdrop = host().querySelector<HTMLElement>('.nd-backdrop');
      backdrop?.click();
      fixture.detectChanges();
      expect(notificationsMock.closeDrawer).toHaveBeenCalledTimes(2);

      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();
      const escapeOpen = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true });
      window.dispatchEvent(escapeOpen);
      fixture.detectChanges();
      expect(escapeOpen.defaultPrevented).toBe(true);
      expect(notificationsMock.closeDrawer).toHaveBeenCalledTimes(3);

      const escapeClosed = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true });
      window.dispatchEvent(escapeClosed);
      expect(escapeClosed.defaultPrevented).toBe(false);
      expect(notificationsMock.closeDrawer).toHaveBeenCalledTimes(3);
    });
  });

  describe('empty states', () => {
    it('shows the inbox empty state and disables bulk actions when there are no items', () => {
      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();

      expect(queryItems()).toHaveLength(0);
      expect(normalizedText(host().querySelector('.nd-empty .body-sm'))).toBe(
        'Keine Benachrichtigungen vorhanden.',
      );
      expect(normalizedText(host().querySelector('.nd-bulk-row .caption'))).toBe(
        '0 von 0 Einträgen',
      );
      expect(queryButtonByText('Alle gelesen').disabled).toBe(true);
      expect(queryButtonByText('Leeren').disabled).toBe(true);
    });

    it('shows the filter empty state when items exist but none match the active filter', () => {
      notificationsMock.items.set([
        makeNotification('1', { category: 'system', severity: 'info', read: true }),
      ]);
      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();

      queryTab('pipeline').click();
      fixture.detectChanges();

      expect(queryItems()).toHaveLength(0);
      expect(normalizedText(host().querySelector('.nd-empty .body-sm'))).toBe(
        'Keine Einträge für diesen Filter.',
      );
      expect(normalizedText(host().querySelector('.nd-bulk-row .caption'))).toBe(
        '0 von 1 Einträgen',
      );
      expect(queryButtonByText('Alle gelesen').disabled).toBe(true);
      expect(queryButtonByText('Leeren').disabled).toBe(false);
    });
  });

  describe('filtering and tab keyboard navigation', () => {
    const sampleItems: AppNotification[] = [
      makeNotification('pipe-ok', {
        title: 'Pipeline fertig',
        category: 'pipeline',
        severity: 'success',
        read: false,
      }),
      makeNotification('agent-run', {
        title: 'Agent aktiv',
        category: 'agent',
        severity: 'info',
        read: true,
      }),
      makeNotification('subagent-warn', {
        title: 'Subagent Warnung',
        category: 'subagent',
        severity: 'warning',
        read: false,
      }),
      makeNotification('svc-err', {
        title: 'Service Fehler',
        category: 'service',
        severity: 'danger',
        read: false,
      }),
      makeNotification('auto-info', {
        title: 'Automation Lauf',
        category: 'automation',
        severity: 'info',
        read: true,
      }),
      makeNotification('budget-info', {
        title: 'Budget Hinweis',
        category: 'budget',
        severity: 'info',
        read: false,
      }),
    ];

    beforeEach(() => {
      notificationsMock.items.set(sampleItems);
      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();
    });

    it('renders accurate filter counts and omits count spans for zero matches', () => {
      expect(normalizedText(queryTab('all'))).toBe('Alle(6)');
      expect(normalizedText(queryTab('unread'))).toBe('Ungelesen(4)');
      expect(normalizedText(queryTab('pipeline'))).toBe('Pipelines(1)');
      expect(normalizedText(queryTab('agents'))).toBe('Agenten(2)');
      expect(normalizedText(queryTab('services'))).toBe('Services(2)');
      expect(normalizedText(queryTab('errors'))).toBe('Fehler(2)');

      notificationsMock.items.set([
        makeNotification('only-sys', { category: 'system', severity: 'info', read: true }),
      ]);
      fixture.detectChanges();

      expect(normalizedText(queryTab('all'))).toBe('Alle(1)');
      expect(normalizedText(queryTab('unread'))).toBe('Ungelesen');
      expect(normalizedText(queryTab('pipeline'))).toBe('Pipelines');
      expect(normalizedText(queryTab('errors'))).toBe('Fehler');
    });

    it('filters items and updates ARIA state across every filter tab', () => {
      const expectations: ReadonlyArray<{ id: string; titles: string[]; counter: string }> = [
        {
          id: 'all',
          titles: [
            'Pipeline fertig',
            'Agent aktiv',
            'Subagent Warnung',
            'Service Fehler',
            'Automation Lauf',
            'Budget Hinweis',
          ],
          counter: '6 von 6 Einträgen',
        },
        {
          id: 'unread',
          titles: ['Pipeline fertig', 'Subagent Warnung', 'Service Fehler', 'Budget Hinweis'],
          counter: '4 von 6 Einträgen',
        },
        {
          id: 'pipeline',
          titles: ['Pipeline fertig'],
          counter: '1 von 6 Einträgen',
        },
        {
          id: 'agents',
          titles: ['Agent aktiv', 'Subagent Warnung'],
          counter: '2 von 6 Einträgen',
        },
        {
          id: 'services',
          titles: ['Service Fehler', 'Automation Lauf'],
          counter: '2 von 6 Einträgen',
        },
        {
          id: 'errors',
          titles: ['Subagent Warnung', 'Service Fehler'],
          counter: '2 von 6 Einträgen',
        },
      ];

      const panel = host().querySelector<HTMLElement>('#nd-notification-panel');
      for (const testCase of expectations) {
        const tab = queryTab(testCase.id);
        tab.click();
        fixture.detectChanges();

        expect(tab.getAttribute('aria-selected')).toBe('true');
        expect(tab.getAttribute('tabindex')).toBe('0');
        expect(tab.classList.contains('nd-filter-btn--active')).toBe(true);
        expect(panel?.getAttribute('aria-labelledby')).toBe(`nd-tab-${testCase.id}`);
        expect(normalizedText(host().querySelector('.nd-bulk-row .caption'))).toBe(
          testCase.counter,
        );
        expect(
          queryItems().map((item) => normalizedText(item.querySelector('.nd-item__title'))),
        ).toEqual(testCase.titles);
      }
    });

    it('supports ArrowRight, ArrowLeft, Home, and End keyboard navigation across tabs', async () => {
      const allTab = queryTab('all');
      const leftEvent = new KeyboardEvent('keydown', { key: 'ArrowLeft', cancelable: true });
      allTab.dispatchEvent(leftEvent);
      fixture.detectChanges();
      await Promise.resolve();
      expect(leftEvent.defaultPrevented).toBe(true);
      expect(component.activeFilter()).toBe('errors');
      expect(document.activeElement?.id).toBe('nd-tab-errors');

      const errorsTab = queryTab('errors');
      const rightEvent = new KeyboardEvent('keydown', { key: 'ArrowRight', cancelable: true });
      errorsTab.dispatchEvent(rightEvent);
      fixture.detectChanges();
      await Promise.resolve();
      expect(rightEvent.defaultPrevented).toBe(true);
      expect(component.activeFilter()).toBe('all');
      expect(document.activeElement?.id).toBe('nd-tab-all');

      const endEvent = new KeyboardEvent('keydown', { key: 'End', cancelable: true });
      allTab.dispatchEvent(endEvent);
      fixture.detectChanges();
      await Promise.resolve();
      expect(endEvent.defaultPrevented).toBe(true);
      expect(component.activeFilter()).toBe('errors');
      expect(document.activeElement?.id).toBe('nd-tab-errors');

      const homeEvent = new KeyboardEvent('keydown', { key: 'Home', cancelable: true });
      errorsTab.dispatchEvent(homeEvent);
      fixture.detectChanges();
      await Promise.resolve();
      expect(homeEvent.defaultPrevented).toBe(true);
      expect(component.activeFilter()).toBe('all');
      expect(document.activeElement?.id).toBe('nd-tab-all');

      const ignored = new KeyboardEvent('keydown', { key: 'ArrowDown', cancelable: true });
      allTab.dispatchEvent(ignored);
      expect(ignored.defaultPrevented).toBe(false);
      expect(component.activeFilter()).toBe('all');
    });
  });

  describe('read state, item actions, and bulk controls', () => {
    it('renders unread indicators, marks all read, and clears all items', () => {
      notificationsMock.items.set([
        makeNotification('u1', { title: 'Neu eins', read: false }),
        makeNotification('r1', { title: 'Gelesen eins', read: true }),
      ]);
      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();

      expect(normalizedText(host().querySelector('.nd-header__lead z-badge'))).toBe('1 neu');
      const rendered = queryItems();
      expect(rendered[0].classList.contains('nd-item--unread')).toBe(true);
      expect(rendered[0].getAttribute('aria-label')).toBe('Ungelesen: Neu eins');
      expect(rendered[0].querySelector('.nd-item__unread-dot')).not.toBeNull();
      expect(rendered[1].classList.contains('nd-item--unread')).toBe(false);
      expect(rendered[1].getAttribute('aria-label')).toBe('Gelesen eins');
      expect(rendered[1].querySelector('.nd-item__unread-dot')).toBeNull();

      queryTab('unread').click();
      fixture.detectChanges();
      expect(queryItems()).toHaveLength(1);

      queryButtonByText('Alle gelesen').click();
      fixture.detectChanges();
      expect(notificationsMock.markAllRead).toHaveBeenCalledTimes(1);
      expect(host().querySelector('.nd-header__lead z-badge')).toBeNull();
      expect(queryItems()).toHaveLength(0);
      expect(normalizedText(host().querySelector('.nd-empty .body-sm'))).toBe(
        'Keine Einträge für diesen Filter.',
      );
      expect(queryButtonByText('Alle gelesen').disabled).toBe(true);

      queryButtonByText('Leeren').click();
      fixture.detectChanges();
      expect(notificationsMock.clearAll).toHaveBeenCalledTimes(1);
      expect(normalizedText(host().querySelector('.nd-empty .body-sm'))).toBe(
        'Keine Benachrichtigungen vorhanden.',
      );
      expect(queryButtonByText('Leeren').disabled).toBe(true);
    });

    it('dismisses an item without marking it read, closing the drawer, or navigating', () => {
      notificationsMock.items.set([makeNotification('d1', { read: false, route: '/pipelines' })]);
      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();

      const dismissBtn = host().querySelector<HTMLButtonElement>('.nd-item__dismiss');
      dismissBtn?.click();
      fixture.detectChanges();

      expect(notificationsMock.dismiss).toHaveBeenCalledWith('d1');
      expect(notificationsMock.markRead).not.toHaveBeenCalled();
      expect(notificationsMock.closeDrawer).not.toHaveBeenCalled();
      expect(routerMock.navigateByUrl).not.toHaveBeenCalled();
      expect(queryItems()).toHaveLength(0);
    });

    it('opens items on click, Enter, and Space with workspace selection and route fallback', () => {
      notificationsMock.items.set([
        makeNotification('n1', {
          workspaceId: 'ws-1',
          workspaceName: 'Alpha',
          route: '/pipelines',
        }),
        makeNotification('n2', {
          workspaceId: 'ws-missing',
          route: undefined,
        }),
        makeNotification('n3', {
          workspaceId: undefined,
          route: '/services',
        }),
      ]);
      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();

      queryItems()[0].click();
      fixture.detectChanges();
      expect(notificationsMock.markRead).toHaveBeenCalledWith('n1');
      expect(stateMock.selectWorkspace).toHaveBeenCalledWith('ws-1');
      expect(notificationsMock.closeDrawer).toHaveBeenCalledTimes(1);
      expect(routerMock.navigateByUrl).toHaveBeenCalledWith('/pipelines');

      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();
      queryItems()[1].dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
      fixture.detectChanges();
      expect(notificationsMock.markRead).toHaveBeenCalledWith('n2');
      expect(stateMock.selectWorkspace).toHaveBeenCalledTimes(1);
      expect(routerMock.navigateByUrl).toHaveBeenCalledWith('/cockpit');

      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();
      const spaceEvent = new KeyboardEvent('keydown', {
        key: ' ',
        cancelable: true,
        bubbles: true,
      });
      queryItems()[2].dispatchEvent(spaceEvent);
      fixture.detectChanges();
      expect(spaceEvent.defaultPrevented).toBe(true);
      expect(notificationsMock.markRead).toHaveBeenCalledWith('n3');
      expect(routerMock.navigateByUrl).toHaveBeenCalledWith('/services');
    });
  });

  describe('presentation helpers and browser push footer', () => {
    it('renders severity classes, optional body/workspace badge, and maps category metadata', () => {
      notificationsMock.items.set([
        makeNotification('s1', {
          body: '',
          severity: 'danger',
          category: 'pipeline',
          workspaceName: 'Alpha',
        }),
        makeNotification('s2', {
          body: 'Warnungstext',
          severity: 'warning',
          category: 'subagent',
          workspaceName: undefined,
        }),
      ]);
      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();

      const rendered = queryItems();
      expect(rendered[0].classList.contains('nd-item--danger')).toBe(true);
      expect(rendered[0].querySelector('.nd-item__body')).toBeNull();
      expect(rendered[0].querySelectorAll('z-badge')).toHaveLength(2);
      expect(rendered[1].classList.contains('nd-item--warning')).toBe(true);
      expect(rendered[1].querySelector('.nd-item__body')?.textContent?.trim()).toBe('Warnungstext');
      expect(rendered[1].querySelectorAll('z-badge')).toHaveLength(1);

      const severities: ReadonlyArray<[AppNotificationSeverity, string]> = [
        ['success', 'success'],
        ['warning', 'warning'],
        ['danger', 'danger'],
        ['info', 'info'],
      ];
      for (const [severity, expected] of severities) {
        expect(component.severityBadge(severity)).toBe(expected);
      }

      const categories: ReadonlyArray<[AppNotificationCategory, string, string]> = [
        ['pipeline', 'alt_route', 'Pipeline'],
        ['subagent', 'smart_toy', 'Subagent'],
        ['agent', 'hub', 'Agent'],
        ['service', 'deployed_code', 'Service'],
        ['budget', 'monitoring', 'Budget'],
        ['automation', 'schedule', 'Automation'],
        ['system', 'info', 'System'],
      ];
      for (const [category, icon, label] of categories) {
        expect(component.categoryIcon(category)).toBe(icon);
        expect(component.categoryLabel(category)).toBe(label);
      }
    });

    it('formats invalid, recent, minute-ago, and older timestamps', () => {
      vi.useFakeTimers();
      vi.setSystemTime(new Date('2026-12-27T12:00:00.000Z'));

      expect(component.formatTime('invalid-date')).toBe('');
      expect(component.formatTime('2026-12-27T11:59:30.000Z')).toBe('Gerade eben');
      expect(component.formatTime('2026-12-27T11:45:00.000Z')).toBe('vor 15 Min.');

      const older = '2026-12-27T09:15:00.000Z';
      const expectedLocal = new Date(older).toLocaleTimeString('de-DE', {
        hour: '2-digit',
        minute: '2-digit',
      });
      expect(component.formatTime(older)).toBe(expectedLocal);
    });

    it('disables browser push button when unsupported or outside a secure context', () => {
      setup({ supported: false, isSecureBrowserContext: true });
      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();
      expect(normalizedText(host().querySelector('.nd-footer__push'))).toContain(
        'In-App aktiv · Browser-Push benötigt localhost/HTTPS',
      );
      expect(host().querySelector<HTMLButtonElement>('.nd-footer button')?.disabled).toBe(true);

      setup({ supported: true, isSecureBrowserContext: false });
      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();
      expect(normalizedText(host().querySelector('.nd-footer__push'))).toContain(
        'In-App aktiv · Browser-Push benötigt localhost/HTTPS',
      );
      expect(host().querySelector<HTMLButtonElement>('.nd-footer button')?.disabled).toBe(true);
    });

    it('toggles browser push and emits success, info, and error toasts', async () => {
      notificationsMock.drawerOpen.set(true);
      fixture.detectChanges();

      const pushBtn = host().querySelector<HTMLButtonElement>('.nd-footer button');
      expect(pushBtn?.disabled).toBe(false);
      expect(normalizedText(pushBtn)).toContain('Push Aus');
      expect(normalizedText(host().querySelector('.nd-footer__push'))).toContain(
        'Optional zusätzlich aktivierbar',
      );

      notificationsMock.toggle.mockImplementationOnce(async () => {
        notificationsMock.enabled.set(true);
        return true;
      });
      pushBtn?.click();
      await Promise.resolve();
      fixture.detectChanges();
      expect(toastMock.success).toHaveBeenCalledWith('Browser-Benachrichtigungen aktiviert.');
      expect(normalizedText(pushBtn)).toContain('Push An');
      expect(normalizedText(host().querySelector('.nd-footer__push'))).toContain(
        'Browser-Push zusätzlich aktiv',
      );

      notificationsMock.toggle.mockImplementationOnce(async () => {
        notificationsMock.enabled.set(false);
        return false;
      });
      pushBtn?.click();
      await Promise.resolve();
      fixture.detectChanges();
      expect(toastMock.show).toHaveBeenCalledWith('Browser-Benachrichtigungen deaktiviert.');
      expect(normalizedText(pushBtn)).toContain('Push Aus');

      notificationsMock.toggle.mockResolvedValueOnce(false);
      pushBtn?.click();
      await Promise.resolve();
      fixture.detectChanges();
      expect(toastMock.error).toHaveBeenCalledWith(
        'Browser-Benachrichtigungen wurden blockiert oder werden in diesem Kontext nicht unterstützt.',
      );
    });
  });
});
