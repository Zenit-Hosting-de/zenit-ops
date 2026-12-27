import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { ZBadge, ZBadgeStatus, ZButton, ZDisclosure, ZIcon, ZToggle } from 'zenit-ui';
import {
  AgentFile,
  AutomationRunLog,
  ProjectScript,
  ProviderStatus,
  Workspace,
} from '../../core/models';
import {
  AutomationPatchPayload,
  ExtendedAutomationKind,
  ExtendedScheduledTask,
  formatAiBadge,
  formatDurationSec,
  formatTimestamp,
  historySummary,
  kindBadgeStatus,
  kindLabel,
  layerDisplayName,
  recentHistory,
  scriptDisplayName,
  statusBadgeStatus,
  statusLabel,
  taskNameById,
  triggerEventLabel,
} from './automations-ui.util';
import { AutomationEditFormComponent } from './automation-edit-form.component';

@Component({
  selector: 'app-automation-task-card',
  standalone: true,
  imports: [
    ZBadge,
    ZButton,
    ZDisclosure,
    ZIcon,
    ZToggle,
    AutomationEditFormComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './automation-task-card.component.html',
  styleUrl: './automation-task-card.component.css',
})
export class AutomationTaskCardComponent {
  readonly task = input.required<ExtendedScheduledTask>();
  readonly workspace = input.required<Workspace>();
  readonly schedules = input.required<readonly ExtendedScheduledTask[]>();
  readonly projectScripts = input.required<readonly ProjectScript[]>();
  readonly subagents = input.required<readonly AgentFile[]>();
  readonly providers = input.required<readonly ProviderStatus[]>();
  readonly activeProvider = input<string>('');
  readonly editing = input<boolean>(false);
  readonly savingEdit = input<boolean>(false);
  readonly editError = input<string>('');
  readonly toggling = input<boolean>(false);
  readonly running = input<boolean>(false);
  readonly deleting = input<boolean>(false);
  readonly testingWebhook = input<boolean>(false);
  readonly historyOpen = input<boolean>(false);

  readonly toggleEnabled = output<boolean>();
  readonly startEdit = output<void>();
  readonly cancelEdit = output<void>();
  readonly saveEdit = output<AutomationPatchPayload>();
  readonly editValidationError = output<string>();
  readonly runNow = output<void>();
  readonly deleteTask = output<void>();
  readonly historyOpenChange = output<boolean>();
  readonly testWebhook = output<{ url: string; name: string }>();

  readonly logs = computed<AutomationRunLog[]>(() => recentHistory(this.task()));
  readonly summaryText = computed<string>(() => historySummary(this.task()));

  getKindLabel(kind: ExtendedAutomationKind): string {
    return kindLabel(kind);
  }

  getKindBadgeStatus(kind: ExtendedAutomationKind): ZBadgeStatus {
    return kindBadgeStatus(kind);
  }

  getStatusBadgeStatus(status: ExtendedScheduledTask['lastStatus']): ZBadgeStatus {
    return statusBadgeStatus(status);
  }

  getStatusLabel(status: ExtendedScheduledTask['lastStatus']): string {
    return statusLabel(status);
  }

  getLayerDisplayName(layerId: string): string {
    return layerDisplayName(layerId, this.workspace().layers);
  }

  getScriptDisplayName(scriptId: string): string {
    return scriptDisplayName(scriptId, this.projectScripts());
  }

  getAiBadge(task: ExtendedScheduledTask): string {
    return formatAiBadge(task);
  }

  getTimestamp(ts: string | undefined | null): string {
    return formatTimestamp(ts);
  }

  getDuration(seconds: number | undefined | null): string {
    return formatDurationSec(seconds);
  }

  getTriggerEventLabel(ev?: string): string {
    return triggerEventLabel(ev);
  }

  getTaskNameById(taskId?: string): string {
    return taskNameById(this.schedules(), taskId);
  }
}
