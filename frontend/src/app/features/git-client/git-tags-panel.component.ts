import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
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
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ForgeSyncApiService } from '../../core/forge-sync-api.service';
import type { GitSyncStatus } from '../../core/forge-sync.models';
import type { ForgeInstance } from '../../core/forge.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import { extractError } from '../../core/utils/error.util';
import type { ActionFeedback } from './git-client-ui.util';
import { combineDeleteFeedback } from './git-client-ui.util';

@Component({
  selector: 'app-git-tags-panel',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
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
    ZSelect,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-tags-panel.component.html',
  styleUrl: './git-tags-panel.component.css',
})
export class GitTagsPanelComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly instances = input<ForgeInstance[]>([]);
  readonly mutated = output<void>();

  private readonly gitClient = inject(GitClientApiService);
  private readonly forgeSync = inject(ForgeSyncApiService);
  private readonly toast = inject(ZToast);

  readonly selectedInstanceId = signal<string>('');
  readonly useTokenHttps = signal<boolean>(false);

  readonly syncStatus = signal<GitSyncStatus | null>(null);
  readonly loadingSyncStatus = signal<boolean>(false);
  readonly syncStatusError = signal<string>('');

  readonly tagName = signal<string>('');
  readonly tagTargetRef = signal<string>('');
  readonly tagMessage = signal<string>('');
  readonly tagAnnotated = signal<boolean>(true);
  readonly tagPush = signal<boolean>(true);
  readonly creatingTag = signal<boolean>(false);

  readonly deletingTagName = signal<string>('');
  readonly deleteTagRemote = signal<boolean>(false);
  readonly deleteTagRemoteName = signal<string>('origin');
  readonly deletingTagBusy = signal<boolean>(false);
  readonly tagFeedback = signal<ActionFeedback | null>(null);

  readonly localTags = computed<string[]>(() => this.syncStatus()?.localTags ?? []);

  private reqSeq = 0;
  private lastContextKey = '';

  constructor() {
    effect(() => {
      const list = this.instances();
      untracked(() => {
        const selected = this.selectedInstanceId();
        if (selected && !list.some((inst) => inst.id === selected)) {
          this.selectedInstanceId.set('');
        }
      });
    });

    effect(() => {
      const wsId = this.workspaceId();
      const lid = this.layerId();
      const key = `${wsId}::${lid}`;
      if (key === this.lastContextKey) return;
      this.lastContextKey = key;
      untracked(() => {
        this.deletingTagName.set('');
        this.tagFeedback.set(null);
        if (wsId) void this.loadSyncStatus(wsId, lid);
        else this.syncStatus.set(null);
      });
    });
  }

  async loadSyncStatus(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.reqSeq;
    this.loadingSyncStatus.set(true);
    this.syncStatusError.set('');
    try {
      const status = await this.forgeSync.getSyncStatus(wsId, {
        layerId: lid || undefined,
        instanceId: this.selectedInstanceId() || undefined,
      });
      if (seq !== this.reqSeq) return;
      this.syncStatus.set(status);
    } catch (err: unknown) {
      if (seq !== this.reqSeq) return;
      this.syncStatusError.set(extractError(err, 'Tag-Status konnte nicht geladen werden.'));
    } finally {
      if (seq === this.reqSeq) this.loadingSyncStatus.set(false);
    }
  }

  async runCreateTag(): Promise<void> {
    const name = this.tagName().trim();
    const targetRef = this.tagTargetRef().trim();
    const message = this.tagMessage().trim();
    if (!this.workspaceId() || !name || this.creatingTag()) return;
    this.creatingTag.set(true);
    try {
      const res = await this.forgeSync.createTag(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        tagName: name,
        targetRef: targetRef || undefined,
        message: message || undefined,
        annotated: this.tagAnnotated(),
        push: this.tagPush(),
        useTokenHttps: this.useTokenHttps(),
      });
      this.tagFeedback.set({ title: `Tag „${name}“ erstellen`, ok: res.ok, output: res.output, error: res.error });
      if (res.ok) {
        this.tagName.set('');
        this.tagTargetRef.set('');
        this.tagMessage.set('');
        this.toast.success(
          res.pushed ? `Tag „${res.tagName}“ erstellt und zum Remote gepusht.` : `Tag „${res.tagName}“ lokal erstellt.`,
        );
        this.mutated.emit();
        await this.loadSyncStatus();
      } else {
        this.toast.error(res.error || `Tag „${name}“ konnte nicht erstellt werden.`);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Tag „${name}“ konnte nicht erstellt werden.`);
      this.tagFeedback.set({ title: `Tag „${name}“ erstellen`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.creatingTag.set(false);
    }
  }

  startDeleteTag(tag: string): void {
    this.deletingTagName.set(tag);
    this.deleteTagRemote.set(false);
    this.deleteTagRemoteName.set(this.syncStatus()?.remoteName || 'origin');
  }

  cancelDeleteTag(): void {
    this.deletingTagName.set('');
    this.deleteTagRemote.set(false);
  }

  async confirmDeleteTag(tag: string): Promise<void> {
    if (!this.workspaceId() || !tag || this.deletingTagBusy()) return;
    this.deletingTagBusy.set(true);
    try {
      const res = await this.gitClient.deleteTag(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        tagName: tag,
        deleteRemote: this.deleteTagRemote(),
        remote: this.deleteTagRemoteName().trim() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        useTokenHttps: this.useTokenHttps(),
      });
      const feedback: ActionFeedback = {
        ...combineDeleteFeedback(tag, res),
        title: `Tag „${tag}“ löschen`,
      };
      this.tagFeedback.set(feedback);

      if (feedback.ok) {
        const deletedRemote = this.deleteTagRemote();
        this.cancelDeleteTag();
        this.toast.success(
          deletedRemote ? `Tag „${tag}“ lokal und auf Remote gelöscht.` : `Tag „${tag}“ lokal gelöscht.`,
        );
        this.mutated.emit();
      } else {
        this.toast.error(feedback.error || `Tag „${tag}“ konnte nicht vollständig gelöscht werden.`);
      }
      await this.loadSyncStatus();
    } catch (err: unknown) {
      const msg = extractError(err, `Tag „${tag}“ konnte nicht gelöscht werden.`);
      this.tagFeedback.set({ title: `Tag „${tag}“ löschen`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.deletingTagBusy.set(false);
    }
  }
}
