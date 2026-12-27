import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import {
  ZBadge,
  ZButton,
  ZIcon,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import { WorktreeDiffExtended, copyableDiffText } from './worktrees-ui.util';

@Component({
  selector: 'app-worktree-diff-panel',
  standalone: true,
  imports: [ZPanel, ZPanelActions, ZBadge, ZButton, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './worktree-diff-panel.component.html',
  styleUrl: './worktree-diff-panel.component.css',
})
export class WorktreeDiffPanelComponent {
  readonly loading = input.required<boolean>();
  readonly diff = input<WorktreeDiffExtended | null>(null);

  readonly copyDiff = output<string>();
  readonly closeDiff = output<void>();

  readonly changedFiles = computed<string[]>(() => this.diff()?.changedFiles ?? []);

  onCopyDiff(diff: WorktreeDiffExtended): void {
    this.copyDiff.emit(copyableDiffText(diff));
  }
}
