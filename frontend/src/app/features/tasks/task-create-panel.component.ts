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
import { Goal } from '../../core/autopilot.models';
import { LayerConfig } from '../../core/models';
import {
  CATEGORY_OPTIONS,
  ExtendedProjectTask,
  TaskCreateDraft,
  normalizeTaskPriority,
} from './tasks-ui.util';

@Component({
  selector: 'app-task-create-panel',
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
  templateUrl: './task-create-panel.component.html',
  styleUrl: './task-create-panel.component.css',
})
export class TaskCreatePanelComponent {
  readonly draft = input.required<TaskCreateDraft>();
  readonly layers = input.required<readonly LayerConfig[]>();
  readonly goals = input.required<readonly Goal[]>();
  readonly tasks = input.required<readonly ExtendedProjectTask[]>();
  readonly assistHints = input.required<readonly string[]>();
  readonly assistAffectedFiles = input.required<readonly string[]>();
  readonly assisting = input.required<boolean>();
  readonly creating = input.required<boolean>();

  readonly draftChange = output<TaskCreateDraft>();
  readonly closePanel = output<void>();
  readonly generateAssist = output<void>();
  readonly submitTask = output<void>();

  readonly categoryOptions = CATEGORY_OPTIONS;
  private readonly localDraft = linkedSignal(() => this.draft());

  patchDraft(patch: Partial<TaskCreateDraft>): void {
    const next = { ...this.localDraft(), ...patch };
    this.localDraft.set(next);
    this.draftChange.emit(next);
  }

  onPriorityChange(raw: string): void {
    this.patchDraft({ priority: normalizeTaskPriority(raw, this.draft().priority) });
  }

  onTextareaKeydown(ev: KeyboardEvent): void {
    if (ev.key !== 'Enter' || !(ev.ctrlKey || ev.metaKey)) return;
    ev.preventDefault();
    if (!this.creating()) {
      this.submitTask.emit();
    }
  }
}
