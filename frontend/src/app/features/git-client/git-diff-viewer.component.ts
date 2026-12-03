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
} from '@angular/core';
import { ZButton, ZEmptyState, ZIcon, ZToast } from 'zenit-ui';

export type DiffLineKind = 'add' | 'del' | 'hunk' | 'meta' | 'ctx';
export type DiffHunkActionMode = 'none' | 'unstaged' | 'staged';

export interface DiffLine {
  index: number;
  text: string;
  kind: DiffLineKind;
}

export interface DiffHunkEvent {
  hunkIndex: number;
  patch: string;
}

export interface DiffMetaBlock {
  kind: 'meta';
  key: string;
  lines: DiffLine[];
}

export interface DiffHunkBlock {
  kind: 'hunk';
  key: string;
  hunkIndex: number;
  headerLine: DiffLine;
  bodyLines: DiffLine[];
  patch: string;
  canApply: boolean;
}

export type DiffRenderBlock = DiffMetaBlock | DiffHunkBlock;

function classifyDiffLine(text: string): DiffLineKind {
  if (text.startsWith('@@')) {
    return 'hunk';
  }
  if (
    text.startsWith('diff --git') ||
    text.startsWith('index ') ||
    text.startsWith('--- ') ||
    text.startsWith('+++ ') ||
    text.startsWith('new file mode') ||
    text.startsWith('deleted file mode') ||
    text.startsWith('old mode') ||
    text.startsWith('new mode') ||
    text.startsWith('rename from') ||
    text.startsWith('rename to') ||
    text.startsWith('copy from') ||
    text.startsWith('copy to') ||
    text.startsWith('similarity index') ||
    text.startsWith('dissimilarity index')
  ) {
    return 'meta';
  }
  if (text.startsWith('+')) {
    return 'add';
  }
  if (text.startsWith('-')) {
    return 'del';
  }
  return 'ctx';
}

function isFileHeaderLine(text: string): boolean {
  return (
    text.startsWith('diff --git') ||
    text.startsWith('index ') ||
    text.startsWith('--- ') ||
    text.startsWith('+++ ') ||
    text.startsWith('new file mode') ||
    text.startsWith('deleted file mode') ||
    text.startsWith('old mode') ||
    text.startsWith('new mode') ||
    text.startsWith('rename from') ||
    text.startsWith('rename to') ||
    text.startsWith('copy from') ||
    text.startsWith('copy to') ||
    text.startsWith('similarity index') ||
    text.startsWith('dissimilarity index')
  );
}

