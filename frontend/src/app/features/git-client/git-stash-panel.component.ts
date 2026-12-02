import {
  ChangeDetectionStrategy,
  Component,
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
  ZCheckbox,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { GitClientApiService } from '../../core/git-client-api.service';
import { StashEntry } from '../../core/git-client.models';
import { extractError } from '../../core/utils/error.util';
import { GitDiffViewerComponent } from './git-diff-viewer.component';
import { ActionFeedback } from './git-ui.utils';

@Component({
  selector: 'app-git-stash-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZTable,
    ZTableContainer,
    GitDiffViewerComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gsp-section { display: grid; gap: var(--space-3); min-width: 0; }
    .gsp-form-grid { display: grid; gap: var(--space-3); grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); align-items: end; }
    .gsp-row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
    .gsp-inline-box {
      display: grid; gap: var(--space-3); padding: var(--space-3);
      background: var(--surface-raised); border: 1px solid var(--border); border-radius: var(--radius-sm);
    }
    .gsp-inline-box--danger { background: var(--danger-subtle); border-color: var(--danger); }
    .gsp-output-box {
      display: grid; gap: var(--space-2); padding: var(--space-3);
      background: var(--surface-raised); border: 1px solid var(--border); border-radius: var(--radius-sm);
    }
    .gsp-output-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-2); }
    .gsp-output-pre {
      margin: 0; padding: var(--space-3); background: var(--bg); border: 1px solid var(--border);
      border-radius: var(--radius-sm); white-space: pre-wrap; word-break: break-word; overflow: auto;
      max-height: calc(var(--space-9) * 3); color: var(--text);
    }
    .gsp-hint { margin: 0; color: var(--text-muted); }
  `,
  template: `
    <z-panel title="Stash-Manager">
      <div class="z-cluster" zPanelActions>
        <z-badge status="neutral">{{ stashes().length }} Stash(es)</z-badge>
        <button zBtn="secondary" size="sm" type="button" [loading]="loadingStashes()" (click)="loadStashes()">
          <z-icon name="refresh" size="sm" />
          Aktualisieren
        </button>
      </div>

      <div class="gsp-section">
        <form class="gsp-section" (ngSubmit)="runCreateStash()">
          <div class="gsp-form-grid">
            <z-field
              label="Stash-Nachricht (optional)"
              for="gsp-stash-message"
              hint="Hilft beim späteren Wiederfinden gespeicherter Arbeitsstände"
            >
              <input
                zInput
                id="gsp-stash-message"
                name="stashMessage"
                type="text"
                placeholder="WIP: Zwischenstand vor Branch-Wechsel"
                [ngModel]="stashMessage()"
                (ngModelChange)="stashMessage.set($event)"
              />
            </z-field>

            <div class="gsp-row">
              <button
                zBtn="primary"
                type="submit"
                [loading]="creatingStash()"
                [disabled]="creatingStash() || !!stashActionKey()"
              >
                <z-icon name="archive" size="sm" />
                Änderungen stashen
              </button>
            </div>
          </div>

          <div class="gsp-row" role="group" aria-label="Stash-Optionen">
            <z-checkbox [checked]="stashIncludeUntracked()" (checkedChange)="stashIncludeUntracked.set($event)">
              Untracked-Dateien einschließen (-u)
            </z-checkbox>
            <z-checkbox [checked]="stashKeepIndex()" (checkedChange)="stashKeepIndex.set($event)">
              Gestagte Änderungen im Index behalten (--keep-index)
            </z-checkbox>
          </div>
        </form>

        @if (stashesError()) {
          <z-alert status="danger" title="Stashes konnten nicht geladen werden" icon="error">
            {{ stashesError() }}
          </z-alert>
        }

        @if (confirmDropStashRef(); as dropRef) {
          <div class="gsp-inline-box gsp-inline-box--danger" role="alertdialog" aria-label="Stash verwerfen">
            <span class="title-sm">Stash {{ dropRef }} dauerhaft verwerfen?</span>
            <p class="body-sm gsp-hint">
              Der gespeicherte Stash wird unwiderruflich aus der Stash-Liste gelöscht.
            </p>
            <div class="gsp-row">
              <button
                zBtn="danger"
                size="sm"
                type="button"
                [loading]="stashActionKey() === 'drop:' + dropRef"
                (click)="runStashAction(dropRef, 'drop')"
              >
                <z-icon name="delete" size="sm" />
                Drop bestätigen
              </button>
              <button zBtn="ghost" size="sm" type="button" (click)="confirmDropStashRef.set('')">Abbrechen</button>
            </div>
          </div>
        }

        @if (stashFeedback(); as fb) {
          <div class="gsp-output-box" role="region" aria-label="Stash-Aktionsausgabe">
            <div class="gsp-output-head">
              <div class="z-cluster">
                <z-icon name="terminal" size="sm" />
                <span class="title-sm">{{ fb.title }}</span>
                <z-badge [status]="fb.ok ? 'success' : 'danger'" [dot]="true">
                  {{ fb.ok ? 'Erfolgreich' : 'Fehlgeschlagen' }}
                </z-badge>
              </div>
              <button zBtn="ghost" size="sm" type="button" (click)="stashFeedback.set(null)">
                <z-icon name="close" size="sm" />
                Schließen
              </button>
            </div>
            @if (fb.error) {
              <z-alert status="danger" title="Fehler" icon="error">{{ fb.error }}</z-alert>
            }
            @if (fb.output) {
              <pre class="gsp-output-pre mono-sm">{{ fb.output }}</pre>
            }
          </div>
        }

        @if (stashes().length === 0 && !loadingStashes()) {
          <z-empty-state title="Keine Stashes vorhanden">
            Aktuell sind keine zwischengespeicherten Arbeitsstände in diesem Repository vorhanden.
          </z-empty-state>
        } @else if (stashes().length > 0) {
          <z-table-container ariaLabel="Git-Stashes">
            <table zTable>
              <thead>
                <tr>
                  <th>Ref</th>
                  <th>Branch</th>
                  <th>Nachricht</th>
                  <th>Datum</th>
                  <th>Aktionen</th>
                </tr>
              </thead>
              <tbody>
                @for (st of stashes(); track st.ref) {
                  <tr>
                    <td class="mono-sm">{{ st.ref }}</td>
                    <td>
                      @if (st.branch) {
                        <z-badge status="info">{{ st.branch }}</z-badge>
                      } @else {
                        <span class="z-muted">—</span>
                      }
                    </td>
                    <td>{{ st.message }}</td>
                    <td class="body-sm z-muted">{{ st.date || '—' }}</td>
                    <td>
                      <div class="gsp-row">
                        <button
                          zBtn="secondary"
                          size="sm"
                          type="button"
                          [loading]="loadingStashDiff() && selectedStashRef() === st.ref"
                          (click)="viewStashDiff(st.ref)"
                        >
                          <z-icon name="visibility" size="sm" />
                          Diff
                        </button>
                        <button
                          zBtn="secondary"
                          size="sm"
                          type="button"
                          [loading]="stashActionKey() === 'apply:' + st.ref"
                          [disabled]="!!stashActionKey()"
                          (click)="runStashAction(st.ref, 'apply')"
                        >
                          <z-icon name="unarchive" size="sm" />
                          Apply
                        </button>
                        <button
                          zBtn="primary"
                          size="sm"
                          type="button"
                          [loading]="stashActionKey() === 'pop:' + st.ref"
                          [disabled]="!!stashActionKey()"
                          (click)="runStashAction(st.ref, 'pop')"
                        >
                          <z-icon name="play_arrow" size="sm" />
                          Pop
                        </button>
                        <button
                          zBtn="danger"
                          size="sm"
                          type="button"
                          [disabled]="!!stashActionKey()"
                          (click)="confirmDropStashRef.set(st.ref)"
                        >
                          <z-icon name="delete" size="sm" />
                          Drop
                        </button>
                      </div>
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </z-table-container>
        }

        @if (selectedStashRef()) {
          <div class="gsp-inline-box" role="region" aria-label="Stash-Diff">
            <div class="gsp-output-head">
              <div class="z-cluster">
                <span class="title-sm">Stash-Diff</span>
                <z-badge status="info">{{ selectedStashRef() }}</z-badge>
              </div>
              <button zBtn="ghost" size="sm" type="button" (click)="closeStashDiff()">
                <z-icon name="close" size="sm" />
                Schließen
              </button>
            </div>

            @if (stashDiffError()) {
              <z-alert status="danger" title="Stash-Diff konnte nicht geladen werden" icon="error">
                {{ stashDiffError() }}
              </z-alert>
            } @else if (loadingStashDiff()) {
              <p class="body-sm gsp-hint">Lade Stash-Diff…</p>
            } @else {
              <app-git-diff-viewer
                [diff]="stashDiffText()"
                [ariaLabel]="'Stash-Diff ' + selectedStashRef()"
                [showLineNumbers]="false"
                emptyTitle="Kein Stash-Diff"
                emptyMessage="Keine Diff-Ausgabe für diesen Stash vorhanden."
              />
            }
          </div>
        }
      </div>
    </z-panel>
  `,
})
export class GitStashPanelComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly mutated = output<void>();

  private readonly gitClient = inject(GitClientApiService);
  private readonly toast = inject(ZToast);

  readonly stashes = signal<StashEntry[]>([]);
  readonly loadingStashes = signal<boolean>(false);
  readonly stashesError = signal<string>('');
  readonly stashMessage = signal<string>('');
  readonly stashIncludeUntracked = signal<boolean>(false);
  readonly stashKeepIndex = signal<boolean>(false);
  readonly creatingStash = signal<boolean>(false);
  readonly stashActionKey = signal<string>('');
  readonly confirmDropStashRef = signal<string>('');
  readonly stashFeedback = signal<ActionFeedback | null>(null);

  readonly selectedStashRef = signal<string>('');
  readonly stashDiffText = signal<string>('');
  readonly loadingStashDiff = signal<boolean>(false);
  readonly stashDiffError = signal<string>('');

  private reqSeq = 0;
  private diffSeq = 0;
  private lastContextKey = '';

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const lid = this.layerId();
      const key = `${wsId}::${lid}`;
      if (key === this.lastContextKey) return;
      this.lastContextKey = key;
      untracked(() => {
        this.confirmDropStashRef.set('');
        this.closeStashDiff();
        this.stashFeedback.set(null);
        if (wsId) void this.loadStashes(wsId, lid);
        else this.stashes.set([]);
      });
    });
  }

  async loadStashes(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.reqSeq;
    this.loadingStashes.set(true);
    this.stashesError.set('');
    try {
      const res = await this.gitClient.listStashes(wsId, lid || undefined);
      if (seq !== this.reqSeq) return;
      this.stashes.set(res.stashes ?? []);
    } catch (err: unknown) {
      if (seq !== this.reqSeq) return;
      this.stashesError.set(extractError(err, 'Stashes konnten nicht geladen werden.'));
    } finally {
      if (seq === this.reqSeq) this.loadingStashes.set(false);
    }
  }

  async runCreateStash(): Promise<void> {
    if (!this.workspaceId() || this.creatingStash()) return;
    this.creatingStash.set(true);
    try {
      const res = await this.gitClient.createStash(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        message: this.stashMessage().trim() || undefined,
        includeUntracked: this.stashIncludeUntracked(),
        keepIndex: this.stashKeepIndex(),
      });
      this.stashFeedback.set({ title: 'Stash erstellen', ok: res.success, output: res.output, error: res.error });
      if (res.success) {
        this.stashMessage.set('');
        this.toast.success('Änderungen erfolgreich im Stash gespeichert.');
        this.mutated.emit();
        await this.loadStashes();
      } else {
        this.toast.error(res.error || 'Stash konnte nicht erstellt werden.');
      }
    } catch (err: unknown) {
      const msg = extractError(err, 'Stash konnte nicht erstellt werden.');
      this.stashFeedback.set({ title: 'Stash erstellen', ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.creatingStash.set(false);
    }
  }

  async viewStashDiff(ref: string): Promise<void> {
    if (!this.workspaceId() || !ref) return;
    this.selectedStashRef.set(ref);
    const seq = ++this.diffSeq;
    this.loadingStashDiff.set(true);
    this.stashDiffError.set('');
    try {
      const res = await this.gitClient.getStashDiff(this.workspaceId(), ref, this.layerId() || undefined);
      if (seq !== this.diffSeq) return;
      this.stashDiffText.set(res.diff ?? '');
    } catch (err: unknown) {
      if (seq !== this.diffSeq) return;
      this.stashDiffText.set('');
      this.stashDiffError.set(extractError(err, 'Stash-Diff konnte nicht geladen werden.'));
    } finally {
      if (seq === this.diffSeq) this.loadingStashDiff.set(false);
    }
  }

  closeStashDiff(): void {
    this.selectedStashRef.set('');
    this.stashDiffText.set('');
    this.stashDiffError.set('');
  }

  async runStashAction(ref: string, action: 'apply' | 'pop' | 'drop'): Promise<void> {
    if (!this.workspaceId() || this.stashActionKey()) return;
    this.stashActionKey.set(`${action}:${ref}`);
    try {
      const res = await this.gitClient.stashAction(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        ref,
        action,
      });
      const label = action === 'apply' ? 'Apply' : action === 'pop' ? 'Pop' : 'Drop';
      this.stashFeedback.set({ title: `Stash ${label} (${ref})`, ok: res.success, output: res.output, error: res.error });
      if (res.success) {
        if (action === 'drop') this.confirmDropStashRef.set('');
        if ((action === 'drop' || action === 'pop') && this.selectedStashRef() === ref) {
          this.closeStashDiff();
        }
        this.toast.success(`Stash ${ref}: ${label} erfolgreich ausgeführt.`);
        this.mutated.emit();
        await this.loadStashes();
      } else {
        this.toast.error(res.error || `Stash-${label} fehlgeschlagen.`);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Stash-Aktion (${action}) fehlgeschlagen.`);
      this.stashFeedback.set({ title: `Stash ${action} (${ref})`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.stashActionKey.set('');
    }
  }
}
