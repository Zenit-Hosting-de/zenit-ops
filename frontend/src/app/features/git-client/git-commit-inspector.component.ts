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
import { CommitDetail } from '../../core/git-client.models';
import { extractError } from '../../core/utils/error.util';
import { GitCommitActionsComponent } from './git-commit-actions.component';
import { GitDiffViewerComponent } from './git-diff-viewer.component';
import { fileStatusBadge, parseRefBadges, shortSha } from './git-ui.utils';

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
  styles: `
    .gci-section { display: grid; gap: var(--space-3); min-width: 0; }
    .gci-row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
    .gci-meta-card {
      display: grid; gap: var(--space-3); padding: var(--space-3);
      background: var(--surface-raised); border: 1px solid var(--border); border-radius: var(--radius-sm);
    }
    .gci-meta-grid { display: grid; gap: var(--space-2); grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); }
    .gci-meta-item { display: grid; gap: var(--space-1); min-width: 0; }
    .gci-hash-full { word-break: break-all; }
    .gci-body {
      margin: 0; padding: var(--space-3); background: var(--bg); border: 1px solid var(--border);
      border-radius: var(--radius-sm); white-space: pre-wrap; word-break: break-word; color: var(--text);
    }
    .gci-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-2); }
    .gci-stat-add { color: var(--success); font-family: var(--font-mono); }
    .gci-stat-del { color: var(--danger); font-family: var(--font-mono); }
    .gci-hint { margin: 0; color: var(--text-muted); }
  `,
  template: `
    @if (commitSha()) {
      <z-panel title="Commit-Inspektor &amp; Diff">
        <div class="z-cluster" zPanelActions>
          <z-badge status="info">{{ shortShaFn(commitSha()) }}</z-badge>
          <button zBtn="ghost" size="sm" type="button" (click)="copySha(commitSha())" title="Vollständigen SHA kopieren">
            <z-icon name="content_copy" size="sm" />
            SHA kopieren
          </button>
          <button zBtn="ghost" size="sm" type="button" (click)="closed.emit()">
            <z-icon name="close" size="sm" />
            Schließen
          </button>
        </div>

        <div class="gci-section">
          @if (detailError()) {
            <z-alert status="danger" title="Commit-Details konnten nicht geladen werden" icon="error">
              {{ detailError() }}
            </z-alert>
          }

          @if (loading() && !detail()) {
            <p class="body-sm gci-hint">Lade Commit-Details und Diff…</p>
          }

          @if (detail(); as d) {
            <div class="gci-meta-card">
              <div class="gci-row">
                <span class="title-sm">{{ d.commit.subject }}</span>
                @for (refBadge of parseRefs(d.commit.refs); track refBadge.label) {
                  <z-badge [status]="refBadge.status">{{ refBadge.label }}</z-badge>
                }
              </div>

              <div class="gci-meta-grid">
                <div class="gci-meta-item">
                  <span class="caption z-muted">Commit-Hash</span>
                  <span class="mono-sm gci-hash-full">{{ d.commit.hash }}</span>
                </div>

                <div class="gci-meta-item">
                  <span class="caption z-muted">Autor &amp; Datum</span>
                  <span class="body-sm">
                    {{ d.commit.author }}
                    @if (d.commit.email) {
                      <span class="z-muted">&lt;{{ d.commit.email }}&gt;</span>
                    }
                    · {{ d.commit.date }}
                    @if (d.commit.relativeDate) {
                      <span class="z-muted">({{ d.commit.relativeDate }})</span>
                    }
                  </span>
                </div>

                @if ((d.commit.parents?.length ?? 0) > 0) {
                  <div class="gci-meta-item">
                    <span class="caption z-muted">Eltern-Commits</span>
                    <div class="gci-row">
                      @for (parent of d.commit.parents; track parent) {
                        <button zBtn="ghost" size="sm" type="button" class="mono-sm" [title]="parent" (click)="selectCommit.emit(parent)">
                          {{ shortShaFn(parent) }}
                        </button>
                      }
                    </div>
                  </div>
                }
              </div>

              @if (d.commit.body) {
                <pre class="gci-body mono-sm">{{ d.commit.body }}</pre>
              }
            </div>

            <app-git-commit-actions
              [workspaceId]="workspaceId()"
              [layerId]="layerId()"
              [commitSha]="d.commit.hash"
              (mutated)="mutated.emit()"
            />

            <div class="gci-section">
              <div class="gci-head">
                <span class="title-sm">Geänderte Dateien ({{ d.files.length }})</span>
                <div class="gci-row">
                  <span class="gci-stat-add">+{{ totalAdditions() }}</span>
                  <span class="gci-stat-del">-{{ totalDeletions() }}</span>
                </div>
              </div>

              @if (d.files.length === 0) {
                <p class="body-sm gci-hint">Keine Dateiänderungen in diesem Commit enthalten.</p>
              } @else {
                <z-table-container ariaLabel="Geänderte Dateien im Commit">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Status</th>
                        <th>Dateipfad</th>
                        <th>Zeilen</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (file of d.files; track file.path) {
                        <tr>
                          <td><z-badge [status]="statusBadgeFn(file.status)">{{ file.status }}</z-badge></td>
                          <td class="mono-sm">
                            @if (file.oldPath && file.oldPath !== file.path) {
                              <span class="z-muted">{{ file.oldPath }} → </span>
                            }
                            {{ file.path }}
                          </td>
                          <td>
                            <div class="gci-row">
                              <span class="gci-stat-add">+{{ file.additions }}</span>
                              <span class="gci-stat-del">-{{ file.deletions }}</span>
                            </div>
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }
            </div>

            <div class="gci-section">
              <span class="title-sm">Unified Diff</span>
              <app-git-diff-viewer
                [diff]="d.diff"
                ariaLabel="Commit Unified Diff"
                [showLineNumbers]="false"
                emptyTitle="Kein Diff verfügbar"
                emptyMessage="Für diesen Commit liegt keine Text-Differenz vor (z. B. leerer Commit oder Binärdateien)."
              />
            </div>
          }
        </div>
      </z-panel>
    }
  `,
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

  readonly shortShaFn = shortSha;
  readonly parseRefs = parseRefBadges;
  readonly statusBadgeFn = fileStatusBadge;

  readonly totalAdditions = computed<number>(() =>
    (this.detail()?.files ?? []).reduce((sum, f) => sum + (f.additions || 0), 0),
  );
  readonly totalDeletions = computed<number>(() =>
    (this.detail()?.files ?? []).reduce((sum, f) => sum + (f.deletions || 0), 0),
  );

  private reqSeq = 0;

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const lid = this.layerId();
      const sha = this.commitSha();
      untracked(() => {
        if (!wsId || !sha) {
          this.detail.set(null);
          this.detailError.set('');
          return;
        }
        void this.loadDetail(wsId, sha, lid);
      });
    });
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