@Component({
  selector: 'app-git-diff-viewer',
  standalone: true,
  imports: [ZButton, ZEmptyState, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gdv-wrap {
      display: grid;
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      overflow: hidden;
      background: var(--bg);
    }

    .gdv-toolbar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-1) var(--space-3);
      background: var(--surface-raised);
      border-bottom: 1px solid var(--border);
      font-family: var(--font-body);
    }

    .gdv-stats {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
      font-family: var(--font-mono);
    }

    .gdv-stat-add {
      color: var(--success);
    }

    .gdv-stat-del {
      color: var(--danger);
    }

    .gdv-stat-meta {
      color: var(--text-subtle);
    }

    .gdv-viewer {
      background: var(--bg);
      font-family: var(--font-mono);
      overflow: auto;
      max-height: calc(var(--space-9) * 9.5);
      min-height: calc(var(--space-9) * 3.5);
    }

    .gdv-line {
      display: grid;
      grid-template-columns: 3.5rem minmax(0, 1fr);
      gap: var(--space-2);
      padding: 0 var(--space-3);
      line-height: 1.5;
      white-space: pre;
      color: var(--text);
    }

    .gdv-line--compact {
      grid-template-columns: minmax(0, 1fr);
    }

    .gdv-line__num {
      color: var(--text-muted);
      text-align: right;
      user-select: none;
      padding-right: var(--space-2);
      border-right: 1px solid var(--border);
    }

    .gdv-line__code {
      white-space: pre;
    }

    .gdv-line--add {
      background: var(--success-subtle);
      color: var(--success);
    }

    .gdv-line--del {
      background: var(--danger-subtle);
      color: var(--danger);
    }

    .gdv-line--hunk {
      background: var(--info-subtle);
      color: var(--info);
    }

    .gdv-line--meta {
      color: var(--text-muted);
      font-weight: 600;
    }

    .gdv-hunk-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-1) var(--space-3);
      background: var(--info-subtle);
      color: var(--info);
      border-top: 1px solid var(--border);
      border-bottom: 1px solid var(--border);
      font-family: var(--font-mono);
    }

    .gdv-hunk-bar__header {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: pre;
      min-width: 0;
      flex: 1 1 200px;
    }

    .gdv-hunk-bar__actions {
      display: inline-flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-1);
      flex-shrink: 0;
      font-family: var(--font-body);
    }
  `,
  template: `
    @if (lines().length === 0) {
      <z-empty-state [title]="emptyTitle()">
        {{ emptyMessage() }}
      </z-empty-state>
    } @else {
      <div class="gdv-wrap">
        <div class="gdv-toolbar">
          <div class="gdv-stats mono-sm" aria-label="Diff-Statistik">
            <span class="gdv-stat-add">+{{ diffStats().additions }}</span>
            <span class="gdv-stat-del">-{{ diffStats().deletions }}</span>
            <span class="gdv-stat-meta">{{ lines().length }} Zeilen</span>
          </div>

          <button
            zBtn="ghost"
            size="sm"
            type="button"
            aria-label="Diff in Zwischenablage kopieren"
            (click)="copyDiff()"
          >
            <z-icon [name]="copied() ? 'check' : 'content_copy'" size="sm" />
            {{ copied() ? 'Kopiert' : 'Diff kopieren' }}
          </button>
        </div>

        <div class="gdv-viewer mono-sm" role="region" [attr.aria-label]="ariaLabel()">
          @for (block of blocks(); track block.key) {
            @if (block.kind === 'meta') {
              @for (line of block.lines; track line.index) {
                <div
                  class="gdv-line"
                  [class.gdv-line--compact]="!showLineNumbers()"
                  [class.gdv-line--add]="line.kind === 'add'"
                  [class.gdv-line--del]="line.kind === 'del'"
                  [class.gdv-line--hunk]="line.kind === 'hunk'"
                  [class.gdv-line--meta]="line.kind === 'meta'"
                >
                  @if (showLineNumbers()) {
                    <span class="gdv-line__num">{{ line.index }}</span>
                  }
                  <span class="gdv-line__code">{{ line.text || ' ' }}</span>
                </div>
              }
          } @else {
            @if (hunkActionMode() !== 'none' && block.canApply) {
              <div class="gdv-hunk-bar">
                <span class="gdv-hunk-bar__header" [title]="block.headerLine.text">
                  {{ block.headerLine.text }}
                </span>
                <div class="gdv-hunk-bar__actions">
                  @if (hunkActionMode() === 'unstaged') {
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [loading]="hunkBusyIndex() === block.hunkIndex"
                      [disabled]="hunkActionsDisabled() || hunkBusyIndex() !== null"
                      (click)="onStageHunk(block)"
                    >
                      <z-icon name="add" size="sm" />
                      Hunk stagen
                    </button>

                    @if (confirmDiscardHunkIndex() === block.hunkIndex) {
                      <button
                        zBtn="danger"
                        size="sm"
                        type="button"
                        [loading]="hunkBusyIndex() === block.hunkIndex"
                        [disabled]="hunkActionsDisabled() || hunkBusyIndex() !== null"
                        (click)="onConfirmDiscardHunk(block)"
                      >
                        Verwerfen bestätigen
                      </button>
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        (click)="confirmDiscardHunkIndex.set(null)"
                      >
                        Abbrechen
                      </button>
                    } @else {
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        [disabled]="hunkActionsDisabled() || hunkBusyIndex() !== null"
                        (click)="confirmDiscardHunkIndex.set(block.hunkIndex)"
                      >
                        <z-icon name="undo" size="sm" />
                        Hunk verwerfen
                      </button>
                    }
                  } @else if (hunkActionMode() === 'staged') {
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [loading]="hunkBusyIndex() === block.hunkIndex"
                      [disabled]="hunkActionsDisabled() || hunkBusyIndex() !== null"
                      (click)="onUnstageHunk(block)"
                    >
                      <z-icon name="remove" size="sm" />
                      Hunk unstagen
                    </button>
                  }
                </div>
              </div>
            } @else {
              <div
                class="gdv-line gdv-line--hunk"
                [class.gdv-line--compact]="!showLineNumbers()"
              >
                @if (showLineNumbers()) {
                  <span class="gdv-line__num">{{ block.headerLine.index }}</span>
                }
                <span class="gdv-line__code">{{ block.headerLine.text || ' ' }}</span>
              </div>
            }

            @for (line of block.bodyLines; track line.index) {
              <div
                class="gdv-line"
                [class.gdv-line--compact]="!showLineNumbers()"
                [class.gdv-line--add]="line.kind === 'add'"
                [class.gdv-line--del]="line.kind === 'del'"
                [class.gdv-line--meta]="line.kind === 'meta'"
              >
                @if (showLineNumbers()) {
                  <span class="gdv-line__num">{{ line.index }}</span>
                }
                <span class="gdv-line__code">{{ line.text || ' ' }}</span>
              </div>
            }
          }
        }
        </div>
      </div>
    }
  `,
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
      this.confirmDiscardHunkIndex.set(null);
      this.copied.set(false);
    });
  }

  readonly lines = computed<DiffLine[]>(() => {
    const raw = this.diff();
    if (!raw || !raw.trim()) return [];
    const rawLines = raw.replace(/\r\n/g, '\n').split('\n');
    if (rawLines.length > 0 && rawLines[rawLines.length - 1] === '') {
      rawLines.pop();
    }
    return rawLines.map((text, idx) => ({
      index: idx + 1,
      text,
      kind: classifyDiffLine(text),
    }));
  });

  readonly diffStats = computed<{ additions: number; deletions: number }>(() => {
    let additions = 0;
    let deletions = 0;
    for (const line of this.lines()) {
      if (line.kind === 'add') additions++;
      else if (line.kind === 'del') deletions++;
    }
    return { additions, deletions };
  });

  readonly blocks = computed<DiffRenderBlock[]>(() => {
    const parsedLines = this.lines();
    if (parsedLines.length === 0) return [];

    const result: DiffRenderBlock[] = [];
    let currentFileHeaders: string[] = [];
    let currentMetaLines: DiffLine[] = [];
    let currentHunk: {
      hunkIndex: number;
      headerLine: DiffLine;
      bodyLines: DiffLine[];
      fileHeaders: string[];
    } | null = null;
    let inHeader = true;
    let metaSeq = 0;
    let hunkSeq = 0;

    const flushMeta = () => {
      if (currentMetaLines.length > 0) {
        result.push({
          kind: 'meta',
          key: `meta-${metaSeq++}`,
          lines: currentMetaLines,
        });
        currentMetaLines = [];
      }
    };

    const flushHunk = () => {
      if (!currentHunk) return;
      const headers = currentHunk.fileHeaders;
      const hasOld = headers.some((l) => l.startsWith('--- '));
      const hasNew = headers.some((l) => l.startsWith('+++ '));
      const canApply = hasOld && hasNew;
      const patch = canApply
        ? [
            ...headers,
            currentHunk.headerLine.text,
            ...currentHunk.bodyLines.map((l) => l.text),
          ].join('\n') + '\n'
        : '';
      result.push({
        kind: 'hunk',
        key: `hunk-${currentHunk.hunkIndex}-${currentHunk.headerLine.index}`,
        hunkIndex: currentHunk.hunkIndex,
        headerLine: currentHunk.headerLine,
        bodyLines: currentHunk.bodyLines,
        patch,
        canApply,
      });
      currentHunk = null;
    };

    for (const line of parsedLines) {
      if (line.text.startsWith('diff --git ')) {
        flushHunk();
        flushMeta();
        currentFileHeaders = [line.text];
        currentMetaLines.push(line);
        inHeader = true;
        continue;
      }

      if (line.kind === 'hunk') {
        flushHunk();
        flushMeta();
        inHeader = false;
        currentHunk = {
          hunkIndex: hunkSeq++,
          headerLine: line,
          bodyLines: [],
          fileHeaders: [...currentFileHeaders],
        };
        continue;
      }

      if (inHeader) {
        if (isFileHeaderLine(line.text)) {
          currentFileHeaders.push(line.text);
        }
        currentMetaLines.push(line);
      } else if (currentHunk) {
        currentHunk.bodyLines.push(line);
      } else {
        currentMetaLines.push(line);
      }
    }

    flushHunk();
    flushMeta();
    return result;
  });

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
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(raw);
      } else {
        const el = document.createElement('textarea');
        el.value = raw;
        el.setAttribute('readonly', '');
        el.style.position = 'fixed';
        el.style.opacity = '0';
        document.body.appendChild(el);
        el.select();
        document.execCommand('copy');
        document.body.removeChild(el);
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
    } catch {
      this.toast.error('Diff konnte nicht in die Zwischenablage kopiert werden.');
    }
  }
}


