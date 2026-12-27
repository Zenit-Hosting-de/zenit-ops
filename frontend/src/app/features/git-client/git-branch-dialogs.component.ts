import { ChangeDetectionStrategy, Component, effect, inject, input, output, signal, untracked } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZButton, ZCheckbox, ZField, ZIcon, ZInput, ZSelect, ZToast } from 'zenit-ui';
import type { ForgeInstance } from '../../core/forge.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import type { LocalBranchInfo } from '../../core/git-client.models';
import { extractError } from '../../core/utils/error.util';
import {
  combineDeleteFeedback,
  extractRemoteName,
  stripRemotePrefix,
} from './git-client-ui.util';
import type { ActionFeedback } from './git-client-ui.util';

@Component({
  selector: 'app-git-branch-dialogs',
  standalone: true,
  imports: [FormsModule, ZButton, ZCheckbox, ZField, ZIcon, ZInput, ZSelect],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-branch-dialogs.component.html',
  styleUrl: './git-branch-dialogs.component.css',
})
export class GitBranchDialogsComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly instances = input<ForgeInstance[]>([]);
  readonly renamingBranch = input<string>('');
  readonly deletingBranch = input<LocalBranchInfo | null>(null);

  readonly cancelRename = output<void>();
  readonly cancelDelete = output<void>();
  readonly feedback = output<ActionFeedback>();
  readonly completed = output<void>();

  private readonly gitClient = inject(GitClientApiService);
  private readonly toast = inject(ZToast);

  readonly renameTarget = signal<string>('');
  readonly deleteForce = signal<boolean>(false);
  readonly deleteRemote = signal<boolean>(false);
  readonly selectedInstanceId = signal<string>('');
  readonly useTokenHttps = signal<boolean>(false);
  readonly busy = signal<boolean>(false);

  constructor() {
    effect(() => {
      const oldName = this.renamingBranch();
      untracked(() => this.renameTarget.set(oldName));
    });

    effect(() => {
      const del = this.deletingBranch();
      untracked(() => {
        this.deleteForce.set(false);
        this.deleteRemote.set(Boolean(del?.remote));
      });
    });
  }

  async submitRename(): Promise<void> {
    const oldName = this.renamingBranch();
    const newName = this.renameTarget().trim();
    if (!this.workspaceId() || !oldName || !newName || oldName === newName || this.busy()) return;
    this.busy.set(true);
    try {
      const res = await this.gitClient.renameBranch(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        oldName,
        newName,
      });
      this.feedback.emit({
        title: `Branch „${oldName}“ → „${newName}“`,
        ok: res.success,
        output: res.output,
        error: res.error,
      });
      if (res.success) {
        this.toast.success(`Branch „${oldName}“ in „${newName}“ umbenannt.`);
        this.cancelRename.emit();
        this.completed.emit();
      } else {
        this.toast.error(res.error || 'Umbenennen fehlgeschlagen.');
      }
    } catch (err: unknown) {
      const msg = extractError(err, 'Branch konnte nicht umbenannt werden.');
      this.feedback.emit({ title: `Branch „${oldName}“ umbenennen`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.busy.set(false);
    }
  }

  async confirmDelete(): Promise<void> {
    const target = this.deletingBranch();
    if (!this.workspaceId() || !target || this.busy()) return;
    const remoteName = target.remote ? extractRemoteName(target.name) : undefined;
    const branchName = target.remote ? stripRemotePrefix(target.name) : target.name;
    const deletedRemote = this.deleteRemote();

    this.busy.set(true);
    try {
      const res = await this.gitClient.deleteBranch(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        branch: branchName,
        force: this.deleteForce(),
        deleteRemote: deletedRemote,
        remote: remoteName,
        instanceId: this.selectedInstanceId() || undefined,
        useTokenHttps: this.useTokenHttps(),
      });
      const deleteFeedback = combineDeleteFeedback(target.name, res);
      this.feedback.emit(deleteFeedback);
      if (deleteFeedback.ok) {
        this.toast.success(
          deletedRemote
            ? `Branch „${branchName}“ lokal und auf Remote gelöscht.`
            : `Branch „${branchName}“ gelöscht.`,
        );
        this.cancelDelete.emit();
        this.completed.emit();
      } else {
        this.toast.error(
          deleteFeedback.error || `Branch „${target.name}“ konnte nicht vollständig gelöscht werden.`,
        );
        this.completed.emit();
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Branch „${target.name}“ konnte nicht gelöscht werden.`);
      this.feedback.emit({ title: `Branch „${target.name}“ löschen`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.busy.set(false);
    }
  }
}
