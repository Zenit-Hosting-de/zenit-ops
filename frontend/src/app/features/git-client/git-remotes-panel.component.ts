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
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { GitClientApiService } from '../../core/git-client-api.service';
import type { RemoteEntry, SubmoduleEntry } from '../../core/git-client.models';
import { extractError } from '../../core/utils/error.util';
import type { ActionFeedback } from './git-client-ui.util';
import {
  shortSha,
  submoduleStatusBadge,
  submoduleStatusLabel,
} from './git-client-ui.util';

@Component({
  selector: 'app-git-remotes-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-remotes-panel.component.html',
  styleUrl: './git-remotes-panel.component.css',
})
export class GitRemotesPanelComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly mutated = output<void>();

  private readonly gitClient = inject(GitClientApiService);
  private readonly toast = inject(ZToast);

  readonly remotes = signal<RemoteEntry[]>([]);
  readonly loadingRemotes = signal<boolean>(false);
  readonly remotesError = signal<string>('');
  readonly remoteName = signal<string>('');
  readonly remoteUrl = signal<string>('');
  readonly remoteUpdateMode = signal<boolean>(false);
  readonly savingRemote = signal<boolean>(false);
  readonly confirmDeleteRemoteName = signal<string>('');
  readonly deletingRemoteName = signal<string>('');

  readonly submodules = signal<SubmoduleEntry[]>([]);
  readonly loadingSubmodules = signal<boolean>(false);
  readonly submodulesError = signal<string>('');
  readonly updatingSubmodules = signal<boolean>(false);
  readonly submoduleFeedback = signal<ActionFeedback | null>(null);

  readonly shortShaFn = shortSha;
  readonly subBadgeFn = submoduleStatusBadge;
  readonly subLabelFn = submoduleStatusLabel;

  private remotesSeq = 0;
  private subSeq = 0;
  private lastContextKey = '';

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const lid = this.layerId();
      const key = `${wsId}::${lid}`;
      if (key === this.lastContextKey) return;
      this.lastContextKey = key;
      untracked(() => {
        this.confirmDeleteRemoteName.set('');
        this.submoduleFeedback.set(null);
        if (wsId) {
          void this.loadRemotes(wsId, lid);
          void this.loadSubmodules(wsId, lid);
        } else {
          this.remotes.set([]);
          this.submodules.set([]);
        }
      });
    });
  }

  async loadRemotes(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.remotesSeq;
    this.loadingRemotes.set(true);
    this.remotesError.set('');
    try {
      const res = await this.gitClient.listRemotes(wsId, lid || undefined);
      if (seq !== this.remotesSeq) return;
      this.remotes.set(res.remotes ?? []);
    } catch (err: unknown) {
      if (seq !== this.remotesSeq) return;
      this.remotesError.set(extractError(err, 'Remotes konnten nicht geladen werden.'));
    } finally {
      if (seq === this.remotesSeq) this.loadingRemotes.set(false);
    }
  }

  onRemoteNameChange(name: string): void {
    this.remoteName.set(name);
    if (this.remotes().some((r) => r.name === name.trim())) {
      this.remoteUpdateMode.set(true);
    }
  }

  editRemote(rem: RemoteEntry): void {
    this.remoteName.set(rem.name);
    this.remoteUrl.set(rem.fetchUrl || rem.pushUrl || '');
    this.remoteUpdateMode.set(true);
  }

  resetRemoteForm(): void {
    this.remoteName.set('');
    this.remoteUrl.set('');
    this.remoteUpdateMode.set(false);
  }

  async runSaveRemote(): Promise<void> {
    const name = this.remoteName().trim();
    const url = this.remoteUrl().trim();
    if (!this.workspaceId() || !name || !url || this.savingRemote()) return;
    const update = this.remoteUpdateMode() || this.remotes().some((r) => r.name === name);
    this.savingRemote.set(true);
    try {
      const res = await this.gitClient.saveRemote(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        name,
        url,
        update,
      });
      if (res.success) {
        this.resetRemoteForm();
        this.toast.success(
          update ? `Remote „${name}“ erfolgreich aktualisiert.` : `Remote „${name}“ erfolgreich hinzugefügt.`,
        );
        this.mutated.emit();
        await this.loadRemotes();
      } else {
        this.toast.error(res.error || `Remote „${name}“ konnte nicht gespeichert werden.`);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Remote „${name}“ konnte nicht gespeichert werden.`));
    } finally {
      this.savingRemote.set(false);
    }
  }

  async confirmDeleteRemote(name: string): Promise<void> {
    if (!this.workspaceId() || !name || this.deletingRemoteName()) return;
    this.deletingRemoteName.set(name);
    try {
      const res = await this.gitClient.deleteRemote(this.workspaceId(), name, this.layerId() || undefined);
      if (res.success) {
        this.confirmDeleteRemoteName.set('');
        this.toast.success(`Remote „${name}“ entfernt.`);
        this.mutated.emit();
        await this.loadRemotes();
      } else {
        this.toast.error(res.error || `Remote „${name}“ konnte nicht entfernt werden.`);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Remote „${name}“ konnte nicht entfernt werden.`));
    } finally {
      this.deletingRemoteName.set('');
    }
  }

  async loadSubmodules(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.subSeq;
    this.loadingSubmodules.set(true);
    this.submodulesError.set('');
    try {
      const res = await this.gitClient.listSubmodules(wsId, lid || undefined);
      if (seq !== this.subSeq) return;
      this.submodules.set(res.submodules ?? []);
    } catch (err: unknown) {
      if (seq !== this.subSeq) return;
      this.submodulesError.set(extractError(err, 'Submodules konnten nicht geladen werden.'));
    } finally {
      if (seq === this.subSeq) this.loadingSubmodules.set(false);
    }
  }

  async runUpdateSubmodules(): Promise<void> {
    if (!this.workspaceId() || this.updatingSubmodules()) return;
    this.updatingSubmodules.set(true);
    try {
      const res = await this.gitClient.updateSubmodules(this.workspaceId(), this.layerId() || undefined);
      this.submoduleFeedback.set({
        title: 'Submodules aktualisieren (--init --recursive)',
        ok: res.success,
        output: res.output,
        error: res.error,
      });
      if (res.success) {
        this.toast.success('Submodules erfolgreich aktualisiert.');
        this.mutated.emit();
        await this.loadSubmodules();
      } else {
        this.toast.error(res.error || 'Submodule-Update fehlgeschlagen.');
      }
    } catch (err: unknown) {
      const msg = extractError(err, 'Submodule-Update fehlgeschlagen.');
      this.submoduleFeedback.set({ title: 'Submodules aktualisieren', ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.updatingSubmodules.set(false);
    }
  }
}
