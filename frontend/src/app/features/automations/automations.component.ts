import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZDialog,
  ZEmptyAction,
  ZEmptyState,
  ZIcon,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import { AgentFile, ProjectScript } from '../../core/models';
import {
  AUTOMATION_PRESETS,
  AutomationCreatePayload,
  AutomationPatchPayload,
  AutomationPreset,
  ExtendedScheduledTask,
  WorkflowChainView,
  buildWorkflowChains,
  createPresetCreatePayload,
  isSchedulerEvent,
  kindLabel,
  upsertSchedule,
} from './automations-ui.util';
import { AutomationPresetsPanelComponent } from './automation-presets-panel.component';
import { AutomationCreateFormComponent } from './automation-create-form.component';
import { AutomationWorkflowCanvasComponent } from './automation-workflow-canvas.component';
import { AutomationTaskCardComponent } from './automation-task-card.component';

@Component({
  selector: 'app-automations',
  standalone: true,
  imports: [
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZEmptyState,
    ZEmptyAction,
    ZIcon,
    ZAlert,
    ZAlertAction,
    AutomationPresetsPanelComponent,
    AutomationCreateFormComponent,
    AutomationWorkflowCanvasComponent,
    AutomationTaskCardComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './automations.component.html',
  styleUrl: './automations.component.css',
})
export class AutomationsComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly http = inject(HttpClient);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  private readonly destroyRef = inject(DestroyRef);

  readonly presets = AUTOMATION_PRESETS;

  readonly schedules = signal<ExtendedScheduledTask[]>([]);
  readonly loading = signal<boolean>(false);
  readonly loadError = signal<string>('');
  readonly formError = signal<string>('');
  readonly editError = signal<string>('');
  readonly createResetToken = signal<number>(0);

  readonly projectScripts = signal<ProjectScript[]>([]);
  readonly subagents = signal<AgentFile[]>([]);

  readonly creatingPresetId = signal<string>('');
  readonly creatingCustom = signal<boolean>(false);
  readonly editingId = signal<string>('');
  readonly savingEdit = signal<boolean>(false);
  readonly togglingId = signal<string>('');
  readonly runningId = signal<string>('');
  readonly deletingId = signal<string>('');
  readonly testEventName = signal<string>('deploy.succeeded');
  readonly triggeringEvent = signal<boolean>(false);
  readonly testingWebhook = signal<boolean>(false);
  readonly expandedHistory = signal<Record<string, boolean>>({});

  private loadSeq = 0;
  private auxLoadSeq = 0;
  private lastWorkspaceId: string | null = null;
  private lastEventWorkspaceId = '';
  private lastSeenEventId = '';
  private eventReloadTimer: ReturnType<typeof setTimeout> | null = null;
  private triggerReloadTimer: ReturnType<typeof setTimeout> | null = null;

  readonly enabledCount = computed<number>(
    () => this.schedules().filter((s) => s.enabled).length,
  );

  readonly eventDrivenCount = computed<number>(
    () => this.schedules().filter((s) => !!(s.triggerEvent || '').trim()).length,
  );

  readonly workflowChains = computed<WorkflowChainView[]>(() =>
    buildWorkflowChains(this.schedules()),
  );

  constructor() {
    this.destroyRef.onDestroy(() => {
      this.cancelTimers();
    });

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      untracked(() => {
        this.onWorkspaceChanged(wsId);
      });
    });

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      const events = this.state.activeEvents();
      if (!wsId) {
        this.lastEventWorkspaceId = '';
        this.lastSeenEventId = '';
        return;
      }
      const latest = events.length > 0 ? events[events.length - 1] : null;
      if (wsId !== this.lastEventWorkspaceId) {
        this.lastEventWorkspaceId = wsId;
        this.lastSeenEventId = latest?.id ?? '';
        return;
      }
      if (!latest || latest.id === this.lastSeenEventId) {
        return;
      }
      const prevIdx = this.lastSeenEventId
        ? events.findIndex((e) => e.id === this.lastSeenEventId)
        : -1;
      const fresh = prevIdx >= 0 ? events.slice(prevIdx + 1) : [latest];
      this.lastSeenEventId = latest.id;

      if (fresh.some((ev) => isSchedulerEvent(ev))) {
        untracked(() => {
          this.scheduleEventReload(wsId);
        });
      }
    });
  }

  private onWorkspaceChanged(wsId: string): void {
    this.cancelTimers();
    this.loadError.set('');
    this.formError.set('');
    this.editError.set('');
    this.editingId.set('');
    this.expandedHistory.set({});

    if (!wsId) {
      this.loadSeq++;
      this.auxLoadSeq++;
      this.schedules.set([]);
      this.projectScripts.set([]);
      this.subagents.set([]);
      return;
    }

    void this.loadSchedules(wsId);
    void this.loadWorkspaceOptions(wsId);
  }

  private cancelTimers(): void {
    if (this.eventReloadTimer !== null) {
      clearTimeout(this.eventReloadTimer);
      this.eventReloadTimer = null;
    }
    if (this.triggerReloadTimer !== null) {
      clearTimeout(this.triggerReloadTimer);
      this.triggerReloadTimer = null;
    }
  }

  private scheduleEventReload(wsId: string): void {
    if (this.eventReloadTimer !== null) {
      clearTimeout(this.eventReloadTimer);
    }
    this.eventReloadTimer = setTimeout(() => {
      this.eventReloadTimer = null;
      if (this.state.selectedWorkspaceIdResolved() === wsId) {
        void this.loadSchedules(wsId, true);
      }
    }, 350);
  }

  async refresh(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    await Promise.all([this.loadSchedules(ws.id), this.loadWorkspaceOptions(ws.id)]);
  }

  private async loadWorkspaceOptions(workspaceId: string): Promise<void> {
    const seq = ++this.auxLoadSeq;
    const [scriptsRes, agentsRes] = await Promise.allSettled([
      this.api.listProjectScripts(workspaceId),
      this.api.listSubagents(workspaceId),
    ]);
    if (seq !== this.auxLoadSeq) return;
    this.projectScripts.set(
      scriptsRes.status === 'fulfilled' ? (scriptsRes.value.scripts ?? []) : [],
    );
    this.subagents.set(
      agentsRes.status === 'fulfilled' ? (agentsRes.value.agents ?? []) : [],
    );
  }

  private async loadSchedules(workspaceId: string, silent = false): Promise<void> {
    const seq = ++this.loadSeq;
    if (!silent) {
      this.loading.set(true);
      this.loadError.set('');
    }
    try {
      const res = await firstValueFrom(
        this.http.get<{ schedules: ExtendedScheduledTask[] }>(
          `/api/workspaces/${encodeURIComponent(workspaceId)}/automations`,
        ),
      );
      if (seq !== this.loadSeq) return;
      this.schedules.set(res.schedules ?? []);
    } catch (err: unknown) {
      if (seq !== this.loadSeq) return;
      if (!silent) {
        this.loadError.set(
          extractError(err, 'Automationen konnten nicht geladen werden.'),
        );
      }
    } finally {
      if (seq === this.loadSeq && !silent) {
        this.loading.set(false);
      }
    }
  }

  async activatePreset(preset: AutomationPreset): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.creatingPresetId()) return;

    this.creatingPresetId.set(preset.id);
    try {
      const res = await firstValueFrom(
        this.http.post<{ schedule: ExtendedScheduledTask }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/automations`,
          createPresetCreatePayload(preset),
        ),
      );
      this.schedules.update((list) => upsertSchedule(list, res.schedule));
      this.toast.success(`Automation „${res.schedule.name}“ aktiviert.`);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Vorlage „${preset.name}“ konnte nicht erstellt werden.`),
      );
    } finally {
      this.creatingPresetId.set('');
    }
  }

  async createCustomAutomation(payload: AutomationCreatePayload): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.creatingCustom()) return;

    this.formError.set('');
    this.creatingCustom.set(true);
    try {
      const res = await firstValueFrom(
        this.http.post<{ schedule: ExtendedScheduledTask }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/automations`,
          payload,
        ),
      );
      this.schedules.update((list) => upsertSchedule(list, res.schedule));
      this.createResetToken.update((n) => n + 1);
      this.toast.success(`Automation „${res.schedule.name}“ erstellt.`);
    } catch (err: unknown) {
      const msg = extractError(err, 'Automation konnte nicht erstellt werden.');
      this.formError.set(msg);
      this.toast.error(msg);
    } finally {
      this.creatingCustom.set(false);
    }
  }

  startEdit(task: ExtendedScheduledTask): void {
    this.editingId.set(task.id);
    this.editError.set('');
  }

  cancelEdit(): void {
    this.editingId.set('');
    this.editError.set('');
  }

  async saveEdit(task: ExtendedScheduledTask, patch: AutomationPatchPayload): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.savingEdit()) return;

    this.editError.set('');
    this.savingEdit.set(true);
    try {
      const res = await firstValueFrom(
        this.http.put<{ schedule: ExtendedScheduledTask }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/automations/${encodeURIComponent(task.id)}`,
          patch,
        ),
      );
      this.schedules.update((list) => upsertSchedule(list, res.schedule));
      this.editingId.set('');
      this.toast.success(`Automation „${res.schedule.name}“ gespeichert.`);
    } catch (err: unknown) {
      const msg = extractError(err, 'Automation konnte nicht gespeichert werden.');
      this.editError.set(msg);
      this.toast.error(msg);
    } finally {
      this.savingEdit.set(false);
    }
  }

  async toggleTaskEnabled(task: ExtendedScheduledTask, enabled: boolean): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.togglingId() === task.id) return;

    this.togglingId.set(task.id);
    try {
      const res = await firstValueFrom(
        this.http.put<{ schedule: ExtendedScheduledTask }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/automations/${encodeURIComponent(task.id)}`,
          { enabled } satisfies AutomationPatchPayload,
        ),
      );
      this.schedules.update((list) => upsertSchedule(list, res.schedule));
      this.toast.success(
        `Automation „${res.schedule.name}“ ${res.schedule.enabled ? 'aktiviert' : 'pausiert'}.`,
      );
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Status von „${task.name}“ konnte nicht geändert werden.`),
      );
    } finally {
      this.togglingId.set('');
    }
  }

  async runNow(task: ExtendedScheduledTask): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.runningId() === task.id) return;

    this.runningId.set(task.id);
    try {
      const res = await firstValueFrom(
        this.http.post<{ schedule: ExtendedScheduledTask }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/automations/${encodeURIComponent(task.id)}/run`,
          {},
        ),
      );
      this.schedules.update((list) => upsertSchedule(list, res.schedule));
      if (res.schedule.lastStatus === 'error') {
        this.toast.error(`Ausführung von „${res.schedule.name}“ fehlgeschlagen.`);
      } else {
        this.toast.success(`Automation „${res.schedule.name}“ wurde gestartet bzw. ausgeführt.`);
      }
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `„${task.name}“ konnte nicht sofort ausgeführt werden.`),
      );
    } finally {
      this.runningId.set('');
    }
  }

  async deleteTask(task: ExtendedScheduledTask): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.deletingId() === task.id) return;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Automation „${task.name}“ löschen?`,
        body: `Die geplante Automation (${kindLabel(task.kind)}) sowie ihr lokaler Ausführungs-Verlauf werden dauerhaft gelöscht.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.deletingId.set(task.id);
    try {
      await this.api.deleteAutomation(ws.id, task.id);
      this.schedules.update((list) => list.filter((item) => item.id !== task.id));
      if (this.editingId() === task.id) {
        this.cancelEdit();
      }
      this.toast.success(`Automation „${task.name}“ gelöscht.`);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Automation „${task.name}“ konnte nicht gelöscht werden.`),
      );
    } finally {
      this.deletingId.set('');
    }
  }

  isHistoryOpen(taskId: string): boolean {
    return Boolean(this.expandedHistory()[taskId]);
  }

  setHistoryOpen(taskId: string, open: boolean): void {
    this.expandedHistory.update((prev) => ({ ...prev, [taskId]: open }));
  }

  async testWebhookUrl(req: { url: string; name?: string }): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const trimmed = (req.url || '').trim();
    if (!ws || !trimmed || this.testingWebhook()) return;

    this.testingWebhook.set(true);
    try {
      const res = await firstValueFrom(
        this.http.post<{ ok: boolean; statusCode?: number; durationMs?: number; error?: string }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/automations/test-webhook`,
          { url: trimmed, name: (req.name || '').trim() },
        ),
      );
      if (res.ok) {
        this.toast.success(
          `Webhook-Test erfolgreich (HTTP ${res.statusCode ?? 200}, ${res.durationMs ?? 0} ms).`,
        );
      } else {
        this.toast.error(
          res.error
            ? `Webhook-Test fehlgeschlagen: ${res.error}`
            : `Webhook antwortete mit HTTP ${res.statusCode ?? 'Fehler'}.`,
        );
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Webhook-Test fehlgeschlagen.'));
    } finally {
      this.testingWebhook.set(false);
    }
  }

  async triggerTestEvent(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const ev = this.testEventName().trim();
    if (!ws || !ev || this.triggeringEvent()) return;

    this.triggeringEvent.set(true);
    try {
      const res = await firstValueFrom(
        this.http.post<{ event: string; dispatched: number }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/automations/trigger`,
          { event: ev },
        ),
      );
      if (res.dispatched > 0) {
        this.toast.success(
          `Event „${res.event}“ ausgelöst — ${res.dispatched} Automation(en) gestartet.`,
        );
        if (this.triggerReloadTimer !== null) {
          clearTimeout(this.triggerReloadTimer);
        }
        this.triggerReloadTimer = setTimeout(() => {
          this.triggerReloadTimer = null;
          if (this.state.selectedWorkspaceIdResolved() === ws.id) {
            void this.loadSchedules(ws.id, true);
          }
        }, 1200);
      } else {
        this.toast.info(
          `Event „${res.event}“ ausgelöst — keine aktive Automation abonniert dieses Event.`,
        );
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Test-Event konnte nicht ausgelöst werden.'));
    } finally {
      this.triggeringEvent.set(false);
    }
  }
}
