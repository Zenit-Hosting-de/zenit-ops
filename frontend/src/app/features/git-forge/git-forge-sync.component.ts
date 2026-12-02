import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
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
import {
  ForgeBranchesResponse,
  GitSyncResult,
  GitSyncStatus,
  TagResult,
} from '../../core/forge-sync.models';
import { DetectedForgeRepo, ForgeInstance } from '../../core/forge.models';

interface BranchRow {
  name: string;
  isCurrent: boolean;
  isLocal: boolean;
  isRemote: boolean;
  isDefault: boolean;
  protected: boolean;
  commitSha?: string;
}

@Component({
  selector: 'app-git-forge-sync',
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
    ZSelect,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .sync-stack {
      display: grid;
      gap: var(--space-4);
      min-width: 0;
    }

    .sync-section-stack {
      display: grid;
      gap: var(--space-3);
      min-width: 0;
    }

    .sync-two-col {
      display: grid;
      gap: var(--space-4);
      grid-template-columns: minmax(0, 1fr);
      align-items: start;
    }

    @media (min-width: 960px) {
      .sync-two-col {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .sync-form-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 720px) {
      .sync-form-grid {
        grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
      }
    }

    .sync-status-card {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .sync-badge-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .sync-meta-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .sync-remote-url {
      color: var(--text-muted);
      word-break: break-all;
    }

    .sync-checks-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-3);
    }

    .sync-actions-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .sync-output-box {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .sync-output-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .sync-output-pre {
      margin: 0;
      padding: var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      font-family: var(--font-mono);
      overflow: auto;
      max-height: calc(var(--space-9) * 3.5);
      white-space: pre-wrap;
      word-break: break-word;
      color: var(--text);
    }

    .sync-tag-list {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .sync-link {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      color: var(--info);
      text-decoration: none;
    }

    .sync-link:hover {
      text-decoration: underline;
    }

    .sync-hint {
      margin: 0;
      color: var(--text-muted);
    }

    .sync-auth-box {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }
  `,
  template: `
    <div class="sync-stack">
      <!-- 1. Sync-Status & Token-Authentifizierung -->
      <z-panel title="Git Sync-Status &amp; Token-Authentifizierung">
        <div class="z-cluster" zPanelActions>
          @if (effectiveFullPath()) {
            <z-badge status="neutral">
              {{ effectiveProviderLabel() }} · {{ effectiveFullPath() }}
            </z-badge>
          }
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="loadingStatus() || loadingBranches()"
            [disabled]="!workspaceId()"
            (click)="refreshAll()"
          >
            <z-icon name="refresh" size="sm" />
            Aktualisieren
          </button>
        </div>

        <div class="sync-section-stack">
          @if (!workspaceId()) {
            <z-empty-state title="Kein Workspace ausgewählt">
              Wähle zuerst einen Workspace aus, um den Git-Synchronisationsstatus, Branches und Tags zu verwalten.
            </z-empty-state>
          } @else {
            @if (statusError()) {
              <z-alert status="danger" title="Sync-Status konnte nicht geladen werden" icon="error">
                {{ statusError() }}
              </z-alert>
            }

            @if (syncStatus(); as st) {
              @if (!st.isGitRepo) {
                <z-alert status="warning" title="Kein Git-Repository erkannt" icon="warning">
                  {{ st.error || 'Der ausgewählte Workspace-Pfad ist kein initialisiertes Git-Repository.' }}
                </z-alert>
              } @else {
                @if (st.error) {
                  <z-alert status="warning" title="Hinweis zum Repository-Status" icon="warning">
                    {{ st.error }}
                  </z-alert>
                }

                <div class="sync-status-card">
                  <div class="sync-badge-row" aria-label="Git-Status-Übersicht">
                    <z-badge status="info">
                      Branch: {{ st.branch || 'HEAD detached' }}
                    </z-badge>

                    <z-badge [status]="st.upstream ? 'neutral' : 'warning'">
                      Upstream: {{ st.upstream || 'Kein Upstream' }}
                    </z-badge>

                    <z-badge [status]="st.ahead > 0 ? 'info' : 'neutral'">
                      ↑ {{ st.ahead }}
                    </z-badge>

                    <z-badge [status]="st.behind > 0 ? 'warning' : 'neutral'">
                      ↓ {{ st.behind }}
                    </z-badge>

                    <z-badge
                      [status]="st.clean && st.dirtyCount === 0 ? 'success' : 'warning'"
                      [dot]="true"
                    >
                      {{ st.clean && st.dirtyCount === 0 ? 'Sauber' : st.dirtyCount + ' geändert' }}
                    </z-badge>

                    <z-badge [status]="st.latestTag ? 'info' : 'neutral'">
                      Tag: {{ st.latestTag || 'Kein Tag' }}
                    </z-badge>

                    <z-badge [status]="authModeBadgeStatus(st.authMode)" [dot]="true">
                      {{ authModeLabel(st.authMode) }}
                    </z-badge>
                  </div>

                  <div class="sync-meta-row">
                    <div class="z-cluster">
                      <span class="caption z-muted">
                        Remote ({{ st.remoteName || 'origin' }}):
                      </span>
                      <span class="mono-sm sync-remote-url">
                        {{ st.remoteUrl || 'Kein Remote konfiguriert' }}
                      </span>
                    </div>

                    <div class="z-cluster">
                      @if (st.instanceName) {
                        <z-badge status="neutral">{{ st.instanceName }}</z-badge>
                      }
                      @if (st.webUrl) {
                        <a
                          class="sync-link mono-sm"
                          [href]="st.webUrl"
                          target="_blank"
                          rel="noopener noreferrer"
                        >
                          Remote öffnen
                          <z-icon name="open_in_new" size="sm" />
                        </a>
                      }
                    </div>
                  </div>
                </div>
              }
            }

            <div class="sync-form-grid">
              <z-field
                label="Forge-Instanz (Override)"
                for="sync-instance-override"
                hint="Standardmäßig wird die passende GitHub-/GitLab-Instanz automatisch über die Remote-URL erkannt."
              >
                <z-select>
                  <select
                    id="sync-instance-override"
                    name="selectedInstanceId"
                    [ngModel]="selectedInstanceId()"
                    (ngModelChange)="onInstanceOverrideChange($event)"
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

              <div class="sync-auth-box">
                <z-checkbox
                  [checked]="useTokenHttps()"
                  (checkedChange)="useTokenHttps.set($event)"
                >
                  Token-Auth über HTTPS erzwingen
                </z-checkbox>
                <p class="caption sync-hint">
                  Ermöglicht Fetch, Pull, Push und Tag-Push auch für per SSH geklonte Repositories direkt über den gespeicherten GitHub-/GitLab-PAT.
                </p>
              </div>
            </div>
          }
        </div>
      </z-panel>

      @if (workspaceId() && isGitRepoReady()) {
        <!-- 2. Fetch & Pull + 3. Commit & Push -->
        <div class="sync-two-col">
          <!-- Fetch & Pull -->
          <z-panel title="Fetch &amp; Pull (vom Remote holen)">
            <div class="sync-section-stack">
              <div class="sync-checks-row" role="group" aria-label="Fetch- und Pull-Optionen">
                <z-checkbox
                  [checked]="pullRebase()"
                  (checkedChange)="pullRebase.set($event)"
                >
                  Rebase (--rebase)
                </z-checkbox>

                <z-checkbox
                  [checked]="pullAutostash()"
                  (checkedChange)="pullAutostash.set($event)"
                >
                  Autostash
                </z-checkbox>

                <z-checkbox
                  [checked]="fetchPrune()"
                  (checkedChange)="fetchPrune.set($event)"
                >
                  Prune
                </z-checkbox>
              </div>

              <p class="caption sync-hint">
                Fetch aktualisiert Remote-Refs sowie alle Tags. Pull übernimmt neue Remote-Commits in den aktiven Branch.
              </p>

              <div class="sync-actions-row">
                <button
                  zBtn="secondary"
                  type="button"
                  [loading]="fetching()"
                  [disabled]="busySync()"
                  (click)="runFetch()"
                >
                  <z-icon name="cloud_download" size="sm" />
                  Fetch (mit Tags)
                </button>

                <button
                  zBtn="primary"
                  type="button"
                  [loading]="pulling()"
                  [disabled]="busySync()"
                  (click)="runPull()"
                >
                  <z-icon name="download" size="sm" />
                  Pull (mit Token)
                </button>
              </div>
            </div>
          </z-panel>

          <!-- Commit & Push -->
          <z-panel title="Commit &amp; Push (zum Remote hochladen)">
            <form class="sync-section-stack" (ngSubmit)="runPush()">
              <z-field
                label="Commit-Nachricht (optional vor Push committen)"
                for="sync-commit-message"
                [hint]="commitMessageHint()"
              >
                <input
                  zInput
                  id="sync-commit-message"
                  name="commitMessage"
                  type="text"
                  placeholder="z. B. feat: aktualisierte Konfiguration"
                  [ngModel]="commitMessage()"
                  (ngModelChange)="commitMessage.set($event)"
                />
              </z-field>

              <div class="sync-checks-row" role="group" aria-label="Push-Optionen">
                <z-checkbox
                  [checked]="pushSetUpstream()"
                  (checkedChange)="pushSetUpstream.set($event)"
                >
                  Upstream setzen (-u)
                </z-checkbox>

                <z-checkbox
                  [checked]="pushTags()"
                  (checkedChange)="pushTags.set($event)"
                >
                  Tags mitpushen (--tags)
                </z-checkbox>

                <z-checkbox
                  [checked]="pushForceWithLease()"
                  (checkedChange)="pushForceWithLease.set($event)"
                >
                  Force with Lease
                </z-checkbox>
              </div>

              <div class="sync-actions-row">
                <button
                  zBtn="primary"
                  type="submit"
                  [loading]="pushing()"
                  [disabled]="busySync()"
                >
                  <z-icon name="cloud_upload" size="sm" />
                  Push (mit Token)
                </button>
              </div>
            </form>
          </z-panel>
        </div>

        <!-- Live Output Box für letztes GitSyncResult -->
        @if (lastResult(); as res) {
          <div class="sync-output-box" role="region" aria-label="Git-Ausgabe">
            <div class="sync-output-head">
              <div class="z-cluster">
                <z-icon name="terminal" size="sm" />
                <span class="title-sm">
                  Letzte Aktion: {{ operationLabel(res.operation) }}
                </span>
                <z-badge [status]="res.ok ? 'success' : 'danger'" [dot]="true">
                  {{ res.ok ? 'Erfolgreich' : 'Fehlgeschlagen' }}
                </z-badge>
                @if (res.authUsed) {
                  <z-badge [status]="authUsedBadgeStatus(res.authUsed)">
                    Auth: {{ authUsedLabel(res.authUsed) }}
                  </z-badge>
                }
                @if (res.branch) {
                  <z-badge status="neutral">Branch: {{ res.branch }}</z-badge>
                }
                @if (res.commitSha) {
                  <z-badge status="info" [title]="res.commitSha">
                    Commit: {{ shortSha(res.commitSha) }}
                  </z-badge>
                }
              </div>
              <button zBtn="ghost" size="sm" type="button" (click)="clearLastResult()">
                <z-icon name="close" size="sm" />
                Schließen
              </button>
            </div>

            @if (!res.ok || res.error) {
              <z-alert status="danger" title="Git-Operation fehlgeschlagen" icon="error">
                {{ res.error || 'Die Git-Aktion wurde mit einem Fehler beendet.' }}
              </z-alert>
            }

            <pre class="sync-output-pre mono-sm">{{ res.output || 'Keine Git-Ausgabe vorhanden.' }}</pre>
          </div>
        }

        <!-- 4. Branches verwalten -->
        <z-panel title="Branches verwalten">
          <div class="z-cluster" zPanelActions>
            @if (activeBranchName()) {
              <z-badge status="info">Aktiv: {{ activeBranchName() }}</z-badge>
            }
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              [loading]="loadingBranches()"
              (click)="loadBranches()"
            >
              <z-icon name="refresh" size="sm" />
              Branches laden
            </button>
          </div>

          <div class="sync-section-stack">
            <form class="sync-form-grid" (ngSubmit)="createAndSwitchBranch()">
              <z-field
                label="Neuer Branch-Name"
                for="sync-new-branch"
                hint="Erstellt den Branch lokal und wechselt direkt dorthin"
              >
                <input
                  zInput
                  id="sync-new-branch"
                  name="newBranchName"
                  type="text"
                  placeholder="feature/neues-feature"
                  [ngModel]="newBranchName()"
                  (ngModelChange)="newBranchName.set($event)"
                />
              </z-field>

              <z-field
                label="Startpunkt / Basis-Ref (optional)"
                for="sync-branch-startpoint"
                hint="Leer lassen für aktuellen HEAD"
              >
                <input
                  zInput
                  id="sync-branch-startpoint"
                  name="startPoint"
                  type="text"
                  placeholder="main"
                  [ngModel]="startPoint()"
                  (ngModelChange)="startPoint.set($event)"
                />
              </z-field>

              <div class="sync-actions-row">
                <button
                  zBtn="primary"
                  type="submit"
                  [loading]="creatingBranch()"
                  [disabled]="!canCreateBranch()"
                >
                  <z-icon name="add" size="sm" />
                  Erstellen &amp; wechseln
                </button>
              </div>
            </form>

            @if (branchesError()) {
              <z-alert status="warning" title="Remote-Branches eingeschränkt" icon="warning">
                {{ branchesError() }}
              </z-alert>
            }

            @if (branchRows().length === 0 && !loadingBranches()) {
              <z-empty-state title="Keine Branches gefunden">
                Für dieses Repository wurden weder lokale noch Remote-Branches ermittelt.
              </z-empty-state>
            } @else if (branchRows().length > 0) {
              <z-table-container ariaLabel="Lokale und Remote-Branches">
                <table zTable>
                  <thead>
                    <tr>
                      <th>Branch</th>
                      <th>Herkunft</th>
                      <th>Commit</th>
                      <th>Aktion</th>
                    </tr>
                  </thead>
                  <tbody>
                    @for (row of branchRows(); track row.name) {
                      <tr>
                        <td>
                          <div class="z-cluster">
                            <span class="mono-sm">{{ row.name }}</span>
                            @if (row.isCurrent) {
                              <z-badge status="success" [dot]="true">Aktiv</z-badge>
                            }
                            @if (row.isDefault) {
                              <z-badge status="info">Standard</z-badge>
                            }
                            @if (row.protected) {
                              <z-badge status="warning">Geschützt</z-badge>
                            }
                          </div>
                        </td>
                        <td>
                          <z-badge [status]="row.isLocal && row.isRemote ? 'info' : 'neutral'">
                            {{ branchOriginLabel(row) }}
                          </z-badge>
                        </td>
                        <td class="mono-sm z-muted">
                          {{ row.commitSha ? shortSha(row.commitSha) : '—' }}
                        </td>
                        <td>
                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            [loading]="switchingBranch() === row.name"
                            [disabled]="row.isCurrent || !!switchingBranch() || creatingBranch()"
                            (click)="switchToBranch(row.name)"
                          >
                            <z-icon name="swap_horiz" size="sm" />
                            {{ row.isCurrent ? 'Aktiv' : 'Wechseln' }}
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

        <!-- 5. Git-Tags schnell erstellen & pushen -->
        <z-panel title="Git-Tags schnell erstellen &amp; pushen">
          <div class="z-cluster" zPanelActions>
            <z-badge status="neutral">
              {{ localTags().length }} Tag(s) lokal
            </z-badge>
          </div>

          <div class="sync-section-stack">
            @if (localTags().length > 0) {
              <div class="sync-tag-list" aria-label="Lokale Git-Tags">
                @for (tag of localTags(); track tag) {
                  <z-badge [status]="tag === syncStatus()?.latestTag ? 'info' : 'neutral'">
                    {{ tag }}
                  </z-badge>
                }
              </div>
            } @else {
              <p class="body-sm sync-hint">
                Noch keine lokalen Git-Tags in diesem Repository vorhanden.
              </p>
            }

            <form class="sync-section-stack" (ngSubmit)="runCreateTag()">
              <div class="sync-form-grid">
                <z-field label="Tag-Name" for="sync-tag-name" hint="z. B. v1.2.0">
                  <input
                    zInput
                    id="sync-tag-name"
                    name="tagName"
                    type="text"
                    placeholder="v1.0.0"
                    [ngModel]="tagName()"
                    (ngModelChange)="tagName.set($event)"
                  />
                </z-field>

                <z-field
                  label="Tag-Nachricht (optional)"
                  for="sync-tag-message"
                  hint="Empfohlen für Annotated Tags"
                >
                  <input
                    zInput
                    id="sync-tag-message"
                    name="tagMessage"
                    type="text"
                    placeholder="Release v1.0.0"
                    [ngModel]="tagMessage()"
                    (ngModelChange)="tagMessage.set($event)"
                  />
                </z-field>
              </div>

              <div class="sync-checks-row" role="group" aria-label="Tag-Optionen">
                <z-checkbox
                  [checked]="tagAnnotated()"
                  (checkedChange)="tagAnnotated.set($event)"
                >
                  Annotated Tag (-a)
                </z-checkbox>

                <z-checkbox
                  [checked]="tagPush()"
                  (checkedChange)="tagPush.set($event)"
                >
                  Direkt zum Remote pushen (mit Token)
                </z-checkbox>
              </div>

              <div class="sync-actions-row">
                <button
                  zBtn="primary"
                  type="submit"
                  [loading]="creatingTag()"
                  [disabled]="!canCreateTag()"
                >
                  <z-icon name="local_offer" size="sm" />
                  {{ tagPush() ? 'Tag erstellen &amp; pushen' : 'Tag lokal erstellen' }}
                </button>
              </div>
            </form>

            @if (lastTagResult(); as tagRes) {
              <div class="sync-output-box" role="region" aria-label="Tag-Ergebnis">
                <div class="sync-output-head">
                  <div class="z-cluster">
                    <z-icon name="local_offer" size="sm" />
                    <span class="title-sm">Tag {{ tagRes.tagName }}</span>
                    <z-badge [status]="tagRes.ok ? 'success' : 'danger'" [dot]="true">
                      {{ tagRes.ok ? (tagRes.pushed ? 'Erstellt &amp; gepusht' : 'Lokal erstellt') : 'Fehlgeschlagen' }}
                    </z-badge>
                    @if (tagRes.authUsed) {
                      <z-badge [status]="authUsedBadgeStatus(tagRes.authUsed)">
                        Auth: {{ authUsedLabel(tagRes.authUsed) }}
                      </z-badge>
                    }
                    @if (tagRes.commitSha) {
                      <z-badge status="info" [title]="tagRes.commitSha">
                        Commit: {{ shortSha(tagRes.commitSha) }}
                      </z-badge>
                    }
                  </div>
                  <button zBtn="ghost" size="sm" type="button" (click)="lastTagResult.set(null)">
                    <z-icon name="close" size="sm" />
                    Schließen
                  </button>
                </div>

                @if (!tagRes.ok || tagRes.error) {
                  <z-alert status="danger" title="Tag-Aktion fehlgeschlagen" icon="error">
                    {{ tagRes.error || 'Der Tag konnte nicht erstellt oder gepusht werden.' }}
                  </z-alert>
                }

                @if (tagRes.output) {
                  <pre class="sync-output-pre mono-sm">{{ tagRes.output }}</pre>
                }
              </div>
            }
          </div>
        </z-panel>
      }
    </div>
  `,
})
export class GitForgeSyncComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly instances = input<ForgeInstance[]>([]);
  readonly detected = input<DetectedForgeRepo | null>(null);

  private readonly syncApi = inject(ForgeSyncApiService);
  private readonly toast = inject(ZToast);

  // Sync status & auth state
  readonly syncStatus = signal<GitSyncStatus | null>(null);
  readonly loadingStatus = signal<boolean>(false);
  readonly statusError = signal<string>('');
  readonly selectedInstanceId = signal<string>('');
  readonly useTokenHttps = signal<boolean>(false);

  // Fetch & Pull options
  readonly pullRebase = signal<boolean>(false);
  readonly pullAutostash = signal<boolean>(false);
  readonly fetchPrune = signal<boolean>(true);
  readonly fetching = signal<boolean>(false);
  readonly pulling = signal<boolean>(false);

  // Commit & Push options
  readonly commitMessage = signal<string>('');
  readonly pushSetUpstream = signal<boolean>(false);
  readonly pushTags = signal<boolean>(false);
  readonly pushForceWithLease = signal<boolean>(false);
  readonly pushing = signal<boolean>(false);

  // Live sync output
  readonly lastResult = signal<GitSyncResult | null>(null);

  // Branches state
  readonly branchesResponse = signal<ForgeBranchesResponse | null>(null);
  readonly loadingBranches = signal<boolean>(false);
  readonly branchesError = signal<string>('');
  readonly switchingBranch = signal<string>('');
  readonly newBranchName = signal<string>('');
  readonly startPoint = signal<string>('');
  readonly creatingBranch = signal<boolean>(false);

  // Tags state
  readonly tagName = signal<string>('');
  readonly tagMessage = signal<string>('');
  readonly tagAnnotated = signal<boolean>(true);
  readonly tagPush = signal<boolean>(true);
  readonly creatingTag = signal<boolean>(false);
  readonly lastTagResult = signal<TagResult | null>(null);

  readonly isGitRepoReady = computed<boolean>(() => {
    const st = this.syncStatus();
    return st ? st.isGitRepo : true;
  });

  readonly busySync = computed<boolean>(() => {
    return this.fetching() || this.pulling() || this.pushing();
  });

  readonly activeBranchName = computed<string>(() => {
    return this.branchesResponse()?.currentBranch || this.syncStatus()?.branch || '';
  });

  readonly localTags = computed<string[]>(() => {
    return this.syncStatus()?.localTags ?? [];
  });

  readonly effectiveFullPath = computed<string>(() => {
    return this.syncStatus()?.fullPath || this.detected()?.fullPath || '';
  });

  readonly effectiveProviderLabel = computed<string>(() => {
    const provider = this.syncStatus()?.provider || this.detected()?.provider;
    if (provider === 'github') return 'GitHub';
    if (provider === 'gitlab') return 'GitLab';
    return 'Git Forge';
  });

  readonly commitMessageHint = computed<string>(() => {
    const st = this.syncStatus();
    if (st && (!st.clean || st.dirtyCount > 0)) {
      return `${st.dirtyCount} lokale Änderung(en) erkannt — mit Commit-Nachricht werden sie vor dem Push gestaged und committet.`;
    }
    return 'Leer lassen, um nur bereits erstellte Commits zu pushen.';
  });

  readonly canCreateBranch = computed<boolean>(() => {
    return (
      Boolean(this.workspaceId()) &&
      Boolean(this.newBranchName().trim()) &&
      !this.creatingBranch() &&
      !this.switchingBranch()
    );
  });

  readonly canCreateTag = computed<boolean>(() => {
    return (
      Boolean(this.workspaceId()) &&
      Boolean(this.tagName().trim()) &&
      !this.creatingTag()
    );
  });

  readonly branchRows = computed<BranchRow[]>(() => {
    const resp = this.branchesResponse();
    const status = this.syncStatus();
    const current = this.activeBranchName();

    const localList = resp?.localBranches ?? status?.localBranches ?? [];
    const remoteList = resp?.remoteBranches ?? [];

    const rowMap = new Map<string, BranchRow>();

    for (const name of localList) {
      if (!name) continue;
      rowMap.set(name, {
        name,
        isCurrent: name === current,
        isLocal: true,
        isRemote: false,
        isDefault: false,
        protected: false,
      });
    }

    for (const rb of remoteList) {
      if (!rb.name) continue;
      const existing = rowMap.get(rb.name);
      if (existing) {
        existing.isRemote = true;
        existing.isDefault = Boolean(rb.default);
        existing.protected = Boolean(rb.protected);
        existing.commitSha = rb.commitSha || existing.commitSha;
      } else {
        rowMap.set(rb.name, {
          name: rb.name,
          isCurrent: rb.name === current,
          isLocal: false,
          isRemote: true,
          isDefault: Boolean(rb.default),
          protected: Boolean(rb.protected),
          commitSha: rb.commitSha,
        });
      }
    }

    return Array.from(rowMap.values()).sort((a, b) => {
      if (a.isCurrent !== b.isCurrent) return a.isCurrent ? -1 : 1;
      if (a.isDefault !== b.isDefault) return a.isDefault ? -1 : 1;
      if (a.isLocal !== b.isLocal) return a.isLocal ? -1 : 1;
      return a.name.localeCompare(b.name);
    });
  });

  private statusReqSeq = 0;
  private branchesReqSeq = 0;
  private lastContextKey = '';

  constructor() {
    // Keep instance override valid if configured instances change
    effect(() => {
      const list = this.instances();
      const selected = this.selectedInstanceId();
      if (selected && !list.some((inst) => inst.id === selected)) {
        this.selectedInstanceId.set('');
      }
    });

    // Auto-load sync status and branches whenever workspace, layer, or instance override changes
    effect(() => {
      const wsId = this.workspaceId();
      const lid = this.layerId();
      const instId = this.selectedInstanceId();

      const contextKey = `${wsId}::${lid}`;
      if (contextKey !== this.lastContextKey) {
        this.lastContextKey = contextKey;
        this.lastResult.set(null);
        this.lastTagResult.set(null);
      }

      if (!wsId) {
        this.syncStatus.set(null);
        this.statusError.set('');
        this.branchesResponse.set(null);
        this.branchesError.set('');
        return;
      }

      void this.loadSyncStatus(wsId, lid, instId);
      void this.loadBranches(wsId, lid, instId);
    });
  }

  onInstanceOverrideChange(instanceId: string): void {
    this.selectedInstanceId.set(instanceId);
  }

  async refreshAll(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    const lid = this.layerId();
    const instId = this.selectedInstanceId();
    await Promise.all([
      this.loadSyncStatus(wsId, lid, instId),
      this.loadBranches(wsId, lid, instId),
    ]);
  }

  async loadSyncStatus(
    wsId = this.workspaceId(),
    lid = this.layerId(),
    instId = this.selectedInstanceId(),
  ): Promise<void> {
    if (!wsId) return;
    const seq = ++this.statusReqSeq;
    this.loadingStatus.set(true);
    this.statusError.set('');
    try {
      const status = await this.syncApi.getSyncStatus(wsId, {
        layerId: lid || undefined,
        instanceId: instId || undefined,
      });
      if (seq !== this.statusReqSeq) return;
      this.syncStatus.set(status);
    } catch (err: unknown) {
      if (seq !== this.statusReqSeq) return;
      this.statusError.set(
        this.extractError(err, 'Git-Sync-Status konnte nicht abgerufen werden.'),
      );
    } finally {
      if (seq === this.statusReqSeq) {
        this.loadingStatus.set(false);
      }
    }
  }

  async loadBranches(
    wsId = this.workspaceId(),
    lid = this.layerId(),
    instId = this.selectedInstanceId(),
  ): Promise<void> {
    if (!wsId) return;
    const seq = ++this.branchesReqSeq;
    this.loadingBranches.set(true);
    this.branchesError.set('');
    try {
      const res = await this.syncApi.listBranches(wsId, {
        layerId: lid || undefined,
        instanceId: instId || undefined,
        limit: 100,
      });
      if (seq !== this.branchesReqSeq) return;
      this.branchesResponse.set(res);
    } catch (err: unknown) {
      if (seq !== this.branchesReqSeq) return;
      this.branchesResponse.set(null);
      this.branchesError.set(
        this.extractError(err, 'Remote-Branches konnten nicht abgerufen werden.'),
      );
    } finally {
      if (seq === this.branchesReqSeq) {
        this.loadingBranches.set(false);
      }
    }
  }

  async runFetch(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.busySync()) return;

    this.fetching.set(true);
    try {
      const res = await this.syncApi.fetch(wsId, {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        prune: this.fetchPrune(),
        tags: true,
        useTokenHttps: this.useTokenHttps(),
      });
      this.lastResult.set(res);
      if (res.ok) {
        this.toast.success('Fetch (inkl. Tags) erfolgreich abgeschlossen.');
      } else {
        this.toast.error(res.error || 'Fetch fehlgeschlagen.');
      }
      await this.refreshAll();
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Fetch konnte nicht ausgeführt werden.');
      this.lastResult.set({ ok: false, operation: 'fetch', error: msg });
      this.toast.error(msg);
    } finally {
      this.fetching.set(false);
    }
  }

  async runPull(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.busySync()) return;

    this.pulling.set(true);
    try {
      const res = await this.syncApi.pull(wsId, {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        rebase: this.pullRebase(),
        autostash: this.pullAutostash(),
        useTokenHttps: this.useTokenHttps(),
      });
      this.lastResult.set(res);
      if (res.ok) {
        this.toast.success('Pull erfolgreich abgeschlossen.');
      } else {
        this.toast.error(res.error || 'Pull fehlgeschlagen.');
      }
      await this.refreshAll();
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Pull konnte nicht ausgeführt werden.');
      this.lastResult.set({ ok: false, operation: 'pull', error: msg });
      this.toast.error(msg);
    } finally {
      this.pulling.set(false);
    }
  }

  async runPush(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.busySync()) return;

    const msgText = this.commitMessage().trim();
    this.pushing.set(true);
    try {
      const res = await this.syncApi.push(wsId, {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        commitMessage: msgText || undefined,
        setUpstream: this.pushSetUpstream(),
        pushTags: this.pushTags(),
        forceWithLease: this.pushForceWithLease(),
        useTokenHttps: this.useTokenHttps(),
      });
      this.lastResult.set(res);
      if (res.ok) {
        this.commitMessage.set('');
        this.toast.success('Push erfolgreich abgeschlossen.');
      } else {
        this.toast.error(res.error || 'Push fehlgeschlagen.');
      }
      await this.refreshAll();
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Push konnte nicht ausgeführt werden.');
      this.lastResult.set({ ok: false, operation: 'push', error: msg });
      this.toast.error(msg);
    } finally {
      this.pushing.set(false);
    }
  }

  async switchToBranch(branch: string): Promise<void> {
    const wsId = this.workspaceId();
    const target = branch.trim();
    if (!wsId || !target || this.switchingBranch() || this.creatingBranch()) return;

    this.switchingBranch.set(target);
    try {
      const res = await this.syncApi.switchBranch(wsId, {
        layerId: this.layerId() || undefined,
        branch: target,
        create: false,
      });
      this.lastResult.set(res);
      if (res.ok) {
        this.toast.success(`Auf Branch „${target}“ gewechselt.`);
      } else {
        this.toast.error(res.error || `Wechsel zu Branch „${target}“ fehlgeschlagen.`);
      }
      await this.refreshAll();
    } catch (err: unknown) {
      const msg = this.extractError(err, `Wechsel zu Branch „${target}“ fehlgeschlagen.`);
      this.lastResult.set({ ok: false, operation: 'switch_branch', branch: target, error: msg });
      this.toast.error(msg);
    } finally {
      this.switchingBranch.set('');
    }
  }

  async createAndSwitchBranch(): Promise<void> {
    const wsId = this.workspaceId();
    const branch = this.newBranchName().trim();
    const start = this.startPoint().trim();
    if (!wsId || !branch) {
      this.toast.warning('Bitte einen gültigen Branch-Namen angeben.');
      return;
    }

    this.creatingBranch.set(true);
    try {
      const res = await this.syncApi.switchBranch(wsId, {
        layerId: this.layerId() || undefined,
        branch,
        create: true,
        startPoint: start || undefined,
      });
      this.lastResult.set(res);
      if (res.ok) {
        this.newBranchName.set('');
        this.startPoint.set('');
        this.toast.success(`Branch „${branch}“ erstellt und ausgecheckt.`);
      } else {
        this.toast.error(res.error || `Branch „${branch}“ konnte nicht erstellt werden.`);
      }
      await this.refreshAll();
    } catch (err: unknown) {
      const msg = this.extractError(err, `Branch „${branch}“ konnte nicht erstellt werden.`);
      this.lastResult.set({ ok: false, operation: 'switch_branch', branch, error: msg });
      this.toast.error(msg);
    } finally {
      this.creatingBranch.set(false);
    }
  }

  async runCreateTag(): Promise<void> {
    const wsId = this.workspaceId();
    const name = this.tagName().trim();
    const message = this.tagMessage().trim();
    if (!wsId || !name) {
      this.toast.warning('Bitte einen Tag-Namen angeben.');
      return;
    }

    this.creatingTag.set(true);
    try {
      const res = await this.syncApi.createTag(wsId, {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        tagName: name,
        message: message || undefined,
        annotated: this.tagAnnotated(),
        push: this.tagPush(),
        useTokenHttps: this.useTokenHttps(),
      });
      this.lastTagResult.set(res);
      if (res.ok) {
        this.tagName.set('');
        this.tagMessage.set('');
        this.toast.success(
          res.pushed
            ? `Tag „${res.tagName}“ erstellt und gepusht.`
            : `Tag „${res.tagName}“ lokal erstellt.`,
        );
      } else {
        this.toast.error(res.error || `Tag „${name}“ konnte nicht erstellt werden.`);
      }
      await this.loadSyncStatus();
    } catch (err: unknown) {
      const msg = this.extractError(err, `Tag „${name}“ konnte nicht erstellt werden.`);
      this.lastTagResult.set({
        ok: false,
        tagName: name,
        annotated: this.tagAnnotated(),
        pushed: false,
        error: msg,
      });
      this.toast.error(msg);
    } finally {
      this.creatingTag.set(false);
    }
  }

  clearLastResult(): void {
    this.lastResult.set(null);
  }

  authModeLabel(mode?: string): string {
    switch (mode) {
      case 'pat-https':
        return 'PAT über HTTPS aktiv';
      case 'pat-https-fallback':
        return 'PAT-HTTPS Fallback bereit';
      case 'ssh':
        return 'SSH';
      case 'anonymous':
      default:
        return 'Anonym';
    }
  }

  authModeBadgeStatus(mode?: string): ZBadgeStatus {
    switch (mode) {
      case 'pat-https':
        return 'success';
      case 'pat-https-fallback':
        return 'info';
      case 'ssh':
        return 'neutral';
      case 'anonymous':
      default:
        return 'warning';
    }
  }

  authUsedLabel(authUsed?: string): string {
    switch (authUsed) {
      case 'pat-https':
        return 'PAT über HTTPS';
      case 'pat-https-override':
        return 'PAT-HTTPS (Override)';
      case 'ssh':
        return 'SSH';
      case 'anonymous':
        return 'Anonym';
      default:
        return authUsed || 'Unbekannt';
    }
  }

  authUsedBadgeStatus(authUsed?: string): ZBadgeStatus {
    switch (authUsed) {
      case 'pat-https':
      case 'pat-https-override':
        return 'success';
      case 'ssh':
        return 'info';
      case 'anonymous':
        return 'warning';
      default:
        return 'neutral';
    }
  }

  operationLabel(op: string): string {
    switch (op) {
      case 'fetch':
        return 'Fetch';
      case 'pull':
        return 'Pull';
      case 'push':
        return 'Push';
      case 'switch_branch':
        return 'Branch-Wechsel';
      default:
        return op || 'Git-Aktion';
    }
  }

  branchOriginLabel(row: BranchRow): string {
    if (row.isLocal && row.isRemote) return 'Lokal & Remote';
    if (row.isLocal) return 'Lokal';
    return 'Remote';
  }

  shortSha(sha: string): string {
    return sha.length > 7 ? sha.slice(0, 7) : sha;
  }

  private extractError(err: unknown, fallback: string): string {
    const candidate = err as { error?: { error?: string; message?: string }; message?: string };
    return candidate?.error?.error || candidate?.error?.message || candidate?.message || fallback;
  }
}
