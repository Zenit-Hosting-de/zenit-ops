import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { ZEmptyState } from 'zenit-ui';

export type DiffLineKind = 'add' | 'del' | 'hunk' | 'meta' | 'ctx';

export interface DiffLine {
  index: number;
  text: string;
  kind: DiffLineKind;
}

@Component({
  selector: 'app-git-diff-viewer',
  standalone: true,
  imports: [ZEmptyState],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gdv-viewer {
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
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
  `,
  template: `
    @if (lines().length === 0) {
      <z-empty-state [title]="emptyTitle()">
        {{ emptyMessage() }}
      </z-empty-state>
    } @else {
      <div class="gdv-viewer mono-sm" role="region" [attr.aria-label]="ariaLabel()">
        @for (line of lines(); track line.index) {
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

  readonly lines = computed<DiffLine[]>(() => {
    const raw = this.diff();
    if (!raw || !raw.trim()) return [];
    const rawLines = raw.replace(/\r\n/g, '\n').split('\n');
    if (rawLines.length > 0 && rawLines[rawLines.length - 1] === '') {
      rawLines.pop();
    }
    return rawLines.map((text, idx) => {
      let kind: DiffLineKind = 'ctx';
      if (text.startsWith('@@')) {
        kind = 'hunk';
      } else if (
        text.startsWith('diff --git') ||
        text.startsWith('index ') ||
        text.startsWith('--- ') ||
        text.startsWith('+++ ') ||
        text.startsWith('new file mode') ||
        text.startsWith('deleted file mode') ||
        text.startsWith('rename from') ||
        text.startsWith('rename to')
      ) {
        kind = 'meta';
      } else if (text.startsWith('+')) {
        kind = 'add';
      } else if (text.startsWith('-')) {
        kind = 'del';
      }
      return { index: idx + 1, text, kind };
    });
  });
}
