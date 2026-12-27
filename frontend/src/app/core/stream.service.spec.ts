import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { ApiService } from './api.service';
import { AuthService } from './auth.service';
import { LayerConfig, Workspace } from './models';
import { NotificationsService } from './notifications.service';
import { WorkstationStateService, workspacesStructurallyEqual } from './stream.service';

interface MockSocketInstance {
  url: string;
  onopen: ((ev: Event) => void) | null;
  onmessage: ((ev: MessageEvent) => void) | null;
  onclose: ((ev: CloseEvent) => void) | null;
  onerror: ((ev: Event) => void) | null;
  close: ReturnType<typeof vi.fn>;
}

interface MockEventSourceInstance {
  url: string;
  onopen: ((ev: Event) => void) | null;
  onerror: ((ev: Event) => void) | null;
  listeners: Map<string, Array<(ev: Event) => void>>;
  addEventListener: ReturnType<typeof vi.fn>;
  close: ReturnType<typeof vi.fn>;
}

function makeWorkspace(overrides: Partial<Workspace> = {}): Workspace {
  const baseLayer: LayerConfig = {
    id: 'backend',
    name: 'Backend',
    path: '/repo/backend',
    triggers: ['api'],
    canRequest: [],
    requireApproval: false,
    maxHops: 2,
  };
  return {
    id: 'ws-1',
    name: 'Zenit Ops',
    path: '/repo/zenit-ops',
    group: 'platform',
    defaultProvider: 'claude-code',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-02T00:00:00Z',
    hasHarness: true,
    hasClaudeDir: true,
    sshGroups: ['prod'],
    layers: [baseLayer],
    runtime: {
      workspaceId: 'ws-1',
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('WorkstationStateService', () => {
  let service: WorkstationStateService;
  let mockAuth: {
    token: ReturnType<typeof signal<string>>;
    authenticated: ReturnType<typeof signal<boolean>>;
    isLocal: ReturnType<typeof signal<boolean>>;
    onUnauthorized: ReturnType<typeof vi.fn>;
    requestStreamTicket: ReturnType<typeof vi.fn>;
  };
  let mockApi: {
    getSystemInfo: ReturnType<typeof vi.fn>;
    getProviders: ReturnType<typeof vi.fn>;
    listWorkspaces: ReturnType<typeof vi.fn>;
    getTelemetrySummary: ReturnType<typeof vi.fn>;
    getSystemMetrics: ReturnType<typeof vi.fn>;
    checkUpdate: ReturnType<typeof vi.fn>;
    getWorkspaceEvents: ReturnType<typeof vi.fn>;
    listPipelineRuns: ReturnType<typeof vi.fn>;
    setDefaultProvider: ReturnType<typeof vi.fn>;
  };
  let mockNotifications: {
    handleBusEvent: ReturnType<typeof vi.fn>;
  };
  let unauthorizedCallback: (() => void) | null;
  let createdSockets: MockSocketInstance[];
  let createdEventSources: MockEventSourceInstance[];
  let originalWebSocket: typeof globalThis.WebSocket;
  let originalEventSource: typeof globalThis.EventSource;

  beforeEach(() => {
    vi.useFakeTimers();
    localStorage.clear();
    unauthorizedCallback = null;
    createdSockets = [];
    createdEventSources = [];

    originalWebSocket = globalThis.WebSocket;
    originalEventSource = globalThis.EventSource;

    class MockWebSocket {
      url: string;
      onopen: ((ev: Event) => void) | null = null;
      onmessage: ((ev: MessageEvent) => void) | null = null;
      onclose: ((ev: CloseEvent) => void) | null = null;
      onerror: ((ev: Event) => void) | null = null;
      close = vi.fn();

      constructor(url: string) {
        this.url = url;
        createdSockets.push(this);
      }
    }

    class MockEventSource {
      url: string;
      onopen: ((ev: Event) => void) | null = null;
      onerror: ((ev: Event) => void) | null = null;
      listeners = new Map<string, Array<(ev: Event) => void>>();
      addEventListener = vi.fn((type: string, cb: (ev: Event) => void) => {
        const list = this.listeners.get(type) ?? [];
        list.push(cb);
        this.listeners.set(type, list);
      });
      close = vi.fn();

      constructor(url: string) {
        this.url = url;
        createdEventSources.push(this);
      }
    }

    vi.stubGlobal('WebSocket', MockWebSocket);
    vi.stubGlobal('EventSource', MockEventSource);

    mockAuth = {
      token: signal<string>('MASTER_TOKEN'),
      authenticated: signal<boolean>(true),
      isLocal: signal<boolean>(false),
      onUnauthorized: vi.fn((cb: () => void) => {
        unauthorizedCallback = cb;
        return () => {
          if (unauthorizedCallback === cb) {
            unauthorizedCallback = null;
          }
        };
      }),
      requestStreamTicket: vi.fn(async () => 'ticket-abc'),
    };

    mockApi = {
      getSystemInfo: vi.fn(async () => ({ defaultProvider: 'claude-code' })),
      getProviders: vi.fn(async () => ({ providers: [], defaultProvider: 'claude-code' })),
      listWorkspaces: vi.fn(async () => ({ workspaces: [makeWorkspace()] })),
      getTelemetrySummary: vi.fn(async () => ({
        todayTokens: 0,
        todayCostUsd: 0,
        weeklyTokens: 0,
        weeklyCostUsd: 0,
        byProvider: {},
        recentRecords: [],
        budgets: {},
      })),
      getSystemMetrics: vi.fn(async () => ({
        timestamp: '2026-01-01T00:00:00Z',
        uptimeSeconds: 10,
        activeProcesses: 0,
        queueLength: 0,
        goRoutines: 10,
        numCpu: 4,
        cpuPercent: 1,
        processMemMb: 20,
        hostMemUsedMb: 100,
        hostMemTotalMb: 1000,
        hostMemPercent: 10,
        activeRuns: [],
      })),
      checkUpdate: vi.fn(async () => null),
      getWorkspaceEvents: vi.fn(async () => ({ events: [] })),
      listPipelineRuns: vi.fn(async () => ({ runs: [] })),
      setDefaultProvider: vi.fn(async () => ({})),
    };

    mockNotifications = {
      handleBusEvent: vi.fn(),
    };

    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: AuthService, useValue: mockAuth },
        { provide: ApiService, useValue: mockApi },
        { provide: NotificationsService, useValue: mockNotifications },
      ],
    });

    service = TestBed.inject(WorkstationStateService);
  });

  afterEach(() => {
    service.disconnect();
    vi.stubGlobal('WebSocket', originalWebSocket);
    vi.stubGlobal('EventSource', originalEventSource);
    vi.useRealTimers();
    localStorage.clear();
  });

  describe('workspacesStructurallyEqual and computed stability', () => {
    it('matches identical structures and treats omitted vs undefined fields as equal', () => {
      const a = makeWorkspace({ description: undefined });
      const b = makeWorkspace();
      expect(workspacesStructurallyEqual(a, b)).toBe(true);
      expect(workspacesStructurallyEqual(null, null)).toBe(true);
      expect(workspacesStructurallyEqual(a, null)).toBe(false);
    });

    it('detects changes in scalar, array, layer, runtime, and wire-only fields', () => {
      const base = makeWorkspace();
      expect(workspacesStructurallyEqual(base, makeWorkspace({ name: 'Renamed' }))).toBe(false);
      expect(workspacesStructurallyEqual(base, makeWorkspace({ updatedAt: '2026-02-01T00:00:00Z' }))).toBe(false);
      expect(workspacesStructurallyEqual(base, makeWorkspace({ sshGroups: ['staging'] }))).toBe(false);
      expect(
        workspacesStructurallyEqual(
          base,
          makeWorkspace({
            layers: [{ ...base.layers![0], model: 'sonnet' }],
          }),
        ),
      ).toBe(false);
      expect(
        workspacesStructurallyEqual(
          base,
          makeWorkspace({
            runtime: { workspaceId: 'ws-1', status: 'RUNNING', queue: [] },
          }),
        ),
      ).toBe(false);

      const withWirePolicy = { ...base, policy: { maxParallelRuns: 2 } } as Workspace;
      expect(workspacesStructurallyEqual(base, withWirePolicy)).toBe(false);
    });

    it('keeps selectedWorkspace computed reference stable on structurally identical updates', () => {
      const first = makeWorkspace();
      service.workspaces.set([first]);
      service.selectedWorkspaceId.set('ws-1');

      const ref1 = service.selectedWorkspace();
      service.workspaces.set([makeWorkspace()]);
      const ref2 = service.selectedWorkspace();
      expect(ref2).toBe(ref1);

      const updated = makeWorkspace({
        runtime: { workspaceId: 'ws-1', status: 'RUNNING', queue: [] },
      });
      service.workspaces.set([updated]);
      const ref3 = service.selectedWorkspace();
      expect(ref3).not.toBe(ref1);
      expect(ref3?.runtime.status).toBe('RUNNING');
    });
  });

  describe('selectWorkspace', () => {
    it('trims id, persists selection, and loads workspace history and pipeline runs', async () => {
      service.workspaces.set([makeWorkspace({ id: 'ws-1' }), makeWorkspace({ id: 'ws-2', name: 'Second' })]);
      service.selectWorkspace('  ws-2  ', false);
      await flushMicrotasks();

      expect(service.selectedWorkspaceId()).toBe('ws-2');
      expect(service.selectedWorkspace()?.name).toBe('Second');
      expect(localStorage.getItem('zenit.selectedWorkspaceId')).toBe('ws-2');
      expect(mockApi.getWorkspaceEvents).toHaveBeenCalledWith('ws-2', 250);
      expect(mockApi.listPipelineRuns).toHaveBeenCalledWith('ws-2');
    });
  });

  describe('stream ticket authentication and stale guards', () => {
    it('uses one-time ticket on WebSocket URL and never leaks master token', async () => {
      mockAuth.requestStreamTicket.mockResolvedValueOnce('stk-ws-42');

      await service.init();
      await flushMicrotasks();

      expect(mockAuth.requestStreamTicket).toHaveBeenCalledTimes(1);
      expect(createdSockets).toHaveLength(1);
      const parsed = new URL(createdSockets[0].url);
      expect(parsed.pathname).toBe('/api/events/ws');
      expect(parsed.searchParams.get('ticket')).toBe('stk-ws-42');
      expect(parsed.searchParams.get('token')).toBeNull();
    });

    it('fails closed without opening a WebSocket when remote stream ticket returns empty', async () => {
      mockAuth.requestStreamTicket.mockResolvedValueOnce('');

      await service.init();
      await flushMicrotasks();

      expect(mockAuth.requestStreamTicket).toHaveBeenCalledTimes(1);
      expect(createdSockets).toHaveLength(0);
      expect(service.wsConnected()).toBe(false);
      expect(service.streamMode()).toBe('disconnected');
    });

    it('omits both ticket and token on local sessions', async () => {
      mockAuth.isLocal.set(true);
      mockAuth.token.set('');

      await service.init();
      await flushMicrotasks();

      expect(mockAuth.requestStreamTicket).not.toHaveBeenCalled();
      expect(createdSockets).toHaveLength(1);
      const parsed = new URL(createdSockets[0].url);
      expect(parsed.searchParams.get('ticket')).toBeNull();
      expect(parsed.searchParams.get('token')).toBeNull();
    });

    it('aborts in-flight WebSocket creation if disconnect() runs before ticket resolves', async () => {
      let resolveTicket!: (val: string) => void;
      mockAuth.requestStreamTicket.mockImplementationOnce(
        () =>
          new Promise<string>((resolve) => {
            resolveTicket = resolve;
          }),
      );

      await service.init();
      expect(createdSockets).toHaveLength(0);

      service.disconnect();
      resolveTicket('late-ticket');
      await flushMicrotasks();

      expect(createdSockets).toHaveLength(0);
      expect(service.streamMode()).toBe('disconnected');
      expect(service.wsConnected()).toBe(false);
    });

    it('uses one-time ticket and lastEventId when falling back to SSE after repeated WS failures', async () => {
      mockAuth.requestStreamTicket.mockResolvedValue('stk-stream-1');

      await service.init();
      await flushMicrotasks();

      // Simulate 3 consecutive WS handshake failures (2s, 4s, 8s backoff)
      for (let i = 0; i < 3; i += 1) {
        const sock = createdSockets[createdSockets.length - 1];
        expect(sock).toBeDefined();
        sock.onmessage?.({
          data: JSON.stringify({
            id: 'evt-77',
            timestamp: '2026-01-01T00:00:00Z',
            workspaceId: 'ws-1',
            provider: 'claude-code',
            agentName: 'agent',
            type: 'stdout',
            message: 'hi',
          }),
        } as MessageEvent);
        sock.onclose?.({} as CloseEvent);
        await vi.advanceTimersByTimeAsync(10_000);
        await flushMicrotasks();
      }

      expect(createdEventSources.length).toBeGreaterThanOrEqual(1);
      const esUrl = new URL(createdEventSources[0].url, 'http://127.0.0.1:4200');
      expect(esUrl.pathname).toBe('/api/events/stream');
      expect(esUrl.searchParams.get('ticket')).toBe('stk-stream-1');
      expect(esUrl.searchParams.get('token')).toBeNull();
      expect(esUrl.searchParams.get('lastEventId')).toBe('evt-77');
    });

    it('fails closed without opening EventSource when SSE stream ticket returns empty', async () => {
      mockAuth.requestStreamTicket
        .mockResolvedValueOnce('stk-ws-1')
        .mockResolvedValueOnce('stk-ws-2')
        .mockResolvedValueOnce('stk-ws-3')
        .mockResolvedValue('');

      await service.init();
      await flushMicrotasks();

      for (let i = 0; i < 3; i += 1) {
        const sock = createdSockets[createdSockets.length - 1];
        expect(sock).toBeDefined();
        sock.onclose?.({} as CloseEvent);
        await vi.advanceTimersByTimeAsync(10_000);
        await flushMicrotasks();
      }

      expect(createdEventSources).toHaveLength(0);
      expect(service.wsConnected()).toBe(false);
      expect(service.streamMode()).toBe('disconnected');
    });

    it('disconnects immediately when auth notifies unauthorized', async () => {
      await service.init();
      await flushMicrotasks();
      expect(createdSockets).toHaveLength(1);
      createdSockets[0].onopen?.({} as Event);
      expect(service.wsConnected()).toBe(true);

      unauthorizedCallback?.();
      expect(service.wsConnected()).toBe(false);
      expect(service.streamMode()).toBe('disconnected');
      expect(createdSockets[0].close).toHaveBeenCalled();
    });
  });

  describe('live-aware polling intervals', () => {
    it('switches polling dynamically between 6s (disconnected) and 60s (live)', async () => {
      await service.init();
      await flushMicrotasks();
      mockApi.listWorkspaces.mockClear();

      // Initially disconnected: should poll every 6s
      await vi.advanceTimersByTimeAsync(6_000);
      expect(mockApi.listWorkspaces).toHaveBeenCalledTimes(1);

      // WS connects: switches to 60s interval
      createdSockets[0].onopen?.({} as Event);
      expect(service.wsConnected()).toBe(true);
      mockApi.listWorkspaces.mockClear();

      await vi.advanceTimersByTimeAsync(59_000);
      expect(mockApi.listWorkspaces).not.toHaveBeenCalled();

      await vi.advanceTimersByTimeAsync(1_000);
      expect(mockApi.listWorkspaces).toHaveBeenCalledTimes(1);

      // WS drops: switches back to 6s fallback interval
      createdSockets[0].onclose?.({} as CloseEvent);
      expect(service.wsConnected()).toBe(false);
      mockApi.listWorkspaces.mockClear();

      await vi.advanceTimersByTimeAsync(6_000);
      expect(mockApi.listWorkspaces).toHaveBeenCalledTimes(1);
    });
  });
});
