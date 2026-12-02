import { DestroyRef, Injectable, computed, inject, signal } from '@angular/core';
import { ApiService } from './api.service';
import { AuthService } from './auth.service';
import { NotificationsService } from './notifications.service';
import {
  BusEvent,
  PipelineRun,
  ProviderStatus,
  SystemInfo,
  SystemMetrics,
  UpdateCheckResult,
  UsageSummary,
  Workspace,
} from './models';

function workspacesStructurallyEqual(a: Workspace | null, b: Workspace | null): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  return JSON.stringify(a) === JSON.stringify(b);
}

@Injectable({ providedIn: 'root' })
export class WorkstationStateService {
  private readonly api = inject(ApiService);
  private readonly auth = inject(AuthService);
  private readonly notifications = inject(NotificationsService);
  private readonly destroyRef = inject(DestroyRef);

  readonly workspaces = signal<Workspace[]>([]);
  readonly selectedWorkspaceId = signal<string>('');
  readonly providers = signal<ProviderStatus[]>([]);
  readonly activeProvider = signal<string>('claude-code');
  readonly systemInfo = signal<SystemInfo | null>(null);
  readonly updateStatus = signal<UpdateCheckResult | null>(null);
  readonly usageSummary = signal<UsageSummary | null>(null);
  readonly systemMetrics = signal<SystemMetrics | null>(null);
  readonly eventsByWorkspace = signal<Record<string, BusEvent[]>>({});
  readonly pipelineRunsByWorkspace = signal<Record<string, PipelineRun[]>>({});
  readonly wsConnected = signal<boolean>(false);

  readonly selectedWorkspace = computed<Workspace | null>(
    () => {
      const id = this.selectedWorkspaceId();
      const list = this.workspaces();
      if (!list.length) return null;
      return list.find((w) => w.id === id) ?? list[0];
    },
    { equal: workspacesStructurallyEqual },
  );

  readonly selectedWorkspaceIdResolved = computed<string>(() => this.selectedWorkspace()?.id ?? '');

  readonly activeEvents = computed<BusEvent[]>(() => {
    const ws = this.selectedWorkspace();
    if (!ws) return [];
    return this.eventsByWorkspace()[ws.id] ?? [];
  });

  readonly activePipelineRuns = computed<PipelineRun[]>(() => {
    const ws = this.selectedWorkspace();
    if (!ws) return [];
    return this.pipelineRunsByWorkspace()[ws.id] ?? [];
  });

  readonly weeklyBudgetPercent = computed<number>(() => {
    const summary = this.usageSummary();
    if (!summary?.budgets) return 0;
    const active = summary.budgets[this.activeProvider()];
    if (active) return active.weeklyPercent;
    const all = Object.values(summary.budgets);
    return all.length ? Math.max(...all.map((b) => b.weeklyPercent)) : 0;
  });

  private ws: WebSocket | null = null;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private pollTimer: ReturnType<typeof setInterval> | null = null;
  private pollingActive = false;
  private lastWorkspacesJson = '';
  private readonly onVisibilityChange = (): void => {
    if (!this.pollingActive) return;
    if (document.hidden) {
      this.stopPollingTimer();
    } else {
      if (this.auth.authenticated()) {
        void this.refreshWorkspaces();
        void this.refreshTelemetry();
      }
      this.startPollingTimer();
    }
  };
  private visibilityListenerAttached = false;

  constructor() {
    this.destroyRef.onDestroy(() => {
      this.disconnect();
    });
  }

  async init(): Promise<void> {
    await this.refreshAll();
    void this.refreshUpdateStatus();
    this.connectStream();
    this.pollingActive = true;
    this.attachVisibilityListener();
    if (!document.hidden) {
      this.startPollingTimer();
    }
  }

  private attachVisibilityListener(): void {
    if (this.visibilityListenerAttached || typeof document === 'undefined') return;
    document.addEventListener('visibilitychange', this.onVisibilityChange);
    this.visibilityListenerAttached = true;
  }

  private detachVisibilityListener(): void {
    if (!this.visibilityListenerAttached || typeof document === 'undefined') return;
    document.removeEventListener('visibilitychange', this.onVisibilityChange);
    this.visibilityListenerAttached = false;
  }

  private startPollingTimer(): void {
    this.stopPollingTimer();
    this.pollTimer = setInterval(() => {
      if (typeof document !== 'undefined' && document.hidden) {
        return;
      }
      if (this.auth.authenticated()) {
        void this.refreshWorkspaces();
        void this.refreshTelemetry();
      }
    }, 6000);
  }

  private stopPollingTimer(): void {
    if (this.pollTimer) {
      clearInterval(this.pollTimer);
      this.pollTimer = null;
    }
  }

  async refreshUpdateStatus(): Promise<UpdateCheckResult | null> {
    try {
      const res = await this.api.checkUpdate();
      this.updateStatus.set(res);
      return res;
    } catch {
      return null;
    }
  }

  disconnect(): void {
    this.pollingActive = false;
    this.detachVisibilityListener();
    if (this.reconnectTimer) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    this.stopPollingTimer();
    if (this.ws) {
      this.ws.close();
      this.ws = null;
    }
    this.wsConnected.set(false);
  }

