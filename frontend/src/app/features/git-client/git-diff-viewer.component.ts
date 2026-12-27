import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { ZButton, ZEmptyState, ZIcon, ZToast } from 'zenit-ui';
import { copyToClipboard } from '../../core/utils/clipboard.util';
import { buildDiffBlocks, computeDiffStats, parseDiffLines } from './git-client-ui.util';
import type {
  DiffHunkActionMode,
  DiffHunkBlock,
  DiffHunkEvent,
  DiffLine,
  DiffRenderBlock,
} from './git-client-ui.util';

export type {
  DiffHunkActionMode,
  DiffHunkBlock,
  DiffHunkEvent,
  DiffLine,
  DiffLineKind,
  DiffMetaBlock,
  DiffRenderBlock,
} from './git-client-ui.util';

@Component({
  selector: 'app-git-diff-viewer',
  standalone: true,
  imports: [ZButton, ZEmptyState, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styleUrl: './git-diff-viewer.component.css',
  templateUrl: './git-diff-viewer.component.html',
})
export class GitDiffViewerComponent {
  readonly diff = input<string>('');
  readonly ariaLabel = input<string>('Unified Diff');
  readonly showLineNumbers = input<boolean>(true);
  readonly emptyTitle = input<string>('Kein Diff verfügbar');
  readonly emptyMessage = input<string>(
    'Keine textuelle Differenz vorhanden (z. B. leere oder binäre Datei).',
  );
  readonly hunkActionMode = input<DiffHunkActionMode>('none');
  readonly hunkBusyIndex = input<number | null>(null);
  readonly hunkActionsDisabled = input<boolean>(false);

  readonly stageHunk = output<DiffHunkEvent>();
  readonly unstageHunk = output<DiffHunkEvent>();
  readonly discardHunk = output<DiffHunkEvent>();

  private readonly toast = inject(ZToast);
  private readonly destroyRef = inject(DestroyRef);

  readonly confirmDiscardHunkIndex = signal<number | null>(null);
  readonly copied = signal<boolean>(false);

  private copyResetTimer: ReturnType<typeof setTimeout> | null = null;

  constructor() {
    this.destroyRef.onDestroy(() => {
      if (this.copyResetTimer !== null) {
        clearTimeout(this.copyResetTimer);
        this.copyResetTimer = null;
      }
    });

    effect(() => {
      // Reset pending discard confirmation and copied state whenever the diff content or mode changes.
      this.diff();
      this.hunkActionMode();
      untracked(() => {
        this.confirmDiscardHunkIndex.set(null);
        this.copied.set(false);
      });
    });
  }

  readonly lines = computed<DiffLine[]>(() => parseDiffLines(this.diff()));

  readonly diffStats = computed<{ additions: number; deletions: number }>(() =>
    computeDiffStats(this.lines()),
  );

  readonly blocks = computed<DiffRenderBlock[]>(() => buildDiffBlocks(this.lines()));

  onStageHunk(block: DiffHunkBlock): void {
    if (!block.canApply || !block.patch) return;
    this.confirmDiscardHunkIndex.set(null);
    this.stageHunk.emit({ hunkIndex: block.hunkIndex, patch: block.patch });
  }

  onUnstageHunk(block: DiffHunkBlock): void {
    if (!block.canApply || !block.patch) return;
    this.confirmDiscardHunkIndex.set(null);
    this.unstageHunk.emit({ hunkIndex: block.hunkIndex, patch: block.patch });
  }

  onConfirmDiscardHunk(block: DiffHunkBlock): void {
    if (!block.canApply || !block.patch) return;
    this.confirmDiscardHunkIndex.set(null);
    this.discardHunk.emit({ hunkIndex: block.hunkIndex, patch: block.patch });
  }

  async copyDiff(): Promise<void> {
    const raw = this.diff();
    if (!raw || !raw.trim()) return;
    const ok = await copyToClipboard(raw);
    if (!ok) {
      this.toast.error('Diff konnte nicht in die Zwischenablage kopiert werden.');
      return;
    }
    this.copied.set(true);
    if (this.copyResetTimer !== null) {
      clearTimeout(this.copyResetTimer);
    }
    this.copyResetTimer = setTimeout(() => {
      this.copyResetTimer = null;
      this.copied.set(false);
    }, 1800);
    this.toast.success('Diff in die Zwischenablage kopiert.');
  }
}
