import { Injectable, signal } from '@angular/core';
import { BusEvent, PipelineRun } from './models';

const STORAGE_KEY = 'zenit_ops_notify';
const MAX_DEDUP_TAGS = 500;

@Injectable({ providedIn: 'root' })
export class NotificationsService {
  readonly supported = typeof Notification !== 'undefined';
  readonly permission = signal<NotificationPermission>(this.readPermission());
  readonly enabled = signal<boolean>(this.readInitialEnabled());

  private readonly sentTags = new Set<string>();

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

  notify(title: string, body: string, tag?: string): boolean {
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

    const cleanTag = tag?.trim() || '';
    if (cleanTag && this.sentTags.has(cleanTag)) {
      return false;
    }

    try {
      const notification = new Notification(title, {
        body,
        tag: cleanTag || undefined,
      });
      notification.onclick = () => {
        if (typeof window !== 'undefined') {
          window.focus();
        }
        notification.close();
      };
      if (cleanTag) {
        this.rememberTag(cleanTag);
      }
      return true;
    } catch {
      return false;
    }
  }

  notifyPipelineEvent(ev: BusEvent): boolean {
    if (!ev || !this.enabled()) {
      return false;
    }

    const dataState = typeof ev.data?.['state'] === 'string' ? ev.data['state'] : '';
    const layerId = typeof ev.data?.['layerId'] === 'string' ? ev.data['layerId'] : '';
    const run = (ev.data?.['pipelineRun'] as PipelineRun | undefined) ?? undefined;

    const runId = run?.id || ev.workspaceId || 'pipeline';
    const ticketLabel = this.truncate(run?.ticket || '', 48);

    if (dataState === 'AWAITING_APPROVAL' || run?.status === 'AWAITING_APPROVAL') {
      const req = run?.pendingApproval;
      const title = ticketLabel
        ? `Zenit Ops · Freigabe erforderlich (${ticketLabel})`
        : 'Zenit Ops · Pipeline-Freigabe erforderlich';
      const body = req
        ? `${req.fromLayer} → ${req.targetLayer}: ${req.request}`
        : ev.message || 'Eine Pipeline-Ebene wartet auf deine Freigabe.';
      const tag = `pipeline:${runId}:AWAITING_APPROVAL:${req?.id || layerId || ev.id}`;
      return this.notify(title, body, tag);
    }

    if (dataState === 'BLOCKED' || run?.status === 'BLOCKED') {
      const blockedLayer = layerId || run?.blockedLayer || 'Ebene';
      const title = `Zenit Ops · Rückfrage in ${blockedLayer}`;
      const body = run?.blockedReason || ev.message || 'Ein Agent ist blockiert und wartet auf deine Antwort.';
      const tag = `pipeline:${runId}:BLOCKED:${blockedLayer}:${run?.updatedAt || ev.id}`;
      return this.notify(title, body, tag);
    }

    if (dataState === 'FAILED_HOOK') {
      const targetLayer = layerId || 'Ebene';
      const retryCount = layerId ? (run?.layers?.[layerId]?.retryCount ?? 0) : 0;
      const title = `Zenit Ops · Post-Hook fehlgeschlagen (${targetLayer})`;
      const body = ev.message || `Der Prüf-Hook in ${targetLayer} ist fehlgeschlagen.`;
      const tag = `pipeline:${runId}:FAILED_HOOK:${targetLayer}:${retryCount}`;
      return this.notify(title, body, tag);
    }

    if (run?.status === 'DONE' || (!run && dataState === 'DONE')) {
      const title = ticketLabel
        ? `Zenit Ops · Pipeline abgeschlossen (${ticketLabel})`
        : 'Zenit Ops · Pipeline abgeschlossen';
      const body = ev.message || 'Alle Pipeline-Ebenen wurden erfolgreich abgeschlossen.';
      const tag = `pipeline:${runId}:DONE`;
      return this.notify(title, body, tag);
    }

    return false;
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

  private truncate(value: string, maxLen: number): string {
    const trimmed = value.trim();
    if (trimmed.length <= maxLen) {
      return trimmed;
    }
    return `${trimmed.slice(0, maxLen - 1)}…`;
  }
}
