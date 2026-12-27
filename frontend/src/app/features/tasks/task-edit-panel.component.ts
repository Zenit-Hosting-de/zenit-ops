import { ChangeDetectionStrategy, Component, input, linkedSignal, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZToggle,
} from 'zenit-ui';
import { LayerConfig } from '../../core/models';
import {
  CATEGORY_OPTIONS,
  ExtendedProjectTask,
  TaskEditDraft,
  categoryBadgeStatus,
  categoryLabel,
  hasTriageInfo,
  normalizeTaskPriority,
  normalizeTaskStatus,
  triageBadgeStatus,
  triageStatusLabel,
} from './tasks-ui.util';

@Component({
  selector: 'app-task-edit-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZSelect,
    ZIcon,
    ZToggle,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './task-edit-panel.component.html',
  styleUrl: './task-edit-panel.component.css',
})
export class TaskEditPanelComponent {
  readonly task = input.required<ExtendedProjectTask>();
  readonly draft = input.required<TaskEditDraft>();
  readonly layers = input.required<readonly LayerConfig[]>();
  readonly savingEdit = input.required<boolean>();
  readonly busyTaskId = input.required<string>();
  readonly triagingTaskId = input.required<string>();
  readonly fixingTaskId = input.required<string>();

  readonly draftChange = output<TaskEditDraft>();
  readonly saveEdit = output<void>();
  readonly cancelEdit = output<void>();
  readonly triageTask = output<ExtendedProjectTask>();
  readonly fixTask = output<ExtendedProjectTask>();

  readonly categoryOptions = CATEGORY_OPTIONS;
  readonly categoryBadgeStatus = categoryBadgeStatus;
  readonly categoryLabel = categoryLabel;
  readonly triageBadgeStatus = triageBadgeStatus;
  readonly triageStatusLabel = triageStatusLabel;
  readonly hasTriageInfo = hasTriageInfo;
  private readonly localDraft = linkedSignal(() => this.draft());

  patchDraft(patch: Partial<TaskEditDraft>): void {
    const next = { ...this.localDraft(), ...patch };
    this.localDraft.set(next);
    this.draftChange.emit(next);
  }

  onPriorityChange(raw: string): void {
    this.patchDraft({ priority: normalizeTaskPriority(raw, this.draft().priority) });
  }

  onStatusChange(raw: string): void {
    this.patchDraft({ status: normalizeTaskStatus(raw, this.draft().status) });
  }

  onTextareaKeydown(ev: KeyboardEvent): void {
    if (ev.key !== 'Enter' || !(ev.ctrlKey || ev.metaKey)) return;
    ev.preventDefault();
    if (!this.savingEdit()) {
      this.saveEdit.emit();
    }
  }
}
