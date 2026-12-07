import { Injectable, computed, inject, signal } from '@angular/core';
import { Router } from '@angular/router';
import { ZToast } from 'zenit-ui';
import { BusEvent, PipelineRun } from './models';

const STORAGE_KEY = 'zenit_ops_notify';
const INBOX_STORAGE_KEY = 'zenit_ops_inbox_v1';
const MAX_DEDUP_TAGS = 500;
const MAX_INBOX_ITEMS = 60;
const SERVICE_LOG_THROTTLE_MS = 60_000;
const TOAST_DEDUP_MS = 10_000;

export type AppNotificationSeverity = 'info' | 'success' | 'warning' | 'danger';
export type AppNotificationCategory =
  | 'pipeline'
  | 'agent'
  | 'subagent'
  | 'service'
  | 'budget'
  | 'automation'
  | 'system';

export interface AppNotification {
  id: string;
  title: string;
  body: string;
  severity: AppNotificationSeverity;
  category: AppNotificationCategory;
  timestamp: string;
  read: boolean;
  workspaceId?: string;
  workspaceName?: string;
  route?: string;
  tag?: string;
}

export interface PushNotificationInput {
  id?: string;
  title: string;
  body: string;
  severity: AppNotificationSeverity;
  category: AppNotificationCategory;
  timestamp?: string;
  workspaceId?: string;
  workspaceName?: string;
  route?: string;
  tag?: string;
  browserNotify?: boolean;
}

@Injectable({ providedIn: 'root' })
export class NotificationsService {
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  readonly supported = typeof Notification !== 'undefined';
  readonly isSecureBrowserContext =
    typeof window === 'undefined' ? true : Boolean(window.isSecureContext);
  readonly permission = signal<NotificationPermission>(this.readPermission());
  readonly enabled = signal<boolean>(this.readInitialEnabled());

  readonly items = signal<AppNotification[]>(this.readInitialInbox());
  readonly unreadCount = computed<number>(() => this.items().filter((item) => !item.read).length);
  readonly drawerOpen = signal<boolean>(false);

  private readonly sentTags = new Set<string>();
  private readonly serviceLogLastNotified = new Map<string, number>();
  private readonly recentToastAt = new Map<string, number>();
  private idSeq = 0;

  constructor() {
    for (const item of this.items()) {
      if (item.tag) {
        this.rememberTag(item.tag);
      }
    }
  }

  openDrawer(): void {
    this.drawerOpen.set(true);
  }

  closeDrawer(): void {
    this.drawerOpen.set(false);
  }

  toggleDrawer(): void {
    this.drawerOpen.update((open) => !open);
  }

  markRead(id: string): void {
    let changed = false;
    this.items.update((list) =>
      list.map((item) => {
        if (item.id === id && !item.read) {
          changed = true;
          return { ...item, read: true };
        }
        return item;
      }),
    );
    if (changed) {
      this.persistInbox();
    }
  }

  markAllRead(): void {
    let changed = false;
    this.items.update((list) =>
      list.map((item) => {
        if (!item.read) {
          changed = true;
          return { ...item, read: true };
        }
        return item;
      }),
    );
    if (changed) {
      this.persistInbox();
    }
  }

  dismiss(id: string): void {
    const before = this.items().length;
    this.items.update((list) => list.filter((item) => item.id !== id));
    if (this.items().length !== before) {
      this.persistInbox();
    }
  }

  clearAll(): void {
    if (this.items().length === 0) return;
    this.items.set([]);
    this.persistInbox();
  }

  async toggle(): Promise<boolean> {
    if (this.enabled()) {
      this.enabled.set(false);
      this.persistEnabled(false);
      return false;
    }

    if (!this.supported) {
      this.permission.set('denied');
      this.enabled.set(false);
      this.persistEnabled(false);
      return false;
    }

    let currentPermission = Notification.permission;
    this.permission.set(currentPermission);

    if (currentPermission === 'default') {
      try {
        currentPermission = await Notification.requestPermission();
      } catch {
        currentPermission = 'denied';
      }
      this.permission.set(currentPermission);
    }

    const granted = currentPermission === 'granted';
    this.enabled.set(granted);
    this.persistEnabled(granted);
    return granted;
  }

