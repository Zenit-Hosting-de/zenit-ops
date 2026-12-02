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
import { CommitLogEntry, LocalBranchInfo } from '../../core/git-client.models';
import { extractError } from '../../core/utils/error.util';
import { GitCommitInspectorComponent } from './git-commit-inspector.component';
import { parseRefBadges, shortSha } from './git-ui.utils';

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
  styles: `
    .ghp-stack { display: grid; gap: var(--space-4); min-width: 0; }
    .ghp-section { display: grid; gap: var(--space-3); min-width: 0; }
    .ghp-filter-grid {
      display: grid; gap: var(--space-3);
      grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
      align-items: end;
    }
    .ghp-row-actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
    .ghp-list-shell {
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      overflow: hidden;
      background: var(--surface);
    }
    .ghp-head-row,
    .ghp-commit-row {
      display: grid;
      grid-template-columns: 5.5rem minmax(0, 1fr) 11rem 8.5rem;
      gap: var(--space-3);
      align-items: center;
      padding: 0 var(--space-3);
    }
    .ghp-head-row {
      height: 36px;
      background: var(--surface-raised);
      border-bottom: 1px solid var(--border);
      color: var(--text-muted);
      font-weight: 600;
    }
    .ghp-viewport {
      width: 100%;
      height: 416px;
    }
    .ghp-commit-row {
      width: 100%;
      height: 52px;
      border: 0;
      border-bottom: 1px solid var(--border);
      background: transparent;
      color: var(--text);
      text-align: left;
      cursor: pointer;
      transition: background-color 100ms ease;
    }
    .ghp-commit-row:hover {
      background: var(--surface-hover);
    }
    .ghp-commit-row--selected {
      background: var(--accent-subtle);
    }
    .ghp-subject-cell {
      display: flex;
      align-items: center;
      gap: var(--space-2);
      min-width: 0;
    }
    .ghp-subject-text {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      min-width: 0;
    }
    .ghp-ellipsis {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
    .ghp-pagination {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border-top: 1px solid var(--border);
    }
    @media (max-width: 820px) {
      .ghp-head-row,
      .ghp-commit-row {
        grid-template-columns: 5rem minmax(0, 1fr) 7rem;
      }
      .ghp-author-col {
        display: none;
      }
    }
  `,
  template: `
    <div class="ghp-stack">
      <z-panel title="Commit-Historie">
        <div class="z-cluster" zPanelActions>
          <z-badge status="neutral">{{ commits().length }} Commit(s)</z-badge>
          @if (logFile().trim()) {
            <z-badge status="info">--follow: {{ logFile().trim() }}</z-badge>
          }
          <button zBtn="secondary" size="sm" type="button" [loading]="loadingLog()" (click)="loadLog()">
            <z-icon name="refresh" size="sm" />
            Aktualisieren
          </button>
        </div>

        <div class="ghp-section">
          <form class="ghp-filter-grid" (ngSubmit)="loadLog()">
            <z-field label="Suche" for="ghp-log-query">
              <input
                zInput
                id="ghp-log-query"
                name="logQuery"
                type="text"
                placeholder="Nachricht oder Stichwort..."
                [ngModel]="logQuery()"
                (ngModelChange)="logQuery.set($event)"
              />
            </z-field>

            <z-field label="Dateipfad (--follow)" for="ghp-log-file">
              <input
                zInput
                id="ghp-log-file"
                name="logFile"
                type="text"
                [mono]="true"
                placeholder="z. B. src/app/main.ts"
                [ngModel]="logFile()"
                (ngModelChange)="logFile.set($event)"
              />
            </z-field>

            <z-field label="Branch-Filter" for="ghp-log-branch">
              <z-select>
                <select
                  id="ghp-log-branch"
                  name="logBranch"
                  [ngModel]="logBranch()"
                  (ngModelChange)="onLogBranchChange($event)"
                >
                  <option value="">Aktueller Branch (HEAD)</option>
                  <option value="--all">Alle Branches (--all)</option>
                  @for (b of branches(); track b.fullRef) {
                    <option [value]="b.name">
                      {{ b.name }}{{ b.current ? ' (aktiv)' : '' }}{{ b.remote ? ' [remote]' : '' }}
                    </option>
                  }
                </select>
              </z-select>
            </z-field>

            <z-field label="Autor" for="ghp-log-author">
              <input
                zInput
                id="ghp-log-author"
                name="logAuthor"
                type="text"
                placeholder="Name oder E-Mail..."
                [ngModel]="logAuthor()"
                (ngModelChange)="logAuthor.set($event)"
              />
            </z-field>

            <z-field label="Anzahl pro Seite" for="ghp-log-limit">
              <z-select>
                <select
                  id="ghp-log-limit"
                  name="logLimit"
                  [ngModel]="logLimit()"
                  (ngModelChange)="onLogLimitChange($event)"
                >
                  <option [ngValue]="30">30 Commits</option>
                  <option [ngValue]="60">60 Commits</option>
                  <option [ngValue]="120">120 Commits</option>
                  <option [ngValue]="250">250 Commits</option>
                  <option [ngValue]="500">500 Commits</option>
                </select>
              </z-select>
            </z-field>

            <div class="ghp-row-actions">
              <button zBtn="primary" size="sm" type="submit" [loading]="loadingLog()">
                <z-icon name="search" size="sm" />
                Filtern
              </button>
              @if (hasLogFilters()) {
                <button zBtn="ghost" size="sm" type="button" (click)="resetLogFilters()">
                  <z-icon name="close" size="sm" />
                  Zurücksetzen
                </button>
              }
            </div>
          </form>

          @if (logError()) {
            <z-alert status="danger" title="Commit-Historie konnte nicht geladen werden" icon="error">
              {{ logError() }}
            </z-alert>
          }

          @if (commits().length === 0 && !loadingLog()) {
            <z-empty-state title="Keine Commits gefunden">
              Für die aktuellen Filterkriterien wurden keine Commits gefunden.
            </z-empty-state>
          } @else if (commits().length > 0) {
            <div class="ghp-list-shell" role="region" aria-label="Commit-Historie">
              <div class="ghp-head-row caption">
                <span>SHA</span>
                <span>Refs &amp; Nachricht</span>
                <span class="ghp-author-col">Autor</span>
                <span>Datum</span>
              </div>

              <cdk-virtual-scroll-viewport class="ghp-viewport" [itemSize]="52">
                <button
                  *cdkVirtualFor="let entry of commits(); trackBy: trackCommit"
                  type="button"
                  class="ghp-commit-row"
                  [class.ghp-commit-row--selected]="selectedCommitSha() === entry.hash"
                  (click)="selectedCommitSha.set(entry.hash)"
                >
                  <span class="mono-sm" [title]="entry.hash">{{ entry.short || shortShaFn(entry.hash) }}</span>

                  <span class="ghp-subject-cell">
                    @for (refBadge of parseRefs(entry.refs); track refBadge.label) {
                      <z-badge [status]="refBadge.status">{{ refBadge.label }}</z-badge>
                    }
                    <span class="ghp-subject-text body-sm" [title]="entry.subject">{{ entry.subject }}</span>
                    @if ((entry.parents?.length ?? 0) > 1) {
                      <z-badge status="neutral">Merge</z-badge>
                    }
                  </span>

                  <span class="ghp-author-col ghp-ellipsis body-sm z-muted" [title]="entry.email || entry.author">
                    {{ entry.author }}
                  </span>

                  <span class="ghp-ellipsis body-sm z-muted" [title]="entry.date">
                    {{ entry.relativeDate || entry.date }}
                  </span>
                </button>
              </cdk-virtual-scroll-viewport>

              <div class="ghp-pagination">
                <span class="caption z-muted">
                  {{ commits().length }} Commit(s) geladen{{ hasMoreCommits() ? '' : ' (Ende der Historie erreicht)' }}
                </span>
                @if (hasMoreCommits()) {
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="loadingMore()"
                    [disabled]="loadingLog() || loadingMore()"
                    (click)="loadMoreLog()"
                  >
                    <z-icon name="expand_more" size="sm" />
                    Mehr laden (+{{ logLimit() }})
                  </button>
                }
              </div>
            </div>
          }
        </div>
      </z-panel>

      @if (selectedCommitSha()) {
        <app-git-commit-inspector
          [workspaceId]="workspaceId()"
          [layerId]="layerId()"
          [commitSha]="selectedCommitSha()"
          (selectCommit)="selectedCommitSha.set($event)"
          (closed)="selectedCommitSha.set('')"
          (mutated)="onCommitMutated()"
        />
      }
    </div>
  `,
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

  readonly hasLogFilters = computed<boolean>(() => {
    return (
      Boolean(this.logQuery().trim()) ||
      Boolean(this.logFile().trim()) ||
      Boolean(this.logBranch()) ||
      Boolean(this.logAuthor().trim()) ||
      this.logLimit() !== 60
    );
  });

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
    const parsed = Number(limit);
    this.logLimit.set(Number.isFinite(parsed) && parsed > 0 ? parsed : 60);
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
        this.commits.update((prev) => {
          const seen = new Set(prev.map((c) => c.hash));
          const merged = [...prev];
          for (const item of batch) {
            if (!seen.has(item.hash)) {
              seen.add(item.hash);
              merged.push(item);
            }
          }
          return merged;
        });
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

