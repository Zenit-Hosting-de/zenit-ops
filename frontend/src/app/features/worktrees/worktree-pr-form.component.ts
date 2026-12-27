import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZToggle,
} from 'zenit-ui';
import type { WorktreeInfo } from '../../core/models';
import { WorktreePrFormState } from './worktrees-ui.util';

@Component({
  selector: 'app-worktree-pr-form',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZButton,
    ZField,
    ZIcon,
    ZInput,
    ZToggle,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './worktree-pr-form.component.html',
  styleUrl: './worktree-pr-form.component.css',
})
export class WorktreePrFormComponent {
  readonly worktree = input.required<WorktreeInfo>();
  readonly form = input.required<WorktreePrFormState>();
  readonly creating = input.required<boolean>();
  readonly errorMessage = input.required<string>();

  readonly titleChange = output<string>();
  readonly bodyChange = output<string>();
  readonly draftChange = output<boolean>();
  readonly submitPr = output<void>();
  readonly closeForm = output<void>();

  readonly canSubmit = computed<boolean>(
    () => this.form().title.trim().length > 0 && !this.creating(),
  );
}
