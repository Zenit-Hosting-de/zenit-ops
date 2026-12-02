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
import { RouterLink } from '@angular/router';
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
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ForgeSyncApiService } from '../../core/forge-sync-api.service';
import { GitSyncStatus } from '../../core/forge-sync.models';
import { ForgeInstance } from '../../core/forge.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import { extractError } from '../../core/utils/error.util';
import { ActionFeedback } from './git-ui.utils';

@Component({
  selector: 'app-git-tags-panel',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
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
    ZSelect,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gtp-section { display: grid; gap: var(--space-3); min-width: 0; }
    .gtp-form-grid { display: grid; gap: var(--space-3); grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); align-items: end; }
    .gtp-row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
    .gtp-auth-box {
      display: grid; gap: var(--space-2); padding: var(--space-3);
      background: var(--surface-raised); border: 1px solid var(--border); border-radius: var(--radius-sm);
    }
    .gtp-inline-danger {
      display: grid; gap: var(--space-3); padding: var(--space-3);
      background: var(--danger-subtle); border: 1px solid var(--danger); border-radius: var(--radius-sm);
    }
    .gtp-output-box {
      display: grid; gap: var(--space-2); padding: var(--space-3);
      background: var(--surface-raised); border: 1px solid var(--border); border-radius: var(--radius-sm);
    }
    .gtp-output-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-2); }
    .gtp-output-pre {
      margin: 0; padding: var(--space-3); background: var(--bg); border: 1px solid var(--border);
      border-radius: var(--radius-sm); white-space: pre-wrap; word-break: break-word; overflow: auto;
      max-height: calc(var(--space-9) * 3); color: var(--text);
    }
    .gtp-hint { margin: 0; color: var(--text-muted); }
  `,
  template: `
    <z-panel title="Git-Tags erstellen, pushen &amp; löschen">
      <div class="z-cluster" zPanelActions>
        <z-badge status="neutral">{{ localTags().length }} Tag(s) lokal</z-badge>
        @if (syncStatus()?.latestTag; as latest) {
          <z-badge status="info">Aktuellster Tag: {{ latest }}</z-badge>
        }
        <a zBtn="ghost" size="sm" routerLink="/releases">
          <z-icon name="new_releases" size="sm" />
          Release Studio
        </a>
        <button zBtn="secondary" size="sm" type="button" [loading]="loadingSyncStatus()" (click)="loadSyncStatus()">
          <z-icon name="refresh" size="sm" />
          Aktualisieren
        </button>
      </div>

      <div class="gtp-section">
        @if (syncStatusError()) {
          <z-alert status="danger" title="Tag-Status konnte nicht geladen werden" icon="error">
            {{ syncStatusError() }}
          </z-alert>
        }

        <div class="gtp-form-grid">
          <z-field
            label="Forge-Instanz (Override für Remote-Aktionen)"
            for="gtp-instance-override"
            hint="Wird beim Tag-Push und beim Remote-Löschen mit Token verwendet"
          >
            <z-select>
              <select
                id="gtp-instance-override"
                name="selectedInstanceIdTag"
                [ngModel]="selectedInstanceId()"
                (ngModelChange)="selectedInstanceId.set($event)"
              >
                <option value="">Standard: Automatisch erkannt</option>
                @for (inst of instances(); track inst.id) {
                  <option [value]="inst.id">
                    {{ inst.name }} ({{ inst.provider }} · {{ inst.baseUrl }}){{ inst.hasToken ? '' : ' · ohne Token' }}
                  </option>
                }
              </select>
            </z-select>
          </z-field>

          <div class="gtp-auth-box">
            <z-checkbox [checked]="useTokenHttps()" (checkedChange)="useTokenHttps.set($event)">
              Token-Auth über HTTPS erzwingen
            </z-checkbox>
            <p class="caption gtp-hint">
              Ermöglicht Tag-Push und Remote-Tag-Löschung auch für SSH-Remotes direkt über den gespeicherten Forge-PAT.
            </p>
          </div>
        </div>

        <form class="gtp-section" (ngSubmit)="runCreateTag()">
          <div class="gtp-form-grid">
            <z-field label="Tag-Name" for="gtp-tag-name" hint="z. B. v1.4.0">
              <input
                zInput
                id="gtp-tag-name"
                name="tagName"
                type="text"
                placeholder="v1.0.0"
                [ngModel]="tagName()"
                (ngModelChange)="tagName.set($event)"
              />
            </z-field>

            <z-field label="Ziel-Ref / Commit (optional)" for="gtp-tag-target" hint="Leer lassen für aktuellen HEAD">
              <input
                zInput
                id="gtp-tag-target"
                name="tagTargetRef"
                type="text"
                placeholder="HEAD"
                [ngModel]="tagTargetRef()"
                (ngModelChange)="tagTargetRef.set($event)"
              />
            </z-field>

            <z-field label="Tag-Nachricht (optional)" for="gtp-tag-message" hint="Empfohlen für Annotated Tags">
              <input
                zInput
                id="gtp-tag-message"
                name="tagMessage"
                type="text"
                placeholder="Release v1.0.0"
                [ngModel]="tagMessage()"
                (ngModelChange)="tagMessage.set($event)"
              />
            </z-field>
          </div>

          <div class="gtp-row" role="group" aria-label="Tag-Optionen">
            <z-checkbox [checked]="tagAnnotated()" (checkedChange)="tagAnnotated.set($event)">
              Annotated Tag (-a)
            </z-checkbox>
            <z-checkbox [checked]="tagPush()" (checkedChange)="tagPush.set($event)">
              Direkt zum Remote pushen (mit Token)
            </z-checkbox>
          </div>

          <div class="gtp-row">
            <button zBtn="primary" type="submit" [loading]="creatingTag()" [disabled]="!tagName().trim() || creatingTag()">
              <z-icon name="local_offer" size="sm" />
              {{ tagPush() ? 'Tag erstellen &amp; pushen' : 'Tag lokal erstellen' }}
            </button>
          </div>
        </form>

        @if (deletingTagName(); as delTag) {
          <div class="gtp-inline-danger" role="alertdialog" aria-label="Tag löschen">
            <span class="title-sm">Tag „{{ delTag }}“ löschen</span>
            <div class="gtp-row">
              <z-checkbox [checked]="deleteTagRemote()" (checkedChange)="deleteTagRemote.set($event)">
                Auch auf Remote löschen (mit Token)
              </z-checkbox>
            </div>
            @if (deleteTagRemote()) {
              <div class="gtp-form-grid">
                <z-field label="Remote-Name" for="gtp-del-remote">
                  <input
                    zInput
                    id="gtp-del-remote"
                    name="deleteTagRemoteName"
                    type="text"
                    placeholder="origin"
                    [ngModel]="deleteTagRemoteName()"
                    (ngModelChange)="deleteTagRemoteName.set($event)"
                  />
                </z-field>
              </div>
            }
            <div class="gtp-row">
              <button zBtn="danger" size="sm" type="button" [loading]="deletingTagBusy()" (click)="confirmDeleteTag(delTag)">
                <z-icon name="delete" size="sm" />
                Tag löschen bestätigen
              </button>
              <button zBtn="ghost" size="sm" type="button" [disabled]="deletingTagBusy()" (click)="cancelDeleteTag()">
                Abbrechen
              </button>
            </div>
          </div>
        }

        @if (tagFeedback(); as fb) {
          <div class="gtp-output-box" role="region" aria-label="Tag-Aktionsausgabe">
            <div class="gtp-output-head">
              <div class="z-cluster">
                <z-icon name="local_offer" size="sm" />
                <span class="title-sm">{{ fb.title }}</span>
                <z-badge [status]="fb.ok ? 'success' : 'danger'" [dot]="true">
                  {{ fb.ok ? 'Erfolgreich' : 'Fehlgeschlagen' }}
                </z-badge>
              </div>
              <button zBtn="ghost" size="sm" type="button" (click)="tagFeedback.set(null)">
                <z-icon name="close" size="sm" />
                Schließen
              </button>
            </div>
            @if (fb.error) {
              <z-alert status="danger" title="Fehler" icon="error">{{ fb.error }}</z-alert>
            }
            @if (fb.output) {
              <pre class="gtp-output-pre mono-sm">{{ fb.output }}</pre>
            }
          </div>
        }

        @if (localTags().length === 0 && !loadingSyncStatus()) {
          <z-empty-state title="Keine lokalen Tags vorhanden">
            Erstelle oben einen neuen Git-Tag, um Releases oder Meilensteine zu markieren.
          </z-empty-state>
        } @else if (localTags().length > 0) {
          <z-table-container ariaLabel="Lokale Git-Tags">
            <table zTable>
              <thead>
                <tr>
                  <th>Tag</th>
                  <th>Hinweis</th>
                  <th>Aktion</th>
                </tr>
              </thead>
              <tbody>
                @for (tag of localTags(); track tag) {
                  <tr>
                    <td class="mono-sm">{{ tag }}</td>
                    <td>
                      @if (tag === syncStatus()?.latestTag) {
                        <z-badge status="info">Neuester Tag</z-badge>
                      } @else {
                        <z-badge status="neutral">Lokal</z-badge>
                      }
                    </td>
                    <td>
                      <button zBtn="danger" size="sm" type="button" [disabled]="deletingTagBusy()" (click)="startDeleteTag(tag)">
                        <z-icon name="delete" size="sm" />
                        Löschen
                      </button>
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </z-table-container>
        }
      </div>
    </z-panel>
  `,
})
export class GitTagsPanelComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly instances = input<ForgeInstance[]>([]);
  readonly mutated = output<void>();

  private readonly gitClient = inject(GitClientApiService);
  private readonly forgeSync = inject(ForgeSyncApiService);
  private readonly toast = inject(ZToast);

  readonly selectedInstanceId = signal<string>('');
  readonly useTokenHttps = signal<boolean>(false);

  readonly syncStatus = signal<GitSyncStatus | null>(null);
  readonly loadingSyncStatus = signal<boolean>(false);
  readonly syncStatusError = signal<string>('');

  readonly tagName = signal<string>('');
  readonly tagTargetRef = signal<string>('');
  readonly tagMessage = signal<string>('');
  readonly tagAnnotated = signal<boolean>(true);
  readonly tagPush = signal<boolean>(true);
  readonly creatingTag = signal<boolean>(false);

  readonly deletingTagName = signal<string>('');
  readonly deleteTagRemote = signal<boolean>(false);
  readonly deleteTagRemoteName = signal<string>('origin');
  readonly deletingTagBusy = signal<boolean>(false);
  readonly tagFeedback = signal<ActionFeedback | null>(null);

  readonly localTags = computed<string[]>(() => this.syncStatus()?.localTags ?? []);

  private reqSeq = 0;
  private lastContextKey = '';

  constructor() {
    effect(() => {
      const list = this.instances();
      const selected = this.selectedInstanceId();
      if (selected && !list.some((inst) => inst.id === selected)) {
        this.selectedInstanceId.set('');
      }
    });

    effect(() => {
      const wsId = this.workspaceId();
      const lid = this.layerId();
      const key = `${wsId}::${lid}`;
      if (key === this.lastContextKey) return;
      this.lastContextKey = key;
      untracked(() => {
        this.deletingTagName.set('');
        this.tagFeedback.set(null);
        if (wsId) void this.loadSyncStatus(wsId, lid);
        else this.syncStatus.set(null);
      });
    });
  }

  async loadSyncStatus(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.reqSeq;
    this.loadingSyncStatus.set(true);
    this.syncStatusError.set('');
    try {
      const status = await this.forgeSync.getSyncStatus(wsId, {
        layerId: lid || undefined,
        instanceId: this.selectedInstanceId() || undefined,
      });
      if (seq !== this.reqSeq) return;
      this.syncStatus.set(status);
    } catch (err: unknown) {
      if (seq !== this.reqSeq) return;
      this.syncStatusError.set(extractError(err, 'Tag-Status konnte nicht geladen werden.'));
    } finally {
      if (seq === this.reqSeq) this.loadingSyncStatus.set(false);
    }
  }

  async runCreateTag(): Promise<void> {
    const name = this.tagName().trim();
    const targetRef = this.tagTargetRef().trim();
    const message = this.tagMessage().trim();
    if (!this.workspaceId() || !name || this.creatingTag()) return;
    this.creatingTag.set(true);
    try {
      const res = await this.forgeSync.createTag(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        tagName: name,
        targetRef: targetRef || undefined,
        message: message || undefined,
        annotated: this.tagAnnotated(),
        push: this.tagPush(),
        useTokenHttps: this.useTokenHttps(),
      });
      this.tagFeedback.set({ title: `Tag „${name}“ erstellen`, ok: res.ok, output: res.output, error: res.error });
      if (res.ok) {
        this.tagName.set('');
        this.tagTargetRef.set('');
        this.tagMessage.set('');
        this.toast.success(
          res.pushed ? `Tag „${res.tagName}“ erstellt und zum Remote gepusht.` : `Tag „${res.tagName}“ lokal erstellt.`,
        );
        this.mutated.emit();
        await this.loadSyncStatus();
      } else {
        this.toast.error(res.error || `Tag „${name}“ konnte nicht erstellt werden.`);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Tag „${name}“ konnte nicht erstellt werden.`);
      this.tagFeedback.set({ title: `Tag „${name}“ erstellen`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.creatingTag.set(false);
    }
  }

  startDeleteTag(tag: string): void {
    this.deletingTagName.set(tag);
    this.deleteTagRemote.set(false);
    this.deleteTagRemoteName.set(this.syncStatus()?.remoteName || 'origin');
  }

  cancelDeleteTag(): void {
    this.deletingTagName.set('');
    this.deleteTagRemote.set(false);
  }

  async confirmDeleteTag(tag: string): Promise<void> {
    if (!this.workspaceId() || !tag || this.deletingTagBusy()) return;
    this.deletingTagBusy.set(true);
    try {
      const res = await this.gitClient.deleteTag(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        tagName: tag,
        deleteRemote: this.deleteTagRemote(),
        remote: this.deleteTagRemoteName().trim() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        useTokenHttps: this.useTokenHttps(),
      });
      const overallOk = (res.local?.success ?? true) && (res.remote ? res.remote.ok : true);
      const outputs = [res.local?.output, res.remote?.output].filter(Boolean).join('\n');
      const errors = [res.local?.error, res.remote?.error].filter(Boolean).join('\n');
      this.tagFeedback.set({
        title: `Tag „${tag}“ löschen`,
        ok: overallOk,
        output: outputs || undefined,
        error: errors || undefined,
      });

      if (overallOk) {
        const deletedRemote = this.deleteTagRemote();
        this.cancelDeleteTag();
        this.toast.success(
          deletedRemote ? `Tag „${tag}“ lokal und auf Remote gelöscht.` : `Tag „${tag}“ lokal gelöscht.`,
        );
        this.mutated.emit();
      } else {
        this.toast.error(errors || `Tag „${tag}“ konnte nicht vollständig gelöscht werden.`);
      }
      await this.loadSyncStatus();
    } catch (err: unknown) {
      const msg = extractError(err, `Tag „${tag}“ konnte nicht gelöscht werden.`);
      this.tagFeedback.set({ title: `Tag „${tag}“ löschen`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.deletingTagBusy.set(false);
    }
  }
}
