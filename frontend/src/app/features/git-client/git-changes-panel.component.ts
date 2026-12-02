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
  ZEmptyState,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZToast,
} from 'zenit-ui';
import { GitSyncResult } from '../../core/forge-sync.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import { GitFileChange, WorkingTreeStatus } from '../../core/git-client.models';
import { extractError } from '../../core/utils/error.util';
import { GitCommitComposerComponent } from './git-commit-composer.component';
import { GitDiffViewerComponent } from './git-diff-viewer.component';
import { fileStatusBadge } from './git-ui.utils';

@Component({
  selector: 'app-git-changes-panel',
  standalone: true,
  imports: [
    ZAlert,
    ZBadge,
    ZButton,
    ZEmptyState,
    ZIcon,
    ZPanel,
    ZPanelActions,
    GitCommitComposerComponent,
    GitDiffViewerComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gcp-split {
      display: grid;
      gap: var(--space-4);
      grid-template-columns: minmax(0, 1fr);
      align-items: start;
      min-width: 0;
    }

    @media (min-width: 960px) {
      .gcp-split {
        grid-template-columns: minmax(0, 1fr) minmax(0, 1.2fr);
      }
    }

    .gcp-col { display: grid; gap: var(--space-4); min-width: 0; }
    .gcp-file-list { display: grid; gap: var(--space-1); max-height: calc(var(--space-9) * 4.2); overflow-y: auto; }
    .gcp-file-row {
      display: flex; align-items: center; justify-content: space-between; gap: var(--space-2);
      padding: var(--space-1) var(--space-2); border: 1px solid var(--border);
      border-radius: var(--radius-sm); background: var(--surface-raised);
      transition: background-color 120ms ease, border-color 120ms ease; min-width: 0;
    }
    .gcp-file-row:hover { background: var(--surface-hover); border-color: var(--border-control); }
    .gcp-file-row--active { background: var(--accent-subtle); border-color: var(--accent); }
    .gcp-file-select {
      flex: 1 1 auto; display: flex; align-items: center; gap: var(--space-2); min-width: 0;
      padding: var(--space-1) 0; border: 0; background: transparent; color: var(--text); text-align: left; cursor: pointer;
    }
    .gcp-file-path { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-family: var(--font-mono); }
    .gcp-file-actions { display: inline-flex; align-items: center; gap: var(--space-1); flex-shrink: 0; }
    .gcp-confirm-bar {
      display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-2);
      padding: var(--space-2) var(--space-3); margin-bottom: var(--space-2);
      background: var(--danger-subtle); border: 1px solid var(--danger); border-radius: var(--radius-sm);
    }
    .gcp-diff-panel { position: sticky; top: var(--space-4); min-width: 0; }
    .gcp-empty-inline {
      margin: 0; padding: var(--space-3); color: var(--text-muted);
      background: var(--surface-raised); border: 1px dashed var(--border); border-radius: var(--radius-sm);
    }
  `,
  template: `
    <div class="gcp-split">
      <div class="gcp-col">
        <z-panel [title]="'Staged Änderungen (' + (status()?.staged?.length ?? 0) + ')'">
          <div class="z-cluster" zPanelActions>
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              [loading]="mutatingFile() === 'unstage-all'"
              [disabled]="(status()?.staged?.length ?? 0) === 0 || mutatingFile() !== ''"
              (click)="unstageAll()"
            >
              Alle unstagen
            </button>
          </div>

          @if ((status()?.staged?.length ?? 0) === 0) {
            <p class="caption gcp-empty-inline">
              Keine gestagten Änderungen. Wähle unten Dateien aus oder aktiviere „Alle Änderungen automatisch stagen“.
            </p>
          } @else {
            <div class="gcp-file-list" role="list" aria-label="Staged Dateien">
              @for (file of status()!.staged; track file.path) {
                <div class="gcp-file-row" [class.gcp-file-row--active]="isDiffSelected(file.path, true)" role="listitem">
                  <button
                    type="button"
                    class="gcp-file-select"
                    [title]="file.oldPath ? file.oldPath + ' → ' + file.path : file.path"
                    (click)="selectDiffFile(file.path, true)"
                  >
                    <z-badge [status]="statusBadge(file.indexStatus || 'M')">{{ file.indexStatus || 'M' }}</z-badge>
                    <span class="gcp-file-path mono-sm">
                      {{ file.oldPath ? file.oldPath + ' → ' + file.path : file.path }}
                    </span>
                  </button>
                  <div class="gcp-file-actions">
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      [attr.aria-label]="'Unstage ' + file.path"
                      [loading]="mutatingFile() === 'unstage::' + file.path"
                      [disabled]="mutatingFile() !== ''"
                      (click)="unstageFile(file.path)"
                    >
                      -
                    </button>
                  </div>
                </div>
              }
            </div>
          }
        </z-panel>

        <z-panel [title]="'Unstaged & Untracked (' + unstagedAndUntracked().length + ')'">
          <div class="z-cluster" zPanelActions>
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              [loading]="mutatingFile() === 'stage-all'"
              [disabled]="unstagedAndUntracked().length === 0 || mutatingFile() !== ''"
              (click)="stageAll()"
            >
              Alle stagen
            </button>
            <button
              zBtn="danger"
              size="sm"
              type="button"
              [disabled]="unstagedAndUntracked().length === 0 || mutatingFile() !== ''"
              (click)="confirmDiscardAll.set(true)"
            >
              Alle verwerfen
            </button>
          </div>

          @if (confirmDiscardAll()) {
            <div class="gcp-confirm-bar" role="alert">
              <span class="body-sm">Alle unstaged &amp; untracked Änderungen unwiderruflich verwerfen?</span>
              <div class="z-cluster">
                <button zBtn="danger" size="sm" type="button" [loading]="mutatingFile() === 'discard-all'" (click)="discardAllConfirmed()">
                  Ja, alle verwerfen
                </button>
                <button zBtn="secondary" size="sm" type="button" (click)="confirmDiscardAll.set(false)">Abbrechen</button>
              </div>
            </div>
          }

          @if (unstagedAndUntracked().length === 0) {
            <p class="caption gcp-empty-inline">Arbeitsverzeichnis ohne offene Änderungen.</p>
          } @else {
            <div class="gcp-file-list" role="list" aria-label="Unstaged und Untracked Dateien">
              @for (file of unstagedAndUntracked(); track file.path) {
                <div class="gcp-file-row" [class.gcp-file-row--active]="isDiffSelected(file.path, false)" role="listitem">
                  <button type="button" class="gcp-file-select" [title]="file.path" (click)="selectDiffFile(file.path, false)">
                    <z-badge [status]="file.untracked ? 'info' : statusBadge(file.worktreeStatus || 'M')">
                      {{ file.untracked ? '?' : file.worktreeStatus || 'M' }}
                    </z-badge>
                    <span class="gcp-file-path mono-sm">{{ file.path }}</span>
                  </button>
                  <div class="gcp-file-actions">
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [attr.aria-label]="'Stage ' + file.path"
                      [loading]="mutatingFile() === 'stage::' + file.path"
                      [disabled]="mutatingFile() !== ''"
                      (click)="stageFile(file.path)"
                    >
                      +
                    </button>
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      [attr.aria-label]="'Verwerfen ' + file.path"
                      [loading]="mutatingFile() === 'discard::' + file.path"
                      [disabled]="mutatingFile() !== ''"
                      (click)="discardFile(file)"
                    >
                      Verwerfen
                    </button>
                  </div>
                </div>
              }
            </div>
          }
        </z-panel>

        <app-git-commit-composer
          [workspaceId]="workspaceId()"
          [layerId]="layerId()"
          [status]="status()"
          [detectedInstanceId]="detectedInstanceId()"
          [useTokenHttps]="useTokenHttps()"
          (useTokenHttpsChange)="useTokenHttpsChange.emit($event)"
          (pushResultReceived)="pushResultReceived.emit($event)"
          (committed)="statusChanged.emit()"
        />
      </div>

      <div class="gcp-diff-panel">
        <z-panel [title]="diffPanelTitle()">
          <div class="z-cluster" zPanelActions>
            @if (selectedDiffPath()) {
              <z-badge [status]="selectedDiffStaged() ? 'success' : 'warning'">
                {{ selectedDiffStaged() ? 'Staged' : 'Unstaged' }}
              </z-badge>
              <button zBtn="ghost" size="sm" type="button" [loading]="loadingDiff()" (click)="reloadSelectedDiff()">
                <z-icon name="refresh" size="sm" />
              </button>
            }
          </div>

          @if (!selectedDiffPath()) {
            <z-empty-state title="Live Datei-Diff">
              Klicke links auf eine gestagte, geänderte, neue oder konfliktbehaftete Datei, um den farbigen Unified-Diff anzuzeigen.
            </z-empty-state>
          } @else if (diffError()) {
            <z-alert status="danger" title="Diff konnte nicht geladen werden" icon="error">{{ diffError() }}</z-alert>
          } @else if (loadingDiff() && !diffText()) {
            <p class="caption gcp-empty-inline">Lade Diff für {{ selectedDiffPath() }} …</p>
          } @else {
            <app-git-diff-viewer
              [diff]="diffText()"
              [ariaLabel]="'Unified Diff für ' + selectedDiffPath()"
              emptyTitle="Keine Diff-Ausgabe"
              [emptyMessage]="'Für ' + selectedDiffPath() + ' gibt es im Modus „' + (selectedDiffStaged() ? 'Staged' : 'Unstaged') + '“ keine textuelle Differenz (z. B. leere oder binäre Datei).'"
            />
          }
        </z-panel>
      </div>
    </div>
  `,
})
export class GitChangesPanelComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly status = input<WorkingTreeStatus | null>(null);
  readonly detectedInstanceId = input<string>('');
  readonly useTokenHttps = input<boolean>(true);
  readonly inspectPathRequest = input<{ path: string; seq: number } | null>(null);

  readonly statusChanged = output<void>();
  readonly pushResultReceived = output<GitSyncResult>();
  readonly useTokenHttpsChange = output<boolean>();

  private readonly gitApi = inject(GitClientApiService);
  private readonly toast = inject(ZToast);

  readonly mutatingFile = signal<string>('');
  readonly confirmDiscardAll = signal<boolean>(false);

  readonly selectedDiffPath = signal<string>('');
  readonly selectedDiffStaged = signal<boolean>(false);
  readonly diffText = signal<string>('');
  readonly loadingDiff = signal<boolean>(false);
  readonly diffError = signal<string>('');

  readonly statusBadge = fileStatusBadge;

  readonly unstagedAndUntracked = computed<GitFileChange[]>(() => {
    const st = this.status();
    if (!st) return [];
    const seen = new Set<string>();
    const combined: GitFileChange[] = [];
    for (const item of [...(st.unstaged ?? []), ...(st.untracked ?? [])]) {
      if (!seen.has(item.path)) {
        seen.add(item.path);
        combined.push(item);
      }
    }
    return combined;
  });

  readonly diffPanelTitle = computed<string>(() => {
    const p = this.selectedDiffPath();
    return p ? `Live Datei-Diff — ${p}` : 'Live Datei-Diff';
  });

  private lastContextKey = '';
  private diffSeq = 0;

  constructor() {
    effect(() => {
      const key = `${this.workspaceId()}::${this.layerId()}`;
      if (key !== this.lastContextKey) {
        this.lastContextKey = key;
        untracked(() => {
          this.confirmDiscardAll.set(false);
          this.clearDiff();
        });
      }
    });

    effect(() => {
      const st = this.status();
      if (st) untracked(() => this.syncSelectedDiffAfterStatus(st));
    });

    effect(() => {
      const req = this.inspectPathRequest();
      if (req?.path) untracked(() => this.selectDiffFile(req.path, false));
    });
  }

  async stageFile(path: string): Promise<void> {
    await this.runFileMutation(`stage::${path}`, async () => {
      const res = await this.gitApi.stage(this.workspaceId(), { layerId: this.layerId() || undefined, paths: [path] });
      if (!res.success) this.toast.error(res.error || `Konnte ${path} nicht stagen.`);
    }, `Konnte ${path} nicht stagen.`);
  }

  async stageAll(): Promise<void> {
    await this.runFileMutation('stage-all', async () => {
      const res = await this.gitApi.stage(this.workspaceId(), { layerId: this.layerId() || undefined, all: true });
      if (res.success) this.toast.success('Alle Änderungen gestaged.');
      else this.toast.error(res.error || 'Alle stagen fehlgeschlagen.');
    }, 'Alle stagen fehlgeschlagen.');
  }

  async unstageFile(path: string): Promise<void> {
    await this.runFileMutation(`unstage::${path}`, async () => {
      const res = await this.gitApi.unstage(this.workspaceId(), { layerId: this.layerId() || undefined, paths: [path] });
      if (!res.success) this.toast.error(res.error || `Konnte ${path} nicht unstagen.`);
    }, `Konnte ${path} nicht unstagen.`);
  }

  async unstageAll(): Promise<void> {
    await this.runFileMutation('unstage-all', async () => {
      const res = await this.gitApi.unstage(this.workspaceId(), { layerId: this.layerId() || undefined, all: true });
      if (res.success) this.toast.success('Alle gestagten Änderungen zurückgesetzt.');
      else this.toast.error(res.error || 'Alle unstagen fehlgeschlagen.');
    }, 'Alle unstagen fehlgeschlagen.');
  }

  async discardFile(file: GitFileChange): Promise<void> {
    await this.runFileMutation(`discard::${file.path}`, async () => {
      const res = await this.gitApi.discard(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        paths: [file.path],
        includeUntracked: file.untracked,
      });
      if (res.success) this.toast.success(`Änderungen in „${file.path}“ verworfen.`);
      else this.toast.error(res.error || `Verwerfen von „${file.path}“ fehlgeschlagen.`);
    }, `Verwerfen von „${file.path}“ fehlgeschlagen.`);
  }

  async discardAllConfirmed(): Promise<void> {
    await this.runFileMutation('discard-all', async () => {
      const res = await this.gitApi.discard(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        includeUntracked: true,
      });
      if (res.success) {
        this.confirmDiscardAll.set(false);
        this.toast.success('Alle unstaged & untracked Änderungen verworfen.');
      } else {
        this.toast.error(res.error || 'Verwerfen fehlgeschlagen.');
      }
    }, 'Verwerfen fehlgeschlagen.');
  }

  private async runFileMutation(key: string, fn: () => Promise<void>, fallbackErr: string): Promise<void> {
    if (!this.workspaceId()) return;
    this.mutatingFile.set(key);
    try {
      await fn();
      this.statusChanged.emit();
    } catch (err: unknown) {
      this.toast.error(extractError(err, fallbackErr));
    } finally {
      this.mutatingFile.set('');
    }
  }

  isDiffSelected(path: string, staged: boolean): boolean {
    return this.selectedDiffPath() === path && this.selectedDiffStaged() === staged;
  }

  selectDiffFile(path: string, staged: boolean): void {
    this.selectedDiffPath.set(path);
    this.selectedDiffStaged.set(staged);
    void this.loadFileDiff(path, staged);
  }

  reloadSelectedDiff(): void {
    const path = this.selectedDiffPath();
    if (path) void this.loadFileDiff(path, this.selectedDiffStaged());
  }

  private clearDiff(): void {
    this.selectedDiffPath.set('');
    this.selectedDiffStaged.set(false);
    this.diffText.set('');
    this.diffError.set('');
    this.loadingDiff.set(false);
  }

  private syncSelectedDiffAfterStatus(st: WorkingTreeStatus): void {
    const currentPath = this.selectedDiffPath();
    if (!currentPath) return;
    const isStaged = this.selectedDiffStaged();
    const stillInStaged = (st.staged ?? []).some((f) => f.path === currentPath);
    const stillInUnstaged =
      (st.unstaged ?? []).some((f) => f.path === currentPath) ||
      (st.untracked ?? []).some((f) => f.path === currentPath) ||
      (st.conflicted ?? []).some((f) => f.path === currentPath);

    if (isStaged && stillInStaged) void this.loadFileDiff(currentPath, true);
    else if (!isStaged && stillInUnstaged) void this.loadFileDiff(currentPath, false);
    else if (stillInStaged) {
      this.selectedDiffStaged.set(true);
      void this.loadFileDiff(currentPath, true);
    } else if (stillInUnstaged) {
      this.selectedDiffStaged.set(false);
      void this.loadFileDiff(currentPath, false);
    } else {
      this.clearDiff();
    }
  }

  private async loadFileDiff(path: string, staged: boolean): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || !path) return;
    const seq = ++this.diffSeq;
    this.loadingDiff.set(true);
    this.diffError.set('');
    try {
      const res = await this.gitApi.getFileDiff(wsId, path, staged, this.layerId() || undefined);
      if (seq !== this.diffSeq) return;
      this.diffText.set(res.diff ?? '');
    } catch (err: unknown) {
      if (seq !== this.diffSeq) return;
      this.diffText.set('');
      this.diffError.set(extractError(err, 'Datei-Diff konnte nicht geladen werden.'));
    } finally {
      if (seq === this.diffSeq) this.loadingDiff.set(false);
    }
  }
}
