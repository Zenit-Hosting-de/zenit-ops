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
import { ActionFeedback, ResetMode, resetModeDescription, shortSha } from './git-ui.utils';

@Component({
  selector: 'app-git-commit-actions',
  standalone: true,
  imports: [FormsModule, ZAlert, ZBadge, ZButton, ZCheckbox, ZField, ZIcon, ZInput, ZSelect],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gca-stack { display: grid; gap: var(--space-3); min-width: 0; }
    .gca-row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
    .gca-action-bar {
      display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2);
      padding: var(--space-3); background: var(--surface-raised); border: 1px solid var(--border); border-radius: var(--radius-sm);
    }
    .gca-inline-box {
      display: grid; gap: var(--space-3); padding: var(--space-3);
      background: var(--surface-raised); border: 1px solid var(--border); border-radius: var(--radius-sm);
    }
    .gca-inline-box--danger { background: var(--danger-subtle); border-color: var(--danger); }
    .gca-inline-box--warning { background: var(--warning-subtle); border-color: var(--warning); }
    .gca-form-grid { display: grid; gap: var(--space-3); grid-template-columns: repeat(auto-fit, minmax(210px, 1fr)); align-items: end; }
    .gca-output-box {
      display: grid; gap: var(--space-2); padding: var(--space-3);
      background: var(--surface-raised); border: 1px solid var(--border); border-radius: var(--radius-sm);
    }
    .gca-output-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-2); }
    .gca-output-pre {
      margin: 0; padding: var(--space-3); background: var(--bg); border: 1px solid var(--border);
      border-radius: var(--radius-sm); white-space: pre-wrap; word-break: break-word; overflow: auto;
      max-height: calc(var(--space-9) * 3); color: var(--text);
    }
    .gca-hint { margin: 0; color: var(--text-muted); }
  `,
  template: `
    <div class="gca-stack">
      <div class="gca-action-bar" role="region" aria-label="Commit-Aktionen">
        <button zBtn="secondary" size="sm" type="button" [loading]="busy() === 'cherry-pick'" [disabled]="!!busy()" (click)="runCherryPick()">
          <z-icon name="call_split" size="sm" />
          Cherry-Pick
        </button>

        <button zBtn="secondary" size="sm" type="button" [loading]="busy() === 'revert'" [disabled]="!!busy()" (click)="runRevert()">
          <z-icon name="undo" size="sm" />
          Revert
        </button>

        <button zBtn="secondary" size="sm" type="button" [disabled]="!!busy()" (click)="toggleBranchForm()">
          <z-icon name="account_tree" size="sm" />
          Branch ab Commit
        </button>

        <button zBtn="secondary" size="sm" type="button" [disabled]="!!busy()" (click)="toggleTagForm()">
          <z-icon name="local_offer" size="sm" />
          Tag ab Commit
        </button>

        <div class="gca-row">
          <z-select>
            <select aria-label="Reset-Modus" name="resetMode" [ngModel]="resetMode()" (ngModelChange)="resetMode.set($event)">
              <option value="soft">Reset: soft</option>
              <option value="mixed">Reset: mixed</option>
              <option value="hard">Reset: hard</option>
            </select>
          </z-select>
          <button zBtn="danger" size="sm" type="button" [disabled]="!!busy()" (click)="openResetConfirm()">
            <z-icon name="restore" size="sm" />
            Reset ausführen
          </button>
        </div>
      </div>

      @if (confirmResetOpen()) {
        <div
          class="gca-inline-box"
          [class.gca-inline-box--danger]="resetMode() === 'hard'"
          [class.gca-inline-box--warning]="resetMode() !== 'hard'"
          role="alertdialog"
          aria-label="Reset bestätigen"
        >
          <span class="title-sm">Reset (--{{ resetMode() }}) auf {{ shortShaFn(commitSha()) }} bestätigen</span>
          <p class="body-sm gca-hint">{{ resetDesc(resetMode()) }}</p>
          <div class="gca-row">
            <button zBtn="danger" size="sm" type="button" [loading]="busy() === 'reset'" (click)="confirmReset()">
              <z-icon name="restore" size="sm" />
              Reset (--{{ resetMode() }}) jetzt ausführen
            </button>
            <button zBtn="ghost" size="sm" type="button" [disabled]="busy() === 'reset'" (click)="confirmResetOpen.set(false)">
              Abbrechen
            </button>
          </div>
        </div>
      }

      @if (branchFormOpen()) {
        <form class="gca-inline-box" (ngSubmit)="createBranchFromCommit()">
          <span class="title-sm">Neuen Branch ab Commit {{ shortShaFn(commitSha()) }} erstellen</span>
          <div class="gca-form-grid">
            <z-field label="Branch-Name" for="gca-branch-name">
              <input
                zInput
                id="gca-branch-name"
                name="commitBranchName"
                type="text"
                placeholder="z. B. hotfix/from-commit"
                [ngModel]="branchName()"
                (ngModelChange)="branchName.set($event)"
              />
            </z-field>
            <div class="gca-row">
              <button zBtn="primary" size="sm" type="submit" [loading]="busy() === 'branch'" [disabled]="!branchName().trim() || !!busy()">
                <z-icon name="add" size="sm" />
                Branch erstellen &amp; wechseln
              </button>
              <button zBtn="ghost" size="sm" type="button" (click)="branchFormOpen.set(false)">Abbrechen</button>
            </div>
          </div>
        </form>
      }

      @if (tagFormOpen()) {
        <form class="gca-inline-box" (ngSubmit)="createTagFromCommit()">
          <span class="title-sm">Tag ab Commit {{ shortShaFn(commitSha()) }} erstellen</span>
          <div class="gca-form-grid">
            <z-field label="Tag-Name" for="gca-tag-name">
              <input
                zInput
                id="gca-tag-name"
                name="commitTagName"
                type="text"
                placeholder="z. B. v1.2.3"
                [ngModel]="tagName()"
                (ngModelChange)="tagName.set($event)"
              />
            </z-field>
            <z-field label="Tag-Nachricht (optional)" for="gca-tag-msg">
              <input
                zInput
                id="gca-tag-msg"
                name="commitTagMessage"
                type="text"
                placeholder="Release-Hinweis"
                [ngModel]="tagMessage()"
                (ngModelChange)="tagMessage.set($event)"
              />
            </z-field>
          </div>
          <div class="gca-row">
            <z-checkbox [checked]="tagAnnotated()" (checkedChange)="tagAnnotated.set($event)">Annotated Tag (-a)</z-checkbox>
            <z-checkbox [checked]="tagPush()" (checkedChange)="tagPush.set($event)">Direkt zum Remote pushen</z-checkbox>
          </div>
          <div class="gca-row">
            <button zBtn="primary" size="sm" type="submit" [loading]="busy() === 'tag'" [disabled]="!tagName().trim() || !!busy()">
              <z-icon name="local_offer" size="sm" />
              Tag erstellen
            </button>
            <button zBtn="ghost" size="sm" type="button" (click)="tagFormOpen.set(false)">Abbrechen</button>
          </div>
        </form>
      }

      @if (feedback(); as fb) {
        <div class="gca-output-box" role="region" aria-label="Aktionsausgabe">
          <div class="gca-output-head">
            <div class="z-cluster">
              <z-icon name="terminal" size="sm" />
              <span class="title-sm">{{ fb.title }}</span>
              <z-badge [status]="fb.ok ? 'success' : 'danger'" [dot]="true">
                {{ fb.ok ? 'Erfolgreich' : 'Fehlgeschlagen' }}
              </z-badge>
            </div>
            <button zBtn="ghost" size="sm" type="button" (click)="feedback.set(null)">
              <z-icon name="close" size="sm" />
              Schließen
            </button>
          </div>
          @if (fb.error) {
            <z-alert status="danger" title="Fehler" icon="error">{{ fb.error }}</z-alert>
          }
          @if (fb.output) {
            <pre class="gca-output-pre mono-sm">{{ fb.output }}</pre>
          }
        </div>
      }
    </div>
  `,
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