  async refreshAll(): Promise<void> {
    await Promise.all([
      this.refreshSystemInfo(),
      this.refreshProviders(),
      this.refreshWorkspaces(),
      this.refreshTelemetry(),
    ]);
  }

  async refreshSystemInfo(): Promise<void> {
    try {
      const info = await this.api.getSystemInfo();
      this.systemInfo.set(info);
      if (info.defaultProvider) {
        this.activeProvider.set(info.defaultProvider);
      }
    } catch {
      // handled by auth/UI
    }
  }

  async refreshProviders(): Promise<void> {
    try {
      const res = await this.api.getProviders();
      this.providers.set(res.providers ?? []);
      if (res.defaultProvider) {
        this.activeProvider.set(res.defaultProvider);
      }
    } catch {
      // ignore
    }
  }

  async refreshWorkspaces(): Promise<void> {
    try {
      const res = await this.api.listWorkspaces();
      const list = res.workspaces ?? [];
      const serialized = JSON.stringify(list);
      if (serialized !== this.lastWorkspacesJson) {
        this.lastWorkspacesJson = serialized;
        this.workspaces.set(list);
      }
      const current = this.selectedWorkspaceId();
      if (list.length > 0 && (!current || !list.some((w) => w.id === current))) {
        this.selectWorkspace(list[0].id);
      }
    } catch {
      // ignore
    }
  }

  async refreshTelemetry(): Promise<void> {
    try {
      const [summary, metrics] = await Promise.all([
        this.api.getTelemetrySummary(),
        this.api.getSystemMetrics(),
      ]);
      this.usageSummary.set(summary);
      this.systemMetrics.set(metrics);
    } catch {
      // ignore
    }
  }

  selectWorkspace(id: string): void {
    this.selectedWorkspaceId.set(id);
    void this.loadWorkspaceHistory(id);
    void this.loadPipelineRuns(id);
  }

  async loadPipelineRuns(workspaceId: string): Promise<void> {
    if (!workspaceId) return;
    try {
      const res = await this.api.listPipelineRuns(workspaceId);
      this.pipelineRunsByWorkspace.update((map) => ({
        ...map,
        [workspaceId]: res.runs ?? [],
      }));
    } catch {
      // ignore
    }
  }

  upsertPipelineRun(run: PipelineRun): void {
    this.pipelineRunsByWorkspace.update((map) => {
      const existing = map[run.workspaceId] ?? [];
      const idx = existing.findIndex((r) => r.id === run.id);
      const next = idx >= 0 ? existing.map((r, i) => (i === idx ? run : r)) : [run, ...existing];
      return { ...map, [run.workspaceId]: next };
    });
  }

  async loadWorkspaceHistory(workspaceId: string): Promise<void> {
    if (!workspaceId) return;
    try {
      const res = await this.api.getWorkspaceEvents(workspaceId, 250);
      this.eventsByWorkspace.update((map) => ({
        ...map,
        [workspaceId]: res.events ?? [],
      }));
    } catch {
      // ignore
    }
  }

  async switchProvider(providerId: string): Promise<void> {
    this.activeProvider.set(providerId);
    try {
      await this.api.setDefaultProvider(providerId);
    } catch {
      // keep local selection even if offline
    }
  }

  private connectStream(): void {
    if (this.ws) {
      this.ws.close();
      this.ws = null;
    }
    const tok = this.auth.token();
    if (!tok && !this.auth.isLocal()) return;

    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const qs = tok ? `?token=${encodeURIComponent(tok)}` : '';
    const url = `${proto}//${window.location.host}/api/events/ws${qs}`;
    const socket = new WebSocket(url);
    this.ws = socket;

    socket.onopen = () => {
      this.wsConnected.set(true);
    };

    socket.onmessage = (evt) => {
      try {
        const ev = JSON.parse(evt.data) as BusEvent;
        if (ev.workspaceId === 'global' && ev.type === 'metric' && ev.data?.['metrics']) {
          this.systemMetrics.set(ev.data['metrics'] as SystemMetrics);
          return;
        }
        if (ev.data?.['pipelineRun']) {
          this.upsertPipelineRun(ev.data['pipelineRun'] as PipelineRun);
          this.notifications.notifyPipelineEvent(ev);
        }
        this.eventsByWorkspace.update((map) => {
          const prev = map[ev.workspaceId] ?? [];
          if (prev.some((p) => p.id === ev.id)) return map;
          const next = [...prev, ev];
          if (next.length > 400) next.splice(0, next.length - 400);
          return { ...map, [ev.workspaceId]: next };
        });

        if (ev.type === 'task' || ev.type === 'handoff' || ev.type === 'error') {
          void this.refreshWorkspaces();
        }
        if (ev.type === 'metric') {
          void this.refreshTelemetry();
        }
      } catch {
        // ignore malformed frames
      }
    };

    socket.onclose = () => {
      this.wsConnected.set(false);
      if (this.auth.authenticated()) {
        this.reconnectTimer = setTimeout(() => this.connectStream(), 2500);
      }
    };

    socket.onerror = () => {
      socket.close();
    };
  }
}
