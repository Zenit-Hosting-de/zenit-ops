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
import { RemoteEntry, SubmoduleEntry } from '../../core/git-client.models';
import { extractError } from '../../core/utils/error.util';
import {
  ActionFeedback,
  shortSha,
  submoduleStatusBadge,
  submoduleStatusLabel,
} from './git-ui.utils';

@Component({
  selector: 'app-git-remotes-panel',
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
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .grp-stack { display: grid; gap: var(--space-4); min-width: 0; }
    .grp-section { display: grid; gap: var(--space-3); min-width: 0; }
    .grp-form-grid { display: grid; gap: var(--space-3); grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); align-items: end; }
    .grp-row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
    .grp-url { word-break: break-all; }
    .grp-inline-danger {
      display: grid; gap: var(--space-3); padding: var(--space-3);
      background: var(--danger-subtle); border: 1px solid var(--danger); border-radius: var(--radius-sm);
    }
    .grp-output-box {
      display: grid; gap: var(--space-2); padding: var(--space-3);
      background: var(--surface-raised); border: 1px solid var(--border); border-radius: var(--radius-sm);
    }
    .grp-output-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-2); }
    .grp-output-pre {
      margin: 0; padding: var(--space-3); background: var(--bg); border: 1px solid var(--border);
      border-radius: var(--radius-sm); white-space: pre-wrap; word-break: break-word; overflow: auto;
      max-height: calc(var(--space-9) * 3); color: var(--text);
    }
    .grp-hint { margin: 0; color: var(--text-muted); }
  `,
  template: `
    <div class="grp-stack">
      <z-panel title="Remotes verwalten">
        <div class="z-cluster" zPanelActions>
          <z-badge status="neutral">{{ remotes().length }} Remote(s)</z-badge>
          <button zBtn="secondary" size="sm" type="button" [loading]="loadingRemotes()" (click)="loadRemotes()">
            <z-icon name="refresh" size="sm" />
            Aktualisieren
          </button>
        </div>

        <div class="grp-section">
          <form class="grp-section" (ngSubmit)="runSaveRemote()">
            <div class="grp-form-grid">
              <z-field label="Remote-Name" for="grp-remote-name" hint="z. B. origin oder upstream">
                <input
                  zInput
                  id="grp-remote-name"
                  name="remoteName"
                  type="text"
                  placeholder="upstream"
                  [ngModel]="remoteName()"
                  (ngModelChange)="onRemoteNameChange($event)"
                />
              </z-field>

              <z-field label="Remote-URL" for="grp-remote-url" hint="HTTPS- oder SSH-Repository-URL">
                <input
                  zInput
                  id="grp-remote-url"
                  name="remoteUrl"
                  type="text"
                  placeholder="https://github.com/org/repo.git"
                  [ngModel]="remoteUrl()"
                  (ngModelChange)="remoteUrl.set($event)"
                />
              </z-field>

              <div class="grp-row">
                <button
                  zBtn="primary"
                  type="submit"
                  [loading]="savingRemote()"
                  [disabled]="!remoteName().trim() || !remoteUrl().trim() || savingRemote()"
                >
                  <z-icon [name]="remoteUpdateMode() ? 'edit' : 'add'" size="sm" />
                  {{ remoteUpdateMode() ? 'Remote aktualisieren' : 'Remote hinzufügen' }}
                </button>
                @if (remoteUpdateMode()) {
                  <button zBtn="ghost" size="sm" type="button" (click)="resetRemoteForm()">Abbrechen</button>
                }
              </div>
            </div>

            <div class="grp-row">
              <z-checkbox [checked]="remoteUpdateMode()" (checkedChange)="remoteUpdateMode.set($event)">
                Bestehendes Remote überschreiben (git remote set-url)
              </z-checkbox>
            </div>
          </form>

          @if (remotesError()) {
            <z-alert status="danger" title="Remotes konnten nicht geladen werden" icon="error">
              {{ remotesError() }}
            </z-alert>
          }

          @if (confirmDeleteRemoteName(); as delRemote) {
            <div class="grp-inline-danger" role="alertdialog" aria-label="Remote entfernen">
              <span class="title-sm">Remote „{{ delRemote }}“ wirklich entfernen?</span>
              <p class="body-sm grp-hint">
                Das Remote und dessen Tracking-Referenzen werden aus der lokalen Git-Konfiguration entfernt.
              </p>
              <div class="grp-row">
                <button
                  zBtn="danger"
                  size="sm"
                  type="button"
                  [loading]="deletingRemoteName() === delRemote"
                  (click)="confirmDeleteRemote(delRemote)"
                >
                  <z-icon name="delete" size="sm" />
                  Remote entfernen
                </button>
                <button zBtn="ghost" size="sm" type="button" (click)="confirmDeleteRemoteName.set('')">Abbrechen</button>
              </div>
            </div>
          }

          @if (remotes().length === 0 && !loadingRemotes()) {
            <z-empty-state title="Keine Remotes konfiguriert">
              Füge über das Formular oben ein Git-Remote (z. B. origin oder upstream) hinzu.
            </z-empty-state>
          } @else if (remotes().length > 0) {
            <z-table-container ariaLabel="Konfigurierte Git-Remotes">
              <table zTable>
                <thead>
                  <tr>
                    <th>Name</th>
                    <th>Fetch-URL</th>
                    <th>Push-URL</th>
                    <th>Aktionen</th>
                  </tr>
                </thead>
                <tbody>
                  @for (rem of remotes(); track rem.name) {
                    <tr>
                      <td>
                        <div class="grp-row">
                          <span class="mono-sm">{{ rem.name }}</span>
                          @if (rem.name === 'origin') {
                            <z-badge status="info">Standard</z-badge>
                          }
                        </div>
                      </td>
                      <td class="mono-sm grp-url">{{ rem.fetchUrl || '—' }}</td>
                      <td class="mono-sm grp-url">{{ rem.pushUrl || rem.fetchUrl || '—' }}</td>
                      <td>
                        <div class="grp-row">
                          <button zBtn="secondary" size="sm" type="button" (click)="editRemote(rem)">
                            <z-icon name="edit" size="sm" />
                            Bearbeiten
                          </button>
                          <button
                            zBtn="danger"
                            size="sm"
                            type="button"
                            [disabled]="!!deletingRemoteName()"
                            (click)="confirmDeleteRemoteName.set(rem.name)"
                          >
                            <z-icon name="delete" size="sm" />
                            Entfernen
                          </button>
                        </div>
                      </td>
                    </tr>
                  }
                </tbody>
              </table>
            </z-table-container>
          }
        </div>
      </z-panel>

      <z-panel title="Submodules">
        <div class="z-cluster" zPanelActions>
          <z-badge status="neutral">{{ submodules().length }} Submodule(s)</z-badge>
          <button
            zBtn="primary"
            size="sm"
            type="button"
            [loading]="updatingSubmodules()"
            [disabled]="updatingSubmodules()"
            (click)="runUpdateSubmodules()"
          >
            <z-icon name="sync" size="sm" />
            Submodules aktualisieren (--init --recursive)
          </button>
          <button zBtn="secondary" size="sm" type="button" [loading]="loadingSubmodules()" (click)="loadSubmodules()">
            <z-icon name="refresh" size="sm" />
            Aktualisieren
          </button>
        </div>

        <div class="grp-section">
          @if (submodulesError()) {
            <z-alert status="danger" title="Submodules konnten nicht geladen werden" icon="error">
              {{ submodulesError() }}
            </z-alert>
          }

          @if (submoduleFeedback(); as fb) {
            <div class="grp-output-box" role="region" aria-label="Submodule-Ausgabe">
              <div class="grp-output-head">
                <div class="z-cluster">
                  <z-icon name="terminal" size="sm" />
                  <span class="title-sm">{{ fb.title }}</span>
                  <z-badge [status]="fb.ok ? 'success' : 'danger'" [dot]="true">
                    {{ fb.ok ? 'Erfolgreich' : 'Fehlgeschlagen' }}
                  </z-badge>
                </div>
                <button zBtn="ghost" size="sm" type="button" (click)="submoduleFeedback.set(null)">
                  <z-icon name="close" size="sm" />
                  Schließen
                </button>
              </div>
              @if (fb.error) {
                <z-alert status="danger" title="Fehler" icon="error">{{ fb.error }}</z-alert>
              }
              @if (fb.output) {
                <pre class="grp-output-pre mono-sm">{{ fb.output }}</pre>
              }
            </div>
          }

          @if (submodules().length === 0 && !loadingSubmodules()) {
            <z-empty-state title="Keine Submodules erkannt">
              Dieses Repository enthält derzeit keine konfigurierten Git-Submodules.
            </z-empty-state>
          } @else if (submodules().length > 0) {
            <z-table-container ariaLabel="Git-Submodules">
              <table zTable>
                <thead>
                  <tr>
                    <th>Pfad</th>
                    <th>Commit</th>
                    <th>Status</th>
                    <th>Beschreibung</th>
                  </tr>
                </thead>
                <tbody>
                  @for (sub of submodules(); track sub.path) {
                    <tr>
                      <td class="mono-sm">{{ sub.path }}</td>
                      <td class="mono-sm z-muted" [title]="sub.sha">{{ shortShaFn(sub.sha) }}</td>
                      <td>
                        <z-badge [status]="subBadgeFn(sub.status)" [dot]="true">
                          {{ subLabelFn(sub.status) }}
                        </z-badge>
                      </td>
                      <td class="body-sm z-muted">{{ sub.desc || '—' }}</td>
                    </tr>
                  }
                </tbody>
              </table>
            </z-table-container>
          }
        </div>
      </z-panel>
    </div>
  `,
})
export class GitRemotesPanelComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly mutated = output<void>();

  private readonly gitClient = inject(GitClientApiService);
  private readonly toast = inject(ZToast);

  readonly remotes = signal<RemoteEntry[]>([]);
  readonly loadingRemotes = signal<boolean>(false);
  readonly remotesError = signal<string>('');
  readonly remoteName = signal<string>('');
  readonly remoteUrl = signal<string>('');
  readonly remoteUpdateMode = signal<boolean>(false);
  readonly savingRemote = signal<boolean>(false);
  readonly confirmDeleteRemoteName = signal<string>('');
  readonly deletingRemoteName = signal<string>('');

  readonly submodules = signal<SubmoduleEntry[]>([]);
  readonly loadingSubmodules = signal<boolean>(false);
  readonly submodulesError = signal<string>('');
  readonly updatingSubmodules = signal<boolean>(false);
  readonly submoduleFeedback = signal<ActionFeedback | null>(null);

  readonly shortShaFn = shortSha;
  readonly subBadgeFn = submoduleStatusBadge;
  readonly subLabelFn = submoduleStatusLabel;

  private remotesSeq = 0;
  private subSeq = 0;
  private lastContextKey = '';

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const lid = this.layerId();
      const key = `${wsId}::${lid}`;
      if (key === this.lastContextKey) return;
      this.lastContextKey = key;
      untracked(() => {
        this.confirmDeleteRemoteName.set('');
        this.submoduleFeedback.set(null);
        if (wsId) {
          void this.loadRemotes(wsId, lid);
          void this.loadSubmodules(wsId, lid);
        } else {
          this.remotes.set([]);
          this.submodules.set([]);
        }
      });
    });
  }

  async loadRemotes(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.remotesSeq;
    this.loadingRemotes.set(true);
    this.remotesError.set('');
    try {
      const res = await this.gitClient.listRemotes(wsId, lid || undefined);
      if (seq !== this.remotesSeq) return;
      this.remotes.set(res.remotes ?? []);
    } catch (err: unknown) {
      if (seq !== this.remotesSeq) return;
      this.remotesError.set(extractError(err, 'Remotes konnten nicht geladen werden.'));
    } finally {
      if (seq === this.remotesSeq) this.loadingRemotes.set(false);
    }
  }

  onRemoteNameChange(name: string): void {
    this.remoteName.set(name);
    if (this.remotes().some((r) => r.name === name.trim())) {
      this.remoteUpdateMode.set(true);
    }
  }

  editRemote(rem: RemoteEntry): void {
    this.remoteName.set(rem.name);
    this.remoteUrl.set(rem.fetchUrl || rem.pushUrl || '');
    this.remoteUpdateMode.set(true);
  }

  resetRemoteForm(): void {
    this.remoteName.set('');
    this.remoteUrl.set('');
    this.remoteUpdateMode.set(false);
  }

  async runSaveRemote(): Promise<void> {
    const name = this.remoteName().trim();
    const url = this.remoteUrl().trim();
    if (!this.workspaceId() || !name || !url || this.savingRemote()) return;
    const update = this.remoteUpdateMode() || this.remotes().some((r) => r.name === name);
    this.savingRemote.set(true);
    try {
      const res = await this.gitClient.saveRemote(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        name,
        url,
        update,
      });
      if (res.success) {
        this.resetRemoteForm();
        this.toast.success(
          update ? `Remote „${name}“ erfolgreich aktualisiert.` : `Remote „${name}“ erfolgreich hinzugefügt.`,
        );
        this.mutated.emit();
        await this.loadRemotes();
      } else {
        this.toast.error(res.error || `Remote „${name}“ konnte nicht gespeichert werden.`);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Remote „${name}“ konnte nicht gespeichert werden.`));
    } finally {
      this.savingRemote.set(false);
    }
  }

  async confirmDeleteRemote(name: string): Promise<void> {
    if (!this.workspaceId() || !name || this.deletingRemoteName()) return;
    this.deletingRemoteName.set(name);
    try {
      const res = await this.gitClient.deleteRemote(this.workspaceId(), name, this.layerId() || undefined);
      if (res.success) {
        this.confirmDeleteRemoteName.set('');
        this.toast.success(`Remote „${name}“ entfernt.`);
        this.mutated.emit();
        await this.loadRemotes();
      } else {
        this.toast.error(res.error || `Remote „${name}“ konnte nicht entfernt werden.`);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Remote „${name}“ konnte nicht entfernt werden.`));
    } finally {
      this.deletingRemoteName.set('');
    }
  }

  async loadSubmodules(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.subSeq;
    this.loadingSubmodules.set(true);
    this.submodulesError.set('');
    try {
      const res = await this.gitClient.listSubmodules(wsId, lid || undefined);
      if (seq !== this.subSeq) return;
      this.submodules.set(res.submodules ?? []);
    } catch (err: unknown) {
      if (seq !== this.subSeq) return;
      this.submodulesError.set(extractError(err, 'Submodules konnten nicht geladen werden.'));
    } finally {
      if (seq === this.subSeq) this.loadingSubmodules.set(false);
    }
  }

  async runUpdateSubmodules(): Promise<void> {
    if (!this.workspaceId() || this.updatingSubmodules()) return;
    this.updatingSubmodules.set(true);
    try {
      const res = await this.gitClient.updateSubmodules(this.workspaceId(), this.layerId() || undefined);
      this.submoduleFeedback.set({
        title: 'Submodules aktualisieren (--init --recursive)',
        ok: res.success,
        output: res.output,
        error: res.error,
      });
      if (res.success) {
        this.toast.success('Submodules erfolgreich aktualisiert.');
        this.mutated.emit();
        await this.loadSubmodules();
      } else {
        this.toast.error(res.error || 'Submodule-Update fehlgeschlagen.');
      }
    } catch (err: unknown) {
      const msg = extractError(err, 'Submodule-Update fehlgeschlagen.');
      this.submoduleFeedback.set({ title: 'Submodules aktualisieren', ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.updatingSubmodules.set(false);
    }
  }
}
