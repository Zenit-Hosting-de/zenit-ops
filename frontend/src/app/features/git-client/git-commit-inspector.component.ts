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
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { GitClientApiService } from '../../core/git-client-api.service';
import type { CommitDetail } from '../../core/git-client.models';
import { extractError } from '../../core/utils/error.util';
import {
  fileStatusBadge,
  parseRefBadges,
  shortSha,
  sumCommitFileStats,
} from './git-client-ui.util';
import { GitCommitActionsComponent } from './git-commit-actions.component';
import { GitDiffViewerComponent } from './git-diff-viewer.component';

@Component({
  selector: 'app-git-commit-inspector',
  standalone: true,
  imports: [
    ZAlert,
    ZBadge,
    ZButton,
    ZIcon,
    ZPanel,
    ZPanelActions,
    ZTable,
    ZTableContainer,
    GitCommitActionsComponent,
    GitDiffViewerComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-commit-inspector.component.html',
  styleUrl: './git-commit-inspector.component.css',
})
export class GitCommitInspectorComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly commitSha = input<string>('');

  readonly closed = output<void>();
  readonly selectCommit = output<string>();
  readonly mutated = output<void>();

  private readonly gitClient = inject(GitClientApiService);
  private readonly toast = inject(ZToast);

  readonly detail = signal<CommitDetail | null>(null);
  readonly loading = signal<boolean>(false);
  readonly detailError = signal<string>('');

  readonly snapshotPath = signal<string>('');
  readonly snapshotContent = signal<string>('');
  readonly snapshotError = signal<string>('');
  readonly loadingFilePath = signal<string>('');

  readonly shortShaFn = shortSha;
  readonly parseRefs = parseRefBadges;
  readonly statusBadgeFn = fileStatusBadge;

  private readonly fileStats = computed(() => sumCommitFileStats(this.detail()?.files));
  readonly totalAdditions = computed<number>(() => this.fileStats().additions);
  readonly totalDeletions = computed<number>(() => this.fileStats().deletions);

  private reqSeq = 0;
  private snapshotSeq = 0;

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const lid = this.layerId();
      const sha = this.commitSha();
      untracked(() => {
        this.closeFileSnapshot();
        if (!wsId || !sha) {
          this.detail.set(null);
          this.detailError.set('');
          return;
        }
        void this.loadDetail(wsId, sha, lid);
      });
    });
  }

  async toggleFileSnapshot(sha: string, path: string): Promise<void> {
    if (this.snapshotPath() === path) {
      this.closeFileSnapshot();
      return;
    }
    const wsId = this.workspaceId();
    if (!wsId) return;
    const seq = ++this.snapshotSeq;
    this.snapshotPath.set(path);
    this.loadingFilePath.set(path);
    this.snapshotError.set('');
    this.snapshotContent.set('');
    try {
      const res = await this.gitClient.fileAtCommit(wsId, sha, path, this.layerId() || undefined);
      if (seq !== this.snapshotSeq) return;
      this.snapshotContent.set(res.content ?? '');
    } catch (err: unknown) {
      if (seq !== this.snapshotSeq) return;
      this.snapshotError.set(extractError(err, 'Datei-Stand konnte nicht abgerufen werden.'));
    } finally {
      if (seq === this.snapshotSeq) this.loadingFilePath.set('');
    }
  }

  closeFileSnapshot(): void {
    this.snapshotSeq++;
    this.snapshotPath.set('');
    this.snapshotContent.set('');
    this.snapshotError.set('');
    this.loadingFilePath.set('');
  }

  private async loadDetail(wsId: string, sha: string, lid: string): Promise<void> {
    const seq = ++this.reqSeq;
    this.loading.set(true);
    this.detailError.set('');
    try {
      const d = await this.gitClient.getCommitDetail(wsId, sha, lid || undefined);
      if (seq !== this.reqSeq) return;
      this.detail.set(d);
    } catch (err: unknown) {
      if (seq !== this.reqSeq) return;
      this.detail.set(null);
      this.detailError.set(extractError(err, 'Commit-Details konnten nicht geladen werden.'));
    } finally {
      if (seq === this.reqSeq) this.loading.set(false);
    }
  }

  async copySha(sha: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(sha);
      this.toast.success(`SHA ${shortSha(sha)} in die Zwischenablage kopiert.`);
    } catch {
      this.toast.warning('Zwischenablage nicht verfügbar.');
    }
  }
}