  /**
   * Records a notification in the in-app inbox (working on localhost & LAN HTTP alike)
   * and optionally sends a Browser Web Notification when enabled.
   */
  push(input: PushNotificationInput): AppNotification | null {
    const cleanTag = input.tag?.trim() || '';
    if (cleanTag && this.sentTags.has(cleanTag)) {
      return null;
    }
    if (cleanTag) {
      this.rememberTag(cleanTag);
    }

    const item: AppNotification = {
      id: input.id || `ntf-${Date.now()}-${++this.idSeq}`,
      title: input.title.trim() || 'Zenit Ops',
      body: this.truncate(input.body || '', 260),
      severity: input.severity,
      category: input.category,
      timestamp: input.timestamp || new Date().toISOString(),
      read: false,
      workspaceId: input.workspaceId && input.workspaceId !== 'global' ? input.workspaceId : undefined,
      workspaceName: input.workspaceName?.trim() || undefined,
      route: input.route || '/cockpit',
      tag: cleanTag || undefined,
    };

    this.items.update((prev) => [item, ...prev].slice(0, MAX_INBOX_ITEMS));
    this.persistInbox();

    if (input.browserNotify !== false) {
      this.sendBrowserNotification(item.title, item.body, cleanTag || undefined);
    }
    return item;
  }

  notify(title: string, body: string, tag?: string): boolean {
    const cleanTag = tag?.trim() || '';
    if (cleanTag && this.sentTags.has(cleanTag)) {
      return false;
    }
    const pushed = this.push({
      title,
      body,
      severity: 'info',
      category: 'system',
      tag: cleanTag || undefined,
      browserNotify: true,
    });
    return pushed !== null;
  }

  notifyPipelineEvent(ev: BusEvent, workspaceName?: string): boolean {
    if (!ev) {
      return false;
    }

    const dataState = typeof ev.data?.['state'] === 'string' ? ev.data['state'] : '';
    const dataKind = typeof ev.data?.['kind'] === 'string' ? ev.data['kind'] : '';
    const layerId = typeof ev.data?.['layerId'] === 'string' ? ev.data['layerId'] : '';
    const run = (ev.data?.['pipelineRun'] as PipelineRun | undefined) ?? undefined;

    const runId = run?.id || ev.runId || ev.workspaceId || 'pipeline';
    const ticketLabel = this.truncate(run?.ticket || '', 48);

    if (
      dataState === 'AWAITING_APPROVAL' ||
      dataKind === 'pipeline_approval' ||
      run?.status === 'AWAITING_APPROVAL'
    ) {
      const req = run?.pendingApproval;
      const title = ticketLabel
        ? `Pipeline-Freigabe erforderlich (${ticketLabel})`
        : 'Pipeline-Freigabe erforderlich';
      const body = req
        ? `${req.fromLayer} → ${req.targetLayer}: ${req.request}`
        : ev.message || 'Eine Pipeline-Ebene wartet auf deine Freigabe.';
      const tag = `pipeline:${runId}:AWAITING_APPROVAL:${req?.id || layerId || ev.id}`;
      const pushed = this.push({
        title,
        body,
        severity: 'warning',
        category: 'pipeline',
        timestamp: ev.timestamp,
        workspaceId: ev.workspaceId,
        workspaceName,
        route: '/pipelines',
        tag,
      });
      if (pushed) {
        this.showActionToast(
          `pipeline_approval:${runId}:${req?.id || layerId || 'pending'}`,
          'warning',
          title,
          body,
          '/pipelines',
          ev.workspaceId,
        );
      }
      return pushed !== null;
    }

    if (
      dataState === 'BLOCKED' ||
      dataKind === 'pipeline_blocked' ||
      run?.status === 'BLOCKED'
    ) {
      const blockedLayer = layerId || run?.blockedLayer || 'Ebene';
      const title = `Pipeline blockiert (${blockedLayer})`;
      const body =
        run?.blockedReason || ev.message || 'Ein Agent ist blockiert und wartet auf deine Antwort.';
      const tag = `pipeline:${runId}:BLOCKED:${blockedLayer}:${run?.updatedAt || ev.id}`;
      const pushed = this.push({
        title,
        body,
        severity: 'warning',
        category: 'pipeline',
        timestamp: ev.timestamp,
        workspaceId: ev.workspaceId,
        workspaceName,
        route: '/pipelines',
        tag,
      });
      if (pushed) {
        this.showActionToast(
          `pipeline_blocked:${runId}:${blockedLayer}`,
          'warning',
          title,
          body,
          '/pipelines',
          ev.workspaceId,
        );
      }
      return pushed !== null;
    }

    if (dataState === 'FAILED_HOOK') {
      const targetLayer = layerId || 'Ebene';
      const retryCount = layerId ? (run?.layers?.[layerId]?.retryCount ?? 0) : 0;
      const title = `Post-Hook fehlgeschlagen (${targetLayer})`;
      const body = ev.message || `Der Prüf-Hook in ${targetLayer} ist fehlgeschlagen.`;
      const tag = `pipeline:${runId}:FAILED_HOOK:${targetLayer}:${retryCount}`;
      const pushed = this.push({
        title,
        body,
        severity: 'danger',
        category: 'pipeline',
        timestamp: ev.timestamp,
        workspaceId: ev.workspaceId,
        workspaceName,
        route: '/pipelines',
        tag,
      });
      if (pushed) {
        this.showActionToast(
          `pipeline_failed:${runId}:hook:${targetLayer}`,
          'danger',
          title,
          body,
          '/pipelines',
          ev.workspaceId,
        );
      }
      return pushed !== null;
    }

    if (
      dataState === 'FAILED' ||
      dataKind === 'pipeline_failed' ||
      run?.status === 'FAILED'
    ) {
      const targetLayer = layerId ? ` (${layerId})` : '';
      const title = ticketLabel
        ? `Pipeline fehlgeschlagen (${ticketLabel})`
        : `Pipeline fehlgeschlagen${targetLayer}`;
      const body = ev.message || 'Ein Pipeline-Lauf wurde mit Fehlern beendet.';
      const tag = `pipeline:${runId}:FAILED:${layerId || 'run'}`;
      const pushed = this.push({
        title,
        body,
        severity: 'danger',
        category: 'pipeline',
        timestamp: ev.timestamp,
        workspaceId: ev.workspaceId,
        workspaceName,
        route: '/pipelines',
        tag,
      });
      if (pushed) {
        this.showActionToast(
          `pipeline_failed:${runId}:${layerId || 'run'}`,
          'danger',
          title,
          body,
          '/pipelines',
          ev.workspaceId,
        );
      }
      return pushed !== null;
    }

    if (
      run?.status === 'DONE' ||
      dataKind === 'pipeline_done' ||
      (!run && dataState === 'DONE')
    ) {
      const title = ticketLabel
        ? `Pipeline abgeschlossen (${ticketLabel})`
        : 'Pipeline abgeschlossen';
      const body = ev.message || 'Alle Pipeline-Ebenen wurden erfolgreich abgeschlossen.';
      const tag = `pipeline:${runId}:DONE`;
      const pushed = this.push({
        title,
        body,
        severity: 'success',
        category: 'pipeline',
        timestamp: ev.timestamp,
        workspaceId: ev.workspaceId,
        workspaceName,
        route: '/pipelines',
        tag,
      });
      if (pushed) {
        this.showActionToast(
          `pipeline_done:${runId}`,
          'success',
          title,
          body,
          '/pipelines',
          ev.workspaceId,
        );
      }
      return pushed !== null;
    }

    return false;
  }

