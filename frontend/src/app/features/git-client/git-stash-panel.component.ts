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
import type { StashEntry } from '../../core/git-client.models';
import { extractError } from '../../core/utils/error.util';
import type { ActionFeedback } from './git-client-ui.util';
import { GitDiffViewerComponent } from './git-diff-viewer.component';

@Component({
  selector: 'app-git-stash-panel',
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
    GitDiffViewerComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-stash-panel.component.html',
  styleUrl: './git-stash-panel.component.css',
})
export class GitStashPanelComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly mutated = output<void>();

  private readonly gitClient = inject(GitClientApiService);
  private readonly toast = inject(ZToast);

  readonly stashes = signal<StashEntry[]>([]);
  readonly loadingStashes = signal<boolean>(false);
  readonly stashesError = signal<string>('');
  readonly stashMessage = signal<string>('');
  readonly stashIncludeUntracked = signal<boolean>(false);
  readonly stashKeepIndex = signal<boolean>(false);
  readonly creatingStash = signal<boolean>(false);
  readonly stashActionKey = signal<string>('');
  readonly confirmDropStashRef = signal<string>('');
  readonly stashFeedback = signal<ActionFeedback | null>(null);

  readonly selectedStashRef = signal<string>('');
  readonly stashDiffText = signal<string>('');
  readonly loadingStashDiff = signal<boolean>(false);
  readonly stashDiffError = signal<string>('');

  private reqSeq = 0;
  private diffSeq = 0;
  private lastContextKey = '';

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const lid = this.layerId();
      const key = `${wsId}::${lid}`;
      if (key === this.lastContextKey) return;
      this.lastContextKey = key;
      untracked(() => {
        this.confirmDropStashRef.set('');
        this.closeStashDiff();
        this.stashFeedback.set(null);
        if (wsId) void this.loadStashes(wsId, lid);
        else this.stashes.set([]);
      });
    });
  }

  async loadStashes(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.reqSeq;
    this.loadingStashes.set(true);
    this.stashesError.set('');
    try {
      const res = await this.gitClient.listStashes(wsId, lid || undefined);
      if (seq !== this.reqSeq) return;
      this.stashes.set(res.stashes ?? []);
    } catch (err: unknown) {
      if (seq !== this.reqSeq) return;
      this.stashesError.set(extractError(err, 'Stashes konnten nicht geladen werden.'));
    } finally {
      if (seq === this.reqSeq) this.loadingStashes.set(false);
    }
  }

  async runCreateStash(): Promise<void> {
    if (!this.workspaceId() || this.creatingStash()) return;
    this.creatingStash.set(true);
    try {
      const res = await this.gitClient.createStash(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        message: this.stashMessage().trim() || undefined,
        includeUntracked: this.stashIncludeUntracked(),
        keepIndex: this.stashKeepIndex(),
      });
      this.stashFeedback.set({ title: 'Stash erstellen', ok: res.success, output: res.output, error: res.error });
      if (res.success) {
        this.stashMessage.set('');
        this.toast.success('Änderungen erfolgreich im Stash gespeichert.');
        this.mutated.emit();
        await this.loadStashes();
      } else {
        this.toast.error(res.error || 'Stash konnte nicht erstellt werden.');
      }
    } catch (err: unknown) {
      const msg = extractError(err, 'Stash konnte nicht erstellt werden.');
      this.stashFeedback.set({ title: 'Stash erstellen', ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.creatingStash.set(false);
    }
  }

  async viewStashDiff(ref: string): Promise<void> {
    if (!this.workspaceId() || !ref) return;
    this.selectedStashRef.set(ref);
    const seq = ++this.diffSeq;
    this.loadingStashDiff.set(true);
    this.stashDiffError.set('');
    try {
      const res = await this.gitClient.getStashDiff(this.workspaceId(), ref, this.layerId() || undefined);
      if (seq !== this.diffSeq) return;
      this.stashDiffText.set(res.diff ?? '');
    } catch (err: unknown) {
      if (seq !== this.diffSeq) return;
      this.stashDiffText.set('');
      this.stashDiffError.set(extractError(err, 'Stash-Diff konnte nicht geladen werden.'));
    } finally {
      if (seq === this.diffSeq) this.loadingStashDiff.set(false);
    }
  }

  closeStashDiff(): void {
    this.selectedStashRef.set('');
    this.stashDiffText.set('');
    this.stashDiffError.set('');
  }

  async runStashAction(ref: string, action: 'apply' | 'pop' | 'drop'): Promise<void> {
    if (!this.workspaceId() || this.stashActionKey()) return;
    this.stashActionKey.set(`${action}:${ref}`);
    try {
      const res = await this.gitClient.stashAction(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        ref,
        action,
      });
      const label = action === 'apply' ? 'Apply' : action === 'pop' ? 'Pop' : 'Drop';
      this.stashFeedback.set({ title: `Stash ${label} (${ref})`, ok: res.success, output: res.output, error: res.error });
      if (res.success) {
        if (action === 'drop') this.confirmDropStashRef.set('');
        if ((action === 'drop' || action === 'pop') && this.selectedStashRef() === ref) {
          this.closeStashDiff();
        }
        this.toast.success(`Stash ${ref}: ${label} erfolgreich ausgeführt.`);
        this.mutated.emit();
        await this.loadStashes();
      } else {
        this.toast.error(res.error || `Stash-${label} fehlgeschlagen.`);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Stash-Aktion (${action}) fehlgeschlagen.`);
      this.stashFeedback.set({ title: `Stash ${action} (${ref})`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.stashActionKey.set('');
    }
  }
}
