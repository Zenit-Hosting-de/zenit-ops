import { ChangeDetectionStrategy, Component, effect, inject, input, output, signal, untracked } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZButton, ZCheckbox, ZField, ZIcon, ZInput, ZSelect, ZToast } from 'zenit-ui';
import { ForgeInstance } from '../../core/forge.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import { LocalBranchInfo } from '../../core/git-client.models';
import { extractError } from '../../core/utils/error.util';
import { ActionFeedback, extractRemoteName, stripRemotePrefix } from './git-ui.utils';

@Component({
  selector: 'app-git-branch-dialogs',
  standalone: true,
  imports: [FormsModule, ZButton, ZCheckbox, ZField, ZIcon, ZInput, ZSelect],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gbd-box {
      display: grid; gap: var(--space-3); padding: var(--space-3);
      background: var(--surface-raised); border: 1px solid var(--border); border-radius: var(--radius-sm);
    }
    .gbd-box--danger { background: var(--danger-subtle); border-color: var(--danger); }
    .gbd-form-grid { display: grid; gap: var(--space-3); grid-template-columns: repeat(auto-fit, minmax(210px, 1fr)); align-items: end; }
    .gbd-row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
    .gbd-hint { margin: 0; color: var(--text-muted); }
  `,
  template: `
    @if (renamingBranch(); as oldName) {
      <form class="gbd-box" (ngSubmit)="submitRename()">
        <span class="title-sm">Branch „{{ oldName }}“ umbenennen</span>
        <div class="gbd-form-grid">
          <z-field label="Neuer Branch-Name" for="gbd-rename-input">
            <input
              zInput
              id="gbd-rename-input"
              name="renameBranchTarget"
              type="text"
              [ngModel]="renameTarget()"
              (ngModelChange)="renameTarget.set($event)"
            />
          </z-field>
          <div class="gbd-row">
            <button
              zBtn="primary"
              size="sm"
              type="submit"
              [loading]="busy()"
              [disabled]="!renameTarget().trim() || renameTarget().trim() === oldName || busy()"
            >
              <z-icon name="check" size="sm" />
              Umbenennen speichern
            </button>
            <button zBtn="ghost" size="sm" type="button" (click)="cancelRename.emit()">Abbrechen</button>
          </div>
        </div>
      </form>
    }

    @if (deletingBranch(); as delBranch) {
      <div class="gbd-box gbd-box--danger" role="alertdialog" aria-label="Branch löschen">
        <span class="title-sm">Branch „{{ delBranch.name }}“ löschen</span>
        <p class="body-sm gbd-hint">
          Lokaler Branch wird entfernt. Mit aktivierter Remote-Option wird der Branch zusätzlich per Forge-Token auf dem Remote gelöscht.
        </p>
        <div class="gbd-row">
          <z-checkbox [checked]="deleteForce()" (checkedChange)="deleteForce.set($event)">Force löschen (-D)</z-checkbox>
          <z-checkbox [checked]="deleteRemote()" (checkedChange)="deleteRemote.set($event)">
            Auch auf Remote löschen (Token)
          </z-checkbox>
          @if (deleteRemote()) {
            <z-checkbox [checked]="useTokenHttps()" (checkedChange)="useTokenHttps.set($event)">
              Token-Auth über HTTPS erzwingen
            </z-checkbox>
          }
        </div>
        @if (deleteRemote() && instances().length > 0) {
          <div class="gbd-form-grid">
            <z-field label="Forge-Instanz (Override)" for="gbd-del-inst">
              <z-select>
                <select
                  id="gbd-del-inst"
                  name="selectedInstanceIdBranch"
                  [ngModel]="selectedInstanceId()"
                  (ngModelChange)="selectedInstanceId.set($event)"
                >
                  <option value="">Automatisch erkannt</option>
                  @for (inst of instances(); track inst.id) {
                    <option [value]="inst.id">{{ inst.name }} ({{ inst.provider }})</option>
                  }
                </select>
              </z-select>
            </z-field>
          </div>
        }
        <div class="gbd-row">
          <button zBtn="danger" size="sm" type="button" [loading]="busy()" (click)="confirmDelete()">
            <z-icon name="delete" size="sm" />
            Branch endgültig löschen
          </button>
          <button zBtn="ghost" size="sm" type="button" [disabled]="busy()" (click)="cancelDelete.emit()">
            Abbrechen
          </button>
        </div>
      </div>
    }
  `,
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
      const overallOk = (res.local?.success ?? true) && (res.remote ? res.remote.ok : true);
      const outputs = [res.local?.output, res.remote?.output].filter(Boolean).join('\n');
      const errors = [res.local?.error, res.remote?.error].filter(Boolean).join('\n');
      this.feedback.emit({
        title: `Branch „${target.name}“ löschen`,
        ok: overallOk,
        output: outputs || undefined,
        error: errors || undefined,
      });
      if (overallOk) {
        this.toast.success(
          deletedRemote
            ? `Branch „${branchName}“ lokal und auf Remote gelöscht.`
            : `Branch „${branchName}“ gelöscht.`,
        );
        this.cancelDelete.emit();
        this.completed.emit();
      } else {
        this.toast.error(errors || `Branch „${target.name}“ konnte nicht vollständig gelöscht werden.`);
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
