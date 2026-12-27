import {
  CdkDrag,
  CdkDragDrop,
  CdkDragPlaceholder,
  CdkDropList,
  CdkDropListGroup,
} from '@angular/cdk/drag-drop';
import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { ZBadge } from 'zenit-ui';
import { Goal } from '../../core/autopilot.models';
import { LayerConfig, TaskStatus } from '../../core/models';
import { TaskCardComponent } from './task-card.component';
import { ExtendedProjectTask, KANBAN_COLUMNS, priorityCardClass } from './tasks-ui.util';

@Component({
  selector: 'app-task-kanban-board',
  standalone: true,
  imports: [CdkDrag, CdkDragPlaceholder, CdkDropList, CdkDropListGroup, ZBadge, TaskCardComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './task-kanban-board.component.html',
  styleUrl: './task-kanban-board.component.css',
})
export class TaskKanbanBoardComponent {
  readonly columnsTasks = input.required<Record<TaskStatus, ExtendedProjectTask[]>>();
  readonly layers = input.required<readonly LayerConfig[]>();
  readonly goals = input.required<readonly Goal[]>();
  readonly hasActiveFilters = input.required<boolean>();
  readonly busyTaskId = input.required<string>();
  readonly editingTaskId = input.required<string>();
  readonly triagingTaskId = input.required<string>();
  readonly fixingTaskId = input.required<string>();
  readonly launchingTaskId = input.required<string>();
  readonly launchMode = input.required<'pipeline' | 'agent' | ''>();

  readonly taskDrop = output<CdkDragDrop<TaskStatus, TaskStatus, ExtendedProjectTask>>();
  readonly toggleAutoTriage = output<{ task: ExtendedProjectTask; enabled: boolean }>();
  readonly moveTask = output<{ task: ExtendedProjectTask; status: TaskStatus }>();
  readonly fixTask = output<ExtendedProjectTask>();
  readonly triageTask = output<ExtendedProjectTask>();
  readonly launchTask = output<{ task: ExtendedProjectTask; mode: 'pipeline' | 'agent' }>();
  readonly editTask = output<ExtendedProjectTask>();
  readonly deleteTask = output<ExtendedProjectTask>();

  readonly columns = KANBAN_COLUMNS;
  readonly priorityCardClass = priorityCardClass;
}
