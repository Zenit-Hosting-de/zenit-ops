import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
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
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZEmptyState,
  ZIcon,
  ZInput,
  ZInputGroup,
  ZPanel,
  ZPanelActions,
  ZToast,
} from 'zenit-ui';
import type { GitSyncResult } from '../../core/forge-sync.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import type { BlameLine, GitFileChange, WorkingTreeStatus } from '../../core/git-client.models';
import { extractError } from '../../core/utils/error.util';
import {
  combineUnstagedAndUntracked,
  fileStatusBadge,
  filterFileChanges,
  formatCountTitle,
  shortSha,
} from './git-client-ui.util';
import type { DiffHunkActionMode, DiffHunkEvent } from './git-client-ui.util';
import { GitCommitComposerComponent } from './git-commit-composer.component';
import { GitDiffViewerComponent } from './git-diff-viewer.component';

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
  templateUrl: './git-changes-panel.component.html',
  styleUrl: './git-changes-panel.component.css',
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
  private readonly hostEl = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly destroyRef = inject(DestroyRef);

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

  readonly unstagedAndUntracked = computed<GitFileChange[]>(() =>
    combineUnstagedAndUntracked(this.status()),
  );

  readonly normalizedFileFilter = computed<string>(() => this.fileFilter().trim().toLowerCase());

  readonly filteredStaged = computed<GitFileChange[]>(() =>
    filterFileChanges(this.stagedFiles(), this.fileFilter()),
  );

  readonly filteredUnstagedAndUntracked = computed<GitFileChange[]>(() =>
    filterFileChanges(this.unstagedAndUntracked(), this.fileFilter()),
  );

  readonly totalChangedCount = computed<number>(
    () => this.stagedFiles().length + this.unstagedAndUntracked().length,
  );

  readonly filteredChangedCount = computed<number>(
    () => this.filteredStaged().length + this.filteredUnstagedAndUntracked().length,
  );

  readonly stagedPanelTitle = computed<string>(() =>
    formatCountTitle(
      'Staged Änderungen',
      this.filteredStaged().length,
      this.stagedFiles().length,
      Boolean(this.normalizedFileFilter()),
    ),
  );

  readonly unstagedPanelTitle = computed<string>(() =>
    formatCountTitle(
      'Unstaged & Untracked',
      this.filteredUnstagedAndUntracked().length,
      this.unstagedAndUntracked().length,
      Boolean(this.normalizedFileFilter()),
    ),
  );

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
  private focusTimer: ReturnType<typeof setTimeout> | null = null;

  constructor() {
    this.destroyRef.onDestroy(() => {
      this.clearFocusTimer();
    });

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
    this.clearFocusTimer();
  }

  private clearFocusTimer(): void {
    if (this.focusTimer !== null) {
      clearTimeout(this.focusTimer);
      this.focusTimer = null;
    }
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
      this.clearFocusTimer();
      this.focusTimer = setTimeout(() => {
        this.focusTimer = null;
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
