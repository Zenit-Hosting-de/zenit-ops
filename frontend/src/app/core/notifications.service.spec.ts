import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import { BusEvent, PipelineRun } from './models';
import { AppNotification, NotificationsService } from './notifications.service';

const STORAGE_KEY = 'zenit_ops_notify';
const INBOX_STORAGE_KEY = 'zenit_ops_inbox_v1';

interface MockToast {
  warning: ReturnType<typeof vi.fn>;
  error: ReturnType<typeof vi.fn>;
  success: ReturnType<typeof vi.fn>;
}

interface MockRouter {
  navigate: ReturnType<typeof vi.fn>;
  navigateByUrl: ReturnType<typeof vi.fn>;
}

function makeEvent(overrides: Partial<BusEvent> = {}): BusEvent {
  return {
    id: 'ev-1',
    timestamp: '2026-12-27T10:00:00.000Z',
    workspaceId: 'ws-alpha',
    provider: 'claude',
    agentName: 'agent-1',
    type: 'task',
    message: 'Standardereignis',
    ...overrides,
  };
}

function makePipelineRun(overrides: Partial<PipelineRun> = {}): PipelineRun {
  return {
    id: 'pipe-1',
    workspaceId: 'ws-alpha',
    ticket: 'OPS-42: Test pipeline',
    startLayer: 'plan',
    status: 'RUNNING',
    useWorktrees: false,
    hopCount: 0,
    maxHops: 3,
    autoRetry: false,
    createdAt: '2026-12-27T09:50:00.000Z',
    updatedAt: '2026-12-27T10:00:00.000Z',
    layerOrder: ['plan', 'code'],
    layers: {},
    history: [],
    ...overrides,
  };
}

function makeStoredItem(id: string, overrides: Partial<AppNotification> = {}): AppNotification {
  return {
    id,
    title: `Titel ${id}`,
    body: `Text ${id}`,
    severity: 'info',
    category: 'system',
    timestamp: '2026-12-27T09:00:00.000Z',
    read: false,
    route: '/cockpit',
    ...overrides,
  };
}

class MockNotification {
  static permission: NotificationPermission = 'default';
  static requestPermission = vi.fn<() => Promise<NotificationPermission>>();
  static instances: MockNotification[] = [];
  static shouldThrow = false;

  readonly title: string;
  readonly options?: NotificationOptions;
  onclick: ((this: Notification, ev: Event) => unknown) | null = null;
  close = vi.fn();

  constructor(title: string, options?: NotificationOptions) {
    if (MockNotification.shouldThrow) {
      throw new Error('Notification blocked');
    }
    this.title = title;
    this.options = options;
    MockNotification.instances.push(this);
  }
}