  /**
   * Inspects any live EventBus event and records actionable in-app + optional browser notifications
   * for pipelines, agent jobs, subagents, DevStack crashes, budget alerts, and automation failures.
   */
  handleBusEvent(ev: BusEvent, workspaceName?: string): boolean {
    if (!ev) return false;

    // 1. Pipeline lifecycle events
    if (
      ev.data?.['pipelineRun'] ||
      typeof ev.data?.['state'] === 'string' ||
      (typeof ev.data?.['kind'] === 'string' && ev.data['kind'].startsWith('pipeline_'))
    ) {
      if (this.notifyPipelineEvent(ev, workspaceName)) {
        return true;
      }
    }

    // 2. Budget warnings & auto-pause blocks
    if (ev.agentName === 'budget-guardian' || ev.data?.['budget']) {
      const isError = ev.type === 'error';
      const providerLabel = ev.provider || 'Provider';
      const title = isError
        ? `Budget-Limit erreicht (${providerLabel})`
        : `Budget-Warnung (${providerLabel})`;
      const tag = `budget:${ev.workspaceId}:${providerLabel}:${isError ? 'paused' : 'warn'}:${ev.id}`;
      const body = ev.message || 'Das konfigurierte Token-/Kostenbudget wurde überschritten.';
      const pushed = this.push({
        title,
        body,
        severity: isError ? 'danger' : 'warning',
        category: 'budget',
        timestamp: ev.timestamp,
        workspaceId: ev.workspaceId,
        workspaceName,
        route: '/telemetry',
        tag,
      });
      if (pushed && isError) {
        this.showActionToast(
          `budget_refused:${ev.workspaceId}:${providerLabel}`,
          'danger',
          title,
          body,
          '/telemetry',
          ev.workspaceId,
          'Budget-Einstellungen',
        );
      }
      return pushed !== null;
    }

    // 3. DevStack service crashes & critical service errors
    if (ev.provider === 'devstack' && ev.type === 'error') {
      const serviceId =
        typeof ev.data?.['serviceId'] === 'string' ? ev.data['serviceId'] : ev.agentName || 'service';
      const status = typeof ev.data?.['status'] === 'string' ? ev.data['status'] : '';
      const hasExitCode = ev.data?.['exitCode'] !== undefined;
      const isCrash =
        status === 'crashed' ||
        hasExitCode ||
        ev.message.toLowerCase().includes('crashed') ||
        ev.message.toLowerCase().includes('abgestürzt');

      if (!isCrash) {
        // Throttle non-crash error log lines per service so noisy stderr doesn't spam the inbox.
        const throttleKey = `${ev.workspaceId}:${serviceId}`;
        const now = Date.now();
        const lastAt = this.serviceLogLastNotified.get(throttleKey) ?? 0;
        if (now - lastAt < SERVICE_LOG_THROTTLE_MS) {
          return false;
        }
        this.serviceLogLastNotified.set(throttleKey, now);
      }

      const svcName = ev.agentName || serviceId;
      const title = isCrash ? `Service abgestürzt: ${svcName}` : `Service-Fehler: ${svcName}`;
      const body = ev.message || `Der Service „${svcName}“ hat einen Fehler gemeldet.`;
      const tag = `devstack:${ev.workspaceId}:${serviceId}:${isCrash ? 'crash' : 'err'}:${ev.id}`;
      const pushed = this.push({
        title,
        body,
        severity: 'danger',
        category: 'service',
        timestamp: ev.timestamp,
        workspaceId: ev.workspaceId,
        workspaceName,
        route: '/services',
        tag,
      });
      if (pushed && isCrash) {
        this.showActionToast(
          `service_crash:${ev.workspaceId}:${serviceId}`,
          'danger',
          title,
          body,
          '/services',
          ev.workspaceId,
        );
      }
      return pushed !== null;
    }

    // 4. Scheduled automation failures
    if (ev.agentName === 'scheduler' && (ev.type === 'error' || ev.data?.['ok'] === false)) {
      const taskName = typeof ev.data?.['taskName'] === 'string' ? ev.data['taskName'] : '';
      const taskId = typeof ev.data?.['taskId'] === 'string' ? ev.data['taskId'] : ev.id;
      const title = taskName ? `Automation fehlgeschlagen: ${taskName}` : 'Automation fehlgeschlagen';
      const tag = `automation:${ev.workspaceId}:${taskId}:${ev.id}`;
      return (
        this.push({
          title,
          body: ev.message || 'Eine geplante Automation ist fehlgeschlagen.',
          severity: 'danger',
          category: 'automation',
          timestamp: ev.timestamp,
          workspaceId: ev.workspaceId,
          workspaceName,
          route: '/automations',
          tag,
        }) !== null
      );
    }

    // 5. Subagent & Agent Job completions / failures
    const jobId = typeof ev.data?.['jobId'] === 'string' ? ev.data['jobId'] : '';
    const status = typeof ev.data?.['status'] === 'string' ? ev.data['status'] : '';
    if (jobId && (status === 'COMPLETED' || status === 'FAILED')) {
      const subagentId =
        ev.subagent?.trim() ||
        (ev.agentName?.startsWith('subagent:') ? ev.agentName.slice('subagent:'.length) : '');
      const isSubagent = Boolean(subagentId);
      const isFailed = status === 'FAILED' || ev.type === 'error';

      if (isSubagent) {
        const title = isFailed
          ? `Subagent fehlgeschlagen (${subagentId})`
          : `Subagent abgeschlossen (${subagentId})`;
        const tag = `subagent:${jobId}:${status}`;
        return (
          this.push({
            title,
            body: ev.message || (isFailed ? 'Subagent-Lauf fehlgeschlagen.' : 'Subagent-Lauf abgeschlossen.'),
            severity: isFailed ? 'danger' : 'success',
            category: 'subagent',
            timestamp: ev.timestamp,
            workspaceId: ev.workspaceId,
            workspaceName,
            route: '/agents',
            tag,
          }) !== null
        );
      }

      // Skip inner pipeline layer jobs if they belong to a pipeline run (handled above at pipeline level)
      if (!ev.runId || !ev.runId.startsWith('pipe-')) {
        const agentLabel = ev.agentName || ev.provider || 'Agent';
        const title = isFailed
          ? `Agent-Job fehlgeschlagen (${agentLabel})`
          : `Agent-Job abgeschlossen (${agentLabel})`;
        const tag = `job:${jobId}:${status}`;
        return (
          this.push({
            title,
            body: ev.message || (isFailed ? 'Agent-Job fehlgeschlagen.' : 'Agent-Job erfolgreich abgeschlossen.'),
            severity: isFailed ? 'danger' : 'success',
            category: 'agent',
            timestamp: ev.timestamp,
            workspaceId: ev.workspaceId,
            workspaceName,
            route: '/mission-control',
            tag,
          }) !== null
        );
      }
    }

    return false;
  }

