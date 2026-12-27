import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';
import { ZBadge, ZButton, ZIcon, ZToggle } from 'zenit-ui';
import { Goal } from '../../core/autopilot.models';
import { LayerConfig, TaskStatus } from '../../core/models';
import {
  ExtendedProjectTask,
  categoryBadgeStatus,
  categoryLabel,
  forgeIssueLabel,
  hasTriageInfo,
  layerLabel,
  prBadgeLabel,
  priorityBadgeStatus,
  priorityLabel,
  resolveGoalLabel,
  safeExternalUrl,
  triageBadgeStatus,
  triageStatusLabel,
} from './tasks-ui.util';

@Component({
  selector: 'app-task-card',
  standalone: true,
  imports: [RouterLink, ZBadge, ZButton, ZIcon, ZToggle],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './task-card.component.html',
  styleUrl: './task-card.component.css',
})
export class TaskCardComponent {
  readonly task = input.required<ExtendedProjectTask>();
  readonly layers = input.required<readonly LayerConfig[]>();
  readonly goals = input.required<readonly Goal[]>();
  readonly busyTaskId = input.required<string>();
  readonly triagingTaskId = input.required<string>();
  readonly fixingTaskId = input.required<string>();
  readonly launchingTaskId = input.required<string>();
  readonly launchMode = input.required<'pipeline' | 'agent' | ''>();

  readonly toggleAutoTriage = output<{ task: ExtendedProjectTask; enabled: boolean }>();
  readonly moveTask = output<{ task: ExtendedProjectTask; status: TaskStatus }>();
  readonly fixTask = output<ExtendedProjectTask>();
  readonly triageTask = output<ExtendedProjectTask>();
  readonly launchTask = output<{ task: ExtendedProjectTask; mode: 'pipeline' | 'agent' }>();
  readonly editTask = output<ExtendedProjectTask>();
  readonly deleteTask = output<ExtendedProjectTask>();

  readonly priorityBadgeStatus = priorityBadgeStatus;
  readonly priorityLabel = priorityLabel;
  readonly categoryBadgeStatus = categoryBadgeStatus;
  readonly categoryLabel = categoryLabel;
  readonly triageBadgeStatus = triageBadgeStatus;
  readonly triageStatusLabel = triageStatusLabel;
  readonly layerLabel = layerLabel;
  readonly resolveGoalLabel = resolveGoalLabel;
  readonly safeExternalUrl = safeExternalUrl;
  readonly forgeIssueLabel = forgeIssueLabel;
  readonly prBadgeLabel = prBadgeLabel;
  readonly hasTriageInfo = hasTriageInfo;
}