describe('NotificationsService', () => {
  let toastMock: MockToast;
  let routerMock: MockRouter;
  const originalNotificationDescriptor = Object.getOwnPropertyDescriptor(
    globalThis,
    'Notification',
  );

  function setNotificationGlobal(value: unknown): void {
    Object.defineProperty(globalThis, 'Notification', {
      value,
      configurable: true,
      writable: true,
    });
  }

  function createService(): NotificationsService {
    TestBed.configureTestingModule({
      providers: [
        NotificationsService,
        { provide: ZToast, useValue: toastMock },
        { provide: Router, useValue: routerMock },
      ],
    });
    return TestBed.inject(NotificationsService);
  }

  beforeEach(() => {
    localStorage.clear();
    toastMock = {
      warning: vi.fn(),
      error: vi.fn(),
      success: vi.fn(),
    };
    routerMock = {
      navigate: vi.fn().mockResolvedValue(true),
      navigateByUrl: vi.fn().mockResolvedValue(true),
    };
    MockNotification.permission = 'default';
    MockNotification.requestPermission = vi.fn<() => Promise<NotificationPermission>>();
    MockNotification.instances = [];
    MockNotification.shouldThrow = false;
    setNotificationGlobal(MockNotification);
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    TestBed.resetTestingModule();
    localStorage.clear();
    if (originalNotificationDescriptor) {
      Object.defineProperty(globalThis, 'Notification', originalNotificationDescriptor);
    } else {
      Reflect.deleteProperty(globalThis, 'Notification');
    }
  });

  describe('drawer state', () => {
    it('opens, closes, and toggles the drawer signal', () => {
      const service = createService();

      expect(service.drawerOpen()).toBe(false);
      service.openDrawer();
      expect(service.drawerOpen()).toBe(true);
      service.toggleDrawer();
      expect(service.drawerOpen()).toBe(false);
      service.toggleDrawer();
      expect(service.drawerOpen()).toBe(true);
      service.closeDrawer();
      expect(service.drawerOpen()).toBe(false);
    });
  });

  describe('localStorage persistence and resilience', () => {
    it('loads valid persisted items, computes unreadCount, and seeds dedup tags', () => {
      localStorage.setItem(
        INBOX_STORAGE_KEY,
        JSON.stringify([
          makeStoredItem('n1', { read: false, tag: 'seed-tag' }),
          makeStoredItem('n2', { read: true }),
          null,
          'invalid',
          { id: 123, title: 'wrong id type' },
          { id: 'n3' },
        ]),
      );

      const service = createService();

      expect(service.items().map((i) => i.id)).toEqual(['n1', 'n2']);
      expect(service.unreadCount()).toBe(1);
      expect(
        service.push({
          title: 'Dup',
          body: 'Should be skipped',
          severity: 'info',
          category: 'system',
          tag: 'seed-tag',
        }),
      ).toBeNull();
    });

    it('recovers gracefully from corrupted or non-array JSON in localStorage', () => {
      localStorage.setItem(INBOX_STORAGE_KEY, '{corrupted json');
      expect(createService().items()).toEqual([]);

      TestBed.resetTestingModule();
      localStorage.setItem(INBOX_STORAGE_KEY, JSON.stringify({ id: 'not-an-array' }));
      expect(createService().items()).toEqual([]);

      TestBed.resetTestingModule();
      localStorage.setItem(INBOX_STORAGE_KEY, '"plain string"');
      expect(createService().items()).toEqual([]);
    });

    it('trims persisted inbox items beyond the 60-item cap on load', () => {
      const stored = Array.from({ length: 75 }, (_, i) => makeStoredItem(`item-${i}`));
      localStorage.setItem(INBOX_STORAGE_KEY, JSON.stringify(stored));

      const service = createService();

      expect(service.items()).toHaveLength(60);
      expect(service.items()[0].id).toBe('item-0');
      expect(service.items()[59].id).toBe('item-59');
    });

    it('handles localStorage read and write exceptions without throwing', () => {
      vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
        throw new Error('Storage denied');
      });
      vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
        throw new Error('Quota exceeded');
      });

      const service = createService();

      expect(service.items()).toEqual([]);
      expect(service.enabled()).toBe(false);
      expect(() =>
        service.push({
          title: 'Still works',
          body: 'In memory',
          severity: 'info',
          category: 'system',
        }),
      ).not.toThrow();
      expect(service.items()).toHaveLength(1);
    });
  });

  describe('inbox mutations', () => {
    it('supports markRead, markAllRead, dismiss, and clearAll with selective persistence', () => {
      const service = createService();
      const setItemSpy = vi.spyOn(Storage.prototype, 'setItem');

      const first = service.push({
        id: 'a',
        title: 'First',
        body: 'Body A',
        severity: 'info',
        category: 'system',
      });
      const second = service.push({
        id: 'b',
        title: 'Second',
        body: 'Body B',
        severity: 'warning',
        category: 'budget',
      });

      expect(first).not.toBeNull();
      expect(second).not.toBeNull();
      expect(service.unreadCount()).toBe(2);
      setItemSpy.mockClear();

      service.markRead('missing');
      expect(setItemSpy).not.toHaveBeenCalled();

      service.markRead('a');
      expect(service.unreadCount()).toBe(1);
      expect(service.items().find((i) => i.id === 'a')?.read).toBe(true);
      expect(setItemSpy).toHaveBeenCalledTimes(1);

      // Already read item does not trigger another write
      setItemSpy.mockClear();
      service.markRead('a');
      expect(setItemSpy).not.toHaveBeenCalled();

      service.markAllRead();
      expect(service.unreadCount()).toBe(0);
      expect(setItemSpy).toHaveBeenCalledTimes(1);

      // Calling markAllRead again is a no-op
      setItemSpy.mockClear();
      service.markAllRead();
      expect(setItemSpy).not.toHaveBeenCalled();

      service.dismiss('non-existent');
      expect(setItemSpy).not.toHaveBeenCalled();

      service.dismiss('a');
      expect(service.items().map((i) => i.id)).toEqual(['b']);
      expect(setItemSpy).toHaveBeenCalledTimes(1);

      const persisted = JSON.parse(localStorage.getItem(INBOX_STORAGE_KEY) || '[]') as AppNotification[];
      expect(persisted.map((i) => i.id)).toEqual(['b']);

      service.clearAll();
      expect(service.items()).toEqual([]);
      expect(service.unreadCount()).toBe(0);

      // Clearing an empty inbox is a no-op
      setItemSpy.mockClear();
      service.clearAll();
      expect(setItemSpy).not.toHaveBeenCalled();
    });
  });

  describe('push and notify', () => {
    it('normalizes fields, truncates long body text, enforces max cap, and deduplicates tags', () => {
      const service = createService();
      const longBody = `  ${'x'.repeat(300)}  `;

      const pushed = service.push({
        title: '   ',
        body: longBody,
        severity: 'info',
        category: 'system',
        workspaceId: 'global',
        workspaceName: '  Global WS  ',
        tag: '  unique-1  ',
      });

      expect(pushed).not.toBeNull();
      expect(pushed?.title).toBe('Zenit Ops');
      expect(pushed?.body).toHaveLength(260);
      expect(pushed?.body.endsWith('…')).toBe(true);
      expect(pushed?.workspaceId).toBeUndefined();
      expect(pushed?.workspaceName).toBe('Global WS');
      expect(pushed?.route).toBe('/cockpit');
      expect(pushed?.tag).toBe('unique-1');

      expect(service.notify('Dup', 'Body', 'unique-1')).toBe(false);
      expect(service.notify('Fresh', 'System body', 'unique-2')).toBe(true);
      expect(service.items()[0].category).toBe('system');
      expect(service.items()[0].severity).toBe('info');

      for (let i = 0; i < 65; i++) {
        service.push({
          id: `cap-${i}`,
          title: `Cap ${i}`,
          body: 'msg',
          severity: 'info',
          category: 'system',
        });
      }

      expect(service.items()).toHaveLength(60);
      expect(service.items()[0].id).toBe('cap-64');
      expect(service.unreadCount()).toBe(60);
    });

    it('evicts the oldest dedup tag after 500 distinct tags', () => {
      const service = createService();

      expect(service.notify('First', 'body', 'tag-0')).toBe(true);
      expect(service.notify('First dup', 'body', 'tag-0')).toBe(false);

      for (let i = 1; i < 500; i++) {
        service.notify(`N${i}`, 'body', `tag-${i}`);
      }
      // Adding tag-500 evicts tag-0 from the ring buffer
      expect(service.notify('N500', 'body', 'tag-500')).toBe(true);
      expect(service.notify('First again', 'body', 'tag-0')).toBe(true);
    });
  });

  describe('browser Notification API and toggle()', () => {
    it('reports unsupported when global Notification is unavailable', async () => {
      setNotificationGlobal(undefined);
      const service = createService();

      expect(service.supported).toBe(false);
      expect(service.permission()).toBe('denied');
      expect(service.enabled()).toBe(false);

      await expect(service.toggle()).resolves.toBe(false);
      expect(localStorage.getItem(STORAGE_KEY)).toBe('false');
    });

    it('restores enabled=true only when permission is granted and storage flag is true', () => {
      MockNotification.permission = 'granted';
      localStorage.setItem(STORAGE_KEY, 'true');

      const service = createService();

      expect(service.permission()).toBe('granted');
      expect(service.enabled()).toBe(true);
    });

    it('requests permission on default, handles grant/deny/error, and disables when enabled', async () => {
      const service = createService();

      MockNotification.requestPermission.mockResolvedValueOnce('granted');
      await expect(service.toggle()).resolves.toBe(true);
      expect(service.enabled()).toBe(true);
      expect(service.permission()).toBe('granted');
      expect(localStorage.getItem(STORAGE_KEY)).toBe('true');

      // Disabling skips permission request
      await expect(service.toggle()).resolves.toBe(false);
      expect(service.enabled()).toBe(false);
      expect(localStorage.getItem(STORAGE_KEY)).toBe('false');

      // Permission reset to default and request rejects -> denied
      MockNotification.permission = 'default';
      MockNotification.requestPermission.mockRejectedValueOnce(new Error('denied by browser'));
      await expect(service.toggle()).resolves.toBe(false);
      expect(service.permission()).toBe('denied');
      expect(service.enabled()).toBe(false);
    });

    it('sends browser notifications when enabled, respects browserNotify=false, and handles onclick/errors', () => {
      MockNotification.permission = 'granted';
      localStorage.setItem(STORAGE_KEY, 'true');
      const focusSpy = vi.spyOn(window, 'focus').mockImplementation(() => undefined);
      const service = createService();

      service.push({
        title: 'Visible',
        body: 'Hello browser',
        severity: 'info',
        category: 'system',
        tag: 'bn-1',
      });
      expect(MockNotification.instances).toHaveLength(1);
      expect(MockNotification.instances[0].title).toBe('Zenit Ops · Visible');
      expect(MockNotification.instances[0].options).toEqual({
        body: 'Hello browser',
        tag: 'bn-1',
      });

      const instance = MockNotification.instances[0];
      instance.onclick?.call(instance as unknown as Notification, new Event('click'));
      expect(focusSpy).toHaveBeenCalledTimes(1);
      expect(instance.close).toHaveBeenCalledTimes(1);

      // browserNotify: false skips native notification
      service.push({
        title: 'Silent',
        body: 'Inbox only',
        severity: 'info',
        category: 'system',
        browserNotify: false,
      });
      expect(MockNotification.instances).toHaveLength(1);

      // Constructor throwing is swallowed
      MockNotification.shouldThrow = true;
      expect(() =>
        service.push({
          title: 'Crash',
          body: 'Safe',
          severity: 'danger',
          category: 'system',
        }),
      ).not.toThrow();

      // Permission revoked externally syncs signal and skips creating Notification
      MockNotification.shouldThrow = false;
      MockNotification.permission = 'denied';
      service.push({
        title: 'Revoked',
        body: 'No popup',
        severity: 'info',
        category: 'system',
      });
      expect(service.permission()).toBe('denied');
      expect(MockNotification.instances).toHaveLength(1);
    });
  });

  describe('handleBusEvent classification, enrichment, deduplication, and throttling', () => {
    it('ignores nullish and unrelated bus events', () => {
      const service = createService();

      expect(service.handleBusEvent(null as unknown as BusEvent)).toBe(false);
      expect(service.handleBusEvent(makeEvent({ type: 'stdout', message: 'log line' }))).toBe(
        false,
      );
      expect(service.items()).toEqual([]);
    });

    it('classifies all pipeline lifecycle states and enriches workspaceName', () => {
      vi.useFakeTimers();
      vi.setSystemTime(new Date('2026-12-27T10:00:00.000Z'));
      const service = createService();

      // AWAITING_APPROVAL via pendingApproval
      const approvalRun = makePipelineRun({
        status: 'AWAITING_APPROVAL',
        pendingApproval: {
          id: 'appr-1',
          fromLayer: 'plan',
          targetLayer: 'code',
          request: 'Bitte freigeben',
          createdAt: '2026-12-27T10:00:00.000Z',
        },
      });
      expect(
        service.handleBusEvent(
          makeEvent({ id: 'p1', runId: 'pipe-1', data: { pipelineRun: approvalRun } }),
          'Core API',
        ),
      ).toBe(true);
      expect(service.items()[0]).toMatchObject({
        severity: 'warning',
        category: 'pipeline',
        workspaceId: 'ws-alpha',
        workspaceName: 'Core API',
        route: '/pipelines',
        title: 'Pipeline-Freigabe erforderlich (OPS-42: Test pipeline)',
        body: 'plan → code: Bitte freigeben',
      });
      expect(toastMock.warning).toHaveBeenCalledTimes(1);

      // Duplicate approval event is ignored
      expect(
        service.handleBusEvent(
          makeEvent({ id: 'p1-dup', runId: 'pipe-1', data: { pipelineRun: approvalRun } }),
        ),
      ).toBe(false);

      // Action callback closes drawer and navigates with workspace query param
      service.openDrawer();
      const warningOpts = toastMock.warning.mock.calls[0][1] as { action: () => void };
      warningOpts.action();
      expect(service.drawerOpen()).toBe(false);
      expect(routerMock.navigate).toHaveBeenCalledWith(['/pipelines'], {
        queryParams: { ws: 'ws-alpha' },
      });

      // BLOCKED via kind with global workspace uses navigateByUrl
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'p2',
            workspaceId: 'global',
            runId: 'pipe-2',
            message: 'Rückfrage offen',
            data: { kind: 'pipeline_blocked', layerId: 'review' },
          }),
        ),
      ).toBe(true);
      expect(service.items()[0]).toMatchObject({
        severity: 'warning',
        category: 'pipeline',
        workspaceId: undefined,
        title: 'Pipeline blockiert (review)',
        body: 'Rückfrage offen',
      });
      const blockedOpts = toastMock.warning.mock.calls[1][1] as { action: () => void };
      blockedOpts.action();
      expect(routerMock.navigateByUrl).toHaveBeenCalledWith('/pipelines');

      // FAILED_HOOK uses layer retryCount for dedup tag
      const hookRun = makePipelineRun({
        id: 'pipe-3',
        layers: {
          code: {
            layerId: 'code',
            status: 'FAILED_HOOK',
            retryCount: 1,
          } as unknown as PipelineRun['layers'][string],
        },
      });
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'p3',
            runId: 'pipe-3',
            message: 'Lint failed',
            data: { state: 'FAILED_HOOK', layerId: 'code', pipelineRun: hookRun },
          }),
        ),
      ).toBe(true);
      expect(service.items()[0]).toMatchObject({
        severity: 'danger',
        category: 'pipeline',
        title: 'Post-Hook fehlgeschlagen (code)',
        body: 'Lint failed',
      });
      expect(toastMock.error).toHaveBeenCalledWith(
        'Lint failed',
        expect.objectContaining({ duration: 10_000 }),
      );

      // Same retryCount deduped; incremented retryCount accepted
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'p3-dup',
            runId: 'pipe-3',
            data: { state: 'FAILED_HOOK', layerId: 'code', pipelineRun: hookRun },
          }),
        ),
      ).toBe(false);
      const hookRunRetry2 = makePipelineRun({
        id: 'pipe-3',
        layers: {
          code: {
            layerId: 'code',
            status: 'FAILED_HOOK',
            retryCount: 2,
          } as unknown as PipelineRun['layers'][string],
        },
      });
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'p3-r2',
            runId: 'pipe-3',
            data: { state: 'FAILED_HOOK', layerId: 'code', pipelineRun: hookRunRetry2 },
          }),
        ),
      ).toBe(true);
      // Toast deduped within 10s
      expect(toastMock.error).toHaveBeenCalledTimes(1);

      vi.advanceTimersByTime(10_001);
      // FAILED state on another run fires toast.error
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'p4',
            runId: 'pipe-4',
            message: 'Build crashed',
            data: { kind: 'pipeline_failed', layerId: 'verify' },
          }),
        ),
      ).toBe(true);
      expect(service.items()[0]).toMatchObject({
        severity: 'danger',
        category: 'pipeline',
        title: 'Pipeline fehlgeschlagen (verify)',
      });
      expect(toastMock.error).toHaveBeenCalledTimes(2);

      // DONE state via !run && dataState === 'DONE'
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'p5',
            runId: 'pipe-5',
            data: { state: 'DONE' },
          }),
        ),
      ).toBe(true);
      expect(service.items()[0]).toMatchObject({
        severity: 'success',
        category: 'pipeline',
        title: 'Pipeline abgeschlossen',
      });
      expect(toastMock.success).toHaveBeenCalledTimes(1);

      // RUNNING state produces no pipeline notification
      expect(
        service.handleBusEvent(
          makeEvent({ id: 'p6', runId: 'pipe-6', data: { state: 'RUNNING' } }),
        ),
      ).toBe(false);
    });

    it('classifies budget warnings/errors and falls through from non-terminal pipeline states', () => {
      const service = createService();

      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'b1',
            agentName: 'budget-guardian',
            provider: 'codex',
            type: 'metric',
            message: '80% erreicht',
            data: { state: 'RUNNING', budget: true },
          }),
          'Billing',
        ),
      ).toBe(true);
      expect(service.items()[0]).toMatchObject({
        severity: 'warning',
        category: 'budget',
        route: '/telemetry',
        title: 'Budget-Warnung (codex)',
        workspaceName: 'Billing',
      });

      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'b2',
            agentName: 'other',
            provider: '',
            type: 'error',
            message: '',
            data: { budget: { exceeded: true } },
          }),
        ),
      ).toBe(true);
      expect(service.items()[0]).toMatchObject({
        severity: 'danger',
        category: 'budget',
        title: 'Budget-Limit erreicht (Provider)',
      });
    });

    it('handles DevStack crashes immediately and throttles non-crash service errors for 60s', () => {
      vi.useFakeTimers();
      vi.setSystemTime(new Date('2026-12-27T10:00:00.000Z'));
      const service = createService();

      // Non-crash stderr error
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 's1',
            provider: 'devstack',
            agentName: 'api',
            type: 'error',
            message: 'transient connection reset',
            data: { serviceId: 'svc-api' },
          }),
        ),
      ).toBe(true);
      expect(service.items()[0]).toMatchObject({
        severity: 'danger',
        category: 'service',
        route: '/services',
        title: 'Service-Fehler: api',
      });
      expect(toastMock.error).not.toHaveBeenCalled();

      // Throttled within 60s for same workspace+service
      vi.advanceTimersByTime(30_000);
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 's2',
            provider: 'devstack',
            agentName: 'api',
            type: 'error',
            message: 'another stderr line',
            data: { serviceId: 'svc-api' },
          }),
        ),
      ).toBe(false);

      // Different service is not throttled
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 's3',
            provider: 'devstack',
            agentName: 'worker',
            type: 'error',
            message: 'worker stderr',
            data: { serviceId: 'svc-worker' },
          }),
        ),
      ).toBe(true);

      // After 60s, same service notifies again
      vi.advanceTimersByTime(31_000);
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 's4',
            provider: 'devstack',
            agentName: 'api',
            type: 'error',
            message: 'still failing',
            data: { serviceId: 'svc-api' },
          }),
        ),
      ).toBe(true);

      // Crash via exitCode bypasses throttling and shows toast
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 's5',
            provider: 'devstack',
            agentName: 'api',
            type: 'error',
            message: 'exited unexpectedly',
            data: { serviceId: 'svc-api', exitCode: 137 },
          }),
        ),
      ).toBe(true);
      expect(service.items()[0]).toMatchObject({
        title: 'Service abgestürzt: api',
        category: 'service',
      });
      expect(toastMock.error).toHaveBeenCalledTimes(1);

      // Crash via localized message keyword
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 's6',
            provider: 'devstack',
            agentName: 'db',
            type: 'error',
            message: 'Datenbank ist ABGESTÜRZT',
            data: { serviceId: 'svc-db' },
          }),
        ),
      ).toBe(true);
      expect(service.items()[0].title).toBe('Service abgestürzt: db');
      expect(toastMock.error).toHaveBeenCalledTimes(2);
    });

    it('classifies scheduler automation failures', () => {
      const service = createService();

      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'a1',
            agentName: 'scheduler',
            type: 'task',
            message: 'Nightly backup failed',
            data: { ok: false, taskId: 't-1', taskName: 'Nightly Backup' },
          }),
        ),
      ).toBe(true);
      expect(service.items()[0]).toMatchObject({
        severity: 'danger',
        category: 'automation',
        route: '/automations',
        title: 'Automation fehlgeschlagen: Nightly Backup',
        body: 'Nightly backup failed',
      });

      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'a2',
            agentName: 'scheduler',
            type: 'error',
            message: '',
          }),
        ),
      ).toBe(true);
      expect(service.items()[0]).toMatchObject({
        title: 'Automation fehlgeschlagen',
        category: 'automation',
      });
    });

    it('classifies subagent and agent jobs, deduplicates them, and skips pipe-* layer jobs', () => {
      const service = createService();

      // Subagent via ev.subagent
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'j1',
            subagent: 'qa-tester',
            type: 'task',
            message: 'Alle Checks grün',
            data: { jobId: 'job-1', status: 'COMPLETED' },
          }),
          'Frontend',
        ),
      ).toBe(true);
      expect(service.items()[0]).toMatchObject({
        severity: 'success',
        category: 'subagent',
        route: '/agents',
        workspaceName: 'Frontend',
        title: 'Subagent abgeschlossen (qa-tester)',
      });

      // Duplicate jobId + status ignored
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'j1-dup',
            subagent: 'qa-tester',
            data: { jobId: 'job-1', status: 'COMPLETED' },
          }),
        ),
      ).toBe(false);

      // Subagent via agentName prefix; type='error' marks failure even with status='COMPLETED'
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'j2',
            agentName: 'subagent:reviewer',
            type: 'error',
            message: 'Review failed',
            data: { jobId: 'job-2', status: 'COMPLETED' },
          }),
        ),
      ).toBe(true);
      expect(service.items()[0]).toMatchObject({
        severity: 'danger',
        category: 'subagent',
        title: 'Subagent fehlgeschlagen (reviewer)',
      });

      // Regular agent job COMPLETED and FAILED
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'j3',
            agentName: 'builder',
            type: 'task',
            message: 'Done',
            data: { jobId: 'job-3', status: 'COMPLETED' },
          }),
        ),
      ).toBe(true);
      expect(service.items()[0]).toMatchObject({
        severity: 'success',
        category: 'agent',
        route: '/mission-control',
        title: 'Agent-Job abgeschlossen (builder)',
      });

      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'j4',
            agentName: '',
            provider: 'gemini',
            type: 'error',
            message: 'Exit 1',
            data: { jobId: 'job-4', status: 'FAILED' },
          }),
        ),
      ).toBe(true);
      expect(service.items()[0]).toMatchObject({
        severity: 'danger',
        category: 'agent',
        title: 'Agent-Job fehlgeschlagen (gemini)',
      });

      // Inner pipeline layer jobs (runId starting with pipe-) are skipped
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'j5',
            runId: 'pipe-99',
            agentName: 'coder',
            data: { jobId: 'job-5', status: 'COMPLETED' },
          }),
        ),
      ).toBe(false);

      // Non-terminal job status is ignored
      expect(
        service.handleBusEvent(
          makeEvent({
            id: 'j6',
            agentName: 'coder',
            data: { jobId: 'job-6', status: 'RUNNING' },
          }),
        ),
      ).toBe(false);

      expect(service.unreadCount()).toBe(4);
      const categories = new Set(service.items().map((item) => item.category));
      expect(categories).toEqual(new Set(['subagent', 'agent']));
    });
  });
});