  private showActionToast(
    dedupKey: string,
    severity: 'warning' | 'danger' | 'success',
    title: string,
    body: string,
    route: string,
    workspaceId?: string,
    actionLabel = 'Öffnen',
  ): void {
    const now = Date.now();
    const lastAt = this.recentToastAt.get(dedupKey) ?? 0;
    if (now - lastAt < TOAST_DEDUP_MS) {
      return;
    }
    this.recentToastAt.set(dedupKey, now);
    if (this.recentToastAt.size > 120) {
      for (const [k, ts] of this.recentToastAt) {
        if (now - ts >= TOAST_DEDUP_MS) {
          this.recentToastAt.delete(k);
        }
      }
    }

    const wsParam = workspaceId && workspaceId !== 'global' ? workspaceId : '';
    const navigate = (): void => {
      this.closeDrawer();
      if (wsParam) {
        void this.router.navigate([route], { queryParams: { ws: wsParam } });
      } else {
        void this.router.navigateByUrl(route);
      }
    };

    const text = this.truncate(body || title, 150);
    const shortTitle = this.truncate(title, 64);

    if (severity === 'warning') {
      this.toast.warning(text, {
        title: shortTitle,
        actionLabel,
        action: navigate,
      });
    } else if (severity === 'danger') {
      this.toast.error(text, {
        title: shortTitle,
        actionLabel,
        action: navigate,
        duration: 10_000,
      });
    } else {
      this.toast.success(text, {
        title: shortTitle,
        actionLabel,
        action: navigate,
      });
    }
  }

