import { ScrollingModule } from '@angular/cdk/scrolling';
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
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
} from 'zenit-ui';
import { GitClientApiService } from '../../core/git-client-api.service';
import type { CommitLogEntry, LocalBranchInfo } from '../../core/git-client.models';
import { extractError } from '../../core/utils/error.util';
import {
  hasActiveLogFilters,
  mergeUniqueCommits,
  parseLogLimit,
  parseRefBadges,
  shortSha,
} from './git-client-ui.util';
import { GitCommitInspectorComponent } from './git-commit-inspector.component';

@Component({
  selector: 'app-git-history-panel',
  standalone: true,
  imports: [
    FormsModule,
    ScrollingModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSelect,
    GitCommitInspectorComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-history-panel.component.html',
  styleUrl: './git-history-panel.component.css',
})
export class GitHistoryPanelComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly mutated = output<void>();

  private readonly gitClient = inject(GitClientApiService);

  readonly logQuery = signal<string>('');
  readonly logFile = signal<string>('');
  readonly logBranch = signal<string>('');
  readonly logAuthor = signal<string>('');
  readonly logLimit = signal<number>(60);
  readonly commits = signal<CommitLogEntry[]>([]);
  readonly branches = signal<LocalBranchInfo[]>([]);
  readonly loadingLog = signal<boolean>(false);
  readonly loadingMore = signal<boolean>(false);
  readonly hasMoreCommits = signal<boolean>(false);
  readonly logError = signal<string>('');
  readonly selectedCommitSha = signal<string>('');

  readonly shortShaFn = shortSha;
  readonly parseRefs = parseRefBadges;

  readonly hasLogFilters = computed<boolean>(() =>
    hasActiveLogFilters({
      query: this.logQuery(),
      file: this.logFile(),
      branch: this.logBranch(),
      author: this.logAuthor(),
      limit: this.logLimit(),
    }),
  );

  private logReqSeq = 0;
  private branchesReqSeq = 0;
  private lastContextKey = '';

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const lid = this.layerId();
      const key = `${wsId}::${lid}`;
      if (key === this.lastContextKey) return;
      this.lastContextKey = key;
      untracked(() => {
        this.selectedCommitSha.set('');
        this.hasMoreCommits.set(false);
        if (!wsId) {
          this.commits.set([]);
          this.branches.set([]);
          return;
        }
        void this.loadLog(wsId, lid);
        void this.loadBranches(wsId, lid);
      });
    });
  }

  trackCommit(_index: number, entry: CommitLogEntry): string {
    return entry.hash;
  }

  onLogBranchChange(branch: string): void {
    this.logBranch.set(branch);
    void this.loadLog();
  }

  onLogLimitChange(limit: number | string): void {
    this.logLimit.set(parseLogLimit(limit));
    void this.loadLog();
  }

  resetLogFilters(): void {
    this.logQuery.set('');
    this.logFile.set('');
    this.logBranch.set('');
    this.logAuthor.set('');
    this.logLimit.set(60);
    void this.loadLog();
  }

  onCommitMutated(): void {
    this.mutated.emit();
    void this.loadLog();
    void this.loadBranches();
  }

  async loadLog(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.logReqSeq;
    const limit = this.logLimit();
    this.loadingLog.set(true);
    this.loadingMore.set(false);
    this.logError.set('');
    try {
      const res = await this.gitClient.getLog(wsId, {
        layerId: lid || undefined,
        q: this.logQuery().trim() || undefined,
        branch: this.logBranch() || undefined,
        author: this.logAuthor().trim() || undefined,
        file: this.logFile().trim() || undefined,
        limit,
        skip: 0,
      });
      if (seq !== this.logReqSeq) return;
      const batch = res.commits ?? [];
      this.commits.set(batch);
      this.hasMoreCommits.set(batch.length >= limit);
    } catch (err: unknown) {
      if (seq !== this.logReqSeq) return;
      this.logError.set(extractError(err, 'Commit-Historie konnte nicht geladen werden.'));
      this.hasMoreCommits.set(false);
    } finally {
      if (seq === this.logReqSeq) this.loadingLog.set(false);
    }
  }

  async loadMoreLog(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.loadingLog() || this.loadingMore()) return;
    const seq = ++this.logReqSeq;
    const limit = this.logLimit();
    const skip = this.commits().length;
    this.loadingMore.set(true);
    this.logError.set('');
    try {
      const res = await this.gitClient.getLog(wsId, {
        layerId: this.layerId() || undefined,
        q: this.logQuery().trim() || undefined,
        branch: this.logBranch() || undefined,
        author: this.logAuthor().trim() || undefined,
        file: this.logFile().trim() || undefined,
        limit,
        skip,
      });
      if (seq !== this.logReqSeq) return;
      const batch = res.commits ?? [];
      if (batch.length > 0) {
        this.commits.update((prev) => mergeUniqueCommits(prev, batch));
      }
      this.hasMoreCommits.set(batch.length >= limit);
    } catch (err: unknown) {
      if (seq !== this.logReqSeq) return;
      this.logError.set(extractError(err, 'Weitere Commits konnten nicht geladen werden.'));
    } finally {
      if (seq === this.logReqSeq) this.loadingMore.set(false);
    }
  }

  private async loadBranches(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.branchesReqSeq;
    try {
      const res = await this.gitClient.listBranches(wsId, lid || undefined);
      if (seq !== this.branchesReqSeq) return;
      this.branches.set(res.branches ?? []);
    } catch {
      if (seq === this.branchesReqSeq) this.branches.set([]);
    }
  }
}
