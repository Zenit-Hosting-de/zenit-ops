import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZDialog,
  ZEmptyState,
  ZIcon,
  ZInput,
  ZInputGroup,
  ZPanel,
  ZPanelActions,
  ZToast,
} from 'zenit-ui';
import { GitSyncResult } from '../../core/forge-sync.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import { BlameLine, GitFileChange, WorkingTreeStatus } from '../../core/git-client.models';
import { extractError } from '../../core/utils/error.util';
import { GitCommitComposerComponent } from './git-commit-composer.component';
import {
  DiffHunkActionMode,
  DiffHunkEvent,
  GitDiffViewerComponent,
} from './git-diff-viewer.component';
import { fileStatusBadge, shortSha } from './git-ui.utils';

@Component({
  selector: 'app-git-changes-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZEmptyState,
    ZIcon,
    ZInput,
    ZInputGroup,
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
    .gcp-filter-bar {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }
    .gcp-filter-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }
    .gcp-filter-input {
      flex: 1 1 180px;
      min-width: 0;
    }
    .gcp-filter-meta {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      color: var(--text-subtle);
    }
    .gcp-file-list {
      display: grid;
      gap: var(--space-1);
      max-height: calc(var(--space-9) * 4.2);
      overflow-y: auto;
      border-radius: var(--radius-sm);
    }
    .gcp-file-list:focus-visible {
      outline: 2px solid var(--accent);
      outline-offset: 2px;
    }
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
      border-radius: var(--radius-sm);
    }
    .gcp-file-select:focus-visible {
      outline: 2px solid var(--accent);
      outline-offset: 1px;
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
    .gcp-blame-box {
      display: grid;
      gap: var(--space-2);
    }
    .gcp-blame-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }
    .gcp-blame-viewer {
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      font-family: var(--font-mono);
      overflow: auto;
      max-height: calc(var(--space-9) * 9.5);
    }
    .gcp-blame-row {
      display: grid;
      grid-template-columns: 4.75rem 8.5rem 3rem minmax(0, 1fr);
      gap: var(--space-2);
      padding: 0 var(--space-2);
      line-height: 1.5;
      border-bottom: 1px solid color-mix(in srgb, var(--border) 50%, transparent);
      align-items: baseline;
    }
    .gcp-blame-row:hover {
      background: var(--surface-hover);
    }
    .gcp-blame-sha {
      color: var(--info);
      user-select: all;
      white-space: nowrap;
    }
    .gcp-blame-author {
      color: var(--text-muted);
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
    .gcp-blame-ln {
      color: var(--text-muted);
      text-align: right;
      user-select: none;
      padding-right: var(--space-2);
      border-right: 1px solid var(--border);
    }
    .gcp-blame-code {
      white-space: pre;
      color: var(--text);
    }
  `,
  template: `
    <div class="gcp-split">
      <div class="gcp-col">
        @if (totalChangedCount() > 0) {
          <div class="gcp-filter-bar" role="search" aria-label="Geänderte Dateien filtern">
            <div class="gcp-filter-row">
              <div class="gcp-filter-input">
                <z-input-group icon="search">
                  <input
                    zInput
                    size="sm"
                    type="search"
                    data-page-search
                    aria-label="Geänderte Dateien filtern"
                    placeholder="Dateien filtern…"
                    [ngModel]="fileFilter()"
                    (ngModelChange)="fileFilter.set($event)"
                    (keydown.escape)="fileFilter.set('')"
                  />
                </z-input-group>
              </div>
              <z-badge [status]="normalizedFileFilter() ? 'info' : 'neutral'">
                {{ filteredChangedCount() }} / {{ totalChangedCount() }}
              </z-badge>
              @if (fileFilter()) {
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  aria-label="Dateifilter zurücksetzen"
                  (click)="fileFilter.set('')"
                >
                  <z-icon name="close" size="sm" />
                </button>
              }
            </div>
            <div class="gcp-filter-meta caption">
              <span>↑↓ / j k: Dateien wechseln · Leertaste: Stage / Unstage</span>
            </div>
          </div>
        }

        <z-panel [title]="stagedPanelTitle()">
          <div class="z-cluster" zPanelActions>
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              [loading]="mutatingFile() === 'unstage-all'"
              [disabled]="stagedFiles().length === 0 || mutatingFile() !== ''"
              (click)="unstageAll()"
            >
              Alle unstagen
            </button>
          </div>

          @if (stagedFiles().length === 0) {
            <p class="caption gcp-empty-inline">
              Keine gestagten Änderungen. Wähle unten Dateien aus oder aktiviere „Alle Änderungen automatisch stagen“.
            </p>
          } @else if (filteredStaged().length === 0) {
            <p class="caption gcp-empty-inline">
              Keine gestagten Dateien passend zu „{{ fileFilter().trim() }}“.
            </p>
          } @else {
            <div
              class="gcp-file-list"
              role="list"
              tabindex="0"
              aria-label="Staged Dateien"
              (keydown)="onFileListKeydown($event, 'staged')"
            >
              @for (file of filteredStaged(); track file.path) {
                <div class="gcp-file-row" [class.gcp-file-row--active]="isDiffSelected(file.path, true)" role="listitem">
                  <button
                    type="button"
                    class="gcp-file-select"
                    [attr.data-file-path]="file.path"
                    data-file-staged="true"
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

        <z-panel [title]="unstagedPanelTitle()">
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
          } @else if (filteredUnstagedAndUntracked().length === 0) {
            <p class="caption gcp-empty-inline">
              Keine unstaged/untracked Dateien passend zu „{{ fileFilter().trim() }}“.
            </p>
          } @else {
            <div
              class="gcp-file-list"
              role="list"
              tabindex="0"
              aria-label="Unstaged und Untracked Dateien"
              (keydown)="onFileListKeydown($event, 'unstaged')"
            >
              @for (file of filteredUnstagedAndUntracked(); track file.path) {
                <div class="gcp-file-row" [class.gcp-file-row--active]="isDiffSelected(file.path, false)" role="listitem">
                  <button
                    type="button"
                    class="gcp-file-select"
                    [attr.data-file-path]="file.path"
                    data-file-staged="false"
                    [title]="file.path"
                    (click)="selectDiffFile(file.path, false)"
                  >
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
              @if (selectedDiffIsTracked()) {
                <button
                  [zBtn]="blameOpen() ? 'primary' : 'secondary'"
                  size="sm"
                  type="button"
                  [loading]="loadingBlame()"
                  (click)="toggleBlame()"
                >
                  <z-icon name="history" size="sm" />
                  {{ blameOpen() ? 'Blame schließen' : 'Blame' }}
                </button>
              }
              <button
                zBtn="ghost"
                size="sm"
                [iconOnly]="true"
                type="button"
                title="Diff neu laden"
                aria-label="Diff neu laden"
                [loading]="loadingDiff()"
                (click)="reloadSelectedDiff()"
              >
                <z-icon name="refresh" size="sm" />
              </button>
            }
          </div>

          @if (!selectedDiffPath()) {
            <z-empty-state title="Live Datei-Diff">
              Klicke links auf eine gestagte, geänderte, neue oder konfliktbehaftete Datei, um den farbigen Unified-Diff anzuzeigen.
            </z-empty-state>
          } @else if (blameOpen()) {
            <div class="gcp-blame-box" role="region" [attr.aria-label]="'Git Blame für ' + selectedDiffPath()">
              <div class="gcp-blame-bar">
                <div class="z-cluster">
                  <z-icon name="history" size="sm" />
                  <span class="title-sm">Git Blame</span>
                  <span class="mono-sm">{{ selectedDiffPath() }}</span>
                  @if (blameLines().length > 0) {
                    <z-badge status="neutral">{{ blameLines().length }} Zeilen</z-badge>
                  }
                </div>
                <button zBtn="ghost" size="sm" type="button" (click)="closeBlame()">
                  <z-icon name="close" size="sm" />
                  Zurück zum Diff
                </button>
              </div>

              @if (blameError()) {
                <z-alert status="danger" title="Git Blame konnte nicht geladen werden" icon="error">
                  {{ blameError() }}
                </z-alert>
              } @else if (loadingBlame() && blameLines().length === 0) {
                <p class="caption gcp-empty-inline">Lade Blame-Annotationen für {{ selectedDiffPath() }} …</p>
              } @else if (blameLines().length === 0) {
                <z-empty-state title="Keine Blame-Zeilen vorhanden">
                  Für diese Datei liegen keine Blame-Einträge vor (z. B. leere oder noch nicht committete Datei).
                </z-empty-state>
              } @else {
                <div class="gcp-blame-viewer mono-sm">
                  @for (line of blameLines(); track line.lineNumber) {
                    <div class="gcp-blame-row">
                      <span
                        class="gcp-blame-sha"
                        [title]="(line.hash || '') + (line.summary ? ' — ' + line.summary : '')"
                      >
                        {{ line.short || shortShaFn(line.hash) }}
                      </span>
                      <span
                        class="gcp-blame-author"
                        [title]="line.author + (line.email ? ' <' + line.email + '>' : '') + (line.date ? ' · ' + line.date : '')"
                      >
                        {{ line.author }}
                      </span>
                      <span class="gcp-blame-ln">{{ line.lineNumber }}</span>
                      <span class="gcp-blame-code">{{ line.content || ' ' }}</span>
                    </div>
                  }
                </div>
              }
            </div>
          } @else if (diffError()) {
            <z-alert status="danger" title="Diff konnte nicht geladen werden" icon="error">{{ diffError() }}</z-alert>
          } @else if (loadingDiff() && !diffText()) {
            <p class="caption gcp-empty-inline">Lade Diff für {{ selectedDiffPath() }} …</p>
          } @else {
            <app-git-diff-viewer
              [diff]="diffText()"
              [ariaLabel]="'Unified Diff für ' + selectedDiffPath()"
              [hunkActionMode]="hunkActionMode()"
              [hunkBusyIndex]="hunkBusyIndex()"
              [hunkActionsDisabled]="mutatingFile() !== ''"
              emptyTitle="Keine Diff-Ausgabe"
              [emptyMessage]="'Für ' + selectedDiffPath() + ' gibt es im Modus „' + (selectedDiffStaged() ? 'Staged' : 'Unstaged') + '“ keine textuelle Differenz (z. B. leere oder binäre Datei).'"
              (stageHunk)="onStageHunk($event)"
              (unstageHunk)="onUnstageHunk($event)"
              (discardHunk)="onDiscardHunk($event)"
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
  private readonly dialog = inject(ZDialog);
  private readonly hostEl = inject<ElementRef<HTMLElement>>(ElementRef);

  readonly fileFilter = signal<string>('');
  readonly mutatingFile = signal<string>('');
  readonly confirmDiscardAll = signal<boolean>(false);

  readonly selectedDiffPath = signal<string>('');
  readonly selectedDiffStaged = signal<boolean>(false);
  readonly diffText = signal<string>('');
  readonly loadingDiff = signal<boolean>(false);
  readonly diffError = signal<string>('');
  readonly hunkBusyIndex = signal<number | null>(null);

  // Blame viewer state
  readonly blameOpen = signal<boolean>(false);
  readonly loadingBlame = signal<boolean>(false);
  readonly blameError = signal<string>('');
  readonly blameLines = signal<BlameLine[]>([]);

  readonly statusBadge = fileStatusBadge;
  readonly shortShaFn = shortSha;

  readonly stagedFiles = computed<GitFileChange[]>(() => this.status()?.staged ?? []);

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

  readonly normalizedFileFilter = computed<string>(() => this.fileFilter().trim().toLowerCase());

  readonly filteredStaged = computed<GitFileChange[]>(() => {
    const q = this.normalizedFileFilter();
    const list = this.stagedFiles();
    if (!q) return list;
    return list.filter(
      (f) => f.path.toLowerCase().includes(q) || (f.oldPath ?? '').toLowerCase().includes(q),
    );
  });

  readonly filteredUnstagedAndUntracked = computed<GitFileChange[]>(() => {
    const q = this.normalizedFileFilter();
    const list = this.unstagedAndUntracked();
    if (!q) return list;
    return list.filter(
      (f) => f.path.toLowerCase().includes(q) || (f.oldPath ?? '').toLowerCase().includes(q),
    );
  });

  readonly totalChangedCount = computed<number>(
    () => this.stagedFiles().length + this.unstagedAndUntracked().length,
  );

  readonly filteredChangedCount = computed<number>(
    () => this.filteredStaged().length + this.filteredUnstagedAndUntracked().length,
  );

  readonly stagedPanelTitle = computed<string>(() => {
    const total = this.stagedFiles().length;
    const shown = this.filteredStaged().length;
    return this.normalizedFileFilter()
      ? `Staged Änderungen (${shown} / ${total})`
      : `Staged Änderungen (${total})`;
  });

  readonly unstagedPanelTitle = computed<string>(() => {
    const total = this.unstagedAndUntracked().length;
    const shown = this.filteredUnstagedAndUntracked().length;
    return this.normalizedFileFilter()
      ? `Unstaged & Untracked (${shown} / ${total})`
      : `Unstaged & Untracked (${total})`;
  });

  readonly navigableFiles = computed<Array<{ file: GitFileChange; staged: boolean }>>(() => [
    ...this.filteredStaged().map((file) => ({ file, staged: true })),
    ...this.filteredUnstagedAndUntracked().map((file) => ({ file, staged: false })),
  ]);

  readonly selectedDiffIsUntracked = computed<boolean>(() => {
    const p = this.selectedDiffPath();
    const st = this.status();
    if (!p || !st) return false;
    return (st.untracked ?? []).some((f) => f.path === p);
  });

  readonly selectedDiffIsConflicted = computed<boolean>(() => {
    const p = this.selectedDiffPath();
    const st = this.status();
    if (!p || !st) return false;
    return (st.conflicted ?? []).some((f) => f.path === p);
  });

  readonly selectedDiffIsTracked = computed<boolean>(() => {
    return Boolean(this.selectedDiffPath()) && !this.selectedDiffIsUntracked();
  });

  readonly hunkActionMode = computed<DiffHunkActionMode>(() => {
    if (!this.selectedDiffPath() || this.selectedDiffIsUntracked() || this.selectedDiffIsConflicted()) {
      return 'none';
    }
    return this.selectedDiffStaged() ? 'staged' : 'unstaged';
  });

  readonly diffPanelTitle = computed<string>(() => {
    const p = this.selectedDiffPath();
    if (!p) return 'Live Datei-Diff';
    return this.blameOpen() ? `Git Blame — ${p}` : `Live Datei-Diff — ${p}`;
  });

  private lastContextKey = '';
  private diffSeq = 0;
  private blameSeq = 0;
  private restoreKeyboardFocusAfterSync = false;

  constructor() {
    effect(() => {
      const key = `${this.workspaceId()}::${this.layerId()}`;
      if (key !== this.lastContextKey) {
        this.lastContextKey = key;
        untracked(() => {
          this.fileFilter.set('');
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

  onFileListKeydown(ev: KeyboardEvent, section: 'staged' | 'unstaged'): void {
    if (ev.ctrlKey || ev.metaKey || ev.altKey) return;
    const target = ev.target as HTMLElement | null;
    if (target?.closest('input, textarea, select') || target?.closest('.gcp-file-actions')) {
      return;
    }

    if (ev.key === 'ArrowDown' || ev.key === 'j' || ev.key === 'J') {
      ev.preventDefault();
      this.stepFileSelection(1, section);
      return;
    }

    if (ev.key === 'ArrowUp' || ev.key === 'k' || ev.key === 'K') {
      ev.preventDefault();
      this.stepFileSelection(-1, section);
      return;
    }

    if (ev.key === ' ' || ev.code === 'Space') {
      ev.preventDefault();
      if (this.mutatingFile() !== '') return;

      const focusedBtn = target?.closest<HTMLButtonElement>('button[data-file-path]');
      let targetPath = focusedBtn?.dataset['filePath'] ?? '';
      let targetStaged = focusedBtn ? focusedBtn.dataset['fileStaged'] === 'true' : false;

      if (!targetPath) {
        const items = this.navigableFiles();
        const active = items.find(
          (item) =>
            item.file.path === this.selectedDiffPath() &&
            item.staged === this.selectedDiffStaged(),
        );
        if (active) {
          targetPath = active.file.path;
          targetStaged = active.staged;
        } else {
          const fallback =
            section === 'staged'
              ? this.filteredStaged()[0]
              : this.filteredUnstagedAndUntracked()[0];
          if (fallback) {
            targetPath = fallback.path;
            targetStaged = section === 'staged';
            this.selectDiffFile(targetPath, targetStaged);
          }
        }
      }

      if (!targetPath) return;
      this.restoreKeyboardFocusAfterSync = true;
      if (targetStaged) {
        void this.unstageFile(targetPath);
      } else {
        void this.stageFile(targetPath);
      }
    }
  }

  private stepFileSelection(delta: 1 | -1, section: 'staged' | 'unstaged'): void {
    const items = this.navigableFiles();
    if (items.length === 0) return;

    const currentIdx = items.findIndex(
      (item) =>
        item.file.path === this.selectedDiffPath() &&
        item.staged === this.selectedDiffStaged(),
    );

    let nextIdx: number;
    if (currentIdx === -1) {
      if (section === 'unstaged' && this.filteredUnstagedAndUntracked().length > 0) {
        nextIdx = delta > 0 ? this.filteredStaged().length : items.length - 1;
      } else {
        nextIdx = delta > 0 ? 0 : items.length - 1;
      }
    } else {
      nextIdx = Math.max(0, Math.min(items.length - 1, currentIdx + delta));
    }

    const next = items[nextIdx];
    this.selectDiffFile(next.file.path, next.staged);
    this.focusFileButton(next.file.path, next.staged);
  }

  private focusFileButton(path: string, staged: boolean): void {
    const stagedStr = String(staged);
    const buttons = this.hostEl.nativeElement.querySelectorAll<HTMLButtonElement>(
      'button[data-file-path]',
    );
    for (const btn of Array.from(buttons)) {
      if (btn.dataset['filePath'] === path && btn.dataset['fileStaged'] === stagedStr) {
        btn.focus();
        btn.scrollIntoView({ block: 'nearest' });
        return;
      }
    }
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
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Änderungen in „${file.path}“ verwerfen?`,
        body: file.untracked
          ? 'Die ungetrackte Datei wird gelöscht. Das lässt sich nicht rückgängig machen.'
          : 'Die nicht gestagten Änderungen dieser Datei gehen unwiderruflich verloren.',
        confirmLabel: 'Verwerfen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;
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

  async onStageHunk(ev: DiffHunkEvent): Promise<void> {
    await this.runHunkMutation(
      ev.hunkIndex,
      () =>
        this.gitApi.stagePatch(this.workspaceId(), {
          layerId: this.layerId() || undefined,
          patch: ev.patch,
        }),
      'Hunk gestaged.',
      'Hunk konnte nicht gestaged werden.',
    );
  }

  async onUnstageHunk(ev: DiffHunkEvent): Promise<void> {
    await this.runHunkMutation(
      ev.hunkIndex,
      () =>
        this.gitApi.unstagePatch(this.workspaceId(), {
          layerId: this.layerId() || undefined,
          patch: ev.patch,
        }),
      'Hunk aus dem Staging entfernt.',
      'Hunk konnte nicht ungestaged werden.',
    );
  }

  async onDiscardHunk(ev: DiffHunkEvent): Promise<void> {
    await this.runHunkMutation(
      ev.hunkIndex,
      () =>
        this.gitApi.discardPatch(this.workspaceId(), {
          layerId: this.layerId() || undefined,
          patch: ev.patch,
        }),
      'Hunk verworfen.',
      'Hunk konnte nicht verworfen werden.',
    );
  }

  private async runHunkMutation(
    hunkIndex: number,
    exec: () => Promise<{ success: boolean; error?: string }>,
    successMsg: string,
    fallbackErr: string,
  ): Promise<void> {
    if (!this.workspaceId()) return;
    this.hunkBusyIndex.set(hunkIndex);
    try {
      const res = await exec();
      if (res.success) {
        this.toast.success(successMsg);
      } else {
        this.toast.error(res.error || fallbackErr);
      }
      this.statusChanged.emit();
    } catch (err: unknown) {
      this.toast.error(extractError(err, fallbackErr));
    } finally {
      this.hunkBusyIndex.set(null);
    }
  }

  async toggleBlame(): Promise<void> {
    if (this.blameOpen()) {
      this.closeBlame();
      return;
    }
    const path = this.selectedDiffPath();
    if (!path || !this.workspaceId()) return;
    this.blameOpen.set(true);
    await this.loadBlame(path);
  }

  closeBlame(): void {
    this.blameSeq++;
    this.blameOpen.set(false);
    this.loadingBlame.set(false);
    this.blameError.set('');
  }

  private async loadBlame(path: string): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || !path) return;
    const seq = ++this.blameSeq;
    this.loadingBlame.set(true);
    this.blameError.set('');
    this.blameLines.set([]);
    try {
      const res = await this.gitApi.blameFile(wsId, path, {
        layerId: this.layerId() || undefined,
        maxLines: 2000,
      });
      if (seq !== this.blameSeq) return;
      this.blameLines.set(res.lines ?? []);
    } catch (err: unknown) {
      if (seq !== this.blameSeq) return;
      this.blameLines.set([]);
      this.blameError.set(extractError(err, 'Git Blame konnte nicht geladen werden.'));
    } finally {
      if (seq === this.blameSeq) this.loadingBlame.set(false);
    }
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
    const changedFile = this.selectedDiffPath() !== path;
    this.selectedDiffPath.set(path);
    this.selectedDiffStaged.set(staged);
    if (changedFile) {
      this.closeBlame();
    }
    void this.loadFileDiff(path, staged);
  }

  reloadSelectedDiff(): void {
    const path = this.selectedDiffPath();
    if (!path) return;
    if (this.blameOpen()) {
      void this.loadBlame(path);
    } else {
      void this.loadFileDiff(path, this.selectedDiffStaged());
    }
  }

  private clearDiff(): void {
    this.selectedDiffPath.set('');
    this.selectedDiffStaged.set(false);
    this.diffText.set('');
    this.diffError.set('');
    this.loadingDiff.set(false);
    this.hunkBusyIndex.set(null);
    this.closeBlame();
    this.blameLines.set([]);
    this.restoreKeyboardFocusAfterSync = false;
  }

  private syncSelectedDiffAfterStatus(st: WorkingTreeStatus): void {
    const shouldRestoreFocus = this.restoreKeyboardFocusAfterSync;
    this.restoreKeyboardFocusAfterSync = false;

    const currentPath = this.selectedDiffPath();
    if (!currentPath) return;
    const isStaged = this.selectedDiffStaged();
    const stillInStaged = (st.staged ?? []).some((f) => f.path === currentPath);
    const stillInUnstaged =
      (st.unstaged ?? []).some((f) => f.path === currentPath) ||
      (st.untracked ?? []).some((f) => f.path === currentPath) ||
      (st.conflicted ?? []).some((f) => f.path === currentPath);

    let nextStaged: boolean | null = null;
    if (isStaged && stillInStaged) {
      nextStaged = true;
      void this.loadFileDiff(currentPath, true);
    } else if (!isStaged && stillInUnstaged) {
      nextStaged = false;
      void this.loadFileDiff(currentPath, false);
    } else if (stillInStaged) {
      nextStaged = true;
      this.selectedDiffStaged.set(true);
      void this.loadFileDiff(currentPath, true);
    } else if (stillInUnstaged) {
      nextStaged = false;
      this.selectedDiffStaged.set(false);
      void this.loadFileDiff(currentPath, false);
    } else {
      this.clearDiff();
    }

    if (shouldRestoreFocus && nextStaged !== null) {
      const stagedTarget = nextStaged;
      setTimeout(() => {
        this.focusFileButton(currentPath, stagedTarget);
      }, 0);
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

