import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';
import { ZBadge, ZButton, ZIcon } from 'zenit-ui';
import { LayerConfig, ProjectTask } from '../../core/models';
import {
  categoryBadgeStatus,
  categoryLabel,
  layerLabel,
  prBadgeLabel,
  priorityBadgeStatus,
  priorityLabel,
  resolveTaskLabel,
  safeExternalUrl,
  taskStatusBadge,
  taskStatusLabel,
  triageBadgeStatus,
  triageStatusLabel,
} from './goals-ui.util';

@Component({
  selector: 'app-goal-ticket-row',
  standalone: true,
  imports: [RouterLink, ZBadge, ZButton, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './goal-ticket-row.component.html',
  styleUrl: './goal-ticket-row.component.css',
})
export class GoalTicketRowComponent {
  readonly task = input.required<ProjectTask>();
  readonly index = input.required<number>();
  readonly layers = input.required<readonly LayerConfig[]>();
  readonly siblingTasks = input.required<readonly ProjectTask[]>();
  readonly triagingTaskId = input<string>('');
  readonly fixingTaskId = input<string>('');

  readonly triage = output<ProjectTask>();
  readonly fix = output<ProjectTask>();

  readonly categoryBadgeStatus = categoryBadgeStatus;
  readonly categoryLabel = categoryLabel;
  readonly layerLabel = layerLabel;
  readonly prBadgeLabel = prBadgeLabel;
  readonly priorityBadgeStatus = priorityBadgeStatus;
  readonly priorityLabel = priorityLabel;
  readonly resolveTaskLabel = resolveTaskLabel;
  readonly safeExternalUrl = safeExternalUrl;
  readonly taskStatusBadge = taskStatusBadge;
  readonly taskStatusLabel = taskStatusLabel;
  readonly triageBadgeStatus = triageBadgeStatus;
  readonly triageStatusLabel = triageStatusLabel;
}
