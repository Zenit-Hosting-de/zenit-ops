import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZButton,
  ZCheckbox,
  ZField,
  ZIcon,
  ZInput,
  ZSelect,
} from 'zenit-ui';
import { Goal } from '../../core/autopilot.models';
import { LayerConfig, ProjectTask, TaskCategory } from '../../core/models';
import { GoalTicketRowComponent } from './goal-ticket-row.component';
import {
  GOAL_TICKET_CATEGORY_OPTIONS,
  InlineTicketDraft,
  computeGoalProgress,
  goalStatusBadge,
  goalStatusLabel,
  priorityBadgeStatus,
  priorityLabel,
} from './goals-ui.util';

@Component({
  selector: 'app-goal-card',
  standalone: true,
  imports: [
    FormsModule,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZField,
    ZIcon,
    ZInput,
    ZSelect,
    GoalTicketRowComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './goal-card.component.html',
  styleUrl: './goal-card.component.css',
})
export class GoalCardComponent {
  readonly goal = input.required<Goal>();
  readonly linkedTasks = input.required<readonly ProjectTask[]>();
  readonly layers = input.required<readonly LayerConfig[]>();
  readonly busy = input<boolean>(false);
  readonly confirmDelete = input<boolean>(false);
  readonly addingTicket = input<boolean>(false);
  readonly inlineTicketDraft = input.required<InlineTicketDraft>();
  readonly savingInlineTicket = input<boolean>(false);
  readonly triagingTaskId = input<string>('');
  readonly fixingTaskId = input<string>('');

  readonly start = output<Goal>();
  readonly pause = output<Goal>();
  readonly decompose = output<Goal>();
  readonly toggleInlineTicket = output<string>();
  readonly cancelInlineTicket = output<void>();
  readonly inlineTicketDraftChange = output<Partial<InlineTicketDraft>>();
  readonly submitInlineTicket = output<Goal>();
  readonly requestDelete = output<Goal>();
  readonly confirmDeleteGoal = output<{ goal: Goal; deleteTasks: boolean }>();
  readonly cancelDelete = output<void>();
  readonly triageTask = output<ProjectTask>();
  readonly fixTask = output<ProjectTask>();

  readonly goalTicketCategories = GOAL_TICKET_CATEGORY_OPTIONS;

  readonly progress = computed(() => computeGoalProgress(this.goal(), this.linkedTasks()));

  readonly goalStatusBadge = goalStatusBadge;
  readonly goalStatusLabel = goalStatusLabel;
  readonly priorityBadgeStatus = priorityBadgeStatus;
  readonly priorityLabel = priorityLabel;

  onInlineCategoryChange(category: TaskCategory): void {
    this.inlineTicketDraftChange.emit({ category });
  }
}
