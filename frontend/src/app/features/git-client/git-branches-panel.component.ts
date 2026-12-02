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
import { ForgeSyncApiService } from '../../core/forge-sync-api.service';
import { ForgeInstance } from '../../core/forge.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import { LocalBranchInfo } from '../../core/git-client.models';
import { extractError } from '../../core/utils/error.util';
import { GitBranchDialogsComponent } from './git-branch-dialogs.component';
import { ActionFeedback, shortSha, stripRemotePrefix, trackStatusBadge } from './git-ui.utils';

@Component({
  selector: 'app-git-branches-panel',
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
    GitBranchDialogsComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gbp-stack { display: grid; gap: var(--space-4); min-width: 0; }
    .gbp-section { display: grid; gap: var(--space-3); min-width: 0; }
    .gbp-form-grid { display: grid; gap: var(--space-3); grid-template-columns: repeat(auto-fit, minmax(210px, 1fr)); align-items: end; }
    .gbp-toolbar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-3); }
    .gbp-row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
    .gbp-cell-stack { display: grid; gap: var(--space-1); min-width: 0; }
    .gbp-output-box {
      display: grid; gap: var(--space-2); padding: var(--space-3);
      background: var(--surface-raised); border: 1px solid var(--border); border-radius: var(--radius-sm);
    }
    .gbp-output-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-2); }
    .gbp-output-pre {
      margin: 0; padding: var(--space-3); background: var(--bg); border: 1px solid var(--border);
      border-radius: var(--radius-sm); white-space: pre-wrap; word-break: break-word; overflow: auto;
      max-height: calc(var(--space-9) * 3); color: var(--text);
    }
  `,
  template: `
    <div class="gbp-stack">
      <z-panel title="Neuen Branch erstellen">
        <form class="gbp-form-grid" (ngSubmit)="createAndCheckoutBranch()">
          <z-field label="Neuer Branch-Name" for="gbp-new-branch" hint="Erstellt den Branch lokal und checkt ihn direkt aus">
            <input
              zInput
              id="gbp-new-branch"
              name="newBranchName"
              type="text"
              placeholder="feature/mein-feature"
              [ngModel]="newBranchName()"
              (ngModelChange)="newBranchName.set($event)"
            />
          </z-field>

          <z-field label="Startpunkt / Basis-Ref (optional)" for="gbp-new-start" hint="Leer lassen für aktuellen HEAD">
            <input
              zInput
              id="gbp-new-start"
              name="newBranchStartPoint"
              type="text"
              placeholder="main"
              [ngModel]="newBranchStartPoint()"
              (ngModelChange)="newBranchStartPoint.set($event)"
            />
          </z-field>

          <div class="gbp-row">
            <button
              zBtn="primary"
              type="submit"
              [loading]="creatingBranch()"
              [disabled]="!newBranchName().trim() || creatingBranch() || !!branchActionKey()"
            >
              <z-icon name="add" size="sm" />
              Erstellen &amp; auschecken
            </button>
          </div>
        </form>
      </z-panel>

      <z-panel title="Branches, Merge &amp; Rebase">
        <div class="z-cluster" zPanelActions>
          @if (currentBranchName()) {
            <z-badge status="success" [dot]="true">Aktiv: {{ currentBranchName() }}</z-badge>
          }
          <z-badge status="neutral">{{ filteredBranches().length }} Branch(es)</z-badge>
          <button zBtn="secondary" size="sm" type="button" [loading]="loadingBranches()" (click)="loadBranches()">
            <z-icon name="refresh" size="sm" />
            Aktualisieren
          </button>
        </div>

        <div class="gbp-section">
          <div class="gbp-toolbar">
            <div class="gbp-row">
              <input
                zInput
                aria-label="Branches filtern"
                name="branchSearch"
                type="text"
                placeholder="Branches durchsuchen..."
                [ngModel]="branchSearch()"
                (ngModelChange)="branchSearch.set($event)"
              />
              <z-checkbox [checked]="showRemoteBranches()" (checkedChange)="showRemoteBranches.set($event)">
                Remote-Branches anzeigen
              </z-checkbox>
            </div>

            <div class="gbp-row" role="group" aria-label="Merge-Optionen">
              <span class="caption z-muted">Merge-Optionen:</span>
              <z-checkbox [checked]="mergeNoFf()" (checkedChange)="onMergeNoFfChange($event)">--no-ff</z-checkbox>
              <z-checkbox [checked]="mergeSquash()" (checkedChange)="onMergeSquashChange($event)">--squash</z-checkbox>
            </div>
          </div>

          @if (branchesError()) {
            <z-alert status="danger" title="Branches konnten nicht geladen werden" icon="error">
              {{ branchesError() }}
            </z-alert>
          }

          <app-git-branch-dialogs
            [workspaceId]="workspaceId()"
            [layerId]="layerId()"
            [instances]="instances()"
            [renamingBranch]="renamingBranch()"
            [deletingBranch]="deletingBranch()"
            (cancelRename)="renamingBranch.set('')"
            (cancelDelete)="deletingBranch.set(null)"
            (feedback)="branchFeedback.set($event)"
            (completed)="onDialogCompleted()"
          />

          @if (branchFeedback(); as fb) {
            <div class="gbp-output-box" role="region" aria-label="Branch-Aktionsausgabe">
              <div class="gbp-output-head">
                <div class="z-cluster">
                  <z-icon name="terminal" size="sm" />
                  <span class="title-sm">{{ fb.title }}</span>
                  <z-badge [status]="fb.ok ? 'success' : 'danger'" [dot]="true">
                    {{ fb.ok ? 'Erfolgreich' : 'Fehlgeschlagen' }}
                  </z-badge>
                </div>
                <button zBtn="ghost" size="sm" type="button" (click)="branchFeedback.set(null)">
                  <z-icon name="close" size="sm" />
                  Schließen
                </button>
              </div>
              @if (fb.error) {
                <z-alert status="danger" title="Fehler" icon="error">{{ fb.error }}</z-alert>
              }
              @if (fb.output) {
                <pre class="gbp-output-pre mono-sm">{{ fb.output }}</pre>
              }
            </div>
          }

          @if (filteredBranches().length === 0 && !loadingBranches()) {
            <z-empty-state title="Keine Branches gefunden">
              Es wurden keine passenden lokalen oder Remote-Branches gefunden.
            </z-empty-state>
          } @else if (filteredBranches().length > 0) {
            <z-table-container ariaLabel="Lokale und Remote-Branches">
              <table zTable>
                <thead>
                  <tr>
                    <th>Branch</th>
                    <th>Upstream &amp; Tracking</th>
                    <th>Letzter Commit</th>
                    <th>Aktionen</th>
                  </tr>
                </thead>
                <tbody>
                  @for (b of filteredBranches(); track b.fullRef) {
                    <tr>
                      <td>
                        <div class="gbp-row">
                          <span class="mono-sm">{{ b.name }}</span>
                          @if (b.current) {
                            <z-badge status="success" [dot]="true">Aktiv</z-badge>
                          }
                          <z-badge [status]="b.remote ? 'neutral' : 'info'">{{ b.remote ? 'Remote' : 'Lokal' }}</z-badge>
                        </div>
                      </td>
                      <td>
                        <div class="gbp-cell-stack">
                          <span class="mono-sm z-muted">{{ b.upstream || '—' }}</span>
                          @if (b.trackStatus) {
                            <div><z-badge [status]="trackBadgeFn(b.trackStatus)">{{ b.trackStatus }}</z-badge></div>
                          }
                        </div>
                      </td>
                      <td>
                        <div class="gbp-cell-stack">
                          <div class="gbp-row">
                            @if (b.commitSha) {
                              <span class="mono-sm">{{ shortShaFn(b.commitSha) }}</span>
                            }
                            <span class="body-sm">{{ b.commitSubject || '—' }}</span>
                          </div>
                          @if (b.commitDate) {
                            <span class="caption z-muted">{{ b.commitDate }}</span>
                          }
                        </div>
                      </td>
                      <td>
                        <div class="gbp-row">
                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            [loading]="branchActionKey() === 'checkout:' + b.fullRef"
                            [disabled]="b.current || !!branchActionKey()"
                            (click)="checkoutBranch(b)"
                          >
                            <z-icon name="swap_horiz" size="sm" />
                            Checkout
                          </button>

                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            [loading]="branchActionKey() === 'merge:' + b.fullRef"
                            [disabled]="b.current || !!branchActionKey()"
                            (click)="runMergeBranch(b)"
                          >
                            <z-icon name="call_merge" size="sm" />
                            Merge
                          </button>

                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            [loading]="branchActionKey() === 'rebase:' + b.fullRef"
                            [disabled]="b.current || !!branchActionKey()"
                            (click)="runRebaseBranch(b)"
                          >
                            <z-icon name="compare_arrows" size="sm" />
                            Rebase
                          </button>

                          @if (!b.remote) {
                            <button zBtn="ghost" size="sm" type="button" [disabled]="!!branchActionKey()" (click)="startRename(b.name)">
                              <z-icon name="edit" size="sm" />
                              Umbenennen
                            </button>
                          }

                          <button zBtn="danger" size="sm" type="button" [disabled]="b.current || !!branchActionKey()" (click)="startDelete(b)">
                            <z-icon name="delete" size="sm" />
                            Löschen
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
    </div>
  `,
})
export class GitBranchesPanelComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly instances = input<ForgeInstance[]>([]);
  readonly mutated = output<void>();

  private readonly gitClient = inject(GitClientApiService);
  private readonly forgeSync = inject(ForgeSyncApiService);
  private readonly toast = inject(ZToast);

  readonly branches = signal<LocalBranchInfo[]>([]);
  readonly loadingBranches = signal<boolean>(false);
  readonly branchesError = signal<string>('');
  readonly branchSearch = signal<string>('');
  readonly showRemoteBranches = signal<boolean>(true);

  readonly newBranchName = signal<string>('');
  readonly newBranchStartPoint = signal<string>('');
  readonly creatingBranch = signal<boolean>(false);

  readonly mergeNoFf = signal<boolean>(false);
  readonly mergeSquash = signal<boolean>(false);
  readonly branchActionKey = signal<string>('');
  readonly branchFeedback = signal<ActionFeedback | null>(null);

  readonly renamingBranch = signal<string>('');
  readonly deletingBranch = signal<LocalBranchInfo | null>(null);

  readonly shortShaFn = shortSha;
  readonly trackBadgeFn = trackStatusBadge;

  readonly currentBranchName = computed<string>(() => this.branches().find((b) => b.current)?.name ?? '');

  readonly filteredBranches = computed<LocalBranchInfo[]>(() => {
    const q = this.branchSearch().trim().toLowerCase();
    const showRemote = this.showRemoteBranches();
    return this.branches()
      .filter((b) => (showRemote ? true : !b.remote))
      .filter((b) => {
        if (!q) return true;
        return (
          b.name.toLowerCase().includes(q) ||
          (b.upstream ?? '').toLowerCase().includes(q) ||
          (b.commitSubject ?? '').toLowerCase().includes(q)
        );
      })
      .sort((a, b) => {
        if (a.current !== b.current) return a.current ? -1 : 1;
        if (a.remote !== b.remote) return a.remote ? 1 : -1;
        return a.name.localeCompare(b.name);
      });
  });

  private reqSeq = 0;
  private lastContextKey = '';

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const lid = this.layerId();
      const key = `${wsId}::${lid}`;
      if (key === this.lastContextKey) return;
      this.lastContextKey = key;
      untracked(() => {
        this.renamingBranch.set('');
        this.deletingBranch.set(null);
        this.branchFeedback.set(null);
        if (wsId) void this.loadBranches(wsId, lid);
        else this.branches.set([]);
      });
    });
  }

  startRename(name: string): void {
    this.deletingBranch.set(null);
    this.renamingBranch.set(name);
  }

  startDelete(b: LocalBranchInfo): void {
    this.renamingBranch.set('');
    this.deletingBranch.set(b);
  }

  onDialogCompleted(): void {
    this.mutated.emit();
    void this.loadBranches();
  }

  async loadBranches(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.reqSeq;
    this.loadingBranches.set(true);
    this.branchesError.set('');
    try {
      const res = await this.gitClient.listBranches(wsId, lid || undefined);
      if (seq !== this.reqSeq) return;
      this.branches.set(res.branches ?? []);
    } catch (err: unknown) {
      if (seq !== this.reqSeq) return;
      this.branchesError.set(extractError(err, 'Branches konnten nicht geladen werden.'));
    } finally {
      if (seq === this.reqSeq) this.loadingBranches.set(false);
    }
  }

  onMergeNoFfChange(checked: boolean): void {
    this.mergeNoFf.set(checked);
    if (checked && this.mergeSquash()) this.mergeSquash.set(false);
  }

  onMergeSquashChange(checked: boolean): void {
    this.mergeSquash.set(checked);
    if (checked && this.mergeNoFf()) this.mergeNoFf.set(false);
  }

  async createAndCheckoutBranch(): Promise<void> {
    const branch = this.newBranchName().trim();
    const startPoint = this.newBranchStartPoint().trim();
    if (!this.workspaceId() || !branch || this.creatingBranch()) return;
    this.creatingBranch.set(true);
    try {
      const res = await this.forgeSync.switchBranch(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        branch,
        create: true,
        startPoint: startPoint || undefined,
      });
      this.branchFeedback.set({ title: `Branch „${branch}“ erstellen`, ok: res.ok, output: res.output, error: res.error });
      if (res.ok) {
        this.newBranchName.set('');
        this.newBranchStartPoint.set('');
        this.toast.success(`Branch „${branch}“ erstellt und ausgecheckt.`);
        this.mutated.emit();
        await this.loadBranches();
      } else {
        this.toast.error(res.error || `Branch „${branch}“ konnte nicht erstellt werden.`);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Branch „${branch}“ konnte nicht erstellt werden.`);
      this.branchFeedback.set({ title: `Branch „${branch}“ erstellen`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.creatingBranch.set(false);
    }
  }

  async checkoutBranch(b: LocalBranchInfo): Promise<void> {
    if (!this.workspaceId() || b.current || this.branchActionKey()) return;
    const targetBranch = b.remote ? stripRemotePrefix(b.name) : b.name;
    this.branchActionKey.set(`checkout:${b.fullRef}`);
    try {
      const res = await this.forgeSync.switchBranch(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        branch: targetBranch,
        create: false,
      });
      this.branchFeedback.set({ title: `Checkout „${targetBranch}“`, ok: res.ok, output: res.output, error: res.error });
      if (res.ok) {
        this.toast.success(`Auf Branch „${targetBranch}“ gewechselt.`);
        this.mutated.emit();
        await this.loadBranches();
      } else {
        this.toast.error(res.error || `Checkout von „${targetBranch}“ fehlgeschlagen.`);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Checkout von „${targetBranch}“ fehlgeschlagen.`);
      this.branchFeedback.set({ title: `Checkout „${targetBranch}“`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.branchActionKey.set('');
    }
  }

  async runMergeBranch(b: LocalBranchInfo): Promise<void> {
    if (!this.workspaceId() || b.current || this.branchActionKey()) return;
    this.branchActionKey.set(`merge:${b.fullRef}`);
    try {
      const res = await this.gitClient.mergeBranch(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        branch: b.name,
        noFf: this.mergeNoFf(),
        squash: this.mergeSquash(),
      });
      this.branchFeedback.set({ title: `Merge „${b.name}“`, ok: res.success, output: res.output, error: res.error });
      if (res.success) {
        this.toast.success(`Branch „${b.name}“ erfolgreich gemergt.`);
        this.mutated.emit();
        await this.loadBranches();
      } else {
        this.toast.error(res.error || `Merge von „${b.name}“ fehlgeschlagen.`);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Merge von „${b.name}“ fehlgeschlagen.`);
      this.branchFeedback.set({ title: `Merge „${b.name}“`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.branchActionKey.set('');
    }
  }

  async runRebaseBranch(b: LocalBranchInfo): Promise<void> {
    if (!this.workspaceId() || b.current || this.branchActionKey()) return;
    this.branchActionKey.set(`rebase:${b.fullRef}`);
    try {
      const res = await this.gitClient.rebaseBranch(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        onto: b.name,
      });
      this.branchFeedback.set({ title: `Rebase auf „${b.name}“`, ok: res.success, output: res.output, error: res.error });
      if (res.success) {
        this.toast.success(`Aktueller Branch erfolgreich auf „${b.name}“ rebased.`);
        this.mutated.emit();
        await this.loadBranches();
      } else {
        this.toast.error(res.error || `Rebase auf „${b.name}“ fehlgeschlagen.`);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Rebase auf „${b.name}“ fehlgeschlagen.`);
      this.branchFeedback.set({ title: `Rebase auf „${b.name}“`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.branchActionKey.set('');
    }
  }
}
