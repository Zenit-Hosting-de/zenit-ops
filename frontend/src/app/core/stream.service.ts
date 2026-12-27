import { DestroyRef, Injectable, computed, inject, signal } from '@angular/core';
import { NavigationEnd, Router } from '@angular/router';
import { filter } from 'rxjs';
import { ApiService } from './api.service';
import { AuthService } from './auth.service';
import { NotificationsService } from './notifications.service';
import {
  BusEvent,
  EventType,
  PipelineRun,
  ProviderStatus,
  SystemInfo,
  SystemMetrics,
  UpdateCheckResult,
  UsageSummary,
  Workspace,
} from './models';

const WS_STORAGE_KEY = 'zenit.selectedWorkspaceId';
const RECONNECT_BACKOFF_MS = [2000, 4000, 8000, 16000, 30000] as const;
const WS_FAILURES_BEFORE_SSE = 3;
const EVENT_REFRESH_DEBOUNCE_MS = 500;
const POLL_INTERVAL_LIVE_MS = 60_000;
const POLL_INTERVAL_DISCONNECTED_MS = 6_000;
const SSE_EVENT_TYPES: readonly (EventType | 'message')[] = [
  'chat',
  'task',
  'handoff',
  'tool_call',
  'stdout',
  'stderr',
  'error',
  'metric',
  'message',
];

function stringArraysEqual(a?: readonly string[], b?: readonly string[]): boolean {
  if (a === b) return true;
  if (!a || !b || a.length !== b.length) return false;
  for (let i = 0; i < a.length; i += 1) {
    if (a[i] !== b[i]) return false;
  }
  return true;
}

function deepStructurallyEqual(a: unknown, b: unknown): boolean {
  if (a === b) return true;
  if (typeof a !== 'object' || typeof b !== 'object' || a === null || b === null) {
    return false;
  }
  if (Array.isArray(a) || Array.isArray(b)) {
    if (!Array.isArray(a) || !Array.isArray(b) || a.length !== b.length) {
      return false;
    }
    for (let i = 0; i < a.length; i += 1) {
      if (!deepStructurallyEqual(a[i], b[i])) return false;
    }
    return true;
  }
  const objA = a as Record<string, unknown>;
  const objB = b as Record<string, unknown>;
  let definedCountA = 0;
  for (const key in objA) {
    if (!Object.prototype.hasOwnProperty.call(objA, key)) continue;
    const valA = objA[key];
    if (valA === undefined) continue;
    definedCountA += 1;
    if (!deepStructurallyEqual(valA, objB[key])) return false;
  }
  let definedCountB = 0;
  for (const key in objB) {
    if (!Object.prototype.hasOwnProperty.call(objB, key)) continue;
    if (objB[key] !== undefined) {
      definedCountB += 1;
    }
  }
  return definedCountA === definedCountB;
}

export function workspacesStructurallyEqual(a: Workspace | null, b: Workspace | null): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  if (
    a.id !== b.id ||
    a.name !== b.name ||
    a.path !== b.path ||
    a.group !== b.group ||
    a.description !== b.description ||
    a.pinned !== b.pinned ||
    a.archived !== b.archived ||
    a.defaultProvider !== b.defaultProvider ||
    a.createdAt !== b.createdAt ||
    a.updatedAt !== b.updatedAt ||
    a.hasHarness !== b.hasHarness ||
    a.hasAgentDir !== b.hasAgentDir ||
    a.needsAgentMigration !== b.needsAgentMigration ||
    a.hasClaudeDir !== b.hasClaudeDir ||
    !stringArraysEqual(a.tags, b.tags) ||
    !stringArraysEqual(a.sshGroups, b.sshGroups)
  ) {
    return false;
  }
  const rtA = a.runtime;
  const rtB = b.runtime;
  if (rtA !== rtB) {
    if (!rtA || !rtB) return false;
    if (
      rtA.workspaceId !== rtB.workspaceId ||
      rtA.status !== rtB.status ||
      rtA.blockReason !== rtB.blockReason ||
      rtA.queue?.length !== rtB.queue?.length ||
      rtA.activeJob?.id !== rtB.activeJob?.id ||
      rtA.activeJob?.status !== rtB.activeJob?.status ||
      rtA.activeJobs?.length !== rtB.activeJobs?.length
    ) {
      return false;
    }
  }
  // Recursive fallback catches nested layers, job details, and wire-only fields (e.g. policy, prReview).
  return deepStructurallyEqual(a, b);
}

