import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZBadge, ZButton, ZIcon, ZSelect } from 'zenit-ui';
import { SubagentMergeStrategy, SubagentWorktreeDiff } from '../../core/subagents-api.service';
import { DiffLineItem, parseDiffLines } from './subagents-ui.util';

@Component({
  selector: 'app-subagent-worktree-diff',
  standalone: true,
  imports: [FormsModule, ZBadge, ZButton, ZIcon, ZSelect],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './subagent-worktree-diff.component.html',
  styleUrl: './subagent-worktree-diff.component.css',
})
export class SubagentWorktreeDiffComponent {
  readonly diff = input.required<SubagentWorktreeDiff>();
  readonly mergeStrategy = input.required<SubagentMergeStrategy>();
  readonly merging = input.required<boolean>();
  readonly cleaning = input.required<boolean>();

  readonly mergeStrategyChange = output<string>();
  readonly merge = output<string>();
  readonly cleanup = output<string>();
  readonly closePanel = output<void>();

  readonly parsedDiffLines = computed<DiffLineItem[]>(() => parseDiffLines(this.diff().diff));
}
