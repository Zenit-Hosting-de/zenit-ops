import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZButton,
  ZCheckbox,
  ZDisclosure,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
} from 'zenit-ui';
import { Goal, GoalDecomposeMode } from '../../core/autopilot.models';
import { LayerConfig, TaskPriority } from '../../core/models';
import {
  GoalCreateDraft,
  formatBulkImportSummary,
  parseBulkTicketLines,
} from './goals-ui.util';

@Component({
  selector: 'app-goal-intake-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZDisclosure,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSelect,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './goal-intake-panel.component.html',
  styleUrl: './goal-intake-panel.component.css',
})
export class GoalIntakePanelComponent {
  readonly draft = input.required<GoalCreateDraft>();
  readonly goals = input.required<readonly Goal[]>();
  readonly layers = input.required<readonly LayerConfig[]>();
  readonly creatingGoal = input<boolean>(false);
  readonly bulkTicketsText = input.required<string>();
  readonly bulkGoalId = input.required<string>();
  readonly bulkPriority = input.required<TaskPriority>();
  readonly importingBulk = input<boolean>(false);

  readonly draftChange = output<Partial<GoalCreateDraft>>();
  readonly submitGoal = output<void>();
  readonly closePanel = output<void>();
  readonly bulkTicketsTextChange = output<string>();
  readonly bulkGoalIdChange = output<string>();
  readonly bulkPriorityChange = output<TaskPriority>();
  readonly submitBulkImport = output<void>();

  readonly parsedBulkLines = computed(() =>
    parseBulkTicketLines(this.bulkTicketsText(), this.layers()),
  );

  readonly bulkImportSummary = computed(() =>
    formatBulkImportSummary(this.parsedBulkLines().length),
  );

  onPriorityChange(priority: TaskPriority): void {
    this.draftChange.emit({ priority });
  }

  onDecomposeChange(autoDecompose: GoalDecomposeMode): void {
    this.draftChange.emit({ autoDecompose });
  }

  onBulkPriorityChange(priority: TaskPriority): void {
    this.bulkPriorityChange.emit(priority);
  }
}
