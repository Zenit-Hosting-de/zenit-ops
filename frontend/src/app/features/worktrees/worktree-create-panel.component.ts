import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZButton,
  ZCheckbox,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import {
  defaultBranchPlaceholder,
  effectiveBranchPreview,
} from './worktrees-ui.util';

@Component({
  selector: 'app-worktree-create-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZField,
    ZInput,
    ZCheckbox,
    ZButton,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './worktree-create-panel.component.html',
  styleUrl: './worktree-create-panel.component.css',
})
export class WorktreeCreatePanelComponent {
  readonly name = input.required<string>();
  readonly branch = input.required<string>();
  readonly baseRef = input.required<string>();
  readonly existing = input.required<boolean>();
  readonly creating = input.required<boolean>();

  readonly nameChange = output<string>();
  readonly branchChange = output<string>();
  readonly baseRefChange = output<string>();
  readonly existingChange = output<boolean>();
  readonly createWorktree = output<void>();

  readonly branchPlaceholder = computed<string>(() => defaultBranchPlaceholder(this.name()));
  readonly branchPreview = computed<string>(() =>
    effectiveBranchPreview(this.name(), this.branch()),
  );
  readonly canCreate = computed<boolean>(() => {
    if (this.creating()) return false;
    return this.name().trim().length > 0;
  });
}
