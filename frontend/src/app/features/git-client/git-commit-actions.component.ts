import {
  ChangeDetectionStrategy,
  Component,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZField,
  ZIcon,
  ZInput,
  ZSelect,
  ZToast,
} from 'zenit-ui';
import { ForgeSyncApiService } from '../../core/forge-sync-api.service';
import { GitClientApiService } from '../../core/git-client-api.service';
import { extractError } from '../../core/utils/error.util';
import { resetModeDescription, shortSha } from './git-client-ui.util';
import type { ActionFeedback, ResetMode } from './git-client-ui.util';

@Component({
  selector: 'app-git-commit-actions',
  standalone: true,
  imports: [FormsModule, ZAlert, ZBadge, ZButton, ZCheckbox, ZField, ZIcon, ZInput, ZSelect],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-commit-actions.component.html',
  styleUrl: './git-commit-actions.component.css',
})
export class GitCommitActionsComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly commitSha = input.required<string>();
  readonly mutated = output<void>();

  private readonly gitClient = inject(GitClientApiService);
  private readonly forgeSync = inject(ForgeSyncApiService);
  private readonly toast = inject(ZToast);

  readonly busy = signal<string>('');
  readonly resetMode = signal<ResetMode>('mixed');
  readonly confirmResetOpen = signal<boolean>(false);
  readonly branchFormOpen = signal<boolean>(false);
  readonly branchName = signal<string>('');
  readonly tagFormOpen = signal<boolean>(false);
  readonly tagName = signal<string>('');
  readonly tagMessage = signal<string>('');
  readonly tagAnnotated = signal<boolean>(true);
  readonly tagPush = signal<boolean>(false);
  readonly feedback = signal<ActionFeedback | null>(null);

  readonly shortShaFn = shortSha;
  readonly resetDesc = resetModeDescription;

  constructor() {
    effect(() => {
      this.commitSha();
      untracked(() => {
        this.confirmResetOpen.set(false);
        this.branchFormOpen.set(false);
        this.tagFormOpen.set(false);
        this.feedback.set(null);
      });
    });
  }

  async runCherryPick(): Promise<void> {
    const sha = this.commitSha();
    if (!this.workspaceId() || !sha || this.busy()) return;
    this.busy.set('cherry-pick');
    try {
      const res = await this.gitClient.cherryPick(this.workspaceId(), { layerId: this.layerId() || undefined, sha });
      this.feedback.set({ title: `Cherry-Pick (${shortSha(sha)})`, ok: res.success, output: res.output, error: res.error });
      if (res.success) {
        this.toast.success(`Commit ${shortSha(sha)} erfolgreich per Cherry-Pick übernommen.`);
        this.mutated.emit();
      } else {
        this.toast.error(res.error || 'Cherry-Pick fehlgeschlagen.');
      }
    } catch (err: unknown) {
      const msg = extractError(err, 'Cherry-Pick fehlgeschlagen.');
      this.feedback.set({ title: `Cherry-Pick (${shortSha(sha)})`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.busy.set('');
    }
  }

  async runRevert(): Promise<void> {
    const sha = this.commitSha();
    if (!this.workspaceId() || !sha || this.busy()) return;
    this.busy.set('revert');
    try {
      const res = await this.gitClient.revertCommit(this.workspaceId(), { layerId: this.layerId() || undefined, sha });
      this.feedback.set({ title: `Revert (${shortSha(sha)})`, ok: res.success, output: res.output, error: res.error });
      if (res.success) {
        this.toast.success(`Commit ${shortSha(sha)} erfolgreich zurückgerollt (Revert).`);
        this.mutated.emit();
      } else {
        this.toast.error(res.error || 'Revert fehlgeschlagen.');
      }
    } catch (err: unknown) {
      const msg = extractError(err, 'Revert fehlgeschlagen.');
      this.feedback.set({ title: `Revert (${shortSha(sha)})`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.busy.set('');
    }
  }

  openResetConfirm(): void {
    this.branchFormOpen.set(false);
    this.tagFormOpen.set(false);
    this.confirmResetOpen.set(true);
  }

  async confirmReset(): Promise<void> {
    const sha = this.commitSha();
    const mode = this.resetMode();
    if (!this.workspaceId() || !sha || this.busy()) return;
    this.busy.set('reset');
    try {
      const res = await this.gitClient.resetTo(this.workspaceId(), { layerId: this.layerId() || undefined, target: sha, mode });
      this.confirmResetOpen.set(false);
      this.feedback.set({ title: `Reset --${mode} (${shortSha(sha)})`, ok: res.success, output: res.output, error: res.error });
      if (res.success) {
        this.toast.success(`HEAD per --${mode} auf ${shortSha(sha)} zurückgesetzt.`);
        this.mutated.emit();
      } else {
        this.toast.error(res.error || 'Reset fehlgeschlagen.');
      }
    } catch (err: unknown) {
      const msg = extractError(err, 'Reset fehlgeschlagen.');
      this.feedback.set({ title: `Reset --${mode}`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.busy.set('');
    }
  }

  toggleBranchForm(): void {
    this.confirmResetOpen.set(false);
    this.tagFormOpen.set(false);
    this.branchFormOpen.update((v) => !v);
  }

  async createBranchFromCommit(): Promise<void> {
    const sha = this.commitSha();
    const branch = this.branchName().trim();
    if (!this.workspaceId() || !sha || !branch || this.busy()) return;
    this.busy.set('branch');
    try {
      const res = await this.forgeSync.switchBranch(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        branch,
        create: true,
        startPoint: sha,
      });
      this.feedback.set({ title: `Branch „${branch}“ ab ${shortSha(sha)}`, ok: res.ok, output: res.output, error: res.error });
      if (res.ok) {
        this.branchName.set('');
        this.branchFormOpen.set(false);
        this.toast.success(`Branch „${branch}“ ab ${shortSha(sha)} erstellt und ausgecheckt.`);
        this.mutated.emit();
      } else {
        this.toast.error(res.error || `Branch „${branch}“ konnte nicht erstellt werden.`);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Branch „${branch}“ konnte nicht erstellt werden.`);
      this.feedback.set({ title: `Branch „${branch}“`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.busy.set('');
    }
  }

  toggleTagForm(): void {
    this.confirmResetOpen.set(false);
    this.branchFormOpen.set(false);
    this.tagFormOpen.update((v) => !v);
  }

  async createTagFromCommit(): Promise<void> {
    const sha = this.commitSha();
    const name = this.tagName().trim();
    const message = this.tagMessage().trim();
    if (!this.workspaceId() || !sha || !name || this.busy()) return;
    this.busy.set('tag');
    try {
      const res = await this.forgeSync.createTag(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        tagName: name,
        targetRef: sha,
        message: message || undefined,
        annotated: this.tagAnnotated(),
        push: this.tagPush(),
      });
      this.feedback.set({ title: `Tag „${name}“ ab ${shortSha(sha)}`, ok: res.ok, output: res.output, error: res.error });
      if (res.ok) {
        this.tagName.set('');
        this.tagMessage.set('');
        this.tagFormOpen.set(false);
        this.toast.success(
          res.pushed ? `Tag „${res.tagName}“ erstellt und gepusht.` : `Tag „${res.tagName}“ auf ${shortSha(sha)} erstellt.`,
        );
        this.mutated.emit();
      } else {
        this.toast.error(res.error || `Tag „${name}“ konnte nicht erstellt werden.`);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Tag „${name}“ konnte nicht erstellt werden.`);
      this.feedback.set({ title: `Tag „${name}“`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.busy.set('');
    }
  }
}