  private sendBrowserNotification(title: string, body: string, tag?: string): boolean {
    if (!this.supported || !this.enabled()) {
      return false;
    }

    const currentPermission = Notification.permission;
    if (this.permission() !== currentPermission) {
      this.permission.set(currentPermission);
    }
    if (currentPermission !== 'granted') {
      return false;
    }

    try {
      const notification = new Notification(`Zenit Ops · ${title}`, {
        body,
        tag: tag || undefined,
      });
      notification.onclick = () => {
        if (typeof window !== 'undefined') {
          window.focus();
        }
        notification.close();
      };
      return true;
    } catch {
      return false;
    }
  }

  private rememberTag(tag: string): void {
    if (this.sentTags.size >= MAX_DEDUP_TAGS) {
      const first = this.sentTags.values().next().value;
      if (first !== undefined) {
        this.sentTags.delete(first);
      }
    }
    this.sentTags.add(tag);
  }

  private readPermission(): NotificationPermission {
    if (typeof Notification === 'undefined') {
      return 'denied';
    }
    return Notification.permission;
  }

  private readInitialEnabled(): boolean {
    if (typeof Notification === 'undefined' || Notification.permission !== 'granted') {
      return false;
    }
    try {
      return localStorage.getItem(STORAGE_KEY) === 'true';
    } catch {
      return false;
    }
  }

  private persistEnabled(value: boolean): void {
    try {
      localStorage.setItem(STORAGE_KEY, value ? 'true' : 'false');
    } catch {
      // Ignore storage errors (e.g. private browsing restrictions)
    }
  }

  private readInitialInbox(): AppNotification[] {
    try {
      const raw = localStorage.getItem(INBOX_STORAGE_KEY);
      if (!raw) return [];
      const parsed = JSON.parse(raw) as unknown;
      if (!Array.isArray(parsed)) return [];
      return parsed
        .filter(
          (entry): entry is AppNotification =>
            Boolean(entry) &&
            typeof entry === 'object' &&
            typeof (entry as AppNotification).id === 'string' &&
            typeof (entry as AppNotification).title === 'string',
        )
        .slice(0, MAX_INBOX_ITEMS);
    } catch {
      return [];
    }
  }

  private persistInbox(): void {
    try {
      localStorage.setItem(INBOX_STORAGE_KEY, JSON.stringify(this.items().slice(0, MAX_INBOX_ITEMS)));
    } catch {
      // ignore storage restrictions
    }
  }

  private truncate(value: string, maxLen: number): string {
    const trimmed = value.trim();
    if (trimmed.length <= maxLen) {
      return trimmed;
    }
    return `${trimmed.slice(0, maxLen - 1)}…`;
  }
}