function workspaceListsStructurallyEqual(a: readonly Workspace[], b: readonly Workspace[]): boolean {
  if (a === b) return true;
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i += 1) {
    if (!workspacesStructurallyEqual(a[i], b[i])) return false;
  }
  return true;
}

@Injectable({ providedIn: 'root' })
export class WorkstationStateService {
  private readonly api = inject(ApiService);
  private readonly auth = inject(AuthService);
  private readonly notifications = inject(NotificationsService);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);

  readonly workspaces = signal<Workspace[]>([]);
  readonly selectedWorkspaceId = signal<string>(this.readInitialWorkspaceId());
  readonly providers = signal<ProviderStatus[]>([]);
  readonly activeProvider = signal<string>('claude-code');
  readonly systemInfo = signal<SystemInfo | null>(null);
  readonly updateStatus = signal<UpdateCheckResult | null>(null);
  readonly usageSummary = signal<UsageSummary | null>(null);
  readonly systemMetrics = signal<SystemMetrics | null>(null);
  readonly eventsByWorkspace = signal<Record<string, BusEvent[]>>({});
  readonly pipelineRunsByWorkspace = signal<Record<string, PipelineRun[]>>({});
  readonly wsConnected = signal<boolean>(false);
  readonly streamMode = signal<'disconnected' | 'ws' | 'sse'>('disconnected');
  readonly lastEventTick = signal<number>(0);
  readonly lastEvent = signal<BusEvent | null>(null);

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
  private eventSource: EventSource | null = null;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private pollTimer: ReturnType<typeof setInterval> | null = null;
  private workspacesDebounceTimer: ReturnType<typeof setTimeout> | null = null;
  private telemetryDebounceTimer: ReturnType<typeof setTimeout> | null = null;
  private pollingActive = false;
  private disconnected = false;
  private connectionSeq = 0;
  private activePollIntervalMs = 0;
  private reconnectAttempt = 0;
  private consecutiveWsFailures = 0;
  private consecutiveSseFailures = 0;
  private hasConnectedOnce = false;
  private loadedInitialWorkspaceId = '';
  private lastWorkspaces: Workspace[] = [];
  private lastReceivedEventId = '';
  private visibilityListenerAttached = false;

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

  constructor() {
    const unsubUnauthorized = this.auth.onUnauthorized(() => {
      this.disconnect();
    });

    const routerSub = this.router.events
      .pipe(filter((ev): ev is NavigationEnd => ev instanceof NavigationEnd))
      .subscribe(() => {
        const urlWs = this.readWorkspaceQueryParam();
        if (!urlWs || urlWs === this.selectedWorkspaceId()) return;
        const list = this.workspaces();
        if (list.length === 0 || list.some((w) => w.id === urlWs)) {
          this.selectWorkspace(urlWs, false);
        }
      });

    this.destroyRef.onDestroy(() => {
      unsubUnauthorized();
      routerSub.unsubscribe();
      this.disconnect();
    });
  }

  async init(): Promise<void> {
    this.disconnected = false;
    this.reconnectAttempt = 0;
    this.consecutiveWsFailures = 0;
    this.consecutiveSseFailures = 0;
    this.hasConnectedOnce = false;

    const initialId = this.readInitialWorkspaceId();
    if (initialId) {
      this.selectedWorkspaceId.set(initialId);
    }

    await this.refreshAll();
    void this.refreshUpdateStatus();
    if (this.auth.authenticated() && !this.disconnected) {
      void this.connectStream();
      this.pollingActive = true;
      this.attachVisibilityListener();
      if (typeof document === 'undefined' || !document.hidden) {
        this.startPollingTimer();
      }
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

  private currentPollIntervalMs(): number {
    return this.wsConnected() ? POLL_INTERVAL_LIVE_MS : POLL_INTERVAL_DISCONNECTED_MS;
  }

  private startPollingTimer(): void {
    this.stopPollingTimer();
    const intervalMs = this.currentPollIntervalMs();
    this.activePollIntervalMs = intervalMs;
    this.pollTimer = setInterval(() => {
      if (typeof document !== 'undefined' && document.hidden) {
        return;
      }
      if (this.auth.authenticated()) {
        void this.refreshWorkspaces();
        void this.refreshTelemetry();
      }
    }, intervalMs);
  }

  private syncPollingInterval(): void {
    if (!this.pollingActive) return;
    if (typeof document !== 'undefined' && document.hidden) return;
    if (this.activePollIntervalMs !== this.currentPollIntervalMs()) {
      this.startPollingTimer();
    }
  }

  private stopPollingTimer(): void {
    if (this.pollTimer) {
      clearInterval(this.pollTimer);
      this.pollTimer = null;
    }
    this.activePollIntervalMs = 0;
  }

  private clearReconnectTimer(): void {
    if (this.reconnectTimer) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
  }

  private clearDebounceTimers(): void {
    if (this.workspacesDebounceTimer) {
      clearTimeout(this.workspacesDebounceTimer);
      this.workspacesDebounceTimer = null;
    }
    if (this.telemetryDebounceTimer) {
      clearTimeout(this.telemetryDebounceTimer);
      this.telemetryDebounceTimer = null;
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
    this.connectionSeq += 1;
    this.disconnected = true;
    this.pollingActive = false;
    this.detachVisibilityListener();
    this.clearReconnectTimer();
    this.clearDebounceTimers();
    this.stopPollingTimer();
    this.closeSocket();
    this.closeEventSource();
    this.lastReceivedEventId = '';
    this.wsConnected.set(false);
    this.streamMode.set('disconnected');
  }

  private closeSocket(): void {
    const socket = this.ws;
    this.ws = null;
    if (socket) {
      try {
        socket.close();
      } catch {
        // ignore close errors on already-closed sockets
      }
    }
  }

  private closeEventSource(): void {
    const es = this.eventSource;
    this.eventSource = null;
    if (es) {
      try {
        es.close();
      } catch {
        // ignore close errors
      }
    }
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
      if (!workspaceListsStructurallyEqual(this.lastWorkspaces, list)) {
        this.lastWorkspaces = list;
        this.workspaces.set(list);
        this.pruneDeletedWorkspaces(new Set(list.map((w) => w.id)));
      }

      if (list.length === 0) {
        this.selectedWorkspaceId.set('');
        this.loadedInitialWorkspaceId = '';
        return;
      }

      const current = this.selectedWorkspaceId();
      if (current && list.some((w) => w.id === current)) {
        if (this.loadedInitialWorkspaceId !== current) {
          this.loadedInitialWorkspaceId = current;
          this.persistWorkspaceId(current);
          this.syncWorkspaceQueryParam(current);
          void this.loadWorkspaceHistory(current);
          void this.loadPipelineRuns(current);
        }
        return;
      }

      const preferred = this.readInitialWorkspaceId();
      const targetId =
        preferred && list.some((w) => w.id === preferred) ? preferred : list[0].id;
      this.selectWorkspace(targetId);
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

  selectWorkspace(id: string, syncUrl = true): void {
    const cleanId = id.trim();
    this.selectedWorkspaceId.set(cleanId);
    this.loadedInitialWorkspaceId = cleanId;
    this.persistWorkspaceId(cleanId);
    if (syncUrl) {
      this.syncWorkspaceQueryParam(cleanId);
    }
    if (cleanId) {
      void this.loadWorkspaceHistory(cleanId);
      void this.loadPipelineRuns(cleanId);
    }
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

  private scheduleWorkspacesRefresh(): void {
    if (this.workspacesDebounceTimer) {
      clearTimeout(this.workspacesDebounceTimer);
    }
    this.workspacesDebounceTimer = setTimeout(() => {
      this.workspacesDebounceTimer = null;
      if (this.auth.authenticated() && !this.disconnected) {
        void this.refreshWorkspaces();
      }
    }, EVENT_REFRESH_DEBOUNCE_MS);
  }

  private scheduleTelemetryRefresh(): void {
    if (this.telemetryDebounceTimer) {
      clearTimeout(this.telemetryDebounceTimer);
    }
    this.telemetryDebounceTimer = setTimeout(() => {
      this.telemetryDebounceTimer = null;
      if (this.auth.authenticated() && !this.disconnected) {
        void this.refreshTelemetry();
      }
    }, EVENT_REFRESH_DEBOUNCE_MS);
  }

  private triggerCatchUpRefresh(): void {
    if (!this.auth.authenticated() || this.disconnected) return;
    void this.refreshWorkspaces();
    void this.refreshTelemetry();
    const wsId = this.selectedWorkspaceIdResolved();
    if (wsId) {
      void this.loadWorkspaceHistory(wsId);
      void this.loadPipelineRuns(wsId);
    }
  }

  private pruneDeletedWorkspaces(validIds: Set<string>): void {
    const eventsMap = this.eventsByWorkspace();
    let eventsChanged = false;
    const nextEvents: Record<string, BusEvent[]> = {};
    for (const [wsId, list] of Object.entries(eventsMap)) {
      if (validIds.has(wsId)) {
        nextEvents[wsId] = list;
      } else {
        eventsChanged = true;
      }
    }
    if (eventsChanged) {
      this.eventsByWorkspace.set(nextEvents);
    }

    const runsMap = this.pipelineRunsByWorkspace();
    let runsChanged = false;
    const nextRuns: Record<string, PipelineRun[]> = {};
    for (const [wsId, list] of Object.entries(runsMap)) {
      if (validIds.has(wsId)) {
        nextRuns[wsId] = list;
      } else {
        runsChanged = true;
      }
    }
    if (runsChanged) {
      this.pipelineRunsByWorkspace.set(nextRuns);
    }
  }

  private scheduleReconnect(): void {
    this.clearReconnectTimer();
    if (!this.auth.authenticated() || this.disconnected) {
      return;
    }
    const idx = Math.min(this.reconnectAttempt, RECONNECT_BACKOFF_MS.length - 1);
    const delay = RECONNECT_BACKOFF_MS[idx];
    this.reconnectAttempt += 1;
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      if (!this.auth.authenticated() || this.disconnected) {
        return;
      }
      void this.connectStream();
    }, delay);
  }

  private async connectStream(): Promise<void> {
    const seq = ++this.connectionSeq;
    this.clearReconnectTimer();
    this.closeSocket();
    this.closeEventSource();

    if (!this.auth.authenticated() || this.disconnected) {
      return;
    }

    if (!this.auth.token() && !this.auth.isLocal()) {
      return;
    }

    if (
      this.consecutiveWsFailures >= WS_FAILURES_BEFORE_SSE &&
      typeof EventSource !== 'undefined'
    ) {
      await this.connectSSE();
      return;
    }

    let ticket = '';
    if (!this.auth.isLocal()) {
      ticket = await this.auth.requestStreamTicket();
      if (this.disconnected || !this.auth.authenticated() || seq !== this.connectionSeq) {
        return;
      }
      if (!ticket) {
        this.wsConnected.set(false);
        this.streamMode.set('disconnected');
        this.syncPollingInterval();
        this.scheduleReconnect();
        return;
      }
    }

    const params = new URLSearchParams();
    if (ticket) {
      params.set('ticket', ticket);
    }
    if (this.lastReceivedEventId) {
      params.set('lastEventId', this.lastReceivedEventId);
    }
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const qs = params.toString();
    const url = `${proto}//${window.location.host}/api/events/ws${qs ? `?${qs}` : ''}`;

    let socket: WebSocket;
    try {
      socket = new WebSocket(url);
    } catch {
      this.consecutiveWsFailures += 1;
      this.wsConnected.set(false);
      this.streamMode.set('disconnected');
      this.syncPollingInterval();
      this.scheduleReconnect();
      return;
    }

    this.ws = socket;
    let opened = false;

    socket.onopen = () => {
      if (this.ws !== socket) {
        try {
          socket.close();
        } catch {
          // ignore
        }
        return;
      }
      opened = true;
      const isReconnect = this.hasConnectedOnce;
      this.hasConnectedOnce = true;
      this.reconnectAttempt = 0;
      this.consecutiveWsFailures = 0;
      this.consecutiveSseFailures = 0;
      this.wsConnected.set(true);
      this.streamMode.set('ws');
      this.syncPollingInterval();
      if (isReconnect) {
        this.triggerCatchUpRefresh();
      }
    };

    socket.onmessage = (evt) => {
      if (this.ws !== socket) return;
      this.handleIncomingFrame(evt.data);
    };

    socket.onclose = () => {
      if (this.ws !== socket) return;
      this.ws = null;
      this.wsConnected.set(false);
      this.streamMode.set('disconnected');
      this.syncPollingInterval();
      if (!opened) {
        this.consecutiveWsFailures += 1;
      }
      if (this.auth.authenticated() && !this.disconnected) {
        this.scheduleReconnect();
      }
    };

    socket.onerror = () => {
      if (this.ws !== socket) return;
      try {
        socket.close();
      } catch {
        // ignore
      }
    };
  }

  private async connectSSE(): Promise<void> {
    const seq = ++this.connectionSeq;
    if (!this.auth.authenticated() || this.disconnected) {
      return;
    }

    let ticket = '';
    if (!this.auth.isLocal()) {
      ticket = await this.auth.requestStreamTicket();
      if (this.disconnected || !this.auth.authenticated() || seq !== this.connectionSeq) {
        return;
      }
      if (!ticket) {
        this.wsConnected.set(false);
        this.streamMode.set('disconnected');
        this.syncPollingInterval();
        this.scheduleReconnect();
        return;
      }
    }

    const params = new URLSearchParams();
    if (ticket) {
      params.set('ticket', ticket);
    }
    if (this.lastReceivedEventId) {
      params.set('lastEventId', this.lastReceivedEventId);
    }
    const qs = params.toString();
    const url = qs ? `/api/events/stream?${qs}` : '/api/events/stream';

    let es: EventSource;
    try {
      es = new EventSource(url);
    } catch {
      this.wsConnected.set(false);
      this.streamMode.set('disconnected');
      this.syncPollingInterval();
      this.consecutiveSseFailures += 1;
      if (this.consecutiveSseFailures >= 2) {
        this.consecutiveWsFailures = 0;
        this.consecutiveSseFailures = 0;
      }
      this.scheduleReconnect();
      return;
    }

    this.eventSource = es;

    es.onopen = () => {
      if (this.eventSource !== es) {
        es.close();
        return;
      }
      const isReconnect = this.hasConnectedOnce;
      this.hasConnectedOnce = true;
      this.reconnectAttempt = 0;
      this.consecutiveSseFailures = 0;
      this.wsConnected.set(true);
      this.streamMode.set('sse');
      this.syncPollingInterval();
      if (isReconnect) {
        this.triggerCatchUpRefresh();
      }
    };

    const onEvent = (evt: Event): void => {
      if (this.eventSource !== es) return;
      const msg = evt as MessageEvent<string>;
      if (typeof msg.lastEventId === 'string' && msg.lastEventId.trim()) {
        this.lastReceivedEventId = msg.lastEventId.trim();
      }
      this.handleIncomingFrame(msg.data);
    };

    for (const typeName of SSE_EVENT_TYPES) {
      es.addEventListener(typeName, onEvent);
    }

    es.onerror = () => {
      if (this.eventSource !== es) return;
      this.closeEventSource();
      this.wsConnected.set(false);
      this.streamMode.set('disconnected');
      this.syncPollingInterval();
      this.consecutiveSseFailures += 1;
      // Periodically allow upgrading back to WebSocket after SSE drops.
      if (this.consecutiveSseFailures >= 2) {
        this.consecutiveWsFailures = 0;
        this.consecutiveSseFailures = 0;
      }
      if (this.auth.authenticated() && !this.disconnected) {
        this.scheduleReconnect();
      }
    };
  }

  private handleIncomingFrame(raw: unknown): void {
    if (typeof raw !== 'string' || !raw.trim()) return;
    try {
      const ev = JSON.parse(raw) as BusEvent;
      if (!ev || typeof ev !== 'object') return;

      if (typeof ev.id === 'string' && ev.id.trim()) {
        this.lastReceivedEventId = ev.id.trim();
      }

      this.lastEvent.set(ev);
      this.lastEventTick.update((n) => n + 1);

      if (ev.workspaceId === 'global' && ev.type === 'metric' && ev.data?.['metrics']) {
        this.systemMetrics.set(ev.data['metrics'] as SystemMetrics);
        return;
      }

      if (ev.data?.['pipelineRun']) {
        this.upsertPipelineRun(ev.data['pipelineRun'] as PipelineRun);
      }

      const wsName = this.workspaces().find((w) => w.id === ev.workspaceId)?.name;
      this.notifications.handleBusEvent(ev, wsName);

      if (ev.workspaceId) {
        this.eventsByWorkspace.update((map) => {
          const prev = map[ev.workspaceId] ?? [];
          if (prev.some((p) => p.id === ev.id)) return map;
          const next = [...prev, ev];
          if (next.length > 400) next.splice(0, next.length - 400);
          return { ...map, [ev.workspaceId]: next };
        });
      }

      if (ev.type === 'task' || ev.type === 'handoff' || ev.type === 'error') {
        this.scheduleWorkspacesRefresh();
      }
      if (ev.type === 'metric') {
        this.scheduleTelemetryRefresh();
      }
    } catch {
      // ignore malformed frames
    }
  }

  private readWorkspaceQueryParam(): string {
    if (typeof window === 'undefined') return '';
    try {
      return new URLSearchParams(window.location.search).get('ws')?.trim() ?? '';
    } catch {
      return '';
    }
  }

  private readStoredWorkspaceId(): string {
    try {
      return localStorage.getItem(WS_STORAGE_KEY)?.trim() ?? '';
    } catch {
      return '';
    }
  }

  private readInitialWorkspaceId(): string {
    return this.readWorkspaceQueryParam() || this.readStoredWorkspaceId();
  }

  private persistWorkspaceId(id: string): void {
    try {
      if (id) {
        localStorage.setItem(WS_STORAGE_KEY, id);
      } else {
        localStorage.removeItem(WS_STORAGE_KEY);
      }
    } catch {
      // ignore storage restrictions
    }
  }

  private syncWorkspaceQueryParam(id: string): void {
    if (typeof window === 'undefined' || !this.router.navigated) return;
    const currentParam = this.readWorkspaceQueryParam();
    if (currentParam === id) return;
    try {
      const tree = this.router.parseUrl(this.router.url);
      const nextParams: Record<string, unknown> = { ...tree.queryParams };
      if (id) {
        nextParams['ws'] = id;
      } else {
        delete nextParams['ws'];
      }
      tree.queryParams = nextParams;
      void this.router.navigateByUrl(tree, { replaceUrl: true });
    } catch {
      // ignore navigation errors during route transitions
    }
  }
}
